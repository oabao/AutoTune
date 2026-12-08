package pulsar

import (
	"time"

	"rsi-platform/internal/knowledge"
)

// PulsarKnowledge 返回 Pulsar 领域知识（D07 §12）。
//
// 出处与现状（迁移时逐条保留，勿删）：
//   - 原始出处：plan.md **P6-03「领域知识」**（阶段 P6 第 3 项任务）。
//   - 该任务验收时被降级为 IMPLEMENTED —— **内容为真，但接线为零**
//     （见 docs/verify-accepted-evidence.md 的「P6-03」节：
//     「A 类问题。内容是真的，接线是零」「从未被加载」）。
//   - 现行计划里的真实消费点是 P5-04（知识库真实消费点），尚未开始。
//
// ⇒ 本函数至今仍无生产消费方。迁到 Adapter 层只是让它的归属正确
// （产品知识待在产品目录里），**不是让它生效** —— 接线属 P6-03/P5-04 的缺口，
// 不是 P1f 的成果。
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
