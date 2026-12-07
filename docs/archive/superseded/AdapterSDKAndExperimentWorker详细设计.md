# RSI 通用程序自动调优平台
# Adapter SDK 与 Experiment Worker 详细设计

**文档版本：** V1.1  
**文档类型：** 核心模块详细设计  
**适用范围：** RSI 通用程序自动调优平台  
**设计重点：** 通用程序接入、插件体系、实验执行、安全隔离、性能分析和自动优化

---

# 1. 设计目标

## 1.1 核心问题

RSI 平台需要解决两个基础问题。

第一个问题：如何让任意程序接入平台？

不同程序之间存在很大差异：

- 编程语言不同。
- 构建方式不同。
- 启动方式不同。
- 运行参数不同。
- Profile 工具不同。
- Benchmark 方式不同。
- 正确性验证方式不同。
- 单进程和分布式部署模式不同。

如果将这些差异直接写进 RSI Core，平台很快就会变成一套针对特定软件的专用系统。

第二个问题：如何让 AI 生成的优化方案真正执行？

AI 生成的候选可能涉及：

- 修改源码。
- 修改配置。
- 修改启动参数。
- 替换依赖版本。
- 修改编译选项。
- 调整线程和内存管理策略。

这些操作需要在独立环境中完成构建、测试、部署和 Benchmark，并且必须能够回滚和复现。

因此，本设计将 Adapter SDK 和 Experiment Worker 作为两个独立的核心模块。

## 1.2 设计目标

### Adapter SDK

提供统一的程序接入标准，使第三方程序能够通过插件接入 RSI 平台。

需要支持：

1. 任意程序描述。
2. 多语言源码分析。
3. 不同运行时分析。
4. 参数空间声明。
5. 自定义 Benchmark。
6. 正确性验证。
7. 参数修改。
8. 源码修改。
9. 插件版本管理。
10. 插件能力发现。

### Experiment Worker

提供统一的实验执行能力，使不同程序能够在隔离环境中执行相同的优化生命周期。

需要支持：

1. 获取实验任务。
2. 准备源码和依赖。
3. 创建隔离环境。
4. 应用参数或源码 Patch。
5. 编译和测试。
6. 启动候选程序。
7. 执行 Benchmark。
8. 采集性能数据。
9. 验证正确性。
10. 输出实验报告。
11. 归档实验文件。
12. 清理实验环境。

## 1.3 设计原则

| 原则 | 说明 |
|---|---|
| Core 无领域依赖 | RSI Core 不依赖具体产品 |
| 插件化 | 语言、运行时、组件和 Benchmark 能力均可扩展 |
| 声明式 | 插件声明能力，平台根据能力编排执行 |
| 可组合 | 多个 Adapter 可以组合完成一个目标程序调优 |
| 隔离执行 | 每个候选在独立实验环境中执行 |
| 可复现 | 每个实验绑定源码、配置、环境和工作负载 |
| 正确性优先 | 正确性验证失败的候选不能进入性能排名 |
| 可审计 | 所有修改、命令和执行结果均可追溯 |
| 可降级 | 缺少专用插件时，仍可使用通用能力完成基础分析 |

---

# 2. Adapter SDK 总体架构

## 2.1 Adapter 分类

不建议只设计一个庞大的 Component Adapter 接口。

因为语言、运行时、组件和 Benchmark 属于不同层次，强行放在同一个接口中会导致插件之间耦合。

建议拆成五类 Adapter：

```text
Adapter Framework
│
├── Program Adapter
│     └── 目标程序识别和程序生命周期
│
├── Language Adapter
│     └── 源码解析、构建、测试和源码分析
│
├── Runtime Adapter
│     └── 进程、线程、CPU、Memory 和 Profile
│
├── Component Adapter
│     └── 产品领域知识、业务参数和专用验证
│
└── Benchmark Adapter
      └── 工作负载、测试执行和性能结果
```

另外增加两个公共模块：

- Config Schema：统一管理程序参数定义。
- Correctness Contract：统一管理正确性约束。

这五类 Adapter 既可以独立实现，也可以组合使用。

