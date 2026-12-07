# RSI 通用程序自动调优平台 V1.3
## Experiment Plane 与分布式实验执行平台详细设计

**文档定位：** RSI 自动调优平台核心子系统设计  
**设计范围：** 实验调度、Worker 集群、运行环境隔离、构建测试、Benchmark、资源管理、分布式实验、结果采集、统计可信度与实验生命周期管理。

---

# 1. 设计目标与核心原则

## 1.1 Experiment Plane 的定位

Experiment Plane 是 RSI 平台的执行基础设施，负责将 RSI Core 产生的 Candidate 转换成可执行实验，并将实验结果反馈给 Evaluator。

整体关系：

```text
                  RSI Core
                      |
               Candidate Manager
                      |
                Experiment Manager
                      |
               Experiment Scheduler
                      |
          +-----------+-----------+
          |           |           |
       Worker-1    Worker-2    Worker-N
          |           |           |
      Sandbox     Sandbox     Sandbox
          |           |           |
       Build       Test       Benchmark
          |           |           |
      Profiler    Metrics     Correctness
          |           |           |
          +-----------+-----------+
                      |
                Artifact Store
                      |
                Result Collector
                      |
                   Evaluator
                      |
                 RSI Core
```

Experiment Plane 不负责决定优化方向，也不负责判断一个候选是否值得接受。

它只负责：
- 按照实验合同执行实验。
- 保证实验环境可控。
- 保证不同候选之间具有可比较性。
- 收集完整的实验数据。
- 对执行过程进行审计。
- 将原始结果交给独立 Evaluator。

## 1.2 核心设计目标

| 目标 | 具体要求 |
|---|---|
| 可重复 | 相同候选、环境、数据集和工作负载能够重复执行 |
| 可比较 | Baseline 与 Candidate 使用相同实验条件 |
| 可隔离 | 不同任务之间不能互相干扰 |
| 可扩展 | 支持单机程序和分布式集群 |
| 可观测 | 采集 CPU、Memory、IO、Network、Latency 等数据 |
| 可恢复 | Worker 异常、任务中断后支持安全恢复 |
| 可审计 | 每次实验的代码、配置、环境和结果均可追溯 |
| 可控成本 | 根据任务优先级、预算和资源情况调度 |
| 可验证 | 结果必须包含正确性和性能可信度证据 |

## 1.3 最重要的设计原则

**实验执行成功不等于优化成功，Benchmark 数值变好也不等于优化成功。**

例如：

原始程序：
- CPU：100 核。
- 内存：100 GB。
- 吞吐：100 万条/秒。
- P99：20 ms。

优化候选：
- CPU：50 核。
- 内存：50 GB。
- 吞吐：50 万条/秒。
- P99：20 ms。

如果吞吐要求是至少 100 万条/秒，那么这个候选必须判定为不可行。

因此，Experiment Plane 必须把正确性和业务性能约束作为实验的一部分，而不能仅仅采集 CPU 和内存。

---

# 2. 总体架构

## 2.1 逻辑架构

Experiment Plane 建议划分为十个子系统。

```text
Experiment Plane
│
├── 1. Experiment Manager
│   ├── Experiment Lifecycle
│   ├── Job Management
│   └── Experiment State Machine
│
├── 2. Scheduler
│   ├── Resource Scheduler
│   ├── Priority Scheduler
│   ├── Placement Scheduler
│   └── Experiment Queue
│
├── 3. Worker Manager
│   ├── Worker Registration
│   ├── Worker Health
│   ├── Worker Autoscaling
│   └── Worker Lease
│
├── 4. Execution Engine
│   ├── Source Build
│   ├── Configuration Apply
│   ├── Test Execution
│   ├── Profile Execution
│   └── Benchmark Execution
│
├── 5. Sandbox Manager
│   ├── Container Sandbox
│   ├── Kubernetes Sandbox
│   ├── MicroVM Sandbox
│   └── Resource Isolation
│
├── 6. Environment Manager
│   ├── Environment Fingerprint
│   ├── Environment Provisioning
│   ├── Environment Reset
│   └── Environment Validation
│
├── 7. Dataset Manager
│   ├── Dataset Versioning
│   ├── Snapshot Management
│   ├── Restore
│   └── Data Integrity
│
├── 8. Metrics Collector
│   ├── CPU
│   ├── Memory
│   ├── Disk IO
│   ├── Network IO
│   └── Application Metrics
│
├── 9. Artifact Manager
│   ├── Logs
│   ├── Profiles
│   ├── Binary
│   ├── Patch
│   └── Benchmark Raw Data
│
└── 10. Result Collector
    ├── Result Aggregation
    ├── Statistical Analysis
    ├── Anomaly Detection
    └── Result Persistence
```

## 2.2 控制面和执行面分离

建议采用 Control Plane + Execution Plane 的结构。

### Control Plane

负责：
- 创建实验。
- 分配任务。
- 管理 Worker。
- 资源调度。
- 实验状态管理。
- 结果汇总。
- 实验审计。

### Execution Plane

负责：
- 创建运行环境。
- 拉取源码。
- 构建程序。
- 执行测试。
- 运行 Benchmark。
- 采集指标。
- 上传实验产物。

Control Plane 不直接执行用户程序。

所有目标程序和 AI 生成的代码都必须在 Execution Plane 中运行。

## 2.3 推荐部署架构

```text
                  RSI Platform
                       |
             +---------+---------+
             |                   |
        Control Plane       Intelligence Plane
             |                   |
             |                RSI Agents
             |
       Experiment Manager
             |
         Scheduler
             |
       NATS JetStream
             |
    +--------+---------+
    |        |         |
 Worker-A Worker-B  Worker-C
    |        |         |
 Sandbox  Sandbox   Sandbox
    |        |         |
    +--------+---------+
             |
       Artifact Store
             |
        S3 / RustFS

       Experiment Metrics
             |
         ClickHouse
```

建议：
- PostgreSQL：实验元数据和状态。
- NATS JetStream：任务分发与事件通知。
- ClickHouse：实验指标和时序分析。
- S3 / RustFS：Profile、日志、二进制、快照和原始结果。
- Kubernetes：Worker 集群管理。
- Docker/containerd：普通实验隔离。
- Firecracker：高风险源码执行和更强隔离场景。

