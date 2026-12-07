# F10 / F7 必要性评估

> 评估日期：2026-12-07
> 目的：回答「按完整设计继续做 F10 的 T05 等是否必要，别又白做了」
> 方法：以代码事实为准，逐条核实「有没有消费者」，而非「设计上该不该有」
> 硬约束依据：AGENTS.md「不许新增没有消费方的字段/常量」「不许定义没有生产者的枚举值/分支」

---

## 0. 结论摘要（先给答案）

| 问题 | 结论 |
|---|---|
| 隔离机制是不是 World B（有定义无执行）？ | **不是。** `Claim → isQuarantined` 在生产路径上真实生效 |
| F10 该不该继续？ | **该做，但只做 4 条**（T05/T06/T08/T10），不做 T07/T09/T11/T12 |
| 为什么不能全做？ | T07/T09/T11/T12 依赖「有运维视角的隔离管理界面」，而当前没有运维入口；做了也是给未来铺路，不是给现在解决问题 |
| 为什么必须先做 T05？ | 不做则 T01–T04 新增的 3 个字段 + 2 个查询**永久无消费者**，直接违反 AGENTS.md |
| F7（T13–T22）？ | **不做。** `ArtifactManifest` 全仓零读取方，做了就是第二个 World B |

**一句话**：F10 是「一个真实存在、但缺解除阀门的机制」——补阀门有价值；F7 是「给一个没有任何读者的目录建索引」——现在做纯属白做。

---

## 1. 隔离链路是活的（这是 F10 有价值的前提）

### 证据

| 位置 | 内容 | 性质 |
|---|---|---|
| `internal/controlplane/worker_handler.go:151` | `spec, lease, assigned, err := h.dispatcher.Claim(workerID)` | **HTTP handler，生产路径** |
| `internal/worker/agent.go:82` | `resp, err := a.client.Claim(a.cfg.WorkerID)` | **worker 客户端，生产路径** |
| `internal/worker/dispatcher.go:169` | `if d.isQuarantined(workerID) { return nil, nil, false, nil }` | 门禁判定 |
| `internal/worker/dispatcher.go:522` | `func (d *Dispatcher) isQuarantined(workerID string) bool` | 门禁实现 |

`Claim` 的调用方有两个，**都是生产路径**：一是控制面的 HTTP handler（Worker 来领任务），二是 Worker 客户端（主动拉取）。不存在「只有测试在调」的情况。

### 所以

一个 Worker 在脏环境（回滚失败或有回滚核验脏证据）上执行过之后，**它后续领任务会被挡住**。这个机制是真实生效的。

**但**：`isQuarantined`（:522）现在调的是 `ListJobsRequiringIsolation`，这个查询**没有时间下界、没有 released 过滤**。也就是说——

> **一个 Worker 一旦被判隔离，永久无法解除，除非直接改数据库。**

这正是用户原始需求要解决的问题：

> 「隔离必须由人工确认解除」和「超时自动解除」两个都要有，超时时间要可配

---

## 2. T03/T04 已落地部分当前的消费者状况

| 新增项 | 生产者 | 消费者 | 状态 |
|---|---|---|---|
| `isolation_since` | ✅ `stampIsolationSince`（T03） | ❌ 无（T05 未做） | **半残** |
| `isolation_released_at` | ❌ 无 | ❌ 无 | **全空** |
| `isolation_released_by` | ❌ 无 | ❌ 无 | **全空** |
| `isolation_release_reason` | ❌ 无 | ❌ 无 | **全空** |
| `ListActiveIsolation` | ✅ 实现在 store | ❌ **零调用者**（仅 `dispatcher.go:77` 接口声明） | **无消费者** |
| `ListIsolationRecordsByWorker` | ✅ 实现在 store | ❌ 零调用者 | **无消费者** |

