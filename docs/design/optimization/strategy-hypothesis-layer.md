# ② 策略/假设层（14 节点）

状态：设计已确认，实现部分落地
实现现状：见 `docs/gap-analysis/design-docs-landed-status.md`
上游设计：《RSI 自进化核心流程设计》§4（`docs/design/evolution-core-flow-design.md`）
本文件来源：`docs/archive/handoff/codex-答复-②策略假设层.md` 的有效答复正文（该文件 `:1599-2368`；
`:2372` 起是同一内容的重复副本，未采用）

> **执行层口径（全篇统一）**
>
> 真实实验执行由 `Runner` / `Worker` 完成；
> ②③ 只负责策略、候选生命周期和结果消费；
> 23 节点仅作为契约状态机与审计规格保留（见 `docs/decisions/adr-001-④执行层以n32为准.md`）。
>
> 因此本文所有「交给 ④ 执行」的表述均已改写为「交给 `Runner`/`Worker` 执行」。

---

## 1. 领域职责

② 是**组内闭环、组间由 ①-B 调度**的策略层：它把「当前最优 / Pareto 集 / 历史证据」变成一组可执行的候选假设，
给候选分配组内预算，接收候选轮结果，对一组假设下终态结论，并把「是否继续下一组」的建议交回 ①-B。

它**不负责**：修改全局最优（只能由 Evaluator 的可信结果推进）、修改任务状态、修改任务级预算、执行实验、生成候选的具体变更内容（那是 ③ 的节点 1-3）。

原文对该边界的表述：**「②不能直接修改全局最优、任务状态或任务级预算；③负责候选，`Runner`/`Worker` 负责实验，Evaluator 负责可信评价。」**

---

## 2. 输入 / 输出契约

### 2.1 输入 `HypothesisGroupInput`（来自 ①-B）

| 字段 | 类型 | 生产者 | 消费者 |
|---|---|---|---|
| `RunID` | string | ①-B（`EvolutionRun`） | ② 全部节点（审计主键） |
| `Entry` | `EvolutionEntry` | ①-A 节点 24（`enter_evolution`） | 节点 1、2、7（搜索空间与基线来源） |
| `GroupNo` / `GroupID` | int / string | ①-B（组分配） | 节点 9、11、13（组身份） |
| `GroupBudget` | `*BudgetPool` | ①-B（任务级 → 组级） | 节点 9（组级 → 候选逻辑级） |
| `Previous` | `*HypothesisGroupResult`（只读） | ①-B（上一组结果） | 节点 1、8（历史信号）、节点 10（搜索模型更新） |
| `CurrentState` | `EvolutionStateView` | ①-B（进化证据状态） | 节点 1、12（最优/Pareto 更新） |
| `Evidence` | `EvidenceView` | ①-B（历史证据快照） | 节点 1、2（瓶颈取证） |
| `Capabilities` | `adapter.CapabilityProfile` | Adapter Manifest | 节点 3、6（变更类型合法性） |

**输入约束（原文）**：`Entry` 必须来自 ①-A 节点 24 且契约已冻结；`GroupBudget` 必须是 ①-B 分配的子池，② 不得访问或修改任务级池；`Previous` 只读；`ValidatedParameters` 是默认搜索空间；源码/制品/运行时变更只有对应 `CapabilityProfile` 允许时才可生成。

`EvolutionStateView` 内含四件：`OriginalBaseline` / `CurrentAccepted` / `HistoricalBest` / `CurrentPareto []CandidateEvaluation`。

### 2.2 输出

**控制输出** `HypothesisGroupResult`（给 ①-B，类型已存在于 `internal/controlplane/group_decision.go:58`）：

| 字段 | 类型 | 消费者 |
|---|---|---|
| `GroupID` | string | ①-B（组归属） |
| `Decision` | `HypothesisGroupDecision`（`CONFIRMED`/`REJECTED`/`INCONCLUSIVE`/`VOID`） | ①-B（组终态） |
| `CandidateCount` / `CompletedCount` / `AcceptedCount` / `RegressionCount` / `InconclusiveCount` | int | ①-B（失败计数与终止判断；**VOID 不计入失败计数**） |
| `InfrastructureFault` / `DependencySaturated` | bool | ①-B（判 `VOID` 的依据） |
| `BestCandidateID` | string | **仅作提示**；推进全局最优必须走 `ApplyEvaluatorDecision`（见 §5） |
| `ParetoCandidateIDs` | []string | ①-B（Pareto 展示与记录） |
| `ContinuationRequest` | `GroupContinuationRequest` | ①-B（是否继续下一组） |

