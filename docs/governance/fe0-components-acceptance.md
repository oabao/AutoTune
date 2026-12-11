# FE0 组件库验收报告 —— GlowRing / TickDial / EvidencePanel / GlassPanel / DiffViewer

- 日期：2026-12-12
- 代码验收对象：`5bab5b6`（codex 七轮 `MERGE_REJECTED` 后修复；实现基线 `634e7a5`；批次基座 `0ad4f5f` = FE0-T 合并后的 main）
- 文档提交：本报告所在 commit 只改 `docs/`，不改 `web/`（以 `git diff 5bab5b6..<head> -- web/` 为空为准）
- 设计文档：`docs/governance/fe0-components.md`；视觉权威：`docs/design/frontend/web-visual-baseline.md`；页面索引：`docs/design/pages/README.md`
- 环境：Node/esbuild（应用无新依赖）；`web/` 下 `npm test` / `npm run build`；Chrome for Testing 有头真机（Playwright，`verify:center-bounds` 需 `PLAYWRIGHT_CORE`/`CHROME_PATH`/`BASE_URL`）

## 0. 结项四问

### ① 后端是否开发完成？

⬜ **本任务无后端改动**。只新增/修改 `web/src`、`web/tests`、`web/package.json` 与设计/计划文档；Go 代码、HTTP API、Worker 协议、DB 均未变化。

### ② 前端是否开发完成？

✅ 完成：

- 五个组件：`web/src/components/{GlowRing,TickDial,EvidencePanel,GlassPanel,DiffViewer}.tsx`，纯逻辑 `meter.ts`（精确刻度取整、中心文本字号/宽度约束）/ `lineDiff.ts`，`hooks/usePrefersReducedMotion.ts`。
- 陈列页：`/components`（治理菜单「前端组件陈列」），明确标注「组件陈列，不是业务数据」，可切换五组件 loading/empty/unknown/active 状态；空串/纯空白新版文本保留原文证据；长读数、极值与 GlowRing 原值预览仅在有效输入场景出现。
- 真实业务接线：
  - `TaskWorkspace`：回放 GlowRing（`visibleEvents.length / timeline.total`）、最终方案 `FinalPlanCard`（内部 `FinalPlanSummary` 的 EvidencePanel 采纳依据：空串保留、缺值才提示、缺失 ID 不崩溃、候选类型显式 null 与省略键均「类型未提供」）、源码 DiffViewer（`source_diff` 原文）、GlassPanel 容器；StageRings 受 reduced-motion/动画开关控制。
  - `WorkerPoolsPage`：可用/总 CPU 核数 TickDial（`resources.cpu_available/cpu_total`），缺数/非法/可用量超出总量显示未知，不点亮刻度。
- 组件测试 36 例，作为 `npm test` 第五组接入 `web/tests/run-all.mjs`；另设 `verify:center-bounds` 生产 CSS 几何验收入口。

原始回执（代码 `5bab5b6`，`git diff 5bab5b6..HEAD -- web/` 为空）：

```text
cd web && npm test
→ RC=0
  [SUMMARY] RUN=39 PASS=39 FAIL=0   （coreHygieneVerdict）
  [SUMMARY] RUN=15 PASS=15 FAIL=0   （evolutionAdmission）
  node:test tests 4 / pass 4 / fail 0（taskObject）
  node:test tests 2 / pass 2 / fail 0（knowledgePrior）
  node:test tests 36 / pass 36 / fail 0（components）
  合计 96 例

cd web && npm run build
→ exit 0（tsc -b && vite build；ComponentsPage / GlowRing chunk 均生成）
```

**生产 CSS 几何验收**（`npm run verify:center-bounds`）：

```text
CENTER_BOUNDS_OK
  长读数   1 层  text=1.0000000000000002             font=11px  x=8  width=144  right=152
  极值读数 1 层  text=-1.7976931348623157e+308        font=8px   x=8  width=144  right=152
  原值读数 2 层  text=1.0000000000000002（发光+前景）  font=11px  x=8  width=144  right=152
```

**失败对照**：在独立 worktree 仅撤回 GlowRing 前景层（第二层）的 `style/textLength` 适配，构建后以同一入口运行：

```text
CENTER_BOUNDS_FAIL
  原值读数[1]: x=-124.06640625 < 0
  原值读数[1]: right=284.06640625 > 160
→ RC=1
```

