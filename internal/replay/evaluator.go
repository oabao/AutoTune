package replay

import (
	"fmt"
	"sort"

	"rsi-platform/internal/meta"
)

// ComparisonResult 是影子评估的对比结果（候选 vs 当前，在回放任务集上对齐）。
type ComparisonResult struct {
	Current        meta.StrategyMetrics `json:"current"`
	Candidate      meta.StrategyMetrics `json:"candidate"`
	RegressionRate float64              `json:"regression_rate"` // 候选相对当前「退化任务占比」
	SkippedTasks   int                  `json:"skipped_tasks"`   // 因基础设施失败剔除的任务数
	Passed         bool                 `json:"passed"`
	Reason         string               `json:"reason,omitempty"`
}

// ShadowEvaluator 在回放任务集上对比候选与当前策略的真实结果，替代旧「两组数字非降」判定。
//
// 门禁（MVP 确定性回放）：
//   - 候选相对当前退化任务占比不超过 RegressionTolerance；
//   - 且 SuccessRate 或 AvgImprovement 至少一个严格更好；
//   - 无 ACTIVE 基线时退化为「候选 SuccessRate > 0 且自退化率低于阈值」。
type ShadowEvaluator struct {
	RegressionTolerance float64 // 候选 vs 当前单任务退化容忍，默认 0.05
	MinReplayTasks      int     // 剔除失败后最少任务数，默认 2
}

// NewShadowEvaluator 创建带默认阈值的影子评估器。
func NewShadowEvaluator() *ShadowEvaluator {
	return &ShadowEvaluator{RegressionTolerance: 0.05, MinReplayTasks: 2}
}

// Metrics 在回放结果集上统计策略指标（剔除基础设施失败任务）。
func (e *ShadowEvaluator) Metrics(results []*ReplayResult) meta.StrategyMetrics {
	valid := validResults(results)
	m := meta.StrategyMetrics{Tasks: len(valid)}
	if len(valid) == 0 {
		return m
	}
	var improved int
	var improvementTotal float64
	var experimentsTotal float64
	improvements := make([]float64, 0, len(valid))
	for _, r := range valid {
		experimentsTotal += float64(r.ExperimentsUsed)
		if r.Improved {
			improved++
			improvementTotal += r.Improvement
			improvements = append(improvements, r.Improvement)
		}
	}
	m.SuccessRate = float64(improved) / float64(len(valid))
	m.ExperimentsUsed = experimentsTotal / float64(len(valid))
	if improved > 0 {
		m.AvgImprovement = improvementTotal / float64(improved)
		m.MedianImprovement = medianFloat(improvements)
	}
	return m
}

// Compare 在回放任务集上对齐候选 vs 当前，产出对比结论。
func (e *ShadowEvaluator) Compare(current, candidate []*ReplayResult) ComparisonResult {
	tol := e.regressionTolerance()
	minTasks := e.minReplayTasks()

	cur := e.Metrics(current)
	cand := e.Metrics(candidate)
	res := ComparisonResult{
		Current:      cur,
		Candidate:    cand,
		SkippedTasks: skippedTaskCount(current, candidate),
	}

	curValid := validResults(current)
	candValid := validResults(candidate)
	candByTask := indexByTask(candValid)

	aligned := 0
	regressed := 0
	for _, r := range curValid {
		cr, ok := candByTask[r.TaskID]
		if !ok {
			continue
		}
		aligned++
		if cr.Improvement < r.Improvement-tol {
			regressed++
		}
	}

	if aligned < minTasks {
		res.Reason = fmt.Sprintf("有效回放任务不足（%d < %d）", aligned, minTasks)
		return res
	}

	res.RegressionRate = float64(regressed) / float64(aligned)
	regressionOK := res.RegressionRate <= tol
	better := cand.SuccessRate > cur.SuccessRate || cand.AvgImprovement > cur.AvgImprovement

	switch {
	case regressionOK && better:
		res.Passed = true
	case !regressionOK:
		res.Reason = fmt.Sprintf("退化率过高：%.4f > %.4f", res.RegressionRate, tol)
	default:
		res.Reason = "候选未在成功率或平均改善上严格更好"
	}
	return res
}

// EvaluateWithoutBaseline 在无 ACTIVE 基线时评估候选（退化率 = 相对各自基线无改善的任务占比）。
func (e *ShadowEvaluator) EvaluateWithoutBaseline(candidate []*ReplayResult) ComparisonResult {
	tol := e.regressionTolerance()
	minTasks := e.minReplayTasks()

	cand := e.Metrics(candidate)
	res := ComparisonResult{Candidate: cand, SkippedTasks: skippedTaskCount(candidate)}
	valid := validResults(candidate)
	if len(valid) < minTasks {
		res.Reason = fmt.Sprintf("有效回放任务不足（%d < %d）", len(valid), minTasks)
		return res
	}

	res.RegressionRate = selfRegressionRate(valid)
	if cand.SuccessRate > 0 && res.RegressionRate <= tol {
		res.Passed = true
	} else if cand.SuccessRate <= 0 {
		res.Reason = "候选成功率为 0"
	} else {
		res.Reason = fmt.Sprintf("退化率过高：%.4f > %.4f", res.RegressionRate, tol)
	}
	return res
}

func (e *ShadowEvaluator) regressionTolerance() float64 {
	if e == nil || e.RegressionTolerance <= 0 {
		return 0.05
	}
	return e.RegressionTolerance
}

func (e *ShadowEvaluator) minReplayTasks() int {
	if e == nil || e.MinReplayTasks <= 0 {
		return 2
	}
	return e.MinReplayTasks
}

// validResults 剔除 nil 与基础设施失败（Error != ""）的结果。
func validResults(results []*ReplayResult) []*ReplayResult {
	out := make([]*ReplayResult, 0, len(results))
	for _, r := range results {
		if r != nil && r.Error == "" {
			out = append(out, r)
		}
	}
	return out
}

// indexByTask 按 TaskID 建立结果索引。
func indexByTask(results []*ReplayResult) map[string]*ReplayResult {
	out := make(map[string]*ReplayResult, len(results))
	for _, r := range results {
		out[r.TaskID] = r
	}
	return out
}

// skippedTaskCount 返回因基础设施失败剔除的任务数（current 与 candidate 并集，避免重复计数）。
func skippedTaskCount(groups ...[]*ReplayResult) int {
	skipped := map[string]bool{}
	for _, results := range groups {
		for _, r := range results {
			if r != nil && r.Error != "" {
				skipped[r.TaskID] = true
			}
		}
	}
	return len(skipped)
}

// selfRegressionRate 计算单一策略相对各自基线无改善（Regression）的任务占比。
func selfRegressionRate(results []*ReplayResult) float64 {
	if len(results) == 0 {
		return 0
	}
	var regressed int
	for _, r := range results {
		if r.Regression {
			regressed++
		}
	}
	return float64(regressed) / float64(len(results))
}

// medianFloat 返回浮点切片中位数（不修改入参）。
func medianFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}
