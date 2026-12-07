# D11：Multi-Program Optimization & Global Resource Optimization

> ⚠️ **本文是「以两个具体产品为示例」的历史版设计，已移出权威目录。**
>
> 原位置：`docs/design/多程序协同优化与全局资源调度设计.md`
> 移出原因：正文大量使用具体产品语义（Pulsar 33 次、StarRocks 31 次、Compaction 28 次、
> Broker 18 次），与用户要求「不得带任何技术特性做设计」冲突 —— 加文首警示不足以消除，
> 因为示例出现在架构推演、干扰矩阵、优化约束等**正文论证**里，而不只是「举例」。
>
> **通用版已重写为**：`docs/design/multi-program-coordination-and-resource-scheduling.md`
> （只保留抽象概念，不含任何产品名）。本文保留作为**实例化参考**：
> 它展示了通用模型如何落到两个真实系统上，将来写 Domain Adapter 时可作对照。
>
> **不得作为实现依据。** 阅读时注意：文中的资源拓扑、干扰系数、约束写法都带产品假设。

---


> ⚠️ **本文以 Pulsar / StarRocks 作为示例目标程序（各出现 30+ 次）。**
> 示例本身合法 —— 它们只是「可被优化的程序」的两个实例。
> 但读者**不应**把这两个程序当作平台的目标范围：RSI 面向任意可接入程序，
> 具体程序只能出现在 Adapter 或示例中，**不得成为 Core 假设**。
> 若发现本文的架构推演依赖了某个具体产品的特性（而非通用程序抽象），那是缺陷，应提 issue。
>
> 出现次数：Pulsar 34 次 / StarRocks 32 次（2026-12-07 统计）。

---

## 多程序协同优化与全局资源调度设计

**文档版本：V1.0**  
**所属平台：通用 RSI 自动调优平台**  
**文档定位：全局优化架构设计**  
**依赖文档：D1～D10**  
**适用范围：单机、多进程、容器、Kubernetes 集群、多集群及共享资源池**

---

# 1. 设计背景与目标

## 1.1 为什么需要多程序协同优化

现有 RSI 设计以单个 Program 为优化对象。

例如：

- 优化 Pulsar Broker 的 CPU 和内存。
- 优化 StarRocks BE 的 Compaction CPU。
- 优化 PostgreSQL 的查询资源消耗。
- 优化某个 Go 服务的线程池和 GC 参数。

这种模式可以解决单个程序内部的资源使用效率问题，但在真实生产环境中，程序通常不是独立运行的。

多个程序可能共享：

- CPU 核心。
- 物理内存。
- LLC Cache。
- NUMA 节点。
- 磁盘及磁盘控制器。
- 网络带宽。
- 容器宿主机。
- Kubernetes 节点。
- 云计算资源池。

这意味着单程序优化结果不一定等于系统整体优化结果。

### 场景一：单程序优化导致其他程序性能下降

假设一个 Kubernetes Node 上部署了：

| 程序 | 当前 CPU 使用率 | 主要工作 |
|---|---:|---|
| Pulsar Broker | 35% | 消息收发 |
| StarRocks BE | 45% | 查询和 Compaction |
| Go Gateway | 10% | 请求接入 |
| 其他服务 | 5% | 后台任务 |

RSI 单独优化 StarRocks BE：

- 增加 Compaction 并发。
- 提高后台任务线程数。
- 增加 CPU 使用量。
- 缩短 Compaction 完成时间。

结果可能是：

- StarRocks Compaction backlog 下降。
- Pulsar Broker 可用 CPU 减少。
- Pulsar 请求处理延迟上升。
- Go Gateway P99 延迟上升。

StarRocks 单程序指标改善，但整个系统的业务质量可能下降。

### 场景二：多个程序分别优化，造成资源分配冲突

假设两个 Local Optimizer 同时运行：

- Optimizer A 希望 StarRocks BE 增加 4 个 CPU 核心。
- Optimizer B 希望 Pulsar Broker 增加 4 个 CPU 核心。

两个优化任务分别判断自己的方案可行。

但节点总共只有 16 个可用 CPU 核心。

如果没有全局资源协调机制，两个优化任务可能同时提交资源申请，最终造成 CPU 超分配或严重争抢。

### 场景三：单程序资源消耗下降，但系统整体效率反而下降

假设某个程序通过减少并发降低 CPU 消耗：

- CPU 使用率下降 20%。
- 请求处理速度下降 35%。
- 其他程序获得更多 CPU。

如果该程序是消息处理链路中的关键组件，可能造成消息积压，最终影响整个业务链路。

因此，不能仅以 CPU 和 Memory 是否下降来判断全局优化是否成功。

## 1.2 D11 的核心目标

D11 要解决的问题是：

**在多个程序共享计算、存储和网络资源的情况下，自动识别资源竞争关系，联合优化程序参数、资源配额、调度策略和资源分布，使系统整体资源效率最大化，同时保证各程序的业务 SLO。**

核心目标分为六个方面。

| 目标 | 说明 |
|---|---|
| 全局资源优化 | 从单程序视角升级到集群整体资源视角 |
| 资源竞争识别 | 识别程序之间的 CPU、Memory、IO、Network 干扰 |
| 联合优化 | 联合调整程序参数和资源分配 |
| 资源协调 | 避免多个 Local Optimizer 同时争抢资源 |
| 业务保障 | 确保关键业务的 SLO 不被破坏 |
| 全局持续优化 | 根据负载变化动态调整资源预算和优化策略 |

## 1.3 优化范围

D11 支持以下六个层次：

| 层次 | 优化对象 | 典型优化内容 |
|---|---|---|
| Process | 进程 | 线程数、CPU 使用、内存分配 |
| Container | 容器 | CPU quota、Memory limit、IO 限制 |
| Pod | Kubernetes Pod | requests、limits、副本数 |
| Node | 物理或虚拟节点 | CPU、NUMA、磁盘、网络资源 |
| Cluster | 集群 | 节点分布、资源池、工作负载调度 |
| Fleet | 多集群资源池 | 跨集群容量和资源预算协调 |

不同层次可以独立优化，也可以联合优化。

例如：

- Process 层优化线程池。
- Container 层优化 CPU quota。
- Node 层优化 NUMA 绑定。
- Cluster 层优化 Pod Placement。

但所有变更都必须进入统一的全局决策和安全评估流程。

---

# 2. 核心架构设计

## 2.1 架构定位

原有 RSI 架构保留 Local Optimizer。

D11 新增 Global Optimization Plane，负责跨 Program 的资源分析、优化决策和协调。

两者关系：

- Local Optimizer：解决单程序内部效率问题。
- Global Optimizer：解决多个程序之间的资源分配和协同问题。

Global Optimizer 不替代 Local Optimizer，而是为 Local Optimizer 提供全局资源约束。

## 2.2 总体架构

```mermaid
flowchart TB
    subgraph Programs["Program Layer"]
        P1["Pulsar"]
        P2["StarRocks"]
        P3["PostgreSQL"]
        P4["Go / Java / C++ Services"]
    end

    subgraph Local["Local Optimization Plane"]
        L1["Local Optimizer A"]
        L2["Local Optimizer B"]
        L3["Local Optimizer C"]
        L4["Local Optimizer D"]
    end

    subgraph Global["Global Optimization Plane"]
        G1["Global Optimization Controller"]
        G2["Resource Topology Manager"]
        G3["Workload Modeler"]
        G4["Interference Detector"]
        G5["Global Optimizer"]
        G6["Resource Allocator"]
        G7["Placement Optimizer"]
        G8["Coordination Manager"]
        G9["Global SLO Guard"]
        G10["Policy Engine"]
    end

    subgraph Data["Observability & Knowledge Plane"]
        D1["Metrics Collector"]
        D2["Resource Topology Store"]
        D3["Workload & SLO Store"]
        D4["Interference Knowledge"]
        D5["Optimization Knowledge Base"]
    end

    subgraph Infrastructure["Infrastructure Layer"]
        I1["Kubernetes"]
        I2["CPU / Memory / NUMA"]
        I3["Disk / Network"]
        I4["Container Runtime / cgroups"]
    end

    Programs --> Local
    Local <--> Global

    Programs --> D1
    Infrastructure --> D1

    D1 --> G1
    D2 --> G1
    D3 --> G1
    D4 --> G5
    D5 --> G5

    G1 --> G2
    G1 --> G3
    G1 --> G4
    G2 --> G5
    G3 --> G5
    G4 --> G5

    G5 --> G6
    G5 --> G7
    G5 --> G8
    G5 --> G9

    G6 --> Infrastructure
    G7 --> Infrastructure
    G8 --> Local
    G9 --> G10
    G10 --> Infrastructure
```

