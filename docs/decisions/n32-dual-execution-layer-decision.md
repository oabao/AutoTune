# N32 架构决策：④ 双执行层收敛

状态：**已决策（Architect）**
日期：2026-12-03
适用 backlog：N32（并联动 N31、L2）
代码基线：`internal/controlplane/runner.go` / `internal/experiment/pipeline.go` / `internal/controlplane/stage_handler.go`

> 本文只回答一件事：**23 节点编排与 Runner 执行层，保留哪一个、另一个怎么办。**
> 所有结论以 `文件:行号` 为依据，不含推测。

---

## 1. 能力差异清单（逐项对 23 节点）

### 1.1 生产路径的实际形态（先确认基线事实）

`cmd/rsi-web/main.go:376` → `controlplane.NewRunner` → `Runner.execute`（`runner.go:518`）。
`execute` 做 7 件事：

| # | 动作 | 位置 |
|---|------|------|
| A | 取 Adapter、写 `actx.TaskID`、注册域配置恢复 | `runner.go:525-537` |
| B | 采集初始配置/源码快照（**仅 recorder 启用时**） | `runner.go:543-553` |
| C | 建 benchmark 引擎（多轮）+ RunSpec + Workload | `runner.go:555-567` |
| D | 判评测模式（once/serve）+ 冲突告警 | `runner.go:578-584` |
| E | 执行：LLM 路径 `agent.Runner.Run`（`:598-639`）或规则路径 `optimizer.Engine.Run`（`:660-671`） | `runner.go:595-672` |
| F | 结果落库 + 知识沉淀 + 回放工件 | `runner.go:679-705` |
| G | serve 资源回收（容器先、网络后）+ 终态 | `runner.go:593,741-759,707-709` |

真正的"实验判定"发生在 `benchmark.RunBenchmark`（`benchmark.go:116-186`）与
`optimizer.Engine.Run`（`engine.go:388-576`）/ `agent.Runner.Run`（`agent.go:272-660`）。

### 1.2 逐节点比对

判定口径：
- **等价**：生产有同名语义且强度不弱
- **弱化**：生产有对应，但少了关键保证（即"未生效的正确性"）
- **无**：生产完全没有（该正确性只存在于死路径）
- **不适用**：该类候选本来不需要（不算缺失）

