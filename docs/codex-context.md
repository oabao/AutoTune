# RSI 平台 · 给 codex 的上下文包

> 用途：让 codex 在**不改仓库文件**的前提下，获得完整的项目上下文，成为可承担「设计 / 实现 / 审查」的长期助手。
> 用法：`codex exec` 时把本文作为前置说明，再附具体任务。
> 维护：项目结构或定位变化时同步更新。

---

## 一、平台定位（不得妥协的根）

**RSI = 通用程序自进化平台**（需求文档 `docs/RSI程序自动接入与契约驱动自进化需求文档.md` V2.0 为基准尺子）

### 一句话

业务提供程序、环境、真实外部依赖和硬约束；本地 Coding Agent 探索真实源码和工程资产；模型生成接入方案、测试方案和契约草案；平台实际执行并展示证据；人确认并冻结契约；多个模型和任务复用同一契约；模型提出优化候选；平台按冻结契约确定性执行；Evaluator 判断正确性、有效吞吐、资源、依赖稳定性和性能；系统接受、回滚、审计和沉淀。

### 支持范围（**必须通用，不得收窄**）

- 任意程序接入（不绑定语言 / 框架 / 技术栈）
- 优化维度：程序**配置**、**算法**、**架构**，乃至**语言和协议**
- **具体技术（Pulsar / StarRocks / Docker / Go / K8s / ClickHouse / NATS）不得写进 Core 设计** —— 只能作为 Adapter、Domain 示例或部署 profile

### 责任边界

| 角色 | 职责 |
|---|---|
| 本地 Agent Runtime | 读/搜/改代码与配置、调模型、执行构建/测试/部署/Benchmark |
| 模型 | 分析、推理、生成测试/契约/候选修改 |
| RSI 平台 | 编排、权限、资源限制、契约冻结、正确性门禁、统计评价、回滚、审计 |

**模型和 Agent 可以探索、生成、提出修改；人负责确认和解冻；冻结契约约束实验；平台负责确定性执行和独立验证。**

### 15 条不可违反原则（摘要）

1. 已有测试/CI/Dockerfile/部署脚本是**可选输入**，不要求业务给全集
2. 模型必须根据真实源码、配置、文档、脚本、运行结果补充缺失能力
3. 模型生成的补充内容必须**实际执行并展示证据**
4. 补充内容必须**人工确认**后才成为正式契约
5. 契约按「程序 + 环境 + 源码版本 + 外部依赖环境」独立管理
6. 冻结契约可被**多模型、多 Agent、多策略、多任务复用**
7. 更换模型或重复优化**不得自动重新生成契约**
8. 冻结后，模型/Agent/任务/Meta-Optimizer **不得修改或解冻契约**
9. **解冻只能由有权限的人手动点击并填写原因**
10. **解冻后必须创建新契约版本，不得覆盖历史**
11. 冻结后优化流程必须**确定性执行**，模型只能提候选和假设
12. 所有发现、命令、输入、输出、日志、Diff、指标、产物、判断必须**可见、可验证、可审计**
13. 外部依赖默认是**真实服务**，不用 Mock 作最终优化依据
14. 外部依赖资源由用户保证，RSI 负责**容量前置检查和稳定性监控**
15. 正式优化前必须**摸清依赖性能能力和稳定工作区间**

---

## 二、代码库事实

### 规模

| 项 | 数量 |
|---|---|
| Go 文件 | 788 |
| Go 代码行 | 206,899 |
| 前端 TS/TSX | 50 |
| 文档 | 103 份 md |

### 技术栈（实际，非设计）

Go + PostgreSQL + GORM + Gin + React + TypeScript + antd + echarts + three.js
**单体两个二进制**：`cmd/rsi-web`（控制面 + 前端托管）、`cmd/rsi-worker`（Worker）

### 26 个包

```
adapter        codeindex      global         optimizer      secret         worker
agent          codingagent    knowledge      production     statemachine
artifact       controlplane   llm            rbac           store
auth           experiment     meta           replay         timeparse
benchmark      gateway        model          sandbox        warmup
```

规模排序（按代码量级）：`controlplane` > `adapter` > `optimizer` > `agent` > `benchmark` > `worker`

### 前端页面（27 个）

