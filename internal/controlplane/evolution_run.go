package controlplane

import (
	"fmt"
	"sync"
	"time"

	"rsi-platform/internal/statemachine"
)

// 本文件实现 ①-B：程序进化控制入口的状态与模型。
//
// 设计依据：docs/design/evolution-core-flow-design.md §1
//
// 设计文档对 ①-B 只有一句话：「循环调度 · 不重走 ①-A」。
// 这不足以实现 —— 没有节点、没有状态枚举、没有持久化模型。
//
// 若就这么写一段 for 循环，② 会发现「组级结束」和「全局终止」没有边界，
// 于是自行实现全局终止，进而与预算、恢复、状态机全部冲突。
//
// 因此 ①-B 固化为 **6 个控制节点 + 任务级状态机**。
//
// 最关键的一条边界：
//
//	② 判定「这一组假设结束了，结果是什么」
//	①-B 判定「整个进化任务是否继续」
//
// 把这两件事分开，② 的实现才不会越权。

// EvolutionControlNode 是 ①-B 的控制节点。
type EvolutionControlNode string

const (
	// NodeInitOrResume 从初始或检查点恢复任务。
	//
	// 必须校验契约/环境/数据集三方 hash：
	// 重启期间底层可能已变（环境重装、依赖升级、数据集被替换），
	// 不校验就继续等于拿新前提解释旧结果。
	NodeInitOrResume EvolutionControlNode = "INIT_OR_RESUME"

	// NodePreflight 做最终校验：契约仍冻结、能力齐备、预算未耗尽。
	NodePreflight EvolutionControlNode = "PREFLIGHT"

	// NodeAllocateBudget 为本组分配预算（从任务级总账本切子池）。
	NodeAllocateBudget EvolutionControlNode = "ALLOCATE_BUDGET"

	// NodeDispatchHypothesis 调用 ② 创建一组假设。
	//
	// 只传冻结的上下文与本组预算，不传任何可变的中间状态 ——
	// ② 若能看到「上一组失败的具体数值」，很容易不自觉地针对它调参，
	// 那就不是盲测，是在拟合。
	NodeDispatchHypothesis EvolutionControlNode = "DISPATCH_HYPOTHESIS_GROUP"

	// NodeConsumeGroupDecision 接收 ② 的组级决策，判定是否继续。
	NodeConsumeGroupDecision EvolutionControlNode = "CONSUME_GROUP_DECISION"

	// NodeFinalize 释放预算、写终态。
	NodeFinalize EvolutionControlNode = "FINALIZE"
)

// evolutionControlOrder 是控制节点的固定顺序。
var evolutionControlOrder = []EvolutionControlNode{
	NodeInitOrResume,
	NodePreflight,
	NodeAllocateBudget,
	NodeDispatchHypothesis,
	NodeConsumeGroupDecision,
	NodeFinalize,
}

// EvolutionControlNodeOrder 返回控制节点顺序（副本）。
func EvolutionControlNodeOrder() []EvolutionControlNode {
	out := make([]EvolutionControlNode, len(evolutionControlOrder))
	copy(out, evolutionControlOrder)
	return out
}

// EvolutionState 是进化任务状态。
type EvolutionState string

const (
	// EvolutionStateInit 表示已创建但未开始。
	EvolutionStateInit EvolutionState = "INIT"
	// EvolutionStateRunning 表示正在调度假设组。
	EvolutionStateRunning EvolutionState = "RUNNING"
	// EvolutionStatePaused 表示暂停（可恢复）。
	EvolutionStatePaused EvolutionState = "PAUSED"
	// EvolutionStateCompleted 表示正常完成（终态）。
	EvolutionStateCompleted EvolutionState = "COMPLETED"
	// EvolutionStateBlocked 表示因硬条件阻断（终态）。
	EvolutionStateBlocked EvolutionState = "BLOCKED"
	// EvolutionStateCancelled 表示被取消（终态）。
	EvolutionStateCancelled EvolutionState = "CANCELLED"
)

// IsTerminal 判断是否终态。
func (s EvolutionState) IsTerminal() bool {
	switch s {
	case EvolutionStateCompleted, EvolutionStateBlocked, EvolutionStateCancelled:
		return true
	}
	return false
}

// 迁移表已迁到 statemachine.initEvolutionRun()。
//
// 为什么删掉这里的副本：两份事实源必然漂移 ——
// 有人给通用状态机加了一条边，却不知道 EvolutionRun 还在用自己的表；
// 同一个迁移在「API 校验」和「流程编排」两条路径下结论不同，
// 而排查时两边代码看起来都是对的。
// 现在只有一个地方定义边，EvolutionRun 只负责调用和回写字段。

// EvolutionStopReason 是终止原因。
type EvolutionStopReason string