核实命令：
```
grep -rn 'IsolationReleasedAt|IsolationReleasedBy|IsolationReleaseReason' internal/ --include=*.go \
  | grep -v _test | grep -v 'model/execution_job.go'   → 0
grep -rn 'ListActiveIsolation' internal/ --include=*.go | grep -v _test | grep -v 'func |//'  → 仅接口声明
```

### 这说明什么

**T01–T04 目前处在一个「已经违反 AGENTS.md」的状态**：新增了 3 个字段、2 个查询，但没有任何消费者。

这不是「等后续任务来消费」，而是**当前就构成违规**。两种收口方式：

1. **补 T05**（让 `isQuarantined` 改调 `ListActiveIsolation`）→ 有了消费者，违规消除
2. **回退 T03/T04 的部分内容** → 但 T01/T02 是真实 bug 修复必须留，T03 的 `isolation_since` + T04 的 `ListActiveIsolation` 是 T05 的前提，回退等于白做

**所以 T05 是必做项，不是可选优化。**

---

## 3. T05–T12 逐条必要性

| 任务 | 做什么 | 不做会怎样 | 判定 |
|---|---|---|---|
| **T05** 门禁改造 | `isQuarantined` 改调 `ListActiveIsolation(sinceAfter, limit)`，带时间下界与 released 过滤；`Claim` 零写库 | 隔离永久，**T03 三列 + T04 两查询永久无消费者，当前已构成 AGENTS.md 违规** | **必须做** |
| **T06** 人工解除服务 | `ReleaseIsolation`：写 `released_at/by/reason` + 审计 | 用户需求「人工确认解除」未满足；三列仍无生产者 | **必须做** |
| **T07** HTTP + 权限 | `POST /workers/:id/release-isolation` + org_admin 校验 | 解除只能靠 SQL 改库，功能不可用 | **应该做**（见下注） |
| **T08** 超时配置解析 | `isolation.auto_release_after` / `enabled` 配置项 | 用户需求「超时时间可配」未满足 | **必须做** |
| **T09** 自动解除留痕写回 | 读接口补 `released_at` + 审计（不承担放行职责） | 超时解除的实例在 UI 上「看着还在隔离」，但实际已放行 ⇒ 状态不一致 | **应该做**（见下注） |
| **T10** 复发守门测试 | 「超时到了只调 Claim、从不调读接口也必须放行」等 | 无守门，T05 的「零写库」「不依赖读接口」两条关键约束会退化 | **必须做** |
| **T11** Worker 池 UI | 隔离列表 + 解除弹窗 + 证据列表 | 没有页面能看见谁被隔离了 | **暂缓** |
| **T12** 任务页告警 | 任务详情页顶部横幅 | 同上 | **暂缓** |

### 关于 T07 的说明

T07 本身价值明确（没有 HTTP 入口，功能就只能靠改库）。但它被归为「应该做」而非「必须做」，理由是：

**T06 完成后，解除能力已经存在**（服务层可调），只是缺一个 HTTP 外壳。可以先做 T06 + T08 + T10（核心语义闭环），T07 随后补。

但如果只做 T05/T06/T08/T10 而不做 T07，**用户依然无法真正解除隔离**（没有入口）。所以实际上 T07 必须和前四条一起交付才算「可用」。

**修正判定：T05/T06/T07/T08/T10 是「必须做」的一组，缺一不可。**

### 关于 T09 的说明

T09 的设计有个微妙点（已在 `p4-f10-f7-design.md` 讨论过）：

- **放行**由 T05 门禁自己做（纯时间比较、零写库）
- **留痕**由 T09 在读接口补写

如果 T09 不做：超时到点后实例已能接活，但数据库里 `released_at` 仍是 0。任何读这张表的报表/UI 都会显示「仍在隔离」——**状态与事实不一致**。

这不是致命问题（放行是对的），但会让人误判。**所以 T09 属于「应该做」，可以和 UI 一起做。**

### 关于 T11/T12 的说明

T11/T12 是「让隔离可见」。它们暂缓的理由不是「没价值」，而是：

