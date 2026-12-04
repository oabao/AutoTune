package benchmark

import (
	"context"
	"math"
	"testing"
)

// matrixRunner 构造一个确定性 CaseRunner：每个用例直接返回预置的「多窗口采样统计量」，
// 不碰 docker / 压测客户端（复用 load_matrix_test.go 的 fakeCaseRunner 回调）。
func matrixRunner(windows map[string]map[string][]float64, fail map[string]bool) fakeCaseRunner {
	return fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		res := NewCaseResult(c)
		if fail[c.Name] {
			res.Correctness = CorrectnessResult{Passed: false, Reason: "预置失败"}
			return res, nil
		}
		series := windows[c.Name]
		stats := make(map[string]MetricStats, len(series))
		for name, values := range series {
			computed := computeStats(values)
			res.Metrics[name] = computed.Mean
			stats[name] = *computed
		}
		res.MetricStats = stats
		return res, nil
	}}
}

// buildMatrixResult 用确定性 runner 跑一次 RunMatrix。
func buildMatrixResult(t *testing.T, runner fakeCaseRunner, matrix LoadMatrix,
	lowerIsBetter map[string]bool) *MatrixResult {
	t.Helper()
	out, err := RunMatrix(context.Background(), matrix, runner, lowerIsBetter)
	if err != nil {
		t.Fatalf("RunMatrix 失败: %v", err)
	}
	return out
}

// assertNear 断言浮点近似（带名字与容差，失败信息能直接定位是哪个量算错了）。
func assertNear(t *testing.T, name string, got, want, tolerance float64) {
	t.Helper()
	if math.Abs(got-want) > tolerance {
		t.Errorf("%s = %.6f，期望 %.6f（容差 %.6f）", name, got, want, tolerance)
	}
}

// TestRunMatrixPreservesCaseMetricStats 守住「RunMatrix 不吞掉用例内部的分布」。
//
// CaseResult.MetricStats 是矩阵路径做统计判定的**唯一**数据来源：
// 一旦 RunMatrix 在拷贝结果时把它丢掉，矩阵路径就会永久退化成「样本不足」，
// 而报告表面完全正常（有指标值、有分类）—— 静默降级最难查的形态。
func TestRunMatrixPreservesCaseMetricStats(t *testing.T) {
	runner := matrixRunner(map[string]map[string][]float64{
		"c2": {"throughput": {98, 100, 102}},
		"c4": {"throughput": {196, 200, 204}},
	}, nil)
	matrix := buildMatrixResult(t, runner, LoadMatrix{
		Strategy:   StrategyExplicit,
		Cases:      []LoadCase{{Name: "c2", Weight: 0.5}, {Name: "c4", Weight: 0.5}},
		Evaluation: EvalWeightedMean,
	}, map[string]bool{})

	for i := range matrix.Cases {
		if len(matrix.Cases[i].MetricStats) == 0 {
			t.Fatalf("用例 %q 的 MetricStats 丢失（矩阵路径将无法做统计判定）", matrix.Cases[i].Case.Name)
		}
		st := matrix.Cases[i].MetricStats["throughput"]
		if len(st.Values) != 3 {
			t.Errorf("用例 %q 的 MetricStats.Values 应保留 3 个窗口值，实际 %d",
				matrix.Cases[i].Case.Name, len(st.Values))
		}
		if st.StdDev <= 0 {
			t.Errorf("用例 %q 的 MetricStats.StdDev 应为正，实际 %v", matrix.Cases[i].Case.Name, st.StdDev)
		}
	}
}

