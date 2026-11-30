# RSI 通用程序自动调优平台 V1.5
## Control Plane：控制平面与产品化交互体系详细设计

**文档定位：** RSI 自动调优平台产品架构、用户旅程、项目管理、任务管理、权限治理、审批流程及可视化体系设计。

---

# 1. Control Plane 的定位

## 1.1 核心职责

Control Plane 是 RSI 平台面向用户的统一入口，也是整个平台的管理和协调中心。

它不直接承担源码分析、AI 推理和 Benchmark 执行，而是负责：

1. 用户和组织管理。
2. 项目创建和目标程序接入。
3. 优化目标定义。
4. 优化任务创建和管理。
5. 优化过程可视化。
6. 候选方案比较。
7. 风险控制和审批。
8. 优化结果交付。
9. 资源和成本管理。
10. 全过程审计。

整体关系：

```text
                    User
                     |
                     v
               Control Plane
                     |
       +-------------+-------------+
       |             |             |
   Project       Optimization    Governance
   Management      Task          & Approval
       |             |             |
       +-------------+-------------+
                     |
                RSI Core
                     |
       +-------------+-------------+
       |             |             |
    Adapter      Experiment     Knowledge
    Platform       Plane         Plane
       |             |             |
       +-------------+-------------+
                     |
              Optimization Result
                     |
                     v
              Control Plane
                     |
                     v
                    User
```

Control Plane 应当成为所有用户操作的统一入口，但不能绕过 RSI Core、Experiment Manager 和 Evaluator 的职责边界。

## 1.2 与其他平面的职责边界

| 平面 | 核心职责 | 用户是否直接操作 |
|---|---|---|
| Control Plane | 项目、任务、权限、审批、展示 | 主要入口 |
| RSI Core | 分析、规划、候选生成、决策 | 间接操作 |
| Adapter Plane | 程序接入、能力发现、工具适配 | 接入时操作 |
| Experiment Plane | 构建、测试、Benchmark、隔离执行 | 查看结果 |
| Knowledge Plane | 经验沉淀、检索和学习 | 查看知识和证据 |

一个重要原则：

Control Plane 不能直接调用模型生成 Patch 后就将代码交付给用户。

正确流程应该是：

```text
User Request
    |
Control Plane
    |
RSI Core
    |
Candidate Generation
    |
Experiment Plane
    |
Evaluator
    |
Approval
    |
Delivery
```

所有优化候选必须经过独立评价。

---

# 2. 产品设计原则

## 2.1 以优化目标为中心，而不是以 Agent 为中心

用户不应该需要理解：

- Planner Agent 是什么。
- Hypothesis Agent 如何工作。
- Optimizer Agent 如何生成 Patch。
- Experiment Agent 如何执行 Benchmark。
- Meta-Optimizer 如何调整搜索策略。

这些属于平台内部实现。

用户只需要完成：

1. 选择目标程序。
2. 定义优化目标。
3. 定义正确性约束。
4. 定义允许修改范围。
5. 启动优化任务。
6. 查看优化进度。
7. 比较优化结果。
8. 审批和交付。

## 2.2 自动化程度分级

建议提供四种运行模式。

| 模式 | 平台行为 | 适用场景 |
|---|---|---|
| Observe | 只分析，不修改 | 初次接入、生产环境观察 |
| Recommend | 自动分析并生成建议，不自动执行高风险修改 | 初期使用 |
| Experiment | 自动生成候选、构建、测试和 Benchmark | 隔离实验环境 |
| Autonomous | 在授权边界内持续搜索、评价和迭代 | 成熟项目 |

其中 Autonomous 也不能绕过硬约束、权限和生产审批。

自动化程度与执行环境是两个不同维度。例如，用户可以允许 RSI 在生产环境采集指标，但只允许在隔离环境进行源码修改和实验。

## 2.3 用户体验目标

平台应当让用户能够回答六个问题：

1. RSI 当前正在优化什么？
2. 为什么选择这个优化方向？
3. 当前优化到了什么阶段？
4. 已经尝试过哪些方案？
5. 哪个方案真正有效，证据是什么？
6. 最终交付的内容是什么，如何回滚？

如果用户无法回答这些问题，即使后台 Agent 工作正常，产品也不算完整。

---

# 3. 产品整体信息架构

建议采用左侧导航栏 + 工作区的企业级控制台结构。

## 3.1 一级导航

