package benchmark

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件验证 serve 采样引擎（设计 C7 / B5 / B6）。
//
// 覆盖的判据分三类：
//  1. 门禁：Rounds < 3 必须硬失败（C10-2）、句柄/驱动缺失必须拒绝；
//  2. 正确性：状态码、两次响应体字节相同（确定性）、VerifyProbe 三条判据各自能拦住；
//  3. 采样与聚合：真跑 rsi-loadgen（真二进制 + 真 httptest 服务）产出齐套指标；
//     资源指标可以不可得（降级留痕）、MemoryPeakSinceBoot 必须换名字。
//
// ★ 所有真压测用例都设 RSI_LOADGEN_DIR 隔离仓库里的真实 bin/：产物选择器会从 CWD
// 向上回溯命中它，不隔离的话单测时长短取决于本机 bin/ 的内容（陷阱 3）。

// loadgenDriver 是测试用压测驱动：把平台的负载参数翻译成真实的 rsi-loadgen 命令。
//
// 它与 T04 的内置 HTTP 驱动同一分工（平台给 command + 协议，语义在驱动里），
// 但刻意不复用生产实现：这里要验证的是**采样引擎**，驱动保持最小可读，
// 失败用例的成因才单一。
type loadgenDriver struct {
	// probePath 是正确性探针路径。
	probePath string
	// loadPath 是压测打的目标路径。
	loadPath string
	// verifyErr 非 nil 时 VerifyProbe 恒失败（验证业务正确性门禁）。
	verifyErr error
	// badCommand 非空时用它替代真实命令（验证「窗口全失败」路径）。
	badCommand string
	// planExtra 原样写进 LoadPlan.Extra（模拟驱动侧的执行事实，如并发收敛留痕）。
	//
	// 刻意**不**在这个驱动里做任何并发 clamp：T02 的职责就是「原值透传」，
	// clamp 与留痕归驱动（见 adapter.HTTPLoadDriver 的 LoadExtraConcurrencyClampedFrom）。
	planExtra map[string]float64
	// plans 记录每次 BuildLoadPlan 收到的规格（断言窗口时长 / 并发真的传到了驱动）。
	plans []adapter.LoadSpec
	// seenParams / seenEnv 按调用顺序记录驱动看到的用例参数与上下文执行环境
	// （断言「用例参数只进 LoadSpec.Params、不进 Context.Environment」）。
	seenParams []map[string]string
	seenEnv    []map[string]string
}

func (d *loadgenDriver) BuildLoadPlan(ctx *adapter.Context, spec adapter.LoadSpec) (*adapter.LoadPlan, error) {
	d.plans = append(d.plans, spec)
	d.seenParams = append(d.seenParams, copyStringMap(spec.Params))
	env := map[string]string{}
	if ctx != nil {
		for key, value := range ctx.Environment {
			env[key] = value
		}
	}
	d.seenEnv = append(d.seenEnv, env)
	if d.badCommand != "" {
		return &adapter.LoadPlan{Command: d.badCommand, Protocol: adapter.LoadProtocolV1}, nil
	}
	concurrency := spec.Concurrency
	// 用例参数经 LoadSpec.Params 原样到达驱动（平台不解释它们的语义）。
	// ★ 回退 ctx.Environment 仅为兼容「参数放在执行环境变量里」的旧调用；
	//   新代码必须用 LoadSpec.Params（Environment 会污染被测进程的真实环境变量）。
	raw := strings.TrimSpace(spec.Params["concurrency"])
	if raw == "" && ctx != nil {
		raw = strings.TrimSpace(ctx.Environment["concurrency"])
	}
	if raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			concurrency = n
		}
	}
	if concurrency < 1 {
		concurrency = 2
	}
	duration := spec.DurationSeconds
	if duration < 1 {
		duration = 1
	}
	path := strings.TrimSpace(d.loadPath)
	if path == "" {
		path = "/"
	}
	command := fmt.Sprintf("{{loadgen}} -url {{target}} -path %s -duration %d -concurrency %d -quiet",
		path, duration, concurrency)
	plan := &adapter.LoadPlan{Command: command, Protocol: adapter.LoadProtocolV1}
	if len(d.planExtra) > 0 {
		plan.Extra = make(map[string]float64, len(d.planExtra))
		for key, value := range d.planExtra {
			plan.Extra[key] = value
		}
	}
	return plan, nil
}

func (d *loadgenDriver) ProbePath(ctx *adapter.Context) string { return d.probePath }

func (d *loadgenDriver) VerifyProbe(ctx *adapter.Context, body []byte) error {
	if d.verifyErr != nil {
		return d.verifyErr
	}
	if !strings.Contains(string(body), "ok") {
		return fmt.Errorf("探针响应体缺少自校验标记，实际前 40 字节：%q", firstBytes(body, 40))
	}
	return nil
}

// copyStringMap 复制一份 string map（nil 输入返回空 map，便于断言时不判空）。
func copyStringMap(src map[string]string) map[string]string {
	copied := make(map[string]string, len(src))
	for key, value := range src {
		copied[key] = value
	}
	return copied
}

// firstBytes 返回 body 的前 n 字节（用于错误信息，避免把整个响应体打出来）。
func firstBytes(body []byte, n int) string {
	if len(body) <= n {
		return string(body)
	}
	return string(body[:n])
}

