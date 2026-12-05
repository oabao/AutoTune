package controlplane

import (
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/statemachine"
)

// ============================================================
// PR ②-5：候选轮接收 + 组决策 + Evaluator 门禁（节点 10-14）
//
// 这是 ② 的最后一个 PR，也是唯一会**修改 ①-B 已有代码**的 PR。
//
// 要修的问题：①-B 的 applyGroupDecision 在 CONFIRMED 时
// 直接 run.BestCandidateID = res.BestCandidateID。
//
// 这违反 §4.1：
//
//	「当前最优只能由 Evaluator 根据可信结果更新」
//
// 只凭调用方传进来的一个字符串就更新全局最优，意味着：
//   - 任何调用方（③、④、甚至一个 bug）都能改全局最优
//   - 无法回溯「这个最优是谁判的、依据什么证据」
//   - 退步组只要把 Decision 谎报成 CONFIRMED 就能覆盖最优
// ============================================================

// TestApplyEvaluatorDecision_RejectsUntrusted 验证不可信的接受结果被拒。
//
// 四种不可信情形，缺任一都必须拒绝：
//
//	CandidateID  —— 不知道是谁
//	EvaluationID —— 无法回溯是哪次评价
//	EvaluatorID  —— 不知道谁判的
//	EvidenceHash —— 无法复核
func TestApplyEvaluatorDecision_RejectsUntrusted(t *testing.T) {
	cases := []struct {
		name string
		best *EvaluatedBest
	}{
		{name: "nil", best: nil},
		{
			name: "缺 CandidateID",
			best: &EvaluatedBest{EvaluationID: "e1", EvaluatorID: "ev", Verdict: VerdictAccepted, EvidenceHash: "h"},
		},
		{
			name: "缺 EvaluationID",
			best: &EvaluatedBest{CandidateID: "c1", EvaluatorID: "ev", Verdict: VerdictAccepted, EvidenceHash: "h"},
		},
		{
			name: "缺 EvaluatorID",
			best: &EvaluatedBest{CandidateID: "c1", EvaluationID: "e1", Verdict: VerdictAccepted, EvidenceHash: "h"},
		},
		{
			name: "缺 EvidenceHash",
			best: &EvaluatedBest{CandidateID: "c1", EvaluationID: "e1", EvaluatorID: "ev", Verdict: VerdictAccepted},
		},
		{
			name: "判定不是 ACCEPTED",
			best: &EvaluatedBest{CandidateID: "c1", EvaluationID: "e1", EvaluatorID: "ev", Verdict: VerdictRegression, EvidenceHash: "h"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run := &EvolutionRun{ID: "evo_1", State: EvolutionStateRunning}
			err := run.ApplyEvaluatorDecision(
				HypothesisGroupResult{GroupID: "grp_1", Decision: GroupConfirmed},
				c.best,
			)
			if err == nil {
				t.Fatal("不可信结果应被拒绝")
			}
			if !errors.Is(err, ErrUntrustedEvaluatorResult) {
				t.Errorf("应返回 ErrUntrustedEvaluatorResult，实际 %v", err)
			}
			// 全局最优不能被改
			if run.BestCandidateID != "" {
				t.Errorf("拒绝后全局最优不应被改，实际 %q", run.BestCandidateID)
			}
		})
	}
}

// TestApplyEvaluatorDecision_UntrustedCannotBeBypassedByDecision 验证「谎报 CONFIRMED」无用。
//
// 这是核心攻击面：调用方把 Decision 填成 CONFIRMED，
// 但 Best 是退步结果（或干脆缺失）—— 必须拦住。
//
// 旧实现只看 Decision == CONFIRMED 就更新，
// 所以这个谎报是有效的攻击。
func TestApplyEvaluatorDecision_UntrustedCannotBeBypassedByDecision(t *testing.T) {
	run := &EvolutionRun{ID: "evo_1", State: EvolutionStateRunning, BestCandidateID: "cand_old"}

	// 谎报 CONFIRMED + 退步判定
	err := run.ApplyEvaluatorDecision(
		HypothesisGroupResult{
			GroupID: "grp_1", Decision: GroupConfirmed,
			BestCandidateID: "cand_regression", // 旧实现会直接用它
		},
		&EvaluatedBest{
			CandidateID: "cand_regression", EvaluationID: "e1",
			EvaluatorID: "ev", Verdict: VerdictRegression, EvidenceHash: "h",
		},
	)
	if err == nil {
		t.Fatal("退步判定即使标 CONFIRMED 也必须拒绝")
	}
	if run.BestCandidateID != "cand_old" {
		t.Errorf("全局最优应保持 cand_old，实际 %q", run.BestCandidateID)
	}
}

