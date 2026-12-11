package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// Carry the reviewed definition through the authenticated route, row CAS,
// registry publication and task creation. Read back both frozen task rows.
func TestVerificationApprovalAndTaskFreeze(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(t.TempDir(), "")
	repo := store.NewRepository(db)
	if err := SyncPrograms(reg, repo); err != nil {
		t.Fatal(err)
	}
	const program = "go-demo"
	body, version := readRegistryContract(t, repo, program)
	v, err := body.ResolveVerification(adapter.LevelL1)
	if err != nil {
		t.Fatal(err)
	}
	original := v.Digest()
	v.ID = "reviewed.measurement"
	v.MinRounds++
	client := newEvolutionClient(t, NewProgramHandler(reg, repo))
	tag := fmt.Sprint(version)
	check := func(role, reviewed, etag string, want int) {
		t.Helper()
		data, err := json.Marshal(map[string]interface{}{"definition": v, "reviewed_hash": reviewed})
		if err != nil {
			t.Fatal(err)
		}
		res := client.request("POST", program+"/verification-approvals", role, etag, string(data))
		requireEvolutionResponse(t, res, want, "")
	}
	// Create snapshots through the same Runner entry as POST /optimization/tasks.
	// Use a different process-local registry to cover publication across instances.
	r := NewRunner(NewRegistry(t.TempDir(), ""), nil, NewPersister(repo), nil)
	create := func() adapter.FrozenContract {
		t.Helper()
		task, err := r.Create(CreateTaskRequest{ProgramID: program,
			Goal: Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}, Rounds: 3})
		if err != nil {
			t.Fatal(err)
		}
		row, err := repo.GetTask(task.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		var f adapter.FrozenContract
		if err := json.Unmarshal(row.FrozenVerification, &f); err != nil {
			t.Fatal(err)
		}
		if err := f.CheckVerification(); err != nil || task.verificationHash == "" || f.VerificationHash != task.verificationHash {
			t.Fatalf("task snapshot differs from persisted row: %v", err)
		}
		// This registry has no runtime adapter. Wait for the real task to close
		// before another test can reset the database.
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			events, err := repo.ListTaskEvents(task.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			if len(events) > 0 && events[len(events)-1].Stage == "FAILED" {
				return f
			}
			time.Sleep(time.Millisecond * 10)
		}
		t.Fatal("task did not persist its terminal event")
		return f
	}
	old := create()
	t.Run("unapproved_id", func(t *testing.T) {
		res := client.request("PUT", program+"/evolution-contract", rbac.RoleOrgAdmin, tag,
			`{"verification_by_level":{"L1":"reviewed.measurement","L2":"verification.l2.source"}}`)
		requireEvolutionResponse(t, res, 400, v.ID)
	})
	t.Run("ordinary_put_cannot_publish_approval", func(t *testing.T) {
		res := client.request("PUT", program+"/evolution-contract", rbac.RoleDeveloper, tag,
			`{"approved_verification":{}}`)
		requireEvolutionResponse(t, res, 403, "APPROVAL_REQUIRED")
	})
	t.Run("developer", func(t *testing.T) { check(rbac.RoleDeveloper, v.Digest(), tag, 403) })
	t.Run("stale_review", func(t *testing.T) { check(rbac.RoleOrgAdmin, original, tag, 400) })
	requireRegistrySnapshot(t, repo, reg, program, body, version)
	check(rbac.RoleApprover, v.Digest(), tag, 204)
	check(rbac.RoleOrgAdmin, v.Digest(), tag, 412)
	next, nextVersion := readRegistryContract(t, repo, program)
	rec := next.ApprovedVerification[v.ID]
	if nextVersion <= version || rec.ApprovedBy != "test-user" || rec.ApprovedHash != v.Digest() {
		t.Fatalf("stored approval: row %d record %+v", nextVersion, rec)
	}
	get := client.request("GET", program+"/evolution-contract", rbac.RoleDeveloper, "", "")
	requireEvolutionResponse(t, get, 200, rec.ApprovedHash)
	requireEvolutionResponse(t, get, 200, "verification_contracts")
	check(rbac.RoleOrgAdmin, v.Digest(), fmt.Sprint(nextVersion), 400)
	newTask := create()
	before, err := old.VerificationFor(adapter.LevelL1)
	if err != nil || before == nil || before.Digest() != original {
		t.Fatalf("old task changed: %+v %v", before, err)
	}
	after, err := newTask.VerificationFor(adapter.LevelL1)
	if err != nil || after == nil || after.Digest() != v.Digest() || old.VerificationHash == newTask.VerificationHash {
		t.Fatalf("new task did not select approved definition: %+v %v", after, err)
	}
}