// prepareRealLoadgen 把 {{loadgen}} 指向仓库里真实的压测器产物，并压短采样参数。
//
// 无产物时整条用例跳过（bin/ 不入库，CI 上没跑过 make build-loadgen 属常态），
// 而不是让采样引擎的测试去承担产物完整性的责任——那是 T04 的测试范围。
func prepareRealLoadgen(t *testing.T) {
	t.Helper()
	binDir, err := filepath.Abs(filepath.Join("..", "..", "bin"))
	if err != nil {
		t.Fatalf("解析仓库 bin 目录失败: %v", err)
	}
	t.Setenv(adapter.LoadgenDirEnv, binDir)
	artifact, resolveErr := adapter.ResolveLoadgen(nil)
	if resolveErr != nil {
		t.Skipf("压测器产物不可用（%v）：跳过真压测用例；先执行 make build-loadgen", resolveErr)
	}
	if artifact == nil {
		t.Skipf("bin/ 下没有当前平台的 rsi-loadgen 产物（bin 不入库，属常态）：跳过真压测用例；先执行 make build-loadgen")
	}
	// 预热 1s（下限是 3s，但环境变量是显式覆盖，允许调短——F-补6 的开发调试口径）。
	t.Setenv(ServeWarmupEnv, "1")
}

// stubServeResources 临时替换资源采样器（验证资源指标合并规则用）。
func stubServeResources(t *testing.T, fn func(context.Context, *adapter.ContainerHandle, time.Duration) (*adapter.ServeResourceSample, error)) {
	t.Helper()
	original := serveResourceSampler
	serveResourceSampler = fn
	t.Cleanup(func() { serveResourceSampler = original })
}

// deterministicServer 起一个「每次响应完全相同」的 HTTP 服务（serve 语义的最小被测对象）。
func deterministicServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok:1234"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// serveHandleFor 把 httptest 服务包成一个 local serve 句柄。
//
// 为什么可以直接合成句柄：RunServe 的契约就是「消费已就绪的 serve 句柄」，
// 真机路径由调用方 StartServe 产出它；采样引擎只需要 Kind + Endpoint 两个字段
// 就能解析出可达地址（adapter.ResolveLoadTarget）。
func serveHandleFor(t *testing.T, rawURL string) *adapter.ServeHandle {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("解析 httptest 地址失败: %v", err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatalf("解析端口失败（%q）: %v", rawURL, err)
	}
	return &adapter.ServeHandle{
		Kind:     adapter.EnvLocal,
		Key:      "prog-1|" + t.TempDir(),
		Endpoint: &adapter.ServeEndpoint{ContainerPort: port, Path: "/"},
	}
}

// baseServeSpec 构造一份最小可跑的 serve 评测输入（窗口压到 1s 以便测试快跑）。
func baseServeSpec(workDir string) ServeRunSpec {
	return ServeRunSpec{
		RunSpec: RunSpec{
			ExperimentID: "exp-1",
			CandidateID:  "cand-1",
			TaskID:       "task-1",
			ProgramID:    "prog-1",
			AdapterID:    "stub",
		},
		Load:          adapter.LoadSpec{Concurrency: 2, WorkDir: workDir},
		Rounds:        3,
		WindowSeconds: 1,
	}
}

// serveTestAdapter 构造一个「具备 serve 压测能力」的适配器。
func serveTestAdapter(driver adapter.LoadDriver) *stubAdapter {
	return &stubAdapter{
		driver:   driver,
		endpoint: &adapter.ServeEndpoint{ContainerPort: 8080, Path: "/"},
		manifest: &adapter.Manifest{
			AdapterID:     "stub",
			MetricSchemas: []adapter.MetricSchema{{Name: metricThroughput}, {Name: "latency_p99_ms", LowerIsBetter: true}, {Name: metricCPUSeconds, LowerIsBetter: true}},
		},
	}
}

// TestRunServeRejectsLessThanThreeRounds 是不变量 C10-2 的断言（设计给的用例名）。
func TestRunServeRejectsLessThanThreeRounds(t *testing.T) {
	// 门禁必须在「句柄 / 驱动」检查之前生效：这里故意传 nil 句柄，
	// 若实现把门禁挪到后面，错误信息就会变成「句柄为空」，本用例即失败。
	_, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(&loadgenDriver{}), &adapter.Context{}, nil, ServeRunSpec{Rounds: 2})
	if err == nil {
		t.Fatal("Rounds=2 必须直接返回 error（不静默提升到 3）")
	}
	msg := err.Error()
	for _, want := range []string{"至少 3 个采样窗口", "Pareto", "PROMISING"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("错误信息应说明 Pareto 后果，缺少 %q；实际：%s", want, msg)
		}
	}
}

func TestRunServeRejectsNilServeHandle(t *testing.T) {
	spec := baseServeSpec(t.TempDir())
	_, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(&loadgenDriver{}), &adapter.Context{}, nil, spec)
	if err == nil || !strings.Contains(err.Error(), "serve 句柄为空") {
		t.Fatalf("句柄为空应返回明确 error，实际 %v", err)
	}
}

func TestRunServeRejectsAdapterWithoutLoadDriver(t *testing.T) {
	a := &stubAdapter{endpoint: &adapter.ServeEndpoint{ContainerPort: 8080}}
	spec := baseServeSpec(t.TempDir())
	_, err := NewServeEngine().RunServe(context.Background(), a, &adapter.Context{}, &adapter.ServeHandle{}, spec)
	if err == nil || !strings.Contains(err.Error(), "LoadDriver") {
		t.Fatalf("未实现 LoadDriver 应返回明确 error，实际 %v", err)
	}
}

