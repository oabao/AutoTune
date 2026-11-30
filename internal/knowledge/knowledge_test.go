package knowledge

import "testing"

func TestKnowledgeValidate(t *testing.T) {
	k := &Knowledge{
		ID:         "k-1",
		Type:       TypeValidatedPattern,
		Title:      "Object Reuse",
		Confidence: Confidence{Level: K4Validated, Score: 0.9},
		Evidence:   Evidence{SourceExperimentIDs: []string{"exp-1"}},
		Status:     StatusActive,
	}
	if err := k.Validate(); err != nil {
		t.Errorf("合法知识应通过校验，实际: %v", err)
	}
}

func TestKnowledgeValidatedRequiresEvidence(t *testing.T) {
	k := &Knowledge{
		ID:         "k-1",
		Type:       TypeValidatedPattern,
		Title:      "No Evidence",
		Confidence: Confidence{Level: K4Validated},
	}
	if err := k.Validate(); err == nil {
		t.Errorf("已验证知识无证据应报错")
	}
}

func TestKnowledgeHypothesisNotValidated(t *testing.T) {
	// 未验证假设不能标为已验证级别（K4）。
	k := &Knowledge{
		ID:         "k-1",
		Type:       TypeHypothesis,
		Title:      "A guess",
		Confidence: Confidence{Level: K4Validated},
	}
	if err := k.Validate(); err == nil {
		t.Errorf("假设标 K4 应报错（未验证假设不能冒充已验证知识）")
	}
}

func TestKnowledgeLevelAllowed(t *testing.T) {
	// 每个类型允许的可信度级别。
	if !levelAllowed(TypeHypothesis, K2Hypothesis) {
		t.Errorf("假设应允许 K2")
	}
	if levelAllowed(TypeHypothesis, K4Validated) {
		t.Errorf("假设不应允许 K4")
	}
	if !levelAllowed(TypeValidatedPattern, K4Validated) {
		t.Errorf("已验证模式应允许 K4")
	}
}
