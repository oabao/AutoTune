# N36 决策：跨进程结构化事实的传递（Worker → 控制面）

> 决议项：N36（`docs/acceptance/phase-4-backlog.md:170`）——「Worker 分布式路径把结构化错误拍平成字符串」。
>
> 本文只回答一件事：**「这个候选为什么没测成」这件事，在跨进程这一跳上能不能活着过去。**
> 判据、分类、放行语义本文件一律**不改**，只补一条传输通道。

---

## 0. 先给结论

| 问题 | 唯一结论 |
|---|---|
| **Q1 传哪些** | **三项**：`Stage`（失败发生在 apply 还是 measure）、`Cause`（适配器给的 `adapter.SkipCause`）、`WarmupKind`（`warmup.Kind`）、`InsufficientWindows`（哨兵位的跨进程等价物，**必须配 `Is` 才有消费者**，见 §6.5）。★ 初稿写的是「四项」，其中 `Warnings` **放错了类别**（告警属于**成功**的结果，不属于失败事实）⇒ 本轮删除。★ **但「删除等于远端告警丢失」这个推论是错的** —— 控制面在分发前已经本地 apply 过，告警在本地就 emit 了（§2.4）。所以**不补通道**。**不传** `ParamFindings`（结论已压成单一 `Cause` + 文案，`config_snapshot.go:126-133`）、**不传** `RollbackStatus`（已有）、**不传** `benchmark.BenchmarkResult` 等内容（已有）。依赖方向无阻碍：`worker` **已经** import `adapter`（`job.go:8`、`executor.go:12`），`warmup` 只 import `adapter` |
| **Q2 兼容** | **加可选字段，不做版本协商。** 三组合全部安全：旧 worker→新控制面 = `Facts` 零值 ⇒ **不产生任何码**（等价今天）；新 worker→旧控制面 = 多余字段被 gin 忽略（`worker_handler.go:70-82` 未用 `DisallowUnknownFields`，全库只有 `adapter/remote/artifact.go:90` 用了）；`/api/v1` 路径版本不变（`protocol.go:1`）。**唯一必须守的规则：`Facts` 零值必须与「旧 worker」完全等价** |
| **Q3 `Error string`** | **保留原样**，新增 `Facts` 并行。它是人读原文，N45 §1.3 已确立「`Cause` 与 `Reason` 不是替代关系」。**不删、不替换、不改语义** |
| **Q4 与 SkipCause 对接** | 传输类型 `*worker.RemoteFailure` **直接实现现有两个契约**（`adapter.SkipCauser` + `warmup.Coder`），于是 `ClassifyApplySkip` / `ClassifyMeasureSkip` / `skipCauseOfWarmup` **一行都不用改**。★ 但必须绕开一个陷阱：**「无码」不许伪装成「有码但未知」**，否则会把 `CANDIDATE_DEFECT` 吞掉（见 §6.2） |
| **Q5 不做** | ① 不改 `JobSpec`（控制面→worker 方向不需要新字段）；② 不改 `adapter/result.go` 与任何适配器；③ 不改分类逻辑；④ 不给 `ExecutionJob` 加数据库列；⑤ 不合并「agent 跳过 vs engine 回退进程内」这条既存分歧（登记 N36-b）；⑥ 不加协议版本协商 |
| **要不要拆** | **不拆**。四项字段是**同一件事的四个面**（「远端发生了什么」），拆开做会出现「传了 Cause 但没传 Stage ⇒ 用错的分类器」这种半成品，比不做更危险。实施顺序在**任务层面**拆（T01 载体 → T02 worker 侧填充 → T03 控制面接线 → T04 回归） |

---

## 1. 现状：一共**三个**拍平点，不是一个

任务描述只点了 `dispatcher.go` 那一处。实测有三级，而且**最上游那一级就在 worker 进程内部**：

| # | 位置 | 丢掉了什么 |
|---|---|---|
| **P1** | `executor.go:192`：`out.err = fmt.Errorf("应用配置失败: %s", applyFailureReason(applied, err))`（行号经实施方复核更正，初稿误记为 211） | `applied.Cause`（N46/N45-d/N45-g 的全部码）、`applied.Warnings`（静态参数告警）。**这是最要紧的一级**：码在 worker 进程内就已经没了 |
| **P2** | `agent.go:139`：`rep.Error = err.Error()`（`buildResultReport`） | 错误链上的全部结构化载体：`warmup.Coder`（`*warmup.BlockedError` 实现它）、`adapter.SkipCauser` |
| **P3** | `dispatcher.go:416`：`fmt.Errorf("远端执行失败: %s", job.Err)` | 一切。且 `job.Err` 是 `string`（`job.go:70`，由 `Complete` 从 `rep.Error` 赋值，`dispatcher.go:186`）⇒ **在控制面内部也已经不可恢复** |

### 1.1 `Execute` 一共有 5 个失败出口（实施方复核，行号已核）

| 行 | 内容 | 本项是否填 `Facts` |
|---|---|---|
| `executor.go:134` | `executor 未配置 adapter 解析器` | **不填**（零值），见 §7-9 |
| `executor.go:139` | `解析 adapter %s 失败: %w` | **不填**（零值） |
| `executor.go:143` | `adapter %s 未找到` | **不填**（零值） |
| `executor.go:192` | `应用配置失败: %s` | 填 `{Stage: apply, Cause, Warnings}` |
| `executor.go:207` | `out.err = runErr` | 填 `{Stage: measure, Cause, WarmupKind, InsufficientWindows}` |

前三个是「worker 自己装不起来」，语义上既不是 apply 也不是 measure。**本轮不填、不猜**（理由见 §7-9），
但需要在 `Execute` 里写清这条边界，否则下一个人会「顺手」给它们编一个阶段。