| # | 节点 | 生产实际对应 | 判定 | 说明（引用） |
|---|------|-------------|------|------------|
| 1 | validate_input | `goal.Validate()` `engine.go:389`/`agent.go:276` | **无**（只校验目标，不校验候选） | `ValidateCandidateConstraints`（`candidate_prefilter.go:122`）生产零调用；硬约束预筛从未拦过任何真实候选 |
| 2 | create_snapshot | `replay.CaptureSourceSnapshot` `runner.go:551` | **弱化** | 只深拷贝内存快照供回放，**不出 SnapshotHash、不绑 ContractHash、不入库**；`MaterializeExperimentSnapshot`（`experiment_snapshot.go:118`）零调用 |
| 3 | preflight | `benchmark.ResolveEvalMode` `runner.go:578` | **弱化** | 只决定 once/serve，不阻断；`adapter.PreflightCapabilities` 唯一调用点是 `stage_nodes_gate.go:70` |
| 4 | prepare_inputs | — | **不适用** | 死路径自身也声明是占位（`stage_nodes_persist.go:37-43`） |
| 5 | materialize_candidate | agent worktree `agent.go:1343` | **弱化** | 参数类候选不物化（合理）；源码类走 `sa.Build(&wtCtx)` 是另一套机制；`MaterializeCandidate`（`materializer.go:131`）零调用 |
| 6 | build_or_fetch_artifact | — | **不适用**（参数类） | 参数类候选不需要构建；`ExecuteBuild`（`build_stage.go:138`）零调用，`BuildRequest{}` 零构造 |
| 7 | apply_runtime_change | `ApplyConfiguration` `engine.go:481`/`agent.go:552` | **弱化** | apply 有了，但**没有 ApplyOwner 声明**（`stage_handler.go:200-213` 的 B2 语义）：生产靠 `adapter.LockAdapter`（`engine.go:416`）串行规避双层 apply，属隐式约束而非声明式契约 |
| 8 | deploy_components | serve：`serve_evaluator.go:95 Start` | **不适用**（once）/ 弱化（serve） | once 模式无长驻组件；`DeployAndWait`（`deploy_stage.go:212`）零调用，`DeployRequest{}` 零构造 |
| 9 | check_ready | serve 就绪探测 | 同上 | `DeployOutput.Ready` 语义无生产消费者 |
| 10 | warmup | `benchmark.go:146-148` | **弱化（严重）** | 生产写法是 `_, _ = a.Benchmark(actx)`：**失败被静默吞掉**，且不标记"首轮是否被污染"。④ 的 `WarmupOutput.FailureStage` → 降级范围（`warmup_stage.go`、`stage_handler.go:487-519`）**无生产者**（N31 已登记），且首轮冷启动样本**照常进统计** |
| 11 | run_workload | `benchmark.RunBenchmark` `benchmark.go:152-164` | 生产有 / **死路径无** | ⚠️ **关键**：`nodeRunWorkload`（`stage_nodes_sampling.go:41-56`）只校验轮数与 workload 指纹就 PASSED，**不跑任何负载** |
| 12 | collect_metrics | `computeStats` `benchmark.go:167-170` | **弱化** | 有统计聚合，**无样本资格判定**：`PrepareSamplesForStats`（`sample_selection.go:240`）零调用 ⇒ 不可用样本、冷启动样本全部进主统计 |
| 13 | reconcile_dependencies | — | **无** | `ReconcileDependencies`（`reconcile_stage.go:148`）零调用。注：Adapter 侧 `ObserveDependencies` **已实现**（如 `goadapter/dependency.go:32-48`），能力具备但无人调用 |
| 14 | verify_correctness | 前/后各一次 `benchmark.go:133,173` | **弱化** | 有前后校验，**无多次一致性**（`ValidateCorrectnessRuns` `correctness_stage.go:141` 零调用） |
| 15 | check_work_point | — | **无** | `NewWorkPointEvaluator`（`workpoint_evaluator.go:127`）零调用；`DefaultVerifyDeps()` 零调用 |
| 16 | repeat_or_supplement | — | **无** | 无补采样概念；回跳（`pipeline.go:443-459`）连同 `JumpBudget` 只在死路径 |
| 17 | generate_conclusion | `optimizer.BuildReport` `engine.go:656` | **不可互替** | 生产产出的是**评价结论**（收益/Pareto/分类）；节点 17 要的是**执行事实汇总**（`AttemptContext.AllResults`）。两者是两个事实源，缺的是后者 |
| 18 | create_retry_identity | checkpoint 续跑 `agent.go:306-327` | **无**（语义不同） | 续跑是**任务**级；重试身份（`NewRetryIdentity` `candidate_identity.go:86`）是**候选**级，零调用 |
| 19 | abandon_candidate | `budgetGate` `agent.go:438,545-566` | **弱化** | 有预算预占/消耗，无"预算余额 + 失败是否可重试"的联合判定（`stage_nodes_persist.go:56-78`）；`AllocateCandidateBudget` 零调用 |
| 20 | cleanup_and_restore | `RollbackTracker` + `releaseTaskServeResources` + `restoreComponentConfig` | **等价** | 生产更完整：容器先于网络（`runner.go:729-735`）、域配置恢复（`component.go:163`），且回滚失败会中止候选循环（`engine.go:528`）。清理由编排器托管的声明（`stage_nodes_finalize.go:82-88`）在生产已天然成立 |
| 21 | verify_rollback | `RollbackTracker.Rollback` `adapter/rollback.go:148` | **无（最高价值缺口）** | 生产只认"适配器报成功"，**不核验环境是否真恢复**、无 `RequiresIsolation`。`ApplyRunRollback`（`rollback_stage.go:136`）的核验语义零生产调用 |
| 22 | persist_evidence | `knowledge.ExtractKnowledge` `engine.go:554-567` | **弱化** | 有知识沉淀/artifacts，**无 K0 RAW_EVIDENCE 条目**（`TypeRawEvidence` 仅出现在 `stage_nodes_persist.go:105`） |
| 23 | submit_to_candidate_manager | — | **无** | `RoundSubmissionStore.Submit`（`candidate_persistence.go:444`）零调用；且 `experiment_node_runs` **全库无 model/store**（只有三处注释引用），"23 节点落库"这个数据契约本身不存在 |

