# P1-3 阶段报告 —— 依赖对账下沉到生产执行路径

> 报告编号：P1-3（承接 ④-9 报告 ⑧ 与 N32 决策）
> 时间：2026-12-06
> 覆盖 PR：#132 – #143（12 个）
> 结论：**P1-3 完成（T01–T06）**，但 **④ 阶段仍不能 ACCEPTED**（理由见 §7）

---

## 1. 平台定位与本任务的位置

引 `plan.md §1` 与 `docs/design/phase-4-consensus.md §2`：

> RSI 是一个**通用程序自动调优平台**。它不负责「什么程序」，也不负责「优化什么维度」，
> 它负责**调优过程本身**：提出假设 → 设计实验 → 执行实验 → 评价结果 → 沉淀知识。

④ 是**执行层**，职责是「把一次实验正确地跑完，产出三样事实：原始指标、正确性结论、回滚事实」。

**P1-3 是 N32 决策里「把死路径中做对的事搬到活路径」的第三项**（前两项：P0-1 预热分流、P0-2 回滚核验）。

### 1.1 这个任务的特殊性

P0-1 / P0-2 都是「**规则已定、只是位置错**」，下沉即可。P1-3 不同：

> **对账需要 `Expected`（期望依赖清单），而生产侧没有任何地方产生它。**

这意味着 P1-3 不只是「下沉」，还需要判断「没有 `Expected` 时对账是否还有价值」。

架构师的结论是：**有价值，但价值不在「对账」**（`Missing`/`Unexpected`/`VersionDrift` 必须有声明才成立），
而在两件附带事实上——`UNOBSERVED`（适配器自己说「没法观测」）与 `LIVE_UNHEALTHY`（探到不健康）。

---

## 2. 需求

| # | 需求 | 不做会怎样（失败场景） |
|---|---|---|
| R1 | 依赖不可观测时**如实说「未核对」**，不许报成「无需对账」 | starrocks 没配 DSN 时报告写「无外部依赖，无需对账」—— **用户以为环境已确认** |
| R2 | 观测事实必须**真是探测结果** | 没探测却宣称「不健康」/ 用**猜的端点**判健康 —— 两个方向都会误导 |
| R3 | 声明与观测必须**逐字对齐** | 漏一条 ⇒ 配置正确的用户被判 `Unexpected` ⇒ **剥夺资格**（惩罚做对了的人） |
| R4 | 「没核对」与「核对通过」必须**可区分** | 二者都读成空数组 ⇒ 结论相反的事被当成同一件事 |
| R5 | 部分未探测**不得剥夺资格** | 最常见的配置形态被判不可用 ⇒ 默认路径产出零个可用候选 |
| R6 | 全部候选被阻断 ⇒ **不许产出「成功状的空报告」** | 「什么都没测」被报成「测了但没有改善」 |
| R7 | 资格剥夺**不得伪装成策略退化** | 平台按一条假结论去降级策略 |
| R8 | 资格在**重启后仍可见** | 用户只知道「候选没进 Pareto」，不知道**为什么** |

---

## 3. 真实实现方案（逐 PR）

### 3.1 PR #132 · T01 + T02

**T01 修掉的两个真缺陷**（都有复现测试）：

**① `Expected` 为空先返回，`UNOBSERVED` 永远不可达**

```go
// reconcile_stage.go:155-159（修前）
if len(in.Expected) == 0 {
    out.Status = ReconcileSkipped
    out.Reason = "无外部依赖，无需对账"
    return                       // ← 先返回了
}
// :161 才检查 Observed —— 永远走不到
if !in.Observed { ... }
```

> ⇒ starrocks 没配 DSN（`Observed=false`）时报 **`SKIPPED`「无外部依赖，无需对账」**
> ⇒ **把「没法核对」说成「无需核对」** —— 正是该文件 `:65-69` 自己禁止的行为。

**② 两个领域 Adapter 报假事实**

| Adapter | 假事实 |
|---|---|
| `pulsar` | `adminURL` 为空仍产 broker 事实，`Healthy=false`（**没探测却宣称不健康**） |
| `starrocks` | `STARROCKS_BE_HTTP` 未设时用**猜的端点** `127.0.0.1:8040` 判健康 |

