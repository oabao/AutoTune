# ③ 候选管理层（20 节点）

状态：设计已确认，实现部分落地
实现现状：见 `docs/gap-analysis/design-docs-landed-status.md`
上游设计：《RSI 自进化核心流程设计》§5（`docs/design/evolution-core-flow-design.md`）
本文件来源：`docs/archive/handoff/codex-答复-③候选管理层.md` 的有效答复正文（该文件 `:1904-2846`；
`:2853` 起是同一内容的重复副本，未采用）。原文自述「以 `docs/design/evolution-core-flow-design.md §5–§9` 和现有 ② 类型为准」。

> **执行层口径（全篇统一）**
>
> 真实实验执行由 `Runner` / `Worker` 完成；
> ②③ 只负责策略、候选生命周期和结果消费；
> 23 节点仅作为契约状态机与审计规格保留（见 `docs/decisions/adr-001-④执行层以n32为准.md`）。
>
> 原文用「④」指代执行层。本文一律改写为 `Runner`/`Worker`，并在节点 9/10 处给出对应的**真实**执行入口。

---

## 1. 领域职责

③ 是**候选编排与评价层**，不是实验执行层。它把 ② 给的 `SearchPlan` 变成一批**身份不可变、内容已冻结**的候选，
预筛掉不可能成立的、去重并查缓存，分配候选/尝试/重试三级预算，调度执行、收集结果、做统计评价与分类、
算双重收益与 Pareto、给出推荐或转人工，最后把候选轮结果回传给 ②。

它**不负责**：决定试什么（② 的职责）、一次实验如何安全执行并产生事实结果（`Runner`/`Worker` 的职责）、
全局最优与任务终态（①-B 的职责）。

原文边界一句话：

```text
②：决定试什么、试多少候选
③：决定候选如何冻结、调度、比较、评价
Runner/Worker：决定一次实验如何安全执行并产生事实结果
①-B：决定全局最优、跨组预算和任务终态
```

原文对**批次形态**的界定（不是逐候选同步循环）：

```text
生成整批 → 冻结整批 → 预筛整批 → 去重整批
→ 预算分配 → 并发调度 → 收集结果
→ 统计评价 → Pareto → 回传
```

---

## 2. 输入 / 输出契约

### 2.1 输入 `CandidateRoundInput`（来自 ②）

| 字段 | 类型 | 生产者 | 消费者 |
|---|---|---|---|
| `RunID` / `GroupID` / `RoundID` | string | ② / ①-B | 节点 19（落库主键）、节点 20（回传对应） |
| `Entry` | `EvolutionEntry` | ①-A 节点 24 | 节点 3、5（物化基准、`ValidatedParameters`） |
| `SearchPlan` | `SearchPlan` | ② 节点 7 | 节点 1（生成候选）、节点 7（预算额度） |
| `GroupBudget` | `*BudgetPool` | ② 节点 9（组级子池） | 节点 7（→ 候选逻辑级） |
| `Evidence` | `EvidenceStateSnapshot` | ②（进化证据状态） | 节点 13、14（双收益比较基准） |
| `Constraints` | []`OptimizationConstraint` | ② / 冻结契约 | 节点 5（预筛）、节点 17（排序不得覆盖） |

**输入校验（原文，`Validate()` 必须满足）**：`Entry.ContractHash != ""`、`Entry.Baseline != nil`、`Entry.WorkPoint` 有效、
`SearchPlan.MaxCandidates > 0`、`GroupBudget != nil` 且必须是组级子池、
所有 `ParameterNames` 均来自 `Entry.ValidatedParameters`、`contract_hash`/`env_fingerprint`/`dataset_version` 完整。

### 2.2 输出 `CandidateRoundOutput`（原文：`CandidateRoundResult` **不够**）

