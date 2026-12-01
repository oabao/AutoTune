package replay

import (
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

// ExecutorOpts 是 ReplayExecutor 的构造参数。
type ExecutorOpts struct {
	Worker   *worker.Manager // 独立 worker 池（P0 预置，P1 LLM 回放才真正消费）；nil = 单机直连
	WorkerID string
	Rounds   int // 0 = 使用工件内 Rounds
}

// ReplayExecutor 在隔离作用域下用候选策略真实重跑优化闭环，产出可复现的 ReplayResult。
type ReplayExecutor struct {
	worker   *worker.Manager // P0 预置（进程内同步执行，不经 worker 租约）
	workerID string
	rounds   int
}

// NewReplayExecutor 创建回放执行器。
func NewReplayExecutor(opts ExecutorOpts) *ReplayExecutor {
	return &ReplayExecutor{worker: opts.Worker, workerID: opts.WorkerID, rounds: opts.Rounds}
}

// ReplayResult 是单任务回放结果。
type ReplayResult struct {
	TaskID          string             `json:"task_id"`
	StrategyID      string             `json:"strategy_id"`      // search_algorithm
	StrategyVersion int                `json:"strategy_version"` // 回放作用域内 ACTIVE 版本
	Improved        bool               `json:"improved"`         // Improvement > 0
	Improvement     float64            `json:"improvement"`      // 多目标中的最大改善率
	ExperimentsUsed int                `json:"experiments_used"` // 首个改善候选的 1-based 序号；无改善 = 候选总数
	Regression      bool               `json:"regression"`       // Improvement <= 0（本次回放相对基线无有效改善）
	Baseline        map[string]float64 `json:"baseline"`
	Error           string             `json:"error,omitempty"` // 基础设施失败（重建/编译/沙箱）；非空 = Skipped
}

// Execute 重建上下文 → 读取作用域内 ACTIVE 的 search_algorithm 构造 searcher → 跑引擎 → 归一化结果。
//
// 基础设施失败（重建上下文 / 引擎执行 / 领域配置副作用）会作为 ReplayResult.Error 返回（err 为 nil），
// 供上层剔除该任务（Skipped）；只有编程性错误（nil 工件 / nil Adapter）才返回 error。
func (e *ReplayExecutor) Execute(art *ReplayArtifact, scope *meta.Registry, a adapter.Adapter) (*ReplayResult, error) {
	if art == nil {
		return nil, fmt.Errorf("回放工件为空")
	}
	if a == nil {
		return nil, fmt.Errorf("回放 Adapter 为空")
	}
	if scope == nil {
		return nil, fmt.Errorf("回放策略作用域为空")
	}

	strategyID := string(meta.StrategySearchAlgorithm)
	strat := scope.GetActive(strategyID)
	if strat == nil {
		return &ReplayResult{
			TaskID:     art.TaskID,
			StrategyID: strategyID,
			Error:      "回放作用域无 ACTIVE search_algorithm 策略",
		}, nil
	}

	ctx, cleanup, err := RebuildContext(art)
	if err != nil {
		return &ReplayResult{TaskID: art.TaskID, StrategyID: strategyID, StrategyVersion: strat.Version, Error: err.Error()}, nil
	}
	defer cleanup()
	// 回放结束恢复领域配置副作用（StarRocks/Pulsar），与在线 Runner 的 restoreComponentConfig 对齐。
	defer restoreComponentConfig(a, ctx)

	goal := CloneGoal(art.Goal)
	if goal == nil {
		return &ReplayResult{TaskID: art.TaskID, StrategyID: strategyID, StrategyVersion: strat.Version, Error: "工件缺少 Goal"}, nil
	}

	searcher := searcherFor(strat, art.StrategyContext.ReplaySeed)
	rounds := art.Rounds
	if e.rounds > 0 {
		rounds = e.rounds
	}
	if rounds <= 0 {
		rounds = 3
	}
	be := benchmark.NewEngineWithRounds(rounds)

	spec := benchmark.RunSpec{
		ExperimentID:   art.TaskID + "-replay-exp",
		TaskID:         art.TaskID,
		ProgramID:      art.ProgramID,
		AdapterID:      art.AdapterID,
		AdapterVersion: art.AdapterVersion,
	}

	engine := optimizer.NewEngine(a, be, searcher, art.Workload, spec)
	report, err := engine.Run(goal, ctx)
	if err != nil {
		return &ReplayResult{TaskID: art.TaskID, StrategyID: strategyID, StrategyVersion: strat.Version, Error: err.Error()}, nil
	}

	improvement := maxImprovement(report.Improvement)
	return &ReplayResult{
		TaskID:          art.TaskID,
		StrategyID:      strategyID,
		StrategyVersion: strat.Version,
		Improved:        improvement > 0,
		Improvement:     improvement,
		ExperimentsUsed: experimentsUsed(report),
		Regression:      improvement <= 0,
		Baseline:        CloneFloatMap(report.Baseline),
	}, nil
}

// searcherFor 由候选策略的 search_algorithm 配置构造 searcher（grid 默认，random 固定 seed）。
func searcherFor(strat *meta.Strategy, replaySeed int64) optimizer.Searcher {
	algo := "grid"
	if strat != nil && strat.Config != nil {
		if v, ok := strat.Config["algo"].(string); ok && v != "" {
			algo = v
		}
	}
	if algo == "random" {
		return optimizer.NewRandomSearch(replaySeed)
	}
	return &optimizer.GridSearch{}
}

// maxImprovement 返回多目标改善率中的最大值（与 collectHistory 的归一化一致，负值忽略）。
func maxImprovement(improvement map[string]float64) float64 {
	best := 0.0
	for _, v := range improvement {
		if v > best {
			best = v
		}
	}
	return best
}

// experimentsUsed 返回第一个「相对基线有改善」候选的 1-based 序号；无改善 = 候选总数。
func experimentsUsed(report *optimizer.Report) int {
	if report == nil {
		return 0
	}
	for i, ec := range report.Candidates {
		if candidateImproved(ec, report.Baseline, report.Goal) {
			return i + 1
		}
	}
	return len(report.Candidates)
}

// candidateImproved 判断候选是否相对基线有改善（任一 minimize 目标严格更优）。
func candidateImproved(ec *optimizer.EvaluatedCandidate, baseline map[string]float64, goal *optimizer.Goal) bool {
	if ec == nil || ec.Evaluation == nil || goal == nil || len(baseline) == 0 {
		return false
	}
	for _, m := range goal.Minimize {
		base, baseOK := baseline[m]
		cand, candOK := ec.Evaluation.Metrics[m]
		if baseOK && candOK && cand < base {
			return true
		}
	}
	return false
}

// restoreComponentConfig 回放结束后恢复领域配置副作用（StarRocks BE / Pulsar Broker）。
//
// 与 controlplane.restoreComponentConfig 语义一致，但 replay 包不能 import controlplane，
// 故通过 adapter 领域接口类型断言等价实现。失败静默跳过（best-effort）。
func restoreComponentConfig(a adapter.Adapter, ctx *adapter.Context) {
	if s, ok := a.(adapter.StarRocksComponentAdapter); ok {
		_, _ = s.RollbackConfig(ctx)
	}
	if p, ok := a.(adapter.PulsarComponentAdapter); ok {
		_, _ = p.RollbackConfig(ctx)
	}
}