**工程师发现的细节**：猜测端点**恰好通了 ⇒ 判健康**。所以它既可能造成假不健康、也可能造成**假健康** —— 两个方向都错。

**修法**：新建 `internal/adapter/dependency_reconcile.go`（`GateDependencies` 判定树），
`LiveDependencyFact` 增 `NotProbed` 字段，`reconcile_stage.go` 从 396 行降到 162 行（改为类型别名 + 转发）。

**T02**：`Manifest.Dependencies []string`（声明载体）+ 4 个资格码 + `DTO.Candidate.Qualifications`（补 P0-2 的可见性缺口）。

### 3.2 PR #135 · T03 门禁接线

**落点**（判定在 `adapter`，`optimizer` 只翻译）：

```
adapter.SnapshotDependencies(a)        → 取声明 + 采集事实
adapter.GateDependencies(snap, policy) → 产结论
optimizer.DependencyQualifications(v)  → 只翻译成 Qualification
```

与 P0-2 严格同构（`adapter.AssessRollback` → `optimizer.RollbackQualifications`）。

**四类接线**：`engine` 基线 / `engine` 候选 / `agent` 基线 / `agent` 参数候选 / `agent` 源码候选。

**候选门禁 `Block` 必须先回滚再 `continue`** —— 漏回滚会让下一个候选跑在上一个留下的**脏配置**上，指标被污染且看不出来。

### 3.3 PR #136 · 全阻断判据的分母

架构师审出：`agent` 侧分母是「进过门禁的候选数」，`engine` 侧却是 `len(configs)`。于是：

```
3 个 apply 失败 + 2 个被阻断 ⇒ depBlocked(2) != len(configs)(5)
⇒ 不中止 ⇒ evals 仍为空 ⇒ 照样产出空报告并置 COMPLETED
```

**§4.3.1 想堵的那件事，从旁边漏了回去。** 修法：`depGated` 做分母。

### 3.4 PR #139 · T04 清点 + 验收

**T06 清点**（`Supported=true` ⇔ 实现 `ConfigRollbacker`）：

| Adapter | 回滚能力 | 核验 | 后果 |
|---|:---:|:---:|---|
| go / cpp / java / js / py | ✗ | ✗ | `NOT_ATTEMPTED` ⇒ 指标可用 |
| **csharp / php / starrocks / pulsar** | **✓** | ✗ | `UNVERIFIED` ⇒ **每个候选被剥夺** |
| rust | ✓ | ✓（全库唯一） | `VERIFIED` ⇒ 可用 |

`RollbackIsVerifiableNoop` **全库零实现**。

**⚠️ 我此前的「影子评估已失灵」判断被工程师纠正**：回放只取 `SourceType=binary` 工件（`meta.go:222`），
而 binary 的四个程序 Adapter 都无回滚能力 ⇒ 不受影响。`csharp-demo`/`php-demo` 是 `source`。

**准确结论**：**4 个程序的实时报告已失去 Pareto/改善率**；影子评估是下一个受害者，不是当前的。

### 3.5 PR #141 · T06 资格剥夺不误判为策略退化

`optimizer.Report.QualificationsDisqualified` + `replay` 两档：

| 情形 | 处置 |
|---|---|
| `front` 空 **且** 有剥夺 | `Error` 非空（Skipped）+ `Notices` 一条 |
| **部分**剥夺（`front` 非空） | **照常判定** + `Notices` 一条 |
| 无剥夺 | 完全不进入（零新增噪音） |

### 3.6 PR #142 · T05 资格落库（P1-3 唯一 schema 变更）

`model.Evaluation` 加可空 jsonb 列 `qualifications` + `QualificationsStatus`（`recorded` / `not_persisted`）。

**`nil` vs `[]` 必须区分**（结论相反）：

| 值 | 含义 |
|---|---|
| `nil` | 旧行**未记录** ⇒ 「不知道」 |
| `[]` | 记录过、无问题 ⇒ 「核对过没有问题」 |

