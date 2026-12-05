package controlplane

import (
	"strings"
	"testing"

	"rsi-platform/internal/statemachine"
)

// 本文件是 ①-B（程序进化控制入口）状态与模型的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §1、§12
//
// 设计文档对 ①-B 只有一句话：「循环调度 · 不重走 ①-A」。
// 这不足以实现 —— 没有节点、没有状态枚举、没有持久化模型。
//
// 若就这么写一段 for 循环，② 会发现「组级结束」和「全局终止」没有边界，
// 于是自行实现全局终止，进而与预算、恢复、状态机全部冲突。
//
// 所以 ①-B 必须是 **6 个控制节点 + 任务级状态机**：
//
//	INIT_OR_RESUME         → 初始化或从检查点恢复
//	PREFLIGHT              → 契约/能力/预算的最终校验
//	ALLOCATE_BUDGET        → 为本组分配预算
//	DISPATCH_HYPOTHESIS    → 调用 ② 创建一组假设
//	CONSUME_GROUP_DECISION → 接收组级决策，判定是否继续
//	FINALIZE               → 释放预算、写终态

// TestEvolutionRun_RequiresFrozenContract 验证没有已冻结的契约就不能创建进化任务。
//
// ①-B 的一切都建立在「契约已冻结」这个前提上：
// 环境/依赖/数据/能力都被固定，后续实验才有可比性。
// 允许在未冻结时创建，等于承认「前提可以边跑边改」。
func TestEvolutionRun_RequiresFrozenContract(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r) // 到节点 21，未冻结

	status, err := r.Step(AccessNodeEnterEvolution, &EnterEvolutionInput{})
	if err == nil {
		t.Fatal("未冻结契约时不应进入进化")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}
}

// TestEvolutionRun_CreatedAfterEntry 验证节点 24 后能创建 EvolutionRun。
func TestEvolutionRun_CreatedAfterEntry(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode24(t, r)

	run := NewEvolutionRunFrom(ctxVal(t, r))
	if run == nil {
		t.Fatal("应能从已进入进化的上下文创建 EvolutionRun")
	}
	if run.ContractHash == "" {
		t.Error("EvolutionRun 必须绑定契约 hash")
	}
	if run.EnvironmentHash == "" {
		t.Error("EvolutionRun 必须绑定环境指纹")
	}
	if run.DatasetVersionHash == "" {
		t.Error("EvolutionRun 必须绑定数据版本")
	}
	if run.State != EvolutionStateInit {
		t.Errorf("初始状态应为 %s，实际 %s", EvolutionStateInit, run.State)
	}
}

// TestEvolutionRun_OnlyOnePerAccessRun 验证同一 AccessRun 只能创建一个 EvolutionRun。
//
// ①-A 只跑一次，契约冻结后不重跑。
// 允许一个 AccessRun 创建多个 EvolutionRun，
// 等于让两份调度并行消耗同一个契约下的预算，账会乱。
func TestEvolutionRun_OnlyOnePerAccessRun(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode24(t, r)

	reg := NewEvolutionRunRegistry()
	first, err := reg.CreateFrom(ctxVal(t, r))
	if err != nil {
		t.Fatalf("首次创建应成功：%v", err)
	}

	_, err = reg.CreateFrom(ctxVal(t, r))
	if err == nil {
		t.Fatal("同一 AccessRun 不应创建第二个 EvolutionRun")
	}
	if !strings.Contains(err.Error(), "已存在") {
		t.Errorf("错误信息应说明已存在，实际 %q", err.Error())
	}

	// 再次取到的是同一个
	if got, ok := reg.GetByAccessRun(first.AccessRunID); !ok || got.ID != first.ID {
		t.Error("应按 AccessRunID 取回同一个 EvolutionRun")
	}
}


// sysActor 是系统发起的迁移。
func sysActor() statemachine.Actor {
	return statemachine.Actor{Kind: statemachine.ActorSystem, ID: "ctrl"}
}

