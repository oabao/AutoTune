# 契约全生命周期

> 状态：设计已确认 / 待实现
> 实现现状：当前只有审批态与冻结快照，尚无契约冻结态生命周期（详见 docs/gap-analysis/design-docs-landed-status.md）。
> 关联 ADR：docs/decisions/adr-001-④执行层以n32为准.md；docs/decisions/n36-cross-process-facts-decision.md

## 1. 领域职责（负责什么、不负责什么）

契约负责把程序、环境、依赖、可调参数、验证门禁、基线和回滚前提固化为可复用、可审计、可重放的版本。它不负责执行任务、不替模型生成候选、不替 Worker 运行程序；执行由平台编排，实际程序由受控执行平面运行。

## 2. 核心概念与数据结构（表格：概念 | 职责 | 生产者 | 消费者）

| 概念 | 职责 | 生产者 | 消费者 |
|---|---|---|---|
| ContractDraft | 收集十项契约内容的可变草案 | Agent/模型、接入流程 | 验证器、人 |
| ContractContent | 程序画像、环境资源策略、依赖配置及 Hash、构建部署启停健康检查、参数清单及源码证据、Parameter Renderer、测试/正确性/Benchmark 指标、依赖能力基线、回滚流程、组件拓扑与生命周期 | 接入发现与验证器 | Hash、审批、执行器 |
| ContractRecord | 版本、契约 Hash、源码版本、依赖版本与配置 Hash、Agent、模型、生成时间、验证产物、人工确认记录 | 平台持久化层 | 审计、复用任务 |
| ApprovalRecord | PENDING/APPROVED/REJECTED 审批态及人、时间、原因、审批 Hash | 人/平台 | 冻结门禁 |
| FrozenContract | 指向某版本的不可变快照 | 平台（审批通过后） | 多任务、确定性执行、Evaluator |
| FreezeState | DRAFT/VALIDATED/PENDING_APPROVAL/FROZEN/UNFROZEN/REGENERATING 冻结态 | 平台状态机；解冻由授权人触发 | 所有修改与执行门禁 |
| ContractReference | 任务对冻结契约版本的只读引用 | 任务创建者 | 任务、候选、实验 |

## 3. 状态机（Mermaid + 每个转移的触发者与前置条件）

```mermaid
stateDiagram-v2
  [*] --> DRAFT
  DRAFT --> VALIDATED: Agent/模型提交，平台验证通过
  VALIDATED --> PENDING_APPROVAL: 平台生成审批请求
  PENDING_APPROVAL --> FROZEN: 人批准且 Hash 未变
  PENDING_APPROVAL --> DRAFT: 人拒绝并填写原因
  FROZEN --> UNFROZEN: 授权人手动解冻+原因
  UNFROZEN --> REGENERATING: 平台创建新版本并进入重生成
  REGENERATING --> DRAFT: Agent/模型生成新版本草案
  REGENERATING --> VALIDATED: 平台完成新版本验证
```

- `DRAFT → VALIDATED`：Agent/模型提交；平台必须完成十项内容校验、源码证据校验、依赖与基线验证。
- `VALIDATED → PENDING_APPROVAL`：平台触发；版本 Hash、验证产物齐全。
- `PENDING_APPROVAL → FROZEN`：人触发批准；审批 Hash 与当前 Hash 相同，且已确认正确性、依赖能力和回滚。
- `PENDING_APPROVAL → DRAFT`：人触发拒绝并填写原因；保留审批记录。
- `FROZEN → UNFROZEN`：仅授权人手动触发并填写原因；模型、Agent、任务、Meta-Optimizer 均无权限触发。
- `UNFROZEN → REGENERATING`：平台触发；先创建新版本，旧版本只读保留。
- `REGENERATING → DRAFT/VALIDATED`：Agent/模型产出，平台按普通验证流程决定去向。

审批态 `PENDING/APPROVED/REJECTED` 与冻结态是两组独立字段：前者回答“人是否批准”，后者回答“版本是否可变/可被执行”。冻结后模型、Agent、任务、Meta-Optimizer 不得修改或解冻；解冻永远产生新版本，不能覆盖历史。一个 `FROZEN` 版本由多个任务通过 `ContractReference(contract_id, version, hash)` 复用。

## 4. 流程图（Mermaid）