## 2.3 核心模块

新增十个核心模块。

### 2.3.1 Global Optimization Controller

全局优化任务控制器。

负责：

- 创建全局优化任务。
- 识别参与优化的 Program。
- 组织多个 Local Optimization Task。
- 管理全局优化状态机。
- 管理优化预算。
- 协调各个子任务。
- 汇总全局优化结果。

它是全局优化流程的入口，但不直接执行底层资源修改。

### 2.3.2 Resource Topology Manager

资源拓扑管理器。

负责构建完整的资源拓扑，包括：

- Program。
- Process。
- Container。
- Pod。
- Node。
- CPU Core。
- NUMA Node。
- Memory。
- Disk。
- Network。
- Resource Pool。
- Cluster。

核心能力：

1. 资源发现。
2. 拓扑建模。
3. 资源归属关系维护。
4. 资源容量计算。
5. 资源使用关系维护。
6. 拓扑变更检测。

### 2.3.3 Workload Modeler

工作负载建模器。

负责分析不同程序的工作负载特征。

例如：

- Pulsar：持续消息流、突发流量、生产者和消费者并发。
- StarRocks：查询负载、导入负载、Compaction 后台任务。
- PostgreSQL：OLTP、批量查询、Vacuum。
- Go 服务：HTTP 请求、RPC 请求、后台任务。

输出统一的 Workload Model，供全局优化器使用。

### 2.3.4 Interference Detector

资源干扰检测器。

负责识别多个程序之间的性能干扰。

例如：

- CPU 竞争。
- 内存压力。
- LLC Cache 竞争。
- 磁盘 IO 竞争。
- 网络拥塞。
- NUMA 远程内存访问。
- CPU Throttling。
- GC 与内存压力。
- 后台任务与前台请求争抢资源。

### 2.3.5 Global Optimizer

全局优化器。

这是 D11 最核心的新增模块。

负责：

- 分析全局资源状态。
- 计算资源需求和资源供给。
- 评估程序之间的干扰。
- 计算资源分配方案。
- 评估全局优化收益。
- 生成 Global Optimization Plan。

Global Optimizer 可以调用多个算法模块，但必须由统一的优化目标和约束控制。

### 2.3.6 Resource Allocator

资源分配器。

将 Global Optimizer 输出的资源计划转化为实际资源配置。

例如：

- CPU requests。
- CPU limits。
- Memory requests。
- Memory limits。
- CPUSet。
- NUMA Placement。
- IO Limits。
- Network QoS。
- Pod 副本数量。

必须通过 Infrastructure Adapter 执行，不能让 Agent 直接操作 Kubernetes 或宿主机。

### 2.3.7 Placement Optimizer

资源放置优化器。

解决程序应该部署在哪些节点的问题。

例如：

- 将 CPU 密集型程序分散到不同节点。
- 将 IO 密集型程序合理分布。
- 将强关联服务放置在网络距离更近的节点。
- 将高优先级业务放置到专用资源池。
- 避免多个高竞争程序集中部署在同一 NUMA Node。

### 2.3.8 Coordination Manager

全局协调管理器。

负责解决多个 Local Optimizer 同时运行时的资源冲突。

主要能力：

- 资源预算管理。
- 优化任务锁。
- 资源申请协调。
- 决策版本控制。
- 冲突检测。
- 优化任务暂停与恢复。
- Fencing Token 管理。

### 2.3.9 Global SLO Guard

全局业务质量保护器。

负责从系统整体视角判断优化是否影响业务。

除了单程序 SLO，还需要考虑：

- 服务依赖链路。
- 关键业务请求。
- 消息积压。
- 查询延迟。
- 集群可用性。
- 故障恢复能力。
- 多租户公平性。

### 2.3.10 Global Policy Engine

全局策略引擎。

负责执行全局优化策略：

- 资源优先级。
- 资源配额。
- 超分策略。
- 资源抢占规则。
- 自动调整范围。
- 生产审批策略。
- 回滚策略。

它必须独立于 Agent，不能允许 Agent 自行修改全局安全规则。

---

# 3. Global Program Model

## 3.1 建立全局程序模型

原有 D1 的 Program Model 以单程序为核心。

D11 扩展为 Global Program Model。

一个 Global Optimization Task 可以包含多个 Program。

```text
Global Optimization Task
  |
  +-- Program Group
        |
        +-- Program A
        |     |
        |     +-- Workload A
        |     +-- SLO A
        |     +-- Resource Budget A
        |     +-- Local Optimization Task A
        |
        +-- Program B
        |     |
        |     +-- Workload B
        |     +-- SLO B
        |     +-- Resource Budget B
        |     +-- Local Optimization Task B
        |
        +-- Program C
              |
              +-- Workload C
              +-- SLO C
              +-- Resource Budget C
              +-- Local Optimization Task C
```

## 3.2 Program Group

新增 Program Group 概念。

Program Group 表示参与同一个全局优化任务的程序集合。

例如：

```json
{
  "group_id": "pg-business-platform",
  "name": "business-platform",
  "programs": [
    "pulsar-cluster",
    "starrocks-cluster",
    "gateway-service"
  ],
  "optimization_scope": "CLUSTER",
  "resource_scope": "shared-node-pool",
  "global_slo_policy": "business-critical"
}
```

Program Group 主要用于：

- 表示资源竞争关系。
- 管理业务依赖。
- 统一资源预算。
- 统一优化目标。
- 管理跨程序优化任务。

注意：Program Group 不代表这些程序必然部署在同一节点。是否共享资源必须由实际资源拓扑确定。

## 3.3 Global Resource Model

新增统一资源模型。

```json
{
  "resource_id": "node-001-cpu",
  "resource_type": "CPU",
  "owner_type": "NODE",
  "owner_id": "node-001",
  "capacity": {
    "cores": 32,
    "architecture": "x86_64",
    "numa_nodes": 2
  },
  "allocatable": {
    "cores": 28
  },
  "reserved": {
    "cores": 4,
    "reason": "system-reservation"
  },
  "current_usage": {
    "cores": 21.5
  },
  "overcommit_ratio": 1.0
}
```

统一资源类型：

| 资源类型 | 主要指标 | 资源特征 |
|---|---|---|
| CPU | cores、CPU seconds、throttling | 可时间共享，但竞争会影响延迟 |
| Memory | RSS、working set、page cache | 容量约束，存在 OOM 风险 |
| LLC | Cache misses、MPKI | 共享缓存资源 |
| NUMA | local/remote memory access | 访问延迟存在差异 |
| Disk | IOPS、throughput、latency | 共享设备和控制器 |
| Network | bandwidth、packet loss、RTT | 存在拥塞和队列 |
| GPU | utilization、VRAM | 可选资源 |
| Storage | capacity、IOPS、throughput | 可能跨多个程序共享 |

## 3.4 Resource Ownership

资源归属必须支持多层关系。

例如：

```text
Physical Node
  |
  +-- NUMA Node 0
  |     |
  |     +-- CPU 0-15
  |     +-- Memory 0
  |
  +-- NUMA Node 1
        |
        +-- CPU 16-31
        +-- Memory 1
```

一个 Kubernetes Pod 可能使用多个 CPU Core。

一个容器也可能与其他容器共享 CPU Core。

因此，不能简单地将一个资源归属到某个 Program。

需要区分：

- Physical Ownership：物理资源归属。
- Logical Allocation：逻辑分配。
- Actual Usage：实际使用。
- Reservation：预留。
- Limit：使用上限。
- Contention：资源竞争关系。

---

# 4. Resource Topology：资源拓扑建模

## 4.1 为什么需要资源拓扑

只有知道资源之间的关系，才能判断多个程序是否真的存在资源竞争。

例如：

```text
Cluster A
  |
  +-- Node 1
  |     |
  |     +-- Pulsar Broker
  |     +-- StarRocks BE
  |
  +-- Node 2
  |     |
  |     +-- Pulsar Broker
  |     +-- Gateway
  |
  +-- Node 3
        |
        +-- StarRocks BE
        +-- PostgreSQL
```

如果 Pulsar Broker 和 StarRocks BE 位于不同节点，它们可能不存在直接 CPU 竞争，但仍可能共享：

- 网络设备。
- 存储系统。
- 上游服务。
- 共享存储控制器。

因此，资源拓扑不能只建立 Node → Pod 的关系，还需要建立跨节点资源依赖。

## 4.2 拓扑数据模型

建议使用关系模型与图模型结合。

第一阶段使用 PostgreSQL 关系表保存拓扑关系。

