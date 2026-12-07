# RSI 五平面架构与服务拆分

> **来源**：从 `总体技术架构、服务拆分与分布式部署设计.md`（V1.6）§2「五平面整合架构」+ §3「服务拆分设计」逐字抽取。
> 抽取时间：2026-12-07。原文件已归档至 `docs/archive/superseded/`。
>
> **为什么只抽这两章**：原 V1.6 的 §4/§6/§7（技术栈、消息中间件、存储分工）描述的技术
> **与代码事实完全不符**（NATS/ClickHouse/RustFS/Python Agent Runtime 均未落地），
> 已单独隔离为 `docs/archive/superseded/tech-stack-proposal.md`。
> 五平面划分与服务拆分原则**与实现一致**，因此保留为权威依据。
>
> **效力**：架构层依据。与代码冲突时以代码为准；本文件描述的是「分几层、边界在哪」，
> 不描述「用什么技术实现」。

---

# 2. RSI 平台总体技术架构

## 2.1 五平面整合架构

前面设计的五个平面在这里整合为一个完整系统。

```text
+------------------------------------------------------------------+
|                         User / Developer                         |
+------------------------------------------------------------------+
                                |
                                v
+------------------------------------------------------------------+
|                         CONTROL PLANE                            |
|                                                                  |
|  Web UI | API Gateway | Project | Task | Approval | Audit       |
|                                                                  |
|  Identity / RBAC / Quota / Notification / Integration           |
+------------------------------------------------------------------+
                                |
                    REST / gRPC / Events
                                |
                                v
+------------------------------------------------------------------+
|                         RSI INTELLIGENCE                         |
|                                                                  |
|  +-------------------- RSI Core -----------------------------+   |
|  | Goal Manager       | Program Model                       |   |
|  | Optimization Plan  | Candidate Manager                   |   |
|  | Agent Runtime      | Experiment Manager                  |   |
|  | Evaluator          | Meta-Optimizer                      |   |
|  +-----------------------------------------------------------+   |
|                                                                  |
|  Planner | Analyst | Hypothesis | Optimizer | Evaluator          |
+------------------------------------------------------------------+
                |                            |
                |                            |
                v                            v
+-------------------------------+  +-------------------------------+
|        ADAPTER PLANE          |  |       EXPERIMENT PLANE        |
|                               |  |                               |
| Generic Adapter               |  | Experiment Scheduler          |
| Language Adapter              |  | Worker Manager                |
| Domain Adapter                |  | Sandbox Manager               |
|                               |  | Build / Test / Benchmark      |
| Go / C++ / Java / Python / Rust|  | Profiler / Validator          |
|                               |  | Resource Monitor              |
| Pulsar / StarRocks / Kafka     |  | Artifact Collector            |
+-------------------------------+  +-------------------------------+
                |                            |
                +-------------+--------------+
                              |
                              v
+------------------------------------------------------------------+
|                       KNOWLEDGE & DATA PLANE                     |
|                                                                  |
| PostgreSQL | ClickHouse | RustFS / S3 | Vector Index             |
|                                                                  |
| Program Knowledge | Experiment Knowledge | Strategy Knowledge   |
|                                                                  |
| Raw Artifacts | Metrics | Profile | Source Patch | Reports        |
+------------------------------------------------------------------+
                              |
                              v
+------------------------------------------------------------------+
|                     INFRASTRUCTURE LAYER                         |
|                                                                  |
| Kubernetes | Container Runtime | NATS JetStream | Model Gateway |
| Monitoring | Logging | Secret Management | CI/CD                 |
+------------------------------------------------------------------+
```

需要注意：Adapter Plane 和 Experiment Plane 在逻辑上是独立模块，但实际执行时 Adapter 通常运行在 Experiment Worker 内部。

Adapter 定义如何理解和操作程序；Worker 提供隔离的执行环境。

## 2.2 核心数据流

一个完整优化任务的数据流：

```text
User
 |
 | Create Optimization Task
 v
Control Plane
 |
 | Create Task
 v
RSI Core
 |
 | Analyze Program
 v
Program Model
 |
 | Retrieve Historical Knowledge
 v
Knowledge Plane
 |
 | Generate Optimization Plan
 v
Planner Agent
 |
 | Generate Candidate
 v
Optimizer Agent
 |
 | Submit Experiment Job
 v
Experiment Manager
 |
 | Schedule
 v
Worker Scheduler
 |
 | Execute
 v
Worker + Adapter
 |
 +---- Build
 |
 +---- Test
 |
 +---- Profile
 |
 +---- Benchmark
 |
 +---- Correctness Validation
 |
 v
Experiment Result
 |
 v
Evaluator
 |
 +---- Reject
 |
 +---- Retry
 |
 +---- Accept
 |
 v
Candidate Manager
 |
 v
Knowledge Plane
 |
 v
Control Plane
 |
 v
User
```

整个流程由任务状态机驱动，不依赖某个 Agent 持续占用进程等待下一步。

---

# 3. 服务拆分设计

## 3.1 第一阶段：模块化单体 + 独立运行时

建议第一阶段将 Control Plane 和 RSI Core 的管理逻辑整合到一个主服务中，但保留清晰的模块边界。

独立部署：

1. Web Frontend。
2. Control/RSI API Service。
3. Agent Runtime。
4. Experiment Scheduler。
5. Worker。
6. Model Gateway。
7. Data Services。

这样可以避免过早微服务化，同时让最需要独立扩展的部分能够独立运行。

## 3.2 服务清单

| 服务 | 第一阶段部署形态 | 核心职责 |
|---|---|---|
| Web Frontend | 独立 Deployment | 用户交互 |
| Control API | 模块化单体 | 项目、任务、权限、审批 |
| RSI Core | Control API 内部模块或独立进程 | 优化任务管理 |
| Agent Runtime | 独立 Deployment | Agent 编排和推理 |
| Experiment Scheduler | 独立 Deployment | 实验调度 |
| Worker Manager | Scheduler 内部模块 | Worker 生命周期 |
| Worker | 独立 Pod / VM | 实验执行 |
| Adapter Runtime | Worker 内部组件 | 程序适配 |
| Model Gateway | 独立服务或外部模型服务 | 模型路由和调用 |
| Event Gateway | 独立服务 | 内部事件到前端推送 |
| Knowledge Service | 初期内部模块 | 知识检索和写入 |
| Artifact Service | 独立服务或对象存储接口 | Artifact 管理 |

## 3.3 后续拆分目标

当业务规模增加后，可以逐步拆分为：

```text
control-api
identity-service
project-service
program-service
optimization-service
approval-service
agent-runtime
model-gateway
adapter-registry
experiment-scheduler
worker-manager
knowledge-service
artifact-service
event-gateway
billing-service
```

但不是每个模块都需要独立数据库。

建议先使用领域边界和独立数据访问层，待服务规模、团队规模和性能瓶颈明确后再拆分。

## 3.4 服务拆分原则

满足以下条件时才考虑独立部署：

- 具有独立的资源扩展需求。
- 具有独立的故障隔离需求。
- 具有稳定且明确的服务接口。
- 有独立的数据生命周期。
- 有明确的团队维护边界。
- 拆分收益大于通信和运维成本。

例如：

Agent Runtime 需要 GPU 或大量内存时，应独立部署。

Worker 需要独占 CPU 和内存时，必须独立部署。

Project Service 如果只是普通 CRUD，初期没有必要单独部署。

---

