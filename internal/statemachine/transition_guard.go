package statemachine

import (
	"errors"
	"fmt"
)

// 本文件实现状态迁移的「判定层」：终态保护、事件优先级裁决、迁移结果、幂等键。
//
// 设计依据：docs/design/evolution-core-flow-design.md §11
//
// 为什么判定层和存储层要分开——
//
// 判定层是纯函数：给一个 (entity, from, to, eventKind)，回答「能不能转、为什么不能」。
// 存储层负责行锁、event_seq 分配、事务提交。
// 分开的理由：
//   - 判定层能脱离数据库单测，测试快且覆盖全
//   - 存储层改动不会破坏判定语义
//   - 判定逻辑被多处复用（API 校验、流程编排、测试断言）时行为一致
//
// 反例：如果把判定和落库写在一起，任何一处漏用行锁都会让整个判定语义失效。

// 判定层错误。用哨兵错误而非字符串，让调用方能 errors.Is 分流。
var (
	// ErrTerminalState 表示源状态是终态，禁止任何迁移。
	//
	// 与 ErrIllegalTransition 区分：这是「正常业务拒绝」（终态本来就不该动），
	// 不是「调用方写错了状态名」。
	ErrTerminalState = errors.New("源状态是终态，禁止迁移")

	// ErrIllegalTransition 表示迁移表中没有这条边。
	//
	// 通常是调用方传了错误的状态名，或跳过了必经的中间状态。
	ErrIllegalTransition = errors.New("非法状态迁移")

	// ErrUnknownEntity 表示实体类型未注册。
	ErrUnknownEntity = errors.New("未注册的实体类型")
)

// ActorKind 是迁移发起方类型。
//
// 需求文档第 9 条要求「解冻只能由有权限的人手动点击」，因此必须能区分
// 人工操作与系统自动操作 —— 否则「人工确认」只是句空话。
type ActorKind string

const (
	// ActorSystem 是平台内部组件（流程编排、定时任务）。
	ActorSystem ActorKind = "SYSTEM"
	// ActorEvaluator 是评价器（负责更新当前最优）。
	ActorEvaluator ActorKind = "EVALUATOR"
	// ActorUser 是人（人工冻结、解冻、取消）。
	ActorUser ActorKind = "USER"
	// ActorScheduler 是调度器（分配实验、触发重试）。
	ActorScheduler ActorKind = "SCHEDULER"
)

// Actor 是迁移发起方。
type Actor struct {
	Kind ActorKind `json:"kind"`
	// ID 是具体标识（用户 ID、组件实例名）。
	ID string `json:"id,omitempty"`
	// Note 是原因说明。人工操作（解冻、取消）必须填写，否则审计无法还原意图。
	Note string `json:"note,omitempty"`
}

// EventKind 是触发迁移的事件类型，决定并发裁决优先级。
//
// 优先级顺序（数值越大越优先）：
//
//	CONTRACT_MISMATCH > ROLLBACK_FAIL > CANCEL > PAUSE > NORMAL
//
// 为什么是这五级、且顺序不可调整——
//   - CONTRACT_MISMATCH：契约已变更，后续任何执行都基于失效前提，必须最先拦
//   - ROLLBACK_FAIL：环境已脏，继续跑实验得到的是错数据，且会污染后续所有结论
//   - CANCEL：人工终止意图
//   - PAUSE：人工暂停意图（可恢复，所以低于 CANCEL）
//   - NORMAL：正常业务推进（任何时刻都可被上面四类打断）
type EventKind string

const (
	// EventNormal 是正常业务推进（进入下一状态）。
	EventNormal EventKind = "NORMAL"
	// EventPause 是人工暂停。
	EventPause EventKind = "PAUSE"
	// EventCancel 是人工取消。
	EventCancel EventKind = "CANCEL"
	// EventRollbackFail 是回滚核对失败。
	EventRollbackFail EventKind = "ROLLBACK_FAIL"
	// EventContractMismatch 是契约 Hash 不一致。
	EventContractMismatch EventKind = "CONTRACT_MISMATCH"
)

// eventPriorities 是事件优先级表。数值越大越优先。
//
// 集中在一处定义，避免各模块各写一份导致漂移 —— 漂移后表现为
// 「同一个并发场景在不同路径下结论不同」，极难排查。
var eventPriorities = map[EventKind]int{
	EventNormal:           10,
	EventPause:            20,
	EventCancel:           30,
	EventRollbackFail:     40,
	EventContractMismatch: 50,
}

// PriorityOf 返回事件优先级值。未登记的事件类型返回 0（最低）。
func PriorityOf(k EventKind) int {
	return eventPriorities[k]
}

// Resolve 裁决两个并发事件中哪个生效。
//
// 同优先级时返回第一个参数（保持确定性：不引入随机或时序依赖，
// 否则同一场景两次运行可能给出不同结论）。
func Resolve(a, b EventKind) EventKind {
	if PriorityOf(b) > PriorityOf(a) {
		return b
	}
	return a
}

