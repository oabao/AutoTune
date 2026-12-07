# RSI 通用程序自动调优平台 V1.4
## Knowledge & Data Plane：知识与数据平面详细设计

**文档定位：** RSI 自动调优平台知识管理、实验数据管理与跨任务学习体系设计

---

# 1. 设计目标与核心定位

## 1.1 为什么需要 Knowledge & Data Plane

传统自动调优系统通常具有以下特点：

1. 输入程序。
2. 搜索参数。
3. 执行 Benchmark。
4. 选择性能最好的参数。
5. 输出调优结果。

这种方式存在一个根本问题：优化过程没有形成可复用的知识。

例如，RSI 第一次优化 StarRocks Compaction，发现某个 CPU 热点来自大量临时对象分配，并通过修改对象复用机制降低了 CPU 开销。

当 RSI 第二次遇到另一个 C++ 项目中的类似问题时，如果没有知识沉淀，就可能再次从零开始分析。

理想情况下，RSI 应该能够识别：

- 这是一个对象频繁分配问题。
- 历史上哪些项目出现过类似问题。
- 哪些优化策略曾经有效。
- 哪些优化策略曾经失败。
- 哪些源码模式与该问题有关。
- 当前程序是否具备应用历史优化方案的条件。
- 历史优化收益是否能够迁移到当前程序。

这就是 Knowledge & Data Plane 的核心价值。

## 1.2 核心目标

| 目标 | 说明 |
|---|---|
| 实验知识沉淀 | 每次实验都形成结构化知识 |
| 优化模式复用 | 将成功的优化方法沉淀为可复用模式 |
| 失败经验复用 | 避免重复执行已知低收益或高风险方案 |
| 跨语言知识迁移 | 将通用性能原理迁移到不同语言 |
| 跨版本知识迁移 | 判断优化方案是否适用于新版本 |
| 程序关系建模 | 建立程序、函数、参数、组件之间的关系 |
| 搜索策略学习 | 根据历史实验优化候选生成和搜索顺序 |
| 长期演进 | 让 RSI 的优化能力随着实验数量增长 |

## 1.3 核心设计原则

知识库不能只是一个向量数据库。

向量数据库擅长语义相似性搜索，但无法单独解决以下问题：

- 某个优化方案是否真正通过 Benchmark？
- 某个 Patch 适用于哪些版本？
- 某个参数是否需要重启？
- 某个优化是否影响业务正确性？
- 两次实验是否具有可比较性？
- 某个历史结论是否已经被新版本推翻？

因此，建议采用：

**结构化知识库 + 向量检索 + 图关系模型 + 实验时序数据 + 原始 Artifact 存储。**

不同类型的数据使用不同存储引擎，不要强行放进同一个数据库。

---

# 2. 总体架构

## 2.1 Knowledge & Data Plane 架构

```text
                Knowledge & Data Plane
                          |
       +------------------+------------------+
       |                  |                  |
   Knowledge          Data Platform      Learning Engine
   Management         & Storage           & Analytics
       |                  |                  |
  +----+-----+       +----+------+      +----+------+
  |          |       |           |      |           |
Program   Performance Experiment Artifact Strategy  Pattern
Knowledge Knowledge  Knowledge  Store   Learning Mining
  |          |       |           |      |           |
  +----------+-------+-----------+------+-----------+
                          |
                   Knowledge Index
                          |
             +------------+-------------+
             |            |             |
          SQL Search   Vector Search   Graph Search
             |            |             |
             +------------+-------------+
                          |
                    Retrieval API
                          |
                       RSI Core
```

## 2.2 六类核心子系统

### 1. Program Knowledge

程序知识。

包括：
- 程序架构。
- 语言和技术栈。
- 模块与组件。
- 函数调用关系。
- 参数定义。
- 运行时特征。
- 版本信息。

### 2. Performance Knowledge

性能知识。

包括：
- CPU 热点。
- Memory 热点。
- 锁竞争。
- IO 瓶颈。
- 内存分配模式。
- GC 行为。
- 调度问题。
- 缓存命中情况。

### 3. Optimization Knowledge

优化知识。

包括：
- 优化假设。
- 优化方法。
- 源码 Patch。
- 参数调优方案。
- 优化适用条件。
- 优化风险。
- 优化收益。

### 4. Experiment Knowledge

实验知识。

包括：
- Baseline。
- Candidate。
- Benchmark。
- 正确性结果。
- 环境指纹。
- 实验统计数据。
- 失败原因。

### 5. Strategy Knowledge

策略知识。

包括：
- 搜索算法。
- Agent Prompt。
- 优化工作流。
- 候选生成策略。
- 实验预算分配。
- 策略版本。
- 策略效果。

### 6. Learning Engine

学习引擎。

负责：
- 知识抽取。
- 知识归纳。
- 相似问题检索。
- 优化模式发现。
- 跨语言迁移。
- 历史策略评价。
- RSI 策略更新。

