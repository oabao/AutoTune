# ⚠️ 未采纳的技术选型提案（原 V1.6 §4 / §6 / §7）

> ⚠️ **本文件是「未采纳的技术选型提案」，不得作为架构依据。**
>
> 以下技术与代码事实**不符**：
>
> | 文档写的 | 代码事实 |
> |---|---|
> | NATS JetStream 作为消息中间件（§6.1，出现 13 次） | `go.mod` **零依赖**，全仓 `nats` **零命中** |
> | ClickHouse 存指标（§7.3） | **零依赖**；指标实际进 PostgreSQL |
> | RustFS / S3 存产物（§7.4） | 无任何对象存储 SDK |
> | 向量检索做知识召回（§7.5） | 无向量库依赖 |
> | Agent Runtime 用 Python（§4.3） | Agent 是 **Go**（`internal/agent/agent.go`） |
> | 多服务拆分部署（§4.1） | 实际是**单体 `rsi-web` + `rsi-worker` 两个 Go 二进制** |
>
> **实际技术栈**：Go + PostgreSQL + GORM + Gin，单体 `rsi-web` + `rsi-worker` 两个二进制。
>
> **保留这份文件的原因**：它是当时的完整技术论证（为什么选 NATS、为什么分三库）。
> 将来若要引入消息中间件或列式存储，这些论证仍有参考价值 —— 但**必须先补 ADR**，
> 不能直接照它实现。原 V1.6 全文见同目录 `总体技术架构、服务拆分与分布式部署设计.md`。

---

## 以下为原 V1.6 §4 技术栈最终建议、§6 消息系统、§7 数据架构原文

# 4. 技术栈最终建议

## 4.1 核心技术选型

| 层级 | 推荐技术 | 选择原因 |
|---|---|---|
| 前端 | React + TypeScript | 复杂任务工作台 |
| UI | Ant Design | 企业管理控制台 |
| 图表 | ECharts | 性能和资源趋势 |
| API | Go + Gin / Echo | 控制面和调度 |
| 内部 RPC | gRPC | 服务间结构化通信 |
| Agent Runtime | Python | AI 和优化算法生态 |
| Agent Workflow | LangGraph 或自研状态机编排 | 长任务状态管理 |
| Model Gateway | LiteLLM 或兼容接口 | 模型统一接入 |
| 消息系统 | NATS JetStream | 任务事件和异步通信 |
| 元数据 | PostgreSQL | 事务和关系数据 |
| 时序分析 | ClickHouse | 大规模指标和实验数据 |
| 对象存储 | S3 / RustFS | Profile、日志和构建产物 |
| 向量检索 | pgvector 起步 | 知识向量检索 |
| 缓存 | Redis（可选） | 热数据和短期缓存 |
| 部署 | Kubernetes | 多 Worker 和服务管理 |
| 监控 | Prometheus + Grafana | 平台自身观测 |
| 日志 | Loki / Elasticsearch | 日志检索 |
| Trace | OpenTelemetry | 分布式调用追踪 |

上述是推荐组合，不是必须全部采用的技术清单。

例如，MVP 阶段可以先不部署 Redis，直接使用 PostgreSQL 和 NATS；也可以先不部署独立向量数据库。

## 4.2 为什么控制面推荐 Go

Control Plane 的主要任务是：

- HTTP API。
- 数据库事务。
- 权限检查。
- 任务状态管理。
- 消息收发。
- Worker 调度。
- 并发任务控制。

这些工作适合 Go。

## 4.3 为什么 Agent Runtime 推荐 Python

Agent Runtime 的主要任务是：

- LLM 调用。
- Agent 工作流。
- 优化算法。
- 贝叶斯优化。
- 遗传算法。
- 数据分析。
- Profile 解析。
- 统计评价。

Python 生态更成熟。

不建议为了语言统一强制全部使用 Go。

## 4.4 为什么 Worker 不使用一个通用大镜像

不同语言的工具链差异很大。

建议采用：

```text
Worker Base Image
    |
    +-- worker-go
    |
    +-- worker-cpp
    |
    +-- worker-java
    |
    +-- worker-python
    |
    +-- worker-rust
    |
    +-- worker-pulsar
    |
    +-- worker-starrocks
```

每种 Worker 镜像包含对应工具链和 Profiler。

例如：

Go Worker：

- Go Toolchain。
- pprof。
- go test。
- staticcheck。

C++ Worker：

- Clang / GCC。
- CMake / Ninja。
- perf。
- Heaptrack。
- Sanitizers。

Java Worker：

- JDK。
- Maven / Gradle。
- JFR。
- async-profiler。

领域 Worker 可以基于语言 Worker 组合扩展。

---



# 6. 消息系统与事件驱动架构

## 6.1 为什么选择 NATS JetStream

RSI 中有大量异步操作：

- 创建优化任务。
- 启动 Agent Workflow。
- 提交实验。
- Worker 分配。
- 实验状态变更。
- Benchmark 完成。
- Candidate 评价。
- 知识沉淀。
- 审批通知。

