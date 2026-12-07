# RSI 前端视觉风格基线

> 用途：补齐需求文档 §12 缺失页面前的**视觉规范基线**。新页面照本文取值即可无缝融入，不需要重新设计。
> 本文只做只读分析，未改动任何代码。
> 分析对象：`web/src/theme.ts`、`web/src/styles/global.css`、`EvolutionStarMap.tsx`(1413行)、`EvolutionRing.tsx`(658行)、`PlanetSphereGL.tsx`(1484行)、`StageRings.tsx`、`pages/` 全部 27 个页面。

---

## 0. 一句话结论

**这个产品的视觉语言不是「随意做的科技感」，而是一套有单一权威源、有复用范式、有诚实原则的封闭体系。** 三件事决定了新页面该长什么样：

1. **唯一权威 token 源是 `web/src/theme.ts`**（`rsiTheme` + `chartColors` + `statusColorMap`），配合 `styles/global.css` 的 7 个工具类。所有页面都已被它统一成深色底，**新页面不需要引入任何新色值**。
2. **已有「新组件如何接入既有视觉语言」的范本 —— `StageRings.tsx` 的头注释**。它逐条列出了该复用哪些手法（发光弧/流动光效/呼吸脉冲/中心大字/气泡/面板），并写明「复用产品已有的手法，不另起一套」。补页面时照它的做法走，比照三个大组件抄更省事。
3. **项目有硬性的「诚实原则」，优先于「好看」**：不造假数据、不画假进度、拿不到数据留空标「—」、空环不画流动光效。任何「科技感」手法都不得暗示不存在的进度。

---

## 1. 权威 token 源

| 源 | 定义了 | 用法 |
|---|---|---|
| `web/src/theme.ts` → `rsiTheme` | antd 全局主题：色彩、圆角、字体、Layout/Menu/Card/Table 的分区背景 | `<ConfigProvider theme={rsiTheme}>`，页面不重复定义容器底色 |
| `web/src/theme.ts` → `chartColors` | ECharts 统一配色 10 色 | 所有图表必须用它，不写字面色值 |
| `web/src/theme.ts` → `statusColorMap` | 40+ 业务状态 → 颜色 | 状态一律走 `StatusTag`，不页面内自建映射 |
| `web/src/styles/global.css` | 7 个工具类 + 滚动条 + 全局底色 | `.page` `.page-title` `.page-subtitle` `.metric-value` `.metric-label` `.mono` `.agent-event` |
| 组件内局部常量 | `EvolutionRing.COLORS`、`StarMap.PANEL_STYLE` / `RING_PALETTE` / `ROLE_COLORS`、`StageRings.TONE` | 组件私有，**新页面优先复用 theme，其次抄这些值，禁止发明** |

**已经存在的轻微漂移（新代码不要再增加）**：全仓共 **50 个不同 hex 色值**，其中 `#ff4d4f`（antd 默认红，与 `#ef4444` 冲突）、`#e2e8f0`、`#475569`、`#94a3b8`、`#0b1220`、`#0b1120` 属于一次性取值，不在体系内。新页面只允许使用 §2 表里的值。

---

## 2. 配色体系

### 2.1 背景层级（由深到浅，共 6 层）

| 层 | 值 | 用途 |
|---|---|---|
| 最深（3D 画布） | `#03060d` | `PlanetSphereGL` 场景背景 |
| 页面底 | `#0b0f1a` | `html/body/#root`、`colorBgBase`、`Layout.bodyBg` |
| 侧栏/顶栏 | `#0d1220` | `Layout.siderBg` / `headerBg` / `Menu.darkItemBg` |
| 卡片容器 | `#121a2b` | `colorBgContainer`、`Card`、`Table` 背景 |
| 抬升面板 | `#182238` | `colorBgElevated`、`Table.headerBg` |
| 内嵌凹槽 | `#0f172a` | 事件流/明细的嵌入块（`TaskWorkspace` 内联） |
| 玻璃面板 | `rgba(13,20,34,0.72)` | `PANEL_STYLE` —— **新页面「有科技感」的关键一层** |

`EvolutionStarMap` 的外层容器另有一条招牌渐变（值得照抄）：

```
background: radial-gradient(1200px 600px at 50% -10%, #14213c 0%, #0b1120 45%, #070b14 100%)
box-shadow: inset 0 0 90px rgba(29, 78, 216, 0.12)
border-radius: 16px; border: 1px solid #1a2540
```

### 2.2 边框色（4 档）