**写侧：空也写非 nil 空切片** —— **真源的第一个守护点是写入，不是读取**。

### 3.7 PR #143 · 两条守卫

| 守卫 | 守什么 |
|---|---|
| `qualification_status_guard_test.go` | 禁止 `len(Qualifications)==0` 判断「无资格」（带自检） |
| `replay_notice_contract_test.go` | `Error` 不得泄漏进用户可见说明（跨包契约） |

---

## 4. 测试报告

### 4.1 全量结果（`go clean -cache` 后，`-p 1` 串行）

```
ok  model        1.3s     ok  store          16.0s
ok  controlplane 26.7s    ok  optimizer      8.4s
ok  replay       0.3s     ok  adapter        37.3s
ok  agent        11.1s    ok  worker         12.0s
ok  experiment   0.9s     ok  benchmark      44.2s
```

**唯一失败**：`internal/adapter/pulsar` 的 `TestPulsarValidateCorrectness` 超时 306s
—— 需真实 Pulsar 集群（`localhost:6650`），**既有环境依赖**，与本批无关。

> ⚠️ **但这意味着「全量测试全部通过」这句话不成立**，必须如实写成
> 「**10 个包通过，1 个包因环境依赖失败**」。
>
> 影响：Pulsar 相关的改动（本批改了 `pulsar/dependency.go` 的假事实）
> **只有单测与代码审查证据，没有真机证据**。这是**交付验证完整性**上的一个缺口，
> 不归因于本批代码，但也不能当作"已验证过"。

### 4.2 变异测试明细

| 阶段 | 项数 | 检出 | 说明 |
|---|---:|---:|---|
| T01 | 13 | 13 | 含 M13「把立项缺陷装回去」 |
| T03 | 14 | 12 | 2 个等价变异体（`v.Block ||` 冗余防御 / 采集后早退） |
| T05 | 9 | 9 | 含 T5-8 结构守卫、T5-9 契约守卫 |
| T06 | 5 | 5 | 含 T6-4「先报 GREEN、清缓存后 RED」 |

### 4.3 假绿与等价变异（本批新增）

**⑨ 编译失败 ≠ 测试抓到**

T5-2/T5-3 第一版报 `build failed`（删 `TrimSpace` 后 `strings` import 未使用）——
那是**编译失败**，不是「测试抓到」。若记成「变异被抓住」，覆盖率就是**虚报**的。

> **判定变异存活/被杀，证据的可信度取决于来源，不取决于样子。**

**⑩ 变异存活的第一假设是「缺覆盖」，不是「等价」**

T5-1（历史侧初始 status 不填）第一轮存活，因为前四条测试**都有评价行**，
覆盖不到「连评价行都没有」这条路径。补测试后才红。

> 判定等价的依据必须是**语义论证**（本批唯一被判等价那处 `v.Block ||`，
> 依据是「BLOCKED 时码已清空」，那是论证不是沉默）。

**⑪ 状态断言对 observed 不敏感**（T01 阶段）

我要求的验收断言「`Expected` 为空 ⇒ `SKIPPED`」**对 `Observed` 不敏感** ——
`ReconcileDependencies` 在 `len(Expected)==0` 处**先短路返回**，根本不看 `Observed`。
把 goadapter 改成 `observed=false` 后那条断言**照样通过**。

> **验收标准本身也可能有空洞，这比测试夹具的空洞更隐蔽。**

### 4.4 测试通过 ≠ 生产链路已接线

| 能力 | 单元测试 | 生产链路 |
|---|---|---|
| 对账判定树 | ✅ | ✅（`engine`/`agent` 四处接线） |
| 声明载体 | ✅ | ✅（`SnapshotDependencies` 读取） |
| 资格可见（live） | ✅ | ✅（DTO） |
| 资格可见（历史） | ✅ | ✅（T05 落库） |
| 资格剥夺不判退化 | ✅ | ✅（`replay` 两档） |

---

## 5. 团队协作过程

本阶段两次组队（`software-rsi-p13`、`software-rsi-n32`），成员：架构师 + 工程师。

