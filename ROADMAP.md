# RSI 平台 ROADMAP

> 依据 `plan.md` 的 10 阶段计划。阶段状态：TODO / IN_PROGRESS / BLOCKED / ACCEPTED / REJECTED。
> 严格串行：当前阶段未 ACCEPTED，不得进入下一阶段。

| 阶段 | 目标 | 状态 | 前置依赖 |
|---|---|---|---|
| P0 | 设计文档整理 + 项目工程初始化 | ACCEPTED | - |
| P1 | Control Plane 与核心数据模型（PostgreSQL + 状态机 + 权限） | ACCEPTED | P0 |
| P2 | Generic Adapter SDK 与程序接入 | ACCEPTED | P1 |
| P3 | Experiment Plane 与 Worker 执行体系 | ACCEPTED | P2 |
| P4 | RSI Core 与 Optimization Engine（**MVP 验收**） | ACCEPTED | P3 |
| P5 | Knowledge & Data Plane | ACCEPTED | P4 |
| P6 | Pulsar / StarRocks Domain Adapter | ACCEPTED | P5 |
| P7 | Production Optimization Plane | ACCEPTED | P6 |
| P8 | Multi-Program Global Optimizer | ACCEPTED | P7 |
| P9 | Meta-Optimizer 与 RSI 自我进化 | ACCEPTED | P8 |

治理计划 P2-release（P2 发布门禁：判据 1 BASE 侧 vet + 判据 5/6/7/8）于 2026-12-11 完成，证据见 `docs/governance/p2-release-gates-report.md`。

治理计划 P2-fix1 位于治理阶段 P2 与 P3 之间，2026-12-11 ACCEPTED（commit `f7df1cf`）。10 个内置 Adapter 的十项分级与契约能力可实现性检查（VERIFIED/UNVERIFIED）已落地，契约 GET 新增 `feasibility.status` / `reason` 并接前端；11/11 内置程序 VERIFIED。[验收报告](docs/governance/p2-fix1-acceptance-report.md) · [治理任务看板](docs/development/global-development-plan.md)

治理计划 P4 优化对象抽象已完成（2026-12-11，commit `bb4d520`）。六类引用全链路接线，三表迁移与旧数据兼容、单对象执行边界、按对象归集结果与指标均已验收；20 项可编译变异全红、全量回归无新增失败。[验收报告](docs/governance/p4-acceptance-report.md) · [全局计划](docs/development/global-development-plan.md)

治理计划 P5 知识库扩展已完成（2026-12-11，commit `9733741`）。先验六字段、来源可信度、已验证隔离、适用版本/条件/失效匹配与候选生成真实消费均已验收；27 项可编译变异全红、全量回归无新增失败。[验收报告](docs/governance/p5-acceptance-report.md) · [全局计划](docs/development/global-development-plan.md)

治理计划 P6 层级契约冻结机制已完成（2026-12-11，commit `b654f4b`）。L1–L5 验证契约、审批、任务快照、候选不可改与 evaluator 消费均已验收；25/26 可编译变异红（1 项冗余防御）、全量回归无新增失败。[验收报告](docs/governance/p6-acceptance-report.md) · [全局计划](docs/development/global-development-plan.md)

## 深度补强（MVP 已跑通，但仍有欠深度项）

> P0~P9 均已达成「MVP 可运行」的 ACCEPTED 标准（核心链路端到端跑通）。但下列项是「逻辑已齐、待做深/做真」，按 feature 分支逐个补齐（详见 `docs/development/branch-and-pr-workflow.md`）。

| 待办项 | 所属阶段 | 现状 | 分支 |
|---|---|---|---|
| C++ / Java 源码 AST 精确解析 | P2/P6 | 仅 demo 级 | `feature/cpp-java-ast` |
| Shadow Evaluation 离线重放 | P9-04 | 仅占位接口 | `feature/shadow-replay` |
| Worker 真正分布式执行 | P3-01 | 进程内内存态 | `feature/worker-distributed` |
| 知识库 / 产物 / Worker 状态持久化 | P5/P3 | 内存态 | `feature/persist-knowledge` |
| 前端真实登录 | P1-05 | header 模拟 | `feature/frontend-login` |
| benchmark exec.Command 加 context | P3/P4 | 超时中止不彻底 | `feature/benchmark-ctx` |
| 触发 Compaction 的领域 Benchmark | P6 | 后台任务无法触发调优 | `feature/compaction-benchmark` |

## 里程碑

1. **P4 ACCEPTED** = 通用程序自动调优 MVP 达成（项目最重要里程碑）。
2. **P9 ACCEPTED** = 平台具备持续扩展新程序与自我进化能力。

## 设计文档对照（D01~D11 → docs/ 实际文件）

| 编号 | plan.md 引用 | 实际文档 | 状态 |
|---|---|---|---|
| D01 | 总体架构 | `RSI 平台总体架构设计.md`、`总体技术架构…md` | ✅ |
| D02 | RSI Core | `RSICore内部架构与Agent协作机制设计.md` | ✅ |
| D03 | Adapter SDK | `AdapterSDKAndExperimentWorker详细设计.md`、`LanguageAdapterSDK…md` | ✅ |
| D04 | Experiment Plane | `ExperimentPlane与分布式实验执行平台详细设计.md` | ✅ |
| D05 | Knowledge & Data Plane | `Knowledge&Data Plane…md` | ✅ |
| D06 | Control Plane | `ControlPlane之控制平面…md` | ✅ |
| D07 | Optimization Engine | `Optimization Engine…md`、`OptimizationSearchEngine…md` | ✅ |
| D08 | 部署架构 | `总体技术架构、服务拆分…md` | ✅ |
| D09 | 对象/状态机/接口 | `核心数据模型…md`、`数据库 Schema…md` | ✅ |
| D10 | Production Deployment V2.0 | 缺失 | ❌ 待补全（P7 前） |
| D11 | Multi-Program Optimization V2.1 | 缺失 | ❌ 待补全（P8 前） |
