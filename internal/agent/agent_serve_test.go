package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

// 本文件覆盖 LLM Runner 的 serve 分流（PR-B2）：
//
//  1. serve 模式下候选评价走 ServeRunner，**分发的分发通道一次都不碰**
//     （worker 上没有 serve 容器，分发会得到「目标起不来」的二次失败）；
//  2. once 模式下行为与引入 serve 之前一致（零回归）；
//  3. 三态语义与优化器一致：窗口不足 / 基础设施失败 → 跳过候选；
//     正确性失败 → 照常返回结果（由 Evaluate 判 INVALID）；
//  4. 模式判定与降级：判定 serve 但未注入 ServeRunner 时回退 once 并给出接线缺陷原因。
//
// 手法：用内嵌 adapter.Adapter（nil）的桩提供最小方法集，serve 采样引擎用假实现，
// 因此不需要 docker、也不起容器。

// serveStubAdapter 是 serve 评测所需的最小适配器桩。
//
// 内嵌 nil adapter.Adapter 满足接口其余方法（本文件的用例不会触达它们）；
// 显式实现 Start / Stop / ServeHandleOf 三个 serve 生命周期方法。
type serveStubAdapter struct {
	adapter.Adapter

	startCalls int
	stopCalls  int
	startErr   error
	handle     *adapter.ServeHandle
}

// Describe 返回空 Manifest（理由同 flakyAdapter：接口方法必须显式实现，见 DEC-014）。
func (a *serveStubAdapter) Describe() *adapter.Manifest { return &adapter.Manifest{} }

