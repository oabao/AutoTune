package optimizer

import (
	"math"
	"strings"
	"testing"

	"rsi-platform/internal/benchmark"
)

// makeResult 构造一个「3 轮采样、波动 ±2%」的候选结果。
//
// 必须带 Values：评价已经从「固定 30% 阈值」变成**统计显著判定**，
// 只有均值的 MetricStats 等价于「n=1、方差未知」，会被判 PROMISING。
// ±2% 的抖动刻意取小，让「20% 的差异」在 3 轮采样下能被统计判定出来。
func makeResult(correct bool, metrics map[string]float64) *benchmark.BenchmarkResult {
	m := make(map[string]*benchmark.MetricStats)
	for k, v := range metrics {
		m[k] = statsOf(v*0.98, v, v*1.02)
	}
	return &benchmark.BenchmarkResult{
		Correctness: benchmark.CorrectnessResult{Passed: correct},
		Metrics:     m,
		Rounds:      3,
	}
}

// statsOf 按 benchmark.computeStats 的口径（总体标准差）构造统计量。
func statsOf(values ...float64) *benchmark.MetricStats {
	n := len(values)
	if n == 0 {
		return &benchmark.MetricStats{}
	}
	mean := 0.0
	for _, v := range values {
		mean += v
	}
	mean /= float64(n)
	variance := 0.0
	for _, v := range values {
		variance += (v - mean) * (v - mean)
	}
	variance /= float64(n)
	return &benchmark.MetricStats{
		Values: append([]float64(nil), values...),
		Mean:   mean,
		Median: mean,
		StdDev: math.Sqrt(variance),
	}
}

// resultWithValues 构造指定原始采样值的候选结果（一个指标一组采样）。
func resultWithValues(rounds int, series map[string][]float64) *benchmark.BenchmarkResult {
	m := make(map[string]*benchmark.MetricStats, len(series))
	means := make(map[string]float64, len(series))
	for name, values := range series {
		m[name] = statsOf(values...)
		means[name] = m[name].Mean
	}
	return &benchmark.BenchmarkResult{
		Correctness: benchmark.CorrectnessResult{Passed: true},
		Metrics:     m,
		Rounds:      rounds,
	}
}

// statsMapOf 把一组采样值转成基线分布（模拟引擎线程化进来的基线统计量）。
func statsMapOf(series map[string][]float64) map[string]benchmark.MetricStats {
	out := make(map[string]benchmark.MetricStats, len(series))
	for name, values := range series {
		out[name] = *statsOf(values...)
	}
	return out
}

func TestEvaluateCorrectnessFailed(t *testing.T) {
	goal := &Goal{Minimize: []string{"cpu_seconds"}}
	res := makeResult(false, map[string]float64{"cpu_seconds": 10})
	e := Evaluate(res, nil, goal)
	if e.Classification != ClassInvalid {
		t.Errorf("正确性失败应判 INVALID，实际 %s", e.Classification)
	}
}

func TestEvaluateConstraintViolation(t *testing.T) {
	goal := &Goal{
		Minimize:    []string{"cpu_seconds"},
		Constraints: []Constraint{{Metric: "throughput", Operator: ">=", Value: 10000}},
	}
	res := makeResult(true, map[string]float64{"cpu_seconds": 10, "throughput": 5000})
	e := Evaluate(res, nil, goal)
	if e.Classification != ClassInfeasible {
		t.Errorf("约束不满足应判 INFEASIBLE，实际 %s", e.Classification)
	}
}

func TestEvaluateRegression(t *testing.T) {
	goal := &Goal{Minimize: []string{"cpu_seconds"}}
	baseline := map[string]float64{"cpu_seconds": 100}
	res := makeResult(true, map[string]float64{"cpu_seconds": 200})
	e := EvaluateWithBaselineStats(res, baseline,
		statsMapOf(map[string][]float64{"cpu_seconds": {98, 100, 102}}), goal)
	if e.Classification != ClassRegression {
		t.Errorf("性能退化应判 REGRESSION，实际 %s（reason=%q）", e.Classification, e.Reason)
	}
}