// TransitionRecord 是一条迁移记录。
//
// 需求文档第 12 条要求所有判断可审计，因此这条记录必须能独立回答：
// 谁（Actor）、在什么时间（由存储层填）、因为什么（Note）、从哪到哪（From/To）、
// 由什么事件触发（EventKind）、如何去重（IdempotencyKey）。
type TransitionRecord struct {
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Actor      Actor     `json:"actor"`
	EventKind  EventKind `json:"event_kind"`
	// IdempotencyKey 由判断层生成（确定性），存储层用它做重复检测。
	IdempotencyKey string `json:"idempotency_key"`
	// Seq 由存储层分配（判定层留空）。
	Seq int64 `json:"seq,omitempty"`
}

// IdempotencyKey 生成确定性幂等键。
//
// 格式 entityType|entityID|seq。用 seq 而不含时间戳，因为时间戳每次调用都不同，
// 无法识别「同一事件被投递两次」。
//
// 设计文档 §11.2：event_seq 在 (entity_type, entity_id) 内严格单调递增 ——
// 因此 (entity, id, seq) 三元组唯一确定一次迁移。
func IdempotencyKey(entityType, entityID string, seq int64) string {
	return fmt.Sprintf("%s|%s|%d", entityType, entityID, seq)
}

// Transition 执行一次判定，返回记录或错误。
//
// 判定顺序（顺序本身是语义的一部分）：
//  1. 实体类型是否注册
//  2. 源状态是否终态 —— 终态拒绝优先于「边不存在」，因为它是最可能的误用
//  3. 迁移边是否存在
//
// 为什么终态检查放在边检查之前：如果先检查边，一个终态会得到
// 「非法迁移」，调用方会去查状态名拼写，而真正原因是「任务已经结束了」。
func (m *Machine) Transition(entityType, from, to string, actor Actor) (TransitionRecord, error) {
	return m.TransitionWithEvent(entityType, "", from, to, actor, EventNormal)
}

// TransitionWithEvent 判定一次迁移，并带上触发事件与实体 ID。
//
// 为什么不把 event 塞进 Transition 的现有签名：
// 既有调用方（Task/Candidate/Experiment 的迁移）不需要关心事件类型，
// 改签名会迫使它们传一个恒为 NORMAL 的参数，纯噪音。
//
// 判定顺序（顺序本身是语义的一部分）：
//  1. 实体类型是否注册
//  2. 源状态是否终态 —— 终态拒绝优先于「边不存在」，因为它是最可能的误用
//  3. 迁移边是否存在
//
// 关于 IdempotencyKey 为什么留空：
//
//	旧实现是 IdempotencyKey(entityType, from+"->"+to, 0)，
//	把「状态迁移边」当成 entityID，seq 恒为 0。
//	后果：两个不同实体做相同迁移得到同一个键 → 存储层判重时
//	把第二个实体的正常迁移当成重复消息丢弃；
//	同一实体 RUNNING→PAUSED→RUNNING→PAUSED 循环里每次键都一样
//	→ 第二次暂停静默丢失。
//
//	正确的键是 (entityType, entityID, seq)，而 seq 必须由存储层
//	在事务内分配（保证 (entity,id) 内严格单调）。
//	判定层不知道 seq，所以这里留空，由存储层补齐 ——
//	留空是诚实的，填个假值会让存储层失去「这是第几次迁移」的信息。
func (m *Machine) TransitionWithEvent(
	entityType, entityID, from, to string,
	actor Actor, event EventKind,
) (TransitionRecord, error) {
	if _, ok := m.transitions[entityType]; !ok {
		return TransitionRecord{}, fmt.Errorf("%w: %s", ErrUnknownEntity, entityType)
	}

	if m.IsTerminal(entityType, from) {
		return TransitionRecord{}, fmt.Errorf("%w: %s 是终态，不能迁移到 %s",
			ErrTerminalState, from, to)
	}

	if !m.CanTransition(entityType, from, to) {
		return TransitionRecord{}, fmt.Errorf("%w: %s → %s",
			ErrIllegalTransition, from, to)
	}

	if event == "" {
		event = EventNormal
	}

	return TransitionRecord{
		EntityType: entityType,
		EntityID:   entityID,
		From:       from,
		To:         to,
		Actor:      actor,
		EventKind:  event,
		// 判定层不生成最终幂等键：见上面注释。
		IdempotencyKey: "",
		Seq:            0,
	}, nil
}

// IsTerminal 判断某状态是否为该实体的终态。
func (m *Machine) IsTerminal(entityType, state string) bool {
	terms, ok := m.terminal[entityType]
	if !ok {
		return false
	}
	return terms[state]
}

// TerminalStates 返回该实体的全部终态（顺序不确定，仅用于遍历）。
func (m *Machine) TerminalStates(entityType string) []string {
	terms := m.terminal[entityType]
	out := make([]string, 0, len(terms))
	for s := range terms {
		out = append(out, s)
	}
	return out
}
