# FE0 组件库验收报告 —— GlowRing / TickDial / EvidencePanel / GlassPanel / DiffViewer

- 日期：2026-12-12
- 代码验收对象：`c9a41f4`（codex 四轮 `MERGE_REJECTED` 后修复；实现基线 `634e7a5`；批次基座 `0ad4f5f` = FE0-T 合并后的 main）
- 文档提交：本报告所在 commit 只改 `docs/`，不改 `web/`（以 `git diff c9a41f4..<head> -- web/` 为空为准）
- 设计文档：`docs/governance/fe0-components.md`；视觉权威：`docs/design/frontend/web-visual-baseline.md`；页面索引：`docs/design/pages/README.md`
- 环境：Node/esbuild（无新依赖）；`web/` 下 `npm test` / `npm run build`；Chrome for Testing 有头真机（Playwright）

## 0. 结项四问

### ① 后端是否开发完成？

⬜ **本任务无后端改动**。只新增/修改 `web/src`、`web/tests`、`web/package.json` 与设计/计划文档；Go 代码、HTTP API、Worker 协议、DB 均未变化。

### ② 前端是否开发完成？

✅ 完成：

- 五个组件：`web/src/components/{GlowRing,TickDial,EvidencePanel,GlassPanel,DiffViewer}.tsx`，纯逻辑 `meter.ts`（精确刻度取整、长读数字号）/ `lineDiff.ts`，`hooks/usePrefersReducedMotion.ts`。
- 陈列页：`/components`（治理菜单「前端组件陈列」），明确标注「组件陈列，不是业务数据」，可切换五组件 loading/empty/unknown/active 状态；有效输入下清空新版文本仍保留空串证据记录。
- 真实业务接线：
  - `TaskWorkspace`：回放 GlowRing（`visibleEvents.length / timeline.total`）、最终方案 `FinalPlanSummary`（EvidencePanel 采纳依据，空串保留、缺值才提示、缺失 ID 不崩溃）、源码 DiffViewer（`source_diff` 原文）、GlassPanel 容器；StageRings 受 reduced-motion/动画开关控制。
  - `WorkerPoolsPage`：可用/总 CPU 核数 TickDial（`resources.cpu_available/cpu_total`），缺数/非法/可用量超出总量显示未知，不点亮刻度。
- 组件测试 30 例，作为 `npm test` 第五组接入 `web/tests/run-all.mjs`。

原始回执（代码 `c9a41f4`，`git diff c9a41f4..HEAD -- web/` 为空）：

```text
cd web && npm test
→ RC=0
  [SUMMARY] RUN=39 PASS=39 FAIL=0   （coreHygieneVerdict）
  [SUMMARY] RUN=15 PASS=15 FAIL=0   （evolutionAdmission）
  node:test tests 4 / pass 4 / fail 0（taskObject）
  node:test tests 2 / pass 2 / fail 0（knowledgePrior）
  node:test tests 30 / pass 30 / fail 0（components）
  合计 90 例

cd web && npm run build
→ exit 0（tsc -b && vite build；ComponentsPage / GlowRing chunk 均生成）
```

**Chrome 有头真机**（真实后端，修复后复跑）：

```text
/components：
  title = 组件陈列，不是业务数据
  panels = [GLOWRING, TICKDIAL, GLASSPANEL, EVIDENCEPANEL, DIFFVIEWER]
  has_glow = true
  ring_value = 4
  evidence_rows = 1
  loading_text = 加载中…
  page_errors = []

/resources/workers：
  meters = 2 个，aria-valuenow/max = 4/4、1/1，label = 可用 CPU 快照

/optimization/tasks/task_eb76059e3848897522562946a6344292（COMPLETED）：
  GlowRing = 事件回放 43/43
  GlassPanel 容器 = 2
  EvidencePanel 条目 = 1（真实采纳依据 candidate_id + selection_reason）
  DiffViewer = 0：该候选为配置类，无 source_diff，组件按条件不渲染
  page_errors = []
```

产物：`/tmp/fe0c-components.png`、`/tmp/fe0c-task.png`、`/tmp/fe0c-chrome5.out`、`/tmp/fe0c-business5.out`。

