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

	// Emit 是回放过程的可读事件出口（可选）：用于上报**降级/回落**这类用户必须知道的事。
	//
	// 为什么回放也需要一个出口：回放没有任务级事件流（它跑在 Meta 迭代里，不挂在某个
	// 用户任务上），但「工件没记录生效门槛 → 回落当前 Adapter 声明」这件事直接决定了
	// 本次回放结论能不能当「历史复现」用。静默回落等于让用户拿一份「看起来正常」的
	// 对比去晋级策略。nil 时说明仍会写进 ReplayResult.Notices（结构化、不静默），
	// 只是不推送到具体出口（单测与未装配事件流的内嵌调用属这种情形）。
	Emit func(taskID, message string)
}

// 回放的指标门槛来源标签（写进 ReplayResult.PracticalEffectsOrigin）。
//
// 两个取值对应两种可信度，用户/上层据此判断「这次回放是不是真的复现了历史」：
//   - artifact：阈值逐字来自工件记录，结论可当历史复现；
//   - manifest：工件没记录（老工件），阈值来自今天的 Adapter 声明 ——
//     结论只能当「用今天的手册重跑一遍」。
const (
	// PracticalEffectsOriginArtifact 表示门槛取自工件里记录的历史生效值。
	PracticalEffectsOriginArtifact = "artifact"
	// PracticalEffectsOriginManifest 表示工件缺失记录，已回落当前 Adapter 声明。
	PracticalEffectsOriginManifest = "manifest"
)

// ReplayExecutor 在隔离作用域下用候选策略真实重跑优化闭环，产出可复现的 ReplayResult。
type ReplayExecutor struct {
	worker   *worker.Manager // P0 预置（进程内同步执行，不经 worker 租约）
	workerID string
	rounds   int
	emit     func(taskID, message string)
}