// TestRunServeCorrectnessFailsWhenProbeBodyNotDeterministic 验证「两次 body 字节相同」这条判据。
func TestRunServeCorrectnessFailsWhenProbeBodyNotDeterministic(t *testing.T) {
	var counter int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "ok:%d", atomic.AddInt64(&counter, 1))
	}))
	t.Cleanup(srv.Close)

	spec := baseServeSpec(t.TempDir())
	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(&loadgenDriver{}),
		&adapter.Context{ProgramID: "prog-1"}, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("正确性失败不应返回 error（与 RunBenchmark 语义一致），实际 %v", err)
	}
	if summary.Correctness.Passed {
		t.Fatal("两次响应体不同必须判正确性失败")
	}
	if !strings.Contains(summary.Correctness.Reason, "不一致") {
		t.Fatalf("失败原因应说明响应体不一致，实际：%s", summary.Correctness.Reason)
	}
	if summary.Benchmark.Status != StatusCorrectnessFailed {
		t.Fatalf("前置正确性失败时 Status 应为 %s，实际 %s", StatusCorrectnessFailed, summary.Benchmark.Status)
	}
	if summary.Windows != 0 {
		t.Fatalf("前置正确性失败后不应采样窗口，实际执行了 %d 个", summary.Windows)
	}
	if summary.Benchmark.Rounds != 0 {
		t.Fatalf("没采到窗口时 Rounds 必须为 0（否则报告看起来像跑过），实际 %d", summary.Benchmark.Rounds)
	}
}

// TestRunServeCorrectnessFailsWhenVerifyProbeRejects 验证业务正确性门禁（F-补3 的唯一判据）。
func TestRunServeCorrectnessFailsWhenVerifyProbeRejects(t *testing.T) {
	srv := deterministicServer(t)
	driver := &loadgenDriver{verifyErr: fmt.Errorf("自校验字段不匹配（期望 checksum 4242）")}
	spec := baseServeSpec(t.TempDir())
	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver),
		&adapter.Context{ProgramID: "prog-1"}, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("正确性失败不应返回 error，实际 %v", err)
	}
	if summary.Correctness.Passed {
		t.Fatal("VerifyProbe 返回 error 时必须判正确性失败")
	}
	if !strings.Contains(summary.Correctness.Reason, "VerifyProbe") {
		t.Fatalf("失败原因应指向 VerifyProbe，实际：%s", summary.Correctness.Reason)
	}
	if !strings.Contains(summary.Correctness.Reason, "自校验字段不匹配") {
		t.Fatalf("失败原因应带上 Adapter 给的原始错误（排障唯一线索），实际：%s", summary.Correctness.Reason)
	}
	if summary.Windows != 0 {
		t.Fatalf("前置正确性失败后不应采样窗口，实际 %d 个", summary.Windows)
	}
}

// TestRunServeRealLoadgenEndToEnd 是真跑用例：httptest 服务 + 真实 rsi-loadgen 二进制。
func TestRunServeRealLoadgenEndToEnd(t *testing.T) {
	prepareRealLoadgen(t)
	srv := deterministicServer(t)
	workDir := t.TempDir()
	driver := &loadgenDriver{probePath: "/", loadPath: "/"}
	spec := baseServeSpec(workDir)
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}

	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), actx, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("真跑 serve 评测失败: %v", err)
	}
	result := summary.Benchmark
	if result.Status != StatusCompleted {
		t.Fatalf("Status 应为 %s，实际 %s（正确性原因：%s）", StatusCompleted, result.Status, result.Correctness.Reason)
	}
	if !result.Correctness.Passed {
		t.Fatalf("正确性应通过，实际原因：%s", result.Correctness.Reason)
	}
	if result.Rounds != spec.Rounds {
		t.Fatalf("Rounds 应等于采样窗口数 %d，实际 %d", spec.Rounds, result.Rounds)
	}
	if summary.Windows != spec.Rounds {
		t.Fatalf("应执行 %d 个窗口，实际 %d 个", spec.Rounds, summary.Windows)
	}

	// 指标齐套：客户端侧 8 个 + （资源侧可能缺失，见下一条用例）。
	for _, name := range []string{
		metricThroughput, metricErrorRate,
		"latency_p50_ms", "latency_p90_ms", "latency_p95_ms", "latency_p99_ms",
		"latency_max_ms", "latency_mean_ms",
	} {
		stats, ok := result.Metrics[name]
		if !ok {
			t.Fatalf("指标 %q 缺失，实际指标：%v", name, metricNames(result.Metrics))
		}
		if len(stats.Values) != spec.Rounds {
			t.Fatalf("指标 %q 应有 %d 个窗口值，实际 %d 个", name, spec.Rounds, len(stats.Values))
		}
	}
	if mean := result.Metrics[metricThroughput].Mean; mean <= 0 {
		t.Fatalf("throughput 均值应 > 0，实际 %v", mean)
	}
	// 驱动确实收到了「窗口时长 = 1s」的规格（否则会跑默认 8s，测试也就白等了）。
	if len(driver.plans) == 0 {
		t.Fatal("驱动没有收到任何 BuildLoadPlan 调用")
	}
	if got := driver.plans[0].DurationSeconds; got != spec.WindowSeconds {
		t.Fatalf("驱动收到的窗口时长应为 %d，实际 %d", spec.WindowSeconds, got)
	}
	t.Logf("真压测结果：windows=%d rounds=%d throughput=%.2f ops/s error_rate=%v latency_p50=%.3fms p99=%.3fms max=%.3fms；降级提示=%v",
		summary.Windows, result.Rounds,
		result.Metrics[metricThroughput].Mean,
		result.Metrics[metricErrorRate].Mean,
		result.Metrics["latency_p50_ms"].Mean,
		result.Metrics["latency_p99_ms"].Mean,
		result.Metrics["latency_max_ms"].Mean,
		summary.Degraded)
}

