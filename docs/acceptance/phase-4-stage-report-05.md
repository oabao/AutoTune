# ④ 实验执行层 · 第五阶段报告

> 覆盖 PR：#95（④-5d 控制流转移、执行期对账、工作点判定）
>
> 本阶段起，每份报告附一份**遗留项追踪表当前状态**
> （`docs/acceptance/phase-4-backlog.md`）—— 避免「记了但没做」。

---

## 一、平台定位

### 1.1 这个系统是什么

RSI 通用程序自动调优平台：给定一个程序和它的性能目标，平台自动提出优化
假设、构造候选变更、在隔离环境里反复实验、用统计检验判断「这个改动是不是
真的好」，并把验证过的结论沉淀回知识库。

三条贯穿全部设计的定位约束：

1. **通用**：不硬编码任何技术名（配置/构建/启动/指标全由 Adapter 描述）
2. **准确性优先于速度**：宁可多跑一轮、宁可判「证据不足」，不可把噪声当结论
3. **安全边界不可绕**：执行必须经 Worker/Sandbox

### 1.2 本阶段的定位强化

前四个阶段把 23 节点中的 9 个变成了「能跑」。但**流水线仍是纯直线**——
这在真实场景下不成立：

| 场景 | 需要的控制流 |
|---|---|
| 样本不足，需补跑几轮 | **回跳**到节点 11 |
| 已达重试上限，放弃候选 | **中止**，跳到清理 |
| Worker 租约丢失（可修复） | **重试**，新 RetryNo |

本阶段把「控制流」从「隐含在索引运算里」变成**显式类型**。

### 1.3 一条贯穿本阶段的判断

**「能跑」与「跑出的数字可比」是两件事。**

节点 13（对账）与节点 15（工作点）都属于后者：它们不产生数据，但决定
「这份数据能不能被采信」。判松了不会报错，只会让**不可比的数字进报告**。

---

## 二、需求

### 2.1 本阶段功能需求

**N1. 控制流转移（解 B1 阻断项）**

> codex 报告 03：「当前纯线性推进对节点 16 是**设计缺陷，不是暂时性小问题**。
> 『可能回到节点 11』只存在于文档，不存在于执行模型。」

四种转移 `Continue` / `Jump` / `Abort` / `Retry`，语义写在类型上。

**N2. 回跳受预算约束**

> 不做会怎样：一个永远「样本不足」的候选会让编排器无限循环 ——
> 表现为「实验卡住」，没有任何错误日志。

预算按**目标节点**分别计数：「回到节点 11」用尽不该把「回到节点 16」堵死。

**N3. 回跳必须重置目标及其后续状态**

> 不做会怎样：`NextNode` 会跳过已 PASSED 的节点，相当于
> **「回跳了但没重跑」**——而报告显示补采样已完成。

**N4. `Abort` 不是错误**

> 不做会怎样：「放弃候选」是正常决策，判成错误会让上层以为流程坏了，
> 可能导致整个实验终止，而真相是「这个候选不该继续」。

**N5. `Retry` 必须是可识别的结论**

> 不做会怎样：普通 error 会被当成故障而非「需要新 RetryNo」，
> 重试预算不会被扣，同一个失败的候选无限重试。

**N6. 执行期依赖对账（节点 13）**

> codex 报告 04 E1：「节点 13 与节点 15 的资源事实应来自**执行期重新采集**，
> Discovery 只提供静态基线。」

**N7. 对账四态：`PASSED` / `SKIPPED` / `BLOCKED` / `DRIFTED`**

> 不做会怎样：把 `DRIFTED`（版本换了但能跑）判成 `PASSED` 会让
> 「条件变了」从报告里消失；判成 `BLOCKED` 会丢弃一次可用的实验。

**N8. 工作点判定（节点 15）**

> 不做会怎样：负载没把程序压到目标区间时测出的「性能」，既不代表
> 真实承载能力，也不能和其它候选比。

### 2.2 顺带清掉的遗留项

**F13：`ApplyRunRollback` 参数从 `any` 改为 `ConfigApplier`**

> 报告 01 §5.4 记录，一直挂着。`any` + 运行时断言把「能力不满足」
> 推迟到运行时 —— 编译期约束本该在编译期起作用。

---

## 三、真实实现方案

### 3.1 控制流转移（`internal/experiment/transition.go`）

```go
type Transition struct {
    Kind   TransitionKind  // CONTINUE / JUMP / ABORT / RETRY
    Target NodeCode        // JUMP 的目标
    Reason string
}
```

零值等价 `Continue` —— 既有 handler 不用改就能继续工作。

**四者的上层处置完全不同**：