func TestTaskRejectsVerificationOverrides(t *testing.T) {
	for _, field := range []string{"level", "verification_id", "min_rounds", "method", "metric_effects", "approved_verification"} {
		t.Run(field, func(t *testing.T) {
			for _, form := range []string{`{"program_id":"p","%s":null}`, `{"goal":{"%s":null}}`} {
				var req CreateTaskRequest
				if err := json.Unmarshal([]byte(fmt.Sprintf(form, field)), &req); err == nil || !strings.Contains(err.Error(), field) {
					t.Fatalf("accepted override %s: %v", field, err)
				}
			}
		})
	}
}

func TestVerificationResumeKeepsTaskAnchor(t *testing.T) {
	for _, name := range []string{"matching", "missing_snapshot", "modified_snapshot", "different_valid_snapshot"} {
		t.Run(name, func(t *testing.T) {
			r := newResumeRunner(t)
			task := interruptedTask()
			f, err := r.freezeTaskVerification(task.ProgramID, goalToOptimizer(task.Goal))
			if err != nil {
				t.Fatal(err)
			}
			task.verificationHash = f.VerificationHash
			putTask(r, task)
			ckpt := checkpointFor(task, 1)
			ckpt.FrozenContract = &f
			switch name {
			case "missing_snapshot":
				ckpt.FrozenContract = nil
			case "modified_snapshot":
				delete(f.Verification.Layers, "L1")
			case "different_valid_snapshot":
				other, err := adapter.FreezeVerification(f.Body, f.Verification.EvaluatorID, nil, &adapter.BuildSpec{TestCommand: "different"})
				if err != nil {
					t.Fatal(err)
				}
				ckpt.FrozenContract = &other
			}
			cs := newFakeAgentCheckpointStore()
			cs.latest[task.TaskID] = ckpt
			r.SetCheckpointStore(cs)
			_, err = r.ResumeTask(context.Background(), task.TaskID)
			if (err == nil) != (name == "matching") {
				t.Fatalf("resume %s: %v", name, err)
			}
		})
	}
}

func TestAdmissionPreviewRejectsPolicyOverrides(t *testing.T) {
	reg := NewRegistry(t.TempDir(), "")
	client := newEvolutionClient(t, NewProgramHandler(reg, nil))
	for _, body := range []string{
		`{"verification_id":"other"}`,
		`{"facts":{"method":"other"}}`,
		`{"binding":{"min_rounds":1}}`,
		`{"contract":{"verification_by_level":{"L1":"other"}}}`,
	} {
		got := client.request("POST", "go-demo/candidate-admission", rbac.RoleViewer, "", body)
		requireEvolutionResponse(t, got, 400, `"code":"INVALID_REQUEST"`)
	}
}

func TestApproveVerificationGuards(t *testing.T) {
	current := adapter.EvolutionContract{
		Declared: true, MaxLevel: adapter.LevelL1,
		Scopes: []string{"runtime"}, AllowedChangeTypes: []string{"PARAMETER"},
		VerificationByLevel: map[string]string{"L1": "verification.l1.default"},
		ApprovalLevel:       "approve",
	}
	v, err := current.ResolveVerification(adapter.LevelL1)
	if err != nil {
		t.Fatal(err)
	}
	v.ID = "reviewed.guard"
	v.MinRounds = adapter.VerificationMinRoundsV1 + 1
	if _, err := approveVerification(current, v, v.Digest(), "user", rbac.RoleDeveloper); !errors.Is(err, errApprovalRequired) {
		t.Fatalf("developer approval: %v", err)
	}
	if _, err := approveVerification(current, v, strings.Repeat("0", 64), "user", rbac.RoleOrgAdmin); !errors.Is(err, errStaleVerificationApproval) {
		t.Fatalf("stale hash: %v", err)
	}
}
