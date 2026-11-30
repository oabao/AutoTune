# RSI 通用程序自动调优平台详细设计方案

**项目名称：** RSI Platform（Recursive Self-Improvement Platform）  
**中文名称：** 递归自我改进与通用程序自动调优平台  
**文档版本：** V1.0  
**文档类型：** 总体架构与详细设计  
**建设目标：** 构建一个面向任意可执行程序的 AI 驱动自动调优平台，实现程序性能分析、参数优化、源码优化、自动实验、结果验证和优化策略持续进化。

---

# 1. 项目背景与建设目标

## 1.1 项目背景

随着大模型代码理解、推理和代码生成能力不断增强，AI 已经具备一定的程序分析、代码修改、性能问题定位和优化方案生成能力。

但传统 AI 编程工具主要解决的是代码编写、代码补全、代码审查和缺陷修复问题，尚未形成一个完整的自动性能优化闭环。

对于一个已经运行的程序，性能优化通常依赖工程师完成以下工作：

1. 分析程序运行指标，发现 CPU、内存、磁盘或网络等资源瓶颈。
2. 使用 Profile 工具分析热点函数和资源消耗。
3. 阅读源码，理解热点路径及其数据结构。
4. 根据经验调整程序运行参数或修改源码。
5. 重新编译、部署和执行 Benchmark。
6. 比较优化前后的性能，验证业务正确性。
7. 根据测试结果继续调整优化方案。

这一过程存在较高的专业门槛，且严重依赖工程师经验。

与此同时，程序优化并不是一次性的工作。某个程序在不同版本、不同硬件、不同数据规模和不同负载下，可能存在不同的性能瓶颈，需要不断重新分析和优化。

因此，需要建设一套能够将 AI 的程序理解能力、代码生成能力与自动化实验系统结合起来的 RSI 平台。

平台通过递归自我改进机制，不仅能够持续优化目标程序，还能够逐步改进自身的优化策略、实验效率和问题分析能力。

## 1.2 核心建设目标

建设一个面向任意可执行程序的通用自动调优平台。

平台不限定目标程序的编程语言、业务领域、部署方式或软件类型，只要目标程序能够被构建、运行、测试和观测，就可以通过标准化接入机制纳入优化范围。

核心目标：

**在不改变程序业务语义和正确性的前提下，通过 AI 自动分析、搜索和验证，持续降低程序运行所需的资源成本，同时满足用户定义的性能约束。**

主要优化目标：

- 降低 CPU 使用量和 CPU 峰值。
- 降低内存占用和内存分配成本。
- 降低磁盘 I/O 和网络 I/O 开销。
- 降低响应时延。
- 提高吞吐量。
- 改善资源利用率。
- 提高程序在特定运行环境下的整体性能。

平台支持三类优化方式：

| 优化方式 | 说明 | 示例 |
|---|---|---|
| 参数优化 | 调整程序已有的运行参数 | 线程数、缓存大小、Batch Size |
| 源码优化 | 修改程序实现逻辑 | 减少内存分配、消除冗余拷贝、优化算法 |
| 联合优化 | 同时搜索参数和源码组合 | 调整线程策略并修改任务调度实现 |

三类优化方式可以独立使用，也可以按照由简单到复杂的顺序逐步组合。

## 1.3 平台定位

平台不是一个单纯的 AI Agent，也不是一个传统的自动参数调优工具，而是一套由 AI 驱动的程序性能持续优化系统。

其核心能力包括：

1. 任意程序接入和环境识别。
2. 多语言程序理解。
3. 运行时性能画像。
4. 参数空间建模。
5. 源码级性能分析。
6. 自动优化方案生成。
7. 自动化构建、测试和 Benchmark。
8. 多目标性能评价。
9. 优化经验沉淀。
10. RSI 策略递归进化。

平台最终应具备以下能力：

- 能够理解目标程序。
- 能够发现目标程序的性能问题。
- 能够提出可验证的优化假设。
- 能够自主生成优化候选。
- 能够独立执行实验。
- 能够通过实验结果判断优化是否有效。
- 能够根据历史结果调整下一轮优化策略。

---

# 2. 平台总体设计原则

## 2.1 通用核心与专用适配分离

这是整个系统最重要的架构原则。

平台不能将 StarRocks、Pulsar、ClickHouse 等具体产品的内部实现直接写入 RSI Core。

建议采用：

**通用 RSI Core + Language Adapter + Runtime Adapter + Component Adapter。**

其中：

- RSI Core：负责优化任务、目标约束、Agent 编排、实验管理、搜索策略和结果评价。
- Language Adapter：负责不同编程语言的源码理解、构建、测试和运行时分析。
- Runtime Adapter：负责不同运行时和执行环境的性能采集与控制。
- Component Adapter：负责特定软件产品的业务语义、专用指标、参数定义和正确性验证。

平台核心不需要理解某个产品的具体业务实现，只需要通过标准接口获取程序信息、运行数据、参数和实验结果。

## 2.2 以程序为核心，而不是以组件为核心

平台的基本管理对象是 Target Program。

Target Program 可以是：

- 一个独立可执行程序。
- 一个微服务。
- 一个多进程应用。
- 一个分布式系统。
- 一个容器化服务。
- 一个软件组件。
- 一个完整的软件项目。
- 一个由多个子系统组成的应用。

