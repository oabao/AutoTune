> 状态：ARCHIVED_MIXED —— 原始 transcript，不得作为实现依据。
>
> 有效规格已抽取到：
> - `docs/design/optimization/candidate-management-layer.md` — ③ 候选管理层 20 节点（取自本文件 `:1904-2846`）
> - `docs/design/optimization/strategy-hypothesis-layer.md` — ② 策略/假设层（本文件多处引用其类型契约）
> - `docs/design/evolution-core-flow-design.md` — 四层嵌套主流程
>
> 本文件 `:2853` 起是有效答复的**完整重复副本**。全文约 **51% 是贴的仓库源码**（1951/3791 行在代码块内），
> 抽取时已剔除；源码以 `internal/` 下真实代码为准，不要从本文件读实现。

---

2026-12-05T08:48:50.791227Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
2026-12-05T08:48:50.795518Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
OpenAI Codex v0.165.0
--------
workdir: /Users/zmb/study/RSIPlateform
model: gpt-5.6-luna
provider: openai
approval: never
sandbox: danger-full-access
reasoning effort: low
reasoning summaries: none
session id: 01a24564-38de-7001-8ae9-5b4374d7fed3
--------
user
# 上下文

RSI 平台（Go + PostgreSQL + Gin），通用程序自进化平台。设计文档 `docs/design/evolution-core-flow-design.md`。

## 已完成：①-A（24 节点）+ ①-B（8 PR）+ ②（14 节点 / 5 PR），main = ab833fc

### ①-A 关键产物
`AccessContext`：Environment（含 Fingerprint）/ResourcePolicy/Binding/Dependencies/Workspace/Discovery（Build/Lifecycle/Parameters三态/Dependency拓扑/Tests/Rollback）/Validation（含 ParameterResults/Correctness/WorkPoint）/Dataset/ContractHashes/ContractApproval/FrozenContract/Baseline/EvolutionEntry

`EvolutionEntry`（节点 24）：`{EntryID, ContractID, ContractHash, Baseline, Dataset, ValidatedParameters []SearchableParameter, WorkPoint, BudgetPolicy, RollbackReady}`

### ①-B 关键结构
- 五级 `BudgetPool`（任务/组/候选/实验/重试）+ Snapshot/Restore/Freeze
- `HypothesisGroupResult`{GroupID, Decision(CONFIRMED/REJECTED/INCONCLUSIVE/VOID), CandidateCount, CompletedCount, AcceptedCount, RegressionCount, InconclusiveCount, BestCandidateID, ParetoCandidateIDs, ContinuationRequest}
- `ApplyEvaluatorDecision(res, *EvaluatedBest)` —— 推进全局最优的**唯一入口**，需五凭据
- `EvolutionRun`：State/BestCandidateID/BestEvaluationID/BestEvaluatorID/ConsecutiveNoImprovement/Evidence(*EvolutionEvidenceState)/TaskBudget/InFlightGroup

### ② 关键结构
- `EvolutionEvidenceState`：OriginalBaseline(Immutable)/CurrentAccepted/HistoricalBest/GroupBest/RoundPareto
- `CandidateChange`{Type(PARAMETER/CONFIG/RUNTIME/SOURCE/ARTIFACT), Parameter, OldValue, NewValue, ConfigKey/Value, RuntimeKnob/Value, Source{File,Patch}, Artifact{Ref,Hash}} + `Fingerprint()`
- `HypothesisDraft`{ID, Claim, Mechanism, EvidenceRefs, ExpectedEffects, Change, Falsification, Exploratory}
- `CandidateRoundStatus` 六类（ACCEPTED/REGRESSION/INCONCLUSIVE/INVALID/INFRASTRUCTURE_INVALID/DEPENDENCY_SATURATED）+ `CountsAsFailure`/`IsValidExperiment`
- `CandidateRoundResult`{RoundID, GroupID, Candidates[]{CandidateID, Status}}
- `ReceiveCandidateRound(round) CandidateRoundAggregate` / `DecideGroupFromRounds` / `UpdateGroupBest`
- `SearchPlan`{MaxCandidates, ParameterNames, Strategy, BaselineEveryN}
- `AllocateHypothesisBudget(groupPool, []CandidateBudgetRequest) ([]*BudgetPool, error)`

### 既有组件（不要重写）
- `internal/optimizer/`：`statistical_engine.go`（BCa Bootstrap、AlphaSpending、Benjamini-Hochberg）、`quad_hash.go`（四元组指纹，长度前缀防碰撞）、`budget_ledger.go`
- `internal/agent/experiment_memo.go`：四元组记忆
- `internal/adapter/`：Build/Start/Stop/HealthCheck/Benchmark/ValidateCorrectness；`capability_profile.go` 9 能力位
- `internal/worker/`：Manager.Assign/ReleaseLease（资源租约）
- `internal/sandbox/`：进程组 kill
- `internal/statemachine/`：TransitionWithEvent、advisory lock seq
- `internal/controlplane/evolution_events.go`：`EvolutionEventRepo`（Append/AppendOptimistic/LoadWithTime）

## 设计文档对 ③ 的全部约束（§5）

20 节点：
1 生成一批候选变更 · 2 生成不可变候选身份和父子关系（C1 → C1-R1 → C1-R2）· 3 物化参数/配置/运行时/源码/制品变更 · 4 冻结候选指纹和完整变更内容 · 5 执行硬约束和参数依赖预筛 · 6 执行候选去重和实验缓存查询 · 7 分配候选级实验预算 · 8 分配重复实验和重试预算 · 9 调度实验执行 · 10 收集候选实验结果 · 11 排除 INVALID/BLOCKED/INCONCLUSIVE 的无效比较 · 12 执行单目标或多目标统计评价（§6）· 13 计算相对当前最优的收益 · 14 同时计算相对原始基线的累计收益 · 15 生成评价分类（五类）· 16 计算 Pareto 前沿（单目标跳过）· 17 约束后偏好排序（不得覆盖硬约束）· 18 推荐/人工决策待定 · 19 候选、实验、指标、证据、评价不可变落库 · 20 回传候选轮结果给假设层

§5.1 指纹三种：contract_hash / env_fingerprint / candidate_hash
§5.2 缓存命中：candidate_hash + contract_hash + (env_fingerprint + dataset_version) 全一致

# 我的问题（逐条明确回答）

## 1. ③ 的边界

- ③ 的输入契约是什么？（SearchPlan + 组预算池 + Entry？）
- ③ 的输出契约？（CandidateRoundResult 就够吗？还是更多）
- ③ 与 ④ 的边界：节点 9「调度实验执行」是 ③ 自己执行，还是发给 ④？节点 10「收集结果」从哪收？
- ③ 内部是「一批候选一次性跑完」还是「逐候选循环」？

## 2. 候选身份与父子关系（节点 2）

设计文档写 `C1 → C1-R1 → C1-R2`。

- 这是什么语义？C1 是父候选，R1/R2 是同一候选的重试？还是「基于 C1 的改进版本」？
- 身份如何生成？candidate_hash 与 candidate_id 什么关系？
- 父子关系如何存储与校验？

## 3. 物化（节点 3）

- 「物化」具体做什么？参数变更=写配置文件？源码变更=打补丁+构建？
- 物化失败的处理：是 FAILED（可重试）还是 INVALID（不可重试）？
- 物化产物放哪里？与 ①-A 的 Workspace 什么关系？

## 4. 候选指纹 candidate_hash（节点 4）

- 具体包含哪些字段？`CandidateChange.Fingerprint()` 够吗？
- 要不要包含 contract_hash / env_fingerprint？（§5.2 说缓存命中需三者全一致，但 candidate_hash 本身是否应包含它们？）
- 与已有 `optimizer/quad_hash.go` 四元组指纹什么关系？重复吗？

## 5. 硬约束与参数依赖预筛（节点 5）

- 「硬约束」指哪些？来自 ② 的 OptimizationConstraint(Hard=true)？
- 「参数依赖」是什么？如 min<max、枚举范围？谁定义？
- 预筛失败：候选直接丢弃，还是记 INVALID 计入预算？

## 6. 去重与缓存查询（节点 6）

- 去重范围：本批内？跨组？跨任务？
- 缓存查询命中后：直接复用结果（不消耗预算）？还是标记 SKIPPED？结果如何转为候选轮结果？
- 缓存键四元组如何组织？已有 `agent/experiment_memo.go` 是不是就是干这个的？重复吗？

## 7. 预算分配（节点 7-8）

- 候选级预算从哪来？② 的 `AllocateHypothesisBudget` 已经分了候选逻辑池？
- 「重复实验预算」与「重试预算」是同一个吗？§8.2 说重试不占首次实验额度。
- 候选预算耗尽但结果 INCONCLUSIVE 怎么办？

## 8. 统计评价（节点 12）与五类分类（节点 15）

- 五类是什么？（我猜 ACCEPTED/REGRESSION/INCONCLUSIVE/INVALID/INFRASTRUCTURE_INVALID，但与 ② 的六类不一致）
- 单目标 vs 多目标的统计方法差异？
- 与已有 `optimizer/statistical_engine.go` 如何衔接？
- 「排除 INVALID/BLOCKED/INCONCLUSIVE 的无效比较」（节点 11）具体做什么？从多重比较校正的集合里剔除？

## 9. 双重收益计算（节点 13-14）

- 「相对当前最优」与「相对原始基线」为什么要都算？
- 两者符号不同时（相对最优有改进，相对基线仍退化）怎么处理？

## 10. Pareto（节点 16）与偏好排序（节点 17）

- Pareto 算法是什么？非支配排序？
- 「约束后偏好排序（不得覆盖硬约束）」是什么意思？硬约束违反的候选能否进 Pareto？
- 排序结果给谁用？

## 11. 节点 18「推荐 / 人工决策待定」

- 什么情况下需要人工决策？
- 与 ①-A 节点 22 的人工审批是什么关系？

## 12. 持久化（节点 19）

- 需要哪些表？
- 「不可变」如何保证？

## 13. PR 拆分

20 节点拆几个 PR？每个边界与可写成 Go 测试的验收断言？

## 14. 遗漏项

按设计文档，③ 必须做掉什么，缺了会让 ④（23 节点）返工？

---
要求：直接给可执行结论，每条能转成类型定义、函数签名或测试断言。不要写「建议进一步考虑」。

2026-12-05T08:48:55.860334Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
warning: Codex is ignoring 1 unrecognized configuration setting. Check for typos or deprecated settings.
  user (/Users/zmb/.codex/config.toml): `disable_response_storage` is ignored.
warning: Codex is ignoring 1 unrecognized configuration setting. Check for typos or deprecated settings.
  user (/Users/zmb/.codex/config.toml): `disable_response_storage` is ignored.
2026-12-05T08:49:06.669824Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
codex
我先核对 ③ 设计文档及现有 ②/基础组件的真实类型，随后按 14 个问题给出可直接落地的契约、状态机、存储与 PR 验收断言。
exec
/bin/zsh -lc "sed -n '1,260p' docs/design/evolution-core-flow-design.md && printf '\\n--- files ---\\n' && rg --files internal | sort | head -200 && printf '\\n--- relevant symbols ---\\n' && rg -n \"type (SearchPlan|Candidate|CandidateRound|OptimizationConstraint|BudgetPool|EvolutionEntry|Workspace|ExperimentMemo|EvolutionEvidence)|AllocateHypothesisBudget|CandidateRoundResult|Fingerprint|OptimizationConstraint\" internal docs | head -240" in /Users/zmb/study/RSIPlateform
 succeeded in 0ms:
# RSI 自进化核心流程设计（V1.0 · 设计层 ACCEPTED）

> 本文档是对《RSI程序自动接入与契约驱动自进化需求文档》第 4 节的**补充定义**，
> 把「主流程」细化为**可实现的四层嵌套环节**。
>
> **状态**：设计层 ACCEPTED（经 codex 六轮严格评审，无 P0 阻塞）
> **实现验收**：PENDING —— 见第 12 节
> **定位**：通用程序自进化平台。全文不含任何具体技术/程序类型/优化维度的硬编码。

---

## 0. 设计前提

### 0.1 平台定位
业务只提供「程序或运行制品 + 环境 + 外部依赖信息 + 硬约束」。平台负责编排、契约冻结、资源限制、正确性门禁、统计评价、回滚和审计。

### 0.2 三条铁律
1. **通用**：不假定程序类型（在线服务/批处理/CLI/编译器/ML 推理等）、不假定优化维度（单目标/多目标）、不假定有源码、不假定有外部依赖
2. **准确性优先**：优化结论必须可信，宁可判不出改进，不可误报改进
3. **调优效果**：能力充分时真能改进程序

### 0.3 核心抽象
```
CandidateChange = 参数变更 | 配置变更 | 运行时变更 | 源码变更 | 制品变更
```
具体走哪条路径，由 `DomainAdapter.capabilities()` 决定。

---

## 1. 四层结构总览

```
①-A 接入与契约生命周期层   24 节点 · 一次性 · 不循环
      ↓
①-B 程序进化控制入口        循环调度 · 不重走 ①-A
      ↓
   ② 策略/假设层            14 节点 · 环心 = 第 N 组假设
      ↓ ↑
   ③ 候选管理层            20 节点 · 环心 = 第 M 轮候选
      ↓ ↑
   ④ 实验执行层            23 节点 · 环心 = 第 K 次重试
```

**循环关系**：
- ①-A 只跑一次，契约冻结后不重跑
- ② 一组假设内跑 ③ 的多轮候选 → 组级决策 → 回 ①-B
- ③ 一轮候选跑完后 Pareto 择优 → 回 ②
- ④ 单次实验 → 结果回 ③

---

## 2. ①-A 接入与契约生命周期层（24 节点）

| # | 节点 | 说明 |
|---|---|---|
| 1 | 登记程序或运行制品 | 支持源码 / 二进制 / 容器镜像 |
| 2 | 登记环境与资源策略 | 含 CPU/内存/磁盘/网络/超时 |
| 3 | 绑定 Agent、Worker 和 Sandbox | 执行边界 |
| 4 | 填写并校验外部依赖信息 | 不足 → `NEEDS_USER_INPUT` |
| 5 | 建立隔离工作区和任务上下文 | |
| 6 | 发现构建或制品获取能力 | 对应 `build: NONE/SOURCE/ARTIFACT` |
| 7 | 发现生命周期或执行入口 | 对应 `lifecycle: NONE/LONG_RUNNING/ONE_SHOT` |
| 8 | 发现参数/配置/变更能力 | 参数状态 `DECLARED→OBSERVED→VALIDATED`，只有 VALIDATED 可进搜索空间 |
| 9 | 发现外部依赖、拓扑和数据流 | 可为空 |
| 10 | 发现测试、Benchmark 和正确性能力 | |
| 11 | 发现回滚、恢复和清理能力 | |
| 12 | 验证构建或制品可用性 | |
| 13 | 验证部署或激活能力 | |
| 14 | 验证启动或执行入口 | |
| 15 | 验证就绪或可执行性 | 服务用 Ready，非服务用进程/退出码 |
| 16 | 验证参数或配置实际生效 | |
| 17 | 验证测试能力 | |
| 18 | 验证正确性契约 | 稳定性检查见 §7.1 |
| 19 | 依赖能力摸底和稳定工作点确认 | 无依赖则跳过；见 §7.3 |
| 20 | 验证回滚、恢复和清理 | **必要能力，缺失则阻断** |
| 21 | 校验契约/环境/依赖/数据版本 Hash | |
| 22 | 人工确认并冻结契约 | |
| 23 | 采集并确认基线 | 重复 ≥3 次，漂移判定见 §7.2 |
| 24 | 进入程序进化控制入口 | |

**能力等级**（每项发现/验证都要标注）：
`FULL` / `LIMITED_OBSERVATION` / `BLOCKED_MISSING_CORRECTNESS` / `BLOCKED_MISSING_BENCHMARK` / `BLOCKED_MISSING_ROLLBACK` / `BLOCKED_DEPENDENCY_CAPACITY`

---

## 3. ①-B 程序进化控制入口

不重走 ①-A。职责：
1. 接收 ② 传来的组级决策结果
2. 判断是否继续下一组假设 / 终止
3. 维护全局预算账本（§8）
4. 搜索完成判定，落终态：
   - `COMPLETED_TARGET_REACHED`
   - `COMPLETED_NO_IMPROVEMENT`
   - `COMPLETED_BUDGET_EXHAUSTED`
   - `BLOCKED_*` / `CANCELLED` / `FAILED`

---

## 4. ② 策略/假设层（14 节点）

| # | 节点 |
|---|---|
| 1 | 汇总当前最优、Pareto 集和历史证据 |
| 2 | 分析瓶颈和可优化空间 |
| 3 | 生成一个或多个候选假设 |
| 4 | 记录证据、机制、预期方向和风险 |
| 5 | 执行风险、约束和可证伪校验（含 `NEEDS_USER_INPUT` 出口） |
| 6 | 确定变更类型：参数/配置/运行时/源码/制品 |
| 7 | 生成候选搜索计划 |
| 8 | 选择探索与利用策略 |
| 9 | 设置组级预算、停止条件和失败计数 |
| 10 | 接收候选轮结果并更新搜索模型 |
| 11 | 执行组级决策 |
| 12 | 更新当前最优或 Pareto 集 |
| 13 | 记录假设状态（证实/证伪/未决/环境无效） |
| 14 | 判断是否生成下一组假设或终止任务 |

### 4.1 组级决策规则（准确性关键）
- 当前最优**只能由 Evaluator 根据可信结果更新**
- 退步组**不得覆盖**当前最优，但**必须保留为历史证据**（用于搜索模型学习，不得删除）
- **环境无效不计入假设失败计数**
- 维护五个概念，不混用：
  `原始基线` / `当前接受版本` / `历史最佳` / `本组最佳` / `本轮 Pareto 前沿`

### 4.2 假设终态
`ACCEPTED` / `REJECTED` / `INCONCLUSIVE` / `VOID`

---

## 5. ③ 候选管理层（20 节点）

| # | 节点 |
|---|---|
| 1 | 生成一批候选变更 |
| 2 | 生成不可变候选身份和父子关系（`C1 → C1-R1 → C1-R2`） |
| 3 | 物化参数/配置/运行时/源码/制品变更 |
| 4 | 冻结候选指纹和完整变更内容 |
| 5 | 执行硬约束和参数依赖预筛 |
| 6 | 执行候选去重和实验缓存查询 |
| 7 | 分配候选级实验预算 |
| 8 | 分配重复实验和重试预算 |
| 9 | 调度实验执行 |
| 10 | 收集候选实验结果 |
| 11 | **排除 INVALID/BLOCKED/INCONCLUSIVE 的无效比较** |
| 12 | 执行单目标或多目标统计评价（§6） |
| 13 | 计算相对当前最优的收益 |
| 14 | 同时计算相对原始基线的累计收益 |
| 15 | 生成评价分类（五类） |
| 16 | 计算 Pareto 前沿（单目标跳过） |
| 17 | 约束后偏好排序（**不得覆盖硬约束**） |
| 18 | 推荐 / 人工决策待定 |
| 19 | 候选、实验、指标、证据、评价不可变落库 |
| 20 | 回传候选轮结果给假设层 |

