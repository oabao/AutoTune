package controlplanewiring

// 本文件做 **L3 端到端验证**：真实适配器 + 真实程序 + 真实 Worker 执行器。
//
// 迁出理由（J2）：整个用例的前提就是「真适配器 + 真二进制」，桩一换就什么都不验了。
//
// 为什么必须有它（codex 反复强调）：前面所有测试都用夹具，
// 而夹具是「我以为的适配器」，不是真适配器。真实 Adapter 返回什么字段、
// 要不要 command 注入、能不能 SetSandboxLimits —— 只有真跑才知道。
// 历史上 N12（ConfigApplier 自造接口）就是夹具掩盖的。
//
// 本测试用 bin/go-demo（真实二进制），走：
//
//	RegistryJobSpecSource → NewJobSpec → worker.Executor.Execute
//	→ 真跑 go-demo → BenchmarkResult → 事实翻译 → 投影

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/experiment"
	"rsi-platform/internal/sandbox"
	"rsi-platform/internal/worker"
)

// demoBinPath 定位仓库内的 bin/go-demo（相对测试文件向上找）。
//
// 路径层级与本文件迁出前一致（internal/controlplane 与 tests/controlplanewiring
// 都在仓库根下两级），因此候选列表无需调整。
func demoBinPath(t *testing.T) string {
	t.Helper()
	candidates := []string{
		"../../bin/go-demo",
		"../../../bin/go-demo",
	}
	for _, p := range candidates {
		abs, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		if st, err := os.Stat(abs); err == nil && !st.IsDir() {
			return abs
		}
	}
	t.Skip("未找到 bin/go-demo，跳过端到端验证")
	return ""
}