```text
RSI Platform
|
+-- Overview
|
+-- Projects
|    |
|    +-- Program
|    +-- Versions
|    +-- Components
|    +-- Adapters
|
+-- Optimization
|    |
|    +-- Tasks
|    +-- Candidates
|    +-- Experiments
|    +-- Results
|
+-- Knowledge
|    |
|    +-- Optimization Patterns
|    +-- Performance Issues
|    +-- Experiment History
|    +-- Strategy Library
|
+-- Resource Center
|    |
|    +-- Worker Pools
|    +-- Compute Quotas
|    +-- Artifact Storage
|
+-- Governance
|    |
|    +-- Approvals
|    +-- Policies
|    +-- Audit Logs
|
+-- Administration
     |
     +-- Organizations
     +-- Users
     +-- Roles
     +-- Integrations
     +-- Platform Settings
```

## 3.2 页面层级

推荐采用以下层级：

```text
Organization
    |
    +-- Project
          |
          +-- Program
                |
                +-- Program Version
                      |
                      +-- Optimization Task
                            |
                            +-- Candidate
                            |     |
                            |     +-- Experiment
                            |     +-- Evaluation
                            |
                            +-- Final Result
```

需要特别区分：

- Project：业务或研发项目。
- Program：被优化的软件系统。
- Program Version：某个具体版本或代码提交。
- Optimization Task：一次有明确目标和约束的优化任务。
- Candidate：一次候选修改。
- Experiment：对候选执行的一次具体实验。

这几个对象不能合并。

例如，同一个 StarRocks 项目可以包含多个 Program Version，每个版本可以创建多个优化任务，每个任务可以生成多个 Candidate，每个 Candidate 可以执行多轮实验。

---

# 4. 用户完整旅程

这是 Control Plane 最重要的设计部分。

## 4.1 用户旅程总览

```text
Create Organization
        |
        v
Create Project
        |
        v
Add Program
        |
        v
Connect Source / Runtime
        |
        v
Automatic Discovery
        |
        v
Adapter Capability Assessment
        |
        v
Define Workload
        |
        v
Define Correctness Contract
        |
        v
Baseline Profiling
        |
        v
Define Optimization Goal
        |
        v
Create Optimization Task
        |
        v
AI Analysis
        |
        v
Candidate Generation
        |
        v
Build / Test / Benchmark
        |
        v
Candidate Evaluation
        |
        v
Compare Results
        |
        v
Approve
        |
        v
Export / Deploy
        |
        v
Production Observation
```

## 4.2 第一步：创建项目

用户进入 Projects，点击 Create Project。

填写：

- Project Name。
- Description。
- Organization。
- Owner。
- Visibility。
- Resource Quota。

一个 Project 可以包含多个目标程序。

例如：

```text
Project: Data Infrastructure Optimization

    +-- StarRocks
    |     +-- FE
    |     +-- BE
    |
    +-- Pulsar
    |     +-- Broker
    |     +-- BookKeeper
    |
    +-- Data Gateway
          +-- Go Service
```

建议支持项目模板，但不能把模板和程序类型绑定得过于死板。

## 4.3 第二步：添加目标程序

支持以下接入方式：

| 接入方式 | 典型输入 |
|---|---|
| Git Repository | Git URL、Branch、Commit |
| Docker Image | Image、Tag、Digest |
| Kubernetes | Namespace、Deployment、StatefulSet |
| Helm | Chart、Values |
| Binary | 二进制文件和启动参数 |
| Source Archive | 源码压缩包 |
| Running Service | 服务地址和监控数据源 |

用户选择接入方式后，平台创建 Program，并进入 Discovery 阶段。

对于生产服务，默认只进行只读发现，不应因为添加 Program 就自动重启、修改配置或部署新版本。

## 4.4 第三步：自动发现

平台自动识别：

- 编程语言。
- 构建系统。
- 依赖。
- 启动入口。
- 配置文件。
- 可调参数。
- 运行组件。
- 运行环境。
- 可用 Profiler。
- 可执行测试。

发现结束后展示 Discovery Report。

例如：

```text
Program Discovery Report

Program: data-gateway

Language:
  Go

Build:
  Go Modules

Runtime:
  Linux / amd64

Detected Components:
  HTTP Server
  Kafka Client
  ClickHouse Client

Detected Capabilities:
  [x] Build
  [x] Unit Test
  [x] CPU Profiling
  [x] Memory Profiling
  [x] Parameter Tuning
  [x] Source Optimization

Limitations:
  [ ] Distributed Benchmark
  [ ] Production Deployment
```

需要明确区分自动发现、用户确认和实际验证的能力。

例如，扫描到一个测试命令不代表这个命令一定能验证业务正确性。

## 4.5 第四步：配置 Workload

RSI 不应该在没有真实工作负载的情况下盲目调优。

Workload 是优化任务的重要输入。

建议支持：

- 用户上传 Benchmark。
- 使用已有测试集。
- 从生产流量提取脱敏样本。
- 使用录制的请求回放。
- 使用领域 Adapter 生成测试负载。
- 使用合成负载。

