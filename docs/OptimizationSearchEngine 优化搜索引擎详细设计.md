# RSI 通用程序自动调优平台
# Optimization Search Engine 优化搜索引擎详细设计

**文档版本：** V1.4  
**设计范围：** 搜索空间建模、优化算法、LLM 协作、多目标优化、实验预算管理、搜索策略自适应  
**核心目标：** 在业务语义和性能约束不变的前提下，以尽可能少的实验成本找到高质量程序优化方案。

---

# 1. 搜索引擎总体定位

## 1.1 搜索引擎解决什么问题

假设有一个待优化程序：

- 运行参数：200 个。
- 编译参数：50 个。
- 依赖版本：20 组候选。
- 关键函数：10000 个。
- 潜在源码优化位置：数百个。
- 不同修改之间还存在相互影响。

如果对所有参数做全排列，或者让 LLM 不断修改源码并执行 Benchmark，成本会迅速失控。

因此，RSI 不能采用简单的：

```text
AI 分析
  |
  v
AI 修改
  |
  v
运行 Benchmark
  |
  v
效果不好就继续修改
```

而应该建设一个具有明确优化算法和预算控制能力的搜索引擎。

搜索引擎需要负责：

1. 建立搜索空间。
2. 识别变量之间的依赖关系。
3. 缩小搜索范围。
4. 选择适合当前问题的算法。
5. 生成候选方案。
6. 决定哪些候选值得实验。
7. 根据实验结果更新搜索模型。
8. 判断何时停止。
9. 将成功经验反馈到知识库。

## 1.2 搜索引擎在整体架构中的位置

```text
                  Optimization Goal
                         |
                         v
                  Goal Constraint
                         |
                         v
                 Program Intelligence
                         |
             +-----------+-----------+
             |                       |
             v                       v
        Static Analysis         Runtime Profile
             |                       |
             +-----------+-----------+
                         |
                         v
                 Optimization Planner
                         |
                         v
              Optimization Search Engine
                         |
          +--------------+--------------+
          |              |              |
          v              v              v
     Parameter       Source Code    Build/Dependency
      Search           Search           Search
          |              |              |
          +--------------+--------------+
                         |
                         v
                 Candidate Generation
                         |
                         v
                 Experiment Manager
                         |
                         v
                   Benchmark
                         |
                         v
                     Evaluator
                         |
                +--------+--------+
                |                 |
                v                 v
           Search Update     Knowledge Base
                |
                v
          Next Generation
```

搜索引擎不是单独的一种算法，而是多个搜索策略的统一调度与组合系统。

## 1.3 核心设计原则

| 原则 | 设计要求 |
|---|---|
| 算法组合 | 根据优化问题选择算法，而不是固定使用一种算法 |
| 分层搜索 | 先粗粒度搜索，再精细搜索 |
| 证据驱动 | 源码搜索必须有 Profile 或静态分析证据 |
| 约束优先 | 先保证正确性和硬约束，再比较性能 |
| 多目标优化 | 保留 Pareto 候选，而不是只保留单一最优值 |
| 成本意识 | 考虑每次实验的时间、CPU、内存和 Token 成本 |
| 可复现 | 每个候选都必须绑定完整实验条件 |
| 自适应 | 根据历史结果调整算法、预算和候选排序 |

---

# 2. 统一优化问题建模

## 2.1 程序优化变量

将待优化程序抽象为：

P = (S, C, B, D, R, E)

其中：

- S：Source，源码。
- C：Configuration，运行配置。
- B：Build，编译参数。
- D：Dependencies，依赖版本。
- R：Runtime，运行时配置。
- E：Environment，执行环境。

搜索变量：

X = (X_config, X_source, X_build, X_dependency, X_runtime)

其中 Environment 默认固定，不进入普通搜索空间。

如果需要研究不同硬件环境的适应性，应将环境作为独立实验维度，而不是把环境变化造成的收益算作程序优化收益。

## 2.2 优化目标

假设：

- CPU：单位有效工作量 CPU 时间。
- Memory：峰值 RSS。
- Latency：P99 响应时间。
- Throughput：有效吞吐量。
- Correctness：业务正确性。

定义：

```text
Minimize:

F(X) = {
    CPU(X),
    Memory(X)
}

Subject to:

Throughput(X) >= Throughput_min

P99(X) <= P99_max

ErrorRate(X) <= ErrorRate_max

Correctness(X) = TRUE

DataLoss(X) = FALSE
```

CPU 和 Memory 是主要优化目标。

Latency、Throughput 和 Correctness 在当前场景下作为约束。

如果用户希望同时优化 Latency，则可以将 Latency 加入目标向量：

```text
F(X) = {
    CPU(X),
    Memory(X),
    P99_Latency(X)
}
```

这时需要使用三目标或多目标优化算法。

## 2.3 优化结果不能简单使用加权总分

例如：

