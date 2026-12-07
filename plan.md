# RSI 通用程序自动调优平台
# AI 驱动开发执行计划（AI-Driven Development Execution Plan）

**版本：V1.0**

**开发模式：AI Coding Agent 分阶段自主执行**

**项目目标：** 将 RSI 自动调优平台的设计文档转化为可执行的研发任务，由 AI Coding Agent 按阶段阅读设计、分析代码、实现功能、执行测试、修复问题并提交阶段验收报告。

---

# 第一部分：开发执行总则

## 1. 项目目标

本项目不是让 AI 从零自由设计一个 RSI 平台，而是要求 AI 严格依据已经完成的架构设计和模块设计，分阶段实现一个通用程序自动调优平台。

平台需要具备：

1. 任意程序接入能力。
2. 程序运行环境识别能力。
3. 性能指标采集能力。
4. 自动 Benchmark 能力。
5. 自动生成优化候选能力。
6. 自动执行优化实验能力。
7. 正确性和性能独立评价能力。
8. 多目标优化能力。
9. 优化知识沉淀能力。
10. 生产灰度和自动回滚能力。
11. 多程序协同优化能力。
12. RSI 自身优化策略进化能力。

Pulsar 和 StarRocks 是首批领域验证对象，不是平台的技术边界。

## 2. AI 开发执行原则

### 2.1 设计优先原则

AI 必须先阅读当前阶段要求的设计材料，再开始编写代码。

不允许仅凭阶段标题自行设计实现方案。

如果设计文档之间存在冲突：

1. 优先检查是否有更新版本。
2. 识别冲突涉及的模块。
3. 保留已有核心架构约束。
4. 生成设计冲突报告。
5. 未解决关键冲突之前，不得自行采用破坏兼容性的方案。

### 2.2 增量开发原则

AI 必须按阶段完成任务。

每个阶段必须经过：

```text
READ_DESIGN
    ↓
INSPECT_REPOSITORY
    ↓
ANALYZE_REQUIREMENTS
    ↓
CREATE_IMPLEMENTATION_PLAN
    ↓
IMPLEMENT
    ↓
RUN_TESTS
    ↓
FIX_FAILURES
    ↓
RUN_REGRESSION_TESTS
    ↓
GENERATE_ACCEPTANCE_REPORT
    ↓
STAGE_ACCEPTED
```

不得在当前阶段验收失败时直接开始后续阶段。

### 2.3 通用性原则

RSI Core 不允许依赖 Pulsar、StarRocks 的具体实现。

所有领域差异必须通过 Adapter、Manifest、Domain Knowledge 和统一协议实现。

### 2.4 可测试性原则

每一个功能都必须有对应的测试。

包括：

- Unit Test。
- Integration Test。
- Contract Test。
- End-to-End Test。
- Failure Recovery Test。
- Performance Test。

不能只编译成功就认为任务完成。

### 2.5 安全原则

AI 生成的代码、Shell 命令、构建脚本和实验程序均视为不可信输入。

所有目标程序的执行必须经过受控 Worker 和 Sandbox。

AI Agent 不允许：

- 直接操作生产环境。
- 直接修改生产配置。
- 绕过 Evaluator。
- 修改正确性硬约束。
- 修改安全策略。
- 自行批准生产变更。
- 将未验证的优化结论写入已验证知识库。

### 2.6 不允许虚假完成

以下情况均不得标记为完成：

- 只创建接口，没有实现。
- 只实现 Mock，没有真实执行路径。
- 测试被跳过。
- 测试失败但没有说明。
- 用固定返回值模拟真实指标。
- 用硬编码数据冒充程序发现结果。
- 生产功能仅有 API，没有真实部署和回滚逻辑。

如果外部依赖、运行环境或测试资源暂时不可用，必须标记为 BLOCKED，并明确缺少的条件。

---

# 第二部分：已有设计材料及阅读顺序

所有 AI Agent 在开发前必须读取与当前阶段相关的设计文档。

以下文档是本项目的设计依据。

## 3. 已有设计文档目录