// TestEvolutionRun_TerminalStateImmutable 验证终态不可迁移。
//
// 终态后若还能改状态，预算会被重复释放、
// 已完成的决策会被覆盖，审计链彻底失效。
func TestEvolutionRun_TerminalStateImmutable(t *testing.T) {
	run := &EvolutionRun{State: EvolutionStateCompleted}

	if _, err := run.TransitionTo(statemachine.New(), EvolutionStateRunning, sysActor(), statemachine.EventNormal); err == nil {
		t.Fatal("终态不应迁移到运行态")
	}

	for _, s := range []EvolutionState{
		EvolutionStateInit, EvolutionStateRunning,
		EvolutionStatePaused, EvolutionStateCancelled,
	} {
		if _, err := run.TransitionTo(statemachine.New(), s, sysActor(), statemachine.EventNormal); err == nil {
			t.Errorf("终态 %s 不应迁移到 %s", EvolutionStateCompleted, s)
		}
	}
}

// TestEvolutionRun_LegalTransitions 验证合法状态迁移。
func TestEvolutionRun_LegalTransitions(t *testing.T) {
	cases := []struct {
		from EvolutionState
		to   EvolutionState
		ok   bool
	}{
		{EvolutionStateInit, EvolutionStateRunning, true},
		{EvolutionStateRunning, EvolutionStatePaused, true},
		{EvolutionStatePaused, EvolutionStateRunning, true},
		{EvolutionStateRunning, EvolutionStateCompleted, true},
		{EvolutionStateRunning, EvolutionStateBlocked, true},
		{EvolutionStateRunning, EvolutionStateCancelled, true},
		{EvolutionStatePaused, EvolutionStateCancelled, true},
		// 非终态直接跳到 Init 是错的：会丢掉已完成的工作
		{EvolutionStateRunning, EvolutionStateInit, false},
		// 未运行不能直接完成
		{EvolutionStateInit, EvolutionStateCompleted, false},
	}

	for _, c := range cases {
		run := &EvolutionRun{State: c.from}
		_, err := run.TransitionTo(statemachine.New(), c.to, sysActor(), statemachine.EventNormal)
		if c.ok && err != nil {
			t.Errorf("%s → %s 应允许，实际报错：%v", c.from, c.to, err)
		}
		if !c.ok && err == nil {
			t.Errorf("%s → %s 应被拒绝", c.from, c.to)
		}
	}
}

// TestEvolutionRun_StopReasonPriority 验证终止原因优先级。
//
// codex 定案，我认同：即使同时达到目标，只要发生契约不一致或回滚失败，
// 也不能进入成功终态。
//
// 理由：契约不一致意味着实验前提已经不可信，
// 此时报「达到目标」是在用一个不可信的数字宣布成功。
func TestEvolutionRun_StopReasonPriority(t *testing.T) {
	// 目标达成 + 契约不一致 → 契约不一致优先
	got := ResolveStopReason(StopInput{
		TargetReached:          true,
		ContractMismatch:       true,
		RollbackFailed:         false,
		CancelRequested:        false,
		BudgetExhausted:        false,
		NoImprovementLimitHit:  false,
	})
	if got != StopReasonContractInvalid {
		t.Errorf("契约不一致应优先于目标达成，实际 %s", got)
	}

	// 回滚失败 + 取消 → 回滚失败优先
	got = ResolveStopReason(StopInput{
		RollbackFailed:  true,
		CancelRequested: true,
	})
	if got != StopReasonRollbackFailed {
		t.Errorf("回滚失败应优先于取消，实际 %s", got)
	}

	// 仅目标达成
	got = ResolveStopReason(StopInput{TargetReached: true})
	if got != StopReasonTargetReached {
		t.Errorf("应为目标达成，实际 %s", got)
	}

	// 预算耗尽
	got = ResolveStopReason(StopInput{BudgetExhausted: true})
	if got != StopReasonBudgetExhausted {
		t.Errorf("应为预算耗尽，实际 %s", got)
	}

	// 连续无改进
	got = ResolveStopReason(StopInput{NoImprovementLimitHit: true})
	if got != StopReasonNoImprovement {
		t.Errorf("应为连续无改进，实际 %s", got)
	}

	// 无任何终止条件
	got = ResolveStopReason(StopInput{})
	if got != StopReasonNone {
		t.Errorf("无终止条件时应返回空，实际 %s", got)
	}
}

