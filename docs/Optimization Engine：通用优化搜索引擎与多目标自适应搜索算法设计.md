# RSI 通用程序自动调优平台 V1.8
## Optimization Engine：通用优化搜索引擎与多目标自适应搜索算法设计

**文档定位：** 设计 RSI 平台的核心搜索引擎，解决通用程序优化中的参数空间发现、参数组合搜索、多目标优化、源码优化、实验预算分配和搜索策略自适应问题。

---

# 1. Optimization Engine 的定位

## 1.1 核心职责

Optimization Engine 不负责直接执行程序，也不负责最终判断候选是否有效。

它负责回答六个问题：

1. 当前程序还有哪些可优化空间？
2. 哪些参数或源码位置值得优先尝试？
3. 下一次应该生成什么 Candidate？
4. 应该使用哪一种搜索算法？
5. 应该为不同候选分配多少实验资源？
6. 什么时候可以认为搜索已经达到当前目标的最优结果？

其输入是：

- Optimization Goal。
- Program Model。
- Baseline。
- Profile 和性能证据。
- Parameter Space。
- 历史 Candidate。
- Historical Experiment。
- Knowledge Base。
- 当前 Search Budget。

其输出是：

- Search Plan。
- Search Space。
- Candidate Proposal。
- Experiment Priority。
- Search Decision。
- Search Termination Decision。

## 1.2 与其他模块的边界

```text
                   Optimization Task
                           |
                           v
                  Optimization Engine
                           |
           +---------------+---------------+
           |               |               |
           v               v               v
      Space Model     Search Planner   Budget Manager
           |               |               |
           +---------------+---------------+
                           |
                           v
                    Search Controller
                           |
              +------------+------------+
              |            |            |
              v            v            v
         Bayesian     Evolutionary    LLM-guided
         Optimizer     Optimizer       Search
              |            |            |
              +------------+------------+
                           |
                           v
                   Candidate Proposal
                           |
                           v
                   Candidate Manager
                           |
                           v
                   Experiment Manager
                           |
                           v
                       Evaluator
                           |
                           v
                    Search Feedback
                           |
                           +------> Next Round
```

需要明确：

- Optimization Engine 产生候选，不直接修改生产程序。
- Candidate Manager 负责候选版本和演进关系。
- Experiment Manager 负责实验调度。
- Evaluator 负责独立评价。
- Optimization Engine 只能根据评价结果调整后续搜索。

## 1.3 核心设计原则

建议遵循：

**LLM 负责提出可能性，优化算法负责搜索，实验负责验证，Evaluator 负责裁决。**

不能让 LLM 根据一次实验结果直接宣布优化成功。

---

# 2. 统一优化问题的数学定义

## 2.1 程序状态

定义一个程序候选：

\[
P=(S,C,R,E,W)
\]

其中：

- \(S\)：Source，源码及其版本。
- \(C\)：Configuration，配置参数。
- \(R\)：Runtime，运行时设置。
- \(E\)：Environment，执行环境。
- \(W\)：Workload，工作负载。

对于默认优化任务，固定：

\[
E=E_0,\quad W=W_0
\]

仅优化：

\[
X=(S,C,R)
\]

如果环境本身也是优化对象，则必须明确扩大搜索空间，不能在实验中偷偷改变环境。

## 2.2 多目标函数

平台主要关注 CPU 和 Memory：

\[
\min F(X)=
\begin{bmatrix}
CPU(X)\\
Memory(X)
\end{bmatrix}
\]

建议定义标准指标：

\[
CPU(X)=\frac{CPUSeconds(X)}{WorkUnits(X)}
\]

\[
Memory(X)=PeakRSS(X)
\]

如果是分布式程序：

\[
CPU(X)=
\frac{\sum_{i=1}^{N} CPUSeconds_i(X)}
{WorkUnits(X)}
\]

不能只统计某一个节点的 CPU。

内存则至少保留两种统计：

- Cluster Peak RSS：集群所有节点内存峰值之和。
- Maximum Node RSS：单节点最大 RSS。

这两个指标含义不同，不能混为一谈。

## 2.3 硬约束

例如：