---

# 3. 知识模型设计

## 3.1 采用多层知识模型

建议把知识分成五个层次。

```text
L1: Raw Evidence
    原始日志、Profile、Trace、Patch、Benchmark

L2: Structured Facts
    热点函数、参数、调用关系、性能指标

L3: Optimization Hypothesis
    优化假设、原因、预期收益、风险

L4: Validated Pattern
    经过实验验证的优化模式

L5: Generalized Knowledge
    可跨程序、跨语言、跨版本复用的通用知识
```

这五层不能混淆。

例如：

某次 CPU Profile 显示 `malloc` 占用了 25% CPU，这是原始证据或结构化事实。

推测对象频繁创建导致 CPU 开销增加，是优化假设。

通过对象池减少分配并经过 Benchmark 验证，是已验证优化模式。

进一步抽象为“高频短生命周期对象可评估复用策略”，才是通用知识。

不能把 LLM 的一次推测直接保存为已验证知识。

## 3.2 知识可信度等级

建议每条知识具有明确的可信度等级。

| 等级 | 名称 | 含义 |
|---|---|---|
| K0 | Raw | 原始数据，尚未分析 |
| K1 | Observed | 已观察到的事实 |
| K2 | Hypothesis | AI 生成的假设 |
| K3 | Experimented | 已经执行实验 |
| K4 | Validated | 正确性和性能均通过验证 |
| K5 | Generalized | 已经在多个场景验证具备迁移价值 |

例如：

一个 StarRocks 版本中，某个 Compaction 参数降低了 CPU 使用率，不能直接推导出所有 StarRocks 版本都适用。

如果在多个版本、不同数据规模和不同硬件环境下都得到相似结果，才有理由提高知识等级。

## 3.3 知识对象统一模型

建议每条知识都具备统一元数据：

```json
{
  "knowledge_id": "knowledge-001",
  "knowledge_type": "OPTIMIZATION_PATTERN",

  "title": "Reduce Temporary Object Allocation",

  "description": "Reduce frequent temporary object allocations in hot paths.",

  "scope": {
    "language": ["cpp", "go"],
    "domain": ["database", "message_queue"],
    "runtime": ["linux"]
  },

  "evidence": {
    "source_experiment_ids": [
      "exp-001",
      "exp-002"
    ],
    "artifact_ids": [
      "artifact-001"
    ]
  },

  "confidence": {
    "level": "K4",
    "score": 0.92
  },

  "validity": {
    "verified_versions": [
      "version-a",
      "version-b"
    ],
    "unverified_versions": [
      "version-c"
    ]
  },

  "status": "ACTIVE",

  "created_at": "2026-11-26T10:00:00Z"
}
```

注意：`confidence.score` 是平台根据证据计算的置信度，不应该直接使用 LLM 自己给出的自信程度。

---

# 4. Program Knowledge：程序知识库

## 4.1 设计目标

Program Knowledge 需要建立平台对目标程序的长期理解。

不能每次接入程序都只依赖当前仓库的源码分析。

需要保存：
- 程序身份。
- 技术栈。
- 版本。
- 模块结构。
- 函数结构。
- 调用关系。
- 配置参数。
- 运行时行为。
- 历史优化记录。

## 4.2 程序结构模型

```text
Program
  |
  +-- Version
  |     |
  |     +-- Source Repository
  |     +-- Commit
  |     +-- Build Configuration
  |     +-- Dependency
  |
  +-- Component
  |     |
  |     +-- Module
  |     |     |
  |     |     +-- Class
  |     |     +-- Function
  |     |     +-- Variable
  |
  +-- Runtime
  |     |
  |     +-- Process
  |     +-- Thread
  |     +-- Memory
  |     +-- CPU
  |
  +-- Parameter
  |
  +-- Workload
```

## 4.3 函数知识模型

对于函数级优化，需要建立函数级知识。

```json
{
  "function_id": "func-001",
  "program_id": "starrocks",
  "version": "4.0.11",

  "language": "cpp",

  "symbol": "SomeClass::some_function",

  "source": {
    "file": "path/to/source.cpp",
    "start_line": 100,
    "end_line": 180,
    "source_hash": "sha256:..."
  },

  "metrics": {
    "cpu_samples": 25000,
    "self_cpu_percent": 15.2,
    "inclusive_cpu_percent": 22.1,
    "allocation_count": 100000
  },

  "relationships": {
    "caller_ids": [],
    "callee_ids": []
  }
}
```

同一个函数可能在不同版本中发生变化，因此不能只使用函数名作为唯一标识。

建议使用：

`Program ID + Version + Language + Symbol + Source Hash`

作为函数知识的核心身份信息。

## 4.4 跨版本函数关联

例如：

