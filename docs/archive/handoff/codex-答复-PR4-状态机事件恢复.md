> 状态：ARCHIVED_MIXED —— 原始 transcript，不得作为实现依据。
>
> 有效规格已抽取到：
> - `docs/design/evolution-core-flow-design.md` — 四层嵌套主流程。**本文件 `:134-1735` 是全文最完整的副本**
>   （含 §11 状态机、§12 实现验收 PENDING、§13 评审记录；② 那份只嵌到 §10.2 就断了）
> - 本文 §1「两套状态机合并」与 §2「终止原因与 EventKind」（本文件 `:1739` 起）—— 是 `statemachine.Machine`
>   与 `evolution_events` 的决策来源；当前实现状态见 `docs/gap-analysis/design-docs-landed-status.md`
>
> 本文件属 ①-B 的第 4 个 PR 范围（状态机/事件/恢复），**不是 ②③ 的设计**。

---

2026-12-05T07:54:50.532265Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
2026-12-05T07:54:50.548096Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
OpenAI Codex v0.165.0
--------
workdir: /Users/zmb/study/RSIPlateform
model: gpt-5.6-luna
provider: openai
approval: never
sandbox: danger-full-access
reasoning effort: low
reasoning summaries: none
session id: 01a24532-c79c-7970-a807-0a552de85cd3
--------
user
# 上下文

RSI 平台（Go + PostgreSQL + Gin），通用程序自进化平台。设计文档 `docs/design/evolution-core-flow-design.md`。

## 已完成（main = 0de7b11）

### ①-A 全部 24 节点
接入 1-5 / 发现 6-11 / 验证 12-20 / 冻结 21-24。含 `AccessContext`（Environment/ResourcePolicy/Binding/Dependencies/Workspace/Discovery/Validation/Dataset/ContractHashes/ContractApproval/FrozenContract/Baseline/EvolutionEntry）。

### ①-B 前三个 PR
- **#59** `evolution_run.go`：6 个控制节点（INIT_OR_RESUME/PREFLIGHT/ALLOCATE_BUDGET/DISPATCH_HYPOTHESIS/CONSUME_GROUP_DECISION/FINALIZE）+ `EvolutionState` 6 态 + `ResolveStopReason` + `EvolutionCheckpoint`/`RestoreChecked`（三方 hash 校验）+ `EvolutionRunRegistry`
- **#60** `evolution_budget.go`：五级 `BudgetPool`（任务/组/候选/实验/重试），`BudgetVector{Experiments, Retries}`
- **#61** `group_decision.go`：`HypothesisGroupDecision` 4 种（CONFIRMED/REJECTED/INCONCLUSIVE/VOID）、`GroupContinuationRequest` 2 种（NEXT_GROUP/STOP）、`DecideGroup`、`applyGroupDecision`（幂等 + 最优保护）、`ResolveGroupContinuation`

## 现有 statemachine 包（关键，不要重写）

`internal/statemachine/transition_guard.go`：

```go
type ActorKind string  // SYSTEM / EVALUATOR / USER / SCHEDULER
type Actor struct { Kind ActorKind; ID, Note string }

type EventKind string
// 优先级：CONTRACT_MISMATCH(50) > ROLLBACK_FAIL(40) > CANCEL(30) > PAUSE(20) > NORMAL(10)
func PriorityOf(k EventKind) int
func Resolve(a, b EventKind) EventKind

type TransitionRecord struct {
    EntityType, EntityID, From, To string
    Actor Actor
    EventKind EventKind
    IdempotencyKey string   // entityType|entityID|seq
    Seq int64
}
func IdempotencyKey(entityType, entityID string, seq int64) string
func (m *Machine) Transition(entityType, from, to string, actor Actor) (TransitionRecord, error)
func (m *Machine) IsTerminal(entityType, state string) bool
func (m *Machine) TerminalStates(entityType string) []string
```

注意：现有 `Resolve` 只裁决两个 EventKind 谁优先，返回 EventKind，不返回目标状态。`Transition` 不接收 EventKind 参数（内部按 NORMAL 处理？需确认）。

## 我当前的实现（可能与 statemachine 重复）

`evolution_run.go` 里：
```go
type EvolutionState string  // Init/Running/Paused/Completed/Blocked/Cancelled
var legalEvolutionTransitions = map[EvolutionState][]EvolutionState{...}
func (r *EvolutionRun) TransitionTo(to EvolutionState) error  // 检查终态 + 迁移表

type EvolutionStopReason string  // COMPLETED_TARGET_REACHED / BLOCKED_CONTRACT_INVALID / ...
type StopInput struct { ContractMismatch, RollbackFailed, CancelRequested, TargetReached, BudgetExhausted, NoImprovementLimitHit bool }
func ResolveStopReason(in StopInput) EvolutionStopReason  // 独立 if 链
```

# 我的问题（PR-4 范围：状态机/事件/恢复集成）

## 1. 两套状态机怎么合并

`statemachine.Machine.Transition(entityType, from, to, actor)` 是通用的，而我在 `EvolutionRun.TransitionTo(to)` 里又写了一遍终态检查 + 迁移表。

- 应该让 `EvolutionRun` 内部**委托**给 `statemachine.Machine`，还是保留自己的迁移表、只复用 `Machine` 做记录？
- `Machine` 需要为每个实体类型注册迁移表。`EvolutionRun` 的 6 态该在哪注册？启动时全局注册一次，还是每个 run 各注册？
- `Machine.Transition` 不接收 `EventKind`，那 `TransitionRecord.EventKind` 怎么填？需要改签名吗？改的话会破坏既有调用方吗？

## 2. 两套终止原因怎么合并

`ResolveStopReason(StopInput)` 与 `statemachine.Resolve(a, b EventKind)`：

- 两者优先级顺序一致（contract > rollback > cancel），但一个是 bool 字段集合、一个是事件对裁决。应该怎么统一？
- `EvolutionStopReason` 是「终止原因」（业务语义），`EventKind` 是「触发事件」（机制语义）。它们是一一映射还是多对一？请给映射表。
- `StopReasonTargetReached/BudgetExhausted/NoImprovement` 在 `EventKind` 里没有对应（只有 NORMAL/PAUSE/CANCEL/ROLLBACK_FAIL/CONTRACT_MISMATCH）。是新增 EventKind，还是这三类走 NORMAL？

## 3. PAUSE 与恢复

我现在有 `EvolutionStatePaused` 但 `StopReason` 里没有 pause 相关项（暂停不是终止）。

- 暂停时预算怎么处理？保留预占还是释放？
- 恢复后 `CurrentGroupNo` / `ConsecutiveNoImprovement` 是否保留？（我认为保留，但暂停期间可能有外部变化）
- 检查点 `RestoreChecked` 已校验契约/环境/数据三方 hash。暂停恢复也需要校验吗？还是只有崩溃恢复需要？

## 4. 崩溃恢复的完整性

`RestoreChecked` 现在只校验三方 hash + 恢复组号/最优候选/连续无改进计数。还缺什么？

- **进行中的组**（DISPATCH 了但没收到 CONSUME）怎么恢复？重投还是作废？
- **进行中的实验**（③④ 层的执行中任务）怎么处理？①-B 需要知道它们吗？
- 预算池状态怎么恢复？`BudgetPool` 现在只在内存，重启即丢。是我在 `evolution_budget.go` 里加 `Snapshot/Restore`，还是从数据库账本重放？
- `groupLog`（幂等簿记）必须持久化吗？不持久化的后果是什么？

## 5. 事件队列

- ①-B 需要自己的事件队列吗？还是直接同步调用？
- 如果需要，用什么（表？channel？现有有类似实现吗）？
- 事件顺序性要求是什么？同一 run 的事件必须严格有序吗？

## 6. PR-4 拆分与验收

- PR-4 拆几个小 PR？
- 每个的可写成 Go 测试的验收断言？

## 7. 遗漏项

按设计文档 §11（状态机/事件/幂等）和 §12（可审计），①-B 还缺什么？缺了会让 ② 返工？

---
要求：直接给可执行结论，每条能转成类型定义、函数签名或测试断言。不要写「建议进一步考虑」。

2026-12-05T07:54:55.623747Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
warning: Codex is ignoring 1 unrecognized configuration setting. Check for typos or deprecated settings.
  user (/Users/zmb/.codex/config.toml): `disable_response_storage` is ignored.
warning: Codex is ignoring 1 unrecognized configuration setting. Check for typos or deprecated settings.
  user (/Users/zmb/.codex/config.toml): `disable_response_storage` is ignored.
2026-12-05T07:55:08.106971Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
codex
我先核对设计文档 §11/§12、现有 `statemachine` 实现，以及 ①-B 的三个文件，确保结论直接对应当前代码而不是抽象建议。
exec
/bin/zsh -lc "sed -n '1,240p' docs/design/evolution-core-flow-design.md && printf '\\n--- statemachine ---\\n' && sed -n '1,260p' internal/statemachine/transition_guard.go && printf '\\n--- evolution files ---\\n' && rg --files | rg 'evolution_(run|budget|group_decision)|statemachine'" in /Users/zmb/study/RSIPlateform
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

--- statemachine ---
package statemachine

import (
	"errors"
	"fmt"
)

// 本文件实现状态迁移的「判定层」：终态保护、事件优先级裁决、迁移结果、幂等键。
//
// 设计依据：docs/design/evolution-core-flow-design.md §11
//
// 为什么判定层和存储层要分开——
//
// 判定层是纯函数：给一个 (entity, from, to, eventKind)，回答「能不能转、为什么不能」。
// 存储层负责行锁、event_seq 分配、事务提交。
// 分开的理由：
//   - 判定层能脱离数据库单测，测试快且覆盖全
//   - 存储层改动不会破坏判定语义
//   - 判定逻辑被多处复用（API 校验、流程编排、测试断言）时行为一致
//
// 反例：如果把判定和落库写在一起，任何一处漏用行锁都会让整个判定语义失效。

// 判定层错误。用哨兵错误而非字符串，让调用方能 errors.Is 分流。
var (
	// ErrTerminalState 表示源状态是终态，禁止任何迁移。
	//
	// 与 ErrIllegalTransition 区分：这是「正常业务拒绝」（终态本来就不该动），
	// 不是「调用方写错了状态名」。
	ErrTerminalState = errors.New("源状态是终态，禁止迁移")

	// ErrIllegalTransition 表示迁移表中没有这条边。
	//
	// 通常是调用方传了错误的状态名，或跳过了必经的中间状态。
	ErrIllegalTransition = errors.New("非法状态迁移")

	// ErrUnknownEntity 表示实体类型未注册。
	ErrUnknownEntity = errors.New("未注册的实体类型")
)

// ActorKind 是迁移发起方类型。
//
// 需求文档第 9 条要求「解冻只能由有权限的人手动点击」，因此必须能区分
// 人工操作与系统自动操作 —— 否则「人工确认」只是句空话。
type ActorKind string