| 值 | 用途 |
|---|---|
| `#1a2540` | **次级边框，最常用**：面板、卡片、分隔线（`colorBorderSecondary`） |
| `#22304d` | 主边框（`colorBorder`）、`COLORS.border` |
| `#16203a` | 圆环轨道底（`EvolutionRing` 轨道） |
| `#1b2740` / `#2c3e63` | 未开始节点的填充 / 描边（`COLORS.pending` / `pendingStroke`） |
| `#1e3a5f` | 细滚动条滑块（面板内 4px 滚动条） |

### 2.3 文字色阶（4 级，**只用这 4 个**）

| 级 | 值 | 用途 | 字号配对 |
|---|---|---|---|
| 主 | `#e6edf7` | 标题、数值、正文重点 | 15–36px |
| 次 | `#93a3bd` | 标签、辅助说明（`colorTextSecondary`） | 11–13px |
| 弱 | `#64748b` | 提示、caption、单位（`colorTextTertiary`） | 10–11px |
| 反白 | `#cbd5e1` | 列表模式正文（`EvolutionRing` 气泡内） | 11.5px |

### 2.4 强调色的**语义分工**（这是最容易用错的地方）

| 色 | 值 | 语义（唯一） | 出现处 |
|---|---|---|---|
| 青（主强调） | `#22d3ee` / `#38bdf8` | **活跃/链路/仅定义/探索中** —— 产品标志色 | 图标渐变块、实时点、`DISCOVERING`/`BUILDING`、`declared` |
| 蓝 | `#3b82f6` | **运行中 / 主操作**（`colorPrimary`） | `RUNNING`/`OPTIMIZING`/`EXPERIMENTING`、主按钮 |
| 绿 | `#22c55e` | **完成 / 已接线 / 有资格** | `COMPLETED`/`ACCEPTED`、`ok`、流动光效起点 |
| 橙 | `#f59e0b` | **警告 / 未接线 / 待审批 / 暂停** | `PAUSED`/`WAITING_APPROVAL`/`BUDGET_EXCEEDED`、`unwired` |
| 红 | `#ef4444` | **失败 / 错误 / 脏** | `FAILED`/`REJECTED`/`ENVIRONMENT_UNSTABLE`、`error` |
| 紫 | `#a78bfa` | **分析/规划/AI 角色** | `ANALYZING`/`PLANNING`、`planner` 角色、3D 轮光 |
| teal | `#2dd4bf` | **评价/迭代/有效** | `EVALUATING`/`ITERATING`/`VALID` |
| 粉 | `#f472b6` | **仅用于多任务区分色**（`RING_PALETTE` 第 5 色） | 星图任务线、不要在别处用作语义色 |
| 灰蓝 | `#64748b` | **未提供 / 无关 / 已禁用** | `unsupported`、`CANCELLED`、`DOMINATED` |

任务区分调色板（星图每任务一线，按首次出现顺序取色并长期记住）：
`['#38bdf8', '#a78bfa', '#2dd4bf', '#f59e0b', '#f472b6']`

角色色：`planner #a78bfa`、`analyst #22d3ee`、`system`（其余回落 `#64748b`）

---

## 3. 发光 / 霓虹手法（可直接照抄）

### 3.1 SVG 发光弧（**最核心手法**，新环形图必须用这个参数）

```jsx
<filter id="evo-glow" x="-80%" y="-80%" width="260%" height="260%">
  <feGaussianBlur stdDeviation="3.2" result="blur" />
  <feMerge>
    <feMergeNode in="blur" />
    <feMergeNode in="SourceGraphic" />
  </feMerge>
</filter>
```

参数固定：`stdDeviation="3.2"`、过滤器区域 `-80% / 260%`（区域必须放大，否则发光被裁掉）。`EvolutionRing.tsx:365` 与 `StageRings.tsx` 用的是同一组值。

**中心大字的霓虹描边**：先画一遍模糊副本，再盖上清晰字（`StageRings` 的做法），比 `text-shadow` 在 SVG 里更稳。

### 3.2 CSS 发光（按用途分档）

| 用途 | 值 |
|---|---|
| 图标块外发光 | `box-shadow: 0 0 18px rgba(56,189,248,0.35)` |
| 小状态点发光 | `box-shadow: 0 0 6px ${color}`（8px 点）/ `0 0 5px ${color}`（5px 点） |
| 浮起气泡（3D） | `box-shadow: 0 0 14px rgba(34,211,238,0.16)` + `border: 1px solid rgba(34,211,238,0.42)` |
| 面板投影 | `0 10px 26px rgba(2,8,20,0.55)`（`EvolutionRing`）/ `0 14px 34px rgba(2,8,20,0.72)`（`StageRings`） |
| 卡片 hover 环 | `0 0 0 1px ${accent}33, 0 8px 24px rgba(2,8,20,0.45)` |
| 容器内侵光 | `inset 0 0 90px rgba(29,78,216,0.12)`～`0.16` |

