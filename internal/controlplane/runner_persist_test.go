package controlplane

import (
	"testing"

	"rsi-platform/internal/artifact"
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/optimizer"
)

// TestRunnerPersistKnowledgeAndArtifacts 验证任务完成后知识沉淀与产物落盘的接线。
func TestRunnerPersistKnowledgeAndArtifacts(t *testing.T) {
	reg := NewRegistry(t.TempDir(), t.TempDir())
	r := NewRunner(reg, nil, nil, nil)
	ks := NewKnowledgeService()
	r.SetKnowledgeService(ks)
	am := artifact.NewManager(t.TempDir())
	r.SetArtifactManager(am)

	report := &optimizer.Report{
		Candidates: []*optimizer.EvaluatedCandidate{
			{
				Candidate:  &optimizer.Candidate{ID: "cand-1", Config: map[string]interface{}{"workers": 16}},
				Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassParetoOptimal, Metrics: map[string]float64{"cpu_seconds": 1.0}},
			},
			{
				Candidate:  &optimizer.Candidate{ID: "cand-2", Config: map[string]interface{}{"workers": 64}},
				Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassInvalid, Metrics: map[string]float64{}},
			},
		},
	}

	r.persistKnowledgeAndArtifacts("task-1", "go-demo", report)

	if got := len(ks.ListByType(knowledge.TypeValidatedPattern)); got != 1 {
		t.Errorf("应沉淀 1 条 VALIDATED_PATTERN，实际 %d", got)
	}
	if got := len(am.List()); got != 2 {
		t.Errorf("应落盘 2 个 metrics 产物，实际 %d", got)
	}
}
