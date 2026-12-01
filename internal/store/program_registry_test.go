package store

import (
	"errors"
	"testing"

	"rsi-platform/internal/model"
)

// TestProgramRegistryCRUD 覆盖程序注册表的落库 CRUD（含 JSONB 复合字段往返）。
func TestProgramRegistryCRUD(t *testing.T) {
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
	repo := NewRepository(db)

	row := model.NewProgramRegistry("svc-a", "订单服务")
	row.Language = "Go"
	row.AdapterID = "go-adapter"
	row.Minimize = []string{"cpu_seconds", "p99_latency_ms"}
	row.Workers = 8
	row.ProgramType = "service"
	row.SourceType = "source"
	row.ContextConfig = map[string]interface{}{"size": float64(1000000)}
	row.Environments = map[string]interface{}{
		"build":   map[string]interface{}{"kind": "docker", "image": "golang:1.22"},
		"runtime": map[string]interface{}{"kind": "docker", "image": "svc:latest", "mem_limit_mb": float64(2048)},
	}
	row.BuildSpec = map[string]interface{}{"build_command": "go build ./...", "build_timeout_seconds": float64(1800)}
	if err := repo.CreateRegistryProgram(row); err != nil {
		t.Fatalf("创建程序注册记录失败: %v", err)
	}

	// 重复创建应失败（主键冲突）
	if err := repo.CreateRegistryProgram(model.NewProgramRegistry("svc-a", "重复")); err == nil {
		t.Fatalf("重复创建应返回错误")
	}

	got, err := repo.GetRegistryProgram("svc-a")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if len(got.Minimize) != 2 || got.Minimize[1] != "p99_latency_ms" {
		t.Fatalf("Minimize JSONB 往返失真: %v", got.Minimize)
	}
	if got.Workers != 8 || got.AdapterID != "go-adapter" {
		t.Fatalf("标量字段失真: %+v", got)
	}
	if got.Environments["runtime"].(map[string]interface{})["image"] != "svc:latest" {
		t.Fatalf("Environments JSONB 往返失真: %v", got.Environments)
	}
	if got.BuildSpec["build_command"] != "go build ./..." {
		t.Fatalf("BuildSpec JSONB 往返失真: %v", got.BuildSpec)
	}
	if got.Builtin {
		t.Fatalf("默认不应为内置程序")
	}

	// 更新（upsert）应覆盖字段
	got.Name = "订单服务 v2"
	got.Workers = 16
	got.Environments = map[string]interface{}{"runtime": map[string]interface{}{"kind": "local"}}
	if err := repo.SaveRegistryProgram(got); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	got2, err := repo.GetRegistryProgram("svc-a")
	if err != nil {
		t.Fatalf("更新后读取失败: %v", err)
	}
	if got2.Name != "订单服务 v2" || got2.Workers != 16 {
		t.Fatalf("更新未生效: %+v", got2)
	}
	if _, ok := got2.Environments["build"]; ok {
		t.Fatalf("更新应整体替换 Environments: %v", got2.Environments)
	}

	// 列表
	list, err := repo.ListRegistryPrograms()
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("列表期望 1 条，实际 %d", len(list))
	}

	// 删除
	if err := repo.DeleteRegistryProgram("svc-a"); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if _, err := repo.GetRegistryProgram("svc-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("删除后应返回 ErrNotFound，实际 %v", err)
	}
	if err := repo.DeleteRegistryProgram("svc-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除应返回 ErrNotFound，实际 %v", err)
	}
}

// TestEnsureRegistryProgramIdempotent 验证内置程序同步是幂等的（不覆盖用户已有配置）。
func TestEnsureRegistryProgramIdempotent(t *testing.T) {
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
	repo := NewRepository(db)

	first := model.NewProgramRegistry("go-demo", "Go 示例程序")
	first.Builtin = true
	first.Environments = map[string]interface{}{"runtime": map[string]interface{}{"kind": "docker", "image": "go-demo:latest"}}
	if err := repo.CreateRegistryProgram(first); err != nil {
		t.Fatalf("创建失败: %v", err)
	}

	// 与 Ensure 语义一致：已存在则不改动
	second := model.NewProgramRegistry("go-demo", "被覆盖的名字")
	second.Builtin = true
	if err := repo.EnsureRegistryProgram(second); err != nil {
		t.Fatalf("Ensure 失败: %v", err)
	}
	got, err := repo.GetRegistryProgram("go-demo")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if got.Name != "Go 示例程序" {
		t.Fatalf("Ensure 不应覆盖已存在记录，实际 name=%q", got.Name)
	}
	if got.Environments["runtime"].(map[string]interface{})["image"] != "go-demo:latest" {
		t.Fatalf("Ensure 不应清空用户配置的环境: %v", got.Environments)
	}
	if !got.Builtin {
		t.Fatalf("内置标记丢失")
	}
}
