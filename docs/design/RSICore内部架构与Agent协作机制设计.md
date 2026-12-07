# RSI 通用程序自动调优平台
# RSI Core 内部架构与 Agent 协作机制设计

> **执行入口说明（按 ADR-001 / N32 补注，2026-12-07）**
>
> 本文描述的是 RSI Core 的**逻辑编排**（Agent 角色、Goal Manager、Optimization Planner、
> Candidate Manager、Evaluator）。文中出现的「实验执行」「节点编排」指**逻辑流程**，
> 不指任何具体的执行实现。
>
> **真实执行引擎只有一个：Runner（`internal/controlplane/runner.go`）+ Worker（`cmd/rsi-worker`）。**
> 历史上的 ④ 23 节点流水线（StageHandler / Pipeline）已被判定**废弃为执行路径**，
> 执行体物理隔离；其节点词表与判定规则仍作为契约/审计规格保留
> （见 `docs/decisions/n32-dual-execution-layer-decision.md`、`docs/decisions/adr-001-④执行层以n32为准.md`）。
>
> 注：本文正文**未出现**「23 节点」「StageHandler」「Pipeline」等字样（已核实），
> 故无需改写正文，仅补此说明防止读者把「节点编排」误读为 23 节点路径。

---


**文档版本：** V1.2  
**文档类型：** 核心系统详细设计  
**设计范围：** RSI Core、Agent 编排、优化搜索、策略演进、评价体系  
**适用对象：** 任意可执行程序、多语言应用、基础设施软件和分布式系统

---

# 1. RSI Core 的定位

## 1.1 核心职责

RSI Core 是整个自动调优平台的智能决策中心。

它不直接负责程序编译、启动、Benchmark 或 Profile 采集，这些工作交给 Adapter SDK 和 Experiment Worker。

RSI Core 主要负责：

1. 理解用户的优化目标。
2. 分析目标程序的结构和性能特征。
3. 识别潜在性能瓶颈。
4. 形成优化假设。
5. 选择优化策略。
6. 生成参数或源码优化候选。
7. 决定实验优先级。
8. 分析实验结果。
9. 更新优化知识和搜索策略。
10. 持续改进自身优化能力。

可以将其理解为一个持续运行的优化决策系统。

## 1.2 与传统自动调优系统的区别

传统自动调优通常采用：

```text
定义参数空间
    |
    v
搜索参数组合
    |
    v
运行 Benchmark
    |
    v
选择最优参数
```

它的核心是参数搜索。

RSI 平台则需要同时支持：

```text
理解目标程序
    |
    v
识别性能瓶颈
    |
    v
提出优化假设
    |
    v
生成参数或源码修改
    |
    v
自动构建和验证
    |
    v
执行 Benchmark
    |
    v
分析优化结果
    |
    v
更新优化知识
    |
    v
改进下一轮优化策略
    |
    +----------> 进入下一轮
```

两者最大的区别是：

传统系统主要优化目标程序的配置；RSI 系统还能够修改目标程序源码，并持续改进自身的优化策略。

---

# 2. RSI Core 总体架构

建议将 RSI Core 拆成八个核心模块。

```text
                    RSI Core
                        |
       +----------------+----------------+
       |                |                |
       v                v                v
  Goal Manager     Program Model    Knowledge Base
       |                |                |
       +----------------+----------------+
                        |
                        v
                Optimization Planner
                        |
                        v
                Optimization Agents
                        |
       +----------------+----------------+
       |                |                |
       v                v                v
  Code Analyst     Optimizer       Strategy Agent
       |                |                |
       +----------------+----------------+
                        |
                        v
                 Candidate Manager
                        |
                        v
                 Experiment Manager
                        |
                        v
                 Experiment Worker
                        |
                        v
                  Result Evaluator
                        |
               +--------+--------+
               |                 |
               v                 v
        Optimization       Strategy Evolution
          Knowledge          Meta-Optimizer
               |                 |
               +--------+--------+
                        |
                        v
                  Next Iteration
```

## 2.1 八个核心模块

| 模块 | 核心职责 |
|---|---|
| Goal Manager | 管理优化目标和约束条件 |
| Program Model | 建立目标程序的统一模型 |
| Knowledge Base | 保存程序、优化方法和实验知识 |
| Optimization Planner | 制定优化计划 |
| Agent Runtime | 管理不同 Agent 的协作 |
| Candidate Manager | 管理候选参数和源码 Patch |
| Experiment Manager | 调度实验并管理生命周期 |
| Evaluation & Meta-Optimizer | 评价优化效果并改进搜索策略 |

