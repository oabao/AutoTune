package meta

import (
	"sort"
)

// TaskOutcome 是一次优化任务的历史结果（D02 §10.1 历史任务回放）。
type TaskOutcome struct {
	TaskID      string  `json:"task_id"`
	Improved    bool    `json:"improved"`
	Improvement float64 `json:"improvement"`
}

// StrategyMetrics 是策略在任务集上的评价指标（D07 §10.1）。
type StrategyMetrics struct {
	SuccessRate       float64 `json:"success_rate"`
	AvgImprovement    float64 `json:"avg_improvement"`
	MedianImprovement float64 `json:"median_improvement"`
	ExperimentsUsed   float64 `json:"experiments_used"` // 跨任务平均「获得改善所需实验次数」
	Tasks             int     `json:"tasks"`
}

// EvaluateStrategy 在历史任务集上统计策略表现（D02 §10.1）。
//
// 由 TaskOutcome 可计算 SuccessRate / AvgImprovement / MedianImprovement / Tasks；
// ExperimentsUsed 需要任务级实验序号，TaskOutcome 不携带，故此处保持为 0，
// 由 replay.ShadowEvaluator.Metrics 基于 ReplayResult 计算。
func EvaluateStrategy(outcomes []TaskOutcome) StrategyMetrics {
	m := StrategyMetrics{Tasks: len(outcomes)}
	if len(outcomes) == 0 {
		return m
	}
	var improved int
	var total float64
	improvements := make([]float64, 0, len(outcomes))
	for _, o := range outcomes {
		if o.Improved {
			improved++
			total += o.Improvement
			improvements = append(improvements, o.Improvement)
		}
	}
	m.SuccessRate = float64(improved) / float64(len(outcomes))
	if improved > 0 {
		m.AvgImprovement = total / float64(improved)
		m.MedianImprovement = median(improvements)
	}
	return m
}

// median 返回浮点切片的中位数（已按值排序，不修改入参）。
func median(values []float64) float64 {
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

// MetaOptimizer 是策略注册表操作门面（D02 §10）。
//
// 影子评估（真实离线回放 + 对比）已下沉到 controlplane.MetaService 编排，
// 由 internal/replay.ShadowEvaluator 承担，避免 meta ↔ replay 依赖环。
// 本门面仅保留策略候选的生成与晋级/回滚的注册表操作。
type MetaOptimizer struct {
	registry *Registry
}

// NewMetaOptimizer 创建 Meta-Optimizer。
func NewMetaOptimizer(r *Registry) *MetaOptimizer {
	return &MetaOptimizer{registry: r}
}

// ProposeStrategy 生成候选策略（D02 §10：Meta-Optimizer 产出 Strategy Candidate）。
func (m *MetaOptimizer) ProposeStrategy(id string, typ StrategyType, config map[string]interface{}) *Strategy {
	s := &Strategy{ID: id, Type: typ, Config: config, Status: StrategyCandidate}
	_ = m.registry.Register(s)
	return s
}

// Promote 晋级候选策略为 ACTIVE（D02 §10 Approval）。
func (m *MetaOptimizer) Promote(id string, version int) error {
	return m.registry.Promote(id, version)
}

// Rollback 回滚策略（D02 §10）。
func (m *MetaOptimizer) Rollback(id string) error {
	return m.registry.Rollback(id)
}
