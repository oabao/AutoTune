// Package rbac 实现基于角色的访问控制（对应 docs《ControlPlane》8.5 权限模型）。
package rbac

// 角色（docs ControlPlane 8.5 建议角色）。
const (
	RoleOrgAdmin     = "organization_admin"
	RoleProjectOwner = "project_owner"
	RoleDeveloper    = "developer"
	RolePerfEngineer = "performance_engineer"
	RoleApprover     = "approver"
	RoleAuditor      = "auditor"
	RoleViewer       = "viewer"
)

// 动作（权限点）。
const (
	ActionView             = "view"
	ActionCreateProject    = "create_project"
	ActionCreateProgram    = "create_program"
	ActionCreateTask       = "create_task"
	ActionApprove          = "approve"
	ActionViewAudit        = "view_audit"
	ActionManageModels     = "manage_models"   // 管理模型配置（§8.5 模型调用权限）
	ActionManageAdapters   = "manage_adapters" // 管理插件启停（P1 插件治理）
	ActionContractRead     = "contract_read"
	ActionContractWrite    = "contract_write"
	ActionContractReview   = "contract_review"
	ActionContractFreeze   = "contract_freeze"
	ActionContractUnfreeze = "contract_unfreeze"
)

// rolePermissions 角色 → 权限点集合。"*" 表示全部权限。
var rolePermissions = map[string]map[string]bool{
	RoleOrgAdmin: {"*": true},
	RoleProjectOwner: {
		ActionCreateProject: true, ActionCreateProgram: true,
		ActionCreateTask: true, ActionView: true, ActionManageModels: true,
		ActionManageAdapters: true,
		ActionContractRead:   true, ActionContractWrite: true, ActionContractReview: true,
		ActionContractFreeze: true, ActionContractUnfreeze: true,
	},
	RoleDeveloper: {
		ActionCreateProgram: true, ActionView: true,
		ActionContractRead: true, ActionContractWrite: true,
	},
	RolePerfEngineer: {
		ActionCreateTask: true, ActionView: true,
		ActionContractRead: true,
	},
	RoleApprover: {
		ActionApprove: true, ActionView: true,
		ActionContractRead: true, ActionContractReview: true, ActionContractFreeze: true,
	},
	RoleAuditor: {
		ActionViewAudit: true, ActionView: true,
		ActionContractRead: true,
	},
	RoleViewer: {
		ActionView:         true,
		ActionContractRead: true,
	},
}

// HasPermission 判断角色是否拥有某权限点。
func HasPermission(role, action string) bool {
	perms, ok := rolePermissions[role]
	if !ok {
		return false
	}
	if perms["*"] {
		return true
	}
	return perms[action]
}

// AllActions 返回全部权限点（用于遍历校验）。
func AllActions() []string {
	return []string{
		ActionView, ActionCreateProject, ActionCreateProgram,
		ActionCreateTask, ActionApprove, ActionViewAudit, ActionManageModels,
		ActionManageAdapters, ActionContractRead, ActionContractWrite, ActionContractReview,
		ActionContractFreeze, ActionContractUnfreeze,
	}
}
