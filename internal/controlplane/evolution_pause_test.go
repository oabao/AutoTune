package controlplane

import (
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/statemachine"
)

// ============================================================
// PR-4.3：PAUSE / RESUME 与检查点扩展
//
// 暂停在业务上听起来是「先停下，等会儿继续」，
// 但它牵扯三件容易做错的事：
//
//	① 预算：预占要不要释放？
//	② 状态：从哪个状态暂停的？恢复时回哪？
//	③ 权限：谁能恢复？
//
// 这三件事任一处理错，后果都比「暂停功能不好用」严重得多。
// ============================================================

// TestPause_PreservesProgress 验证暂停保留全部运行进度。
//
// 暂停不是回滚，也不是新任务。丢掉进度的话，
// 「暂停 → 恢复」等价于「取消 → 重跑」，前面花的钱全白费。
func TestPause_PreservesProgress(t *testing.T) {
	m := statemachine.New()
	run := &EvolutionRun{
		ID:                       "evo_1",
		State:                    EvolutionStateRunning,
		CurrentGroupNo:           7,
		CurrentGroupID:           "grp_7",
		ConsecutiveNoImprovement: 2,
		BestCandidateID:          "cand_best",
		TaskBudget:               NewBudgetPool("task", "task", BudgetVector{Experiments: 100}),
	}

	if err := run.Pause(m, statemachine.Actor{Kind: statemachine.ActorUser, ID: "u1", Note: "手工暂停"}); err != nil {
		t.Fatalf("暂停失败：%v", err)
	}

	if run.State != EvolutionStatePaused {
		t.Errorf("状态应为 PAUSED，实际 %s", run.State)
	}
	// 进度必须全部保留
	if run.CurrentGroupNo != 7 {
		t.Errorf("组号应保留 7，实际 %d", run.CurrentGroupNo)
	}
	if run.CurrentGroupID != "grp_7" {
		t.Errorf("组 ID 应保留 grp_7，实际 %q", run.CurrentGroupID)
	}
	if run.ConsecutiveNoImprovement != 2 {
		t.Errorf("连续无改进计数应保留 2，实际 %d", run.ConsecutiveNoImprovement)
	}
	if run.BestCandidateID != "cand_best" {
		t.Errorf("最优候选应保留 cand_best，实际 %q", run.BestCandidateID)
	}
	// 恢复目标必须记下
	if run.PausedFromState != EvolutionStateRunning {
		t.Errorf("paused_from_state 应为 RUNNING，实际 %s", run.PausedFromState)
	}
	if run.PausedAt.IsZero() {
		t.Error("必须记录暂停时间")
	}
	if run.PausedBy.Kind != statemachine.ActorUser {
		t.Errorf("必须记录暂停发起方，实际 %s", run.PausedBy.Kind)
	}
}

// TestPause_OnlyFromRunning 验证只有运行中能暂停。
//
// INIT 还没跑，暂停没有意义（没有进度可保留）；
// 终态已经结束，暂停更是无意义 —— 允许的话会「复活」一个已结束的任务。
func TestPause_OnlyFromRunning(t *testing.T) {
	m := statemachine.New()
	for _, from := range []EvolutionState{
		EvolutionStateInit,
		EvolutionStatePaused,
		EvolutionStateCompleted,
		EvolutionStateBlocked,
		EvolutionStateCancelled,
	} {
		run := &EvolutionRun{ID: "evo_1", State: from}
		err := run.Pause(m, statemachine.Actor{Kind: statemachine.ActorUser, ID: "u1"})
		if err == nil {
			t.Errorf("从 %s 暂停应被拒绝", from)
		}
		if run.State != from {
			t.Errorf("拒绝后状态不应改变（期望 %s，实际 %s）", from, run.State)
		}
		// 断言错误信息指出「状态不对」，而不是「迁移非法」。
		//
		// 这两者对运维的意义不同：
		//   状态不对  → 用户点错了按钮 / 页面状态过期，刷新一下就行
		//   迁移非法  → 状态机规则有问题，要改代码
		// 只断言 err != nil 的话，删掉前置检查时仍会被迁移表拦成
		// 「非法迁移」，测试照样通过 —— 运维就会去查状态机规则。
		if !strings.Contains(err.Error(), "只有运行中可以暂停") {
			t.Errorf("从 %s 暂停的错误应说明状态不对，实际 %q", from, err.Error())
		}
	}
}

