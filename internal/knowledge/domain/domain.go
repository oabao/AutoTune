// Package domain 沉淀 Pulsar / StarRocks 的领域知识（plan.md P6-03）。
//
// 领域知识来自 D07 §11（StarRocks 4.0.11 优化搜索案例）与 §12（Pulsar 优化搜索案例），
// 以五层知识模型（D05 §3.1）+ 可信度（K0~K5）表示，诚实区分「观察事实」与「优化假设」。
package domain

import (
	"time"

	"rsi-platform/internal/knowledge"
)

// StarRocksKnowledge 返回 StarRocks 领域知识（D07 §11）。
//
// 覆盖：Compaction CPU 瓶颈、降低并发的前提约束、优化假设、正确性检查。
func StarRocksKnowledge() []*knowledge.Knowledge {
	now := time.Now()
	return []*knowledge.Knowledge{
		{
			ID:          "sr-bottleneck-compaction-cpu",
			Type:        knowledge.TypeStructuredFact,
			Title:       "StarRocks Compaction CPU 高会干扰查询",
			Description: "存算一体 BE 上 Compaction CPU 占用高，会推高 BE CPU 峰值并对查询造成干扰",
			Scope:       knowledge.Scope{Domain: []string{"olap"}, Language: []string{"cpp", "java"}},
			Confidence:  knowledge.Confidence{Level: knowledge.K1Observed, Score: 1.0},
			Status:      knowledge.StatusActive,
			CreatedAt:   now,
		},
		{
			ID:          "sr-constraint-compaction-backlog",
			Type:        knowledge.TypeStructuredFact,
			Title:       "降低 Compaction 并发不能导致 Backlog 长期积压",
			Description: "若长期积压导致存储空间、查询性能或恢复能力恶化，则不是合格优化",
			Scope:       knowledge.Scope{Domain: []string{"olap"}, Language: []string{"cpp"}},
			Confidence:  knowledge.Confidence{Level: knowledge.K1Observed, Score: 1.0},
			Status:      knowledge.StatusActive,
			CreatedAt:   now,
		},
		{
			ID:          "sr-hypothesis-reduce-compaction-concurrency",
			Type:        knowledge.TypeHypothesis,
			Title:       "降低 Compaction 并发可降低 BE CPU 峰值",
			Description: "在 Backlog 可控前提下，调低 Compaction 并发/线程池可降低 CPU 峰值；需实测验证",
			Scope:       knowledge.Scope{Domain: []string{"olap"}, Language: []string{"cpp"}},
			Confidence:  knowledge.Confidence{Level: knowledge.K2Hypothesis, Score: 0.6},
			Status:      knowledge.StatusActive,
			CreatedAt:   now,
		},
		{
			ID:          "sr-correctness-data-consistency",
			Type:        knowledge.TypeStructuredFact,
			Title:       "StarRocks 优化必须保持数据一致性",
			Description: "正确性检查需覆盖查询结果一致性，避免优化破坏数据完整性",
			Scope:       knowledge.Scope{Domain: []string{"olap"}, Language: []string{"cpp", "java"}},
			Confidence:  knowledge.Confidence{Level: knowledge.K1Observed, Score: 1.0},
			Status:      knowledge.StatusActive,
			CreatedAt:   now,
		},
	}
}

// PulsarKnowledge 返回 Pulsar 领域知识（D07 §12）。
//
// 覆盖：Broker CPU 瓶颈、消息批处理假设、投递语义约束。
func PulsarKnowledge() []*knowledge.Knowledge {
	now := time.Now()
	return []*knowledge.Knowledge{
		{
			ID:          "pulsar-bottleneck-broker-cpu",
			Type:        knowledge.TypeStructuredFact,
			Title:       "Pulsar Broker 单位消息 CPU 消耗高",
			Description: "Broker 处理消息的 CPU 开销是主要优化对象，涉及线程池、批处理、网络处理、ByteBuf 分配",
			Scope:       knowledge.Scope{Domain: []string{"message_queue"}, Language: []string{"java"}},
			Confidence:  knowledge.Confidence{Level: knowledge.K1Observed, Score: 1.0},
			Status:      knowledge.StatusActive,
			CreatedAt:   now,
		},
		{
			ID:          "pulsar-hypothesis-batching",
			Type:        knowledge.TypeHypothesis,
			Title:       "消息批处理可降低 CPU 消耗",
			Description: "增大批处理与压缩可能降低单位消息 CPU；需实测验证对延迟的影响",
			Scope:       knowledge.Scope{Domain: []string{"message_queue"}, Language: []string{"java"}},
			Confidence:  knowledge.Confidence{Level: knowledge.K2Hypothesis, Score: 0.6},
			Status:      knowledge.StatusActive,
			CreatedAt:   now,
		},
		{
			ID:          "pulsar-constraint-delivery-semantics",
			Type:        knowledge.TypeStructuredFact,
			Title:       "Pulsar 优化不能破坏投递语义",
			Description: "消息持久化、ACK 语义、消息顺序、复制与故障恢复必须保持不变",
			Scope:       knowledge.Scope{Domain: []string{"message_queue"}, Language: []string{"java"}},
			Confidence:  knowledge.Confidence{Level: knowledge.K1Observed, Score: 1.0},
			Status:      knowledge.StatusActive,
			CreatedAt:   now,
		},
	}
}