const (
	// ActorSystem 是平台内部组件（流程编排、定时任务）。
	ActorSystem ActorKind = "SYSTEM"
	// ActorEvaluator 是评价器（负责更新当前最优）。
	ActorEvaluator ActorKind = "EVALUATOR"
	// ActorUser 是人（人工冻结、解冻、取消）。
	ActorUser ActorKind = "USER"
	// ActorScheduler 是调度器（分配实验、触发重试）。
	ActorScheduler ActorKind = "SCHEDULER"
)

// Actor 是迁移发起方。
type Actor struct {
	Kind ActorKind `json:"kind"`
	// ID 是具体标识（用户 ID、组件实例名）。
	ID string `json:"id,omitempty"`
	// Note 是原因说明。人工操作（解冻、取消）必须填写，否则审计无法还原意图。
	Note string `json:"note,omitempty"`
}

// EventKind 是触发迁移的事件类型，决定并发裁决优先级。
//
// 优先级顺序（数值越大越优先）：
//
//	CONTRACT_MISMATCH > ROLLBACK_FAIL > CANCEL > PAUSE > NORMAL
//
// 为什么是这五级、且顺序不可调整——
//   - CONTRACT_MISMATCH：契约已变更，后续任何执行都基于失效前提，必须最先拦
//   - ROLLBACK_FAIL：环境已脏，继续跑实验得到的是错数据，且会污染后续所有结论
//   - CANCEL：人工终止意图
//   - PAUSE：人工暂停意图（可恢复，所以低于 CANCEL）
//   - NORMAL：正常业务推进（任何时刻都可被上面四类打断）
type EventKind string

const (
	// EventNormal 是正常业务推进（进入下一状态）。
	EventNormal EventKind = "NORMAL"
	// EventPause 是人工暂停。
	EventPause EventKind = "PAUSE"
	// EventCancel 是人工取消。
	EventCancel EventKind = "CANCEL"
	// EventRollbackFail 是回滚核对失败。
	EventRollbackFail EventKind = "ROLLBACK_FAIL"
	// EventContractMismatch 是契约 Hash 不一致。
	EventContractMismatch EventKind = "CONTRACT_MISMATCH"
)

// eventPriorities 是事件优先级表。数值越大越优先。
//
// 集中在一处定义，避免各模块各写一份导致漂移 —— 漂移后表现为
// 「同一个并发场景在不同路径下结论不同」，极难排查。
var eventPriorities = map[EventKind]int{
	EventNormal:           10,
	EventPause:            20,
	EventCancel:           30,
	EventRollbackFail:     40,
	EventContractMismatch: 50,
}

// PriorityOf 返回事件优先级值。未登记的事件类型返回 0（最低）。
func PriorityOf(k EventKind) int {
	return eventPriorities[k]
}

// Resolve 裁决两个并发事件中哪个生效。
//
// 同优先级时返回第一个参数（保持确定性：不引入随机或时序依赖，
// 否则同一场景两次运行可能给出不同结论）。
func Resolve(a, b EventKind) EventKind {
	if PriorityOf(b) > PriorityOf(a) {
		return b
	}
	return a
}

// TransitionRecord 是一条迁移记录。
//
// 需求文档第 12 条要求所有判断可审计，因此这条记录必须能独立回答：
// 谁（Actor）、在什么时间（由存储层填）、因为什么（Note）、从哪到哪（From/To）、
// 由什么事件触发（EventKind）、如何去重（IdempotencyKey）。
type TransitionRecord struct {
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	From       string    `json:"from"`
	To         string    `json:"to"`
	Actor      Actor     `json:"actor"`
	EventKind  EventKind `json:"event_kind"`
	// IdempotencyKey 由判断层生成（确定性），存储层用它做重复检测。
	IdempotencyKey string `json:"idempotency_key"`
	// Seq 由存储层分配（判定层留空）。
	Seq int64 `json:"seq,omitempty"`
}

// IdempotencyKey 生成确定性幂等键。
//
// 格式 entityType|entityID|seq。用 seq 而不含时间戳，因为时间戳每次调用都不同，
// 无法识别「同一事件被投递两次」。
//
// 设计文档 §11.2：event_seq 在 (entity_type, entity_id) 内严格单调递增 ——
// 因此 (entity, id, seq) 三元组唯一确定一次迁移。
func IdempotencyKey(entityType, entityID string, seq int64) string {
	return fmt.Sprintf("%s|%s|%d", entityType, entityID, seq)
}

// Transition 执行一次判定，返回记录或错误。
//
// 判定顺序（顺序本身是语义的一部分）：
//  1. 实体类型是否注册
//  2. 源状态是否终态 —— 终态拒绝优先于「边不存在」，因为它是最可能的误用
//  3. 迁移边是否存在
//
// 为什么终态检查放在边检查之前：如果先检查边，一个终态会得到
// 「非法迁移」，调用方会去查状态名拼写，而真正原因是「任务已经结束了」。
func (m *Machine) Transition(entityType, from, to string, actor Actor) (TransitionRecord, error) {
	if _, ok := m.transitions[entityType]; !ok {
		return TransitionRecord{}, fmt.Errorf("%w: %s", ErrUnknownEntity, entityType)
	}

	if m.IsTerminal(entityType, from) {
		return TransitionRecord{}, fmt.Errorf("%w: %s 是终态，不能迁移到 %s",
			ErrTerminalState, from, to)
	}

	if !m.CanTransition(entityType, from, to) {
		return TransitionRecord{}, fmt.Errorf("%w: %s → %s",
			ErrIllegalTransition, from, to)
	}

	return TransitionRecord{
		EntityType: entityType,
		From:       from,
		To:         to,
		Actor:      actor,
		EventKind:  EventNormal,
		// 判定层不知道 seq，用 from→to 生成一个可用的占位键；
		// 真正入库时由存储层用分配的 seq 重新生成。
		IdempotencyKey: IdempotencyKey(entityType, from+"->"+to, 0),
	}, nil
}

// IsTerminal 判断某状态是否为该实体的终态。
func (m *Machine) IsTerminal(entityType, state string) bool {
	terms, ok := m.terminal[entityType]
	if !ok {
		return false
	}
	return terms[state]
}

// TerminalStates 返回该实体的全部终态（顺序不确定，仅用于遍历）。
func (m *Machine) TerminalStates(entityType string) []string {
	terms := m.terminal[entityType]
	out := make([]string, 0, len(terms))
	for s := range terms {
		out = append(out, s)
	}
	return out
}

--- evolution files ---
internal/statemachine/transition_guard_test.go
internal/statemachine/statemachine.go
internal/statemachine/transition_guard.go
internal/statemachine/statemachine_test.go
internal/controlplane/evolution_budget_test.go
internal/controlplane/evolution_budget.go
internal/controlplane/evolution_run.go
internal/controlplane/evolution_run_test.go

2026-12-05T07:55:14.836388Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
exec
/bin/zsh -lc "rg -n '"'^## 11|''^## 12|状态机|事件|幂等|审计|预算|检查点|恢复|队列'"' docs/design/evolution-core-flow-design.md && sed -n '1,280p' internal/statemachine/statemachine.go && sed -n '1,320p' internal/controlplane/evolution_run.go && sed -n '1,260p' internal/controlplane/evolution_budget.go" in /Users/zmb/study/RSIPlateform
 succeeded in 0ms:
15:业务只提供「程序或运行制品 + 环境 + 外部依赖信息 + 硬约束」。平台负责编排、契约冻结、资源限制、正确性门禁、统计评价、回滚和审计。
66:| 11 | 发现回滚、恢复和清理能力 | |
75:| 20 | 验证回滚、恢复和清理 | **必要能力，缺失则阻断** |
91:3. 维护全局预算账本（§8）
112:| 9 | 设置组级预算、停止条件和失败计数 |
141:| 7 | 分配候选级实验预算 |
142:| 8 | 分配重复实验和重试预算 |
189:| 20 | 停止组件、清理资源并恢复状态 |
282:- **证伪**：所有候选完成实验且均为 `REGRESSION`（实验有效），且候选预算用尽
283:- **未决**：出现 `INCONCLUSIVE` 或预算未用尽
299:每 `N = ceil(总候选预算/10)`（1~20）个候选重测一次基线。
303:## 8. 预算账本
305:### 8.1 五级预算
330:### 8.4 超预算处理
364:- 访问审计必填：`accessor_id / role / dataset_id / purpose / timestamp / task_id / candidate_id / granted_by`
459:## 11. 状态机
479:  3. 校验迁移合法性 + 事件优先级裁决
485:- 事件优先级（CONTRACT_MISMATCH > ROLLBACK_FAIL > CANCEL > PAUSE > 普通）**在步骤 3 裁决**
492:- 全局预算耗尽 → 禁止生成新实验
493:- 人工 PAUSED → 禁止自动恢复
496:终态只允许：查询、审计写入、导出归档。**禁止**任何迁移。
499:### 11.5 PAUSED 恢复
503:  一致 → 恢复 paused_from_state
504:  不一致 → BLOCKED_CONTRACT_INVALID，不恢复
509:## 12. 实现验收（PENDING）
531:| 2 | 有条件通过 | 需补状态机、判定标准、预算账本、数据契约、独立复验 |
// Package statemachine 实现 Task/Candidate/Experiment 状态机（对应 docs《核心数据模型》15 节）。
//
// 提供状态转换合法性检查（CanTransition），非法转换拒绝，为幂等与并发控制打基础。
package statemachine

// 实体类型常量。
const (
	EntityTask       = "task"
	EntityCandidate  = "candidate"
	EntityExperiment = "experiment"
)

// Task 主链状态（docs 15.1）。
var taskMainStates = []string{
	"CREATED", "DISCOVERING", "BASELINING", "ANALYZING", "PLANNING",
	"OPTIMIZING", "EXPERIMENTING", "EVALUATING", "ITERATING", "COMPLETED",
}

// Machine 状态机，transitions[entity][from][to] 表示合法转换。
//
// terminal[entity][state] 标记终态：终态不允许任何出边迁移（见 transition_guard.go）。
// 用独立的 terminal 集合而不是「查出边是否为空」判断，理由：
//   - 出边为空可能是「忘了加边」（bug），终态是「刻意不允许」（语义）
//   - 两者的处理不同：前者要修，后者是正常业务拒绝
//   - 显式集合让「哪些状态是终态」可读、可测、可审计
type Machine struct {
	transitions map[string]map[string]map[string]bool
	terminal    map[string]map[string]bool
}

func New() *Machine {
	m := &Machine{
		transitions: map[string]map[string]map[string]bool{},
		terminal:    map[string]map[string]bool{},
	}
	m.initTask()
	m.initCandidate()
	m.initExperiment()
	m.initTerminals()
	return m
}

// markTerminal 把一个状态登记为终态。
func (m *Machine) markTerminal(entity, state string) {
	if m.terminal[entity] == nil {
		m.terminal[entity] = map[string]bool{}
	}
	m.terminal[entity][state] = true
}