## 2.2 Adapter 组合机制

例如，一个 Go HTTP 服务可以使用：

```text
TargetProgram: order-service

Program Adapter:
  Generic Process Adapter

Language Adapter:
  Go Adapter

Runtime Adapter:
  Linux Process Adapter
  Go Runtime Adapter

Benchmark Adapter:
  HTTP Benchmark Adapter

Component Adapter:
  Optional
```

StarRocks 则可以使用：

```text
TargetProgram: starrocks

Program Adapter:
  StarRocks Program Adapter

Language Adapter:
  C++ Adapter

Runtime Adapter:
  Linux Process Adapter
  Linux Perf Adapter

Component Adapter:
  StarRocks Adapter

Benchmark Adapter:
  StarRocks Benchmark Adapter
```

Pulsar 则可以使用：

```text
TargetProgram: pulsar

Program Adapter:
  Pulsar Program Adapter

Language Adapter:
  Java Adapter

Runtime Adapter:
  JVM Adapter
  Linux Process Adapter

Component Adapter:
  Pulsar Adapter

Benchmark Adapter:
  Pulsar Performance Adapter
```

这意味着 RSI Core 不需要为每个目标程序创建一套新的优化流程。

## 2.3 Adapter 能力模型

每个 Adapter 在注册时必须声明自己的能力。

例如：

```yaml
apiVersion: rsi.openai.example/v1
kind: Adapter
metadata:
  name: go-language-adapter
  version: 1.0.0

spec:
  type: language

  capabilities:
    - source_analysis
    - dependency_analysis
    - build
    - unit_test
    - cpu_profile
    - memory_profile
    - patch_validation

  supported_languages:
    - go

  supported_versions:
    - "1.22"
    - "1.23"
    - "1.24"
    - "1.25"
    - "1.26"

  execution:
    isolation_required: true
    network_access: configurable
    timeout: 1800

  interfaces:
    - detect_language
    - parse_source
    - build_project
    - run_tests
    - collect_profile
    - validate_patch
```

上面的版本范围仅为插件声明格式示例，实际支持范围由具体插件实现决定。

平台根据能力选择 Adapter，而不是通过硬编码的软件名称选择插件。

## 2.4 Adapter 能力发现

建议建立统一能力注册中心。

注册中心记录：

```text
AdapterRegistry
  ├── AdapterID
  ├── AdapterType
  ├── Version
  ├── Capabilities
  ├── SupportedLanguages
  ├── SupportedRuntimes
  ├── SupportedPrograms
  ├── SupportedVersions
  ├── InputSchema
  ├── OutputSchema
  ├── Permissions
  └── Compatibility
```

当用户接入程序时，平台执行：

1. 识别程序类型。
2. 识别语言。
3. 识别运行时。
4. 识别构建系统。
5. 查询可用 Adapter。
6. 组合 Adapter。
7. 检查能力是否满足优化目标。
8. 生成接入能力报告。

如果用户只提供二进制文件，平台不应该强制要求 Language Adapter。

如果用户希望修改源码，但没有提供源码或构建能力，则平台应该明确提示只能执行运行时分析或有限参数优化。

---

# 3. Adapter SDK 接口设计

## 3.1 统一接口定义

建议 SDK 采用版本化的标准协议。

核心接口不应该直接暴露某个语言的 AST、Profile 对象或产品内部结构，而是统一输入输出模型。

逻辑接口：

```text
Adapter
  ├── Initialize
  ├── Discover
  ├── Validate
  ├── Inspect
  ├── GetCapabilities
  ├── GetParameterSchema
  ├── Analyze
  ├── CollectProfile
  ├── ApplyChange
  ├── Build
  ├── Test
  ├── Benchmark
  ├── ValidateCorrectness
  ├── CollectArtifacts
  └── Cleanup
```

实际实现时，不要求每个插件实现全部接口。

插件根据自身类型实现对应能力，并通过 Capability 声明支持范围。

## 3.2 Program Adapter

Program Adapter 是最基础的接入插件。

负责描述目标程序如何获取、启动、停止和检查。

