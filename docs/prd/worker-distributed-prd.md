# PRD：Worker 真正分布式执行（从「进程内模拟」到「多进程/多机可横向扩展」）

> 本 PRD 描述 RSI 平台「执行能力横向扩展」能力补强：把 Worker 从「平台进程内 goroutine 模拟」升级为「独立 Worker 进程 + 平台跨进程调度」的真实分布式执行闭环。
> 上游代码事实（已核实）：
> - `internal/worker/worker.go`：纯进程内 `Manager`（`sync.RWMutex` + 内存 map），已有完整的注册/心跳/租约/故障检测/调度（Register/Heartbeat/Get/List/ListByCapability/DetectFailures/Assign/RenewLease/ExpiredLeases/ReleaseLease）**逻辑，但零网络**——没有 grpc/http/Listen/Dial/rpc。
> - `internal/worker/persist.go`：注册信息已落库（`worker_registry` 表 + 重启标记 OFFLINE），只解决「注册名单跨重启」，不解决「跨进程/跨机执行」。
> - `internal/controlplane/runner.go` + `internal/agent/agent.go::runExperiment`：执行链路在平台进程内；`runExperiment` 已走「DetectFailures → Assign(租约) → ReleaseLease」生命周期，但最终 `bench.RunBenchmark` 是**进程内直连**，Worker 只是记账。
> - `internal/sandbox/sandbox.go`：目标程序进程隔离（超时/进程组 kill/工作目录/CPU+MaxRSS 采集）。
> - `internal/benchmark/benchmark.go`、`internal/experiment/experiment.go`（Experiment/Job 状态机）：执行原语，未与网络调度连通。
> - `cmd/rsi-web/main.go`：composition root，硬编码注册 `local-worker`/`replay-worker` + 心跳 goroutine，`runner.SetWorkerScheduler(workerManager, "local-worker")`；已有只读 `GET /api/workers`。
> - `cmd/rsi-worker/main.go`：占位（`待 P3 阶段实现实验执行能力`）。
> - 设计文档 `docs/design/ExperimentPlane...md` §5.3/§16/§22、`docs/archive/superseded/AdapterSDKAndExperimentWorker...md` §5/§6/§8。
> 分支：`feature/worker-distributed`。

---

## 0. 项目信息

| 项 | 内容 |
|---|---|
| Language | 中文（与需求一致） |
| Programming Language | Go 1.22 + Gin + GORM/PostgreSQL（后端 `internal/` + `cmd/`）；前端无强依赖 |
| Project Name | `worker-distributed` |
| 原始需求复述 | 把 Worker 从「进程内模拟」升级为「真正分布式执行」：存在独立的 Worker 进程（可多个、可跨机），通过协议向平台注册、周期心跳、领取任务（lease）、在 sandbox 中执行目标程序的优化实验、回传结果；平台据此跨节点调度、故障检测与任务恢复，使「执行」可横向扩展到多机器/多进程。 |

---

## 1. 产品目标

**一句话**：让「执行」从平台进程内的 goroutine 模拟，变成可独立部署、可横向扩展的 Worker 进程，平台与 Worker 通过标准协议完成「注册 → 心跳 → 领任务 → 执行 → 回传结果」的分布式闭环。

**三条可衡量目标**：

1. **最小分布式闭环（P0 验收）**：一台机器上「1 个平台进程 + N（N≥2）个独立 `rsi-worker` 进程」，能完成注册、心跳、领取至少一个 benchmark 任务、在 sandbox 中真实执行目标程序、回传结果，平台在**不共享内存**的前提下看到任务结果与各 worker 状态/资源变化。
2. **执行可横向扩展**：同一任务的不同候选（candidate）评价可由多个 worker 并行认领执行，新增一个 worker 进程即自动注册进池、可被调度，无需改平台代码或重启平台。
3. **可恢复**：worker 心跳超时被平台判 OFFLINE、其未完成 lease 过期后，任务自动回到可调度队列、可被其他 worker 重新认领（故障检测 + 任务恢复闭环，复用已有 `worker.Manager.DetectFailures/ExpiredLeases` 与 `experiment.Manager` 重试语义）。

---

## 2. 用户故事

