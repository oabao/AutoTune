package optimizer

import (
	"testing"

	"rsi-platform/internal/benchmark"
)

func makeResult(correct bool, metrics map[string]float64) *benchmark.BenchmarkResult {
	m := make(map[string]*benchmark.MetricStats)
	for k, v := range metrics {
		m[k] = &benchmark.MetricStats{Mean: v}
	}
	return &benchmark.BenchmarkResult{
		Correctness: benchmark.CorrectnessResult{Passed: correct},
		Metrics:     m,
		Rounds:      3,
	}
}

func TestEvaluateCorrectnessFailed(t *testing.T) {
	goal := &Goal{Minimize: []string{"cpu_seconds"}}
	res := makeResult(false, map[string]float64{"cpu_seconds": 10})
	e := Evaluate(res, nil, goal)
	if e.Classification != ClassInvalid {
		t.Errorf("正确性失败应判 INVALID，实际 %s", e.Classification)
	}
}

func TestEvaluateConstraintViolation(t *testing.T) {
	goal := &Goal{
		Minimize:    []string{"cpu_seconds"},
		Constraints: []Constraint{{Metric: "throughput", Operator: ">=", Value: 10000}},
	}
	res := makeResult(true, map[string]float64{"cpu_seconds": 10, "throughput": 5000})
	e := Evaluate(res, nil, goal)
	if e.Classification != ClassInfeasible {
		t.Errorf("约束不满足应判 INFEASIBLE，实际 %s", e.Classification)
	}
}

func TestEvaluateRegression(t *testing.T) {
	goal := &Goal{Minimize: []string{"cpu_seconds"}}
	baseline := map[string]float64{"cpu_seconds": 100}
	res := makeResult(true, map[string]float64{"cpu_seconds": 200})
	e := Evaluate(res, baseline, goal)
	if e.Classification != ClassRegression {
		t.Errorf("性能退化应判 REGRESSION，实际 %s", e.Classification)
	}
}

func TestEvaluateValid(t *testing.T) {
	goal := &Goal{
		Minimize:    []string{"cpu_seconds", "memory_bytes"},
		Constraints: []Constraint{{Metric: "throughput", Operator: ">=", Value: 10000}},
	}
	baseline := map[string]float64{"cpu_seconds": 100, "memory_bytes": 200}
	res := makeResult(true, map[string]float64{
		"cpu_seconds": 80, "memory_bytes": 150, "throughput": 12000,
	})
	e := Evaluate(res, baseline, goal)
	if e.Classification != ClassValid {
		t.Errorf("满足约束且改善应判 VALID，实际 %s", e.Classification)
	}
}

func TestEvaluateInsufficientRounds(t *testing.T) {
	goal := &Goal{Minimize: []string{"cpu_seconds"}}
	res := makeResult(true, map[string]float64{"cpu_seconds": 80})
	res.Rounds = 1 // 轮次不足
	e := Evaluate(res, nil, goal)
	if e.Classification != ClassPromising {
		t.Errorf("轮次不足应判 PROMISING，实际 %s", e.Classification)
	}
}
