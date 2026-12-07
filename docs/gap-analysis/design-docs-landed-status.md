# docs/ 设计文档落地状态盘点

> 盘点范围：`docs/` 下 **90 份** Markdown，约 **57000 行**
> 基准需求：`docs/RSI程序自动接入与契约驱动自进化需求文档.md`
> 方法：codex 读根目录 16 份大文档 + engineer 逐份 grep `docs/design/`(21) 与 `docs/prd/`(8) + PM 逐节点比对 `docs/handoff/`(3，9962 行)
> 生成时间：2026-12-07

---

## 0. 最重要的发现：仓库里有「两个平行世界」

这不是「做得少」，而是**做了两套，只有一套在跑**。

| | **World A（真跑）** | **World B（设计齐全，零生产调用方）** |
|---|---|---|
| 执行体 | `Runner` → `optimizer.Engine.Run`（engine.go:529）+ `agent/agent.go` | `controlplane` 的 evolution_run / hypothesis_* / candidate_*（8+ 文件）+ `experiment` 22 节点流水线 |
| 生产调用者 | `cmd/rsi-web` → `NewRunner` | **零** |
| 前端出口 | 总览、任务页真实数据 | 20 个 `*-plan` 端点，**只有 3 个有前端消费** |

### 作者自己写下的证据

`internal/controlplane/evolution_run.go:833-836`：

> `BuildEvolutionLifecyclePlan` 返回暂停/恢复的约束说明。
> **除了给前端展示，更重要的是让 Pause / Resume / Freeze / Unfreeze 成为生产可达代码 —— 否则 Go 链接器会把它们整段裁掉。**

**这些接口存在的目的，是防止链接器把实现裁掉，不是因为有消费者。**

同款模式在 `bottleneck.go:475`、`group_decision.go:298`、`evaluator_gate.go:345`、`candidate_identity.go:377` 全部复现，
Plan 里构造的对象 ID 直接写成 `"plan"` / `"plan-rec"` / `"plan-sample"`。

### 这违反项目自己的规则

`AGENTS.md` 明令：**「不允许新增没有消费方的字段/常量」**、**「不许定义没有生产者的枚举值/分支」**。

而 World B 里：
- **20 个 plan 端点，17 个无前端消费**（已核实：`access/plan`、`evolution/plan`、`evolution/budget-plan` 有；其余 17 个为 0）
- `HypothesisGroupDecision` 的四个终态 `CONFIRMED/REJECTED/INCONCLUSIVE/VOID`（`group_decision.go:21-42`）**有定义、有测试、无生产者**

---

## 1. 根目录 16 份大文档

