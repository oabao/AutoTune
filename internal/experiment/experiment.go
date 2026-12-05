// Package experiment 实现 Experiment Manager（D04 §3、§4）。
//
// 负责实验生命周期状态机、Job 模型（Experiment 拆多 Job）、状态转换合法性检查与任务重试恢复。
package experiment

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// ExperimentStatus 是实验状态（D04 §4.1）。
type ExperimentStatus string

const (
	ExperimentCreated      ExperimentStatus = "CREATED"
	ExperimentValidating   ExperimentStatus = "VALIDATING"
	ExperimentQueued       ExperimentStatus = "QUEUED"
	ExperimentPreparing    ExperimentStatus = "PREPARING"
	ExperimentBuilding     ExperimentStatus = "BUILDING"
	ExperimentTesting      ExperimentStatus = "TESTING"
	ExperimentWarmingUp    ExperimentStatus = "WARMING_UP"
	ExperimentBenchmarking ExperimentStatus = "BENCHMARKING"
	ExperimentCollecting   ExperimentStatus = "COLLECTING"
	ExperimentAggregating  ExperimentStatus = "AGGREGATING"
	ExperimentCompleted    ExperimentStatus = "COMPLETED"

	// 异常态。
	ExperimentFailed             ExperimentStatus = "FAILED"
	ExperimentCancelled          ExperimentStatus = "CANCELLED"
	ExperimentTimeout            ExperimentStatus = "TIMEOUT"
	ExperimentResourceExceeded   ExperimentStatus = "RESOURCE_EXCEEDED"
	ExperimentEnvironmentInvalid ExperimentStatus = "ENVIRONMENT_INVALID"
	// ExperimentInfrastructureInvalid 表示基础设施故障（程序未启动、
	// 依赖不可达、部署失败、Worker 崩溃、租约丢失）。
	//
	// 必须与 FAILED 分开：它说明「候选本身没问题，是环境没准备好」，
	// ③ 侧要据此重试，而不是换候选。压进 FAILED 会让一个反复因
	// Worker 抖动失败的候选被当成「试过了、没用」而永久淘汰。
	ExperimentInfrastructureInvalid ExperimentStatus = "INFRASTRUCTURE_INVALID"
	// ExperimentRollbackFailed 表示回滚失败。
	//
	// 语义（用户拍板）：**原始指标保留，但实验永远不得进入有效评价**。
	// 因为环境可能仍是候选状态，那份指标是「脏环境下测出来的」。
	// 同时必须隔离该 Worker/Adapter 实例。
	ExperimentRollbackFailed ExperimentStatus = "ROLLBACK_FAILED"
)

// JobStatus 是 Job 状态（D04 §4.3）。
type JobStatus string

const (
	JobPending   JobStatus = "PENDING"
	JobScheduled JobStatus = "SCHEDULED"
	JobClaimed   JobStatus = "CLAIMED"
	JobRunning   JobStatus = "RUNNING"
	JobUploading JobStatus = "UPLOADING"
	JobSucceeded JobStatus = "SUCCEEDED"

	// 异常态。
	JobFailed       JobStatus = "FAILED"
	JobCancelled    JobStatus = "CANCELLED"
	JobLeaseExpired JobStatus = "LEASE_EXPIRED"
	JobTimeout      JobStatus = "TIMEOUT"
	JobLost         JobStatus = "LOST"
)

// Job 类型（D04 §3.1：Experiment 拆多 Job）。
const (
	JobTypeBuild       = "BUILD"
	JobTypeUnitTest    = "UNIT_TEST"
	JobTypeCorrectness = "CORRECTNESS"
	JobTypeWarmup      = "WARMUP"
	JobTypeBenchmark   = "BENCHMARK"
	JobTypeProfile     = "PROFILE"
	JobTypeAggregate   = "AGGREGATE"
)

