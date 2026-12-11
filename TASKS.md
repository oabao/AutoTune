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

## 治理计划 P2-fix1

ACCEPTED（2026-12-11，commit `f7df1cf`）。10 个内置 Adapter 的十项分级按真实实现填写；新增 `CheckCapabilityFeasibility`（VERIFIED/UNVERIFIED）；契约 GET 新增 `feasibility.status` / `reason` 并接前端。11/11 内置程序 VERIFIED，十维度独立变异 10/10 红、未变异对照绿；前端 14/14；Chrome 有头两程序 VERIFIED。证据：[验收报告](docs/governance/p2-fix1-acceptance-report.md)；施工记录：[施工报告](docs/governance/p2-fix1-implementation-report.md)。

## 治理计划 P2-release

ACCEPTED（2026-12-11）。P2 发布门禁补齐：判据 1 BASE 侧双份 vet + `NEW_DIAG=0` + 坏/好样本；判据 5 Chrome 有头三态；判据 6 428/412/409/403 + ETag/行版本同 DSN 直查；判据 7 三 key + 收紧 200 + 三个负样本；判据 8 JobSpec 字段集合/三组结构/4 入口/8-B。[发布门禁报告](docs/governance/p2-release-gates-report.md)。

## P3：Experiment Plane 与 Worker 执行体系

| Task ID | 任务 | 状态 |
|---|---|---|
| P3-01 | Worker Manager（注册/心跳/能力识别/调度/故障检测/任务恢复） | ACCEPTED |
| P3-02 | Sandbox（CPU/Memory/Disk/PID/Network/Filesystem/Timeout 隔离） | IMPLEMENTED |
| P3-03 | Experiment Manager（实验生命周期 CREATED→…→COMPLETED） | IMPLEMENTED |
| P3-04 | Benchmark Engine（Dataset/Workload/Warmup/Benchmark/Metrics/Result/Reproduction） | IMPLEMENTED |
| P3-05 | Artifact Manager（程序版本/配置/补丁/构建产物/日志/Profile/结果） | ACCEPTED |

## 治理计划 P4 优化对象抽象

✅ 已完成（2026-12-11，commit `bb4d520`）。六类对象引用、三表迁移（回填 + 触发器 + registry_key）、单对象执行边界与前端双写均已验收：20 项可编译变异全红、定向包全绿、全量回归无新增失败。[设计与判据](docs/governance/p4-object-abstraction.md) · [验收报告](docs/governance/p4-acceptance-report.md)

## P4：RSI Core 与 Optimization Engine（MVP 验收里程碑）

