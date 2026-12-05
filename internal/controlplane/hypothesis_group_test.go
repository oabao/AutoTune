package controlplane

import (
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/statemachine"
)

// ============================================================
// PR ②-1：组协议与证据状态（五个概念不混用）
//
// §4.1 明确要求维护五个概念且不混用：
//
//	原始基线 / 当前接受版本 / 历史最佳 / 本组最佳 / 本轮 Pareto 前沿
//
// 之前 ①-B 只有一个 BestCandidateID 字段，把五个概念压成一个 ——
// 后果是「历史最佳」会随最后一次尝试波动，而 §4.1 要求
// 「退步组不得覆盖当前最优，但必须保留为历史证据（不得删除）」。
// 一个字面量字段做不到「保留但不覆盖」。
// ============================================================

// TestEvolutionEvidenceState_FiveConceptsIndependent 验证五个概念互相独立。
//
// 这条是本节的核心：只要它们能互相覆盖，§4.1 的所有约束都会失效。
func TestEvolutionEvidenceState_FiveConceptsIndependent(t *testing.T) {
	st := NewEvolutionEvidenceState(
		OriginalBaseline{
			BaselineID: "base_1", ContractHash: "sha256:c1",
			EnvironmentHash: "sha256:e1", DatasetVersion: "1.0.0",
			Metrics: map[string]MetricSummary{"latency_p99": {Value: 100}},
			WorkPoint: WorkPoint{InputRate: 1000, Stable: true},
		},
	)

	// 1. 原始基线不可变
	if !st.OriginalBaseline.Immutable {
		t.Error("原始基线必须标记为不可变 —— 它是所有收益计算的起点")
	}

	// 2. 当前接受版本与历史最佳可以同时存在且不同
	//
	// 必须检查返回错误：SetCurrentAccepted 会拒绝不可信版本。
	// 第一版漏了这个检查，导致「接受版本没设进去」被当成
	// 「五个概念能互相覆盖」—— 恰好把测试意图测反了。
	if err := st.SetCurrentAccepted(AcceptedVersion{
		CandidateID: "cand_now", CandidateHash: "h_now",
		EvaluatorID: "eval_1", Verdict: VerdictAccepted,
		EvidenceHash: "evh_now", AcceptedAt: time.Now(),
	}); err != nil {
		t.Fatalf("设置当前接受版本失败：%v", err)
	}
	st.SetHistoricalBest(HistoricalBest{
		CandidateID: "cand_best", CandidateHash: "h_best",
		Score: map[string]float64{"latency_p99": 80},
		AcceptedAt: time.Now().Add(-time.Hour),
		StillDeployed: false,
	})

	if st.CurrentAccepted.CandidateID == st.HistoricalBest.CandidateID {
		t.Fatal("本测试要求两者不同")
	}
	if st.CurrentAccepted.CandidateID != "cand_now" {
		t.Errorf("当前接受版本应为 cand_now，实际 %q", st.CurrentAccepted.CandidateID)
	}
	if st.HistoricalBest.CandidateID != "cand_best" {
		t.Errorf("历史最佳应为 cand_best，实际 %q", st.HistoricalBest.CandidateID)
	}
	// 历史最佳已不部署，但必须保留
	if st.HistoricalBest.StillDeployed {
		t.Error("历史最佳被回滚后 StillDeployed 应为 false")
	}
	if st.HistoricalBest.CandidateID == "" {
		t.Error("历史最佳被回滚后不得删除记录（§4.1：必须保留为历史证据）")
	}

	// 3. 本组最佳与 Pareto 前沿独立
	st.SetGroupBest("grp_1", GroupBest{
		GroupID: "grp_1", CandidateID: "cand_g1",
		Score: map[string]float64{"latency_p99": 95},
	})
	st.SetRoundPareto("round_1", RoundParetoFront{
		RoundID: "round_1", CandidateIDs: []string{"cand_a", "cand_b"},
	})

	// 本组最佳不能覆盖历史最佳
	if st.HistoricalBest.CandidateID != "cand_best" {
		t.Errorf("设置本组最佳不应影响历史最佳，实际 %q", st.HistoricalBest.CandidateID)
	}
	// Pareto 前沿不能覆盖当前接受版本
	if st.CurrentAccepted.CandidateID != "cand_now" {
		t.Errorf("设置 Pareto 不应影响当前接受版本，实际 %q", st.CurrentAccepted.CandidateID)
	}
	if got := st.GroupBest["grp_1"].CandidateID; got != "cand_g1" {
		t.Errorf("本组最佳应为 cand_g1，实际 %q", got)
	}
	if got := st.RoundPareto["round_1"]; len(got.CandidateIDs) != 2 {
		t.Errorf("Pareto 前沿应有 2 个候选，实际 %d", len(got.CandidateIDs))
	}
}

