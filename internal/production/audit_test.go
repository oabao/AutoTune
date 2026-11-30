package production

import (
	"errors"
	"testing"
)

// QA 回归：Agent 不能自行批准生产变更（D10 原则一）。
func TestAgentCannotSelfApprove(t *testing.T) {
	g := NewApprovalGate("approver-human")
	if err := g.Approve("d-1", "agent-bob"); !errors.Is(err, ErrNotApprover) {
		t.Errorf("Agent 审批应返回 ErrNotApprover，实际: %v", err)
	}
	if g.IsApproved("d-1") {
		t.Errorf("Agent 审批不应生效")
	}
	// 合法审批者可通过。
	if err := g.Approve("d-1", "approver-human"); err != nil {
		t.Errorf("合法审批者应通过: %v", err)
	}
	if !g.IsApproved("d-1") {
		t.Errorf("合法审批后应通过")
	}
}

// QA 回归：审批记录应保留审批者身份（可审计「谁批的」）。
func TestApprovalRecordsApprover(t *testing.T) {
	g := NewApprovalGate("human-1")
	_ = g.Approve("d-1", "human-1")
	rec, ok := g.GetApproval("d-1")
	if !ok || rec.ApproverID != "human-1" || rec.Decision != ApprovalGranted {
		t.Errorf("审批记录应含审批者身份，实际 %+v", rec)
	}
	if rec.At.IsZero() {
		t.Errorf("审批记录应含时间")
	}
}

// QA 回归：状态转换应产生审计事件（可追溯）。
func TestTransitionAuditRecorded(t *testing.T) {
	p := &PromotionRequest{ID: "p-1", Status: PromotionExperienced}
	_ = p.Transition(PromotionEvaluated)
	if len(p.AuditLog) != 1 {
		t.Fatalf("状态转换应产生 1 条审计事件，实际 %d", len(p.AuditLog))
	}
	ev := p.AuditLog[0]
	if ev.From != PromotionExperienced || ev.To != PromotionEvaluated {
		t.Errorf("审计事件前后状态错误: %+v", ev)
	}
	if ev.At.IsZero() {
		t.Errorf("审计事件应含时间")
	}
}

// QA 回归：未知风险不得默认放行（D10 §4.4）。
func TestUnknownRiskRejected(t *testing.T) {
	for _, risk := range []RiskLevel{"", "UNKNOWN", "R4"} {
		if d := EvaluatePolicy(risk, true, true, true); d == PolicyAutoApprove {
			t.Errorf("未知风险 %q 不应 AUTO_APPROVE", risk)
		}
	}
}

// QA 回归：回滚状态核对不可跳过（verify 缺失 → 失败）。
func TestRollbackVerifyRequired(t *testing.T) {
	r := NewRollbackController(func() error { return nil }, nil)
	status, err := r.Execute()
	if err == nil && status != RollbackFailed {
		t.Errorf("verify 缺失应 ROLLBACK_FAILED，实际 status=%s err=%v", status, err)
	}
}

// QA 回归：CHECKING → REJECTED 应合法（D10 §3.2）。
func TestCheckingToRejected(t *testing.T) {
	p := &PromotionRequest{ID: "p-1", Status: PromotionChecking}
	if err := p.Transition(PromotionRejected); err != nil {
		t.Errorf("CHECKING→REJECTED 应合法: %v", err)
	}
}

// QA 回归：SLO 关键指标缺失不应静默放行。
func TestSLOStrictOnMissingMetric(t *testing.T) {
	slo := SLO{AvailabilityMin: 99.9, ThroughputMin: 1000}
	ok, v := EvaluateSLO(true, map[string]float64{}, slo)
	if ok {
		t.Errorf("关键指标缺失不应放行，实际 ok=%v violations=%v", ok, v)
	}
}

// QA 回归：Advance 应建模多阶段灰度（推进到下一阶段，末尾返回错误）。
func TestAdvanceStages(t *testing.T) {
	d := &Deployment{
		ID: "d-1", Status: DeploymentObservation,
		Stages: []Stage{{1, 15}, {5, 30}},
	}
	if err := d.Advance(); err != nil {
		t.Fatalf("推进阶段失败: %v", err)
	}
	if d.CurrentStage != 1 {
		t.Errorf("应推进到第 1 阶段，实际 %d", d.CurrentStage)
	}
	// 已到最后阶段，再推进应报错。
	if err := d.Advance(); err == nil {
		t.Errorf("已到最后阶段，Advance 应报错")
	}
}