// TestPause_FreezesBudget 验证暂停冻结预算，禁止新预占。
//
// 为什么不释放预占：
//
//	释放 = 这笔钱回到池子里，别的组可以拿走。
//	但暂停是要恢复的 —— 恢复时按原计划继续跑，
//	而额度已经被别人拿走了，恢复后直接「预算不足」失败。
//
//	暂停期间真正的风险是「预算在无人监督时被花掉」，
//	冻结正是防这个：保留预占，但禁止新增。
func TestPause_FreezesBudget(t *testing.T) {
	m := statemachine.New()
	run := &EvolutionRun{
		ID:         "evo_1",
		State:      EvolutionStateRunning,
		TaskBudget: NewBudgetPool("task", "task", BudgetVector{Experiments: 10}),
	}
	// 先预占 3，模拟运行中的占用
	if _, err := run.TaskBudget.Reserve(BudgetVector{Experiments: 3}); err != nil {
		t.Fatalf("预占失败：%v", err)
	}

	if err := run.Pause(m, statemachine.Actor{Kind: statemachine.ActorUser, ID: "u1"}); err != nil {
		t.Fatalf("暂停失败：%v", err)
	}

	// 预占必须保留（不能被释放回池子）
	if got := run.TaskBudget.Usage().ExperimentsReserved; got != 3 {
		t.Errorf("暂停后预占应保留 3，实际 %d（释放了的话恢复时额度已被别人拿走）", got)
	}

	// 禁止新预占
	if _, err := run.TaskBudget.Reserve(BudgetVector{Experiments: 1}); err == nil {
		t.Error("冻结期间不应允许预占")
	}
	// 禁止分配子池
	if _, err := run.TaskBudget.AllocateChild("g2", BudgetVector{Experiments: 1}); err == nil {
		t.Error("冻结期间不应允许分配子池")
	}

	// 已预占的仍可释放（消费完成要能记账）
	if run.TaskBudget.IsFrozen() != true {
		t.Error("预算池应处于冻结状态")
	}
}

// TestResume_RequiresUserActor 验证人工暂停只能人工恢复。
//
// 若允许 Scheduler 自动恢复，那么「人工暂停」形同虚设：
// 调度器下一轮扫到 PENDING 任务就把它拉起来了。
// 用户暂停通常是因为发现问题要介入，被自动恢复等于没暂停。
func TestResume_RequiresUserActor(t *testing.T) {
	m := statemachine.New()
	run := runningPausedRun(t, m)

	// 系统/调度器/评价器都不能恢复
	for _, kind := range []statemachine.ActorKind{
		statemachine.ActorSystem,
		statemachine.ActorScheduler,
		statemachine.ActorEvaluator,
	} {
		err := run.Resume(m, statemachine.Actor{Kind: kind, ID: "auto"}, nil)
		if err == nil {
			t.Errorf("%s 不应能恢复人工暂停", kind)
		}
		if run.State != EvolutionStatePaused {
			t.Errorf("被拒后状态不应改变，实际 %s", run.State)
		}
	}

	// 用户恢复成功
	if err := run.Resume(m, statemachine.Actor{Kind: statemachine.ActorUser, ID: "u1"}, nil); err != nil {
		t.Fatalf("用户恢复应成功：%v", err)
	}
	if run.State != EvolutionStateRunning {
		t.Errorf("恢复后应回到 RUNNING，实际 %s", run.State)
	}
	// 解冻
	if run.TaskBudget.IsFrozen() {
		t.Error("恢复后预算池应解冻")
	}
	// 清理暂停标记
	if run.PausedFromState != "" {
		t.Errorf("恢复后 paused_from_state 应清空，实际 %s", run.PausedFromState)
	}
}

// TestResume_ChecksHashOnResume 验证恢复也要校验三方 hash。
//
// 「只有崩溃恢复才校验」是错的：暂停可能持续数小时甚至数天，
// 期间环境重装、依赖升级、数据集被替换都可能发生。
// 不校验就继续，等于拿新前提解释旧结果 ——
// 那个「当前最优」可能在新环境下根本不成立。
func TestResume_ChecksHashOnResume(t *testing.T) {
	m := statemachine.New()
	run := runningPausedRun(t, m)

	// 恢复时期望 hash 与暂停时不同（模拟期间环境变了）
	exp := &RestoreExpectation{
		ContractHash:       run.Snapshot().ContractHash,
		EnvironmentHash:    "sha256:changed", // 变了
		DatasetVersionHash: run.Snapshot().DatasetVersionHash,
	}

	err := run.Resume(m, statemachine.Actor{Kind: statemachine.ActorUser, ID: "u1"}, exp)
	if err == nil {
		t.Fatal("hash 不一致时不应允许恢复")
	}
	if !strings.Contains(err.Error(), "环境") {
		t.Errorf("错误应指出是环境变了，实际 %q", err.Error())
	}
	// 状态不能变
	if run.State != EvolutionStatePaused {
		t.Errorf("校验失败后应停在 PAUSED，实际 %s", run.State)
	}
}