| 字段 | 类型 | 消费者 |
|---|---|---|
| `RoundResult` | `CandidateRoundResult`（控制摘要） | ② 节点 10（**只能作摘要，不能承载完整证据**） |
| `Candidates` | []`CandidateRecord` | 审计、节点 19 |
| `Experiments` | []`ExperimentRecord` | 审计、节点 19 |
| `Evaluations` | []`CandidateEvaluation` | ②、节点 19 |
| `Pareto` | `ParetoResult` | ②、①-B |
| `Recommendation` | `Recommendation` | ①-B / 人工审批 / 节点 20 |
| `Evidence` | `RoundEvidence` | 审计、恢复 |

### 2.3 与执行层（`Runner`/`Worker`）的接口

原文用 `ExperimentDispatcher` 抽象，实际承担者是 `Runner` + `worker.Dispatcher`：

| 原文方法 | 真实实现对应物 | 状态 |
|---|---|---|
| `Submit(ctx, ExperimentRequest) (ExperimentHandle, error)` | `worker.Dispatcher.Claim`（`internal/worker/dispatcher.go:157`）+ Job 入队 | ✅ 已接线 |
| `Collect(ctx, ExperimentHandle) (ExperimentResult, error)` | `WorkerHandler.result`（`internal/controlplane/worker_handler.go:163`）回写 Job 结果 | ✅ 已接线 |

职责切分（原文，已按 ADR-001 改写端名）：

| ③ 负责 | `Runner`/`Worker` 负责 |
|---|---|
| 生成候选 → 分配预算 → 提交执行 → 等待/收集 → 评价与分类 | 物化落盘、构建/部署/运行、正确性检查、回滚、产生不可变 `ExperimentResult` |

> **原文缺失**：`ExperimentRequest` / `ExperimentHandle` / `ExperimentResult` 三个类型的字段表未在答复中给出（PR③-6 只列了类型名与验收条件）。

---

## 3. 状态与生命周期

### 3.1 候选状态机

```mermaid
stateDiagram-v2
    [*] --> 已生成: 节点 1（整批）
    已生成 --> 已冻结: 节点 2 身份 + 节点 4 指纹
    已冻结 --> 预筛失败: 节点 5 校验不通过
    已冻结 --> 重复: 节点 6 去重命中 / 缓存无
    已冻结 --> 已分配预算: 节点 6 通过 + 节点 7/8 预占成功
    已分配预算 --> 执行中: 节点 9 提交
    执行中 --> 评价中: 节点 10 收集到结果
    评价中 --> 已分类: 节点 12/15
    已分类 --> 已排序: 节点 16/17
    已排序 --> 待回传: 节点 18（AUTO_RECOMMENDED / MANUAL_PENDING）
    已排序 --> 已排序: 节点 18 判 AUTO_REJECTED
    待回传 --> [*]: 节点 19 不可变落库 + 节点 20 回传 ②

    预筛失败 --> [*]: 记 INVALID，不耗实验预算
    重复 --> [*]: 记 DUPLICATE，不进结果集合

    note right of 待回传
        ManualPending 需外部审批写入，
        ③ 自身不改全局最优
    end note
```

### 3.2 候选身份的生命周期（节点 2）

`C1 → C1-R1 → C1-R2`：

| 身份 | `LogicalID` | `RootID` | `ParentID` | `RetryNo` |
|---|---|---|---|---|
| `C1` | C1 | C1 | `""` | 0 |
| `C1-R1` | C1 | C1 | C1 | 1 |
| `C1-R2` | C1 | C1 | C1-R1 | 2 |

语义（原文）：retry **不是**新的优化候选、**不产生**新的逻辑候选预算、消耗实验/重试预算。

### 3.3 预算生命周期（节点 7/8）

```text
①-B：任务级 → 假设组级
②  ：假设组级 → 候选逻辑级
③  ：候选逻辑级 → 实验尝试级 → 重试级
```

重复实验与重试不是同一概念：

```text
重复实验：同一候选、同一版本、增加样本量；消耗 attempt budget
重试实验：修复可恢复故障后生成 C1-R1；消耗 retry budget + attempt budget
```

---

## 4. 逐节点规格（20 个）

职责/输入/输出/失败分类取自原文有效答复。原文对 20 个节点**均有对应段落**，唯一的类型缺口是 §2.3 标注的 `ExperimentRequest/Handle/Result` 字段表。

