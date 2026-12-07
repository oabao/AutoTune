# RSI 平台 · 全局开发计划

> 目标：按本计划逐项落地后，**整个平台完整可用**
> 验收场景：**StarRocks 与 Pulsar 两个真实程序，能完成「配置 → 编码 → 算法 → 架构」四个维度的自进化**
> 计划日期：2026-12-07
> 基准：`docs/architecture/platform-positioning.md`（**第一判据**）+ 需求文档 V2.0 + ADR-001 + 全部权威设计

> ⚠️ **本计划的所有任务必须符合 `platform-positioning.md` 的四层边界**：
> Core 与通用协议禁止出现产品名；StarRocks/Pulsar/Nginx/Redis/NATS/Envoy 只能出现在 Adapter 与验收样本中。
> 状态：**待 codex 对照代码评审**

---

## 0. 一句话现状

**平台骨架是真的，但「人能不能用」这一半基本没做。**

| 维度 | 事实 |
|---|---|
| 代码规模 | 788 个 Go 文件 / 20.7 万行 / 26 个包 |
| 适配器 | 8 个语言（go/java/py/js/rust/cpp/php/csharp）+ 2 个领域（starrocks/pulsar） |
| 真实执行链 | `Runner → Engine → Worker` 活着（`worker_handler.go:151` 是真实 HTTP handler） |
| 需求 §12 页面 | 要求 10 个，**做了 4 个** |
| 4 项 P0 能力 | Renderer / AgentPlan / BaselineJob / 契约解冻 —— **代码零实现** |
| 隔离机制 | 生效后**永久无法解除**（`isQuarantined` 无时间下界） |
| ②③ 层 | 34 节点里 **23 个无调用者** |
| 前端 | 27 个页面，但 326 次提交里 web 仅 18 次 |

---

## 1. 终态验收标准（Definition of Done）

平台"完整开发完"的判据 —— **不是功能清单全绿，而是下列验收矩阵全部跑通且可在 UI 上看到**。

### 1.1 验收矩阵（5 个样本，按进化技术特征分类）

