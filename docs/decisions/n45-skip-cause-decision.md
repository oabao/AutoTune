# N45 决策：测量前跳过（Skip）的原因体系

> 决议项：N45（`docs/development/phase-4-backlog.md:173`）——「快照读不到 ⇒ 候选被 skip」
> 与「参数非法 ⇒ 候选被 skip」在报告上是同一类。
>
> 本文只回答一件事：**「这个候选没有被测量」这件事，在报告里怎么说清、由谁来说、说几类。**
> 判定（回滚核验、依赖门禁、参数校验、预热分流）本文件一律不重做，只**复用已有的结构化结论**。

---

## 0. 先给结论

| 问题 | 结论 |
|---|---|
| **Q1 分几类** | **8 类原因 + 1 个零值「未知」**，按「谁该修」切分，不按「发生在哪」切分。team-lead 初稿的三类**不够**，而且有三格会互相吞掉（详见 §2.3）：`快照读不到` 一条会吞掉两个处置相反的格；`参数不合法` 会吞掉「候选取值错」与「Adapter 声明错」；`平台缺陷` 混进「环境」后会被当成「重试就能好」 |
| **Q2 载体** | `adapter.SkipCause`（**单一枚举，定义在产生方 adapter 包**，与 `RollbackVerdict` 同位置同形状） + `optimizer.SkipRecord`（逐候选明细） + `Report.Skips / SkipsTotal / SkipCounts`（三者由**一个** `AttachSkips` 收口，不许分别赋值）。既有 `skipReason string` 降级为 `SkipRecord.Reason`，信息一字不丢 |
| **Q3 与 Classification** | **不给跳过的候选任何 Classification**。跳过是报告上的**第三条轴**（与 Classification「测了，好不好」、Qualification「测了，数据能不能用」并列），位于 `Candidates` 之外。「预算 8 只出现 5」靠**会计恒等式**回答：`len(Candidates) + SkipsTotal + 从未生成候选 = Goal.MaxExperiments`，前两项在报告里，第三项由事件流解释 |
| **Q4 落 `INFRASTRUCTURE_INVALID`** | **不落。** 那条通道在当前仓库是**死的**（生产调用方为 0，见 §2.5）。N42 登记里那句「应是 `INFRASTRUCTURE_INVALID`」记的是**归因方向**（不该怪候选），不是载体。方向由 `SkipCause.BlamesCandidate()==false` 表达，载体必须在活着的报告里 |
| **要不要拆两步** | **拆，但不是「先可见性、后分类」。** 一次做完整载体；**只让已有结构化信号的路径给码**，缺协议的路径如实记「未知」。第二步 = 修跨进程协议（并入 N36），不是再改一次载体 |

---

## 1. 现状（已核实的代码事实）

### 1.1 报告里没有「测量前跳过」

`optimizer.Report`（`internal/optimizer/engine.go:15-57`）只有两处与「候选少了一个」相关：

- `Candidates []*EvaluatedCandidate` —— **测了**并产出评价的；
- `QualificationsDisqualified int`（`engine.go:57`）—— **测了但数据不可用**的（T06）。

`engine.go:38-57` 的注释本身已经把两个阶段写成并列关系：

```
全阻断          ⇒ 测量前跳过 ⇒ 没有数据 ⇒ 中止任务、不产出报告
资格剥夺（本字段）⇒ 评价后过滤 ⇒ 有数据但不可用 ⇒ 报告照出、计数记录
```

**第一行只覆盖「全部候选被依赖门禁阻断」（`engine.go:637-641`）这一种。**
其余所有「测量前跳过」既没有计数也没有明细。

### 1.2 跳过原因只以自由文本进入事件流

`engine.go:231-232` 定义 `skipReason string`，注释写着「该文案可直接进事件」——
即**有出口、无结构**。实际产生点：

| 位置 | 文案 | 阶段 |
|---|---|---|
| `engine.go:560` | `CandidateApplyFailed(reason)`（`candidate_events.go:24-26`） | 配置未生效 |
| `engine.go:580` | `CandidateDependencyBlocked(...)`（`dependency_gate.go:136-141`） | 配置已生效、测量未开始 |
| `engine.go:593` | `serve 评测无法执行 / serve 采样数据不可比`（`engine.go:253 / 259`） | 测量（两种） |
| `engine.go:269 / 275` | `分布式候选评价失败 / 候选实验执行失败` | 测量 |

`agent.Runner`（`internal/agent/agent.go:604 / 628 / 643`、`internal/agent/serve_eval.go:92 / 98 / 107`）
是第二份同构实现，文案已收口（`candidate_events.go` 文件头说明了为什么必须收口），
但**收口的是措辞，不是语义**。

### 1.3 `skipReason` 里含 `%v` 的具体错误 —— 这是资产，不能丢

`engine.go:253/259/269/275` 四处文案都带 `%v`。任何「把它换成枚举」的改法都会丢掉
排障第一手信息（`bad address`、`EACCES`、`lease expired`）。因此 `SkipRecord` 必须
**同时**保留 `Cause`（机器读）与 `Reason`（人读），两者不是替代关系。

### 1.4 两个阶段已确立不可合并（P1-3 §4.3.1）

`engine.go:51-56`、`replay/executor.go:238-243`、`dependency_gate.go:47-49`、
`dependency_reconcile.go:452-459` 四处独立写下同一条结论：**BLOCKED 不挂资格**，
因为「没有数据」与「数据能不能用」是两件事。N45 必须沿着这条线，不能倒回去。

---

## 2. 分类体系

### 2.1 设计原则（三条，优先于穷举）

1. **按「谁该修」分类，不按「发生在哪」分类。**
   位置（apply / 门禁 / 测量）是**已知的结构**，单独成轴（`SkipStage`），不占原因码。
   原因码只回答「下一步动作是什么」。
2. **码由产生方给，不许下游从文案猜。**
   `dispatch_boundary.go:207-219` 已经把这条写成教训：关键词表「措辞一变就认不出」。
   同一个仓库里 `warmup.Coder`（`internal/warmup/warmup.go:124-130`）+ `KindOfError`
   （`:190-199`）是现成的正确形状，直接复用。
3. **认不出就说认不出。**
   零值 `SkipCauseUnclassified` 是**一等结果**，必须计数、必须显形；不许默认落进
   任何一个已知类别。（`RollbackVerdict.Eligible()` 的 `default: return false` 是同一方向。）

### 2.2 枚举（`adapter.SkipCause`，8 + 1）