**证据输出** `HypothesisGroupRecord`（不可变审计对象，给审计/恢复/搜索模型/③）：

| 字段 | 类型 | 消费者 |
|---|---|---|
| `RunID` / `GroupNo` / `GroupID` | string / int / string | 审计主键、恢复 |
| `InputDigest` | string | 审计（输入可复现性） |
| `Hypotheses` | []`HypothesisRecord` | ③（生成候选的依据）、审计 |
| `SearchPlan` | `SearchPlan` | ③ 节点 1（生成候选的输入） |
| `Strategy` | `SearchStrategy` | 搜索模型更新（节点 10）、审计 |
| `StopPolicy` | `GroupStopPolicy` | 恢复（判断组是否该停） |
| `EvidenceRefs` | []string | 审计（证据可追溯） |
| `Result` | `HypothesisGroupResult` | ①-B、审计（与 `evolution_group_applications` 对应） |

> 分工原文：**`HypothesisGroupResult` 是给 ①-B 的控制输出；`HypothesisGroupRecord` 是给审计、恢复、搜索模型和 ③ 使用的证据输出。**
> 注：原文另提到策略版本要写入 `HypothesisGroupRecord.StrategyVersion`，但给出的结构体字段表里没有该字段 —— **结构体与文字不一致，属原文自身缺陷**（实现时以"在 `Strategy` 内携带版本"或新增字段二者取一，需在实现 PR 中定）。

### 2.3 循环形态

14 个节点**不是一次性线性执行**：

```text
节点 1-9：组初始化，一次
节点 10 ：循环接收 ③ 返回的候选轮结果
节点 11-13：组结束时一次
节点 14 ：产生继续/停止建议，返回 ①-B
```

服务签名（原文）：`RunGroup(ctx, in HypothesisGroupInput, rounds <-chan CandidateRoundResult) (HypothesisGroupRecord, error)`。
节点 10 收到「组预算用尽 / 停止条件满足 / ③ 明确无法继续」后，才进入节点 11。

---

## 3. 状态与生命周期

### 3.1 组级状态机

```mermaid
stateDiagram-v2
    [*] --> 初始化: ①-B 传入 HypothesisGroupInput
    初始化 --> 生成中: 节点 1-9 完成（一次）
    生成中 --> 收轮中: SearchPlan + 组预算已固定
    收轮中 --> 收轮中: 节点 10 接收一轮 CandidateRoundResult
    收轮中 --> 决策中: 预算用尽 / 停止条件满足 / ③ 无法继续
    决策中 --> 已终态: 节点 11-13 产出 Decision
    已终态 --> [*]: 节点 14 交回 ①-B

    note right of 收轮中
        文档未给出收轮次数上限；
        上限由 StopPolicy（MaxRounds）决定
    end note
```

### 3.2 假设终态（§4.2，四值）

`ACCEPTED` / `REJECTED` / `INCONCLUSIVE` / `VOID`

代码位置：`internal/controlplane/hypothesis_group.go:203-209`（`HypothesisStatus` + `IsTerminal()`）。

**但没有任何函数把一个假设标记为某状态** —— 该枚举当前只有 `IsTerminal()` 的 `switch` 与 plan builder 的占位调用读取。
按 AGENTS.md「不许定义没有生产者的枚举值」，这是需要处置的形态（见 §7）。

### 3.3 组级决策判据（§7.4 原文）

| 结论 | 判据 |
|---|---|
| `CONFIRMED` | 至少一个候选 `ACCEPTED` |
| `REJECTED` | 所有候选完成实验且均为 `REGRESSION`（实验有效），且候选预算用尽 |
| `INCONCLUSIVE` | 出现 `INCONCLUSIVE`，或预算未用尽 |
| `VOID` | 基础设施无效 / 依赖饱和 —— **不计入假设失败计数** |

---

## 4. 逐节点规格（14 个）

职责/输入/输出列取自原文有效答复；**原文只对节点 2、3、5、8、9、12 给出了专属设计段落**，
其余节点的职责取自设计文档 §4 的节点名，输入/输出取自类型契约（标明来源）。
失败分类凡原文未给出者一律写「原文缺失」，不补写。