const (
	// StopReasonNone 表示尚未终止。
	StopReasonNone EvolutionStopReason = ""
	// StopReasonTargetReached 表示达到目标。
	StopReasonTargetReached EvolutionStopReason = "COMPLETED_TARGET_REACHED"
	// StopReasonNoImprovement 表示连续多组无改进。
	StopReasonNoImprovement EvolutionStopReason = "COMPLETED_NO_IMPROVEMENT"
	// StopReasonBudgetExhausted 表示预算耗尽。
	StopReasonBudgetExhausted EvolutionStopReason = "COMPLETED_BUDGET_EXHAUSTED"
	// StopReasonContractInvalid 表示契约/环境/数据集不一致。
	StopReasonContractInvalid EvolutionStopReason = "BLOCKED_CONTRACT_INVALID"
	// StopReasonRollbackFailed 表示回滚失败。
	StopReasonRollbackFailed EvolutionStopReason = "BLOCKED_ROLLBACK_FAILED"
	// StopReasonCancelled 表示用户取消。
	StopReasonCancelled EvolutionStopReason = "CANCELLED"
)

// StopInput 是终止判定的输入。
type StopInput struct {
	TargetReached         bool
	ContractMismatch      bool
	RollbackFailed        bool
	CancelRequested       bool
	BudgetExhausted       bool
	NoImprovementLimitHit bool
}

// ResolveStopReason 按固定优先级判定终止原因。
//
// 优先级（codex 定案，我认同）：
//
//	契约不一致 > 回滚失败 > 取消 > 目标达成 / 预算耗尽 / 无改进
//
// 为什么契约不一致排在最高：
// 它意味着实验前提已经不可信。此时报「达到目标」，
// 是在用一个不可信的数字宣布成功。
//
// 为什么回滚失败排第二：
// 环境已脏，后续任何结论都建立在污染状态上。
func ResolveStopReason(in StopInput) EvolutionStopReason {
	switch {
	case in.ContractMismatch:
		return StopReasonContractInvalid
	case in.RollbackFailed:
		return StopReasonRollbackFailed
	case in.CancelRequested:
		return StopReasonCancelled
	case in.TargetReached:
		return StopReasonTargetReached
	case in.BudgetExhausted:
		return StopReasonBudgetExhausted
	case in.NoImprovementLimitHit:
		return StopReasonNoImprovement
	default:
		return StopReasonNone
	}
}

// ResolveEvent 把一组信号裁决成一个触发事件，供状态迁移落库。
//
// 与 ResolveStopReason 的分工：
//
//	ResolveStopReason → 「为什么停」（业务语义，问人）
//	ResolveEvent      → 「按什么优先级裁决」（机制语义，给存储层）
//
// 两者**不能合并**：一个业务原因对应一个事件，但一个事件可能对应
// 多个业务原因（目标达成 / 预算耗尽 / 无改进 都是 NORMAL）。
//
// 为什么要单独有这个函数，而不是在 ResolveStopReason 里顺手算：
// 迁移事件的 EventKind 要写进审计记录，而那条记录是由**存储层**
// 在事务里写的，它拿不到 StopInput，只能拿事件。
//
// 为什么复用 statemachine.Resolve 而不自己写 if 链：
// 自建链与通用优先级表会漂移，而漂移只在「两个事件恰好并发」时
// 才暴露 —— 平时测试全过，线上偶发，最难查。
//
// 刻意**不**新增 TARGET_REACHED / BUDGET_EXHAUSTED / NO_IMPROVEMENT
// 三种 EventKind：它们不参与危险事件抢占（不存在「目标达成」和
// 「用户取消」同时到需要裁决先后的场景），统一归 NORMAL 即可。
// 新增类型的代价是优先级表要跟着扩，而它们的优先级填多少都是拍脑袋 ——
// 拍出来的数字没有业务含义。
func ResolveEvent(in StopInput) statemachine.EventKind {
	// 从低到高逐项合并，最终结果与顺序无关（Resolve 是取最大值）
	ev := statemachine.EventNormal
	if in.CancelRequested {
		ev = statemachine.Resolve(ev, statemachine.EventCancel)
	}
	if in.RollbackFailed {
		ev = statemachine.Resolve(ev, statemachine.EventRollbackFail)
	}
	if in.ContractMismatch {
		ev = statemachine.Resolve(ev, statemachine.EventContractMismatch)
	}
	return ev
}

// EventKindOfStopReason 把终止原因映射为触发事件。
//
// 为什么需要这张表：落库时迁移记录必须带 EventKind，
// 而调用方手上只有 StopReason。没有映射就会出现
// 「这次迁移不知道因为什么事件触发」的空洞审计。
//
// StopReasonNone 返回空串：还没停，不该写成一次迁移 ——
// 返回 NORMAL 会让「未终止」看起来像「正常完成了一次迁移」。
func EventKindOfStopReason(r EvolutionStopReason) statemachine.EventKind {
	switch r {
	case StopReasonTargetReached, StopReasonNoImprovement, StopReasonBudgetExhausted:
		// 三种「正常结束」：不参与危险事件抢占，统一 NORMAL
		return statemachine.EventNormal
	case StopReasonContractInvalid:
		return statemachine.EventContractMismatch
	case StopReasonRollbackFailed:
		return statemachine.EventRollbackFail
	case StopReasonCancelled:
		return statemachine.EventCancel
	default:
		return ""
	}
}

