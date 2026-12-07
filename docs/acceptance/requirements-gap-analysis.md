# RSI 平台 · 需求差距清单与工作计划

> 基准文档：`docs/RSI程序自动接入与契约驱动自进化需求文档.md`
> 核查方式：codex 静态审查 + software-engineer 逐条 grep 复核 + software-product-manager 前端视觉基线分析
> 生成时间：2026-12-07
> **本清单的每条结论都带证据（文件:行号）。凡 codex 结论与实测不一致，以实测为准并标注。**

---

## 0. 一句话结论

**底层能力真实存在，但没有产品出口。**

- 326 个提交里，`controlplane` 被改 183 次、`adapter` 110 次，`web` 仅 18 次
- 需求 §12 要求 10 个页面，做了 4 个，**缺 6 个**（其中探索页、契约页是验收标准直接点名的）
- 设计 81 个环节（24+14+20+23），实际执行体是 `agent.go` 的约 6 步
- 27 个前端页面里，**只有 2 个**用了招牌视觉（星图、发光环），其余 24 个是标准 antd 台账

---

## 1. codex 审查的误判（必须先纠正，否则差距被严重高估）

| 符号 | codex 说 | 实测 | 证据 |
|---|---|---|---|
| `NEEDS_USER_INPUT` | 未找到 | ❌ **错。20+ 测试在跑它** | `controlplane/access_context.go:38,43`；用于节点 4/5 出口、假设可证伪 |
| `LIMITED_OBSERVATION` | 未找到 | ❌ **错** | `controlplane/discovery.go:38` |
| `BLOCKED_MISSING_BENCHMARK` | 未找到 | ❌ **错** | `controlplane/discovery_gates.go:29` |
| `BLOCKED_MISSING_CORRECTNESS` | 未找到 | ❌ **错** | `adapter/capability_profile.go:172` |
| `BLOCKED_MISSING_ROLLBACK` | 未找到 | ❌ **错** | `adapter/capability_profile.go:174` |
| `DEPENDENCY_SATURATED` | 未找到 | ❌ **错。已接线到生产判定** | `hypothesis_group.go:244`、`dispatch_boundary.go:234`、`group_decision.go:96` |
| `ParameterState`/`DECLARED`/`OBSERVED`/`VALIDATED` | 未找到 | ❌ **错。三态完整** | `controlplane/discovery_params_dependency.go:30-42` |
| `AgentPlan` / `PLAN_REJECTED` | 未找到 | ✅ **对** | 全仓零命中，仅见需求文档 |
| `Renderer`（参数渲染器） | 未找到 | ✅ **对** | Go 侧只有 `renderSections` / `renderMarkdown`（无关） |
| `BaselineJob` | 未找到 | ✅ **对** | 只有 `BaselineSample`/`Snapshot`/`Output`，无 Job 形态 |
| `MODEL_PROPOSED`/`EXECUTION_VERIFIED`/`REVIEW_PENDING` | 未找到 | ✅ **对**（但 `APPROVED` 存在，属 4 个无关枚举） | 测试审核四态机完全未实现 |
| 契约 `FROZEN`/`UNFROZEN`/`REGENERATING` | 未找到 | ✅ **对**（但存在 `PENDING/APPROVED/REJECTED` 审批态） | `freeze_contract.go:36-44`，那是**审批态**不是**冻结态** |
| produced/accepted/rejected/queued/completed/failed | 未找到 | ⚠️ **半对**：4/6 有落点 | `validation_effect.go:433-441` `WorkPoint` 含 produced/accepted/rejected/queued，**缺 completed/failed** |

**统计：10 组里 4 组完全错、2 组半对、4 组正确。**

### 1.1 与 codex 的对账结果（2026-12-07 二次核实）

把分歧逐条摆给 codex 复议，**codex 明确承认前 5 条全部错误**，第 6 条承认「半对」：

