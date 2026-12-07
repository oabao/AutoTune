 # RSI 通用程序自动调优平台 V1.9
## Benchmark & Evaluation Engine：基准测试、实验可信度与统计评价引擎设计

**文档定位：** 建立通用程序自动调优平台的实验测量与评价体系，解决 Benchmark 环境控制、性能指标采集、实验噪声识别、统计显著性、多目标评价、实验结果可信度和优化收益确认问题。

---

# 1. 设计目标

## 1.1 为什么需要独立的 Benchmark & Evaluation Engine

RSI 平台的优化过程是：

```text
发现问题
   |
   v
生成优化假设
   |
   v
修改参数或源码
   |
   v
执行实验
   |
   v
测量性能
   |
   v
判断是否改善
   |
   v
决定是否保留
```

其中最容易出错的是测量和判断。

假设某个 Candidate 的实验结果如下：

| 指标 | Baseline | Candidate |
|---|---:|---:|
| CPU | 100 | 95 |
| Memory | 12 GB | 11.5 GB |
| Throughput | 10000 | 10200 |
| P99 | 20 ms | 19 ms |

表面看，Candidate 的 CPU 降低了 5%。

但如果实验过程中：

- Baseline 恰好遇到其他进程抢占 CPU。
- Candidate 使用了已经预热的 Page Cache。
- Candidate 的数据量比 Baseline 少。
- Baseline 的后台 Compaction 正在运行。
- Candidate 的请求负载发生了变化。

那么这 5% 可能并不是真实收益。

因此，平台不能只比较两次实验的最终数字。

必须建立完整的实验可信度体系。

## 1.2 核心目标

Benchmark & Evaluation Engine 负责：

1. 固定实验输入和环境。
2. 建立可复现的 Benchmark。
3. 控制实验顺序和资源干扰。
4. 采集程序和系统指标。
5. 识别异常实验。
6. 估计性能改善的统计置信度。
7. 判断硬约束是否满足。
8. 评价多目标优化效果。
9. 输出可追溯的 Evaluation Result。
10. 将可信实验结果反馈给 Optimization Engine。

## 1.3 设计原则

- Benchmark 必须具有明确的实验契约。
- Baseline 和 Candidate 必须使用相同的工作负载定义。
- 实验环境变化必须可检测。
- 正确性验证优先于性能比较。
- 统计显著性与实际业务意义分开。
- 实验失败和程序性能退化必须分开。
- 低可信度实验不能进入已验证知识。
- 生产环境验证不能由普通 Sandbox Benchmark 替代。

---

# 2. 总体架构

建议将该模块设计成七个逻辑子系统。

```text
                Benchmark & Evaluation Engine
                              |
        +---------------------+---------------------+
        |                     |                     |
        v                     v                     v
 Environment Manager   Benchmark Manager     Metric Manager
        |                     |                     |
        +---------------------+---------------------+
                              |
                              v
                      Experiment Executor
                              |
               +--------------+--------------+
               |              |              |
               v              v              v
          Workload       Resource Monitor   Correctness
          Generator          Agent          Validator
               |              |              |
               +--------------+--------------+
                              |
                              v
                      Result Aggregator
                              |
                              v
                    Statistical Evaluator
                              |
                              v
                    Constraint Evaluator
                              |
                              v
                     Evaluation Result
                              |
                              v
                      RSI Feedback
```

## 2.1 Environment Manager

负责：

- Worker 节点选择。
- CPU 和内存资源预留。
- 操作系统及内核版本检查。
- CPU 型号和频率检查。
- NUMA 拓扑检查。
- 磁盘和网络性能检查。
- 容器和运行时版本记录。
- 环境污染检测。

## 2.2 Benchmark Manager

负责：

- Benchmark Definition。
- Workload Definition。
- Dataset Definition。
- Warmup。
- Measurement Window。
- Repetition Policy。
- Benchmark 版本管理。

## 2.3 Metric Manager

负责统一管理：

- CPU。
- Memory。
- Throughput。
- Latency。
- IO。
- Network。
- GC。
- Lock。
- Correctness。
- Application-specific Metrics。

## 2.4 Experiment Executor

负责实际运行：

- 程序启动。
- Workload 注入。
- 监控启动。
- Benchmark 执行。
- 结果采集。
- 程序停止。
- 环境清理。

## 2.5 Correctness Validator

负责验证：

- 输入是否一致。
- 输出是否正确。
- 消息是否丢失。
- 数据是否损坏。
- 事务语义是否保持。
- 业务逻辑是否变化。

## 2.6 Statistical Evaluator

负责：

- 重复实验分析。
- 异常值识别。
- 置信区间。
- 配对比较。
- 显著性检验。
- Practical Significance。
- 多目标 Pareto Evaluation。

## 2.7 Result Aggregator

