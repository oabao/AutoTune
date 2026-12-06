package agent

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件覆盖 N32 P0-2 第 4 步在 **LLM 执行体（Runner.Run）**上的落点。
//
// 为什么两条执行体都要测：`Engine.Run`（规则兜底）与 `Runner.Run`（LLM 主路径）
// 各自有一份候选循环。历史上这两处的筛选条件就是各写一遍的，于是出现过
// 「一条路径有事件、另一条完全没有」（candidate_events.go 的注释记录了那次教训）。
// 资格过滤如果只在 Engine 侧生效，LLM 主路径就会把未核验的数据照常送去 Pareto
// 与知识沉淀 —— 缺陷留在生产主路径上，而测试全绿。

// runWithAdapterRounds 用给定适配器与轮次跑一次 agent.Run，返回报告、错误与事件。
//
// 与 candidate_skip_test.go 的 runWithAdapter 的差别只有轮次：
// 分类要落到 VALID 需要 ≥ minRoundsForStatisticalVerdict（3 轮），
// 而 2 轮时分类是 PROMISING —— 那时「没进 Pareto 前沿」的断言永远成立、
// 什么都没证明（假绿）。本文件必须用 3 轮，让前沿断言真的咬得住。
func runWithAdapterRounds(t *testing.T, ad adapter.Adapter, rounds int) (*optimizer.Report, error, *[]string) {
	t.Helper()
	r := New(multiShapeLLM(t, 2), ad, benchmark.NewEngineWithRounds(rounds), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-qual"})
	r.SetTaskID("task-qual")
	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Message) })

	actx := &adapter.Context{ProgramID: "fake", TaskID: "task-qual", WorkDir: t.TempDir()}
	report, err := r.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 2}, actx)
	return report, err, &events
}

// TestUnverifiedRollbackYieldsCandidateQualification 无核验能力的适配器
// 必须让候选带上 ROLLBACK_UNVERIFIED 限定，且不进 Pareto 前沿。
//
// 用 flakyAdapter（实现 RollbackConfig、不实现 VerifyRolledBack）：
// 这正是当前生产里 php / csharp / pulsar / starrocks 的形态。
func TestUnverifiedRollbackYieldsCandidateQualification(t *testing.T) {
	ad := &flakyAdapter{} // 回滚成功，但没有任何核验能力

	report, err, events := runWithAdapterRounds(t, ad, 3)
	if err != nil {
		t.Fatalf("「未核验」不应让 Run 失败（否则所有无核验能力的适配器都被拒）: %v", err)
	}
	if report == nil || len(report.Candidates) == 0 {
		t.Fatalf("候选与指标必须保留（保留事实）\n事件：\n%s", strings.Join(*events, "\n"))
	}

	bars := 0
	for _, ev := range report.Candidates {
		if len(ev.Evaluation.Metrics) == 0 {
			t.Fatalf("候选 %s 的指标不应被丢弃", ev.Candidate.ID)
		}
		if ev.Qualified() {
			continue
		}
		bars++
		if len(ev.Qualifications) != 1 ||
			ev.Qualifications[0].Code != optimizer.QualRollbackUnverified {
			t.Fatalf("候选 %s 的限定应为 %s，实际 %+v",
				ev.Candidate.ID, optimizer.QualRollbackUnverified, ev.Qualifications)
		}
	}
	if bars == 0 {
		t.Fatalf("无核验能力的回滚必须剥夺候选资格\n事件：\n%s", strings.Join(*events, "\n"))
	}

	// 非空性前提：至少要有候选走到「可竞争前沿」的位置，否则下面的前沿断言是空的。
	if len(report.ParetoFront) != 0 {
		ids := make([]string, 0, len(report.ParetoFront))
		for _, f := range report.ParetoFront {
			ids = append(ids, f.Candidate.ID)
		}
		t.Fatalf("所有候选的回滚都未核验 ⇒ 前沿必须为空，实际 %v", ids)
	}
	for _, ev := range report.Candidates {
		if ev.Evaluation.Classification == optimizer.ClassParetoOptimal {
			t.Fatalf("资格受限的候选 %s 不得被标为 PARETO_OPTIMAL", ev.Candidate.ID)
		}
	}
	if !containsEvent(*events, "不具备评价资格") {
		t.Fatalf("必须 emit 资格受限事件（用户要能知道为什么这个候选没进前沿）\n事件：\n%s",
			strings.Join(*events, "\n"))
	}
}

// TestRollbackFailureStillAbortsWithoutQualification 对照组：
// 回滚**失败**仍然中止（既有语义），此时不产生资格限定 —— 因为根本没有报告可挂。
func TestRollbackFailureStillAbortsWithoutQualification(t *testing.T) {
	ad := &flakyAdapter{failRollback: true}
	report, err, events := runWithAdapter(t, ad)
	if err == nil {
		t.Fatal("回滚失败必须中止 Run（既有语义，本次改动不得动摇）")
	}
	if report != nil {
		t.Fatalf("中止时不应返回报告，实际 %d 个候选", len(report.Candidates))
	}
	if containsEvent(*events, "不具备评价资格") {
		t.Fatal("中止路径不该出现资格事件（那条路径没有候选结果，会与「已中止优化」重复）")
	}
}