| 文档 | 核心要求 | 判定 | 证据 | 与需求 §14 |
|---|---|---|---|---|
| RSI 平台总体架构设计 | 五平面分层、接入/实验/优化/知识/生产闭环 | 🟡 部分 | `runner.go:518-660` 是模块化单体，非五平面独立落地 | 全部 |
| RSICore内部架构与Agent协作机制设计 | Goal、Agent 协作、假设生成、候选实验、Evaluator、知识沉淀 | 🟡 部分 | `internal/agent` 存在；6 个 `EvolutionControlNode` 仅在 `evolution_run.go:30-68` 定义，**生产无执行者** | 接入/优化/门禁/Evaluator |
| LanguageAdapterSDK 与通用程序接入体系设计 | Generic/Language/Domain Adapter + Capability Manifest | 🟡 部分 | `internal/adapter` 91 个 Go 文件；生产经 `runner.go:529-560` 注入 | 接入/依赖识别/安全 |
| Optimization Engine：通用优化搜索与多目标自适应 | 统一优化问题、搜索空间、多目标、硬约束、自适应 | 🟡 部分 | `optimizer/engine.go:197-210,529` 被 Runner 调用 | 优化/正确性/统计/Evaluator |
| OptimizationSearchEngine 优化搜索引擎详细设计 | 细化搜索变量、候选生成、策略选择 | 🟡 部分（**早期版**） | `engine.go:529-660` 被调用 | 同上 |
| Benchmark & Evaluation Engine | 真实 Benchmark、正确性、指标、统计评价、可信度 | 🟡 部分 | `serve_benchmark.go:288,547,972`；`runner.go:48-68` 创建，`:128/:160` 执行 | 基线/正确性/重复实验/统计 |
| **ExperimentPlane与分布式实验执行平台** | 23 节点 Pipeline 编排 | **🗑️ 应废弃** | `pipeline.go:124,343` 存在但**零生产调用**（总引用 64：53 处在 `_test.go`、11 处为定义与注释）；`n32-decision.md:113-125` 判定废弃 | 原对应依赖/优化/回滚，现不作验收路径 |
| AdapterSDKAndExperimentWorker | Adapter SDK、Worker 沙箱、负载运行、回滚、结果回传 | 🟡 部分 | `worker/executor.go:135-145`；`runner.go:192-204` 注入；`:772-811` 构造 JobSpec | 安全/正确性/回滚/审计 |
| ControlPlane之控制平面与产品化交互 | 控制面、任务/审批/治理、页面交互 | 🟡 部分 | `internal/controlplane` 214 个 Go 文件；`web/src/pages` 28 个 TSX；**§12 的 10 页只做了 4 页** | 接入/审批/审计 |
| Knowledge&Data Plane | 程序知识、性能知识、实验事实、可复现产物 | 🟡 部分 | `internal/knowledge` 8 个文件；`runner.go:817-849` 调用 `persistKnowledgeAndArtifacts` | 证据可重放/审计/沉淀 |
| **多程序协同优化与全局资源调度** | 跨程序联合优化、全局资源分配、干扰控制 | **🟡 部分（原判"未投入"需修正）** | `internal/global/` 有 `budget.go`/`controller.go`/`interference.go`/`topology.go`；`cmd/rsi-web/main.go:477-490` **真接线**（`NewTopology`/`Allocate`/`ResourceBudget` 共 9 处）；但 `interference.go` 外部零引用 | 依赖基线/优化/资源安全 |
| 生产部署与闭环优化 | 灰度、发布、监控、回滚、闭环再优化 | 🟡 部分 | `internal/production` 7 个文件（deployment/promotion/rollback）；完整自动灰度未接通 | 生产正确性/回滚/审计 |
| 核心数据模型、数据库设计、接口协议与研发实施蓝图 | 统一核心实体、Schema、协议、研发蓝图 | 🟡 部分 | `internal/model` + `internal/store`（GORM） | 契约版本/审计/状态 |
| 数据库 Schema 与核心 API 详细设计 | Project/Program/Version/Goal/Task/Experiment 表与 API | 🟡 部分（**早期版**） | `store/db.go`、`repository.go`；与上一份重叠 | 注册/任务/契约/实验/审计 |
| 总体技术架构、服务拆分与分布式部署 | 五平面、服务拆分、分布式部署 | 🟡 部分 | `cmd/rsi-server`/`rsi-worker`/`rsi-web`/`rsi-cli` 四个二进制；核心仍集中在 `controlplane` | 安全执行/分布式/审计 |
| RSI程序自动接入与契约驱动自进化需求文档 | **基准尺子** | — | 不参与判定 | — |

---

## 2. `docs/design/` 21 份 + `docs/prd/` 8 份

### ✅ 已落地（18 份，均有生产调用点）