接口：

```go
type ProgramAdapter interface {
    Discover(ctx context.Context,
        input ProgramInput) (*ProgramDescriptor, error)

    Inspect(ctx context.Context,
        target TargetRef) (*RuntimeSnapshot, error)

    Prepare(ctx context.Context,
        target TargetRef,
        env EnvironmentSpec) (*PreparedProgram, error)

    Start(ctx context.Context,
        program PreparedProgram) (*ProcessHandle, error)

    Stop(ctx context.Context,
        handle ProcessHandle) error

    HealthCheck(ctx context.Context,
        handle ProcessHandle) (*HealthResult, error)
}
```

ProgramDescriptor 示例：

```json
{
  "program_id": "order-service",
  "name": "order-service",
  "program_type": "service",
  "source_type": "git",
  "language": "go",
  "runtime": "linux",
  "build_system": "go",
  "deployment_type": "container",
  "entrypoint": "./order-service",
  "capabilities": [
    "runtime_metrics",
    "cpu_profile",
    "memory_profile",
    "parameter_tuning",
    "source_optimization"
  ]
}
```

注意：`program_type` 不应该被限制为数据库、消息中间件或 Web 服务。

建议支持：

- executable
- library
- service
- batch_job
- distributed_application
- custom

同时允许用户扩展自定义类型。

## 3.3 Language Adapter

Language Adapter 负责源码理解和构建。

接口建议：

```go
type LanguageAdapter interface {
    Detect(ctx context.Context,
        source SourceDescriptor) (*LanguageInfo, error)

    Parse(ctx context.Context,
        source SourceDescriptor) (*ProgramModel, error)

    Analyze(ctx context.Context,
        source SourceDescriptor) (*StaticAnalysisResult, error)

    Build(ctx context.Context,
        request BuildRequest) (*BuildResult, error)

    RunTests(ctx context.Context,
        request TestRequest) (*TestResult, error)

    CollectProfile(ctx context.Context,
        request ProfileRequest) (*ProfileResult, error)

    ValidatePatch(ctx context.Context,
        request PatchValidationRequest) (*PatchValidationResult, error)
}
```

### 3.3.1 统一源码分析结果

不同语言可以使用不同工具，但输出统一的 Program Model。

```json
{
  "program_id": "order-service",
  "language": "go",
  "modules": [
    {
      "name": "internal/handler",
      "functions": [
        {
          "name": "HandleOrder",
          "file": "internal/handler/order.go",
          "line_start": 30,
          "line_end": 120,
          "calls": [
            "ValidateOrder",
            "SaveOrder"
          ]
        }
      ]
    }
  ],
  "dependencies": [
    {
      "name": "github.com/example/storage",
      "version": "v1.2.0"
    }
  ]
}
```

统一模型不应该丢失语言特有信息。

例如 C++ 模板、Go Interface、Java Generic、Rust Lifetime 等信息，应以扩展字段或语言特有分析附件保留。

## 3.4 Runtime Adapter

Runtime Adapter 负责程序运行时性能数据。

统一指标结构：

```json
{
  "timestamp": "2026-11-25T10:00:00Z",
  "target_id": "order-service",
  "process_id": 12345,
  "metrics": {
    "cpu_usage_percent": 75.2,
    "cpu_seconds": 120.5,
    "rss_bytes": 1073741824,
    "heap_bytes": 536870912,
    "thread_count": 48,
    "context_switches": 120000,
    "disk_read_bytes": 1024000,
    "disk_write_bytes": 2048000,
    "network_rx_bytes": 5000000,
    "network_tx_bytes": 8000000
  }
}
```

建议将资源指标划分为：

### CPU

- CPU Usage。
- CPU-seconds。
- CPU Core Time。
- User Time。
- System Time。
- Context Switch。
- CPU Migration。

### Memory

- RSS。
- Peak RSS。
- Virtual Memory。
- Heap。
- Allocated Bytes。
- Allocation Count。
- GC Time。
- Page Fault。

### I/O

- Disk Read/Write。
- IOPS。
- Network RX/TX。
- I/O Wait。

