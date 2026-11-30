# Worker 真正分布式执行 — 增量架构设计 + 任务分解

> 架构师：高见远（Bob）
> 输入：`docs/prd/worker-distributed-prd.md`（本次核心约束）
> 分支：`feature/worker-distributed`（基于 `persist-knowledge`）
> 目标：把 Worker 从「平台进程内 goroutine 模拟」升级为「独立 `rsi-worker` 进程 + 平台跨进程调度」的真实分布式执行闭环，不破坏既有进程内执行与 6 程序回归。

---

## 0. 一句话方案

在既有 `worker.Manager`（注册/心跳/租约/故障检测的**调度权威**）之上，新增两层薄能力：

1. **控制面**：`worker.Dispatcher`（Job 队列 + 租约连通 + 结果回写 + 幂等去重 + 过期重排）+ 一组 HTTP 端点（register/heartbeat/claim/result）。
2. **执行侧**：`cmd/rsi-worker` 独立二进制（HTTP 客户端主循环 + 复用 `adapter/benchmark/sandbox` 执行原语）。

平台在「候选评价」这一粒度把 benchmark run 入队为 Job，worker `claim` 拉取 → `Assign` 发放租约 → worker 在 sandbox 中真实执行 → `result` 回传 → 控制面校验 lease 归属后 `ReleaseLease` 并把结果交回既有 `Evaluate → Report → SaveOutcome` 链路。故障时 `DetectFailures` 判离线 + `ExpiredLeases` 重排，另一 worker 接管。

**核心不变式**：`worker.Manager` 是调度权威（进程内与远端都经它记账）；`sandbox/benchmark/adapter/experiment` 是两侧共享的执行原语；分布式是「新增通道」，进程内执行作为回退完整保留。

---

## Part A：系统设计

### 1. Implementation Approach（实现方案与框架选型）

#### 1.1 核心技术挑战

| 挑战 | 现状 | 解法 |
|---|---|---|
| Worker 零网络 | `worker.Manager` 只有内存 map + 锁，无 Listen/Dial | 复用 Gin 新增 `/api/v1/workers/*` 端点（版本化 JSON 契约）；worker 侧用 `net/http` 标准库客户端 |
| 执行在平台进程内 | `agent.runExperiment` / `optimizer.Engine` 直接 `bench.RunBenchmark` | 新增 `worker.Dispatcher` 把「候选评价」入队；worker 进程 claim 后在自身 sandbox 执行 |
| 候选评价如何「入队/等结果」 | 优化循环是同步的（生成候选→执行→评价） | `DispatchAndWait`：入队 → 按 **JobID** 阻塞等待终端态（SUCCEEDED/FAILED），保持优化循环结构不变 |
| 结果如何幂等回写 | 无网络回传 | `Complete` 校验 lease 归属 + `job.Status` 去重（重复 result 不二次 `ReleaseLease`） |
| 故障恢复 | 已有 `DetectFailures`/`ExpiredLeases` 但未与 Job 相连 | `RequeueExpiredJobs` 把过期 lease 的 Job 重置 PENDING、attempt+1、重新入队；等待方**继续等同一 JobID**，由接管的 worker 完成 |

#### 1.2 框架与库选型

- **协议 = HTTP/JSON**（复用 Gin + `net/http` + `encoding/json`），**不引入 gRPC/NATS/第三方消息队列**（PRD 已决策）。
- **不新增任何第三方依赖**：`go.mod` 现有 Gin/GORM 即可，worker 客户端用标准库 `net/http`。CGO_ENABLED=0 不变。
- **架构模式**：沿用现有「模块化单体 + 组合根（`cmd/rsi-web`）+ 领域包」。新增的 `worker.Dispatcher`/`worker.Agent` 仍是 `internal/worker` 包内的领域组件，HTTP handler 收敛在 `internal/controlplane`，具体 adapter 注册仍收敛于 `internal/adapter/bootstrap` + 两个 `cmd/*` 组合根。
- **一致性模型**：**At-least-once + 幂等**（`job_id + attempt + idempotency_key`），不做 Exactly-once（PRD §4.3）。lease 是短生命周期运行时态，不落库。

#### 1.3 关键抽象（复用 vs 新增）

