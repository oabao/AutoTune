package benchmark

import (
	"errors"
	"runtime/debug"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/warmup"
)

// 本文件是 P0-1「预热失败分流」的**行为矩阵**测试，逐条对应
// docs/archive/superseded/phase-4-consensus.md §1.2 的五条规则。
//
//	① 程序未启动 / 依赖不可达 / 部署失败      ⇒ 阻断
//	② 瞬时抖动（正式轮正常、正确性通过）      ⇒ warmup_degraded 后继续
//	③ Adapter 声明预热是 readiness gate       ⇒ 阻断（策略不能覆盖声明）
//	④ 预热阶段发现服务端/依赖不可用           ⇒ 阻断
//	⑤ Adapter 不支持预热                     ⇒ 跳过，不算失败
//
// 另外覆盖两条工程约束（团队约定，非设计表原文）：
//
//	⑥ 无法判定类别时按 WARN_AND_CONTINUE，但**必须记录**（不能静默）
//	⑦ 策略默认值：通用 ⇒ WARN；长驻（Lifecycle=LONG_RUNNING）⇒ BLOCK

// warmupBehaviorAdapter 是一个可编排「预热轮失败、正式轮成功」的 Adapter。
//
// 刻意**不**实现 warmup.Supporter / warmup.GateDeclarer：
// Go 的接口实现是静态的，想表达「不声明」就必须不实现。
// 「声明不支持预热 / 声明 readiness gate」由下面的包装类型表达。
type warmupBehaviorAdapter struct {
	fakeAdapterBase

	// warmupResult / warmupErr 是预热轮（第一次 Benchmark）的返回。
	warmupResult *adapter.Result
	warmupErr    error
	// calls 是 Benchmark 被调用次数（1 = 只有预热轮）。
	calls int
	// roundValue 是正式轮返回的 throughput 值。
	roundValue float64
}

func (a *warmupBehaviorAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	a.calls++
	// 只有编排了「预热轮结果」时，第 1 次调用才代表预热轮。
	// 否则第 1 次调用就是第一个正式轮（用于「不应执行预热」的用例）。
	if a.calls == 1 && (a.warmupErr != nil || a.warmupResult != nil) {
		return a.warmupResult, a.warmupErr
	}
	v := a.roundValue
	if v == 0 {
		v = 100
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"throughput": {Value: v, Unit: "ops_per_sec"}},
	}, nil
}

// supportDeclarerAdapter 显式声明「是否支持预热」。
type supportDeclarerAdapter struct {
	*warmupBehaviorAdapter
	support bool
}

func (a *supportDeclarerAdapter) SupportsWarmup() bool { return a.support }

// gateDeclarerAdapter 显式声明「预热是 readiness 必要条件」。
type gateDeclarerAdapter struct {
	*warmupBehaviorAdapter
	gate bool
}

func (a *gateDeclarerAdapter) WarmupIsReadinessGate() bool { return a.gate }

var (
	_ warmup.Supporter    = (*supportDeclarerAdapter)(nil)
	_ warmup.GateDeclarer = (*gateDeclarerAdapter)(nil)
	_ adapter.Adapter     = (*warmupBehaviorAdapter)(nil)
)

// longRunningAdapter 是声明 Lifecycle=LONG_RUNNING 的 Adapter（长驻服务）。
type longRunningAdapter struct {
	*warmupBehaviorAdapter
}

func (a *longRunningAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID: "long-running",
		CapabilityProfile: &adapter.CapabilityProfile{
			Lifecycle:   adapter.LifecycleModeLongRunning,
			Workload:    adapter.WorkloadModeRequestStream,
			Correctness: adapter.CorrectnessModeBehavioral,
			Rollback:    adapter.RollbackModeVersioned,
		},
	}
}

func runWarmupCase(t *testing.T, a adapter.Adapter, workload Workload) (*BenchmarkResult, error) {
	t.Helper()
	e := NewEngineWithRounds(3)
	return e.RunBenchmark(a, &adapter.Context{}, workload, RunSpec{})
}

