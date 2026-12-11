# FE0 组件库验收报告 —— GlowRing / TickDial / EvidencePanel / GlassPanel / DiffViewer

- 日期：2026-12-12
- 验收对象：`634e7a5`（FE0 实现；批次基座 `0ad4f5f` = FE0-T 合并后的 main）
- 设计文档：`docs/governance/fe0-components.md`；视觉权威：`docs/design/frontend/web-visual-baseline.md`；页面索引：`docs/design/pages/README.md`
- 环境：Node/esbuild（无新依赖）；`web/` 下 `npm test` / `npm run build`；Chrome for Testing 有头真机（Playwright）

## 0. 结项四问

### ① 后端是否开发完成？

⬜ **本任务无后端改动**。只新增/修改 `web/src`、`web/tests`、`web/package.json` 与设计/计划文档；Go 代码、HTTP API、Worker 协议、DB 均未变化。

### ② 前端是否开发完成？

✅ 完成：

- 五个组件：`web/src/components/{GlowRing,TickDial,EvidencePanel,GlassPanel,DiffViewer}.tsx`，纯逻辑 `meter.ts` / `lineDiff.ts`，`hooks/usePrefersReducedMotion.ts`。
- 陈列页：`/components`（治理菜单「前端组件陈列」），明确标注「组件陈列，不是业务数据」，可切换五组件 loading/empty/unknown/active 状态。
- 真实业务接线：
  - `TaskWorkspace`：回放 GlowRing（`visibleEvents.length / timeline.total`）、采纳依据 EvidencePanel（`candidate_id` + `selection_reason`）、源码 DiffViewer（`source_diff` 原文）、GlassPanel 容器；StageRings 受 reduced-motion/动画开关控制。
  - `WorkerPoolsPage`：可用/总 CPU 核数 TickDial（`resources.cpu_available/cpu_total`），缺数/非法/可用量超出总量显示未知，不点亮刻度。
- 组件测试 18 例，作为 `npm test` 第五组接入 `web/tests/run-all.mjs`。

原始回执：

```text
cd web && npm test
→ RC=0
  [SUMMARY] RUN=39 PASS=39 FAIL=0   （coreHygieneVerdict）
  [SUMMARY] RUN=15 PASS=15 FAIL=0   （evolutionAdmission）
  node:test tests 4 / pass 4 / fail 0（taskObject）
  node:test tests 2 / pass 2 / fail 0（knowledgePrior）
  node:test tests 18 / pass 18 / fail 0（components）

cd web && npm run build
→ exit 0（tsc -b && vite build；ComponentsPage / GlowRing chunk 均生成）
```

**Chrome 有头真机**（真实后端，`/components`）：

```text
title = 组件陈列，不是业务数据
panels = [GLOWRING, TICKDIAL, GLASSPANEL, EVIDENCEPANEL, DIFFVIEWER]
has_glow = true
ring_value = 4
evidence_rows = 1
loading_text = 加载中…
page_errors = []
```

产物：`/tmp/fe0c-components.png`、`/tmp/fe0c-chrome.out`。

### ③ 对外契约是否变了？

✅ **未变**。新增前端路由 `/components`；HTTP API/JSON 字段/状态码/错误文案均未变化；未新增依赖、未改 lock 文件。

### ④ 每条验收判据的结果