1. **作为平台运维/开发者**，我要能在一台机器（或后续多台）上启动独立的 `rsi-worker` 进程，它自动向平台注册并持续心跳，**这样**我把算力「接入」平台即可扩容执行能力，不必改动平台主进程。
2. **作为平台使用者**，我要在提交优化任务后看到候选评价由「真实的远端 Worker」执行并回传结果（`GET /api/workers` 能对应看到该 worker 的 BUSY/READY 状态与资源占用），**这样**我能确信调优结论来自独立、可复现的执行环境，而非平台进程内的模拟。
3. **作为平台开发者**，我要复用现有 `worker.Manager`（租约/调度）、`sandbox`（隔离）、`benchmark`（执行）、`experiment`（Job 状态机）这些原语来构建 worker 服务端与 `rsi-worker` 客户端，**这样**分布式执行不重写执行引擎、只补「网络传输 + 客户端进程」这一层。
4. **作为平台使用者**，我要在某个 worker 掉线后看到任务被自动转派给其他在线 worker 继续执行（而非卡死或丢失），**这样**单个节点故障不会让整次优化失败。

---

## 3. 需求池（带验收标准）

### 3.0 P0 定义：最小可验证分布式闭环

> 一句话：一个独立 `rsi-worker` 进程 + 平台，能 **注册 → 心跳 → 领一个 benchmark 任务 → 在 sandbox 中执行目标程序 → 回传结果 → 平台跨进程看到结果与 worker 状态**；并补上「心跳超时判离线 + lease 过期任务可被重新认领」的故障闭环。

### P0 —— 必须（Must Have）

#### P0-1 控制面 Worker HTTP 服务端（register / heartbeat / claim / result）

- 描述：在现有 Gin 服务（`cmd/rsi-web` composition root）上新增 worker 控制协议端点，后端复用现有 `worker.Manager`（注册/心跳/租约/故障检测）与新增的「Job 队列/分发」逻辑。端点（纯 JSON，挂 `/api/v1`，复用现有 auth/audit 中间件；P0 本地可先允许共享 token）：
  - `POST /api/v1/workers/register`：幂等注册/更新 worker（id、status、resources、capabilities、labels）→ `worker.Manager.Register`。
  - `POST /api/v1/workers/{worker_id}/heartbeat`：心跳（顺带续租，见 P0-2）→ `worker.Manager.Heartbeat`。
  - `POST /api/v1/workers/{worker_id}/claim`：worker 领取任务 → 后端 `Assign`（能力/资源匹配）并返回 job spec（program/adapter/候选配置/workload/rounds/limits/source 位置）或「无任务」。
  - `POST /api/v1/workers/{worker_id}/jobs/{job_id}/result`：回传结果 → 写回 runner 候选评价 + `ReleaseLease`。
  - 保留现有只读 `GET /api/workers`（返回 `workerManager.List()`）。
- 验收标准：
  - 用 curl/测试脚本依次调用 register→heartbeat→claim→result，无 500，且 `worker.Manager` 内存态与 `worker_registry` 表状态一致。
  - `register` 同 id 重复调用幂等（不产生重复、状态更新正确）。
  - `claim` 在无在线满足能力 worker 或无待分派任务时返回明确「空」而非错误，且不扣减资源。
  - 协议为版本化 JSON（`/api/v1`），错误统一 `{"error":"..."}`。

#### P0-2 `cmd/rsi-worker` 独立二进制 + 客户端循环

- 描述：把 `cmd/rsi-worker/main.go` 从占位实现为可运行的 worker 进程。启动读取配置（平台地址、worker_id、资源/能力/标签、心跳间隔、leaseTTL），执行「注册 → 心跳 loop → claim loop」：
  - 启动即 `register`（含从本机采集的资源：CPU 核数/可用、内存总量/可用；P0 可用固定值/`runtime.NumCPU()` 兜底）。
  - 心跳 goroutine：周期 `heartbeat`（间隔 < leaseTTL）。
  - claim loop：空闲时 `claim` 领取任务 → 执行（P0-3）→ 回传结果（P0-4）→ 归还 lease；无任务时退避后重试。
- 验收标准：
  - `go run ./cmd/rsi-worker --server http://127.0.0.1:8080 --worker-id w-1 ...` 启动后，平台 `GET /api/workers` 立即出现 `w-1`（READY）。
  - 杀死 worker 进程且不再心跳，超过 leaseTTL 后 `GET /api/workers` 中 `w-1` 变为 OFFLINE。
  - worker 重启后自动重注册、恢复 READY（`worker_registry` 表中该 id 状态从 OFFLINE 回 READY）。

#### P0-3 任务入队 + 租约分发（粒度 = 一个 benchmark run）

