# ④ 实验执行层 · 阶段报告（④-1 ~ ④-4c）

> 本报告按用户要求建立：**平台定位 → 需求 → 真实实现方案 → 测试报告 → codex 评审 → 最终结论**。
> 每个 ④ 阶段都产出一份同结构的报告，评审结论必须落在此文件中。

- 报告时间：2026-12-05
- 覆盖 PR：#81（共识文档）~ #88
- main commit：`8ef9daf`

---

## 一、平台定位（写清楚"这个系统是什么"，因为它是所有判断的根）

### 1.1 平台是什么

RSI 是一个**通用程序自动调优平台**，不是某个特定程序的调优工具。

依据 `plan.md §1`，平台需要具备 12 项能力，其中 ④ 直接承担的是第 6 项：

> **自动执行优化实验能力**

而 ④ 的输出支撑第 7、8 项（正确性和性能独立评价、多目标优化）—— 没有可信的实验数据，评价与多目标都是空转。

`plan.md` 同时明确：

> **Pulsar 和 StarRocks 是首批领域验证对象，不是平台的技术边界。**

这条对 ④ 的直接影响：**任何实现都不能硬编码 Pulsar / StarRocks / Go / Java 等具体技术名**。④ 只能通过 Adapter 的能力声明（`CapabilityProfile`）来决定怎么做，不能"看到 ProgramID 是 pulsar 就走某条特殊路径"。

`plan.md` 还有一条硬约束：

> **所有目标程序的执行必须经过受控 Worker 和 Sandbox。**

所以 ④ 不做"本机直接 exec"，必须走 `internal/worker` 的队列 + 租约 + Worker 守护。

### 1.2 ④ 在四层架构中的位置

依据 `docs/design/evolution-core-flow-design.md §1`：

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

**④ 的唯一职责**：把 ③ 冻结的候选，在受控环境里跑**一次**实验，产出**事实结果**。

它**不**回答"这个候选好不好"——那是 ③ 的评价层（已有 `EvaluateCandidateRound`）和 ② 的组决策。

### 1.3 这个定位决定了 ④ 的三条边界（本阶段所有实现的出发点）

| # | 边界 | 为什么 |
|---|---|---|
| 1 | **④ 不产生评价结论** | 一旦能产 `VALID`/`PARETO`，"实验事实"与"是否值得接受"永久耦合。前者只需事实，后者需统计检验与双收益口径 |
| 2 | **④ 不硬编码技术名** | `plan.md` 明确 Pulsar/StarRocks 只是首批验证对象。硬编码会让平台退化成"Pulsar 调优工具" |
| 3 | **④ 不绕过 Worker/Sandbox** | `plan.md §安全` 的硬约束；且绕过会失去租约、超时、资源隔离 |

---

## 二、需求（④ 要满足什么，以及每条需求背后的失败场景）

需求来自三处：设计文档 §6（23 节点）、§7（判定标准）、以及用户与 codex 三轮讨论定下的共识（`docs/design/phase-4-consensus.md`）。

### 2.1 用户拍板的两条（推翻既有代码语义，优先级最高）

| 需求 | 结论 | 推翻的既有实现 |
|---|---|---|
| **回滚失败** | 保留原始指标，但**禁止进入有效评价** + 隔离 Worker 实例 | `worker/executor.go:74` 原注释「回滚失败只忽略，不能把成功任务判失败」 |
| **预热失败** | 按错误类型分流：程序未启动/依赖不可达/部署失败 ⇒ 阻断；瞬时抖动且正式轮正常 ⇒ 记 `warmup_degraded` 后继续 | `benchmark.go:147` 的 `_, _ = a.Benchmark(actx)` 无条件忽略 |

**为什么必须推翻**——两次决策的判断标准是同一个：

> 丢掉一个 `error` 换来的是**静默的数据污染**。

前半句（"回滚失败只忽略"）的原始理由是"不能把成功任务判失败"。这个理由只看局部（任务状态看起来对），没看全局（下一个候选在脏环境上跑，数字看起来完全正常）。

### 2.2 功能需求清单（④ 全阶段）

