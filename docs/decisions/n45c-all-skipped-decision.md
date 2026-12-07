# N45-c 决策：「一个候选都没测成」⇒ 中止，不产出报告

> 决议项：N45-c（`docs/development/phase-4-backlog.md:174`）——「全部跳过（非门禁）仍产出空报告」。
>
> 本文只回答一件事：**当一次任务一个候选都没测成时，平台该产出什么。**
> 判据与文案之外的东西（分类器、回滚、持久化、meta 统计）本文件一律**不动**。

---

## 0. 先给结论

| 问题 | 唯一结论 |
|---|---|
| **判据是什么** | `len(evals) == 0` —— **按结果**（一个候选都没产出测量结果），**不按机制**（是谁跳过的）。排在依赖中止分支**之后** |
| **放哪里** | `optimizer.Engine`：循环后、依赖中止之后。`agent.Runner`：**任务级**判据放轮循环**结束后**；轮内 `depBlockedThisRound == depGatedThisRound` 的提前中止**保留不动**（它是「别烧后续轮次」的优化，语义正当） |
| **产出什么** | `(nil, err)`，**不生成报告**（与依赖中止同一形状）。**错误文案必须带跳过原因分布**，且**不得声称「依赖不可用 / 可重试」**（除非全部原因确实可重试） |
| **改哪些** | 判据 + 两处注释（`engine.go:833-835`、`agent.go:746-748`）+ 两个把旧规则写死的用例。**三条一起改，少一条就留下自相矛盾的规格** |
| **Q-A meta 副作用** | **不存在**（已核实，见 §6.1）。我上一轮的担心是错的 |
| **Q-B 全 INVALID** | **不中止**，`evals > 0` 时不进本判据 —— 那是「测成了但都算错」，是有效信息。已用测试钉住 |
| **Q-C 既无 eval 也无 skip** | Engine 侧**已被 N45-g 的 `configs==0` 中止覆盖**（`engine.go:655-658`），不重复判；`evals==0 && skips==0` 在 Engine **不可达**（无 `IsTested`）。agent 侧**可达**（`memo.IsTested`，`agent.go:577`）⇒ 单独一支文案：「全部提案与已测配置重复」 |
| **要不要做** | **做。** 现行规则是**机制形状**的判据，把相同终局判成了相反处置（§2.2） |

---

## 1. 冲突的真相：那条注释保护的是**归因**，不是「不许中止」

`engine.go:833-835`（以及 `agent.go:746-748` 的同构注释）写着：

> 判据必须是「全部候选都被依赖门禁阻断」，**不能**用 `len(evals)==0` ——
> 后者会命中「全部 apply 失败」「全部基础设施失败」等既有语义，那些的处置是另一套（P1-3 不许动）。

「另一套处置」**不存在**。它指的是「另一种**归因**」，证据是当年写这条规则时留下的用例注释
（`dependency_gate_test.go:540-546`）：

> 全部候选都在 apply 阶段失败 ⇒ `evals` 也为空，但那不是依赖问题。
> 若判据写成 `len(evals)==0`，这条用例会看到一条「外部依赖不可用」的错误 ——
> 而真实原因是配置应用失败。**把既有语义冒充成依赖问题**，比不中止更坏。

当年**唯一**的中止机制是依赖中止，它的文案写死「因外部依赖不可用被跳过（**可重试**）」。
为了保证这句文案不撒谎，只能用 `depBlocked == depGated` 这个精确判据。
**这是归因正确性驱动的选择，后来被读成了「这些情形不许中止」。**

### 2.2 现行规则自相矛盾（最硬的证据）

```
全部 apply 失败（depGated == 0）                        ⇒ 不中止，产出「成功状的空报告」
部分 apply 失败 + 其余全被阻断（depBlocked == depGated > 0） ⇒ 必须中止
```

两种形态的**终局完全相同**（`evals` 为空、什么都没测成），处置却相反；差别只在
「跳过它们的是哪个机制」。⇒ 判据是**机制形状**的，而用户关心的问题是「到底测成东西没有」。

这条矛盾就写在 `TestMixedApplyFailureAndBlockStillAborts` 的说明里
（「全部 apply 失败（depGated==0）⇒ **不中止**（既有语义保留）」）。

---

## 2. 判据

```go
// 排在依赖中止之后：依赖中止有「可重试」这条额外语义，必须优先（§3.1）
if depBlocked > 0 && depBlocked == depGated { ... 既有 ... }

// ★ N45-c：一个候选都没产出测量结果 ⇒ 中止
if len(evals) == 0 {
    return nil, optimizer.NoMeasurementError(len(configs), skips)
}
```