**统计**：等价 1 项（#20）、不适用 3 项（#4/#6/#8）、弱化 9 项、**完全无对应 8 项**（#1/#13/#15/#16/#18/#21/#23 及不可互替的 #17）。

### 1.3 死路径的两个结构性事实（决定结论的关键）

**事实 A：23 节点里没有执行体。**

- `nodeRunWorkload`（`stage_nodes_sampling.go:41-56`）：校验 `ValidateRepeatCount`、`Workload.Fingerprint()`，**然后 PASSED**。它不跑负载。
- `nodeCollectMetrics`（`stage_nodes_sampling.go:67-75`）：样本来自 `deps.Sampling.Samples`（`stage_handler.go:253` 注释："由实验执行层填入"）或上游 `carried.Samples`。
- 因此整条流水线是**判定层**，它假设存在一个"执行层"把 `Samples` 填进来。这个执行层是 `ExperimentDispatcher` / `WorkerExperimentDispatcher`——而 `WorkerExperimentDispatcher`、`ConnectProduction`（`experiment_dispatcher_production.go:356`）、`BeginAttempt`（`:376`）**三者非测试调用方均为 0**。

  结论：**流水线没有驱动器，而且从来没有过。** 这不是"忘了接线"，是设计上留了一个空位。

**事实 B：23 节点在当前 Adapter 上无法走到终点。**

节点 21 读 `deps.Orchestration.LastRollback`（`stage_nodes_finalize.go:101`）。该字段：

- 全库**唯一赋值点是一个测试**（`stage_nodes_finalize_test.go:149`）；
- 生产若真的做到节点 21，只会命中 `nil` → `BLOCKED / ROLLBACK_REPORT_MISSING`（`stage_nodes_finalize.go:102-106`）；
- 即便有人补上写入，`RollbackVerifier`（`rollback_stage.go:83`）与 `RollbackNoopDeclarer`（`:97`）**没有任何 Adapter 实现**（全库 `func (.*) VerifyRolledBack` / `RollbackIsVerifiableNoop` 非测试零命中）→ 判 `BLOCKED / ROLLBACK_UNVERIFIED`（`:124-127`）；
- 唯一能让节点 21 变绿的方式是 `ApplyRunRollback(ctx, nil, ...)`（`Attempted=false` → SKIPPED），即**否认适配器有回滚能力**。

  结论：**流水线在真实程序上必经节点 21 失败。99 个测试（`stage_handler_test.go` 33 + `stage_nodes_*_test.go` 28 + `stage_transition_test.go` 4 + `pipeline_test.go` 16 + `orchestration_test.go` 18）之所以全绿，是因为它们自行注入 `LastRollback`。**

### 1.4 Runner 有而 23 节点没有（迁移会丢失的能力）

| # | 能力 | 位置 | 丢失后果 |
|---|------|------|---------|
| 1 | **Adapter 实例锁** | `engine.go:416`、`agent.go:295` | 23 节点路径**完全没有这把锁**。并发任务互相清快照 → 工程文件回不来、测的是基线配置（注释记载的真机事故） |
| 2 | **`actx.TaskID` 注入** | `runner.go:535` | 漏了则 serve 容器的 `rsi.task` 标签静默为空，回收退化为「只有 owner/TTL」 |
| 3 | LLM 多 Agent（findings/hypotheses/轮次/prompt 策略回灌） | `agent.go:348-660` | 产品最主要的能力，23 节点无对应 |
| 4 | 统计显著判定（baselineStats 双样本检验） | `agent.go:375-397`、`optimizer.EvaluateWithBaselineStats` | 退化判定会退化成「一律 PROMISING」 |
| 5 | 源码优化（worktree + coding agent） | `agent.go:630`、`:1343` | L3 整条线消失 |
| 6 | 实验记忆四元组去重 | `agent.go:447`、`experiment_memo.go` | 重复测同一配置（契约/环境/数据变化后必须重测，全靠它） |
| 7 | 预算账本（预占/取消/消耗，续跑可恢复） | `agent.go:438,545` | 续跑后预算翻倍 |
| 8 | 断点续跑 + 目标/配置 hash 校验 | `agent.go:306-327`、`checkpoint.go` | 长任务（按天计）无法续跑 |
| 9 | 可回放工件 | `runner.go:543-553,881-933`、`internal/replay` | 影子回放能力消失 |
| 10 | serve 评测四道闸 + 冲突告警 | `runner.go:578-584` | 「判定 serve 却按 once 组装」类静默分叉 |
| 11 | 分布式 worker 分发 + 三级回退 | `runner.go:768-798` | 无分布式 |
| 12 | 域配置恢复 | `runner.go:537`、`component.go:163` | StarRocks/Pulsar 配置副作用残留 |
| 13 | serve 回收顺序（容器→网络） | `runner.go:741-759` | 网络删不掉，留孤儿（`docker network rm` active endpoints） |
| 14 | 事件流/SSE/事件落库/进度 | `runner.go:373-411` | 前端实时性全失 |
| 15 | Pareto + 双收益 + practical effects | `engine.go:540-575` | 报告失去意义 |
| 16 | 知识沉淀 + artifacts | `runner.go:817-834` | ③ 无法回灌 |

