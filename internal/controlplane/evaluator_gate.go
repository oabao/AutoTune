package controlplane

import (
	"errors"
	"fmt"
)

// 本文件实现 ② 的节点 10-14 与 Evaluator 门禁。
//
// 节点 10：接收候选轮结果并更新搜索模型
// 节点 11：执行组级决策
// 节点 12：更新当前最优或 Pareto 集
// 节点 13：记录假设状态
// 节点 14：判断是否生成下一组假设或终止任务
//
// 核心修改：①-B 的 applyGroupDecision 不再接受任意 BestCandidateID。
//
// §4.1：「当前最优只能由 Evaluator 根据可信结果更新」
//
// 旧实现只凭调用方传进来的字符串就更新全局最优 ——
// 任何调用方（③、④、甚至一个 bug）都能改全局最优，
// 且无法回溯「这个最优是谁判的、依据什么证据」。

// ErrUntrustedEvaluatorResult 表示评价结果不可信。
var ErrUntrustedEvaluatorResult = errors.New("评价结果不可信：全局最优只能由 Evaluator 根据带证据的判定更新（§4.1）")

// EvaluatedBest 是 Evaluator 给出的可信最优结果。
//
// 五个字段构成「可信」的定义，缺任一都不可信：
//
//	CandidateID  —— 不知道是谁
//	EvaluationID —— 无法回溯是哪次评价
//	EvaluatorID  —— 不知道谁判的
//	Verdict      —— 判定不成立
//	EvidenceHash —— 无法复核
type EvaluatedBest struct {
	CandidateID   string            `json:"candidate_id"`
	EvaluationID  string            `json:"evaluation_id"`
	EvaluatorID   string            `json:"evaluator_id"`
	Verdict       EvaluationVerdict `json:"verdict"`
	EvidenceHash  string            `json:"evidence_hash"`
}

// Validate 校验可信性。
func (b *EvaluatedBest) Validate() error {
	if b == nil {
		return fmt.Errorf("%w：评价结果为空", ErrUntrustedEvaluatorResult)
	}
	if b.CandidateID == "" {
		return fmt.Errorf("%w：缺 CandidateID", ErrUntrustedEvaluatorResult)
	}
	if b.EvaluationID == "" {
		return fmt.Errorf("%w：缺 EvaluationID（无法回溯是哪次评价）", ErrUntrustedEvaluatorResult)
	}
	if b.EvaluatorID == "" {
		return fmt.Errorf("%w：缺 EvaluatorID（不知道谁判的）", ErrUntrustedEvaluatorResult)
	}
	if b.Verdict != VerdictAccepted {
		return fmt.Errorf("%w：判定为 %s，只有 ACCEPTED 能推进全局最优", ErrUntrustedEvaluatorResult, b.Verdict)
	}
	if b.EvidenceHash == "" {
		return fmt.Errorf("%w：缺 EvidenceHash（无法复核）", ErrUntrustedEvaluatorResult)
	}
	return nil
}

// ApplyEvaluatorDecision 用 Evaluator 的可信结果推进全局最优。
//
// 这是**唯一**能改 BestCandidateID 的入口。
//
// 退步组即使标了 CONFIRMED 也无法推进最优：
// 判定（Verdict）与决策（Decision）是两个独立事实，
// Decision 是 ② 对「本组结果」的归纳，
// Verdict 是 Evaluator 对「这个候选」的判断 ——
// 前者可以被误判，后者有证据背书。
//
// 退步结果仍必须记录（§4.1：保留为历史证据，不得删除）：
// 不记录的话，下一组不知道这个方向试过，会再试一遍。
func (r *EvolutionRun) ApplyEvaluatorDecision(res HypothesisGroupResult, best *EvaluatedBest) error {
	if r == nil {
		return fmt.Errorf("run 为空")
	}

	// 无论可信与否，先记录本组证据（含退步组）
	r.recordGroupEvidence(res)

	// 可信性校验
	if err := best.Validate(); err != nil {
		return err
	}

	// 通过校验 → 推进全局最优
	r.BestCandidateID = best.CandidateID
	r.BestEvaluationID = best.EvaluationID
	r.BestEvaluatorID = best.EvaluatorID
	return nil
}

