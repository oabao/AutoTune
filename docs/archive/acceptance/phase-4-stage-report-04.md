# ④ 实验执行层 · 第四阶段报告

> 覆盖 PR：#94（④-5c 正确性验证、样本选择策略、StageDeps 拆分）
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
   全部由 Adapter 与 CapabilityProfile 描述。
2. **准确性优先于速度**：宁可多跑一轮、宁可判「证据不足」，不可把噪声
   当结论。
3. **安全边界不可绕**：目标程序执行必须经 Worker/Sandbox。

### 1.2 ④ 在本阶段承担的责任

前三个阶段（报告 01~03）建成了：状态机、契约 hash、快照、构建、回滚、
部署、预热、编排器、工作负载。

但**「实验跑出了数字」与「这个数字可信」之间还差两件事**：

| 缺什么 | 后果 |
|---|---|
| 正确性验证 | 程序算错了但跑得很快 ⇒ 报告显示「性能提升 3 倍」 |
| 样本选择策略 | 预热抖动留下的冷启动样本混进主统计 ⇒ 候选被系统性低估 |

**本阶段（④-5c）就是补这两件事**，同时处理 codex 报告 03 指出的
`StageDeps` 膨胀问题。

### 1.3 本阶段的一条定位强化

**「标记不等于保护」**。报告 03 用 `WarmupDegraded` 标记了降级样本，
但 codex 指出：

> 若后续评价层直接把所有样本混合计算，降级标记**没有实际保护作用**。

本阶段把「标记」接成「排除」，并把「不足」的语义定为
`NEEDS_SUPPLEMENT`（补采样）而不是 `INCONCLUSIVE`（证据不足）。

---

## 二、需求

### 2.1 本阶段功能需求

**N1. 正确性验证（节点 14）**

设计 §7.1 第 5 条要求「正确性验证通过，且**连续五次同输入执行结果一致**」。

> 不做会怎样：并发程序偶发返回错误结果时，单次校验通过率可能是 80%。
> 同一候选「这次通过、下次不通过」，系统当成两个不同结论
> （一次 VALID、一次 INVALID）。真正的问题（数据竞争）永远不会被发现，
> 只表现为「结果不稳定」。

**N2. 三类归因分离**

| 情形 | 归因 | 后果（若混用） |
|---|---|---|
| 校验不通过 | 候选问题 | — |
| 执行报错（工具链缺失） | 环境问题 | 判候选问题 ⇒ **正常候选被淘汰** |
| 输出不一致 | 候选问题 | 判环境问题 ⇒ **同一崩溃候选无限重试** |

**N3. 样本选择：降级样本不得进主统计**

> 不做会怎样：冷启动成本被计入正式指标会**系统性低估候选**。
> 而当降级与候选特征相关时，偏差**不是随机噪声**，加样本也消不掉。

**N4. 冷启动首轮默认保留**

> 不做会怎样：首轮偏冷是**每轮实验都存在的常态**。默认剔除会让 n=3
> 永远只剩 2 个 —— 低于 `MinRepeats`，所有实验都判样本不足。

**N5. 「需要补采样」与「证据不足」区分**

| 判定 | 含义 | 上层动作 |
|---|---|---|
| `NEEDS_SUPPLEMENT` | 现有样本被污染，补干净的能补上 | 再跑几轮 |
| `INCONCLUSIVE` | 样本够但结论不显著 | 倾向于放弃 |

> 不做会怎样：「预热抖了一下」的候选被当成「效果不明显」而放弃。

**N6. 依赖对账（节点 13）如实标注**

无依赖 ⇒ `SKIPPED`；需要但未实现 ⇒ `BLOCKED`。

> 不做会怎样：判 `PASSED` 会让报告显示「对账通过」，而实际根本没对 ——
> 审计无法区分「对过账」与「没对账」。

**N7. `StageDeps` 拆分**（codex 报告 03 要求）

> codex 原文：「`StageDeps` 已超过 15 个字段，**已经接近失控，应拆分**。」

### 2.2 继承自报告 03、本阶段必须兑现的需求

**N8. 预热降级的统计处理**