| 方案 | CPU | Memory | P99 |
|---|---:|---:|---:|
| A | 100 | 8 GB | 80 ms |
| B | 80 | 10 GB | 80 ms |
| C | 110 | 6 GB | 80 ms |

假设 CPU 和 Memory 都需要最小化。

A、B、C 之间不存在一个天然唯一的最佳答案。

B 的 CPU 更低，但内存更高；C 的内存更低，但 CPU 更高。

如果直接定义：

```text
Score = 0.5 * CPU + 0.5 * Memory
```

就会引入人为权重，并且 CPU 和 Memory 单位不同，归一化方式也会影响结果。

建议：

- 搜索阶段使用 Pareto Dominance。
- 展示阶段提供 Pareto Front。
- 用户可以根据资源预算选择候选。
- 只有用户明确指定优先级时，才采用权重或效用函数。

---

# 3. Search Space 搜索空间建模

这是搜索引擎最重要的基础模块之一。

## 3.1 搜索空间分类

建议分成五类。

| 类型 | 例子 | 搜索方式 |
|---|---|---|
| Runtime Parameter | 线程数、缓存大小、批量大小 | BO、Random、Grid |
| Source Code | 对象分配、锁、循环、数据结构 | LLM + 代码分析 + Evolution |
| Build Configuration | 编译优化、CPU 指令集 | Grid、BO |
| Dependency | 依赖库版本 | 离散搜索 + 兼容性验证 |
| Combined | 参数与源码组合 | 分层搜索 + 进化算法 |

每一类变量都需要统一的 Schema。

## 3.2 Parameter Space Schema

建议定义：

```json
{
  "parameter_id": "worker_threads",
  "name": "worker_threads",
  "type": "integer",
  "scope": "runtime",
  "default": 16,
  "range": {
    "min": 1,
    "max": 128
  },
  "distribution": "log_uniform",
  "step": 1,
  "optimization_direction": "unknown",
  "dynamic": true,
  "restart_required": false,
  "risk_level": "medium",
  "dependencies": [],
  "constraints": [],
  "source": "adapter_schema"
}
```

字段说明：

- type：integer、float、boolean、enum、string。
- scope：runtime、build、source、dependency。
- distribution：uniform、log_uniform、categorical。
- optimization_direction：minimize、maximize、unknown。
- dynamic：是否运行时动态修改。
- restart_required：是否需要重启。
- risk_level：修改风险。
- dependencies：与其他参数的依赖关系。
- constraints：参数间约束。
- source：参数定义的来源。

最重要的是：参数的合法范围必须来自 Adapter、官方配置定义或实际程序约束，不能让 LLM 自行猜测。

## 3.3 参数空间自动缩减

假设一个程序有 200 个参数。

不应该直接让搜索算法对 200 个参数进行联合优化。

建议先做四步。

### 第一步：参数相关性分析

分析参数之间是否存在依赖关系。

例如：

```text
worker_threads
       |
       +----> queue_size
       |
       +----> batch_size
       |
       +----> memory_limit
```

部分参数需要联合调整。

例如线程数提高后，队列容量可能需要同步变化。

### 第二步：静态影响分析

根据源码和配置读取路径判断参数影响范围。

例如：

```text
managed_ledger_cache_size
          |
          v
Cache Manager
          |
          v
Managed Ledger Read
          |
          v
Memory Allocation
```

如果某个参数与当前 CPU 热点没有关系，就不应该优先进入 CPU 搜索空间。

### 第三步：动态敏感性分析

采用 One-at-a-Time、局部扰动或 Morris Screening。

例如：

基准参数：

```text
worker_threads = 16
```

实验：

```text
8
12
20
24
32
```

观察 CPU、Memory、Throughput 和 P99 变化。

由此识别：

- 高敏感参数。
- 低敏感参数。
- 存在拐点的参数。
- 对其他参数有明显交互影响的参数。

### 第四步：保留高价值参数

为每个参数计算：

```text
Parameter Priority =
    Impact Score
  * Sensitivity
  * Evidence Confidence
  * Optimization Opportunity
  / Experiment Cost
```

该公式主要用于排序，不应该被当作严格的统计模型。

最终形成：

```text
Original Parameters: 200

After Static Filtering: 80

After Sensitivity Analysis: 25

High Priority Parameters: 10
```

这只是示意过程，实际缩减比例取决于程序特性。

## 3.4 参数分组

建议按照实际作用划分：

```text
CPU Group
  - thread_count
  - worker_concurrency
  - batch_processing

Memory Group
  - cache_size
  - buffer_size
  - memory_limit

Latency Group
  - queue_size
  - flush_interval
  - timeout

IO Group
  - read_concurrency
  - write_concurrency
  - io_batch_size
```

注意，同一个参数可能影响多个指标。

因此参数可以属于多个影响分组，不能强制一对一归类。

## 3.5 参数依赖约束

