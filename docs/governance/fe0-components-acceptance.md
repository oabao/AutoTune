# FE0 组件库验收报告 —— GlowRing / TickDial / EvidencePanel / GlassPanel / DiffViewer

- 日期：2026-12-12
- 代码验收对象：`f01731e`（codex 六轮 `MERGE_REJECTED` 后修复；实现基线 `634e7a5`；批次基座 `0ad4f5f` = FE0-T 合并后的 main）
- 文档提交：本报告所在 commit 只改 `docs/`，不改 `web/`（以 `git diff f01731e..<head> -- web/` 为空为准）
- 设计文档：`docs/governance/fe0-components.md`；视觉权威：`docs/design/frontend/web-visual-baseline.md`；页面索引：`docs/design/pages/README.md`
- 环境：Node/esbuild（无新依赖）；`web/` 下 `npm test` / `npm run build`；Chrome for Testing 有头真机（Playwright）

## 0. 结项四问

### ① 后端是否开发完成？

⬜ **本任务无后端改动**。只新增/修改 `web/src`、`web/tests`、`web/package.json` 与设计/计划文档；Go 代码、HTTP API、Worker 协议、DB 均未变化。

### ② 前端是否开发完成？

✅ 完成：

- 五个组件：`web/src/components/{GlowRing,TickDial,EvidencePanel,GlassPanel,DiffViewer}.tsx`，纯逻辑 `meter.ts`（精确刻度取整、中心文本字号/宽度约束）/ `lineDiff.ts`，`hooks/usePrefersReducedMotion.ts`。
- 陈列页：`/components`（治理菜单「前端组件陈列」），明确标注「组件陈列，不是业务数据」，可切换五组件 loading/empty/unknown/active 状态；有效输入下清空/纯空白新版文本仍保留原文证据记录；长读数、极值与 GlowRing 原值预览仅在有效输入场景出现。
- 真实业务接线：
  - `TaskWorkspace`：回放 GlowRing（`visibleEvents.length / timeline.total`）、最终方案 `FinalPlanCard`（内部 `FinalPlanSummary` 的 EvidencePanel 采纳依据：空串保留、缺值才提示、缺失 ID 不崩溃、候选类型缺值/未知如实标注）、源码 DiffViewer（`source_diff` 原文）、GlassPanel 容器；StageRings 受 reduced-motion/动画开关控制。
  - `WorkerPoolsPage`：可用/总 CPU 核数 TickDial（`resources.cpu_available/cpu_total`），缺数/非法/可用量超出总量显示未知，不点亮刻度。
- 组件测试 35 例，作为 `npm test` 第五组接入 `web/tests/run-all.mjs`。

原始回执（代码 `f01731e`，`git diff f01731e..HEAD -- web/` 为空）：