| # | 取值 | 判据（**唯一**来源） | 反例（不属于本类） | 处置 |
|---|---|---|---|---|
| 0 | `""`（Unclassified） | 产生方没给码 | 不是「没跳过」，不是「环境问题」 | 看 `Reason` 原文；这个计数是「还有哪条链没归因」的度量 |
| 1 | `CANDIDATE_PARAM_REJECTED` | `adapter.ParamValidator` 拒绝：未声明参数 / 类型不符 / 越界 / 不在枚举内 / 取值为 nil（`param_validation.go:203-327`） | 参数**声明过**、但集群读不到该键 ⇒ #3 | 换候选 / 改搜索空间；**同一候选重试无意义** |
| 2 | `CANDIDATE_DEFECT` | 结构化码指向候选内容：`warmup.KindCandidateDefect`（预热期崩溃）；构建/编译失败（`controlplane.CodeBuildFailed/CodeCompileError` 的语义） | 程序**没起来**（`KindProgramNotStarted`）⇒ #6；正确性失败 ⇒ **不是跳过**，进 `INVALID` | 该候选作废 |
| 3 | `SNAPSHOT_UNAVAILABLE` | `ReadConfigSnapshot` 有限重试后仍失败（`config_snapshot.go:42-71`、`ConfigSnapshotUnavailableReason:90-104`） | 读成功但缺键 ⇒ #4；工程文件只读 ⇒ #6 | **可重试**（连通性/超时）；不怪候选 |
| 4 | `SNAPSHOT_KEY_MISSING` | 读快照成功，但本次要改的键不在里面（`MissingSnapshotKeys:73-88`、`ConfigSnapshotMissingReason:106-115`） | 值合法地为空串 ⇒ **不是缺失**（comma-ok，同文件 `:75-78`） | **对账**：Adapter 的 `ParameterSchemas` ↔ 集群真实支持的参数集。谁是错的**在对账之前不可知** |
| 5 | `DEPENDENCY_BLOCKED` | `adapter.DependencyVerdict.Block == true`（`dependency_reconcile.go:561-594`、`GateDependencies:674-719`） | `UNOBSERVED` / `PARTIALLY_UNPROBED`（不阻断，走资格，`dependency_reconcile.go:487-520`） | **可重试**；已有「全部阻断 ⇒ 中止」语义（`engine.go:637`） |
| 6 | `ENVIRONMENT_NOT_READY` | 执行面不满足：程序未启动（`warmup.KindProgramNotStarted`）、serve 目标启动失败（`serve_evaluator.go:101-106`）、worker 不可用/租约丢失、工程文件只读/权限 | 「接线缺陷」类错误 ⇒ #8（重试永远不好） | **可重试** |
| 7 | `SAMPLE_INSUFFICIENT` | `errors.Is(err, benchmark.ErrInsufficientWindows)`（`serve_benchmark.go:50`，判定点 `serve_evaluator.go:127-129`） | 采样中途不健康 / 目标不可达 ⇒ #6 | 可重试；更可能是负载形状/隔离问题（`ServeOutcome.Notes` 里有证据） |
| 8 | `PLATFORM_WIRING` | 平台自己的接线缺口：`ServeEvaluator` 五处（`serve_evaluator.go:77, 80, 113, 117, 134`）、`ResolveEvalModeFor` 的 `ReasonNoServeRunner`（`engine.go:107`） | 任何**可能是环境**的失败 | **改代码**；重试与换候选都无效 |

`SkipCause` 必须提供 `Retriable() / BlamesCandidate() / NeedsDeclarationAudit()`
三个判据方法（形状照 `RollbackVerdict.Eligible()`，`rollback_verify.go:139-155`），
并遵守同一方向的默认分支：

```go
func (c SkipCause) Retriable() bool {
    switch c {
    case SkipCauseSnapshotUnavailable, SkipCauseDependencyBlocked,
        SkipCauseEnvironmentNotReady, SkipCauseSampleInsufficient:
        return true
    default:
        // 未知取值一律**不重试**：自动重试一个确定性失败只会烧机器时间，
        // 而"该不该重试"读的是人，不是循环。
        return false
    }
}

func (c SkipCause) BlamesCandidate() bool {
    switch c {
    case SkipCauseCandidateParamRejected, SkipCauseCandidateDefect:
        return true
    default:
        // 归因方向与 dispatch_boundary.go:26-31 一致：判错方向的两个代价不对称。
        // 判成环境 ⇒ 最多多试一次；判成候选 ⇒ 好候选被永久淘汰。
        return false
    }
}

func (c SkipCause) NeedsDeclarationAudit() bool {
    return c == SkipCauseSnapshotKeyMissing || c == SkipCausePlatformWiring
}
```

### 2.3 为什么 team-lead 的三类不够（逐条）

**① 「快照读不到」不是一类，是两类，且处置相反。**

`config_snapshot.go:106-115` 自己就写着：

> 与「读不到」分开措辞：读不到是基础设施问题（重试/查连通性），
> 而这里是**读成功但没有这个参数**，多半是参数名拼错或该参数不允许动态变更。
> 两者的处置完全不同，文案不能说成同一句。

如果按 team-lead 的初稿把两者都归「基础设施/环境」，那么
「用户没配环境变量导致读不到」与「候选拼错键名」会共用一条处置：**重试**。
前者重试可能好，后者重试一万次都是同一个结果。这正是 N45 要消灭的那种混淆。

**② 「参数不合法」也不是一类，是两类。**

- 候选给了 `{"worker": 8}`（少一个 s）⇒ 未声明参数（`param_validation.go:305-327`）⇒ 候选的错。
- Adapter 的 `ParameterSchemas` 漏声明了一个**真实可用**的参数 ⇒ 同一个函数拒绝一个合法候选 ⇒ **Adapter 的错**。

这两件事在 `ParamValidator` 返回的错误里长得一模一样（都是 `unknownParamError`）。
能区分它们的信息（集群真实支持哪些参数）**在仓库里不存在**。
所以本设计**不假装能区分**：统一归 `CANDIDATE_PARAM_REJECTED`，但在 `§5 归不进任何一类的情形`
里显式登记这个已知误判方向，并把 `unknownParamError` 已经输出的「可调参数清单 + 已声明维度清单」
（`:318-325`）作为读者自行判别的依据 —— 声明太窄时那份清单会明显短于集群实际参数。

**③ 「平台缺陷/接线缺失」必须独立，不能并进环境。**

并进环境的后果很具体：`ServeEvaluator` 的 5 处接线缺口（`serve_evaluator.go:77/80/113/117/134`）
都是「重试一万次都一样」的确定性失败。写进「环境（可重试）」后，用户会：

1. 反复重跑任务；
2. 每次都在同一处失败；
3. 最终把原因归到「这台机器不行」——而真相是少注入了一个 `ServeRunner`。

同族事故在仓库里已有记录（`engine.go:98-108` 的 F-补1 正是为了让「判定 serve 却没接线」可见）。

**④ 「是否够」：还差第 4 类和第 5 类。**

- `CANDIDATE_DEFECT`：候选自己崩（预热期崩溃 / 构建失败）。它**已经跑过**，且**是候选的错**，
  与「参数不合法」（根本没跑）处置不同，与「环境」（不是候选的错）归因相反。
  漏了它，`warmup.KindCandidateDefect`（`warmup.go:62`）就只能被硬塞进环境 —— 归因反了。
