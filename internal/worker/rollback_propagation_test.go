package worker

import (
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件针对 backlog B5「回滚事实在生产链路上丢失」。
//
// 已核实的实况（2026-12-06）：
//
//	internal/worker/agent.go:129   `a.exec.Run(*spec)` —— Run 明确丢弃回滚事实
//	internal/worker/job.go:71-79   ResultReport 没有回滚字段 ⇒ 结构上无法传
//	internal/worker/dispatcher.go:142-154  Complete 只看 rep.Error，
//	                               回滚失败（rep.Error 为空）⇒ 判 JobSucceeded
//
// 第三条是最严重的：**回滚失败被记成成功**，那份指标会照常进入评价。
// 用户拍板是「保留原始指标，但禁止进有效评价 + 隔离实例」，
// 而现在连「发生过回滚失败」这个事实都没有出口。

// TestResultReportCarriesRollbackFact 验证回滚事实能被序列化进结果报告。
//
// 没有这个字段时，无论 agent 侧怎么小心，事实都在协议层丢掉了 ——
// 这是「结构上无法传递」，不是「调用方不小心」。
func TestResultReportCarriesRollbackFact(t *testing.T) {
	rep := ResultReport{
		JobID: "j1",
		Rollback: RollbackStatus{
			Attempted: true,
			Succeeded: false,
		},
	}
	if !rep.Rollback.Attempted || rep.Rollback.Succeeded {
		t.Fatal("ResultReport 必须能承载回滚事实")
	}
}

// TestDispatcherMarksJobFailedOnRollbackFailure 是 B5 的核心对照。
//
// 回滚失败的 Job **不得**判 JobSucceeded：
// 环境可能仍是候选状态，在脏环境上继续跑后续实验会得到
// 「看起来完全正常」的性能数字 —— 静默的数据污染。
func TestDispatcherMarksJobFailedOnRollbackFailure(t *testing.T) {
	d, jobID, leaseID := newDispatcherWithLeasedJob(t, "w1")

	ack, err := d.Complete(ResultReport{
		JobID:    jobID,
		WorkerID: "w1",
		LeaseID:  leaseID,
		Result:   &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted},
		Rollback: RollbackStatus{Attempted: true, Succeeded: false},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if !ack.Acknowledged {
		t.Fatal("回传应被确认")
	}

	job, ok := d.findJob(jobID)
	if !ok {
		t.Fatal("job 不存在")
	}
	if job.Status == JobSucceeded {
		t.Fatalf("回滚失败却判 %s：脏环境上的指标会照常进入评价", job.Status)
	}
	if job.Status != JobFailed {
		t.Fatalf("状态 = %s，期望 JobFailed", job.Status)
	}
	// 原始指标必须保留（用户拍板「保留事实、剥夺资格」）
	if job.Result == nil {
		t.Fatal("回滚失败时原始指标必须保留，不能被丢弃")
	}
}

// TestDispatcherKeepsSucceededWhenRollbackSucceeds 是对照组。
//
// 没有这一条，把 JobSucceeded 全改成 JobFailed 也能让上面一条通过。
func TestDispatcherKeepsSucceededWhenRollbackSucceeds(t *testing.T) {
	d, jobID, leaseID := newDispatcherWithLeasedJob(t, "w1")

	_, err := d.Complete(ResultReport{
		JobID:    jobID,
		WorkerID: "w1",
		LeaseID:  leaseID,
		Result:   &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted},
		Rollback: RollbackStatus{Attempted: true, Succeeded: true},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	job, _ := d.findJob(jobID)
	if job.Status != JobSucceeded {
		t.Fatalf("回滚成功应判 JobSucceeded，实际 %s（%s）", job.Status, job.Err)
	}
}

// TestDispatcherKeepsSucceededWhenNoRollbackNeeded 是对照组二：
// 适配器无回滚能力（Attempted=false）不是失败。
//
// 「没尝试回滚」与「尝试了但失败」必须分开：前者是无需隔离，
// 后者是必须隔离实例。合并会让纯参数化程序全被判失败。
func TestDispatcherKeepsSucceededWhenNoRollbackNeeded(t *testing.T) {
	d, jobID, leaseID := newDispatcherWithLeasedJob(t, "w1")

	_, err := d.Complete(ResultReport{
		JobID:    jobID,
		WorkerID: "w1",
		LeaseID:  leaseID,
		Result:   &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted},
		Rollback: RollbackStatus{Attempted: false},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	job, _ := d.findJob(jobID)
	if job.Status != JobSucceeded {
		t.Fatalf("未尝试回滚（无能力）应判成功，实际 %s", job.Status)
	}
}

// newDispatcherWithLeasedJob 造一个已派发、带有效 lease 的 Job。
//
// 返回 leaseID 而不是写死 "lease-1"：lease 由 Manager 生成，
// 写死的字符串会让 Complete 走 StaleLease 分支，测试变成
// 「断言了一条根本没执行到的路径」。
func newDispatcherWithLeasedJob(t *testing.T, workerID string) (*Dispatcher, string, string) {
	t.Helper()
	mgr := NewManager(30 * time.Second)
	if err := mgr.Register(&Worker{ID: workerID, Status: StatusReady}); err != nil {
		t.Fatalf("注册 worker: %v", err)
	}
	d := NewDispatcher(mgr)
	job, err := d.Enqueue(JobSpec{ExperimentID: "e1", TaskID: "t1", AdapterID: "go-adapter"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	spec, lease, ok, err := d.Claim(workerID)
	if err != nil || !ok || spec == nil || lease == nil {
		t.Fatalf("派发失败: ok=%v err=%v", ok, err)
	}
	return d, job.Spec.JobID, lease.LeaseID
}

// jobByID 从派发器读取 Job 快照（ListJobs 已是公开出口，避免加测试专用方法）。
func (d *Dispatcher) findJob(id string) (*Job, bool) {
	for _, j := range d.ListJobs("", "") {
		if j.Spec.JobID == id {
			return j, true
		}
	}
	return nil, false
}

var _ = adapter.NewSuccessResult

// TestBuildResultReportCarriesRollback 是 B5 在 agent 侧的对照。
//
// 单独测这个函数而不是测 executeAndReport：后者要起一个 HTTP 服务端，
// 而「回滚事实有没有进报告」这一点不需要网络就能证明。
//
// 没有这条测试时，把 `Rollback: result.Rollback` 删掉（变异 B4）
// 全套测试依然全绿 —— 变异的正是这段代码本身。
func TestBuildResultReportCarriesRollback(t *testing.T) {
	spec := &JobSpec{JobID: "j1", Attempt: 2, IdempotencyKey: "idem-1"}
	lease := &Lease{LeaseID: "lease-9"}

	t.Run("回滚失败", func(t *testing.T) {
		rep := buildResultReport("w1", spec, lease, ExecuteResult{
			Benchmark: &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted},
			Rollback:  RollbackStatus{Attempted: true, Succeeded: false},
		})
		if !rep.Rollback.Attempted || rep.Rollback.Succeeded {
			t.Fatalf("报告里没有回滚失败事实: %+v", rep.Rollback)
		}
		// 指标仍要带出（用户拍板「保留事实」）
		if rep.Result == nil {
			t.Fatal("回滚失败时指标仍须带出")
		}
	})

	t.Run("字段透传", func(t *testing.T) {
		rep := buildResultReport("w1", spec, lease, ExecuteResult{
			Rollback: RollbackStatus{Attempted: true, Succeeded: true},
		})
		if rep.WorkerID != "w1" || rep.JobID != "j1" || rep.LeaseID != "lease-9" {
			t.Fatalf("基础字段未透传: %+v", rep)
		}
		if rep.Attempt != 2 || rep.IdempotencyKey != "idem-1" {
			t.Fatalf("幂等字段未透传: %+v", rep)
		}
	})
}
