# ④ 阶段遗留项追踪表

> **这个文件存在的唯一目的：防止「记了但没做」。**
>
> 每份阶段报告都会标注「转入后续 XX」的项。如果只写在报告里，
> 下次开发时很容易忘。本表是**唯一权威清单**：开新 PR 前先看它，
> 关单时必须更新状态。
>
> 规则：
> 1. 每份报告写完后，把新增的遗留项**追加**到本表
> 2. 每完成一项，状态改为 ✅ 并注明在哪个 PR 里解决
> 3. **不允许静默删除**——决定不做时必须写「放弃 + 理由」
> 4. 每次阶段报告必须附一份本表的当前状态
>
> **关闭条件（codex 评审要求，2026-12-05 加）**：一项只能在本表
> 「关闭证据」栏填写了**可验证的证据**（PR 号 + 测试名，或明确的决定理由）
> 之后才能标 ✅。状态字段本身不构成完成承诺 —— 只有证据构成。
>
> **禁止事项**：不允许把一项标 ✅ 但不填证据；不允许把「已登记」
> 当成「已处理」。

## 状态取值

| 状态 | 含义 |
|---|---|
| ⏳ | 已登记，未开始 |
| 🔄 | 正在当前 PR 处理 |
| ✅ | 已解决（注明 PR 号） |
| ❌ | 决定不做（必须写理由） |

---

## 关闭证据索引（每一项 ✅ 都必须在这里有对应条目）

| 项 | 证据 |
|---|---|
| B1 节点回跳 | PR #95；`TestPipelineFollowsJump` / `TestPipelineJumpExhaustedStops` / `TestTransitionValidate` |
| B6 资源事实来源 | PR #95；`TestUnobservedBlockedByDefault` / `TestObservedEmptyIsBlockedNotUnobserved` |
| F13 `any` 接口 | PR #95；编译期约束（签名改 `ConfigApplier`） |
| ✅1 关键词分类 | PR #91；`TestStructuredCodeIgnoresWording` / `TestStructuredCodeBeatsKeyword` |
| ✅2 结构化错误契约 | PR #91；`TestAllFailureCodesMapped` |
| ✅4 编排器实现 | PR #93；`TestPipelineRunsNodesInOrder` / `TestPipelineStopsAtFailure` |
| ✅5 panic 清理 | PR #93；`TestPipelineCleansUpOnHandlerPanic` |
| ✅6 指标逐样本检查 | PR #93；`TestCollectMetricsRejectsPartialRounds` |
| ✅7 清理超时 | PR #93；`TestCleanupContextHasTimeout` |
| ✅8 降级剔除策略 | PR #94；`TestDegradedSamplesExcludedFromPrimaryStats` |
| ✅9 指纹四级证据 | PR #94；`TestCorrectnessDetectsChecksumDifference` |
| ✅10 WarmupScope | PR #94；`TestScopeFirstRoundOnlyMarksFirstSample` |
| ✅11 PrepareSamplesForStats | PR #94；`TestPrepareSamplesMarksAndSelectsTogether` |
| ✅12 InstabilityObserved | PR #94；`TestFailurePreservesInstabilityInfo` |
| ✅13 RollbackNoopDeclarer | PR #88；`TestRollbackWithoutVerifyIsNotEvaluable` |
| ✅14 StageDeps 一级拆分 | PR #94；编译期（6 个子结构） |
| B2 apply/rollback 所有权 | PR #97；`TestNode7DelegatesApplyToExecutionLayer` / `TestNode7SelfAppliesWhenDeclared` / `TestNode7RejectsUnknownApplyOwner` / `TestNode7SkipsBeforeOwnerCheck` |
| B5 Run 丢弃回滚事实 | PR #97；`TestBuildResultReportCarriesRollback` / `TestDispatcherMarksJobFailedOnRollbackFailure` / `TestDispatcherKeepsSucceededWhenRollbackSucceeds` / `TestDispatcherKeepsSucceededWhenNoRollbackNeeded` |
| N15 部分（17/20/21） | PR #98；`TestNode17AggregatesNodeFacts` / `TestNode20DoesNotExecuteCleanup` / `TestNode21ReadsRollbackReport` |
| N16 覆盖测试双向对账 | PR #98；`TestUnimplementedNodesAreBlocked`（变异 G1/G2 均检出） |
| N15 部分（1/3/18） | PR #99；`TestNode1RejectsHardConstraintViolation` / `TestNode3BlocksOnMissingCapability` / `TestNode18CreatesRetryIdentity` |
| N15 部分（4/19/22/23） | PR #100；`TestNode4DeclaresDelegationNotVerification` / `TestNode19AbandonsWhenRetryNotAllowed` / `TestNode22PersistsEvidenceAndIsReadableBack` / `TestNode23SubmitsRoundAndIsReadableBack` |
| F9（仅函数层） | PR #101；`TestProjectExperimentStatusCoversAllEighteen` / `TestRollbackFailedNeverProjectsToSucceeded` / `TestSucceededRequiresAllFacts`。**注意：函数无生产调用，接线未完成** |
| N10 JumpBudget 入上下文 | PR #102；`TestJumpBudgetSurvivesAcrossPipelineRuns` / `TestPipelineUsesContextBudget` |
| N2 回跳产物复用 | PR #103；`TestJumpToWorkloadRerunsOnlySamplingNodes` / `TestResetFromToSnapshotInvalidatesDownstream`（**结论为「不存在该问题」**，附核实理由） |
| N18 投影接线 | PR #104；`TestServiceProjectsStageStatus`（执行面只报 ④ 状态，断言服务层投影出 FAILED + 原因码） |
| 失败态原因码 | PR #104；`TestFailedStatusesCarryReason` / `TestNonFailureStatusesHaveNoReason` |
| N17 回滚事实落库 | PR #105；`TestDispatcherCompletePersistsRollback` / `TestNoRollbackCapabilityDoesNotRequireIsolation` / `TestSaveExecutionJobIsIdempotentUpsert` |
| N17 补：重排与隔离门禁 | PR #106；`TestRequeueExpiredJobRecordsUnknownOutcome` / `TestPersistUnknownOutcomeRespectsExistingRecord` / `TestClaimRefusesQuarantinedWorker` |
| N21 生产派发实现 | PR #109；`TestEndToEndRequestToProjectedState` / `TestDispatchTranslatesRequestToJobSpec` / `TestContextCancelVsExecutionFailure` |
| N22 状态机接线 | PR #110；`TestPipelineAdvancesStatusPerNode` / `TestAdvancerFailureStopsPipeline` / `TestStatusForNodeCoversAllNodes` |
| N24 JobSpecSource 实现 | PR #113；`TestBuildJobSpecFromRegistry` / `TestBuildJobSpecKeepsCommandForBinaryProgram` / `TestBuildJobSpecRelocatesCommandForSourceProgram` |
| L3 端到端真实程序 | PR #114；`TestEndToEndRealProgramWithRealAdapter`（真实 go-demo 产出 4 指标 × 3 轮） |
| N26 ③走④装配 | PR #118；`TestRemoteJobSpecMatchesLegacyComposition`（差分等价 18 组合）/ `TestBuildJobSpecForRun*` |
| N25 无回滚能力语义 | PR #114；`TestFactsDistinguishNoCapabilityFromNotExecuted`（4 个子用例） |

