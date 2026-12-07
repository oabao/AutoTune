# Worker Job 生命周期与 Experiment Specification

> **来源**：从 `AdapterSDKAndExperimentWorker详细设计.md`（V1.1）§5「Experiment Worker 总体设计」、
> §6「Experiment Worker 生命周期」（含 **11 个执行步骤**）、§7「Experiment Specification 协议」逐字抽取。
> 抽取时间：2026-12-07。原文件已归档至 `docs/archive/superseded/`。
>
> **为什么必须单独抽出来**：ExperimentPlane V1.3 只有 Experiment/Job 的**状态机**，
> **没有 Job 级的执行步骤规格**（`grep -c 'Step [0-9]'`：V1.1 = 11，V1.3 = 0）。
> V1.1 的 Adapter 半边已被 `LanguageAdapterSDK V1.5` 取代并覆盖，但 Worker 这半边**没有任何文档接管**——
> 整体归档会丢掉「一次 Job 到底按什么顺序做哪些事」这个唯一规格。
>
> **与 ADR-001 的关系**：本文描述的是 **Worker 执行一个已派发 Job** 的步骤，
> **不是** 23 节点编排（23 节点已被 ADR-001 / N32 判定废弃为执行路径）。
> 真实执行由 Runner 驱动、Worker 承载；本文的 11 步与该链路一致（接收→准备→构建→测试→启动→预热→Benchmark→正确性→归档→上报）。
>
> **效力**：design 层。实现以 `internal/worker/` 与 `internal/benchmark/` 为准。

---

# 5. Experiment Worker 总体设计

## 5.1 设计定位

Experiment Worker 是 RSI 平台真正执行优化实验的基础设施。

Agent 只负责生成任务，Worker 负责执行任务。

Worker 不需要理解 AI 的推理过程，只需要理解标准实验协议。

## 5.2 Worker 架构

```text
                 RSI Control Plane
                         |
                  Experiment Queue
                         |
                  Worker Scheduler
                         |
                +-------------------+
                |  Worker Manager   |
                +-------------------+
                         |
             +-----------+-----------+
             |           |           |
          Worker 1    Worker 2    Worker N
             |           |           |
        +--------------------------------+
        |       Experiment Runtime       |
        |                                |
        |  1. Source Manager             |
        |  2. Environment Manager        |
        |  3. Build Executor             |
        |  4. Test Executor              |
        |  5. Program Launcher           |
        |  6. Benchmark Executor         |
        |  7. Resource Collector         |
        |  8. Correctness Validator      |
        |  9. Artifact Manager           |
        | 10. Cleanup Manager            |
        +--------------------------------+
                         |
                  Result Collector
                         |
                   Result Storage
                         |
                  Evaluation Service
```

## 5.3 Worker 类型

建议将 Worker 分成不同资源池。

| Worker 类型 | 主要用途 |
|---|---|
| Analysis Worker | 源码分析、Profile 分析 |
| Build Worker | 编译、构建 |
| Test Worker | 单元测试、集成测试 |
| Benchmark Worker | 性能压测 |
| Integration Worker | 多节点集群实验 |
| Validation Worker | 正确性和稳定性验证 |

这样可以避免编译任务占用 Benchmark 资源，影响实验公平性。

## 5.4 Worker 执行单元

每个实验创建一个独立 Execution Sandbox。

建议结构：

```text
experiment-001/
  ├── source/
  ├── patches/
  ├── config/
  ├── environment/
  ├── build/
  ├── test/
  ├── benchmark/
  ├── profiles/
  ├── logs/
  ├── artifacts/
  └── manifest.json
```

所有目录均属于当前实验，不能与其他实验共享可变状态。

不可变依赖缓存可以共享，但需要按内容哈希校验，避免污染实验。

---

# 6. Experiment Worker 生命周期

## 6.1 状态机

建议采用明确的实验状态机。

```text
CREATED
   |
   v
QUEUED
   |
   v
PREPARING
   |
   v
BUILDING
   |
   v
TESTING
   |
   v
DEPLOYING
   |
   v
WARMING_UP
   |
   v
BENCHMARKING
   |
   v
VALIDATING
   |
   v
COLLECTING
   |
   v
EVALUATING
   |
   v
COMPLETED
```

异常状态：

