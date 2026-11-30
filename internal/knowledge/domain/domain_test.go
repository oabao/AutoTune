package domain

import (
	"testing"

	"rsi-platform/internal/knowledge"
)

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

func TestPulsarKnowledge(t *testing.T) {
	ks := PulsarKnowledge()
	if len(ks) == 0 {
		t.Fatalf("Pulsar 领域知识不应为空")
	}
	for _, k := range ks {
		if err := k.Validate(); err != nil {
			t.Errorf("知识 %s 校验失败: %v", k.ID, err)
		}
	}
}

func TestLoadIntoStore(t *testing.T) {
	store := knowledge.NewStore()
	for _, k := range append(StarRocksKnowledge(), PulsarKnowledge()...) {
		if err := store.Create(k); err != nil {
			t.Errorf("加载知识 %s 失败: %v", k.ID, err)
		}
	}
	// 按领域检索。
	sr := store.Query(knowledge.Filter{Domain: "olap"})
	if len(sr) == 0 {
		t.Errorf("按领域 olap 检索应返回 StarRocks 知识")
	}
	mq := store.Query(knowledge.Filter{Domain: "message_queue"})
	if len(mq) == 0 {
		t.Errorf("按领域 message_queue 检索应返回 Pulsar 知识")
	}
}
