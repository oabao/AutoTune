package store

import "testing"

// TestMigrateCreatesAllTables 验证 Migration 创建核心表。
// 依赖本地 PostgreSQL（docker run rsi-postgres）。
func TestMigrateCreatesAllTables(t *testing.T) {
	db, err := Open(TestDSN)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过集成测试: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}

	tables := []string{
		"organizations", "projects", "programs", "program_versions",
		"workloads", "correctness_contracts", "contract_records", "contract_validation_receipts", "optimization_goals",
		"optimization_tasks", "candidates", "experiments",
		"experiment_attempts", "evaluations", "artifacts", "adapters",
		"users", "memberships", "audit_logs",
		"knowledge_items", "artifact_index", "worker_registry", "task_events",
	}
	for _, name := range tables {
		if !db.Migrator().HasTable(name) {
			t.Errorf("缺少表 %s", name)
		}
	}
}