例如：

```text
max_threads <= cpu_cores * 4

batch_size <= queue_capacity

memory_cache <= memory_limit * 0.7
```

这些约束应由 Adapter、程序语义或用户配置提供。

搜索引擎在生成候选前先执行 Constraint Validator，过滤非法组合。

---

# 4. 搜索算法体系

建议实现六类核心算法。

## 4.1 Random Search

适用场景：

- 参数空间较大。
- 参数之间关系不明确。
- 缺乏历史实验数据。
- 需要快速建立初始样本。

优点：

- 实现简单。
- 并行能力强。
- 对高维参数空间通常比简单 Grid Search 更有效。

缺点：

- 不利用历史实验结果。
- 可能重复探索低价值区域。

建议作为初始搜索算法。

## 4.2 Grid Search

适用场景：

- 参数少。
- 每个参数候选值有限。
- 需要完整比较某些参数组合。

例如：

```text
threads = [4, 8, 16, 32]

batch_size = [100, 500, 1000]
```

总共：

4 × 3 = 12 组实验。

对于大规模连续参数空间，不建议采用完整 Grid Search。

## 4.3 Bayesian Optimization

适用场景：

- 单次 Benchmark 成本较高。
- 参数数量适中。
- 参数与性能指标之间存在复杂关系。
- 希望通过历史实验结果选择下一组参数。

推荐使用：

- Gaussian Process：低维、连续、小规模实验。
- TPE：混合类型参数和复杂搜索空间。
- Random Forest Surrogate：非平滑、离散或混合变量。
- 多保真 Bayesian Optimization：Benchmark 成本差异明显。

典型实现可以基于 Optuna、BoTorch 等工具。

## 4.4 Evolutionary Search

适用场景：

- 源码 Patch。
- 多个离散修改组合。
- 参数与源码组合优化。
- 存在明显非线性和交互效应。

推荐算法：

- Genetic Algorithm。
- NSGA-II。
- Differential Evolution。
- CMA-ES，适用于适当的连续参数空间。

其中 NSGA-II 适合多目标 Pareto 搜索。

## 4.5 LLM Hypothesis Search

适用场景：

- 需要理解代码语义。
- 需要识别热点函数背后的数据结构。
- 需要生成源码级修改。
- 传统参数优化无法解决问题。

LLM 不应该直接随机修改整个代码库。

它应该根据：

```text
Profile Evidence
       |
       v
Source Location
       |
       v
Call Graph
       |
       v
Data Structure
       |
       v
Optimization Hypothesis
       |
       v
Patch Candidate
```

产生有依据的候选。

## 4.6 Knowledge-Guided Search

适用场景：

- 已经积累大量历史优化任务。
- 相似程序存在重复瓶颈。
- 希望减少重复实验。

例如：

历史知识：

```text
场景：
高频小对象分配。

优化方式：
对象复用、批量分配。

适用条件：
对象生命周期短、复用安全。

风险：
对象状态未正确重置。
```

当新的程序出现类似 Profile 时，搜索引擎可以优先尝试相关方案。

但历史知识必须携带适用条件，不能因为两个程序都使用 Go，就认为某个优化一定有效。

---

# 5. LLM 与传统优化算法协同

这是 RSI 搜索引擎最关键的设计。

## 5.1 职责划分

| 能力 | 主要执行者 |
|---|---|
| 理解源码 | LLM + Language Adapter |
| 识别代码热点 | Profiler + Static Analyzer |
| 生成优化假设 | Hypothesis Agent |
| 生成源码 Patch | Optimizer Agent |
| 参数空间采样 | BO / Random / Evolution |
| 候选排序 | Search Engine |
| Benchmark | Experiment Plane |
| 性能评价 | Evaluator |
| 更新搜索模型 | Search Engine |
| 优化搜索策略 | Meta-Optimizer |

原则：

**LLM 负责理解和创造，算法负责探索，实验负责验证。**

## 5.2 LLM 不应该直接决定下一次实验

建议流程：

```text
LLM 生成 10 个优化假设
          |
          v
Hypothesis Validator
          |
          v
Evidence Validator
          |
          v
Search Engine
          |
          v
Candidate Ranking
          |
          v
Experiment Budget Check
          |
          v
Experiment Manager
```

LLM 可以提出建议，但最终实验调度必须经过搜索引擎。

## 5.3 假设生成模板

每个源码优化假设至少包含：

```json
{
  "hypothesis_id": "uuid",
  "title": "Reduce temporary object allocation",
  "evidence": [
    {
      "type": "cpu_profile",
      "artifact_id": "uuid"
    },
    {
      "type": "heap_profile",
      "artifact_id": "uuid"
    }
  ],
  "source_locations": [
    {
      "file": "src/worker.go",
      "function": "processBatch",
      "line_start": 100,
      "line_end": 160
    }
  ],
  "problem": "Repeated temporary object allocation",
  "proposed_change": "Reuse a bounded object buffer",
  "expected_effect": {
    "cpu": "possible reduction",
    "memory": "possible reduction",
    "latency": "must remain within constraint"
  },
  "risk": [
    "object lifecycle",
    "concurrent access"
  ],
  "validation_plan": [
    "unit_test",
    "race_test",
    "benchmark",
    "heap_profile"
  ]
}
```