其中，Agent Runtime 是智能执行层，其他模块提供结构化上下文、状态和工具能力。

---

# 3. Goal Manager：优化目标管理

## 3.1 为什么需要独立的 Goal Manager

不同用户对性能优化的要求并不相同。

例如：

场景 A：

- 降低 CPU。
- Memory 可以适当增加。
- 吞吐量不能下降。
- P99 不能恶化。

场景 B：

- 降低 Memory。
- CPU 可以适当增加。
- 不能影响吞吐量。

场景 C：

- CPU 和 Memory 同时降低。
- P99 必须保持不变。
- 不允许修改业务逻辑。

如果把这些要求简单交给 LLM 理解，容易出现优化目标不一致的问题。

因此，必须将自然语言需求转换成结构化的 Optimization Goal。

## 3.2 Optimization Goal 数据结构

```json
{
  "goal_id": "goal-001",
  "target_program": "order-service",
  "objective": {
    "type": "multi_objective",
    "minimize": [
      "cpu_seconds",
      "peak_rss_bytes"
    ]
  },
  "constraints": [
    {
      "metric": "throughput",
      "operator": ">=",
      "value": 10000
    },
    {
      "metric": "p99_latency_ms",
      "operator": "<=",
      "value": 100
    },
    {
      "metric": "error_rate",
      "operator": "<=",
      "value": 0.001
    }
  ],
  "modification_scope": {
    "runtime_config": true,
    "source_code": true,
    "dependency_version": false,
    "build_flags": true
  },
  "protection": {
    "business_semantics": "strict",
    "data_loss": false,
    "production_change": "approval_required"
  },
  "budget": {
    "max_experiments": 200,
    "max_duration_hours": 24
  }
}
```

## 3.3 优化目标采用约束多目标优化

不建议直接使用一个简单的加权评分：

```text
Score = 0.5 * CPU + 0.5 * Memory
```

因为 CPU 和 Memory 之间可能存在不可接受的交换。

例如：

| 候选 | CPU | Memory | P99 |
|---|---:|---:|---:|
| A | 100 | 10GB | 80ms |
| B | 80 | 20GB | 80ms |
| C | 60 | 30GB | 180ms |

如果目标是降低 CPU 和 Memory，且 P99 必须不超过 100ms，那么 C 必须淘汰。

A 和 B 则需要根据 Pareto 优劣关系保留，而不是强行合并成一个分数。

## 3.4 Goal Manager 输出

Goal Manager 输出三类信息：

1. Optimization Goal：优化目标。
2. Constraint Contract：必须满足的约束。
3. Search Budget：允许消耗的实验资源。

所有 Agent 和 Evaluator 都必须遵循这份契约。

---

# 4. Program Model：目标程序统一模型

## 4.1 设计目的

平台需要支持任意程序，不能让 Agent 只依赖产品名称和源码文本理解程序。

建议建立统一的 Program Model。

它是 RSI Core 理解目标程序的基础。

## 4.2 Program Model 结构

```text
Program Model
│
├── Identity
│    ├── Name
│    ├── Version
│    ├── Language
│    ├── Runtime
│    └── Architecture
│
├── Source Model
│    ├── Repository
│    ├── Modules
│    ├── Functions
│    ├── Classes
│    ├── Dependencies
│    └── Call Graph
│
├── Runtime Model
│    ├── Processes
│    ├── Threads
│    ├── Memory
│    ├── CPU
│    ├── I/O
│    └── Runtime Events
│
├── Workload Model
│    ├── Input Data
│    ├── Request Pattern
│    ├── Concurrency
│    ├── Data Distribution
│    └── Execution Duration
│
├── Parameter Model
│    ├── Parameters
│    ├── Constraints
│    ├── Dependencies
│    └── Search Space
│
└── Behavior Model
     ├── Input
     ├── Output
     ├── Invariants
     ├── Error Semantics
     └── Correctness Contract
```

## 4.3 两种模型必须分开

需要区分：

### 静态程序模型

由源码分析得到。

包括：

- 模块依赖。
- 函数调用。
- 数据结构。
- 代码复杂度。
- 内存分配位置。
- 锁和同步机制。

### 动态运行模型

由真实运行和 Profile 得到。

包括：

- CPU 热点。
- Memory 热点。
- 锁竞争。
- I/O 等待。
- 调用频率。
- 线程调度。
- GC。
- 数据访问模式。

