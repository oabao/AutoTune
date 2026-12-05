package controlplane

// 本文件实现 ①-B 与 ② 之间的组级协议。
//
// 设计依据：docs/design/evolution-core-flow-design.md §4、§7.4
//
// 边界必须清楚：
//
//	② 判定「这一组假设结束了，结果是什么」
//	①-B 判定「整个进化任务是否继续」
//
// 如果 ② 也去判定全局终止（比如它觉得「连续几组没改进」就自己停了），
// 就会出现两套终止逻辑：预算账本按一套结算、状态机按另一套走，
// 最终账目对不上，而且没人知道是哪一层停的。

// HypothesisGroupDecision 是 ② 对一组假设的结论。
type HypothesisGroupDecision string

const (
	// GroupConfirmed 表示本组至少有 1 个候选被接受（有改进）。
	GroupConfirmed HypothesisGroupDecision = "CONFIRMED"
	// GroupRejected 表示本组所有候选都跑完且全部退化。
	//
	// 条件是严格的：必须「跑完 + 全退化」。
	// 少一条都会把「还没跑完」误判成「这组不行」。
	GroupRejected HypothesisGroupDecision = "REJECTED"
	// GroupInconclusive 表示结果不确定（数据不足/噪声大）。
	//
	// 与 REJECTED 的区别至关重要：
	//
	//	REJECTED：确实试过了，都不行 → 计入「连续无改进」
	//	INCONCLUSIVE：说不清 → **不计入失败计数**
	//
	// 混为一谈的后果：环境抖动导致的无效实验被当成「这个方向没戏」，
	// 几十组之后系统认为程序无优化空间，
	// 而实际上**一次都没真正试成**。
	GroupInconclusive HypothesisGroupDecision = "INCONCLUSIVE"
	// GroupVoid 表示本组因基础设施/依赖问题作废。
	//
	// 与「假设被证伪」完全不同的语义：
	// 一次机器故障不该让一个本来正确的方向被永久放弃。
	GroupVoid HypothesisGroupDecision = "VOID"
)

// GroupContinuationRequest 是 ② 对「要不要再来一组」的建议。
type GroupContinuationRequest string

const (
	// RequestNextGroup 建议继续。
	RequestNextGroup GroupContinuationRequest = "NEXT_GROUP"
	// RequestStop 建议停止。
	//
	// 这只是**建议**：最终终止由 ①-B 判定。
	// 若 ② 能直接终止，它就绕过了预算清算与状态机。
	RequestStop GroupContinuationRequest = "STOP"
)

// HypothesisGroupResult 是一组假设的完整结果。
type HypothesisGroupResult struct {
	GroupID string `json:"group_id"`
	// Decision 是 ② 给出的结论。
	Decision HypothesisGroupDecision `json:"decision"`

	CandidateCount int `json:"candidate_count"`
	CompletedCount int `json:"completed_count"`
	AcceptedCount  int `json:"accepted_count"`
	RegressionCount int `json:"regression_count"`
	InconclusiveCount int `json:"inconclusive_count"`

	// InfrastructureFault 表示本组因基础设施故障作废。
	InfrastructureFault bool `json:"infrastructure_fault,omitempty"`
	// DependencySaturated 表示依赖饱和导致本组作废。
	DependencySaturated bool `json:"dependency_saturated,omitempty"`

	// BestCandidateID 是本组最优候选（可能为空）。
	BestCandidateID string `json:"best_candidate_id,omitempty"`
	// ParetoCandidateIDs 是本组 Pareto 前沿上的候选。
	ParetoCandidateIDs []string `json:"pareto_candidate_ids,omitempty"`

	ContinuationRequest GroupContinuationRequest `json:"continuation_request,omitempty"`
}

// DecideGroup 由统计数字推导组级结论。
//
// 优先级：VOID > CONFIRMED > INCONCLUSIVE > REJECTED
//
// 为什么 VOID 最优先：基础设施故障时，
// 无论跑了多少、接受了多少，结论都不可信 ——
// 那批数据是在有问题的环境里采的。
//
// 为什么 CONFIRMED 优先于 INCONCLUSIVE：
// 只要有一个候选确实改进了，这个事实就成立，
// 不因为其他候选不确定而动摇。
func DecideGroup(res HypothesisGroupResult) HypothesisGroupDecision {
	// 故障优先
	if res.InfrastructureFault || res.DependencySaturated {
		return GroupVoid
	}

	// 有接受 → 确认
	if res.AcceptedCount >= 1 {
		return GroupConfirmed
	}

	// 有不确定 → 不做判断
	if res.InconclusiveCount > 0 {
		return GroupInconclusive
	}

	// 全部跑完且全部退化 → 拒绝
	if res.CandidateCount > 0 &&
		res.CompletedCount == res.CandidateCount &&
		res.RegressionCount == res.CandidateCount {
		return GroupRejected
	}

	// 其余情况（如没跑完、跑完但既非接受也非退化）
	// 都归为「不确定」而不是「拒绝」——
	// 拒绝是一个强断言，需要完整证据支撑。
	return GroupInconclusive
}

