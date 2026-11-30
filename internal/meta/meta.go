package meta

import "fmt"

// TaskOutcome 是一次优化任务的历史结果（D02 §10.1 历史任务回放）。
type TaskOutcome struct {
	TaskID      string  `json:"task_id"`
	Improved    bool    `json:"improved"`
	Improvement float64 `json:"improvement"`
}

// StrategyMetrics 是策略在任务集上的评价指标（D07 §10.1）。
type StrategyMetrics struct {
	SuccessRate    float64 `json:"success_rate"`
	AvgImprovement float64 `json:"avg_improvement"`
	Tasks          int     `json:"tasks"`
}

// EvaluateStrategy 在历史任务集上回放策略，统计成功率与平均改善（D02 §10.1）。
func EvaluateStrategy(outcomes []TaskOutcome) StrategyMetrics {
	m := StrategyMetrics{Tasks: len(outcomes)}
	if len(outcomes) == 0 {
		return m
	}
	var improved int
	var total float64
	for _, o := range outcomes {
		if o.Improved {
			improved++
			total += o.Improvement
		}
	}
	m.SuccessRate = float64(improved) / float64(len(outcomes))
	if improved > 0 {
		m.AvgImprovement = total / float64(improved)
	}
	return m
}

// ShadowResult 是影子评估结果（D02 §10 Shadow Evaluation）。
type ShadowResult struct {
	Passed bool   `json:"passed"`
	Reason string `json:"reason,omitempty"`
}

// ShadowEvaluate 在独立任务集上对比新旧策略（D02 §10.1 / D07 §10.1）。
//
// 候选策略的成功率与平均改善均不低于当前 ACTIVE 策略才通过（防过拟合）。
func ShadowEvaluate(current, candidate StrategyMetrics) ShadowResult {
	if candidate.SuccessRate < current.SuccessRate {
		return ShadowResult{Passed: false, Reason: fmt.Sprintf(
			"成功率下降：%.2f -> %.2f", current.SuccessRate, candidate.SuccessRate)}
	}
	if candidate.AvgImprovement < current.AvgImprovement {
		return ShadowResult{Passed: false, Reason: fmt.Sprintf(
			"平均改善下降：%.2f -> %.2f", current.AvgImprovement, candidate.AvgImprovement)}
	}
	return ShadowResult{Passed: true}
}

// MetaOptimizer 编排策略生成 → 回放 → 影子评估 → 晋级/回滚（D02 §10）。
type MetaOptimizer struct {
	registry *Registry
	// 独立历史任务集（用于离线回放，不依赖产生策略的原始任务）。
	history []TaskOutcome
}

// NewMetaOptimizer 创建 Meta-Optimizer。
func NewMetaOptimizer(r *Registry, history []TaskOutcome) *MetaOptimizer {
	return &MetaOptimizer{registry: r, history: history}
}

// ProposeStrategy 生成候选策略（D02 §10：Meta-Optimizer 产出 Strategy Candidate）。
func (m *MetaOptimizer) ProposeStrategy(id string, typ StrategyType, config map[string]interface{}) *Strategy {
	s := &Strategy{ID: id, Type: typ, Config: config, Status: StrategyCandidate}
	_ = m.registry.Register(s)
	return s
}

// ValidateCandidate 对候选策略做离线回放 + 影子评估（D02 §10）。
//
// 候选策略由调用方通过 config 指定其任务表现；这里以 history 为独立任务集回放，
// 并与当前 ACTIVE 策略对比。若无 ACTIVE 策略则仅要求成功率 > 0。
func (m *MetaOptimizer) ValidateCandidate(s *Strategy, candidateOutcomes []TaskOutcome) (ShadowResult, error) {
	cand := EvaluateStrategy(candidateOutcomes)
	active := m.registry.GetActive(s.ID)
	if active == nil {
		if cand.SuccessRate > 0 {
			return ShadowResult{Passed: true}, nil
		}
		return ShadowResult{Passed: false, Reason: "无 ACTIVE 基线且候选成功率为 0"}, nil
	}
	// 用同一历史任务集评估当前 ACTIVE（MVP：假定 ACTIVE 的历史表现来自 m.history）。
	curr := EvaluateStrategy(m.history)
	return ShadowEvaluate(curr, cand), nil
}

// Promote 晋级候选策略为 ACTIVE（D02 §10 Approval）。
func (m *MetaOptimizer) Promote(id string, version int) error {
	return m.registry.Promote(id, version)
}

// Rollback 回滚策略（D02 §10）。
func (m *MetaOptimizer) Rollback(id string) error {
	return m.registry.Rollback(id)
}
