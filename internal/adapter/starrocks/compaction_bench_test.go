package starrocks

import (
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// ---- 配置解析（纯函数） ----

func TestParseBenchConfigDefaults(t *testing.T) {
	// 未配置：静态模式 + 默认参数，且 nil ctx 不应 panic。
	for _, ctx := range []*adapter.Context{nil, {}} {
		cfg := parseBenchConfig(ctx)
		if cfg.Mode != benchModeStatic {
			t.Fatalf("默认模式应为 static，got %q", cfg.Mode)
		}
		if cfg.BaseRows != defaultBenchBaseRows {
			t.Fatalf("默认 base_rows 应为 %d，got %d", defaultBenchBaseRows, cfg.BaseRows)
		}
		if cfg.Batches != defaultCompactionBatches {
			t.Fatalf("默认批数应为 %d，got %d", defaultCompactionBatches, cfg.Batches)
		}
		if cfg.BatchRows != defaultCompactionBatchRows {
			t.Fatalf("默认每批行数应为 %d，got %d", defaultCompactionBatchRows, cfg.BatchRows)
		}
	}
}

func TestParseBenchConfigStaticKeysIgnored(t *testing.T) {
	// 配置了 compaction 参数但未配置 bench_mode：仍应保持静态模式（向后兼容）。
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		keyCompactionBatches:   100,
		keyCompactionBatchRows: 10000,
	}}
	cfg := parseBenchConfig(ctx)
	if cfg.Mode != benchModeStatic {
		t.Fatalf("未配置 bench_mode 时应保持静态模式，got %q", cfg.Mode)
	}
}

func TestParseBenchConfigCompaction(t *testing.T) {
	// 模拟 JSON 反序列化：数字为 float64。
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		keyBenchMode:             " Compaction ",
		keyCompactionBatches:     float64(8),
		keyCompactionBatchRows:   float64(2500),
		keyBenchBaseRows:         float64(50000),
		keyCompactionWaitSeconds: float64(2),
		keyBenchTimeoutSeconds:   float64(120),
	}}
	cfg := parseBenchConfig(ctx)
	if cfg.Mode != benchModeCompaction {
		t.Fatalf("模式应为 compaction，got %q", cfg.Mode)
	}
	if cfg.Batches != 8 || cfg.BatchRows != 2500 || cfg.BaseRows != 50000 {
		t.Fatalf("参数解析错误: %+v", cfg)
	}
	if cfg.Wait != 2*time.Second || cfg.Timeout != 120*time.Second {
		t.Fatalf("时间参数解析错误: wait=%v timeout=%v", cfg.Wait, cfg.Timeout)
	}
	if cfg.totalRows() != 50000+8*2500 {
		t.Fatalf("总行数应为 %d，got %d", 50000+8*2500, cfg.totalRows())
	}
}

func TestParseBenchConfigStringValues(t *testing.T) {
	// 字符串形式的数字（如来自环境/命令行）也应支持。
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		keyBenchMode:           "compaction",
		keyCompactionBatches:   "12",
		keyCompactionBatchRows: "1000",
		keyBenchBaseRows:       "0",
	}}
	cfg := parseBenchConfig(ctx)
	if cfg.Mode != benchModeCompaction || cfg.Batches != 12 || cfg.BatchRows != 1000 || cfg.BaseRows != 0 {
		t.Fatalf("字符串配置解析错误: %+v", cfg)
	}
}

