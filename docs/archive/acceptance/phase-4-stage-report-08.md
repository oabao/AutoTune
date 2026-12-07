# ④-9 阶段报告（⑧）—— 生产装配收尾、方法学加固与能力标签校准

> 报告编号：④-9（第八份，承接 01~05、④-5d、④-7）
> 时间：2026-12-06
> 覆盖 PR：#118 – #123（6 个）
> 结论：**④ 阶段仍未 ACCEPTED**（见 §6）——理由与 ④-7 不同，见 §6.3
>
> **⚠️ 2026-12-06 补记**：本报告的 §6.3 / §8.2 部分结论已被 N32 推翻。
> 23 节点流水线**不是「未接线的第二执行路径」，而是没有驱动器的判定规格**
> （节点 11 不跑负载、节点 12 的样本依赖零调用的执行层、节点 21 的
> `LastRollback` 唯一赋值点是测试）。决策见
> `docs/design/n32-dual-execution-layer-decision.md`。

---

## 1. 平台定位

引 `plan.md §1` 与 `docs/design/phase-4-consensus.md §2`：

> RSI 是一个**通用程序自动调优平台**。它不假定被优化的是什么类型的程序，
> 也不假定优化维度。平台负责的是**调优过程本身**：提出假设 → 设计实验 →
> 执行实验 → 评价结果 → 沉淀知识。

④ 是**执行层**，唯一职责：

> 接收 ③ 下发的实验请求（四元组 + 工作区），在 Worker/Sandbox 里把**一次实验**
> 跑完，产出三样事实：**原始指标、正确性结论、回滚事实**。

**④ 不做评价结论。** 这条边界在 ④-9 期间没有被突破：本轮所有改动都集中在
「怎么把一次实验正确地跑起来并如实汇报」，没有引入任何「候选好不好」的判断。

### 1.1 本阶段对定位的一个新理解

④-7 我把定位理解为「产出事实」，④-9 补上了一个此前没说清的维度：

> 「事实正确」不仅指结果对，还指「用了哪个东西跑」这件事本身可推理。
>
> **⚠️ 这是本报告基于 N30 的推论，不是 `plan.md` / 设计文档的原文。**
> codex 评审指出这一条「有过度发挥」，我接受该批评：
> 把它作为**本阶段的工作假设**是合理的（它确实指导了 N30 的修法），
> 但不应写成对平台定义的补充。若后续要把这条上升为共识，
> 必须先写入设计文档并评审。

N30 是这个理解的产物：worker 能力标签里混入 `cargo`（包管理器）这种非语言项，
本身不影响任何一次实验的数值，但它让「这台机器能跑哪种语言」**不可推理**。
执行层对外声明的事实，必须能被第三方独立验证 —— 包含它的能力自述。

---

## 2. 需求

本阶段（④-9）的目标不是新功能，而是**关掉 ④-7 遗留的两个阻断项**，
并在过程中加固工程基础。逐条列出：

| # | 需求 | 不做会怎样（失败场景） |
|---|---|---|
| R1 | ③ 与 ④ 共用**同一份** JobSpec 构造逻辑 | 两份口径静默漂移：同一种语言在一条路径能派发、另一条「没有匹配 worker」，症状只是「分布式没生效」，**不报错** |
| R2 | 装配必须有**唯一入口**，调用方无需知道要装哪些部件 | 「机制做了但没装配」—— 我本轮之前已连犯三次（#101/#107/#109-110），每次都没有测试能发现 |
| R3 | 测试必须**稳定**：同一命令连跑结果一致 | 回归结果不可信 ⇒ 每个 PR 的「全绿」都可能只是运气 |
| R4 | 测试的「通过」必须来自**生产代码**，不是测试里复刻的副本 | 断言副本时，生产坏了测试仍绿 —— 这是最隐蔽的假绿 |
| R5 | 三处构造的等价性要能**被证明**，不是被声称 | 「我觉得等价」在评审里没有价值 |
| R6 | worker 的**能力自述**必须可推理 | 声明「支持 cargo」这类伪命题会让按能力路由/展示的后续功能出错 |
| R7 | 任何「过滤条件」都要有能走到它的测试 | 真实数据只有一种类型时，`if x.Type != T` 形同虚设 |

R3–R4 是 ④-9 新提出的：**它们不是功能需求，而是「前面几轮为什么反复出问题」的根因**。

---

## 3. 真实实现方案（逐 PR）

### 3.1 PR #118 —— ③ 的 `remoteJobSpec` 委托 ④（N26）

**问题**：两份 JobSpec 构造