当复杂依赖关系增多后，可以引入图数据库，但不应在 MVP 阶段强制依赖图数据库。

核心对象：

```text
ResourceEntity
ResourceRelation
ResourcePool
ResourceCapacity
ResourceAllocation
ResourceUsage
ResourceConstraint
```

ResourceRelation 示例：

```json
{
  "source_id": "pod-pulsar-0",
  "target_id": "node-001",
  "relation_type": "RUNS_ON",
  "valid_from": "2026-11-26T10:00:00Z"
}
```

支持的关系：

| 关系 | 含义 |
|---|---|
| RUNS_ON | Pod/Container 运行在 Node 上 |
| CONTAINS | Node 包含 CPU、NUMA 等资源 |
| SHARES | 两个程序共享某项资源 |
| DEPENDS_ON | 程序依赖另一个程序 |
| CONNECTS_TO | 网络连接关系 |
| USES_STORAGE | 使用某个存储资源 |
| ALLOCATED_FROM | 资源从某个资源池分配 |
| COLOCATED_WITH | 与另一个程序部署在同一节点 |

## 4.3 拓扑发现机制

数据来源包括：

- Kubernetes API。
- cAdvisor。
- kubelet。
- containerd。
- cgroups v2。
- Node Exporter。
- Prometheus。
- eBPF。
- perf。
- 存储系统监控。
- 网络设备监控。

建议采用两种发现机制：

**周期性全量同步：**

每隔一定时间同步集群资源拓扑。

**事件驱动增量同步：**

监听 Pod、Node、Deployment、StatefulSet 等资源变化。

拓扑变化后需要更新相关 Resource Version。

全局优化计划必须记录创建时使用的拓扑版本，防止执行时拓扑已经发生变化。

---

# 5. Workload Model：工作负载建模

## 5.1 为什么工作负载必须参与优化

相同的程序在不同负载下，对资源的需求可能完全不同。

例如：

- Pulsar 在低流量时 CPU 使用率很低。
- Pulsar 在消息突发时 CPU 和网络需求快速增长。
- StarRocks 在查询高峰时 CPU 主要用于查询执行。
- StarRocks 在后台 Compaction 高峰时 CPU 和磁盘 IO 需求增加。

如果只根据当前资源使用量做分配，可能会产生错误决策。

必须同时分析当前负载、历史负载和未来负载。

## 5.2 工作负载分类

| 类型 | 典型程序 | 特征 |
|---|---|---|
| Request-driven | HTTP、RPC 服务 | 延迟敏感 |
| Streaming | Pulsar、Kafka | 持续负载、突发流量 |
| OLTP | PostgreSQL、MySQL | 并发高、延迟敏感 |
| OLAP | StarRocks | 资源密集、负载波动 |
| Batch | ETL、离线任务 | 可调度、可延迟 |
| Background | Compaction、Vacuum | 可限速、通常有积压 |
| Mixed | 综合服务 | 多种负载混合 |

## 5.3 Workload Profile

统一工作负载模型：

```json
{
  "program_id": "starrocks-cluster",
  "workload_type": "MIXED",
  "observation_window": "5m",
  "metrics": {
    "request_rate": 1200,
    "concurrency": 80,
    "cpu_demand": 12.5,
    "memory_working_set": 48,
    "disk_read_iops": 12000,
    "disk_write_iops": 8000
  },
  "patterns": {
    "periodic": true,
    "burst": true,
    "seasonality": "DAILY"
  },
  "slo": {
    "p99_latency_ms": 500,
    "throughput_min": 1000
  }
}
```

实际指标必须带有单位、时间窗口、数据来源和采样质量。

不能将某个时刻的 CPU 使用量直接等同于 CPU Demand。

## 5.4 工作负载预测

第一阶段：

- 移动平均。
- EWMA。
- 历史同时间段比较。
- 简单周期性预测。

第二阶段：

- ARIMA。
- Prophet 类时间序列方法。
- LightGBM。
- 多变量时间序列模型。

第三阶段：

- 结合工作负载特征和优化结果训练专用预测模型。

预测结果必须包含置信区间。

对于高风险资源调整，应使用保守预测值，而不是只使用预测均值。

---

# 6. Interference Model：资源干扰模型

## 6.1 核心概念

资源干扰是指：

一个程序的资源使用行为影响另一个程序的性能或资源效率。

例如：

```text
Program A
   |
   | CPU / Memory / IO Usage
   v
Shared Resource
   |
   | Contention
   v
Program B
   |
   v
Latency / Throughput / Error Rate
```

需要建立程序之间的干扰模型。

## 6.2 干扰类型

### CPU Contention

主要表现：

- CPU Run Queue 增长。
- CPU Throttling。
- Context Switch 增加。
- CPU Scheduling Delay 增加。

### Memory Contention

主要表现：

- Memory Pressure。
- Page Reclaim。
- Major Page Fault。
- Swap。
- OOM 风险。
- Cache Miss 增加。

### LLC Cache Contention

多个程序竞争共享 Last Level Cache。

主要表现：

- LLC Miss 增加。
- MPKI 上升。
- 内存访问次数增加。
- 单位工作量 CPU 消耗增加。

可使用硬件性能计数器进行观测，但必须考虑硬件兼容性和权限限制。

### NUMA Contention

主要表现：

- Remote Memory Access 增加。
- NUMA 访问延迟上升。
- 内存带宽不均衡。
- CPU 和 Memory 跨 NUMA 分布。

### Disk IO Contention

主要表现：

- Disk IO Latency 增加。
- IOPS 饱和。
- IO Queue 增长。
- Read/Write Throughput 波动。

### Network Contention

主要表现：

- Network Bandwidth 饱和。
- TCP Retransmission。
- Packet Drop。
- RTT 上升。
- Socket Queue 增长。

### Background Task Interference

后台任务可能影响前台请求：

- StarRocks Compaction。
- PostgreSQL Vacuum。
- Kafka/Pulsar 后台存储任务。
- 数据库 Checkpoint。
- 文件压缩和数据清理。

需要把后台任务作为独立 Workload 建模，不能将其简单视为无关资源消耗。

## 6.3 干扰关系模型

定义：

\[
I_{ij}^{(r)}
\]

表示程序 \(i\) 在资源维度 \(r\) 上对程序 \(j\) 的干扰程度。

例如：

\[
I_{AB}^{CPU}=0.8
\]

代表 A 对 B 存在较强 CPU 干扰。

实际干扰值不能直接凭 CPU 相关性计算。

建议通过实验建立干扰矩阵：

| 干扰来源 | 目标程序 | CPU | Memory | Disk | Network |
|---|---|---:|---:|---:|---:|
| Pulsar Broker | StarRocks BE | 0.3 | 0.2 | 0.6 | 0.8 |
| StarRocks BE | Pulsar Broker | 0.5 | 0.1 | 0.7 | 0.3 |
| Gateway | Pulsar Broker | 0.2 | 0.1 | 0.1 | 0.4 |

上述数值仅为示意，不代表真实测试结论。

## 6.4 干扰检测方法

建议使用四种方法结合。

**方法一：指标关联分析**

分析两个程序的资源使用量与性能指标之间的关系。

例如：

- StarRocks Compaction CPU 上升。
- Pulsar Broker P99 同时上升。
- 两者部署在同一个 Node。

这只能形成干扰假设，不能直接认定因果关系。

**方法二：对照实验**

固定工作负载，分别运行：

- A 单独运行。
- B 单独运行。
- A + B 同时运行。

比较 B 的性能变化。

**方法三：受控干扰注入**

在隔离测试环境中增加 CPU、Memory、Disk IO 等压力，观察目标程序的变化。

**方法四：资源级分析**

利用：

- cgroups v2。
- PSI。
- perf。
- eBPF。
- Hardware Performance Counters。
- Disk IO Trace。
- Network Trace。

识别具体的资源竞争路径。

## 6.5 PSI 的应用

Linux PSI 是全局资源压力分析的重要数据来源。

重点关注：

- CPU Pressure。
- Memory Pressure。
- IO Pressure。

PSI 可以帮助判断系统是否因为资源竞争产生任务停顿。

但 PSI 不能单独确定具体是哪个程序造成压力。

必须结合 cgroup 级指标和进程级指标进行归因。

---

# 7. Global Optimization Problem：全局优化问题建模

## 7.1 优化目标

单程序优化：

\[
\min CPU_i
\]

D11 扩展为：

\[
\min F(P_1,P_2,\ldots,P_n,R)
\]

其中：

- \(P_i\)：第 i 个程序。
- \(R\)：共享资源集合。
- \(F\)：全局资源消耗和业务效率目标。