**这决定了 N36 的形状**：只加协议字段而不修 P1/P2，会得到一个**永远是零值的协议字段**——那正是本项目反复在杀的「声明了但没有生产者」。所以本项必须三级一起改，并用契约测试钉住（§8.2）。

---

## 2. Q1：要传哪些字段

### 2.1 先说依赖方向（这是唯一可能推翻方案的前提）

| 检查 | 结果 | 证据 |
|---|---|---|
| `internal/worker` 能不能 import `internal/adapter` | **早就可以**，且已经在用 | `worker/job.go:8`、`worker/executor.go:12`、`worker/agent.go:11` |
| `internal/worker` 能不能 import `internal/warmup` | 可以，无环 | `warmup` 只 import `adapter`（`warmup/warmup.go` import 块）；`warmup` 不 import `worker`/`optimizer`（grep 0 命中） |
| `internal/adapter` 会不会 import `worker` | 不会 | grep 0 命中 |

⇒ **不需要协议层镜像类型**。`adapter.SkipCause` 与 `warmup.Kind` 都是 `string` 底类型，JSON 原生友好；
`ResultReport` 本来就携带 `benchmark.BenchmarkResult`（`job.go:78`），携带领域枚举是既有风格，不是新破例。

### 2.2 必传三项（另有第 4 项被判**放错类别**，见 §2.4）

| 字段 | 来源（worker 侧） | 为什么必需 |
|---|---|---|
| `Stage` | `Execute` 的两个失败出口（apply / measure） | **控制面今天不知道远端失败发生在哪一阶段。** 旧代码在 agent 路径上把所有远端失败都当 measure 处理（`serve_eval.go:118-123`），于是一次「远端 apply 失败」会被 `ClassifyMeasureSkip` 分类，落进错误的处置分支。没有 `Stage` 就无法选对分类器 |
| `Cause` | `adapter.CauseOf(err, applied)`（**已有函数**，`skip_cause.go:300-308`） | 这是 N46/N45-d/N45-g 全部码的唯一出口。不传它，远端永远「未归因」 |
| `WarmupKind` | `warmup.KindOfError(err)`（`warmup/warmup.go:190-199`） | `*warmup.BlockedError` 是**结构体**，过不了 JSON。而 `KindCandidateDefect`（候选在预热期崩溃）是 G1 的原句「远端 panic 归因丢失」——它必须能过 |
| ~~`Warnings`~~ | ~~`applied.Warnings`~~ | **删除**。它的生产者只出现在**成功**路径（`starrocks.go:321-322` 的 `NewSuccessResult()` 上挂告警），把病放进 `FailureFacts` 就注定取不到值 —— 完整论证见 §2.4 |

### 2.4 ★ 自查：`Warnings` 放错了类别（本轮删除，登记 N36-c）

初稿把 `Warnings` 列进 `FailureFacts`。实施后发现它在**两端都是死的**：

| 端 | 事实 | 证据 |
|---|---|---|
| 生产端 | 告警只挂在**成功**的 `Result` 上 | `starrocks.go:321-322`：`res := adapter.NewSuccessResult(); res.Warnings = feWarnings` |
| 生产端 | 填 `Facts` 的唯一入口在**失败**分支，那里 `applied` 是 FAILED 的结果、`Warnings` 必然为空 | `executor.go:338-347`（`factsFromApplyFailure`）、调用点 `executor.go:239` |
| 消费端 | `FailureWarnings()` **零调用方** | `grep -rn FailureWarnings internal/` 只命中定义本身 |
| 消费端 | **成功路径根本不填 `Facts`** ⇒ 没有对象可读 | `agent.go:138-146`：只有 `err != nil` 时才 `rep.Facts = result.Failure` |

⇒ 结论：**告警不是「失败事实」，它是「这次测量可能不算数」的属性，属于结果侧。**
把它塞进 `FailureFacts` 是分类错误，而不是接线遗漏 —— 接线再补也补不出来，因为成功路径上没有 `Facts` 这个对象。

**本轮处置：从 `FailureFacts` 删除 `Warnings` 与 `FailureWarnings()`**（禁止留死字段）。

#### 那么「远端告警丢失」怎么办？—— ★ 不成立，通道不需要

team-lead 质疑过这一点：本地有活消费（`e.emitNotes` / `r.emitNotes` 读 `applied.Warnings`），远端没有
⇒ 删了是不是让「远端告警消失」这件事变得不可见？**这个推论必须否掉，因为它基于一个错误前提。**

**两条执行体都是「先在控制面本地 apply，再分发测量」**：

> 只用函数名、不写行号：行号随重构漂移，而「某行现在是不是还这么写」无法靠行号自证。
> 实施方复核时我给出的两个行号已经过期（`engine.go:618` 后来是 `:700`）—— 这就是不写行号的理由。

| 执行体 | 本地 apply 点 | 告警 emit 点 | 之后才分发/测量 |
|---|---|---|---|
| `agent.Runner` | `applyCandidateConfig`，**无条件** | `r.emitNotes(…, applied.Warnings)` | `runCandidate` → `DispatchAndWait` |
| `optimizer.Engine` | `e.adapter.ApplyConfiguration`，**无条件** | `e.emitNotes(…, applied.Warnings)` | `benchRunner.Run` / serve 分支 |

即「**先本地 apply → 紧接 emitNotes → 才可能走远端**」。