// NewReplayExecutor 创建回放执行器。
func NewReplayExecutor(opts ExecutorOpts) *ReplayExecutor {
	return &ReplayExecutor{worker: opts.Worker, workerID: opts.WorkerID, rounds: opts.Rounds, emit: opts.Emit}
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

	// PracticalEffects 是本次回放判定**实际生效**的指标门槛表（含平台缺省），
	// 取自引擎报告（optimizer.Report.PracticalEffects）。
	//
	// 之所以把它带回结果：影子评估的结论（退化率/成功率）只有在「两次回放用的是
	// 同一套门槛」时才有意义。带出来之后，上层可以核对候选与当前是否同源。
	PracticalEffects map[string]float64 `json:"practical_effects,omitempty"`
	// PracticalEffectsOrigin 是上面那份门槛表的来源：artifact / manifest。
	PracticalEffectsOrigin string `json:"practical_effects_origin,omitempty"`
	// Notices 是本次回放中必须让用户知道的说明（目前是门槛回落）。
	// 非空即代表发生过降级，上层可以据此决定「这份结论能不能当历史复现用」。
	Notices []string `json:"notices,omitempty"`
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

	// 生效门槛：**优先用工件里记录的历史值**，缺失才回落当前 Adapter 声明。
	//
	// 顺序不能反：回放的意义是复现**当时**的判定。若先读今天的 Adapter，
	// 有人改一行 manifest 里的 practical_effect_threshold，历史工件的重放结论就会变，
	// 而工件内容一个字都没改 —— 那种「结果随代码漂移」恰好是回放要消除的东西。
	//
	// 回落必须 emit（不许静默）：老工件没有 practical_effects 字段时，本次结论
	// 已经降级成「用今天的手册重跑一遍」，上层若不知道就会把它当历史复现去晋级策略。
	pinned := CloneFloatMap(art.PracticalEffects)
	origin := PracticalEffectsOriginArtifact
	notices := make([]string, 0, 1)
	if len(pinned) == 0 {
		origin = PracticalEffectsOriginManifest
		msg := practicalEffectsFallbackNotice(art)
		notices = append(notices, msg)
		e.emitNotice(art.TaskID, msg)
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
	// 空 map = 不钉住（行为回到按当前 Adapter 声明解算），与注入前完全一致。
	engine.SetPracticalEffectsPinned(pinned)

	// ★ 回放**不是**重放历史数字，是**今天重新测一遍**（P1-3 决策记录 §4.5）。
	//
	// 三件必须一起理解的事，否则会得出「回放不碰当前环境」这个错误前提：
	//
	//	① 下面这行 engine.Run 内部真的跑 runBaseline + runCandidate，
	//	   也就是真实的 RunBenchmark —— 数字是今天测的，不是从工件里读的。
	//	② 工件只钉**规则**（PracticalEffects / Workload / Goal / Rounds），
	//	   不钉**事实**。art.Baseline 也**没有**被注入引擎（下面带出去的是
	//	   新报告的 Baseline，方向相反），所以基线同样是今天重测的。
	//	③ 回放甚至会改真实集群配置：函数末尾 defer restoreComponentConfig
	//	   会对 StarRocks/Pulsar 调用 RollbackConfig —— 需要回滚，说明前面确实改过。
	//
	// 因此回放**同样跑依赖门禁**，而且这是对的：
	//
	//	PracticalEffects 是规则 ⇒ 可钉住（钉住它才可复现判定口径）；
	//	依赖健康是事实 ⇒ 不可钉住（钉进工件等于断言「今天的环境与那天一样」，
	//	而没有人观测过今天）。跳过门禁更糟：那等于用今天的测量数字，
	//	配一个未观测的环境结论。
	//
	// 由此，「同一工件在不同时刻回放可能得出不同结论」是回放的**固有性质**
	// （数字本身也会变），不是依赖门禁引入的缺陷。别把它写成「门禁破坏复现性」。
	//
	// 这行注释贴在调用点而不是文件头：读到 engine.Run 的人才会产生上述误解，
	// 而他们不会回头去翻文件头。
	report, err := engine.Run(goal, ctx)
	if err != nil {
		return &ReplayResult{
			TaskID: art.TaskID, StrategyID: strategyID, StrategyVersion: strat.Version,
			PracticalEffectsOrigin: origin, Notices: notices, Error: err.Error(),
		}, nil
	}

	improvement := maxImprovement(report.Improvement)
	return &ReplayResult{
		TaskID:                 art.TaskID,
		StrategyID:             strategyID,
		StrategyVersion:        strat.Version,
		Improved:               improvement > 0,
		Improvement:            improvement,
		ExperimentsUsed:        experimentsUsed(report),
		Regression:             improvement <= 0,
		Baseline:               CloneFloatMap(report.Baseline),
		PracticalEffects:       CloneFloatMap(report.PracticalEffects),
		PracticalEffectsOrigin: origin,
		Notices:                notices,
	}, nil
}

// practicalEffectsFallbackNotice 生成「工件缺少生效门槛 → 回落当前 Adapter 声明」的说明。
//
// 文案刻意写清三件事（缺任何一件，用户就无法判断这份结论还能不能用）：
// 缺了什么（工件没记录）、用了什么替代（当前 Adapter 的指标声明）、
// 后果是什么（可复现降级为可重跑）。
//
// 开头不写「回放」二字：这条说明会被 controlplane 原样嵌进
// 「回放任务 <id>：…」的行里展示给用户，自带「回放」会读成「回放任务 t1：回放工件…
// 」这种叠词；此处只描述工件本身的状态。
func practicalEffectsFallbackNotice(art *ReplayArtifact) string {
	return fmt.Sprintf(
		"工件未记录生效门槛（practical_effects 缺失，工件采集于该字段引入之前）："+
			"已回落当前 Adapter %s@%s 的指标声明重新解算 —— "+
			"本次结论的「可复现」保证降级为「可重跑」，重新采集工件可恢复",
		art.AdapterID, art.AdapterVersion)
}

// emitNotice 把回放说明推送到事件出口（未注入出口时调用方仍能从 Notices 读到）。
func (e *ReplayExecutor) emitNotice(taskID, message string) {
	if e.emit != nil {
		e.emit(taskID, message)
	}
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