### ③ 对外契约是否变了？

✅ **未变**。新增前端路由 `/components`；HTTP API/JSON 字段/状态码/错误文案均未变化；未新增依赖、未改 lock 文件。

### ④ 每条验收判据的结果

| # | 判据 | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | 五组件 loading/empty/unknown/正常态 | ✅ | 30 例组件测试 PASS（GlowRing 五态、TickDial 五态、EvidencePanel 缺失/空/0/false、GlassPanel 加载/空/不可用、DiffViewer 空/无差异/缺侧/过大） |
| 2 | 值域 clamp / 非法量程 / NaN | ✅ | `GlowRing 下界夹紧…`、`GlowRing 上界夹紧…`、`TickDial 下界夹紧…`、`TickDial 上界夹紧…`（四例独立，互不掩盖） |
| 3 | 流动只在真实推进 + active + running + 0<ratio<1 | ✅ | `GlowRing 只有真实运行段且显式 active 时才流动`；空环只呼吸，满环/零值/失败不流动 |
| 4 | TickDial 静态、不流动、按实际上下界点亮整段 | ✅ | `filledTicks…`（`0.9999999999999999→5`、`1→6`、`0.05/0.1→3/6`、`[1,1+EPSILON]→0/2`、`[-1e308,1e308]` 半量程→3、满量程→6）、`readMeter…比例 0/0.5/1`、`TickDial 长读数按长度缩小中心字号…`（`1.0000000000000002` → 12px）；Worker 资源栏用该行 `cpu_total/cpu_available` |
| 5 | EvidencePanel 保留原文/0/false，缺字段「—」 | ✅ | 组件字段用例 + 消费方渲染：`陈列页消费方渲染…`（after='' 保留空 dd）、`最终方案摘要渲染缺失 ID/空标题/纯空白理由而不崩溃`（空串理由、纯空白理由、缺 ID 均不崩溃） |
| 6 | DiffViewer 行级差异、行尾、空/缺侧/大差异降级 | ✅ | `DiffViewer` 系列用例；配对可还原两版输入 |
| 7 | reduced-motion 关闭流动/呼吸/扫光 | ✅ | 组件测试覆盖 `animate=false` 与 `prefers-reduced-motion`；CSS `@media` 关动画 |
| 8 | 真实消费方（非只在陈列页） | ✅ | 源码接线：TaskWorkspace（四组件条件渲染）+ WorkerPools（TickDial）；浏览器实测 `/resources/workers` 两个真实读数、`/optimization/tasks/task_eb76…` 事件环 43/43 与 1 条真实采纳依据；DiffViewer 在该配置类任务无 `source_diff` 故不渲染 |
| 9 | 不画假进度/不伪造证据 | ✅ | 空环不流动；缺数显示「—/未提供/读数未知」；极小正值显示 `<1%` 而非 `0%`；EvidencePanel 只渲染传入证据；TaskWorkspace 使用 `timeline`/`candidate` 真实字段 |
| 10 | 不新增依赖/色值/动效时长 | ✅ | 无 lock 变更；CSS 只用视觉基线 token；动效 1.4s/1.5s/2.8s/160ms |
| 11 | 既有前端测试与构建回归 | ✅ | `npm test` 90/90；`npm run build` exit 0；FE0-T 四组保持 |

## 1. 变异验证（独立 worktree `/tmp/fe0c-mut5`，detach `c9a41f4`）

基线 `npm run test:components` → `tests 30 / pass 30 / fail 0`。每次单点修改后运行同一入口，再恢复并移除 worktree。