- **复用（不改语义）**：`worker.Manager`（Register/Heartbeat/Assign/RenewLease/ReleaseLease/DetectFailures/ExpiredLeases）、`benchmark.Engine.RunBenchmark`、`sandbox.Sandbox`、`adapter.Registry`、`optimizer.Evaluate/BuildReport`、`controlplane.Persister.SaveOutcome`。
- **新增（薄层）**：
  - `worker.JobSpec/Job/SourceRef/ResultReport`（协议与领域数据）。
  - `worker.Dispatcher`（队列 + 租约连通 + 结果回写 + 重排）。
  - `worker.Client`（worker 侧 HTTP 客户端）。
  - `worker.Executor` + `worker.Agent`（worker 侧执行 + 主循环）。
  - `controlplane` 的 worker HTTP handler + `optimizer.BenchRunner` seam + `Runner/agent` 的 Dispatcher 接线与回退。

---

### 2. File List（新增/修改，精确相对路径）

#### 2.1 新增文件

```
internal/worker/job.go                       # JobSpec / SourceRef / Job / JobStatus / ClaimResponse / ResultReport / NewJobSpec
internal/worker/protocol.go                  # HTTP JSON 契约 Go struct（Register/Heartbeat/Claim/Result 请求响应）
internal/worker/client.go                    # worker 侧 HTTP 客户端（Register/Heartbeat/Claim/ReportResult）
internal/worker/dispatcher.go                # 控制面调度权威扩展：Job 队列 + 租约连通 + 结果回写 + 幂等 + 重排
internal/worker/executor.go                  # JobSpec -> adapter.Context + benchmark.RunBenchmark（复用执行原语）
internal/worker/agent.go                     # rsi-worker 主循环：注册 -> 心跳 loop -> claim loop -> 执行 -> result
internal/controlplane/worker_handler.go      # worker 协议 HTTP 端点 + 共享 token 中间件 + 只读 jobs/workers 视图
```

#### 2.2 测试文件（新增）

```
internal/worker/client_test.go               # Client 协议层测试（httptest）
internal/worker/dispatcher_test.go           # Dispatcher 队列/租约/幂等/重排 单测
internal/worker/executor_test.go             # Executor 复用执行原语 单测
internal/worker/agent_test.go                # Agent 主循环（httptest 服务端）单测
internal/worker/testharness_test.go          # 集成测试工具：构建 rsi-worker / go-demo 二进制 + 启动真实 worker 进程
internal/worker/dispatch_integration_test.go # 跨进程集成：2 worker claim/执行/结果 + kill w-1 -> w-2 接管
internal/controlplane/worker_handler_test.go # 控制面 HTTP 端点契约测试
```

#### 2.3 修改文件

```
internal/worker/worker.go        # +CapRemoteExec 常量 +SetStatus/ActiveLeaseCount/LeasesForWorker（幂等辅助）
internal/benchmark/benchmark.go  # +Engine.Rounds() getter
internal/adapter/goadapter/goadapter.go  # +SetSandboxLimits(sandbox.Limits)（sandbox 限制注入，P0 同构）
internal/optimizer/engine.go     # +BenchRunner 接口/SetBenchRunner（候选评价执行 seam，默认进程内）
internal/agent/agent.go          # +SetDispatcher +runCandidate（分布式优先、runExperiment 回退）
internal/controlplane/runner.go  # +SetDispatcher +distributedBenchRunner（规则化路径接线 + 回退）
cmd/rsi-worker/main.go           # 占位 -> 真实 worker 二进制（flag 解析 + bootstrap.Builtins + Agent.Run）
cmd/rsi-web/main.go              # +Dispatcher 创建 + 周期 DetectFailures/RequeueExpiredJobs + 路由注册 + Runner.SetDispatcher
```

> 铁律检查：`internal/controlplane` 新增 import 仅为 `internal/worker`（核心包），**不引入任何领域包**（starrocks/pulsar 等仍只在 bootstrap/cmd 收敛）。`internal/optimizer` 不 import `worker`（接口用 `adapter`/`benchmark` 类型定义，由 controlplane 提供实现），保持依赖方向干净。

---

### 3. Data Structures and Interfaces