```mermaid
flowchart LR
  A[源码/配置/运行证据] --> B[草案十项内容]
  B --> C[验证与 Hash]
  C --> D[人工审批]
  D -->|批准| E[冻结版本]
  E --> F[多个任务只读引用]
  E -->|授权人+原因| G[新版本重生成]
  G --> B
```

## 5. 接口契约（与其它模块的接口，每条写清生产者与消费者）

| 接口 | 生产者 | 消费者 | 约束 |
|---|---|---|---|
| `CreateContractDraft` | 接入 Agent/模型 | 控制面 | 只写 DRAFT，保存全部证据引用 |
| `ValidateContract` | 平台验证器 | 状态机 | 产出验证产物、依赖基线、Hash |
| `SubmitApproval` | 平台 | 授权人 UI | 携带当前 Hash |
| `Approve/Reject` | 授权人 | 状态机 | 审批记录不可覆盖 |
| `FreezeContract` | 状态机 | 任务/执行/Evaluator | 返回不可变快照 |
| `ReferenceFrozenContract` | 任务服务 | 实验、审计 | 只读且校验 Hash |
| `UnfreezeContract` | 授权人 UI | 平台版本服务 | 原因必填，创建新版本并保留旧版本 |

## 6. UI 展示设计（强制）

以“契约时间线 + 版本环 + 证据玻璃面板”呈现：环上刻度展示状态转移和版本，气泡展示触发者、原因、Hash，玻璃面板展示十项内容和验证产物。冻结版本显示青/绿静态发光弧；正在重生成仅在有真实事件和产物时显示流动光效，无事件使用呼吸脉冲。真实字段为 `version`、`freeze_state`、`approval.status`、`contract_hash`、`approved_by`、`reason`、`validation_artifacts`、`referencing_tasks`。被调优程序进化显示契约版本绑定的程序/环境变化；平台自身进化显示 Agent、模型、验证规则和解冻审计变化，二者分栏展示。

## 7. 实现现状与差距（逐项：设计点 | 代码现状 | 缺什么）

| 设计点 | 代码现状 | 缺什么 |
|---|---|---|
| 审批态 | `internal/controlplane/freeze_contract.go:35-45` 已有三态 | 与冻结态分栏建模和 API |
| 冻结快照 | `freeze_contract.go:59-76` 有 `FrozenContract` | 不能代表状态机，缺版本引用与不可变持久化门禁 |
| 冻结前置校验 | `freeze_contract.go:88-130` 校验验证、工作点和 Hash | 缺十项契约完整性 |
| 解冻/重生成 | `UNFROZEN`、`REGENERATING` 全仓零命中 | 授权、原因、新版本、历史保留 |
| 多任务复用 | 未形成契约引用接口 | 只读引用和 Hash 校验 |

## 7.1 契约十项内容的字段级定义

十项内容不是自由文本，而是 `ContractContent` 的十个必审区块。每个区块单独记录生产者、证据和缺失处理；这样验证器可以报告“哪一项缺失”，而不是只返回一个总失败。