### Runtime

- Thread Count。
- Goroutine Count。
- JVM Heap。
- GC Pause。
- Event Loop。
- Lock Contention。

指标统一采用明确单位、采集时间和采集来源，不能只记录数值而不记录单位。

## 3.5 Component Adapter

Component Adapter 用于补充具体产品的领域知识。

它主要负责：

- 软件版本识别。
- 专用参数定义。
- 专用性能指标。
- 产品运行状态。
- 领域正确性验证。
- 专用 Benchmark。
- 安全的配置变更。

例如 StarRocks Adapter 可以额外提供：

```text
StarRocksAdapter
  ├── DiscoverCluster
  ├── InspectFE
  ├── InspectBE
  ├── GetBEConfigs
  ├── GetFEConfigs
  ├── CollectCompactionMetrics
  ├── CollectQueryProfile
  ├── ApplyBEConfig
  ├── ValidateData
  └── RollbackConfig
```

Pulsar Adapter 可以提供：

```text
PulsarAdapter
  ├── DiscoverCluster
  ├── InspectBroker
  ├── InspectBookKeeper
  ├── GetBrokerConfig
  ├── CollectPublishMetrics
  ├── CollectConsumeMetrics
  ├── CollectBacklogMetrics
  ├── ApplyBrokerConfig
  ├── ValidateMessageIntegrity
  └── ValidateRecovery
```

这些接口只是领域扩展，不应成为 RSI Core 的依赖。

## 3.6 Benchmark Adapter

Benchmark Adapter 应允许用户自定义测试逻辑。

建议定义以下接口：

```go
type BenchmarkAdapter interface {
    Prepare(ctx context.Context,
        request BenchmarkRequest) error

    Warmup(ctx context.Context,
        request BenchmarkRequest) error

    Execute(ctx context.Context,
        request BenchmarkRequest) (*BenchmarkResult, error)

    Collect(ctx context.Context,
        request BenchmarkRequest) (*BenchmarkMetrics, error)

    Cleanup(ctx context.Context,
        request BenchmarkRequest) error
}
```

BenchmarkRequest：

```json
{
  "benchmark_id": "http-throughput-v1",
  "workload": {
    "duration_seconds": 300,
    "concurrency": 100,
    "request_rate": 10000
  },
  "dataset": {
    "type": "synthetic",
    "size": "10GB",
    "seed": 12345
  },
  "warmup_seconds": 60,
  "repetitions": 5
}
```

Benchmark 结果：

```json
{
  "benchmark_id": "http-throughput-v1",
  "throughput": {
    "value": 9850,
    "unit": "requests/second"
  },
  "latency": {
    "p50_ms": 10,
    "p95_ms": 25,
    "p99_ms": 42
  },
  "errors": {
    "count": 0,
    "rate": 0
  },
  "duration_seconds": 300
}
```

平台应支持用户通过容器镜像、脚本或插件包提供 Benchmark。

但脚本必须在 Worker 的隔离环境中执行。

---

# 4. 参数元数据与参数搜索空间

## 4.1 为什么需要参数元数据

不同程序的参数差异非常大。

例如：

- CPU 线程数。
- 缓存大小。
- Batch Size。
- 超时时间。
- 内存限制。
- 压缩算法。
- 调度策略。
- 并发度。

AI 不能凭借语言模型知识随意猜测参数名称和值域。

所有参数必须经过元数据注册。

## 4.2 Parameter Schema

建议统一定义：

```json
{
  "name": "worker_threads",
  "type": "integer",
  "description": "Worker thread count",
  "default": 8,
  "constraints": {
    "minimum": 1,
    "maximum": 64
  },
  "search": {
    "enabled": true,
    "strategy": "logarithmic",
    "step": 1
  },
  "change": {
    "dynamic": false,
    "restart_required": true
  },
  "risk": "medium",
  "dependencies": [],
  "version_range": ">=1.0.0"
}
```

## 4.3 参数类型

支持：

- integer
- float
- boolean
- string
- enum
- duration
- bytes
- list
- structured object

