package controlplane

import (
	"context"
	"fmt"
	"log"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/model"
	"rsi-platform/internal/replay"
)

// MetaService 编排 Meta-Optimizer 闭环（D02 §5.2.7 / §10）。
//
// 流程：收集历史任务 → LLM 生成策略改进候选 → 注册 CANDIDATE → 影子回放 → 对比 → 晋级。
// search_algorithm 类候选走 P0 规则化回放；prompt/budget_allocation/candidate_ranking 等
// LLM 类候选保守不自动晋级（保持 CANDIDATE 人工审批），禁止用规则化结果替 LLM 策略背书。
// 约束：只改进策略（prompt/搜索/预算/排序），不修改 Evaluator 正确性门禁与安全约束。
type MetaService struct {
	persister *Persister
	llmMeta   *meta.LLMStrategyOptimizer
	registry  *meta.Registry
	optimizer *meta.MetaOptimizer
	programs  *Registry              // 程序/Adapter 解析（回放重建 adapter 用）
	recorder  *replay.Recorder       // 可回放工件采集
	executor  *replay.ReplayExecutor // 规则化回放执行器
	evaluator *replay.ShadowEvaluator
}

// NewMetaService 创建 Meta 服务。reg 为共享策略注册表（与 Runner 共用）；
// prog 用于解析程序 Adapter；recorder/executor/evaluator 为影子回放三件套（可为 nil，此时保守不晋级）。
func NewMetaService(p *Persister, resolver llm.Resolver, reg *meta.Registry,
	prog *Registry, recorder *replay.Recorder, executor *replay.ReplayExecutor,
	evaluator *replay.ShadowEvaluator) *MetaService {
	return &MetaService{
		persister: p,
		llmMeta:   meta.NewLLMStrategyOptimizer(resolver),
		registry:  reg,
		optimizer: meta.NewMetaOptimizer(reg),
		programs:  prog,
		recorder:  recorder,
		executor:  executor,
		evaluator: evaluator,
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
	ReplayCount  int                    `json:"replay_count"` // 实际参与回放的任务数
	Skipped      int                    `json:"skipped"`      // 基础设施失败剔除数
}

// RunIteration 执行一轮 Meta 优化，返回结果。
//
// 无论成功还是失败，都会在末尾落库一条 MetaIteration 记录（trigger 由 ctx 携带，
// 默认 manual）。写库失败只记日志，不影响主流程。
func (s *MetaService) RunIteration(ctx context.Context) (result *MetaIterationResult, err error) {
	startedAt := time.Now().UTC()
	trigger := metaTriggerFromContext(ctx)
	defer func() {
		s.recordIteration(startedAt, trigger, result, err)
	}()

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

	result = &MetaIterationResult{
		HistoryCount: len(history),
		StrategyType: string(imp.Type),
		Rationale:    imp.Rationale,
		Config:       imp.Config,
		Version:      candidate.Version,
	}

	// 策略类型分流：P0 规则化回放只对 search_algorithm 类可信。
	if imp.Type != meta.StrategySearchAlgorithm {
		result.ShadowPassed = false
		result.ShadowReason = "LLM 回放未启用，需人工审批"
		return result, nil
	}

	comparison, replayCount, err := s.runShadowReplay(candidate)
	if err != nil {
		result.ShadowPassed = false
		result.ShadowReason = "影子回放不可用: " + err.Error()
		return result, nil
	}

	result.ShadowPassed = comparison.Passed
	result.ShadowReason = comparison.Reason
	result.ReplayCount = replayCount
	if result.ReplayCount < 0 {
		result.ReplayCount = 0
	}
	result.Skipped = comparison.SkippedTasks

	if comparison.Passed {
		if err := s.optimizer.Promote(id, candidate.Version); err != nil {
			return nil, err
		}
		result.Promoted = true
	}
	return result, nil
}

// HistoryCount 返回当前可用于 Meta 优化的历史任务数（供调度器做样本门禁）。
//
// 与 RunIteration 内部 collectHistory 同源，保证「调度器看到的样本量」与
// 「本轮真正使用的样本量」一致。
func (s *MetaService) HistoryCount() (int, error) {
	history, err := s.collectHistory()
	if err != nil {
		return 0, err
	}
	return len(history), nil
}

// recordIteration 将一轮迭代结果落库（成功与失败都写；写库失败不影响主流程）。
//
// 这是「迭代历史可观测」的唯一写入点：仅当 persister 已装配时才写，
// 未装配 DB 时静默跳过（保持原有纯内存行为）。
func (s *MetaService) recordIteration(startedAt time.Time, trigger string, result *MetaIterationResult, runErr error) {
	if s.persister == nil {
		return
	}
	row := model.NewMetaIteration(trigger, startedAt)
	row.FinishedAt = time.Now().UTC()
	if result != nil {
		row.HistoryCount = result.HistoryCount
		row.StrategyType = result.StrategyType
		row.StrategyID = result.StrategyType
		row.Version = result.Version
		row.ShadowPassed = result.ShadowPassed
		row.ShadowReason = result.ShadowReason
		row.Promoted = result.Promoted
		row.ReplayCount = result.ReplayCount
		row.Skipped = result.Skipped
		row.Rationale = result.Rationale
		row.Config = result.Config
	}
	if runErr != nil {
		row.Failed = true
		row.Error = runErr.Error()
	}
	if err := s.persister.CreateMetaIteration(row); err != nil {
		log.Printf("警告：Meta 迭代记录落库失败（不影响主流程）: %v", err)
	}
}

// ListIterations 返回最近的 Meta 迭代记录（按开始时间倒序，供前端展示历史）。
func (s *MetaService) ListIterations(limit int) ([]model.MetaIteration, error) {
	if s.persister == nil {
		return []model.MetaIteration{}, nil
	}
	return s.persister.ListMetaIterations(limit)
}

// runShadowReplay 在历史工件集上回放候选 vs 当前，返回对比结论与实际参与回放的任务数。
//
// 隔离铁律：候选只在 registry.Clone() 出的快照上 Promote，绝不在共享注册表临时 Promote/Rollback。
func (s *MetaService) runShadowReplay(candidate *meta.Strategy) (replay.ComparisonResult, int, error) {
	if s.recorder == nil || s.executor == nil || s.evaluator == nil {
		return replay.ComparisonResult{}, 0, fmt.Errorf("回放组件未装配（recorder/executor/evaluator）")
	}
	// P0 只回放 SourceType==binary 的工件：docker 型 domain（starrocks/pulsar）不纳入，
	// 避免对真实集群做 ApplyConfiguration/benchmark 产生外部状态副作用（设计 §1.4-⑤）。
	artifacts := s.recorder.ListBySourceType("binary")
	if len(artifacts) == 0 {
		return replay.ComparisonResult{}, 0, fmt.Errorf("无可回放工件（SourceType=binary）")
	}

	// 无 ACTIVE 基线：只跑候选，退化为「候选相对各自基线」的评估。
	if s.registry.GetActive(candidate.ID) == nil {
		candidateScope := s.registry.Clone()
		if err := candidateScope.Promote(candidate.ID, candidate.Version); err != nil {
			return replay.ComparisonResult{}, 0, err
		}
		var candResults []*replay.ReplayResult
		for _, art := range artifacts {
			candResults = append(candResults, s.executeReplay(art, candidateScope))
		}
		comparison := s.evaluator.EvaluateWithoutBaseline(candResults)
		return comparison, len(artifacts) - comparison.SkippedTasks, nil
	}

	currentScope := s.registry.Clone()
	candidateScope := s.registry.Clone()
	if err := candidateScope.Promote(candidate.ID, candidate.Version); err != nil {
		return replay.ComparisonResult{}, 0, err
	}

	var curResults, candResults []*replay.ReplayResult
	for _, art := range artifacts {
		curResults = append(curResults, s.executeReplay(art, currentScope))
		candResults = append(candResults, s.executeReplay(art, candidateScope))
	}
	comparison := s.evaluator.Compare(curResults, candResults)
	return comparison, len(artifacts) - comparison.SkippedTasks, nil
}

// executeReplay 解析 Adapter 并执行一次回放；解析失败产出带 Error 的结果（计入 Skipped）。
func (s *MetaService) executeReplay(art *replay.ReplayArtifact, scope *meta.Registry) *replay.ReplayResult {
	a, err := s.adapterFor(art)
	if err != nil {
		return &replay.ReplayResult{TaskID: art.TaskID, Error: "解析回放 Adapter 失败: " + err.Error()}
	}
	res, err := s.executor.Execute(art, scope, a)
	if err != nil {
		return &replay.ReplayResult{TaskID: art.TaskID, Error: err.Error()}
	}
	return res
}

// adapterFor 解析工件对应程序的 Adapter。
func (s *MetaService) adapterFor(art *replay.ReplayArtifact) (adapter.Adapter, error) {
	if s.programs == nil {
		return nil, fmt.Errorf("程序注册表未装配")
	}
	a := s.programs.Adapter(art.ProgramID)
	if a == nil {
		return nil, fmt.Errorf("程序 %s 无可用 Adapter", art.ProgramID)
	}
	return a, nil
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