恢复干净构建后同一入口 `CENTER_BOUNDS_OK`、RC=0。

**Chrome 有头真机业务页**：

```text
/resources/workers：
  meters = 2 个，aria-valuenow/max = 4/4、1/1，label = 可用 CPU 快照

/optimization/tasks/task_eb76059e3848897522562946a6344292（COMPLETED）：
  GlowRing = 事件回放 43/43
  GlassPanel 容器 = 2
  EvidencePanel 条目 = 1（真实采纳依据 candidate_id + selection_reason）
  DiffViewer = 0：该候选为配置类，无 source_diff，组件按条件不渲染
  page_errors = []
```

产物：`/tmp/fe0c-components.png`、`/tmp/fe0c-task.png`、`/tmp/fe0c-center8.log`、`/tmp/fe0c-center-mut.log`、`/tmp/fe0c-business7.out`。

### ③ 对外契约是否变了？

✅ **未变**。新增前端路由 `/components` 与本地验收脚本；HTTP API/JSON 字段/状态码/错误文案均未变化；应用未新增依赖、未改 lock 文件。

### ④ 每条验收判据的结果

| # | 判据 | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | 五组件 loading/empty/unknown/正常态 | ✅ | 36 例组件测试 PASS（GlowRing 五态、TickDial 五态、EvidencePanel 缺失/空/0/false、GlassPanel 加载/空/不可用、DiffViewer 空/无差异/缺侧/过大） |
| 2 | 值域 clamp / 非法量程 / NaN | ✅ | `GlowRing 下界夹紧…`、`GlowRing 上界夹紧…`、`TickDial 下界夹紧…`、`TickDial 上界夹紧…`（四例独立，互不掩盖） |
| 3 | 流动只在真实推进 + active + running + 0<ratio<1 | ✅ | `GlowRing 只有真实运行段且显式 active 时才流动`；空环只呼吸，满环/零值/失败不流动 |
| 4 | TickDial 静态、不流动、按实际上下界点亮整段；长读数不溢出 | ✅ | `filledTicks…`（含 `0.9999999999999999→5`、`0.05/0.1→3/6`、`[-1e308,1e308]` 半量程→3）；`readMeter…比例 0/0.5/1`；`verify:center-bounds` 生产 CSS 下三个样本与 GlowRing 两层 bbox 均 x=8/right=152；单撤前景层适配时 RC=1 |
| 5 | EvidencePanel 保留原文/0/false，缺字段「—」 | ✅ | 组件字段用例 + 父调用点整页/整卡渲染：空串、纯空白（三空格）、缺 ID、省略类型键均按原文/缺失区分 |
| 6 | DiffViewer 行级差异、行尾、空/缺侧/大差异降级 | ✅ | `DiffViewer` 系列用例；配对可还原两版输入 |
| 7 | reduced-motion 关闭流动/呼吸/扫光 | ✅ | 组件测试覆盖 `animate=false` 与 `prefers-reduced-motion`；CSS `@media` 关动画 |
| 8 | 真实消费方（非只在陈列页） | ✅ | 源码接线：TaskWorkspace（四组件条件渲染）+ WorkerPools（TickDial）；浏览器实测 `/resources/workers` 两个真实读数、`/optimization/tasks/task_eb76…` 事件环 43/43 与 1 条真实采纳依据；DiffViewer 在该配置类任务无 `source_diff` 故不渲染 |
| 9 | 不画假进度/不伪造证据；缺值如实 | ✅ | 空环不流动；缺数显示「—/未提供/读数未知」；极小正值显示 `<1%` 而非 `0%`；陈列页缺数/未知/加载三态无 `aria-valuenow`、`fe0-ticks-filled`、`fe0-arc`；候选类型 `null/undefined → 类型未提供`、未识别值 `→ 类型未知`、`parameter → 配置优化` |
| 10 | 不新增依赖/色值/动效时长 | ✅ | 应用无 lock 变更、无新依赖；CSS 只用视觉基线 token；动效 1.4s/1.5s/2.8s/160ms |
| 11 | 既有前端测试与构建回归 | ✅ | `npm test` 96/96；`npm run build` exit 0；FE0-T 四组保持 |

## 1. 变异验证（独立 worktree `/tmp/fe0c-mut8`，detach `5bab5b6`）

基线 `npm run test:components` → `tests 36 / pass 36 / fail 0`。每次单点修改后运行同一入口，再恢复并移除 worktree。