全局目标不应简单理解为所有程序 CPU 使用率之和。

需要考虑：

- CPU 消耗。
- Memory 占用。
- IO 消耗。
- Network 消耗。
- 资源成本。
- 业务吞吐量。
- 服务延迟。
- 资源公平性。
- 系统可用性。

## 7.2 全局优化目标函数

可以建立：

\[
\min
\left(
\alpha C_{cpu}
+\beta C_{mem}
+\gamma C_{io}
+\delta C_{net}
+\lambda C_{infra}
\right)
\]

其中：

- \(C_{cpu}\)：CPU 消耗成本。
- \(C_{mem}\)：Memory 成本。
- \(C_{io}\)：磁盘 IO 成本。
- \(C_{net}\)：网络成本。
- \(C_{infra}\)：基础设施成本。
- \(\alpha,\beta,\gamma,\delta,\lambda\)：权重。

但这只是一个可选的标量化优化模型。

正式系统建议同时支持 Pareto 优化，避免不同资源维度的权重选择导致错误决策。

## 7.3 硬约束

业务 SLO 必须作为硬约束。

例如：

\[
P99_i \leq P99_{max,i}
\]

\[
Throughput_i \geq Throughput_{min,i}
\]

\[
ErrorRate_i \leq ErrorRate_{max,i}
\]

\[
Memory_i \leq Memory_{limit,i}
\]

\[
CPU_i \leq CPU_{available}
\]

还需要增加：

- 正确性约束。
- 数据持久性约束。
- 副本可用性约束。
- 集群仲裁约束。
- 故障恢复约束。
- 多租户公平性约束。

例如，不能通过降低 Pulsar 消息持久性要求来换取 CPU 下降。

不能通过跳过 StarRocks 数据处理来减少 Compaction CPU。

## 7.4 业务优先级

不同程序的重要性不同。

建议引入四级业务优先级：

| 优先级 | 类型 | 资源策略 |
|---|---|---|
| P0 | 系统核心组件 | 资源保留，禁止自动抢占 |
| P1 | 核心业务服务 | 保证 SLO，优先保障 |
| P2 | 普通业务服务 | 按预算分配 |
| P3 | 批处理和后台任务 | 可限速、可延迟、可暂停 |

优先级不能简单等同于 Kubernetes PriorityClass。

平台需要同时管理业务优先级和 Kubernetes 调度优先级，并避免对系统关键组件进行不安全的抢占。

## 7.5 多目标优化与公平性

如果只追求全局 CPU 最低，可能导致某个低优先级程序长期得不到资源。

因此需要增加公平性指标。

可以引入：

- Weighted Fair Sharing。
- Dominant Resource Fairness（DRF）。
- Minimum Resource Guarantee。
- Resource Starvation Detection。

DRF 适合分析多租户多资源竞争，但它并不能直接解决所有性能优化问题。

对于延迟敏感服务，应优先保障其 SLO，而不是机械地追求资源分配公平。

---

# 8. Global Optimizer 算法设计

## 8.1 总体策略

不建议一开始就使用一个复杂算法解决所有全局优化问题。

推荐采用分层优化架构：

```text
Global Optimization
       |
       v
Resource Feasibility
       |
       v
Program-Level Optimization
       |
       v
Node-Level Allocation
       |
       v
Placement Optimization
       |
       v
Fine-Grained Tuning
       |
       v
Global Evaluation
```

先保证资源分配可行，再进行性能优化。

## 8.2 算法选择

| 算法 | 适用场景 | 建议阶段 |
|---|---|---|
| Rule-based | 固定规则和资源保护 | MVP |
| Greedy | 快速资源分配 | MVP |
| Linear Programming | 线性资源预算 | 第二阶段 |
| MILP | 离散资源分配和放置 | 第二阶段 |
| CP-SAT | 复杂约束组合 | 第二阶段 |
| Bayesian Optimization | 黑盒参数联合优化 | 第三阶段 |
| Evolutionary Algorithm | 多目标组合搜索 | 第三阶段 |
| Contextual Bandit | 在线资源策略选择 | 第三阶段 |
| MPC | 动态负载下的滚动优化 | 第四阶段 |
| Reinforcement Learning | 长期动态策略 | 后期研究 |

### MILP 示例

假设有多个程序和多个节点。

定义：

\[
x_{ij}
\]

表示程序 \(i\) 分配到节点 \(j\) 的资源量。

目标：

\[
\min \sum_{i,j} Cost_{ij}x_{ij}
\]

约束：

\[
\sum_i x_{ij} \leq Capacity_j
\]

\[
x_{ij} \geq MinimumRequirement_{ij}
\]

\[
x_{ij} \leq MaximumRequirement_{ij}
\]

如果程序只能部署在一个节点，需要引入二进制变量表示放置关系。

如果程序允许多个副本分布在多个节点，则需要增加副本数量和副本分配约束。

实际资源需求通常是非线性的，且 CPU、Memory、IO 之间存在交互，因此 MILP 不一定适用于所有优化场景。

可以先通过模型预测资源需求，再用 MILP 或 CP-SAT 解决资源分配问题。

## 8.3 Hierarchical Optimization

建议采用三级优化器。

**L1：Program Optimizer**

优化单程序：

- 参数。
- 线程池。
- 并发。
- GC。
- Compaction。
- Query Execution。

**L2：Resource Optimizer**

优化资源分配：

- CPU quota。
- Memory limit。
- IO 限制。
- Network QoS。
- NUMA 资源。

**L3：Global Placement Optimizer**

优化部署：

- Pod Placement。
- Node Affinity。
- 资源池。
- 副本分布。
- 跨集群资源分配。

三个层次通过统一的 Resource Budget 进行协调。

## 8.4 Model Predictive Control

对于生产环境，可以逐步引入 MPC。

MPC 的核心思想：

1. 采集当前资源和工作负载。
2. 预测未来一段时间的资源需求。
3. 计算未来多个时间窗口的资源分配方案。
4. 只执行当前最近一步调整。
5. 重新采集数据。
6. 再次计算后续方案。

这样可以避免一次性执行长期固定策略。

但 MPC 必须增加：

- 资源调整速率限制。
- 冷却时间。
- SLO 保护。
- 最小调整粒度。
- 状态滞后处理。
- 预测误差保护。

否则容易出现资源配置反复振荡。

---

# 9. 决策变量与搜索空间

## 9.1 决策变量分类

D11 的优化变量分为四类。

### 第一类：Program 内部参数

| 变量 | 示例 |
|---|---|
| Thread Pool | Worker Threads |
| Concurrency | 最大并发 |
| Batch Size | 批处理大小 |
| Queue Size | 内部队列 |
| GC | GC 参数 |
| Compaction | Compaction 并发 |
| Query | Query Parallelism |

这类变量由原有 Local Optimizer 负责生成候选。

### 第二类：Container 资源参数

| 变量 | 示例 |
|---|---|
| CPU Request | 2 Core |
| CPU Limit | 4 Core |
| Memory Request | 4 GiB |
| Memory Limit | 8 GiB |
| CPU Weight | CPU 权重 |
| CPUSet | CPU 核绑定 |
| IO Limit | 磁盘 IO 限制 |

### 第三类：Node 资源参数

| 变量 | 示例 |
|---|---|
| NUMA Binding | NUMA 绑定 |
| CPU Pinning | CPU 绑定 |
| Memory Policy | 内存分配策略 |
| IO Scheduling | IO 调度 |
| Network QoS | 网络 QoS |

### 第四类：Cluster 调度参数

| 变量 | 示例 |
|---|---|
| Replica Count | 副本数量 |
| Pod Placement | Pod 放置 |
| Node Affinity | 节点亲和性 |
| Anti Affinity | 反亲和性 |
| Resource Pool | 资源池 |
| Workload Scheduling | 任务调度 |

所有变量必须满足：

1. Adapter 明确声明支持。
2. 存在合法取值范围。
3. 有对应的验证方法。
4. 有明确的生效方式。
5. 可以评估变更风险。
6. 有回滚或恢复方案。

不允许 Global Optimizer 自行猜测 Kubernetes 或程序参数的含义。

## 9.2 搜索空间组合爆炸

如果有：

- 5 个 Program。
- 每个 Program 10 个参数。
- 5 种资源配置。
- 10 种部署组合。

直接联合搜索会产生巨大的搜索空间。

因此建议使用分层搜索：

1. 固定全局资源预算。
2. 分别优化各 Program 的内部参数。
3. 识别资源干扰关系。
4. 优化资源预算。
5. 优化 Node Placement。
6. 对重要变量进行联合微调。