var (
	ErrExperimentNotFound = errors.New("experiment not found")
	ErrJobNotFound        = errors.New("job not found")
	ErrInvalidTransition  = errors.New("invalid state transition")
)

// ExperimentSpec 是创建实验的输入（D04 §3.2 核心字段）。
type ExperimentSpec struct {
	TaskID            string
	CandidateID       string
	ParentCandidateID string
	ProgramID         string
	AdapterID         string
	AdapterVersion    string
	EnvironmentID     string
	DatasetID         string
	WorkloadID        string
}

// Experiment 是实验（D04 §3.2）。
type Experiment struct {
	ID        string
	Spec      ExperimentSpec
	Status    ExperimentStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Job 是实验的一个执行单元（D04 §3.3）。
type Job struct {
	ID             string
	ExperimentID   string
	Type           string
	Status         JobStatus
	WorkerID       string
	LeaseID        string
	Attempt        int
	IdempotencyKey string
}

// experimentTransitions 定义合法转换（D04 §4.1）。
var experimentTransitions = map[ExperimentStatus][]ExperimentStatus{
	ExperimentCreated: {ExperimentValidating, ExperimentCancelled, ExperimentFailed,
		ExperimentInfrastructureInvalid},
	ExperimentValidating: {ExperimentQueued, ExperimentEnvironmentInvalid, ExperimentCancelled,
		ExperimentFailed, ExperimentInfrastructureInvalid},
	ExperimentQueued: {ExperimentPreparing, ExperimentCancelled, ExperimentFailed,
		ExperimentInfrastructureInvalid},
	ExperimentPreparing: {ExperimentBuilding, ExperimentCancelled, ExperimentFailed,
		ExperimentInfrastructureInvalid, ExperimentRollbackFailed},
	ExperimentBuilding: {ExperimentTesting, ExperimentCancelled, ExperimentFailed,
		ExperimentInfrastructureInvalid, ExperimentRollbackFailed},
	ExperimentTesting: {ExperimentWarmingUp, ExperimentCancelled, ExperimentFailed,
		ExperimentInfrastructureInvalid, ExperimentRollbackFailed},
	ExperimentWarmingUp: {ExperimentBenchmarking, ExperimentCancelled, ExperimentFailed,
		ExperimentInfrastructureInvalid, ExperimentRollbackFailed},
	ExperimentBenchmarking: {
		ExperimentCollecting, ExperimentTimeout, ExperimentResourceExceeded,
		ExperimentCancelled, ExperimentFailed, ExperimentRollbackFailed,
	},
	ExperimentCollecting: {ExperimentAggregating, ExperimentCancelled, ExperimentFailed,
		ExperimentInfrastructureInvalid, ExperimentRollbackFailed},
	ExperimentAggregating: {ExperimentCompleted, ExperimentFailed,
		ExperimentInfrastructureInvalid, ExperimentRollbackFailed},
	ExperimentCompleted:          {},
	ExperimentFailed:             {},
	ExperimentCancelled:          {},
	ExperimentTimeout:            {},
	ExperimentResourceExceeded:   {},
	ExperimentEnvironmentInvalid: {},
	ExperimentInfrastructureInvalid: {},
	ExperimentRollbackFailed:        {},
}

// jobTransitions 定义 Job 合法转换（D04 §4.3）。
var jobTransitions = map[JobStatus][]JobStatus{
	JobPending:      {JobScheduled, JobCancelled},
	JobScheduled:    {JobClaimed, JobCancelled},
	JobClaimed:      {JobRunning, JobLeaseExpired, JobCancelled},
	JobRunning:      {JobUploading, JobFailed, JobTimeout, JobLost, JobCancelled},
	JobUploading:    {JobSucceeded, JobFailed},
	JobSucceeded:    {},
	JobFailed:       {},
	JobCancelled:    {},
	JobLeaseExpired: {},
	JobTimeout:      {},
	JobLost:         {},
}

// retryableJobStatus 是允许重试的 Job 状态（基础设施失败可重调度，D04 §4.2）。
var retryableJobStatus = map[JobStatus]bool{
	JobLeaseExpired: true,
	JobLost:         true,
	JobTimeout:      true,
	JobFailed:       true,
}

// Manager 管理实验与 Job 状态。
type Manager struct {
	mu          sync.RWMutex
	experiments map[string]*Experiment
	jobs        map[string]*Job
	now         func() time.Time
}

// NewManager 创建 Experiment Manager。
func NewManager() *Manager {
	return &Manager{
		experiments: make(map[string]*Experiment),
		jobs:        make(map[string]*Job),
		now:         time.Now,
	}
}

// CreateExperiment 创建实验，初始状态 CREATED。
func (m *Manager) CreateExperiment(spec ExperimentSpec) (*Experiment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	exp := &Experiment{
		ID:        newID("exp-"),
		Spec:      spec,
		Status:    ExperimentCreated,
		CreatedAt: now,
		UpdatedAt: now,
	}
	m.experiments[exp.ID] = exp
	return exp, nil
}

// Transition 执行实验状态转换（合法性检查）。
func (m *Manager) Transition(expID string, to ExperimentStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.experiments[expID]
	if !ok {
		return ErrExperimentNotFound
	}
	if !canTransition(exp.Status, to, experimentTransitions) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, exp.Status, to)
	}
	exp.Status = to
	exp.UpdatedAt = m.now()
	return nil
}