// initTerminals 登记三个实体的终态集合（设计文档 §11.1）。
//
// 与迁移表分开维护的原因：终态是「语义声明」，应当集中可见。
// 若只靠「出边为空」推断，一旦有人误加一条终态出边，终态保护就静默失效。
func (m *Machine) initTerminals() {
	// Task 终态：正常完成 / 取消 / 失败 / 预算耗尽
	for _, s := range []string{"COMPLETED", "CANCELLED", "FAILED", "BUDGET_EXCEEDED"} {
		m.markTerminal(EntityTask, s)
	}
	// Candidate 终态：采纳 / 拒绝
	for _, s := range []string{"ACCEPTED", "REJECTED"} {
		m.markTerminal(EntityCandidate, s)
	}
	// Experiment 终态：成功 / 失败 / 无效
	for _, s := range []string{"SUCCEEDED", "FAILED", "INVALID"} {
		m.markTerminal(EntityExperiment, s)
	}
}

func (m *Machine) add(entity, from, to string) {
	if m.transitions[entity] == nil {
		m.transitions[entity] = map[string]map[string]bool{}
	}
	if m.transitions[entity][from] == nil {
		m.transitions[entity][from] = map[string]bool{}
	}
	m.transitions[entity][from][to] = true
}

func (m *Machine) addChain(entity string, states []string) {
	for i := 0; i < len(states)-1; i++ {
		m.add(entity, states[i], states[i+1])
	}
}

func (m *Machine) initTask() {
	m.addChain(EntityTask, taskMainStates)
	// 迭代回环（评价后继续搜索，docs 15.1 ITERATING）
	m.add(EntityTask, "EVALUATING", "OPTIMIZING")
	m.add(EntityTask, "ITERATING", "OPTIMIZING")
	// 特殊状态：主链任意状态（除终态 COMPLETED）可取消/失败/预算耗尽/暂停，并可恢复
	mainExceptFinal := taskMainStates[:len(taskMainStates)-1]
	for _, s := range mainExceptFinal {
		m.add(EntityTask, s, "CANCELLED")
		m.add(EntityTask, s, "FAILED")
		m.add(EntityTask, s, "BUDGET_EXCEEDED")
		m.add(EntityTask, s, "PAUSED")
		m.add(EntityTask, "PAUSED", s)
	}
}

func (m *Machine) initCandidate() {
	m.addChain(EntityCandidate, []string{
		"GENERATED", "VALIDATING", "BUILDING", "TESTING",
		"READY_FOR_EXPERIMENT", "EXPERIMENTING", "EVALUATING",
	})
	m.add(EntityCandidate, "EVALUATING", "ACCEPTED")
	m.add(EntityCandidate, "EVALUATING", "REJECTED")
}

func (m *Machine) initExperiment() {
	m.addChain(EntityExperiment, []string{
		"CREATED", "QUEUED", "SCHEDULED", "RUNNING", "COLLECTING",
	})
	m.add(EntityExperiment, "COLLECTING", "SUCCEEDED")
	m.add(EntityExperiment, "COLLECTING", "FAILED")
	m.add(EntityExperiment, "COLLECTING", "INVALID")
	m.add(EntityExperiment, "RUNNING", "FAILED")
}

// CanTransition 判断状态转换是否合法（docs 15.4 StateMachine.CanTransition）。
func (m *Machine) CanTransition(entityType, from, to string) bool {
	entityMap, ok := m.transitions[entityType]
	if !ok {
		return false
	}
	fromMap, ok := entityMap[from]
	if !ok {
		return false
	}
	return fromMap[to]
}
package controlplane

import (
	"fmt"
	"sync"
	"time"
)

// 本文件实现 ①-B：程序进化控制入口的状态与模型。
//
// 设计依据：docs/design/evolution-core-flow-design.md §1
//
// 设计文档对 ①-B 只有一句话：「循环调度 · 不重走 ①-A」。
// 这不足以实现 —— 没有节点、没有状态枚举、没有持久化模型。
//
// 若就这么写一段 for 循环，② 会发现「组级结束」和「全局终止」没有边界，
// 于是自行实现全局终止，进而与预算、恢复、状态机全部冲突。
//
// 因此 ①-B 固化为 **6 个控制节点 + 任务级状态机**。
//
// 最关键的一条边界：
//
//	② 判定「这一组假设结束了，结果是什么」
//	①-B 判定「整个进化任务是否继续」
//
// 把这两件事分开，② 的实现才不会越权。

// EvolutionControlNode 是 ①-B 的控制节点。
type EvolutionControlNode string

const (
	// NodeInitOrResume 从初始或检查点恢复任务。
	//
	// 必须校验契约/环境/数据集三方 hash：
	// 重启期间底层可能已变（环境重装、依赖升级、数据集被替换），
	// 不校验就继续等于拿新前提解释旧结果。
	NodeInitOrResume EvolutionControlNode = "INIT_OR_RESUME"

	// NodePreflight 做最终校验：契约仍冻结、能力齐备、预算未耗尽。
	NodePreflight EvolutionControlNode = "PREFLIGHT"

	// NodeAllocateBudget 为本组分配预算（从任务级总账本切子池）。
	NodeAllocateBudget EvolutionControlNode = "ALLOCATE_BUDGET"

	// NodeDispatchHypothesis 调用 ② 创建一组假设。
	//
	// 只传冻结的上下文与本组预算，不传任何可变的中间状态 ——
	// ② 若能看到「上一组失败的具体数值」，很容易不自觉地针对它调参，
	// 那就不是盲测，是在拟合。
	NodeDispatchHypothesis EvolutionControlNode = "DISPATCH_HYPOTHESIS_GROUP"

	// NodeConsumeGroupDecision 接收 ② 的组级决策，判定是否继续。
	NodeConsumeGroupDecision EvolutionControlNode = "CONSUME_GROUP_DECISION"

	// NodeFinalize 释放预算、写终态。
	NodeFinalize EvolutionControlNode = "FINALIZE"
)

// evolutionControlOrder 是控制节点的固定顺序。
var evolutionControlOrder = []EvolutionControlNode{
	NodeInitOrResume,
	NodePreflight,
	NodeAllocateBudget,
	NodeDispatchHypothesis,
	NodeConsumeGroupDecision,
	NodeFinalize,
}

// EvolutionControlNodeOrder 返回控制节点顺序（副本）。
func EvolutionControlNodeOrder() []EvolutionControlNode {
	out := make([]EvolutionControlNode, len(evolutionControlOrder))
	copy(out, evolutionControlOrder)
	return out
}

// EvolutionState 是进化任务状态。
type EvolutionState string

const (
	// EvolutionStateInit 表示已创建但未开始。
	EvolutionStateInit EvolutionState = "INIT"
	// EvolutionStateRunning 表示正在调度假设组。
	EvolutionStateRunning EvolutionState = "RUNNING"
	// EvolutionStatePaused 表示暂停（可恢复）。
	EvolutionStatePaused EvolutionState = "PAUSED"
	// EvolutionStateCompleted 表示正常完成（终态）。
	EvolutionStateCompleted EvolutionState = "COMPLETED"
	// EvolutionStateBlocked 表示因硬条件阻断（终态）。
	EvolutionStateBlocked EvolutionState = "BLOCKED"
	// EvolutionStateCancelled 表示被取消（终态）。
	EvolutionStateCancelled EvolutionState = "CANCELLED"
)

// IsTerminal 判断是否终态。
func (s EvolutionState) IsTerminal() bool {
	switch s {
	case EvolutionStateCompleted, EvolutionStateBlocked, EvolutionStateCancelled:
		return true
	}
	return false
}

// legalEvolutionTransitions 是允许的状态迁移。
//
// 刻意不支持「运行中 → Init」：
// 回到初始态会丢掉已完成的工作与预算账，
// 看起来像「重置」，实际是「账本对不上」。
var legalEvolutionTransitions = map[EvolutionState][]EvolutionState{
	EvolutionStateInit:      {EvolutionStateRunning, EvolutionStateBlocked, EvolutionStateCancelled},
	EvolutionStateRunning:   {EvolutionStatePaused, EvolutionStateCompleted, EvolutionStateBlocked, EvolutionStateCancelled},
	EvolutionStatePaused:    {EvolutionStateRunning, EvolutionStateCancelled},
	EvolutionStateCompleted: {},
	EvolutionStateBlocked:   {},
	EvolutionStateCancelled: {},
}

// EvolutionStopReason 是终止原因。
type EvolutionStopReason string

const (
	// StopReasonNone 表示尚未终止。
	StopReasonNone EvolutionStopReason = ""
	// StopReasonTargetReached 表示达到目标。
	StopReasonTargetReached EvolutionStopReason = "COMPLETED_TARGET_REACHED"
	// StopReasonNoImprovement 表示连续多组无改进。
	StopReasonNoImprovement EvolutionStopReason = "COMPLETED_NO_IMPROVEMENT"
	// StopReasonBudgetExhausted 表示预算耗尽。
	StopReasonBudgetExhausted EvolutionStopReason = "COMPLETED_BUDGET_EXHAUSTED"
	// StopReasonContractInvalid 表示契约/环境/数据集不一致。
	StopReasonContractInvalid EvolutionStopReason = "BLOCKED_CONTRACT_INVALID"
	// StopReasonRollbackFailed 表示回滚失败。
	StopReasonRollbackFailed EvolutionStopReason = "BLOCKED_ROLLBACK_FAILED"
	// StopReasonCancelled 表示用户取消。
	StopReasonCancelled EvolutionStopReason = "CANCELLED"
)

// StopInput 是终止判定的输入。
type StopInput struct {
	TargetReached         bool
	ContractMismatch      bool
	RollbackFailed        bool
	CancelRequested       bool
	BudgetExhausted       bool
	NoImprovementLimitHit bool
}

