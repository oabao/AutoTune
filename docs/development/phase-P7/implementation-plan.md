# P7 实施计划 — Production Optimization Plane

> TDD loop。包 `internal/production/`。

## 核心数据结构

```go
// promotion.go — 候选晋级
type PromotionStatus string // EXPERIMENTED..PRODUCTION_ACTIVE + 异常态
type PromotionRequest struct { ID, CandidateID, EvaluationID, EnvironmentID string; Status PromotionStatus; RiskLevel string }
func (p *PromotionRequest) CanTransition(to) bool

// policy.go — 风险 + 策略
type RiskLevel string // R0 R1 R2 R3
func AssessRisk(changeType string, restartRequired, dataAffecting, sourceChange bool) RiskLevel
type PolicyDecision string // AUTO_APPROVE / REQUIRE_APPROVAL / REJECT
func EvaluatePolicy(risk RiskLevel, correctnessPassed, compatibilityPassed, rollbackSupported bool) PolicyDecision

// approval.go — 审批
type Approval struct { ID, DeploymentID, ApproverID string; Decision string }
func Approve/Reject

// deployment.go — 部署 + 灰度
type DeploymentStatus string // PREPARE..COMPLETED + ABORT/FAILED/ROLLED_BACK
type Deployment struct { ID string; Status DeploymentStatus; Stages []Stage; CurrentStage int; PreviousState map[string]interface{} }
func (d *Deployment) Advance() error // 逐阶段
func (d *Deployment) Abort() error

// slo.go — SLO 评价
type SLO struct { AvailabilityMin, ThroughputMin, P99Max, ErrorRateMax, MemoryMax float64 }
func EvaluateSLO(correct bool, m map[string]float64, slo SLO) (passed bool, violations []string)

// rollback.go — 回滚
type RollbackStatus string // TRIGGERED..SUCCEEDED/FAILED
type RollbackController struct{...}
```

## 验收（plan.md §12.3）

候选晋级检查、审批机制、灰度、SLO 监控、异常停止、自动回滚、状态核对、审计、Agent 无权自批。
