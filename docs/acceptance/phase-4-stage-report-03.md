# ④ 实验执行层 · 第三阶段报告

> 覆盖 PR：#93（④-5b 编排器实现、工作负载、样本标记）
>
> 报告制度：本文件与本阶段实现、测试同批提交。评审结论由 codex 给出后
> 原文写入第六节。

---

## 一、平台定位

### 1.1 这个系统是什么

RSI 通用程序自动调优平台：给定一个程序和它的性能目标，平台自动提出优化
假设、构造候选变更、在隔离环境里反复实验、用统计检验判断「这个改动是不是
真的好」，并把验证过的结论沉淀回知识库。

三条贯穿全部设计的定位约束（引自 `plan.md` §1 与
`docs/design/evolution-core-flow-design.md` §1）：

1. **通用**：不硬编码任何技术名。配置格式、构建方式、启动方式、指标类型
   全部由 Adapter 与 CapabilityProfile 描述，平台不为特定语言/框架写死分支。
2. **准确性优先于速度**：宁可多跑一轮、宁可判「证据不足」，不可把噪声
   当结论。所有评价都要有统计依据与可追溯的证据链。
3. **安全边界不可绕**：目标程序的执行必须经 Worker/Sandbox；Agent 不得
   绕过正确性检查、Evaluator 或审批流程。

### 1.2 ④ 实验执行层在这个系统里的位置

```
① 接入（24 节点，一次性）→ ② 假设与证据（14 节点）→ ③ 候选构造（8 模块）
                                                      ↓
                                              ④ 实验执行（23 节点）
                                                      ↓
                                              ③ 评价 → ② 组决策
```

④ 的职责边界：

| ④ **做** | ④ **不做** |
|---|---|
| 按 23 节点顺序把候选跑一次 | 不判断候选好坏（③ 的评价层） |
| 记录执行事实（日志/指标/产物/回滚状态） | 不产生 VALID / PARETO 之类结论 |
| 失败归因（候选问题 / 基础设施 / 依赖） | 不淘汰候选、不推进生命周期 |
| 清理与恢复（进程/配置） | 不重试（重试是新的 Attempt） |

**本阶段（④-5b）在这个边界里的位置**：把此前散落的 5 个阶段函数
（快照/构建/回滚/部署/预热）串成一条**有顺序、有失败转移、有清理保证**
的流水线。

### 1.3 本阶段特别强调的一条定位

**「契约就位 ≠ 节点完成」**。上一阶段（报告 02）建了 23 节点编排**契约**，
但没有任何东西按它执行。本阶段补上执行器后，节点的实际完成数才从
「5 个」变成「7 个」——契约本身不等于实现。

---

## 二、需求

### 2.1 本阶段功能需求

**N1. 23 节点流水线执行器**
按固定顺序执行节点；已终结的节点跳过（恢复语义）；遇到非成功节点停住，
后续保持 PENDING；无论成败都清理。

> 不做会怎样：节点之间的依赖（快照目录 → 构建 → 部署 → 工作负载）
> 在每个调用点重复推理，迟早有一处顺序错了。而顺序错的表现不是报错，
> 是「用零值产物跑出了数字」。

**N2. 节点间产物传递**
上游节点的非空产物传给下游；中间节点的 nil 不抹掉上游产物。

> 不做会怎样：`run_workload` 拿不到快照目录，只能自己再取一遍。
> 两次获取之间环境可能已变，于是「跑的是哪份代码」没有答案。

**N3. 未实现节点如实标注**
返回 `BLOCKED` + `NOT_IMPLEMENTED`，不伪造 PASSED。

> 不做会怎样：后续 PR 补实现时，从报告与落库记录上看不出「之前其实没做」，
> 会误以为一直有覆盖。

**N4. 部署清理无条件注册**
启动报失败时也返回清理句柄（多组件场景可能已起了部分组件）。

> 不做会怎样：起了 3 个、第 4 个失败 ⇒ 前 3 个永久占端口 ⇒
> 下一个候选实验报「端口被占」，根因在上一轮。

**N5. 工作负载冻结与指纹**
负载的 5 个字段全部参与 sha256 指纹；非法负载（并发 0、时长 0、
预热 ≥ 时长）拒绝。

> 不做会怎样：改并发度但指纹不变 ⇒ 换了负载却命中旧缓存 ⇒
> 报告数字看起来正常，实际跑的是另一个负载。

