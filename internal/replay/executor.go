package replay

import (
	"fmt"
	"sort"
	"strings"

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

	// Error 非空 = **Skipped**（本次回放无法给出结论）。
	//
	// 两类原因共用这一个字段，**故意不区分第三种状态**：
	//
	//	① 基础设施失败：重建上下文 / 编译 / 沙箱 / 领域配置副作用失败
	//	② 资格被剥夺导致数据不可用：候选全部未进入 Pareto 前沿（T06）
	//	③ 证据不足（P1-fix）：候选都测完了，但全部被判「未定论」（PROMISING）⇒ 前沿为空
	//
	// 三类在影子评估里**处置完全相同**（见 evaluator.go 的 validResults /
	// skippedTaskCount）：不进 SuccessRate 与 Regression 的分母、计入 SkippedTasks。
	// 任何"必须与 Skipped 同样处理"的新取值都不该加成新状态 —— 那只是多一条
	// 忘改就静默算进 regression 的路。
	//
	// ★ 判读这条字段时别只看"基础设施"三个字：② 的真因是 Adapter 提供不了
	// 可核验/可观测的数据，③ 的真因是采样轮次/环境噪声不足以形成统计结论，
	// 都不是沙箱或编译问题。用户可见的解释在 Notices 里。
	//
	// ★ notice 文案必须带实测数字（P1-fix）。
	//
	// 三条「无法评价」的门（R2 全跳过 / R3 全未决 / T06 全剥夺）各生成一句 notice，
	// 而那句话同时是**判定依据**与**用户可见解释**（Error 与 Notices 同文同源）。
	// 要求文案把判据里用到的计数原样打出来：判据条件若被改坏，**输出会自相矛盾**，
	// 不需要额外断言就能被发现。
	//
	// 实证（V4b）：去掉 R2 的 `PROMISING > 0` 后，文案打出
	// 「…但没有任何候选取得可用于评价策略优劣的定论（前沿为空，其中 **0** 个判定为
	// 「尚需更多实验」）」—— 一句「未达定论」的结论配着「0 个未决」的数字，
	// 读的人立刻能看出条件坏了。若只写「未达定论」不写数字，这个错会静默通过。
	//
	// ⇒ 新增/修改任何一条门的文案时先问：**条件是错的，这句话会不会自己露馅？**
	Error string `json:"error,omitempty"`

	// PracticalEffects 是本次回放判定**实际生效**的指标门槛表（含平台缺省），
	// 取自引擎报告（optimizer.Report.PracticalEffects）。
	//
	// 之所以把它带回结果：影子评估的结论（退化率/成功率）只有在「两次回放用的是
	// 同一套门槛」时才有意义。带出来之后，上层可以核对候选与当前是否同源。
	PracticalEffects map[string]float64 `json:"practical_effects,omitempty"`
	// PracticalEffectsOrigin 是上面那份门槛表的来源：artifact / manifest。
	PracticalEffectsOrigin string `json:"practical_effects_origin,omitempty"`
	// Notices 是本次回放中必须让用户知道的说明，目前有三类来源：
	//
	//	门槛回落      —— 工件没记录 practical_effects，回落当前 Adapter 声明
	//	                ⇒「可复现」降级为「可重跑」（见 PracticalEffectsOrigin）
	//	资格剥夺说明  —— 有候选因资格被剥夺而未进前沿（T06）：全剥夺时同时置 Error，
	//	                部分剥夺时照常判定、仅在此说明「结论只基于可用候选」
	//	未定论说明    —— 候选都测完了但全部未达统计定论（P1-fix）：置 Error 走 Skipped，
	//	                文案说清「测了几个 / 未达定论不是退化 / 加轮次或降噪声」
	//
	// ★ 这是用户可见原因的**唯一**出口：`controlplane.replayNoticesOf` 只读
	// `Notices`，**完全不读 `Error`**。只写 `Error` 而不写这里，用户看到的是一片空白
	// —— 直觉上会以为"写了 Error 用户就看到了"，那是错的。
	//
	// 【本段的角色：**指令**，写给「写这个调用」的人】你必须同时写 Notices。
	//
	// 实现侧（`controlplane/meta.go` 的 `replayNoticesOf`）另有一段**约束**，
	// 写给「改那个实现」的人（不许读 Error）。**两段不是同一事实的两份，不要合并。**
	//
	//	删掉本段 ⇒ 写调用的人继续只写 Error（用户看到空白）
	//	删掉那段 ⇒ 改实现的人开始读 Error（内部细节漏给前端）
	//
	// 两个方向各有人看守，合并任何一个方向都会变成无人看守。
	// 契约本身有测试：`controlplane/replay_notice_contract_test.go`。
	//
	// 非空即代表本次结论有保留，上层可以据此决定「这份结论能不能当历史复现用」。
	Notices []string `json:"notices,omitempty"`
}

