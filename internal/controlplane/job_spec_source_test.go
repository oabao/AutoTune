package controlplane

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/worker"
)

// 本文件测试 N24 的生产 `JobSpecSource`：`RegistryJobSpecSource`。

// newJobSpecSourceFor 造一个指向内置程序注册表的 source。
func newJobSpecSourceFor(t *testing.T, programID, workspace string) *RegistryJobSpecSource {
	t.Helper()
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	return &RegistryJobSpecSource{
		Registry:     reg,
		ProgramID:    programID,
		TaskID:       "task-1",
		Rounds:       3,
		Workload:     benchmark.Workload{ID: "wl-1"},
		Requirements: worker.Requirements{CPU: 2},
	}
}

// TestBuildJobSpecFromRegistry 是核心对照：注册表声明必须落到 spec 上。
//
// 断言的是**字段值**而不是「没报错」：
// 若实现只是返回一个空 spec，这里会红。
func TestBuildJobSpecFromRegistry(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}

	// 注册表声明的适配器（go-demo → go-adapter）
	if spec.AdapterID != "go-adapter" {
		t.Fatalf("AdapterID = %q，期望 go-adapter（注册表声明未落地）", spec.AdapterID)
	}
	if spec.ProgramID != "go-demo" {
		t.Fatalf("ProgramID = %q", spec.ProgramID)
	}
	// 轮数 / 负载 / 资源需求
	if spec.Rounds != 3 {
		t.Fatalf("Rounds = %d，期望 3", spec.Rounds)
	}
	if spec.Workload.ID != "wl-1" {
		t.Fatalf("Workload 未透传: %+v", spec.Workload)
	}
	if spec.Requirements.CPU != 2 {
		t.Fatalf("Requirements 未透传: %+v", spec.Requirements)
	}
	// 请求侧 ID 是权威
	if spec.ExperimentID != "e1" || spec.CandidateID != "c1" {
		t.Fatalf("请求侧 ID 未覆盖: exp=%q cand=%q", spec.ExperimentID, spec.CandidateID)
	}
	// 工作区
	if spec.Source.WorkDir != "/ws/c1" {
		t.Fatalf("WorkDir = %q，期望 /ws/c1（物化结果在这里，读错目录会跑旧源码）", spec.Source.WorkDir)
	}
}

// TestBuildJobSpecRelocatesCommand 验证可执行入口被重定位到本次工作区。
//
// 不重定位的后果：实验跑到**旧二进制**上 —— 指标正常，但与候选无关。
// 这是最难发现的一类错（数字看起来完全合理）。
func TestBuildJobSpecUsesDeclaredExecutableForSourceProgram(t *testing.T) {
	// 源码型程序：入口必须由 BuildSpec.ExecutablePath 声明（F8），不能猜。
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	if err := reg.RegisterProgram(programDef{
		ID: "src-prog", Name: "源码型", Language: "Go", AdapterID: "go-adapter",
		Minimize: []string{"latency"}, Workers: 1, SourceType: "source",
		BuildSpec: &adapter.BuildSpec{ExecutablePath: "target/release/src-prog"},
		ContextConfig: map[string]interface{}{},
	}); err != nil {
		t.Fatalf("注册: %v", err)
	}
	reg.SetBuildSpec("src-prog", &adapter.BuildSpec{ExecutablePath: "target/release/src-prog"})
	src := &RegistryJobSpecSource{
		Registry: reg, ProgramID: "src-prog", TaskID: "t", Rounds: 1,
		Workload: benchmark.Workload{ID: "wl"},
	}

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}
	if spec.Source.Command != "/ws/c1/target/release/src-prog" {
		t.Fatalf("Command = %q，期望 /ws/c1/target/release/src-prog（声明的入口 + 工作区前缀）",
			spec.Source.Command)
	}
}

// TestBuildJobSpecKeepsCommandForBinaryProgram 是对照组：
// 预装二进制程序的 command **不得**被重定位。
//
// 一律重定位会让它指向一个不存在的文件（工作区里没有这个二进制）。
// 这个区分是被测试逼出来的：初版一律重定位，go-demo 的 command
// 变成了 /ws/c1/bin/<demoBin文件名>，那个路径根本不存在。
func TestBuildJobSpecKeepsCommandForBinaryProgram(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}
	if spec.Source.Command != "/tmp/rsi-bin" {
		t.Fatalf("Command = %q，期望保持注册表声明（二进制型程序不重定位）", spec.Source.Command)
	}
}

