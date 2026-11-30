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
