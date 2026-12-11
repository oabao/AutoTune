// Package e2e 提供跨模块的端到端集成测试。
//
// 验证 P3（Experiment Plane）验收标准（plan.md §8.3）：
// 创建实验 → 拆 Job → Worker 领取 → 真实执行 Benchmark → 结果关联 → Artifact 保存 → 故障恢复。
package e2e

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/artifact"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/experiment"
	"rsi-platform/internal/worker"
)

// buildDemo 构建 go-demo 示例程序到临时目录。
func buildDemo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go 工具链不可用，跳过端到端测试")
	}
	bin := filepath.Join(t.TempDir(), "go-demo")
	cmd := exec.Command("go", "build", "-o", bin, "rsi-platform/examples/go-demo")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("构建 go-demo 失败: %v\n%s", err, out)
	}
	return bin
}

func newWorker(id string) *worker.Worker {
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
		Capabilities: worker.ExecutorCapabilities("BENCHMARK", "GO_BUILD"),
	}
}

func TestP3EndToEndExperimentExecution(t *testing.T) {
	bin := buildDemo(t)

	// 1. 创建实验 + 拆 Job。
	em := experiment.NewManager()
	exp, err := em.CreateExperiment(experiment.ExperimentSpec{
		TaskID:      "task-1",
		CandidateID: "cand-1",
		ProgramID:   "go-demo",
		AdapterID:   "go-adapter",
	})
	if err != nil {
		t.Fatalf("创建实验失败: %v", err)
	}
	job, err := em.CreateJob(exp.ID, experiment.JobTypeBenchmark)
	if err != nil {
		t.Fatalf("创建 job 失败: %v", err)
	}

	// 2. Worker 注册并领取任务。
	wm := worker.NewManager(time.Minute)
	_ = wm.Register(newWorker("w1"))
	if err := em.TransitionJob(job.ID, experiment.JobScheduled); err != nil {
		t.Fatalf("job 调度失败: %v", err)
	}
	lease, err := wm.Assign("w1", job.ID, worker.Requirements{CPU: 1, MemoryMB: 128, Capabilities: []string{"BENCHMARK"}})
	if err != nil {
		t.Fatalf("Worker 领取任务失败: %v", err)
	}
	_ = em.TransitionJob(job.ID, experiment.JobClaimed)
	_ = em.TransitionJob(job.ID, experiment.JobRunning)

	// 3. 真实执行 Benchmark（多轮 + 正确性前后检查）。
	ga := goadapter.New()
	actx := &adapter.Context{Configuration: map[string]interface{}{"command": bin, "workers": 8}}
	be := benchmark.NewEngineWithRounds(3)
	bres, err := be.RunBenchmark(ga, actx, benchmark.Workload{ID: "wl-1"}, benchmark.RunSpec{
		ExperimentID: exp.ID, CandidateID: "cand-1", TaskID: "task-1", ProgramID: "go-demo", AdapterID: "go-adapter",
	})
	if err != nil {
		t.Fatalf("benchmark 执行失败: %v", err)
	}
	if !bres.Correctness.Passed {
		t.Fatalf("正确性应通过")
	}
	if bres.ExperimentID != exp.ID || bres.CandidateID != "cand-1" {
		t.Errorf("结果关联错误: %+v", bres)
	}
	if bres.WorkloadID != "wl-1" || bres.ProgramID != "go-demo" || bres.AdapterID != "go-adapter" {
		t.Errorf("结果关联字段不完整: %+v", bres)
	}

	// 4. 结果保存为 Artifact。
	am := artifact.NewManager(t.TempDir())
	resJSON, _ := json.Marshal(bres)
	art, err := am.Save(exp.ID, "cand-1", artifact.ArtifactBenchmark, resJSON)
	if err != nil {
		t.Fatalf("保存 artifact 失败: %v", err)
	}
	if art.ExperimentID != exp.ID || art.Hash == "" {
		t.Errorf("artifact 元数据错误: %+v", art)
	}

	// 5. 完成 Job 与实验。
	_ = em.TransitionJob(job.ID, experiment.JobUploading)
	_ = em.TransitionJob(job.ID, experiment.JobSucceeded)
	_ = wm.ReleaseLease(lease.LeaseID)

	for _, st := range []experiment.ExperimentStatus{
		experiment.ExperimentValidating, experiment.ExperimentQueued, experiment.ExperimentPreparing,
		experiment.ExperimentBuilding, experiment.ExperimentTesting, experiment.ExperimentWarmingUp,
		experiment.ExperimentBenchmarking, experiment.ExperimentCollecting, experiment.ExperimentAggregating,
		experiment.ExperimentCompleted,
	} {
		if err := em.Transition(exp.ID, st); err != nil {
			t.Fatalf("实验转换 %s 失败: %v", st, err)
		}
	}
	got, _ := em.GetExperiment(exp.ID)
	if got.Status != experiment.ExperimentCompleted {
		t.Errorf("实验应完成，实际 %s", got.Status)
	}
}

