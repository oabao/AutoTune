# 结构化 Agent Plan

> 状态：设计已确认 / 待实现
> 实现现状：AgentPlan 与 PLAN_REJECTED 均零命中，现有 `agent/agent.go` 只有 Runner（详见 docs/gap-analysis/design-docs-landed-status.md）。
> 关联 ADR：docs/decisions/adr-001-④执行层以n32为准.md

## 1. 领域职责（负责什么、不负责什么）

Agent Plan 是模型/Agent 提出的、平台可校验和可重放的执行计划。它负责描述步骤与证据引用，不直接取得执行权限、不替代平台状态机、不绕过 Worker/Sandbox。平台批准的是可执行计划，不是模型的自由文本。

## 2. 核心概念与数据结构（表格：概念 | 职责 | 生产者 | 消费者）

| 概念 | 职责 | 生产者 | 消费者 |
|---|---|---|---|
| AgentPlan | 计划 ID、契约 Hash、版本、步骤序列、重放指纹 | Agent/模型 | 平台校验器 |
| PlanStep | 步骤、输入/输出引用、工具、工作目录、资源、超时、前置/成功/失败条件、产物 | Agent/模型 | 调度器、审计 |
| PlanValidation | 校验结果与拒绝原因 | 平台 | Agent/UI |
| PlanArtifact | 日志、diff、指标、产物引用 | Worker/Sandbox | Evaluator、知识库 |
| PlanStatus | DRAFT/READY/RUNNING/COMPLETED/PLAN_REJECTED/NEEDS_USER_INPUT | 平台 | UI、恢复流程 |

## 3. 状态机（Mermaid + 每个转移的触发者与前置条件）

```mermaid
stateDiagram-v2
  [*] --> DRAFT
  DRAFT --> READY: 平台校验通过
  DRAFT --> PLAN_REJECTED: 平台校验失败
  DRAFT --> NEEDS_USER_INPUT: 缺少用户事实
  READY --> RUNNING: 平台调度
  RUNNING --> COMPLETED: 成功条件满足且产物齐全
  RUNNING --> PLAN_REJECTED: 执行中发现计划违规
  NEEDS_USER_INPUT --> DRAFT: 人补充输入
```

Agent/模型只能产生 DRAFT；平台触发校验和调度；Worker/Sandbox 只执行 READY 步骤；人只补充 `NEEDS_USER_INPUT` 所需事实。`NEEDS_USER_INPUT` 复用 `internal/controlplane/access_context.go:28-43` 已有状态与机器码，不重定义。

## 4. 流程图（Mermaid）

```mermaid
flowchart LR
  M[模型/Agent] --> P[DRAFT Plan]
  P --> V[路径/资源/契约/Hash 校验]
  V -->|拒绝| X[PLAN_REJECTED]
  V -->|缺事实| U[NEEDS_USER_INPUT]
  V -->|通过| W[Worker/Sandbox]
  W --> E[产物与 Evaluator]
  E --> A[审计/重放]
```

## 5. 接口契约（与其它模块的接口，每条写清生产者与消费者）

| 接口 | 生产者 | 消费者 | 约束 |
|---|---|---|---|
| `CreatePlan` | Agent/模型 | 控制面 | 所有引用必须可解析 |
| `ValidatePlan` | 控制面 | 调度器 | 校验路径白名单、资源上限/超时、冻结契约、Worker/Sandbox、Hash/重放指纹 |
| `DispatchPlan` | 控制面 | Worker/Sandbox | 仅 READY，步骤按前置条件顺序执行 |
| `ReportPlanArtifact` | Worker/Sandbox | 控制面/Evaluator | 每项产物可追溯到步骤 |
| `RequestUserInput` | 校验器 | UI | 使用已有 NEEDS_USER_INPUT |

## 6. UI 展示设计（强制）

用“计划 DAG + 步骤环 + 产物气泡/玻璃面板”呈现。节点状态用环上刻度和语义色；真实运行步骤有 Worker 事件和时间戳才使用流动光效，等待或无数据使用呼吸脉冲。真实字段为 `plan_id`、`step_id`、`status`、输入/输出引用、工具、工作目录、资源、timeout、前置/成功/失败条件、artifact refs、拒绝原因和重放 Hash。被调优程序进化展示计划驱动的源码/配置实验及产物；平台自身进化展示 Agent 计划版本、校验拒绝率和人工补充输入。

## 7. 实现现状与差距（逐项：设计点 | 代码现状 | 缺什么）

| 设计点 | 代码现状 | 缺什么 |
|---|---|---|
| 结构化 Plan | `AgentPlan` 全仓零命中 | Schema、引用解析、版本与指纹 |
| Agent 执行 | `internal/agent/agent.go:38-51` 是 Runner，未形成 Plan | Plan 生成、验证、调度边界 |
| 用户输入 | `internal/controlplane/access_context.go:28-43` 已有 NEEDS_USER_INPUT | Plan 状态复用和 UI 出口 |
| 拒绝态 | `PLAN_REJECTED` 零命中 | 机械校验与拒绝记录 |
| 23 节点关系 | 23 节点是契约状态机规格，且 `RunPipeline` 生产调用为 0 | Plan 只引用节点/证据，不把 23 节点当执行路径 |