最终将两者关联。

例如：

```text
CPU Profile
    |
    v
Hot Function
    |
    v
Source Location
    |
    v
Call Graph
    |
    v
Related Data Structure
    |
    v
Optimization Hypothesis
```

这种关联是 AI 能够提出有依据的源码优化方案的基础。

## 4.4 Program Model 的演进

Program Model 不能只在项目接入时建立一次。

每次源码修改、依赖变化或运行环境变化，都可能改变程序模型。

因此需要维护：

- Program Model Version。
- Source Hash。
- Runtime Snapshot。
- Dependency Snapshot。
- Workload Version。

每个实验必须绑定明确的模型版本。

---

# 5. Agent Runtime：Agent 协作引擎

## 5.1 Agent 设计原则

不建议设计一个包含所有能力的超级 Agent。

原因：

- 上下文过大。
- 分析、修改和评价容易混淆。
- 不同任务需要不同工具。
- 难以控制执行权限。
- 难以追溯错误来源。
- 很难独立评价 Agent 的表现。

建议采用多 Agent 分工协作。

## 5.2 Agent 角色设计

第一阶段建议实现七个 Agent。

| Agent | 主要职责 | 是否可以修改源码 |
|---|---|---|
| Planner Agent | 制定优化计划 | 否 |
| Analyst Agent | 分析程序和性能瓶颈 | 否 |
| Hypothesis Agent | 形成优化假设 | 否 |
| Optimizer Agent | 生成参数和源码候选 | 是 |
| Experiment Agent | 组织实验执行 | 否 |
| Evaluator Agent | 评价实验结果 | 否 |
| Meta-Optimizer Agent | 改进优化策略 | 只允许修改策略资产 |

### 5.2.1 Planner Agent

职责：

- 理解用户目标。
- 选择分析方法。
- 确定优化优先级。
- 规划实验阶段。
- 分配 Agent 任务。
- 控制实验预算。

输出：

```json
{
  "plan_id": "plan-001",
  "stages": [
    {
      "name": "baseline_analysis",
      "agent": "analyst",
      "priority": 1
    },
    {
      "name": "parameter_optimization",
      "agent": "optimizer",
      "priority": 2
    },
    {
      "name": "source_optimization",
      "agent": "optimizer",
      "priority": 3
    }
  ]
}
```

### 5.2.2 Analyst Agent

职责：

- 分析静态源码。
- 分析 CPU Profile。
- 分析 Memory Profile。
- 分析调用链。
- 分析运行指标。
- 定位潜在瓶颈。

输出必须包含证据。

例如：

```json
{
  "finding_id": "finding-001",
  "type": "cpu_hotspot",
  "location": {
    "file": "internal/handler/order.go",
    "function": "HandleOrder"
  },
  "evidence": {
    "cpu_percentage": 35.2,
    "sample_count": 12000
  },
  "confidence": 0.91
}
```

### 5.2.3 Hypothesis Agent

负责将瓶颈转换为可以验证的优化假设。

例如：

```text
发现：
HandleOrder 函数 CPU 占比 35.2%。

分析：
函数中存在重复 JSON 序列化。

假设：
通过复用序列化缓冲区，可以减少内存分配和 CPU 消耗。

预期：
CPU 降低 5%～10%。
Memory 降低 3%～8%。

风险：
缓冲区复用可能引入并发安全问题。

验证：
单元测试 + 并发测试 + HTTP Benchmark。
```

预期收益只能作为搜索优先级参考，不能作为真实优化结果。

### 5.2.4 Optimizer Agent

负责生成候选方案。

候选分为：

- Parameter Candidate。
- Source Candidate。
- Build Candidate。
- Dependency Candidate。

Optimizer 必须说明：

- 修改原因。
- 修改内容。
- 预期影响。
- 潜在风险。
- 正确性验证方法。
- 回滚方法。

不允许直接将生成的 Patch 视为有效优化。

### 5.2.5 Experiment Agent

负责：

- 创建 Experiment Specification。
- 选择 Worker。
- 组织实验执行。
- 处理超时。
- 处理失败重试。
- 收集实验结果。

它不应该自己判断哪个候选更好。

### 5.2.6 Evaluator Agent

Evaluator 是优化结果的独立评价者。

它需要检查：

1. 正确性是否通过。
2. 吞吐量是否满足约束。
3. 时延是否满足约束。
4. CPU 是否改善。
5. Memory 是否改善。
6. 结果是否具有统计可信度。
7. 是否存在明显的负面影响。

