package experiment

import (
	"errors"
	"testing"
)

func TestCreateExperiment(t *testing.T) {
	m := NewManager()
	exp, err := m.CreateExperiment(ExperimentSpec{
		TaskID:      "task-1",
		CandidateID: "cand-1",
		ProgramID:   "prog-1",
		AdapterID:   "go-adapter",
	})
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	if exp.Status != ExperimentCreated {
		t.Errorf("初始状态应为 CREATED，实际 %s", exp.Status)
	}
	if exp.Spec.AdapterID != "go-adapter" {
		t.Errorf("adapter 关联错误")
	}
}

func TestExperimentValidChain(t *testing.T) {
	m := NewManager()
	exp, _ := m.CreateExperiment(ExperimentSpec{})
	chain := []ExperimentStatus{
		ExperimentValidating,
		ExperimentQueued,
		ExperimentPreparing,
		ExperimentBuilding,
		ExperimentTesting,
		ExperimentWarmingUp,
		ExperimentBenchmarking,
		ExperimentCollecting,
		ExperimentAggregating,
		ExperimentCompleted,
	}
	for _, to := range chain {
		if err := m.Transition(exp.ID, to); err != nil {
			t.Fatalf("合法转换 %s 被拒绝: %v", to, err)
		}
	}
	got, _ := m.GetExperiment(exp.ID)
	if got.Status != ExperimentCompleted {
		t.Errorf("最终状态应为 COMPLETED，实际 %s", got.Status)
	}
}

func TestExperimentInvalidTransition(t *testing.T) {
	m := NewManager()
	exp, _ := m.CreateExperiment(ExperimentSpec{})
	// CREATED 不能直接跳到 BENCHMARKING。
	if err := m.Transition(exp.ID, ExperimentBenchmarking); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("非法转换应返回 ErrInvalidTransition，实际: %v", err)
	}
}

func TestExperimentAbnormalTransitionAllowed(t *testing.T) {
	m := NewManager()
	exp, _ := m.CreateExperiment(ExperimentSpec{})
	_ = m.Transition(exp.ID, ExperimentValidating)
	_ = m.Transition(exp.ID, ExperimentBuilding)
	// 任意运行态可进入 FAILED / CANCELLED。
	if err := m.Transition(exp.ID, ExperimentFailed); err != nil {
		t.Errorf("运行态进入 FAILED 应合法，实际: %v", err)
	}
}

func TestExperimentTerminalState(t *testing.T) {
	m := NewManager()
	exp, _ := m.CreateExperiment(ExperimentSpec{})
	_ = m.Transition(exp.ID, ExperimentValidating)
	_ = m.Transition(exp.ID, ExperimentQueued)
	_ = m.Transition(exp.ID, ExperimentPreparing)
	_ = m.Transition(exp.ID, ExperimentBuilding)
	_ = m.Transition(exp.ID, ExperimentTesting)
	_ = m.Transition(exp.ID, ExperimentWarmingUp)
	_ = m.Transition(exp.ID, ExperimentBenchmarking)
	_ = m.Transition(exp.ID, ExperimentCollecting)
	_ = m.Transition(exp.ID, ExperimentAggregating)
	_ = m.Transition(exp.ID, ExperimentCompleted)
	// 终态不能再转换。
	if err := m.Transition(exp.ID, ExperimentBenchmarking); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("终态不应再转换，实际: %v", err)
	}
}

func TestCreateJobAndAssociate(t *testing.T) {
	m := NewManager()
	exp, _ := m.CreateExperiment(ExperimentSpec{})
	job, err := m.CreateJob(exp.ID, JobTypeBenchmark)
	if err != nil {
		t.Fatalf("创建 job 失败: %v", err)
	}
	if job.Status != JobPending {
		t.Errorf("job 初始状态应为 PENDING，实际 %s", job.Status)
	}
	if job.Attempt != 1 {
		t.Errorf("job 初始 attempt 应为 1，实际 %d", job.Attempt)
	}
	jobs := m.GetJobs(exp.ID)
	if len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Errorf("job 未正确关联实验")
	}
}

func TestJobValidChain(t *testing.T) {
	m := NewManager()
	exp, _ := m.CreateExperiment(ExperimentSpec{})
	job, _ := m.CreateJob(exp.ID, JobTypeBenchmark)
	chain := []JobStatus{JobScheduled, JobClaimed, JobRunning, JobUploading, JobSucceeded}
	for _, to := range chain {
		if err := m.TransitionJob(job.ID, to); err != nil {
			t.Fatalf("合法 job 转换 %s 被拒绝: %v", to, err)
		}
	}
}

func TestJobInvalidTransition(t *testing.T) {
	m := NewManager()
	exp, _ := m.CreateExperiment(ExperimentSpec{})
	job, _ := m.CreateJob(exp.ID, JobTypeBenchmark)
	// PENDING 不能直接跳到 RUNNING。
	if err := m.TransitionJob(job.ID, JobRunning); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("非法 job 转换应返回 ErrInvalidTransition，实际: %v", err)
	}
}

func TestRetryJob(t *testing.T) {
	m := NewManager()
	exp, _ := m.CreateExperiment(ExperimentSpec{})
	job, _ := m.CreateJob(exp.ID, JobTypeBenchmark)
	_ = m.TransitionJob(job.ID, JobScheduled)
	_ = m.TransitionJob(job.ID, JobClaimed)
	// 模拟 Worker 失联 → lease 过期。
	_ = m.TransitionJob(job.ID, JobLeaseExpired)

	if err := m.RetryJob(job.ID); err != nil {
		t.Fatalf("重试失败: %v", err)
	}
	got, _ := m.GetJob(job.ID)
	if got.Status != JobPending {
		t.Errorf("重试后应回到 PENDING，实际 %s", got.Status)
	}
	if got.Attempt != 2 {
		t.Errorf("重试后 attempt 应递增到 2，实际 %d", got.Attempt)
	}
}

func TestGetExperimentNotFound(t *testing.T) {
	m := NewManager()
	if _, err := m.GetExperiment("nope"); !errors.Is(err, ErrExperimentNotFound) {
		t.Errorf("未找到应返回 ErrExperimentNotFound，实际: %v", err)
	}
}
