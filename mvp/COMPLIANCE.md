# MVP 实现 ↔ 设计一致性校验清单

> 用途：每次实现功能前先对照 `docs/` 的设计要求，实现后更新本表状态。
> 设计依据（引用 docs 具体章节）：
> - 《总体技术架构、服务拆分与分布式部署设计》第 16 节「核心研发实施顺序」、第 17 节「最终架构决策」
> - 《核心数据模型、数据库设计、接口协议与研发实施蓝图》第 19 节「第一版 MVP 的明确边界」
> - 《RSICore内部架构与Agent协作机制设计》第 9 节「Evaluator 评价流程」
> - 《Benchmark & Evaluation Engine》第 1/7/8/9/10 节（正确性→约束→统计→Pareto）
> - 《OptimizationSearchEngine》第 16 节「搜索引擎研发路线」

状态标记：✅ 已实现　⚠️ 部分实现　❌ 未实现

---

## 一、MVP 核心验收标准（文档 19.3）

> 接入一个此前没有专门适配过的 Go 程序，平台能够自动发现程序、建立基线、生成参数候选、
> 执行实验、验证正确性、评价性能，并交付**可复现**的优化结果。

| 环节 | 设计要求 | 当前实现 | 状态 |
|---|---|---|---|
| 自动发现程序 | Discovery（语言/构建/参数/能力识别） | 进程级 Generic Adapter，参数 schema 由 Adapter 声明 | ⚠️ |
| 建立基线 | 默认参数跑基线，多轮取中位数 | `engine.run()` baseline 阶段 | ✅ |
| 生成参数候选 | 采样范围来自真实参数元数据 | `search.py` 默认+边界+随机+扰动 | ✅ |
| 执行实验 | 真实运行目标程序 | `experiment.py` spawn 子进程 | ✅ |
| 验证正确性 | 正确性门禁（checksum 一致） | `evaluator.check_correctness` | ✅ |
| 评价性能 | 改善率 + Pareto 支配 | `evaluator.improvement` + `pareto_front` | ✅ |
| 可复现结果 | Environment Fingerprint + 固定数据集 | 固定种子测试集 ✅，但环境指纹 ❌ | ⚠️ |

## 二、MVP 必须完成清单（文档 19.1）

| # | 设计要求 | 当前实现 | 状态 |
|---|---|---|---|
| 1 | 项目和程序管理 | Project/Program/Workload/Contract/Goal/Task 实体 + CRUD + Web API 已实现 | ✅ |
| 2 | Generic Adapter | `rsi/adapter.py` 进程级接入（BaseAdapter + 两个 Adapter + 注册表） | ✅ |
| 3 | Go Language Adapter | 两个 Go 程序已接入，但无独立 Language Adapter 抽象、无源码分析/build 集成 | ⚠️ |
| 4 | 基础 Worker | `rsi/experiment.py` | ✅ |
| 5 | CPU/Memory 采集 | RUSAGE_CHILDREN 采 CPU + 程序自报 RSS | ✅ |
| 6 | Baseline | ✅ | ✅ |
| 7 | 参数调优 | Random + 边界采样（缺 TPE/BO 智能搜索） | ⚠️ |
| 8 | Benchmark | 简单重复运行（缺正式 Benchmark Contract） | ⚠️ |
| 9 | Correctness 验证 | checksum 门禁 | ✅ |
| 10 | Candidate 管理 | 候选列表 + 去重 + 演进 | ✅ |
| 11 | Evaluator | 正确性 + 改善率 + Pareto | ⚠️（缺硬约束/统计） |
| 12 | 优化报告 | HTML 报告 + Web 工作台 | ✅ |
| 13 | Git Patch 导出 | 参数差异导出已实现（delivery_manifest.json + 前端展示；源码 Patch 属 Phase 3） | ✅ |

## 三、三条铁律（文档 RSICore 第 9 节 + Benchmark 第 1 节）

| 铁律 | 设计要求 | 当前实现 | 状态 |
|---|---|---|---|
| 正确性优先 | 正确性失败直接淘汰，不进入性能排名 | checksum 失败 → INVALID | ✅ |
| 硬约束优先 | 硬约束（吞吐/延迟/错误率）不满足 → INFEASIBLE | `adapter.CONSTRAINTS` + `evaluator.check_constraints` | ✅ |
| 多目标 Pareto | 不加权求和，保留非支配前沿 | `pareto_front` 只对优化目标比较 | ✅ |

## 四、Evaluator 评价链（文档 RSICore 9.2 六步）

| 步骤 | 设计要求 | 状态 |
|---|---|---|
| 1. Correctness Check | checksum 一致 | ✅ |
| 2. Constraint Check | 硬约束判定 | ✅ |
| 3. Performance Comparison | 改善率 | ✅ |
| 4. Statistical Confidence | 配对实验 + 置信区间 + 实际改善阈值 | ✅ Bootstrap CI + 分级（CONFIRMED/LIKELY/INCONCLUSIVE/REGRESSION）；配对实验仍简化 |
| 5. Pareto Evaluation | 支配判断 | ✅ |
| 6. Candidate Classification | INVALID/INFEASIBLE/REGRESSION/DOMINATED/PARETO_OPTIMAL | ⚠️（缺 REGRESSION） |

## 五、研发实施顺序对照（文档《总体架构》16 节）

| Phase | 验收标准 | 当前状态 |
|---|---|---|
| P1 平台骨架 | 接入 Go 程序，完成 Discovery + Baseline | 基本达成（Discovery 简化） |
| P2 实验闭环 | 执行参数候选实验，获得**可复现**结果 | 部分达成（缺环境指纹） |
| P3 RSI Core | 生成候选、执行实验、自动评价、继续搜索 | 基本达成（缺 Hypothesis/智能搜索） |
| P4 Knowledge Plane | 新任务检索利用历史有效经验 | ❌ 未开始 |
| P5 企业化/领域扩展 | 多租户/RBAC/审批/领域 Adapter | ❌ 未开始 |

---

## 差距清单（按优先级排序）

1. ~~**硬约束门禁（INFEASIBLE）**~~ ✅ 已实现（2026-11-26，峰值内存 ≤200MB 约束真实生效）。
2. ~~**项目/程序管理 + 多程序接入**~~ ✅ 已实现（2026-11-26：实体模型 + Repository + Service + Web API + 前端用户旅程向导，TDD 29 测试全绿）。
3. ~~**参数差异导出（交付物）**~~ ✅ 已实现（2026-11-26，Delivery Manifest + 参数差异 JSON + 前端展示）。
4. **实验可复现（Environment Fingerprint）** — ✅ 已实现（环境指纹采集 + 绑定任务）。
5. **统计评价（配对实验 + 置信区间 + 实际改善阈值）** — ✅ 已实现（Bootstrap CI + 分级）；配对实验仍简化（先基线后候选）。
6. **智能搜索（TPE/BO + 参数敏感性分析）** — 对应 Search Engine Phase 2。
7. **知识平面（实验历史沉淀 + 检索复用）** — 对应 P4，中后期。