| 文档 | 核心要求 | 证据（生产调用点） |
|---|---|---|
| container-serve-design | 4 语言适配器 Start/Stop/HealthCheck 在 docker 真可用 | `adapter/serve_target.go:36,51,62,82`；`serve_lease.go`；真机测试 `serve_network_real_test.go` |
| cpp-java-ast-design | C++/Java 用 gotreesitter 精确 AST | `go.mod:7`；`sourceutil/ast_java.go:7,8,28`；`ast_cpp.go`；`ast_regression_test.go` |
| frontend-login-design | 真实登录→签名 token→路由守卫 | `controlplane/auth.go:11,71`；`main.go:688` `RequireAuth`；前端 `AuthContext.tsx`/`RequireAuth.tsx` |
| n32-dual-execution-layer-decision | 废止 23 节点执行路径，执行体物理隔离 | ✅ **决策已执行**：`RunPipeline` 生产调用点 = 0（总 64：53 处测试、11 处定义与注释） |
| n36-cross-process-facts-decision | 失败事实跨进程存活（`failure_kind` 通道） | `worker/failure_facts_test.go:37` 字段集冻结守卫；`benchmark/warmup.go:43-44`；`warmup_stage.go:107-118` |
| n45-skip-cause-decision | 跳过原因体系 | `optimizer/skip_classify.go:46,67`；`candidate_events.go:35,62,74` |
| n45c-all-skipped-decision | 一个候选都没测成 ⇒ 中止不产报告 | `replay/executor.go:228,259,357,460` |
| n45d-param-reconcile-decision | 参数声明↔真实集对账，五态归因 | `adapter/dependency_reconcile.go:47-78`；`controlplane/reconcile_stage.go:57-61` |
| persist-knowledge-design | knowledge/artifact/worker 真实持久化 + 启动重建 | `controlplane/persist.go`；`main.go:346-348,401,534` |
| plugin-registry-design (P0) | Adapter 插件化注册中心 | `adapter/registry.go:41`；`adapter_service.go:222,310` |
| plugin-registry-p1-design | 可观测/可持久化/可启停 | `registry.go:28,220,232,244,293-294` |
| plugin-registry-p2-design | 外部插件注册链路 | `adapter/remote/`：`client.go`、`manager.go:285,327,415`、`external_manifest.go`、`permission.go` |
| serve-eval-design | 独立压测客户端，生命周期收进 `ServeEngine` | `serve_benchmark.go:185,188,288`；**接线** `optimizer/serve_evaluator.go:136` |
| shadow-replay-design | 影子评估离线重放 | `controlplane/meta.go:30-32,215` `runShadowReplay` |
| worker-distributed-design | Worker 独立进程 + 跨进程调度 | `cmd/rsi-worker`；`remote/client.go:22,33`；`manager.go` |
| + 8 份 PRD | 需求被上述设计承接 | 同上 |

### 🟡 部分落地（4 份）

| 文档 | 核心要求 | 实情 | 证据 |
|---|---|---|---|
| **agent-first-llm-design** | ANALYZING/PLANNING/OPTIMIZING(参数) 三处改调 agent | **要改的 3 处一处没动**，仍直连模型；实际接线的是「源码编码走 codingagent」，那是文档里另一行（本来就标已完成） | `agent/agent.go:1082,1120,1257` 全是 `cl.CompleteJSON(...)`；`main.go:395` `SetCodingAgent` |
| **p4-f10-f7-design/-prd/-tasks** | F10 隔离解除 T01–T12 + F7 manifest T13–T22 | **T01–T04 已提交，T05–T22 未做**；F7 代码零命中 | T01 `execution_job_repository.go:52`；T02 `:163`；T03 四列+`stampIsolationSince`；T04 `ListActiveIsolation`+`dispatcher.go:77`。<br>**门禁仍是 `ListJobsRequiringIsolation`（无时间下界）⇒ T05 未做** |

### 🗑️ 冲突 / 应废弃（2 份）

| 文档 | 问题 | 证据 |
|---|---|---|
| **phase-4-consensus.md** | **与 N32 直接冲突，全文 0 次提及 N32** | `:310` 「④ 要求『23 节点全部落库』」；`:125` 仍以 23 节点为框架；`:343` 「23 节点记录完整」当验收标准。而 `RunPipeline` 生产零调用 ⇒ **这些验收条目无法达成** |
| `ExperimentPlane...` | 已被 N32 推翻 | 见上表 |

### 📄 说明文档（1 份）
`web-visual-baseline.md` — 我们刚写的分析，非实现设计。

---

## 3. `docs/handoff/` 3 份（9962 行）

**这三份是串行链，不是并列方案**：PR4 → ② → ③，每份的「已完成」都包含前一份。基线不同不是矛盾。