对于高维组合问题，优先使用约束剪枝、分组搜索和代理模型，避免完全枚举。

---

# 10. Resource Allocation：资源分配与隔离

## 10.1 Kubernetes 资源管理

优先支持 Kubernetes。

核心管理对象：

- Node。
- Pod。
- Container。
- Deployment。
- StatefulSet。
- ResourceQuota。
- LimitRange。
- PriorityClass。
- Affinity。
- TopologySpreadConstraints。

资源分配时必须区分：

- requests：调度和资源保障的声明。
- limits：容器资源使用上限。
- 实际使用量：运行时消耗。
- 节点可分配资源：扣除系统预留后的资源容量。

不能把 requests 与真实资源使用量等同。

## 10.2 CPU 资源管理

Linux cgroups v2 重点关注：

- cpu.max。
- cpu.weight。
- cpuset.cpus。
- cpuset.mems。
- cpu.stat。
- cpu.pressure。

注意：

CPU limit 不是 CPU 预留。

CPU request 也不意味着容器始终能独占对应数量的 CPU。

对于延迟敏感程序，应关注：

- CPU Throttling。
- Run Queue。
- Scheduling Delay。
- CPUSet。
- NUMA 拓扑。

## 10.3 Memory 资源管理

重点关注：

- memory.current。
- memory.max。
- memory.high。
- memory.events。
- memory.pressure。

内存调整需要特别谨慎。

不允许为了降低 Memory 指标而直接缩小 limit，导致：

- OOM Kill。
- JVM Heap 压力。
- Go GC 频率增加。
- Page Cache 下降。
- 数据库缓存命中率下降。

应根据工作集、峰值、缓存和回收行为综合判断。

## 10.4 IO 资源管理

Linux cgroups v2 可通过 IO Controller 进行部分 IO 管理。

需要关注：

- io.max。
- io.weight。
- io.stat。
- IO Pressure。

但不同存储设备、云盘和网络存储的 IO 控制能力可能不同。

Adapter 必须声明实际可用能力，不能假设所有设备都支持相同的控制语义。

## 10.5 CPU 和 NUMA 隔离

对于高性能程序，可以支持：

- CPU Pinning。
- NUMA Binding。
- CPU Isolation。
- Memory Locality。
- IRQ Affinity。

但这些属于高风险优化。

必须在专门的测试节点上验证，尤其要验证：

- CPU 绑定是否造成节点整体资源碎片化。
- 是否增加 NUMA Remote Access。
- 是否影响系统组件。
- 是否影响其他 Pod 的调度。

## 10.6 Benchmark Node Pool

建议将实验环境和生产环境分离。

```text
Kubernetes Cluster
  |
  +-- Production Node Pool
  |     |
  |     +-- Production Programs
  |
  +-- Benchmark Node Pool
  |     |
  |     +-- Experiment Workers
  |     +-- Performance Tests
  |
  +-- System Node Pool
        |
        +-- Control Plane
        +-- Monitoring
        +-- RSI Services
```

实验 Worker 不应该与关键生产业务共享未受控的资源。

如果无法完全隔离，应采用严格的资源限制和实验窗口。

---

# 11. Local Optimizer 与 Global Optimizer 协作机制

## 11.1 为什么需要协调

D1 中的 Local Optimizer 可以独立优化程序。

但当多个 Local Optimizer 同时运行时，可能产生冲突。

例如：

```text
Local Optimizer A
  |
  +-- Request: CPU +4 Core

Local Optimizer B
  |
  +-- Request: CPU +4 Core

Local Optimizer C
  |
  +-- Request: Memory +8 GiB
```

这些请求需要由 Global Optimizer 统一协调。

## 11.2 Resource Budget

新增 Resource Budget 概念。

每个 Program 都有自己的资源预算。

例如：

```json
{
  "program_id": "pulsar-broker",
  "resource_budget": {
    "cpu": {
      "min": 4,
      "target": 8,
      "max": 12
    },
    "memory_gib": {
      "min": 8,
      "target": 16,
      "max": 24
    }
  },
  "priority": "P1",
  "slo_policy": "strict"
}
```

注意：

这里的 CPU 数值代表逻辑资源预算，不代表实际独占 CPU 核心。

需要根据 Kubernetes 和底层资源语义转换。

Global Optimizer 可以根据资源需求调整 Budget，但不能突破全局硬约束。

## 11.3 Resource Request Protocol

Local Optimizer 不能直接修改资源配置。

必须向 Global Optimizer 申请。

请求示例：

```json
{
  "request_id": "req-001",
  "program_id": "starrocks-be",
  "requested_changes": {
    "cpu": {
      "current": 8,
      "requested": 12
    }
  },
  "expected_benefit": {
    "cpu_efficiency": "IMPROVE",
    "throughput": "IMPROVE",
    "p99_latency": "NO_REGRESSION"
  },
  "duration": "30m",
  "rollback_plan": "rollback-001"
}
```

Global Optimizer 返回：

```json
{
  "request_id": "req-001",
  "decision": "APPROVED",
  "allocated_budget": {
    "cpu": 10
  },
  "constraints": {
    "max_p99_latency_ms": 500,
    "max_cpu_throttling_ratio": 0.05
  },
  "decision_version": 12
}
```

## 11.4 冲突解决

当多个任务竞争同一资源时，按以下顺序处理：

1. 系统关键组件保护。
2. 业务优先级。
3. SLO 紧迫程度。
4. 当前资源饥饿程度。
5. 资源需求的边际收益。
6. 资源分配公平性。
7. 优化任务成本。

如果两个任务无法同时满足，应：

- 分时执行。
- 缩小资源申请。
- 延迟低优先级任务。
- 重新规划优化方案。

不能简单地让最后一个提交的任务覆盖之前的配置。

## 11.5 并发控制

采用：

- Resource Lease。
- Version Check。
- Fencing Token。
- Idempotent Operation。
- Compare-And-Swap。

每次资源决策都必须携带 Decision Version。

执行时发现资源版本已经变化，应重新评估，不能直接覆盖。

## 11.6 Local Optimizer 的执行权限

Local Optimizer 可以：

- 生成候选。
- 分析程序性能。
- 提交资源申请。
- 在已批准预算内执行受控参数优化。
- 反馈实验结果。

Local Optimizer 不可以：

- 修改其他 Program 的资源配置。
- 绕过 Global Resource Budget。
- 修改全局 SLO 保护策略。
- 修改系统资源预留。
- 自行执行跨节点迁移。
- 自行批准生产资源扩容。

---

# 12. Global Optimization Workflow

## 12.1 完整流程

```mermaid
flowchart TD
    A["Create Global Optimization Task"] --> B["Discover Programs"]
    B --> C["Build Resource Topology"]
    C --> D["Collect Workload and SLO"]
    D --> E["Build Interference Model"]
    E --> F["Analyze Global Bottlenecks"]
    F --> G["Generate Global Optimization Plan"]
    G --> H["Check Resource Feasibility"]
    H --> I{"Feasible?"}
    I -->|No| J["Replan / Wait / Reject"]
    J --> G
    I -->|Yes| K["Coordinate Local Optimizers"]
    K --> L["Run Controlled Experiments"]
    L --> M["Global Evaluation"]
    M --> N{"Global Improvement?"}
    N -->|No| O["Reject / Rollback"]
    N -->|Yes| P["Candidate Promotion"]
    P --> Q["Production Rollout"]
    Q --> R["Global SLO Monitoring"]
    R --> S["Continuous Optimization"]
```

## 12.2 状态机

新增 Global Optimization Task 状态：

```text
CREATED
   |
DISCOVERING
   |
TOPOLOGY_BUILDING
   |
WORKLOAD_ANALYZING
   |
INTERFERENCE_ANALYZING
   |
GLOBAL_PLANNING
   |
RESOURCE_VALIDATING
   |
COORDINATING
   |
EXPERIMENTING
   |
EVALUATING
   |
PROMOTION_PENDING
   |
ROLLOUT
   |
MONITORING
   |
COMPLETED
```

异常状态：

```text
FAILED
CANCELLED
PAUSED
WAITING_RESOURCE
WAITING_APPROVAL
BUDGET_EXCEEDED
CONFLICTED
ROLLBACK_REQUIRED
```

## 12.3 全局实验设计

必须区分两种实验。

### 单程序实验

只改变一个 Program 的参数。

用于识别局部性能变化。

### 多程序联合实验

同时考虑多个 Program 的资源分配和工作负载。

用于识别资源干扰和全局收益。

实验设计必须能够区分：

- 单程序本身的优化收益。
- 其他程序带来的干扰。
- 全局资源调整带来的收益。