| 位置 | 做法 |
|---|---|
| ③ `runner.go` `remoteJobSpec` | `NewJobSpec` + `Describe()` 覆盖 AdapterID/Version + `CanonicalLanguage` 归一到 Capabilities |
| ④ `RegistryJobSpecSource.BuildJobSpec` | 从注册表取 AdapterID |

**修法**：
- `job_spec_source.go` 新增 `BuildJobSpecForRun`，与 `BuildJobSpec` 共用 `adapterIdentityOf`
- `AdapterID` 取值顺序：`a.Describe()` → `rs.AdapterID` → 注册表声明 → **报错**
- `runner.go` 的 `remoteJobSpec` 降为**薄委托**（只固定「默认资源需求」+「注册表兜底」）
- `CanDispatch` / `DispatchAndWait` / 两处进程内回退 **一行未动**

**必须保留 `CanonicalLanguage` 归一化的理由**（写进代码注释）：

> Worker 侧 `bootstrap.Builtins()` 暴露的是 `"go"/"cpp"` 小写标签，
> 直接透传 `"Go"` 会让 `dispatcher.CanDispatch` **恒为 false**
> （永远回退进程内，症状只是「分布式没生效」，不报错）。

**同时修复的既有缺陷（N28）**：`internal/controlplane` 测试随机失败。
根因是**两个 `go test` 进程同打 `rsi_test_cp`**，A 的 `TRUNCATE` 落在 B
「刚写完、还没读」的窗口。修法：`TestMain` 用 PostgreSQL **session 级咨询锁**
做跨进程互斥。锁必须钉在**同一条物理连接**上（`sqlDB.Conn` + exec），
否则池里取两次会拿到不同后端，`unlock` 变空操作。

### 3.2 PR #119 —— 测试共用连接池

#118 的咨询锁减少了并发，但**每个测试仍各开一个连接池且从不 Close**。
18 处 × 多连接累积打满 `max_connections(100)`，报 `too many clients already`。

修法：`TestMain` 全局建**一个**池，16 个测试文件改用 `cpTestDB(t)`。

**刻意保留「每个测试自己 `ResetDB`」**：`TestSeedDemoAdminIdempotent` 的
首次/二次 seed 对比、`TestAdapterServiceSetStatusIdempotent` 的前置状态
都依赖它，统一到 `TestMain` 会**改变测试语义**。

耗时 25–40s → 18–36s。

### 3.3 PR #120 / #121 —— 清理与登记

- #120：删掉无调用点的 `cpTestRepo` helper（死代码会误导后人以为是标准入口）
- #121：登记 N29（`rsi_test_domain` 两个连接池未关，影响小）

### 3.4 PR #122 —— 适配器身份解析下沉 `worker`（N27）

**问题**：`internal/agent/agent.go` 有**第三份** JobSpec 构造，且不能反向
import `controlplane`（`controlplane` → `agent` 会成环）。

**可行性确认**：`worker` 已 import `adapter`，而 `adapter`/`benchmark`
都不 import `worker` ⇒ 下沉不成环。

**新增 `internal/worker/adapter_identity.go`**：

| 符号 | 作用 |
|---|---|
| `AdapterIdentity` | 三字段装在一个类型里，**避免调用方只应用其中一部分** |
| `ResolveAdapterIdentity` | `Describe()` 优先 → 三字段各自独立回落 → 归一化 |
| `ApplyAdapterIdentity` | 写入三字段；Capabilities **追加** |
| `NewJobSpecWithAdapter` | 单点入口 |
| `DefaultRunRequirements` | `{CPU:1, MemoryMB:512}` 单点定义 |

**写法比 #118 更简洁**：兜底值先写入，只在 manifest 给非空值时覆盖 ——
让「manifest 字段为空」与「没有 manifest」走同一条路径，不会出现两份回落逻辑。

**两处如实声明的行为变化（判定可接受）**：

| 变化 | 核实结论 |
|---|---|
| agent 的 `Requirements.Capabilities` 从 `[]string{}` 变 `nil`（JSON `[]`→`null`） | `hasAllCapabilities` 遍历的是 **`req`** 而非 `caps`，而 agent 传的 `req` Capabilities 为空 ⇒ 语义完全等价 |
| manifest 字段为空时不再覆盖 RunSpec 声明 | 方向是「不再丢上游声明」，与 #118 确立的口径一致 |

### 3.5 PR #123 —— worker 能力标签只取 `manifest.Language`（N30）

**真实问题**：`rsi-worker` 推导出 **13 个**能力标签，而内置只有 **8 个**语言适配器。

