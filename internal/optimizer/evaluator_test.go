package optimizer

import (
	"strings"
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

// TestEvaluateCarriesReason 守住「分类必须带原因」这条可观测性约定。
//
// 真实事故：候选因为平台把非法 flag 注进 NODE_OPTIONS 而启动失败，事件流里只有
// 「INVALID（无指标）」，被误读成「模型生成的候选质量差」，白烧了两轮实验预算。
// 原因字段就是把这类误读的成本压到零的唯一手段，因此每个分支都必须填。
func TestEvaluateCarriesReason(t *testing.T) {
	t.Run("正确性失败透传适配器原因", func(t *testing.T) {
		res := makeResult(false, nil)
		res.Correctness.Reason = "运行目标程序失败: exit status 9\nnode: --gc-interval= is not allowed in NODE_OPTIONS"
		e := Evaluate(res, nil, &Goal{Minimize: []string{"cpu_seconds"}})
		if e.Reason != res.Correctness.Reason {
			t.Fatalf("原因应原样透传，实际 %q", e.Reason)
		}
	})

	t.Run("正确性失败但适配器没给原因时也不能留空", func(t *testing.T) {
		e := Evaluate(makeResult(false, nil), nil, &Goal{Minimize: []string{"cpu_seconds"}})
		if strings.TrimSpace(e.Reason) == "" {
			t.Fatalf("适配器未给原因时也要说明「没有原因可查」，而不是留空")
		}
	})

	t.Run("约束不满足", func(t *testing.T) {
		goal := &Goal{
			Minimize:    []string{"cpu_seconds"},
			Constraints: []Constraint{{Metric: "throughput", Operator: ">=", Value: 10000}},
		}
		e := Evaluate(makeResult(true, map[string]float64{"cpu_seconds": 1, "throughput": 5000}), nil, goal)
		if !strings.Contains(e.Reason, "throughput") {
			t.Fatalf("约束原因应点名指标，实际 %q", e.Reason)
		}
	})

	t.Run("指标缺失", func(t *testing.T) {
		goal := &Goal{
			Minimize:    []string{"cpu_seconds"},
			Constraints: []Constraint{{Metric: "memory_bytes", Operator: "<=", Value: 100}},
		}
		e := Evaluate(makeResult(true, map[string]float64{"cpu_seconds": 1}), nil, goal)
		if !strings.Contains(e.Reason, "缺少约束所需指标 memory_bytes") {
			t.Fatalf("指标缺失原因应可读，实际 %q", e.Reason)
		}
	})

	t.Run("性能退化", func(t *testing.T) {
		e := Evaluate(makeResult(true, map[string]float64{"cpu_seconds": 200}),
			map[string]float64{"cpu_seconds": 100}, &Goal{Minimize: []string{"cpu_seconds"}})
		if !strings.Contains(e.Reason, "cpu_seconds") || !strings.Contains(e.Reason, "退化") {
			t.Fatalf("退化原因应含指标名与方向，实际 %q", e.Reason)
		}
	})

	t.Run("轮次不足", func(t *testing.T) {
		res := makeResult(true, map[string]float64{"cpu_seconds": 1})
		res.Rounds = 1
		e := Evaluate(res, nil, &Goal{Minimize: []string{"cpu_seconds"}})
		if !strings.Contains(e.Reason, "轮次不足") {
			t.Fatalf("轮次原因应可读，实际 %q", e.Reason)
		}
	})

	t.Run("VALID 不应有原因", func(t *testing.T) {
		e := Evaluate(makeResult(true, map[string]float64{"cpu_seconds": 1}), nil, &Goal{Minimize: []string{"cpu_seconds"}})
		if e.Classification != ClassValid {
			t.Fatalf("前置条件：应判 VALID，实际 %s", e.Classification)
		}
		if e.Reason != "" {
			t.Fatalf("VALID 不该带失败原因，实际 %q", e.Reason)
		}
	})
}