// recordGroupEvidence 记录本组结果作为历史证据。
//
// 独立成函数而不是内联：ApplyEvaluatorDecision 在校验失败时
// 也要记录 —— 退步组、错误组都必须留痕。
func (r *EvolutionRun) recordGroupEvidence(res HypothesisGroupResult) {
	if res.GroupID == "" {
		return
	}
	if r.Evidence == nil {
		r.Evidence = NewEvolutionEvidenceState(OriginalBaseline{BaselineID: "unknown"})
	}
	// 本组最佳只在有值时记录
	if res.BestCandidateID != "" {
		r.Evidence.SetGroupBest(res.GroupID, GroupBest{
			GroupID:     res.GroupID,
			CandidateID: res.BestCandidateID,
			Score:       map[string]float64{},
		})
	}
	// Pareto 前沿
	if len(res.ParetoCandidateIDs) > 0 {
		r.Evidence.SetRoundPareto(res.GroupID, RoundParetoFront{
			RoundID:      res.GroupID,
			CandidateIDs: res.ParetoCandidateIDs,
		})
	}
}

// ============================================================
// 节点 10：候选轮接收
// ============================================================

// CandidateRoundItem 是候选轮里的一个候选结果。
type CandidateRoundItem struct {
	CandidateID string               `json:"candidate_id"`
	Status      CandidateRoundStatus `json:"status"`
}

// CandidateRoundResult 是一轮候选的结果。
type CandidateRoundResult struct {
	RoundID    string               `json:"round_id"`
	GroupID    string               `json:"group_id"`
	Candidates []CandidateRoundItem `json:"candidates"`
}

// CandidateRoundAggregate 是一轮结果的汇总。
type CandidateRoundAggregate struct {
	RoundID    string `json:"round_id"`
	GroupID    string `json:"group_id"`

	AcceptedCount     int `json:"accepted_count"`
	RegressionCount   int `json:"regression_count"`
	InconclusiveCount int `json:"inconclusive_count"`
	InvalidCount      int `json:"invalid_count"`
	CompletedCount    int `json:"completed_count"`
	CandidateCount    int `json:"candidate_count"`

	InfrastructureFault bool `json:"infrastructure_fault"`
	DependencySaturated bool `json:"dependency_saturated"`

	// FailureCount 是计入失败计数的数量。
	//
	// 只有 REGRESSION 计入：其余（数据不足、实验无效、
	// 机器故障、依赖饱和）都不是「这个方向不行」的证据。
	FailureCount int `json:"failure_count"`

	// BudgetExhausted 表示本组候选预算已用尽。
	BudgetExhausted bool `json:"budget_exhausted"`
}

// ReceiveCandidateRound 接收并汇总一轮候选结果（节点 10）。
func ReceiveCandidateRound(round CandidateRoundResult) CandidateRoundAggregate {
	agg := CandidateRoundAggregate{
		RoundID:        round.RoundID,
		GroupID:        round.GroupID,
		CandidateCount: len(round.Candidates),
	}

	for _, c := range round.Candidates {
		switch c.Status {
		case CandidateAccepted:
			agg.AcceptedCount++
			agg.CompletedCount++
		case CandidateRegression:
			agg.RegressionCount++
			agg.CompletedCount++
		case CandidateInconclusive:
			agg.InconclusiveCount++
			agg.CompletedCount++
		case CandidateInvalid:
			agg.InvalidCount++
		case CandidateInfraInvalid:
			agg.InvalidCount++
			agg.InfrastructureFault = true
		case CandidateDependencySaturated:
			agg.InvalidCount++
			agg.DependencySaturated = true
		}
		// 失败计数只看 CountsAsFailure（仅 REGRESSION）
		if c.Status.CountsAsFailure() {
			agg.FailureCount++
		}
	}
	return agg
}

