package controlplane

import (
	"context"
	"strings"
	"testing"

	"rsi-platform/internal/experiment"
	"rsi-platform/internal/knowledge"
)

// 本文件覆盖 ④-7d 的四个节点：
//
//	节点 4  prepare_inputs                —— 透传占位（与节点 20 同类）
//	节点 19 abandon_candidate_if_exhausted —— 候选耗尽判定
//	节点 22 persist_evidence              —— 证据落库
//	节点 23 submit_to_candidate_manager   —— 本轮提交
//
// 节点 4 的定位经过 codex 两轮才定下来（它先自相矛盾），最终结论：
// 当前代码里「候选快照完整性」由节点 2 负责、「候选源码写入 source/」
// 由节点 5 负责，另行检查文件存在只是重复。因此它是**透传占位**，
// 但必须如实声明「本阶段无独立职责」，不能谎称"已验证"。

// ---------- 节点 4 prepare_inputs ----------

// TestNode4DeclaresDelegationNotVerification 验证节点 4 声明的是
// 「输入由上游覆盖」而不是「输入已验证」。
//
// 关键断言是**机器码**。判 PASSED + 空码等于宣称"这里检查通过"，
// 而实际上什么都没检查 —— 报告里会出现一个不存在的验证环节。
func TestNode4DeclaresDelegationNotVerification(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{})
	_, st, code, reason := h(nil, experiment.NodePrepareInputs)

	if st != experiment.NodePassed {
		t.Fatalf("透传占位应 PASSED，实际 %s（%s：%s）", st, code, reason)
	}
	if code != "INPUTS_PREPARED_UPSTREAM" {
		t.Fatalf("机器码 = %q，期望 INPUTS_PREPARED_UPSTREAM（不得留空冒充已校验）", code)
	}
	if !strings.Contains(reason, "节点 2") || !strings.Contains(reason, "节点 5") {
		t.Fatalf("说明必须指出真实责任方，实际 %q", reason)
	}
}

// ---------- 节点 19 abandon_candidate_if_exhausted ----------

// TestNode19AbandonsWhenBudgetExhausted 验证预算耗尽时放弃候选。
//
// 判定依据是预算句柄的 Available()，不是「最后一次失败」——
// 只看最后一次失败会把「偶发失败」误判成「候选不行」。
func TestNode19AbandonsWhenBudgetExhausted(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Abandon: AbandonDeps{
			Budget:   exhaustedBudgetHandle(t),
			AllowRetry: true,
		},
	})
	_, st, code, reason := h(nil, experiment.NodeAbandonCandidate)

	if st != experiment.NodeFailed {
		t.Fatalf("预算耗尽应 FAILED（放弃候选），实际 %s（%s：%s）", st, code, reason)
	}
	if code != "CANDIDATE_EXHAUSTED" {
		t.Fatalf("机器码 = %q", code)
	}
}

// TestNode19KeepsCandidateWhenBudgetRemains 是对照组。
//
// 没有这一条，把节点 19 写成「一律放弃」也能让上一条通过 ——
// 而一律放弃会把还有预算的好候选全部扔掉。
func TestNode19KeepsCandidateWhenBudgetRemains(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Abandon: AbandonDeps{
			Budget:   freshBudgetHandle(t),
			AllowRetry: true,
		},
	})
	_, st, code, reason := h(nil, experiment.NodeAbandonCandidate)

	if st != experiment.NodeSkipped {
		t.Fatalf("预算未耗尽应 SKIPPED（不放弃），实际 %s（%s：%s）", st, code, reason)
	}
}

// TestNode19BlocksWithoutBudgetHandle 验证缺预算事实时不猜。
func TestNode19BlocksWithoutBudgetHandle(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Abandon: AbandonDeps{AllowRetry: true},
	})
	_, st, code, _ := h(nil, experiment.NodeAbandonCandidate)
	if st != experiment.NodeBlocked {
		t.Fatalf("无预算句柄应 BLOCKED，实际 %s", st)
	}
	if code != "BUDGET_HANDLE_MISSING" {
		t.Fatalf("机器码 = %q", code)
	}
}

// ---------- 节点 22 persist_evidence ----------