| # | 节点 | 职责 | 输入 | 输出 | 失败分类 | 实现状态 |
|---|---|---|---|---|---|---|
| 1 | 汇总当前最优、Pareto 集和历史证据 | 把四类状态装进 `EvolutionStateView` 供后续节点用 | `CurrentState`、`Evidence`、`Previous` | `EvolutionStateView` | 原文缺失（未定义失败分支） | 🟡 `EvolutionEvidenceState` / `NewEvolutionEvidenceState`（`hypothesis_evidence.go:178`、`:187`），层外引用 0 |
| 2 | 分析瓶颈和可优化空间 | 分层取证（历史指标 → 依赖拓扑 → Adapter 运行指标/日志/trace → 静态分析 → 都无则低置信低风险候选）；把依赖饱和分为「可绕开 / 硬容量上限 / 环境假瓶颈」 | `Entry`（依赖拓扑、工作点）、`Evidence` | `BottleneckAnalysis`、`OptimizationOpportunity`、`DependencyContext` | `ANALYSIS_LIMITED`（无 profiling ≠ 无瓶颈，降风险与预算、不阻断） | 🟡 `AnalyzeBottleneck`（`bottleneck.go:234`）、`EstimateOpportunity`（`:381`）、`BuildDependencyContext`（`:426`），层外引用 0 |
| 3 | 生成一个或多个候选假设 | 三路合并生成草案（`HISTORY`/`RULES`/`LLM`/`USER`）；**LLM 只能生成草案，不能直接进 ③** | `Evidence`、`Capabilities`、`SearchPlan` | []`HypothesisDraft` | 原文缺失（生成失败未定义） | ❌ **无 `HypothesisGenerator` 接口、无 `Generate` 实现**；`HypothesisDraft` 结构存在但只在 `hypothesis_validation.go:659` 被**占位构造**（`_ =`）⇒ 无生产者 |
| 4 | 记录证据、机制、预期方向和风险 | 把草案的 claim / mechanism / evidenceRefs / expectedEffects / risks / change / falsification 结构化 | 节点 3 的 `HypothesisDraft` | `HypothesisDraft`（补齐后） | 原文缺失 | 🟡 结构字段齐（`HypothesisDraft`），**无写入/装配者**；`AssessRisk`（`:508`）承担风险部分 |
| 5 | 执行风险、约束和可证伪校验（含 `NEEDS_USER_INPUT` 出口） | 校验：能力允许 / 可物化 / 有可观测指标 / 有方向阈值与统计判定 / 有失败回滚路径 / 不违反硬约束 / 不与已实验重复 / 有证据或标探索性 | `HypothesisDraft`、冻结契约、`CapabilityProfile` | `ValidationResult`、`FalsifiabilityResult`、`RiskAssessment` | `FALSIFIABLE` / `NEEDS_USER_INPUT`（不耗预算、不建候选）/ `NOT_FALSIFIABLE`（拒）/ `RISK_REJECTED`（拒） | 🟡 `ValidateHypothesis`（`:242`）、`CheckFalsifiability`（`:385`）、`AssessRisk`（`:508`），层外引用 0 |
| 6 | 确定变更类型：参数/配置/运行时/源码/制品 | 五类 `CandidateChange` 与 Adapter 能力矩阵求交，判该变更类型是否允许生成 | `CandidateChange`、`CapabilityProfile` | `ChangeType` + 是否允许 | 原文缺失（矩阵不满足时的处置未写） | 🟡 `DetermineChangeType`（`:108`），层外引用 0 |
| 7 | 生成候选搜索计划 | 产出 `SearchPlan`（`MaxCandidates`、允许的参数名、策略收窄） | `EvolutionStateView`、`Strategy`、`Entry.ValidatedParameters` | `SearchPlan` | 原文缺失 | 🟡 `BuildSearchPlan`（`hypothesis_strategy.go:169`），层外引用 0 |
| 8 | 选择探索与利用策略 | 四值确定性选择：`EXPLOIT_ONLY` / `EXPLORE_EXPLOIT` / `PURE_EXPLORE` / `RECOVERY_EXPLORE` | `StrategySignals`（历史改善率、证据置信度、剩余预算、重复率、近期未决率、机会数、风险等级）+ `meta.StrategyPolicy` | `SearchStrategy` | 原文缺失（信号缺失时默认值未定义） | 🟡 `SelectStrategy`（`:113`），层外引用 0 |
| 9 | 设置组级预算、停止条件和失败计数 | 在 ①-B 传入的**组池内**分配候选逻辑级额度；定组内候选上限、轮次上限、失败上限、基线重测周期 | `GroupBudget`、`SearchPlan` | `CandidateBudget` 列表、`GroupStopPolicy` | 组预算耗尽 ⇒ `INCONCLUSIVE`（**不是 `REJECTED`**） | 🟡 `AllocateHypothesisBudget`（`:223`）、`DefaultGroupStopPolicy`（`:277`），层外引用 0 |
| 10 | 接收候选轮结果并更新搜索模型 | 循环消费 `CandidateRoundResult`，更新搜索模型信号（重复率、未决率、改善率） | `rounds <-chan CandidateRoundResult` | 聚合 `CandidateRoundAggregate` + 更新的 `StrategySignals` | 原文缺失 | 🟡 `ReceiveCandidateRound`（`evaluator_gate.go:170`），层外引用 0 |
| 11 | 执行组级决策 | 由统计数字推导组终态（不信任调用方传入的结论） | 全部 `CandidateRoundAggregate` | `HypothesisGroupDecision` | 四终态 + **`VOID` 不计失败** | 🟡 `DecideGroupFromRounds`（`evaluator_gate.go:221`）、`DecideGroup`（`group_decision.go:94`），层外引用 0 |
| 12 | 更新当前最优或 Pareto 集 | 生成「本组证据上的更新候选」`GroupUpdate`（**不是**直接改全局状态） | 组内评价、`EvaluationVerdict` | `GroupUpdate{GroupBest, ParetoFront, EvaluatorVerdict}` | 原文缺失（退步组处置见 §5） | 🟡 `UpdateGroupBest`（`evaluator_gate.go:300`），层外引用 0 |
| 13 | 记录假设状态（证实/证伪/未决/环境无效） | 给每个假设定终态并落审计 | 节点 11 的结论 + 单假设证据 | `HypothesisStatus` 四条记录 | 原文缺失 | 🟡 类型齐（`hypothesis_group.go:203`）、`HypothesisGroupRecord` 承载（`:127`）；**无赋值者** |
| 14 | 判断是否生成下一组假设或终止任务 | 产出继续/停止建议交回 ①-B（**不自作终止**） | `HypothesisGroupResult`、`EvolutionRun`、`GroupContext` | `EvolutionStopReason` + `GroupContinuationRequest` | 原文缺失 | 🟡 `ResolveGroupContinuation`（`group_decision.go:217`），层外引用 0 |

