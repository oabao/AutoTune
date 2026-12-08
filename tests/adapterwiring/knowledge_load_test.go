package adapterwiring

import (
	"testing"

	"rsi-platform/internal/adapter/pulsar"
	"rsi-platform/internal/adapter/starrocks"
	"rsi-platform/internal/knowledge"
)

// TestLoadIntoStore 验证「两家产品的领域知识都能装进同一个知识库，且按领域可检索」。
//
// 迁自 internal/knowledge/domain/domain_test.go 的 TestLoadIntoStore。
//
// # 为什么这个测试必须待在 tests/ 而不是 internal/knowledge/
//
// 它**同时**依赖两个 Adapter 包（starrocks + pulsar）。若留在 internal/knowledge/
// （Core 包），会形成 **Core → Adapter 的测试依赖边** —— 而 P1f 的目标恰恰是
// 把 Core 范围内的这类边清零（见 docs/governance/core-hygiene-baseline.json 的
// dependency_edges）。tests/ 是明确允许 import 真实 Adapter 的验收用例层
// （internal/governance/corehygiene/naming.go:75）。
func TestLoadIntoStore(t *testing.T) {
	store := knowledge.NewStore()
	for _, k := range append(starrocks.StarRocksKnowledge(), pulsar.PulsarKnowledge()...) {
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
