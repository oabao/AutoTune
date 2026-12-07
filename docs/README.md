# docs/ 权威索引

> 本文件是 `docs/` 的唯一入口。**读任何文档前先读这里。**
> 最后更新：2026-12-07（文档重组：恢复丢失设计、建立目录骨架、归档空文件与资产）

---

## 0. 一句话

`docs/` 下只保留**与未来实现一致的权威设计**。
历史材料一律进 `docs/archive/`，**archive 只能追溯，不能驱动开发**。

---

## 1. 文档优先级（冲突时按此裁决）

```
代码事实  >  decisions/ADR  >  design/  >  prd/  >  archive/
```

解释：

| 层级 | 含义 | 冲突时怎么办 |
|---|---|---|
| **代码事实** | `internal/`、`cmd/`、`web/src/` 里实际跑的东西 | **永远以代码为准**。文档与代码不符 → 改文档，或补 ADR 记录「为什么代码是对的」 |
| **decisions/ADR** | 已拍板的架构决策，含废弃判定 | 覆盖 design/ 里的旧方案。**ADR 说废弃就是废弃** |
| **design/** | 各平面的详细设计 | 描述「应该怎么做」。若与代码不符且无 ADR 解释 → 视为待修文档 |
| **prd/** | 需求与验收标准 | 描述「要什么」，不描述「怎么做」 |
| **archive/** | 历史材料 | **不参与裁决**。只能回答「当时为什么这么想」，不能作为实现依据 |

> **一条硬规则**：任何文档里的结论，只要与 `internal/` 的实际行为不一致，
> **不许拿文档去要求代码改** —— 先补 ADR，说明哪一边错了。

---

## 2. 哪些目录能作为实现依据

| 目录 | 可否驱动开发 | 内容 |
|---|---|---|
| `architecture/` | ✅ 可以 | 架构基线快照（`architecture-baseline.md`） |
| `design/` | ✅ 可以 | 各平面详细设计、决策文档、图（mermaid）、PRD 配套设计 |
| `prd/` | ✅ 可以 | 需求文档 + 验收标准 |
| `decisions/` | ✅ 可以，且**优先于 design/** | ADR。编号 `adr-NNN-*.md` |
| `gap-analysis/` | ✅ 可以 | 需求 ↔ 代码的差距清单（哪些没做、为什么） |
| `development/` | ✅ 可以 | 开发规范、**活跃**排期与 backlog（`conventions.md`、`branch-and-pr-workflow.md`、`phase-4-backlog.md`、`p4-f10-f7-tasks.md`） |
| `handoff/` | ⚠️ 仅追溯 | 与 codex 的会话记录。**不是设计文档**，只用于取原始讨论 |
| `assets/` | — | 图片、Demo HTML（`demo/`）、UI 稿（`ui-mockups/`） |
| **`archive/`** | ❌ **不可以** | 已被取代/废弃的设计、旧 handoff、旧验收、旧开发记录 |

### archive/ 为什么不能驱动开发

`archive/` 里的文档都**曾经**是权威，但因为下列原因之一被移出：

- 被更新版本的设计取代（如 `总体技术架构 V1.6` 的技术栈章节与实现不符）
- 被 ADR 判定废弃（如 23 节点执行路径）
- 是阶段性产物，结论已过期

拿 archive 里的文档当依据，会**复现已废弃的方案**。要引用 archive 的内容，必须先在 `decisions/` 补一条 ADR 说明「为什么重新采用」。

---

## 3. 新人阅读顺序

按这个顺序读，不要跳：

1. **`docs/RSI程序自动接入与契约驱动自进化需求文档.md`** — 这是需求基准（V2.0），先建立「平台要做什么」的框架
2. **`design/evolution-core-flow-design.md`** — 四层嵌套主流程。**这是主流程的权威来源**（见 §4）
3. **`decisions/`** — 先读 ADR，知道哪些方案已经被否掉，避免读到废弃设计还当真
4. **`design/` 下按平面读**：ControlPlane → RSI Core → Adaptation → Optimization → Benchmark → Experiment → Knowledge
5. **`development/conventions.md`** + **`develop/branch-and-pr-workflow.md`** — 动手前的规范
6. **`gap-analysis/`** — 知道哪些还没做

**不要先读 `docs/` 根目录下的大部头**（`RSI 平台总体架构设计.md` 等）。它们是 V1.x 的完整方案集，多数章节已被 `design/` 的细分设计取代，且部分技术选型从未落地。

---

## 4. 四层嵌套流程的唯一权威来源

**`design/evolution-core-flow-design.md` 是「①-A 接入 → ①-B 进化控制 → ② 策略假设 → ③ 候选管理 → ④ 实验执行」四层嵌套流程的唯一权威来源。**

- **73 处 Go 代码注释直接引用它**（`grep -rn 'evolution-core-flow-design' --include=*.go .`），注释里带章节号
- 引用集中在 `internal/optimizer/`（§7.3 统计决策、§8 预算账本、§9 数据隔离）与 `internal/controlplane/`（§10 DomainAdapter、§11 状态机）
- 该文件曾丢失，2026-12-07 从 handoff transcript 恢复。**恢复范围与两处已知缺失写在文档开头的「恢复说明」里**

读它之前务必先看恢复说明：**§13 评审记录正文缺失**，**§6 的 23 节点执行路径已被 N32 废弃**（节点词表与判定规则仍有效）。

---

## 5. 当前已知的文档问题

写在这里，避免下一个人重新踩：

| 问题 | 位置 | 处置 |
|---|---|---|
| 技术栈与实现完全不符（NATS / ClickHouse / RustFS / Python Agent Runtime） | 根目录 `总体技术架构…V1.6.md` §4/§6/§7 | 已归档。**不要按它选技术** |
| 「23 节点全部落库」被当作验收硬要求 | `archive/` 下的 `phase-4-consensus` | 已被 `decisions/adr-001-④执行层以n32为准.md` 推翻 |
| `agent-first-llm-design.md` 要求改的 3 个 LLM 环节未实现 | `design/agent-first-llm-design.md` | 仍待实现；当前 3 处仍是 `CompleteJSON` 直连 |
| F10/F7 未做完 | `design/p4-f10-f7-*.md` | T01–T04 已交付；T05–T22 未开工 |

---

## 6. 目录速查

```
docs/
├── README.md                        ← 你在这里
├── RSI程序自动接入与契约驱动自进化需求文档.md    ← 需求基准 V2.0
├── architecture/                   架构基线 + design-principles.md（五条设计原则，唯一来源）
├── decisions/                      ADR（优先于 design/）：adr-001 + n32/n36/n45/n45c/n45d 决策 + 配套 mermaid
├── gap-analysis/                   需求 ↔ 代码差距（requirements-gap-analysis.md、design-docs-landed-status.md）
├── design/                         详细设计
│   ├── evolution-core-flow-design.md   ★ 四层嵌套主流程唯一权威来源
│   ├── optimization/               Optimization 域设计
│   └── frontend/                   前端设计（web-visual-baseline.md）
├── prd/                            需求与验收标准（含 p4-f10-f7-prd.md）
├── development/                    开发规范 + 活跃排期（conventions / branch-and-pr / phase-4-backlog / p4-f10-f7-tasks）
├── handoff/                        codex 会话记录（仅追溯；亦为 evolution-core-flow-design.md 的恢复来源）
├── assets/
│   ├── demo/                       可交互 Demo（html）
│   └── ui-mockups/                 UI 高保真截图
└── archive/                        ❌ 不可驱动开发
    ├── superseded/                 被取代的设计（phase-4-consensus / RSI 平台总体架构 V1.0 / OptimizationSearchEngine V1.4 / 数据库 Schema V1.3）
    ├── handoff/                    handoff 副本（带 ARCHIVED_MIXED 标记）
    ├── acceptance/                 旧验收报告（21 份）
    └── development/                旧分阶段开发记录（phase-P0…P9）
```

### 本轮迁移对照（2026-12-07）

| 原位置 | 新位置 |
|---|---|
| `design/n32|n36|n45|n45c|n45d-*-decision.md` + 配套 mermaid | `decisions/` |
| `design/phase-4-consensus.md`、根目录 `RSI 平台总体架构设计.md`、`OptimizationSearchEngine…md`、`数据库 Schema…md` | `archive/superseded/` |
| `acceptance/*`（21 份历史报告） | `archive/acceptance/` |
| `development/phase-P*` | `archive/development/` |
| `develop/branch-and-pr-workflow.md` | `development/`（`develop/` 已删除） |
| `acceptance/phase-4-backlog.md` | `development/` |
| `acceptance/{requirements-gap-analysis,design-docs-landed-status}.md` | `gap-analysis/` |
| `design/p4-f10-f7-prd.md` | `prd/` |
| `design/p4-f10-f7-tasks.md` | `development/` |
| `design/web-visual-baseline.md` | `design/frontend/` |
| `handoff/*.md` | `archive/handoff/`（**复制**，原位置保留） |
| `RSI 平台总体架构设计.md` §2 | 抽取为 `architecture/design-principles.md` 后归档原文 |
