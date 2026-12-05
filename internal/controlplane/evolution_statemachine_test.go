package controlplane

import (
	"errors"
	"testing"

	"rsi-platform/internal/statemachine"
)

// ============================================================
// PR-4.1：EvolutionRun 接入通用状态机
//
// 背景：之前 EvolutionRun 自己写了一份迁移表 legalEvolutionTransitions，
// 与 statemachine.Machine 形成两套事实源。两套规则各自演进后，
// 同一个状态在两条路径下可能得到不同结论 —— 而且没人知道以谁为准。
//
// 这里统一委托给 Machine，EvolutionRun 只做「调用 + 回写字段」。
// ============================================================

// TestEntityEvolutionRun_Registered 验证 evolution_run 已注册到通用状态机。
//
// 不注册的话 Machine.Transition 会报「未知实体类型」，
// 而错误信息看起来像是拼写问题，实际是漏了注册。
func TestEntityEvolutionRun_Registered(t *testing.T) {
	m := statemachine.New()

	if got := statemachine.EntityEvolutionRun; got != "evolution_run" {
		t.Errorf("实体类型常量应为 evolution_run，实际 %q", got)
	}

	// 关键断言：迁移表必须真的注册了边。
	//
	// 只看 TerminalStates 非空是不够的 ——
	// initTerminals 会独立地 markTerminal，即使 initEvolutionRun
	// 整个漏调，终态列表照样有值。那种「半注册」状态下
	// 每个迁移都会报 ErrIllegalTransition，而错误信息看起来
	// 像是「状态名写错了」。
	if !m.CanTransition(statemachine.EntityEvolutionRun, "INIT", "RUNNING") {
		t.Fatal("INIT → RUNNING 必须合法；不合法说明 initEvolutionRun 没被调用")
	}

	terms := m.TerminalStates(statemachine.EntityEvolutionRun)
	if len(terms) == 0 {
		t.Fatal("evolution_run 应注册了终态，实际为空")
	}

	// 三个终态必须都在
	want := map[string]bool{"COMPLETED": false, "BLOCKED": false, "CANCELLED": false}
	for _, s := range terms {
		if _, ok := want[s]; ok {
			want[s] = true
		}
	}
	for k, found := range want {
		if !found {
			t.Errorf("终态 %s 未注册（终态列表：%v）", k, terms)
		}
	}
}

// TestMachine_EvolutionRunTransitions 验证迁移表与设计一致。
//
// 状态迁移是契约的一部分：多一条边意味着允许了不该允许的路径，
// 少一条边意味着正常流程走不通。
func TestMachine_EvolutionRunTransitions(t *testing.T) {
	m := statemachine.New()

	allowed := [][2]string{
		{"INIT", "RUNNING"},
		{"INIT", "BLOCKED"},
		{"INIT", "CANCELLED"},
		{"RUNNING", "PAUSED"},
		{"RUNNING", "COMPLETED"},
		{"RUNNING", "BLOCKED"},
		{"RUNNING", "CANCELLED"},
		{"PAUSED", "RUNNING"},
		{"PAUSED", "CANCELLED"},
	}
	for _, e := range allowed {
		if !m.CanTransition(statemachine.EntityEvolutionRun, e[0], e[1]) {
			t.Errorf("应允许 %s → %s", e[0], e[1])
		}
	}

	// 明确禁止的边
	// 1. 终态出边（任何终态都不能再走）
	// 2. 回到 INIT（回初始态会丢掉已完成的工作与预算账）
	// 3. PAUSED 直接到 COMPLETED（跳过运行，等于凭空宣布完成）
	denied := [][2]string{
		{"COMPLETED", "RUNNING"},
		{"COMPLETED", "INIT"},
		{"BLOCKED", "RUNNING"},
		{"CANCELLED", "RUNNING"},
		{"RUNNING", "INIT"},
		{"PAUSED", "INIT"},
		{"PAUSED", "COMPLETED"},
		{"PAUSED", "BLOCKED"},
	}
	for _, e := range denied {
		if m.CanTransition(statemachine.EntityEvolutionRun, e[0], e[1]) {
			t.Errorf("不应允许 %s → %s", e[0], e[1])
		}
	}

	// PAUSED 必须不是终态，否则「暂停」等于「取消」，只是名字不同。
	//
	// 这条断言单独写而不靠上面的 allowed 列表：
	// 上面的 CanTransition 只查边是否存在，而终态检查在 Transition 里。
	// 若 PAUSED 被误标终态，边仍然「存在」，CanTransition 返回 true，
	// 直到真正调用 Transition 才会被拦 —— 那时用户已经失去恢复能力。
	if m.IsTerminal(statemachine.EntityEvolutionRun, "PAUSED") {
		t.Error("PAUSED 不应是终态：暂停必须可恢复")
	}
	for _, s := range []string{"COMPLETED", "BLOCKED", "CANCELLED"} {
		if !m.IsTerminal(statemachine.EntityEvolutionRun, s) {
			t.Errorf("%s 应是终态", s)
		}
	}
}

