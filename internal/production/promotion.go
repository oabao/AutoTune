// Package production 实现 Production Optimization Plane（D10）。
//
// 负责候选晋级、风险评级、策略决策、审批、灰度部署、SLO 评价与回滚，
// 建立 RSI 的生产安全闭环（实验候选 → 安全部署 → 生产验证 → 异常回滚）。
package production

import (
	"errors"
	"fmt"
	"time"
)

// PromotionStatus 是候选晋级状态（D10 §3.2）。
type PromotionStatus string

const (
	PromotionExperienced         PromotionStatus = "EXPERIMENTED"
	PromotionEvaluated           PromotionStatus = "EVALUATED"
	PromotionParetoOptimal       PromotionStatus = "PARETO_OPTIMAL"
	PromotionRequested           PromotionStatus = "PROMOTION_REQUESTED"
	PromotionChecking            PromotionStatus = "PROMOTION_CHECKING"
	PromotionApprovedStaging     PromotionStatus = "APPROVED_FOR_STAGING"
	PromotionStagingValidated    PromotionStatus = "STAGING_VALIDATED"
	PromotionApprovedProduction  PromotionStatus = "APPROVED_FOR_PRODUCTION"
	PromotionDeploying           PromotionStatus = "DEPLOYING"
	PromotionProductionValidated PromotionStatus = "PRODUCTION_VALIDATED"
	PromotionProductionActive    PromotionStatus = "PRODUCTION_ACTIVE"

	// 异常态。
	PromotionRejected            PromotionStatus = "REJECTED"
	PromotionPromotionFailed     PromotionStatus = "PROMOTION_FAILED"
	PromotionCompatibilityFailed PromotionStatus = "COMPATIBILITY_FAILED"
	PromotionRiskRejected        PromotionStatus = "RISK_REJECTED"
	PromotionWaitingApproval     PromotionStatus = "WAITING_APPROVAL"
	PromotionStagingFailed       PromotionStatus = "STAGING_FAILED"
	PromotionDeploymentFailed    PromotionStatus = "DEPLOYMENT_FAILED"
	PromotionRollbackRequired    PromotionStatus = "ROLLBACK_REQUIRED"
	PromotionRolledBack          PromotionStatus = "ROLLED_BACK"
	PromotionSuperseded          PromotionStatus = "SUPERSEDED"
	PromotionRevoked             PromotionStatus = "REVOKED"
)

// RiskLevel 是变更风险等级（D10 §5.1，R0~R3）。
type RiskLevel string

const (
	RiskR0 RiskLevel = "R0" // 低风险、可逆、影响小
	RiskR1 RiskLevel = "R1" // 普通运行参数
	RiskR2 RiskLevel = "R2" // 关键性能/组件行为
	RiskR3 RiskLevel = "R3" // 高风险结构变化
)

// PolicyDecision 是策略决策结果（D10 §4.3）。
type PolicyDecision string

const (
	PolicyAutoApprove     PolicyDecision = "AUTO_APPROVE"
	PolicyRequireApproval PolicyDecision = "REQUIRE_APPROVAL"
	PolicyReject          PolicyDecision = "REJECT"
)

// ErrInvalidTransition 表示非法状态转换。
var ErrInvalidTransition = errors.New("invalid state transition")

// AuditEvent 是状态转换的审计事件（D10 原则四：生产部署必须可追溯）。
type AuditEvent struct {
	From interface{} `json:"from"`
	To   interface{} `json:"to"`
	At   time.Time   `json:"at"`
}

// PromotionRequest 是候选晋级请求（D10 §3）。
type PromotionRequest struct {
	ID            string
	CandidateID   string
	EvaluationID  string
	EnvironmentID string
	Status        PromotionStatus
	RiskLevel     RiskLevel
	AuditLog      []AuditEvent
}

// promotionTransitions 定义晋级合法转换（D10 §3.2）。
var promotionTransitions = map[PromotionStatus][]PromotionStatus{
	PromotionExperienced:   {PromotionEvaluated},
	PromotionEvaluated:     {PromotionParetoOptimal, PromotionRejected},
	PromotionParetoOptimal: {PromotionRequested, PromotionRejected},
	PromotionRequested:     {PromotionChecking, PromotionRevoked},
	PromotionChecking: {
		PromotionApprovedStaging, PromotionCompatibilityFailed, PromotionRiskRejected,
		PromotionPromotionFailed, PromotionRejected,
	},
	PromotionApprovedStaging:    {PromotionStagingValidated, PromotionStagingFailed},
	PromotionStagingValidated:   {PromotionApprovedProduction, PromotionWaitingApproval, PromotionStagingFailed},
	PromotionApprovedProduction: {PromotionDeploying, PromotionRevoked},
	PromotionDeploying: {
		PromotionProductionValidated, PromotionDeploymentFailed, PromotionRollbackRequired,
	},
	PromotionProductionValidated: {PromotionProductionActive, PromotionRollbackRequired},
	PromotionProductionActive:    {PromotionSuperseded},
	PromotionRejected:            {},
	PromotionPromotionFailed:     {},
	PromotionCompatibilityFailed: {},
	PromotionRiskRejected:        {},
	PromotionWaitingApproval:     {PromotionApprovedProduction, PromotionRejected},
	PromotionStagingFailed:       {},
	PromotionDeploymentFailed:    {},
	PromotionRollbackRequired:    {PromotionRolledBack},
	PromotionRolledBack:          {},
	PromotionSuperseded:          {},
	PromotionRevoked:             {},
}

// Transition 执行晋级状态转换（合法性检查），并记录审计事件（D10 原则四）。
func (p *PromotionRequest) Transition(to PromotionStatus) error {
	if !canTransition(p.Status, to, promotionTransitions) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, p.Status, to)
	}
	from := p.Status
	p.Status = to
	p.AuditLog = append(p.AuditLog, AuditEvent{From: from, To: to, At: time.Now()})
	return nil
}

// AssessRisk 规则化风险评估（D10 §5.2，MVP 规则实现）。
func AssessRisk(changeType string, restartRequired, dataAffecting, sourceChange bool) RiskLevel {
	if sourceChange || dataAffecting {
		return RiskR3
	}
	if changeType == "COMPONENT_BEHAVIOR" || changeType == "SOURCE_CHANGE" {
		return RiskR2
	}
	if restartRequired {
		return RiskR1
	}
	return RiskR0
}

// EvaluatePolicy 规则化策略决策（D10 §4，MVP 规则实现；生产接 OPA）。
//
// 正确性失败或不可回滚 → 拒绝；R2/R3 → 需审批；R0/R1 → 自动放行。
// 未知/空风险等级默认拒绝（D10 §4.4：不允许以默认放行处理未知风险）。
func EvaluatePolicy(risk RiskLevel, correctnessPassed, compatibilityPassed, rollbackSupported bool) PolicyDecision {
	if !correctnessPassed || !compatibilityPassed || !rollbackSupported {
		return PolicyReject
	}
	switch risk {
	case RiskR0, RiskR1:
		return PolicyAutoApprove
	case RiskR2, RiskR3:
		return PolicyRequireApproval
	default:
		return PolicyReject
	}
}

func canTransition[T comparable](from, to T, table map[T][]T) bool {
	if from == to {
		return false
	}
	for _, t := range table[from] {
		if t == to {
			return true
		}
	}
	return false
}
