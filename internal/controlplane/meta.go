package controlplane

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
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

	// ReplayNotices 是本轮回放中发生的**降级**说明（目前只有一种：工件未记录生效门槛，
	// 已回落当前 Adapter 声明）。每条带任务号，同一任务的重复说明已去重。
	//
	// 为什么必须出现在结果里（而不是只写服务日志）：回放降级**不阻断流程**，
	// 本轮依然可能 Promoted=true。若这条信息只留在 `log.Printf("[回放] ...")`，
	// 用户会在界面上看到「已晋级 ACTIVE」，却不知道这次的对比其实是「用今天的手册
	// 重跑一遍」得出的 —— 违反了「不许静默降级」。`ShadowPassed/ShadowReason`
	// 回答的是「结论是什么」，这个字段回答的是「结论有多可信」，两者不能互相代替。
	//
	// omitempty 保持向后兼容：没有降级时（绝大多数轮次）载荷里不出现该键，
	// 历史迭代记录反序列化出来是 nil。
	ReplayNotices []string `json:"replay_notices,omitempty"`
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

	comparison, replayCount, replayNotices, err := s.runShadowReplay(candidate)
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
	// 回放降级说明必须随结果上到界面：本轮可能照样晋级，但结论的可复现性已经降级。
	result.ReplayNotices = replayNotices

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
	applyMetaResultToRow(row, result)
	if runErr != nil {
		row.Failed = true
		row.Error = runErr.Error()
	}
	if err := s.persister.CreateMetaIteration(row); err != nil {
		log.Printf("警告：Meta 迭代记录落库失败（不影响主流程）: %v", err)
	}
}

// applyMetaResultToRow 把一轮运行结果平移到待落库的行上。
//
// 单独抽出来是为了可被直接断言：这些字段漏一个都不会报错，只会让历史记录里
// 少一列（例如少了 ReplayNotices，就等于把「本轮回放降级了」这件事从历史里抹掉）。
// result 为 nil（收集历史/提策略就失败）时保持行上其余字段为默认值。
func applyMetaResultToRow(row *model.MetaIteration, result *MetaIterationResult) {
	if row == nil || result == nil {
		return
	}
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
	// 深拷贝：落库行是历史留档，不能随后续对结果（或前端 DTO）的改写而变化。
	// 无降级时保持 nil（老记录形态，读出为 nil，json 上 omitempty）。
	if len(result.ReplayNotices) > 0 {
		row.ReplayNotices = append(make([]string, 0, len(result.ReplayNotices)), result.ReplayNotices...)
	}
}

// ListIterations 返回最近的 Meta 迭代记录（按开始时间倒序，供前端展示历史）。
func (s *MetaService) ListIterations(limit int) ([]model.MetaIteration, error) {
	if s.persister == nil {
		return []model.MetaIteration{}, nil
	}
	return s.persister.ListMetaIterations(limit)
}