// TestEvolutionEvidenceState_RejectsMutationOfBaseline 验证原始基线不可修改。
//
// 原始基线是所有收益计算的起点。允许修改的话，「优化了多少」
// 这个数字可以随时被调整 —— 那就不是度量，是宣称。
func TestEvolutionEvidenceState_RejectsMutationOfBaseline(t *testing.T) {
	st := NewEvolutionEvidenceState(OriginalBaseline{
		BaselineID: "base_1", ContractHash: "sha256:c1",
		Metrics: map[string]MetricSummary{"latency_p99": {Value: 100}},
	})

	err := st.MutateOriginalBaseline(func(b *OriginalBaseline) {
		b.Metrics["latency_p99"] = MetricSummary{Value: 200}
	})
	if err == nil {
		t.Fatal("修改原始基线应被拒绝")
	}
	if !strings.Contains(err.Error(), "不可变") {
		t.Errorf("错误应说明基线不可变，实际 %q", err.Error())
	}
	// 值必须没变
	if got := st.OriginalBaseline.Metrics["latency_p99"].Value; got != 100 {
		t.Errorf("基线值不应被改动，实际 %v", got)
	}
}

// TestAcceptedVersion_RequiresTrustedVerdict 验证当前接受版本必须有可信判定。
//
// §4.1：「当前最优只能由 Evaluator 根据可信结果更新」。
// 缺 Evaluator 签名或证据引用时，任何来源都不能推进当前接受版本。
func TestAcceptedVersion_RequiresTrustedVerdict(t *testing.T) {
	cases := []struct {
		name string
		v    AcceptedVersion
	}{
		{
			name: "缺 Evaluator",
			v:    AcceptedVersion{CandidateID: "c1", Verdict: VerdictAccepted, EvidenceHash: "h"},
		},
		{
			name: "缺证据",
			v:    AcceptedVersion{CandidateID: "c1", EvaluatorID: "eval_1", Verdict: VerdictAccepted},
		},
		{
			name: "判定不是 ACCEPTED",
			v:    AcceptedVersion{CandidateID: "c1", EvaluatorID: "eval_1", Verdict: VerdictRegression, EvidenceHash: "h"},
		},
		{
			name: "缺候选",
			v:    AcceptedVersion{EvaluatorID: "eval_1", Verdict: VerdictAccepted, EvidenceHash: "h"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.v.Validate(); err == nil {
				t.Error("不可信的接受版本应被拒绝")
			}
		})
	}

	// 完整的可以通过
	good := AcceptedVersion{
		CandidateID: "c1", CandidateHash: "h1",
		EvaluatorID: "eval_1", Verdict: VerdictAccepted, EvidenceHash: "evh",
	}
	if err := good.Validate(); err != nil {
		t.Errorf("可信的接受版本不应报错：%v", err)
	}
}

// TestHypothesisGroupInput_Validates 验证组输入契约的前置校验。
//
// ② 拿到的组预算必须是 ①-B 分配的子池，不是任务级根池。
// 拿到根池意味着 ② 能改任务级预算 —— 那 ①-B 就失去了
// 「这组花了多少」的唯一账本。
func TestHypothesisGroupInput_Validates(t *testing.T) {
	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 100})
	child, err := root.AllocateChild("grp_1", BudgetVector{Experiments: 20})
	if err != nil {
		t.Fatalf("分配失败：%v", err)
	}

	base := HypothesisGroupInput{
		RunID:   "evo_1",
		GroupNo: 1,
		GroupID: "grp_1",
		Entry: EvolutionEntry{
			EntryID:      "entry_1",
			ContractHash: "sha256:c1",
			Baseline:     &BaselineSnapshot{BaselineID: "base_1", Confirmed: true},
		},
		GroupBudget: child,
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("合法的组输入不应报错：%v", err)
	}

	// 传根池（无父）应被拒绝
	bad := base
	bad.GroupBudget = root
	if err := bad.Validate(); err == nil {
		t.Error("传任务级根池应被拒绝：② 不得访问任务级预算")
	} else if !strings.Contains(err.Error(), "任务级") {
		t.Errorf("错误应指出不该传任务级池，实际 %q", err.Error())
	}

	// 缺契约 hash
	bad2 := base
	bad2.Entry.ContractHash = ""
	if err := bad2.Validate(); err == nil {
		t.Error("缺契约 hash 应被拒绝")
	}

	// 缺基线
	bad3 := base
	bad3.Entry.Baseline = nil
	if err := bad3.Validate(); err == nil {
		t.Error("缺基线应被拒绝：没有比较起点就无从判定改进")
	}
}