func TestEvaluateValid(t *testing.T) {
	goal := &Goal{
		Minimize:    []string{"cpu_seconds", "memory_bytes"},
		Constraints: []Constraint{{Metric: "throughput", Operator: ">=", Value: 10000}},
	}
	baseline := map[string]float64{"cpu_seconds": 100, "memory_bytes": 200}
	baselineStats := statsMapOf(map[string][]float64{
		"cpu_seconds":  {98, 100, 102},
		"memory_bytes": {196, 200, 204},
	})
	res := makeResult(true, map[string]float64{
		"cpu_seconds": 80, "memory_bytes": 150, "throughput": 12000,
	})
	e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
	if e.Classification != ClassValid {
		t.Errorf("满足约束且改善应判 VALID，实际 %s（reason=%q）", e.Classification, e.Reason)
	}
}

func TestEvaluateInsufficientRounds(t *testing.T) {
	goal := &Goal{Minimize: []string{"cpu_seconds"}}
	res := makeResult(true, map[string]float64{"cpu_seconds": 80})
	res.Rounds = 1 // 轮次不足
	e := Evaluate(res, nil, goal)
	if e.Classification != ClassPromising {
		t.Errorf("轮次不足应判 PROMISING，实际 %s", e.Classification)
	}
}

// TestEvaluateCarriesReason 守住「分类必须带原因」这条可观测性约定。
//
// 真实事故：候选因为平台把非法 flag 注进 NODE_OPTIONS 而启动失败，事件流里只有
// 「INVALID（无指标）」，被误读成「模型生成的候选质量差」，白烧了两轮实验预算。
// 原因字段就是把这类误读的成本压到零的唯一手段，因此每个分支都必须填。
func TestEvaluateCarriesReason(t *testing.T) {
	t.Run("正确性失败透传适配器原因", func(t *testing.T) {
		res := makeResult(false, nil)
		res.Correctness.Reason = "运行目标程序失败: exit status 9\nnode: --gc-interval= is not allowed in NODE_OPTIONS"
		e := Evaluate(res, nil, &Goal{Minimize: []string{"cpu_seconds"}})
		if e.Reason != res.Correctness.Reason {
			t.Fatalf("原因应原样透传，实际 %q", e.Reason)
		}
	})

	t.Run("正确性失败但适配器没给原因时也不能留空", func(t *testing.T) {
		e := Evaluate(makeResult(false, nil), nil, &Goal{Minimize: []string{"cpu_seconds"}})
		if strings.TrimSpace(e.Reason) == "" {
			t.Fatalf("适配器未给原因时也要说明「没有原因可查」，而不是留空")
		}
	})

	t.Run("约束不满足", func(t *testing.T) {
		goal := &Goal{
			Minimize:    []string{"cpu_seconds"},
			Constraints: []Constraint{{Metric: "throughput", Operator: ">=", Value: 10000}},
		}
		e := Evaluate(makeResult(true, map[string]float64{"cpu_seconds": 1, "throughput": 5000}), nil, goal)
		if !strings.Contains(e.Reason, "throughput") {
			t.Fatalf("约束原因应点名指标，实际 %q", e.Reason)
		}
	})

	t.Run("指标缺失", func(t *testing.T) {
		goal := &Goal{
			Minimize:    []string{"cpu_seconds"},
			Constraints: []Constraint{{Metric: "memory_bytes", Operator: "<=", Value: 100}},
		}
		e := Evaluate(makeResult(true, map[string]float64{"cpu_seconds": 1}), nil, goal)
		if !strings.Contains(e.Reason, "缺少约束所需指标 memory_bytes") {
			t.Fatalf("指标缺失原因应可读，实际 %q", e.Reason)
		}
	})

	t.Run("性能退化", func(t *testing.T) {
		e := EvaluateWithBaselineStats(
			makeResult(true, map[string]float64{"cpu_seconds": 200}),
			map[string]float64{"cpu_seconds": 100},
			statsMapOf(map[string][]float64{"cpu_seconds": {98, 100, 102}}),
			&Goal{Minimize: []string{"cpu_seconds"}})
		if !strings.Contains(e.Reason, "cpu_seconds") || !strings.Contains(e.Reason, "退化") {
			t.Fatalf("退化原因应含指标名与方向，实际 %q", e.Reason)
		}
	})

	t.Run("轮次不足", func(t *testing.T) {
		res := makeResult(true, map[string]float64{"cpu_seconds": 1})
		res.Rounds = 1
		e := Evaluate(res, nil, &Goal{Minimize: []string{"cpu_seconds"}})
		if !strings.Contains(e.Reason, "轮次不足") {
			t.Fatalf("轮次原因应可读，实际 %q", e.Reason)
		}
	})

	t.Run("无基线时 VALID 不应有原因", func(t *testing.T) {
		e := Evaluate(makeResult(true, map[string]float64{"cpu_seconds": 1}), nil, &Goal{Minimize: []string{"cpu_seconds"}})
		if e.Classification != ClassValid {
			t.Fatalf("前置条件：应判 VALID，实际 %s", e.Classification)
		}
		if e.Reason != "" {
			t.Fatalf("没有基线就没有统计观察可讲，不该带原因，实际 %q", e.Reason)
		}
	})
}