因此，平台需要同时支持单进程优化和分布式系统优化。

例如：

- 优化一个 Go 编写的 HTTP 服务。
- 优化一个 C++ 存储引擎。
- 优化一个 Java 消息 Broker。
- 优化一个 Python 数据处理程序。
- 优化一个由多个节点组成的数据库集群。

## 2.3 实验驱动，而不是模型驱动

大模型生成的优化方案只是候选方案，不能直接被认为是有效优化。

每次优化都必须经过：

优化假设 → 候选生成 → 构建 → 正确性测试 → Benchmark → 性能评价。

真实实验结果才是优化是否成功的最终依据。

## 2.4 正确性优先于性能

所有优化必须遵守业务语义约束。

不能通过以下方式获得虚假的性能收益：

- 丢弃业务请求。
- 跳过业务处理。
- 降低数据持久化等级。
- 减少必须执行的计算。
- 降低消息可靠性。
- 返回不完整或错误结果。
- 通过减少吞吐量掩盖 CPU 使用量。

正确性验证应作为强制门禁，优先级高于性能收益。

## 2.5 优化过程可追溯、可复现

每个实验都需要记录：

- 基础源码版本。
- 修改后的源码版本。
- 参数配置。
- 运行环境。
- 数据集。
- 工作负载。
- 构建环境。
- Benchmark 版本。
- 测试结果。
- 性能指标。
- 优化结论。

只有能够复现的实验结果，才能进入最终优化候选集。

---

# 3. 平台总体架构

## 3.1 架构分层

平台采用分层、插件化、控制面与实验执行面分离的架构。

整体划分为七个逻辑层次：

1. User Experience：用户交互层。
2. Control Plane：平台控制平面。
3. RSI Intelligence：AI 智能决策层。
4. Program Intelligence：程序理解层。
5. Optimization Engine：优化搜索引擎。
6. Experiment Plane：实验执行层。
7. Evolution & Knowledge：知识与进化层。

底层通过统一 Adapter 接入任意目标程序。

### 3.1.1 架构关系

```text
                         User
                          |
                +--------------------+
                |   User Experience  |
                | Project / Task     |
                | Experiment / Report|
                +--------------------+
                          |
                +--------------------+
                |    Control Plane   |
                | API / Project      |
                | Task / Scheduler   |
                | Workflow / Policy  |
                +--------------------+
                          |
                +--------------------+
                |  RSI Intelligence  |
                | Planner            |
                | Analyst            |
                | Optimizer          |
                | Experimenter       |
                | Evaluator          |
                | Meta-Optimizer     |
                +--------------------+
                          |
          +---------------+----------------+
          |                                |
+----------------------+       +----------------------+
| Program Intelligence |       | Optimization Engine  |
| Code Analysis        |       | Parameter Search      |
| AST / IR              |       | Bayesian Optimization |
| Call Graph            |       | Evolutionary Search   |
| Runtime Profile       |       | Candidate Selection   |
| Dependency Analysis   |       | Multi-objective Opt.  |
+----------------------+       +----------------------+
          |                                |
          +---------------+----------------+
                          |
                +--------------------+
                |  Experiment Plane  |
                | Build / Test       |
                | Sandbox            |
                | Benchmark          |
                | Monitor            |
                | Validator          |
                +--------------------+
                          |
                +--------------------+
                | Adapter Framework  |
                | Language Adapter   |
                | Runtime Adapter    |
                | Component Adapter  |
                +--------------------+
                          |
     +--------------------+--------------------+
     |                    |                    |
+-----------+        +-----------+        +-----------+
| Go/C/C++  |        | Java/Rust |        | Python    |
+-----------+        +-----------+        +-----------+
     |                    |                    |
     +--------------------+--------------------+
                          |
                 Any Target Program

                          |
                +--------------------+
                | Evolution &        |
                | Knowledge           |
                | Experiment History  |
                | Optimization Cases  |
                | Strategy Versions   |
                | Performance Models  |
                +--------------------+
```

以上是逻辑架构。实际部署时，各层可以拆分为独立服务，也可以在 MVP 阶段合并部署。

## 3.2 各层职责

### 3.2.1 用户交互层

负责平台的所有用户操作。

主要功能：

- 项目管理。
- 目标程序接入。
- 优化任务创建。
- 优化目标定义。
- 实验进度展示。
- 性能指标展示。
- 优化方案对比。
- 变更审批。
- 优化报告。
- 知识库浏览。

用户不需要理解底层 Agent 的执行过程，只需要定义目标程序和优化目标。

### 3.2.2 Control Plane

负责平台任务和资源管理。

主要服务：

- API Gateway。
- Project Service。
- Target Program Service。
- Optimization Task Service。
- Workflow Service。
- Experiment Scheduler。
- Worker Manager。
- Permission Service。
- Approval Service。
- Version Manager。

核心职责是管理优化任务的生命周期，并保证实验能够可靠执行。

### 3.2.3 RSI Intelligence

负责分析问题、生成优化方案和调整优化策略。

包含六个核心 Agent：