将各个实验阶段的结果整合成统一的 Evaluation Result。

---

# 3. Benchmark Contract：统一实验契约

这是整个系统的核心数据结构。

所有 Adapter 必须遵循统一 Benchmark Contract。

## 3.1 Benchmark Definition

建议结构如下：

```json
{
  "benchmark_id": "bench-001",
  "benchmark_version": "1.0.0",

  "program_id": "program-001",

  "workload": {
    "workload_id": "workload-001",
    "workload_hash": "sha256:xxx",
    "duration_seconds": 600,
    "warmup_seconds": 120,
    "concurrency": 64,
    "request_rate": 10000
  },

  "dataset": {
    "dataset_id": "dataset-001",
    "dataset_hash": "sha256:xxx",
    "size": 1000000
  },

  "environment": {
    "cpu_model": "CPU_MODEL",
    "cpu_cores": 32,
    "memory_gb": 128,
    "kernel_version": "KERNEL_VERSION",
    "runtime_version": "RUNTIME_VERSION"
  },

  "measurement": {
    "interval_seconds": 1,
    "repetitions": 10,
    "randomize_order": true
  },

  "metrics": [
    "cpu_seconds",
    "peak_rss",
    "throughput",
    "p50_latency",
    "p99_latency",
    "error_rate"
  ]
}
```

说明：

- `workload_hash` 保证负载定义一致。
- `dataset_hash` 保证数据一致。
- `environment` 用于环境指纹和实验可比性检查。
- `repetitions` 定义重复次数。
- `randomize_order` 控制实验顺序。

实际使用时，环境字段还需要包含 CPU 微架构、频率策略、NUMA、磁盘类型、文件系统、容器限制和网络拓扑等信息。

## 3.2 Benchmark 分层

建议提供三类 Benchmark。

### A. Micro Benchmark

测试单个函数、算子或数据结构。

例如：

- 内存分配。
- 字符串解析。
- 序列化。
- 哈希计算。
- 锁竞争。
- 压缩算法。

用途：定位局部代码改进。

### B. Component Benchmark

测试独立组件。

例如：

- Go HTTP Server。
- Pulsar Broker。
- StarRocks BE Compaction。
- Redis 命令执行。
- Java GC。

用途：验证组件级优化。

### C. System Benchmark

测试完整程序或分布式集群。

例如：

- Pulsar Publish / Consume。
- StarRocks 导入与查询混合负载。
- 多服务数据处理链路。
- 完整业务请求流程。

用途：判断优化是否具有系统级收益。

三种 Benchmark 的结果不能不加区分地混合。

Micro Benchmark 的收益不代表 System Benchmark 一定有收益。

---

# 4. Environment Fingerprint：环境指纹

实验可比性首先依赖环境一致性。

## 4.1 环境指纹组成

建议建立 Environment Fingerprint：

```json
{
  "environment_id": "env-001",

  "hardware": {
    "cpu_model": "Intel Xeon",
    "cpu_microarchitecture": "unknown",
    "physical_cores": 32,
    "logical_cores": 64,
    "memory_gb": 256,
    "numa_nodes": 2
  },

  "os": {
    "distribution": "Linux",
    "kernel": "6.x",
    "architecture": "x86_64"
  },

  "runtime": {
    "container_runtime": "containerd",
    "runtime_version": "1.x"
  },

  "storage": {
    "device_type": "NVMe",
    "filesystem": "xfs"
  },

  "network": {
    "bandwidth_mbps": 25000
  },

  "resource_policy": {
    "cpu_quota": 16,
    "memory_limit_gb": 64,
    "cpu_pinning": true
  }
}
```

这些版本号仅作为结构示例，不代表固定部署要求。

## 4.2 环境一致性分级

建议分为：

| 等级 | 名称 | 要求 | 用途 |
|---|---|---|---|
| E0 | Best Effort | 记录环境，不保证一致 | 初步探索 |
| E1 | Controlled | 固定资源配额和软件版本 | 常规参数搜索 |
| E2 | Isolated | 独占或强隔离 CPU、内存和 IO | 高精度 Benchmark |
| E3 | Reproducible | 环境镜像、数据集、依赖、负载和执行步骤均可复现 | 最终确认 |

生产级优化候选至少应经过 E2 或满足特定领域的等价隔离条件，并通过独立验证。

## 4.3 CPU 隔离

对于高精度实验，建议：

- CPU Pinning。
- 固定 CPU Set。
- 控制 CPU Quota。
- 记录 CPU Frequency。
- 检查 CPU Throttling。
- 检查宿主机其他进程干扰。
- 记录 NUMA 绑定情况。

特别注意：

CPU Pinning 并不等于完全隔离。

还需要关注：