### 5.1 我犯的三个错（都被成员纠正）

| # | 我的错 | 纠正者 | 实际 |
|---|---|---|---|
| 1 | 用 `UNOBSERVED` 构造阻断 | 自己实测 | **默认策略下 `UNOBSERVED` 不阻断**，只剥夺资格 |
| 2 | 让基线期就阻断 | 自己实测 | **基线门禁先于候选门禁**，走不到候选分支 |
| 3 | **「影子评估已失灵」** | **工程师** | 回放只取 `SourceType=binary` ⇒ 那 4 个都是 `source` |

> **共同错因：我用「链路应该会这样走」替代了「跑一遍看它实际走哪」。**

### 5.2 架构师纠正自己的两处

| # | 原裁决 | 纠正 | 为什么重要 |
|---|---|---|---|
| 1 | 「照 `PracticalEffects` 缺缺失先例**回落**」 | 资格缺的是**事实**不可回落，不能「用今天的资格给历史评价背书」 | 这正是本批在治的病，换个位置复现 |
| 2 | 「补守卫**或**把断言搬到被描述实现旁」 | 那个「或」是**伪选项** —— 搬过去只是把问题换个方向 | 读 `Execute` 的人又看不到它了 |

### 5.3 我拒绝/修正的成员判断

- 拒绝工程师「加 `Declared bool`」的倾向（架构师定）：**「本程序没有外部依赖」只有观测方能证明**，Adapter 无法自证。
- 修正工程师「T3-14 记为覆盖重叠」：准确说法是「**被结构守卫覆盖**；行为测试因该场景基线期也有码而不可区分」。

---

## 5.4 codex 评审（本报告送审）

评审请求：给出报告路径与三条要点（§7.3 遗漏 / §6 过度概括 / 报告是否合格）。

### codex 结论（原文摘录）

> 1) **有遗漏**。§7.3 未明确列出 `TestPulsarValidateCorrectness` 因缺少真实 Pulsar 集群而失败，
> 以及全量测试并非完全通过；也应强调这会影响"**交付验证完整性**"，但不一定归因于本批代码。
>
> 2) 第 4 条"`go clean -cache` 之前不许断言"**过度概括**。准确表述应限定为：
> 涉及缓存、编译产物或变异测试的结论，必须先清缓存验证；**普通测试断言不必一律清缓存**。
>
> 3) **可作为 P1-3 的阶段交付记录，但不能作为 ④ 阶段 ACCEPTED 记录**。
> 报告已包含范围、实现、测试、限制、交付物和后续事项；
> 不过仍需同步 TASKS/ROADMAP/状态文件，并明确测试失败与 BLOCKED 状态。

### 我方处置

| # | 意见 | 处置 |
|---|---|---|
| 1 | §7.3 遗漏 Pulsar | **已补**：§7.3 新增一行 + §4.1 加警示块，明确「10 个包通过、1 个包因环境依赖失败」**不等于「全量通过」**；Pulsar 改动**只有单测与代码审查证据，没有真机证据** |
| 2 | 第 4 条过宽 | **已收窄**：改为「涉及缓存/编译产物/变异结论时」才必须清缓存，普通测试结果不必 |
| 3 | 不能作为 ④ ACCEPTED | **已在 §7.1/§7.2 明写**「P1-3 完成，④ 仍不能 ACCEPTED」，并列了 4 条理由 |

**第 1 条是最实质的批评**：我在 §4.1 写了「唯一失败……与本批无关」，
这句话本身是真的，但它让读者以为可以忽略 —— **而「全量通过」与「10/11 通过」是两件事**。
更重要的是：本批**改了 `pulsar/dependency.go`**（修假事实），
那个改动**没有真机验证**。这必须写进限制，不能只写「与本次改动无关」。

**第 3 条与我的判断一致**，但 codex 补了一个我漏的动作：**同步 TASKS/ROADMAP/状态文件**。
本报告只更新了 `phase-4-backlog.md`，`TASKS.md` / `ROADMAP.md` 的 P1-3 状态尚未同步 —— 已列入 §7.5。

---

## 6. 本批确立的 8 条工程纪律