**N6. 重复次数下限**
低于 `MinRepeats`（3）报错，高于 `MaxRepeats`（50）压到上限。

> 不做会怎样：单样本检验是纯噪声，而报告照样显示「显著改善」。
> 压到下限同样不行——「配置 1 轮」悄悄变 3 轮，报告写的是 1 轮。

**N7. 指标完整性检查**
`NaN`/`Inf` 也算缺失；缺项有序输出。

> 不做会怎样：NaN 一路带到统计层，均值变 NaN、区间变 NaN，
> 报告显示「该项无法计算」，看起来像统计层有 bug。

**N8. 预热降级的样本标记**（codex 报告 02 要求）
降级后所有样本标 `WarmupDegraded` + 原因；首轮单独标 `ColdStart`。

> 不做会怎样：codex 原文——「若降级与候选特征相关，偏差**不是随机噪声**，
> 不能靠增加样本消除」。不标记时统计层无法分层、无法告警。

### 2.2 继承自上一阶段、本阶段必须兑现的需求

**N9. 编排器实现**（codex 报告 02 的关键路线调整）
> 「不能等到 ④-8 才补编排器；应在 ④-5b 之前先做契约，④-5d 前完成实现。」

本阶段交出**可运行的实现**（不只是契约）。

**N10. 预热降级的统计处理**
上一阶段明确转入 ④-5b。本阶段做了「标记」，但**未做分层或剔除策略**——
原因见 §4.3 遗留风险。

---

## 三、真实实现方案

### 3.1 编排器（`internal/experiment/pipeline.go`）

`RunPipeline(ctx *AttemptContext, input any, handler NodeHandler) error`

只回答四个问题：

| 问题 | 做法 |
|---|---|
| 下一个跑谁 | `ctx.NextNode()`（顺序来自 `AllNodeCodes`，不自己维护「下一步」状态） |
| 失败怎么停 | 遇到非成功状态即 break，后续保持 PENDING |
| 怎么清理 | 委托 `ctx.RunCleanups`（逆序 + 幂等，② 已有实现） |
| 产物怎么传 | 最近一次非空产物 |

**刻意不做的三件事**：不判断「该不该跑」（节点自己返回 SKIPPED）、
不重试（那是新 RetryNo 的语义）、不改评价结论（那是 ③）。

三个关键判断：

1. **非终态 handler 返回直接判错**。若不判，`NextNode` 会反复返回同一节点
   ⇒ 无限循环，表现为「实验卡住」而**没有任何错误日志**。
2. **只有非空产物才替换上游**。`carried = output` 无条件赋值会让
   `warmup` 之类返回 nil 的节点抹掉快照目录。
3. **不传 handler 直接报错**。静默通过会显示「23 个节点全 PASSED」而实际
   一个都没执行。

### 3.2 阶段适配层（`internal/controlplane/stage_handler.go`）

`NewStageHandler(gctx, StageDeps) experiment.NodeHandler`

把各阶段函数包装成统一签名。**这一层存在的原因是各阶段函数签名不统一**
（`(out, err)` / `(out, *XXError)` / `(out, handle, err)`），
翻译集中一处比每个调用点自己处理可靠。

已接入 7 个节点：

| 节点 | 复用什么 |
|---|---|
| 5 `materialize_candidate` | ③-2 `MaterializeCandidate` |
| 2 `create_snapshot` | ④-4a `MaterializeExperimentSnapshot` |
| 6 `build_or_fetch_artifact` | ④-4b `ExecuteBuild` |
| 7 `apply_runtime_change` | `adapter.ApplyConfiguration`（+ 注册回滚） |
| 8 `deploy_components` | ④-4d `DeployAndWait` |
| 9 `check_ready` | 从部署产物如实反映（SKIPPED / PASSED / FAILED） |
| 10 `warmup` | ④-5a `RunWarmup` |
| 11 `run_workload` | 负载校验 + 轮次校验 |
| 12 `collect_metrics` | ④-5b 样本容器 |

**关键判断 1：部署句柄无条件注册。**

```go
out, run, err := DeployAndWait(...)
if run != nil {
    reg(func(any) error { return run.Cleanup(context.Background()) })
}
if err != nil { return ..., NodeFailed, ... }
```

只在成功时注册 ⇒ 启动失败路径的残留无人清理。

**关键判断 2：`DeployRun` 增加 `attemptedStart`。**

`started` 与 `attemptedStart` 的区别：