- SMT 兄弟线程。
- NUMA 跨节点访问。
- 中断处理。
- 内核后台线程。
- CPU Frequency Scaling。
- 宿主机共享资源。

对于要求较高的实验，优先使用专用 Worker 节点池。

## 4.4 Memory 隔离

需要记录：

- RSS。
- PSS。
- Anonymous Memory。
- File-backed Memory。
- Page Cache。
- Swap。
- Cgroup Memory。
- OOM Events。

不应只依赖容器的 Memory Usage 指标判断程序实际内存成本。

## 4.5 磁盘和网络隔离

如果程序存在大量 IO：

- 固定磁盘设备。
- 固定文件系统。
- 固定 Mount 参数。
- 记录 IO Latency。
- 记录 IO Throughput。
- 记录网络带宽。
- 记录丢包和重传。
- 记录网络 RTT。

对于分布式系统，还要固定拓扑、节点角色、数据副本分布和网络路径。

---

# 5. Benchmark 执行生命周期

建议采用明确的执行状态机。

```text
CREATED
   |
   v
ENVIRONMENT_CHECK
   |
   v
RESOURCE_RESERVATION
   |
   v
DATASET_PREPARATION
   |
   v
PROGRAM_BUILD
   |
   v
CORRECTNESS_PRECHECK
   |
   v
WARMUP
   |
   v
MEASUREMENT
   |
   v
CORRECTNESS_POSTCHECK
   |
   v
RESULT_COLLECTION
   |
   v
STATISTICAL_ANALYSIS
   |
   v
COMPLETED
```

异常状态：

```text
FAILED
CANCELLED
TIMEOUT
ENVIRONMENT_INVALID
RESOURCE_UNAVAILABLE
CORRECTNESS_FAILED
MEASUREMENT_INVALID
```

## 5.1 Environment Check

确认：

- Worker 状态正常。
- 资源满足要求。
- 环境指纹符合要求。
- 无明显异常负载。
- 时间同步状态满足领域要求。
- 监控系统正常。

## 5.2 Dataset Preparation

确保：

- Dataset Hash 一致。
- 数据量一致。
- 数据分布一致。
- 数据初始化流程一致。
- 数据恢复状态一致。

对于有状态程序，需要明确是冷启动实验还是热状态实验。

## 5.3 Warmup

预热阶段不计入正式统计。

但不能简单假设固定预热时间适用于所有程序。

建议允许 Adapter 定义预热完成条件，例如：

- JVM JIT 达到稳定状态。
- Go 服务连接池建立完成。
- Cache 命中率趋于稳定。
- Pulsar Broker 完成必要的连接和缓存预热。
- StarRocks BE 进入指定的后台任务状态。

如果系统始终无法稳定，实验应该标记为不稳定，而不是无限延长预热。

## 5.4 Measurement

测量期间记录：

- 时间序列指标。
- 请求量。
- CPU。
- Memory。
- IO。
- Network。
- 应用级指标。
- 系统级干扰指标。

所有指标必须具有统一时间戳基准。

## 5.5 Correctness Postcheck

性能测量完成后再次验证正确性。

对于有状态系统，不能因为请求成功率正常就认为数据正确。

例如：

- 数据库需要验证记录数、校验和和事务结果。
- 消息系统需要验证消息数量、内容和 ACK 语义。
- 数据处理系统需要验证输出数据集。
- HTTP 服务需要验证响应内容及业务语义。

---

# 6. 指标采集体系

## 6.1 通用指标

建议建立统一 Metric Registry。

| 类别 | 指标 |
|---|---|
| CPU | CPU Seconds、CPU Usage、CPU Peak |
| Memory | RSS、PSS、Peak RSS、Allocation |
| Throughput | Requests/s、Messages/s、Rows/s |
| Latency | P50、P90、P95、P99、P999 |
| Error | Error Rate、Timeout Rate |
| IO | Read/Write Bytes、IOPS、IO Latency |
| Network | Bandwidth、RTT、Retransmission |
| Runtime | GC、Thread、Context Switch |
| Correctness | Lost Data、Duplicate Data、Checksum |

## 6.2 CPU 指标

推荐重点使用：

\[
CPUCost=
\frac{CPUSeconds}{CompletedWorkUnits}
\]

例如：

- CPU-seconds / 100 万条消息。
- CPU-seconds / 100 万行数据。
- CPU-seconds / 100 万次请求。

这样可以避免单纯比较 CPU 利用率造成误判。

CPU Usage 下降并不一定意味着效率提升。

可能只是吞吐下降。

## 6.3 Memory 指标

至少采集：

- Peak RSS。
- Steady-state RSS。
- P95 RSS。
- Allocation Rate。
- GC Heap。
- Page Cache。

对于长时间运行的服务，不能只看测试结束时的内存值。

## 6.4 Latency 指标

延迟应在请求侧测量。