| # | 纪律 | 出处 |
|---|---|---|
| 1 | **一条主语是时间窗口的注释，必须在窗口打开时提交** | 惰性标记（PR #134） |
| 2 | **名字声称覆盖 X、实际只走 Y 的用例，比没有这个用例更坏** | 不可达测试格 |
| 3 | **`Status` 不得比 `codes` 更乐观** | 不变量测试 |
| 4 | **涉及缓存/编译产物/变异结论时，`go clean -cache` 之前不许断言**（普通测试结果不必一律清缓存 —— 初版这里的表述过宽，已按评审收窄） | 三次缓存误报 |
| 5 | **编译失败 ≠ 测试抓到** | T5-2/T5-3 |
| 6 | **变异存活的第一假设是「缺覆盖」，不是「等价」** | T5-1 |
| 7 | **一条断言的失效点与误导点不在一处时，光靠注释必然失效** | 跨包 `replayNoticesOf` |
| 8 | **防止回归的办法不是阻止删除，而是记录删除的理由** | 「唯一的坑」/ T3-14 |

**母原则**（架构师提炼，供跨项目移植）：

> **在写「我验证了 X」之前，先问「这条证据是怎么产生的」。**

三种证据同源：编译产物（过期缓存）/ 测试结果（`build failed` ≠ 抓到；`GREEN` 可能是缓存）/ 覆盖判断（变异存活）。

> ⚠️ **母原则不能替代可执行动作** —— 原则给跨项目移植用，动作给当场执行用。

---

## 7. 最终结论

### 7.1 判定

**P1-3 完成（T01–T06 全部落地）。** 但 **④ 深度补强仍未收口**。

> 术语澄清：`ROADMAP.md:12` 的 **P4 已 ACCEPTED**（MVP 可运行）。
> 本报告说的「④」指 P4 内部的**执行层深度补强**，
> 所以准确说法是「**补强未收口**」，不是「阶段未 ACCEPTED」（见 §7.6）。

### 7.2 为什么 P1-3 完成而 ④ 仍不能 ACCEPTED

P1-3 完成的是「把对账从死路径搬到活路径」，**不改变 ④ 的整体判定**：

| 项 | 状态 |
|---|---|
| N32（④ 流水线不是执行路径） | ❌ **BLOCKED** —— 仍是「没有驱动器的判定规格」 |
| F12 的 `WarmupScope` | ✅ 已改结构化，但 **N31**（`FailureStage` 无生产者）仍挂 |
| N38 `RollbackNoopDeclarer` | ⏳ 仍无诚实实现者 |
| N39 `SuccessFacts` 四 bool | ⏳ 表达不了设计表行 2 |

### 7.3 已知限制（必须进发布说明）

| 限制 | 影响 |
|---|---|
| **`VersionDrift` 生产不可达** | Adapter 无从知道用户集群版本 ⇒ 版本对账**只能由测试覆盖** |
| **4 个 Adapter 缺 `VerifyRolledBack`** | csharp/php/starrocks/pulsar 的候选全部被剥夺资格 ⇒ **实时报告前沿与改善率恒为空** |
| **T05 之前的评价行无资格数据** | 显式标记 `qualifications_status=not_persisted`（「不知道」），**不是**「无资格问题」 |
| **回放同样跑依赖门禁** | 这是**对的**（规则可钉住、事实不可钉住），但「同一工件不同时刻结论可能不同」是回放**固有性质** |
| **`internal/adapter/pulsar` 无法在无集群环境验证** | `TestPulsarValidateCorrectness` 超时 306s（需真实 Pulsar `localhost:6650`）⇒ **全量测试并非 100% 通过**，Pulsar 相关改动只能靠单测 + 代码审查，**没有真机证据** |

### 7.4 一件不能让人误解的事

**T06 只让结论变诚实，不解决问题。**

落地后那 4 个程序的回放会从「恒判退化」变成「**恒被 Skipped**」⇒ `Metrics.Tasks == 0` ⇒ 有效回放任务不足 ⇒ **策略仍然不晋级**，只是理由正确了。

