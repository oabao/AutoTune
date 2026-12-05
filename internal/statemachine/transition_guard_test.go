package statemachine

import (
	"errors"
	"testing"
)

// 本文件是「统一状态迁移入口 + 终态保护」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §11
//
// 现有状态机（statemachine.go）只提供 CanTransition 布尔判断，缺四样东西：
//  1. 终态集合 —— 无法判断「这个状态还能不能转」
//  2. 迁移记录 —— 无法审计（需求文档第 12 条：所有判断必须可审计）
//  3. 事件优先级 —— 并发时低优先级事件可能先提交（如普通完成盖掉回滚失败）
//  4. 幂等 —— 重复事件会导致重复副作用
//
// 本 PR 只补「判定层」：终态保护、事件优先级裁决、迁移结果类型、幂等键。
// 持久化（行锁、事件表）留给后续 PR —— 判定层与存储层必须分开，
// 否则测试要拖数据库，且状态机无法脱离存储单独验证。

// TestTerminalStatesTask 钉住：任务终态集合必须完整。
//
// 为什么重要：如果把某个终态漏了，该状态还能继续迁移 ——
// 一个「已回滚失败」的任务还能被推进到下一轮实验，这是安全事故。
func TestTerminalStatesTask(t *testing.T) {
	m := New()

	// 设计文档 §11.1 定义的终态
	terminals := []string{
		"COMPLETED",
		"CANCELLED",
		"FAILED",
		"BUDGET_EXCEEDED",
	}

	for _, s := range terminals {
		if !m.IsTerminal(EntityTask, s) {
			t.Errorf("Task 状态 %s 应是终态", s)
		}
	}

	// 非终态
	for _, s := range []string{"CREATED", "BASELINING", "OPTIMIZING", "EVALUATING", "PAUSED"} {
		if m.IsTerminal(EntityTask, s) {
			t.Errorf("Task 状态 %s 不应是终态", s)
		}
	}
}

// TestTerminalStatesCandidateExperiment 钉住：Candidate 和 Experiment 的终态。
func TestTerminalStatesCandidateExperiment(t *testing.T) {
	m := New()

	for _, s := range []string{"ACCEPTED", "REJECTED"} {
		if !m.IsTerminal(EntityCandidate, s) {
			t.Errorf("Candidate 状态 %s 应是终态", s)
		}
	}
	if m.IsTerminal(EntityCandidate, "GENERATED") {
		t.Error("Candidate 状态 GENERATED 不应是终态")
	}

	for _, s := range []string{"SUCCEEDED", "FAILED", "INVALID"} {
		if !m.IsTerminal(EntityExperiment, s) {
			t.Errorf("Experiment 状态 %s 应是终态", s)
		}
	}
	if m.IsTerminal(EntityExperiment, "RUNNING") {
		t.Error("Experiment 状态 RUNNING 不应是终态")
	}
}

// TestTerminalCannotTransitionOut 钉住：终态出边必须为空。
//
// 这条比 IsTerminal 更硬 —— 即使有人往迁移表里误加了终态出边，
// 这个测试也会失败。两个检查互相印证，防止单点错误。
func TestTerminalCannotTransitionOut(t *testing.T) {
	m := New()

	targets := []string{"CREATED", "BASELINING", "OPTIMIZING", "CANCELLED", "FAILED", "PAUSED"}
	for _, from := range m.TerminalStates(EntityTask) {
		for _, to := range targets {
			if m.CanTransition(EntityTask, from, to) {
				t.Errorf("终态 %s 不应能迁移到 %s", from, to)
			}
		}
	}
}

// TestTransitionRejectedAtTerminal 钉住：在终态上尝试迁移要返回明确错误。
//
// CanTransition 只返回 bool，调用方无法区分「非法迁移」和「终态拒绝」。
// 两者的处理完全不同：前者是 bug 要修，后者是正常的业务拒绝。
func TestTransitionRejectedAtTerminal(t *testing.T) {
	m := New()

	_, err := m.Transition(EntityTask, "COMPLETED", "OPTIMIZING", Actor{Kind: ActorSystem})
	if err == nil {
		t.Fatal("从终态 COMPLETED 迁移应被拒绝")
	}
	if !errors.Is(err, ErrTerminalState) {
		t.Errorf("错误类型应为 ErrTerminalState，实际：%v", err)
	}
}