Evaluator 不应该使用 Optimizer 的主观解释作为评价依据。

真实 Benchmark 数据和 Correctness Contract 才是主要依据。

### 5.2.7 Meta-Optimizer Agent

这是 RSI 区别于普通自动调优平台的关键角色。

它不直接优化目标程序，而是优化 RSI 自身。

例如：

- 改进 Hypothesis 生成方法。
- 改进 Agent Prompt。
- 改进候选排序算法。
- 改进参数搜索策略。
- 改进实验预算分配。
- 改进源码优化模板。
- 改进不同语言的分析流程。

但 Meta-Optimizer 不能修改 Evaluator 的约束和安全门禁，也不能自行宣布自己的策略有效。

---

# 6. Agent 协作机制

## 6.1 不建议采用完全自由的 Agent 对话

Agent 之间如果只通过自然语言自由交流，容易产生：

- 上下文不一致。
- 重复分析。
- 任务循环。
- 责任不清。
- 无法准确恢复任务。
- 结果不可追溯。

建议采用：

**状态机驱动 + 结构化任务 + Agent 工具调用。**

## 6.2 协作流程

```text
User Goal
    |
    v
Goal Manager
    |
    v
Planner Agent
    |
    v
Analyst Agent
    |
    v
Hypothesis Agent
    |
    v
Optimizer Agent
    |
    v
Candidate Manager
    |
    v
Experiment Manager
    |
    v
Experiment Worker
    |
    v
Evaluator Agent
    |
    +----------------------+
    |                      |
    v                      v
Candidate Archive    Meta-Optimizer
                           |
                           v
                    Strategy Version
                           |
                           v
                     Next Iteration
```

## 6.3 Agent 之间传递什么

不建议将所有上下文直接传给下一个 Agent。

应该通过统一的 Task Context 传递必要信息。

例如：

```json
{
  "task_id": "task-001",
  "goal_id": "goal-001",
  "program_model_version": "pm-001",
  "current_iteration": 3,
  "findings": [
    "finding-001"
  ],
  "hypotheses": [
    "hypothesis-001"
  ],
  "candidate_ids": [
    "candidate-001"
  ],
  "experiment_ids": [
    "exp-001"
  ],
  "budget_remaining": {
    "experiments": 180,
    "hours": 20
  }
}
```

各 Agent 根据 ID 从数据库或知识库获取所需内容。

这样可以控制上下文规模，也能避免历史信息不断膨胀。

## 6.4 Agent 执行权限

| Agent | 读取 | 写入 | 执行 |
|---|---|---|---|
| Planner | 项目、目标、知识 | 优化计划 | 调度 Agent |
| Analyst | 源码、Profile、指标 | 分析报告 | 分析工具 |
| Hypothesis | 分析报告、历史知识 | 优化假设 | 无 |
| Optimizer | 源码、配置、假设 | Candidate、Patch | 受限生成工具 |
| Experiment | Candidate、环境 | Experiment | Worker |
| Evaluator | 实验结果、约束 | 评价报告 | 评价工具 |
| Meta-Optimizer | 历史任务、策略 | 策略候选 | 策略离线测试 |

Agent 的权限应该由平台工具层强制执行，不能仅依靠 Prompt 要求 Agent 遵守。

---

# 7. Optimization Planner：优化计划引擎

## 7.1 优化阶段

建议将一个完整任务分为五个阶段。

### 阶段一：Baseline

建立基线。

- 程序接入。
- 环境检查。
- 正确性基线。
- 性能基线。
- Profile 采集。

### 阶段二：Parameter Optimization

优先优化运行参数。

原因：

- 风险较低。
- 不需要修改源码。
- 验证成本低。
- 更容易回滚。

### 阶段三：Source Optimization

在参数调优空间不足时，进行源码级优化。

### 阶段四：Combination Optimization

组合多个已经独立验证的优化。

### 阶段五：Strategy Optimization

使用历史实验改进下一轮搜索策略。

## 7.2 优化策略选择

Planner 不应始终采用同一种搜索方法。

建议根据问题类型选择算法。

| 优化问题 | 推荐方法 |
|---|---|
| 参数空间较小 | Grid Search |
| 参数空间较大 | Random Search |
| 参数之间存在复杂关系 | Bayesian Optimization |
| 参数存在离散组合 | Evolutionary Search |
| 源码级优化 | LLM Hypothesis + Patch Search |
| 多目标优化 | NSGA-II 等多目标算法 |
| 具有历史经验 | Knowledge-Guided Search |
| 策略本身优化 | Meta-Optimization |