| 编号 | 设计材料 | 主要内容 | 阅读用途 |
|---|---|---|---|
| D01 | RSI 平台总体架构设计 | 平台定位、整体架构、模块边界 | 全局理解 |
| D02 | RSI Core 内部架构与 Agent 协作机制 V1.2 | Core、Agent、Planner、Evaluator、Meta-Optimizer | 智能优化引擎 |
| D03 | Adapter SDK 与通用程序接入体系 | Generic / Language / Domain Adapter | 程序接入 |
| D04 | Experiment Plane 与分布式实验执行平台 V1.3 | Worker、Sandbox、Benchmark、实验生命周期 | 实验执行 |
| D05 | Knowledge & Data Plane | 知识模型、知识存储、检索、学习 | 知识系统 |
| D06 | Control Plane 与产品化交互体系 | 核心对象、数据库、API、状态机、权限 | 平台基础设施 |
| D07 | Optimization Engine 详细设计 | 搜索空间、算法、候选管理、多目标优化 | 自动搜索 |
| D08 | 平台整体部署架构与服务拆分设计 | 服务部署、依赖关系、运行架构 | 工程落地 |
| D09 | 统一对象、状态机与接口协议设计 | 数据协议、任务状态、事件协议 | 模块集成 |
| D10 | Production Deployment & Closed-loop Rollout V2.0 | 晋级、审批、灰度、监控、回滚 | 生产闭环 |
| D11 | Multi-Program Optimization & Global Resource Optimization V2.1 | 多程序协同、资源拓扑、全局优化 | 全局资源优化 |

说明：

- 上述编号用于 AI 开发任务引用。
- 如果实际设计材料以聊天记录、文档文件或其他形式保存，AI 应先检索对应材料。
- 如果某份设计尚未形成完整独立文档，不得伪造其内容；应从已有设计记录中提取，或者将缺失部分列为设计补全任务。
- 文档标题、版本和设计内容应在项目仓库中建立索引，避免后续 Agent 无法找到材料。

## 4. 设计文档固化任务

正式开发前，AI 必须建立项目设计知识目录：

```text
docs/
├── architecture/
│   ├── 01-overall-architecture.md
│   ├── 02-core-agent-architecture.md
│   ├── 03-adapter-sdk.md
│   ├── 04-experiment-plane.md
│   ├── 05-knowledge-data-plane.md
│   ├── 06-control-plane.md
│   ├── 07-optimization-engine.md
│   ├── 08-deployment-architecture.md
│   ├── 09-api-state-protocol.md
│   ├── 10-production-rollout.md
│   └── 11-global-optimization.md
├── development/
├── decisions/
└── acceptance/
```

AI 必须完成：

1. 查找已有设计材料。
2. 将材料整理为上述文档。
3. 保留原始设计中的重要约束和接口。
4. 记录材料来源和版本。
5. 建立设计文档索引。
6. 识别设计缺口和冲突。

**禁止为了整理文档而擅自改变已经确定的架构决策。**

---

# 第三部分：项目阶段执行计划

建议按照 10 个开发阶段执行。

其中 P0～P7 构成通用自动调优平台的核心建设，P8 和 P9 分别完善全局优化和自我进化能力。

## P0：设计文档整理与项目工程初始化

**建议周期：1～2 周**

### 5.1 AI 必须阅读的材料

- D01：总体架构。
- D02：RSI Core。
- D03：Adapter SDK。
- D04：Experiment Plane。
- D05：Knowledge & Data Plane。
- D06：Control Plane。
- D07：Optimization Engine。
- D08：部署架构。
- D09：对象和接口协议。

此阶段要求 AI 阅读全部基础设计材料。

### 5.2 AI 开发任务

**Task P0-01：设计材料整理**

- 搜集已有 RSI 设计。
- 整理为 Markdown 文档。
- 建立文档索引。
- 生成模块依赖关系。
- 生成设计冲突清单。
- 生成尚未定义的接口清单。

**Task P0-02：项目工程初始化**

建立代码仓库结构：

```text
rsi/
├── cmd/
│   ├── rsi-server/
│   ├── rsi-worker/
│   └── rsi-cli/
├── internal/
│   ├── controlplane/
│   ├── program/
│   ├── adapter/
│   ├── experiment/
│   ├── optimizer/
│   ├── evaluator/
│   ├── candidate/
│   ├── knowledge/
│   ├── production/
│   └── globaloptimizer/
├── sdk/
│   ├── adapter-python/
│   └── adapter-go/
├── api/
├── schemas/
├── migrations/
├── deployments/
├── examples/
├── tests/
└── docs/
```

具体目录允许根据现有技术栈调整，但必须保持模块职责清晰。

**Task P0-03：工程规范**

建立：

- 代码格式规范。
- 单元测试规范。
- API 版本规范。
- 数据库迁移规范。
- 日志规范。
- 错误码规范。
- 配置管理规范。
- Git 分支和提交规范。
- CI 基础流水线。

**Task P0-04：架构基线**

生成：