LLM 需要解释为什么修改可能有效，而不是只输出 Patch。

## 5.4 源码 Patch 的候选评分

建议综合：

```text
Candidate Priority =
    Expected Improvement
  * Evidence Confidence
  * Semantic Confidence
  * Search Novelty
  / Estimated Experiment Cost
```

其中：

- Expected Improvement：预计性能收益。
- Evidence Confidence：Profile 证据可信度。
- Semantic Confidence：修改语义的可信度。
- Search Novelty：是否探索过类似方案。
- Experiment Cost：编译和实验成本。

评分只负责候选排序，不代替最终评价。

---

# 6. Bayesian Optimization 详细设计

## 6.1 为什么需要 BO

假设有 10 个运行参数，每个参数有 20 个候选值。

完整搜索需要：

20^10 = 10,240,000,000,000 组实验。

这显然不可行。

Bayesian Optimization 的基本思想：

根据已有实验建立性能预测模型，再选择最值得尝试的下一组参数。

## 6.2 BO 执行过程

```text
Initial Samples
      |
      v
Run Benchmark
      |
      v
Build Surrogate Model
      |
      v
Calculate Acquisition Function
      |
      v
Select Next Candidate
      |
      v
Run Benchmark
      |
      v
Update Model
      |
      +------> Continue
```

## 6.3 Surrogate Model

Surrogate Model 用于估计：

```text
f(x) = Performance(x)
```

输入：

- 参数组合。
- 程序版本。
- 环境信息。
- Workload 特征。

输出：

- 预测 CPU。
- 预测 Memory。
- 预测 P99。
- 预测 Throughput。
- 预测不确定性。

在固定程序版本、固定环境和固定 Workload 的一次优化任务中，可以优先采用相对简单的模型。

当任务跨版本、跨环境时，应显式引入这些上下文特征，不能把不同实验条件的数据直接混合。

## 6.4 Acquisition Function

常见策略：

- Expected Improvement。
- Probability of Improvement。
- Upper Confidence Bound。
- Constrained Expected Improvement。

其中：

Expected Improvement 用于寻找潜在改进。

Upper Confidence Bound 可以在探索和利用之间进行平衡。

对于有硬约束的任务，建议使用约束概率模型：

```text
Candidate Value =
    Expected Improvement
    * P(Constraints Satisfied)
```

对于 CPU 和 Memory 多目标场景，建议采用多目标 BO，例如基于 qNEHVI 的策略。

## 6.5 初始样本设计

不能直接使用完全随机的初始点。

建议：

1. 当前默认配置。
2. 参数边界点。
3. 参数敏感性分析结果。
4. Latin Hypercube Sampling。
5. 历史相似任务中的有效配置。

初始样本需要覆盖足够的参数空间，避免 Surrogate Model 从一开始就建立在狭窄区域上。

## 6.6 并行 BO

实际 Benchmark 可能需要几十分钟甚至数小时。

建议使用批量候选生成：

```text
BO Model
   |
   +----> Candidate A
   +----> Candidate B
   +----> Candidate C
   +----> Candidate D
               |
               v
        Parallel Workers
               |
               v
         Experiment Results
               |
               v
          Model Update
```

需要使用 Batch Acquisition 或 Pending Trial 机制，避免并行实验全部集中在同一区域。

---

# 7. 源码级 Evolutionary Search

## 7.1 为什么源码优化适合进化搜索

源码优化空间具有明显特点：

- 离散。
- 组合复杂。
- 很难建立准确的解析模型。
- 一个 Patch 可能影响多个函数。
- 多个 Patch 之间可能相互促进或冲突。

因此，源码级优化可以采用进化搜索。

## 7.2 Genome 设计

不要直接将整个源码文件作为 Genome。

建议将源码修改拆成可管理的 Patch Gene。

例如：

```json
{
  "candidate_id": "uuid",
  "genes": [
    {
      "gene_id": "G1",
      "type": "object_reuse",
      "patch_id": "P1"
    },
    {
      "gene_id": "G2",
      "type": "batch_processing",
      "patch_id": "P2"
    },
    {
      "gene_id": "G3",
      "type": "lock_reduction",
      "patch_id": "P3"
    }
  ]
}
```

一个 Candidate 可以由多个 Gene 组合而成。

但每个 Gene 都需要明确：

- 修改范围。
- 前置条件。
- 兼容性。
- 正确性测试。
- 潜在副作用。

## 7.3 初始种群

初始种群来源：