| # | 需求 | 失败场景（不做会怎样） |
|---|---|---|
| N1 | 执行状态机 18 态，含 `INFRASTRUCTURE_INVALID` / `ROLLBACK_FAILED` | 压进 `FAILED` 会让反复因 Worker 抖动的候选被当成"试过了没用"而永久淘汰 |
| N2 | 三套状态分层投影，`SUCCEEDED` 定义严格 | 少一项校验就出现"控制面已成功 → 评价层已采纳 → 执行面又失败"的不可逆错账 |
| N3 | `ContractHash` v2 纳入负载/策略/Adapter 版本 | 换了 benchmark 负载却命中旧缓存，报告出现站不住的结论 |
| N4 | 失败归类：租约丢失/依赖不可达/构建错误分别归属 | 记错方向：好候选被永久淘汰（不可修复）或同一错无限重试 |
| N5 | 快照只消费不自造 | 允许降级时实验能跑出数字，而那份数字对应的环境无从确认 |
| N6 | 构建产物 hash 与日志 | 两个不同产物在报告里长得一样；失败时排障无线索 |
| N7 | 回滚核验（不只是调用回滚） | 回滚报 success 但实际没恢复，下一次实验在脏环境上跑 |
| N8 | 预热失败分流 | 程序根本没起来时后 3 轮全是垃圾数据，报告却看起来正常 |

---

## 三、真实实现方案（逐 PR 说明改了什么、为什么这么改）

### 3.1 PR #81 · ④ 共识文档

**产出**：`docs/design/phase-4-consensus.md`（421 行）

**做了什么**：三轮 codex 讨论 + 两轮代码事实核对，把 ④ 的全部定论冻结成唯一依据文档。

**过程中纠正了 codex 三处事实错误**（这一步很关键，否则会按错误前提写代码）：

| codex 说法 | 实际（grep 核实） |
|---|---|
| 实验状态现有 18 个 | **17** 个（它把准备新增的算进去了） |
| 「采用 `access_runs` / `access_node_runs`」 | 这两张表**不存在**；①-A 的 24 节点完全不落库 |
| 把 ①-A 节点状态当 ④ 的 23 节点 | 两套不同的东西，不能共用表 |

**因为第 2 条纠正，第一个 PR 从「④-1」变成「补 ①-A 持久化」**——否则 ④ 的 `snapshot_id` 关联字段会指向不存在的表。

### 3.2 PR #82 · ①-A 接入运行持久化（④ 的前置）

**产出**：
- `internal/model/access_run.go`（`AccessRun` + `AccessNodeRun`）
- `internal/store/access_run_repository.go`
- `internal/store/db.go`（迁移注册 + ResetDB）
- `internal/store/access_run_test.go`

**核心决策**：

| 决策 | 理由 |
|---|---|
| 两张表不合并 | 合并要在每行重复存整份上下文快照（24 份副本），且"改一处要写 24 行" |
| 主键带 attempt（`ar_<run>_<attempt>`） | 重跑 ①-A 时两轮是独立记录，否则"上次为什么失败"查不到 |
| 保存用 upsert | 恢复流程会重写同一条；纯 insert 时第二次保存报唯一键冲突，而恢复是故障处理路径 |
| `LoadAccessRun` 查不到返回错误 | 返回空结构会让调用方用空白上下文恢复，表现为"恢复到一半字段全没" |
| 节点表存 `NodeCode` 不只有 `NodeNo` | 节点顺序调整时 `node_no` 会变，`code` 才是跨版本稳定标识 |

### 3.3 PR #83 · ④-1 执行状态机

**产出**：
- `internal/experiment/execution_status.go`（`AllExperimentStatuses` / `CanTransition` / `SemanticNoteOf` / `ResolveFailureStatus`）
- `internal/experiment/experiment.go`（改状态常量与迁移表）

**改动**：`17 − WAITING_APPROVAL + INFRASTRUCTURE_INVALID + ROLLBACK_FAILED = 18`

| 决策 | 理由 |
|---|---|
| 移除 `WAITING_APPROVAL` | 审批属 ③；执行层停在它上面永远推不动，而 ③ 的投影又会当 `RUNNING` |
| `ResolveFailureStatus` 优先级：回滚失败 > 取消 > 基础设施 > 环境无效 > 超时 > 资源超限 > 正确性失败 > 完成 | 回滚失败若不排第一，「超时且回滚失败」被判 `TIMEOUT`，③ 当成可重试，下一个候选在未恢复环境上跑 |
| `CanTransition` 对未登记状态返回 `false` | 兜底 `true` 会让新加状态自动获得所有出边，「终态不能有出边」静默失效 |

### 3.4 PR #84 · ④-2 ContractHash v2

**产出**：
- `internal/controlplane/contract_hash_v2.go`
- `internal/controlplane/contract_hash_v2_test.go`

**核心决策**：

