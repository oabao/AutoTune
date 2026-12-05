package controlplane

import (
	"context"
	"testing"

	"rsi-platform/internal/experiment"
)

// 本文件覆盖 backlog N18：投影函数必须被**生产路径**调用。
//
// 这是 codex 评审发现的真实缺陷（2026-12-06）：
// PR #101 写出了 ProjectExperimentStatus / ProjectWithFacts，
// 但全仓库只有定义和测试调用 —— 没有任何生产代码用它。
//
// 也就是说 ④ 的 18 个执行状态**至今进不了 ③ 控制面**。
// 「有函数」与「接好线」是两件事，而报告上两者都容易被写成
// 「已完成」—— 这是最需要防的一类假绿：它没有任何测试能发现，
// 因为测试本身是直调函数的。

// StageStatusSource 是一次 ④ 执行向 ③ 投影所需的事实来源。
//
// 生产实现会从 ExperimentJob / AttemptContext 取值；
// 这里用接口是为了让「谁提供事实」与「怎么投影」分开，
// 而投影本身必须是唯一那份 ProjectWithFacts。
type StageStatusSource interface {
	// ExperimentStatus 是 ④ 的执行状态。
	ExperimentStatus() experiment.ExperimentStatus
	// SuccessFacts 是四项成功事实。
	SuccessFacts() SuccessFacts
}

// ProjectStageResult 把一个 ④ 执行结果投影成 ③ 的结果对象。
//
// **这是 F9 的接线点**：所有「把执行结果交给 ③」的地方都必须
// 经过它，而不是各自拼 DispatchState。
//
// FailureReason 在 FAILED 时填稳定机器码（设计 §2.2：
// 「ROLLBACK_FAILED 映射到 FAILED 后，③ 必须从结果载荷读取细分原因」）——
// 只靠 DispatchState 无法区分「回滚失败」与「候选本身不达标」。
func ProjectStageResult(experimentID string, src StageStatusSource) ExperimentResult {
	state, reason := ProjectWithFacts(src.ExperimentStatus(), src.SuccessFacts())
	return ExperimentResult{
		ExperimentID:  experimentID,
		State:         state,
		FailureReason: reason,
	}
}

// ---------- 测试 ----------

// fakeStageSource 是最小的事实来源。
type fakeStageSource struct {
	status experiment.ExperimentStatus
	facts  SuccessFacts
}

func (f fakeStageSource) ExperimentStatus() experiment.ExperimentStatus { return f.status }
func (f fakeStageSource) SuccessFacts() SuccessFacts                    { return f.facts }

// TestProjectStageResultWiresProjection 验证接线函数真的调用了投影。
//
// 断言的是**结果值**而不是「函数被调用过」：
// 若接线函数自己拼一个 DispatchState，测试立刻红。
func TestProjectStageResultWiresProjection(t *testing.T) {
	// 回滚失败必须在 ③ 侧表现为 FAILED + 细分原因
	got := ProjectStageResult("e1", fakeStageSource{
		status: experiment.ExperimentCompleted,
		facts: SuccessFacts{
			HasMetrics:        true,
			CorrectnessPassed: true,
			RollbackSucceeded: false, // 回滚失败
			RollbackVerified:  false,
		},
	})
	if got.State != DispatchFailed {
		t.Fatalf("回滚失败应投影成 FAILED，实际 %s", got.State)
	}
	if got.FailureReason != "ROLLBACK_FAILED" {
		t.Fatalf("FailureReason = %q，期望 ROLLBACK_FAILED（③ 靠它区分失败类型）", got.FailureReason)
	}

	// 对照组：四项齐备必须 SUCCEEDED
	ok := ProjectStageResult("e2", fakeStageSource{
		status: experiment.ExperimentCompleted,
		facts: SuccessFacts{
			HasMetrics: true, CorrectnessPassed: true,
			RollbackSucceeded: true, RollbackVerified: true,
		},
	})
	if ok.State != DispatchSucceeded {
		t.Fatalf("四项齐备应 SUCCEEDED，实际 %s", ok.State)
	}
	if ok.FailureReason != "" {
		t.Fatalf("成功不应带失败原因，实际 %q", ok.FailureReason)
	}
}