func TestParseBenchConfigClamps(t *testing.T) {
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		keyBenchMode:             "compaction",
		keyCompactionBatches:     float64(1e9),  // 超上限
		keyCompactionBatchRows:   float64(1e9),  // 超上限
		keyBenchBaseRows:         float64(-100), // 负数 → 0
		keyCompactionWaitSeconds: float64(1e9),
		keyBenchTimeoutSeconds:   float64(1),
	}}
	cfg := parseBenchConfig(ctx)
	if cfg.BaseRows != 0 {
		t.Fatalf("负的基础行数应钳为 0，got %d", cfg.BaseRows)
	}
	if cfg.Batches < 1 || cfg.Batches > maxCompactionBatches {
		t.Fatalf("批数应被钳到 [1,%d]，got %d", maxCompactionBatches, cfg.Batches)
	}
	if cfg.totalRows() > maxBenchRows {
		t.Fatalf("总行数应受上限保护，got %d > %d", cfg.totalRows(), maxBenchRows)
	}
	if cfg.Wait > maxCompactionWaitSeconds*time.Second {
		t.Fatalf("等待时间应被钳制，got %v", cfg.Wait)
	}
	if cfg.Timeout < 10*time.Second || cfg.Timeout > maxBenchTimeoutSeconds*time.Second {
		t.Fatalf("超时应被钳到 [10s, %ds]，got %v", maxBenchTimeoutSeconds, cfg.Timeout)
	}
}

func TestConfigStringAndInt64(t *testing.T) {
	conf := map[string]interface{}{
		"a": "  x  ",
		"b": float64(3),
		"c": "42",
		"d": "not-a-number",
		"e": nil,
	}
	if got := configString(conf, "a", "def"); got != "x" {
		t.Fatalf("configString 应裁剪空白，got %q", got)
	}
	if got := configString(conf, "b", "def"); got != "3" {
		t.Fatalf("configString 应把数字转字符串，got %q", got)
	}
	if got := configString(conf, "missing", "def"); got != "def" {
		t.Fatalf("缺失键应返回默认值，got %q", got)
	}
	if got := configInt64(conf, "b", 9); got != 3 {
		t.Fatalf("float64 应转 int64，got %d", got)
	}
	if got := configInt64(conf, "c", 9); got != 42 {
		t.Fatalf("字符串数字应转 int64，got %d", got)
	}
	if got := configInt64(conf, "d", 9); got != 9 {
		t.Fatalf("非法字符串应返回默认值，got %d", got)
	}
	if got := configInt64(conf, "e", 9); got != 9 {
		t.Fatalf("nil 值应返回默认值，got %d", got)
	}
}

// ---- 负载规划与校验口径（纯函数） ----

func TestPlanCompactionBatches(t *testing.T) {
	batches := planCompactionBatches(100000, 3, 5000)
	if len(batches) != 3 {
		t.Fatalf("应规划 3 批，got %d", len(batches))
	}
	want := []benchBatch{
		{From: 100001, To: 105000, Rows: 5000},
		{From: 105001, To: 110000, Rows: 5000},
		{From: 110001, To: 115000, Rows: 5000},
	}
	for i, b := range batches {
		if b != want[i] {
			t.Fatalf("第 %d 批应为 %+v，got %+v", i, want[i], b)
		}
	}
}

func TestPlanCompactionBatchesEdgeCases(t *testing.T) {
	if got := planCompactionBatches(100, 0, 10); got != nil {
		t.Fatalf("批数为 0 应返回 nil，got %v", got)
	}
	if got := planCompactionBatches(100, 3, 0); got != nil {
		t.Fatalf("每批行数为 0 应返回 nil，got %v", got)
	}
	// 基础行数为 0 时从 1 开始。
	b := planCompactionBatches(0, 1, 10)
	if len(b) != 1 || b[0].From != 1 || b[0].To != 10 {
		t.Fatalf("基础行数为 0 时应从 1 开始，got %v", b)
	}
	// 单批单行。
	b = planCompactionBatches(7, 2, 1)
	if len(b) != 2 || b[0].From != 8 || b[1].From != 9 || b[1].To != 9 {
		t.Fatalf("单行批次规划错误，got %v", b)
	}
}

func TestExpectedBenchSum(t *testing.T) {
	cases := map[int64]int64{
		0:       0,
		1:       1,
		999:     499500,
		1000:    499500,
		2000:    999000,
		200000:  499500 * 200,
		1000000: 499500 * 1000, // 静态模式历史校验值，必须保持一致
	}
	for n, want := range cases {
		if got := expectedBenchSum(n); got != want {
			t.Fatalf("expectedBenchSum(%d) 应为 %d，got %d", n, want, got)
		}
	}
	if expectedBenchSum(1000000) != int64(499500)*1000 {
		t.Fatalf("静态模式 100 万行的解析解必须与历史值一致")
	}
	// 非整千余数部分：1000 行（499500）+ 3 行（1+2+3）。
	if got, want := expectedBenchSum(1003), int64(499500)+6; got != want {
		t.Fatalf("余数部分计算错误: got %d want %d", got, want)
	}
}

