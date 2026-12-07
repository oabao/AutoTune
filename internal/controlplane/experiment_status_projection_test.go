package controlplane

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
	"rsi-platform/internal/worker"
)

// 本文件覆盖 backlog F9：④ 的 18 态投影到 ③ 的 6 态。
//
// 设计依据 docs/archive/superseded/phase-4-consensus.md §2.2，「禁止用 default 兜底」。
// 这条禁令不是风格偏好：
//
//	default 兜底会让**新增状态时自动获得某个投影**。而投影决定
//	「控制面认为这次实验成不成功」—— 新状态若静默落到 SUCCEEDED，
//	就是「控制面已成功 → 评价层已采纳 → 执行面又失败」的不可逆错账。

// TestProjectExperimentStatusCoversAllEighteen 是 18 态逐项断言。
//
// 表里每一条都必须写清楚期望值，不允许出现「其余都映射到 X」的写法 ——
// 那正是 default 兜底的变体。
func TestProjectExperimentStatusCoversAllEighteen(t *testing.T) {
	want := map[experiment.ExperimentStatus]DispatchState{
		experiment.ExperimentCreated:               DispatchPending,
		experiment.ExperimentValidating:            DispatchRunning,
		experiment.ExperimentQueued:                DispatchPending,
		experiment.ExperimentPreparing:             DispatchRunning,
		experiment.ExperimentBuilding:              DispatchRunning,
		experiment.ExperimentTesting:               DispatchRunning,
		experiment.ExperimentWarmingUp:             DispatchRunning,
		experiment.ExperimentBenchmarking:          DispatchRunning,
		experiment.ExperimentCollecting:            DispatchRunning,
		experiment.ExperimentAggregating:           DispatchRunning,
		experiment.ExperimentCompleted:             DispatchSucceeded,
		experiment.ExperimentFailed:                DispatchFailed,
		experiment.ExperimentCancelled:             DispatchCancelled,
		experiment.ExperimentTimeout:               DispatchFailed,
		experiment.ExperimentResourceExceeded:      DispatchFailed,
		experiment.ExperimentEnvironmentInvalid:    DispatchFailed,
		experiment.ExperimentInfrastructureInvalid: DispatchFailed,
		experiment.ExperimentRollbackFailed:        DispatchFailed,
	}

	all := experiment.AllExperimentStatuses()
	if len(all) != 18 {
		t.Fatalf("状态总数 = %d，期望 18（投影表必须与状态全集同步）", len(all))
	}

	// 正向：每个状态都有确定投影
	for _, s := range all {
		exp, ok := want[s]
		if !ok {
			t.Fatalf("状态 %s 在投影表里没有期望值（新增状态必须同步这张表）", s)
		}
		got, known := ProjectExperimentStatus(s)
		if !known {
			t.Fatalf("状态 %s 未被识别（不允许 default 兜底）", s)
		}
		if got != exp {
			t.Fatalf("状态 %s 投影 = %s，期望 %s", s, got, exp)
		}
	}

	// 反向：投影表里不允许有状态全集之外的项
	// （删/改状态名时忘了同步，会让覆盖率虚高）
	inSet := map[experiment.ExperimentStatus]bool{}
	for _, s := range all {
		inSet[s] = true
	}
	for s := range want {
		if !inSet[s] {
			t.Fatalf("投影表里有未知状态 %s", s)
		}
	}
}

// TestProjectExperimentStatusRejectsUnknown 验证未知状态不被兜底。
//
// 未知状态必须返回 known=false，由调用方显式处理 ——
// 而不是被默认成 PENDING / FAILED 之类的"看起来合理"的值。
func TestProjectExperimentStatusRejectsUnknown(t *testing.T) {
	got, known := ProjectExperimentStatus(experiment.ExperimentStatus("NO_SUCH_STATE"))
	if known {
		t.Fatalf("未知状态被识别为已知，投影成 %s（default 兜底）", got)
	}
}