// TestEvaluateSignificantRegressionIsRegression 是「显著退化 → REGRESSION」的行为锚点。
//
// 数据：基线 100±2，候选 200±4（3 轮）。均值差 100，标准误 ~2.6 ⇒ t 远超临界值。
func TestEvaluateSignificantRegressionIsRegression(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{"cpu_seconds": {196, 200, 204}})
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {98, 100, 102}})

	e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"cpu_seconds"}})
	if e.Classification != ClassRegression {
		t.Fatalf("统计显著的 100%% 退化应判 REGRESSION，实际 %s（reason=%q）", e.Classification, e.Reason)
	}
	// reason 必须让用户看懂这个判定怎么来的：样本量、两种方法、区间/统计量、效应量。
	for _, want := range []string{"n=3", "Bootstrap", "Welch", "p=", "最小实际效应", "退化"} {
		if !strings.Contains(e.Reason, want) {
			t.Errorf("REGRESSION 的 reason 必须说明判定依据（缺 %q）：%s", want, e.Reason)
		}
	}
}

// TestEvaluateSignificantImprovementIsValid：显著改善继续往下走（不是直接判 VALID 以外的分类）。
func TestEvaluateSignificantImprovementIsValid(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{"cpu_seconds": {78, 80, 82}})
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {98, 100, 102}})

	e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"cpu_seconds"}})
	if e.Classification != ClassValid {
		t.Fatalf("统计显著的改善应判 VALID，实际 %s（reason=%q）", e.Classification, e.Reason)
	}
	if !strings.Contains(e.Reason, "改善") {
		t.Errorf("改善应写进 reason（用户要能看懂统计结论）：%q", e.Reason)
	}
}

// TestEvaluateNotSignificantIsPromising 是客户拍板的第 1 条：区间重叠/不显著 → PROMISING。
//
// 数据：基线 100±30，候选 130±30（3 轮）。相对退化 30%（超过最小实际效应），
// 但标准误 ~24.5、t≈1.2 ⇒ 不显著。老实现会因为 130 > 100*1.3 恰好不触发 30% 阈值而放行，
// 新实现必须明确判「无法判定」，而不是假装它没退化。
func TestEvaluateNotSignificantIsPromising(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{"cpu_seconds": {100, 130, 160}})
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {70, 100, 130}})

	e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"cpu_seconds"}})
	if e.Classification != ClassPromising {
		t.Fatalf("差异不显著必须判 PROMISING（客户拍板：宁可不结论也不下错结论），实际 %s（reason=%q）",
			e.Classification, e.Reason)
	}
	if !strings.Contains(e.Reason, "不显著") {
		t.Errorf("reason 必须写明「不显著」：%q", e.Reason)
	}
	for _, want := range []string{"Bootstrap", "Welch", "n=3"} {
		if !strings.Contains(e.Reason, want) {
			t.Errorf("不显著的 reason 也要给出两种方法的结论（缺 %q）：%s", want, e.Reason)
		}
	}
}