Workload 元数据至少包含：

```json
{
  "workload_id": "workload-001",
  "name": "mixed-workload",

  "dataset": {
    "dataset_id": "dataset-001",
    "version": "v1",
    "hash": "sha256:..."
  },

  "profile": {
    "request_rate": 10000,
    "concurrency": 100,
    "duration_seconds": 600
  },

  "distribution": {
    "read_ratio": 0.8,
    "write_ratio": 0.2
  },

  "reproducible": true
}
```

以上只是通用示例。实际字段由程序类型和 Adapter 决定。

对于 Pulsar，需要表达消息大小、生产者数量、消费者数量、Topic/Partition、订阅模式等。

对于 StarRocks，需要表达 SQL 集合、数据规模、并发、导入负载、查询类型和数据分布。

## 4.6 第五步：定义 Correctness Contract

正确性约束是整个自动优化平台的核心门禁。

用户可以选择已有验证方式，也可以上传自定义验证程序。

支持：

- Unit Test。
- Integration Test。
- Regression Test。
- Data Consistency Check。
- Protocol Compatibility Check。
- Custom Validator。

平台应该展示每项检查的：

- 检查内容。
- 执行命令或 Adapter。
- 成功条件。
- 失败处理方式。
- 是否为强制门禁。

例如：

```text
Correctness Contract

[x] Unit Tests
[x] Integration Tests
[x] Regression Tests
[x] Data Consistency
[x] Protocol Compatibility

Failure Policy:
Reject candidate if any mandatory check fails.
```

对于无法完整自动验证正确性的程序，必须降低自动化权限等级。

---

# 5. Optimization Goal Builder

## 5.1 目标定义方式

建议同时支持两种入口：

1. 自然语言描述。
2. 结构化目标配置。

自然语言负责表达用户意图，结构化配置负责形成最终执行契约。

例如，用户输入：

“降低 StarRocks BE Compaction 的 CPU 消耗，优先降低 CPU 峰值，不能明显影响查询延迟和吞吐量。”

平台将其转换为：

```json
{
  "objective": {
    "type": "multi_objective",
    "minimize": [
      "cpu_peak",
      "cpu_seconds_per_gb"
    ]
  },

  "constraints": {
    "query_p99_regression_max": 0.05,
    "throughput_regression_max": 0.03,
    "correctness": "REQUIRED"
  },

  "scope": {
    "components": ["BE"],
    "optimization_modes": [
      "PARAMETER",
      "SOURCE"
    ]
  }
}
```

这里的 5% 和 3% 只是示例，必须由用户确认，不能由模型擅自确定为正式约束。

## 5.2 优化目标类型

建议提供：

| 目标类型 | 说明 |
|---|---|
| CPU Optimization | 降低 CPU 使用 |
| Memory Optimization | 降低内存占用 |
| Latency Optimization | 降低响应延迟 |
| Throughput Optimization | 提升吞吐 |
| Cost Optimization | 降低单位工作量成本 |
| Multi-objective | 多目标 Pareto 优化 |

虽然平台首期重点关注 CPU 和 Memory，但不能把其他指标全部当作非关键指标。

例如，降低 CPU 的同时 P99 延迟增加 50%，这通常不是可接受的优化。

## 5.3 优化范围

用户可以选择：

- Parameter Only。
- Runtime Configuration。
- Build Configuration。
- Source Code。
- Dependency。
- Combined Optimization。

建议默认采用渐进策略：

```text
Level 1: Parameter Optimization
             |
             v
Level 2: Runtime Optimization
             |
             v
Level 3: Build Optimization
             |
             v
Level 4: Source Optimization
             |
             v
Level 5: Dependency / Structural Optimization
```

每一层都应该根据预期收益、风险、成本决定是否进入下一层。

不要求所有任务都走完所有层级。

## 5.4 优化权限边界

用户需要明确授权：

| 操作 | 默认权限 |
|---|---|
| 查看源码 | 按项目授权 |
| 采集 Profile | 允许 |
| 修改参数候选 | 允许在实验环境 |
| 修改源码候选 | 允许在实验分支 |
| 修改依赖 | 需要单独授权 |
| 修改构建工具链 | 需要单独授权 |
| 修改生产配置 | 需要审批 |
| 生产部署 | 需要审批 |
| 生产回滚 | 按预授权策略执行 |

---

# 6. Optimization Task 工作台

## 6.1 页面定位

Task Workspace 是整个产品最核心的页面。

用户启动优化任务后，所有过程都围绕这个工作台展开。

建议布局：