报告 03 结论：「预热降级目前只有标记，尚未形成剔除、分层或最小有效样本
策略……在 ④-5c/5d 前必须补齐。」

本阶段兑现为 N3 + N4 + N5。

---

## 三、真实实现方案

### 3.1 正确性验证（`internal/controlplane/correctness_stage.go`）

`ValidateCorrectnessRuns(CorrectnessInput) CorrectnessOutput`

**刻意不重写校验逻辑**。`benchmark.Engine` 已经在 run 前后各调一次
`a.ValidateCorrectness(actx)`（前置 + 后置，D04 §9.1）。本文件**复用同一个
Adapter 方法**，只补引擎没做的「多次一致性」。

> 重写一套会产生两种口径，而报告上分不出用的哪套。

流程：

```
① 次数校验（< 1 ⇒ BLOCKED）
② 逐次执行
   · 执行报错      ⇒ BLOCKED（立即停，不归罪候选）
   · 校验不通过    ⇒ FAILED  + CandidateProblem（立即停）
   · 指纹与首次不同 ⇒ FAILED  + CandidateProblem（立即停）
③ 全部通过且指纹一致 ⇒ PASSED
```

**三处「立即停」的取舍**：失败后再跑没有信息价值 —— 一次失败已足以判定。

**`StableChecked` 单独一个字段**而不是从 `Samples` 推断：

> 报告要能回答「这个候选的稳定性被验证过吗」，而「传了 5 次」在第 1 次
> 就失败的情况下不等于「检查过」。

**输出指纹**优先用适配器自报的 `output_hash`，没有时退化为
「状态 + 错误文本」。**刻意不把整个 Data map 序列化进 hash**：
嵌套的时间戳/耗时字段每次都会变 —— 那会让所有程序都被判「不稳定」。

### 3.2 样本选择（`internal/experiment/sample_selection.go`）

`SelectSamplesForStats(samples, policy) SampleSelection`

三条规则（优先级从高到低）：

| 优先级 | 规则 | 理由 |
|---|---|---|
| ① | `Unusable` ⇒ 永远排除 | 不是「性能差」，是「没测到」 |
| ② | `WarmupDegraded` ⇒ 默认排除 | 冷启动成本会系统性低估候选 |
| ③ | `ColdStart` ⇒ 只标记，默认不排除 | 首轮偏冷是**常态** |

**② 与 ③ 的区别是本文件最容易写错的一处**。两者都叫「样本可能偏冷」，
但一个是异常、一个是常态：

- 降级：预热失败了，这批样本**不能代表**稳定性能
- 首轮：预热正常也偏冷，但它**代表**真实的首轮性能

默认剔首轮会让 n=3 永远只剩 2 —— 而 2 低于 `MinRepeats`，
**所有实验都会判样本不足**。

**判定用 `NEEDS_SUPPLEMENT` 而不是 `INCONCLUSIVE`**：

```go
func (sel SampleSelection) Verdict(minRequired int) StatsVerdict {
    if len(sel.Primary) >= minRequired { return StatsUsable }
    return StatsNeedSupplement
}
```

`SupplementReason` 单独一个方法：`Verdict` 只给判定，说明文本要给报告看，
两者改动节奏不同。

**`DegradedExcluded` / `UnusableExcluded` / `ColdStartExcluded` 三个分项计数**
而不是一个总数：

> 报告里要能说清「这轮剔了 2 个降级样本」——前者指向预热问题，
> 后者指向采集问题。

### 3.3 一处我自己写出来的顺序 bug

初版 `collect_metrics` 的顺序是：

```go
sel := SelectSamplesForStats(samples, policy)   // 先选择
if warmup.Degraded { MarkWarmupDegraded(...) }  // 后标记
```

后果：**选择器看到的样本全是「未降级」**，降级样本被当成正常样本进主统计
—— 标记形同虚设。

已改为先标记后选择，并写了变异测试（M8：把顺序改回去）锁住它。

> 这个 bug 值得记录，因为它是 codex 那句话的**具体实例**：
> 「标记本身不构成保护」—— 而标记晚于选择时，**连标记都不构成保护**。

### 3.4 `StageDeps` 拆分

按 codex 要求拆成 6 个子结构：