// TestApplyEvaluatorDecision_AcceptsTrusted 验证可信结果可推进全局最优。
func TestApplyEvaluatorDecision_AcceptsTrusted(t *testing.T) {
	run := &EvolutionRun{ID: "evo_1", State: EvolutionStateRunning, BestCandidateID: "cand_old"}

	err := run.ApplyEvaluatorDecision(
		HypothesisGroupResult{GroupID: "grp_1", Decision: GroupConfirmed},
		&EvaluatedBest{
			CandidateID: "cand_new", EvaluationID: "eval_1",
			EvaluatorID: "evaluator-v2", Verdict: VerdictAccepted, EvidenceHash: "sha256:ev",
		},
	)
	if err != nil {
		t.Fatalf("可信结果应被接受：%v", err)
	}
	if run.BestCandidateID != "cand_new" {
		t.Errorf("全局最优应更新为 cand_new，实际 %q", run.BestCandidateID)
	}
	// 必须留下审计信息
	if run.BestEvaluationID != "eval_1" {
		t.Errorf("应记录评价 ID，实际 %q", run.BestEvaluationID)
	}
	if run.BestEvaluatorID != "evaluator-v2" {
		t.Errorf("应记录 Evaluator ID，实际 %q", run.BestEvaluatorID)
	}
}

// TestApplyEvaluatorDecision_RegressionKeepsEvidence 验证退步组必须留痕。
//
// §4.1：「退步组不得覆盖当前最优，但必须保留为历史证据（不得删除）」。
//
// 只拒绝更新是不够的 —— 如果连记录都不写，
// 下一组就不知道这个方向试过，会再试一遍。
func TestApplyEvaluatorDecision_RegressionKeepsEvidence(t *testing.T) {
	run := &EvolutionRun{
		ID: "evo_1", State: EvolutionStateRunning, BestCandidateID: "cand_best",
		Evidence: NewEvolutionEvidenceState(OriginalBaseline{BaselineID: "b1"}),
	}

	res := HypothesisGroupResult{
		GroupID: "grp_2", Decision: GroupConfirmed,
		CandidateCount: 3, CompletedCount: 3, RegressionCount: 3,
		BestCandidateID: "cand_worse",
	}
	// 退步判定
	err := run.ApplyEvaluatorDecision(res, &EvaluatedBest{
		CandidateID: "cand_worse", EvaluationID: "e2",
		EvaluatorID: "ev", Verdict: VerdictRegression, EvidenceHash: "h",
	})
	if err == nil {
		t.Fatal("退步判定应被拒绝")
	}

	// 但本组最佳必须记录下来（作为历史证据）
	if _, ok := run.Evidence.GroupBest["grp_2"]; !ok {
		t.Error("退步组也必须记录本组结果：§4.1 要求保留为历史证据，否则搜索模型学不到「这条路试过没用」")
	}
	if run.BestCandidateID != "cand_best" {
		t.Errorf("全局最优不应被退步组覆盖，实际 %q", run.BestCandidateID)
	}
}

// TestReceiveCandidateRound_ClassifiesResults 验证候选轮结果分类。
//
// 六类必须分清，尤其 REGRESSION 与 INCONCLUSIVE：
// 前者计入失败计数，后者不计入。
func TestReceiveCandidateRound_ClassifiesResults(t *testing.T) {
	run := &EvolutionRun{
		ID: "evo_1", CurrentGroupID: "grp_1", State: EvolutionStateRunning,
		Evidence: NewEvolutionEvidenceState(OriginalBaseline{BaselineID: "b1"}),
	}

	round := CandidateRoundResult{
		RoundID: "r1", GroupID: "grp_1",
		Candidates: []CandidateRoundItem{
			{CandidateID: "c1", Status: CandidateAccepted},
			{CandidateID: "c2", Status: CandidateRegression},
			{CandidateID: "c3", Status: CandidateInfraInvalid},
			{CandidateID: "c4", Status: CandidateDependencySaturated},
		},
	}

	agg := ReceiveCandidateRound(round)
	if agg.AcceptedCount != 1 {
		t.Errorf("接受数应为 1，实际 %d", agg.AcceptedCount)
	}
	if agg.RegressionCount != 1 {
		t.Errorf("退步数应为 1，实际 %d", agg.RegressionCount)
	}
	// 基础设施无效 + 依赖饱和 不算失败
	if agg.FailureCount != 1 {
		t.Errorf("失败数应为 1（只有 REGRESSION 计入），实际 %d", agg.FailureCount)
	}
	// 但它们要让本组标记为 VOID
	if !agg.InfrastructureFault {
		t.Error("有 INFRASTRUCTURE_INVALID 时应标记 InfrastructureFault")
	}
	if !agg.DependencySaturated {
		t.Error("有 DEPENDENCY_SATURATED 时应标记 DependencySaturated")
	}
	_ = run
}

// TestDecideGroupFromRounds_VoidBeatsInconclusive 验证 VOID 优先于未决。
//
// 一组里既有 INCONCLUSIVE 又有基础设施故障：
// 先判未决会让本组计入「连续无改进」的观察窗口，
// 而实际这组根本没跑成 —— 应该 VOID（完全不计入）。
func TestDecideGroupFromRounds_VoidBeatsInconclusive(t *testing.T) {
	res := DecideGroupFromRounds("grp_1", []CandidateRoundAggregate{
		{InconclusiveCount: 2},
		{InfrastructureFault: true},
	})

	if res.Decision != GroupVoid {
		t.Errorf("有基础设施故障时应为 VOID，实际 %s", res.Decision)
	}
}

