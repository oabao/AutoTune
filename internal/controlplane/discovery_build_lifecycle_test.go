package controlplane

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是 ①-A 节点 6-7（能力发现：构建与生命周期）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 6-7
//
// 核心模型（codex 定案，我认同）：
//
//	CapabilityProfile = Adapter 的**声明**
//	DiscoveryResult   = 本次 AccessRun 的**发现事实 + 证据 + 仲裁**
//
// 两者不可互相覆盖。为什么这条铁律重要：
//
//	若允许「发现」直接改写「声明」，Adapter 声称 build=NONE 却实际有源码时，
//	系统会静默按 SOURCE 走 —— 声明错误被隐藏，直到某天构建失败才发现。
//	正确做法是记 CONFLICT 并阻断，逼人去修声明或明确确认。
//
// 仲裁公式：
//
//	Effective = 声明 ∩ 已观测且可证明
//	但「声明 NONE 而观测到能力」必须记 CONFLICT，不能因交集是 NONE 就静默继续。

// TestDiscoverBuild_ConfirmedWhenSourceMatches 验证声明 SOURCE 且发现构建入口 → CONFIRMED。
func TestDiscoverBuild_ConfirmedWhenSourceMatches(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)

	status, err := r.Step(AccessNodeDiscoverProgram, &DiscoverBuildInput{
		Declared: adapter.BuildModeSource,
		Observed: adapter.BuildModeSource,
		EntryPoints: []BuildEntry{
			{Kind: "makefile", Path: "Makefile", Target: "all"},
		},
	})
	if err != nil {
		t.Fatalf("节点 6 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	d := r.Context().Discovery
	if d == nil {
		t.Fatal("节点 6 完成后必须存在 DiscoveryResult")
	}
	if d.Build.Fact.Status != DiscoveryConfirmed {
		t.Errorf("状态应为 CONFIRMED，实际 %s", d.Build.Fact.Status)
	}
	if d.Build.Fact.Effective != string(adapter.BuildModeSource) {
		t.Errorf("Effective 应为 SOURCE，实际 %s", d.Build.Fact.Effective)
	}
}

// TestDiscoverBuild_ConflictWhenDeclaredNoneButSourceFound 验证声明 NONE 却找到源码 → CONFLICT。
//
// 这是本 PR 最重要的一条：
// 不能因为「交集是 NONE」就静默按 NONE 继续 ——
// 那样 Adapter 的声明错误被永久隐藏，直到某天需要构建时才发现走不通。
func TestDiscoverBuild_ConflictWhenDeclaredNoneButSourceFound(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)

	status, err := r.Step(AccessNodeDiscoverProgram, &DiscoverBuildInput{
		Declared: adapter.BuildModeNone,
		Observed: adapter.BuildModeSource,
		EntryPoints: []BuildEntry{
			{Kind: "makefile", Path: "Makefile"},
		},
	})
	if err == nil {
		t.Fatal("声明与发现冲突时应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	d := r.Context().Discovery
	if d != nil && d.Build.Fact.Status != DiscoveryConflict {
		t.Errorf("状态应为 CONFLICT，实际 %s", d.Build.Fact.Status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverProgram)
	if res.Code != CodeDiscoveryConflict {
		t.Errorf("错误码应为 %s，实际 %s", CodeDiscoveryConflict, res.Code)
	}
	// 原因必须说清冲突双方，否则运维不知道该改声明还是改代码
	if !strings.Contains(res.Reason, "NONE") || !strings.Contains(res.Reason, "SOURCE") {
		t.Errorf("原因应说明声明值与观测值，实际 %q", res.Reason)
	}
}

// TestDiscoverBuild_LimitedWhenDeclaredButNotObserved 验证声明强于观测 → LIMITED。
//
// Effective 不得超过观测结果：Adapter 说能 SOURCE 构建，
// 但没找到任何构建入口，此时不能按 SOURCE 走（节点 12 会验证失败）。
func TestDiscoverBuild_LimitedWhenDeclaredButNotObserved(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)

	status, err := r.Step(AccessNodeDiscoverProgram, &DiscoverBuildInput{
		Declared: adapter.BuildModeSource,
		Observed: adapter.BuildModeNone,
		// 没找到构建入口
	})
	if err != nil {
		t.Fatalf("LIMITED 不应产生 error：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE（允许后续验证节点继续），实际 %s", status)
	}

	d := r.Context().Discovery
	if d.Build.Fact.Status != DiscoveryLimited {
		t.Errorf("状态应为 LIMITED_OBSERVATION，实际 %s", d.Build.Fact.Status)
	}
	if d.Build.Fact.Effective == string(adapter.BuildModeSource) {
		t.Error("Effective 不得超过观测结果：声明 SOURCE 但未观测到，不能仍按 SOURCE 走")
	}
}

// TestDiscoverBuild_PreservesDeclaredValue 验证保留声明值，不只留 Effective。
//
// 审计要能回答「当时 Adapter 是怎么声明的」。
// 只留 Effective 的话，CONFLICT 记录失去对照基准，无法判断问题出在声明还是实现。
func TestDiscoverBuild_PreservesDeclaredValue(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)

	if _, err := r.Step(AccessNodeDiscoverProgram, &DiscoverBuildInput{
		Declared: adapter.BuildModeArtifact,
		Observed: adapter.BuildModeArtifact,
		EntryPoints: []BuildEntry{
			{Kind: "oci-image", Path: "registry/app:v1"},
		},
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	f := r.Context().Discovery.Build.Fact
	if f.Declared == "" {
		t.Error("必须保留 Declared 值，不能只保存 Effective")
	}
	if f.Observed == "" {
		t.Error("必须保留 Observed 值")
	}
	if len(f.Evidence) == 0 {
		t.Error("必须记录证据引用")
	}
}

// TestDiscoverBuild_RequiresWorkspaceFirst 验证未建工作区时不可发现。
func TestDiscoverBuild_RequiresWorkspaceFirst(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindAndDep(t, r) // 只到节点 4

	status, err := r.Step(AccessNodeDiscoverProgram, &DiscoverBuildInput{
		Declared: adapter.BuildModeSource,
		Observed: adapter.BuildModeSource,
	})
	if err == nil {
		t.Fatal("未建工作区时不应发现")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}
}

// TestDiscoverLifecycle_LongRunningNeedsReady 验证 LONG_RUNNING 必须产出 Ready 需求。
//
// 常驻服务没定义「怎么算就绪」，节点 15 的验证就没有判据，
// 只能靠 sleep 猜，导致实验数据被启动时间污染。
func TestDiscoverLifecycle_LongRunningNeedsReady(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)
	runDiscoverBuild(t, r)

	status, err := r.Step(AccessNodeDiscoverLifecycle, &DiscoverLifecycleInput{
		Declared: adapter.LifecycleModeLongRunning,
		Observed: adapter.LifecycleModeLongRunning,
		Start:    &ExecutionEntry{Kind: "http-server", Command: "./app serve"},
		Ready:    &ReadyCriteria{Kind: "http", Path: "/healthz", TimeoutSeconds: 60},
		Stop:     &ExecutionEntry{Kind: "signal", Command: "SIGTERM"},
	})
	if err != nil {
		t.Fatalf("节点 7 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	lc := r.Context().Discovery.Lifecycle
	if !r.Context().Discovery.Lifecycle.NeedsReadyWait {
		t.Error("LONG_RUNNING 必须要求 Ready 等待")
	}
	if lc.Ready == nil {
		t.Error("LONG_RUNNING 必须产出 Ready 判据")
	}
}

// TestDiscoverLifecycle_LongRunningWithoutReadyIsBlocked 验证常驻服务缺 Ready 判据被阻断。
func TestDiscoverLifecycle_LongRunningWithoutReadyIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)
	runDiscoverBuild(t, r)

	status, err := r.Step(AccessNodeDiscoverLifecycle, &DiscoverLifecycleInput{
		Declared: adapter.LifecycleModeLongRunning,
		Observed: adapter.LifecycleModeLongRunning,
		Start:    &ExecutionEntry{Kind: "http-server", Command: "./app serve"},
		// 缺 Ready
	})
	if err == nil {
		t.Fatal("常驻服务缺 Ready 判据应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeDiscoverLifecycle)
	if res.Code != CodeMissingReadyCriteria {
		t.Errorf("错误码应为 %s，实际 %s", CodeMissingReadyCriteria, res.Code)
	}
}

// TestDiscoverLifecycle_OneShotNoReadyWait 验证 ONE_SHOT 不要求 Ready 等待。
//
// 批处理/CLI/编译器执行完就退出，"等待就绪"对它们没有意义。
// 强制要求 Ready 会把所有非服务程序挡在门外 —— 违反平台通用性铁律。
func TestDiscoverLifecycle_OneShotNoReadyWait(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)
	runDiscoverBuild(t, r)

	status, err := r.Step(AccessNodeDiscoverLifecycle, &DiscoverLifecycleInput{
		Declared: adapter.LifecycleModeOneShot,
		Observed: adapter.LifecycleModeOneShot,
		Start:    &ExecutionEntry{Kind: "cli", Command: "./app run --input x"},
	})
	if err != nil {
		t.Fatalf("ONE_SHOT 不应要求 Ready：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}
	if r.Context().Discovery.Lifecycle.NeedsReadyWait {
		t.Error("ONE_SHOT 不应要求 Ready 等待")
	}
}

// TestDiscoverLifecycle_NoneBlocksExecution 验证 lifecycle=NONE 时禁止进入执行验证。
//
// codex 的结论（我认同）：Lifecycle NONE ≠ 节点 14/15 SKIPPED 后仍可优化。
// NONE 意味着不具备可执行路径，任何「优化」都无法验证效果，必须阻断。
func TestDiscoverLifecycle_NoneBlocksExecution(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)
	runDiscoverBuild(t, r)

	if _, err := r.Step(AccessNodeDiscoverLifecycle, &DiscoverLifecycleInput{
		Declared: adapter.LifecycleModeNone,
		Observed: adapter.LifecycleModeNone,
	}); err != nil {
		t.Fatalf("lifecycle=NONE 本身不应报错（它是合法声明）：%v", err)
	}

	lc := r.Context().Discovery.Lifecycle
	if lc.Executable {
		t.Error("lifecycle=NONE 时不应标记为可执行")
	}
	// 记录阻断原因，供节点 12-20 判定
	if len(r.Context().Discovery.Blockers) == 0 {
		t.Error("lifecycle=NONE 必须记录阻断原因，不能静默跳过")
	}
}

// TestDiscoverBuild_ConflictBlocksLaterNodes 验证 CONFLICT 会阻断后续节点。
func TestDiscoverBuild_ConflictBlocksLaterNodes(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvBindDepAndWorkspace(t, r)

	// 制造冲突
	_, _ = r.Step(AccessNodeDiscoverProgram, &DiscoverBuildInput{
		Declared: adapter.BuildModeNone,
		Observed: adapter.BuildModeSource,
		EntryPoints: []BuildEntry{{Kind: "makefile", Path: "Makefile"}},
	})

	if r.CanProceed(AccessNodeDiscoverLifecycle) {
		t.Error("节点 6 CONFLICT 后节点 7 不应可执行")
	}
	if r.CanProceed(AccessNodeFreezeContract) {
		t.Error("冲突未解决时不可冻结契约")
	}
}

// ============================================================
// 测试辅助
// ============================================================

// runDiscoverBuild 跑通节点 6（合法场景），供节点 7 测试使用。
func runDiscoverBuild(t *testing.T, r *accessRun) {
	t.Helper()
	if _, err := r.Step(AccessNodeDiscoverProgram, &DiscoverBuildInput{
		Declared: adapter.BuildModeSource,
		Observed: adapter.BuildModeSource,
		EntryPoints: []BuildEntry{
			{Kind: "makefile", Path: "Makefile"},
		},
	}); err != nil {
		t.Fatalf("节点 6 执行失败：%v", err)
	}
}

// registerTestEnvBindDepAndWorkspace 依次跑节点 2/3/4/5。
func registerTestEnvBindDepAndWorkspace(t *testing.T, r *accessRun) {
	t.Helper()
	registerTestEnvBindAndDep(t, r)
	r.SetRunID("run_discovery")
	if _, err := r.Step(AccessNodeCreateWorkspace, &CreateWorkspaceInput{
		RootDir: t.TempDir(),
	}); err != nil {
		t.Fatalf("建工作区失败：%v", err)
	}
}

// TestArbitrate_TableDriven 直接测仲裁函数本身。
//
// 为什么要绕开节点测：冲突时节点返回 BLOCKED，产物不写回上下文
// （失败节点的产物是半截的，写进去会让下游误以为可用）。
// 于是「冲突时 Effective 取什么值」无法通过节点路径观察，
// 但它是审计记录的核心内容 —— 必须单独钉住。
//
// Effective 取 declared 而非 observed 的理由：
// 冲突时绝不能采用观测值 —— 一旦采用，等于「用观测结果覆盖了声明」，
// Adapter 声明错误被静默接受，这正是我们最想防的事。
func TestArbitrate_TableDriven(t *testing.T) {
	cases := []struct {
		name      string
		declared  string
		observed  string
		wantStat  DiscoveryStatus
		wantEff   string
	}{
		{"一致", "SOURCE", "SOURCE", DiscoveryConfirmed, "SOURCE"},
		{"一致 NONE", "NONE", "NONE", DiscoveryConfirmed, "NONE"},
		{"声明强于观测", "SOURCE", "NONE", DiscoveryLimited, "NONE"},
		{"声明 NONE 但有观测", "NONE", "SOURCE", DiscoveryConflict, "NONE"},
		{"口径不一致", "SOURCE", "ARTIFACT", DiscoveryConflict, "SOURCE"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := arbitrate("test", c.declared, c.observed)
			if f.Status != c.wantStat {
				t.Errorf("状态应为 %s，实际 %s", c.wantStat, f.Status)
			}
			if f.Effective != c.wantEff {
				t.Errorf("Effective 应为 %q，实际 %q（冲突时绝不能采用观测值）", c.wantEff, f.Effective)
			}
			if f.Reason == "" {
				t.Error("必须给出可读原因")
			}
		})
	}
}

// TestNormalizeMode_EmptyBecomesNone 验证空字符串归一化为 NONE。
//
// Go 零值是 ""，不是 "NONE"。不归一化的话，
// 忘记赋值的声明会被当成「未知模式」，仲裁无法命中任何分支。
func TestNormalizeMode_EmptyBecomesNone(t *testing.T) {
	if got := normalizeMode(""); got != "NONE" {
		t.Errorf("空串应归一化为 NONE，实际 %q", got)
	}
	if got := normalizeMode("  source  "); got != "SOURCE" {
		t.Errorf("应去空白并转大写，实际 %q", got)
	}
}
