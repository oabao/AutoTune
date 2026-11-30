# P0 阶段设计理解（Design Understanding）

> 依据 plan.md 第 15 节 Step 1 生成。本阶段目标：整理设计文档、建立工程基础。

## 1. 本阶段目标

- 整理已有设计文档，建立索引。
- 初始化 Go 项目工程结构。
- 建立工程规范与架构基线。
- 识别设计缺口与冲突。

## 2. 设计文档索引（D01~D11）

见 ROADMAP.md「设计文档对照」表。**缺口：D10、D11 缺失**（影响 P7/P8）。

## 3. 模块依赖关系

```
                    Control Plane（控制平面）
                          │ 治理/任务/审批
                          ▼
                    RSI Core（智能决策）
                 ┌────────┼────────┐
                 ▼        ▼        ▼
           Adapter     Experiment  Knowledge
           Plane       Plane       Plane
           （接入）     （执行）     （知识）
```

依赖方向（上层依赖下层，下层不依赖上层）：
- Control Plane → RSI Core（创建任务、查询状态）
- RSI Core → Adapter（程序接入）、Experiment（实验执行）、Knowledge（知识检索）
- Experiment → Adapter（Worker 内部运行 Adapter）
- Knowledge ← RSI Core（检索）、← Experiment（实验沉淀）

## 4. 核心数据流

```
用户 → Control Plane → RSI Core → 生成候选 → Experiment → Benchmark → Evaluator → 知识沉淀 → 下一轮
```

## 5. 设计冲突清单（P0 发现）

| # | 冲突点 | 说明 | 处理 |
|---|---|---|---|
| C01 | 文档版本号不一致（V1.0~V1.9） | 各模块文档版本独立演进，同一概念定义有细微差异 | 以最新版本为准，冲突时记录 |
| C02 | 技术栈 Go vs Python | 控制面建议 Go，Agent Runtime 建议 Python | 非冲突，是分工（DEC-001 已决策 Go 为主） |
| C03 | 服务拆分粒度 | 「模块化单体」 vs 「微服务」 | 采用渐进拆分（文档明确建议） |

## 6. 尚未定义的接口清单

| # | 缺失接口 | 关联 | 说明 |
|---|---|---|---|
| I01 | Production 闭环接口（晋级/审批/灰度/回滚） | D10 缺失 | P7 前需补设计 |
| I02 | 全局资源优化接口（资源拓扑/干扰/配额） | D11 缺失 | P8 前需补设计 |

## 7. 设计约束（必须遵守）

1. RSI Core 不依赖 Pulsar/StarRocks 具体实现。
2. 三条铁律：正确性优先、硬约束优先、多目标 Pareto。
3. 目标程序执行必须经 Worker/Sandbox。
4. Evaluator 独立于 Optimizer。
5. 所有不可逆变更版本化。

## 8. 需要补充的设计

- D10：Production Deployment & Closed-loop Rollout V2.0（P7 前）
- D11：Multi-Program Optimization & Global Resource Optimization V2.1（P8 前）
