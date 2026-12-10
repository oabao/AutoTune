package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"rsi-platform/internal/benchmark"
)

// remoteWorker 返回声明 go + remote_exec 能力的远端 worker。
func remoteWorker(id string) *Worker {
	w := testWorker(id)
	w.Capabilities = ExecutorCapabilities("go", CapRemoteExec)
	return w
}

// goJobSpec 构造一个要求 go 能力的 JobSpec。
func goJobSpec(jobID string) JobSpec {
	return JobSpec{
		JobID:        jobID,
		ExperimentID: "exp-1",
		CandidateID:  "cand-1",
		TaskID:       "task-1",
		ProgramID:    "go-demo",
		AdapterID:    "go-adapter",
		Configuration: map[string]interface{}{
			"workers": 4,
		},
		Workload: benchmark.Workload{ID: "wl-1"},
		Rounds:   1,
		Source:   SourceRef{Type: "local", WorkDir: "/tmp", Command: "/bin/true"},
		Requirements: Requirements{
			CPU:          1,
			MemoryMB:     512,
			Capabilities: []string{"go"},
		},
	}
}

func TestEnqueueFIFO(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	_ = m.Register(remoteWorker("w1"))

	if _, err := d.Enqueue(goJobSpec("j1")); err != nil {
		t.Fatalf("enqueue j1: %v", err)
	}
	if _, err := d.Enqueue(goJobSpec("j2")); err != nil {
		t.Fatalf("enqueue j2: %v", err)
	}

	s1, _, ok1, err := d.Claim("w1")
	if err != nil || !ok1 {
		t.Fatalf("claim1: ok=%v err=%v", ok1, err)
	}
	s2, _, ok2, err := d.Claim("w1")
	if err != nil || !ok2 {
		t.Fatalf("claim2: ok=%v err=%v", ok2, err)
	}
	if s1.JobID != "j1" || s2.JobID != "j2" {
		t.Fatalf("FIFO 顺序错误: %s, %s", s1.JobID, s2.JobID)
	}
}

func TestClaimNoDuplicate(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	_ = m.Register(remoteWorker("w1"))
	_ = m.Register(remoteWorker("w2"))
	_, _ = d.Enqueue(goJobSpec("j1"))

	_, _, ok1, _ := d.Claim("w1")
	if !ok1 {
		t.Fatalf("w1 应认领成功")
	}
	_, _, ok2, _ := d.Claim("w2")
	if ok2 {
		t.Fatalf("队列已空，w2 不应重复认领")
	}
	// job 仍属 w1。
	jobs := d.ListJobs("w1", "")
	if len(jobs) != 1 || jobs[0].Status != JobClaimed {
		t.Fatalf("job 状态错误: %+v", jobs)
	}
}

func TestClaimSkipsCapabilityMismatch(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	w := testWorker("w-cpp")
	w.Capabilities = ExecutorCapabilities("cpp", CapRemoteExec)
	_ = m.Register(w)

	goJob := goJobSpec("j-go")
	cppJob := goJobSpec("j-cpp")
	cppJob.Requirements.Capabilities = []string{"cpp"}
	_, _ = d.Enqueue(goJob)
	_, _ = d.Enqueue(cppJob)

	spec, _, ok, err := d.Claim("w-cpp")
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if spec.JobID != "j-cpp" {
		t.Fatalf("应跳过 go job 认领 cpp job，实际 %s", spec.JobID)
	}
	// go job 仍 PENDING。
	jobs := d.ListJobs("", JobPending)
	if len(jobs) != 1 || jobs[0].Spec.JobID != "j-go" {
		t.Fatalf("go job 应保持 PENDING: %+v", jobs)
	}
}