// Execute 重建上下文 → 读取作用域内 ACTIVE 的 search_algorithm 构造 searcher → 跑引擎 → 归一化结果。
//
// 三类「无法评价」都会作为 ReplayResult.Error 返回（err 为 nil），供上层剔除该任务（Skipped）：
//
//	① 基础设施失败：重建上下文 / 引擎执行 / 领域配置副作用
//	② 资格被剥夺导致数据不可用：候选全部未进 Pareto 前沿（T06，见文件末尾的 notice 函数）
//	③ 证据不足：候选都测完了但全部未定论（PROMISING）⇒ 前沿为空（P1-fix，同见 notice 函数）
//
// 只有编程性错误（nil 工件 / nil Adapter）才返回 error —— 那是调用方用错了，
// 与「这次回放环境不可用」不是一回事。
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
		const reason = "回放作用域无 ACTIVE search_algorithm 策略"
		e.emitNotice(art.TaskID, reason)
		return skippedResult(art, strategyID, 0, reason, nil), nil
	}

	if art.Verification != nil {
		var err error
		if art.Verification.Verification == nil {
			err = fmt.Errorf("replay verification snapshot missing")
		} else {
			_, err = art.Goal.ParameterGoal(*art.Verification)
		}
		if err != nil {
			e.emitNotice(art.TaskID, err.Error())
			return skippedResult(art, strategyID, strat.Version, err.Error(), nil), nil
		}
	}
	ctx, cleanup, err := RebuildContext(art)
	if err != nil {
		e.emitNotice(art.TaskID, err.Error())
		return skippedResult(art, strategyID, strat.Version, err.Error(), nil), nil
	}
	defer cleanup()
	// 回放结束恢复领域配置副作用（adapter.DomainStateRestorer），与在线 Runner 的 restoreComponentConfig 对齐。
	defer restoreComponentConfig(a, ctx)

	goal := CloneGoal(art.Goal)
	if goal == nil {
		const reason = "工件缺少 Goal"
		e.emitNotice(art.TaskID, reason)
		return skippedResult(art, strategyID, strat.Version, reason, nil), nil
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
	if art.Verification == nil && len(pinned) == 0 {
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

	var snapshot []adapter.FrozenContract
	if art.Verification != nil {
		snapshot = append(snapshot, art.Verification.Clone())
	}
	engine := optimizer.NewEngine(a, be, searcher, art.Workload, spec, snapshot...)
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
	//	   会对实现了 DomainStateRestorer 的 Adapter 调用 RestoreDomainState ——
	//	   需要回滚，说明前面确实改过。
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
		// ★ N45-c 之后这条分支变成**常走**：`Engine.Run` 在「全部跳过」时直接返回 err
		// （不再产空报告）。原因必须同时进 `Notices` —— 用户可见的唯一出口是它。
		//
		// 这里用 helper 保持「Error 与 Notices 同一句」，但**保留已有的 notices**
		// （门槛回落等说明仍要让用户看到）。
		e.emitNotice(art.TaskID, err.Error())
		return skippedResult(art, strategyID, strat.Version, err.Error(), func(r *ReplayResult) {
			r.PracticalEffectsOrigin = origin
			r.Notices = append(notices, err.Error())
		}), nil
	}

	// ★ R3（P1-fix）：候选**测完了**，但与基线的差异**未达统计定论** ⇒ 前沿为空。
	//
	// 这是「无法评价」被读成「评价为退化」的**第三道门**（前两道：上面的全跳过 R2、
	// 下面的全剥夺 T06）。三者终局完全相同 —— `ParetoFront` 空、`Improvement` 全 0 ——
	// 而照常判定会把「还没定论」读成「策略退化」，平台据此降级策略。
	//
	// ★ 与 R2 的分工：按 `SkipsTotal` 的**两个互斥取值**切分，不是按顺序切分。
	//
	//	SkipsTotal == 0 ⇒ 本门（R3）：一个候选都没被跳过，前沿却是空的
	//	SkipsTotal >  0 ⇒ R2        ：有候选没测成，前沿也是空的
	//
	// 两项按构造互斥（0 与 >0），因此**谁写在前面都不改变命中结果**。本门放在 R2 之前
	// 只是**阅读顺序**（先读「什么都没被跳过」这个更简单的处境），不构成因果。
	//
	// ★ 别把这里写成「本门条件更强、所以必须先命中」：本门要求 `SkipsTotal == 0`，
	// 它对「跳过一部分」那一格**根本不命中**，谈不上抢判定。（R2 注释里那条 ③
	// 「不许抢判定」讲的是**同一终局下谁给文案**；这里讲的是**不同终局谁负责**。）
	//
	// # 判据是四项，每一项都在挡一个具体的错误归因
	//
	//	① SkipsTotal == 0                   —— 没有任何候选是「没测成」的
	//	② len(front) == 0                   —— 而且一个都没进前沿
	//	③ QualificationsDisqualified == 0  —— 且不是「测了但数据不可用」（那是 T06）
	//	④ ClassificationCount[PROMISING] > 0 —— 且确实有候选被判「未定论」
	//
	// ★ ④ 是本门的**存在理由**，不是修饰：没有它，判据就退化成「前沿为空且没跳过也没
	// 剥夺 ⇒ Skipped」，那会把「候选全都测完了、都真实退化到被判 REGRESSION」这种
	// **真退化**谎报成「无法评价」—— 方向比原缺陷更糟（原缺陷多报退化，改错漏报退化）。
	// 这一格由 `qualification_skip_test.go` 的
	// `TestReplayJudgesRegressionWhenFrontEmptyWithoutDisqualification` 守着
	// （去掉 ④ 后它立刻红：那条用例构造的正是「front 空、无跳过、无剥夺、全判 REGRESSION」）。
	//
	// ★ 也绝不放宽成「有 PROMISING 就 Skipped」：PROMISING 与 VALID 可以并存（多目标里
	// 一个指标定论、另一个未定论时按 compareWithBaseline 的优先级取 REGRESSION/PROMISING，
	// 但 VALID 候选确实可能与 PROMISING 同时出现在一次报告里）。只有「前沿为空」
	// 才意味着**没有任何候选**可供评价，此时 PROMISING 才具备归因意义。
	//
	// # 为什么处置与上面两道门一模一样（Error 走 Skipped，不加第三态）
	//
	// 见 `ReplayResult.Error` 的注释与 `skippedResult` 的注释：影子评估的
	// `validResults` / `skippedTaskCount` 只认「Error 是否为空」。任何「必须与 Skipped
	// 同样处理」的新取值，都是多一条忘改就静默算进 regression 的路。
	if report.SkipsTotal == 0 && len(report.ParetoFront) == 0 &&
		report.QualificationsDisqualified == 0 &&
		report.ClassificationCount[optimizer.ClassPromising] > 0 {
		msg := undecidedSkippedNotice(art, report)
		notices = append(notices, msg)
		e.emitNotice(art.TaskID, msg)
		return &ReplayResult{
			TaskID:                 art.TaskID,
			StrategyID:             strategyID,
			StrategyVersion:        strat.Version,
			ExperimentsUsed:        experimentsUsed(report),
			Baseline:               CloneFloatMap(report.Baseline),
			PracticalEffects:       CloneFloatMap(report.PracticalEffects),
			PracticalEffectsOrigin: origin,
			Notices:                notices,
			// Error 非空 = Skipped：不进 SuccessRate/Regression 的分母，并计入 SkippedTasks。
			// **不加第三态**：任何「必须与 Skipped 同样处理」的新取值，都是多一条
			// 忘改就静默算进 regression 的路。
			Error: msg,
		}, nil
	}

	// ★ R2（N45；P1-fix 收口）：**有候选没测成**（`SkipsTotal > 0`），且没有任何候选
	// 取得可用于评价策略优劣的定论 ⇒ Skipped，不是策略退化。
	//
	// 与 R3 是**按 `SkipsTotal` 互斥切分**的两格（见上面 R3 的注释），没有先后因果。
	//
	// 这与 T06 修掉的是同一个病，只是走过的是另一条门：T06 堵的是「资格剥夺后前沿为空」，
	// 这里堵的是「跳过之后前沿为空」。两者都表现为 Improvement 全 0、ParetoFront 为空，
	// 而回放若照常判定，就会把「**无法评价**」读成「**评价为退化**」并据此降级策略。
	//
	// 判据是**四项**，每一项都在挡一个具体的错误归因：
	//
	//	① SkipsTotal > 0                      —— 确实有候选没测成
	//	② len(front) == 0                      —— 而且一个都没进前沿
	//	③ QualificationsDisqualified == 0     —— 且不是「测了但数据不可用」（T06 更具体）
	//	④ ClassificationCount[PROMISING] > 0  —— 且确实有候选被判「未定论」
	//
	// ★ ③ 不可省，理由不是「更精确」而是**不许抢判定**：
	// 「有跳过」与「全剥夺」同时发生时，必须由下面 T06 那条**既有**的 Skipped 分支
	// 出面 —— 它已经有更准的文案（点名资格码、指向「Adapter 缺核验/可观测能力」）。
	// 本项若能同时在那种情形下命中，就会用一句「有候选被跳过」盖掉一条更具体的结论，
	// 把用户送去查「为什么候选被跳过」，而真因在另一边。
	// （变异实测：去掉 ③ 后原有全部用例仍绿 —— 所以这个方向有专门用例守着。）
	//
	// ★ ④ 是 P1-fix 补的（原判据只有三项）。它堵的是一个**当时就在的漏报退化洞**：
	// 补之前，只要「有跳过 + 前沿空 + 无剥夺」就判 Skipped，于是
	// 「跳过一部分 + 其余测完且**全判 REGRESSION**」被读成「无法评价」——
	// 明明已经测出一份完整的差结论，却被丢掉。补 ④ 后那一格落到照常判定（如实判退化）。
	// 用例：`undecided_skip_test.go` 的 `TestReplayStillJudgesRegressionWhenPartiallySkipped`。
	//
	// ★ 补 ④ **不需要**担心「真全跳过」被放去照常判定（那是补之前唯一不敢收窄的理由）：
	// 那一格**根本走不到这里** —— `engine.go` 的 `if len(evals) == 0 { return nil,
	// NoMeasurementError(...) }` 让 replay 走上面 `engine.Run` 返回 err 的失败分支。
	// 也就是说 N45-c 之后 R2 在唯一可命中形态下**不可能是「全跳过」**，
	// 所以本门文案不再写「全部」「什么都没测成」（对可命中形态是假话，见 `allSkippedNotice`）。
	if report.SkipsTotal > 0 && len(report.ParetoFront) == 0 &&
		report.QualificationsDisqualified == 0 &&
		report.ClassificationCount[optimizer.ClassPromising] > 0 {
		msg := allSkippedNotice(art, report)
		notices = append(notices, msg)
		e.emitNotice(art.TaskID, msg)
		return &ReplayResult{
			TaskID:                 art.TaskID,
			StrategyID:             strategyID,
			StrategyVersion:        strat.Version,
			ExperimentsUsed:        experimentsUsed(report),
			Baseline:               CloneFloatMap(report.Baseline),
			PracticalEffects:       CloneFloatMap(report.PracticalEffects),
			PracticalEffectsOrigin: origin,
			Notices:                notices,
			// Error 非空 = Skipped：不进 SuccessRate/Regression 的分母，并计入 SkippedTasks。
			// **不加第三态**：任何「必须与 Skipped 同样处理」的新取值，都是多一条
			// 忘改就静默算进 regression 的路。
			Error: msg,
		}, nil
	}

	// ★ T06：把「数据不可用」与「策略退化」区分开。
	//
	// 资格被剥夺的候选不进 Pareto 前沿 ⇒ Improvement 为空 ⇒ 若照常判定，
	// 回放会把「**无法评价**」读成「**评价为退化**」，平台据此降级策略 ——
	// 那是按一条假结论做决策。这里按**两档**处置（只有全剥夺才剔除）：
	//
	//	front 空 且 有剥夺 ⇒ Skipped（Error 非空；Error 的效果正好是
	//	                     「不计入 SuccessRate/Regression + 计入 SkippedTasks」）
	//	部分剥夺（front 非空）⇒ 照常判定 + 一条说明（仍有可比对象，剔除是过度丢弃）
	//
	// 注意 `depGated`（测量前全阻断中止）与这里（评价后资格剥夺）是**并列**的
	// 两个阶段，不可合并：前者是「什么都没测」，后者是「测了但数据不可用」。
	if report.QualificationsDisqualified > 0 {
		if len(report.ParetoFront) == 0 {
			msg := disqualifiedSkippedNotice(art, report)
			notices = append(notices, msg)
			e.emitNotice(art.TaskID, msg)
			return &ReplayResult{
				TaskID:                 art.TaskID,
				StrategyID:             strategyID,
				StrategyVersion:        strat.Version,
				ExperimentsUsed:        experimentsUsed(report),
				Baseline:               CloneFloatMap(report.Baseline),
				PracticalEffects:       CloneFloatMap(report.PracticalEffects),
				PracticalEffectsOrigin: origin,
				Notices:                notices,
				// Error 非空 = Skipped：不进 SuccessRate/Regression 的分母，
				// 并计入 SkippedTasks。**不加第三态**：任何「必须与 Skipped 同样处理」
				// 的新取值，都是多一条忘改就静默算进 regression 的路。
				Error: msg,
			}, nil
		}
		// 部分剥夺：照常判定，但必须说明「结论只基于能用的那部分候选」。
		msg := disqualifiedPartialNotice(art, report)
		notices = append(notices, msg)
		e.emitNotice(art.TaskID, msg)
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

// skippedResult 组装「无法评价」的结果：**Error 与 Notices 用同一句**。
//
// # 为什么必须收口（N45-c × T06 的交互缺口，实测回归）
//
// `controlplane.replayNoticesOf` **只读 Notices、完全不读 Error**（`meta.go:288`）。
// 只写 Error 的结果，用户在回放详情里看到的是一片空白 —— 而这正是「Error 有值但用户
// 看不到」那个病在 replay 层的复现。
//
// N45-c 之后 `engine.Run` 在「全部跳过」时**直接返回 err**（不再产报告），于是 replay 走上
// 失败分支；那条分支当时只写了 `Error`，`Notices` 为空 ⇒ 用户看不到原因。
//
// # 为什么是同一个字符串而不是两套措辞
//
// `Error` 决定「是否 Skipped」（非空即 Skipped，T06 语义，**不加第三态**），
// `Notices` 决定「用户看到什么」。同一个原因写两份文案，两处迟早不一致，
// 而不一致时的表现是「判定用一句、解释用另一句」—— 比只有一句更难排查。
//
// ★ 调用点一律用它，不要再手写 `&ReplayResult{... Error: …}`（那样又会漏 Notices）。
func skippedResult(art *ReplayArtifact, strategyID string, strategyVersion int, reason string,
	extras func(*ReplayResult)) *ReplayResult {

	res := &ReplayResult{
		TaskID:          art.TaskID,
		StrategyID:      strategyID,
		StrategyVersion: strategyVersion,
		// ★ 唯一出口：用户可见原因只从 Notices 读。
		Notices: []string{reason},
		// Error 非空 = Skipped：不进 SuccessRate/Regression 的分母，并计入 SkippedTasks。
		// **不加第三态**：任何「必须与 Skipped 同样处理」的新取值，都是多一条忘改就静默
		// 算进 regression 的路。
		Error: reason,
	}
	if extras != nil {
		extras(res)
	}
	return res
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

// restoreComponentConfig 回放结束后恢复领域配置副作用。
//
// 与 controlplane.restoreComponentConfig 语义一致，但 replay 包不能 import controlplane，
// 故通过 adapter 的通用领域契约（adapter.DomainStateRestorer）等价实现。
// 无该契约的 Adapter 静默跳过（best-effort），失败不阻断回放结果。
func restoreComponentConfig(a adapter.Adapter, ctx *adapter.Context) {
	if rs, ok := a.(adapter.DomainStateRestorer); ok {
		_, _ = rs.RestoreDomainState(ctx)
	}
}

// allSkippedNotice 是「有候选没测成 + 其余虽测完但都没拿到定论 ⇒ 本次回放无法评价」的文案。
//
// # 文案不许写「全部」「什么都没测成」（P1-fix 修正）
//
// 本门现在的判据是「有跳过 + 前沿空 + 无剥夺 + 有未定论」，它在**唯一可命中形态**下
// 从来不等于「全部候选都被跳过」：`engine.go` 的 `if len(evals) == 0 { return nil,
// NoMeasurementError(...) }` 会把「一个都没测成」直接变成 `engine.Run` 的错误，
// 走 replay 的失败分支（文案由 `NoMeasurementError` 出）。
// 所以本门说的是「跳过一部分、其余也没拿到定论」—— 写「全部被跳过」「什么都没测成」
// 是**假话**，而且会把排障方向带去查一个并不存在的「所有候选都没执行」。
//
// 文案因此用三个已有字段说实数，缺一条用户就会去错误的方向排障：
//
//	数字 —— 跳过了几个（`report.SkipsTotal`）、测完了几个（`len(report.Candidates)`）
//	类别 —— 没有任何候选取得**可用于评价策略优劣**的定论（前沿为空），不是「测了但差」
//	动作 —— 先查被跳过那批的原因码；再增加采样轮次或降低环境噪声，让其余候选拿到定论
//
// ★ 绝不写「策略退化」「无有效改善」：那会让平台按一条假结论降级策略。
// ★ 也绝不写「基础设施失败」：跳过里有「候选参数被拒」这类**确定性**原因，
// 把它读成基础设施会让运维去查沙箱与网络，而真正该做的是换候选或对账声明。
//
// 开头不写「回放」二字（与 practicalEffectsFallbackNotice 同一理由）：
// 这条文案会被 controlplane 原样嵌进「回放任务 <id>：…」里。
func allSkippedNotice(art *ReplayArtifact, report *optimizer.Report) string {
	measured, promising := 0, 0
	if report != nil {
		measured = len(report.Candidates)
		promising = report.ClassificationCount[optimizer.ClassPromising]
	}
	return fmt.Sprintf(
		"有 %d 个候选在测量前被跳过（%s）；其余 %d 个已完成测量，但没有任何候选取得"+
			"可用于评价策略优劣的定论（前沿为空，其中 %d 个判定为「尚需更多实验」）；"+
			"因此本次回放无法评价策略优劣，按 Skipped 计而不是判为退化 —— "+
			"把它读成「策略退化」会让平台按一条假结论降级策略；"+
			"下一步：先按原因码排查被跳过的那批，再增加采样轮次或降低环境噪声让其余候选拿到定论",
		report.SkipsTotal, skipCauseCodesOf(report), measured, promising)
}

// skipCauseCodesOf 汇总跳过记录的原因码（去重、排序，带计数）。
//
// 只取码不取理由：文案已经很长，而码是用户唯一能据以行动的机器可读信息
// （可重试 / 需对账 / 候选问题）。未归因记成 `未归因`，**不省略** ——
// 省略会让「归因链断了」看起来像「没有问题」。
func skipCauseCodesOf(report *optimizer.Report) string {
	if report == nil || report.SkipsTotal == 0 {
		return "无跳过记录"
	}
	counts := report.SkipCounts
	if len(counts) == 0 {
		// 有跳过但一个码都没有：说明记录本身不完整（接线缺陷）。
		// 不静默跳过 —— 那会让文案变成「3 个候选未进入测量（）」，读起来像没问题。
		return "原因码记录缺失"
	}
	codes := make([]string, 0, len(counts))
	for code, n := range counts {
		label := code
		if label == "" {
			label = "未归因"
		}
		codes = append(codes, fmt.Sprintf("%s×%d", label, n))
	}
	sort.Strings(codes)
	return strings.Join(codes, ", ")
}

// undecidedSkippedNotice 是「候选都测完了，但差异未达统计定论 ⇒ 本次回放无法评价」的文案。
//
// 与 allSkippedNotice / disqualifiedSkippedNotice 并列的第三条「无法评价」文案。
// 三者说的**不是**同一件事，混用会把用户送去错误的方向：
//
//	allSkippedNotice          —— 有候选没**测**成、其余也都没拿到定论（机制：跳过），
//	                            先查原因码，再补轮次/降噪声
//	disqualifiedSkippedNotice —— 测了但数据**不可用**（机制：资格剥夺），去补核验/观测能力
//	本函数                     —— 测了、数据也可用，但**统计上还没定论**（机制：证据不足），
//	                            去加采样轮次或降噪声
//
// 文案必须说清三件事，缺一条用户就会去错误的方向排障：
//
//	数字 —— **测完了几个**（说清「测过」，绝不能说成「全被跳过」—— 那是假话）
//	类别 —— 与基线的差异**未达统计定论**，既不是退化也不是改善
//	动作 —— 增加采样轮次，或降低环境噪声
//
// ★ 绝不写「策略退化」「无有效改善」：那会让平台按一条假结论降级策略。
// ★ 也绝不写「基础设施失败」：测量本身成功了，失败的是「证据够不够」。
// ★ 更绝不写「跳过」：`SkipsTotal == 0` 是本函数的命中前提（见 R3 门），
// 写「跳过」会把排障方向指向「候选为什么没被执行」。
//
// 开头不写「回放」二字（与 practicalEffectsFallbackNotice 同一理由）：
// 这条文案会被 controlplane 原样嵌进「回放任务 <id>：…」里。
//
// ★ 本文案必须带「测完几个 / 未决几个」的实测数字，理由见 `ReplayResult.Error` 的注释：
// 去掉 R3 的 `PROMISING > 0`（或 R2 的同类条件）后，文案会打出
// 「其中 0 个判定为尚需更多实验」，由输出自证条件已坏（V4b 实测）。
func undecidedSkippedNotice(art *ReplayArtifact, report *optimizer.Report) string {
	measured, promising := 0, 0
	if report != nil {
		measured = len(report.Candidates)
		promising = report.ClassificationCount[optimizer.ClassPromising]
	}
	return fmt.Sprintf(
		"候选**已测量完成**（%d 个），但与基线的差异未达统计定论（既不是退化也不是改善）："+
			"%d 个候选判定为「尚需更多实验」（PROMISING），因此没有任何候选进入 Pareto 前沿；"+
			"本次回放无法评价策略优劣，按 Skipped 计而不是判为退化 —— "+
			"把它读成「策略退化」会让平台按一条假结论降级策略；"+
			"要拿到定论：增加采样轮次（当前轮次不足以形成统计结论），或降低被测环境噪声后重跑",
		measured, promising)
}

// disqualifiedSkippedNotice 是「全部候选都因资格被剥夺而不可用 ⇒ 本次回放无法评价」的文案。
//
// 文案必须说清**三类**信息，缺一条用户就会去错误的方向排障：
//
//	类别   —— 资格被剥夺，**平台/环境侧**，不是策略问题
//	数字   —— 有多少个候选因此不可用
//	码     —— 具体哪些码（用户据此知道该修什么：补核验接口 / 配环境变量 / 跑一次观测）
//
// ★ 绝不写「基础设施失败」：那会让运维去查沙箱、编译与网络，而真正该做的是
// 让这个 Adapter 具备「可核验」或「可观测」的能力，或在报告侧接受数据不可用。
//
// 开头不写「回放」二字（与 practicalEffectsFallbackNotice 同一理由）：
// 这条文案会被 controlplane 原样嵌进「回放任务 <id>：…」里。
func disqualifiedSkippedNotice(art *ReplayArtifact, report *optimizer.Report) string {
	return fmt.Sprintf(
		"候选数据因资格被剥夺而不可用（平台/环境侧，非策略问题）：%d 个候选全部未进入 Pareto 前沿（%s）；"+
			"因此本次回放无法评价策略优劣，按 Skipped 计而不是判为退化 —— "+
			"把它读成「策略退化」会让平台按一条假结论降级策略",
		report.QualificationsDisqualified, disqualifiedCodesOf(report))
}

// disqualifiedPartialNotice 是「部分候选因资格被剥夺而不可用」的文案。
//
// 这一档**照常判定**（仍有可比候选，全剔是过度丢弃），但必须说清
// 「结论只基于能用的那部分」，否则读者会把改善率当成全体候选的结论。
func disqualifiedPartialNotice(art *ReplayArtifact, report *optimizer.Report) string {
	return fmt.Sprintf(
		"部分候选数据因资格被剥夺而不可用（平台/环境侧，非策略问题）：%d 个候选未进入 Pareto 前沿（%s）；"+
			"本次结论只基于其余可用候选，覆盖度低于候选总数",
		report.QualificationsDisqualified, disqualifiedCodesOf(report))
}

// disqualifiedCodesOf 汇总被排除候选的资格码（去重、排序）。
//
// 只取码不取理由：文案已经很长，而码是用户唯一能据以行动的机器可读信息。
func disqualifiedCodesOf(report *optimizer.Report) string {
	if report == nil {
		return "无候选"
	}
	seen := make(map[string]bool, 4)
	codes := make([]string, 0, 4)
	for _, ev := range report.Candidates {
		if ev == nil || ev.Qualified() {
			continue
		}
		for _, q := range ev.Qualifications {
			if q.Code == "" || seen[q.Code] {
				continue
			}
			seen[q.Code] = true
			codes = append(codes, q.Code)
		}
	}
	if len(codes) == 0 {
		// 有剥夺但一个码都没有：说明资格记录缺失（接线缺陷）。
		// 不静默跳过 —— 那会让文案变成「0 个候选（无）」，读起来像没问题。
		return "资格记录缺失"
	}
	sort.Strings(codes)
	return strings.Join(codes, ",")
}
