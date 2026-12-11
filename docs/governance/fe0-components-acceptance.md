# FE0 组件库验收报告 —— GlowRing / TickDial / EvidencePanel / GlassPanel / DiffViewer

- 日期：2026-12-12
- 代码验收对象：`17a0c35`（codex 三轮 `MERGE_REJECTED` 后修复；实现基线 `634e7a5`；批次基座 `0ad4f5f` = FE0-T 合并后的 main）
- 文档提交：本报告所在 commit 只改 `docs/`，不改 `web/`（以 `git diff 17a0c35..<head> -- web/` 为空为准）
- 设计文档：`docs/governance/fe0-components.md`；视觉权威：`docs/design/frontend/web-visual-baseline.md`；页面索引：`docs/design/pages/README.md`
- 环境：Node/esbuild（无新依赖）；`web/` 下 `npm test` / `npm run build`；Chrome for Testing 有头真机（Playwright）

## 0. 结项四问

### ① 后端是否开发完成？

⬜ **本任务无后端改动**。只新增/修改 `web/src`、`web/tests`、`web/package.json` 与设计/计划文档；Go 代码、HTTP API、Worker 协议、DB 均未变化。

### ② 前端是否开发完成？

✅ 完成：

- 五个组件：`web/src/components/{GlowRing,TickDial,EvidencePanel,GlassPanel,DiffViewer}.tsx`，纯逻辑 `meter.ts`（精确刻度取整）/ `lineDiff.ts`，`hooks/usePrefersReducedMotion.ts`。
- 陈列页：`/components`（治理菜单「前端组件陈列」），明确标注「组件陈列，不是业务数据」，可切换五组件 loading/empty/unknown/active 状态；有效输入下清空新版文本仍保留空串证据记录。
- 真实业务接线：
  - `TaskWorkspace`：回放 GlowRing（`visibleEvents.length / timeline.total`）、采纳依据 EvidencePanel（`candidate_id` + `selection_reason`，空串保留、缺值才显示提示）、源码 DiffViewer（`source_diff` 原文）、GlassPanel 容器；StageRings 受 reduced-motion/动画开关控制。
  - `WorkerPoolsPage`：可用/总 CPU 核数 TickDial（`resources.cpu_available/cpu_total`），缺数/非法/可用量超出总量显示未知，不点亮刻度。
- 组件测试 26 例，作为 `npm test` 第五组接入 `web/tests/run-all.mjs`。

原始回执（代码 `17a0c35`，`git diff 17a0c35..HEAD -- web/` 为空）：