// TestNode22PersistsEvidenceAndIsReadableBack 验证证据真的落库。
//
// 断言方式是**从仓储读回来**，而不是只看节点返回 PASSED ——
// 「返回 PASSED」无法区分「真写了」与「什么都没做就返回」。
func TestNode22PersistsEvidenceAndIsReadableBack(t *testing.T) {
	store := knowledge.NewStore()
	h := NewStageHandler(context.Background(), StageDeps{
		Evidence: EvidenceDeps{
			Store:        store,
			ExperimentID: "exp-1",
			CandidateID:  "cand-1",
			ArtifactIDs:  []string{"art-1"},
			Samples: []experiment.MetricSample{
				experiment.NewMetricSample(1, map[string]float64{"latency": 12}),
			},
		},
	})

	out, st, code, reason := h(nil, experiment.NodePersistEvidence)
	if st != experiment.NodePassed {
		t.Fatalf("证据落库应 PASSED，实际 %s（%s：%s）", st, code, reason)
	}

	so := out.(*StageOutput)
	if len(so.EvidenceIDs) != 1 {
		t.Fatalf("应产出 1 条证据 ID，实际 %d", len(so.EvidenceIDs))
	}

	// 从仓储读回
	got, err := store.Get(so.EvidenceIDs[0])
	if err != nil {
		t.Fatalf("读回证据失败: %v", err)
	}
	if got.Type != knowledge.TypeRawEvidence {
		t.Fatalf("证据类型 = %s，期望 RAW_EVIDENCE（实验原始证据不得写成已验证知识）", got.Type)
	}
	if got.Confidence.Level != knowledge.K0Raw {
		t.Fatalf("可信度 = %s，期望 K0（原始证据不能自我拔高）", got.Confidence.Level)
	}
	if len(got.Evidence.SourceExperimentIDs) != 1 || got.Evidence.SourceExperimentIDs[0] != "exp-1" {
		t.Fatalf("证据未关联实验: %+v", got.Evidence)
	}
}

// TestNode22BlockedWithoutStore 验证缺仓储时不假装存了。
func TestNode22BlockedWithoutStore(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Evidence: EvidenceDeps{ExperimentID: "exp-1"},
	})
	_, st, code, _ := h(nil, experiment.NodePersistEvidence)
	if st != experiment.NodeBlocked {
		t.Fatalf("无仓储应 BLOCKED，实际 %s", st)
	}
	if code != "EVIDENCE_STORE_MISSING" {
		t.Fatalf("机器码 = %q", code)
	}
}

// ---------- 节点 23 submit_to_candidate_manager ----------

// TestNode23SubmitsRoundAndIsReadableBack 验证本轮提交真的进了 Store。
func TestNode23SubmitsRoundAndIsReadableBack(t *testing.T) {
	store := NewRoundSubmissionStore()
	items := []CandidateRoundItem{
		{CandidateID: "c1", Status: CandidateAccepted},
		{CandidateID: "c2", Status: CandidateRegression},
	}
	h := NewStageHandler(context.Background(), StageDeps{
		CandidateManager: CandidateManagerDeps{
			Store:   store,
			RoundID: "round-1",
			GroupID: "group-1",
		},
	})

	so := &StageOutput{CandidateRoundItems: items}
	out, st, code, reason := h(so, experiment.NodeSubmitToCandidateMgr)
	if st != experiment.NodePassed {
		t.Fatalf("提交应 PASSED，实际 %s（%s：%s）", st, code, reason)
	}

	agg, ok := store.Aggregate("round-1")
	if !ok {
		t.Fatal("提交后 Aggregate 拿不到轮次 —— 说明根本没进 Store")
	}
	if agg.CandidateCount != len(items) {
		t.Fatalf("聚合候选数 = %d，期望 %d", agg.CandidateCount, len(items))
	}

	mo := out.(*StageOutput)
	if mo.SubmissionAggregate == nil {
		t.Fatal("应带出聚合结果供下游使用")
	}
	// 必须断言**内容**，不只是非 nil：
	// 只断言非 nil 时，填入一个空结构体也能过（变异 I10 未检出）。
	if mo.SubmissionAggregate.RoundID != "round-1" || mo.SubmissionAggregate.GroupID != "group-1" {
		t.Fatalf("聚合结果的轮次/分组不符: %+v", mo.SubmissionAggregate)
	}
	if mo.SubmissionAggregate.AcceptedCount != 1 || mo.SubmissionAggregate.RegressionCount != 1 {
		t.Fatalf("聚合结果的状态计数不符（未真的读回 Store）: %+v", mo.SubmissionAggregate)
	}
}