**为什么 `len(evals) == 0` 精确等于「什么都没测成」**（已核实三种结果分支，`engine.go:786-806`）：

| 候选结果 | 去向 | 是否进 `evals` |
|---|---|---|
| `run.result == nil`（窗口不足 / 基础设施失败） | `skips` + `continue` | 否 |
| `StatusCorrectnessFailed` | 照常 `EvaluateWithBaselineStats` | **是**（判 INVALID） |
| 有结果 | 进 `evals` | 是 |

⇒ `evals` 为空 ⇔ **没有任何候选产出过 benchmark 结果**，不含「测了但结果差」（那是 §6.2）。

### 2.1 位置：Engine 与 agent 不同位置，同一句话

| 执行体 | 位置 | 理由 |
|---|---|---|
| `optimizer.Engine` | 循环后、依赖中止之后 | 候选一次性生成，全失败 ⇒ 本次必然什么都测不成 |
| `agent.Runner` 轮内 | **保留不动**（`depBlockedThisRound == depGatedThisRound` ⇒ 立即中止） | 这是**提前中止的优化**：环境不会在几秒内自愈，继续烧后续轮次纯损失。语义独立于本项 |
| `agent.Runner` 任务级 | **轮循环结束后** | 多轮里某一轮全灭**不代表任务无望** —— 下一轮模型可能提出能 apply 的候选。用轮内判据做任务级决定会误杀 |

**两条执行体必须说同一句话**（同一个 helper 生成文案），但**不在同一位置**。这两件事不矛盾：前者是文案一致性，后者是各自流程结构。

---

## 3. 文案：唯一实现 + 三支分支

### 3.1 helper（唯一实现，两条执行体共用）

```go
// optimizer.NoMeasurementError 组装「一个候选都没测成」的中止错误。
//
// 为什么必须唯一实现：两条执行体各写一份文案，必然一先一后漂移（本仓库已吃过这个亏）。
// 为什么必须带原因分布：中止 ⇒ return nil, err ⇒ 报告不落库（controlplane 只记 err.Error()），
//   Skips/SkipCounts 全部消失。不带分布，用户只会看到「失败了」，而这一轮所有码白做。
func NoMeasurementError(total int, skips []SkipRecord) error
```

文案形状（三段）：

```
全部 %d 个候选未产出任何测量结果，不生成报告：CANDIDATE_PARAM_REJECTED×5、SNAPSHOT_KEY_MISSING×3。
这些是候选/声明问题（重试无效）：请按原因修候选或 Adapter 声明，再重跑。
```

第三段由**码自己的判据**生成，不用关键词表：

| 分布特征 | 第三段 |
|---|---|
| 全部 `BlamesCandidate()` | 「这些是候选/搜索空间问题（重试无效）：请按原因修候选」 |
| 全部 `Retriable()` | 「这些是环境问题：修好环境后重试」 |
| 混合 / 含未归因 | 「请按各原因分别处置；只有『可重试』的那几类重跑才有意义」 |

分布用现成的 `SkipCountsOf`（`skip_report.go:90`）+ `AllSkipCauseStrings` 的固定顺序，**顺序稳定可比对**。

### 3.2 三支分支（Engine 侧两支、agent 侧三支）

| 支 | 条件 | 文案 |
|---|---|---|
| A | `len(skips) > 0` | 上面那段（带分布） |
| B | `len(skips) == 0 && total > 0` | 「全部 %d 个候选未产出任何测量结果，且**未记录跳过原因**（无码即未知）；可能原因：全部提案与已测配置重复（续跑）。这不是依赖问题。」 |
| C | `total == 0` | **Engine 不判**（`engine.go:655-658` 已有，N45-g 落地）。agent：`本轮未生成任何新候选` |

支 B 是关键：`agent` 侧 `memo.IsTested(cfg) { continue }`（`agent.go:577`）**不写 skip 记录**，所以全重复时 `skips` 为空。这是**合法**的「不测」（不是失败原因），文案必须这么说 —— 否则用户会去查环境。

### 3.3 文案硬要求

1. **不得出现「依赖」字样**，除非分布里的主因确实是 `DEPENDENCY_BLOCKED`（这时它是原因码，不是结论）。
   —— 这是 §1 那条旧注释唯一真正保护的东西，判据可以换，这句不能丢。
2. **不得声称「可重试」**，除非全部原因 `Retriable() == true`。
3. 必须点名**原因码与计数**，不许只写「失败」。

---

## 4. 三条一起改（少一条就留下自相矛盾的规格）