---

## 2. 唯一结论

### **选 c：废弃 23 节点作为"执行路径"；把它的判定规则逐条下沉进 Runner。**

"废弃"的边界必须说清，否则会被读成"删掉全部 ④"：

| 处置对象 | 处置 |
|---------|------|
| 23 个 `NodeCode` 词表（`orchestration.go:36-76`） | **保留**。它是数据契约与审计词表，且 `StatusForNode` 的映射（`status_advancer.go:41-80`）是唯一一份"节点→阶段"的权威定义 |
| 判定规则（回滚核验/隔离、样本资格、依赖对账、工作点、预算耗尽、证据 K0） | **保留并下沉**（见 §3） |
| 执行体：`RunPipeline`/`RunPipelineWithTransitions`（`pipeline.go:99,318`）、`NewStageHandler`/`NewStageTransitionHandler`（`stage_handler.go:365,586`）、23 个 `node*`（`stage_nodes_*.go`） | **冻结并物理隔离**（§3.1），不再作为任何"路径"存在 |
| `AttemptContext`/`StageDeps`/`JumpBudget` 作为"生产装配目标"的地位 | **撤销**。它们只在隔离区内保留，供规格测试使用 |

### 2.1 为什么排除 a（统一到 Pipeline）

1. **a 不是重构，是先造一个不存在的东西。** 节点 11 不跑负载、节点 12 不采集（事实 A）。"把 Runner 改成调用 `RunPipelineWithTransitions`"的真实工作量是：先实现一个能填 `Samples` 的执行层，再把 LLM 搜索/统计判定/源码优化/续跑/分发**重新实现一遍**在节点框架内。这不是收敛，是重写。
2. **统一过去的第一天就全线失败。** 节点 21 在真实 Adapter 上两条分支都 `BLOCKED`（事实 B）。当前生产至少能出报告；统一后一个候选都过不去。
3. **净损失 16 项、净收益 0 项。** 见 §1.4。其中 #1 Adapter 锁、#2 TaskID 是已经用真机事故换来的教训，丢回去必然复现。
4. **成本结构不成立。** 要替换的是 Runner 路径里约 100 行内联逻辑（apply → bench → evaluate → rollback，`engine.go:477-531`），代价是 ~9000 行框架 + 每候选装配 14 个子结构、约 60 个字段的 `StageDeps`（`stage_handler.go:46-75`）。
5. **a 会把"未验证"变成"生产行为"。** ④ 的判定从未在真实 Adapter 上执行过（事实 B 的推论），而且部分判定的输入信号**不存在生产者**（`WarmupOutput.FailureStage`、`RollbackVerifier`、`WorkPointEvaluator`）。统一 = 让未经运行验证的规则接管正在产生业务结果的主链路。

### 2.2 为什么排除 b（保留双路径 + 定义适用边界）

