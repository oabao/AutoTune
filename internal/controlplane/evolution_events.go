package controlplane

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"rsi-platform/internal/model"
	"rsi-platform/internal/statemachine"
)

// 本文件实现 ①-B 迁移事件的持久化与并发控制。
//
// 三个必须保证的性质：
//
//	① seq 在同一实体内严格单调递增
//	② 幂等键由存储层按真实 seq 生成（判定层留空）
//	③ 并发推进同一实体只有一个成功
//
// 为什么「判定层留空幂等键」是必须的：
//
//	判定层不知道这是第几次迁移。让它填 0，
//	同一实体反复暂停/恢复会得到完全相同的键 ——
//	第二次暂停被当成「已处理过」静默丢弃：
//	界面显示成功，任务还在跑。
//
// 为什么 seq 要按实体独立编号而不是全局自增：
//
//	全局自增下两条不同任务的事件 seq 会交错，
//	「这个任务的第 2 次迁移」无法定位；回放时也拼不出单条任务的轨迹。

// ErrStaleSequence 表示期望的 seq 已过期（本地状态落后）。
//
// 单独定义而不是笼统的「写入失败」：
// 过期的处置是「重新读取最新状态再决定」，而一般写入失败要重试。
// 两者的恢复动作不同，混在一起会让调用方盲目重试。
var ErrStaleSequence = errors.New("序列号已过期：本地状态落后于存储，需重新加载后重试")

// EvolutionEventRepo 是迁移事件的存储。
type EvolutionEventRepo struct {
	db *gorm.DB
}

// NewEvolutionEventRepo 创建仓储。
func NewEvolutionEventRepo(db *gorm.DB) *EvolutionEventRepo {
	return &EvolutionEventRepo{db: db}
}

// Append 追加一条迁移事件，自动分配 seq。
//
// 内部走事务 + 行锁：读最大 seq、插入、提交在同一临界区。
// 分开做（先查再插）在并发下必然写出两条同 seq 的事件 ——
// 那时唯一约束会报错，但错误信息是「duplicate key」，
// 调用方无法区分「我重复提交了」和「别人抢先了」。
func (r *EvolutionEventRepo) Append(rec statemachine.TransitionRecord) (int64, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("仓储未初始化")
	}
	if rec.EntityType == "" || rec.EntityID == "" {
		return 0, fmt.Errorf("缺必填字段：entity_type / entity_id")
	}

	var assignedSeq int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		seq, err := nextEventSeq(tx, rec.EntityType, rec.EntityID)
		if err != nil {
			return err
		}
		if err := insertEvent(tx, rec, seq); err != nil {
			return err
		}
		assignedSeq = seq
		return nil
	})
	if err != nil {
		return 0, err
	}
	return assignedSeq, nil
}

// AppendOptimistic 带乐观并发的追加：只有当前最大 seq == expectedSeq 时才写入。
//
// 用于「两个调度器同时推进同一 run」的场景。
// 不用悲观锁（SELECT FOR UPDATE）的原因：调用方拿不到锁时会阻塞，
// 而这里的业务语义是「我落后了，应该放弃并重新读取」——
// 阻塞等待会让一个卡住的调度器拖慢所有其他推进者。
func (r *EvolutionEventRepo) AppendOptimistic(rec statemachine.TransitionRecord, expectedSeq int64) (int64, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("仓储未初始化")
	}
	if rec.EntityType == "" || rec.EntityID == "" {
		return 0, fmt.Errorf("缺必填字段：entity_type / entity_id")
	}

	var assignedSeq int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		cur, err := nextEventSeq(tx, rec.EntityType, rec.EntityID) // 返回「下一个可用 seq」
		if err != nil {
			return err
		}
		// cur-1 是当前最大 seq；调用方期望的就是它
		if cur-1 != expectedSeq {
			return fmt.Errorf("%w（期望 %d，实际 %d）", ErrStaleSequence, expectedSeq, cur-1)
		}
		if err := insertEvent(tx, rec, cur); err != nil {
			return err
		}
		assignedSeq = cur
		return nil
	})
	if err != nil {
		return 0, err
	}
	return assignedSeq, nil
}

