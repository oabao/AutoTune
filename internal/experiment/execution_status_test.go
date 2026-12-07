package experiment

import (
	"strings"
	"testing"
)

// 本文件测试 ④ 的执行状态机：18 态、迁移表、以及「回滚失败」这条新分支。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §2.1
//
// 从 17 态变为 18 态的算式：
//
//	17 现有 − WAITING_APPROVAL + INFRASTRUCTURE_INVALID + ROLLBACK_FAILED = 18
//
// 移除 WAITING_APPROVAL 的理由：审批属于 ③ 评价/晋级层，
// 不属于实验执行层。执行层不知道「要不要人工批」这件事。

// ============================================================
// 1. 状态全集恰好 18 个，且名字与语义一一对应
// ============================================================

// TestExperimentStatusCountIs18 钉住状态总数。
//
// 为什么这条必须有：状态数变化意味着迁移表、投影表、
// 落库枚举全都要跟着改。少一个/多一个都是契约变更，
// 不能被无声地夹带进某个功能 PR。
func TestExperimentStatusCountIs18(t *testing.T) {
	all := AllExperimentStatuses()
	if len(all) != 18 {
		t.Fatalf("实验状态应为 18 个，实际 %d: %v", len(all), all)
	}
	seen := map[ExperimentStatus]bool{}
	for _, s := range all {
		if s == "" {
			t.Fatal("存在空状态")
		}
		if seen[s] {
			t.Fatalf("状态重复: %s", s)
		}
		seen[s] = true
	}
}

// TestWaitingApprovalRemovedFromExecution 验证审批态已从执行状态机移除。
//
// 保留的话会造成一个真实的错账：执行层停在 WAITING_APPROVAL 时，
// ④ 不知道自己在等什么（它没有审批能力），
// 而 ③ 的投影又会把它当 RUNNING —— 于是一个永远不会推进的实验
// 在控制面上看起来一直在跑。
func TestWaitingApprovalRemovedFromExecution(t *testing.T) {
	for _, s := range AllExperimentStatuses() {
		if strings.Contains(string(s), "APPROVAL") {
			t.Fatalf("执行状态机里仍有审批态 %s：审批属于 ③，执行层不该知道", s)
		}
	}
}

// TestNewInfraAndRollbackStatusesExist 验证两个新状态存在且取值稳定。
//
// 取值是落库列内容，改了就是数据不兼容。
func TestNewInfraAndRollbackStatusesExist(t *testing.T) {
	if ExperimentInfrastructureInvalid != "INFRASTRUCTURE_INVALID" {
		t.Fatalf("INFRASTRUCTURE_INVALID 取值变了: %q", ExperimentInfrastructureInvalid)
	}
	if ExperimentRollbackFailed != "ROLLBACK_FAILED" {
		t.Fatalf("ROLLBACK_FAILED 取值变了: %q", ExperimentRollbackFailed)
	}
}

// ============================================================
// 2. 迁移合法性
// ============================================================

// TestRollbackFailedIsReachableFromAllRunningStates 验证「运行中」的
// 任何阶段都可能在清理时回滚失败。
//
// 只能从 BENCHMARKING 进入 ROLLBACK_FAILED 的实现会漏掉真实情况：
// 回滚发生在收尾阶段，而收尾可以在任意阶段之后触发
// （构建失败要回滚、启动失败要回滚、指标采集中途失败也要回滚）。
func TestRollbackFailedIsReachableFromAllRunningStates(t *testing.T) {
	// 这些是「已经动过环境」的中间态，都可能需要回滚
	runningStates := []ExperimentStatus{
		ExperimentPreparing, ExperimentBuilding, ExperimentTesting,
		ExperimentWarmingUp, ExperimentBenchmarking,
		ExperimentCollecting, ExperimentAggregating,
	}
	for _, from := range runningStates {
		if !CanTransition(from, ExperimentRollbackFailed) {
			t.Fatalf("%s → ROLLBACK_FAILED 不可达：回滚发生在收尾，收尾可在任意阶段后触发", from)
		}
	}
}