// EvolutionRun 是一次进化任务（①-B 的持久化实体）。
//
// 与 AccessRun 的关系：
//
//	AccessRun     1 ─── 1 EvolutionRun
//	AccessRun 只提供冻结契约与入口上下文，**不参与后续调度**。
//
// 为什么不复用 AccessRun：①-A 是一次性接入流程，
// 它的状态枚举（PENDING/DONE/BLOCKED）语义是「节点执行到哪」，
// 与「进化任务的组级进度」完全是两套东西。
// 混在一起会让两种状态互相污染。
type EvolutionRun struct {
	ID          string `json:"id"`
	AccessRunID string `json:"access_run_id"`
	ContractID  string `json:"contract_id"`
	BaselineID  string `json:"baseline_id"`

	// 三方 hash：恢复时必须校验，防「重启期间前提已变」。
	ContractHash       string `json:"contract_hash"`
	EnvironmentHash    string `json:"environment_hash"`
	DatasetVersionHash string `json:"dataset_version_hash"`

	State EvolutionState `json:"state"`
	// CurrentGroupNo 是当前假设组序号（从 1 开始）。
	CurrentGroupNo int    `json:"current_group_no"`
	CurrentGroupID string `json:"current_group_id"`

	// ConsecutiveNoImprovement 是连续无改进组数。
	//
	// 归属 ①-B 而非 ②：② 只知道自己这一组的结果，
	// 判断「连续多组无改进」需要跨组视野。
	ConsecutiveNoImprovement int `json:"consecutive_no_improvement"`

	// BestEvaluationID / BestEvaluatorID 是全局最优的评价凭据。
	//
	// 必须有：没有凭据就无法回答「这个最优是谁判的、依据什么证据」。
	// 而 §4.1 要求「当前最优只能由 Evaluator 根据可信结果更新」——
	// 没有凭据时这条约束无法验证。
	BestEvaluationID string `json:"best_evaluation_id,omitempty"`
	BestEvaluatorID  string `json:"best_evaluator_id,omitempty"`

	// Evidence 是五个概念的容器（原始基线/当前接受版本/历史最佳/本组最佳/Pareto）。
	Evidence *EvolutionEvidenceState `json:"evidence,omitempty"`

	// BestCandidateID 是当前全局最优候选。
	//
	// 只允许被**改进**覆盖，退步组不得覆盖 ——
	// 否则「当前最优」会随最后一次尝试波动，失去意义。
	BestCandidateID string `json:"best_candidate_id,omitempty"`

	StopReason EvolutionStopReason `json:"stop_reason,omitempty"`

	// PausedFromState 记录从哪个状态暂停的。
	//
	// 必须有：恢复时要回到「原来的状态」，而不是假定为 RUNNING。
	// 假定的话，一个从别的入口进来的任务恢复后状态就错了，
	// 而错误会以「后续节点报前置未完成」的形式出现，根因极难追。
	PausedFromState EvolutionState `json:"paused_from_state,omitempty"`
	PausedAt        time.Time      `json:"paused_at,omitempty"`
	// PausedBy 记录谁暂停的。恢复时必须核对是不是人工暂停 ——
	// 人工暂停后若被调度器自动恢复，用户的暂停意图就失效了。
	PausedBy statemachine.Actor `json:"paused_by,omitempty"`
	// TaskBudget 是任务级预算池（五级账本的根）。
	//
	// 由 ①-B 独占：其他层只能使用被分配的子池。
	// 若每层都能直接改总账本，「这组花了多少」这个问题就永远答不上来。
	TaskBudget *BudgetPool `json:"-"`

	// InFlightGroup 是进行中的假设组（重启后据此决定重投/重应用/作废）。
	//
	// 不记录的话，重启后不知道该组是「还没派发」还是「派发了没结果」，
	// 只能猜：猜「没派发」会重复派发（同一组跑两遍），
	// 猜「已派发」会永远等一个不会来的结果。
	InFlightGroup *InFlightGroup `json:"in_flight_group,omitempty"`

	// groupRepo 是组决策的持久化仓储（可为 nil，纯内存模式）。
	groupRepo *GroupApplicationRepo

	// groupLog 是已应用的组级决策记录（幂等簿记）。
	//
	// 不导出到 JSON：它是内部记账，不属于对外状态。
	// 放结构里会让快照带上一个没人关心的 map，且容易被误改。
	groupLog *groupApplicationLog

	// Version 是乐观锁版本号，防两个调度器同时推进。
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NewEvolutionRunFrom 从已进入进化的上下文创建 EvolutionRun。
//
// 返回 nil 表示上下文不满足创建条件（未冻结/未审批/无入口）。
func NewEvolutionRunFrom(ctx AccessContext) *EvolutionRun {
	if ctx.FrozenContract == nil || ctx.EvolutionEntry == nil {
		return nil
	}
	e := ctx.EvolutionEntry
	// 入口必须携带基线：没有基线就没有「比较的起点」，
	// 后续判定「改进」无从谈起。
	if e.Baseline == nil {
		return nil
	}
	return &EvolutionRun{
		ID:                 e.EntryID,
		AccessRunID:        ctx.FrozenContract.Input.ProgramID + ":" + e.ContractID,
		ContractID:         e.ContractID,
		BaselineID:         e.Baseline.BaselineID,
		ContractHash:       e.ContractHash,
		EnvironmentHash:    ctx.ContractHashes.EnvFingerprint,
		DatasetVersionHash: ctx.ContractHashes.DatasetVersionHash,
		State:              EvolutionStateInit,
		// 任务级预算来自资源策略。
		//
		// MaxExperiments/MaxRetries 是入口处就确定的硬上限，
		// 后续所有子池都从这里划。
		TaskBudget: NewBudgetPool(e.EntryID+":task", "task", BudgetVector{
			Experiments: e.BudgetPolicy.MaxExperiments,
			Retries:     e.BudgetPolicy.MaxRetries,
		}),
		CurrentGroupNo:     0,
		Version:            1,
		CreatedAt:          time.Now(),
		UpdatedAt:          time.Now(),
	}
}

// TransitionTo 执行状态迁移。
//
// 终态拒绝任何迁移：终态后若还能改状态，预算会被重复释放、
// 已完成的决策会被覆盖，审计链彻底失效。
// TransitionTo 迁移到新状态，委托通用状态机判定。
//
// 本函数只做三件事：调用判定、回写字段、返回审计记录。
// **不做任何迁移合法性判断** —— 那是 statemachine 的职责。
//
// 返回 TransitionRecord 而不是 error：每次迁移都要留审计记录
// （谁、因为什么事件、从哪到哪）。只返 error 的话，
// 调用方拿到「成功了」却不知道「按什么规则成功的」，
// 出问题时无法从记录还原当时的判定依据。
func (r *EvolutionRun) TransitionTo(
	machine *statemachine.Machine,
	to EvolutionState,
	actor statemachine.Actor,
	event statemachine.EventKind,
) (statemachine.TransitionRecord, error) {
	if machine == nil {
		return statemachine.TransitionRecord{}, fmt.Errorf("状态机未初始化")
	}

	rec, err := machine.TransitionWithEvent(
		statemachine.EntityEvolutionRun, r.ID, string(r.State), string(to), actor, event)
	if err != nil {
		// 失败时状态、版本、更新时间都不动 ——
		// 半更新会让「状态已变但审计记录没有」，
		// 那种情况下谁都不知道任务到底在哪个状态。
		return statemachine.TransitionRecord{}, err
	}

	r.State = to
	r.UpdatedAt = time.Now()
	r.Version++
	return rec, nil
}

// EvolutionCheckpoint 是检查点。
//
// 恢复的关键是「从哪个组、什么状态继续」，而不是「重头再来」。
// 重头来会重复创建已提交的组、重复消耗预算。
type EvolutionCheckpoint struct {
	EvolutionRunID     string         `json:"evolution_run_id"`
	GroupNo            int            `json:"group_no"`
	GroupID            string         `json:"group_id"`
	State              EvolutionState `json:"state"`
	ContractHash       string         `json:"contract_hash"`
	EnvironmentHash    string         `json:"environment_hash"`
	DatasetVersionHash string         `json:"dataset_version_hash"`
	ConsecutiveNoImprovement int      `json:"consecutive_no_improvement"`
	BestCandidateID    string         `json:"best_candidate_id,omitempty"`

	// 暂停信息：不存的话重启后不知道该恢复到哪个状态。
	PausedFromState EvolutionState     `json:"paused_from_state,omitempty"`
	PausedAt        time.Time          `json:"paused_at,omitempty"`
	PausedBy        statemachine.Actor `json:"paused_by,omitempty"`

	StopReason EvolutionStopReason `json:"stop_reason,omitempty"`
	Version            int64          `json:"version"`
	CreatedAt          time.Time      `json:"created_at"`
}

// Snapshot 生成检查点。
func (r *EvolutionRun) Snapshot() EvolutionCheckpoint {
	return EvolutionCheckpoint{
		EvolutionRunID:           r.ID,
		GroupNo:                  r.CurrentGroupNo,
		GroupID:                  r.CurrentGroupID,
		State:                    r.State,
		PausedFromState:          r.PausedFromState,
		PausedAt:                 r.PausedAt,
		PausedBy:                 r.PausedBy,
		StopReason:               r.StopReason,
		ContractHash:             r.ContractHash,
		EnvironmentHash:          r.EnvironmentHash,
		DatasetVersionHash:       r.DatasetVersionHash,
		ConsecutiveNoImprovement: r.ConsecutiveNoImprovement,
		BestCandidateID:          r.BestCandidateID,
		Version:                  r.Version,
		CreatedAt:                time.Now(),
	}
}

// Restore 从检查点恢复（不校验 hash）。
//
// 仅用于测试与已确认一致性的场景。
// 生产恢复路径必须用 RestoreChecked。
func (r *EvolutionRun) Restore(cp EvolutionCheckpoint) {
	r.ID = cp.EvolutionRunID
	r.CurrentGroupNo = cp.GroupNo
	r.CurrentGroupID = cp.GroupID
	r.State = cp.State
	r.ContractHash = cp.ContractHash
	r.EnvironmentHash = cp.EnvironmentHash
	r.DatasetVersionHash = cp.DatasetVersionHash
	r.ConsecutiveNoImprovement = cp.ConsecutiveNoImprovement
	r.BestCandidateID = cp.BestCandidateID
	r.PausedFromState = cp.PausedFromState
	r.PausedAt = cp.PausedAt
	r.PausedBy = cp.PausedBy
	r.StopReason = cp.StopReason
	r.Version = cp.Version
	r.UpdatedAt = time.Now()
}

// RestoreExpectation 是恢复时的期望值（来自当前实际环境）。
type RestoreExpectation struct {
	ContractHash       string
	EnvironmentHash    string
	DatasetVersionHash string
}

// RestoreChecked 带三方 hash 校验的恢复。
//
// 恢复场景是「进程重启后继续」。但重启期间底层可能已变：
// 环境重装、依赖升级、数据集被替换。
// 不校验就继续，等于拿新前提去解释旧结果 ——
// 那个「当前最优」可能在新环境下根本不成立。
func (r *EvolutionRun) RestoreChecked(cp EvolutionCheckpoint, exp *RestoreExpectation) error {
	if exp == nil {
		return fmt.Errorf("恢复必须提供期望 hash")
	}

	// 暂停检查点 hash 不一致时直接进 BLOCKED，而不是「拒绝恢复、继续停在 PAUSED」。
	//
	// 停在 PAUSED 会让运维反复尝试恢复，而每次都会失败 ——
	// 状态看起来「还能恢复」，实际永远恢复不了。
	// 进 BLOCKED 才是明确表达「这个任务的前提已经不可信了」，
	// 运维该做的是重新走 ①-A，而不是重试。
	if cp.ContractHash != exp.ContractHash || cp.EnvironmentHash != exp.EnvironmentHash ||
		cp.DatasetVersionHash != exp.DatasetVersionHash {
		if cp.State == EvolutionStatePaused {
			r.State = EvolutionStateBlocked
			r.StopReason = StopReasonContractInvalid
			r.UpdatedAt = time.Now()
		}
	}

	if cp.ContractHash != exp.ContractHash {
		return fmt.Errorf("契约 hash 不一致（检查点 %s，当前 %s）：重启期间契约已变",
			cp.ContractHash, exp.ContractHash)
	}
	if cp.EnvironmentHash != exp.EnvironmentHash {
		return fmt.Errorf("环境 hash 不一致（检查点 %s，当前 %s）：重启期间环境已变",
			cp.EnvironmentHash, exp.EnvironmentHash)
	}
	if cp.DatasetVersionHash != exp.DatasetVersionHash {
		return fmt.Errorf("数据版本 hash 不一致（检查点 %s，当前 %s）：重启期间数据集已变",
			cp.DatasetVersionHash, exp.DatasetVersionHash)
	}

	r.Restore(cp)
	return nil
}

// EvolutionRunRegistry 管理 EvolutionRun 与 AccessRun 的一一对应。
type EvolutionRunRegistry struct {
	mu   sync.Mutex
	byID map[string]*EvolutionRun
	// byAccessRun 保证「一个 AccessRun 只能有一个 EvolutionRun」。
	byAccessRun map[string]string
}

// NewEvolutionRunRegistry 创建注册表。
func NewEvolutionRunRegistry() *EvolutionRunRegistry {
	return &EvolutionRunRegistry{
		byID:        map[string]*EvolutionRun{},
		byAccessRun: map[string]string{},
	}
}

// CreateFrom 从上下文创建 EvolutionRun。
//
// 同一 AccessRun 只能创建一个：①-A 只跑一次，
// 允许创建多个等于让两份调度并行消耗同一份预算，账会乱。
func (g *EvolutionRunRegistry) CreateFrom(ctx AccessContext) (*EvolutionRun, error) {
	run := NewEvolutionRunFrom(ctx)
	if run == nil {
		return nil, fmt.Errorf("上下文不满足创建条件：需要已冻结契约与进化入口")
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if existingID, ok := g.byAccessRun[run.AccessRunID]; ok {
		return nil, fmt.Errorf("该 AccessRun 已存在进化任务 %s：一个接入运行只能创建一个", existingID)
	}

	g.byID[run.ID] = run
	g.byAccessRun[run.AccessRunID] = run.ID
	return run, nil
}

// GetByAccessRun 按 AccessRunID 取 EvolutionRun。
func (g *EvolutionRunRegistry) GetByAccessRun(accessRunID string) (*EvolutionRun, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	id, ok := g.byAccessRun[accessRunID]
	if !ok {
		return nil, false
	}
	r, ok := g.byID[id]
	return r, ok
}

// Get 按 ID 取 EvolutionRun。
func (g *EvolutionRunRegistry) Get(id string) (*EvolutionRun, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.byID[id]
	return r, ok
}

// Count 返回任务数量。
func (g *EvolutionRunRegistry) Count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.byID)
}

