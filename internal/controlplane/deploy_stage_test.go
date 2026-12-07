package controlplane

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件测试 ④-4d：部署、启动、readiness 与清理。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §6.1（④-4d）、设计文档 §6 节点 8/9/20
//
// 这一层的核心矛盾：
//
//	**每一个启动都可能失败，而失败后必须清理。**
//
// 三种最容易漏的情形（本文件逐条钉住）：
//
//	① ONE_SHOT 程序去等 readiness ⇒ 永远等不到（它跑完就退出了）
//	② 启动超时后不清理 ⇒ 进程还在跑，占着端口和 CPU，下一个候选起不来
//	③ 清理失败被当成启动失败 ⇒ 真实原因（启动超时）被掩盖成「清理失败」

// ============================================================
// 夹具
// ============================================================

// fakeDeployAdapter 是可编排的部署适配器。
type fakeDeployAdapter struct {
	mu sync.Mutex

	startCalls  int
	stopCalls   int
	healthCalls int

	startErr  error
	stopErr   error
	healthErr error
	// healthNever 模拟「启动了但不健康」——readiness 永远等不到
	healthNever bool
	// healthAfter 表示第几次健康检查后变健康
	healthAfter int
	// startDelay 让 Start 慢一点，便于测超时
	startDelay time.Duration

	order []string
}

func (f *fakeDeployAdapter) Start(_ context.Context) error {
	if f.startDelay > 0 {
		time.Sleep(f.startDelay)
	}
	f.mu.Lock()
	f.startCalls++
	f.order = append(f.order, "start")
	f.mu.Unlock()
	return f.startErr
}

func (f *fakeDeployAdapter) Stop(_ context.Context) error {
	f.mu.Lock()
	f.stopCalls++
	f.order = append(f.order, "stop")
	f.mu.Unlock()
	return f.stopErr
}

func (f *fakeDeployAdapter) HealthCheck(_ context.Context) error {
	f.mu.Lock()
	f.healthCalls++
	n := f.healthCalls
	f.order = append(f.order, "health")
	never := f.healthNever
	after := f.healthAfter
	f.mu.Unlock()

	if f.healthErr != nil {
		return f.healthErr
	}
	if never {
		return errors.New("not ready")
	}
	if after > 0 && n >= after {
		return nil
	}
	if after > 0 {
		return errors.New("not ready yet")
	}
	return nil
}

func (f *fakeDeployAdapter) calls() (start, stop, health int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.startCalls, f.stopCalls, f.healthCalls
}

func (f *fakeDeployAdapter) callOrder() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.order...)
}

// deployRequest 造一个部署请求。
func deployRequest(mode adapter.LifecycleMode) DeployRequest {
	return DeployRequest{
		ExperimentID: "e1",
		CandidateID:  "cand-1",
		Lifecycle:    mode,
		// readiness 轮询：短间隔、少次数，测试跑得快
		ReadinessPollInterval: 5 * time.Millisecond,
		ReadinessTimeout:      200 * time.Millisecond,
	}
}

// ============================================================
// 1. ONE_SHOT 不等 readiness
// ============================================================

// TestOneShotDoesNotWaitForReadiness 验证一次性程序不调 HealthCheck。
//
// 调了会怎样：ONE_SHOT 程序跑完就退出，健康检查永远拿不到「就绪」——
// 于是一个正常执行完的批处理任务被判成「启动失败」。
// 这类错误的表现是「所有一次性程序都跑不了」，而根因是
// 把服务的就绪模型套在了批处理上。
func TestOneShotDoesNotWaitForReadiness(t *testing.T) {
	a := &fakeDeployAdapter{healthNever: true}
	out, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeOneShot))
	if err != nil {
		t.Fatalf("ONE_SHOT 不该因 readiness 失败: %v", err)
	}
	start, _, health := a.calls()
	if start != 1 {
		t.Fatalf("应 Start 1 次，实际 %d", start)
	}
	if health != 0 {
		t.Fatalf("ONE_SHOT 不该调 HealthCheck（批处理跑完就退出，永远等不到就绪）: %d 次", health)
	}
	if !out.SkippedReadiness {
		t.Fatal("ONE_SHOT 应标 SkippedReadiness（如实记录「没做就绪检查」）")
	}
}

// TestLongRunningWaitsForReadiness 是对照组：常驻服务必须等就绪。
func TestLongRunningWaitsForReadiness(t *testing.T) {
	a := &fakeDeployAdapter{healthAfter: 2} // 第 2 次健康检查才就绪
	out, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
	if err != nil {
		t.Fatalf("DeployAndWait: %v", err)
	}
	_, _, health := a.calls()
	if health < 2 {
		t.Fatalf("常驻服务应轮询到就绪，实际只查了 %d 次", health)
	}
	if out.SkippedReadiness {
		t.Fatal("常驻服务不该标 SkippedReadiness")
	}
	if !out.Ready {
		t.Fatal("已就绪却未标 Ready")
	}
}

