package starrocks

// 本文件实现「触发 Compaction 的领域 Benchmark」（D03 §12.2）。
//
// 问题：原有静态 Benchmark（单批 100 万行写入 + 静态聚合查询）只产生一个 tablet
// 版本，几乎不触发 Compaction。当用户把优化目标设为「降低 Compaction CPU 峰值」
// 时，benchmark 输出的 compaction 指标恒为空或恒定值，优化器无法判断配置改动是否
// 真的降低了 Compaction 开销——这是领域调优的盲区。
//
// 方案（bench_mode = "compaction"）：
//  1. 准备少量基准数据（bench_base_rows，默认 10 万行）；
//  2. 分批小写入（compaction_batches × compaction_batch_rows，默认 20 × 5000）：
//     每批 insert 产生一个新的 tablet version，多版本积累触发 BE 的
//     cumulative compaction（必要时 base compaction）；
//  3. 在 Compaction 进行中/刚写完时重复执行基准查询，测量「查询受 Compaction 干扰程度」；
//  4. 用 Compaction 累计指标的前后差值刻画「本次负载实际引发的 Compaction 开销」
//     （字节、耗时、任务数、IO 增量），并输出复合指标：
//     compaction_cpu_proxy_ms（Compaction CPU 时间代理）、
//     compaction_bytes_per_write（每写入一行引发的 Compaction 字节数）。
//
// 未配置 bench_mode 时仍走静态模式（starrocks.go:benchmarkStatic），行为完全不变。

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// Benchmark 模式常量（ctx.Configuration["bench_mode"] 的取值）。
const (
	// benchModeStatic 是默认模式：单批大写入 + 静态聚合查询（向后兼容路径）。
	benchModeStatic = "static"
	// benchModeCompaction 是多批小写入模式：制造 tablet 多版本以触发 BE Compaction。
	benchModeCompaction = "compaction"
)

// 配置键（全部从 ctx.Configuration 读取，未配置时使用默认值）。
const (
	keyBenchMode             = "bench_mode"
	keyCompactionBatches     = "compaction_batches"
	keyCompactionBatchRows   = "compaction_batch_rows"
	keyBenchBaseRows         = "bench_base_rows"
	keyCompactionWaitSeconds = "compaction_wait_seconds"
	keyBenchTimeoutSeconds   = "bench_timeout_seconds"
)

// 默认值。
const (
	defaultCompactionBatches           = 20
	defaultCompactionBatchRows         = 5000
	defaultBenchBaseRows         int64 = 100000
	defaultCompactionWaitSeconds       = 3
	defaultBenchTimeoutSeconds         = 600
)

// staticBenchRows 是静态模式的基准行数（保持历史行为，不可改）。
const staticBenchRows int64 = 1000000

// 护栏上限（防止误配置产生天量写入 / 无限等待）。
const (
	maxCompactionBatches           = 1000
	maxBenchRows             int64 = 50000000
	maxCompactionWaitSeconds       = 120
	maxBenchTimeoutSeconds         = 3600
)

// Compaction 压力采样的运行参数。
const (
	// compactionSampleInterval 是等待 Compaction 期间的采样轮询间隔。
	compactionSampleInterval = 200 * time.Millisecond
	// maxCompactionQuerySamples 是压力采样期间的查询次数上限（防呆护栏）。
	maxCompactionQuerySamples = 40
	// compactionIdleThreshold 是「连续多少次快照无进展」判定 Compaction 已空闲。
	compactionIdleThreshold = 3
)

// beHTTPClient 是访问 BE HTTP 接口的客户端（统一超时，避免请求挂死）。
var beHTTPClient = &http.Client{Timeout: 15 * time.Second}

// benchConfig 是 Benchmark 的模式与负载参数。
type benchConfig struct {
	// Mode 是 Benchmark 模式（benchModeStatic / benchModeCompaction）。
	Mode string
	// BaseRows 是 Compaction 模式的基础行数。
	BaseRows int64
	// Batches 是分批写入的批数。
	Batches int
	// BatchRows 是每批写入的行数。
	BatchRows int64
	// Wait 是写完数据后等待（并在期间采样）Compaction 的时间窗。
	Wait time.Duration
	// Timeout 是 Compaction 模式整体 DB 操作超时。
	Timeout time.Duration
}

