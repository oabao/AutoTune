package optimizer

import (
	"strings"
	"testing"

	"rsi-platform/internal/benchmark"
)

// 本文件覆盖 F-补4 的第 2/3 条事件（候选因资源指标不可得被判 INFEASIBLE / 任务级覆盖率告警）。
//
// 手法的关键点：**判据只能是「结果里有没有 cpu_seconds」**。
// ServeRunSummary.ResourceSrc 为空既可能是「cgroup 正常」也可能是「一次都没采到」，
// 两者无法区分（PR #19 QA 报告结论），因此不能让实现去猜 ResourceSrc。

// resultWith 构造一份带指定指标名的结果。
func resultWith(names ...string) *benchmark.BenchmarkResult {
	res := &benchmark.BenchmarkResult{
		Status:      benchmark.StatusCompleted,
		Metrics:     map[string]*benchmark.MetricStats{},
		Correctness: benchmark.CorrectnessResult{Passed: true},
		Rounds:      3,
	}
	for _, name := range names {
		res.Metrics[name] = &benchmark.MetricStats{Values: []float64{1}, Mean: 1}
	}
	return res
}

// goalWithConstraint 构造一个带单条约束的目标。
func goalWithConstraint(metric string) *Goal {
	return &Goal{
		Minimize:    []string{"latency_p99_ms"},
		Constraints: []Constraint{{Metric: metric, Operator: "<=", Value: 100}},
	}
}

// TestResourceCoverageObserveFlagsInfeasibleWithoutResourceMetrics 覆盖第 2 条事件。
func TestResourceCoverageObserveFlagsInfeasibleWithoutResourceMetrics(t *testing.T) {
	var cov ResourceCoverage
	goal := goalWithConstraint(benchmark.MetricCPUSeconds)

	// ① 资源指标齐全 → 不告警（即使被判 INFEASIBLE，也不是资源指标的问题）。
	msg := cov.Observe("候选 c1 ", resultWith(benchmark.MetricCPUSeconds, "latency_p99_ms"), goal, ClassInfeasible)
	if msg != "" {
		t.Fatalf("资源指标可得时不该告警，实际 %q", msg)
	}

	// ② 资源指标缺失 + INFEASIBLE → 必须告警，且文案包含约束名与「不是候选质量问题」。
	msg = cov.Observe("候选 c2 ", resultWith("latency_p99_ms"), goal, ClassInfeasible)
	if msg == "" {
		t.Fatal("资源指标缺失且被判 INFEASIBLE 时必须告警（否则用户只会看到「不满足约束」）")
	}
	if !strings.Contains(msg, "候选 c2") || !strings.Contains(msg, benchmark.MetricCPUSeconds) {
		t.Fatalf("告警必须带候选主语与约束名，实际 %q", msg)
	}
	if !strings.Contains(msg, "不是候选质量问题") || !strings.Contains(msg, "cgroup") {
		t.Fatalf("告警必须说明归因与修法方向，实际 %q", msg)
	}

	// ③ 资源指标缺失但没被判 INFEASIBLE（比如正确性失败）→ 不告警（避免刷屏）。
	if msg = cov.Observe("候选 c3 ", resultWith("latency_p99_ms"), goal, ClassInvalid); msg != "" {
		t.Fatalf("非 INFEASIBLE 时不该告警，实际 %q", msg)
	}
}

// TestResourceCoverageAlertOnlyAboveHalf 覆盖第 3 条事件（严格大于 50%）。
func TestResourceCoverageAlertOnlyAboveHalf(t *testing.T) {
	goal := goalWithConstraint(benchmark.MetricCPUSeconds)

	// 恰好一半（2/4）→ 不告警：一半属正常噪声边界。
	var half ResourceCoverage
	for i := 0; i < 2; i++ {
		half.Observe("候选 ", resultWith("latency_p99_ms"), goal, ClassInfeasible)
	}
	for i := 0; i < 2; i++ {
		half.Observe("候选 ", resultWith(benchmark.MetricCPUSeconds), goal, ClassValid)
	}
	if msg := half.Alert(); msg != "" {
		t.Fatalf("恰好 50%% 不应告警（阈值是「超过」），实际 %q", msg)
	}

	// 3/4 = 75% → 必须告警，且文案带比例与修法建议。
	var most ResourceCoverage
	for i := 0; i < 3; i++ {
		most.Observe("候选 ", resultWith("latency_p99_ms"), goal, ClassInfeasible)
	}
	most.Observe("候选 ", resultWith(benchmark.MetricCPUSeconds), goal, ClassValid)
	msg := most.Alert()
	if msg == "" {
		t.Fatal("超过 50% 候选因资源指标不可得被淘汰时必须告警（环境性缺陷信号）")
	}
	if !strings.Contains(msg, "3/4") || !strings.Contains(msg, "constraints") {
		t.Fatalf("告警应带比例与可操作建议，实际 %q", msg)
	}

	// 一个候选都没有时不得告警（避免除零与空报告噪音）。
	var empty ResourceCoverage
	if msg := empty.Alert(); msg != "" {
		t.Fatalf("无候选时不该告警，实际 %q", msg)
	}
}