规律：**发光色 = 该元素语义色的 rgb 版本，透明度 ≤ 0.55**；投影一律用「近黑蓝 `rgba(2,8,20,*）`」而不是纯黑。

### 3.3 3D 场景三点光配方（`PlanetSphereGL`，新 3D 场景照抄）

| 光 | 参数 | 作用 |
|---|---|---|
| 环境光 | `AmbientLight(0x2c4066, 0.45)` | 暗蓝底色，避免全黑 |
| 主光（青） | `PointLight(0x22d3ee, 55, 40, 2)` | 前上方，产品标志色 |
| 轮光（紫） | `PointLight(0xa78bfa, 45, 40, 2)` | 侧逆，制造轮廓 |
| 核心光（青） | `PointLight(0x22d3ee, 9, 12, 2)` | 贴近球体，制造内透 |
| 球体材质 | `color 0x122a4a`、`emissive 0x0a1c33`、`specular 0x255f7c` | —— |
| 背景 | `0x03060d` | 比页面底更深 |
| 辉光 shader | `uColor = 0x2fd0ec` | —— |

渲染参数：`antialias: true`、`setPixelRatio(min(devicePixelRatio, N))`。

---

## 4. 动效清单（全部有出处，不要自创时长）

| 名称 | 定义 | 时长/缓动 | 语义 |
|---|---|---|---|
| `evo-flow-move` | `stroke-dashoffset: 52 → 0` | `1.4s linear infinite` | **正在推进**（不可用于空环/未开始） |
| `starMapGlint` | `translateX(-120%) → 320%` | `2.8s linear infinite` | 扫光/待命 |
| `starMapLive` | `opacity 1→0.35`、`scale 1→0.86` | `1.5s ease-in-out infinite` | 实时连接心跳 |
| SVG 脉冲光圈 | `<animate attributeName="opacity">` | 同呼吸 | 当前节点 |
| 卡片 hover | `border-color / box-shadow / transform` | `160ms ease` + `translateY(-2px)` | 可点击反馈 |
| 气泡出现 | `opacity / transform / border-color` | `.2s ease` | 3D 悬停气泡 |
| 流动线禁用 | `@media (prefers-reduced-motion)` → `animation: none` | —— | **必须写**（`StageRings` 已有） |

「流动 = 正在推进」是硬绑定：空环/无数据**不画流动光效**，只用呼吸脉冲表示「空转待建」。

---

## 5. 面板样式与圆角阶梯

### 5.1 玻璃面板（`PANEL_STYLE`，新页面首选容器）

```js
const PANEL_STYLE = {
  background: 'rgba(13, 20, 34, 0.72)',
  border: '1px solid #1a2540',
  borderRadius: 12,
  padding: '12px 14px',
  backdropFilter: 'blur(6px)',
};
```

### 5.2 面板标题（小写字母间距 + 大写字形）

```jsx
<span style={{ fontSize: 12, letterSpacing: 1, color: '#93a3bd', textTransform: 'uppercase' }}>
  {text}
</span>
```

### 5.3 气泡 / 明细卡（左侧彩条是关键识别特征）

```js
{
  padding: '9px 11px 10px',
  background: '#182238',
  border: '1px solid #22304d',
  borderLeft: `3px solid ${currentColor}`,   // ← 语义色竖条
  borderRadius: 8,
  boxShadow: '0 10px 26px rgba(2, 8, 20, 0.55)',
}
```

### 5.4 圆角阶梯

| 值 | 用途 |
|---|---|
| 4px | 极小的行内标记、刻度短条 |
| 6px | 3D 悬停气泡（最小浮层） |
| **8px** | **antd 全局 `borderRadius`**、气泡、内嵌块 |
| 10px | 统计小卡 `StatChip`、图标块 |
| 12px | 玻璃面板 `PANEL_STYLE` |
| 14px | 局部容器 |
| 16px | 页面级大容器（星图外壳） |

### 5.5 滚动条

全局 8px，滑块 `#22304d`，hover `#2c3e63`，轨道透明；面板内部用 4px，滑块 `#1e3a5f`，`border-radius: 2px`。

---

## 6. 字体层级

字体栈：`-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', Helvetica Neue, Arial, sans-serif`；等宽走 `.mono`（`SF Mono / JetBrains Mono / Fira Code / Menlo / Consolas` + `tabular-nums`）。