1. **"双路径"的前提不成立。** 路径的定义是"能独立跑完并产出结果"。流水线连驱动器和回滚事实都没有（事实 A/B），它不是第二条路径，是一层**未完成的判定规格**。把它写成"快速路径/完整路径"，是把 N32 这个误解**制度化为设计**。
2. **双路径的历史成本已有硬证据。** N7（契约声明工作点即 panic）在测试里绿了多轮才被发现；N21/N22/N24 在 backlog 里标 ✅ 而装配入口 `ConnectProduction` 零调用；F12 的降级语义建在一个零生产者的信号上（N31）。同一病灶已消耗多轮返工。
3. **边界无法定义。** 任何"适用边界"都必须回答"谁填 `Sampling.Samples`"、"谁写 `LastRollback`"。没有答案 ⇒ 边界只能写成"暂不适用"，那等于 c 但少了一次诚实声明。

### 2.3 必须同时更正的记录（否则 c 也不成立）

以下三处文档现在是**错误信息源**，必须与本次决策一起改：

| 位置 | 现状 | 应改为 |
|------|------|--------|
| `docs/development/phase-4-backlog.md:164`（N32 行） | "⏳（待办）" | "❌ **BLOCKED**：23 节点既未接线，**也不可在当前 Adapter 上完成**（节点 21 必 BLOCKED）；已决策废弃执行路径（见 `docs/decisions/n32-dual-execution-layer-decision.md`）" |
| 同文件 N21/N22/N24 的 ✅ | 完成标记 | "✅ 代码存在 / ⚠️ 装配入口 `ConnectProduction` 零调用（未接线）"。注意 N26 的 `RegistryJobSpecSource.BuildJobSpecForRun` **是活的**（`runner.go:812`），只有 `ExperimentDispatcher` 那一半是死的，必须分开写 |
| `docs/archive/acceptance/phase-4-stage-report-08.md` §8.2 | "没有任何一个内置 Adapter 实现 `DependencyObserver`" | **该结论已过期/错误**：go/cpp/java/js/py/csharp/php/rust/pulsar/starrocks 均有 `dependency.go` + 编译期断言（如 `goadapter/dependency.go:32`）。真实情况反转为："已实现但**从未被调用**" |

---

## 3. 处置设计（c 的等价物：边界隔离 + 逐条下沉）

### 3.1 立即动作（本周，不改行为，只消除误解）

**S1. 物理隔离执行体 —— build tag。**
给以下文件加 `//go:build experiment_pipeline`：
`internal/experiment/pipeline.go`、`internal/controlplane/stage_handler.go`、`internal/controlplane/stage_nodes_*.go`（不含 `_test.go`）。

- 效果：`cmd/rsi-web` 与 `cmd/rsi-worker` **物理上链接不到** `NewStageHandler`/`RunPipeline*`。"误以为已生效"从"需要读代码才能发现"变成"编译期不可能"。
- CI 增加一条：`go test -tags experiment_pipeline ./internal/controlplane ./internal/experiment`，保证隔离区仍可编译、99 个测试仍可运行。
- 风险：`stage_nodes_*` 里被其他活代码引用的类型（`ApplyOwner`、`StageOutput`、`WarmupOutput`）必须一起进隔离区或下沉；实施时必须先跑一次 `go build ./...` 确认。

**S2. 活跃性守卫测试（防再次滋生）。**
新增 `internal/controlplane/n32_liveness_test.go`：用 `go/ast` 扫描全仓非测试文件，断言
`NewStageHandler` / `NewStageTransitionHandler` / `RunPipeline` / `RunPipelineWithTransitions` / `ConnectProduction` / `BeginAttempt` 的引用者仅限 allowlist。

- 如果有人日后**故意**接线，测试会失败 → 必须在同一 PR 里删掉这条测试（一次显式决策），而不是静默上线。
- 与 S1 互补：S1 让误用编译不过，S2 让"改了 build tag 却忘了改状态文档"也拦得住。

**S3. 运行时可见性。**
`/api/v1/access/plan` 已经有 `Implemented` 字段的先例（`access_orchestration.go:655-681`）。新增 `GET /api/v1/experiment/pipeline-status` 返回
`{"wired":false,"phase":"4","reason":"判定层未接线，当前行为由 Runner 决定","nodes":[...]}`。
任何展示 23 节点的界面必须同时展示这个字段 —— 让"未接线"成为产品事实，而不只是代码注释。

**S4. 状态文档三处更正**（见 §2.3 表格）。