```
修复前：[cpp csharp go java javascript typescript js ts php python rust rs cargo]  (13)
修复后：[cpp csharp go java javascript php python rust]                            (8)
```

多出的 5 个（`js`/`ts`/`rs`/`cargo`/`typescript`）是**别名与工具名**。
关键事实：`ResolveLanguage` 匹配的是 **`manifest.Language`**（`registry.go:262`），
**不是** `SupportedLanguages` —— 别名对解析毫无作用，却污染了能力标签。
`cargo` 甚至是包管理器不是语言。

**修法**：新增 `worker.CapabilitiesFromRegistry`，只取 `manifest.Language`，
且只取 `Type == language` 的适配器。

**为什么下沉到 `worker` 而不是留在 `cmd/rsi-worker/main.go`**：

> 放 `main` 里无法被测试直接调用 ⇒ 测试只能**复刻一份推导逻辑**去断言 ⇒
> 生产改了而测试没改时测试仍绿（断言的是副本，不是生产）。

---

## 4. 测试报告

### 4.1 单元测试

| 包 | 结果 |
|---|---|
| `internal/worker` | ok（14.7s） |
| `internal/controlplane` | ok（23.7s，连跑 5 次稳定） |
| `internal/adapter` | ok（33.9s） |
| `internal/agent` | ok（9.9s） |
| `internal/experiment` | ok（1.0s） |
| `internal/store` / `internal/model` | ok |

### 4.2 新增测试

| 文件 | 测试数 | 覆盖 |
|---|---|---|
| `controlplane/job_spec_source_test.go`（增） | 7 | `BuildJobSpecForRun` + **差分等价 18 组合** |
| `controlplane/testmain_test.go` | — | 跨进程咨询锁 + 共用连接池 |
| `worker/adapter_identity_test.go` | 8 | 解析/应用/推导 |
| `agent/adapter_identity_test.go` | 若干 | agent 侧差分 |
| `controlplane/adapter_identity_equivalence_test.go` | 2 | 三处等价 |
| `controlplane/worker_capability_coverage_test.go` | 4 | 能力标签 + `remote_exec` 门槛 |

### 4.3 变异测试明细

| 项 | 变异 | 结果 |
|---|---|---|
| M1 | 去掉 `CanonicalLanguage` 归一化 | ✅ |
| M2 | 去掉注册表回落 | ✅ |
| **M3** | 把 `append` 改成替换 | **⚠️ 等价性用例全绿** |
| M3b | 去掉版本回落 | ✅ |
| M4 | 空增量也写入（nil → `[]string{}`） | ✅ |
| M5 | 给默认需求塞 `remote_exec` | ✅ |
| V1–V5 | 我独立重做 | ✅ |
| **X2** | 去掉 `AdapterTypeLanguage` 过滤 | **⚠️ 首轮未检出** |

### 4.4 假绿模式（本阶段新增两条，累计七条）

**⑥ 等价性测试对语义变异免疫（M3）**

三处走**同一实现**时，等价性测试只能证明「**没有第二份**」，
不能证明「**这一份是对的**」。M3 把 `append` 改成替换，
**24 个等价性用例全绿**，只有 `worker` 包的单元测试红了。

| 测试类型 | 能挡 | 挡不住 |
|---|---|---|
| 等价性/差分 | 实现分叉 | **单点实现写错** |
| 单元测试 | 单点实现写错 | 实现分叉 |

**两类都不可省。**

**⑦ 断言的对象不是生产代码（我的两次重犯）**

- 第一版 N30 测试：在测试里**复刻**旧的 `defaultCapabilities` 推导逻辑去断言，
  于是「生产已修好、测试还红」
- 同源：#118 之前 F9 的「机制做了没装配」

> **变异测试结构上抓不到这类**：断言副本时，生产怎么改测试都不动。

**⑧ 过滤条件在真实数据上形同虚设（X2）**

`if m.Type != adapter.AdapterTypeLanguage { continue }` 首轮未检出，
因为内置 8 个适配器**当前全是 `language` 类型**。

> 必须有**构造型测试**（一个 `domain` + 一个 `language`）才能覆盖。

### 4.5 测试通过 ≠ 生产链路已接线

| 能力 | 单元测试 | 生产链路 |
|---|---|---|
| ③ → ④ JobSpec 构造 | ✅ | ✅ `remoteJobSpec` 已委托 |
| agent 侧 JobSpec 构造 | ✅ | ✅ `candidateJobSpec` 已委托 |
| 适配器身份解析 | ✅ | ✅ 三处共用 |
| worker 能力标签 | ✅ | ✅ `rsi-worker` 用新实现 |
| 测试稳定性 | ✅ | ✅ 连跑 5 次一致 |
| F8 可执行入口 | — | ❌ **仍未解决**（见 §6.5） |

