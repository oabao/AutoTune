package starrocks

import (
	"testing"

	"rsi-platform/internal/knowledge"
)

// TestStarRocksKnowledge 校验 StarRocks 领域知识的自洽性。
//
// 迁自 internal/knowledge/domain/domain_test.go（随知识本体一起迁）。
func TestStarRocksKnowledge(t *testing.T) {
	ks := StarRocksKnowledge()
	if len(ks) == 0 {
		t.Fatalf("StarRocks 领域知识不应为空")
	}
	// 每条知识必须通过校验（五层与可信度一致、证据要求）。
	for _, k := range ks {
		if err := k.Validate(); err != nil {
			t.Errorf("知识 %s 校验失败: %v", k.ID, err)
		}
	}
	// 应含性能瓶颈与优化假设知识。
	hasBottleneck := false
	hasHypothesis := false
	for _, k := range ks {
		if k.Type == knowledge.TypeStructuredFact {
			hasBottleneck = true
		}
		if k.Type == knowledge.TypeHypothesis {
			hasHypothesis = true
		}
	}
	if !hasBottleneck || !hasHypothesis {
		t.Errorf("应含性能瓶颈（结构化事实）与优化假设知识")
	}
}
