package worker

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

func parameterJobWithChange(t *testing.T, m *adapter.Manifest) JobSpec {
	t.Helper()
	input := adapter.ParameterInputs("fixture", "", nil, map[string]interface{}{"width": 2})
	input.AdapterID, input.AdapterVersion = m.ExecutionIdentity("", "")
	p := adapter.FreezeParameters("candidate", adapter.TaskContract(nil), map[string]string{"width": "runtime"}, input)
	if err := p.BindCandidateChange(strings.Repeat("a", 64), m); err != nil {
		t.Fatal(err)
	}
	spec := NewJobSpec(&adapter.Context{Candidate: &p}, benchmark.RunSpec{}, benchmark.Workload{}, 1, Requirements{})
	p.Execution.Change.TargetProgramIDs[0] = "changed after binding"
	return spec
}

func TestWorkerCandidateChange(t *testing.T) {
	a := newFakeAdapter()
	a.manifest.Dependencies = []string{"upstream"}
	spec := parameterJobWithChange(t, a.manifest)
	executor := NewExecutor(func(string) (adapter.Adapter, error) { return a, nil })
	t.Run("json_roundtrip", func(t *testing.T) {
		data, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		var wire JobSpec
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatal(err)
		}
		if wire.CandidateChange == nil || wire.CandidateChange.Fingerprint() != spec.CandidateChange.Fingerprint() {
			t.Fatalf("lost candidate change on wire: %s", data)
		}
		if out := executor.Execute(wire); out.Err() != nil || a.applyCalls != 1 {
			t.Fatalf("round trip: err=%v apply=%d", out.Err(), a.applyCalls)
		}
	})
	for name, edit := range map[string]func(*JobSpec){
		"removed_envelope":  func(j *JobSpec) { j.CandidateChange = nil },
		"changed_evaluator": func(j *JobSpec) { j.CandidateChange.EvaluatorConfigID = strings.Repeat("b", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			j := spec.snapshot()
			edit(&j)
			resolves := executor.Admission.Resolve.Load()
			out := executor.Execute(j)
			if out.Rejection == nil || out.Rejection.Code != adapter.CodeBindingMismatch || executor.Admission.Resolve.Load() != resolves {
				t.Fatalf("worker accepted changed execution identity: %+v", out)
			}
		})
	}
	t.Run("changed_manifest", func(t *testing.T) {
		a.manifest.Dependencies = nil
		before := a.applyCalls
		out := executor.Execute(spec)
		if out.Err() == nil || !strings.Contains(out.Err().Error(), "dependency_prerequisites") || a.applyCalls != before {
			t.Fatalf("err=%v apply=%d before=%d", out.Err(), a.applyCalls, before)
		}
	})
	t.Run("unsupported_version_with_matching_digest", func(t *testing.T) {
		// A newer producer could seal a version this worker cannot execute.
		j := spec.snapshot()
		j.CandidateChange.RollbackProtocolVersion++
		input := adapter.ParameterInputs(j.ProgramID, j.Source.WorkDir, j.Source.Baseline, j.Configuration)
		input.CandidateID, input.AdapterID, input.AdapterVersion = j.CandidateID, j.AdapterID, j.AdapterVersion
		input.Change = j.CandidateChange
		j.PayloadBinding = adapter.BindPayload(j.FrozenContract, j.admissionRequest().Facts, input)
		before := executor.Admission.Resolve.Load()
		out := executor.Execute(j)
		if out.Err() == nil || !strings.Contains(out.Err().Error(), "rollback_protocol_version") || executor.Admission.Resolve.Load() != before {
			t.Fatalf("err=%v resolves=%d before=%d", out.Err(), executor.Admission.Resolve.Load(), before)
		}
	})
}

func TestCandidateChangeWorkerNegotiation(t *testing.T) {
	mgr := NewManager(time.Minute)
	d := NewDispatcher(mgr)
	spec := parameterJobWithChange(t, newFakeAdapter().Describe())
	register := func(caps []string) {
		t.Helper()
		if err := mgr.Register(&Worker{ID: "worker", WorkerVersion: CurrentWorkerVersion, Capabilities: caps,
			Resources: Resources{CPUTotal: 1, CPUAvailable: 1, MemoryTotalMB: 512, MemoryAvailableMB: 512}}); err != nil {
			t.Fatal(err)
		}
	}
	register([]string{CapRemoteExec, prerecheckCapability})
	if _, err := d.Enqueue(spec); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := d.Claim("worker"); err != nil || ok || d.CanDispatch(spec.Requirements) {
		t.Fatalf("legacy worker: claim=%t err=%v", ok, err)
	}
	spec.CandidateChange.TargetProgramIDs[0] = "changed by producer"
	register(ExecutorCapabilities(CapRemoteExec))
	claim, _, ok, err := d.Claim("worker")
	if err != nil || !ok || claim == nil || claim.CandidateChange == nil || !slices.Equal(claim.CandidateChange.TargetProgramIDs, []string{"fixture"}) {
		t.Fatalf("upgraded worker: claim=%+v ok=%t err=%v", claim, ok, err)
	}
	claim.CandidateChange.TargetProgramIDs[0] = "changed by claimer"
	jobs := d.ListJobs("worker", JobClaimed)
	if len(jobs) != 1 || jobs[0].Spec.CandidateChange == nil || !slices.Equal(jobs[0].Spec.CandidateChange.TargetProgramIDs, []string{"fixture"}) {
		t.Fatalf("queued envelope after mutating claim: %+v", jobs)
	}
}