## 一、阻断级（不解决不能 ACCEPTED）

| # | 项 | 来源 | 目标 | 状态 |
|---|---|---|---|---|
| B1 | **编排器不支持节点回跳**（节点 16 补采样 → 节点 11） | 报告 03 §6.3 | ④-5d | ✅ ④-5d（PR #95）`Transition` + `JumpBudget` |
| B2 | **apply/rollback 双层所有权**（节点 7 与 `worker.Execute` 都会 apply+rollback） | 报告 03 §6.3 | ④-7 | ✅ ④-7（PR #97）`ApplyOwner` 显式声明，零值判 BLOCKED |
| B3 | **`output_hash` 至今无任何 Adapter 使用**（四级证据最高级是空的） | 报告 04 §6.3 | ④-10 | ✅ PR #126；15 个 Adapter 全部产出 `output_hash`（string），`TestEveryAdapterEmitsOutputHash` 护栏 |
| B4 | **`checksum` 是否真能反映业务输出一致，未经证实** | 报告 04 §6.3 | ④-10 | ✅ PR #126；四维对照实验（基线/无关改动/配置变化/业务改动）用真实 go-demo 编译验证 |
| B5 | **`Run` 仍可被评价链路误用** | 报告 02 §6.3 | ④-7 | ✅ ④-7（PR #97）`ResultReport.Rollback` + agent 改 `Execute` + 回滚失败改判 FAILED |
| B6 | **节点 13/15 的资源事实来源未定**（codex E1：应执行期采集，非 Discovery） | 报告 04 §5.4 | ④-5d | ✅ ④-5d（PR #95）`DependencyObserver` + 执行期对账 |

## 二、功能缺口（影响能力完整性）

| # | 项 | 来源 | 目标 | 状态 |
|---|---|---|---|---|
| F1 | 部署阶段 `CandidateProblem` 强制降级过宽 | 报告 02 §5.4 | ④-10 | ✅ PR #128；按证据强度分流（CodedError 不降级，弱证据仍保守降级） |
| F2 | 7 次 `ValidateCorrectness` 成本未评估 | 报告 04 §5.4 | ④-5d | ✅ **关闭为「前提不成立，按条件重开」（PR #188）**。核实：「7 次」来自 `controlplane.ValidateCorrectnessRuns`（5 次一致性 + 前后各 1 次），属 ④ 的 23 节点流水线（N32 已判定非执行路径）；**活跃路径 `Engine.RunBenchmark` 只调 2 次**（前置 + 后置）。而这 2 次之间隔着整段压测 ——「跑负载把程序跑坏了」正是后置检查要发现的，复用前置输出等于跳过它。⇒ 今天**没有可复用的对象**。重开条件机检：`TestRunBenchmarkCallsCorrectnessExactlyTwice`（出现第 3 次即红，强制回答「额外检查能发现什么前置/后置发现不了的」）+ `TestCorrectnessRunsIsNotOnActivePath`。变异 M35 检出 |

| F3 | `SamplingDeps` 仍过载 | 报告 04 §5.4 | ④-6 | ✅ PR #96；拆成 Sampling/Reconcile/Verify（15→18 但每组 ≤8） |
| F4 | `SampleSelection` 尚未落库（codex E2：应作为不可变证据） | 报告 04 §5.4 | ④-6 | ✅ **关闭为「前提不成立，按条件重开」（PR #186）**，不是「已落库」。核实结论：`SampleSelection` 的唯一生产者是 `SelectSamplesForStats`/`PrepareSamplesForStats`，唯一生产调用方是 ④ 的 23 节点采样节点（**N32 已判定非执行路径**）；**活跃路径 `benchmark.Engine` 完全不剔除样本**（所有轮次全进统计，不产出任何 `SampleSelection`）—— 所以「把它落库」今天等于给一张没人产生的表建 schema。**重开条件**（已写成机检）：`TestActivePathDoesNotExcludeSamples` 一旦红（活路径开始剔样本），就必须在同一改动里补落库出口，否则「剔了哪几个、为什么剔」只存在于内存。另 `TestSampleSelectionIsProducedOnlyByPipeline` 用生产者白名单钉住范围。变异 M32 检出 |

| F5 | 节点 9 `check_ready` 契约应改名为「readiness result projection」 | 报告 03 §5.4 | ④-6（需与设计文档同步） | ✅ **PR #184**；`NodeCheckReady` → **`NodeProjectReadiness`**（`nodeCheckReady` → `nodeProjectReadiness`，全仓 6 文件 8 处引用）。**机器码 `"check_ready"` 保持不变** —— 它出现在已落库报告与事件流里，改码会让历史工件对不上；本项的目的只是让读代码的人不被误导。契约注释写明「`DeployAndWait` 在 LONG_RUNNING 轮询里已完成探测，本节点只读 `DeployOutput.Ready` 并映射」。机检：`TestReadinessNodeIsProjectionNotProbe`（四种输入）+ `TestReadinessNodeHasNoProbeCapability`（函数体里不许出现 `HealthCheck(`/`StartServe(`/`time.Sleep(`/`time.After(`；对照断言必须真的读 `Deploy.Ready`，防御对空函数成立）。变异 M29 检出 |

| F6 | 阶段 adapter switch 拆分 | 报告 03 §5.4 | ④-6 | ✅ PR #96；557 行拆成 4 个文件（78~188 行） |
| F7 | 统一 artifact manifest（快照/产物/部署/清理共用） | 报告 02 §5.4 | ④-7 | ⏳ **需设计决断，不在本轮收口范围**。核实：四类制品今天各有记录点（`registerArtifacts` 扫目录 + `BuildArtifact` 带 sha256；快照在 `config_snapshot.go`；部署在 `DeployOutput`；清理走 `CleanupRegistrar`），**统一 manifest 是接口重构**（要同时改四处的生成方与全部消费方），与「单点修补」不同量级。前置条件：先定 manifest 的**权威字段集**（哪些是必须项，哪些按能力可选），否则会造出一个四类都不完全满足的超集。不建议在无设计文档时开工 |

