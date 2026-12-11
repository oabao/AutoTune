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

type verificationWorkerAdapter struct {
	*fakeAdapter
	testCommand string
}

func (a *verificationWorkerAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx.Build != nil {
		a.testCommand = ctx.Build.TestCommand
	}
	return a.fakeAdapter.ValidateCorrectness(ctx)
}

func TestWorkerFrozenVerification(t *testing.T) {
	a := &verificationWorkerAdapter{fakeAdapter: newFakeAdapter()}
	config := strings.Repeat("a", 64)
	f, err := adapter.FreezeVerification(adapter.ConservativeDefaultContract(), config, nil, &adapter.BuildSpec{TestCommand: "registered-check"})
	if err != nil {
		t.Fatal(err)
	}
	input := adapter.ParameterInputs("fixture", "", nil, map[string]interface{}{"width": 2})
	input.AdapterID, input.AdapterVersion = a.Describe().ExecutionIdentity("", "")
	p := adapter.FreezeParameters("candidate", f, map[string]string{"width": "runtime"}, input)
	if err := p.BindCandidateChange(config, a.Describe()); err != nil {
		t.Fatal(err)
	}
	spec := NewJobSpec(&adapter.Context{Candidate: &p}, benchmark.RunSpec{}, benchmark.Workload{}, 3, Requirements{})
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	var wire JobSpec
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	executor := NewExecutor(func(string) (adapter.Adapter, error) { return a, nil })
	if out := executor.Execute(wire); out.Err() != nil || a.testCommand != "registered-check" {
		t.Fatalf("approved candidate: %v, check %q", out.Err(), a.testCommand)
	}
	for name, mutate := range map[string]func(*JobSpec){
		"frozen_rounds": func(j *JobSpec) {
			v := j.FrozenContract.Verification.Layers["L1"]
			v.MinRounds++
			j.FrozenContract.Verification.Layers["L1"] = v
		},
		"frozen_checks":   func(j *JobSpec) { j.FrozenContract.Verification.Build.TestCommand = "different" },
		"candidate_level": func(j *JobSpec) { j.CandidateChange.Level = adapter.LevelL2 },
		"candidate_reference": func(j *JobSpec) {
			j.CandidateChange.VerificationHash = strings.Repeat("b", 64)
			// Reseal the payload to isolate the independent policy comparison.
			actual := p.Execution
			actual.Change = j.CandidateChange
			j.PayloadBinding = adapter.BindPayload(j.FrozenContract, j.AdmissionFacts, actual)
		},
		"binding_hash":   func(j *JobSpec) { j.PayloadBinding.VerificationHash = "" },
		"strip_snapshot": func(j *JobSpec) { j.FrozenContract.Verification = nil; j.FrozenContract.VerificationHash = "" },
	} {
		t.Run(name, func(t *testing.T) {
			j := wire.snapshot()
			mutate(&j)
			before := executor.Admission.Resolve.Load()
			if out := executor.Execute(j); out.Err() == nil || before != executor.Admission.Resolve.Load() {
				t.Fatalf("tampered job reached resolution: %v", out.Err())
			}
		})
	}
	t.Run("missing_snapshot_message", func(t *testing.T) {
		j := wire.snapshot()
		j.FrozenContract.Verification = nil
		j.FrozenContract.VerificationHash = ""
		j.CandidateChange.VerificationHash = ""
		actual := p.Execution
		actual.Change = j.CandidateChange
		j.PayloadBinding = adapter.BindPayload(j.FrozenContract, j.AdmissionFacts, actual)
		if out := executor.Execute(j); out.Err() == nil || !strings.Contains(out.Err().Error(), "missing frozen verification snapshot") {
			t.Fatalf("missing snapshot: %v", out.Err())
		}
	})
	t.Run("worker_negotiation", func(t *testing.T) {
		m := NewManager(time.Minute)
		d := NewDispatcher(m)
		caps := slices.DeleteFunc(ExecutorCapabilities(CapRemoteExec), func(c string) bool { return c == verificationCapability })
		if err := m.Register(&Worker{ID: "previous", WorkerVersion: CurrentWorkerVersion, Capabilities: caps,
			Resources: Resources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 1024, MemoryAvailableMB: 1024}}); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Enqueue(wire); err != nil {
			t.Fatal(err)
		}
		if _, _, claimed, err := d.Claim("previous"); err != nil || claimed {
			t.Fatalf("older worker got P6 job: claimed=%v err=%v", claimed, err)
		}
	})
}