---

## 5. 团队协作过程（本阶段实际走了专家团流程）

本阶段按 `software-company` 专家团 SOP 执行，**两次组队**：

| 团队 | 承担 | 关键产出 |
|---|---|---|
| `software-rsi-n26` | N26 + 测试库竞争 | 发现「包内并行」推断错误，给出 `pg_stat_activity` 实测证据；拒绝了我「把清库也收进 TestMain」的会破坏语义的方案 |
| `software-rsi-n27` | N27 + N30 | 发现 M3「等价性免疫」；如实声明三处行为变化 |

### 5.1 工程师三次纠正我的判断

| # | 我的判断 | 实际 |
|---|---|---|
| 1 | 测试随机失败是「包内并行」 | 是**两个 go test 进程**同打一库（探针实测） |
| 2 | 测试随机失败是「连接泄漏」 | 只是完整故事的一半，两个机制叠加 |
| 3 | `local-worker` 能力缺失导致分布式失效 | `local-worker` **不参与** `CanDispatch`（它是进程内执行器） |

三次我都写成了测试，把错误固化下来（`TestLocalWorkerIsNotDispatchTarget` 就是
为我自己的误判留的标记）。

### 5.2 我对工程师的一次拒绝

工程师第一版在 `TestWorkerCapabilityLabelsAreOnePerLanguage` 里
**复刻**了旧推导逻辑。我要求改为直接调用 `worker.CapabilitiesFromRegistry`
—— 理由：「断言副本时生产坏了测试仍绿」。改后测试才真正有约束力。

---

## 6. 最终结论

### 6.1 判定

**④-9 阶段未达成 ACCEPTED。**

### 6.2 已关闭的项

| 项 | 内容 | 关闭于 |
|---|---|---|
| N26 | ③ 的 `remoteJobSpec` 委托 ④ | #118 |
| N27 | 三处 JobSpec 构造收敛到 `worker` | #122 |
| N28 | controlplane 测试跨进程竞争 | #118 |
| N29 | （登记，低优先） | #121 |
| N30 | worker 能力标签只取 `manifest.Language` | #123 |

**④-7 报告里的两个阻断项（N21 生产派发、N22 状态机接线）在 ④-8/④-9 期间均已关闭。**
「JobSpec 装配」这条线现在是**单一实现**：③ Runner / agent / ④ Dispatcher
三处都经同一份 `worker.ResolveAdapterIdentity`。

**但「单一实现」≠「完全等价」**，存在一处**已知且有测试留档**的边界：

> 适配器实例没声明 `AdapterID` 且 `RunSpec` 也没带时（`adapter/registry.go` 的
> 兜底场景），controlplane 回退**注册表声明**（它有注册表），而 agent **没有注册表**
> （也不该有 —— 注册表属于控制面），于是 `AdapterID` 为空，Worker 侧按 ID 解析必然失败。
>
> 证据：`internal/controlplane/adapter_identity_equivalence_test.go:110`
> `TestEquivalenceBoundaryRegistryFallbackIsControlplaneOnly`。

这是 **N27 之前就存在**的差异（旧 agent 实现在同样输入下也产出空 `AdapterID`），
不是本次重构引入的分叉。它属于「agent 执行的候选必须能解析出适配器」这个
**更上层的前提**，不该靠在解析函数里猜。

### 6.3 为什么仍不能 ACCEPTED

**必须先纠正一处我自己的表述失真**：初稿把 F8 / N4 / B3 / B4 写成了
「接线完成后新出现的问题」，这不准确。它们**早在 ④-4 / ④-7 报告里就已记录**，
本轮**没有修复**。

④-7 不能 ACCEPTED 是因为**生产链路没接线**；④-9 把接线做完了，
但**历史阻断项一个都没减少**。所以正确的说法是：

> ④-9 关掉的是「装配类」问题（N26/N27/N30），
> 而「语义正确性类」问题（F8/N4/B3/B4）**从头到尾没动过**。

这不是「新问题」，是「一直没做的事」。 

| # | 阻断项 | 为什么它阻断 |
|---|---|---|
| **F8** | **`ExecuteBuild` 的制品来源与可执行入口** | `BuildOutput` 有 `Artifacts` 清单，但**没有「可执行入口」字段**。下游只能靠 `relocateCommand` 猜 `<ws>/bin/<name>`。**猜错就跑到旧二进制上——指标正常但与候选无关**。这是执行层最核心的正确性问题 |
| **N4** | Adapter 未实现 `DependencyObserver` | 真实带依赖的实验会 `UNOBSERVED`/`BLOCKED`。23 节点里节点 13 的对账五态在真实程序上走不通 |
| **B4** | `checksum` 是否真能反映业务输出一致 | 四级证据的中间两级（checksum/checksum+语义）未经真实程序证实。**B3 更严重：`output_hash` 至今零使用**，最高级证据是空的 |