| F8 | `ExecuteBuild` 的制品来源与可执行入口 | 报告 02 §5.4 | ④-10 | ✅ PR #125；`BuildSpec.ExecutablePath` + `Result.Data["executable"]` + `ResolveExecutable`（禁猜，必有来源）；最小复现证明旧规则会静默跑旧产物 |
| F9 | 三套状态投影真正接线 | 报告 02 §5.4 | ④-7h | ✅ PR #101（函数）+ #104（`GetResult` 走投影）+ #111（`BeginAttempt` 装推进器） |
| F10 | 预算、隔离实例、清理失败后的恢复与人工介入 | 报告 02 §5.4 | ④-7 | ⏳ **需产品决策，不在本轮收口范围**。核实：三项中「预算」已在 `agent/budget_gate.go`（P2-5 已闭环）；「隔离实例」已由 N17/N20（`ListJobsRequiringIsolation` + `Claim` 门禁）+ N39（回滚结论可评价）覆盖到「识别与阻断」；**缺的是「人工介入」**——即隔离后怎么解除、由谁解除、解除前要看到什么证据。这需要产品侧定义处置流程（谁能解isolate、解除要不要留审计），不是代码层的技术选择。**已有能力已核实**：`RollbackVerdict.Eligible()` / `RequiresIsolation` / `Claim` 拒绝隔离 Worker 均可用 |

| F11 | 23 节点未实现 | 报告 04 §4.4 | ④-6 / ④-7 | ✅ PR #96–#100；23 节点全部实现（`TestUnimplementedNodesAreBlocked` 双向对账） |
| F12 | `WarmupScope` 判定靠关键词（与 ④-3 同源问题） | 报告 02 §5.4 | ④-10 | ✅ PR #128；改用结构化 `FailureStage`，`Reason` 不再参与判定 |

## 三、已解决（保留记录，防止回退）

| # | 项 | 来源 | 解决于 |
|---|---|---|---|
| ✅1 | 失败分类依赖关键词 | 报告 01 §6.3 | ✅ ④-5a（PR #91）加了 `FailureCode` / `CodedError` / `ClassifyFailure` |
| ✅2 | 结构化错误契约缺失 | 报告 01 §6.3 | ✅ ④-5a（PR #91） |
| ✅3 | 制品 manifest 未统一 | 报告 01 §6.3 | ✅ ③-4b`ARTIFACT` 已登记制品清单（部分）；完整 manifest 见 F7 |
| ✅4 | 编排器只有契约没有实现 | 报告 02 §6.3 | ✅ ④-5b（PR #93） |
| ✅5 | panic 时清理不执行 | 报告 03 §5.4 | ✅ ④-5b 修正（PR #93） |
| ✅6 | 指标只检查第 1 个样本 | 报告 03 §5.4 | ✅ ④-5b 修正（PR #93） |
| ✅7 | 清理上下文无超时 | 报告 03 §5.4 | ✅ ④-5b 修正（PR #93） |
| ✅8 | 预热降级只有标记、无剔除策略 | 报告 03 §5.4 | ✅ ④-5c（PR #94） |
| ✅9 | 正确性指纹只认 `output_hash`（真实路径失效） | 报告 04 §5.4 | ✅ ④-5c 修正（PR #94） |
| ✅10 | 预热降级全量标记（粒度粗） | 报告 04 §5.4 | ✅ ④-5c 修正（PR #94） |
| ✅11 | 标记与选择分离的 API 风险 | 报告 04 §5.4 | ✅ ④-5c 修正（PR #94） |
| ✅12 | `StableChecked=false` 丢失不稳定信息 | 报告 04 §5.4 | ✅ ④-5c 修正（PR #94） |
| ✅13 | `ApplyRunRollback` 的 `any` 接口过宽 | 报告 01 §5.4 | ✅ ④-4c 加了 `RollbackNoopDeclarer`；最小接口组合见 F13 |
| ✅14 | `StageDeps` 超过 15 个字段接近失控 | 报告 03 §5.4 | ✅ ④-5c 一级拆分（PR #94）；二次拆分见 F3 |

## 三-b、④-5d 评审新增（codex 第五轮）

| # | 项 | 来源 | 目标 | 状态 |
|---|---|---|---|---|
| N1 | **`NewStageHandler` 未接入 `TransitionHandler`** | codex R5 G2 | ④-6 | ✅ PR #96；`TestStageTransitionHandlerDrivesJump` |
| N2 | **回跳产物复用策略缺失** | codex R5 A2 | ④-7g | ✅ PR #103；**核实为不成立** — 唯一回跳 16→11，可复用节点(2/4/5/6/7/8)序号均 < 11，resetFrom 本就不重置它们。改为锁定语义的测试 `TestJumpToWorkloadRerunsOnlySamplingNodes` |
| N3 | **`asRetryRequired` 不支持错误链** | codex R5 A5 | — | ✅ PR #95；`TestAsRetryRequiredFollowsErrorChain` |
| N4 | **Adapter 未实现 `DependencyObserver`** —— 真实带依赖实验会 UNOBSERVED/BLOCKED | codex R5 B1 | ④-10 | ✅ PR #127；接口下沉 `adapter` + **10 个 Adapter 全实现**（starrocks/pulsar 真探测） |
| N5 | **漂移机器码未投影到最终结论** | codex R5 B2 | — | ✅ PR #95；`TestSuccessCodeRecordedAsQualification` |
| N6 | **BLOCKED 时 VersionDrift 未持久化** | codex R5 B3 | ④-6（证据落库） | ✅ **关闭为「前提不成立，按条件重开」（PR #187）**。核实：`VersionDrift` 只在 `ReconcileDependencies` 里由 `in.ExpectedVersions[id] != f.Version` 产生，而 **`ExpectedVersions` 全仓无任何生产赋值点**（`manifest.go:194` 已记录「生产恒为空，VersionDrift 只能由测试构造覆盖」；p13 决策文档 §3.1 已改：能力级 Adapter 无从知道用户集群版本，所以连字段都不留）。⇒「BLOCKED 时没持久化 VersionDrift」今天既不会发生也无法验证。**重开条件机检**：`TestExpectedVersionsHasNoProducer`（新增赋值点即红，强制回答「drift 落哪、报告怎么区分版本不符与缺失」）+ `TestVersionDriftIsNotPersisted`（`ExecutionJob` 出现该字段即红）。变异 M33/M34 检出；**M33 首轮漏抓**（允许清单按文件放行 ⇒ 文件内伪造值被放过），已改为按行形态判定「只许原样转抄 `<x>.ExpectedVersions`」 |

| N7 | **`WorkPointEvaluator` 单维限制** | codex R5 | ④-10 | ✅ PR #128；**实测是 nil panic（比单维严重得多）**：生产从未注入 + `carried==nil` 第二条崩路，均已修 + 输入矩阵护栏 |
| N8 | **`liveFactsHash` 重复 ID 不稳定** | codex R5 B4 | ④-10 | ✅ PR #127；排序改为全字段，指纹只由事实集合决定 |
| N9 | **补采样 Samples 累积/去重语义缺失** | codex R5 A3 | — | ✅ PR #95；`SampleBatchSet` + 4 个测试 |
| N10 | **`JumpBudget` 应放进 `AttemptContext`** | codex R5 A4 | ④-7f | ✅ PR #102；`AttemptContext.JumpBudget()` + 管线 nil 时用上下文预算 |