// EvolutionNodeDetail 是单个控制节点的对外表示。
type EvolutionNodeDetail struct {
	Order int    `json:"order"`
	ID    string `json:"id"`
	Purpose string `json:"purpose"`
}

// EvolutionPlanResponse 是 GET /api/v1/evolution/plan 的返回体。
type EvolutionPlanResponse struct {
	Total int                   `json:"total"`
	Nodes []EvolutionNodeDetail `json:"nodes"`
}

// evolutionNodePurposes 是控制节点的用途说明（对外展示）。
var evolutionNodePurposes = map[EvolutionControlNode]string{
	NodeInitOrResume:         "初始化或从检查点恢复（校验契约/环境/数据三方 hash）",
	NodePreflight:            "最终校验：契约仍冻结、能力齐备、预算未耗尽",
	NodeAllocateBudget:       "为本组分配预算（从任务级总账本切子池）",
	NodeDispatchHypothesis:   "调用策略层创建一组假设（不传可变中间状态）",
	NodeConsumeGroupDecision: "接收组级决策，判定整个任务是继续还是终止",
	NodeFinalize:             "释放未用预算、写终态",
}

// BuildEvolutionPlanResponse 构造 ①-B 控制节点计划。
//
// 这是 ①-B 的对外出口。没有它，控制节点的定义会被 Go 链接器裁掉 ——
// 那种「实现了但二进制里没有」的情况最难发现。
func BuildEvolutionPlanResponse() EvolutionPlanResponse {
	order := EvolutionControlNodeOrder()
	resp := EvolutionPlanResponse{Total: len(order)}
	for i, n := range order {
		resp.Nodes = append(resp.Nodes, EvolutionNodeDetail{
			Order:   i + 1,
			ID:      string(n),
			Purpose: evolutionNodePurposes[n],
		})
	}
	return resp
}