```mermaid
classDiagram
    class Manager {
        -mu sync.RWMutex
        -workers map~string,Worker~
        -leases map~string,Lease~
        -leaseTTL time.Duration
        +Register(w *Worker) error
        +Heartbeat(workerID string) error
        +Get(workerID string) (*Worker, error)
        +List() []*Worker
        +DetectFailures() []string
        +Assign(workerID, jobID string, req Requirements) (*Lease, error)
        +RenewLease(leaseID string) error
        +ExpiredLeases() []Lease
        +ReleaseLease(leaseID string) error
        +SetStatus(workerID string, s WorkerStatus) error
        +ActiveLeaseCount(workerID string) int
        +LeasesForWorker(workerID string) []Lease
    }

    class Worker {
        +ID string
        +Status WorkerStatus
        +Resources Resources
        +Capabilities []string
        +Labels map~string,string~
        +LastHeartbeat time.Time
    }

    class Lease {
        +LeaseID string
        +JobID string
        +WorkerID string
        +CPU int
        +MemoryMB int
        +ExpiresAt time.Time
    }

    class JobSpec {
        +JobID string
        +IdempotencyKey string
        +Attempt int
        +ExperimentID string
        +CandidateID string
        +TaskID string
        +ProgramID string
        +AdapterID string
        +AdapterVersion string
        +Configuration map~string,interface~
        +Workload benchmark.Workload
        +Rounds int
        +SandboxLimits sandbox.Limits
        +Source SourceRef
        +Requirements Requirements
    }

    class SourceRef {
        +Type string
        +WorkDir string
        +Command string
    }

    class Job {
        +Spec JobSpec
        +Status JobStatus
        +WorkerID string
        +LeaseID string
        +Attempt int
        +IdempotencyKey string
        +Result *benchmark.BenchmarkResult
        +Err string
    }

    class Dispatcher {
        -mgr *Manager
        -mu sync.Mutex
        -jobs map~string,Job~
        -queue []string
        +NewDispatcher(mgr *Manager) *Dispatcher
        +Enqueue(spec JobSpec) (*Job, error)
        +EnqueueBatch(specs []JobSpec) ([]*Job, error)
        +Claim(workerID string) (*JobSpec, *Lease, bool, error)
        +Complete(rep ResultReport) (ResultAck, error)
        +RequeueExpiredJobs() []string
        +HasOnlineWorker() bool
        +ListJobs(workerID string, status JobStatus) []*Job
        +DispatchAndWait(ctx context.Context, spec JobSpec) (*benchmark.BenchmarkResult, error)
    }

    class Client {
        -baseURL string
        -token string
        -hc *http.Client
        +NewClient(baseURL, token string) *Client
        +Register(req RegisterRequest) (*RegisterResponse, error)
        +Heartbeat(workerID string, res *Resources) (*HeartbeatResponse, error)
        +Claim(workerID string) (*ClaimResponse, error)
        +ReportResult(workerID string, rep ResultReport) (*ResultAck, error)
    }

    class Executor {
        -resolve func(adapterID string) (adapter.Adapter, error)
        +NewExecutor(resolve func(string)(adapter.Adapter, error)) *Executor
        +Run(spec JobSpec) (*benchmark.BenchmarkResult, error)
    }

    class Agent {
        -cfg AgentConfig
        -client *Client
        -exec *Executor
        +NewAgent(cfg AgentConfig) *Agent
        +Run(ctx context.Context) error
    }

    class ResultReport {
        +WorkerID string
        +JobID string
        +LeaseID string
        +Attempt int
        +IdempotencyKey string
        +Result *benchmark.BenchmarkResult
        +Error string
    }

    class ResultAck {
        +Acknowledged bool
        +Duplicate bool
        +StaleLease bool
    }

    class Runner {
        +dispatcher *worker.Dispatcher
        +SetDispatcher(d *Dispatcher)
        +distributedBenchRunner(a, be, wl) optimizer.BenchRunner
    }

    class agentRunner {
        +dispatcher *worker.Dispatcher
        +SetDispatcher(d *Dispatcher)
        +runCandidate(actx, jobID) (*BenchmarkResult, error)
    }

    class BenchRunner {
        <<interface>>
        +Run(actx *adapter.Context, spec benchmark.RunSpec) (*benchmark.BenchmarkResult, error)
    }

    Manager "1" o-- "*" Worker : 注册表
    Manager "1" o-- "*" Lease : 租约
    Dispatcher "1" *-- "*" Job : 队列
    Dispatcher "1" --> "1" Manager : Assign/ReleaseLease/ExpiredLeases
    Job "1" *-- "1" JobSpec
    JobSpec "1" *-- "1" SourceRef
    Client ..> ResultReport : 发送
    Dispatcher ..> ResultAck : 返回
    Executor ..> JobSpec : 消费
    Agent "1" *-- "1" Client
    Agent "1" *-- "1" Executor
    Runner ..> BenchRunner : 注入
    agentRunner ..> Dispatcher : 使用
    Runner ..> Dispatcher : 使用
```

> 注：`ResultReport` 复用 `benchmark.BenchmarkResult` 作为 `result` 字段（同一份 `internal/benchmark` 类型两侧共享，避免镜像 struct 失真）。`JobSpec.Workload` 复用 `benchmark.Workload`，`JobSpec.SandboxLimits` 复用 `sandbox.Limits`。

