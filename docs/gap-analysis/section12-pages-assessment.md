# §12 缺失页面的后端就绪度评估

> 评估日期：2026-12-07
> 需求依据：`docs/RSI程序自动接入与契约驱动自进化需求文档.md` §12（要求 10 个页面，实际 4 个）
> 方法：逐一对照 `cmd/rsi-web/main.go` 的真实路由表

---

## 0. 结论摘要

**6 个缺失页面里，只有 2 个后端已就绪，其余 4 个缺端点。**

| § | 页面 | 后端就绪度 | 建议 |
|---|---|---|---|
| 12.2 | 环境管理页 | ❌ **零端点** | 暂缓（要先建 Environment 模型 + API） |
| 12.3 | Agent 管理页 | 🟡 **部分就绪**（`/adapters` 有，Agent 注册无） | 可做「Adapter 管理」，但那是另一个东西 |
| 12.5 | **探索页** | 🟡 **部分就绪**（`/programs/:id/discovery-report` 有） | **第一批候选** |
| 12.6 | 测试审核页 | ❌ **零端点** | 暂缓（要先做测试状态机，§7 完全未实现） |
| 12.7 | **契约页** | 🟡 **部分就绪**（`build-spec` 有，无契约 CRUD/冻结/解冻） | **第一批候选**，但需补端点 |
| 12.8 | 基线页 | ❌ **零端点** | 暂缓（要先建 BaselineJob） |

---

## 1. 后端路由核实（真实路由表）

`cmd/rsi-web/main.go` 认证后的 API 路由共 40 条，与 6 个页面相关的：

### 与环境管理相关
```
（无）
```
**零端点。** 没有 `/environments`、没有 Environment 模型。需求 §3.2 定义的 `Environment` 对象（CPU/内存/磁盘/网络/超时/Secret 引用）在代码里没有对应的 CRUD。

### 与 Agent 管理相关
```
GET    /adapters
POST   /adapters
GET    /adapters/:id
POST   /adapters/:id/enable
POST   /adapters/:id/disable
POST   /adapters/upload
```
**有 Adapter 管理，但没有 Agent 管理。** 两者不同：
- **Adapter** = 语言/领域适配器插件（Go/C++/Java…）
- **Agent** = 本地 Coding Agent 运行时（Claude Code 之类，需求 §1 的「本地 Agent Runtime」）

需求 §12.3 要的是后者（注册、连接测试、能力、工作区、白名单、网络策略）。**这些全无。**

### 与探索页相关
```
GET /programs/:id/discovery-report
GET /access/plan                    ← 说明性接口（24 节点的 implemented/wired），非真实探索数据
```
**部分就绪。** `discovery-report` 是真实数据（探测结果），但：
- 只有「读」，没有「开始/停止/重新探索」
- `access/plan` 是静态说明（`wired: false`），不是运行时状态

需求 §12.5 要的「开始/停止/重新探索、预算、模型 Profile、补充信息请求、结果页签」**大部分无端点**。

### 与测试审核相关
```
（无）
```
**零端点。** 而且 §7 的测试四态机（`MODEL_PROPOSED → EXECUTION_VERIFIED → REVIEW_PENDING → APPROVED`）在代码里**完全未实现**（已核实：三符号零命中）。

**没有状态机就没有审核页** —— 页面要显示的「待审核」状态根本不存在。

### 与契约页相关
```
GET  /programs/:id/build-spec
POST /programs/:id/build-spec
POST /programs/:id/component/:op
```
**部分就绪。** 有 build-spec（构建规格），但需求 §3.4 的完整契约包含 10 项（程序画像、环境资源、依赖 Hash、构建部署启停健康检查、参数清单、**参数 Renderer**、测试正确性 Benchmark 指标、依赖能力基线、回滚流程、组件拓扑）。

**没有契约 CRUD、没有冻结端点、没有解冻端点**（解冻已确认零实现）。

### 与基线页相关
```
（无）
```
**零端点。** `BaselineJob` 零命中（已核实）。

---

## 2. 视觉定位复核

`docs/design/frontend/web-visual-baseline.md` 给出的定位，复核后**全部仍成立**：

| 页面 | 原定位 | 复核 |
|---|---|---|
| 探索页 | 圆环式（唯一该做重头戏） | ✅ 成立。探索＝扫描推进，与 `EvolutionRing` 语义同构 |
| 契约页 | 圆环显示完整度 + 页签表格 | ✅ 成立。10 项契约的填充状态就是环形刻度盘，首屏能答「还缺什么」 |
| 基线页 | 图表为主 | ✅ 成立。容量曲线 + `markLine` 推荐工作点 |
| 环境页 | 表格 + 行内迷你刻度环 | ✅ 成立（几十上百行，星图会糊成团） |
| 测试审核页 | 表格 + 双栏 Diff | ✅ 成立（产出是决策，可视化不能盖过证据文本） |
| Agent 页 | 表格 + 状态点（允许最朴素） | ✅ 成立（纯配置台账，无过程可可视化） |

**补充一条**：契约页用圆环显示「10 项完整度」比探索页更贴切 —— 它是静态完整性，不是过程推进。所以契约页的环应该**不流动**（按项目硬规则：流动＝正在推进）。

---

## 3. 可复用资产

| 资产 | 位置 | 可复用点 |
|---|---|---|
| 设计 token | `web/src/theme.ts` | `rsiTheme` / `chartColors`（10色）/ `statusColorMap`（40+状态→色） |
| 发光环手法 | `EvolutionRing.tsx:365-390` | `feGaussianBlur stdDeviation="3.2"` + `evo-flow-move` 关键帧 |
| 迷你环 | `StageRings.tsx`（工作区，未提交） | 104px 圆环 + `RingTicks` 刻度 + 呼吸脉冲 |
| 3D 星球 | `PlanetSphereAuto.tsx` | 懒加载 + Canvas 兜底（**不许直接 import `PlanetSphereGL`**） |
| 图表 | 各页面 echarts | 基线页的容量曲线直接复用 |