// TestRunServeKeepsSinceBootMemoryPeakOutOfComparableMetrics 验证 MemoryPeakSinceBoot 的处理。
//
// 这条规则不写清楚就会出现「先跑的候选被系统性判成更费内存」的假数据：
// cgroup memory.peak 是容器创建以来的水位，含启动峰值，横向比较无意义。
func TestRunServeKeepsSinceBootMemoryPeakOutOfComparableMetrics(t *testing.T) {
	prepareRealLoadgen(t)
	stubServeResources(t, func(ctx context.Context, h *adapter.ContainerHandle, window time.Duration) (*adapter.ServeResourceSample, error) {
		return &adapter.ServeResourceSample{
			CPUSeconds:          0.5,
			CPUCores:            0.5,
			MemoryPeakBytes:     12 << 20,
			MemoryPeakSinceBoot: true,
			MemoryMeanBytes:     8 << 20,
		}, nil
	})

	srv := deterministicServer(t)
	workDir := t.TempDir()
	spec := baseServeSpec(workDir)
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}
	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(&loadgenDriver{}), actx, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("真跑 serve 评测失败: %v", err)
	}
	metrics := summary.Benchmark.Metrics
	if _, ok := metrics[metricMemoryPeakBytes]; ok {
		t.Fatalf("MemoryPeakSinceBoot=true 时不得写 %q（会被 Pareto 横向比较），实际指标：%v", metricMemoryPeakBytes, metricNames(metrics))
	}
	sinceBoot, ok := metrics[metricMemoryPeakSinceBootKey]
	if !ok {
		t.Fatalf("应写入 %q，实际指标：%v", metricMemoryPeakSinceBootKey, metricNames(metrics))
	}
	if sinceBoot.Mean != float64(12<<20) {
		t.Fatalf("%q 均值应为 %d，实际 %v", metricMemoryPeakSinceBootKey, 12<<20, sinceBoot.Mean)
	}
	for _, name := range []string{metricCPUSeconds, metricCPUCores, metricMemoryMeanBytes} {
		if _, ok := metrics[name]; !ok {
			t.Fatalf("资源指标 %q 应随采样结果写入，实际指标：%v", name, metricNames(metrics))
		}
	}
}

// TestRunServeDegradesWhenResourceSampleUnavailable 验证资源指标不可得时的降级留痕。
//
// 默认采样器在「没有容器句柄」时必然失败（local serve / 合成句柄），这让本用例
// 不需要任何注入：它测的正是「资源采不到 → Degraded 非空、且不产出假的资源指标」。
func TestRunServeDegradesWhenResourceSampleUnavailable(t *testing.T) {
	prepareRealLoadgen(t)
	srv := deterministicServer(t)
	workDir := t.TempDir()
	spec := baseServeSpec(workDir)
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}
	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(&loadgenDriver{}), actx, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("资源不可得不应让评测失败（数据仍可比，只是缺资源维度）: %v", err)
	}
	if len(summary.Degraded) == 0 {
		t.Fatal("资源指标不可得必须在 Degraded 里留痕，否则用户会以为这批数据含资源维度")
	}
	found := false
	for _, msg := range summary.Degraded {
		if strings.Contains(msg, "资源指标不可得") {
			found = true
		}
	}
	if !found {
		t.Fatalf("Degraded 应说明资源指标不可得，实际：%v", summary.Degraded)
	}
	for _, name := range []string{metricCPUSeconds, metricCPUCores, metricMemoryMeanBytes} {
		if _, ok := summary.Benchmark.Metrics[name]; ok {
			t.Fatalf("资源采不到时不应产出 %q（宁可缺失也不要假数据）", name)
		}
	}
	if summary.ResourceSrc != "" {
		t.Fatalf("资源完全取不到时 ResourceSrc 应为空，实际 %q", summary.ResourceSrc)
	}
}

// TestRunServeAbortsWhenWindowsKeepFailing 验证连续窗口失败的中止语义（B6 失败路径矩阵）。
func TestRunServeAbortsWhenWindowsKeepFailing(t *testing.T) {
	// 命令必然失败且不输出协议行 → 每个窗口都是失败窗口。
	driver := &loadgenDriver{badCommand: "exit 3"}
	srv := deterministicServer(t)
	workDir := t.TempDir()
	spec := baseServeSpec(workDir)
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}
	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), actx, serveHandleFor(t, srv.URL), spec)
	if err == nil {
		t.Fatal("所有窗口都失败时必须返回 error（候选不产出可比数据）")
	}
	if summary == nil {
		t.Fatal("失败时也应返回已采集的 summary（供事件排障）")
	}
	if len(summary.Degraded) == 0 {
		t.Fatal("窗口失败必须在 Degraded 里逐条留痕")
	}
	if !strings.Contains(err.Error(), "采样窗口失败") {
		t.Fatalf("错误信息应说明是采样窗口失败，实际：%v", err)
	}
	// 「连续失败中止」与「有效窗口不足」是两种处置，不能被同一个哨兵覆盖。
	if errors.Is(err, ErrInsufficientWindows) {
		t.Fatalf("连续失败中止不应被判成 ErrInsufficientWindows（两者语义不同），实际：%v", err)
	}
}