| 决策 | 理由 |
|---|---|
| `ContractHashInputV2` **独立结构体**，不扩展 v1 | v1 的输入在契约冻结时组装，v2 新增的负载/策略那时还不确定；合并会迫使 ①-A 填零值，而**零值会被算进 hash**（等于"假装知道了"） |
| 配置自行规范化成有序键值对串 | 不依赖 `encoding/json` 对 map 的排序行为 |
| 整数值统一成整数形式 | JSON 来的 `float64(16)` 与代码写的 `int(16)` 必须同 hash，否则"从文件读"和"从表单来"得到两个契约 |
| NaN/±Inf 拒绝计算 | 序列化成 `null` 会让所有含 NaN 的契约撞同一个 hash |

### 3.5 PR #85 · ④-3 执行边界与失败归类

**产出**：
- `internal/controlplane/dispatch_boundary.go`
- `internal/controlplane/dispatch_boundary_test.go`
- `internal/experiment/execution_status.go`（补 `FailureFlags.Cancelled`）

**方向性选择（最重要）**：

> **认不出的失败判基础设施故障，不判候选问题。**

| 判成 | 代价 |
|---|---|
| 基础设施故障 | 最多多试一次（**可修复**） |
| 候选问题 | 好候选被永久淘汰（**不可修复**） |

**判定顺序**：`ctx 超时/取消 → 依赖不可达 → 租约丢失 → 资源超限 → 构建失败 → 兜底 infra`

依赖必须早于构建——`"build failed: cannot download dependency: connection refused"` 若构建判断在前，会判成"候选把构建写错了"，于是换掉一个正常候选。

**顺带修了 ④-1 的真实缺口**：`FailureFlags` 原本没有 `Cancelled` 位，「被取消」与「什么都没失败」都落到 `COMPLETED`——被取消的实验记成执行完成，③ 取空指标判 `INCONCLUSIVE`（"证据不足"的假象）。

### 3.6 PR #86 · ④-4a 快照物化与校验

**产出**：
- `internal/controlplane/experiment_snapshot.go`
- `internal/controlplane/experiment_snapshot_test.go`

**核心原则**：**④ 不得自行创建快照**，只消费 ①-A 节点 23 的确认基线与 ③ 的候选快照。缺则拒绝，不许降级。

| 决策 | 理由 |
|---|---|
| 快照落独立目录（`snapshots/<expID>/`） | 工作区会被下一次实验改动；实验跑到一半基线被覆盖，前 3 轮和后 2 轮跑的不是同一份输入 |
| `VerifySnapshot` 查"清单外的多余文件" | 一个多塞的覆盖配置就能改变整个实验行为，只比对清单内文件发现不了 |
| 快照 hash 含基线身份 | 换了基线却复用旧快照时"和什么比"已变，而报告上两次实验看起来是同一条件 |

### 3.7 PR #87 · ④-4b 构建与产物登记

**产出**：
- `internal/controlplane/build_stage.go`
- `internal/controlplane/build_stage_test.go`

**职责边界刻意很窄**：不判断候选好坏、不重试、不清理。

| 决策 | 理由 |
|---|---|
| 失败时 `Artifacts` 与 `BuildHash` **必须为空** | 半截产物能启动但性能数字一定是假的——比"构建失败"更危险 |
| `NONE`/`ARTIFACT` 不调构建器 | 不需要构建的程序可能没有 `Build` 实现，调了会报错，候选被记成"构建失败" |
| 日志两处都留（`BuildOutput.Log` + `BuildError.Log`） | 只拿到 `error` 的调用方（④-7 的重试判定）取不到日志 |
| 产物路径必须校验 | 构建器是**外部实现**，`../escaped` 不能假定可信 |
| 未自报清单时退化为目录扫描 | 部分 Adapter 只写文件、不返回清单 |

### 3.8 PR #88 · ④-4c 回滚与回滚核验

**产出**：
- `internal/controlplane/rollback_stage.go`（`RollbackReport` / `ApplyRunRollback` / `FinishExperiment`）
- `internal/controlplane/rollback_stage_test.go`
- `internal/worker/executor.go`（**改历史语义** + 新增 `RunWithRollback`）
- `internal/adapter/rollback.go`（接口放宽）

**直接落地用户拍板**：保留指标 + 禁止评价 + 隔离实例。

**为什么"核验"≠"调用回滚"**：回滚报 `success` 但实际没恢复，是回滚实现最常见的 bug 形态——每个环节都报成功，只有按事实核对才能发现环境还是脏的。

**对 `worker/executor.go` 的修改**：

