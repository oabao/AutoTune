# 依赖能力基线与独立 Baseline Job

> 状态：设计已确认 / 待实现
> 实现现状：已有基线样本/快照与负载矩阵能力，但没有独立 BaselineJob，且 WorkPoint 仅有 4/6 对账字段（详见 docs/gap-analysis/design-docs-landed-status.md）。
> 关联 ADR：docs/decisions/adr-001-④执行层以n32为准.md

## 1. 领域职责（负责什么、不负责什么）

Baseline Job 独立测量真实依赖和程序在工作负载下的稳定能力，生成容量曲线、推荐工作点和可复用基线。它不是优化任务子步骤，不修改候选、不接受优化收益、不替代正确性 Evaluator。

## 2. 核心概念与数据结构（表格：概念 | 职责 | 生产者 | 消费者）

| 概念 | 职责 | 生产者 | 消费者 |
|---|---|---|---|
| BaselineJob | 独立任务 ID、契约/环境/依赖/数据 Hash、状态和采样策略 | 用户/平台 | 基线调度器、UI |
| LoadMatrix | 负载维度、用例、策略、上限和聚合方式 | 用户/Adapter | BaselineJob |
| BaselineSample | 一个工作点的指标、时间、采集是否成功 | Worker/采样器 | 曲线生成器 |
| CapacityCurve | 输入负载到吞吐、延迟、错误、积压的曲线及证据 | 曲线生成器 | 推荐器、UI |
| WorkPointRecommendation | 推荐点、计算依据、风险与阈值 | 平台 | 授权人、优化任务 |
| Reconciliation | produced/accepted/rejected/queued/completed/failed 六项及窗口 | Worker/依赖观测器 | 有效性门禁 |
| BaselineSnapshot | 绑定四类 Hash、样本、漂移、确认记录 | BaselineJob | 优化任务、Evaluator、知识库 |

## 3. 状态机（Mermaid + 每个转移的触发者与前置条件）

```mermaid
stateDiagram-v2
  [*] --> CREATED
  CREATED --> SAMPLING: 平台校验契约与资源
  SAMPLING --> CURVE_BUILT: 样本窗口完成
  SAMPLING --> INVALID: 对账/稳定性失败
  CURVE_BUILT --> PENDING_CONFIRMATION: 推荐点与证据齐全
  PENDING_CONFIRMATION --> CONFIRMED: 授权人确认
  PENDING_CONFIRMATION --> REJECTED: 授权人拒绝并填写原因
  CONFIRMED --> [*]
  INVALID --> [*]
```

平台创建并采样；曲线生成器计算；授权人确认或拒绝。依赖饱和、积压、错误或无法对账必须进入 INVALID；未 CONFIRMED 的 BaselineSnapshot 不得启动正式优化。

## 4. 流程图（Mermaid）

```mermaid
flowchart LR
  A[独立 BaselineJob] --> B[负载矩阵采样]
  B --> C[六项对账+稳定性]
  C -->|有效| D[容量曲线]
  D --> E[推荐工作点]
  E --> F[人确认]
  F --> G[可复用 BaselineSnapshot]
  C -->|无效| X[INVALID，禁止优化]
```

容量曲线按单调增加的负载窗口采样；每个窗口保存原始指标和六项对账，按吞吐、延迟、错误率、积压增长和稳定性形成曲线。推荐点取满足正确性/错误/积压阈值且仍有余量的最高稳定点；平台计算，人确认，确认后的 Snapshot 由多个任务按四类 Hash 复用。

## 5. 接口契约（与其它模块的接口，每条写清生产者与消费者）

| 接口 | 生产者 | 消费者 | 约束 |
|---|---|---|---|
| `CreateBaselineJob` | 用户/平台 | 基线调度器 | 独立 Job，不挂在优化任务下 |
| `CollectBaselineSample` | Worker/依赖观测器 | Job | 保存原始指标、窗口和对账 |
| `BuildCapacityCurve` | 平台 | 推荐器/UI | 只消费有效窗口 |
| `RecommendWorkPoint` | 平台 | 授权人 | 带阈值、余量、证据引用 |
| `ConfirmBaseline` | 授权人 | Job/优化门禁 | 原因和时间必填 |
| `ReuseBaseline` | 优化任务 | Evaluator | 校验契约、环境、依赖、数据四类 Hash |
| `Reconcile` | 观测器 | 有效性门禁 | 六项字段齐全；任何无法对账即无效 |

## 6. UI 展示设计（强制）

以“基线星轨 + 容量曲线图表 + 六项对账玻璃面板 + 推荐点气泡”呈现。采样窗口有真实 `sample_id` 和时间戳时沿轨道显示流动光效；无采样数据只显示呼吸脉冲。真实字段为 Job 状态、负载参数、六项计数/速率、延迟/错误/积压、曲线点、推荐工作点、四类 Hash、`confirmed`、确认人和原因。被调优程序进化展示程序在不同负载下的真实能力边界；平台自身进化展示基线复用率、失效原因和确认审计。