// TestEvolutionRun_TransitionTo_DelegatesToMachine 验证 EvolutionRun 委托给 Machine。
//
// 关键断言：迁移成功后 State/Version/UpdatedAt 都更新，且返回审计记录。
func TestEvolutionRun_TransitionTo_DelegatesToMachine(t *testing.T) {
	m := statemachine.New()
	run := &EvolutionRun{ID: "evo_1", State: EvolutionStateInit}

	// 刻意用 CANCEL 而不是 NORMAL：
	// 传 NORMAL 的话，「实现里把 event 硬改成 EventNormal」这种变异
	// 测不出来 —— 前后值一样。
	rec, err := run.TransitionTo(m, EvolutionStateRunning,
		statemachine.Actor{Kind: statemachine.ActorSystem, ID: "ctrl"},
		statemachine.EventCancel)
	if err != nil {
		t.Fatalf("INIT → RUNNING 应成功：%v", err)
	}

	// 状态回写
	if run.State != EvolutionStateRunning {
		t.Errorf("状态应更新为 RUNNING，实际 %s", run.State)
	}
	// 版本递增（乐观锁）
	if run.Version != 1 {
		t.Errorf("首次迁移后版本应为 1，实际 %d", run.Version)
	}
	// 审计记录
	if rec.From != "INIT" || rec.To != "RUNNING" {
		t.Errorf("审计记录应为 INIT→RUNNING，实际 %s→%s", rec.From, rec.To)
	}
	if rec.EntityID != "evo_1" {
		t.Errorf("审计记录必须带实体 ID，实际 %q", rec.EntityID)
	}
	if rec.EventKind != statemachine.EventCancel {
		t.Errorf("事件类型必须原样透传（期望 CANCEL），实际 %s", rec.EventKind)
	}
	if rec.Actor.Kind != statemachine.ActorSystem {
		t.Errorf("发起方应为 SYSTEM，实际 %s", rec.Actor.Kind)
	}
}

// TestEvolutionRun_TerminalStateRejected 验证终态拒绝迁移，且错误可识别。
//
// 这里的断言刻意用 errors.Is(ErrTerminalState)，而不是只断言 err != nil：
// 后者无法区分「终态拒绝」和「边不存在」，
// 而这两种情况运维要采取的动作完全不同。
func TestEvolutionRun_TerminalStateRejected(t *testing.T) {
	m := statemachine.New()
	run := &EvolutionRun{ID: "evo_1", State: EvolutionStateCompleted}

	_, err := run.TransitionTo(m, EvolutionStateRunning,
		statemachine.Actor{Kind: statemachine.ActorSystem},
		statemachine.EventNormal)
	if err == nil {
		t.Fatal("终态不应允许迁移")
	}
	if !errors.Is(err, statemachine.ErrTerminalState) {
		t.Errorf("应返回 ErrTerminalState，实际 %v", err)
	}

	// 状态与版本都不能被改动
	if run.State != EvolutionStateCompleted {
		t.Errorf("终态不应被改动，实际 %s", run.State)
	}
	if run.Version != 0 {
		t.Errorf("失败迁移不应递增版本，实际 %d", run.Version)
	}
}