// ResolveStopReason 按固定优先级判定终止原因。
//
// 优先级（codex 定案，我认同）：
//
//	契约不一致 > 回滚失败 > 取消 > 目标达成 / 预算耗尽 / 无改进
//
// 为什么契约不一致排在最高：
// 它意味着实验前提已经不可信。此时报「达到目标」，
// 是在用一个不可信的数字宣布成功。
//
// 为什么回滚失败排第二：
// 环境已脏，后续任何结论都建立在污染状态上。
func ResolveStopReason(in StopInput) EvolutionStopReason {
	switch {
	case in.ContractMismatch:
		return StopReasonContractInvalid
	case in.RollbackFailed:
		return StopReasonRollbackFailed
	case in.CancelRequested:
		return StopReasonCancelled
	case in.TargetReached:
		return StopReasonTargetReached
	case in.BudgetExhausted:
		return StopReasonBudgetExhausted
	case in.NoImprovementLimitHit:
		return StopReasonNoImprovement
	default:
		return StopReasonNone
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
	// TaskBudget 是任务级预算池（五级账本的根）。
	//
	// 由 ①-B 独占：其他层只能使用被分配的子池。
	// 若每层都能直接改总账本，「这组花了多少」这个问题就永远答不上来。
	TaskBudget *BudgetPool `json:"-"`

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
func (r *EvolutionRun) TransitionTo(to EvolutionState) error {
	if r.State.IsTerminal() {
		return fmt.Errorf("任务已处于终态 %s，不可迁移到 %s", r.State, to)
	}
	allowed, ok := legalEvolutionTransitions[r.State]
	if !ok {
		return fmt.Errorf("未知状态 %s", r.State)
	}
	for _, s := range allowed {
		if s == to {
			r.State = to
			r.UpdatedAt = time.Now()
			r.Version++
			return nil
		}
	}
	return fmt.Errorf("不允许从 %s 迁移到 %s", r.State, to)
}

// EvolutionCheckpoint 是检查点。
//
// 恢复的关键是「从哪个组、什么状态继续」，而不是「重头再来」。
// 重头来会重复创建已提交的组、重复消耗预算。
type EvolutionCheckpoint struct {
	EvolutionRunID     string         `json:"evolution_run_id"`
	GroupNo            int            `json:"group_no"`
	GroupID            string         `json:"group_id"`
	State              EvolutionState `json:"state"`
	ContractHash       string         `json:"contract_hash"`
	EnvironmentHash    string         `json:"environment_hash"`
	DatasetVersionHash string         `json:"dataset_version_hash"`
	ConsecutiveNoImprovement int      `json:"consecutive_no_improvement"`
	BestCandidateID    string         `json:"best_candidate_id,omitempty"`
	Version            int64          `json:"version"`
	CreatedAt          time.Time      `json:"created_at"`
}

// Snapshot 生成检查点。
func (r *EvolutionRun) Snapshot() EvolutionCheckpoint {
	return EvolutionCheckpoint{
		EvolutionRunID:           r.ID,
		GroupNo:                  r.CurrentGroupNo,
		GroupID:                  r.CurrentGroupID,
		State:                    r.State,
package controlplane

import (
	"fmt"
	"sync"
)

// 本文件实现 ①-B 的层级预算账本。
//
// 设计依据：docs/design/evolution-core-flow-design.md §8
//
// 为什么必须分五级而不是一个总账本：
//
//	一个总账本无法回答「这组假设花掉多少」。
//	而 ② 在组级决策时必须知道「本组预算是否耗尽」——
//	否则它会一直生成候选直到全局预算用完，
//	第一组就把整个任务的预算吃掉，后面几组无预算可用。
//
// 层级结构：
//
//	①-B 任务级总账本
//	  └── ② 假设组预算池
//	       └── ③ 候选逻辑预算池
//	            └── ④ 实验尝试预算池
//	                 └── retry 重试预算池
//
// 与 optimizer.BudgetLedger 的关系：
//
//	那个是二级账本（实验/重试），面向单次优化任务。
//	本文件是五级账本，面向多组假设的进化任务。
//	两者不合并：合并会让「组」这个概念渗进 optimizer 包，
//	而那是个纯粹的统计/搜索包，不该知道假设组的存在。

// BudgetVector 是预算向量（多维额度）。
//
// 用向量而不是单个数字：
// 实验次数、重试次数、token 消耗、wall-clock 时间
// 这几类预算的消耗速率完全不同，合成一个数字无法约束其中任意一个。
type BudgetVector struct {
	Experiments int `json:"experiments"`
	Retries     int `json:"retries"`
}

// Sub 逐项相减。
func (v BudgetVector) Sub(o BudgetVector) BudgetVector {
	return BudgetVector{
		Experiments: v.Experiments - o.Experiments,
		Retries:     v.Retries - o.Retries,
	}
}

// Add 逐项相加。
func (v BudgetVector) Add(o BudgetVector) BudgetVector {
	return BudgetVector{
		Experiments: v.Experiments + o.Experiments,
		Retries:     v.Retries + o.Retries,
	}
}

// Gte 判断 v 是否逐项 >= o。
func (v BudgetVector) Gte(o BudgetVector) bool {
	return v.Experiments >= o.Experiments && v.Retries >= o.Retries
}

// IsNegative 判断是否有负分量。
func (v BudgetVector) IsNegative() bool {
	return v.Experiments < 0 || v.Retries < 0
}

// BudgetUsage 是账本状态快照。
type BudgetUsage struct {
	ExperimentsReserved  int
	ExperimentsConsumed  int
	ExperimentsAvailable int
	RetriesReserved      int
	RetriesConsumed      int
	RetriesAvailable     int
}

// budgetReservation 是一次预占记录。
type budgetReservation struct {
	ID     string
	Amount BudgetVector
	// released 标记已释放：重复释放只生效一次。
	//
	// 必须显式标记而不是靠「从 map 里删除」：
	// 删除后第二次释放查不到记录，就可能被当成「新预占」再扣一次。
	released bool
}

// BudgetPool 是一个层级的预算池。
type BudgetPool struct {
	mu   sync.Mutex
	id   string
	name string

	// parent 是父池（nil 表示任务级）。
	//
	// 消耗要向上传播：父池必须看到子池实际花了多少，
	// 否则任务级总账本永远显示「没花」，
	// 直到某一刻突然发现超额。
	parent *BudgetPool

	limit BudgetVector
	// reserved 是当前已预占（含已消耗部分）。
	//
	// 语义：预占时增加，释放时按「预占量 - 实际用量」归还。
	// 用「含已消耗」而非「未消耗部分」：这样 available = limit - reserved，
	// 计算简单且不会出现「消耗了但预占已清」的中间态。
	reserved int
	reservedR int
	consumed int
	consumedR int

	// children 是子池。
	children map[string]*BudgetPool

	// active 是活跃预占，释放时按 ID 查回。
	active map[string]*budgetReservation
}

// NewBudgetPool 创建预算池。
func NewBudgetPool(id, name string, limit BudgetVector) *BudgetPool {
	return &BudgetPool{
		id:       id,
		name:     name,
		limit:    limit,
		children: map[string]*BudgetPool{},
		active:   map[string]*budgetReservation{},
	}
}

// ID 返回池标识。
func (p *BudgetPool) ID() string { return p.id }

// Name 返回池名称。
func (p *BudgetPool) Name() string { return p.name }

// Depth 返回层级深度（任务级为 1）。
func (p *BudgetPool) Depth() int {
	d := 1
	for cur := p.parent; cur != nil; cur = cur.parent {
		d++
	}
	return d
}

// Limit 返回总额度。
func (p *BudgetPool) Limit() BudgetVector {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.limit
}

// Available 返回剩余可用额度。
func (p *BudgetPool) Available() BudgetVector {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.availableLocked()
}

// availableLocked 是 Available 的无锁版本（调用方已持锁）。
//
// 只减 p.reserved，**不再减子池预占**。
//
// 为什么：AllocateChild 时已经把子池额度记进父池的 p.reserved（「划走」）。
// 若这里再减一遍子池的 reserved，就是重复扣减 ——
// 子池每预占一次，父池可用会被扣两次。
//
// 修正前实测：父池 10、划给子池 6 后 available=4（对）；
// 子池再预占 2，父池 available 变成 2（错，应为 4）。
func (p *BudgetPool) availableLocked() BudgetVector {
	return BudgetVector{
		Experiments: p.limit.Experiments - p.reserved,
		Retries:     p.limit.Retries - p.reservedR,
	}
}

// Usage 返回使用情况快照。
func (p *BudgetPool) Usage() BudgetUsage {
	p.mu.Lock()
	defer p.mu.Unlock()
	avail := p.availableLocked()
	return BudgetUsage{
		ExperimentsReserved:  p.reserved,
		ExperimentsConsumed:  p.consumed,
		ExperimentsAvailable: avail.Experiments,
		RetriesReserved:      p.reservedR,
		RetriesConsumed:      p.consumedR,
		RetriesAvailable:     avail.Retries,
	}
}

// AllocateChild 创建子池。
//
// 分配时立即从父池「划走」额度（记入父池 reserved），
// 而不是等到子池真正预占时再扣 ——
// 那样两个子池可能各自看到「父池还有 8」然后各要 8，合计 16 超额。
func (p *BudgetPool) AllocateChild(id string, amount BudgetVector) (*BudgetPool, error) {
	if amount.IsNegative() {
		return nil, fmt.Errorf("子池额度不能为负：%+v", amount)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	// 检查与划扣在同一临界区完成。
	//
	// 分开写（先查后扣）在并发下必然超卖 ——
	// 两个 goroutine 都通过检查，然后都划扣。
	avail := p.availableLocked()
	if !avail.Gte(amount) {
		return nil, fmt.Errorf("父池 %s 余量不足：需要 %+v，可用 %+v", p.id, amount, avail)
	}

	if _, exists := p.children[id]; exists {
		return nil, fmt.Errorf("子池 %s 已存在", id)
	}

	child := &BudgetPool{
		id:       id,
		name:     id,
		parent:   p,
		limit:    amount,
		children: map[string]*BudgetPool{},
		active:   map[string]*budgetReservation{},
	}
	p.children[id] = child
	// 从父池「划走」：记入父池的 reserved
	p.reserved += amount.Experiments
	p.reservedR += amount.Retries

	return child, nil
}

// Reserve 预占额度。
//
// 检查余量与扣减在同一临界区内完成 —— 分开写必然超卖。
func (p *BudgetPool) Reserve(amount BudgetVector) (*BudgetReservation, error) {
	if amount.IsNegative() {
		return nil, fmt.Errorf("预占额度不能为负：%+v", amount)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	avail := p.availableLocked()
	if !avail.Gte(amount) {
		return nil, fmt.Errorf("预算池 %s 余量不足：需要 %+v，可用 %+v", p.id, amount, avail)
	}

	p.reserved += amount.Experiments
	p.reservedR += amount.Retries

	res := &budgetReservation{
		ID:     fmt.Sprintf("%s-%d", p.id, len(p.active)+1),
		Amount: amount,
	}
	p.active[res.ID] = res


2026-12-05T07:55:21.400152Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
exec
/bin/zsh -lc "sed -n '450,525p' docs/design/evolution-core-flow-design.md; sed -n '300,520p' internal/controlplane/evolution_run.go; sed -n '260,560p' internal/controlplane/evolution_budget.go" in /Users/zmb/study/RSIPlateform
 succeeded in 0ms:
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
  PAUSED / RESUMING
```

### 11.2 迁移原子性（唯一方案）
```
事务内：
  1. SELECT ... FOR UPDATE 锁定 (entity_type, entity_id)
  2. 读 version
  3. 校验迁移合法性 + 事件优先级裁决
  4. INSERT transitions(event_seq = max+1, ...)
  5. UPDATE entity SET state=?, version=version+1 WHERE version=?
  6. COMMIT
```
- **不用「唯一约束冲突后重试」**，用行锁从根上避免
- 事件优先级（CONTRACT_MISMATCH > ROLLBACK_FAIL > CANCEL > PAUSE > 普通）**在步骤 3 裁决**

### 11.3 关键禁止迁移
- 契约 Hash 不一致 → 禁止进入 `OPTIMIZING`
- 回滚失败 → 禁止继续任何实验，升级 `BLOCKED_ROLLBACK_FAILURE`
- 无正确性/回滚能力 → 禁止进入优化
- 环境无效 → 不计入假设失败计数
- 全局预算耗尽 → 禁止生成新实验
- 人工 PAUSED → 禁止自动恢复

### 11.4 终态保护
终态只允许：查询、审计写入、导出归档。**禁止**任何迁移。
例外：`BLOCKED_*` 可由人工创建**新任务**（原任务永久停留）。

### 11.5 PAUSED 恢复
```
PAUSED 持久化：paused_from_state / paused_at / paused_by / state_snapshot
RESUME 校验：contract_hash + env_fingerprint 与快照一致
  一致 → 恢复 paused_from_state
  不一致 → BLOCKED_CONTRACT_INVALID，不恢复
```

---

## 12. 实现验收（PENDING）

以下属于**实现产物**，设计阶段无法提供，必须作为实施里程碑：

| 项 | 状态 |
|---|---|
| 三类适配器（在线服务/批处理/编译器）真实实现 | `PENDING_IMPLEMENTATION_EVIDENCE` |
| 事务并发、回滚失败、数据隔离、统计流程实现级测试 | `PENDING_IMPLEMENTATION_EVIDENCE` |
| Alpha Spending + BCa 的统计实现验证 | `PENDING_IMPLEMENTATION_EVIDENCE` |
| 全流程端到端跑通三类程序 | `PENDING_IMPLEMENTATION_EVIDENCE` |

**未完成上述前，项目整体不得声明最终 ACCEPTED。**

---

## 13. 评审记录

type EvolutionCheckpoint struct {
	EvolutionRunID     string         `json:"evolution_run_id"`
	GroupNo            int            `json:"group_no"`
	GroupID            string         `json:"group_id"`
	State              EvolutionState `json:"state"`
	ContractHash       string         `json:"contract_hash"`
	EnvironmentHash    string         `json:"environment_hash"`
	DatasetVersionHash string         `json:"dataset_version_hash"`
	ConsecutiveNoImprovement int      `json:"consecutive_no_improvement"`
	BestCandidateID    string         `json:"best_candidate_id,omitempty"`
	Version            int64          `json:"version"`
	CreatedAt          time.Time      `json:"created_at"`
}

// Snapshot 生成检查点。
func (r *EvolutionRun) Snapshot() EvolutionCheckpoint {
	return EvolutionCheckpoint{
		EvolutionRunID:           r.ID,
		GroupNo:                  r.CurrentGroupNo,
		GroupID:                  r.CurrentGroupID,
		State:                    r.State,
		ContractHash:             r.ContractHash,
		EnvironmentHash:          r.EnvironmentHash,
		DatasetVersionHash:       r.DatasetVersionHash,
		ConsecutiveNoImprovement: r.ConsecutiveNoImprovement,
		BestCandidateID:          r.BestCandidateID,
		Version:                  r.Version,
		CreatedAt:                time.Now(),
	}
}

// Restore 从检查点恢复（不校验 hash）。
//
// 仅用于测试与已确认一致性的场景。
// 生产恢复路径必须用 RestoreChecked。
func (r *EvolutionRun) Restore(cp EvolutionCheckpoint) {
	r.ID = cp.EvolutionRunID
	r.CurrentGroupNo = cp.GroupNo
	r.CurrentGroupID = cp.GroupID
	r.State = cp.State
	r.ContractHash = cp.ContractHash
	r.EnvironmentHash = cp.EnvironmentHash
	r.DatasetVersionHash = cp.DatasetVersionHash
	r.ConsecutiveNoImprovement = cp.ConsecutiveNoImprovement
	r.BestCandidateID = cp.BestCandidateID
	r.Version = cp.Version
	r.UpdatedAt = time.Now()
}

// RestoreExpectation 是恢复时的期望值（来自当前实际环境）。
type RestoreExpectation struct {
	ContractHash       string
	EnvironmentHash    string
	DatasetVersionHash string
}

// RestoreChecked 带三方 hash 校验的恢复。
//
// 恢复场景是「进程重启后继续」。但重启期间底层可能已变：
// 环境重装、依赖升级、数据集被替换。
// 不校验就继续，等于拿新前提去解释旧结果 ——
// 那个「当前最优」可能在新环境下根本不成立。
func (r *EvolutionRun) RestoreChecked(cp EvolutionCheckpoint, exp *RestoreExpectation) error {
	if exp == nil {
		return fmt.Errorf("恢复必须提供期望 hash")
	}
	if cp.ContractHash != exp.ContractHash {
		return fmt.Errorf("契约 hash 不一致（检查点 %s，当前 %s）：重启期间契约已变",
			cp.ContractHash, exp.ContractHash)
	}
	if cp.EnvironmentHash != exp.EnvironmentHash {
		return fmt.Errorf("环境 hash 不一致（检查点 %s，当前 %s）：重启期间环境已变",
			cp.EnvironmentHash, exp.EnvironmentHash)
	}
	if cp.DatasetVersionHash != exp.DatasetVersionHash {
		return fmt.Errorf("数据版本 hash 不一致（检查点 %s，当前 %s）：重启期间数据集已变",
			cp.DatasetVersionHash, exp.DatasetVersionHash)
	}

	r.Restore(cp)
	return nil
}

// EvolutionRunRegistry 管理 EvolutionRun 与 AccessRun 的一一对应。
type EvolutionRunRegistry struct {
	mu   sync.Mutex
	byID map[string]*EvolutionRun
	// byAccessRun 保证「一个 AccessRun 只能有一个 EvolutionRun」。
	byAccessRun map[string]string
}

// NewEvolutionRunRegistry 创建注册表。
func NewEvolutionRunRegistry() *EvolutionRunRegistry {
	return &EvolutionRunRegistry{
		byID:        map[string]*EvolutionRun{},
		byAccessRun: map[string]string{},
	}
}

// CreateFrom 从上下文创建 EvolutionRun。
//
// 同一 AccessRun 只能创建一个：①-A 只跑一次，
// 允许创建多个等于让两份调度并行消耗同一份预算，账会乱。
func (g *EvolutionRunRegistry) CreateFrom(ctx AccessContext) (*EvolutionRun, error) {
	run := NewEvolutionRunFrom(ctx)
	if run == nil {
		return nil, fmt.Errorf("上下文不满足创建条件：需要已冻结契约与进化入口")
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if existingID, ok := g.byAccessRun[run.AccessRunID]; ok {
		return nil, fmt.Errorf("该 AccessRun 已存在进化任务 %s：一个接入运行只能创建一个", existingID)
	}

	g.byID[run.ID] = run
	g.byAccessRun[run.AccessRunID] = run.ID
	return run, nil
}

// GetByAccessRun 按 AccessRunID 取 EvolutionRun。
func (g *EvolutionRunRegistry) GetByAccessRun(accessRunID string) (*EvolutionRun, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	id, ok := g.byAccessRun[accessRunID]
	if !ok {
		return nil, false
	}
	r, ok := g.byID[id]
	return r, ok
}

// Get 按 ID 取 EvolutionRun。
func (g *EvolutionRunRegistry) Get(id string) (*EvolutionRun, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.byID[id]
	return r, ok
}

// Count 返回任务数量。
func (g *EvolutionRunRegistry) Count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.byID)
}

// EvolutionNodeDetail 是单个控制节点的对外表示。
type EvolutionNodeDetail struct {
	Order int    `json:"order"`
	ID    string `json:"id"`
	Purpose string `json:"purpose"`
}

// EvolutionPlanResponse 是 GET /api/v1/evolution/plan 的返回体。
type EvolutionPlanResponse struct {
	Total int                   `json:"total"`
	Nodes []EvolutionNodeDetail `json:"nodes"`
}

// evolutionNodePurposes 是控制节点的用途说明（对外展示）。
var evolutionNodePurposes = map[EvolutionControlNode]string{
	NodeInitOrResume:         "初始化或从检查点恢复（校验契约/环境/数据三方 hash）",
	NodePreflight:            "最终校验：契约仍冻结、能力齐备、预算未耗尽",
	NodeAllocateBudget:       "为本组分配预算（从任务级总账本切子池）",
	NodeDispatchHypothesis:   "调用策略层创建一组假设（不传可变中间状态）",
	NodeConsumeGroupDecision: "接收组级决策，判定整个任务是继续还是终止",
	NodeFinalize:             "释放未用预算、写终态",
}

// BuildEvolutionPlanResponse 构造 ①-B 控制节点计划。
//
// 这是 ①-B 的对外出口。没有它，控制节点的定义会被 Go 链接器裁掉 ——
// 那种「实现了但二进制里没有」的情况最难发现。
func BuildEvolutionPlanResponse() EvolutionPlanResponse {
	order := EvolutionControlNodeOrder()
	resp := EvolutionPlanResponse{Total: len(order)}
	for i, n := range order {
		resp.Nodes = append(resp.Nodes, EvolutionNodeDetail{
			Order:   i + 1,
			ID:      string(n),
			Purpose: evolutionNodePurposes[n],
		})
	}
	return resp
}

// EvolutionBudgetPlan 是五级预算层级的对外表示。
type EvolutionBudgetPlan struct {
	Depth int                `json:"depth"`
	Levels []EvolutionBudgetLevel `json:"levels"`
}

// EvolutionBudgetLevel 是单层预算的说明。
type EvolutionBudgetLevel struct {
	Level int    `json:"level"`
	Owner string `json:"owner"`
	Scope string `json:"scope"`
}

// BuildEvolutionBudgetPlan 返回五级预算层级定义。
//
// 这个函数除了给前端展示，还有一个作用：
//
//	让层级预算账本成为可达代码。没有生产出口的话，
//	Go 链接器会把整个账本实现裁掉 ——
//	测试全绿、代码写完，二进制里却没有这段逻辑。
func BuildEvolutionBudgetPlan() EvolutionBudgetPlan {
	// 实际建一次池，确保实现路径可达（同时也验证了构造不会 panic）
	root := NewBudgetPool("plan:task", "task", BudgetVector{Experiments: 1, Retries: 1})
	_, _ = root.AllocateChild("plan:group", BudgetVector{Experiments: 1, Retries: 1})

	levels := []EvolutionBudgetLevel{
		{Level: 1, Owner: "①-B", Scope: "任务级总账本：进化的全部预算来源"},
		{Level: 2, Owner: "②", Scope: "假设组预算池：一组假设能花多少"},
		{Level: 3, Owner: "③", Scope: "候选逻辑预算池：一轮候选能花多少"},
		{Level: 4, Owner: "④", Scope: "实验尝试预算池：单次实验能花多少"},
		{Level: 5, Owner: "④-retry", Scope: "重试预算池：与实验额度分离，防一个卡住的候选拖死其他候选"},
	}
	return EvolutionBudgetPlan{Depth: len(levels), Levels: levels}

	return &BudgetReservation{ID: res.ID, Amount: amount, pool: p}, nil
}

// BudgetReservation 是一次预占的句柄。
type BudgetReservation struct {
	ID     string       `json:"id"`
	Amount BudgetVector `json:"amount"`
	pool   *BudgetPool
}

// Release 释放预占，used 是实际消耗量。
//
// 未使用的部分归还给池，已使用的部分记为 consumed。
// 重复释放同一个 ID 只生效一次 —— 否则一次误调用就能把额度「刷」回来，
// 账本完全失去约束力。
func (p *BudgetPool) Release(id string, used BudgetVector) {
	p.mu.Lock()
	res, ok := p.active[id]
	if !ok || res.released {
		p.mu.Unlock()
		return
	}
	res.released = true

	// 实际用量不能超过预占量：超了说明调用方在「用完再报」，
	// 那会把账目扣成负数。
	useE, useR := used.Experiments, used.Retries
	if useE > res.Amount.Experiments {
		useE = res.Amount.Experiments
	}
	if useR > res.Amount.Retries {
		useR = res.Amount.Retries
	}
	if useE < 0 {
		useE = 0
	}
	if useR < 0 {
		useR = 0
	}

	// 归还「预占 - 已用」
	p.reserved -= res.Amount.Experiments - useE
	p.reservedR -= res.Amount.Retries - useR
	p.consumed += useE
	p.consumedR += useR
	p.mu.Unlock()

	// 消耗向上传播
	//
	// 父池必须知道子池实际花了多少，否则任务级总账本永远显示「没花」。
	// 注意：只传播 consumed，不传播 reserved ——
	// 子池的 reserved 已经在 AllocateChild 时计入父池了，
	// 再传播一次会重复计算。
	if useE != 0 || useR != 0 {
		p.propagateConsumed(BudgetVector{Experiments: useE, Retries: useR})
	}
}

// propagateConsumed 把消耗向上传播给所有祖先池。
func (p *BudgetPool) propagateConsumed(used BudgetVector) {
	for cur := p.parent; cur != nil; cur = cur.parent {
		cur.mu.Lock()
		cur.consumed += used.Experiments
		cur.consumedR += used.Retries
		cur.mu.Unlock()
	}
}

// ReleaseAll 释放本池全部未释放的预占。
//
// 任务终止时调用。不释放的话，那份额度会永久悬空 ——
// 重启后新任务拿不到，而老任务已经不在了，没人会去释放它。
func (p *BudgetPool) ReleaseAll() {
	p.mu.Lock()
	ids := make([]string, 0, len(p.active))
	for id, r := range p.active {
		if !r.released {
			ids = append(ids, id)
		}
	}
	p.mu.Unlock()

	for _, id := range ids {
		// 视为「全部未使用」直接归还
		p.Release(id, BudgetVector{})
	}

	// 递归处理子池
	p.mu.Lock()
	children := make([]*BudgetPool, 0, len(p.children))
	for _, c := range p.children {
		children = append(children, c)
	}
	p.mu.Unlock()

	for _, c := range children {
		c.ReleaseAll()
	}
}

2026-12-05T07:55:26.908727Z ERROR codex_models_manager::manager: failed to refresh available models: request timed out
codex
可执行结论如下。

## 1. 两套状态机合并

### 结论

`EvolutionRun` 不保留迁移表，也不重复实现终态判断；统一委托 `statemachine.Machine`。

新增实体类型：

```go
const EntityEvolutionRun = "evolution_run"
```

在 `statemachine.New()` 中全局注册一次：

```go
func (m *Machine) initEvolutionRun()
```

注册状态：

```text
INIT → RUNNING
INIT → BLOCKED
INIT → CANCELLED

RUNNING → PAUSED
RUNNING → COMPLETED
RUNNING → BLOCKED
RUNNING → CANCELLED

PAUSED → RUNNING
PAUSED → CANCELLED
```

终态：

```text
COMPLETED
BLOCKED
CANCELLED
```

`Machine` 是无状态规则对象，不应按 run 注册。每个 `EvolutionRun` 只保存当前状态和迁移记录。

### EventKind 改造

新增带事件的方法，保留原签名兼容已有调用方：

```go
func (m *Machine) Transition(
    entityType, from, to string,
    actor Actor,
) (TransitionRecord, error) {
    return m.TransitionWithEvent(
        entityType, from, to, actor, EventNormal,
    )
}

func (m *Machine) TransitionWithEvent(
    entityType, from, to string,
    actor Actor,
    event EventKind,
) (TransitionRecord, error)
```

`EvolutionRun`：

```go
func (r *EvolutionRun) TransitionTo(
    machine *statemachine.Machine,
    to EvolutionState,
    actor statemachine.Actor,
    event statemachine.EventKind,
) (statemachine.TransitionRecord, error)
```

内部只做：

1. 当前状态转字符串；
2. 调用 `TransitionWithEvent`；
3. 成功后更新 `State`、`Version`、`UpdatedAt`；
4. 返回迁移记录。

不得再检查 `legalEvolutionTransitions` 或 `IsTerminal()`。

同时删除 `legalEvolutionTransitions`，避免双重事实源。

### 重要修复

当前：

```go
IdempotencyKey(entityType, from+"->"+to, 0)
```

不能作为生产幂等键。设计要求是事务内分配 `event_seq` 后生成：

```go
IdempotencyKey(entityType, entityID, seq)
```

因此 `TransitionRecord` 需要允许判定阶段暂不生成最终 key：

```go
IdempotencyKey string
Seq            int64
```

持久化层在锁内分配 `seq` 后补齐：

```go
record.Seq = nextSeq
record.IdempotencyKey =
    statemachine.IdempotencyKey(entityType, entityID, nextSeq)
```

当前 `Transition` 缺少 `entityID`，应改为：

```go
func (m *Machine) TransitionWithEvent(
    entityType, entityID, from, to string,
    actor Actor,
    event EventKind,
) (TransitionRecord, error)
```

原 `Transition` 可保留为兼容包装，但只能用于纯判定测试，不能用于生产落库。

---

## 2. 终止原因与 EventKind

两者不一一映射。

- `EventKind`：并发裁决和迁移机制。
- `EvolutionStopReason`：进化业务结果。

关系是“多个业务原因映射到同一个事件”，而不是反过来。

| StopReason | EventKind | 说明 |
|---|---|---|
| `COMPLETED_TARGET_REACHED` | `NORMAL` | 正常完成 |
| `COMPLETED_NO_IMPROVEMENT` | `NORMAL` | 正常完成 |
| `COMPLETED_BUDGET_EXHAUSTED` | `NORMAL` | 正常完成 |
| `BLOCKED_CONTRACT_INVALID` | `CONTRACT_MISMATCH` | 契约/环境/数据前提失效 |
| `BLOCKED_ROLLBACK_FAILED` | `ROLLBACK_FAIL` | 回滚后状态不可信 |
| `CANCELLED` | `CANCEL` | 用户取消 |
| 暂停 | `PAUSE` | 不是 StopReason，不进入终态 |

不要新增 `TARGET_REACHED`、`BUDGET_EXHAUSTED`、`NO_IMPROVEMENT` 三个 EventKind。它们不会参与危险事件抢占，统一使用 `NORMAL`。

将 `StopInput` 改为先收集事件，再做业务原因判定：

```go
func ResolveEvent(in StopInput) statemachine.EventKind
```

优先级使用现有：

```go
func Resolve(a, b EventKind) EventKind
```

但 `ResolveStopReason` 仍保留，因为它负责业务语义：

```go
func ResolveStopReason(in StopInput) EvolutionStopReason
```

测试必须断言：

```go
ResolveEvent(StopInput{
    ContractMismatch: true,
    CancelRequested:  true,
}) == EventContractMismatch
```

以及：

```go
ResolveStopReason(StopInput{
    ContractMismatch: true,
    TargetReached:    true,
}) == StopReasonContractInvalid
```

---

## 3. PAUSE 与恢复

### 预算

暂停时：

- 已消耗预算：不可返还；
- 已预占但未消耗预算：保持预占；
- 不调用 `ReleaseAll()`；
- 暂停期间禁止新实验、新组和新预占；
- 取消或终止时才释放未使用预占。

增加：

```go
func (p *BudgetPool) Freeze() error
func (p *BudgetPool) Unfreeze() error
func (p *BudgetPool) IsFrozen() bool
```

暂停状态下：

```go
Reserve(...) -> ErrBudgetPoolFrozen
AllocateChild(...) -> ErrBudgetPoolFrozen
```

### 运行进度

以下字段必须保留：

```text
CurrentGroupNo
CurrentGroupID
ConsecutiveNoImprovement
BestCandidateID
TaskBudget
groupLog
paused_from_state
paused_at
paused_by
```

暂停不是回滚，也不是新任务。

### 暂停检查点

暂停和崩溃恢复统一使用 `RestoreChecked`，不能只对崩溃恢复校验。

设计要求明确：

```text
contract_hash + env_fingerprint
```

当前实现还必须校验 `DatasetVersionHash`，因此三方 hash 校验继续保留。

新增字段：

```go
type EvolutionCheckpoint struct {
    ...
    PausedFromState EvolutionState
    PausedAt        time.Time
    PausedBy        statemachine.Actor
}
```

恢复时：

```go
PAUSED + hash 一致 -> paused_from_state
PAUSED + hash 不一致 -> BLOCKED_CONTRACT_INVALID
```

人工暂停后禁止 scheduler 自动恢复。恢复必须显式携带用户 Actor：

```go
func (r *EvolutionRun) Resume(
    machine *statemachine.Machine,
    actor statemachine.Actor,
    exp *RestoreExpectation,
) error
```

并断言：

```go
actor.Kind == statemachine.ActorUser
```

---

## 4. 崩溃恢复完整性

当前检查点还缺少以下内容：

```go
type EvolutionCheckpoint struct {
    ...
    StopReason              EvolutionStopReason
    BudgetSnapshot          BudgetSnapshot
    GroupApplicationLog     []GroupApplication
    InFlightGroup           *InFlightGroup
    InFlightExperiments     []ExperimentRef
    LastTransitionSeq       int64
    Version                 int64
}
```

### 进行中的组

必须区分：

```go
type InFlightGroupStatus string

const (
    GroupDispatched InFlightGroupStatus = "DISPATCHED"
    GroupConsuming  InFlightGroupStatus = "CONSUMING"
)
```

恢复规则：

- `DISPATCHED` 且没有决策：重投同一个 `GroupID`；
- 重投必须使用同一个 `GroupID` 和幂等键；
- 不得创建新的组号；
- 已收到决策但应用未完成：重新执行 `applyGroupDecision`，依靠幂等；
- 无法确认结果完整性：作废该组，进入 `INCONCLUSIVE`，不得当作 `REJECTED`。

新增接口：

```go
func (r *EvolutionRun) RecoverInFlightGroup() RecoveryAction
```

断言：

```go
recovered.GroupID == checkpoint.InFlightGroup.GroupID
recovered.GroupNo == checkpoint.InFlightGroup.GroupNo
```

### 进行中的实验

①-B 不执行实验，也不拥有实验状态。它只保存引用：

```go
type ExperimentRef struct {
    ExperimentID string
    CandidateID  string
    GroupID      string
    Status       string
}
```

恢复时：

- ④ 已有终态：正常消费结果；
- `RUNNING/SCHEDULED/QUEUED`：由 ④ 的执行层查询并决定恢复或标记失败；
- ①-B 不直接重启 Worker；
- 结果不可确认：按 `INCONCLUSIVE` 返回，不计入假设失败。

### 预算恢复

不能只靠内存 `BudgetPool`。采用：

```text
PostgreSQL 预算账本作为事实源
+ BudgetPool Snapshot 作为快速恢复缓存
```

新增：

```go
type BudgetSnapshot struct {
    PoolID     string
    Name       string
    Limit      BudgetVector
    Reserved   BudgetVector
    Consumed   BudgetVector
    Children   []BudgetSnapshot
    Active     []ReservationSnapshot
}

func (p *BudgetPool) Snapshot() BudgetSnapshot
func RestoreBudgetPool(s BudgetSnapshot) (*BudgetPool, error)
```

数据库必须记录不可变预算事件：

```text
BUDGET_CHILD_ALLOCATED
BUDGET_RESERVED
BUDGET_RELEASED
BUDGET_CONSUMED
BUDGET_FROZEN
BUDGET_UNFROZEN
```

恢复流程：

1. 读取账本事件；
2. 按 `event_seq` 重放；
3. 生成 `BudgetPool`；
4. 与检查点的预算摘要比对；
5. 不一致则 `BLOCKED`，禁止继续实验。

### groupLog

必须持久化。

不持久化的后果：

- 重启后重复应用组决策；
- `BestCandidateID` 可能被退步组覆盖；
- `ConsecutiveNoImprovement` 重复累加；
- 预算重复释放；
- 事件审计链无法证明一次决策是否已应用。

建议改为可持久化结构：

```go
type GroupApplication struct {
    RunID            string
    GroupID          string
    GroupNo          int
    Decision         HypothesisGroupDecision
    Applied          bool
    BestCandidateID  string
    AppliedAt        time.Time
    IdempotencyKey   string
}
```

数据库唯一键：

```text
(run_id, group_id, idempotency_key)
```

---

## 5. 事件队列

### ①-B 是否需要队列

控制节点内部：

```text
同步调用
```

跨层边界：

```text
持久化事件/命令
```

不要使用 Go `channel` 作为业务队列。channel 重启即丢，无法满足恢复和审计。

最小事件模型：

```go
type EvolutionEvent struct {
    ID             string
    RunID          string
    GroupID        string
    Type           string
    Payload        []byte
    EventSeq       int64
    IdempotencyKey string
    CreatedAt      time.Time
    ProcessedAt    *time.Time
}
```

推荐 PostgreSQL 表：

```text
evolution_events
```

字段约束：

```text
UNIQUE(run_id, event_seq)
UNIQUE(idempotency_key)
```

同一 run 必须严格有序：

```text
event_seq 单调递增
```

不同 run 可以并行。

处理规则：

- 同一 run：按 `event_seq` 顺序消费；
- 重复事件：幂等返回成功；
- 事件缺口：暂停该 run，不允许跳过；
- 高优先级事件：可抢占尚未执行的普通事件；
- 已提交的普通迁移不能被回写覆盖，只能追加更高优先级迁移。

---

## 6. PR-4 拆分

拆成 5 个小 PR。

### PR-4.1：EvolutionRun 接入通用状态机

实现：

```go
EntityEvolutionRun
Machine.initEvolutionRun()
TransitionWithEvent(...)
EvolutionRun.TransitionTo(...)
```

验收断言：

```go
machine.CanTransition(EntityEvolutionRun, "INIT", "RUNNING") == true
machine.IsTerminal(EntityEvolutionRun, "COMPLETED") == true
```

以及：

```go
run.TransitionTo(..., COMPLETED, ...) == nil
run.TransitionTo(..., RUNNING, ...) errors.Is(ErrTerminalState)
```

### PR-4.2：事件优先级和终止原因统一

实现：

```go
ResolveEvent(StopInput) EventKind
TransitionWithEvent(...)
```

测试：

```go
Resolve(EventPause, EventCancel) == EventCancel
Resolve(EventCancel, EventRollbackFail) == EventRollbackFail
Resolve(EventRollbackFail, EventContractMismatch) == EventContractMismatch
```

业务测试：

```go
contract mismatch > rollback failure > cancel > normal
```

### PR-4.3：PAUSE/RESUME 和检查点扩展

实现：

```go
Freeze()
Unfreeze()
Pause(...)
Resume(...)
RestoreChecked(...)
```

测试：

- 暂停保留 `CurrentGroupNo`；
- 暂停保留 `BestCandidateID`；
- 暂停后禁止预算预占；
- hash 一致才能恢复；
- hash 不一致自动进入 `BLOCKED_CONTRACT_INVALID`；
- 非 USER Actor 不能恢复人工暂停。

### PR-4.4：预算和组决策恢复

实现：

```go
BudgetPool.Snapshot()
RestoreBudgetPool(...)
GroupApplication 持久化模型
RecoverInFlightGroup()
```

测试：

- snapshot/restore 前后 `Limit/Reserved/Consumed/Available` 相等；
- 重复 restore 不重复扣预算；
- `DISPATCHED` 组重启后仍使用同一 `GroupID`；
- 已应用组决策重复提交不改变最优候选；
- 退步组不能覆盖 `BestCandidateID`。

### PR-4.5：持久化事件与审计

实现：

```go
EvolutionEvent
event_seq
idempotency_key
```

测试：

- 同一 run 的事件 seq 严格递增；
- 重复事件只应用一次；
- 事件缺口阻止继续；
- 终态不能再产生迁移事件；
- 每条迁移记录包含 Actor、EventKind、From、To、Seq、IdempotencyKey；
- 并发推进同一 run 只有一个事务成功。

---

## 7. ①-B 当前遗漏项

这些必须在 ② 开始前补齐，否则 ② 会返工：

1. `evolution_run` 注册到通用状态机；
2. `TransitionWithEvent`；
3. 真实 `event_seq` 和幂等键；
4. 事务内状态迁移持久化；
5. `PAUSED` 的 `paused_from_state`；
6. 暂停预算冻结语义；
7. 检查点预算快照；
8. 检查点进行中组状态；
9. `groupLog` 持久化；
10. 实验引用，而不是由 ①-B 直接控制实验；
11. 事件持久化和同 run 顺序保证；
12. 终止原因与 EventKind 的明确映射；
13. 终态不可迁移；
14. 契约、环境、数据集三方 hash 恢复校验；
15. 审计字段：Actor、EventKind、From、To、Seq、幂等键、时间、版本；
16. 并发控制：`SELECT ... FOR UPDATE` + version compare；
17. `BLOCKED_*` 只能创建新任务，不能解冻原任务；
18. `INCONCLUSIVE` 不计入假设失败次数；
19. 退步组保留历史但不能覆盖当前最优；
20. 预算账本必须可从数据库重放。

最核心的落地原则是：

```text
Machine 负责状态迁移规则；
数据库事务负责顺序、版本、幂等和审计；
EvolutionRun 负责业务字段；
EventKind 负责并发优先级；
EvolutionStopReason 负责终止业务语义。
```

当前状态只能标记为 `PR-4 BLOCKED/PENDING`，不能标记 `ACCEPTED`，因为状态持久化、预算恢复、组日志持久化和并发事务尚未实现。
tokens used
25,827
可执行结论如下。

## 1. 两套状态机合并

### 结论

`EvolutionRun` 不保留迁移表，也不重复实现终态判断；统一委托 `statemachine.Machine`。

新增实体类型：

```go
const EntityEvolutionRun = "evolution_run"
```

在 `statemachine.New()` 中全局注册一次：

```go
func (m *Machine) initEvolutionRun()
```

注册状态：

```text
INIT → RUNNING
INIT → BLOCKED
INIT → CANCELLED

RUNNING → PAUSED
RUNNING → COMPLETED
RUNNING → BLOCKED
RUNNING → CANCELLED

PAUSED → RUNNING
PAUSED → CANCELLED
```

终态：

```text
COMPLETED
BLOCKED
CANCELLED
```

`Machine` 是无状态规则对象，不应按 run 注册。每个 `EvolutionRun` 只保存当前状态和迁移记录。

### EventKind 改造

新增带事件的方法，保留原签名兼容已有调用方：

```go
func (m *Machine) Transition(
    entityType, from, to string,
    actor Actor,
) (TransitionRecord, error) {
    return m.TransitionWithEvent(
        entityType, from, to, actor, EventNormal,
    )
}

func (m *Machine) TransitionWithEvent(
    entityType, from, to string,
    actor Actor,
    event EventKind,
) (TransitionRecord, error)
```

`EvolutionRun`：

```go
func (r *EvolutionRun) TransitionTo(
    machine *statemachine.Machine,
    to EvolutionState,
    actor statemachine.Actor,
    event statemachine.EventKind,
) (statemachine.TransitionRecord, error)
```

内部只做：

1. 当前状态转字符串；
2. 调用 `TransitionWithEvent`；
3. 成功后更新 `State`、`Version`、`UpdatedAt`；
4. 返回迁移记录。

不得再检查 `legalEvolutionTransitions` 或 `IsTerminal()`。

同时删除 `legalEvolutionTransitions`，避免双重事实源。

### 重要修复

当前：

```go
IdempotencyKey(entityType, from+"->"+to, 0)
```

不能作为生产幂等键。设计要求是事务内分配 `event_seq` 后生成：

```go
IdempotencyKey(entityType, entityID, seq)
```

因此 `TransitionRecord` 需要允许判定阶段暂不生成最终 key：

```go
IdempotencyKey string
Seq            int64
```

持久化层在锁内分配 `seq` 后补齐：

```go
record.Seq = nextSeq
record.IdempotencyKey =
    statemachine.IdempotencyKey(entityType, entityID, nextSeq)
```

当前 `Transition` 缺少 `entityID`，应改为：

```go
func (m *Machine) TransitionWithEvent(
    entityType, entityID, from, to string,
    actor Actor,
    event EventKind,
) (TransitionRecord, error)
```

原 `Transition` 可保留为兼容包装，但只能用于纯判定测试，不能用于生产落库。

---

## 2. 终止原因与 EventKind

两者不一一映射。

- `EventKind`：并发裁决和迁移机制。
- `EvolutionStopReason`：进化业务结果。

关系是“多个业务原因映射到同一个事件”，而不是反过来。

| StopReason | EventKind | 说明 |
|---|---|---|
| `COMPLETED_TARGET_REACHED` | `NORMAL` | 正常完成 |
| `COMPLETED_NO_IMPROVEMENT` | `NORMAL` | 正常完成 |
| `COMPLETED_BUDGET_EXHAUSTED` | `NORMAL` | 正常完成 |
| `BLOCKED_CONTRACT_INVALID` | `CONTRACT_MISMATCH` | 契约/环境/数据前提失效 |
| `BLOCKED_ROLLBACK_FAILED` | `ROLLBACK_FAIL` | 回滚后状态不可信 |
| `CANCELLED` | `CANCEL` | 用户取消 |
| 暂停 | `PAUSE` | 不是 StopReason，不进入终态 |

不要新增 `TARGET_REACHED`、`BUDGET_EXHAUSTED`、`NO_IMPROVEMENT` 三个 EventKind。它们不会参与危险事件抢占，统一使用 `NORMAL`。

将 `StopInput` 改为先收集事件，再做业务原因判定：

```go
func ResolveEvent(in StopInput) statemachine.EventKind
```

优先级使用现有：

```go
func Resolve(a, b EventKind) EventKind
```

但 `ResolveStopReason` 仍保留，因为它负责业务语义：

```go
func ResolveStopReason(in StopInput) EvolutionStopReason
```

测试必须断言：

```go
ResolveEvent(StopInput{
    ContractMismatch: true,
    CancelRequested:  true,
}) == EventContractMismatch
```

以及：

```go
ResolveStopReason(StopInput{
    ContractMismatch: true,
    TargetReached:    true,
}) == StopReasonContractInvalid
```

---

## 3. PAUSE 与恢复

### 预算

暂停时：

- 已消耗预算：不可返还；
- 已预占但未消耗预算：保持预占；
- 不调用 `ReleaseAll()`；
- 暂停期间禁止新实验、新组和新预占；
- 取消或终止时才释放未使用预占。

增加：

```go
func (p *BudgetPool) Freeze() error
func (p *BudgetPool) Unfreeze() error
func (p *BudgetPool) IsFrozen() bool
```

暂停状态下：

```go
Reserve(...) -> ErrBudgetPoolFrozen
AllocateChild(...) -> ErrBudgetPoolFrozen
```

### 运行进度

以下字段必须保留：

```text
CurrentGroupNo
CurrentGroupID
ConsecutiveNoImprovement
BestCandidateID
TaskBudget
groupLog
paused_from_state
paused_at
paused_by
```

暂停不是回滚，也不是新任务。

### 暂停检查点

暂停和崩溃恢复统一使用 `RestoreChecked`，不能只对崩溃恢复校验。

设计要求明确：

```text
contract_hash + env_fingerprint
```

当前实现还必须校验 `DatasetVersionHash`，因此三方 hash 校验继续保留。

新增字段：

```go
type EvolutionCheckpoint struct {
    ...
    PausedFromState EvolutionState
    PausedAt        time.Time
    PausedBy        statemachine.Actor
}
```

恢复时：

```go
PAUSED + hash 一致 -> paused_from_state
PAUSED + hash 不一致 -> BLOCKED_CONTRACT_INVALID
```

人工暂停后禁止 scheduler 自动恢复。恢复必须显式携带用户 Actor：

```go
func (r *EvolutionRun) Resume(
    machine *statemachine.Machine,
    actor statemachine.Actor,
    exp *RestoreExpectation,
) error
```

并断言：

```go
actor.Kind == statemachine.ActorUser
```

---

## 4. 崩溃恢复完整性

当前检查点还缺少以下内容：

```go
type EvolutionCheckpoint struct {
    ...
    StopReason              EvolutionStopReason
    BudgetSnapshot          BudgetSnapshot
    GroupApplicationLog     []GroupApplication
    InFlightGroup           *InFlightGroup
    InFlightExperiments     []ExperimentRef
    LastTransitionSeq       int64
    Version                 int64
}
```

### 进行中的组

必须区分：

```go
type InFlightGroupStatus string

const (
    GroupDispatched InFlightGroupStatus = "DISPATCHED"
    GroupConsuming  InFlightGroupStatus = "CONSUMING"
)
```

恢复规则：

- `DISPATCHED` 且没有决策：重投同一个 `GroupID`；
- 重投必须使用同一个 `GroupID` 和幂等键；
- 不得创建新的组号；
- 已收到决策但应用未完成：重新执行 `applyGroupDecision`，依靠幂等；
- 无法确认结果完整性：作废该组，进入 `INCONCLUSIVE`，不得当作 `REJECTED`。

新增接口：

```go
func (r *EvolutionRun) RecoverInFlightGroup() RecoveryAction
```

断言：

```go
recovered.GroupID == checkpoint.InFlightGroup.GroupID
recovered.GroupNo == checkpoint.InFlightGroup.GroupNo
```

### 进行中的实验

①-B 不执行实验，也不拥有实验状态。它只保存引用：

```go
type ExperimentRef struct {
    ExperimentID string
    CandidateID  string
    GroupID      string
    Status       string
}
```

恢复时：

- ④ 已有终态：正常消费结果；
- `RUNNING/SCHEDULED/QUEUED`：由 ④ 的执行层查询并决定恢复或标记失败；
- ①-B 不直接重启 Worker；
- 结果不可确认：按 `INCONCLUSIVE` 返回，不计入假设失败。

### 预算恢复

不能只靠内存 `BudgetPool`。采用：

```text
PostgreSQL 预算账本作为事实源
+ BudgetPool Snapshot 作为快速恢复缓存
```

新增：

```go
type BudgetSnapshot struct {
    PoolID     string
    Name       string
    Limit      BudgetVector
    Reserved   BudgetVector
    Consumed   BudgetVector
    Children   []BudgetSnapshot
    Active     []ReservationSnapshot
}

func (p *BudgetPool) Snapshot() BudgetSnapshot
func RestoreBudgetPool(s BudgetSnapshot) (*BudgetPool, error)
```

数据库必须记录不可变预算事件：

```text
BUDGET_CHILD_ALLOCATED
BUDGET_RESERVED
BUDGET_RELEASED
BUDGET_CONSUMED
BUDGET_FROZEN
BUDGET_UNFROZEN
```

恢复流程：

1. 读取账本事件；
2. 按 `event_seq` 重放；
3. 生成 `BudgetPool`；
4. 与检查点的预算摘要比对；
5. 不一致则 `BLOCKED`，禁止继续实验。

### groupLog

必须持久化。

不持久化的后果：

- 重启后重复应用组决策；
- `BestCandidateID` 可能被退步组覆盖；
- `ConsecutiveNoImprovement` 重复累加；
- 预算重复释放；
- 事件审计链无法证明一次决策是否已应用。

建议改为可持久化结构：

```go
type GroupApplication struct {
    RunID            string
    GroupID          string
    GroupNo          int
    Decision         HypothesisGroupDecision
    Applied          bool
    BestCandidateID  string
    AppliedAt        time.Time
    IdempotencyKey   string
}
```

数据库唯一键：

```text
(run_id, group_id, idempotency_key)
```

---

## 5. 事件队列

### ①-B 是否需要队列

控制节点内部：

```text
同步调用
```

跨层边界：

```text
持久化事件/命令
```

不要使用 Go `channel` 作为业务队列。channel 重启即丢，无法满足恢复和审计。

最小事件模型：

```go
type EvolutionEvent struct {
    ID             string
    RunID          string
    GroupID        string
    Type           string
    Payload        []byte
    EventSeq       int64
    IdempotencyKey string
    CreatedAt      time.Time
    ProcessedAt    *time.Time
}
```

推荐 PostgreSQL 表：

```text
evolution_events
```

字段约束：

```text
UNIQUE(run_id, event_seq)
UNIQUE(idempotency_key)
```

同一 run 必须严格有序：

```text
event_seq 单调递增
```

不同 run 可以并行。

处理规则：

- 同一 run：按 `event_seq` 顺序消费；
- 重复事件：幂等返回成功；
- 事件缺口：暂停该 run，不允许跳过；
- 高优先级事件：可抢占尚未执行的普通事件；
- 已提交的普通迁移不能被回写覆盖，只能追加更高优先级迁移。

---

## 6. PR-4 拆分

拆成 5 个小 PR。

### PR-4.1：EvolutionRun 接入通用状态机

实现：

```go
EntityEvolutionRun
Machine.initEvolutionRun()
TransitionWithEvent(...)
EvolutionRun.TransitionTo(...)
```

验收断言：

```go
machine.CanTransition(EntityEvolutionRun, "INIT", "RUNNING") == true
machine.IsTerminal(EntityEvolutionRun, "COMPLETED") == true
```

以及：

```go
run.TransitionTo(..., COMPLETED, ...) == nil
run.TransitionTo(..., RUNNING, ...) errors.Is(ErrTerminalState)
```

### PR-4.2：事件优先级和终止原因统一

实现：

```go
ResolveEvent(StopInput) EventKind
TransitionWithEvent(...)
```

测试：

```go
Resolve(EventPause, EventCancel) == EventCancel
Resolve(EventCancel, EventRollbackFail) == EventRollbackFail
Resolve(EventRollbackFail, EventContractMismatch) == EventContractMismatch
```

业务测试：

```go
contract mismatch > rollback failure > cancel > normal
```

### PR-4.3：PAUSE/RESUME 和检查点扩展

实现：

```go
Freeze()
Unfreeze()
Pause(...)
Resume(...)
RestoreChecked(...)
```

测试：

- 暂停保留 `CurrentGroupNo`；
- 暂停保留 `BestCandidateID`；
- 暂停后禁止预算预占；
- hash 一致才能恢复；
- hash 不一致自动进入 `BLOCKED_CONTRACT_INVALID`；
- 非 USER Actor 不能恢复人工暂停。

### PR-4.4：预算和组决策恢复

实现：

```go
BudgetPool.Snapshot()
RestoreBudgetPool(...)
GroupApplication 持久化模型
RecoverInFlightGroup()
```

测试：

- snapshot/restore 前后 `Limit/Reserved/Consumed/Available` 相等；
- 重复 restore 不重复扣预算；
- `DISPATCHED` 组重启后仍使用同一 `GroupID`；
- 已应用组决策重复提交不改变最优候选；
- 退步组不能覆盖 `BestCandidateID`。

### PR-4.5：持久化事件与审计

实现：

```go
EvolutionEvent
event_seq
idempotency_key
```

测试：

- 同一 run 的事件 seq 严格递增；
- 重复事件只应用一次；
- 事件缺口阻止继续；
- 终态不能再产生迁移事件；
- 每条迁移记录包含 Actor、EventKind、From、To、Seq、IdempotencyKey；
- 并发推进同一 run 只有一个事务成功。

---

## 7. ①-B 当前遗漏项

这些必须在 ② 开始前补齐，否则 ② 会返工：

1. `evolution_run` 注册到通用状态机；
2. `TransitionWithEvent`；
3. 真实 `event_seq` 和幂等键；
4. 事务内状态迁移持久化；
5. `PAUSED` 的 `paused_from_state`；
6. 暂停预算冻结语义；
7. 检查点预算快照；
8. 检查点进行中组状态；
9. `groupLog` 持久化；
10. 实验引用，而不是由 ①-B 直接控制实验；
11. 事件持久化和同 run 顺序保证；
12. 终止原因与 EventKind 的明确映射；
13. 终态不可迁移；
14. 契约、环境、数据集三方 hash 恢复校验；
15. 审计字段：Actor、EventKind、From、To、Seq、幂等键、时间、版本；
16. 并发控制：`SELECT ... FOR UPDATE` + version compare；
17. `BLOCKED_*` 只能创建新任务，不能解冻原任务；
18. `INCONCLUSIVE` 不计入假设失败次数；
19. 退步组保留历史但不能覆盖当前最优；
20. 预算账本必须可从数据库重放。

最核心的落地原则是：

```text
Machine 负责状态迁移规则；
数据库事务负责顺序、版本、幂等和审计；
EvolutionRun 负责业务字段；
EventKind 负责并发优先级；
EvolutionStopReason 负责终止业务语义。
```

当前状态只能标记为 `PR-4 BLOCKED/PENDING`，不能标记 `ACCEPTED`，因为状态持久化、预算恢复、组日志持久化和并发事务尚未实现。