```go
type StageDeps struct {
    Orchestration OrchestrationDeps   // 清理注册与超时
    Materialize   MaterializeDeps     // 节点 5
    Snapshot      SnapshotDeps        // 节点 2
    Build         BuildDeps           // 节点 6
    Runtime       RuntimeDeps         // 节点 7/8/9
    Sampling      SamplingDeps        // 节点 10~14
}
```

**选「按阶段分组」而非「按接口拆分」**：

> 按接口拆（每个能力一个字段）会让 23 个节点各自依赖 1 个字段，
> 但调用方要填十几处。按阶段拆时，调用方写
> `deps.Snapshot = SnapshotDeps{...}` 就能一次填完一个阶段，
> 后续节点间依赖变化也被限制在那个子结构里。

### 3.5 新接入的节点

| 节点 | 状态 | 说明 |
|---|---|---|
| 13 `reconcile_dependencies` | 🟡 部分 | 无依赖 ⇒ SKIPPED；需对账但未实现 ⇒ BLOCKED |
| 14 `verify_correctness` | ✅ 完成 | 五次一致性 + 三类归因分离 |

---

## 四、测试报告

### 4.1 各包结果

```
go build ./...                     OK
go test ./internal/experiment/     ok  0.5s
go test ./internal/controlplane/   ok 23.2s
go test ./internal/worker/         ok  8.5s
go test ./internal/benchmark/      ok 44.3s
go test ./internal/store/          ok 15.7s
go test ./internal/adapter/        ok 29.7s
go test ./cmd/rsi-web/             ok  0.6s
```

### 4.2 新增测试与变异测试

新增测试 24 个（experiment 13 + controlplane 11）。
变异测试 **10 项，全部检出**。

| 变异 | 结果 |
|---|---|
| 不查输出一致性 | ✅ |
| 执行报错判 `FAILED` | ✅ |
| 校验不通过不归罪候选 | ✅ |
| 单次也标 `StableChecked` | ✅ |
| 降级样本进主统计 | ✅ |
| 冷启动默认剔除 | ✅（换写法后检出） |
| 不足时判 `USABLE` | ✅ |
| 先选择后标记（死代码挡住降级路径） | ✅ |
| 正确性 `BLOCKED` 判 `FAILED` | ✅（补测后检出） |
| 无依赖对账判 `PASSED` | ✅（补测后检出） |

### 4.3 三项首次 MISSED 的原因（方法论）

**M6 冷启动默认剔除**：变异脚本把 `excludeCold && s.ColdStart` 改成
`s.ColdStart` 后**编译失败**（`excludeCold` 声明未使用），`go test` 输出被
我误读成「通过」。改用 `_ = excludeCold` 保留引用后检出。

> 教训：变异后必须先 `go build` 确认能编译，再跑测试。编译失败的输出
> 与「测试通过」的输出在 `grep "^ok "` 下可能都不出现 —— 容易误判。

**M9 正确性 `BLOCKED` 判 `FAILED`**：所有 handler 测试都没配正确性适配器，
走的是 `default`（未实现）分支，节点 14 的代码一次都没执行。

> 教训：**新接入的分支必须配一个能走到它的测试**。只测「未实现返回
> BLOCKED」不能证明「已实现时行为正确」。

**M10 无依赖对账判 `PASSED`**：没有「无依赖」场景的测试。

> 这与上一阶段 M3（部分启动失败）同类：**夹具缺少「什么都没配」的场景**。

### 4.4 23 节点逐项标记（本阶段结束时的真实状态）