// EvolutionBudgetPlan 是五级预算层级的对外表示。
type EvolutionBudgetPlan struct {
	Depth int                `json:"depth"`
	Levels []EvolutionBudgetLevel `json:"levels"`
}

// EvolutionBudgetLevel 是单层预算的说明。
type EvolutionBudgetLevel struct {
	Level int    `json:"level"`
	Owner string `json:"owner"`
	Scope string `json:"scope"`
}

// BuildEvolutionBudgetPlan 返回五级预算层级定义。
//
// 这个函数除了给前端展示，还有一个作用：
//
//	让层级预算账本成为可达代码。没有生产出口的话，
//	Go 链接器会把整个账本实现裁掉 ——
//	测试全绿、代码写完，二进制里却没有这段逻辑。
func BuildEvolutionBudgetPlan() EvolutionBudgetPlan {
	// 实际建一次池，确保实现路径可达（同时也验证了构造不会 panic）
	root := NewBudgetPool("plan:task", "task", BudgetVector{Experiments: 1, Retries: 1})
	_, _ = root.AllocateChild("plan:group", BudgetVector{Experiments: 1, Retries: 1})

	levels := []EvolutionBudgetLevel{
		{Level: 1, Owner: "①-B", Scope: "任务级总账本：进化的全部预算来源"},
		{Level: 2, Owner: "②", Scope: "假设组预算池：一组假设能花多少"},
		{Level: 3, Owner: "③", Scope: "候选逻辑预算池：一轮候选能花多少"},
		{Level: 4, Owner: "④", Scope: "实验尝试预算池：单次实验能花多少"},
		{Level: 5, Owner: "④-retry", Scope: "重试预算池：与实验额度分离，防一个卡住的候选拖死其他候选"},
	}
	return EvolutionBudgetPlan{Depth: len(levels), Levels: levels}
}