| # | codex 原结论 | 复议后 | codex 自己给的反证 |
|---|---|---|---|
| 1 | `NEEDS_USER_INPUT` 未找到 | **「我错了」** | `access_context.go:38,43`；生产使用 `fill_dependency.go:246`、`freeze_contract.go:176`、`access_orchestration.go:582`、`hypothesis_validation.go:365` |
| 2 | `LIMITED_OBSERVATION` 未找到 | **「我错了」** | `discovery.go:38` 定义，`discovery.go:225` 生产赋值 |
| 3 | 三个 `BLOCKED_*` 未找到 | **「我错了」** | `discovery_gates.go:29,188`；`capability_profile.go:172,174,198,205` |
| 4 | `DEPENDENCY_SATURATED` 未找到 | **「我错了」** | `hypothesis_group.go:244`、`dispatch_boundary.go:234`、`group_decision.go:96` |
| 5 | `ParameterState` 三态未找到 | **「我错了」** | `discovery_params_dependency.go:30,34,36,42` |
| 6 | 六字段结构未找到 | 半对（已按实测修订） | `validation_effect.go:433-440` 有 4/6，缺 completed/failed |

codex 对其漏检的解释：**「第一次漏检的具体历史命令我现在无法从会话记录还原，所以不能假装知道确切原因」**，
随后自陈可能原因（只搜了某个子包 / 把「定义存在」误判成「未接线」/ 用了过严的完整字符串 / 没追别名与消费点）。

**这条教训要记住**：codex 的「未找到」不能直接采信，必须自己 grep 验证。
本次若直接采信，差距会被高估 —— 会把 5 组**已实现**的能力写成缺失。

### 1.2 codex 保留的「未找到」结论 — 保留但降级表述

这 5 组经 codex 二次 rg 复核后仍为零命中，**我方亦独立核实为零命中**：

- `AgentPlan` / `PLAN_REJECTED`
- `Renderer`（参数渲染器）
- `BaselineJob`
- `MODEL_PROPOSED` / `EXECUTION_VERIFIED` / `REVIEW_PENDING`
- 契约 `FROZEN` / `UNFROZEN` / `REGENERATING`

**表述统一改为「未找到」而非「不存在」** —— 不排除存在于文档、测试或语义近似实现中。
其中 `FROZEN` 一项需特别注意：存在 `PENDING/APPROVED/REJECTED` 的**审批态**（`freeze_contract.go:36-44`），
那是另一套状态，不能混为一谈。

---

## 2. §14 验收标准逐条（真实状态）

### 接入

| 条目 | 状态 | 证据 | 缺什么 |
|---|---|---|---|
| 注册程序/多环境/多Agent/多模型Profile | 🟡 | `ProjectsPage.tsx`、`ModelProfilesPage.tsx` 有；环境页、Agent 页**不存在** | 环境/Agent 的 CRUD 与页面 |
| 任意 JSON 提供外部依赖 | 🟡 | `ProgramFormDrawer.tsx` | 无版本/Diff/提交人/契约Hash |
| 模型识别依赖与缺失信息 | 🟡 | `adapter/sdk.go`、`optimizer/program.go` | 无统一探索证据模型 |
| **信息不足进 NEEDS_USER_INPUT** | ✅ **已实现** | `access_context.go:38,43`，20+ 测试 | **但无 HTTP 出口，前端看不到** |
| **探索证据可查看和重放** | ❌ | 无探索页；`source_evidence.go` 只覆盖源码候选 | **验收标准点名要求，完全没有页面** |

### 契约

| 条目 | 状态 | 证据 | 缺什么 |
|---|---|---|---|
| 生成环境级契约 | 🟡 | `baseline_entry.go:285-397` | 只有 `CorrectnessContract`，无完整环境级契约 |
| 人工确认/拒绝/冻结 | 🟡 | `freeze_contract.go:36-44` `PENDING/APPROVED/REJECTED` + 节点 22 | 契约页不存在 |
| 冻结后不可修改 | ✅ | `ErrContractFrozen` | — |
| **只能由授权用户手动解冻** | ❌ **未实现** | 全仓只有 `BudgetPool.Unfreeze`（预算，非契约） | **原则 9/10 是"不可违反"级，完全缺失** |
| **解冻创建新版本并保留历史** | ❌ **未实现** | `UNFROZEN`/`REGENERATING` 零命中 | 同上 |
| 冻结契约可被多模型多任务复用 | ❓ | 有 `ContractVersion` 字段，**无复用测试证据** | 需证明"真的复用发生过" |
| 任务保存契约版本和 Hash | 🟡 | `orchestration.go:159-160`、`quad_hash.go` | 缺完整契约快照保存 |

### 依赖和基线

