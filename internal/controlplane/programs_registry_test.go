package controlplane

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

func TestRegistryContractRoundTrip(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(db)
	def := programDef{ID: "roundtrip", Evolution: demoEvolutionContract(), EvolutionVersion: 37}
	def.Evolution.Version = 1<<53 + 1
	def.Evolution.Hash = adapter.ContractHash(def.Evolution)
	rec, err := programRecordFromDef(def, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateRegistryProgram(rec); err != nil {
		t.Fatal(err)
	}
	reg, _ := newProgramTestEnv(t)
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatal(err)
	}
	got, ok := reg.ProgramInfo(def.ID)
	if !ok || !reflect.DeepEqual(got.EvolutionContract, def.Evolution) || got.rowVersion != def.EvolutionVersion {
		t.Fatalf("reloaded contract=%+v row version=%d exists=%v", got.EvolutionContract, got.rowVersion, ok)
	}
}

func readRegistryContract(t *testing.T, repo *store.Repository, id string) (adapter.EvolutionContract, int64) {
	t.Helper()
	rec, err := repo.GetRegistryProgram(id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := adapter.EvolutionContractFromMap(rec.EvolutionContract)
	if err != nil {
		t.Fatal(err)
	}
	return got, rec.EvolutionVersion
}

func TestSaveRegistryProgramUpdatesContract(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(db)
	def := programDef{ID: "two-contracts", Evolution: demoEvolutionContract()}
	rec, err := programRecordFromDef(def, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateRegistryProgram(rec); err != nil {
		t.Fatal(err)
	}
	if first, _ := readRegistryContract(t, repo, def.ID); !reflect.DeepEqual(first, def.Evolution) {
		t.Fatalf("inserted contract=%+v", first)
	}
	b := adapter.CloneEvolutionContract(def.Evolution)
	b.Scopes = []string{"runtime"}
	b.Version++
	rec.EvolutionContract, err = adapter.EvolutionContractToMap(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveRegistryProgram(rec); err != nil {
		t.Fatal(err)
	}
	if got, _ := readRegistryContract(t, repo, def.ID); !reflect.DeepEqual(got, b) {
		t.Fatalf("updated contract=%+v, want %+v", got, b)
	}
}

func TestGenericProgramUpdateKeepsContract(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatal(err)
	}
	reg, _ := newProgramTestEnv(t)
	repo := store.NewRepository(db)
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatal(err)
	}
	const id = "go-demo"
	rec, err := repo.GetRegistryProgram(id)
	if err != nil {
		t.Fatal(err)
	}
	// Another instance committed a different contract after this registry started.
	want := demoEvolutionContract()
	want.Scopes = []string{"runtime"}
	want.Version = 1<<53 + 1
	rec.EvolutionContract, err = adapter.EvolutionContractToMap(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveRegistryProgram(rec); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	NewProgramHandler(reg, repo).Register(r)
	req := sampleProgramRequest(id)
	if code, body := doProgramJSON(t, r, http.MethodPut, "/programs/"+id, req); code != http.StatusOK {
		t.Fatalf("PUT returned %d: %s", code, body)
	}
	if got, version := readRegistryContract(t, repo, id); !reflect.DeepEqual(got, want) || version != rec.EvolutionVersion+1 {
		t.Fatalf("stored contract=%+v, version=%d", got, version)
	}
	if got, ok := reg.GetEvolutionContract(id); !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("published contract=%+v, exists=%v", got, ok)
	}

	// Exercise a DB error after a successful read and merge (name is varchar(256)).
	req.Name = strings.Repeat("x", 257)
	req.BuildSpec = nil
	code, _ := doProgramJSON(t, r, http.MethodPut, "/programs/"+id, req)
	if code != http.StatusInternalServerError || reg.Name(id) == req.Name || reg.GetBuildSpec(id) == nil {
		t.Fatalf("failed DB write published state: status=%d name=%q spec=%+v", code, reg.Name(id), reg.GetBuildSpec(id))
	}
	if got, version := readRegistryContract(t, repo, id); !reflect.DeepEqual(got, want) || version != rec.EvolutionVersion+1 {
		t.Fatalf("failed PUT changed the DB: contract=%+v version=%d", got, version)
	}
}

func TestGenericProgramUpdateContractPreconditions(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(db)
	reg, _ := newProgramTestEnv(t)
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatal(err)
	}
	const id = "go-demo"
	router := gin.New()
	role := rbac.RoleDeveloper
	router.Use(func(c *gin.Context) { c.Set(ctxUserRole, role) }, RequirePermission(rbac.ActionCreateProgram))
	NewProgramHandler(reg, repo).Register(router)
	put := func(patch, etag string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(struct {
			ProgramRequest
			Contract json.RawMessage `json:"evolution_contract"`
		}{sampleProgramRequest(id), json.RawMessage(patch)})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPut, "/programs/"+id, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", etag)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	before, v0 := readRegistryContract(t, repo, id)
	v0Tag := strconv.Quote(strconv.FormatInt(v0, 10))
	if res := put(`{"max_level":"L1"}`, ""); res.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match: %d %s", res.Code, res.Body.String())
	}
	if res := put(`{"scopes":[]}`, v0Tag); res.Code != http.StatusBadRequest {
		t.Fatalf("invalid declaration: %d %s", res.Code, res.Body.String())
	}
	res := put(`{"max_level":"L1","scopes":["runtime"],"forbidden_targets":[{"kind":"PATH","value":"protected"}]}`, v0Tag)
	got, v1 := readRegistryContract(t, repo, id)
	v1Tag := strconv.Quote(strconv.FormatInt(v1, 10))
	if res.Code != http.StatusOK || res.Header().Get("ETag") != v1Tag || v1 != v0+1 ||
		got.MaxLevel != adapter.LevelL1 || got.Version != before.Version+1 || got.Hash != adapter.ContractHash(got) {
		t.Fatalf("tightening: %d %s etag=%q contract=%+v row version=%d", res.Code, res.Body.String(), res.Header().Get("ETag"), got, v1)
	}
	if res := put(`{"max_level":"L2"}`, v0Tag); res.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match: %d %s", res.Code, res.Body.String())
	}
	for _, patch := range []string{
		`{"max_level":"L2"}`,
		`{"scopes":["runtime","env"]}`,
		`{"allowed_change_types":["PARAMETER","CONFIG","SOURCE","RUNTIME"]}`,
		`{"forbidden_targets":[]}`,
	} {
		if res := put(patch, v1Tag); res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), "APPROVAL_REQUIRED") {
			t.Fatalf("unapproved expansion %s: %d %s", patch, res.Code, res.Body.String())
		}
	}
	stored, version := readRegistryContract(t, repo, id)
	cached, _ := reg.GetEvolutionContract(id)
	if version != v1 || !reflect.DeepEqual(stored, got) || !reflect.DeepEqual(cached, got) {
		t.Fatalf("rejected PUT changed state: row=%d DB=%+v cache=%+v", version, stored, cached)
	}
	role = rbac.RoleOrgAdmin
	res = put(`{"max_level":"L2"}`, v1Tag)
	stored, version = readRegistryContract(t, repo, id)
	if res.Code != http.StatusOK || version != v1+1 || stored.MaxLevel != adapter.LevelL2 {
		t.Fatalf("approved expansion: %d %s row=%d contract=%+v", res.Code, res.Body.String(), version, stored)
	}
}