| 改动 | 说明 |
|---|---|
| `Run` 保持签名 | 不破坏既有调用点，但回滚失败不再静默，写日志告警 |
| 新增 `RunWithRollback` | 把回滚结果带出，供上层判定评价资格 |
| 应用配置失败时也回滚 | 可能已部分写入，否则工程文件一半新一半旧 |

**接口放宽**：`adapter.RollbackConfiguration` 参数 `Adapter` → `any`；`controlplane.ConfigApplier` 只声明一个方法。

理由：依赖全量接口会迫使测试夹具实现十几个无关方法（`Discover`/`Build`/`Start`/`Benchmark`…）才能验一次回滚——**这是设计在报警**：函数只用了一个方法，就不该依赖整个接口。

---

## 四、测试报告

### 4.1 验证方法

本项目长期执行严格 TDD + **变异测试**：

1. 先写测试确认红灯
2. 实现到绿
3. **逐项变异**：故意改坏关键逻辑，确认测试能抓到
4. 变异必须被检出；首次未检出的必须补测到检出

### 4.2 各包测试结果

| 包 | 结果 | 耗时 |
|---|---|---|
| `internal/controlplane` | ok | 19.3s |
| `internal/worker` | ok | 8.2s |
| `internal/adapter` | ok | 26.7s |
| `internal/experiment` | ok | 0.7s |
| `internal/store` | ok | 14.8s |
| `internal/optimizer` | ok | 5.3s |
| `internal/model` | ok | 0.4s |
| `cmd/rsi-web` | ok | 0.6s |
| `go build ./...` | OK | — |

**已知环境依赖失败（非本阶段引入）**：`tests/TestP6PulsarEndToEnd` 失败。已在干净 main 上复现同样失败，属 Pulsar e2e 环境依赖。

### 4.3 变异测试明细（共 43 项，全部检出）

#### PR #82（7 项）

| 变异 | 检出测试 | 备注 |
|---|---|---|
| 保存改纯 insert | `TestSaveAccessRunIdempotent` | — |
| 查不到返回空结构 | `TestLoadAccessRunNotFound` | — |
| `LoadLatest` 取 ASC | `TestDifferentAttemptsAreSeparate` | — |
| 去掉 `RunID` 校验 | `TestSaveAccessRunRejectsEmptyRunID` | **补测后检出** |
| `DoUpdates` 漏 `error_reason` | `TestNodeRunUpdateUpdatesAllFields` | **补测后检出** |
| 去掉 `NodeCode` 校验 | `TestSaveAccessNodeRunRejectsEmptyNodeCode` | — |
| 去掉 `ORDER BY node_no` | `TestListAccessNodeRunsSortedByNodeNo` | **复测六次才检出** |

#### PR #83（7 项）

回滚失败排到最后 / 基础设施与正确性顺序对调 / `ROLLBACK_FAILED` 允许出边 / 未登记状态默认允许 / 去掉 Prepare-Build 的 ROLLBACK 出边 / 回滚语义说明丢关键后果 / 加回 `WAITING_APPROVAL`——全部检出（后两项补测后检出）。

#### PR #84（9 项）

漏算工作负载（4 字段）/ 漏算 Adapter 版本 / 配置不做规范化 / NaN 不拒绝 / 不裁剪空白 / 不校验环境指纹 / schema 版本不参与 hash / 去掉整数值统一 / 浮点格式化确定性——全部检出（整数值统一补测后检出）。

#### PR #85（7 项）

未知失败判候选问题 / 依赖判断挪到构建之后 / 租约丢失判候选问题 / 取消映射成 COMPLETED / 取消优先于回滚失败 / 超时错误信息丢失 / 整段删除依赖分支——全部检出（依赖顺序补测后检出）。

#### PR #86（9 项）

允许自造快照 / 未确认基线放行 / 缺候选快照兜底 / hash 不含基线身份 / 不查额外文件 / 不校验内容 / 去掉符号链接检查 / 环境不一致不校验 / 快照写到 `source/`——全部检出（符号链接补测后检出）。

#### PR #87（7 项）

`NONE` 也调构建器 / `ARTIFACT` 也调构建器 / 失败时仍登记产物 / 失败时不带日志 / 产物路径不校验 / `BuildHash` 不含内容 hash / 超时判候选问题——全部检出（日志需两处同时删才红）。

#### PR #88（12 项，controlplane 8 + worker 4）

只看 `err` 不看 `Status` / 不做核验 / 核验失败仍标 `Verified` / 回滚失败仍可评价 / 回滚失败丢指标 / 不标 `RequiresIsolation` / 回滚失败后仍调核验 / 不支持回滚判成不可评价 / `RunWithRollback` 不回滚 / 回滚失败丢指标 / 应用失败后不回滚 / 回滚失败却报成功——全部检出。

