package meta

import (
	"testing"
)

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
	// 改善值 [0.1, 0.2, 0.3] 的中位数为 0.2。
	if m.MedianImprovement < 0.19 || m.MedianImprovement > 0.21 {
		t.Errorf("中位改善应为 0.2，实际 %v", m.MedianImprovement)
	}
	if m.Tasks != 4 {
		t.Errorf("任务数应为 4，实际 %d", m.Tasks)
	}
	if m.ExperimentsUsed != 0 {
		t.Errorf("TaskOutcome 不含实验序号，ExperimentsUsed 应为 0，实际 %v", m.ExperimentsUsed)
	}
}

func TestEvaluateStrategyEmpty(t *testing.T) {
	m := EvaluateStrategy(nil)
	if m.Tasks != 0 || m.SuccessRate != 0 || m.AvgImprovement != 0 || m.MedianImprovement != 0 {
		t.Errorf("空任务集应为全零指标，实际 %+v", m)
	}
}

func TestMedian(t *testing.T) {
	if got := median([]float64{1, 2, 3}); got != 2 {
		t.Errorf("奇数中位数应为 2，实际 %v", got)
	}
	if got := median([]float64{1, 2, 3, 4}); got != 2.5 {
		t.Errorf("偶数中位数应为 2.5，实际 %v", got)
	}
	if got := median(nil); got != 0 {
		t.Errorf("空中位数应为 0，实际 %v", got)
	}
}

func TestMetaOptimizerPromoteAndRollback(t *testing.T) {
	r := NewRegistry()
	m := NewMetaOptimizer(r)

	v1 := m.ProposeStrategy("search", StrategySearchAlgorithm, map[string]interface{}{"algo": "random"})
	if v1.Version != 1 {
		t.Fatalf("首个候选版本应为 1，实际 %d", v1.Version)
	}
	if err := m.Promote("search", v1.Version); err != nil {
		t.Fatalf("晋级 v1 失败: %v", err)
	}

	v2 := m.ProposeStrategy("search", StrategySearchAlgorithm, map[string]interface{}{"algo": "grid"})
	if err := m.Promote("search", v2.Version); err != nil {
		t.Fatalf("晋级 v2 失败: %v", err)
	}
	if active := r.GetActive("search"); active == nil || active.Version != v2.Version {
		t.Fatalf("晋级后 ACTIVE 应为 v2，实际 %+v", active)
	}

	if err := m.Rollback("search"); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if active := r.GetActive("search"); active == nil || active.Version != v1.Version {
		t.Errorf("回滚后 ACTIVE 应为 v1，实际 %+v", active)
	}
}