### 5.1 指纹的三种区分
- `contract_hash` —— 契约版本
- `env_fingerprint` —— 环境（OS/内核/CPU/内存/依赖版本）
- `candidate_hash` —— 候选完整变更内容

### 5.2 缓存命中条件（三者全一致）
`candidate_hash` + `contract_hash` + (`env_fingerprint` + `dataset_version`)

---

## 6. ④ 实验执行层（23 节点）

| # | 节点 |
|---|---|
| 1 | 校验契约 Hash、候选 Hash 和实验输入 |
| 2 | 创建环境和数据集快照 |
| 3 | 执行资源、环境和 Worker 预检 |
| 4 | 准备输入数据、依赖资源和隔离空间 |
| 5 | 物化候选变更 |
| 6 | 执行构建或获取制品 |
| 7 | 应用配置和运行时变更 |
| 8 | 按 Pipeline 拓扑部署或激活组件 |
| 9 | 检查就绪或可执行性 |
| 10 | 执行必要预热（条件） |
| 11 | 执行固定工作负载 |
| 12 | 采集程序、依赖、端到端和资源指标 |
| 13 | 依赖/数据流对账（无外部依赖则跳过，记 SKIPPED） |
| 14 | 执行正确性和完整性验证 |
| 15 | 判断有效工作点和依赖稳定性 |
| 16 | 执行重复实验、交错实验或补充采样 |
| 17 | 生成实验结论 |
| 18 | 可修复失败 → 生成新重试身份（`C1-Rk`） |
| 19 | 达重试上限 → 放弃候选 |
| 20 | 停止组件、清理资源并恢复状态 |
| 21 | **核对回滚后状态、数据和依赖资源** |
| 22 | 保存日志、指标、Diff、产物和环境指纹 |
| 23 | 提交结果给候选管理层 |

---

## 7. 判定标准（准确性核心）

### 7.1 实验有效（9 条全部满足）
1. 契约 Hash、候选 Hash、环境指纹、数据集版本一致
2. 环境快照已记录，与基线环境同构
3. 资源预检通过，未触达硬约束
4. 对账通过（有依赖时）：`accepted ≥ produced × (1-容忍率)` 且 `queued` 无持续增长 且 `rejected ≤ 阈值`
5. 正确性验证通过
6. 有效吞吐达到目标工作点（有工作点时）
7. 采集到完整指标
8. **回滚成功且状态核对通过** —— 失败则整条实验 INVALID 且升级 `BLOCKED_ROLLBACK_FAILURE`
9. 无 `INFRASTRUCTURE_INVALID` / `DEPENDENCY_SATURATED` 标记

### 7.2 结果可信（6 条）
1. 重复次数 ≥ `MinRepeats`（默认 3）
2. 交错运行（A/B/A/B）消除时间漂移
3. BCa Bootstrap 置信区间（10000 次重采样）
4. 环境漂移检测通过
5. 多重比较校正（BH，q=0.05）
6. **同时满足「相对当前最优显著」和「相对原始基线不退化」**

### 7.3 统计决策规则（唯一方案）

**指标方向**：
```
MINIMIZE：改善率 = (baseline - candidate) / |baseline|
MAXIMIZE：改善率 = (candidate - baseline) / |baseline|
EQUALITY：改善率 = 1 - |candidate - baseline| / |baseline|
BOUNDED ：见下
```

**BOUNDED 指标**：
```
range = U - L
target = (T === 'CENTER') ? (L + U)/2 : T
d_baseline  = |baseline  - target| / range
d_candidate = |candidate - target| / range
改善率 = (d_baseline - d_candidate) / max(d_baseline, 0.01)
超界 → INVALID
```

**零值/负值边界**：
| 情况 | 处理 |
|---|---|
| `baseline=0` MINIMIZE | `(0 - candidate) / σ_baseline`；σ=0 时用 `max(|candidate|, 1e-9)` |
| `baseline=0` MAXIMIZE | `(candidate - 0) / σ_baseline` |
| `baseline<0` | `(baseline - candidate) / |baseline|` |
| `median=0` 漂移率 | `(max - min) / max(|median|, 1)` |
| 1% 分位为 0/负 | `ε = max(|p1|, 1e-9)` |
| EQUALITY 近零 | 截断到 `[-10, 10]` |

**显著性判定（不用 p 值）**：
- 只用 BCa 置信区间，CI 不含 0 即显著
- 第 k 次查看时 CI 置信水平 = `1 - α_k_incr`

**Alpha Spending（O'Brien-Fleming 型）**：
```
α*(t) = 2 × (1 - Φ(z_{α/2} / √t)),  t = k/K
α_k_incr = α*(k/K) - α*((k-1)/K)
c_k = z_{1 - α_k_incr/2}
|Z_k| ≥ c_k → 显著，停止采样
k = K 仍不显著 → INCONCLUSIVE
```

**改善阈值**：按指标单独配置，默认 `0.02`（2%），支持 `min_absolute`

--- files ---
internal/adapter/bootstrap/bootstrap.go
internal/adapter/bootstrap/bootstrap_test.go
internal/adapter/bootstrap/rust_registration_test.go
internal/adapter/build_result.go
internal/adapter/buildspec.go
internal/adapter/buildspec_env_test.go
internal/adapter/buildspec_test.go
internal/adapter/capability_matrix.go
internal/adapter/capability_matrix_test.go
internal/adapter/capability_profile.go
internal/adapter/capability_profile_test.go
internal/adapter/clone_test.go
internal/adapter/compatibility.go
internal/adapter/component.go
internal/adapter/config.go
internal/adapter/config_shape_test.go
internal/adapter/config_test.go
internal/adapter/container.go
internal/adapter/container_real_test.go
internal/adapter/container_stats.go
internal/adapter/container_stats_test.go
internal/adapter/container_test.go
internal/adapter/context.go
internal/adapter/contract.go
internal/adapter/contract_test.go
internal/adapter/cppadapter/cppadapter.go
internal/adapter/cppadapter/cppadapter_test.go
internal/adapter/cppadapter/tool.go
internal/adapter/csharpadapter/build.go
internal/adapter/csharpadapter/csharpadapter.go
internal/adapter/csharpadapter/csharpadapter_test.go
internal/adapter/csharpadapter/docker_runtime_test.go
internal/adapter/csharpadapter/parameters.go
internal/adapter/csharpadapter/parameters_test.go
internal/adapter/csharpadapter/programs_contract_test.go
internal/adapter/csharpadapter/serve_container_test.go
internal/adapter/csharpadapter/source.go
internal/adapter/csharpadapter/source_test.go
internal/adapter/csharpadapter/tool.go
internal/adapter/environment.go
internal/adapter/environment_test.go
internal/adapter/envtool.go
internal/adapter/envtool_test.go
internal/adapter/eval_network.go
internal/adapter/eval_network_real_test.go
internal/adapter/eval_network_test.go
internal/adapter/executor.go
internal/adapter/executor_docker.go
internal/adapter/executor_docker_test.go
internal/adapter/goadapter/goadapter.go
internal/adapter/goadapter/goadapter_e2e_test.go
internal/adapter/goadapter/goadapter_test.go
internal/adapter/goadapter/source.go
internal/adapter/http_load_driver.go
internal/adapter/http_load_driver_test.go
internal/adapter/is_builtin_load_metric_test.go
internal/adapter/javaadapter/javaadapter.go
internal/adapter/javaadapter/javaadapter_test.go
internal/adapter/javaadapter/tool.go
internal/adapter/jsadapter/build.go
internal/adapter/jsadapter/cpuprofile.go
internal/adapter/jsadapter/docker_env_test.go
internal/adapter/jsadapter/evidence.go
internal/adapter/jsadapter/evidence_render.go
internal/adapter/jsadapter/evidence_test.go
internal/adapter/jsadapter/jsadapter.go
internal/adapter/jsadapter/jsadapter_test.go
internal/adapter/jsadapter/manifest.go
internal/adapter/jsadapter/probe.go
internal/adapter/jsadapter/probe/rsi_probe.cjs
internal/adapter/jsadapter/probe_test.go
internal/adapter/jsadapter/project.go
internal/adapter/jsadapter/run.go
internal/adapter/jsadapter/run_nodeoptions_test.go
internal/adapter/jsadapter/run_serve_test.go
internal/adapter/jsadapter/runtime_evidence.go
internal/adapter/jsadapter/serve_container_test.go
internal/adapter/jsadapter/serve_docker_real_test.go
internal/adapter/jsadapter/serve_eval_real_test.go
internal/adapter/jsadapter/serve_wiring_test.go
internal/adapter/jsadapter/source.go
internal/adapter/jsadapter/tool.go
internal/adapter/load_dimension.go
internal/adapter/load_driver.go
internal/adapter/load_driver_test.go
internal/adapter/loadgen_artifact.go
internal/adapter/loadgen_artifact_test.go
internal/adapter/manifest.go
internal/adapter/manifest_capability.go
internal/adapter/manifest_capability_test.go
internal/adapter/manifest_test.go
internal/adapter/pathmap.go
internal/adapter/pathmap_test.go
internal/adapter/permission.go
internal/adapter/phpadapter/build.go
internal/adapter/phpadapter/docker_env_test.go
internal/adapter/phpadapter/ini.go
internal/adapter/phpadapter/manifest.go
internal/adapter/phpadapter/phpadapter.go
internal/adapter/phpadapter/phpadapter_test.go
internal/adapter/phpadapter/project.go
internal/adapter/phpadapter/run.go
internal/adapter/phpadapter/serve_container_test.go
internal/adapter/phpadapter/serve_docker_real_test.go
internal/adapter/phpadapter/source.go
internal/adapter/phpadapter/tool.go
internal/adapter/practical_effect_builtin_test.go
internal/adapter/practical_effect_noise_floor_test.go
internal/adapter/preflight.go
internal/adapter/preflight_test.go
internal/adapter/programlock.go
internal/adapter/programlock_test.go
internal/adapter/pulsar/component.go
internal/adapter/pulsar/component_test.go
internal/adapter/pulsar/pulsar.go
internal/adapter/pulsar/pulsar_test.go
internal/adapter/pulsar/tool.go
internal/adapter/pyadapter/adapter.go
internal/adapter/pyadapter/pyadapter.go
internal/adapter/pyadapter/pyadapter_test.go
internal/adapter/pyadapter/tool.go
internal/adapter/registry.go
internal/adapter/registry_test.go
internal/adapter/remote/artifact.go
internal/adapter/remote/artifact_test.go
internal/adapter/remote/client.go
internal/adapter/remote/e2e_test.go
internal/adapter/remote/external_manifest.go
internal/adapter/remote/manager.go
internal/adapter/remote/manager_test.go
internal/adapter/remote/permission.go
internal/adapter/remote/permission_test.go
internal/adapter/remote/process.go
internal/adapter/remote/remote_adapter.go
internal/adapter/remote/remote_adapter_test.go
internal/adapter/remote/sandbox_linux.go
internal/adapter/remote/sandbox_other.go
internal/adapter/remote/test_helpers_test.go
internal/adapter/remote/testdata/plugin/main.go
internal/adapter/result.go
internal/adapter/rollback.go
internal/adapter/rollback_test.go
internal/adapter/rustadapter/build.go
internal/adapter/rustadapter/build_test.go
internal/adapter/rustadapter/cargotoml.go
internal/adapter/rustadapter/cargotoml_test.go
internal/adapter/rustadapter/docker_real_test.go
internal/adapter/rustadapter/docker_runtime_test.go
internal/adapter/rustadapter/manifest.go
internal/adapter/rustadapter/parameters.go
internal/adapter/rustadapter/parameters_test.go
internal/adapter/rustadapter/rollback_concurrency_test.go
internal/adapter/rustadapter/rollback_test.go
internal/adapter/rustadapter/rustadapter.go
internal/adapter/rustadapter/rustadapter_test.go
internal/adapter/rustadapter/serve_container_test.go
internal/adapter/rustadapter/source.go
internal/adapter/rustadapter/source_test.go
internal/adapter/rustadapter/tool.go
internal/adapter/sdk.go
internal/adapter/sdk_test.go
internal/adapter/serve_handle.go
internal/adapter/serve_handle_test.go
internal/adapter/serve_lease.go
internal/adapter/serve_lifecycle_invariant_test.go
internal/adapter/serve_network_real_test.go
internal/adapter/serve_network_test.go
internal/adapter/serve_target.go
internal/adapter/sourceutil/ast.go
internal/adapter/sourceutil/ast_cpp.go
internal/adapter/sourceutil/ast_cpp_test.go
internal/adapter/sourceutil/ast_java.go
internal/adapter/sourceutil/ast_java_test.go
internal/adapter/sourceutil/ast_regression_test.go
internal/adapter/sourceutil/context.go
internal/adapter/sourceutil/mask.go
internal/adapter/sourceutil/model.go
internal/adapter/sourceutil/model_test.go
internal/adapter/sourceutil/sourceutil.go
internal/adapter/sourceutil/sourceutil_test.go
internal/adapter/sourceutil/symbol.go
internal/adapter/sourceutil/testdata/cpp/template_overload.cpp
internal/adapter/sourceutil/testdata/java/annotations_generics.java
internal/adapter/sourceutil/worktree.go
internal/adapter/sourceutil/worktree_test.go
internal/adapter/starrocks/compaction_bench.go
internal/adapter/starrocks/compaction_bench_test.go
internal/adapter/starrocks/component.go
internal/adapter/starrocks/component_test.go
internal/adapter/starrocks/starrocks.go
internal/adapter/starrocks/starrocks_test.go
internal/adapter/status.go
internal/agent/agent.go
internal/agent/agent_bridge.go
internal/agent/agent_bridge_test.go
internal/agent/agent_serve_test.go
internal/agent/agent_test.go
internal/agent/budget_gate.go
internal/agent/budget_gate_test.go
internal/agent/candidate_skip_test.go

