package controlplane

import (
	"testing"

	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/optimizer"
)

func TestKnowledgeServicePersistTaskKnowledge(t *testing.T) {
	svc := NewKnowledgeService()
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
			{
				Candidate:  &optimizer.Candidate{ID: "cand-3", Config: map[string]interface{}{"workers": 8}},
				Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassDominated, Metrics: map[string]float64{}},
			},
		},
	}

	svc.PersistTaskKnowledge("task-1", "Go", report)

	patterns := svc.ListByType(knowledge.TypeValidatedPattern)
	if len(patterns) != 1 {
		t.Errorf("应抽取 1 条 VALIDATED_PATTERN，实际 %d", len(patterns))
	}
	facts := svc.ListByType(knowledge.TypeStructuredFact)
	if len(facts) != 1 {
		t.Errorf("应抽取 1 条 STRUCTURED_FACT，实际 %d", len(facts))
	}
	all := svc.ListAll()
	if len(all) != 2 {
		t.Errorf("DOMINATED 候选不应抽取知识，总知识应为 2 条，实际 %d", len(all))
	}
}