// TestEvolutionRun_CheckpointRoundTrip 验证检查点保存与恢复。
func TestEvolutionRun_CheckpointRoundTrip(t *testing.T) {
	run := &EvolutionRun{
		ID:              "evo_1",
		AccessRunID:     "run_1",
		ContractHash:    "sha256:ctr",
		State:           EvolutionStateRunning,
		CurrentGroupNo:  3,
		CurrentGroupID:  "grp_3",
		ConsecutiveNoImprovement: 2,
	}

	cp := run.Snapshot()
	if cp.EvolutionRunID != "evo_1" {
		t.Error("检查点应记录 run ID")
	}
	if cp.GroupNo != 3 {
		t.Error("检查点应记录当前组号")
	}

	restored := &EvolutionRun{}
	restored.Restore(cp)
	if restored.CurrentGroupNo != 3 {
		t.Errorf("恢复后组号应为 3，实际 %d", restored.CurrentGroupNo)
	}
	if restored.ConsecutiveNoImprovement != 2 {
		t.Errorf("恢复后连续无改进计数应为 2，实际 %d", restored.ConsecutiveNoImprovement)
	}
}

// TestEvolutionRun_CheckpointRejectsHashMismatch 验证恢复时校验三方 hash。
//
// 恢复的场景是「进程重启后继续」。但重启期间
// 底层数据可能已经变了（环境重装、依赖升级、数据集被替换）。
// 不做校验就继续，等于拿新前提去解释旧结果。
func TestEvolutionRun_CheckpointRejectsHashMismatch(t *testing.T) {
	run := &EvolutionRun{
		ID: "evo_1", AccessRunID: "run_1",
		ContractHash: "sha256:ctr", EnvironmentHash: "sha256:env",
		DatasetVersionHash: "sha256:data",
		State:              EvolutionStateRunning,
	}
	cp := run.Snapshot()

	// 环境变了
	restored := &EvolutionRun{}
	err := restored.RestoreChecked(cp, &RestoreExpectation{
		ContractHash:       "sha256:ctr",
		EnvironmentHash:    "sha256:CHANGED",
		DatasetVersionHash: "sha256:data",
	})
	if err == nil {
		t.Fatal("环境 hash 不一致应拒绝恢复")
	}

	// 契约变了
	restored2 := &EvolutionRun{}
	err = restored2.RestoreChecked(cp, &RestoreExpectation{
		ContractHash:       "sha256:CHANGED",
		EnvironmentHash:    "sha256:env",
		DatasetVersionHash: "sha256:data",
	})
	if err == nil {
		t.Fatal("契约 hash 不一致应拒绝恢复")
	}

	// 全一致才允许
	restored3 := &EvolutionRun{}
	err = restored3.RestoreChecked(cp, &RestoreExpectation{
		ContractHash:       "sha256:ctr",
		EnvironmentHash:    "sha256:env",
		DatasetVersionHash: "sha256:data",
	})
	if err != nil {
		t.Fatalf("三方一致应允许恢复：%v", err)
	}
	if restored3.State != EvolutionStateRunning {
		t.Errorf("恢复后状态应为 RUNNING，实际 %s", restored3.State)
	}
}