## 4.4 参数约束

需要支持：

- 最小值。
- 最大值。
- 默认值。
- 枚举值。
- 依赖关系。
- 互斥关系。
- 动态修改能力。
- 是否需要重启。
- 版本兼容性。
- 风险等级。
- 参数组合约束。

例如：

```text
Parameter A:
  min = 1
  max = 64

Parameter B:
  min = 128MB
  max = 8192MB

Constraint:
  A * B <= 64GB
```

搜索引擎必须在执行前检查参数约束。

## 4.5 参数搜索空间

Parameter Space 不只是所有参数的笛卡尔积。

实际应该支持：

- 连续变量。
- 离散变量。
- 枚举变量。
- 条件变量。
- 参数依赖。
- 参数组合限制。
- 用户锁定参数。
- 高风险参数排除。

用户可以指定某些参数不允许修改。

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

# 8. Worker 与 Control Plane 通信设计

## 8.1 通信方式

建议采用：

- REST/gRPC：任务管理和结果查询。
- NATS JetStream：实验任务分发和状态事件。
- 对象存储：Profile、日志和大型实验文件。

不要通过消息队列传输大型 Profile 或编译制品，只传输对象引用和元数据。

## 8.2 核心 API

### 创建实验

```http
POST /api/v1/experiments
```

### 查询实验

```http
GET /api/v1/experiments/{experiment_id}
```

### 取消实验

```http
POST /api/v1/experiments/{experiment_id}/cancel
```

### 获取实验日志

```http
GET /api/v1/experiments/{experiment_id}/logs
```

### 获取实验指标

```http
GET /api/v1/experiments/{experiment_id}/metrics
```

### 获取实验制品

```http
GET /api/v1/experiments/{experiment_id}/artifacts
```

### Worker 注册

```http
POST /api/v1/workers/register
```

### Worker 心跳

```http
POST /api/v1/workers/{worker_id}/heartbeat
```

### Worker 领取任务

```http
POST /api/v1/workers/{worker_id}/claim
```

### Worker 更新状态

```http
POST /api/v1/experiments/{experiment_id}/status
```

### Worker 提交结果

```http
POST /api/v1/experiments/{experiment_id}/result
```

接口必须支持：

- 幂等请求。
- 任务租约。
- 心跳超时。
- 重试策略。
- 状态校验。
- 结果去重。
- 任务取消。
- 失败恢复。

## 8.3 事件模型

建议定义统一事件：

```text
ExperimentCreated
ExperimentQueued
ExperimentStarted
SourcePrepared
BuildStarted
BuildCompleted
TestCompleted
BenchmarkStarted
BenchmarkCompleted
ProfileCollected
ValidationCompleted
ExperimentCompleted
ExperimentFailed
ExperimentCancelled
```

事件中只保存必要元数据和文件引用。

---

# 9. 安全隔离设计

## 9.1 安全原则

AI 生成的源码、构建脚本、Benchmark 脚本和依赖均视为不可信输入。

因此 Worker 不能直接在宿主机执行用户代码。

## 9.2 隔离层次

建议采用：

```text
RSI Worker
    |
    v
Worker Container
    |
    v
Execution Sandbox
    |
    +-- CPU Limit
    +-- Memory Limit
    +-- Disk Quota
    +-- PID Limit
    +-- Network Policy
    +-- Filesystem Isolation
    +-- User Namespace
    +-- Capability Restriction
    |
    v
Target Program
```

对于更高风险的执行任务，可使用 Firecracker 等微虚拟机。

## 9.3 网络隔离

默认禁止任意外网访问。

需要访问依赖仓库时，通过受控代理或预先准备的依赖镜像完成。

不允许实验脚本访问：

- 生产数据库。
- 生产消息中间件。
- Kubernetes 管理凭据。
- 宿主机敏感目录。
- 其他实验目录。

## 9.4 凭据管理

凭据由 Secret Manager 管理。

Experiment Specification 只能引用 Secret ID。

Worker 只在任务执行时获得必要的短期凭据。

## 9.5 资源限制

每个实验必须配置：

