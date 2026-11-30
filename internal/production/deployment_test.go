package production

import (
	"errors"
	"testing"
)

func TestDeploymentGrayRollout(t *testing.T) {
	d := &Deployment{
		ID:     "d-1",
		Status: DeploymentPrepare,
		Stages: []Stage{{Percentage: 1, ObservationMinutes: 15}, {Percentage: 5, ObservationMinutes: 30}},
	}
	chain := []DeploymentStatus{
		DeploymentPrecheck, DeploymentCanaryDeploy, DeploymentHealthCheck,
		DeploymentObservation,
	}
	for _, to := range chain {
		if err := d.Transition(to); err != nil {
			t.Fatalf("合法灰度 %s 被拒绝: %v", to, err)
		}
	}
	// 观察通过，推进阶段（扩大到 5%）。
	if err := d.Advance(); err != nil {
		t.Fatalf("推进阶段失败: %v", err)
	}
	if d.CurrentStage != 1 {
		t.Errorf("应推进到第 1 阶段，实际 %d", d.CurrentStage)
	}
	_ = d.Transition(DeploymentFullRollout)
	_ = d.Transition(DeploymentFinalValidation)
	_ = d.Transition(DeploymentCompleted)
	if d.Status != DeploymentCompleted {
		t.Errorf("应完成，实际 %s", d.Status)
	}
}

func TestDeploymentAbort(t *testing.T) {
	d := &Deployment{ID: "d-1", Status: DeploymentHealthCheck}
	if err := d.Abort(); err != nil {
		t.Fatalf("停止灰度失败: %v", err)
	}
	if d.Status != DeploymentAborted {
		t.Errorf("应 ABORTED，实际 %s", d.Status)
	}
}

func TestEvaluateSLO(t *testing.T) {
	slo := SLO{AvailabilityMin: 99.9, ThroughputMin: 1000, P99Max: 100, ErrorRateMax: 0.01, MemoryMax: 2000}
	ok, v := EvaluateSLO(true, map[string]float64{
		"availability": 99.95, "throughput": 1200, "p99_latency_ms": 80, "error_rate": 0.005, "memory_bytes": 1500,
	}, slo)
	if !ok || len(v) != 0 {
		t.Errorf("满足 SLO 应通过，实际 ok=%v violations=%v", ok, v)
	}
	// P99 超限 → 违规。
	ok2, v2 := EvaluateSLO(true, map[string]float64{
		"availability": 99.95, "throughput": 1200, "p99_latency_ms": 150,
	}, slo)
	if ok2 || len(v2) == 0 || v2[0] != "p99_latency_ms" {
		t.Errorf("P99 超限应违规，实际 ok=%v violations=%v", ok2, v2)
	}
	// 正确性失败 → 违规。
	ok3, _ := EvaluateSLO(false, map[string]float64{}, slo)
	if ok3 {
		t.Errorf("正确性失败应违规")
	}
}

func TestApprovalGate(t *testing.T) {
	g := NewApprovalGate("approver-1")
	if g.IsApproved("d-1") {
		t.Errorf("未审批不应通过")
	}
	if err := g.Approve("d-1", "approver-1"); err != nil {
		t.Fatalf("合法审批者应通过: %v", err)
	}
	if !g.IsApproved("d-1") {
		t.Errorf("审批后应通过")
	}
	if err := g.Reject("d-2", "approver-1"); err != nil {
		t.Fatalf("合法审批者拒绝应通过: %v", err)
	}
	if g.IsApproved("d-2") {
		t.Errorf("拒绝后不应通过")
	}
}

func TestRollbackController(t *testing.T) {
	restored := false
	r := NewRollbackController(
		func() error { restored = true; return nil },
		func() (bool, error) { return true, nil },
	)
	status, err := r.Execute()
	if err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if status != RollbackSucceeded {
		t.Errorf("应回滚成功，实际 %s", status)
	}
	if !restored {
		t.Errorf("应执行恢复")
	}
}

func TestRollbackControllerFailure(t *testing.T) {
	r := NewRollbackController(
		func() error { return errors.New("restore failed") },
		nil,
	)
	if _, err := r.Execute(); err == nil {
		t.Errorf("恢复失败应返回 error")
	}
}