func TestCompleteIdempotent(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	_ = m.Register(remoteWorker("w1"))
	_, _ = d.Enqueue(goJobSpec("j1"))
	_, lease, ok, _ := d.Claim("w1")
	if !ok {
		t.Fatalf("claim 失败")
	}

	rep := ResultReport{WorkerID: "w1", JobID: "j1", LeaseID: lease.LeaseID, Attempt: 1, Result: &benchmark.BenchmarkResult{ID: "b1", Status: benchmark.StatusCompleted}}
	ack, err := d.Complete(rep)
	if err != nil || !ack.Acknowledged || ack.Duplicate {
		t.Fatalf("首次回传应 acknowledged: %+v err=%v", ack, err)
	}
	// 重复回传：duplicate=true，不二次释放 lease。
	ack2, err := d.Complete(rep)
	if err != nil || !ack2.Acknowledged || !ack2.Duplicate {
		t.Fatalf("重复回传应 duplicate: %+v err=%v", ack2, err)
	}
	if m.ActiveLeaseCount("w1") != 0 {
		t.Fatalf("lease 应已释放")
	}
	w, _ := m.Get("w1")
	if w.Status != StatusReady {
		t.Fatalf("完成后 worker 应回 READY，实际 %s", w.Status)
	}
}

func TestCompleteStaleLease(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	_ = m.Register(remoteWorker("w1"))
	_, _ = d.Enqueue(goJobSpec("j1"))
	_, lease, ok, _ := d.Claim("w1")
	if !ok {
		t.Fatalf("claim 失败")
	}

	rep := ResultReport{WorkerID: "w1", JobID: "j1", LeaseID: "lease-wrong", Attempt: 1}
	ack, err := d.Complete(rep)
	if err != nil || !ack.StaleLease || ack.Acknowledged {
		t.Fatalf("错误 lease 应被拒绝: %+v err=%v", ack, err)
	}
	jobs := d.ListJobs("", "")
	if jobs[0].Status != JobClaimed || jobs[0].LeaseID != lease.LeaseID {
		t.Fatalf("stale 回传不应改变 job 状态: %+v", jobs[0])
	}
}

func TestRequeueExpiredJobs(t *testing.T) {
	m := NewManager(time.Minute)
	base := time.Now()
	m.now = func() time.Time { return base }
	d := NewDispatcher(m)
	_ = m.Register(remoteWorker("w1"))
	_ = m.Register(remoteWorker("w2"))

	_, _ = d.Enqueue(goJobSpec("j1"))
	_, _, ok, _ := d.Claim("w1")
	if !ok {
		t.Fatalf("w1 claim 失败")
	}

	// 推进超过 lease TTL，w1 不再心跳（失联）。
	m.now = func() time.Time { return base.Add(2 * time.Minute) }
	requeued := d.RequeueExpiredJobs()
	if len(requeued) != 1 || requeued[0] != "j1" {
		t.Fatalf("requeued = %v", requeued)
	}

	job := d.ListJobs("", "")[0]
	if job.Status != JobPending || job.Attempt != 2 {
		t.Fatalf("重排后应 PENDING + attempt=2，实际 %+v", job)
	}
	// w2 接管。
	spec, _, ok2, _ := d.Claim("w2")
	if !ok2 {
		t.Fatalf("w2 接管失败")
	}
	if spec.Attempt != 2 || spec.IdempotencyKey != "j1-attempt-2" {
		t.Fatalf("接管 spec attempt 错误: %+v", spec)
	}
}

func TestHasOnlineWorker(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	if d.HasOnlineWorker() {
		t.Fatalf("空池应无在线远端 worker")
	}
	// 进程内 worker 不声明 remote_exec。
	_ = m.Register(testWorker("local"))
	if d.HasOnlineWorker() {
		t.Fatalf("local-worker 不应误判为远端")
	}
	_ = m.Register(remoteWorker("w1"))
	if !d.HasOnlineWorker() {
		t.Fatalf("应检测到远端 worker")
	}
	_ = m.SetStatus("w1", StatusOffline)
	if d.HasOnlineWorker() {
		t.Fatalf("离线远端 worker 不应计入在线")
	}
}