- `SAMPLE_INSUFFICIENT`：**唯一**发生在「测量已经开始」阶段的跳过原因，判据是一个现成哨兵
  `benchmark.ErrInsufficientWindows`。并进环境会让「什么都没发生」与「已经烧了 N 个窗口」
  共用同一个码，而这正是 `agent.go:637-639`（`endAttempt(attemptID, false)`，按消耗记账）
  在意的那条分界。

### 2.4 `SkipStage`：位置轴，结构可知、零推断

```go
type SkipStage string

const (
    // SkipStageApply 配置未生效（工程/集群未被本候选改动，或已回滚）。
    SkipStageApply SkipStage = "APPLY"
    // SkipStagePrecheck 配置已生效、测量未开始（当前唯一来源：依赖门禁）。
    SkipStagePrecheck SkipStage = "PRECHECK"
    // SkipStageMeasure 测量已开始、未产出可比数据。
    SkipStageMeasure SkipStage = "MEASURE"
)
```

为什么单独成轴而不是编进原因码：**位置由代码位置决定（不可能猜错），原因由产生方决定
（可能缺）**。两者正交，混成一个枚举会让「同一个原因在不同位置」变成两个码，
以后每加一个 skip 点就要重新枚举一遍原因。

### 2.5 Q4：为什么不落 `experiment.INFRASTRUCTURE_INVALID`

代码事实（`grep` 非测试调用方）：

| 符号 | 生产调用方 | 结论 |
|---|---|---|
| `ClassifyFailure` / `ClassifyDispatchFailure` | `build_stage.go:199,213`、`warmup_stage.go:327`、`stage_nodes_runtime.go:69`、`deploy_stage.go` | 全在 ④ 23 节点流水线，N32 已确认**无驱动器** |
| `ResolveFailureStatus`（`experiment/execution_status.go:158-178`） | 无（仅测试） | 死 |
| `MapToRoundStatus`（`candidate_persistence.go:71`） | 无（仅定义 + 注释引用） | 死 |
| `EvaluateCandidateRound`（`candidate_round_eval.go:116`） | 无（仅测试） | 死 |
| `ReceiveCandidateRound`（`evaluator_gate.go:170`） | 只被 `RoundSubmissionStore.Submit`（`candidate_persistence.go:457`）调用；`Submit` 的唯一调用点是节点 23（`stage_nodes_persist.go:160`） | 死（挂在 23 节点上） |
| `CandidateRoundStatus.INFRASTRUCTURE_INVALID`（`hypothesis_group.go:242`） | 只在上述死链路内消费 | 死 |

所以把 N45 的结论投影成 `INFRASTRUCTURE_INVALID` = **写进一条没人读的通道**：
报告、API、前端、回放全都看不到。那不是修好，是把缺陷搬到另一处
（与 N18/N21/N22/N24「代码存在、装配入口零调用」同型）。

**结论**：`INFRASTRUCTURE_INVALID` 的**归因方向**被保留（`BlamesCandidate()==false`），
它的**载体**换成活的 `Report.Skips`。将来 ④ 的投影若真接通，`SkipCause → ExperimentStatus`
的映射是一次纯函数（`CANDIDATE_* → FAILED/INVALID`，其余 `→ INFRASTRUCTURE_INVALID`），
放在 `controlplane` 侧新增即可，不需要动本设计。

---

## 3. 载体

### 3.1 产生方（`internal/adapter/skip_cause.go`，新增）

```go
package adapter

// SkipCause 是「候选没有被测量」的结构化原因（N45）。
//
// # 为什么定义在 adapter 而不是 optimizer
//
// 判定在产生方，翻译在消费方 —— 与 P0-2 / P1-3 严格同构：
//   adapter.AssessRollback → optimizer.RollbackQualifications
//   adapter.GateDependencies → optimizer.DependencyQualifications
// 本项没有"翻译"这一步：optimizer 直接复用本类型的取值（同
// optimizer.Qualification 复用 adapter.QualDependency* 常量的做法，
// qualification.go:70-88）。造第二个枚举必然分裂。
type SkipCause string

const (
    SkipCauseUnclassified           SkipCause = ""                          // 零值 = 不知道
    SkipCauseCandidateParamRejected SkipCause = "CANDIDATE_PARAM_REJECTED"
    SkipCauseCandidateDefect        SkipCause = "CANDIDATE_DEFECT"
    SkipCauseSnapshotUnavailable    SkipCause = "SNAPSHOT_UNAVAILABLE"
    SkipCauseSnapshotKeyMissing     SkipCause = "SNAPSHOT_KEY_MISSING"
    SkipCauseDependencyBlocked      SkipCause = "DEPENDENCY_BLOCKED"
    SkipCauseEnvironmentNotReady    SkipCause = "ENVIRONMENT_NOT_READY"
    SkipCauseSampleInsufficient     SkipCause = "SAMPLE_INSUFFICIENT"
    SkipCausePlatformWiring         SkipCause = "PLATFORM_WIRING"
)

// AllSkipCauses 返回全部**非零值**取值（完备性断言用，顺序固定便于对账）。
func AllSkipCauses() []SkipCause

// 三个判据（Retriable / BlamesCandidate / NeedsDeclarationAudit）见 §2.2。

// SkipCauser 是「自带跳过原因码」的错误契约，与 warmup.Coder 同构
// （internal/warmup/warmup.go:120-130）。
type SkipCauser interface {
    error
    SkipCause() SkipCause
}

// NewSkipCauseError 构造带码错误（%w 包装后仍可 errors.As 取回）。
func NewSkipCauseError(c SkipCause, format string, args ...any) error

// CauseOfError 从错误链提取码（无码 ⇒ (Unclassified,false)，绝不猜）。
func CauseOfError(err error) (SkipCause, bool)
```

`adapter.Result` 增加一个字段（`internal/adapter/result.go:20-38`）：

```go
// Cause 是本次失败的**结构化归因**（N45）。空 = 产生方未归因。
//
// 为什么 Result 也要能带码：适配器把「配置不合法」表达成 (StatusFailed, nil)
// 是既有事实（N47，worker/executor.go:184 曾只判 err != nil 因此完全失效）。
// 只支持 error 载体等于让一半失败形态重新无码。
Cause SkipCause `json:"cause,omitempty"`
```

配套 `NewFailedResultWithCause(cause, msg) *Result`；`NewFailedResult(msg)` 保持不变
（=`Cause` 空 = 未知，不改变任何既有调用点的语义）。

### 3.2 分类的唯一实现（`internal/optimizer/skip_classify.go`，新增）

