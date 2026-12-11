# FE0 前端组件库

本期消费方为任务详情、Worker 池资源栏和鉴权布局内的 `/components`。接口沿用全局计划 §2.5 的字段，扩展缺数、不可用、显式推进和原始 patch 输入。组件直接放在 `web/src/components/`，与现有圆环、状态标签使用同一导入层级。下表按源码接线记录；本机已完成构建、五组前端测试、组件变异与 Chrome 陈列页验收，原始回执见 `docs/governance/fe0-components-acceptance.md`。

## 接口和事实来源

表中不带 `?` 的参数必填且无默认值。可选参数的默认值写在括号里。四态指有数据、加载中、已知为空、来源或数值未知。业务运行状态与读数是否可用分别判断。

| 组件 | Props、类型与默认值 | 显示的事实及可访问性 | 消费方 |
|---|---|---|---|
| GlowRing | `value: number 或 null`，`label: string`，`tone: RingTone`，`status: RingStatus`，`max?: number (1)`，`size?: number (160px)`，`showPercent?: boolean (true)`，`active?: boolean (false)`，`animate?: boolean (true)` | 完成比例或容量取自有限的 value/max。中心大字显示百分比，关闭百分比时显示夹紧后的原单位数值。环内副标题和可读状态解释颜色。有读数的 SVG 使用 meter 和 min/max/now/valuetext，缺数时使用有名称的 img。 | 任务详情回放控制条、`/components` |
| TickDial | `value: number 或 null`，`min: number`，`max: number`，`unit: string`，`ticks: number`，`status: DialStatus`，`label: string` | 静态完整度或容量。每段代表等量区间，只点亮已经跨过的整段。数值、单位与当前状态可读，meter 携带实际量纲的上下界及当前值。 | Worker 池资源栏、`/components` |
| EvidencePanel | `title: string`，`evidence: readonly EvidenceItem[] 或 null`，`loading: boolean`，`hasMore: boolean`，`onOpen?: (id: string) => void (缺省无按钮)`，`unavailable?: string (缺省无故障)` | 每条有来源的记录显示身份、类别和八项证据字段。标题标识区域，列表及 dl/dt/dd 关联条目与字段。链接和按钮支持键盘，分页仅提示上游声明的 hasMore。 | 任务详情最终方案的采纳依据、`/components` |
| GlassPanel | `title?: string`，`subtitle?: string`，`tone?: default/cyan/blue/orange/red (default)`，`actions?: ReactNode`，`children: ReactNode`，`loading?: boolean (false)`，`emptyText?: string (未提供)`，`unavailable?: string`。可选文本与操作默认省略。 | PANEL_STYLE 容器。标题关联 region，未提供标题时为 group。标题操作独立于正文。显式标记 aria-busy，读数 0 是有效子内容。 | 任务详情进化圆环区、EvidencePanel、`/components` |
| DiffViewer | 两种调用均需 `language: string`、`loading: boolean`，均可传 `unavailable?: string`（默认无故障）。比较快照需 `before, after: string 或 null`、`mode: unified/split`、`changedLines: readonly number[]`，可传 `onSelectLine?: (line: number) => void`（默认无行号按钮）。已有补丁传 `patch: string`、`mode: unified`。 | 行号按钮支持键盘，选择原行或新行回传对应侧的行号。changedLines 只标出真实新增或替换的新侧行。增删符号可读，原始补丁保留头、hunk、正文与行尾。 | 任务详情候选的源码改动、`/components` |

`RingTone` 取 cyan、blue、green、orange、red、purple、teal。`RingStatus` 取 idle、running、completed、failed、empty、loading、unknown。`DialStatus` 取同组中除 failed 外的值。

每条 `EvidenceItem` 以必填 `id: string`、`kind: metric/log/diff/assertion` 标识。结论 `summary?: string`、位置 `location?: string`、原始命令 `command?: string`、原始输出 `output?: string`、`hash?: string`、模型说明 `modelExplanation?: string`、置信度 `confidence?: number`（0..1）、人工确认 `humanConfirmed?: boolean`、来源 `href?: string` 均可缺省或为 null。缺字段逐格显示「—」，保留 0、false、换行及原始空格。人工确认只读明确的布尔值。命令、模型说明和输出按文本呈现。仅在提供安全的 HTTP(S) 或站内相对链接时展示来源入口。

## 状态与动效