// TestRollbackFailedNeverProjectsToSucceeded 是设计文档点名的防护测试。
//
// 回滚失败时环境仍是候选状态，在脏环境上继续跑会得到"看起来完全正常"
// 的数字。若投影成 SUCCEEDED，③ 会把那份指标当作有效结果采纳 ——
// 而这个错误不可逆（候选已被记为改进）。
func TestRollbackFailedNeverProjectsToSucceeded(t *testing.T) {
	got, known := ProjectExperimentStatus(experiment.ExperimentRollbackFailed)
	if !known {
		t.Fatal("ROLLBACK_FAILED 必须被识别")
	}
	if got == DispatchSucceeded {
		t.Fatal("ROLLBACK_FAILED 投影成 SUCCEEDED：脏环境指标会被当作有效结果采纳")
	}
	if got != DispatchFailed {
		t.Fatalf("ROLLBACK_FAILED 投影 = %s，期望 FAILED", got)
	}
}

// TestSucceededRequiresAllFacts 验证「SUCCEEDED 必须四项事实齐备」。
//
// 设计约束：SUCCEEDED = 指标存在 + 正确性通过 + 回滚成功 + 核验通过。
// 本测试通过一个独立的事实求值函数锁定这四项，避免有人
// 只把「有指标」当作成功。
func TestSucceededRequiresAllFacts(t *testing.T) {
	base := SuccessFacts{
		HasMetrics:         true,
		CorrectnessPassed:  true,
		RollbackSucceeded:  true,
		RollbackVerified:   true,
	}
	if st, _ := ProjectWithFacts(experiment.ExperimentCompleted, base); st != DispatchSucceeded {
		t.Fatalf("四项齐备应 SUCCEEDED，实际 %s", st)
	}

	cases := []struct {
		name  string
		mut   func(*SuccessFacts)
		reason string
	}{
		{"缺指标", func(f *SuccessFacts) { f.HasMetrics = false }, "NO_METRICS"},
		{"正确性未通过", func(f *SuccessFacts) { f.CorrectnessPassed = false }, "CORRECTNESS_FAILED"},
		{"回滚未成功", func(f *SuccessFacts) { f.RollbackSucceeded = false }, "ROLLBACK_FAILED"},
		{"回滚未核验", func(f *SuccessFacts) { f.RollbackVerified = false }, "ROLLBACK_UNVERIFIED"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := base
			c.mut(&f)
			st, reason := ProjectWithFacts(experiment.ExperimentCompleted, f)
			if st == DispatchSucceeded {
				t.Fatalf("%s 却投影成 SUCCEEDED", c.name)
			}
			if st != DispatchFailed {
				t.Fatalf("状态 = %s，期望 FAILED", st)
			}
			if reason != c.reason {
				t.Fatalf("原因码 = %q，期望 %q", reason, c.reason)
			}
		})
	}
}

// TestProjectWithFactsIgnoresFactsForNonCompleted 验证事实求值只影响 COMPLETED。
//
// 对它前面那些中间态求值 SUCCEEDED 是错的：
// 实验还在跑，四项事实必然不全（指标还没产生），
// 若也走事实求值就会把「进行中」报成「失败」。
func TestProjectWithFactsIgnoresFactsForNonCompleted(t *testing.T) {
	// 全部事实为假（实验进行中很正常）
	f := SuccessFacts{}
	st, _ := ProjectWithFacts(experiment.ExperimentBenchmarking, f)
	if st != DispatchRunning {
		t.Fatalf("进行中状态 = %s，期望 RUNNING（不得因事实不全判失败）", st)
	}
}