```go
// ClassifyApplySkip 分类「配置应用失败」的跳过原因。
// 只信码，不猜文案：顺序 = 适配器码 → 预热码 → 未知。
func ClassifyApplySkip(err error, res *adapter.Result) adapter.SkipCause

// ClassifyMeasureSkip 分类「测量未产出数据」的跳过原因。
// 顺序 = 窗口不足哨兵 → 适配器码 → 预热 Kind → 未知。
// 注意：分布式路径的错误到不了这里（见 §5-G3），会落到未知。
func ClassifyMeasureSkip(err error) adapter.SkipCause

// ClassifyServeSkip 分类 serve 路径的跳过原因与阶段。
func ClassifyServeSkip(out ServeOutcome) (adapter.SkipCause, SkipStage)
```

`ServeOutcome` 增加 `Wiring bool`（`serve_evaluator.go:35-46`），在 5 处接线缺口置位。
**不新增文案判断** —— 现在这 5 处只有中文括号里的「接线缺陷」四个字是信号，
以它为判据就是关键词表。

`warmup.Kind` 的映射（`warmup.go:53-69`）：

```go
KindProgramNotStarted / KindDependency / KindInfrastructure → ENVIRONMENT_NOT_READY
KindCandidateDefect                                        → CANDIDATE_DEFECT
KindTransient / KindUnspecified / KindUnknown              → Unclassified
```

`KindUnspecified` 必须落未知：它是「上报方没给码」，`warmup.go:49-53` 明写
「语义是『不知道』而不是『没有失败』」。

### 3.3 报告（`internal/optimizer/skip_report.go` 新增 + `engine.go` 加字段）

```go
// SkipRecord 是**一个候选没有被测到**的完整记录。
type SkipRecord struct {
    // CandidateID 供与事件流对账。
    //
    // 可能为空：apply 阶段早于候选登记（engine.go:548-565 / agent.go:587-610）。
    // 本次把 cm.Add 前移到 apply 之前即可消除这个空洞 —— 那条注释本身
    // （engine.go:563-564）要的就是"跳过事件里能带上候选 ID"。
    CandidateID string                 `json:"candidate_id,omitempty"`
    // Config 是没被测到的那一组参数（深拷贝，不持有调用方引用）。
    Config      map[string]interface{}  `json:"config,omitempty"`
    Stage       SkipStage               `json:"stage"`
    Cause       adapter.SkipCause       `json:"cause"`
    // Reason 原样保留既有自由文本（含 `%v` 的具体错误）。
    Reason      string                  `json:"reason"`
}

// Report 新增三个字段（engine.go:15-58）。
//
// # 为什么三者同时存在
//
//   Skips      —— 明细：哪一组参数、什么原因、原文。
//   SkipCounts —— 按码计数：报告读者一眼看出"3 个没测，其中 2 个是环境问题"。
//   SkipsTotal —— 一个数：给**只关心"测了几个"**的下游用。
//
// engine.go:38-43 反对过"按码逐个统计"（那是资格剥夺的场景）：对下游而言
// "这份数据不可用"是同一件事，按码统计会诱使下游只处理它认识的码。
// 本项正相反 —— 不同码的**处置不同**，必须按码。而为了不让"只关心总数"的
// 下游被迫枚举码，单独给出 SkipsTotal。两者由 AttachSkips 一次写死，
// 三者不相等就是 bug（不变量测试盯着）。
Skips      []SkipRecord     `json:"skips,omitempty"`
SkipCounts map[string]int   `json:"skip_counts,omitempty"`
SkipsTotal int              `json:"skips_total,omitempty"`

// AttachSkips 是**唯一**写入入口：明细/总数/计数三者一次落定。
func AttachSkips(r *Report, skips []SkipRecord)

// SkipSummaryLine 是一次运行结束时那条收口事件（两条执行体共用）。
func SkipSummaryLine(r *Report) string
```

**`SkipSummaryLine` 的硬约束（team-lead 追加，不可协商）**：文案里**必须无条件列出**
`SkipCauseUnclassified` 的个数，**即使是 0 也要出现**。

理由是「只在非零时显示」会让两种完全不同的状态长得一模一样：

```
这一轮确实没有任何未归因的跳过      ← 好事
这一版忘了统计未归因的跳过          ← 缺陷，且被前者的措辞掩盖
```

同族的现有教训：`engine.go:38-43` 与 T05 的 `QualificationsStatus` 都是同一个道理 ——
**被折叠掉的区分等于没有区分**，而「缺省/零值」恰恰是最容易被折叠的那一格。
（形态上的先例：`dependency_reconcile.go:969-978` 的 `notProbedSuffix` 只在非空时追加，
那是**说明**；本项是**指标**，指标必须恒在。）

`BuildReport` 的签名**不变**（`engine.go:771`，被 `agent.go:734` 与多处测试调用）。
调用方在 `report := BuildReport(...)` 之后 `AttachSkips(report, skips)` ——
与 `report.PracticalEffects = ...`（`engine.go:689`、`agent.go:735`）同一做法。

### 3.4 为什么不选其他载体

| 候选方案 | 否掉的硬理由 |
|---|---|
| **复用 `Qualification`** | 语义相反。`qualification.go:31-39` 写明两条轴的分工；`dependency_gate.go:47-49` / `dependency_reconcile.go:452-459` 更进一步写明「BLOCKED 不挂资格：没有数据可谈数据能不能用」。复用等于把「未测」塞进「测了但不可用」，正是 P1-3 §4.3.1 禁止的那件事 |
| **只有一个 `skipReason`（现状）** | 自由文本不可判、不可计数、不可跨语言消费。N45 的缺陷就是它 |
| **给跳过的候选一个 Classification（如 `NOT_MEASURED`）** | 会污染四处下游：`ClassificationCount`（`engine.go:784`）把它当分类统计；`SelectFrontInputs`（`qualification.go:220-236`）按 `ClassValid` 过滤虽不受影响，但 `ParetoFront`/`Improvement`/知识沉淀的语义会被重新解释；`replay.experimentsUsed`（`executor.go:337`）与 T06 的两档回放判定会再生歧义。最要紧的是：`evals` 的语义是「**有评价**的候选」，塞进去之后 `Evaluation.Metrics` 是 nil，全链路上每个消费者都要加一次 nil 判断 |
| **只放 `Report.SkipCounts map[string]int`** | 丢明细。排障时「哪一组参数没测」是唯一线索，而 `CandidateID` 正是 `engine.go:563-564` 已经为此引入的 |
| **放 `adapter.Result.Data[...]`** | 只活在适配器内部，到不了报告；而且 `Data` 是无类型 map，读的人要猜键 |
| **两个枚举（`adapter.SkipCause` + `optimizer.SkipVerdict`）** | `engine.go:74-77` 的教训：「避免造出两套并存的模型（两套模型必然分裂）」。本项的翻译是恒等映射，没有存在理由 |

---

## 4. 「跳过」在报告上的完整表达

### 4.1 会计恒等式（这是 N45 的核心答案）

```
Goal.MaxExperiments  =  len(Candidates)  +  SkipsTotal  +  从未生成候选
（预算）                （测了、有结论）    （测了没成/没测）  （预算没用满）
```