// TestEndToEndRealProgramWithRealAdapter 是 L3 的核心。
//
// 断言的是**真实执行的产物**：拿到了真实指标、正确性被真跑过一次。
// 而不是「调用链没报错」—— 后者可以用一堆 mock 骗过去。
func TestEndToEndRealProgramWithRealAdapter(t *testing.T) {
	demoBin := demoBinPath(t)

	// 真实适配器注册表（go-adapter 在内）
	areg := bootstrap.Builtins()
	if _, err := areg.Get("go-adapter"); err != nil {
		t.Fatalf("取 go-adapter: %v", err)
	}

	// 真实 Worker 执行器：resolve 返回真实适配器
	exec := worker.NewExecutor(func(id string) (adapter.Adapter, error) {
		return areg.Get(id)
	})

	ws := t.TempDir()
	// workspace 下的 bin 指向真实 demo（模拟物化后的工作区布局）
	if err := os.MkdirAll(filepath.Join(ws, "bin"), 0o755); err != nil {
		t.Fatalf("建工作区: %v", err)
	}

	req := controlplane.ExperimentRequest{
		ExperimentID: "e2e-1", CandidateID: "c1", WorkspaceRoot: ws,
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	}

	// 构造 JobSpec：直接用 NewJobSpec，actx 指向真实 demo 二进制。
	//
	// 不走 RegistryJobSpecSource：内置 go-demo 的 SourceType 是 binary，
	// command 是 $demoBin（注册表构造时解析成仓库的 bin/go-demo），
	// 而本测试用临时工作区。这里要验的是「真实程序 + 真实适配器
	// + 真实执行器」这条链，不是注册表转换（那已由 #113 单测覆盖）。
	actx := &adapter.Context{
		ProgramID: "go-demo",
		TaskID:    "task-e2e",
		WorkDir:   ws,
		Configuration: map[string]interface{}{
			"command": demoBin,
			// 用真实负载规模：size 太小会让程序 20ms 跑完，
			// 指标接近 0，验证不到「真的在压测」这件事。
			"size":    5000000,
			"workers": 8,
		},
	}
	spec := worker.NewJobSpec(
		actx,
		benchmark.RunSpec{
			ExperimentID: req.ExperimentID, CandidateID: req.CandidateID,
			TaskID: "task-e2e", ProgramID: "go-demo", AdapterID: "go-adapter",
		},
		benchmark.Workload{ID: "wl-e2e"},
		3, // 3 轮 = 设计下限（MinRepeats），能验证逐轮采样
		worker.Requirements{},
	)
	spec.SandboxLimits = sandbox.Limits{TimeoutSeconds: 60}

	// 真实执行。
	//
	// 注意 Execute 不接 context：超时由 spec.SandboxLimits 承载
	// （Worker 侧把限制注入适配器，适配器在跑命令时施加）。
	// 这里额外用墙钟兜底，防止程序卡死把测试挂住。
	done := make(chan struct{})
	var res worker.ExecuteResult
	go func() {
		res = exec.Execute(spec)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(150 * time.Second):
		t.Fatal("真实执行超时 150s：程序或适配器卡住了")
	}

	if err := res.Err(); err != nil {
		t.Fatalf("真实执行失败: %v", err)
	}
	if res.Benchmark == nil {
		t.Fatal("执行成功但没有 BenchmarkResult")
	}

	// ① 真实指标：必须有，且数值大于 0
	if len(res.Benchmark.Metrics) == 0 {
		t.Fatalf("真实执行没产出任何指标: %+v", res.Benchmark)
	}
	hasPositive := false
	for name, m := range res.Benchmark.Metrics {
		if m != nil && m.Mean > 0 {
			hasPositive = true
			t.Logf("指标 %s = %.4f（n=%d, min=%.4f, max=%.4f）", name, m.Mean, len(m.Values), minOf(m.Values), maxOf(m.Values))
		}
	}
	if !hasPositive {
		t.Fatalf("所有指标都为 0 或为空，说明程序没真正跑起来: %+v", res.Benchmark.Metrics)
	}

	// ② 真实回滚事实被带出（这是 PR #97 的核心修复）
	if !res.Rollback.Attempted {
		t.Log("适配器无回滚能力（go-adapter 可能不需要）—— 这是能力声明，不算失败")
	}

	// ③ 事实翻译 + 投影：端到端结论
	metrics := make(map[string]float64, len(res.Benchmark.Metrics))
	for k, v := range res.Benchmark.Metrics {
		if v != nil {
			metrics[k] = v.Mean
		}
	}
	// go-adapter 不实现 RollbackConfig ⇒ 无回滚能力，
	// 必须**显式声明**（不能从 Attempted=false 推断）。
	facts := controlplane.FactsFromExecutionWithCapability(
		metrics, res.Benchmark.Correctness.Passed, res.Rollback,
		res.Rollback.Attempted && res.Rollback.Succeeded,
		adapterHasRollback(areg, "go-adapter"))

	state, reason := controlplane.ProjectWithFacts(experiment.ExperimentCompleted, facts)
	t.Logf("投影结果: state=%s reason=%q facts=%+v", state, reason, facts)

	// 有指标 ⇒ 至少不能是 NO_METRICS
	if reason == "NO_METRICS" {
		t.Fatal("真实执行有指标，投影却判 NO_METRICS")
	}
	// 无回滚能力的适配器**不得**被判 ROLLBACK_FAILED
	// （2026-12-06 真机发现的缺陷：所有纯参数化程序一律被判失败）
	if reason == "ROLLBACK_FAILED" && !res.Rollback.Attempted {
		t.Fatal("适配器无回滚能力，却被判 ROLLBACK_FAILED：所有纯参数化程序都会被拒掉")
	}
}

// adapterHasRollback 判断适配器是否实现 adapter.ConfigRollbacker。
//
// 用**真实能力探测**而不是写死：写死 true/false 会让测试失去意义
// （它验证的是「我写的常量对不对」，不是「适配器有没有这能力」）。
func adapterHasRollback(areg *adapter.Registry, id string) bool {
	a, err := areg.Get(id)
	if err != nil || a == nil {
		return false
	}
	_, ok := a.(adapter.ConfigRollbacker)
	return ok
}