## 三-c、④-6 新增

| # | 项 | 来源 | 目标 | 状态 |
|---|---|---|---|---|
| N11 | **节点 12 判 FAILED 导致走不到节点 16** —— 补采样能力结构上无法触发 | ④-6 实测 | ④-6 | ✅ PR #96；`TestStageTransitionHandlerDrivesJump` |

## 三-d、④-7 新增（codex 第七轮评审 + 自查）

| # | 项 | 来源 | 目标 | 状态 |
|---|---|---|---|---|
| N12 | **`ConfigApplier` 是控制面自造的接口**（`RollbackConfiguration(ctx context.Context)`），真实适配器只实现 `RollbackConfig(ctx *adapter.Context)` ⇒ 生产路径上 `ApplyRunRollback` 拿不到任何真实适配器。15 个 rollback 测试全绿是因为**夹具实现了虚构签名**。 | ④-7 自查发现 | ④-7 | ✅ PR #97；`TestApplyRunRollbackAcceptsRealAdapter` / `TestConfigApplyAndRollbackMatchesRealAdapter` |
| N13 | **`F11` 的「7 个未实现节点」计数错误**，实际是 10 个：漏了 `cleanup_and_restore`（20）与 `verify_rollback`（21） | codex 第七轮评审 | ④-7 | ✅ 记录已更正（见本文件「F11 计数修正」段：13 覆盖 / 10 未覆盖，逐项列出 20/21）。本行状态此前漏回填，属「已登记未处理」的反面——**已处理但未回填**，同样会让下一轮读者误判 |
| N14 | **`adapter.Context` 不持有 `context.Context`**，取消语义无法传到适配器回调内部。当前 `ApplyRunRollback` 只能构造空 `adapter.Context`。若将来有适配器需按 ProgramID/WorkDir 定位快照，必须改签名显式传入。 | ④-7 自查发现 | ④-8（随 L3 真实程序验证评估） | ✅ **PR #183**；按原文要求**改签名显式传入**：`ApplyRunRollback(ctx, applier, target *adapter.Context, cfg)`；`RuntimeDeps.Target` 承载目标上下文；新增 `adapter.CloneContextForRollback`（拷标识 ProgramID/TaskID/ProgramVersion/WorkDir/EvalNetwork，**不拷** Configuration/Environment —— 回滚用适配器自己的快照，传旧配置只会诱使它当作「要恢复成的目标」）。同时修节点 7 的 apply 路径（原先也只带 Configuration，丢了 WorkDir/TaskID）。零值 nil ⇒ 退回旧行为且**诚实失败**（不拼假 WorkDir）。验收用一个「按 WorkDir 定位快照」的适配器：给目标 ⇒ 成功，不给 ⇒ 失败（对照组）。变异 M26/M27/M28 均检出 |
| N15 | **F11 剩余节点未实现** | ④-7b 后重算 | ④-7c/7d | ✅ ④-7c 完成 1/3/18（PR #99）；④-7d 完成 4/19/22/23（PR #100）。**23 节点全部实现** |
| N16 | **`TestUnimplementedNodesAreBlocked` 名单手写**，每实现一个节点都要记得删一行，删错了会静默少测 | ④-7b 自查发现 | ④-7b | ✅ PR #98；改为 `AllNodeCodes()` 反推 + 双向对账（G1/G2 变异均检出） |
| N17 | **`Job.Rollback` 只在 Dispatcher 内存**，进程重启后回滚失败事实丢失 | ④-7g 评审 | ④-7i | ✅ PR #105；`model.ExecutionJob` 落库 + `Complete` 接线 + `ListJobsRequiringIsolation` 查询出口 |
| N18 | **`ProjectExperimentStatus`/`ProjectWithFacts` 无任何生产调用** —— F9 只是孤立函数，未接线 | ④-7g 评审 | ④-7h | ✅ PR #104；`ExperimentResult.Stage/Facts` + `ExperimentService.GetResult` 走投影 |
| N19 | **回传前失效的回滚事实未落库**（Agent 崩溃/lease 过期发生在 Complete 之前）| codex 评审 | ④-7j | ✅ PR #106；`persistUnknownOutcomeLocked` 记 UNKNOWN_OUTCOME + 要求隔离 |
| N20 | **隔离清单不改变调度**（`ListJobsRequiringIsolation` 无生产消费方）| codex 评审 | ④-7j | ✅ PR #106；`Claim` 增加 `isQuarantined` 门禁 |
| N21 | **④ 的生产 `ExperimentDispatcher` 实现缺失** | codex 评审 | ④-7k | ✅ 代码存在 / ⚠️ 装配入口零调用（N32）；PR #109/#111；`WorkerExperimentDispatcher` + `ConnectProduction` 装配入口 + `JobSpecSource` 由调用方注入 | |
| N22 | **`experiment.CanTransition` 未接入生产状态推进** | codex 评审 | ④-7k | ✅ 代码存在 / ⚠️ 装配入口零调用（N32）；PR #110/#111；`StatusAdvancer` + 管线两处 + `BeginAttempt` 负责装齐 | |
| N23 | **`WorkerExperimentDispatcher` 丢弃 `BenchmarkResult`** | codex 评审 | ④-7l | ✅ PR #111；`recordSuccess` 自动回灌（含正确性事实） |
| N24 | **`JobSpecSource` 生产实现缺失** | ④-7k 反思 | ④-8 | ✅ 代码存在 / ⚠️ 装配入口零调用（N32）；PR #113；`RegistryJobSpecSource` 从程序注册表构造 JobSpec | |
| N25 | **无回滚能力被当成回滚失败** —— `FactsFromExecution` 从 `Attempted=false` 推断，导致所有纯参数化程序被判 FAILED/ROLLBACK_FAILED（真机端到端发现）| ④-8 实测 | ④-8 | ✅ PR #114；改 `FactsFromExecutionWithCapability` 显式声明能力 + 保守版不宣称已恢复 |
| N26 | **`RegistryJobSpecSource` 无生产装配** | codex 第三轮评审 | ④-9 | ✅ PR #118；③ 的 `remoteJobSpec` 已委托 `BuildJobSpecForRun`，JobSpec 构造收敛为一处 |
| N27 | **`internal/agent/agent.go` 有第三份 JobSpec 构造逻辑** | PR #118 发现 | ④-9 | ✅ PR #122；解析下沉 `internal/worker/adapter_identity.go`，三处共用 |
| N28 | **controlplane 测试库跨进程竞争** —— 两个 `go test` 进程同时打 `rsi_test_cp`，随机失败（既有缺陷）| PR #118 发现 | ④-9 | ✅ PR #118；`testmain_test.go` 用 PostgreSQL 咨询锁做跨进程互斥 |
| N29 | **`evolution_events_test.go:313` / `evolution_recovery_test.go:410` 各自 `Open(TestDSNDomain)` 只开不关**（2 个池，连另一个库 `rsi_test_domain`）| PR #118 发现 | 低优先 | ✅ **PR #183**；两处 `store.Open(store.TestDSNDomain)` 补 `closeTestDB(t, db)`（`t.Cleanup` 里 `sqlDB.Close()`）。**诚实说明**：行为测试无法证伪此修复 —— 删掉 close 后用例仍全绿（变异 M25 实测），所以另加结构守卫 `TestEveryTestDSNSOpenIsClosed`（每次 Open 后必须出现 close 调用），该守卫对 M25 检出。边界：挡不住「closeTestDB 被实现成空函数」，后者靠代码评审核 |
| N31 | **`WarmupOutput.FailureStage` 无生产者** —— `grep "func (.*) Warmup("` 全库非测试零命中，没有任何 Adapter 实现预热 ⇒ 结构化信号永远为空 ⇒ 范围恒 UNKNOWN ⇒ 降级时全部样本被排除（消耗 JumpBudget）| PR #128 发现 | ④-11 | ✅ **关闭为「无生产者是正确的」，不是「还没接」**（PR #181）。核实链：① 全仓 `func (.*) Warmup(` 生产实现数 **0**（三个实现者全在测试里）；② `Stage` 的唯一消费方是 `controlplane.warmupScopeOf` → `experiment.PrepareSamplesForStats`，属 ④ 的 23 节点流水线（N32 已判定非执行路径）；③ 活跃路径只经**错误码**处理预热失败（`optimizer.skipCauseOfWarmup`），从不读 `Stage`。**根因不可闭合**：`runWarmup` 失败后不再跑正式轮次 ⇒「首轮失败但后续恢复」在失败那一刻尚未产生，任何填充都只能是猜；猜成 `FIRST_ROUND` ⇒ 受污染样本进主统计（F12 原缺陷）。守卫生效：`n31_stage_has_no_producer_test.go`（生产侧无写入 + 活跃路径不读 + 死路径唯一消费方仍在）。**变异 M20 首轮漏抓，暴露守卫自身两个假绿**（不递归子包、判定条件过窄），已修 |

