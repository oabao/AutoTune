package optimizer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件覆盖 T03 的 optimizer 层接线（PR-A）：
//
//  1. serve 模式分流真的生效（候选与基线都走 ServeRunner，once 自测量完全不被触碰）；
//  2. 基线口径统一（serve 模式下基线用同一套指标名，回归判定才有参照物）；
//  3. 三种结果区别对待（窗口不足 / 正确性失败 / 基础设施失败）；
//  4. serve 生命周期单收口（成功与所有失败路径都回收目标）；
//  5. 非 serve 模式行为零变化（回归保护）。
//
// 测试替身的取舍：不启动任何真实目标，也不跑真实压测。理由是这里要验的是**接线**
// （谁被调用、以什么顺序、失败怎么分流），而采样本身的正确性由 benchmark 层的用例覆盖。
// 用一个「按调用顺序出脚本结果」的假 ServeRunner，可以把「基线先跑、候选后跑」这条
// 顺序也变成断言——真实引擎同样按这个顺序被调用。

// fakeServeAdapter 是 serve 接线用例的适配器替身。
//
// 除 Core Adapter 外它实现了 adapter.ServeHandleProvider（真实 serve 适配器的最小契约）。
// 它记录三类调用：Start / Stop / Benchmark。其中 Benchmark 的调用次数是
// 「once 自测量路径是否被绕过」的唯一证据——RunBenchmark 只会经 adapter.Benchmark 取指标。
type fakeServeAdapter struct {
	mu sync.Mutex

	startCalls int
	stopCalls  int
	onceCalls  int

	// startFailed 为真时 Start 返回失败结果（模拟镜像缺失 / 就绪超时）。
	startFailed bool
	// handle 是「已启动」的目标句柄（Stop 后被清空）。
	handle *adapter.ServeHandle
	// onceMetrics 是 once 路径每轮返回的指标（仅回归用例需要）。
	onceMetrics map[string]float64
}

// Describe 返回适配器元数据。
func (a *fakeServeAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID: "fake-serve",
		MetricSchemas: []adapter.MetricSchema{
			{Name: "latency_p99_ms", LowerIsBetter: true},
			{Name: "cpu_seconds", LowerIsBetter: true},
			{Name: "throughput"},
		},
	}
}

// Discover 返回程序结构（只需 language 供事件使用）。
func (a *fakeServeAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"language": "js"}}, nil
}

// ValidateEnvironment 恒成功。
func (a *fakeServeAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// Inspect 恒成功。
func (a *fakeServeAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// DiscoverParameters 返回一个可生成候选的整数参数。
func (a *fakeServeAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Parameters: []adapter.ParameterSchema{{
			Name: "workers", Type: "integer", Scope: "runtime", Minimum: 1, Maximum: 8, Default: 2,
		}},
	}, nil
}

// ApplyConfiguration 覆盖式合并候选配置。
func (a *fakeServeAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{}, len(cfg))
	}
	for k, v := range cfg {
		ctx.Configuration[k] = v
	}
	return adapter.NewSuccessResult(), nil
}

// Start 记录调用并登记一个 serve 句柄（模拟适配器自己的生命周期管理）。
func (a *fakeServeAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.startCalls++
	if a.startFailed {
		return adapter.NewFailedResult("启动失败: 镜像缺失"), nil
	}
	a.handle = &adapter.ServeHandle{Kind: adapter.EnvDocker, Key: "fake-serve|" + ctx.WorkDir, PID: 4242}
	return &adapter.Result{Status: adapter.StatusSuccess, ProcessID: 4242}, nil
}

// Stop 记录调用并清空句柄（幂等：未启动时也是成功）。
func (a *fakeServeAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopCalls++
	a.handle = nil
	return adapter.NewSuccessResult(), nil
}

// HealthCheck 恒健康。
func (a *fakeServeAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthHealthy}, nil
}

// CollectMetrics 在 serve 接线下不应被调用。
func (a *fakeServeAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewFailedResult("serve 接线下不应调用 CollectMetrics"), nil
}

// Benchmark 是 once 自测量路径的入口：这里计数，供断言「serve 模式下完全没走 once」。
func (a *fakeServeAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.onceCalls++
	metrics := make(map[string]adapter.MetricValue, len(a.onceMetrics))
	for name, value := range a.onceMetrics {
		metrics[name] = adapter.MetricValue{Value: value, Unit: "unit"}
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Metrics: metrics}, nil
}

// ValidateCorrectness 恒通过（once 路径需要它）。
func (a *fakeServeAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// ServeHandleOf 实现 adapter.ServeHandleProvider（按 ctx 取已登记句柄）。
func (a *fakeServeAdapter) ServeHandleOf(ctx *adapter.Context) *adapter.ServeHandle {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.handle
}

// startCount 返回 Start 调用次数。
func (a *fakeServeAdapter) startCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.startCalls
}

