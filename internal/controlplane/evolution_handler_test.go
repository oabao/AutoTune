package controlplane

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/auth"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

type evolutionClient struct {
	http.Handler
	tokens map[string]string
}

func newEvolutionClient(t *testing.T, h *ProgramHandler) evolutionClient {
	t.Helper()
	signer, err := auth.NewSigner(make([]byte, 32), auth.DefaultTTL)
	if err != nil {
		t.Fatal(err)
	}
	tokens := make(map[string]string)
	for _, role := range []string{rbac.RoleViewer, rbac.RoleDeveloper, rbac.RoleOrgAdmin, rbac.RoleApprover} {
		token, _, err := signer.Issue("test-user", role, "test-org")
		if err != nil {
			t.Fatal(err)
		}
		tokens[role] = token
	}
	router := gin.New()
	h.RegisterEvolutionRoutes(router.Group("/api/v1", RequireAuth(signer)))
	return evolutionClient{router, tokens}
}

func (client evolutionClient) request(method, path, role, tag, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/programs/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+client.tokens[role])
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	w := httptest.NewRecorder()
	client.ServeHTTP(w, req)
	return w
}

func requireEvolutionResponse(t *testing.T, res *httptest.ResponseRecorder, status int, marker string) {
	t.Helper()
	if res.Code != status || !strings.Contains(res.Body.String(), marker) {
		t.Fatalf("want %d %q, got %d %s", status, marker, res.Code, res.Body.String())
	}
}

func requireRegistrySnapshot(t *testing.T, repo *store.Repository, reg *Registry, id string, want adapter.EvolutionContract, version int64) {
	t.Helper()
	stored, actualVersion := readRegistryContract(t, repo, id)
	info, ok := reg.ProgramInfo(id)
	if !ok || actualVersion != version || info.rowVersion != version ||
		!reflect.DeepEqual(stored, want) || !reflect.DeepEqual(info.EvolutionContract, want) {
		t.Fatalf("want row %d %+v; DB row %d %+v, cache row %d %+v", version, want, actualVersion, stored, info.rowVersion, info.EvolutionContract)
	}
}