StarRocks 4.0.10 和 4.0.11 中可能存在同名函数，但实现已经变化。

需要通过：
- Symbol。
- AST 结构。
- Source Hash。
- Git Diff。
- 调用关系。
- 函数签名。

判断两个函数是否属于同一个演进实体。

可以建立：

```text
Function Version A
       |
   EVOLVED_TO
       |
Function Version B
```

这样 RSI 能够知道某个历史优化方案对应的源码是否仍然存在。

---

# 5. Performance Knowledge：性能知识库

## 5.1 性能知识分类

建议使用统一性能问题分类体系。

| 一级分类 | 二级分类 | 常见表现 |
|---|---|---|
| CPU | Compute | 计算量过大 |
| CPU | Lock Contention | 锁竞争 |
| CPU | Context Switch | 频繁线程切换 |
| CPU | Allocation | 对象分配开销 |
| Memory | Heap Growth | 堆内存增长 |
| Memory | Fragmentation | 内存碎片 |
| Memory | Copy | 数据拷贝 |
| IO | Disk | 磁盘 IO 瓶颈 |
| IO | Network | 网络传输瓶颈 |
| Runtime | GC | GC 开销 |
| Runtime | Scheduling | 调度开销 |
| Cache | Hit Rate | 缓存命中率低 |

## 5.2 Performance Observation

一次性能观察至少应包含：

```json
{
  "observation_id": "obs-001",

  "program_id": "program-001",
  "version": "v1",

  "category": "CPU_ALLOCATION",

  "target": {
    "function": "SomeClass::process",
    "module": "storage"
  },

  "evidence": {
    "cpu_percent": 25.2,
    "allocation_count": 1000000,
    "profile_artifact_id": "artifact-001"
  },

  "workload_id": "workload-001",
  "environment_id": "environment-001",

  "confidence": "HIGH"
}
```

Performance Knowledge 应尽量保存指标来源和采集方法。

不同 Profiler 的采样方式不同，不能直接把所有工具产生的数据当作同一种测量结果。

## 5.3 性能问题关联

例如：

```text
High CPU
   |
   +-- Frequent Allocation
   |       |
   |       +-- Object Creation
   |       +-- Memory Copy
   |
   +-- Lock Contention
   |       |
   |       +-- Mutex
   |       +-- RWLock
   |
   +-- Excessive Computation
           |
           +-- Serialization
           +-- Compression
           +-- Sorting
```

这类关系能够帮助 Analyst Agent 从一个性能现象逐步定位到可能原因。

---

# 6. Optimization Knowledge：优化知识库

## 6.1 优化知识是平台最重要的知识资产

优化知识不能只保存 Patch。

真正有价值的是：

**问题现象 + 根因 + 优化方法 + 适用条件 + 实验结果 + 副作用。**

例如：

```text
问题：
高频对象创建导致 CPU 开销增加。

根因：
热路径中反复创建短生命周期对象。

优化方案：
对象复用或批量分配。

适用条件：
对象生命周期明确，且不存在跨线程共享安全问题。

预期收益：
降低分配次数和相关 CPU 开销。

潜在风险：
对象状态残留、内存滞留、并发安全问题。

验证方式：
CPU Profile、Allocation Profile、Correctness Test、Benchmark。
```

## 6.2 Optimization Pattern 模型

```json
{
  "pattern_id": "pattern-001",

  "name": "Object Reuse in Hot Path",

  "problem": {
    "category": "CPU_ALLOCATION",
    "symptoms": [
      "High allocation rate",
      "High allocator CPU"
    ]
  },

  "solution": {
    "type": "SOURCE_OPTIMIZATION",
    "methods": [
      "Object Pool",
      "Buffer Reuse",
      "Batch Allocation"
    ]
  },

  "applicability": {
    "languages": ["cpp", "go"],
    "requirements": [
      "Short-lived objects",
      "Predictable object lifecycle"
    ]
  },

  "risks": [
    "Memory retention",
    "Object state leakage",
    "Concurrency issues"
  ],

  "validation": {
    "required_tests": [
      "Correctness",
      "Concurrency",
      "CPU Benchmark",
      "Memory Benchmark"
    ]
  },

  "evidence": {
    "validated_experiments": [
      "exp-001",
      "exp-002"
    ]
  },

  "knowledge_level": "K4"
}
```

## 6.3 Pattern 分类

建议第一阶段建设以下通用优化模式：

### CPU 优化
- 减少重复计算。
- 减少函数调用开销。
- 减少锁竞争。
- 减少上下文切换。
- 减少对象分配。
- 批量处理。
- SIMD 优化。
- 改善缓存局部性。

### Memory 优化
- 对象复用。
- 减少内存拷贝。
- 降低内存碎片。
- 控制缓存规模。
- 延迟分配。
- 生命周期优化。
- 减少临时对象。