// stopCount 返回 Stop 调用次数。
func (a *fakeServeAdapter) stopCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stopCalls
}

// onceCount 返回 once 自测量路径（adapter.Benchmark）的调用次数。
func (a *fakeServeAdapter) onceCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.onceCalls
}

// serveScript 是假 ServeRunner 对某一次调用的脚本化返回。
type serveScript struct {
	summary *benchmark.ServeRunSummary
	err     error
}

// fakeServeRunner 是 benchmark 层 serve 采样引擎的替身：按**调用顺序**出脚本结果。
//
// 为什么按顺序而不是按入参匹配：基线调用与候选调用在入参上完全同形（同一个 actx、
// 同一个句柄、同一份 spec），能区分它们的只有顺序——而这正是本文件要断言的东西
// （基线先跑、候选后跑，且两者用同一套指标名）。
type fakeServeRunner struct {
	mu     sync.Mutex
	calls  []benchmark.ServeRunSpec
	script []serveScript
}

// RunServe 记录一次调用并按顺序返回脚本结果。
func (r *fakeServeRunner) RunServe(ctx context.Context, a adapter.Adapter, actx *adapter.Context,
	h *adapter.ServeHandle, spec benchmark.ServeRunSpec) (*benchmark.ServeRunSummary, error) {
	r.mu.Lock()
	index := len(r.calls)
	r.calls = append(r.calls, spec)
	r.mu.Unlock()
	if index >= len(r.script) {
		return nil, fmt.Errorf("假 ServeRunner 的脚本已用尽：实际被调用了 %d 次（接线可能多了或顺序不对）", index+1)
	}
	step := r.script[index]
	return step.summary, step.err
}

// callCount 返回 RunServe 被调用的次数。
func (r *fakeServeRunner) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

// specAt 返回第 i 次 RunServe 收到的 spec（越界返回零值并把 ok 置 false）。
//
// 有这个访问器才能断言「平台把什么交给了采样引擎」——只数调用次数无法发现
// 「窗口数没沿用引擎配置」这类静默降级（serveRunSpec 里填错值不会有任何编译或运行错误）。
func (r *fakeServeRunner) specAt(i int) (benchmark.ServeRunSpec, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.calls) {
		return benchmark.ServeRunSpec{}, false
	}
	return r.calls[i], true
}

// eventLog 收集事件文案（观察者是回调，必须用指针持有，否则 append 出的新切片回不到调用方）。
type eventLog struct {
	mu    sync.Mutex
	lines []string
}

// observe 实现 Observer。
func (l *eventLog) observe(ev Event) {
	l.mu.Lock()
	l.lines = append(l.lines, ev.Role+"|"+ev.Stage+"|"+ev.Message)
	l.mu.Unlock()
}

// has 判断事件流里是否出现某段文案。
func (l *eventLog) has(fragment string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		if strings.Contains(line, fragment) {
			return true
		}
	}
	return false
}

// dump 返回全部事件（失败时打印，便于定位）。
func (l *eventLog) dump() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// serveSummary 构造一份「采样成功」的 serve 结果。
//
// 指标名刻意用 serve 侧的真实名字（latency_p99_ms / throughput / cpu_seconds），
// 不用 once 的 latency_ms：这样「基线是不是真的走了 serve」可以通过指标名断言出来。
func serveSummary(rounds int, metrics map[string]float64) *benchmark.ServeRunSummary {
	stats := make(map[string]*benchmark.MetricStats, len(metrics))
	for name, value := range metrics {
		stats[name] = &benchmark.MetricStats{Values: []float64{value, value, value}, Mean: value}
	}
	return &benchmark.ServeRunSummary{
		Benchmark: &benchmark.BenchmarkResult{
			Status:      benchmark.StatusCompleted,
			Correctness: benchmark.CorrectnessResult{Passed: true},
			Metrics:     stats,
			Rounds:      rounds,
		},
		Correctness: benchmark.CorrectnessResult{Passed: true},
		Windows:     rounds,
	}
}

// serveCorrectnessFailedSummary 构造「候选自己算错了」的结果（Status=CORRECTNESS_FAILED）。
func serveCorrectnessFailedSummary(reason string) *benchmark.ServeRunSummary {
	summary := serveSummary(0, nil)
	summary.Benchmark.Status = benchmark.StatusCorrectnessFailed
	summary.Benchmark.Correctness = benchmark.CorrectnessResult{Passed: false, Reason: reason}
	summary.Correctness = summary.Benchmark.Correctness
	summary.Windows = 0
	return summary
}

// serveAdvisory 是 serve 采样透出的可信度提示（用于断言提示被透出到事件流）。
func serveAdvisory(notes ...string) []string {
	return notes
}