```text
FAILED
CANCELLED
TIMEOUT
REJECTED
CLEANUP_PENDING
```

状态必须由 Worker 和 Control Plane 共同管理。

Worker 应定期上报执行进度，并支持控制面故障后的任务恢复。

## 6.2 执行步骤

### Step 1：接收任务

Worker 接收 Experiment Specification。

任务至少包含：

- Experiment ID。
- Target Program ID。
- Candidate ID。
- Adapter 版本。
- 源码版本。
- Patch。
- 参数配置。
- 运行环境。
- Benchmark 定义。
- 正确性规则。
- 资源限制。
- 超时限制。

### Step 2：准备源码

执行：

1. 获取 Git Commit。
2. 创建独立 Worktree。
3. 应用 Patch。
4. 校验 Patch。
5. 生成源码哈希。
6. 保存源码清单。

### Step 3：准备环境

执行：

1. 拉取指定基础镜像。
2. 安装或挂载构建依赖。
3. 配置运行时。
4. 配置资源限制。
5. 配置网络策略。
6. 初始化数据集。

### Step 4：构建

调用 Language Adapter。

输出：

- Build Status。
- Build Log。
- Binary Artifact。
- Dependency Manifest。
- Build Duration。
- Artifact Hash。

### Step 5：测试

执行：

- 单元测试。
- 集成测试。
- 静态检查。
- 必要的安全检查。
- 用户定义的正确性测试。

不通过则终止该候选的后续性能测试。

### Step 6：启动程序

调用 Program Adapter 启动程序。

采集：

- 启动时间。
- 进程状态。
- 资源使用量。
- 健康状态。
- 运行时信息。

### Step 7：预热

在正式 Benchmark 前执行预热。

预热时间由 Benchmark Adapter 声明，不能所有程序统一采用同一个固定值。

### Step 8：Benchmark

执行指定负载。

同时采集：

- CPU。
- Memory。
- I/O。
- Latency。
- Throughput。
- Error Rate。
- 运行时 Profile。

### Step 9：正确性验证

根据 Correctness Contract 执行：

- 输出一致性。
- 数据一致性。
- 业务不变量。
- 完整性检查。
- 故障恢复验证。

### Step 10：归档和清理

保存：

- 源码 Patch。
- 构建制品。
- 测试报告。
- Profile。
- Benchmark 结果。
- 日志。
- 环境快照。
- 资源指标。

随后销毁实验环境。

### Step 11：提交评价

Worker 只报告实验事实，不自行决定候选是否成为最优方案。

Evaluator 负责最终评价。

---

# 7. Experiment Specification 协议

## 7.1 统一实验描述

建议定义标准 Experiment Specification。

```yaml
apiVersion: rsi.example/v1
kind: Experiment

metadata:
  experiment_id: exp-000001
  task_id: task-000001
  candidate_id: candidate-000001

spec:
  target:
    program_id: order-service
    source:
      type: git
      repository: internal/order-service
      commit: abc123

  adapters:
    program: generic-process
    language: go
    runtime: linux
    benchmark: http-benchmark

  changes:
    config:
      worker_threads: 8
    patches:
      - patch_id: patch-001

  environment:
    image: golang:1.26
    cpu_limit: 8
    memory_limit: 16Gi
    network_policy: isolated

  benchmark:
    workload_id: http-throughput-v1
    warmup_seconds: 60
    duration_seconds: 300
    repetitions: 5

  correctness:
    unit_test_required: true
    integration_test_required: true
    output_validation_required: true

  constraints:
    p99_latency_max_ms: 100
    throughput_min: 9000
    error_rate_max: 0.001

  execution:
    timeout_seconds: 3600
    retry_limit: 1
```

实际协议应支持 Secret 引用、环境变量引用和制品引用，但不允许在任务描述中明文保存凭据。

## 7.2 实验 Manifest

每次执行前，Worker 生成不可变的 Manifest：

```json
{
  "experiment_id": "exp-000001",
  "source_hash": "sha256:...",
  "patch_hash": "sha256:...",
  "config_hash": "sha256:...",
  "environment_hash": "sha256:...",
  "workload_hash": "sha256:...",
  "adapter_versions": {
    "language": "1.0.0",
    "runtime": "1.0.0",
    "benchmark": "1.0.0"
  }
}
```

Manifest 用于实验复现和审计。

---