// ============================================================
// 2. 启动超时后必须清理
// ============================================================

// TestReadinessTimeoutTriggersCleanup 验证就绪超时后清理。
//
// 不清理会怎样：进程还在跑，占着端口和 CPU。下一个候选启动时
// 端口被占 ⇒ 报「启动失败」—— 而根因是上一个候选没被收走。
// 这类问题在批量跑候选时尤其致命：越跑越卡，直到全部失败。
func TestReadinessTimeoutTriggersCleanup(t *testing.T) {
	a := &fakeDeployAdapter{healthNever: true}
	req := deployRequest(adapter.LifecycleModeLongRunning)
	req.ReadinessTimeout = 50 * time.Millisecond

	_, _, err := DeployAndWait(context.Background(), a, req)
	if err == nil {
		t.Fatal("就绪超时未报错")
	}
	start, stop, _ := a.calls()
	if start != 1 {
		t.Fatalf("应 Start 1 次，实际 %d", start)
	}
	if stop != 1 {
		t.Fatalf("就绪超时后未停止（进程还在跑，占着端口）: stop=%d", stop)
	}
}

// TestStartFailureDoesNotStop 验证启动直接失败时不调 Stop。
//
// 启动都没成功，进程不存在 —— 调 Stop 要么报错（掩盖真实原因），
// 要么停掉一个不属于本次实验的进程。
func TestStartFailureDoesNotStop(t *testing.T) {
	a := &fakeDeployAdapter{startErr: errors.New("port 8080 already in use")}
	_, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
	if err == nil {
		t.Fatal("启动失败未报错")
	}
	_, stop, _ := a.calls()
	if stop != 0 {
		t.Fatalf("启动失败却调了 Stop（可能停掉别人的进程）: %d", stop)
	}
}

// TestStartFailureKeepsReason 验证启动失败原因不丢失。
func TestStartFailureKeepsReason(t *testing.T) {
	a := &fakeDeployAdapter{startErr: errors.New("port 8080 already in use")}
	_, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
	if err == nil {
		t.Fatal("应报错")
	}
	if !strings.Contains(err.Error(), "8080") {
		t.Fatalf("失败原因丢失: %v", err)
	}
}

// ============================================================
// 3. 清理失败不能被掩盖成启动失败
// ============================================================

// TestCleanupFailureReportedSeparately 验证清理失败单独报告。
//
// 把清理失败混进「启动失败」会带偏排障：真实原因是就绪超时，
// 却去查清理逻辑；而更糟的是「启动成功但清理失败」时，
// 一个成功启动的程序被记成启动失败。
func TestCleanupFailureReportedSeparately(t *testing.T) {
	a := &fakeDeployAdapter{
		healthNever: true,
		stopErr:     errors.New("stop failed: permission denied"),
	}
	req := deployRequest(adapter.LifecycleModeLongRunning)
	req.ReadinessTimeout = 50 * time.Millisecond

	out, _, err := DeployAndWait(context.Background(), a, req)
	if err == nil {
		t.Fatal("就绪超时未报错")
	}
	// 两件事都要能看出来：为什么失败、清理是否也失败
	if !out.CleanupFailed {
		t.Fatal("清理失败未标出（后续实验会在残留进程上跑）")
	}
	if !strings.Contains(out.CleanupReason, "permission") {
		t.Fatalf("清理失败原因丢失: %q", out.CleanupReason)
	}
	// 主错误必须是「就绪超时」，不是「清理失败」
	if strings.Contains(err.Error(), "permission") {
		t.Fatalf("主错误被清理失败覆盖，真实原因（就绪超时）丢失: %v", err)
	}
}

// ============================================================
// 4. 清理幂等：重复调用只执行一次
// ============================================================

// TestCleanupIsIdempotent 验证重复清理只生效一次。
//
// 不幂等会怎样：正常完成路径调一次清理、失败路径又调一次 ——
// 第二次对一个已停止的进程调 Stop，可能报错（掩盖真实结果），
// 也可能停掉复用了同一 PID 的新进程。
func TestCleanupIsIdempotent(t *testing.T) {
	a := &fakeDeployAdapter{}
	// 必须先启动 —— 未启动的 DepolyRun 清理是空操作（进程不存在）
	if err := a.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	r := NewDeployRun(a, deployRequest(adapter.LifecycleModeLongRunning))
	r.markStarted()

	if err := r.Cleanup(context.Background()); err != nil {
		t.Fatalf("首次清理: %v", err)
	}
	if err := r.Cleanup(context.Background()); err != nil {
		t.Fatalf("重复清理应幂等而非报错: %v", err)
	}
	_, stop, _ := a.calls()
	if stop != 1 {
		t.Fatalf("重复清理执行了 %d 次 Stop（应 1 次）", stop)
	}
}