⇒ **远端任务的告警今天就已经进事件流了**，来源是控制面那次 apply。
worker 侧那次 apply（`worker.Executor.Execute` 里的 `a.ApplyConfiguration`）是执行面的复制（让测量在自己的执行环境里成立），
其告警是**同一份信息的副本**，不是新信息。而且当前唯一的告警生产者（StarRocks 静态参数）
读的是**集群目录**，两次 apply 得到的是同一份结论，不存在「只有 worker 才知道」的告警。

**若照「加通道」做，反而引入真缺陷：同一处 `emitNotes` 会 emit 两次**
（本地 apply 的告警 + worker 副本回传的告警），用户看到重复条目而不知道为什么。

⇒ **N36-c 结案为「不需要」**，不是「待做」。**复活条件**（写死，避免以后凭感觉重开）：
出现**只有 worker 侧 apply 才产出、控制面拿不到**的告警时（即告警依赖 worker 本地环境差异），
才需要成功路径的通道；届时必须同时解决「本地与远端两份来源去重」。

### 2.3 不传的三项（附理由）

| 不传 | 理由 |
|---|---|
| `ParamReconcileReport` / `ParamFindings` | N45-d 落地形态是**单码 + 文案**：`NewFailedResultWithCause(code, ConfigParamReconcileReason(report))`（`starrocks.go:434`），`ConfigParamReconcileReason` 已把逐键明细拼进文案（`config_snapshot.go:126-133`）。`Cause` + `Error` 已经无损。再传 findings 是**为了好看而增加一条会漂移的结构** |
| `RollbackStatus` | 已在协议里（`job.go:83-92`），本项不动它 |
| `benchmark.BenchmarkResult` 的副本 | 已在协议里（`job.go:78`）。`WarmupReport`（`benchmark/warmup.go:44`）已经带 `FailureKind`/`FailureStage`，但**只在成功路径非 nil**，所以 `WarmupKind` 仍需独立字段 |

---

## 3. 协议与类型定义

```go
// ---- internal/worker/job.go ----

// FailureStage 是「失败发生在哪一阶段」。
//
// 为什么必须由 worker 给出：控制面只看到「这个 Job 失败了」，
// 而 apply 失败与 measure 失败的处置相反（换候选 vs 可重试），
// 选错分类器就等于把事实塞进错的格子。
type FailureStage string

const (
	// FailureStageUnknown 是零值：不知道（旧 worker / 未填）。
	// ★ 零值语义 = 沿用今天的行为（按 measure 处理），不是「阶段无关」。
	FailureStageUnknown FailureStage = ""
	// FailureStageApply 表示配置没应用到目标上（含参数被拒、对账未通过）。
	FailureStageApply FailureStage = "apply"
	// FailureStageMeasure 表示配置已应用、测量没产出可比数据。
	FailureStageMeasure FailureStage = "measure"
)

// ★ 本枚举**故意只有三个取值**（含零值），**没有** dispatch 阶段。
//
// 初稿曾定义 `FailureStageDispatch = "dispatch"` 并在 §6.4 给它一条 case，
// 与 §7-9「三个基础设施出口不填 Facts」直接矛盾 ⇒ 会造出
// **一个没有生产者的常量 + 一条永远进不去的 case**（实施方复核指出）。
// 不引入它的理由有两条，都是结构性的：
//
//	① `optimizer.SkipStage` 只有 APPLY / PRECHECK / MEASURE 三个取值
//	   （skip_report.go:32-37），没有 dispatch。给装配期失败填 dispatch
//	   再路由到 apply 分类器，会让报告把阶段记成 apply —— 一个错的阶段。
//	② 想在传输层直接判 ENVIRONMENT_NOT_READY 就得改 ClassifyMeasureSkip 的映射，
//	   违反 §7-3「不改分类器映射」，且等于**在搬运层做分类**。
//
// ⇒ 装配期失败（executor.go:134/139/143）**填 Facts 零值**，被当作 measure 分类，
//   落到 UNCLASSIFIED。这不是图省事，是「认不出就说认不出」（skip_cause.go 原则 3）。

// FailureFacts 是「worker 侧知道、控制面必须知道」的结构化失败事实。
//
// ★ 硬约束一：零值必须与「旧 worker」完全等价 —— 任何字段为空都**不许**产生判定，
//   只许退回今天的行为（看 Error 原文）。
// ★ 硬约束二：本类型不参与「要不要应用 / 要不要跳过」的判定，只参与「这是哪一类失败」。
//   理由同 ResultReport.Rollback 的注释（job.go:83-92）：控制面唯一的依据就是本报告，
//   缺字段是**结构上无法传递**，不是「调用方忘了看」。
type FailureFacts struct {
	// Stage 见 FailureStage。
	Stage FailureStage `json:"stage,omitempty"`
	// Cause 是适配器/执行侧给出的原因码（adapter.SkipCause 的取值；空 = 未给）。
	//
	// 用 string 而不是 adapter.SkipCause：协议层不引入表达能力的耦合，
	// 且必须能承载「比本控制面更新」的 worker 发来的未知码（见 §4.3）。
	Cause string `json:"cause,omitempty"`
	// WarmupKind 是预热失败的结构化类别（warmup.Kind 的取值；空 = 未给）。
	WarmupKind string `json:"warmup_kind,omitempty"`
	// InsufficientWindows 表示命中了 benchmark.ErrInsufficientWindows 哨兵。
	//
	// 为什么必须单列一个 bool：哨兵是 errors.Is 的目标，**过不了 JSON**。
	// 而它的处置（SAMPLE_INSUFFICIENT，可重试）与其它失败不同（skip_classify.go:67-70）。
	InsufficientWindows bool `json:"insufficient_windows,omitempty"`
	// ★ 没有 Warnings：告警属于**成功**的结果，不属于失败事实（§2.4，登记 N36-c）。
}

// ResultReport 增加一个字段（其余一个字不改）。
type ResultReport struct {
	// ... 既有字段全部保留 ...
	Error string `json:"error,omitempty"` // 人读原文（**保留**，见 §5）
	// Facts 是上面 Error 的结构化对应物。零值 = 旧 worker。
	Facts FailureFacts `json:"facts,omitempty"`
	Rollback RollbackStatus `json:"rollback"`
}
```