// TestFailedStatusesCarryReason 验证各类失败状态**必须带细分原因码**。
//
// 这是设计 §2.2 的硬要求：「ROLLBACK_FAILED 映射到 FAILED 后，
// ③ 必须从结果载荷读取细分原因（FailureReason = "ROLLBACK_FAILED"），
// 不能只靠 DispatchState 区分」。
//
// 加这条测试前，ProjectWithFacts 只在 COMPLETED 分支产出 reason，
// 而 ROLLBACK_FAILED 本身就不是 COMPLETED —— 于是 ③ 拿到的是
// FAILED + 空原因，最后被 ExperimentService 的完整性校验拒掉
// （"失败但没给原因"），表现为「实验明明跑完了却取不到结果」。
func TestFailedStatusesCarryReason(t *testing.T) {
	cases := []struct {
		status experiment.ExperimentStatus
		want   string
	}{
		{experiment.ExperimentRollbackFailed, "ROLLBACK_FAILED"},
		{experiment.ExperimentTimeout, "TIMEOUT"},
		{experiment.ExperimentResourceExceeded, "RESOURCE_EXCEEDED"},
		{experiment.ExperimentEnvironmentInvalid, "ENVIRONMENT_INVALID"},
		{experiment.ExperimentInfrastructureInvalid, "INFRASTRUCTURE_INVALID"},
		{experiment.ExperimentFailed, "FAILED"},
	}
	for _, c := range cases {
		st, reason := ProjectWithFacts(c.status, SuccessFacts{HasMetrics: true})
		if st != DispatchFailed {
			t.Fatalf("%s 应投影成 FAILED，实际 %s", c.status, st)
		}
		if reason != c.want {
			t.Fatalf("%s 的原因码 = %q，期望 %q（空原因会被完整性校验拒掉）", c.status, reason, c.want)
		}
	}
}

// TestNonFailureStatusesHaveNoReason 是对照组：
// 非失败状态不应带原因码（否则「进行中」看起来像出错）。
func TestNonFailureStatusesHaveNoReason(t *testing.T) {
	for _, s := range []experiment.ExperimentStatus{
		experiment.ExperimentCreated, experiment.ExperimentBuilding,
		experiment.ExperimentBenchmarking, experiment.ExperimentCancelled,
	} {
		_, reason := ProjectWithFacts(s, SuccessFacts{})
		if reason != "" {
			t.Fatalf("%s 不应带失败原因，实际 %q", s, reason)
		}
	}
}

// ============================================================
// N39：SuccessFacts 必须能表达设计表第 2 行
// ============================================================

// TestRollbackFailedNoStateIsEligible 是 N39 的核心断言。
//
// 设计表第 2 行：「回滚失败，但核验证明环境与实验前一致」⇒ **可进有效评价**。
// 旧实现的 `case !f.RollbackSucceeded: return FAILED, "ROLLBACK_FAILED"`
// 把它判成失败 —— 与设计正好相反，而这条数据本来就是「一次清理报错不该废掉一批数据」。
func TestRollbackFailedNoStateIsEligible(t *testing.T) {
	f := SuccessFacts{
		HasMetrics:        true,
		CorrectnessPassed: true,
		// 关键：回滚**报错**（Succeeded=false），但核验证明干净。
		RollbackSucceeded: false,
		RollbackVerified:  true,
		RollbackVerdict:   adapter.RollbackFailedNoState,
	}
	st, reason := ProjectWithFacts(experiment.ExperimentCompleted, f)
	if st != DispatchSucceeded || reason != "" {
		t.Fatalf("表行 2（回滚失败但证明干净）应可进有效评价，实际 %s / %q", st, reason)
	}
}

// TestRollbackFailedUnknownIsFailure 是对照组：表行 3 必须判失败。
//
// 没有这条，「verdict 只要非空就放行」的假实现也能通过上面那条。
func TestRollbackFailedUnknownIsFailure(t *testing.T) {
	cases := []struct {
		name    string
		verdict adapter.RollbackVerdict
		want    string
	}{
		{"未知状态", adapter.RollbackFailedUnknown, "ROLLBACK_FAILED"},
		{"确认仍脏", adapter.RollbackFailedDirty, "ROLLBACK_FAILED"},
		{"回滚成功但未核验", adapter.RollbackUnverified, "ROLLBACK_UNVERIFIED"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := SuccessFacts{
				HasMetrics:        true,
				CorrectnessPassed: true,
				// 故意给成「看起来都成功」：证明判据来自 verdict，不是 bool。
				RollbackSucceeded: true,
				RollbackVerified:  true,
				RollbackVerdict:   c.verdict,
			}
			st, reason := ProjectWithFacts(experiment.ExperimentCompleted, f)
			if st != DispatchFailed || reason != c.want {
				t.Fatalf("期望 %s / %q，实际 %s / %q。\n"+
					"若这里判成成功，说明 bool 又盖过了 verdict —— 那正是 N39 要消灭的分裂",
					DispatchFailed, c.want, st, reason)
			}
		})
	}
}

