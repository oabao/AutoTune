package production

import (
	"errors"
	"testing"
)

func TestPromotionValidChain(t *testing.T) {
	p := &PromotionRequest{ID: "p-1", Status: PromotionExperienced}
	chain := []PromotionStatus{
		PromotionEvaluated,
		PromotionParetoOptimal,
		PromotionRequested,
		PromotionChecking,
		PromotionApprovedStaging,
		PromotionStagingValidated,
		PromotionApprovedProduction,
		PromotionDeploying,
		PromotionProductionValidated,
		PromotionProductionActive,
	}
	for _, to := range chain {
		if err := p.Transition(to); err != nil {
			t.Fatalf("合法晋级 %s 被拒绝: %v", to, err)
		}
	}
	if p.Status != PromotionProductionActive {
		t.Errorf("最终状态应为 PRODUCTION_ACTIVE，实际 %s", p.Status)
	}
}

func TestPromotionInvalidTransition(t *testing.T) {
	p := &PromotionRequest{ID: "p-1", Status: PromotionExperienced}
	if err := p.Transition(PromotionProductionActive); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("非法晋级应返回 ErrInvalidTransition，实际: %v", err)
	}
}

func TestPromotionAbnormalTransition(t *testing.T) {
	p := &PromotionRequest{ID: "p-1", Status: PromotionChecking}
	// 晋级检查可进入异常态。
	if err := p.Transition(PromotionCompatibilityFailed); err != nil {
		t.Errorf("检查态进入 COMPATIBILITY_FAILED 应合法: %v", err)
	}
}

func TestAssessRisk(t *testing.T) {
	cases := []struct {
		name          string
		changeType    string
		restart       bool
		dataAffecting bool
		sourceChange  bool
		want          RiskLevel
	}{
		{"低风险参数", "RUNTIME_CONFIG", false, false, false, RiskR0},
		{"普通参数重启", "RUNTIME_CONFIG", true, false, false, RiskR1},
		{"关键组件", "COMPONENT_BEHAVIOR", true, false, false, RiskR2},
		{"数据影响", "RUNTIME_CONFIG", false, true, false, RiskR3},
		{"源码替换", "SOURCE_CHANGE", true, false, true, RiskR3},
	}
	for _, c := range cases {
		got := AssessRisk(c.changeType, c.restart, c.dataAffecting, c.sourceChange)
		if got != c.want {
			t.Errorf("%s: AssessRisk = %s, want %s", c.name, got, c.want)
		}
	}
}

func TestEvaluatePolicy(t *testing.T) {
	// R0 低风险 + 全通过 → 自动放行。
	if d := EvaluatePolicy(RiskR0, true, true, true); d != PolicyAutoApprove {
		t.Errorf("R0 全通过应 AUTO_APPROVE，实际 %s", d)
	}
	// R2 关键组件 → 需审批。
	if d := EvaluatePolicy(RiskR2, true, true, true); d != PolicyRequireApproval {
		t.Errorf("R2 应 REQUIRE_APPROVAL，实际 %s", d)
	}
	// 正确性失败 → 拒绝。
	if d := EvaluatePolicy(RiskR0, false, true, true); d != PolicyReject {
		t.Errorf("正确性失败应 REJECT，实际 %s", d)
	}
	// 不可回滚 → 拒绝。
	if d := EvaluatePolicy(RiskR1, true, true, false); d != PolicyReject {
		t.Errorf("不可回滚应 REJECT，实际 %s", d)
	}
}