// runShadowReplay 在历史工件集上回放候选 vs 当前，返回对比结论、实际参与回放的任务数，
// 以及本次回放中发生的降级说明（已按任务号去重，可直接展示给用户）。
//
// 隔离铁律：候选只在 registry.Clone() 出的快照上 Promote，绝不在共享注册表临时 Promote/Rollback。
func (s *MetaService) runShadowReplay(candidate *meta.Strategy) (replay.ComparisonResult, int, []string, error) {
	if s.recorder == nil || s.executor == nil || s.evaluator == nil {
		return replay.ComparisonResult{}, 0, nil, fmt.Errorf("回放组件未装配（recorder/executor/evaluator）")
	}
	// P0 只回放 SourceType==binary 的工件：docker 型 domain（starrocks/pulsar）不纳入，
	// 避免对真实集群做 ApplyConfiguration/benchmark 产生外部状态副作用（设计 §1.4-⑤）。
	artifacts := s.recorder.ListBySourceType("binary")
	if len(artifacts) == 0 {
		return replay.ComparisonResult{}, 0, nil, fmt.Errorf("无可回放工件（SourceType=binary）")
	}

	// 无 ACTIVE 基线：只跑候选，退化为「候选相对各自基线」的评估。
	if s.registry.GetActive(candidate.ID) == nil {
		candidateScope := s.registry.Clone()
		if err := candidateScope.Promote(candidate.ID, candidate.Version); err != nil {
			return replay.ComparisonResult{}, 0, nil, err
		}
		var candResults []*replay.ReplayResult
		for _, art := range artifacts {
			candResults = append(candResults, s.executeReplay(art, candidateScope))
		}
		comparison := s.evaluator.EvaluateWithoutBaseline(candResults)
		return comparison, len(artifacts) - comparison.SkippedTasks, replayNoticesOf(candResults), nil
	}

	currentScope := s.registry.Clone()
	candidateScope := s.registry.Clone()
	if err := candidateScope.Promote(candidate.ID, candidate.Version); err != nil {
		return replay.ComparisonResult{}, 0, nil, err
	}

	var curResults, candResults []*replay.ReplayResult
	for _, art := range artifacts {
		curResults = append(curResults, s.executeReplay(art, currentScope))
		candResults = append(candResults, s.executeReplay(art, candidateScope))
	}
	comparison := s.evaluator.Compare(curResults, candResults)
	// 两份结果都收：当前与候选各自都可能触发回落，而且**同一个任务会被回放两次**
	// （当前一次、候选一次），两遍产出的说明逐字相同 —— 去重交给 replayNoticesOf。
	notices := replayNoticesOf(append(append([]*replay.ReplayResult(nil), curResults...), candResults...))
	return comparison, len(artifacts) - comparison.SkippedTasks, notices, nil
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

// replayNoticeTaskPrefix 是回放降级说明写进迭代结果时的任务定位前缀。
//
// 带任务号不只是为了好看：它是用户回去**重新采集该任务工件**的唯一线索。
const replayNoticeTaskPrefix = "回放任务 "

// replayNoticesOf 汇总多份回放结果里的降级说明：加任务号前缀、去重、稳定排序。
//
// 【本注释的角色：**约束**，写给「改这个实现」的人】本函数**只**读 `Notices`，
// **不得**读 `r.Error`。
//
// 为什么不得读：`Error` 有两类来源（基础设施失败 / 资格被剥夺，见 replay 包
// ReplayResult.Error 的注释），基础设施那类含路径、命令、栈信息等**内部细节**；
// 一旦拼进用户可见说明，就等于把这些直接展示给前端用户。而且它会抹平 T06
// 刚定下的两类分工：「Error 决定是否 Skipped，Notices 决定用户看到什么」。
//
// 调用点（`replay/executor.go` 的 Notices 字段）另有一段**指令**，写给「写调用」的人
// （必须同时写 Notices）。**两段不是同一事实的两份，不要合并。**
//
//	删掉本段 ⇒ 改实现的人开始读 Error（内部细节漏给前端）
//	删掉那段 ⇒ 写调用的人继续只写 Error（用户看到空白）
//
// 契约有测试守着：`replay_notice_contract_test.go` 的 TestReplayNoticesOfIgnoresErrorField。
//
// 去重（而不是原样拼接）的理由：有 ACTIVE 基线时同一个任务会被回放两次
// （当前策略一次、候选策略一次），两遍产出的回落说明**逐字相同**，不去重的话
// 用户会看到 2N 条一模一样的字，读起来像是很多个不同问题，反而看不出到底
// 哪些任务降级了 —— 重复本身没有信息量。
//
// 不跨任务合并成「N 个任务已降级」的理由：合并会丢掉「是哪几个任务」，
// 用户就没法定点补采工件。任务号不同即视为不同条目。
//
// 排序的理由：这份结果会落库、被前端直接展示、被测试断言；map 迭代顺序不定会
// 让「同一次回放」产出顺序不同的数组，让快照式断言变成随机红灯。
func replayNoticesOf(results []*replay.ReplayResult) []string {
	if len(results) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(results))
	out := make([]string, 0, len(results))
	for _, r := range results {
		if r == nil {
			continue
		}
		taskID := r.TaskID
		if strings.TrimSpace(taskID) == "" {
			// 工件缺任务号是异常数据，但降级本身仍必须如实上报（不许因缺字段而静默）。
			taskID = "（任务号缺失）"
		}
		for _, notice := range r.Notices {
			if strings.TrimSpace(notice) == "" {
				continue
			}
			msg := replayNoticeTaskPrefix + taskID + "：" + notice
			if _, dup := seen[msg]; dup {
				continue
			}
			seen[msg] = struct{}{}
			out = append(out, msg)
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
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