| N35 | **预热失败被静默忽略**（`benchmark.go:147` 的 `_, _ = a.Benchmark(actx)`）—— 程序根本起不来时，正式轮次照跑，报告看起来完全正常 | 设计共识 §1.2 已定未实现 | ④-11 | ✅ PR #130；新建 `internal/warmup` 分流（叶包，不反向依赖）|
| N37 | **回滚核验从未在生产执行** —— `RollbackTracker.Rollback` 只认「适配器报成功」；`VerifyRolledBack` 全库**零实现者**；`experiment_dispatcher_production.go:196` 的 `verified = Attempted && Succeeded` 是**假值**（把同一事实数了两遍），导致 `experiment_status_projection.go:141` 的 `case !f.RollbackVerified` **永远走不到** | N32 P0-2 | ④-11 | ✅ PR #131；核验下沉 `adapter.AssessRollback`（7 状态）+ rust 真核验 + `optimizer.Qualification` 资格载体 |
| N38 | **`RollbackNoopDeclarer` 仍无诚实生产实现者** —— php 的「回滚后即干净」**不可静态证明**（fpm serve 写 `.rsi/`、L3 写回源码）。声明它会让「未核验」这个事实消失 | PR #131 | ④-12 | ✅ **PR #179**；契约改名 `RollbackNoopDeclarer` → **`RollbackConfigNoopDeclarer`**、方法 → `RollbackConfigIsVerifiableNoop`，**范围写进类型名与文档**（只覆盖配置回滚；serve 临时文件与源码补丁明确不在范围内）。核验结论文案同步加两层限定（`TestVerifiedNoopReasonStatesItsScope`），对照组：真核验（VERIFIED）不许带免责限定。变异 M12 检出 |
| N39 | **`SuccessFacts` 是四个 bool，表达不了设计表行 2**（回滚失败但证明干净）—— 行 2 天然 `Succeeded=false` ⇒ 在 ④ 会被投影成 `FAILED/ROLLBACK_FAILED`，与「可进评价」相反 | PR #131 | ④-12 | ✅ **PR #182**；`SuccessFacts` 增加 `RollbackVerdict adapter.RollbackVerdict`（零值 = 未提供 ⇒ 退回旧两个 bool，历史工件行为不变）。判据收口到 `rollbackFailureCode`：**有 verdict 时以它为准**，`Eligible()` 直接放行 —— 于是表行 2（`FAILED_NO_STATE_CHANGE`：回滚失败但证明干净）终于可进有效评价。生产构造点 `FactsFromExecution*` 搬运 `worker.RollbackStatus.Verdict`（已存在的 7 状态机器码），**只在真的尝试过回滚时**搬（未尝试时凭空造 `VERIFIED_NOOP` 等于假装有人核验过）。变异 M21–M24 均检出 |