// serveBaselineMetrics 是基线指标（候选应比它更好）。
func serveBaselineMetrics() map[string]float64 {
	return map[string]float64{"latency_p99_ms": 100, "throughput": 1000, "cpu_seconds": 10}
}

// serveBetterMetrics 是「更好的候选」指标。
func serveBetterMetrics() map[string]float64 {
	return map[string]float64{"latency_p99_ms": 80, "throughput": 1200, "cpu_seconds": 8}
}

// newServeFixture 组装「serve 模式已接线」的引擎与替身。
func newServeFixture(t *testing.T, configs []map[string]interface{}, script []serveScript) (*Engine, *fakeServeAdapter, *fakeServeRunner, *eventLog) {
	t.Helper()
	fake := &fakeServeAdapter{onceMetrics: map[string]float64{"latency_ms": 3, "cpu_seconds": 10}}
	runner := &fakeServeRunner{script: script}
	log := &eventLog{}
	engine := NewEngine(
		fake,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: configs},
		benchmark.Workload{ID: "serve-wl", Concurrency: 4},
		benchmark.RunSpec{ExperimentID: "exp-serve", TaskID: "task-serve", ProgramID: "prog-serve", AdapterID: "fake-serve"},
	)
	engine.SetServeRunner(runner)
	engine.SetEvalMode(benchmark.EvalModeServe)
	engine.SetObserver(log.observe)
	return engine, fake, runner, log
}

// serveActx 返回一个最小的候选上下文。
func serveActx(t *testing.T) *adapter.Context {
	t.Helper()
	return &adapter.Context{ProgramID: "prog-serve", TaskID: "task-serve", WorkDir: t.TempDir()}
}

// serveGoal 返回 minimize 目标（与 serve 指标名一致）。
func serveGoal() *Goal {
	return &Goal{Minimize: []string{"latency_p99_ms", "cpu_seconds"}, MaxExperiments: 4}
}

// TestEngineServeModeRoutesCandidatesToServeRunner 验证分流生效：
// serve 模式下候选评价走 ServeRunner，once 自测量完全不执行。
func TestEngineServeModeRoutesCandidatesToServeRunner(t *testing.T) {
	engine, fake, runner, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}},
		[]serveScript{
			{summary: serveSummary(3, serveBaselineMetrics())}, // 基线
			{summary: serveSummary(3, serveBetterMetrics())},   // 候选
		})

	report, err := engine.Run(serveGoal(), serveActx(t))
	if err != nil {
		t.Fatalf("serve 模式下的 Run 不应失败：%v\n事件:\n%s", err, log.dump())
	}
	if got := runner.callCount(); got != 2 {
		t.Fatalf("serve 采样应被调用 2 次（1 次基线 + 1 次候选），实际 %d 次", got)
	}
	if got := fake.onceCount(); got != 0 {
		t.Fatalf("serve 模式下不应走 once 自测量，但 adapter.Benchmark 被调用了 %d 次", got)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("应有 1 个候选进入报告，实际 %d 个", len(report.Candidates))
	}
	got := report.Candidates[0].Evaluation
	if got.Classification == ClassInvalid {
		t.Fatalf("采样成功且正确性通过的候选不应判 INVALID，实际 %s", got.Classification)
	}
	if v, ok := got.Metrics["latency_p99_ms"]; !ok || v != 80 {
		t.Fatalf("候选指标应来自 serve（latency_p99_ms=80），实际 %v", got.Metrics)
	}
	if !log.has("serve 长驻") {
		t.Fatalf("应 emit 一条说明「当前走 serve」的事件，实际事件:\n%s", log.dump())
	}
}

// TestEngineServeBaselineUsesSameMetricSet 验证基线口径统一（本轮重点之一）。
//
// 反例（未统一时的现象）：基线走 once → baseline 里是 latency_ms；候选走 serve →
// 候选指标里没有 latency_ms ⇒ evaluator 的回归判定因「候选指标缺失」整段跳过，
// 退化候选也会被判 VALID。所以这里直接断言基线的键集合来自 serve 侧。
func TestEngineServeBaselineUsesSameMetricSet(t *testing.T) {
	engine, _, _, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}},
		[]serveScript{
			{summary: serveSummary(3, serveBaselineMetrics())},
			{summary: serveSummary(3, serveBetterMetrics())},
		})

	report, err := engine.Run(serveGoal(), serveActx(t))
	if err != nil {
		t.Fatalf("Run 不应失败：%v\n事件:\n%s", err, log.dump())
	}
	if v, ok := report.Baseline["latency_p99_ms"]; !ok || v != 100 {
		t.Fatalf("serve 模式下基线指标名必须是 serve 侧口径（latency_p99_ms=100），实际 %v", report.Baseline)
	}
	if _, ok := report.Baseline["latency_ms"]; ok {
		t.Fatalf("serve 模式下基线不应出现 once 自报指标 latency_ms（口径不一致会让回归判定失效）：%v", report.Baseline)
	}
}