#### 3.1 关键 Go 签名（精确）

```go
// ---- internal/worker/job.go ----
type JobStatus string
const (
    JobPending   JobStatus = "PENDING"
    JobClaimed   JobStatus = "CLAIMED"
    JobSucceeded JobStatus = "SUCCEEDED"
    JobFailed    JobStatus = "FAILED"
)

type SourceRef struct {
    Type    string `json:"type"`      // P0 恒为 "local"（本机共享文件系统）；P1 增 "bundle"
    WorkDir string `json:"work_dir"`  // 目标程序工作目录
    Command string `json:"command"`   // 目标程序可执行路径（P0 本机共享）
}

type JobSpec struct {
    JobID          string                 `json:"job_id,omitempty"`
    IdempotencyKey string                 `json:"idempotency_key,omitempty"`
    Attempt        int                    `json:"attempt,omitempty"`
    ExperimentID   string                 `json:"experiment_id"`
    CandidateID    string                 `json:"candidate_id,omitempty"`
    TaskID         string                 `json:"task_id"`
    ProgramID      string                 `json:"program_id"`
    AdapterID      string                 `json:"adapter_id"`             // 真实 manifest AdapterID（如 "go-adapter"）
    AdapterVersion string                 `json:"adapter_version,omitempty"`
    Configuration  map[string]interface{} `json:"configuration,omitempty"` // 已应用的候选配置（不含 command）
    Workload       benchmark.Workload     `json:"workload"`
    Rounds         int                    `json:"rounds"`
    SandboxLimits  sandbox.Limits         `json:"sandbox_limits,omitempty"`
    Source         SourceRef              `json:"source"`
    Requirements   Requirements           `json:"requirements"`
}

type Job struct {
    Spec       JobSpec
    Status     JobStatus
    WorkerID   string
    LeaseID    string
    Attempt    int
    IdempotencyKey string
    Result     *benchmark.BenchmarkResult
    Err        string
    done       chan struct{} // 等待终端态的通道（不序列化）
}

type ClaimResponse struct {
    Assigned bool     `json:"assigned"`
    Spec     *JobSpec `json:"spec,omitempty"`
    Lease    *Lease   `json:"lease,omitempty"`
}

type ResultReport struct {
    WorkerID       string                     `json:"worker_id"`
    JobID          string                     `json:"job_id"`
    LeaseID        string                     `json:"lease_id"`
    Attempt        int                        `json:"attempt"`
    IdempotencyKey string                     `json:"idempotency_key,omitempty"`
    Result         *benchmark.BenchmarkResult `json:"result,omitempty"`
    Error          string                     `json:"error,omitempty"` // 执行基础设施失败
}

type ResultAck struct {
    Acknowledged bool `json:"acknowledged"`
    Duplicate    bool `json:"duplicate"`
    StaleLease   bool `json:"stale_lease,omitempty"`
}

// NewJobSpec 由执行上下文 + RunSpec 组装分发单元；JobID 留空由 Enqueue 生成。
func NewJobSpec(actx *adapter.Context, rs benchmark.RunSpec, wl benchmark.Workload,
    rounds int, req Requirements) JobSpec

// ---- internal/worker/dispatcher.go ----
type Dispatcher struct { /* ... */ }
func NewDispatcher(mgr *Manager) *Dispatcher
func (d *Dispatcher) Enqueue(spec JobSpec) (*Job, error)
func (d *Dispatcher) EnqueueBatch(specs []JobSpec) ([]*Job, error)
func (d *Dispatcher) Claim(workerID string) (*JobSpec, *Lease, bool, error)
func (d *Dispatcher) Complete(rep ResultReport) (ResultAck, error)
func (d *Dispatcher) RequeueExpiredJobs() []string
func (d *Dispatcher) HasOnlineWorker() bool
func (d *Dispatcher) ListJobs(workerID string, status JobStatus) []*Job
func (d *Dispatcher) DispatchAndWait(ctx context.Context, spec JobSpec) (*benchmark.BenchmarkResult, error)

// ---- internal/worker/client.go ----
type Client struct { /* ... */ }
func NewClient(baseURL, token string) *Client
func (c *Client) Register(req RegisterRequest) (*RegisterResponse, error)
func (c *Client) Heartbeat(workerID string, res *Resources) (*HeartbeatResponse, error)
func (c *Client) Claim(workerID string) (*ClaimResponse, error)
func (c *Client) ReportResult(workerID string, rep ResultReport) (*ResultAck, error)

// ---- internal/worker/executor.go ----
type Executor struct { /* ... */ }
func NewExecutor(resolve func(adapterID string) (adapter.Adapter, error)) *Executor
func (e *Executor) Run(spec JobSpec) (*benchmark.BenchmarkResult, error)

// ---- internal/worker/agent.go ----
type AgentConfig struct {
    ServerURL, WorkerID, Token string
    Resources                  Resources
    Capabilities               []string
    Labels                     map[string]string
    HeartbeatInterval          time.Duration
    PollInterval               time.Duration
    ResolveAdapter             func(adapterID string) (adapter.Adapter, error)
}
type Agent struct { /* ... */ }
func NewAgent(cfg AgentConfig) *Agent
func (a *Agent) Run(ctx context.Context) error

// ---- internal/optimizer/engine.go（增量） ----
type BenchRunner interface {
    Run(actx *adapter.Context, spec benchmark.RunSpec) (*benchmark.BenchmarkResult, error)
}
func (e *Engine) SetBenchRunner(br BenchRunner)

// ---- internal/worker/worker.go（增量） ----
const CapRemoteExec = "remote_exec" // 仅独立 rsi-worker 进程声明；进程内 local-worker 不声明
func (m *Manager) SetStatus(workerID string, s WorkerStatus) error
func (m *Manager) ActiveLeaseCount(workerID string) int
func (m *Manager) LeasesForWorker(workerID string) []Lease

// ---- internal/benchmark/benchmark.go（增量） ----
func (e *Engine) Rounds() int

// ---- internal/adapter/goadapter/goadapter.go（增量） ----
func (g *GoAdapter) SetSandboxLimits(l sandbox.Limits) // 供 worker 注入 job 的 sandbox_limits
```

