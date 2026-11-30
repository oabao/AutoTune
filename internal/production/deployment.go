package production

import (
	"fmt"
	"time"
)

// DeploymentStatus 是部署/灰度状态（D10 §7.2）。
type DeploymentStatus string

const (
	DeploymentPrepare         DeploymentStatus = "PREPARE"
	DeploymentPrecheck        DeploymentStatus = "PRECHECK"
	DeploymentCanaryDeploy    DeploymentStatus = "CANARY_DEPLOY"
	DeploymentHealthCheck     DeploymentStatus = "HEALTH_CHECK"
	DeploymentObservation     DeploymentStatus = "OBSERVATION"
	DeploymentFullRollout     DeploymentStatus = "FULL_ROLLOUT"
	DeploymentFinalValidation DeploymentStatus = "FINAL_VALIDATION"
	DeploymentCompleted       DeploymentStatus = "COMPLETED"

	DeploymentAborted    DeploymentStatus = "ABORTED"
	DeploymentFailed     DeploymentStatus = "FAILED"
	DeploymentRolledBack DeploymentStatus = "ROLLED_BACK"
)

// Stage 是灰度阶段（D10 §6.2）。
type Stage struct {
	Percentage         int `json:"percentage"`
	ObservationMinutes int `json:"observation_minutes"`
}

// Deployment 是部署实例（D10 §6/§7）。
type Deployment struct {
	ID            string
	Status        DeploymentStatus
	Stages        []Stage
	CurrentStage  int
	PreviousState map[string]interface{}
	AuditLog      []AuditEvent
}

// deploymentTransitions 定义部署合法转换（D10 §7.2）。
var deploymentTransitions = map[DeploymentStatus][]DeploymentStatus{
	DeploymentPrepare:         {DeploymentPrecheck},
	DeploymentPrecheck:        {DeploymentCanaryDeploy, DeploymentAborted, DeploymentFailed},
	DeploymentCanaryDeploy:    {DeploymentHealthCheck, DeploymentFailed},
	DeploymentHealthCheck:     {DeploymentObservation, DeploymentAborted, DeploymentRolledBack},
	DeploymentObservation:     {DeploymentFullRollout, DeploymentAborted, DeploymentRolledBack},
	DeploymentFullRollout:     {DeploymentFinalValidation, DeploymentAborted, DeploymentRolledBack},
	DeploymentFinalValidation: {DeploymentCompleted, DeploymentRolledBack},
	DeploymentCompleted:       {},
	DeploymentAborted:         {},
	DeploymentFailed:          {},
	DeploymentRolledBack:      {},
}

// Transition 执行部署状态转换，并记录审计事件（D10 原则四）。
func (d *Deployment) Transition(to DeploymentStatus) error {
	if !canTransition(d.Status, to, deploymentTransitions) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, d.Status, to)
	}
	from := d.Status
	d.Status = to
	d.AuditLog = append(d.AuditLog, AuditEvent{From: from, To: to, At: time.Now()})
	return nil
}

// Advance 推进到下一灰度阶段（逐阶段扩大，D10 §7.3）。已到最后阶段则报错。
func (d *Deployment) Advance() error {
	if d.CurrentStage+1 >= len(d.Stages) {
		return fmt.Errorf("已到最后灰度阶段，无法继续扩大")
	}
	d.CurrentStage++
	return nil
}

// Abort 停止灰度（D10 §7.2 ABORT）。
func (d *Deployment) Abort() error {
	return d.Transition(DeploymentAborted)
}

// SLO 是生产 SLO 约束（D10 §8.5）。
type SLO struct {
	AvailabilityMin float64 `json:"availability_min"`
	ThroughputMin   float64 `json:"throughput_min"`
	P99Max          float64 `json:"p99_max"`
	ErrorRateMax    float64 `json:"error_rate_max"`
	MemoryMax       float64 `json:"memory_max"`
}

// EvaluateSLO 判断生产指标是否满足 SLO 约束（D10 §8.5），返回违规项。
//
// 关键指标缺失视为违规（不能以缺失指标冒充通过，避免假阴性）。
func EvaluateSLO(correct bool, m map[string]float64, slo SLO) (bool, []string) {
	var violations []string
	if !correct {
		violations = append(violations, "correctness")
	}
	// 定义了约束的指标，缺失或越界均视为违规。
	check := func(key string, hasConstraint bool, ok bool, bad func(float64) bool) {
		if !hasConstraint {
			return
		}
		v, present := m[key]
		if !present || bad(v) {
			violations = append(violations, key)
		}
	}
	check("availability", slo.AvailabilityMin > 0, true, func(v float64) bool { return v < slo.AvailabilityMin })
	check("throughput", slo.ThroughputMin > 0, true, func(v float64) bool { return v < slo.ThroughputMin })
	check("p99_latency_ms", slo.P99Max > 0, true, func(v float64) bool { return v > slo.P99Max })
	check("error_rate", slo.ErrorRateMax > 0, true, func(v float64) bool { return v > slo.ErrorRateMax })
	check("memory_bytes", slo.MemoryMax > 0, true, func(v float64) bool { return v > slo.MemoryMax })
	return len(violations) == 0, violations
}