// TestRunServeReturnsSentinelWhenWindowsAreInsufficient 验证「有效窗口 < 3」的可判别错误。
//
// 为什么要哨兵而不是字符串匹配：T03 要对它做「跳过该候选」的特殊处理，
// 错误文案一改、字符串匹配就静默失效。
//
// 构造方式：一个「时好时坏」的压测命令——用计数器文件让第 1、3 次执行失败（预热算第 1 次），
// 于是有效采样窗口只有 2 个，且**不**触发「连续 3 个窗口失败」的中止分支。
func TestRunServeReturnsSentinelWhenWindowsAreInsufficient(t *testing.T) {
	prepareRealLoadgen(t)
	counter := filepath.Join(t.TempDir(), "windows.cnt")
	// {{loadgen}} / {{target}} 必须留在命令串里（换成脚本文件就没人做占位符替换了）。
	driver := &loadgenDriver{badCommand: fmt.Sprintf(
		`n=$(cat %s 2>/dev/null || echo 0); n=$((n+1)); echo $n > %s; case $n in 1|3) exit 3;; esac; `+
			`{{loadgen}} -url {{target}} -duration 1 -concurrency 2 -quiet`,
		counter, counter)}

	srv := deterministicServer(t)
	workDir := t.TempDir()
	spec := baseServeSpec(workDir)
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}

	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), actx, serveHandleFor(t, srv.URL), spec)
	if err == nil {
		t.Fatalf("有效窗口只有 2 个时必须返回 error，实际成功：windows=%d rounds=%d", summary.Windows, summary.Benchmark.Rounds)
	}
	if !errors.Is(err, ErrInsufficientWindows) {
		t.Fatalf("错误应可被 errors.Is(err, ErrInsufficientWindows) 判别，实际：%v", err)
	}
	if summary == nil {
		t.Fatal("返回该错误时也应给出 summary（供事件说明哪几个窗口失败了）")
	}
	if !strings.Contains(err.Error(), "有效窗口只有 2 个") {
		t.Fatalf("错误信息应给出实际有效窗口数，实际：%v", err)
	}
	if summary.Windows != spec.Rounds {
		t.Fatalf("应执行 %d 个采样窗口，实际 %d 个", spec.Rounds, summary.Windows)
	}
}

// TestServeCaseRunnerDrivesMatrix 是本轮「第一次真正驱动 RunMatrix」的断言（A5 / B6）。
func TestServeCaseRunnerDrivesMatrix(t *testing.T) {
	prepareRealLoadgen(t)
	srv := deterministicServer(t)
	workDir := t.TempDir()
	driver := &loadgenDriver{probePath: "/", loadPath: "/"}
	spec := baseServeSpec(workDir)
	spec.Matrix = &LoadMatrix{
		Cases: []LoadCase{
			{Name: "并发 2", Params: map[string]string{"concurrency": "2"}, Weight: 1},
			{Name: "并发 4", Params: map[string]string{"concurrency": "4"}, Weight: 1},
		},
		Evaluation: EvalWeightedMean,
	}
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir, Environment: map[string]string{"KEEP_ME": "1"}}

	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), actx, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("矩阵 serve 评测失败: %v", err)
	}
	if summary.Matrix == nil {
		t.Fatal("Matrix 非 nil 时必须产出矩阵明细")
	}
	if len(summary.Matrix.Cases) != 2 {
		t.Fatalf("应有 2 个用例结果，实际 %d 个", len(summary.Matrix.Cases))
	}
	if summary.Matrix.Failed != 0 {
		t.Fatalf("不应有失败用例，实际 %d 个（首个失败原因：%s）", summary.Matrix.Failed, summary.Matrix.Cases[0].Error)
	}
	if len(summary.Matrix.Aggregate) == 0 {
		t.Fatal("矩阵聚合结果为空")
	}
	if got := summary.Windows; got != 2*spec.Rounds {
		t.Fatalf("矩阵模式应执行 %d 个窗口（2 用例 × %d 轮），实际 %d 个", 2*spec.Rounds, spec.Rounds, got)
	}
	// 每个用例的 MetricStats 首次被真正填充（该字段定义了很久一直空着）。
	for _, c := range summary.Matrix.Cases {
		if !c.Correctness.Passed {
			t.Fatalf("用例 %q 的正确性应通过，实际原因：%s", c.Case.Name, c.Correctness.Reason)
		}
		if len(c.MetricStats) == 0 {
			t.Fatalf("用例 %q 的 MetricStats 应被填充", c.Case.Name)
		}
		if len(c.Metrics) == 0 {
			t.Fatalf("用例 %q 的 Metrics 应被填充", c.Case.Name)
		}
	}
	// 矩阵聚合值的口径（见 applyMatrixAggregate）：Mean 等于跨用例聚合值，
	// 分布用 Samples/StdDev 表达（由各用例内部的窗口方差传播而来），
	// 且**不伪造 Values** —— 聚合值无法还原成窗口序列，硬凑一个单元素切片就是假样本。
	propagated := 0
	for name, stats := range summary.Benchmark.Metrics {
		if want, ok := summary.Matrix.Aggregate[name]; ok && stats.Mean != want {
			t.Fatalf("矩阵模式下指标 %q 的 Mean 应等于聚合值 %v，实际 %v", name, want, stats.Mean)
		}
		if len(stats.Values) > 1 {
			t.Fatalf("矩阵模式下指标 %q 不该把多轮均值塞进 Values，实际 %d 个", name, len(stats.Values))
		}
		if stats.Samples < minServeRounds {
			t.Fatalf("矩阵模式下指标 %q 必须保留用例内窗口分布（Samples>=%d），实际 %d"+
				"（方差被抹平会让优化器的统计判定退化成「样本不足」）", name, minServeRounds, stats.Samples)
		}
		// 只在「用例内部的窗口值确实有抖动」时要求 StdDev>0：error_rate 这类量化指标
		// 每个窗口都相同，传播结果本来就该是 0（optimizer 会用零方差守卫判「无法判定」）。
		if caseWindowsVary(summary.Matrix.Cases, name) {
			propagated++
			if stats.StdDev <= 0 {
				t.Fatalf("矩阵模式下指标 %q 的用例窗口有抖动，传播后的 StdDev 必须 > 0，实际 %v",
					name, stats.StdDev)
			}
		}
	}
	if propagated == 0 {
		t.Fatal("没有任何指标传播出非零方差：说明方差仍然被抹平了（传播逻辑没生效）")
	}
	if summary.Benchmark.Rounds < minServeRounds {
		t.Fatalf("矩阵模式的 Rounds 也必须 >= %d，实际 %d", minServeRounds, summary.Benchmark.Rounds)
	}
	// 用例参数确实经 Context.Environment 到达驱动（平台零语义，只做透传）。
	var concurrent []int
	for _, plan := range driver.plans {
		concurrent = append(concurrent, plan.Concurrency)
	}
	if len(driver.plans) < 2 {
		t.Fatalf("两个用例应各构建一次压测计划，实际 %d 次", len(driver.plans))
	}

	// 用例参数必须经 LoadSpec.Params 到达驱动，且**不得**出现在 Context.Environment 里
	// （环境变量会进 exec.Cmd.Env / docker -e，把用例参数当环境变量会污染进程环境）。
	seenConcurrency := map[string]bool{}
	for i, params := range driver.seenParams {
		if len(params) == 0 {
			continue // 预热那次没有用例参数
		}
		value := params["concurrency"]
		if value == "" {
			t.Fatalf("第 %d 次 BuildLoadPlan 的 LoadSpec.Params 缺少 concurrency：%v", i+1, params)
		}
		seenConcurrency[value] = true
		if _, leaked := driver.seenEnv[i]["concurrency"]; leaked {
			t.Fatalf("用例参数不得出现在 Context.Environment 里（会污染进程环境），第 %d 次调用泄漏了 concurrency=%q",
				i+1, driver.seenEnv[i]["concurrency"])
		}
		if driver.seenEnv[i]["KEEP_ME"] != "1" {
			t.Fatalf("用户自己配置的环境变量必须原样保留，第 %d 次调用看到：%v", i+1, driver.seenEnv[i])
		}
	}
	if !seenConcurrency["2"] || !seenConcurrency["4"] {
		t.Fatalf("两个用例的参数应分别为 concurrency=2 / 4，实际到达驱动的取值：%v", seenConcurrency)
	}
	t.Logf("矩阵用例参数透传：驱动收到的 plans=%d（首个规格 concurrency=%d），窗口数=%d，聚合指标=%v",
		len(driver.plans), driver.plans[0].Concurrency, summary.Windows, metricNames(summary.Benchmark.Metrics))
}