// TestEvolutionRun_InvalidEdgeRejected 验证非法边被拒，且错误类型区别于终态。
func TestEvolutionRun_InvalidEdgeRejected(t *testing.T) {
	m := statemachine.New()
	run := &EvolutionRun{ID: "evo_1", State: EvolutionStatePaused}

	_, err := run.TransitionTo(m, EvolutionStateCompleted,
		statemachine.Actor{Kind: statemachine.ActorSystem},
		statemachine.EventNormal)
	if err == nil {
		t.Fatal("PAUSED → COMPLETED 应被拒绝")
	}
	if errors.Is(err, statemachine.ErrTerminalState) {
		t.Error("这是非法边而非终态拒绝，两者语义不同，运维处置方式不同")
	}
	if !errors.Is(err, statemachine.ErrIllegalTransition) {
		t.Errorf("应返回 ErrIllegalTransition，实际 %v", err)
	}
}

// ============================================================
// 幂等键：当前实现是错的，必须修
// ============================================================

// TestIdempotencyKey_UsesEntityIDAndSeq 验证幂等键包含实体 ID 与递增序号。
//
// 当前实现 `IdempotencyKey(entityType, from+"->"+to, 0)` 有两个致命问题：
//
//	① 第二个参数应该是 entityID，实际塞的是状态迁移边 "INIT->RUNNING"
//	② seq 恒为 0
//
// 后果：同一个 run 从 INIT 到 RUNNING 只可能有一次（这没问题），
// 但两个**不同**的 run 做相同迁移，会得到完全相同的幂等键 ——
// 存储层据此判重，会把第二个 run 的正常迁移当成重复消息丢弃。
//
// 更隐蔽的是：RUNNING→PAUSED→RUNNING→PAUSED 循环里，
// 每次迁移的键都一样（from->to 相同、seq 都是 0），
// 第二次暂停会被当成「已处理过」而静默丢弃。
func TestIdempotencyKey_UsesEntityIDAndSeq(t *testing.T) {
	// 不同实体、相同迁移边 → 键必须不同
	k1 := statemachine.IdempotencyKey("evolution_run", "evo_1", 1)
	k2 := statemachine.IdempotencyKey("evolution_run", "evo_2", 1)
	if k1 == k2 {
		t.Error("不同实体 ID 的幂等键必须不同，否则跨实体误判重复")
	}

	// 同一实体、不同序号 → 键必须不同
	k3 := statemachine.IdempotencyKey("evolution_run", "evo_1", 2)
	if k1 == k3 {
		t.Error("同一实体的不同序号必须产生不同键，否则重复迁移被静默丢弃")
	}

	// 相同三元组 → 键必须相同（这才是幂等的基础）
	if k1 != statemachine.IdempotencyKey("evolution_run", "evo_1", 1) {
		t.Error("相同三元组必须产生相同键")
	}
}

// TestTransitionRecord_SeqLeftToStore 验证判定阶段不填最终幂等键。
//
// 为什么：seq 必须由存储层在事务内分配（保证 (entity, id) 内严格单调）。
// 判定层若自己填个 0，存储层就失去了「这次是第几次迁移」的信息。
func TestTransitionRecord_SeqLeftToStore(t *testing.T) {
	m := statemachine.New()
	rec, err := m.TransitionWithEvent(
		statemachine.EntityEvolutionRun, "evo_1", "INIT", "RUNNING",
		statemachine.Actor{Kind: statemachine.ActorSystem},
		statemachine.EventNormal,
	)
	if err != nil {
		t.Fatalf("迁移应成功：%v", err)
	}

	if rec.EntityID != "evo_1" {
		t.Errorf("记录必须带实体 ID，实际 %q", rec.EntityID)
	}
	// 判定阶段 Seq 应为 0（由存储层填）
	if rec.Seq != 0 {
		t.Errorf("判定阶段不应分配 Seq，实际 %d", rec.Seq)
	}
	// 判定阶段不能给出「看起来像最终值」的幂等键
	if rec.IdempotencyKey != "" {
		t.Errorf("判定阶段不应生成幂等键（应由存储层按真实 seq 生成），实际 %q", rec.IdempotencyKey)
	}
}