| 条目 | 状态 | 证据 | 缺什么 |
|---|---|---|---|
| 优化前真实依赖能力摸底 | 🟡 | `dependency_gate.go`、`baseline_entry.go:147-249` | **无独立 BaselineJob** |
| 容量曲线 + 推荐工作点 | 🟡 | `load_matrix.go`、`serve_benchmark.go:547-594` | 无持久化与确认流程 |
| 区分 produced/accepted/rejected/queued/completed/failed | ⚠️ **4/6** | `validation_effect.go:433-441` | **缺 completed / failed** |
| 未确认基线不能启动优化 | 🟡 | `create_workspace.go:40`、`dependency_gate.go` | 无全入口强校验 |
| 依赖异常时实验无效 | ✅ | `DEPENDENCY_SATURATED` 已接线到组决策 | — |
| 相同工作点比较 | 🟡 | 有门禁与 Benchmark | 全链路约束证据不足 |

### 优化

| 条目 | 状态 | 证据 | 缺什么 |
|---|---|---|---|
| 候选通过正确性/硬约束/依赖门禁 | ✅ | `candidate_prefilter.go:149-419`、`evaluator.go` | — |
| 重复实验或统计证据 | ✅ | `Engine{rounds:3}`、`statistical_engine.go` | — |
| 失败自动回滚并核对 | ✅ | N39 刚修好，`RollbackVerdict` | — |
| 只能由 Evaluator 决定 | ✅ | `optimizer/evaluator.go` | — |
| **所有命令/Diff/指标/产物可审计重放** | 🟡 | `audit_logs`、`replay` 包 | **产物侧无统一 manifest（F7 未做）** |

### 安全

| 条目 | 状态 | 证据 | 缺什么 |
|---|---|---|---|
| 只能经 Agent+Worker/Sandbox | ✅ | `worker/dispatcher.go`、`executor.go` | — |
| 读写路径/网络权限可配置 | 🟡 | `remote/permission.go` | 远端环境明确"未实现" |
| 模型不能解冻契约/改硬约束 | ✅ | `meta/llm_optimizer.go` | — |
| Secret 不进日志/契约/API | 🟡 | `secret/secret.go` | 无三类出口的完整证明 |

---

## 3. §12 十个页面（核心缺口）

