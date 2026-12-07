# 参数与渲染

> 状态：设计已确认 / 待实现
> 实现现状：参数三态已实现但无 HTTP 出口；统一 Renderer 不存在（详见 docs/gap-analysis/design-docs-landed-status.md）。
> 关联 ADR：docs/decisions/n45d-param-reconcile-decision.md

## 1. 领域职责（负责什么、不负责什么）

本领域负责把源码证据中的参数变成可验证搜索空间，并按冻结契约受控地产生配置/调用输入。Renderer 不执行任意命令、不改变源码、不绕过 Worker/Sandbox、不在冻结后自行改变规则。

## 2. 核心概念与数据结构（表格：概念 | 职责 | 生产者 | 消费者）

| 概念 | 职责 | 生产者 | 消费者 |
|---|---|---|---|
| ParameterRecord | 名称、类型、默认值、范围、来源、源码位置、依赖、风险、重启要求、绑定方式、验证实验、置信度 | 发现 Agent/Adapter | 审核、Renderer、搜索器 |
| ParameterState | DECLARED/OBSERVED/VALIDATED 证据门槛 | 发现器/验证实验 | 搜索空间门禁 |
| SearchSpace | 仅收录 VALIDATED 参数及范围 | 平台验证器 | 优化器 |
| Binding | 12 类绑定方式及定位信息 | Adapter/源码发现 | Renderer |
| RenderRequest/Result | 输入参数、契约版本、结果、diff、错误分类 | Renderer | Worker、审计、UI |
| RenderPolicy | 冻结版本下不可变的允许路径、类型、重启与安全规则 | 契约 | Renderer |

12 类绑定方式固定为：`command_arg`、`environment`、`yaml_path`、`json_path`、`toml_path`、`ini_key`、`jvm_property`、`http_api`、`grpc_api`、`sql`、`source_patch`、`cluster_config`。

## 3. 状态机（Mermaid + 每个转移的触发者与前置条件）

```mermaid
stateDiagram-v2
  [*] --> DECLARED
  DECLARED --> OBSERVED: Agent/Adapter 找到绑定与源码位置
  OBSERVED --> VALIDATED: 平台验证实验通过
  VALIDATED --> OBSERVED: 平台发现证据失效
  OBSERVED --> DECLARED: 平台撤销绑定证据
```

`DECLARED → OBSERVED` 由 Agent/Adapter 触发，必须有可定位绑定；`OBSERVED → VALIDATED` 由平台实验触发，必须有验证产物；只有 `VALIDATED` 进入 Search Space。模型不能直接产出 VALIDATED。冻结后参数记录、绑定和 Renderer policy 只读；变化必须走契约新版本。

## 4. 流程图（Mermaid）

```mermaid
flowchart LR
  S[源码/文档/Adapter] --> D[DECLARED]
  D --> O[OBSERVED:绑定+源码位置]
  O --> V[验证实验]
  V --> Q[VALIDATED]
  Q --> X[Search Space]
  X --> R[受控 Renderer]
  R --> W[Worker/Sandbox 执行]
  R --> A[输入→结果 diff 审计]
```

## 5. 接口契约（与其它模块的接口，每条写清生产者与消费者）

| 接口 | 生产者 | 消费者 | 约束 |
|---|---|---|---|
| `DiscoverParameters` | Agent/Adapter | 控制面 | 输出完整字段与状态 |
| `ValidateParameter` | 验证实验 | 控制面 | 只由真实证据升级为 VALIDATED |
| `BuildSearchSpace` | 控制面 | 优化器 | 拒绝非 VALIDATED 参数 |
| `Render` | 平台 Renderer | Worker/Sandbox | 只按冻结 policy 处理白名单绑定 |
| `RenderAudit` | Renderer | 审计/UI | 每次保存输入、结果 diff、契约 Hash、时间、错误 |
| `RestartRequest` | Renderer | Worker/生命周期执行器 | 只声明重启需求，不直接执行任意重启 |