// ---- Compaction 指标增量与复合指标（纯函数） ----

func TestCompactionCostDelta(t *testing.T) {
	before := map[string]float64{
		"base_compaction_cost_time_ms":       18,
		"cumulative_compaction_cost_time_ms": 100,
		"compaction_bytes_base":              1000,
		"compaction_bytes_cumulative":        2000,
		"compaction_deltas_base":             10,
		"compaction_deltas_cumulative":       20,
		"compaction_deltas_update":           5,
		"base_compaction_requests":           1,
		"cumulative_compaction_requests":     2,
		"update_compaction_requests":         0,
		"compaction_io_read_bytes":           100,
		"compaction_io_write_bytes":          200,
		"compaction_execute_time_ns":         1e6, // 1ms
	}
	after := map[string]float64{
		"base_compaction_cost_time_ms":       28,
		"cumulative_compaction_cost_time_ms": 160,
		"compaction_bytes_base":              1500,
		"compaction_bytes_cumulative":        3500,
		"compaction_deltas_base":             30,
		"compaction_deltas_cumulative":       50,
		"compaction_deltas_update":           15,
		"base_compaction_requests":           2,
		"cumulative_compaction_requests":     5,
		"update_compaction_requests":         1,
		"compaction_io_read_bytes":           400,
		"compaction_io_write_bytes":          500,
		"compaction_execute_time_ns":         3e6, // 再增 2ms
	}
	c, ok := compactionCostDelta(before, after)
	if !ok {
		t.Fatalf("快照齐全时应能计算增量")
	}
	if c.BaseCostTimeMs != 10 || c.CumulativeCostTimeMs != 60 {
		t.Fatalf("耗时增量错误: %+v", c)
	}
	if c.BytesBase != 500 || c.BytesCumulative != 1500 || c.totalBytes() != 2000 {
		t.Fatalf("字节增量错误: %+v", c)
	}
	if c.Deltas != 20+30+10 {
		t.Fatalf("delta 增量错误: %v", c.Deltas)
	}
	if c.Requests != 1+3+1 {
		t.Fatalf("请求数增量错误: %v", c.Requests)
	}
	if c.IOReadBytes != 300 || c.IOWriteBytes != 300 {
		t.Fatalf("IO 增量错误: %+v", c)
	}
	if c.cpuProxyMs() != 72 {
		t.Fatalf("cpu proxy 应为 72ms（耗时 70 + 执行 2），got %v", c.cpuProxyMs())
	}
	if got := c.bytesPerWrittenRow(4000); got != 0.5 {
		t.Fatalf("bytes/row 应为 0.5，got %v", got)
	}
	if got := c.bytesPerWrittenRow(0); got != 0 {
		t.Fatalf("行数为 0 时应返回 0（防除零），got %v", got)
	}
}

func TestCompactionCostDeltaUnavailable(t *testing.T) {
	if _, ok := compactionCostDelta(nil, map[string]float64{"a": 1}); ok {
		t.Fatalf("写入前快照缺失时不应报告可计算")
	}
	if _, ok := compactionCostDelta(map[string]float64{"a": 1}, nil); ok {
		t.Fatalf("写入后快照缺失时不应报告可计算")
	}
}

func TestCompactionCostDeltaNegativeClamp(t *testing.T) {
	// BE 重启会导致累计计数器归零，负差应钳零而非产生负开销。
	before := map[string]float64{"compaction_bytes_base": 1000}
	after := map[string]float64{"compaction_bytes_base": 10}
	c, ok := compactionCostDelta(before, after)
	if !ok || c.BytesBase != 0 {
		t.Fatalf("负差应钳零，got ok=%v cost=%+v", ok, c)
	}
}

