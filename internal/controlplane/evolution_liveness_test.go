package controlplane

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"reflect"
	"strconv"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
	"rsi-platform/internal/worker"
)

func workerRejectionRow(t *testing.T) (model.AdmissionEvent, adapter.AdmissionRejection) {
	t.Helper()
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	if err := db.AutoMigrate(&model.AdmissionEvent{}); err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	repo := store.NewRepository(tx)
	reg, _ := newProgramTestEnv(t)
	client := newEvolutionClient(t, NewProgramHandler(reg, repo))
	ex := worker.NewExecutor(func(string) (adapter.Adapter, error) {
		t.Fatal("resolve called for incomplete contract")
		return nil, nil
	})
	ex.Admission.Sink = AdmissionEventSink(repo)
	id := adapter.AdmissionCandidateID("go-demo")
	out := ex.Execute(worker.JobSpec{ProgramID: "go-demo", CandidateID: id})
	if out.Rejection == nil {
		t.Fatal("missing worker rejection")
	}
	w := client.request(http.MethodGet, "go-demo/admission-events", rbac.RoleViewer, "", "")
	var rows []model.AdmissionEvent
	if err := json.Unmarshal(w.Body.Bytes(), &rows); w.Code != 200 || err != nil {
		t.Fatalf("read events: %d %v", w.Code, err)
	}
	var count int
	var found model.AdmissionEvent
	for _, row := range rows {
		if row.CandidateID == id {
			count++
			found = row
		}
	}
	if count != 1 {
		t.Fatalf("event %q stored %d times", id, count)
	}
	w = client.request(http.MethodGet, "cpp-demo/admission-events", rbac.RoleViewer, "", "")
	if err := json.Unmarshal(w.Body.Bytes(), &rows); w.Code != 200 || err != nil {
		t.Fatalf("second program: %d %v", w.Code, err)
	}
	for _, row := range rows {
		if row.CandidateID == id {
			t.Fatal("event visible to another program")
		}
	}
	return found, *out.Rejection
}

func TestAdmissionRoleIDPresentInEvents(t *testing.T) {
	row, ev := workerRejectionRow(t)
	if row.RoleID != "G3-worker-boundary" || row.FormID != "F3" || row.Stage != "G3" ||
		row.Code != adapter.CodeDeclarationInvalid || row.Reason != ev.Reason || row.Verdict != "INVALID" || row.CounterValue != ev.CounterValue {
		t.Fatalf("persisted=%+v observed=%+v", row, ev)
	}
}

func TestAdmissionRoleIDIdentitiesAreComplete(t *testing.T) {
	t.Run("role_identities", func(t *testing.T) {
		files := map[string]string{"../agent/agent.go": "Runner", "../optimizer/engine.go": "Engine", "../worker/executor.go": "Executor"}
		expected := map[string]string{
			"G1-config-branch": "Runner.Run", "G1-source-branch": "Runner.Run", "G2-candidate-loop": "Runner.Run",
			"G3-source-final": "Runner.RunSourceOptimization", "G1-engine-pregen": "Engine.Run",
			"G2-engine-loop": "Engine.Run", "G3-worker-boundary": "Executor.Execute",
		}
		actual := make(map[string]string)
		for path, receiver := range files {
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil {
					continue
				}
				ptr, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
				if !ok {
					continue
				}
				id, ok := ptr.X.(*ast.Ident)
				if !ok || id.Name != receiver {
					continue
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "admit" {
						return true
					}
					lit, ok := call.Args[0].(*ast.BasicLit)
					if !ok {
						t.Fatal("role is not a literal at gate call")
					}
					role, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					if earlier, duplicate := actual[role]; duplicate {
						t.Fatalf("duplicate %q in %s and %s", role, earlier, fn.Name)
					}
					actual[role] = receiver + "." + fn.Name.Name
					return true
				})
			}
		}
		if !reflect.DeepEqual(actual, expected) {
			t.Fatalf("gate identities=%v", actual)
		}
		row, _ := workerRejectionRow(t)
		if row.RoleID != "G3-worker-boundary" {
			t.Fatalf("persisted role=%q", row.RoleID)
		}
	})
	t.Run("event_schema_seven_fields", func(t *testing.T) {
		want := map[string]bool{"stage": true, "candidate_id": true, "role_id": true, "form_id": true, "verdict": true, "code": true, "reason": true}
		row, _ := workerRejectionRow(t)
		typ := reflect.TypeOf(row)
		if typ.NumField() != 8 || typ.Field(7).Tag.Get("json") != "counter_value" {
			t.Fatalf("unexpected event type %v", typ)
		}
		for i := 0; i < 7; i++ {
			name := typ.Field(i).Tag.Get("json")
			if !want[name] || reflect.ValueOf(row).Field(i).String() == "" {
				t.Fatalf("missing or unexpected %q: %+v", name, row)
			}
			delete(want, name)
		}
	})
}