// appliedGroups 记录已应用的组 ID（幂等用）。
//
// 为什么不放在 EvolutionRun 结构里导出的字段：
// 它是内部簿记，不属于对外状态。放在结构里会让
// JSON 快照带上一个没人关心的 map，且容易被误改。
type groupApplicationLog struct {
	applied map[string]bool
}

// getGroupLog 取（或懒创建）run 的组应用记录。
func (r *EvolutionRun) getGroupLog() *groupApplicationLog {
	if r.groupLog == nil {
		r.groupLog = &groupApplicationLog{applied: map[string]bool{}}
	}
	return r.groupLog
}

// applyGroupDecision 把组级决策应用到 EvolutionRun。
//
// 幂等：同一个 GroupID 重复应用只生效一次。
// 消息重投、重试、并发消费都可能让同一份决策被处理两次；
// 不做幂等的话，连续无改进计数会被 +2，最优候选可能被回退。
func applyGroupDecision(run *EvolutionRun, res HypothesisGroupResult) {
	if run == nil || res.GroupID == "" {
		return
	}

	log := run.getGroupLog()
	if log.applied[res.GroupID] {
		return
	}
	log.applied[res.GroupID] = true

	// 先记录本组证据（含退步组）。
	//
	// 放在计数之前：即使后面的 switch 出现意外，
	// 本组结果也已留痕 —— 而「没留痕」会导致
	// 下一组不知道这个方向试过，再试一遍。
	run.recordGroupEvidence(res)

	switch res.Decision {
	case GroupConfirmed:
		// 有改进：清零连续无改进计数
		run.ConsecutiveNoImprovement = 0
		// **不更新 BestCandidateID**。
		//
		// §4.1：「当前最优只能由 Evaluator 根据可信结果更新」。
		// 这里曾被写成直接赋值 res.BestCandidateID —— 意味着
		// 任何调用方（③、④、甚至一个 bug）都能改全局最优，
		// 且无法回溯「这个最优是谁判的、依据什么证据」。
		//
		// 推进全局最优的唯一入口是 ApplyEvaluatorDecision。
		// 本函数只负责「计数」与「记录」，不负责「认证」。

	case GroupRejected:
		// 确实试过且全不行：计入连续无改进
		run.ConsecutiveNoImprovement++

	case GroupInconclusive:
		// 结果不确定：不计入。
		//
		// 若计进去，环境抖动会导致系统提前放弃 ——
		// 而程序可能还有巨大优化空间。

	case GroupVoid:
		// 基础设施故障：完全不计入，也不碰最优候选。
		// 一次机器故障不该让一个正确方向被永久放弃。
	}

	// 注意：非 CONFIRMED 组一律不允许更新 BestCandidateID。
	// 「当前最优」必须单调改进，允许退步组覆盖会让它随最后一次尝试波动，
	// 而且最终交付的「最优」可能比基线还差。
}

// GroupContext 是 ①-B 判定「是否继续」时能看到的外部状态。
type GroupContext struct {
	// ContractMismatch 表示契约/环境/数据不一致。
	ContractMismatch bool
	// RollbackFailed 表示回滚失败。
	RollbackFailed bool
	// CancelRequested 表示用户请求取消。
	CancelRequested bool
	// TaskBudgetAvailable 表示任务级预算仍有余量。
	TaskBudgetAvailable bool
	// NoImprovementLimitHit 表示连续无改进已达上限。
	NoImprovementLimitHit bool
}

