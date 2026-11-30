package controlplane

import (
	"context"
	"fmt"

	"rsi-platform/internal/llm"
	"rsi-platform/internal/meta"
)

// MetaService 编排 Meta-Optimizer 闭环（D02 §5.2.7 / §10）。
//
// 流程：收集历史任务 → LLM 生成策略改进候选 → 注册 CANDIDATE → 影子评估（简化规则）→ 晋级。
// 约束：只改进策略（prompt/搜索/预算/排序），不修改 Evaluator 正确性门禁与安全约束。
type MetaService struct {
	persister *Persister
	llmMeta   *meta.LLMStrategyOptimizer
	registry  *meta.Registry
	optimizer *meta.MetaOptimizer
}

// NewMetaService 创建 Meta 服务。persister 为 nil 时无历史可回放；reg 为共享策略注册表（与 Runner 共用）。
func NewMetaService(p *Persister, resolver llm.Resolver, reg *meta.Registry) *MetaService {
	return &MetaService{
		persister: p,
		llmMeta:   meta.NewLLMStrategyOptimizer(resolver),
		registry:  reg,
		optimizer: meta.NewMetaOptimizer(reg, nil),
	}
}

// MetaIterationResult 是一轮 Meta 优化的结果。
type MetaIterationResult struct {
	HistoryCount int                    `json:"history_count"`
	StrategyType string                 `json:"strategy_type"`
	Rationale    string                 `json:"rationale"`
	Config       map[string]interface{} `json:"config"`
	ShadowPassed bool                   `json:"shadow_passed"`
	ShadowReason string                 `json:"shadow_reason,omitempty"`
	Promoted     bool                   `json:"promoted"`
	Version      int                    `json:"version"`
}

// RunIteration 执行一轮 Meta 优化，返回结果。
func (s *MetaService) RunIteration(ctx context.Context) (*MetaIterationResult, error) {
	history, err := s.collectHistory()
	if err != nil {
		return nil, err
	}

	imp, err := s.llmMeta.ProposeImprovement(ctx, history)
	if err != nil {
		return nil, err
	}

	id := string(imp.Type)
	candidate := s.optimizer.ProposeStrategy(id, imp.Type, imp.Config)

	// 影子评估（简化规则）：MVP 无法低成本重放，以「历史成功率」为采纳依据——
	// 当前策略成功率偏低（< 50%）时认为改进是有益尝试，予以晋级；否则保持 CANDIDATE 待观察。
	successRate := successRateOf(history)
	passed := successRate < 0.5
	reason := ""
	if !passed {
		reason = "当前策略成功率已达标，改进候选保持 CANDIDATE 待观察"
	}

	result := &MetaIterationResult{
		HistoryCount: len(history),
		StrategyType: string(imp.Type),
		Rationale:    imp.Rationale,
		Config:       imp.Config,
		ShadowPassed: passed,
		ShadowReason: reason,
		Version:      candidate.Version,
	}

	if passed {
		if err := s.optimizer.Promote(id, candidate.Version); err != nil {
			return nil, err
		}
		result.Promoted = true
	}
	return result, nil
}

// ListStrategies 返回策略注册表中的全部策略（供前端展示）。
func (s *MetaService) ListStrategies() []*meta.Strategy {
	out := []*meta.Strategy{}
	for _, id := range []meta.StrategyType{
		meta.StrategyPrompt, meta.StrategySearchAlgorithm, meta.StrategyBudgetAllocation,
		meta.StrategyCandidateRanking, meta.StrategyKnowledgeRetrieval,
	} {
		out = append(out, s.registry.List(string(id))...)
	}
	return out
}

// Promote 晋级指定策略 ID 的最新 CANDIDATE/APPROVED 版本为 ACTIVE（人工审批，D02 §10）。
func (s *MetaService) Promote(id string) (int, error) {
	list := s.registry.List(id)
	var target *meta.Strategy
	for _, st := range list {
		if st.Status == meta.StrategyCandidate || st.Status == meta.StrategyApproved {
			target = st
		}
	}
	if target == nil {
		return 0, fmt.Errorf("无可晋级的候选版本")
	}
	if err := s.optimizer.Promote(id, target.Version); err != nil {
		return 0, err
	}
	return target.Version, nil
}

// CreateStrategy 手动创建一条策略候选（type + config），供人工配置与晋级。
func (s *MetaService) CreateStrategy(typ string, config map[string]interface{}) (*meta.Strategy, error) {
	t := normalizeStrategyType(typ)
	s.optimizer.ProposeStrategy(string(t), t, config)
	list := s.registry.List(string(t))
	if len(list) == 0 {
		return nil, fmt.Errorf("策略创建失败")
	}
	return list[len(list)-1], nil
}

// normalizeStrategyType 将类型归一化（非法值兜底 prompt）。
func normalizeStrategyType(t string) meta.StrategyType {
	switch meta.StrategyType(t) {
	case meta.StrategyPrompt, meta.StrategySearchAlgorithm, meta.StrategyBudgetAllocation,
		meta.StrategyCandidateRanking, meta.StrategyKnowledgeRetrieval:
		return meta.StrategyType(t)
	default:
		return meta.StrategyPrompt
	}
}

// collectHistory 从历史任务收集 TaskOutcome（改善率取多目标中的最大值）。
func (s *MetaService) collectHistory() ([]meta.TaskOutcome, error) {
	if s.persister == nil {
		return nil, nil
	}
	tasks, err := s.persister.ListHistoricalTasks()
	if err != nil {
		return nil, err
	}
	out := make([]meta.TaskOutcome, 0, len(tasks))
	for _, t := range tasks {
		best := 0.0
		if t.Report != nil {
			for _, v := range t.Report.Improvement {
				if v > best {
					best = v
				}
			}
		}
		out = append(out, meta.TaskOutcome{TaskID: t.TaskID, Improved: best > 0, Improvement: best})
	}
	return out, nil
}

// successRateOf 计算历史任务的成功率（有改善的任务占比）。
func successRateOf(history []meta.TaskOutcome) float64 {
	if len(history) == 0 {
		return 0
	}
	m := meta.EvaluateStrategy(history)
	return m.SuccessRate
}