### 3.2 逐条下沉（按价值排序，各自独立 PR，每项都必须有真实 Adapter 验证）

| 顺序 | 下沉项 | 落点 | 从死路径搬什么 | 验收（必须是真实 Adapter，不是单测） |
|-----|--------|------|--------------|--------------------------------|
| **P0-1** | 预热失败的样本资格 | `benchmark.go:146-148` + `optimizer/engine.go` | `PrepareSamplesForStats` + `warmupScopeOf` 的三出口判定（`stage_handler.go:487-501`） | 注入一个必失败的 warmup 的 Adapter；断言首轮样本被排除或标记，`Selection.Verdict` 不因污染样本而误判 USABLE |
| **P0-2** | 回滚核验与隔离 | `adapter/rollback.go:148` + `engine.go:528` | `RollbackReport{Verified,VerifiedNoop,RequiresIsolation}` 与 `ApplyRunRollback` 的判定表（`rollback_stage.go:186-218`、`stage_nodes_finalize.go:108-128`） | 实现一个 `VerifyRolledBack` 的测试 Adapter：①核验通过 → 正常；②核验失败 → 候选资格受限且**中止**；③无核验能力 → 输出 `qualification`，**不得**默认 PASSED |
| **P1-3** | 依赖对账（资格）— **已完成（T01–T03，PR #135/#136/#137）** | `adapter/dependency_reconcile.go`（判定）+ `optimizer/dependency_gate.go`（翻译与文案）+ `engine.go`/`agent.go` 各若干接线点 | `ReconcileDependencies` 五态 + 门禁判定树（`adapter.GateDependencies`）：① 未观测 ② 无声明零事实 ③ 无声明有事实（建议性）④ 有声明（委托五态） | **验收标准已改写（原「故意改版本 ⇒ `DEPENDENCY_DRIFTED`」不可执行：`VersionDrift` 生产不可达，见 p13 决策文档 §5）**：①`starrocks` 不配 DSN ⇒ `UNOBSERVED` + 剥夺资格，候选**不进** Pareto 与知识库；②不设 `STARROCKS_BE_HTTP` ⇒ `PARTIALLY_UNPROBED`（**不剥夺**），候选**仍在** Pareto 前沿内；③临时删掉一条已声明依赖（`starrocks-be`）⇒ `Unexpected` ⇒ `DRIFTED`，候选**仍可评价**（指标齐全、分类非空）但被剥夺资格；④声明一条不存在的依赖 ID ⇒ `BLOCKED`，候选被**跳过**（测量前，不是剥夺资格）且**全阻断时中止任务**（不许产出空报告）；⑤纯计算 Adapter（go-demo）跑完整 `Engine.Run` ⇒ `NO_DEPENDENCIES` ⇒ 前沿非空（**正常程序不被误伤**，见 `optimizer/dependency_gate_real_e2e_test.go`）；⑥版本漂移仅由**测试 Adapter 构造 snapshot** 覆盖 |
| P2-4 | 正确性多次一致性 | `benchmark.go` | `ValidateCorrectnessRuns`（5 次同输入） | 用一个非确定性 Adapter，断言判 `CORRECTNESS_FAILED` 而非 PASSED |
| P2-5 | 候选耗尽语义 | `agent/budget_gate.go` | `nodeAbandonCandidate` 的两组事实（`stage_nodes_persist.go:60-77`） | 预算耗尽 + 不可重试 → 放弃；预算耗尽 + 可重试 → 保留重试 |
| P3-6 | K0 RAW_EVIDENCE | `Runner.persistKnowledgeAndArtifacts` | `nodePersistEvidence`（`stage_nodes_persist.go:88-120`） | 断言落库条目的 Type/Confidence 是 `TypeRawEvidence`/`K0Raw`，且 validate 不要求它带已验证结论 |

**下沉时必须丢掉的东西**（避免把节点语义一起搬过来）：

- 不要把"节点状态"当结论。下沉的产物是 `Qualification`（限定条件）或 `Evaluation.Classification`，不是 `NodeStatus`。理由：生产没有节点状态消费者，而 `NodeStatus` 一旦引入就会诱导"再造一个判定流水线"。
- 不要引入 `ApplyOwner` 声明。生产已有 `LockAdapter` 串行保证；再叠一层声明是两套所有权模型（B2 的老问题换了形态）。

