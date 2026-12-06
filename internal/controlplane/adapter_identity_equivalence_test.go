package controlplane

// 本文件是 N27 的**三处等价性**断言里 controlplane 那一侧。
//
// # 证明结构（为什么这样就够了）
//
// 三处构造点现在是：
//
//	① RegistryJobSpecSource.BuildJobSpecForRun  —— 本文件用 remoteJobSpec 走它
//	② remoteJobSpec（runner.go）                —— 只做委托，本文件直接调
//	③ Runner.candidateJobSpec（agent.go）       —— 委托给 worker 单点入口
//
// 断言链：
//
//	本文件：  ① / ② 的产出 ≡ worker.NewJobSpecWithAdapter(...)
//	agent 侧：③ 的产出 ≡ worker.NewJobSpecWithAdapter(...)（同一组输入）
//	⇒ ① ≡ ② ≡ ③
//
// 链条两端的输入必须**是同一个值**，否则「同一组输入」只是口号：
// 本文件断言 defaultRunRequirements() 与 worker.DefaultRunRequirements()
// DeepEqual，agent 侧的 candidateJobSpec 用的就是后者。

import (
	"reflect"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/worker"
)

// TestDefaultRunRequirementsIsSharedWithWorker 钉住「两条路径的资源需求是同一个值」。
//
// 如果 controlplane 自己的默认需求哪天被改成 CPU:2，而 agent 仍用
// worker.DefaultRunRequirements，等价性测试（用同一矩阵比较 JobSpec）才会红 ——
// 这个用例把红灯提前到「需求分叉」这一层，报错信息也直接指向原因。
func TestDefaultRunRequirementsIsSharedWithWorker(t *testing.T) {
	if got, want := defaultRunRequirements(), worker.DefaultRunRequirements(); !reflect.DeepEqual(got, want) {
		t.Fatalf("controlplane 的默认资源需求与 worker 定义分叉: controlplane=%+v worker=%+v", got, want)
	}
}

// TestJobSpecConstructionEquivalence 是 N27 的核心等价性矩阵。
//
// 输入维度：3 种 manifest × 2 种 RunSpec × 2 种执行上下文 = 12 个用例，
// 每个用例断言「controlplane 路径（remoteJobSpec → BuildJobSpecForRun）」与
// 「agent 路径所用的单点入口（worker.NewJobSpecWithAdapter）」产出的 JobSpec
// **逐字段**相等（reflect.DeepEqual，不对任何字段做归一化或忽略）。
//
// 选用 3 种 manifest 的理由（缺一不可）：
//
//	完整声明 —— 同时有 ID/版本/多语言，覆盖归一化与覆盖
//	只有ID   —— 版本为空，覆盖「版本回落」
//	无语言声明 —— Capabilities 的零值路径
//
// 注意本矩阵全部落在「AdapterID 可解析」的区间内：这是三条路径**应当**等价的
// 区间。区间外的情形（注册表兜底）见
// TestEquivalenceBoundaryRegistryFallbackIsControlplaneOnly。
func TestJobSpecConstructionEquivalence(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	wl := benchmark.Workload{ID: "wl-1"}

	manifests := map[string]*adapter.Manifest{
		"完整声明":  {AdapterID: "go-adapter", Version: "1.0.0", SupportedLanguages: []string{"Go", "C++"}},
		"只有ID":  {AdapterID: "js-adapter"},
		"无语言声明": {AdapterID: "rust-adapter", Version: "0.3"},
	}
	runSpecs := map[string]benchmark.RunSpec{
		"无声明身份": {
			ExperimentID: "e1", CandidateID: "c1", TaskID: "t1", ProgramID: "go-demo",
		},
		"声明身份冲突": {
			ExperimentID: "e1", CandidateID: "c1", TaskID: "t1", ProgramID: "go-demo",
			AdapterID: "declared-adapter", AdapterVersion: "9.9",
		},
	}
	contexts := map[string]*adapter.Context{
		"带command": runCtx("/opt/bin/demo"),
		"空上下文":     nil,
	}

	for mName, m := range manifests {
		for sName, rs := range runSpecs {
			for cName, actx := range contexts {
				name := mName + "/" + sName + "/" + cName
				t.Run(name, func(t *testing.T) {
					a := identityTestAdapter{Adapter: &metaTestAdapter{}, manifest: m}

					// controlplane 路径（③ Runner 的真实入口）。
					cp, err := remoteJobSpec(reg, actx, rs, wl, 3, a)
					if err != nil {
						t.Fatalf("remoteJobSpec: %v", err)
					}
					// agent 路径所用的一次性入口（agent.Runner.candidateJobSpec 的实现）。
					agentSide := worker.NewJobSpecWithAdapter(
						actx, rs, wl, 3, worker.DefaultRunRequirements(), a)

					if !reflect.DeepEqual(cp, agentSide) {
						t.Fatalf("controlplane 路径与 agent 路径的 JobSpec 不等价:\n"+
							"controlplane=%+v\nagent       =%+v", cp, agentSide)
					}
				})
			}
		}
	}
}