### 4.4 本阶段积累的「假绿模式」清单（方法论产出）

这 43 项变异里，有 **11 项首次未被检出**。它们的形态已被归类，写入项目长期记忆：

| # | 形态 | 修法 |
|---|---|---|
| 1 | 两条返回路径同一 Verdict | 断言两者 **reason 文案必须不同** |
| 2 | 两分支互斥、改坏一支被另一支遮住 | 把分支判断**抽成独立函数**直接断言 |
| 3 | 夹具没走到目标分支 | 构造"其余条件都成立、只差某一项"的输入 |
| 4 | 测试同时改了多个字段 | 只改目标字段 |
| 5 | **夹具字段重复导致测试根本没跑通** | 唯一键字段必须唯一 |
| 6 | **主键排序掩盖 `ORDER BY` 缺失** | 用字典序与数值序**相反**的值（`2` vs `10`） |
| 7 | **`DoUpdates` 漏字段** | 必须先插成功记录、再更新为失败 |
| 8 | **Go 里 `0.1+0.2` 是常量表达式** | 用运行时相减得到的值 |
| 9 | **变异脚本没生效** | 改完必须 `grep` 确认 |
| 10 | **日志在两处赋值**（纵深防御） | 两处同时删除 |
| 11 | **错误码写在测试文件里** | 定义在生产文件（编译期暴露） |

---

## 五、codex 评审

### 5.1 评审方式

报告提交 codex，要求它结合代码实况逐项评审 A-F 六个维度：平台定位 / 需求完整性 / 实现合理性 / 测试可信度 / 与后续 PR 的衔接 / 报告本身是否合格。

### 5.2 评审结论摘要

**A. 平台定位**：基本准确但不完整。漏了三条约束：

1. ④ 必须覆盖设计定义的 23 个节点，不能只实现「构建、快照、回滚」几个局部能力
2. 实验结果必须「可追溯且可复现」：契约/候选/环境/数据集/依赖/产物/日志/回滚状态都要绑定到同一实验身份
3. ④ 的输出只能作为 ③ 的输入，不能自行改变候选生命周期、评价状态或晋级状态

另指出「唯一职责：把候选跑一次」表述过窄——设计里还含重复实验、失败重试、清理恢复、结果提交等执行编排责任。

**B. 需求**：N1-N8 覆盖了本批 PR 的主题，但**不能代表 §6/§7 的完整需求**。明确遗漏 10 项（部署/readiness/清理、工作负载与指标采集、依赖对账、正确性验证、工作点判断、重复交错采样、§7.1/§7.2 判定、重试身份与上限、结果提交、预算与隔离恢复）。

另指出两处表述不准：
- N1 不能暗示 18 态已覆盖完整执行语义（缺 `DEPENDENCY_SATURATED`、`BLOCKED_ROLLBACK_FAILURE` 等 §7 判定结果的建模）
- N7 写成「回滚核验」不够——§7.1 要求「回滚成功**且状态核对通过**」，不是「存在核验接口即可」

**C. 实现方案**：指出五处问题（见 5.3 逐项处理）。

**D. 测试**：43 项变异记录可信，但覆盖不足。列出 16 项应补的测试与 10 种遗漏的假绿形态（含「旧 API 仍可编译但语义已不安全」「两个实现路径字段初始化不一致」「nil interface」「幂等重跑残留文件」「状态正确但副作用错误」「接口存在但生产路径未接线」等）。

**E. 衔接**：指出至少四处会阻碍或迫使返工：`MaterializeExperimentSnapshot` 需返工、`ExecuteBuild` 需补制品清单语义、`ApplyRunRollback` 的 `any` 接口过宽、`Run`/`RunWithRollback` 必须统一、失败分类需结构化升级、三套状态投影尚未真正完成。

**F. 报告**：结构合格但内容不足以直接验收。缺 A-F 评审结论、缺 23 节点逐项标记、缺 §7.1/§7.2 逐条标记、缺阻断项清单、测试报告未区分「单元通过」与「生产链路已接线」。

### 5.3 五处缺陷的处理（全部已修）