## 7. 实现现状与差距（逐项：设计点 | 代码现状 | 缺什么）

| 设计点 | 代码现状 | 缺什么 |
|---|---|---|
| 独立 Job | `BaselineJob` 全仓零命中 | Job 生命周期、持久化、调度和 UI 出口 |
| 样本/快照 | `internal/controlplane/baseline_entry.go:46-84` 已有样本、快照、确认字段 | 独立 Job 归属和容量曲线实体 |
| 采样 | `internal/benchmark/load_matrix.go:20-95` 有负载矩阵和确定性用例生成 | BaselineJob 采样编排与窗口持久化 |
| 推荐工作点 | `validation_effect.go:432-441` 有 WorkPoint | 推荐计算、人工确认与复用门禁 |
| 六项对账 | `validation_effect.go:433-439` 只有 input/accepted/produced/queue/rejected 相关 4 项 | `completed`、`failed` 及六项一致性规则 |

## 7.1 容量曲线采样算法

BaselineJob 先从 `min_load` 开始，以固定负载维度的几何步长 `next = max(current + step, current * 1.25)` 向上采样；这样低负载区有可比较的分辨率，高负载区不会产生过多重复点。达到第一个不稳定点后，在最后稳定点与第一个不稳定点之间二分，最多补 4 个点，确定拐点而不把二分结果混入原始等距点。

每个负载窗口包含 30 秒 warm-up 和 120 秒 measurement；measurement 内按 10 秒子窗口采集指标。每个窗口至少运行 3 次，使用中位数作为曲线点，MAD 计算离散度。三次运行中任一运行正确性失败、观测缺失或对账失败，该负载点为 INVALID，不用平均数掩盖失败。

“已经饱和”定义为同时满足以下任一主条件及一个保护条件：吞吐连续两个负载点提升低于 5%，或排队增长率连续两个点为正；保护条件是 p99 延迟超过契约阈值、错误率超过 1%、或六项对账无法成立。首次满足的点记录为 `saturation_boundary`，之后不继续提高负载，除非平台配置了上限探测并由授权人确认。

曲线持久化为原始 `BaselineSample` 点集、每次运行的窗口摘要、有效性原因和派生的拟合参数。拟合只用于 UI 平滑显示，不替代点集；推荐和复用始终从原始点集重算。每个点携带四类 Hash、load vector、窗口起止时间、sample IDs 和对账快照。

## 7.2 推荐工作点、余量与复用

推荐目标是“满足正确性、错误率、p99 延迟和积压约束的最高稳定吞吐”，不是单纯追求最大 produced。候选点必须 `Stable=true`、六项对账通过、错误率不超阈值、queue growth ≤ 0；从候选点中选择 accepted rate 最大者，若相同选择 p99 更低者，再相同选择资源消耗更低者。

余量按每个约束分别计算：吞吐余量为 `(saturation_input - recommended_input) / saturation_input`；延迟余量为 `(limit_p99 - observed_p99) / limit_p99`；错误和积压余量同理。总体余量取最小正值，并保留每项原始分子分母，避免只存一个不可解释的百分比。余量小于 10% 的推荐点标记 HIGH_RISK，仍可展示但不能自动进入优化。

平台推荐器产生候选和完整计算证据；只有 `CONTRACT_OWNER` 或 `CONTRACT_ADMIN` 可确认，普通审批人只能拒绝。确认必须填写 10–500 字符原因并记录用户、时间、曲线 Hash；拒绝不改变样本，只结束当前 Snapshot。

复用必须同时匹配四类 Hash：`contract_hash`（程序和 Renderer 规则）、`env_fingerprint`（Worker/资源/镜像环境）、`dependency_hash`（依赖版本和配置）、`dataset_version_hash`（输入数据版本）。优化任务创建时锁定四类 Hash；运行前再次校验，任何一类不匹配都拒绝复用并要求新 BaselineJob。多个任务可引用同一 CONFIRMED Snapshot，引用是只读的。

## 7.3 六项对账定义与一致性规则

`produced` 是生产者在窗口内生成的事件/记录数；`accepted` 是入口校验通过并进入处理队列的数；`rejected` 是入口明确拒绝并带原因的数；`queued` 是窗口结束时仍处于在途队列的数量，不是累计入队数；`completed` 是窗口内成功完成并被结果存储确认的数；`failed` 是窗口内终态失败并被错误记录确认的数。六项都来自观测器或依赖系统原子计数，不能由 UI 推算。

对账采用窗口边界公式：`accepted + rejected = produced`；`accepted + opening_inflight - completed - failed = closing_inflight`；`queued` 必须等于 `closing_inflight`，允许误差为 0（计数型指标不接受百分比容忍）。若系统提供重试，重试尝试计入 failed/accepted 的明细，但逻辑事件只在顶层计数一次。