// ResolveGroupContinuation 判定「整个进化任务是否继续」。
//
// 返回 StopReasonNone 表示继续下一组；否则返回终止原因。
//
// 这是 ①-B 独有的判定权。② 只能通过 ContinuationRequest 建议，
// 不能直接终止 —— 否则它会绕过预算清算与状态机。
func ResolveGroupContinuation(run *EvolutionRun, res HypothesisGroupResult, gc GroupContext) EvolutionStopReason {
	// 优先级：契约不一致 > 回滚失败 > 取消 > ② 建议停止 > 预算 > 无改进
	//
	// ② 的 STOP 建议排在「取消」之后、「预算」之前：
	// 它是业务判断（方向穷尽），比资源耗尽的语义更强，
	// 但绝不能压过安全相关的终止原因。
	if gc.ContractMismatch {
		return StopReasonContractInvalid
	}
	if gc.RollbackFailed {
		return StopReasonRollbackFailed
	}
	if gc.CancelRequested {
		return StopReasonCancelled
	}

	// ② 建议停止：视为「方向已穷尽」的正常完成
	if res.ContinuationRequest == RequestStop {
		return StopReasonTargetReached
	}

	if !gc.TaskBudgetAvailable {
		return StopReasonBudgetExhausted
	}
	if gc.NoImprovementLimitHit {
		return StopReasonNoImprovement
	}

	return StopReasonNone
}

// ReleaseBudgets 释放任务级全部预算。
//
// 终止时必须调用：不释放的话，那份额度会永久悬空 ——
// 重启后新任务拿不到，而老任务已经不在了，没人会去释放它。
func (r *EvolutionRun) ReleaseBudgets() {
	if r == nil || r.TaskBudget == nil {
		return
	}
	r.TaskBudget.ReleaseAll()
}

// BudgetAvailable 判断任务级预算是否还有余量。
func (r *EvolutionRun) BudgetAvailable() bool {
	if r == nil || r.TaskBudget == nil {
		return false
	}
	avail := r.TaskBudget.Available()
	return avail.Experiments > 0 || avail.Retries > 0
}

// GroupDecisionOption 是组级结论的对外说明。
type GroupDecisionOption struct {
	Decision string `json:"decision"`
	Meaning  string `json:"meaning"`
	// CountsAsNoImprovement 表示该结论是否计入「连续无改进」。
	//
	// 这个字段必须对外可见：运维看到「连续 5 组无改进」时，
	// 需要能确认这里没有把 VOID/INCONCLUSIVE 算进去。
	CountsAsNoImprovement bool `json:"counts_as_no_improvement"`
}

// GroupDecisionProtocol 是组级协议说明。
type GroupDecisionProtocol struct {
	Decisions []GroupDecisionOption `json:"decisions"`
	// ContinuationKinds 是 ② 可以发的建议类型。
	ContinuationKinds []string `json:"continuation_kinds"`
	// Boundary 说明 ② 与 ①-B 的职责边界。
	Boundary string `json:"boundary"`
}

// BuildGroupDecisionProtocol 返回组级协议说明。
//
// 除了给前端展示，更重要的是让 DecideGroup / ResolveGroupContinuation
// 成为可达代码 —— 否则整段实现会被 Go 链接器裁掉。
func BuildGroupDecisionProtocol() GroupDecisionProtocol {
	// 实际调用一次，确保核心判定逻辑可达
	_ = DecideGroup(HypothesisGroupResult{
		GroupID: "sample", CandidateCount: 1, CompletedCount: 1,
		AcceptedCount: 1, ContinuationRequest: RequestNextGroup,
	})
	_ = ResolveGroupContinuation(&EvolutionRun{}, HypothesisGroupResult{
		GroupID: "sample", Decision: GroupConfirmed,
	}, GroupContext{TaskBudgetAvailable: true})

	return GroupDecisionProtocol{
		Decisions: []GroupDecisionOption{
			{Decision: string(GroupConfirmed), Meaning: "本组至少 1 个候选被接受（有改进）", CountsAsNoImprovement: false},
			{Decision: string(GroupRejected), Meaning: "本组候选全部跑完且全部退化", CountsAsNoImprovement: true},
			{Decision: string(GroupInconclusive), Meaning: "结果不确定（数据不足/噪声大），不计入无改进", CountsAsNoImprovement: false},
			{Decision: string(GroupVoid), Meaning: "基础设施故障或依赖饱和，本组作废，不计入无改进", CountsAsNoImprovement: false},
		},
		ContinuationKinds: []string{string(RequestNextGroup), string(RequestStop)},
		Boundary: "② 判定「这一组假设结束了、结果是什么」；①-B 判定「整个进化任务是否继续」。② 的 STOP 只是建议，终止与预算清算由 ①-B 完成。",
	}
}
