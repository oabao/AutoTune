package controlplane

import (
	"testing"
)

// 本文件是 ①-B 组级协议的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §4、§7.4
//
// 这是 ② 与 ①-B 之间的接口。边界必须清楚：
//
//	② 判定「这一组假设结束了，结果是什么」
//	①-B 判定「整个进化任务是否继续」
//
// 如果 ② 也去判定全局终止（比如它觉得「连续几组没改进」就自己停了），
// 就会出现两套终止逻辑：预算账本按一套结算、状态机按另一套走，
// 最终账目对不上，而且没人知道是哪一层停的。

// TestGroupDecision_ConfirmedWhenAccepted 验证有候选被接受即 CONFIRMED。
func TestGroupDecision_ConfirmedWhenAccepted(t *testing.T) {
	res := HypothesisGroupResult{
		GroupID:        "g1",
		CandidateCount: 5,
		CompletedCount: 5,
		AcceptedCount:  2,
		RegressionCount: 3,
	}

	got := DecideGroup(res)
	if got != GroupConfirmed {
		t.Errorf("有候选被接受应为 CONFIRMED，实际 %s", got)
	}
}

// TestGroupDecision_RejectedWhenAllRegression 验证全部退化即 REJECTED。
//
// 注意 REJECTED 的条件很严格：必须所有候选都跑完、且全部退化。
// 少一条都会把「没跑完」误判成「这组不行」。
func TestGroupDecision_RejectedWhenAllRegression(t *testing.T) {
	res := HypothesisGroupResult{
		GroupID:        "g1",
		CandidateCount: 5,
		CompletedCount: 5,
		AcceptedCount:  0,
		RegressionCount: 5,
	}

	if got := DecideGroup(res); got != GroupRejected {
		t.Errorf("全部退化应为 REJECTED，实际 %s", got)
	}

	// 只跑了一半的组不能判 REJECTED
	partial := res
	partial.CompletedCount = 3
	if got := DecideGroup(partial); got == GroupRejected {
		t.Error("未跑完的组不应判 REJECTED：分不清「这组不行」和「还没跑完」")
	}
}

// TestGroupDecision_InconclusiveWhenMixed 验证有不确定结果即 INCONCLUSIVE。
//
// INCONCLUSIVE 与 REJECTED 的区别至关重要：
//
//	REJECTED：确实试过了，都不行 → 计入「连续无改进」计数
//	INCONCLUSIVE：数据不足/噪声大，说不清 → **不计入失败计数**
//
// 混为一谈的后果：环境抖动导致的无效实验会被当成「这个方向没戏」，
// 几十组之后系统认为程序无优化空间，而实际上一次都没真正试成。
func TestGroupDecision_InconclusiveWhenMixed(t *testing.T) {
	res := HypothesisGroupResult{
		GroupID:          "g1",
		CandidateCount:   5,
		CompletedCount:   5,
		AcceptedCount:    0,
		RegressionCount:  2,
		InconclusiveCount: 3,
	}

	if got := DecideGroup(res); got != GroupInconclusive {
		t.Errorf("有不确定结果应为 INCONCLUSIVE，实际 %s", got)
	}
}

// TestGroupDecision_VoidOnInfrastructureFault 验证基础设施故障为 VOID。
//
// VOID 是与「假设被证伪」完全不同的语义：
// 故障组不能算作假设失败，否则一次机器故障
// 会让一个本来正确的方向被永久放弃。
func TestGroupDecision_VoidOnInfrastructureFault(t *testing.T) {
	res := HypothesisGroupResult{
		GroupID:             "g1",
		CandidateCount:      5,
		CompletedCount:      0,
		InfrastructureFault: true,
	}
	if got := DecideGroup(res); got != GroupVoid {
		t.Errorf("基础设施故障应为 VOID，实际 %s", got)
	}

	// 依赖饱和同样 VOID
	res2 := HypothesisGroupResult{
		GroupID:             "g2",
		CandidateCount:      5,
		DependencySaturated: true,
	}
	if got := DecideGroup(res2); got != GroupVoid {
		t.Errorf("依赖饱和应为 VOID，实际 %s", got)
	}
}