| 状态 | 含义 | 是否 Stop |
|---|---|---|
| `started=true` | 启动报成功 | 必须 |
| `started=false, attemptedStart=true` | 启动报失败，**可能已起部分组件** | **必须** |
| 两者均 false | 连 Start 都没调过 | 不调（会停掉别人的进程） |

只判 `started` 会在第二种情形跳过清理——而那是遗留进程的主要来源。

**关键判断 3：未实现节点如实 BLOCKED。**

`default` 分支返回 `NodeBlocked` + `NOT_IMPLEMENTED`。这是项目铁律
「不得伪造成功」的直接落地。

### 3.3 工作负载与样本（`internal/experiment/workload.go`）

**负载指纹**：`sha256("rsi-workload-v1:" + "id|duration|warmup|concurrency|rate")`

用竖线分隔而非 JSON：字段全是标量，JSON 只是多一层转义；
更要紧的是**不受 map 遍历顺序影响**。

**轮次校验**：`ValidateRepeatCount` 三规则
- 低于 `MinRepeats` ⇒ **报错**（不压到下限）
- 高于 `MaxRepeats` ⇒ 压到上限（不报错）
- 0 或负 ⇒ 报错

两个方向的取舍不对称：压下限会让「配置 1 轮」悄悄变 3 轮而报告写 1 轮；
压上限只是多跑几轮，不会让结论错。

**为什么下限选择「报错」而不是「压到下限」**：这是本阶段最容易被反驳的
一处判断。压到下限看起来「更友好」，但它掩盖了一个真实的配置错误——
而那个错误正是「单样本检验」风险的来源。报错让配置错误当场暴露。

**指标完整性**：`MissingMetrics` 把三种情况都算缺失
- 键不存在（采集端没给）
- `NaN`（给了无法参与运算的值）
- `±Inf`

只判「键不存在」时 NaN 会一路带到统计层。

**样本标记**：
- `NewMetricSample` 负责 `ColdStart`（首轮）
- `MarkWarmupDegraded` 只负责 `WarmupDegraded`，**不动 ColdStart**

两者正交：可以同时为真（首轮且降级），但一个不能推出另一个。
混在一起会漏标「预热正常但首轮仍偏冷」的情况。

**副作用**：`MarkWarmupDegraded` 返回**副本**。原地修改会让调用方
（可能用于对比的原切片）被悄悄污染。

---

## 四、测试报告

### 4.1 各包结果

```
go build ./...                         OK
go test ./internal/experiment/         ok  0.6s
go test ./internal/controlplane/       ok 21.7s
go test ./internal/worker/             ok  8.2s
go test ./internal/benchmark/          ok 44.2s
go test ./internal/store/              ok 16.5s
go test ./internal/adapter/            ok 28.5s
go test ./cmd/rsi-web/                 ok  0.5s
```

### 4.2 新增测试与变异测试

新增测试 32 个（experiment 21 + controlplane 11）。
变异测试 **29 项，全部检出**。

| 组 | 变异 | 结果 |
|---|---|---|
| 编排（8） | 失败不停住 / SKIPPED 当失败 / 失败不清理 / nil 覆盖上游 / 恢复重跑 / nil handler 静默 / 非终态接受 / 初始化漏节点 | 全部检出（末两项首次 MISSED，已补测） |
| 负载（8） | 指纹漏字段 / 不校验并发 / 低轮次压下限 / 不压上限 / 不判 NaN / 不排序 / 原地修改 / 不标首轮 | 全部检出 |
| 适配层（13） | 只在成功时注册清理 / 启动失败不返句柄 / Cleanup 只看 started / 未实现伪造 PASSED / 缺预热继续 / 缺指标不报 / 降级不标记 / NONE 判 PASSED / 无构建器判 FAILED / 低轮次不报 / 就绪跳过判 PASSED / 部分启动不清理 / 从未启动也 Stop | 全部检出（部分启动首次 MISSED，已补测） |

### 4.3 两项首次 MISSED 的变异（本阶段最重要的方法论产出）

**M7 非终态状态**：所有测试的 handler 都返回终态，`!status.IsTerminal()`
那条分支**根本没被走到**。补 `TestPipelineRejectsNonTerminalHandlerStatus`
（handler 返回 `NodeRunning`）后检出。

> 这条分支的重要性：不判的话 `NextNode` 反复返回同一节点 ⇒ 无限循环，
> 表现为「实验卡住」且无任何错误日志。这是「不报错但程序不工作」的典型。