- C4 Context Diagram。
- Container Diagram。
- 模块依赖图。
- 核心数据流图。
- 部署拓扑图。

### 5.3 交付物

- 完整设计文档目录。
- 项目代码仓库。
- 工程目录。
- 技术选型记录。
- 架构图。
- CI 基础流水线。
- 设计缺口清单。

### 5.4 验收标准

- 所有已知设计材料均有归档或来源记录。
- 设计文档索引完整。
- 模块职责没有明显冲突。
- 项目能够成功构建。
- CI 能够执行基础代码检查和测试。
- 数据库迁移框架可以运行。
- 开发环境能够一键启动基础服务。

未通过本阶段，不允许开始业务模块大规模开发。

---

## P1：Control Plane 与核心数据模型

**建议周期：3～4 周**

### 6.1 AI 必须阅读的材料

必读：

- D01：总体架构。
- D06：Control Plane。
- D08：部署架构。
- D09：统一对象、状态机和接口协议。

辅助：

- D02：RSI Core。
- D03：Adapter SDK。

### 6.2 AI 开发任务

**Task P1-01：核心数据模型**

实现：

- Organization。
- Project。
- Program。
- ProgramVersion。
- Workload。
- CorrectnessContract。
- OptimizationGoal。
- OptimizationTask。
- Candidate。
- Experiment。
- ExperimentAttempt。
- Evaluation。
- Artifact。
- Adapter。

**Task P1-02：数据库实现**

使用 PostgreSQL。

实现：

- Schema。
- Migration。
- ORM 或 Repository。
- 事务边界。
- 唯一性约束。
- 索引。
- 乐观锁。
- 数据版本管理。

**Task P1-03：核心 API**

实现：

- Project API。
- Program API。
- ProgramVersion API。
- Workload API。
- Goal API。
- Task API。
- Candidate API。
- Experiment API。

**Task P1-04：状态机**

实现：

- Task 状态机。
- Candidate 状态机。
- Experiment 状态机。
- 状态转换合法性检查。
- 非法状态转换拒绝。
- 重复请求幂等处理。

**Task P1-05：权限体系**

实现：

- 用户认证。
- RBAC。
- 项目级权限。
- API 权限。
- 操作审计。

### 6.3 验收标准

- 核心对象全部具备数据库模型。
- Migration 可以从空数据库完整初始化。
- API 支持创建、查询、更新和必要的状态变更。
- 状态机能够拒绝非法转换。
- 重复提交不会生成重复业务对象。
- 权限隔离测试通过。
- 所有 API 均具备集成测试。
- 服务重启后任务和实验状态不丢失。

### 6.4 阶段完成报告

AI 必须生成：

```text
P1_ACCEPTANCE_REPORT.md
```

至少包括：

- 完成的模块。
- API 清单。
- 数据库表清单。
- 状态机测试结果。
- 权限测试结果。
- 未完成任务。
- 已知问题。

---

## P2：Generic Adapter SDK 与程序接入

**建议周期：3～4 周**

### 7.1 AI 必须阅读的材料

必读：

- D03：Adapter SDK。
- D01：总体架构。
- D06：Control Plane。
- D09：接口协议。

辅助：

- D04：Experiment Plane。
- D08：部署架构。

### 7.2 AI 开发任务

**Task P2-01：Adapter Manifest**

实现统一 Manifest：

- Adapter ID。
- Adapter Version。
- Supported Program Types。
- Supported Languages。
- Capability Level。
- Supported Operations。
- Parameter Schema。
- Metric Schema。
- Runtime Requirements。

**Task P2-02：Generic Adapter SDK**

实现：

- describe。
- discover。
- validate_environment。
- inspect。
- discover_parameters。
- apply_configuration。
- start。
- stop。
- health_check。
- collect_metrics。
- benchmark。
- validate_correctness。

**Task P2-03：Adapter Registry**

实现：

- Adapter 注册。
- Adapter 版本管理。
- Adapter 能力管理。
- Adapter 兼容性验证。
- Adapter Contract Test。

**Task P2-04：通用 Go 程序适配**

创建独立 Go 示例程序。

要求支持：

- 参数配置。
- 运行指标。
- 可重复工作负载。
- 正确性验证。
- 启动和停止。
- 程序版本识别。

**Task P2-05：Language Adapter 基础能力**

优先实现 Go。

后续为 C/C++、Java、Python、Rust 预留扩展接口，不要求本阶段全部完成。

### 7.3 验收标准