// TestApplyMatrixAggregateKeepsWithinCaseVariance 是客户要求「根本修」的核心断言。
//
// 老实现把聚合值塞成 Values=[聚合值]、StdDev=0 —— 方差被抹平，统计检验无从下手。
// 新实现必须传播用例内部的方差：加权平均的 Var = Σwᵢ²·(sᵢ²/nᵢ)/(Σwᵢ)²。
func TestApplyMatrixAggregateKeepsWithinCaseVariance(t *testing.T) {
	runner := matrixRunner(map[string]map[string][]float64{
		"c2": {"throughput": {98, 100, 102}},  // 均值 100，样本 sd=2
		"c4": {"throughput": {196, 200, 204}}, // 均值 200，样本 sd=4
	}, nil)
	matrix := buildMatrixResult(t, runner, LoadMatrix{
		Strategy:   StrategyExplicit,
		Cases:      []LoadCase{{Name: "c2", Weight: 0.5}, {Name: "c4", Weight: 0.5}},
		Evaluation: EvalWeightedMean,
	}, map[string]bool{})

	res := &BenchmarkResult{}
	applyMatrixAggregate(res, matrix)

	st, ok := res.Metrics["throughput"]
	if !ok {
		t.Fatal("聚合后必须产出 throughput 指标")
	}
	assertNear(t, "Mean（聚合值不变）", st.Mean, 150, 1e-9)

	// 手算：var = 0.25*(4/3) + 0.25*(16/3) = 1.6667 ⇒ se = sqrt(1.6667) = 1.2910；
	// 等效样本数 3 ⇒ sd = 1.2910*sqrt(3) = 2.2361。
	assertNear(t, "StdDev（传播后的等效 sd）", st.StdDev, 2.2361, 1e-3)
	if st.Samples != 3 {
		t.Errorf("Samples 应为用例内窗口数 3，实际 %d", st.Samples)
	}
	if st.StdDev == 0 {
		t.Fatal("方差被抹平了：矩阵路径的 StdDev 必须 > 0，否则 optimizer 无法做统计判定")
	}
	// 不许伪造原始样本：聚合值不可还原成窗口序列，Values 必须留空。
	if len(st.Values) != 0 {
		t.Errorf("方差不该靠伪造 Values 表达（聚合值无法还原成原始样本），实际 Values=%v", st.Values)
	}
}

// TestApplyMatrixAggregateHonorsWeights 守住「传播权重与聚合权重同源」。
//
// 权重算错会让传播出的方差对应的不是同一个聚合值，而这种错误在报告里完全看不出来。
func TestApplyMatrixAggregateHonorsWeights(t *testing.T) {
	runner := matrixRunner(map[string]map[string][]float64{
		"c2": {"throughput": {98, 100, 102}},  // 均值 100，sd=2
		"c4": {"throughput": {294, 300, 306}}, // 均值 300，sd=6
	}, nil)
	matrix := buildMatrixResult(t, runner, LoadMatrix{
		Strategy:   StrategyExplicit,
		Cases:      []LoadCase{{Name: "c2", Weight: 0.9}, {Name: "c4", Weight: 0.1}},
		Evaluation: EvalWeightedMean,
	}, map[string]bool{})

	res := &BenchmarkResult{}
	applyMatrixAggregate(res, matrix)
	st := res.Metrics["throughput"]

	assertNear(t, "Mean（0.9*100+0.1*300）", st.Mean, 120, 1e-9)
	// var = 0.81*(4/3) + 0.01*(36/3) = 1.08 + 0.12 = 1.20 ⇒ se = 1.0954 ⇒ sd = 1.8974
	assertNear(t, "StdDev", st.StdDev, 1.8974, 1e-3)
	if st.Samples != 3 {
		t.Errorf("Samples 应为 3，实际 %d", st.Samples)
	}
}

// TestApplyMatrixAggregateEqualWeightFallback 守住「权重全 0 时退化为等权」（与 RunMatrix 同一口径）。
func TestApplyMatrixAggregateEqualWeightFallback(t *testing.T) {
	runner := matrixRunner(map[string]map[string][]float64{
		"c2": {"throughput": {98, 100, 102}},  // 均值 100，sd=2
		"c4": {"throughput": {294, 300, 306}}, // 均值 300，sd=6
	}, nil)
	matrix := buildMatrixResult(t, runner, LoadMatrix{
		Strategy:   StrategyExplicit,
		Cases:      []LoadCase{{Name: "c2"}, {Name: "c4"}}, // Weight 全 0
		Evaluation: EvalWeightedMean,
	}, map[string]bool{})

	res := &BenchmarkResult{}
	applyMatrixAggregate(res, matrix)
	st := res.Metrics["throughput"]

	assertNear(t, "Mean（等权平均）", st.Mean, 200, 1e-9)
	// var = 1*(4/3) + 1*(36/3) = 13.333，Σw=2 ⇒ se = 3.6515/2 = 1.8257 ⇒ sd = 3.1623
	assertNear(t, "StdDev", st.StdDev, 3.1623, 1e-3)
}