推荐使用 HDR Histogram 或其他能够保留延迟分布的统计工具。

不要只对每秒 P99 求平均，直接将结果称为全局 P99。

正确做法是：

- 在明确的统计窗口内记录延迟分布。
- 使用直方图合并或原始观测值计算整体分位数。
- 对不同请求类型分别统计。
- 保留时间序列，识别尾延迟恶化。

## 6.5 分布式指标

分布式系统需要同时采集：

- Cluster Total。
- Node Level。
- Component Level。
- Request Level。

例如：

```text
Cluster
  |
  +-- Broker-1
  |      |
  |      +-- CPU
  |      +-- Memory
  |      +-- Network
  |
  +-- Broker-2
  |
  +-- BookKeeper-1
  |
  +-- BookKeeper-2
```

只看集群平均 CPU 可能掩盖单节点热点和负载不均。

---

# 7. 实验噪声与污染识别

这是整个 Engine 中非常重要的一部分。

## 7.1 常见噪声来源

| 来源 | 可能造成的误判 |
|---|---|
| CPU 调频 | CPU 时间和延迟波动 |
| 宿主机抢占 | CPU 增加 |
| NUMA 变化 | 内存访问成本变化 |
| Page Cache | IO 性能变化 |
| JVM JIT | 前后实验性能差异 |
| GC | 延迟和 CPU 波动 |
| 后台 Compaction | CPU 和 IO 波动 |
| 网络抖动 | 吞吐和延迟变化 |
| 数据分布变化 | 查询性能变化 |
| 缓存状态 | CPU 和 IO 变化 |

## 7.2 环境污染检测

建议为每次实验计算：

```json
{
  "environment_quality": {
    "cpu_steal": 0.1,
    "cpu_throttled": false,
    "host_load_abnormal": false,
    "memory_pressure": false,
    "disk_latency_abnormal": false,
    "network_loss_abnormal": false,
    "clock_sync_healthy": true
  }
}
```

如果环境污染超过阈值，实验不能直接进入性能评价。

## 7.3 实验分类

每次 Experiment 最终应该得到以下分类之一：

| 分类 | 含义 |
|---|---|
| VALID | 实验有效 |
| INVALID_ENVIRONMENT | 环境异常 |
| INVALID_WORKLOAD | 工作负载不一致 |
| INVALID_DATASET | 数据集不一致 |
| INVALID_CORRECTNESS | 正确性失败 |
| INVALID_MEASUREMENT | 指标采集异常 |
| PROGRAM_FAILURE | 程序执行失败 |
| PERFORMANCE_REGRESSION | 性能退化 |

必须区分实验基础设施失败与程序本身失败。

否则 Optimization Engine 会学习到错误信息。

---

# 8. 重复实验与统计评价

## 8.1 为什么不能只跑一次

假设 Baseline 和 Candidate 各运行一次：

Baseline CPU = 100。

Candidate CPU = 96。

表面改善：

\[
Improvement=\frac{100-96}{100}=4\%
\]

但如果实验噪声标准差为 5%，这 4% 并不一定可信。

因此需要重复实验。

## 8.2 重复次数

不建议所有任务固定运行 10 次。

可以采用：

- 初步探索：少量重复。
- 候选筛选：中等重复。
- 最终确认：依据统计功效确定重复数。

例如：

| 阶段 | 重复次数建议 |
|---|---:|
| 初步探索 | 2～3 |
| 候选筛选 | 5～10 |
| 最终确认 | 依据功效分析确定 |

这些是初始工程配置，不是统计学保证。

如果测量噪声很高，可能需要更多重复。

如果任务运行成本很高，则需要通过实验设计提高每次实验的信息量。

## 8.3 配对实验

推荐尽可能采用配对实验。

例如：

```text
Pair 1:
Baseline -> Candidate

Pair 2:
Candidate -> Baseline

Pair 3:
Baseline -> Candidate

Pair 4:
Candidate -> Baseline
```

实验顺序随机化，避免时间趋势造成偏差。

配对比较的核心是：

尽量让 Baseline 和 Candidate 在相近环境条件下运行。

对于状态敏感的系统，配对实验还必须保证状态可比。

## 8.4 A/B/A 实验

在环境存在漂移时，可以采用：

```text
A1: Baseline
B : Candidate
A2: Baseline
```

如果 A1 和 A2 差异过大，说明实验期间可能发生了环境变化。

此时不能简单将 B 与 A1 比较。

可以使用相邻 Baseline 估计趋势，但必须明确这种估计依赖环境漂移模型；如果漂移无法合理建模，应将实验标记为 Inconclusive。

## 8.5 中位数和 MAD

对于有异常值的性能数据，建议使用中位数。

MAD 定义：

\[
MAD=median(|x_i-median(x)|)
\]