- 一个新程序无需修改 RSI Core 就能接入。
- Adapter Manifest 能描述程序能力。
- Adapter Contract Test 全部通过。
- 能够完成程序发现和参数发现。
- 能够采集 CPU、Memory 和基础业务指标。
- 能够通过 Adapter 修改配置。
- 能够验证配置是否生效。
- Go 示例程序完成端到端接入。

---

## P3：Experiment Plane 与 Worker 执行体系

**建议周期：4～5 周**

### 8.1 AI 必须阅读的材料

必读：

- D04：Experiment Plane V1.3。
- D03：Adapter SDK。
- D06：Control Plane。
- D09：状态和接口协议。

辅助：

- D08：部署架构。
- D02：RSI Core。

### 8.2 AI 开发任务

**Task P3-01：Worker Manager**

实现：

- Worker 注册。
- Worker 心跳。
- Worker 能力识别。
- Worker 调度。
- Worker 故障检测。
- Worker 任务恢复。

**Task P3-02：Sandbox**

实现资源和执行隔离：

- CPU。
- Memory。
- Disk。
- PID。
- Network。
- Filesystem。
- Execution Timeout。

**Task P3-03：Experiment Manager**

实现实验生命周期：

```text
CREATED
  ↓
PREPARING
  ↓
ENVIRONMENT_CHECK
  ↓
BUILDING
  ↓
CORRECTNESS_PRECHECK
  ↓
WARMUP
  ↓
RUNNING
  ↓
COLLECTING
  ↓
CORRECTNESS_POSTCHECK
  ↓
COMPLETED
```

**Task P3-04：Benchmark Engine**

实现：

- Dataset Preparation。
- Workload Execution。
- Warmup。
- Benchmark。
- Metrics Collection。
- Result Upload。
- Experiment Reproduction。

**Task P3-05：Artifact Manager**

保存：

- 程序版本。
- 配置文件。
- 源码补丁。
- 构建产物。
- 日志。
- Profile。
- Benchmark 结果。

### 8.3 验收标准

- 能够创建和执行实验。
- Worker 能够自动领取任务。
- Worker 故障不会造成任务永久卡住。
- 超出资源限制能够终止实验。
- 实验结果能够完整关联输入和输出。
- 能够执行固定工作负载。
- 能够完成实验前后正确性检查。
- 同一个实验定义可以重复执行。
- Sandbox 安全测试通过。

---

## P4：RSI Core 与 Optimization Engine

**建议周期：5～7 周**

### 9.1 AI 必须阅读的材料

必读：

- D02：RSI Core 内部架构与 Agent 协作机制。
- D07：Optimization Engine。
- D06：Control Plane。
- D09：对象和状态协议。

辅助：

- D03：Adapter SDK。
- D04：Experiment Plane。
- D05：Knowledge & Data Plane。

### 9.2 AI 开发任务

**Task P4-01：Goal Manager**

实现：

- 优化目标解析。
- Objective。
- Constraints。
- Workload。
- Budget。
- Goal Validation。

**Task P4-02：Program Analyzer**

实现程序信息分析：

- 程序结构。
- 运行环境。
- 参数空间。
- 性能指标。
- 资源瓶颈。
- 可优化范围。

**Task P4-03：Agent Runtime**

实现：

- Planner Agent。
- Analyst Agent。
- Hypothesis Agent。
- Optimizer Agent。
- Experiment Agent。
- Evaluator Agent。

Agent 必须通过平台工具执行任务，不能直接访问数据库或 Worker 宿主机。

**Task P4-04：Search Space Builder**

支持：

- Continuous。
- Integer。
- Categorical。
- Boolean。
- Ordinal。
- Conditional。
- Derived。
- Structured。
- Source Transformation。

实现参数依赖和约束求解。

**Task P4-05：Search Engine**

第一批实现：

- Grid Search。
- Random Search。

第二批实现：

- TPE 或 Bayesian Optimization。
- Latin Hypercube Sampling。

第三批实现：

- Evolutionary Search。
- NSGA-II。
- LLM-guided Search。

**Task P4-06：Candidate Manager**

实现：

- 候选生成。
- 候选版本。
- 父子关系。
- 参数差异。
- 源码差异。
- 候选排序。
- Pareto Front。

**Task P4-07：Evaluator**

实现独立评价：

- Correctness。
- Constraint。
- Performance。
- Statistical Confidence。
- Regression。
- Pareto Dominance。

### 9.3 验收标准