不能在一个实验中同时无控制地修改多个程序的多个参数，否则无法进行因果归因。

## 12.4 全局评价

全局评价不能简单地将每个 Program 的 Evaluation Result 相加。

需要独立计算：

- Global CPU Consumption。
- Global Memory Consumption。
- Resource Efficiency。
- Aggregate Throughput。
- Critical Service P99。
- Error Rate。
- Resource Fairness。
- Cost Efficiency。
- Recovery Capability。

所有结果都需要与优化前的同口径基线比较。

---

# 13. Pulsar + StarRocks 联合优化案例

## 13.1 场景假设

假设一个业务平台同时部署 Pulsar 和 StarRocks。

部分 Broker、BE 或相关服务可能共享 Kubernetes 节点、磁盘、网络或资源池。

优化目标：

- 降低系统整体 CPU 消耗。
- 降低 StarRocks Compaction 对查询的干扰。
- 保证 Pulsar 消息处理能力。
- 避免消息积压持续增长。
- 保证 StarRocks 查询 SLO。
- 保持消息可靠性和数据正确性。

## 13.2 资源竞争关系

```text
Shared Node / Resource Pool
        |
        +-- Pulsar Broker
        |     |
        |     +-- Message Processing
        |     +-- Network IO
        |     +-- Dispatch
        |
        +-- StarRocks BE
              |
              +-- Query Execution
              +-- Load
              +-- Compaction
              +-- Storage IO
```

这里需要区分：

- CPU 竞争。
- 磁盘 IO 竞争。
- 网络带宽竞争。
- Memory 和 Cache 竞争。

如果两个程序位于不同节点，但使用共享存储或共享网络，也可能存在跨节点资源干扰。

## 13.3 StarRocks 优化策略

可以考虑：

- Compaction 并发调整。
- Compaction 后台任务限速。
- CPU Budget 调整。
- Query 与 Compaction 资源隔离。
- IO 限制。
- NUMA 绑定。
- BE Placement。

特别需要注意：

降低 Compaction CPU 不代表 Compaction 一定应该降低并发。

如果降低并发导致 Compaction backlog 持续增长，可能产生更严重的长期性能问题。

需要同时观测：

- Compaction CPU。
- Compaction backlog。
- Compaction 完成速度。
- Query P99。
- Query Throughput。
- Disk IO。
- Memory Pressure。

## 13.4 Pulsar 优化策略

可以考虑：

- Broker 线程池调整。
- Producer/Consumer 并发调整。
- 消息处理批量大小。
- CPU Budget 调整。
- IO 资源分配。
- Broker Placement。
- 后台任务资源控制。

必须监控：

- Publish Latency。
- Dispatch Latency。
- End-to-End Latency。
- Throughput。
- Backlog。
- Broker CPU。
- BookKeeper IO。
- Storage Latency。
- Message Error Rate。

不能仅通过降低消息确认、持久化或复制要求来获得表面上的资源优化收益。

## 13.5 联合优化示例

假设实验发现：

1. StarRocks Compaction 高峰时 CPU 使用率上升。
2. Pulsar Broker 与部分 BE 共享节点。
3. Pulsar Broker 在该时段 P99 延迟上升。
4. Compaction 增加磁盘 IO 后，Pulsar 相关存储路径也出现延迟变化。

全局优化器生成以下候选方案：

| 方案 | StarRocks | Pulsar | 目标 |
|---|---|---|---|
| A | 降低 Compaction 并发 | 保持不变 | 减少 CPU 竞争 |
| B | 调整 Compaction 时间窗口 | 保持不变 | 避开消息高峰 |
| C | 调整 BE Placement | 保持不变 | 减少节点级竞争 |
| D | 调整 IO Budget | 保障关键 IO | 减少 IO 干扰 |
| E | 联合调整 CPU 和 IO | 联合调整资源预算 | 优化整体 SLO |

这些是待验证的候选方案，不代表固定最优配置。

实验需要在固定工作负载和可比较环境下执行。

## 13.6 联合优化结果评价

假设最终实验数据如下：

| 指标 | 优化前 | 优化后 |
|---|---:|---:|
| 全局 CPU 使用量 | 100% | 88% |
| Pulsar P99 | 30 ms | 28 ms |
| Pulsar Backlog | 100 万 | 95 万 |
| StarRocks Query P99 | 500 ms | 470 ms |
| Compaction Backlog | 10 万 | 9 万 |

这组数据仅用于说明评价方法。

不能因为全局 CPU 下降，就忽略 Backlog 的变化趋势。

如果 Backlog 在持续增长，即使当前数值略有下降，也可能说明系统仍然存在处理能力不足的问题。

最终是否接受方案，应结合多个时间窗口和稳定性验证判断。

---

# 14. API 设计

新增 Global Optimization API。

## 14.1 创建全局优化任务

```http
POST /api/v1/global-optimization/tasks
```

请求：

```json
{
  "project_id": "project-001",
  "program_group_id": "group-001",
  "scope": "CLUSTER",
  "optimization_objective": {
    "cpu": "MINIMIZE",
    "memory": "MINIMIZE",
    "io": "OPTIMIZE"
  },
  "constraints": {
    "preserve_correctness": true,
    "preserve_durability": true,
    "max_p99_regression": 0.03
  },
  "budget": {
    "max_experiments": 100,
    "max_duration_minutes": 240
  },
  "mode": "OBSERVE"
}
```

## 14.2 查询全局资源拓扑

```http
GET /api/v1/global/resources/topology
```

支持：

- cluster_id。
- node_id。
- program_id。
- resource_type。
- topology_version。

## 14.3 查询资源竞争关系

```http
GET /api/v1/global/interference
```

返回：

- source_program。
- target_program。
- resource_type。
- interference_score。
- confidence。
- evidence。
- observation_window。

## 14.4 资源预算申请

```http
POST /api/v1/global/resource-requests
```

## 14.5 查询全局优化方案

```http
GET /api/v1/global-optimization/tasks/{task_id}/plans
```

## 14.6 审批全局优化方案

```http
POST /api/v1/global-optimization/plans/{plan_id}/approve
```

## 14.7 查询全局优化结果

```http
GET /api/v1/global-optimization/tasks/{task_id}/evaluation
```

所有 API 必须支持：

- 请求幂等。
- 版本控制。
- 审计记录。
- RBAC/ABAC。
- 租户隔离。
- 决策来源追踪。

---

# 15. 核心数据模型

建议在 PostgreSQL 中增加以下表。

## 15.1 global_optimization_tasks

```sql
CREATE TABLE global_optimization_tasks (
    id              VARCHAR(64) PRIMARY KEY,
    project_id      VARCHAR(64) NOT NULL,
    program_group_id VARCHAR(64) NOT NULL,
    scope           VARCHAR(32) NOT NULL,
    status          VARCHAR(32) NOT NULL,
    objective       JSONB NOT NULL,
    constraints     JSONB NOT NULL,
    budget          JSONB,
    topology_version BIGINT,
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);
```

## 15.2 resource_entities

```sql
CREATE TABLE resource_entities (
    id              VARCHAR(128) PRIMARY KEY,
    resource_type   VARCHAR(32) NOT NULL,
    parent_id       VARCHAR(128),
    owner_type      VARCHAR(32),
    owner_id        VARCHAR(128),
    capacity        JSONB,
    attributes      JSONB,
    topology_version BIGINT NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);
```

## 15.3 resource_relations

```sql
CREATE TABLE resource_relations (
    id              BIGSERIAL PRIMARY KEY,
    source_id       VARCHAR(128) NOT NULL,
    target_id       VARCHAR(128) NOT NULL,
    relation_type   VARCHAR(32) NOT NULL,
    topology_version BIGINT NOT NULL,
    attributes      JSONB
);
```

## 15.4 resource_budgets

```sql
CREATE TABLE resource_budgets (
    id              VARCHAR(64) PRIMARY KEY,
    program_id      VARCHAR(64) NOT NULL,
    resource_type   VARCHAR(32) NOT NULL,
    minimum_value   NUMERIC,
    target_value    NUMERIC,
    maximum_value   NUMERIC,
    priority        VARCHAR(16),
    version         BIGINT NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL
);
```

## 15.5 interference_events

```sql
CREATE TABLE interference_events (
    id              VARCHAR(64) PRIMARY KEY,
    source_program_id VARCHAR(64),
    target_program_id VARCHAR(64),
    resource_type   VARCHAR(32),
    severity        VARCHAR(16),
    confidence      NUMERIC,
    evidence        JSONB,
    start_time      TIMESTAMPTZ,
    end_time        TIMESTAMPTZ
);
```

## 15.6 global_optimization_plans