---

# 3. 实验任务模型

## 3.1 Experiment 和 Job 的关系

不要把 Experiment 和 Worker Job 设计成同一个对象。

一个 Experiment 可以拆成多个 Job。

例如：

```text
Experiment-001
│
├── Job-001: Environment Prepare
├── Job-002: Build Candidate
├── Job-003: Unit Test
├── Job-004: Correctness Test
├── Job-005: Warmup
├── Job-006: Benchmark Round 1
├── Job-007: Benchmark Round 2
├── Job-008: Benchmark Round 3
├── Job-009: Profile Collection
└── Job-010: Result Aggregation
```

这样可以支持：
- 构建与测试分离。
- 不同机器执行不同测试。
- Benchmark 重试。
- 多轮测试。
- 分布式集群实验。
- 实验中断后从安全检查点恢复。

## 3.2 Experiment 数据模型

```json
{
  "experiment_id": "exp-001",
  "task_id": "task-001",
  "candidate_id": "candidate-001",
  "parent_candidate_id": "baseline-001",

  "experiment_type": "benchmark",

  "program_id": "program-001",
  "adapter_id": "starrocks-adapter",
  "adapter_version": "1.0.0",

  "environment_id": "env-001",
  "dataset_id": "dataset-001",
  "workload_id": "workload-001",

  "execution_plan": {
    "build": true,
    "unit_test": true,
    "correctness_test": true,
    "profile": true,
    "benchmark": true
  },

  "resource_requirements": {
    "cpu_cores": 32,
    "memory_mb": 65536,
    "exclusive_node": true
  },

  "budget": {
    "max_duration_seconds": 7200,
    "max_cpu_seconds": 100000,
    "max_memory_mb": 65536
  },

  "status": "CREATED"
}
```

实际工程中，实验计划、资源约束、数据集和工作负载应采用独立版本化对象，通过 ID 和版本关联，而不是把所有内容都塞进一个 JSON 字段。

## 3.3 Job 数据模型

```json
{
  "job_id": "job-001",
  "experiment_id": "exp-001",

  "job_type": "BENCHMARK",
  "execution_mode": "CONTAINER",

  "worker_pool": "high-performance",

  "requirements": {
    "cpu": 32,
    "memory_mb": 65536,
    "architecture": "amd64",
    "numa": true
  },

  "timeout_seconds": 3600,
  "retry_policy": {
    "max_retries": 2,
    "retry_on_worker_failure": true,
    "retry_on_program_failure": false
  },

  "status": "PENDING"
}
```

---

# 4. 实验生命周期与状态机

## 4.1 Experiment 状态机

```text
CREATED
   |
VALIDATING
   |
QUEUED
   |
PREPARING
   |
BUILDING
   |
TESTING
   |
WARMING_UP
   |
BENCHMARKING
   |
COLLECTING
   |
AGGREGATING
   |
COMPLETED
```

异常状态：

```text
FAILED
CANCELLED
TIMEOUT
RESOURCE_EXCEEDED
ENVIRONMENT_INVALID
WAITING_APPROVAL
```

每个阶段都必须有明确的进入条件、退出条件和失败处理策略。

## 4.2 失败处理

需要区分两类失败。

### 基础设施失败

例如：
- Worker 宕机。
- 节点网络断开。
- Sandbox 创建失败。
- 存储不可用。
- 指标采集服务异常。

此类失败可以根据策略重新调度。

### 程序自身失败

例如：
- Build 失败。
- 单元测试失败。
- 程序崩溃。
- 正确性检查失败。
- 内存超过硬限制。
- Benchmark 过程中发生错误。

此类失败一般不应直接重试为成功结果，而应保留失败证据并反馈给 Candidate Manager 或 Evaluator。

必须避免把程序缺陷通过自动重试掩盖掉。

## 4.3 Job 状态机

```text
PENDING
   |
SCHEDULED
   |
CLAIMED
   |
RUNNING
   |
UPLOADING
   |
SUCCEEDED
```

异常状态：

```text
FAILED
CANCELLED
LEASE_EXPIRED
TIMEOUT
LOST
```

每个 Job 需要：
- Job ID。
- Worker ID。
- Lease ID。
- Lease Expiration。
- Heartbeat。
- Attempt Number。
- Idempotency Key。

---

# 5. Worker 集群设计

## 5.1 Worker 的职责

Worker 是实际执行实验的计算节点。

Worker 需要实现：

1. 注册和心跳。
2. 获取任务。
3. 创建 Sandbox。
4. 下载源码和配置。
5. 执行构建。
6. 执行测试。
7. 执行 Benchmark。
8. 采集指标。
9. 上传 Artifact。
10. 汇报执行状态。
11. 清理实验环境。

Worker 不应直接拥有 RSI Core 的管理权限。

## 5.2 Worker 类型

建议划分四种 Worker Pool。

| Worker Pool | 用途 | 特点 |
|---|---|---|
| General Pool | 普通构建和测试 | 成本低，资源共享 |
| Performance Pool | 性能 Benchmark | 独占节点、低噪声 |
| Distributed Pool | Pulsar、StarRocks 等 | 多节点资源协调 |
| Secure Pool | 不可信源码执行 | 更强隔离 |

### General Pool

用于：
- 编译。
- 单元测试。
- 静态分析。
- 普通集成测试。

允许一定程度的资源共享。

### Performance Pool

用于：
- CPU Benchmark。
- Memory Benchmark。
- Profiling。
- 性能回归测试。

建议：
- 节点独占。
- CPU 绑核。
- NUMA 感知。
- 固定 CPU Governor。
- 固定系统版本。
- 关闭非必要后台任务。
- 记录磁盘和网络硬件信息。

### Distributed Pool

用于：
- Pulsar 集群。
- StarRocks 集群。
- Kafka 集群。
- Redis Cluster。
- PostgreSQL 主从集群。

需要能够一次申请多个 Worker，并保证集群拓扑符合要求。

### Secure Pool

用于：
- AI 生成源码执行。
- 不可信构建脚本。
- 第三方 Adapter。
- 可能访问系统资源的测试程序。

建议采用更强隔离，例如 Firecracker microVM。

## 5.3 Worker 与 Scheduler 的通信

推荐：