| 变异 | 改动点 | 变红用例（TAP 失败用例数） |
|---|---|---|
| `MUT_clamp` | `readMeter` 去掉 clamp | `fail 4`：GlowRing 下界/上界、TickDial 下界/上界四个独立用例 |
| `MUT_flow_active` | 流动条件去掉显式 `active` | `fail 1`：`GlowRing 只有真实运行段且显式 active 时才流动` |
| `MUT_evidence_trim` | `field()` 退回 trim 判空 | `fail 4`：EvidencePanel 两例 + 陈列页消费方渲染 + 最终方案摘要渲染 |
| `MUT_evidence_output` | 输出退回 `item.output || '—'` | `fail 2`：EvidencePanel 字段用例 + 陈列页消费方渲染 |
| `MUT_ticks_float` | 精确取整退回浮点比值 | `fail 2`：`filledTicks…`（`6 !== 5`）、`TickDial 按原单位绝对边界…` |
| `MUT_ticks_boundary` | 退回浮点边界逐格校正 | `fail 2`：`filledTicks…`（`0.05 → 2 !== 3`）、`TickDial 按原单位绝对边界…` |
| `MUT_preview_empty` | 陈列页 helper 重回 `after === '' → []` | `fail 2`：陈列页 helper 用例 + 消费方渲染 |
| `MUT_adoption_heading` | 提示文案 `??` 退回 `||` | `fail 2`：采纳 helper 用例 + 最终方案摘要渲染（空串理由） |
| `MUT_adoption_evidence` | 记录存在性退回 truthiness | `fail 2`：采纳 helper 用例 + 最终方案摘要渲染（空串理由） |
| `MUT_meter_span` | `readMeter` 退回「`max-min` 必须有限」 | `fail 2`：`readMeter…比例`、`TickDial 按原单位绝对边界…` |
| `MUT_glow_tiny` | 去掉极小正值 `<1%` 分支 | `fail 1`：`GlowRing 非百分比模式…`（`5e-324` 显示 `0%`） |
| `MUT_title_missing_id` | 标题退回 `name || id!.slice(...)` | `fail 1`：最终方案摘要渲染（缺 ID 时抛错） |
| `MUT_showcase_jsx` | 陈列页 JSX 重回 `after === '' ? []` | `fail 1`：陈列页消费方渲染 |
| `MUT_final_heading_jsx` | 摘要 JSX 退回 `heading || '采纳依据未提供'` | `fail 1`：最终方案摘要渲染（空串理由） |
| `MUT_center_font` | `centerFontSize` 恒返回 36 | `fail 1`：`TickDial 长读数按长度缩小中心字号…` |

结论：值域上下界、主动推进信号、缺失判定（空白/空串/消费方 JSX）、刻度精确取整（中间边界、端点、跨度溢出）、极小正读数、长读数排版、缺失 ID 降级均有独立承重断言；变异体可编译，基线 30/30 绿。

> **计数口径**：一律记录 TAP 的「失败用例数」，并拆分独立用例，避免首个断言失败掩盖其余断言。

## 2. codex 审阅整改（四轮）

### 第一轮（对 `18413d7`，3 条）

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | TickDial `value=0.9999999999999999` 在 `[-5,5]`/10 格多亮一格 | 首版绝对边界校正；补 `→5 格`、`1→6 格` | 当轮变异 |
| 2 | 报告「5 个失败断言」与 `fail 2` 不符 | 改按 TAP 失败用例数；拆独立上下界用例 | `/tmp/fe0c2-MUT_clamp.log` |
| 3 | 计划看板与任务行状态矛盾 | 两处同步回退 🟡 | `global-development-plan.md` |

### 第二轮（对 `3309eb8`，3 条）

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | 绝对边界公式自身有浮点误差（`0.05/0.1` 2/6、满量程 5/6、窄区间最小值多亮） | dyadic 整数对齐 + 精确有理数除法取整；端点由精确算术给出 | `MUT_ticks_float`、`MUT_ticks_boundary` |
| 2 | EvidencePanel 把空串输出、纯空白命令误判为缺失 | 仅 `null/undefined` 显示「—」，空串/纯空白原样保留 | `MUT_evidence_trim`、`MUT_evidence_output` |
| 3 | 文档错数与覆盖范围误报 | 84 例、6 项变异、按证据类型分栏、回执归属代码 commit | 本报告 §0、§1 |