- 能够从 Goal 自动生成优化任务。
- 能够自动构建搜索空间。
- 能够自动生成多个候选。
- 能够自动调用 Worker 执行实验。
- 能够根据结果生成后续候选。
- 能够识别正确性失败。
- 能够识别性能退化。
- 能够构建 Pareto Front。
- 搜索任务能够按预算停止。
- Evaluator 不依赖 Agent 的主观结论。

### 9.4 MVP 验收

使用 P2 阶段的 Go 示例程序：

1. 创建优化目标。
2. 自动采集基线。
3. 自动发现参数。
4. 自动生成候选。
5. 自动运行实验。
6. 自动验证正确性。
7. 自动评价性能。
8. 自动输出优化报告。

**不需要用户手工逐个创建候选和实验。**

这是整个项目最重要的里程碑。

---

## P5：Knowledge & Data Plane

**建议周期：3～4 周**

### 10.1 AI 必须阅读的材料

必读：

- D05：Knowledge & Data Plane。
- D02：RSI Core。
- D07：Optimization Engine。
- D06：Control Plane。

辅助：

- D04：Experiment Plane。

### 10.2 AI 开发任务

**Task P5-01：知识模型**

实现：

- Raw Evidence。
- Structured Facts。
- Optimization Hypothesis。
- Validated Pattern。
- Generalized Knowledge。

**Task P5-02：知识存储**

实现：

- PostgreSQL 元数据。
- ClickHouse 指标数据。
- S3 / RustFS 实验产物。
- pgvector 向量检索。

**Task P5-03：Knowledge API**

实现：

- Knowledge Create。
- Knowledge Query。
- Knowledge Update。
- Knowledge Validate。
- Knowledge Deprecate。

**Task P5-04：知识抽取**

从实验结果中自动提取：

- 有效参数组合。
- 失败参数组合。
- 性能瓶颈。
- 优化假设。
- 已验证优化模式。

**Task P5-05：知识检索**

支持按程序、语言、版本、参数、性能瓶颈和优化目标检索。

### 10.3 验收标准

- 实验完成后能够自动沉淀知识。
- 知识必须有证据来源。
- 未验证假设和已验证知识严格区分。
- 可以检索相似程序的历史经验。
- 新优化任务可以使用历史知识。
- 失败实验能够正确分类。
- 知识失效不会修改历史实验事实。

---

## P6：Pulsar 和 StarRocks Domain Adapter

**建议周期：4～6 周**

### 11.1 AI 必须阅读的材料

通用材料：

- D03：Adapter SDK。
- D04：Experiment Plane。
- D02：RSI Core。
- D07：Optimization Engine。
- D05：Knowledge & Data Plane。

领域材料：

- Pulsar 组件结构和运行机制。
- Pulsar Broker / BookKeeper 参数及监控指标。
- StarRocks FE / BE 架构。
- StarRocks Query / Load / Compaction 运行机制。
- 对应目标版本的参数和兼容性资料。

如果使用具体版本，AI 必须核对目标版本官方文档和实际集群配置，不能把其他版本的参数直接套用。

### 11.2 AI 开发任务

**Task P6-01：Pulsar Domain Adapter**

实现：

- 组件发现。
- 版本识别。
- 参数发现。
- 指标映射。
- Workload Model。
- Benchmark。
- Correctness Validation。
- Configuration Apply。

首批支持 Broker 和 BookKeeper 的受控参数调优。

**Task P6-02：StarRocks Domain Adapter**

实现：

- FE / BE 发现。
- 版本识别。
- 参数发现。
- Query Profile 采集。
- Compaction 指标采集。
- Benchmark。
- Correctness Validation。
- Configuration Apply。

首批优先实现 BE 参数和 Compaction 相关优化。

**Task P6-03：领域知识**

沉淀：

- Pulsar 参数约束。
- Pulsar 性能瓶颈。
- StarRocks 参数约束。
- StarRocks Compaction 性能知识。
- 领域 Benchmark。
- 领域正确性检查。

**Task P6-04：端到端自动优化**

两个程序分别接入 RSI Core，执行完整自动优化任务。

### 11.3 验收标准

- Pulsar 能够自动发现组件和关键指标。
- StarRocks 能够自动发现 FE / BE 和关键指标。
- 两种程序均能进入统一自动优化流程。
- 能够自动生成候选配置。
- 能够执行领域 Benchmark。
- 能够验证领域正确性。
- 能够输出优化报告。
- 不需要修改 RSI Core 的核心代码。

---

## P7：Production Optimization Plane

**建议周期：4～6 周**

### 12.1 AI 必须阅读的材料

必读：

