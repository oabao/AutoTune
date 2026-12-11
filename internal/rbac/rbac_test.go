package rbac

import "testing"

func TestLifecycleRolePermissions(t *testing.T) {
	actions := []string{ActionContractRead, ActionContractWrite, ActionContractReview, ActionContractFreeze, ActionContractUnfreeze}
	matrix := map[string][5]bool{
		RoleOrgAdmin:     {true, true, true, true, true},
		RoleProjectOwner: {true, true, true, true, true},
		RoleApprover:     {true, false, true, true, false},
		RoleDeveloper:    {true, true, false, false, false},
		RolePerfEngineer: {true, false, false, false, false},
		RoleViewer:       {true, false, false, false, false},
		RoleAuditor:      {true, false, false, false, false},
		"unknown":        {},
	}
	for role, want := range matrix {
		for i, action := range actions {
			if got := HasPermission(role, action); got != want[i] {
				t.Errorf("%s/%s = %v, want %v", role, action, got, want[i])
			}
		}
	}
	if !HasPermission(RoleAuditor, ActionViewAudit) {
		t.Fatal("auditor lost view_audit")
	}
}

func TestOrganizationAdminHasAllPermissions(t *testing.T) {
	for _, action := range AllActions() {
		if !HasPermission(RoleOrgAdmin, action) {
			t.Errorf("Organization Admin 应有权限 %s", action)
		}
	}
}

func TestProjectOwnerPermissions(t *testing.T) {
	if !HasPermission(RoleProjectOwner, ActionCreateProject) {
		t.Errorf("Project Owner 应能创建项目")
	}
	if !HasPermission(RoleProjectOwner, ActionCreateTask) {
		t.Errorf("Project Owner 应能创建任务")
	}
}

func TestViewerIsReadOnly(t *testing.T) {
	if !HasPermission(RoleViewer, ActionView) {
		t.Errorf("Viewer 应有查看权限")
	}
	if HasPermission(RoleViewer, ActionCreateProject) {
		t.Errorf("Viewer 不应能创建项目")
	}
	if HasPermission(RoleViewer, ActionCreateTask) {
		t.Errorf("Viewer 不应能创建任务")
	}
}

func TestApproverCanApproveOnly(t *testing.T) {
	if !HasPermission(RoleApprover, ActionApprove) {
		t.Errorf("Approver 应有审批权限")
	}
	if HasPermission(RoleApprover, ActionCreateProgram) {
		t.Errorf("Approver 不应能接入程序")
	}
}

func TestUnknownRoleHasNoPermission(t *testing.T) {
	if HasPermission("unknown_role", ActionView) {
		t.Errorf("未知角色不应有权限")
	}
}

func TestManageAdaptersPermission(t *testing.T) {
	// 组织管理员拥有全部权限。
	if !HasPermission(RoleOrgAdmin, ActionManageAdapters) {
		t.Fatal("organization_admin 应有 manage_adapters 权限")
	}
	// project_owner 可启停插件。
	if !HasPermission(RoleProjectOwner, ActionManageAdapters) {
		t.Fatal("project_owner 应有 manage_adapters 权限")
	}
	// viewer 只读，不能启停插件。
	if HasPermission(RoleViewer, ActionManageAdapters) {
		t.Fatal("viewer 不应有 manage_adapters 权限")
	}
	// 未知角色无权限。
	if HasPermission("unknown", ActionManageAdapters) {
		t.Fatal("未知角色不应有 manage_adapters 权限")
	}
}

func TestManageModelsPermission(t *testing.T) {
	// 组织管理员拥有全部权限。
	if !HasPermission(RoleOrgAdmin, ActionManageModels) {
		t.Fatal("organization_admin 应有 manage_models 权限")
	}
	// project_owner 可管理模型配置。
	if !HasPermission(RoleProjectOwner, ActionManageModels) {
		t.Fatal("project_owner 应有 manage_models 权限")
	}
	// viewer 只读，不能改模型配置。
	if HasPermission(RoleViewer, ActionManageModels) {
		t.Fatal("viewer 不应有 manage_models 权限")
	}
	// 未知角色无权限。
	if HasPermission("unknown", ActionManageModels) {
		t.Fatal("未知角色不应有 manage_models 权限")
	}
}