// TestEngineServeInsufficientWindowsSkipsCandidateOnly 验证「有效窗口不足」只跳过候选。
//
// 关键：这不是任务失败。把它当任务失败会让一个候选的压测客户端抖动拖垮整轮优化。
func TestEngineServeInsufficientWindowsSkipsCandidateOnly(t *testing.T) {
	// 前置：第二个候选会因为「连续窗口失败」拿不到足够窗口。
	insufficient := fmt.Errorf("%w：有效窗口只有 2 个（< 3），本候选不产出可比指标", benchmark.ErrInsufficientWindows)
	short := serveSummary(0, nil)
	short.Windows = 2

	engine, fake, runner, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}, {"workers": 8}},
		[]serveScript{
			{summary: serveSummary(3, serveBaselineMetrics())}, // 基线
			{summary: short, err: insufficient},                // 候选 1：窗口不足 → 跳过
			{summary: serveSummary(3, serveBetterMetrics())},   // 候选 2：正常 → 计入打分
		})

	report, err := engine.Run(serveGoal(), serveActx(t))
	if err != nil {
		t.Fatalf("窗口不足只能跳过候选，不能让任务失败：%v\n事件:\n%s", err, log.dump())
	}
	if got := runner.callCount(); got != 3 {
		t.Fatalf("两个候选都应被执行（任务继续），期望 3 次调用，实际 %d 次", got)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("只有第 2 个候选应计入报告，实际 %d 个", len(report.Candidates))
	}
	if report.Candidates[0].Evaluation.Classification == ClassInvalid {
		t.Fatalf("第 2 个候选采样正常，不应判 INVALID（说明候选 1 的失败污染了候选 2）")
	}
	// 只断言「候选 2 没被判 INVALID」不够：还必须证明它的数据真的来自它自己那次采样。
	// 否则「候选 2 被评价过」可能只是复用了候选 1 的残留状态（例如句柄/指标没重置）。
	if v, ok := report.Candidates[0].Evaluation.Metrics["latency_p99_ms"]; !ok || v != 80 {
		t.Fatalf("存活候选的指标必须来自它自己那次采样（latency_p99_ms=80），实际 %v",
			report.Candidates[0].Evaluation.Metrics)
	}
	if !log.has("数据不可比") || !log.has("不是任务失败") {
		t.Fatalf("跳过候选必须 emit 可读原因（不许静默 continue），实际事件:\n%s", log.dump())
	}
	// 生命周期：被跳过的那次评测也必须回收目标。
	if got, want := fake.stopCount(), fake.startCount(); got != want {
		t.Fatalf("Start 与 Stop 次数必须相等（含跳过路径），实际 Start=%d Stop=%d", want, got)
	}
}

// TestEngineServeCorrectnessFailureIsScored 验证「候选自己算错了」要计入打分。
//
// 与跳过严格区分：正确性失败是有效实验信息（能告诉用户哪个方向让程序算错了），
// 丢掉它等于把结论一起抹掉。
func TestEngineServeCorrectnessFailureIsScored(t *testing.T) {
	engine, _, _, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}},
		[]serveScript{
			{summary: serveSummary(3, serveBaselineMetrics())},
			{summary: serveCorrectnessFailedSummary("同参数连续两次 GET /healthz 的响应体不一致")},
		})

	report, err := engine.Run(serveGoal(), serveActx(t))
	if err != nil {
		t.Fatalf("正确性失败不应让任务失败（与 once 路径一致）：%v\n事件:\n%s", err, log.dump())
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("正确性失败的候选必须计入报告，实际 %d 个候选", len(report.Candidates))
	}
	got := report.Candidates[0].Evaluation
	if got.Classification != ClassInvalid {
		t.Fatalf("正确性失败必须判 INVALID，实际 %s", got.Classification)
	}
	if got.Correctness {
		t.Fatal("评价结果里的正确性标记应为 false")
	}
	if !log.has("按 INVALID 计入报告") {
		t.Fatalf("应 emit 一条说明「正确性失败照常计入打分」的事件，实际事件:\n%s", log.dump())
	}
	if !log.has("响应体不一致") {
		t.Fatalf("事件应带上正确性失败的具体原因（排障唯一线索），实际事件:\n%s", log.dump())
	}
}