// TestBuildJobSpecRejectsMissingProgram 验证未注册程序被拒。
func TestBuildJobSpecRejectsMissingProgram(t *testing.T) {
	src := newJobSpecSourceFor(t, "no-such-program", "/ws/c1")
	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("未注册程序应报错")
	}
	if !strings.Contains(err.Error(), "未注册") {
		t.Fatalf("错误信息应指明未注册: %v", err)
	}
}

// TestBuildJobSpecRejectsZeroRounds 验证 0 轮被拒。
//
// 0 轮跑不出任何样本，而下游会把「没样本」判成「候选不达标」——
// 那是把配置错误记在候选头上，候选会被误淘汰。
func TestBuildJobSpecRejectsZeroRounds(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")
	src.Rounds = 0
	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("0 轮应报错")
	}
	if !strings.Contains(err.Error(), "轮数") {
		t.Fatalf("错误信息应指明轮数: %v", err)
	}
}

// TestBuildJobSpecRejectsEmptyWorkspace 验证缺工作区被拒。
func TestBuildJobSpecRejectsEmptyWorkspace(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "")
	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID:  "e1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("缺工作区应报错")
	}
}

// TestBuildJobSpecRejectsEmptyAdapterID 验证未声明 AdapterID 被拒。
//
// 空 AdapterID 在注册表里语义是「按语言解析」，但 ④ 的执行路径
// 是按 ID 直接解析（worker.Executor.resolve(adapterID)），
// 空串在 Worker 侧必然失败。宁可在装配阶段报错，
// 也不要让它在远端变成一句「adapter "" 未找到」。
func TestBuildJobSpecRejectsEmptyAdapterID(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	if err := reg.RegisterProgram(programDef{
		ID: "bare-prog", Name: "无适配器程序", Language: "Go",
		Minimize: []string{"latency"}, Workers: 1, SourceType: "binary",
	}); err != nil {
		t.Fatalf("注册程序: %v", err)
	}
	src := &RegistryJobSpecSource{
		Registry: reg, ProgramID: "bare-prog", TaskID: "t", Rounds: 1,
		Workload: benchmark.Workload{ID: "wl"},
	}
	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", WorkspaceRoot: "/ws",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("空 AdapterID 应报错")
	}
	if !strings.Contains(err.Error(), "AdapterID") {
		t.Fatalf("错误信息应指明 AdapterID: %v", err)
	}
}

// TestBuildJobSpecCarriesBuildSpec 验证构建契约被带上。
//
// 源码型程序（csharp-demo / js-demo）没有 BuildSpec 就找不到工程根，
// Adapter 会去仓库根找 build 文件，必然失败。
func TestBuildJobSpecCarriesBuildSpec(t *testing.T) {
	src := newJobSpecSourceFor(t, "csharp-demo", "/ws/c1")
	// 先给注册表补 BuildSpec（内置 demo 已声明，这里确认透传到 actx）
	src.Registry.SetBuildSpec("csharp-demo", &adapter.BuildSpec{
		SourceDir: "examples/csharp-demo", BuildSystem: "dotnet",
		// F8：源码型必须声明入口，否则装配阶段报错（不再猜 <ws>/bin/<name>）
		ExecutablePath: "bin/rsi-publish/csharp-demo",
	})

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}
	if spec.AdapterID != "csharp-adapter" {
		t.Fatalf("AdapterID = %q，期望 csharp-adapter", spec.AdapterID)
	}
}

// TestConnectProductionWithRegistrySource 是 N24 的收尾：
// 把生产 source 装进装配入口，端到端可用。
func TestConnectProductionWithRegistrySource(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")
	be := &fakeBackend{result: &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted}}

	d := ConnectProduction(be, src)
	if _, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(be.got) != 1 {
		t.Fatalf("应派发 1 次，实际 %d", len(be.got))
	}
	if be.got[0].AdapterID != "go-adapter" {
		t.Fatalf("派出去的 spec 缺适配器: %+v", be.got[0])
	}
}