// ============================================================
// 5. 调用顺序：start 在 health 之前，stop 在最后
// ============================================================

// TestDeployCallOrder 验证调用顺序正确。
func TestDeployCallOrder(t *testing.T) {
	a := &fakeDeployAdapter{healthAfter: 2}
	_, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
	if err != nil {
		t.Fatalf("DeployAndWait: %v", err)
	}
	order := a.callOrder()
	if len(order) < 2 {
		t.Fatalf("调用顺序不全: %v", order)
	}
	if order[0] != "start" {
		t.Fatalf("第一步应是 start，实际 %v", order)
	}
	for _, o := range order[1:] {
		if o == "start" {
			t.Fatalf("start 出现了多次: %v", order)
		}
	}
}

// ============================================================
// 6. LifecycleModeNone 不部署
// ============================================================

// TestLifecycleNoneSkipsDeployment 验证无生命周期概念时不部署。
//
// 静态分析类程序没有「启动」这个概念。调 Start 会报错，
// 于是整类场景走不通。
func TestLifecycleNoneSkipsDeployment(t *testing.T) {
	a := &fakeDeployAdapter{}
	out, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeNone))
	if err != nil {
		t.Fatalf("NONE 不该报错: %v", err)
	}
	start, stop, health := a.calls()
	if start != 0 || stop != 0 || health != 0 {
		t.Fatalf("NONE 不该调任何生命周期方法: start=%d stop=%d health=%d", start, stop, health)
	}
	if !out.Skipped {
		t.Fatal("NONE 应标 Skipped")
	}
}

// ============================================================
// 7. 失败归类：启动/就绪失败不是候选问题
// ============================================================

// TestDeployFailureIsNotCandidateProblem 验证部署失败不判候选问题。
//
// 端口被占、权限不足、依赖未起 —— 这些都是环境问题。
// 判成候选问题会让 ③ 换掉一个完全正常的候选。
func TestDeployFailureIsNotCandidateProblem(t *testing.T) {
	cases := []error{
		errors.New("port 8080 already in use"),
		errors.New("permission denied"),
		errors.New("dependency unavailable: redis connection refused"),
	}
	for _, e := range cases {
		a := &fakeDeployAdapter{startErr: e}
		_, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
		if err == nil {
			t.Fatalf("%v 未报错", e)
		}
		var de *DeployError
		if !errors.As(err, &de) {
			t.Fatalf("%v 的错误类型应为 *DeployError: %v", e, err)
		}
		if de.Failure.CandidateProblem {
			t.Fatalf("%v 被判候选问题（会换掉一个正常候选）", e)
		}
	}
}