// TestApplyMatrixAggregateWorstCaseUsesSourceCase 守住 worst_case 的分布来源。
//
// worst_case 的聚合值**就是某一个用例的值**，所以它的分布必须直接取自那个用例，
// 而不是跨用例传播（跨用例的差异是负载差异，不是噪声）。
func TestApplyMatrixAggregateWorstCaseUsesSourceCase(t *testing.T) {
	runner := matrixRunner(map[string]map[string][]float64{
		"c2": {"latency": {98, 100, 102}},  // 均值 100，sd=2
		"c4": {"latency": {196, 200, 204}}, // 均值 200，sd=4
	}, nil)
	// lowerIsBetter=true ⇒ worst_case 取最大值（200，来自 c4）。
	matrix := buildMatrixResult(t, runner, LoadMatrix{
		Strategy:   StrategyExplicit,
		Cases:      []LoadCase{{Name: "c2", Weight: 0.5}, {Name: "c4", Weight: 0.5}},
		Evaluation: EvalWorstCase,
	}, map[string]bool{"latency": true})

	if got := matrix.Aggregate["latency"]; got != 200 {
		t.Fatalf("前置条件：worst_case 应取最差（200），实际 %v", got)
	}
	res := &BenchmarkResult{}
	applyMatrixAggregate(res, matrix)
	st := res.Metrics["latency"]

	assertNear(t, "Mean", st.Mean, 200, 1e-9)
	// 来源用例 c4 的样本 sd=4，窗口数 3 ⇒ 直接沿用，不做任何传播。
	assertNear(t, "StdDev（来源用例的样本 sd）", st.StdDev, 4, 1e-9)
	if st.Samples != 3 {
		t.Errorf("Samples 应为来源用例的窗口数 3，实际 %d", st.Samples)
	}
	if len(st.Values) != 0 {
		t.Errorf("worst_case 也不该伪造 Values，实际 %v", st.Values)
	}
}

// TestApplyMatrixAggregateWithoutStatsIsHonest：用例没给分布时**如实**标注样本不足。
//
// 不许「假装有分布」（例如把聚合值复制 3 份凑出一个 sd=0 的假样本），
// 那会让 optimizer 在零方差下得出荒谬的显著结论。
func TestApplyMatrixAggregateWithoutStatsIsHonest(t *testing.T) {
	runner := matrixRunner(map[string]map[string][]float64{
		// 单值：模拟 CaseRunner 没填 MetricStats 的退化实现。
		"c2": {"throughput": {100}},
		"c4": {"throughput": {200}},
	}, nil)
	matrix := buildMatrixResult(t, runner, LoadMatrix{
		Strategy:   StrategyExplicit,
		Cases:      []LoadCase{{Name: "c2", Weight: 0.5}, {Name: "c4", Weight: 0.5}},
		Evaluation: EvalWeightedMean,
	}, map[string]bool{})

	res := &BenchmarkResult{}
	applyMatrixAggregate(res, matrix)
	st := res.Metrics["throughput"]

	assertNear(t, "Mean", st.Mean, 150, 1e-9)
	if st.Samples != 0 {
		t.Errorf("没有窗口分布时 Samples 必须为 0（让 optimizer 判样本不足），实际 %d", st.Samples)
	}
	if st.StdDev != 0 {
		t.Errorf("没有窗口分布时不得编造方差，实际 StdDev=%v", st.StdDev)
	}
}

// TestApplyMatrixAggregateIgnoresFailedCases：失败用例不参与聚合，也不得参与方差传播。
func TestApplyMatrixAggregateIgnoresFailedCases(t *testing.T) {
	runner := matrixRunner(map[string]map[string][]float64{
		"c2": {"throughput": {98, 100, 102}},
		"c4": {"throughput": {9990, 10000, 10010}},
	}, map[string]bool{"c4": true})
	matrix := buildMatrixResult(t, runner, LoadMatrix{
		Strategy:   StrategyExplicit,
		Cases:      []LoadCase{{Name: "c2", Weight: 0.5}, {Name: "c4", Weight: 0.5}},
		Evaluation: EvalWeightedMean,
	}, map[string]bool{})

	if matrix.Failed != 1 {
		t.Fatalf("前置条件：应有 1 个失败用例，实际 %d", matrix.Failed)
	}
	res := &BenchmarkResult{}
	applyMatrixAggregate(res, matrix)
	st := res.Metrics["throughput"]

	assertNear(t, "Mean（只有成功用例参与聚合）", st.Mean, 100, 1e-9)
	// 只剩一个成功用例 ⇒ 传播退化为该用例自身的标准误：等效 sd = 2（n=3 时 se=2/sqrt(3)）。
	assertNear(t, "StdDev", st.StdDev, 2, 1e-9)
	if st.Samples != 3 {
		t.Errorf("Samples 应为 3，实际 %d", st.Samples)
	}
}