\[
Throughput(X)\geq Q_{min}
\]

\[
P99(X)\leq L_{max}
\]

\[
ErrorRate(X)\leq E_{max}
\]

\[
Correctness(X)=TRUE
\]

最终搜索问题：

\[
\min (CPU(X),Memory(X))
\]

满足：

\[
G_j(X)\leq 0
\]

以及：

\[
X\in \mathcal{S}
\]

其中 \(\mathcal{S}\) 是合法搜索空间。

## 2.4 为什么不建议直接使用加权评分

例如：

\[
Score=0.7CPU+0.3Memory
\]

这种方法会导致 CPU 和 Memory 之间发生补偿。

某个 Candidate 即使内存大幅增加，也可能因为 CPU 降低而获得较高评分。

但在真实系统中，内存增长可能直接影响：

- OOM 风险。
- Page Cache。
- 查询并发。
- GC。
- 容器调度。
- 集群资源成本。

因此建议采用：

**硬约束过滤 + Pareto 多目标优化 + 用户偏好排序。**

---

# 3. Search Space：通用搜索空间建模

这是 Optimization Engine 的第一项核心能力。

不同程序的参数结构完全不同。

例如：

- Go 服务：GOMAXPROCS、GOGC、并发数、连接池。
- Java 服务：Heap、GC、线程池、JVM 参数。
- C++：线程数、内存池、编译参数、算法实现。
- Pulsar：Broker 参数、Managed Ledger 参数、BookKeeper 参数。
- StarRocks：BE Compaction、Query、Load 和 Storage 相关参数。

不能为每种程序编写一套独立搜索算法。

正确做法是：

**统一参数描述协议，语言和领域 Adapter 提供具体参数。**

## 3.1 参数统一模型

定义 Parameter：

```json
{
  "parameter_id": "max_worker_threads",

  "name": "max_worker_threads",

  "type": "INTEGER",

  "scope": "RUNTIME",

  "default_value": 16,

  "current_value": 16,

  "search_space": {
    "type": "INTEGER_RANGE",
    "min": 4,
    "max": 64,
    "step": 4
  },

  "constraints": {
    "minimum": 1,
    "maximum": 128
  },

  "mutability": "RESTART_REQUIRED",

  "risk": "MEDIUM",

  "dependencies": [],

  "source": {
    "type": "ADAPTER",
    "adapter_id": "example-adapter"
  }
}
```

核心字段：

| 字段 | 含义 |
|---|---|
| parameter_id | 全局参数标识 |
| type | 参数类型 |
| scope | 参数作用范围 |
| default_value | 默认值 |
| current_value | 当前值 |
| search_space | 搜索范围 |
| constraints | 参数约束 |
| mutability | 是否动态生效 |
| risk | 修改风险 |
| dependencies | 参数依赖 |
| source | 参数发现来源 |

## 3.2 参数类型

至少支持：

| 类型 | 示例 | 搜索算法 |
|---|---|---|
| INTEGER | 线程数 | 离散搜索 |
| FLOAT | 比例、阈值 | 连续搜索 |
| BOOLEAN | 是否启用某特性 | 枚举搜索 |
| ENUM | 调度模式 | 类别搜索 |
| STRING | 算法名称 | 有限枚举或自定义 |
| RANGE | 最小值、最大值 | 组合搜索 |
| STRUCT | 复合配置 | 分层搜索 |
| RESOURCE | CPU、Memory 配额 | 约束搜索 |

参数模型还应支持：

- 单位。
- 默认值。
- 当前值。
- 合法值域。
- 动态修改能力。
- 重启要求。
- 版本兼容性。
- 作用组件。
- 参数来源。
- 发现置信度。

## 3.3 搜索空间的动态发现

参数发现可以来自四个来源：

**来源一：Adapter**

Adapter 主动提供已知参数和约束。

**来源二：配置文件分析**

例如：

- YAML。
- TOML。
- JSON。
- Properties。
- 环境变量。
- 命令行参数。

**来源三：源码静态分析**

识别：

- 配置结构体。
- 默认值。
- 参数读取位置。
- 参数校验逻辑。
- 参数实际使用位置。

