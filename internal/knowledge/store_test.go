package knowledge

import (
	"errors"
	"testing"
)

func validKnowledge(id string) *Knowledge {
	return &Knowledge{
		ID:         id,
		Type:       TypeValidatedPattern,
		Title:      "有效参数组合",
		Confidence: Confidence{Level: K4Validated, Score: 0.8},
		Evidence:   Evidence{SourceExperimentIDs: []string{"exp-1"}},
		Scope:      Scope{Language: []string{"go"}},
	}
}

func TestStoreCreateAndGet(t *testing.T) {
	s := NewStore()
	if err := s.Create(validKnowledge("k-1")); err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	got, err := s.Get("k-1")
	if err != nil || got.ID != "k-1" {
		t.Errorf("查询失败: %v", err)
	}
	if got.Status != StatusActive {
		t.Errorf("默认状态应为 ACTIVE")
	}
}

func TestStoreCreateInvalidRejected(t *testing.T) {
	s := NewStore()
	k := &Knowledge{ID: "k", Type: TypeValidatedPattern, Title: "无证据", Confidence: Confidence{Level: K4Validated}}
	if err := s.Create(k); err == nil {
		t.Errorf("无证据的已验证知识应被拒绝")
	}
}

func TestStoreDuplicateRejected(t *testing.T) {
	s := NewStore()
	_ = s.Create(validKnowledge("k-1"))
	if err := s.Create(validKnowledge("k-1")); !errors.Is(err, ErrKnowledgeExists) {
		t.Errorf("重复 ID 应返回 ErrKnowledgeExists，实际: %v", err)
	}
}

func TestStoreQueryByLanguage(t *testing.T) {
	s := NewStore()
	_ = s.Create(validKnowledge("k-go"))
	java := validKnowledge("k-java")
	java.Scope = Scope{Language: []string{"java"}}
	_ = s.Create(java)

	list := s.Query(Filter{Language: "go"})
	if len(list) != 1 || list[0].ID != "k-go" {
		t.Errorf("按语言检索应只返回 go，实际 %d 个", len(list))
	}
}

func TestStoreQueryByType(t *testing.T) {
	s := NewStore()
	_ = s.Create(validKnowledge("k-1"))
	h := &Knowledge{
		ID: "k-h", Type: TypeHypothesis, Title: "假设",
		Confidence: Confidence{Level: K2Hypothesis},
		Scope:      Scope{Language: []string{"go"}},
	}
	_ = s.Create(h)

	list := s.Query(Filter{Type: TypeHypothesis})
	if len(list) != 1 || list[0].ID != "k-h" {
		t.Errorf("按类型检索应只返回假设，实际 %d 个", len(list))
	}
}

func TestStoreDeprecateKeepsHistory(t *testing.T) {
	s := NewStore()
	_ = s.Create(validKnowledge("k-1"))
	if err := s.Deprecate("k-1"); err != nil {
		t.Fatalf("失效标记失败: %v", err)
	}
	got, err := s.Get("k-1")
	if err != nil {
		t.Fatalf("失效知识不应被删除: %v", err)
	}
	if got.Status != StatusDeprecated {
		t.Errorf("状态应为 DEPRECATED，实际 %s", got.Status)
	}
	// 失效后默认 List 仍包含（保留历史）。
	if len(s.Query(Filter{})) != 1 {
		t.Errorf("失效知识应保留历史记录")
	}
}