--- relevant symbols ---
internal/store/repository.go:411:	if e.EnvironmentFingerprint == nil {
internal/store/repository.go:412:		e.EnvironmentFingerprint = map[string]interface{}{}
docs/生产部署与闭环优化详细设计.md:351:- Environment Fingerprint。
docs/ExperimentPlane与分布式实验执行平台详细设计.md:135:│   ├── Environment Fingerprint
docs/ExperimentPlane与分布式实验执行平台详细设计.md:796:## 8.2 Environment Fingerprint
docs/ExperimentPlane与分布式实验执行平台详细设计.md:864:- Hardware Fingerprint。
docs/acceptance/phase-P3-acceptance-report.md:104:- 补充（QA 复审建议）：环境指纹接入 BenchmarkResult 属 D04 §8 跨阶段可比性概念，归 P4 Evaluation 职责（P1 已预留 `Experiment.EnvironmentFingerprint` 字段），补入后续收尾清单。
internal/controlplane/evolution_run.go:345:		EnvironmentHash:    ctx.ContractHashes.EnvFingerprint,
internal/controlplane/dto.go:114:type Candidate struct {
internal/controlplane/hypothesis_group_test.go:332:// TestCandidateRoundResult_Categories 验证候选轮结果分类完整。
internal/controlplane/hypothesis_group_test.go:344:func TestCandidateRoundResult_Categories(t *testing.T) {
internal/optimizer/candidate.go:12:type Candidate struct {
internal/optimizer/candidate.go:25:type CandidateManager struct {
internal/controlplane/hypothesis_strategy.go:152:type SearchPlanInput struct {
internal/controlplane/hypothesis_strategy.go:203:type CandidateBudgetRequest struct {
internal/controlplane/hypothesis_strategy.go:209:// AllocateHypothesisBudget 把组池细分为候选逻辑池（节点 9）。
internal/controlplane/hypothesis_strategy.go:223:func AllocateHypothesisBudget(groupPool *BudgetPool, reqs []CandidateBudgetRequest) ([]*BudgetPool, error) {
internal/controlplane/hypothesis_strategy.go:326:		_, _ = AllocateHypothesisBudget(g, []CandidateBudgetRequest{{CandidateLogicID: "c1", Experiments: 2}})
internal/controlplane/baseline_entry.go:73:	EnvFingerprint     string `json:"env_fingerprint"`
internal/controlplane/baseline_entry.go:222:		EnvFingerprint:     ctx.ContractHashes.EnvFingerprint,
internal/controlplane/baseline_entry.go:287:type EvolutionEntry struct {
internal/controlplane/access_context.go:70:	// Fingerprint 是规范化后的 SHA-256（见 environment_fingerprint.go）。
internal/controlplane/access_context.go:71:	Fingerprint string `json:"fingerprint"`
internal/controlplane/access_context.go:171:type WorkspaceRecord struct {
internal/controlplane/access_orchestration.go:237:// 上下文是强类型的，下游节点直接读 ctx.Environment.Fingerprint，
internal/optimizer/quad_hash.go:38:	// EnvFingerprint 是环境指纹（OS/内核/CPU/内存/依赖版本）。
internal/optimizer/quad_hash.go:39:	EnvFingerprint string `json:"env_fingerprint"`
internal/optimizer/quad_hash.go:48:func NewQuadHash(cfg map[string]interface{}, contractHash, envFingerprint, datasetVersion string) QuadHash {
internal/optimizer/quad_hash.go:52:		EnvFingerprint: envFingerprint,
internal/optimizer/quad_hash.go:61:		q.EnvFingerprint != "" &&
internal/optimizer/quad_hash.go:87:		len(q.EnvFingerprint), q.EnvFingerprint,
internal/controlplane/baseline_entry_test.go:198:	if b.EnvFingerprint == "" || b.DependencyHash == "" || b.DatasetVersionHash == "" {
internal/optimizer/quad_hash_test.go:34:		EnvFingerprint: "e1",
internal/optimizer/quad_hash_test.go:45:		{"缺候选", QuadHash{ContractHash: "k", EnvFingerprint: "e", DatasetVersion: "d"}},
internal/optimizer/quad_hash_test.go:46:		{"缺契约", QuadHash{CandidateHash: "c", EnvFingerprint: "e", DatasetVersion: "d"}},
internal/optimizer/quad_hash_test.go:48:		{"缺数据集", QuadHash{CandidateHash: "c", ContractHash: "k", EnvFingerprint: "e"}},
internal/optimizer/quad_hash_test.go:67:		EnvFingerprint: "env-123",
internal/optimizer/quad_hash_test.go:94:		EnvFingerprint: "e1",
internal/optimizer/quad_hash_test.go:103:		{"候选变", QuadHash{CandidateHash: "c2", ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d1"}},
internal/optimizer/quad_hash_test.go:104:		{"契约变", QuadHash{CandidateHash: "c1", ContractHash: "k2", EnvFingerprint: "e1", DatasetVersion: "d1"}},
internal/optimizer/quad_hash_test.go:105:		{"环境变", QuadHash{CandidateHash: "c1", ContractHash: "k1", EnvFingerprint: "e2", DatasetVersion: "d1"}},
internal/optimizer/quad_hash_test.go:106:		{"数据集变", QuadHash{CandidateHash: "c1", ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d2"}},
internal/optimizer/quad_hash_test.go:122:	q1 := QuadHash{CandidateHash: "ab", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d"}
internal/optimizer/quad_hash_test.go:123:	q2 := QuadHash{CandidateHash: "a", ContractHash: "bc", EnvFingerprint: "e", DatasetVersion: "d"}
internal/optimizer/quad_hash_test.go:143:	q := QuadHash{CandidateHash: k, ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d1"}
internal/optimizer/quad_hash_test.go:158:	if q.ContractHash != "k1" || q.EnvFingerprint != "e1" || q.DatasetVersion != "d1" {
internal/controlplane/hypothesis_strategy_test.go:161:// TestAllocateHypothesisBudget_CannotExceedGroupPool 验证子池合计不超组池。
internal/controlplane/hypothesis_strategy_test.go:166:func TestAllocateHypothesisBudget_CannotExceedGroupPool(t *testing.T) {
internal/controlplane/hypothesis_strategy_test.go:174:	if _, err := AllocateHypothesisBudget(group, []CandidateBudgetRequest{
internal/controlplane/hypothesis_strategy_test.go:183:	res, err := AllocateHypothesisBudget(group, []CandidateBudgetRequest{
internal/controlplane/hypothesis_strategy_test.go:195:// TestAllocateHypothesisBudget_CannotTouchTaskPool 验证 ② 不能改任务级账本。
internal/controlplane/hypothesis_strategy_test.go:199:func TestAllocateHypothesisBudget_CannotTouchTaskPool(t *testing.T) {
internal/controlplane/hypothesis_strategy_test.go:209:	if _, err := AllocateHypothesisBudget(group, []CandidateBudgetRequest{
internal/agent/experiment_memo.go:35:	envFingerprint string
internal/agent/experiment_memo.go:42:func newExperimentMemo(contractHash, envFingerprint, datasetVersion string) *experimentMemo {
internal/agent/experiment_memo.go:45:		envFingerprint: envFingerprint,
internal/agent/experiment_memo.go:54:func newExperimentMemoFromKeys(contractHash, envFingerprint, datasetVersion string, keys []string) *experimentMemo {
internal/agent/experiment_memo.go:55:	m := newExperimentMemo(contractHash, envFingerprint, datasetVersion)
internal/agent/experiment_memo.go:88:	env := m.envFingerprint
internal/controlplane/evaluator_gate.go:132:type CandidateRoundItem struct {
internal/controlplane/evaluator_gate.go:137:// CandidateRoundResult 是一轮候选的结果。
internal/controlplane/evaluator_gate.go:138:type CandidateRoundResult struct {
internal/controlplane/evaluator_gate.go:145:type CandidateRoundAggregate struct {
internal/controlplane/evaluator_gate.go:170:func ReceiveCandidateRound(round CandidateRoundResult) CandidateRoundAggregate {
internal/controlplane/evaluator_gate.go:342:	_ = ReceiveCandidateRound(CandidateRoundResult{})
internal/controlplane/environment_fingerprint_test.go:26:// TestEnvFingerprint_StableAcrossRuns 验证同一输入多次计算结果相同。
internal/controlplane/environment_fingerprint_test.go:27:func TestEnvFingerprint_StableAcrossRuns(t *testing.T) {
internal/controlplane/environment_fingerprint_test.go:35:	first := ComputeEnvFingerprint(snap)
internal/controlplane/environment_fingerprint_test.go:37:		if got := ComputeEnvFingerprint(snap); got != first {
internal/controlplane/environment_fingerprint_test.go:46:// TestEnvFingerprint_DependencyOrderIrrelevant 验证依赖顺序不影响结果。
internal/controlplane/environment_fingerprint_test.go:50:func TestEnvFingerprint_DependencyOrderIrrelevant(t *testing.T) {
internal/controlplane/environment_fingerprint_test.go:68:	if ComputeEnvFingerprint(a) != ComputeEnvFingerprint(b) {
internal/controlplane/environment_fingerprint_test.go:73:// TestEnvFingerprint_NormalizesWhitespaceAndCase 验证大小写与空白被归一化。
internal/controlplane/environment_fingerprint_test.go:77:func TestEnvFingerprint_NormalizesWhitespaceAndCase(t *testing.T) {
internal/controlplane/environment_fingerprint_test.go:95:	if ComputeEnvFingerprint(a) != ComputeEnvFingerprint(b) {
internal/controlplane/environment_fingerprint_test.go:100:// TestEnvFingerprint_IgnoresEphemeralFields 验证瞬时字段不影响指纹。
internal/controlplane/environment_fingerprint_test.go:104:func TestEnvFingerprint_IgnoresEphemeralFields 	(t *testing.T) {
internal/controlplane/environment_fingerprint_test.go:109:	fp1 := ComputeEnvFingerprint(base)
internal/controlplane/environment_fingerprint_test.go:112:	// 这里验证「用同一份环境信息但填了 Fingerprint 也不会循环影响」
internal/controlplane/environment_fingerprint_test.go:113:	base.Fingerprint = "sha256:stale-value-from-db"
internal/controlplane/environment_fingerprint_test.go:114:	fp2 := ComputeEnvFingerprint(base)
internal/controlplane/environment_fingerprint_test.go:117:		t.Error("已有的 Fingerprint 字段不应参与计算（否则会自我循环）")
internal/controlplane/environment_fingerprint_test.go:121:// TestEnvFingerprint_SensitiveToEachDimension 验证五个维度任一变化都会改变指纹。
internal/controlplane/environment_fingerprint_test.go:125:func TestEnvFingerprint_SensitiveToEachDimension(t *testing.T) {
internal/controlplane/environment_fingerprint_test.go:135:	baseFP := ComputeEnvFingerprint(base)
internal/controlplane/environment_fingerprint_test.go:162:			if ComputeEnvFingerprint(mutated) == baseFP {
internal/controlplane/environment_fingerprint_test.go:169:// TestEnvFingerprint_MissingVsEmptyDistinct 验证「缺失」与「空字符串」不混淆。
internal/controlplane/environment_fingerprint_test.go:173:func TestEnvFingerprint_MissingVsEmptyDistinct(t *testing.T) {
internal/controlplane/environment_fingerprint_test.go:178:	if ComputeEnvFingerprint(unknown) != ComputeEnvFingerprint(empty) {
internal/controlplane/environment_fingerprint_test.go:184:	if ComputeEnvFingerprint(unknown) == ComputeEnvFingerprint(withValue) {
internal/controlplane/environment_fingerprint_test.go:189:// TestEnvFingerprint_SchemaVersionParticipates 验证 schema 版本参与计算。
internal/controlplane/environment_fingerprint_test.go:203:func TestEnvFingerprint_SchemaVersionParticipates(t *testing.T) {
internal/controlplane/environment_fingerprint_test.go:205:	fp := ComputeEnvFingerprint(snap)
internal/controlplane/environment_fingerprint_test.go:252:	if ctx.Environment.Fingerprint == "" {
internal/controlplane/environment_fingerprint_test.go:357:	fp1 := r.Context().Environment.Fingerprint
internal/controlplane/environment_fingerprint_test.go:363:	if fp2 := r.Context().Environment.Fingerprint; fp1 != fp2 {
internal/controlplane/freeze_hash.go:89:	EnvFingerprint     string `json:"env_fingerprint"`
internal/controlplane/freeze_hash.go:139:	EnvFingerprint     string `json:"env_fingerprint"`
internal/controlplane/freeze_hash.go:207:		EnvFingerprint     string                         `json:"env_fingerprint"`
internal/controlplane/freeze_hash.go:225:		EnvFingerprint:     in.EnvFingerprint,
internal/controlplane/freeze_hash.go:308:	actualEnv := ComputeEnvFingerprint(ctx.Environment)
internal/controlplane/freeze_hash.go:309:	if actualEnv != ctx.Environment.Fingerprint {
internal/controlplane/freeze_hash.go:312:				ctx.Environment.Fingerprint, actualEnv))
internal/controlplane/freeze_hash.go:352:		EnvFingerprint:     actualEnv,
internal/controlplane/freeze_hash.go:426:		EnvFingerprint:     ctx.Environment.Fingerprint,
internal/controlplane/freeze_contract.go:132:	if ctx.ContractHashes.EnvFingerprint == "" {
internal/controlplane/evaluator_gate_test.go:186:	round := CandidateRoundResult{
internal/controlplane/evolution_budget.go:93:type BudgetPool struct {
internal/controlplane/validation.go:121:// 比 NodeResult 多带执行环境信息（WorkerID / LeaseID / EnvFingerprint）：
internal/controlplane/validation.go:132:	// WorkerID / LeaseID / EnvFingerprint 是执行边界证据。
internal/controlplane/validation.go:135:	EnvFingerprint string `json:"env_fingerprint,omitempty"`
internal/controlplane/validation_contract_test.go:259:		EnvFingerprint: "sha256:env",
internal/controlplane/validation_contract_test.go:265:	if res.EnvFingerprint == "" {
internal/controlplane/freeze_hash_test.go:75:		{"环境指纹", func(c *ContractHashInput) { c.EnvFingerprint = "sha256:other" }},
internal/controlplane/freeze_hash_test.go:278:	if h.EnvFingerprint == "" {
internal/controlplane/freeze_hash_test.go:333:		EnvFingerprint:     "sha256:env",
internal/controlplane/access_context_test.go:32:			Output: EnvironmentSnapshot{Fingerprint: "sha256:abc123"},
internal/controlplane/access_context_test.go:41:			seen = in.Context.Environment.Fingerprint
internal/controlplane/access_context_test.go:381:	ctx.Environment = EnvironmentSnapshot{OS: "linux", Fingerprint: "sha256:env"}
internal/controlplane/access_context_test.go:388:	if ctx.Environment.Fingerprint == "" {
internal/controlplane/access_context_test.go:416:			Output: EnvironmentSnapshot{OS: "linux", Kernel: "6.1", Fingerprint: "sha256:xyz"},
internal/controlplane/access_context_test.go:427:	if snap.Context.Environment.Fingerprint != "sha256:xyz" {
internal/controlplane/access_context_test.go:428:		t.Errorf("快照应保留环境指纹，实际 %q", snap.Context.Environment.Fingerprint)
internal/controlplane/access_context_test.go:437:	if got := restored.Snapshot().Context.Environment.Fingerprint; got != "sha256:xyz" {
docs/Benchmark & Evaluation Engine：基准测试、实验可信度与统计评价引擎设计.md:332:# 4. Environment Fingerprint：环境指纹
docs/Benchmark & Evaluation Engine：基准测试、实验可信度与统计评价引擎设计.md:338:建议建立 Environment Fingerprint：
docs/Benchmark & Evaluation Engine：基准测试、实验可信度与统计评价引擎设计.md:1549:- Environment Fingerprint。
internal/controlplane/bind_agent.go:212:	if input.Context == nil || input.Context.Environment.Fingerprint == "" {
internal/controlplane/hypothesis_validation.go:56:type CandidateChange struct {
internal/controlplane/hypothesis_validation.go:77:// Fingerprint 返回变更的稳定指纹（用于去重）。
internal/controlplane/hypothesis_validation.go:81:func (c CandidateChange) Fingerprint() string {
internal/controlplane/hypothesis_validation.go:388:	constraints []OptimizationConstraint,
internal/controlplane/hypothesis_validation.go:604:// 「重复」按 CandidateChange.Fingerprint 判定，而不是按假设 ID 或 Claim 文本：
internal/controlplane/hypothesis_validation.go:613:		seen[h.Fingerprint()] = "HISTORY"
internal/controlplane/hypothesis_validation.go:617:		fp := d.Change.Fingerprint()
internal/controlplane/hypothesis_validation.go:712:				Rule:    "按 CandidateChange.Fingerprint 去重，含历史已试过的变更",
internal/controlplane/bottleneck.go:84:// OptimizationConstraint 是一条优化约束。
internal/controlplane/bottleneck.go:85:type OptimizationConstraint struct {
internal/controlplane/bottleneck.go:207:	Constraints   []OptimizationConstraint  `json:"constraints"`
internal/controlplane/bottleneck.go:256:			an.Constraints = append(an.Constraints, OptimizationConstraint{
internal/controlplane/hypothesis_evidence.go:178:type EvolutionEvidenceState struct {
internal/controlplane/hypothesis_group.go:84:type SearchPlan struct {
internal/controlplane/hypothesis_group.go:230:type CandidateRoundStatus string
docs/handoff/codex-答复-节点6-11.md:1176:internal/controlplane/environment_fingerprint_test.go:46:// TestEnvFingerprint_DependencyOrderIrrelevant 验证依赖顺序不影响结果。
docs/handoff/codex-答复-节点6-11.md:1177:internal/controlplane/environment_fingerprint_test.go:50:func TestEnvFingerprint_DependencyOrderIrrelevant(t *testing.T) {
internal/controlplane/environment_fingerprint.go:32:// ComputeEnvFingerprint 计算环境指纹。
internal/controlplane/environment_fingerprint.go:42://   - 已有指纹：snapshot.Fingerprint 若参与计算会自我循环（算出 A → 写入 → 再算得 B）。
internal/controlplane/environment_fingerprint.go:49:func ComputeEnvFingerprint(snap EnvironmentSnapshot) string {
internal/controlplane/environment_fingerprint.go:295:	snap.Fingerprint = ComputeEnvFingerprint(snap)
docs/handoff/codex-答复-PR4-状态机事件恢复.md:1006:		EnvironmentHash:    ctx.ContractHashes.EnvFingerprint,
docs/handoff/codex-答复-PR4-状态机事件恢复.md:1163:type BudgetPool struct {
internal/model/model.go:98:	EnvironmentFingerprint map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"environment_fingerprint"`
internal/model/model.go:106:		EnvironmentFingerprint: map[string]interface{}{}, CreatedAt: now()}
internal/model/model.go:254:type Candidate struct {
internal/model/model.go:288:	EnvironmentFingerprint map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"environment_fingerprint"`
internal/model/model.go:304:		Status: "CREATED", EnvironmentFingerprint: env, BenchmarkConfig: benchmark,
docs/handoff/codex-答复-节点2-5.md:2243:internal/model/model.go:98:	EnvironmentFingerprint map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"environment_fingerprint"`
docs/handoff/codex-答复-节点2-5.md:2244:internal/model/model.go:106:		EnvironmentFingerprint: map[string]interface{}{}, CreatedAt: now()}
docs/handoff/codex-答复-节点2-5.md:2247:internal/model/model.go:288:	EnvironmentFingerprint map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"environment_fingerprint"`
docs/handoff/codex-答复-节点2-5.md:2248:internal/model/model.go:304:		Status: "CREATED", EnvironmentFingerprint: env, BenchmarkConfig: benchmark,
docs/handoff/codex-答复-节点2-5.md:2262:internal/store/repository.go:411:	if e.EnvironmentFingerprint == nil {
docs/handoff/codex-答复-节点2-5.md:2263:internal/store/repository.go:412:		e.EnvironmentFingerprint = map[string]interface{}{}
docs/handoff/codex-答复-节点2-5.md:2588:    Fingerprint   string `json:"fingerprint"`
docs/handoff/codex-答复-节点2-5.md:2786:type WorkspaceRecord struct {
docs/handoff/codex-答复-节点2-5.md:3086:    Fingerprint   string `json:"fingerprint"`
docs/handoff/codex-答复-节点2-5.md:3284:type WorkspaceRecord struct {
docs/handoff/codex-答复-节点21-24.md:31:Environment    EnvironmentSnapshot  // 含 Fingerprint, SchemaVersion, OS/Kernel/CPU/Memory/Dependencies
docs/handoff/codex-答复-节点21-24.md:33:Binding        BindingRecord       // WorkerID/LeaseID/EnvFingerprint
docs/handoff/codex-答复-节点21-24.md:41:- `ComputeEnvFingerprint(snap)` → `sha256("rsi-env-v1:" + canonical_json)`
docs/handoff/codex-答复-节点21-24.md:575:./internal/optimizer/quad_hash_test.go:45:		{"缺候选", QuadHash{ContractHash: "k", EnvFingerprint: "e", DatasetVersion: "d"}},
docs/handoff/codex-答复-节点21-24.md:577:./internal/optimizer/quad_hash_test.go:48:		{"缺数据集", QuadHash{CandidateHash: "c", ContractHash: "k", EnvFingerprint: "e"}},
docs/handoff/codex-答复-节点21-24.md:580:./internal/optimizer/quad_hash_test.go:103:		{"候选变", QuadHash{CandidateHash: "c2", ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d1"}},
docs/handoff/codex-答复-节点21-24.md:581:./internal/optimizer/quad_hash_test.go:104:		{"契约变", QuadHash{CandidateHash: "c1", ContractHash: "k2", EnvFingerprint: "e1", DatasetVersion: "d1"}},
docs/handoff/codex-答复-节点21-24.md:582:./internal/optimizer/quad_hash_test.go:105:		{"环境变", QuadHash{CandidateHash: "c1", ContractHash: "k1", EnvFingerprint: "e2", DatasetVersion: "d1"}},
docs/handoff/codex-答复-节点21-24.md:583:./internal/optimizer/quad_hash_test.go:106:		{"数据集变", QuadHash{CandidateHash: "c1", ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d2"}},
docs/handoff/codex-答复-节点21-24.md:585:./internal/optimizer/quad_hash_test.go:122:	q1 := QuadHash{CandidateHash: "ab", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d"}
docs/handoff/codex-答复-节点21-24.md:586:./internal/optimizer/quad_hash_test.go:123:	q2 := QuadHash{CandidateHash: "a", ContractHash: "bc", EnvFingerprint: "e", DatasetVersion: "d"}
docs/handoff/codex-答复-节点21-24.md:587:./internal/optimizer/quad_hash_test.go:143:	q := QuadHash{CandidateHash: k, ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d1"}
docs/handoff/codex-答复-节点21-24.md:588:./internal/optimizer/quad_hash_test.go:158:	if q.ContractHash != "k1" || q.EnvFingerprint != "e1" || q.DatasetVersion != "d1" {
docs/handoff/codex-答复-节点21-24.md:3666:internal/optimizer/quad_hash_test.go:45:		{"缺候选", QuadHash{ContractHash: "k", EnvFingerprint: "e", DatasetVersion: "d"}},
docs/handoff/codex-答复-节点21-24.md:3668:internal/optimizer/quad_hash_test.go:48:		{"缺数据集", QuadHash{CandidateHash: "c", ContractHash: "k", EnvFingerprint: "e"}},
docs/handoff/codex-答复-节点21-24.md:3671:internal/optimizer/quad_hash_test.go:103:		{"候选变", QuadHash{CandidateHash: "c2", ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d1"}},
docs/handoff/codex-答复-节点21-24.md:3672:internal/optimizer/quad_hash_test.go:104:		{"契约变", QuadHash{CandidateHash: "c1", ContractHash: "k2", EnvFingerprint: "e1", DatasetVersion: "d1"}},
docs/handoff/codex-答复-节点21-24.md:3673:internal/optimizer/quad_hash_test.go:105:		{"环境变", QuadHash{CandidateHash: "c1", ContractHash: "k1", EnvFingerprint: "e2", DatasetVersion: "d1"}},
docs/handoff/codex-答复-节点21-24.md:3674:internal/optimizer/quad_hash_test.go:106:		{"数据集变", QuadHash{CandidateHash: "c1", ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d2"}},
docs/handoff/codex-答复-节点21-24.md:3676:internal/optimizer/quad_hash_test.go:122:	q1 := QuadHash{CandidateHash: "ab", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d"}
docs/handoff/codex-答复-节点21-24.md:3677:internal/optimizer/quad_hash_test.go:123:	q2 := QuadHash{CandidateHash: "a", ContractHash: "bc", EnvFingerprint: "e", DatasetVersion: "d"}
docs/handoff/codex-答复-节点21-24.md:3678:internal/optimizer/quad_hash_test.go:143:	q := QuadHash{CandidateHash: k, ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d1"}
docs/handoff/codex-答复-节点21-24.md:3679:internal/optimizer/quad_hash_test.go:158:	if q.ContractHash != "k1" || q.EnvFingerprint != "e1" || q.DatasetVersion != "d1" {
docs/handoff/codex-答复-节点21-24.md:4635:internal/optimizer/quad_hash.go:39:	EnvFingerprint string `json:"env_fingerprint"`
docs/handoff/codex-答复-节点21-24.md:4687:internal/controlplane/validation.go:135:	EnvFingerprint string `json:"env_fingerprint,omitempty"`
docs/handoff/codex-答复-节点21-24.md:4799:	// Fingerprint 是规范化后的 SHA-256（见 environment_fingerprint.go）。
docs/handoff/codex-答复-节点21-24.md:4800:	Fingerprint string `json:"fingerprint"`
docs/handoff/codex-答复-节点21-24.md:4900:type WorkspaceRecord struct {
docs/handoff/codex-答复-节点21-24.md:4981:// 比 NodeResult 多带执行环境信息（WorkerID / LeaseID / EnvFingerprint）：
docs/handoff/codex-答复-节点21-24.md:4992:	// WorkerID / LeaseID / EnvFingerprint 是执行边界证据。
docs/handoff/codex-答复-节点21-24.md:4995:	EnvFingerprint string `json:"env_fingerprint,omitempty"`
docs/handoff/codex-答复-节点21-24.md:5213:// ComputeEnvFingerprint 计算环境指纹。
docs/handoff/codex-答复-节点21-24.md:5223://   - 已有指纹：snapshot.Fingerprint 若参与计算会自我循环（算出 A → 写入 → 再算得 B）。
docs/handoff/codex-答复-节点21-24.md:5230:func ComputeEnvFingerprint(snap EnvironmentSnapshot) string {
docs/handoff/codex-答复-节点21-24.md:5326:    EnvFingerprint     string `json:"env_fingerprint"`
docs/handoff/codex-答复-节点21-24.md:5344:ComputeEnvFingerprint(ctx.Environment)
docs/handoff/codex-答复-节点21-24.md:5350:got := ComputeEnvFingerprint(ctx.Environment)
docs/handoff/codex-答复-节点21-24.md:5351:got == ctx.Environment.Fingerprint
docs/handoff/codex-答复-节点21-24.md:5472:    EnvFingerprint     string `json:"env_fingerprint"`
docs/handoff/codex-答复-节点21-24.md:5533:EnvFingerprint
docs/handoff/codex-答复-节点21-24.md:5571:    if actual.EnvFingerprint != ctx.Environment.Fingerprint {
docs/handoff/codex-答复-节点21-24.md:5845:    EnvFingerprint     string                 `json:"env_fingerprint"`
docs/handoff/codex-答复-节点21-24.md:5878:type EvolutionEntry struct {
docs/handoff/codex-答复-节点21-24.md:6062:    EnvFingerprint     string `json:"env_fingerprint"`
docs/handoff/codex-答复-节点21-24.md:6080:ComputeEnvFingerprint(ctx.Environment)
docs/handoff/codex-答复-节点21-24.md:6086:got := ComputeEnvFingerprint(ctx.Environment)
docs/handoff/codex-答复-节点21-24.md:6087:got == ctx.Environment.Fingerprint
docs/handoff/codex-答复-节点21-24.md:6208:    EnvFingerprint     string `json:"env_fingerprint"`
docs/handoff/codex-答复-节点21-24.md:6269:EnvFingerprint
docs/handoff/codex-答复-节点21-24.md:6307:    if actual.EnvFingerprint != ctx.Environment.Fingerprint {
docs/handoff/codex-答复-节点21-24.md:6581:    EnvFingerprint     string                 `json:"env_fingerprint"`
docs/handoff/codex-答复-节点21-24.md:6614:type EvolutionEntry struct {
docs/development/phase-P4/implementation-plan.md:37:type Candidate struct { ID string; Config map[string]any; ParentID string }
docs/handoff/codex-答复-②策略假设层.md:655:internal/controlplane/baseline_entry.go:287:type EvolutionEntry struct {
docs/handoff/codex-答复-②策略假设层.md:774:internal/controlplane/evolution_budget.go:93:type BudgetPool struct {
docs/handoff/codex-答复-②策略假设层.md:877:/bin/zsh -lc "sed -n '1,240p' internal/controlplane/group_decision.go; sed -n '230,380p' internal/controlplane/evolution_run.go; sed -n '1,180p' internal/model/evolution_group_application.go; rg -n \"type EvolutionEntry|ValidatedParameter|Baseline|WorkPoint|BudgetPolicy\" internal/controlplane internal/model | head -100; sed -n '260,430p' docs/design/evolution-core-flow-design.md" in /Users/zmb/study/RSIPlateform
docs/handoff/codex-答复-②策略假设层.md:1223:		EnvironmentHash:    ctx.ContractHashes.EnvFingerprint,
docs/handoff/codex-答复-②策略假设层.md:1395:internal/controlplane/baseline_entry.go:287:type EvolutionEntry struct {
docs/handoff/codex-答复-②策略假设层.md:1694:    rounds <-chan CandidateRoundResult,
docs/handoff/codex-答复-②策略假设层.md:1709:    Constraints   []OptimizationConstraint
docs/handoff/codex-答复-②策略假设层.md:2025:func AllocateHypothesisBudget(
docs/handoff/codex-答复-②策略假设层.md:2125:type EvolutionEvidenceState struct {
docs/handoff/codex-答复-②策略假设层.md:2286:AllocateHypothesisBudget(...)
docs/handoff/codex-答复-②策略假设层.md:2465:    rounds <-chan CandidateRoundResult,
docs/handoff/codex-答复-②策略假设层.md:2480:    Constraints   []OptimizationConstraint
docs/handoff/codex-答复-②策略假设层.md:2796:func AllocateHypothesisBudget(
docs/handoff/codex-答复-②策略假设层.md:2896:type EvolutionEvidenceState struct {
docs/handoff/codex-答复-②策略假设层.md:3057:AllocateHypothesisBudget(...)
docs/核心数据模型、数据库设计、接口协议与研发实施蓝图.md:359:- Environment Fingerprint：环境指纹。
docs/handoff/codex-答复-①-B.md:37:`BaselineSnapshot` 含：ContractHash/EnvFingerprint/DependencyHash/DatasetVersionHash/WorkPoint/Samples/Drift/Confirmed
docs/handoff/codex-答复-①-B.md:1225:	EnvironmentFingerprint map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"environment_fingerprint"`
docs/handoff/codex-答复-①-B.md:1233:		EnvironmentFingerprint: map[string]interface{}{}, CreatedAt: now()}
docs/handoff/codex-答复-①-B.md:2233:type BudgetPool struct {
docs/handoff/codex-答复-①-B.md:2759:type BudgetPool struct {

2026-12-05T08:49:12.891148Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
exec
/bin/zsh -lc "sed -n '250,470p' docs/design/evolution-core-flow-design.md; sed -n '600,790p' docs/design/evolution-core-flow-design.md; sed -n '1,300p' internal/controlplane/hypothesis_group.go; sed -n '1,130p' internal/controlplane/hypothesis_validation.go; sed -n '80,170p' internal/controlplane/dto.go; sed -n '1,220p' internal/optimizer/quad_hash.go; sed -n '1,180p' internal/agent/experiment_memo.go" in /Users/zmb/study/RSIPlateform
 succeeded in 0ms:

**Alpha Spending（O'Brien-Fleming 型）**：
```
α*(t) = 2 × (1 - Φ(z_{α/2} / √t)),  t = k/K
α_k_incr = α*(k/K) - α*((k-1)/K)
c_k = z_{1 - α_k_incr/2}
|Z_k| ≥ c_k → 显著，停止采样
k = K 仍不显著 → INCONCLUSIVE
```

**改善阈值**：按指标单独配置，默认 `0.02`（2%），支持 `min_absolute`

**多重比较**：BH 校正，集合 = 同一假设组内所有候选 × 同一指标

**硬约束**：单次违反即否决（不看重复汇总）

**异常值**：MAD > 3.5 → 追加采样（默认 2 次，上限 5 次）→ 仍异常则排除但记录原值

**判定优先级**：
```
1 硬约束违反 → INVALID
2 基础设施问题 → INFRASTRUCTURE_INVALID
3 依赖饱和 → DEPENDENCY_SATURATED
4 正确性失败 → INVALID
5 回滚失败 → INVALID + BLOCKED_ROLLBACK_FAILURE
6 显著改善 → IMPROVED
7 显著退化 → REGRESSION
8 不显著 → INCONCLUSIVE
```

### 7.4 假设证实/证伪
- **证实**：至少一个候选 `ACCEPTED`
- **证伪**：所有候选完成实验且均为 `REGRESSION`（实验有效），且候选预算用尽
- **未决**：出现 `INCONCLUSIVE` 或预算未用尽
- **VOID**：出现 `INFRASTRUCTURE_INVALID`/`DEPENDENCY_SATURATED` 且无法排除

### 7.5 正确性稳定性
连续 5 次同一输入：
- 输出完全一致 → `STABLE`
- 差异在容差内 → `STABLE_WITH_TOLERANCE`
- 超容差 → `UNSTABLE` → `BLOCKED_MISSING_CORRECTNESS`

### 7.6 基线漂移
```
漂移率 = (max - min) / max(|median|, 1)
> EnvironmentDriftThreshold(0.05) → 超标
连续 3 个基线采样周期超标 → 重建基线（最多 3 次）
3 次重建仍超标 → BLOCKED_CONTRACT_INVALID
```
每 `N = ceil(总候选预算/10)`（1~20）个候选重测一次基线。

---

## 8. 预算账本

### 8.1 五级预算
```
任务级（硬上限）
  └ 假设组级
       └ 候选逻辑级（决定「还能生成几轮候选」）
            └ 实验尝试级（决定「这个候选能试几次」）
                 └ 重试级
```

### 8.2 成本分账（关键）
| 消耗项 | 任务级 | 组级 | 候选逻辑级 | 实验尝试级 | 重试级 |
|---|---|---|---|---|---|
| 新候选生成 | ✓ | ✓ | ✓ | | |
| 候选首次实验 | ✓ | ✓ | | ✓ | |
| 实验重试 | ✓ | ✓ | ✗ | ✓ | ✓ |
| 修复版本 C1-Rk | ✓ | ✓ | ✗ | ✓ | ✓ |
| **独立复验** | ✓ | | | | |

### 8.3 预占/释放
1. 生成实验前必须预占（wall_time / experiments / retries / cpu / mem / tokens）
2. 预占失败 → 不创建实验
3. 实验结束 → 释放未使用部分
4. 并发安全：CAS 或事务行锁
5. 任务结束 → 释放全部预占

### 8.4 超预算处理
- 任务级耗尽 → `COMPLETED_BUDGET_EXHAUSTED`
- 组级耗尽 → 该组 `INCONCLUSIVE`（不计失败）
- 候选逻辑级耗尽 → 该候选 `ABANDONED`
- 实验尝试级耗尽 → 放弃候选回 ③
- 重试级耗尽 → 该重试终止

---

## 9. 独立复验与数据隔离（准确性最后防线）

### 9.1 三集划分
| 数据集 | 用途 | 可见性 |
|---|---|---|
| Search Set | 搜索阶段所有实验 | 搜索器可见 |
| **Confirmation Set** | **只在独立复验时使用** | **搜索器完全不可见** |
| Holdout Set | 最终发布验证 | 平台保留 |

### 9.2 不重叠强证明
```
disjoint_proof {
  method: 'SAMPLE_ID_SET'
  intersection_size: 0      // 必要条件
  sample_id_hash_a / b
  computed_at
}
```
- `content_hash` 不同只作辅助证据
- 无法提供 `sample_ids` → 隔离强度 `WEAK` → **不得发布**

### 9.3 技术强制
- Confirmation Set 的 `dataset_id` 不写入搜索器可访问的上下文
- 实验 API 层校验 `dataset_id` 白名单
- Confirmation Set 需要独立权限令牌
- 访问审计必填：`accessor_id / role / dataset_id / purpose / timestamp / task_id / candidate_id / granted_by`

### 9.4 独立复验五维独立性
| 维度 | 要求 |
|---|---|
| 数据独立 | 必须用 Confirmation Set |
| 执行独立 | 不复用搜索期指标，重新执行 |
| 环境独立 | 优先不同 Worker；否则不同时段 + 重新快照 |
| 顺序独立 | 交错顺序重新随机化 |
| 决策独立 | 独立计算，不参考初评 |

### 9.5 复验结果判定
| 初评 | 复验 | 结论 |
|---|---|---|
| IMPROVED | IMPROVED | `PUBLISHABLE` |
| IMPROVED | INCONCLUSIVE / REGRESSION | `VERIFICATION_DISAGREEMENT`（不发布） |
| INCONCLUSIVE | 任意 | `INCONCLUSIVE` |
| REGRESSION | 任意 | `REJECTED` |
| 任一 | INVALID/INFRA | `INVALID` |

- 初评和复验必须使用相同 `metric_set_hash`
- 分别做 BH 校正（复验单独成组）
- 多指标：取最保守者

### 9.6 最终输出规则
- 找到改进 → 「候选 X 相对当前最优改善 Y%，相对原始基线累计改善 Z%，已通过独立复验」
- 没找到 → **「未发现可验证改进」**，不得默认成功
- 复验失败 → 「复验未通过，不建议发布」

---

## 10. DomainAdapter（通用性关键）

### 10.1 能力声明
```
DomainAdapter {
  capabilities(): {
    build:          'NONE' | 'SOURCE' | 'ARTIFACT'
    lifecycle:      'NONE' | 'LONG_RUNNING' | 'ONE_SHOT'
    params:         'NONE' | 'DECLARED' | 'DISCOVERABLE'
    config:         'NONE' | 'FILE' | 'API'
    source:         'NONE' | 'READABLE' | 'WRITABLE'
    workload:       'NONE' | 'REQUEST_STREAM' | 'FILE_SET' | 'INPUT_ARGS'
    correctness:    'NONE' | 'OUTPUT_COMPARE' | 'BEHAVIORAL'
    rollback:       'NONE' | 'VERSIONED' | 'SNAPSHOT'
    reconciliation: 'NONE' | 'PRODUCER_CONSUMER'
  }
  build(change): ArtifactRef | null
  activate(artifact): ActivationHandle | null
  waitReady(handle): ReadyResult
  runWorkload(handle, workload): RunResult
  validateParams(spec) / discoverParams()
  applyConfig(change)
  readSource(ref) / materializeSourceChange(change)
  verifyCorrectness(run, contract): CorrectnessResult
  reconcile(trace): SixTupleResult | null
  rollback(target): RollbackResult
  verifyRollback(): VerificationResult
}
```

### 10.2 能力组合合法性矩阵
| build | lifecycle | 必须调用 | 禁止调用 |
|---|---|---|---|
| SOURCE | LONG_RUNNING | build, activate, waitReady, runWorkload, verifyCorrectness, rollback, verifyRollback | — |
| SOURCE | ONE_SHOT | build, runWorkload, verifyCorrectness, rollback, verifyRollback | waitReady |
| ARTIFACT | LONG_RUNNING | activate, waitReady, runWorkload, ... | build |
| ARTIFACT | ONE_SHOT | runWorkload, ... | build, waitReady |
| NONE | LONG_RUNNING | activate, waitReady, runWorkload, ... | build |
| NONE | ONE_SHOT | runWorkload, ... | build, waitReady |

**互斥规则**：
- `LONG_RUNNING` → 必须 `waitReady` 后才能 `runWorkload`
- `ONE_SHOT` → 禁止 `waitReady`；每次 `runWorkload` 自带启停
- `NONE` → 视为 `ONE_SHOT`

### 10.3 capability = NONE 的处理
- `capabilities().X === 'NONE'` → 核心流程跳过对应节点，流程实例记录 `SKIPPED`
- `correctness === 'NONE'` 或 `rollback === 'NONE'` → `BLOCKED_MISSING_*`，**不得进入优化**

### 10.4 三类适配器对照（证明通用性）
| 能力 | 在线服务 | 批处理 | 编译器 |
|---|---|---|---|
| build | SOURCE | SOURCE | SOURCE |
| lifecycle | LONG_RUNNING | ONE_SHOT | ONE_SHOT |
| Ready | HTTP health | 进程启动 | 编译进程就绪 |
| workload | REQUEST_STREAM | FILE_SET | FILE_SET |
| correctness | BEHAVIORAL | OUTPUT_COMPARE | OUTPUT_COMPARE（AST 等价） |
| reconciliation | PRODUCER_CONSUMER | NONE | NONE |
| rollback | VERSIONED | SNAPSHOT | VERSIONED |

**核心流程节点完全不变，只有 adapter 实现不同。**

---

## 11. 状态机

### 11.1 任务状态
```
CREATED → BASELINING → READY → OPTIMIZING ⇄ EVALUATING → 终态

终态：
  COMPLETED_TARGET_REACHED / COMPLETED_NO_IMPROVEMENT / COMPLETED_BUDGET_EXHAUSTED
  BLOCKED_NEEDS_USER_INPUT / BLOCKED_ROLLBACK_FAILURE / BLOCKED_CONTRACT_INVALID
  BLOCKED_MISSING_CORRECTNESS / BLOCKED_MISSING_BENCHMARK / BLOCKED_MISSING_ROLLBACK
  BLOCKED_DEPENDENCY_CAPACITY / CANCELLED / FAILED
控制态（可从任意非终态进入）：
package controlplane

import (
	"fmt"
	"math"
)

// 本文件实现 ② 的组协议与停止策略（PR ②-1 续）。
//
// 边界（codex 定案，我认同）：
//
//	② 组内闭环、组间由 ①-B 调度
//	② 不能直接修改全局最优、任务状态或任务级预算
//	③ 负责候选，④ 负责实验，Evaluator 负责可信评价

// ============================================================
// 组输入契约
// ============================================================

// HypothesisGroupInput 是一组假设的输入。
//
// 所有字段都是只读视图或受限子池 —— ② 只能在这份输入内做事，
// 拿不到任务级账本、改不了别的组的状态。
type HypothesisGroupInput struct {
	RunID   string `json:"run_id"`
	GroupNo int    `json:"group_no"`
	GroupID string `json:"group_id"`

	// Entry 来自 ①-A 节点 24（契约已冻结）。
	Entry EvolutionEntry `json:"entry"`

	// GroupBudget 是 ①-B 分配的子池（必须非根）。
	//
	// 必须是子池：拿到根池意味着 ② 能改任务级预算，
	// 那 ①-B 就失去了「这组花了多少」的唯一账本。
	GroupBudget *BudgetPool `json:"-"`

	// Previous 是上一组的控制结果（只读）。
	Previous *HypothesisGroupResult `json:"previous,omitempty"`

	// State 是五个概念的只读视图。
	State EvidenceStateSnapshot `json:"state"`
}

// Validate 校验组输入。
func (in HypothesisGroupInput) Validate() error {
	if in.RunID == "" {
		return fmt.Errorf("缺 RunID")
	}
	if in.GroupID == "" {
		return fmt.Errorf("缺 GroupID")
	}
	if in.GroupNo < 1 {
		return fmt.Errorf("组号必须从 1 开始，实际 %d", in.GroupNo)
	}
	if in.Entry.ContractHash == "" {
		return fmt.Errorf("缺契约 hash：② 必须在已冻结的契约下工作")
	}
	if in.Entry.Baseline == nil {
		return fmt.Errorf("缺基线：没有比较起点就无从判定改进")
	}
	if in.GroupBudget == nil {
		return fmt.Errorf("缺组预算：② 必须在 ①-B 分配的预算内工作")
	}
	// 根池没有父，说明是任务级 —— 不允许
	if in.GroupBudget.Parent() == nil {
		return fmt.Errorf("组预算不能是任务级根池：② 不得访问或修改任务级预算")
	}
	return nil
}

// ============================================================
// 组记录（审计对象）
// ============================================================

// HypothesisRecord 是一条假设的记录。
type HypothesisRecord struct {
	HypothesisID string `json:"hypothesis_id"`
	// Claim 是假设主张（「减少一次内存拷贝可降低 p99」）。
	Claim string `json:"claim"`
}

// SearchPlan 是候选搜索计划（节点 7）。
type SearchPlan struct {
	// MaxCandidates 是本组最多生成多少候选。
	MaxCandidates int `json:"max_candidates"`
	// ParameterNames 是允许调整的参数（来自 ValidatedParameters）。
	//
	// EXPLOIT_ONLY 下会收窄到「已知有效方向」；
	// 其他策略保留完整空间 —— 探索阶段收窄就再也发现不了新东西。
	ParameterNames []string `json:"parameter_names,omitempty"`
	// Strategy 是本计划采用的搜索策略。
	Strategy SearchStrategy `json:"strategy"`
	// BaselineEveryN 是基线重测周期（§7.6）。
	//
	// 计划里必须带：③ 不知道这个值就不知道何时插基线重测，
	// 而基线漂移发现不了，后面所有对比都可能有偏。
	BaselineEveryN int `json:"baseline_every_n"`
}

// GroupStopPolicy 是组级停止条件。
//
// 归属分工（codex 定案）：
//
//	②   —— 组内停止：最大候选数、最大轮数、组内失败数、基线重测周期
//	①-B —— 任务级终止：总预算、跨组连续失败、状态机、最终停止原因
type GroupStopPolicy struct {
	MaxCandidates     int  `json:"max_candidates"`
	MaxRounds         int  `json:"max_rounds"`
	MaxFailures       int  `json:"max_failures"`
	StopOnAccepted    bool `json:"stop_on_accepted"`
	StopOnAllRejected bool `json:"stop_on_all_rejected"`
	// BaselineEveryN 是基线重测周期（§7.6）。
	BaselineEveryN int `json:"baseline_every_n"`
}

// HypothesisGroupRecord 是 ② 的完整审计对象。
//
// 与 HypothesisGroupResult 的分工：
//
//	Result —— 给 ①-B 的控制输出（这组结果是什么）
//	Record —— 给 ③ / 搜索模型 / 事后复盘的证据输出
//	          （这组试了什么、为什么这么试）
//
// 只有 Result 的话，事后无法回答「为什么选这套策略」「依据了哪些证据」——
// 而搜索模型也无法从历史中学习（它需要知道「上次试了什么」）。
type HypothesisGroupRecord struct {
	RunID   string `json:"run_id"`
	GroupNo int    `json:"group_no"`
	GroupID string `json:"group_id"`

	// InputDigest 是输入摘要，证明「这组是基于什么状态算出来的」。
	InputDigest string `json:"input_digest"`

	Hypotheses   []HypothesisRecord `json:"hypotheses"`
	SearchPlan   SearchPlan         `json:"search_plan"`
	Strategy     SearchStrategy     `json:"strategy"`
	// StrategyVersion 是策略版本（来自 internal/meta）。
	//
	// 必须有：策略会迭代，不知道版本就无法复现「当时为什么这么选」。
	StrategyVersion string          `json:"strategy_version"`
	StopPolicy      GroupStopPolicy `json:"stop_policy"`
	EvidenceRefs    []string        `json:"evidence_refs"`

	Result HypothesisGroupResult `json:"result"`
}

// Validate 校验组记录完整性。
func (r HypothesisGroupRecord) Validate() error {
	if r.RunID == "" {
		return fmt.Errorf("缺 RunID")
	}
	if r.GroupID == "" {
		return fmt.Errorf("缺 GroupID")
	}
	if r.GroupNo < 1 {
		return fmt.Errorf("组号必须从 1 开始，实际 %d", r.GroupNo)
	}
	if r.InputDigest == "" {
		return fmt.Errorf("缺输入摘要：无法证明这组基于什么状态算出来的")
	}
	if r.StrategyVersion == "" {
		return fmt.Errorf("缺策略版本：事后无法复现策略选择依据")
	}
	if r.Strategy == "" {
		return fmt.Errorf("缺搜索策略")
	}
	if r.Result.GroupID == "" {
		return fmt.Errorf("缺组结果")
	}
	if r.Result.GroupID != r.GroupID {
		return fmt.Errorf("结果组 ID（%s）与记录组 ID（%s）不一致", r.Result.GroupID, r.GroupID)
	}
	return nil
}

// BaselineEveryN 返回基线重测周期（§7.6）。
//
//	N = min(20, max(1, ceil(totalCandidateBudget/10)))
//
// 上下限都有意义：
//   - 下限 1：预算极小时也得至少测一次，否则基线漂移无从发现
//   - 上限 20：预算极大时不必每几个候选就重测，那会挤占实验预算
func BaselineEveryN(totalCandidateBudget int) int {
	if totalCandidateBudget <= 0 {
		return 1
	}
	n := int(math.Ceil(float64(totalCandidateBudget) / 10.0))
	if n < 1 {
		n = 1
	}
	if n > 20 {
		n = 20
	}
	return n
}

// ============================================================
// 假设终态（§4.2）
// ============================================================

// HypothesisStatus 是假设终态。
type HypothesisStatus string

const (
	HypothesisAccepted     HypothesisStatus = "ACCEPTED"
	HypothesisRejected     HypothesisStatus = "REJECTED"
	HypothesisInconclusive HypothesisStatus = "INCONCLUSIVE"
	HypothesisVoid         HypothesisStatus = "VOID"
)

// IsTerminal 判断是否为终态（§4.2 只有四种）。
func (s HypothesisStatus) IsTerminal() bool {
	switch s {
	case HypothesisAccepted, HypothesisRejected, HypothesisInconclusive, HypothesisVoid:
		return true
	}
	return false
}

// ============================================================
// 候选轮结果分类
// ============================================================

// CandidateRoundStatus 是候选轮的结果分类。
//
// 六类必须分清。只留「好/坏」两分类的话，
// 环境抖动会被当成「方案不行」—— 几十组之后系统就断定
// 「没有优化空间」，而实际一次都没试成。
type CandidateRoundStatus string

const (
	// CandidateAccepted 表示有改进且可信。
	CandidateAccepted CandidateRoundStatus = "ACCEPTED"
	// CandidateRegression 表示确实试过、确实变差（实验有效）。
	CandidateRegression CandidateRoundStatus = "REGRESSION"
	// CandidateInconclusive 表示数据不足以判定（样本不足/噪声大）。
	CandidateInconclusive CandidateRoundStatus = "INCONCLUSIVE"
	// CandidateInvalid 表示实验本身无效（如正确性校验失败、参数未生效）。
	CandidateInvalid CandidateRoundStatus = "INVALID"
	// CandidateInfraInvalid 表示基础设施故障导致无效。
	CandidateInfraInvalid CandidateRoundStatus = "INFRASTRUCTURE_INVALID"
	// CandidateDependencySaturated 表示依赖饱和导致测量无意义。
	CandidateDependencySaturated CandidateRoundStatus = "DEPENDENCY_SATURATED"
)

// CountsAsFailure 判断该结果是否计入「假设失败」计数。
//
// 只有 REGRESSION 计入：它是唯一「确实试过、确实变差」的结论。
// 其余（数据不足、实验无效、机器故障、依赖饱和）都不是
// 「这个方向不行」的证据，计入会让系统提前放弃。
func (s CandidateRoundStatus) CountsAsFailure() bool {
	return s == CandidateRegression
}

// IsValidExperiment 判断该结果是否来自一次有效实验。
//
// 无效实验的结果不能用于任何统计结论：
// 拿它做多重比较校正会污染整个集合的显著性判断。
func (s CandidateRoundStatus) IsValidExperiment() bool {
	switch s {
	case CandidateAccepted, CandidateRegression, CandidateInconclusive:
		return true
	}
	return false
}

// ============================================================
// 搜索策略枚举
// ============================================================

// SearchStrategy 是探索与利用策略（节点 8）。
//
// 枚举固定为四种，不用自由字符串：
// 自由字符串会让「策略」变成形容词，而它必须能被确定性选择 ——
// 否则同一份信号两次运行可能选不同策略，实验不可复现。
type SearchStrategy string

const (
	// ExploitOnly 只利用：在已确认有效的方向附近微调。
	//
	// 适用：高置信度 + 有历史改进 + 候选空间已收敛。
	ExploitOnly SearchStrategy = "EXPLOIT_ONLY"
	// ExploreExploit 探索为主、利用为辅。
	//
	// 适用：有可靠机会但历史覆盖不足。
	ExploreExploit SearchStrategy = "EXPLORE_EXPLOIT"
	// PureExplore 纯探索：在没有历史证据时建立认知。
	PureExplore SearchStrategy = "PURE_EXPLORE"
	// RecoveryExplore 恢复性探索。
	//
	// 适用：上一组 VOID（基础设施故障/依赖饱和）且故障已排除。
	// 单独一类而不复用 PureExplore：VOID 之后需要重跑
	// 原本想验证的方向，而不是重新撒网 —— 前者的信息量更高。
	RecoveryExplore SearchStrategy = "RECOVERY_EXPLORE"
)

// ============================================================
// 对外出口（让 ② 的协议成为生产可达代码）
// ============================================================
package controlplane

import (
	"fmt"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ② 的节点 3-6（生成假设 → 记录 → 校验 → 定变更类型）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §4
//
// 这一节的核心不是「怎么生成假设」，而是**怎么拒掉坏假设**。
//
// 一次无效假设的代价链条：
//
//	占用预算 → 排队 → 物化 → 跑实验 → 得出「没改进」
//
// 而真正的原因可能是「这个参数程序根本不读」「这个变更物化不了」
// 「指标方向写反了」。系统会把这次当成「这个方向不行」记录下来 ——
// 几十次之后断定「没有优化空间」。

// ============================================================
// 变更类型（节点 6）
// ============================================================

// ChangeType 是候选变更的类型。
type ChangeType string

const (
	// ChangeParameter 是参数调整（只能在 ValidatedParameters 内）。
	ChangeParameter ChangeType = "PARAMETER"
	// ChangeConfig 是配置变更（文件或运行时 API）。
	ChangeConfig ChangeType = "CONFIG"
	// ChangeRuntime 是运行时变更（如 JVM 参数、GOGC）。
	ChangeRuntime ChangeType = "RUNTIME"
	// ChangeSource 是源码变更（需要源码可写 + 构建能力）。
	ChangeSource ChangeType = "SOURCE"
	// ChangeArtifact 是制品变更（换镜像/换二进制）。
	ChangeArtifact ChangeType = "ARTIFACT"
)

// SourceChange 是源码变更内容。
type SourceChange struct {
	File  string `json:"file"`
	Patch string `json:"patch"`
}

// ArtifactChange 是制品变更内容。
type ArtifactChange struct {
	Ref  string `json:"ref"`
	Hash string `json:"hash,omitempty"`
}

// CandidateChange 是一条候选变更。
type CandidateChange struct {
	Type ChangeType `json:"type"`

	// 参数变更
	Parameter string `json:"parameter,omitempty"`
	OldValue  any    `json:"old_value,omitempty"`
	NewValue  any    `json:"new_value,omitempty"`

	// 配置变更
	ConfigKey   string `json:"config_key,omitempty"`
	ConfigValue string `json:"config_value,omitempty"`

	// 运行时变更
	RuntimeKnob  string `json:"runtime_knob,omitempty"`
	RuntimeValue string `json:"runtime_value,omitempty"`

	// 源码 / 制品变更
	Source   *SourceChange   `json:"source,omitempty"`
	Artifact *ArtifactChange `json:"artifact,omitempty"`
}

// Fingerprint 返回变更的稳定指纹（用于去重）。
//
// 只拼「决定行为」的字段，不含 OldValue：
// old 值取决于起点，而「同一个目标变更」从不同起点出发是同一件事。
func (c CandidateChange) Fingerprint() string {
	switch c.Type {
	case ChangeParameter:
		return fmt.Sprintf("PARAM|%s|%v", c.Parameter, c.NewValue)
	case ChangeConfig:
		return fmt.Sprintf("CONFIG|%s|%s", c.ConfigKey, c.ConfigValue)
	case ChangeRuntime:
		return fmt.Sprintf("RUNTIME|%s|%s", c.RuntimeKnob, c.RuntimeValue)
	case ChangeSource:
		if c.Source != nil {
			return fmt.Sprintf("SOURCE|%s|%s", c.Source.File, c.Source.Patch)
		}
		return "SOURCE|"
	case ChangeArtifact:
		if c.Artifact != nil {
			return fmt.Sprintf("ARTIFACT|%s", c.Artifact.Ref)
		}
		return "ARTIFACT|"
	}
	return string(c.Type)
}

// DetermineChangeType 判定变更类型是否被能力允许。
//
// 必须依据 CapabilityProfile 而不是「看变更内容像什么」：
// 源码只读却判成 SOURCE 变更，③ 会尝试写文件然后失败 ——
// 而失败发生在 ③，那时已经消耗了一轮调度。
func DetermineChangeType(change CandidateChange, caps adapter.CapabilityProfile) (ChangeType, bool) {
	switch change.Type {
	case ChangeParameter:
		if caps.Params == adapter.ParamsModeNone {
			return change.Type, false
		}
		return change.Type, true

	case ChangeConfig:
		if caps.Config == adapter.ConfigModeNone {
			return change.Type, false
		}
		return change.Type, true

	case ChangeRuntime:
		// 运行时变更依赖进程可被重配。
		// LifecycleModeNone 表示没有可执行形态，谈不上运行时。
		if caps.Lifecycle == adapter.LifecycleModeNone {
			return change.Type, false
		}
		return change.Type, true

	case ChangeSource:
	Name          string   `json:"name"`
	QualifiedName string   `json:"qualified_name,omitempty"` // 新增：如 math::sum / A::sum / Main.sum
	Owner         string   `json:"owner,omitempty"`          // 新增：直接归属作用域，如 A / math / Main
	LineStart     int      `json:"line_start,omitempty"`
	LineEnd       int      `json:"line_end,omitempty"`
	Calls         []string `json:"calls,omitempty"`
}

// DomainCapability 是领域能力摘要（D03 §3.5 Component Adapter）。
type DomainCapability struct {
	Name        string `json:"name"`        // 操作名，如 collect_compaction_metrics
	Label       string `json:"label"`       // 中文标签
	Description string `json:"description"` // 描述
	Available   bool   `json:"available"`   // 当前 Adapter 是否实现该领域能力
}

// DiscoveryReport 是程序自动发现报告（ControlPlane §4.4）。
type DiscoveryReport struct {
	ProgramID          string             `json:"program_id"`
	Language           string             `json:"language"`
	Module             string             `json:"module"`
	ParseEngine        string             `json:"parse_engine,omitempty"` // 新增：ast | regex
	GoVersion          string             `json:"go_version,omitempty"`
	Parameters         []Parameter        `json:"parameters"`
	Capabilities       []string           `json:"capabilities"`
	Limitations        []string           `json:"limitations"`
	Functions          []FunctionInfo     `json:"functions,omitempty"`
	Dependencies       []string           `json:"dependencies,omitempty"`
	LanguageAdapter    string             `json:"language_adapter,omitempty"`
	DomainAdapter      string             `json:"domain_adapter,omitempty"`
	DomainCapabilities []DomainCapability `json:"domain_capabilities,omitempty"`
}

// Candidate 是优化候选（D02 §8.3 + 评价）。
type Candidate struct {
	CandidateID    string                 `json:"candidate_id"`
	ParentID       string                 `json:"parent_id"`
	Config         map[string]interface{} `json:"config"`
	Classification string                 `json:"classification"`
	Metrics        map[string]float64     `json:"metrics"`
	Correctness    bool                   `json:"correctness"`
	// Reason 是分类的可读原因，来自评价落库的 correctness_result.reason。
	// 前端据此把「候选无效」展开成「为什么无效」，不必再去后台翻日志。
	//
	// 非 VALID 时是失败原因；VALID 时若非空，则是统计判定的补充说明
	// （仓库侧 correctness_result.reason_kind=statistical_note，见 DEC-013）。
	Reason string `json:"reason,omitempty"`
}

// MetricStats 是单指标统计量。
type MetricStats struct {
	Mean   float64 `json:"mean"`
	Median float64 `json:"median"`
	StdDev float64 `json:"stddev"`
}

// Experiment 是候选的一次实验执行。
type Experiment struct {
	ExperimentID string                 `json:"experiment_id"`
	CandidateID  string                 `json:"candidate_id"`
	Status       string                 `json:"status"`
	Rounds       int                    `json:"rounds"`
	Metrics      map[string]MetricStats `json:"metrics"`
	Correctness  bool                   `json:"correctness"`
}

// Report 是优化报告。
type Report struct {
	Goal                Goal               `json:"goal"`
	Baseline            map[string]float64 `json:"baseline"`
	Candidates          []Candidate        `json:"candidates"`
	ParetoFront         []Candidate        `json:"pareto_front"`
	Improvement         map[string]float64 `json:"improvement"`
	ClassificationCount map[string]int     `json:"classification_count"`

	// PracticalEffects 是本次判定**实际生效**的指标门槛表（指标名 → 比例，含平台缺省）。
	//
	// 与 Goal 里的字段不是一回事：Goal 是**用户提交**的目标（用户端未开放阈值声明，
	// 所以那里永远没有这个键），这里是平台**实际用的**门槛（Adapter 声明 + 回落缺省）。
	// 放在报告层而不是 Goal 层，是因为它必须能被前端展示与事后复核 ——
	// 「这批候选按什么门槛判的」是结论的一部分，不该只存在于服务端日志里。
	PracticalEffects map[string]float64 `json:"practical_effects,omitempty"`
}

// AgentEvent 是推送到前端的实时事件。
//
// Round 是事件所属的自回归轮次：0 表示「不属于任何轮次」（DISCOVERING / BASELINING /
// ANALYZING / 源码优化等阶段），1..N 表示第 N 轮迭代产生的事件，供前端按轮次分组、
// 画出「每轮指标演进」的时间轴。
type AgentEvent struct {
	Seq     int    `json:"seq"`
package optimizer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// 本文件实现「四元组指纹」：判断两次实验是否处于完全相同的条件。
//
// 设计依据：docs/design/evolution-core-flow-design.md §9；codex 评审风险三
//
// 解决什么问题——
//
// 现有 Dedup 只按配置内容去重（configKey 只序列化 cfg）。这在一批候选内部
// 去重是对的，但不能用于「跨实验复用结果」。
//
// 因为同一个配置在不同条件下结果完全不同：
//   - 契约变了（正确性规则收紧）：旧的「通过」可能已不成立
//   - 环境变了（CPU/内核/依赖版本）：性能数字不可比
//   - 数据集变了：输入分布不同，吞吐不可比
//
// 只按 cfg 判重，就会把旧实验结论当成新实验事实 —— 这是最隐蔽的错误：
// 不会报错，只会让优化报告里出现一个「看起来很好但站不住」的结论。
//
// 四元组（candidate + contract + env + dataset）任一不同就不算同一实验。

// QuadHash 是一次实验的完整条件指纹。
//
// 零值语义：四项全空，Complete() == false，表示「不可缓存」。
// 这个方向是刻意的 —— 忘记赋值时走重跑（浪费一次实验），
// 而不是错误命中旧结果（得到错误结论）。
type QuadHash struct {
	// CandidateHash 是候选变更内容的哈希（参数/配置/源码/制品）。
	CandidateHash string `json:"candidate_hash"`
	// ContractHash 是契约版本哈希（含正确性规则、硬约束、评价口径）。
	ContractHash string `json:"contract_hash"`
	// EnvFingerprint 是环境指纹（OS/内核/CPU/内存/依赖版本）。
	EnvFingerprint string `json:"env_fingerprint"`
	// DatasetVersion 是数据集版本标识。
	DatasetVersion string `json:"dataset_version"`
}

// NewQuadHash 从候选配置与三项元数据构造四元组。
//
// CandidateHash 由配置自动计算，其余三项调用方提供
// （它们来自契约、环境、数据集，不在候选配置里）。
func NewQuadHash(cfg map[string]interface{}, contractHash, envFingerprint, datasetVersion string) QuadHash {
	return QuadHash{
		CandidateHash:  configKey(cfg),
		ContractHash:   contractHash,
		EnvFingerprint: envFingerprint,
		DatasetVersion: datasetVersion,
	}
}

// Complete 表示四项是否齐全（可用作缓存键）。
func (q QuadHash) Complete() bool {
	return q.CandidateHash != "" &&
		q.ContractHash != "" &&
		q.EnvFingerprint != "" &&
		q.DatasetVersion != ""
}

// CacheKey 返回缓存键。不完整时返回空串，调用方据此走重跑。
//
// 为什么返回空串而不是返回一个"部分键"：
// 部分键会让调用方误以为可以缓存，而缺项意味着「无法证明条件相同」。
// 空串是明确的「不可用」信号，且不会与任何有效键碰撞
// （有效键一定以 "quad:" 开头且非空）。
//
// 格式使用长度前缀而非固定分隔符：
//
//	quad:<len>:<candidate>|<len>:<contract>|...
//
// 理由：用简单分隔符（如 "|"）时，
// CandidateHash="ab" + ContractHash="c" 与 CandidateHash="a" + ContractHash="bc"
// 会拼出同一个键，导致不同条件错误命中同一缓存。
// 长度前缀让每段边界明确，不可能碰撞。
func (q QuadHash) CacheKey() string {
	if !q.Complete() {
		return ""
	}
	return fmt.Sprintf("quad:%d:%s|%d:%s|%d:%s|%d:%s",
		len(q.CandidateHash), q.CandidateHash,
		len(q.ContractHash), q.ContractHash,
		len(q.EnvFingerprint), q.EnvFingerprint,
		len(q.DatasetVersion), q.DatasetVersion,
	)
}

// Digest 返回 CacheKey 的 SHA-256，用于存储或日志（避免键过长）。
//
// 与 CacheKey 分开：CacheKey 用于内存 map 查找（可读性好，便于排查），
// Digest 用于落库与日志（定长，不会因为 hash 字段过长撑爆索引）。
func (q QuadHash) Digest() string {
	key := q.CacheKey()
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// SameExperiment 判断两个四元组是否代表同一次实验条件。
//
// 用 Digest 比较而非逐字段比较：Digest 已经把「长度前缀」处理过，
// 不会出现字段边界错位导致的假相等。
func (q QuadHash) SameExperiment(other QuadHash) bool {
	a, b := q.Digest(), other.Digest()
	if a == "" || b == "" {
		// 任一不完整时不能断定「相同」—— 无法证明条件一致
		return false
	}
	return a == b
}
package agent

import (
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件实现 experimentMemo：用四元组键替代配置键做实验记忆。
//
// 设计依据：docs/design/evolution-core-flow-design.md §9；codex 评审风险三
//
// 解决什么问题——
//
// agent 主循环用 tested map 记录「哪些配置已测过」，键是 configKey（只含配置内容）。
// 这个判断在单次运行内是对的，但跨契约/环境/数据集就错了：
//
//	同一个配置在「契约 v1」下通过正确性验证，
//	契约升级到 v2（规则收紧）后，旧结论已不成立。
//	但配置内容没变 → tested 命中 → 直接跳过 → 从不重测。
//
// 结果：报告里出现一个「基于已失效契约」的结论，而且不报错。
// 这是最隐蔽的一类错误 —— 结论看起来很好，但它站不住。
//
// 换机器、换数据集同理：性能/吞吐数字不可比，但被判为「已测过」。
//
// 本文件把键从「配置键」换成「四元组键」：
// candidate + contract + env + dataset，任一不同即视为新实验。

// experimentMemo 记录已测过的实验（按四元组键）。
//
// nil 安全：现有大量测试与调用点不关心四元组，强制都传会让几十个测试要改。
// nil 时 IsTested 恒为 false（不命中），MarkTested 是 no-op。
type experimentMemo struct {
	contractHash   string
	envFingerprint string
	datasetVersion string
	// keys 是已测过的四元组键集合
	keys map[string]bool
}

// newExperimentMemo 创建记忆表。
func newExperimentMemo(contractHash, envFingerprint, datasetVersion string) *experimentMemo {
	return &experimentMemo{
		contractHash:   contractHash,
		envFingerprint: envFingerprint,
		datasetVersion: datasetVersion,
		keys:           make(map[string]bool),
	}
}

// newExperimentMemoFromKeys 用已有键集合恢复（续跑用）。
//
// 续跑时必须保留已测记录：否则每次都从头跑，预算很快烧光。
func newExperimentMemoFromKeys(contractHash, envFingerprint, datasetVersion string, keys []string) *experimentMemo {
	m := newExperimentMemo(contractHash, envFingerprint, datasetVersion)
	for _, k := range keys {
		m.keys[k] = true
	}
	return m
}

// quadKey 生成某个配置在当前四元组下的键。
//
// 降级策略（与 optimizer.QuadHash 严格模式不同，原因见下）：
//
//   - 四项齐全 → 用完整四元组键（严格：跨契约/环境/数据集不命中）
//   - 元信息部分缺失 → 用**已有的项**组装降级键，缺失项标记为 "?"

// 为什么不直接用 QuadHash.CacheKey() 的「缺项返回空串」：
//
// 那是给**实验缓存复用**用的（§9 独立复验场景），缺项绝不能复用。
// 但这里的 memo 是「同一趟运行的记忆表」，作用只是避免在
// 同一 run 内重复测同一个配置。若元信息缺失就完全不缓存，
// 同一配置会被反复测——直接浪费预算，比「误命中」更糟。
//
// 折中：降级键仍包含已有的元信息项，因此
//   - 同 run 内不会重复测（保住核心功能）
//   - 契约/环境/数据集任一项**有值时**变化仍会导致不命中（保住安全）
//   - 缺失的项用 "?" 占位，明确表达「这一维未知」
func (m *experimentMemo) quadKey(cfg map[string]interface{}) string {
	if m == nil {
		return ""
	}
	contract := m.contractHash
	if contract == "" {
		contract = "?"
	}
	env := m.envFingerprint
	if env == "" {
		env = "?"
	}
	dataset := m.datasetVersion
	if dataset == "" {
		dataset = "?"
	}
	q := optimizer.NewQuadHash(cfg, contract, env, dataset)
	return q.CacheKey()
}

// MarkTested 记录某个配置已测过。
func (m *experimentMemo) MarkTested(cfg map[string]interface{}) {
	if m == nil {
		return
	}
	k := m.quadKey(cfg)
	if k == "" {
		// 四元组不完整：不记录。
		// 记录的话 IsTested 也会因空串不一致而判不中，
		// 但更干净的做法是根本不写，避免 keys 里堆积无效项。
		return
	}
	m.keys[k] = true
}

// Untest 撤回「已测」标记（应用配置失败时用）。
//
// 与 MarkTested 对称：配置从未真正被测过，标记必须撤掉，
// 否则本轮后续轮次与续跑都会跳过它。
func (m *experimentMemo) Untest(cfg map[string]interface{}) {
	if m == nil {
		return
	}
	k := m.quadKey(cfg)
	if k == "" {
		return
	}
	delete(m.keys, k)
}

// IsTested 判断某个配置在当前四元组下是否已测过。
func (m *experimentMemo) IsTested(cfg map[string]interface{}) bool {
	if m == nil {
		return false
	}
	k := m.quadKey(cfg)
	if k == "" {
		// 四元组不完整 → 无法证明条件相同 → 不命中
		return false
	}
	return m.keys[k]
}

// Keys 返回所有已测键（用于落检查点）。
func (m *experimentMemo) Keys() []string {
	if m == nil {
		return nil
	}
	out := make([]string, 0, len(m.keys))
	for k := range m.keys {
		out = append(out, k)
	}
	return out
}

// newExperimentMemoFromSpec 从 RunSpec 构造记忆表。
//
// 字段映射（平台目前没有独立的契约/环境/数据集概念，用现有标识做代理）：
//
//	TaskID         → 契约版本代理（同一任务内契约不变，换任务即换条件）
//	AdapterVersion → 环境代理（Adapter 版本变了，执行语义就变了）
//	ProgramID      → 数据集代理（不同程序输入不同）
//
// 这不是最终方案 —— 真正的契约哈希应该来自契约对象，
// 环境指纹应该来自 OS/内核/依赖版本，数据集版本应该来自数据集声明。
// 但比「完全不做四元组」安全得多：至少换任务时不会错误复用上一个任务的结论。
//
// 待契约与环境模型落地后替换此处映射（见设计文档 §7.2）。
func newExperimentMemoFromSpec(spec benchmark.RunSpec) *experimentMemo {
	return newExperimentMemo(
		spec.TaskID,         // 契约版本代理
		spec.AdapterVersion, // 环境代理
		spec.ProgramID,      // 数据集代理
	)
}

2026-12-05T08:49:19.535237Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
codex
以下结论以 `docs/design/evolution-core-flow-design.md §5–§9` 和现有 ② 类型为准。③ 是“候选编排与评价层”，不是实验执行层。

## 1. ③ 边界

### 输入契约

```go
type CandidateRoundInput struct {
    RunID       string
    GroupID     string
    RoundID     string
    Entry       EvolutionEntry
    SearchPlan  SearchPlan
    GroupBudget *BudgetPool
    Evidence    EvidenceStateSnapshot
    Constraints []OptimizationConstraint
}
```

必须满足：

```go
func (in CandidateRoundInput) Validate() error
```

校验：

- `Entry.ContractHash != ""`
- `Entry.Baseline != nil`
- `Entry.WorkPoint` 有效
- `SearchPlan.MaxCandidates > 0`
- `GroupBudget != nil`
- `GroupBudget` 必须是组级子池
- 所有 `ParameterNames` 均来自 `Entry.ValidatedParameters`
- `contract_hash`、`env_fingerprint`、`dataset_version` 完整

### 输出契约

`CandidateRoundResult` 不够。③ 至少输出：

```go
type CandidateRoundOutput struct {
    RoundResult   CandidateRoundResult
    Candidates    []CandidateRecord
    Experiments   []ExperimentRecord
    Evaluations   []CandidateEvaluation
    Pareto        ParetoResult
    Recommendation Recommendation
    Evidence      RoundEvidence
}
```

其中：

```go
type CandidateRoundResult struct {
    RunID      string
    GroupID    string
    RoundID    string
    Candidates []CandidateRoundCandidate
}
```

`CandidateRoundResult` 是回传给 ② 的控制摘要；完整候选、实验、评价、证据必须分别持久化。

### ③ 与 ④

节点 9、10 属于 ③ 的编排职责，但实际执行属于 ④：

```go
type ExperimentDispatcher interface {
    Submit(ctx context.Context, req ExperimentRequest) (ExperimentHandle, error)
    Collect(ctx context.Context, handle ExperimentHandle) (ExperimentResult, error)
}
```

③：

1. 生成候选；
2. 分配预算；
3. 调用 ④；
4. 等待/收集 ④ 结果；
5. 评价与分类。

④：

1. 物化；
2. 构建/部署/运行；
3. 正确性检查；
4. 回滚；
5. 产生不可变 `ExperimentResult`。

③ 内部按“批次状态机”运行，不是简单逐候选同步循环：

```text
生成整批 → 冻结整批 → 预筛整批 → 去重整批
→ 预算分配 → 并发调度 → 收集结果
→ 统计评价 → Pareto → 回传
```

候选可并发执行，但每个候选内部的重复实验和重试由 ④ 串行或受控调度。

---

## 2. 候选身份与父子关系

`C1 → C1-R1 → C1-R2` 明确表示：

- `C1`：逻辑候选；
- `C1-R1`：C1 的第一个可修复失败重试版本；
- `C1-R2`：C1 的第二个重试版本；
- 不是新的优化候选；
- 不产生新的逻辑候选预算；
- 消耗实验/重试预算。

类型：

```go
type CandidateIdentity struct {
    CandidateID string
    LogicalID   string
    ParentID    string
    RootID      string
    RetryNo     int
    Kind        CandidateIdentityKind
}

type CandidateIdentityKind string

const (
    LogicalCandidate CandidateIdentityKind = "LOGICAL"
    RetryCandidate   CandidateIdentityKind = "RETRY"
)
```

生成函数：

```go
func NewCandidateIdentity(roundID string, ordinal int) CandidateIdentity
func NewRetryIdentity(parent CandidateIdentity, retryNo int) (CandidateIdentity, error)
func ValidateCandidateLineage(c CandidateIdentity, parent *CandidateIdentity) error
```

规则：

```text
C1:
  LogicalID=C1, RootID=C1, ParentID="", RetryNo=0

C1-R1:
  LogicalID=C1, RootID=C1, ParentID=C1, RetryNo=1

C1-R2:
  LogicalID=C1, RootID=C1, ParentID=C1-R1, RetryNo=2
```

`candidate_id` 是运行身份；`candidate_hash` 是变更内容身份。两者不能混用：

```text
candidate_id  = 唯一实例 ID，允许同一逻辑候选有多个 retry
candidate_hash = 内容哈希，同一内容跨运行可相同
```

父子关系落库时必须有外键或应用层强校验：

```sql
UNIQUE(candidate_id)
FOREIGN KEY(parent_id) REFERENCES candidates(candidate_id)
CHECK(retry_no = 0 OR parent_id IS NOT NULL)
```

---

## 3. 物化

物化不是“直接改当前程序”，而是把候选变更应用到隔离 Workspace，形成可执行快照。

```go
type MaterializeRequest struct {
    CandidateID string
    WorkspaceID string
    BaseRef     string
    Change      CandidateChange
}

type MaterializedCandidate struct {
    CandidateID string
    WorkspaceID string
    SourceRef   string
    ArtifactRef string
    DiffHash    string
    ManifestHash string
}
```

各类型行为：

| 类型 | 物化动作 |
|---|---|
| PARAMETER | 在候选 Workspace 生成参数快照/配置覆盖 |
| CONFIG | 修改配置文件或调用配置 API，记录 diff |
| RUNTIME | 生成运行时参数清单，不直接污染宿主 |
| SOURCE | 在隔离 worktree 应用 patch，再调用 ④ 构建 |
| ARTIFACT | 校验制品 ref/hash，复制或拉取到隔离区 |

接口：

```go
type Materializer interface {
    Materialize(ctx context.Context, req MaterializeRequest) (MaterializedCandidate, error)
}
```

失败分类：

```text
输入不合法、能力不支持、patch 无法应用、参数依赖冲突
    → INVALID，不可重试

网络、Worker、存储、构建工具临时故障
    → INFRASTRUCTURE_INVALID，可由④生成 retry

运行时执行失败
    → 由④根据错误码判断是否可重试
```

Workspace 关系：

```text
Entry.Workspace = 根工作区
Candidate Workspace = 根工作区下的不可变候选子目录
Retry Workspace   = 候选子目录下的 retry 隔离目录
```

禁止直接修改 `Entry.Workspace` 的当前接受版本。

---

## 4. `candidate_hash`

`CandidateChange.Fingerprint()` 不够。它是语义指纹输入，不是最终 hash。

```go
type CandidateFingerprintInput struct {
    Change        CandidateChange
    ParentLogicalID string
    MaterializedManifestHash string
}
```

最终函数：

```go
func ComputeCandidateHash(in CandidateFingerprintInput) (string, error)
```

包含：

- 变更类型；
- 参数名和规范化后的新值；
- 配置 key/value；
- runtime knob/value；
- 源码文件路径和 patch；
- 制品 ref/hash；
- 物化 manifest hash；
- 多文件变更的稳定排序；
- schema version。

不包含：

- `contract_hash`
- `env_fingerprint`
- `dataset_version`
- `candidate_id`
- `retry_no`
- 时间戳
- Worker ID

原因：candidate_hash 表示“候选内容”，不是“实验条件”。

四元组继续使用已有实现：

```go
optimizer.QuadHash{
    CandidateHash,
    ContractHash,
    EnvFingerprint,
    DatasetVersion,
}
```

关系：

```text
CandidateChange.Fingerprint()
    → 稳定语义表示，用于候选去重

ComputeCandidateHash()
    → 候选完整内容哈希

optimizer.QuadHash
    → 实验缓存条件键
```

这三者职责不同，不重复。

测试断言：

```go
same change => same candidate_hash
different new value => different candidate_hash
different contract/env/dataset => same candidate_hash, different QuadHash
```

---

## 5. 硬约束与参数依赖

硬约束来自 ②：

```go
OptimizationConstraint{Hard: true}
```

节点 5 执行两类检查：

```go
type PreflightResult struct {
    Valid       bool
    Violations  []ConstraintViolation
    DependencyErrors []DependencyError
}
```

```go
func PreflightCandidate(
    candidate CandidateChange,
    params []ValidatedParameter,
    constraints []OptimizationConstraint,
) PreflightResult
```

参数依赖包括：

- min ≤ max；
- 参数必须存在；
- 类型匹配；
- 枚举值合法；
- 数值范围合法；
- 参数间互斥；
- 参数间依赖；
- capability 允许该变更；
- 源码 patch 路径合法；
- artifact hash/ref 完整。

依赖规则必须来自冻结契约，不允许 ③ 自行推断：

```go
type ParameterDependency struct {
    ID       string
    Inputs   []string
    Operator DependencyOperator
    Expr     string
}
```

预筛失败：

- 记为 `INVALID`；
- 写入候选审计；
- 不进入实验调度；
- 不消耗实验尝试预算；
- 已预占的候选逻辑预算必须释放或记账为候选生成成本；
- 不计入失败假设计数。

---

## 6. 去重与缓存

去重分两级：

```text
候选内容去重：当前任务内，跨组、跨轮、跨 retry
实验缓存查询：四元组全局可见范围内
```

候选去重 key：

```text
candidate_hash
```

缓存 key：

```text
optimizer.QuadHash{
    candidate_hash,
    contract_hash,
    env_fingerprint,
    dataset_version,
}
```

已有 `agent/experiment_memo.go` 是运行内记忆；`optimizer.QuadHash` 是严格实验条件键。不要重写。

缓存命中处理：

```text
命中可信缓存
    → 不消耗实验预算
    → 生成 CachedExperimentResult
    → 进入候选评价
    → 不标记 SKIPPED

候选重复但无缓存
    → 不调度第二次
    → 记录 DUPLICATE
    → 不进入结果集合
```

建议增加显式来源：

```go
type ExperimentResultSource string

const (
    Executed ExperimentResultSource = "EXECUTED"
    Cached   ExperimentResultSource = "CACHED"
)
```

缓存命中的结果必须满足：

- 原始实验完整有效；
- 四元组完全一致；
- metric set hash 一致；
- 统计证据完整；
- 回滚验证成功；
- 未被撤销或标记过期。

否则视为未命中，重新执行。

---

## 7. 预算

② 的 `AllocateHypothesisBudget` 只生成候选逻辑子池，不替代 ③ 的实验预算分配。

③ 负责：

```go
func AllocateCandidateExecutionBudget(
    groupPool *BudgetPool,
    req CandidateBudgetRequest,
) (*CandidateExecutionBudget, error)
```

其中：

```go
type CandidateExecutionBudget struct {
    CandidatePool *BudgetPool
    AttemptPool   *BudgetPool
    RetryPool     *BudgetPool
    RepeatLimit   int
    RetryLimit    int
}
```

重复实验和重试不是同一个概念：

```text
重复实验：同一候选、同一版本、增加样本量；消耗 attempt budget
重试实验：修复可恢复故障后生成 C1-R1；消耗 retry budget + attempt budget
```

重试不消耗“首次实验额度”，但消耗实验尝试级和重试级预算。

候选预算耗尽且仍为 `INCONCLUSIVE`：

```text
候选状态 = INCONCLUSIVE
不计失败
不生成 retry
回传 ②
组预算耗尽 → 组 INCONCLUSIVE
组预算未耗尽 → 允许下一轮候选
```

---

## 8. 统计评价与分类

### 最终五类

设计 §7.3 的“评价分类”应定义为：

```go
type EvaluationClass string

const (
    EvaluationImproved              EvaluationClass = "IMPROVED"
    EvaluationRegression            EvaluationClass = "REGRESSION"
    EvaluationInconclusive          EvaluationClass = "INCONCLUSIVE"
    EvaluationInvalid               EvaluationClass = "INVALID"
    EvaluationInfrastructureInvalid EvaluationClass = "INFRASTRUCTURE_INVALID"
)
```

但回传 ② 时映射为已有六类：

```text
IMPROVED → ACCEPTED
REGRESSION → REGRESSION
INCONCLUSIVE → INCONCLUSIVE
INVALID → INVALID
INFRASTRUCTURE_INVALID → INFRASTRUCTURE_INVALID
DEPENDENCY_SATURATED → DEPENDENCY_SATURATED
```

因此：③ 内部评价五类；② 候选轮协议保留六类。`DEPENDENCY_SATURATED` 不能丢失或强行并入 INVALID。

### 单目标和多目标

单目标：

1. 对候选与 baseline 做 BCa Bootstrap；
2. Alpha Spending；
3. 阈值判断；
4. BH 校正；
5. 输出一个改善率和一个分类。

多目标：

1. 每个指标独立计算 BCa CI、方向和阈值；
2. 同组同指标做 BH；
3. 任一硬约束违反，直接 INVALID；
4. 计算每个指标改善；
5. 生成 Pareto 前沿；
6. 按约束后的偏好排序。

接口：

```go
type Evaluator interface {
    EvaluateSingle(ctx context.Context, in SingleObjectiveInput) (CandidateEvaluation, error)
    EvaluateMulti(ctx context.Context, in MultiObjectiveInput) (CandidateEvaluation, error)
}
```

必须复用：

- `internal/optimizer/statistical_engine.go`
- BCa Bootstrap；
- Alpha Spending；
- Benjamini-Hochberg。

节点 11 的“排除”含义：

```text
INVALID
INFRASTRUCTURE_INVALID
DEPENDENCY_SATURATED
INCONCLUSIVE
```

全部从“有效比较集合”中排除，不参与：

- BH 校正；
- Pareto；
- 改善率排序；
- 证实/证伪结论。

但必须保留在审计和结果计数中。

---

## 9. 双重收益

必须同时计算：

```go
type Improvement struct {
    AgainstCurrentBest  map[string]float64
    AgainstOriginalBase map[string]float64
}
```

原因：

- 相对当前最优：回答“这轮是否继续推进”；
- 相对原始基线：回答“整个进化过程是否真正有累计收益”。

符号不同的处理：

```text
相对当前最优改善
相对原始基线退化
    → 不得 ACCEPT
    → 分类最多为 INCONCLUSIVE；若原始基线不退化是硬规则，则 REGRESSION/INVALID
```

根据 §7.2“相对原始基线不退化”是可信结论必要条件，因此执行规则为：

```text
current_best 显著改善 &&
original_baseline 不显著退化
    → IMPROVED / ACCEPTED

current_best 显著改善 &&
original_baseline 显著退化
    → REGRESSION，不接受
```

---

## 10. Pareto 与偏好排序

Pareto 使用标准非支配排序：

```go
func ComputeParetoFront(
    evaluations []CandidateEvaluation,
    objectives []ObjectiveSpec,
) ParetoResult
```

候选 A 支配候选 B，当且仅当：

```text
A 在所有目标上不差于 B
且至少一个目标严格优于 B
```

先做硬约束过滤：

```text
硬约束违反候选：
    不进入有效评价集合
    不进入 Pareto
    分类 INVALID
```

偏好排序只作用于：

```text
有效候选
∩
硬约束通过
∩
统计上可比较
```

```go
type Recommendation struct {
    CandidateID string
    Reason      string
    NeedsApproval bool
}
```

排序结果用于：

- 选择本轮推荐候选；
- 更新 ② 的搜索模型；
- 提交 ①-B 的全局最优入口；
- 生成审计报告。

排序不能覆盖硬约束，也不能把未显著改善的候选排成 ACCEPTED。

---

## 11. 人工决策

人工决策触发条件：

```text
1. 多个 Pareto 候选无法由偏好策略唯一选择；
2. 候选涉及 SOURCE 或 ARTIFACT 变更；
3. 统计证据达到改善阈值但存在业务风险；
4. 当前最优与原始基线结论冲突；
5. 约束后排序出现并列；
6. 需要人工确认发布/激活；
7. ContractApproval 要求人工批准。
```

③ 输出：

```go
type DecisionState string

const (
    AutoRecommended DecisionState = "AUTO_RECOMMENDED"
    ManualPending   DecisionState = "MANUAL_PENDING"
    AutoRejected    DecisionState = "AUTO_REJECTED"
)
```

与 ①-A 节点 22 的关系：

- ①-A 节点 22：冻结契约前的人工确认；
- ③ 节点 18：候选评价后的推荐/发布决策；
- 两者不是同一个审批；
- ③ 不得修改已冻结契约；
- ③ 的人工审批结果只能由 ①-B / 审批服务写入全局最优。

---

## 12. 持久化

至少需要以下表或等价不可变记录：

```text
candidate_rounds
candidates
candidate_lineage
candidate_materializations
candidate_preflights
experiments
experiment_metrics
experiment_evidence
candidate_evaluations
pareto_memberships
recommendations
round_events
```

关键唯一约束：

```sql
UNIQUE(run_id, group_id, round_id)
UNIQUE(candidate_id)
UNIQUE(candidate_hash, contract_hash, env_fingerprint, dataset_version)
UNIQUE(experiment_id)
UNIQUE(evaluation_id)
```

不可变保证：

1. 候选创建后禁止 UPDATE 变更内容；
2. 实验结果禁止 UPDATE；
3. 评价禁止覆盖；
4. 修正只能追加新版本并关联 `supersedes_id`；
5. 通过数据库 trigger 拒绝修改冻结字段；
6. 使用 append-only repository；
7. 每条记录保存 canonical JSON hash；
8. 事件序列号使用现有 advisory-lock sequence。

接口：

```go
type CandidateRepository interface {
    AppendCandidate(ctx context.Context, c CandidateRecord) error
    AppendExperiment(ctx context.Context, e ExperimentRecord) error
    AppendEvaluation(ctx context.Context, e CandidateEvaluation) error
    LoadRound(ctx context.Context, roundID string) (CandidateRoundOutput, error)
}
```

---

## 13. PR 拆分

建议拆成 8 个 PR。

### PR③-1：候选身份与变更冻结

实现：

```go
CandidateIdentity
CandidateRecord
ComputeCandidateHash
ValidateCandidateLineage
```

验收：

- 同内容 hash 稳定；
- retry 不产生新的 logical ID；
- 父子链非法时拒绝；
- 冻结后变更失败。

### PR③-2：候选物化

实现：

```go
Materializer
MaterializedCandidate
```

验收：

- 五种 CandidateChange 均有实际物化路径；
- 物化只写隔离 Workspace；
- patch 失败为 INVALID；
- 临时基础设施错误可产生 retry。

### PR③-3：硬约束与依赖预筛

实现：

```go
PreflightCandidate
ParameterDependency
PreflightResult
```

验收：

- 硬约束违反不得调度；
- 参数越界不得调度；
- 预筛 INVALID 不消耗实验尝试预算；
- 预筛失败进入审计。

### PR③-4：去重与缓存

实现：

```go
CandidateDeduplicator
ExperimentCache
```

验收：

- 同批重复候选只保留一个；
- 跨组相同 `candidate_hash` 被识别；
- 四元组任一字段变化不得命中；
- 缓存命中不消耗预算；
- 不完整四元组不得命中。

### PR③-5：候选/实验/重试预算

实现：

```go
AllocateCandidateExecutionBudget
ReserveAttempt
ReserveRetry
ReleaseUnused
```

验收：

- 预占失败不创建实验；
- retry 不消耗首次候选额度；
- 重试耗尽后不再生成 retry；
- 组池和任务池均不能被越权消耗。

### PR③-6：④ 调度适配器

实现：

```go
ExperimentDispatcher
ExperimentRequest
ExperimentResult
```

验收：

- ③ 不直接调用 Adapter 内部执行；
- 所有执行均经过 Worker/Sandbox；
- 节点 9/10 能异步收集；
- ④ 结果包含四个一致性字段；
- 回滚失败升级 `BLOCKED_ROLLBACK_FAILURE`。

### PR③-7：统计评价、收益、Pareto

实现：

```go
EvaluateSingle
EvaluateMulti
ComputeImprovement
ComputeParetoFront
RankConstrained
```

验收：

- INVALID/BLOCKED/INCONCLUSIVE 不进入统计集合；
- 使用 BCa、Alpha Spending、BH；
- current/original 两种收益均生成；
- 硬约束违反候选不进 Pareto；
- 多目标 Pareto 结果稳定可复现。

### PR③-8：不可变持久化与 ② 回传

实现：

```go
CandidateRoundOutput
CandidateRepository
Recommendation
```

验收：

- 候选、实验、评价不可更新；
- 重复 Append 被拒绝；
- 完整 round 可恢复；
- ② 收到六类 `CandidateRoundStatus`；
- 失败实验不会被误判为 REGRESSION；
- 回传后可以驱动已有 `ReceiveCandidateRound`。

---

## 14. ③ 必须补齐的遗漏项

以下内容若不在③完成，④或②会返工：

1. `candidate_id` 与 `candidate_hash` 分离；
2. retry 父子链和逻辑候选 ID；
3. 物化 manifest；
4. 候选内容冻结；
5. 四元组缓存键；
6. candidate hash 与 contract/env/dataset 的职责分离；
7. 预筛失败与实验失败的分类边界；
8. 缓存命中结果转为可评价实验结果；
9. 候选预算、attempt 预算、retry 预算分账；
10. ④ 的异步调度接口；
11. 实验结果必须携带 contract/hash/env/dataset 一致性证据；
12. 回滚验证失败必须阻断结论；
13. 有效比较集合过滤；
14. 五类内部评价到②六类状态的映射；
15. current-best 与 original-baseline 双收益；
16. 多目标 Pareto 及硬约束前置过滤；
17. 推荐与人工待定状态；
18. 不可变候选/实验/评价存储；
19. round 级恢复和幂等；
20. `CandidateRoundResult` 只能作为摘要，不能承载完整证据。

最终边界可以固定为：

```text
②：决定试什么、试多少候选
③：决定候选如何冻结、调度、比较、评价
④：决定一次实验如何安全执行并产生事实结果
①-B：决定全局最优、跨组预算和任务终态
```


tokens used
32,985
以下结论以 `docs/design/evolution-core-flow-design.md §5–§9` 和现有 ② 类型为准。③ 是“候选编排与评价层”，不是实验执行层。

## 1. ③ 边界

### 输入契约

```go
type CandidateRoundInput struct {
    RunID       string
    GroupID     string
    RoundID     string
    Entry       EvolutionEntry
    SearchPlan  SearchPlan
    GroupBudget *BudgetPool
    Evidence    EvidenceStateSnapshot
    Constraints []OptimizationConstraint
}
```

必须满足：

```go
func (in CandidateRoundInput) Validate() error
```

校验：

- `Entry.ContractHash != ""`
- `Entry.Baseline != nil`
- `Entry.WorkPoint` 有效
- `SearchPlan.MaxCandidates > 0`
- `GroupBudget != nil`
- `GroupBudget` 必须是组级子池
- 所有 `ParameterNames` 均来自 `Entry.ValidatedParameters`
- `contract_hash`、`env_fingerprint`、`dataset_version` 完整

### 输出契约

`CandidateRoundResult` 不够。③ 至少输出：

```go
type CandidateRoundOutput struct {
    RoundResult   CandidateRoundResult
    Candidates    []CandidateRecord
    Experiments   []ExperimentRecord
    Evaluations   []CandidateEvaluation
    Pareto        ParetoResult
    Recommendation Recommendation
    Evidence      RoundEvidence
}
```

其中：

```go
type CandidateRoundResult struct {
    RunID      string
    GroupID    string
    RoundID    string
    Candidates []CandidateRoundCandidate
}
```

`CandidateRoundResult` 是回传给 ② 的控制摘要；完整候选、实验、评价、证据必须分别持久化。

### ③ 与 ④

节点 9、10 属于 ③ 的编排职责，但实际执行属于 ④：

```go
type ExperimentDispatcher interface {
    Submit(ctx context.Context, req ExperimentRequest) (ExperimentHandle, error)
    Collect(ctx context.Context, handle ExperimentHandle) (ExperimentResult, error)
}
```

③：

1. 生成候选；
2. 分配预算；
3. 调用 ④；
4. 等待/收集 ④ 结果；
5. 评价与分类。

④：

1. 物化；
2. 构建/部署/运行；
3. 正确性检查；
4. 回滚；
5. 产生不可变 `ExperimentResult`。

③ 内部按“批次状态机”运行，不是简单逐候选同步循环：

```text
生成整批 → 冻结整批 → 预筛整批 → 去重整批
→ 预算分配 → 并发调度 → 收集结果
→ 统计评价 → Pareto → 回传
```

候选可并发执行，但每个候选内部的重复实验和重试由 ④ 串行或受控调度。

---

## 2. 候选身份与父子关系

`C1 → C1-R1 → C1-R2` 明确表示：

- `C1`：逻辑候选；
- `C1-R1`：C1 的第一个可修复失败重试版本；
- `C1-R2`：C1 的第二个重试版本；
- 不是新的优化候选；
- 不产生新的逻辑候选预算；
- 消耗实验/重试预算。

类型：

```go
type CandidateIdentity struct {
    CandidateID string
    LogicalID   string
    ParentID    string
    RootID      string
    RetryNo     int
    Kind        CandidateIdentityKind
}

type CandidateIdentityKind string

const (
    LogicalCandidate CandidateIdentityKind = "LOGICAL"
    RetryCandidate   CandidateIdentityKind = "RETRY"
)
```

生成函数：

```go
func NewCandidateIdentity(roundID string, ordinal int) CandidateIdentity
func NewRetryIdentity(parent CandidateIdentity, retryNo int) (CandidateIdentity, error)
func ValidateCandidateLineage(c CandidateIdentity, parent *CandidateIdentity) error
```

规则：

```text
C1:
  LogicalID=C1, RootID=C1, ParentID="", RetryNo=0

C1-R1:
  LogicalID=C1, RootID=C1, ParentID=C1, RetryNo=1

C1-R2:
  LogicalID=C1, RootID=C1, ParentID=C1-R1, RetryNo=2
```

`candidate_id` 是运行身份；`candidate_hash` 是变更内容身份。两者不能混用：

```text
candidate_id  = 唯一实例 ID，允许同一逻辑候选有多个 retry
candidate_hash = 内容哈希，同一内容跨运行可相同
```

父子关系落库时必须有外键或应用层强校验：

```sql
UNIQUE(candidate_id)
FOREIGN KEY(parent_id) REFERENCES candidates(candidate_id)
CHECK(retry_no = 0 OR parent_id IS NOT NULL)
```

---

## 3. 物化

物化不是“直接改当前程序”，而是把候选变更应用到隔离 Workspace，形成可执行快照。

```go
type MaterializeRequest struct {
    CandidateID string
    WorkspaceID string
    BaseRef     string
    Change      CandidateChange
}

type MaterializedCandidate struct {
    CandidateID string
    WorkspaceID string
    SourceRef   string
    ArtifactRef string
    DiffHash    string
    ManifestHash string
}
```

各类型行为：

| 类型 | 物化动作 |
|---|---|
| PARAMETER | 在候选 Workspace 生成参数快照/配置覆盖 |
| CONFIG | 修改配置文件或调用配置 API，记录 diff |
| RUNTIME | 生成运行时参数清单，不直接污染宿主 |
| SOURCE | 在隔离 worktree 应用 patch，再调用 ④ 构建 |
| ARTIFACT | 校验制品 ref/hash，复制或拉取到隔离区 |

接口：

```go
type Materializer interface {
    Materialize(ctx context.Context, req MaterializeRequest) (MaterializedCandidate, error)
}
```

失败分类：

```text
输入不合法、能力不支持、patch 无法应用、参数依赖冲突
    → INVALID，不可重试

网络、Worker、存储、构建工具临时故障
    → INFRASTRUCTURE_INVALID，可由④生成 retry

运行时执行失败
    → 由④根据错误码判断是否可重试
```

Workspace 关系：

```text
Entry.Workspace = 根工作区
Candidate Workspace = 根工作区下的不可变候选子目录
Retry Workspace   = 候选子目录下的 retry 隔离目录
```

禁止直接修改 `Entry.Workspace` 的当前接受版本。

---

## 4. `candidate_hash`

`CandidateChange.Fingerprint()` 不够。它是语义指纹输入，不是最终 hash。

```go
type CandidateFingerprintInput struct {
    Change        CandidateChange
    ParentLogicalID string
    MaterializedManifestHash string
}
```

最终函数：

```go
func ComputeCandidateHash(in CandidateFingerprintInput) (string, error)
```

包含：

- 变更类型；
- 参数名和规范化后的新值；
- 配置 key/value；
- runtime knob/value；
- 源码文件路径和 patch；
- 制品 ref/hash；
- 物化 manifest hash；
- 多文件变更的稳定排序；
- schema version。

不包含：

- `contract_hash`
- `env_fingerprint`
- `dataset_version`
- `candidate_id`
- `retry_no`
- 时间戳
- Worker ID

原因：candidate_hash 表示“候选内容”，不是“实验条件”。

四元组继续使用已有实现：

```go
optimizer.QuadHash{
    CandidateHash,
    ContractHash,
    EnvFingerprint,
    DatasetVersion,
}
```

关系：

```text
CandidateChange.Fingerprint()
    → 稳定语义表示，用于候选去重

ComputeCandidateHash()
    → 候选完整内容哈希

optimizer.QuadHash
    → 实验缓存条件键
```

这三者职责不同，不重复。

测试断言：

```go
same change => same candidate_hash
different new value => different candidate_hash
different contract/env/dataset => same candidate_hash, different QuadHash
```

---

## 5. 硬约束与参数依赖

硬约束来自 ②：

```go
OptimizationConstraint{Hard: true}
```

节点 5 执行两类检查：

```go
type PreflightResult struct {
    Valid       bool
    Violations  []ConstraintViolation
    DependencyErrors []DependencyError
}
```

```go
func PreflightCandidate(
    candidate CandidateChange,
    params []ValidatedParameter,
    constraints []OptimizationConstraint,
) PreflightResult
```

参数依赖包括：

- min ≤ max；
- 参数必须存在；
- 类型匹配；
- 枚举值合法；
- 数值范围合法；
- 参数间互斥；
- 参数间依赖；
- capability 允许该变更；
- 源码 patch 路径合法；
- artifact hash/ref 完整。

依赖规则必须来自冻结契约，不允许 ③ 自行推断：

```go
type ParameterDependency struct {
    ID       string
    Inputs   []string
    Operator DependencyOperator
    Expr     string
}
```

预筛失败：

- 记为 `INVALID`；
- 写入候选审计；
- 不进入实验调度；
- 不消耗实验尝试预算；
- 已预占的候选逻辑预算必须释放或记账为候选生成成本；
- 不计入失败假设计数。

---

## 6. 去重与缓存

去重分两级：

```text
候选内容去重：当前任务内，跨组、跨轮、跨 retry
实验缓存查询：四元组全局可见范围内
```

候选去重 key：

```text
candidate_hash
```

缓存 key：

```text
optimizer.QuadHash{
    candidate_hash,
    contract_hash,
    env_fingerprint,
    dataset_version,
}
```

已有 `agent/experiment_memo.go` 是运行内记忆；`optimizer.QuadHash` 是严格实验条件键。不要重写。

缓存命中处理：

```text
命中可信缓存
    → 不消耗实验预算
    → 生成 CachedExperimentResult
    → 进入候选评价
    → 不标记 SKIPPED

候选重复但无缓存
    → 不调度第二次
    → 记录 DUPLICATE
    → 不进入结果集合
```

建议增加显式来源：

```go
type ExperimentResultSource string

const (
    Executed ExperimentResultSource = "EXECUTED"
    Cached   ExperimentResultSource = "CACHED"
)
```

缓存命中的结果必须满足：

- 原始实验完整有效；
- 四元组完全一致；
- metric set hash 一致；
- 统计证据完整；
- 回滚验证成功；
- 未被撤销或标记过期。

否则视为未命中，重新执行。

---

## 7. 预算

② 的 `AllocateHypothesisBudget` 只生成候选逻辑子池，不替代 ③ 的实验预算分配。

③ 负责：

```go
func AllocateCandidateExecutionBudget(
    groupPool *BudgetPool,
    req CandidateBudgetRequest,
) (*CandidateExecutionBudget, error)
```

其中：

```go
type CandidateExecutionBudget struct {
    CandidatePool *BudgetPool
    AttemptPool   *BudgetPool
    RetryPool     *BudgetPool
    RepeatLimit   int
    RetryLimit    int
}
```

重复实验和重试不是同一个概念：

```text
重复实验：同一候选、同一版本、增加样本量；消耗 attempt budget
重试实验：修复可恢复故障后生成 C1-R1；消耗 retry budget + attempt budget
```

重试不消耗“首次实验额度”，但消耗实验尝试级和重试级预算。

候选预算耗尽且仍为 `INCONCLUSIVE`：

```text
候选状态 = INCONCLUSIVE
不计失败
不生成 retry
回传 ②
组预算耗尽 → 组 INCONCLUSIVE
组预算未耗尽 → 允许下一轮候选
```

---

## 8. 统计评价与分类

### 最终五类

设计 §7.3 的“评价分类”应定义为：

```go
type EvaluationClass string

const (
    EvaluationImproved              EvaluationClass = "IMPROVED"
    EvaluationRegression            EvaluationClass = "REGRESSION"
    EvaluationInconclusive          EvaluationClass = "INCONCLUSIVE"
    EvaluationInvalid               EvaluationClass = "INVALID"
    EvaluationInfrastructureInvalid EvaluationClass = "INFRASTRUCTURE_INVALID"
)
```

但回传 ② 时映射为已有六类：

```text
IMPROVED → ACCEPTED
REGRESSION → REGRESSION
INCONCLUSIVE → INCONCLUSIVE
INVALID → INVALID
INFRASTRUCTURE_INVALID → INFRASTRUCTURE_INVALID
DEPENDENCY_SATURATED → DEPENDENCY_SATURATED
```

因此：③ 内部评价五类；② 候选轮协议保留六类。`DEPENDENCY_SATURATED` 不能丢失或强行并入 INVALID。

### 单目标和多目标

单目标：

1. 对候选与 baseline 做 BCa Bootstrap；
2. Alpha Spending；
3. 阈值判断；
4. BH 校正；
5. 输出一个改善率和一个分类。

多目标：

1. 每个指标独立计算 BCa CI、方向和阈值；
2. 同组同指标做 BH；
3. 任一硬约束违反，直接 INVALID；
4. 计算每个指标改善；
5. 生成 Pareto 前沿；
6. 按约束后的偏好排序。

接口：

```go
type Evaluator interface {
    EvaluateSingle(ctx context.Context, in SingleObjectiveInput) (CandidateEvaluation, error)
    EvaluateMulti(ctx context.Context, in MultiObjectiveInput) (CandidateEvaluation, error)
}
```

必须复用：

- `internal/optimizer/statistical_engine.go`
- BCa Bootstrap；
- Alpha Spending；
- Benjamini-Hochberg。

节点 11 的“排除”含义：

```text
INVALID
INFRASTRUCTURE_INVALID
DEPENDENCY_SATURATED
INCONCLUSIVE
```

全部从“有效比较集合”中排除，不参与：

- BH 校正；
- Pareto；
- 改善率排序；
- 证实/证伪结论。

但必须保留在审计和结果计数中。

---

## 9. 双重收益

必须同时计算：

```go
type Improvement struct {
    AgainstCurrentBest  map[string]float64
    AgainstOriginalBase map[string]float64
}
```

原因：

- 相对当前最优：回答“这轮是否继续推进”；
- 相对原始基线：回答“整个进化过程是否真正有累计收益”。

符号不同的处理：

```text
相对当前最优改善
相对原始基线退化
    → 不得 ACCEPT
    → 分类最多为 INCONCLUSIVE；若原始基线不退化是硬规则，则 REGRESSION/INVALID
```

根据 §7.2“相对原始基线不退化”是可信结论必要条件，因此执行规则为：

```text
current_best 显著改善 &&
original_baseline 不显著退化
    → IMPROVED / ACCEPTED

current_best 显著改善 &&
original_baseline 显著退化
    → REGRESSION，不接受
```

---

## 10. Pareto 与偏好排序

Pareto 使用标准非支配排序：

```go
func ComputeParetoFront(
    evaluations []CandidateEvaluation,
    objectives []ObjectiveSpec,
) ParetoResult
```

候选 A 支配候选 B，当且仅当：

```text
A 在所有目标上不差于 B
且至少一个目标严格优于 B
```

先做硬约束过滤：

```text
硬约束违反候选：
    不进入有效评价集合
    不进入 Pareto
    分类 INVALID
```

偏好排序只作用于：

```text
有效候选
∩
硬约束通过
∩
统计上可比较
```

```go
type Recommendation struct {
    CandidateID string
    Reason      string
    NeedsApproval bool
}
```

排序结果用于：

- 选择本轮推荐候选；
- 更新 ② 的搜索模型；
- 提交 ①-B 的全局最优入口；
- 生成审计报告。

排序不能覆盖硬约束，也不能把未显著改善的候选排成 ACCEPTED。

---

## 11. 人工决策

人工决策触发条件：

```text
1. 多个 Pareto 候选无法由偏好策略唯一选择；
2. 候选涉及 SOURCE 或 ARTIFACT 变更；
3. 统计证据达到改善阈值但存在业务风险；
4. 当前最优与原始基线结论冲突；
5. 约束后排序出现并列；
6. 需要人工确认发布/激活；
7. ContractApproval 要求人工批准。
```

③ 输出：

```go
type DecisionState string

const (
    AutoRecommended DecisionState = "AUTO_RECOMMENDED"
    ManualPending   DecisionState = "MANUAL_PENDING"
    AutoRejected    DecisionState = "AUTO_REJECTED"
)
```

与 ①-A 节点 22 的关系：

- ①-A 节点 22：冻结契约前的人工确认；
- ③ 节点 18：候选评价后的推荐/发布决策；
- 两者不是同一个审批；
- ③ 不得修改已冻结契约；
- ③ 的人工审批结果只能由 ①-B / 审批服务写入全局最优。

---

## 12. 持久化

至少需要以下表或等价不可变记录：

```text
candidate_rounds
candidates
candidate_lineage
candidate_materializations
candidate_preflights
experiments
experiment_metrics
experiment_evidence
candidate_evaluations
pareto_memberships
recommendations
round_events
```

关键唯一约束：

```sql
UNIQUE(run_id, group_id, round_id)
UNIQUE(candidate_id)
UNIQUE(candidate_hash, contract_hash, env_fingerprint, dataset_version)
UNIQUE(experiment_id)
UNIQUE(evaluation_id)
```

不可变保证：

1. 候选创建后禁止 UPDATE 变更内容；
2. 实验结果禁止 UPDATE；
3. 评价禁止覆盖；
4. 修正只能追加新版本并关联 `supersedes_id`；
5. 通过数据库 trigger 拒绝修改冻结字段；
6. 使用 append-only repository；
7. 每条记录保存 canonical JSON hash；
8. 事件序列号使用现有 advisory-lock sequence。

接口：

```go
type CandidateRepository interface {
    AppendCandidate(ctx context.Context, c CandidateRecord) error
    AppendExperiment(ctx context.Context, e ExperimentRecord) error
    AppendEvaluation(ctx context.Context, e CandidateEvaluation) error
    LoadRound(ctx context.Context, roundID string) (CandidateRoundOutput, error)
}
```

---

## 13. PR 拆分

建议拆成 8 个 PR。

### PR③-1：候选身份与变更冻结

实现：

```go
CandidateIdentity
CandidateRecord
ComputeCandidateHash
ValidateCandidateLineage
```

验收：

- 同内容 hash 稳定；
- retry 不产生新的 logical ID；
- 父子链非法时拒绝；
- 冻结后变更失败。

### PR③-2：候选物化

实现：

```go
Materializer
MaterializedCandidate
```

验收：

- 五种 CandidateChange 均有实际物化路径；
- 物化只写隔离 Workspace；
- patch 失败为 INVALID；
- 临时基础设施错误可产生 retry。

### PR③-3：硬约束与依赖预筛

实现：

```go
PreflightCandidate
ParameterDependency
PreflightResult
```

验收：

- 硬约束违反不得调度；
- 参数越界不得调度；
- 预筛 INVALID 不消耗实验尝试预算；
- 预筛失败进入审计。

### PR③-4：去重与缓存

实现：

```go
CandidateDeduplicator
ExperimentCache
```

验收：

- 同批重复候选只保留一个；
- 跨组相同 `candidate_hash` 被识别；
- 四元组任一字段变化不得命中；
- 缓存命中不消耗预算；
- 不完整四元组不得命中。

### PR③-5：候选/实验/重试预算

实现：

```go
AllocateCandidateExecutionBudget
ReserveAttempt
ReserveRetry
ReleaseUnused
```

验收：

- 预占失败不创建实验；
- retry 不消耗首次候选额度；
- 重试耗尽后不再生成 retry；
- 组池和任务池均不能被越权消耗。

### PR③-6：④ 调度适配器

实现：

```go
ExperimentDispatcher
ExperimentRequest
ExperimentResult
```

验收：

- ③ 不直接调用 Adapter 内部执行；
- 所有执行均经过 Worker/Sandbox；
- 节点 9/10 能异步收集；
- ④ 结果包含四个一致性字段；
- 回滚失败升级 `BLOCKED_ROLLBACK_FAILURE`。

### PR③-7：统计评价、收益、Pareto

实现：

```go
EvaluateSingle
EvaluateMulti
ComputeImprovement
ComputeParetoFront
RankConstrained
```

验收：

- INVALID/BLOCKED/INCONCLUSIVE 不进入统计集合；
- 使用 BCa、Alpha Spending、BH；
- current/original 两种收益均生成；
- 硬约束违反候选不进 Pareto；
- 多目标 Pareto 结果稳定可复现。

### PR③-8：不可变持久化与 ② 回传

实现：

```go
CandidateRoundOutput
CandidateRepository
Recommendation
```

验收：

- 候选、实验、评价不可更新；
- 重复 Append 被拒绝；
- 完整 round 可恢复；
- ② 收到六类 `CandidateRoundStatus`；
- 失败实验不会被误判为 REGRESSION；
- 回传后可以驱动已有 `ReceiveCandidateRound`。

---

## 14. ③ 必须补齐的遗漏项

以下内容若不在③完成，④或②会返工：

1. `candidate_id` 与 `candidate_hash` 分离；
2. retry 父子链和逻辑候选 ID；
3. 物化 manifest；
4. 候选内容冻结；
5. 四元组缓存键；
6. candidate hash 与 contract/env/dataset 的职责分离；
7. 预筛失败与实验失败的分类边界；
8. 缓存命中结果转为可评价实验结果；
9. 候选预算、attempt 预算、retry 预算分账；
10. ④ 的异步调度接口；
11. 实验结果必须携带 contract/hash/env/dataset 一致性证据；
12. 回滚验证失败必须阻断结论；
13. 有效比较集合过滤；
14. 五类内部评价到②六类状态的映射；
15. current-best 与 original-baseline 双收益；
16. 多目标 Pareto 及硬约束前置过滤；
17. 推荐与人工待定状态；
18. 不可变候选/实验/评价存储；
19. round 级恢复和幂等；
20. `CandidateRoundResult` 只能作为摘要，不能承载完整证据。

最终边界可以固定为：

```text
②：决定试什么、试多少候选
③：决定候选如何冻结、调度、比较、评价
④：决定一次实验如何安全执行并产生事实结果
①-B：决定全局最优、跨组预算和任务终态
```


