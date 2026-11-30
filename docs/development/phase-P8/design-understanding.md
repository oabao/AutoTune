# P8 阶段设计理解 — Multi-Program Global Optimizer

> 依据 D11《Multi-Program Optimization & Global Resource Optimization V1.0》+ plan.md 第 13 节。

## 1. 阶段目标

在多个程序共享资源的情况下，自动识别资源竞争关系，联合优化资源分配，使系统整体效率最大化，同时保证各程序业务 SLO。

## 2. 核心原则

1. **单程序优化 ≠ 全局最优**：局部优化可能损害其他程序。
2. **Local Optimizer 不直接改资源**：必须向 Global Optimizer 申请（Resource Request Protocol）。
3. **全局 SLO 硬约束优先**：不能靠降低持久性/正确性换资源。
4. **资源决策带版本**：Decision Version + 版本检查，避免冲突覆盖。
5. **全局评价独立**：不能把各程序 Evaluation 简单相加。

## 3. 关键数据结构

### 3.1 资源拓扑（D11 §3.3/§4）

Node（CPU/Memory 容量 + 可分配量）→ 运行 Program（RUNS_ON）。资源关系：RUNS_ON/CONTAINS/SHARES/COLOCATED_WITH。

### 3.2 干扰矩阵（D11 §6.3）

I[i][j][r]：程序 i 在资源维度 r 上对程序 j 的干扰程度。资源维度：CPU/Memory/Disk/Network。

### 3.3 Resource Budget（D11 §11.2）

每程序 CPU/Memory 预算：min/target/max + priority（P0~P3）+ slo_policy。

### 3.4 资源申请协议（D11 §11.3）

Local Optimizer 提交请求 {requested_changes, expected_benefit, rollback_plan}；Global Optimizer 返回 {decision, allocated_budget, constraints, decision_version}。

## 4. 模块映射

| 模块 | 文件 |
|---|---|
| Resource Topology Manager | `topology.go` |
| Workload Modeler | `workload.go` |
| Interference Detector | `interference.go` |
| Resource Budget + Allocator | `budget.go` |
| Global Optimization Controller（状态机 + 协调） | `controller.go` |
| SLO Guard + Policy | `sloguard.go` |

## 5. 验收标准（plan.md §13.3）

同时管理≥3 程序；识别≥2 种干扰；形成全局分配计划；识别局部/全局冲突；受控执行调整；SLO 满足；可回滚；决策有证据。

## 6. MVP 边界（诚实声明）

- 资源拓扑/分配为内存模型（真实 K8s API 由 Infrastructure Adapter 接入，D11 §10）。
- 干扰矩阵为规则/实验模拟（真实干扰需对照实验 + PSI/eBPF，D11 §6.4）。
- Global Optimizer 用 Greedy 分配（MILP/CP-SAT 属第二阶段，D11 §8.2）。

## 7. 需要补充的设计

- 无阻塞缺口。D11 完整。