// CreateJob 为实验创建 Job（D04 §3.1：一个 Experiment 拆多 Job）。
func (m *Manager) CreateJob(expID string, jobType string) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.experiments[expID]; !ok {
		return nil, ErrExperimentNotFound
	}
	id := newID("job-")
	job := &Job{
		ID:             id,
		ExperimentID:   expID,
		Type:           jobType,
		Status:         JobPending,
		Attempt:        1,
		IdempotencyKey: fmt.Sprintf("%s-attempt-1", id),
	}
	m.jobs[id] = job
	return job, nil
}

// TransitionJob 执行 Job 状态转换（合法性检查）。
func (m *Manager) TransitionJob(jobID string, to JobStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return ErrJobNotFound
	}
	if !canTransition(job.Status, to, jobTransitions) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, job.Status, to)
	}
	job.Status = to
	return nil
}

// RetryJob 将可重试的 Job 重置为 PENDING 并递增 attempt（D04 §4.2 基础设施失败可重调度）。
func (m *Manager) RetryJob(jobID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return ErrJobNotFound
	}
	if !retryableJobStatus[job.Status] {
		return fmt.Errorf("%w: 状态 %s 不可重试", ErrInvalidTransition, job.Status)
	}
	job.Status = JobPending
	job.Attempt++
	job.IdempotencyKey = fmt.Sprintf("%s-attempt-%d", job.ID, job.Attempt)
	return nil
}

// GetExperiment 返回实验。
func (m *Manager) GetExperiment(expID string) (*Experiment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	exp, ok := m.experiments[expID]
	if !ok {
		return nil, ErrExperimentNotFound
	}
	return exp, nil
}

// GetJob 返回 Job。
func (m *Manager) GetJob(jobID string) (*Job, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return nil, ErrJobNotFound
	}
	return job, nil
}

// GetJobs 返回实验的所有 Job（按 ID 排序保证确定性）。
func (m *Manager) GetJobs(expID string) []*Job {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var ids []string
	for id, j := range m.jobs {
		if j.ExperimentID == expID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]*Job, 0, len(ids))
	for _, id := range ids {
		out = append(out, m.jobs[id])
	}
	return out
}

func canTransition[T comparable](from, to T, table map[T][]T) bool {
	if from == to {
		return false
	}
	for _, t := range table[from] {
		if t == to {
			return true
		}
	}
	return false
}

func newID(prefix string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}