```text
+------------------------------------------------------+
| Task: StarRocks BE Compaction CPU Optimization       |
| Status: RUNNING        Mode: EXPERIMENT               |
+------------------------------------------------------+
| Goal                 | Constraints                   |
| Reduce CPU           | P99 / Throughput / Correctness |
+------------------------------------------------------+
|                                                      |
|                  Optimization Progress               |
|                                                      |
+---------------------------+--------------------------+
| AI Analysis               | Current Hypothesis       |
| CPU hotspot analysis      | Reduce allocation cost   |
+---------------------------+--------------------------+
| Candidates                | Experiments              |
| Candidate A               | Experiment 001           |
| Candidate B               | Experiment 002           |
+---------------------------+--------------------------+
| Performance Trend                                    |
+------------------------------------------------------+
| Activity / Audit / Agent Events                      |
+------------------------------------------------------+
```

## 6.2 任务状态

任务状态来自 RSI Core，不由前端自行推断。

```text
CREATED
   |
DISCOVERING
   |
BASELINING
   |
ANALYZING
   |
PLANNING
   |
OPTIMIZING
   |
EXPERIMENTING
   |
EVALUATING
   |
ITERATING
   |
COMPLETED
```

异常状态：

- FAILED。
- CANCELLED。
- PAUSED。
- WAITING_APPROVAL。
- BUDGET_EXCEEDED。
- ENVIRONMENT_UNSTABLE。

界面应展示当前状态、进入时间、耗时、最近活动和下一步预期操作。

## 6.3 AI Analysis 区域

用户需要看到 AI 为什么选择某个方向。

建议每条分析结论包含：

- 观察事实。
- 证据来源。
- 根因假设。
- 影响范围。
- 预期收益。
- 风险。
- 验证计划。

示例：

```text
Finding #001

Observation:
Compaction worker CPU usage is high.

Evidence:
CPU Profile shows a large share of samples in
segment processing and memory allocation paths.

Hypothesis:
Temporary object allocation may contribute
to CPU overhead.

Confidence:
Medium

Next Action:
Collect allocation profile and inspect
the relevant source paths.
```

这里的结论必须能够点击查看 Profile、日志或源代码位置。

## 6.4 Candidate 区域

每个候选展示：

- Candidate ID。
- Parent Candidate。
- 修改类型。
- 修改文件或参数。
- 生成原因。
- 当前状态。
- 实验次数。
- 正确性结果。
- 性能结果。

候选状态：

```text
GENERATED
    |
BUILDING
    |
TESTING
    |
BENCHMARKING
    |
EVALUATED
    |
APPROVED / REJECTED
```

不能把 AI 生成候选直接展示成已优化成功。

## 6.5 Experiment 区域

显示：

- 实验 ID。
- Worker。
- 环境。
- 开始时间。
- 结束时间。
- 执行阶段。
- CPU / Memory。
- Benchmark 进度。
- 日志。
- Artifact。

用户可以查看某次实验的完整执行记录。

---

# 7. Candidate 比较与优化结果

## 7.1 多目标比较

RSI 以 CPU 和 Memory 为主要优化目标，不能简单地把两者压成一个固定权重分数。

建议使用 Pareto Frontier 展示。

示例：

| Candidate | CPU | Memory | P99 | Correctness |
|---|---:|---:|---:|---|
| Baseline | 100 | 100 | 100 | Pass |
| A | 85 | 95 | 98 | Pass |
| B | 80 | 120 | 102 | Pass |
| C | 92 | 85 | 97 | Pass |

这里的指标以 Baseline=100 归一化。

A、B、C 分别代表不同的资源权衡。

如果 B 降低 CPU 但显著增加内存，用户可以根据部署资源约束决定是否接受。

最终保留一组 Pareto Optimal 候选，而不是只留下一个“最佳”候选。

## 7.2 可视化

建议至少提供：

1. CPU vs Memory 散点图。
2. CPU 随时间变化曲线。
3. Memory 随时间变化曲线。
4. Throughput 对比。
5. P50/P95/P99 延迟对比。
6. 资源消耗与工作量关系。
7. Pareto Frontier。

每个候选都应能查看原始实验数据和统计区间。

## 7.3 优化报告

任务结束后自动生成 Optimization Report。

建议结构：

```text
1. Executive Summary

2. Optimization Goal

3. Original Program Information

4. Baseline Environment

5. Performance Findings

6. Optimization Hypotheses

7. Candidate History

8. Experiment Results

9. Pareto Analysis

10. Correctness Validation

11. Selected Candidate

12. Expected Performance Impact

13. Risk Assessment

14. Source / Configuration Changes

15. Deployment Recommendation

16. Rollback Plan

17. Reproducibility Information
```

报告必须区分：