// TestResume_WithoutExpectationSkipsCheck 验证不传期望时不校验。
//
// 这是一个刻意的宽松点：同进程内「暂停后立刻恢复」没必要校验
// （什么也没变），强制要求会让调用方为了过校验而伪造 hash ——
// 那比不传更危险。
func TestResume_WithoutExpectationSkipsCheck(t *testing.T) {
	m := statemachine.New()
	run := runningPausedRun(t, m)

	if err := run.Resume(m, statemachine.Actor{Kind: statemachine.ActorUser, ID: "u1"}, nil); err != nil {
		t.Fatalf("不传期望时应允许恢复：%v", err)
	}
}

// TestCheckpoint_CarriesPauseInfo 验证检查点保存暂停信息。
//
// 不保存 paused_from_state 的话，重启后不知道该恢复到哪个状态 ——
// 只能猜「大概是 RUNNING 吧」，而如果原本是从别的路径进来的就错了。
func TestCheckpoint_CarriesPauseInfo(t *testing.T) {
	m := statemachine.New()
	run := runningPausedRun(t, m)

	cp := run.Snapshot()
	if cp.State != EvolutionStatePaused {
		t.Errorf("检查点状态应为 PAUSED，实际 %s", cp.State)
	}
	if cp.PausedFromState != EvolutionStateRunning {
		t.Errorf("检查点应记 paused_from_state，实际 %s", cp.PausedFromState)
	}
	if cp.PausedAt.IsZero() {
		t.Error("检查点应记暂停时间")
	}
	if cp.PausedBy.Kind != statemachine.ActorUser {
		t.Errorf("检查点应记暂停发起方，实际 %s", cp.PausedBy.Kind)
	}
}

// TestRestoreChecked_PausedWithMismatchGoesBlocked 验证暂停检查点 hash 不一致时进 BLOCKED。
//
// 不是「拒绝恢复继续停在 PAUSED」：PAUSED 是可恢复状态，
// 停在 PAUSED 会让运维反复尝试恢复，而每次都会失败。
// 进 BLOCKED 才明确表达「这个任务的前提已经不可信了」。
func TestRestoreChecked_PausedWithMismatchGoesBlocked(t *testing.T) {
	cp := EvolutionCheckpoint{
		EvolutionRunID:     "evo_1",
		State:              EvolutionStatePaused,
		PausedFromState:    EvolutionStateRunning,
		ContractHash:       "sha256:c1",
		EnvironmentHash:    "sha256:e1",
		DatasetVersionHash: "sha256:d1",
	}

	run := &EvolutionRun{ID: "evo_1", State: EvolutionStatePaused}
	exp := &RestoreExpectation{
		ContractHash:       "sha256:c1",
		EnvironmentHash:    "sha256:e2", // 不一致
		DatasetVersionHash: "sha256:d1",
	}

	err := run.RestoreChecked(cp, exp)
	if err == nil {
		t.Fatal("hash 不一致应拒绝")
	}
	if run.State != EvolutionStateBlocked {
		t.Errorf("暂停检查点 hash 不一致应进 BLOCKED，实际 %s", run.State)
	}
	if run.StopReason != StopReasonContractInvalid {
		t.Errorf("终止原因应为契约无效，实际 %s", run.StopReason)
	}
}

// runningPausedRun 构造一个「运行中被人工暂停」的任务。
func runningPausedRun(t *testing.T, m *statemachine.Machine) *EvolutionRun {
	t.Helper()
	run := &EvolutionRun{
		ID:                       "evo_1",
		State:                    EvolutionStateRunning,
		CurrentGroupNo:           3,
		CurrentGroupID:           "grp_3",
		ConsecutiveNoImprovement: 1,
		BestCandidateID:          "cand_1",
		TaskBudget:               NewBudgetPool("task", "task", BudgetVector{Experiments: 50}),
	}
	// 补齐 hash，模拟真实运行的上下文
	run.ContractHash = "sha256:c1"
	run.EnvironmentHash = "sha256:e1"
	run.DatasetVersionHash = "sha256:d1"
	run.UpdatedAt = time.Now()

	if err := run.Pause(m, statemachine.Actor{Kind: statemachine.ActorUser, ID: "u1"}); err != nil {
		t.Fatalf("构造暂停状态失败：%v", err)
	}
	return run
}