func TestApplyCompactionMetrics(t *testing.T) {
	dst := map[string]adapter.MetricValue{}
	cost := compactionCost{BytesBase: 100, BytesCumulative: 300, BaseCostTimeMs: 5, CumulativeCostTimeMs: 15, ExecuteTimeMs: 2}
	applyCompactionMetrics(dst, cost, 1000)
	wantUnits := map[string]string{
		"compaction_base_cost_time_ms":       "ms",
		"compaction_cumulative_cost_time_ms": "ms",
		"compaction_execute_time_ms":         "ms",
		"compaction_bytes_base":              "bytes",
		"compaction_bytes_cumulative":        "bytes",
		"compaction_deltas":                  "count",
		"compaction_requests":                "count",
		"compaction_io_read_bytes":           "bytes",
		"compaction_io_write_bytes":          "bytes",
		"compaction_cpu_proxy_ms":            "ms",
		"compaction_bytes_per_write":         "bytes/row",
	}
	for name, unit := range wantUnits {
		mv, ok := dst[name]
		if !ok {
			t.Fatalf("缺少指标 %s", name)
		}
		if mv.Unit != unit {
			t.Fatalf("%s 单位应为 %s，got %s", name, unit, mv.Unit)
		}
	}
	if dst["compaction_cpu_proxy_ms"].Value != 22 {
		t.Fatalf("cpu proxy 应为 22，got %v", dst["compaction_cpu_proxy_ms"].Value)
	}
	if dst["compaction_bytes_per_write"].Value != 0.4 {
		t.Fatalf("bytes/row 应为 0.4，got %v", dst["compaction_bytes_per_write"].Value)
	}
}

func TestParseCompactionMetricsExecuteTime(t *testing.T) {
	// Compaction 累计执行耗时计数器（ns）应被解析，用于 CPU 时间代理。
	text := `starrocks_be_compaction_execute_time_ns_total 2500000
starrocks_be_compaction_control_execute_time_ns_total 500000
`
	m := parseCompactionMetrics(text)
	if m["compaction_execute_time_ns"] != 2500000 {
		t.Fatalf("compaction_execute_time_ns 应为 2500000，got %v", m["compaction_execute_time_ns"])
	}
	if m["compaction_control_execute_time_ns"] != 500000 {
		t.Fatalf("compaction_control_execute_time_ns 应为 500000，got %v", m["compaction_control_execute_time_ns"])
	}
	before := map[string]float64{
		"compaction_execute_time_ns":         1000000,
		"compaction_control_execute_time_ns": 0,
	}
	c, ok := compactionCostDelta(before, m)
	if !ok {
		t.Fatalf("应能计算增量")
	}
	// (2500000-1000000) + (500000-0) = 2000000 ns = 2ms
	if c.ExecuteTimeMs != 2 {
		t.Fatalf("执行耗时增量应为 2ms，got %v", c.ExecuteTimeMs)
	}
	if c.cpuProxyMs() != 2 {
		t.Fatalf("cpu proxy 应为 2ms，got %v", c.cpuProxyMs())
	}
}

func TestCompactionProgress(t *testing.T) {
	base := map[string]float64{"compaction_bytes_cumulative": 100}
	if compactionProgress(base, base) {
		t.Fatalf("快照无变化时不应认为有推进")
	}
	if !compactionProgress(base, map[string]float64{"compaction_bytes_cumulative": 200}) {
		t.Fatalf("字节增长应认为有推进")
	}
	if !compactionProgress(base, map[string]float64{"cumulative_compaction_cost_time_ms": 5}) {
		t.Fatalf("耗时增长应认为有推进")
	}
	if compactionProgress(nil, base) {
		t.Fatalf("快照缺失时不应认为有推进")
	}
}

// ---- 延迟统计（纯函数） ----