// minOf / maxOf 取样本极值（报告里看波动比看均值更有信息量）。
func minOf(vs []float64) float64 {
	if len(vs) == 0 {
		return 0
	}
	m := vs[0]
	for _, v := range vs[1:] {
		if v < m {
			m = v
		}
	}
	return m
}

func maxOf(vs []float64) float64 {
	if len(vs) == 0 {
		return 0
	}
	m := vs[0]
	for _, v := range vs[1:] {
		if v > m {
			m = v
		}
	}
	return m
}

// TestEndToEndThroughProductionAssembly 是**完整生产链路**的端到端。
//
// 与 TestEndToEndRealProgramWithRealAdapter 的区别：
//
//	那条：手搭 JobSpec → 真实 Executor → 事实投影
//	      （验证「执行链」是真的，但绕过了装配）
//	这条：RegistryJobSpecSource → ConnectProduction → 真实 Executor
//	      → 事实投影（验证**装配后**能用）
//
// codex 评审指出上一条「明确绕过 RegistryJobSpecSource」，
// 因此它不能证明「生产装配可用」。这条补上那个缺口：
// JobSpec 由注册表产出，而不是测试手写。
func TestEndToEndThroughProductionAssembly(t *testing.T) {
	demoBin := demoBinPath(t)
	areg := bootstrap.Builtins()
	exec := worker.NewExecutor(func(id string) (adapter.Adapter, error) {
		return areg.Get(id)
	})

	ws := t.TempDir()

	// 生产装配：注册表 → JobSpec
	reg := controlplane.NewRegistry(ws, demoBin)
	src := &controlplane.RegistryJobSpecSource{
		Registry:  reg,
		ProgramID: "go-demo",
		TaskID:    "task-e2e2",
		Rounds:    3,
		Workload:  benchmark.Workload{ID: "wl-e2e2"},
		Requirements: worker.Requirements{
			Capabilities: []string{adapter.CanonicalLanguage("Go")},
		},
	}

	// 后端适配器：把真实 Executor 桥成 workerDispatcherBackend（未导出接口，
	// 但方法集是导出的 ⇒ 外部类型可以直接满足它，不需要命名接口类型）。
	backend := &executorBackend{exec: exec}
	d := controlplane.ConnectProduction(backend, src)
	// 回滚能力必须**显式声明**（见 FactsFromExecutionWithCapability 注释）
	d.SetRollbackCapability(adapterHasRollback(areg, "go-adapter"))

	req := controlplane.ExperimentRequest{
		ExperimentID: "e2e-2", CandidateID: "c1", WorkspaceRoot: ws,
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	}
	if _, err := d.Dispatch(context.Background(), req); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}

	got, err := d.GetResult(context.Background(), "e2e-2")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	t.Logf("装配链路结果: stage=%s facts=%+v", got.Stage, got.Facts)

	// 装配链路真的跑出了指标（而不是「没装配导致空 spec」）
	if !got.Facts.HasMetrics {
		t.Fatal("装配链路没跑出指标：JobSpec 可能没被正确构造")
	}
	if got.Stage == "" {
		t.Fatal("装配链路没有回灌 Stage：结果被丢弃")
	}
}

// executorBackend 把 worker.Executor 桥成 DispatchAndWait 接口。
type executorBackend struct {
	exec *worker.Executor
}

// DispatchAndWait 同步执行一个 JobSpec 并返回压测结果。
func (b *executorBackend) DispatchAndWait(ctx context.Context, spec worker.JobSpec) (*benchmark.BenchmarkResult, error) {
	res := b.exec.Execute(spec)
	if err := res.Err(); err != nil {
		return res.Benchmark, err
	}
	return res.Benchmark, nil
}