| # | 内容项 | 数据结构（主要字段） | 数据来源（谁产生） | 验证方式（怎么证明它有效） | 缺失时行为 |
|---|---|---|---|---|---|
| 1 | 程序画像 | `program_id`、入口、版本、源码仓库、commit、语言、进程模型 | Adapter 扫描、Agent 整理 | 入口可解析；commit 可从仓库读取；启动探针成功 | `NEEDS_USER_INPUT`；其余项仍可做静态验证 |
| 2 | 环境资源策略 | CPU/内存/磁盘/网络上限、隔离级别、Worker 类型 | Worker 能力清单、平台策略 | 与 Worker 能力交集非空；限额可序列化 | `BLOCKED`；不能进入执行验证 |
| 3 | 依赖配置及 Hash | 依赖名称、版本、配置 URI、配置 Hash、镜像 digest | Adapter、配置采集器 | 重算 Hash；锁文件/镜像 digest 一致 | `BLOCKED`；不允许使用未绑定依赖 |
| 4 | 构建部署启停健康检查 | 构建命令引用、制品、启动/停止、健康探针和端口 | Adapter/Worker 真实执行 | 在 Sandbox 完成构建、启停和健康探针 | `BLOCKED`；参数和基线仍可静态审查 |
| 5 | 参数清单及源码证据 | 参数 ID、类型、范围、默认值、文件/符号/行号、证据 URI | Source discovery、Adapter | 文件 Hash 与位置可复现；实验读回值一致 | `NEEDS_USER_INPUT`；该参数不得进入搜索空间 |
| 6 | Parameter Renderer | binding kind/location、类型转换、覆盖/回滚、重启策略、policy 版本 | Adapter 声明、平台规范化 | 白名单渲染实验产生可逆 diff；禁用任意执行 | `BLOCKED`；依赖该参数的任务禁止执行 |
| 7 | 测试/正确性/Benchmark 指标 | 测试命令、正确性摘要、指标定义、阈值、统计方法 | 测试 Runner、Evaluator | Worker 真实运行；Evaluator 独立复核 | `BLOCKED`；不能批准冻结 |
| 8 | 依赖能力基线 | 负载点、吞吐/延迟/错误/积压、六项对账、推荐工作点 | BaselineJob、观测器 | 窗口稳定、对账通过、授权人确认 | `BLOCKED`；不能启动正式优化 |
| 9 | 回滚流程 | 快照/制品 URI、回滚步骤、触发条件、验证探针 | Worker/Artifact Manager、平台 | 在隔离环境演练回滚并验证健康 | `BLOCKED`；不允许冻结生产执行 |
| 10 | 组件拓扑与生命周期 | 组件、端口、依赖边、启动顺序、租约、终止规则 | Adapter、部署探针、Worker | 拓扑无环（允许声明的运行时环除外）；顺序演练成功 | `NEEDS_USER_INPUT`；可继续纯文档验证 |

验证器按 1–10 顺序生成 `validation_artifacts[]`，但不因为前一项失败而丢弃其余可验证项。只有 `BLOCKED` 项全部清零、`NEEDS_USER_INPUT` 已补齐，才允许 `VALIDATED`。

## 7.2 解冻授权、版本与并发规则

授权人是平台配置的 `CONTRACT_OWNER` 或其明确委派的 `CONTRACT_ADMIN`；普通审批人只能批准/拒绝，不能解冻。委派必须有有效期和审计记录，模型、Agent、任务服务、Meta-Optimizer 永远不是授权人。

解冻原因必填，长度 10–500 个 Unicode 字符，必须选择一个分类：`SOURCE_CHANGED`、`DEPENDENCY_CHANGED`、`VALIDATION_DEFECT`、`ROLLBACK_REQUIRED`、`OTHER`。`OTHER` 还必须补充 30 字符以上的说明。平台拒绝空白、仅标点和重复提交。

版本由平台生成，不由人或模型决定：首版为 `1.0.0`；解冻后的同一契约主线递增 patch（`1.0.0 → 1.0.1`）。若契约 Schema 发生不兼容变化才递增 major；新增兼容字段递增 minor。版本服务在数据库唯一约束 `(contract_id, version)` 下分配版本，冲突重试而不覆盖。

旧版本通过数据库触发器拒绝 `UPDATE/DELETE`，应用层 Repository 只暴露只读接口；对象存储快照使用内容寻址 URI。正在使用旧版本运行的任务继续使用旧快照直到结束，不能被解冻打断；新任务只能引用新版本。这样同一任务的结果不会因并发解冻改变含义。

## 7.3 冻结不可变边界与失效判定

冻结时记录源码 commit、源码树 Hash、依赖配置 Hash、镜像 digest 和 Renderer policy Hash。任务开始前平台重新读取这些指纹；源码 commit 或任一依赖指纹变化即标记 `STALE`，拒绝新执行并要求新版本。已在 Worker 上运行的任务继续使用已挂载的只读快照，结束后结果标记为旧快照结果。

任务运行期间禁止修改挂载配置。配置由 Worker 以只读方式挂载并记录 inode/Hash；若健康探针或周期校验发现变化，任务进入 `INVALID_ENVIRONMENT`，停止后续测量但保留日志，不把结果写入知识库。该结论优先于“任务尽量跑完”，因为混合配置无法归因。

解冻只改变版本服务的可写草案指针，不改变旧快照、旧审批记录或旧任务引用。版本引用在任务创建时固定三元组 `contract_id/version/hash`，执行时再次校验三元组，任何不一致均拒绝。