Renderer 必须类型校验、范围校验、路径白名单、编码和敏感值遮蔽；禁止 shell 拼接和任意文件/API 访问。渲染失败归为 `RENDER_FAILED`；参数非法归为 `PARAMETER_INVALID`；需重启归为 `RESTART_REQUIRED` 并交给生命周期执行器；三者均不得产出成功实验结果。

## 6. UI 展示设计（强制）

用“参数证据表 + 三态环 + 渲染 diff 玻璃面板”呈现。参数状态使用环上刻度：青表示 DECLARED、蓝表示 OBSERVED、绿表示 VALIDATED；仅 VALIDATED 节点连接到搜索空间。渲染处理中只有存在 `RenderRequest`、`rendered_at` 和 Worker 事件时才显示流动光效，否则呼吸脉冲。真实字段为参数必录字段、`state`、`verification_refs`、`binding.kind/location`、`contract_hash`、输入参数、渲染结果 diff、错误分类和重启要求。被调优程序进化展示参数从声明到验证及每次 diff；平台自身进化展示 Renderer 规则版本、审计记录和拒绝原因。

## 7. 实现现状与差距（逐项：设计点 | 代码现状 | 缺什么）

| 设计点 | 代码现状 | 缺什么 |
|---|---|---|
| 三态 | `internal/controlplane/discovery_params_dependency.go:29-42` 已实现 | HTTP 出口与完整状态 API |
| 绑定 | `discovery_params_dependency.go:57-67` 只有通用 Kind/Location | 12 类规范化枚举与逐类渲染器 |
| 参数字段 | `:69-87` 有名称、类型、默认值、源码位置、依赖、验证引用 | 范围、来源、风险、重启、置信度等完整字段 |
| Renderer | 全仓 `Renderer` 零命中 | 受控渲染、冻结 policy、diff 审计 |
| Adapter | 各 Adapter 自有 parameters.go | 统一抽象和消费点 |

## 7.1 十二类绑定的确定性渲染规则

所有 Renderer 先读取冻结 `RenderPolicy`，再执行下表对应的纯变换。输入值必须通过参数类型、范围和敏感值策略校验；输出同时保存 before/after Hash 和可逆 diff。

| 绑定方式 | 目标载体 | 渲染输入 | 渲染输出（格式） | 冲突/覆盖规则 | 如何回滚 | 需重启? |
|---|---|---|---|---|---|---|
| `command_arg` | 启动参数数组 | 参数名、位置、标量/列表值 | argv token，不拼 shell 字符串 | 同名只允许一个声明；位置由 policy 固定 | 恢复原 argv 快照 | 按健康策略；默认是 |
| `environment` | Worker 进程环境 | 环境名、字符串化值 | `KEY=value`，值不写日志 | 禁止覆盖 policy 保留名；同名拒绝 | 恢复旧环境快照 | 是 |
| `yaml_path` | YAML 文件 | 点分路径，如 `server.cache.size`；数字/布尔按 YAML 原生类型 | 保留注释和键顺序的最小 diff | 叶子存在则覆盖；中间节点类型不符拒绝；列表用整数下标 | 原子替换原文件 | 由 policy；默认是 |
| `json_path` | JSON 文件 | JSON Pointer `/server/cache/size`，不接受点分语法 | RFC 8259 JSON，稳定缩进 2 空格 | `/` 转义按 Pointer 规则；数组越界拒绝，不自动扩容 | 原子替换原文件 | 由 policy |
| `toml_path` | TOML 文件 | 点分 table/key 路径 | TOML 原生整数/浮点/布尔/字符串 | 不允许把 scalar 当 table；重复 key 拒绝 | 原子替换原文件 | 由 policy |
| `ini_key` | INI section/key | `section`、`key`、值 | 保留 section，按文件编码写 key=value | 同 section/key 最后一次声明无效并报冲突 | 恢复文件快照 | 是 |
| `jvm_property` | JVM `-D` 参数 | property 名和值 | `-Dname=value` token | 与 command_arg 同名只能由一个 binding 拥有 | 恢复 JVM 启动参数 | 是 |
| `http_api` | 受控配置 API | method、相对 path、JSON body schema | policy 允许的 HTTP 请求记录 | 只允许 allowlist host/path；并发写按版本号 CAS | 调用 API 的回滚 endpoint 或恢复快照 | 按 API 响应 |
| `grpc_api` | 受控 gRPC 配置服务 | service/method、protobuf 字段 | 已注册 message 的序列化请求 | method、字段和枚举均须注册；未知字段拒绝 | 调用配套 rollback RPC | 按响应 |
| `sql` | 配置数据库 | 已注册 statement ID、绑定参数 | 预编译参数化 SQL，不接受原始 SQL | 只读 schema 白名单；事务内检查版本 | 事务回滚；提交后执行补偿 statement | 按服务 |
| `source_patch` | 工作副本源码 | 文件 Hash、行/符号锚点、patch hunks | 带 Hash 前置条件的 unified diff | 文件 Hash 或上下文不符即拒绝；不允许新增任意文件 | 反向 patch + Hash 校验 | 是 |
| `cluster_config` | 集群配置对象 | 对象 ID、字段路径、版本号 | 受控 API 的版本化 patch | 只允许声明字段；CAS 版本冲突拒绝 | 集群原生 rollback revision | 按 rollout policy |

