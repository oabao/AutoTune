package optimizer

import (
	"testing"

	"rsi-platform/internal/benchmark"
)

func TestBoundCandidateEvaluator(t *testing.T) {
	g := &Goal{Minimize: []string{"latency"}, MaxExperiments: 1, Constraints: []Constraint{{Metric: "memory", Operator: "<=", Value: 50}}}
	id, err := g.EvaluatorConfigID()
	if err != nil {
		t.Fatal(err)
	}
	if ev, err := EvaluateBoundCandidate(id, &benchmark.BenchmarkResult{}, nil, nil, g); err != nil || ev == nil || ev.Classification != ClassInvalid {
		t.Fatalf("matching evaluator should preserve correctness verdict: %+v, %v", ev, err)
	}
	for name, alter := range map[string]func(*Goal){
		"metric":     func(g *Goal) { g.Minimize = []string{"time"} },
		"constraint": func(g *Goal) { g.Constraints = []Constraint{{Metric: "memory", Operator: "<=", Value: 51}} },
		"threshold":  func(g *Goal) { g.PracticalEffects = map[string]float64{"latency": .25} },
	} {
		t.Run(name, func(t *testing.T) {
			changed := *g
			alter(&changed)
			if ev, err := EvaluateBoundCandidate(id, &benchmark.BenchmarkResult{}, nil, nil, &changed); err == nil || ev != nil {
				t.Fatalf("scored with a different %s: %+v, %v", name, ev, err)
			}
		})
	}
}