| Agent | 核心职责 |
|---|---|
| Planner | 理解用户目标，拆分优化任务 |
| Analyst | 分析程序、运行数据和性能瓶颈 |
| Optimizer | 生成参数和源码优化候选 |
| Experimenter | 组织实验并调用实验执行服务 |
| Evaluator | 判断正确性和性能收益 |
| Meta-Optimizer | 优化 RSI 自身的搜索和决策策略 |

Agent 不直接承担长时间运行的构建、Benchmark 和部署任务，而是通过控制平面提交任务，由独立 Worker 执行。

### 3.2.4 Program Intelligence

这是实现通用程序调优的基础能力层。

主要包括：

- 源码解析。
- 语法树分析。
- 类型分析。
- 调用链分析。
- 依赖关系分析。
- 数据结构分析。
- CPU Profile 分析。
- Heap Profile 分析。
- I/O Profile 分析。
- 运行时行为分析。
- 参数空间建模。

目标是构建统一的程序语义模型，使 RSI Core 能够理解不同语言、不同程序的基本结构和运行特征。

### 3.2.5 Optimization Engine

负责生成和搜索优化候选。

主要包括：

- Parameter Optimizer。
- Source Optimizer。
- Hybrid Optimizer。
- Bayesian Optimizer。
- Evolutionary Search。
- Rule-based Search。
- Candidate Manager。
- Pareto Selector。

### 3.2.6 Experiment Plane

负责真正执行实验。

主要组件：

- Build Worker。
- Test Worker。
- Benchmark Worker。
- Sandbox Manager。
- Resource Monitor。
- Correctness Validator。
- Performance Evaluator。
- Artifact Manager。

实验执行环境必须与生产环境隔离。

### 3.2.7 Evolution & Knowledge

负责长期积累优化经验。

主要内容：

- 优化成功案例。
- 优化失败案例。
- 参数调优经验。
- 源码优化模式。
- 代码热点模式。
- 性能预测模型。
- Agent 策略版本。
- 实验历史。
- 优化知识关联。

该层是平台长期实现跨程序、跨语言和跨组件经验迁移的基础。

---

# 4. 通用程序模型设计

## 4.1 Target Program 抽象

平台将所有优化对象抽象为：

```text
TargetProgram = {
    Source,
    Build,
    Config,
    Runtime,
    Environment,
    Workload,
    CorrectnessContract
}
```

各部分含义：

| 属性 | 说明 |
|---|---|
| Source | 程序源码、二进制或制品 |
| Build | 构建方式、编译器、依赖和构建参数 |
| Config | 程序运行参数和配置 |
| Runtime | 运行时、进程、线程和执行模型 |
| Environment | OS、CPU、内存、容器、硬件等 |
| Workload | 实际工作负载和 Benchmark |
| CorrectnessContract | 程序必须满足的业务正确性要求 |

平台根据接入方式，允许部分字段缺失。

例如：

- 只接入二进制程序时，可以没有 Source。
- 只做参数调优时，可以不开放源码修改。
- 通过 Git 接入源码时，可以同时执行参数和源码优化。
- 接入分布式系统时，Environment 和 Runtime 可以包含多个节点。

## 4.2 程序优化范围

平台支持不同粒度的优化对象：

| 粒度 | 示例 |
|---|---|
| Function | 优化某个热点函数 |
| Module | 优化某个模块 |
| Process | 优化单个进程 |
| Service | 优化一个微服务 |
| Node | 优化单节点程序运行 |
| Cluster | 优化分布式集群 |
| Application | 优化多个组件组成的应用 |

平台需要支持不同粒度的指标聚合和实验管理。

## 4.3 统一程序语义模型

建议建立统一的 Program Representation：

```text
Program
 ├── Module
 │    ├── Function
 │    ├── Class
 │    ├── DataStructure
 │    ├── Dependency
 │    └── CallGraph
 │
 ├── Input
 ├── Output
 ├── Runtime
 ├── Resource
 ├── Config
 ├── PerformanceProfile
 └── CorrectnessContract
```

统一模型只描述跨语言的程序语义和运行特征。

具体语言的 AST、类型信息、编译器中间表示和运行时细节仍由 Language Adapter 提供。

不建议强制将所有语言转换为 LLVM IR，因为 Java、Python、Go、Rust 等语言的运行时和执行模型存在明显差异。

## 4.4 多语言支持

建议第一批支持：

| 语言 | 源码分析 | Profile | 构建 |
|---|---|---|---|
| C/C++ | Clang AST、Tree-sitter | perf、火焰图 | CMake、Make、Bazel |
| Go | go/ast、go/types | pprof | go build |
| Java | JDT、字节码分析 | JFR、async-profiler | Maven、Gradle |
| Rust | rust-analyzer | perf | Cargo |
| Python | Python AST | cProfile、py-spy | pip、uv、Poetry |

后续扩展 JavaScript、C#、PHP、Swift 等语言。

工具的使用应通过插件机制，不应在 RSI Core 中绑定特定语言。

---

# 5. Adapter 插件体系

Adapter 是平台实现任意程序接入能力的关键。

建议采用四类 Adapter。

## 5.1 Language Adapter

负责特定编程语言的源码和构建能力。

统一接口：

```text
LanguageAdapter
  ├── detect_language()
  ├── parse_source()
  ├── build_project()
  ├── run_tests()
  ├── analyze_ast()
  ├── analyze_types()
  ├── analyze_dependencies()
  ├── collect_profile()
  ├── analyze_hotspots()
  ├── apply_patch()
  └── validate_patch()
```