这些操作不适合全部通过同步 RPC 串联。

NATS JetStream 可以承担任务事件和异步消息传递。

但需要明确：JetStream 提供持久化消息和消费确认能力，不意味着整个业务流程天然具备端到端 Exactly-once。

业务操作必须自行实现幂等。

## 6.2 Topic 规划

建议统一使用事件主题命名：

```text
rsi.control.task.created
rsi.control.task.cancelled

rsi.agent.workflow.started
rsi.agent.workflow.completed
rsi.agent.workflow.failed

rsi.experiment.created
rsi.experiment.scheduled
rsi.experiment.started
rsi.experiment.completed
rsi.experiment.failed

rsi.candidate.generated
rsi.candidate.evaluated
rsi.candidate.approved

rsi.knowledge.experiment.persisted

rsi.delivery.created
rsi.delivery.approved
rsi.delivery.completed
```

实际 NATS Subject 不需要直接照搬所有层级，可以按业务域和消费模式调整。

## 6.3 事件模型

统一事件结构：

```json
{
  "event_id": "evt-001",
  "event_type": "experiment.completed",
  "event_version": 1,

  "organization_id": "org-001",
  "project_id": "project-001",
  "task_id": "task-001",
  "experiment_id": "experiment-001",

  "occurred_at": "2026-11-26T10:00:00Z",

  "producer": "experiment-worker",

  "payload": {
    "status": "SUCCESS",
    "artifact_id": "artifact-001"
  }
}
```

建议使用 CloudEvents 思路统一事件元数据，但业务 Payload 仍由 RSI 自己定义。

## 6.4 Outbox 模式

必须解决数据库提交成功但消息发送失败的问题。

例如：

```text
Create Optimization Task
          |
          v
PostgreSQL Transaction
    |
    +-- Insert Task
    |
    +-- Insert Outbox Event
    |
    v
Commit
    |
    v
Outbox Publisher
    |
    v
NATS JetStream
```

这样能够避免 Task 已创建但 Agent 没有收到事件的情况。

消费端需要维护 Inbox 或业务幂等记录。

## 6.5 任务幂等

每个异步任务需要具有：

- task_id。
- job_id。
- attempt。
- idempotency_key。
- execution_version。

同一个 Job 被重复投递时，不能重复创建多个实际实验。

对于 Benchmark 这种有副作用的操作，应通过 Experiment ID 和执行 Attempt 控制重复执行。

---

# 7. 数据架构与存储分工

## 7.1 总体数据分层

```text
                  RSI Application
                         |
          +--------------+--------------+
          |              |              |
          v              v              v
      PostgreSQL     ClickHouse      RustFS/S3
          |              |              |
     Business Data   Metrics Data   Artifact Data
          |              |              |
          +--------------+--------------+
                         |
                         v
                    Knowledge
```

## 7.2 PostgreSQL

负责：

- Organization。
- Project。
- Program。
- Program Version。
- Optimization Task。
- Candidate 元数据。
- Experiment 元数据。
- Approval。
- Delivery。
- Audit。
- Strategy Version。
- Outbox / Inbox。
- Workflow Checkpoint。

这是平台的核心事务数据库。

建议业务主数据采用 PostgreSQL，避免将 ClickHouse 当作任务状态数据库。

## 7.3 ClickHouse

负责：

- CPU 指标。
- Memory 指标。
- Benchmark 原始指标。
- Profile 汇总数据。
- Worker 资源指标。
- Experiment 时序数据。
- Candidate 性能对比。
- 平台自身运行指标。

不建议把每个采样点都写进 PostgreSQL。

例如：

一个 Worker 每秒采集多个指标，多个 Worker 并行执行实验，长期保存会产生大量数据。

ClickHouse 更适合承担分析型数据存储。

## 7.4 RustFS / S3

负责存放：

- 源码归档。
- Git Patch。
- 编译产物。
- Docker 镜像构建产物。
- CPU Profile。
- Heap Profile。
- Flamegraph。
- Benchmark 原始输出。
- 实验日志。
- 优化报告。
- 数据集快照。

数据库只保存 Artifact 元数据和对象引用，不保存大型二进制内容。

## 7.5 向量检索

第一阶段使用 PostgreSQL + pgvector 即可。

知识检索需要结合：

- 结构化字段过滤。
- 关键词检索。
- 向量相似度。
- 版本兼容性。
- 证据等级。

不能只按照向量相似度返回优化建议。

当知识量、并发或检索复杂度增加后，再评估独立向量数据库。

## 7.6 数据保留策略

| 数据 | 建议保留方式 |
|---|---|
| Task 元数据 | 长期 |
| Candidate 元数据 | 长期 |
| Experiment 元数据 | 长期 |
| 高频指标 | 热数据保留，之后降采样 |
| 原始 Profile | 按项目策略保留 |
| Build Artifact | 按版本和保留策略 |
| 日志 | 分级保留 |
| 最终报告 | 长期 |
| 审计记录 | 按合规要求保留 |

必须支持数据集和 Artifact 的 Hash 校验。

---