| # | 分类（技术特征） | **具体组件** | 验证层级 | 验证的通用能力 | 判据 |
|---|---|---|---|---|---|
| 1 | 配置驱动·单进程·无状态 | **Nginx** | L1/L3/L4 | 不写代码只改配置也能进化 | 配置变更 + 协议算法变更 + upstream 架构变更，全程正确性通过 |
| 2 | 有状态·需正确性验证 | **Redis** | L1/L2/L4 | 状态正确性门禁 | 改完参数/主从结构后数据不丢不坏；退化回滚核验通过 |
| 3 | **源码可及·单一语言** | **NATS Server** | L1/L2/**L5** | 源码候选全链路 + 跨模块重构 | 产出可编译 patch；L5 做一次 Core 消息路径的跨模块重构并通过全部正确性 |
| 4 | 分布式·多组件·全局优化 | **StarRocks** | L1/L4/L5 | 拓扑变更 + 端到端指标 | FE/BE 配比变更后按拓扑部署、逐组件 Ready、退化逆序清理回滚 |
| 5 | 动态策略·在线路由 | **Envoy** | L1/L3/L4 | 策略型候选 | 路由策略/权重/熔断配置作为候选，验证流量正确分发与回滚 |

**NATS Server 版本约束**：必须固定一个兼容项目 Go 1.22 的稳定 tag，写入验收记录（NATS main 分支 Go 版本要求已高于 1.22）。

### 1.1.1 验收覆盖的诚实声明（positioning §10.8）

**五层有定义 ≠ 五层已验证。** 本期覆盖与未覆盖必须照此标注，验收报告不得含糊：

| 层 | 本期覆盖 | **未覆盖** |
|---|---|---|
| L1 配置 | ✅ 5 个样本全覆盖 | — |
| L2 功能函数/协议 | ✅ Redis、NATS Server | ❌ **仅 Go 语言**，其他语言源码能力未验收 |
| L3-a 算法 | ✅ Nginx（协议算法）、Envoy（路由策略） | 🟡 覆盖有限 |
| **L3-b 硬件指令** | ❌ | **本期完全无样本，不覆盖** |
| L4 架构 | ✅ Nginx upstream、Redis 主从、StarRocks FE/BE、Envoy 集群 | — |
| L5 跨模块重构 | 🟡 **仅 NATS Server 一个样本** | ❌ 单样本不足以宣称 L5 充分验证 |

### 1.2 单样本端到端流程（每个样本都要跑通）

```
1. 提交程序 + 环境 + 依赖信息                  → 平台登记
2. Agent 自动探索（构建/部署/启停/参数/测试/回滚） → 证据可查看、可重放
3. 生成契约草案（§3.4 的 10 项内容 + 版本/Hash/确认记录） → 人确认、冻结
4. 独立 BaselineJob：依赖能力摸底                → 容量曲线 + 推荐工作点，人确认
5. 模型基于先验知识提出假设                      → 假设带知识条目六字段 + 证据链
6. 生成候选（按声明的最高层级）                  → 候选带层级/作用域/证据/验证契约
7. Worker 执行实验（真实运行）                   → 指标、正确性、回滚核验
8. Evaluator 独立评价 + Pareto                  → 接受或回滚（模型不参与判定）
9. 结果落库、可审计、可重放                      → 知识沉淀（带适用范围与版本）
10. 若产生脏 worker → 隔离 → 解除                → 人工解除或超时自动解除
```

### 1.3 横向能力（所有样本共用）

| 能力 | 判据 |
|---|---|
| 契约可冻结/解冻 | 解冻填原因、创建新版本、历史保留 |
| 隔离可解除 | 人工解除 + 超时自动解除 + 超时可配 |
| 全程可审计 | 命令、Diff、指标、产物、判断都可查、可重放 |
| UI 完整 | §12 十个页面全部可用，展示自进化全过程（程序进化 + 平台进化） |
| **通用性反证** | 接入第 3 个样本时**不改 Core 任何产品代码**（只加 Adapter） |

### 1.4 五层进化的验收（对应 platform-positioning.md §2）

| 层 | 用什么样本验证 | 判据 |
|---|---|---|
| L1 配置 | 全部 5 个 | 改配置 → 指标改善 → 正确性通过 |
| L2 功能函数/协议 | Redis、**NATS** | 改函数实现 → 可编译 → 正确性 + 性能 |
| L3 计算方法/硬件指令 | Nginx（协议算法）、Envoy（路由策略） | 换算法 → 有先验依据 → 实验证据 |
| L4 架构 | Nginx（upstream）、Redis（主从）、StarRocks（FE/BE）、Envoy（集群） | 改拓扑 → 逐组件 Ready → 端到端指标 → 逆序回滚 |
| **L5 跨模块重构** | **NATS Server** | 改跨模块结构 → 充分实验覆盖 → 理论仅作部分证据 |

## 2. 任务清单（9 阶段 54 项）

### 阶段 P：定位对齐与通用化（P0，**必须最先做**）

**P 阶段内部执行顺序**：

P7a → P1a → P1b → P1c → P1d → P1e → P1f → P7b → P2 → P3 → P4 → P5 → P6

**P 阶段统一口径**：P 阶段 = 6 个主任务（P1–P6）+ P7a/P7b 两个子任务；其中 P1 拆为 6 个 PR（P1a–P1f）。P7a/P7b 是 P7 的两个子任务，不另计主任务。

这里有一个必须显式解决的两难：**P7a 先做，但只 warning 不 fail**。P7a 产出三个东西：

1. 测试 `TestNoProductNamesInCore`：扫描 11 个 Core 目录，输出违规清单和违规总数；
2. 基线文件 `internal/adapter/testdata/core-product-names-baseline.txt`：保存当前违规数；
3. 判定逻辑：当前违规数 ≤ 基线数则 PASS，当前违规数 > 基线数则 FAIL。这样 P1a–P1f 清零过程中不会误红，但违规也不能增加。

基线清零后执行 **P7b**：删除该基线文件，判定改为「违规数必须 = 0」。**P1a 的第一个 commit 必须包含 P7a 的测试文件**；P1a 验收必须证明该测试文件存在且能运行。

**这是唯一能同时解决「先守后改不知道范围」「先改后守不知道干净没」两难的办法。** P1 按目录而不是按产品名拆批：每批能独立跑测试、独立 PR、互不冲突；按产品名拆会导致同一文件被多个 PR 同时修改。

> 依据：`docs/architecture/platform-positioning.md`。这阶段不做，后面所有任务都会在错的地基上叠加。

| # | 任务 | 依据 | 关键交付 | 现状 |
|---|---|---|---|---|
| **P7a** | **产品名静态检查守卫（warning 模式）** | positioning §10.2 | AST/符号级扫描 Core 目录，输出守卫代码与当前违规基线清单；违规只 warning | 现有 51 个文件必然违规 |
| **P1a** | **Core 去产品化：`internal/adapter/` 顶层文件** | positioning §10.1 | 改 `component.go`、`manifest.go`、`config_snapshot.go`、`param_reconcile.go`、`dependency_reconcile.go`、`result.go`、`context.go`、`target_rejection.go`；产品差异移入领域 Adapter，通用协议保留 | 依赖 P7a；该目录批次测试独立通过 |
| **P1b** | **Core 去产品化：`internal/controlplane/`** | positioning §10.1 | 清除产品接口、分支、字符串与枚举耦合，改为通用 Manifest/Domain Operation | 依赖 P1a；controlplane 测试与守卫违规数下降 |
| **P1c** | **Core 去产品化：`internal/optimizer/`** | positioning §10.1 | 候选生成、预筛、策略只消费通用能力，不识别具体产品 | 依赖 P1b；optimizer 测试与守卫违规数下降 |
| **P1d** | **Core 去产品化：`internal/benchmark/`** | positioning §10.1 | 基准编排、指标聚合、回滚判断移除产品分支，改由 Adapter/Manifest 提供事实 | 依赖 P1c；benchmark 测试与守卫违规数下降 |
| **P1e** | **Core 去产品化：`internal/model/` + `internal/agent/`** | positioning §10.1 | Schema、AgentPlan、提示与候选协议不出现产品字段/类型；具体知识下沉 Adapter | 依赖 P1d；model/agent 测试与守卫违规数下降 |
| **P1f** | **Core 去产品化：`internal/worker/` + `internal/knowledge/` + `internal/meta/` + `internal/global/`** | positioning §10.1 | 执行、知识、平台自身策略、全局配额只使用通用协议；补齐每个新增字段的生产者→消费者注释与测试 | 依赖 P1e；11 个 Core 目录违规数为 0 |
| **P7b** | **产品名静态检查守卫（fail 模式）** | positioning §10.2 | 将 P7a warning 切为 fail；AST/符号级检查覆盖接口名、类型名、常量、枚举、字段、错误码、注册表和产品字符串 | 依赖 P1a–P1f；守卫 PASS |
| **P2** | **Manifest 声明层级天花板** | positioning §5、§10.6 | 声明：最高层/作用域/允许变更类型/禁止边界/验证契约/先验与审批等级。**三处门禁**：候选生成拒绝、预筛校验、执行前复校；**UI/API 必须展示拒绝原因**；天花板变更走契约+审批 | 无 |
| **P3** | **候选协议骨架**（**只做骨架，不做具体变更类型**） | positioning §9、§10.5 | 定义 `CandidateChange` **外层协议**：绑定冻结契约版本+Hash+Evaluator ID+回滚协议版本+层级+作用域+目标 Object 集合+依赖前置。**具体变更类型的 DSL 归 C0** | `agent.go:961-967` 只有 `Config map[string]interface{}` |
| **P4** | **优化对象抽象（全链路）** | positioning §7.5、§10.7 | `Program` 上提为 Object；**同时改** `Workload`/`Goal`/`Task`/`RunSpec`/`BenchmarkResult`/指标聚合 全部改为引用 Object（`model.go:109-118,148-157`、`benchmark.go:61-85`）。**只改引用关系，不实现系统级能力** | 全部硬绑单 `ProgramID` |
| **P5** | **知识库扩展（先验六字段 + 真实消费点）** | positioning §3.2、§10.3 | 六字段 + 来源可信度 + 已验证/未验证隔离；**验收必须证明「一条已验证知识被候选生成或预筛实际读取，并限制适用版本/条件/失效状态」** | `internal/knowledge` 仅 8 个文件；无消费点 |
| **P6** | **层级契约冻结机制** | positioning §4.1 | L1–L5 各自预绑定验证契约；候选不能改验证标准；需新验证方式时必须新建契约+人工审批 | 无 |

**阶段 P 验收（机械判定）**：
1. **P7 静态守卫测试通过**：Core 目录（§10.1 的全部 11 个目录）零产品名/产品常量/产品分支
2. **第三组件反证**：接入任一未见过的新程序，**Core 目录变更文件数 = 0**
3. **P4 全链路**：`grep -rn "ProgramID" internal/model/*.go internal/benchmark/*.go` 中，`Workload`/`Goal`/`Task`/`RunSpec`/`BenchmarkResult` 均改为引用 Object
4. **P5 消费点**：一条已验证知识被候选预筛实际读取（有测试证明）
5. **P2 三处门禁**：超天花板候选在生成/预筛/执行三处都被拒绝，且拒绝原因可见

---

### 前端阶段 0：组件接口与诚实动效（P 之后、A 之前）

组件库是所有页面的前提；不先建立它，A2/A4/A7 以及后续页面会各写一套发光环、刻度盘和证据面板，后期统一成本高于先建组件库。因此该阶段必须位于 P 之后、A 之前。

以下接口是阶段 0 的冻结契约；所有新页面复用统一玻璃面板、发光 SVG 和动效规则。组件消费矩阵中的“必用”是验收要求；未被页面直接使用的组件仍因后续页面的稳定接口和视觉一致性而定义。

| 组件 | `/contracts` | `/explore` | `/baselines` | `/tasks/:id` | `/candidates/:id` | `/reviews` | `/programs` | `/environments` | `/agents` | `/profiles` | 组件定义理由 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| GlowRing | 必用 | 必用 | 必用 | 必用 | — | 必用 | 必用 | 必用 | — | — | 统一完成度、状态和容量可视化；候选页不直接展示环 |
| TickDial | 必用 | — | 必用 | — | — | — | — | 必用 | 必用 | — | 统一契约完整度/容量刻度；其余页面无刻度语义 |
| EvidencePanel | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | — | — | — | 必用 | 展示可追溯证据；登记列表页不承载证据链 |
| GlassPanel | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 统一所有新旧页面的容器样式 |
| DiffViewer | — | — | — | 必用 | 必用 | 必用 | — | — | — | — | 仅任务/候选/审核有 Diff 消费点，其他页面不定义伪 Diff |

组件接口定义如下（`GlowRing`、`DiffViewer` 的 loading/空态/动效规则保持原冻结契约）。

### 阶段 A：让「人能用」（P0，无此则平台不可交付）

> 依据需求 §15：「平台执行并**展示证据**；**人确认**并冻结契约」—— 这两半现在几乎没做

| # | 任务 | 需求依据 | 依赖 | 关键交付 | 现状 |
|---|---|---|---|---|---|
| **A1** | 契约全生命周期 | §3.4、原则 5–10 | — | `DRAFT→VALIDATED→PENDING_APPROVAL→FROZEN→UNFROZEN→REGENERATING` 状态机 + 解冻创建新版本 | 只有 `PENDING/APPROVED/REJECTED` **审批态**；`UNFROZEN/REGENERATING` 零命中 |
| **A2** | 契约页 §12.7 | §12.7 | A1 | 10 项完整度环（静态）+ 页签 + 冻结/解冻 | 页面不存在 |
| **A3** | 参数 Renderer | §3.4、§6 | A1 | 12 类绑定逐类渲染规则 + 受控渲染 + 冻结不可变 + 渲染留痕 | `Renderer` 类型零命中 |
| **A4** | 探索页 §12.5 | §12.5、§14 | — | 圆环 + 证据链 + 重放入口 | 页面不存在 |
| **A5** | 探索证据统一结构 | §4.2 | A4 | 结论/位置/命令/输出/Hash/模型说明/置信度/人工确认 | 只有 `source_evidence.go` 覆盖源码候选 |
| **A6** | 独立 BaselineJob | §8、§14 | A1 | 容量曲线 + 推荐工作点 + 六项对账 | `BaselineJob` 零命中；`WorkPoint` 4/6 字段 |
| **A7** | 基线页 §12.8 | §12.8 | A6 | 容量曲线图表 + markLine 推荐点 + 六项对账面板 | 页面不存在 |
| **A8** | F10 隔离解除 | 用户原话 | — | T05 门禁 + T06 解除服务 + T07 HTTP + T08 超时配置 + T09 留痕 + T10 守门测试 | T01–T04 已提交；**T03 三列当前无生产者无消费者** |

**阶段 A 验收**：完成「登记 → 探索 → 契约冻结 → 基线确认 → 解除隔离」全流程，全程 UI 可见。

---

### 阶段 B：让「优化闭环」真正由契约驱动（P1）

> 现状：`agent.go` 6 步能跑，但**契约不是它执行的依据**，参数没有 Renderer 受控

| # | 任务 | 需求依据 | 依赖 | 关键交付 | 现状 |
|---|---|---|---|---|---|
| **B1** | Runner 消费冻结契约 | §4.4 | A1、A3 | 不再吃裸配置，改吃 `ContractReference(contract_id, version, hash)` | `runner.go` 直接用 Adapter |
| **B2** | 冻结后确定性执行 | §4.4、原则 11 | B1 | 同候选 + 同契约 ⇒ 同执行序列 | 部分（`planStages` 固定顺序），但缺契约级约束 |
| **B3** | 参数三态门禁 | §6 | A3 | 只有 `VALIDATED` 进 Search Space | `ParameterState` 有实现但**无 HTTP 出口、无门禁** |
| **B4** | `WorkPoint` 补 `completed/failed` + 六项对账 | §8、§14 | A6 | 六项一致性等式可机械判定 | 缺 2 字段 |
| **B5** | 测试四态机 | §7 | — | `MODEL_PROPOSED→EXECUTION_VERIFIED→REVIEW_PENDING→APPROVED` | 三符号零命中 |
| **B6** | 测试审核页 §12.6 | §12.6 | B5 | 表格 + 双栏 Diff + 采用/拒绝/观察项 | 页面不存在 |
| **B7** | AgentPlan 结构化 | §5 | — | 步骤/引用/工具/超时/前置条件/成功失败条件/产物 + `PLAN_REJECTED` | `AgentPlan` 零命中 |

**阶段 B 验收**：一个候选从生成到评价，每一步都能追溯「按契约哪一条、用什么参数、谁执行的」。

---

### 阶段 C：让「编码与算法」可进化 + 验收样本接入（P2）

> **codex 评审补充**：原计划漏掉了最关键的 C0 —— 候选变更的表达形式。这是 C3/D1/D3 的共同前置。

| # | 任务 | 需求依据 | 依赖 | 关键交付 | 现状 |
|---|---|---|---|---|---|
| **C0** | **变更类型 DSL + 物化协议**（**只做类型，外层骨架归 P3**） | §4.2 节点 6、§6 | P3 | 七类变更（参数/配置/运行时/源码/制品/算法/架构）**各自的字段、物化方式、指纹、回滚**；与 L1–L5 层级的映射；配套设计文档 + ADR | `candidateProposal` 只有一个 `Config map[string]interface{}`；`ChangeType` 有定义但无调用者 |
| **C1** | 源码优化链路打通 | §4.4 | B2 | Coding Agent 读→改→编译→验证→回滚 端到端 | `agent.go:630,1343` 有入口，需端到端验证 |
| **C2** | 源码候选 Diff 与证据 | §14 | C1 | 每个 patch 有 diff、编译日志、测试结果 | 部分 |
| **C3** | 算法变更候选 | 用户要求「到算法」 | C1 | 策略/算法层改动（非纯配置） | ❌ 无 |
| **C4** | 变更类型判定接线 | §4.2 节点 6 | — | 参数/配置/运行时/源码/制品 五类 | `DetermineChangeType` 有，**无调用者** |
| **C5** | **goadapter 通用化 + NATS Server 接入** | 验收样本 3 | C0、P1、P2 | 源码路径/构建命令/启动命令改由 BuildSpec 提供；`ParseSource`/`ApplyPatch` 面向整个 module；Manifest 能力提到源码优化；接入 NATS 固定 Go 1.22 兼容 tag | `goadapter/source.go:48,219` 硬编码 `examples/go-demo`；`goadapter.go:385` 能力仅 L2 |
| **C6** | **Nginx Adapter** | 验收样本 1 | P1、P2 | **文件**：`adapter/nginx/*`、`nginx.conf` parser、reload/health、upstream 拓扑与测试夹具。**复杂度来源**：嵌套块语法、reload 语义和 upstream 拓扑一致性。**人日：12d。风险**：解析成功但 reload 后语义变化，需配置 dump + 流量探针双验收 | ❌ 无 |
| **C7** | **Redis Adapter** | 验收样本 2 | P1、P2 | **文件**：`adapter/redis/*`、参数/主从/分片变更执行器、数据校验与故障注入测试。**复杂度来源**：参数变更、主从/分片结构变更，以及最难的数据正确性验证（写入、复制、重启后逐项比对）。**人日：18d。风险**：拓扑切换丢写或读到旧数据，正确性门禁失败必须阻断候选 | ❌ 无 |
| **C8** | **Envoy Adapter** | 验收样本 5 | P1、P2 | **文件**：`adapter/envoy/*`、xDS/静态配置物化器、路由/权重/熔断候选与端到端测试。**复杂度来源**：xDS 与静态配置双路径、路由策略/权重/熔断的嵌套配置结构最复杂。**人日：15d。风险**：控制面已接受但数据面未收敛，必须以实际路由分布和熔断行为验收 | ❌ 无 |

**阶段 C 验收**：Pulsar 能产出真实源码 patch 或算法变更候选，并通过正确性门禁。

---

### 阶段 D：让「架构」可进化（P2，最难）

| # | 任务 | 需求依据 | 依赖 | 关键交付 | 现状 |
|---|---|---|---|---|---|
| **D1** | 多组件拓扑执行 | §9 | B2 | 按 Pipeline 拓扑部署、逐组件 Ready、逆序清理 | ❌ `r.bench.RunBenchmark(r.adapter)` **单 Adapter** |
| **D2** | 组件生命周期契约 | §9、§3.4 | D1 | 启动/停止/健康检查/就绪判据 | 部分（`container-serve-design`） |
| **D3** | 架构候选类型 | 用户要求「到架构」 | D1 | FE/BE 配比、分片策略、组件增减 | ❌ 无 |
| **D4** | StarRocks 多组件基准 | 验收场景 3 | D3 | FE+BE 拓扑下的端到端指标 | 6 个源文件，需扩展 |

**阶段 D 验收**：StarRocks 能按变更后拓扑部署、跑通指标、退化时回滚。

---

### 阶段 E：补齐剩余页面与平台自身进化（P2）

| # | 任务 | 需求依据 | 依赖 | 现状 |
|---|---|---|---|---|
| **E1** | 环境管理页 §12.2（**仅 UI**，后端归 G1） | §12.2 | G1 | 表格 + 行内迷你刻度环 | 页面不存在 |
| **E2** | Agent 管理页 §12.3（**仅 UI**，后端归 G1） | §12.3 | G1 | 表格 + 状态点 | 页面不存在（`/adapters` 是插件不是 Agent） |
| **E0** | §12.1 程序列表页 + §12.4 模型 Profile 页补全 | §12.1、§12.4 | — | 多类型筛选、环境/契约/任务组合筛选；`test_generator`/`contract_generator` 等角色槽位 | 有页面但缺字段 |
| ~~E3~~ | ~~平台自身进化可视化~~ | — | — | **已删除：与 H5 重复，可视化统一归 H5** | — |
| **E4** | 任务详情页补全 §12.10 | §12.10 | 多 | 有 `TaskWorkspace`，缺 Diff/产物/模型调用/审计 |

---

### 阶段 F：②③ 层决策与清理（P3）

| # | 任务 | 说明 |
|---|---|---|
| **F1** | 包 A 接线（③ 的 2 身份/3 物化/4 指纹/5 预筛/19 不可变存储） | World A 无替代物，价值独立 |
| **F2** | **包 B 逐节点决策**（② 全部 14 个 + ③ 的 7/8/13/14/20，共 24 个） | 每节点建立「生产者 → 消费者 → API/事件 → 测试 → 是否保留」再判，不做整包决定 |
| **F3** | **先核实再清理** 17 个 plan 端点 | 必须逐一核实前端消费、API 合约、设计文档引用、链接器保活用途，**不得预先断言全部该删** |

---

### 阶段 G：codex 评审发现的遗漏任务（P1–P2）

> 这些是 codex 对照需求 §1–§15 逐条核实后指出的漏项。原计划未覆盖，但**不做则"完整平台"不成立**。

| # | 任务 | 需求依据 | 为什么原计划漏了 | 关键交付 |
|---|---|---|---|---|
| **G1** | **程序/环境/Agent/模型 Profile 完整后端登记** | §3.1–3.3、§14 接入 1 | 原计划只安排了页面（E1/E2），没排后端 | Environment / Agent 模型 + CRUD；程序登记的完整字段 |
| **G2** | **外部依赖 JSON + Secret 引用 + 缺失信息补充流程** | §3.3、§4.1、原则 1 | 原计划把 `NEEDS_USER_INPUT` 当成已有能力 | 依赖 JSON 任意结构解析、Secret 引用解析与脱敏、`NEEDS_USER_INPUT` 的完整闭环（含前端） |
| **G3** | **任务创建与执行门禁** | §3.5、§14 契约 5 | 原计划假设"契约冻结"就够，漏了任务侧 | 任务必须绑冻结契约版本+Hash；契约 Hash 变化时任务拒绝执行 |
| **G4** | **审计/产物/重放统一** | §14 优化 5、原则 12 | 原计划认为 `replay` 包已够 | 命令、Diff、指标、产物、模型输入的**统一记录协议** + 重放入口。**F7（artifact manifest）按 f10-necessity-assessment.md:126-146 的结论延期**，触发条件：出现第二个需要按 manifest 追溯的消费者（跨实验复用识别 / 孤儿产物回收）。本任务不预设 F7 实施 |
| **G5** | **正确性/性能/回滚三套基线** + **与 A6 依赖基线的统一 BaselineLedger 模型** | §7、§14 | 原计划只做了依赖基线（A6），且未定义两者关系 | 三套基线定义；**与 A6 的关联模型**（避免出现两个互不相认的基线系统）；共用确认/复用机制 |
| **G6** | **Secret 脱敏与权限边界** | §14 安全 4 | 原计划完全未提 | 日志/契约/API 三类出口的脱敏证明；Agent 读写路径与网络权限的完整配置 |
| **G7** | **全部异常状态收口** | §11、§13 | 原计划只有测试四态机 | `BLOCKED_*` 系列分散在 adapter/controlplane 两包两种声明方式，需统一 |

### 阶段 H：平台自身进化（P2，需单独设计）

> codex 指出：E3「平台自身进化可视化」若不定义**优化对象**，就是典型 World B（有页面无生产者）。

| # | 任务 | 需要先回答 | 现状 |
|---|---|---|---|
| **H1** | 平台自身进化的对象定义 | RSI 自己的什么被优化？（Hypothesis 生成方法 / Agent Prompt / 候选排序算法 / 预算分配 / 源码模板） | `internal/meta/` 有 `llm_optimizer.go`/`strategy.go`，`MetaStrategiesPage` 有页面 |
| **H2** | 平台自身的正确性测试与基线 | 怎么证明平台改好了？用什么指标？ | ❌ 无 |
| **H3** | 平台自身的部署与回滚 | 平台改坏了怎么回滚？ | ❌ 无 |
| **H4** | 平台候选与业务候选的隔离 | 不能混在同一个 Evaluator/Pareto 里 | ❌ 无 |
| **H5** | 平台自身进化可视化 | 上面的真实字段 | 部分（策略列表 + promote） |

**H 阶段的生产者—消费者链（AGENTS.md 硬要求，缺一不可）**：

| 环节 | 生产者 | 消费者 | 落点 |
|---|---|---|---|
| 平台候选 | Meta-Optimizer（`internal/meta/llm_optimizer.go`） | 平台自身任务 | 新增 `PlatformCandidate` 模型 |
| 平台任务 | 人触发 / 定时 | 平台 Evaluator | 与业务任务分离的任务类型 |
| 平台 Evaluator | 平台自身指标 | promote 决策 | 独立于业务 Evaluator |
| 部署器 | promote 通过 | 平台部署 | 需求 H3 |
| 回滚器 | 指标退化 | 平台部署回滚 | 需求 H3 |
| 页面 | H5 可视化 | 人 | `MetaStrategiesPage` 扩展 |

**H1–H5 中任一环节没有生产者或消费者，该项不得标记完成。**

## 2.5 组件接口详细冻结契约（前置阶段 0 的接口正文）

以下接口是阶段 0 的冻结契约；所有新页面复用 `rgba(13,20,34,.72)`、`1px #1a2540`、`radius 12`、`backdrop-filter: blur(6px)`。发光 SVG 使用 `feGaussianBlur stdDeviation="3.2"`。动效只允许 `1.4s linear infinite`、`2.8s`、`1.5s`、`160ms`、`.2s`。

```ts
interface GlowRingProps {
  value: number;          // 0..1，来自真实进度/完成度
  label: string;          // 中心标签
  tone: 'cyan'|'blue'|'green'|'orange'|'red'|'purple'|'teal';
  status: 'idle'|'running'|'completed'|'failed'|'empty';
  size?: number;          // px，默认 160
  showPercent?: boolean;  // 是否显示百分比
}
// running 且有真实推进事件时 1.4s 流动；其余静止。empty 显示空轨道与“未提供”，不画流光。

interface TickDialProps {
  value: number|null;     // 当前值；null 表示无数据
  min: number; max: number; unit: string;
  ticks: number;          // 刻度数
  status: 'idle'|'running'|'completed'|'empty';
  label: string;
}
// 仅值正在变化且 status=running 时更新指针；无数据静止并显示“—”，不制造刻度进度。

interface EvidencePanelProps {
  title: string;
  evidence: Array<{ id: string; kind: 'metric'|'log'|'diff'|'assertion'; summary: string; href?: string }>;
  loading: boolean; hasMore: boolean;
  onOpen?: (id: string) => void;
}
// 读取/分页时可有 1.5s 实时点；数据稳定后静止。空态显示“暂无证据”，不显示假时间线。

interface GlassPanelProps {
  title?: string; subtitle?: string;
  tone?: 'default'|'cyan'|'blue'|'orange'|'red';
  loading?: boolean; emptyText?: string;
  children: React.ReactNode;
}
// loading 时只允许 2.8s 扫光；有内容或空态均静止。空态显示 emptyText 或“未提供”。

interface DiffViewerProps {
  before: string|null; after: string|null;
  language: string; mode: 'unified'|'split';
  changedLines: number[]; loading: boolean;
  onSelectLine?: (line: number) => void;
}
// 载入时静止骨架；差异稳定后静止，仅 hover 用 160ms，禁止用流动效果暗示“正在修改”。空态显示“暂无 Diff”。
```

### 各阶段交付与机械验收（浏览器可验收 + 机械判定）

#### 前端阶段 0 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 无；冻结组件 props、空态、loading 和动效契约 |
| 前端交付 | `GlowRing`、`TickDial`、`EvidencePanel`、`GlassPanel`、`DiffViewer`，以及组件 × 页面消费矩阵覆盖 6 个新页面（契约/探索/基线/任务/候选/审核）和 4 个已有页面（程序/环境/Agent/Profile） |
| 端到端验证案例 | 1. 启动组件 Story/页面预览；2. 分别注入真实 loading、空态、成功、失败数据；3. 验证矩阵中的必用组件均渲染，动效符合冻结时长且空态静止 |
| 用户验收方式 | 打开组件预览和 A 页面草图，确认统一玻璃面板、发光环/刻度盘、证据和 Diff 外观；组件测试 PASS 后才进入 A |

#### 阶段 P 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | P7a/P7b 静态守卫、通用 Manifest 能力声明、候选层级门禁；API 返回拒绝原因 |
| 前端交付 | 现有 27 个页面功能不回归（e2e 冒烟）；程序详情页新增“能力声明”区块，读取 Manifest 的层级天花板 |
| 端到端验证案例 | 1. 打开程序详情；2. 查看能力声明；3. 提交超过天花板的候选；4. 页面显示具体拒绝原因，原页面功能仍可操作 |
| 用户验收方式 | 浏览器点“程序”→程序详情→“能力声明”；再点“创建候选”，看到天花板与拒绝信息即通过 |

#### 阶段 A 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 程序登记、契约草稿/冻结、探索、BaselineJob、隔离解除 API |
| 前端交付 | `/programs`、`/contracts`、`/explore`、`/baselines`；登记表、契约版本、基线确认区块 |
| 端到端验证案例 | 1. 新建程序并完成探索；2. 创建、冻结并尝试修改契约，页面返回 401/403 且显示“已冻结”；3. 启动 BaselineJob，核对容量曲线、推荐点和六项对账；4. 执行 T05 门禁并由 T06/T07 解除隔离；5. 页面显示解除原因、超时和留痕 |
| 用户验收方式 | 点“程序→新建”→“契约→冻结”→“基线→确认”；状态依次变为已登记、已冻结、已确认即通过 |

#### 阶段 G 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | Environment/Agent/Profile 登记、依赖与 Secret 引用、任务门禁、审计/重放、三套 BaselineLedger、异常状态收口 |
| 前端交付 | `/environments`、`/agents`、`/profiles`、任务详情的“门禁/审计/重放”区块 |
| 端到端验证案例 | 1. 登记 Environment/Agent/Profile 并填依赖 JSON；2. 使用 Secret 引用创建任务；3. 验证缺失信息进入 `NEEDS_USER_INPUT` 并补齐；4. 修改契约 Hash 后执行，门禁拒绝；5. 查看审计/产物/重放；6. 校验正确性、性能、回滚三套基线及 A6 依赖基线；7. 触发每类异常并确认统一收口；8. `/api/v1/audit-logs` 响应中 grep 不到 Secret 明文 |
| 用户验收方式 | 点“环境→任务→审计”；看到 Secret 脱敏、Hash 拒绝和“重放”入口均可操作即通过 |

#### 阶段 B 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | Runner 契约执行、确定性门禁、参数三态、测试四态机、AgentPlan |
| 前端交付 | `/tasks/:id` 的“执行时间线/参数门禁/测试状态/AgentPlan”区块 |
| 端到端验证案例 | 1. 提交候选并启动任务；2. 验证 Runner 读取冻结契约、参数三态和四态测试机；3. 查看 AgentPlan 的步骤、前置、成功/失败条件和产物；4. 评价完成后逐步追溯契约条款、参数和执行者；5. 失败候选不能进入评价，审核页 Diff 可采用/拒绝 |
| 用户验收方式 | 点“任务→任务详情→执行”；每一步都有状态与证据，失败候选不能进入评价即通过 |

#### 阶段 C 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 变更 DSL/物化协议、NATS 源码链路、Pulsar 算法候选、Nginx/Redis/Envoy Adapter |
| 前端交付 | `/candidates/:id` 的“变更类型/源码 Diff/配置拓扑/正确性门禁”区块 |
| 端到端验证案例 | 1. NATS 源码候选完成读→改→编译→验证→回滚；2. Pulsar 算法候选通过正确性门禁；3. Nginx 配置变更后 dump 与流量探针一致并可 reload/回滚；4. Redis 参数及主从/分片变更后写入、复制、重启逐项比对，故障注入阻断错误候选；5. Envoy xDS/静态配置两路径变更后路由分布、权重和熔断行为符合预期；6. 三个 Adapter 各执行配置变更与回滚测试并查看真实物化 Diff |
| 用户验收方式 | 点“候选→新建”选择样本→“物化 Diff→执行结果”；能看见真实变更与门禁结果即通过 |

#### 阶段 D 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 多组件拓扑执行、生命周期、架构候选、StarRocks FE/BE 基准与回滚 |
| 前端交付 | `/tasks/:id` 的“拓扑图/组件 Ready/端到端指标/回滚”区块 |
| 端到端验证案例 | 1. 提交 FE/BE 配比、分片策略和组件增减候选；2. 部署并逐组件观察生命周期 Ready；3. 跑端到端指标；4. 注入退化并确认逆序清理/回滚，拓扑、健康检查和基准结果全部恢复 |
| 用户验收方式 | 点“任务→拓扑”；所有组件显示 Ready，指标可见，点“回滚”后拓扑恢复即通过 |

#### 阶段 H 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | PlatformCandidate、平台独立 Evaluator、部署与回滚、与业务候选隔离 |
| 前端交付 | `/meta/strategies` 的“平台候选/指标/Promote/回滚”区块 |
| 端到端验证案例 | 1. 创建 PlatformCandidate 并运行平台正确性基线；2. 由独立 Evaluator 评价并人工 Promote；3. 部署后指标退化触发回滚；4. 验证平台候选不进入业务 Evaluator/Pareto，页面显示独立指标、部署、回滚和隔离状态 |
| 用户验收方式 | 点“平台策略→候选详情”；看到独立指标、Promote 确认和回滚按钮即通过 |

#### 阶段 E 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 页面所需程序筛选、环境/Agent/Profile 查询、任务详情 Diff/产物/模型调用/审计 API |
| 前端交付 | `/programs`、`/environments`、`/agents`、`/profiles`、`/tasks/:id` 完整区块 |
| 端到端验证案例 | 1. 按类型组合筛选程序并查看契约/环境/任务；2. 打开环境、Agent、Profile 页面验证全部字段；3. 在任务详情展开 Diff、产物、模型调用、审计；4. 每个页面验证组件矩阵要求和真实空态 |
| 用户验收方式 | 菜单逐项进入上述五个路由，字段可筛选、详情可展开且空态显示“未提供”即通过 |

#### 阶段 F 交付物

| 项 | 内容 |
|---|---|
| 后端交付 | ②③ 节点逐项生产者→消费者决策、保留/销案记录、端点清理保护 |
| 前端交付 | `/system/decisions` 的“节点决策/消费者/证据/状态”区块 |
| 端到端验证案例 | 1. 打开 ②③ 全部节点清单；2. 逐节点查看生产者、消费者、API/事件和测试证据；3. 分别标记保留或销案，销案前验证无前端/API/文档消费者；4. 打开证据链接并确认审计记录与端点清理保护 |
| 用户验收方式 | 点“系统→决策”；每个节点都有消费者、测试证据和保留/销案结果即通过 |

#### 各阶段阶段验收（机械判定）

每个阶段结束都执行基础回归 `go test ./...`，但它只是基础回归，不是该阶段的完整验收。`<base>` = 本阶段首个 commit 的父提交，`<head>` = 本阶段最后一个 commit。P7b 之后产品名守卫必须 PASS。

```bash
# 第三组件反证（只在 C6/C7/C8 各自验收执行，不是每个阶段都执行）
git diff --name-only <base>..<head> \
  -- internal/adapter internal/controlplane internal/optimizer internal/benchmark \
     internal/model internal/agent internal/codingagent internal/worker \
     internal/knowledge internal/meta internal/global \
  | wc -l
# 期望：0（引入第三组件的验证 PR）

# P7a 创建的测试；P7b 之后同一命令改为零违规 fail 模式
go test ./internal/adapter/ -run TestNoProductNamesInCore -v
# 期望：PASS
```

九个阶段的专属断言如下（均在基础回归之外执行，期望输出写在命令后）：

| 阶段 | 专属断言命令 | 期望输出 |
|---|---|---|
| P | `go test ./internal/adapter/ -run 'TestNoProductNamesInCore|TestCoreObjectContract' -v` | P7a 输出违规清单/计数；P7b 输出 `0 violations`，PASS |
| A | `go test ./internal/contract/... ./internal/explore/... ./internal/baseline/... ./internal/isolation/... -run 'Test(FrozenContractRejectsMutation|ExploreEvidenceReplay|BaselineLedgerReconcile|IsolationRelease)' -v` | 修改冻结契约返回 401/403；隔离解除和探索/基线证据 PASS |
| G | `go test ./internal/gateway/... ./internal/audit/... ./internal/baseline/... ./internal/secret/... -run 'Test(SecretAbsentFromAuditLogs|BaselineLedger|NeedsUserInput|ExceptionClosure)' -v` | Secret 明文 grep 不到；三套基线、缺失信息和异常收口 PASS |
| B | `go test ./internal/worker/... ./internal/agent/... ./internal/runner/... -run 'Test(ContractReference|Deterministic|ParameterGate|TestStateMachine|AgentPlan)' -v` | 同候选同契约执行序列一致；非法参数/失败候选被拒绝 |
| C | `go test ./internal/adapter/nginx/... ./internal/adapter/redis/... ./internal/adapter/envoy/... -run 'Test(ConfigurationChange|Rollback|CorrectnessGate)' -v` | 三个 Adapter 各自配置变更与回滚 PASS；正确性失败阻断候选 |
| D | `go test ./internal/benchmark/... ./internal/adapter/starrocks/... -run 'Test(TopologyReady|ReverseRollback|EndToEndBenchmark)' -v` | 组件逐个 Ready；退化后逆序回滚，指标恢复 |
| H | `go test ./internal/meta/... ./internal/evaluator/... -run 'Test(PlatformCandidateIsolation|PlatformBaseline|PromoteRollback)' -v` | 平台候选不进入业务 Evaluator/Pareto；Promote/回滚 PASS |
| E | `go test ./internal/gateway/... ./internal/model/... -run 'Test(PageFieldConsumer|EmptyState|TaskArtifactAudit)' -v` | 五个页面字段、空态、Diff/产物/模型调用/审计消费者均 PASS |
| F | `go test ./internal/meta/... ./internal/gateway/... -run 'Test(DecisionEvidence|RetainOrClose|EndpointCleanupGuard)' -v` | 每个节点均有消费者证据；保留/销案和清理保护 PASS |

每阶段还要启动开发服务，按对应端到端验证案例操作并保存 e2e 报告；命令中的测试由相应阶段创建，不能把不存在的测试名当作验收前提。

## 3. 阶段依赖图（含 G/H，与执行主序一致）

```mermaid
graph TD
  subgraph A[A 让「人能用」P0]
    A1[A1 契约生命周期] --> A2[A2 契约页]
    A1 --> A3[A3 参数 Renderer]
    A1 --> A6[A6 依赖 BaselineJob]
    A6 --> A7[A7 基线页]
    A4[A4 探索页] --> A5[A5 证据结构]
    A8[A8 隔离解除]
  end

  subgraph G[G 登记与门禁 P1]
    G1[G1 环境/Agent/Profile 后端]
    G2[G2 依赖JSON+Secret+缺失信息]
    G3[G3 任务创建与执行门禁]
    G4[G4 审计/产物/重放统一]
    G5[G5 三套基线+BaselineLedger]
    G6[G6 Secret 脱敏与权限边界]
    G7[G7 异常状态收口]
  end

  subgraph B[B 契约驱动闭环 P1]
    B1[B1 Runner 吃契约] --> B2[B2 确定性执行]
    B3[B3 参数三态门禁]
    B5[B5 测试四态机] --> B6[B6 测试审核页]
    B7[B7 AgentPlan]
  end

  subgraph C[C 编码与算法 P2]
    C0[C0 候选 DSL ★前置] --> C3[C3 算法候选]
    C1[C1 源码优化] --> C2[C2 Diff 证据] --> C3
    C3 --> C5[C5 Pulsar 能力]
  end

  subgraph D[D 架构进化 P2]
    D1[D1 多组件拓扑] --> D2[D2 组件生命周期]
    D1 --> D3[D3 架构候选]
    D3 --> D4[D4 StarRocks 基准]
  end

  subgraph H[H 平台自身进化 P2]
    H1[H1 优化对象定义] --> H2[H2 平台自身基线]
    H2 --> H3[H3 部署与回滚]
    H1 --> H4[H4 与业务候选隔离]
    H2 --> H5[H5 可视化]
  end

  FE0[前端阶段 0：组件库]

  A1 --> B1
  A3 --> B1
  A3 --> B3
  A6 --> B4[B4 六项对账]
  A1 --> G3
  G1 --> E1[E1 环境页 UI]
  G1 --> E2[E2 Agent 页 UI]
  G1 --> G2
  G2 --> A4
  B1 --> C1
  B2 --> C1
  C0 --> C3
  B2 --> D1
  C0 --> D3
  C3 --> H1
  D3 --> H1
  G5 --> H2
  G4 --> H5
  FE0 --> A2
  FE0 --> A4
  FE0 --> A7
  FE0 --> B6
  FE0 --> E1
  FE0 --> E2
  FE0 --> E4
```

**执行主序**（定位对齐后的最终顺序）：

```
P（定位对齐与通用化）→ 前端阶段 0 → A → G1/G2 → B → C0 → C（含 5 个 Adapter）→ D
→ G3-G7 → H → E → F
```

**关键变化**：
1. **P 阶段提到最前** —— 通用化不做，后面每个 Adapter 都会往 Core 里塞产品名
2. **前端阶段 0 独立且位于 P 与 A 之间** —— 视觉组件库是所有页面的前提
3. C 阶段包含 5 个 Adapter 接入，是「通用性反证」的实际落点

## 4. 工作量估算

| 阶段 | 项数 | 人日 | 优先级 | 备注 |
|---|---|---|---|---|
| **P 定位对齐与通用化** | **8（P1–P6 六主任务 + P7a/P7b 两子任务）** | **62d** | **P0（最先）** | Core 去产品化（**11 个 Core 目录**）+ Manifest 门禁 + 候选协议骨架 + 对象抽象（**全链路 6 个类型**）+ 知识库消费点 + 层级契约 + **静态守卫测试** |
| A 让「人能用」 | 8 | **40d** | P0 | 契约生命周期/页面/Renderer/探索/基线/隔离 |
| G 登记与门禁 | 7 | **45d** | P1 | 登记后端、依赖+Secret、门禁、审计、三套基线、脱敏、状态收口 |
| B 契约驱动闭环 | 7 | **28d** | P1 | Runner 吃契约、确定性执行、参数门禁、测试四态机、AgentPlan |
| C 编码算法 + 样本接入 | 8 | **62d** | P2 | C0 候选 DSL + 源码链路 + **5 个 Adapter（含 NATS/Nginx/Redis/Envoy）** |
| D 架构进化 | 4 | **76d** | P2 | 多组件拓扑（19 处 `r.adapter`）+ StarRocks 基准 |
| H 平台自身进化 | 5 | **42d** | P2 | 对象/基线/部署回滚/隔离/可视化 |
| **前端阶段 0** | **1** | **15d** | **P0** | GlowRing/TickDial/EvidencePanel/GlassPanel/DiffViewer 及消费矩阵 |
| E 剩余页面 | 4 | **24d** | P2 | E0/E1/E2/E4 |
| F ②③ 决策 | 3 | **12d** | P3 | 逐节点决策 + 清理 |
| **合计** | **54** | **406d** | | |

> **与 codex 对齐**：codex 二次评审估 385d（不含阶段 P/前端基础设施/5 个 Adapter）。
> 加上这三块后 392d 仍可能偏低 —— **P1「Core 去产品化」涉及 51 个文件，是最不确定的一项**。
> 排期按 **460d** 留缓冲。

### 4.1 前端工作量（补此前遗漏）

原计划把前端压缩成 5 条从属任务（24d），实测前端已有 **14,718 行 / 28 个页面**，
新增 6 个页面每个都带圆环/证据链/Diff/图表，必须独立成阶段。

| 任务 | 内容 | 人日 |
|---|---|---|
| **0.1** | 视觉组件库（`GlowRing`/`TickDial`/`EvidencePanel`/`GlassPanel`/`DiffViewer`） | 6d |
| **0.2** | 空态/加载/错误/部分成功的统一模式 | 2d |
| **0.3** | 长任务进度展示（SSE 事件流复用） | 2d |
| **0.4** | 自进化可视化总体框架（程序进化 + 平台进化两个层面） | 3d |
| **0.5** | 前后端联调约定（错误码/分页/时间格式） | 2d |

**前端合计**：基础设施 15d + 页面 24d = **39d**。

## 4.5 明确的范围外（不做，但要写清为什么）

codex 要求：如果「完整平台」限定为三大验收场景，必须显式标注范围外，否则会被误认为已覆盖。

| 范围外项 | 为什么不做 | 现有状态 |
|---|---|---|
| 跨程序联合优化与全局资源调度 | 需要多个真实程序同时在线；`internal/global` 只有配额分配接线，`interference.go` 零外部引用 | `docs/gap-analysis/design-docs-landed-status.md:56` 标为部分实现 |
| 自动灰度发布 | 生产部署闭环属另一条产品线 | `production/` 有 7 个文件，未接通 |
| 多租户隔离 | 当前是单组织模型 | `organizations` 有多条记录能力，无隔离 |
| 生产环境高可用与灾备 | 属运维范畴 | 无 |
| 计费、配额、组织级权限 | `rbac` 有基础，计费无 | 部分 |
| 完整告警通知渠道 | 只有站内事件 | 无 |
| 外部依赖的自动变更 | 需求原则 13/14 明确「依赖由用户保证」 | 不做是对的 |
| 平台自身自动改自身源码并自动发布 | 极危险；H 阶段只做「候选 + 人工确认 + 可回滚」 | H3 只到「可回滚」，不自动化 |
| **大模型训练调优** | 用户明确「以后做」。需要检查点、早停、资源租约、长周期实验，与当前实验框架不是一套 | **只留「优化对象」抽象（P4），不实现任何训练相关能力** |
| **K8s 集群级调优** | 同上。需要系统级任务、干扰矩阵、SLO 全局约束 | `global` 包只有配额分配接线，`interference.go` 零外部引用 |
| **AI 网关负载策略调优** | Envoy 样本只验证「策略型候选」这条路通，不做真实多模型网关 | C8 只做 Envoy 单一组件 |

> **这些不做的判断依据**：需求文档未要求，或明确归给用户/运维。
> 若将来要做，必须先写 ADR 并更新本计划。

## 4.6 计划的完整性与范围声明

按 codex 二次评审的判定：

> 修订后仍不能称为「完整平台交付计划」。

**本计划的准确定位**：
- ✅ 覆盖需求 §1–§15 的**主线能力**（接入 → 契约 → 基线 → 优化 → 评价 → 审计）
- ✅ 覆盖 StarRocks/Pulsar 的**三大验收场景**（配置 / 编码+算法 / 架构）
- ✅ 覆盖 §12 全部 10 个页面
- ❌ **不覆盖**上面 4.5 列出的 8 项

**照着做完能得到什么**：一个能对 StarRocks 和 Pulsar 完成「配置→编码→算法→架构」全维度自进化、且全过程可在 UI 上看到、可审计可重放的平台。

**做完不能得到什么**：跨程序联合优化、自动灰度、多租户、高可用、计费等。

## 5. 关键风险

| # | 风险 | 影响 | 应对 |
|---|---|---|---|
| **R1** | **StarRocks/Pulsar 真机环境不可用** | 场景 1–3 无法验收 | 先确认测试集群可用性；不可用则用容器化部署（`container-serve` 已支持 docker） |
| ~~R2~~ | ~~算法/架构候选的表达方式未定义~~ | ~~C3/D3 无法实现~~ | **已升级为任务 C0**（codex 评审：风险应成为正式任务而非风险） |
| **R3** | **多组件拓扑（D1）改动面大** | `runner.go` 单 Adapter 假设贯穿全局 | 需先做 ADR 记录「单 Adapter → 多组件」的迁移策略 |
| **R4** | **②③ 层 23 个无调用节点** | F 阶段若接线成本过高 | 已给「包 A 接线 / 包 B 销案」的二分方案 |
| **R5** | 154 人日跨度长，中期可能失焦 | 半成品 | 每个阶段必须有独立可验收的产物，不做「全做完才算完」 |

---

## 6. 实施纪律（每项任务必须遵守）

1. **先读设计再动手** —— 每项任务的设计文档已存在（见各任务的需求依据）
2. **一特性一 PR**；PR 必须带测试
3. **不许新增无消费者字段** —— 加字段同时写清消费点
4. **不许假成功** —— 未接线就标 `wired:false`，无数据就显示「未提供」
5. **UI 与后端同步** —— 后端能力做完必须同时有可见入口，否则不算完成
6. **每阶段结束出报告** —— 按 `docs/acceptance` 既有格式

---

## 7. 与 codex 的对齐结果（2026-12-07）

codex 对照需求 §1–§15 + 40 份设计 + 真实代码，对本计划做了逐项评审。

### 7.1 codex 指出的正确问题（已修订）

| # | 问题 | 我的处理 |
|---|---|---|
| 1 | 漏掉**候选变更 Schema/DSL** —— `candidateProposal` 只有 `Config map[string]interface{}`，源码与架构变更无表达能力 | **新增 C0 任务**，排在 C3/D1/D3 之前 |
| 2 | 漏掉 13 类关键能力（程序/环境/Agent 登记、依赖 JSON、任务门禁、审计统一、三套基线、Secret 脱敏、异常状态） | **新增阶段 G（7 项）** |
| 3 | E3「平台自身进化」没有定义生产对象 ⇒ 典型 World B | **拆成阶段 H（5 项）**，先回答「优化什么、怎么证明、怎么回滚」 |
| 4 | 工作量明显低估 | **154d → 222d**；D 阶段 32d → 76d（实测 `agent.go` 有 **19 处 `r.adapter`** 直接引用） |
| 5 | F2 把 24 个节点打包决定，不符逐项验证 | 改为**逐节点**建立「生产者→消费者→API→测试→是否保留」 |
| 6 | F3 预先断言 17 个拍端点该删 | 改为**先核实**（前端消费/API 合约/文档引用/链接器保活） |
| 7 | 任务项数写 33 实际 31 | 已修正（现为 **7 阶段 32 项** + 阶段 G/H 共 **44 项**） |

### 7.2 codex 判断有误的一条（已核实）

codex 说「契约是 11 类内容，不是 10 项」。实测 `docs/RSI...需求文档.md:96-107` 是 **10 个 `- ` 列表项**（程序画像 → 组件拓扑和生命周期）。它说的第 11 项「版本、Hash、源码版本、Agent、模型、时间、产物、人工确认记录」在**下一段落**，属于「契约必须保存」的记录要求，不是「契约必须包含」的内容项。

**结论：保持 10 项，但在计划里显式区分「10 项内容」与「记录项」。**

### 7.3 codex 的最终判定（原文）

> **不能照着当前计划做完就得到完整平台。**
>
> 这是一个「补齐主要 P0/P1 以及 StarRocks/Pulsar 场景骨架」的计划，不是完成需求 §1–§15 的完整平台交付计划。

**我接受这个判定。** 修订后（新增 C0 + 阶段 G + 阶段 H）覆盖了它列出的 13 项缺口，但需注意：

**阶段 G/H 的工作量尚未估算** —— codex 未给数字，我需要再核实一次才能补全第 4 节的表。**当前 222d 是不含 G/H 的数字。**

---

## 8. 待办与本计划的状态

### 8.1 已完成

| # | 项 | 状态 |
|---|---|---|
| 1 | codex 两轮评审 + 定位对齐后的自洽性评审 | ✅ 完成（见 §7；第三轮评审结论见 §7.4） |
| 2 | 阶段 G/H 工作量估算 | ✅ 完成（G 45d / H 42d，见 §4） |
| 3 | 定位对齐（五层模型、验收矩阵、通用性约束） | ✅ 完成（`docs/architecture/platform-positioning.md`） |
| 4 | 执行主序修订为 **P → 前端0 → A → G1/G2 → B → C0 → C → D → G3-G7 → H → E → F** | ✅ 完成（见 §3） |

### 8.2 待补（排期前必须完成）

| # | 项 | 为什么必须补 | 阻塞谁 |
|---|---|---|---|
| **1** | **补 codex 第三轮评审提出的 9 条机械约束到任务清单** | positioning §10 已写规则，但计划里 P1–P7 的验收标准需逐条对齐（尤其「第三组件反证 Core 变更文件数 = 0」要变成可执行判据） | 阶段 P 开工 |
| **2** | **P1 的范围与顺序细化** | 「11 个 Core 目录去产品化」是最大不确定项（51 个文件）。需拆成可独立验证的小 PR，否则一个 PR 改不完也审不动 | 阶段 P 开工 |
| **3** | **细化 C6/C7/C8 三个 Adapter 的工作量** | 现在是按「一个 Adapter ≈ 8d」粗估，但 Nginx（配置解析+reload）、Redis（主从/分片）、Envoy（xDS 配置）复杂度差异大 | 阶段 C 排期 |
| **4** | **前端阶段 0 的组件接口定义** | 15d 是估的，需先定 `GlowRing`/`TickDial`/`EvidencePanel`/`GlassPanel`/`DiffViewer` 的 props 与行为，否则 6 个页面会各写各的 | 前端开工 |

### 8.3 立即可开工的项

**按执行主序，第一件是阶段 P 的 P7a（产品名静态检查守卫，warning 模式），不是旧列表意义上的 P7 一次性完成。**

理由：它是**唯一能让后续所有工作自动受约束**的一项。
- 先有守卫，P1 的「去产品化」才有客观判据（跑测试就知道改干净没）
- 先有守卫，C6/C7/C8 接入时不改 Core 才有机械保证
- 先有守卫，未来任何人加产品名会立刻被测试拦住

如果先做 P1 后做 P7，就等于「凭感觉改 51 个文件，改完不知道干净没」。P7a 只记录并警告现状；P1a–P1f 清零后才执行 P7b fail，避免在已知基线违规时阻断第一批修复。