> 二者都不理想。但「**无法评价**」是诚实的，「**评价为退化**」会让平台按一条假结论去降级策略。
>
> **并列待办**：给那 4 个 Adapter 补 `VerifyRolledBack` / `RollbackNoopDeclarer`。T06 不能替代它。

### 7.5 下一步

| 优先 | 项 | 说明 |
|---|---|---|
| 🔴 | **N32 剩余（S1 物理隔离）** | 我倾向缓做：`internal/warmup` 已下沉、守卫已生效，物理隔离的紧迫性下降而回归风险是实打实的 |
| 🟠 | **N40 并列待办** | 补 4 个 Adapter 的核验（否则那 4 个程序的策略永远无法评价） |
| 🟡 | N31 / N38 / N39 | F12 生产者 / Noop 声明 / SuccessFacts |
| 🟢 | F2/F4/F5/F7/F10/N6/N13/N14/N29/N33/N34/L1 | 低优先 |

### 7.6 关于 codex 要求「同步 TASKS/ROADMAP」的核实结果

codex 建议同步 `TASKS.md` / `ROADMAP.md`。**我核实后认为不该改**，理由如下：

| 文件 | 实际内容 | 结论 |
|---|---|---|
| `TASKS.md` | P1–P9 十阶段的**阶段级**任务表（P9-01 …） | ④ 的 P1-3 是**阶段内部项**，不在这个粒度上 |
| `ROADMAP.md` | P0–P9 **全部 ACCEPTED** + 一张「深度补强」表 | P1-3 属于「逻辑已齐、待做深」这一类，但它不是 ROADMAP 已列的那 7 项之一 |

**更重要的发现（必须澄清的一处术语混乱）**：

| 来源 | 说法 |
|---|---|
| `ROADMAP.md:12` | **P4 = ACCEPTED**（「MVP 验收」标准） |
| 报告 04–09 | 「④ 阶段仍未 ACCEPTED」 |
| `plan.md` | **grep 无 `④`** —— 这个符号是项目内部对「阶段 4 执行层」的简称 |

**两者不矛盾，但容易被读成矛盾。** 准确表述应该是：

> **P4 作为阶段已 ACCEPTED（MVP 可运行）。**
> 本系列报告里的「④」指的是 **P4 内部的执行层深度补强**，
> 「④ 未 ACCEPTED」应读作「**执行层深度补强尚未收口**」，
> 不是「阶段失败」也不是「平台不可用」。

这个区分很重要 —— 否则读报告的人会以为整个 ④ 被卡住了。
**建议后续报告统一写成「④ 深度补强未收口」，不再用「④ 阶段未 ACCEPTED」。**
（本报告 §7.1 的措辞已按此调整。）

**不修改这两个文件的理由**：它们是**阶段级**记录，把 P1-3 这种内部拆项写进去
会让「阶段状态」这个粒度被稀释。P1-3 的正确归档位置是 `phase-4-backlog.md`
（已更新）与本报告。

---

## 附录：本批交付物

**代码**
- `internal/adapter/dependency_reconcile.go`（判定树，468 行）
- `internal/adapter/dependency.go`（`NotProbed` / `Probed` / `UnhealthyNow`）
- `internal/warmup/`（P0-1，叶包）
- `internal/optimizer/qualification.go`（资格载体）+ `dependency_gate.go`（翻译）
- `internal/replay/qualification_skip_test.go`（T06）
- `internal/controlplane/candidate_dto_parity_test.go`（T05）
- `internal/controlplane/qualification_status_guard_test.go`（守卫）
- `internal/controlplane/replay_notice_contract_test.go`（跨包契约守卫）

**文档**
- `docs/design/p13-dependency-reconcile-decision.md`（785 行，唯一依据）
- `docs/design/p13-dependency-reconcile-class.mermaid`
- `docs/design/p13-dependency-reconcile-sequence.mermaid`
- `docs/design/phase-4-consensus.md` §8.1
- `docs/design/n32-dual-execution-layer-decision.md` §3.2
- `docs/acceptance/phase-4-backlog.md`（N31/N36/N37/N38/N39/N40）