| N40 | **资格剥夺 ⇒ 改善率空 ⇒ 策略被判退化**（P0-2 遗留，非 P1-3 引入）| T04 清点 | ④-11 | ✅ PR #141（T06）；`Report.QualificationsDisqualified` + 回放两档（全剥夺 ⇒ `Skipped`，部分 ⇒ 照常判定 + `Notices`）；**但只让结论诚实，不解决根因** —— 见 N41 |
| N41 | **4 个 Adapter 有回滚能力但无核验** —— `csharp`/`php`/`starrocks`/`pulsar`，`VerifyRolledBack` 全库只有 `rustadapter/verify.go:65` 一个实现，`RollbackIsVerifiableNoop` **零实现**。后果：这 4 个程序的候选全部被剥夺资格 ⇒ 前沿与改善率恒为空；T06 之后回放「恒被 Skipped」⇒ 有效任务不足 ⇒ **策略永远不晋级** | T04 清点 / T06 | ④-11 | **✅ PR #146**；新增 3 个 `VerifyRolledBack`（csharp 读回 runtimeconfig.json / starrocks 读回 FE+BE / pulsar 读回 admin values）+ 1 个诚实的 `RollbackIsVerifiableNoop`（php，语义窄化为「本次**配置**回滚」）。实测四者 verdict 均 `Eligible()==true` |
| N42 | **快照读不到原值时仍继续应用配置，回滚目标变成空串** —— `pulsar/component.go:292` `_ = a.getJSON(...)`、`starrocks/starrocks.go:201` `if ...; ferr == nil` ⇒ 读失败或读不到该键时 `old` 记成 `""` ⇒ 回滚把参数设成空串（实测：`backlogQuotaDefaultLimitGB` 从 `10` 变 `""`）| N41 发现 | ④-12 | **✅ PR #147**；`adapter.ReadConfigSnapshot`（有限重试 3×100ms）+ `MissingSnapshotKeys`（comma-ok）；**一个键拿不到 ⇒ 整批不下发**（不采用「跳过该键、其余照改」—— 那会把候选悄悄削成没人提出过的配置）|
| N36 | **Worker 分布式路径把结构化错误拍平成字符串** —— `ResultReport.Error string` → `dispatcher.go:414` `fmt.Errorf`，`*warmup.BlockedError` 过不了这一跳 ⇒ 远端路径候选 panic 归因丢失（被记成 infra）| PR #130 发现 | ④-12 | ✅ PR #160/#161；`worker.FailureFacts`（`Stage`/`Cause`/`WarmupKind`/`InsufficientWindows`，显式 json tag，零值=旧 worker）+ `NewRemoteFailure` 条件实现 `SkipCauser`（避免遮蔽 `warmup.KindCandidateDefect`，见 N36 设计约束）+ `RemoteFailure.Is` 枚举式；`dispatcher.go:417` 不再 `fmt.Errorf` 拍平。**N36-a（P0）**：`RollbackStatus.Err error` → `ErrText string`，四个线上键 `Attempted/Succeeded/Verified/Verdict` 逐字冻结（小写会让隔离门禁静默失效）|
| N43 | **StarRocks BE 对未知 key 返回 `http=200` 但什么都不做**（实测：`/varz` 里该 key 出现 0 次）—— 改前「快照记空串 + POST 200 + apply SUCCESS」⇒ **参数根本没变而平台认为候选已生效** ⇒ 指标等于基线 ⇒ 优化器把这次测量当成「这个方向没用」⇒ **有数、有候选、有结论，全是假的** | N42 真机实测 | ④-12 | ✅ PR #147（缺原值拦截顺带堵死）；对照组：FE 返回 `ERROR 1064`、Pulsar 返回 `412`，都会失败 |
| N44 | **BE `/varz` 解析器丢弃空值参数** —— `kvLineRe` 用 `(\S+)` ⇒ `default_query_options=` 这类**空值行整行被丢**。实测本机 BE 有 **15 个**空值参数 ⇒ 这些参数永远读不到原值 ⇒ N42 之后候选想调它们会直接失败 | 我补对照用例时发现 | ④-12 | ✅ PR #147（改 `(\S*)`）；已配 `BELegitEmptyOriginalIsTrusted` 用例，变异可抓 |
| N45 | **测量前跳过与「参数写错」在报告上不可区分** —— `Report` 只有 `QualificationsDisqualified`（评价后），「测量前跳过」既无计数也无分类；`skipReason` 只以自由文本进事件。用户看到「预算 8 个只出现 5 个」，**不知道找谁修** | N42 发现 | ④-12 | **✅ PR #149**；`adapter.SkipCause` 8 类 + 零值未知（按「谁该修」切分，三个判据方法 default 一律收紧）+ `Report.Skips/SkipCounts/SkipsTotal`（`AttachSkips` 单入口）+ 两条执行体接线 + DTO/落库/回放 |
| N45-c | ✅ **全部跳过（非门禁）仍产出空报告** —— `len(evals)==0 && SkipsTotal>0` 时引擎照常返回「成功形状」的空报告。P1-3 §4.3.1 显式把这条划在范围外（它只覆盖「全阻断」）| N45 设计 | ④-12 | **✅ PR #167**；判据改为 `len(evals)==0`（**按结果不按机制**），排在依赖中止之后；engine 与 agent 两条执行体同一 helper、位置不同（agent 放轮循环后）；文案三段式（结论/原因分布/**处置按 `BlamesCandidate`/`Retriable` 三档生成**）。推翻 `engine.go` 旧注释的「不能用 len(evals)==0」——其真实关切是「**不许把 apply 失败冒充成依赖问题**」，已保留 |
| N45-d | **Adapter 声明 ↔ 集群实际参数集无对账能力** —— `SNAPSHOT_KEY_MISSING` 到底怪候选拼错、声明漏写、还是集群不支持，**仓库里没有信息可判**。当前保守记 `blames_candidate=false + needs_declaration_audit=true` | N45 设计 | ④-12 | **✅ PR #153**；`adapter/param_reconcile.go` 判据层（纯函数）+ 3 码（`PARAM_KEY_NOT_FOUND` / `PARAM_NOT_IN_CHANGEABLE_SET` / `PARAM_ACCEPTED_BUT_IGNORED`）+ `SNAPSHOT_KEY_MISSING` 收窄为「不可判」；FE/BE 两判、pulsar 一判；**`IsMutable` 经真机否证后只出静态参数告警**（不进码表）；剩余语言侧自报见 N45-j |
| N45-e | **源码候选在 解析/Patch/编译/跑测试 阶段失败时连跳过记录都没有** —— 与「未启用源码优化」共用同一 error 出口，且错误是 `fmt.Errorf` 拼的字符串（按文案归类就是关键词表） | N45 实施 | ④-12 | ✅ **PR #178**；两条前置条件均已具备（`Result.Cause` + `adapter.NewFailedResultWithCause` 已在 PR #148 引入，无需改跨进程协议）。做法：新增 `internal/agent/source_stage.go` —— **阶段名枚举**（8 个）× **唯一分类点** `ClassifySourceStageFailure`（构造点只声明「哪个阶段失败」，不写码，满足 `TestNoInlinedSkipCauseLiterals`）+ `sourceNotEnabledError` 区分「未启用」+ 分流纯函数 `routeSourceOutcome` 三分类（未启用 ⇒ **不记**；阶段失败 ⇒ 记；测量后失败 ⇒ **不记**，属 INVALID 一栏）。**8 个失败出口全部接线**：解析/工作树/编码 agent/生成 Patch ⇒ `ENVIRONMENT_NOT_READY`；改测试/应用 Patch/编译 ⇒ `CANDIDATE_DEFECT`；无热点 ⇒ 未归因（不知道是谁的事）。「正确性验证失败」**刻意不改**（测了，只是结论不是跳过）|

