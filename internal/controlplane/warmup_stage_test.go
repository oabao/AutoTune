package controlplane

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件测试 ④-5a：预热策略与 readiness 结果。
//
// 依据：用户拍板（docs/archive/superseded/phase-4-consensus.md §1.2）
//
// 用户拍板：**按错误类型分流**，不一律阻断也不一律忽略。
//
//	程序未启动 / 依赖不可达 / 部署失败  ⇒ 阻断，判 INFRASTRUCTURE_INVALID
//	瞬时抖动，且正式轮次正常、正确性通过 ⇒ 记 warmup_degraded 后继续
//	Adapter 声明预热是 readiness gate 且未就绪 ⇒ 阻断
//	Adapter 不支持预热                      ⇒ 跳过，不算失败
//
// 为什么必须分流——
//
//	一律忽略（现状 `_, _ = a.Benchmark(actx)`）时：
//	  程序根本没起来，后面 3 轮全是垃圾数据，而报告看起来完全正常。
//	一律阻断时：
//	  一次瞬时抖动就废掉整次实验，重试预算消耗变快，
//	  而抖动的成因往往与候选无关（宿主机噪声、GC 时机）。

// ============================================================
// 夹具
// ============================================================

// warmupAdapter 是可编排的预热适配器。
type warmupAdapter struct {
	// calls 记录预热被调用次数
	calls int
	// err 是预热返回的错误
	err error
	// result 是预热返回的结果
	result *adapter.Result
	// supported 表示适配器是否支持预热
	supported bool
	// isReadinessGate 表示预热是 readiness 的必要步骤
	isReadinessGate bool
}

func (w *warmupAdapter) Warmup(_ context.Context) (*adapter.Result, error) {
	w.calls++
	if w.err != nil {
		return nil, w.err
	}
	if w.result != nil {
		return w.result, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

func (w *warmupAdapter) WarmupIsReadinessGate() bool          { return w.isReadinessGate }
func (w *warmupAdapter) SupportsWarmup() bool                 { return w.supported }

// warmupInput 造一个预热输入。
func warmupInput() WarmupInput {
	return WarmupInput{
		ExperimentID:  "e1",
		WarmupSeconds: 10,
		// 默认策略：通用程序告警继续
		Policy: WarmupPolicyWarnAndContinue,
	}
}

// ============================================================
// 1. 不支持预热 ⇒ 跳过，不算失败
// ============================================================

// TestWarmupUnsupportedIsSkipped 验证不支持预热时跳过。
//
// 判成失败会怎样：所有不支持预热的适配器（占多数）的实验
// 都被判失败 —— 而它们本来就没有「预热」这个概念。
func TestWarmupUnsupportedIsSkipped(t *testing.T) {
	a := &warmupAdapter{supported: false}
	out, err := RunWarmup(context.Background(), a, warmupInput())
	if err != nil {
		t.Fatalf("不支持预热却报错: %v", err)
	}
	if !out.Skipped {
		t.Fatal("不支持预热应标 Skipped")
	}
	if a.calls != 0 {
		t.Fatalf("不支持预热却调了 %d 次", a.calls)
	}
	if out.Degraded {
		t.Fatal("跳过不该标 Degraded")
	}
}

// TestWarmupSkippedWhenNoWarmupSeconds 验证 WarmupSeconds=0 时跳过。
func TestWarmupSkippedWhenNoWarmupSeconds(t *testing.T) {
	a := &warmupAdapter{supported: true}
	in := warmupInput()
	in.WarmupSeconds = 0
	out, err := RunWarmup(context.Background(), a, in)
	if err != nil {
		t.Fatalf("RunWarmup: %v", err)
	}
	if !out.Skipped {
		t.Fatal("WarmupSeconds=0 应标 Skipped")
	}
	if a.calls != 0 {
		t.Fatalf("不该调预热: %d", a.calls)
	}
}

// ============================================================
// 2. 成功路径
// ============================================================

// TestWarmupSuccessIsClean 验证预热成功时状态干净。
func TestWarmupSuccessIsClean(t *testing.T) {
	a := &warmupAdapter{supported: true}
	out, err := RunWarmup(context.Background(), a, warmupInput())
	if err != nil {
		t.Fatalf("RunWarmup: %v", err)
	}
	if out.Skipped || out.Degraded || out.Blocked {
		t.Fatalf("成功路径不该有任何标记: %+v", out)
	}
	if a.calls != 1 {
		t.Fatalf("应调预热 1 次，实际 %d", a.calls)
	}
}

// ============================================================
// 3. 阻断类失败：程序未启动 / 依赖不可达 / readiness gate
// ============================================================

// TestWarmupProgramNotStartedBlocks 验证「程序未启动」阻断。
//
// 这是最危险的一种：预热时程序就没起来，后面 3 轮全是垃圾数据，
// 而报告看起来完全正常 —— 因为每轮都「成功」返回了数字。
func TestWarmupProgramNotStartedBlocks(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		err:       errors.New("program not started: process exited with code 1"),
	}
	out, err := RunWarmup(context.Background(), a, warmupInput())
	if err == nil {
		t.Fatal("程序未启动却未阻断（后面 3 轮全是垃圾数据）")
	}
	if !out.Blocked {
		t.Fatal("未标 Blocked")
	}
	var we *WarmupError
	if !errors.As(err, &we) {
		t.Fatalf("错误类型应为 *WarmupError: %v", err)
	}
	if we.Failure.Status != experiment.ExperimentInfrastructureInvalid {
		t.Fatalf("应判 INFRASTRUCTURE_INVALID，实际 %s", we.Failure.Status)
	}
}

// TestWarmupDependencyUnavailableBlocks 验证依赖不可达阻断。
func TestWarmupDependencyUnavailableBlocks(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		err:       errors.New("dependency unavailable: redis connection refused"),
	}
	out, err := RunWarmup(context.Background(), a, warmupInput())
	if err == nil {
		t.Fatal("依赖不可达却未阻断")
	}
	if !out.Blocked {
		t.Fatal("未标 Blocked")
	}
	var we *WarmupError
	errors.As(err, &we)
	if we.Failure.InvalidKind != InvalidDependency {
		t.Fatalf("应带 InvalidDependency，实际 %q", we.Failure.InvalidKind)
	}
}

