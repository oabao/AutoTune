package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/auth"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// expectedProgramIDs 是 §4 Q7 表的 11 个内置程序 ID（9 demo + 2 领域）。
func expectedProgramIDs() []string {
	return []string{
		"go-demo", "py-demo", "cpp-demo", "java-demo", "csharp-demo",
		"js-demo", "js-serve-demo", "rust-demo", "php-demo",
		"starrocks", "pulsar",
	}
}

func newDeclarationRegistry() *controlplane.Registry {
	return controlplane.NewRegistryWithAdapters("", "/usr/local/bin/rsi-demo", nil, bootstrap.Programs()...)
}

func TestEveryRegisteredProgramDeclaresContract(t *testing.T) {
	reg := newDeclarationRegistry()
	programs := reg.Programs()

	t.Run("id_set_identity", func(t *testing.T) {
		got := make([]string, 0, len(programs))
		for _, p := range programs {
			got = append(got, p.ID)
		}
		sort.Strings(got)
		want := append([]string(nil), expectedProgramIDs()...)
		sort.Strings(want)
		if len(got) != 11 {
			t.Fatalf("unique=%d want 11", len(got))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("ID 集合不一致：got[%d]=%q want[%d]=%q", i, got[i], i, want[i])
			}
		}
	})

	t.Run("five_field_legality", func(t *testing.T) {
		for _, p := range programs {
			c, ok := reg.GetEvolutionContract(p.ID)
			if !ok {
				t.Fatalf("程序 %s 没有 EvolutionContract", p.ID)
			}
			if !c.Declared {
				t.Fatalf("内置程序 %s 必须显式 Declared=true", p.ID)
			}
			if err := adapter.ValidateDeclaration(c); err != nil {
				t.Fatalf("程序 %s 声明非法: %v", p.ID, err)
			}
		}

		if len(programs) == 0 {
			t.Fatal("没有内置程序可用于声明负向对照")
		}
		p := programs[0]
		bad := adapter.CloneEvolutionContract(p.EvolutionContract)
		bad.Scopes = nil
		if err := adapter.ValidateDeclaration(bad); err == nil {
			t.Fatalf("程序 %s 的 Scopes 已清空，ValidateDeclaration 应返回错误", p.ID)
		}
	})

	t.Run("legal_facts_pass", func(t *testing.T) {
		for _, p := range programs {
			c, ok := reg.GetEvolutionContract(p.ID)
			if !ok {
				t.Fatalf("程序 %s 没有 EvolutionContract", p.ID)
			}
			if len(c.Scopes) == 0 {
				t.Fatalf("程序 %s 的 Scopes 为空，无法构造合法候选", p.ID)
			}
			facts := adapter.AdmissionFacts{
				Kind:          adapter.ChangeParameter,
				Level:         c.MaxLevel,
				TouchedScopes: []string{c.Scopes[0]},
				Targets:       []adapter.ForbiddenTarget{{Kind: adapter.TargetParam, Value: "workers"}},
			}
			req := adapter.AdmissionRequest{
				Contract: adapter.FrozenContract{
					Version: c.Version,
					Hash:    adapter.ContractHash(c),
					Body:    c,
				},
				Facts: facts,
				Binding: adapter.PayloadBinding{
					ContractHash: adapter.ContractHash(c),
					FactsHash:    adapter.FactsHash(facts),
					PayloadHash:  "test-payload",
					Writes:       facts.Targets,
				},
				Stage: adapter.StagePrescreen,
			}
			got := adapter.AdmitCandidate(req)
			if got.Verdict != adapter.VerdictPass {
				t.Fatalf("程序 %s 的合法候选应 PASS，got %s/%s reason=%q", p.ID, got.Verdict, got.Code, got.Reason)
			}
		}
	})
}

func TestGetEvolutionContractReturnsCopy(t *testing.T) {
	reg := newDeclarationRegistry()
	first, ok := reg.GetEvolutionContract("go-demo")
	if !ok {
		t.Fatal("go-demo 没有 EvolutionContract")
	}
	if len(first.Scopes) == 0 {
		t.Fatal("go-demo Scopes 不应为空")
	}
	first.Scopes[0] = "MUTATED"
	first.VerificationByLevel["L2"] = "MUTATED"

	second, ok := reg.GetEvolutionContract("go-demo")
	if !ok {
		t.Fatal("go-demo 第二次读取失败")
	}
	if second.Scopes[0] == "MUTATED" {
		t.Fatal("GetEvolutionContract 返回了共享切片，契约可被调用方改坏")
	}
	if second.VerificationByLevel["L2"] == "MUTATED" {
		t.Fatal("GetEvolutionContract 返回了共享 map，契约可被调用方改坏")
	}
}