// TestWarmupRuleProgramNotStartedBlocks 覆盖规则 ①：程序未启动 ⇒ 阻断。
func TestWarmupRuleProgramNotStartedBlocks(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"关键词：program not started", errors.New("program not started: fork/exec ./app: no such file or directory")},
		{"关键词：程序未启动", errors.New("预热失败：程序未启动")},
		{"结构化码：PROGRAM_NOT_STARTED", warmup.NewCodedError(
			warmup.KindProgramNotStarted, "启动失败", errors.New("exit status 1"))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &warmupBehaviorAdapter{warmupErr: c.err}
			res, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
			if err == nil {
				t.Fatalf("预热「程序未启动」必须阻断，实际成功返回 res=%+v", res)
			}
			var blocked *warmup.BlockedError
			if !errors.As(err, &blocked) {
				t.Fatalf("阻断错误必须是 *warmup.BlockedError（可判别），实际 %T: %v", err, err)
			}
			if !warmup.IsBlockingKind(blocked.Kind) {
				t.Errorf("阻断类别应属于阻断集合，实际 %q", blocked.Kind)
			}
			if res != nil {
				t.Errorf("阻断时不应返回结果（避免上层把垃圾数据当成样本），实际 %+v", res)
			}
			if a.calls != 1 {
				t.Errorf("阻断后不得继续正式轮次，实际 Benchmark 调用 %d 次", a.calls)
			}
		})
	}
}

// TestWarmupRuleDependencyUnavailableBlocks 覆盖规则 ④：依赖/服务端不可用 ⇒ 阻断。
func TestWarmupRuleDependencyUnavailableBlocks(t *testing.T) {
	a := &warmupBehaviorAdapter{warmupErr: errors.New("dial tcp 10.0.0.1:6379: connect: connection refused")}
	_, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err == nil {
		t.Fatalf("预热阶段依赖不可达必须阻断，实际成功返回")
	}
	var blocked *warmup.BlockedError
	if !errors.As(err, &blocked) {
		t.Fatalf("应为 *warmup.BlockedError，实际 %T", err)
	}
	if blocked.Kind != warmup.KindDependency {
		t.Errorf("类别应为依赖不可用，实际 %q", blocked.Kind)
	}
}

// TestWarmupRuleFailureViaStatusBlocks 覆盖「err==nil 但 Status 非 SUCCESS」这一最易漏的形态。
func TestWarmupRuleFailureViaStatusBlocks(t *testing.T) {
	a := &warmupBehaviorAdapter{warmupResult: &adapter.Result{
		Status: adapter.StatusFailed,
		Error:  "program not started (adapter 内已判失败，但仍返回 Result)",
	}}
	_, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err == nil {
		t.Fatalf("预热 Result.Status=FAILED 且原因为程序未启动时必须阻断，实际成功返回")
	}
}

// TestWarmupRuleTransientDegradesAndRecords 覆盖规则 ②：
// 瞬时抖动 ⇒ 降级继续，且结论必须**落在结果里**（不能只写日志）。
func TestWarmupRuleTransientDegradesAndRecords(t *testing.T) {
	a := &warmupBehaviorAdapter{
		warmupErr:  errors.New("首轮预热 deadline exceeded"),
		roundValue: 120,
	}
	res, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err != nil {
		t.Fatalf("瞬时抖动不应阻断（策略 WARN_AND_CONTINUE），实际 %v", err)
	}
	if res.Status != StatusCompleted || res.Rounds != 3 {
		t.Fatalf("降级后应照常完成 3 轮，实际 status=%s rounds=%d", res.Status, res.Rounds)
	}
	if res.Warmup == nil {
		t.Fatalf("降级必须在结果里留下记录（warmup_degraded），实际 Warmup=nil")
	}
	if !res.Warmup.Degraded {
		t.Errorf("Warmup.Degraded 应为 true，实际 %+v", res.Warmup)
	}
	if res.Warmup.Policy != adapter.WarmupModeWarnAndContinue {
		t.Errorf("通用 Adapter 默认策略应为 WARN_AND_CONTINUE，实际 %q", res.Warmup.Policy)
	}
	if res.Warmup.Reason == "" {
		t.Errorf("降级必须带人可读原因")
	}
	if a.calls != 4 {
		t.Errorf("降级后应执行 1 次预热 + 3 次正式轮，实际 %d 次", a.calls)
	}
}