```sql
CREATE TABLE global_optimization_plans (
    id              VARCHAR(64) PRIMARY KEY,
    task_id         VARCHAR(64) NOT NULL,
    topology_version BIGINT NOT NULL,
    plan_version    BIGINT NOT NULL,
    decisions       JSONB NOT NULL,
    expected_benefit JSONB,
    risk_assessment JSONB,
    status          VARCHAR(32),
    created_at      TIMESTAMPTZ NOT NULL
);
```

## 15.7 resource_allocations

```sql
CREATE TABLE resource_allocations (
    id              VARCHAR(64) PRIMARY KEY,
    resource_id     VARCHAR(128) NOT NULL,
    program_id      VARCHAR(64) NOT NULL,
    allocation_type VARCHAR(32),
    allocated_value JSONB NOT NULL,
    source_plan_id  VARCHAR(64),
    version         BIGINT NOT NULL,
    status          VARCHAR(32),
    updated_at      TIMESTAMPTZ NOT NULL
);
```

## 15.8 global_evaluation_results

```sql
CREATE TABLE global_evaluation_results (
    id              VARCHAR(64) PRIMARY KEY,
    task_id         VARCHAR(64) NOT NULL,
    baseline        JSONB NOT NULL,
    result          JSONB NOT NULL,
    constraints_result JSONB NOT NULL,
    fairness_result JSONB,
    confidence      JSONB,
    conclusion      VARCHAR(32),
    created_at      TIMESTAMPTZ NOT NULL
);
```

高频资源指标继续进入 Prometheus 或 ClickHouse，不建议直接将所有时序指标写入 PostgreSQL。

---

# 16. Global Optimization Safety

## 16.1 安全原则

全局优化比单程序优化风险更高。

一个错误的资源决策可能影响多个服务，甚至导致整个集群不可用。

因此必须建立独立的全局安全保护。

## 16.2 风险等级

| 等级 | 操作 | 处理方式 |
|---|---|---|
| R0 | 只读观测 | 自动执行 |
| R1 | 单程序预算内调整 | 可自动灰度 |
| R2 | 多程序资源调整 | 审批后执行 |
| R3 | 节点迁移、资源池调整、关键组件变更 | 严格审批 |

## 16.3 禁止自动执行的操作

默认禁止 Agent：

- 修改 Kubernetes 控制平面资源。
- 修改系统关键组件的资源预留。
- 对关键服务执行未经验证的强制驱逐。
- 同时迁移多个关键副本。
- 修改数据持久性策略。
- 修改消息复制和确认语义。
- 修改数据库一致性和恢复机制。
- 在资源不足时强行扩大资源预算。

这些操作需要单独的权限、策略和审批。

## 16.4 全局回滚

全局变更必须记录：

- 变更前配置。
- 变更后配置。
- 资源拓扑版本。
- 相关 Program。
- 变更依赖。
- 回滚顺序。
- 回滚验证结果。

如果多个 Program 之间存在依赖关系，回滚也必须按照依赖顺序执行。

不能简单地对所有配置执行并行恢复。

## 16.5 故障保护

出现以下情况应自动暂停全局优化：

- 关键 SLO 违反。
- Node NotReady。
- 集群资源严重不足。
- OOM 事件增加。
- 关键组件发生故障。
- 资源拓扑发生重大变化。
- 监控数据缺失。
- 关键指标可信度不足。

必要时进入 D10 的生产回滚流程。

---

# 17. Benchmark 与验证体系

## 17.1 验证目标

需要证明：

1. 可以正确发现资源拓扑。
2. 可以识别真实资源竞争。
3. 可以计算可行的资源分配方案。
4. 可以协调多个 Local Optimizer。
5. 可以改善全局资源效率。
6. 不会破坏关键业务 SLO。
7. 资源分配不会出现严重不公平。
8. 故障发生时可以暂停或回滚。

## 17.2 Benchmark 场景

| 场景 | 测试内容 |
|---|---|
| CPU Contention | 多程序 CPU 竞争 |
| Memory Pressure | 多程序内存压力 |
| Disk IO Contention | 多程序磁盘竞争 |
| Network Contention | 网络带宽竞争 |
| Mixed Workload | CPU、Memory、IO 混合竞争 |
| Workload Burst | 突发负载 |
| Node Failure | 节点故障 |
| Pod Migration | Pod 迁移 |
| Resource Exhaustion | 资源耗尽 |
| Concurrent Optimizer | 多个优化任务并发 |
| SLO Violation | 业务 SLO 触发保护 |
| Rollback | 全局变更回滚 |

## 17.3 评价指标

### 全局效率

- CPU Seconds / Work Unit。
- Memory / Work Unit。
- IO Bytes / Work Unit。
- Infrastructure Cost / Work Unit。

### 业务质量

- Aggregate Throughput。
- Critical Service P99。
- Error Rate。
- Backlog。
- Availability。

### 资源公平性

- Resource Starvation。
- Weighted Allocation Deviation。
- Dominant Resource Share。
- Priority SLO Violation。

### 控制器效率

- Decision Latency。
- Optimization Convergence Time。
- Replan Count。
- Resource Allocation Conflict Count。
- Rollback Success Rate。

## 17.4 对照组设计

至少需要三组：

**A：无优化**

保持原始配置。

**B：独立 Local Optimizer**

每个程序分别优化，不进行全局协调。

**C：Global Optimizer**

多个程序联合优化，并进行资源预算和冲突协调。

比较：

- 全局资源消耗。
- 各程序性能。
- SLO 违反次数。
- 资源公平性。
- 优化成本。
- 稳定性。

只有 C 在全局目标上优于 B，才能证明 D11 的价值。

---

# 18. 技术实现建议

## 18.1 服务拆分

建议新增：

```text
global-optimization-controller
resource-topology-manager
workload-modeler
interference-detector
global-optimizer
resource-allocator
placement-optimizer
coordination-manager
global-slo-guard
```

第一阶段不建议拆成九个独立微服务。

建议先采用模块化单体或少量服务：

1. Global Controller。
2. Resource & Workload Service。
3. Global Optimizer。
4. Resource Execution Service。

等到资源拓扑采集规模、优化任务并发量和团队边界明确后再拆分。

## 18.2 技术栈

| 能力 | 建议技术 |
|---|---|
| 核心服务 | Go |
| 优化算法 | Python |
| 任务编排 | Temporal 或等价工作流引擎 |
| 元数据 | PostgreSQL |
| 时序指标 | Prometheus / ClickHouse |
| 知识检索 | D3 Knowledge Plane |
| 拓扑缓存 | Redis，可选 |
| Kubernetes 集成 | client-go |
| 容器资源采集 | cgroups v2、CRI |
| 系统级观测 | eBPF、perf、PSI |
| 算法求解 | OR-Tools、SciPy、BoTorch 等 |

算法库必须通过独立接口封装，不能让核心服务直接依赖某一种求解器。

## 18.3 推荐接口

```go
type GlobalOptimizer interface {
    BuildGlobalModel(
        ctx context.Context,
        task GlobalOptimizationTask,
    ) (*GlobalOptimizationModel, error)

    DetectInterference(
        ctx context.Context,
        model *GlobalOptimizationModel,
    ) ([]InterferenceResult, error)

    GeneratePlan(
        ctx context.Context,
        model *GlobalOptimizationModel,
    ) (*GlobalOptimizationPlan, error)

    EvaluatePlan(
        ctx context.Context,
        plan *GlobalOptimizationPlan,
    ) (*GlobalEvaluationResult, error)
}
```

资源分配接口：

```go
type ResourceAllocator interface {
    Validate(
        ctx context.Context,
        plan ResourceAllocationPlan,
    ) (*AllocationValidation, error)

    Apply(
        ctx context.Context,
        plan ResourceAllocationPlan,
    ) (*AllocationResult, error)

    GetCurrentState(
        ctx context.Context,
        resourceID string,
    ) (*ResourceState, error)

    Rollback(
        ctx context.Context,
        rollbackPlan ResourceRollbackPlan,
    ) (*RollbackResult, error)
}
```

Local Optimizer 资源协调接口：

```go
type ResourceBudgetClient interface {
    RequestBudget(
        ctx context.Context,
        request ResourceBudgetRequest,
    ) (*ResourceBudgetDecision, error)

    GetBudget(
        ctx context.Context,
        programID string,
    ) (*ResourceBudget, error)

    ReportUsage(
        ctx context.Context,
        usage ResourceUsageReport,
    ) error
}
```

所有接口需要统一超时、幂等、版本和错误码规范。

---

# 19. 研发实施路线

D11 建议分六个阶段实施。

