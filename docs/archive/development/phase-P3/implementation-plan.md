# P3 实施计划 — Experiment Plane 与 Worker 执行体系

> TDD loop：先写测试（红）→ 实现（绿）→ 重构。每个任务独立可测。

## 任务总览

| Task ID | 任务 | 包/文件 | 状态 |
|---|---|---|---|
| P3-01 | Worker Manager | `internal/worker/` | IN_PROGRESS |
| P3-02 | Sandbox | `internal/sandbox/` | TODO |
| P3-03 | Experiment Manager | `internal/experiment/` | TODO |
| P3-04 | Benchmark Engine | `internal/benchmark/` | TODO |
| P3-05 | Artifact Manager | `internal/artifact/` | TODO |

---

## P3-01：Worker Manager

### 目标

Worker 注册、心跳、能力识别、调度、故障检测、任务恢复（D04 §5、§16.3）。

### 数据模型

```go
type WorkerStatus string // READY / BUSY / OFFLINE / UNHEALTHY

type Resources struct {
    CPUTotal     int   // 核
    CPUAvailable int
    MemoryTotalMB int
    MemoryAvailableMB int
}

type Worker struct {
    ID            string
    Status        WorkerStatus
    Resources     Resources
    Capabilities  []string // GO_BUILD / BENCHMARK / PERF / ...
    Labels        map[string]string // architecture / os / pool
    LastHeartbeat time.Time
}

type Lease struct {
    LeaseID    string
    JobID      string
    ExpiresAt  time.Time
}
```

### 接口签名

```go
type Manager struct { ... }

func NewManager(leaseTTL time.Duration) *Manager
func (m *Manager) Register(w *Worker) error
func (m *Manager) Heartbeat(workerID string) error
func (m *Manager) Get(workerID string) (*Worker, error)
func (m *Manager) List() []*Worker
func (m *Manager) ListByCapability(cap string) []*Worker
func (m *Manager) DetectFailures() []string          // 心跳超时 → OFFLINE
func (m *Manager) Assign(workerID string, jobID string) (*Lease, error) // 能力+资源匹配
func (m *Manager) RenewLease(leaseID string) error
func (m *Manager) ExpiredLeases() []Lease            // 返回过期 Lease 供恢复
```

### 测试要求

- 注册/心跳更新 LastHeartbeat/Get/List。
- 心跳超时 → DetectFailures 返回该 worker 并置 OFFLINE。
- Assign：能力不匹配拒绝；资源不足拒绝；成功返回带过期时间的 Lease。
- RenewLease 续期；ExpiredLeases 返回过期 Lease（供任务恢复）。

---

## P3-02：Sandbox

### 目标

资源和执行隔离（D04 §6、§7）。MVP：进程级资源限制 + timeout + 文件系统隔离；cgroups 参数保留接口。

### 接口签名

```go
type Limits struct {
    CPUQuota       float64 // 核数（cgroup 参数，mac 上仅记录）
    MemoryLimitMB  int64
    DiskLimitMB    int64
    PIDLimit       int
    NetworkAllowed bool
    TimeoutSeconds int
    ReadOnlyRootFS bool
}

type Sandbox struct { ... }

func NewSandbox(limits Limits) *Sandbox
func (s *Sandbox) Run(ctx context.Context, cmd string, args []string, env []string) (*Result, error)
type Result struct {
    ExitCode  int
    Stdout    string
    Stderr    string
    CPUSeconds float64
    MaxRSSKB  int64
    TimedOut  bool
}
```

### 测试要求

- timeout 超时 → TimedOut=true，进程被终止。
- 内存超限（可用 ulimit 或 rlimit）→ 返回错误。
- ReadOnlyRootFS / NetworkAllowed 参数被正确应用。
- 正常命令返回 exit code + stdout。

---

## P3-03：Experiment Manager

### 目标

实验生命周期状态机 + Job 模型（D04 §3、§4）。

### 状态机

Experiment：CREATED→VALIDATING→QUEUED→PREPARING→BUILDING→TESTING→WARMING_UP→BENCHMARKING→COLLECTING→AGGREGATING→COMPLETED + FAILED/CANCELLED/TIMEOUT/RESOURCE_EXCEEDED/ENVIRONMENT_INVALID。
Job：PENDING→SCHEDULED→CLAIMED→RUNNING→UPLOADING→SUCCEEDED + FAILED/CANCELLED/LEASE_EXPIRED/TIMEOUT/LOST。