// TestEvolutionRun_NeverTouchesAccessNodes 验证 ①-B 不会重跑 ①-A。
//
// 这是设计文档的硬约束：「①-A 只跑一次，契约冻结后不重跑」。
// 重跑会重新探测环境/依赖，得到一份与已冻结契约不同的前提。
func TestEvolutionRun_NeverTouchesAccessNodes(t *testing.T) {
	run := NewEvolutionRunFrom(AccessContext{
		FrozenContract: &FrozenContract{ContractHash: "sha256:ctr"},
		EvolutionEntry: &EvolutionEntry{
			EntryID:  "evo_1",
			Baseline: &BaselineSnapshot{BaselineID: "base_1", Confirmed: true},
		},
	})
	if run == nil {
		t.Fatal("应能创建")
	}

	// EvolutionRun 不持有任何 AccessNode 执行器
	// （编译期保证：类型里没有该字段）。
	//
	// 运行期保证：①-B 的节点列表里不含任何 AccessNodeID。
	for _, n := range EvolutionControlNodeOrder() {
		if strings.HasPrefix(string(n), "REGISTER_") ||
			strings.HasPrefix(string(n), "DISCOVER_") ||
			strings.HasPrefix(string(n), "VERIFY_") ||
			strings.HasPrefix(string(n), "FILL_") ||
			strings.HasPrefix(string(n), "CREATE_") ||
			strings.HasPrefix(string(n), "BIND_") ||
			strings.HasPrefix(string(n), "FREEZE_") ||
			strings.HasPrefix(string(n), "COLLECT_") {
			t.Errorf("①-B 节点 %s 看起来像 ①-A 节点，不应出现在控制入口中", n)
		}
	}
}

// TestEvolutionControlNodeOrder_FixedSequence 验证 6 个控制节点顺序固定。
func TestEvolutionControlNodeOrder_FixedSequence(t *testing.T) {
	want := []EvolutionControlNode{
		NodeInitOrResume,
		NodePreflight,
		NodeAllocateBudget,
		NodeDispatchHypothesis,
		NodeConsumeGroupDecision,
		NodeFinalize,
	}
	got := EvolutionControlNodeOrder()
	if len(got) != len(want) {
		t.Fatalf("应为 %d 个控制节点，实际 %d", len(want), len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 个应为 %s，实际 %s", i+1, want[i], got[i])
		}
	}
}

// ============================================================
// 测试辅助
// ============================================================

// ctxVal 取上下文值（Context() 返回 Value，不能取地址）。
func ctxVal(t *testing.T, r *accessRun) AccessContext {
	t.Helper()
	return r.Context()
}

// runToNode24 跑到节点 24 完成（已进入进化）。
func runToNode24(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode23(t, r)
	if _, err := r.Step(AccessNodeEnterEvolution, &EnterEvolutionInput{}); err != nil {
		t.Fatalf("节点 24 执行失败：%v", err)
	}
}

// TestEvolutionRun_EntryCarriesContractID 验证 EvolutionRun 关联到具体契约。
func TestEvolutionRun_EntryCarriesContractID(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode24(t, r)

	run := NewEvolutionRunFrom(ctxVal(t, r))
	if run.ContractID == "" {
		t.Error("EvolutionRun 必须关联 ContractID：否则无法追溯用的是哪份冻结契约")
	}
	if run.BaselineID == "" {
		t.Error("EvolutionRun 必须关联 BaselineID")
	}
	if run.CreatedAt.IsZero() {
		t.Error("应记录创建时间")
	}
}

// TestEvolutionRun_RequiresBaseline 验证缺基线时拒绝创建。
//
// 没有基线就没有「比较的起点」，
// 后续判定「候选是否改进」无从谈起 ——
// 一个没有起点的优化任务，跑出来的数字只能内部互相比较，
// 无法回答「比原来快了多少」。
func TestEvolutionRun_RequiresBaseline(t *testing.T) {
	run := NewEvolutionRunFrom(AccessContext{
		FrozenContract: &FrozenContract{ContractHash: "sha256:ctr"},
		EvolutionEntry: &EvolutionEntry{
			EntryID: "evo_1",
			// Baseline 为 nil
		},
	})
	if run != nil {
		t.Error("缺基线时不应创建 EvolutionRun")
	}

	// 注册表路径同样拒绝
	reg := NewEvolutionRunRegistry()
	if _, err := reg.CreateFrom(AccessContext{
		FrozenContract: &FrozenContract{ContractHash: "sha256:ctr"},
		EvolutionEntry: &EvolutionEntry{EntryID: "evo_1"},
	}); err == nil {
		t.Error("注册表也应拒绝缺基线的创建请求")
	}
}