| # | 节点 | 职责 | 输入 | 输出 | 失败分类 | 实现状态 |
|---|---|---|---|---|---|---|
| 1 | 生成一批候选变更 | 按 `SearchPlan` 产出整批 `CandidateChange` | `SearchPlan`、`Entry.ValidatedParameters` | []`CandidateChange` | 原文缺失（生成不出候选的处置未写） | ✅ 已接线（World A：`optimizer.Searcher`，`internal/optimizer/search.go:36`） |
| 2 | 生成不可变候选身份和父子关系 | `LOGICAL`/`RETRY` 两类身份；`candidate_id` 是运行身份、`candidate_hash` 是内容身份，不得混用 | 批次序号、父身份 | `CandidateIdentity` | retry 号非法 / 父子链非法 ⇒ 拒绝（无 `retry_no` 却带 parent，或 `retry_no>0` 无 parent） | 🟡 `NewCandidateIdentity`（`candidate_identity.go:71`）、`NewRetryIdentity`（`:86`）、`ValidateCandidateLineage`（`:113`）；层外引用 0 |
| 3 | 物化参数/配置/运行时/源码/制品变更 | 把变更应用到**隔离 Workspace** 形成可执行快照；五类各有动作；禁止直接改 `Entry.Workspace` 的当前接受版本 | `MaterializeRequest{CandidateID, WorkspaceID, BaseRef, Change}` | `MaterializedCandidate{CandidateID, WorkspaceID, SourceRef, ArtifactRef, DiffHash, ManifestHash}` | 输入非法/能力不支持/patch 无法应用/参数依赖冲突 ⇒ `INVALID` 不可重试；网络·Worker·存储·构建工具临时故障 ⇒ `INFRASTRUCTURE_INVALID` 可 retry | 🟡 `MaterializeCandidate`（`internal/controlplane/materializer.go:127`）；**唯一调用者是已废弃的 23 节点路径**（`stage_handler.go:436`，`NewStageHandler` 无生产调用者）。层外 3 处命中均为同名常量 `NodeMaterializeCandidate`，非函数调用 |
| 4 | 冻结候选指纹和完整变更内容 | `ComputeCandidateHash` 覆盖变更类型/参数名与规范化新值/配置 k-v/runtime knob/源码路径与 patch/制品 ref+hash/物化 manifest hash/稳定排序/schema version；**排除** contract_hash、env_fingerprint、dataset_version、candidate_id、retry_no、时间戳、Worker ID | `CandidateFingerprintInput{Change, ParentLogicalID, MaterializedManifestHash}` | `candidate_hash` | 内容不完整/无法规范化 ⇒ 返回 error（原文：不得产出「看起来合法」的 hash） | 🟡 `ComputeCandidateHash`（`candidate_identity.go:189`）；层外引用 0。**注意**：`NewCandidateRecord` 拒绝空 `MaterializedManifestHash` |
| 5 | 执行硬约束和参数依赖预筛 | 十项检查：min≤max、参数存在、类型匹配、枚举合法、范围合法、互斥、依赖、capability 允许、patch 路径合法、artifact hash/ref 完整；依赖规则**必须来自冻结契约**，③ 不得自行推断 | `CandidateChange`、[]`ValidatedParameter`、[]`OptimizationConstraint` | `PreflightResult{Valid, Violations, DependencyErrors}` | 预筛失败记 `INVALID`：写审计、不进调度、不耗实验尝试预算、释放已预占的候选预算、不计失败假设数 | 🟡 `ValidateCandidateConstraints`（`candidate_prefilter.go:122`）、`PrefilterDependencies`（`:419`）；层外引用 0。World A 侧有 `optimizer/dependency_gate.go` 但只覆盖依赖门禁，不覆盖十项 |
| 6 | 执行候选去重和实验缓存查询 | 两级：候选内容去重（`candidate_hash`，任务内跨组/轮/retry）+ 实验缓存（`QuadHash` 四元组，全局可见范围） | `candidate_hash` + 四元组 | 去重结论 / 缓存命中结果 | 命中可信缓存 ⇒ 不耗预算、生成 `CachedExperimentResult`、进评价、**不标 SKIPPED**；候选重复无缓存 ⇒ 不调度第二次、记 `DUPLICATE`、不进结果集合 | ✅ 已接线（World A：`optimizer.NewQuadHash`，`quad_hash.go:48` + `agent/experiment_memo.go`）。③ 侧只有 plan 说明（`BuildCandidateDedupCachePlan`，`candidate_plans.go:153`） |
| 7 | 分配候选级实验预算 | 在组级子池内分配候选逻辑级额度 | `groupPool`、`CandidateBudgetRequest` | `CandidateExecutionBudget{CandidatePool, AttemptPool, RetryPool, RepeatLimit, RetryLimit}` | 预占失败不创建实验；组池/任务池不得越权消耗 | 🟡 `AllocateCandidateBudget`（`candidate_budget.go:128`）；层外引用 0。原文函数名 `AllocateCandidateExecutionBudget` **全仓 0 命中**（实现用了较短的名字，语义待核） |
| 8 | 分配重复实验和重试预算 | 分账 attempt / retry；retry 不消耗「首次实验额度」 | 同上 | `AttemptPool` + `RetryPool` | 候选预算耗尽仍 `INCONCLUSIVE` ⇒ 候选 `INCONCLUSIVE`、不计失败、不生成 retry；组预算耗尽 ⇒ 组 `INCONCLUSIVE` | 🟡 仅 `NewRetryIdentity`（身份侧）；**重试预算分账无独立实现**（`AllocateCandidateExecutionBudget` 0 命中） |
| 9 | 调度实验执行 | 按批次并发提交，不自建执行能力 | `ExperimentRequest` | `ExperimentHandle` | ③ 不得直接调用 Adapter；所有执行经 Worker/Sandbox；回滚失败 ⇒ 升级 `BLOCKED_ROLLBACK_FAILURE` | ✅ 已接线（World A：`worker.Dispatcher.Claim`，`dispatcher.go:157`）。③ 侧 `ExperimentDispatcher` **无实现** |
| 10 | 收集候选实验结果 | 异步收集，容忍部分失败 | `ExperimentHandle` | `ExperimentResult`（须含四个一致性字段：contract/hash/env/dataset） | 结果缺一致性证据 ⇒ 不得进评价 | ✅ 已接线（World A：`WorkerHandler.result`，`worker_handler.go:163`） |
| 11 | 排除 INVALID/BLOCKED/INCONCLUSIVE 的无效比较 | 把四类从「有效比较集合」剔除，不参与 BH 校正/Pareto/改善率排序/证实证伪，但**保留在审计与结果计数中** | 全部候选结果 | 有效比较集合 | 剔除的类别：`INVALID` / `INFRASTRUCTURE_INVALID` / `DEPENDENCY_SATURATED` / `INCONCLUSIVE` | ✅ 已接线（World A：`optimizer/engine.go:307`「数据不可比：跳过该候选」+ 资格剥夺计数 `QualificationsDisqualified`） |
| 12 | 执行单目标或多目标统计评价 | 单目标：BCa Bootstrap → Alpha Spending → 阈值 → BH → 一个改善率+一个分类；多目标：每指标独立 BCa/方向/阈值 → 同组同指标 BH → 硬约束任一违反即 `INVALID` → 各指标改善 → Pareto → 约束后排序 | 有效比较集合、baseline | `CandidateEvaluation` | 原文：必须复用 `internal/optimizer/statistical_engine.go`（BCa / Alpha Spending / Benjamini-Hochberg），不得重写 | ✅ 已接线（World A：`optimizer/statistical_engine.go`）。③ 侧 `EvaluateCandidateRound`（`candidate_round_eval.go:120`）存在但层外引用 0 |
| 13 | 计算相对当前最优的收益 | 回答「这轮是否继续推进」 | 候选评价、`CurrentAccepted` | `Improvement.AgainstCurrentBest` | 原文：当前最优显著改善但原始基线显著退化 ⇒ `REGRESSION`，不接受 | 🟡 五概念类型齐（`AcceptedVersion`，`hypothesis_evidence.go:87`）；**双收益计算器 `ComputeImprovement` 全仓 0 命中**。World A 只有单收益 `Report.Improvement`（相对基线） |
| 14 | 同时计算相对原始基线的累计收益 | 回答「整个进化过程是否真有累计收益」 | 候选评价、`OriginalBaseline` | `Improvement.AgainstOriginalBase` | 同上（与节点 13 联合判定） | 🟡 同上：`OriginalBaseline` 类型存在（`hypothesis_evidence.go:42`），累计收益计算器不存在；World A 的 `Report.Improvement` 只相对单次基线 |
| 15 | 生成评价分类（五类） | ③ 内部五类：`IMPROVED`/`REGRESSION`/`INCONCLUSIVE`/`INVALID`/`INFRASTRUCTURE_INVALID`；回传 ② 时映射为六类（`IMPROVED→ACCEPTED`，`DEPENDENCY_SATURATED` 单列不并入 INVALID） | 统计评价 | `EvaluationClass` | 原文：`DEPENDENCY_SATURATED` **不能丢失或强行并入 INVALID** | ✅ 已接线（World A：`optimizer/evaluator.go:14-21` 八类常量 + `engine.go:900` 赋值 + `controlplane/persist.go:517` 落库消费）。③ 侧 `MapToRoundStatus`（`candidate_persistence.go:71`）层外引用 0 |
| 16 | 计算 Pareto 前沿（单目标跳过） | 标准非支配排序；A 支配 B 当且仅当所有目标不差且至少一个严格优；硬约束违反者不进前沿 | 有效候选、`ObjectiveSpec` | `ParetoResult` | 原文：硬约束违反 ⇒ 不进有效评价集合、不进 Pareto、分类 `INVALID` | ✅ 已接线（World A：`optimizer.ParetoFront`，`candidate.go:93`）。③ 侧 `BuildParetoFront`（`candidate_round_eval.go:315`）层外引用 0 |
| 17 | 约束后偏好排序（不得覆盖硬约束） | 只作用于「有效候选 ∩ 硬约束通过 ∩ 统计上可比较」；结果用于选推荐、更新 ② 搜索模型、提交 ①-B 全局最优入口、生成审计 | 有效候选、约束、偏好策略 | `Recommendation`（含排序） | 原文：排序**不能覆盖硬约束**，也不能把未显著改善的候选排成 `ACCEPTED` | ❌ `RankConstrained` / `ComputeParetoFront` / `PreferenceOrder` **全仓 0 命中**；无任何排序实现 |
| 18 | 推荐 / 人工决策待定 | 触发条件七条：多 Pareto 候选无法唯一选、涉 SOURCE/ARTIFACT 变更、达标但有业务风险、当前最优与原始基线冲突、排序并列、需人工确认发布/激活、ContractApproval 要求 | `Recommendation` + 审批上下文 | `DecisionState`：`AUTO_RECOMMENDED` / `MANUAL_PENDING` / `AUTO_REJECTED` | 原文：③ 不得修改已冻结契约；人工审批结果只能由 ①-B / 审批服务写入全局最优 | ❌ `DecisionState` / `AUTO_RECOMMENDED` / `MANUAL_PENDING` / `Recommendation` **全仓 0 命中**；World A 的 `Report` 无推荐字段，`PromotionStatus.WAITING_APPROVAL`（`production/promotion.go:34`）属**生产晋升**另一域 |
| 19 | 候选、实验、指标、证据、评价不可变落库 | 11 张表或等价不可变记录 + 5 条唯一约束 + 8 条不可变保证（禁 UPDATE、禁止覆盖、修正只能追加并关联 `supersedes_id`、trigger 拒改冻结字段、append-only repository、canonical JSON hash、advisory-lock 事件序列） | `CandidateRoundOutput` | 持久化记录 | 重复 Append 必须被拒绝 | 🟡 表与写入齐（`model.Candidate`/`Experiment`/`Evaluation` + `store`），**但"不可变"未实现**：`UpsertCandidate`（`repository.go:420`）是 upsert、`UpdateCandidateStatus`（`:458`）带版本乐观锁 ⇒ 候选可被更新；③ 侧五个 ImmutableStore（`candidate_persistence.go:124/217/320/429`）层外引用 0 |
| 20 | 回传候选轮结果给假设层 | 产出六类 `CandidateRoundStatus` 回传 ②，并驱动 ② 的 `ReceiveCandidateRound` | `CandidateRoundResult` | `CandidateRoundResult`（六类） | 原文：失败实验**不得**被误判为 `REGRESSION` | 🟡 `CandidateRoundResult`（`group_decision.go:58` 及 `evaluator_gate.go`）；**无生产者也无消费者**——② 的 `ReceiveCandidateRound` 层外引用同为 0 |

