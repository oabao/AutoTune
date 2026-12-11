package optimizer

import (
	"encoding/json"
	"strings"
	"testing"

	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
)

func TestGoalObjectCheckedBeforeDiscovery(t *testing.T) {
	owner := model.ProgramObject("a")
	spec := benchmark.RunSpec{ProgramID: "b"}
	engine := NewEngine(nil, nil, nil, benchmark.Workload{}, spec)
	if _, err := engine.Run(&Goal{Object: &owner, Minimize: []string{"duration"}, MaxExperiments: 1}, nil); err == nil || !strings.Contains(err.Error(), "goal") {
		t.Fatalf("foreign goal: %v", err)
	}
}

func TestServeObjectsCheckedBeforeStart(t *testing.T) {
	spec := benchmark.ServeRunSpec{RunSpec: benchmark.RunSpec{Objects: model.ObjectRefs{model.ProgramObject("a"), model.ProgramObject("b")}}}
	out := (&ServeEvaluator{}).Evaluate(nil, spec)
	if out.Err == nil || !strings.Contains(out.Err.Error(), "2 objects") {
		t.Fatalf("serve evaluator: %+v", out)
	}
}

func TestOptimizerGoalObjectJSON(t *testing.T) {
	ref := model.ProgramObject("a")
	goal := Goal{Object: &ref, Minimize: []string{"latency"}, MaxExperiments: 1}
	b, err := json.Marshal(goal)
	if err != nil {
		t.Fatal(err)
	}
	var got Goal
	if err := json.Unmarshal(b, &got); err != nil || got.Object == nil || *got.Object != ref {
		t.Fatalf("goal %s: %+v %v", b, got, err)
	}
}
