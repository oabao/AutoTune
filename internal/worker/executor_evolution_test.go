package worker

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

func admissionJob(kind adapter.ChangeKind) JobSpec {
	c := adapter.FreezeContract(adapter.ConservativeDefaultContract())
	input := adapter.ParameterInputs("fixture", "", nil, map[string]interface{}{"width": 2})
	p := adapter.FreezeParameters(adapter.AdmissionCandidateID("fixture"), c, map[string]string{"width": "runtime"}, input)
	// Defense fixture: G2's typed fact, including kinds that the L1 searcher cannot produce.
	p.Request.Facts.Kind = kind
	p.Request.Binding = adapter.BindPayload(c, p.Request.Facts, p.Execution)
	return NewJobSpec(&adapter.Context{Candidate: &p}, benchmark.RunSpec{ProgramID: "fixture"}, benchmark.Workload{}, 1, Requirements{})
}

func TestExecutorRejectsBeforeResolvingAdapter(t *testing.T) {
	calls := 0
	e := NewExecutor(func(string) (adapter.Adapter, error) { calls++; return newFakeAdapter(), nil })
	spec := admissionJob(adapter.ChangeParameter)
	spec.FrozenContract.Version++
	r := e.Execute(spec)
	if r.Rejection == nil || r.Rejection.Code != adapter.CodeDeclarationInvalid || r.Rejection.RoleID != "G3-worker-boundary" || calls != 0 {
		t.Fatalf("rejection=%+v resolve=%d", r.Rejection, calls)
	}
	if e.Execute(admissionJob(adapter.ChangeParameter)).Err() != nil || calls != 1 {
		t.Fatalf("valid control did not execute: resolve=%d", calls)
	}
}

func TestExecutorDetectsTamperedContract(t *testing.T) {
	t.Run("payload_binding_mismatch", func(t *testing.T) {
		for _, change := range []func(*JobSpec){
			func(j *JobSpec) { j.Configuration["width"] = 3 },
			func(j *JobSpec) { j.Configuration["other"] = 2 },
			func(j *JobSpec) { delete(j.Configuration, "width") },
			func(j *JobSpec) { j.PayloadBinding.FactsHash = "wrong" },
			func(j *JobSpec) { j.CandidateID = "different" },
			func(j *JobSpec) { j.AdapterID = "different" },
			func(j *JobSpec) { j.AdapterVersion = "different" },
			func(j *JobSpec) { j.Source.Command = "different" },
			func(j *JobSpec) { j.Source.WorkDir = "different" },
			func(j *JobSpec) { j.Source.Baseline = map[string]interface{}{"inherited": false} },
		} {
			spec := admissionJob(adapter.ChangeParameter)
			change(&spec)
			e := NewExecutor(func(string) (adapter.Adapter, error) { return newFakeAdapter(), nil })
			r := e.Execute(spec)
			if r.Rejection == nil || r.Rejection.Code != adapter.CodeBindingMismatch || e.Admission.Resolve.Load() != 0 {
				t.Fatalf("rejection=%+v resolve=%d", r.Rejection, e.Admission.Resolve.Load())
			}
		}
	})
}

func TestExecutorDerivesKindFromPayload(t *testing.T) {
	t.Run("frozen_facts_not_guessed", func(t *testing.T) {
		e := NewExecutor(func(string) (adapter.Adapter, error) { return newFakeAdapter(), nil })
		spec := admissionJob(adapter.ChangeRuntime)
		r := e.Execute(spec)
		if r.Rejection == nil || r.Rejection.Code != adapter.CodeKindNotAllowed || e.Admission.Resolve.Load() != 0 {
			t.Fatalf("frozen RUNTIME with parameter-shaped payload: rejection=%+v resolve=%d", r.Rejection, e.Admission.Resolve.Load())
		}
	})
}