// TestHypothesisGroupRecord_ImmutableAudit 验证组记录是完整审计对象。
//
// HypothesisGroupResult 只回答「这组结果是什么」（给 ①-B 的控制输入），
// HypothesisGroupRecord 要回答「这组试了什么、为什么这么试」——
// 后者是 ③ 和搜索模型学习的依据，也是事后复盘的唯一材料。
func TestHypothesisGroupRecord_ImmutableAudit(t *testing.T) {
	rec := HypothesisGroupRecord{
		RunID:         "evo_1",
		GroupNo:       1,
		GroupID:       "grp_1",
		InputDigest:   "sha256:input",
		Hypotheses:    []HypothesisRecord{{HypothesisID: "hyp_1", Claim: "减少拷贝"}},
		Strategy:      ExploreExploit,
		StrategyVersion: "meta-v3",
		StopPolicy: GroupStopPolicy{
			MaxCandidates: 8, MaxRounds: 3, BaselineEveryN: 2,
		},
		EvidenceRefs: []string{"ev_1", "ev_2"},
		Result: HypothesisGroupResult{
			GroupID: "grp_1", Decision: GroupConfirmed, AcceptedCount: 1,
		},
	}

	if err := rec.Validate(); err != nil {
		t.Fatalf("完整记录不应报错：%v", err)
	}

	// 缺策略版本：事后无法复现「为什么选了这套策略」
	bad := rec
	bad.StrategyVersion = ""
	if err := bad.Validate(); err == nil {
		t.Error("缺策略版本应被拒绝 —— 无法复现策略选择依据")
	}

	// 缺输入摘要：无法证明「这组是基于什么状态算出来的」
	bad2 := rec
	bad2.InputDigest = ""
	if err := bad2.Validate(); err == nil {
		t.Error("缺输入摘要应被拒绝")
	}

	// 缺结果
	bad3 := rec
	bad3.Result.GroupID = ""
	if err := bad3.Validate(); err == nil {
		t.Error("缺结果应被拒绝")
	}
}

// TestGroupStopPolicy_BaselineEveryN 验证基线重测周期按 §7.6 计算。
//
// N = min(20, max(1, ceil(totalCandidateBudget/10)))
//
// 上下限都有意义：
//   - 下限 1：预算极小时也得至少测一次，否则基线漂移无从发现
//   - 上限 20：预算极大时不必每几个候选就重测，那会挤占实验预算
func TestGroupStopPolicy_BaselineEveryN(t *testing.T) {
	cases := []struct {
		budget int
		want   int
	}{
		{0, 1},     // 极小额：下限 1
		{1, 1},     // ceil(0.1)=1
		{10, 1},    // ceil(1)=1
		{11, 2},    // ceil(1.1)=2
		{100, 10},  // ceil(10)=10
		{200, 20},  // ceil(20)=20
		{500, 20},  // 上限 20
		{10000, 20}, // 上限 20
	}
	for _, c := range cases {
		if got := BaselineEveryN(c.budget); got != c.want {
			t.Errorf("预算 %d 的基线重测周期应为 %d，实际 %d", c.budget, c.want, got)
		}
	}
}

// TestHypothesisStatus_FourTerminal 验证假设终态只有四种（§4.2）。
func TestHypothesisStatus_FourTerminal(t *testing.T) {
	all := []HypothesisStatus{
		HypothesisAccepted, HypothesisRejected,
		HypothesisInconclusive, HypothesisVoid,
	}
	seen := map[HypothesisStatus]bool{}
	for _, s := range all {
		if s == "" {
			t.Error("终态不能为空串")
		}
		if seen[s] {
			t.Errorf("终态 %s 重复", s)
		}
		seen[s] = true
	}
	if len(seen) != 4 {
		t.Errorf("§4.2 规定只有 4 种终态，实际 %d 种", len(seen))
	}

	// IsTerminal 必须只对这四个返回 true
	for _, s := range all {
		if !s.IsTerminal() {
			t.Errorf("%s 应是终态", s)
		}
	}
	if HypothesisStatus("PENDING").IsTerminal() {
		t.Error("PENDING 不应是终态")
	}
}

// TestCandidateRoundResult_Categories 验证候选轮结果分类完整。
//
// 六类必须分清，尤其：
//
//	REGRESSION            → 真的试过、真的变差（计入失败）
//	INCONCLUSIVE          → 数据不足（不计入失败）
//	INVALID               → 实验本身无效（不计入失败）
//	INFRASTRUCTURE_INVALID→ 机器/环境问题（不计入失败）
//	DEPENDENCY_SATURATED  → 依赖到瓶颈（不计入失败）
//
// 只留「好/坏」两分类的话，环境抖动会被当成「方案不行」，
// 几十组之后系统就断定「没有优化空间」—— 而实际一次都没试成。
func TestCandidateRoundResult_Categories(t *testing.T) {
	cases := []struct {
		status       CandidateRoundStatus
		countsAsFail bool
		isValid      bool
	}{
		{CandidateAccepted, false, true},
		{CandidateRegression, true, true},
		{CandidateInconclusive, false, true},
		{CandidateInvalid, false, false},
		{CandidateInfraInvalid, false, false},
		{CandidateDependencySaturated, false, false},
	}

	for _, c := range cases {
		t.Run(string(c.status), func(t *testing.T) {
			if got := c.status.CountsAsFailure(); got != c.countsAsFail {
				t.Errorf("%s 的 CountsAsFailure 应为 %v，实际 %v", c.status, c.countsAsFail, got)
			}
			if got := c.status.IsValidExperiment(); got != c.isValid {
				t.Errorf("%s 的 IsValidExperiment 应为 %v，实际 %v", c.status, c.isValid, got)
			}
		})
	}
}