func TestLatencyHelpers(t *testing.T) {
	if got := meanFloat(nil); got != 0 {
		t.Fatalf("空切片均值应为 0，got %v", got)
	}
	values := []float64{5, 1, 3, 2, 4}
	if got := meanFloat(values); got != 3 {
		t.Fatalf("均值应为 3，got %v", got)
	}
	if got := maxFloat(values); got != 5 {
		t.Fatalf("最大值应为 5，got %v", got)
	}
	if got := percentileFloat(values, 0.95); got != 5 {
		t.Fatalf("P95 应为 5，got %v", got)
	}
	if got := percentileFloat(values, 0); got != 1 {
		t.Fatalf("P0 应为 1，got %v", got)
	}
	if got := percentileFloat(nil, 0.5); got != 0 {
		t.Fatalf("空切片分位应为 0，got %v", got)
	}
	// 不应修改入参顺序。
	if values[0] != 5 {
		t.Fatalf("percentileFloat 不应修改入参，got %v", values)
	}
}

// ---- 集成测试（无 StarRocks 时 skip） ----

// compactionTestContext 构造小规模 Compaction 模式配置，控制测试耗时。
func compactionTestContext() *adapter.Context {
	return &adapter.Context{Configuration: map[string]interface{}{
		keyBenchMode:             benchModeCompaction,
		keyBenchBaseRows:         float64(10000),
		keyCompactionBatches:     float64(10),
		keyCompactionBatchRows:   float64(1000),
		keyCompactionWaitSeconds: float64(1),
	}}
}