// TestEvaluateSignificantButTinyEffectStaysValid 是「统计显著 ≠ 实际重要」的判定。
//
// 数据：基线 100±0.2，候选 100.5±0.2（0.5% 退化）。噪声极小 ⇒ 统计上显著；
// 但 0.5% 远低于最小实际效应 5%，判 REGRESSION 等于用统计学的名义误杀正确候选。
// 要求：仍判 VALID，但 reason 必须把这个显著的小退化说出来（不静默吞掉）。
func TestEvaluateSignificantButTinyEffectStaysValid(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{"cpu_seconds": {100.3, 100.5, 100.7}})
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {99.8, 100, 100.2}})

	e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"cpu_seconds"}})
	if e.Classification != ClassValid {
		t.Fatalf("0.5%% 的退化未达最小实际效应，不应判 REGRESSION，实际 %s（reason=%q）",
			e.Classification, e.Reason)
	}
	if !strings.Contains(e.Reason, "最小实际效应") {
		t.Errorf("显著但效应量不足必须写进 reason（不能静默放过）：%q", e.Reason)
	}
	if !strings.Contains(e.Reason, "0.50%") {
		t.Errorf("reason 应给出实际退化幅度，实际：%q", e.Reason)
	}

	// 同一份噪声水平下退化 10%：必须判 REGRESSION（证明阈值真的在 5% 起作用，
	// 而不是「小噪声一律不判退化」）。
	resBig := resultWithValues(3, map[string][]float64{"cpu_seconds": {109.8, 110, 110.2}})
	eBig := EvaluateWithBaselineStats(resBig, baseline, baselineStats, &Goal{Minimize: []string{"cpu_seconds"}})
	if eBig.Classification != ClassRegression {
		t.Fatalf("10%% 的显著退化应判 REGRESSION，实际 %s（reason=%q）", eBig.Classification, eBig.Reason)
	}
}

// TestEvaluateInsufficientSamplesIsPromising 守住「样本不足不许假装做了统计」。
func TestEvaluateInsufficientSamplesIsPromising(t *testing.T) {
	// 只有均值、没有 Values/Samples：等价于 n=1。
	res := &benchmark.BenchmarkResult{
		Correctness: benchmark.CorrectnessResult{Passed: true},
		Metrics:     map[string]*benchmark.MetricStats{"cpu_seconds": {Mean: 200}},
		Rounds:      3,
	}
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {98, 100, 102}})

	e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"cpu_seconds"}})
	if e.Classification != ClassPromising {
		t.Fatalf("候选只有 1 个采样时必须判 PROMISING（不能假装做了统计），实际 %s（reason=%q）",
			e.Classification, e.Reason)
	}
	if !strings.Contains(e.Reason, "样本") {
		t.Errorf("reason 必须说明样本不足：%q", e.Reason)
	}
}

