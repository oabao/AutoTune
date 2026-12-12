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
	&model.ContractRecord{},
	&model.ContractValidationReceipt{},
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
	&model.AdmissionEvent{},
	&model.MetaIteration{},
	&model.TaskCheckpoint{},
	&model.EvolutionGroupApplication{},
	&model.EvolutionEvent{},
	&model.AccessRun{},
	&model.AccessNodeRun{},
	&model.ExecutionJob{},
}

// Migrate 执行数据库迁移，创建/更新全部核心表。
func Migrate(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.AutoMigrate(allModels...); err != nil {
			return err
		}
		// §9.1 reads version directly in SQL.
		if err := tx.Exec(`ALTER TABLE program_registry ADD COLUMN IF NOT EXISTS version bigint
			GENERATED ALWAYS AS (evolution_version) STORED`).Error; err != nil {
			return err
		}
		if err := migrateObjects(tx); err != nil {
			return err
		}
		return migrateContractFreeze(tx)
	})
}

func migrateContractFreeze(tx *gorm.DB) error {
	if err := tx.Exec(`CREATE OR REPLACE FUNCTION rsi_keep_frozen_contract() RETURNS trigger
		LANGUAGE plpgsql AS $$
		BEGIN
			IF OLD.freeze_state = 'FROZEN' THEN
				RAISE EXCEPTION 'CONTRACT_IMMUTABLE: % version %', OLD.contract_id, OLD.version
					USING ERRCODE = 'PCA01';
			END IF;
			IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
			RETURN NEW;
		END; $$`).Error; err != nil {
		return err
	}
	if err := tx.Exec("DROP TRIGGER IF EXISTS rsi_contract_freeze ON contract_records").Error; err != nil {
		return err
	}
	if err := tx.Exec(`CREATE TRIGGER rsi_contract_freeze BEFORE UPDATE OR DELETE ON contract_records
		FOR EACH ROW EXECUTE FUNCTION rsi_keep_frozen_contract()`).Error; err != nil {
		return err
	}
	// A1 初版以 artifact_id 单列为主键；回执必须按契约隔离，同一 UUID 在不
	// 同契约下各自登记。AutoMigrate 不会改主键，这里显式重建复合主键。
	// 旧行没有契约归属，不能安全复用；本任务尚未发布，直接清掉未绑定行。
	if err := tx.Exec("DELETE FROM contract_validation_receipts WHERE contract_id IS NULL").Error; err != nil {
		return err
	}
	if err := tx.Exec("ALTER TABLE contract_validation_receipts DROP CONSTRAINT IF EXISTS contract_validation_receipts_pkey").Error; err != nil {
		return err
	}
	return tx.Exec("ALTER TABLE contract_validation_receipts ADD PRIMARY KEY (contract_id, artifact_id)").Error
}

// ResetDB 清空全部核心表数据（保留表结构），供测试隔离使用。
//
// 表清单**从 allModels 推导**，不再手写。
//
// 为什么必须推导（2026-12-06 踩到）：原先手写 29 个表名，
// 新增 execution_jobs 时忘了加，于是上一个测试的数据残留到
// 下一个测试里 —— 表现为「隔离清单不符: 有两条记录」，
// 而测试代码本身完全正确。
//
// 手写清单的失效方式是**静默**的：TRUNCATE 不报错，只是少清一张表。
// 而后果是测试之间互相污染，排查时容易误判成业务逻辑问题。
func ResetDB(db *gorm.DB) error {
	for _, m := range allModels {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(m); err != nil {
			return err
		}
		if err := db.Exec("TRUNCATE TABLE " + stmt.Schema.Table + " CASCADE").Error; err != nil {
			return err
		}
	}
	return nil
}