相比均值和标准差，中位数与 MAD 对极端值更加稳健。

但不能简单删除所有极端数据。

异常值必须有可解释的实验原因，例如：

- Worker 被抢占。
- Benchmark 工具异常。
- 磁盘发生故障。
- 网络短暂中断。

如果无法证明是实验无效，应该保留数据，并通过稳健统计方法处理。

---

# 9. 置信区间和统计显著性

## 9.1 改善率

对于越低越好的指标：

\[
Improvement=
\frac{Baseline-Candidate}{Baseline}
\]

例如 CPU：

Baseline = 100。

Candidate = 95。

则改善率为：

\[
5\%
\]

但最终不能只输出这个数字。

## 9.2 Bootstrap Confidence Interval

建议使用 Bootstrap 估计改善率置信区间。

流程：

1. 收集 Baseline 重复实验样本。
2. 收集 Candidate 重复实验样本。
3. 按实验设计进行配对重采样。
4. 计算每次重采样的改善率。
5. 重复足够次数。
6. 计算置信区间。

如果采用配对设计，必须按 Pair 整体重采样，而不是将两组数据分别独立重采样。

## 9.3 统计显著性与实际意义

假设：

CPU 改善 0.2%。

即使样本数量很大，也可能达到统计显著。

但这个改善可能不值得部署。

因此需要两个判断：

**统计显著性：** 是否有证据表明改善不是随机噪声。

**实际意义：** 改善幅度是否超过业务要求的最小阈值。

例如：

```text
Statistical Confidence:
95% Confidence Interval

Practical Improvement Threshold:
2%

Observed Improvement:
4%

Decision:
Potentially Validated
```

这里的 2% 是示例阈值，实际应按任务定义。

## 9.4 Sequential Testing

RSI 搜索过程中会不断查看实验结果。

如果每轮都使用普通的 95% 显著性检验，反复尝试后会增加假阳性概率。

建议使用：

- 预先定义的固定样本量检验。
- Alpha Spending。
- Confidence Sequences。
- 经过校正的序贯检验方法。

初期建议优先采用固定样本量和预注册停止规则。

后续再引入序贯检验，避免过早停止和重复查看结果造成统计偏差。

## 9.5 统计结果等级

建议定义：

| 等级 | 含义 |
|---|---|
| CONFIRMED | 统计证据充分，达到实际改善阈值 |
| LIKELY | 有改善趋势，但证据仍有限 |
| INCONCLUSIVE | 当前数据无法判断 |
| NO_IMPROVEMENT | 没有达到改善要求 |
| REGRESSION | 指标显著恶化 |

不能将 LIKELY 当成 CONFIRMED。

---

# 10. 多目标 Evaluation

Optimization Engine 使用 CPU 和 Memory 作为主要优化目标。

Evaluator 需要判断 Candidate 是否位于 Pareto Front。

## 10.1 Pareto Dominance

假设两个 Candidate：

| Candidate | CPU | Memory |
|---|---:|---:|
| A | 90 | 12 |
| B | 95 | 10 |
| C | 110 | 15 |

A 和 B 可能各有优势。

C 被 A 支配。

## 10.2 Pareto Front

平台需要保留所有非支配 Candidate。

```text
Memory
  ^
  |
  |   C
  |
  |        B
  |
  |              A
  |
  +--------------------> CPU
```

图中只是示意，不代表坐标比例。

## 10.3 约束优先

必须先进行硬约束判断。

例如：

| Candidate | CPU | Memory | P99 | Correctness |
|---|---:|---:|---:|---|
| A | 90 | 12 | 合格 | TRUE |
| B | 80 | 10 | 超标 | TRUE |
| C | 95 | 9 | 合格 | FALSE |

B 和 C 即使 CPU 或 Memory 更好，也不能作为合格优化候选。

## 10.4 最终评价

建议输出：

- Constraint Status。
- Objective Values。
- Pareto Rank。
- Confidence Interval。
- Practical Improvement。
- Experiment Confidence。
- Risk Level。
- Recommended Candidate。

推荐候选的选择依据必须显式化。

例如：

用户更关注 CPU 峰值，则可以从 Pareto Front 中优先选择 CPU Peak 更低且查询 P99 有充分余量的候选。

---

# 11. Correctness Evaluation

性能优化必须建立正确性验证体系。

## 11.1 Correctness Contract

建议将正确性分成四层。

### Level 1：Build Correctness

- 编译通过。
- 依赖完整。
- 二进制生成成功。

### Level 2：Functional Correctness

- 单元测试。
- 集成测试。
- API 行为。
- 输出结果。

### Level 3：Data Correctness

- 数据记录数。
- 校验和。
- 消息数量。
- 数据完整性。
- 事务一致性。

### Level 4：Semantic Correctness