// TestGroupDecision_InvalidResultsIgnoredForImprovement 验证 VOID/INCONCLUSIVE 不计入无改进。
//
// 这是本 PR 最重要的语义：
//
//	连续 N 组无改进 → 终止。但「无改进」必须只统计**真正试过且没成**的组。
//	把 VOID（机器坏了）和 INCONCLUSIVE（数据不足）也算进去，
//	系统会在环境不稳定时提前放弃 —— 而程序可能还有巨大优化空间。
func TestGroupDecision_InvalidResultsIgnoredForImprovement(t *testing.T) {
	run := &EvolutionRun{ConsecutiveNoImprovement: 0}

	// VOID 组：不增加计数
	applyGroupDecision(run, HypothesisGroupResult{
		GroupID: "g1", Decision: GroupVoid,
	})
	if run.ConsecutiveNoImprovement != 0 {
		t.Errorf("VOID 组不应增加无改进计数，实际 %d", run.ConsecutiveNoImprovement)
	}

	// INCONCLUSIVE 组：也不增加
	applyGroupDecision(run, HypothesisGroupResult{
		GroupID: "g2", Decision: GroupInconclusive,
	})
	if run.ConsecutiveNoImprovement != 0 {
		t.Errorf("INCONCLUSIVE 组不应增加无改进计数，实际 %d", run.ConsecutiveNoImprovement)
	}

	// REJECTED 组：增加
	applyGroupDecision(run, HypothesisGroupResult{
		GroupID: "g3", Decision: GroupRejected,
	})
	if run.ConsecutiveNoImprovement != 1 {
		t.Errorf("REJECTED 组应增加计数到 1，实际 %d", run.ConsecutiveNoImprovement)
	}

	// CONFIRMED 组：清零
	applyGroupDecision(run, HypothesisGroupResult{
		GroupID: "g4", Decision: GroupConfirmed,
	})
	if run.ConsecutiveNoImprovement != 0 {
		t.Errorf("CONFIRMED 组应清零计数，实际 %d", run.ConsecutiveNoImprovement)
	}
}

// TestGroupDecision_RegressionCannotOverwriteBest 验证退步组不覆盖当前最优。
//
// 「当前最优」必须单调改进。允许退步组覆盖的话，
// 它会随最后一次尝试波动，失去参考意义 ——
// 而且最终交付的「最优」可能比基线还差。
func TestGroupDecision_RegressionCannotOverwriteBest(t *testing.T) {
	run := &EvolutionRun{BestCandidateID: "cand_best"}

	applyGroupDecision(run, HypothesisGroupResult{
		GroupID:         "g1",
		Decision:        GroupRejected,
		BestCandidateID: "cand_worse", // 退步组给出的「最优」
	})

	if run.BestCandidateID != "cand_best" {
		t.Errorf("退步组不应覆盖当前最优（应为 cand_best），实际 %s", run.BestCandidateID)
	}
}

// TestGroupDecision_ConfirmedDoesNotUpdateBestDirectly 验证改进组**不**直接更新最优。
//
// 这条测试的语义在 ②-5 被反转了。
//
// 原断言是「改进组应更新最优」—— 而那个行为违反 §4.1：
//
//	「当前最优只能由 Evaluator 根据可信结果更新」
//
// 直接赋值 res.BestCandidateID 意味着任何调用方
// （③、④、甚至一个 bug）都能改全局最优，且无法回溯凭据。
//
// 现在：applyGroupDecision 只负责计数与记录，
// 推进全局最优的唯一入口是 ApplyEvaluatorDecision（需要五个凭据字段）。
func TestGroupDecision_ConfirmedDoesNotUpdateBestDirectly(t *testing.T) {
	run := &EvolutionRun{BestCandidateID: "cand_old", Evidence: NewEvolutionEvidenceState(OriginalBaseline{BaselineID: "b1"})}

	applyGroupDecision(run, HypothesisGroupResult{
		GroupID:         "g1",
		Decision:        GroupConfirmed,
		BestCandidateID: "cand_new",
	})

	// 全局最优不变
	if run.BestCandidateID != "cand_old" {
		t.Errorf("applyGroupDecision 不应改全局最优（应仍为 cand_old），实际 %q", run.BestCandidateID)
	}
	// 但本组结果必须记录（历史证据）
	if got := run.Evidence.GroupBest["g1"].CandidateID; got != "cand_new" {
		t.Errorf("本组最佳应记录为 cand_new，实际 %q", got)
	}
	// 计数仍要清零
	if run.ConsecutiveNoImprovement != 0 {
		t.Errorf("CONFIRMED 应清零无改进计数，实际 %d", run.ConsecutiveNoImprovement)
	}
}