三条有一个共同点：**都是「真实跑起来才发现」的类型**，而不是装配/接线问题。

**它们的登记时间**（如实追溯，避免让读者以为本轮才发现）：

| 项 | 首次登记 |
|---|---|
| B3 `output_hash` 零使用 | 报告 04 §6.3 |
| B4 `checksum` 语义未证实 | 报告 04 §6.3 |
| N4 `DependencyObserver` | codex R5 B1 |
| F8 制品来源与可执行入口 | 报告 02 §5.4 |

也就是说：**这四项在 ④-7 报告里就已经是「未关闭」状态，④-9 没有动它们。**
本轮把工程地基加固了，但语义正确性一条都没推进 —— 这是本报告最该承认的事实。

### 6.4 逐项标记判定标准

**§7.1（9 条）**

| # | 标准 | 判定 | 证据 |
|---|---|---|---|
| 1 | 23 个节点全部有实现 | ✅ | `TestUnimplementedNodesAreBlocked` 双向对账 |
| 2 | 未注册执行器保持 `pending` | ✅ | 同上 |
| 3 | 回滚成功且核验通过才可评价 | ✅ | `TestNode21ReadsRollbackReport` |
| 4 | 无核验能力必须显式声明 | ✅ | `RollbackNoopDeclarer` |
| 5 | 证据缺失时不做判定 | ✅ | 本阶段又加固两处（`FactsFromExecutionWithCapability` 的能力声明） |
| 6 | 清理锁外调用且独立于业务 ctx | ✅ | `RunPipeline` defer |
| 7 | 指标逐轮 + 按指标双查 | ✅ | `SampleMetricGaps` + `MetricSampleCount` |
| 8 | 回滚失败保留指标但剥夺资格 | ✅ | #105/#107 |
| 9 | 回滚失败必须隔离实例 | ✅ | #106/#107 `isQuarantined` |

**§7.2（6 条）**

| # | 标准 | 判定 | 证据 |
|---|---|---|---|
| 1 | 回跳必须有预算约束 | ✅ | `JumpBudget` 挂 `AttemptContext` |
| 2 | 回跳后必须真的重跑 | ✅ | `TestJumpToWorkloadRerunsOnlySamplingNodes` |
| 3 | 补采样不足时如实判样本不足 | ✅ | 预算用尽报可解释错误 |
| 4 | 四级指纹证据 | 🟡 | 结构齐备，但 `output_hash` **零使用**（B3）、`checksum` 语义未证实（B4） |
| 5 | 预处理降级必须能剔除 | ✅ | `PrepareSamplesForStats` |
| 6 | 执行期对账五态 | 🟡 | 五态已实现，Adapter 未实现 `DependencyObserver`（N4） |

### 6.5 遗留风险（诚实标注）

| 风险 | 严重度 | 处置 |
|---|---|---|
| **F8 可执行入口靠猜** | 🔴 阻断 | ④-10 首要项；会跑到旧二进制上且**指标看起来完全正常** |
| **B3 `output_hash` 零使用** | 🟠 高 | 需改 Adapter，跨模块 |
| **B4 `checksum` 语义未证实** | 🟠 高 | 需真实程序对比实验 |
| **N4 `DependencyObserver` 未实现** | 🟠 高 | 需改 Adapter |
| F12 `WarmupScope` 靠关键词 | 🟡 中 | ④-10 |
| N7 `WorkPointEvaluator` 单维 | 🟡 中 | ④-10 |
| F1 部署降级过宽 | 🟡 中 | ④-10 |
| N6 `VersionDrift` 未持久化 | 🟡 中 | ④-10 |
| F4 `SampleSelection` 未落库 | 🟡 中 | ④-10 |
| F5 节点 9 契约改名 | 🟢 低 | 文档同步 |
| N8 `liveFactsHash` 重复 ID | 🟢 低 | — |
| N13 F11 计数错误 | 🟢 低 | 文档更正 |
| N14 `adapter.Context` 不持 ctx | 🟢 低 | ④-11 |
| N29 `rsi_test_domain` 两池 | 🟢 低 | 若 flake 再查 |
| L1 `input any` | 🟢 低 | 待评估 |