- NATS JetStream：任务分发和事件。
- gRPC：Worker 与 Control Plane 之间的控制通信。
- Object Storage：大型文件和 Artifact 传输。

Worker 心跳示例：

```json
{
  "worker_id": "worker-001",
  "timestamp": "2026-11-26T10:00:00Z",
  "status": "READY",

  "resources": {
    "cpu_total": 64,
    "cpu_available": 48,
    "memory_total_mb": 262144,
    "memory_available_mb": 196608
  },

  "capabilities": [
    "GO_BUILD",
    "CPP_BUILD",
    "BENCHMARK",
    "PERF",
    "PPROF"
  ],

  "labels": {
    "architecture": "amd64",
    "os": "linux",
    "pool": "performance"
  }
}
```

Worker 的资源上报只是调度参考。真正启动实验前，必须再次检查资源是否可用，避免并发调度造成超卖。

---

# 6. 实验资源调度

## 6.1 调度器需要考虑什么

普通 Kubernetes 调度器主要解决 Pod 如何运行。

RSI 实验调度器还需要解决：

- 实验是否需要独占节点？
- 是否需要固定 CPU 核心？
- 是否需要固定 NUMA 节点？
- 是否需要本地 NVMe？
- 是否需要多节点拓扑？
- 是否需要特定 CPU 架构？
- 是否需要 GPU？
- 是否有相同环境的 Baseline 实验？
- 是否允许多个实验同时运行？
- 是否有实验优先级和预算限制？

因此，建议在 Kubernetes Scheduler 之外实现 RSI Scheduler。

## 6.2 资源调度模型

资源需求可以表示为：

```json
{
  "cpu": {
    "cores": 32,
    "exclusive": true,
    "numa_policy": "single_numa"
  },

  "memory": {
    "size_mb": 65536,
    "exclusive": true
  },

  "disk": {
    "type": "nvme",
    "capacity_gb": 500,
    "exclusive": true
  },

  "network": {
    "bandwidth_mbps": 10000,
    "isolated": true
  },

  "topology": {
    "node_count": 3,
    "same_rack": true
  }
}
```

## 6.3 CPU 隔离

Linux 环境建议使用：

- cgroups v2。
- cpuset。
- CPU affinity。
- CPU quota。
- CPU shares。
- NUMA policy。

对于高精度 Benchmark，建议使用独占 CPU 核心，而不是仅设置 CPU limit。

原因是 CPU quota 只能限制资源使用量，并不能完全消除其他进程对 CPU Cache、调度器和内存带宽的干扰。

建议区分：

| 实验类型 | CPU 策略 |
|---|---|
| Build | CPU quota |
| Unit Test | CPU quota |
| 普通 Benchmark | CPU affinity |
| 高精度 Benchmark | 独占 CPU + NUMA |
| 分布式 Benchmark | 多节点 CPU 资源协调 |

## 6.4 内存隔离

使用 cgroups v2：

- memory.max。
- memory.high。
- memory.current。
- memory.events。

采集：
- RSS。
- Peak RSS。
- Page Cache。
- Anonymous Memory。
- Memory Pressure。
- OOM Events。

注意：容器内存使用量不等于程序 RSS。必须区分进程内存和 cgroup 内存。

## 6.5 磁盘与网络隔离

磁盘：
- io.max。
- io.weight。
- 独立 NVMe。
- 独立数据盘。
- 固定文件系统与挂载参数。

网络：
- 独立 Network Namespace。
- tc 流量控制。
- 固定带宽和延迟。
- 网络流量采集。

对于存储和网络密集型程序，磁盘与网络噪声可能比 CPU 噪声更严重。

---

# 7. Sandbox 隔离架构

## 7.1 三种执行环境

| 类型 | 技术 | 使用场景 |
|---|---|---|
| Container | Docker/containerd | 普通构建、测试 |
| Kubernetes Sandbox | Kubernetes Pod/Job | 常规实验任务 |
| MicroVM | Firecracker | 高风险代码和强隔离实验 |

建议第一阶段使用 containerd + Kubernetes。

对于不可信源码，容器隔离不应被当作绝对安全边界。需要限制：
- 特权模式。
- Host PID。
- Host Network。
- Host Path。
- Linux Capabilities。
- 系统调用。
- 文件系统写入。
- 外部网络访问。
- Secret 挂载。

更高风险任务使用 microVM。

## 7.2 Sandbox 生命周期

```text
Create Sandbox
      |
Apply Security Policy
      |
Mount Source
      |
Mount Dataset
      |
Inject Configuration
      |
Execute Command
      |
Collect Metrics
      |
Upload Artifacts
      |
Destroy Sandbox
```

Sandbox 必须支持强制清理。

不能只依赖 Worker 进程正常退出后清理资源，因为 Worker 可能崩溃或节点断电。

## 7.3 网络安全

建议默认禁止访问外部网络。

如需访问依赖仓库，应通过受控代理或内部镜像服务。

禁止实验程序直接访问：
- Kubernetes API Server。
- 云平台 Metadata API。
- 生产数据库。
- 生产消息队列。
- 生产管理网络。

生产凭据不得注入普通实验 Sandbox。

---

# 8. Environment Manager

## 8.1 为什么环境管理很重要

Benchmark 的结果不仅由程序代码决定，还受运行环境影响。

例如：

```text
Candidate A:
CPU = Intel Xeon
Kernel = 6.x
Memory = DDR5
Disk = NVMe

Candidate B:
CPU = AMD EPYC
Kernel = 5.x
Memory = DDR4
Disk = SATA SSD
```

即使 Candidate B 的 CPU 使用率更低，也无法直接证明它的代码优化更有效。

因此，每次实验必须记录环境指纹。

## 8.2 Environment Fingerprint

建议包括：

```json
{
  "environment_id": "env-001",

  "host": {
    "cpu_model": "CPU Model",
    "cpu_cores": 64,
    "memory_gb": 256,
    "numa_nodes": 2,
    "architecture": "amd64"
  },

  "os": {
    "distribution": "Ubuntu",
    "kernel": "6.x"
  },

  "runtime": {
    "container_runtime": "containerd",
    "runtime_version": "..."
  },

  "storage": {
    "filesystem": "ext4",
    "device_type": "nvme"
  },

  "network": {
    "interface_speed": "10Gbps"
  },

  "software": {
    "compiler": "gcc",
    "compiler_version": "...",
    "glibc_version": "..."
  }
}
```