### IO 优化
- 批量读写。
- 顺序 IO。
- 异步 IO。
- 减少系统调用。
- 缓冲区复用。
- 减少不必要的序列化。

### Runtime 优化
- GC 调优。
- 线程池调优。
- 调度优化。
- 内存分配器优化。
- JIT 相关优化。

这些是候选模式，不代表任何场景都适用。Pattern 必须有适用条件和验证门槛。

---

# 7. Experiment Knowledge：实验知识库

## 7.1 实验数据是知识的事实来源

每次实验都应该成为可检索的历史记录。

需要保存：

- 实验目标。
- Baseline。
- Candidate。
- 修改内容。
- 执行环境。
- 工作负载。
- 数据集。
- 正确性结果。
- 性能结果。
- 统计结果。
- 失败原因。
- Artifact。

## 7.2 实验结果分类

建议统一分类：

| 结果 | 含义 |
|---|---|
| SUCCESS | 优化有效 |
| NO_IMPROVEMENT | 没有明显收益 |
| REGRESSION | 性能退化 |
| INCORRECT | 正确性失败 |
| INFEASIBLE | 违反硬约束 |
| INVALID | 实验条件无效 |
| INFRA_FAILURE | 基础设施失败 |
| INCONCLUSIVE | 统计证据不足 |

需要区分：

- 实验失败。
- 候选失败。
- 实验环境失败。

这三种情况对后续学习有不同意义。

例如 Worker 宕机不应该被记录为某种优化方案失败。

## 7.3 负向知识

失败经验非常重要。

例如：

某次优化：
- CPU 下降 10%。
- Memory 增加 80%。
- P99 延迟恶化 30%。

这并不意味着实验没有价值。

它说明该优化方法可能存在内存换 CPU 的问题。

RSI 应该记录：

```text
Optimization:
Object Cache Expansion

Observed:
CPU -10%
Memory +80%
P99 +30%

Conclusion:
Not suitable for memory-constrained workload.

Future Recommendation:
Reduce cache capacity or evaluate alternative reuse strategy.
```

负向知识可以有效减少未来的搜索成本。

---

# 8. Strategy Knowledge：策略知识库

## 8.1 RSI 需要学习的不只是目标程序

RSI 还应该不断优化自身的工作方式。

例如：

- 什么情况下应该先做参数调优？
- 什么情况下应该直接进行源码分析？
- 哪些 Profiler 更容易发现某类热点？
- 哪种搜索算法更适合离散参数？
- 哪些任务不值得继续消耗实验预算？
- 哪种 Agent 分工能够更快产生有效候选？

这些都属于 Strategy Knowledge。

## 8.2 策略模型

```json
{
  "strategy_id": "strategy-001",
  "version": "v1",

  "strategy_type": "SEARCH_POLICY",

  "applicability": {
    "program_type": "cpp_service",
    "problem_category": "CPU"
  },

  "workflow": [
    "CPU_PROFILE",
    "HOTSPOT_ANALYSIS",
    "HYPOTHESIS_GENERATION",
    "SOURCE_PATCH",
    "BENCHMARK"
  ],

  "budget": {
    "max_candidates": 20,
    "max_experiments": 50
  },

  "evaluation": {
    "success_rate": 0.65,
    "average_improvement": 0.12,
    "average_cost": 10
  }
}
```

## 8.3 策略学习

可以采用：

- Multi-Armed Bandit。
- Bayesian Optimization。
- Reinforcement Learning。
- Historical Success Rate。
- Contextual Ranking。

建议第一阶段先使用历史成功率和上下文特征进行策略排序，不要一开始就使用复杂强化学习。

---

# 9. 存储架构与技术选型

## 9.1 不建议使用单一数据库

不同数据类型具有不同访问模式。

建议：

| 数据类型 | 推荐存储 | 原因 |
|---|---|---|
| 程序元数据 | PostgreSQL | 事务和关系 |
| 实验元数据 | PostgreSQL | 状态管理 |
| 参数和配置 | PostgreSQL / JSONB | 结构化与扩展 |
| 性能指标 | ClickHouse | 大规模分析 |
| 原始 Profile | S3 / RustFS | 大文件存储 |
| 源码 Patch | Git / S3 | 版本和内容管理 |
| 向量索引 | pgvector 或专用向量引擎 | 语义检索 |
| 图关系 | Neo4j 或关系数据库 | 复杂关系查询 |
| 消息事件 | NATS JetStream | 异步处理 |

第一阶段建议：
- PostgreSQL。
- ClickHouse。
- RustFS / S3。
- pgvector。

先不要急于引入独立图数据库。

当程序、函数、调用关系、优化模式之间的关联查询复杂度明显增加时，再评估 Neo4j 或其他图数据库。

## 9.2 PostgreSQL