## 7.1 Plan Schema 字段级定义

Plan 使用版本化 JSON Schema；字段名称和消费点固定如下。模型只填写 DRAFT，平台补充校验结果、运行状态和实际产物。

| 字段 | 类型 | 必填 | 约束 | 消费点 |
|---|---|---|---|---|
| `plan_id` | string | 是 | 全局唯一、不可变 | 调度器和审计关联任务 |
| `contract_ref` | object | 是 | 含 `contract_id/version/hash`，必须 FROZEN | 契约门禁 |
| `schema_version` | string | 是 | 兼容规则由平台维护 | Schema 校验器 |
| `steps` | array<PlanStep> | 是 | 非空；step_id 唯一；拓扑可排序 | 调度器 |
| `step_id` | string | 是 | 计划内唯一、稳定 | 事件与产物索引 |
| `input_refs` | array<Ref> | 是 | 每个引用可解析且类型匹配 | 步骤输入装配器 |
| `output_refs` | array<OutputDecl> | 是 | 名称唯一；声明 URI/类型 | 产物登记器 |
| `tool` | string | 是 | 只来自 Worker tool registry | Worker 路由 |
| `workdir` | URI | 是 | 必须位于 Worker 工作区 | 沙箱路径门禁 |
| `resource_limits` | object | 是 | CPU/内存/磁盘/网络不超契约 | Worker 配额 |
| `timeout` | duration | 是 | >0 且不超契约上限 | 租约和超时处理 |
| `preconditions` | array<Expr> | 是 | 只读事实表达式，无副作用 | 调度前检查 |
| `success_conditions` | array<Expr> | 是 | 至少一条；必须可由产物求值 | 完成判定 |
| `failure_conditions` | array<Expr> | 是 | 与成功条件互斥 | 失败归因 |
| `artifact_declarations` | array<ArtifactDecl> | 是 | 路径、媒体类型、Hash 策略齐全 | Evaluator/审计 |
| `retry_policy` | object | 是 | 次数和退避不超契约 | 调度器 |
| `replay_fingerprint` | string | 平台生成 | 输入、工具、契约和策略 Hash 的摘要 | 重放校验 |

`PlanStep` 还必须包含 `depends_on`；它只能引用同一计划中已声明的 step_id，不能把契约的 23 节点当成执行步骤。表达式只支持比较、集合包含、布尔组合和事实读取，不支持函数调用、循环或任意代码。

## 7.2 引用解析与错误处理

引用统一采用 `ref://step/{step_id}/output/{name}`，并允许 JSON 字段选择后缀，例如 `ref://step/2/output/metrics#/p99_ms`。计划输入还可引用 `contract://...`、`baseline://...` 和 `artifact://...`，但必须由平台解析为只读快照；不接受自由文本路径或 shell 变量。

解析器在 READY 前完成语法、存在性、类型和 Hash 校验。`step[2].output.metrics` 只是 UI 展示别名，序列化时必须转换为上述 URI，避免数组重排造成歧义。引用不存在、输出未声明、字段类型不匹配或 Hash 不一致都进入 `PLAN_REJECTED`；只有缺少用户事实才复用既有 `NEEDS_USER_INPUT`。

执行时输入由解析器从已完成产物装配，不能从 Agent 上下文临时读取。产物 URI 必须在 Worker 返回后登记并重新 Hash；因此重放使用相同契约、输入 Hash、工具版本和资源策略时，能够判断是否使用同一输入。

## 7.3 与现有 Runner 的衔接和执行时序

采用“先生成 Plan，再执行”的结论。Runner 当前在 `internal/agent/agent.go:38-51` 持有 resolver、benchmark、Worker dispatcher 和 artifact manager，且 `internal/agent/agent.go:104-106` 的 `New` 直接创建 Runner；它继续负责把模型输出转换为 DRAFT，并不获得新的执行权限。

平台新增 Plan 编译/校验层，改动边界是：Runner 输出 `AgentPlan`；控制面解析引用、绑定冻结契约并生成 replay fingerprint；现有 dispatcher 接收 READY 的 `PlanStep`；Worker 返回 `PlanArtifact`；Evaluator 消费产物。已有 benchmark 和 rollback 逻辑作为工具实现，不复制到 Plan Schema。

不采用执行过程中生成 Plan，因为那会让已批准的步骤集合随模型输出改变，无法提前做资源、路径和安全审核，也无法证明重放等价。运行中若需新步骤，原计划进入失败或人工输入，由平台创建新 DRAFT 并重新验证，旧计划只读保留。

+## 7.4 校验顺序与错误码