实际字段由 Environment Adapter 根据目标环境动态扩展。

## 8.3 环境一致性检查

Baseline 和 Candidate 执行前，必须比较环境指纹。

如果出现：
- CPU 型号变化。
- 内核版本变化。
- 编译器版本变化。
- 磁盘类型变化。
- CPU Governor 变化。
- NUMA 配置变化。

则需要判定环境是否仍然可比较。

不能直接把不一致环境下的实验结果混在同一个优化序列中。

## 8.4 环境版本管理

建议环境对象具备：

- Environment ID。
- Environment Version。
- Image Digest。
- Hardware Fingerprint。
- Kernel Version。
- Runtime Version。
- Toolchain Version。
- Configuration Hash。

实验必须引用明确版本，不能只引用一个可变的环境名称。

---

# 9. Build、Test、Profile、Benchmark 执行流水线

## 9.1 标准实验流水线

```text
Candidate
   |
   v
Environment Validation
   |
   v
Source / Config Preparation
   |
   v
Build
   |
   v
Unit Test
   |
   v
Integration Test
   |
   v
Correctness Validation
   |
   v
Environment Reset
   |
   v
Warmup
   |
   v
Benchmark
   |
   v
Profile Collection
   |
   v
Post Correctness Validation
   |
   v
Artifact Upload
   |
   v
Result Aggregation
```

其中，Profile 可以分成独立实验阶段。

不要在所有性能测试中默认开启高开销 Profiling 工具，否则可能改变被测程序本身的性能。

## 9.2 Build 阶段

Build 需要记录：

- Source Commit。
- Patch Hash。
- Dependency Lock Hash。
- Compiler Version。
- Build Flags。
- Build Environment。
- Binary Hash。
- Build Duration。
- Build Logs。

对于 C/C++，还需要记录：
- 编译器版本。
- CMake 配置。
- 编译优化级别。
- LTO 设置。
- CPU Architecture。
- 编译宏。

对于 Go：
- Go Version。
- GOOS。
- GOARCH。
- CGO_ENABLED。
- Build Tags。
- 编译参数。

对于 Java：
- JDK Version。
- JVM 参数。
- Maven/Gradle 版本。
- 依赖版本。

对于 Python：
- Python Version。
- 依赖锁文件。
- 解释器参数。
- 原生扩展版本。

## 9.3 Test 阶段

测试分成四层：

1. Static Test：静态检查。
2. Unit Test：单元测试。
3. Integration Test：集成测试。
4. Semantic Correctness Test：业务语义验证。

源码优化不能只依赖单元测试。

例如，StarRocks 优化了 Compaction 代码，即使单元测试全部通过，也仍然需要验证：
- 数据是否完整。
- 数据是否重复。
- 查询结果是否一致。
- 分区和 Tablet 是否正常。
- Compaction 后的数据是否可读。

Pulsar 优化则必须验证：
- 消息是否丢失。
- 消息是否重复。
- ACK 语义是否变化。
- 消息顺序是否满足原有保证。
- 持久化和恢复行为是否正确。

## 9.4 Profile 阶段

Profile 不应与最终 Benchmark 完全混为一谈。

推荐分成两个阶段：

**阶段 A：诊断实验**

目的：定位热点。

允许开启：
- CPU Profiler。
- Heap Profiler。
- Mutex Profiler。
- Block Profiler。
- IO Profiler。
- Flame Graph。

**阶段 B：性能验证实验**

目的：验证候选性能。

尽量关闭高开销 Profiling，只保留必要的轻量指标采集。

这样可以避免 Profiling Overhead 影响最终性能结论。

## 9.5 Benchmark 阶段

标准步骤：

1. 环境检查。
2. 数据集准备。
3. 清理旧状态。
4. 启动程序。
5. 预热。
6. 执行固定工作负载。
7. 采集指标。
8. 检查程序健康状态。
9. 验证数据正确性。
10. 保存原始结果。

---

# 10. Benchmark Contract

## 10.1 统一 Benchmark 接口

所有 Adapter 必须提供统一的 Benchmark Contract。

```json
{
  "benchmark_id": "bench-001",

  "dataset": {
    "dataset_id": "dataset-001",
    "dataset_version": "v1",
    "dataset_hash": "sha256:..."
  },

  "workload": {
    "workload_id": "workload-001",
    "duration_seconds": 600,
    "warmup_seconds": 120,
    "concurrency": 100,
    "request_rate": 10000
  },

  "environment": {
    "environment_id": "env-001",
    "environment_version": "v1"
  },

  "metrics": [
    "cpu_seconds",
    "peak_rss",
    "throughput",
    "p99_latency",
    "error_rate"
  ],

  "correctness": {
    "enabled": true,
    "validation_mode": "FULL"
  }
}
```

上述字段是通用模型。实际参数由具体 Adapter 定义，例如消息大小、Topic 数量、SQL 数量、表结构等。

## 10.2 统一结果格式

```json
{
  "benchmark_result_id": "result-001",
  "benchmark_id": "bench-001",

  "status": "COMPLETED",

  "metrics": {
    "cpu_seconds": 1200,
    "peak_rss_bytes": 4294967296,
    "throughput": 100000,
    "p99_latency_ms": 20,
    "error_rate": 0
  },

  "correctness": {
    "passed": true,
    "checked_records": 1000000,
    "failed_records": 0
  },

  "artifacts": {
    "logs": "s3://rsi/exp-001/logs/",
    "profile": "s3://rsi/exp-001/profile/",
    "raw_metrics": "s3://rsi/exp-001/metrics/"
  }
}
```

## 10.3 CPU 指标设计

不要只使用 CPU Usage Percentage。

建议重点关注：

- CPU-seconds。
- CPU-seconds / Request。
- CPU-seconds / Message。
- CPU-seconds / Row。
- CPU-seconds / GB Data Processed。

例如：

\[
CPUCostPerRequest =
\frac{TotalCPUSeconds}{CompletedRequests}
\]

这样才能避免吞吐量变化造成 CPU 使用率误判。

## 10.4 Memory 指标设计

建议采集：