这些方法可以组合，而不是相互排斥。

## 7.3 分层搜索

建议采用三层搜索。

```text
Level 1: Coarse Search
    |
    |-- 快速参数扫描
    |-- 低成本实验
    |
    v
Level 2: Fine Search
    |
    |-- 贝叶斯优化
    |-- 组合搜索
    |-- 重点参数精细调整
    |
    v
Level 3: Structural Search
       |
       |-- Profile 分析
       |-- 源码修改
       |-- 算法和数据结构优化
```

这样能够避免一开始就消耗大量 LLM Token 和构建资源。

---

# 8. Candidate Manager：优化候选管理

## 8.1 为什么必须独立管理 Candidate

一个优化任务可能产生几百甚至几千个候选。

这些候选可能来自：

- 不同 Agent。
- 不同搜索算法。
- 不同参数组合。
- 不同源码 Patch。
- 不同历史策略。

如果没有独立管理，很难追踪候选之间的关系。

## 8.2 Candidate 类型

```text
Candidate
  |
  +-- Parameter Candidate
  |
  +-- Source Patch Candidate
  |
  +-- Build Configuration Candidate
  |
  +-- Dependency Candidate
  |
  +-- Combined Candidate
```

## 8.3 Candidate 数据结构

```json
{
  "candidate_id": "candidate-001",
  "parent_candidate_id": null,
  "task_id": "task-001",
  "candidate_type": "source_patch",
  "changes": {
    "parameters": {},
    "patches": [
      {
        "file": "internal/handler/order.go",
        "patch_id": "patch-001"
      }
    ]
  },
  "hypothesis_id": "hypothesis-001",
  "strategy_version": "strategy-v1",
  "status": "pending"
}
```

## 8.4 Candidate 演进树

候选之间应保留父子关系。

```text
Baseline
   |
   +-- Candidate A
   |      |
   |      +-- Candidate A1
   |      |
   |      +-- Candidate A2
   |
   +-- Candidate B
          |
          +-- Candidate B1
```

这样可以分析：

- 哪种修改有效。
- 哪种修改无效。
- 哪些修改存在组合收益。
- 哪些修改产生负面影响。
- 哪些优化模式可以迁移到其他程序。

## 8.5 Patch 组合策略

多个 Patch 不一定可以简单叠加。

例如：

- A 优化内存分配。
- B 优化并发执行。
- A 和 B 组合后可能产生竞争条件。

因此组合候选必须重新执行完整正确性验证和 Benchmark。

不允许直接把两个单独有效的 Patch 认定为组合后仍然有效。

---

# 9. Evaluator：独立优化评价体系

## 9.1 评价原则

Evaluator 必须独立于 Optimizer。

Optimizer 负责提出候选，Evaluator 负责根据真实实验数据决定候选是否有效。

两者不能共享可以相互修改的评价规则。

## 9.2 评价流程

```text
Experiment Result
      |
      v
Correctness Check
      |
      v
Constraint Check
      |
      v
Performance Comparison
      |
      v
Statistical Confidence
      |
      v
Pareto Evaluation
      |
      v
Candidate Classification
```

## 9.3 候选分类

| 分类 | 含义 |
|---|---|
| INVALID | 正确性失败 |
| INFEASIBLE | 性能约束不满足 |
| REGRESSION | 相比基线明显退化 |
| DOMINATED | 被其他候选支配 |
| PARETO_OPTIMAL | 当前 Pareto 集成员 |
| PROMISING | 尚需更多实验 |
| APPROVED | 满足发布审批条件 |

## 9.4 统计评价

对于性能提升较小的候选，不能只看一次 Benchmark。

建议采用：

- 多轮重复。
- 中位数。
- P95/P99。
- Bootstrap Confidence Interval。
- 配对实验。
- 异常值检查。

例如：

基线 CPU：1000 CPU-seconds。

候选 CPU：980 CPU-seconds。

表面上提升 2%。

如果实验噪声本身达到 5%，就不能认定候选有效。

## 9.5 防止优化作弊

需要特别关注 AI 可能产生的错误优化方式：

- 减少实际处理数据量。
- 丢弃请求。
- 跳过业务逻辑。
- 减少日志但影响审计要求。
- 使用不符合约束的缓存。
- 延迟处理任务。
- 隐藏错误。
- 降低测试覆盖范围。

因此必须将业务正确性和工作负载完整性作为评价前提。

---