保存：
- Program。
- Program Version。
- Component。
- Function。
- Parameter。
- Candidate。
- Optimization Pattern。
- Experiment Knowledge。
- Strategy。
- Knowledge Metadata。

## 9.3 ClickHouse

保存：
- CPU Metrics。
- Memory Metrics。
- Latency。
- Throughput。
- IO Metrics。
- Profile Aggregation。
- Experiment Time Series。

适合执行：

```sql
SELECT
    program_id,
    candidate_id,
    quantile(0.99)(cpu_usage) AS p99_cpu,
    max(memory_rss) AS peak_memory
FROM experiment_metrics
WHERE experiment_id = 'exp-001'
GROUP BY program_id, candidate_id;
```

实际表结构需要根据采集频率、基数和查询模式设计。

## 9.4 RustFS / S3

保存：
- CPU Profile。
- Heap Profile。
- Flame Graph。
- Trace。
- Patch。
- Binary。
- Build Log。
- Test Report。
- Benchmark Raw Data。
- Dataset Snapshot。

建议对象路径：

```text
/rsi/
  /programs/
    /program-id/
      /versions/
        /version-id/
          /source/
          /build/
  /experiments/
    /experiment-id/
      /logs/
      /profiles/
      /metrics/
      /benchmark/
      /artifacts/
  /knowledge/
    /patterns/
    /patches/
    /reports/
```

---

# 10. 知识检索引擎

## 10.1 为什么需要混合检索

假设当前遇到一个问题：

“C++ 程序在 Compaction 过程中 CPU 使用率较高，Profile 显示大量内存分配。”

可能需要检索：

1. 相似的 CPU Profile。
2. 类似的内存分配问题。
3. 过去成功的对象复用 Patch。
4. StarRocks 的相关函数。
5. 其他 C++ 项目中的类似优化。
6. 历史优化失败案例。

单纯向量检索可能找到语义相似但技术上不适用的内容。

因此需要多路召回。

## 10.2 混合检索流程

```text
             Query
               |
         Query Analyzer
               |
       +-------+-------+
       |       |       |
     SQL    Vector   Graph
   Retrieval Search Retrieval
       |       |       |
       +-------+-------+
               |
          Rank Fusion
               |
         Applicability
           Filtering
               |
        Evidence Scoring
               |
          Final Ranking
               |
          RSI Context
```

## 10.3 检索维度

建议支持：

- 关键词检索。
- 语义检索。
- 程序版本检索。
- 语言检索。
- 问题分类检索。
- 优化模式检索。
- 实验结果检索。
- 函数关系检索。
- Patch 相似性检索。

## 10.4 检索评分

可以使用：

\[
Score =
w_1 S_{semantic}
+w_2 S_{program}
+w_3 S_{version}
+w_4 S_{environment}
+w_5 S_{evidence}
+w_6 S_{applicability}
\]

其中：
- Semantic：问题语义相似度。
- Program：程序或组件相似度。
- Version：版本兼容程度。
- Environment：运行环境相似度。
- Evidence：历史实验可信度。
- Applicability：优化方案适用条件。

权重应根据历史任务验证，不建议固定使用 LLM 自己判断的相似度。

## 10.5 检索结果必须携带证据

返回给 RSI Core 的内容应该包含：

```json
{
  "knowledge_id": "pattern-001",

  "summary": "Object reuse can reduce allocation overhead.",

  "confidence_level": "K4",

  "applicability": {
    "language": "cpp",
    "problem": "CPU_ALLOCATION"
  },

  "evidence": {
    "experiment_ids": [
      "exp-001"
    ],
    "validated_versions": [
      "4.0.11"
    ]
  },

  "limitations": [
    "May increase memory retention",
    "Requires lifecycle validation"
  ]
}
```

RSI Agent 必须知道：
- 这是事实还是假设。
- 证据来自哪里。
- 适用于哪些版本。
- 有哪些风险。
- 是否经过实验验证。

---

# 11. 知识抽取与自动沉淀

## 11.1 知识生产流程

每次实验完成后，触发 Knowledge Pipeline。

```text
Experiment Completed
        |
        v
Artifact Collection
        |
        v
Evidence Extraction
        |
        v
Performance Analysis
        |
        v
Hypothesis Extraction
        |
        v
Optimization Result Analysis
        |
        v
Knowledge Candidate Generation
        |
        v
Evidence Validation
        |
        v
Knowledge Review
        |
        v
Knowledge Publication
```

## 11.2 不同 Agent 的职责

### Evidence Extractor

负责：
- 解析 Profile。
- 提取热点函数。
- 提取性能指标。
- 识别异常。
- 提取 Patch 差异。

### Knowledge Synthesizer

负责：
- 归纳优化方法。
- 提取适用条件。
- 归纳失败原因。
- 形成知识候选。

### Knowledge Validator

负责：
- 检查知识是否有实验依据。
- 检查适用条件是否准确。
- 检查结论是否被过度泛化。
- 检查版本兼容性。