| px | 用途 |
|---|---|
| 36 | 环形图中心大数（`fontWeight 700, letterSpacing 1`） |
| 26 | `.metric-value` 指标卡数值 |
| 19–20 | 区块标题（星图标题 19、指标 chip 数值 19） |
| 18 | `.page-title` |
| 15 | 圆形图标内的数字/品牌名 |
| 14 | 节点代号（`StageRings` `datum.code`，700） |
| **13** | **antd 全局 `fontSize`**，正文基准 |
| 12 | 面板标题（uppercase + letterSpacing 1）、`StatChip` 标签 |
| 11.5 | 明细行、状态色调文字 |
| 11 | caption、hint、单位 |
| 10.5 | 微文案、3D 气泡主行 |
| 10 | 环心副标题（`letterSpacing 2.2`） |
| 9.5 | 等宽事实串（最小值，仅 `.mono`） |

**工具类**：`.page` 间距 `20px 24px`；`.page-title` 18/600/`#e6edf7`；`.page-subtitle` 13/`#93a3bd`，下边距 20px；`.metric-value` 26/600/`tabular-nums`；`.metric-label` 12/`#93a3bd`。

---

## 7. 降级策略（有 3D 的页面必须照这个范式）

`PlanetSphereAuto.tsx` 定义了运行时选择规则，**新页面引入 3D 时不要绕过它**：

1. `localStorage['rsi.viz.renderer'] === 'canvas'` → 强制 Canvas 2D（用户手动降级）；
2. `=== 'gl'` → WebGL 可用则用 three.js；
3. 未设置 → WebGL 可用则 three.js，否则 Canvas 2D；
4. 运行期抛错（context lost / shader 编译失败）→ 自动回落 Canvas 2D，本次会话内不再重试。

关键约束：three.js **懒加载**（`React.lazy`，不进首屏包）、加载期与降级路径都用 Canvas 2D 版兜底、**永不白屏**、对外 Props 逐字段一致（调用方可无感替换）。

---

## 8. 页面「有科技感 / 朴素」分类

判定依据：是否引入自定义视觉组件（StarMap / PlanetSphere / EvolutionRing / StageRings / EChart）+ 是否有渐变/发光/玻璃面板。

### 8.1 有科技感（3 个）

| 页面 | 行数 | 用的东西 | 为什么算 |
|---|---|---|---|
| `overview/OverviewPage.tsx` | 287 | `EvolutionStarMap` + 可点击 `StatCard`（hover 发光环 + `translateY(-2px)`） | 星图是用户认可的视觉基准；指标卡有 accent 环与微动效 |
| `optimization/TaskWorkspace.tsx` | 831 | `EvolutionRing` + `StageRings` + `EChart`×6 + `MarkdownSummary` + `StatusTag` | 发光圆环 + 四阶段进度环 + 图表，是视觉最重的一页 |
| `projects/ProjectsPage.tsx` / `projects/ProgramPage.tsx` | 499 / 405 | 多 Card + `StatusTag` + 台账表格 | 介于两者之间：容器有层次、状态有色，但没有发光元素 |

### 8.2 朴素（24 个，统一形态：`.page` + antd `Table` + 无 accent）

**纯表格页（0 个渐变/发光）**

`admin/`：`IntegrationsPage`、`ModelProfilesPage`、`OrganizationsPage`、`RolesPage`、`SettingsPage`、`UsersPage`
`governance/`：`ApprovalsPage`、`AuditLogsPage`、`PluginRegistryPage`
`knowledge/`：`HistoryPage`、`IssuesPage`、`PatternsPage`、`MetaStrategiesPage`
`optimization/`：`CandidatesPage`、`ExperimentsPage`、`ResultsPage`、`TasksPage`
`resources/`：`ArtifactStoragePage`、`QuotasPage`、`WorkerPoolsPage`

**简单容器页**

`LoginPage`（单个 380px Card）、`ForbiddenPage`、`PlaceholderPage`、`projects/ProgramFormDrawer`（纯表单抽屉）

### 8.3 结论

**27 个页面里只有 1 个（OverviewPage）真正用上了招牌视觉组件，1 个（TaskWorkspace）用上了圆环系。** 也就是说「有科技感」目前只发生在**两个高频页面**上，其余 24 个是标准 antd 台账。这不是缺陷 —— 台账页本来就该朴素可扫读 —— 但意味着**新页面若想「融入」，必须先决定自己属于哪一类**，而不是默认走台账样式然后被评价为「朴素」。

---

## 9. 朴素页面的最小改造配方（5 条，成本极低）

若某个新页面需要「有科技感」但不需要 3D，照这 5 条改即可，不需要新组件：