- LLM 生成的独立 Patch。
- 历史 VERIFIED 优化案例。
- 参数优化产生的有效配置。
- 开发者提供的优化建议。

建议第一代以单一 Patch 为主，避免一开始就组合多个未经验证的修改。

## 7.4 Mutation

Mutation 可以包含：

1. 修改参数值。
2. 替换某个 Patch。
3. 调整 Patch 实现方式。
4. 添加一个经过验证的 Patch。
5. 删除一个无效 Patch。
6. 重新生成局部实现。

Mutation 必须限制修改范围，不能让模型在每一代都随意重写整个程序。

## 7.5 Crossover

例如：

```text
Parent A:
  P1 + P2

Parent B:
  P2 + P3

Crossover:
  P1 + P2 + P3
```

但组合后不能假设收益可以简单相加。

必须重新执行：

- 编译。
- 单元测试。
- 集成测试。
- 正确性验证。
- Benchmark。

## 7.6 Selection

多目标场景建议采用 NSGA-II：

1. 非支配排序。
2. 计算拥挤距离。
3. 优先保留 Pareto 优势候选。
4. 保留一定探索多样性。
5. 生成下一代。

不能只保留 CPU 最低的候选，否则可能过早丢弃内存表现更好的方案。

## 7.7 Patch 组合冲突

需要建立 Patch Compatibility Matrix：

| Patch A | Patch B | 兼容性 |
|---|---|---|
| P1 | P2 | Compatible |
| P1 | P3 | Conflict |
| P2 | P3 | Unknown |

Compatibility 可以来自：

- 修改文件范围。
- AST 影响范围。
- 调用关系。
- 数据结构依赖。
- 测试结果。

Unknown 不应直接视为 Compatible。

---

# 8. 多保真 Benchmark 与实验筛选

这是控制搜索成本的另一个重要机制。

## 8.1 为什么需要多保真实验

假设一次完整 Benchmark 需要 60 分钟。

如果生成 100 个候选，全部执行完整测试，需要 100 小时。

其中大量候选可能在前几分钟就已经表现出明显问题。

因此需要分层实验。

## 8.2 四级实验体系

| 级别 | 实验类型 | 典型成本 | 目标 |
|---|---|---|---|
| L0 | 静态检查、编译、单测 | 低 | 排除非法候选 |
| L1 | 小数据、短时间 Benchmark | 低 | 快速淘汰 |
| L2 | 代表性 Workload | 中 | 判断性能趋势 |
| L3 | 完整生产级 Benchmark | 高 | 最终评价 |

以上成本等级是相对概念，不是固定时长。

## 8.3 候选晋级流程

```text
100 Candidates
      |
      v
L0 Static + Build + Test
      |
      v
70 Candidates
      |
      v
L1 Short Benchmark
      |
      v
30 Candidates
      |
      v
L2 Representative Workload
      |
      v
10 Candidates
      |
      v
L3 Full Benchmark
      |
      v
Pareto Candidates
```

数量仅为示意。

不能机械地固定晋级比例，而应根据实验结果和统计不确定性调整。

## 8.4 早停机制

如果某个候选已经明确不可能满足硬约束，可以提前停止。

例如：

```text
Throughput = 5000 requests/s
Required Throughput >= 10000 requests/s
```

如果短测结果已经明显低于约束，可以直接淘汰。

但对于噪声较大、尚未稳定的指标，需要考虑置信区间和实验时长。

不能因为某个候选短时间 CPU 较高，就立即认定它最终一定更差。

## 8.5 多保真模型

不同级别的 Benchmark 结果可能存在偏差。

例如：

短时间测试中：

```text
Candidate A: CPU 下降 20%
Candidate B: CPU 下降 10%
```

完整测试中：

```text
Candidate A: CPU 下降 5%
Candidate B: CPU 下降 12%
```

因此，搜索引擎需要学习低保真结果与高保真结果之间的关系。

可以采用：

- Multi-Fidelity Bayesian Optimization。
- Successive Halving。
- Hyperband。
- BOHB。

对于实验成本差异较大的参数调优任务，可以优先评估这些方法。

---

# 9. 实验预算分配算法

## 9.1 预算类型

每个 Task 不应只有 max_experiments。

建议预算包括：

```json
{
  "max_experiments": 200,
  "max_duration_hours": 24,
  "max_llm_tokens": 1000000,
  "max_worker_cpu_hours": 500,
  "max_worker_memory_gb_hours": 1000,
  "max_build_minutes": 3000,
  "max_storage_gb": 200
}
```

实际预算应根据部署规模和资源成本进行设置。

## 9.2 预算分配

建议分成：

| 阶段 | 初始预算占比 |
|---|---:|
| Baseline 和 Profiling | 10% |
| 参数粗搜索 | 25% |
| 参数精细搜索 | 20% |
| 源码优化 | 30% |
| 最终验证 | 15% |

