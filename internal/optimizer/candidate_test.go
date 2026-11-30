package optimizer

import "testing"

func TestParetoFront(t *testing.T) {
	// D07 §5.5 例子：minimize [cpu, mem]。
	mk := func(cpu, mem float64) *EvaluatedCandidate {
		return &EvaluatedCandidate{
			Evaluation: &Evaluation{Metrics: map[string]float64{"cpu": cpu, "mem": mem}},
		}
	}
	evals := []*EvaluatedCandidate{
		mk(100, 10), // A
		mk(80, 12),  // B
		mk(120, 8),  // C
		mk(110, 15), // D（被 A 支配）
	}
	front := ParetoFront(evals, []string{"cpu", "mem"})
	if len(front) != 3 {
		t.Fatalf("Pareto Front 应为 3 个，实际 %d", len(front))
	}
	// D 不应在 front 中。
	for _, f := range front {
		if f.Evaluation.Metrics["cpu"] == 110 && f.Evaluation.Metrics["mem"] == 15 {
			t.Errorf("被支配候选 D 不应在 Pareto Front 中")
		}
	}
}

func TestParetoFrontSingleObjective(t *testing.T) {
	mk := func(v float64) *EvaluatedCandidate {
		return &EvaluatedCandidate{Evaluation: &Evaluation{Metrics: map[string]float64{"cpu": v}}}
	}
	evals := []*EvaluatedCandidate{mk(10), mk(5), mk(20), mk(7)}
	front := ParetoFront(evals, []string{"cpu"})
	if len(front) != 1 || front[0].Evaluation.Metrics["cpu"] != 5 {
		t.Errorf("单目标 Pareto 最优应为最小值 5，实际 %d 个", len(front))
	}
}

func TestCandidateManagerAdd(t *testing.T) {
	m := NewCandidateManager()
	c := m.Add(map[string]interface{}{"workers": 8}, "")
	if c.ID == "" {
		t.Errorf("候选 ID 不应为空")
	}
	if c.ParentID != "" {
		t.Errorf("无父候选时 ParentID 应为空")
	}
	child := m.Add(map[string]interface{}{"workers": 16}, c.ID)
	if child.ParentID != c.ID {
		t.Errorf("父子关系错误")
	}
}

func TestDedup(t *testing.T) {
	configs := []map[string]interface{}{
		{"workers": 8, "mode": "fast"},
		{"workers": 8, "mode": "fast"}, // 重复
		{"workers": 16, "mode": "fast"},
	}
	deduped := Dedup(configs)
	if len(deduped) != 2 {
		t.Errorf("去重后应为 2 个，实际 %d", len(deduped))
	}
}