// TestWarmupRuleReadinessGateBlocks 覆盖规则 ③：Adapter 声明 readiness gate ⇒ 阻断，
// 即使策略是 WARN_AND_CONTINUE（策略不能覆盖能力声明）。
func TestWarmupRuleReadinessGateBlocks(t *testing.T) {
	a := &gateDeclarerAdapter{
		warmupBehaviorAdapter: &warmupBehaviorAdapter{
			warmupErr: errors.New("首轮预热 deadline exceeded"),
		},
		gate: true,
	}
	res, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err == nil {
		t.Fatalf("Adapter 声明预热是 readiness gate 且失败时必须阻断，实际成功返回 res=%+v", res)
	}
	if res != nil {
		t.Errorf("阻断时不应返回结果")
	}
}

// TestWarmupRuleLongRunningPolicyBlocks 覆盖规则 ⑦：
// 长驻服务（Lifecycle=LONG_RUNNING）的默认策略是 BLOCK_ON_NOT_READY ——
// 同样的「瞬时抖动」在通用 Adapter 上降级，在长驻服务上阻断。
func TestWarmupRuleLongRunningPolicyBlocks(t *testing.T) {
	a := &longRunningAdapter{warmupBehaviorAdapter: &warmupBehaviorAdapter{
		warmupErr: errors.New("首轮预热 deadline exceeded"),
	}}
	_, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err == nil {
		t.Fatalf("长驻服务（Lifecycle=LONG_RUNNING）的预热失败必须阻断，实际成功返回")
	}
	var blocked *warmup.BlockedError
	if !errors.As(err, &blocked) {
		t.Fatalf("应为 *warmup.BlockedError，实际 %T", err)
	}
	if blocked.Reason == "" {
		t.Errorf("阻断必须带原因")
	}
}

// TestWarmupRuleUnsupportedSkips 覆盖规则 ⑤：Adapter 声明不支持预热 ⇒ 跳过，不算失败。
func TestWarmupRuleUnsupportedSkips(t *testing.T) {
	a := &supportDeclarerAdapter{
		warmupBehaviorAdapter: &warmupBehaviorAdapter{},
		support:               false,
	}
	res, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err != nil {
		t.Fatalf("不支持预热不应算失败，实际 %v", err)
	}
	if res.Warmup == nil || !res.Warmup.Skipped {
		t.Fatalf("应记录为跳过，实际 %+v", res.Warmup)
	}
	if a.calls != 3 {
		t.Errorf("不支持预热时不应执行预热轮，正式轮应为 3 次，实际总调用 %d 次", a.calls)
	}
}

// TestWarmupRuleManifestNoneSkips 覆盖规则 ⑤ 的 manifest 声明形态。
func TestWarmupRuleManifestNoneSkips(t *testing.T) {
	a := &manifestNoneAdapter{warmupBehaviorAdapter: &warmupBehaviorAdapter{}}
	res, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err != nil {
		t.Fatalf("CapabilityProfile.Warmup=NONE 不应算失败，实际 %v", err)
	}
	if res.Warmup == nil || !res.Warmup.Skipped {
		t.Fatalf("应记录为跳过，实际 %+v", res.Warmup)
	}
	if a.calls != 3 {
		t.Errorf("Warmup=NONE 时不应执行预热轮，实际总调用 %d 次", a.calls)
	}
}

type manifestNoneAdapter struct {
	*warmupBehaviorAdapter
}