**backlog 现状：34 项已关闭 / 18 项未关闭。** 未关闭项中**没有一项连挂三轮**。

### 6.6 本阶段的方法学沉淀

**假绿模式累计 8 条**（本阶段 +3）：

1. 脚本没生效 / 断言太弱
2. 被测代码是死代码
3. 夹具用零值（需矛盾组合）
4. **等价性测试对语义变异免疫**
5. **断言的对象不是生产代码**（复刻副本）
6. **过滤条件在真实数据上形同虚设**
7. 「有函数」≠「接好线」
8. 「两条路径中少写一处」

**一条协作经验**：

> 工程师三次纠正我的技术判断（并行/泄漏/local-worker 角色）。
> 三次都靠**实测证据**（`pg_stat_activity` 探针）而不是论证。
> 我则纠正了它一次（断言副本）。**互相纠正 + 证据**比单向评审有效。

### 6.7 下一步

**④-10（ACCEPTED 前置）**：

1. **F8**：`BuildOutput` 增加可执行入口，`BuildSpec` 增加 `ExecutableHint`，
   消除 `relocateCommand` 的猜测
2. **B3/B4**：`output_hash` 接入至少一个 Adapter；`checksum` 用真实程序
   做「改一个不影响输出的地方 vs 改一个影响输出的地方」对比实验
3. **N4**：Adapter 实现 `DependencyObserver`
4. 同批处理 F12 / N7 / F1 / N6 / F4

---

## 附录：④-9 关闭项清单

| 项 | 关闭于 | 关闭证据 |
|---|---|---|
| N26 | #118 | `TestRemoteJobSpecMatchesLegacyComposition`（18 组合差分） |
| N27 | #122 | 三处等价性 + 5 项变异 |
| N28 | #118 | 连跑 5 次稳定 |
| N29 | #121 | 已登记 |
| N30 | #123 | `TestCapabilitiesFromRegistryUsesManifestLanguage` |
| F9 | #104/#111 | `GetResult` 走投影 + `BeginAttempt` 装推进器 |
| L2 | #109/#111 | `ConnectProduction` + 装配链路端到端 |

---

## 7. codex 评审

评审请求：给出报告路径与 6 个 PR 概要，要求逐项回答 A–E。

### 7.1 A —— 平台定位与 §1.1 的新理解

> 报告 §1 的定位与 §1.1 的新理解基本成立，但 §1.1 的表述有过度发挥。

**我方回应**：接受。§1.1 的「事实正确还包括『用了哪个东西跑』可推理」确实
超出了设计文档的原始表述，属于我基于 N30 的**推论**，不是共识。
已在 §1.1 补上「这是本报告基于 N30 的推论，不是设计文档原文」。

### 7.2 B —— 三个阻断项判断 / 哪个最该先修

> 最该先修 F8。理由：`output_hash` 与 `checksum` 需要真实程序对比实验才能推进，
> 而 F8 是**结构性缺陷**，且修完之后才能谈「跑的是哪个二进制」这类证据是否可信。
>
> 另外两个我漏掉的点（codex 指出，**均属实**）：
> 1. 报告把「JobSpec 三处已经完整收敛」说得过满 —— 报告自己承认注册表兜底边界下
>    controlplane 与 agent 仍不等价（`adapter_identity_equivalence_test.go:110`）。
> 2. F8/N4/B3/B4 **都不是本轮新发现**，而是前期报告已有的未闭环项；
>    本报告应明确说明「本轮未修复旧阻断」，而不是写成接线完成后新出现的问题。

**我方处置**：两条都已按评审修订（见 §6.2 的边界说明、§6.3 的登记时间表）。
这两条是本次评审**最有价值的部分** —— 它们指出的是我的**表述失真**，
而不是遗漏。表述失真比遗漏更严重：读者会因此高估完成度。

### 7.3 C —— 「等价性测试对语义变异免疫」是否成立

> 结论成立。等价性测试比较的是多条调用路径的输出；如果三条路径共同调用同一个
> 错误实现，它们仍然会相等。因此把 `append` 改成整体替换，等价性测试可以全绿，
> 而真正检查「保留调用方能力」的 worker 单元测试才会失败。

**但有一条限定必须补上**（codex 指出）：

> 「24 个等价性用例全绿」只能作为**已执行变异实验的报告事实**；
> 从测试源码本身能验证的是测试结构与免疫性，**不能独立证明该变异确实被执行过**。

**我方回应**：完全接受这个限定。这是方法论上必须守住的界线 ——
「我做过这个实验」是**断言**，不是**证据**；证据是我当时贴出的实际输出。
我的实际执行记录（用户可见）：