| # | 位置 | 动作 |
|---|---|---|
| 1 | `optimizer/engine.go`（循环后、依赖中止之后）+ `agent/agent.go`（轮循环后） | 加任务级判据 |
| 2 | `engine.go:833-835`、`agent.go:746-748` | 注释改成**保留洞见、推翻结论**：<br>「判据按**结果**不按**机制** —— 后者会让相同终局得到相反处置（见 `TestMixedApplyFailureAndBlockStillAborts`）。<br>⚠️ 唯一必须守的旧约束：**中止文案不得声称是依赖问题**。当年正是为了这句话的正确性才选了机制判据；判据可以换，这句不能丢。」 |
| 3 | `TestAllApplyFailuresDoNotTriggerDependencyAbort` | 期望从「报告照出、候选为空」改为「**中止**，文案含 `CANDIDATE_PARAM_REJECTED`、**不含**『依赖』『可重试』」。**用例目的不变**（不许误归因），只换期望；建议改名去掉 `DoNotTrigger...Abort` 的反语义 |
| 4 | `TestMixedApplyFailureAndBlockStillAborts` | 注释里「全部 apply 失败（depGated==0）⇒ 不中止（既有语义保留）」作废。该用例价值反而更高：它现在守「**两条路径的文案不能串**」 |

---

## 5. 为什么不是「三选一」而是「必须做」

N45 的设计文档 §R2 第 2 步把 N45-c 登记为「不做」，理由是：

> 改它会让「部分跳过」与「全部跳过」变成两套出报告规则 —— 那是新决策，不该夹带在可见性修复里。

**这条理由现在只剩一半成立**：它确实是个新决策（所以现在单独立项做，不夹带）；但「两套出报告规则」不是一个可选的设计取舍 —— **今天已经是两套**了（§2.2），只不过分界线画在「谁跳过的」而不是「测成没有」。N45-c 是把分界线挪到用户看得懂的那一维，**不是新增第二套**。

---

## 6. 三处待判的答案

### 6.1 Q-A：meta 历史样本 —— **无副作用**（我上一轮的担心是错的）

已核实：

- `collectHistory`（`controlplane/meta.go:402-424`）**不看任务状态**，只遍历 `ListHistoricalTasks()`
- `ListAllTasks`（`store/repository.go:309-313`）是 `db.Find(&list)`，**没有任何 status 过滤**
- `TaskOutcome` 由 `t.Report.Improvement` 计算：FAILED 任务没有 improvement 数据 ⇒ `best=0` ⇒ `{Improved:false}`

⇒ **中止前后，这个任务在分母里的贡献完全相同**（`{Improved:false}`）。`SuccessRate` / `Tasks` 都不变。
不存在「这批任务从统计里消失」。

顺带核实：`captureReplayArtifact` 在中止路径不执行 —— 但全跳过的任务本来就没有候选可回放，**没有信息损失**。

### 6.2 Q-B：全 INVALID —— **不中止，这是对的**

`StatusCorrectnessFailed` 的候选会进 `evals`（`engine.go:797-805` 的注释写明「按 INVALID 计入报告而不是丢弃」）。
所以全部 INVALID ⇒ `evals > 0` ⇒ 不进本判据 ⇒ **照常出报告**。

这是正确的边界：**「测成了但都算错」是有效信息**（说明这个方向的候选会让程序算错），
而「一个都没测成」没有任何信息。两者混淆会把一条真结论变成一次失败。
**必须加一条测试钉住它**（防后人把 INVALID 也划进跳过）。

### 6.3 Q-C：既无 eval 也无 skip

- **Engine**：`configs == 0` 已在 `engine.go:655-658` 中止（N45-g 落地）。而 `evals==0 && skips==0 && configs>0`
  在 Engine **不可达** —— Engine 里没有 `IsTested` 之类的「应用前跳过」分支（已 grep 确认）。
  ⇒ **不重复判定**；仍保留支 B 作为防御（万一将来加入跳过分支），但**绝不猜原因**。
- **agent**：**可达**，`memo.IsTested(cfg) { continue }`（`agent.go:577`）不写 skip。
  ⇒ 支 B 文案：「全部提案与已测配置重复，本次无新测量」。**也要中止**（一致性：空报告一律不出），
  但文案要说清这是「重复」而不是「失败」。

---

## 7. 明确不做