```go
// ---- internal/worker/dispatcher.go ----

// RemoteFailure 是 DispatchAndWait 在 Job 失败时返回的结构化错误。
//
// 它**实现现有契约**（adapter.SkipCauser / warmup.Coder），因此
// optimizer.ClassifyApplySkip / ClassifyMeasureSkip / skipCauseOfWarmup
// 一行都不用改 —— 这是本设计的核心：**不新增第二条分类路径**。
type RemoteFailure struct {
	JobID string
	Text  string        // 人读（= ResultReport.Error，未加工）
	Facts FailureFacts
}

func (e *RemoteFailure) Error() string { ... }               // "远端执行失败: " + Text
func (e *RemoteFailure) Unwrap() error { return nil }        // 跨进程没有可保留的链，不伪造
func (e *RemoteFailure) WarmupFailureKind() warmup.Kind { ... } // 空 ⇒ KindUnspecified
func (e *RemoteFailure) FailureStage() FailureStage { ... }

// remoteFailureWithCause 只在「确实有码」时使用（见 §6.2 的遮蔽陷阱）。
type remoteFailureWithCause struct{ *RemoteFailure }
func (e *remoteFailureWithCause) SkipCause() adapter.SkipCause { ... }

// Is 让「窗口不足」哨兵在跨进程之后仍能被 errors.Is 命中。
// ★ 这是 Facts.InsufficientWindows 的**唯一消费者** —— 没有它，那个字段就是死的（§6.5）。
func (e *RemoteFailure) Is(target error) bool {
	if e == nil || !e.Facts.InsufficientWindows {
		return false // 多认一个哨兵 ⇒ 把基础设施失败判成「样本不足（可重试）」，处置方向相反
	}
	return errors.Is(target, benchmark.ErrInsufficientWindows)
}

// NewRemoteFailure 按 Facts 选择具体类型：有码 ⇒ 带 SkipCauser；
// 无码 ⇒ 不带。调用方只看见 error。
func NewRemoteFailure(jobID, text string, facts FailureFacts) error
```

```go
// ---- internal/worker/executor.go ----

// ExecuteResult 增加 Failure（其余不动）。
type ExecuteResult struct {
	Benchmark *benchmark.BenchmarkResult
	Rollback  RollbackStatus
	// Failure 是本次失败的结构化事实；成功路径零值。
	Failure FailureFacts
	err     error // 人读原文 + 保留错误链（进程内消费者如 worker.Run 仍用 errors.As）
}
```

> **不要照抄 `RollbackStatus` 的 JSON 缺省行为**（§8.3 的一条实测风险）：`RollbackStatus` 的字段**没有 json tag**（`executor.go:34-59`），JSON key 因此是 Go 字段名（`Attempted`/`Verified`…），其中 `Err error` 会被编成 `{}`。本设计的字段**必须显式写 tag，且不用 `error` 类型上协议**（`InsufficientWindows bool` + `Cause string` 就是这个原因）。

---

## 4. Q2：向后兼容

### 4.1 三种连接组合

| 组合 | 会发生什么 | 控制面必须怎么做 |
|---|---|---|
| **旧 worker → 新控制面** | `Facts` 缺失 ⇒ 零值（`Stage=""`、`Cause=""`、`WarmupKind=""`） | **不产生任何码**，退回今天：`fmt.Errorf("远端执行失败: %s", job.Err)` 等价物（`RemoteFailure` 不带 `SkipCauser`）。这是「零值 = 旧 worker」硬约束的来源 |
| **新 worker → 旧控制面** | 多余 JSON 字段被**忽略** | 无需动作。已核实：`bindJSON` 用 gin 的 `ShouldBindJSON`（`worker_handler.go:70-82`），**没有** `DisallowUnknownFields`；全库只有 `adapter/remote/artifact.go:90` 用了它（那是另一条协议） |
| **新 → 新** | 全量事实可用 | 正常路径 |

### 4.2 为什么不做协议版本协商

1. **加可选字段本身就是向后兼容的**；协商只在「新字段必填」时才必要，而本设计明确禁止必填语义（见 4.3）。
2. 协议路径已版本化（`/api/v1`，`protocol.go:1`）。为一次纯增量改动升到 v2，会让**所有**在跑的 worker 立刻失效 —— 用兼容性换一个不需要的序号。
3. `RollbackStatus` 加进协议时也没有协商（`job.go:83-92`），本次沿用同一处置。**先例是唯一的公平标准。**

### 4.3 反向兼容：新 worker 的码，旧/新控制面都得能接

- 新 worker 发来一个本控制面**还没登记**的码（例如后续新增的 `SkipCause`）⇒ 必须用 `adapter.SkipCause(code).Known()`（`skip_cause.go:148-158`）校验，**未知码降级为 `Unclassified`**，不许原样塞进报告（那会让报告出现一个没有处置规则的码）。
- 这条规则对「旧控制面」也自动成立：它压根不读 `Facts`。

---

## 5. Q3：`Error string` 怎么办

**保留，原样，不删不改语义。** 三条理由：

