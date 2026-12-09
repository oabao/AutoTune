package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/auth"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

func TestRegistryCASRowVersion(t *testing.T) {
	repo := store.NewTestRepository(t)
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
		if a.err != nil || !errors.Is(b.err, store.ErrVersionConflict) || b.row.EvolutionVersion != 0 {
			t.Fatalf("expected one commit and one stale writer: %+v, %+v", a, b)
		}
		got, err := repo.GetRegistryProgram(row.ID)
		if err != nil || got.Name != a.row.Name || got.EvolutionVersion != 1 {
			t.Fatalf("stored winner=%+v, err=%v", got, err)
		}

		if err := repo.DeleteRegistryProgram(row.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveRegistryProgram(&a.row); !errors.Is(err, store.ErrVersionConflict) {
			t.Fatalf("write after deletion returned %v", err)
		}
		if _, err := repo.GetRegistryProgram(row.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("deleted row after stale save: %v", err)
		}
	})

	t.Run("etag_matches_row_version", func(t *testing.T) {
		reg := controlplane.NewRegistry("", "")
		if err := controlplane.SyncPrograms(reg, repo); err != nil {
			t.Fatal(err)
		}
		const id = "go-demo"
		stale, err := repo.GetRegistryProgram(id)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := auth.NewSigner(make([]byte, 32), auth.DefaultTTL)
		if err != nil {
			t.Fatal(err)
		}
		token, _, err := signer.Issue("test", rbac.RoleDeveloper, "org")
		if err != nil {
			t.Fatal(err)
		}
		router := gin.New()
		controlplane.NewProgramHandler(reg, repo).RegisterEvolutionRoutes(router.Group("/api/v1", controlplane.RequireAuth(signer)))
		request := func(method, tag, body string) string {
			t.Helper()
			req := httptest.NewRequest(method, "/api/v1/programs/"+id+"/evolution-contract", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("If-Match", tag)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			row, err := repo.GetRegistryProgram(id)
			if err != nil {
				t.Fatal(err)
			}
			want, err := adapter.EvolutionContractFromMap(row.EvolutionContract)
			if err != nil {
				t.Fatal(err)
			}
			var view struct {
				Contract adapter.EvolutionContract
				Version  *int64 `json:"evolution_version"`
			}
			etag := res.Header().Get("ETag")
			if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil || res.Code != http.StatusOK ||
				view.Version == nil || *view.Version != row.EvolutionVersion || etag != fmt.Sprintf(`"%d"`, row.EvolutionVersion) ||
				!reflect.DeepEqual(view.Contract, want) {
				t.Fatalf("%s ETag=%q, DB row=%d contract=%+v; HTTP %d %s", method, etag, row.EvolutionVersion, want, res.Code, res.Body)
			}
			return etag
		}
		tag := request("GET", "", "")
		next := request("PUT", tag, `{"max_level":"L1"}`)
		if tag == next {
			t.Fatalf("successful write kept ETag %s", tag)
		}
		if err := repo.SaveRegistryProgram(stale); !errors.Is(err, store.ErrVersionConflict) {
			t.Fatalf("stale writer at ETag %s: want version conflict, got %v", tag, err)
		}
		if got := request("GET", "", ""); got != next {
			t.Fatalf("failed write changed ETag: %s -> %s", next, got)
		}
	})
}