# 10. Meta-Optimizer：RSI 自我改进机制

## 10.1 Meta-Optimizer 的定位

这是整个平台最具研究价值的部分。

普通优化器解决：

如何让目标程序更快、更省资源。

Meta-Optimizer 解决：

如何让 RSI 系统下一次更有效地找到优化方案。

例如：

第一轮：

- 生成 100 个参数候选。
- 只有 3 个有效。
- 实验成本很高。

Meta-Optimizer 分析发现：

- 某些参数对 CPU 几乎没有影响。
- 某些参数高度相关。
- 某些参数只在特定负载下有效。

第二轮：

- 排除无效参数。
- 缩小搜索空间。
- 改变实验顺序。
- 优先测试高收益候选。

这样就形成了优化策略的递归改进。

## 10.2 Meta-Optimizer 可优化的对象

建议分为四类。

### A. Agent 策略

- Prompt。
- 分析流程。
- 假设生成模板。
- Patch 生成模板。
- Agent 工具选择。

### B. 搜索算法

- 搜索空间。
- 候选排序。
- 参数采样方法。
- 实验预算分配。
- 停止条件。

### C. 知识库

- 优化案例。
- 失败案例。
- 参数敏感度。
- 源码优化模式。
- 语言特有优化模式。

### D. 执行流程

- Profile 采集方式。
- 测试顺序。
- Benchmark 配置。
- 实验并行度。
- 实验筛选规则。

## 10.3 策略版本管理

Meta-Optimizer 不能直接覆盖当前策略。

应采用版本化策略：

```text
Strategy V1
    |
    v
Meta-Optimizer
    |
    v
Strategy Candidate V2
    |
    v
Offline Evaluation
    |
    v
Historical Task Replay
    |
    v
Shadow Evaluation
    |
    v
Approved Strategy V2
```

新策略需要在独立验证任务集上测试。

不能仅在产生它的原始任务上验证，否则容易过拟合。

## 10.4 Meta-Optimizer 的评价指标

不应只看最终 CPU 和 Memory。

还需要评价 RSI 系统自身的效率：

| 指标 | 说明 |
|---|---|
| Optimization Success Rate | 有效优化任务比例 |
| Candidate Success Rate | 有效候选比例 |
| Experiments per Improvement | 获得有效提升所需实验次数 |
| Time to Improvement | 找到有效优化所需时间 |
| Token Cost per Improvement | 获得有效提升所需 Token 成本 |
| Compute Cost per Improvement | 获得有效提升所需计算成本 |
| Regression Rate | 优化导致退化的比例 |
| Reproducibility Rate | 优化结果可复现比例 |

核心目标是：

在相同的资源预算下，持续提高有效优化的概率和幅度。

---

# 11. Knowledge Base：优化知识系统

## 11.1 知识分类

建议分为五类。

| 知识类型 | 内容 |
|---|---|
| Program Knowledge | 程序结构、语言和运行时信息 |
| Performance Knowledge | Profile、热点和资源瓶颈 |
| Optimization Knowledge | 参数和源码优化案例 |
| Experiment Knowledge | 实验结果、失败原因和统计信息 |
| Strategy Knowledge | 搜索策略和 Agent 工作流 |

## 11.2 知识存储

建议采用混合存储：

- PostgreSQL：结构化实体、关系和版本。
- ClickHouse：实验指标和性能历史。
- 对象存储：源码 Patch、Profile、日志和制品。
- pgvector：语义检索和优化案例召回。

第一阶段不需要急于引入独立图数据库。

后续当优化知识之间的依赖、因果关系和跨项目迁移复杂度明显增加时，再考虑构建专用知识图谱。

## 11.3 优化知识示例

```json
{
  "knowledge_id": "knowledge-001",
  "category": "memory_optimization",
  "language": "go",
  "pattern": "buffer_reuse",
  "preconditions": [
    "high_allocation_rate",
    "short_lived_buffers"
  ],
  "expected_effects": [
    "lower_allocations",
    "lower_gc_pressure"
  ],
  "risks": [
    "concurrent_reuse",
    "data_retention"
  ],
  "validation": [
    "unit_test",
    "race_test",
    "benchmark"
  ],
  "evidence": {
    "experiment_ids": [
      "exp-001",
      "exp-002"
    ]
  }
}
```

知识必须关联真实实验结果，不能把 LLM 推测直接当成已经验证的知识。

---

# 12. RSI 任务完整状态机

建议将任务级状态和实验级状态分开。

## 12.1 Task 状态机