func TestDispatchAndWait(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	_ = m.Register(remoteWorker("w1"))

	type outcome struct {
		res *benchmark.BenchmarkResult
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		res, err := d.DispatchAndWait(context.Background(), goJobSpec(""))
		ch <- outcome{res, err}
	}()

	// 等待入队后认领并完成。
	time.Sleep(20 * time.Millisecond)
	_, lease, ok, _ := d.Claim("w1")
	if !ok {
		t.Fatalf("claim 失败")
	}
	want := &benchmark.BenchmarkResult{ID: "b1", Status: benchmark.StatusCompleted}
	_, _ = d.Complete(ResultReport{WorkerID: "w1", JobID: lease.JobID, LeaseID: lease.LeaseID, Attempt: 1, Result: want})

	select {
	case o := <-ch:
		if o.err != nil {
			t.Fatalf("DispatchAndWait 返回错误: %v", o.err)
		}
		if o.res == nil || o.res.ID != "b1" {
			t.Fatalf("结果错误: %+v", o.res)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("DispatchAndWait 超时未返回")
	}
}

func TestDispatchAndWaitTimeout(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := d.DispatchAndWait(ctx, goJobSpec("j-timeout"))
	if err == nil {
		t.Fatalf("期望超时错误")
	}
	if err != context.DeadlineExceeded {
		t.Fatalf("期望 DeadlineExceeded，实际 %v", err)
	}
	// 超时后 job 仍在队列（At-least-once，可由 worker 继续消费）。
	if jobs := d.ListJobs("", ""); len(jobs) != 1 {
		t.Fatalf("超时后 job 应仍在队列，实际 %d", len(jobs))
	}
}

// P1-1 回归：调用方未传 deadline 时，DispatchAndWait 应兜底超时，不再永久挂起。
func TestDispatchAndWaitDefaultTimeout(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	d.dispatchTimeout = 50 * time.Millisecond

	// 不注册任何 worker：入队后无人认领。
	_, err := d.DispatchAndWait(context.Background(), goJobSpec("j-timeout"))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("期望 DeadlineExceeded，实际 %v", err)
	}
}

// P1-2 回归：Complete 收到「无 error 且无 result」时应判失败，不返回 nil 结果。
func TestCompleteNilResultFails(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)
	_ = m.Register(remoteWorker("w1"))

	ch := make(chan error, 1)
	go func() {
		_, err := d.DispatchAndWait(context.Background(), goJobSpec(""))
		ch <- err
	}()
	time.Sleep(20 * time.Millisecond)

	_, lease, ok, _ := d.Claim("w1")
	if !ok {
		t.Fatalf("claim 失败")
	}
	ack, err := d.Complete(ResultReport{WorkerID: "w1", JobID: lease.JobID, LeaseID: lease.LeaseID, Attempt: 1})
	if err != nil || !ack.Acknowledged {
		t.Fatalf("ack=%+v err=%v", ack, err)
	}

	select {
	case derr := <-ch:
		if derr == nil {
			t.Fatalf("nil result 应使等待方收到错误")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("DispatchAndWait 未返回")
	}

	jobs := d.ListJobs("", "")
	if jobs[0].Status != JobFailed || jobs[0].Result != nil {
		t.Fatalf("应判 JobFailed 且 Result 为 nil，实际 %+v", jobs[0])
	}
	if m.ActiveLeaseCount("w1") != 0 {
		t.Fatalf("lease 应已释放")
	}
}

func TestCanDispatch(t *testing.T) {
	m := NewManager(time.Minute)
	d := NewDispatcher(m)

	cpp := testWorker("w-cpp")
	cpp.Capabilities = ExecutorCapabilities("cpp", CapRemoteExec)
	_ = m.Register(cpp)

	if d.CanDispatch(Requirements{CPU: 1, MemoryMB: 512, Capabilities: []string{"go"}}) {
		t.Fatalf("cpp worker 不应满足 go 需求")
	}
	if !d.CanDispatch(Requirements{CPU: 1, MemoryMB: 512, Capabilities: []string{"cpp"}}) {
		t.Fatalf("cpp worker 应满足 cpp 需求")
	}
	if d.CanDispatch(Requirements{CPU: 100, MemoryMB: 512, Capabilities: []string{"cpp"}}) {
		t.Fatalf("资源不足不应满足")
	}
}