// ============================================================
// 节点 11 / 13：组级决策
// ============================================================

// DecideGroupFromRounds 由多轮汇总推导组级结论（节点 11 + 13）。
//
// 判定顺序（先命中的生效）：
//
//	① 有基础设施故障或依赖饱和 → VOID
//	② 有任一 ACCEPTED            → CONFIRMED
//	③ 全部完成 + 全退步 + 预算用尽 → REJECTED
//	④ 其他                       → INCONCLUSIVE
//
// 为什么①排最前：一组里既有 INCONCLUSIVE 又有基础设施故障时，
// 先判未决会让本组进入「连续无改进」的观察窗口 ——
// 而实际这组根本没跑成。VOID 完全不计入才准确。
func DecideGroupFromRounds(groupID string, rounds []CandidateRoundAggregate) HypothesisGroupResult {
	res := HypothesisGroupResult{GroupID: groupID}

	if len(rounds) == 0 {
		res.Decision = GroupInconclusive
		return res
	}

	// 汇总
	var infraFault, depSaturated bool
	for _, r := range rounds {
		res.CandidateCount += r.CandidateCount
		res.CompletedCount += r.CompletedCount
		res.AcceptedCount += r.AcceptedCount
		res.RegressionCount += r.RegressionCount
		res.InconclusiveCount += r.InconclusiveCount
		if r.InfrastructureFault {
			infraFault = true
		}
		if r.DependencySaturated {
			depSaturated = true
		}
	}

	res.InfrastructureFault = infraFault
	res.DependencySaturated = depSaturated

	// ① VOID 优先
	if infraFault || depSaturated {
		res.Decision = GroupVoid
		return res
	}

	// ② 有接受 → 证实
	if res.AcceptedCount > 0 {
		res.Decision = GroupConfirmed
		return res
	}

	// ③ 证伪：全部完成 + 全退步 + 预算用尽（§7.4）
	allDone := res.CandidateCount > 0 && res.CompletedCount == res.CandidateCount
	allRegression := res.RegressionCount == res.CandidateCount
	budgetExhausted := true
	for _, r := range rounds {
		if !r.BudgetExhausted {
			budgetExhausted = false
			break
		}
	}
	if allDone && allRegression && budgetExhausted {
		res.Decision = GroupRejected
		return res
	}

	// ④ 其余：未决
	res.Decision = GroupInconclusive
	return res
}

// ============================================================
// 节点 12：更新本组最优
// ============================================================

// GroupUpdate 是本组的更新结果。
type GroupUpdate struct {
	GroupID     string           `json:"group_id"`
	GroupBest   GroupBest        `json:"group_best"`
	ParetoFront RoundParetoFront `json:"pareto_front"`
}

// UpdateGroupBest 更新本组最佳与 Pareto（节点 12）。
//
// 刻意**不碰**全局最优（run.BestCandidateID）：
//
//	节点 12 的职责是「生成基于本组证据的更新候选」；
//	推进全局最优是 Evaluator 门禁的职责。
//
// 两者混在一起，就等于「② 自己给自己发证书」——
// 那 §4.1 的约束形同虚设。
func UpdateGroupBest(run *EvolutionRun, upd GroupUpdate) GroupUpdate {
	if run == nil {
		return upd
	}
	if run.Evidence == nil {
		run.Evidence = NewEvolutionEvidenceState(OriginalBaseline{BaselineID: "unknown"})
	}

	if upd.GroupBest.GroupID == "" {
		upd.GroupBest.GroupID = upd.GroupID
	}
	run.Evidence.SetGroupBest(upd.GroupID, upd.GroupBest)

	if upd.ParetoFront.RoundID == "" {
		upd.ParetoFront.RoundID = upd.GroupID
	}
	run.Evidence.SetRoundPareto(upd.GroupID, upd.ParetoFront)

	return upd
}

// ============================================================
// 对外出口
// ============================================================