| 转移 | 同一 Attempt？ | 预算 | 报错 |
|---|---|---|---|
| `Jump` | 是 | 扣回跳预算 | 否 |
| `Abort` | 否 | — | **否**（正常决策） |
| `Retry` | 否（新 RetryNo） | 扣重试预算 | 返回 `*RetryRequired` |
| `Continue` | 是 | — | 否 |

**为什么不合并成一种 goto**：合并后「要不要扣哪种预算」这类判断
会散落在每个调用点。

### 3.2 带转移的编排（`RunPipelineWithTransitions`）

与 `RunPipeline` 的五处差异：

1. 节点可 `Jump` ⇒ 回到目标节点重跑
2. 节点可 `Abort` ⇒ 结束，**不报错**
3. 节点可 `Retry` ⇒ 返回 `*RetryRequired`
4. 回跳受 `JumpBudget` 约束
5. **回跳时重置目标及其后续节点的状态**

第 5 条是最容易漏的：`resetFrom` 把目标节点到末尾的状态全部改回
`PENDING` 并删除结果。不重置的话 `NextNode` 从失败点之后继续，
**回跳了但没重跑**。

`resetFrom` **不动已注册的清理动作**：回跳不是「重来」，
前一轮的部署仍然在生效，清理由 `RunCleanups` 最后统一执行。

**非法转移当场报错**：`Jump` 缺目标 / 目标不存在 / 未知类型 —— 三种都是
「静默走错」（找不到下一个就结束、无限自环）。

### 3.3 执行期对账（`internal/controlplane/reconcile_stage.go`）

**两侧都要**：

| 侧 | 来源 | 作用 |
|---|---|---|
| 期望 | 契约/候选声明 | 「应该有什么」 |
| 观测 | `DependencyObserver`（执行期） | 「现在有什么」 |
| 基线 | Discovery（接入时，可选） | 「以前有什么」 |

**只用 Discovery 的问题**：接入时的观测到执行时可能已过去几天，
依赖下线/换版都可能发生。用昨天的事实判断今天的状态，
错误表现是**「结果看起来正常但不可比」**，不是报错。

**只用执行期的问题**：只能看到「现在有什么」，不知道「应该有什么」，
「少了一个依赖」这个判断无从做出。

**四态判定**：

| 状态 | 条件 | 判定 |
|---|---|---|
| `SKIPPED` | 期望为空 | 无外部依赖 |
| `BLOCKED` | 缺失或不健康 | 环境问题，**可重试** |
| `DRIFTED` | 版本漂移 / 有多出依赖 | 能跑，但**可比性受损** |
| `PASSED` | 完全一致 | — |

`BLOCKED` 优先于 `DRIFTED`：依赖起不来时谈「可比性」没有意义。
但 `BLOCKED` 时**不清空** `VersionDrift` —— 报告要能同时看到两类问题。

**`DRIFTED` 在 handler 层判 `PASSED` + 机器码 `DEPENDENCY_DRIFTED`**：

- 判 `FAILED` 会丢弃一次可用的实验
- 判 `PASSED` 无标注会让「条件变了」消失

**「接入时存在、现已下线」单独标注**：与「从来没见过」处置不同 ——
前者是环境变了，后者可能是契约写错了依赖名。

**事实指纹不含时间戳**：时间戳每次都变，会让「同一批事实」算出不同指纹，
而指纹的用途正是「判断是不是同一批事实」。

### 3.4 工作点判定（节点 15）

`WorkPointEvaluator` **注入**而不是内置：

> 不同程序对「有效工作点」的定义不同（吞吐 / 延迟分位 / 并发度），
> 平台不硬编码。

未声明目标（`TargetWorkPoint <= 0`）⇒ `SKIPPED`。判 `PASSED` 会让报告
显示「工作点判定通过」而实际上没有标准。

### 3.5 补采样判断（节点 16）

**只判断，不执行回跳**。回跳由编排器的 `Transition` 表达：

```go
if sel.Verdict(MinRepeats) == StatsUsable {
    return carried, NodePassed, "", "样本充足，无需补采样"
}
return carried, NodePassed, "NEEDS_SUPPLEMENT", sel.SupplementReason(...)
// 编排器看到 NEEDS_SUPPLEMENT 时按策略决定是否 JumpTo(NodeRunWorkload)
```

「判断」可单测，「控制流」由编排器统一管。

---

## 四、测试报告

### 4.1 各包结果

```
go build ./...                     OK
go test ./internal/experiment/     ok  0.5s
go test ./internal/controlplane/   ok 42.7s
go test ./internal/worker/         ok  8.4s
go test ./internal/store/          ok 20.7s
go test ./internal/adapter/        ok 29.5s
go test ./cmd/rsi-web/             ok  0.6s
```