校验器按固定顺序执行并保存全部错误：Schema；引用语法/存在性/类型；契约版本和 Hash；工具、工作目录和路径白名单；资源与 timeout；DAG 无环；成功/失败条件可求值；产物声明和 replay fingerprint。错误码分别为 PLAN_SCHEMA_INVALID、PLAN_REF_INVALID、PLAN_CONTRACT_STALE、PLAN_TOOL_DENIED、PLAN_RESOURCE_EXCEEDED、PLAN_GRAPH_INVALID、PLAN_CONDITION_INVALID、PLAN_REPLAY_INVALID。

只有全部通过才转 READY；缺少用户事实才复用 NEEDS_USER_INPUT，并列出字段和证据要求。模型不能改变错误码绕过校验。

## 7.5 步骤执行和恢复语义

调度器为步骤建立租约；Worker 领取后先校验契约 Hash 和输入 Hash，再在 Sandbox 执行。超时先终止并收集日志，按 retry policy 重试；每次重试保留独立 attempt artifact。必需步骤前置条件不满足即失败，可选分支才允许 SKIPPED。

恢复只从最后一个已登记成功产物开始；不能从模型上下文猜测中间状态。工具版本、契约 Hash、输入 Hash 或工作区快照改变时，恢复请求进入 PLAN_REJECTED 并要求新计划。


## 8. 验收标准（可机械判定的断言）

1. 每个 PlanStep 都有步骤、输入输出引用、工具、工作目录、资源、超时、前置、成功、失败条件和产物字段。
2. 白名单外路径、超资源/超时、非冻结契约、非 Worker/Sandbox、Hash 不一致和不可重放计划全部进入 PLAN_REJECTED。
3. 缺用户事实进入已有 NEEDS_USER_INPUT，不新增同义状态。
4. 23 节点规格与 AgentPlan 在 Schema 上分离，Plan 不调用已废弃的 23 节点执行路径。
5. UI 的运行动画只能由真实步骤事件驱动。
+## 9. 实现检查清单

实现先建立 schema 和引用解析器，再把 Runner 输出接入控制面，最后接 Worker dispatcher。任何自由文本只能作为模型解释字段，不能作为执行输入。

| 检查 | 通过条件 |
|---|---|
| Plan 生成 | Runner 只生成 DRAFT |
| Schema | 必填字段和类型均拒绝缺失 |
| 引用 | URI 可解析、存在且 Hash 一致 |
| DAG | 环检测和前置排序有测试 |
| 工具 | registry 外工具必拒绝 |
| 资源 | CPU、内存、磁盘、超时均受契约限制 |
| 执行 | 只有 READY 进入 Worker |
| 产物 | 每个声明产物有 Hash 和 URI |
| 重放 | 同输入生成相同 fingerprint |
| 恢复 | 环境变化创建新计划 |

Plan 校验失败必须保留原始计划和错误列表，便于 Agent 按证据修正，而不是静默丢弃。

+## 10. 测试矩阵

| 类别 | 断言 |
|---|---|
| 单元 | URI 解析、类型检查和表达式求值 |
| 集成 | Runner、控制面、dispatcher、Worker |
| 契约 | Plan Schema 和错误码稳定 |
| 安全 | 任意工具、路径和资源请求均拒绝 |
| 端到端 | READY 计划产出可追溯 artifact |
| 回归 | 重放和断点恢复不改变输入 |

测试必须覆盖环依赖、缺引用、Hash 变化、超时重试、可选分支、Worker 重启和 NEEDS_USER_INPUT。

+## 11. 交付门禁

实现提交必须附 schema、迁移、单元测试、集成测试、审计样例和失败日志。验证命令必须在干净数据库与受控 Worker 上执行。

| 门禁 | 必须证明 |
|---|---|
| 可重放 | 相同输入得到相同派生结果 |
| 可审计 | 操作者、时间、Hash、证据齐全 |
| 可恢复 | 中断后不产生混合版本 |
| 可拒绝 | 非法输入有稳定错误码 |
| 可消费 | 下游接口实际读取每个新增字段 |

不满足任一门禁时，状态保持“设计已确认 / 待实现”，不得宣称已落地。

+## 12. 变更控制

字段、状态、错误码和计算公式均纳入版本控制。新增字段必须同时写出生产者与消费点，并增加冻结字段集测试；没有消费方不得新增。变更前先更新设计和验收断言，再实现代码。

| 变更类型 | 处理 |
|---|---|
| 兼容字段 | minor 版本，旧消费者继续可读 |
| 不兼容字段 | major 版本，旧快照只读 |
| 计算公式 | 新规则版本并重新生成证据 |
| 错误码 | 先增加消费方和测试 |

发布前执行文档内全部测试矩阵并记录结果。

+补充门禁：Plan 的每个新增字段必须有实际调度器、Worker、Evaluator 或审计消费点；无消费字段不得进入 schema。