**关于节点 1 / 4 / 6 / 10 / 11 / 13 / 14 的诚实说明**：原文（`docs/archive/handoff/codex-答复-②策略假设层.md` `:1599-2368`）**没有为这些节点写专属设计段落**，只给了类型契约与决策规则。上表的职责取自设计文档 §4 节点名，输入/输出取自类型字段，未补写原文没有的行为约定。

---

## 5. 与其它层/模块的接口

| 对端 | 方向 | 内容 | 生产者 → 消费者 |
|---|---|---|---|
| ①-B（`EvolutionRun`） | ①-B → ② | `HypothesisGroupInput`（含组池、只读前一组结果） | ①-B 生产 / ② 消费 |
| ①-B | ② → ①-B | `HypothesisGroupResult` | ② 生产 / ①-B 消费并写 `evolution_group_applications` |
| ③ | ② → ③ | `SearchPlan` + `Hypotheses`（经 `HypothesisGroupRecord`） | ② 生产 / ③ 节点 1-3 消费 |
| ③ | ③ → ② | `CandidateRoundResult`（六类轮状态） | ③ 生产 / ② 节点 10 消费 |
| `Runner` / `Worker` | ② 不直接调用 | 实验执行 | ③ 经 `ExperimentDispatcher` 触发；② 只消费汇总结果 |
| Evaluator | ② 只能消费 | `Accepted` 评价 + `EvaluatedBest` 签名引用 | Evaluator 生产 / ② 节点 12 消费 |
| Knowledge | ② → Knowledge | 组结论作为结构化事实候选（退步结果也必须保留） | ② 生产 / Knowledge 消费（**不得删除退步组**） |
| `internal/meta/` | 双向边界 | ②：按运行信号选策略；`meta`：策略版本、晋级、回滚、离线/影子评估 | 边界原文：**「Evaluator 正确性门禁不允许被策略版本修改」** |

### 5.1 节点 12 与 ①-B `ApplyGroupDecision` 的分工（原文强约束）

