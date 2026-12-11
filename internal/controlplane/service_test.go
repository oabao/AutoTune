package controlplane

import (
	"encoding/json"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/store"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	return NewService(store.NewRepository(db))
}

func TestCreateOrganization(t *testing.T) {
	svc := newTestService(t)
	org, err := svc.CreateOrganization("数据平台部")
	if err != nil {
		t.Fatalf("创建组织失败: %v", err)
	}
	if !strings.HasPrefix(org.ID, "org_") {
		t.Errorf("组织 ID 应以 org_ 开头")
	}
}

func TestAddProgramCreatesVersion(t *testing.T) {
	svc := newTestService(t)
	org, _ := svc.CreateOrganization("org")
	prj, _ := svc.CreateProject(org.ID, "项目")
	prg, err := svc.AddProgram(org.ID, prj.ID, "transactions-agg", "batch", "git")
	if err != nil {
		t.Fatalf("接入程序失败: %v", err)
	}
	versions, err := svc.repo.ListProgramVersions(prg.ID)
	if err != nil || len(versions) < 1 {
		t.Errorf("接入程序后应自动创建版本，实际 %d 个", len(versions))
	}
}

func TestCreateTaskRequiresGoal(t *testing.T) {
	svc := newTestService(t)
	org, _ := svc.CreateOrganization("org")
	prj, _ := svc.CreateProject(org.ID, "项目")
	prg, _ := svc.AddProgram(org.ID, prj.ID, "transactions-agg", "batch", "git")
	_, _ = svc.AddWorkload(prg.ID, "w", "synthetic", nil, "sha256:d")
	_, _ = svc.AddContract(prg.ID, "c", "1.0", nil)

	_, err := svc.CreateTask(prg.ID, "任务")
	if err == nil || !strings.Contains(err.Error(), "目标") {
		t.Errorf("缺 Goal 应报错，实际 %v", err)
	}
}

func TestCreateTaskRequiresWorkload(t *testing.T) {
	svc := newTestService(t)
	org, _ := svc.CreateOrganization("org")
	prj, _ := svc.CreateProject(org.ID, "项目")
	prg, _ := svc.AddProgram(org.ID, prj.ID, "transactions-agg", "batch", "git")
	_, _ = svc.AddGoal(prg.ID, "g", nil, nil, nil)
	_, _ = svc.AddContract(prg.ID, "c", "1.0", nil)

	_, err := svc.CreateTask(prg.ID, "任务")
	if err == nil || !strings.Contains(err.Error(), "测试集") {
		t.Errorf("缺 Workload 应报错，实际 %v", err)
	}
}

func TestFullJourneyCreatesTask(t *testing.T) {
	svc := newTestService(t)
	org, _ := svc.CreateOrganization("org")
	prj, _ := svc.CreateProject(org.ID, "项目")
	prg, _ := svc.AddProgram(org.ID, prj.ID, "transactions-agg", "batch", "git")
	_, _ = svc.AddWorkload(prg.ID, "w", "synthetic", nil, "sha256:d")
	_, _ = svc.AddContract(prg.ID, "c", "1.0", nil)
	_, _ = svc.AddGoal(prg.ID, "g", map[string]interface{}{"minimize": []string{"elapsed_ms"}}, nil, nil)

	task, err := svc.CreateTask(prg.ID, "调优任务")
	if err != nil {
		t.Fatalf("完整旅程创建任务应成功: %v", err)
	}
	row, err := svc.repo.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var frozen adapter.FrozenContract
	if err := json.Unmarshal(row.FrozenVerification, &frozen); err != nil {
		t.Fatal(err)
	}
	v, err := frozen.VerificationFor(adapter.LevelL1)
	if err != nil || v == nil || v.ID != "verification.l1.default" {
		t.Fatalf("resource task missing conservative verification: %+v, %v", v, err)
	}
	if task.Status != "CREATED" {
		t.Errorf("任务初始状态应为 CREATED")
	}
}