#### 3.2 HTTP 契约（版本化 JSON，`/api/v1`）

所有写端点挂 `RequireAuth` 语义之上、P0 用共享 token（`X-Worker-Token`，见 §6）。错误统一 `{"error":"..."}`。

**`POST /api/v1/workers/register`**

```json
// 请求
{ "worker_id":"w-1",
  "resources":{"cpu_total":8,"cpu_available":8,"memory_total_mb":16384,"memory_available_mb":16384},
  "capabilities":["go","cpp","java","remote_exec"],
  "labels":{"host":"mac-1","transport":"http"} }
// 200
{ "status":"OK", "worker_id":"w-1", "lease_ttl_seconds":60 }
```

**`POST /api/v1/workers/{worker_id}/heartbeat`**

```json
// 请求（resources 可选，用于刷新资源占用）
{ "resources":{"cpu_available":7,"memory_available_mb":15000} }
// 200（顺带续租该 worker 名下未过期 lease，P0 隐式续约）
{ "status":"OK", "worker_id":"w-1", "renewed_lease_ids":["lease-abc"] }
```

**`POST /api/v1/workers/{worker_id}/claim`**

```json
// 请求：空 body
// 有可调度任务 → 200
{ "assigned":true,
  "spec":{ "job_id":"job-1","idempotency_key":"job-1-attempt-1","attempt":1,
           "experiment_id":"task-1-exp","candidate_id":"{...}","task_id":"task-1",
           "program_id":"go-demo","adapter_id":"go-adapter","adapter_version":"1.0.0",
           "configuration":{"workers":8,"buffer_size":0,"size":1000000},
           "workload":{"workload_id":"wl-1","warmup_seconds":1,"concurrency":0,"request_rate":0,"duration_seconds":0},
           "rounds":3,
           "sandbox_limits":{"timeout_seconds":30},
           "source":{"type":"local","work_dir":"/path/to/rsip","command":"/tmp/rsi-demo-xxx/go-demo"},
           "requirements":{"cpu":1,"memory_mb":512,"capabilities":["go"]} },
  "lease":{ "lease_id":"lease-abc","job_id":"job-1","worker_id":"w-1",
            "cpu":1,"memory_mb":512,"expires_at":"2026-12-01T10:00:30Z" } }
// 无任务 → 200（明确空，非错误）
{ "assigned":false }
```

**`POST /api/v1/workers/{worker_id}/jobs/{job_id}/result`**