### 4.2 新增测试与变异测试

新增测试 31 个（experiment 10 + controlplane 21）。
变异测试 **11 项，全部检出**。

| 变异 | 结果 |
|---|---|
| `Jump` 不校验目标 | ✅ |
| 回跳不重置状态 | ✅ |
| 预算不按节点分（共享总额） | ✅ |
| `nil` 预算放行 | ✅ |
| `Abort` 当错误返回 | ✅ |
| `Retry` 返回普通错误 | ✅ |
| 不健康当健康 | ✅ |
| 版本漂移不记 | ✅（换写法后检出） |
| 指纹含时间戳 | ✅ |
| 漂移判 `BLOCKED`（过严） | ✅ |
| 未达工作点判 `PASSED` | ✅（补测后检出） |

### 4.3 两项首次 MISSED

**M8 版本漂移不记**：变异脚本删掉整段后 `fmt` 变成未使用，**编译失败**。
与 ④-5c 的 M6 同类错误 —— 换写法（`_ = fmt.Sprintf`）后检出。

> **这是本阶段第二次栽在同一处**：变异后必须先 `go build`。
> 已写进项目记忆，但操作时仍会漏，说明需要一个**脚本化的变异框架**
> 而不是手工 `python3 - <<PY`。

**M11 未达工作点判 `PASSED`**：没有工作点相关测试，该分支一次没执行。
补 `TestWorkPointNotReachedIsFailed` + 两个对照组后检出。

> 与 ④-5c 的 M9 同类：**新接入的分支必须配一个能走到它的测试**。

### 4.4 23 节点逐项标记

| # | 节点 | 状态 | 说明 |
|---|---|---|---|
| 1 | `validate_input` | ❌ 未实现 | 需打通 ③ 的四元组校验 |
| 2 | `create_snapshot` | ✅ | ④-4a |
| 3 | `preflight` | ❌ 未实现 | 需 worker.CanDispatch |
| 4 | `prepare_inputs` | ❌ 未实现 | 数据集/依赖资源准备 |
| 5 | `materialize_candidate` | ✅ | 复用 ③-2 |
| 6 | `build_or_fetch_artifact` | ✅ | ④-4b |
| 7 | `apply_runtime_change` | ✅ | adapter.ApplyConfiguration |
| 8 | `deploy_components` | ✅ | ④-4d |
| 9 | `check_ready` | 🟡 | 结果投影（契约待改名） |
| 10 | `warmup` | ✅ | ④-5a |
| 11 | `run_workload` | 🟡 | 只做校验，不真正采集 |
| 12 | `collect_metrics` | 🟡 | 只做校验/选择/标记 |
| 13 | `reconcile_dependencies` | ✅ | **本阶段**（执行期对账四态） |
| 14 | `verify_correctness` | ✅ | ④-5c |
| 15 | `check_work_point` | ✅ | **本阶段**（注入式判定） |
| 16 | `repeat_or_supplement` | ✅ | **本阶段**（判断 + Transition） |
| 17 | `generate_conclusion` | ❌ 未实现 | ④-6 |
| 18 | `create_retry_identity` | ❌ 未实现 | ④-7 |
| 19 | `abandon_candidate` | ❌ 未实现 | ④-7 |
| 20 | `cleanup_and_restore` | 🟡 | 清理已执行，节点本体未实现 |
| 21 | `verify_rollback` | 🟡 | ④-4c 核验已存在，未接节点 |
| 22 | `persist_evidence` | ❌ 未实现 | ④-7 |
| 23 | `submit_to_candidate_mgr` | ❌ 未实现 | ④-6 |

**统计**：✅ 完成 **10** / 🟡 部分 **5** / ❌ 未实现 **8**。

（报告 04 为：✅ 7 / 🟡 6 / ❌ 10）

### 4.5 遗留项追踪表当前状态

见 `docs/acceptance/phase-4-backlog.md`。摘要：

| 状态 | 数量 |
|---|---|
| ✅ 已解决 | 16 |
| 🔄 进行中 / 下个 PR 处理 | 3 |
| ⏳ 已登记待处理 | 11 |
| ❌ 决定不做 | 0 |

**本阶段清掉**：B1（节点回跳）、B6（资源事实来源）、F13（`any` 接口）。

**本阶段新增的积压**（诚实登记）：`SamplingDeps` 从 8 字段涨到 15 字段、
handler switch 从 13 case 涨到 16 case —— 都必须在 ④-6 拆。

---

## 五、codex 评审

（待评审后填写）

---

## 六、最终结论

（待评审后填写）
