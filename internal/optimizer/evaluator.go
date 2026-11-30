package optimizer

import (
	"rsi-platform/internal/benchmark"
)

// 候选分类（D02 §9.3）。
const (
	ClassInvalid       = "INVALID"
	ClassInfeasible    = "INFEASIBLE"
	ClassRegression    = "REGRESSION"
	ClassValid         = "VALID"          // 通过前三步，待 Pareto 排序
	ClassParetoOptimal = "PARETO_OPTIMAL" // 非支配成员
	ClassDominated     = "DOMINATED"      // 被其他候选支配
	ClassPromising     = "PROMISING"      // 尚需更多实验（轮次不足）
	ClassApproved      = "APPROVED"
)

// regressionThreshold 是性能退化判定阈值（minimize 目标恶化超过该比例视为「明显退化」）。
//
// MVP 用 30%（go-demo 的 CPU/内存指标量级小、噪声大，5% 会误判）；
// 后续接入 Bootstrap Confidence Interval 后收紧为统计显著判定（D02 §9.4）。
const regressionThreshold = 0.30

// Evaluation 是独立评价结果（D02 §9.2 评价六步）。
type Evaluation struct {
	Classification string             `json:"classification"`
	Metrics        map[string]float64 `json:"metrics"`
	Correctness    bool               `json:"correctness"`
}

// Evaluate 按评价六步对单个候选做独立评价（D02 §9.2）。
//
// 前三步（正确性→约束→性能）在此完成；统计可信度 MVP 简化为「轮次>=3」；
// Pareto 非支配排序由 Candidate Manager 在候选集合层完成。
func Evaluate(res *benchmark.BenchmarkResult, baseline map[string]float64, goal *Goal) *Evaluation {
	eval := &Evaluation{
		Correctness: res.Correctness.Passed,
		Metrics:     extractMeans(res),
	}

	// 1. Correctness Check（D02 §9.2）。
	if !res.Correctness.Passed {
		eval.Classification = ClassInvalid
		return eval
	}

	// 2. Constraint Check（硬约束，D02 §9.2 / D07 §2.3）。
	for _, c := range goal.Constraints {
		v, ok := eval.Metrics[c.Metric]
		if !ok || !c.Check(v) {
			// 指标缺失或约束不满足：保守判 INFEASIBLE（不能证明满足硬约束）。
			eval.Classification = ClassInfeasible
			return eval
		}
	}

	// 3. Performance Comparison（与基线比，D02 §9.2）。
	if baseline != nil {
		for _, m := range goal.Minimize {
			base, baseOK := baseline[m]
			cand, candOK := eval.Metrics[m]
			if baseOK && candOK && cand > base*(1+regressionThreshold) {
				eval.Classification = ClassRegression
				return eval
			}
		}
	}

	// 4. Statistical Confidence：轮次不足标记 PROMISING（D02 §9.3 / D04 §11.2 初筛 3 轮）。
	if res.Rounds < 3 {
		eval.Classification = ClassPromising
		return eval
	}

	eval.Classification = ClassValid
	return eval
}

// extractMeans 从 BenchmarkResult 提取各指标均值。
func extractMeans(res *benchmark.BenchmarkResult) map[string]float64 {
	out := make(map[string]float64, len(res.Metrics))
	for name, stats := range res.Metrics {
		out[name] = stats.Mean
	}
	return out
}