| | ② 节点 12 | ①-B `ApplyGroupDecision` |
|---|---|---|
| 职责 | 生成「本组证据上的更新候选」`GroupUpdate` | 把已确认的组结果应用到任务级控制状态 |
| 权限 | 不能改 `CurrentAccepted` | 可以，但**只能凭 Evaluator 可信结果** |

原文判定：当前代码的 `BestCandidateID` **过于宽泛**（信任调用方传入的字符串），应改为只接受带签名/引用的结果：

```go
func (r *EvolutionRun) ApplyEvaluatorDecision(res HypothesisGroupResult, best *EvaluatedBest) error
```

强制规则（原文）：`best == nil || Verdict != ACCEPTED || EvaluatorID == "" || EvidenceHash == ""` ⇒ `ErrUntrustedEvaluatorResult`。
同时：退步组 / 无效组 / 未决组**不得**修改当前接受版本；所有组结果仍必须落库，退步结果不可删除。

---

## 6. 审计与恢复要求

| 对象 | 是否必须落库 | 说明（原文） |
|---|---|---|
| `HypothesisGroupRecord` | **必须** | 审计/恢复/搜索模型/③ 的唯一证据来源；不可变 |
| `OriginalBaseline` | **必须**（复用 ①-A 基线快照） | `Immutable: true` |
| `CurrentAccepted` / `HistoricalBest` / `GroupBest` / `RoundParetoFront` | **必须**（新增进化证据/候选评价表） | 不放进 ①-A 实体 |
| `EvolutionRun` | 只存当前状态指针和摘要字段 | 不承载完整证据 |
| 策略版本 | 必须可追溯 | 原文要求在 `HypothesisGroupRecord` 中记录（字段缺失，见 §2.2 注） |

**恢复规则**：`RestoreEvolutionEvidenceState(snap EvidenceStateSnapshot)`（`hypothesis_evidence.go:286`）用于从快照重建五概念状态；
重复投递必须幂等（原文列入 ③ 前置契约第 20 条「组恢复、重复投递和幂等规则」）。

**回滚不得删除历史最佳记录**（原文）：历史最佳 = 曾被 Evaluator 确认的最高质量版本，当前接受版本 = 当前部署/运行的版本；
两者可同时存在且不同（例如历史最佳因环境不兼容、回滚、部署失败或人工撤回而不再运行）。

---

## 7. 实现状态总表

| 状态 | 数量 | 节点 |
|---|---|---|
| ✅ 已接线（有生产调用者） | **0** | — |
| 🟡 已实现无调用者 | **13** | 1、2、4、5、6、7、8、9、10、11、12、13、14 |
| ❌ 未实现 | **1** | 3（生成候选假设） |

**与 `docs/gap-analysis/design-docs-landed-status.md` 一致**（该文件记录 ②：1 个 ❌、13 个 🟡、0 个 ✅）。

### 7.1 需要处置的形态（不是"待办"，是缺陷）

1. **节点 3 无生产者**：`HypothesisDraft` 只在 `hypothesis_validation.go:659-660` 被 `_ =` 占位构造。
   这使节点 4/5/6 的入参**只能来自测试**。
2. **`HypothesisStatus` 四值无赋值者**（`hypothesis_group.go:203-209`）：唯一读取者是 `IsTerminal()` 的 `switch` 与 plan builder 占位调用。
   按 AGENTS.md「不许定义没有生产者的枚举值」，需接线或销案。
3. **`HypothesisGroupDecision` 四终态无生产者**：`DecideGroup` / `DecideGroupFromRounds` 有实现，但层外引用 = 0
   ⇒ 这四个值在运行期永远只由测试产生。
4. 全部 13 个 🟡 节点的**外部调用者 = 0**（检索范围：`cmd/`、`internal/{agent,optimizer,worker,experiment,adapter}`）。

### 7.2 接线还是销案

World A（`Runner` → `optimizer.Engine.Run`）当前只做「参数搜索 + 单轮评价」，**没有组/假设概念**，
所以 ② 的 13 个节点在 World A 中**没有等价物**（不同于 ③ 有 8 个节点存在等价流程）。

因此这 13 个节点只有两条路，必须明确选一条并写进 backlog：
- **接线**：需要先补节点 3 的假设生成器，否则整条组闭环没有入口；
- **销案**：在 backlog 写明「当前平台不具备组级假设管理能力」，并同步处置上述三处无生产者枚举。