// TestEngineServeInfraErrorSkipsCandidateOnly 验证基础设施失败只跳过候选、任务继续。
func TestEngineServeInfraErrorSkipsCandidateOnly(t *testing.T) {
	engine, fake, _, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}, {"workers": 8}},
		[]serveScript{
			{summary: serveSummary(3, serveBaselineMetrics())},
			{err: errors.New("采样第 2 个窗口时 serve 已不健康，中止本候选")},
			{summary: serveSummary(3, serveBetterMetrics())},
		})

	report, err := engine.Run(serveGoal(), serveActx(t))
	if err != nil {
		t.Fatalf("单候选的基础设施失败不应让任务失败：%v\n事件:\n%s", err, log.dump())
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("只有采样成功的候选应计入报告，实际 %d 个", len(report.Candidates))
	}
	if !log.has("serve 评测无法执行") || !log.has("serve 已不健康") {
		t.Fatalf("基础设施失败必须 emit 可读原因，实际事件:\n%s", log.dump())
	}
	if got, want := fake.stopCount(), fake.startCount(); got != want {
		t.Fatalf("失败路径也必须回收目标，实际 Start=%d Stop=%d", want, got)
	}
}

// TestEngineServeStartFailureStillStops 验证「启动就失败」的路径也会走回收。
//
// 为什么不只是「理论上幂等就好」：Start 可能在目标已创建、句柄尚未登记的位置失败，
// 那里正是最容易漏清理的地方，所以用统一的 defer 收口而不是分支里各自清理。
func TestEngineServeStartFailureStillStops(t *testing.T) {
	engine, fake, runner, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}},
		[]serveScript{{summary: serveSummary(3, serveBaselineMetrics())}})
	fake.startFailed = true

	_, err := engine.Run(serveGoal(), serveActx(t))
	if err == nil {
		t.Fatalf("基线启动失败必须中止任务（没有基线就无法判定候选），事件:\n%s", log.dump())
	}
	if !strings.Contains(err.Error(), "基线采集失败") {
		t.Fatalf("错误信息应说明是基线采集失败，实际：%v", err)
	}
	if runner.callCount() != 0 {
		t.Fatalf("目标没起来就不应调用 serve 采样，实际被调用 %d 次", runner.callCount())
	}
	if fake.startCount() == 0 || fake.stopCount() != fake.startCount() {
		t.Fatalf("启动失败路径也必须回收（Start=%d Stop=%d）", fake.startCount(), fake.stopCount())
	}
	for _, want := range []string{"启动 serve 目标失败", "镜像缺失"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误信息应带上启动失败的具体原因（排障唯一线索），缺少 %q：%v\n事件:\n%s", want, err, log.dump())
		}
	}
}

// TestEngineServeAdvisoriesAreEmitted 验证数据可信度提示被透出（用户必须知道数据打了折）。
func TestEngineServeAdvisoriesAreEmitted(t *testing.T) {
	baseline := serveSummary(3, serveBaselineMetrics())
	baseline.Degraded = serveAdvisory("资源指标已降级为 docker stats：只能看方向，不宜用于精细比较")
	candidate := serveSummary(3, serveBetterMetrics())

	engine, _, _, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}},
		[]serveScript{{summary: baseline}, {summary: candidate}})

	if _, err := engine.Run(serveGoal(), serveActx(t)); err != nil {
		t.Fatalf("Run 不应失败：%v\n事件:\n%s", err, log.dump())
	}
	if !log.has("docker stats") {
		t.Fatalf("可信度提示必须透出到事件流，实际事件:\n%s", log.dump())
	}
}

// TestEngineOnceModeUnchanged 是非 serve 模式的回归保护：
// once 判定下候选与基线都走 RunBenchmark，serve 采样一次都不应被调用。
func TestEngineOnceModeUnchanged(t *testing.T) {
	// 子用例一：默认自动判定（假适配器没有 LoadDriver → 必然判 once，且带具体 reason）。
	t.Run("自动判定为 once", func(t *testing.T) {
		fake := &fakeServeAdapter{onceMetrics: map[string]float64{"latency_ms": 3, "cpu_seconds": 10}}
		runner := &fakeServeRunner{}
		log := &eventLog{}
		engine := NewEngine(
			fake,
			benchmark.NewEngineWithRounds(3),
			fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}},
			benchmark.Workload{ID: "once-wl"},
			benchmark.RunSpec{ExperimentID: "exp-once", ProgramID: "prog-once"},
		)
		// 注入了 serveRunner 也不影响：模式判定为 once 时它不该被碰。
		engine.SetServeRunner(runner)
		engine.SetObserver(log.observe)

		report, err := engine.Run(serveGoal(), serveActx(t))
		if err != nil {
			t.Fatalf("once 模式 Run 不应失败：%v\n事件:\n%s", err, log.dump())
		}
		if runner.callCount() != 0 {
			t.Fatalf("once 模式不应调用 serve 采样，实际 %d 次", runner.callCount())
		}
		if fake.onceCount() == 0 {
			t.Fatal("once 模式必须走 adapter.Benchmark（回归：既有路径不能被绕开）")
		}
		if _, ok := report.Baseline["latency_ms"]; !ok {
			t.Fatalf("once 模式的基线指标应来自自测量（latency_ms），实际 %v", report.Baseline)
		}
		if !log.has(benchmark.ReasonNoLoadDriver) {
			t.Fatalf("走 once 必须 emit 具体原因（F-补1），期望包含 %q，实际事件:\n%s",
				benchmark.ReasonNoLoadDriver, log.dump())
		}
	})

	// 子用例二：调用方显式指定 once（reason 必须如实说明是显式指定，而不是编一个能力缺失）。
	t.Run("显式指定 once", func(t *testing.T) {
		engine, fake, runner, log := newServeFixture(t,
			[]map[string]interface{}{{"workers": 4}},
			[]serveScript{})
		engine.SetEvalMode(benchmark.EvalModeOnce)

		if _, err := engine.Run(serveGoal(), serveActx(t)); err != nil {
			t.Fatalf("once 模式 Run 不应失败：%v\n事件:\n%s", err, log.dump())
		}
		if runner.callCount() != 0 {
			t.Fatalf("显式 once 不应调用 serve 采样，实际 %d 次", runner.callCount())
		}
		if fake.onceCount() == 0 {
			t.Fatal("显式 once 必须走 adapter.Benchmark")
		}
		if !log.has(ReasonEvalModeForced) {
			t.Fatalf("显式 once 的 reason 应说明是调用方指定，实际事件:\n%s", log.dump())
		}
	})
}

