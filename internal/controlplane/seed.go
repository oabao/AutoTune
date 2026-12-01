package controlplane

import (
	"errors"
	"log"
	"os"

	"golang.org/x/crypto/bcrypt"

	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// Demo 种子常量（与 PRD §5.3 对齐）。
const (
	demoOrgID    = "org_demo"
	demoOrgName  = "演示组织"
	demoUserID   = "usr-demo-admin"
	demoUsername = "admin"
	demoRole     = rbac.RoleOrgAdmin
	// demoDefaultPassword 是未设置 RSI_DEMO_ADMIN_PASSWORD 时的默认密码。
	demoDefaultPassword = "admin123"
)

// SeedDemoAdmin 幂等 seed demo 组织 + admin 用户 + 成员关系。
//
// 首次启动（repo != nil）时创建；按 name/ID 判存在则跳过，重复启动不产生重复数据。
// repo 为 nil（DB 不可用）时直接返回 nil，不影响内存态启动。
func SeedDemoAdmin(repo *store.Repository) error {
	if repo == nil {
		return nil
	}

	// 1) 组织：按 ID 判存在。
	if _, err := repo.GetOrganization(demoOrgID); errors.Is(err, store.ErrNotFound) {
		org := model.NewOrganization(demoOrgName)
		org.ID = demoOrgID
		if err := repo.Create(org); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	// 2) 用户：按登录名判存在；不存在则创建并设置 bcrypt 密码。
	u, err := repo.GetUserByName(demoUsername)
	if errors.Is(err, store.ErrNotFound) {
		password := os.Getenv("RSI_DEMO_ADMIN_PASSWORD")
		if password == "" {
			password = demoDefaultPassword
			log.Printf("警告：未设置 RSI_DEMO_ADMIN_PASSWORD，使用默认密码 admin123")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		created := model.NewUser(demoUsername)
		created.ID = demoUserID
		created.PasswordHash = string(hash)
		if err := repo.Create(created); err != nil {
			return err
		}
		u = created
	} else if err != nil {
		return err
	}

	// 3) 成员关系：按 (user, org, role) 判存在；不存在则创建。
	memberships, err := repo.ListMembershipsByUser(u.ID)
	if err != nil {
		return err
	}
	for _, m := range memberships {
		if m.OrganizationID == demoOrgID && m.Role == demoRole {
			return nil
		}
	}
	return repo.Create(model.NewMembership(u.ID, demoOrgID, demoRole))
}