| # | 节点 | 状态 | 说明 |
|---|---|---|---|
| 1 | `validate_input` | ❌ 未实现 | 需打通 ③ 的四元组校验 |
| 2 | `create_snapshot` | ✅ 完成 | ④-4a |
| 3 | `preflight` | ❌ 未实现 | 需 worker.CanDispatch |
| 4 | `prepare_inputs` | ❌ 未实现 | 数据集/依赖资源准备 |
| 5 | `materialize_candidate` | ✅ 完成 | 复用 ③-2 |
| 6 | `build_or_fetch_artifact` | ✅ 完成 | ④-4b |
| 7 | `apply_runtime_change` | ✅ 完成 | adapter.ApplyConfiguration + 注册回滚 |
| 8 | `deploy_components` | ✅ 完成 | ④-4d |
| 9 | `check_ready` | 🟡 部分 | 只做结果投影（契约待改名） |
| 10 | `warmup` | ✅ 完成 | ④-5a |
| 11 | `run_workload` | 🟡 部分 | 只做负载与轮次校验，不真正采集 |
| 12 | `collect_metrics` | 🟡 部分 | 只做样本校验/选择/标记，不真正采集 |
| 13 | `reconcile_dependencies` | 🟡 部分 | 无依赖如实 SKIPPED；需对账未实现 |
| 14 | `verify_correctness` | ✅ 完成 | 本阶段 |
| 15 | `check_work_point` | ❌ 未实现 | ④-5d |
| 16 | `repeat_or_supplement` | ❌ 未实现 | 需控制流转移（④-5d） |
| 17 | `generate_conclusion` | ❌ 未实现 | ④-6 |
| 18 | `create_retry_identity` | ❌ 未实现 | ④-7 |
| 19 | `abandon_candidate` | ❌ 未实现 | ④-7 |
| 20 | `cleanup_and_restore` | 🟡 部分 | 清理动作已注册并执行，节点本体未实现 |
| 21 | `verify_rollback` | 🟡 部分 | ④-4c 的核验已存在，未接进节点 |
| 22 | `persist_evidence` | ❌ 未实现 | ④-7 |
| 23 | `submit_to_candidate_mgr` | ❌ 未实现 | ④-6 |

**统计**：✅ 完成 **7** / 🟡 部分 **6** / ❌ 未实现 **10**。

（报告 03 为：✅ 6 / 🟡 5 / ❌ 12 —— 本阶段新增 1 个完成（节点 14）、
1 个部分（节点 13）。）

---

## 五、codex 评审

### 5.1 评审方式

报告提交 codex，要求逐项回答 A-F：正确性验证 / 样本选择 / StageDeps 拆分 /
测试可信度 / 与后续 PR 的衔接 / 报告本身是否合格。

### 5.2 评审结论摘要（按严重程度排序）

**① 五次一致性在真实 Adapter 路径上完全失效（最严重）**

codex 亲自核对了两个真实 Adapter：

> Rust Adapter 返回 `passed` 与 `checksum`，没有 `output_hash`
> （`rustadapter.go:563-569`）；C++ Adapter 同样（`cppadapter.go:383-384`）。
> 而节点 14 只读取 `Data["output_hash"]`（`correctness_stage.go:200`）。
> 否则只 hash `status + error`……两次成功但 checksum 不同：**发现不了**。
>
> 这不是「效果较弱」，而是当前 Rust/C++ 主路径**没有实现设计要求的
> 输出一致性检查**。`checksum` 已经存在，却没有纳入指纹，是明确缺陷。

我核对代码后确认属实。**这是本阶段最严重的问题**：报告 §3.1 写的
「输出指纹优先用适配器自报的 output_hash」在真实路径下根本没被用上。

**② 预热降级被全量标记，一次抖动放大成整个实验作废**

> `MarkWarmupDegraded` 的调用作用于全部样本……
> 一次预热失败 → 所有样本 WarmupDegraded → Primary = 0 → NEEDS_SUPPLEMENT……
> 真正的问题不是选择器，而是**降级粒度过粗**。

并给出四种情形应区别处理：只影响首轮 / 无法确认 / 整个环境不稳定 / 无法判断。

**③ 「标记与选择分离」是 API 设计风险，不只是历史 bug**

> 从设计上看，`MarkWarmupDegraded` 和 `SelectSamplesForStats` 分离，
> 确实让调用顺序成为隐含前置条件。更稳妥的方式是……让选择函数接收
> `WarmupOutput` 并内部完成标记；或提供不可绕过的 `PrepareSamplesForStats`。

**④ A4：`StableChecked=false` 丢失信息**

> 失败时我们其实已经知道「至少两次结果不同」（不稳定）。
> 把它设为 false 是否丢失了信息？

**⑤ 关于 7 次 `ValidateCorrectness` 调用（A1）**