---

## 5. 与其它层/模块的接口

| 对端 | 方向 | 内容 | 生产者 → 消费者 |
|---|---|---|---|
| ② | ② → ③ | `CandidateRoundInput`（`SearchPlan` + 组池 + 证据快照 + 硬约束） | ② 生产 / ③ 节点 1-4 消费 |
| ② | ③ → ② | `CandidateRoundResult`（六类轮状态） | ③ 节点 20 生产 / ② 节点 10 消费 |
| `Runner` | ③ → Runner | 提交实验请求（经 `worker.Dispatcher` 入队） | ③ 节点 9 生产 / Runner 消费 |
| `Worker` | Worker → ③ | 执行结果回写（`WorkerHandler.result`） | Worker 生产 / ③ 节点 10 消费 |
| Evaluator | 双向 | ③ 产出 `CandidateEvaluation`；Evaluator 给 `Accepted` 判定与签名引用 | ③ 生产 / Evaluator 消费；`EvaluatedBest` 回流给 ①-B |
| Knowledge | ③ → Knowledge | 候选、实验、指标、证据、评价作为不可变事实 | ③ 生产 / Knowledge 消费 |
| `optimizer.QuadHash` | 依赖 | 实验缓存条件键 | `optimizer` 生产 / ③ 节点 6 消费（**不得重写**） |
| `optimizer.statistical_engine` | 依赖 | BCa / Alpha Spending / BH | `optimizer` 生产 / ③ 节点 12 消费（**不得重写**） |
| ①-A 节点 22 审批 | **不是同一个审批** | ①-A 节点 22 = 冻结契约前的人工确认；③ 节点 18 = 候选评价后的推荐/发布决策 | 两条独立审批流，③ 不得改已冻结契约 |