// TestEngineServeModeWithoutRunnerFallsBackToOnce 验证「判定 serve 但没接线」不静默。
//
// 这是接线缺陷最典型的表现（忘了 SetServeRunner）：静默什么都不做会让用户看到
// 一条空报告；静默跑 once 又会让用户以为自己在测长驻稳态。
func TestEngineServeModeWithoutRunnerFallsBackToOnce(t *testing.T) {
	fake := &fakeServeAdapter{onceMetrics: map[string]float64{"latency_ms": 3, "cpu_seconds": 10}}
	log := &eventLog{}
	engine := NewEngine(
		fake,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}},
		benchmark.Workload{ID: "serve-wl"},
		benchmark.RunSpec{ExperimentID: "exp-serve", ProgramID: "prog-serve"},
	)
	engine.SetEvalMode(benchmark.EvalModeServe) // 只指定模式，忘记注入 ServeRunner
	engine.SetObserver(log.observe)

	if _, err := engine.Run(serveGoal(), serveActx(t)); err != nil {
		t.Fatalf("回退 once 后 Run 不应失败：%v\n事件:\n%s", err, log.dump())
	}
	if fake.onceCount() == 0 {
		t.Fatal("缺 ServeRunner 时应回退 once（而不是什么都不做）")
	}
	if !log.has(ReasonNoServeRunner) {
		t.Fatalf("接线缺陷必须 emit 明确原因，期望包含 %q，实际事件:\n%s", ReasonNoServeRunner, log.dump())
	}
}

// ---------------------------------------------------------------------------
// 以下 4 条用例是 QA 复核（T03 / PR-A）用破坏性验证补出的**覆盖缺口**。
//
// 补出的判断依据不是「看起来该有」，而是「改坏源码后测试仍然全绿」：
//   缺口 1：把 runCandidate 的分支顺序调换（分布式优先于 serve）→ 原 11 条全绿。
//   缺口 2：把 serveRunSpec 的 Rounds 改成硬编码 5 → 原 11 条全绿。
//   缺口 3：把 runBaseline 的基线正确性校验关掉（`if false && !res.Correctness.Passed`）→ 原 11 条全绿。
//   缺口 4：把 serve 基线的「窗口不足」当成可跳过（不中止任务）→ 原 11 条全绿。
// 每条新用例都对应一个已实测的变异，且都在变异下变红（见测试报告）。
// ---------------------------------------------------------------------------

// fakeBenchRunner 是分布式分发 seam（BenchRunner）的替身：只计数，不执行。
//
// 它的存在意义只有一个：当 serve 模式与分发同时可用时，证明**分发一次都没被碰**
// （设计硬约束：serve 评测必须强制进程内执行，禁止把请求丢给 worker）。
type fakeBenchRunner struct {
	mu    sync.Mutex
	calls int
}

// Run 记录一次分发调用并返回一份「看起来正常」的结果（若被调用，测试立刻失败）。
func (b *fakeBenchRunner) Run(actx *adapter.Context, spec benchmark.RunSpec) (*benchmark.BenchmarkResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	stats := map[string]*benchmark.MetricStats{
		"latency_p99_ms": {Values: []float64{1, 1, 1}, Mean: 1},
	}
	return &benchmark.BenchmarkResult{
		Status:      benchmark.StatusCompleted,
		Correctness: benchmark.CorrectnessResult{Passed: true},
		Metrics:     stats,
		Rounds:      3,
	}, nil
}

// callCount 返回 Run 被调用的次数。
func (b *fakeBenchRunner) callCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls
}

