package production

import "testing"

// TestProductionClosedLoop 验证生产安全闭环（plan.md §12.3 验收）。
//
// 候选晋级 → 风险评估 → 策略决策 → 审批 → 灰度 → SLO 监控 → 异常回滚。
func TestProductionClosedLoop(t *testing.T) {
	// 1. 候选晋级到 Pareto 最优并请求晋级。
	p := &PromotionRequest{ID: "p-1", CandidateID: "cand-1", Status: PromotionExperienced}
	for _, s := range []PromotionStatus{
		PromotionEvaluated, PromotionParetoOptimal, PromotionRequested, PromotionChecking,
	} {
		if err := p.Transition(s); err != nil {
			t.Fatalf("晋级 %s 失败: %v", s, err)
		}
	}

	// 2. 风险评估 + 策略决策：关键组件变更 → R2 → 需审批。
	risk := AssessRisk("COMPONENT_BEHAVIOR", true, false, false)
	if risk != RiskR2 {
		t.Fatalf("关键组件变更应为 R2，实际 %s", risk)
	}
	decision := EvaluatePolicy(risk, true, true, true)
	if decision != PolicyRequireApproval {
		t.Fatalf("R2 应 REQUIRE_APPROVAL，实际 %s", decision)
	}

	// 3. 人工审批（Agent 无权自批，D10 原则一）。
	gate := NewApprovalGate("approver-1")
	if err := gate.Approve("d-1", "approver-1"); err != nil {
		t.Fatalf("审批失败: %v", err)
	}
	if !gate.IsApproved("d-1") {
		t.Fatalf("审批应通过")
	}
	_ = p.Transition(PromotionApprovedStaging)
	_ = p.Transition(PromotionStagingValidated)
	_ = p.Transition(PromotionApprovedProduction)
	_ = p.Transition(PromotionDeploying)

	// 4. 灰度部署（逐阶段）。
	d := &Deployment{ID: "d-1", Status: DeploymentPrepare, Stages: []Stage{{1, 15}, {5, 30}, {20, 60}}}
	for _, s := range []DeploymentStatus{
		DeploymentPrecheck, DeploymentCanaryDeploy, DeploymentHealthCheck, DeploymentObservation,
	} {
		if err := d.Transition(s); err != nil {
			t.Fatalf("灰度 %s 失败: %v", s, err)
		}
	}

	// 5. SLO 监控：发现 P99 超限 → 违规。
	slo := SLO{AvailabilityMin: 99.9, ThroughputMin: 1000, P99Max: 100, ErrorRateMax: 0.01, MemoryMax: 2000}
	ok, violations := EvaluateSLO(true, map[string]float64{
		"availability": 99.95, "throughput": 1100, "p99_latency_ms": 150, "error_rate": 0.005,
	}, slo)
	if ok || len(violations) == 0 {
		t.Fatalf("P99 超限应违规，实际 ok=%v violations=%v", ok, violations)
	}

	// 6. 停止灰度 + 回滚。
	_ = d.Transition(DeploymentRolledBack)
	_ = p.Transition(PromotionRollbackRequired)
	_ = p.Transition(PromotionRolledBack)

	restored := false
	rc := NewRollbackController(
		func() error { restored = true; return nil },
		func() (bool, error) { return true, nil },
	)
	status, err := rc.Execute()
	if err != nil || status != RollbackSucceeded || !restored {
		t.Fatalf("回滚应成功，实际 status=%s err=%v restored=%v", status, err, restored)
	}

	if d.Status != DeploymentRolledBack || p.Status != PromotionRolledBack {
		t.Errorf("最终应回滚，deployment=%s promotion=%s", d.Status, p.Status)
	}
}