// TestRollbackFailedIsTerminal 验证 ROLLBACK_FAILED 是终态。
//
// 允许从它继续推进的话，一个「环境未恢复」的实验会带着
// 脏状态继续往下跑 —— 而后续每一步的数字都不可信。
func TestRollbackFailedIsTerminal(t *testing.T) {
	for _, to := range AllExperimentStatuses() {
		if CanTransition(ExperimentRollbackFailed, to) {
			t.Fatalf("ROLLBACK_FAILED → %s 被允许：脏环境不得继续推进", to)
		}
	}
}

// TestInfraInvalidIsTerminal 验证 INFRASTRUCTURE_INVALID 是终态。
func TestInfraInvalidIsTerminal(t *testing.T) {
	for _, to := range AllExperimentStatuses() {
		if CanTransition(ExperimentInfrastructureInvalid, to) {
			t.Fatalf("INFRASTRUCTURE_INVALID → %s 被允许", to)
		}
	}
}

// TestCompletedNotReachableWithoutBenchmark 验证没跑过基准就不可能完成。
//
// 「CREATED → COMPLETED」若可达，一个根本没执行的实验会被记为完成，
// 而 ③ 侧会去取它的指标 —— 取出空集合，判 INCONCLUSIVE，
// 看起来是「证据不足」，实际是「什么都没做」。
func TestCompletedNotReachableWithoutBenchmark(t *testing.T) {
	if CanTransition(ExperimentCreated, ExperimentCompleted) {
		t.Fatal("CREATED → COMPLETED 被允许：未执行的实验不得记为完成")
	}
	if !CanTransition(ExperimentAggregating, ExperimentCompleted) {
		t.Fatal("AGGREGATING → COMPLETED 必须可达")
	}
}

// TestTerminalStatesHaveNoOutgoing 验证四个既有终态都无出边。
func TestTerminalStatesHaveNoOutgoing(t *testing.T) {
	terminals := []ExperimentStatus{
		ExperimentCompleted, ExperimentFailed, ExperimentCancelled,
		ExperimentTimeout, ExperimentResourceExceeded,
		ExperimentEnvironmentInvalid, ExperimentInfrastructureInvalid,
		ExperimentRollbackFailed,
	}
	for _, from := range terminals {
		for _, to := range AllExperimentStatuses() {
			if CanTransition(from, to) {
				t.Fatalf("终态 %s 有出边 → %s", from, to)
			}
		}
	}
}

// ============================================================
// 3. 语义说明必须齐全（供落库对账与界面展示）
// ============================================================

// TestEveryStatusHasSemanticNote 验证每个状态都有中文语义说明。
//
// 只存枚举值时，运维看到 ROLLBACK_FAILED 不知道该怎么处理 ——
// 而它和 FAILED 的处置完全不同（前者要隔离 Worker、人工确认环境）。
func TestEveryStatusHasSemanticNote(t *testing.T) {
	for _, s := range AllExperimentStatuses() {
		note := SemanticNoteOf(s)
		if note == "" {
			t.Fatalf("状态 %s 没有语义说明", s)
		}
	}
	// 两个新状态的说明必须点出关键后果
	if !strings.Contains(SemanticNoteOf(ExperimentRollbackFailed), "不得进入有效评价") {
		t.Fatal("ROLLBACK_FAILED 的说明没写「不得进入有效评价」这个关键后果")
	}
	if !strings.Contains(SemanticNoteOf(ExperimentInfrastructureInvalid), "基础设施") {
		t.Fatal("INFRASTRUCTURE_INVALID 的说明没点出是基础设施问题")
	}
	// COMPLETED 必须说明它不代表评价通过
	if !strings.Contains(SemanticNoteOf(ExperimentCompleted), "不代表评价通过") {
		t.Fatal("COMPLETED 的说明没写「不代表评价通过」—— 这是最容易被误读的一处")
	}
}

// ============================================================
// 4. 判定优先级：回滚失败优先于一切
// ============================================================

