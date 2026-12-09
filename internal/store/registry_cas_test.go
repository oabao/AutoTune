package store

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
)

func TestRegistryCASRowVersion(t *testing.T) {
	repo := newTestRepo(t)
	t.Run("do_updates_contract_and_version_columns", func(t *testing.T) {
		row := model.NewProgramRegistry("cas-columns", "before")
		row.CreatedAt = time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
		row.UpdatedAt = row.CreatedAt
		row.EvolutionContract = map[string]interface{}{"version": 23}
		if err := repo.CreateRegistryProgram(row); err != nil {
			t.Fatal(err)
		}
		// Exercise each original writable column as well as the two new ones;
		// an omitted column must be distinguishable from its insert value.
		row.Name = "after"
		row.Language = "test-language"
		row.AdapterID = "changed"
		row.Minimize = []string{"latency"}
		row.Workers = 2
		row.WarmupSeconds = 3
		row.ProgramType = "cli"
		row.SourceType = "source"
		row.DomainAdapter = "domain"
		row.ContextConfig = map[string]interface{}{"mode": "changed"}
		row.Environments = map[string]interface{}{"runtime": map[string]interface{}{"kind": "local"}}
		row.BuildSpec = map[string]interface{}{"source_dir": "app"}
		row.Builtin = true
		row.Status = "PAUSED"
		row.EvolutionContract = map[string]interface{}{"version": 41}
		createdAt := row.CreatedAt
		if err := repo.SaveRegistryProgram(row); err != nil {
			t.Fatal(err)
		}
		got, err := repo.GetRegistryProgram(row.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != row.Name || got.Language != row.Language || got.AdapterID != row.AdapterID ||
			got.Workers != row.Workers || got.WarmupSeconds != row.WarmupSeconds || got.ProgramType != row.ProgramType ||
			got.SourceType != row.SourceType || got.DomainAdapter != row.DomainAdapter || !got.Builtin || got.Status != row.Status ||
			!reflect.DeepEqual(got.Minimize, row.Minimize) || !reflect.DeepEqual(got.ContextConfig, row.ContextConfig) ||
			!reflect.DeepEqual(got.Environments, row.Environments) || !reflect.DeepEqual(got.BuildSpec, row.BuildSpec) ||
			!got.UpdatedAt.After(got.CreatedAt) || !got.CreatedAt.Equal(createdAt) {
			t.Fatalf("mutable columns or timestamps after update: %+v", got)
		}
		contract, err := adapter.EvolutionContractFromMap(got.EvolutionContract)
		if err != nil || contract.Version != 41 || got.EvolutionVersion != 1 || row.EvolutionVersion != 1 {
			t.Fatalf("stored contract=%+v row version=%d returned version=%d err=%v", contract, got.EvolutionVersion, row.EvolutionVersion, err)
		}
		var observed int64
		if err := repo.DB().Raw("SELECT version FROM program_registry WHERE id = ?", row.ID).Scan(&observed).Error; err != nil || observed != got.EvolutionVersion {
			t.Fatalf("SQL version=%d, CAS version=%d, err=%v", observed, got.EvolutionVersion, err)
		}
	})

	t.Run("map_struct_roundtrip_precision", func(t *testing.T) {
		if _, err := adapter.EvolutionContractFromMap(map[string]interface{}{"version": float64(1 << 53)}); err == nil {
			t.Fatal("accepted a possibly rounded contract version")
		}
		row := model.NewProgramRegistry("cas-precision", "precision")
		if err := repo.CreateRegistryProgram(row); err != nil {
			t.Fatal(err)
		}
		for _, version := range []int{1<<53 + 1, -(1<<53 + 1), math.MaxInt, math.MinInt} {
			want := adapter.EvolutionContract{
				Version: version, Declared: true, MaxLevel: adapter.LevelL1,
				Scopes: []string{"runtime", "env"}, AllowedChangeTypes: []string{"PARAMETER"},
				VerificationByLevel: map[string]string{"L1": "verify"}, ApprovalLevel: "create_program",
			}
			want.Hash = adapter.ContractHash(want)
			m, err := adapter.EvolutionContractToMap(want)
			if err != nil {
				t.Fatal(err)
			}
			row.EvolutionContract = m
			if err := repo.SaveRegistryProgram(row); err != nil {
				t.Fatal(err)
			}
			rec, err := repo.GetRegistryProgram(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			got, err := adapter.EvolutionContractFromMap(rec.EvolutionContract)
			if err != nil || !reflect.DeepEqual(want, got) || adapter.ContractHash(got) != want.Hash {
				t.Fatalf("JSONB round trip for version %d: got %+v, err=%v", version, got, err)
			}
		}
	})

	t.Run("concurrent_write_412", func(t *testing.T) {
		row := model.NewProgramRegistry("cas-race", "initial")
		if err := repo.CreateRegistryProgram(row); err != nil {
			t.Fatal(err)
		}
		type result struct {
			row model.ProgramRegistry
			err error
		}
		start := make(chan struct{})
		results := make(chan result, 2)
		for _, name := range []string{"first", "second"} {
			writer := *row
			writer.Name = name
			go func() {
				<-start
				err := repo.SaveRegistryProgram(&writer)
				results <- result{writer, err}
			}()
		}
		close(start)
		a, b := <-results, <-results
		if a.err != nil {
			a, b = b, a
		}
		if a.err != nil || !errors.Is(b.err, ErrVersionConflict) || b.row.EvolutionVersion != 0 {
			t.Fatalf("expected one commit and one stale writer: %+v, %+v", a, b)
		}
		got, err := repo.GetRegistryProgram(row.ID)
		if err != nil || got.Name != a.row.Name || got.EvolutionVersion != 1 {
			t.Fatalf("stored winner=%+v, err=%v", got, err)
		}

		if err := repo.DeleteRegistryProgram(row.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveRegistryProgram(&a.row); !errors.Is(err, ErrVersionConflict) {
			t.Fatalf("write after deletion returned %v", err)
		}
		if _, err := repo.GetRegistryProgram(row.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted row after stale save: %v", err)
		}
	})
}