// totalRows 返回 Compaction 模式写入的总行数（基础数据 + 全部批次）。
func (c benchConfig) totalRows() int64 { return c.BaseRows + int64(c.Batches)*c.BatchRows }

// parseBenchConfig 从 ctx.Configuration 解析 Benchmark 配置（缺失/非法值回落默认值）。
//
// 只有 bench_mode 明确等于 "compaction"（大小写不敏感）时才进入 Compaction 模式，
// 其余任何取值（含未配置、非法值）都保持静态模式，保证向后兼容。
func parseBenchConfig(ctx *adapter.Context) benchConfig {
	cfg := benchConfig{
		Mode:      benchModeStatic,
		BaseRows:  defaultBenchBaseRows,
		Batches:   defaultCompactionBatches,
		BatchRows: defaultCompactionBatchRows,
		Wait:      defaultCompactionWaitSeconds * time.Second,
		Timeout:   defaultBenchTimeoutSeconds * time.Second,
	}
	if ctx == nil || ctx.Configuration == nil {
		return cfg
	}
	conf := ctx.Configuration
	if strings.EqualFold(strings.TrimSpace(configString(conf, keyBenchMode, "")), benchModeCompaction) {
		cfg.Mode = benchModeCompaction
	}
	cfg.BaseRows = clampInt64(configInt64(conf, keyBenchBaseRows, cfg.BaseRows), 0, maxBenchRows)
	cfg.Batches = int(clampInt64(configInt64(conf, keyCompactionBatches, int64(cfg.Batches)), 1, maxCompactionBatches))
	cfg.BatchRows = clampInt64(configInt64(conf, keyCompactionBatchRows, cfg.BatchRows), 1, maxBenchRows)
	// 总行数护栏：超限时压缩批数（优先保留「多批次 = 多版本」这一模式语义）。
	if cfg.totalRows() > maxBenchRows {
		maxBatches := (maxBenchRows - cfg.BaseRows) / cfg.BatchRows
		if maxBatches < 1 {
			maxBatches = 1
		}
		cfg.Batches = int(maxBatches)
	}
	waitSec := clampInt64(configInt64(conf, keyCompactionWaitSeconds, int64(cfg.Wait/time.Second)), 0, maxCompactionWaitSeconds)
	cfg.Wait = time.Duration(waitSec) * time.Second
	timeoutSec := clampInt64(configInt64(conf, keyBenchTimeoutSeconds, int64(cfg.Timeout/time.Second)), 10, maxBenchTimeoutSeconds)
	cfg.Timeout = time.Duration(timeoutSec) * time.Second
	return cfg
}

// configString 从配置 map 读取字符串（number/bool 转为字符串表示），缺失时返回默认值。
func configString(conf map[string]interface{}, key, def string) string {
	if conf == nil {
		return def
	}
	raw, ok := conf[key]
	if !ok || raw == nil {
		return def
	}
	switch v := raw.(type) {
	case string:
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
		return def
	case float64, float32, int, int64, bool:
		return fmt.Sprint(v)
	default:
		return def
	}
}

// configInt64 从配置 map 读取整数（兼容 JSON 的 float64 / int / string）。
func configInt64(conf map[string]interface{}, key string, def int64) int64 {
	if conf == nil {
		return def
	}
	raw, ok := conf[key]
	if !ok || raw == nil {
		return def
	}
	switch v := raw.(type) {
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case int64:
		return v
	case float64:
		return int64(v)
	case float32:
		return int64(v)
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return def
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int64(f)
		}
		return def
	default:
		return def
	}
}

// clampInt64 把 v 限制在 [lo, hi] 区间内。
func clampInt64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ---- 负载规划（纯函数，可无 DB 单测） ----

// benchBatch 是 Compaction 负载中的一批写入（行 id 区间 [From, To]，含端点）。
type benchBatch struct {
	From int64
	To   int64
	Rows int64
}

// planCompactionBatches 把 batches × batchRows 行按顺序切分为批次，行 id 从
// baseRows+1 开始连续递增（与基础数据 1..baseRows 不重叠）。
func planCompactionBatches(baseRows int64, batches int, batchRows int64) []benchBatch {
	if batches <= 0 || batchRows <= 0 {
		return nil
	}
	out := make([]benchBatch, 0, batches)
	from := baseRows + 1
	for i := 0; i < batches; i++ {
		to := from + batchRows - 1
		out = append(out, benchBatch{From: from, To: to, Rows: batchRows})
		from = to + 1
	}
	return out
}

