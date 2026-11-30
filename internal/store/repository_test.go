package store

import (
	"errors"
	"testing"

	"rsi-platform/internal/model"
)

func newTestRepo(t *testing.T) *Repository {
	t.Helper()
	db, err := Open(TestDSN)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	return NewRepository(db)
}

func TestRepositoryCreateAndGet(t *testing.T) {
	repo := newTestRepo(t)
	org := model.NewOrganization("数据平台部")
	if err := repo.Create(org); err != nil {
		t.Fatalf("创建组织失败: %v", err)
	}
	got, err := repo.GetOrganization(org.ID)
	if err != nil {
		t.Fatalf("查询组织失败: %v", err)
	}
	if got.Name != "数据平台部" {
		t.Errorf("Name 不匹配")
	}
}

func TestListByForeignKey(t *testing.T) {
	repo := newTestRepo(t)
	org := model.NewOrganization("数据平台部")
	_ = repo.Create(org)
	prj := model.NewProject(org.ID, "项目A")
	_ = repo.Create(prj)

	projects, err := repo.ListProjects(org.ID)
	if err != nil {
		t.Fatalf("ListProjects 失败: %v", err)
	}
	if len(projects) < 1 {
		t.Errorf("应至少返回 1 个项目")
	}
}

func TestAdminListMethods(t *testing.T) {
	repo := newTestRepo(t)
	org := model.NewOrganization("治理组织")
	if err := repo.Create(org); err != nil {
		t.Fatalf("创建组织失败: %v", err)
	}
	u := model.NewUser("张三")
	if err := repo.Create(u); err != nil {
		t.Fatalf("创建用户失败: %v", err)
	}
	m := model.NewMembership(u.ID, org.ID, "viewer")
	if err := repo.Create(m); err != nil {
		t.Fatalf("创建成员关系失败: %v", err)
	}
	adp := model.NewAdapter("go-adapter", "source", "1.0.0", "1.22.0")
	if err := repo.Create(adp); err != nil {
		t.Fatalf("创建适配器失败: %v", err)
	}
	aud := model.NewAuditLog("system", "test.action", "res", "OK")
	if err := repo.Create(aud); err != nil {
		t.Fatalf("创建审计失败: %v", err)
	}

	orgs, err := repo.ListOrganizations()
	if err != nil || len(orgs) < 1 {
		t.Errorf("ListOrganizations 应至少返回 1 个组织: %v", err)
	}
	users, err := repo.ListUsers()
	if err != nil || len(users) < 1 {
		t.Errorf("ListUsers 应至少返回 1 个用户: %v", err)
	}
	memberships, err := repo.ListMemberships(org.ID)
	if err != nil || len(memberships) < 1 {
		t.Errorf("ListMemberships 应至少返回 1 条成员关系: %v", err)
	}
	adapters, err := repo.ListAdapters()
	if err != nil || len(adapters) < 1 {
		t.Errorf("ListAdapters 应至少返回 1 个适配器: %v", err)
	}
	logs, err := repo.ListAuditLogs(100)
	if err != nil || len(logs) < 1 {
		t.Errorf("ListAuditLogs 应至少返回 1 条审计: %v", err)
	}
}

func TestGetAdapter(t *testing.T) {
	repo := newTestRepo(t)
	adp := model.NewAdapter("pulsar", "Java", "1.0", "1.0")
	adp.ID = "adp_pulsar"
	if err := repo.Create(adp); err != nil {
		t.Fatalf("创建适配器失败: %v", err)
	}
	got, err := repo.GetAdapter("adp_pulsar")
	if err != nil {
		t.Fatalf("GetAdapter 失败: %v", err)
	}
	if got.AdapterName != "pulsar" {
		t.Errorf("AdapterName 不匹配，实际 %s", got.AdapterName)
	}
}

func TestOptimisticLock(t *testing.T) {
	repo := newTestRepo(t)
	task := model.NewTask("o", "p", "prg", "pvr", "g", "w", "c", "任务")
	if err := repo.Create(task); err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}

	// 第一次更新（version=1 匹配）成功
	if err := repo.UpdateTaskStatus(task.ID, 1, "RUNNING"); err != nil {
		t.Fatalf("首次乐观锁更新应成功: %v", err)
	}

	// 用旧 version=1 再次更新 → 冲突
	err := repo.UpdateTaskStatus(task.ID, 1, "COMPLETED")
	if !errors.Is(err, ErrVersionConflict) {
		t.Errorf("期望 ErrVersionConflict，实际 %v", err)
	}
}

func TestProgramBuildSpecRoundTrip(t *testing.T) {
	repo := newTestRepo(t)
	org := model.NewOrganization("契约测试组织")
	if err := repo.Create(org); err != nil {
		t.Fatalf("创建组织失败: %v", err)
	}
	prj := model.NewProject(org.ID, "契约测试项目")
	if err := repo.Create(prj); err != nil {
		t.Fatalf("创建项目失败: %v", err)
	}
	prg := model.NewProgram(org.ID, prj.ID, "契约测试程序", "service", "binary")
	if err := repo.Create(prg); err != nil {
		t.Fatalf("创建程序失败: %v", err)
	}

	spec := map[string]interface{}{
		"build_system": "cmake",
		"checks": []map[string]interface{}{
			{"type": "unit", "name": "单元测试", "mandatory": true},
		},
	}
	if err := repo.SaveProgramBuildSpec(prg.ID, spec); err != nil {
		t.Fatalf("保存契约失败: %v", err)
	}
	got, err := repo.GetProgramBuildSpec(prg.ID)
	if err != nil {
		t.Fatalf("读取契约失败: %v", err)
	}
	if got["build_system"] != "cmake" {
		t.Fatalf("build_system 应为 cmake，got %v", got["build_system"])
	}
}