- 业务语义。
- 持久化语义。
- 顺序语义。
- 故障恢复。
- 并发一致性。

对于数据库和消息系统，Level 4 尤其重要。

## 11.2 Correctness Contract 示例

```json
{
  "correctness_contract_id": "cc-001",

  "checks": [
    {
      "name": "record_count",
      "type": "EXACT_EQUAL"
    },
    {
      "name": "checksum",
      "type": "CHECKSUM_EQUAL"
    },
    {
      "name": "error_rate",
      "type": "MAXIMUM",
      "value": 0.001
    }
  ],

  "semantic_requirements": [
    "NO_DATA_LOSS",
    "NO_UNAUTHORIZED_DATA_DROP"
  ]
}
```

不同程序需要不同的正确性 Contract。

不能用统一的 HTTP 200 成功率代替所有程序的正确性判断。

---

# 12. Pulsar Benchmark 设计

Pulsar 是一个分布式消息系统。

其 Benchmark 不能只测试 Broker CPU。

必须同时关注消息生产、消费、持久化和集群状态。

## 12.1 Workload 维度

需要固定：

- 消息大小。
- Topic 数量。
- Partition 数量。
- Producer 数量。
- Consumer 数量。
- Subscription 类型。
- 消息发送速率。
- ACK 策略。
- Batch 策略。
- 副本策略。
- 存储配置。

## 12.2 测试场景

| 场景 | 主要目标 |
|---|---|
| Publish Only | 生产性能 |
| Consume Only | 消费性能 |
| Publish + Consume | 混合负载 |
| High Partition | 分区扩展性 |
| Small Message | 高频消息处理 |
| Large Message | 大消息处理 |
| Backlog | 积压处理 |
| Recovery | 故障恢复能力 |

## 12.3 核心指标

- Messages/s。
- CPU-seconds / Million Messages。
- P99 Publish Latency。
- P99 Consume Latency。
- Broker Memory。
- BookKeeper IO。
- Network Throughput。
- Backlog。
- Replication Lag。
- Message Loss。
- Duplicate Delivery。

## 12.4 正确性验证

必须验证：

- 消息没有丢失。
- 持久化语义符合配置。
- ACK 语义不变。
- 顺序语义符合测试要求。
- 复制状态正常。
- 故障恢复行为符合预期。

不能通过减少持久化、降低副本数或改变 ACK 语义制造性能收益。

---

# 13. StarRocks Benchmark 设计

StarRocks Benchmark 需要同时覆盖前台查询和后台 Compaction。

目标是降低 BE CPU 峰值，并减少 Compaction 对查询的干扰。

## 13.1 Workload 固定项

需要固定：

- 表结构。
- 数据量。
- 数据分布。
- 分区。
- Tablet 分布。
- 导入速率。
- 查询 SQL。
- 查询并发。
- 数据更新模式。
- Compaction 初始状态。

特别注意：每轮实验必须确保 Compaction 初始 backlog 和相关 Tablet 状态具有可比性。

## 13.2 测试场景

| 场景 | 目的 |
|---|---|
| Compaction Only | 测量后台任务资源消耗 |
| Query Only | 获取查询基线 |
| Load + Compaction | 测量导入影响 |
| Query + Compaction | 测量查询干扰 |
| Load + Query + Compaction | 真实混合负载 |
| Long Running | 观察长期稳定性 |

## 13.3 核心指标

| 指标 | 目的 |
|---|---|
| BE CPU Peak | CPU 峰值 |
| Compaction CPU Seconds | 后台任务 CPU 成本 |
| Query P99 | 查询干扰 |
| Query Throughput | 查询能力 |
| Compaction Backlog | 积压情况 |
| Compaction Score | 压实状态 |
| Memory Peak | 内存压力 |
| Disk IO | 磁盘干扰 |
| Failed Compaction | 失败情况 |

## 13.4 特殊要求

不能仅以 10 分钟内 CPU 降低作为优化成功。

如果 Compaction backlog 持续增加，可能只是把工作推迟到了未来。

建议设置：

- 稳态观察窗口。
- Backlog 变化率。
- Compaction 完成量。
- 磁盘空间增长。
- 长期查询性能。

只有在负载和后台任务状态都具有可比性时，才可以进行最终评价。

## 13.5 数据快照和环境重置

对于 StarRocks，建议优先通过可重复的数据集和集群初始化流程恢复实验状态。

需要注意：

- 不能在后台 Compaction 未完成时简单复制数据目录。
- 不应直接复制正在变化的存储文件作为通用重置方案。
- 必须考虑 FE 元数据、Tablet 元数据和 BE 数据之间的一致性。
- 重置过程应通过受支持的集群管理和数据恢复流程完成。

具体实现由 StarRocks Domain Adapter 负责。

---

# 14. Evaluation Result 统一协议