// TestResolveServeWindowSecondsPrefersExplicit 验证窗口时长 / 预热时长的解析优先级。
func TestResolveServeWindowSecondsPrefersExplicit(t *testing.T) {
	t.Setenv(ServeWindowEnv, "5")
	if got := resolveServeWindowSeconds(2); got != 2 {
		t.Fatalf("显式窗口时长应优先，实际 %d", got)
	}
	if got := resolveServeWindowSeconds(0); got != 5 {
		t.Fatalf("未显式声明时应读 %s，实际 %d", ServeWindowEnv, got)
	}
	t.Setenv(ServeWindowEnv, "不是数字")
	if got := resolveServeWindowSeconds(0); got != defaultServeWindowSeconds {
		t.Fatalf("非法环境变量应回落默认 %d，实际 %d", defaultServeWindowSeconds, got)
	}
}

func TestResolveServeWarmupSecondsHonoursFloor(t *testing.T) {
	t.Setenv(ServeWarmupEnv, "")
	if got := resolveServeWarmupSeconds(0); got != minServeWarmupSeconds {
		t.Fatalf("未声明预热时应取下限 %d，实际 %d", minServeWarmupSeconds, got)
	}
	if got := resolveServeWarmupSeconds(1); got != minServeWarmupSeconds {
		t.Fatalf("程序声明的预热低于下限时应抬到 %d，实际 %d", minServeWarmupSeconds, got)
	}
	if got := resolveServeWarmupSeconds(10); got != 10 {
		t.Fatalf("程序声明 10s 应保持不变，实际 %d", got)
	}
	t.Setenv(ServeWarmupEnv, "1")
	if got := resolveServeWarmupSeconds(0); got != 1 {
		t.Fatalf("环境变量应可显式覆盖（开发调试调短），实际 %d", got)
	}
}

// TestRunServePassesRawConcurrencyToDriver 验证平台**不**自己 clamp 并发度。
//
// 为什么这条必须存在：并发 clamp 的留痕做在驱动里（HTTPLoadDriver 会写
// LoadExtraConcurrencyClampedFrom）。若平台在组装 LoadSpec 时先 clamp，驱动的留痕就
// 永远不触发——用户看到「并发调到 9000 但吞吐不涨」时，报告里没有任何线索说明
// 参数其实被收敛到了 4096。
func TestRunServePassesRawConcurrencyToDriver(t *testing.T) {
	const rawConcurrency = 9000
	driver := &loadgenDriver{badCommand: "exit 3"} // 窗口注定失败，本用例只看驱动收到的规格
	srv := deterministicServer(t)
	workDir := t.TempDir()
	spec := baseServeSpec(workDir)
	spec.Load.Concurrency = rawConcurrency
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}

	// 窗口失败会返回 error（候选不产出可比数据），这里不关心；只看驱动收到的规格。
	_, _ = NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), actx, serveHandleFor(t, srv.URL), spec)
	if len(driver.plans) == 0 {
		t.Fatal("驱动没有收到任何 BuildLoadPlan 调用")
	}
	for i, plan := range driver.plans {
		if plan.Concurrency != rawConcurrency {
			t.Fatalf("第 %d 次 BuildLoadPlan 收到的并发度应为原始值 %d（clamp 归驱动），实际 %d",
				i+1, rawConcurrency, plan.Concurrency)
		}
	}
}

