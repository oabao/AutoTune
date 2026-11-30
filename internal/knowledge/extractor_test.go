package knowledge

import "testing"

func TestExtractValidKnowledge(t *testing.T) {
	out := ExperimentOutcome{
		ExperimentID:   "exp-1",
		Classification: "PARETO_OPTIMAL",
		Config:         map[string]interface{}{"workers": 1},
		Language:       "go",
	}
	list := ExtractKnowledge(out)
	if len(list) != 1 {
		t.Fatalf("应提取 1 条知识，实际 %d", len(list))
	}
	k := list[0]
	if k.Type != TypeValidatedPattern || k.Confidence.Level != K4Validated {
		t.Errorf("有效候选应提取为已验证模式 K4，实际 %s/%s", k.Type, k.Confidence.Level)
	}
	if len(k.Evidence.SourceExperimentIDs) != 1 {
		t.Errorf("知识必须有证据来源")
	}
}

func TestExtractFailureKnowledge(t *testing.T) {
	out := ExperimentOutcome{
		ExperimentID:   "exp-2",
		Classification: "INVALID",
		Config:         map[string]interface{}{"workers": 64},
		Language:       "go",
	}
	list := ExtractKnowledge(out)
	if len(list) != 1 {
		t.Fatalf("应提取 1 条负向知识，实际 %d", len(list))
	}
	k := list[0]
	if k.Type != TypeStructuredFact || k.Confidence.Level != K1Observed {
		t.Errorf("失败候选应提取为结构化事实 K1，实际 %s/%s", k.Type, k.Confidence.Level)
	}
}

func TestExtractIgnored(t *testing.T) {
	if list := ExtractKnowledge(ExperimentOutcome{Classification: "DOMINATED"}); len(list) != 0 {
		t.Errorf("DOMINATED 候选不应单独提取知识")
	}
}

// P0-1 回归：同一实验的不同候选必须产生不同知识 ID，不能互相覆盖。
func TestExtractKnowledgeUniqueIDs(t *testing.T) {
	a := ExtractKnowledge(ExperimentOutcome{ExperimentID: "exp-1", CandidateID: "cand-a", Classification: "VALID"})
	b := ExtractKnowledge(ExperimentOutcome{ExperimentID: "exp-1", CandidateID: "cand-b", Classification: "VALID"})
	if a[0].ID == b[0].ID {
		t.Errorf("同实验不同候选的知识 ID 应不同，实际都为 %s", a[0].ID)
	}
}