```text
cd web && npm test
→ RC=0
  [SUMMARY] RUN=39 PASS=39 FAIL=0   （coreHygieneVerdict）
  [SUMMARY] RUN=15 PASS=15 FAIL=0   （evolutionAdmission）
  node:test tests 4 / pass 4 / fail 0（taskObject）
  node:test tests 2 / pass 2 / fail 0（knowledgePrior）
  node:test tests 26 / pass 26 / fail 0（components）
  合计 86 例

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

产物：`/tmp/fe0c-components.png`、`/tmp/fe0c-task.png`、`/tmp/fe0c-chrome4.out`、`/tmp/fe0c-business4.out`。

### ③ 对外契约是否变了？

✅ **未变**。新增前端路由 `/components`；HTTP API/JSON 字段/状态码/错误文案均未变化；未新增依赖、未改 lock 文件。

### ④ 每条验收判据的结果

| # | 判据 | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | 五组件 loading/empty/unknown/正常态 | ✅ | 26 例组件测试 PASS（GlowRing 五态、TickDial 五态、EvidencePanel 缺失/空/0/false、GlassPanel 加载/空/不可用、DiffViewer 空/无差异/缺侧/过大） |
| 2 | 值域 clamp / 非法量程 / NaN | ✅ | `GlowRing 下界夹紧…`、`GlowRing 上界夹紧…`、`TickDial 下界夹紧…`、`TickDial 上界夹紧…`（四例独立，互不掩盖） |
| 3 | 流动只在真实推进 + active + running + 0<ratio<1 | ✅ | `GlowRing 只有真实运行段且显式 active 时才流动`；空环只呼吸，满环/零值/失败不流动 |
| 4 | TickDial 静态、不流动、按实际上下界点亮整段 | ✅ | `filledTicks 在精确有理数上取整…`（`0.9999999999999999→5`、`1→6`、`0.05/0.1→3/6`、`[1,1+EPSILON]→0/2`、`[-1e308,1e308]` 半量程→3、满量程→6）；`TickDial 按原单位绝对边界点亮整段…`；Worker 资源栏用该行 `cpu_total/cpu_available`，缺数/非法不点亮 |
| 5 | EvidencePanel 保留原文/0/false，缺字段「—」 | ✅ | `EvidencePanel 保留原字段…`、`EvidencePanel 只有 null/undefined 算缺失…`；消费方 `陈列页空串原文保留证据记录…`、`采纳依据空串保留条目…` |
| 6 | DiffViewer 行级差异、行尾、空/缺侧/大差异降级 | ✅ | `DiffViewer` 系列用例；配对可还原两版输入 |
| 7 | reduced-motion 关闭流动/呼吸/扫光 | ✅ | 组件测试覆盖 `animate=false` 与 `prefers-reduced-motion`；CSS `@media` 关动画 |
| 8 | 真实消费方（非只在陈列页） | ✅ | 源码接线：TaskWorkspace（四组件条件渲染）+ WorkerPools（TickDial）；浏览器实测 `/resources/workers` 两个真实读数、`/optimization/tasks/task_eb76…` 事件环 43/43 与 1 条真实采纳依据；DiffViewer 在该配置类任务无 `source_diff` 故不渲染 |
| 9 | 不画假进度/不伪造证据 | ✅ | 空环不流动；缺数显示「—/未提供/读数未知」；极小正值显示 `<1%` 而非 `0%`；EvidencePanel 只渲染传入证据；TaskWorkspace 使用 `timeline`/`candidate` 真实字段 |
| 10 | 不新增依赖/色值/动效时长 | ✅ | 无 lock 变更；CSS 只用视觉基线 token；动效 1.4s/1.5s/2.8s/160ms |
| 11 | 既有前端测试与构建回归 | ✅ | `npm test` 86/86；`npm run build` exit 0；FE0-T 四组保持 |

## 1. 变异验证（独立 worktree `/tmp/fe0c-mut4`，detach `17a0c35`）

基线 `npm run test:components` → `tests 26 / pass 26 / fail 0`。每次单点修改后运行同一入口，再恢复并移除 worktree。

| 变异 | 改动点 | 变红用例（TAP 失败用例数） |
|---|---|---|
| `MUT_clamp` | `readMeter` 去掉 clamp | `fail 4`：GlowRing 下界/上界、TickDial 下界/上界四个独立用例 |
| `MUT_flow_active` | 流动条件去掉显式 `active` | `fail 1`：`GlowRing 只有真实运行段且显式 active 时才流动` |
| `MUT_evidence_trim` | `field()` 退回 trim 判空 | `fail 2`：`EvidencePanel 保留原字段…`、`EvidencePanel 只有 null/undefined 算缺失…` |
| `MUT_evidence_output` | 输出退回 `item.output || '—'` | `fail 1`：`EvidencePanel 只有 null/undefined 算缺失…` |
| `MUT_ticks_float` | 精确取整退回 `floor((value-min)/(max-min)*ticks)` | `fail 2`：`filledTicks…`（`6 !== 5`）、`TickDial 按原单位绝对边界…` |
| `MUT_ticks_boundary` | 退回浮点边界逐格校正 | `fail 2`：`filledTicks…`（`0.05 → 2 !== 3`）、`TickDial 按原单位绝对边界…` |
| `MUT_preview_empty` | 陈列页重回 `after === '' → []` | `fail 1`：`陈列页空串原文保留证据记录…` |
| `MUT_adoption_heading` | 提示文案 `??` 退回 `||` | `fail 1`：`采纳依据空串保留条目…` |
| `MUT_adoption_evidence` | 记录存在性退回 truthiness | `fail 1`：`采纳依据空串保留条目…` |
| `MUT_meter_span` | `readMeter` 退回「`max-min` 必须有限」 | `fail 1`：`TickDial 按原单位绝对边界…`（极端端点被判未知） |
| `MUT_glow_tiny` | 去掉极小正值 `<1%` 分支 | `fail 1`：`GlowRing 非百分比模式…`（`5e-324` 显示 `0%`） |

结论：值域上下界、主动推进信号、缺失判定（空白/空串/消费方）、刻度精确取整（中间边界、端点、跨度溢出）、极小正读数均有独立承重断言；变异体可编译，基线 26/26 绿。

> **计数口径**：一律记录 TAP 的「失败用例数」，并拆分独立用例，避免首个断言失败掩盖其余断言。

## 2. codex 审阅整改（三轮）

### 第一轮（对 `18413d7`，3 条）

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | TickDial `value=0.9999999999999999` 在 `[-5,5]`/10 格多亮一格 | 首版绝对边界校正；补 `→5 格`、`1→6 格` | `MUT_tick_down`/`MUT_tick_up`（当轮） |
| 2 | 报告「5 个失败断言」与 `fail 2` 不符 | 改按 TAP 失败用例数；拆独立上下界用例 | `/tmp/fe0c2-MUT_clamp.log` |
| 3 | 计划看板与任务行状态矛盾 | 两处同步回退 🟡 | `global-development-plan.md` |

### 第二轮（对 `3309eb8`，3 条）

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | 绝对边界公式自身有浮点误差（`0.05/0.1` 2/6、满量程 5/6、窄区间最小值多亮） | dyadic 整数对齐 + 精确有理数除法取整；端点由精确算术给出 | `MUT_ticks_float`、`MUT_ticks_boundary` |
| 2 | EvidencePanel 把空串输出、纯空白命令误判为缺失 | 仅 `null/undefined` 显示「—」，空串/纯空白原样保留 | `MUT_evidence_trim` fail 2、`MUT_evidence_output` fail 1 |
| 3 | 文档错数与覆盖范围误报 | 当轮改为 84 例、6 项变异；第三轮再扩到 86 例、11 项变异；按证据类型分栏、回执归属代码 commit | 本报告 §0、§1 |

### 第三轮（对 `7746be8`，3 条）

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | 两个消费方仍丢空串：陈列页 `after === '' → []`；任务页 `selection_reason ||` 判存在性 | 抽出 `previewEvidence` / `adoptionEvidence`：场景决定记录存在；任务页 `!= null` + `??`；空串保留记录与空 dd | 两条消费方用例；`MUT_preview_empty`、`MUT_adoption_heading`、`MUT_adoption_evidence` 各 fail 1 |
| 2 | `readMeter` 因 `max-min` 溢出把 `[-1e308,1e308]` 判未知；`Number.MIN_VALUE` 下溢显示 `0%` | 端点有限且有序即合法，跨度溢出时折半算比例；极小正值显示 `<1%`，真零仍 `0%` | `MUT_meter_span`、`MUT_glow_tiny` 各 fail 1；极端端点/5e-324 用例 |
| 3 | 设计正文仍指定旧的浮点边界算法 | 同步为 dyadic 整数对齐 + 精确有理数除法取整，并写明端点与跨度规则 | `fe0-components.md` 状态表 |

## 3. 设计决策与遗留

- **组件位置**：直接放 `web/src/components/`，与现有 `StageRings`/`EvolutionRing`/`StatusTag` 同层，避免再造目录层级。
- **接口扩展**：在计划字段基础上增加 `unavailable`、`loading`、`active`、`patch` 等缺数/不可用/显式推进/原始 patch 输入；逐项写入设计文档。
- **消费矩阵**：本期真实接入 `/optimization/tasks/:id`（四组件）与 `/resources/workers`（TickDial）；`/contracts`、`/explore`、`/baselines`、`/reviews`、`/candidates`、`/programs`、`/environments`、`/agents`、`/profiles` 的必用格留给 A2/A4/A7/B6/C2/E0/E1/E2，不在本期伪造页面。
- **陈列页**：`/components` 是开发/验收工具，明确标注「不是业务数据」；不计入业务页面消费。
- **遗留**：A 阶段页面、3D/星图改造、后端数据生产不在本期；仓库仍无 CI，`npm test` 为人工执行入口。

## 4. 结论

- **组件渲染与边界**：26 例组件测试 + 11 项变异（基线 26/26）。
- **真实业务接线**：源码接线 + Chrome 实测 `/resources/workers`（2 个真实读数）与 `/optimization/tasks/task_eb76…`（事件环 43/43、1 条真实采纳依据）；该配置类候选无 `source_diff`，DiffViewer 按条件不渲染。
- **浏览器**：`/components`、`/resources/workers`、任务详情三页均无页面错误。
- **契约**：无 HTTP/JSON/状态码/错误文案变化；无新依赖与 lock 变更。

codex 三轮阻塞已修复并复验。**FE0 组件库 🟡 待重审（本地验收通过）**。

## 5. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/fe0c-npm-test4.log` | 修复后 `npm test` 五组（39/15/4/2/26 = 86） |
| `/tmp/fe0c-build4.log` | 修复后前端构建 |
| `/tmp/fe0c-chrome4.out`、`/tmp/fe0c-components.png` | Chrome 陈列页 |
| `/tmp/fe0c-business4.out`、`/tmp/fe0c-task.png` | Chrome Worker 池 + 任务工作台 |
| `/tmp/fe0c4-base.log`、`/tmp/fe0c4-MUT_*.log` | 组件基线 26/26 与 11 项变异 |