| # | 不做 | 理由 |
|---|---|---|
| 1 | **不改 `agent` 轮内判据** | 它是「环境不会自愈、别烧后续轮次」的优化，语义正当且已生效。换成任务级判据会退化成「每轮都白跑」 |
| 2 | **不改 `ClassifyApplySkip` / `ClassifyMeasureSkip` 的顺序与映射** | 顺序本身就是契约（`skip_classify.go:35-45`）。本项只读 `SkipCause` 的三个判据方法，不改分类 |
| 3 | **不动 `abortByRollbackFailure`** | 它触发于循环内（回滚报错），文案与处置独立，且**先于**本判据。能走到循环后说明回滚一路干净 |
| 4 | **不给「空报告」加第三种形态**（如带 `Notices` 的 COMPLETED） | 那正是"两套出报告规则"的真形态；与依赖中止保持同一形状（`nil, err`） |
| 5 | **不改持久化 / meta / 回放**（不加列、不加状态过滤） | §6.1 已核实无副作用。加过滤反而会让这类任务从统计里消失（那才是副作用） |
| 6 | **不把 `configs==0` 的既有中止合并进来** | `engine.go:655-658` 已有且文案更准（含可采样参数数）。重复判定会让两处文案漂移 |
| 7 | **不在中止路径补发「报告预览」事件** | 报告没有产出，事件流里逐候选的 `CandidateApplyFailed`/`CandidateNotScored` 已经在，信息不缺 |

---

## 8. 防死路径与回归

### 8.1 为什么这不是「只在某些环境下生效」的判据

判据是 `len(evals) == 0` —— **纯结构**，不依赖任何环境能力、不依赖集群、不依赖模型。
它和「依赖可用性观测」是两件事：后者可能 UNOBSERVED，前者不会。

### 8.2 三个必须的测试

| 测试 | 断言 |
|---|---|
| 全 apply 失败 ⇒ 中止 | `err != nil`、`report == nil`、文案含码与计数、**不含**「依赖」「可重试」 |
| 全基础设施失败 ⇒ 中止 | 同上，文案含 `ENVIRONMENT_NOT_READY` 且**可**说「可重试」（因为该码 `Retriable()`） |
| 全 INVALID ⇒ **不**中止 | `err == nil`、`len(report.Candidates) > 0`、分类为 INVALID —— 钉住 §6.2 边界 |

外加 agent 侧两条：全跳过 ⇒ 中止；全重复（`IsTested` 命中）⇒ 中止且文案说「重复」不说「环境」。

### 8.3 会红的既有测试（预期内）

`TestAllApplyFailuresDoNotTriggerDependencyAbort` 的「报告照出」断言、以及 `TestMixedApplyFailureAndBlockStillAborts` 的说明文字。
两者都在 §4 里逐条给了改法，**它们守的东西（不许误归因 / 文案不能串）一条都不丢**。

---

## 9. 修订记录

| 项 | 原判断 | 现在 |
|---|---|---|
| N45 §R2 第 2 步 | N45-c「不做：会让部分跳过与全部跳过变成两套出报告规则」 | **做**。今天已经是两套（§2.2），分界线在「谁跳过的」；本项把它挪到「测成没有」 |
| `engine.go:833-835` / `agent.go:746-748` | 「全部 apply 失败/基础设施失败的处置是另一套（P1-3 不许动）」 | 那「另一套」指的是**归因**不是处置（§1）。判据换成结果形状，**归因约束保留** |
| 架构师上一轮 ④ | 「中止会让这批任务从 meta 统计里消失，是副作用」 | **错**。`collectHistory` 不看状态，FAILED 与空报告在分母里贡献相同（§6.1） |

---

## 10. 任务分解（依赖序，4 个）

| ID | 任务 | 文件 | 依赖 |
|---|---|---|---|
| **T01** | 文案 helper + Engine 判据 | `optimizer/no_measurement.go`(新)、`optimizer/engine.go`、`optimizer/no_measurement_test.go`(新) | — |
| **T02** | agent 侧任务级判据 + 轮内注释 | `agent/agent.go`、`agent/agent_test.go` | T01 |
| **T03** | 改写两个旧用例 + 新增三个边界用例（含全 INVALID 不中止） | `optimizer/dependency_gate_test.go`、`optimizer/no_measurement_test.go` | T01 |
| **T04** | 两处注释改写（引擎/agent）+ 全量回归（worker/agent/controlplane/optimizer） | `optimizer/engine.go`、`agent/agent.go` | T01–T03 |

**验收线**：
1. 全跳过 ⇒ `FAILED`，文案带原因分布、不含「依赖/可重试」（除非确实全部可重试）；
2. 全 INVALID ⇒ 照常出报告，候选分类为 INVALID；
3. 依赖全阻断 ⇒ 文案与今天**逐字一致**（不进新分支）；
4. 依赖中止的既有用例全绿。