- CPU Limit。
- Memory Limit。
- Disk Quota。
- PID Limit。
- Execution Timeout。
- Network Bandwidth Limit（需要时）。
- 最大并发线程数。

避免恶意或异常程序影响 Worker 节点。

---

# 10. Benchmark 公平性与结果可信度

## 10.1 为什么需要专门设计

程序优化中，最容易出现的问题不是优化无效，而是实验数据不可信。

例如：

- 基线使用冷缓存，候选使用热缓存。
- 基线运行在 CPU 竞争环境，候选运行在空闲环境。
- 基线使用不同数据集。
- 基线和候选使用不同编译选项。
- Benchmark 持续时间太短。
- CPU 频率发生变化。
- 不同候选执行顺序产生偏差。

因此 Benchmark 必须有统一的执行规范。

## 10.2 实验环境快照

每次 Benchmark 必须记录：

- CPU 型号。
- CPU 核数。
- CPU 频率策略。
- NUMA 信息。
- 内存规格。
- 磁盘类型。
- 操作系统。
- 内核版本。
- 容器运行时。
- 编译器版本。
- 依赖版本。
- 环境变量。
- 数据集哈希。
- 工作负载版本。

## 10.3 重复测试

建议：

- 先预热。
- 执行多次重复实验。
- 记录中位数和分位数。
- 对关键指标计算置信区间。
- 对照基线和候选使用相同负载。
- 尽可能交错执行候选和基线。

对于 CPU、Memory 等指标，应区分瞬时值、峰值和稳态值。

## 10.4 资源采集与 Profile 采集分离

Profile 工具本身可能带来额外开销。

因此建议分为两类实验：

1. 正式 Benchmark：尽量低开销采集，获取真实性能。
2. Diagnostic Profiling：针对热点进行采样，获取详细调用链和资源分布。

不能直接使用高开销 Profile 结果代替真实 Benchmark 成绩。

---

# 11. 正确性验证框架

## 11.1 Correctness Contract

通用程序不能依赖某一种固定的正确性验证方式。

因此需要允许用户声明正确性契约。

例如：

```yaml
correctness:
  tests:
    - type: unit
      command: make test

    - type: integration
      command: make integration-test

    - type: output_compare
      reference: baseline-output.json

    - type: invariant
      rules:
        - name: no_lost_records
          expression: output_count == input_count
```

## 11.2 验证类型

支持：

- 单元测试。
- 集成测试。
- 输出结果比较。
- 数据校验。
- 属性测试。
- 模糊测试。
- 差分测试。
- 不变量验证。
- 稳定性测试。
- 故障恢复测试。

不同程序可以组合多种验证方式。

## 11.3 正确性门禁

执行顺序：

```text
Build
  |
  v
Unit Test
  |
  v
Integration Test
  |
  v
Business Correctness
  |
  v
Performance Benchmark
```

如果正确性测试失败，则不能将该候选认定为有效优化。

对于某些需要通过长时间运行验证的程序，还应设置稳定性测试阶段。

---

# 12. 具体接入案例

## 12.1 案例一：普通 Go HTTP 服务

目标：

降低 CPU 和内存占用，同时保证 HTTP 服务吞吐量和 P99 时延。

接入：

```text
Target Program:
  order-service

Language Adapter:
  Go Adapter

Runtime Adapter:
  Linux Process Adapter
  Go Runtime Adapter

Benchmark Adapter:
  HTTP Benchmark Adapter

Component Adapter:
  None
```

流程：

1. 接入 Git 仓库。
2. 自动识别 Go Module。
3. 解析源码和依赖。
4. 编译基线程序。
5. 启动服务。
6. 执行 HTTP Benchmark。
7. 使用 pprof 采集 CPU 和 Heap Profile。
8. AI 定位热点函数。
9. 生成参数或源码候选。
10. 重新构建。
11. 执行正确性测试。
12. 执行相同 Benchmark。
13. 对比 CPU、Memory、P99 和吞吐量。

该案例证明：没有专用 Component Adapter，通用平台仍然能够完成基本调优。

