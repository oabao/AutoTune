# P2 阶段设计理解 — Generic Adapter SDK 与程序接入

> 依据 D03《Language Adapter SDK 与通用程序接入体系设计 V1.5》+ plan.md 第 7 节。
> 本文档是 P2 阶段开发前的设计理解，用于对齐实现与设计。

## 1. 阶段目标

让任意程序无需修改 RSI Core 即可通过标准化 Adapter 接入，实现统一的分析、调优、实验和评价。
P2 只做「通用接入协议」这一层（D03 Phase 1），优先实现 Go Adapter。

## 2. 涉及模块

- `internal/adapter`：Manifest、SDK 接口、Registry、Go Language Adapter。
- `examples/`（或 `cmd/` 下独立目录）：P2-04 的通用 Go 示例程序。

## 3. 依赖模块

- P1 的 `internal/model`（Adapter 实体、Program 实体已存在）。
- `internal/store`（Registry 需要持久化时使用 Repository）。

## 4. 输入与输出

- 输入：Adapter Manifest、目标程序（源码/二进制/配置）、AdapterContext。
- 输出：结构化 AdapterResult（status/process_id/health/metrics/parameters/errors）。

## 5. 关键数据结构

### 5.1 Adapter 三层次（D03 §1.3）

- Generic Adapter：程序发现、环境检查、启停、参数注入、基础指标、Benchmark、正确性检查。
- Language Adapter：Go=pprof/go test/go build；C++=perf/CMake；Java=JFR/Maven；Python=py-spy/pytest；Rust=cargo/Criterion。
- Domain Adapter：Pulsar/StarRocks 等领域能力，可组合多个 Language Adapter。

### 5.2 能力分级 L0~L4（D03 §2.1）

L0 Observe → L1 Parameter Tuning → L2 Benchmark → L3 Source Optimization → L4 Advanced。

### 5.3 Manifest（D03 §2.2）

Adapter 元数据 + 能力声明 + profilers/build_systems/test_frameworks/架构/OS 支持。
**Manifest 是能力声明，不是能力证明**——注册时必须通过 Contract Test。

### 5.4 统一参数模型（D03 §4.3）

name/type/scope/default/constraints{min,max}/mutability/restart_required/version_compatibility/source。
参数 Schema 必须绑定程序版本。

### 5.5 统一指标模型（D03 §8.3）

指标含单位，且需要方向（越低越好 lower_is_better）供多目标评价使用。

## 6. SDK 接口（D03 §3.1，12 个核心接口）

describe / discover / validate_environment / inspect / discover_parameters /
apply_configuration / start / stop / health_check / collect_metrics / benchmark / validate_correctness

扩展接口（P2 仅定义、Go 预留）：
- SourceOptimizationAdapter：parse_source/analyze_source/locate_hotspots/apply_patch/build/run_tests。
- DistributedSystemAdapter：discover_components/discover_topology/collect_cluster_metrics/apply_cluster_configuration/validate_cluster_health。

## 7. 接口设计原则（D03 §3.3）

1. 结构化数据（不允许自然语言作为协议结果）。
2. 幂等（重复 apply_configuration 不产生配置累积）。
3. 耗时操作异步（构建/测试/Profile/Benchmark 返回 Job ID，由 Experiment Manager 管理）。
4. 审计信息（谁/哪个 Task/哪个 Candidate/哪个 Worker/哪个 Adapter 版本/改了什么/命令/Artifact）。

## 8. 设计约束

- RSI Core 不直接依赖任何具体语言。
- Adapter 不具备某项能力时必须明确降级，不允许 Agent 绕过协议。
- 所有源码修改/构建/Benchmark/集群操作必须在受控 Worker 中执行（P3 实现）。
- P2 阶段 Adapter 直接运行在本进程（未接 Sandbox），Sandbox 隔离在 P3 落地。

## 9. 需要补充的设计

- 无。D03 完整，P2 可直接实施。