每次评价必须产生结构化结果。

```json
{
  "evaluation_id": "eval-001",

  "candidate_id": "candidate-001",

  "experiment_validity": {
    "status": "VALID",
    "environment_quality": "E2",
    "workload_consistent": true,
    "dataset_consistent": true
  },

  "correctness": {
    "status": "PASS",
    "checks_passed": 10,
    "checks_failed": 0
  },

  "performance": {
    "cpu": {
      "baseline": 100,
      "candidate": 95,
      "improvement_percent": 5
    },

    "memory": {
      "baseline": 12,
      "candidate": 11.5,
      "improvement_percent": 4.17
    },

    "throughput": {
      "baseline": 10000,
      "candidate": 10200
    },

    "p99_latency": {
      "baseline": 20,
      "candidate": 19
    }
  },

  "statistics": {
    "confidence_level": 0.95,
    "confidence_interval": [3.1, 6.8],
    "practical_threshold": 2,
    "status": "CONFIRMED"
  },

  "constraints": {
    "status": "PASS"
  },

  "pareto": {
    "status": "NON_DOMINATED"
  },

  "final_status": "APPROVED_FOR_FURTHER_VALIDATION"
}
```

注意：以上数值均为协议示例，不是实际测量结果。实际系统必须保存原始样本、统计方法、实验配对关系和统计代码版本，不能只保存最终汇总数字。

---

# 15. 核心 API 设计

## 15.1 Benchmark 管理

```http
POST /api/v1/benchmarks
GET  /api/v1/benchmarks/{benchmark_id}
PUT  /api/v1/benchmarks/{benchmark_id}
```

## 15.2 实验执行

```http
POST /api/v1/benchmark-runs
GET  /api/v1/benchmark-runs/{run_id}
POST /api/v1/benchmark-runs/{run_id}/cancel
```

## 15.3 指标查询

```http
GET /api/v1/benchmark-runs/{run_id}/metrics
GET /api/v1/benchmark-runs/{run_id}/artifacts
```

## 15.4 评价接口

```http
POST /api/v1/evaluations
GET  /api/v1/evaluations/{evaluation_id}
GET  /api/v1/candidates/{candidate_id}/evaluations
```

## 15.5 关键事件

建议使用消息事件：

```text
BenchmarkRequested
EnvironmentReserved
BenchmarkStarted
WarmupCompleted
MeasurementStarted
MeasurementCompleted
CorrectnessCheckCompleted
BenchmarkCompleted
BenchmarkInvalidated
EvaluationCompleted
```

事件至少包含：

- event_id。
- event_version。
- task_id。
- candidate_id。
- experiment_id。
- timestamp。
- payload。

消费者需要支持幂等处理，避免重复事件导致重复评价。

---

# 16. 数据存储设计

建议采用：

| 存储 | 用途 |
|---|---|
| PostgreSQL | Benchmark、Run、Evaluation 元数据 |
| ClickHouse | 高频指标、时间序列、统计结果 |
| RustFS / S3 | 原始日志、Profile、Histogram、Trace、实验产物 |
| Redis | 短期运行状态和缓存 |

## 16.1 核心表

```sql
CREATE TABLE benchmark_definition (
    benchmark_id VARCHAR(64) PRIMARY KEY,
    version VARCHAR(32) NOT NULL,
    workload_hash VARCHAR(128) NOT NULL,
    dataset_hash VARCHAR(128),
    environment_policy JSONB NOT NULL,
    metric_definition JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE benchmark_run (
    run_id VARCHAR(64) PRIMARY KEY,
    benchmark_id VARCHAR(64) NOT NULL,
    candidate_id VARCHAR(64) NOT NULL,
    experiment_id VARCHAR(64) NOT NULL,
    environment_id VARCHAR(64),
    status VARCHAR(32) NOT NULL,
    validity VARCHAR(32),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ
);

CREATE TABLE evaluation_result (
    evaluation_id VARCHAR(64) PRIMARY KEY,
    candidate_id VARCHAR(64) NOT NULL,
    experiment_id VARCHAR(64) NOT NULL,
    correctness_status VARCHAR(32),
    constraint_status VARCHAR(32),
    statistical_status VARCHAR(32),
    final_status VARCHAR(64),
    result JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);
```

高频 Metric 不建议直接全部写入 PostgreSQL。

应由 ClickHouse 存储，并按照 Task、Experiment、Candidate、Metric、Timestamp 建立合理的数据模型。

---

# 17. Benchmark Engine 的故障处理

需要覆盖以下场景：