// GateRule 是一条门禁规则说明。
type GateRule struct {
	Subject string `json:"subject"`
	Rule    string `json:"rule"`
	Why     string `json:"why"`
}

// EvaluatorGatePlan 是节点 10-14 与 Evaluator 门禁的对外说明。
type EvaluatorGatePlan struct {
	RoundStatuses  []string   `json:"round_statuses"`
	GroupDecisions []string   `json:"group_decisions"`
	TrustedFields  []string   `json:"trusted_fields"`
	Rules          []GateRule `json:"rules"`
}

// BuildEvaluatorGatePlan 返回 Evaluator 门禁的规则说明。
func BuildEvaluatorGatePlan() EvaluatorGatePlan {
	_ = ReceiveCandidateRound(CandidateRoundResult{})
	_ = DecideGroupFromRounds("plan", nil)
	_ = UpdateGroupBest(nil, GroupUpdate{})
	run := &EvolutionRun{ID: "plan"}
	_ = run.ApplyEvaluatorDecision(HypothesisGroupResult{}, nil)

	return EvaluatorGatePlan{
		RoundStatuses: []string{
			string(CandidateAccepted), string(CandidateRegression),
			string(CandidateInconclusive), string(CandidateInvalid),
			string(CandidateInfraInvalid), string(CandidateDependencySaturated),
		},
		GroupDecisions: []string{
			string(GroupConfirmed), string(GroupRejected),
			string(GroupInconclusive), string(GroupVoid),
		},
		TrustedFields: []string{"CandidateID", "EvaluationID", "EvaluatorID", "Verdict", "EvidenceHash"},
		Rules: []GateRule{
			{
				Subject: "全局最优的唯一入口",
				Rule:    "ApplyEvaluatorDecision，需五个凭据字段齐全且 Verdict=ACCEPTED",
				Why:     "§4.1「当前最优只能由 Evaluator 根据可信结果更新」。旧实现仅凭 BestCandidateID 直接赋值，任何调用方都能改全局最优，且无法回溯凭据",
			},
			{
				Subject: "谎报 CONFIRMED 无效",
				Rule:    "Decision 与 Verdict 是两个独立事实，只有 Verdict 决定能否推进最优",
				Why:     "Decision 是 ② 对「本组结果」的归纳，可被误判；Verdict 是 Evaluator 对「该候选」的判断，有证据背书",
			},
			{
				Subject: "退步组必须留痕",
				Rule:    "即使校验失败也要 recordGroupEvidence（本组最佳 + Pareto）",
				Why:     "§4.1「退步组不得覆盖当前最优，但必须保留为历史证据（不得删除）」。不留痕则下一组不知道这方向试过，会再试一遍",
			},
			{
				Subject: "VOID 优先级",
				Rule:    "有基础设施故障或依赖饱和 → VOID，压过 CONFIRMED/REJECTED/INCONCLUSIVE",
				Why:     "一组里既有 INCONCLUSIVE 又有故障时，先判未决会让本组进入「连续无改进」窗口，而实际根本没跑成",
			},
			{
				Subject: "REJECTED 三条件",
				Rule:    "候选数>0 且 全部完成 且 全退步 且 预算用尽",
				Why:     "§7.4 证伪定义。少「预算用尽」会在还没试完时宣布方向不行，可能提前掐掉有希望的方向",
			},
			{
				Subject: "节点 12 不碰全局最优",
				Rule:    "UpdateGroupBest 只写 Evidence.GroupBest / RoundPareto",
				Why:     "节点 12 是「生成基于本组证据的更新候选」，推进全局最优是 Evaluator 的职责。混在一起等于 ② 自己给自己发证书",
			},
			{
				Subject: "失败计数",
				Rule:    "只有 REGRESSION 计入；INCONCLUSIVE/INVALID/INFRA_INVALID/DEP_SATURATED 都不计入",
				Why:     "其余四类都不是「这个方向不行」的证据，计入会因环境抖动提前放弃",
			},
		},
	}
}