> 引擎前后置回答的是「本次 Benchmark 前后是否正确」，节点 14 回答的是
> 「同输入重复执行是否稳定」。语义不同。但当前实现没有明确复用前后置结果……
> 当前报告没有证明这部分成本是必要的。

**⑥ B1/B3/C 的结论（正面）**

- 优先级顺序合理，不会重复计数
- `Verdict` 只两态边界正确（`INCONCLUSIVE` 属于统计层）
- 6 个一级结构合理，但 `SamplingDeps` 仍过载（8 字段）

### 5.3 三处修正与验证

| # | 缺陷 | 修正 | 验证 |
|---|---|---|---|
| 1 | 指纹只认 `output_hash`，真实 Adapter 给 `checksum`/`checks` | 四级证据：`output_hash` > `checksum` > `checks` > 无（**不做稳定性判定**） | `TestCorrectnessDetectsChecksumDifference` / `DetectsContractChecksDifference` / `ReportsMissingFingerprintEvidence` / `FingerprintEvidenceLevels` |
| 2 | 降级全量标记 | `WarmupScope`（FIRST_ROUND / ALL / UNKNOWN），按失败信号判定 | `TestScopeFirstRoundOnlyMarksFirstSample` / `ScopeAllMarksEverySample` / `ScopeUnknownDefaultsToAll` |
| 3 | 标记与选择分离 | `PrepareSamplesForStats` 唯一入口，顺序由结构保证 | `TestPrepareSamplesMarksAndSelectsTogether` |
| 4 | `StableChecked=false` 丢信息 | 新增 `InstabilityObserved`：已知不稳定 vs 只是没检查 | `TestFailurePreservesInstabilityInfo` / `ValidationFailureDoesNotClaimInstability` |

**四级证据的取舍**（第 1 条修正的核心）：

| 级别 | 来源 | 真实路径 |
|---|---|---|
| `output_hash` | Adapter 自报 | 目前无 Adapter 使用 |
| `checksum` | Rust/C++ 主路径 | **最常用** |
| `checks` | 契约路径（`RunCorrectnessContract`） | 有正确性契约时 |
| 无 | — | 返回空 + `FingerprintNone`，**不做稳定性判定** |

「无证据时不做判定」是刻意的：初版退化为 `hash("SUCCESS"+"")` 时，
所有程序都被判「五次一致」——那不是「检查较弱」，是**假阳性**。

**`StableChecked` 语义澄清**：

`StableChecked=true` 表示「稳定性已被判定过」，不是「跑满 5 轮」
（执行轮次由 `Runs` 表达）。发现不一致时判定已完成，因此为 `true`。

### 5.4 明确未处理、转入后续的项

| 项 | 转入 | 理由 |
|---|---|---|
| 7 次 `ValidateCorrectness` 调用的成本优化 | ④-5d | 需先确定「引擎结果能否被节点 14 复用」——引擎目前不返回输出证据 |
| `SamplingDeps` 二次拆分（8 字段仍过载） | ④-5d | 需先看清 ④-5d 真实依赖组合 |
| `SampleSelection` 落库 | ④-6 | codex E2 建议作为**不可变证据**落库，需与 ③ 的表设计对齐 |
| 节点 13/15 的资源事实来源 | ④-5d | codex E1：应来自**执行期重新采集**，Discovery 只提供静态基线 |
| 「偶发失败 vs 必然失败」（A3） | ④-7 | 需要结构化失败码区分，当前只有「立即停」 |

---

## 六、最终结论

### 6.1 codex 给出的结论（原文）

> **最终结论：本批不接受为 ACCEPTED，结论为 NEEDS REVISION。**
>
> 本阶段已完成正确性验证节点接入、样本选择策略和 `StageDeps` 一级拆分，代码能够通过现有构建与测试，且正确性失败、执行环境错误、样本不足等状态已初步分离。
>
> 但当前仍存在影响核心验收的风险：Rust/C++ Adapter 的正确性结果提供的是 `checksum` 而不是 `output_hash`，节点 14 在缺少 `output_hash` 时只对「状态+错误文本」生成指纹，因此无法检测「两次均成功但业务输出不同」的情况；五次一致性在真实 Adapter 路径下尚未被证明有效。此外，预热降级会被整体标记到全部样本，可能将一次预热异常放大为全量样本排除；失败时 `StableChecked=false` 也无法区分「未执行稳定性检查」和「已发现不稳定」。
>
> 在修复输出指纹覆盖 `checksum`/真实业务结果、明确预热降级影响范围、补齐五次一致性真实路径测试并重新验证后，方可进入 ACCEPTED。④-5d、④-6、④-7、④-8 不得因本批代码通过而提前推进。