1. **它不是冗余**。`Error` 是人读原文（参数名、逐键明细、目标返回的错误包），N45 §1.3 已把「`SkipRecord.Cause`（机器读）与 `Reason`（人读）不是替代关系」写成硬规则；`adapter.Result` 里两者也是并存的（`result.go:37` vs `:48`）。
2. **删它一定会破旧 worker**：旧 worker 只填 `Error`。删字段 ⇒ 那些 worker 的失败变成「无原因的失败」。
3. 新字段 `Facts` 是**并行**的，不是替换关系。真正的替换会发生在「所有 worker 都升级」之后，而那一天不需要本决策来安排。

---

## 6. Q4：与 N45 `SkipCause` 的对接

### 6.1 唯一入口：让传输类型实现现有契约

```
RemoteFailure  ──(adapter.SkipCauser)──►  ClassifyApplySkip / ClassifyMeasureSkip（不改）
               ──(warmup.Coder)───────►  skipCauseOfWarmup（不改）
```

控制面消费侧一行不改，因为 `ClassifyMeasureSkip`（`skip_classify.go:67-78`）本来就是
「哨兵 → 适配器码 → 预热码 → 未知」四段，本设计只是让第 2/3 段在**跨进程**场景下也拿得到。
**绝不允许**在 `agent` / `engine` 里各写一段 `if remote: ...`（那会立刻产生第二条分类路径，
两处一漂移就没人能判断哪个对——`skip_classify.go:24-33` 已把这条写成教训）。

### 6.2 ★ 必须绕开的遮蔽陷阱（本设计最容易做错的一格）

**两个分类器都有同样的顺序**，所以这个陷阱在 apply 与 measure 两侧同时存在（实施方复核补充：初稿只写了 measure，那是漏的）：

```go
// ClassifyApplySkip（skip_classify.go:46-57）
① adapter.CauseOf(err, res) → ② skipCauseOfWarmup → ③ Unclassified

// ClassifyMeasureSkip（skip_classify.go:67-78）
① errors.Is(ErrInsufficientWindows) → ② CauseOfError → ③ skipCauseOfWarmup → ④ Unclassified
```

`ClassifyMeasureSkip` 的顺序是：

```go
① errors.Is(err, benchmark.ErrInsufficientWindows)
② adapter.CauseOfError(err)   // ← 只要返回 ok，就**终止**，不再看预热码
③ skipCauseOfWarmup(err)
④ Unclassified
```

如果 `RemoteFailure` **无条件**实现 `SkipCauser`，那么「无码但有预热类别」的失败会走成：

```
SkipCause() → SkipCauseUnclassified（因为 Facts.Cause 为空）
CauseOfError → (Unclassified, true)   ← ok=true！
⇒ ③ 被跳过 ⇒ KindCandidateDefect 被吞掉 ⇒ 候选 panic 又变回「未归因」
```

**这正是 G1 的原始症状，只是从「丢字段」变成「有字段但被遮蔽」——更难发现。**

⇒ 裁决：**条件实现**。有码时返回 `*remoteFailureWithCause`（实现 `SkipCauser`），无码时返回
`*RemoteFailure`（**不**实现 `SkipCauser`）。用一个构造器 `NewRemoteFailure` 收口，调用方只见 `error`。
编译期断言：

```go
var _ warmup.Coder      = (*RemoteFailure)(nil)
var _ adapter.SkipCauser = (*remoteFailureWithCause)(nil)
var _ error             = (*RemoteFailure)(nil)
```

### 6.3 `CANDIDATE_DEFECT` 在远端能不能正确判定

**能，条件是把 `WarmupKind` 传过来。** 链路：

```
worker: engine.RunBenchmark → runWarmup 返回 *warmup.BlockedError{Kind: KindCandidateDefect}
        ⇒ execute 把 warmup.KindOfError(err) 填进 Facts.WarmupKind
        ⇒ JSON
control plane: NewRemoteFailure → WarmupFailureKind() = CANDIDATE_DEFECT
        ⇒ ClassifyMeasureSkip → skipCauseOfWarmup → SkipCauseCandidateDefect ???
```

⚠️ 注意一个**已有的语义差**：`skipCauseOfWarmup`（`skip_classify.go:137-151`）把
`warmup.KindCandidateDefect` 映射成 `adapter.SkipCauseCandidateDefect`（`"CANDIDATE_DEFECT"`），
而本项不改变这个映射——远端与进程内因此**终于一致**。在此之前，进程内是 `CANDIDATE_DEFECT`、
远端是 `Unclassified`：同一个 panic，两条路径两个结论，这是 N36 要消灭的不对称本身。

### 6.4a ★ 每个跨进程 bool 都必须当场上写出消费者（`InsufficientWindows` 的教训）

初稿写了 `InsufficientWindows bool` 并说明「哨兵过不了 JSON」，但**没有写谁来读它**。
实施方顺着「`Unwrap` 恒 nil」推下去，发现后果是：

```
ClassifyMeasureSkip 第 ① 步：errors.Is(err, benchmark.ErrInsufficientWindows)
RemoteFailure.Unwrap() 恒 nil ⇒ ① 对远端错误**永远 false**
⇒ 远端「窗口不足」→ Unclassified（未归因、不可重试）
⇒ 进程内「窗口不足」→ SAMPLE_INSUFFICIENT（可重试）
```

**同一个失败两个结论** —— 比字段缺失更难发现：协议上字段在、也有写入点，扫一遍会以为接好了。

**契约（必须实现）**：

| 方法 | 契约 | 为什么 |
|---|---|---|
| `Unwrap() error` | **恒 nil** | 跨进程没有可保留的链。**不许**返回包装 error：那会把 `errors.Is/As` 的匹配面扩大到整条不存在的链，任意目标都可能被命中 |
| `Is(target error) bool` | 只在 `Facts.InsufficientWindows` 为真时承认 `benchmark.ErrInsufficientWindows`，其余一律 false | 这是该 bool 的**唯一消费者**，也是「一个事实一个判定」的最小实现 |