- Peak RSS。
- Steady-state RSS。
- Average RSS。
- Heap Usage。
- Allocated Bytes。
- Allocation Rate。
- GC Overhead。
- Memory Pressure。
- OOM Events。

不同语言需要使用不同工具补充：

| 语言 | 推荐工具 |
|---|---|
| Go | pprof、runtime metrics |
| C/C++ | perf、Heaptrack、jemalloc |
| Java | JFR、async-profiler、GC Logs |
| Python | tracemalloc、memray |
| Rust | perf、heap profiling |

## 10.5 业务指标

| 类型 | 指标 |
|---|---|
| 吞吐 | QPS、TPS、Messages/s、Rows/s |
| 延迟 | P50、P95、P99、P999 |
| 稳定性 | Error Rate、Timeout Rate |
| 资源 | CPU、Memory、IO、Network |
| 正确性 | 数据一致性、丢失率、重复率 |
| 恢复能力 | Recovery Time、Recovery Success |

---

# 11. Benchmark 公平性与统计可信度

这是整个 Experiment Plane 最重要的设计之一。

## 11.1 Baseline 与 Candidate 配对实验

不建议简单地先运行所有 Baseline，再运行所有 Candidate。

因为时间变化可能导致：
- CPU 温度变化。
- 机器负载变化。
- 磁盘缓存变化。
- 后台任务变化。
- 网络环境变化。

推荐交错执行：

```text
Baseline-1
Candidate-1
Candidate-2
Baseline-2
Baseline-3
Candidate-3
```

或者采用随机化的配对实验顺序。

每组实验尽量使用相同数据集、相同环境和相同负载。

## 11.2 多轮测试

不要只执行一次 Benchmark。

建议：
- 初步筛选：3 轮。
- 正式验证：5～10 轮。
- 高风险优化：更多轮次，按统计置信度决定。

具体轮数应由实验预算、结果方差和期望检测的性能差异共同决定。

## 11.3 统计方法

至少保存：
- Mean。
- Median。
- Standard Deviation。
- P95。
- P99。
- Confidence Interval。

推荐使用 Bootstrap Confidence Interval。

对于 CPU 和 Memory，重点比较配对实验的差值或比值，而不是简单比较两个独立平均数。

## 11.4 噪声检测

实验前后都需要检查：
- CPU steal。
- 系统负载。
- CPU Frequency。
- Temperature。
- Disk IO。
- Network Retransmission。
- Context Switch。
- NUMA Remote Access。

如果环境噪声超过阈值，应标记为 INVALID，不应该把结果交给 Evaluator 当作有效性能证据。

## 11.5 防止优化作弊

必须建立 Correctness Guard。

典型作弊方式：

| 作弊方式 | 检测方式 |
|---|---|
| 丢弃请求 | 请求数与完成数核对 |
| 跳过业务逻辑 | 输出与标准结果对比 |
| 少处理数据 | 输入输出数据量核对 |
| 隐藏错误 | Error Rate 与日志交叉验证 |
| 提前返回 | 完成条件和结果校验 |
| 降低持久化级别 | 配置审计 |
| 改变数据一致性 | 一致性验证 |
| 只针对 Benchmark 优化 | 隐藏测试集、不同负载验证 |

特别要注意：AI 可能无意中生成只适合当前 Benchmark 的代码。

因此应准备：
- Training Workload。
- Validation Workload。
- Hidden Test Workload。

最终候选必须通过独立验证工作负载。

---

# 12. Dataset Manager

## 12.1 数据集为什么需要独立管理

对于数据库、消息队列和数据处理程序，数据集本身就是实验条件。

例如：
- 数据量不同。
- 数据分布不同。
- 热点程度不同。
- 分区数量不同。
- 数据倾斜不同。

这些变化都会影响 CPU 和 Memory。

因此 Dataset 必须版本化。

## 12.2 Dataset 模型

```json
{
  "dataset_id": "dataset-001",
  "version": "v1",

  "type": "database",

  "source": {
    "type": "snapshot",
    "snapshot_id": "snapshot-001"
  },

  "metadata": {
    "record_count": 100000000,
    "size_bytes": 107374182400
  },

  "integrity": {
    "hash": "sha256:...",
    "validation": "PASSED"
  }
}
```

## 12.3 数据集恢复策略

不同系统需要不同策略。

| 系统 | 推荐方式 |
|---|---|
| 普通文件程序 | 文件系统快照 |
| PostgreSQL | 物理快照或逻辑恢复 |
| ClickHouse | Snapshot / Freeze / Restore |
| StarRocks | 独立测试集群和数据重新加载 |
| Pulsar | 独立集群、消息数据集重放 |
| Kafka | 独立集群、固定消息重放 |
| Redis | RDB/AOF 快照 |

不建议直接在同一生产集群上做破坏性实验。

---

# 13. 分布式实验执行架构

## 13.1 为什么分布式系统需要特殊设计

单进程程序的实验可以在一个 Sandbox 内完成。

分布式系统的性能受到多个组件共同影响。

例如 Pulsar：

```text
Producer
    |
 Proxy
    |
 Broker
    |
 BookKeeper
    |
 ZooKeeper
    |
 Consumer
```

例如 StarRocks：

```text
SQL Client
    |
   FE
    |
   BE
    |
Storage
```

如果只修改 Broker，却没有记录 BookKeeper 的磁盘状态，那么实验结果可能不可信。

因此必须引入 Distributed Experiment Coordinator。

## 13.2 分布式实验架构

```text
            Experiment Manager
                    |
          Distributed Coordinator
                    |
          Cluster Resource Scheduler
                    |
       +------------+-------------+
       |            |             |
    Worker-1     Worker-2      Worker-3
       |            |             |
    Broker-1     Broker-2      Bookie-1
       |            |             |
       +------------+-------------+
                    |
              Cluster Monitor
                    |
             Metrics Collector
                    |
               Result Store
```

## 13.3 集群级实验模型

```json
{
  "experiment_id": "exp-cluster-001",

  "cluster": {
    "cluster_type": "pulsar",
    "node_count": 5
  },

  "components": [
    {
      "component": "broker",
      "count": 2,
      "candidate_id": "candidate-broker-001"
    },
    {
      "component": "bookkeeper",
      "count": 3,
      "candidate_id": "baseline-bookie-001"
    }
  ],

  "topology": {
    "isolation": true,
    "network_policy": "isolated"
  }
}
```