### 3.3 回归策略：如何证明"下沉后行为不变"

1. **双跑对比（每项下沉的强制验收）**：同一 Adapter、同一 workload、同一 goal，在**下沉前**的分支与**下沉后**的分支各跑一次，对比 `report.Baseline`、每个候选的 `Metrics`、`Classification`、`Improvement`。
   - 预期差异只允许出现在**新增 qualification** 上；
   - 任何 `Metrics`/`Classification` 变化都必须能归因到某一项下沉，并写进 PR 说明。
2. **反向验证**：对每项下沉，先证明"下沉前该缺陷真实存在"。例如 P0-1：下沉前用必失败 warmup 跑一次，应看到被污染的首轮样本进了统计（当前 `benchmark.go:147` 连错误都丢弃）。
3. **指标版本标注**：P0-1/P1-3 会改变指标集合与资格判定，历史任务数据不可与新数据直接比较 → 在 task/report 上加 `eval_semantics_version`，并在报告中说明。
4. **不回归判别器**：新增 `internal/optimizer/no_pipeline_import_test.go`，断言 `optimizer`/`agent`/`benchmark` **不 import** `internal/experiment` 的编排类型 —— 防止下沉时把死路径的依赖反向拉进主链。

---

## 4. 风险与未解问题（如实）

### 4.1 已识别的风险

| # | 风险 | 影响 | 处置 |
|---|------|------|------|
| R1 | build tag 隔离会让 99 个测试默认不跑，CI 若忘了加 `-tags` 就是"静默丢弃测试覆盖" | 中 | CI 必须有独立 job；在 `Makefile` 里固定 `test-all` 目标包含两个 tag 组合 |
| R2 | P0-1（样本排除）会让现有指标分布变化 | 高（数据可比性） | §3.3.3 的 `eval_semantics_version`；先在非生产程序上跑 |
| R3 | 有能力回滚但**无** `VerifyRolledBack` 的 Adapter ⇒ 每个候选都带"未核验"qualification ⇒ 该 Adapter 的**所有**候选被剥夺资格（`SelectFrontInputs` 过滤） | **高（已证实，非隐患）**：P1-3 T04 清点为 4 个 Adapter（`csharp` / `php` / `pulsar` / `starrocks`），`RollbackIsVerifiableNoop` 全库零实现。后果：这 4 个程序的实时报告前沿恒为空、改善率恒为空且**不说原因**；其回放结论恒判「策略退化」（`Improvement` 由 `front` 派生 ⇒ `Regression=true`） | 已升级为独立缺陷 **T06**（见 §7.2.1 / §7.2.2）：报告侧自述被排除的候选数；回放侧「`front` 空 且存在剥夺」⇒ 判 `Skipped`（不是"退化"）。**并列待办**：给这 4 个 Adapter 补 `VerifyRolledBack`，或可静态证明时实现 `RollbackNoopDeclarer` —— T06 只让结论诚实，不解决根因 |
| R4 | 删除/隔离执行体后，若日后确需节点级审计（`experiment_node_runs`），要重建 | 低（当前无消费者，且 model 层根本没有该表） | 词表与 `StatusForNode` 保留，重建成本可控 |
| R5 | 下沉是 6 个 PR 的长尾，期间状态文档已改（S4）但能力未下沉 → "已声明废弃但缺口还在" | 中 | S4 的措辞必须同时写"缺口在哪一项下沉里闭合"，不要只写废弃 |

### 4.2 未解问题（需要产品或后续决策，本次不定）

