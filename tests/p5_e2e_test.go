package e2e

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/optimizer"
)

// TestP5KnowledgeExtraction 验证实验完成后自动沉淀知识（plan.md §10.3）。
func TestP5KnowledgeExtraction(t *testing.T) {
	bin := buildDemo(t)
	ga := goadapter.New()
	actx := &adapter.Context{
		ProgramID:     "go-demo",
		Configuration: map[string]interface{}{"command": bin, "size": 1000000, "workers": 32},
	}
	be := benchmark.NewEngineWithRounds(3)
	searcher := &optimizer.GridSearch{}
	goal := &optimizer.Goal{
		ID:             "goal-1",
		Minimize:       []string{"cpu_seconds", "memory_bytes"},
		Constraints:    []optimizer.Constraint{{Metric: "throughput", Operator: ">=", Value: 0}},
		MaxExperiments: 12,
	}
	spec := benchmark.RunSpec{
		ExperimentID: "exp-1", TaskID: "task-1", ProgramID: "go-demo", AdapterID: "go-adapter",
	}
	engine := optimizer.NewEngine(ga, be, searcher, benchmark.Workload{ID: "wl-1"}, spec)
	store := knowledge.NewStore()
	engine.SetKnowledgeStore(store)

	if _, err := engine.Run(goal, actx); err != nil {
		t.Fatalf("优化失败: %v", err)
	}

	// 应自动沉淀知识。
	if store.Count() == 0 {
		t.Fatalf("实验后应自动沉淀知识")
	}
	// 应有有效参数组合（已验证模式）。
	valid := store.Query(knowledge.Filter{Type: knowledge.TypeValidatedPattern})
	if len(valid) == 0 {
		t.Errorf("应有有效参数组合知识（VALIDATED_PATTERN）")
	}
	for _, k := range valid {
		if len(k.Evidence.SourceExperimentIDs) == 0 {
			t.Errorf("知识必须有证据来源")
		}
	}
	t.Logf("沉淀知识 %d 条，其中有效模式 %d 条", store.Count(), len(valid))
}