| N48 | **Pulsar `ValidateCorrectness` 每次调用永久泄漏一个订阅** —— 注释写「唯一订阅名，避免旧订阅累积」，而代码只建不删。实测本机攒到 **86 个**订阅 ⇒ broker 元数据扫描变慢 ⇒ 消费从秒级退化到 5 分钟超时 ⇒ 正确性检查**假失败**（看起来像环境问题） | 本轮跑全量测试发现 | ④-12 | ✅ PR #189；`defer` + **consume 返回后显式清理**（进程被 `-timeout` 杀掉时 defer 不执行）+ 容忍 412「有活跃消费者」这个正常竞态（只记日志，不把已成功的检查判失败）。守卫 `TestValidateCorrectnessCleansSubscription` / `TestSubscriptionNameIsUnique` / `TestDropSubscriptionToleratesActiveConsumer`；变异 M36/M37 检出 |
| F2 | 7 次 ValidateCorrectness 成本 | PR #188；结论为「前提不成立」（活路径只 2 次且不可复用）；`TestRunBenchmarkCallsCorrectnessExactlyTwice` / `TestCorrectnessRunsIsNotOnActivePath`；变异 M35 |
| N6 | BLOCKED 时 VersionDrift 落库 | PR #187；结论为「前提不成立」（无生产来源）；`TestExpectedVersionsHasNoProducer` / `TestVersionDriftIsNotPersisted`；变异 M33（修守卫后）/M34 |
| F4 | `SampleSelection` 落库 | PR #186；结论为「前提不成立」；`TestSampleSelectionIsProducedOnlyByPipeline` / `TestActivePathDoesNotExcludeSamples`；变异 M32 |
| L1 | `any` 弱化编译期约束 | PR #185；`TestNodeHandlerUsesArtifactNotAny` / `TestArtifactContractIsMinimal`；变异以「最小工程 + 守卫单独跑」验证判定能力 |
| F5 | 节点 9 契约改名 | PR #184；`TestReadinessNodeIsProjectionNotProbe` / `TestReadinessNodeHasNoProbeCapability`；变异 M29 |
| N14 | 目标上下文未传入回滚 | PR #183；`TestApplyRunRollbackSeesTargetContext` / `TestApplyRunRollbackNilTargetIsHonestFailure` / `TestApplyRunRollbackDoesNotMutateCallerContext` / `TestCloneContextForRollbackCopiesIdentityOnly`；变异 M26–M28 |
| N29 | 测试连接池泄漏 | PR #183；结构守卫 `TestEveryTestDSNSOpenIsClosed`（变异 M25 检出）；**行为测试无法证伪，已如实说明** |
| N13 | F11 计数错误 | 记录更正（本文件「F11 计数修正」段），本行状态漏回填 |
| N39 | 表行 2 无法表达 | PR #182；`TestRollbackFailedNoStateIsEligible` / `TestRollbackFailedUnknownIsFailure` / `TestEligibleVerdictsPass` / `TestZeroVerdictFallsBackToBools` / `TestFactsCarryWorkerVerdict`；变异 M21–M24 |
| N31 | 预热阶段信号无生产者 | PR #181；`TestWarmupFailureStageHasNoProducer` / `TestActivePathDoesNotReadWarmupStage` / `TestDeadPathIsTheOnlyConsumer`；结论为「零值是正确取值」（非「未完成」）；变异 M20（修守卫后检出） |
| N33 | ①-A 与 N32 同源 | PR #180；`TestIsolatedSymbolsHaveNoProductionCallers` / `TestIsolationTargetsAreWellDocumented` / `TestAccessPlanReportsWiredState` / `TestAccessPlanFieldIsNotSilentlyAllImplemented`；变异 M15–M19 |
| N38 | 声明契约语义窄化 | PR #179；`TestVerifiedNoopReasonStatesItsScope`（文案必须含「配置回滚」+「不含」；对照组 VERIFIED 不许带免责限定）；变异 M12 |
| N34 | 两个 Dispatcher 区分 | PR #179；`TestTwoDispatchersAreDistinct` / `TestBothDispatchersDeclareTheBoundary`；变异 M13/M14 |
| N45-e | 源码候选阶段失败进跳过 | PR #178；`TestRouteSourceOutcomeStageFailureIsRecorded`（8 阶段逐项）/ `TestRouteSourceOutcomeNotEnabledRecordsNothing` / `TestRouteSourceOutcomeMeasuredFailureIsNotSkip` / `TestClassifySourceStageFailurePinsEachStage` / `TestRouteSourceOutcomeAppendsToExistingSkips`。变异 M4–M11 均检出（M8 首轮漏抓，已补 PinsEachStage） |
| N45-k | js 注入覆盖 | PR #177；`TestCtxProbeKeysAreMachineVerified` / `TestProbeValuesActuallyTriggerInjection` / `TestCtxProbeControlsFail` / `TestMinifyRequiresBundle`（13/21→18/21，例外 8→3） |
| N45-j | ✅ **8 个 Adapter 的注入自报** —— `PARAM_ACCEPTED_BUT_IGNORED` 需要「声明说可调、注入路径却不消费」可见 | N45-d T02 | ④-12 | **✅ PR #169/#170/#171/#172/#173**；8/8 包全部实现。**量化结论**：全部 8 包的 **100% 声明键**都被 `injectedKeys()` 覆盖；其中 js 38%（8/21）依赖人写例外、php 17%（6/35）、其余全靠机器验证（go/cpp/java/py/csharp 100%、rust 94%）。每包带：同源守卫 + 覆盖率下界断言（阈值 80%）+ 失败路径不自报断言 + 探针值≠默认值断言 |
| N45-k | **js 的注入自报只有 62% 由机器验证**（13/21；8 条靠人写例外，全部因构建器需要 `*project`：`buildCommand` / `bundleCommand` / `entryOf` / `detectProject` 等）。例外清单虽带理由与「可探测条件」，但**人写清单会漂移，而探测不会** —— 这与 csharp 的 100% 不是一回事，应让它可见 | N45-j | ④-12 | ✅ **PR #177**；把 5 个「需要工程上下文」的键（`entry`/`source`/`ts_target`/`bundle`/`minify`）转成机器验证：`buildCommand`/`bundleCommand` 拆出纯参数形态（`tscCommand`/`bundleCommandFor`/`esbuildPathOf`/`bundleUsable`），`injection_ctx.go` 给探测一个**虚构工程现场**（`probeProject`）并逐键单独探测。**量化：js 覆盖 13/21 → 18/21（62% → 86%），例外 8 条 → 3 条**（剩 `program_timeout_seconds` 影响超时预算、`package_manager`/`install_dependencies` 只在依赖安装路径上且探测不 stat 文件，三者均为方法本身盲区）。新守卫：`TestCtxProbeKeysAreMachineVerified`（钉在探测上，不钉在例外清单上）/ `TestProbeValuesActuallyTriggerInjection`（探针值必须真能触发）/ `TestCtxProbeControlsFail`（对照组）/ `TestMinifyRequiresBundle`。变异 M1/M2/M3 均检出 |
| N46 | **8 个 Adapter 参数校验收口** —— 6 个零校验（go/cpp/java/js/py/php）、csharp/rust 有值校验但**未知键 return nil**。`goadapter.envOf` 只映射 3 个键 ⇒ 候选含 `"worker": 8`（拼错）**不被注入** ⇒ 程序用默认 4 ⇒ **指标=基线但 apply 报 SUCCESS** ⇒ 优化器把它当「这个方向没用」 | N43 同类排查 | ④-12 | ✅ PR #148；`adapter/param_validation.go` 唯一实现（白名单来自已有 Manifest 声明）+ 8 包各自 `parameters.go` |
| N47 | **`worker/executor.go:184` 只判 `err != nil`** —— 适配器把「配置不合法」表达成 `(StatusFailed, nil)`（`adapter.NewFailedResult`）⇒ 只判 err 等于把**参数被拒绝当应用成功** ⇒ 接着在默认配置上跑 Benchmark ⇒ 指标=基线却记在该候选名下。`controlplane/stage_nodes_runtime.go:59` 同病。**这使得 N46 的校验在分布式路径上本来完全无效** | N46 发现 | ④-12 | ✅ PR #148 |
| N32 | **④ 的 23 节点流水线不是「第二执行路径」，而是没有驱动器的判定规格** —— 节点 11 `run_workload` 只校验轮数/指纹就 PASSED（不跑负载）；节点 12 的样本依赖「执行层填入」（`stage_handler.go:253` 注释明示），而那个执行层（`WorkerExperimentDispatcher` / `ConnectProduction` / `BeginAttempt`）非测试调用方为 0；节点 21 读的 `LastRollback` 唯一赋值点是一个测试。**在当前 Adapter 上必经节点 21 失败** | PR #128 发现，PR #129 架构决策 | ④-11 | **❌ BLOCKED（不是「未接线」，是在当前 Adapter 上不可完成）**；决策见 `docs/decisions/n32-dual-execution-layer-decision.md`：选 c（废弃作为执行路径，判定规则下沉 Runner），先做 S1 物理隔离 + S4 记录更正，下沉按 P0→P3 分 6 个 PR |
| N30 | **`CanonicalLanguage` 对未知语言返回小写原值** + **worker 能力标签混入别名/工具名** | PR #122 发现 | ④-9 | ✅ PR #123；`worker.CapabilitiesFromRegistry` 只取 `manifest.Language`（13 标签 → 8） |
| N33 | **①-A 同一个病**：`accessRun.Step`（`access_orchestration.go:425`）非测试零调用，只有 `BuildAccessPlanResponse` 暴露 ⇒ 24 节点「全实现、无一执行」 | N32 决策时发现 | ④-11 | ✅ **PR #180**；按 N32 决策文档实施 **S2（活跃性守卫）+ S3（运行时可见性）**。S2：`n32_liveness_test.go` 用 `go/ast` 扫全仓非测试文件，断言 7 个符号（④ 6 个 + ①-A 的 `NewAccessRunWithBuiltinNodes`）的引用者仅限 allowlist；反向断言「每个符号至少有一个引用」，防改名后守卫**静默空转**（变异 M15 专门验证这一条）。S3：`AccessPlanResponse.Wired` + `WiredReason` —— 节点级 `Implemented` 与流程级 `Wired` 是两个独立维度，只报前者会让「24 步全可用」成为必然误读（M18 实测 24 节点全 `implemented:true`）。变异 M15/M16/M17/M18/M19 均检出 |