```json
// 请求
{ "worker_id":"w-1","job_id":"job-1","lease_id":"lease-abc","attempt":1,
  "idempotency_key":"job-1-attempt-1",
  "result":{ "benchmark_result_id":"bench-...","status":"COMPLETED",
             "metrics":{"cpu_seconds":{"mean":0.12,"median":0.11,"stddev":0.01,"values":[...]}},
             "correctness":{"passed":true,"checked_records":0,"failed_records":0},
             "rounds":3,
             "experiment_id":"task-1-exp","candidate_id":"{...}","task_id":"task-1",
             "program_id":"go-demo","adapter_id":"go-adapter","workload_id":"wl-1",
             "configuration":{...} } }
// 200（幂等：重复回传 duplicate=true，不二次释放 lease）
{ "acknowledged":true, "duplicate":false }
```

**只读视图（P0 补齐，复用内存态）**

```
GET /api/workers                              # 已有，保留（workerManager.List()）
GET /api/v1/workers/{worker_id}/jobs          # 该 worker 认领的 job + lease 状态（排障）
GET /api/v1/jobs?status=PENDING               # 队列视图（可选，看积压/重排）
```

---

### 4. Program Call Flow

#### 4.1 主流程：注册 → 心跳 → claim → 执行 → result → 平台写回

```mermaid
sequenceDiagram
    autonumber
    participant W as rsi-worker(进程)
    participant S as Gin /api/v1
    participant D as Dispatcher
    participant M as Manager
    participant E as Executor(sandbox+benchmark)
    participant R as Runner(等待方)

    W->>S: POST /workers/register
    S->>M: Register(w)
    M-->>S: OK(快照落 worker_registry)
    S-->>W: {status:OK, lease_ttl_seconds}

    loop 每 heartbeat_interval
        W->>S: POST /workers/{id}/heartbeat
        S->>M: Heartbeat + RenewLease(活跃lease)
        S-->>W: {status:OK, renewed_lease_ids}
    end

    R->>D: DispatchAndWait(JobSpec) [候选评价入队]
    D->>D: Enqueue -> PENDING 入队
    D-->>R: (挂起等待 JobID 终端态)

    W->>S: POST /workers/{id}/claim
    S->>D: Claim(worker_id)
    D->>M: Assign(worker_id, job_id, requirements)
    M-->>D: Lease(lease_id, expires_at)
    D-->>S: {assigned:true, spec, lease}
    S-->>W: spec + lease

    W->>E: Executor.Run(spec)
    E->>E: resolve adapter -> ApplyConfiguration -> RunBenchmark(sandbox)
    E-->>W: BenchmarkResult

    W->>S: POST /workers/{id}/jobs/{job_id}/result
    S->>D: Complete(report)
    D->>D: 校验 lease 归属 + 幂等去重
    D->>M: ReleaseLease(lease_id)
    D-->>R: 唤醒等待方(返回 BenchmarkResult)
    D-->>S: {acknowledged:true}
    S-->>W: ack

    R->>R: Evaluate -> BuildReport -> SaveOutcome（既有链路）
```

#### 4.2 故障场景：w-1 死 → w-2 接管

```mermaid
sequenceDiagram
    autonumber
    participant W1 as w-1(被杀)
    participant W2 as w-2
    participant C as 控制面周期任务
    participant D as Dispatcher
    participant M as Manager
    participant R as Runner(等待方)

    Note over W1,M: w-1 已 claim job-1 并持 lease-1，执行中被 kill
    R->>D: DispatchAndWait(job-1) 挂起等待

    loop 每 10s
        C->>M: DetectFailures()
        M-->>C: [w-1] (心跳超时->OFFLINE)
        C->>D: RequeueExpiredJobs()
        D->>M: ExpiredLeases()
        M-->>D: [lease-1]
        D->>D: job-1 -> PENDING, attempt=2, 新 idempotency_key, 重新入队
        Note over R: 等待方继续等同一 JobID（不唤醒、不回退）
    end

    W2->>D: Claim(w-2)
    D->>M: Assign(w-2, job-1)
    M-->>D: lease-2
    D-->>W2: spec(attempt=2) + lease-2
    W2->>W2: Executor.Run(spec)
    W2->>D: Complete(report, lease-2)
    D->>M: ReleaseLease(lease-2)
    D-->>R: 返回 BenchmarkResult
    R->>R: 任务推进 -> COMPLETED
```

---

### 5. Anything UNCLEAR（待明确事项 + 已做假设）

