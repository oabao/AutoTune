package replay

import "testing"

func res(task string, improvement float64) *ReplayResult {
	return &ReplayResult{
		TaskID:          task,
		StrategyID:      "search_algorithm",
		StrategyVersion: 1,
		Improved:        improvement > 0,
		Improvement:     improvement,
		Regression:      improvement <= 0,
		ExperimentsUsed: 1,
	}
}

func resErr(task string) *ReplayResult {
	return &ReplayResult{TaskID: task, StrategyID: "search_algorithm", Error: "基础设施失败"}
}

func TestShadowEvaluatorCandidateDominates(t *testing.T) {
	e := NewShadowEvaluator()
	current := []*ReplayResult{
		res("t1", 0.10), res("t2", 0.10), res("t3", 0.10),
	}
	candidate := []*ReplayResult{
		res("t1", 0.20), res("t2", 0.20), res("t3", 0.20),
	}
	got := e.Compare(current, candidate)
	if !got.Passed {
		t.Fatalf("候选全面占优应通过，实际 %+v", got)
	}
	if got.RegressionRate != 0 {
		t.Errorf("退化率应为 0，实际 %v", got.RegressionRate)
	}
}

func TestShadowEvaluatorCandidateRegresses(t *testing.T) {
	e := NewShadowEvaluator()
	current := []*ReplayResult{
		res("t1", 0.20), res("t2", 0.20), res("t3", 0.20),
	}
	candidate := []*ReplayResult{
		res("t1", 0.05), res("t2", 0.05), res("t3", 0.05),
	}
	got := e.Compare(current, candidate)
	if got.Passed {
		t.Fatalf("候选全面退化应拒绝，实际 %+v", got)
	}
}

func TestShadowEvaluatorBetterAvgButHighRegression(t *testing.T) {
	e := NewShadowEvaluator()
	current := []*ReplayResult{
		res("t1", 0.10), res("t2", 0.10), res("t3", 0.10), res("t4", 0.10), res("t5", 0.10),
	}
	candidate := []*ReplayResult{
		res("t1", 0.50), res("t2", 0.50), res("t3", 0.0), res("t4", 0.0), res("t5", 0.0),
	}
	got := e.Compare(current, candidate)
	if got.Passed {
		t.Fatalf("平均改善好但退化率高应拒绝，实际 %+v", got)
	}
	if got.RegressionRate <= e.RegressionTolerance {
		t.Errorf("退化率应高于阈值，实际 %v", got.RegressionRate)
	}
}

func TestShadowEvaluatorEvaluateWithoutBaseline(t *testing.T) {
	e := NewShadowEvaluator()

	// 全部改善：应通过。
	passed := e.EvaluateWithoutBaseline([]*ReplayResult{
		res("t1", 0.2), res("t2", 0.3),
	})
	if !passed.Passed {
		t.Fatalf("无基线且候选全部改善应通过，实际 %+v", passed)
	}

	// 全部无改善：应拒绝。
	rejected := e.EvaluateWithoutBaseline([]*ReplayResult{
		res("t1", 0.0), res("t2", 0.0),
	})
	if rejected.Passed {
		t.Fatalf("无基线且候选全部无改善应拒绝，实际 %+v", rejected)
	}
}

func TestShadowEvaluatorSkipsInfraFailures(t *testing.T) {
	e := NewShadowEvaluator()

	// 2 个基础设施失败 + 1 个有效 → 剩余 < MinReplayTasks，不通过。
	got := e.EvaluateWithoutBaseline([]*ReplayResult{
		resErr("t1"), resErr("t2"), res("t3", 0.5),
	})
	if got.Passed {
		t.Fatalf("剔除失败后剩余任务不足应拒绝，实际 %+v", got)
	}
	if got.SkippedTasks != 2 {
		t.Errorf("SkippedTasks 应为 2，实际 %d", got.SkippedTasks)
	}

	// 2 个有效 + 1 个失败：失败不计入指标分母。
	cmp := e.Compare(
		[]*ReplayResult{res("t1", 0.1), res("t2", 0.1), resErr("t3")},
		[]*ReplayResult{res("t1", 0.2), res("t2", 0.2), resErr("t3")},
	)
	if !cmp.Passed {
		t.Fatalf("失败剔除后候选占优应通过，实际 %+v", cmp)
	}
	if cmp.Current.Tasks != 2 || cmp.Candidate.Tasks != 2 {
		t.Errorf("指标任务数应剔除失败任务，实际 cur=%d cand=%d", cmp.Current.Tasks, cmp.Candidate.Tasks)
	}
}

func TestShadowEvaluatorMetrics(t *testing.T) {
	e := NewShadowEvaluator()
	m := e.Metrics([]*ReplayResult{
		{TaskID: "t1", Improved: true, Improvement: 0.3, ExperimentsUsed: 1},
		{TaskID: "t2", Improved: true, Improvement: 0.1, ExperimentsUsed: 3},
		{TaskID: "t3", Improved: false, Improvement: 0, ExperimentsUsed: 5},
		resErr("t4"),
	})
	if m.Tasks != 3 {
		t.Errorf("Tasks 应为 3（剔除失败），实际 %d", m.Tasks)
	}
	if m.SuccessRate != 2.0/3.0 {
		t.Errorf("SuccessRate 应为 2/3，实际 %v", m.SuccessRate)
	}
	if m.MedianImprovement != 0.2 {
		t.Errorf("MedianImprovement 应为 0.2，实际 %v", m.MedianImprovement)
	}
	if m.ExperimentsUsed != 3.0 {
		t.Errorf("ExperimentsUsed 应为 3（(1+3+5)/3），实际 %v", m.ExperimentsUsed)
	}
}