---

## 6. 审计与恢复要求

| 对象 | 要求（原文） |
|---|---|
| 必落库对象 | `candidate_rounds` / `candidates` / `candidate_lineage` / `candidate_materializations` / `candidate_preflights` / `experiments` / `experiment_metrics` / `experiment_evidence` / `candidate_evaluations` / `pareto_memberships` / `recommendations` / `round_events` |
| 唯一约束 | `UNIQUE(run_id, group_id, round_id)`、`UNIQUE(candidate_id)`、`UNIQUE(candidate_hash, contract_hash, env_fingerprint, dataset_version)`、`UNIQUE(experiment_id)`、`UNIQUE(evaluation_id)` |
| 不可变保证 | ① 候选创建后禁 UPDATE 内容 ② 实验结果禁 UPDATE ③ 评价禁覆盖 ④ 修正只能追加新版本并关联 `supersedes_id` ⑤ DB trigger 拒绝修改冻结字段 ⑥ append-only repository ⑦ 每条记录保存 canonical JSON hash ⑧ 事件序列号用现有 advisory-lock sequence |
| 恢复 | `LoadRound(ctx, roundID)` 必须能恢复完整 `CandidateRoundOutput`；round 级幂等 |
| 投影边界 | `CandidateRoundResult` **只能作摘要**，不能承载完整证据 —— 完整候选/实验/评价/证据必须分别持久化 |