// TestTransitionIllegalRejected 钉住：未定义的迁移对要返回 ErrIllegalTransition。
//
// 与终态拒绝区分：非法迁移是「表里没有这条边」，通常是调用方写错了状态名。
func TestTransitionIllegalRejected(t *testing.T) {
	m := New()

	_, err := m.Transition(EntityTask, "CREATED", "COMPLETED", Actor{Kind: ActorSystem})
	if err == nil {
		t.Fatal("CREATED → COMPLETED 跳过了所有中间状态，应被拒绝")
	}
	if !errors.Is(err, ErrIllegalTransition) {
		t.Errorf("错误类型应为 ErrIllegalTransition，实际：%v", err)
	}
}

// TestTransitionSuccessRecordsDetail 钉住：成功迁移要返回完整记录（可审计）。
//
// 需求文档第 12 条：所有判断必须可见、可验证、可审计。
// 只返回 true 不够，必须能回答「谁在什么时候因为什么从哪到哪」。
func TestTransitionSuccessRecordsDetail(t *testing.T) {
	m := New()

	rec, err := m.Transition(EntityTask, "CREATED", "DISCOVERING", Actor{
		Kind: ActorSystem,
		ID:   "scheduler-1",
		Note: "开始基线采集",
	})
	if err != nil {
		t.Fatalf("合法迁移被拒：%v", err)
	}

	if rec.EntityType != EntityTask {
		t.Errorf("EntityType = %q，想要 %q", rec.EntityType, EntityTask)
	}
	if rec.From != "CREATED" || rec.To != "DISCOVERING" {
		t.Errorf("From/To = %s→%s，想要 CREATED→DISCOVERING", rec.From, rec.To)
	}
	if rec.Actor.Kind != ActorSystem || rec.Actor.ID != "scheduler-1" {
		t.Errorf("Actor 未记录：%+v", rec.Actor)
	}
	if rec.Actor.Note != "开始基线采集" {
		t.Errorf("Note 未记录：%q", rec.Actor.Note)
	}
}

// TestEventPriorityOrder 钉住：事件优先级必须由高到低明确排序。
//
// 设计文档 §11.2 要求：CONTRACT_MISMATCH > ROLLBACK_FAIL > CANCEL > PAUSE > 普通。
// 为什么必须是这个顺序：回滚失败意味着环境已脏，继续跑任何实验都是错数据；
// 如果被一个普通事件（比如"新一轮开始"）盖掉，后续全部实验结论都不可信。
func TestEventPriorityOrder(t *testing.T) {
	// 数值越大优先级越高
	order := []EventKind{
		EventNormal,
		EventPause,
		EventCancel,
		EventRollbackFail,
		EventContractMismatch,
	}

	for i := 1; i < len(order); i++ {
		prev := PriorityOf(order[i-1])
		cur := PriorityOf(order[i])
		if cur <= prev {
			t.Errorf("优先级排序错误：%s(%d) 应高于 %s(%d)",
				order[i], cur, order[i-1], prev)
		}
	}
}

// TestHigherPriorityWins 钉住：并发事件裁决时高优先级获胜。
//
// 场景：同一实体同时收到「普通推进」和「契约不一致」。
// 必须判契约不一致 —— 否则会带着已失效的契约继续执行。
func TestHigherPriorityWins(t *testing.T) {
	winner := Resolve(EventNormal, EventContractMismatch)
	if winner != EventContractMismatch {
		t.Errorf("契约不一致应胜过普通事件，实际胜者是 %s", winner)
	}

	winner = Resolve(EventPause, EventRollbackFail)
	if winner != EventRollbackFail {
		t.Errorf("回滚失败应胜过暂停，实际胜者是 %s", winner)
	}

	// 同优先级时取先到的（保持确定性，避免随机）
	winner = Resolve(EventNormal, EventNormal)
	if winner != EventNormal {
		t.Errorf("同优先级应返回事件本身，实际 %s", winner)
	}
}

