# P7 阶段设计理解 — Production Optimization Plane

> 依据 D10《Production Deployment & Closed-loop Rollout V2.0》+ plan.md 第 12 节。

## 1. 阶段目标

在 Experiment Plane 与生产环境之间建立独立控制层，把实验验证过的候选**安全地**部署到生产，实现灰度、SLO 监控、异常停止与自动回滚。

## 2. 核心设计原则（D10 §1.3）

1. Evaluator 与 Production Controller 独立（Agent 不能宣称有效就部署）。
2. 实验通过 ≠ 生产可部署（还需兼容/风险/资源/回滚检查）。
3. 生产正确性优先于资源优化。
4. 生产部署必须可追溯。
5. 先灰度再扩大。
6. 回滚能力先于自动发布。
7. 控制面不能假设命令执行成功（必须核对实际状态）。

## 3. 关键数据结构

### 3.1 候选晋级状态机（D10 §3.2）

EXPERIMENTED→EVALUATED→PARETO_OPTIMAL→PROMOTION_REQUESTED→PROMOTION_CHECKING→APPROVED_FOR_STAGING→STAGING_VALIDATED→APPROVED_FOR_PRODUCTION→DEPLOYING→PRODUCTION_VALIDATED→PRODUCTION_ACTIVE
异常态：REJECTED/PROMOTION_FAILED/COMPATIBILITY_FAILED/RISK_REJECTED/WAITING_APPROVAL/STAGING_FAILED/DEPLOYMENT_FAILED/ROLLBACK_REQUIRED/ROLLED_BACK/SUPERSEDED/REVOKED。

### 3.2 风险等级 R0~R3（D10 §5.1）

R0 低风险可逆 / R1 普通参数 / R2 关键性能组件（需审批+灰度）/ R3 高风险结构变化（专项审批）。

### 3.3 灰度模式（D10 §7.1）

INSTANCE_CANARY / NODE_CANARY / TRAFFIC_CANARY / PARTITION_CANARY / SERIAL_ROLLOUT / SHADOW。

### 3.4 部署状态机（D10 §7.2）

PREPARE→PRECHECK→CANARY_DEPLOY→HEALTH_CHECK→OBSERVATION→CONTINUE/ABORT→…→FULL_ROLLOUT→FINAL_VALIDATION→COMPLETED。

### 3.5 回滚流程（D10 §9.3）

ROLLBACK_TRIGGERED→STOP_FURTHER_ROLLOUT→ACQUIRE_CHANGE_LOCK→INSPECT→RESTORE→VERIFY→HEALTH_CHECK→ROLLBACK_SUCCEEDED/FAILED。

### 3.6 SLO 评价（D10 §8.5）

Correctness==PASS && Availability>=min && Throughput>=min && P99<=max && ErrorRate<=max && Memory<=max。

## 4. 模块映射

| 模块 | 文件 | 职责 |
|---|---|---|
| Candidate Promotion | `promotion.go` | 晋级状态机 + 晋级检查 |
| Policy + Risk | `policy.go` | 风险评级 + 策略决策 |
| Change Approval | `approval.go` | 人工审批 |
| Deployment + Rollout | `deployment.go` | 部署计划 + 灰度状态机 |
| SLO Evaluator | `slo.go` | 生产 SLO 评价 |
| Rollback | `rollback.go` | 回滚流程 |

## 5. MVP 边界（诚实声明）

- Policy Engine 用规则化实现（生产接 OPA）；工作流引擎用进程内状态机（生产接 Temporal）。
- Production Adapter 用接口抽象（真实 K8s/领域 Adapter 在部署层接入）。
- 回滚/灰度「核对实际状态」用接口回调模拟，真实环境核对由 Production Adapter 实现。

## 6. 需要补充的设计

- 无阻塞缺口。D10 完整。
