package worker_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/worker"
	"rsi-platform/tests/admissioninput/jobfixture"
)

func TestOldWorkerClaimRejected(t *testing.T) {
	t.Run("below_min_worker_version", func(t *testing.T) {
		// A zero version is omitted on the wire, as in a legacy registration.
		for _, version := range []int{0, worker.MinWorkerVersion - 1} {
			checkClaimVersion(t, version, worker.ExecutorCapabilities(worker.CapRemoteExec), "min_worker_version")
		}
	})
	t.Run("missing_prerecheck_capability", func(t *testing.T) {
		checkClaimVersion(t, worker.CurrentWorkerVersion, []string{worker.CapRemoteExec}, "execution_prerecheck.v1")
	})
}

func checkClaimVersion(t *testing.T, version int, caps []string, reason string) {
	t.Helper()
	mgr := worker.NewManager(time.Minute)
	dispatcher := worker.NewDispatcher(mgr)
	srv := httptest.NewServer(controlplane.NewWorkerHandler(mgr, dispatcher, "").Handler())
	defer srv.Close()
	client := worker.NewClient(srv.URL, "")
	resources := worker.Resources{CPUTotal: 2, CPUAvailable: 2, MemoryTotalMB: 512, MemoryAvailableMB: 512}
	register := func(version int, caps []string) {
		t.Helper()
		reply, err := client.Register(worker.RegisterRequest{
			WorkerID: "w", WorkerVersion: version, Resources: resources, Capabilities: caps,
		})
		if err != nil || reply == nil || reply.MinWorkerVersion != worker.MinWorkerVersion {
			t.Fatalf("registration version=%d: reply=%+v err=%v", version, reply, err)
		}
	}

	// No job-specific capability requirements: the protocol floor still applies.
	spec := jobfixture.WithAdmission(worker.JobSpec{
		JobID: "job", CandidateID: "candidate", ProgramID: "fixture", AdapterID: "fixture",
		Configuration: map[string]interface{}{"workers": 2},
		Requirements:  worker.Requirements{CPU: 1, MemoryMB: 128},
	})
	if _, err := dispatcher.Enqueue(spec); err != nil {
		t.Fatal(err)
	}
	register(version, caps)
	claim, err := client.Claim("w")
	if claim != nil || err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("old_worker_rejected version=%d caps=%v: want %q, got claim=%+v err=%v", version, caps, reason, claim, err)
	}
	w, err := mgr.Get("w")
	if err != nil || w.Resources != resources || mgr.ActiveLeaseCount("w") != 0 {
		t.Fatalf("rejected claim changed resources or leases: worker=%+v err=%v", w, err)
	}
	if dispatcher.CanDispatch(spec.Requirements) {
		t.Fatal("incompatible worker is still advertised as dispatchable")
	}
	t.Logf("old_worker_rejected worker_version=%d min_worker_version=%d reason=%s", version, worker.MinWorkerVersion, reason)

	// Re-register the same ID after an upgrade and claim the original queued job.
	register(worker.MinWorkerVersion, worker.ExecutorCapabilities(worker.CapRemoteExec))
	if !dispatcher.CanDispatch(spec.Requirements) {
		t.Fatal("compatible worker cannot dispatch the pending job")
	}
	resp, err := srv.Client().Post(srv.URL+"/api/v1/workers/w/claim", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("new_worker_allowed: status=%d body=%s err=%v", resp.StatusCode, data, err)
	}
	var current worker.ClaimResponse
	if err := json.Unmarshal(data, &current); err != nil || !current.Assigned || current.Spec == nil || current.Lease == nil ||
		current.Spec.JobID != spec.JobID || current.Lease.JobID != spec.JobID || current.Lease.WorkerID != "w" {
		t.Fatalf("new_worker_allowed: claim=%+v err=%v", current, err)
	}
	t.Logf("new_worker_allowed job=%s lease=%s", current.Spec.JobID, current.Lease.LeaseID)

	// The old response shape can decode a real claim carrying G3 evidence.
	// This is why the server must decide eligibility before issuing the lease.
	if current.Spec.FrozenContract.Hash == "" || current.Spec.PayloadBinding.PayloadHash == "" || current.Spec.AdmissionFacts.Kind == "" {
		t.Fatal("claim fixture is missing admission evidence")
	}
	var legacy struct {
		Assigned bool `json:"assigned"`
		Spec     struct {
			JobID         string         `json:"job_id"`
			Configuration map[string]int `json:"configuration"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil || !legacy.Assigned ||
		legacy.Spec.JobID != spec.JobID || legacy.Spec.Configuration["workers"] != 2 {
		t.Fatalf("standard_json_decoder: legacy=%+v err=%v", legacy, err)
	}
	t.Logf("standard_json_decoder decoded job=%s", legacy.Spec.JobID)
}