**来源四：历史知识**

从历史实验中获取已验证的参数及其适用范围。

参数发现结果必须记录来源，不能将 LLM 猜测出来的参数直接当成有效参数。

## 3.4 参数约束和依赖

例如：

```text
max_connections >= worker_threads

memory_limit <= container_memory_limit

batch_size <= max_batch_size
```

可以表达为约束图：

```text
worker_threads
      |
      v
max_connections
      |
      v
connection_pool_size

container_memory_limit
      |
      v
memory_limit
      |
      v
cache_size
```

参数依赖分成：

1. 数值约束。
2. 条件约束。
3. 互斥约束。
4. 运行时依赖。
5. 版本依赖。
6. 组件拓扑依赖。

例如：

```json
{
  "constraint_id": "constraint-001",
  "type": "EXPRESSION",
  "expression": "max_connections >= worker_threads",
  "parameters": [
    "max_connections",
    "worker_threads"
  ]
}
```

建议不要直接执行不可信的表达式字符串。

平台内部应将约束编译为受限 AST 或专用表达式模型，再由安全的约束求值器执行。

---

# 4. 搜索空间爆炸问题

假设一个程序有 50 个参数，每个参数只有 5 种可能取值。

总搜索空间：

\[
5^{50}\approx8.88\times10^{34}
\]

显然不能进行完整穷举。

因此需要采用分层搜索。

## 4.1 第一层：参数筛选

先识别哪些参数可能影响目标指标。

依据：

- Profile。
- 参数使用位置。
- 调用链。
- 历史实验。
- 静态分析。
- 参数影响范围。

将参数分成：

```text
HIGH_IMPACT
MEDIUM_IMPACT
LOW_IMPACT
UNKNOWN
```

第一轮重点关注 HIGH_IMPACT。

注意：没有观察到相关性不等于没有影响。对于缺少证据的参数，需要保留探索机会。

## 4.2 第二层：单参数搜索

先改变一个参数，尽量隔离变量。

例如：

| Candidate | worker_threads | batch_size | cache_size |
|---|---:|---:|---:|
| Baseline | 16 | 64 | 1024 |
| C1 | 8 | 64 | 1024 |
| C2 | 24 | 64 | 1024 |
| C3 | 32 | 64 | 1024 |
| C4 | 16 | 128 | 1024 |
| C5 | 16 | 256 | 1024 |

通过单参数实验初步识别：

- 效果方向。
- 敏感程度。
- 非线性。
- 最优区域。
- 约束边界。

## 4.3 第三层：参数交互搜索

单参数优化后，可能出现交互。

例如：

- worker_threads 增加后，connection_pool_size 也需要增加。
- batch_size 增加后，memory_limit 可能需要调整。
- compaction_threads 增加后，query P99 可能恶化。

可以使用：

- Fractional Factorial Design。
- Latin Hypercube Sampling。
- Bayesian Optimization。
- Evolutionary Search。

不需要所有参数两两组合。

只对具有证据支持的交互关系进行重点搜索。

## 4.4 第四层：源码结构搜索

当参数搜索已经无法满足目标，进入源码优化。

优先顺序：

1. 热点函数局部优化。
2. 减少内存分配。
3. 减少数据复制。
4. 减少锁竞争。
5. 优化算法复杂度。
6. 优化数据结构。
7. 并行化和调度优化。

源码搜索不能简单枚举 Patch。

必须结合 Profile、静态分析和局部代码语义生成假设。

---

# 5. 搜索算法体系

建议构建一个算法组合体系，而不是只选择某一种算法。

## 5.1 Random Search

适用：

- 参数数量较多。
- 搜索空间较大。
- 参数之间没有明确先验。
- 需要建立初步样本。

优点：

- 实现简单。
- 并行友好。
- 可以作为其他算法的初始探索。

缺点：

- 不能充分利用已有实验结果。
- 搜索效率可能较低。

## 5.2 Grid Search

适用：

- 参数数量较少。
- 参数范围明确。
- 需要验证某个参数的响应曲线。

不适合高维组合搜索。

## 5.3 Bayesian Optimization

适用：