## 12.2 案例二：StarRocks

目标：

降低 StarRocks 4.0.11 存算一体 BE Compaction CPU 峰值，同时降低查询干扰。

接入：

```text
Target Program:
  StarRocks Cluster

Program Adapter:
  StarRocks Adapter

Language Adapter:
  C++ Adapter

Runtime Adapter:
  Linux Process Adapter
  Perf Adapter

Component Adapter:
  StarRocks Adapter

Benchmark Adapter:
  StarRocks Benchmark Adapter
```

重点能力：

- BE 参数发现。
- Compaction Profile。
- C++ 热点函数定位。
- 参数搜索。
- C++ Patch。
- BE 编译。
- Compaction Benchmark。
- Query P99 验证。
- 数据正确性验证。

专用 Adapter 负责 StarRocks 内部领域信息，RSI Core 仍然使用通用实验生命周期。

## 12.3 案例三：Pulsar

目标：

降低 Broker CPU 和内存成本，同时保证消息可靠性和读写性能。

接入：

```text
Target Program:
  Pulsar Cluster

Program Adapter:
  Pulsar Adapter

Language Adapter:
  Java Adapter

Runtime Adapter:
  JVM Adapter
  Linux Process Adapter

Component Adapter:
  Pulsar Adapter

Benchmark Adapter:
  Pulsar Benchmark Adapter
```

重点能力：

- Broker 参数发现。
- JFR 和 async-profiler。
- Java 热点函数分析。
- Batch 和 Dispatcher 优化。
- Broker 源码修改。
- Publish/Consume Benchmark。
- 消息完整性验证。
- 故障恢复验证。

---

# 13. 插件开发和发布规范

## 13.1 插件开发流程

```text
创建插件
   |
   v
选择插件类型
   |
   v
实现接口
   |
   v
定义 Capability
   |
   v
定义 Input/Output Schema
   |
   v
编写测试
   |
   v
执行兼容性验证
   |
   v
生成插件制品
   |
   v
注册 Adapter Registry
   |
   v
启用插件
```

## 13.2 插件打包

建议支持两种形式：

### 内置插件

适用于平台官方维护的插件。

通过平台版本统一发布。

### 外部插件

适用于用户自定义程序。

采用独立容器或受限进程运行，避免第三方插件直接获得平台内部权限。

## 13.3 插件协议

建议统一使用：

- gRPC 或 HTTP。
- JSON Schema。
- OpenAPI。
- OCI Container Image。
- 插件 Manifest。

初期不建议为了追求跨语言插件 ABI 而过早引入复杂的原生二进制插件机制。

容器化插件能更好地隔离 Python、Go、Java 等不同运行时依赖。

## 13.4 插件兼容性

插件必须声明：

- SDK 版本。
- API 版本。
- 依赖版本。
- 目标程序版本。
- 支持操作系统。
- 支持架构。
- 所需权限。

平台注册时必须进行兼容性检查。

---

# 14. 核心数据库补充设计

## 14.1 adapter_registry

记录 Adapter 注册信息。

```text
adapter_registry
  id
  name
  type
  version
  api_version
  artifact_uri
  capabilities
  supported_targets
  supported_languages
  permission_manifest
  status
  created_at
```

## 14.2 adapter_capability

```text
adapter_capability
  id
  adapter_id
  capability_name
  input_schema
  output_schema
  supported_versions
  constraints
```

## 14.3 experiment_worker

```text
experiment_worker
  id
  worker_type
  hostname
  runtime
  cpu_capacity
  memory_capacity
  available_capacity
  status
  last_heartbeat
```

## 14.4 experiment_execution

```text
experiment_execution
  id
  experiment_id
  worker_id
  sandbox_id
  execution_status
  started_at
  finished_at
  exit_code
  error_message
  manifest_hash
```

## 14.5 experiment_artifact

```text
experiment_artifact
  id
  experiment_id
  artifact_type
  artifact_uri
  content_hash
  size_bytes
  created_at
```

## 14.6 experiment_metric