// TestRunServeTreatsClampedConcurrencyAsNoteNotMetric 验证「执行事实」不会被当成指标。
//
// LoadPlan.Extra 里的 concurrency_clamped_from 由平台并入 LoadReport.Extra；
// 若采样引擎原样搬进 Metrics，它会变成一个「看起来像测量值」的假指标
// （concurrency_clamped_from=9000），甚至会出现在 Pareto/前端指标表里。
func TestRunServeTreatsClampedConcurrencyAsNoteNotMetric(t *testing.T) {
	prepareRealLoadgen(t)
	const rawConcurrency = 9000
	// 除了真实的并发收敛留痕，再杜撰两个「未来可能出现的」执行事实键：
	// 断言机制对**任意** plan.Extra 键都成立（全部不进指标表），而不是只认一个写死的名字。
	driver := &loadgenDriver{
		probePath: "/",
		loadPath:  "/",
		planExtra: map[string]float64{
			adapter.LoadExtraConcurrencyClampedFrom: rawConcurrency,
			"timeout_derived_seconds":               54,
			"retry_count":                           2,
		},
	}
	srv := deterministicServer(t)
	workDir := t.TempDir()
	spec := baseServeSpec(workDir)
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}

	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), actx, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("真跑 serve 评测失败: %v", err)
	}
	// ① plan.Extra 的**所有**键都不得进指标表（结构性保证，与键名无关）。
	for _, factKey := range []string{
		adapter.LoadExtraConcurrencyClampedFrom,
		"timeout_derived_seconds",
		"retry_count",
	} {
		if _, ok := summary.Benchmark.Metrics[factKey]; ok {
			t.Fatalf("%q 是执行事实（来自 LoadPlan.Extra），不得作为指标产出，实际指标：%v",
				factKey, metricNames(summary.Benchmark.Metrics))
		}
	}
	// ② 没有文案的事实键不产生噪音（否则每个候选都会刷一条没人看得懂的提示，
	//    Degraded 会被无视）；有文案的并发收敛提示必须恰好一条。
	for _, silentKey := range []string{"timeout_derived_seconds", "retry_count"} {
		if hasDegraded(summary.Degraded, silentKey) {
			t.Fatalf("没有文案的执行事实键 %q 不应产生 Degraded 噪音，实际：%v", silentKey, summary.Degraded)
		}
	}
	if !hasDegraded(summary.Degraded, "已被驱动收敛") {
		t.Fatalf("并发收敛必须有提示，实际：%v", summary.Degraded)
	}
	found := ""
	for _, msg := range summary.Degraded {
		if strings.Contains(msg, "已被驱动收敛") {
			found = msg
		}
	}
	if found == "" {
		t.Fatalf("并发被收敛必须在 Degraded 里留痕（否则用户看不出参数没生效），实际：%v", summary.Degraded)
	}
	if !strings.Contains(found, "9000") || !strings.Contains(found, strconv.Itoa(adapter.MaxLoadConcurrency)) {
		t.Fatalf("留痕应同时给出原始并发度与上限，实际：%s", found)
	}
	// 同一条提示不应按窗口重复 3 次。
	count := 0
	for _, msg := range summary.Degraded {
		if strings.Contains(msg, "已被驱动收敛") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("同一条收敛提示应去重为 1 条，实际 %d 条", count)
	}
}

// TestRunServeWithBuiltinHTTPLoadDriver 用 T04 的生产驱动跑一遍（两层组合的正确性）。
//
// 意义：内嵌驱动（adapter.NewHTTPLoadDriver）与采样引擎是两个人写的两层，
// 这里断言「驱动的命令拼装 + 平台的窗口执行 + 指标映射」能真的串起来，
// 而不是各自单测都绿、拼起来打错地址。
func TestRunServeWithBuiltinHTTPLoadDriver(t *testing.T) {
	prepareRealLoadgen(t)
	srv := deterministicServer(t)
	workDir := t.TempDir()
	driver := adapter.NewHTTPLoadDriver(adapter.HTTPLoadOptions{
		Method:          "GET",
		Path:            "/",
		DeclaredMetrics: []string{metricThroughput, "latency_p99_ms", metricCPUSeconds},
	})
	spec := baseServeSpec(workDir)
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}

	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(driver), actx, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("用内置 HTTP 驱动跑 serve 评测失败: %v", err)
	}
	result := summary.Benchmark
	if result.Status != StatusCompleted {
		t.Fatalf("Status 应为 %s，实际 %s（正确性原因：%s）", StatusCompleted, result.Status, result.Correctness.Reason)
	}
	if result.Rounds != spec.Rounds {
		t.Fatalf("Rounds 应为 %d，实际 %d", spec.Rounds, result.Rounds)
	}
	if mean := result.Metrics[metricThroughput].Mean; mean <= 0 {
		t.Fatalf("throughput 均值应 > 0，实际 %v（指标：%v）", mean, metricNames(result.Metrics))
	}
	if _, ok := result.Metrics["latency_p99_ms"]; !ok {
		t.Fatalf("内置驱动的延迟指标应被映射为 latency_p99_ms，实际指标：%v", metricNames(result.Metrics))
	}
	t.Logf("内置驱动链路：windows=%d throughput=%.2f ops/s p99=%.3fms",
		summary.Windows, result.Metrics[metricThroughput].Mean, result.Metrics["latency_p99_ms"].Mean)
}

// recordingDriver 是一个「记录命令」的代理驱动：内部委托给生产驱动（如内置 HTTP 驱动），
// 同时把每次产出的命令与用例参数记下来。
//
// 为什么用代理而不是又写一个假驱动：本用例要证明的是「生产驱动的 Params → 命令」
// 这条真实链路，代理不改变任何行为，只做观测。
type recordingDriver struct {
	inner    adapter.LoadDriver
	commands []string
	params   []map[string]string
}