- 描述：把「一个候选（candidate）的完整 benchmark 评价」定义为最小分发单元（对齐 `benchmark.RunSpec` + `experiment.Job(JobTypeBenchmark)`，含正确性前后检查 + 预热 + N 轮采集）。控制面（runner/optimizer）生成候选后，将评价请求入队为 Job；worker `claim` 时后端 `Assign` 分配 lease 并返回 job spec。
- 验收标准：
  - 一个优化任务产生 K 个候选 → 产生 K 个可认领 Job；两个 worker 并发 claim 能各自拿到不同 Job（无重复认领）。
  - `Assign` 扣减该 worker 可用 CPU/内存；`ReleaseLease` 后归还（复用现有逻辑，已有单测覆盖）。
  - job spec 含：`job_id / lease_id / experiment_id / candidate_id / program_id / adapter_id / adapter_version / configuration / workload{id,warmup_seconds,concurrency,...} / rounds / sandbox_limits / source 引用`（版本化 JSON，见 `AdapterSDK...md` §7.1 Experiment Specification）。

#### P0-4 worker 端真实执行（复用 sandbox + benchmark + adapter）

- 描述：worker 领到 job spec 后，复用 `internal/adapter`（goadapter/pyadapter 注册表）+ `internal/benchmark.Engine.RunBenchmark` 执行目标程序；目标程序进程落 `internal/sandbox.Sandbox`（超时/进程组 kill/工作目录/CPU+MaxRSS 采集）。产出 `benchmark.BenchmarkResult`（metrics 统计 + correctness + rounds）。
- 验收标准：
  - 对一个已接入的 Go 程序，worker 能在自己的进程空间跑通「正确性前置检查 → 预热 → N 轮采集 → 统计 → 正确性后置检查」，得到与平台进程内执行**统计口径一致**的 metrics（均值/中位数/标准差）。
  - 目标程序超时/崩溃被 sandbox 捕获（`TimedOut`/非零退出码），不拖垮 worker 主进程，worker 能继续 claim 下一个任务。

#### P0-5 结果回传 + 写回平台 + 跨进程可见

- 描述：worker `result` 回传 `BenchmarkResult`（含 worker_id/lease_id/job_id，用于对账与幂等去重）；控制面校验 lease 归属后：`ReleaseLease` + 把结果写回 runner 的候选评价（复用 `reportFromOptimizer`/`persister.SaveOutcome` 链路）→ 任务推进/COMPLETED。
- 验收标准：
  - 任务 COMPLETED 后，平台 `GET /api/optimization/tasks/:id` 能看到来自远端 worker 的候选 metrics（与 worker 本地 stdout 一致）。
  - 同一 result 重复回传幂等（按 `job_id` 去重，不重复写评价、不二次释放 lease）。
  - 回传过程中 lease 过期/worker 已离线 → 平台拒绝/忽略并触发任务重排（见 P0-6），不污染结果。

#### P0-6 故障检测 + 任务恢复闭环

- 描述：控制面周期 `DetectFailures()`（复用）把心跳超时 worker 置 OFFLINE；`ExpiredLeases()` 把过期 lease 对应 Job 重置为可重调度（对齐 `experiment.Manager` 的 `JobLeaseExpired/JobLost` 可重试语义），重新进入队列供其他 worker 认领。
- 验收标准：
  - 本机起 2 个 worker，w-1 认领任务后被杀 → lease 过期 → Job 回到队列 → w-2 能认领并完成，任务最终 COMPLETED。
  - 重复恢复不产生重复结果（idempotency_key/attempt 语义，对齐 `experiment.Job.IdempotencyKey`）。

### P1 —— 应该（Should Have）

- **跨机器执行**：同一套 HTTP 协议支持 worker 部署到另一台主机（平台地址可达），补 source/artifact 跨机传输（见 §5 边界 4）、worker 鉴权 token、平台访问地址配置化。
- **租约续期细化**：长任务执行中 worker 显式 `renew`（区别于心跳），避免「执行中因心跳不及时被误判」。
- **结果/日志流式与产物回传**：`BenchmarkResult` 之外回传 stdout/stderr/profile 产物引用（复用 `internal/artifact`），平台 `GET /api/v1/experiments/:id/artifacts` 可查。
- **gRPC 传输层（可选演进）**：把 §3.0 的 JSON 契约下沉为 proto（`worker.Register/Heartbeat/Claim/ReportResult`），服务端保留同套 `worker.Manager` 领域逻辑，传输层可插拔；用于后续 streaming 日志/指标与双向推送。
- **job 队列持久化**：job 入队/状态落库，平台重启后在途 job 回到队列（避免依赖内存）。

### P2 —— 可选（Nice to Have）