// Start 记录调用并按预设返回（默认成功并登记一个 docker 句柄）。
func (a *serveStubAdapter) Start(*adapter.Context) (*adapter.Result, error) {
	a.startCalls++
	if a.startErr != nil {
		return nil, a.startErr
	}
	if a.handle == nil {
		a.handle = &adapter.ServeHandle{Kind: adapter.EnvDocker, Key: "stub", Network: "rsi-eval-stub"}
	}
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

// Stop 记录调用并清空句柄（幂等）。
func (a *serveStubAdapter) Stop(*adapter.Context) (*adapter.Result, error) {
	a.stopCalls++
	a.handle = nil
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

// ServeHandleOf 实现 adapter.ServeHandleProvider（按 ctx 取已登记句柄）。
func (a *serveStubAdapter) ServeHandleOf(*adapter.Context) *adapter.ServeHandle { return a.handle }

// serveLoadStub 在 serveStubAdapter 之上加「有压测能力 + 声明了端口」，
// 用于模式判定用例（ResolveEvalMode 的三个条件）。
type serveLoadStub struct {
	serveStubAdapter
	driver   adapter.LoadDriver
	endpoint *adapter.ServeEndpoint
}

// LoadDriver 实现 adapter.LoadDriverProvider。
func (s *serveLoadStub) LoadDriver(*adapter.Context) adapter.LoadDriver { return s.driver }

// ServeEndpoint 实现 adapter.ServeExposer。
func (s *serveLoadStub) ServeEndpoint(*adapter.Context) *adapter.ServeEndpoint { return s.endpoint }

// loadDriverStub 是只用于「非 nil」判定的压测驱动桩。
type loadDriverStub struct{ adapter.LoadDriver }

// fakeAgentServeRunner 是 optimizer.ServeRunner 的假实现（按脚本返回）。
type fakeAgentServeRunner struct {
	summary *benchmark.ServeRunSummary
	err     error
	calls   int
	// lastSpec 是最近一次 RunServe 收到的采样输入（断言网络名 / 负载透传用）。
	lastSpec benchmark.ServeRunSpec
}

// RunServe 记录调用并返回脚本结果。
func (f *fakeAgentServeRunner) RunServe(_ context.Context, _ adapter.Adapter, _ *adapter.Context,
	_ *adapter.ServeHandle, spec benchmark.ServeRunSpec) (*benchmark.ServeRunSummary, error) {
	f.calls++
	f.lastSpec = spec
	return f.summary, f.err
}

// panicDispatcher 返回一个「一旦被使用就必然 panic」的分发通道。
//
// 手法说明：`*worker.Dispatcher` 是具体类型（不是接口），没法注入探针；但它的
// CanDispatch 会立刻解引用内部的 Manager。构造一个 Manager 为 nil 的 Dispatcher 之后，
// **任何**分发路径都会 nil-deref panic，因此「serve 分支跑完且没 panic」就等价于
// 「分发通道一次都没被触达」——比计数更硬的证据。
func panicDispatcher() *worker.Dispatcher { return worker.NewDispatcher(nil) }

// serveSummary 构造一份「3 个窗口、指标齐全」的采样结果。
func serveSummary(metrics map[string]float64) *benchmark.ServeRunSummary {
	res := &benchmark.BenchmarkResult{
		Status:      benchmark.StatusCompleted,
		Metrics:     map[string]*benchmark.MetricStats{},
		Correctness: benchmark.CorrectnessResult{Passed: true},
		Rounds:      3,
	}
	for name, mean := range metrics {
		res.Metrics[name] = &benchmark.MetricStats{Values: []float64{mean}, Mean: mean, Median: mean}
	}
	return &benchmark.ServeRunSummary{Benchmark: res, Windows: 3, Correctness: res.Correctness}
}

// serveAgentContext 返回一个「两侧都在容器里」的调用上下文。
//
// ★ 必须同时装上假 docker（RSI_DOCKER_BIN）：两侧都是 docker 时 ServeEvaluator 会
// 真的去 `docker network inspect/create` 任务网络，单测不能因此在本机留下真实网络
// （踩过：一个用例在开发机上创建了 rsi-eval-task-serve-a 并留了下来）。
// 假 docker 对 network 子命令返回成功，恰好等价于「网络已存在」，语义与生产一致。
func serveAgentContext(t *testing.T) *adapter.Context {
	t.Helper()
	installFakeReapDocker(t)
	return &adapter.Context{
		ProgramID: "js-demo",
		TaskID:    "task-serve-agent",
		WorkDir:   t.TempDir(),
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:20-alpine"},
			Client:  &adapter.Environment{Kind: adapter.EnvDocker, Image: "alpine:latest"},
		},
	}
}

// TestAgentServeBranchUsesServeRunnerAndSkipsOnce 证明 serve 模式下候选评价走 ServeRunner。
func TestAgentServeBranchUsesServeRunnerAndSkipsOnce(t *testing.T) {
	ad := &serveStubAdapter{}
	runner := &fakeAgentServeRunner{summary: serveSummary(map[string]float64{
		"latency_p99_ms": 12, "throughput": 900, "cpu_seconds": 1.5,
	})}
	r := New(enabledGateway(), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-serve-agent"})
	r.SetTaskID("task-serve-agent")
	r.SetServeRunner(runner)
	r.SetEvalMode(benchmark.EvalModeServe)

	actx := serveAgentContext(t)
	got := r.evaluateCandidate(actx, "cand-1", benchmark.EvalModeServe)

	if runner.calls != 1 {
		t.Fatalf("serve 模式下 ServeRunner 应被调用一次，实际 %d", runner.calls)
	}
	if ad.startCalls != 1 || ad.stopCalls != 1 {
		t.Fatalf("serve 生命周期必须 1 次 Start + 1 次 Stop，实际 start=%d stop=%d", ad.startCalls, ad.stopCalls)
	}
	if got.result == nil || got.result.Metrics["cpu_seconds"] == nil {
		t.Fatalf("serve 结果应带资源指标，实际 %+v", got.result)
	}
	if got.skipReason != "" {
		t.Fatalf("成功的采样不该有跳过原因，实际 %q", got.skipReason)
	}
}

// TestAgentServeBranchMapsInsufficientWindowsToSkip 证明「窗口不足」被翻译成跳过候选。
func TestAgentServeBranchMapsInsufficientWindowsToSkip(t *testing.T) {
	ad := &serveStubAdapter{}
	runner := &fakeAgentServeRunner{
		summary: &benchmark.ServeRunSummary{Windows: 2},
		err:     benchmark.ErrInsufficientWindows,
	}
	r := New(enabledGateway(), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetServeRunner(runner)
	r.SetEvalMode(benchmark.EvalModeServe)

	got := r.evaluateCandidate(serveAgentContext(t), "cand-1", benchmark.EvalModeServe)
	if got.result != nil {
		t.Fatalf("窗口不足不该产出可打分结果，实际 %+v", got.result)
	}
	if !containsAll(got.skipReason, "不可比", "跳过该候选", "2 个窗口") {
		t.Fatalf("跳过原因应说明「数据不可比 + 非任务失败 + 已执行窗口数」，实际 %q", got.skipReason)
	}
	// 原因码与阶段（N45）：两条执行体必须对同一个失败给出同一个码 ——
	// 这里与 optimizer 侧的 skip_classify_test 断的是同一个事实。
	if got.cause != adapter.SkipCauseSampleInsufficient {
		t.Fatalf("窗口不足的原因码应为 SAMPLE_INSUFFICIENT，实际 %q", got.cause)
	}
	if got.stage != optimizer.SkipStageMeasure {
		t.Fatalf("serve 路径的跳过阶段应为 MEASURE，实际 %q", got.stage)
	}
}

// TestAgentServeBranchMapsInfraErrorToSkip 证明基础设施失败被翻译成跳过候选（不是任务失败）。
func TestAgentServeBranchMapsInfraErrorToSkip(t *testing.T) {
	ad := &serveStubAdapter{startErr: errors.New("镜像缺失")}
	runner := &fakeAgentServeRunner{}
	r := New(enabledGateway(), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetServeRunner(runner)
	r.SetEvalMode(benchmark.EvalModeServe)

	got := r.evaluateCandidate(serveAgentContext(t), "cand-1", benchmark.EvalModeServe)
	if got.result != nil {
		t.Fatalf("启动失败不该产出结果")
	}
	if !containsAll(got.skipReason, "无法执行", "跳过该候选", "镜像缺失") {
		t.Fatalf("跳过原因应说明「无法执行 + 非任务失败 + 具体原因」，实际 %q", got.skipReason)
	}
	// 原因码（N45）：启动失败属执行面未就绪（可重试），**不是**平台接线缺口 ——
	// 这个区分是本项最要紧的一格：接线缺口重试一万次都一样。
	if got.cause != adapter.SkipCauseEnvironmentNotReady {
		t.Fatalf("启动失败的原因码应为 ENVIRONMENT_NOT_READY，实际 %q", got.cause)
	}
	// 启动失败时仍要回收：Stop 对未启动目标是幂等的。
	if ad.stopCalls != 1 {
		t.Fatalf("Start 之后必须无条件 Stop（幂等回收），实际 stop=%d", ad.stopCalls)
	}
}

// TestAgentServeBranchSkipsDistributedDispatch 证明 serve 分支**在分发之前**且不使用分发。
//
// 手法：注入一个非 nil 的 dispatcher（CanDispatch 必然被调用一次以上才可能分发）；
// serve 分支必须让它零调用。这里用一个「调用即 panic」的探针无法实现（类型是具体结构体），
// 因此改为断言 **r.runCandidate 未被调用**：runCandidate 是唯一触达 dispatcher 的入口，
// 而 serve 分支在它之前就 return 了 —— 两者等价。
func TestAgentServeBranchSkipsDistributedDispatch(t *testing.T) {
	ad := &serveStubAdapter{}
	runner := &fakeAgentServeRunner{summary: serveSummary(map[string]float64{"cpu_seconds": 1})}
	r := New(enabledGateway(), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetServeRunner(runner)
	r.SetEvalMode(benchmark.EvalModeServe)
	// 分发通道存在（非 nil）且「一旦被使用就 panic」：serve 模式下必须不被触达。
	r.dispatcher = panicDispatcher()

	got := r.evaluateCandidate(serveAgentContext(t), "cand-1", benchmark.EvalModeServe)
	if got.result == nil {
		t.Fatalf("serve 分支应产出结果，实际跳过原因 %q", got.skipReason)
	}
	// 没 panic 即说明 CanDispatch 从未被调用（见 panicDispatcher 的说明）。
	if runner.calls != 1 {
		t.Fatalf("serve 模式下应只走 ServeRunner，实际 %d", runner.calls)
	}
}

// onceStubAdapter 是 once 路径的最小桩：正确性前置检查直接失败。
//
// 用「正确性失败」而不是「执行报错」作为桩行为，是因为它同时证明了两件事：
// once 路径真的被走到了（RunBenchmark 的前置检查），且正确性失败**照常返回结果**
// （由 Evaluate 判 INVALID，而不是被当成跳过）。
type onceStubAdapter struct {
	adapter.Adapter
}

// Describe 返回空 Manifest（理由同 serveStubAdapter）。
func (onceStubAdapter) Describe() *adapter.Manifest { return &adapter.Manifest{} }

// ValidateCorrectness 返回失败结果（RunBenchmark 会在前置检查处带着结果返回）。
func (onceStubAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewFailedResult("stub: 正确性校验失败"), nil
}

// TestAgentOnceModeUnchanged 证明 once 模式下行为与引入 serve 之前一致：
// 不触达 ServeRunner、走既有自测量路径、正确性失败照常产出结果。
func TestAgentOnceModeUnchanged(t *testing.T) {
	runner := &fakeAgentServeRunner{summary: serveSummary(map[string]float64{"cpu_seconds": 1})}
	r := New(enabledGateway(), onceStubAdapter{}, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetServeRunner(runner) // 注入了也不该被用
	r.SetEvalMode(benchmark.EvalModeOnce)

	actx := serveAgentContext(t)
	got := r.evaluateCandidate(actx, "cand-1", benchmark.EvalModeOnce)
	if runner.calls != 0 {
		t.Fatalf("once 模式不得触达 ServeRunner，实际 %d 次", runner.calls)
	}
	if got.result == nil {
		t.Fatalf("once 路径应返回结果（正确性失败也算有数据），实际跳过原因 %q", got.skipReason)
	}
	if got.result.Status != benchmark.StatusCorrectnessFailed {
		t.Fatalf("结果应标记正确性失败，实际 %q", got.result.Status)
	}
	if got.skipReason != "" {
		t.Fatalf("once 路径不该产出跳过原因，实际 %q", got.skipReason)
	}
}

// TestAgentResolveEvalModeFallsBackWithoutServeRunner 覆盖「判定 serve 但没注入 runner」的降级。
func TestAgentResolveEvalModeFallsBackWithoutServeRunner(t *testing.T) {
	ad := &serveLoadStub{driver: &loadDriverStub{}, endpoint: &adapter.ServeEndpoint{ContainerPort: 8080}}
	r := New(enabledGateway(), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	// 未注入 SetServeRunner：即使能力与配置都满足 serve，也必须回退 once 并说明是接线缺陷。
	d := r.resolveEvalMode(serveAgentContext(t))
	if d.IsServe() {
		t.Fatal("未注入 ServeRunner 时必须回退 once（否则一个候选都采不出数据却看不出原因）")
	}
	if d.Reason != optimizer.ReasonNoServeRunner {
		t.Fatalf("回退原因应为接线缺陷 %q，实际 %q", optimizer.ReasonNoServeRunner, d.Reason)
	}

	// 注入之后同一个上下文必须判定为 serve。
	r.SetServeRunner(&fakeAgentServeRunner{})
	if d2 := r.resolveEvalMode(serveAgentContext(t)); !d2.IsServe() {
		t.Fatalf("注入 ServeRunner 后应判定 serve，实际 %s（%s）", d2.Mode, d2.Reason)
	}
}

// TestAgentResolveEvalModeWorkerDispatchForcesOnce 覆盖「分发与 serve 互斥」这条闸。
func TestAgentResolveEvalModeWorkerDispatchForcesOnce(t *testing.T) {
	ad := &serveLoadStub{driver: &loadDriverStub{}, endpoint: &adapter.ServeEndpoint{ContainerPort: 8080}}
	r := New(enabledGateway(), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetServeRunner(&fakeAgentServeRunner{})
	// 分发已启用（非 nil 即视为启用；这里不需要它可用，判定只看开关）。
	r.dispatcher = worker.NewDispatcher(nil)

	d := r.resolveEvalMode(serveAgentContext(t))
	if d.IsServe() {
		t.Fatal("分发已启用时必须强制 once（分发请求不携带执行环境，worker 上没有 serve 容器）")
	}
	if d.Reason != benchmark.ReasonWorkerDispatchEnabled {
		t.Fatalf("原因应为 %q，实际 %q", benchmark.ReasonWorkerDispatchEnabled, d.Reason)
	}
}

// TestAgentServeBaselineUsesSameMode 证明基线在 serve 模式下走同一口径（平台独立发压），
// 并且基线失败（窗口不足）会中止任务而不是被静默跳过。
func TestAgentServeBaselineUsesSameMode(t *testing.T) {
	ad := &serveStubAdapter{}
	runner := &fakeAgentServeRunner{summary: serveSummary(map[string]float64{"latency_p99_ms": 10, "cpu_seconds": 2})}
	r := New(enabledGateway(), ad, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetServeRunner(runner)

	baseline, err := r.runBaselineFor(serveAgentContext(t), benchmark.EvalModeServe)
	if err != nil {
		t.Fatalf("serve 基线应成功: %v", err)
	}
	if baseline["latency_p99_ms"] != 10 || baseline["cpu_seconds"] != 2 {
		t.Fatalf("serve 基线必须取平台侧指标（与候选同口径），实际 %+v", baseline)
	}

	// 窗口不足 ⇒ 基线必须报错（没有可信基线就无法判定任何候选是否退化）。
	runner2 := &fakeAgentServeRunner{summary: &benchmark.ServeRunSummary{Windows: 1}, err: benchmark.ErrInsufficientWindows}
	r2 := New(enabledGateway(), &serveStubAdapter{}, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	r2.SetServeRunner(runner2)
	if _, berr := r2.runBaselineFor(serveAgentContext(t), benchmark.EvalModeServe); berr == nil {
		t.Fatal("serve 基线窗口不足必须中止任务（不能静默跳过基线）")
	}
}

// TestAgentEmitEvalModeCarriesReason 覆盖 F-补1：走 once 时事件必须带具体原因与轮次 0。
func TestAgentEmitEvalModeCarriesReason(t *testing.T) {
	var got []optimizer.Event
	r := New(enabledGateway(), nil, benchmark.NewEngineWithRounds(3), benchmark.Workload{}, benchmark.RunSpec{})
	r.SetObserver(func(ev optimizer.Event) { got = append(got, ev) })

	r.emitEvalMode(benchmark.EvalModeDecision{Mode: benchmark.EvalModeOnce, Reason: benchmark.ReasonRuntimeNotDocker})
	if len(got) != 1 {
		t.Fatalf("应 emit 一条模式事件，实际 %d", len(got))
	}
	if !containsAll(got[0].Message, "once", benchmark.ReasonRuntimeNotDocker) {
		t.Fatalf("once 事件必须带具体原因，实际 %q", got[0].Message)
	}

	got = nil
	r.emitEvalMode(benchmark.EvalModeDecision{Mode: benchmark.EvalModeServe})
	if len(got) != 1 || !containsAll(got[0].Message, "serve 长驻") {
		t.Fatalf("serve 模式事件文案不符，实际 %+v", got)
	}
}

// TestAgentServeEvaluationPreparesTaskNetwork 钉住 B1 的链路在 **LLM 路径**上同样生效。
//
// 两侧都在容器里时，任务专属网络必须在 Start 之前准备好并写进 actx.EvalNetwork，
// 且 ServeRunSpec.NetworkName 必须取同一个值 —— 这是「serve 容器侧与压测客户端侧
// 不可能指向不同网络」的唯一保证（不变量 C10-1 / C10-4）。
//
// 为什么走 evaluateCandidate 而不是 serveEvaluation：后者是「本包怎么调执行器」的实现细节，
// 前者才是生产入口（Run → evaluateCandidate → serve 分支）。破坏性验证证实，只在
// serveEvaluation 这一层断言时，把 evaluateCandidate 换成「第二套生命周期」仍然全绿 ——
// 因此断言必须挂在分支之上。
func TestAgentServeEvaluationPreparesTaskNetwork(t *testing.T) {
	const taskID = "task-serve-agent"
	runner := &fakeAgentServeRunner{summary: serveSummary(map[string]float64{"latency_p99_ms": 10})}
	r := New(enabledGateway(), &serveStubAdapter{}, benchmark.NewEngineWithRounds(3),
		benchmark.Workload{Concurrency: 8, RequestRate: 200, WarmupSeconds: 2},
		benchmark.RunSpec{TaskID: taskID})
	r.SetTaskID(taskID)
	r.SetServeRunner(runner)
	r.SetEvalMode(benchmark.EvalModeServe)

	actx := serveAgentContext(t) // 两侧都是 docker ⇒ 必须建任务网络
	run := r.evaluateCandidate(actx, "cand-1", benchmark.EvalModeServe)

	want := adapter.EvalNetworkName(taskID)
	if got := actx.EvalNetwork; got != want {
		t.Fatalf("两侧都在容器里时必须先把任务网络写进 actx.EvalNetwork=%q，实际 %q", want, got)
	}
	if runner.calls != 1 {
		t.Fatalf("ServeRunner 应被调用一次，实际 %d", runner.calls)
	}
	if got := runner.lastSpec.NetworkName; got != want {
		t.Fatalf("ServeRunSpec.NetworkName 必须与 serve 容器侧同网络 %q，实际 %q", want, got)
	}
	// 负载参数也必须透传（漏了就是「按默认负载压」，数据看起来正常但不可比）。
	if s := runner.lastSpec.Load; s.Concurrency != 8 || s.RequestRate != 200 {
		t.Fatalf("负载参数未透传到 ServeRunSpec：%+v", s)
	}
	if runner.lastSpec.WarmupSeconds != 2 {
		t.Fatalf("预热时长未透传：%d", runner.lastSpec.WarmupSeconds)
	}
	if run.result == nil {
		t.Fatalf("该用例应成功产出结果，实际跳过原因 %q", run.skipReason)
	}
}

// TestAgentServeEvaluationEmitsLifecycleEvents 钉住 ServeEvaluator 的事件出口在 agent 侧**被接线**。
//
// 手法：任务没有 TaskID ⇒ 执行器必须 emit「跳过任务专属压测网络」告警。这条事件只能经
// ServeEvaluator.Emit 回调到达本包事件流，因此「事件流里有没有它」等价于「Emit 有没有接」。
// 破坏性验证证实：删掉 agent 侧 Emit 接线后整个 agent 包仍然全绿 —— 原本无人看守。
func TestAgentServeEvaluationEmitsLifecycleEvents(t *testing.T) {
	var got []optimizer.Event
	r := New(enabledGateway(), &serveStubAdapter{}, benchmark.NewEngineWithRounds(3),
		benchmark.Workload{}, benchmark.RunSpec{})
	r.SetObserver(func(ev optimizer.Event) { got = append(got, ev) })
	r.SetServeRunner(&fakeAgentServeRunner{summary: serveSummary(map[string]float64{"cpu_seconds": 1})})
	r.SetEvalMode(benchmark.EvalModeServe)

	actx := serveAgentContext(t)
	actx.TaskID = "" // currentTaskID() 为空 ⇒ 执行器必须告警且不建共享网络
	actx.EvalNetwork = ""
	_ = r.evaluateCandidate(actx, "cand-1", benchmark.EvalModeServe)

	if actx.EvalNetwork != "" {
		t.Fatalf("没有 TaskID 时不得建网络（会退化成全局共享的 rsi-eval-default，C10-4），实际 %q", actx.EvalNetwork)
	}
	found := false
	for _, ev := range got {
		if strings.Contains(ev.Message, "TaskID") {
			found = true
			// 生命周期事件不属于任何轮次：必须落在 round=0，否则前端会把它归到某一轮里。
			if ev.Round != 0 {
				t.Fatalf("生命周期事件的轮次应为 0，实际 %d（%q）", ev.Round, ev.Message)
			}
		}
	}
	if !found {
		t.Fatalf("ServeEvaluator 的事件出口未接线（没有任何含 TaskID 的告警），实际事件：%+v", got)
	}
}

// containsAll 报告 s 是否包含所有子串（断言里一次看到全部缺失项，排障更快）。
func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