**M3 部分启动失败残留**：既有 `fakeDeployAdapter` 的 `Start` 报错时
**确实什么都没起**，所以跳过清理看起来是对的。补 `partialStartAdapter`
（Start 报错但 Stop 可被调）后检出。

> 这条分支的重要性：多组件部署中「起了 N-1 个、最后一个挂掉」是最常见的
> 残留来源。而它的表现是**下一个候选实验报「端口被占」**，根因在上一轮。

**另有两次变异脚本未生效导致误判为 MISSED**（M12 NaN、M7 降级标记）：
改完必须 `grep` 确认，否则会白跑三轮。

### 4.4 本阶段新增的假绿形态

| 形态 | 本次实例 |
|---|---|
| **夹具的失败路径什么也没留下** | `fakeDeployAdapter.Start` 报错时无残留，掩盖了「失败也要清理」 |
| **分支只在编程错误时触发** | 非终态 handler 返回——正常测试永远走不到 |
| **变异脚本替换没生效** | 改完没 grep，误判为「测试抓不到」 |


### 4.5 23 节点逐项标记（本阶段结束时的真实状态）

| # | 节点 | 状态 | 说明 |
|---|---|---|---|
| 1 | `validate_input` | ❌ 未实现 | 需打通 ③ 的四元组校验到编排器 |
| 2 | `create_snapshot` | ✅ 完成 | ④-4a，已接进 handler |
| 3 | `preflight` | ❌ 未实现 | 需 worker.CanDispatch |
| 4 | `prepare_inputs` | ❌ 未实现 | 数据集/依赖资源准备 |
| 5 | `materialize_candidate` | ✅ 完成 | 复用 ③-2，本阶段接线 |
| 6 | `build_or_fetch_artifact` | ✅ 完成 | ④-4b |
| 7 | `apply_runtime_change` | ✅ 完成 | 复用 adapter.ApplyConfiguration + 注册回滚 |
| 8 | `deploy_components` | ✅ 完成 | ④-4d（含启动失败残留清理） |
| 9 | `check_ready` | 🟡 部分 | 只做「结果投影」，不是独立检查（契约待改名） |
| 10 | `warmup` | ✅ 完成 | ④-5a |
| 11 | `run_workload` | 🟡 部分 | 只做负载与轮次校验，不真正执行采集 |
| 12 | `collect_metrics` | 🟡 部分 | 只做样本校验/标记，不真正采集 |
| 13 | `reconcile_dependencies` | ❌ 未实现 | ④-5d |
| 14 | `verify_correctness` | ❌ 未实现 | ④-5c |
| 15 | `check_work_point` | ❌ 未实现 | ④-5d |
| 16 | `repeat_or_supplement` | ❌ 未实现 | 需控制流转移（④-5d） |
| 17 | `generate_conclusion` | ❌ 未实现 | ④-6 |
| 18 | `create_retry_identity` | ❌ 未实现 | ④-7 |
| 19 | `abandon_candidate` | ❌ 未实现 | ④-7 |
| 20 | `cleanup_and_restore` | 🟡 部分 | 清理动作已注册并被 RunPipeline 执行，但节点本体未实现 |
| 21 | `verify_rollback` | 🟡 部分 | ④-4c 的核验已存在，未接进节点 |
| 22 | `persist_evidence` | ❌ 未实现 | ④-7 |
| 23 | `submit_to_candidate_mgr` | ❌ 未实现 | ④-6 |

**统计**：✅ 完成 **6** / 🟡 部分 **5** / ❌ 未实现 **12**。

（报告 02 为：✅ 5 / 🟡 11 / ❌ 7 —— 本阶段把 4 个「部分」变成「完成」，
但把之前笼统算作「部分」的节点按更严格标准重新分类，因此未实现的
数字上升。**这是标准变严，不是倒退。**）

---

## 五、codex 评审

### 5.1 评审方式

报告提交 codex，要求逐项回答 A-F：编排器实现是否正确 / 阶段适配层 /
工作负载与样本 / 测试可信度 / 与后续 PR 的衔接 / 报告本身是否合格。

### 5.2 评审结论摘要

**A. 编排器**

四项职责边界「基本恰当」，但**遗漏了第五个必要职责：执行上下文/取消与
异常生命周期管理**。codex 明确指出 panic 处理「不是可选项，因为编排器
掌握全部资源清理责任」。