// TestEvaluateZeroVariance 守住「方差为 0 不能当统计显著」这条边界，同时不把确定性指标一棍打死。
//
// 两侧方差均为 0（整数计数 / 0/1 错误率 / 被 clamp 的并发 / 完全确定性的被测程序）
// 时统计检验不适用：没有噪声可估，任何差值都会被算成「无穷显著」。
// 正确做法是**改用最小实际效应量**判定，并明确写出「这不是统计结论」。
func TestEvaluateZeroVariance(t *testing.T) {
	goal := &Goal{Minimize: []string{"cpu_seconds"}}
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {100, 100, 100}})

	t.Run("零方差但差异不具实际意义", func(t *testing.T) {
		res := resultWithValues(3, map[string][]float64{"cpu_seconds": {101, 101, 101}})
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassValid {
			t.Fatalf("1%% 的确定性差异不该判退化，也不该判「无法判定」（证据其实很足），实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		for _, want := range []string{"方差均为 0", "最小实际效应", "不是统计结论"} {
			if !strings.Contains(e.Reason, want) {
				t.Errorf("reason 必须说明判定依据（缺 %q）：%s", want, e.Reason)
			}
		}
	})

	t.Run("零方差但差异巨大", func(t *testing.T) {
		res := resultWithValues(3, map[string][]float64{"cpu_seconds": {200, 200, 200}})
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassRegression {
			t.Fatalf("零方差的 100%% 退化必须仍能判 REGRESSION，实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		if strings.Contains(e.Reason, "统计显著") && !strings.Contains(e.Reason, "不是统计结论") {
			t.Errorf("零方差路径不得声称做了统计检验：%s", e.Reason)
		}
	})

	t.Run("零方差且完全相同", func(t *testing.T) {
		res := resultWithValues(3, map[string][]float64{"cpu_seconds": {100, 100, 100}})
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassValid {
			t.Fatalf("两侧完全相同的确定性指标应判 VALID（无差异），实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
	})
}

// TestEvaluateMissingCandidateMetricIsPromising：候选缺目标指标不能静默放过。
//
// 老实现 `if baseOK && candOK` 会把「候选缺指标」直接跳过 —— 于是缺数据的候选
// 反而更容易被判 VALID。这与「不许静默降级」直接冲突。
func TestEvaluateMissingCandidateMetricIsPromising(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{"memory_bytes": {150, 150, 150}})
	baseline := map[string]float64{"cpu_seconds": 100, "memory_bytes": 200}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {98, 100, 102}})

	e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"cpu_seconds"}})
	if e.Classification != ClassPromising {
		t.Fatalf("候选缺目标指标时必须判 PROMISING，实际 %s（reason=%q）", e.Classification, e.Reason)
	}
	if !strings.Contains(e.Reason, "缺少目标指标 cpu_seconds") {
		t.Errorf("reason 必须点名缺失的指标：%q", e.Reason)
	}
}

// TestEvaluateBaselineWithoutDistributionIsPromising：基线没保留分布时不许假装能统计。
//
// 这是「静默降级」的高危路径：基线均值还在，看起来完全正常，但双样本检验做不了。
func TestEvaluateBaselineWithoutDistributionIsPromising(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{"cpu_seconds": {196, 200, 204}})
	e := Evaluate(res, map[string]float64{"cpu_seconds": 100}, &Goal{Minimize: []string{"cpu_seconds"}})
	if e.Classification != ClassPromising {
		t.Fatalf("基线只有均值时必须判 PROMISING，实际 %s（reason=%q）", e.Classification, e.Reason)
	}
	if !strings.Contains(e.Reason, "基线") {
		t.Errorf("reason 应说明基线缺少分布：%q", e.Reason)
	}
}

// TestEvaluateBaselineDistributionUnlocksRegression 证明「把基线分布线程化进来」是有意义的：
// 同一份候选数据 + 同一个基线均值，带分布判 REGRESSION，不带分布只能判 PROMISING。
func TestEvaluateBaselineDistributionUnlocksRegression(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{"cpu_seconds": {196, 200, 204}})
	baseline := map[string]float64{"cpu_seconds": 100}
	goal := &Goal{Minimize: []string{"cpu_seconds"}}

	without := Evaluate(res, baseline, goal)
	if without.Classification != ClassPromising {
		t.Fatalf("前置条件：不带分布应判 PROMISING，实际 %s", without.Classification)
	}
	with := EvaluateWithBaselineStats(res, baseline,
		statsMapOf(map[string][]float64{"cpu_seconds": {98, 100, 102}}), goal)
	if with.Classification != ClassRegression {
		t.Fatalf("带基线分布时应能判出 REGRESSION，实际 %s（reason=%q）", with.Classification, with.Reason)
	}
}