// TestDecideGroupFromRounds_RejectedRequiresBudgetExhausted 验证 REJECTED 需预算用尽。
//
// §7.4：证伪 = 所有候选完成实验且均为 REGRESSION（实验有效），**且候选预算用尽**。
//
// 少「预算用尽」这一条，会在「还没试完」时就宣布方向不行 ——
// 那可能提前掐掉一个有希望的方向。
func TestDecideGroupFromRounds_RejectedRequiresBudgetExhausted(t *testing.T) {
	// 全部退步，但预算未用尽 → INCONCLUSIVE 而非 REJECTED
	//
	// CandidateCount 必须显式给：它来自「本轮生成了几个候选」，
	// 不给就是 0，而 `全部完成` 的前提是候选数 > 0。
	res := DecideGroupFromRounds("grp_1", []CandidateRoundAggregate{
		{CandidateCount: 3, CompletedCount: 3, RegressionCount: 3, BudgetExhausted: false},
	})
	if res.Decision == GroupRejected {
		t.Error("预算未用尽时不应判 REJECTED：可能还没试完")
	}

	// 全部退步 + 预算用尽 → REJECTED
	res2 := DecideGroupFromRounds("grp_1", []CandidateRoundAggregate{
		{CandidateCount: 3, CompletedCount: 3, RegressionCount: 3, BudgetExhausted: true},
	})
	if res2.Decision != GroupRejected {
		t.Errorf("全部退步且预算用尽应为 REJECTED，实际 %s", res2.Decision)
	}
}

// TestUpdateGroupBest_DoesNotTouchGlobalBest 验证节点 12 不直接改全局最优。
//
// 节点 12 的职责是「生成基于本组证据的更新候选」，
// 而不是直接写全局状态（那是 Evaluator 门禁的职责）。
func TestUpdateGroupBest_DoesNotTouchGlobalBest(t *testing.T) {
	run := &EvolutionRun{
		ID: "evo_1", State: EvolutionStateRunning, BestCandidateID: "cand_global",
		Evidence: NewEvolutionEvidenceState(OriginalBaseline{BaselineID: "b1"}),
	}

	upd := UpdateGroupBest(run, GroupUpdate{
		GroupID:   "grp_1",
		GroupBest: GroupBest{GroupID: "grp_1", CandidateID: "cand_group", EvaluationRef: "e1"},
		ParetoFront: RoundParetoFront{RoundID: "r1", CandidateIDs: []string{"cand_group"}},
	})

	if run.BestCandidateID != "cand_global" {
		t.Errorf("节点 12 不应直接改全局最优，实际 %q", run.BestCandidateID)
	}
	if upd.GroupBest.CandidateID != "cand_group" {
		t.Errorf("应产出本组最佳，实际 %q", upd.GroupBest.CandidateID)
	}
	// 本组最佳写入证据状态
	if got := run.Evidence.GroupBest["grp_1"].CandidateID; got != "cand_group" {
		t.Errorf("本组最佳应写入证据状态，实际 %q", got)
	}
}

// TestResolveGroupContinuation_VoidDoesNotCountAsFailure 验证 VOID 不计入失败。
//
// 一次机器故障不该让一个本来正确的方向被永久放弃。
func TestResolveGroupContinuation_VoidDoesNotCountAsFailure(t *testing.T) {
	run := &EvolutionRun{
		ID: "evo_1", State: EvolutionStateRunning,
		ConsecutiveNoImprovement: 2,
		// 已有两轮无改进
	}
	run.ApplyGroupDecision(HypothesisGroupResult{
		GroupID: "grp_void", Decision: GroupVoid, InfrastructureFault: true,
	})

	if run.ConsecutiveNoImprovement != 2 {
		t.Errorf("VOID 不应改变连续无改进计数（应保持 2），实际 %d", run.ConsecutiveNoImprovement)
	}
}

// TestApplyGroupDecision_NoLongerAcceptsBareBestCandidateID 验证旧入口不再更新最优。
//
// 这是本次修改的核心：`applyGroupDecision` 不再接受任意 BestCandidateID。
// 它只更新计数与最优的「记录」，不推进全局最优 ——
// 那是 ApplyEvaluatorDecision 的职责。
func TestApplyGroupDecision_NoLongerAcceptsBareBestCandidateID(t *testing.T) {
	run := &EvolutionRun{ID: "evo_1", State: EvolutionStateRunning}

	applyGroupDecision(run, HypothesisGroupResult{
		GroupID: "grp_1", Decision: GroupConfirmed,
		CandidateCount: 1, CompletedCount: 1, AcceptedCount: 1,
		BestCandidateID: "cand_claimed", // 无 Evaluator 背书
	})

	if run.BestCandidateID == "cand_claimed" {
		t.Error("applyGroupDecision 不应仅凭 BestCandidateID 更新全局最优：违反 §4.1「只能由 Evaluator 更新」")
	}
}

var _ = statemachine.New
var _ = strings.Contains