- 每次实验成本较高。
- 可评估候选数量有限。
- 目标函数是黑盒。
- 已经积累了一定实验数据。

核心思想：

根据已有实验建立代理模型，预测未测试候选的效果和不确定性。

例如：

\[
y=f(x)+\epsilon
\]

其中：

- \(x\)：参数组合。
- \(y\)：实验指标。
- \(\epsilon\)：实验噪声。

代理模型可以采用：

- Gaussian Process。
- Random Forest。
- TPE。
- 其他适合混合参数空间的模型。

对于 RSI，建议先采用 TPE 或 Random Forest 类模型作为实用起点，再评估 Gaussian Process。

原因是程序参数通常包含整数、类别、布尔和条件参数，标准高斯过程并不总是适合直接处理。

## 5.4 Evolutionary Algorithm

适用：

- 参数组合复杂。
- 变量类型混合。
- 搜索空间非凸。
- 需要多个 Pareto 解。

每个 Candidate 可以视为一个个体：

```text
Candidate = Genome
```

例如：

```json
{
  "worker_threads": 24,
  "batch_size": 128,
  "cache_size": 2048,
  "gc_enabled": true
}
```

演化操作包括：

- Selection。
- Mutation。
- Crossover。
- Elitism。
- Diversity Preservation。

需要特别注意：变异和交叉后的 Candidate 必须经过约束检查。

## 5.5 NSGA-II

对于 CPU 和 Memory 两个目标，推荐优先实现 NSGA-II。

主要步骤：

1. 初始化种群。
2. 执行实验。
3. 进行非支配排序。
4. 计算拥挤距离。
5. 选择父代。
6. 交叉与变异。
7. 生成下一代。
8. 重复执行。

非支配关系：

如果 Candidate A 在所有目标上不差于 Candidate B，并且至少一个目标严格更好，则 A 支配 B。

例如：

| Candidate | CPU | Memory |
|---|---:|---:|
| A | 100 | 10 |
| B | 80 | 12 |
| C | 120 | 8 |
| D | 110 | 15 |

A、B、C 可能分别代表不同资源取舍，D 则被 A 支配。

NSGA-II 可以保留不同方向的优秀解，而不是只保留单一最优解。

## 5.6 LLM-guided Search

LLM 主要用于：

- 分析 Profile。
- 提出优化假设。
- 识别参数影响机制。
- 提议参数范围。
- 生成源码 Patch。
- 推荐下一轮搜索方向。
- 解释实验结果。

但不建议让 LLM 直接负责完整搜索过程。

推荐架构：

```text
LLM Hypothesis
      |
      v
Structured Hypothesis
      |
      v
Evidence Validation
      |
      v
Search Space Update
      |
      v
Optimization Algorithm
      |
      v
Candidate Generation
      |
      v
Experiment
```

LLM 的每个假设都应包含：

- Hypothesis ID。
- 证据。
- 影响机制。
- 目标指标。
- 预期方向。
- 风险。
- 验证方式。
- 置信度。

没有证据的假设可以探索，但应使用较低优先级和有限预算。

---

# 6. 混合搜索引擎设计

建议将上述算法组织成统一 Search Controller。

## 6.1 搜索阶段

| 阶段 | 主要方法 | 目标 |
|---|---|---|
| Discovery | 静态分析、LLM | 发现优化空间 |
| Initial Exploration | Random、LHS | 建立样本 |
| Parameter Screening | 单因素实验、敏感性分析 | 筛选参数 |
| Local Optimization | Bayesian、TPE | 优化局部区域 |
| Multi-objective Search | NSGA-II | 建立 Pareto Front |
| Structural Optimization | LLM + Program Analysis | 源码级优化 |
| Validation | 重复实验、统计验证 | 确认有效性 |

## 6.2 Search Controller

建议定义统一接口：

```python
class SearchAlgorithm:

    def initialize(self, search_space, history):
        raise NotImplementedError

    def propose(self, budget, context):
        raise NotImplementedError

    def observe(self, candidate, evaluation):
        raise NotImplementedError

    def should_stop(self, context):
        raise NotImplementedError
```

具体算法实现：