- D10：Production Deployment & Closed-loop Rollout V2.0。
- D06：Control Plane。
- D09：状态和接口协议。
- D03：Adapter SDK。
- D04：Experiment Plane。

辅助：

- D02：RSI Core。
- D07：Optimization Engine。

### 12.2 AI 开发任务

实现：

1. Candidate Promotion。
2. Production Policy Engine。
3. Deployment Planner。
4. Change Approval。
5. Rollout Controller。
6. Rollout Monitor。
7. SLO Evaluator。
8. Rollback Controller。
9. Production Adapter。
10. Production Optimizer。

### 12.3 验收标准

- 候选必须经过晋级检查。
- 生产变更必须具有审批机制。
- 支持灰度部署。
- 支持 SLO 监控。
- 支持异常停止灰度。
- 支持自动回滚。
- 支持实际状态核对。
- 变更全过程可审计。
- Agent 无权自行批准生产变更。

---

## P8：Multi-Program Global Optimizer

**建议周期：4～6 周**

### 13.1 AI 必须阅读的材料

必读：

- D11：Multi-Program Optimization & Global Resource Optimization V2.1。
- D10：Production Deployment。
- D02：RSI Core。
- D06：Control Plane。
- D09：对象和状态协议。

辅助：

- D03：Adapter SDK。
- D04：Experiment Plane。

### 13.2 AI 开发任务

实现：

- Resource Topology Manager。
- Workload Modeler。
- Interference Detector。
- Global Optimization Controller。
- Resource Allocator。
- Placement Optimizer。
- Coordination Manager。
- SLO Guard。

支持：

- 多程序资源建模。
- 多节点资源拓扑。
- CPU / Memory 配额。
- IO 和 Network 资源管理。
- Local Optimizer 与 Global Optimizer 协调。
- 资源竞争识别。
- 全局资源预算。

### 13.3 验收标准

- 同时管理至少三个程序。
- 能够识别至少两种资源干扰。
- 能够形成全局资源分配计划。
- 能够识别局部优化与全局约束冲突。
- 能够在受控环境执行资源调整。
- 整体 SLO 满足约束。
- 资源调整可回滚。
- 全局决策具备完整证据。

---

## P9：Meta-Optimizer 与 RSI 自我进化

**建议周期：3～4 周**

### 14.1 AI 必须阅读的材料

必读：

- D02：RSI Core。
- D05：Knowledge & Data Plane。
- D07：Optimization Engine。
- D10：Production Deployment。
- D09：策略版本和状态协议。

### 14.2 AI 开发任务

实现：

- Strategy Registry。
- Strategy Version。
- Meta-Optimizer。
- Historical Task Replay。
- Shadow Evaluation。
- Strategy Evaluation。
- Strategy Promotion。
- Strategy Rollback。

允许优化：

- Prompt。
- Agent Workflow。
- Search Strategy。
- Experiment Budget Allocation。
- Candidate Ranking。
- Knowledge Retrieval。

后续才考虑修改 RSI Core 源码。

### 14.3 验收标准

- 能够生成新的优化策略。
- 能够在独立任务集验证新策略。
- 能够 Replay 历史任务。
- 能够执行 Shadow Evaluation。
- 能够比较新旧策略。
- 能够回滚策略。
- 不允许自行修改安全约束。
- 不允许自行修改正确性门禁。
- 不允许自行批准生产变更。

---

# 第四部分：每个阶段的 AI 标准执行流程

## 15. 每个阶段开始时必须执行

### Step 1：阅读设计材料

AI 必须逐份阅读本阶段指定文档，并生成：

`docs/development/phase-Px/design-understanding.md`

其中 `Px` 替换为当前阶段编号；若该阶段目录不存在，必须在本阶段开始时创建。
`docs/archive/development/phase-Px/` 仅保存历史阶段材料，不作为当前阶段输出目录。

内容包括：

- 本阶段目标。
- 涉及模块。
- 依赖模块。
- 输入和输出。
- 关键数据结构。
- API。
- 状态机。
- 设计约束。
- 需要补充的设计。

### Step 2：检查当前仓库

AI 必须检查：

- 当前代码目录。
- 已有模块。
- 现有 API。
- 数据库结构。
- 已实现功能。
- 测试覆盖。
- 编译状态。
- 未完成任务。

禁止重复创建已有功能。

### Step 3：生成详细实施任务

创建：

`docs/development/phase-Px/implementation-plan.md`

其中 `Px` 替换为当前阶段编号；若该阶段目录不存在，必须在本阶段开始时创建。
不得将当前阶段实施计划写入 `docs/archive/development/`。