| 文档 | 实际是什么 |
|---|---|
| PR4-状态机事件恢复 (3036行) | **不是 ②③ 设计**，是 ①-B 的第 4 个 PR：合并两套状态机、统一终止原因、PAUSE 恢复、崩溃恢复、事件队列 |
| ②策略假设层 (3135行) | ② 14 节点实现方案（5 个 PR），内含设计文档 §4/§7 全文 |
| ③候选管理层 (3791行) | ③ 20 节点实现方案，内含设计文档 §5/§9 全文 |

### ② 14 节点：**1 个 ❌、13 个 🟡、0 个 ✅**

全部 14 个节点在 `cmd/ agent/ optimizer/ experiment/ meta/` 的**外部引用检索结果为空**。

- **❌ 节点 3「生成候选假设」**：`HypothesisDraft` 全仓只在 `hypothesis_validation.go:659` 被**占位构造**（`_ = ValidateHypothesis(HypothesisDraft{},…)`）⇒ **没有生产者**，只有消费端 `DedupeHypotheses:607`
- 其余 13 个：函数全有（`AnalyzeBottleneck:234`、`ValidateHypothesis:242`、`BuildSearchPlan:169`、`DecideGroup:94`、`ResolveGroupContinuation:217`…），**但无生产调用者**

### ③ 20 节点：**8 个 ✅、10 个 🟡、1 个 ❌**

这里必须分三层看，「连常量都没有」是对的，但真相更糟：**③ 有 9 个文件、约 25 个导出函数，是一份完整的重复实现，只是没有调用者**。

| 类 | 节点 | 说明 |
|---|---|---|
| **✅ 8 个（World A 真跑通）** | 1 生成候选(searcher)、6 去重(`quad_hash.go:48`+`experiment_memo`)、9 调度(`dispatcher.go:143`)、10 收集结果、11 排除无效(`engine.go:307`)、12 统计(`statistical_engine.go`)、15 分类(`evaluator.go:14-21`+`persist.go:517`)、16 Pareto(`candidate.go:93`)、19 落库(`model.Candidate/Experiment/Evaluation`) | 能力归属是 `optimizer`/`worker`，**不是 controlplane 的 ③ 层** |
| **🟡 10 个（有实现无调用）** | 2 身份/3 物化/4 指纹/5 预筛/7 候选预算/8 重试预算/13 双收益/14 累计收益/18 人工决策/20 回传 | 其中 **5 项（物化/指纹/身份/预筛/不可变存储）承载只有它能回答的准确性问题，World A 无替代物** |
| **❌ 1 个** | 17 约束后偏好排序 | `PreferenceOrder`/`RankByPreference` 全仓 0 命中 |

### PR4 落地情况

| 子项 | 判定 | 证据 |
|---|---|---|
| statemachine 迁移表 | 🟡 | `statemachine.go:98-108` 有完整表，**生产零调用** |
| evolution_events + advisory lock | 🟡 | `evolution_events.go:57,89` 存在，**无写入者**（EvolutionRun 从不被构造） |
| EvolutionRunRegistry | 🟡 | `evolution_run.go:520-578` 完整，**全仓无调用** |
| PAUSE/RESUME/Freeze | 🟡 | 只在 `BuildEvolutionLifecyclePlan` 里跑一遍，注释自认**防链接器裁剪** |
| 崩溃恢复 | ✅ **但不是同一件事** | 真实生效的是**任务级** checkpoint（`TaskCheckpoint` + `POST /tasks/:id/resume`，`runner.go:1012`）；PR4 设计的是 **EvolutionRun 级**，两者不是同一层 |

---

## 4. 文档间矛盾清单