// TestRollbackFailureOutranksAllOtherFailures 验证同时存在多种失败时，
// 回滚失败优先。
//
// 为什么优先：回滚失败意味着环境可能仍是候选状态。
// 这时即便指标看起来很好、正确性也通过了，数据也仍然不可用于决策 ——
// 它是「脏环境下测出来的」。
func TestRollbackFailureOutranksAllOtherFailures(t *testing.T) {
	cases := []struct {
		name string
		flags FailureFlags
		want ExperimentStatus
	}{
		{
			name:  "只有回滚失败",
			flags: FailureFlags{RollbackFailed: true},
			want:  ExperimentRollbackFailed,
		},
		{
			name:  "回滚失败 + 正确性失败",
			flags: FailureFlags{RollbackFailed: true, CorrectnessFailed: true},
			want:  ExperimentRollbackFailed,
		},
		{
			name:  "回滚失败 + 超时",
			flags: FailureFlags{RollbackFailed: true, TimedOut: true},
			want:  ExperimentRollbackFailed,
		},
		{
			name:  "回滚失败 + 资源超限",
			flags: FailureFlags{RollbackFailed: true, ResourceExceeded: true},
			want:  ExperimentRollbackFailed,
		},
		{
			name:  "回滚失败 + 基础设施无效",
			flags: FailureFlags{RollbackFailed: true, InfrastructureInvalid: true},
			want:  ExperimentRollbackFailed,
		},
		{
			name:  "只有基础设施无效",
			flags: FailureFlags{InfrastructureInvalid: true},
			want:  ExperimentInfrastructureInvalid,
		},
		{
			name:  "基础设施无效 + 正确性失败（故障优先于候选问题）",
			flags: FailureFlags{InfrastructureInvalid: true, CorrectnessFailed: true},
			want:  ExperimentInfrastructureInvalid,
		},
		{
			name:  "只有超时",
			flags: FailureFlags{TimedOut: true},
			want:  ExperimentTimeout,
		},
		{
			name:  "超时 + 正确性失败",
			flags: FailureFlags{TimedOut: true, CorrectnessFailed: true},
			want:  ExperimentTimeout,
		},
		{
			name:  "只有资源超限",
			flags: FailureFlags{ResourceExceeded: true},
			want:  ExperimentResourceExceeded,
		},
		{
			name:  "只有环境无效",
			flags: FailureFlags{EnvironmentInvalid: true},
			want:  ExperimentEnvironmentInvalid,
		},
		{
			name:  "只有正确性失败（这是候选自己的问题）",
			flags: FailureFlags{CorrectnessFailed: true},
			want:  ExperimentFailed,
		},
		{
			name:  "什么都没失败",
			flags: FailureFlags{},
			want:  ExperimentCompleted,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveFailureStatus(tc.flags)
			if got != tc.want {
				t.Fatalf("判定为 %s，期望 %s", got, tc.want)
			}
		})
	}
}

// TestCorrectnessFailureIsCandidateProblem 单独钉住「正确性失败 = 候选问题」。
//
// 这一条最容易被 codex 章节 7 的优先级搞反：设计里写的是
// 「正确性失败 → INVALID」，而 INVALID 在 ③ 侧对应「候选有问题」。
// 若把它判成 infrastructure，③ 会重试同一个把程序跑错的候选，
// 白白消耗重试预算。
func TestCorrectnessFailureIsCandidateProblem(t *testing.T) {
	got := ResolveFailureStatus(FailureFlags{CorrectnessFailed: true})
	if got == ExperimentInfrastructureInvalid {
		t.Fatal("正确性失败被判成基础设施问题：③ 会重试一个真的把程序跑错的候选")
	}
	if got != ExperimentFailed {
		t.Fatalf("正确性失败应判 FAILED（候选问题），实际 %s", got)
	}
	// 反向：基础设施故障绝不能判成候选问题
	infra := ResolveFailureStatus(FailureFlags{InfrastructureInvalid: true})
	if infra == ExperimentFailed {
		t.Fatal("基础设施故障被判成 FAILED：会被记成「这个候选不行」")
	}
}

// ============================================================
// 5. 补测：接住 M4 / M7 两处变异漏洞
// ============================================================

