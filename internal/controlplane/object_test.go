package controlplane

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
	"rsi-platform/internal/worker"
)

func TestTaskObjectAdmission(t *testing.T) {
	a, b := model.ProgramObject("a"), model.ProgramObject("b")
	t.Run("multi_rejected_before_registry", func(t *testing.T) {
		if _, err := (&Runner{}).Create(CreateTaskRequest{Objects: model.ObjectRefs{a, b}}); err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("create: %v", err)
		}
	})
	t.Run("goal_mismatch", func(t *testing.T) {
		if _, err := (&Runner{}).Create(CreateTaskRequest{Objects: model.ObjectRefs{a}, Goal: Goal{Object: &b}}); err == nil || !strings.Contains(err.Error(), "goal object") {
			t.Fatalf("create: %v", err)
		}
	})
	t.Run("unknown_kind", func(t *testing.T) {
		ref := model.ObjectRef{Kind: "unregistered", ID: "a"}
		if _, err := (&Runner{}).Create(CreateTaskRequest{Objects: model.ObjectRefs{ref}}); err == nil || !strings.Contains(err.Error(), "kind") {
			t.Fatalf("create: %v", err)
		}
	})
	t.Run("old_request_binds_optimizer_goal", func(t *testing.T) {
		var req CreateTaskRequest
		if err := json.Unmarshal([]byte(`{"program_id":"a","goal":{"minimize":["latency"]}}`), &req); err != nil {
			t.Fatal(err)
		}
		if err := req.bindObjects(); err != nil {
			t.Fatal(err)
		}
		goal := goalToOptimizer(req.Goal)
		if goal.Object == nil || *goal.Object != a || len(req.Objects) != 1 || req.Objects[0] != a {
			t.Fatalf("goal %+v, objects %+v", goal, req.Objects)
		}
	})
	t.Run("typed_request_projects_program", func(t *testing.T) {
		req := CreateTaskRequest{Objects: model.ObjectRefs{a}}
		if err := req.bindObjects(); err != nil || req.ProgramID != a.ID {
			t.Fatalf("program %q: %v", req.ProgramID, err)
		}
	})
}

func TestResourceTaskRejectsTwoObjectsHTTP(t *testing.T) {
	router, signer := newTestRouter(t)
	body := map[string]interface{}{
		"objects":   model.ObjectRefs{model.ProgramObject("a"), model.ProgramObject("b")},
		"task_name": "two targets",
	}
	rec := doJSON(router, signer, http.MethodPost, "/api/v1/tasks", body)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "got 2 objects") {
		t.Fatalf("task admission: %d %s", rec.Code, rec.Body)
	}
}