// TestEquivalenceBoundaryRegistryFallbackIsControlplaneOnly 划定等价区间的**边界**，
// 并如实留档一处仍然存在的（N27 之前就有的）能力差异。
//
// 情形：适配器实例没声明 AdapterID，RunSpec 也没带。此时
//   - controlplane 路径回退到**注册表声明**（它有注册表）；
//   - agent 路径只能拿 RunSpec（它没有注册表，也不该有 —— 注册表属于控制面），
//     于是 AdapterID 为空，Worker 侧按 ID 解析必然失败。
//
// 这不是本次重构引入的分叉：旧 agent 实现在这种输入下同样产出空 AdapterID
// （`spec.AdapterID = m.AdapterID`，m.AdapterID 为空）。
// 写出来是为了让边界可见 —— 它属于「agent 执行的候选必须能解析出适配器」这个
// 更上层的前提，不该靠 worker 包里的解析函数去猜。
func TestEquivalenceBoundaryRegistryFallbackIsControlplaneOnly(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	wl := benchmark.Workload{ID: "wl-1"}
	rs := benchmark.RunSpec{ExperimentID: "e1", CandidateID: "c1", TaskID: "t1", ProgramID: "go-demo"}
	a := identityTestAdapter{Adapter: &metaTestAdapter{}, manifest: &adapter.Manifest{Version: "1.0.0"}}

	cp, err := remoteJobSpec(reg, runCtx("/opt/bin/demo"), rs, wl, 3, a)
	if err != nil {
		t.Fatalf("remoteJobSpec: %v", err)
	}
	info, ok := reg.ProgramInfo("go-demo")
	if !ok {
		t.Fatalf("go-demo 未注册，用例前提失效")
	}
	if cp.AdapterID != info.AdapterID {
		t.Fatalf("controlplane 路径应回退到注册表声明 %q，实际 %q", info.AdapterID, cp.AdapterID)
	}

	agentSide := worker.NewJobSpecWithAdapter(
		runCtx("/opt/bin/demo"), rs, wl, 3, worker.DefaultRunRequirements(), a)
	if agentSide.AdapterID != "" {
		t.Fatalf("agent 路径无注册表可回退，AdapterID 应为空，实际 %q", agentSide.AdapterID)
	}
}

// TestBuildJobSpecForRunErrorsWithoutResolvableAdapterID 保证「解析不出 AdapterID
// 就报错」这条装配期防线在重构后仍然生效（它是 N27 期间唯一被改动的控制流）。
func TestBuildJobSpecForRunErrorsWithoutResolvableAdapterID(t *testing.T) {
	// 注册表里没有该程序 → declaredAdapterID 返回空 → 必须报错，而不是产出空 ID。
	src := &RegistryJobSpecSource{Registry: NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")}
	rs := benchmark.RunSpec{ExperimentID: "e1", ProgramID: "no-such-program"}
	a := identityTestAdapter{Adapter: &metaTestAdapter{}, manifest: &adapter.Manifest{Version: "1.0.0"}}

	if _, err := src.BuildJobSpecForRun(runCtx("/opt/bin/demo"), rs,
		benchmark.Workload{ID: "wl-1"}, 3, worker.DefaultRunRequirements(), a); err == nil {
		t.Fatalf("解析不出 AdapterID 时必须报错，实际成功")
	}
}
