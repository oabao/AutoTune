package worker

import (
	"errors"
	"testing"
	"time"

	"rsi-platform/internal/model"
)

// 本文件覆盖 N17 的第二个缺口（codex 评审 2026-12-06 指出）：
//
//	「Agent 重启或 lease 过期发生在 Complete 之前，
//	 回滚事实不会落库；重排只清空内存 lease/Job 状态」
//
// 场景：worker 执行完实验、回滚失败、但在**回传结果之前**崩溃。
// lease 过期后 Job 被重排给另一个 worker。此时：
//
//	· 环境可能仍是候选状态（脏）
//	· 但 execution_jobs 里什么都没有 —— 没有任何人知道
//	· 新 worker 在脏环境上跑，数字看起来完全正常
//
// 正确做法：重排时必须**留下「上一 attempt 结果未知」的事实**，
// 并且**要求隔离该 worker 实例**（它执行过、但没告诉我们结果）。

// TestRequeueExpiredJobRecordsUnknownOutcome 是核心对照。
//
// 断言两件事：
//  1. execution_jobs 里出现一条该 Job 的记录，标记为「结果未知」
//  2. 该记录**要求隔离**该 worker —— 因为它在脏状态下执行过
func TestRequeueExpiredJobRecordsUnknownOutcome(t *testing.T) {
	repo, mgr := newRepoWithWorker(t, "w1")
	d := NewDispatcher(mgr)

	job, err := d.Enqueue(JobSpec{ExperimentID: "exp-1", TaskID: "t1", AdapterID: "go-adapter"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if _, _, ok, _ := d.Claim("w1"); !ok {
		t.Fatal("Claim 失败")
	}

	// 让 lease 过期：注入时钟跳到 TTL 之后
	expireLeases(mgr)

	requeued := d.RequeueExpiredJobs()
	if len(requeued) != 1 {
		t.Fatalf("应重排 1 个 Job，实际 %d", len(requeued))
	}

	rec, err := repo.LoadExecutionJob(job.Spec.JobID)
	if err != nil {
		t.Fatalf("lease 过期重排必须留下事实记录，实际没有: %v", err)
	}
	if rec.Status != "UNKNOWN_OUTCOME" {
		t.Fatalf("状态 = %q，期望 UNKNOWN_OUTCOME（执行过但结果没回来）", rec.Status)
	}
	if !rec.RollbackRequiresIsolation() {
		t.Fatal("执行过但结果未知 ⇒ 环境状态未知 ⇒ 必须隔离该 worker 实例")
	}
}

// TestRequeueDoesNotRecordWhenAlreadyCompleted 是对照组：
// 已完成（已回传）的 Job 被重排时不得覆盖它的真实事实。
//
// 覆盖的后果：本来是「回滚成功」的记录被改成「结果未知」，
// 于是正常的 worker 被误判需要隔离 —— 隔离池被误占。
//
// ⚠️ 注意这道测试**抓不到** persistUnknownOutcomeLocked 里那道
// 「已有记录就不写」的检查：Complete 已把 Job 置为终态，
// RequeueExpiredJobs 的前置判断（Status != JobClaimed）会先
// continue 掉，根本走不到落库。这是典型的**纵深防御** ——
// 两道检查指向同一结论，删任一道测试都不动。
//
// 所以要验那道检查，只能对函数本身断言（见
// TestPersistUnknownOutcomeRespectsExistingRecord）。
func TestRequeueDoesNotRecordWhenAlreadyCompleted(t *testing.T) {
	repo, mgr := newRepoWithWorker(t, "w1")
	d := NewDispatcher(mgr)

	job, err := d.Enqueue(JobSpec{ExperimentID: "exp-1", TaskID: "t1", AdapterID: "go-adapter"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	_, lease, _, _ := d.Claim("w1")

	// 正常回传（回滚成功）
	if _, err := d.Complete(ResultReport{
		JobID:    job.Spec.JobID,
		WorkerID: "w1",
		LeaseID:  lease.LeaseID,
		Rollback: RollbackStatus{Attempted: true, Succeeded: true},
	}); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	expireLeases(mgr)
	d.RequeueExpiredJobs()

	rec, err := repo.LoadExecutionJob(job.Spec.JobID)
	if err != nil {
		t.Fatalf("LoadExecutionJob: %v", err)
	}
	// 必须逐字段断言「没被覆盖」：
	//
	// 只断言「不要求隔离」是不够的 —— 若覆盖后的记录仍是
	// Attempted=true/Succeeded=false，「不要求隔离」这条会红；
	// 但若实现改成 Attempted=false/Succeeded=false，
	// 「不要求隔离」就绿了，而事实已经被改写。
	// 所以这里直接断言**原值仍在**。
	if !rec.RollbackAttempted || !rec.RollbackSucceeded {
		t.Fatalf("已回传的回滚成功事实被覆盖：attempted=%v succeeded=%v"+
			"（正常 worker 会因此被误判为脏实例）",
			rec.RollbackAttempted, rec.RollbackSucceeded)
	}
	if rec.RollbackRequiresIsolation() {
		t.Fatal("已正常回传的 Job 被改判需要隔离：正常的 worker 被误锁进隔离池")
	}
	if rec.Status == "UNKNOWN_OUTCOME" {
		t.Fatal("已正常回传的 Job 被改成 UNKNOWN_OUTCOME")
	}
}

// TestPersistFailureDoesNotBreakRequeue 验证落库失败不阻断重排。
//
// 存储故障不应让调度停摆：重排是「让实验继续」的动作，
// 而落库是记账。记账失败要看得见（日志），但不能因此卡住队列。
func TestPersistFailureDoesNotBreakRequeue(t *testing.T) {
	mgr := NewManager(30*time.Second)
	_ = mgr.Register(&Worker{ID: "w1", Status: StatusReady})
	d := NewDispatcher(mgr)

	if _, err := d.Enqueue(JobSpec{ExperimentID: "exp-1", TaskID: "t1", AdapterID: "go-adapter"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if _, _, ok, _ := d.Claim("w1"); !ok {
		t.Fatal("Claim 失败")
	}
	expireLeases(mgr)

	// persist 为 nil（纯内存态）：重排必须照常工作
	if got := d.RequeueExpiredJobs(); len(got) != 1 {
		t.Fatalf("纯内存态重排应成功，实际 %v", got)
	}
}

// expireLeases 把 Manager 的时钟推到所有 lease 之后。
//
// 用注入时钟而不是真的 sleep：sleep 会让测试变慢且不稳定
// （租约到期判断依赖系统时钟精度）。
func expireLeases(m *Manager) {
	m.mu.Lock()
	base := m.now
	m.now = func() time.Time { return base().Add(2 * time.Hour) }
	m.mu.Unlock()
}

// TestClaimRefusesQuarantinedWorker 是「隔离查询结果影响调度」的接线验证。
//
// codex 评审指出：ListJobsRequiringIsolation 只有查询出口，
// 查询结果**不会改变生产调度** —— 也就是说「要求隔离」只是个标记，
// 脏实例照样会被派活。
//
// 本测试断言：某 worker 留下过「需要隔离」的记录后，
// Claim 必须拒绝给它派新任务。
func TestClaimRefusesQuarantinedWorker(t *testing.T) {
	repo, mgr := newRepoWithWorker(t, "w1")
	d := NewDispatcher(mgr)

	// 造一条该 worker 的隔离记录（模拟此前回滚失败/结果未知）
	if err := repo.SaveExecutionJob(&model.ExecutionJob{
		JobID: "old-job", ExperimentID: "exp-0", Status: "FAILED",
		WorkerID:          "w1",
		RollbackAttempted: true,
		RollbackSucceeded: false,
	}); err != nil {
		t.Fatalf("写入隔离记录: %v", err)
	}

	// 现在给它派新活
	if _, err := d.Enqueue(JobSpec{ExperimentID: "exp-1", TaskID: "t1", AdapterID: "go-adapter"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	spec, _, ok, err := d.Claim("w1")
	if err != nil {
		t.Fatalf("Claim 不应报错（被隔离是正常状态不是错误）: %v", err)
	}
	if ok {
		t.Fatalf("已隔离的 worker 被派了活（JobID=%s）：脏实例会继续制造脏数据", spec.JobID)
	}
}

// TestClaimAllowsHealthyWorker 是对照组：
// 没有隔离记录的 worker 必须能正常领活。
//
// 没有这一条，把 Claim 写成「一律拒绝」也能让上面通过 ——
// 而那样整个调度就停了。
func TestClaimAllowsHealthyWorker(t *testing.T) {
	_, mgr := newRepoWithWorker(t, "w2")
	d := NewDispatcher(mgr)

	if _, err := d.Enqueue(JobSpec{ExperimentID: "exp-1", TaskID: "t1", AdapterID: "go-adapter"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if _, _, ok, err := d.Claim("w2"); err != nil || !ok {
		t.Fatalf("健康 worker 应能领活，实际 ok=%v err=%v", ok, err)
	}
}

// TestPersistUnknownOutcomeRespectsExistingRecord 直接断言函数内的
// 「已有记录就不写」检查。
//
// 为什么必须直调：这是纵深防御的里层。外层（Requeue 的 Status 判断）
// 已经把绝大多数情形挡住了，所以走完整流程永远到不了这里。
// 而里层一旦失效，任何**将来**新增的「未完成态也可以重排」路径
// 都会静默覆盖已回传的事实。
func TestPersistUnknownOutcomeRespectsExistingRecord(t *testing.T) {
	repo, mgr := newRepoWithWorker(t, "w1")
	d := NewDispatcher(mgr)

	// 已有「回滚成功」的记录
	if err := repo.SaveExecutionJob(&model.ExecutionJob{
		JobID: "job-x", ExperimentID: "exp-1", Status: "SUCCEEDED",
		WorkerID:          "w1",
		RollbackAttempted: true,
		RollbackSucceeded: true,
	}); err != nil {
		t.Fatalf("准备记录: %v", err)
	}

	job := &Job{Spec: JobSpec{JobID: "job-x", ExperimentID: "exp-1", TaskID: "t1"}}
	lease := &Lease{LeaseID: "l1", WorkerID: "w1"}
	d.persistUnknownOutcomeLocked(job, lease)

	// 原记录必须原封不动
	rec, err := repo.LoadExecutionJob("job-x")
	if err != nil {
		t.Fatalf("LoadExecutionJob: %v", err)
	}
	if rec.Status != "SUCCEEDED" || !rec.RollbackSucceeded {
		t.Fatalf("已回传的事实被覆盖为 %q/%v：正常 worker 会被误判为脏实例",
			rec.Status, rec.RollbackSucceeded)
	}
}

// TestPersistUnknownOutcomeWritesWhenNoRecord 是对照组：
// 没有记录时必须写。没有它，把函数改成「一律 return」也能让上面通过。
func TestPersistUnknownOutcomeWritesWhenNoRecord(t *testing.T) {
	repo, mgr := newRepoWithWorker(t, "w1")
	d := NewDispatcher(mgr)

	job := &Job{Spec: JobSpec{JobID: "job-y", ExperimentID: "exp-1", TaskID: "t1"}}
	lease := &Lease{LeaseID: "l1", WorkerID: "w1"}
	d.persistUnknownOutcomeLocked(job, lease)

	rec, err := repo.LoadExecutionJob("job-y")
	if err != nil {
		t.Fatalf("首次失效必须留下记录: %v", err)
	}
	if rec.Status != "UNKNOWN_OUTCOME" {
		t.Fatalf("状态 = %q", rec.Status)
	}
	if !rec.RollbackRequiresIsolation() {
		t.Fatal("结果未知必须要求隔离")
	}
	if rec.WorkerID != "w1" {
		t.Fatalf("WorkerID = %q，隔离按实例而非按 Job，必须记下来", rec.WorkerID)
	}
}

// TestCompleteRollbackFailureQuarantinesWorker 是 codex 评审抓到的真实缺陷
// （PR #106 遗留）：**正常回传路径落库时没写 WorkerID**。
//
// 后果：回滚失败、结果也成功回传了 —— 这是**最常见**的失败形态，
// 但它落库的记录没有 WorkerID，于是 Claim 的隔离门禁
// 匹配不到任何 worker，隔离**实际失效**。
//
// 而我在同一次 PR 里刚给 persistUnknownOutcomeLocked 补过 WorkerID
// —— 修了一条路径却漏了另一条，正是「旧调用点未全部迁移」的经典形态。
func TestCompleteRollbackFailureQuarantinesWorker(t *testing.T) {
	_, mgr := newRepoWithWorker(t, "w1")
	d := NewDispatcher(mgr)

	if _, err := d.Enqueue(JobSpec{ExperimentID: "exp-1", TaskID: "t1", AdapterID: "go-adapter"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	spec, lease, ok, _ := d.Claim("w1")
	if !ok {
		t.Fatal("Claim 失败")
	}

	// 正常回传：回滚失败
	if _, err := d.Complete(ResultReport{
		JobID:    spec.JobID,
		WorkerID: "w1",
		LeaseID:  lease.LeaseID,
		Rollback: RollbackStatus{Attempted: true, Succeeded: false, Err: errors.New("磁盘只读")},
	}); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	// 该 worker 必须被隔离门禁挡住
	if _, err := d.Enqueue(JobSpec{ExperimentID: "exp-2", TaskID: "t2", AdapterID: "go-adapter"}); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if _, _, got, _ := d.Claim("w1"); got {
		t.Fatal("回滚失败后该 worker 仍能领活：隔离门禁在正常回传路径上失效")
	}
}