// TestEligibleVerdictsPass 正向对照：verdict 合格时即使 bool 全 false 也放行。
//
// 这一条防的是「verdict 被加了但实际没人读」—— 只测失败方向，
// 一个永远返回失败码的实现也能全绿。
func TestEligibleVerdictsPass(t *testing.T) {
	for _, v := range []adapter.RollbackVerdict{
		adapter.RollbackVerified,
		adapter.RollbackVerifiedNoop,
		adapter.RollbackNotAttempted,
		adapter.RollbackFailedNoState,
	} {
		f := SuccessFacts{
			HasMetrics: true, CorrectnessPassed: true,
			RollbackSucceeded: false, RollbackVerified: false, // 故意与 verdict 唱反调
			RollbackVerdict: v,
		}
		if st, reason := ProjectWithFacts(experiment.ExperimentCompleted, f); st != DispatchSucceeded {
			t.Fatalf("verdict %q 具备评价资格，但被判成 %s / %q", v, st, reason)
		}
	}
}

// TestZeroVerdictFallsBackToBools 钉住「零值 = 退回旧判据」，历史工件行为不变。
//
// 零值是**未提供**，不是「合格」也不是「不合格」。若实现把零值当合格，
// 所有历史工件（没有 verdict 字段）会一夜之间从不合格变成合格 —— 静默的数据语义变更。
func TestZeroVerdictFallsBackToBools(t *testing.T) {
	cases := []struct {
		name string
		sf   bool
		sv   bool
		want string // 空 = 合格
	}{
		{"回滚成功且核验", true, true, ""},
		{"回滚失败", false, false, "ROLLBACK_FAILED"},
		{"回滚成功但未核验", true, false, "ROLLBACK_UNVERIFIED"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := SuccessFacts{HasMetrics: true, CorrectnessPassed: true,
				RollbackSucceeded: c.sf, RollbackVerified: c.sv}
			st, reason := ProjectWithFacts(experiment.ExperimentCompleted, f)
			if c.want == "" {
				if st != DispatchSucceeded {
					t.Fatalf("应合格，实际 %s / %q", st, reason)
				}
				return
			}
			if st != DispatchFailed || reason != c.want {
				t.Fatalf("期望 %s / %q，实际 %s / %q", DispatchFailed, c.want, st, reason)
			}
		})
	}
}

// TestFactsCarryWorkerVerdict 断言生产构造点真的搬运了 verdict（不只是新增字段没人填）。
func TestFactsCarryWorkerVerdict(t *testing.T) {
	rb := worker.RollbackStatus{
		Attempted: true,
		Succeeded: false, // 回滚函数报错
		Verified:  true,  // 但核验通过 ⇒ 表行 2
		Verdict:   string(adapter.RollbackFailedNoState),
	}
	f := FactsFromExecutionWithCapability(map[string]float64{"latency_ms": 1}, true, rb, true, true)
	if f.RollbackVerdict != adapter.RollbackFailedNoState {
		t.Fatalf("生产构造点没有搬运 worker 的 verdict（实际 %q）——"+
			"那新增的字段就只是个摆设，表行 2 依然表达不了", f.RollbackVerdict)
	}
	if st, reason := ProjectWithFacts(experiment.ExperimentCompleted, f); st != DispatchSucceeded {
		t.Fatalf("端到端：worker 报表行 2 应可进评价，实际 %s / %q", st, reason)
	}

	// 对照：未尝试时不许凭空造 verdict（那是能力声明，不是核对结果）。
	f2 := FactsFromExecutionWithCapability(map[string]float64{"latency_ms": 1}, true,
		worker.RollbackStatus{Attempted: false}, false, false)
	if f2.RollbackVerdict != "" {
		t.Fatalf("未尝试回滚时不该有 verdict（凭空造一个等于假装有人核验过），实际 %q", f2.RollbackVerdict)
	}
	if st, reason := ProjectWithFacts(experiment.ExperimentCompleted, f2); st != DispatchSucceeded {
		t.Fatalf("无回滚能力（未改动环境）应可进评价，实际 %s / %q", st, reason)
	}
}