### Knowledge Publisher

负责：
- 发布知识。
- 更新索引。
- 建立关系。
- 记录知识版本。

## 11.3 自动发布与人工审核

建议采用分级机制。

| 知识类型 | 发布策略 |
|---|---|
| 原始指标 | 自动保存 |
| 结构化事实 | 自动生成，校验后发布 |
| 优化假设 | 自动保存为候选 |
| 单项目验证模式 | 自动发布到项目范围 |
| 跨项目通用模式 | 需要更高证据等级 |
| 生产级优化建议 | 需要审核 |

不能允许 Agent 将未经验证的假设直接发布成全局通用知识。

---

# 12. 跨语言知识迁移

这是通用 RSI 平台区别于普通自动调优工具的重要能力。

## 12.1 知识迁移的基本思想

性能问题的底层原因往往与语言无关，但实现方式与语言相关。

例如：

通用问题：

高频对象分配。

在不同语言中的表现：

| 语言 | 对应机制 |
|---|---|
| Go | GC、逃逸分析、sync.Pool |
| C++ | malloc、allocator、对象池 |
| Java | JVM Heap、TLAB、GC |
| Python | PyObject、引用计数、内存分配器 |
| Rust | Ownership、Allocator、Vec 复用 |

RSI 可以迁移的是：

“高频短生命周期对象分配可能产生 CPU 和内存开销。”

不能直接迁移的是：

“在 C++ 中使用某种对象池实现”。

因为不同语言的内存模型和生命周期约束不同。

## 12.2 迁移流程

```text
Historical Pattern
        |
        v
Extract General Principle
        |
        v
Identify Target Language
        |
        v
Map Runtime Mechanism
        |
        v
Generate Language-specific Strategy
        |
        v
Check Applicability
        |
        v
Run Experiment
        |
        v
Update Knowledge
```

## 12.3 迁移可信度

建议将迁移分为：

- Direct Reuse：同语言、同版本、相似环境。
- Adapted Reuse：同语言、不同版本或不同实现。
- Cross-language Transfer：跨语言迁移。
- Conceptual Reference：仅作为分析思路。

跨语言迁移不能直接继承原优化模式的 K4/K5 级别，必须重新验证。

---

# 13. 跨版本知识迁移

## 13.1 版本兼容性模型

每条优化知识需要记录：

- 适用版本。
- 已验证版本。
- 不适用版本。
- 代码位置。
- 参数版本。
- 依赖条件。
- 失效条件。

## 13.2 版本迁移检查

例如：

历史知识在 StarRocks 4.0.11 中有效。

当前目标是 StarRocks 4.1。

RSI 应先检查：

1. 相关函数是否存在。
2. 函数签名是否变化。
3. 调用关系是否变化。
4. 相关参数是否存在。
5. 底层执行机制是否变化。
6. 原 Patch 是否仍然适用。

只有通过静态兼容性检查后，才能生成新候选。

## 13.3 知识失效管理

知识不是永久有效的。

例如：
- 新版本重构了代码。
- 某参数被废弃。
- 原有问题已经修复。
- 新版本改变了运行时行为。

建议知识状态：

```text
ACTIVE
DEPRECATED
SUPERSEDED
INCOMPATIBLE
NEEDS_REVALIDATION
```

知识失效后不能直接删除，应保留历史记录。

---

# 14. Knowledge Graph 设计

## 14.1 为什么需要知识图谱

随着平台积累越来越多的项目、函数、参数、优化方案和实验，关系查询会越来越重要。

例如：

“找到所有在 C++ 项目中，由对象分配导致 CPU 上升，并且通过对象复用得到验证的优化案例。”

这不是简单的文档搜索，而是一个关系查询问题。

## 14.2 核心节点

建议包括：

- Program。
- ProgramVersion。
- Component。
- Module。
- Function。
- Parameter。
- PerformanceIssue。
- OptimizationHypothesis。
- OptimizationPattern。
- Candidate。
- Experiment。
- Artifact。
- Strategy。

## 14.3 核心关系

```text
Program -HAS_VERSION-> ProgramVersion

ProgramVersion -CONTAINS-> Component

Component -CONTAINS-> Function

Function -CALLS-> Function

Function -HAS_ISSUE-> PerformanceIssue

PerformanceIssue -SUGGESTS-> OptimizationHypothesis

OptimizationHypothesis -USES-> OptimizationPattern

OptimizationPattern -VALIDATED_BY-> Experiment

Experiment -PRODUCES-> Artifact

Candidate -MODIFIES-> Function

Candidate -EVALUATED_BY-> Experiment
```

## 14.4 图查询示例

伪 Cypher：