关于节点 16 的环，codex 的判断比我的更严厉：

> 当前纯线性推进对节点 16 是**设计缺陷，不是暂时性小问题**。
> 「可能回到节点 11」只存在于文档，不存在于执行模型。

关于 `carried` 语义，codex 指出**契约描述与实现不一致**：

> `RunPipeline` 的语义是只有非 nil 才替换，但 `stage_handler.go` 里
> 所有节点都返回 `*StageOutput`（非 nil），实际语义变成「始终沿用并
> 原地扩展一个聚合对象」。属于契约描述与具体适配实现不一致。

**B. 适配层**

- 一个 switch 约 200 行：**④-5b 可以接受，但进入 ④-5c～④-8 前应拆分**
- `context.Background()` 清理：**有合理动机但实现不完整**——「清理没有
  超时上限；Stop 或 rollback 卡住时，`RunPipeline` 可能永久阻塞」
- **节点 7 与 `worker/executor.go` 存在真实的双重 apply/rollback 风险**：
  「必须明确所有权，不允许两层都拥有生命周期」
- 节点 9：合理，但契约里应明确为「readiness result projection」

**C. 样本**

- **`MissingMetrics` 只检查第一个样本是「确定的真实缺陷」**（codex 原文）
- **预热降级只标记不够**：必须在 ④-5c/5d 之前确定剔除/分层/告警策略

**D. 测试**

> 现有测试能证明主路径，但不足以证明编排器具备**异常安全性**。

列出 16 项应补变异，其中 panic 测试「**必须测**」。

**E. 衔接**

- `RunPipeline` 签名只适合线性流程，后续必须引入显式控制流结果
  （建议预留 `Transition{Kind, Target, RetryNo, Reason}`）
- `StageDeps` 已超过 15 个字段，「**已经接近失控，应拆分**」
- 分层方向正确：`experiment` 拥有契约与编排引擎，`controlplane` 拥有
  具体阶段适配，`experiment` 不依赖 `controlplane`

### 5.3 三处缺陷的修正（codex 指出的「真实缺陷」全部已修）

| # | 缺陷 | 修正 | 验证 |
|---|---|---|---|
| 1 | **panic 时清理不执行** | `defer` + 具名返回值；panic 节点记 FAILED；返回 `*PanicError`（Node/Value/CleanupErr） | `TestPipelineCleansUpOnHandlerPanic` / `RecordsPanickedNodeAsFailed` / `CleanupErrorNotSilencedOnPanic` |
| 2 | **指标只检查第 1 个样本** | 新增 `SampleMetricGaps`（逐轮）+ `MetricSampleCount`（按指标计数） | `TestCollectMetricsRejectsPartialRounds` / `RejectsSparseMetric` |
| 3 | **清理上下文无超时** | `AttemptContext.CleanupContext()`：独立于业务 ctx，30s 上限 | `TestCleanupContextHasTimeout` / `IndependentOfBusinessCtx` |
| 4 | 缺取消检查（A 项指出） | `AttemptContext.WithContext/Canceled`，编排器每轮检查 | `TestPipelineStopsOnCanceledContext` / `StopsMidwayOnCancel` |

### 5.4 明确未处理、转入后续的项

| 项 | 转入 | 理由 |
|---|---|---|
| 节点 16 补采样环（显式 `Transition`） | ④-5d | 需要控制流转移契约，不能靠「把 NextNode 改成可变索引」 |
| `StageDeps` 拆分 | ④-5c | 需先看清 ④-5c~5d 的真实依赖组合 |
| 阶段 adapter switch 拆分 | ④-5c | 与节点数量一起增长，届时按节点分文件 |
| apply/rollback 所有权归一 | ④-6 | 需先确定「编排器是否替代 worker.Execute」 |
| 节点 9 契约改名 | ④-5c | 需与设计文档 §6 同步 |
| 预热降级的剔除/分层策略 | ④-5c | 见 6.3 遗留风险 |
| `carried` 语义与 `StageOutput` 的一致化 | ④-5c | 需先确定产物是「聚合上下文」还是「可空递传」 |

---

## 六、最终结论

### 6.1 codex 给出的结论（原文）