// expectedBenchSum 计算 1..n 行（val = id % 1000）的 sum(val) 解析解。
//
// 每 1000 行构成一个完整周期（id%1000 = 1..999,0，和 = 499500），
// 余数部分 rem < 1000，其 id%1000 即 id 本身，和 = rem*(rem+1)/2。
func expectedBenchSum(n int64) int64 {
	if n <= 0 {
		return 0
	}
	const groupSum int64 = 499500 // 0+1+...+999
	const groupSize int64 = 1000
	groups := n / groupSize
	rem := n % groupSize
	return groupSum*groups + rem*(rem+1)/2
}

// ---- 数据准备 ----

// compactionWriteStats 记录 Compaction 负载的写入规模、耗时与吞吐。
type compactionWriteStats struct {
	// BaseRows 是基础数据行数。
	BaseRows int64
	// Batches 是成功写入的批数。
	Batches int
	// BatchRows 是每批行数。
	BatchRows int64
	// TotalRows 是写入总行数（基础数据 + 批次）。
	TotalRows int64
	// Duration 是整个写入阶段耗时。
	Duration time.Duration
}

// rowsPerSecond 返回写入吞吐（rows/sec），耗时为 0 时返回 0。
func (s compactionWriteStats) rowsPerSecond() float64 {
	if s.Duration <= 0 {
		return 0
	}
	return float64(s.TotalRows) / s.Duration.Seconds()
}

// ensureBenchSchema 幂等地创建基准库与基准表（DDL 受 ctx 超时约束）。
func ensureBenchSchema(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, "create database if not exists rsi_bench"); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, "create table if not exists rsi_bench.t (id bigint, val int) distributed by hash(id) buckets 4")
	return err
}

// insertBatchSQL 生成一批写入 SQL（val = id % 1000）。
func insertBatchSQL(b benchBatch) string {
	return fmt.Sprintf(
		"insert into rsi_bench.t select generate_series, generate_series %% 1000 from table(generate_series(%d, %d))",
		b.From, b.To)
}

// prepareCompactionBenchData 重建基准表并按批写入，制造多个 tablet version（幂等）。
//
// 先 truncate（保证校验口径一致），写入基础数据（单批），再按批写入多批小数据；
// 多批次 = 多 tablet version = 触发 BE cumulative compaction 的输入。
func prepareCompactionBenchData(ctx context.Context, db *sql.DB, cfg benchConfig) (compactionWriteStats, error) {
	stats := compactionWriteStats{BaseRows: cfg.BaseRows, BatchRows: cfg.BatchRows}
	if err := ensureBenchSchema(ctx, db); err != nil {
		return stats, err
	}
	if _, err := db.ExecContext(ctx, "truncate table rsi_bench.t"); err != nil {
		return stats, fmt.Errorf("清空基准表失败: %w", err)
	}
	start := time.Now()
	if cfg.BaseRows > 0 {
		baseSQL := fmt.Sprintf(
			"insert into rsi_bench.t select generate_series, generate_series %% 1000 from table(generate_series(1, %d))",
			cfg.BaseRows)
		if _, err := db.ExecContext(ctx, baseSQL); err != nil {
			return stats, fmt.Errorf("写入基础数据失败: %w", err)
		}
		stats.TotalRows += cfg.BaseRows
	}
	for i, b := range planCompactionBatches(cfg.BaseRows, cfg.Batches, cfg.BatchRows) {
		if _, err := db.ExecContext(ctx, insertBatchSQL(b)); err != nil {
			return stats, fmt.Errorf("第 %d/%d 批写入失败: %w", i+1, cfg.Batches, err)
		}
		stats.Batches++
		stats.TotalRows += b.Rows
	}
	stats.Duration = time.Since(start)
	return stats, nil
}

// ---- Compaction 指标增量 ----

// snapshotCompactionMetrics 采集一次 BE compaction 指标快照（复用 parseCompactionMetrics）。
//
// 采集失败（BE HTTP 不可用 / 无 compaction 指标）返回 nil，由调用方降级处理：
// compaction 指标是 Benchmark 的增强项，不是硬性依赖。
func snapshotCompactionMetrics(actx *adapter.Context, httpCtx context.Context) map[string]float64 {
	raw, err := httpGetContext(httpCtx, beBaseURL(actx)+"/metrics")
	if err != nil {
		return nil
	}
	m := parseCompactionMetrics(raw)
	if len(m) == 0 {
		return nil
	}
	return m
}