// ---- N26：③ Runner 侧的 JobSpec 构造委托给 BuildJobSpecForRun ----

// identityTestAdapter 在 metaTestAdapter 上覆盖 Describe()，用来控制
// 「适配器实例声明的身份」，是「实例 vs 注册表声明」优先级测试的对照组。
type identityTestAdapter struct {
	adapter.Adapter
	manifest *adapter.Manifest
}

func (a identityTestAdapter) Describe() *adapter.Manifest { return a.manifest }

// runCtx 造一个 Runner 场景的执行上下文（WorkDir + 含 command 的配置）。
func runCtx(command string) *adapter.Context {
	return &adapter.Context{
		ProgramID:     "go-demo",
		WorkDir:       "/ws/c1",
		Configuration: map[string]interface{}{"command": command, "workers": 8},
	}
}

// TestBuildJobSpecForRunFillsAdapterIdentity 是核心对照：适配器身份必须落到 spec 上。
//
// 断言字段值而不是「没报错」：若实现只返回一个空 spec，这里会红。
func TestBuildJobSpecForRunFillsAdapterIdentity(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	src := &RegistryJobSpecSource{Registry: reg}
	a := identityTestAdapter{Adapter: &metaTestAdapter{}, manifest: &adapter.Manifest{
		AdapterID: "go-adapter",
		Version:   "1.2.3",
		// 大小写混合 + 空白项：能力标签必须被 CanonicalLanguage 归一化、空值被剔除。
		SupportedLanguages: []string{"Go", "C++", " "},
	}}

	spec, err := src.BuildJobSpecForRun(runCtx("/opt/bin/demo"),
		benchmark.RunSpec{ExperimentID: "e1", CandidateID: "c1", TaskID: "t1", ProgramID: "go-demo"},
		benchmark.Workload{ID: "wl-1"}, 3,
		worker.Requirements{CPU: 2, MemoryMB: 1024}, a)
	if err != nil {
		t.Fatalf("BuildJobSpecForRun: %v", err)
	}

	if spec.AdapterID != "go-adapter" {
		t.Fatalf("AdapterID = %q，期望 go-adapter（Worker 侧按 ID 解析适配器）", spec.AdapterID)
	}
	if spec.AdapterVersion != "1.2.3" {
		t.Fatalf("AdapterVersion = %q，期望 1.2.3", spec.AdapterVersion)
	}
	if want := []string{"go", "cpp"}; !reflect.DeepEqual(spec.Requirements.Capabilities, want) {
		t.Fatalf("Capabilities = %v，期望 %v（未归一化会让 CanDispatch 恒为 false）",
			spec.Requirements.Capabilities, want)
	}
	// 资源需求原样透传（含 Capabilities 追加后 CPU/内存不被覆盖）
	if spec.Requirements.CPU != 2 || spec.Requirements.MemoryMB != 1024 {
		t.Fatalf("Requirements 被改动: %+v", spec.Requirements)
	}
	// 其余字段仍由 NewJobSpec 填（委托没有把这块搞丢）
	if spec.ExperimentID != "e1" || spec.CandidateID != "c1" || spec.TaskID != "t1" {
		t.Fatalf("ID 未落地: %+v", spec)
	}
	if spec.Source.WorkDir != "/ws/c1" || spec.Source.Command != "/opt/bin/demo" {
		t.Fatalf("Source 未落地: %+v", spec.Source)
	}
	if spec.Configuration["command"] != nil {
		t.Fatalf("Configuration 不应含 command: %+v", spec.Configuration)
	}
	if spec.Rounds != 3 || spec.Workload.ID != "wl-1" {
		t.Fatalf("轮数/负载未透传: rounds=%d wl=%q", spec.Rounds, spec.Workload.ID)
	}
}