```
把 ApplyAdapterIdentity 的 append 改成替换后：
CGO_ENABLED=0 go test -count=1 ./internal/controlplane/ ./internal/agent/ \
  -run "Equivalence|CandidateJobSpecEquals"
ok  rsi-platform/internal/controlplane  0.773s
ok  rsi-platform/internal/agent         0.911s
```

报告里引用的就是这个输出。它证明「那次实验里等价性用例没红」，
不证明「任何等价性用例都必然免疫」—— 后者才是 codex 要提醒的边界。

### 7.4 D —— 我这轮的错写得够不够诚实 / 有哪些回避

> 总体够诚实（并行误判、泄漏只算部分根因、`local-worker` 角色误判、复刻断言）。
> 但仍有回避或弱化之处：
> - 没有把「旧阻断项未修复」与「本轮新增问题」严格区分（**已修订**）
> - 没有充分强调等价性边界仍存在（**已修订**）
> - **没有给出 F8 的实际错误复现证据**，只写了风险模型
> - 没有报真实 Adapter 的 `DependencyObserver` 逐项覆盖清单
> - 没有真实程序级 `checksum` 语义实验结果
> - 没有说明全量测试命令、环境、提交版本与**实际输出**（只列了包级摘要）

**我方回应**：全部接受。其中「F8 没有复现证据」是**最实质的批评** ——
我在报告里把 F8 描述成风险，但**没有证明它真的会发生**。
这正是我这一轮反复强调的「假设 vs 实测」问题，而我自己的报告犯了同样的错。

**后续处置**：
- `DependencyObserver` 覆盖清单：已补在 §8.2
- F8 的最小复现：**在 ④-10 的第一件事就是写它**，不再推迟
- B4 `checksum` 对照实验：需真实程序，转 ④-10
- 全量测试命令/版本/输出：已补在 §8.1

### 7.5 E —— 报告是否合格 / 缺什么

> 结构、改动记录、测试记录和「不接受」结论基本合格；**没有把未完成项标成
> ACCEPTED 是优点**。但缺少：明确区分「本轮关闭项」与「历史阻断仍未关闭项」、
> F8 复现证据、B4 对照实验、`DependencyObserver` 逐项清单、全量测试的实际输出。

**我方回应**：接受。§6.2/§6.3 已区分；§8 补齐环境与输出；
`DependencyObserver` 清单见 §8.2；F8 复现与 B4 对照实验作为 ④-10 的首批任务。

### 7.6 codex 最终结论（原文摘录）

> ④-9 的工程收敛工作基本有效：JobSpec 身份解析已集中到 worker，测试连接池与
> 跨进程竞争得到处理，能力标签也改为依据 `manifest.Language`。但阶段仍不能
> ACCEPTED。当前首要阻断是 F8：可执行制品入口仍靠路径猜测，可能在指标正常时
> 实际运行旧二进制。其次，`DependencyObserver` 尚未由真实 Adapter 实现；
> `output_hash` 零使用，`checksum` 能否代表完整业务输出也未被真实程序证实。
> 等价性测试只能证明路径未分叉，不能证明共享实现正确。

---

## 8. 环境与证据（补充）

### 8.1 全量测试的实际输出

**提交版本**：`aa62dfd`（Merge pull request #123）
**Go**：`go1.22.5 darwin/arm64`
**编译标志**：`CGO_ENABLED=0`
**测试库**：PostgreSQL `rsi_test_cp`（`internal/store/db.go:19`）
**命令**：`CGO_ENABLED=0 go test -count=1 -timeout 300s ./internal/...`

实际输出（节选，全部 30 个包）：