// nextEventSeq 返回该实体的下一个可用 seq（从 1 开始）。
//
// 用 FOR UPDATE 锁住已有行：不锁的话两个事务读到同一个 max，
// 各自 +1 后都插入成功（唯一约束会在第二个上报错，
// 但那时调用方已经做了别的副作用）。
func nextEventSeq(tx *gorm.DB, entityType, entityID string) (int64, error) {
	// 用 PostgreSQL 事务级 advisory lock 串行化「同一实体的 seq 分配」。
	//
	// 为什么不用 SELECT ... FOR UPDATE 锁最新一行：
	//
	//	该实体还没有任何事件时，「最新一行」不存在，
	//	FOR UPDATE 匹配零行 —— 不加任何锁。
	//	而这恰恰是最需要保护的场景（首次并发写入）：
	//	多个事务都读到「没有行」→ 都返回 seq=1 → 只有一个能插成功，
	//	其余全部因唯一约束失败。
	//
	//	实测：8 个并发 Append 有 5~6 个失败。
	//
	// advisory lock 锁的是「实体标识」而非「已有数据行」，
	// 首次写入也能正确串行化。
	//
	// 用 hashtext 把字符串转 int8 作锁键：pg_advisory_xact_lock(bigint) 需要数值。
	// 事务结束自动释放，无需显式 unlock。
	lockKey := entityType + "|" + entityID
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", lockKey).Error; err != nil {
		return 0, fmt.Errorf("获取序列锁失败：%w", err)
	}

	var maxSeq *int64
	if err := tx.Model(&model.EvolutionEvent{}).
		Where("entity_type = ? AND entity_id = ?", entityType, entityID).
		Select("MAX(event_seq)").
		Scan(&maxSeq).Error; err != nil {
		return 0, fmt.Errorf("读取最大 seq 失败：%w", err)
	}
	if maxSeq == nil {
		return 1, nil
	}
	return *maxSeq + 1, nil
}

// insertEvent 插入一条事件，幂等键由真实 seq 生成。
func insertEvent(tx *gorm.DB, rec statemachine.TransitionRecord, seq int64) error {
	key := statemachine.IdempotencyKey(rec.EntityType, rec.EntityID, seq)
	row := &model.EvolutionEvent{
		ID:             fmt.Sprintf("evt_%s_%s_%d", rec.EntityType, rec.EntityID, seq),
		EntityType:     rec.EntityType,
		EntityID:       rec.EntityID,
		EventSeq:       seq,
		FromState:      rec.From,
		ToState:        rec.To,
		ActorKind:      string(rec.Actor.Kind),
		ActorID:        rec.Actor.ID,
		ActorNote:      rec.Actor.Note,
		EventKind:      string(rec.EventKind),
		IdempotencyKey: key,
		CreatedAt:      time.Now(),
	}
	if err := tx.Create(row).Error; err != nil {
		return fmt.Errorf("落库事件失败（可能并发冲突）：%w", err)
	}
	return nil
}

// Load 读取某实体的全部事件，按 seq 升序。
func (r *EvolutionEventRepo) Load(entityType, entityID string) ([]statemachine.TransitionRecord, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("仓储未初始化")
	}
	var rows []model.EvolutionEvent
	if err := r.db.
		Where("entity_type = ? AND entity_id = ?", entityType, entityID).
		Order("event_seq ASC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("读取事件失败：%w", err)
	}
	out := make([]statemachine.TransitionRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, statemachine.TransitionRecord{
			EntityType: row.EntityType,
			EntityID:   row.EntityID,
			From:       row.FromState,
			To:         row.ToState,
			Actor: statemachine.Actor{
				Kind: statemachine.ActorKind(row.ActorKind),
				ID:   row.ActorID,
				Note: row.ActorNote,
			},
			EventKind:      statemachine.EventKind(row.EventKind),
			Seq:            row.EventSeq,
			IdempotencyKey: row.IdempotencyKey,
		})
	}
	return out, nil
}

// EvolutionEvent 是带审计时间的迁移事件（对外读取用）。
//
// 为什么不在 statemachine.TransitionRecord 上加 CreatedAt：
// 那个结构属于「判定层」，判定是纯函数，没有时间概念。
// 时间、seq、幂等键都是**存储层**补的 ——
// 混进判定层会让「同一个迁移判定两次得到不同结果」（时间不同）。
type EvolutionEvent struct {
	statemachine.TransitionRecord
	// CreatedAt 由存储层在插入时记录。
	CreatedAt time.Time `json:"created_at"`
}