func TestBenchmarkCompactionMode(t *testing.T) {
	a := newTestAdapter(t)
	r, err := a.Benchmark(compactionTestContext())
	if err != nil {
		t.Fatalf("Benchmark 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("Compaction 模式 Benchmark 应成功: %s", r.Error)
	}
	if r.Data["bench_mode"] != benchModeCompaction {
		t.Fatalf("bench_mode 应为 compaction，got %v", r.Data["bench_mode"])
	}
	// 总行数 = 基础数据 + 批数 × 每批行数。
	wantRows := int64(10000 + 10*1000)
	if r.Data["total_rows"] != wantRows {
		t.Fatalf("总行数应为 %d，got %v", wantRows, r.Data["total_rows"])
	}
	if r.Data["checksum"] != expectedBenchSum(wantRows) {
		t.Fatalf("checksum 应为 %d，got %v", expectedBenchSum(wantRows), r.Data["checksum"])
	}
	if got := r.Metrics["rows_scanned"].Value; got != float64(wantRows) {
		t.Fatalf("rows_scanned 应为 %d，got %v", wantRows, got)
	}
	// 查询侧指标。
	for _, name := range []string{"query_latency_ms", "query_latency_p95_ms", "query_latency_max_ms"} {
		mv, ok := r.Metrics[name]
		if !ok {
			t.Fatalf("缺少查询指标 %s", name)
		}
		if mv.Value < 0 {
			t.Fatalf("%s 应为非负，got %v", name, mv.Value)
		}
	}
	// 写入侧指标。
	if w := r.Metrics["write_throughput_rows_per_sec"].Value; w <= 0 {
		t.Fatalf("写入吞吐应大于 0，got %v", w)
	}
	if b := r.Metrics["write_batches"].Value; b != 10 {
		t.Fatalf("写入批数应为 10，got %v", b)
	}
	// Compaction 指标：BE 可达时应输出增量与复合指标；不可达时降级但不失败。
	if r.Data["compaction_observed"] == true {
		for _, name := range []string{"compaction_cpu_proxy_ms", "compaction_bytes_per_write", "compaction_requests"} {
			if _, ok := r.Metrics[name]; !ok {
				t.Fatalf("compaction_observed=true 时应含指标 %s", name)
			}
		}
	} else {
		t.Logf("BE /metrics 不可达或未产生 compaction 指标，已降级（不影响 benchmark 结果）")
	}
	t.Logf("Compaction Benchmark: latency=%.2fms p95=%.2fms throughput=%.2f rows/s batches=%v observed=%v cpu_proxy=%.2fms bytes/write=%.2f",
		r.Metrics["query_latency_ms"].Value,
		r.Metrics["query_latency_p95_ms"].Value,
		r.Metrics["write_throughput_rows_per_sec"].Value,
		r.Data["batches"],
		r.Data["compaction_observed"],
		r.Metrics["compaction_cpu_proxy_ms"].Value,
		r.Metrics["compaction_bytes_per_write"].Value)
}

func TestValidateCorrectnessCompactionMode(t *testing.T) {
	a := newTestAdapter(t)
	ctx := compactionTestContext()
	// 先按 Compaction 模式写入多批数据，再校验 sum 口径（基础数据 + 全部批次）。
	if _, err := a.Benchmark(ctx); err != nil {
		t.Fatalf("Benchmark 出错: %v", err)
	}
	r, err := a.ValidateCorrectness(ctx)
	if err != nil {
		t.Fatalf("ValidateCorrectness 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("Compaction 模式正确性应通过: %s", r.Error)
	}
	if r.Data["passed"] != true {
		t.Fatalf("passed 应为 true，got %v", r.Data["passed"])
	}
	if r.Data["bench_mode"] != benchModeCompaction {
		t.Fatalf("bench_mode 应为 compaction，got %v", r.Data["bench_mode"])
	}
	if got, want := r.Data["rows"], int64(10000+10*1000); got != want {
		t.Fatalf("校验行数应为 %d，got %v", want, got)
	}
}

func TestBenchmarkEngineCompactionMode(t *testing.T) {
	// 端到端：Benchmark Engine 的「前置校验 → 多轮采集 → 后置校验」流程在
	// Compaction 模式下应完整跑通（前后校验使用同一套数据准备口径）。
	a := newTestAdapter(t)
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		keyBenchMode:             benchModeCompaction,
		keyBenchBaseRows:         float64(5000),
		keyCompactionBatches:     float64(5),
		keyCompactionBatchRows:   float64(1000),
		keyCompactionWaitSeconds: float64(0),
	}}
	engine := benchmark.NewEngineWithRounds(1)
	res, err := engine.RunBenchmark(a, ctx, benchmark.Workload{ID: "sr-compaction-wl"}, benchmark.RunSpec{
		ExperimentID: "exp-compaction",
		ProgramID:    "starrocks",
		AdapterID:    "starrocks-adapter",
	})
	if err != nil {
		t.Fatalf("RunBenchmark 出错: %v", err)
	}
	if res.Status != benchmark.StatusCompleted {
		t.Fatalf("应为 COMPLETED，got %s（正确性=%+v）", res.Status, res.Correctness)
	}
	if !res.Correctness.Passed {
		t.Fatalf("正确性应通过")
	}
	for _, name := range []string{"query_latency_ms", "write_throughput_rows_per_sec", "rows_scanned"} {
		if _, ok := res.Metrics[name]; !ok {
			t.Fatalf("BenchmarkResult 缺少指标 %s", name)
		}
	}
	if got := res.Metrics["rows_scanned"].Mean; got != float64(5000+5*1000) {
		t.Fatalf("rows_scanned 均值应为 %d，got %v", 5000+5*1000, got)
	}
}

func TestBenchmarkStaticModeUnaffectedByCompactionKeys(t *testing.T) {
	a := newTestAdapter(t)
	// 只配置 compaction 参数、不配置 bench_mode：仍应走静态模式（1,000,000 行）。
	ctx := &adapter.Context{Configuration: map[string]interface{}{
		keyCompactionBatches:   float64(3),
		keyCompactionBatchRows: float64(10),
	}}
	r, err := a.Benchmark(ctx)
	if err != nil {
		t.Fatalf("Benchmark 出错: %v", err)
	}
	if r.Status != adapter.StatusSuccess {
		t.Fatalf("静态模式 Benchmark 应成功: %s", r.Error)
	}
	if r.Data["bench_mode"] != benchModeStatic {
		t.Fatalf("应为静态模式，got %v", r.Data["bench_mode"])
	}
	if got := r.Metrics["rows_scanned"].Value; got != float64(staticBenchRows) {
		t.Fatalf("静态模式行数应为 %d，got %v", staticBenchRows, got)
	}
	if got := r.Data["checksum"]; got != expectedBenchSum(staticBenchRows) {
		t.Fatalf("静态模式 checksum 应为 %d，got %v", expectedBenchSum(staticBenchRows), got)
	}
}