| # | 判据 | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | 五组件 loading/empty/unknown/正常态 | ✅ | 18 例组件测试 PASS（GlowRing 四态、TickDial 四态、EvidencePanel 缺失/空/0/false、GlassPanel 加载/空/不可用、DiffViewer 空/无差异/缺侧/过大） |
| 2 | 值域 clamp / 非法量程 / NaN | ✅ | `GlowRing 夹紧真实读数`、`TickDial 使用实际上下界`、`GlowRing 加载、空、未知与非法量程` |
| 3 | 流动只在真实推进 + active + running + 0<ratio<1 | ✅ | `GlowRing 只有真实运行段且显式 active 时才流动`；空环只呼吸，满环/零值/失败不流动 |
| 4 | TickDial 静态、不流动、按实际上下界点亮整段 | ✅ | `TickDial …运行中也静止`；Worker 资源栏用该行 `cpu_total/cpu_available`，缺数/非法不点亮 |
| 5 | EvidencePanel 保留原文/0/false，缺字段「—」 | ✅ | `EvidencePanel 保留原字段、转义原文、区分缺值与 0/false` |
| 6 | DiffViewer 行级差异、行尾、空/缺侧/大差异降级 | ✅ | `DiffViewer` 系列用例；配对可还原两版输入 |
| 7 | reduced-motion 关闭流动/呼吸/扫光 | ✅ | 组件测试覆盖 `animate=false` 与 `prefers-reduced-motion`；CSS `@media` 关动画 |
| 8 | 真实消费方（非只在陈列页） | ✅ | TaskWorkspace（四个组件）+ WorkerPools（TickDial）；见设计文档消费矩阵 |
| 9 | 不画假进度/不伪造证据 | ✅ | 空环不流动；缺数显示「—/未提供/读数未知」；EvidencePanel 只渲染传入证据；TaskWorkspace 使用 `timeline`/`candidate` 真实字段 |
| 10 | 不新增依赖/色值/动效时长 | ✅ | 无 lock 变更；CSS 只用视觉基线 token；动效 1.4s/1.5s/2.8s/160ms |
| 11 | 既有前端测试与构建回归 | ✅ | `npm test` 78/78；`npm run build` exit 0；FE0-T 四组保持 |

## 1. 变异验证（独立 worktree `/tmp/fe0c-mut`，detach `634e7a5`）

基线 `npm run test:components` → `tests 18 / pass 18 / fail 0`。每次单点修改后运行同一入口，再恢复并移除 worktree。

| 变异 | 改动点 | 变红用例 |
|---|---|---|
| `MUT_clamp` | `readMeter` 去掉 clamp（直接返回 value） | `GlowRing 夹紧真实读数…`、`TickDial 使用实际上下界…`（共 5 个失败断言） |
| `MUT_flow_active` | 流动条件去掉显式 `active` | `GlowRing 只有真实运行段且显式 active 时才流动` |
| `MUT_evidence_dash` | 缺字段从「—」改为空串 | `EvidencePanel 保留原字段、转义原文、区分缺值与 0/false` |

结论：值域夹紧、主动推进信号、缺字段诚实显示均有承重断言；变异体可编译，未变异基线绿。

## 2. 设计决策与遗留

- **组件位置**：直接放 `web/src/components/`，与现有 `StageRings`/`EvolutionRing`/`StatusTag` 同层，避免再造目录层级。
- **接口扩展**：在计划字段基础上增加 `unavailable`、`loading`、`active`、`patch` 等缺数/不可用/显式推进/原始 patch 输入；逐项写入设计文档。
- **消费矩阵**：本期真实接入 `/tasks/:id`（四组件）与 `/resources/workers`（TickDial）；`/contracts`、`/explore`、`/baselines`、`/reviews`、`/candidates`、`/programs`、`/environments`、`/agents`、`/profiles` 的必用格留给 A2/A4/A7/B6/C2/E0/E1/E2，不在本期伪造页面。
- **陈列页**：`/components` 是开发/验收工具，明确标注「不是业务数据」；不计入业务页面消费。
- **遗留**：A 阶段页面、3D/星图改造、后端数据生产不在本期；仓库仍无 CI，`npm test` 为人工执行入口。

## 3. 结论

五组件的四态、值域/刻度/Diff/证据边界、reduced-motion、真实业务接线与陈列页均有原始回执与变异证据；无后端/契约变更。**FE0 组件库 ✅ 完成（可合并）**。

## 4. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/fe0c-npm-test.log` | `npm test` 五组（39/15/4/2/18） |
| `/tmp/fe0c-build.log` | 前端构建 |
| `/tmp/fe0c-chrome.out`、`/tmp/fe0c-components.png` | Chrome 陈列页 |
| `/tmp/fe0c-base-comp.log`、`/tmp/fe0c-mut-MUT_*.log` | 组件基线 18/18 与 3 项变异 |