```text
CREATED
   |
   v
DISCOVERING
   |
   v
BASELINING
   |
   v
ANALYZING
   |
   v
PLANNING
   |
   v
OPTIMIZING
   |
   v
EXPERIMENTING
   |
   v
EVALUATING
   |
   +------------------+
   |                  |
   v                  v
IMPROVED          NO_IMPROVEMENT
   |                  |
   v                  v
STRATEGY_UPDATE   REPLAN
   |                  |
   +--------+---------+
            |
            v
        ITERATING
            |
            v
         COMPLETED
```

异常状态：

- FAILED。
- CANCELLED。
- BUDGET_EXCEEDED。
- WAITING_APPROVAL。
- PAUSED。

## 12.2 迭代停止条件

RSI 不能无限循环。

需要定义：

1. 达到优化目标。
2. 搜索预算耗尽。
3. 连续多轮没有有效改善。
4. 剩余可探索空间过小。
5. 实验环境不稳定。
6. 发现无法自动处理的正确性风险。
7. 用户主动终止。

停止后输出：

- 最优候选。
- Pareto 集。
- 优化前后对比。
- 未解决瓶颈。
- 实验成本。
- 下一阶段建议。

---

# 13. RSI Core 技术实现建议

## 13.1 Agent 编排

建议第一阶段使用 LangGraph 或类似的有状态工作流引擎。

适合承担：

- Agent 状态管理。
- Agent 节点编排。
- 条件分支。
- 任务上下文传递。
- 人工审批节点。
- 异常恢复流程。

但不要将长时间 Benchmark、编译和集群部署直接放在 Agent 工作流中。

这些任务必须交给独立的 Experiment Manager 和 Worker。

## 13.2 服务拆分

第一阶段可以采用模块化单体，避免过早拆成大量微服务。

建议逻辑模块：

```text
rsi-control
  ├── Goal Service
  ├── Program Model Service
  ├── Agent Runtime
  ├── Planner
  ├── Candidate Manager
  ├── Experiment Manager
  ├── Evaluator
  ├── Knowledge Service
  └── Meta-Optimizer
```

独立部署：

```text
rsi-worker
adapter-runtime
benchmark-worker
profile-collector
```

当并发量和团队规模增长后，再按职责拆分服务。

## 13.3 技术栈建议

| 模块 | 推荐技术 |
|---|---|
| Control Plane | Go |
| Agent Runtime | Python |
| Agent Workflow | LangGraph |
| Model Gateway | LiteLLM 或兼容接口 |
| Metadata | PostgreSQL |
| Metrics | ClickHouse |
| Vector Search | pgvector |
| Event Bus | NATS JetStream |
| Artifact Storage | S3 / RustFS |
| Worker Runtime | Docker / Kubernetes |
| Source Analysis | Tree-sitter、Clang、JDT 等 |
| Profiling | perf、pprof、JFR、async-profiler |

Go 适合承担控制面、调度和 Worker 管理；Python 适合承载 Agent 和优化算法。两者通过标准 API 和消息协议通信。

---

# 14. RSI Core 的 API 设计

建议优先定义以下接口。

## Goal API

```http
POST /api/v1/goals
GET  /api/v1/goals/{goal_id}
PUT  /api/v1/goals/{goal_id}
```

## Optimization Task API

```http
POST /api/v1/tasks
GET  /api/v1/tasks/{task_id}
POST /api/v1/tasks/{task_id}/pause
POST /api/v1/tasks/{task_id}/resume
POST /api/v1/tasks/{task_id}/cancel
```

## Agent API

```http
GET  /api/v1/agents
GET  /api/v1/agents/{agent_id}
GET  /api/v1/tasks/{task_id}/agent-runs
```

## Candidate API

```http
GET  /api/v1/tasks/{task_id}/candidates
GET  /api/v1/candidates/{candidate_id}
GET  /api/v1/candidates/{candidate_id}/diff
```

## Evaluation API

```http
GET /api/v1/tasks/{task_id}/evaluations
GET /api/v1/tasks/{task_id}/pareto-front
```

## Strategy API

```http
GET  /api/v1/strategies
GET  /api/v1/strategies/{strategy_id}
POST /api/v1/strategies/{strategy_id}/evaluate
POST /api/v1/strategies/{strategy_id}/approve
```

---

# 15. 一个完整的 RSI 优化示例

以一个普通 Go HTTP 服务为例。

用户提出：

降低 CPU 和内存使用，吞吐量不能低于 10000 RPS，P99 不能超过 100ms。

