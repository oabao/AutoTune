/**
 * 前端角色→权限点映射，与 internal/rbac/rbac.go 对齐。
 * 用于菜单显隐与按钮级控制（P1-1），后端 RequirePermission 仍是最终兜底。
 */
const ROLE_PERMISSIONS: Record<string, string[]> = {
  organization_admin: ['*'],
  project_owner: ['create_project', 'create_program', 'create_task', 'view', 'manage_models', 'manage_adapters'],
  developer: ['create_program', 'view'],
  performance_engineer: ['create_task', 'view'],
  approver: ['approve', 'view'],
  auditor: ['view_audit', 'view'],
  viewer: ['view'],
};

export function can(role: string, action: string): boolean {
  const perms = ROLE_PERMISSIONS[role];
  if (!perms) return false;
  return perms.includes('*') || perms.includes(action);
}
