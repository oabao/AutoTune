package optimizer

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// The metric is the actual size of the input. Both arms run the benchmark
// engine, including correctness and aggregation, before either policy scores it.
type sizeVerificationAdapter struct{ fakeAdapter }

func (*sizeVerificationAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Metrics: map[string]adapter.MetricValue{
		"size": {Value: float64(len(ctx.Configuration["input"].(string)))},
	}}, nil
}

func TestFrozenVerificationEvaluation(t *testing.T) {
	a := &sizeVerificationAdapter{}
	be := benchmark.NewEngineWithRounds(3)
	run := func(n int) *benchmark.BenchmarkResult {
		t.Helper()
		res, err := be.RunBenchmark(a, &adapter.Context{ProgramID: "p", Configuration: map[string]interface{}{"input": strings.Repeat("x", n)}},
			benchmark.Workload{}, benchmark.RunSpec{ProgramID: "p"})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	base, result := run(100), run(110)
	baseline := map[string]float64{"size": base.Metrics["size"].Mean}
	stats := map[string]benchmark.MetricStats{"size": *base.Metrics["size"]}
	goal := &Goal{Minimize: []string{"size"}, MaxExperiments: 1}
	body := adapter.EvolutionContract{Declared: true, MaxLevel: adapter.LevelL1, Scopes: []string{"runtime"},
		AllowedChangeTypes: []string{"PARAMETER"}, ApprovalLevel: "approve",
		VerificationByLevel: map[string]string{"L1": "verification.l1.default"}}
	goalID, err := goal.EvaluatorConfigID()
	if err != nil {
		t.Fatal(err)
	}
	type experiment struct {
		task adapter.FrozenContract
		p    adapter.CandidatePayload
	}
	freeze := func(c adapter.EvolutionContract) experiment {
		t.Helper()
		task, err := adapter.FreezeVerification(c, goalID, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		g, err := goal.VerificationGoal(task, adapter.LevelL1)
		if err != nil {
			t.Fatal(err)
		}
		config, err := g.EvaluatorConfigID()
		if err != nil {
			t.Fatal(err)
		}
		input := adapter.ParameterInputs("p", "", base.Configuration, result.Configuration)
		p := adapter.FreezeParameters("same-candidate", task, map[string]string{"input": "runtime"}, input)
		if err := p.BindCandidateChange(config, a.Describe()); err != nil {
			t.Fatal(err)
		}
		return experiment{task, p}
	}
	A := freeze(body)
	v, err := body.ResolveVerification(adapter.LevelL1)
	if err != nil {
		t.Fatal(err)
	}
	v.ID, v.MetricEffects = "approved.size", map[string]float64{"size": .20}
	if err := body.RegisterApprovedVerification(adapter.ApprovedVerification{Definition: v, ApprovedHash: v.Digest(), ApprovedBy: "reviewer"}); err != nil {
		t.Fatal(err)
	}
	B := freeze(body)
	score := func(e experiment, g *Goal) (*Evaluation, error) {
		return EvaluateTaskCandidate(e.task, e.p.Request, e.p.Execution.Change, "p", nil, result, baseline, stats, g)
	}
	expect := func(e experiment, want string) *Evaluation {
		t.Helper()
		got, err := score(e, goal)
		if err != nil || got.Classification != want {
			t.Fatalf("evaluation = %+v, %v, want %s", got, err, want)
		}
		return got
	}
	t.Run("default_regression", func(t *testing.T) { expect(A, ClassRegression) })
	t.Run("approved_effect", func(t *testing.T) {
		ev := expect(B, ClassValid)
		if !strings.Contains(ev.Reason, v.ID) || !strings.Contains(ev.Reason, "20%") {
			t.Fatalf("missing applied threshold: %s", ev.Reason)
		}
	})
	t.Run("approved_minimum", func(t *testing.T) {
		c := adapter.CloneEvolutionContract(body)
		v := v
		v.ID, v.MinRounds = "approved.four", 4
		if err := c.RegisterApprovedVerification(adapter.ApprovedVerification{Definition: v, ApprovedHash: v.Digest(), ApprovedBy: "reviewer"}); err != nil {
			t.Fatal(err)
		}
		expect(freeze(c), ClassPromising)
	})
	t.Run("other_task", func(t *testing.T) {
		mixed := experiment{B.task, A.p}
		if _, err := score(mixed, goal); err == nil {
			t.Fatal("candidate scored against another task")
		}
	})
	t.Run("different_goal", func(t *testing.T) {
		if _, err := score(A, &Goal{Minimize: []string{"other"}, MaxExperiments: 1}); err == nil {
			t.Fatal("changed goal accepted")
		}
	})
	t.Run("different_frozen_evaluator", func(t *testing.T) {
		otherGoal := &Goal{Minimize: []string{"size"}, MaxExperiments: 1, PracticalEffects: map[string]float64{"size": .01}}
		otherID, err := otherGoal.EvaluatorConfigID()
		if err != nil {
			t.Fatal(err)
		}
		task, err := adapter.FreezeVerification(body, otherID, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		input := adapter.ParameterInputs("p", "", base.Configuration, result.Configuration)
		p := adapter.FreezeParameters("same-candidate", task, map[string]string{"input": "runtime"}, input)
		if err := p.BindCandidateChange(goalID, a.Describe()); err != nil {
			t.Fatal(err)
		}
		if _, err := EvaluateTaskCandidate(task, p.Request, p.Execution.Change, "p", nil, result, baseline, stats, goal); err == nil {
			t.Fatal("accepted a task frozen for another evaluator")
		}
	})
	t.Run("different_task_snapshot", func(t *testing.T) {
		other, err := adapter.FreezeVerification(body, goalID, nil, &adapter.BuildSpec{TestCommand: "different"})
		if err != nil {
			t.Fatal(err)
		}
		input := adapter.ParameterInputs("p", "", base.Configuration, result.Configuration)
		p := adapter.FreezeParameters("same-candidate", other, map[string]string{"input": "runtime"}, input)
		if err := p.BindCandidateChange(goalID, a.Describe()); err != nil {
			t.Fatal(err)
		}
		if _, err := EvaluateTaskCandidate(A.task, p.Request, p.Execution.Change, "p", nil, result, baseline, stats, goal); err == nil {
			t.Fatal("accepted a candidate bound to another task snapshot")
		}
	})
	t.Run("changed_definition", func(t *testing.T) {
		damaged := A
		damaged.task = A.task.Clone()
		v := damaged.task.Verification.Layers["L1"]
		v.Method = "unsupported"
		damaged.task.Verification.Layers["L1"] = v
		if _, err := score(damaged, goal); err == nil {
			t.Fatal("modified statistics accepted at evaluation")
		}
	})
}

func TestSourceVerificationNeedsTestResult(t *testing.T) {
	goal := &Goal{Minimize: []string{"size"}, MaxExperiments: 1}
	id, err := goal.EvaluatorConfigID()
	if err != nil {
		t.Fatal(err)
	}
	body := adapter.EvolutionContract{Declared: true, MaxLevel: adapter.LevelL2, Scopes: []string{"build"},
		AllowedChangeTypes: []string{"SOURCE"}, ApprovalLevel: "approve",
		VerificationByLevel: map[string]string{"L2": "verification.l2.source"}}
	task, err := adapter.FreezeVerification(body, id, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Defensive input: a failed RunTests returns before the production source
	// scorer. Construct its final G3 request to exercise the evaluator boundary.
	facts := adapter.AdmissionFacts{Kind: adapter.ChangeSource, Level: adapter.LevelL2,
		TouchedScopes: []string{"build"}, Targets: []adapter.ForbiddenTarget{{Kind: adapter.TargetPath, Value: "src.go"}}}
	req := adapter.AdmissionRequest{Contract: task, Facts: facts, Binding: adapter.BindPayload(task, facts, facts.Targets), Stage: adapter.StageExecution}
	change, err := adapter.NewCandidateChange(task, facts, "p", id, &adapter.Manifest{})
	if err != nil {
		t.Fatal(err)
	}
	result := resultWithValues(3, map[string][]float64{"size": {1, 1, 1}})
	baseline := map[string]float64{"size": 2}
	stats := map[string]benchmark.MetricStats{"size": *statsOf(2, 2, 2)}
	for _, tc := range []struct {
		name    string
		tests   *adapter.Result
		allowed bool
	}{
		{"missing_tests", nil, false},
		{"failed_tests", &adapter.Result{Status: adapter.StatusFailed}, false},
		{"passed_tests", adapter.NewSuccessResult(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := EvaluateTaskCandidate(task, req, change, "p", tc.tests, result, baseline, stats, goal)
			if tc.allowed {
				if err != nil || ev.Classification != ClassValid {
					t.Fatalf("source evaluation: %+v %v", ev, err)
				}
			} else if err == nil || ev != nil {
				t.Fatalf("scored without passing tests: %+v %v", ev, err)
			}
		})
	}
	t.Run("missing_source_reference", func(t *testing.T) {
		if _, err := EvaluateTaskCandidate(task, req, nil, "p", adapter.NewSuccessResult(), result, baseline, stats, goal); err == nil {
			t.Fatal("source scored without its frozen layer reference")
		}
	})

}

func TestVerificationGoalRejectsForeignEvaluator(t *testing.T) {
	goal := &Goal{Minimize: []string{"size"}, MaxExperiments: 1}
	other := &Goal{Minimize: []string{"size"}, MaxExperiments: 1, PracticalEffects: map[string]float64{"size": .01}}
	id, err := other.EvaluatorConfigID()
	if err != nil {
		t.Fatal(err)
	}
	body := adapter.EvolutionContract{Declared: true, MaxLevel: adapter.LevelL1,
		Scopes: []string{"runtime"}, AllowedChangeTypes: []string{"PARAMETER"}, ApprovalLevel: "approve",
		VerificationByLevel: map[string]string{"L1": "verification.l1.default"}}
	task, err := adapter.FreezeVerification(body, id, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := goal.VerificationGoal(task, adapter.LevelL1); err == nil {
		t.Fatal("accepted a task frozen for another evaluator")
	}
}