## 5.2 Runtime Adapter

负责程序运行时的观测和控制。

例如：

- Linux Process Adapter。
- JVM Adapter。
- Go Runtime Adapter。
- Python Runtime Adapter。
- Container Adapter。
- Kubernetes Adapter。
- eBPF Adapter。

统一接口：

```text
RuntimeAdapter
  ├── discover_runtime()
  ├── inspect_process()
  ├── collect_metrics()
  ├── collect_cpu_profile()
  ├── collect_memory_profile()
  ├── collect_io_profile()
  ├── inspect_threads()
  ├── apply_runtime_config()
  └── restart_or_reload()
```

## 5.3 Component Adapter

负责特定产品或组件的业务语义和专用能力。

例如：

- StarRocks Adapter。
- Pulsar Adapter。
- ClickHouse Adapter。
- Redis Adapter。
- Kafka Adapter。
- MySQL Adapter。

统一接口：

```text
ComponentAdapter
  ├── discover()
  ├── inspect()
  ├── get_parameters()
  ├── get_constraints()
  ├── collect_profile()
  ├── analyze()
  ├── apply_config()
  ├── build()
  ├── benchmark()
  ├── validate()
  └── rollback()
```

Component Adapter 不是通用平台的必选依赖。

对于没有专用 Adapter 的普通程序，平台可以通过通用 Process Adapter、Language Adapter 和 Benchmark Adapter 完成基本调优。

专用 Adapter 的作用是补充领域知识、业务指标和正确性验证能力，而不是限制程序接入范围。

## 5.4 Benchmark Adapter

不同程序的 Benchmark 方式差异很大，需要单独抽象。

```text
BenchmarkAdapter
  ├── prepare_dataset()
  ├── prepare_workload()
  ├── warmup()
  ├── execute()
  ├── collect_results()
  ├── compare_results()
  └── cleanup()
```

支持：

- 用户自定义 Benchmark 脚本。
- 单元测试。
- 集成测试。
- 压力测试。
- 回放真实流量。
- 标准 Benchmark 套件。
- 领域专用 Benchmark。

如果用户无法提供有效的业务负载和正确性判定标准，平台仍可做初步静态分析和运行时分析，但不能宣称已经完成可靠的自动优化。

## 5.5 Adapter 插件管理

每个 Adapter 必须提供：

- 插件名称和版本。
- 支持的目标类型。
- 支持的语言和运行时。
- 支持的软件版本范围。
- 接口实现。
- 配置 Schema。
- 参数元数据。
- 安全权限声明。
- 兼容性声明。
- 测试用例。

插件应版本化，支持安装、升级、禁用和回滚。

---

# 6. RSI 优化闭环设计

## 6.1 总体工作流程

```text
用户创建项目
      |
      v
识别 Target Program
      |
      v
选择 Adapter
      |
      v
建立 Baseline
      |
      v
定义优化目标和约束
      |
      v
Planner 制定计划
      |
      v
Analyst 分析程序和性能
      |
      v
生成 Optimization Hypothesis
      |
      v
Optimizer 生成候选方案
      |
      v
Candidate Versioning
      |
      v
Build / Unit Test
      |
      v
Correctness Validation
      |
      v
Benchmark
      |
      v
Performance Evaluation
      |
      +---- 不满足约束 ---> 淘汰并记录原因
      |
      v
Pareto Candidate Selection
      |
      v
更新知识和搜索策略
      |
      v
是否继续优化？
      |
   +--+--+
   |     |
  是     否
   |     |
   v     v
下一轮  输出优化结果
```

## 6.2 Baseline 建立

Baseline 是所有优化结果的比较基础。

需要采集：

### 资源指标

- CPU Usage。
- CPU-seconds。
- Peak RSS。
- Steady-state RSS。
- Heap Allocation。
- Disk Read/Write。
- Network Traffic。
- Context Switch。
- Thread Count。
- GC Time（适用时）。

### 性能指标

- Throughput。
- P50/P95/P99 Latency。
- Request Error Rate。
- Queue Length。
- Processing Time。
- Workload Completion Time。

### 正确性指标

- 单元测试结果。
- 集成测试结果。
- 数据校验结果。
- 输出一致性。
- 业务不变量。
- 故障恢复行为。

Baseline 应进行预热和多次重复测试，并记录环境信息和统计波动。

## 6.3 优化假设生成

Analyst 不应直接修改程序，而是先生成明确的优化假设。

每个假设包含：

```text
OptimizationHypothesis = {
    id,
    problem,
    evidence,
    root_cause,
    proposed_change,
    expected_benefit,
    affected_scope,
    correctness_risk,
    performance_risk,
    validation_method
}
```

例如：

问题：CPU 使用率过高。

证据：Profile 显示某个函数占用 35% CPU。

原因假设：循环中存在重复内存分配和对象构造。

优化方案：复用对象或调整数据结构。

预期收益：降低分配次数和 CPU 开销。

验证方式：相同数据集、相同负载下执行 Benchmark，比较 CPU-seconds 和内存分配量。

每个优化假设都必须具有可验证的证据和明确的验证方法。

## 6.4 Candidate 生成

候选分为三类：

### A. Parameter Candidate

