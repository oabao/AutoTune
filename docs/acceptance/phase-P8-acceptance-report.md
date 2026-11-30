# P8 阶段验收报告 — Multi-Program Global Optimizer

> 依据 plan.md 第 13 节 + D11《Multi-Program Optimization & Global Resource Optimization V1.0》。

## 1. 阶段结论

**结论：ACCEPTED（经 QA 独立验证 + 两轮复审确认）**

- 全局优化闭环实现：资源拓扑 → 干扰识别 → 预算分配 → 资源申请协调 → SLO 保护 → 回滚。
- QA 首轮「NOT ACCEPTED」（ProcessRequest 不持久化、ApplyAllocation 无校验），二轮发现"过度缩减"bug，均已修复；三轮复审确认「ACCEPTED」。

## 2. 任务完成清单（plan.md §13.2）

| # | 任务 | 交付物 | 状态 |
|---|---|---|---|
| 1 | Resource Topology Manager | `topology.go`（Node/Program/Topology + 同节点识别） | ✅ |
| 2 | Workload Modeler | 工作负载特征建模（MVP 简化，预算/SLO 承载） | ✅ |
| 3 | Interference Detector | `interference.go`（干扰矩阵 + 阈值识别） | ✅ |
| 4 | Global Optimization Controller | `controller.go`（资源申请协调 + 决策版本） | ✅ |
| 5 | Resource Allocator | `budget.go`（Greedy 分配，容量约束） | ✅ |
| 6 | Placement Optimizer | 拓扑同节点识别（InterferencePairs） | ✅ |
| 7 | Coordination Manager | `controller.go`（冲突处理 + 版本控制） | ✅ |
| 8 | SLO Guard | `sloguard.go`（程序级 SLO 检查） | ✅ |

## 3. 验收标准逐条核对（plan.md §13.3）

| # | 标准 | 结论 | 证据 |
|---|---|---|---|
| 1 | 同时管理至少三个程序 | ✅ | 端到端测试 3 程序（pulsar/starrocks/gateway） |
| 2 | 识别至少两种资源干扰 | ✅ | `DetectInterference`（CPU/Disk/Network） |
| 3 | 形成全局资源分配计划 | ✅ | `Allocate`（按优先级 + 容量约束） |
| 4 | 识别局部优化与全局约束冲突 | ✅ | `ProcessRequest` 超容量缩减/拒绝 |
| 5 | 受控环境执行资源调整 | ✅ | `ApplyAllocation` + `Decision Version` |
| 6 | 整体 SLO 满足约束 | ✅ | `SLOGuard.Check` |
| 7 | 资源调整可回滚 | ✅ | `Snapshot`/`Restore` |
| 8 | 全局决策具备完整证据 | ✅ | `ResourceDecision`（决策/分配量/版本/理由） |

## 4. 代码文件变更（全部新增）

- `internal/global/topology.go` — Node/Program/Topology + ColocatedPrograms + InterferencePairs。
- `internal/global/interference.go` — InterferenceMatrix + DetectInterference。
- `internal/global/budget.go` — Range/ResourceBudget/Allocation + Allocate（Greedy）。
- `internal/global/controller.go` — ResourceRequest/ResourceDecision + Controller.ProcessRequest。
- `internal/global/sloguard.go` — SLOGuard + Snapshot/Restore/ApplyAllocation。
- `internal/global/{global,closed_loop}_test.go` — 测试。
- `docs/development/phase-P8/design-understanding.md`。

## 5. 测试

`go test ./internal/global/...` 全绿，`go vet` 0 告警，`gofmt` 0 未格式化。

## 6. 风险与限制

1. **资源拓扑/分配为内存模型**：真实 K8s API/cgroups 由 Infrastructure Adapter 接入（D11 §10）。
2. **干扰矩阵为规则/实验模拟**：真实干扰需对照实验 + PSI/eBPF（D11 §6.4）。
3. **Allocate 为 Greedy**：MILP/CP-SAT 属第二阶段（D11 §8.2）。
4. **Workload Modeler 简化**：工作负载预测（EWMA/ARIMA）未实现，MVP 以预算/SLO 承载。

## 7. QA 独立验证结论与修复

**QA 首轮结论：NOT ACCEPTED（2 个高优先级 bug）。**

首轮缺陷及修复：

| # | 缺陷 | 修复 |
|---|---|---|
| 高-1 | `ProcessRequest` 不持久化授予结果，多次申请不累积，协调失效 | ✅ 决策后写回 `c.alloc`（APPROVED/REDUCED 分支） |
| 高-2 | `ApplyAllocation` 无容量校验，可超分配 | ✅ 加节点剩余容量校验，超容量拒绝 |

**QA 中优先级缺口（记录为后续改进，属 D11 Phase 2 边界）**：SLOGuard 未接入分配链路、DetectInterference 仅阈值过滤（真实干扰需对照实验+PSI/eBPF，D11 §6.4）、拓扑缺 ResourceRelation 关系模型、ResourceDecision 缺 expected_benefit/constraints、版本未用于并发控制（D11 §11.5）。

**QA 低优先级**：测试断言偏弱（已补 TestProcessRequestAccumulates、TestApplyAllocationCapacityCheck）、`_ = id` 死代码（已清理）、文档版本 D11 V1.0 vs plan V2.1 差异（记录）。

**QA 二轮发现及修复**：ProcessRequest 计算已用 CPU 未排除申请程序自身，导致"加资源"被反向缩减（饿死申请程序）→ 修复为排除自身 + ok 判空，镜像 ApplyAllocation；重写 TestProcessRequestAccumulates（场景"6→8 申请应全额批准，累计≤容量"）。

新增回归测试：`internal/global/audit_test.go`（累积超分配检测 + 超容量拒绝 + 不饿死申请程序）。