## 7.4 验证产物与审计字段

每一项验证产物都使用统一信封，避免不同验证器各自定义无法消费的结果：

| 字段 | 规则 | 消费点 |
|---|---|---|
| `artifact_id` | UUID，创建后不变 | 审计索引 |
| `contract_id/version` | 必须等于被验证版本 | 版本服务 |
| `input_hash` | 验证输入规范化后 Hash | 重放器 |
| `producer` | `adapter/worker/evaluator/human` 枚举 | 权限审计 |
| `observed_at` | Worker 时钟加平台接收时间 | 时间窗检查 |
| `status` | PASS/FAIL/BLOCKED | 状态机 |
| `evidence_uri` | 内容寻址、只读 | UI 下载与审计 |
| `failure_code` | FAIL/BLOCKED 必填 | 缺失处理 |

验证器先保存原始证据，再保存摘要；摘要与原始证据 Hash 不一致时，不能使用摘要覆盖原始记录。人工确认也采用同一信封，`producer=human` 但必须附带用户角色和登录会话审计 ID。

## 7.5 并发与恢复矩阵

| 场景 | 平台动作 | 结果 |
|---|---|---|
| 两个审批请求同时提交 | 以契约 Hash 做 CAS | 只有一个成功，另一个返回冲突 |
| 解冻与任务创建并发 | 任务先锁定版本引用 | 任务继续旧版本 |
| Worker 重启 | 从不可变快照恢复 | 不重新生成契约，不改变 Hash |
| 数据库恢复到备份 | 校验快照对象 Hash | 缺对象则 BLOCKED，不伪造恢复 |
| 验证器重复提交 | `artifact_id` 幂等 | 返回已有结果 |
| 旧版本被请求删除 | 数据库/对象存储拒绝 | 记录安全审计事件 |

这些规则选择 CAS 和只读快照，是因为解冻、审批和任务创建的并发顺序不能影响已确认结果；单靠 UI 禁止操作不足以提供一致性保证。

## 8. 验收标准（可机械判定的断言）

1. 契约记录可枚举十项内容及版本、Hash、源码/依赖版本与配置 Hash、Agent、模型、生成时间、验证产物、人工记录。
2. 审批态与冻结态为不同字段；冻结态完整支持七个状态，非法转移被拒绝。
3. 只有授权人可解冻；原因为空拒绝；每次解冻产生大于旧版本的新版本，旧版本可读且 Hash 不变。
4. FROZEN 契约被修改、被模型/Agent/任务/Meta-Optimizer 解冻均返回拒绝。
5. 两个任务可引用同一冻结版本，且引用时校验相同 Hash。
6. UI 只展示上述真实字段；无事件的环不渲染流动光效。
+## 9. 实现检查清单

实现顺序固定为数据结构、Hash、状态机、权限、持久化、接口、UI 和测试。每项提交必须同时包含生产者、消费者、失败路径和审计断言。

| 检查 | 通过条件 |
|---|---|
| 字段完整 | 十项内容均有 schema 和消费点 |
| Hash 一致 | 输入、快照、引用三处重算相同 |
| 权限隔离 | 仅授权角色可解冻 |
| 旧版本 | 数据库和对象存储均不可变 |
| 并发 | CAS 冲突有确定错误码 |
| 恢复 | 旧任务仍引用旧快照 |
| 审计 | 所有转移有操作者和时间 |
| 缺失 | NEEDS_USER_INPUT/BLOCKED 可区分 |
| 测试 | 每个转移和拒绝条件有测试 |
| UI | 只消费真实事件和字段 |

任何一项未满足都保持待实现，不得把设计状态标为 ACCEPTED。

+## 10. 测试矩阵

| 类别 | 断言 |
|---|---|
| 单元 | 版本、原因、状态转移和 Hash |
| 集成 | 数据库只读旧版本、CAS 冲突 |
| 契约 | 十项字段、审批和引用 schema |
| 端到端 | 解冻后旧任务继续、新任务用新版本 |
| 安全 | 非授权角色和任意修改均拒绝 |
| 回归 | 源码/依赖变化标记失效 |

测试数据必须包含空原因、过短原因、重复版本、旧 Hash、并发审批和 Worker 中途重启场景。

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

