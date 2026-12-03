# TASKS.md — 开发任务清单

状态：TODO / IN_PROGRESS / BLOCKED / IMPLEMENTED / TESTING / ACCEPTED / REJECTED

> 状态核实：2026-12-03 逐条核实，证据见 `docs/verify-accepted-evidence.md`（依据 commit `736ccf7`）。
> `ACCEPTED` = 功能完整且接入生产路径；`IMPLEMENTED` = 代码存在且有测试但未接入生产路径或能力不完整；
> `TESTING` = 结构接入但端到端验证未完成；`TODO` = 零代码。

## P0：设计文档整理与项目工程初始化

| Task ID | 任务 | 状态 |
|---|---|---|
| P0-01 | 设计材料整理（索引、依赖关系、冲突清单、接口清单） | ACCEPTED |
| P0-02 | 项目工程初始化（Go 目录结构 cmd/internal/sdk/api/schemas/migrations/deployments/tests） | IMPLEMENTED |
| P0-03 | 工程规范（代码格式/测试/API版本/迁移/日志/错误码/配置/Git/CI） | IMPLEMENTED |
| P0-04 | 架构基线（C4 图、容器图、模块依赖图、数据流图、部署拓扑图） | ACCEPTED |

## P1：Control Plane 与核心数据模型

| Task ID | 任务 | 状态 |
|---|---|---|
| P1-01 | 核心数据模型（14 实体） | ACCEPTED |
| P1-02 | 数据库实现（PostgreSQL + Migration + Repository + 乐观锁） | ACCEPTED |
| P1-03 | 核心 API（Project/Program/Workload/Goal/Task/Candidate/Experiment） | IMPLEMENTED |
| P1-04 | 状态机（Task/Candidate/Experiment + 合法性检查 + 幂等） | IMPLEMENTED |
| P1-05 | 权限体系（认证/RBAC/审计） | ACCEPTED |

## P2：Generic Adapter SDK 与程序接入

| Task ID | 任务 | 状态 |
|---|---|---|
| P2-01 | Adapter Manifest（Adapter ID/Version/能力分级 L0-L4/参数 Schema/指标 Schema/运行时要求） | ACCEPTED |
| P2-02 | Generic Adapter SDK（describe/discover/validate_environment/inspect/discover_parameters/apply_configuration/start/stop/health_check/collect_metrics/benchmark/validate_correctness） | ACCEPTED |
| P2-03 | Adapter Registry（注册/版本管理/能力管理/兼容性验证/Contract Test） | IMPLEMENTED |
| P2-04 | 通用 Go 示例程序（参数配置/运行指标/可重复负载/正确性验证/启停/版本识别） | ACCEPTED |
| P2-05 | Language Adapter 基础能力（Go，预留 C/C++/Java/Python/Rust 扩展接口） | ACCEPTED |

## P3：Experiment Plane 与 Worker 执行体系

| Task ID | 任务 | 状态 |
|---|---|---|
| P3-01 | Worker Manager（注册/心跳/能力识别/调度/故障检测/任务恢复） | ACCEPTED |
| P3-02 | Sandbox（CPU/Memory/Disk/PID/Network/Filesystem/Timeout 隔离） | IMPLEMENTED |
| P3-03 | Experiment Manager（实验生命周期 CREATED→…→COMPLETED） | IMPLEMENTED |
| P3-04 | Benchmark Engine（Dataset/Workload/Warmup/Benchmark/Metrics/Result/Reproduction） | IMPLEMENTED |
| P3-05 | Artifact Manager（程序版本/配置/补丁/构建产物/日志/Profile/结果） | ACCEPTED |

## P4：RSI Core 与 Optimization Engine（MVP 验收里程碑）