这些比例只是初始策略。

Meta-Optimizer 可以根据任务历史自动调整。

## 9.3 动态预算调整

假设：

- 参数搜索已经获得明显改善。
- 源码优化暂时没有可靠假设。
- 某一参数区域持续出现 Pareto 改进。

搜索引擎可以将剩余预算向更有希望的区域倾斜。

建议综合：

```text
Budget Priority =
    Expected Improvement
  * Probability of Success
  * Constraint Feasibility
  * Information Gain
  / Experiment Cost
```

同时必须保留探索预算，不能将全部资源都用于当前最有希望的一个方向。

---

# 10. 搜索策略自动选择

不同任务应该选择不同算法。

建议建立 Algorithm Selector。

## 10.1 算法选择规则

| 问题特征 | 推荐算法 |
|---|---|
| 少量离散参数 | Grid Search |
| 大量未知参数 | Random Search |
| 连续参数、实验昂贵 | Bayesian Optimization |
| 混合参数类型 | TPE / Random Forest Surrogate |
| 参数交互明显 | BO / Factorial Design |
| 多目标优化 | NSGA-II / Multi-objective BO |
| 源码级修改 | LLM + Evolutionary Search |
| 历史相似任务较多 | Knowledge-Guided Search |
| 实验成本差异大 | Hyperband / BOHB |

## 10.2 Algorithm Selector 输入

```json
{
  "search_space": {
    "dimension": 30,
    "continuous": 15,
    "discrete": 10,
    "categorical": 5
  },
  "experiment_cost": {
    "median_seconds": 1800
  },
  "objective_count": 2,
  "has_historical_data": true,
  "source_optimization_enabled": false,
  "constraint_count": 4
}
```

## 10.3 Algorithm Selector 输出

```json
{
  "primary_algorithm": "TPE",
  "secondary_algorithm": "NSGA2",
  "initial_sampling": "LATIN_HYPERCUBE",
  "candidate_batch_size": 8,
  "multi_fidelity": true,
  "early_stopping": true,
  "reason": [
    "Mixed parameter space",
    "Expensive benchmark",
    "Multiple objectives"
  ]
}
```

Algorithm Selector 本身也需要版本化和评价。

---

# 11. Search Engine 核心内部模块

建议拆分为以下十个模块。

## 11.1 Search Space Builder

职责：

- 获取 Adapter 参数定义。
- 分析源码修改空间。
- 建立参数依赖关系。
- 生成搜索空间版本。
- 过滤非法变量。

## 11.2 Search Space Reducer

职责：

- 静态影响分析。
- 参数敏感性分析。
- 相关性分析。
- 低价值参数淘汰。
- 搜索维度缩减。

## 11.3 Algorithm Selector

职责：

- 识别任务特征。
- 选择算法。
- 组合多种算法。
- 设置算法参数。

## 11.4 Sampler

职责：

- 生成参数组合。
- 生成离散候选。
- 生成源码搜索操作。
- 保证候选满足约束。

## 11.5 LLM Candidate Generator

职责：

- 生成优化假设。
- 生成源码 Patch。
- 根据实验失败原因生成新候选。
- 生成局部修改方案。

## 11.6 Candidate Ranker

职责：

- 预测候选收益。
- 评估候选风险。
- 计算实验成本。
- 排序候选。
- 控制候选多样性。

## 11.7 Experiment Budget Manager

职责：

- 维护总预算。
- 分配阶段预算。
- 控制并发度。
- 触发早停。
- 控制实验优先级。

## 11.8 Search Model Manager

职责：

- 维护 BO Surrogate Model。
- 维护进化种群。
- 维护参数敏感性模型。
- 维护历史搜索数据。
- 版本化搜索模型。

## 11.9 Search State Manager

职责：

- 保存搜索状态。
- 支持任务暂停和恢复。
- 恢复未完成的搜索周期。
- 处理实验重试。
- 保证搜索过程可追溯。

## 11.10 Search Evaluator Interface

职责：

- 接收 Evaluator 的正式结果。
- 更新算法模型。
- 识别改进和退化。
- 更新 Pareto Front。
- 触发下一轮搜索。

注意：Search Engine 可以进行预测和排序，但最终性能结论仍由独立 Evaluator 负责。

---

# 12. Search Engine API 设计

建议内部使用 gRPC 或模块化接口，以下为逻辑 API。

## 12.1 创建搜索任务

```http
POST /internal/v1/search/jobs
```

```json
{
  "task_id": "uuid",
  "iteration_id": "uuid",
  "search_space_id": "uuid",
  "objective": {
    "metrics": [
      "cpu_seconds_per_unit",
      "peak_rss_bytes"
    ]
  },
  "constraints": {
    "throughput_min": 10000,
    "p99_max_ms": 100
  },
  "budget": {
    "experiments": 100
  }
}
```

## 12.2 生成候选