不要一开始就实现完整的全局优化算法。

先解决资源可见性和资源协调，再逐步引入自动决策。

## D11-P1：Resource Topology

**目标：建立全局资源拓扑。**

阅读材料：

- D1：Program Model。
- D2：Adapter SDK。
- D3：Knowledge & Data Plane。
- D4：核心数据模型。
- D10：生产变更和回滚机制。

实现：

1. Resource Entity。
2. Resource Relation。
3. Resource Pool。
4. Kubernetes Topology Adapter。
5. Node/Pod/Container 发现。
6. CPU/Memory/IO 基础采集。
7. Topology Version。
8. 拓扑变更事件。

交付物：

- Resource Topology Service。
- PostgreSQL Schema。
- Kubernetes Adapter。
- Topology API。
- Topology Contract Test。

验收标准：

- 正确发现 Node、Pod、Container。
- 正确建立 Pod → Node 关系。
- 能够发现 Pod 调度和迁移。
- 能够识别 requests、limits 和实际使用量。
- 拓扑变化能够产生新版本。
- 多次同步不会产生重复关系。

本阶段只读，不允许修改生产资源。

## D11-P2：Workload Model & Interference Detection

**目标：识别程序负载特征和资源干扰。**

阅读材料：

- D1：Evaluator。
- D2：Benchmark Contract。
- D3：知识模型。
- D5：Optimization Engine。
- D11 第 5、6 章。

实现：

1. Workload Profile。
2. Workload Classification。
3. PSI 采集。
4. cgroups v2 指标采集。
5. CPU、Memory、IO 竞争分析。
6. Interference Event。
7. 干扰置信度。
8. 对照实验支持。

交付物：

- Workload Modeler。
- Interference Detector。
- Interference API。
- 干扰实验报告。

验收标准：

- 能识别同节点多个程序的资源竞争。
- 能区分相关性与经过实验验证的干扰关系。
- 能识别 CPU Throttling 和 IO Pressure。
- 干扰结果包含证据和置信度。
- 无法归因的事件不得被标记为已验证因果关系。

## D11-P3：Resource Budget & Coordination

**目标：建立 Local 与 Global Optimizer 的资源协调机制。**

阅读材料：

- D1：Agent Runtime 和 Optimization Planner。
- D4：权限和数据模型。
- D10：Change Lock 和 Rollback。
- D11 第 11、16 章。

实现：

1. Resource Budget。
2. Resource Request。
3. Budget Decision。
4. Resource Lease。
5. Fencing Token。
6. Decision Version。
7. 多任务冲突处理。
8. Local Optimizer 接口。

交付物：

- Resource Budget Service。
- Coordination Manager。
- Resource Request API。
- 冲突处理测试。

验收标准：

- 两个 Local Optimizer 同时申请同一资源时不会产生超预算分配。
- 过期 Lease 不能继续执行。
- 旧 Decision Version 不能覆盖新配置。
- 资源申请可以批准、拒绝、降级和延迟。
- 资源使用情况可以持续反馈。

本阶段可以在测试环境执行受控资源变更。

## D11-P4：Global Optimizer MVP

**目标：实现基础全局资源分配算法。**

阅读材料：

- D1：Optimization Planner。
- D5：Optimization Engine。
- D10：Production Policy Engine。
- D11 第 7、8、9 章。

实现：

1. Global Optimization Model。
2. Global Objective。
3. Hard Constraints。
4. Resource Feasibility Checker。
5. Greedy Allocator。
6. LP/MILP 或 CP-SAT 求解接口。
7. Global Evaluation。
8. Plan Version。

交付物：

- Global Optimizer。
- Allocation Planner。
- Global Evaluation API。
- 算法 Benchmark。

验收标准：

- 能生成资源可行的全局方案。
- 不突破节点资源容量。
- 不违反 Program Resource Budget。
- 不突破业务硬约束。
- 同一输入在确定性配置下能够复现决策。
- 不可行方案必须返回明确的约束冲突原因。

## D11-P5：Global Placement & Production Integration

**目标：实现资源放置优化和生产受控执行。**

阅读材料：

- D2：DistributedSystemAdapter。
- D4：RBAC/ABAC。
- D10：完整 Production Rollout。
- D11 第 10、12、16 章。

实现：

1. Placement Optimizer。
2. Node Affinity 分析。
3. Pod Anti-Affinity 分析。
4. Topology Spread 约束。
5. Resource Allocator。
6. Global SLO Guard。
7. 分批变更。
8. 自动暂停和回滚。

交付物：

- Placement Optimizer。
- Kubernetes Resource Adapter。
- Global SLO Guard。
- 生产变更报告。

验收标准：

- 资源放置方案满足拓扑约束。
- 关键业务副本不会被同时破坏。
- 所有生产变更经过 D10 Promotion。
- 关键 SLO 违反可以触发暂停或回滚。
- 回滚后能够验证资源配置恢复。
- 生产执行有完整审计记录。

## D11-P6：Multi-Program RSI & Continuous Optimization

**目标：实现持续多程序协同优化。**

阅读材料：

- D1：Meta-Optimizer。
- D3：Learning Engine。
- D5：Strategy Learning。
- D10：Continuous Optimization。
- D11 全文。

实现：

1. 多程序联合搜索。
2. 动态资源预算。
3. 工作负载预测。
4. 干扰模型更新。
5. 在线策略选择。
6. MPC 实验性支持。
7. 多集群资源池。
8. 全局优化知识沉淀。

交付物：

- Multi-Program Optimizer。
- Global Strategy Learning。
- 多程序联合优化 Benchmark。
- 持续优化报告。

验收标准：

- 全局优化结果优于独立 Local Optimizer 基线。
- 资源分配没有长期饥饿。
- 关键业务 SLO 不被破坏。
- 负载变化后可以重新规划。
- 优化决策可追溯、可复现。
- 失败实验不会污染已验证知识。

每个阶段完成后必须暂停，提交变更文件、测试报告、接口变化、未解决问题和下一阶段准备情况，等待人工批准后才能进入下一阶段。

---

# 20. D11 与 D1～D10 的关系

D11 不是独立于原有平台的新系统，而是对现有 RSI 架构的扩展。

| 文档 | 主要职责 | 与 D11 的关系 |
|---|---|---|
| D1 RSI Core | Agent、任务、搜索和优化核心 | Global Optimizer 调用其 Local Optimizer 能力 |
| D2 Adapter SDK | 程序接入和执行能力 | 扩展资源拓扑及基础设施 Adapter |
| D3 Knowledge Plane | 知识沉淀与检索 | 保存干扰模型和全局优化经验 |
| D4 Control Plane | 数据模型、权限、API | 增加全局任务和资源对象 |
| D5 Optimization Engine | 搜索和多目标优化 | 提供全局优化算法基础 |
| D6～D9 | 平台其他设计能力 | 按各自职责提供依赖 |
| D10 Production Rollout | 生产晋级、灰度和回滚 | 全局变更复用生产安全闭环 |
| D11 Global Optimization | 多程序协同和资源调度 | 新增全局优化层 |

---

# 21. 最终架构结论

D11 引入 Global Optimizer 后，整个 RSI 平台将形成两级优化体系：

```text
                 RSI Platform
                      |
          +-----------+-----------+
          |                       |
          v                       v
    Global Optimizer         Knowledge Plane
          |
          +-----------------------+
          |                       |
          v                       v
    Resource Optimizer      Placement Optimizer
          |
          v
    Resource Budget
          |
    +-----+------+------+
    |            |      |
    v            v      v
 Local A      Local B  Local C
 Optimizer    Optimizer Optimizer
    |            |      |
    v            v      v
 Pulsar       StarRocks  Other Programs
```

核心职责划分：

**Local Optimizer：**

解决程序内部效率问题。

**Global Optimizer：**

解决多个程序之间的资源竞争、预算分配、部署放置和全局性能问题。

**Resource Allocator：**

将全局决策转化为实际资源变更。

**Global SLO Guard：**

保护全局业务质量。

**D10 Production Plane：**

负责生产审批、灰度、监控和回滚。

最终形成：

- 单程序自动调优。
- 多程序协同优化。
- 集群级资源调度。
- 多集群资源池优化。
- 全局持续自我改进。

这使 RSI 平台从一个通用的程序性能调优工具，升级为一个能够同时优化程序内部实现、运行参数、资源分配和基础设施部署的全局自优化平台。

**最重要的架构原则：Local Optimizer 决定程序如何更高效地使用资源，Global Optimizer 决定多个程序如何合理地共享资源。两者通过 Resource Budget、Optimization Contract 和统一的生产安全闭环协同工作。**