由此提炼一条**设计规矩**（本项起适用）：**协议里每加一个字段，同一段文字里必须写出它的消费点；
写不出消费点的字段不许加。** 本次两处违背（`InsufficientWindows` 无消费者、`Warnings` 放错类别）
都是这条规矩能直接拦住的。

### 6.4 `Stage` 怎么用（新增的唯一一处消费侧改动）

```go
switch facts.Stage {
case worker.FailureStageApply:   cause = optimizer.ClassifyApplySkip(err, nil) // 码在 err 里
case worker.FailureStageMeasure: cause = optimizer.ClassifyMeasureSkip(err)
default: /* 零值：旧 worker 与装配期失败，沿用今天（measure） */
	cause = optimizer.ClassifyMeasureSkip(err)
}
```

`Stage` 未知一律走 `ClassifyMeasureSkip` —— **与今天完全一致**，不猜。

**只有两条 case**：apply 与 measure。没有 dispatch（理由见 §3 枚举后的注释）。
装配期失败（`executor.go:134/139/143`）走 `default`，与旧 worker 同一条路 —— 二者在
控制面看来确实不可区分（都是「这个 Job 失败了，原因不明」），把它们分开需要
`SkipStage` 多一个取值，那是另一个决策。

---

## 7. Q5：明确不做

| # | 不做 | 理由 |
|---|---|---|
| 1 | **不改 `JobSpec`**（控制面→worker） | 事实是 worker 单向回传的；这个方向没有任何新信息需求。加字段=无被告的改动 |
| 2 | **不改 `adapter/result.go` 与任何适配器** | 码已经在 `Result.Cause` 里（N45/N45-d/N45-g 已落地）。N36 是**搬运**，不是生产 |
| 3 | **不改 `Classify*Skip` 的判定顺序与映射** | 顺序本身就是契约（`skip_classify.go:35-45` 的注释说明了为什么）。改它 = 同时改进程内行为 |
| 4 | **不给 `model.ExecutionJob` 加列** | 那要数据库迁移，且码只在**本次任务内**用于分类与报告；落库的 `Err` 文本已保留人读信息。登记为后续（若要做「跨重启的失败归因报表」再说） |
| 5 | **不合并「agent 跳过 vs engine 回退进程内」** | 同一个远端失败，agent 路径 `continue` 跳过该候选（`agent.go:856-861`），engine 路径**回退进程内重跑**（`runner.go:789-796`）。这是既存分歧，且回退是刻意的（「6 程序回归不变」）。改它属于执行策略决策，与本项正交 —— **登记 N36-b** |
| 6 | **不删 `fmt.Errorf` 的文案前缀** | 文案是排障第一手信息。`RemoteFailure.Error()` 保留 `"远端执行失败: "` 前缀，既有断言与日志检索不变 |
| 7 | **不加协议版本协商** | 见 §4.2 |
| 8 | **不把 `ParamFindings` 搬上协议** | 见 §2.3 |
| 9 | **不给 `Execute` 的前三个基础设施出口填 `Facts`**（`executor.go:134/139/143`） | 它们的语义既不是 apply 也不是 measure。硬塞第三态只有两条路：① 让 `Stage=dispatch` 走 `ClassifyApplySkip` —— 那会让 `SkipRecord.Stage` 记成 apply，**报告上写一个错的阶段**；② 在传输层判 `ENVIRONMENT_NOT_READY` —— 那是**在搬运层做分类**，且要改 `ClassifyMeasureSkip` 的映射（与本表第 3 条冲突）。两条都违反「认不出就说认不出」（`skip_cause.go` 设计原则 3），所以**零值 + 注释钉边界**，行为与今天完全一致 |
| 10 | **不改 `RollbackStatus` 那四个已有 wire key 的名字** | 见 §8.3：改 `Attempted`→`attempted` 会让旧控制面读不到它 ⇒ 判成「没尝试回滚」⇒ 隔离门禁静默失效 |

---

## 8. 风险与回归

### 8.1 最大风险：造出一个「永远是零值的协议字段」

**这是本项唯一的致命失败模式**：加 `Facts` 但不修 P1（`executor.go:192`）与 P2（`agent.go:139`），
字段就永远空 ⇒ 报告上永远「未归因」⇒ 看起来像「远端就是不支持归因」，而不是「我们没接上」。

三道防线：

1. **端到端契约测试**（唯一有效的证据）：一个测试 worker（`Executor` 注入一个「apply 必失败且带 `Cause`」的假适配器）+ 真 HTTP handler + 真 Dispatcher，断言控制面拿到的 `*RemoteFailure` 的 `SkipCause()` 等于适配器给的那个码。**只测 worker 侧或只测控制面都不行** —— 拍平发生在两者之间。
2. **静态守卫**：`Execute` 里禁止把带码的结果用 `%s` 拍平。做法是让「拍平」不可能被写出来：`applyFailureReason` 改为返回 `(text string, facts FailureFacts)`，`Execute` 直接填 `out.Failure`，不经过任何 `fmt.Errorf`。
3. **零值等价性测试**：构造一份「旧 worker 报告」（只填 `Error`、`Facts` 零值），断言控制面得到的 `SkipCause` 与今天一致（`Unclassified` / 无 `SkipCauser`）。这条钉住 §4.1 的硬约束。

### 8.2 会红的测试（预期内）