// TestWarmupReadinessGateFailureBlocks 验证 readiness gate 未就绪阻断。
//
// 与「瞬时抖动」的区别：适配器**声明**预热是就绪的必要步骤，
// 那么预热没成功就意味着程序没准备好 —— 这时继续跑毫无意义。
func TestWarmupReadinessGateFailureBlocks(t *testing.T) {
	a := &warmupAdapter{
		supported:       true,
		isReadinessGate: true,
		err:             errors.New("timeout waiting for warmup"),
	}
	out, err := RunWarmup(context.Background(), a, warmupInput())
	if err == nil {
		t.Fatal("readiness gate 未就绪却未阻断")
	}
	if !out.Blocked {
		t.Fatal("未标 Blocked")
	}
}

// TestWarmupReadinessGateFailureBlocksUnderWarnPolicy 验证
// readiness gate 的阻断**优先于**策略设置。
//
// 策略是 WARN_AND_CONTINUE 但适配器声明预热是就绪必要条件时，
// 仍必须阻断 —— 策略不能覆盖能力声明。
func TestWarmupReadinessGateFailureBlocksUnderWarnPolicy(t *testing.T) {
	a := &warmupAdapter{
		supported:       true,
		isReadinessGate: true,
		err:             errors.New("timeout"),
	}
	in := warmupInput()
	in.Policy = WarmupPolicyWarnAndContinue

	out, err := RunWarmup(context.Background(), a, in)
	if err == nil {
		t.Fatal("readiness gate 失败被 WARN 策略放行（策略覆盖了能力声明）")
	}
	if !out.Blocked {
		t.Fatal("未标 Blocked")
	}
}

// ============================================================
// 4. 降级类失败：瞬时抖动
// ============================================================

// TestWarmupTransientFailureDegrades 验证瞬时抖动降级继续。
//
// 判成阻断会怎样：一次宿主噪声就废掉整次实验，
// 重试预算消耗变快，而抖动的成因往往与候选无关。
func TestWarmupTransientFailureDegrades(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		err:       errors.New("transient: connection reset by peer"),
	}
	out, err := RunWarmup(context.Background(), a, warmupInput())
	if err != nil {
		t.Fatalf("瞬时抖动却阻断: %v", err)
	}
	if !out.Degraded {
		t.Fatal("瞬时抖动应标 Degraded（报告里要能看出「预热本该更充分」）")
	}
	if out.Blocked {
		t.Fatal("不该标 Blocked")
	}
	if out.Reason == "" {
		t.Fatal("降级没有原因说明")
	}
}

// TestWarmupPolicyBlockOnNotReadyBlocks 验证 BLOCK 策略下抖动也阻断。
//
// 长驻服务、分布式适配器需要更严格的策略：
// 它们的预热不是「优化」，而是「建立连接/加载缓存」的必要步骤。
func TestWarmupPolicyBlockOnNotReadyBlocks(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		err:       errors.New("transient: connection reset"),
	}
	in := warmupInput()
	in.Policy = WarmupPolicyBlockOnNotReady

	out, err := RunWarmup(context.Background(), a, in)
	if err == nil {
		t.Fatal("BLOCK 策略下抖动却放行")
	}
	if !out.Blocked {
		t.Fatal("未标 Blocked")
	}
}

// ============================================================
// 5. 降级必须被记录到结果里（不能只存在于返回值）
// ============================================================