每个任务至少包含：

| 字段 | 内容 |
|---|---|
| Task ID | 唯一任务编号 |
| Module | 所属模块 |
| Requirement | 需求描述 |
| Design Reference | 设计来源 |
| Dependencies | 前置依赖 |
| Files | 预计涉及文件 |
| Implementation | 实现说明 |
| Tests | 测试要求 |
| Acceptance | 验收标准 |

### Step 4：按任务执行

每次优先完成一个可以独立测试的任务。

任务完成后：

1. 执行相关单元测试。
2. 执行模块集成测试。
3. 检查代码规范。
4. 检查接口兼容性。
5. 更新任务状态。
6. 记录未解决问题。

### Step 5：阶段集成测试

所有任务完成后执行完整集成测试。

不允许只运行最后修改模块的单元测试。

### Step 6：生成验收报告

创建：

`docs/archive/acceptance/phase-Px-acceptance-report.md`

必须记录：

- 需求完成情况。
- 代码文件变更。
- 测试命令。
- 测试结果。
- 测试覆盖情况。
- 未解决问题。
- 风险。
- 阻塞项。
- 阶段验收结论。

### Step 7：阶段门禁

阶段状态只有三种：

- ACCEPTED：满足全部验收条件。
- BLOCKED：缺少外部资源或依赖，暂时无法完成。
- REJECTED：实现或测试不符合要求。

只有 ACCEPTED 才允许进入下一阶段。

---

# 第五部分：AI Agent 的角色分工

## 16. 建议采用多角色协作

| Agent | 主要职责 | 权限 |
|---|---|---|
| Architect Agent | 阅读设计、架构审查、接口检查 | 只读为主 |
| Backend Agent | Go 后端开发 | 代码开发 |
| AI Agent Engineer | Agent Runtime、模型调用 | 代码开发 |
| Adapter Agent | SDK 和领域适配器 | 代码开发 |
| Database Agent | Schema、Migration、数据访问 | 数据库代码开发 |
| Test Agent | 单元、集成、端到端测试 | 测试执行 |
| Security Agent | 安全检查和权限审查 | 审查为主 |
| Reviewer Agent | 代码审查、设计一致性检查 | 只读 |
| Project Manager Agent | 阶段任务管理、验收报告 | 任务管理 |

### 16.1 协作原则

- Architect Agent 不直接替代所有开发角色。
- Test Agent 必须独立于主要实现任务进行测试。
- Reviewer Agent 不应只接受开发 Agent 的自我评价。
- Project Manager Agent 不允许将测试失败标记为成功。
- 所有 Agent 必须使用统一的 Task ID 和代码版本。
- Agent 之间通过任务和结构化结果协作，而不是仅通过自然语言传递状态。

---

# 第六部分：AI 开发任务管理规范

## 17. 任务管理文件

项目根目录必须建立：

```text
rsi/
├── AGENTS.md
├── README.md
├── ROADMAP.md
├── TASKS.md
├── DECISIONS.md
├── docs/
│   ├── architecture/
│   ├── development/
│   └── acceptance/
├── .rsi/
│   ├── project-state.yaml
│   ├── current-phase.yaml
│   └── task-state.yaml
└── ...
```

### 17.1 AGENTS.md

保存 AI 开发的长期规则：

- 项目架构约束。
- 编码规范。
- 测试规范。
- 安全规范。
- 模块边界。
- 禁止事项。

### 17.2 ROADMAP.md

记录：

- 所有阶段。
- 阶段状态。
- 前置依赖。
- 里程碑。
- 预计工作量。

### 17.3 TASKS.md

记录所有开发任务及状态：

```text
TODO
IN_PROGRESS
BLOCKED
IMPLEMENTED
TESTING
ACCEPTED
REJECTED
```

### 17.4 DECISIONS.md

记录所有架构决策：

- 决策编号。
- 决策内容。
- 决策原因。
- 影响模块。
- 替代方案。
- 兼容性影响。

### 17.5 project-state.yaml

保存 AI 中断后恢复执行所需的信息：

```yaml
project: rsi
version: 1.0

current_phase: P0

phase_status:
  P0: IN_PROGRESS
  P1: TODO
  P2: TODO
  P3: TODO
  P4: TODO
  P5: TODO
  P6: TODO
  P7: TODO
  P8: TODO
  P9: TODO

current_task: P0-01

last_accepted_phase: null

blocking_issues: []

next_action: "整理已有设计文档"
```