- 实验环境中的已测收益。
- 对生产环境的收益预测。
- 已经在生产环境验证的收益。

不能把实验室 Benchmark 的结果表述为生产环境已经获得的收益。

---

# 8. 审批与治理体系

## 8.1 为什么需要审批

RSI 会自动生成代码、修改配置、执行构建和部署。

这意味着它不仅是一个分析系统，也是一个具有软件变更能力的自动化系统。

必须建立明确的审批边界。

## 8.2 审批对象

建议对以下操作实施审批：

- 源码 Patch。
- 依赖升级。
- 构建工具链变化。
- 参数变更。
- 生产配置变更。
- 生产部署。
- 跨项目知识共享。
- RSI 策略升级。

不同组织可以根据风险策略配置。

## 8.3 审批流程

```text
Candidate Ready
      |
      v
Risk Assessment
      |
      v
Approval Required?
      |
   +--+--+
   |     |
  No    Yes
   |     |
   |   Create Approval
   |     |
   |   Reviewer
   |     |
   |   Approve / Reject
   |     |
   +-----+
      |
      v
Delivery Pipeline
```

审批必须绑定具体的 Candidate ID、源码 Commit、Patch Hash 和配置版本。

不能审批一个模糊的“优化方案”，然后允许后续 Agent 随意修改内容。

## 8.4 风险分级

| 等级 | 操作 | 建议控制 |
|---|---|---|
| R0 | 只读分析 | 自动 |
| R1 | 实验参数修改 | 自动 |
| R2 | 实验源码 Patch | 自动执行，结果审查 |
| R3 | 依赖或构建系统修改 | 审批 |
| R4 | 生产配置变更 | 审批与灰度 |
| R5 | 生产源码部署或架构变化 | 严格审批和回滚准备 |

审批级别还应考虑变更影响范围、可回滚性和业务关键程度。

## 8.5 RBAC 权限模型

建议角色：

| 角色 | 权限 |
|---|---|
| Organization Admin | 组织和全局管理 |
| Project Owner | 项目管理 |
| Developer | 接入程序、查看源码候选 |
| Performance Engineer | 创建优化任务、查看实验 |
| Approver | 审批变更 |
| Auditor | 查看审计记录 |
| Viewer | 只读 |

权限检查不能只在前端完成，必须在 API 和执行服务层强制实施。

---

# 9. 结果交付体系

## 9.1 不要让 RSI 直接把优化结果部署到生产

第一阶段建议采用：

```text
Optimization Completed
       |
       v
Candidate Selected
       |
       v
Create Delivery Package
       |
       v
Approval
       |
       v
Export
       |
       +-- Git Patch
       +-- Git Branch / PR
       +-- Config Bundle
       +-- Docker Image
       +-- Helm Values
       |
       v
External CI/CD
       |
       v
Production Deployment
       |
       v
Production Observation
```

平台负责形成经过验证的交付物，生产部署通过已有 CI/CD 系统完成。

这样能够避免 RSI 与用户现有发布流程形成强耦合。

## 9.2 交付物类型

| 类型 | 输出内容 |
|---|---|
| Parameter Optimization | 配置文件、参数差异 |
| Source Optimization | Git Patch、Commit、PR |
| Build Optimization | 构建配置、二进制、镜像 |
| Dependency Optimization | 依赖版本变更清单 |
| Combined Optimization | 完整变更包 |

## 9.3 Delivery Manifest

每个交付包需要包含：

```json
{
  "delivery_id": "delivery-001",
  "task_id": "task-001",
  "candidate_id": "candidate-001",

  "source": {
    "base_commit": "abc123",
    "optimized_commit": "def456",
    "patch_hash": "sha256:..."
  },

  "build": {
    "artifact_digest": "sha256:..."
  },

  "validation": {
    "correctness": "PASS",
    "benchmark": "PASS",
    "constraints": "PASS"
  },

  "evidence": {
    "experiment_ids": [
      "experiment-001"
    ]
  },

  "rollback": {
    "base_commit": "abc123"
  }
}
```

交付物必须能够追溯到对应实验和评价结果。

---

# 10. 生产观察与反馈闭环

优化平台不能只关注实验环境。

实验环境得到的收益，需要在生产环境进行观察验证。

## 10.1 生产观察流程

```text
Experiment Result
       |
       v
Approved Delivery
       |
       v
Production Deployment
       |
       v
Observe Production Metrics
       |
       v
Compare with Expected Results
       |
       +-- Improvement
       |       |
       |       v
       |   Update Knowledge
       |
       +-- Regression
               |
               v
           Rollback
```

## 10.2 实验环境与生产环境指标对齐

需要保存：