func (a *manifestNoneAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID: "no-warmup",
		CapabilityProfile: &adapter.CapabilityProfile{
			Warmup:      adapter.WarmupModeNone,
			Lifecycle:   adapter.LifecycleModeOneShot,
			Workload:    adapter.WorkloadModeInputArgs,
			Correctness: adapter.CorrectnessModeOutputCompare,
			Rollback:    adapter.RollbackModeVersioned,
		},
	}
}

// TestWarmupRuleUnknownKindWarnsButRecords 覆盖约束 ⑥：
// 认不出类别的失败按 WARN_AND_CONTINUE，但**必须记录**（不能静默）。
func TestWarmupRuleUnknownKindWarnsButRecords(t *testing.T) {
	a := &warmupBehaviorAdapter{warmupErr: errors.New("某种尚未登记的新失败形态")}
	res, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err != nil {
		t.Fatalf("认不出类别时应降级继续（不能阻断，也不能静默），实际 %v", err)
	}
	if res.Warmup == nil || !res.Warmup.Degraded {
		t.Fatalf("认不出的失败必须记为降级，实际 %+v", res.Warmup)
	}
	if res.Warmup.FailureKind != warmup.KindUnspecified {
		t.Errorf("认不出时 FailureKind 应如实留空（不得编造），实际 %q", res.Warmup.FailureKind)
	}
	if res.Warmup.Reason == "" {
		t.Errorf("必须记录原因：静默吞掉是本次要消灭的缺陷")
	}
}

// TestWarmupSuccessRecordsExecuted 验证预热成功时的记录（不留「降级」假信号）。
func TestWarmupSuccessRecordsExecuted(t *testing.T) {
	a := &warmupBehaviorAdapter{}
	res, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err != nil {
		t.Fatalf("预热成功不应失败: %v", err)
	}
	if res.Warmup == nil || !res.Warmup.Executed || res.Warmup.Degraded {
		t.Fatalf("预热成功应记录 executed 且不降级，实际 %+v", res.Warmup)
	}
	if a.calls != 4 {
		t.Errorf("应为 1 预热 + 3 正式轮，实际 %d", a.calls)
	}
}

// TestWarmupNoWarmupSecondsSkips 验证 WarmupSeconds=0 时不执行预热。
func TestWarmupNoWarmupSecondsSkips(t *testing.T) {
	a := &warmupBehaviorAdapter{}
	res, err := runWarmupCase(t, a, Workload{ID: "wl-1"})
	if err != nil {
		t.Fatalf("无预热不应失败: %v", err)
	}
	if res.Warmup == nil || !res.Warmup.Skipped {
		t.Fatalf("应记录跳过，实际 %+v", res.Warmup)
	}
	if a.calls != 3 {
		t.Errorf("WarmupSeconds=0 时不得执行预热轮，实际总调用 %d", a.calls)
	}
}

// TestWarmupStageRecorded 验证 Adapter 上报的结构化阶段信号被透出。
func TestWarmupStageRecorded(t *testing.T) {
	a := &warmupBehaviorAdapter{warmupResult: &adapter.Result{
		Status: adapter.StatusFailed,
		Error:  "首轮预热 busy",
		Data:   map[string]interface{}{warmup.StageKey: "FIRST_ROUND"},
	}}
	res, err := runWarmupCase(t, a, Workload{ID: "wl-1", WarmupSeconds: 1})
	if err != nil {
		t.Fatalf("未登记类别的失败应降级: %v", err)
	}
	if res.Warmup.FailureStage != warmup.StageFirstRound {
		t.Errorf("应透出结构化阶段 FIRST_ROUND，实际 %q", res.Warmup.FailureStage)
	}
}