// TestUnregisteredStateIsRejected 验证未登记状态不获得出边。
//
// 首次变异（未登记时返回 true）没被检出 —— 因为现有 18 个状态
// 都在 map 里登记了，「未登记」这条分支根本没被走到。
// 必须用一个**故意不存在**的状态去触发它。
//
// 这一条重要在哪：新加一个状态时若忘了补迁移表，
// 「默认允许」会让它瞬间获得到所有状态的出边 ——
// 而「终态不能有出边」这个不变量会静默失效。
func TestUnregisteredStateIsRejected(t *testing.T) {
	bogus := ExperimentStatus("NOT_A_REAL_STATUS")
	if CanTransition(bogus, ExperimentCompleted) {
		t.Fatal("未登记的状态被允许迁移：新状态忘补迁移表时会自动获得所有出边")
	}
	// 反向：从真实状态迁移到不存在的状态也必须拒绝
	if CanTransition(ExperimentCreated, bogus) {
		t.Fatal("迁移到未登记的状态被允许")
	}
}

// TestWaitingApprovalCannotBeUsedAsStatus 验证 WAITING_APPROVAL 这个取值
// 已经不在合法状态集合里，即使有人手写了字符串「WAITING_APPROVAL」
// 也拿不到合法的迁移。
//
// 首次变异（把常量加回实验状态机）没被检出，因为
// TestWaitingApprovalRemovedFromExecution 只遍历 AllExperimentStatuses()，
// 而变异只是**新增了一个常量**、并没有加进那个列表。
// 这里改为直接检查 map 的键：只要 map 里有审批态就失败 ——
// 因为 map 才是迁移判定的真实依据。
func TestWaitingApprovalCannotBeUsedAsStatus(t *testing.T) {
	for from := range experimentTransitions {
		if strings.Contains(string(from), "APPROVAL") {
			t.Fatalf("迁移表里仍有审批态 %s：审批属于 ③，执行层不该知道", from)
		}
	}
	// 且它作为目标态也不在任何迁移里
	if CanTransition(ExperimentCreated, ExperimentStatus("WAITING_APPROVAL")) {
		t.Fatal("可以迁移到 WAITING_APPROVAL：执行层没有审批能力，停在那个状态永远推不动")
	}
}

// ============================================================
// 6. 取消必须与「什么都没失败」可区分
// ============================================================

// TestCancelledIsDistinguishableFromCompleted 验证取消与完成在
// FailureFlags 判定下给出不同状态。
//
// 这一条是 ④-3 发现的真实缺口：FailureFlags 原本没有 Cancelled 位，
// 于是「被取消」与「什么都没失败」都落到 COMPLETED 分支 ——
// 一次被取消的实验会被记成「执行完成」，③ 去取它的指标（空集合），
// 判 INCONCLUSIVE。看起来是「证据不足」，实际是「根本没跑完」。
func TestCancelledIsDistinguishableFromCompleted(t *testing.T) {
	cancelled := ResolveFailureStatus(FailureFlags{Cancelled: true})
	completed := ResolveFailureStatus(FailureFlags{})

	if cancelled == completed {
		t.Fatalf("取消与完成判成同一状态 %s：被取消的实验会被记成执行完成", cancelled)
	}
	if cancelled != ExperimentCancelled {
		t.Fatalf("取消应判 CANCELLED，实际 %s", cancelled)
	}
	if completed != ExperimentCompleted {
		t.Fatalf("无失败应判 COMPLETED，实际 %s", completed)
	}
}

// TestRollbackFailureOutranksCancel 验证「取消后清理又失败」时
// 判回滚失败而不是取消。
//
// 取消是人的决定，但清理失败意味着环境可能未恢复 ——
// 这比「谁取消了它」重要得多：后续实验会在脏环境上跑。
func TestRollbackFailureOutranksCancel(t *testing.T) {
	got := ResolveFailureStatus(FailureFlags{Cancelled: true, RollbackFailed: true})
	if got != ExperimentRollbackFailed {
		t.Fatalf("取消+回滚失败应判 ROLLBACK_FAILED，实际 %s（脏环境会被忽略）", got)
	}
}