| Task ID | 任务 | 状态 |
|---|---|---|
| P4-01 | Goal Manager（优化目标解析/Objective/Constraints/Workload/Budget/Goal Validation） | ACCEPTED |
| P4-02 | Program Analyzer（程序结构/运行环境/参数空间/性能指标/资源瓶颈/可优化范围） | IMPLEMENTED |
| P4-03 | Agent Runtime（Planner/Analyst/Hypothesis/Optimizer/Experiment/Evaluator Agent） | ACCEPTED |
| P4-04 | Search Space Builder（Continuous/Integer/Categorical/Boolean/Ordinal/Conditional/Derived/Structured/Source） | IMPLEMENTED |
| P4-05 | Search Engine（Grid/Random 第一批；TPE/LHS 第二批；Evolution/NSGA-II/LLM 第三批）；第一批已接入两条执行路径（agent 规则兜底 + 无模型规则化 Engine），用户选择的策略真正生效、随任务落库、重跑/续跑沿用（见 DEC-010）；界面上已**降级为可折叠的高级选项**（默认 auto，折叠态只说明「只是兜底」，选择器保留，见 DEC-011） | IMPLEMENTED |
| P4-06 | Candidate Manager（生成/版本/父子/差异/排序/Pareto Front） | IMPLEMENTED |
| P4-07 | Evaluator（Correctness/Constraint/Performance/Statistical/Regression/Pareto） | IMPLEMENTED |
| P4-08 | 模型产出量上下限（`generation_limits`：每轮候选 2~8、假设 2~4 可配；候选少于下限→规则采样补足、假设少于下限→重试一次，均 emit 事件；随任务落库、重跑/续跑沿用、非法配置入口拒绝。见 DEC-012） | IMPLEMENTED |

## P5：Knowledge & Data Plane

| Task ID | 任务 | 状态 |
|---|---|---|
| P5-01 | 知识模型（Raw Evidence/Structured Facts/Hypothesis/Validated Pattern/Generalized Knowledge） | ACCEPTED |
| P5-02 | 知识存储（PostgreSQL 元数据/指标/产物/向量检索） | IMPLEMENTED |
| P5-03 | Knowledge API（Create/Query/Update/Validate/Deprecate） | IMPLEMENTED |
| P5-04 | 知识抽取（从实验结果提取有效/失败参数组合、瓶颈、假设、模式） | IMPLEMENTED |
| P5-05 | 知识检索（按程序/语言/版本/参数/瓶颈/目标检索） | IMPLEMENTED |

## P6：Pulsar 和 StarRocks Domain Adapter

| Task ID | 任务 | 状态 |
|---|---|---|
| P6-01 | Pulsar Domain Adapter（组件发现/版本/参数/指标/Workload/Benchmark/正确性/配置） | ACCEPTED |
| P6-02 | StarRocks Domain Adapter（FE/BE/Query Profile/Compaction/Benchmark/正确性/配置） | ACCEPTED |
| P6-03 | 领域知识（参数约束/瓶颈/Compaction 知识/Benchmark/正确性检查） | IMPLEMENTED |
| P6-04 | 端到端自动优化（两个程序接入 RSI Core 完整优化任务） | TESTING |

## P7：Production Optimization Plane

| Task ID | 任务 | 状态 |
|---|---|---|
| P7-01 | Candidate Promotion（晋级状态机 + 晋级检查） | IMPLEMENTED |
| P7-02 | Production Policy Engine（风险 R0-R3 + 策略决策） | IMPLEMENTED |
| P7-03 | Deployment Planner（部署计划 + 灰度状态机） | IMPLEMENTED |
| P7-04 | Change Approval（审批门禁，Agent 无权自批） | IMPLEMENTED |
| P7-05 | Rollout Controller（灰度控制 + 异常停止） | IMPLEMENTED |
| P7-06 | Rollout Monitor + SLO Evaluator | IMPLEMENTED |
| P7-07 | Rollback Controller（回滚 + 状态核对） | IMPLEMENTED |
| P7-08 | 审计（状态转换事件 + 审批留痕） | IMPLEMENTED |

## P8：Multi-Program Global Optimizer

| Task ID | 任务 | 状态 |
|---|---|---|
| P8-01 | Resource Topology Manager（多节点资源拓扑） | IMPLEMENTED |
| P8-02 | Workload Modeler（多程序负载建模） | TODO |
| P8-03 | Interference Detector（资源干扰识别） | IMPLEMENTED |
| P8-04 | Global Optimization Controller + Resource Allocator | IMPLEMENTED |
| P8-05 | Placement Optimizer + SLO Guard | IMPLEMENTED |

## P9：Meta-Optimizer 与 RSI 自我进化

| Task ID | 任务 | 状态 |
|---|---|---|
| P9-01 | Strategy Registry（策略注册 + 版本管理） | ACCEPTED |
| P9-02 | Meta-Optimizer（策略生成/评价） | ACCEPTED |
| P9-03 | Historical Task Replay（历史任务回放） | ACCEPTED |
| P9-04 | Shadow Evaluation（影子评估） | ACCEPTED |
| P9-05 | Strategy Promotion/Rollback（策略晋级/回滚） | IMPLEMENTED |