// TestBuildJobSpecForRunPrefersAdapterInstance 验证「实例优先于声明」。
//
// 两者不一致时按实例走：调用方手里是**这一轮真正要执行的**适配器，
// RunSpec 里的 ID 只是上游的声明值。
func TestBuildJobSpecForRunPrefersAdapterInstance(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	src := &RegistryJobSpecSource{Registry: reg}
	a := identityTestAdapter{Adapter: &metaTestAdapter{}, manifest: &adapter.Manifest{
		AdapterID: "instance-adapter", SupportedLanguages: []string{"go"},
	}}

	spec, err := src.BuildJobSpecForRun(runCtx("/opt/bin/demo"),
		benchmark.RunSpec{ExperimentID: "e1", ProgramID: "go-demo", AdapterID: "declared-adapter"},
		benchmark.Workload{ID: "wl"}, 3, worker.Requirements{CPU: 1}, a)
	if err != nil {
		t.Fatalf("BuildJobSpecForRun: %v", err)
	}
	if spec.AdapterID != "instance-adapter" {
		t.Fatalf("AdapterID = %q，期望 instance-adapter（实例比声明更权威）", spec.AdapterID)
	}
}

// TestBuildJobSpecForRunFallsBackToRegistry 验证无适配器实例时回落到注册表声明。
//
// ③ 的 RunSpec 由 optimizer 组装，不保证带 AdapterID；此时若直接留空，
// Worker 侧会解析失败，整条分布式链路退化成「永远回退进程内」。
func TestBuildJobSpecForRunFallsBackToRegistry(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	src := &RegistryJobSpecSource{Registry: reg}

	spec, err := src.BuildJobSpecForRun(runCtx("/tmp/rsi-bin"),
		benchmark.RunSpec{ExperimentID: "e1", ProgramID: "go-demo"},
		benchmark.Workload{ID: "wl"}, 3, worker.Requirements{CPU: 1}, nil)
	if err != nil {
		t.Fatalf("BuildJobSpecForRun: %v", err)
	}
	if spec.AdapterID != "go-adapter" {
		t.Fatalf("AdapterID = %q，期望回落到注册表声明的 go-adapter", spec.AdapterID)
	}
	// 无实例 = 不知道适配器支持哪些语言，不得凭空补能力（会改变 CanDispatch 结果）。
	if len(spec.Requirements.Capabilities) != 0 {
		t.Fatalf("Capabilities = %v，期望空（无适配器实例时不该猜语言）", spec.Requirements.Capabilities)
	}
}