| 文件 | 今天断言 | 之后 | 为什么可接受 |
|---|---|---|---|
| `dispatch_integration_test.go`、`rollback_propagation_test.go` | `DispatchAndWait` 返回的 error 文案 | 文案**一字不变**（`"远端执行失败: "` 前缀保留），但**类型变了**（`*worker.RemoteFailure`） | 若有用例 `errors.Is/As` 到底层 `fmt.wrapError`，需改为断言 `*RemoteFailure`。已逐个核对：这些用例断言的是文案与 `Rollback` 字段，不涉及错误类型 |
| `job.go` 的 JSON round-trip（若有） | `ResultReport` 字段集 | 多一个 `facts` 键 | 纯增量 |

### 8.3 ★ 已证实：回滚失败时**整份 ResultReport 被 400 拒收**（不只是丢一个字段）

初稿把这里写成「风险，未验证」。实施方用真实类型实跑，结论比推断更严重，且已定性为**独立 P0**：

```
worker 侧：RollbackStatus{Attempted:true, Verdict:"FAILED_DIRTY", Err: errors.New("restore failed: disk full")}
wire    ："rollback":{"Attempted":true,...,"Err":{}}          ← Err 编成 {}
控制面  ：bindJSON(&rep) 失败
          json: cannot unmarshal object into Go struct field RollbackStatus.rollback.Err of type error
        ⇒ controlplane/worker_handler.go:170 返回 400
        ⇒ **整份 ResultReport 被丢掉**：指标 + 回滚事实 + Verdict 一起没了
```

⇒ 触发链是 `executor.go:235` `st.Err = rerr`（**回滚函数报错时必然非 nil**）⇒ 也就是
**在最需要这份事实的那一秒，报告送不进来**。N41/N32 关心的正是这个场景。

**根因**：`RollbackStatus` 的 5 个字段全无 json tag（`executor.go:34-59`），外层 `json:"rollback"`
有 tag、内层全是 Go 字段名，**所以更隐蔽**；而 `Err error` 根本不能上协议。对照：`ResultReport`
（`job.go:74-93`）每个字段都有 tag —— 孤例只有这一个结构。

**裁决（修在 N36 内，但作为独立可验证的第一步 T00）：**

| 动作 | 细节 |
|---|---|
| `Err error` → `ErrText string`，tag `json:"ErrText,omitempty"`（实施方改用 omitempty：空原因不占位，缺失 key 反解仍是 `""`，兼容性无差别） | 消费点只有两处：`executor.go:235`（赋值）、`dispatcher.go:270-275` `rollbackReason`（读取）。`st.Err != nil` → `st.ErrText != ""` |
| **`Attempted` / `Succeeded` / `Verified` / `Verdict` 的 wire key 一个字不改** | 显式写成 `json:"Attempted"` 等，把「协议 key 就是这个名字」钉成代码。⚠️ 绝不能顺手改成 `attempted`：旧控制面会读不到 `Attempted` ⇒ 判成「没尝试回滚」⇒ **隔离门禁静默失效**（`dispatcher.go:205` 的 `Attempted && !Succeeded`） |
| 为什么这一改同时修好两个方向 | 旧 worker 发 `Err:{}` ⇒ 新控制面无此字段 ⇒ 忽略；新 worker 发 `ErrText` ⇒ 旧控制面 `Err` 得零值 ⇒ 不报错。**双向都不再 400** |

**必须有的验证**（这条不能只靠读代码）：
1. `ResultReport` 的 round-trip：`ErrText` 非空 → marshal → unmarshal → 值相等（钉住「协议层不出现 error 类型」）；
2. 端到端：回滚失败的 worker 报告经真 `bindJSON` 能被 `Complete` 接收，且 `job.Status=FAILED`、`Rollback.Verdict` 保留；
3. 回归：`Attempted` 等四个 key 的 JSON 名字逐字不变（防「看起来是重构」的破坏）。

**实施方已落地的对应用例**（本项验收以此为准）：`TestRollbackWireKeysAreFrozen`（MN10：把 `Attempted`
改小写 ⇒ 红）、`TestOldWorkerFactsZeroKeepsTodaysBehaviour`（`Facts` 零值 ⇒ **两个**分类器都给
`Unclassified`）、`TestInfraFailureExitsCarryNoFacts`（三个基础设施出口 ⇒ `Facts` 零值 + `Unclassified`；
MN11 给它塞 `Stage=apply` ⇒ 红）、`TestRemoteFailureDoesNotShadowWarmupKind`（MN1：无条件实现
`SkipCauser` ⇒ `ClassifyApplySkip` 与 `ClassifyMeasureSkip` 两侧同时红）。

> 这条同时印证了初稿的判断但加强了它：**协议层不出现 `error` 类型**不是洁癖，是这个 bug 的直接根因。

### 8.4 一条**不要照抄先例**的地方（保留原始论证）

`RollbackStatus` 的字段没有 json tag（`executor.go:34-59`），因此：

- JSON key 是 Go 字段名（`Attempted` / `Succeeded` / `Verified` / `Verdict` / `Err`）——
  **协议事实上依赖 Go 标识符**，重命名字段就是破坏协议（而看起来只是重构）；
- `Err error` 上协议：按 `encoding/json` 规则，`errors.errorString` / `*fmt.wrapError` 只有
  非导出字段 ⇒ 编成 `{}`；反解回 `error` 接口会失败。**只有回滚真失败时才会踩到**（`Err != nil`），
  也就是最需要这个事实的时候。

⇒ 本设计：**所有协议字段显式 `json:"..."`；协议层不出现 `error` 类型**（用 `string` + `bool`）。
（本节结论可在实施时用一条 round-trip 测试钉住；我当前沙箱没有 `go` 工具链，未做编译验证，**这不算已验证**。）

### 8.5 其它风险