func TestJobResultsByObjectHTTP(t *testing.T) {
	mgr, dispatcher, handler := newWorkerTestHandler(time.Minute, "")
	if err := mgr.Register(&worker.Worker{ID: "executor", WorkerVersion: worker.CurrentWorkerVersion,
		Capabilities: worker.ExecutorCapabilities(worker.CapRemoteExec), Resources: worker.Resources{CPUTotal: 1, CPUAvailable: 1, MemoryTotalMB: 512, MemoryAvailableMB: 512}}); err != nil {
		t.Fatal(err)
	}
	submit := func(jobID, owner string) {
		t.Helper()
		j, err := dispatcher.Enqueue(worker.JobSpec{JobID: jobID, ProgramID: owner, Requirements: worker.Requirements{CPU: 1, MemoryMB: 1}})
		if err != nil {
			t.Fatal(err)
		}
		_, lease, ok, err := dispatcher.Claim("executor")
		if err != nil || !ok {
			t.Fatalf("claim: %t %v", ok, err)
		}
		// A pre-P4 worker reports the established scalar identity.
		_, err = dispatcher.Complete(worker.ResultReport{JobID: j.Spec.JobID, LeaseID: lease.LeaseID, WorkerID: "executor",
			Result: &benchmark.BenchmarkResult{ID: jobID, ProgramID: owner, Status: benchmark.StatusCompleted}})
		if err != nil {
			t.Fatal(err)
		}
	}
	submit("first", "a")
	submit("second", "b")
	submit("third", "a")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/jobs?group_by=object", nil))
	var body struct {
		Jobs   []worker.Job              `json:"jobs"`
		Groups []benchmark.ObjectResults `json:"results_by_object"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK || len(body.Jobs) != 3 || len(body.Groups) != 2 {
		t.Fatalf("%s, %v", rec.Body, err)
	}
	a, b := body.Groups[0], body.Groups[1]
	if a.Object != model.ProgramObject("a") || len(a.Results) != 2 || a.Results[0].ID != "first" || a.Results[1].ID != "third" ||
		b.Object != model.ProgramObject("b") || len(b.Results) != 1 || b.Results[0].ID != "second" {
		t.Fatalf("wrong grouping: %+v", body.Groups)
	}
}

func TestWorkbenchObjectSurvivesPersistence(t *testing.T) {
	svc := newTestService(t)
	p := NewPersister(svc.repo)
	const key = "prg_user_key"
	refs, err := p.EnsureBaseResources(key, "registered", "batch", "git")
	if err != nil {
		t.Fatal(err)
	}
	want := model.ProgramObject(key)
	row, err := p.CreateTask(refs, Goal{Object: &want, Minimize: []string{"latency"}, MaxExperiments: 1}, "sample")
	if err != nil {
		t.Fatal(err)
	}
	view, err := p.GetHistoricalTask(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := view.executionProgram()
	if err != nil || owner != key || view.ProgramID != "prg_"+key || view.Goal.Object == nil || *view.Goal.Object != want {
		t.Fatalf("history %+v owner %q: %v", view, owner, err)
	}
	wl, err := svc.repo.GetWorkload(refs.WorkloadID)
	if err != nil || wl.Object != want || row.Object != want {
		t.Fatalf("workload %+v, task %+v: %v", wl, row, err)
	}
	t.Run("matching_resource_fk", func(t *testing.T) {
		got, err := svc.resourceProgram(view.ProgramID, &want, nil)
		if err != nil || got != row.ProgramID {
			t.Fatalf("%q %v", got, err)
		}
	})
	t.Run("reject_wrong_resource_fk", func(t *testing.T) {
		if _, err := svc.resourceProgram("foreign", &want, nil); err == nil {
			t.Fatal("resource API accepted conflicting identities")
		}
	})
}

func TestJobAssemblyRejectsMultiObject(t *testing.T) {
	spec := benchmark.RunSpec{Objects: model.ObjectRefs{model.ProgramObject("a"), model.ProgramObject("b")}}
	_, err := (&RegistryJobSpecSource{}).BuildJobSpecForRun(nil, spec, benchmark.Workload{}, 1, worker.Requirements{}, nil)
	if err == nil || !strings.Contains(err.Error(), "2 objects") {
		t.Fatalf("job assembly: %v", err)
	}
}

func TestWorkbenchRejectsForeignDefaultWorkload(t *testing.T) {
	svc := newTestService(t)
	p := NewPersister(svc.repo)
	refs, err := p.EnsureBaseResources("original", "first", "batch", "git")
	if err != nil {
		t.Fatal(err)
	}
	// A valid workload owned by another program was assigned the deterministic
	// resource ID reserved for the second task. The FK itself is well-formed.
	wl := model.NewWorkload(refs.ProgramID, "foreign", "bench", nil)
	wl.ID, wl.Object = "wl_next", refs.Object
	if err := svc.repo.Create(wl); err != nil {
		t.Fatal(err)
	}
	if _, err := p.EnsureBaseResources("next", "second", "batch", "git"); err == nil || !strings.Contains(err.Error(), "workload") {
		t.Fatalf("attached a foreign workload: %v", err)
	}
}

func TestWorkbenchRejectsRegisteredKeyOwnedByResource(t *testing.T) {
	svc := newTestService(t)
	ordinary, err := svc.AddProgram("org_test", "prj_test", "resource", "batch", "git")
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewPersister(svc.repo).EnsureBaseResources(ordinary.ID, "workbench", "batch", "git")
	if !errors.Is(err, errTaskObjectConflict) {
		t.Fatalf("conflicting owner must block in-memory fallback: %v", err)
	}
}