```text
SearchAlgorithm
    |
    +-- RandomSearch
    |
    +-- GridSearch
    |
    +-- TPESearch
    |
    +-- BayesianSearch
    |
    +-- NSGA2Search
    |
    +-- LLMGuidedSearch
    |
    +-- HybridSearch
```

HybridSearch 不应该把所有算法简单并行运行，而应根据当前任务阶段和历史表现选择合适算法。

## 6.3 算法调度策略

建议初始采用规则调度：

```python
def select_algorithm(context):

    if context.parameter_count <= 5:
        return "GRID_OR_RANDOM"

    if context.completed_experiments < 10:
        return "RANDOM_OR_LHS"

    if context.objective_count > 1:
        return "NSGA2_OR_MO_TPE"

    if context.experiment_cost == "HIGH":
        return "TPE"

    if context.source_optimization_enabled:
        return "LLM_GUIDED_LOCAL_SEARCH"

    return "RANDOM_SEARCH"
```

这是初始策略，不是最终算法。

后续可以由 Meta-Optimizer 根据任务类型和历史收益动态学习算法选择策略。

---

# 7. 自适应实验预算分配

实验资源通常比模型推理更昂贵。

例如：

- 修改一个 Go 参数可能只需要几分钟。
- 编译 StarRocks 可能需要较长时间。
- 启动完整 Pulsar 集群可能需要更多资源。
- 大规模分布式 Benchmark 可能运行数小时。

因此不能对每个 Candidate 平均分配资源。

## 7.1 Budget 分类

预算分成四类：

1. Token Budget。
2. Build Budget。
3. Experiment Budget。
4. Compute Budget。

建议定义：

```json
{
  "budget": {
    "max_tokens": 100000,
    "max_builds": 200,
    "max_experiments": 300,
    "max_cpu_core_hours": 1000,
    "max_memory_gb_hours": 4000,
    "max_wall_clock_hours": 48
  }
}
```

这些额度需要在任务创建时由用户或平台策略确认。

## 7.2 多臂老虎机思想

不同搜索策略可以视为不同的 Arm：

- Random Search。
- TPE。
- NSGA-II。
- LLM-guided Search。
- Local Search。

每种策略都有：

- 实验成本。
- 成功概率。
- 预期收益。
- 不确定性。

可以使用 UCB 或 Thompson Sampling 分配实验预算。

例如：

\[
UCB_i=\hat{\mu_i}+
c\sqrt{\frac{\ln N}{n_i}}
\]

其中：

- \(\hat{\mu_i}\)：策略历史平均收益。
- \(N\)：总实验次数。
- \(n_i\)：该策略已执行次数。
- \(c\)：探索系数。

但这里的收益不能只看 CPU 下降，还应考虑：

- 正确性。
- 约束满足情况。
- 资源消耗。
- 实验成本。
- 改善稳定性。

## 7.3 分阶段预算

建议默认采用：

| 阶段 | 预算占比 | 用途 |
|---|---:|---|
| Discovery | 10% | 参数和源码分析 |
| Exploration | 20% | 初始搜索 |
| Optimization | 45% | 重点优化 |
| Structural Search | 15% | 源码优化 |
| Final Validation | 10% | 重复验证 |

这只是初始默认值，不能写死在平台里。

根据实验反馈动态调整。

---

# 8. 搜索效果评估

搜索引擎本身也需要被评价。

## 8.1 核心指标

| 指标 | 说明 |
|---|---|
| Improvement Rate | 找到有效改善的任务比例 |
| Experiments To Improvement | 找到改善所需实验次数 |
| Time To Improvement | 找到改善所需时间 |
| Pareto Hypervolume | 多目标解集质量 |
| Search Efficiency | 单位实验成本的收益 |
| Duplicate Candidate Rate | 重复候选比例 |
| Invalid Candidate Rate | 无效候选比例 |
| Constraint Violation Rate | 约束违反比例 |
| Reproducibility Rate | 优化结果复现比例 |

## 8.2 Search Efficiency

可以定义：

\[
Efficiency=
\frac{ValidatedImprovement}
{ExperimentCost}
\]

其中 Experiment Cost 可以包括：