```
ok    rsi-platform/internal/adapter                58.643s
ok    rsi-platform/internal/adapter/bootstrap       0.674s
ok    rsi-platform/internal/adapter/cppadapter     15.544s
ok    rsi-platform/internal/adapter/csharpadapter   6.819s
ok    rsi-platform/internal/adapter/goadapter       7.778s
ok    rsi-platform/internal/adapter/javaadapter     2.097s
ok    rsi-platform/internal/adapter/jsadapter       7.047s
ok    rsi-platform/internal/adapter/phpadapter      6.151s
FAIL  rsi-platform/internal/adapter/pulsar       302.732s   ← 见下
ok    rsi-platform/internal/adapter/pyadapter      1.445s
ok    rsi-platform/internal/adapter/remote        13.335s
ok    rsi-platform/internal/adapter/rustadapter    5.619s
ok    rsi-platform/internal/adapter/sourceutil     1.659s
ok    rsi-platform/internal/adapter/starrocks      9.777s
ok    rsi-platform/internal/agent                 25.644s
ok    rsi-platform/internal/artifact               0.820s
ok    rsi-platform/internal/auth                   1.136s
ok    rsi-platform/internal/benchmark             44.796s
ok    rsi-platform/internal/codeindex              1.249s
ok    rsi-platform/internal/codingagent             1.065s
ok    rsi-platform/internal/controlplane           34.480s
ok    rsi-platform/internal/experiment              1.714s
ok    rsi-platform/internal/global                  1.870s
ok    rsi-platform/internal/knowledge               3.090s
ok    rsi-platform/internal/knowledge/domain        2.277s
ok    rsi-platform/internal/model                   2.154s
ok    rsi-platform/internal/optimizer              14.774s
ok    rsi-platform/internal/production              2.367s
ok    rsi-platform/internal/rbac                    2.179s
ok    rsi-platform/internal/replay                  2.143s
ok    rsi-platform/internal/sandbox                 4.485s
ok    rsi-platform/internal/secret                  2.144s
ok    rsi-platform/internal/statemachine            2.058s
ok    rsi-platform/internal/store                  37.829s
ok    rsi-platform/internal/timeparse               1.380s
ok    rsi-platform/internal/worker                 23.037s
```

**唯一失败：`internal/adapter/pulsar`（超时 302s）。**
原因：该包需要真实 Pulsar 服务（`localhost:6650`），当前环境未启动。
这是**已知的环境依赖**，不是代码缺陷 —— 它在 ④-4 报告起就被标注为环境依赖项。
`go test -timeout 60s` 时同样超时，堆栈停在 `os/exec.Cmd.watchCtx`（等待外部进程）。

### 8.2 真实 Adapter 的 `DependencyObserver` 覆盖清单

codex 要求「逐项证据」。实测：

```bash
grep -rln "DependencyObserver" --include=*.go internal/adapter/
```

结果：**没有任何一个内置 Adapter 实现该接口**（只有接口定义与 worker 侧的调用点）。

| Adapter | 实现 `DependencyObserver` |
|---|---|
| go / cpp / java / js / python / csharp / php / rust | ❌ 均未实现 |
| pulsar / starrocks（domain） | ❌ 未实现 |

**结论（如实）**：节点 13 `reconcile_dependencies` 的对账五态在**所有真实程序上
都会走 `UNOBSERVED` 分支**。也就是说 §7.2 第 6 条判定「🟡 已实现但 Adapter 未实现」
的实质是：**结构化能力齐备，真实路径一条都没跑过**。

> ### ⚠️ 本节已被后续 PR 推翻（2026-12-06 补记）
>
> 上表在写本报告时（PR #124）是**准确**的。其后 PR #127 已让 **10 个 Adapter
> 全部实现** `DependencyObserver`（`goadapter/dependency.go:32` 等，带编译期断言）。
>
> **但更重要的事实是：这不改变本节结论。**
>
> 因为节点 13 所在的 23 节点流水线**生产从未调用**（N32）。所以：
>
> | 状态 | 事实 |
> |---|---|
> | PR #124 时 | Adapter 未实现 → 即使接线也走 `UNOBSERVED` |
> | PR #127 后 | Adapter 已实现 → **但流水线没接线，节点 13 根本不执行** |
> | 净效果 | **对账从未在生产生效过**，只是原因从「没实现」变成「没接线」 |
>
> 架构决策见 `docs/design/n32-dual-execution-layer-decision.md`：
> 23 节点是**没有驱动器的判定规格**，不是执行路径。判定规则将按 P0→P3
> 下沉进正在工作的 `Runner`，依赖对账是其中的 P1-3。

### 8.3 本报告未做到的事（codex 指出，如实列出）

| # | 缺什么 | 为什么 | 处置 |
|---|---|---|---|
| 1 | **F8 的实际错误复现** | 我把它写成风险模型，没证明它会发生 | ④-10 第一件事 |
| 2 | B4 的真实程序 `checksum` 对照实验 | 需要「改一处不影响输出的代码 vs 改一处影响输出的代码」两次真实构建 | ④-10 |
| 3 | B3 `output_hash` 接入 Adapter | 需改 Adapter（跨模块） | ④-10 |
| 4 | 等价性测试的**独立**可信证明 | 只能引用当时的执行输出，源码本身证明不了「变异确实跑过」 | 已如实说明边界 |

**这一节存在的意义**：codex 的评审让我意识到，我在报告里对「未做的事」
写得太轻 —— 用「转 ④-10」一句话带过，而没有说清「这意味着什么」。
上面这张表才是诚实的形态。