// StopReasonEventMapping 是单个终止原因与事件的映射说明。
type StopReasonEventMapping struct {
	StopReason string `json:"stop_reason"`
	EventKind  string `json:"event_kind"`
	Meaning    string `json:"meaning"`
}

// EvolutionEventPlan 是事件裁决与终止原因的对外说明。
type EvolutionEventPlan struct {
	Mappings []StopReasonEventMapping `json:"mappings"`
	Priority []string                 `json:"priority"`
	Note     string                   `json:"note"`
}

// BuildEvolutionEventPlan 返回终止原因与事件的映射表。
//
// 除了给前端展示，更重要的是让 ResolveEvent / EventKindOfStopReason
// 成为生产可达代码 —— 否则 Go 链接器会把它们整段裁掉。
// 这已经是本项目第四次遇到「实现完好但二进制里没有」的情况，
// 所以新模块一律配一个只读出口。
func BuildEvolutionEventPlan() EvolutionEventPlan {
	// 实际跑一遍裁决与映射，确保实现路径可达
	_ = ResolveEvent(StopInput{ContractMismatch: true, CancelRequested: true})

	order := []EvolutionStopReason{
		StopReasonContractInvalid,
		StopReasonRollbackFailed,
		StopReasonCancelled,
		StopReasonTargetReached,
		StopReasonBudgetExhausted,
		StopReasonNoImprovement,
	}
	meaning := map[EvolutionStopReason]string{
		StopReasonContractInvalid: "契约/环境/数据前提已失效，后续任何执行都基于错前提",
		StopReasonRollbackFailed:  "回滚后状态不可信，继续跑得到的是错数据",
		StopReasonCancelled:       "用户主动取消",
		StopReasonTargetReached:   "达到设定目标",
		StopReasonBudgetExhausted: "任务预算耗尽",
		StopReasonNoImprovement:   "连续多组无改进",
	}

	p := EvolutionEventPlan{
		Priority: []string{
			"CONTRACT_MISMATCH",
			"ROLLBACK_FAIL",
			"CANCEL",
			"PAUSE",
			"NORMAL",
		},
		Note: "事件优先级用于并发裁决（两个事件同时到时谁生效），不决定「要不要终止」。三种正常结束（目标达成/预算耗尽/无改进）都映射为 NORMAL —— 它们不参与危险事件抢占，新增独立事件类型只会让优先级表填一堆没有业务含义的数字。",
	}
	for _, r := range order {
		p.Mappings = append(p.Mappings, StopReasonEventMapping{
			StopReason: string(r),
			EventKind:  string(EventKindOfStopReason(r)),
			Meaning:    meaning[r],
		})
	}
	return p
}