// compactionCost 是「本次负载实际引发的 Compaction 开销」增量（前后快照差值）。
type compactionCost struct {
	// BaseCostTimeMs 是 base compaction 任务耗时增量（ms）。
	BaseCostTimeMs float64
	// CumulativeCostTimeMs 是 cumulative compaction 任务耗时增量（ms）。
	CumulativeCostTimeMs float64
	// ExecuteTimeMs 是 compaction 累计执行耗时（ns 计数器）增量换算得到的毫秒数。
	ExecuteTimeMs float64
	// BytesBase 是 base compaction 处理的字节增量。
	BytesBase float64
	// BytesCumulative 是 cumulative compaction 处理的字节增量。
	BytesCumulative float64
	// Deltas 是 compaction 处理的 delta 行数增量（base + cumulative + update）。
	Deltas float64
	// Requests 是 compaction 引擎请求数增量。
	Requests float64
	// IOReadBytes 是 compaction 类型 IO 读字节增量。
	IOReadBytes float64
	// IOWriteBytes 是 compaction 类型 IO 写字节增量。
	IOWriteBytes float64
}

// totalBytes 返回 Compaction 处理的总字节增量（base + cumulative）。
func (c compactionCost) totalBytes() float64 { return c.BytesBase + c.BytesCumulative }

// cpuProxyMs 是 Compaction 消耗 CPU 时间的代理指标。
//
// 由两部分组成：任务耗时计数器的增量（cost_time_ms，若 BE 以「最后一次任务耗时」
// 形式暴露则通常为 0）与执行耗时计数器增量（execute_time_ns_total，换算为 ms）。
// 该值越大，说明本次负载引发的 Compaction CPU 开销越大。
func (c compactionCost) cpuProxyMs() float64 {
	return c.BaseCostTimeMs + c.CumulativeCostTimeMs + c.ExecuteTimeMs
}

// bytesPerWrittenRow 反映「Compaction 开销 vs 有效写入」：每写入一行引发的 Compaction 字节数。
func (c compactionCost) bytesPerWrittenRow(rows int64) float64 {
	if rows <= 0 {
		return 0
	}
	return c.totalBytes() / float64(rows)
}

// deltaOf 计算单个指标的前后差值（累计计数器单调递增，负差钳零）。
func deltaOf(before, after map[string]float64, key string) float64 {
	d := after[key] - before[key]
	if d < 0 {
		return 0
	}
	return d
}

// compactionCostDelta 用前后快照计算 Compaction 开销增量。
//
// 任一快照缺失（BE 指标不可用）时返回 ok=false，调用方降级为仅报告查询/写入指标。
func compactionCostDelta(before, after map[string]float64) (compactionCost, bool) {
	if len(before) == 0 || len(after) == 0 {
		return compactionCost{}, false
	}
	return compactionCost{
		BaseCostTimeMs:       deltaOf(before, after, "base_compaction_cost_time_ms"),
		CumulativeCostTimeMs: deltaOf(before, after, "cumulative_compaction_cost_time_ms"),
		// 执行耗时计数器以 ns 计，两个计数器（任务池 / 调度池）的增量合并换算为 ms。
		ExecuteTimeMs: (deltaOf(before, after, "compaction_execute_time_ns") +
			deltaOf(before, after, "compaction_control_execute_time_ns")) / 1e6,
		BytesBase:       deltaOf(before, after, "compaction_bytes_base"),
		BytesCumulative: deltaOf(before, after, "compaction_bytes_cumulative"),
		Deltas: deltaOf(before, after, "compaction_deltas_base") +
			deltaOf(before, after, "compaction_deltas_cumulative") +
			deltaOf(before, after, "compaction_deltas_update"),
		Requests: deltaOf(before, after, "base_compaction_requests") +
			deltaOf(before, after, "cumulative_compaction_requests") +
			deltaOf(before, after, "update_compaction_requests"),
		IOReadBytes:  deltaOf(before, after, "compaction_io_read_bytes"),
		IOWriteBytes: deltaOf(before, after, "compaction_io_write_bytes"),
	}, true
}