1. **容器**：`<div className="page">` → 外层套 `PANEL_STYLE`（玻璃面板 + blur），标题改成 uppercase + `letterSpacing 1` 的面板标题。
2. **数字**：所有数值/ID/哈希加 `className="mono"`（等宽 + `tabular-nums`），字号提到 19 或 26。这一步的视觉收益最大。
3. **状态**：一律用 `<StatusTag>`（自动取 `statusColorMap`），不要手写 `Tag color="blue"`。
4. **可点击卡片**：加 hover 的 `0 0 0 1px ${accent}33` 环 + `translateY(-2px)` + `160ms ease`。
5. **页面头部**：加一个 38×38、`borderRadius 10`、`linear-gradient(135deg,#1d4ed8,#0ea5e9)`、`box-shadow 0 0 18px rgba(56,189,248,.35)` 的图标块（照搬星图标题块）。

---

## 10. 6 个缺失页面的视觉方案判断

前提：需求文档 §12 的 10 个页面里，已有路由的只有 §12.1（程序列表）、§12.4（模型 Profile）、§12.9/§12.10（任务创建/详情）。以下 6 个**没有任何路由**。

| 需求 | 页面 | 视觉语言 | 一句判断 |
|---|---|---|---|
| §12.2 | 环境管理页 | **表格为主 + 霓虹边框 + 行内迷你刻度环** | 环境是台账（几十上百行），星图会把它们糊成一团；但「依赖基线状态/推荐工作点」是**进度类**信息，每行配一个 `StageRings` 的迷你刻度环（`RingTicks` 同款小圆点）最合适，容量曲线用 `EChart` 弹层 |
| §12.3 | Agent 管理页 | **表格为主 + 状态点 + 霓虹边框（允许最朴素）** | 这是纯配置台账（名称/类型/入口/白名单/路径），**没有「过程」可可视化**。硬加 3D 就是装饰性动画。做到 §9 的 5 条即可，不要更多 |
| §12.5 | 探索页 | **圆环式（主）+ 表格（页签内）—— 6 个里最该做视觉重头戏的一页** | 「探索」本身就是一个扫描/推进过程，与 `EvolutionRing` 的「绕圈推进」语义同构。中心大字 = 已发现条目数，环上刻度 = 探索目标，当前节点气泡 = 正在探测的维度；「拓扑」页签天然适合星图 |
| §12.6 | 测试审核页 | **表格为主 + 双栏 Diff + 霓虹边框** | 审核页的产出是**决策**，可视化不能盖过证据文本（否则人会按颜色而不是按证据点确认）。需要的是「门禁状态条」（是否设为正确性门禁）+ 版本比较的双栏差异，用色阶 Tag 标注差异类型即可 |
| §12.7 | 契约页 | **圆环式（契约完整度）+ 页签表格** | 19 个页签各自的填充状态（已填/缺失/不适用）正好是一个环形刻度盘，这是**唯一**能在首屏回答「这份契约还缺什么」的图形；FROZEN 用「冰封」表达：边框换 `#2c3e63`、整体降饱和度、加锁图标、禁用的编辑按钮 |
| §12.8 | 基线页 | **图表为主（唯一「图表优先」的一页）** | 5 类基线里，资源/性能/依赖能力的核心都是**容量曲线 + 推荐工作点**，这是纯图表内容（折线/散点 + `markLine` 标推荐点），表格只是列表。用 `chartColors`，不新增色值 |

**排序建议**（视觉投入从高到低）：探索页 > 契约页 > 基线页 > 环境管理页 > 测试审核页 > Agent 管理页。

---

## 11. 硬约束（新页面必须遵守）

1. **不新增色值**。只用 §2 表内的值 + `theme.ts` 的三个导出。需要新语义色时先改 `statusColorMap`，不在页面里硬编码。
2. **不画假进度**。拿不到数据留空标「—」，不用 0% 冒充；空环不画流动光效（`StageRings` 头注释已把这条定为项目硬规则）。
3. **流动光效 = 正在推进**，不得用作装饰。呼吸脉冲才是「待命/空转」。
4. **不引入第二套动效时长**。只用 §4 的 1.4s / 2.8s / 1.5s / 160ms / .2s。
5. **3D 必须走 `PlanetSphereAuto` 的选择逻辑**（懒加载 + Canvas 2D 兜底 + 永不白屏），不允许页面直接 import `PlanetSphereGL`。
6. **`prefers-reduced-motion` 必须处理**，环形/流动类组件要能关掉动画。
7. **状态一律 `StatusTag`**，不在页面内自建状态→颜色映射（现在 `PluginRegistryPage` 的 `STATUS_DOT_COLOR` 与 `StageRings.TONE` 已是两套局部映射，不要再加第三套）。
