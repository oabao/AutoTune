package meta

import "testing"

func TestEvaluateStrategy(t *testing.T) {
	outcomes := []TaskOutcome{
		{TaskID: "t1", Improved: true, Improvement: 0.3},
		{TaskID: "t2", Improved: true, Improvement: 0.1},
		{TaskID: "t3", Improved: false},
		{TaskID: "t4", Improved: true, Improvement: 0.2},
	}
	m := EvaluateStrategy(outcomes)
	if m.SuccessRate != 0.75 {
		t.Errorf("成功率应为 0.75，实际 %v", m.SuccessRate)
	}
	if m.AvgImprovement < 0.19 || m.AvgImprovement > 0.21 {
		t.Errorf("平均改善应为 0.2，实际 %v", m.AvgImprovement)
	}
}

func TestShadowEvaluate(t *testing.T) {
	curr := StrategyMetrics{SuccessRate: 0.6, AvgImprovement: 0.2}
	// 候选更优 → 通过。
	if r := ShadowEvaluate(curr, StrategyMetrics{SuccessRate: 0.7, AvgImprovement: 0.25}); !r.Passed {
		t.Errorf("候选更优应通过，实际 %+v", r)
	}
	// 候选成功率下降 → 不通过。
	if r := ShadowEvaluate(curr, StrategyMetrics{SuccessRate: 0.5, AvgImprovement: 0.3}); r.Passed {
		t.Errorf("成功率下降应不通过")
	}
	// 候选平均改善下降 → 不通过。
	if r := ShadowEvaluate(curr, StrategyMetrics{SuccessRate: 0.7, AvgImprovement: 0.15}); r.Passed {
		t.Errorf("平均改善下降应不通过")
	}
}

func TestMetaOptimizerClosedLoop(t *testing.T) {
	r := NewRegistry()
	history := []TaskOutcome{
		{TaskID: "t1", Improved: true, Improvement: 0.3},
		{TaskID: "t2", Improved: true, Improvement: 0.2},
		{TaskID: "t3", Improved: false},
	}
	m := NewMetaOptimizer(r, history)

	// 1. 生成候选策略。
	v1 := m.ProposeStrategy("search", StrategySearchAlgorithm, map[string]interface{}{"algo": "random"})
	// 2. 影子评估 v1（无 ACTIVE 基线，成功率 > 0 通过）。
	res, err := m.ValidateCandidate(v1, []TaskOutcome{
		{TaskID: "t1", Improved: true, Improvement: 0.3},
		{TaskID: "t2", Improved: true, Improvement: 0.2},
		{TaskID: "t3", Improved: false},
	})
	if err != nil || !res.Passed {
		t.Fatalf("v1 影子评估应通过，实际 %+v err=%v", res, err)
	}
	// 3. 晋级 v1 为 ACTIVE。
	if err := m.Promote("search", v1.Version); err != nil {
		t.Fatalf("晋级失败: %v", err)
	}

	// 4. 生成 v2，影子评估对比 v1。
	v2 := m.ProposeStrategy("search", StrategySearchAlgorithm, map[string]interface{}{"algo": "grid"})
	// v2 表现更差 → 不通过。
	res2, _ := m.ValidateCandidate(v2, []TaskOutcome{
		{TaskID: "t1", Improved: false},
	})
	if res2.Passed {
		t.Errorf("v2 表现更差应不通过影子评估")
	}
	// v2 表现更好 → 通过并晋级。
	v3 := m.ProposeStrategy("search", StrategySearchAlgorithm, map[string]interface{}{"algo": "tpe"})
	res3, _ := m.ValidateCandidate(v3, []TaskOutcome{
		{TaskID: "t1", Improved: true, Improvement: 0.5},
		{TaskID: "t2", Improved: true, Improvement: 0.4},
	})
	if !res3.Passed {
		t.Fatalf("v3 表现更好应通过，实际 %+v", res3)
	}
	_ = m.Promote("search", v3.Version)
	if active := r.GetActive("search"); active == nil || active.Version != v3.Version {
		t.Errorf("晋级后 ACTIVE 应为 v3，实际 %+v", active)
	}

	// 5. 回滚到 v1。
	if err := m.Rollback("search"); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if active := r.GetActive("search"); active == nil || active.Version != v1.Version {
		t.Errorf("回滚后 ACTIVE 应为 v1，实际 %+v", active)
	}
}