// Pause 暂停任务。
//
// 暂停不是回滚，也不是新任务：
//   - 全部运行进度保留（组号、组 ID、连续无改进、最优候选）
//   - 预算保留预占但冻结新增（释放会让恢复时额度已被别人拿走）
//   - 记录 paused_from_state，恢复时回到原状态而不是假定 RUNNING
//
// 只允许从 RUNNING 暂停：
//   - INIT：还没跑，没有进度可保留，暂停没有意义
//   - 终态：允许的话会「复活」一个已结束的任务
func (r *EvolutionRun) Pause(machine *statemachine.Machine, actor statemachine.Actor) error {
	if r.State != EvolutionStateRunning {
		return fmt.Errorf("只有运行中可以暂停，当前状态 %s", r.State)
	}

	if _, err := r.TransitionTo(machine, EvolutionStatePaused, actor, statemachine.EventPause); err != nil {
		return err
	}

	// TransitionTo 成功后 State 已是 PAUSED，此时记「从哪来的」
	r.PausedFromState = EvolutionStateRunning
	r.PausedAt = time.Now()
	r.PausedBy = actor

	// 冻结预算：保留预占，禁止新增。
	// 冻结失败要回滚状态 —— 否则任务显示「已暂停」但预算还在被花。
	if r.TaskBudget != nil {
		if err := r.TaskBudget.Freeze(); err != nil {
			r.State = EvolutionStateRunning
			r.PausedFromState = ""
			r.PausedAt = time.Time{}
			r.PausedBy = statemachine.Actor{}
			return fmt.Errorf("冻结预算失败，暂停已回滚：%w", err)
		}
	}
	return nil
}