### 第三轮（对 `7746be8`，3 条）

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | 两个消费方仍丢空串：陈列页 `after === '' → []`；任务页 `selection_reason ||` 判存在性 | 抽出 `previewEvidence` / `adoptionEvidence`；空串保留记录与空 dd | `MUT_preview_empty`、`MUT_adoption_heading`、`MUT_adoption_evidence` |
| 2 | `readMeter` 因 `max-min` 溢出把 `[-1e308,1e308]` 判未知；`Number.MIN_VALUE` 下溢显示 `0%` | 端点有限且有序即合法，跨度溢出折半算比例；极小正值显示 `<1%` | `MUT_meter_span`、`MUT_glow_tiny` |
| 3 | 设计正文仍指定旧的浮点边界算法 | 同步为 dyadic 整数对齐 + 精确有理数除法取整 | `fe0-components.md` 状态表 |

### 第四轮（对 `b288659`，3 条）

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | 最终方案卡在 `candidate_name` 与 `candidate_id` 同时缺失时对 ID 调 `slice` 崩溃 | 抽出 `FinalPlanSummary`/`candidateTitle`：名称缺失才退回截断 ID，两者皆缺显示「—」；缺失 ID + 空名称渲染用例 | `MUT_title_missing_id` 使渲染用例 fail 1 |
| 2 | 消费方用例只断言 helper，守不住 JSX 接线 | 抽出 `ShowcaseEvidence` 与 `FinalPlanSummary` 的**真实渲染**用例（空串/纯空白/缺 ID），并做 JSX 级变异 | `MUT_showcase_jsx`、`MUT_final_heading_jsx`、`MUT_adoption_heading/evidence` 均变红 |
| 3 | TickDial 长读数（`1.0000000000000002`）在 160 宽表盘溢出 | `centerFontSize` 按长度缩小中心字号（18 字符 → 12px），补长读数渲染用例 | `MUT_center_font` fail 1 |
| — | NON_BLOCKING：宽量程比例无直接断言 | 补 `readMeter` 下界/中点/上界比例 0/0.5/1 用例 | `MUT_meter_span` 同时命中断言 |

## 3. 设计决策与遗留

- **组件位置**：直接放 `web/src/components/`，与现有 `StageRings`/`EvolutionRing`/`StatusTag` 同层，避免再造目录层级。
- **接口扩展**：在计划字段基础上增加 `unavailable`、`loading`、`active`、`patch` 等缺数/不可用/显式推进/原始 patch 输入；逐项写入设计文档。
- **消费矩阵**：本期真实接入 `/optimization/tasks/:id`（四组件）与 `/resources/workers`（TickDial）；`/contracts`、`/explore`、`/baselines`、`/reviews`、`/candidates`、`/programs`、`/environments`、`/agents`、`/profiles` 的必用格留给 A2/A4/A7/B6/C2/E0/E1/E2，不在本期伪造页面。
- **陈列页**：`/components` 是开发/验收工具，明确标注「不是业务数据」；不计入业务页面消费。
- **遗留**：A 阶段页面、3D/星图改造、后端数据生产不在本期；仓库仍无 CI，`npm test` 为人工执行入口。

## 4. 结论

- **组件渲染与边界**：30 例组件测试 + 15 项变异（基线 30/30）。
- **真实业务接线**：源码接线 + Chrome 实测 `/resources/workers`（2 个真实读数）与 `/optimization/tasks/task_eb76…`（事件环 43/43、1 条真实采纳依据）；该配置类候选无 `source_diff`，DiffViewer 按条件不渲染。
- **浏览器**：`/components`、`/resources/workers`、任务详情三页均无页面错误。
- **契约**：无 HTTP/JSON/状态码/错误文案变化；无新依赖与 lock 变更。

codex 四轮阻塞已修复并复验。**FE0 组件库 🟡 待重审（本地验收通过）**。

## 5. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/fe0c-npm-test5.log` | 修复后 `npm test` 五组（39/15/4/2/30 = 90） |
| `/tmp/fe0c-build5.log` | 修复后前端构建 |
| `/tmp/fe0c-chrome5.out`、`/tmp/fe0c-components.png` | Chrome 陈列页 |
| `/tmp/fe0c-business5.out`、`/tmp/fe0c-task.png` | Chrome Worker 池 + 任务工作台 |
| `/tmp/fe0c5-base.log`、`/tmp/fe0c5-MUT_*.log` | 组件基线 30/30 与 15 项变异 |