// TestEvaluateRegressionTakesPrecedenceOverUndecided：显著退化优先于其它指标的「不确定」。
func TestEvaluateRegressionTakesPrecedenceOverUndecided(t *testing.T) {
	res := resultWithValues(3, map[string][]float64{
		"cpu_seconds":  {196, 200, 204}, // 显著退化
		"memory_bytes": {100, 200, 300}, // 抖动巨大，无法判定
	})
	baseline := map[string]float64{"cpu_seconds": 100, "memory_bytes": 200}
	baselineStats := statsMapOf(map[string][]float64{
		"cpu_seconds":  {98, 100, 102},
		"memory_bytes": {150, 200, 250},
	})

	e := EvaluateWithBaselineStats(res, baseline, baselineStats,
		&Goal{Minimize: []string{"cpu_seconds", "memory_bytes"}})
	if e.Classification != ClassRegression {
		t.Fatalf("已确认显著退化时应判 REGRESSION（不能被另一指标的「不确定」盖过），实际 %s（reason=%q）",
			e.Classification, e.Reason)
	}
}

// TestEvaluateRoundsGateStillAppliesAfterStatisticalPass：统计通过后仍要过轮次闸门。
//
// 轮次不足（<3）时即便数据看起来显著改善，也按 D04 §11.2 初筛 3 轮的约定判 PROMISING。
func TestEvaluateRoundsGateStillAppliesAfterStatisticalPass(t *testing.T) {
	res := resultWithValues(2, map[string][]float64{"cpu_seconds": {78, 82}})
	baseline := map[string]float64{"cpu_seconds": 100}
	baselineStats := statsMapOf(map[string][]float64{"cpu_seconds": {98, 100, 102}})

	e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"cpu_seconds"}})
	if e.Classification != ClassPromising {
		t.Fatalf("2 轮采样必须判 PROMISING，实际 %s（reason=%q）", e.Classification, e.Reason)
	}
	if !strings.Contains(e.Reason, "轮次不足") {
		t.Errorf("reason 应说明轮次不足：%q", e.Reason)
	}
}

// TestEvaluateBaselineZeroMean 守住「基线为 0」的边界（error_rate 这类指标）。
func TestEvaluateBaselineZeroMean(t *testing.T) {
	t.Run("基线 0 候选正数且显著", func(t *testing.T) {
		res := resultWithValues(3, map[string][]float64{"error_rate": {0.02, 0.03, 0.04}})
		baseline := map[string]float64{"error_rate": 0}
		baselineStats := statsMapOf(map[string][]float64{"error_rate": {0, 0.001, 0.002}})

		e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"error_rate"}})
		if e.Classification != ClassRegression {
			t.Fatalf("错误率从 0 升到 3%% 必须判 REGRESSION，实际 %s（reason=%q）", e.Classification, e.Reason)
		}
		if strings.Contains(e.Reason, "+Inf") || strings.Contains(e.Reason, "Inf%") {
			t.Errorf("reason 不该出现 Inf（相对幅度无定义时要明说），实际 %q", e.Reason)
		}
	})

	t.Run("基线 0 候选 0", func(t *testing.T) {
		res := resultWithValues(3, map[string][]float64{"error_rate": {0, 0, 0}})
		baseline := map[string]float64{"error_rate": 0}
		baselineStats := statsMapOf(map[string][]float64{"error_rate": {0, 0, 0}})

		e := EvaluateWithBaselineStats(res, baseline, baselineStats, &Goal{Minimize: []string{"error_rate"}})
		if e.Classification != ClassValid {
			t.Fatalf("错误率两侧都是 0（无差异）应判 VALID，实际 %s（reason=%q）", e.Classification, e.Reason)
		}
	})
}

