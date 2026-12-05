package model

import "time"

// EvolutionGroupApplication 是 ①-B 组级决策的应用记录（表 evolution_group_applications）。
//
// 为什么必须落库：
//
//	groupLog 之前只活在内存里。进程重启后为空，
//	同一份组决策被重新处理时幂等失效，后果是：
//	  - 连续无改进计数被 +2（本该 +1），提前触发「无改进」终止
//	  - 最优候选可能被退步组覆盖（本该只被改进覆盖）
//	  - 预算被重复释放，账面可用量虚增
//	  - 审计链无法证明「这份决策到处理过没有」
//
// 唯一约束 (run_id, group_id, idempotency_key)：
//
//	应用层幂等写错了，数据库这层能兜住。消息重投、重试、
//	并发消费都可能让同一份决策到达两次 —— 靠应用层自觉不可靠。
type EvolutionGroupApplication struct {
	ID string `gorm:"primaryKey;size:128" json:"id"`

	// RunID 是进化任务 ID。
	RunID string `gorm:"size:128;not null;index:idx_ega_run;uniqueIndex:uk_ega_run_group_key,priority:1" json:"run_id"`
	// GroupID 是假设组 ID（与 ② 侧一致）。
	GroupID string `gorm:"size:128;not null;uniqueIndex:uk_ega_run_group_key,priority:2" json:"group_id"`
	// GroupNo 是组序号（从 1 开始）。
	GroupNo int `gorm:"not null" json:"group_no"`

	// Decision 是组级结论（CONFIRMED/REJECTED/INCONCLUSIVE/VOID）。
	Decision string `gorm:"size:32;not null" json:"decision"`
	// BestCandidateID 是该组给出的最优候选（可能为空）。
	BestCandidateID string `gorm:"size:128" json:"best_candidate_id,omitempty"`

	// IdempotencyKey 是去重键，(run_id, group_id, idempotency_key) 三者联合唯一。
	//
	// 为什么不只用 (run_id, group_id)：同一组可能因为恢复被重新派发，
	// 那是新的逻辑处理；「同一份消息被投递两次」才是要去的重。
	//
	// 为什么不只用 IdempotencyKey 单列唯一：
	// 不同 run 的同序号迁移会算出相同形式的 key（都含 run_id 前缀，
	// 但如果实现漏拼 run_id 就碰撞了）。联合唯一让 run_id 强制参与。
	IdempotencyKey string `gorm:"size:256;not null;uniqueIndex:uk_ega_run_group_key,priority:3" json:"idempotency_key"`

	// AppliedAt 是应用时间，用于审计排序。
	AppliedAt time.Time `gorm:"not null" json:"applied_at"`
	CreatedAt time.Time `json:"created_at"`
}

// TableName 固定表名为 evolution_group_applications。
func (EvolutionGroupApplication) TableName() string {
	return "evolution_group_applications"
}