实际执行时必须由任务管理器更新状态，不能仅依赖 Agent 对话记忆。

---

# 第七部分：可直接交给 AI Coding Agent 的总控提示词

## 18. 项目总控 Prompt

将以下内容作为项目级指令，放入 AGENTS.md 或 Coding Agent 的项目规则文件。

---

你是 RSI 通用程序自动调优平台的核心研发 AI。

你的任务是依据项目已有设计文档，分阶段实现完整的 RSI 自动调优平台。

你必须遵守以下规则：

### 规则一：先读设计，再开发

每个阶段开始之前，必须阅读该阶段指定的所有设计文档。

必须理解设计中的模块职责、数据模型、API、状态机和安全约束。

不得脱离设计自行改变核心架构。

### 规则二：先检查仓库，再创建代码

先分析当前项目代码和已实现功能。

不得重复创建模块。

不得为了让任务通过而删除已有功能。

### 规则三：按阶段执行

必须按照 ROADMAP.md 中的顺序执行。

当前阶段没有通过验收，不得开始下一阶段。

### 规则四：必须真正实现功能

不能只生成接口、空方法、Mock 或 TODO。

除非明确属于测试替身，否则不能使用固定数据模拟真实功能。

### 规则五：测试优先

每个功能必须有测试。

必须执行单元测试、集成测试和必要的端到端测试。

测试失败必须定位和修复，不能跳过。

### 规则六：安全优先

所有目标程序的执行必须经过 Worker 和 Sandbox。

Agent 不得直接操作生产环境。

Agent 不得绕过正确性检查、Evaluator 和审批流程。

### 规则七：保持架构一致

所有模块通过已定义的 API、事件和 Schema 交互。

禁止随意引入跨模块直接访问内部数据库的实现。

### 规则八：记录所有变更

更新：

- TASKS.md。
- ROADMAP.md。
- DECISIONS.md。
- 项目状态文件。
- 阶段验收报告。

### 规则九：诚实报告

未完成就报告未完成。

测试失败就报告失败。

外部依赖缺失就报告 BLOCKED。

不得将未验证功能标记为 ACCEPTED。

### 规则十：持续执行

在当前阶段任务完成后：

1. 执行测试。
2. 修复问题。
3. 执行回归测试。
4. 生成验收报告。
5. 判断阶段是否 ACCEPTED。

阶段 ACCEPTED 后，自动读取下一阶段设计材料并继续执行。

除非遇到需要人工决策的架构冲突、外部权限、生产操作或不可恢复风险，否则不需要每完成一个小任务就向用户请求确认。

---

# 第八部分：最终项目验收

## 19. 最终验收必须完成的场景

### 场景一：通用程序自动调优

接入一个没有专用 Domain Adapter 的 Go 程序。

平台自主完成：

- 程序发现。
- 参数发现。
- 基线测试。
- 优化候选生成。
- 自动实验。
- 正确性检查。
- 性能评价。
- Pareto 筛选。
- 优化报告。

### 场景二：Pulsar 自动调优

接入 Pulsar 测试集群。

完成组件发现、指标采集、参数调优、Benchmark、正确性验证和优化报告。

### 场景三：StarRocks 自动调优

接入 StarRocks 测试集群。

完成 BE 性能分析、参数候选、Compaction 优化实验、查询性能验证和优化报告。

### 场景四：生产闭环

完成候选晋级、人工审批、灰度、SLO 监控和自动回滚。

### 场景五：多程序全局优化

在共享资源池中同时运行多个程序，完成资源干扰识别和全局资源分配。

### 场景六：RSI 自我进化

通过历史任务 Replay 和 Shadow Evaluation 验证优化策略改进。

---

# 第九部分：项目实施总原则

本项目应当遵循以下开发顺序：

**先让 AI 正确理解设计，再让 AI 建立工程基础；先实现通用接入，再实现可信实验；先实现自动搜索，再实现领域优化；先实现实验闭环，再实现生产闭环；先实现局部优化，再实现全局优化；最后才允许 RSI 优化自身。**

最终目标不是让 AI 一次性生成大量代码，而是让 AI 能够长期、持续、可验证地完成一个复杂软件工程项目。

每个阶段的代码、测试、设计文档、验收报告和项目状态都必须形成持久化记录，使不同 Coding Agent、不同会话和不同开发阶段能够无缝接续。

**项目完成标准：所有阶段均 ACCEPTED，六个最终验收场景全部通过，并且平台具备持续扩展新程序和新领域 Adapter 的能力。**