// applyCompactionMetrics 把 Compaction 开销增量写入指标集合（含复合指标）。
//
// rows 是本次负载写入的总行数，用于计算「每写入一行引发的 Compaction 字节数」。
func applyCompactionMetrics(dst map[string]adapter.MetricValue, c compactionCost, rows int64) {
	dst["compaction_base_cost_time_ms"] = adapter.MetricValue{Value: c.BaseCostTimeMs, Unit: "ms"}
	dst["compaction_cumulative_cost_time_ms"] = adapter.MetricValue{Value: c.CumulativeCostTimeMs, Unit: "ms"}
	dst["compaction_execute_time_ms"] = adapter.MetricValue{Value: c.ExecuteTimeMs, Unit: "ms"}
	dst["compaction_bytes_base"] = adapter.MetricValue{Value: c.BytesBase, Unit: "bytes"}
	dst["compaction_bytes_cumulative"] = adapter.MetricValue{Value: c.BytesCumulative, Unit: "bytes"}
	dst["compaction_deltas"] = adapter.MetricValue{Value: c.Deltas, Unit: "count"}
	dst["compaction_requests"] = adapter.MetricValue{Value: c.Requests, Unit: "count"}
	dst["compaction_io_read_bytes"] = adapter.MetricValue{Value: c.IOReadBytes, Unit: "bytes"}
	dst["compaction_io_write_bytes"] = adapter.MetricValue{Value: c.IOWriteBytes, Unit: "bytes"}
	// 复合指标：优化目标可以是「降低 compaction_cpu_proxy_ms」或「降低 compaction_bytes_per_write」。
	dst["compaction_cpu_proxy_ms"] = adapter.MetricValue{Value: c.cpuProxyMs(), Unit: "ms"}
	dst["compaction_bytes_per_write"] = adapter.MetricValue{
		Value: c.bytesPerWrittenRow(rows),
		Unit:  "bytes/row",
	}
}

// compactionProgress 判断两次快照之间 Compaction 是否有推进（用于判定是否仍在 compacting）。
func compactionProgress(before, after map[string]float64) bool {
	c, ok := compactionCostDelta(before, after)
	if !ok {
		return false
	}
	return c.totalBytes() > 0 || c.cpuProxyMs() > 0 || c.Deltas > 0 || c.Requests > 0 || c.IOWriteBytes > 0
}

// ---- Compaction 压力下的查询采样 ----

// compactionPressureSample 是「Compaction 压力下查询」的采样结果。
type compactionPressureSample struct {
	// Latencies 是每次查询的延迟（ms，保留小数）。
	Latencies []float64
	// LastSum 是最后一次查询得到的 sum(val)。
	LastSum int64
	// LastCount 是最后一次查询得到的行数。
	LastCount int64
	// Final 是采样结束时最新的 compaction 指标快照。
	Final map[string]float64
}

// runQueriesUnderCompactionPressure 在等待 Compaction 的时间窗内重复执行基准查询。
//
// 目的（D03 §12.2）：测量「查询受 Compaction 干扰程度」。同时轮询 compaction 指标，
// 直到累计指标连续 compactionIdleThreshold 次无进展（Compaction 已空闲）或等待窗到期，
// 从而把「写入后异步发生的 Compaction」纳入本次采集范围。
func runQueriesUnderCompactionPressure(
	ctx context.Context,
	db *sql.DB,
	actx *adapter.Context,
	cfg benchConfig,
	initial map[string]float64,
) (compactionPressureSample, error) {
	sample := compactionPressureSample{Final: initial}
	deadline := time.Now().Add(cfg.Wait)
	idle := 0
	for i := 0; i < maxCompactionQuerySamples; i++ {
		// 1) 在 Compaction 压力下执行基准查询。
		start := time.Now()
		var sum, cnt int64
		if err := db.QueryRowContext(ctx, "select sum(val), count(*) from rsi_bench.t").Scan(&sum, &cnt); err != nil {
			return sample, err
		}
		sample.Latencies = append(sample.Latencies, float64(time.Since(start).Microseconds())/1000.0)
		sample.LastSum = sum
		sample.LastCount = cnt

		// 2) 等待窗尚未到期时轮询快照，判断 Compaction 是否仍在推进。
		if !time.Now().Before(deadline) {
			break
		}
		if cur := snapshotCompactionMetrics(actx, ctx); cur != nil {
			if compactionProgress(sample.Final, cur) {
				idle = 0
			} else {
				idle++
			}
			sample.Final = cur
			if idle >= compactionIdleThreshold {
				break // 连续多次无进展：Compaction 已空闲，无需继续等待。
			}
		}

		// 3) 间隔控制（可被 ctx 取消打断）。
		select {
		case <-ctx.Done():
			return sample, ctx.Err()
		case <-time.After(compactionSampleInterval):
		}
	}
	return sample, nil
}