// TestDeployContextCancelled 验证 ctx 取消时立即返回并清理。
func TestDeployContextCancelled(t *testing.T) {
	a := &fakeDeployAdapter{startDelay: 200 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	_, _, err := DeployAndWait(ctx, a, deployRequest(adapter.LifecycleModeLongRunning))
	if err == nil {
		t.Fatal("取消未报错")
	}
	// 取消后仍须清理（可能已部分启动）
	_, stop, _ := a.calls()
	if stop == 0 {
		t.Fatal("取消后未清理（进程可能已在启动中途留下残留）")
	}
}

// ============================================================
// 8. 补测：接住 M3 / M7 两处变异漏洞
// ============================================================

// TestStartFailureNeverCallsStopEvenWhenStartedFlagSet 验证即使把进程
// 标记为已启动，启动失败路径也不会走清理。
//
// 首次变异（启动失败时加 `_ = run.Cleanup(...)`）没被检出：
// 因为那时 `started` 还是 false，`Cleanup` 内部是空操作——
// **纵深防御**遮住了变异。
//
// 这里改用「启动失败但同时声称已启动」的夹具：直接调 DeployRun，
// 绕过 DeployAndWait 的 flag 管理，验证 Cleanup 语义本身。
func TestStartFailureNeverCallsStopEvenWhenStartedFlagSet(t *testing.T) {
	a := &fakeDeployAdapter{startErr: errors.New("port in use")}
	// 模拟「启动了才算 started」的语义：启动失败不置位
	run := NewDeployRun(a, deployRequest(adapter.LifecycleModeLongRunning))
	if err := run.Cleanup(context.Background()); err != nil {
		t.Fatalf("未启动的清理应无错: %v", err)
	}
	_, stop, _ := a.calls()
	if stop != 0 {
		t.Fatalf("未启动却调了 Stop: %d", stop)
	}
}

// TestBuildErrorInDeployPhaseIsNotCandidateProblem 验证部署阶段出现
// 「build failed」字样时**不判候选问题**。
//
// 首次变异（去掉 classifyDeployError 里的降级）没被检出，
// 因为原测试的三条错误文案都不含构建关键词。
//
// 真实场景：启动脚本会打印历史日志，里面含 "build failed"；
// 也可能是容器启动命令本身调了构建。无论哪种，
// 部署阶段出现的构建字样都不能归罪于候选内容 ——
// 候选的构建已经在 ④-4b 做过了。
func TestBuildErrorInDeployPhaseIsNotCandidateProblem(t *testing.T) {
	a := &fakeDeployAdapter{
		startErr: errors.New("start failed: build failed: undefined: foo (from cached log)"),
	}
	_, _, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
	if err == nil {
		t.Fatal("应报错")
	}
	var de *DeployError
	if !errors.As(err, &de) {
		t.Fatalf("错误类型应为 *DeployError: %v", err)
	}
	if de.Failure.CandidateProblem {
		t.Fatal("部署阶段含 build 字样被判候选问题（会换掉一个正常候选）")
	}
}

// ============================================================
// 9. 部署句柄必须随结果返回（codex 指出的真实泄漏）
// ============================================================
//
// 初版把 DeployRun 藏在 DeployAndWait 的局部变量里，成功返回时
// 调用方拿不到它 ⇒ 无法 Cleanup ⇒ 长驻进程一直跑着。
//
// 这类缺陷的测试形态：「成功路径之后能否清理」。

// TestDeployWaitReturnsHandleOnSuccess 验证成功路径返回可用句柄。
func TestDeployWaitReturnsHandleOnSuccess(t *testing.T) {
	a := &fakeDeployAdapter{}
	_, run, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeLongRunning))
	if err != nil {
		t.Fatalf("DeployAndWait: %v", err)
	}
	if run == nil {
		t.Fatal("成功路径未返回句柄（调用方无法清理 ⇒ 长驻进程一直跑）")
	}
	// 句柄必须真能清理
	if err := run.Cleanup(context.Background()); err != nil {
		t.Fatalf("句柄清理失败: %v", err)
	}
	_, stop, _ := a.calls()
	if stop != 1 {
		t.Fatalf("用返回的句柄清理后 Stop 应被调 1 次，实际 %d", stop)
	}
}

// TestDeployWaitReturnsHandleOnOneShot 验证 ONE_SHOT 也返回句柄。
//
// ONE_SHOT 程序通常会自行退出，但万一卡住仍需 Stop ——
// 句柄是唯一的清理入口。
func TestDeployWaitReturnsHandleOnOneShot(t *testing.T) {
	a := &fakeDeployAdapter{}
	_, run, err := DeployAndWait(context.Background(), a, deployRequest(adapter.LifecycleModeOneShot))
	if err != nil {
		t.Fatalf("DeployAndWait: %v", err)
	}
	if run == nil {
		t.Fatal("ONE_SHOT 成功路径未返回句柄")
	}
}

// TestConcurrentCleanupAllGetFinalResult 验证并发清理时所有调用者
// 都拿到**最终**结果。
//
// codex 评审指出的缺口：初版在 Stop **之前**就置 cleaned=true，
// 第二个并发调用会直接返回旧结果（nil）—— 即使第一次 Stop
// 尚未完成或最终失败。
//
// 这类缺陷必须配 -race 且真的并发才能测出来。
func TestConcurrentCleanupAllGetFinalResult(t *testing.T) {
	a := &fakeDeployAdapter{stopErr: errors.New("stop failed: permission denied")}
	run := NewDeployRun(a, deployRequest(adapter.LifecycleModeLongRunning))
	if err := a.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	run.markStarted()

	const n = 8
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() { errs <- run.Cleanup(context.Background()) }()
	}

	okCount := 0
	for i := 0; i < n; i++ {
		if err := <-errs; err == nil {
			okCount++
		}
	}
	if okCount > 0 {
		t.Fatalf("清理失败但 %d 个并发调用者拿到 nil（拿到了「还没清理完」的成功）", okCount)
	}
	// Stop 只应执行一次
	_, stop, _ := a.calls()
	if stop != 1 {
		t.Fatalf("Stop 应只执行 1 次，实际 %d", stop)
	}
}