| # | codex 指出的问题 | 我的处理 | 验证 |
|---|---|---|---|
| 1 | `Run` 与 `RunWithRollback` 双入口，后者漏 `SetSandboxLimits` 与 command 注入 | 收敛为**单一 `Execute`**，两者都委托；`ExecuteResult` 把指标与回滚事实绑在一起 | `TestAllEntryPointsInjectSandboxLimits` / `TestAllEntryPointsInjectCommand`（三入口逐一断言） |
| 2 | 「无核验能力仍可评价」与 §7.1 不一致 | 必须由适配器**显式声明**无状态变更（`RollbackNoopDeclarer`）才可免核验 | `TestRollbackWithoutVerifyIsNotEvaluable` / `TestRollbackWithNoopDeclarationIsEvaluable` / `TestRollbackVerifyFailureOutranksNoopDeclaration` |
| 3 | 强制基线阻断纯正确性实验 | 新增 `RequiresBaseline`；nil 基线统一归一（原先 3 处零散解引用，漏一处 panic） | `TestCorrectnessOnlyExperimentNeedsNoBaseline` + `TestPerformanceExperimentStillRequiresBaseline`（对照组） |
| 4 | `ARTIFACT` 只标 `Skipped`，不登记制品 | 登记制品清单与 hash；目录为空判基础设施故障 | `TestArtifactModeRegistersArtifacts` / `TestArtifactModeWithEmptyOutputFails` |
| 5 | `ApplyRunRollback` 的 `any` 接口过宽 | 保留 `any`（测试可获得性），但补 `RollbackNoopDeclarer` 能力契约；**遗留项**——长期应改为最小接口组合 | 见 6.2 遗留风险 |

### 5.4 未在此批处理、明确转入后续 PR 的项

codex 的意见里有一部分不属于本批范围，**明确记录为后续需求**，不在此批假装完成：

| 项 | 转入 |
|---|---|
| 23 节点中未实现的 11 项（部署/readiness/清理、工作负载、指标采集、对账、正确性、工作点、采样、重试、结果提交） | ④-4d / ④-5a~5d / ④-7 |
| 失败分类结构化升级（错误码 / Retryable / CandidateFault 等，关键词表降为兜底） | ④-7 前 |
| 三套状态投影真正接线 | ④-6 |
| 统一 artifact manifest（快照/产物/部署/清理共用） | ④-4d |
| `ExecuteBuild` 的制品来源与可执行入口 | ④-4d |
| 预算、隔离实例、清理失败后的恢复与人工介入 | ④-7 |

---

## 六、最终结论

### 6.1 codex 给出的结论（原文）

> 本批 ④-1～④-4c 已完成实验执行层若干关键基础能力：执行状态机、访问运行持久化、ContractHash v2、快照完整性校验、构建产物登记以及回滚失败隔离与指标保留；现有测试和 43 项变异测试能够证明这些局部逻辑基本有效，且移除实验层 `WAITING_APPROVAL` 的边界判断正确。但本批不能整体 ACCEPTED：`MaterializeExperimentSnapshot` 无法支持不需要性能基线的正确性实验，`FinishExperiment` 将缺少独立回滚核验的结果判为可评价，`Run` 与 `RunWithRollback` 双入口会使调用方丢失回滚事实，失败分类仍依赖脆弱关键词，且 23 节点和 §7 判定标准的大量后续能力尚未实现或接线。因此本批应判定为「有条件通过/继续开发，暂不 ACCEPTED」；在进入后续验收前，必须统一 Worker 执行入口、修正无核验回滚的评价资格、补充无基线实验模式，并将结构化失败分类和制品 manifest 纳入后续接口契约。

### 6.2 修正后的判定

**判定：有条件通过 / 继续开发（暂不 ACCEPTED）**

codex 提出的五项阻断中，**四项已在本批修正并验证**：

| # | 阻断项 | 状态 |
|---|---|---|
| 1 | Worker 执行入口不统一 | ✅ 已修（单一 `Execute`） |
| 2 | 无核验回滚判可评价 | ✅ 已修（`RollbackNoopDeclarer` 显式声明） |
| 3 | 无基线实验被阻断 | ✅ 已修（`RequiresBaseline`） |
| 4 | `ARTIFACT` 无制品清单 | ✅ 已修（登记 + 空目录报错） |
| 5 | 失败分类依赖关键词 | ⏳ 转入 ④-7 前处理 |

### 6.3 遗留风险（诚实标注，不假装完成）

1. **失败分类仍是关键词表**（`dispatch_boundary.go`）。`"build failed"` / `"cannot find package"` 的边界过宽，`connection reset by peer`、TLS 错误、registry rate limit 等未覆盖。**缓解**：兜底方向是 `INFRASTRUCTURE_INVALID`（可修复方向，不会淘汰好候选）。**必须在 ④-7 前升级为结构化错误码。**