```text
experiment_metric
  id
  experiment_id
  metric_name
  metric_value
  metric_unit
  metric_source
  aggregation
  sample_timestamp
```

时序数据量较大时，实际指标明细应写入 ClickHouse，而不是全部堆积在 PostgreSQL。

---

# 15. 第一阶段研发任务拆分

建议按以下顺序实现。

## 15.1 SDK 基础框架

- Adapter SDK。
- Adapter Manifest。
- Capability Registry。
- 插件生命周期。
- Schema 校验。
- 插件版本兼容性。

## 15.2 通用程序接入

- Generic Process Adapter。
- Git Source Adapter。
- Linux Runtime Adapter。
- Docker Program Adapter。
- 通用参数 Schema。
- 通用 Benchmark Adapter。

## 15.3 Worker 基础框架

- Worker Manager。
- Worker Scheduler。
- Sandbox Manager。
- Source Manager。
- Build Executor。
- Test Executor。
- Benchmark Executor。
- Resource Collector。
- Artifact Manager。

## 15.4 RSI Core 对接

- Experiment Specification。
- Experiment 状态机。
- 任务消息协议。
- Worker 心跳。
- 实验结果协议。
- 任务取消。
- 失败重试。
- 资源调度。

## 15.5 首批语言和案例

- Go Adapter。
- C++ Adapter。
- StarRocks Adapter。
- HTTP Benchmark Adapter。
- StarRocks Benchmark Adapter。

Pulsar Java Adapter 作为后续验证。

---

# 16. 第一阶段验收标准

第一阶段不应该以完成多少个 Adapter 作为唯一验收指标，而应该以是否真正实现通用调优闭环为标准。

| 验收项目 | 标准 |
|---|---|
| 程序接入 | 能接入一个无专用 Component Adapter 的程序 |
| 语言支持 | 至少支持一种完整源码优化语言 |
| 参数发现 | 能读取并验证参数 Schema |
| 基线采集 | 能采集 CPU、Memory、Latency、Throughput |
| 实验隔离 | 不同实验之间不存在可变状态污染 |
| 自动构建 | 能自动构建源码候选 |
| 正确性验证 | 能执行用户定义的测试和验证规则 |
| Benchmark | 能自动执行重复测试 |
| 结果评价 | 能对比基线与候选 |
| 可复现 | 能依据实验 Manifest 重建实验 |
| 安全性 | 用户代码不能直接访问宿主机敏感资源 |
| 扩展性 | 新增 Adapter 不需要修改 RSI Core |

建议增加一个特别重要的验收用例：

**开发一个没有预置专用 Component Adapter 的 Go HTTP 服务，使用通用 Adapter 完成接入、基线采集、参数搜索、源码修改、构建、测试、Benchmark 和结果评价。**

如果这个案例能够完整跑通，再用 StarRocks 和 Pulsar 验证领域 Adapter 的扩展能力，就能够比较有力地证明平台具备通用架构。

---

# 17. 本阶段最终架构结论

Adapter SDK 与 Experiment Worker 是 RSI 平台最重要的两个基础设施模块。

Adapter SDK 解决：

- 任意程序如何被描述。
- 不同语言如何被理解。
- 不同运行时如何被观测。
- 不同参数如何被搜索。
- 不同业务如何验证正确性。
- 不同 Benchmark 如何统一执行。

Experiment Worker 解决：

- 优化候选如何被构建。
- 源码和参数如何被修改。
- 实验如何隔离执行。
- 性能数据如何采集。
- 结果如何验证。
- 实验如何复现。
- 失败任务如何恢复。

最终形成：

**统一程序模型 + 插件化 Adapter + 标准实验协议 + 隔离 Worker + 独立评价器。**

这一设计可以保证：

1. RSI Core 不依赖 StarRocks、Pulsar 等特定产品。
2. 新增语言不需要修改核心优化流程。
3. 新增组件只需要提供领域 Adapter。
4. 没有专用 Adapter 的普通程序仍然可以接入。
5. 所有优化候选都通过统一实验框架验证。
6. 所有优化结果都能够追溯和复现。

这才是实现真正通用 RSI 平台的基础。