| 组件 | Loading | Empty | Unknown / 不可用 | 有数据与动效门槛 |
|---|---|---|---|---|
| GlowRing | 空轨道、加载中 | empty 或 null 显示「— / 未提供」，允许轨道呼吸 | 非有限读数、非法 max 或显式 unknown 时静态显示「— / 读数未知」 | 默认值域 0..1，指定 max 后将有限值夹紧至 0..max。只有 running、active、允许动画且 `0 < 比例 < 1` 时才在已填充弧段上流动。真实 0 显示 0%；极小正读数（如 `Number.MIN_VALUE` 除以 max 下溢）显示 `<1%`，与真零区分。满环静止。失败显示红色和文字。 |
| TickDial | 无填充、加载中 | empty 或 null 不点亮任何刻度 | 非有限读数、非法量程、非正安全整数刻度数或显式 unknown 显示未知 | 夹紧至 [min,max]；把 `value/min/max` 按 IEEE-754 尾数与二进制指数对齐成整数，在**精确有理数**上取 `floor((value-min)*ticks/(max-min))`；最小值 0 格、满量程全部由精确算术给出，端点有限且有序即量程合法（不要求 `max-min` 有限）。不使用浮点边界加减/除法，避免 `value-min`、中间边界或跨度过大时舍入/溢出（如 `0.9999999999999999` 在 `[-5,5]`/10 格为 5 格、`0.05/0.1` 半量程为 3/6 格）。running 只随新读数重绘，所有状态均静止。 |
| EvidencePanel | 读取提示，静止 | 已返回的空数组显示「暂无证据」 | null 或显式 unavailable 显示「证据未提供」或来源错误 | 只画传入的条目，有更多记录时显示文字。读数、加载和分页均无需动画。 |
| GlassPanel | 加载文字，每 2.8s 扫光一次 | 空插槽显示 emptyText 或「未提供」 | unavailable 显示上游原因，空原因显示「未提供」 | 标题、操作及正文静止，色调只强调标题。 |
| DiffViewer | 静态占位和加载文字 | 双 null、双空文本、空 patch 显示「暂无 Diff」 | 单侧快照未提供、上游故障或无法对齐全部差异，说明原因 | 两个相同的非空快照显示「无差异」。一个确定的空文件允许真实增删。表格及补丁静止，行号按钮可用 160ms hover。 |

面板的显式故障优先于 loading，读取中隐藏缓存正文。减少动态效果时，关闭流动、空环呼吸、扫光和 hover 过渡，保留弧段、刻度、文字与操作。系统设置运行期改变时同步更新。

快照比较先保留公共前后缀，再按行做最长公共子序列对齐。双栏按相邻上下文之间的删除/新增块配对，缺侧留白。统一视图使用同一组行与原/新行号。空行、重复行、行尾类型和末尾换行均参与比较。中间差异区的对齐表限 8 MiB。超限会显示双方差异区的行数，仍可展开两份完整原文。任务的 `candidate.config.source_diff` 提供原始 patch，可以直接显示收到的文本。

## 消费矩阵