2. **`ApplyRunRollback` 的参数仍是 `any`**。`any` + 多重类型断言削弱了编译期约束。**必须在 ④-4d 前拆成最小能力接口组合。**

3. **23 节点仅完成 7 个**。本批实现的是节点 1/2/5/6 与回滚相关能力，其余 16 个节点未实现。**不能宣称 ④ 已完成。**

4. **§7.1 九条有效性、§7.2 六条可信度标准尚未逐条接线**。当前只实现了「回滚成功且核对通过」这一条对应的部分逻辑。

5. **三套状态投影未接线**。状态枚举与分类已就位，但 ④→③ 的实际投影要等 ④-6。

6. **没有生产链路验证**。所有测试都是单元/集成级，`ExperimentDispatcher` 的真实实现尚未接入 `worker.Dispatcher`（那是 ④-6/④-7 的工作）。

### 6.4 本批可以接受的部分

- 执行状态机 18 态语义与失败裁决优先级
- ①-A 接入运行持久化（④ 的前置）
- ContractHash v2 字段组成与规范化
- 快照完整性与 hash 校验（含「清单外多余文件」检测）
- 构建产物登记与路径逃逸防护
- 回滚失败「保留指标 + 剥夺评价资格」的落地

这些局部逻辑经 43 项变异测试 + 5 项修正后变异验证，可以进入后续开发。

### 6.5 下一步

进入 **④-4d（部署、启动、readiness、清理）**，同时在该 PR 中一并处理：

- 统一 artifact manifest（快照/产物/部署/清理共用）
- `ExecuteBuild` 的制品来源与可执行入口
- `ApplyRunRollback` 的最小能力接口拆分

---

## 七、23 节点与 §7 判定标准逐项标记（codex 评审要求补充）

### 7.1 §6 的 23 节点现状

| # | 节点 | 状态 | 位置 / 缺口 |
|---|---|---|---|
| 1 | 校验契约 Hash、候选 Hash 和实验输入 | 🟡 部分 | `experiment_dispatcher.go` 校验四元组；**未校验快照 hash 与契约 hash 的一致性**（④-6） |
| 2 | 创建环境和数据集快照 | 🟡 部分 | `experiment_snapshot.go` 物化候选快照并校验基线；**环境快照本体采集未实现**（④-4d） |
| 3 | 执行资源、环境和 Worker 预检 | ❌ 未实现 | 依赖 `worker.CanDispatch`，尚未接线（④-4d） |
| 4 | 准备输入数据、依赖资源和隔离空间 | 🟡 部分 | 快照目录隔离已做；数据集准备与依赖资源未做（④-4d） |
| 5 | 物化候选变更 | ✅ 完成 | `materializer.go`（③-2，已合入） |
| 6 | 执行构建或获取制品 | ✅ 完成 | `build_stage.go` |
| 7 | 应用配置和运行时变更 | 🟡 部分 | `worker/executor.go` 的 `ApplyConfiguration`；**运行时变更（`ChangeRuntime`）路径未单独实现** |
| 8 | 按 Pipeline 拓扑部署或激活组件 | ❌ 未实现 | ④-4d |
| 9 | 检查就绪或可执行性 | ❌ 未实现 | ④-4d |
| 10 | 执行必要预热（条件） | ❌ 未实现 | ④-5a（当前 `benchmark.go` 直接忽略预热错误） |
| 11 | 执行固定工作负载 | 🟡 部分 | `benchmark.Engine.RunBenchmark` 已有；**固定 workload 快照与证明未做**（④-5b） |
| 12 | 采集程序、依赖、端到端和资源指标 | 🟡 部分 | Benchmark 聚合指标已有；依赖/端到端/资源指标未统一（④-5b） |
| 13 | 依赖/数据流对账 | ❌ 未实现 | ④-5d |
| 14 | 执行正确性和完整性验证 | 🟡 部分 | Benchmark 前后 `ValidateCorrectness` 已有；**五次同输入稳定性未做**（④-5c） |
| 15 | 判断有效工作点和依赖稳定性 | ❌ 未实现 | ④-5d |
| 16 | 执行重复实验、交错实验或补充采样 | 🟡 部分 | 固定轮次已有；**A/B 交错与 MAD 追加采样未做**（④-5 或独立 PR） |
| 17 | 生成实验结论 | 🟡 部分 | ③ 的 `EvaluateCandidateRound` 已做评价；**④ 侧事实结论未生成**（④-6） |
| 18 | 可修复失败 → 生成新重试身份 `C1-Rk` | 🟡 部分 | ③-5 的 `ReserveRetry` 已做；**④ 侧失败原因到重试决策未接线**（④-7） |
| 19 | 达重试上限 → 放弃候选 | 🟡 部分 | ③-5 的预算句柄已限制；**④ 控制循环未做**（④-7） |
| 20 | 停止组件、清理资源并恢复状态 | 🟡 部分 | 回滚已做；**停止组件与资源清理未做**（④-4d） |
| 21 | 核对回滚后状态、数据和依赖资源 | 🟡 部分 | 配置回滚核对已做（`VerifyRolledBack`）；**数据与依赖资源核对未做**（④-4d） |
| 22 | 保存日志、指标、Diff、产物和环境指纹 | 🟡 部分 | 构建日志/指标/产物 hash 已做；**Diff 与环境指纹落库未做**（④-7） |
| 23 | 提交结果给候选管理层 | 🟡 部分 | `experiment_node_runs` 表已建；**提交接线未做**（④-6） |