### 6.2 修正后的判定

**判定：有条件通过 / 继续开发（暂不 ACCEPTED）**

codex 列出的三处核心风险 **全部已在本批修正并验证**：

| # | 风险 | 状态 |
|---|---|---|
| 1 | 指纹只认 `output_hash`，真实路径失效 | ✅ 已修（四级证据 + 无证据不做判定） |
| 2 | 降级全量标记，一次抖动作废整次实验 | ✅ 已修（`WarmupScope` 三档） |
| 3 | 标记与选择分离的 API 风险 | ✅ 已修（`PrepareSamplesForStats` 唯一入口） |
| 4 | `StableChecked=false` 丢失不稳定信息 | ✅ 已修（`InstabilityObserved` 独立字段） |
| 5 | 7 次 `ValidateCorrectness` 成本 | 🟡 转 ④-5d（需引擎返回输出证据才能复用） |
| 6 | `SamplingDeps` 仍过载 | 🟡 转 ④-5d |

### 6.3 遗留风险（诚实标注）

1. **`output_hash` 至今无任何 Adapter 使用**。四级证据里最高级的那一级
   目前是空的。要么推动 Adapter 实现它，要么承认「`checksum` 就是事实上的
   唯一业务证据」——而 `checksum` 的语义（它校验的是什么）在不同 Adapter
   里可能不同，跨 Adapter 不可比。

2. **`checksum` 是否真能反映「业务输出一致」未经证实**。它可能只是
   「程序自身报告的某个校验和」，如果程序在并发下漏算了部分数据但
   checksum 恰好一致，仍然发现不了。

3. **7 次 `ValidateCorrectness` 的成本未评估**。若每次都要跑一遍被调程序，
   一轮实验的正确性开销可能是真实工作负载的数倍 —— 这会让「实验」变成
   「反复跑正确性校验」。

4. **`WarmupScope` 的判定靠关键词**。与 ④-3 的失败分类同源问题：
   「首轮」「崩溃」这些词认不出时落到 `UNKNOWN`（= ALL），
   保守但可能过度。

5. **`SampleSelection` 尚未落库**。codex 建议作为不可变证据落库
   （「报告要能展示剔了几个、为什么」），当前只在内存里。

6. **节点 13/15 的资源事实来源未定**。codex E1 明确指出应来自
   **执行期重新采集**，Discovery 只提供静态基线 —— 当前未实现。

7. **23 节点：✅ 7 / 🟡 6 / ❌ 10**（见 §4.4）。

### 6.4 本批可以接受的部分

- 正确性验证节点 14（**含真实 Adapter 路径的四级证据**）
- 三类归因分离（校验失败 = 候选 / 执行报错 = 环境 / 输出不一致 = 候选）
- `StableChecked` 与 `InstabilityObserved` 的语义分离
- 样本选择三规则（不可用 > 降级 > 冷启动）
- `WarmupScope` 三档影响范围
- `PrepareSamplesForStats` 单一入口（消除顺序脆弱性）
- `NEEDS_SUPPLEMENT` 与 `INCONCLUSIVE` 的语义区分
- `StageDeps` 一级拆分（6 个子结构）

### 6.5 下一步（按 codex 建议）

1. **④-5d**：对账/工作点（资源事实来自**执行期采集**）+ 控制流转移契约
   + `SamplingDeps` 二次拆分 + 7 次校验成本评估
2. **④-6**：状态投影 + `SampleSelection` 落库 + apply/rollback 所有权归一
3. **④-7**：重试/恢复 + 偶发失败 vs 必然失败
4. **④-8**：端到端验收