关键原则：

一个分布式实验必须明确记录哪些组件被修改，哪些组件保持 Baseline。

否则无法判断性能变化来自哪里。

## 13.4 分布式实验的资源要求

例如 StarRocks 3 FE + 3 BE：

- 6 个节点需要同时预留。
- FE、BE 需要独立资源配额。
- 节点之间网络条件固定。
- 数据集保持一致。
- 查询负载固定。
- Compaction 状态需要初始化。
- 集群状态需要在实验前后检查。

如果某个节点临时被其他任务占用，整组实验应当暂停或判定环境无效。

## 13.5 集群实验重置

建议提供统一接口：

```python
class DistributedExperimentAdapter:

    def provision_cluster(self, topology):
        pass

    def configure_cluster(self, configuration):
        pass

    def deploy_candidate(self, candidate):
        pass

    def validate_cluster(self):
        pass

    def reset_cluster(self):
        pass

    def collect_cluster_metrics(self):
        pass

    def destroy_cluster(self):
        pass
```

具体实现由 Domain Adapter 完成。

---

# 14. Pulsar 实验设计

## 14.1 首期优化范围

建议首期只优化 Broker。

原因：
- Broker 是消息处理路径的重要组成部分。
- 可以比较容易构造固定 Producer/Consumer 工作负载。
- 能够从 CPU、Memory、Throughput 和 P99 观察效果。

后续再扩展 BookKeeper 和集群协同优化。

## 14.2 Pulsar 实验拓扑

```text
        Producer Cluster
               |
             Proxy
               |
       +-------+-------+
       |               |
    Broker-1        Broker-2
       |               |
       +-------+-------+
               |
          BookKeeper
          3 Bookies
               |
           Consumer
```

## 14.3 固定实验参数

需要固定：
- Topic 数量。
- Partition 数量。
- 消息大小。
- Producer 数量。
- Consumer 数量。
- Subscription 类型。
- 消息发送速率。
- Batch 策略。
- 持久化策略。
- 副本策略。
- BookKeeper 存储状态。

## 14.4 Pulsar 重点指标

| 组件 | 指标 |
|---|---|
| Broker | CPU、Heap、Direct Memory |
| Broker | Messages In/Out |
| Broker | Publish Latency |
| Broker | Dispatch Latency |
| BookKeeper | Write Latency |
| BookKeeper | Read Latency |
| BookKeeper | Disk IO |
| Consumer | Consume Throughput |
| Cluster | Backlog |
| Cluster | Message Loss / Duplicate |

## 14.5 Pulsar 正确性验证

必须验证：
- 消息发送数量。
- 消息消费数量。
- 消息 ID。
- ACK 状态。
- 持久化状态。
- 重复消息。
- 消息顺序（按照原有保证验证）。

不能通过关闭持久化、减少复制或改变 ACK 语义来获得表面上的性能提升。

## 14.6 Pulsar 源码调优实验流程

```text
Baseline Cluster
      |
Run Workload
      |
Collect CPU / Memory / Latency
      |
Capture Broker Profile
      |
Analyze Hotspot
      |
Generate Patch
      |
Build Candidate
      |
Deploy Candidate Broker
      |
Run Same Workload
      |
Correctness Validation
      |
Compare Performance
```

---

# 15. StarRocks 实验设计

## 15.1 首期优化目标

结合 StarRocks 4.0 系列的存算一体 BE 场景，首期建议聚焦：

**降低 Compaction CPU 峰值，同时避免查询性能退化。**

这比单纯降低 CPU 平均使用率更有价值。

## 15.2 实验拓扑

```text
            SQL Workload
                  |
                  FE
                  |
          +-------+-------+
          |               |
         BE-1            BE-2
          |               |
       Storage          Storage
          |               |
          +-------+-------+
                  |
             Metrics
```

实际测试集群规模应根据目标生产集群和资源预算确定。

## 15.3 固定实验条件

- StarRocks 版本。
- 表结构。
- Duplicate Key 模型。
- 数据量。
- Tablet 数量。
- 分区数量。
- 数据分布。
- 查询 SQL。
- 导入负载。
- Compaction 初始状态。
- BE 硬件。
- 磁盘布局。

特别需要注意：Compaction 的初始 backlog、Score 和 Rowset 分布必须尽量一致。

否则两个候选可能处理的是完全不同的工作量。

## 15.4 重点指标

| 指标 | 目的 |
|---|---|
| BE CPU | 观察 CPU 开销 |
| Compaction CPU | 观察 Compaction 资源 |
| Query CPU | 观察查询干扰 |
| Peak RSS | 观察内存峰值 |
| Compaction Throughput | 观察处理效率 |
| Compaction Score | 观察积压 |
| Query P99 | 观察查询性能 |
| Query Throughput | 观察查询能力 |
| Disk IO | 观察磁盘干扰 |
| Compaction Failure | 观察稳定性 |

## 15.5 实验正确性

必须保证：
- 查询结果一致。
- 数据记录数一致。
- 数据导入没有丢失。
- Compaction 不导致数据损坏。
- 分区和 Tablet 状态正常。
- BE 无异常退出。
- 查询没有异常错误。

## 15.6 调优顺序

建议：

第一阶段：运行参数优化。
- Compaction 并发。
- 后台线程。
- 内存限制。
- 调度相关参数。

第二阶段：热点分析。
- Segment Reader/Writer。
- Column Reader/Writer。
- 数据编码。
- 内存分配。
- 锁竞争。

第三阶段：源码优化。
- 减少不必要的数据拷贝。
- 降低对象分配。
- 改善缓存局部性。
- 减少锁竞争。
- 改进 Compaction 调度。

所有参数必须以 StarRocks 4.0.11 的真实配置元数据、源码和运行时行为为依据，不能仅依赖 LLM 生成的参数名称和默认值。

---

# 16. 任务消息与可靠性设计

## 16.1 NATS JetStream

推荐使用 NATS JetStream 作为 Worker 任务分发基础设施。

主题建议：

```text
rsi.experiment.created
rsi.experiment.cancelled

rsi.job.pending
rsi.job.claimed
rsi.job.started
rsi.job.heartbeat
rsi.job.completed
rsi.job.failed
rsi.job.retry

rsi.worker.registered
rsi.worker.heartbeat
rsi.worker.unavailable

rsi.artifact.uploaded
rsi.result.collected
```