// TestEvaluateMatrixSummarySamples 验证矩阵路径的统计判定**能真正执行**（客户要求「根本修」）。
//
// 矩阵路径的聚合指标没有原始样本（跨用例加权平均无法还原成窗口序列，见
// benchmark.applyMatrixAggregate），分布由 `Samples + StdDev` 表达 —— 也就是
// 「用例内窗口方差传播后的等效样本」。这条用例证明 optimizer 能消费这种口径：
// 不挑 Sample 来源（原始值 / 摘要统计），只看 se = StdDev/sqrt(n) 是否够小。
func TestEvaluateMatrixSummarySamples(t *testing.T) {
	goal := &Goal{Minimize: []string{"latency_ms"}}
	baseline := map[string]float64{"latency_ms": 100}
	// 基线：3 个窗口，传播后的等效 sd=0.816（se = 0.816/sqrt(3) = 0.47）
	baselineStats := map[string]benchmark.MetricStats{
		"latency_ms": {Mean: 100, StdDev: 0.816, Samples: 3},
	}

	t.Run("矩阵聚合值显著退化", func(t *testing.T) {
		res := &benchmark.BenchmarkResult{
			Correctness: benchmark.CorrectnessResult{Passed: true},
			Metrics: map[string]*benchmark.MetricStats{
				"latency_ms": {Mean: 120, StdDev: 0.816, Samples: 3}, // 没有 Values
			},
			Rounds: 3,
		}
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassRegression {
			t.Fatalf("矩阵路径（摘要统计口径）的 20%% 退化必须能判 REGRESSION，实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		if !strings.Contains(e.Reason, "Bootstrap") || !strings.Contains(e.Reason, "Welch") {
			t.Errorf("矩阵路径也必须走两种统计方法：%s", e.Reason)
		}
		// 摘要口径的来源必须写进 reason：参数化重采样的覆盖率依赖正态假设，
		// 不说明就等于让用户以为这和原始样本检验同等可靠。
		if !strings.Contains(e.Reason, "聚合摘要") {
			t.Errorf("矩阵路径的 reason 必须标注样本来自聚合摘要：%s", e.Reason)
		}
	})

	t.Run("矩阵路径样本不足", func(t *testing.T) {
		res := &benchmark.BenchmarkResult{
			Correctness: benchmark.CorrectnessResult{Passed: true},
			Metrics: map[string]*benchmark.MetricStats{
				// 没有窗口分布（Samples=0、Values 为空）：如实判「样本不足」，不许假装做了统计
				"latency_ms": {Mean: 120},
			},
			Rounds: 3,
		}
		e := EvaluateWithBaselineStats(res, baseline, baselineStats, goal)
		if e.Classification != ClassPromising {
			t.Fatalf("矩阵路径拿不到 n>=2 时必须判 PROMISING，实际 %s（reason=%q）",
				e.Classification, e.Reason)
		}
		if !strings.Contains(e.Reason, "样本量不足") {
			t.Errorf("reason 必须说明样本不足（矩阵路径的静默降级最容易骗人）：%q", e.Reason)
		}
	})
}

// TestRelativeDelta 单测变化率与「无定义」的区分。
func TestRelativeDelta(t *testing.T) {
	if got, ok := relativeDelta(100, 105); !ok || math.Abs(got-0.05) > 1e-12 {
		t.Errorf("100→105 应为 5%%，实际 %v（ok=%v）", got, ok)
	}
	if got, ok := relativeDelta(0, 0); !ok || got != 0 {
		t.Errorf("0→0 应为 0 且已定义，实际 %v（ok=%v）", got, ok)
	}
	if _, ok := relativeDelta(0, 0.01); ok {
		t.Error("基线为 0 且候选非 0 时相对幅度无定义，必须返回 ok=false")
	}
	if got, ok := relativeDelta(100, 90); !ok || math.Abs(got+0.1) > 1e-12 {
		t.Errorf("100→90 应为 -10%%，实际 %v（ok=%v）", got, ok)
	}
}