- 实验环境硬件。
- 生产环境硬件。
- CPU 型号。
- NUMA 信息。
- 内存。
- 磁盘。
- 网络。
- 操作系统。
- Kernel。
- 运行时版本。
- 负载特征。

生产环境和实验环境存在差异时，必须明确标记。

例如，实验环境 CPU 下降 15%，但生产环境下降 5%，这不一定说明实验结果错误，也可能是工作负载和硬件不同。

## 10.3 生产反馈数据

生产数据可以进入 Knowledge Plane，但应区分：

- Lab Validated。
- Staging Validated。
- Production Observed。
- Production Validated。

生产观察不等于严格的因果验证。

如果没有控制其他变量，不能简单把生产指标变化全部归因于本次优化。

---

# 11. Overview 总览页面

首页应该帮助管理者和工程师快速了解平台运行情况。

建议包含：

### 平台运行指标

- 当前运行任务数。
- 完成任务数。
- 成功优化任务数。
- 优化成功率。
- 累计 CPU 节省量。
- 累计 Memory 节省量。
- Worker 利用率。
- 实验资源消耗。

### 项目状态

- 项目数量。
- 已接入程序数量。
- Adapter 能力分布。
- 当前异常程序。
- 待审批变更。

### 优化效果

- CPU 改善趋势。
- Memory 改善趋势。
- 优化成功率趋势。
- 平均实验次数。
- 单位优化收益成本。

注意：累计节省量需要基于可比工作负载和明确的基线计算。不能简单将不同实验环境的 CPU 百分比直接相加。

---

# 12. 多租户与组织管理

## 12.1 多租户模型

建议：

```text
Platform
   |
   +-- Organization A
   |       |
   |       +-- Project A1
   |       +-- Project A2
   |
   +-- Organization B
           |
           +-- Project B1
           +-- Project B2
```

数据隔离至少覆盖：

- Program。
- Source Code。
- Candidate。
- Experiment。
- Artifact。
- Knowledge。
- Resource Quota。
- Audit Log。

## 12.2 资源配额

组织级资源配额：

- 最大并发任务数。
- 最大并发实验数。
- CPU 资源。
- Memory 资源。
- Worker 数量。
- Artifact 存储空间。
- 模型调用预算。
- 每日实验预算。

项目级配额可以进一步细化。

## 12.3 企业私有部署

RSI 可能需要部署在企业内网或私有云。

因此 Control Plane 应支持：

- 私有化部署。
- 外部模型 API。
- 本地模型。
- 企业 SSO。
- LDAP / OIDC。
- 内部 Git。
- 内部镜像仓库。
- 内部对象存储。
- 内部 Kubernetes。
- 企业审计平台。

模型调用、源码访问和实验执行应支持网络边界隔离。

---

# 13. Control Plane API

建议 Control Plane 提供统一 REST API，内部服务之间可以使用 gRPC。

## 13.1 Organization API

```http
POST /api/v1/organizations
GET  /api/v1/organizations/{id}
GET  /api/v1/organizations/{id}/members
```

## 13.2 Project API

```http
POST   /api/v1/projects
GET    /api/v1/projects
GET    /api/v1/projects/{id}
PATCH  /api/v1/projects/{id}
DELETE /api/v1/projects/{id}
```

删除项目需要检查任务、实验和交付物的保留策略，不能直接物理删除全部数据。

## 13.3 Program API

```http
POST /api/v1/projects/{project_id}/programs
GET  /api/v1/programs/{program_id}
POST /api/v1/programs/{program_id}/discovery
GET  /api/v1/programs/{program_id}/discovery-report
GET  /api/v1/programs/{program_id}/capabilities
```

## 13.4 Workload API

```http
POST /api/v1/programs/{program_id}/workloads
GET  /api/v1/workloads/{workload_id}
POST /api/v1/workloads/{workload_id}/validate
```

## 13.5 Optimization Task API

```http
POST /api/v1/optimization/tasks
GET  /api/v1/optimization/tasks
GET  /api/v1/optimization/tasks/{task_id}
POST /api/v1/optimization/tasks/{task_id}/pause
POST /api/v1/optimization/tasks/{task_id}/resume
POST /api/v1/optimization/tasks/{task_id}/cancel
```

## 13.6 Candidate API

```http
GET  /api/v1/optimization/tasks/{task_id}/candidates
GET  /api/v1/candidates/{candidate_id}
GET  /api/v1/candidates/{candidate_id}/diff
POST /api/v1/candidates/{candidate_id}/approve
POST /api/v1/candidates/{candidate_id}/reject
```

## 13.7 Delivery API

```http
POST /api/v1/deliveries
GET  /api/v1/deliveries/{delivery_id}
POST /api/v1/deliveries/{delivery_id}/export
POST /api/v1/deliveries/{delivery_id}/approve
```