// TestNode23BlockedWithoutRequiredFields 验证缺必需字段时不提交半份数据。
//
// 提交半份数据比不提交更糟：③ 收到不完整的轮次会按它做淘汰决策，
// 而缺失的候选就这样被静默剔除。
func TestNode23BlockedWithoutRequiredFields(t *testing.T) {
	cases := []struct {
		name  string
		deps  CandidateManagerDeps
		items []CandidateRoundItem
		code  string
	}{
		{
			name:  "缺 Store",
			deps:  CandidateManagerDeps{RoundID: "r1", GroupID: "g1"},
			items: []CandidateRoundItem{{CandidateID: "c1"}},
			code:  "SUBMISSION_INPUT_MISSING",
		},
		{
			name:  "缺 RoundID",
			deps:  CandidateManagerDeps{Store: NewRoundSubmissionStore(), GroupID: "g1"},
			items: []CandidateRoundItem{{CandidateID: "c1"}},
			code:  "SUBMISSION_INPUT_MISSING",
		},
		{
			name:  "缺 GroupID",
			deps:  CandidateManagerDeps{Store: NewRoundSubmissionStore(), RoundID: "r1"},
			items: []CandidateRoundItem{{CandidateID: "c1"}},
			code:  "SUBMISSION_INPUT_MISSING",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := NewStageHandler(context.Background(), StageDeps{CandidateManager: c.deps})
			so := &StageOutput{CandidateRoundItems: c.items}
			_, st, code, _ := h(so, experiment.NodeSubmitToCandidateMgr)
			if st != experiment.NodeBlocked {
				t.Fatalf("状态 = %s，期望 BLOCKED", st)
			}
			if code != c.code {
				t.Fatalf("机器码 = %q，期望 %q", code, c.code)
			}
		})
	}
}

// TestNode23EmptyRoundIsSkippedNotSubmitted 验证空轮次不冒充成功提交。
func TestNode23EmptyRoundIsSkippedNotSubmitted(t *testing.T) {
	store := NewRoundSubmissionStore()
	h := NewStageHandler(context.Background(), StageDeps{
		CandidateManager: CandidateManagerDeps{
			Store: store, RoundID: "round-1", GroupID: "group-1",
		},
	})
	_, st, code, _ := h(&StageOutput{}, experiment.NodeSubmitToCandidateMgr)
	if st != experiment.NodeSkipped {
		t.Fatalf("空轮次应 SKIPPED，实际 %s", st)
	}
	if code != "EMPTY_ROUND" {
		t.Fatalf("机器码 = %q", code)
	}
	if _, ok := store.Aggregate("round-1"); ok {
		t.Fatal("空轮次不应真的提交进 Store")
	}
}

// freshBudgetHandle 造一个有余额的候选预算句柄。
func freshBudgetHandle(t *testing.T) *CandidateBudgetHandle {
	t.Helper()
	pool := NewBudgetPool("cand:c1", "candidate", BudgetVector{Experiments: 3, Retries: 1})
	h, err := AllocateCandidateBudget(pool, CandidateRecord{
		Identity: CandidateIdentity{CandidateID: "c1", LogicalID: "C1", RootID: "C1"},
		Frozen:   true,
	})
	if err != nil {
		t.Fatalf("分配预算句柄: %v", err)
	}
	return h
}

// exhaustedBudgetHandle 造一个余额为零的候选预算句柄。
//
// 通过**真实预占-提交**把额度用光，而不是构造一个 Available 返回 0 的
// 假句柄 —— 后者测的是夹具，不是产品里那段判定逻辑。
func exhaustedBudgetHandle(t *testing.T) *CandidateBudgetHandle {
	t.Helper()
	pool := NewBudgetPool("cand:c2", "candidate", BudgetVector{Experiments: 1, Retries: 0})
	h, err := AllocateCandidateBudget(pool, CandidateRecord{
		Identity: CandidateIdentity{CandidateID: "c2", LogicalID: "C2", RootID: "C2"},
		Frozen:   true,
	})
	if err != nil {
		t.Fatalf("分配预算句柄: %v", err)
	}
	res, err := h.ReserveExperiment("exp-x")
	if err != nil {
		t.Fatalf("预占实验: %v", err)
	}
	if err := h.CommitExperiment(res); err != nil {
		t.Fatalf("提交实验: %v", err)
	}
	if avail := h.Available(); avail.Experiments != 0 {
		t.Fatalf("夹具没把额度用光：剩余 %d", avail.Experiments)
	}
	return h
}

// TestNode19AbandonsWhenRetryNotAllowed 覆盖「预算还有余额但不许重试」。
//
// 这条分支是「阻断决策」与「责任归属」分离的落点：
// 预算是**能不能再试**，AllowRetry 是**该不该再试**。
// 两个条件都要看 —— 只看预算会让「候选代码 panic 这类不可重试的失败」
// 在还有余额时被无限重试。
//
// 加这条测试前，把 `&& deps.Abandon.AllowRetry` 删掉全套测试仍绿
// （变异 I2 未检出），说明这个分支此前一次都没被执行到。
func TestNode19AbandonsWhenRetryNotAllowed(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Abandon: AbandonDeps{
			Budget:     freshBudgetHandle(t), // 预算充足
			AllowRetry: false,                // 但这类失败不可重试
		},
	})
	_, st, code, reason := h(nil, experiment.NodeAbandonCandidate)

	if st != experiment.NodeFailed {
		t.Fatalf("预算充足但不可重试时应放弃，实际 %s（%s：%s）", st, code, reason)
	}
	if code != "CANDIDATE_EXHAUSTED" {
		t.Fatalf("机器码 = %q", code)
	}
}
