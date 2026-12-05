// Package store 提供数据库连接与数据访问（对应 docs《核心数据模型》3 节）。
package store

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"rsi-platform/internal/model"
)

// DefaultDSN 开发环境默认连接串（生产走环境变量/Secret）。
const DefaultDSN = "host=localhost user=rsi password=rsi_dev dbname=rsi port=5432 sslmode=disable"

// TestDSN 测试环境连接串（独立库，避免测试污染开发数据）。
const TestDSN = "host=localhost user=rsi password=rsi_dev dbname=rsi_test port=5432 sslmode=disable"

// TestDSNControlPlane controlplane 包专用测试库。
// store 与 controlplane 并行测试共享 rsi_test 会因各自的 ResetDB（TRUNCATE）互相擦数据，故分库隔离。
const TestDSNControlPlane = "host=localhost user=rsi password=rsi_dev dbname=rsi_test_cp port=5432 sslmode=disable"

// TestDSNRemote adapter/remote 包专用测试库（P2 外部插件 ReloadPersisted 测试）。
// 与 store / controlplane 分库，避免并行测试互相 TRUNCATE。
const TestDSNRemote = "host=localhost user=rsi password=rsi_dev dbname=rsi_test_remote port=5432 sslmode=disable"

// TestDSNDomain knowledge/artifact/worker 三包 persist 测试专用库。
// 与 store（rsi_test）分库，避免 store 包 ResetDB（TRUNCATE 全表）擦掉领域包写穿数据。
// 三个领域包共用此库：各自只 AutoMigrate/TRUNCATE 自己关心的表（表名不重叠），互不冲突。
const TestDSNDomain = "host=localhost user=rsi password=rsi_dev dbname=rsi_test_domain port=5432 sslmode=disable"

// Open 建立 PostgreSQL 连接。
func Open(dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	return db, nil
}

// allModels 全部核心实体（用于 AutoMigrate）。
var allModels = []interface{}{
	&model.Organization{},
	&model.Project{},
	&model.Program{},
	&model.ProgramVersion{},
	&model.Workload{},
	&model.CorrectnessContract{},
	&model.OptimizationGoal{},
	&model.OptimizationTask{},
	&model.Candidate{},
	&model.Experiment{},
	&model.ExperimentAttempt{},
	&model.Evaluation{},
	&model.Artifact{},
	&model.Adapter{},
	&model.AdapterRegistry{},
	&model.AdapterCapability{},
	&model.User{},
	&model.Membership{},
	&model.AuditLog{},
	&model.ModelProfile{},
	&model.Knowledge{},
	&model.ArtifactRecord{},
	&model.WorkerRecord{},
	&model.TaskEvent{},
	&model.ProgramRegistry{},
	&model.MetaIteration{},
	&model.TaskCheckpoint{},
	&model.EvolutionGroupApplication{},
	&model.EvolutionEvent{},
	&model.AccessRun{},
	&model.AccessNodeRun{},
}

// Migrate 执行数据库迁移，创建/更新全部核心表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(allModels...)
}

// ResetDB 清空全部核心表数据（保留表结构），供测试隔离使用。
func ResetDB(db *gorm.DB) error {
	tables := []string{
		"evaluations", "experiment_attempts", "experiments", "candidates",
		"optimization_tasks", "optimization_goals", "correctness_contracts",
		"workloads", "program_versions", "programs", "projects", "organizations",
		"artifacts", "adapters", "adapter_registry", "adapter_capability",
		"audit_logs", "memberships", "users", "model_profiles",
		"knowledge_items", "artifact_index", "worker_registry", "task_events",
		"program_registry", "meta_iterations", "task_checkpoints",
		"access_node_runs", "access_runs",
	}
	for _, t := range tables {
		if err := db.Exec("TRUNCATE TABLE " + t + " CASCADE").Error; err != nil {
			return err
		}
	}
	return nil
}