```
overview/     OverviewPage（3D 进化星图）
projects/     ProjectsPage / ProgramPage / ProgramFormDrawer
optimization/ TasksPage / TaskWorkspace（发光圆环）/ CandidatesPage / ExperimentsPage / ResultsPage
knowledge/    HistoryPage / IssuesPage / MetaStrategiesPage / PatternsPage
governance/   ApprovalsPage / AuditLogsPage / PluginRegistryPage
resources/    WorkerPoolsPage / QuotasPage / ArtifactStoragePage
admin/        ModelProfilesPage / OrganizationsPage / UsersPage / RolesPage / IntegrationsPage / SettingsPage
```

**需求 §12 要求 10 个页面，实际 4 个**。缺：环境管理、Agent 管理、探索页、测试审核页、契约页、基线页。

---

## 三、当前真实执行架构（**这是最容易搞错的地方**）

### 生产执行三层职责（ADR-001 确立）

| 层 | 承担者 | 职责 |
|---|---|---|
| **生产编排入口** | `controlplane.Runner` | 创建并驱动一次优化任务；决定阶段顺序 |
| **候选搜索 / Agent 执行** | `optimizer.Engine` + `agent.Runner`（由 Runner 驱动） | LLM 分析、假设、候选生成、评价回灌 |
| **实际程序执行** | `Worker` / `Sandbox` / `Adapter` | 物化、构建、部署、负载、采集、回滚 |

### 「两个平行世界」——必须知道

| | **World A（真跑）** | **World B（设计齐全，零生产调用）** |
|---|---|---|
| 执行体 | `Runner` → `optimizer.Engine.Run` + `agent/agent.go` | `controlplane` 的 `evolution_run` / `hypothesis_*` / `candidate_*` + `experiment` 22 节点 |
| 生产调用者 | `cmd/rsi-web` → `NewRunner` | **零** |
| 前端出口 | 总览、任务页真实数据 | 20 个 `*-plan` 端点，**只有 3 个有前端消费** |

**作者自己写在 `controlplane/evolution_run.go:833-836`**：

> 「让 Pause / Resume / Freeze / Unfreeze 成为生产可达代码 —— 否则 Go 链接器会把它们整段裁掉。」

即：那些接口存在的目的是**防链接器裁剪**，不是有消费者。

### 23 节点的定位（ADR-001）

- **不是**「未接线的第二执行路径」，而是**一层没有驱动器的判定规格**
- `RunPipeline`：总引用 64（测试 53 + 定义与注释 11），**生产调用点 = 0**
- `nodeRunWorkload`（`stage_nodes_sampling.go:41-56`）：只做两次校验就 `return NodePassed`，**不跑负载**
- **结论**：节点词表、判定规则、失败分类、回滚核验要求、审计投影**仍然有效**；不再作为生产执行路径；**不要求当前阶段把 23 节点全部落库**

### ②③ 层的实现状态（34 节点）

| 层 | ✅ 已接线 | 🟡 已实现无调用者 | ❌ 未实现 |
|---|---|---|---|
| ② 策略/假设 14 节点 | **0** | 13 | 1（节点 3 生成假设） |
| ③ 候选管理 20 节点 | 8（1/6/9/10/11/12/15/16） | 10 | 2（17 偏好排序、18 推荐决策） |

**③ 里 5 项 World A 无替代物**：物化 / 指纹 / 身份 / 预筛 / 不可变存储。它们承载只有它能回答的准确性问题。

---

## 四、文档库结构（103 份，已重组）

```
docs/
├── README.md                      权威索引（优先级：代码事实 > ADR > design > prd > archive）
├── RSI...需求文档.md               基准尺子（V2.0）
├── verify-accepted-evidence.md
├── architecture/                  architecture-baseline / design-principles / five-plane-architecture
├── design/                        26 份权威设计
│   ├── evolution-core-flow-design.md      四层嵌套流程（73 处代码引用它）
│   ├── optimization/                      ②③ 层规格（strategy-hypothesis-layer / candidate-management-layer）
│   ├── frontend/web-visual-baseline.md    前端视觉基线
│   ├── 五平面详设 10 份（Optimization / 核心数据模型 / Benchmark / ControlPlane / ExperimentPlane /
│   │                     Knowledge / LanguageAdapterSDK / RSICore / 生产部署 / 多程序协同通用版）
│   └── 专项 10 份（plugin-registry×3 / container-serve / cpp-java-ast / frontend-login /
│                   persist-knowledge / serve-eval / shadow-replay / worker-distributed / agent-first-llm /
│                   p4-f10-f7-design / worker-job-lifecycle）
├── prd/                           9 份
├── decisions/                     6 份 ADR（n32 / n36 / n45 / n45c / n45d / adr-001）
├── gap-analysis/                  4 份（需求差距 / 文档落地 / F10 必要性 / §12 页面就绪度）
├── development/                   4 份（conventions / branch-pr / phase-4-backlog / p4-f10-f7-tasks）
├── handoff/                       3 份原始 transcript（恢复 evolution-core-flow 的唯一来源）
├── assets/                        demo html + ui 设计稿
└── archive/                       superseded / examples / handoff / acceptance / development
```