func (r *recordingDriver) BuildLoadPlan(ctx *adapter.Context, spec adapter.LoadSpec) (*adapter.LoadPlan, error) {
	r.params = append(r.params, copyStringMap(spec.Params))
	plan, err := r.inner.BuildLoadPlan(ctx, spec)
	if plan != nil {
		r.commands = append(r.commands, plan.Command)
	} else {
		r.commands = append(r.commands, "")
	}
	return plan, err
}

func (r *recordingDriver) ProbePath(ctx *adapter.Context) string { return r.inner.ProbePath(ctx) }

func (r *recordingDriver) VerifyProbe(ctx *adapter.Context, body []byte) error {
	return r.inner.VerifyProbe(ctx, body)
}

// TestRunServeMatrixVariesLoadPerCaseThroughParams 是「矩阵 × serve」的端到端证明。
//
// 断言链：LoadCase.Params → LoadSpec.Params → 内置驱动识别 concurrency 键 →
// 每个 case 的命令行 `-concurrency` 不同 → 两个 case 打的负载确实不同。
// 若这条链断了（例如参数还塞在环境变量里、或通用驱动不认这些键），
// 矩阵每个 case 会打出完全相同的负载，矩阵等于白跑。
func TestRunServeMatrixVariesLoadPerCaseThroughParams(t *testing.T) {
	prepareRealLoadgen(t)
	srv := deterministicServer(t)
	workDir := t.TempDir()
	recorder := &recordingDriver{inner: adapter.NewHTTPLoadDriver(adapter.HTTPLoadOptions{
		Method:          "GET",
		Path:            "/",
		DeclaredMetrics: []string{metricThroughput, "latency_p99_ms"},
	})}
	spec := baseServeSpec(workDir)
	spec.Load.Concurrency = 2
	spec.Matrix = &LoadMatrix{
		Cases: []LoadCase{
			{Name: "并发 2", Params: map[string]string{adapter.HTTPLoadParamConcurrency: "2"}, Weight: 1},
			{Name: "并发 8", Params: map[string]string{adapter.HTTPLoadParamConcurrency: "8"}, Weight: 1},
		},
		Evaluation: EvalWeightedMean,
	}
	actx := &adapter.Context{ProgramID: "prog-1", WorkDir: workDir}

	summary, err := NewServeEngine().RunServe(context.Background(), serveTestAdapter(recorder), actx, serveHandleFor(t, srv.URL), spec)
	if err != nil {
		t.Fatalf("矩阵 serve 评测失败: %v", err)
	}
	if summary.Matrix == nil || len(summary.Matrix.Cases) != 2 {
		t.Fatalf("应有 2 个用例结果，实际 %+v", summary.Matrix)
	}
	if summary.Matrix.Failed != 0 {
		t.Fatalf("不应有失败用例，实际 %d 个（首个失败原因：%s）", summary.Matrix.Failed, summary.Matrix.Cases[0].Error)
	}

	// 只看带用例参数的那几次调用（预热那次的 Params 为空）。
	caseCommands := make(map[string]string, 2) // concurrency 取值 → 命令
	for i, params := range recorder.params {
		if len(params) == 0 {
			continue
		}
		concurrency := params[adapter.HTTPLoadParamConcurrency]
		if concurrency == "" {
			t.Fatalf("第 %d 次调用的 Params 缺少 %s：%v", i+1, adapter.HTTPLoadParamConcurrency, params)
		}
		caseCommands[concurrency] = recorder.commands[i]
	}
	if len(caseCommands) != 2 {
		t.Fatalf("应有 2 个不同并发度的用例命令，实际：%v", caseCommands)
	}
	if caseCommands["2"] == caseCommands["8"] {
		t.Fatalf("两个 case 的压测命令不得相同（否则矩阵等于白跑）：%s", caseCommands["2"])
	}
	for concurrency, command := range caseCommands {
		if !strings.Contains(command, "-concurrency "+concurrency) {
			t.Fatalf("并发度 %s 的命令应带 -concurrency %s，实际：%s", concurrency, concurrency, command)
		}
	}
	if mean := summary.Benchmark.Metrics[metricThroughput].Mean; mean <= 0 {
		t.Fatalf("矩阵聚合的 throughput 应 > 0，实际 %v", mean)
	}
	t.Logf("矩阵 2-case 命令差异：\n  case[并发 2] = %s\n  case[并发 8] = %s", caseCommands["2"], caseCommands["8"])
}

// hasDegraded 报告 degraded 里是否有包含 substr 的条目。
func hasDegraded(degraded []string, substr string) bool {
	for _, msg := range degraded {
		if strings.Contains(msg, substr) {
			return true
		}
	}
	return false
}

// metricNames 返回指标名集合（排序后再返回，便于断言信息可读）。
func metricNames(metrics map[string]*MetricStats) []string {
	names := make([]string, 0, len(metrics))
	for name := range metrics {
		names = append(names, name)
	}
	return names
}

// caseWindowsVary 判断某个指标在各用例内部的窗口值是否**存在抖动**。
//
// 用途：矩阵路径的方差传播只对「窗口值有抖动」的指标产生非零 StdDev；
// 全部窗口值相同时（error_rate 这类量化/阶梯指标）StdDev=0 是**正确结果**，
// 断言它必须 >0 会把正确实现判红。
func caseWindowsVary(cases []CaseResult, metric string) bool {
	for i := range cases {
		st, ok := cases[i].MetricStats[metric]
		if !ok || len(st.Values) < 2 {
			continue
		}
		for _, v := range st.Values[1:] {
			if v != st.Values[0] {
				return true
			}
		}
	}
	return false
}