## 16.2 消息可靠性

不要承诺端到端 Exactly-once。

推荐：

**At-least-once Delivery + Idempotent Processing。**

原因：
- Worker 可能执行成功但回执丢失。
- Control Plane 可能重启。
- JetStream 消息可能重新投递。
- 网络中断可能导致状态不一致。

每个任务都应包含：

```json
{
  "job_id": "job-001",
  "attempt": 2,
  "idempotency_key": "job-001-attempt-2",
  "lease_id": "lease-001"
}
```

## 16.3 Worker Lease

Worker 获取任务后，服务端分配 Lease。

Worker 必须周期性发送 Heartbeat。

如果 Lease 过期：
1. 标记 Worker 不可信。
2. 检查实验执行状态。
3. 隔离原 Sandbox。
4. 判断是否允许重新调度。
5. 重新创建执行环境。

对于 Benchmark，不能简单地从上次执行的中间状态继续，否则可能破坏实验条件。

需要重新初始化环境，再执行完整测试。

## 16.4 Outbox / Inbox

Control Plane 需要采用 Outbox 模式保证数据库状态和消息发布的一致性。

例如：

```text
BEGIN TRANSACTION

INSERT INTO experiment_job(...);

INSERT INTO outbox_event(...);

COMMIT
```

后台 Publisher 将 Outbox 事件发送到 JetStream。

Worker 侧使用 Inbox 或幂等记录，避免重复执行不可重复操作。

---

# 17. Artifact Manager

## 17.1 Artifact 类型

| 类型 | 示例 |
|---|---|
| Source | Git Patch、源码快照 |
| Binary | 编译产物 |
| Build | 编译日志 |
| Test | 测试报告 |
| Profile | CPU Profile、Heap Profile |
| Trace | Execution Trace |
| Metrics | 原始指标 |
| Benchmark | 测试结果 |
| Environment | 环境指纹 |
| Dataset | 数据集快照元信息 |

## 17.2 存储架构

建议：

| 存储 | 用途 |
|---|---|
| PostgreSQL | Artifact 元数据 |
| S3 / RustFS | 大文件 |
| ClickHouse | 原始指标与聚合指标 |

所有 Artifact 应记录：

- Artifact ID。
- Experiment ID。
- Candidate ID。
- Hash。
- Size。
- Content Type。
- Storage URI。
- Creation Time。
- Retention Policy。

## 17.3 生命周期

建议分级保留：

- 实验元数据：长期保存。
- 最终 Benchmark 结果：长期保存。
- Profile：按项目和策略保留。
- 普通日志：短期保留。
- 临时 Sandbox 文件：实验结束后清理。

对于进入 Pareto Front 的候选，建议保留完整源码 Patch、Build、Profile 和 Benchmark 原始数据。

---

# 18. 核心 API 设计

## 18.1 Experiment API

```http
POST /api/v1/experiments
GET  /api/v1/experiments/{experiment_id}
POST /api/v1/experiments/{experiment_id}/cancel
POST /api/v1/experiments/{experiment_id}/retry
GET  /api/v1/experiments/{experiment_id}/jobs
GET  /api/v1/experiments/{experiment_id}/results
```

## 18.2 Worker API

```http
POST /api/v1/workers/register
POST /api/v1/workers/heartbeat
POST /api/v1/workers/{worker_id}/claim
POST /api/v1/workers/{worker_id}/jobs/{job_id}/heartbeat
POST /api/v1/workers/{worker_id}/jobs/{job_id}/complete
POST /api/v1/workers/{worker_id}/jobs/{job_id}/fail
```

## 18.3 Environment API

```http
POST /api/v1/environments
GET  /api/v1/environments/{environment_id}
POST /api/v1/environments/{environment_id}/validate
POST /api/v1/environments/{environment_id}/reset
```

## 18.4 Dataset API

```http
POST /api/v1/datasets
GET  /api/v1/datasets/{dataset_id}
POST /api/v1/datasets/{dataset_id}/snapshot
POST /api/v1/datasets/{dataset_id}/restore
POST /api/v1/datasets/{dataset_id}/validate
```

## 18.5 Result API

```http
POST /api/v1/results
GET  /api/v1/results/{result_id}
GET  /api/v1/experiments/{experiment_id}/metrics
GET  /api/v1/experiments/{experiment_id}/artifacts
```

---

# 19. Scheduler 调度算法

## 19.1 多维资源匹配

调度器需要考虑：

- CPU。
- Memory。
- Disk。
- Network。
- Architecture。
- NUMA。
- GPU。
- Worker Pool。
- 节点健康状态。
- 实验优先级。
- 预算。
- 拓扑约束。

## 19.2 调度优先级

建议使用：

```text
Priority Score =
  Task Priority
  + Waiting Time Weight
  + Resource Fit Score
  + Environment Match Score
  + Experiment Dependency Score
  - Resource Cost Penalty
```

不建议一开始就引入复杂 AI 调度。

第一阶段可以使用规则调度：

1. 先检查 Worker Pool。
2. 再检查资源。
3. 再检查环境指纹。
4. 再检查独占资源。
5. 最后根据优先级排序。

后续可以让 Meta-Optimizer 学习更合理的调度策略。

## 19.3 并发控制

对于高精度 Benchmark，默认建议同一物理节点只运行一个性能实验。

普通 Build 和 Unit Test 可以共享节点。

分布式实验必须申请完整资源组，避免集群只启动了一部分节点就开始测试。

---

# 20. 成本管理与自动扩缩容

## 20.1 成本模型

每次实验需要统计：

- Worker 使用时长。
- CPU-seconds。
- Memory GB-seconds。
- Storage GB-hours。
- Network Transfer。
- LLM Token Cost。
- GPU 使用时长（如适用）。

形成：

```text
Experiment Cost
  = Compute Cost
  + Storage Cost
  + Network Cost
  + LLM Cost
```

## 20.2 自动扩缩容

Worker Manager 根据：
- 待执行任务数量。
- 队列等待时间。
- Worker 利用率。
- 实验优先级。
- 预算剩余量。

动态扩容。

但是高精度 Benchmark Pool 不建议随意扩缩容或在运行中迁移。