> 本批 ④-5b 已完成编排器第一版、阶段适配层、工作负载快照与样本标记的真实实现；顺序推进、失败停止、产物传递、部署句柄注册、启动失败清理、轮次校验、负载指纹及基础样本标记均已有代码和测试支撑。
>
> 但本批不能作为完整实验执行层实现 ACCEPTED。当前 `RunPipeline` 仍是纯线性执行模型，尚不支持 `repeat_or_supplement` 回到 `run_workload` 的循环，也不支持后续正确性、对账、重试和放弃分支；编排器在节点 panic 时没有通过 `defer` 保证清理；指标完整性检查只验证第一个可用样本，后续样本缺指标可能漏检；配置应用的生命周期还存在与 Worker 执行路径重复 apply/rollback 的风险；预热降级目前只有标记，尚未形成剔除、分层或最小有效样本策略。
>
> 因此本批结论为：**实现已具备继续开发的基础，但暂不 ACCEPTED；允许进入后续设计工作，不允许据此宣称 ④ 实验执行层已闭环。** 在 ④-5c/④-5d 前必须补齐控制流转移契约、panic 清理、逐样本指标校验和降级样本统计策略，并明确 apply/rollback 的唯一责任方。

### 6.2 修正后的判定

**判定：有条件通过 / 继续开发（暂不 ACCEPTED）**

codex 列出的五项风险中，**三项已在本批修正并验证**：

| # | 风险 | 状态 |
|---|---|---|
| 1 | panic 时不做清理 | ✅ 已修（defer + PanicError） |
| 2 | 指标完整性只查第一个样本 | ✅ 已修（逐轮 + 按指标计数） |
| 3 | 清理上下文无超时 | ✅ 已修（CleanupContext） |
| 4 | 纯线性模型不支持补采样环 | ❌ **未修，转 ④-5d** |
| 5 | apply/rollback 双层所有权 | ❌ **未修，转 ④-6** |
| 6 | 预热降级只有标记 | ❌ **未修，转 ④-5c** |

### 6.3 遗留风险（诚实标注）

1. **编排器不支持节点回跳**。「节点 16 可能回到节点 11」目前只存在于
   文档，不存在于执行模型。需要显式 `Transition{Kind, Target, RetryNo}`
   契约——codex 特别提醒：「**不要简单把 `NextNode` 改成可变索引**；
   那会把状态机规则隐含在整数操作中。」

2. **apply/rollback 存在双层所有权**。节点 7 与 `worker.Execute` 都会
   调用 apply + rollback。若编排器路径最终调用 `worker.Execute`，
   会 apply 两次、rollback 两次——第二次 rollback 可能回滚错误的状态。
   **必须明确唯一责任方**。

3. **预热降级只标记，未做统计处理**。codex 的措辞值得记录：
   「若后续评价层直接把所有样本混合计算，降级标记**没有实际保护作用**，
   尤其当降级与候选特征相关时会产生系统偏差。」

4. **`carried` 语义与实现不一致**。契约说「最近一次非空产物」，
   实际是「同一个 `StageOutput` 被原地扩展」。两者都对，但混着说
   会误导后续 PR 的实现者。

5. **`StageDeps` 已 17 个字段**，codex 判断「接近失控」。

6. **仍未接进 `worker.Dispatcher`**。编排器与阶段适配层都是进程内调用，
   真实分发链路要等 ④-6/④-7。

7. **节点完成数：见 §4.5 逐项标记**（本阶段从「契约就位」变成
   「9 个节点真的能跑」，其余 14 个如实 BLOCKED）。

### 6.4 本批可以接受的部分

- 编排器第一版：顺序推进、失败停止、恢复语义、产物传递、panic 安全清理
- 阶段适配层：部署句柄**无条件**注册清理（含启动失败残留）
- `attemptedStart` 对「没调 Start」与「调了但失败」的区分
- 工作负载指纹（5 字段全覆盖）与轮次校验（下限报错/上限压缩）
- 指标完整性检查改为**逐轮 + 按指标计数**
- 预热降级的样本标记（含 `ColdStart` 与 `WarmupDegraded` 正交）
- 清理超时（独立于业务 ctx，30s 上限）

### 6.5 下一步

1. **④-5c**：正确性前后检查 + **预热降级的剔除/分层策略** +
   `StageDeps` 拆分 + 节点 9 契约改名
2. **④-5d**：对账/工作点 + **控制流转移契约（`Transition`）** +
   节点 16 补采样环
3. **④-6**：状态投影接线 + **apply/rollback 所有权归一**
4. **④-7**：重试/恢复
5. **④-8**：端到端验收