- 前两项**都在报告里**（`Report.Goal` 本来就带 `MaxExperiments`，`goal.go:20`）；
- 第三项**不由报告发明字段**：它的原因只有 agent 知道（每轮上限 / 轮数 / 去重），
  已有两条事件专门解释它（`agent.go:512-516` 的「配置与预算冲突」、`:536-544` 的
  「每轮候选数按配置收窄」）。报告层再造一个 `UnusedBudget` 字段会与它们重复，
  而且算不出正确值（引擎侧没有"每轮上限"的概念）。

### 4.2 一个具体例子（team-lead 问的那个场景）

预算 8，实际出报告 5 个候选。报告 JSON：

```json
{
  "goal":   { "max_experiments": 8, "minimize": ["latency_p99_ms"] },
  "candidates": [ /* 5 条，各有 classification / metrics */ ],
  "skips_total": 3,
  "skip_counts": { "SNAPSHOT_KEY_MISSING": 2, "DEPENDENCY_BLOCKED": 1 },
  "skips": [
    { "candidate_id": "cand-3f2a…", "config": { "backlogQuotaDefaultLimitGB": "20" },
      "stage": "APPLY", "cause": "SNAPSHOT_KEY_MISSING",
      "reason": "以下参数在 pulsar 配置里读不到当前值（可能是参数名拼错、该参数不允许动态变更，或读回结果不完整）：backlogQuotaDefaultLimitGB；没有可信的回滚目标，故未应用任何变更（集群未改动）",
      "blames_candidate": false, "retriable": false, "needs_declaration_audit": true },
    { "candidate_id": "cand-9c17…", "config": { "dispatcherThrottlingRateInMsg": … },
      "stage": "APPLY", "cause": "SNAPSHOT_KEY_MISSING", "reason": "…（同上）",
      "blames_candidate": false, "retriable": false, "needs_declaration_audit": true },
    { "candidate_id": "cand-51bd…", "config": { "journalSyncData": false },
      "stage": "PRECHECK", "cause": "DEPENDENCY_BLOCKED",
      "reason": "依赖不可用：pulsar-broker 探活失败（可重试）…",
      "blames_candidate": false, "retriable": true, "needs_declaration_audit": false }
  ]
}
```

**读者的三步读法**：

1. `5 + 3 = 8 = max_experiments` ⇒ **预算跑满了，缺口全部有据可查**。
   （若 `5 + 3 < 8`，差额是「从未生成候选」，去事件流看轮次/每轮上限那两条。）
2. `skip_counts` ⇒ 「3 个没测，其中 **1 个**是环境问题（`DEPENDENCY_BLOCKED` 可重试），
   **2 个**要平台对账声明（`SNAPSHOT_KEY_MISSING`，重试无用）」。
   —— 这正是 team-lead 要的那句话，且**不需要看事件流**。
3. `skips[].config` ⇒ 具体是哪三组参数；`reason` ⇒ 原始错误原文。

### 4.3 事件流上的一句话（两条执行体相同）

在 `AttachSkips` 之后发一条（位置：`engine.go:688` 报告组装后 / `agent.go:734` 之后）：

```
本次预算 8 个候选：5 个有评价结论；3 个未测量（SNAPSHOT_KEY_MISSING×2 需对账 Adapter 声明、
DEPENDENCY_BLOCKED×1 环境可重试）；未归因 0 个；0 个预算未生成候选
```

「未归因 N 个」这一段**恒在**（N=0 也写，见 §3.3 的硬约束）。它是本项唯一能回答
「这一版的归因链有没有断」的数：`0` 是好消息，而这个 `0` 与「忘统计」在文案上必须可区分。

**注意这个不对称是有意的，别去"统一"它**：

| 载体 | N=0 时 | 为什么 |
|---|---|---|
| 收口事件文案 | **必须写出「未归因 0 个」** | 事件是**一次性**的：读者只有当下这一眼，漏了就再也看不到，因此「0」与「没统计」必须可区分 |
| 报告 JSON `skip_counts` | **不出现该项**（map 只镜像真实记录） | 报告是**可复算**的：`Σskip_counts == skips_total` 是硬不变量，凭空塞一个 `"": 0` 会破坏「map 只统计存在过的码」这条读法，并让"存在过的码"这一集合变成不可信 |

即：**事件负责回答「有没有断」，报告负责回答「断在哪」**。两处职责不同，取值形态因此不同。

单个候选的跳过事件保持「一候选一行」，只在结尾追加原因码（`candidate_events.go` 收口）：

```
候选配置应用失败，已跳过（不影响其余候选；原因码 SNAPSHOT_KEY_MISSING）：以下参数在 pulsar 配置里读不到…
```

`Reason` 字段不动（含 `%v`），只在前面插入码 —— 既有信息零损失。

### 4.4 与 `QualificationsDisqualified` 的关系

两者**按构造互斥**：被跳过的候选从不进入 `evals`（`engine.go:594` 的 `continue` 在
`Evaluate` 之前），因此 `QualificationsDisqualified`（`engine.go:787-789` 遍历 `evals`）
不可能数到它们。报告里可能出现四种组合：

| `len(front)` | `SkipsTotal` | `QualificationsDisqualified` | 读者应当读到 |
|---|---|---|---|
| >0 | 0 | 0 | 正常 |
| >0 | >0 | 0 | 有些候选没测，但结论基于已测的那部分 |
| 0 | >0 | 0 | **什么都没测成**（不是"都退化"） |
| 0 | 0 | >0 | 测了但数据不可用（T06 已覆盖） |
| 0 | >0 | >0 | 两件事都有 |

**第四行之外的三行都需要下游改读法**，其中第三行是当前**已经存在的活缺陷**（见 §6-R2）。

---

## 5. 归不进任何一类的情形（诚实清单）

以下情形本设计**不假装能分类**，均落 `SkipCauseUnclassified` 或明确标注误判方向：