扩缩容只影响后续实验，不应该改变正在执行的实验环境。

## 20.3 实验预算

每个 RSI Task 都应该有预算上限：

```json
{
  "budget": {
    "max_experiments": 100,
    "max_parallel_experiments": 4,
    "max_wall_time_hours": 24,
    "max_compute_cost": 100,
    "max_llm_tokens": 1000000
  }
}
```

预算耗尽时：
- 停止创建新实验。
- 等待必要的正在执行任务安全结束。
- 汇总现有结果。
- 通知 RSI Core 进入预算评估。

---

# 21. 端到端实验执行示例

## 21.1 Go 单体程序

用户提交：

```text
项目：
Go HTTP 服务

优化目标：
降低 CPU 和 Memory

约束：
P99 < 50ms
Throughput >= 10000 QPS
Error Rate < 0.1%
```

执行过程：

```text
1. Adapter Discovery
2. Program Model
3. Baseline Build
4. Baseline Test
5. Baseline Benchmark
6. CPU Profile
7. Heap Profile
8. RSI 生成优化假设
9. 生成 Candidate Patch
10. Candidate Build
11. Unit Test
12. Correctness Test
13. Candidate Benchmark
14. 多轮统计
15. Pareto Evaluation
16. 返回 RSI Core
```

## 21.2 StarRocks 分布式实验

用户提交：

```text
系统：
StarRocks 4.0.11

部署：
3 FE + 3 BE

目标：
降低 BE Compaction CPU 峰值

约束：
Query P99 不恶化超过 5%
Query Throughput 不下降超过 2%
数据正确性必须保持
```

执行：

```text
1. 申请 3 FE + 3 BE 实验资源
2. 创建独立测试集群
3. 恢复固定数据集
4. 校验表结构和数据量
5. 设置固定查询与导入工作负载
6. 运行 Baseline
7. 采集 Compaction Profile
8. 生成参数候选
9. 重置实验集群
10. 应用候选参数
11. 运行 Candidate
12. 校验查询结果
13. 校验数据完整性
14. 采集 CPU、Memory、IO
15. 多轮交错 Benchmark
16. 统计置信区间
17. 输出实验结果
```

## 21.3 Pulsar 分布式实验

用户提交：

```text
系统：
Apache Pulsar

目标：
降低 Broker CPU

约束：
消息不丢失
持久化语义不变
吞吐不低于 Baseline
P99 不恶化超过 5%
```

执行：

```text
1. 创建独立 Pulsar 集群
2. 初始化 Broker 和 BookKeeper
3. 创建 Topic 和 Subscription
4. 加载固定消息工作负载
5. 运行 Baseline
6. 采集 Broker CPU Profile
7. RSI 生成候选
8. 构建 Broker Candidate
9. 部署 Candidate
10. 执行 Producer / Consumer Workload
11. 验证消息数量和 ACK
12. 检查重复和丢失
13. 采集 CPU、Memory、Latency
14. 多轮实验
15. 输出结果
```

---

# 22. 技术选型建议

| 子系统 | 推荐技术 | 说明 |
|---|---|---|
| Worker 管理 | Kubernetes | 容器调度 |
| Sandbox | containerd | 普通隔离 |
| 强隔离 | Firecracker | 不可信代码 |
| 任务消息 | NATS JetStream | 任务和事件 |
| 控制通信 | gRPC | Worker RPC |
| 元数据 | PostgreSQL | 实验状态 |
| 时序指标 | ClickHouse | 指标分析 |
| Artifact | S3 / RustFS | 大文件 |
| Linux 资源隔离 | cgroups v2 | CPU/Memory/IO |
| CPU 分析 | perf | Linux Profile |
| Go Profile | pprof | Go 运行时 |
| Java Profile | JFR | JVM 分析 |
| 分布式追踪 | OpenTelemetry | 跨组件追踪 |
| 环境编排 | Kubernetes Operator | 分布式系统实验环境 |

建议采用模块化单体起步，Worker 和 Sandbox 独立部署。

不要在第一阶段就把所有模块拆成微服务。

---

# 23. 研发实施路线

## Phase 1：单机实验执行 MVP

目标：先跑通通用程序的参数调优和 Benchmark。

实现：
- Experiment Manager。
- Scheduler。
- Worker。
- Docker Sandbox。
- Build/Test/Benchmark Pipeline。
- CPU/Memory Metrics。
- Artifact Store。
- Result Collector。

先支持 Go Adapter。

## Phase 2：多语言支持

增加：
- C/C++。
- Java。
- Python。
- Rust。

完善：
- Language Adapter。
- Profile 工具链。
- 构建缓存。
- 依赖管理。

## Phase 3：高精度 Benchmark

增加：
- 独占节点。
- CPU Pinning。
- NUMA 感知。
- 磁盘和网络隔离。
- 环境指纹。
- 统计可信度评估。

## Phase 4：分布式实验

增加：
- Distributed Coordinator。
- 多节点资源预留。
- 集群创建和销毁。
- Dataset Snapshot/Restore。
- Pulsar Domain Adapter。
- StarRocks Domain Adapter。

## Phase 5：智能实验调度

增加：
- 实验成本预测。
- Worker 自动扩缩容。
- 自适应 Benchmark 轮数。
- 智能实验排序。
- Meta-Optimizer 调度策略改进。

---

# 24. 最终设计结论

Experiment Plane 不应该只是一个执行脚本的 Worker 集群，而应该是一个具备实验科学方法的自动化实验基础设施。

它必须具备四种核心能力：

1. **可执行：** 能运行任意语言和任意程序。
2. **可隔离：** 能在安全、可控的环境中执行候选代码。
3. **可比较：** 能保证 Baseline 和 Candidate 的实验条件一致。
4. **可信赖：** 能通过正确性检查和统计方法判断性能变化是否真实。

对于 RSI 平台，最重要的不是每分钟能够执行多少次实验，而是每一次实验产生的数据是否可信。

建议第一阶段优先把单机 Go 程序的完整实验链路做扎实；第二阶段加入 C++、Java 等语言；第三阶段再建设 Pulsar 和 StarRocks 的分布式实验能力。

这样既能保证平台从一开始就是通用架构，也能避免首期就陷入复杂分布式集群编排的研发泥潭。