// TestWarmupDegradedIsRecordedInResult 验证降级标记随结果传递。
//
// 只存在于中间返回值时，最终报告里看不到「这次预热是降级的」——
// 而用户看到的是一个完整成功的结果。
func TestWarmupDegradedIsRecordedInResult(t *testing.T) {
	out, _ := RunWarmup(context.Background(), &warmupAdapter{
		supported: true, err: errors.New("transient: reset"),
	}, warmupInput())

	if len(out.Qualifications()) == 0 {
		t.Fatal("降级没有留下可追溯的说明")
	}
	if !strings.Contains(strings.Join(out.Qualifications(), " "), "预热") {
		t.Fatalf("说明里没提预热: %v", out.Qualifications())
	}
}

// ============================================================
// 6. 方向性：认不出的预热失败判降级还是阻断
// ============================================================

// TestUnknownWarmupFailureFollowsPolicy 验证未识别的预热失败按策略处理。
//
// 与 ④-3 的方向一致（认不出判 infra 可重试），但预热这里有个额外考量：
// 预热本身不采数据，失败的影响是「样本可能偏冷」而非「数据无效」。
// 所以 WARN 策略下判降级更合适 —— 真正无效的数据会在
// 正式轮次的正确性检查里暴露。
func TestUnknownWarmupFailureFollowsPolicy(t *testing.T) {
	in := warmupInput()
	in.Policy = WarmupPolicyWarnAndContinue

	out, err := RunWarmup(context.Background(), &warmupAdapter{
		supported: true, err: errors.New("something unexpected"),
	}, in)
	if err != nil {
		t.Fatalf("WARN 策略下未知失败应降级而非阻断: %v", err)
	}
	if !out.Degraded {
		t.Fatal("应标 Degraded")
	}
}

// TestWarmupResultStatusFailureBlocks 验证预热返回非 success 状态时阻断。
//
// err 为 nil 但 Status=FAILED 是最容易漏的一处：
// 只看 err 的实现会当成预热成功。
func TestWarmupResultStatusFailureBlocks(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		result: &adapter.Result{
			Status: adapter.StatusFailed,
			Error:  "program crashed during warmup",
		},
	}
	out, err := RunWarmup(context.Background(), a, warmupInput())
	if err == nil {
		t.Fatal("预热返回 FAILED 却未阻断（只看 err 会漏掉这处）")
	}
	if !out.Blocked {
		t.Fatal("未标 Blocked")
	}
}

// ============================================================
// 7. 阻断决策与责任归属分离（codex 评审）
// ============================================================
//
// 一律归 infra 会让「候选代码 panic」被当成机器问题，
// 于是同一个 panic 候选被无限重试 —— 每次都是同样的崩溃。

// TestCandidatePanicIsAttributedToCandidate 验证候选代码 panic 归罪候选。
func TestCandidatePanicIsAttributedToCandidate(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		err:       errors.New("panic: runtime error: index out of range [5] with length 3"),
	}
	out, err := RunWarmup(context.Background(), a, warmupInput())
	if err == nil {
		t.Fatal("panic 未阻断")
	}
	if !out.Blocked {
		t.Fatal("未标 Blocked")
	}
	var we *WarmupError
	if !errors.As(err, &we) {
		t.Fatalf("错误类型应为 *WarmupError: %v", err)
	}
	if !we.Failure.CandidateProblem {
		t.Fatal("候选代码 panic 未归罪候选（会被当成机器问题无限重试同一个崩溃）")
	}
}

// TestWorkerCrashIsNotCandidateProblem 验证 Worker 崩溃不归罪候选。
//
// 与候选 panic 相反：这是环境问题。归罪候选会让好候选被永久淘汰。
func TestWorkerCrashIsNotCandidateProblem(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		err:       errors.New("worker crashed: container killed unexpectedly"),
	}
	_, err := RunWarmup(context.Background(), a, warmupInput())
	if err == nil {
		t.Fatal("应阻断")
	}
	var we *WarmupError
	errors.As(err, &we)
	if we.Failure.CandidateProblem {
		t.Fatal("Worker 崩溃被判候选问题（好候选会被永久淘汰）")
	}
}

// TestUnknownCrashDefaultsToInfra 验证认不出的崩溃不归罪候选。
//
// 方向与全局规则一致：归罪候选不可修复，宁可多试一次。
func TestUnknownCrashDefaultsToInfra(t *testing.T) {
	a := &warmupAdapter{
		supported: true,
		err:       errors.New("program crashed for an unknown reason"),
	}
	_, err := RunWarmup(context.Background(), a, warmupInput())
	if err == nil {
		t.Fatal("应阻断（crashed 在阻断词表里）")
	}
	var we *WarmupError
	errors.As(err, &we)
	if we.Failure.CandidateProblem {
		t.Fatal("未识别的崩溃被判候选问题（不可修复方向）")
	}
}
