# 架构基线（P0-04）

> 依据 D01（总体架构）+ D08（部署架构）+ D09（对象/状态机/接口）整理。

## 1. C4 Context（系统上下文）

```text
        ┌──────────────┐         ┌──────────────────┐
        │   性能工程师  │         │    开发者/审批人  │
        └──────┬───────┘         └────────┬─────────┘
               │                           │
               └───────────┬───────────────┘
                           ▼
                ┌─────────────────────┐
                │     RSI 平台        │
                │  (自动调优基础设施)  │
                └──────────┬──────────┘
                           │ 接入/调优
              ┌────────────┼────────────┐
              ▼            ▼            ▼
        ┌──────────┐ ┌──────────┐ ┌──────────┐
        │ Go 程序   │ │ Pulsar   │ │StarRocks │
        └──────────┘ └──────────┘ └──────────┘
```

## 2. Container（容器/服务）

```text
        Web Frontend ──► Control API ──► RSI Core
                              │
                    ┌─────────┼─────────┐
                    ▼         ▼         ▼
              Agent Runtime  Experiment  Knowledge
              (Python)       Scheduler   Service
                                 │
                            Worker (Go)
                                 │
                              Adapter
```

## 3. 模块依赖（internal/ 包划分）

```text
controlplane ──► optimizer ──► experiment ──► adapter
     │              │               │
     │              ▼               ▼
     └────────► evaluator ◄── candidate
                    │
                    ▼
                knowledge
```

依赖规则：上层依赖下层；`adapter` 为最底层，不依赖其他 internal 模块。

## 4. 核心数据流

```text
用户 → Control Plane → RSI Core → 生成候选 → Experiment → Benchmark
                                                        │
                                                        ▼
                     知识沉淀 ←── Evaluator ←── 正确性/约束/Pareto
```

## 5. 部署拓扑（MVP 单机 → 企业 K8s）

- MVP：单机，Control API + Worker + PostgreSQL（Docker）+ 目标程序本地进程。
- 企业：K8s 分节点池（控制面 / Agent / Worker 隔离）。

详细五平面架构与端到端旅程见 `architecture_plan.html`。