以下任一情况即 `RECONCILIATION_FAILED`：第一式不成立、第二式不成立、queued 与 closing_inflight 不相等、任一计数为负、时间窗口重叠/缺口、或六项来自不同 observation epoch。失败窗口不能进入曲线、推荐或知识库；Job 进入 INVALID，并保留原始计数供审计。

## 7.4 失效、漂移和重跑

窗口稳定性使用现有 `BaselineMinSamples=3`（`internal/controlplane/baseline_entry.go:37-43`）和指标漂移记录；任一核心指标漂移超过 `DefaultDriftThreshold=0.05` 即需重跑该点。重跑使用相同四类 Hash 和相同 load vector，若环境或依赖变化则创建新 Job，不覆盖旧样本。

+## 7.5 采样数据与派生字段

| 字段 | 来源 | 规则 | 消费点 |
|---|---|---|---|
| load_vector | LoadMatrix | 规范化并排序维度 | 曲线横轴 |
| window_start/end | Worker | 保存窗口边界 | 窗口切分 |
| metrics_raw | 观测器 | 原样保存 | 审计 |
| metrics_aggregate | 曲线生成器 | median、p95、MAD | 推荐器 |
| validity | 门禁 | VALID/INVALID + code | 状态机 |
| saturation_boundary | 曲线生成器 | 首个饱和点 | 余量计算 |
| curve_hash | 平台 | 点集规范化 Hash | Snapshot |

派生字段必须能由原始样本重算；重算得到的 curve_hash 不同则拒绝推荐并重建曲线。

## 7.6 状态、权限与重复提交

只有平台调度器能进入 SAMPLING，只有曲线生成器能进入 CURVE_BUILT，只有 CONTRACT_OWNER 或 CONTRACT_ADMIN 能确认/拒绝。状态转移使用 job_id、current_state、version 的 CAS，重复消息幂等返回已有结果。Worker 不能直接把 Job 标记为 CONFIRMED。

采样拥有独立 Worker lease 和数据快照，只能读取契约和依赖，不能读取或修改优化候选。失败后不发布部分点；重跑创建新 Job，并通过 supersedes_job_id 追溯旧 Job。

## 7.7 UI 具体字段与视觉约束

顶部显示 baseline_id、Job 状态、当前窗口、四类 Hash 和确认状态；左栏显示 sample_id、时间窗和三次运行状态；中栏显示 accepted/produced、p99、queue growth 曲线；右栏显示推荐值、每项余量、确认人、时间和原因；底部面板显示六项原始计数及两条等式左右值和差值。

星轨只有收到真实 sample event 才显示窗口移动；推荐点为绿色实心，未确认为黄色描边，失效点为红色空心且不连接稳定曲线。


## 8. 验收标准（可机械判定的断言）

1. BaselineJob 可独立创建、采样、生成曲线、待确认、确认/拒绝，且不属于任何优化任务子步骤。
2. 每个曲线点可追溯到负载输入、原始样本、时间窗、四类 Hash 和六项对账。
3. 推荐点的计算结果、阈值、余量和证据可重放；确认人和原因不可缺失。
4. 未确认基线启动正式优化必被拒绝。
5. 依赖饱和、积压增长超阈值、错误超阈值或六项无法对账，Job 必为 INVALID，实验不得计入有效结果。
6. `completed` 与 `failed` 字段存在并参与对账；六项不一致可机械判定。
+## 8.1 实现检查清单

实现顺序固定为 Job 持久化、窗口调度、观测采集、六项对账、曲线生成、推荐、人工确认和复用门禁。优化器只能消费 CONFIRMED Snapshot。

| 检查 | 通过条件 |
|---|---|
| 独立性 | Job 不挂在优化任务步骤下 |
| 采样 | 每点三次且有 warm-up/measurement |
| 饱和 | 规则可由点集重算 |
| 对账 | 两条等式和 queued 严格一致 |
| 曲线 | INVALID 点不参与推荐 |
| 推荐 | 最高稳定吞吐且余量可解释 |
| 确认 | 角色、时间、原因齐全 |
| 复用 | 四类 Hash 全匹配 |
| 漂移 | 超 5% 触发重跑 |
| 审计 | 原始计数不可覆盖 |

没有完整六项对账或确认记录的快照永远不可进入正式优化。

+## 9. 测试矩阵

| 类别 | 断言 |
|---|---|
| 单元 | 几何采样、二分、饱和和余量计算 |
| 集成 | 观测器、窗口、曲线和 Snapshot |
| 契约 | 六项字段、四类 Hash、确认记录 |
| 端到端 | 独立 Job 到复用门禁完整通过 |
| 安全 | 未确认或 Hash 不匹配均拒绝 |
| 回归 | 漂移和失效点不进入推荐 |

测试必须覆盖三次采样、缺失计数、负数、窗口缺口、重试、积压增长和并发确认。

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