> **与现状的冲突**：上述「不可变保证」第 ①②③ 条与现状相反 —— 现状是 `UpsertCandidate` + `UpdateCandidateStatus`（可更新）。
> 因此节点 19 判 🟡 而非 ✅（详见 §7）。

---

## 7. 实现状态总表

| 状态 | 数量 | 节点 |
|---|---|---|
| ✅ 已接线（有生产调用者） | **8** | 1、6、9、10、11、12、15、16 |
| 🟡 已实现无调用者 | **10** | 2、3、4、5、7、8、13、14、19、20 |
| ❌ 未实现 | **2** | 17（约束后偏好排序）、18（推荐/人工决策待定） |

**与 `docs/gap-analysis/design-docs-landed-status.md` 的差异（以代码为准，已在此标注）**：

| 节点 | 该文件记录 | 本次核实 | 依据 |
|---|---|---|---|
| 18 | 🟡（"Evaluator 决定终态 ✅ 但人工决策待定出口无"） | **❌** | `DecisionState`/`AUTO_RECOMMENDED`/`MANUAL_PENDING`/`Recommendation` 四项**全仓 0 命中**；World A 的 `Report` 无推荐字段；`WAITING_APPROVAL` 只存在于 `production.PromotionStatus`（生产晋升，非候选决策） |
| 19 | ✅ | **🟡** | 有表有写入，但 `UpsertCandidate`（`repository.go:420`）为 upsert、`UpdateCandidateStatus`（`:458`）可改状态 ⇒ 不满足原文「候选创建后禁 UPDATE / 结果禁 UPDATE / 评价禁覆盖」 |
| 总数 | 8 ✅ / 10 🟡 / 1 ❌ | **8 ✅ / 10 🟡 / 2 ❌** | 节点 18 由 🟡 降为 ❌；节点 19 由 ✅ 降为 🟡；两者相抵后 ✅ 与 🟡 计数不变，❌ 由 1 变 2 |