```http
POST /internal/v1/search/jobs/{job_id}/candidates
```

## 12.3 提交实验结果

```http
POST /internal/v1/search/jobs/{job_id}/observations
```

```json
{
  "candidate_id": "uuid",
  "experiment_id": "uuid",
  "metrics": {
    "cpu_seconds_per_unit": 0.0008,
    "peak_rss_bytes": 1800000000,
    "throughput": 11000,
    "p99_latency_ms": 79
  },
  "correctness": {
    "passed": true
  }
}
```

实际接口还应携带实验版本、工作负载和环境 Hash，避免跨条件污染模型。

## 12.4 查询搜索状态

```http
GET /internal/v1/search/jobs/{job_id}
```

返回：

- 当前算法。
- 当前搜索轮次。
- 已生成候选。
- 已完成实验。
- 剩余预算。
- 当前 Pareto Front。
- 搜索停止条件。

## 12.5 暂停和恢复

```http
POST /internal/v1/search/jobs/{job_id}/pause

POST /internal/v1/search/jobs/{job_id}/resume
```

暂停时应保存：

- Surrogate Model 版本。
- 历史实验样本。
- 当前种群。
- Random Seed。
- Pending Candidates。
- 算法配置。
- 剩余预算。

---

# 13. 搜索引擎核心数据模型

建议增加以下数据表：

| 表 | 职责 |
|---|---|
| rsi_search_job | 搜索任务 |
| rsi_search_space | 搜索空间版本 |
| rsi_search_variable | 搜索变量 |
| rsi_search_constraint | 搜索约束 |
| rsi_search_algorithm | 算法配置 |
| rsi_search_observation | 历史实验观测 |
| rsi_search_generation | 进化代数 |
| rsi_search_population | 当前种群 |
| rsi_search_model | 搜索模型版本 |
| rsi_search_budget | 预算记录 |

## 13.1 Search Observation

每次实验结果都应该作为 Observation 保存。

建议包含：

- Search Job ID。
- Candidate ID。
- Experiment ID。
- Search Space Version。
- Algorithm Version。
- Parameter Vector。
- Objective Vector。
- Constraint Result。
- Experiment Fidelity。
- Environment Hash。
- Workload Hash。

Observation 是搜索模型更新的基础数据。

必须保证同一实验不会因为重试被重复计入。

---

# 14. Meta-Optimizer 如何改进搜索引擎

Meta-Optimizer 不能直接修改搜索引擎运行中的核心算法并立即生效。

建议采用策略版本化。

## 14.1 可优化对象

第一阶段：

- Algorithm Selector 规则。
- 参数优先级排序。
- 初始采样策略。
- 搜索阶段预算比例。
- Candidate Ranker 权重。
- LLM Prompt。
- Hypothesis 模板。
- 早停策略。

第二阶段：

- BO Acquisition Function。
- Surrogate Model 选择。
- Evolutionary Mutation 策略。
- Crossover 策略。
- 多保真实验晋级策略。
- 搜索算法组合策略。

第三阶段：

- 搜索引擎核心实现。
- 自定义 Surrogate Model。
- 新的搜索算法。
- 自适应搜索架构。

## 14.2 Meta-Optimizer 评价指标

不能只看优化结果。

建议同时考察：

| 指标 | 含义 |
|---|---|
| Improvement Rate | 任务获得有效性能改进的比例 |
| Experiments per Improvement | 每次有效改进所需实验数 |
| Time to Improvement | 找到有效改进的时间 |
| Candidate Success Rate | 候选通过正确性和约束的比例 |
| Search Efficiency | 单位实验成本获得的改进 |
| Regression Rate | 产生性能退化的比例 |
| Reproducibility Rate | 独立环境复现比例 |
| Token Cost | 每次有效改进的模型成本 |

## 14.3 策略改进验证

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
Historical Task Replay
    |
    v
Independent Task Evaluation
    |
    v
Shadow Evaluation
    |
    v
Human Approval
    |
    v
