# P4 阶段设计理解 — RSI Core 与 Optimization Engine（MVP 里程碑）

> 依据 D02《RSI Core V1.2》+ D07《Optimization Engine V1.8》+ plan.md 第 9 节。

## 1. 阶段目标

实现通用程序自动调优的完整闭环，这是**整个项目最重要的里程碑**（plan.md §9.4）：
创建目标 → 自动采集基线 → 自动发现参数 → 自动生成候选 → 自动运行实验 → 验证正确性 → 评价性能 → 输出优化报告。**不需要用户手工逐个创建候选和实验。**

## 2. 核心设计原则

1. **LLM 提可能性，算法搜，实验验证，Evaluator 裁决**（D07 §1.3）。
2. **硬约束过滤 + Pareto 多目标 + 用户偏好排序，不加权求和**（D07 §2.4、D02 §3.3）。
3. **Evaluator 独立于 Optimizer**，只用真实 Benchmark 数据，不用主观解释（D02 §9.1）。
4. **评价六步**：Correctness → Constraint → Performance → Statistical → Pareto → Classification（D02 §9.2）。

## 3. 关键数据结构

### 3.1 Optimization Goal（D02 §3.2）

objective{minimize[]} + constraints[{metric/operator/value}] + modification_scope + budget{max_experiments}。

### 3.2 统一参数模型（D07 §3.1）

type(INTEGER/FLOAT/BOOLEAN/ENUM/...) + search_space{min/max/step} + constraints + mutability + risk + dependencies + source。
约束编译为受限 AST，禁止直接执行不可信表达式字符串（D07 §3.4）。

### 3.3 候选分类（D02 §9.3）

INVALID（正确性失败）/ INFEASIBLE（约束不满足）/ REGRESSION（退化）/ DOMINATED（被支配）/ PARETO_OPTIMAL / PROMISING / APPROVED。

### 3.4 评价六步（D02 §9.2）

Experiment Result → Correctness → Constraint → Performance → Statistical → Pareto → Classification。

## 4. 模块映射（plan.md P4 任务 → 实现）

| 任务 | 模块 | MVP 边界 |
|---|---|---|
| P4-01 Goal Manager | `optimizer/goal.go` | 结构化 Goal + 解析 + 校验 |
| P4-02 Program Analyzer | `optimizer/program.go` | 复用 adapter Discover/Inspect/DiscoverParameters（真实采集） |
| P4-03 Agent Runtime | `optimizer/agent.go` | Agent 抽象 + 结构化上下文；MVP 用规则化流程（LLM 推理后续接模型网关） |
| P4-04 Search Space Builder | `optimizer/space.go` | ParameterSchema → SearchSpace（类型/范围/约束） |
| P4-05 Search Engine | `optimizer/search.go` | Grid + Random（第一批） |
| P4-06 Candidate Manager | `optimizer/candidate.go` | 生成/去重/父子/Pareto Front |
| P4-07 Evaluator | `optimizer/evaluator.go` | 六步评价，独立于 Optimizer |

## 5. 编排

`optimizer/engine.go`：OptimizationEngine 串联 Goal→Baseline→Discover→Search→Experiment→Evaluate→Report，按预算停止。

## 6. MVP 边界（诚实声明）

- **Agent Runtime**：实现 Agent 接口与角色权限约束（Agent 不直接访问 DB/Worker），但 MVP 用规则化 Planner 流程替代 LLM 推理；真实 LLM 调用在接入模型网关（cloud-service/LLM）后启用。
- **Search Engine**：第一批实现 Grid + Random；TPE/NSGA-II 为后续批次（plan.md §9.2）。
- **Program Analyzer**：复用 GoAdapter 的 Discover/Inspect/DiscoverParameters 真实能力，不做源码静态分析（L3 能力后续）。

## 7. 需要补充的设计

- 无阻塞缺口。D02/D07 完整。
