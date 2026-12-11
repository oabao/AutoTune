package worker

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
)

func TestWorkerObjectBoundary(t *testing.T) {
	a, b := model.ProgramObject("a"), model.ProgramObject("b")
	spec := NewJobSpec(nil, benchmark.RunSpec{Objects: model.ObjectRefs{a, b}}, benchmark.Workload{}, 1, Requirements{})
	t.Run("batch_rejection_is_atomic", func(t *testing.T) {
		d := NewDispatcher(nil)
		if _, err := d.EnqueueBatch([]JobSpec{{JobID: "first"}, spec}); err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("batch: %v", err)
		}
		if got := len(d.ListJobs("", "")); got != 0 {
			t.Fatalf("%d jobs queued", got)
		}
	})
	t.Run("direct_enqueue", func(t *testing.T) {
		if _, err := NewDispatcher(nil).Enqueue(spec); err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("enqueue: %v", err)
		}
	})
	t.Run("multi_before_adapter_resolution", func(t *testing.T) {
		job := admissionJob(adapter.ChangeParameter)
		job.Objects = spec.Objects
		executor := NewExecutor(func(string) (adapter.Adapter, error) {
			t.Fatal("resolved an adapter")
			return nil, nil
		})
		if err := executor.Execute(job).Err(); err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("execute: %v", err)
		}
	})
	t.Run("incomplete_job_checks_objects_first", func(t *testing.T) {
		executor := NewExecutor(func(string) (adapter.Adapter, error) {
			t.Fatal("resolved an adapter")
			return nil, nil
		})
		job := JobSpec{JobID: "incomplete", Objects: spec.Objects}
		if err := executor.Execute(job).Err(); err == nil || !strings.Contains(err.Error(), "2 objects") {
			t.Fatalf("incomplete job: %v", err)
		}
	})
	t.Run("typed_target_must_match_signed_payload", func(t *testing.T) {
		job := parameterJobWithChange(t, newFakeAdapter().Describe())
		job.Objects = model.ObjectRefs{a}
		executor := NewExecutor(func(string) (adapter.Adapter, error) {
			t.Fatal("resolved an adapter")
			return nil, nil
		})
		if err := executor.Execute(job).Err(); err == nil || !strings.Contains(err.Error(), "program_id") {
			t.Fatalf("execute: %v", err)
		}
	})
	t.Run("legacy_program_id_tampering_still_reaches_g3", func(t *testing.T) {
		job := parameterJobWithChange(t, newFakeAdapter().Describe())
		job.Objects = model.ObjectRefs{model.ProgramObject(job.ProgramID)}
		job.ProgramID = ""
		executor := NewExecutor(func(string) (adapter.Adapter, error) { return newFakeAdapter(), nil })
		out := executor.Execute(job)
		if out.Rejection == nil || out.Rejection.Code != adapter.CodeBindingMismatch || executor.Admission.Resolve.Load() != 0 {
			t.Fatalf("lost G3 rejection: %+v", out)
		}
	})
}

func TestJobCandidateCannotReplaceDeclaredObject(t *testing.T) {
	original := admissionJob(adapter.ChangeParameter)
	payload := adapter.FreezeParameters(original.CandidateID, original.FrozenContract, map[string]string{"width": "runtime"},
		adapter.ParameterInputs("fixture", "", nil, original.Configuration))
	j := NewJobSpec(&adapter.Context{Candidate: &payload}, benchmark.RunSpec{Objects: model.ObjectRefs{model.ProgramObject("other")}},
		benchmark.Workload{}, 1, Requirements{})
	if j.ProgramID != "other" {
		t.Fatalf("candidate replaced independent owner: %+v", j)
	}
	e := NewExecutor(func(string) (adapter.Adapter, error) { return newFakeAdapter(), nil })
	out := e.Execute(j)
	if out.Rejection == nil || out.Rejection.Code != adapter.CodeBindingMismatch || e.Admission.Resolve.Load() != 0 {
		t.Fatalf("bad target reached resolver: %+v", out)
	}
}