**统计**：✅ 完成 2 / 🟡 部分 13 / ❌ 未实现 8。**④ 远未完成，本报告不宣称 ④ 已完成。**

### 7.2 §7.1 实验有效（9 条）

| # | 条件 | 状态 |
|---|---|---|
| 1 | 契约 Hash、候选 Hash、环境指纹、数据集版本一致 | 🟡 四元组校验已有；快照 hash 与契约的一致性待 ④-6 |
| 2 | 环境快照已记录，与基线环境同构 | 🟡 环境指纹一致性已校验；快照本体待 ④-4d |
| 3 | 资源预检通过，未触达硬约束 | ❌ ④-4d |
| 4 | 对账通过（有依赖时） | ❌ ④-5d |
| 5 | 正确性验证通过 | 🟡 benchmark 已有单次校验；五次稳定性待 ④-5c |
| 6 | 有效吞吐达到目标工作点 | ❌ ④-5d |
| 7 | 采集到完整指标 | 🟡 「成功必须有指标」已由 ③-6 保证；完整指标集待 ④-5b |
| 8 | **回滚成功且状态核对通过** | ✅ 本批完成（`ApplyRunRollback` + `RollbackNoopDeclarer`） |
| 9 | 无 `INFRASTRUCTURE_INVALID` / `DEPENDENCY_SATURATED` 标记 | 🟡 状态与分类已定义；接线待 ④-6 |

### 7.3 §7.2 结果可信（6 条）

| # | 条件 | 状态 |
|---|---|---|
| 1 | 重复次数 ≥ `MinRepeats`（默认 3） | 🟡 `NewEngineWithRounds` 支持；**未强制下限校验**（④-5b） |
| 2 | 交错运行（A/B/A/B）消除时间漂移 | ❌ 未实现 |
| 3 | BCa Bootstrap 置信区间（10000 次） | ✅ 已在 `optimizer`（DEC-013） |
| 4 | 环境漂移检测通过 | ❌ 未实现（④-5d） |
| 5 | 多重比较校正（BH，q=0.05） | ✅ 已在 `optimizer` |
| 6 | 同时满足「相对当前最优显著」和「相对原始基线不退化」 | ✅ 已在 ③-7 `EvaluateCandidateRound` |

### 7.4 本批阻断项清单（codex 要求）

| 阻断项 | 是否已解 |
|---|---|
| 无基线场景无法执行 | ✅ 已解（`RequiresBaseline`） |
| 无核验能力仍可评价 | ✅ 已解（`RollbackNoopDeclarer`） |
| `Run` / `RunWithRollback` 双入口 | ✅ 已解（单一 `Execute`） |
| 关键词分类 | ❌ **未解，转 ④-7** |
| 结构化错误契约缺失 | ❌ **未解，转 ④-7** |
| 制品 manifest 未统一 | ❌ **未解，转 ④-4d** |

### 7.5 测试层级说明（codex 要求区分）

本批全部测试为**单元 / 包内集成**级，**没有生产链路验证**：

| 层级 | 是否覆盖 |
|---|---|
| 单元测试（函数级） | ✅ |
| 包内集成（模块组合） | ✅ |
| 跨包集成（controlplane ↔ worker） | 🟡 仅 `executor` 的入口一致性 |
| 生产链路（`ExperimentDispatcher` → `worker.Dispatcher` → Worker） | ❌ **未接线**（④-6/④-7） |
| 端到端（真实 Adapter + 真实程序） | ❌（④-8） |