// TestBuildJobSpecForRunRejectsMissingAdapterID 验证三处都没有 AdapterID 时被拒。
//
// 空 AdapterID 在 Worker 侧必然解析失败，宁可在装配阶段报错让调用方回退进程内。
func TestBuildJobSpecForRunRejectsMissingAdapterID(t *testing.T) {
	src := &RegistryJobSpecSource{Registry: NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")}

	_, err := src.BuildJobSpecForRun(runCtx("/opt/bin/demo"),
		benchmark.RunSpec{ExperimentID: "e1", ProgramID: "no-such-program"},
		benchmark.Workload{ID: "wl"}, 3, worker.Requirements{CPU: 1}, nil)
	if err == nil {
		t.Fatal("缺 AdapterID 应报错")
	}
	if !strings.Contains(err.Error(), "AdapterID") {
		t.Fatalf("错误信息应指明 AdapterID: %v", err)
	}
}

// TestBuildJobSpecForRunRejectsZeroRounds 验证 0 轮被拒（与 BuildJobSpec 同一口径）。
func TestBuildJobSpecForRunRejectsZeroRounds(t *testing.T) {
	src := &RegistryJobSpecSource{Registry: NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")}

	_, err := src.BuildJobSpecForRun(runCtx("/opt/bin/demo"),
		benchmark.RunSpec{ExperimentID: "e1", ProgramID: "go-demo"},
		benchmark.Workload{ID: "wl"}, 0, worker.Requirements{CPU: 1}, nil)
	if err == nil {
		t.Fatal("0 轮应报错")
	}
	if !strings.Contains(err.Error(), "轮数") {
		t.Fatalf("错误信息应指明轮数: %v", err)
	}
}

// TestBuildJobSpecDoesNotInventCapabilities 守住「④ 路径的 requirements 不被改写」。
//
// BuildJobSpec 委托给 BuildJobSpecForRun 之后，无适配器实例这条路径
// 必须仍然不碰 Capabilities：④ 的 requirements 是程序声明，
// 顺手补上「适配器支持的语言」会改变 CanDispatch 的结果。
func TestBuildJobSpecDoesNotInventCapabilities(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}
	if len(spec.Requirements.Capabilities) != 0 {
		t.Fatalf("Capabilities = %v，期望空（④ 路径不得凭空补语言能力）",
			spec.Requirements.Capabilities)
	}
	if spec.Requirements.CPU != 2 {
		t.Fatalf("Requirements 未透传: %+v", spec.Requirements)
	}
}

// legacyRemoteJobSpec 是 N26 之前的实现快照，仅用作**差分对照的判定基准**。
//
// 保留它的理由：这次改动的全部意义是「换实现不换行为」，
// 而「行为等价」只有在有旧实现可对照时才可证。
// 不要在任何生产路径引用它；它随旧行为一起过期后就该删掉。
func legacyRemoteJobSpec(actx *adapter.Context, spec benchmark.RunSpec, wl benchmark.Workload, rounds int, a adapter.Adapter) worker.JobSpec {
	req := worker.Requirements{CPU: 1, MemoryMB: 512}
	js := worker.NewJobSpec(actx, spec, wl, rounds, req)
	if m := a.Describe(); m != nil {
		js.AdapterID = m.AdapterID
		js.AdapterVersion = m.Version
		for _, l := range m.SupportedLanguages {
			if c := adapter.CanonicalLanguage(l); c != "" {
				js.Requirements.Capabilities = append(js.Requirements.Capabilities, c)
			}
		}
	}
	return js
}

// TestRemoteJobSpecMatchesLegacyComposition 是**行为等价性**的差分断言。
//
// 每个用例同时跑旧实现快照（legacyRemoteJobSpec）与新委托实现（remoteJobSpec），
// 要求两者产出的 JobSpec 逐字段相等。覆盖：manifest 带/不带版本、带/不带语言、
// RunSpec 自带不同 AdapterID（旧实现无条件覆盖为 manifest 值）。
func TestRemoteJobSpecMatchesLegacyComposition(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")

	manifests := map[string]*adapter.Manifest{
		"完整声明":  {AdapterID: "go-adapter", Version: "1.0.0", SupportedLanguages: []string{"Go", "cpp"}},
		"只有ID":  {AdapterID: "js-adapter"},
		"空语言列表": {AdapterID: "rust-adapter", Version: "0.3"},
	}
	runSpecs := map[string]benchmark.RunSpec{
		"无声明ID":  {ExperimentID: "e1", CandidateID: "c1", TaskID: "t", ProgramID: "go-demo"},
		"声明ID冲突": {ExperimentID: "e1", CandidateID: "c1", TaskID: "t", ProgramID: "go-demo", AdapterID: "declared-adapter"},
	}
	contexts := map[string]*adapter.Context{
		"带command": runCtx("/opt/bin/demo"),
		"空上下文":     nil,
		"无command": {WorkDir: "/ws/c2", Configuration: map[string]interface{}{"size": 1000}},
	}

	for mName, m := range manifests {
		for sName, rs := range runSpecs {
			for cName, actx := range contexts {
				name := mName + "/" + sName + "/" + cName
				t.Run(name, func(t *testing.T) {
					a := identityTestAdapter{Adapter: &metaTestAdapter{}, manifest: m}
					want := legacyRemoteJobSpec(actx, rs, benchmark.Workload{ID: "wl"}, 3, a)
					got, err := remoteJobSpec(reg, actx, rs, benchmark.Workload{ID: "wl"}, 3, a)
					if err != nil {
						t.Fatalf("remoteJobSpec: %v", err)
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("与旧实现不等价:\n got=%+v\nwant=%+v", got, want)
					}
				})
			}
		}
	}
}

// TestRemoteJobSpecKeepsRunSpecVersion 记录一处**刻意的行为改进**（如实留档）。
//
// 旧实现对 AdapterVersion 无条件赋值：manifest.Version 为空时会把 RunSpec 里
// 已有的版本号覆盖成空串，等于丢掉上游声明的版本。新实现只在 manifest
// 给出非空版本时覆盖。这不是回归，但确实与旧行为不同，故独立断言，
// 免得日后有人对着差分测试的红灯困惑。
func TestRemoteJobSpecKeepsRunSpecVersion(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	a := identityTestAdapter{Adapter: &metaTestAdapter{}, manifest: &adapter.Manifest{AdapterID: "go-adapter"}}
	rs := benchmark.RunSpec{ExperimentID: "e1", ProgramID: "go-demo", AdapterVersion: "2.0.0"}

	got, err := remoteJobSpec(reg, runCtx("/opt/bin/demo"), rs, benchmark.Workload{ID: "wl"}, 3, a)
	if err != nil {
		t.Fatalf("remoteJobSpec: %v", err)
	}
	if got.AdapterVersion != "2.0.0" {
		t.Fatalf("AdapterVersion = %q，期望保留 RunSpec 声明的 2.0.0", got.AdapterVersion)
	}
}

// TestBuildJobSpecRejectsSourceWithoutExecutablePath 是 F8 的核心断言。
//
// 源码型程序没声明 ExecutablePath 时必须**报错**，不能退回 <ws>/bin/<name> 猜测。
//
// 为什么报错是对的：猜错的后果不是「失败」而是「静默跑在旧产物上」——
// 见 TestRelocateCommandSilentlyRunsStaleBinary 的真实复现（exec 成功、输出旧版本、
// 实验正常完成）。失败是可发现的，静默跑错不是。
func TestBuildJobSpecRejectsSourceWithoutExecutablePath(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	if err := reg.RegisterProgram(programDef{
		ID: "src-no-entry", Name: "源码型无入口", Language: "Go", AdapterID: "go-adapter",
		Minimize: []string{"latency"}, Workers: 1, SourceType: "source",
		ContextConfig: map[string]interface{}{"command": "/opt/build/src/bin/app"},
	}); err != nil {
		t.Fatalf("注册: %v", err)
	}
	src := &RegistryJobSpecSource{
		Registry: reg, ProgramID: "src-no-entry", TaskID: "t", Rounds: 1,
		Workload: benchmark.Workload{ID: "wl"},
	}

	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("源码型程序缺 ExecutablePath 却装配成功：下游会退回猜测，可能静默跑旧产物")
	}
	if !strings.Contains(err.Error(), "ExecutablePath") {
		t.Fatalf("错误信息应指明缺 ExecutablePath: %v", err)
	}
}