- CPU Core Hours。
- Memory GB Hours。
- Build Time。
- Wall Clock Time。

对于多目标任务，可以采用 Hypervolume Improvement / Cost。

## 8.3 搜索停止条件

满足以下任一条件时，可以停止：

1. 已达到用户目标。
2. 实验预算耗尽。
3. 连续若干轮无有效改善。
4. Pareto Front 长期不再扩展。
5. 剩余候选的预期收益低于阈值。
6. 搜索空间已经探索充分。
7. 环境不稳定，无法得到可信结果。

需要区分：

- 搜索完成。
- 搜索预算耗尽。
- 当前无法找到更优解。
- 实验环境不可靠。

不能把这些情况统一标记成优化成功。

---

# 9. 源码级搜索引擎

参数优化只能解决一部分问题。

如果瓶颈来自算法实现、内存分配或锁竞争，需要进一步进行源码级优化。

## 9.1 源码优化输入

输入主要包括：

- CPU Profile。
- Heap Profile。
- Flamegraph。
- 调用链。
- 函数复杂度。
- 热点代码。
- 相关数据结构。
- 历史 Patch。
- 单元测试和集成测试。

## 9.2 Hotspot Model

建议构建统一热点模型：

```json
{
  "function_id": "function-001",

  "language": "CPP",

  "symbol": "SegmentWriter::flush",

  "source_location": {
    "file": "segment_writer.cpp",
    "start_line": 100,
    "end_line": 180
  },

  "profile": {
    "cpu_percentage": 18.5,
    "allocation_count": 100000,
    "lock_wait_percentage": 2.1
  },

  "callers": [],

  "callees": [],

  "confidence": 0.95
}
```

热点定位需要使用对应语言的分析工具。

例如：

| 语言 | 主要工具 |
|---|---|
| Go | pprof |
| C/C++ | perf、Clang、Heaptrack |
| Java | JFR、async-profiler |
| Python | py-spy、memray |
| Rust | perf、flamegraph |

## 9.3 源码优化假设

例如：

```text
观察：
某函数占 CPU 总消耗的 18.5%。

证据：
Profile 显示其内部存在高频内存分配。

假设：
将临时对象复用，减少分配和释放。

预期收益：
降低 CPU 和内存分配压力。

风险：
对象生命周期变化可能引入数据竞争或状态污染。

验证：
单元测试、并发测试、压力测试、CPU Profile、Heap Profile。
```

## 9.4 Patch 生成策略

建议使用小步 Patch。

不要让 LLM 一次性重构大量代码。

每个 Patch 尽量满足：

- 修改范围明确。
- 变更原因明确。
- 证据可追溯。
- 影响函数可定位。
- 测试覆盖可确认。
- 可独立回滚。

## 9.5 Patch Search

```text
Hotspot
   |
   v
Hypothesis
   |
   v
Patch Generation
   |
   v
Static Analysis
   |
   v
Compile
   |
   v
Unit Test
   |
   v
Integration Test
   |
   v
Benchmark
   |
   v
Evaluation
```

源码优化失败时，要区分：

- Patch 无法编译。
- 测试失败。
- 正确性变化。
- 性能无改善。
- 性能恶化。
- 实验环境异常。

---

# 10. RSI 自我改进机制

Optimization Engine 最终还需要优化自身。

例如：

- 自动调整搜索算法选择策略。
- 优化参数筛选方法。
- 改善候选生成顺序。
- 动态调整实验预算。
- 改进 Hypothesis Prompt。
- 优化 Profile 分析流程。

但不能直接允许 Meta-Optimizer 修改生产中的 Search Controller。

建议采用策略版本化。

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
Offline Evaluation
    |
    v
Shadow Evaluation
    |
    v
Approval
    |
    v