// TestRunBenchmarkNilResultIsContractedNotPanic 覆盖一条**未被测试的**真 bug。
//
// 背景：Adapter 返回 (nil, nil) 违反契约（应返回 result 或 error）。
// 修前实现直接读 m.Status ⇒ nil 指针 panic ⇒ 整个 Runner 崩溃，
// 而调用方拿不到任何可判别的失败原因。
//
// 为什么单独写这条：工程师修了这个 bug 但**没有测试**覆盖它
// （变异「删掉 nil 守卫」跑全量仍然全绿）。修了没测 = 下次重构会被删掉。
func TestRunBenchmarkNilResultIsContractedNotPanic(t *testing.T) {
	// 契约违规的 Adapter：返回 (nil, nil)
	a := &nilResultAdapter{}

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Adapter 返回 (nil, nil) 时 RunBenchmark panic 了: %v\n栈:\n%s\n"+
				"契约违规应该变成可判别的错误，而不是让整个 Runner 崩溃", r, debug.Stack())
		}
	}()

	actx := &adapter.Context{ProgramID: "p", WorkDir: t.TempDir()}
	wl := Workload{ID: "wl", WarmupSeconds: 0}
	_, err := NewEngineWithRounds(1).RunBenchmark(a, actx, wl, RunSpec{ExperimentID: "e1", CandidateID: "c1"})

	if err == nil {
		t.Fatal("Adapter 返回 (nil, nil) 却成功返回：契约违规没有被发现")
	}
}

// nilResultAdapter 每次 Benchmark 都返回 (nil, nil)。
type nilResultAdapter struct {
	adapter.Adapter // 嵌入接口，只覆盖 Benchmark
}

func (n *nilResultAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	return nil, nil
}

// ValidateCorrectness 必须显式实现：嵌入 nil 接口时调用它会 panic，
// 那不是被测的契约违规路径，会污染测试结论。
func (n *nilResultAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

// Describe 同样必须显式实现：嵌入 nil 接口时 a.Describe() 会得到 nil manifest，
// 而 warmup.CapabilityOf 要读它。这不是本测试要验证的契约违规路径。
func (n *nilResultAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{AdapterID: "nil-result", Version: "1.0", SDKVersion: "1.0",
		Type: adapter.AdapterTypeLanguage, Language: "go",
		Capabilities: []string{adapter.CapBenchmark}}
}

// TestRunBenchmarkNilCorrectnessIsContractedNotPanic 覆盖**第三条**契约违规路径。
//
// 与 m == nil 是不同路径：ValidateCorrectness 返回 (nil, nil) 时，
// 修前读 pre.Status 直接 panic。
//
// 为什么必须单独测：我删掉 pre==nil 守卫跑全量时仍然全绿 ——
// 说明这条守卫没有任何测试保护。三条路径（pre / m / warmup）各自独立，
// 保护一条不等于保护另一条。
func TestRunBenchmarkNilCorrectnessIsContractedNotPanic(t *testing.T) {
	a := &nilCorrectnessAdapter{}

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("ValidateCorrectness 返回 (nil, nil) 时 panic 了: %v\n"+
				"契约违规应变成可判别错误", r)
		}
	}()

	actx := &adapter.Context{ProgramID: "p", WorkDir: t.TempDir()}
	_, err := NewEngineWithRounds(1).RunBenchmark(a, actx,
		Workload{ID: "wl"}, RunSpec{ExperimentID: "e1", CandidateID: "c1"})
	if err == nil {
		t.Fatal("ValidateCorrectness 返回 (nil, nil) 却成功返回：契约违规未被发现")
	}
}

// nilCorrectnessAdapter 的 ValidateCorrectness 返回 (nil, nil)。
type nilCorrectnessAdapter struct{ adapter.Adapter }

func (n *nilCorrectnessAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{AdapterID: "nil-correctness", Version: "1.0", SDKVersion: "1.0",
		Type: adapter.AdapterTypeLanguage, Language: "go",
		Capabilities: []string{adapter.CapBenchmark}}
}

func (n *nilCorrectnessAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return nil, nil // 契约违规
}

func (n *nilCorrectnessAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"throughput": {Value: 100}}}, nil
}