// ---- 延迟统计辅助（纯函数，可无 DB 单测） ----

// meanFloat 返回均值（空切片返回 0）。
func meanFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

// percentileFloat 返回 p 分位（p ∈ [0,1]，nearest-rank 法；空切片返回 0）。
func percentileFloat(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	// nearest-rank：rank = ceil(p * n)，下标 = rank-1。
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// maxFloat 返回最大值（空切片返回 0）。
func maxFloat(values []float64) float64 { return percentileFloat(values, 1) }

// ---- Compaction 模式 Benchmark 主体 ----

// benchmarkCompaction 执行「触发 Compaction」的领域 Benchmark。
//
// 流程：写入前快照 → 多批写入 → 写入后快照 → 压力下查询采样（含 Compaction 轮询）
// → 汇总查询/写入/Compaction 指标。
func (a *Adapter) benchmarkCompaction(actx *adapter.Context, cfg benchConfig) (*adapter.Result, error) {
	db, err := a.connect()
	if err != nil {
		return adapter.NewFailedResult("连接失败: " + err.Error()), nil
	}
	benchCtx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()

	// 1) 写入前 compaction 指标快照（用于计算本次负载引发的 Compaction 增量）。
	before := snapshotCompactionMetrics(actx, benchCtx)

	// 2) 多批写入：制造 tablet 多版本，触发 BE Compaction。
	stats, err := prepareCompactionBenchData(benchCtx, db, cfg)
	if err != nil {
		return adapter.NewFailedResult("准备 Compaction 负载数据失败: " + err.Error()), nil
	}

	// 3) 写入后立即快照，并在 Compaction 压力下采样查询延迟。
	afterWrite := snapshotCompactionMetrics(actx, benchCtx)
	sample, err := runQueriesUnderCompactionPressure(benchCtx, db, actx, cfg, afterWrite)
	if err != nil {
		return adapter.NewFailedResult("基准查询失败: " + err.Error()), nil
	}

	// 4) 指标汇总：查询侧（受干扰程度）+ 写入侧（吞吐）。
	metrics := map[string]adapter.MetricValue{
		"query_latency_ms":              {Value: meanFloat(sample.Latencies), Unit: "ms"},
		"query_latency_p95_ms":          {Value: percentileFloat(sample.Latencies, 0.95), Unit: "ms"},
		"query_latency_max_ms":          {Value: maxFloat(sample.Latencies), Unit: "ms"},
		"query_samples":                 {Value: float64(len(sample.Latencies)), Unit: "count"},
		"rows_scanned":                  {Value: float64(stats.TotalRows), Unit: "rows"},
		"write_rows":                    {Value: float64(stats.TotalRows), Unit: "rows"},
		"write_batches":                 {Value: float64(stats.Batches), Unit: "count"},
		"write_duration_ms":             {Value: float64(stats.Duration.Milliseconds()), Unit: "ms"},
		"write_throughput_rows_per_sec": {Value: stats.rowsPerSecond(), Unit: "rows/sec"},
	}

	// 5) Compaction 开销（前后累计指标差值）。
	cost, observed := compactionCostDelta(before, sample.Final)
	if observed {
		applyCompactionMetrics(metrics, cost, stats.TotalRows)
	}
	// 兜底：合并 BE 瞬时 compaction 指标（best-effort，与静态模式一致）。
	mergeCompactionMetrics(actx, metrics)

	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: metrics,
		Data: map[string]interface{}{
			"bench_mode":          benchModeCompaction,
			"base_rows":           stats.BaseRows,
			"batches":             stats.Batches,
			"batch_rows":          stats.BatchRows,
			"total_rows":          stats.TotalRows,
			"checksum":            sample.LastSum,
			"expected_checksum":   expectedBenchSum(stats.TotalRows),
			"rows_observed":       sample.LastCount,
			"compaction_observed": observed,
			"compaction_wait_ms":  cfg.Wait.Milliseconds(),
		},
	}, nil
}

// httpGetContext 是带取消/超时的 HTTP GET（复用 beHTTPClient）。
func httpGetContext(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := beHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return b.String(), nil
}