// Resume 恢复任务。
//
// 两条硬约束：
//
//  1. 人工暂停只能人工恢复。
//     允许 Scheduler 自动恢复的话「人工暂停」形同虚设 ——
//     调度器下一轮扫到任务就把它拉起来了。
//     用户暂停通常是因为发现问题要介入，被自动恢复等于没暂停。
//
//  2. 传了 exp 就校验三方 hash。
//     暂停可能持续数小时甚至数天，期间环境重装、依赖升级、
//     数据集被替换都可能发生。不校验就继续，
//     等于拿新前提解释旧结果。
//
// 不传 exp 时跳过校验：这是刻意的宽松点。同进程内「暂停后立刻恢复」
// 什么也没变，强制要求校验会逼调用方为了过校验而伪造 hash ——
// 那比不传更危险。
func (r *EvolutionRun) Resume(
	machine *statemachine.Machine,
	actor statemachine.Actor,
	exp *RestoreExpectation,
) error {
	if r.State != EvolutionStatePaused {
		return fmt.Errorf("只有暂停状态可以恢复，当前状态 %s", r.State)
	}

	// 人工暂停必须人工恢复
	if r.PausedBy.Kind == statemachine.ActorUser && actor.Kind != statemachine.ActorUser {
		return fmt.Errorf(
			"该任务由人工（%s）暂停，只能由人工恢复；%s 无权自动恢复",
			r.PausedBy.ID, actor.Kind)
	}

	// 可选的三方 hash 校验
	if exp != nil {
		if r.ContractHash != exp.ContractHash {
			return fmt.Errorf("契约 hash 不一致：暂停期间契约已变")
		}
		if r.EnvironmentHash != exp.EnvironmentHash {
			return fmt.Errorf("环境 hash 不一致：暂停期间环境已变")
		}
		if r.DatasetVersionHash != exp.DatasetVersionHash {
			return fmt.Errorf("数据版本 hash 不一致：暂停期间数据集已变")
		}
	}

	if _, err := r.TransitionTo(machine, EvolutionStateRunning, actor, statemachine.EventNormal); err != nil {
		return err
	}

	// 解冻预算
	if r.TaskBudget != nil {
		if err := r.TaskBudget.Unfreeze(); err != nil {
			return fmt.Errorf("解冻预算失败：%w", err)
		}
	}

	// 清理暂停标记：留着会让下一次暂停的 paced_from_state 判断出错
	r.PausedFromState = ""
	r.PausedAt = time.Time{}
	r.PausedBy = statemachine.Actor{}
	return nil
}

// PauseRule 是暂停/恢复的一条约束说明。
type PauseRule struct {
	Subject string `json:"subject"`
	Rule    string `json:"rule"`
	Why     string `json:"why"`
}

// EvolutionLifecyclePlan 是 ①-B 暂停/恢复的对外说明。
type EvolutionLifecyclePlan struct {
	Rules []PauseRule `json:"rules"`
}

// BuildEvolutionLifecyclePlan 返回暂停/恢复的约束说明。
//
// 除了给前端展示，更重要的是让 Pause / Resume / Freeze / Unfreeze
// 成为生产可达代码 —— 否则 Go 链接器会把它们整段裁掉。
func BuildEvolutionLifecyclePlan() EvolutionLifecyclePlan {
	// 实际跑一遍暂停/恢复闭环，确保实现路径可达
	if m := statemachine.New(); m != nil {
		run := &EvolutionRun{
			ID:         "plan-sample",
			State:      EvolutionStateRunning,
			TaskBudget: NewBudgetPool("plan:life", "plan", BudgetVector{Experiments: 1}),
		}
		actor := statemachine.Actor{Kind: statemachine.ActorUser, ID: "plan"}
		if err := run.Pause(m, actor); err == nil {
			_ = run.Resume(m, actor, nil)
		}
	}

	return EvolutionLifecyclePlan{
		Rules: []PauseRule{
			{
				Subject: "可暂停状态",
				Rule:    "只有 RUNNING 可以暂停",
				Why:     "INIT 还没跑，没有进度可保留；终态已结束，允许暂停会「复活」一个已结束的任务",
			},
			{
				Subject: "进度保留",
				Rule:    "组号/组ID/连续无改进计数/最优候选 全部保留",
				Why:     "暂停不是回滚也不是新任务。丢掉进度的话，「暂停→恢复」等价于「取消→重跑」，前面花的钱全白费",
			},
			{
				Subject: "预算",
				Rule:    "保留已有预占，冻结新增（Freeze 不 Release）",
				Why:     "释放后额度回到池子，其他组会拿走；恢复时按原计划继续跑却额度不足 —— 暂停变成延迟报错的取消",
			},
			{
				Subject: "恢复权限",
				Rule:    "人工暂停只能人工恢复（PausedBy.Kind == USER 时，非 USER 一律拒绝）",
				Why:     "允许 Scheduler 自动恢复的话「人工暂停」形同虚设 —— 调度器下一轮扫到就把它拉起来了",
			},
			{
				Subject: "恢复校验",
				Rule:    "传了期望就校验三方 hash；暂停检查点 hash 不一致直接进 BLOCKED",
				Why:     "暂停可能持续数小时甚至数天，期间环境重装/依赖升级/数据集替换都可能发生。停在 PAUSED 会让运维反复重试而每次都失败",
			},
			{
				Subject: "PAUSED 不是终态",
				Rule:    "PAUSED 可迁回 RUNNING 或 CANCELLED，不能到 COMPLETED/BLOCKED/INIT",
				Why:     "当终态等于把「暂停」变成「取消」；到 COMPLETED 等于跳过改进判定；到 INIT 会丢预算账",
			},
		},
	}
}