只修改参数。

例如：

```text
Candidate-A
  compact_threads: 8 -> 4
  cache_size: 1024MB -> 768MB
```

### B. Source Candidate

只修改源码。

例如：

- 减少内存分配。
- 减少数据拷贝。
- 优化锁竞争。
- 改善算法复杂度。
- 调整对象生命周期。
- 优化数据结构。
- 优化批量处理。

### C. Hybrid Candidate

参数和源码组合优化。

每个 Candidate 必须绑定独立的 Git Worktree、配置快照和实验目录。

## 6.5 实验管理

每次实验应包含：

```text
Experiment = {
    experiment_id,
    task_id,
    candidate_id,
    parent_experiment_id,
    source_commit,
    patch,
    config_snapshot,
    environment_snapshot,
    workload_id,
    build_artifact,
    test_result,
    benchmark_result,
    metrics,
    status
}
```

实验之间不能共享可变源码目录、临时配置和运行状态。

实验支持：

- 串行执行。
- 并行执行。
- 失败重试。
- 超时终止。
- 资源限制。
- 结果归档。
- 实验复现。

---

# 7. 优化算法与多目标搜索

## 7.1 多目标优化模型

平台默认采用约束多目标优化，而不是简单加权求和。

例如：

```text
Minimize:
  CPU
  Memory
  DiskIO
  NetworkIO

Subject to:
  P99Latency <= Lmax
  Throughput >= Qmin
  ErrorRate <= Emax
  Correctness = TRUE
  BusinessSemantics = PRESERVED
```

具体目标由用户选择。

不同程序的目标函数可以不同。

例如：

- 计算程序：CPU-seconds、运行时间。
- Web 服务：CPU、Memory、P99、吞吐量。
- 数据库：CPU、Memory、Query Latency、Load Throughput。
- 消息系统：CPU、Memory、Publish/Consume Latency、消息可靠性。
- 离线任务：总执行时间、峰值内存、单位数据处理成本。

## 7.2 指标归一化

不同程序的指标量纲不同，需要统一指标定义。

建议使用单位工作量资源成本：

```text
CPU Cost =
  Total CPU Seconds / Completed Work Units

Memory Cost =
  Peak RSS / Completed Work Units
```

但峰值内存并不总适合直接除以工作量，因此还应保留原始 Peak RSS 和稳态 RSS。

平台应同时保留：

- 原始指标。
- 归一化指标。
- 基线对比指标。
- 统计置信度。

## 7.3 优化算法组合

| 算法 | 适用场景 |
|---|---|
| Rule-based | 已知优化规则、参数边界 |
| Grid Search | 小规模离散参数 |
| Random Search | 初始探索 |
| Bayesian Optimization | 实验成本高的参数空间 |
| Evolutionary Search | 复杂组合和多目标搜索 |
| LLM Reasoning | 源码理解和优化假设 |
| Meta-Optimization | 搜索策略递归改进 |

建议初期使用 Rule-based + Random Search + Bayesian Optimization + LLM Reasoning。

不要将强化学习作为第一阶段唯一优化算法。其训练和反馈成本较高，且不适合一开始就面对高成本、低频次的源码修改实验。

## 7.4 Pareto Front

对于 CPU 和 Memory 两个目标，可能存在多个有效候选：

- Candidate A：CPU 最低。
- Candidate B：Memory 最低。
- Candidate C：CPU 和 Memory 综合均衡。

这些方案不一定存在唯一最优解。

平台应保留 Pareto Front，并让用户根据业务目标选择。

---

# 8. Meta-Optimizer：递归自我改进设计

## 8.1 建设目标

Meta-Optimizer 不直接负责优化目标程序，而是负责改进 RSI 自身的优化方法。

其优化对象包括：

- Agent 执行策略。
- Prompt 版本。
- 分析流程。
- 工具调用顺序。
- 参数搜索策略。
- 实验预算分配。
- 候选选择策略。
- 优化假设质量。
- 不同优化方法的组合方式。

## 8.2 自我改进闭环

```text
收集 RSI 历史实验
       |
       v
分析成功和失败原因
       |
       v
识别低效优化策略
       |
       v
生成新策略版本
       |
       v
在独立验证任务集上执行
       |
       v
比较优化效率和最终收益
       |
       v
是否优于旧策略？
       |
   +---+---+
   |       |
  是       否
   |       |
   v       v
候选策略  记录失败
   |
   v
人工审批或策略门禁
   |
   v
正式启用
```

## 8.3 防止自我评价作弊

Meta-Optimizer 不允许自行修改以下核心规则：

- 正确性验证标准。
- 业务约束。
- 安全策略。
- 实验环境隔离规则。
- 评价器的可信边界。
- 生产发布审批机制。

新策略必须使用独立验证任务集，避免仅在自己参与调优的任务上表现良好。

---

# 9. 实验执行环境设计

## 9.1 控制面与执行面分离

控制面负责：

- 接收任务。
- 调度实验。
- 管理状态。
- 维护元数据。
- 生成实验计划。

执行面负责：

- 拉取代码。
- 构建程序。
- 执行测试。
- 部署候选。
- 执行 Benchmark。
- 采集资源指标。
- 生成实验报告。

## 9.2 Sandbox

建议使用容器和 Kubernetes 作为默认执行环境。