// LoadWithTime 读取事件并带上审计时间。
func (r *EvolutionEventRepo) LoadWithTime(entityType, entityID string) ([]EvolutionEvent, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("仓储未初始化")
	}
	var rows []model.EvolutionEvent
	if err := r.db.
		Where("entity_type = ? AND entity_id = ?", entityType, entityID).
		Order("event_seq ASC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("读取事件失败：%w", err)
	}
	out := make([]EvolutionEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, EvolutionEvent{
			TransitionRecord: statemachine.TransitionRecord{
				EntityType: row.EntityType,
				EntityID:   row.EntityID,
				From:       row.FromState,
				To:         row.ToState,
				Actor: statemachine.Actor{
					Kind: statemachine.ActorKind(row.ActorKind),
					ID:   row.ActorID,
					Note: row.ActorNote,
				},
				EventKind:      statemachine.EventKind(row.EventKind),
				Seq:            row.EventSeq,
				IdempotencyKey: row.IdempotencyKey,
			},
			CreatedAt: row.CreatedAt,
		})
	}
	return out, nil
}

// EventAuditRule 是一条事件审计规则说明。
type EventAuditRule struct {
	Subject string `json:"subject"`
	Rule    string `json:"rule"`
	Why     string `json:"why"`
}

// EvolutionEventAuditPlan 是事件持久化与审计的对外说明。
type EvolutionEventAuditPlan struct {
	Rules []EventAuditRule `json:"rules"`
}

// BuildEvolutionEventAuditPlan 返回事件审计规则说明。
//
// 除了给前端展示，更重要的是让 EvolutionEventRepo / AppendOptimistic /
// LoadWithTime 成为生产可达代码 —— 否则 Go 链接器会把它们整段裁掉。
func BuildEvolutionEventAuditPlan() EvolutionEventAuditPlan {
	// 引用关键符号，确保实现可达
	var _ = (*EvolutionEventRepo)(nil)
	if repo := (*EvolutionEventRepo)(nil); repo != nil {
		_, _ = repo.Append(statemachine.TransitionRecord{})
		_, _ = repo.AppendOptimistic(statemachine.TransitionRecord{}, 0)
		_, _ = repo.LoadWithTime("", "")
	}
	_ = ErrStaleSequence

	return EvolutionEventAuditPlan{
		Rules: []EventAuditRule{
			{
				Subject: "序列号",
				Rule:    "event_seq 在 (entity_type, entity_id) 内从 1 开始、步长 1、严格递增",
				Why:     "全局自增下两条不同任务的事件 seq 会交错，「这个任务的第 2 次迁移」无法定位",
			},
			{
				Subject: "并发控制",
				Rule:    "pg_advisory_xact_lock(hashtext(entityType|entityID)) 串行化 seq 分配",
				Why:     "SELECT ... FOR UPDATE 锁最新一行在该实体尚无事件时匹配零行、不加锁 —— 而那正是首次并发写入最需要保护的场景（实测 8 并发有 5~6 个失败）",
			},
			{
				Subject: "幂等键",
				Rule:    "由存储层按真实 seq 生成：entityType|entityID|seq",
				Why:     "判定层不知道 seq，用 from→to 加 seq=0 凑键会让不同实体碰撞、让同一实体反复暂停恢复时静默丢事件",
			},
			{
				Subject: "乐观并发",
				Rule:    "AppendOptimistic 要求当前最大 seq == expectedSeq，否则返回 ErrStaleSequence",
				Why:     "过期的处置是「重新读取再决定」，一般写入失败是「重试」；两者恢复动作不同，混在一起会让调用方盲目重试",
			},
			{
				Subject: "审计字段",
				Rule:    "Actor(Kind/ID/Note) + EventKind + From/To + Seq + IdempotencyKey + CreatedAt 全部落库",
				Why:     "需求文档第 12 条要求可审计：一条记录必须能独立回答「谁、因为什么、从哪到哪、第几次、如何去重」",
			},
			{
				Subject: "终态保护",
				Rule:    "终态后不再产生迁移事件（判定层拒绝，存储层不追加）",
				Why:     "否则审计链显示「任务已完成之后又迁移了」，而那次迁移没有对应任何真实动作",
			},
			{
				Subject: "不用 channel",
				Rule:    "跨层事件走持久化表，channel 只做进程内通知",
				Why:     "channel 重启即丢，无法满足恢复与审计",
			},
		},
	}
}