func TestEvolutionHTTPStatusMatrix(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatal(err)
	}
	reg, _ := newProgramTestEnv(t)
	repo := store.NewRepository(db)
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatal(err)
	}
	client := newEvolutionClient(t, NewProgramHandler(reg, repo))
	const developer = rbac.RoleDeveloper
	const tighten = `{"max_level":"L1"}`
	t.Run("missing_if_match_428", func(t *testing.T) {
		const id = "go-demo"
		before, version := readRegistryContract(t, repo, id)
		res := client.request("PUT", id+"/evolution-contract", developer, "", tighten)
		requireEvolutionResponse(t, res, 428, "PRECONDITION_REQUIRED")
		requireRegistrySnapshot(t, repo, reg, id, before, version)
	})
	t.Run("stale_etag_412", func(t *testing.T) {
		const id = "cpp-demo"
		const path = id + "/evolution-contract"
		get := client.request("GET", path, developer, "", "")
		requireEvolutionResponse(t, get, 200, "")
		stale := get.Header().Get("ETag")
		requireEvolutionResponse(t, client.request("PUT", path, developer, stale, tighten), 200, "")
		current, version := readRegistryContract(t, repo, id)
		res := client.request("PUT", path, developer, stale, `{"scopes":["runtime"]}`)
		requireEvolutionResponse(t, res, 412, "VERSION_CONFLICT")
		requireRegistrySnapshot(t, repo, reg, id, current, version)
	})
	t.Run("business_conflict_409", func(t *testing.T) {
		const id = "go-demo"
		const body = `{"declared":false}`
		before, version := readRegistryContract(t, repo, id)
		res := client.request("PUT", id+"/evolution-contract", rbac.RoleOrgAdmin, fmt.Sprint(version), body)
		fixture, err := json.Marshal(gin.H{"program_id": id, "row_version": version, "conflict_kind": "BUSINESS_CONFLICT"})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("/tmp/p2-b3-fixture.json", fixture, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("/tmp/p2-b3-body.json", []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		requireEvolutionResponse(t, res, 409, "BUSINESS_CONFLICT")
		requireRegistrySnapshot(t, repo, reg, id, before, version)
	})
	t.Run("raise_without_approve_403", func(t *testing.T) {
		const id = "py-demo"
		const path = id + "/evolution-contract"
		_, version := readRegistryContract(t, repo, id)
		ok := client.request("PUT", path, developer, fmt.Sprint(version), tighten)
		requireEvolutionResponse(t, ok, 200, "")
		before, version := readRegistryContract(t, repo, id)
		tag := ok.Header().Get("ETag")
		const raise = `{"max_level":"L2"}`
		res := client.request("PUT", path, developer, tag, raise)
		requireEvolutionResponse(t, res, 403, "APPROVAL_REQUIRED")
		requireRegistrySnapshot(t, repo, reg, id, before, version)
		viewer := client.request("PUT", path, rbac.RoleViewer, tag, raise)
		requireEvolutionResponse(t, viewer, 403, "权限不足")
		if viewer.Body.String() != `{"error":"权限不足"}` {
			t.Fatalf("unexpected RBAC error: %s", viewer.Body)
		}
		requireRegistrySnapshot(t, repo, reg, id, before, version)
	})
	t.Run("candidate_admission_rejected_200", func(t *testing.T) {
		const id = "java-demo"
		_, version := readRegistryContract(t, repo, id)
		requireEvolutionResponse(t, client.request("PUT", id+"/evolution-contract", developer, fmt.Sprint(version), tighten), 200, "")
		contract, _ := readRegistryContract(t, repo, id)
		targets := []adapter.ForbiddenTarget{{Kind: adapter.TargetParam, Value: "workers"}}
		for _, tc := range []struct {
			kind, level string
			scopes      []string
			targets     []adapter.ForbiddenTarget
			status      int
			verdict     string
			code        string
		}{
			{"PARAMETER", "L1", []string{"runtime"}, targets, 200, "PASS", ""},
			{"SOURCE", "L2", []string{"runtime"}, targets, 200, "REJECTED", "LEVEL_ABOVE_CEILING"},
			{"CONFIG", "L1", nil, targets, 400, "INVALID", "FACTS_INCOMPLETE"},
			{"CONFIG", "L1", []string{"runtime"}, nil, 400, "INVALID", "FACTS_INCOMPLETE"},
		} {
			body, err := json.Marshal(gin.H{
				"stage":    "STAGE_PRESCREEN",
				"facts":    gin.H{"kind": tc.kind, "level": tc.level, "touched_scopes": tc.scopes, "targets": tc.targets},
				"binding":  gin.H{"writes": targets},
				"contract": gin.H{"max_level": "L5"}, // The URL selects the authoritative declaration.
			})
			if err != nil {
				t.Fatal(err)
			}
			res := client.request("POST", id+"/candidate-admission", developer, "", string(body))
			var got struct {
				Verdict        string
				Code           *string
				Reason         *string
				Declared       bool
				EffectiveLevel string `json:"effective_level"`
				Contract       adapter.EvolutionContract
			}
			if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if res.Code != tc.status || got.Verdict != tc.verdict || got.Code == nil || *got.Code != tc.code ||
				got.Reason == nil || got.EffectiveLevel != tc.level || !got.Declared || got.Contract.MaxLevel != contract.MaxLevel {
				t.Fatalf("want %d %s/%s %s, got %d %s", tc.status, tc.verdict, tc.code, tc.level, res.Code, res.Body)
			}
			if tc.verdict == "REJECTED" && (!strings.Contains(*got.Reason, "L1") || !strings.Contains(*got.Reason, "L2")) {
				t.Fatalf("reason missing measured levels: %s", *got.Reason)
			}
		}

		// A legacy writer can leave an incomplete declaration in the authoritative row.
		row, err := repo.GetRegistryProgram(id)
		if err != nil {
			t.Fatal(err)
		}
		contract.Scopes = nil
		contract.Hash = adapter.ContractHash(contract)
		row.EvolutionContract, err = adapter.EvolutionContractToMap(contract)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.SaveRegistryProgram(row); err != nil {
			t.Fatal(err)
		}
		body := `{"stage":"STAGE_PRESCREEN","facts":{"kind":"PARAMETER","level":"L1","touched_scopes":["runtime"],"targets":[{"kind":"PARAM","value":"workers"}]},"binding":{"writes":[{"kind":"PARAM","value":"workers"}]}}`
		res := client.request("POST", id+"/candidate-admission", developer, "", body)
		requireEvolutionResponse(t, res, 400, `"code":"DECLARATION_INVALID"`)
		requireEvolutionResponse(t, res, 400, `"verdict":"INVALID"`)
	})
}

func TestEvolutionHTTPRowVersion(t *testing.T) {
	t.Run("etag_matches_row_version", func(t *testing.T) {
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
		const path = id + "/evolution-contract"
		client := newEvolutionClient(t, NewProgramHandler(reg, repo))
		before, version := readRegistryContract(t, repo, id)
		// A separate build-spec writer increments only the row version.
		if err := repo.UpdateRegistryProgramBuildSpec(id, map[string]interface{}{"source_dir": "external"}); err != nil {
			t.Fatal(err)
		}
		stored, next := readRegistryContract(t, repo, id)
		get := client.request("GET", path, rbac.RoleViewer, "", "")
		requireEvolutionResponse(t, get, 200, "")
		if next != version+1 || !reflect.DeepEqual(before, stored) || get.Header().Get("ETag") != fmt.Sprintf(`"%d"`, next) {
			t.Fatalf("GET after external update: ETag=%s DB row=%d contract=%+v", get.Header().Get("ETag"), next, stored)
		}
		put := client.request("PUT", path, rbac.RoleDeveloper, get.Header().Get("ETag"), `{"max_level":"L1"}`)
		requireEvolutionResponse(t, put, 200, "")
		row, err := repo.GetRegistryProgram(id)
		if err != nil {
			t.Fatal(err)
		}
		if row.BuildSpec["source_dir"] != "external" || row.EvolutionVersion != next+1 || put.Header().Get("ETag") != fmt.Sprintf(`"%d"`, row.EvolutionVersion) {
			t.Fatalf("contract PUT lost external update: ETag=%s DB=%+v", put.Header().Get("ETag"), row)
		}
	})

	t.Run("concurrent_write_412", func(t *testing.T) {
		db := cpTestDB(t)
		if err := store.ResetDB(db); err != nil {
			t.Fatal(err)
		}
		repo := store.NewRepository(db)
		const id = "go-demo"
		const path = id + "/evolution-contract"
		start := make(chan struct{})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		writers := store.NewRepository(db.WithContext(ctx))
		// Stop immediately before each SQL UPDATE. Both transactions have already
		// matched the header, so only the DB predicate can reject the losing write.
		const hook = "test:both_registry_writers_ready"
		ready := make(chan struct{})
		var count atomic.Int32
		updates := db.Callback().Update()
		if err := updates.Before("gorm:update").Register(hook, func(tx *gorm.DB) {
			if tx.Statement.Context != ctx || tx.Statement.Table != "program_registry" {
				return
			}
			if count.Add(1) == 2 {
				close(ready)
			}
			select {
			case <-ready:
			case <-ctx.Done():
				tx.AddError(ctx.Err())
			}
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { updates.Remove(hook) })
		type result struct {
			reg   *Registry
			scope string
			res   *httptest.ResponseRecorder
		}
		results := make(chan result, 2)
		for _, scope := range []string{"runtime", "env"} {
			reg, _ := newProgramTestEnv(t)
			if err := SyncPrograms(reg, repo); err != nil {
				t.Fatal(err)
			}
			client := newEvolutionClient(t, NewProgramHandler(reg, writers))
			get := client.request("GET", path, rbac.RoleViewer, "", "")
			requireEvolutionResponse(t, get, 200, "")
			go func() {
				<-start
				res := client.request("PUT", path, rbac.RoleDeveloper, get.Header().Get("ETag"), fmt.Sprintf(`{"scopes":[%q]}`, scope))
				results <- result{reg, scope, res}
			}()
		}
		before, version := readRegistryContract(t, repo, id)
		close(start)
		winner, loser := <-results, <-results
		if winner.res.Code != 200 {
			winner, loser = loser, winner
		}
		requireEvolutionResponse(t, winner.res, 200, "")
		requireEvolutionResponse(t, loser.res, 412, "VERSION_CONFLICT")
		if count.Load() != 2 {
			t.Fatalf("both requests must reach the DB CAS; observed %d UPDATEs", count.Load())
		}
		want, v := readRegistryContract(t, repo, id)
		if !reflect.DeepEqual(want.Scopes, []string{winner.scope}) || v != version+1 {
			t.Fatalf("wrong persisted winner: row %d %+v", v, want)
		}
		requireRegistrySnapshot(t, repo, winner.reg, id, want, v)
		old, ok := loser.reg.ProgramInfo(id)
		if !ok || old.rowVersion != version || !reflect.DeepEqual(old.EvolutionContract, before) {
			t.Fatalf("losing write published cache: %+v", old)
		}
	})
}

func TestCandidateAdmissionFrozenBinding(t *testing.T) {
	reg, _ := newProgramTestEnv(t)
	client := newEvolutionClient(t, NewProgramHandler(reg, nil))
	const id = "go-demo"
	contract, _ := reg.GetEvolutionContract(id)
	facts := adapter.AdmissionFacts{
		Kind: adapter.ChangeParameter, Level: adapter.LevelL1, TouchedScopes: []string{"runtime"},
		Targets: []adapter.ForbiddenTarget{{Kind: adapter.TargetParam, Value: "workers"}},
	}
	binding := gin.H{
		"contract_hash": adapter.ContractHash(contract), "facts_hash": adapter.FactsHash(facts),
		"payload_hash": "candidate-payload", "writes": facts.Targets,
	}
	body := gin.H{
		"stage": "STAGE_EXECUTION", "binding": binding,
		"facts": gin.H{"kind": facts.Kind, "level": facts.Level, "touched_scopes": facts.TouchedScopes, "targets": facts.Targets},
	}
	post := func() *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return client.request("POST", id+"/candidate-admission", rbac.RoleViewer, "", string(data))
	}
	requireEvolutionResponse(t, post(), 200, `"verdict":"PASS"`)
	binding["writes"] = []adapter.ForbiddenTarget{{Kind: adapter.TargetParam, Value: "other"}}
	requireEvolutionResponse(t, post(), 200, "BINDING_MISMATCH")
	delete(body, "stage")
	requireEvolutionResponse(t, post(), 400, "STAGE_MISSING")
	get := client.request("GET", id+"/evolution-contract", rbac.RoleViewer, "", "")
	if get.Code != http.StatusServiceUnavailable || get.Header().Get("ETag") != "" {
		t.Fatalf("without a persisted row version: HTTP %d ETag %q", get.Code, get.Header().Get("ETag"))
	}
}

func TestEvolutionContractGETCapabilityFeasibility(t *testing.T) {
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatal(err)
	}
	reg := newStubRegistry(t)
	repo := store.NewRepository(db)
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatal(err)
	}
	// Both programs have the same language. Only its adapter declares grades.
	m, err := reg.registry.GetManifest("cpp-adapter")
	if err != nil {
		t.Fatal(err)
	}
	m.CapabilityProfile = &adapter.CapabilityProfile{
		Build: adapter.BuildModeNone, Lifecycle: adapter.LifecycleModeNone, Params: adapter.ParamsModeDeclared,
		Config: adapter.ConfigModeNone, Source: adapter.SourceModeNone, Workload: adapter.WorkloadModeNone,
		Correctness: adapter.CorrectnessModeNone, Rollback: adapter.RollbackModeNone, Reconciliation: adapter.ReconciliationModeNone,
	}
	client := newEvolutionClient(t, NewProgramHandler(reg, repo))
	for _, tc := range []struct {
		program string
		status  adapter.FeasibilityStatus
		reason  string
	}{
		{"cpp-demo", adapter.FeasibilityVerified, "分级"},
		{"stub-domain-program", adapter.FeasibilityUnverified, "CapabilityProfile"},
	} {
		t.Run(tc.program, func(t *testing.T) {
			response := client.request("GET", tc.program+"/evolution-contract", rbac.RoleViewer, "", "")
			requireEvolutionResponse(t, response, http.StatusOK, "")
			var body struct {
				Feasibility adapter.CapabilityFeasibility `json:"feasibility"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Feasibility.Status != tc.status || !strings.Contains(body.Feasibility.Reason, tc.reason) {
				t.Fatalf("GET %s: got %+v, want %s with %q", tc.program, body.Feasibility, tc.status, tc.reason)
			}
		})
	}
}