| 变异 | 改动点 | 失败用例数 |
|---|---|---|
| `MUT_clamp` | `readMeter` 去掉 clamp | `fail 4` |
| `MUT_flow_active` | 流动条件去掉显式 `active` | `fail 1` |
| `MUT_evidence_trim` | `field()` 退回 trim 判空 | `fail 7` |
| `MUT_evidence_output` | 输出退回 `item.output || '—'` | `fail 3` |
| `MUT_ticks_float` | 精确取整退回浮点比值 | `fail 2` |
| `MUT_ticks_boundary` | 退回浮点边界逐格校正 | `fail 2` |
| `MUT_preview_empty` | 陈列页 helper 重回 `after === '' → []` | `fail 3` |
| `MUT_adoption_heading` | 提示文案 `??` 退回 `||` | `fail 2` |
| `MUT_adoption_evidence` | 记录存在性退回 truthiness | `fail 3` |
| `MUT_meter_span` | `readMeter` 退回「`max-min` 必须有限」 | `fail 2` |
| `MUT_glow_tiny` | 去掉极小正值 `<1%` 分支 | `fail 1` |
| `MUT_title_missing_id` | 标题退回 `name || id!.slice(...)` | `fail 2` |
| `MUT_showcase_jsx` | 陈列页子组件 JSX 重回 `after === '' ? []` | `fail 2` |
| `MUT_final_heading_jsx` | 摘要 JSX 退回 `heading || '采纳依据未提供'` | `fail 1` |
| `MUT_center_font` | `centerFontSize` 恒返回 36 | `fail 1` |
| `MUT_center_attr` | 内联 style 退回 SVG `font-size` 属性 | `fail 1` |
| `MUT_parent_showcase` | 陈列页父调用点把 `after===''` 映射成 `empty` | `fail 1` |
| `MUT_parent_task` | 最终方案卡父调用点传 `selection_reason || null` | `fail 1` |
| `MUT_type_missing` | 类型退回二分（非 source 都是配置优化） | `fail 2` |
| `MUT_type_unknown` | 未识别类型退回「配置优化」 | `fail 1` |
| `MUT_center_textlength` | `centerTextLength` 恒 `undefined` | `fail 1` |
| `MUT_center_min10` | 字号下限从 6 退回 10 | `fail 1` |
| `MUT_scenario_hide` | 去掉仅有效输入场景渲染的守卫 | `fail 1` |
| `MUT_parent_whitespace` | 陈列页父调用点对 `after` 做 `trim()` | `fail 2` |
| `MUT_card_parent_id` | 整卡传参前对缺失 ID 调 `slice` | `fail 1` |
| `MUT_arc_empty` | 空态 GlowRing 错误绘制满弧 | `fail 1` |
| `MUT_type_omitted` | `type == null` 收窄为 `type === null` | `fail 1`（省略键） |

**浏览器级对照**（非 TAP）：仅撤回 GlowRing 前景层适配 → `verify:center-bounds` 在 `原值读数[1]` 报 `x=-124.07 / right=284.07`，RC=1；恢复后 RC=0。

结论：值域上下界、主动推进信号、缺失判定（空白/空串/子组件/父调用点/省略键）、刻度精确取整、极小正读数、长读数排版（内联字号 + `textLength` + 生产 CSS bbox + 失败对照）、缺数态隐藏与无弧、缺失 ID 降级、候选类型缺值/未知均有独立承重断言；变异体可编译，基线 36/36 绿。

## 2. codex 审阅整改（按驳回次数计；本节按提交号组织）

- **第一轮（对 `18413d7`）**：浮点边界多亮一格；变异计数改为 TAP 失败用例数；计划状态同步。
- **第二轮（对 `3309eb8`）**：绝对边界公式仍有浮点误差 → dyadic 精确有理数；空串/纯空白保留；文档计数与证据范围更正。
- **第三轮（对 `7746be8`）**：两处消费方丢空串 → helpers；`max-min` 溢出与 `MIN_VALUE` → 端点合法/折半比例/`<1%`；设计正文同步。
- **第四轮（对 `b288659`）**：缺失 ID 崩溃 → `candidateTitle`；消费方真实渲染 + JSX 变异；长读数缩字号。
- **第五轮（对 `b0a4421`）**：父调用点未覆盖 → 整页/整卡真实渲染；CSS 覆盖 → 内联 style + bbox；类型缺省误报 → 映射。
- **第六轮（对 `c6515de`）**：24 字符极值越界 → 字号下限 6 + `textLength`；缺数态仍显示预览 → 仅 active 渲染；父层边界缺用例 → 三空格/整卡缺 ID 用例。
- **对 `7597ae2` 的审阅（第 8 轮审阅、第 7 次驳回后的复验）**：