```cypher
MATCH
  (issue:PerformanceIssue)-[:SUGGESTS]->(hypothesis:OptimizationHypothesis)
  -[:USES]->(pattern:OptimizationPattern)
  -[:VALIDATED_BY]->(experiment:Experiment)

WHERE
  issue.category = "CPU_ALLOCATION"
  AND pattern.language = "cpp"
  AND experiment.result = "SUCCESS"

RETURN
  pattern,
  experiment
ORDER BY
  experiment.improvement DESC
```

这里查询的是已经被实验验证的优化模式，而不是单纯语义相似的文档。

---

# 15. Knowledge API 设计

建议提供统一知识服务。

## 15.1 Program Knowledge

```http
POST /api/v1/knowledge/programs
GET  /api/v1/knowledge/programs/{program_id}
GET  /api/v1/knowledge/programs/{program_id}/versions
GET  /api/v1/knowledge/programs/{program_id}/functions
```

## 15.2 Performance Knowledge

```http
POST /api/v1/knowledge/performance/observations
GET  /api/v1/knowledge/performance/search
GET  /api/v1/knowledge/performance/{observation_id}
```

## 15.3 Optimization Knowledge

```http
POST /api/v1/knowledge/patterns
GET  /api/v1/knowledge/patterns
GET  /api/v1/knowledge/patterns/{pattern_id}
POST /api/v1/knowledge/patterns/{pattern_id}/validate
```

## 15.4 Experiment Knowledge

```http
POST /api/v1/knowledge/experiments
GET  /api/v1/knowledge/experiments/{experiment_id}
GET  /api/v1/knowledge/experiments/search
```

## 15.5 Retrieval API

```http
POST /api/v1/knowledge/retrieve
```

请求示例：

```json
{
  "query": {
    "problem": "High CPU caused by memory allocation",
    "language": "cpp",
    "domain": "database"
  },

  "filters": {
    "minimum_knowledge_level": "K3",
    "status": "ACTIVE"
  },

  "limit": 10
}
```

返回：
- 相关知识。
- 适用条件。
- 证据。
- 风险。
- 历史实验。
- 版本兼容性。
- 置信度。

---

# 16. 与 RSI Core 的协作

Knowledge Plane 不能只是一个独立的资料库。

它必须进入 RSI 的每个关键决策环节。

## 16.1 Planner 阶段

Planner 查询：
- 相似程序的历史优化记录。
- 相似性能问题。
- 历史优化成功率。
- 历史实验成本。

用于确定优化优先级。

## 16.2 Analyst 阶段

Analyst 查询：
- 类似热点函数。
- 相同调用模式。
- 历史性能瓶颈。
- 已验证优化模式。

用于加快根因分析。

## 16.3 Hypothesis 阶段

Hypothesis Agent 查询：
- 类似问题的成功假设。
- 失败假设。
- 适用条件。
- 风险。

用于生成更高质量的优化假设。

## 16.4 Optimizer 阶段

Optimizer 查询：
- 历史 Patch。
- 参数调优经验。
- 源码修改模式。
- 语言特定实现。

用于生成候选。

## 16.5 Evaluator 阶段

Evaluator 查询：
- 历史性能分布。
- 类似候选的副作用。
- 已知回归模式。
- 统计基线。

但历史经验不能替代当前实验结果。

## 16.6 Meta-Optimizer 阶段

Meta-Optimizer 查询：
- 哪种策略成功率最高。
- 哪类任务需要更多实验。
- 哪些假设经常失败。
- 哪些 Agent 工作流成本过高。
- 哪种搜索算法更适合当前问题。

用于改进 RSI 自身策略。

---

# 17. 数据质量与治理

## 17.1 知识来源追踪

所有知识必须可以追溯到来源。

来源可能包括：
- Git Commit。
- Source File。
- Profile Artifact。
- Benchmark Result。
- Experiment ID。
- Adapter Version。
- Environment Version。

禁止只保存结论、不保存证据。

## 17.2 数据隔离

通用平台可能接入多个组织、多个项目。

需要区分：

- Platform Global Knowledge。
- Organization Knowledge。
- Project Knowledge。
- Private Knowledge。

建议默认：
- 项目源码和 Patch 属于项目私有知识。
- 原始 Profile 属于项目私有知识。
- 项目 Benchmark 原始数据属于项目私有知识。
- 经过脱敏、抽象且获得授权的通用优化模式，可以进入组织或平台级知识库。

不能因为多个项目接入同一个 RSI 平台，就默认允许跨项目共享源码或实验原始数据。

## 17.3 知识污染防护

需要防止：
- 错误结论被重复传播。
- AI 生成的错误代码成为知识。
- 过时参数继续被推荐。
- 不同环境的 Benchmark 被混合比较。
- 低质量实验污染全局知识。

建议每条知识具备：
- Source Evidence。
- Validation Status。
- Confidence Level。
- Version Scope。
- Owner。
- Review Status。
- Expiration / Revalidation Policy。