`yaml_path` 用点分路径是为了与 Adapter 的配置字段保持可读映射；`json_path` 使用 JSON Pointer 是因为数组下标和 `/` 转义需要无歧义表达，二者不做隐式互转。多值参数只允许绑定声明的列表类型：命令行重复 token、文件列表和 API 数组分别按目标载体原生格式输出，不把逗号分隔字符串当作通用规则。

## 7.2 受控边界、策略版本与失败处理

Renderer 只能调用内置解析器、白名单文件操作和已注册的 HTTP/gRPC/SQL 客户端；禁止 shell、`eval`、模板执行、脚本解释器、任意路径、任意 URL、动态 SQL 和通过参数拼接命令。模板中的值始终作为数据转义，不允许把参数值解释为模板代码。

绑定由 Adapter 声明候选，平台根据固定的 12 类枚举规范化并生成 policy；Adapter 不能新增运行时绑定类型。`RenderPolicy` 携带 `contract_hash`、`policy_version` 和每条 binding 的 allowlist，policy hash 写入契约 Hash 输入，因此契约版本与 Renderer 规则一一绑定。

失败分为不可重试的 `PARAMETER_INVALID`/`POLICY_DENIED`、可重试的 `TARGET_CONFLICT`/临时网络错误、以及未知错误。可重试错误最多 3 次，采用 1s、3s、9s 退避并重新读取目标版本；仍失败则 `RENDER_FAILED`。不提供降级渲染，不自动跳过参数；需要重启只产生 `RESTART_REQUIRED` 请求，由生命周期执行器决定，Renderer 不自行重启。

## 7.3 三态证据门槛

`DECLARED → OBSERVED` 必须同时具备：来源 URI、源码/文档 Hash、可定位文件与行号或符号、binding kind/location、读取到的实际默认值，以及一次无修改读回记录。模型文字或单独的参数名称不能升级状态。

`OBSERVED → VALIDATED` 必须完成隔离验证实验：用默认值渲染、用边界值渲染、回滚到原值，并在 Worker/Sandbox 中运行健康检查和至少一个相关 Benchmark。判定标准是三次实验均无 schema/type/range 错误，回滚后目标文件/接口版本 Hash 恢复，正确性门禁通过，目标指标在契约阈值内；任一失败保持 OBSERVED 并记录证据。