| Task ID | 任务 | 状态 |
|---|---|---|
| P4-01 | Goal Manager（优化目标解析/Objective/Constraints/Workload/Budget/Goal Validation） | ACCEPTED |
| P4-02 | Program Analyzer（程序结构/运行环境/参数空间/性能指标/资源瓶颈/可优化范围） | IMPLEMENTED |
| P4-03 | Agent Runtime（Planner/Analyst/Hypothesis/Optimizer/Experiment/Evaluator Agent） | ACCEPTED |
| P4-04 | Search Space Builder（Continuous/Integer/Categorical/Boolean/Ordinal/Conditional/Derived/Structured/Source） | IMPLEMENTED |
| P4-05 | Search Engine（Grid/Random 第一批；TPE/LHS 第二批；Evolution/NSGA-II/LLM 第三批）；第一批已接入两条执行路径（agent 规则兜底 + 无模型规则化 Engine），用户选择的策略真正生效、随任务落库、重跑/续跑沿用（见 DEC-010）；界面上已**降级为可折叠的高级选项**（默认 auto，折叠态只说明「只是兜底」，选择器保留，见 DEC-011） | IMPLEMENTED |
| P4-06 | Candidate Manager（生成/版本/父子/差异/排序/Pareto Front） | IMPLEMENTED |
| P4-07 | Evaluator（Correctness/Constraint/Performance/Statistical/Regression/Pareto）。**2026-12-04 升级为 ACCEPTED**：原「Statistical」名不副实（只有 `Rounds<3→PROMISING`，Rounds≥3 一律 VALID；退化用固定 30% 阈值），现改为 Bootstrap + Welch 交叉验证的统计显著判定，且已接入两条生产路径（规则化 Engine / LLM Runner，含源码候选）；矩阵路径的方差不再被抹平（用例内方差传播），基线分布线程化并随检查点持久化（见 DEC-013） | ACCEPTED |
| P4-08 | 模型产出量上下限（`generation_limits`：每轮候选 2~8、假设 2~4 可配；候选少于下限→规则采样补足、假设少于下限→重试一次，均 emit 事件；随任务落库、重跑/续跑沿用、非法配置入口拒绝。见 DEC-012） | IMPLEMENTED |
| P4-09 | **PROMISING 候选的「多跑一轮」**：统计判定判 PROMISING 后自动追加采样窗口/轮次再判（当前只标记、不加采样，而 Pareto 前沿只收 VALID ⇒ 噪声大的场景下前沿可能变空）。本轮新发现的缺口，需客户拍板（DEC-013-b） | TODO |
| P4-10 | **指标级实际效应量门槛**（`MetricSchema.PracticalEffectThreshold`）：「多大变化才算实际有意义」由 Adapter 逐指标声明，未声明回落平台缺省 5% 且来源写进 reason + 事件流（`阈值来源：指标声明 / 平台缺省 / 回放工件记录`）；go/js 两个内置 Adapter 已按**实测轮间噪声带**填值（go: 20/20/10/50%；js: 15/20/10/10/10%）；**生效门槛随回放工件落盘并在报告里带出**（Adapter 改阈值不再改变历史工件的重放结论，缺失回落必须 emit）；`SignificanceAlpha` / `BootstrapResamples` / `minRoundsForStatisticalVerdict` 明确不开放配置（理由见 DEC-014 及其补充） | IMPLEMENTED |
| P4-11 | **`memory_bytes` 的双峰分布问题**：go-demo 的内存指标只有 2840 / 6040 两个取值（相差 3200B ≈ 分配器整块粒度 3.1KB），是双峰而非连续噪声 ⇒ 比例阈值（现 50%，高于实测噪声带 42.5%）只能压住噪声、**几乎无法区分真实退化**。方向：按分配块粒度做量化判定，或换更小粒度的测量方式。**已知缺陷，不是已解决**（见 DEC-014 补充第 2 条 / DEC-014-b） | TODO |
| P4-12 | **其余 8 个 Adapter 的指标阈值**（py/java/cpp/rust/php/csharp/pulsar/starrocks）：仍是 0（回落 5% 缺省）。pulsar/starrocks 是**领域指标**（topic 积压、compaction 等），噪声结构与语言 Adapter 不同，需单独一轮实测（客户已明确本轮不做，见 DEC-014-a） | TODO |

## 治理计划 P5 知识库扩展（先验六字段 + 真实消费点）

✅ 已完成（2026-12-11，commit `9733741`）。六字段、来源可信度（实验/导入/模型假设）、`VerifiedPriors` 已验证隔离、`PriorContext` 适用版本/条件/失效匹配与 `agent.propose` 真实消费均已验收：P5 定点 66 RUN/66 PASS、27 项可编译变异全红、全量回归无新增失败。ClickHouse/pgvector/模型联网检索/人工上传入口不在本次范围。[设计](docs/governance/p5-knowledge-prior.md) · [验收报告](docs/governance/p5-acceptance-report.md)

## P5：Knowledge & Data Plane

| Task ID | 任务 | 状态 |
|---|---|---|
| P5-01 | 知识模型（Raw Evidence/Structured Facts/Hypothesis/Validated Pattern/Generalized Knowledge） | ACCEPTED |
| P5-02 | 知识存储（PostgreSQL 元数据/指标/产物/向量检索） | IMPLEMENTED |
| P5-03 | Knowledge API（Create/Query/Update/Validate/Deprecate） | IMPLEMENTED |
| P5-04 | 知识抽取（从实验结果提取有效/失败参数组合、瓶颈、假设、模式） | IMPLEMENTED |
| P5-05 | 知识检索（按程序/语言/版本/参数/瓶颈/目标检索） | IMPLEMENTED |

## 治理计划 P6 层级契约冻结机制

✅ 已完成（2026-12-11，commit `b654f4b`）。L1–L5 验证契约、程序级审批、任务冻结快照、JobSpec/候选绑定、worker 执行前复核与 evaluator 契约消费均已验收：P6 定点 105 RUN/105 PASS、25/26 可编译变异红（1 项冗余防御）、全量回归无新增失败。A1 完整契约生命周期与 L3–L5 专用证据执行器不在本次范围。[设计](docs/governance/p6-layer-contracts.md) · [验收报告](docs/governance/p6-acceptance-report.md)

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