### 7.1 World A 没有替代物的 5 项能力（决定「接线还是销案」）

以下 5 个节点承载的是**只有它能回答的准确性问题**，而 World A（`Runner` → `optimizer.Engine.Run` + `worker`）
**没有对应实现**。它们不能按"未投入即可删除"处理：

| 节点 | 能力 | World A 的缺口（具体后果） |
|---|---|---|
| **3** | 物化到隔离 Workspace | World A 直接对用户工程 `ApplyConfig` + 快照回滚，**没有"候选级不可变快照"**；`ManifestHash` 无从产生 ⇒ 候选内容身份缺失 |
| **4** | 候选内容指纹 `candidate_hash` | World A 只用 `QuadHash`（实验条件键）。缺 `candidate_hash` ⇒ **同一变更在不同契约/环境下无法识别为同一候选**，跨环境复用与去重失效 |
| **2** | 不可变候选身份 + retry 父子链 | World A 的候选是"一批配置"，**没有 `C1→C1-R1` 谱系** ⇒ 无法回答"这个候选是原始候选还是某次重试"，重试预算无处记账 |
| **5** | 硬约束 + 参数依赖预筛（十项） | World A 的 `dependency_gate` 只做依赖门禁；**参数类型/互斥/依赖/patch 路径合法性无校验** ⇒ 非法候选会进入真实压测，白耗预算 |
| **19** | 不可变落库（append-only） | World A 用 `UpsertCandidate`，**历史评价可被覆盖** ⇒ 事后无法复现"当时为什么会 ACCEPT" |

**这 5 项必须先做「接线 / 销案」的明确选择**：若销案，等于承认平台不具备上述 5 项准确性保障，需在 backlog 写明；
若接线，成本集中在补一个候选级 Workspace 与 `candidate_hash` 生产者。

### 7.2 其余 🟡 项的处置

节点 7、8、13、14、20 属"控制系统内部件"：它们的消费者是 ②，而 ② 本身 0 个 ✅（见
`docs/design/optimization/strategy-hypothesis-layer.md` §7）。因此**它们与 ② 是同一个决定**：
② 若不接线，这 5 项也无接线意义。