| # | 矛盾 | 严重度 | 说明 |
|---|---|---|---|
| 1 | **②③ 的输出契约建立在已废弃的假设上** | **最高** | ②③ 两份 handoff 都原样收录设计文档 §6「④ 23 节点」，而 N32 已判定其废弃。③ 节点 3「物化」唯一调用者就在那条死路径上 |
| 2 | **phase-4-consensus 与 N32 直接冲突** | **最高** | consensus `:310` 要求「23 节点全部落库」，全文 0 次提 N32。以时间论 N32 在前、consensus 在后，但 consensus 未处置 |
| 3 | **层间接口两头都空** | 高 | ② 的输出 `HypothesisGroupResult` 从未被生产构造；③ 的入口正是它；③ 的「回传假设层」也无消费者 |
| 4 | **「已完成」的措辞误导** | 高 | ② 称「①-B 8 个 PR 已完成」、③ 称「② 14 节点 / 5 PR 已完成」 —— **代码写完了、有测试、plan 出口通了，但零生产调用者**。「完成」= 代码提交完成，≠ 功能可用 |
| 5 | **两个组级决策入口** | 中 | `DecideGroupFromRounds`(`evaluator_gate.go:221`) 与 `DecideGroup`(`group_decision.go:94`) 职责重叠，无文档区分 |
| 6 | ~~④ 节点数量口径不一致~~ | **已撤回** | **此条错误**。实测 `grep -c 'NodeCode = "' internal/experiment/orchestration.go` = **23**，与设计完全对齐。此前判 22 是统计方法被截断所致（2026-12-07 更正） |
| 7 | **疑似早期版重复文档** | 低 | 两份 Optimization、两份数据库、两份总体架构；`RSI 平台总体架构` 被 `总体技术架构` 取代 |

---

## 5. 处置建议

### 🗑️ 应废弃

| 对象 | 理由 |
|---|---|
| `experiment` 22 节点流水线 + `stage_handler` | N32 已判定；生产零调用 |
| **17 个无消费方的 plan 端点** | 违反 AGENTS.md「不许新增没有消费方的字段」；且注释自认目的是防链接器裁剪 |
| `phase-4-consensus.md` 中依赖 23 节点的验收条目 | 无法达成（`:310`、`:343`） |

⚠️ **删除时必须同步删 `_ =` 占位调用和 plan 出口**，否则删了实现还剩一堆说明性接口 —— 这是 AGENTS.md 记过的教训。

### 🟡 需接线或需销案（不能留着不管）

| 对象 | 处置 |
|---|---|
| ② 的 13 个节点 | 每条要么接真实调用点，要么在 backlog 明确销案「当前平台不具备该能力」 |
| ③ 的 10 个节点 | **尤其物化/指纹/身份/预筛/不可变存储 5 项** —— World A 无替代物，要么接线要么承认能力不存在 |
| `agent-first-llm-design` 的 3 处 LLM 环节 | 文档说要改的没改，改的是另一行 |
| F10 T05–T12、F7 T13–T22 | 按已定的任务清单继续 |

### ✅ 无需动作（但文档要改口）

③ 的 8 个已落地能力 —— **归属是 `optimizer`/`worker`，不是 controlplane 的 ③ 层**。现有 handoff 文档把功劳记在了错误的包上。

### 📌 需要你裁决的两件事

1. **`phase-4-consensus` 与 N32 谁优先？** 我建议 N32 优先（代码事实站在它一边：`RunPipeline` 生产零调用），consensus 里依赖 23 节点的条目应标注「已失效」而非保留。
2. **②③ 那 23 个「有实现无调用」的节点怎么办？** 接线成本高（要真做组级决策闭环），销案也要写清楚。**我建议先销案**：World A 的 6-9 步已经能产出优化结果，②③ 的精细控制在没有真实多组需求前不该投入。

---

## 6. 证据边界（诚实说明）

- 后端：codex 静态审查 + engineer 逐份 grep（每条"已落地"都给了**生产调用点**，不是只给定义）
- handoff：PM 逐节点比对，14 + 20 个节点全覆盖
- **未做**：运行时验证（未启动服务实测接口）、`n36` 的 worker→控制面 wire 格式逐字段核对、8 份 PRD 的 F-编号逐条比对
- 本清单与 `requirements-gap-analysis.md` 互补：那份按需求章节查「缺什么」，这份按文档查「做了什么、是否在跑」