1. **租约/心跳默认值**：P0 取 `leaseTTL=60s`、`heartbeat_interval=10s`、`poll_interval=2s`（均可 flag 配置）。假设认可。
2. **规则化路径是否「批量并行派发」**：P0 主流程用「逐候选入队 + `DispatchAndWait` 同步等待」（保持 `optimizer.Engine` 循环结构不变，不重写 optimizer）；「K 个候选同时入队、2 worker 并发认领不同 job」由 `Dispatcher.EnqueueBatch` + 跨进程集成测试在**调度层**证明。优化器一轮 K 候选的批量并行派发留 P1（需改 Engine 候选循环为 batch+collect）。假设认可此边界。
3. **目标程序二进制跨进程可达**：P0 依赖「平台 `buildDemo()` 产物绝对路径」写入 `JobSpec.Source.Command`，worker 与平台共享同一文件系统。跨机/不同用户权限在 P1 用 source bundle 解决。假设认可。
4. **sandbox 限制注入**：P0 通过 `goadapter.SetSandboxLimits` 注入 job 的 `sandbox_limits`；其余 adapter 暂用自身默认 sandbox（与进程内同构）。假设认可。
5. **baseline 是否也走分布式**：P0 baseline 保持进程内（正确性门禁，更稳），只有**候选评价**走分布式通道。假设认可。

---

## Part B：任务分解

### 6. Required Packages

```
# 无新增第三方依赖（复用既有 Gin + 标准库 net/http/encoding/json）
- github.com/gin-gonic/gin@v1.10.0   # 已存在，worker 协议端点复用
# worker 客户端用标准库 net/http，无需新依赖；CGO_ENABLED=0 不变
```

### 7. Task List（有序 + 依赖，可独立验收）

| Task | 名称 | 文件 | 依赖 | 优先级 |
|---|---|---|---|---|
| T01 | Worker 协议契约 + 客户端库（数据层/协议层） | `internal/worker/job.go`、`internal/worker/protocol.go`、`internal/worker/client.go`、`internal/worker/client_test.go` | — | P0 |
| T02 | 控制面 Dispatcher（队列 + 租约 + 幂等 + 故障重排） | `internal/worker/dispatcher.go`、`internal/worker/worker.go`（+常量/辅助方法）、`internal/worker/dispatcher_test.go` | T01 | P0 |
| T03 | Worker 执行引擎 + `rsi-worker` 主循环 | `internal/worker/executor.go`、`internal/worker/agent.go`、`cmd/rsi-worker/main.go`、`internal/benchmark/benchmark.go`（Rounds）、`internal/adapter/goadapter/goadapter.go`（SetSandboxLimits）、`internal/worker/executor_test.go`、`internal/worker/agent_test.go` | T01 | P0 |
| T04 | 控制面 HTTP 服务端 + 回退路径接线 | `internal/controlplane/worker_handler.go`、`internal/controlplane/worker_handler_test.go`、`internal/optimizer/engine.go`（BenchRunner）、`internal/agent/agent.go`（runCandidate 回退）、`internal/controlplane/runner.go`（SetDispatcher + distributedBenchRunner）、`cmd/rsi-web/main.go`（Dispatcher + 周期重排 + 路由 + SetDispatcher） | T02 | P0 |
| T05 | 跨进程集成验证（真分布式 + 故障接管） | `internal/worker/testharness_test.go`、`internal/worker/dispatch_integration_test.go`、`internal/controlplane/worker_handler_test.go`（端到端补充） | T03, T04 | P0 |

> 「最小可验证闭环」= **T01→T04**（可 `go run ./cmd/rsi-worker` + curl 手工验证 register→heartbeat→claim→result）。**T05** 把「真分布式（跨进程）」固化为自动化证据 + 故障接管。

#### 各任务验收要点

- **T01**：`go test ./internal/worker -run Client` 通过；契约 struct 与 PRD §3.0 字段一一对应；`NewJobSpec` 组装正确。
- **T02**：`dispatcher_test.go` 覆盖：K 入队 FIFO 顺序、Claim 无重复认领、Assign 扣资源/ReleaseLease 归还、重复 result 幂等、`RequeueExpiredJobs` 过期租约 job 回队列（attempt+1）。
- **T03**：`go run ./cmd/rsi-worker --server http://127.0.0.1:8088 --worker-id w-1` 能注册并心跳；`executor_test.go` 用 go-demo 跑通正确性→预热→N 轮→统计；sandbox 超时/崩溃不拖垮 worker 主循环。
- **T04**：`worker_handler_test.go`（httptest）依次 register→heartbeat→claim→result 无 500、内存态与 `worker_registry` 一致、同 id 重复 register 幂等、无任务 claim 返回空；`agent.runCandidate`/`runner.distributedBenchRunner` 在 `HasOnlineWorker()==false` 时回退进程内（6 程序回归不变）。
- **T05**：`dispatch_integration_test.go` 构建并启动 **2 个真实 `rsi-worker` OS 进程**（非 goroutine），证明跨进程；kill w-1 后 w-2 在 lease 过期后接管、任务最终 COMPLETED。

