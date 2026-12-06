package controlplane

import (
	"context"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/worker"
)

// 本文件覆盖 N32 P0-2 在 **④ 编排队列**这一侧的落点。
//
// 修前 `recordSuccess` 里写的是：
//
//	verified = rb.Attempted && rb.Succeeded
//
// 那不是核验，那是把同一个事实数了两遍：适配器说它回滚成了，
// 于是我们宣布它核验过了。于是 `SuccessFacts.RollbackVerified` 恒等于
// `RollbackSucceeded`，`ProjectWithFacts` 里那条
//
//	case !f.RollbackVerified: return DispatchFailed, "ROLLBACK_UNVERIFIED"
//
// 分支**永远走不到** —— 一条专为「未核验」写的判定，被上游的假值彻底短路。
//
// 这一类缺陷的特点是没有报错、没有日志、测试也全绿：
// 断言的输入（verified）是别人算好的，而算它的地方撒了谎。

// rollbackReportingBackend 是能回传回滚事实的后端（模拟真实 worker.Dispatcher）。
type rollbackReportingBackend struct {
	fakeBackend
	rb worker.RollbackStatus
}

func (b *rollbackReportingBackend) LastRollback(string) worker.RollbackStatus { return b.rb }

// TestDispatchRequiresVerificationNotJustSucceeded 「回滚报成功」不等于「已核验」。
//
// 后端回传 {Attempted:true, Succeeded:true, Verified:false}（适配器报成功、
// 但没有核验证据），事实里 RollbackVerified 必须是 false，
// 且状态投影必须落到 ROLLBACK_UNVERIFIED —— 而不是默认 SUCCEEDED。
func TestDispatchRequiresVerificationNotJustSucceeded(t *testing.T) {
	be := &rollbackReportingBackend{
		fakeBackend: fakeBackend{result: &benchmark.BenchmarkResult{
			Status:      benchmark.StatusCompleted,
			Metrics:     map[string]*benchmark.MetricStats{"latency": {Mean: 12}},
			Correctness: benchmark.CorrectnessResult{Passed: true},
		}},
		rb: worker.RollbackStatus{Attempted: true, Succeeded: true, Verified: false},
	}
	d := ConnectProduction(be, &recordingSpecSource{})

	if _, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", CandidateHash: "h",
		ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	got, err := d.GetResult(context.Background(), "e1")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if !got.Facts.RollbackSucceeded {
		t.Fatalf("适配器报成功，RollbackSucceeded 应为 true: %+v", got.Facts)
	}
	if got.Facts.RollbackVerified {
		t.Fatalf("没有核验证据却标 RollbackVerified（这正是修前的假值）: %+v", got.Facts)
	}

	state, code := ProjectWithFacts(got.Stage, got.Facts)
	if state != DispatchFailed || code != "ROLLBACK_UNVERIFIED" {
		t.Fatalf("未核验应投影为 FAILED/ROLLBACK_UNVERIFIED，实际 %v/%q", state, code)
	}
}

// TestDispatchAcceptsWhenWorkerConfirmedVerification 对照组：
// worker 回传了真实核验结论时，才允许投影为 SUCCEEDED。
//
// 没有这条对照，「恒判 ROLLBACK_UNVERIFIED」也能让上一条测试通过。
func TestDispatchAcceptsWhenWorkerConfirmedVerification(t *testing.T) {
	be := &rollbackReportingBackend{
		fakeBackend: fakeBackend{result: &benchmark.BenchmarkResult{
			Status:      benchmark.StatusCompleted,
			Metrics:     map[string]*benchmark.MetricStats{"latency": {Mean: 12}},
			Correctness: benchmark.CorrectnessResult{Passed: true},
		}},
		rb: worker.RollbackStatus{
			Attempted: true, Succeeded: true, Verified: true,
			Verdict: string(adapter.RollbackVerified),
		},
	}
	d := ConnectProduction(be, &recordingSpecSource{})
	if _, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e2", CandidateID: "c1", CandidateHash: "h",
		ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	got, err := d.GetResult(context.Background(), "e2")
	if err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	if state, code := ProjectWithFacts(got.Stage, got.Facts); state != DispatchSucceeded {
		t.Fatalf("核验通过应投影为 SUCCEEDED，实际 %v/%q", state, code)
	}
}
