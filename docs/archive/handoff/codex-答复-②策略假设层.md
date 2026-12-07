> 状态：ARCHIVED_MIXED —— 原始 transcript，不得作为实现依据。
>
> 有效规格已抽取到：
> - `docs/design/optimization/strategy-hypothesis-layer.md` — ② 策略/假设层 14 节点（取自本文件 `:1599-2368`）
> - `docs/design/evolution-core-flow-design.md` — 四层嵌套主流程（本文件 `:151-1592` 内嵌 §0-§10 副本）
>
> 本文件 `:2372` 起是有效答复的**完整重复副本**，`tokens used` 之后的文本不构成额外信息。

---

2026-12-05T08:22:29.916116Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
2026-12-05T08:22:29.974054Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
OpenAI Codex v0.165.0
--------
workdir: /Users/zmb/study/RSIPlateform
model: gpt-5.6-luna
provider: openai
approval: never
sandbox: danger-full-access
reasoning effort: low
reasoning summaries: none
session id: 01a2454c-19b4-7492-b220-42a3ebefacf8
--------
user
# 上下文

RSI 平台（Go + PostgreSQL + Gin），通用程序自进化平台。设计文档 `docs/design/evolution-core-flow-design.md`。

## 已完成：①-A（24 节点）+ ①-B（8 个 PR），main = d6b94ff

### ①-A 接入与契约生命周期
- 接入 1-5：register_program / register_environment（env_fingerprint）/ bind_agent / fill_dependency / create_workspace
- 发现 6-11：build / lifecycle / parameters（三态：DECLARED→OBSERVED→VALIDATED，只有 VALIDATED 进搜索空间）/ dependency（含拓扑）/ tests / rollback（五道门禁）
- 验证 12-20：build / activate / start / ready / params（VALIDATED 唯一产地，四道闸门）/ tests（含零用例陷阱）/ correctness（≥5 次 pairwise）/ dep capacity（WorkPoint）/ rollback（回滚+恢复+清理分离）
- 冻结 21-24：verify_hash（四类 hash）/ freeze_contract（人工审批+不可变）/ collect_baseline（漂移 max(|median|,1)）/ enter_evolution

### ①-B 程序进化控制入口
- 6 个控制节点：INIT_OR_RESUME / PREFLIGHT / ALLOCATE_BUDGET / DISPATCH_HYPOTHESIS / CONSUME_GROUP_DECISION / FINALIZE
- 五级预算：任务级 → 假设组级 → 候选逻辑级 → 实验尝试级 → 重试级（BudgetPool，Snapshot/Restore/Frozen）
- 组级协议：`HypothesisGroupResult{GroupID, Decision(CONFIRMED/REJECTED/INCONCLUSIVE/VOID), CandidateCount, CompletedCount, AcceptedCount, RegressionCount, InconclusiveCount, BestCandidateID, ParetoCandidateIDs, ContinuationRequest}`
- `DecideGroup`：由统计数字推导结论；`ResolveGroupContinuation`：判定任务是否继续
- 状态机接入 statemachine.Machine（INIT/RUNNING/PAUSED/COMPLETED/BLOCKED/CANCELLED）
- 持久化：evolution_events（event_seq + advisory lock）、evolution_group_applications
- `EvolutionEntry`（节点 24 产出）：`{EntryID, ContractID, ContractHash, Baseline, Dataset, ValidatedParameters []SearchableParameter, WorkPoint, BudgetPolicy, RollbackReady}`

### 关键既有组件
- `internal/optimizer/statistical_engine.go`：BCa Bootstrap、AlphaSpending、Benjamini-Hochberg
- `internal/optimizer/quad_hash.go`：四元组指纹
- `internal/agent/experiment_memo.go`：四元组记忆
- `internal/meta/`：策略版本化 + 晋级/回滚
- `internal/adapter/capability_profile.go`：9 个分级能力位

## 设计文档对 ② 的全部约束（§4）

14 节点：
1 汇总当前最优/Pareto 集/历史证据 · 2 分析瓶颈和可优化空间 · 3 生成一个或多个候选假设 · 4 记录证据/机制/预期方向/风险 · 5 执行风险约束可证伪校验（含 NEEDS_USER_INPUT 出口）· 6 确定变更类型（参数/配置/运行时/源码/制品）· 7 生成候选搜索计划 · 8 选择探索与利用策略 · 9 设置组级预算/停止条件/失败计数 · 10 接收候选轮结果并更新搜索模型 · 11 执行组级决策 · 12 更新当前最优或 Pareto 集 · 13 记录假设状态 · 14 判断是否生成下一组假设或终止任务

§4.1 组级决策规则：
- 当前最优**只能由 Evaluator 根据可信结果更新**
- 退步组**不得覆盖**当前最优，但**必须保留为历史证据**（不得删除）
- 环境无效不计入假设失败计数
- 维护五个概念不混用：原始基线 / 当前接受版本 / 历史最佳 / 本组最佳 / 本轮 Pareto 前沿

§4.2 假设终态：ACCEPTED / REJECTED / INCONCLUSIVE / VOID

§7.4 证实/证伪：
- 证实：至少一个候选 ACCEPTED
- 证伪：所有候选完成实验且均为 REGRESSION（实验有效），且候选预算用尽
- 未决：出现 INCONCLUSIVE 或预算未用尽
- VOID：出现 INFRASTRUCTURE_INVALID/DEPENDENCY_SATURATED 且无法排除

§7.6 基线漂移：每 N = ceil(总候选预算/10)（1~20）个候选重测一次基线

# 我的问题（逐条明确回答，不要泛泛而谈）

## 1. ② 的边界与 ①-B 的接口

①-B 已定义 `DISPATCH_HYPOTHESIS` → ②，「② 判定这一组假设结束了、结果是什么」。请明确：

- ② 的输入契约是什么？（`EvolutionEntry` + 组号 + 组级预算池 + 上组结果？）
- ② 的输出契约是什么？（`HypothesisGroupResult`？还是更多？）
- ② 的 14 个节点在一个「组」内是一次性顺序执行，还是也有循环？（节点 10「接收候选轮结果」意味着 ② 在组内要等 ③ 的多轮结果）

## 2. 节点 2「分析瓶颈和可优化空间」怎么做

这是整个 ② 最模糊、也最影响调优效果的节点。

- 「瓶颈」怎么发现？profiling？日志？静态分析？还是只能靠历史实验数据推断？
- 没有 profiling 数据时怎么办？（很多程序接不进来 profiling）
- 「可优化空间」如何量化？如果判断「没有优化空间」，应该直接终止任务吗？
- 这一步与 ①-A 节点 9「发现外部依赖拓扑和数据流」的产物如何衔接？

## 3. 节点 3「生成候选假设」的通用性

平台铁律是「不带任何特性」（不硬编码技术名、不假定程序类型/优化维度）。

- 假设从哪里来？LLM？规则引擎？历史案例？
- 如果是 LLM，怎么保证生成的假设是「可执行且可证伪」的？
- 如何避免生成「改了但没效果」的假设（这是浪费预算的最大来源）？
- 假设与 `ValidatedParameters` 的关系：是否只能用已验证参数？还是也允许源码级变更？

## 4. 节点 5 的可证伪校验

- 「可证伪」的判定标准是什么？必须能写成「如果 X 指标变化超过 Y，则假设成立」？
- 无法证伪的假设怎么处理？直接拒绝还是标记 NEEDS_USER_INPUT？
- 风险校验：怎么判断一个变更「风险过高」？（比如源码级变更 vs 参数调整）

## 5. 节点 8「探索与利用策略」

- 有哪些具体策略？请给出枚举（如 EXPLOIT_ONLY / EXPLORE_EXPLOIT / PURE_EXPLORE）
- 策略如何选择？依据什么信号？
- 与已有 `internal/meta/` 的策略版本化是什么关系？会不会重复？

## 6. 节点 9「组级预算」与 ①-B 的关系

①-B 的 `ALLOCATE_BUDGET` 已经为组分配了预算池。

- ② 的节点 9 是在①-B 给的池里再细分（给候选逻辑级），还是重新计算？
- 「停止条件」「失败计数」由 ② 设定还是 ①-B？

## 7. 五个概念的数据结构

§4.1 要求维护五个不混用的概念。请给出结构定义：

```
原始基线 / 当前接受版本 / 历史最佳 / 本组最佳 / 本轮 Pareto 前沿
```

- 它们各自存在哪里？`EvolutionRun`？独立结构？
- 「当前接受版本」和「历史最佳」什么时候会不同？（前者是当前线上跑的，后者是历史最优但可能已回滚？）

## 8. 节点 12「更新当前最优」与 ①-B 的 `applyGroupDecision` 重复吗

①-B 的 `applyGroupDecision` 已经在 CONFIRMED 时更新 `BestCandidateID`。

- ② 的节点 12 是重复实现吗？
- 「只能由 Evaluator 更新」这条如何在代码里强制？

## 9. PR 拆分

② 的 14 个节点拆几个 PR？每个边界与可写成 Go 测试的验收断言？

## 10. 遗漏项

按设计文档，② 必须做掉什么，缺了会让 ③（候选管理 20 节点）返工？

---
要求：直接给可执行结论，每条能转成类型定义、函数签名或测试断言。不要写「建议进一步考虑」。

2026-12-05T08:22:35.351448Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
warning: Codex is ignoring 1 unrecognized configuration setting. Check for typos or deprecated settings.
  user (/Users/zmb/.codex/config.toml): `disable_response_storage` is ignored.
warning: Codex is ignoring 1 unrecognized configuration setting. Check for typos or deprecated settings.
  user (/Users/zmb/.codex/config.toml): `disable_response_storage` is ignored.