### 8. Shared Knowledge（跨任务共享约定）

```
- 协议版本化 JSON：/api/v1；非 2xx 统一 {"error":"..."}
- At-least-once + 幂等：job_id 为等待/去重键；attempt + idempotency_key 表达重试代次；lease_id 是归属校验权威
- lease TTL 服务端权威（默认 60s），worker heartbeat(10s) < TTL；P0 用 heartbeat 隐式续租
- 远端 worker 判别：capability "remote_exec"（仅 rsi-worker 进程声明；local-worker/replay-worker 不声明）
- P0 目标程序跨进程可达 = 共享文件系统：JobSpec.Source{type:"local", work_dir, command}
- P0 鉴权：共享 token（X-Worker-Token，RSI_WORKER_TOKEN 环境变量），默认空 token + 127.0.0.1
- Job 队列/lease 均内存态（平台重启后 runner 任务内存态一并丢失、重跑）；worker_registry 仍落库
- 铁律：controlplane 不 import 领域包；optimizer 不 import worker（接口用 adapter/benchmark 类型）；CGO_ENABLED=0
- 执行原语复用：worker 侧 resolve adapter 用 bootstrap.Builtins()，run 走 benchmark.Engine.RunBenchmark + sandbox
```

### 9. Task Dependency Graph

```mermaid
graph TD
    T01[T01 协议契约+客户端]
    T02[T02 Dispatcher]
    T03[T03 Worker执行引擎+主循环]
    T04[T04 HTTP服务端+回退接线]
    T05[T05 跨进程集成验证]

    T01 --> T02
    T01 --> T03
    T02 --> T04
    T03 --> T05
    T04 --> T05
```

---

## 附：对 PRD §6 五个待确认问题的决策

1. **目标程序源码/依赖如何到达 worker** → **认可「P0 本机共享文件系统」**：`JobSpec.Source.Type="local"`，`Command`=绝对二进制路径、`WorkDir`=共享工作目录；P1 再引入 source bundle / 对象存储。
2. **worker 鉴权** → **P0 共享 token + 127.0.0.1**：`X-Worker-Token`（`RSI_WORKER_TOKEN`，默认空），不上 mTLS；P1 接正式鉴权。
3. **结果回传内容边界** → **够**：P0 只回传 `BenchmarkResult`（metrics 摘要 + correctness + rounds）；stdout/stderr/profile P1 走 `internal/artifact`。
4. **调度策略范围** → **是**：P0 只做 FIFO + 能力/资源匹配（复用 `Assign`）；优先级/独占/预算 P1/P2。
5. **Job 队列落库 vs 内存** → **P0 内存**：与「lease 不持久化」一致，平台重启后在途 job 随 runner 内存态一并失效、重跑；P1 落库。

---

## 附：回退路径设计（精确判断点与代码位置）

| 判断点 | 代码位置 | 逻辑 |
|---|---|---|
| LLM Agent 候选评价 | `internal/agent/agent.go::runCandidate`（新增） | `dispatcher==nil || !dispatcher.HasOnlineWorker()` → 直接走既有 `runExperiment`（进程内 bench，含 workerMgr 记账）；`DispatchAndWait` 返回 error（超时/基础设施）→ emit 后 `continue` 跳过该候选（与现有 `berr!=nil` 分支同语义） |
| 规则化候选评价 | `internal/controlplane/runner.go::distributedBenchRunner`（新增闭包，注入 `optimizer.Engine.SetBenchRunner`） | 无 dispatcher / 无在线远端 worker → `be.RunBenchmark`（进程内）；分发 error → emit + `be.RunBenchmark`（进程内兜底） |
| 基线采集 | `internal/agent/agent.go::runBaseline`、`internal/optimizer/engine.go::runBaseline` | **恒进程内**（正确性门禁更稳，不路由远端） |
| 源码优化 | `internal/agent/agent.go::runSourceOptimization` | **恒进程内**（涉及 worktree/构建/测试，P0 不分布式） |

> 关键：`worker.Manager` 仍是调度权威——进程内兜底也经 `Assign/ReleaseLease` 记账；远端 worker 额外经 `Dispatcher`（内部仍调 `Manager.Assign/ReleaseLease/ExpiredLeases`）。两者共存、可回退，6 程序回归与既有单测不破坏。