| N34 | **`WorkerExperimentDispatcher`（④，死）与 `worker.Dispatcher`（`runner.go:129`，活）同名不同物** | N32 决策时发现 | ④-11 | ✅ **PR #179**；两个类型**双向**加区分声明（各自文档写明对方职责 + 「一句话判据」：有没有 jobs map），并加机检 `TestTwoDispatchersAreDistinct`（① 本类型不许有 jobs/queue/lease/mgr 字段 ② 不许自己实现 `DispatchAndWait`、必须经 `workerDispatcherBackend` ③ 不许搬进 worker 包）+ `TestBothDispatchersDeclareTheBoundary`（防注释被删）。变异 M13/M14 检出 |

**F11 计数修正**：`NewStageHandler` 实际只覆盖 13 个节点，未覆盖的 10 个是
`validate_input`(1) / `preflight`(3) / `prepare_inputs`(4) / `generate_conclusion`(17) /
`create_retry_identity`(18) / `abandon_candidate_if_exhausted`(19) /
`cleanup_and_restore`(20) / `verify_rollback`(21) / `persist_evidence`(22) /
`submit_to_candidate_manager`(23)。
原表写「7 个（1/3/4/17/18/19/22/23）」漏了 **20/21**，两项被误当成已覆盖。

## 四、长期项（不属于某个具体 PR）

| # | 项 | 来源 | 处置 |
|---|---|---|---|
| L1 | `Any` 类型在编排契约里弱化编译期约束（`NodeHandler` 的 `input any`） | 报告 03 §5.4 | ✅ **PR #185**；新增 **`experiment.Artifact` 不透明契约**（只要求 `ArtifactKind() string`），`NodeHandler` / `TransitionHandler` / `RunPipeline` / `RunPipelineWithTransitions` / `runNodeSafely*` 的 input/output 全部从 `any` 收窄为 `Artifact`（23 个 `nodeXxx` 返回签名同步）。**为什么不直接换成 `*StageOutput`**：`experiment` 是叶包、产物类型在上层，直换会成环 —— `Artifact` 让编译器保证「传下去的东西确实是产物」而叶包仍不依赖上层结构。**证据**：改完后旧测试里 `return "snapshot-dir-xyz"`（把字符串当产物）直接编译失败 —— 那正是 `any` 松到何种程度的忠实记录。守卫：`TestNodeHandlerUsesArtifactNotAny`（签名里不许出现 `any`/`interface{}`）+ `TestArtifactContractIsMinimal`（接口只允许 1 个方法，防上层知识倒灌）。**变异说明**：M30/M31 在整仓里会先触发**编译失败**（比测试更早的保护）；守卫的判定能力另用最小工程单独验证（两处均按预期红） |

| L2 | 没有生产链路验证（`ExperimentDispatcher` → `worker.Dispatcher` 未接线） | 报告 01 §7.5 | ✅ PR #109/#111；`ConnectProduction` + `TestEndToEndThroughProductionAssembly`（**注**：③ 的 `Runner` 仍走 `remoteJobSpec`，见 N26） |
| L3 | 端到端测试（真实 Adapter + 真实程序） | 报告 01 §7.5 | ④-8 | ✅ PR #114；`TestEndToEndRealProgramWithRealAdapter`（真实 bin/go-demo，3 轮采样） |

---

## 本次更新（④-5d 开始前）

**清掉两个过期项**：

- ✅3「制品 manifest 未统一」：③-4b 的 PR 已经在 `ARTIFACT` 模式登记制品清单与 hash。**该项描述不准确**——已改为「部分完成，完整 manifest 见 F7」。
- ✅13「`ApplyRunRollback` 的 `any` 接口过宽」：④-4c 已加 `RollbackNoopDeclarer` 能力契约。剩下的「最小接口组合」独立登记为 F13（新）。

**新增 F13**：

| # | 项 | 来源 | 目标 | 状态 |
|---|---|---|---|---|
| F13 | `ApplyRunRollback` 改为最小接口组合（去掉 `any`） | 报告 01 §5.4 残留 | ④-5d | ✅ ④-5d（PR #95）改 `ConfigApplier` |