| # | 情形 | 为什么归不进 | 现状 | 后续 |
|---|---|---|---|---|
| G1 | **分布式测量失败**（`engine.go:269` / `agent` 的 `分布式执行失败`） | 归因在 worker 进程，跨进程只传了字符串（N36：`ResultReport.Error string`）。在控制面按文案猜就是关键词表 | 记 `Unclassified`，`Reason` 保留原文 | 并入 N36：给 `ResultReport` 加 `failure_kind`，本设计不动跨进程协议 |
| G2 | **`第 N 轮 Benchmark 失败`**（`benchmark.go:180`，程序在正式轮次中崩） | 既可能是候选把程序搞崩（`CANDIDATE_DEFECT`），也可能是环境抖动；`a.Benchmark` 的 error 没有结构化码 | 记 `Unclassified` | 需要 Adapter 侧给码（`adapter.CauseOfError` 已就位，实现方为零） |
| G3 | **Adapter `ParameterSchemas` 声明过窄，误伤合法候选** | 唯一能区分的信息（集群真实支持的参数集）不存在于任何一处；能参照的只有声明本身 | 记 `CANDIDATE_PARAM_REJECTED`（**可能冤枉候选**），`Reason` 里已含「可调参数清单 / 已声明维度清单」（`param_validation.go:318-325`），人类可据此看出声明太窄 | 需要「声明 ↔ 集群实际」的对账能力（与 N42 的 `SNAPSHOT_KEY_MISSING` 同源） |
| G4 | **`SNAPSHOT_KEY_MISSING` 到底怪谁** | 候选拼错键 vs Adapter 声明错 vs 集群不支持动态变更，三者文案相同 | 记 `SNAPSHOT_KEY_MISSING`，`blames_candidate=false`（保守：不冤枉候选）、`needs_declaration_audit=true` | 同 G3 |
| G5 | **工程文件只读 / 权限 / 磁盘满** | 适配器把这类失败表达成 `NewFailedResult(msg)`，无码 | 记 `EnvironmentNotReady` 的条件是**有码**；无码时落 `Unclassified`。**不要**因为"听起来像环境"就归环境 | Adapter 实现 `CauseOfError`/`Result.Cause` 后自然分类 |
| G6 | **回滚失败 → 中止优化**（`engine.go:552-554`、`abortByRollbackFailure:837`） | 它不是「跳过该候选」，是**整轮中止**（`Run` 返回 `(nil, err)`，无报告） | **不进 `Skips`**（没有报告可写）。它是并列的第三阶段：测量前跳过 / 评价后剥夺 / 环境脏 ⇒ 整轮中止 | 保持现状 |
| G7 | **全部候选都被跳过（非依赖门禁）** | 当前行为是照常产出一份空报告（`engine.go:630-632` 明确说这属"另一套处置"，P1-3 不许动） | `evals` 空 + `SkipsTotal>0` ⇒ 报告形状正常但**没测任何东西** | 见 §6-R2：本设计**让它可见**，但不改中止语义（另立 N45-c） |

---

## 6. 风险与回归策略

### R1 既有行为被改变的风险：**低**，但有三处必须逐条断言

| 不变式 | 回归策略 |
|---|---|
| 跳过的候选**永不**进 `evals` / `ParetoFront` / `Improvement` / 知识库 | 断言：`len(Candidates)` 与既有测试完全相同（改前后同一 fixture 对比） |
| 依赖门禁「全阻断 ⇒ 中止」语义不变（`engine.go:637-641`、`agent.go:691-696`） | 既有测试原样通过；`depGated`/`depBlocked` 计数逻辑一行不改（`Skips` 是**加法**） |
| 回滚失败 ⇒ 中止语义不变（`abortByRollbackFailure`） | 既有测试原样通过；`G6` 明确不进 `Skips` |

### R2 最重要的既有缺陷（本设计**让它可见**，不改语义）

`len(evals)==0 && SkipsTotal>0` 时，引擎照常返回一份「成功形状」的报告：
`Improvement` 全 0、`ParetoFront` 空、`ClassificationCount` 空。
回放（`replay/executor.go:245-268`）会把**空的 front** 读成「评价为退化」并降级策略 ——
**这与 T06 修掉的是同一个病，只是走过的是另一条门**（N40 只堵了"资格剥夺"那一道）。

本设计的处置分两步，都不含糊：

1. **立刻做**（T05）：`replay` 增加一格 —— `SkipsTotal>0 && len(front)==0 &&
   QualificationsDisqualified==0` ⇒ 记 `Skipped` + 一条明确文案
   （「本次**什么都没测成**，不是策略退化」），**不判退化**。
2. **明确不做**（登记 N45-c）：不把「全部跳过 ⇒ 中止、不产出报告」写进 N45。
   理由：P1-3 §4.3.1 在 `engine.go:526`、`:630-632` 两处显式把「全部 apply 失败 /
   全部基础设施失败」划到本任务处置范围之外，而且改它会让「部分跳过」与「全部跳过」
   变成两套出报告规则 —— 那是**新决策**，不该夹带在可见性修复里。

### R3 `Cause` 为空的一律落未知，不许"就近归类"

断言：`AllSkipCauses()` 的完备性测试 + 「零值不得被映射到任何已知码」的显式用例。
没有这条断言，`switch` 一加 `default: return EnvironmentNotReady` 就会把
「G1/G2/G5」三种未归因的跳过永久伪装成环境问题 —— 那正是 N45 想消灭的东西。

### R4 报告字段历史兼容

- `optimizer.Report` 三个新字段全部 `omitempty`：老工件/老任务反序列化不受影响。
- 历史任务（`persist.buildReportFromTask:456-494`）重建报告时**没有** skip 数据 ⇒
  必须显式标 `skips_status: not_persisted`（照抄 T05 的 `QualificationsStatus` 教训，
  `dto.go:162-186`）：**`null` 与 `[]` 在多数客户端都读成空数组，而两者结论相反**
  （"不知道" vs "记录过、没有跳过"）。
- 落库：`model.OptimizationTask` 加 `SkipRecords []SkipRecordRecord
  gorm:"type:jsonb;serializer:json"`（先例：`model.go:340-362` 的 `Evaluation.Qualifications`、
  `model.go:201` 的「新增列由 store.Migrate 的 AutoMigrate 补齐」）。

### R5 两条执行体漂移

守卫沿用既有形状（`agent/candidate_skip_test.go:260-269`、`controlplane/source_guard_test.go`
的 `mustContainGoCode`，用 `go/scanner` 剥注释后匹配**代码**）：断言
`optimizer/engine.go` 与 `agent/agent.go` 的每一个 skip 点都调用 `Classify*Skip` 且
`AttachSkips` 各调用一次。谁内联一个 `adapter.SkipCauseXxx` 字面量就变红。

### R6 optimizer 包禁域词

`optimizer/no_domain_words_test.go` 扫描注释 + 字符串 + 标识符，禁词含
`broker / topic / partition / query / table / row…`。本设计在该包内新增的
**注释与文案不得出现** `broker`（`SNAPSHOT_UNAVAILABLE` 的真实例子恰好在 pulsar 域里，
写文档可以，写 optimizer 源码注释不行）。

---

# Part A：系统设计

## A1. 实现思路与难点