**面板样式**（`web-visual-baseline` 提取）：
```
rgba(13,20,34,.72) + 1px #1a2540 + radius 12 + backdrop-filter blur(6px)
```

---

## 4. 建议实施顺序

### 第一批（建议先做这 2 个）

#### 1️⃣ 契约页（§12.7）—— 优先级最高

**理由**：
- 需求 §14 验收标准**直接点名**：「可人工确认、拒绝和冻结」+「只能由授权用户手动解冻」+「解冻创建新版本并保留历史」
- 原则 9/10 是「**不可违反**」级
- **解冻代码零实现** —— 这是整个需求里唯一一个「完全没做且属于不可违反级」的项
- 后端部分就绪（`build-spec` 已有），缺的是契约 CRUD + 冻结/解冻端点

**要动**：
```
后端（需先补）：
  internal/controlplane/contract_handler.go  ← 新建（CRUD + freeze + unfreeze）
  internal/model/contract.go                 ← 契约模型（或复用 CorrectnessContract 扩展）
  cmd/rsi-web/main.go                        ← 注册 /contracts 路由
前端：
  web/src/pages/contracts/ContractsPage.tsx  ← 列表
  web/src/pages/contracts/ContractDetail.tsx ← 详情（10 项完整度圆环 + 页签）+ 冻结/解冻
  web/src/api/client.ts                      ← 新增契约 API
```

**注意**：解冻必须「填原因 + 创建新版本 + 保留历史」，这三条是原则 10 的硬要求，不能简化成「把状态改回去」。

#### 2️⃣ 探索页（§12.5）

**理由**：
- 需求 §14 **直接点名**：「所有探索证据可查看和重放」
- `discovery-report` 端点已存在，有真实数据可读
- 视觉上是「唯一该做重头戏」的页面，能立刻改善用户对「科技感」的观感

**要动**：
```
后端（需补）：
  POST /programs/:id/discovery         ← 开始探索
  POST /programs/:id/discovery/cancel  ← 停止
  GET  /programs/:id/discovery/evidence ← 证据列表（含命令/输出/Hash/置信度）
前端：
  web/src/pages/programs/DiscoveryPage.tsx  ← 圆环 + 证据列表 + 重放入口
```

**部分就绪的风险**：`discovery-report` 现在返回什么结构要核实。如果只有「结论」没有「证据链」（命令、输出、Hash、模型说明、置信度、人工确认状态），那需求 §4.2 那句「每个发现必须保存结论、源码/配置位置、工具调用、执行命令、输出、产物 Hash、模型说明、置信度和人工确认状态」就**没有数据支撑**，页面只能显示一半。

### 暂缓的 4 个（附原因）

| 页面 | 暂缓原因 | 重启前置 |
|---|---|---|
| 环境管理页 | 零端点，Environment 模型都没有 | 先建 Environment 模型 + CRUD |
| Agent 管理页 | Agent 与 Adapter 是两个东西，Agent 零端点 | 先定义 Agent Runtime 接口 |
| 测试审核页 | **四态机完全未实现** | 先做 `MODEL_PROPOSED/EXECUTION_VERIFIED/REVIEW_PENDING/APPROVED` |
| 基线页 | `BaselineJob` 零命中 | 先建 BaselineJob |

**这 4 个不是「不值得做」，而是「做了没数据可显示」** —— 会变成空壳页面，与「不许用固定数据模拟真实功能」（AGENTS.md 规则 4）冲突。

---

## 5. 各页面「后端缺什么」清单

### 契约页
- [ ] `POST /contracts` 创建契约草案
- [ ] `GET /contracts/:id` 读详情（含 10 项完整度）
- [ ] `POST /contracts/:id/freeze` 冻结（需人工确认记录）
- [ ] `POST /contracts/:id/reject` 拒绝
- [ ] **`POST /contracts/:id/unfreeze` 解冻**（填原因 + 创建新版本）← 零实现
- [ ] `GET /contracts/:id/versions` 版本历史
- [ ] 契约模型需含 §3.4 的 10 项（当前 `CorrectnessContract` 只有正确性契约）

### 探索页
- [ ] `POST /programs/:id/discovery` 开始
- [ ] `POST /programs/:id/discovery/cancel` 停止
- [ ] `GET /programs/:id/discovery/evidence` 证据列表（需核实现有 report 结构够不够）
- [ ] 证据重放接口

### 环境管理页
- [ ] Environment 模型（CPU/内存/磁盘/网络/超时/Secret 引用）
- [ ] 全套 CRUD

### Agent 管理页
- [ ] Agent 注册 / 连接测试 / 能力查询 / 工作区 / 白名单 / 网络策略

### 测试审核页
- [ ] 测试四态机（`MODEL_PROPOSED` 等三符号零命中）
- [ ] 测试提议 / 执行验证 / 人工审核 API

### 基线页
- [ ] `BaselineJob` 模型与执行
- [ ] 容量曲线 / 推荐工作点 / 确认 / 废弃 API

---

## 6. 建议

**第一批做契约页 + 探索页。**

- 契约页解决的是「不可违反级原则完全没做」
- 探索页解决的是「验收标准点名但没页面」
- 两者后端都有部分基础，不是从零开始

**不做那 4 个，是因为它们会变成空壳页** —— 显示不了真实数据，只能编，这违反项目最核心的诚实原则。