1. **③ 是否需要节点级审计事实？** `experiment_node_runs` 只在三处注释里作为"数据契约"存在，model/store 层**完全没有**。如果将来要做"这一轮走到哪了"的审计，需要的不是这条流水线，而是一个把 `AgentEvent`（已在 `runner.go:373` 落库）投影成阶段视图的东西。**建议走这条路，而不是恢复流水线。**
2. **①-A 有同一个病。** `accessRun.Step`（`access_orchestration.go:425`）非测试零调用，只有 `BuildAccessPlanResponse`（`:663`）经 HTTP 暴露，且它已经诚实地暴露了 `Implemented` 字段。**这是同一疾病的第二个病灶，本次不处置，但必须登记（建议 N33）**，否则 ①-A 会重演"24 节点全实现、无一执行"。
3. **`ConnectProduction`（N24 的成果）如何处置**：它现在是一个零调用但看起来完备的装配入口，且是 `BeginAttempt`（N22 的成果）的唯一构造者。若执行路径废弃，这两个也应进隔离区；但它们同时是"如果将来真的要做分布式实验执行"的起点。**建议：与 S1 一起加 build tag，不删。**
4. **`WorkerExperimentDispatcher` 与 `worker.Dispatcher` 的关系**：前者（④，死）与后者（`runner.go:129`，活）是两个不同的"分发"概念，同名不同物，是本项目最容易再次误读的地方。建议在 `experiment_dispatcher.go` 顶部加显式区分声明。

---

## 5. 一句话结论

> **23 节点不是"未接线的第二执行路径"，而是一层没有驱动器的判定规格：它自己不跑负载、不采集、填不出回滚事实，在当前 Adapter 上必经节点 21 失败。因此不迁移（排除 a）、不称其为路径（排除 b），而是把执行体物理隔离、把它的判定规则按 P0→P3 逐条下沉进正在工作的 Runner，并立即更正把它标为"已实现/待办"的状态记录（选 c）。**

---

## 6. 与 consensus 的冲突处置（2026-12-07 补记）

本决策（2026-12-03）做出后两天，`docs/archive/superseded/phase-4-consensus.md`（**2026-12-05**）另行达成，
其 `:125` / `:310` / `:343` 仍把 23 节点当执行路径并要求「全部落库」，
且全文 0 次提及本决策；本文当时也 0 次提及它。**两份决策互不知情，冲突一直未处置。**

已由 **`docs/decisions/adr-001-④执行层以n32为准.md`** 裁决：

| 项 | 裁决 |
|---|---|
| 谁优先 | **本决策（n32）** |
| 依据 | `RunPipeline` 生产调用点 = 0（53 处在 `_test.go`，其余 11 处是定义与注释）；23 个 `NodeCode` 常量无编排器；`stage_nodes_sampling.go:40-56` 的 `nodeRunWorkload` 只做两次校验就 `NodePassed`，**不跑负载** ⇒ 23 节点是判定层，无执行能力 |
| 失效范围 | consensus `:125` / `:310` / `:343` + §6 的 14 个 PR 清单 |
| 仍有效范围 | consensus §1.1（回滚失败处置）、§1.2（预热分流）、§2.1/§2.2（18 态与投影）、§3（ContractHash）、§5.2、§7（失败映射规格）、§8.1（依赖对账，已生效） |
| 归档 | consensus → `docs/archive/superseded/`（**不是 rejected**：它被更晚的裁决取代，非被判错） |

**23 节点的最终定位**（本决策与 ADR-001 一致）：
保留为**契约状态机与审计规格**（节点词表、判定规则、失败分类、回滚核验要求、审计投影）；
`Runner` / `Worker` 是唯一真实执行引擎；不再作为生产执行路径，也不要求当前阶段全部落库。

### 6.1 本文 §4.1 风险表 R3 已被事实推翻（不改原表，在此更正）

R3 主张「`VerifyRolledBack` / `RollbackIsVerifiableNoop` 全库零实现，涉及 4 个 Adapter」。
**该结论现在不成立**：4 个 Adapter 都已实现 `VerifyRolledBack` ——
`rustadapter/verify.go:65`、`csharpadapter/verify.go:148`、`pulsar/verify.go:47`、`starrocks/verify.go:55`；
接口在 `adapter/rollback_verify.go:45`。php 走 `RollbackConfigNoopDeclarer`（`rollback_verify.go:90`，
编译期断言 `phpadapter/verify.go:59`），同属合法路径。

R3 当年测出「零命中」是因为 grep 的是**改名前的符号** —— 见 `rollback_verify.go:70`
「为什么名字从 `RollbackNoopDeclarer` 改成 `RollbackConfigNoopDeclarer`（N38）」。

**此更正不影响本文结论**：本文结论的依据是 §3 的三条（零调用 / 无编排器 / 不跑负载），与回滚核验能力无关。
按项目规则不改写原文，故在原表处保留原表述，更正只记在本节。