| 难点 | 处置 |
|---|---|
| **错误已是自由文本**（`Result.Error string` + `fmt.Errorf`） | 不加第二套错误体系：复用 `warmup.Coder`（`warmup.go:124-130`）+ `KindOfError`（`:190-199`）的形状，在 `adapter` 定义 `SkipCauser` / `Result.Cause`，`errors.As` 提取。**唯一**的分类实现放 `optimizer/skip_classify.go` |
| **两种失败载体**（`error` 与 `(StatusFailed, nil)`，N47） | `adapter.CauseOf(err, res)` 是唯一提取入口，同时看两条。缺一条就会让一半失败形态重新无码 |
| **不知道也不许猜** | 零值 `Unclassified` 一等公民 + 完备性/默认收紧断言（R3） |
| **两处执行体**（`Engine.Run` / `Runner.Run`） | 分类、文案、写报告三件事各自收口到一个函数，静态守卫钉住两个调用点（R5） |
| **报告三份拷贝** | `optimizer.Report`（事实）→ `controlplane.Report`（DTO，逐字段拷贝，`dto.go:404-428`）→ `persist.buildReportFromTask`（历史重建）。三处都要加，且历史路径要能"如实说没有" |
| **不能造第二套模型** | 只引入一个枚举（`adapter.SkipCause`）；`optimizer.SkipRecord` 直接引用它，不做翻译表 |

架构模式：**判定（adapter）/ 分类（optimizer）/ 载体（optimizer.Report）/ 呈现（controlplane DTO）** 四层，
与 P0-2、P1-3 完全同构，不引入新模式。

## A2. 文件清单

```
internal/adapter/skip_cause.go                 新增  枚举 + 判据 + 错误契约 + 提取
internal/adapter/result.go                     修改  Result.Cause + NewFailedResultWithCause
internal/adapter/skip_cause_test.go            新增  完备性 / 判据表 / 默认收紧 / 两种载体
internal/adapter/param_validation.go           修改  unknownParamError / validateBySchema 包成带码
internal/adapter/pulsar/component.go           修改  快照两处带码（:366-372）
internal/adapter/starrocks/component.go        修改  快照两处带码（:114-121）
internal/adapter/starrocks/starrocks.go        修改  快照两处带码（:309-315）
internal/optimizer/serve_evaluator.go          修改  ServeOutcome.Wiring（5 处置位）
internal/optimizer/skip_classify.go            新增  分类唯一实现（apply / measure / serve）
internal/optimizer/skip_classify_test.go       新增  码 → 判据；无码 → 未知
internal/optimizer/skip_report.go              新增  SkipStage / SkipRecord / AttachSkips / 文案
internal/optimizer/skip_report_test.go         新增  三字段一致 / 会计恒等式 / 历史 not_recorded
internal/optimizer/engine.go                   修改  Report 三字段 + 候选循环（cm.Add 前移）+ 收口事件
internal/optimizer/candidate_events.go         修改  三条文案带原因码（签名 + 码拼接）
internal/agent/agent.go                        修改  候选循环（cm.Add 前移）+ AttachSkips + 收口事件
internal/agent/serve_eval.go                   修改  candidateEval 带 Stage/Cause
internal/agent/skip_wiring_test.go             新增  静态守卫：两体都走 Classify*Skip（R5）
internal/controlplane/dto.go                   修改  DTO Report 三字段 + 逐条派生布尔
internal/controlplane/persist.go               修改  落库 + 历史重建（skips_status）
internal/model/model.go                        修改  OptimizationTask.SkipRecords (jsonb)
internal/controlplane/skip_visibility_test.go  新增  live/historical 两路可见性 + not_persisted
internal/replay/executor.go                    修改  全跳过 ⇒ Skipped（不是退化）+ 文案
docs/decisions/n45-skip-cause-decision.md         新增  本文
docs/decisions/n45-skip-cause-class.mermaid       新增  类图
docs/decisions/n45-skip-cause-sequence.mermaid    新增  时序图
```

## A3. 数据结构与接口（类图）

见 `docs/decisions/n45-skip-cause-class.mermaid`。要点：

- `adapter.SkipCause` 是**唯一的**原因枚举，自带三个判据方法（生产者拥有语义，同 `RollbackVerdict.Eligible()`）；
- `optimizer.SkipRecord` 引用它，不翻译；
- `Report` 与既有两条轴（`ClassificationCount`、`QualificationsDisqualified`）并列新增三项；
- `controlplane.Report` / `model.OptimizationTask` 是同一事实的另两个视角，各自带 `*_status` 标记。

## A4. 程序调用流程（时序图）

见 `docs/decisions/n45-skip-cause-sequence.mermaid`。覆盖三个 skip 点 + 报告组装 + 落库 + 历史重建。

## A5. 不清晰点（已做假设；§1 已由 team-lead 拍板，其余待工程师遇到时回报）

1. ~~**事件文案改签名会波及既有断言**~~ **【已拍板：改签名】** team-lead 同意
   `CandidateApplyFailed(reason)` → `CandidateApplyFailed(cause, reason)`，
   `agent/candidate_skip_test.go:182` 与 `optimizer` 侧同类断言同步改。
   **附加硬要求**：函数注释必须写明「码为什么必须单独传、不许拼进 reason」——
   拼接后对下游仍是自由文本，「按码分类」会立刻退化成「从文案猜原因」。
2. **`model.OptimizationTask.SkipRecords` 是新列**，靠 `store.Migrate` 的 AutoMigrate 补齐。
   假设生产环境走 AutoMigrate（`model.go:201` 的注释是这么写的）。
3. **`Skips` 不进 `BudgetConsumed`**：预算记账（`controlplane/candidate_budget.go`）保持现状。
   skip 是否算"消耗"在 agent 侧已有两套处置（apply 失败 `cancelAttempt`、测量失败
   `endAttempt(false)`），本设计不碰。
4. **源码候选（L3）**：`agent.evaluateSourceCandidate`（`serve_eval.go:124-147`）同样产
   `skipReason`，本设计一并纳入（同 `SkipRecord`），但 `CandidateID` 前移只做在参数候选循环上
   —— 源码候选的登记点在 `agent.go:1468`，若也前移会改动 `runSourceOptimization` 的
   错误语义。假设"源码候选的跳过允许暂时无 ID"（有 `Config` 里的 `source_patch` 足以定位）。

---

# Part B：任务分解

## B1. 依赖包

无需新增第三方依赖（纯 Go 标准库 + 既有包）。新增的包内依赖方向：
`optimizer → adapter, benchmark, warmup`（warmup 是叶子包，`warmup → adapter`，无环）。

## B2. 任务列表（5 个，按依赖排序）

### T01 跳过原因契约层（P0）
- **源文件**：`internal/adapter/skip_cause.go`(新)、`internal/adapter/result.go`、
  `internal/adapter/skip_cause_test.go`(新)
- **依赖**：无
- **交付**：`SkipCause` 9 个取值 + `AllSkipCauses()` + 三个判据方法（含默认收紧）+
  `SkipCauser` / `NewSkipCauseError` / `CauseOfError` / `CauseOf` / `Result.Cause` /
  `NewFailedResultWithCause`
- **验收**：完备性断言（每个取值都有判据）；零值不得等于任何已知码；
  `%w` 包装后仍可取回码