### 归档规则（重要）

- **archive/ 下的内容只能追溯，不能驱动开发**
- archive 内引用**不保证可解析**（历史快照，改写等于篡改记录）
- 要重新采用 archive 内容，**必须先在 `decisions/` 建新 ADR**

---

## 五、前端视觉语言（用户明确要求：只能比现在酷炫）

### 视觉基准（用户认可）

| 组件 | 手法 |
|---|---|
| `EvolutionStarMap.tsx`（1413 行） | 3D 星球 + 平台指标环 + 实时事件流 + 任务进度条 |
| `EvolutionRing.tsx`（658 行） | 发光圆环 + 流动光效 + 节点沿环分布 + 右侧气泡 + 播放条 |
| `PlanetSphereGL.tsx`（1484 行） | 3D 星球（必须经 `PlanetSphereAuto` 调用，永不全白屏） |

### 设计 token 权威源：`web/src/theme.ts`

- `rsiTheme`（antd 全局主题）
- `chartColors`（10 色）
- `statusColorMap`（40+ 状态→色）

**新页面不许发明色值。**

### 核心手法（照抄）

```
发光滤镜：  <filter> + feGaussianBlur stdDeviation="3.2" + feMerge
             filter 区域必须 -80%/260%（不放大发光会被裁）
流动光效：  stroke-dashoffset 关键帧，1.4s linear infinite
玻璃面板：  rgba(13,20,34,.72) + 1px #1a2540 + radius 12 + backdrop-filter blur(6px)
气泡特征：  borderLeft: 3px solid 语义色 + 0 10px 26px rgba(2,8,20,.55)
```

### 配色语义（锁死）

| 色 | 含义 |
|---|---|
| `#22d3ee` 青 | 活跃 / 仅定义 |
| `#3b82f6` 蓝 | 运行中 |
| `#22c55e` 绿 | 完成 / 已接线 |
| `#f59e0b` 橙 | 未接线 / 待审批 |
| `#ef4444` 红 | 失败 / 脏 |
| `#a78bfa` 紫 | 分析 / 规划 / AI |
| teal | 评价 / 迭代 |

**粉只用于多任务区分色，不作语义色。**

### 动效只有 5 个时长（不许自创）

`1.4s` 流动 / `2.8s` 扫光 / `1.5s` 呼吸 / `160ms` hover / `.2s` 气泡

### 两条硬规则

1. **流动光效 = 正在推进，不得当装饰**。空环 / 无数据**不画流动**，用缓慢呼吸脉冲
2. **3D 必须走 `PlanetSphereAuto`**（懒加载 + Canvas 兜底 + 错误回落），页面不许直接 import `PlanetSphereGL`

---

## 六、UI 最终目标：展示 RSI 自进化全过程

**这是设计的约束条件，不是事后补充。** 设计任何环节时都要考虑「它在 UI 上怎么被展示」。

### 两个层面的进化必须都能展示

#### A. 被调优程序的进化（单任务视角）

```
① 接入 24 节点 → ② 假设层 14 节点 → ③ 候选层 20 节点 → ④ 实验执行
                                                    ↑                  ↓
                                                    └──── 结果回灌 ─────┘
```

- 每层环心是「第 N 组 / 第 M 轮 / 第 K 次重试」
- 现有 `EvolutionRing` 展示的是一个任务内 10 个执行阶段（CREATED → ... → COMPLETED）
- **缺**：假设组 / 候选轮 / 实验重试 这三层的嵌套可视化

#### B. 平台自身的进化（Meta 层）