// TestGroupDecision_StopIsOnlyAdvisory 验证 ② 的 STOP 只是建议。
//
// ② 可以建议「别再来下一组了」（比如它认为方向已经穷尽），
// 但**最终终止由 ①-B 判定**。
// 若 ② 能直接终止，它就绕过了预算清算与状态机。
func TestGroupDecision_StopIsOnlyAdvisory(t *testing.T) {
	// 必须带真实预算池：本测试要验证「终止时清算预算」，
	// 没有预算池的话「释放」是空操作，变异测不出来。
	run := &EvolutionRun{
		State: EvolutionStateRunning,
		TaskBudget: NewBudgetPool("task", "task", BudgetVector{Experiments: 10}),
	}
	// 先预占一部分，模拟运行中的占用
	if _, err := run.TaskBudget.Reserve(BudgetVector{Experiments: 3}); err != nil {
		t.Fatalf("预占失败：%v", err)
	}

	// ② 建议 STOP，但同时还有预算
	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
		GroupID:            "g1",
		Decision:           GroupConfirmed,
		ContinuationRequest: RequestStop,
	}, GroupContext{
		TaskBudgetAvailable:   true,
		NoImprovementLimitHit: false,
	})

	// ①-B 允许停止（尊重建议），但走的是「正常完成」路径，要清算预算
	if reason != StopReasonTargetReached {
		t.Errorf("② 建议 STOP 且有改进时应正常完成，实际 %s", reason)
	}

	// 关键：② 不能绕过清算 —— 终止后必须释放预算
	run.ReleaseBudgets()
	if run.TaskBudget != nil {
		u := run.TaskBudget.Usage()
		if u.ExperimentsReserved != 0 {
			t.Errorf("终止后不应有未释放预占，实际 %d", u.ExperimentsReserved)
		}
	}
}

// TestGroupDecision_BudgetExhaustedStops 验证预算耗尽时终止。
func TestGroupDecision_BudgetExhaustedStops(t *testing.T) {
	run := &EvolutionRun{State: EvolutionStateRunning}

	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
		GroupID:  "g1",
		Decision: GroupConfirmed,
	}, GroupContext{
		TaskBudgetAvailable: false,
	})

	if reason != StopReasonBudgetExhausted {
		t.Errorf("预算耗尽应终止，实际 %s", reason)
	}
}

// TestGroupDecision_NoImprovementLimitStops 验证连续无改进到上限终止。
func TestGroupDecision_NoImprovementLimitStops(t *testing.T) {
	run := &EvolutionRun{State: EvolutionStateRunning, ConsecutiveNoImprovement: 5}

	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
		GroupID:  "g1",
		Decision: GroupRejected,
	}, GroupContext{
		TaskBudgetAvailable:   true,
		NoImprovementLimitHit: true,
	})

	if reason != StopReasonNoImprovement {
		t.Errorf("连续无改进到上限应终止，实际 %s", reason)
	}
}

// TestGroupDecision_ContinueWhenHealthy 验证健康状态下继续。
func TestGroupDecision_ContinueWhenHealthy(t *testing.T) {
	run := &EvolutionRun{State: EvolutionStateRunning}

	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
		GroupID:            "g1",
		Decision:           GroupConfirmed,
		ContinuationRequest: RequestNextGroup,
	}, GroupContext{
		TaskBudgetAvailable: true,
	})

	if reason != StopReasonNone {
		t.Errorf("健康状态应继续（无终止原因），实际 %s", reason)
	}
}

// TestGroupDecision_ContractMismatchBeatsAll 验证契约不一致压过一切。
func TestGroupDecision_ContractMismatchBeatsAll(t *testing.T) {
	run := &EvolutionRun{State: EvolutionStateRunning}

	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
		GroupID:  "g1",
		Decision: GroupConfirmed,
	}, GroupContext{
		ContractMismatch:    true,
		TaskBudgetAvailable: false, // 预算也耗尽了
	})

	if reason != StopReasonContractInvalid {
		t.Errorf("契约不一致应优先，实际 %s", reason)
	}
}

// TestGroupDecision_IdempotentByGroupID 验证同一组决策重复应用不产生额外效果。
//
// 消息重投、重试、并发消费都可能让同一份决策被处理两次。
// 不做幂等的话，连续无改进计数会被 +2，最优候选可能被回退。
func TestGroupDecision_IdempotentByGroupID(t *testing.T) {
	run := &EvolutionRun{ConsecutiveNoImprovement: 0}

	res := HypothesisGroupResult{GroupID: "g1", Decision: GroupRejected}
	applyGroupDecision(run, res)
	applyGroupDecision(run, res) // 重复投递

	if run.ConsecutiveNoImprovement != 1 {
		t.Errorf("同一组重复应用应只计数一次，实际 %d", run.ConsecutiveNoImprovement)
	}
}