Strategy V2
```

## 10.1 Strategy Evaluation

使用历史任务构建独立测试集。

比较：

- 找到有效改善的概率。
- 平均实验次数。
- 平均优化时间。
- Pareto Hypervolume。
- 实验成本。
- 失败率。
- 结果复现率。

新策略必须在多个程序类型上验证，避免只针对 StarRocks 或 Pulsar 过拟合。

## 10.2 RSI 的优化边界

允许自动优化：

- Prompt。
- 搜索算法。
- 候选排序。
- 实验预算分配。
- 知识检索。
- Agent 工作流配置。

必须经过独立测试和审批：

- Evaluator 规则。
- 正确性约束。
- 安全策略。
- 权限系统。
- Worker 隔离策略。
- 生产变更门禁。

---

# 11. StarRocks 4.0.11 优化搜索案例

目标场景：

- 存算一体 BE。
- Duplicate Key 表。
- Compaction CPU 占用较高。
- 重点降低 CPU 峰值和查询干扰。

## 11.1 优化目标

```json
{
  "objectives": [
    "MINIMIZE_CPU_SECONDS_PER_UNIT",
    "MINIMIZE_PEAK_RSS"
  ],

  "constraints": [
    "QUERY_P99 <= BASELINE_P99 * 1.05",
    "THROUGHPUT >= BASELINE_THROUGHPUT * 0.95",
    "COMPACTION_BACKLOG_NOT_DEGRADING",
    "CORRECTNESS = TRUE"
  ]
}
```

这里的比例是示例策略，需要结合实际业务 SLA 确认。

## 11.2 搜索空间

第一阶段只开放经过版本元数据确认的参数。

重点关注：

- Compaction 并发。
- Compaction 线程池。
- Compaction 内存限制。
- 后台任务调度。
- IO 干扰控制。

具体参数名称、默认值、合法范围和动态修改能力必须从 StarRocks 4.0.11 对应源码和实际运行配置中发现，不能让 LLM 自行推断。

## 11.3 搜索过程

```text
Baseline
   |
   v
Collect BE Profile
   |
   v
Identify Compaction Hotspots
   |
   v
Discover Valid Parameters
   |
   v
Single Parameter Search
   |
   v
Measure CPU / Query P99 / Backlog
   |
   v
TPE or NSGA-II
   |
   v
Candidate Validation
   |
   v
Pareto Front
```

## 11.4 需要观察的指标

| 指标 | 用途 |
|---|---|
| Compaction CPU | 主要优化目标 |
| BE CPU Peak | 峰值控制 |
| Query P99 | 查询干扰 |
| Query Throughput | 查询能力 |
| Compaction Backlog | 是否积压 |
| Compaction Score | 压实进度 |
| Memory Peak | 内存风险 |
| Disk IO | IO 干扰 |
| Failed Compaction | 稳定性 |

不能只通过降低 Compaction 并发来获得 CPU 下降。

如果长期积压导致存储空间、查询性能或恢复能力恶化，这不是合格优化。

---

# 12. Pulsar 优化搜索案例

首期建议从 Broker 组件开始。

## 12.1 优化目标

- 降低单位消息 CPU 消耗。
- 降低内存分配。
- 保持 Publish / Consume Throughput。
- 保持 P99 Latency。
- 保持消息持久化、ACK 和复制语义。

## 12.2 搜索维度

可以包括：

- Broker 线程池。
- 消息批处理。
- 网络处理。
- Managed Ledger 相关配置。
- Producer / Consumer 交互路径。
- ByteBuf 分配和复制。
- 锁竞争。

必须按照实际 Pulsar 版本建立参数 Schema。

不能将不同版本的参数名、默认值和动态生效能力混用。

## 12.3 搜索过程

```text
Baseline
   |
   v
Publish / Consume Benchmark
   |
   v
CPU and Allocation Profile
   |
   v
Find Hotspot
   |
   v
Parameter Screening
   |
   v
LLM Hypothesis
   |
   v
Candidate Generation
   |
   v
Experiment
   |
   v