func TestSyncProgramsBackfillsOnlyWhenMissing(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(db)
	reg, _ := newProgramTestEnv(t)
	const id = "go-demo"
	seed, _ := reg.GetEvolutionContract(id)
	legacy := model.NewProgramRegistry(id, "legacy")
	legacy.Builtin = true
	if err := repo.CreateRegistryProgram(legacy); err != nil {
		t.Fatal(err)
	}
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatal(err)
	}
	if got, version := readRegistryContract(t, repo, id); !reflect.DeepEqual(got, seed) || version != 1 {
		t.Fatalf("backfilled contract=%+v version=%d", got, version)
	}
	// A present but explicitly undeclared contract is still authoritative.
	want := adapter.ConservativeDefaultContract()
	rec, err := repo.GetRegistryProgram(id)
	if err != nil {
		t.Fatal(err)
	}
	rec.EvolutionContract, err = adapter.EvolutionContractToMap(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveRegistryProgram(rec); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := SyncPrograms(reg, repo); err != nil {
			t.Fatal(err)
		}
		if got, version := readRegistryContract(t, repo, id); !reflect.DeepEqual(got, want) || version != rec.EvolutionVersion {
			t.Fatalf("sync %d overwrote existing contract: %+v version=%d", i, got, version)
		}
		if got, ok := reg.GetEvolutionContract(id); !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("sync %d published %+v", i, got)
		}
	}
	logs, err := repo.ListAuditLogs(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 {
		t.Fatalf("expected one drift warning per sync: %+v", logs)
	}
	for _, entry := range logs {
		if entry.Actor != "system" || entry.Result != "WARN" || entry.Resource != id {
			t.Fatalf("unexpected drift warning: %+v", entry)
		}
	}
}
