package e2e

import (
	"os"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/starrocks"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 编译期断言 StarRocks Adapter 实现了 adapter.Adapter 接口（P6 验收：不修改 RSI Core 即可接入）。
var _ adapter.Adapter = (*starrocks.Adapter)(nil)

func starrocksDSN() string {
	if dsn := os.Getenv("STARROCKS_DSN"); dsn != "" {
		return dsn
	}
	return "root@tcp(127.0.0.1:9030)/"
}

// TestP6StarRocksEndToEnd 验证 StarRocks 进入统一优化流程（plan.md §11.3）。
func TestP6StarRocksEndToEnd(t *testing.T) {
	a := starrocks.New(starrocksDSN())
	ctx := &adapter.Context{}

	// 1. 组件发现（版本/FE/BE）。
	dr, err := a.Discover(ctx)
	if err != nil || dr.Status != adapter.StatusSuccess {
		t.Skipf("StarRocks 不可用: %v %s", err, dr.Error)
	}
	if dr.Data["version"] == "" {
		t.Fatalf("应识别版本")
	}

	// 2. 参数发现（应含 integer/boolean 类型参数供搜索）。
	pr, _ := a.DiscoverParameters(ctx)
	if pr.Status != adapter.StatusSuccess || len(pr.Parameters) == 0 {
		t.Fatalf("应发现参数")
	}
	var tunable []adapter.ParameterSchema
	for _, p := range pr.Parameters {
		if p.Type == "integer" || p.Type == "boolean" {
			tunable = append(tunable, p)
		}
	}
	if len(tunable) == 0 {
		t.Fatalf("应发现 integer/boolean 可调参数")
	}

	// 3. 构建小搜索空间（取前 3 个整数参数，模拟参数筛选 D07 §4.1）。
	schemas := tunable
	if len(schemas) > 3 {
		schemas = schemas[:3]
	}
	space, err := optimizer.BuildSpace(schemas)
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}

	// 4. 生成候选并执行 Benchmark + 正确性验证（领域闭环）。
	s := optimizer.NewRandomSearch(42)
	configs := optimizer.Dedup(s.Propose(space, 4))

	be := benchmark.NewEngineWithRounds(2)
	spec := benchmark.RunSpec{ExperimentID: "exp-sr", ProgramID: "starrocks", AdapterID: "starrocks-adapter"}

	baseline, err := be.RunBenchmark(a, ctx, benchmark.Workload{ID: "sr-wl"}, spec)
	if err != nil {
		t.Fatalf("基线 Benchmark 失败: %v", err)
	}
	if !baseline.Correctness.Passed {
		t.Fatalf("基线正确性应通过")
	}

	goal := &optimizer.Goal{
		ID:             "goal-sr",
		Minimize:       []string{"query_latency_ms"},
		MaxExperiments: len(configs),
	}
	baseMap := extractMeansFromBench(baseline)
	runCount := 0
	for _, cfg := range configs {
		if _, err := a.ApplyConfiguration(ctx, cfg); err != nil {
			continue
		}
		res, err := be.RunBenchmark(a, ctx, benchmark.Workload{ID: "sr-wl"}, spec)
		if err != nil {
			continue
		}
		ev := optimizer.Evaluate(res, baseMap, goal)
		_ = ev
		runCount++
	}

	if runCount == 0 {
		t.Errorf("应至少成功执行 1 个候选 Benchmark")
	}
	t.Logf("StarRocks 版本=%v FE=%v BE=%v，可调参数=%d，候选执行=%d，基线延迟=%.2fms",
		dr.Data["version"], dr.Data["fe_count"], dr.Data["be_count"], len(tunable), runCount,
		baseline.Metrics["query_latency_ms"].Mean)
}

// extractMeansFromBench 提取 BenchmarkResult 各指标均值。
func extractMeansFromBench(res *benchmark.BenchmarkResult) map[string]float64 {
	out := make(map[string]float64, len(res.Metrics))
	for name, stats := range res.Metrics {
		out[name] = stats.Mean
	}
	return out
}