| # | 页面 | 状态 | 缺什么 |
|---|---|---|---|
| 12.1 | 程序列表页 | 🟡 | 缺多类型筛选、环境/契约/任务组合筛选 |
| **12.2** | **环境管理页** | ❌ **不存在** | 环境 CRUD、Agent/Worker、资源限制、Secret、依赖 JSON、摸底按钮 |
| **12.3** | **Agent 管理页** | ❌ **不存在** | 注册、连接测试、能力、工作区、白名单、网络策略、执行记录 |
| 12.4 | 模型 Profile 页 | 🟡 | 缺 `test_generator`/`contract_generator`/`evaluator_assistant` 角色槽位、调用记录 |
| **12.5** | **探索页** | ❌ **不存在** | 开始/停止/重新探索、预算、模型 Profile、补充信息请求、结果页签、**证据查看与重放** |
| **12.6** | **测试审核页** | ❌ **不存在** | 查看/执行/确认采用/拒绝/观察项/正确性门禁、**四态机完全未实现** |
| **12.7** | **契约页** | ❌ **不存在** | 19 个页签、验证/确认/拒绝/冻结/**解冻**、Diff、关联任务 |
| **12.8** | **基线页** | ❌ **不存在** | 容量曲线、推荐工作点、统计、确认/废弃/导出 |
| 12.9 | 优化任务创建页 | 🟡 | 缺冻结契约选择、基线确认、工作点来源/容差、容量余量、饱和停止 |
| 12.10 | 优化任务详情页 | 🟡 | 缺契约/依赖/正确性/Diff/产物/模型调用/最终审计 |

**缺 5 个整页 + 4 个半成品。**

---

## 4. §4–§11 能力缺口

| 章节 | 要求 | 状态 | 关键缺口 |
|---|---|---|---|
| §4.1 | 登记预检（源码/Agent/Worker/工作区/权限/网络/Secret/资源） | 🟡 | 无统一环境级预检编排 |
| §4.2 | Agent 自动探索 11 项 | 🟡 | 实际只有 6 步；无统一发现证据对象（位置/命令/输出/Hash/置信度/人工确认） |
| §4.3 | 契约依次验证 11 步 | 🟡 | 有组件，无完整顺序执行器 |
| §4.4 | 冻结后优化 11 步 | 🟡 | 闭环存在，缺冻结 Renderer 与完整工作点 |
| **§5** | **结构化 Agent Plan**（步骤/引用/工具/超时/前置条件/成功失败条件/产物） | ❌ **未实现** | `AgentPlan` 零命中；`agent.go` 是 `Runner` 不是 Plan |
| §5 | 执行前校验 + `PLAN_REJECTED` | ❌ | 状态不存在 |
| §6 | 参数三态 DECLARED→OBSERVED→VALIDATED | ✅ **已实现** | `discovery_params_dependency.go:30-42`（但**无 HTTP 出口**） |
| §6 | 仅 VALIDATED 进搜索空间 | 🟡 | `space.go:153-191` | 无统一状态门禁 |
| **§6** | **8 类绑定 + 冻结 Renderer** | ❌ **未实现** | `Renderer` 零命中 |
| **§7** | **测试状态机 MODEL_PROPOSED→EXECUTION_VERIFIED→REVIEW_PENDING→APPROVED** | ❌ **完全未实现** | 三个状态零命中 |
| §7 | 正确性基线 + 性能统计 | ✅ | `statistical_engine.go` | — |
| §8 | **独立 BaselineJob + 容量曲线** | ❌ | `BaselineJob` 零命中 | 只有入口节点 |
| §8 | CONFIRMED 后才允许搜索 | 🟡 | 有门禁无状态模型 |
| §9 | 多组件 Pipeline 契约 | 🟡 | 23 节点路径已废弃；实际执行体仅 6 步 |
| §10 | 候选接受条件 + 异常分类 | 🟡 | 有预筛/Evaluator，缺统一接受门禁 |
| §11 | 契约/测试/优化三套状态机 | 🟡 | 优化有；**契约与测试状态机不完整** |

---

## 5. 前端视觉现状（这是"科技感缺失"的根因）

### 27 个页面的真实分类

| 类别 | 页面 | 数量 |
|---|---|---|
| **有招牌视觉** | `OverviewPage`（3D 星图）、`TaskWorkspace`（发光圆环+四阶段环+6图表） | **2** |
| **中间态** | `ProjectsPage`、`ProgramPage`（有层次和状态色，无发光） | 2 |
| **标准台账** | 其余全部（`.page` + antd Table，0 渐变 0 发光） | **23** |

### 权威 token 源

`web/src/theme.ts` 已有：`rsiTheme`（antd 全局主题）+ `chartColors`（10 色）+ `statusColorMap`（40+ 状态→色）。
**新页面一个色值都不用发明。**

全仓 50 个 hex，仅 6 个一次性漂移（`#ff4d4f` vs `#ef4444` 冲突、`#e2e8f0`、`#475569`、`#94a3b8`、`#0b1220`、`#0b1120`）。

### 6 个缺失页面的视觉定位

| 页面 | 视觉语言 | 理由 |
|---|---|---|
| §12.5 探索页 | **圆环式（主）** | 唯一该做视觉重头戏的页；探索=扫描推进，与 EvolutionRing 同构 |
| §12.7 契约页 | **圆环式（完整度）+ 页签表格** | 19 页签填充状态=环形刻度盘，首屏能答"这份契约还缺什么" |
| §12.8 基线页 | **图表为主** | 容量曲线 + `markLine` 推荐工作点 |
| §12.2 环境页 | 表格 + 行内迷你刻度环 | 几十上百行，星图会糊成团 |
| §12.6 测试审核页 | 表格 + 双栏 Diff | 产出是**决策**，可视化不能盖过证据文本 |
| §12.3 Agent 页 | 表格 + 状态点（允许最朴素） | 纯配置台账，无过程可可视化 |

**视觉投入排序：探索 > 契约 > 基线 > 环境 > 测试审核 > Agent**

### 两条硬约束（写入团队约定）

1. **流动光效 = 正在推进，不得当装饰**。空环/无数据**不画流动**（`StageRings` 已定为项目规则）
2. **3D 必须走 `PlanetSphereAuto`**（懒加载 + Canvas 兜底 + 错误回落 + 永不白屏），页面不许直接 import `PlanetSphereGL`

---

## 6. 工作计划（按需求文档优先级，不是按技术难度）

### 阶段 A：补齐"人能看见"的产品出口（P0，最高优先）

> 依据：需求文档 §15「平台实际执行并**展示证据**；**人确认**并冻结契约」——"展示"和"确认"这两半几乎没做。

| # | 任务 | 对应需求 | 工作量 |
|---|---|---|---|
| A1 | **契约页（§12.7）+ 契约解冻** | §14 原则 9/10（不可违反级） | 契约页 3d + 解冻后端 2d |
| A2 | **探索页（§12.5）** | §14「所有探索证据可查看和重放」 | 4d（含证据接口） |
| A3 | 探索证据统一结构（位置/命令/输出/Hash/模型说明/置信度/人工确认） | §4.2 | 2d |
| A4 | 基线页（§12.8） | §8 | 3d |
| A5 | 环境管理页 + Agent 管理页（§12.2/12.3） | §14「多环境、多 Agent」 | 各 2d |

**阶段 A 合计约 16 人日**，且**大部分能力后端已有，主要是读接口 + 页面**。

### 阶段 B：补状态机缺口（P1）

| # | 任务 | 对应需求 | 工作量 |
|---|---|---|---|
| B1 | 测试审核四态机 `MODEL_PROPOSED→EXECUTION_VERIFIED→REVIEW_PENDING→APPROVED` + 测试审核页 | §7 + §12.6 | 4d |
| B2 | 契约状态机 `FROZEN/UNFROZEN/REGENERATING` + 版本化 | §11 + 原则 10 | 2d |
| B3 | `WorkPoint` 补 `completed`/`failed` | §14 依赖基线 | 1d |
| B4 | 状态码收口（`BLOCKED_*` 目前分散在 2 个包、2 种声明方式） | 工程卫生 | 1d |

**阶段 B 合计约 8 人日。**

### 阶段 C：补结构性缺失（P2）

| # | 任务 | 对应需求 | 工作量 |
|---|---|---|---|
| C1 | 结构化 `AgentPlan` Schema + `PLAN_REJECTED` | §5 | 3d |
| C2 | 参数 Renderer 抽象 + 冻结 | §6 | 3d |
| C3 | 独立 `BaselineJob` | §8 | 3d |
| C4 | ② 假设层 14 节点（现只有 6 个空常量） | 设计文档 | 6d |
| C5 | ③ 候选层 20 节点（现无节点化） | 设计文档 | 8d |

**阶段 C 合计约 23 人日。** C4/C5 需先回答「相比 `agent.go` 6 步，多解决什么真实问题」，否则不该做。

### 阶段 D：视觉统一（可与 A/B 并行）

| # | 任务 | 工作量 |
|---|---|---|
| D1 | 5 条最小改造配方（玻璃面板 / `.mono` 数字 / StatusTag / hover 光环 / 渐变图标块）应用到 23 个台账页 | 3d |
| D2 | 色值漂移收口（6 个一次性 hex 归入 `theme.ts`） | 0.5d |

---

## 7. 总工作量与建议

| 阶段 | 人日 | 优先级 |
|---|---|---|
| A 产品出口 | 16 | **P0** |
| B 状态机 | 8 | P1 |
| C 结构性 | 23 | P2（C4/C5 需先论证） |
| D 视觉 | 3.5 | 并行 |

**建议：先做 A，因为**
1. 需求 §15 明确"人确认"是产品定义的一半，现在缺失
2. 原则 9/10（解冻）是"不可违反"级，完全没有
3. 后端能力大部分已有，主要是接口和页面，性价比最高
4. 做完 A，用户能第一次"看见"平台在做什么 —— 这正是当前的痛点

---

## 8. 附：本清单的证据边界

- 后端结论：codex 静态审查 + engineer 逐条 grep 复核（14 组符号全部复核）
- 前端结论：PM 精读 3 个视觉组件（3555 行）+ 27 个页面盘点 + `theme.ts` token 提取
- **未做**：运行时验证（未启动服务实测接口返回）、跨实验复用契约的实证（仅确认字段存在）
- 凡标 🟡 的条目，含义是"有代码但未达到验收标准"，不是"没做"
