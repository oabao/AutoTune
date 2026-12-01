package controlplane

import (
	"golang.org/x/crypto/bcrypt"

	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// AdminService 提供治理与管理工作台的业务逻辑（组织/用户/角色/适配器/审计，对应 docs《ControlPlane》§8/§16）。
type AdminService struct {
	repo *store.Repository
}

// NewAdminService 创建管理服务。repo 为 nil 时调用方应返回 503。
func NewAdminService(repo *store.Repository) *AdminService {
	return &AdminService{repo: repo}
}

// ListOrganizations 返回全部组织。
func (s *AdminService) ListOrganizations() ([]model.Organization, error) {
	return s.repo.ListOrganizations()
}

// ListUsers 返回全部用户。
func (s *AdminService) ListUsers() ([]model.User, error) {
	return s.repo.ListUsers()
}

// ListMemberships 返回某组织的成员关系。
func (s *AdminService) ListMemberships(orgID string) ([]model.Membership, error) {
	return s.repo.ListMemberships(orgID)
}

// ListAdapters 返回全部适配器注册。
func (s *AdminService) ListAdapters() ([]model.Adapter, error) {
	return s.repo.ListAdapters()
}

// ListAuditLogs 返回最近 limit 条审计日志（按时间倒序）。
func (s *AdminService) ListAuditLogs(limit int) ([]model.AuditLog, error) {
	return s.repo.ListAuditLogs(limit)
}

// CreateOrganization 创建组织（docs 3.2）。
func (s *AdminService) CreateOrganization(name string) (*model.Organization, error) {
	org := model.NewOrganization(name)
	return org, s.repo.Create(org)
}

// CreateUser 创建用户（docs 17 节权限模型）。model.NewUser 仅接受 name，email 随后补填。
// orgID 非空时同步创建该用户在组织中的 Membership（role 为空默认 viewer）。
func (s *AdminService) CreateUser(name, email, orgID, role string) (*model.User, error) {
	return s.CreateUserWithPassword(name, email, orgID, role, "")
}

// CreateUserWithPassword 创建用户，并在 password 非空时用 bcrypt 存储其哈希。
// 密码为空则创建无密码用户（存量兼容，无法登录）。
func (s *AdminService) CreateUserWithPassword(name, email, orgID, role, password string) (*model.User, error) {
	u := model.NewUser(name)
	u.Email = email
	if password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		u.PasswordHash = string(hash)
	}
	if err := s.repo.Create(u); err != nil {
		return nil, err
	}
	if orgID != "" {
		if role == "" {
			role = "viewer"
		}
		m := model.NewMembership(u.ID, orgID, role)
		if err := s.repo.Create(m); err != nil {
			return nil, err
		}
	}
	return u, nil
}

// Audit 写入一条审计事件（docs ControlPlane 16.2）。actor 为空时默认 system。
func (s *AdminService) Audit(actor, action, resource, result, detail string) error {
	if actor == "" {
		actor = "system"
	}
	log := model.NewAuditLog(actor, action, resource, result)
	log.Detail = detail
	return s.repo.Create(log)
}

// ListRoles 返回 RBAC 静态角色及描述（复用 internal/rbac 已定义角色）。
func (s *AdminService) ListRoles() []map[string]string {
	return []map[string]string{
		{"role": rbac.RoleOrgAdmin, "description": "组织管理员：拥有全部权限"},
		{"role": rbac.RoleProjectOwner, "description": "项目负责人：创建项目/程序/任务"},
		{"role": rbac.RoleDeveloper, "description": "开发者：创建程序"},
		{"role": rbac.RolePerfEngineer, "description": "性能工程师：创建任务"},
		{"role": rbac.RoleApprover, "description": "审批人：审批策略晋级"},
		{"role": rbac.RoleAuditor, "description": "审计员：查看审计日志"},
		{"role": rbac.RoleViewer, "description": "访客：只读"},
	}
}