**接入**表示本期已在该页面源码中接线，阶段号表示必用格的交付阶段，**—** 表示计划无此要求。陈列页使用独立一行。[全局计划的组件消费矩阵](../development/global-development-plan.md#前端阶段-0组件接口与诚实动效p-之后a-之前)

| 计划页面 | GlowRing | TickDial | EvidencePanel | GlassPanel | DiffViewer |
|---|---|---|---|---|---|
| /contracts | A2 | A2 | A2 | A2 | — |
| /explore | A4 | — | A4/A5 | A4 | — |
| /baselines | A7 | A7 | A7 | A7 | — |
| /tasks/:id | 接入 | — | 接入 | 接入 | 接入 |
| /candidates/:id | — | — | C2 | C2 | C2 |
| /reviews | B6 | — | B6 | B6 | B6 |
| /programs | E0 | — | — | E0 | — |
| /environments | E1 | E1 | — | E1 | — |
| /agents | — | E2 | — | E2 | — |
| /profiles | — | — | E0 | E0 | — |
| /resources/workers（矩阵外现有页） | — | 接入 | — | — | — |
| /components（陈列） | 接入 | 接入 | 接入 | 接入 | 接入 |

任务实际路由为 `/optimization/tasks/:taskId`。回放环的分子来自 `visibleEvents.length`，分母来自同一条时间线的 `total`，仅随回放播放而流动。历史读取失败时隐藏比例。最终方案将 `candidate_id` 与 `selection_reason` 作为采纳依据，源码折叠区逐字显示 `source_diff`。程序列表现入口为 `/projects`，Profile 现入口为 `/admin/models`。

| 任务详情消费点（本工作目录） | 接线原文 |
|---|---|
| [TaskWorkspace.tsx:158](../../web/src/pages/optimization/TaskWorkspace.tsx#L158) | `<GlassPanel`，标题为 RSI 进化圆环 Evolution Ring |
| [TaskWorkspace.tsx:174](../../web/src/pages/optimization/TaskWorkspace.tsx#L174) | `<GlowRing label="事件回放" size={112} tone="blue" status={replayStatus}` |
| [FinalPlanSummary.tsx:40](../../web/src/pages/optimization/FinalPlanSummary.tsx#L40) | `<EvidencePanel title="采纳依据" loading={false} hasMore={false} evidence={adoption.evidence} />`（由 `TaskWorkspace.tsx:253` 的 `<FinalPlanCard>` → `FinalPlanCard.tsx:122` 的 `<FinalPlanSummary>` 接入） |
| [TaskWorkspace.tsx:459](../../web/src/pages/optimization/TaskWorkspace.tsx#L459) | `children: <DiffViewer patch={diffText} language="diff" mode="unified" loading={false} />,` |

Worker 池展开资源栏时，`<TickDial label="可用 CPU 快照" unit="核" min={0} max={total} ticks={total}` 使用 `GET /api/v1/workers` 返回的 `resources.cpu_total`，每格一核，亮格取 `cpu_available`。该数值来自 Worker Manager 考虑租约后记录的资源快照。资源栏保留 CPU 和内存原始计数，同一行显示 Worker 状态和上次心跳。缺少总量、读数无效或可用量超出总量时不点亮刻度。该页独立于环境和 Agent 登记页。[WorkerPoolsPage.tsx:33](../../web/src/pages/resources/WorkerPoolsPage.tsx#L33)

鉴权后从治理菜单进入 `/components`。页首显示「组件陈列，不是业务数据」。场景选择器切换五组件的加载、空、未知和有效输入。调节读数、编辑两版文本或切换 Diff 布局可改变预览。输入保存在本页 React 状态。TickDial 另含长读数与极值读数预览、GlowRing 另含原值预览，三者仅在有效输入场景渲染，切到已知为空/来源未知/加载中时不出现。中心字号以内联 style 按长度缩小（计入 1px 字距），超过 12 字符时用 `textLength=144` + `lengthAdjust=spacingAndGlyphs` 把完整原文约束在可视区；`initialScenario`/`initialAfter` 允许以指定初值渲染同一页面，供整页渲染用例使用。[App.tsx:84](../../web/src/App.tsx#L84) · [AppLayout.tsx:87](../../web/src/layout/AppLayout.tsx#L87)

## 视觉取值与边界

下表节号指向唯一视觉基线，业务触发条件取自 §12 页面索引。[web-visual-baseline.md](../design/frontend/web-visual-baseline.md) · [页面设计索引 §6](../design/pages/README.md#6-动画触发总表)

| 项目 | 使用规则 | 视觉基线 |
|---|---|---|
| 色彩 | 使用 chartColors 和主题文字、边框色。蓝为运行、绿为完成、橙为警告、红为失败、灰蓝为未提供。业务状态标签沿用 StatusTag。 | §1、§2.1–2.4、§11 |
| 面板 | 背景 rgba(13,20,34,.72)，1px 次级边框，圆角 12px，内边距 12px 14px，背景模糊 6px。标题 12px、字距 1px、uppercase。 | §5.1、§5.2、§5.4 |
| 字体 | 继承应用字体栈，数值、命令、Hash、行号和代码使用 .mono。环心 36px/700，环心副标题 10px。 | §6、global.css |
| SVG | 实例独立 filter id，stdDeviation=3.2，区域 x/y=-80%、width/height=260%，发光副本叠加清晰轮廓。 | §3.1 |
| 动效 | 实际推进才使用 1.4s linear infinite，空环呼吸 1.5s，面板加载扫光 2.8s，交互过渡 160ms。基线另有 .2s 的气泡过渡。 | §4、§11 及页面设计索引 §6 |

本期范围为组件、任务详情和 Worker 池的接线、鉴权陈列和 FE0-T 的第五组测试。StageRings 继续展示阶段节点数、接线状态和专用刻度，两个环共用系统动效偏好。3D 和星图改造、业务数据生产、后端/API 以及 A 阶段页面由各自阶段负责。

测试入口为 `web/` 下的 `npm run test:components` 和 `npm test`。第五组复用已有 esbuild，在内存中打包后将退出码传给汇总入口。用例包含组件四态、渲染判定、减少动效、两侧行还原、消费方空串保留及首组/末组失败的调度对照。仓库计划记载的执行者为人工调用；本机已运行 `npm test`（96/96）、`npm run build`、27 项组件变异与 Chrome 三页验收（`/components`、`/resources/workers`、任务工作台）。生产 CSS 的中心文本几何由 `npm run verify:center-bounds`（`web/tests/centerBounds.cjs`，需 `PLAYWRIGHT_CORE`/`CHROME_PATH`/`BASE_URL`）对长读数、极值读数与 GlowRing 两层分别断言完整原文、`width>0`、`x>=0`、`x+width<=160`；仅撤回前景层适配时该入口必须失败。，报告见 `docs/governance/fe0-components-acceptance.md`。