| 故障 | 处理策略 |
|---|---|
| Worker 宕机 | Lease 失效，实验重新调度 |
| 程序崩溃 | 记录程序失败，采集日志 |
| 指标采集失败 | 标记 Measurement Invalid |
| 数据集校验失败 | 停止实验 |
| 环境污染 | 取消或废弃本次实验 |
| 超时 | 按实验策略终止 |
| 取消任务 | 清理容器和临时资源 |
| 结果重复提交 | 根据 run_id 幂等处理 |
| 监控系统故障 | 不允许生成可信评价 |
| Worker 资源不足 | 重新排队，不当作程序失败 |

需要特别注意：

**实验失败不等于候选失败。**

例如 Worker 被 Kubernetes 驱逐，不应该把 Candidate 标记成性能退化。

---

# 18. Benchmark Engine 的安全设计

因为平台会执行用户程序、AI 生成代码和测试脚本，Benchmark Worker 必须视为不可信执行环境。

建议：

- 默认非特权容器。
- 禁止宿主机敏感目录挂载。
- 限制网络访问。
- 使用短期凭据。
- CPU / Memory / Disk / PID 配额。
- 限制系统调用。
- 实验产物上传进行类型校验。
- 生产环境凭据与实验环境隔离。
- 禁止实验代码访问其他租户数据。
- 高风险任务使用 Firecracker microVM 或等价隔离。

Worker 不应拥有修改生产集群配置的默认权限。

对于生产灰度实验，必须走独立审批和受控执行通道。

---

# 19. Benchmark Engine 自身的测试体系

Benchmark Engine 本身也必须经过测试。

## 19.1 统计算法测试

构造已知分布的数据：

- 正态分布。
- 对数正态分布。
- 重尾分布。
- 存在异常值的数据。
- 配对样本。
- 高噪声样本。

验证：

- 中位数。
- MAD。
- Bootstrap CI。
- 配对比较。
- 显著性判断。
- 序贯检验。

## 19.2 噪声模拟测试

人为注入：

- CPU 抢占。
- 磁盘延迟变化。
- 网络抖动。
- 内存压力。
- 数据分布变化。
- 时钟异常。

检查系统能否识别污染。

## 19.3 评价正确性测试

构造：

1. CPU 明显改善，Memory 恶化。
2. CPU 改善，但 P99 超标。
3. CPU 改善，但正确性失败。
4. CPU 无变化，Memory 改善。
5. 所有指标改善。
6. 所有指标退化。
7. 结果不确定。

确保 Evaluator 按照预定义规则给出正确状态。

---

# 20. 研发实施路线

建议分为五个阶段。

## Phase 1：统一 Benchmark Contract

实现：

- Benchmark Definition。
- Workload Definition。
- Dataset Hash。
- Environment Fingerprint。
- Metric Registry。

验收：一个 Go 程序能够使用统一 Contract 执行完整 Benchmark。

## Phase 2：实验隔离和指标采集

实现：

- Worker 环境检查。
- CPU / Memory 隔离。
- 指标采集。
- 实验产物管理。
- 失败清理。

验收：能够识别环境异常，并区分实验失败和程序失败。

## Phase 3：统计评价

实现：

- 多次重复。
- 随机化顺序。
- 配对实验。
- 中位数和 MAD。
- Bootstrap CI。
- 实际改善阈值。
- 约束评价。

验收：能够判断 1%～5% 改善是否具有足够统计证据，而不是仅比较两次运行结果。

## Phase 4：分布式 Benchmark

实现：

- 多节点资源协调。
- 集群状态重置。
- 分布式指标采集。
- 集群正确性验证。
- 长时间稳态测试。

验收：能够运行 Pulsar 和 StarRocks 的组件级及集群级 Benchmark。

## Phase 5：与 Optimization Engine 集成

实现：

- 自动触发 Benchmark。
- 自动收集评价结果。
- 自动反馈 Search Controller。
- 自动更新 Pareto Front。
- 可信知识入库。

验收：完整执行一次自动调优任务，从候选生成到可信优化结果交付，不需要人工整理实验数据。

---

# 21. 最终设计结论

Benchmark & Evaluation Engine 是 RSI 平台的可信度基础。

它解决的不是简单的性能测试，而是：

1. 如何保证不同 Candidate 之间具有可比性。
2. 如何识别环境变化造成的实验噪声。
3. 如何确定一次改善是否具有统计证据。
4. 如何判断性能收益是否值得实际部署。
5. 如何防止错误实验结果污染后续搜索和知识库。

整个平台应当形成以下闭环：

```text
       Optimization Engine
                |
                v
        Candidate Generator
                |
                v
        Experiment Manager
                |
                v
       Benchmark & Evaluation
                |
                v
          Trusted Result
                |
          +-----+-----+
          |           |
          v           v
     Search Engine  Knowledge Base
          |           |
          +-----+-----+
                |
                v
           Next Search
```

最终目标是：

**让 RSI 平台不仅能够找到性能更好的程序，而且能够用可复现的实验和可靠的统计证据证明它确实更好。**