对于高风险或不可信程序，可采用 Firecracker 等微虚拟机进一步隔离。

每个 Worker 必须具备：

- CPU 限制。
- Memory 限制。
- 磁盘配额。
- 执行时间限制。
- 网络访问策略。
- 文件系统隔离。
- 凭据隔离。
- 进程权限控制。

## 9.3 实验公平性

为了保证结果可靠，需要控制：

- CPU 型号和频率。
- NUMA 结构。
- 内存规格。
- 磁盘类型。
- 操作系统。
- 内核版本。
- 编译器版本。
- 依赖版本。
- 数据集。
- 工作负载。
- 并发程度。

实验应执行多轮预热、重复测试和交错测试顺序，降低环境噪声。

对于有明显随机性的程序，应记录随机种子和统计置信区间。

## 9.4 实验分级

建议采用三级实验：

| 级别 | 内容 | 目的 |
|---|---|---|
| L1 | 静态分析、编译、单元测试 | 快速淘汰明显无效方案 |
| L2 | 小规模 Benchmark | 初步性能筛选 |
| L3 | 完整负载和长时间稳定性测试 | 确认最终收益 |

只有通过前一级的候选才能进入后一级。

---

# 10. 用户旅程设计

## 10.1 用户使用流程

平台用户旅程：

1. 创建项目。
2. 接入目标程序。
3. 识别运行环境。
4. 建立性能基线。
5. 定义优化目标和约束。
6. AI 自动分析瓶颈。
7. AI 生成优化假设。
8. 自动生成候选方案。
9. 执行隔离实验。
10. 评价候选方案。
11. 选择最优方案。
12. 审批生产变更。
13. 灰度发布。
14. 持续观察和回滚。
15. 积累知识并持续优化。

## 10.2 创建项目

用户可以选择：

- Git 仓库。
- 二进制程序。
- Docker 镜像。
- Kubernetes 工作负载。
- 远程服务。
- 自定义程序接入。

平台自动识别：

- 编程语言。
- 构建系统。
- 运行时。
- 依赖。
- 启动方式。
- 参数入口。
- 测试方式。
- 运行环境。

无法自动识别的部分通过项目向导补充。

## 10.3 定义优化任务

用户选择：

- 优化 CPU。
- 优化 Memory。
- 优化 I/O。
- 优化响应时延。
- 优化吞吐量。
- 综合优化。

并定义约束：

- 正确性要求。
- 最低吞吐量。
- 最大响应时延。
- 最大错误率。
- 资源上限。
- 优化时间预算。
- 允许修改范围。
- 生产变更权限。

用户可以通过自然语言补充优化目标。

## 10.4 查看优化过程

优化工作台展示：

- 当前执行阶段。
- Agent 分析结论。
- 性能热点。
- 优化假设。
- 候选参数。
- 源码 Patch。
- 构建结果。
- 测试结果。
- Benchmark 数据。
- 候选淘汰原因。

用户可以查看详细技术证据，也可以只关注最终结果。

## 10.5 优化结果

平台生成：

- 优化前后性能对比。
- CPU 和 Memory 变化。
- 吞吐量和时延变化。
- 正确性测试结果。
- 优化 Patch。
- 参数变更清单。
- 实验环境。
- 风险分析。
- 回滚方案。

最终提供多个 Pareto 候选，而不是强行给出一个唯一方案。

---

# 11. 首批验证案例设计

StarRocks 和 Pulsar 作为首批案例，主要用于验证通用平台的能力，不构成平台的产品边界。

## 11.1 StarRocks Adapter

首个案例建议采用 StarRocks 4.0.11，重点验证存算一体 BE 的 Compaction 性能优化。

目标：

- 降低 Compaction CPU 峰值。
- 降低单位数据量的 CPU 成本。
- 降低内存占用。
- 减少对 Query 的干扰。
- 保持 Compaction 进度和数据正确性。

优化对象：

- BE 参数。
- Compaction 任务调度。
- Segment Reader/Writer。
- Column Reader/Writer。
- Chunk/Column 内存分配。
- 数据排序和编码。
- I/O 调度。

性能指标：

- Compaction CPU-seconds。
- CPU 峰值。
- Peak RSS。
- Compaction Score。
- Compaction Throughput。
- Query P99。
- Query Throughput。
- 数据一致性。

实施顺序：

1. 参数自动调优。
2. Profile 分析。
3. 热点函数定位。
4. C++ Patch 生成。
5. 自动编译。
6. Benchmark。
7. 查询干扰验证。
8. 结果评价。

StarRocks 的参数搜索空间必须来自对应版本实际配置定义，包括参数类型、默认值、上下界、动态属性、重启要求和依赖关系，不能让 LLM 自行猜测参数。

## 11.2 Pulsar Adapter

Pulsar 用于验证平台对 Java 程序、分布式系统和跨组件优化的支持能力。

优化对象：

- Broker。
- BookKeeper。
- Producer。
- Consumer。

第一阶段建议只做 Broker。

主要性能指标：

- Publish CPU Cost。
- Consume CPU Cost。
- Peak RSS。
- Direct Memory。
- Publish Latency。
- Consume Latency。
- Throughput。
- Backlog。
- Storage I/O。

优化方向：