所有变更操作需要支持幂等键、权限检查和审计记录。

---

# 14. 前端技术架构

## 14.1 推荐技术栈

| 模块 | 技术 |
|---|---|
| Web UI | React |
| TypeScript | TypeScript |
| Component Library | Ant Design |
| Chart | ECharts |
| Graph Visualization | Cytoscape.js |
| State Management | Zustand |
| Server State | TanStack Query |
| API | REST / WebSocket |
| Authentication | OIDC / OAuth2 |
| Code Diff | Monaco Editor |
| Workflow Visualization | React Flow |

## 14.2 前端模块

```text
src/
  modules/
    overview/
    organizations/
    projects/
    programs/
    discovery/
    workloads/
    optimization/
    candidates/
    experiments/
    knowledge/
    governance/
    delivery/
    administration/

  components/
    charts/
    tables/
    code-diff/
    workflow/
    metrics/
    status/

  services/
    api/
    websocket/
    auth/

  stores/
  hooks/
  types/
```

## 14.3 实时更新

任务执行过程需要实时反馈。

建议采用：

- REST：创建、查询和修改资源。
- WebSocket 或 SSE：任务状态和实验事件推送。
- NATS JetStream：内部事件通信。

前端不直接订阅内部 NATS。

推荐：

```text
NATS JetStream
       |
       v
Event Gateway
       |
       v
WebSocket / SSE
       |
       v
React UI
```

这样可以隔离内部事件结构，避免前端与后台消息系统耦合。

---

# 15. 核心数据库模型

Control Plane 需要以下主要实体。

| 实体 | 说明 |
|---|---|
| Organization | 组织 |
| User | 用户 |
| Membership | 用户与组织关系 |
| Role | 角色 |
| Project | 项目 |
| Program | 目标程序 |
| ProgramVersion | 程序版本 |
| Workload | 工作负载 |
| CorrectnessContract | 正确性约束 |
| OptimizationGoal | 优化目标 |
| OptimizationTask | 优化任务 |
| Approval | 审批记录 |
| Delivery | 交付物 |
| AuditLog | 审计日志 |

关键关系：

```text
Organization 1:N Project

Project 1:N Program

Program 1:N ProgramVersion

Program 1:N Workload

Program 1:N OptimizationTask

OptimizationTask 1:N Candidate

Candidate 1:N Experiment

OptimizationTask 1:N Approval

Candidate 1:N Delivery
```

其中 Candidate、Experiment 等实体由 RSI Core 和 Experiment Plane 共同维护，Control Plane 通过服务接口访问，不应重复维护两份独立事实数据。

---

# 16. 安全与审计

## 16.1 安全边界

Control Plane 必须建立以下安全控制：

1. 用户身份认证。
2. 组织和项目级授权。
3. 源码访问权限。
4. 模型调用权限。
5. Worker 执行权限。
6. Artifact 访问权限。
7. 审批权限。
8. 生产变更权限。

## 16.2 审计事件

所有重要操作都应记录：

- 操作人。
- 操作时间。
- 操作对象。
- 操作类型。
- 原始值。
- 修改后值。
- 审批人。
- 关联 Task ID。
- 关联 Candidate ID。
- 请求来源。
- 操作结果。

例如：

```json
{
  "event_type": "CANDIDATE_APPROVED",
  "actor": "user-001",
  "resource_id": "candidate-001",
  "task_id": "task-001",
  "timestamp": "2026-11-26T10:00:00Z",
  "result": "SUCCESS"
}
```

审计日志应具备防篡改能力，并按照企业数据保留策略管理。

---

# 17. 端到端产品案例：StarRocks Compaction 优化

以 StarRocks 4.0.11、存算一体 BE、Duplicate Key 表为例。

## 17.1 用户操作

用户创建：

```text
Project:
  Data Platform Optimization

Program:
  StarRocks

Version:
  4.0.11

Component:
  BE

Goal:
  Reduce Compaction CPU
```

## 17.2 自动发现

RSI 获取：

- FE / BE 拓扑。
- BE 版本。
- BE 配置。
- Compaction 相关指标。
- CPU / Memory 指标。
- 表和分区信息。
- 测试数据。
- 查询工作负载。

## 17.3 Baseline

平台执行：

- 固定数据集。
- 固定 Compaction 压力。
- 固定查询负载。
- 采集 CPU Profile。
- 采集 Memory Profile。
- 采集 Query Profile。
- 记录 Compaction backlog。
- 记录查询 P99 和吞吐量。

## 17.4 AI 分析

AI 发现：