2026-12-05T08:22:44.413593Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
codex
我先对照 `evolution-core-flow-design.md`、①-B 现有类型/流程和仓库状态，确保回答能落到现有 Go 接口与测试断言，而不是另起一套抽象。
exec
/bin/zsh -lc "sed -n '1,260p' docs/design/evolution-core-flow-design.md && printf '\\n--- files ---\\n' && rg --files internal | sort | head -200 && printf '\\n--- relevant symbols ---\\n' && rg -n \"HypothesisGroupResult|applyGroupDecision|EvolutionEntry|DISPATCH_HYPOTHESIS|BudgetPool|BestCandidateID|Evaluator\" internal" in /Users/zmb/study/RSIPlateform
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
internal/agent/serve_eval.go:18:// optimizer.ServeEvaluator（不变量 C10-3）。本文件只做三件事：
internal/agent/serve_eval.go:116://  1. **必须与参数候选同口径**：serve 模式下走 optimizer.ServeEvaluator。
internal/agent/serve_eval.go:151:	ev := optimizer.ServeEvaluator{
internal/agent/serve_eval.go:155:		// 网络名由它派生（rsi-eval-<前 12 位>），为空则不建网络（见 ServeEvaluator）。
internal/agent/serve_eval.go:177:// 为什么需要分布：Evaluator 的性能退化判定已从「固定 30% 阈值」改为统计显著判定
internal/statemachine/transition_guard_test.go:271:	kinds := []ActorKind{ActorSystem, ActorEvaluator, ActorUser, ActorScheduler}
internal/optimizer/goal.go:26:	// Goal 本来就是**评价契约**（D02 §3.4：所有 Agent 与 Evaluator 必须遵循该契约），
internal/optimizer/goal.go:74:// Validate 校验 Goal 完整性（D02 §3.4：所有 Agent 与 Evaluator 必须遵循该契约）。
internal/model/evolution_group_application.go:32:	// BestCandidateID 是该组给出的最优候选（可能为空）。
internal/model/evolution_group_application.go:33:	BestCandidateID string `gorm:"size:128" json:"best_candidate_id,omitempty"`
internal/statemachine/transition_guard.go:49:	// ActorEvaluator 是评价器（负责更新当前最优）。
internal/statemachine/transition_guard.go:50:	ActorEvaluator ActorKind = "EVALUATOR"
internal/agent/checkpoint.go:143:// 两者的差里混进了「配置变化」这一项，而 Evaluator 会把它当成「优化的收益」。
internal/agent/source_serve_eval_test.go:23:// TestSourceCandidateUsesServeEvaluation 证明 serve 模式下源码候选走 ServeEvaluator。
internal/optimizer/engine_practical_effect_wiring_test.go:13:// 本文件守住「指标声明的实际效应量门槛真的从 Adapter 传到了 Evaluator」这条**接线**。
internal/optimizer/engine_practical_effect_wiring_test.go:141:				"若分类仍是 REGRESSION，说明 Adapter 的阈值声明没有传到 Evaluator —— "+
internal/agent/agent.go:9://   - Evaluator   独立评价（正确性→约束→性能→统计可信度），复用 optimizer.Evaluate
internal/agent/agent.go:66:	// 生命周期不在这里：Start / Stop 由 optimizer.ServeEvaluator 收口（不变量 C10-3）。
internal/agent/agent.go:419:	// 5. 自回归：Optimizer 生成候选 → Experiment 执行 → Evaluator 评价 → 回灌（D02 §6.2）。
internal/agent/agent.go:634:	// 6. Pareto 排序（Evaluator 层）。
internal/agent/agent.go:1359:	// 源码候选评价与参数候选同口径（serve 模式走 ServeEvaluator），但不走分布式分发：
internal/agent/agent_serve_test.go:123:// ★ 必须同时装上假 docker（RSI_DOCKER_BIN）：两侧都是 docker 时 ServeEvaluator 会
internal/agent/agent_serve_test.go:404:// TestAgentServeEvaluationEmitsLifecycleEvents 钉住 ServeEvaluator 的事件出口在 agent 侧**被接线**。
internal/agent/agent_serve_test.go:407:// ServeEvaluator.Emit 回调到达本包事件流，因此「事件流里有没有它」等价于「Emit 有没有接」。
internal/agent/agent_serve_test.go:436:		t.Fatalf("ServeEvaluator 的事件出口未接线（没有任何含 TaskID 的告警），实际事件：%+v", got)
internal/meta/meta.go:27:// 由 replay.ShadowEvaluator.Metrics 基于 ReplayResult 计算。
internal/meta/meta.go:68:// 由 internal/replay.ShadowEvaluator 承担，避免 meta ↔ replay 依赖环。
internal/optimizer/serve_matrix_reuse_real_test.go:25:// 而 Start 的调用方是 `optimizer.ServeEvaluator`——benchmark.RunServe 拿到的是已经
internal/optimizer/serve_matrix_reuse_real_test.go:174:	eval := ServeEvaluator{
internal/replay/evaluator.go:20:// ShadowEvaluator 在回放任务集上对比候选与当前策略的真实结果，替代旧「两组数字非降」判定。
internal/replay/evaluator.go:26:type ShadowEvaluator struct {
internal/replay/evaluator.go:31:// NewShadowEvaluator 创建带默认阈值的影子评估器。
internal/replay/evaluator.go:32:func NewShadowEvaluator() *ShadowEvaluator {
internal/replay/evaluator.go:33:	return &ShadowEvaluator{RegressionTolerance: 0.05, MinReplayTasks: 2}
internal/replay/evaluator.go:37:func (e *ShadowEvaluator) Metrics(results []*ReplayResult) meta.StrategyMetrics {
internal/replay/evaluator.go:65:func (e *ShadowEvaluator) Compare(current, candidate []*ReplayResult) ComparisonResult {
internal/replay/evaluator.go:115:func (e *ShadowEvaluator) EvaluateWithoutBaseline(candidate []*ReplayResult) ComparisonResult {
internal/replay/evaluator.go:138:func (e *ShadowEvaluator) regressionTolerance() float64 {
internal/replay/evaluator.go:145:func (e *ShadowEvaluator) minReplayTasks() int {
internal/controlplane/baseline_entry.go:283:// EvolutionEntry 是交给 ①-B 的完整交接物。
internal/controlplane/baseline_entry.go:287:type EvolutionEntry struct {
internal/controlplane/baseline_entry.go:317:	Entry EvolutionEntry `json:"entry"`
internal/controlplane/baseline_entry.go:394:	entry := EvolutionEntry{
internal/optimizer/engine.go:266:	// ServeEvaluator，因此「网络准备 / Start / 取句柄 / 三态区分 / defer Stop」不会被写第二遍
internal/optimizer/engine.go:268:	ev := ServeEvaluator{
internal/optimizer/serve_evaluator.go:24:// ServeRunner 是「采样怎么做」的 seam（由调用方注入 benchmark 实现）；ServeEvaluator 是
internal/optimizer/serve_evaluator.go:54:// ServeEvaluator 执行「准备网络 → 起目标 → 采样 → 停目标」的完整 serve 评测。
internal/optimizer/serve_evaluator.go:57:type ServeEvaluator struct {
internal/optimizer/serve_evaluator.go:75:func (s *ServeEvaluator) Evaluate(actx *adapter.Context, spec benchmark.ServeRunSpec) ServeOutcome {
internal/optimizer/serve_evaluator.go:152:func (s *ServeEvaluator) prepareNetwork(actx *adapter.Context) {
internal/optimizer/serve_evaluator.go:182:func (s *ServeEvaluator) stop(actx *adapter.Context) {
internal/optimizer/serve_evaluator.go:196:func (s *ServeEvaluator) emit(role, typ, stage, msg string) {
internal/controlplane/group_decision_test.go:22:	res := HypothesisGroupResult{
internal/controlplane/group_decision_test.go:41:	res := HypothesisGroupResult{
internal/controlplane/group_decision_test.go:71:	res := HypothesisGroupResult{
internal/controlplane/group_decision_test.go:91:	res := HypothesisGroupResult{
internal/controlplane/group_decision_test.go:102:	res2 := HypothesisGroupResult{
internal/controlplane/group_decision_test.go:123:	applyGroupDecision(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:131:	applyGroupDecision(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:139:	applyGroupDecision(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:147:	applyGroupDecision(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:161:	run := &EvolutionRun{BestCandidateID: "cand_best"}
internal/controlplane/group_decision_test.go:163:	applyGroupDecision(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:166:		BestCandidateID: "cand_worse", // 退步组给出的「最优」
internal/controlplane/group_decision_test.go:169:	if run.BestCandidateID != "cand_best" {
internal/controlplane/group_decision_test.go:170:		t.Errorf("退步组不应覆盖当前最优（应为 cand_best），实际 %s", run.BestCandidateID)
internal/controlplane/group_decision_test.go:176:	run := &EvolutionRun{BestCandidateID: "cand_old"}
internal/controlplane/group_decision_test.go:178:	applyGroupDecision(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:181:		BestCandidateID: "cand_new",
internal/controlplane/group_decision_test.go:184:	if run.BestCandidateID != "cand_new" {
internal/controlplane/group_decision_test.go:185:		t.Errorf("改进组应更新最优，实际 %s", run.BestCandidateID)
internal/controlplane/group_decision_test.go:199:		TaskBudget: NewBudgetPool("task", "task", BudgetVector{Experiments: 10}),
internal/controlplane/group_decision_test.go:207:	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:235:	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:251:	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:268:	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:285:	reason := ResolveGroupContinuation(run, HypothesisGroupResult{
internal/controlplane/group_decision_test.go:305:	res := HypothesisGroupResult{GroupID: "g1", Decision: GroupRejected}
internal/controlplane/group_decision_test.go:306:	applyGroupDecision(run, res)
internal/controlplane/group_decision_test.go:307:	applyGroupDecision(run, res) // 重复投递
internal/meta/llm_optimizer.go:14:// 约束（D02 §5.2.7）：只改进策略（prompt/搜索/预算/排序），不修改 Evaluator 的正确性门禁与安全约束，
internal/meta/llm_optimizer.go:26:绝不能修改 Evaluator 的正确性约束与安全门禁，也不能宣称策略已有效（有效性需经影子评估）。
internal/optimizer/significance.go:12:// 本文件实现 Evaluator 的统计显著判定（D02 §9.4「Bootstrap Confidence Interval 统计显著判定」）。
internal/optimizer/significance.go:16:// Evaluator 早期用固定 30% 阈值判退化（`cand > base*(1+0.30)`），两个方向都错：
internal/adapter/serve_lifecycle_invariant_test.go:27://	R4 agent/serve_eval.go 零清理调用，且必须出现 `optimizer.ServeEvaluator`（委托证据）
internal/adapter/serve_lifecycle_invariant_test.go:171:					add(f.Path, "R4 违规：出现 %q %d 次。LLM Runner 必须完全委托 optimizer.ServeEvaluator，不得自建 Start/Stop", banned, n)
internal/adapter/serve_lifecycle_invariant_test.go:174:			if !strings.Contains(f.Content, "optimizer.ServeEvaluator") {
internal/adapter/serve_lifecycle_invariant_test.go:175:				add(f.Path, "R4 违规：未出现 `optimizer.ServeEvaluator`。本文件必须显式说明生命周期委托给了谁（否则读者会以为这里也有生命周期）")
internal/adapter/serve_lifecycle_invariant_test.go:256:			"修法：清理逻辑只允许出现在容器层（container.go 的 L1/L2/L3）与 optimizer.ServeEvaluator 的唯一 defer 里；\n"+
internal/adapter/serve_lifecycle_invariant_test.go:283:	goodOptimizer := "func (s *ServeEvaluator) Evaluate() {\n\tdefer s.stop(actx)\n}\n\nfunc (s *ServeEvaluator) stop() {\n\t_, _ = s.Adapter.Stop(actx)\n}\n"
internal/adapter/serve_lifecycle_invariant_test.go:303:				Content: goodOptimizer + "\nfunc again(s *ServeEvaluator, actx *adapter.Context) {\n\tdefer s.stop(actx)\n}\n",
internal/adapter/serve_lifecycle_invariant_test.go:312:				Content: goodOptimizer + "\nfunc again(s *ServeEvaluator, actx *adapter.Context) {\n\t_, _ = s.Adapter.Stop(actx)\n}\n",
internal/adapter/serve_lifecycle_invariant_test.go:321:				Content: "// 委托 optimizer.ServeEvaluator\nfunc (r *Runner) stop(actx *adapter.Context) {\n\t_, _ = r.adapter.Adapter.Stop(actx)\n}\n",
internal/controlplane/baseline_entry_test.go:243:	e := r.Context().EvolutionEntry
internal/controlplane/baseline_entry_test.go:276:	e := r.Context().EvolutionEntry
internal/controlplane/baseline_entry_test.go:344:	e := r.Context().EvolutionEntry
internal/optimizer/agent.go:12:	RoleEvaluator  AgentRole = "evaluator"
internal/replay/artifact.go:5:// 供 ShadowEvaluator 对比「候选 vs 当前」从而决定策略晋级/回滚。
internal/adapter/manifest.go:223:	// 给出，而不是由 Evaluator 里的一个常量决定。
internal/adapter/manifest.go:318:// 这是「Adapter 声明 → Evaluator 判定」的投影点，只做一件事：把 MetricSchemas 里的
internal/replay/evaluator_test.go:21:func TestShadowEvaluatorCandidateDominates(t *testing.T) {
internal/replay/evaluator_test.go:22:	e := NewShadowEvaluator()
internal/replay/evaluator_test.go:38:func TestShadowEvaluatorCandidateRegresses(t *testing.T) {
internal/replay/evaluator_test.go:39:	e := NewShadowEvaluator()
internal/replay/evaluator_test.go:52:func TestShadowEvaluatorBetterAvgButHighRegression(t *testing.T) {
internal/replay/evaluator_test.go:53:	e := NewShadowEvaluator()
internal/replay/evaluator_test.go:69:func TestShadowEvaluatorEvaluateWithoutBaseline(t *testing.T) {
internal/replay/evaluator_test.go:70:	e := NewShadowEvaluator()
internal/replay/evaluator_test.go:89:func TestShadowEvaluatorSkipsInfraFailures(t *testing.T) {
internal/replay/evaluator_test.go:90:	e := NewShadowEvaluator()
internal/replay/evaluator_test.go:116:func TestShadowEvaluatorMetrics(t *testing.T) {
internal/replay/evaluator_test.go:117:	e := NewShadowEvaluator()
internal/controlplane/evolution_pause_test.go:36:		BestCandidateID:          "cand_best",
internal/controlplane/evolution_pause_test.go:37:		TaskBudget:               NewBudgetPool("task", "task", BudgetVector{Experiments: 100}),
internal/controlplane/evolution_pause_test.go:57:	if run.BestCandidateID != "cand_best" {
internal/controlplane/evolution_pause_test.go:58:		t.Errorf("最优候选应保留 cand_best，实际 %q", run.BestCandidateID)
internal/controlplane/evolution_pause_test.go:121:		TaskBudget: NewBudgetPool("task", "task", BudgetVector{Experiments: 10}),
internal/controlplane/evolution_pause_test.go:165:		statemachine.ActorEvaluator,
internal/controlplane/evolution_pause_test.go:303:		BestCandidateID:          "cand_1",
internal/controlplane/evolution_pause_test.go:304:		TaskBudget:               NewBudgetPool("task", "task", BudgetVector{Experiments: 50}),
internal/controlplane/evolution_budget_test.go:36:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10, Retries: 5})
internal/controlplane/evolution_budget_test.go:60:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})
internal/controlplane/evolution_budget_test.go:95:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})
internal/controlplane/evolution_budget_test.go:119:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})
internal/controlplane/evolution_budget_test.go:140:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 20})
internal/controlplane/evolution_budget_test.go:161:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})
internal/controlplane/evolution_budget_test.go:184:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})
internal/controlplane/evolution_budget_test.go:199:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 5, Retries: 3})
internal/controlplane/evolution_budget_test.go:218:	task := NewBudgetPool("task", "", BudgetVector{Experiments: 100, Retries: 50})
internal/controlplane/evolution_budget_test.go:258:	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})
internal/controlplane/meta.go:23:// 约束：只改进策略（prompt/搜索/预算/排序），不修改 Evaluator 正确性门禁与安全约束。
internal/controlplane/meta.go:32:	evaluator *replay.ShadowEvaluator
internal/controlplane/meta.go:39:	evaluator *replay.ShadowEvaluator) *MetaService {
internal/controlplane/validation.go:222:		r.ctx.EvolutionEntry = &e
internal/controlplane/evolution_recovery.go:30:	BestCandidateID string                `json:"best_candidate_id,omitempty"`
internal/controlplane/evolution_recovery.go:77:		BestCandidateID: app.BestCandidateID,
internal/controlplane/evolution_recovery.go:107:			BestCandidateID: row.BestCandidateID,
internal/controlplane/evolution_recovery.go:140:	PendingResult *HypothesisGroupResult `json:"pending_result,omitempty"`
internal/controlplane/evolution_recovery.go:165:	PendingResult *HypothesisGroupResult
internal/controlplane/evolution_recovery.go:176://	CONSUMING 有决策   → 重新应用（applyGroupDecision 幂等，重复无害）
internal/controlplane/evolution_recovery.go:249://	BestCandidateID 和 ConsecutiveNoImprovement 是**从组结果推导**出来的。
internal/controlplane/evolution_recovery.go:251://	  - BestCandidateID 为空 → 后续组会「重新找到」一个更差的候选当最优
internal/controlplane/evolution_recovery.go:254:// 重放用 applyGroupDecision（纯内存函数），保证与正常运行时的语义完全一致。
internal/controlplane/evolution_recovery.go:271:	r.BestCandidateID = ""
internal/controlplane/evolution_recovery.go:275:		// 用最小可重放的输入：applyGroupDecision 只看 Decision 与 BestCandidateID
internal/controlplane/evolution_recovery.go:276:		applyGroupDecision(r, HypothesisGroupResult{
internal/controlplane/evolution_recovery.go:279:			BestCandidateID: app.BestCandidateID,
internal/controlplane/evolution_recovery.go:298:// ApplyGroupDecision 是 applyGroupDecision 的导出入口，带持久化。
internal/controlplane/evolution_recovery.go:300:// 为什么不直接把落库写进 applyGroupDecision：
internal/controlplane/evolution_recovery.go:308:func (r *EvolutionRun) ApplyGroupDecision(res HypothesisGroupResult) {
internal/controlplane/evolution_recovery.go:314:	applyGroupDecision(r, res)
internal/controlplane/evolution_recovery.go:323:			BestCandidateID: res.BestCandidateID,
internal/controlplane/evolution_recovery.go:344:// 除了给前端展示，更重要的是让 RestoreBudgetPool / RecoverInFlightGroup /
internal/controlplane/evolution_recovery.go:348:	if root := NewBudgetPool("plan:rec", "plan", BudgetVector{Experiments: 2}); root != nil {
internal/controlplane/evolution_recovery.go:350:			_, _ = RestoreBudgetPool(snap)
internal/controlplane/evolution_recovery.go:381:				Action:   "按组号升序重放 applyGroupDecision，重建最优候选与无改进计数",
internal/controlplane/evolution_recovery.go:382:				Why:      "只标「已应用」不重放的话，BestCandidateID 为空（后续会选更差的当最优）、无改进计数归零（终止条件永远触发不了）",
internal/controlplane/meta_replay_notice_test.go:275:		replay.NewReplayExecutor(replay.ExecutorOpts{}), replay.NewShadowEvaluator())
internal/controlplane/evolution_budget.go:92:// BudgetPool 是一个层级的预算池。
internal/controlplane/evolution_budget.go:93:type BudgetPool struct {
internal/controlplane/evolution_budget.go:103:	parent *BudgetPool
internal/controlplane/evolution_budget.go:117:	children map[string]*BudgetPool
internal/controlplane/evolution_budget.go:133:// ErrBudgetPoolFrozen 表示预算池被冻结，拒绝新增预占。
internal/controlplane/evolution_budget.go:134:var ErrBudgetPoolFrozen = errors.New("预算池已冻结（任务暂停中），禁止新增预占")
internal/controlplane/evolution_budget.go:136:// NewBudgetPool 创建预算池。
internal/controlplane/evolution_budget.go:137:func NewBudgetPool(id, name string, limit BudgetVector) *BudgetPool {
internal/controlplane/evolution_budget.go:138:	return &BudgetPool{
internal/controlplane/evolution_budget.go:142:		children: map[string]*BudgetPool{},
internal/controlplane/evolution_budget.go:148:func (p *BudgetPool) ID() string { return p.id }
internal/controlplane/evolution_budget.go:151:func (p *BudgetPool) Name() string { return p.name }
internal/controlplane/evolution_budget.go:154:func (p *BudgetPool) Depth() int {
internal/controlplane/evolution_budget.go:163:func (p *BudgetPool) Limit() BudgetVector {
internal/controlplane/evolution_budget.go:170:func (p *BudgetPool) Available() BudgetVector {
internal/controlplane/evolution_budget.go:186:func (p *BudgetPool) availableLocked() BudgetVector {
internal/controlplane/evolution_budget.go:194:func (p *BudgetPool) Usage() BudgetUsage {
internal/controlplane/evolution_budget.go:213:func (p *BudgetPool) AllocateChild(id string, amount BudgetVector) (*BudgetPool, error) {
internal/controlplane/evolution_budget.go:218:		return nil, ErrBudgetPoolFrozen
internal/controlplane/evolution_budget.go:237:	child := &BudgetPool{
internal/controlplane/evolution_budget.go:242:		children: map[string]*BudgetPool{},
internal/controlplane/evolution_budget.go:256:func (p *BudgetPool) Reserve(amount BudgetVector) (*BudgetReservation, error) {
internal/controlplane/evolution_budget.go:261:		return nil, ErrBudgetPoolFrozen
internal/controlplane/evolution_budget.go:288:	pool   *BudgetPool
internal/controlplane/evolution_budget.go:296:func (p *BudgetPool) Release(id string, used BudgetVector) {
internal/controlplane/evolution_budget.go:340:func (p *BudgetPool) propagateConsumed(used BudgetVector) {
internal/controlplane/evolution_budget.go:353:func (p *BudgetPool) ReleaseAll() {
internal/controlplane/evolution_budget.go:370:	children := make([]*BudgetPool, 0, len(p.children))
internal/controlplane/evolution_budget.go:391:func (p *BudgetPool) Freeze() error {
internal/controlplane/evolution_budget.go:409:func (p *BudgetPool) Unfreeze() error {
internal/controlplane/evolution_budget.go:425:func (p *BudgetPool) IsFrozen() bool {
internal/controlplane/evolution_budget_snapshot.go:12://	BudgetPool 之前只活在内存里。进程重启后归零，
internal/controlplane/evolution_budget_snapshot.go:48:func (p *BudgetPool) Snapshot() BudgetSnapshot {
internal/controlplane/evolution_budget_snapshot.go:87:// RestoreBudgetPool 从快照重建预算池。
internal/controlplane/evolution_budget_snapshot.go:93:func RestoreBudgetPool(snap BudgetSnapshot) (*BudgetPool, error) {
internal/controlplane/evolution_budget_snapshot.go:94:	p, err := restoreBudgetPool(snap)
internal/controlplane/evolution_budget_snapshot.go:101:func restoreBudgetPool(snap BudgetSnapshot) (*BudgetPool, error) {
internal/controlplane/evolution_budget_snapshot.go:137:	p := &BudgetPool{
internal/controlplane/evolution_budget_snapshot.go:146:		children:  map[string]*BudgetPool{},
internal/controlplane/evolution_budget_snapshot.go:163:		child, err := restoreBudgetPool(c)
internal/controlplane/evolution_budget_snapshot.go:175:func (p *BudgetPool) Children() map[string]*BudgetPool {
internal/controlplane/evolution_budget_snapshot.go:178:	out := make(map[string]*BudgetPool, len(p.children))
internal/controlplane/evolution_budget_snapshot.go:186:func (p *BudgetPool) Parent() *BudgetPool {
internal/controlplane/evolution_run_test.go:25://	DISPATCH_HYPOTHESIS    → 调用 ② 创建一组假设
internal/controlplane/evolution_run_test.go:301:		EvolutionEntry: &EvolutionEntry{
internal/controlplane/evolution_run_test.go:394:		EvolutionEntry: &EvolutionEntry{
internal/controlplane/evolution_run_test.go:407:		EvolutionEntry: &EvolutionEntry{EntryID: "evo_1"},
internal/controlplane/evolution_recovery_test.go:32:	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 100, Retries: 20})
internal/controlplane/evolution_recovery_test.go:52:	restored, err := RestoreBudgetPool(snap)
internal/controlplane/evolution_recovery_test.go:94:	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 50})
internal/controlplane/evolution_recovery_test.go:101:	restored, err := RestoreBudgetPool(snap)
internal/controlplane/evolution_recovery_test.go:124:	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 50})
internal/controlplane/evolution_recovery_test.go:134:	restored, err := RestoreBudgetPool(snap)
internal/controlplane/evolution_recovery_test.go:184:			if _, err := RestoreBudgetPool(c.snap); err == nil {
internal/controlplane/evolution_recovery_test.go:204:		BestCandidateID: "cand_1",
internal/controlplane/evolution_recovery_test.go:216:	// 在 ApplyGroupDecision 而不是 repo.Save —— 两处都写 BestCandidateID，
internal/controlplane/evolution_recovery_test.go:222:		BestCandidateID string
internal/controlplane/evolution_recovery_test.go:228:	if raw.BestCandidateID != "cand_1" {
internal/controlplane/evolution_recovery_test.go:229:		t.Errorf("库里 best_candidate_id 应为 cand_1，实际 %q", raw.BestCandidateID)
internal/controlplane/evolution_recovery_test.go:245:	if got[0].BestCandidateID != "cand_1" {
internal/controlplane/evolution_recovery_test.go:246:		t.Errorf("最优候选应保留，实际 %q", got[0].BestCandidateID)
internal/controlplane/evolution_recovery_test.go:296:	// 重放时 applyGroupDecision 落不到任何 case，最优候选自然重建不出来 ——
internal/controlplane/evolution_recovery_test.go:298:	res1 := HypothesisGroupResult{
internal/controlplane/evolution_recovery_test.go:301:		AcceptedCount: 1, BestCandidateID: "cand_1",
internal/controlplane/evolution_recovery_test.go:321:	if run2.BestCandidateID != "cand_1" {
internal/controlplane/evolution_recovery_test.go:322:		t.Errorf("最优候选应为 cand_1，实际 %q", run2.BestCandidateID)
internal/controlplane/evolution_recovery_test.go:362:	run.InFlightGroup.PendingResult = &HypothesisGroupResult{
internal/controlplane/evolution_recovery_test.go:364:		AcceptedCount: 1, BestCandidateID: "cand_x",
internal/controlplane/evolution_recovery_test.go:370:	if act.PendingResult == nil || act.PendingResult.BestCandidateID != "cand_x" {
internal/controlplane/runner.go:532:	// （精确回收 ReapServe{TaskID} 依赖它），ServeEvaluator 也用它派生任务专属网络名。
internal/controlplane/meta_test.go:142:		replay.NewReplayExecutor(replay.ExecutorOpts{}), replay.NewShadowEvaluator())
internal/controlplane/access_context.go:242:	// EvolutionEntry 是节点 24 产出的、交给 ①-B 的交接物。
internal/controlplane/access_context.go:246:	EvolutionEntry *EvolutionEntry `json:"evolution_entry,omitempty"`
internal/controlplane/evolution_run.go:52:	NodeDispatchHypothesis EvolutionControlNode = "DISPATCH_HYPOTHESIS_GROUP"
internal/controlplane/evolution_run.go:269:	// BestCandidateID 是当前全局最优候选。
internal/controlplane/evolution_run.go:273:	BestCandidateID string `json:"best_candidate_id,omitempty"`
internal/controlplane/evolution_run.go:291:	TaskBudget *BudgetPool `json:"-"`
internal/controlplane/evolution_run.go:319:	if ctx.FrozenContract == nil || ctx.EvolutionEntry == nil {
internal/controlplane/evolution_run.go:322:	e := ctx.EvolutionEntry
internal/controlplane/evolution_run.go:341:		TaskBudget: NewBudgetPool(e.EntryID+":task", "task", BudgetVector{
internal/controlplane/evolution_run.go:403:	BestCandidateID    string         `json:"best_candidate_id,omitempty"`
internal/controlplane/evolution_run.go:430:		BestCandidateID:          r.BestCandidateID,
internal/controlplane/evolution_run.go:449:	r.BestCandidateID = cp.BestCandidateID
internal/controlplane/evolution_run.go:635:	root := NewBudgetPool("plan:task", "task", BudgetVector{Experiments: 1, Retries: 1})
internal/controlplane/evolution_run.go:833:			TaskBudget: NewBudgetPool("plan:life", "plan", BudgetVector{Experiments: 1}),
internal/controlplane/meta_scheduler_test.go:33:		replay.NewRecorder(nil), replay.NewReplayExecutor(replay.ExecutorOpts{}), replay.NewShadowEvaluator())
internal/controlplane/meta_scheduler_test.go:268:		replay.NewReplayExecutor(replay.ExecutorOpts{}), replay.NewShadowEvaluator())
internal/controlplane/group_decision.go:58:// HypothesisGroupResult 是一组假设的完整结果。
internal/controlplane/group_decision.go:59:type HypothesisGroupResult struct {
internal/controlplane/group_decision.go:75:	// BestCandidateID 是本组最优候选（可能为空）。
internal/controlplane/group_decision.go:76:	BestCandidateID string `json:"best_candidate_id,omitempty"`
internal/controlplane/group_decision.go:94:func DecideGroup(res HypothesisGroupResult) HypothesisGroupDecision {
internal/controlplane/group_decision.go:140:// applyGroupDecision 把组级决策应用到 EvolutionRun。
internal/controlplane/group_decision.go:145:func applyGroupDecision(run *EvolutionRun, res HypothesisGroupResult) {
internal/controlplane/group_decision.go:161:		if res.BestCandidateID != "" {
internal/controlplane/group_decision.go:162:			run.BestCandidateID = res.BestCandidateID
internal/controlplane/group_decision.go:180:	// 注意：非 CONFIRMED 组一律不允许更新 BestCandidateID。
internal/controlplane/group_decision.go:205:func ResolveGroupContinuation(run *EvolutionRun, res HypothesisGroupResult, gc GroupContext) EvolutionStopReason {
internal/controlplane/group_decision.go:282:	_ = DecideGroup(HypothesisGroupResult{
internal/controlplane/group_decision.go:286:	_ = ResolveGroupContinuation(&EvolutionRun{}, HypothesisGroupResult{
internal/controlplane/runner_serve_eval_test.go:310://	  → ServeEvaluator（建网络判定 / Start / 句柄 / defer Stop）

2026-12-05T08:22:51.341274Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
exec
/bin/zsh -lc "sed -n '1,240p' internal/controlplane/group_decision.go; sed -n '230,380p' internal/controlplane/evolution_run.go; sed -n '1,180p' internal/model/evolution_group_application.go; rg -n \"type EvolutionEntry|ValidatedParameter|Baseline|WorkPoint|BudgetPolicy\" internal/controlplane internal/model | head -100; sed -n '260,430p' docs/design/evolution-core-flow-design.md" in /Users/zmb/study/RSIPlateform
 succeeded in 0ms:
package controlplane

// 本文件实现 ①-B 与 ② 之间的组级协议。
//
// 设计依据：docs/design/evolution-core-flow-design.md §4、§7.4
//
// 边界必须清楚：
//
//	② 判定「这一组假设结束了，结果是什么」
//	①-B 判定「整个进化任务是否继续」
//
// 如果 ② 也去判定全局终止（比如它觉得「连续几组没改进」就自己停了），
// 就会出现两套终止逻辑：预算账本按一套结算、状态机按另一套走，
// 最终账目对不上，而且没人知道是哪一层停的。

// HypothesisGroupDecision 是 ② 对一组假设的结论。
type HypothesisGroupDecision string

const (
	// GroupConfirmed 表示本组至少有 1 个候选被接受（有改进）。
	GroupConfirmed HypothesisGroupDecision = "CONFIRMED"
	// GroupRejected 表示本组所有候选都跑完且全部退化。
	//
	// 条件是严格的：必须「跑完 + 全退化」。
	// 少一条都会把「还没跑完」误判成「这组不行」。
	GroupRejected HypothesisGroupDecision = "REJECTED"
	// GroupInconclusive 表示结果不确定（数据不足/噪声大）。
	//
	// 与 REJECTED 的区别至关重要：
	//
	//	REJECTED：确实试过了，都不行 → 计入「连续无改进」
	//	INCONCLUSIVE：说不清 → **不计入失败计数**
	//
	// 混为一谈的后果：环境抖动导致的无效实验被当成「这个方向没戏」，
	// 几十组之后系统认为程序无优化空间，
	// 而实际上**一次都没真正试成**。
	GroupInconclusive HypothesisGroupDecision = "INCONCLUSIVE"
	// GroupVoid 表示本组因基础设施/依赖问题作废。
	//
	// 与「假设被证伪」完全不同的语义：
	// 一次机器故障不该让一个本来正确的方向被永久放弃。
	GroupVoid HypothesisGroupDecision = "VOID"
)

// GroupContinuationRequest 是 ② 对「要不要再来一组」的建议。
type GroupContinuationRequest string

const (
	// RequestNextGroup 建议继续。
	RequestNextGroup GroupContinuationRequest = "NEXT_GROUP"
	// RequestStop 建议停止。
	//
	// 这只是**建议**：最终终止由 ①-B 判定。
	// 若 ② 能直接终止，它就绕过了预算清算与状态机。
	RequestStop GroupContinuationRequest = "STOP"
)

// HypothesisGroupResult 是一组假设的完整结果。
type HypothesisGroupResult struct {
	GroupID string `json:"group_id"`
	// Decision 是 ② 给出的结论。
	Decision HypothesisGroupDecision `json:"decision"`

	CandidateCount int `json:"candidate_count"`
	CompletedCount int `json:"completed_count"`
	AcceptedCount  int `json:"accepted_count"`
	RegressionCount int `json:"regression_count"`
	InconclusiveCount int `json:"inconclusive_count"`

	// InfrastructureFault 表示本组因基础设施故障作废。
	InfrastructureFault bool `json:"infrastructure_fault,omitempty"`
	// DependencySaturated 表示依赖饱和导致本组作废。
	DependencySaturated bool `json:"dependency_saturated,omitempty"`

	// BestCandidateID 是本组最优候选（可能为空）。
	BestCandidateID string `json:"best_candidate_id,omitempty"`
	// ParetoCandidateIDs 是本组 Pareto 前沿上的候选。
	ParetoCandidateIDs []string `json:"pareto_candidate_ids,omitempty"`

	ContinuationRequest GroupContinuationRequest `json:"continuation_request,omitempty"`
}

// DecideGroup 由统计数字推导组级结论。
//
// 优先级：VOID > CONFIRMED > INCONCLUSIVE > REJECTED
//
// 为什么 VOID 最优先：基础设施故障时，
// 无论跑了多少、接受了多少，结论都不可信 ——
// 那批数据是在有问题的环境里采的。
//
// 为什么 CONFIRMED 优先于 INCONCLUSIVE：
// 只要有一个候选确实改进了，这个事实就成立，
// 不因为其他候选不确定而动摇。
func DecideGroup(res HypothesisGroupResult) HypothesisGroupDecision {
	// 故障优先
	if res.InfrastructureFault || res.DependencySaturated {
		return GroupVoid
	}

	// 有接受 → 确认
	if res.AcceptedCount >= 1 {
		return GroupConfirmed
	}

	// 有不确定 → 不做判断
	if res.InconclusiveCount > 0 {
		return GroupInconclusive
	}

	// 全部跑完且全部退化 → 拒绝
	if res.CandidateCount > 0 &&
		res.CompletedCount == res.CandidateCount &&
		res.RegressionCount == res.CandidateCount {
		return GroupRejected
	}

	// 其余情况（如没跑完、跑完但既非接受也非退化）
	// 都归为「不确定」而不是「拒绝」——
	// 拒绝是一个强断言，需要完整证据支撑。
	return GroupInconclusive
}

// appliedGroups 记录已应用的组 ID（幂等用）。
//
// 为什么不放在 EvolutionRun 结构里导出的字段：
// 它是内部簿记，不属于对外状态。放在结构里会让
// JSON 快照带上一个没人关心的 map，且容易被误改。
type groupApplicationLog struct {
	applied map[string]bool
}

// getGroupLog 取（或懒创建）run 的组应用记录。
func (r *EvolutionRun) getGroupLog() *groupApplicationLog {
	if r.groupLog == nil {
		r.groupLog = &groupApplicationLog{applied: map[string]bool{}}
	}
	return r.groupLog
}

// applyGroupDecision 把组级决策应用到 EvolutionRun。
//
// 幂等：同一个 GroupID 重复应用只生效一次。
// 消息重投、重试、并发消费都可能让同一份决策被处理两次；
// 不做幂等的话，连续无改进计数会被 +2，最优候选可能被回退。
func applyGroupDecision(run *EvolutionRun, res HypothesisGroupResult) {
	if run == nil || res.GroupID == "" {
		return
	}

	log := run.getGroupLog()
	if log.applied[res.GroupID] {
		return
	}
	log.applied[res.GroupID] = true

	switch res.Decision {
	case GroupConfirmed:
		// 有改进：清零连续无改进计数
		run.ConsecutiveNoImprovement = 0
		// 更新最优（只在确认组才允许）
		if res.BestCandidateID != "" {
			run.BestCandidateID = res.BestCandidateID
		}

	case GroupRejected:
		// 确实试过且全不行：计入连续无改进
		run.ConsecutiveNoImprovement++

	case GroupInconclusive:
		// 结果不确定：不计入。
		//
		// 若计进去，环境抖动会导致系统提前放弃 ——
		// 而程序可能还有巨大优化空间。

	case GroupVoid:
		// 基础设施故障：完全不计入，也不碰最优候选。
		// 一次机器故障不该让一个正确方向被永久放弃。
	}

	// 注意：非 CONFIRMED 组一律不允许更新 BestCandidateID。
	// 「当前最优」必须单调改进，允许退步组覆盖会让它随最后一次尝试波动，
	// 而且最终交付的「最优」可能比基线还差。
}

// GroupContext 是 ①-B 判定「是否继续」时能看到的外部状态。
type GroupContext struct {
	// ContractMismatch 表示契约/环境/数据不一致。
	ContractMismatch bool
	// RollbackFailed 表示回滚失败。
	RollbackFailed bool
	// CancelRequested 表示用户请求取消。
	CancelRequested bool
	// TaskBudgetAvailable 表示任务级预算仍有余量。
	TaskBudgetAvailable bool
	// NoImprovementLimitHit 表示连续无改进已达上限。
	NoImprovementLimitHit bool
}

// ResolveGroupContinuation 判定「整个进化任务是否继续」。
//
// 返回 StopReasonNone 表示继续下一组；否则返回终止原因。
//
// 这是 ①-B 独有的判定权。② 只能通过 ContinuationRequest 建议，
// 不能直接终止 —— 否则它会绕过预算清算与状态机。
func ResolveGroupContinuation(run *EvolutionRun, res HypothesisGroupResult, gc GroupContext) EvolutionStopReason {
	// 优先级：契约不一致 > 回滚失败 > 取消 > ② 建议停止 > 预算 > 无改进
	//
	// ② 的 STOP 建议排在「取消」之后、「预算」之前：
	// 它是业务判断（方向穷尽），比资源耗尽的语义更强，
	// 但绝不能压过安全相关的终止原因。
	if gc.ContractMismatch {
		return StopReasonContractInvalid
	}
	if gc.RollbackFailed {
		return StopReasonRollbackFailed
	}
	if gc.CancelRequested {
		return StopReasonCancelled
	}

	// ② 建议停止：视为「方向已穷尽」的正常完成
	if res.ContinuationRequest == RequestStop {
		return StopReasonTargetReached
	}

	if !gc.TaskBudgetAvailable {
		return StopReasonBudgetExhausted
	}
	if gc.NoImprovementLimitHit {
		return StopReasonNoImprovement
	}

	return StopReasonNone
}

// ReleaseBudgets 释放任务级全部预算。
//
// 终止时必须调用：不释放的话，那份额度会永久悬空 ——
// 重启后新任务拿不到，而老任务已经不在了，没人会去释放它。
func (r *EvolutionRun) ReleaseBudgets() {
		return statemachine.EventCancel
	default:
		return ""
	}
}

// EvolutionRun 是一次进化任务（①-B 的持久化实体）。
//
// 与 AccessRun 的关系：
//
//	AccessRun     1 ─── 1 EvolutionRun
//	AccessRun 只提供冻结契约与入口上下文，**不参与后续调度**。
//
// 为什么不复用 AccessRun：①-A 是一次性接入流程，
// 它的状态枚举（PENDING/DONE/BLOCKED）语义是「节点执行到哪」，
// 与「进化任务的组级进度」完全是两套东西。
// 混在一起会让两种状态互相污染。
type EvolutionRun struct {
	ID          string `json:"id"`
	AccessRunID string `json:"access_run_id"`
	ContractID  string `json:"contract_id"`
	BaselineID  string `json:"baseline_id"`

	// 三方 hash：恢复时必须校验，防「重启期间前提已变」。
	ContractHash       string `json:"contract_hash"`
	EnvironmentHash    string `json:"environment_hash"`
	DatasetVersionHash string `json:"dataset_version_hash"`

	State EvolutionState `json:"state"`
	// CurrentGroupNo 是当前假设组序号（从 1 开始）。
	CurrentGroupNo int    `json:"current_group_no"`
	CurrentGroupID string `json:"current_group_id"`

	// ConsecutiveNoImprovement 是连续无改进组数。
	//
	// 归属 ①-B 而非 ②：② 只知道自己这一组的结果，
	// 判断「连续多组无改进」需要跨组视野。
	ConsecutiveNoImprovement int `json:"consecutive_no_improvement"`

	// BestCandidateID 是当前全局最优候选。
	//
	// 只允许被**改进**覆盖，退步组不得覆盖 ——
	// 否则「当前最优」会随最后一次尝试波动，失去意义。
	BestCandidateID string `json:"best_candidate_id,omitempty"`

	StopReason EvolutionStopReason `json:"stop_reason,omitempty"`

	// PausedFromState 记录从哪个状态暂停的。
	//
	// 必须有：恢复时要回到「原来的状态」，而不是假定为 RUNNING。
	// 假定的话，一个从别的入口进来的任务恢复后状态就错了，
	// 而错误会以「后续节点报前置未完成」的形式出现，根因极难追。
	PausedFromState EvolutionState `json:"paused_from_state,omitempty"`
	PausedAt        time.Time      `json:"paused_at,omitempty"`
	// PausedBy 记录谁暂停的。恢复时必须核对是不是人工暂停 ——
	// 人工暂停后若被调度器自动恢复，用户的暂停意图就失效了。
	PausedBy statemachine.Actor `json:"paused_by,omitempty"`
	// TaskBudget 是任务级预算池（五级账本的根）。
	//
	// 由 ①-B 独占：其他层只能使用被分配的子池。
	// 若每层都能直接改总账本，「这组花了多少」这个问题就永远答不上来。
	TaskBudget *BudgetPool `json:"-"`

	// InFlightGroup 是进行中的假设组（重启后据此决定重投/重应用/作废）。
	//
	// 不记录的话，重启后不知道该组是「还没派发」还是「派发了没结果」，
	// 只能猜：猜「没派发」会重复派发（同一组跑两遍），
	// 猜「已派发」会永远等一个不会来的结果。
	InFlightGroup *InFlightGroup `json:"in_flight_group,omitempty"`

	// groupRepo 是组决策的持久化仓储（可为 nil，纯内存模式）。
	groupRepo *GroupApplicationRepo

	// groupLog 是已应用的组级决策记录（幂等簿记）。
	//
	// 不导出到 JSON：它是内部记账，不属于对外状态。
	// 放结构里会让快照带上一个没人关心的 map，且容易被误改。
	groupLog *groupApplicationLog

	// Version 是乐观锁版本号，防两个调度器同时推进。
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// NewEvolutionRunFrom 从已进入进化的上下文创建 EvolutionRun。
//
// 返回 nil 表示上下文不满足创建条件（未冻结/未审批/无入口）。
func NewEvolutionRunFrom(ctx AccessContext) *EvolutionRun {
	if ctx.FrozenContract == nil || ctx.EvolutionEntry == nil {
		return nil
	}
	e := ctx.EvolutionEntry
	// 入口必须携带基线：没有基线就没有「比较的起点」，
	// 后续判定「改进」无从谈起。
	if e.Baseline == nil {
		return nil
	}
	return &EvolutionRun{
		ID:                 e.EntryID,
		AccessRunID:        ctx.FrozenContract.Input.ProgramID + ":" + e.ContractID,
		ContractID:         e.ContractID,
		BaselineID:         e.Baseline.BaselineID,
		ContractHash:       e.ContractHash,
		EnvironmentHash:    ctx.ContractHashes.EnvFingerprint,
		DatasetVersionHash: ctx.ContractHashes.DatasetVersionHash,
		State:              EvolutionStateInit,
		// 任务级预算来自资源策略。
		//
		// MaxExperiments/MaxRetries 是入口处就确定的硬上限，
		// 后续所有子池都从这里划。
		TaskBudget: NewBudgetPool(e.EntryID+":task", "task", BudgetVector{
			Experiments: e.BudgetPolicy.MaxExperiments,
			Retries:     e.BudgetPolicy.MaxRetries,
		}),
		CurrentGroupNo:     0,
		Version:            1,
		CreatedAt:          time.Now(),
		UpdatedAt:          time.Now(),
	}
}

// TransitionTo 执行状态迁移。
//
// 终态拒绝任何迁移：终态后若还能改状态，预算会被重复释放、
// 已完成的决策会被覆盖，审计链彻底失效。
// TransitionTo 迁移到新状态，委托通用状态机判定。
//
// 本函数只做三件事：调用判定、回写字段、返回审计记录。
// **不做任何迁移合法性判断** —— 那是 statemachine 的职责。
//
// 返回 TransitionRecord 而不是 error：每次迁移都要留审计记录
// （谁、因为什么事件、从哪到哪）。只返 error 的话，
// 调用方拿到「成功了」却不知道「按什么规则成功的」，
// 出问题时无法从记录还原当时的判定依据。
func (r *EvolutionRun) TransitionTo(
	machine *statemachine.Machine,
	to EvolutionState,
	actor statemachine.Actor,
	event statemachine.EventKind,
) (statemachine.TransitionRecord, error) {
	if machine == nil {
		return statemachine.TransitionRecord{}, fmt.Errorf("状态机未初始化")
	}

	rec, err := machine.TransitionWithEvent(
		statemachine.EntityEvolutionRun, r.ID, string(r.State), string(to), actor, event)
	if err != nil {
		// 失败时状态、版本、更新时间都不动 ——
		// 半更新会让「状态已变但审计记录没有」，
		// 那种情况下谁都不知道任务到底在哪个状态。
package model

import "time"

// EvolutionGroupApplication 是 ①-B 组级决策的应用记录（表 evolution_group_applications）。
//
// 为什么必须落库：
//
//	groupLog 之前只活在内存里。进程重启后为空，
//	同一份组决策被重新处理时幂等失效，后果是：
//	  - 连续无改进计数被 +2（本该 +1），提前触发「无改进」终止
//	  - 最优候选可能被退步组覆盖（本该只被改进覆盖）
//	  - 预算被重复释放，账面可用量虚增
//	  - 审计链无法证明「这份决策到处理过没有」
//
// 唯一约束 (run_id, group_id, idempotency_key)：
//
//	应用层幂等写错了，数据库这层能兜住。消息重投、重试、
//	并发消费都可能让同一份决策到达两次 —— 靠应用层自觉不可靠。
type EvolutionGroupApplication struct {
	ID string `gorm:"primaryKey;size:128" json:"id"`

	// RunID 是进化任务 ID。
	RunID string `gorm:"size:128;not null;index:idx_ega_run;uniqueIndex:uk_ega_run_group_key,priority:1" json:"run_id"`
	// GroupID 是假设组 ID（与 ② 侧一致）。
	GroupID string `gorm:"size:128;not null;uniqueIndex:uk_ega_run_group_key,priority:2" json:"group_id"`
	// GroupNo 是组序号（从 1 开始）。
	GroupNo int `gorm:"not null" json:"group_no"`

	// Decision 是组级结论（CONFIRMED/REJECTED/INCONCLUSIVE/VOID）。
	Decision string `gorm:"size:32;not null" json:"decision"`
	// BestCandidateID 是该组给出的最优候选（可能为空）。
	BestCandidateID string `gorm:"size:128" json:"best_candidate_id,omitempty"`

	// IdempotencyKey 是去重键，(run_id, group_id, idempotency_key) 三者联合唯一。
	//
	// 为什么不只用 (run_id, group_id)：同一组可能因为恢复被重新派发，
	// 那是新的逻辑处理；「同一份消息被投递两次」才是要去的重。
	//
	// 为什么不只用 IdempotencyKey 单列唯一：
	// 不同 run 的同序号迁移会算出相同形式的 key（都含 run_id 前缀，
	// 但如果实现漏拼 run_id 就碰撞了）。联合唯一让 run_id 强制参与。
	IdempotencyKey string `gorm:"size:256;not null;uniqueIndex:uk_ega_run_group_key,priority:3" json:"idempotency_key"`

	// AppliedAt 是应用时间，用于审计排序。
	AppliedAt time.Time `gorm:"not null" json:"applied_at"`
	CreatedAt time.Time `json:"created_at"`
}

// TableName 固定表名为 evolution_group_applications。
func (EvolutionGroupApplication) TableName() string {
	return "evolution_group_applications"
}
internal/model/model.go:216:	BaselineMetrics       map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"baseline_metrics"`
internal/model/model.go:332:	BaselineEvaluationID string                 `json:"baseline_evaluation_id"`
internal/controlplane/access_node_test.go:104:		AccessNodeCollectBaseline,
internal/controlplane/dto.go:149:	Baseline            map[string]float64 `json:"baseline"`
internal/controlplane/dto.go:186:	Baseline    map[string]float64 `json:"baseline,omitempty"`
internal/controlplane/dto.go:276:		Baseline:            r.Baseline,
internal/controlplane/validation_effect.go:432:// WorkPoint 是确认的稳定工作点。
internal/controlplane/validation_effect.go:433:type WorkPoint struct {
internal/controlplane/validation_effect.go:445:	WorkPoint WorkPoint `json:"work_point"`
internal/controlplane/validation_effect.go:477:	// 第一版这里直接 SKIPPED 且不存 WorkPoint，
internal/controlplane/validation_effect.go:480:		wp := typed.WorkPoint
internal/controlplane/validation_effect.go:481:		wp.Stable = typed.WorkPoint.InputRate > 0
internal/controlplane/validation_effect.go:497:	wp := typed.WorkPoint
internal/controlplane/validation_effect.go:565:// ValidatedParameters 返回可进搜索空间的参数（仅 VALIDATED）。
internal/controlplane/validation_effect.go:569:func ValidatedParameters(ctx AccessContext) []SearchableParameter {
internal/controlplane/checkpoint_test.go:44:		Baseline: map[string]float64{"cpu_seconds": 2.5},
internal/controlplane/checkpoint_test.go:79:	if got.Baseline["cpu_seconds"] != 2.5 {
internal/controlplane/checkpoint_test.go:80:		t.Errorf("基线未回读: %+v", got.Baseline)
internal/model/task_checkpoint.go:18://   - Evals/Tested/Baseline 用 jsonb 原样存序列化结果：结构由 agent.Checkpoint 定义，
internal/model/task_checkpoint.go:31:	// Baseline 是基线指标快照（JSON 对象），续跑时免去重新采集基线。
internal/model/task_checkpoint.go:32:	Baseline []byte `gorm:"type:jsonb" json:"baseline"`
internal/controlplane/access_orchestration_test.go:54:		{AccessNodeFreezeContract, AccessNodeCollectBaseline},      // 冻结在基线前
internal/controlplane/access_orchestration_test.go:55:		{AccessNodeCollectBaseline, AccessNodeEnterEvolution},      // 基线在进入进化前
internal/controlplane/freeze_hash_test.go:25://	漏算（如漏掉 WorkPoint）：换了工作点却复用了旧基线，
internal/controlplane/freeze_hash_test.go:60:	changed2.Validation.WorkPoint.InputRate = 9999
internal/controlplane/freeze_hash_test.go:62:		t.Error("WorkPoint 变化必须改变 contract_hash：换了负载的基线不可比")
internal/controlplane/freeze_hash_test.go:328:			WorkPoint:   WorkPoint{InputRate: 1000, AcceptedRate: 1000, Stable: true},
internal/controlplane/freeze_hash_test.go:381:	// ValidatedParameters 的语义是「被发现过 且 被验证为 VALIDATED」，
internal/controlplane/freeze_contract_test.go:213:	// 缺 WorkPoint
internal/controlplane/freeze_contract_test.go:216:	broken.Validation.WorkPoint = nil
internal/controlplane/freeze_contract_test.go:218:		t.Error("缺 WorkPoint 时不应可冻结：基线不可比")
internal/controlplane/freeze_contract_test.go:271:	for _, id := range []AccessNodeID{AccessNodeCollectBaseline, AccessNodeEnterEvolution} {
internal/controlplane/freeze_contract_test.go:319:	if s.WorkPoint != nil {
internal/controlplane/freeze_contract_test.go:320:		wp := *s.WorkPoint
internal/controlplane/freeze_contract_test.go:321:		out.WorkPoint = &wp
internal/controlplane/resume_test.go:91:		Baseline: map[string]float64{"cpu_seconds": 2.5},
internal/controlplane/baseline_entry.go:28:	// CodeInsufficientBaselineSamples 表示基线采样次数不足。
internal/controlplane/baseline_entry.go:29:	CodeInsufficientBaselineSamples = "BASELINE_INSUFFICIENT_SAMPLES"
internal/controlplane/baseline_entry.go:34:	// CodeBaselineMissing 表示基线缺失。
internal/controlplane/baseline_entry.go:35:	CodeBaselineMissing = "BASELINE_MISSING"
internal/controlplane/baseline_entry.go:37:	// BaselineMinSamples 是基线最少采样次数。
internal/controlplane/baseline_entry.go:40:	BaselineMinSamples = 3
internal/controlplane/baseline_entry.go:46:// BaselineSample 是一次基线采样。
internal/controlplane/baseline_entry.go:47:type BaselineSample struct {
internal/controlplane/baseline_entry.go:65:// BaselineSnapshot 是基线快照。
internal/controlplane/baseline_entry.go:70:type BaselineSnapshot struct {
internal/controlplane/baseline_entry.go:71:	BaselineID         string `json:"baseline_id"`
internal/controlplane/baseline_entry.go:76:	// WorkPoint 直接复用节点 19 的结果，不重新摸底。
internal/controlplane/baseline_entry.go:77:	WorkPoint WorkPoint `json:"work_point"`
internal/controlplane/baseline_entry.go:78:	Samples   []BaselineSample `json:"samples"`
internal/controlplane/baseline_entry.go:86:// CollectBaselineInput 是节点 23 的输入。
internal/controlplane/baseline_entry.go:87:type CollectBaselineInput struct {
internal/controlplane/baseline_entry.go:88:	Samples []BaselineSample `json:"samples"`
internal/controlplane/baseline_entry.go:93:// BaselineOutput 是节点 23 的产出。
internal/controlplane/baseline_entry.go:94:type BaselineOutput struct {
internal/controlplane/baseline_entry.go:95:	Baseline BaselineSnapshot `json:"baseline"`
internal/controlplane/baseline_entry.go:136:// runCollectBaselineNode 是节点 23 的执行器。
internal/controlplane/baseline_entry.go:137:func runCollectBaselineNode(input *AccessNodeInput) (NodeResult, error) {
internal/controlplane/baseline_entry.go:141:	typed, ok := input.Payload.(*CollectBaselineInput)
internal/controlplane/baseline_entry.go:148:		return validationBlock(23, CodeBaselineMissing,
internal/controlplane/baseline_entry.go:156:	if ctx.Validation == nil || ctx.Validation.WorkPoint == nil {
internal/controlplane/baseline_entry.go:157:		return validationBlock(23, CodeBaselineMissing,
internal/controlplane/baseline_entry.go:160:	wp := *ctx.Validation.WorkPoint
internal/controlplane/baseline_entry.go:163:	if len(typed.Samples) < BaselineMinSamples {
internal/controlplane/baseline_entry.go:164:		return validationBlock(23, CodeInsufficientBaselineSamples,
internal/controlplane/baseline_entry.go:166:				len(typed.Samples), BaselineMinSamples))
internal/controlplane/baseline_entry.go:186:		return validationBlock(23, CodeBaselineMissing,
internal/controlplane/baseline_entry.go:219:	snapshot := BaselineSnapshot{
internal/controlplane/baseline_entry.go:220:		BaselineID:         "base_" + randomID(),
internal/controlplane/baseline_entry.go:225:		WorkPoint:          wp,
internal/controlplane/baseline_entry.go:251:				Payload: BaselineOutput{Baseline: snapshot},
internal/controlplane/baseline_entry.go:264:			Payload: BaselineOutput{Baseline: snapshot},
internal/controlplane/baseline_entry.go:287:type EvolutionEntry struct {
internal/controlplane/baseline_entry.go:291:	// Baseline 是已确认的基线快照（完整副本）。
internal/controlplane/baseline_entry.go:292:	Baseline *BaselineSnapshot `json:"baseline"`
internal/controlplane/baseline_entry.go:295:	// ValidatedParameters 是搜索空间（仅 VALIDATED）。
internal/controlplane/baseline_entry.go:296:	ValidatedParameters []SearchableParameter `json:"validated_parameters"`
internal/controlplane/baseline_entry.go:297:	WorkPoint           WorkPoint             `json:"work_point"`
internal/controlplane/baseline_entry.go:298:	// BudgetPolicy 是预算策略（描述，非占用）。
internal/controlplane/baseline_entry.go:299:	BudgetPolicy ResourcePolicy `json:"budget_policy"`
internal/controlplane/baseline_entry.go:330:	if ctx.Baseline == nil {
internal/controlplane/baseline_entry.go:333:	if !ctx.Baseline.Confirmed {
internal/controlplane/baseline_entry.go:334:		return fmt.Errorf("基线未确认：%s", ctx.Baseline.ConfirmReason)
internal/controlplane/baseline_entry.go:358:		return validationBlock(24, CodeBaselineMissing, "缺少接入上下文")
internal/controlplane/baseline_entry.go:363:		return validationBlock(24, CodeBaselineMissing, "缺少验证结果")
internal/controlplane/baseline_entry.go:367:		return validationBlock(24, CodeBaselineMissing, "节点 23（基线采集）尚未完成")
internal/controlplane/baseline_entry.go:370:		return validationBlock(24, CodeBaselineMissing,
internal/controlplane/baseline_entry.go:376:		return validationBlock(24, CodeBaselineMissing,
internal/controlplane/baseline_entry.go:393:	baseline := *ctx.Baseline
internal/controlplane/baseline_entry.go:398:		Baseline:            &baseline,
internal/controlplane/baseline_entry.go:400:		ValidatedParameters: ValidatedParameters(*ctx),
internal/controlplane/baseline_entry.go:401:		WorkPoint:           baseline.WorkPoint,
internal/controlplane/baseline_entry.go:402:		BudgetPolicy:        ctx.ResourcePolicy,
internal/controlplane/final_report_test.go:85:	task.BaselineMetrics = map[string]interface{}{}
internal/controlplane/final_report_test.go:87:		task.BaselineMetrics[k] = v
internal/controlplane/persist.go:451:		task.Baseline = metricsFromAny(t.BaselineMetrics)
internal/controlplane/persist.go:464:		Baseline:            task.Baseline,
internal/controlplane/persist.go:511:	task.Baseline = metricsFromAny(t.BaselineMetrics)
internal/controlplane/evolution_run_test.go:303:			Baseline: &BaselineSnapshot{BaselineID: "base_1", Confirmed: true},
internal/controlplane/evolution_run_test.go:377:	if run.BaselineID == "" {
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

codex
结论：② 应实现为“组内闭环、组间由①-B调度”的策略层。②不能直接修改全局最优、任务状态或任务级预算；③负责候选，④负责实验，Evaluator负责可信评价。

## 1. ② 与①-B接口

### 输入契约

```go
type HypothesisGroupInput struct {
    RunID         string
    Entry         EvolutionEntry
    GroupNo       int
    GroupID       string

    GroupBudget   *BudgetPool
    Previous      *HypothesisGroupResult

    CurrentState  EvolutionStateView
    Evidence      EvidenceView
    Capabilities  adapter.CapabilityProfile
}
```

其中：

```go
type EvolutionStateView struct {
    OriginalBaseline   BaselineSnapshot
    CurrentAccepted    AcceptedVersion
    HistoricalBest     BestVersion
    CurrentPareto      []CandidateEvaluation
}
```

约束：

- `Entry` 必须来自①-A节点24，且契约已冻结。
- `GroupBudget` 必须是①-B分配的子池，②不得访问或修改任务级池。
- `Previous` 只读。
- `ValidatedParameters` 是默认搜索空间。
- 源码、制品、运行时变更只有对应 `CapabilityProfile` 允许时才可生成。

### 输出契约

基础输出仍是已有的：

```go
type HypothesisGroupResult struct {
    GroupID              string
    Decision             HypothesisGroupDecision
    CandidateCount       int
    CompletedCount       int
    AcceptedCount        int
    RegressionCount      int
    InconclusiveCount    int
    InfrastructureFault  bool
    DependencySaturated  bool
    BestCandidateID      string
    ParetoCandidateIDs   []string
    ContinuationRequest  GroupContinuationRequest
}
```

但②内部必须额外产生不可变审计对象：

```go
type HypothesisGroupRecord struct {
    RunID          string
    GroupNo        int
    GroupID        string
    InputDigest    string
    Hypotheses     []HypothesisRecord
    SearchPlan     SearchPlan
    Strategy       SearchStrategy
    StopPolicy     GroupStopPolicy
    EvidenceRefs   []string
    Result         HypothesisGroupResult
}
```

`HypothesisGroupResult` 是给①-B的控制输出；`HypothesisGroupRecord` 是给审计、恢复、搜索模型和③使用的证据输出。

### ②的循环方式

14个节点不是一次性线性执行，而是：

```text
节点1-9：组初始化，一次
节点10：循环接收③返回的候选轮结果
节点11-13：组结束时一次
节点14：产生继续/停止建议，返回①-B
```

形式化流程：

```go
func (s *HypothesisService) RunGroup(
    ctx context.Context,
    in HypothesisGroupInput,
    rounds <-chan CandidateRoundResult,
) (HypothesisGroupRecord, error)
```

节点10收到“组预算用尽、停止条件满足、或③明确无法继续”后，才进入节点11。

---

## 2. 节点2：瓶颈与可优化空间

不能只依赖 profiling。必须采用分层证据：

```go
type BottleneckAnalysis struct {
    Evidence      []BottleneckEvidence
    Constraints   []OptimizationConstraint
    Opportunities []OptimizationOpportunity
    Confidence    float64
    Status        AnalysisStatus
}
```

```go
type BottleneckEvidence struct {
    Kind       EvidenceKind // PROFILE, METRIC, LOG, TRACE, DEPENDENCY, HISTORY, STATIC
    SourceRef  string
    Metric     string
    Value      float64
    Scope      string
    Confidence float64
}
```

发现顺序：

1. 已有实验指标和历史结果；
2. ①-A节点9的依赖拓扑、数据流、容量工作点；
3. Adapter提供的运行指标、日志、trace、资源统计；
4. 静态分析；
5. 若都没有，只允许生成“低置信度、低风险、可验证”的候选。

没有 profiling 时，不得把“没有 profiling”解释成“没有瓶颈”。应返回：

```go
AnalysisStatus = ANALYSIS_LIMITED
```

并降低候选风险等级及预算，不阻断整个任务。

可优化空间必须量化为：

```go
type OptimizationOpportunity struct {
    TargetMetric       string
    Direction          MetricDirection
    CurrentValue       float64
    NoiseFloor         float64
    MinDetectableGain  float64
    Feasible           bool
    EvidenceRefs       []string
}
```

`Feasible=false` 时不能直接宣称任务无优化空间。应生成：

```text
无可验证机会 → 当前组 STOP 建议
```

最终是否终止仍由①-B根据预算、连续拒绝次数和安全状态决定。

与①-A节点9的衔接：

```go
type DependencyContext struct {
    TopologyHash       string
    DataFlowHash       string
    StableWorkPoint    WorkPoint
    SaturationSignals  []SaturationSignal
    CapacityEvidence   []EvidenceRef
}
```

节点2必须把依赖饱和区分为：

- 可通过变更绕开的瓶颈；
- 当前工作点的硬容量上限；
- 环境无效导致的假瓶颈。

如果是后两者，候选不能进入③，或实验结果必须标记 `DEPENDENCY_SATURATED`。

---

## 3. 节点3：假设来源与可执行性

假设生成器采用三路合并：

```go
type HypothesisGenerator interface {
    Generate(ctx context.Context, in GenerationInput) ([]HypothesisDraft, error)
}
```

实现来源：

```go
type HypothesisSource string

const (
    SourceHistory  HypothesisSource = "HISTORY"
    SourceRules    HypothesisSource = "RULES"
    SourceLLM      HypothesisSource = "LLM"
    SourceUser     HypothesisSource = "USER"
)
```

LLM只能生成草案，不能直接进入③。所有来源必须通过统一校验：

```go
type HypothesisDraft struct {
    ID              string
    Claim           string
    Mechanism       string
    EvidenceRefs    []string
    ExpectedEffects []ExpectedEffect
    Risks           []Risk
    Change          CandidateChange
    Falsification   FalsificationRule
}
```

通过条件：

```go
func ValidateHypothesis(
    h HypothesisDraft,
    contract FrozenContract,
    caps CapabilityProfile,
) ValidationResult
```

必须满足：

- 变更类型被Adapter能力允许；
- 变更内容可物化；
- 有至少一个可观测指标；
- 有明确方向、阈值和统计判定；
- 有失败/回滚路径；
- 不违反硬约束；
- 不与已实验候选重复；
- 有证据或明确标记为探索性假设。

`ValidatedParameters` 是参数变更的唯一合法参数搜索空间。源码、配置、运行时、制品变更不受其限制，但必须通过独立的能力与风险校验：

```go
CandidateChange =
    ParameterChange |
    ConfigChange |
    RuntimeChange |
    SourceChange |
    ArtifactChange
```

不得生成“修改但没有可测效果”的假设。以下任一项失败即拒绝：

```go
if no_observable_metric ||
   no_expected_direction ||
   no_materializable_change ||
   duplicate_candidate_space ||
   no_falsification_rule {
    return REJECTED
}
```

---

## 4. 节点5：可证伪校验

可证伪不是只要求自然语言描述，而是必须结构化：

```go
type FalsificationRule struct {
    Metric           string
    Direction        MetricDirection
    Threshold        float64
    MinAbsolute      *float64
    ConfidenceLevel  float64
    RequiredSamples  int
    InvalidConditions []Constraint
}
```

其语义必须可执行：

```text
若实验有效，且指标未达到预期方向/阈值，
则假设不能被证实。
```

校验函数：

```go
func CheckFalsifiability(
    h HypothesisDraft,
    metrics MetricSchemaSet,
    constraints []Constraint,
) FalsifiabilityResult
```

结果：

```go
type FalsifiabilityStatus string

const (
    Falsifiable       FalsifiabilityStatus = "FALSIFIABLE"
    NeedsUserInput    FalsifiabilityStatus = "NEEDS_USER_INPUT"
    NotFalsifiable    FalsifiabilityStatus = "NOT_FALSIFIABLE"
    RiskRejected      FalsifiabilityStatus = "RISK_REJECTED"
)
```

处理规则：

- 缺少指标映射、阈值或方向，但用户可以补充：`NEEDS_USER_INPUT`；
- 原理上无法观测或无法比较：`NOT_FALSIFIABLE`，拒绝；
- 风险超过策略允许范围：`RISK_REJECTED`，拒绝；
- `NEEDS_USER_INPUT` 不消耗实验预算，不创建候选。

风险应结构化评估：

```go
type RiskAssessment struct {
    Reversibility      RiskLevel
    CorrectnessImpact  RiskLevel
    BlastRadius        RiskLevel
    BuildComplexity    RiskLevel
    DependencyImpact   RiskLevel
    Total              RiskLevel
    RequiredApproval   bool
}
```

建议的硬规则：

```text
不可回滚                         → 拒绝
可能破坏正确性且无独立校验       → 拒绝
影响外部依赖且无对账能力         → NEEDS_USER_INPUT
源码/制品变更但无隔离构建能力     → 拒绝
高风险但可回滚且有人工审批        → NEEDS_USER_INPUT
```

---

## 5. 节点8：探索与利用策略

枚举固定为：

```go
type SearchStrategy string

const (
    ExploitOnly        SearchStrategy = "EXPLOIT_ONLY"
    ExploreExploit     SearchStrategy = "EXPLORE_EXPLOIT"
    PureExplore        SearchStrategy = "PURE_EXPLORE"
    RecoveryExplore    SearchStrategy = "RECOVERY_EXPLORE"
)
```

选择输入：

```go
type StrategySignals struct {
    HistoricalImprovementRate float64
    EvidenceConfidence        float64
    RemainingBudget           BudgetVector
    DuplicateRate             float64
    RecentInconclusiveRate    float64
    OpportunityCount          int
    RiskLevel                 RiskLevel
}
```

确定性选择规则：

```text
高置信度 + 有历史改进 + 候选空间已收敛
→ EXPLOIT_ONLY

有可靠机会但历史覆盖不足
→ EXPLORE_EXPLOIT

没有历史证据或候选空间未知
→ PURE_EXPLORE

上一组 VOID，且故障已排除
→ RECOVERY_EXPLORE
```

`internal/meta/` 不重复实现策略选择。边界应为：

- ②：根据当前运行信号选择策略；
- `internal/meta/`：保存策略版本、晋级、回滚和离线/影子评估；
- Evaluator正确性门禁不允许被策略版本修改。

```go
type StrategySelector interface {
    Select(signals StrategySignals, policy meta.StrategyPolicy) SearchStrategy
}
```

策略版本必须写入 `HypothesisGroupRecord.StrategyVersion`。

---

## 6. 节点9与①-B预算关系

节点9不重新计算任务级预算，而是在①-B传入的组池中分配候选逻辑级额度：

```text
①-B：任务级 → 假设组级
②：假设组级 → 候选逻辑级
③：候选逻辑级 → 实验尝试级
④：实验尝试级 → 重试级
```

②的接口：

```go
func AllocateHypothesisBudget(
    groupPool *BudgetPool,
    plan SearchPlan,
) ([]CandidateBudget, error)
```

节点9负责：

- 每个候选逻辑可生成多少轮；
- 组内最大候选数；
- 组内最大失败数；
- 组级停止条件；
- 基线重测周期。

①-B负责：

- 任务总预算；
- 组池总额；
- 跨组连续失败；
- 任务终止；
- 状态机和最终停止原因。

```go
type GroupStopPolicy struct {
    MaxCandidates       int
    MaxRounds           int
    MaxFailures         int
    StopOnAccepted      bool
    StopOnAllRejected   bool
    BaselineEveryN      int
    BudgetExhausted     bool
}
```

`BaselineEveryN` 必须是：

```go
N = min(20, max(1, ceil(totalCandidateBudget/10)))
```

---

## 7. 五个概念的数据结构

这五个概念不能只用一个 `BestCandidateID` 表示。

```go
type OriginalBaseline struct {
    BaselineID       string
    ContractHash     string
    EnvironmentHash  string
    DatasetVersion   string
    Metrics          map[string]MetricSummary
    WorkPoint        WorkPoint
    Immutable        bool
}
```

```go
type AcceptedVersion struct {
    CandidateID      string
    CandidateHash    string
    AcceptedAt       time.Time
    EvaluatorResult  EvaluationRef
    DeploymentState  DeploymentState
}
```

```go
type HistoricalBest struct {
    CandidateID      string
    CandidateHash    string
    Score            map[string]float64
    EvidenceRef      string
    AcceptedAt       time.Time
    StillDeployed    bool
}
```

```go
type GroupBest struct {
    GroupID           string
    CandidateID       string
    EvaluationRef     string
    Score             map[string]float64
}
```

```go
type RoundParetoFront struct {
    RoundID       string
    CandidateIDs  []string
    EvaluationRefs []string
    ComputedBy    string
}
```

建议挂在独立的不可变状态对象上：

```go
type EvolutionEvidenceState struct {
    OriginalBaseline  OriginalBaseline
    CurrentAccepted   AcceptedVersion
    HistoricalBest    HistoricalBest
    GroupBest         map[string]GroupBest
    RoundPareto       map[string]RoundParetoFront
}
```

存储：

- `OriginalBaseline`：复用①-A基线快照；
- 其他四类：新增进化证据/候选评价表，不放进①-A实体；
- `EvolutionRun`只保存当前状态指针和摘要字段。

当前接受版本与历史最佳不同的情况：

```text
历史最佳 = 曾经被Evaluator确认的最高质量版本
当前接受版本 = 当前部署/运行的版本
```

例如历史最佳因后续环境不兼容、回滚、部署失败或人工撤回而不再运行。回滚不能删除历史最佳记录。

---

## 8. 节点12与`applyGroupDecision`

两者职责不同，不能重复实现：

### ②节点12

负责生成“本组证据上的更新候选”：

```go
type GroupUpdate struct {
    GroupID          string
    GroupBest        GroupBest
    ParetoFront      RoundParetoFront
    EvaluatorVerdict EvaluationVerdict
}
```

### ①-B `applyGroupDecision`

负责把已确认的组结果应用到任务级控制状态：

```go
func (r *EvolutionRun) ApplyGroupDecision(res HypothesisGroupResult)
```

当前代码中的 `BestCandidateID` 更新仍然过于宽泛：它信任调用方传入的字符串。应改为只接受Evaluator签名/引用的结果：

```go
type EvaluatedBest struct {
    CandidateID   string
    EvaluationID  string
    EvaluatorID   string
    Verdict       EvaluationVerdict
    EvidenceHash  string
}
```

```go
func (r *EvolutionRun) ApplyEvaluatorDecision(
    res HypothesisGroupResult,
    best *EvaluatedBest,
) error
```

强制规则：

```go
if best == nil ||
   best.Verdict != VerdictAccepted ||
   best.EvaluatorID == "" ||
   best.EvidenceHash == "" {
    return ErrUntrustedEvaluatorResult
}
```

同时：

- `applyGroupDecision` 不再接受任意 `BestCandidateID`；
- 退步组、无效组、未决组不得修改当前接受版本；
- 只有Evaluator产生的 `Accepted` 评价可以推进 `CurrentAccepted`；
- 所有组结果仍必须落库，退步结果不可删除。

---

## 9. PR拆分

建议拆成5个PR。

### PR ②-1：组协议与证据状态

实现：

```go
HypothesisGroupInput
HypothesisGroupRecord
OriginalBaseline
AcceptedVersion
HistoricalBest
GroupBest
RoundParetoFront
```

验收断言：

```go
assert input.Entry.ContractHash != ""
assert input.GroupBudget.Parent() != nil
assert originalBaseline.Immutable
assert historicalBest != currentAccepted 可同时存在
```

### PR ②-2：瓶颈分析与机会模型

实现：

```go
AnalyzeBottleneck(...)
EstimateOpportunity(...)
BuildDependencyContext(...)
```

验收：

- 无 profiling 时返回 `ANALYSIS_LIMITED`；
- 依赖饱和被标记为 `DEPENDENCY_SATURATED`；
- 没有证据不能返回高置信度；
- `N=ceil(budget/10)` 且限制在1~20。

### PR ②-3：假设生成、风险和可证伪校验

实现：

```go
Generate(...)
ValidateHypothesis(...)
CheckFalsifiability(...)
AssessRisk(...)
```

验收：

- 未声明指标的假设不能进入③；
- 无法物化的变更不能进入③；
- 缺用户信息返回 `NEEDS_USER_INPUT`；
- 不支持的变更类型被拒绝；
- 重复候选不消耗预算；
- `ValidatedParameters`之外的参数变更被拒绝。

### PR ②-4：搜索计划、策略和组预算

实现：

```go
SelectStrategy(...)
BuildSearchPlan(...)
AllocateHypothesisBudget(...)
```

验收：

- ②不能增加任务级预算；
- 所有子池总额不超过组池；
- 策略选择是确定性的；
- 策略版本来自 `internal/meta`；
- 组预算耗尽返回 `INCONCLUSIVE`，不是`REJECTED`。

### PR ②-5：候选轮接收、组决策与Evaluator门禁

实现：

```go
ReceiveCandidateRound(...)
DecideGroup(...)
ApplyEvaluatorDecision(...)
ResolveGroupContinuation(...)
```

验收：

- 有一个可信Accepted → `CONFIRMED`；
- 全部有效实验且全部Regression且预算用尽 → `REJECTED`；
- 有Inconclusive → `INCONCLUSIVE`；
- 基础设施无效/依赖饱和 → `VOID`；
- VOID不增加失败计数；
- 退步组不覆盖当前最优；
- 重复组消息幂等；
- 未经Evaluator签名的BestCandidate不能更新全局状态。

---

## 10. ②必须补齐、否则③会返工的内容

在进入③之前，②必须固定以下契约：

1. `HypothesisGroupInput/Record`；
2. 假设不可变身份和版本；
3. `CandidateChange`五类变更类型；
4. 变更类型与Adapter能力矩阵；
5. 可证伪规则结构；
6. 风险等级和`NEEDS_USER_INPUT`协议；
7. 搜索策略枚举及版本引用；
8. 组预算向候选逻辑预算的分配规则；
9. 组停止条件；
10. 组内候选轮协议；
11. 候选轮结果分类，至少区分：
    - `ACCEPTED`
    - `REGRESSION`
    - `INCONCLUSIVE`
    - `INVALID`
    - `INFRASTRUCTURE_INVALID`
    - `DEPENDENCY_SATURATED`
12. 五个基准/最优概念的数据模型；
13. 当前最优只能由Evaluator更新的授权边界；
14. 原始基线与当前最优的双重收益计算输入；
15. Pareto前沿输入输出；
16. 候选去重所需的`candidate_hash/contract_hash/env_fingerprint/dataset_version`；
17. 基线漂移重测计数器；
18. Search Set、Confirmation Set、Holdout Set隔离标识；
19. 组记录和候选记录的不可变审计引用；
20. 组恢复、重复投递和幂等规则。

否则③至少会返工：

- 候选身份；
- 候选预算；
- 变更物化接口；
- 评价分类；
- Pareto计算输入；
- 当前最优比较基准；
- 实验缓存键；
- 无效实验排除逻辑；
- 回传给②的轮结果协议。

最关键的落地修改是：当前①-B的 `HypothesisGroupResult` 可以保留作为控制协议，但必须新增②侧的 `HypothesisGroupRecord`、五类状态结构和Evaluator可信结果引用；并将 `applyGroupDecision` 改为不能仅凭 `BestCandidateID` 更新全局最优。
tokens used
30,618
结论：② 应实现为“组内闭环、组间由①-B调度”的策略层。②不能直接修改全局最优、任务状态或任务级预算；③负责候选，④负责实验，Evaluator负责可信评价。

## 1. ② 与①-B接口

### 输入契约

```go
type HypothesisGroupInput struct {
    RunID         string
    Entry         EvolutionEntry
    GroupNo       int
    GroupID       string

    GroupBudget   *BudgetPool
    Previous      *HypothesisGroupResult

    CurrentState  EvolutionStateView
    Evidence      EvidenceView
    Capabilities  adapter.CapabilityProfile
}
```

其中：

```go
type EvolutionStateView struct {
    OriginalBaseline   BaselineSnapshot
    CurrentAccepted    AcceptedVersion
    HistoricalBest     BestVersion
    CurrentPareto      []CandidateEvaluation
}
```

约束：

- `Entry` 必须来自①-A节点24，且契约已冻结。
- `GroupBudget` 必须是①-B分配的子池，②不得访问或修改任务级池。
- `Previous` 只读。
- `ValidatedParameters` 是默认搜索空间。
- 源码、制品、运行时变更只有对应 `CapabilityProfile` 允许时才可生成。

### 输出契约

基础输出仍是已有的：

```go
type HypothesisGroupResult struct {
    GroupID              string
    Decision             HypothesisGroupDecision
    CandidateCount       int
    CompletedCount       int
    AcceptedCount        int
    RegressionCount      int
    InconclusiveCount    int
    InfrastructureFault  bool
    DependencySaturated  bool
    BestCandidateID      string
    ParetoCandidateIDs   []string
    ContinuationRequest  GroupContinuationRequest
}
```

但②内部必须额外产生不可变审计对象：

```go
type HypothesisGroupRecord struct {
    RunID          string
    GroupNo        int
    GroupID        string
    InputDigest    string
    Hypotheses     []HypothesisRecord
    SearchPlan     SearchPlan
    Strategy       SearchStrategy
    StopPolicy     GroupStopPolicy
    EvidenceRefs   []string
    Result         HypothesisGroupResult
}
```

`HypothesisGroupResult` 是给①-B的控制输出；`HypothesisGroupRecord` 是给审计、恢复、搜索模型和③使用的证据输出。

### ②的循环方式

14个节点不是一次性线性执行，而是：

```text
节点1-9：组初始化，一次
节点10：循环接收③返回的候选轮结果
节点11-13：组结束时一次
节点14：产生继续/停止建议，返回①-B
```

形式化流程：

```go
func (s *HypothesisService) RunGroup(
    ctx context.Context,
    in HypothesisGroupInput,
    rounds <-chan CandidateRoundResult,
) (HypothesisGroupRecord, error)
```

节点10收到“组预算用尽、停止条件满足、或③明确无法继续”后，才进入节点11。

---

## 2. 节点2：瓶颈与可优化空间

不能只依赖 profiling。必须采用分层证据：

```go
type BottleneckAnalysis struct {
    Evidence      []BottleneckEvidence
    Constraints   []OptimizationConstraint
    Opportunities []OptimizationOpportunity
    Confidence    float64
    Status        AnalysisStatus
}
```

```go
type BottleneckEvidence struct {
    Kind       EvidenceKind // PROFILE, METRIC, LOG, TRACE, DEPENDENCY, HISTORY, STATIC
    SourceRef  string
    Metric     string
    Value      float64
    Scope      string
    Confidence float64
}
```

发现顺序：

1. 已有实验指标和历史结果；
2. ①-A节点9的依赖拓扑、数据流、容量工作点；
3. Adapter提供的运行指标、日志、trace、资源统计；
4. 静态分析；
5. 若都没有，只允许生成“低置信度、低风险、可验证”的候选。

没有 profiling 时，不得把“没有 profiling”解释成“没有瓶颈”。应返回：

```go
AnalysisStatus = ANALYSIS_LIMITED
```

并降低候选风险等级及预算，不阻断整个任务。

可优化空间必须量化为：

```go
type OptimizationOpportunity struct {
    TargetMetric       string
    Direction          MetricDirection
    CurrentValue       float64
    NoiseFloor         float64
    MinDetectableGain  float64
    Feasible           bool
    EvidenceRefs       []string
}
```

`Feasible=false` 时不能直接宣称任务无优化空间。应生成：

```text
无可验证机会 → 当前组 STOP 建议
```

最终是否终止仍由①-B根据预算、连续拒绝次数和安全状态决定。

与①-A节点9的衔接：

```go
type DependencyContext struct {
    TopologyHash       string
    DataFlowHash       string
    StableWorkPoint    WorkPoint
    SaturationSignals  []SaturationSignal
    CapacityEvidence   []EvidenceRef
}
```

节点2必须把依赖饱和区分为：

- 可通过变更绕开的瓶颈；
- 当前工作点的硬容量上限；
- 环境无效导致的假瓶颈。

如果是后两者，候选不能进入③，或实验结果必须标记 `DEPENDENCY_SATURATED`。

---

## 3. 节点3：假设来源与可执行性

假设生成器采用三路合并：

```go
type HypothesisGenerator interface {
    Generate(ctx context.Context, in GenerationInput) ([]HypothesisDraft, error)
}
```

实现来源：

```go
type HypothesisSource string

const (
    SourceHistory  HypothesisSource = "HISTORY"
    SourceRules    HypothesisSource = "RULES"
    SourceLLM      HypothesisSource = "LLM"
    SourceUser     HypothesisSource = "USER"
)
```

LLM只能生成草案，不能直接进入③。所有来源必须通过统一校验：

```go
type HypothesisDraft struct {
    ID              string
    Claim           string
    Mechanism       string
    EvidenceRefs    []string
    ExpectedEffects []ExpectedEffect
    Risks           []Risk
    Change          CandidateChange
    Falsification   FalsificationRule
}
```

通过条件：

```go
func ValidateHypothesis(
    h HypothesisDraft,
    contract FrozenContract,
    caps CapabilityProfile,
) ValidationResult
```

必须满足：

- 变更类型被Adapter能力允许；
- 变更内容可物化；
- 有至少一个可观测指标；
- 有明确方向、阈值和统计判定；
- 有失败/回滚路径；
- 不违反硬约束；
- 不与已实验候选重复；
- 有证据或明确标记为探索性假设。

`ValidatedParameters` 是参数变更的唯一合法参数搜索空间。源码、配置、运行时、制品变更不受其限制，但必须通过独立的能力与风险校验：

```go
CandidateChange =
    ParameterChange |
    ConfigChange |
    RuntimeChange |
    SourceChange |
    ArtifactChange
```

不得生成“修改但没有可测效果”的假设。以下任一项失败即拒绝：

```go
if no_observable_metric ||
   no_expected_direction ||
   no_materializable_change ||
   duplicate_candidate_space ||
   no_falsification_rule {
    return REJECTED
}
```

---

## 4. 节点5：可证伪校验

可证伪不是只要求自然语言描述，而是必须结构化：

```go
type FalsificationRule struct {
    Metric           string
    Direction        MetricDirection
    Threshold        float64
    MinAbsolute      *float64
    ConfidenceLevel  float64
    RequiredSamples  int
    InvalidConditions []Constraint
}
```

其语义必须可执行：

```text
若实验有效，且指标未达到预期方向/阈值，
则假设不能被证实。
```

校验函数：

```go
func CheckFalsifiability(
    h HypothesisDraft,
    metrics MetricSchemaSet,
    constraints []Constraint,
) FalsifiabilityResult
```

结果：

```go
type FalsifiabilityStatus string

const (
    Falsifiable       FalsifiabilityStatus = "FALSIFIABLE"
    NeedsUserInput    FalsifiabilityStatus = "NEEDS_USER_INPUT"
    NotFalsifiable    FalsifiabilityStatus = "NOT_FALSIFIABLE"
    RiskRejected      FalsifiabilityStatus = "RISK_REJECTED"
)
```

处理规则：

- 缺少指标映射、阈值或方向，但用户可以补充：`NEEDS_USER_INPUT`；
- 原理上无法观测或无法比较：`NOT_FALSIFIABLE`，拒绝；
- 风险超过策略允许范围：`RISK_REJECTED`，拒绝；
- `NEEDS_USER_INPUT` 不消耗实验预算，不创建候选。

风险应结构化评估：

```go
type RiskAssessment struct {
    Reversibility      RiskLevel
    CorrectnessImpact  RiskLevel
    BlastRadius        RiskLevel
    BuildComplexity    RiskLevel
    DependencyImpact   RiskLevel
    Total              RiskLevel
    RequiredApproval   bool
}
```

建议的硬规则：

```text
不可回滚                         → 拒绝
可能破坏正确性且无独立校验       → 拒绝
影响外部依赖且无对账能力         → NEEDS_USER_INPUT
源码/制品变更但无隔离构建能力     → 拒绝
高风险但可回滚且有人工审批        → NEEDS_USER_INPUT
```

---

## 5. 节点8：探索与利用策略

枚举固定为：

```go
type SearchStrategy string

const (
    ExploitOnly        SearchStrategy = "EXPLOIT_ONLY"
    ExploreExploit     SearchStrategy = "EXPLORE_EXPLOIT"
    PureExplore        SearchStrategy = "PURE_EXPLORE"
    RecoveryExplore    SearchStrategy = "RECOVERY_EXPLORE"
)
```

选择输入：

```go
type StrategySignals struct {
    HistoricalImprovementRate float64
    EvidenceConfidence        float64
    RemainingBudget           BudgetVector
    DuplicateRate             float64
    RecentInconclusiveRate    float64
    OpportunityCount          int
    RiskLevel                 RiskLevel
}
```

确定性选择规则：

```text
高置信度 + 有历史改进 + 候选空间已收敛
→ EXPLOIT_ONLY

有可靠机会但历史覆盖不足
→ EXPLORE_EXPLOIT

没有历史证据或候选空间未知
→ PURE_EXPLORE

上一组 VOID，且故障已排除
→ RECOVERY_EXPLORE
```

`internal/meta/` 不重复实现策略选择。边界应为：

- ②：根据当前运行信号选择策略；
- `internal/meta/`：保存策略版本、晋级、回滚和离线/影子评估；
- Evaluator正确性门禁不允许被策略版本修改。

```go
type StrategySelector interface {
    Select(signals StrategySignals, policy meta.StrategyPolicy) SearchStrategy
}
```

策略版本必须写入 `HypothesisGroupRecord.StrategyVersion`。

---

## 6. 节点9与①-B预算关系

节点9不重新计算任务级预算，而是在①-B传入的组池中分配候选逻辑级额度：

```text
①-B：任务级 → 假设组级
②：假设组级 → 候选逻辑级
③：候选逻辑级 → 实验尝试级
④：实验尝试级 → 重试级
```

②的接口：

```go
func AllocateHypothesisBudget(
    groupPool *BudgetPool,
    plan SearchPlan,
) ([]CandidateBudget, error)
```

节点9负责：

- 每个候选逻辑可生成多少轮；
- 组内最大候选数；
- 组内最大失败数；
- 组级停止条件；
- 基线重测周期。

①-B负责：

- 任务总预算；
- 组池总额；
- 跨组连续失败；
- 任务终止；
- 状态机和最终停止原因。

```go
type GroupStopPolicy struct {
    MaxCandidates       int
    MaxRounds           int
    MaxFailures         int
    StopOnAccepted      bool
    StopOnAllRejected   bool
    BaselineEveryN      int
    BudgetExhausted     bool
}
```

`BaselineEveryN` 必须是：

```go
N = min(20, max(1, ceil(totalCandidateBudget/10)))
```

---

## 7. 五个概念的数据结构

这五个概念不能只用一个 `BestCandidateID` 表示。

```go
type OriginalBaseline struct {
    BaselineID       string
    ContractHash     string
    EnvironmentHash  string
    DatasetVersion   string
    Metrics          map[string]MetricSummary
    WorkPoint        WorkPoint
    Immutable        bool
}
```

```go
type AcceptedVersion struct {
    CandidateID      string
    CandidateHash    string
    AcceptedAt       time.Time
    EvaluatorResult  EvaluationRef
    DeploymentState  DeploymentState
}
```

```go
type HistoricalBest struct {
    CandidateID      string
    CandidateHash    string
    Score            map[string]float64
    EvidenceRef      string
    AcceptedAt       time.Time
    StillDeployed    bool
}
```

```go
type GroupBest struct {
    GroupID           string
    CandidateID       string
    EvaluationRef     string
    Score             map[string]float64
}
```

```go
type RoundParetoFront struct {
    RoundID       string
    CandidateIDs  []string
    EvaluationRefs []string
    ComputedBy    string
}
```

建议挂在独立的不可变状态对象上：

```go
type EvolutionEvidenceState struct {
    OriginalBaseline  OriginalBaseline
    CurrentAccepted   AcceptedVersion
    HistoricalBest    HistoricalBest
    GroupBest         map[string]GroupBest
    RoundPareto       map[string]RoundParetoFront
}
```

存储：

- `OriginalBaseline`：复用①-A基线快照；
- 其他四类：新增进化证据/候选评价表，不放进①-A实体；
- `EvolutionRun`只保存当前状态指针和摘要字段。

当前接受版本与历史最佳不同的情况：

```text
历史最佳 = 曾经被Evaluator确认的最高质量版本
当前接受版本 = 当前部署/运行的版本
```

例如历史最佳因后续环境不兼容、回滚、部署失败或人工撤回而不再运行。回滚不能删除历史最佳记录。

---

## 8. 节点12与`applyGroupDecision`

两者职责不同，不能重复实现：

### ②节点12

负责生成“本组证据上的更新候选”：

```go
type GroupUpdate struct {
    GroupID          string
    GroupBest        GroupBest
    ParetoFront      RoundParetoFront
    EvaluatorVerdict EvaluationVerdict
}
```

### ①-B `applyGroupDecision`

负责把已确认的组结果应用到任务级控制状态：

```go
func (r *EvolutionRun) ApplyGroupDecision(res HypothesisGroupResult)
```

当前代码中的 `BestCandidateID` 更新仍然过于宽泛：它信任调用方传入的字符串。应改为只接受Evaluator签名/引用的结果：

```go
type EvaluatedBest struct {
    CandidateID   string
    EvaluationID  string
    EvaluatorID   string
    Verdict       EvaluationVerdict
    EvidenceHash  string
}
```

```go
func (r *EvolutionRun) ApplyEvaluatorDecision(
    res HypothesisGroupResult,
    best *EvaluatedBest,
) error
```

强制规则：

```go
if best == nil ||
   best.Verdict != VerdictAccepted ||
   best.EvaluatorID == "" ||
   best.EvidenceHash == "" {
    return ErrUntrustedEvaluatorResult
}
```

同时：

- `applyGroupDecision` 不再接受任意 `BestCandidateID`；
- 退步组、无效组、未决组不得修改当前接受版本；
- 只有Evaluator产生的 `Accepted` 评价可以推进 `CurrentAccepted`；
- 所有组结果仍必须落库，退步结果不可删除。

---

## 9. PR拆分

建议拆成5个PR。

### PR ②-1：组协议与证据状态

实现：

```go
HypothesisGroupInput
HypothesisGroupRecord
OriginalBaseline
AcceptedVersion
HistoricalBest
GroupBest
RoundParetoFront
```

验收断言：

```go
assert input.Entry.ContractHash != ""
assert input.GroupBudget.Parent() != nil
assert originalBaseline.Immutable
assert historicalBest != currentAccepted 可同时存在
```

### PR ②-2：瓶颈分析与机会模型

实现：

```go
AnalyzeBottleneck(...)
EstimateOpportunity(...)
BuildDependencyContext(...)
```

验收：

- 无 profiling 时返回 `ANALYSIS_LIMITED`；
- 依赖饱和被标记为 `DEPENDENCY_SATURATED`；
- 没有证据不能返回高置信度；
- `N=ceil(budget/10)` 且限制在1~20。

### PR ②-3：假设生成、风险和可证伪校验

实现：

```go
Generate(...)
ValidateHypothesis(...)
CheckFalsifiability(...)
AssessRisk(...)
```

验收：

- 未声明指标的假设不能进入③；
- 无法物化的变更不能进入③；
- 缺用户信息返回 `NEEDS_USER_INPUT`；
- 不支持的变更类型被拒绝；
- 重复候选不消耗预算；
- `ValidatedParameters`之外的参数变更被拒绝。

### PR ②-4：搜索计划、策略和组预算

实现：

```go
SelectStrategy(...)
BuildSearchPlan(...)
AllocateHypothesisBudget(...)
```

验收：

- ②不能增加任务级预算；
- 所有子池总额不超过组池；
- 策略选择是确定性的；
- 策略版本来自 `internal/meta`；
- 组预算耗尽返回 `INCONCLUSIVE`，不是`REJECTED`。

### PR ②-5：候选轮接收、组决策与Evaluator门禁

实现：

```go
ReceiveCandidateRound(...)
DecideGroup(...)
ApplyEvaluatorDecision(...)
ResolveGroupContinuation(...)
```

验收：

- 有一个可信Accepted → `CONFIRMED`；
- 全部有效实验且全部Regression且预算用尽 → `REJECTED`；
- 有Inconclusive → `INCONCLUSIVE`；
- 基础设施无效/依赖饱和 → `VOID`；
- VOID不增加失败计数；
- 退步组不覆盖当前最优；
- 重复组消息幂等；
- 未经Evaluator签名的BestCandidate不能更新全局状态。

---

## 10. ②必须补齐、否则③会返工的内容

在进入③之前，②必须固定以下契约：

1. `HypothesisGroupInput/Record`；
2. 假设不可变身份和版本；
3. `CandidateChange`五类变更类型；
4. 变更类型与Adapter能力矩阵；
5. 可证伪规则结构；
6. 风险等级和`NEEDS_USER_INPUT`协议；
7. 搜索策略枚举及版本引用；
8. 组预算向候选逻辑预算的分配规则；
9. 组停止条件；
10. 组内候选轮协议；
11. 候选轮结果分类，至少区分：
    - `ACCEPTED`
    - `REGRESSION`
    - `INCONCLUSIVE`
    - `INVALID`
    - `INFRASTRUCTURE_INVALID`
    - `DEPENDENCY_SATURATED`
12. 五个基准/最优概念的数据模型；
13. 当前最优只能由Evaluator更新的授权边界；
14. 原始基线与当前最优的双重收益计算输入；
15. Pareto前沿输入输出；
16. 候选去重所需的`candidate_hash/contract_hash/env_fingerprint/dataset_version`；
17. 基线漂移重测计数器；
18. Search Set、Confirmation Set、Holdout Set隔离标识；
19. 组记录和候选记录的不可变审计引用；
20. 组恢复、重复投递和幂等规则。

否则③至少会返工：

- 候选身份；
- 候选预算；
- 变更物化接口；
- 评价分类；
- Pareto计算输入；
- 当前最优比较基准；
- 实验缓存键；
- 无效实验排除逻辑；
- 回传给②的轮结果协议。

最关键的落地修改是：当前①-B的 `HypothesisGroupResult` 可以保留作为控制协议，但必须新增②侧的 `HypothesisGroupRecord`、五类状态结构和Evaluator可信结果引用；并将 `applyGroupDecision` 改为不能仅凭 `BestCandidateID` 更新全局最优。
