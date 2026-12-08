package starrocks

import (
	"time"

	"rsi-platform/internal/knowledge"
)

// StarRocksKnowledge 返回 StarRocks 领域知识（D07 §11）。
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