// TestIdempotencyKey 钉住：幂等键能识别重复事件。
//
// 设计文档 §11.2 要求 event_seq 在 (entity_type, entity_id) 内严格单调递增，
// 重复事件（同一 seq）必须被识别而不是重复执行。
//
// 为什么重要：Worker 失联重试、消息重复投递都会产生重复事件。
// 没有幂等键，一次迁移会执行两次，副作用翻倍。
func TestIdempotencyKey(t *testing.T) {
	k1 := IdempotencyKey(EntityTask, "task-42", 7)
	k2 := IdempotencyKey(EntityTask, "task-42", 7)
	k3 := IdempotencyKey(EntityTask, "task-42", 8)
	k4 := IdempotencyKey(EntityTask, "task-43", 7)

	if k1 != k2 {
		t.Error("相同实体 + 相同序号应产生相同幂等键")
	}
	if k1 == k3 {
		t.Error("不同序号应产生不同幂等键")
	}
	if k1 == k4 {
		t.Error("不同实体应产生不同幂等键")
	}
	if k1 == "" {
		t.Error("幂等键不应为空")
	}
}

// TestTransitionSequenceMonotonic 钉住：同一会话内 seq 严格递增。
//
// 这是最容易被忽略的：如果 seq 不递增，幂等键就失去意义（无法区分先后）。
func TestTransitionSequenceMonotonic(t *testing.T) {
	rec, err := New().Transition(EntityTask, "CREATED", "DISCOVERING", Actor{Kind: ActorSystem})
	if err != nil {
		t.Fatalf("合法迁移被拒：%v", err)
	}

	// 判定层的职责边界：**不**分配 seq、**不**生成幂等键。
	//
	// 原断言要求这里给出非空键，但那正是 bug 的来源：
	// 判定层没有 seq，只能用 from+"->"+to 加恒为 0 的序号凑一个，
	// 于是「不同实体做同一迁移」和「同一实体反复暂停/恢复」
	// 都得到相同键，存储层判重时静默丢弃正常迁移。
	//
	// 正确的键是 (entityType, entityID, seq)，seq 由存储层在事务内分配。
	// 判定层留空是诚实的：填个假值会让存储层失去「这是第几次迁移」的信息。
	if rec.Seq != 0 {
		t.Errorf("判定层不应分配 seq，实际 %d", rec.Seq)
	}
	if rec.IdempotencyKey != "" {
		t.Errorf("判定层不应生成幂等键（应由存储层按真实 seq 生成），实际 %q", rec.IdempotencyKey)
	}
	if rec.EventKind != EventNormal {
		t.Errorf("默认事件类型应为 Normal，实际 %s", rec.EventKind)
	}

	// 存储层补齐后的键必须唯一确定一次迁移
	key1 := IdempotencyKey(EntityTask, "task_1", 1)
	key2 := IdempotencyKey(EntityTask, "task_1", 2)
	key3 := IdempotencyKey(EntityTask, "task_2", 1)
	if key1 == key2 {
		t.Error("同一实体的不同 seq 必须产生不同键")
	}
	if key1 == key3 {
		t.Error("不同实体的同一 seq 必须产生不同键")
	}
}

// TestActorKinds 钉住：只有约定内的 actor 类型可用。
//
// 需求文档第 9 条：解冻只能由有权限的人手动点击。
// 因此必须有 ActorUser 这种类型，且系统不能冒充用户。
func TestActorKinds(t *testing.T) {
	kinds := []ActorKind{ActorSystem, ActorEvaluator, ActorUser, ActorScheduler}
	seen := map[ActorKind]bool{}
	for _, k := range kinds {
		if k == "" {
			t.Error("ActorKind 不应为空")
		}
		if seen[k] {
			t.Errorf("ActorKind 重复：%s", k)
		}
		seen[k] = true
	}
}
