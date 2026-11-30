package e2e

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// TestP4EndToEndOptimization 验证 P4 MVP 闭环（plan.md §9.4）：
// 创建目标 → 采集基线 → 发现参数 → 生成候选 → 运行实验 → 验证正确性 → 评价性能 → 输出报告。
func TestP4EndToEndOptimization(t *testing.T) {
	bin := buildDemo(t)
	ga := goadapter.New()
	actx := &adapter.Context{
		ProgramID: "go-demo",
		// 基线配置：workers 取较大值，使搜索空间能覆盖更低 workers 找到改善。
		Configuration: map[string]interface{}{"command": bin, "size": 1000000, "workers": 32},
	}
	be := benchmark.NewEngineWithRounds(3)
	searcher := &optimizer.GridSearch{} // 保证覆盖 workers 范围端点
	goal := &optimizer.Goal{
		ID:             "goal-1",
		Minimize:       []string{"cpu_seconds", "memory_bytes"},
		Constraints:    []optimizer.Constraint{{Metric: "throughput", Operator: ">=", Value: 0}},
		MaxExperiments: 20,
	}
	spec := benchmark.RunSpec{
		ExperimentID: "exp-1", TaskID: "task-1", ProgramID: "go-demo", AdapterID: "go-adapter",
	}
	engine := optimizer.NewEngine(ga, be, searcher, benchmark.Workload{ID: "wl-1"}, spec)

	report, err := engine.Run(goal, actx)
	if err != nil {
		t.Fatalf("优化闭环失败: %v", err)
	}

	if len(report.Baseline) == 0 {
		t.Errorf("基线应非空")
	}
	if len(report.Candidates) == 0 {
		t.Errorf("应生成并评价候选")
	}
	if len(report.ParetoFront) == 0 {
		t.Errorf("应有 Pareto Front")
	}
	for _, m := range goal.Minimize {
		if _, ok := report.Improvement[m]; !ok {
			t.Errorf("改善率应含 %s", m)
		}
	}
	t.Logf("baseline=%v improvement=%v candidates=%d front=%d classes=%v",
		report.Baseline, report.Improvement, len(report.Candidates), len(report.ParetoFront), report.ClassificationCount)
}
