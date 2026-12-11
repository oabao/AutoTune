package store

import (
	"fmt"
	"testing"
	"time"

	"rsi-platform/internal/model"
)

// Use a private PostgreSQL schema. Rolling back also removes its DDL.
func TestObjectMigrationFromProgramRows(t *testing.T) {
	db, err := Open(TestDSN)
	if err != nil {
		t.Fatal(err)
	}
	closeTestDB(t, db)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	schema := fmt.Sprintf("p4_object_%d", time.Now().UnixNano())
	must(tx.Exec("CREATE SCHEMA " + schema).Error)
	must(tx.Exec("SET LOCAL search_path TO " + schema).Error)
	must(tx.AutoMigrate(allModels...))

	// Reconstruct the old table shape and use the ordinary constructor values.
	// The registration key itself starts with prg_: blindly trimming prefixes
	// would corrupt either it or the ordinary program below.
	const key = "prg_registered"
	registered := model.NewProgram("org_default", "prj_default", "registered", "batch", "git")
	registered.ID = "prg_" + key
	ordinary := model.NewProgram("org_default", "prj_default", "ordinary", "batch", "git")
	ver := model.NewProgramVersion(registered.ID)
	ver.ID = "pvr_" + key
	w := model.NewWorkload(registered.ID, "w", "bench", nil)
	g := model.NewGoal(registered.ID, "g", nil, nil, nil, nil)
	task := model.NewTask("org_default", "prj_default", registered.ID, ver.ID, g.ID, w.ID, "c", "t")
	other := model.NewWorkload(ordinary.ID, "other", "bench", nil)
	for _, row := range []interface{}{registered, ordinary, ver, w, g, task, other} {
		must(tx.Create(row).Error)
	}
	must(tx.Create(model.NewProgramVersion(ordinary.ID)).Error)
	must(tx.Exec("ALTER TABLE programs DROP COLUMN registry_key").Error)
	for _, table := range []string{"workloads", "optimization_goals", "optimization_tasks"} {
		must(tx.Exec("ALTER TABLE " + table + " DROP COLUMN object_kind, DROP COLUMN object_id").Error)
	}
	must(Migrate(tx))
	must(Migrate(tx))
	repo := NewRepository(tx)
	want := model.ProgramObject(key)
	t.Run("workload_backfill", func(t *testing.T) {
		got, err := repo.GetWorkload(w.ID)
		if err != nil || got.Object != want || got.ProgramID != registered.ID {
			t.Fatalf("workload: %+v %v", got, err)
		}
	})
	t.Run("goal_backfill", func(t *testing.T) {
		got, err := repo.GetGoal(g.ID)
		if err != nil || got.Object != want || got.ProgramID != registered.ID {
			t.Fatalf("goal: %+v %v", got, err)
		}
	})
	t.Run("task_backfill", func(t *testing.T) {
		got, err := repo.GetTask(task.ID)
		if err != nil || got.Object != want || got.ProgramID != registered.ID {
			t.Fatalf("task: %+v %v", got, err)
		}
	})
	t.Run("ordinary_id_is_opaque", func(t *testing.T) {
		got, err := repo.GetWorkload(other.ID)
		if err != nil || got.Object != model.ProgramObject(ordinary.ID) {
			t.Fatalf("ordinary workload: %+v %v", got, err)
		}
	})
	t.Run("registry_binding_cannot_reassign_ordinary_program", func(t *testing.T) {
		if err := repo.BindRegistryKey(ordinary.ID, "another-key"); err != ErrVersionConflict {
			t.Fatalf("registry binding: %v", err)
		}
	})
	t.Run("workbench_build_only_row_binds_on_first_use", func(t *testing.T) {
		program := model.NewProgram("org_default", "prj_default", "older build", "batch", "git")
		program.ID, program.Status = "prg_build-only", "READY"
		if err := repo.Create(program); err != nil {
			t.Fatal(err)
		}
		row := model.NewWorkload(program.ID, "earlier workload", "bench", nil)
		if err := repo.Create(row); err != nil {
			t.Fatal(err)
		}
		if err := repo.BindRegistryKey(program.ID, "build-only"); err != nil {
			t.Fatal(err)
		}
		got, err := repo.GetWorkload(row.ID)
		if err != nil || got.Object != model.ProgramObject("build-only") || got.ProgramID != program.ID {
			t.Fatalf("late registration: %+v %v", got, err)
		}
	})
	t.Run("legacy_writer_after_migration", func(t *testing.T) {
		row := model.NewWorkload(registered.ID, "legacy insert", "bench", nil)
		// An old binary's insert omits both new columns.
		if err := tx.Omit("object_kind", "object_id").Create(row).Error; err != nil {
			t.Fatal(err)
		}
		got, err := repo.GetWorkload(row.ID)
		if err != nil || got.Object != want {
			t.Fatalf("legacy write: %+v %v", got, err)
		}
	})
	t.Run("object_only_write_restores_foreign_key", func(t *testing.T) {
		row := model.NewGoal("", "typed", nil, nil, nil, nil)
		row.Object = want
		if err := repo.Create(row); err != nil || row.ProgramID != registered.ID || row.Object != want {
			t.Fatalf("typed write: %+v, %v", row, err)
		}
	})
	t.Run("reject_conflicting_projection", func(t *testing.T) {
		row := model.NewGoal(ordinary.ID, "wrong", nil, nil, nil, nil)
		row.Object = want
		if err := repo.Create(row); err == nil {
			t.Fatal("stored a goal with conflicting identities")
		}
	})
}