| # | 阻塞项 | 处理 | 证据 |
|---|---|---|---|
| 1 | 浏览器 bbox 只是回执，越界时没有会失败的断言；GlowRing 两层只撤前景适配可漏 | 新增 `web/tests/centerBounds.cjs` / `npm run verify:center-bounds`：生产 CSS 下对两个 TickDial + GlowRing 两层断言完整原文、`width>0`、`x>=0`、`x+width<=160`；附仅撤前景层的失败对照 | `CENTER_BOUNDS_OK`；mutant `CENTER_BOUNDS_FAIL` x=-124.07/right=284.07 |
| 2 | 三态「无亮段」漏查 `fe0-arc` | 断言补 `fe0-arc`；空态画满弧的变异 `MUT_arc_empty` fail 1 | 组件用例 |
| 3 | 省略 `candidate_type` 键未覆盖（`==` 收窄成 `===` 仍绿） | 整卡缓存响应真正省略该键，断言「类型未提供」；`MUT_type_omitted` fail 1 | 整卡渲染用例 |

## 3. 设计决策与遗留

- **组件位置**：直接放 `web/src/components/`，与现有 `StageRings`/`EvolutionRing`/`StatusTag` 同层，避免再造目录层级。
- **最终方案拆分**：查询/下载逻辑在 `FinalPlanCard.tsx`，纯展示摘要在 `FinalPlanSummary.tsx`，便于用 QueryClient 缓存注入响应做渲染验收。
- **中心文本约束**：`centerFontSize` 按字符数与 1px 字距估算；超过 12 字符时 `textLength=144` + `lengthAdjust="spacingAndGlyphs"` 强制完整原文落在 `[8,152]`；`aria-valuetext` 保留完整原值。
- **几何验收**：`verify:center-bounds` 是独立于 `npm test` 的浏览器入口（需运行中的服务、Chrome 与 playwright-core），用于验证生产 CSS 下的真实排版；不进入 `npm test` 以避免引入浏览器依赖。
- **消费矩阵**：本期真实接入 `/optimization/tasks/:id`（四组件）与 `/resources/workers`（TickDial）；其余必用格留给 A2/A4/A7/B6/C2/E0/E1/E2。
- **遗留**：A 阶段页面、3D/星图改造、后端数据生产不在本期；仓库仍无 CI，`npm test` 为人工执行入口。

## 4. 结论

- **组件渲染与边界**：36 例组件测试 + 27 项变异（基线 36/36）。
- **生产 CSS 几何**：`verify:center-bounds` 对三个样本与 GlowRing 两层断言 bbox ∈ [0,160]；单撤前景层适配即失败。
- **真实业务接线**：源码接线 + Chrome 实测 `/resources/workers`（2 个真实读数）与 `/optimization/tasks/task_eb76…`（事件环 43/43、1 条真实采纳依据）。
- **契约**：无 HTTP/JSON/状态码/错误文案变化；应用无新依赖与 lock 变更。

codex 七轮阻塞已修复并复验；第 9 轮审阅返回 **MERGE_APPROVED**。**FE0 组件库 ✅ 已完成（PR #259 已合并，merge `4b0721e`）**。

## 5. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/fe0c-npm-test8.log` | 修复后 `npm test` 五组（39/15/4/2/36 = 96） |
| `/tmp/fe0c-build8.log`、`/tmp/fe0c-build8b.log` | 修复后前端构建（含失败对照后恢复） |
| `/tmp/fe0c-center8.log` | `verify:center-bounds` 干净回执 |
| `/tmp/fe0c-center-mut.log` | 仅撤前景层适配的浏览器失败对照 |
| `/tmp/fe0c-business7.out`、`/tmp/fe0c-chrome7.out` | 业务页与陈列页回执 |
| `/tmp/fe0c8-base.log`、`/tmp/fe0c8-MUT_*.log` | 组件基线 36/36 与 27 项变异 |