- NATS JetStream 推送式分发（替换 pull/claim 短轮询）+ Outbox 一致性（对齐设计文档 §16.4）。
- Worker 分池（General/Performance/Distributed/Secure）、独占节点、CPU 绑核、NUMA 感知等高性能基准语义。
- Worker 自动扩缩容、实验优先级/预算调度、分布式（多节点集群）实验。
- 更强隔离（Firecracker microVM，对齐设计文档 §9）。

---

## 4. 五个关键边界问题的产品级建议

### 4.1 通信协议选型 —— **结论：P0 用 HTTP/JSON（复用 Gin + 标准库），gRPC 留 P1 可选演进**

- **结论**：P0 选 **HTTP/JSON**，不引入 gRPC。理由（结合现状）：
  1. **已有 Gin HTTP 层**：`cmd/rsi-web` 已有 Gin 路由、认证/审计中间件、`/api/v1` 前缀与大量 handler，worker 协议直接挂上去即可，零新依赖。
  2. **CGO_ENABLED=0 与 grpc-go**：grpc-go 确为纯 Go（不涉及 cgo），技术上可用；但引入它要新增 `.proto` 定义 + protoc/代码生成工具链 + 生成代码入库 + 版本管理，对「P0 本机多进程跑通」是纯开销。
  3. **需求形态是「请求/响应控制面」**：register/heartbeat/claim/result 都是点对点短请求，`net/http` + `encoding/json` 完全够；设计文档 §8.2 也把 worker register/heartbeat/claim/result 列为 REST 端点。
  4. **设计文档明示「模块化单体起步，不要第一阶段拆微服务」**（§22/§23 Phase 1）。
- **约束（关键）**：把协议固化为**版本化 JSON 契约**（字段名稳定、含 `worker_id/job_id/lease_id/attempt/idempotency_key`），领域逻辑只依赖该契约而非传输细节；这样 P1 要换 gRPC/NATS 时，`worker.Manager` 与 worker 端执行原语无需重写。
- **何时上 gRPC**：需要 streaming（实时日志/指标推送）、双向 RPC、强类型跨语言 worker 时（P1+）。

### 4.2 Worker 进程是什么 —— **结论：独立 Go 二进制 `cmd/rsi-worker`，复用 `internal/` 执行原语，不复制逻辑**

- **结论**：worker 是一个独立二进制（`cmd/rsi-worker`，占位已存在），**复用**平台同仓库的 `internal/worker`（客户端侧：注册/心跳/租约生命周期）、`internal/adapter`（goadapter/pyadapter 注册表）、`internal/benchmark`（执行）、`internal/sandbox`（隔离）、`internal/experiment`（Job 状态语义）。
- **执行落到 sandbox 的方式**：与平台进程内完全同构——worker 领到 job spec 后，按 `adapter_id` 解析 adapter，调 `benchmark.Engine.RunBenchmark`；目标程序进程被 `sandbox.Sandbox.Run` 包裹（超时/进程组 kill/工作目录/CPU+MaxRSS）。即「执行引擎原样搬到 worker 进程，新增的只有网络客户端 + 任务描述解析」。
- **明确不做**：不让 worker 通过「约定协议分离但复用平台进程」——那仍是变相的单进程，无法横向扩展。worker 必须是可独立部署、可被杀/可重启的进程。

### 4.3 任务分发粒度 —— **结论：一个「benchmark run」（= 一个候选的完整 benchmark 评价，对齐 `experiment.Job(JobTypeBenchmark)`），不是整个 optimize task，也不是单个 round**

- 理由：整个 optimize task 涉及搜索策略/多 Agent 编排，应**留在平台控制面**（`internal/agent`/`optimizer`）；单个 round 太细，会拆散「正确性前后检查 + 预热 + 多轮统计」的原子性与统计口径。`benchmark.Engine.RunBenchmark` 本身就是一个天然的「Job」边界。
- **租约语义映射到真实网络**：
  - `Assign(workerID, jobID, requirements)`（已存在）→ 服务端发放 `Lease{LeaseID, JobID, WorkerID, CPU, MemoryMB, ExpiresAt}`。
  - worker `claim` = 拉取式领取（pull），服务端在 `Assign` 时校验能力/资源/在线，扣减资源。
  - worker 执行中周期性 `renew`（P1）或通过 `heartbeat` 隐式续约（P0），保证 `ExpiresAt` 不断后移。
  - 结果回传成功后 `ReleaseLease` 归还资源；`ExpiresAt` 到期未回传 → `ExpiredLeases()`（已存在）→ Job 重置重排（`experiment.Manager` 已建模 retryable 状态）。
  - 可靠性 = **At-least-once + 幂等**（`attempt + idempotency_key`，对齐设计文档 §16.2），不做 Exactly-once。