// TestEngineServeModeTakesPrecedenceOverDistributed 验证 runCandidate 的分支顺序：
// 即使分发 seam 已注入，serve 模式仍必须进程内发压。
//
// 为什么这条不能省：设计把「分支顺序 serve → 分布式 → 进程内」写成不可调换的硬约束，
// 理由是分发请求不携带执行环境，丢给 worker 只会得到「worker 上没有 serve 容器」的
// 二次失败——它看起来像被测程序的问题，实际是接线问题，排障成本极高。
// 而 `SetEvalMode(EvalModeServe)` 是**显式指定**，会绕过 ResolveEvalMode 的分发闸，
// 所以「两者同时可用」这条组合在真实组装处是可达的，必须被钉住。
func TestEngineServeModeTakesPrecedenceOverDistributed(t *testing.T) {
	engine, fake, runner, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}},
		[]serveScript{
			{summary: serveSummary(3, serveBaselineMetrics())},
			{summary: serveSummary(3, serveBetterMetrics())},
		})
	dist := &fakeBenchRunner{}
	engine.SetBenchRunner(dist) // 分发可用，但 serve 必须优先

	report, err := engine.Run(serveGoal(), serveActx(t))
	if err != nil {
		t.Fatalf("serve 模式 Run 不应失败：%v\n事件:\n%s", err, log.dump())
	}
	if got := dist.callCount(); got != 0 {
		t.Fatalf("serve 模式下分发 seam 必须一次都不被调用（否则会把 serve 请求丢给没有容器的 worker），实际 %d 次", got)
	}
	if got := runner.callCount(); got != 2 {
		t.Fatalf("基线 + 候选都应走 serve 采样，期望 2 次，实际 %d 次", got)
	}
	if got := fake.onceCount(); got != 0 {
		t.Fatalf("serve 模式下不应走 once 自测量，实际 adapter.Benchmark 被调用 %d 次", got)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("应有 1 个候选进入报告，实际 %d 个", len(report.Candidates))
	}
}

// TestEngineServeSpecLiftsWorkloadAndEnv 验证交给采样引擎的 spec 内容（基线口径的一部分）。
//
// 只断言「调用次数」会漏掉整类静默降级：窗口数没沿用引擎配置、负载参数没传、
// 客户端环境丢了——这三种填错都不会报错，只会让平台按默认值悄悄打测（用户看到
// 「平台没按我的配置打」却查不出原因）。所以这里直接断言 spec 的四个关键字段。
func TestEngineServeSpecLiftsWorkloadAndEnv(t *testing.T) {
	// 取值刻意避开 3（引擎默认）与 5（常见的硬编码候选值）：任何「没真正读引擎配置」
	// 的实现都会落到 3 或某个整数常量上，从而被下面的断言抓住。
	const wantRounds = 4
	fake := &fakeServeAdapter{onceMetrics: map[string]float64{"latency_ms": 3}}
	runner := &fakeServeRunner{script: []serveScript{
		{summary: serveSummary(wantRounds, serveBaselineMetrics())},
		{summary: serveSummary(wantRounds, serveBetterMetrics())},
	}}
	log := &eventLog{}
	engine := NewEngine(
		fake,
		benchmark.NewEngineWithRounds(wantRounds),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}},
		benchmark.Workload{ID: "serve-wl", Concurrency: 6, RequestRate: 120, WarmupSeconds: 7},
		benchmark.RunSpec{ExperimentID: "exp-serve", AdapterID: "fake-serve"},
	)
	engine.SetServeRunner(runner)
	engine.SetEvalMode(benchmark.EvalModeServe)
	engine.SetObserver(log.observe)

	actx := serveActx(t)
	actx.Environments = &adapter.ProgramEnvironments{
		Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "runtime-image"},
		Client:  &adapter.Environment{Kind: adapter.EnvDocker, Image: "client-image"},
	}

	if _, err := engine.Run(serveGoal(), actx); err != nil {
		t.Fatalf("Run 不应失败：%v\n事件:\n%s", err, log.dump())
	}

	for i := 0; i < runner.callCount(); i++ {
		spec, ok := runner.specAt(i)
		if !ok {
			t.Fatalf("第 %d 次 RunServe 的 spec 取不到", i)
		}
		who := "基线"
		if i > 0 {
			who = "候选"
		}
		if spec.Rounds != wantRounds {
			t.Fatalf("%s的采样窗口数必须沿用引擎轮次配置（%d），实际 %d：静默换成别的值会让 Pareto 判定口径漂移",
				who, wantRounds, spec.Rounds)
		}
		if spec.WarmupSeconds != 7 {
			t.Fatalf("%s的预热时长必须沿用 Workload（7s），实际 %d", who, spec.WarmupSeconds)
		}
		if spec.Load.Concurrency != 6 || spec.Load.RequestRate != 120 {
			t.Fatalf("%s的负载参数必须沿用 Workload（并发 6 / 速率 120），实际 %+v", who, spec.Load)
		}
		if spec.ClientEnv == nil || spec.ClientEnv.Image != "client-image" {
			t.Fatalf("%s的客户端环境必须来自 actx.ClientEnvironment（决定目标地址口径），实际 %+v", who, spec.ClientEnv)
		}
		if spec.RuntimeEnv == nil || spec.RuntimeEnv.Image != "runtime-image" {
			t.Fatalf("%s的运行环境必须随结果透出（只透出不参与分支决策），实际 %+v", who, spec.RuntimeEnv)
		}
		// 目标/工作目录/时长故意留空：RunServe 会按句柄与窗口时长覆盖，填了会被误读成「已按配置生效」。
		if spec.Load.Target.BaseURL != "" || spec.Load.WorkDir != "" || spec.Load.DurationSeconds != 0 {
			t.Fatalf("%s不应预填 Load.Target/WorkDir/DurationSeconds（会被 RunServe 覆盖，造成「填了没用」的误读），实际 %+v", who, spec.Load)
		}
	}
}

