package production

import (
	"errors"
	"time"
)

// ApprovalDecision 是审批决策（D10 §17）。
type ApprovalDecision string

const (
	ApprovalGranted  ApprovalDecision = "GRANTED"
	ApprovalRejected ApprovalDecision = "REJECTED"
)

// ErrNotApproved 表示部署尚未获得审批。
var ErrNotApproved = errors.New("deployment not approved")

// ErrNotApprover 表示操作者无审批权限（D10 原则一：Agent 无权自行批准生产变更）。
var ErrNotApprover = errors.New("not an authorized approver")

// ApprovalRecord 是审批记录（D10 原则四：审批可追溯）。
type ApprovalRecord struct {
	DeploymentID string           `json:"deployment_id"`
	ApproverID   string           `json:"approver_id"`
	Decision     ApprovalDecision `json:"decision"`
	At           time.Time        `json:"at"`
}

// ApprovalGate 是审批门禁：仅授权审批者可批准，Agent 无权自批（D10 原则一）。
type ApprovalGate struct {
	approvers map[string]bool
	records   map[string]ApprovalRecord
}

// NewApprovalGate 创建审批门禁，参数为授权审批者 ID 列表。
func NewApprovalGate(approvers ...string) *ApprovalGate {
	g := &ApprovalGate{
		approvers: make(map[string]bool),
		records:   make(map[string]ApprovalRecord),
	}
	for _, a := range approvers {
		g.approvers[a] = true
	}
	return g
}

// Approve 记录审批通过（仅授权审批者可执行，D10 §17.1）。
func (g *ApprovalGate) Approve(deploymentID, approverID string) error {
	if !g.approvers[approverID] {
		return ErrNotApprover
	}
	g.records[deploymentID] = ApprovalRecord{
		DeploymentID: deploymentID, ApproverID: approverID,
		Decision: ApprovalGranted, At: time.Now(),
	}
	return nil
}

// Reject 记录审批拒绝。
func (g *ApprovalGate) Reject(deploymentID, approverID string) error {
	if !g.approvers[approverID] {
		return ErrNotApprover
	}
	g.records[deploymentID] = ApprovalRecord{
		DeploymentID: deploymentID, ApproverID: approverID,
		Decision: ApprovalRejected, At: time.Now(),
	}
	return nil
}

// IsApproved 判断部署是否已获审批。
func (g *ApprovalGate) IsApproved(deploymentID string) bool {
	r, ok := g.records[deploymentID]
	return ok && r.Decision == ApprovalGranted
}

// GetApproval 返回审批记录（用于审计）。
func (g *ApprovalGate) GetApproval(deploymentID string) (ApprovalRecord, bool) {
	r, ok := g.records[deploymentID]
	return r, ok
}

// RollbackStatus 是回滚状态（D10 §9.3）。
type RollbackStatus string

const (
	RollbackTriggered RollbackStatus = "ROLLBACK_TRIGGERED"
	RollbackRestored  RollbackStatus = "RESTORED"
	RollbackVerified  RollbackStatus = "VERIFIED"
	RollbackSucceeded RollbackStatus = "ROLLBACK_SUCCEEDED"
	RollbackFailed    RollbackStatus = "ROLLBACK_FAILED"
)

// RollbackController 执行回滚流程（D10 §9.3）。
type RollbackController struct {
	restore func() error
	verify  func() (bool, error)
}

// NewRollbackController 创建回滚控制器。restore 恢复旧状态，verify 核对恢复结果。
func NewRollbackController(restore func() error, verify func() (bool, error)) *RollbackController {
	return &RollbackController{restore: restore, verify: verify}
}

// Execute 执行回滚：恢复 → 核对 → 判定（D10 §9.3/§9.4）。
//
// 恢复后必须核对实际状态（D10 原则七），verify 缺失视为回滚失败。
func (r *RollbackController) Execute() (RollbackStatus, error) {
	if r.restore == nil {
		return RollbackFailed, errors.New("restore 未配置")
	}
	if err := r.restore(); err != nil {
		return RollbackFailed, err
	}
	if r.verify == nil {
		return RollbackFailed, errors.New("verify 未配置：回滚后必须核对实际状态")
	}
	ok, err := r.verify()
	if err != nil {
		return RollbackFailed, err
	}
	if !ok {
		return RollbackFailed, errors.New("回滚后状态核对失败")
	}
	return RollbackSucceeded, nil
}