- Batch 策略。
- Dispatcher。
- ByteBuf 拷贝。
- 对象分配。
- 锁竞争。
- Managed Ledger 读取。
- 线程池配置。

后续扩展 BookKeeper 时，必须严格保持 Journal、Ledger、ACK 和故障恢复语义。

## 11.3 通用程序验证案例

除 StarRocks 和 Pulsar 外，建议增加以下类型的验证程序：

| 类型 | 验证目标 |
|---|---|
| Go HTTP 服务 | Go Adapter、pprof、HTTP Benchmark |
| C++ 计算程序 | C++ Adapter、perf、源码 Patch |
| Java 服务 | JVM Adapter、JFR、GC 分析 |
| Python 数据处理程序 | Python Adapter、内存和 CPU 优化 |
| Rust 程序 | Cargo 构建、Profile、源码优化 |

这些案例用于验证平台是否真正具备跨语言、跨运行时和跨程序类型的通用能力。

---

# 12. 服务拆分与技术选型

## 12.1 推荐技术栈

| 模块 | 推荐技术 | 说明 |
|---|---|---|
| 前端 | React + TypeScript | 平台管理和可视化 |
| API | Go | 控制面接口 |
| Workflow | LangGraph | Agent 流程编排 |
| LLM Gateway | LiteLLM / OpenAI-compatible API | 模型接入和切换 |
| Scheduler | Go | 实验调度 |
| Worker | Go / Python | 实验执行 |
| Source Analysis | Tree-sitter、Clang 等 | 多语言分析 |
| Profile | perf、pprof、JFR、eBPF | 运行时观测 |
| Sandbox | Docker、Kubernetes | 实验隔离 |
| Message Queue | NATS JetStream | 异步任务和事件 |
| Metadata | PostgreSQL | 平台业务数据 |
| Metrics | ClickHouse | 实验性能数据 |
| Artifact | S3 / RustFS | Profile、日志和制品 |
| Knowledge | PostgreSQL + pgvector | 优化知识检索 |
| Source Version | Git | 源码和 Patch 管理 |

LangGraph 只负责 Agent 工作流，不负责长时间实验任务的生命周期管理。

## 12.2 服务部署建议

初期采用模块化单体与独立 Worker 混合部署。

控制面可以先合并：

- API Service。
- Project Service。
- Task Service。
- Workflow Service。

独立部署：

- Agent Worker。
- Build Worker。
- Benchmark Worker。
- Analysis Worker。

随着实验规模扩大，再拆分调度、知识、评价和插件服务。

---

# 13. 数据模型设计

建议初期建立以下核心实体。

| 实体 | 作用 |
|---|---|
| Project | 项目 |
| TargetProgram | 目标程序 |
| RuntimeEnvironment | 运行环境 |
| Adapter | 接入插件 |
| OptimizationTask | 优化任务 |
| Objective | 优化目标 |
| Constraint | 约束条件 |
| Baseline | 性能基线 |
| Experiment | 实验 |
| Candidate | 优化候选 |
| SourcePatch | 源码修改 |
| ConfigChange | 参数修改 |
| BenchmarkRun | Benchmark 执行记录 |
| Metric | 性能指标 |
| CorrectnessResult | 正确性验证 |
| EvaluationResult | 评价结果 |
| Knowledge | 优化知识 |
| Strategy | 优化策略 |
| StrategyVersion | 策略版本 |
| Approval | 变更审批 |

数据之间的关系：

```text
Project
  |
  +-- TargetProgram
  |      |
  |      +-- RuntimeEnvironment
  |      +-- Adapter
  |
  +-- OptimizationTask
          |
          +-- Objective
          +-- Constraint
          +-- Baseline
          |
          +-- Experiment
                  |
                  +-- Candidate
                  |      +-- SourcePatch
                  |      +-- ConfigChange
                  |
                  +-- BenchmarkRun
                  |      +-- Metric
                  |
                  +-- CorrectnessResult
                  |
                  +-- EvaluationResult
```

Experiment 支持父子关系，形成实验演进树。

每个候选可以追溯其来源实验、父候选和修改内容。

---

# 14. 平台安全与权限设计

## 14.1 三种运行模式

### Observe 模式

- 只读访问。
- 自动采集指标。
- 自动分析。
- 生成优化建议。
- 不修改目标程序。

### Experiment 模式

- 在隔离环境中修改源码。
- 自动调整参数。
- 自动编译和测试。
- 自动 Benchmark。
- 自动淘汰失败候选。

### Production 模式

- 需要用户审批。
- 执行灰度发布。
- 持续监控。
- 触发回滚条件时执行回滚。

## 14.2 安全边界

必须具备：

- 最小权限。
- 凭据隔离。
- 网络访问控制。
- 文件系统隔离。
- 容器资源限制。
- 执行超时。
- 操作审计。
- Git 版本追踪。
- Patch 回滚。
- 实验环境与生产环境隔离。

禁止 Agent 未经审批直接修改生产系统。

## 14.3 生产变更保护

生产发布必须包含：

- 变更内容。
- 影响范围。
- 预期收益。
- 风险分析。
- 灰度比例。
- 监控指标。
- 回滚条件。
- 回滚操作。

生产优化不能以实验室 Benchmark 结果代替线上验证。

---

# 15. 非功能性要求