`VALIDATED → OBSERVED` 由平台在源码 Hash、配置 schema、目标 API 版本或回滚证据失效时触发；不能由模型主动宣称恢复。只有 VALIDATED 参数进入 SearchSpace，状态变化必须引用新的实验产物。

+## 7.4 规范化、机密与幂等

Renderer 在渲染前统一 schema 精度，禁止隐式单位转换；单位转换必须写入 audit。密钥只存引用和 HMAC，不存明文；相同 request_hash 返回同一结果；并发写使用文件锁或远端版本 CAS；文件写入使用临时文件、fsync、原子 rename。

Renderer 不猜测用户意图：缺少单位、路径或重启策略进入 NEEDS_USER_INPUT，不采用默认值。选择显式失败是为了避免看似成功的配置把实验带入错误前提。

## 7.5 失败矩阵与可观测性

| 失败码 | 触发 | 重试 | 产物 | 正式实验 |
|---|---|---|---|---|
| PARAMETER_INVALID | 类型/范围失败 | 否 | 请求和字段错误 | 禁止 |
| POLICY_DENIED | 非白名单 | 否 | policy 版本和路径 | 禁止 |
| TARGET_CONFLICT | CAS 版本变化 | 三次 | 每次版本 | 禁止 |
| TARGET_UNAVAILABLE | 临时连接失败 | 三次 | 响应摘要 | 禁止 |
| ROLLBACK_FAILED | 回滚 Hash 不复原 | 否 | 原始与当前 Hash | 阻断并人工处理 |

每次请求记录开始/结束时间、目标版本、输入 Hash、输出 Hash、Worker ID、重试次数和最终分类。UI 只能根据这些事件显示处理中动画；没有真实事件就显示静态状态。


## 8. 验收标准（可机械判定的断言）

1. 三态转移有前置证据，非 VALIDATED 参数进入 Search Space 必失败。
2. 每条参数记录包含 12 个必录字段，绑定值只能来自 12 类集合。
3. Renderer 对白名单外路径、非法类型/范围、任意执行请求全部拒绝。
4. 每次渲染均持久化输入、结果 diff、契约 Hash、时间和错误分类。
5. 冻结后同一输入在同一契约 Hash 下 Renderer policy 不变；变更只能产生新契约版本。
6. 三类失败均阻止正式实验，且 UI 有对应真实记录。
+## 9. 实现检查清单

实现按 policy 读取、输入校验、目标读锁、最小 diff、原子提交、回滚验证、审计落库顺序执行。Renderer 包不得导入 shell 执行器；所有外部调用由注册客户端完成。

| 检查 | 通过条件 |
|---|---|
| 枚举 | 仅 12 类绑定可构造 |
| 路径 | 每类路径解析器有拒绝测试 |
| 类型 | schema 类型转换可逆 |
| 冲突 | CAS 冲突不覆盖外部修改 |
| 回滚 | 回滚后 Hash 恢复 |
| 安全 | shell、模板执行、任意 URL 均拒绝 |
| 证据 | 三态升级引用实验产物 |
| 机密 | 明文不进日志和 diff |
| 重试 | 仅临时错误重试三次 |
| 审计 | 每次请求有 request_hash |

任何未注册 binding 或缺少 policy 的请求都必须失败，不得以默认 Renderer 兜底。

+## 10. 测试矩阵

| 类别 | 断言 |
|---|---|
| 单元 | 每种 binding 的路径、类型和回滚 |
| 集成 | policy、Worker、审计和重试协作 |
| 契约 | RenderRequest/Result 字段稳定 |
| 安全 | shell、模板注入、越界路径均拒绝 |
| 端到端 | 渲染后健康检查和正确性门禁通过 |
| 回归 | policy Hash 变化产生新契约 |

测试必须覆盖空值、数组、中文编码、敏感值、CAS 冲突、API 超时、SQL 注入字符串和回滚失败。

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