```text
Finding 1:
Compaction worker CPU is high.

Finding 2:
Certain segment processing paths consume
a significant portion of CPU.

Finding 3:
Allocation and memory-copy overhead
may contribute to CPU cost.
```

这些只是示例结论，真实分析必须由 Profile 和源码证据支持。

## 17.5 Candidate 生成

```text
Candidate A:
Adjust Compaction Concurrency

Candidate B:
Optimize Temporary Object Allocation

Candidate C:
Reduce Unnecessary Memory Copy
```

先执行参数候选，再根据实验结果决定是否进入源码优化。

## 17.6 实验和评价

所有候选使用相同的数据集、负载和环境。

评价指标：

- CPU-seconds / GB。
- CPU Peak。
- Peak RSS。
- Compaction Throughput。
- Compaction Backlog。
- Query P99。
- Query Throughput。
- Correctness。

## 17.7 结果交付

用户在工作台比较 Pareto 候选，选择符合资源约束的方案。

平台生成：

- 参数差异。
- Git Patch。
- Benchmark 报告。
- 正确性报告。
- 回滚方案。
- 交付 Manifest。

审批后交给现有 CI/CD 系统。

---

# 18. 端到端产品案例：Pulsar 优化

以 Pulsar 集群为例。

## 18.1 用户定义

```text
Project:
  Messaging Optimization

Program:
  Apache Pulsar

Scope:
  Broker

Goal:
  Reduce CPU and Memory

Constraints:
  Preserve Message Durability
  Preserve ACK Semantics
  Preserve Ordering Requirements
  Preserve Consumer Correctness
```

## 18.2 自动发现

平台识别：

- Broker。
- BookKeeper。
- ZooKeeper。
- Producer。
- Consumer。
- Topic。
- Partition。
- Subscription。
- Replication。
- Message Storage。

## 18.3 Baseline

使用固定消息大小、消息速率、Topic 数量、Partition 数量和消费者配置。

采集：

- Publish Throughput。
- Consume Throughput。
- End-to-end Latency。
- Broker CPU。
- Broker Memory。
- Backlog。
- Storage IO。
- Network Traffic。

## 18.4 优化与评价

RSI 先从 Broker 参数和运行时配置开始，再逐步探索源码级优化。

所有候选都必须验证：

- 消息不丢失。
- ACK 语义不变。
- 持久化要求不变。
- 顺序要求不变。
- 消费正确性不变。
- 故障恢复能力满足要求。

## 18.5 交付

平台输出 Broker 配置差异、源码 Patch、实验报告及部署建议。

第一阶段不应让 RSI 同时自动修改 Broker、BookKeeper 和 ZooKeeper 并直接部署整个集群。

---

# 19. MVP 产品范围

Control Plane 第一阶段不需要一次性实现所有企业功能。

建议分三期。

## Phase 1：最小可用产品

目标：完整跑通一个程序从接入到交付的流程。

实现：

- 用户登录。
- 项目管理。
- Program 接入。
- Discovery Report。
- Workload 配置。
- Correctness Contract。
- Optimization Goal。
- Task Workspace。
- Candidate 列表。
- Experiment 结果。
- 基础报告。
- Git Patch 导出。

首批支持：
- Go 通用程序。
- StarRocks。
- Pulsar。

## Phase 2：企业级管理

增加：

- 组织和多租户。
- RBAC。
- 审批流程。
- 资源配额。
- 多 Worker Pool。
- 审计日志。
- 私有模型。
- 企业 Git / CI/CD 集成。
- 知识库管理。

## Phase 3：高级自动化

增加：

- 自主优化模式。
- 多目标 Pareto 工作台。
- 自动灰度建议。
- 生产反馈闭环。
- RSI 策略管理。
- Meta-Optimizer 可视化。
- 跨项目知识迁移。
- 优化效果运营分析。

---

# 20. 最终产品设计原则

Control Plane 应该做到：

1. 用户围绕程序和优化目标工作，而不是围绕 Agent 工作。
2. 用户只定义目标和边界，平台自动组织优化过程。
3. 所有 AI 结论都有证据来源。
4. 所有候选都能查看修改内容。
5. 所有实验都能复现。
6. 所有优化收益都经过独立评价。
7. 所有高风险操作都受到权限和审批约束。
8. 所有交付物都可以追溯和回滚。
9. 所有历史实验都能沉淀为知识。
10. 平台自身也可以逐步接受 RSI 优化。

最终用户体验应该是：

**用户告诉 RSI 想优化什么，RSI 自动理解程序、分析性能、提出方案、执行实验、比较结果，并将经过验证的优化结果交付给用户。**

用户不需要关心背后使用了多少 Agent、多少种搜索算法或多少个 Worker。

这才是通用 RSI 自动调优平台应该具备的产品形态。