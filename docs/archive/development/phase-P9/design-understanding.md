# P9 阶段设计理解 — Meta-Optimizer 与 RSI 自我进化

> 依据 D02 §10（Meta-Optimizer）+ D07 §10（RSI 自我改进）+ plan.md 第 14 节。

## 1. 阶段目标

让 RSI 优化自身：策略版本化 + 历史任务回放 + 影子评估，使系统越来越高效地找到优化方案。

## 2. 核心原则（D02 §10.2 / D07 §10）

1. **策略版本化**：Strategy V1 → Meta-Optimizer → Candidate V2 → Offline Evaluation → Shadow → Approval → V2。
2. **不允许 Meta-Optimizer 自行修改**：Evaluator 规则、正确性约束、安全策略、权限、Worker 隔离、生产变更门禁。
3. **可优化对象**：Prompt、搜索算法、候选排序、实验预算分配、知识检索、Agent 工作流配置。
4. **新策略必须在独立任务集验证**，不能只在产生它的原始任务上验证（防过拟合）。

## 3. 关键数据结构

### 3.1 Strategy（D07 §10）

Strategy{ID, Version, Type, Config, Status}。Type：search_algorithm / candidate_ranking / budget_allocation / knowledge_retrieval / prompt。

Status：CANDIDATE → (shadow passed) → APPROVED → ACTIVE / RETIRED。

### 3.2 策略晋级流程（D07 §10）

Candidate → Offline Evaluation（历史回放）→ Shadow Evaluation（新旧对比）→ Approval → ACTIVE。

### 3.3 策略回滚

ACTIVE 策略出问题时回滚到上一个 ACTIVE 版本。

## 4. 模块映射

| 模块 | 文件 |
|---|---|
| Strategy Registry | `strategy.go` |
| Historical Task Replay | `replay.go` |
| Shadow Evaluation | `shadow.go` |
| Meta-Optimizer（策略生成/评价/晋级/回滚） | `meta.go` |

## 5. 验收标准（plan.md §14.3）

生成新策略；独立任务集验证；Replay 历史任务；Shadow 评估；比较新旧；回滚；不允许改安全约束/正确性门禁/生产审批。

## 6. MVP 边界（诚实声明）

- 策略 Config 为结构化参数（MVP 规则化）；真实 LLM Prompt 优化在接模型网关后。
- Replay/Shadow 用内存任务集模拟（真实历史任务需接持久化）。

## 7. 需要补充的设计

- 无阻塞缺口。D02/D07 完整。