## 第一轮：建立基线

Baseline：

```text
CPU: 800 CPU-seconds
Memory: 2.0GB
Throughput: 11000 RPS
P99: 75ms
```

## 第二轮：分析

Analyst 发现：

- JSON 序列化占 CPU 30%。
- 对象分配占比较高。
- GC CPU 占比 15%。

Hypothesis Agent 提出：

- 缓冲区复用。
- 减少临时对象。
- 优化序列化路径。

## 第三轮：生成候选

Optimizer 产生：

- Candidate A：参数调整。
- Candidate B：缓冲区复用。
- Candidate C：减少临时对象。

## 第四轮：实验

假设实验结果：

| 候选 | CPU | Memory | Throughput | P99 |
|---|---:|---:|---:|---:|
| Baseline | 800 | 2.0GB | 11000 | 75ms |
| A | 760 | 2.1GB | 11000 | 77ms |
| B | 680 | 1.7GB | 10800 | 79ms |
| C | 750 | 1.8GB | 11200 | 73ms |

## 第五轮：评价

如果目标是同时降低 CPU 和 Memory：

- A：CPU 降低，但 Memory 增加，属于权衡候选。
- B：CPU 和 Memory 均下降，且满足约束。
- C：CPU 和 Memory 均下降，且满足约束。

B 和 C 都可能进入 Pareto 集。

## 第六轮：策略改进

Meta-Optimizer 发现：

- 源码级内存优化的成功率高于随机参数调整。
- Profile 热点与分配热点联合分析更有效。
- 可以优先分析高分配率函数。

下一轮调整搜索顺序。

这就是 RSI 的递归改进过程。

---

# 16. RSI Core 研发阶段规划

建议分四个阶段建设。

## Phase 1：基础优化闭环

目标：实现 AI 驱动的自动调优。

开发：

- Goal Manager。
- Program Model。
- Planner Agent。
- Analyst Agent。
- Optimizer Agent。
- Experiment Manager。
- Evaluator。
- Candidate Manager。

第一阶段暂时不做复杂 Meta-Optimizer。

验收：

能够对一个普通 Go 程序完成基线分析、参数优化、源码修改、构建、测试和 Benchmark。

## Phase 2：多 Agent 和知识积累

增加：

- Hypothesis Agent。
- Knowledge Base。
- Profile 与源码关联。
- 历史实验检索。
- 优化模式复用。
- 多候选并行实验。

验收：

相似程序能够利用历史优化经验减少无效实验。

## Phase 3：Meta-Optimizer

增加：

- Strategy Version。
- Strategy Evaluation。
- Historical Task Replay。
- Agent Workflow Optimization。
- Search Algorithm Optimization。
- Budget Optimization。

验收：

新策略在独立任务集上能够稳定提升有效候选比例或降低单位优化成本。

## Phase 4：跨程序知识迁移

增加：

- 多语言优化模式。
- 跨程序性能模式。
- 跨组件优化经验。
- 运行时优化知识。
- 自动策略推荐。

验收：

在 Go 服务中验证的通用优化模式，能够被迁移到其他符合前提条件的程序，并通过独立实验验证。

---

# 17. 最终架构原则

RSI Core 需要始终坚持三个层次的分离：

**第一层：目标程序优化。**

AI 分析目标程序并修改参数或源码，使目标程序的 CPU、Memory、Latency 和 Throughput 达到预定目标。

**第二层：优化过程优化。**

AI 分析过去的实验，改进搜索算法、优化假设、候选生成和实验预算分配。

**第三层：优化系统自我改进。**

AI 在独立验证环境中改进 Agent 工作流和策略版本，使整个 RSI 系统能够越来越高效地解决不同程序的优化问题。

最终形成：

```text
                RSI Platform
                     |
          +----------+----------+
          |                     |
          v                     v
   Target Optimization    RSI Optimization
          |                     |
          v                     v
    Program Tuning       Strategy Tuning
          |                     |
          v                     v
    Better Program       Better Optimizer
          |                     |
          +----------+----------+
                     |
                     v
              Recursive Loop
```

需要注意：RSI 的递归改进并不意味着允许 AI 无限修改自身核心代码。生产环境中的评价器、安全策略、实验隔离和审批机制必须保持独立控制。

**最终目标不是构建一个只会修改参数的 AI 工具，而是构建一个能够理解程序、提出优化假设、执行实验、验证结果，并持续改进自身优化能力的通用自动调优系统。**