func TestP3WorkerFailureRecovery(t *testing.T) {
	em := experiment.NewManager()
	exp, _ := em.CreateExperiment(experiment.ExperimentSpec{})
	job, _ := em.CreateJob(exp.ID, experiment.JobTypeBenchmark)

	wm := worker.NewManager(50 * time.Millisecond)
	wm.Register(newWorker("w1"))

	// Worker 领取任务（领取后未续期 lease，模拟执行卡住）。
	_ = em.TransitionJob(job.ID, experiment.JobScheduled)
	_, _ = wm.Assign("w1", job.ID, worker.Requirements{CPU: 1, MemoryMB: 128})
	_ = em.TransitionJob(job.ID, experiment.JobClaimed)

	// 租约过期后，由 Reconciler 真实驱动恢复（非手动转换）。
	time.Sleep(120 * time.Millisecond)
	_ = wm.Heartbeat("w1") // worker 本身仍在线，仅 lease 未续期
	r := experiment.NewReconciler(wm, em)
	if recovered := r.Reconcile(); recovered != 1 {
		t.Fatalf("Reconciler 应恢复 1 个任务，实际 %d", recovered)
	}

	got, _ := em.GetJob(job.ID)
	if got.Status != experiment.JobPending || got.Attempt != 2 {
		t.Errorf("恢复后应 PENDING 且 attempt=2，实际 %s/%d", got.Status, got.Attempt)
	}

	// 健康 Worker 重新领取。
	_ = em.TransitionJob(job.ID, experiment.JobScheduled)
	if _, err := wm.Assign("w1", job.ID, worker.Requirements{CPU: 1, MemoryMB: 128}); err != nil {
		t.Fatalf("重新领取失败: %v", err)
	}
	_ = em.TransitionJob(job.ID, experiment.JobClaimed)
}

func TestP3ReproducibleExecution(t *testing.T) {
	bin := buildDemo(t)
	ga := goadapter.New()
	actx := &adapter.Context{Configuration: map[string]interface{}{"command": bin, "workers": 8, "size": 100000}}
	be := benchmark.NewEngineWithRounds(3)

	// 同一实验定义重复执行，正确性都应通过（可重复，D04 §1.2）。
	for i := 0; i < 2; i++ {
		res, err := be.RunBenchmark(ga, actx, benchmark.Workload{ID: "wl-1"}, benchmark.RunSpec{ExperimentID: "exp-rep", CandidateID: "cand-rep"})
		if err != nil {
			t.Fatalf("第 %d 次执行失败: %v", i+1, err)
		}
		if !res.Correctness.Passed {
			t.Fatalf("第 %d 次正确性应通过", i+1)
		}
		if res.Rounds != 3 {
			t.Errorf("应执行 3 轮，实际 %d", res.Rounds)
		}
	}
}