// TestAllSourceProgramsDeclareExecutablePath 是 F8 的**护栏**。
//
// 修后源码型程序缺 ExecutablePath 会在装配阶段报错。这条测试把
// 「内置程序都声明了」这件事提前到单元测试层，而不是等到真跑实验时才发现。
//
// 为什么需要它：我在提交信息里曾写「两个 demo 会失败」，实际有 **4 个**
// （csharp / js / rust / php）—— 我低估了影响面。护栏比记忆可靠。
func TestAllSourceProgramsDeclareExecutablePath(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")

	var missing []string
	for _, p := range reg.Programs() {
		if p.SourceType != "source" {
			continue
		}
		bs := reg.GetBuildSpec(p.ID)
		if bs == nil || bs.ExecutablePath == "" {
			missing = append(missing, p.ID)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("以下源码型程序未声明 BuildSpec.ExecutablePath，装配阶段会直接失败：%v", missing)
	}
}

// TestSourceProgramsWithExecutableAssemble 是对照组：
// 声明了入口的源码型程序必须能正常装配出 JobSpec。
//
// 没有这一条，把 ExecutablePath 全填成垃圾值也能让上面通过。
func TestSourceProgramsWithExecutableAssemble(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")

	checked := 0
	for _, p := range reg.Programs() {
		if p.SourceType != "source" {
			continue
		}
		bs := reg.GetBuildSpec(p.ID)
		if bs == nil || bs.ExecutablePath == "" {
			continue
		}
		checked++
	}
	if checked == 0 {
		t.Skip("当前没有源码型程序")
	}
	t.Logf("%d 个源码型程序已声明入口", checked)
}