### T02 产生方给码 + 分类唯一实现（P0）
- **源文件**：`internal/adapter/param_validation.go`、`internal/adapter/pulsar/component.go`、
  `internal/adapter/starrocks/component.go`、`internal/adapter/starrocks/starrocks.go`、
  `internal/optimizer/serve_evaluator.go`、`internal/optimizer/skip_classify.go`(新)、
  `internal/optimizer/skip_classify_test.go`(新)
- **依赖**：T01
- **交付**：三处快照失败带码（各两种）；参数校验失败带码；`ServeOutcome.Wiring`；
  `ClassifyApplySkip` / `ClassifyMeasureSkip` / `ClassifyServeSkip`
- **验收**：N42/N46 的既有测试原样通过（文案不变，只多一个码）；
  `warmup.Kind` 六值映射全部有用例；未知错误 → `Unclassified`（不许就近归类）

### T03 报告载体与文案收口（P0）
- **源文件**：`internal/optimizer/skip_report.go`(新)、`internal/optimizer/engine.go`(Report 字段)、
  `internal/optimizer/candidate_events.go`、`internal/optimizer/skip_report_test.go`(新)
- **依赖**：T01
- **交付**：`SkipStage` / `SkipRecord` / `Report.Skips|SkipCounts|SkipsTotal` /
  `AttachSkips` / `SkipSummaryLine`；三条跳过文案带原因码
- **验收**：
  - `SkipsTotal == len(Skips) == ΣSkipCounts` 不变量；
  - `AttachSkips` 深拷贝 Config；
  - `BuildReport` 签名未变（既有调用点零改动）；
  - **`SkipSummaryLine` 恒输出「未归因 N 个」（N=0 也输出）**，并有用例同时断言
    `N=0` 与 `N>0` 两种文案（只测一种会让"漏统计"通过）；
  - **改 `CandidateApplyFailed` / `CandidateDependencyBlocked` 签名时，函数注释必须写明
    「为什么码要单独传、不许拼进 reason」**（team-lead 追加要求）：
    拼接后的字符串对下游仍然是自由文本，「按码分类」会立刻退化成「从文案猜原因」，
    而那正是 N45 要消灭的形态。注释不写，下一个人合并参数时没有任何阻力。

### T04 两条执行体接线（P0）
- **源文件**：`internal/optimizer/engine.go`、`internal/agent/agent.go`、
  `internal/agent/serve_eval.go`、`internal/agent/skip_wiring_test.go`(新)
- **依赖**：T02、T03
- **交付**：`cm.Add` 前移到 apply 之前；三个 skip 点各自 `Classify*Skip` + 记 `SkipRecord`；
  报告组装后 `AttachSkips` + 发 `SkipSummaryLine`
- **验收**：既有「跳过」测试全部通过（事件文案前缀不变，只多原因码）；
  静态守卫：两体的每个 skip 点都走 `Classify*Skip`；`evals` 内容与改前逐字节相同

### T05 可见性与下游读法（P0）
- **源文件**：`internal/controlplane/dto.go`、`internal/controlplane/persist.go`、
  `internal/model/model.go`、`internal/replay/executor.go`、
  `internal/controlplane/skip_visibility_test.go`(新)
- **依赖**：T04
- **交付**：DTO 三字段 + 逐条派生布尔；`skips_status`（recorded/not_persisted）；
  `OptimizationTask.SkipRecords` 落库 + 历史重建；replay 全跳过 ⇒ `Skipped` 而非退化
- **验收**：live 与 historical 两路都能读到同样的 skip 数据；旧任务读成 `not_persisted`
  （**不得**读成"没有跳过"）；`replay` 新用例：全跳过 + front 空 ⇒ 不判退化

## B3. 共享知识

- **一个事实只有一个码**：`SkipCause` 定义在 `adapter`，`optimizer` 直接复用，**不做翻译表**。
  理由与 `optimizer.Qualification` 复用 `adapter.QualDependency*` 完全相同。
- **零值 = 不知道**：任何 `SkipCause` 的 `switch` 必须有 `default:` 且方向是**收紧**
  （不重试、不怪候选、不宣称平台要修）。新加取值必须同时加进 `AllSkipCauses()`。
- **不许新增关键词表**：本项所有分类只认 `errors.As` / `errors.Is` / 结构化字段。
  （`dispatch_boundary.go:207-219` 已把关键词表定为兜底手段，新的判定不许再用。）
- **文案收口**：所有跳过事件文案只能从 `optimizer` 出，两条执行体都调它；
  文案里**必须**同时有原因码与原文；**码必须是独立参数，不许拼进 reason**
  （拼进去 = 下游只能从文案猜 = 回到 N45 的原始缺陷）。
- **「未归因」恒显示**：`SkipSummaryLine` 必须无条件列出 `SkipCauseUnclassified` 的个数，
  N=0 也列出。只在非零时显示，会让「确实没有未归因」与「这一版忘了统计」同形。
- **不要动**：`depGated`/`depBlocked` 的全阻断中止语义、`abortByRollbackFailure` 中止语义、
  `SelectFrontInputs` 的两条过滤条件、`BuildReport` 签名。
- **optimizer 包禁域词**：注释/字符串/标识符里不得出现 `broker / topic / partition /
  query / table / row / sql / scan …`（`no_domain_words_test.go` 会红）。
- **历史数据三态**：`not_persisted` / `recorded+空` / `recorded+非空`，结论分别是
  「不知道」「确实没跳过」「跳过了这些」。消费方**禁止**用 `len()==0` 判断。

## B4. 任务依赖图

```mermaid
graph TD
    T01["T01 契约层<br/>adapter.SkipCause + CauseOf"]
    T02["T02 产生方给码 + 分类实现<br/>param_validation / 3 处快照 / ServeOutcome.Wiring / skip_classify"]
    T03["T03 报告载体 + 文案收口<br/>SkipRecord / Report 三字段 / AttachSkips"]
    T04["T04 两条执行体接线<br/>Engine.Run + Runner.Run + 静态守卫"]
    T05["T05 可见性与下游读法<br/>DTO / 落库 / 历史重建 / replay"]

    T01 --> T02
    T01 --> T03
    T02 --> T04
    T03 --> T04
    T04 --> T05
```

---

## 附：本设计**不做**的事（显式登记）

| 项 | 为什么不做 | 归属 |
|---|---|---|
| 跨进程传递失败码 | 属 N36 的协议变更（`ResultReport` 加 `failure_kind`），与本项耦合但可独立完成 | N36 |
| 「全部跳过 ⇒ 中止、不产出报告」 | P1-3 显式划在本任务范围外（`engine.go:526,630-632`），且是新决策 | **N45-c（team-lead 已确认登记）** |
| Adapter 声明 ↔ 集群实际参数集的对账 | 需要新的观测能力（与 N42 同源），不是报告层能解决的 | **N45-d（team-lead 已确认登记）** |
| skip 是否计入 `BudgetConsumed` | agent 侧已有两套处置，本设计不碰 | 保持现状 |