- `internal/meta/`：`llm_optimizer.go` / `meta.go` / `strategy.go`
- 已有 `GET /meta/strategies` / `POST /meta/strategies/:id/promote` / `/meta/iterations` / `/meta/optimize`
- 已有页面 `knowledge/MetaStrategiesPage.tsx`
- **Meta-Optimizer 优化的是 RSI 自己**：Hypothesis 生成方法、Agent Prompt、候选排序算法、参数搜索策略、实验预算分配、源码优化模板、语言分析流程

**设计要求**：新增任何环节（如契约生命周期、参数 Renderer、BaselineJob、测试审核）时，必须同时说明「它在 UI 上以什么形态呈现、属于 A 还是 B、用什么视觉手法」。

---

## 七、工程规则（AGENTS.md 硬约束）

1. **先读设计再开发**，不得脱离设计自改架构
2. **先检查仓库再建代码**，不得重复创建模块，不得删已有功能
3. **必须真正实现**：不许只生成接口 / 空方法 / Mock / TODO；不得用固定数据模拟真实功能
4. **测试优先**：每功能必须有测试；测试失败必须修复，不能跳过
5. **诚实报告**：未完成 / 测试失败 / 依赖缺失就如实报 BLOCKED，不得标 ACCEPTED
6. **不允许新增没有消费方的字段 / 常量**：
   - 每加一个协议字段，同一段文字里必须写出它的**消费点**；写不出就不许加
   - 不许定义**没有生产者的枚举值 / 分支**（那会变成不可达 case 与「永远零值」字段）
   - 反例：`FailureFacts.Warnings`（放错类别）、`FailureStageDispatch`（无生产者常量）、`Facts.InsufficientWindows`（有生产者无消费者）
7. **不许留指向已撤回 / 不存在设计的指针**
   - 代码注释、commit message、PR 描述里的悬空指针同样禁止
   - 已进历史的**不要改写历史**（rebase / amend 已合并 commit），在当前可见处更正
8. **模块边界**：RSI Core 不依赖 Pulsar / StarRocks 具体实现，领域差异走 Adapter / Manifest / Domain Knowledge
9. **一特性一 PR**；PR 合并后拉最新 main 再开新分支

---

## 八、已知的重大缺口（避免重复投入）

### 需求 §12：10 个页面只做 4 个

| 页面 | 后端就绪度 |
|---|---|
| 契约页（含解冻） | 🟡 部分（有 build-spec，无 CRUD/冻结/解冻） |
| 探索页 | 🟡 部分（有 `discovery-report`） |
| 环境管理 / Agent 管理 / 测试审核 / 基线 | ❌ 零端点或状态机未实现 |

### 六项需求点名能力，设计 + 代码都空白

| 能力 | 需求位置 | 现状 |
|---|---|---|
| 参数 Renderer | §3.4 / §6 | 类型零命中 |
| AgentPlan（结构化计划） | §5 | 零命中，`Runner` 不是 Plan |
| BaselineJob | §8 | 零命中 |
| 契约解冻 | 原则 9/10 | 零实现（只有 `BudgetPool.Unfreeze`） |
| 契约冻结态 `FROZEN` / `UNFROZEN` / `REGENERATING` | §11 | 零命中（现有是 `PENDING/APPROVED/REJECTED` 审批态） |
| 测试四态机 `MODEL_PROPOSED` → ... → `APPROVED` | §7 | 零命中 |

### F10 隔离解除

- **`Claim → isQuarantined` 在生产路径真实生效**（`worker_handler.go:151`、`worker/agent.go:82`）
- 但 `isQuarantined` 调的是无时间下界、无 released 过滤的查询 ⇒ **一旦隔离永久无法解除**
- T01–T04 已提交；T05–T10 未做；T03 的三个 released 列**当前无生产者无消费者**（已构成 AGENTS.md 违规）
- **F7（artifact manifest）建议不做**：`ArtifactManifest` 全仓零读取方

---

## 九、给 codex 的工作方式约定

1. **只看代码事实，不猜**。给结论必须带 `文件:行号`
2. **区分「有定义」与「生产在用」** —— 本项目最典型的陷阱是 World B
3. **面向通用平台定位判断**，不要因为「代码现在这样」就接受现状
4. **设计时同时给 UI 展示方案**（第六节要求）
5. **不要写「建议考虑」「可视情况」** —— 给确定结论
6. 如果发现我的假设有错，**直接指出并给反证**，不要迎合