Correctness and Performance Evaluation
```

## 12.4 特别关注

对于 Pulsar，性能改善不能以破坏以下语义为代价：

- 消息持久化。
- ACK 语义。
- 消息顺序。
- 复制。
- 故障恢复。
- Subscription 语义。

任何涉及这些路径的源码 Patch 都必须经过针对性的语义测试。

---

# 13. Optimization Engine 内部服务设计

建议拆分为以下逻辑模块：

| 模块 | 职责 |
|---|---|
| Search Space Service | 搜索空间管理 |
| Parameter Analyzer | 参数发现和敏感性分析 |
| Search Planner | 搜索计划 |
| Algorithm Registry | 算法注册 |
| Search Controller | 搜索执行控制 |
| Candidate Generator | 候选生成 |
| Budget Manager | 实验预算 |
| Search Evaluator | 搜索过程评价 |
| Meta-Optimizer | 策略自优化 |

第一阶段不需要全部部署成独立微服务。

建议先将它们实现为 Python 模块，由一个 Optimization Engine 服务统一运行。

Go Control Plane 通过 API 与它交互。

## 13.1 核心数据流

```text
Program Model
      |
      v
Search Space Service
      |
      v
Search Planner
      |
      v
Search Controller
      |
      +---- Algorithm Registry
      |
      +---- Budget Manager
      |
      v
Candidate Generator
      |
      v
Candidate Manager
      |
      v
Experiment Manager
      |
      v
Evaluator
      |
      v
Search Feedback
      |
      v
Search Controller
```

## 13.2 推荐技术实现

第一阶段：

- Python。
- Optuna：参数搜索、TPE、实验历史管理。
- pymoo：NSGA-II 等多目标优化。
- scikit-learn：代理模型和预测。
- NumPy / SciPy：统计分析。
- Pydantic：Schema 校验。
- PostgreSQL：搜索任务和候选元数据。
- ClickHouse：实验指标和搜索历史分析。

需要注意：

Optuna 和 pymoo 是算法实现工具，不应取代平台自己的 Candidate、Experiment 和 Evaluation 数据模型。平台必须保持统一的数据所有权和状态管理。

---

# 14. 第一版 Optimization Engine 开发顺序

建议分为五个迭代。

## Iteration 1：Search Space

实现：

- Parameter Schema。
- 参数发现。
- 参数类型。
- 参数约束。
- 参数依赖。
- 搜索空间版本。

验收：可以把一个 Go 服务的参数转换为统一搜索空间。

## Iteration 2：基础搜索

实现：

- Random Search。
- Grid Search。
- 单参数搜索。
- Candidate Generator。
- Search History。

验收：能够自动搜索 10～20 个参数组合，并产生可复现结果。

## Iteration 3：自适应搜索

实现：

- TPE。
- 参数敏感性分析。
- 历史实验反馈。
- 实验预算管理。

验收：相较随机搜索，在固定实验预算下有更高的有效候选发现率。

## Iteration 4：多目标搜索

实现：

- NSGA-II。
- Pareto Front。
- 候选多样性维护。
- 多目标 Hypervolume。
- 硬约束过滤。

验收：能够保留 CPU、Memory 之间不同取舍的有效候选。

## Iteration 5：源码搜索和 RSI

实现：

- Hotspot Model。
- LLM Hypothesis。
- Patch Generator。
- Static Validation。
- Strategy Replay。
- Meta-Optimizer。

验收：能够基于 Profile 自动提出源码优化假设，生成 Patch，并通过完整验证链路。

---

# 15. 最终设计结论

RSI Optimization Engine 不应该是一个单纯的 AI Agent，也不应该是一个单纯的参数调优工具。

它应该是一个具有统一数据模型、多个搜索算法、独立实验验证和持续反馈能力的优化系统。

核心架构：

```text
          Program Intelligence
                   |
                   v
             Search Space
                   |
                   v
             Search Planner
                   |
                   v
            Search Controller
                   |
        +----------+----------+
        |          |          |
        v          v          v
      TPE        NSGA-II    LLM Search
        |          |          |
        +----------+----------+
                   |
                   v
            Candidate Manager
                   |
                   v
           Experiment Manager
                   |
                   v
                Worker
                   |
                   v
               Evaluator
                   |
                   v
             Search Feedback
                   |
                   v
            Meta-Optimizer
                   |
                   +------> Strategy Evolution
```

最终需要实现的不是“AI 能够修改程序”，而是：

**AI 能够在正确性和性能约束下，利用有限实验预算，持续找到可验证、可复现、可交付的程序优化方案，并逐渐提高自身找到优化方案的效率。**