func TestRaisingCeilingRequiresApprove(t *testing.T) {
	db, err := store.Open(store.TestDSN)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// Keep this test's registry on one connection, isolated from package-wide resets.
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec("SET LOCAL search_path TO pg_temp").Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Migrator().CreateTable(&model.ProgramRegistry{}); err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(tx)
	const id = "approval-program"
	if err := repo.CreateRegistryProgram(model.NewProgramRegistry(id, id)); err != nil {
		t.Fatal(err)
	}
	reg := controlplane.NewRegistry("", "")
	signer, err := auth.NewSigner(make([]byte, 32), auth.DefaultTTL)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	controlplane.NewProgramHandler(reg, repo).RegisterEvolutionRoutes(router.Group("/api/v1", controlplane.RequireAuth(signer)))
	put := func(role, tag, body string) *httptest.ResponseRecorder {
		t.Helper()
		token, _, err := signer.Issue("approval-test", role, "org")
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPut, "/api/v1/programs/"+id+"/evolution-contract", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-Match", tag)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	contract, _ := reg.GetEvolutionContract("go-demo")
	contract.MaxLevel = adapter.LevelL1
	contract.Scopes = []string{"runtime"}
	contract.AllowedChangeTypes = []string{"PARAMETER"}
	contract.ForbiddenTargets = []adapter.ForbiddenTarget{{Kind: adapter.TargetPath, Value: "protected"}}
	body, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	first := put(rbac.RoleDeveloper, "0", string(body))
	if first.Code != http.StatusOK {
		t.Fatalf("first declaration: %d %s", first.Code, first.Body)
	}
	before, err := repo.GetRegistryProgram(id)
	if err != nil {
		t.Fatal(err)
	}
	cached, ok := reg.GetEvolutionContract(id)
	if !ok || before.EvolutionVersion != 1 || cached.MaxLevel != adapter.LevelL1 {
		t.Fatalf("first declaration not published: DB=%+v cache=%+v", before, cached)
	}
	tag := first.Header().Get("ETag")
	const raise = `{"max_level":"L2"}`
	for _, patch := range []string{raise, `{"scopes":["runtime","build"]}`, `{"allowed_change_types":["PARAMETER","CONFIG"]}`, `{"forbidden_targets":[]}`} {
		denied := put(rbac.RoleDeveloper, tag, patch)
		if denied.Code != http.StatusForbidden || !strings.Contains(denied.Body.String(), "APPROVAL_REQUIRED") {
			t.Fatalf("expected 403 APPROVAL_REQUIRED for %s, got %d %s", patch, denied.Code, denied.Body)
		}
		after, err := repo.GetRegistryProgram(id)
		if err != nil {
			t.Fatal(err)
		}
		current, _ := reg.GetEvolutionContract(id)
		if before.EvolutionVersion != after.EvolutionVersion || !reflect.DeepEqual(before.EvolutionContract, after.EvolutionContract) || !reflect.DeepEqual(current, cached) {
			t.Fatalf("unapproved %s changed row or cache", patch)
		}
	}
	approved := put(rbac.RoleOrgAdmin, tag, raise)
	after, err := repo.GetRegistryProgram(id)
	if err != nil {
		t.Fatal(err)
	}
	current, _ := reg.GetEvolutionContract(id)
	if approved.Code != http.StatusOK || after.EvolutionVersion != before.EvolutionVersion+1 ||
		after.EvolutionContract["max_level"] != "L2" || current.MaxLevel != adapter.LevelL2 {
		t.Fatalf("approved raise: HTTP %d %s, DB=%+v, cache=%+v", approved.Code, approved.Body, after, current)
	}
}

func TestRegisteredVerificationLayers(t *testing.T) {
	reg := newDeclarationRegistry()
	for _, id := range expectedProgramIDs() {
		t.Run(id, func(t *testing.T) {
			body, ok := reg.GetEvolutionContract(id)
			if !ok || len(body.VerificationByLevel) == 0 {
				t.Fatal("missing declaration")
			}
			frozen, err := adapter.FreezeVerification(body, strings.Repeat("a", 64), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			for key, want := range body.VerificationByLevel {
				got, err := frozen.VerificationFor(adapter.EvolutionLevel(key))
				if err != nil || got == nil || got.ID != want || got.Digest() == "" {
					t.Fatalf("%s[%s] = %+v: %v", id, key, got, err)
				}
			}
		})
	}
}
