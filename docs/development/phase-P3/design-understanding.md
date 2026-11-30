# P3 阶段设计理解 — Experiment Plane 与 Worker 执行体系

> 依据 D04《Experiment Plane 与分布式实验执行平台详细设计 V1.3》+ plan.md 第 8 节。
> 本文档是 P3 阶段开发前的设计理解，用于对齐实现与设计。

## 1. 阶段目标

将 RSI Core 产生的 Candidate 转换成可执行实验，并在受控、可重复、可比较、可隔离的环境中执行，
把原始结果交给独立 Evaluator。**Experiment Plane 不负责决定优化方向，也不判断候选是否值得接受。**

## 2. 核心设计原则（D04 §1.3）

> 实验执行成功 ≠ 优化成功，Benchmark 数值变好 ≠ 优化成功。

Experiment Plane 必须把正确性和业务性能约束作为实验的一部分，不能只采集 CPU 和内存。

## 3. 涉及模块

- `internal/worker`：Worker 实体 + Worker Manager（P3-01）。
- `internal/experiment`：Experiment Manager + Job 模型（P3-03）。
- `internal/sandbox`：Sandbox 资源与执行隔离（P3-02）。
- `internal/benchmark`：Benchmark Engine + Benchmark Contract（P3-04）。
- `internal/artifact`：Artifact Manager（P3-05）。

## 4. 依赖模块

- P1 的 `internal/model`（Experiment / ExperimentAttempt / Artifact / Workload / Evaluation 实体）。
- P2 的 `internal/adapter`（Adapter 接口，Benchmark/ValidateCorrectness 由 Adapter 提供）。

## 5. 关键数据结构

### 5.1 控制面 / 执行面分离（D04 §2.2）

Control Plane 不直接执行用户程序；所有目标程序与 AI 生成代码必须在 Execution Plane（Worker + Sandbox）运行。

### 5.2 Experiment vs Job 分离（D04 §3.1）

一个 Experiment 拆多个 Job（Environment Prepare / Build / Unit Test / Correctness / Warmup / Benchmark Rounds / Profile / Aggregation），支持重试、多轮、恢复。

### 5.3 Experiment 状态机（D04 §4.1）

主链：CREATED→VALIDATING→QUEUED→PREPARING→BUILDING→TESTING→WARMING_UP→BENCHMARKING→COLLECTING→AGGREGATING→COMPLETED
异常态：FAILED / CANCELLED / TIMEOUT / RESOURCE_EXCEEDED / ENVIRONMENT_INVALID / WAITING_APPROVAL

> 注：plan.md §8.2 的状态机含 CORRECTNESS_PRECHECK/POSTCHECK，对应 D04 §9.1 流水线的「正确性验证 + 后置正确性验证」，实现时合并到 TESTING 阶段前后门禁。

### 5.4 Job 状态机（D04 §4.3）

主链：PENDING→SCHEDULED→CLAIMED→RUNNING→UPLOADING→SUCCEEDED
异常态：FAILED / CANCELLED / LEASE_EXPIRED / TIMEOUT / LOST
每个 Job 需：Job ID / Worker ID / Lease ID / Lease Expiration / Heartbeat / Attempt Number / Idempotency Key。

### 5.5 Worker 模型（D04 §5）

- 四种 Pool：General / Performance / Distributed / Secure。
- 心跳上报：worker_id / timestamp / status / resources / capabilities / labels。
- Worker 不应拥有 RSI Core 管理权限。

### 5.6 失败分类（D04 §4.2）

- 基础设施失败（Worker 宕机、网络断、Sandbox 创建失败）→ 可重调度。
- 程序自身失败（Build/单测/崩溃/正确性失败/超限）→ 保留失败证据，不重试为成功。

### 5.7 Benchmark Contract（D04 §10）

dataset(dataset_id/version/hash) + workload(duration/warmup/concurrency) + environment + metrics + correctness(validation_mode)。

### 5.8 统计可信度（D04 §11）

配对实验交错执行、多轮测试（初筛 3 轮/正式 5~10 轮）、Bootstrap CI、噪声检测（超阈值标记 INVALID）。

## 6. 设计约束

- 消息可靠性：At-least-once + 幂等（不承诺 Exactly-once）。
- Worker Lease：心跳过期 → 标记不可信 → 检查状态 → 隔离 Sandbox → 决定重调度。
- Sandbox 必须支持强制清理，不能只依赖 Worker 正常退出。
- Artifact 分级保留；Pareto Front 候选保留完整证据。

## 7. 本阶段 MVP 边界（诚实声明）

P3 在单机实现调度与隔离的「逻辑协议层」，真实 cgroups/containerd/K8s 隔离在部署层（P8/D08）落地：
- Worker Manager / Job 模型 / 状态机 / 调度 / Lease 恢复：真实实现。
- Sandbox：以进程级资源限制 + timeout + 文件系统隔离为 MVP 真实实现，cgroups 参数保留接口（mac 本机无 cgroup）。
- Benchmark Engine：真实执行 P2 的 Go Adapter + go-demo，多轮 + 统计。
- 消息队列 NATS：本阶段用进程内队列替代（记录为 DEC，生产接 NATS JetStream）。

## 8. 需要补充的设计

- 无阻塞缺口。D04 完整，可直接实施。