// TestEngineServeBaselineInsufficientWindowsAbortsTask 验证**基线**的窗口不足必须中止任务。
//
// 这是与候选路径的关键不对称：同样一个 ErrInsufficientWindows，候选只需跳过（数据不可比），
// 基线必须中止（没有可信基线就无法判定任何候选是否退化，回归判定与改善率全部以它为参照）。
// 若基线也「跳过」，引擎会在没有参照物的情况下继续评价候选——得到的 VALID/REGRESSION
// 全是无意义的，比直接失败更糟。
func TestEngineServeBaselineInsufficientWindowsAbortsTask(t *testing.T) {
	insufficient := fmt.Errorf("%w：有效窗口只有 2 个（< 3）", benchmark.ErrInsufficientWindows)
	short := serveSummary(0, nil)
	short.Windows = 2

	engine, fake, runner, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}},
		[]serveScript{{summary: short, err: insufficient}})

	report, err := engine.Run(serveGoal(), serveActx(t))
	if err == nil {
		t.Fatalf("基线窗口不足必须中止任务（没有可信基线就无从判定候选是否退化），实际返回报告：%+v\n事件:\n%s",
			report, log.dump())
	}
	if !strings.Contains(err.Error(), "没有可信基线") {
		t.Fatalf("错误信息必须说清「为什么不能继续」（没有可信基线），实际：%v", err)
	}
	if !strings.Contains(err.Error(), "已执行 2 个") {
		t.Fatalf("错误信息必须带上已执行窗口数（排障唯一线索），实际：%v", err)
	}
	if got := runner.callCount(); got != 1 {
		t.Fatalf("基线失败后不应再评价任何候选，期望只调用 1 次，实际 %d 次", got)
	}
	if got, want := fake.stopCount(), fake.startCount(); got != want {
		t.Fatalf("基线失败路径也必须回收目标，实际 Start=%d Stop=%d", want, got)
	}
}

// TestEngineServeBaselineCorrectnessFailureAbortsTask 验证 serve 基线的正确性失败必须中止任务。
//
// 与候选路径同样不对称：候选正确性失败照常计入打分（判 INVALID），基线正确性失败必须中止——
// 一个算错的基线给出的每个「改善率」都是错的。这条在 serve 模式下是新代码（runBaseline 重写），
// 原有用例只覆盖了「启动失败」与「采样成功」两条，没有覆盖「采样成功但基线自己算错了」。
func TestEngineServeBaselineCorrectnessFailureAbortsTask(t *testing.T) {
	engine, fake, runner, log := newServeFixture(t,
		[]map[string]interface{}{{"workers": 4}},
		[]serveScript{{summary: serveCorrectnessFailedSummary("基线程序自己的输出不确定")}})

	report, err := engine.Run(serveGoal(), serveActx(t))
	if err == nil {
		t.Fatalf("基线正确性失败必须中止任务，实际返回报告：%+v\n事件:\n%s", report, log.dump())
	}
	if !strings.Contains(err.Error(), "基线正确性校验失败") {
		t.Fatalf("错误信息应说明是基线正确性失败，实际：%v", err)
	}
	if !strings.Contains(err.Error(), "输出不确定") {
		t.Fatalf("错误信息应带上失败的具体原因（排障唯一线索），实际：%v", err)
	}
	if got := runner.callCount(); got != 1 {
		t.Fatalf("基线失败后不应再评价任何候选，实际调用 %d 次", got)
	}
	if got, want := fake.stopCount(), fake.startCount(); got != want {
		t.Fatalf("基线失败路径也必须回收目标，实际 Start=%d Stop=%d", want, got)
	}
}