### 接口签名

```go
type ExperimentStatus string
type JobStatus string

type Job struct {
    ID           string
    ExperimentID string
    Type         string // BUILD / UNIT_TEST / CORRECTNESS / WARMUP / BENCHMARK / PROFILE / AGGREGATE
    Status       JobStatus
    WorkerID     string
    LeaseID      string
    Attempt      int
    IdempotencyKey string
}

type Manager struct { ... }
func (m *Manager) CreateExperiment(spec ExperimentSpec) (*Experiment, error)
func (m *Manager) Transition(expID string, to ExperimentStatus) error // 合法性检查
func (m *Manager) CreateJob(expID string, jobType string) (*Job, error)
func (m *Manager) TransitionJob(jobID string, to JobStatus) error
func (m *Manager) GetExperiment(expID string) (*Experiment, error)
func (m *Manager) GetJobs(expID string) []*Job
```

### 测试要求

- 状态机非法转换拒绝（如 CREATED→BENCHMARKING）。
- 异常态转换合法（任意运行态→FAILED/CANCELLED）。
- Job 状态机 + attempt 递增 + idempotency key 唯一。
- 实验可拆多个 Job 并关联。

---

## P3-04：Benchmark Engine

### 目标

Dataset/Workload/Warmup/Benchmark/Metrics/Result/Reproduction（D04 §9、§10、§11）。

### 数据模型

```go
type Workload struct {
    ID              string
    DurationSeconds int
    WarmupSeconds   int
    Concurrency     int
    RequestRate     int
}

type BenchmarkResult struct {
    ID          string
    ExperimentID string
    CandidateID string
    Status      string
    Metrics     map[string]MetricValue // 复用 adapter.MetricValue
    Correctness CorrectnessResult
    Rounds      int
}

type CorrectnessResult struct {
    Passed         bool
    CheckedRecords int
    FailedRecords  int
}
```

### 接口签名

```go
type Engine struct { ... }
func (e *Engine) RunBenchmark(ctx, adapter adapter.Adapter, actx *adapter.Context, workload Workload) (*BenchmarkResult, error)
```

### 实现要点

- 预热（WarmupSeconds）后执行多轮（初筛 3 轮）。
- 多轮取 Mean/Median/StdDev（D04 §11.3）。
- 正确性前后检查（benchmark 前后各一次 ValidateCorrectness）。
- 结果关联 ExperimentID/CandidateID，可复现（记录 workload + adapter 版本）。

### 测试要求

- 对 go-demo 真实执行，多轮结果有 Mean/Median/StdDev。
- 正确性失败时结果标记 failed。
- 结果含轮次与关联 ID。

---

## P3-05：Artifact Manager

### 目标

保存程序版本/配置/补丁/构建产物/日志/Profile/结果（D04 §17）。

### 接口签名

```go
type ArtifactType string // SOURCE/BINARY/BUILD_LOG/TEST_REPORT/PROFILE/METRICS/BENCHMARK/ENVIRONMENT

type Artifact struct {
    ID           string
    ExperimentID string
    CandidateID  string
    Type         ArtifactType
    Hash         string
    Size         int64
    ContentType  string
    StorageURI   string
    CreatedAt    time.Time
}

type Manager struct { ... }
func NewManager(rootDir string) *Manager
func (m *Manager) Save(experimentID, candidateID string, typ ArtifactType, data []byte) (*Artifact, error)
func (m *Manager) Get(artifactID string) (*Artifact, error)
func (m *Manager) ListByExperiment(experimentID string) []*Artifact
func (m *Manager) Read(artifactID string) ([]byte, error) // 从 StorageURI 读回
```

### 测试要求

- Save 落盘（含 hash），Get 读回内容一致。
- 按实验查询。
- hash = sha256，Size 正确。

---

## 验收标准（P3 整体，plan.md §8.3）

1. 能够创建和执行实验。
2. Worker 能够自动领取任务。
3. Worker 故障不会造成任务永久卡住。
4. 超出资源限制能够终止实验。
5. 实验结果能够完整关联输入和输出。
6. 能够执行固定工作负载。
7. 能够完成实验前后正确性检查。
8. 同一个实验定义可以重复执行。
9. Sandbox 安全测试通过。
