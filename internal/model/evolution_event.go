package model

import "time"

// EvolutionEvent 是 ①-B 状态迁移事件的持久化实体（表 evolution_events）。
//
// 为什么必须有这张表：
//
//	迁移判定是纯函数，能给「能不能转」；但它不记录「转过了」。
//	不落库的话：
//	  - 进程重启后无法回放，审计链断裂
//	  - 同一事件被投递两次无法识别（没有 seq，就没有确定的幂等键）
//	  - 两个调度器并发推进时互相覆盖，谁先谁后说不清
//
// 为什么不用 Go channel 当队列：
//
//	channel 重启即丢，无法满足恢复与审计。
//	业务事件必须以持久化介质为载体，channel 只能做进程内通知。
//
// 唯一约束：
//
//	(entity_type, entity_id, event_seq) —— 一次迁移只能有一条记录
//	(idempotency_key) —— 同一份消息重复投递被拦
//
// seq 在同一实体范围内严格单调递增（不是全局自增）：
//
//	全局自增的话，两条不同任务的事件 seq 会交错，
//	「这个任务的第 2 次迁移」就无法定位。
type EvolutionEvent struct {
	ID string `gorm:"primaryKey;size:128" json:"id"`

	EntityType string `gorm:"size:64;not null;index:idx_ee_entity_seq,priority:1;uniqueIndex:uk_ee_entity_seq,priority:1" json:"entity_type"`
	EntityID   string `gorm:"size:128;not null;index:idx_ee_entity_seq,priority:2;uniqueIndex:uk_ee_entity_seq,priority:2" json:"entity_id"`
	// EventSeq 在 (entity_type, entity_id) 内从 1 开始严格递增。
	EventSeq int64 `gorm:"not null;index:idx_ee_entity_seq,priority:3;uniqueIndex:uk_ee_entity_seq,priority:3" json:"event_seq"`

	FromState string `gorm:"size:64;not null" json:"from_state"`
	ToState   string `gorm:"size:64;not null" json:"to_state"`

	// ActorKind / ActorID / ActorNote 是发起方。
	//
	// 拆成三列而不是 jsonb：审计查询常按「谁做的」过滤
	// （比如「找出所有人工取消的任务」），jsonb 过滤用不上索引。
	ActorKind string `gorm:"size:32;not null" json:"actor_kind"`
	ActorID   string `gorm:"size:128" json:"actor_id"`
	// ActorNote 是原因说明。人工操作（解冻、取消）必须填写，
	// 否则审计无法还原意图 —— 只能看到「张三点了按钮」。
	ActorNote string `gorm:"type:text" json:"actor_note,omitempty"`

	// EventKind 是触发事件（NORMAL/PAUSE/CANCEL/ROLLBACK_FAIL/CONTRACT_MISMATCH）。
	EventKind string `gorm:"size:32;not null" json:"event_kind"`

	// IdempotencyKey 由存储层按真实 seq 生成。
	//
	// 判定层留空（它不知道 seq）。这里必须非空且有唯一约束 ——
	// 用 from+"->"+to 加 seq=0 凑出来的键，
	// 会让「不同实体做同一迁移」和「同一实体反复暂停/恢复」都碰撞。
	IdempotencyKey string `gorm:"size:256;not null;uniqueIndex:uk_ee_idem" json:"idempotency_key"`

	// Payload 是可选的补充信息（JSON）。
	Payload []byte `gorm:"type:jsonb" json:"payload,omitempty"`

	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

// TableName 固定表名为 evolution_events。
func (EvolutionEvent) TableName() string { return "evolution_events" }
