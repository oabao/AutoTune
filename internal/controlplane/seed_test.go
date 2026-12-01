package controlplane

import (
	"testing"
)

func TestSeedDemoAdminIdempotent(t *testing.T) {
	repo := newAuthTestRepo(t)
	t.Setenv("RSI_DEMO_ADMIN_PASSWORD", "admin123")

	if err := SeedDemoAdmin(repo); err != nil {
		t.Fatalf("首次 seed 失败: %v", err)
	}
	if err := SeedDemoAdmin(repo); err != nil {
		t.Fatalf("二次 seed 失败: %v", err)
	}

	u, err := repo.GetUserByName("admin")
	if err != nil {
		t.Fatalf("admin 应存在: %v", err)
	}
	if u.ID != demoUserID {
		t.Fatalf("admin ID 应为 %s，实际 %s", demoUserID, u.ID)
	}
	if u.PasswordHash == "" {
		t.Fatal("admin 应已设置密码哈希")
	}

	memberships, err := repo.ListMembershipsByUser(u.ID)
	if err != nil {
		t.Fatalf("成员关系查询失败: %v", err)
	}
	if len(memberships) != 1 {
		t.Fatalf("应只有 1 条成员关系，实际 %d", len(memberships))
	}
	if memberships[0].OrganizationID != demoOrgID || memberships[0].Role != demoRole {
		t.Fatalf("成员关系不正确: %+v", memberships[0])
	}

	orgs, err := repo.ListOrganizations()
	if err != nil {
		t.Fatalf("组织查询失败: %v", err)
	}
	count := 0
	for _, o := range orgs {
		if o.ID == demoOrgID {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("demo 组织应只有 1 个，实际 %d", count)
	}

	// 直接验证 seed 后可登录。
	svc := NewAuthService(repo, newTestSigner(t))
	if _, err := svc.Login("admin", "admin123"); err != nil {
		t.Fatalf("demo admin 应可用默认密码登录: %v", err)
	}
}

func TestSeedDemoAdminNilRepo(t *testing.T) {
	if err := SeedDemoAdmin(nil); err != nil {
		t.Fatalf("nil repo 应无操作返回 nil，实际 %v", err)
	}
}