Strategy V2 Production
```

历史任务需要分为训练集和独立评价集。

不能让 Meta-Optimizer 在同一批任务上反复调参，再用同一批任务证明自己更好。

---

# 15. Pulsar 和 StarRocks 首批适配场景

搜索引擎本身不应该内置 Pulsar 或 StarRocks 的特殊逻辑。

具体知识放在 Adapter 和 Knowledge Base 中。

这里仅说明如何复用统一搜索引擎。

## 15.1 Pulsar 场景

搜索空间：

- Broker 线程数。
- Dispatcher 配置。
- Managed Ledger Cache。
- Batch 参数。
- BookKeeper IO 线程。
- 网络和存储相关参数。

搜索策略：

1. 参数 Schema 过滤。
2. 基准负载 Profiling。
3. 参数敏感性分析。
4. TPE / Bayesian Optimization。
5. 多目标评价。
6. 必要时生成源码 Patch。

关键约束：

- 消息不丢失。
- ACK 语义不变。
- 持久化语义不变。
- 消费正确性不变。
- Backlog 不出现不可接受的恶化。

## 15.2 StarRocks 场景

搜索空间：

- Compaction 并发度。
- Compaction 线程配置。
- 内存限制。
- Segment 处理路径。
- Column Reader/Writer。
- Chunk 分配和复用。
- Compaction 调度策略。

搜索策略：

1. Profiling 定位 CPU 热点。
2. 分析 Compaction 与 Query 的资源竞争。
3. 先搜索运行参数。
4. 再针对热点 C++ 路径生成 Patch。
5. 使用 NSGA-II 或多目标 BO 优化 CPU 和 Memory。
6. 将 Query P99 和吞吐量作为硬约束。

需要重点验证：

- Compaction 积压。
- Query 干扰。
- 数据一致性。
- Segment 正确性。
- 长时间运行稳定性。

这些都是同一个通用 Search Engine 的不同输入，而不是两套不同的优化引擎。

---

# 16. 搜索引擎研发路线

建议分五个阶段实施。

## Phase 1：基础搜索能力

实现：

- Search Space Builder。
- 参数 Schema。
- Random Search。
- Grid Search。
- 实验结果回收。
- Candidate Ranker。
- 基础预算管理。

目标：能够对一个普通程序进行自动参数搜索。

## Phase 2：智能搜索

实现：

- 参数敏感性分析。
- TPE / Bayesian Optimization。
- 多保真 Benchmark。
- 早停。
- 多目标 Pareto。
- 历史实验样本管理。

目标：降低实验数量，提高搜索效率。

## Phase 3：源码搜索

实现：

- Profile 到源码位置映射。
- LLM Hypothesis Generation。
- Patch Generation。
- Patch Validation。
- Evolutionary Search。
- Patch 组合与冲突分析。

目标：支持源码级自动优化。

## Phase 4：跨任务知识复用

实现：

- Optimization Knowledge Base。
- 历史任务检索。
- 相似程序识别。
- 跨程序搜索策略迁移。
- 搜索结果归因。

目标：让平台不必每次都从零开始搜索。

## Phase 5：RSI 自我改进

实现：

- Meta-Optimizer。
- Algorithm Selector 自适应。
- Prompt 和 Workflow 优化。
- 搜索策略版本化。
- 历史任务回放。
- Shadow Evaluation。

目标：让平台逐渐提高自身的优化效率。

---

# 17. 最终技术架构建议

第一阶段不建议自己实现所有优化算法。

建议采用：

| 功能 | 技术建议 |
|---|---|
| 参数搜索 | Optuna |
| Bayesian Optimization | BoTorch |
| 多目标进化 | pymoo / NSGA-II |
| 进化搜索基础 | DEAP 或自研轻量实现 |
| 搜索任务编排 | RSI Search Engine |
| LLM 候选生成 | Optimizer Agent |
| 源码解析 | Tree-sitter + 语言 Adapter |
| Profiling | perf、pprof、JFR 等 |
| 实验执行 | Docker / Kubernetes |
| 指标存储 | ClickHouse |
| 状态存储 | PostgreSQL |
| 消息通信 | NATS JetStream |

这些工具是算法组件，不是平台架构本身。

RSI 应统一封装算法接口：

```text
SearchAlgorithm
    |
    +-- initialize()
    |
    +-- suggest()
    |
    +-- observe()
    |
    +-- update()
    |
    +-- checkpoint()
    |
    +-- restore()
    |
    +-- stop()
```

这样未来可以替换算法，而不用修改 Goal、Candidate、Experiment 和 Evaluator 的核心数据模型。

---

# 18. 本章最终设计结论

RSI Search Engine 的核心并不是某一种算法，而是一个由多种算法组成的自适应搜索系统。

推荐的默认搜索流程：

```text
Program Analysis
       |
       v
Search Space Reduction
       |
       v
Initial Sampling
       |
       v
Parameter Search
       |
       v
Bayesian Optimization
       |
       v
Source-level Hypothesis Generation
       |
       v
Evolutionary Patch Search
       |
       v
Multi-fidelity Benchmark
       |
       v
Multi-objective Evaluation
       |
       v
Pareto Candidate Selection
       |
       v
Knowledge Accumulation
       |
       v
Meta-Optimization
```

最终需要形成三个能力：

**第一，知道搜索什么。**  
通过程序模型、Profile、静态分析和参数依赖关系缩小搜索空间。

**第二，知道如何搜索。**  
根据搜索空间特征、实验成本和优化目标，自动选择 Random、Bayesian、Evolutionary 和 LLM 等策略。

**第三，知道什么时候相信结果。**  
通过正确性验证、硬约束、统计分析和独立复现实验，确保性能改进真实有效。

这三种能力共同构成 RSI 平台的核心竞争力。