```text
cd web && npm test
→ RC=0
  [SUMMARY] RUN=39 PASS=39 FAIL=0   （coreHygieneVerdict）
  [SUMMARY] RUN=15 PASS=15 FAIL=0   （evolutionAdmission）
  node:test tests 4 / pass 4 / fail 0（taskObject）
  node:test tests 2 / pass 2 / fail 0（knowledgePrior）
  node:test tests 35 / pass 35 / fail 0（components）
  合计 95 例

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
  长读数   font=11px  bbox x=8  width=144  right=152
  极值读数 font=8px   bbox x=8  width=144  right=152
  原值读数 font=11px  bbox x=8  width=144  right=152   （GlowRing showPercent=false）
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

产物：`/tmp/fe0c-components.png`、`/tmp/fe0c-task.png`、`/tmp/fe0c-chrome7.out`、`/tmp/fe0c-business7.out`。

### ③ 对外契约是否变了？

✅ **未变**。新增前端路由 `/components`；HTTP API/JSON 字段/状态码/错误文案均未变化；未新增依赖、未改 lock 文件。

### ④ 每条验收判据的结果

| # | 判据 | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | 五组件 loading/empty/unknown/正常态 | ✅ | 35 例组件测试 PASS（GlowRing 五态、TickDial 五态、EvidencePanel 缺失/空/0/false、GlassPanel 加载/空/不可用、DiffViewer 空/无差异/缺侧/过大） |
| 2 | 值域 clamp / 非法量程 / NaN | ✅ | `GlowRing 下界夹紧…`、`GlowRing 上界夹紧…`、`TickDial 下界夹紧…`、`TickDial 上界夹紧…`（四例独立，互不掩盖） |
| 3 | 流动只在真实推进 + active + running + 0<ratio<1 | ✅ | `GlowRing 只有真实运行段且显式 active 时才流动`；空环只呼吸，满环/零值/失败不流动 |
| 4 | TickDial 静态、不流动、按实际上下界点亮整段；长读数不溢出 | ✅ | `filledTicks…`（含 `0.9999999999999999→5`、`0.05/0.1→3/6`、`[-1e308,1e308]` 半量程→3）；`readMeter…比例 0/0.5/1`；`TickDial 长读数…`；Chrome 三个样本（18/24 字符与原值）`bbox` 均为 x=8、右边界 152 ∈ [0,160]，字体 11/8/11px |
| 5 | EvidencePanel 保留原文/0/false，缺字段「—」 | ✅ | 组件字段用例 + 父调用点整页/整卡渲染：空串、纯空白（三空格）与缺 ID 均按原文/缺失区分 |
| 6 | DiffViewer 行级差异、行尾、空/缺侧/大差异降级 | ✅ | `DiffViewer` 系列用例；配对可还原两版输入 |
| 7 | reduced-motion 关闭流动/呼吸/扫光 | ✅ | 组件测试覆盖 `animate=false` 与 `prefers-reduced-motion`；CSS `@media` 关动画 |
| 8 | 真实消费方（非只在陈列页） | ✅ | 源码接线：TaskWorkspace（四组件条件渲染）+ WorkerPools（TickDial）；浏览器实测 `/resources/workers` 两个真实读数、`/optimization/tasks/task_eb76…` 事件环 43/43 与 1 条真实采纳依据；DiffViewer 在该配置类任务无 `source_diff` 故不渲染 |
| 9 | 不画假进度/不伪造证据；缺值如实 | ✅ | 空环不流动；缺数显示「—/未提供/读数未知」；极小正值显示 `<1%` 而非 `0%`；陈列页缺数/未知/加载三态无 `aria-valuenow` 与亮段；候选类型 `null/undefined → 类型未提供`、未识别值 `→ 类型未知`、`parameter → 配置优化` |
| 10 | 不新增依赖/色值/动效时长 | ✅ | 无 lock 变更；CSS 只用视觉基线 token；动效 1.4s/1.5s/2.8s/160ms |
| 11 | 既有前端测试与构建回归 | ✅ | `npm test` 95/95；`npm run build` exit 0；FE0-T 四组保持 |

## 1. 变异验证（独立 worktree `/tmp/fe0c-mut7`，detach `f01731e`）

基线 `npm run test:components` → `tests 35 / pass 35 / fail 0`。每次单点修改后运行同一入口，再恢复并移除 worktree。

| 变异 | 改动点 | 失败用例数 |
|---|---|---|
| `MUT_clamp` | `readMeter` 去掉 clamp | `fail 4`（GlowRing/TickDial 上下界独立用例） |
| `MUT_flow_active` | 流动条件去掉显式 `active` | `fail 1` |
| `MUT_evidence_trim` | `field()` 退回 trim 判空 | `fail 7`（含父调用点渲染） |
| `MUT_evidence_output` | 输出退回 `item.output || '—'` | `fail 3` |
| `MUT_ticks_float` | 精确取整退回浮点比值 | `fail 2` |
| `MUT_ticks_boundary` | 退回浮点边界逐格校正 | `fail 2` |
| `MUT_preview_empty` | 陈列页 helper 重回 `after === '' → []` | `fail 3` |
| `MUT_adoption_heading` | 提示文案 `??` 退回 `||` | `fail 2` |
| `MUT_adoption_evidence` | 记录存在性退回 truthiness | `fail 3` |
| `MUT_meter_span` | `readMeter` 退回「`max-min` 必须有限」 | `fail 2` |
| `MUT_glow_tiny` | 去掉极小正值 `<1%` 分支 | `fail 1` |
| `MUT_title_missing_id` | 标题退回 `name || id!.slice(...)` | `fail 2`（摘要与整卡用例） |
| `MUT_showcase_jsx` | 陈列页子组件 JSX 重回 `after === '' ? []` | `fail 2` |
| `MUT_final_heading_jsx` | 摘要 JSX 退回 `heading || '采纳依据未提供'` | `fail 1` |
| `MUT_center_font` | `centerFontSize` 恒返回 36 | `fail 1` |
| `MUT_center_attr` | 内联 style 退回 SVG `font-size` 属性 | `fail 1` |
| `MUT_parent_showcase` | 陈列页父调用点把 `after===''` 映射成 `empty` | `fail 1`（整页渲染） |
| `MUT_parent_task` | 最终方案卡父调用点传 `selection_reason || null` | `fail 1`（真实 FinalPlanCard） |
| `MUT_type_missing` | 类型退回二分（非 source 都是配置优化） | `fail 1` |
| `MUT_type_unknown` | 未识别类型退回「配置优化」 | `fail 1` |
| `MUT_center_textlength` | `centerTextLength` 恒 `undefined` | `fail 1`（长读数 textLength 缺失） |
| `MUT_center_min10` | 字号下限从 6 退回 10 | `fail 1`（24 字符极值字号 10） |
| `MUT_scenario_hide` | 去掉仅有效输入场景渲染的守卫 | `fail 1`（三态出现亮段/读数） |
| `MUT_parent_whitespace` | 陈列页父调用点对 `after` 做 `trim()` | `fail 2`（三空格原文丢失） |
| `MUT_card_parent_id` | 整卡传参前对缺失 ID 调 `slice` | `fail 1`（整卡渲染抛错） |

结论：值域上下界、主动推进信号、缺失判定（空白/空串/子组件/父调用点）、刻度精确取整（中间边界、端点、跨度溢出）、极小正读数、长读数排版（内联字号 + `textLength` + 浏览器 bbox）、缺数态隐藏、缺失 ID 降级、候选类型缺值/未知均有独立承重断言；变异体可编译，基线 35/35 绿。

> **计数口径**：一律记录 TAP 的「失败用例数」，并拆分独立用例，避免首个断言失败掩盖其余断言。

## 2. codex 审阅整改（六轮）

### 第一轮（对 `18413d7`）

- TickDial 浮点边界多亮一格 → 首版绝对边界校正；报告变异计数按 TAP 更正；计划状态两处同步。

### 第二轮（对 `3309eb8`）

- 绝对边界公式仍有浮点误差 → dyadic 整数对齐 + 精确有理数除法；EvidencePanel 空串/纯空白保留；文档计数与证据范围更正。

### 第三轮（对 `7746be8`）

- 两处消费方丢空串 → `previewEvidence` / `adoptionEvidence`；`max-min` 溢出与 `MIN_VALUE` → 端点合法 + 折半比例 + `<1%`；设计正文同步精确算法。

### 第四轮（对 `b288659`）

- 最终方案卡缺失 ID 崩溃 → `candidateTitle` 两者皆缺「—」；消费方真实渲染 + JSX 级变异；长读数缩字号。

### 第五轮（对 `b0a4421`）

- 父调用点未覆盖 → 陈列页整页初值 + `FinalPlanCard` 独立 + QueryClient 缓存注入真实整卡；`font-size` 被 CSS 覆盖 → 内联 style + Chrome bbox；`candidate_type` 缺省误报 → 类型映射。

### 第六轮（对 `c6515de`）

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | 24 字符极值（`-1.7976931348623157e+308`）在 10px 下限下仍约 171.8 宽；GlowRing 原值模式仍 36px | 字号下限改 6；超过 12 字符用 `textLength=144` + `lengthAdjust=spacingAndGlyphs`；GlowRing 两层中心文字同样应用 | SSR `textLength="144"`；Chrome 三样本 bbox x=8 / 右 152 |
| 2 | 长读数/极值/原值预览在缺数态仍显示满刻度 | 三者仅在有效输入场景渲染 | 整页三态断言无 `aria-valuenow`/亮段；`MUT_scenario_hide` fail 1 |
| 3 | 父层边界用例仍缺：纯空白归一、整卡缺 ID | `initialAfter='   '` 整页断言三空格原文；整卡缓存注入缺 ID + 空名称，断言标题「—」、证据缺失 | `MUT_parent_whitespace` fail 2、`MUT_card_parent_id` fail 1 |

## 3. 设计决策与遗留

- **组件位置**：直接放 `web/src/components/`，与现有 `StageRings`/`EvolutionRing`/`StatusTag` 同层，避免再造目录层级。
- **最终方案拆分**：查询/下载逻辑在 `FinalPlanCard.tsx`，纯展示摘要在 `FinalPlanSummary.tsx`，便于用 QueryClient 缓存注入响应做渲染验收。
- **中心文本约束**：`centerFontSize` 按字符数与 1px 字距估算；超过 12 字符时 `textLength=144` + `lengthAdjust="spacingAndGlyphs"` 强制完整原文落在 `[8,152]`；`aria-valuetext` 仍保留完整原值。
- **消费矩阵**：本期真实接入 `/optimization/tasks/:id`（四组件）与 `/resources/workers`（TickDial）；其余必用格留给 A2/A4/A7/B6/C2/E0/E1/E2，不在本期伪造页面。
- **陈列页**：`/components` 是开发/验收工具，明确标注「不是业务数据」；不计入业务页面消费。
- **遗留**：A 阶段页面、3D/星图改造、后端数据生产不在本期；仓库仍无 CI，`npm test` 为人工执行入口。

## 4. 结论

- **组件渲染与边界**：35 例组件测试 + 25 项变异（基线 35/35）。
- **真实业务接线**：源码接线 + Chrome 实测 `/resources/workers`（2 个真实读数）与 `/optimization/tasks/task_eb76…`（事件环 43/43、1 条真实采纳依据）；该配置类候选无 `source_diff`，DiffViewer 按条件不渲染。
- **浏览器**：`/components`、`/resources/workers`、任务详情三页均无页面错误；长读数/极值/原值三个样本 bbox 均在 `[0,160]`。
- **契约**：无 HTTP/JSON/状态码/错误文案变化；无新依赖与 lock 变更。

codex 六轮阻塞已修复并复验。**FE0 组件库 🟡 待重审（本地验收通过）**。

## 5. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/fe0c-npm-test7.log` | 修复后 `npm test` 五组（39/15/4/2/35 = 95） |
| `/tmp/fe0c-build7.log` | 修复后前端构建 |
| `/tmp/fe0c-chrome7.out`、`/tmp/fe0c-components.png` | Chrome 陈列页 + 三个中心文本 bbox |
| `/tmp/fe0c-business7.out`、`/tmp/fe0c-task.png` | Chrome Worker 池 + 任务工作台 |
| `/tmp/fe0c7-base.log`、`/tmp/fe0c7-MUT_*.log` | 组件基线 35/35 与 25 项变异 |
