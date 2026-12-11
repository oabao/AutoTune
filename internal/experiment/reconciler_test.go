package experiment

import (
	"testing"
	"time"

	"rsi-platform/internal/worker"
)

func newTestWorker(id string) *worker.Worker {
	return &worker.Worker{
		ID:            id,
		WorkerVersion: worker.CurrentWorkerVersion,
		Status:        worker.StatusReady,
		Resources: worker.Resources{
			CPUTotal:          8,
			CPUAvailable:      8,
			MemoryTotalMB:     16384,
			MemoryAvailableMB: 16384,
		},
		Capabilities: worker.ExecutorCapabilities("BENCHMARK"),
	}
}

// G1 回归：Reconciler 应把过期租约对应的任务重试恢复，避免永久卡住。
func TestReconcilerRecoversExpiredLease(t *testing.T) {
	em := NewManager()
	exp, _ := em.CreateExperiment(ExperimentSpec{})
	job, _ := em.CreateJob(exp.ID, JobTypeBenchmark)

	wm := worker.NewManager(50 * time.Millisecond)
	_ = wm.Register(newTestWorker("w1"))

	// Worker 领取任务。
	_ = em.TransitionJob(job.ID, JobScheduled)
	if _, err := wm.Assign("w1", job.ID, worker.Requirements{CPU: 2, MemoryMB: 512}); err != nil {
		t.Fatalf("领取失败: %v", err)
	}
	_ = em.TransitionJob(job.ID, JobClaimed)

	// 等待租约过期（worker 保持心跳在线，仅该 job 的 lease 未续期）。
	time.Sleep(120 * time.Millisecond)
	_ = wm.Heartbeat("w1")

	r := NewReconciler(wm, em)
	recovered := r.Reconcile()
	if recovered != 1 {
		t.Fatalf("应恢复 1 个任务，实际 %d", recovered)
	}

	got, _ := em.GetJob(job.ID)
	if got.Status != JobPending {
		t.Errorf("恢复后应 PENDING，实际 %s", got.Status)
	}
	if got.Attempt != 2 {
		t.Errorf("恢复后 attempt 应 2，实际 %d", got.Attempt)
	}

	// 资源应已归还，可再次领取。
	w, _ := wm.Get("w1")
	if w.Resources.CPUAvailable != 8 || w.Resources.MemoryAvailableMB != 16384 {
		t.Errorf("资源应归还，实际 %+v", w.Resources)
	}
	if _, err := wm.Assign("w1", job.ID, worker.Requirements{CPU: 2, MemoryMB: 512}); err != nil {
		t.Errorf("恢复后应可重新领取，实际: %v", err)
	}
}

// G1 回归：Reconciler 应检测心跳超时的 Worker 并置离线。
func TestReconcilerDetectsOfflineWorker(t *testing.T) {
	em := NewManager()
	wm := worker.NewManager(50 * time.Millisecond)
	_ = wm.Register(newTestWorker("w1"))

	time.Sleep(120 * time.Millisecond)

	r := NewReconciler(wm, em)
	r.Reconcile()

	w, _ := wm.Get("w1")
	if w.Status != worker.StatusOffline {
		t.Errorf("心跳超时 worker 应 OFFLINE，实际 %s", w.Status)
	}
}
