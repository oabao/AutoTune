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

	// BestCandidateID 是当前全局最优候选。
	//
	// 只允许被**改进**覆盖，退步组不得覆盖 ——
	// 否则「当前最优」会随最后一次尝试波动，失去意义。
	BestCandidateID string `json:"best_candidate_id,omitempty"`

	StopReason EvolutionStopReason `json:"stop_reason,omitempty"`
	// TaskBudget 是任务级预算池（五级账本的根）。
	//
	// 由 ①-B 独占：其他层只能使用被分配的子池。
	// 若每层都能直接改总账本，「这组花了多少」这个问题就永远答不上来。
	TaskBudget *BudgetPool `json:"-"`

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