// TestEvolutionEvidenceState_SnapshotRoundTrip 验证证据状态可持久化。
//
// 不能持久化的话，①-B 重启后无法回答「上一组的最优是什么」，
// ② 只能从零开始 —— 搜索模型永远学不到东西。
func TestEvolutionEvidenceState_SnapshotRoundTrip(t *testing.T) {
	st := NewEvolutionEvidenceState(OriginalBaseline{
		BaselineID: "base_1", Metrics: map[string]MetricSummary{"m": {Value: 100}},
	})
	st.SetCurrentAccepted(AcceptedVersion{
		CandidateID: "c_now", EvaluatorID: "e1", Verdict: VerdictAccepted, EvidenceHash: "h1",
	})
	st.SetHistoricalBest(HistoricalBest{CandidateID: "c_best", Score: map[string]float64{"m": 80}})
	st.SetGroupBest("grp_1", GroupBest{GroupID: "grp_1", CandidateID: "c_g1"})
	st.SetRoundPareto("r1", RoundParetoFront{RoundID: "r1", CandidateIDs: []string{"a"}})

	snap := st.Snapshot()
	restored := RestoreEvolutionEvidenceState(snap)

	if restored.OriginalBaseline.BaselineID != "base_1" {
		t.Errorf("基线 ID 应保留，实际 %q", restored.OriginalBaseline.BaselineID)
	}
	if restored.CurrentAccepted.CandidateID != "c_now" {
		t.Errorf("当前接受版本应保留，实际 %q", restored.CurrentAccepted.CandidateID)
	}
	if restored.HistoricalBest.CandidateID != "c_best" {
		t.Errorf("历史最佳应保留，实际 %q", restored.HistoricalBest.CandidateID)
	}
	if got := restored.GroupBest["grp_1"].CandidateID; got != "c_g1" {
		t.Errorf("本组最佳应保留，实际 %q", got)
	}
	if got := restored.RoundPareto["r1"]; len(got.CandidateIDs) != 1 {
		t.Errorf("Pareto 应保留，实际 %d 个候选", len(got.CandidateIDs))
	}
	// 恢复后基线仍不可变
	if !restored.OriginalBaseline.Immutable {
		t.Error("恢复后基线仍应标记不可变")
	}
}

var _ = statemachine.New

// TestRestoreEvolutionEvidenceState_ForcesImmutable 验证恢复时强制基线不可变。
//
// 快照可能来自被篡改的地方（手工改库、导入旧数据、跨环境拷贝）。
// 不强制的话，一条 Immutable=false 的记录会让基线变成可改的 ——
// 而基线一旦可改，「优化了多少」就不再是度量。
func TestRestoreEvolutionEvidenceState_ForcesImmutable(t *testing.T) {
	// 构造一份「被篡改过」的快照：Immutable 显式为 false
	snap := EvidenceStateSnapshot{
		OriginalBaseline: OriginalBaseline{
			BaselineID: "base_1",
			Metrics:    map[string]MetricSummary{"m": {Value: 100}},
			Immutable:  false, // 被篡改
		},
	}

	restored := RestoreEvolutionEvidenceState(snap)
	if !restored.OriginalBaseline.Immutable {
		t.Error("恢复时必须强制把基线标回不可变，否则被篡改的快照会让基线变成可改的")
	}

	// 即使值本身被改了，也只能靠 Immutable 标记拦住后续修改
	if err := restored.MutateOriginalBaseline(func(b *OriginalBaseline) {
		b.Metrics["m"] = MetricSummary{Value: 999}
	}); err == nil {
		t.Error("恢复后的基线仍应拒绝修改")
	}
}

// TestBaselineEveryN_ZeroBudget 验证零预算时至少为 1。
//
// ceil(0/10) = 0，若无下限会返回 0 ——
// 而「每 0 个候选重测一次」在业务上无意义（除零或永不重测）。
func TestBaselineEveryN_ZeroBudget(t *testing.T) {
	for _, b := range []int{0, -5} {
		if got := BaselineEveryN(b); got != 1 {
			t.Errorf("预算 %d 的基线重测周期应为 1（下限），实际 %d", b, got)
		}
	}
}