1. 当前没有任何 Worker 池管理页（`resources/WorkerPoolsPage.tsx` 是否存在需确认——若无，T11 要从零建页）
2. 没有页面时，隔离状态只能靠查询数据库，运维不便但**不影响正确性**
3. 优先级低于「让解除真的能用」

---

## 4. F7（T13–T22）：不做

### 核实结果

```
grep -rln 'ArtifactManifest' internal/ web/src   → 空
```

**`ArtifactManifest` 全仓零读取方。** 没有代码、没有页面会消费它。

### 需求 §14 那条怎么办

需求原文：
> 所有命令、Diff、指标和产物可审计和重放

现状核实：
- `internal/replay/` 包**已存在且在用**（`controlplane/meta.go:215` `runShadowReplay`）
- `internal/artifact/` 包存在（`artifact.go` 有产物记录）
- `controlplane/persist.go` 有 `Persister` 落库

**结论：现有 `replay` + `artifact` + `persist` 三件套已经覆盖了「可审计和重放」的主干。** F7 要做的是「统一 manifest」（把四类产物的引用关系收敛到一处），这是**架构优化**，不是**功能缺口**。

### 所以 F7 的判定

**延后，不是不做。** 触发条件：当出现第二个需要按 manifest 追溯产物的消费者时（比如「跨实验复用识别」「孤儿产物回收」这两个需求被排上日程），再做 F7。

现在做 F7 = 建一个没有读者的目录 = 第二个 World B。

---

## 5. 最小可交付集

如果只能做 3 条：**T05 + T06 + T08**

理由：
- **T05** 让隔离能过期（消除「永久隔离」这个病）
- **T06** 让人工能解除（用户需求的一半）
- **T08** 让超时可配（用户需求的另一半）

这三条做完，「隔离可以解除了」这件事**在服务层成立**。

但要说清：**没有 T07 的话，用户依然没有入口**，只能代码调用。所以 T07 实际上必须和第 3 条一起。

**推荐交付顺序**：

```
第一批（核心语义闭环，必须一起）：
  T05 门禁改造  →  隔离能过期
  T06 人工解除  →  人能解除
  T07 HTTP+权限 →  有入口
  T08 超时配置  →  可配置
  T10 守门测试  →  防退化

第二批（状态一致性）：
  T09 留痕写回  →  UI 与事实一致

第三批（可见性，可延后）：
  T11 Worker 池 UI
  T12 任务页告警
```

---

## 6. 「别又白做了」的判据

本项目已发生过：`controlplane` 改 183 次，其中相当一部分是给最终被 N32 废弃的 23 节点补细节。

**这次的区别**：

| 维度 | 23 节点（白做了） | F10（不白做） |
|---|---|---|
| 有没有生产执行者 | ❌ `RunPipeline` 生产零调用 | ✅ `Claim → isQuarantined` 在生产路径 |
| 解决了什么真实问题 | 补一个不走的分支的细节 | 补一个真实存在的「永久隔离」缺陷 |
| 有没有用户需求对应 | 无（设计文档自设） | 有（用户原话明确要求两个都要） |

**判据本身可以复用**：在做任何任务前问两句话——
1. 它的上游在不在生产路径上？（不是「有没有代码」）
2. 不做的话，已有字段会不会变成无消费者？（是不是已构成违规）

F10 两条都过。F7 第一条不过（无消费者）。

---

## 7. 遗留风险

1. **T03 已提交的三列当前无生产者**，若长期不做 T06/T09，需在 backlog 里明确写「该三列为 T06 前置，暂为占位」。不能默认它们「已经有用」。
2. **`ListActiveIsolation` 无调用者**的状态应在 T05 完成后消除。若 T05 长期不做，应回退 T04。
3. **F7 的触发条件必须写进 backlog**，否则「延后」会变成「遗忘」——这在本项目已发生过（`SamplingDeps` 8→15 字段、handler switch 13→16 case 每拖一轮成本翻倍）。