## 17.4 知识版本管理

知识更新不能直接覆盖历史版本。

例如：

```text
Pattern V1
   |
New Evidence
   |
Pattern V2
   |
Revalidation
   |
Active V2
```

保留知识演进记录，确保历史实验引用的知识版本始终可追溯。

---

# 18. 学习引擎设计

## 18.1 Learning Engine 的定位

Learning Engine 不直接修改目标程序。

它负责从历史实验中提取规律，并反馈给 RSI Core。

核心任务：

1. 识别高成功率优化模式。
2. 识别无效搜索方向。
3. 估计候选收益。
4. 估计实验成本。
5. 优化实验预算。
6. 优化 Agent 工作流。
7. 发现跨项目可迁移知识。

## 18.2 第一阶段：基于规则的学习

先实现：

- 历史成功率统计。
- 失败原因分类。
- 相似任务检索。
- 优化模式排序。
- 实验成本统计。
- 参数敏感度统计。

例如：

```text
Problem Category:
CPU Allocation

Historical Results:
Total Experiments: 100
Successful: 60
Failed: 25
No Improvement: 15

Recommended:
Object Reuse
Batch Allocation
Buffer Reuse
```

这里的统计应按相似任务上下文分组，不能把不同语言、不同程序和不同工作负载的结果简单混合。

## 18.3 第二阶段：机器学习

可以引入：

- Candidate Success Predictor。
- Performance Improvement Predictor。
- Experiment Cost Predictor。
- Parameter Sensitivity Model。
- Search Strategy Ranker。

例如：

输入：

```text
Program Type
Language
Problem Category
Current CPU Profile
Candidate Type
Historical Features
```

输出：

```text
P(candidate feasible)
Expected CPU Improvement
Expected Memory Impact
Expected Experiment Cost
```

模型的预测结果只用于排序和预算分配，不得替代正确性测试和实际 Benchmark。

## 18.4 第三阶段：强化学习

当实验数据足够多时，可以探索强化学习。

将优化过程抽象为：

- State：程序状态、性能指标、当前候选和历史实验。
- Action：选择参数、优化模式、搜索算法或下一步实验。
- Reward：性能收益、正确性、约束满足、成本和风险的综合评价。

需要特别注意：Reward 不能简单定义为 CPU 下降比例。

否则模型可能通过牺牲吞吐量或业务正确性获得虚假的高奖励。

推荐先采用离线学习和历史实验回放，再考虑在线策略探索。

---

# 19. Knowledge Plane 研发实施路线

## Phase 1：基础知识沉淀

实现：
- Program Knowledge。
- Experiment Knowledge。
- Optimization Pattern。
- Knowledge Metadata。
- PostgreSQL。
- RustFS。
- 基础检索 API。

目标：所有实验结束后都有结构化记录。

## Phase 2：混合检索

增加：
- pgvector。
- 关键词检索。
- 语义检索。
- 版本过滤。
- 证据评分。
- 相似实验检索。

目标：RSI Agent 能够在任务开始前查询历史经验。

## Phase 3：知识图谱

增加：
- Program / Function / Parameter 关系。
- Performance Issue 关系。
- Optimization Pattern 关系。
- Experiment Evidence 关系。
- 图查询。

目标：实现跨程序和跨版本的关系推理。

## Phase 4：自动学习

增加：
- Knowledge Extractor。
- Knowledge Validator。
- Pattern Mining。
- Candidate Success Predictor。
- Experiment Cost Predictor。

目标：RSI 能够从历史实验中学习优化策略。

## Phase 5：递归自我改进

增加：
- Strategy Learning。
- Search Policy Optimization。
- Agent Workflow Optimization。
- Offline Replay。
- Shadow Evaluation。
- Strategy Version Promotion。

目标：RSI 能够持续优化自身的优化能力。

---

# 20. 最终设计结论

Knowledge & Data Plane 是 RSI 从自动化调优工具发展为持续学习系统的关键。

它需要完成三个层次的能力建设：

**第一层：记录经验。**

把每次实验的源码、配置、环境、Profile、Benchmark 和结果保存下来。

**第二层：形成知识。**

从实验中抽取性能问题、根因、优化模式、适用条件和失败经验。

**第三层：利用知识。**

让 RSI Core 在规划、分析、假设生成、候选排序和实验调度过程中使用这些知识。

建议第一阶段不要急于建设复杂知识图谱或强化学习系统。

先将 PostgreSQL、ClickHouse、RustFS 和 pgvector 组合起来，建立完整的证据链和知识版本体系。

等积累了足够多的真实优化实验，再逐步增加图关系推理、预测模型和强化学习。

最终目标不是让 RSI 拥有一个越来越大的知识库，而是让它在面对新的程序和新的性能问题时，能够利用历史证据减少无效尝试，提高优化成功率，并且知道自己为什么做出某个优化决策。