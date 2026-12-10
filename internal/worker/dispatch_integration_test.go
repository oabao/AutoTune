package worker_test

import (
	"rsi-platform/tests/admissioninput/jobfixture"

	"bytes"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/sandbox"
	"rsi-platform/internal/worker"
)

// startMaintenance 周期执行故障检测 + 过期 lease 重排，返回停止函数。
func startMaintenance(mgr *worker.Manager, d *worker.Dispatcher) func() {
	stop := make(chan struct{})
	go func() {
		tk := time.NewTicker(100 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				_ = mgr.DetectFailures()
				_ = d.RequeueExpiredJobs()
			}
		}
	}()
	return func() { close(stop) }
}

// slowJobSpec 构造一个执行慢速 go-demo 兼容程序的 JobSpec。
func slowJobSpec(jobID, cmd, candidateID string) worker.JobSpec {
	return jobfixture.WithAdmission(worker.JobSpec{
		JobID:          jobID,
		ExperimentID:   "task-1-exp",
		CandidateID:    candidateID,
		TaskID:         "task-1",
		ProgramID:      "go-demo",
		AdapterID:      "go-adapter",
		AdapterVersion: "1.0.0",
		Configuration:  map[string]interface{}{"workers": 1, "size": 1},
		Workload:       benchmark.Workload{ID: "wl-1"},
		Rounds:         1,
		SandboxLimits:  sandbox.Limits{TimeoutSeconds: 60},
		Source:         worker.SourceRef{Type: "local", WorkDir: os.TempDir(), Command: cmd},
		Requirements:   worker.Requirements{CPU: 1, MemoryMB: 512, Capabilities: []string{"go"}},
	})
}

// startWorker 启动一个真实 rsi-worker OS 进程。
func startWorker(t *testing.T, bin, serverURL, workerID string, slowSeconds int) *exec.Cmd {
	t.Helper()
	args := []string{
		"--server", serverURL,
		"--worker-id", workerID,
		"--heartbeat-interval", "300ms",
		"--poll-interval", "100ms",
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("RSI_SLOW_SECONDS=%d", slowSeconds))
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		t.Fatalf("启动 worker %s 失败: %v", workerID, err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
		if t.Failed() {
			t.Logf("worker %s stdout:\n%s", workerID, out.String())
			t.Logf("worker %s stderr:\n%s", workerID, errb.String())
		}
	})
	return cmd
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("等待条件超时（%v）", timeout)
}

// TestDispatchIntegrationTwoWorkers 证明「真跨进程」：2 个真实 rsi-worker OS 进程
// 各自 claim 一个 Job 并执行、回传，两个 Job 由不同 worker 完成。
func TestDispatchIntegrationTwoWorkers(t *testing.T) {
	bins := buildTestBinaries(t)
	mgr := worker.NewManager(3 * time.Second)
	d := worker.NewDispatcher(mgr)
	ts := httptest.NewServer(controlplane.NewWorkerHandler(mgr, d, "").Handler())
	defer ts.Close()
	stop := startMaintenance(mgr, d)
	defer stop()

	if _, err := d.EnqueueBatch([]worker.JobSpec{
		slowJobSpec("job-1", bins.slowBin, "cand-1"),
		slowJobSpec("job-2", bins.slowBin, "cand-2"),
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	startWorker(t, bins.workerBin, ts.URL, "w-1", 2)
	startWorker(t, bins.workerBin, ts.URL, "w-2", 2)

	waitFor(t, 30*time.Second, func() bool {
		done := 0
		for _, j := range d.ListJobs("", "") {
			if j.Status == worker.JobSucceeded || j.Status == worker.JobFailed {
				done++
			}
		}
		return done == 2
	})

	workersSeen := map[string]bool{}
	for _, j := range d.ListJobs("", "") {
		if j.Status != worker.JobSucceeded {
			t.Fatalf("job %s 状态 %s（err=%s）", j.Spec.JobID, j.Status, j.Err)
		}
		if j.Result == nil {
			t.Fatalf("job %s 无结果", j.Spec.JobID)
		}
		workersSeen[j.WorkerID] = true
	}
	if len(workersSeen) != 2 {
		t.Fatalf("期望 2 个不同 worker 各执行一个 job，实际 %v", workersSeen)
	}
}

// TestDispatchIntegrationFailover 证明故障接管：w-1 认领后被杀 → lease 过期重排 →
// w-2 接管 → 任务最终 COMPLETED（attempt=2）。
func TestDispatchIntegrationFailover(t *testing.T) {
	bins := buildTestBinaries(t)
	mgr := worker.NewManager(1500 * time.Millisecond) // 短 TTL 加速测试
	d := worker.NewDispatcher(mgr)
	ts := httptest.NewServer(controlplane.NewWorkerHandler(mgr, d, "").Handler())
	defer ts.Close()
	stop := startMaintenance(mgr, d)
	defer stop()

	if _, err := d.Enqueue(slowJobSpec("job-1", bins.slowBin, "cand-1")); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	w1 := startWorker(t, bins.workerBin, ts.URL, "w-1", 6) // 慢任务，制造执行中窗口
	waitFor(t, 15*time.Second, func() bool {
		for _, j := range d.ListJobs("", "") {
			if j.Spec.JobID == "job-1" && j.Status == worker.JobClaimed && j.WorkerID == "w-1" {
				return true
			}
		}
		return false
	})

	// 杀掉 w-1（执行中）。
	if err := w1.Process.Kill(); err != nil {
		t.Fatalf("kill w-1: %v", err)
	}
	_, _ = w1.Process.Wait()

	// 启动 w-2 接管。
	startWorker(t, bins.workerBin, ts.URL, "w-2", 1)

	waitFor(t, 30*time.Second, func() bool {
		for _, j := range d.ListJobs("", "") {
			if j.Spec.JobID == "job-1" && j.Status == worker.JobSucceeded {
				return true
			}
		}
		return false
	})

	for _, j := range d.ListJobs("", "") {
		if j.Spec.JobID != "job-1" {
			continue
		}
		if j.Status != worker.JobSucceeded {
			t.Fatalf("job-1 状态 %s（err=%s）", j.Status, j.Err)
		}
		if j.WorkerID != "w-2" {
			t.Fatalf("期望 w-2 接管完成，实际 %s", j.WorkerID)
		}
		if j.Attempt != 2 {
			t.Fatalf("期望 attempt=2（重排一次），实际 %d", j.Attempt)
		}
		if j.Result == nil || j.Result.Status != benchmark.StatusCompleted {
			t.Fatalf("接管结果缺失或未完成: %+v", j.Result)
		}
		return
	}
	t.Fatalf("未找到 job-1")
}