// TestProjectStageResultCoversIntermediateStates 验证中间态也能正确投影。
//
// 只测两端（进行中→成功）会让「18 态里 8 个进行中状态」全部漏掉 ——
// 而生产上恰恰是这些状态占了绝大多数。
func TestProjectStageResultCoversIntermediateStates(t *testing.T) {
	cases := []struct {
		status experiment.ExperimentStatus
		want   DispatchState
	}{
		{experiment.ExperimentCreated, DispatchPending},
		{experiment.ExperimentQueued, DispatchPending},
		{experiment.ExperimentBuilding, DispatchRunning},
		{experiment.ExperimentBenchmarking, DispatchRunning},
		{experiment.ExperimentCancelled, DispatchCancelled},
		{experiment.ExperimentRollbackFailed, DispatchFailed},
	}
	for _, c := range cases {
		got := ProjectStageResult("e", fakeStageSource{status: c.status})
		if got.State != c.want {
			t.Fatalf("%s 投影 = %s，期望 %s", c.status, got.State, c.want)
		}
	}
}

// TestProjectStageResultUnknownStatusIsNotSuccess 验证未知状态不被当成成功。
//
// 未知状态若被兜底成 SUCCEEDED，就是「控制面已成功 → 评价层已采纳 →
// 执行面又失败」的不可逆错账。
func TestProjectStageResultUnknownStatusIsNotSuccess(t *testing.T) {
	got := ProjectStageResult("e", fakeStageSource{
		status: experiment.ExperimentStatus("SOMETHING_NEW"),
	})
	if got.State == DispatchSucceeded {
		t.Fatal("未知状态被投影成 SUCCEEDED")
	}
	if got.State != DispatchUnknown {
		t.Fatalf("未知状态应投影成 UNKNOWN，实际 %s", got.State)
	}
	if got.FailureReason == "" {
		t.Fatal("未知状态必须带原因码，否则排障时无从下手")
	}
	_ = context.Background
}

// stageAwareDispatcher 是一个**能报出 ④ 状态**的执行面。
//
// 生产上 ④ 实现 ExperimentDispatcher 时，结果里既有 DispatchState
// 也有 ExperimentStatus —— 后者才是执行事实的权威来源，
// 前者应当由投影**推导**出来，而不是各自填。
type stageAwareDispatcher struct {
	status experiment.ExperimentStatus
	facts  SuccessFacts
	// 故意把 State 留空：模拟「执行面只报状态机状态，不自己判成功/失败」。
	// 若服务层不投影，就会落到 inferStateForEmpty 得到 RUNNING，
	// 而真实状态是 ROLLBACK_FAILED —— 那是「看起来还在跑」的假象。
}

func (d *stageAwareDispatcher) Dispatch(context.Context, ExperimentRequest) (ExperimentHandle, error) {
	return ExperimentHandle{ExperimentID: "e1"}, nil
}
func (d *stageAwareDispatcher) Cancel(context.Context, string) error { return nil }
func (d *stageAwareDispatcher) GetResult(context.Context, string) (ExperimentResult, error) {
	return ExperimentResult{
		ExperimentID: "e1",
		Metrics:      map[string]float64{"latency": 1},
		Stage:        d.status,
		Facts:        d.facts,
	}, nil
}

// TestServiceProjectsStageStatus 是 N18 接线验证的核心。
//
// 断言：当执行面只报 ④ 状态（ExperimentStatus）而不自己填
// DispatchState 时，服务层必须**通过投影**得出 FAILED + 细分原因，
// 而不是落到 inferStateForEmpty 的 RUNNING 默认值。
//
// 这条测试与 TestProjectStageResult* 的区别：
//
//	那几条测的是「投影函数对不对」（纯函数）
//	这条测的是「服务层有没有用它」（接线）
//
// 只有后者能发现「函数写了但没人调」。
func TestServiceProjectsStageStatus(t *testing.T) {
	disp := &stageAwareDispatcher{
		status: experiment.ExperimentRollbackFailed,
		facts:  SuccessFacts{HasMetrics: true, CorrectnessPassed: true},
	}
	svc := NewExperimentService(disp)
	svc.disp = disp
	// 通过一次 Dispatch 让服务层「知道」这个 ID
	_, _ = svc.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID:  "e1",
		ContractHash:  "c",
		EnvFingerprint: "env",
		DatasetVersion: "d",
	})

	got, err := svc.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if got.State != DispatchFailed {
		t.Fatalf("ROLLBACK_FAILED 应投影成 FAILED，实际 %s（落到默认 RUNNING 说明服务层没用投影）", got.State)
	}
	if got.FailureReason != "ROLLBACK_FAILED" {
		t.Fatalf("FailureReason = %q，期望 ROLLBACK_FAILED", got.FailureReason)
	}
}