| 风险 | 缓解 |
|---|---|
| worker 填 `Facts` 时顺手做了分类（例如把 `InsufficientWindows` 直接映射成码） | `Facts` 只承载**生产者已有的原始事实**（适配器码 / 预热类别 / 哨兵命中）。分类仍然只在 `Classify*Skip` 一处 |
| 未知码被原样塞进报告 | §4.3 的 `Known()` 校验 |
| `Stage` 猜错导致分类器选错 | 未知一律 measure（今天的行为）；且 `Stage` 由 `Execute` 的**两个失败出口**直接给出，不做推断 |

---

## 9. 任务分解（依赖序）

| ID | 任务 | 文件 | 依赖 |
|---|---|---|---|
| **T00** | ★ **协议损坏修复**（独立可验证的第一步）：`RollbackStatus.Err error` → `ErrText string` + 四个 key 显式 tag + round-trip 与端到端测试 | `worker/executor.go`、`worker/dispatcher.go`、`worker/job.go`、`worker/result_report_roundtrip_test.go`(新) | — |
| **T01** | 协议载体与类型（`FailureStage`/`FailureFacts`/`RemoteFailure`/条件实现 + 编译期断言 + 单测） | `worker/job.go`、`worker/dispatcher.go`、`worker/remote_failure.go`(新)、`worker/remote_failure_test.go`(新) | — |
| **T02** | worker 侧填充（**两个**失败出口填 `Facts`：`executor.go:192`/`:207`；`ExecuteResult.Failure`；`buildResultReport` 搬字段；三个基础设施出口只写注释） | `worker/executor.go`、`worker/agent.go`、`worker/executor_test.go` | T01 |
| **T03** | 控制面接线（`Job.Facts` 承载 + `DispatchAndWait` 返回 `*RemoteFailure` + `Stage` 路由到正确分类器） | `worker/dispatcher.go`、`agent/serve_eval.go`、`optimizer/engine.go`（若需）、`controlplane/runner.go` | T02 |
| **T04** | 端到端契约测试 + 零值等价性测试 + 全量回归 | `worker/dispatch_integration_test.go`、`worker/remote_facts_e2e_test.go`(新)、`agent/*_test.go`、`optimizer/skip_classify_test.go` | T03 |

**验收线**：① 回滚失败的报告能被控制面**完整接收**（不再 400）；② 一个远端 panic 候选，在报告里出现 `CANDIDATE_DEFECT`（而不是 `UNCLASSIFIED`）；
一个远端 apply 参数被拒的候选，出现 `CANDIDATE_PARAM_REJECTED` 或对账码（而不是 `UNCLASSIFIED`）；
**旧 worker（`Facts` 零值）的结论与今天逐字一致**。

---

## 10. 与已落地改动的关系

| 项 | 关系 |
|---|---|
| N45（`SkipCause` 12 码） | N36 是它的**传输层**。码本身不动 |
| N46 / N47（参数校验、`(StatusFailed, nil)`） | P1 这一级丢的正是 N46 的码；N47 修了「看不见失败」，N36 修「看得见但传不出去」 |
| N45-g 下游（`TARGET_REJECTED_VALUE`） | 同属 P1 丢失范围，N36 之后远端可见 |
| N45-d（参数对账码 + 静态告警） | `Cause` 走 `Facts.Cause`、告警走 `Facts.Warnings`；findings 不上协议（§2.3） |
| N36-b（登记） | agent 跳过 vs engine 回退进程内的既存分歧（§7-5） |

配套图：
- 类图 `docs/design/n36-cross-process-facts-class.mermaid`
- 时序图 `docs/design/n36-cross-process-facts-sequence.mermaid`

---

## 11. 修订记录（本文被真机/实测推翻过的判断）

本文是实施的唯一依据，所以**每一次推翻都留痕**——留着原判断会变成下一个人的规格。

| 版本 | 原判断（错） | 实测结论 | 谁发现 |
|---|---|---|---|
| v2 | 拍平点 P1 在 `executor.go:211` | 实际 **192**；且 `Execute` 共 **5 个**失败出口（134/139/143/192/207） | 实施方复核 |
| v2 | 遮蔽陷阱只影响 `ClassifyMeasureSkip` | **两个**分类器都受影响（`ClassifyApplySkip` 同样是「码 → 预热 → 未知」） | 实施方复核 |
| v2 | `RollbackStatus.Err` 上协议只是「字段失真」 | **整份 ResultReport 被 400 拒收**（回滚真失败时），见 §8.3 | 实施方实跑 |
| v4 | 只写「`InsufficientWindows` 必须单列 bool」，未指定消费者 | `Unwrap` 恒 nil ⇒ `errors.Is` 永远 false ⇒ 远端窗口不足落 Unclassified、进程内落 SAMPLE_INSUFFICIENT。修法是实现**枚举式** `Is`（§6.4a） | 实施方复核 |
| v5 | `Warnings` 列进 `FailureFacts` | **两端都是死的**：生产端只存在于成功结果上、消费端 `FailureWarnings()` 零调用、且成功路径不填 `Facts`。删除。★ 进一步复核发现**通道也不需要**（控制面在分发前已本地 apply 并 emit，§2.4）⇒ N36-c 结案为「不需要」，并写死复活条件 | 架构师自查 + team-lead 质疑 |
| v3 | 定义了 `FailureStageDispatch` 并给它一条 case | 与 §7-9 矛盾 ⇒ 无生产者的常量 + 不可达 case；且 `SkipStage` 无该取值 ⇒ **删除**（§3 注释、§6.4） | 实施方复核 |

**当前状态**：`FailureStage` 只有 `""` / `apply` / `measure` 三格；`Execute` 的
134/139/143 三个出口填零值（有测试钉住，防「顺手补全」）。