| 类别 | 要求 |
|---|---|
| 可扩展性 | 支持增加语言、运行时、组件和 Benchmark 插件 |
| 可复现性 | 同一实验能够还原源码、配置和环境 |
| 可观测性 | 记录完整的实验和 Agent 执行轨迹 |
| 高可用 | 控制面故障不能导致已运行实验失去状态 |
| 安全性 | 不可信源码和脚本必须隔离执行 |
| 可审计性 | 所有修改、审批和发布均有记录 |
| 可移植性 | 支持容器、虚拟机和裸机环境 |
| 可维护性 | Adapter 和 RSI Core 独立演进 |
| 模型可替换 | 支持不同模型和模型服务 |
| 成本可控 | 控制模型调用、实验并发和 Benchmark 预算 |

---

# 16. 分阶段实施路线

建议分为四个阶段。

## Phase 1：通用 RSI Core MVP

目标：建立可运行的自动实验闭环。

主要建设内容：

- 项目管理。
- Target Program 模型。
- Adapter Framework。
- 优化任务管理。
- Baseline 采集。
- 参数元数据。
- 参数自动搜索。
- Benchmark 执行。
- 正确性验证。
- Pareto 评价。
- 实验历史和结果追踪。

首批接入：

- 通用 Linux Process Adapter。
- Go 或 C++ Language Adapter。
- StarRocks Adapter。

验收标准：

能够从项目接入开始，自动完成基线采集、参数候选生成、实验执行、结果评价和结果复现。

## Phase 2：AI 源码自动优化

目标：实现从参数调优到源码级优化。

建设内容：

- 多语言源码解析。
- CPU/Heap Profile 分析。
- 调用链分析。
- 热点函数识别。
- 优化假设生成。
- Patch 自动生成。
- 自动编译。
- 自动测试。
- 源码 Benchmark。
- 参数和源码联合优化。

首批重点：

StarRocks BE C++ 和通用 Go/Java 程序。

验收标准：

能够根据实际 Profile 证据生成源码 Patch，自动编译和测试，并通过独立 Benchmark 证明或否定优化假设。

## Phase 3：通用化与多组件扩展

目标：验证平台的跨语言、跨运行时和跨系统能力。

建设内容：

- Pulsar Adapter。
- Java Adapter。
- Rust Adapter。
- Python Adapter。
- 更多 Benchmark Adapter。
- 统一程序语义模型。
- 优化知识迁移。
- 多项目实验管理。

验收标准：

不同程序无需修改 RSI Core，只通过 Adapter 即可接入基本的性能分析和自动调优流程。

## Phase 4：Meta-Optimizer

目标：实现 RSI 自我改进。

建设内容：

- Agent 策略版本化。
- 优化策略评估。
- 历史实验学习。
- 自动搜索策略改进。
- Prompt 和工具调用优化。
- 跨项目知识迁移。
- 独立验证任务集。
- 新策略审批和发布。

验收标准：

新策略在独立任务集上能够稳定改善优化成功率、实验效率或最终性能收益，而不是只在历史训练任务上表现更好。

---

# 17. 平台最终能力边界

需要明确，通用平台并不意味着可以在完全没有输入信息的情况下优化任意程序。

平台可以自动发现和分析很多信息，但可靠的性能优化仍需要满足一定前提。

| 接入条件 | 能力 |
|---|---|
| 只有二进制，无运行指标 | 基础运行观测 |
| 二进制 + 可控负载 | 运行时分析和有限参数优化 |
| 二进制 + 配置入口 + Benchmark | 自动参数调优 |
| 源码 + 构建方式 + 测试 | 源码分析和源码优化 |
| 源码 + Benchmark + 正确性契约 | 完整自动优化闭环 |
| 分布式系统 + 领域 Adapter | 跨组件联合优化 |

对于缺少正确性测试或业务约束的程序，平台应先提示用户补充验证条件，而不能直接将性能指标改善认定为成功。

---

# 18. 总结与最终设计结论

本项目建设的核心不是针对某个具体软件产品做性能优化，而是构建一套具备通用程序理解、性能分析、自动实验和递归自我改进能力的基础平台。

平台采用：

**通用 RSI Core + 多语言 Language Adapter + Runtime Adapter + 可选 Component Adapter + 独立 Experiment Plane + Evolution & Knowledge。**

其中：

- RSI Core 保证优化流程通用。
- Language Adapter 保证源码和语言通用。
- Runtime Adapter 保证运行时观测通用。
- Component Adapter 补充具体系统的领域语义。
- Experiment Plane 保证优化结果真实可靠。
- Evolution & Knowledge 保证优化经验能够持续积累。
- Meta-Optimizer 负责逐步提升平台自身的优化能力。

StarRocks 和 Pulsar 是首批验证对象，分别用于验证数据库存储引擎、Compaction、C++ 源码优化，以及 Java 消息中间件、Broker 和分布式系统优化能力。

它们不应成为平台架构的边界。

最终平台应该能够接入任何具备可执行、可观测、可测试条件的程序，并根据程序类型自动选择适合的分析工具、优化策略和实验方法。

**最终愿景：让 AI 不只是帮助工程师写程序，而是让 AI 能够持续理解、验证和改进程序，使软件在其生命周期内不断获得更好的性能和资源效率。**