### 4.4 范围边界 —— **结论：P0 = 本机多 worker 进程真实跑通（同一套 HTTP 协议天然为跨机铺路），跨机放 P1**

- P0 只解决「平台进程」与「独立 worker 进程」之间**真正的网络通信 + 跨进程调度**，验证多进程并行与故障恢复闭环；跨机只是协议可达性 + 安全 + 文件传输问题，P1 补。
- **与持久化（`worker_registry`）结合**：worker 注册/心跳落库沿用上轮已做逻辑；平台重启 → `Hydrate()` 把名单置 OFFLINE → worker 进程自动重注册恢复 READY。**lease 不持久化**（短生命周期运行时态，重启后在途 lease 自然失效、job 回队列），P1 可选落表做对账。

### 4.5 与现有 sandbox / agent / runner 的关系 —— **结论：新增一条「分布式执行通道」，不替代现有进程内执行，二者共存 + 可回退**

- **共存/回退**：`agent.runExperiment` 现有「`workerMgr==nil` 直接 `bench.RunBenchmark`」的单机兜底路径**保留**（本地无 worker 时平台仍可跑、现有测试不回归）。新增配置项把「候选评价」路由到远端 worker 通道；有在线且满足能力的 worker 就走远程，否则回退进程内。
- **复用关系**：sandbox/benchmark/adapter 是**两侧共享的执行原语**（平台单机兜底用、worker 远端也用）；`worker.Manager` 是**控制面调度权威**（不管进程内还是远端，都经它 Assign/ReleaseLease 记账）；`experiment.Manager` 是 **Job 状态机**（本次把它的 Job 语义与 `worker.Manager` 租约真正连起来）。
- **不替代**：不重写 benchmark/optimizer 逻辑，只新增「worker 控制协议服务端 + worker 客户端进程 + 任务队列分发」这一薄层。

---

## 5. UI / API 相关

- **现状**：`GET /api/workers` 已存在（`cmd/rsi-web` 内，返回 `workerManager.List()`，含 id/status/resources/capabilities/labels/last_heartbeat），**只读、够表达「池子里有哪些 worker、各自状态」**。
- **P0 够用性结论**：**基本够用，但缺两块**，建议 P0 补齐 API（不强求前端页面）：
  1. **worker↔任务 关联视图**：`GET /api/v1/workers/{worker_id}/jobs`（该 worker 当前/历史认领的 job 与 lease 状态），用于排障「某候选被哪个 worker 跑了、是否 lease 过期」。
  2. **job 队列视图**：`GET /api/v1/jobs?status=PENDING`（可选，运维看积压/重排）。
- **前端**：P0 可仅用 API + `go run ./cmd/rsi-worker` + curl/测试脚本验证；前端「Worker 池」页（列表 + 状态 + 资源占用）放 P1，复用现有 `/api/workers` 数据即可，无需新表。
- **注意点**：worker 写协议端点需纳入现有 `RequireAuth()/Audit` 中间件；P0 本地先用共享 token 或白名单（见 §6 待确认 2）。

---

## 6. 待确认问题（需澄清，否则按括号内默认推进）

1. **目标程序源码/依赖如何到达 worker？** P0 建议「本机共享同一份已 checkout 的源码/工作目录（worker 与平台跑在同一台机器、同一路径可达）」，跨机再引入 source bundle 上传/对象存储。是否认可「P0 本机共享文件系统」这一简化？——（默认：认可，P1 再做制品传输。）
2. **worker 鉴权方式？** P0 是否用「共享 token / 本地地址白名单」即可（避免上 mTLS）？——（默认：P0 共享 token + 127.0.0.1 白名单，P1 接正式鉴权。）
3. **结果回传内容边界？** P0 只回传 metrics 摘要 + correctness + rounds（stdout/stderr 与 profile 产物 P1 走 `internal/artifact`），是否够？——（默认：够。）
4. **调度策略范围？** P0 是否只做「先进先出 + 能力/资源匹配」即可（优先级/独占/预算放 P1/P2）？——（默认：是。）
5. **Job 队列落库 vs 内存？** P0 job 队列是否可先内存（平台重启后依赖 runner 任务本身的内存态一并丢失、重跑即可），还是必须 P0 就落库？——（默认：P0 内存，P1 落库；与现有「lease 不持久化」保持一致。）
