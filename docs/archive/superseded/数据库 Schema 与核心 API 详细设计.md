# RSI 通用程序自动调优平台
# 数据库 Schema 与核心 API 详细设计

**文档版本：** V1.3  
**设计范围：** 数据库模型、核心实体、API、事件模型、数据一致性  
**技术基线：** PostgreSQL + ClickHouse + S3 兼容对象存储 + NATS JetStream

---

# 1. 数据架构总体设计

## 1.1 数据存储分层

RSI 平台的数据具有明显不同的访问模式：

- 任务和状态数据：频繁读写，需要事务一致性。
- 实验指标：数据量大，需要高效聚合分析。
- Profile 和日志：体积大，需要低成本存储。
- 优化知识：需要结构化检索和语义检索。
- 策略版本：需要版本管理和可复现。

不建议全部放进一个数据库。

建议采用四类存储。

| 存储 | 技术 | 主要职责 |
|---|---|---|
| 事务数据库 | PostgreSQL | 项目、任务、Agent、Candidate、Experiment、Strategy |
| 时序分析数据库 | ClickHouse | CPU、Memory、Latency、Throughput、Profile 聚合指标 |
| 对象存储 | S3 / RustFS | Profile、日志、Patch、构建制品、Benchmark 原始数据 |
| 向量检索 | pgvector | 优化案例、失败案例、知识语义检索 |

第一阶段可以直接使用 PostgreSQL + pgvector，不必引入独立向量数据库。

## 1.2 数据关系总览

```text
Project
  |
  +-- Program
  |     |
  |     +-- Program Version
  |     |
  |     +-- Program Model
  |
  +-- Optimization Task
        |
        +-- Optimization Goal
        |
        +-- Task Iteration
        |     |
        |     +-- Agent Run
        |     |
        |     +-- Finding
        |     |
        |     +-- Hypothesis
        |     |
        |     +-- Candidate
        |            |
        |            +-- Candidate Change
        |            |
        |            +-- Experiment
        |                   |
        |                   +-- Experiment Metric
        |                   |
        |                   +-- Correctness Result
        |                   |
        |                   +-- Evaluation
        |
        +-- Pareto Candidate
        |
        +-- Strategy Version
        |
        +-- Knowledge Reference
```

需要注意：

Task 是一次完整的优化任务；Iteration 是该任务中的一轮优化；Candidate 是一个待验证的修改方案；Experiment 是 Candidate 在特定环境和负载下的一次实际执行。

这几个实体不能合并。

---

# 2. PostgreSQL 核心数据库设计

## 2.1 命名规范

建议：

- 表名：snake_case。
- 主键：UUID。
- 业务标识：独立 ID 字段。
- 时间字段：TIMESTAMPTZ。
- 可扩展属性：JSONB。
- 状态字段：VARCHAR + 应用层状态机校验。
- 软删除：deleted_at，仅适用于需要恢复的业务对象。

统一公共字段：

```sql
id UUID PRIMARY KEY,
created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
```

对于实验和版本类数据，原则上不允许原地修改历史内容。

## 2.2 Project：项目表

```sql
CREATE TABLE rsi_project (
    id UUID PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    description TEXT,
    owner_id VARCHAR(128) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    metadata JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);

CREATE INDEX idx_rsi_project_owner
ON rsi_project(owner_id);
```

一个 Project 可以管理多个目标程序。

## 2.3 Program：目标程序表

```sql
CREATE TABLE rsi_program (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES rsi_project(id),
    name VARCHAR(128) NOT NULL,
    program_type VARCHAR(64) NOT NULL,
    language VARCHAR(64),
    runtime VARCHAR(64),
    architecture VARCHAR(64),
    source_type VARCHAR(32) NOT NULL,
    source_uri TEXT,
    default_branch VARCHAR(128),
    metadata JSONB NOT NULL DEFAULT '{}',
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_rsi_program_project
ON rsi_program(project_id);
```

program_type 不应该限定为某些固定产品类型。

建议允许：

- service
- executable
- library
- batch
- distributed_application
- custom

也允许用户定义自定义类型。

## 2.4 Program Version：程序版本表

```sql
CREATE TABLE rsi_program_version (
    id UUID PRIMARY KEY,
    program_id UUID NOT NULL REFERENCES rsi_program(id),
    version_name VARCHAR(128),
    source_commit VARCHAR(128),
    source_hash VARCHAR(128) NOT NULL,
    dependency_hash VARCHAR(128),
    build_hash VARCHAR(128),
    manifest JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE(program_id, source_hash, dependency_hash, build_hash)
);
```

Program Version 是一个不可变的程序输入快照。

需要特别区分：

- Source Hash：源码。
- Dependency Hash：依赖。
- Build Hash：编译配置。
- Environment Hash：运行环境。

它们不能简单合并成一个源码版本号。

## 2.5 Program Model：程序模型表

```sql
CREATE TABLE rsi_program_model (
    id UUID PRIMARY KEY,
    program_id UUID NOT NULL REFERENCES rsi_program(id),
    program_version_id UUID NOT NULL REFERENCES rsi_program_version(id),
    model_version INTEGER NOT NULL,
    model_type VARCHAR(64) NOT NULL,
    model_uri TEXT,
    model_hash VARCHAR(128) NOT NULL,
    summary JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE(program_version_id, model_version, model_type)
);
```

完整 AST、Call Graph、依赖图和运行时分析数据不建议直接存入 PostgreSQL。

大型模型文件存对象存储，数据库只保存索引和摘要。

---

# 3. Goal 与 Task 数据模型

## 3.1 Optimization Goal

```sql
CREATE TABLE rsi_goal (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES rsi_project(id),
    program_id UUID NOT NULL REFERENCES rsi_program(id),
    name VARCHAR(128) NOT NULL,
    objective JSONB NOT NULL,
    constraints JSONB NOT NULL,
    modification_scope JSONB NOT NULL,
    correctness_contract JSONB NOT NULL,
    protection_policy JSONB NOT NULL,
    created_by VARCHAR(128) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

objective 示例：

```json
{
  "type": "multi_objective",
  "directions": {
    "cpu_seconds_per_unit": "minimize",
    "peak_rss_bytes": "minimize"
  },
  "pareto": true
}
```

constraints 示例：

```json
{
  "throughput": {
    "operator": ">=",
    "value": 10000,
    "unit": "requests/second"
  },
  "p99_latency": {
    "operator": "<=",
    "value": 100,
    "unit": "ms"
  },
  "error_rate": {
    "operator": "<=",
    "value": 0.001
  }
}
```

不要把不同单位的 CPU、Memory 和 Throughput 直接合并计算。

## 3.2 Optimization Task

```sql
CREATE TABLE rsi_task (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES rsi_project(id),
    program_id UUID NOT NULL REFERENCES rsi_program(id),
    goal_id UUID NOT NULL REFERENCES rsi_goal(id),
    baseline_version_id UUID REFERENCES rsi_program_version(id),

    name VARCHAR(128) NOT NULL,
    status VARCHAR(32) NOT NULL,
    current_iteration INTEGER NOT NULL DEFAULT 0,

    max_experiments INTEGER NOT NULL DEFAULT 100,
    max_duration_seconds BIGINT,
    max_compute_budget JSONB,

    budget_consumed JSONB NOT NULL DEFAULT '{}',
    stop_reason TEXT,

    created_by VARCHAR(128) NOT NULL,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_rsi_task_program
ON rsi_task(program_id, created_at DESC);

CREATE INDEX idx_rsi_task_status
ON rsi_task(status);
```

Task 负责管理整个优化生命周期。

预算不能只计算实验次数，还应记录：

- LLM Token。
- Worker CPU 时间。
- Worker Memory。
- Benchmark 时间。
- 构建时间。
- 对象存储用量。

## 3.3 Task Iteration

```sql
CREATE TABLE rsi_task_iteration (
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES rsi_task(id),
    iteration_no INTEGER NOT NULL,
    strategy_version_id UUID,
    planner_output JSONB NOT NULL DEFAULT '{}',
    status VARCHAR(32) NOT NULL,
    start_reason TEXT,
    stop_reason TEXT,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE(task_id, iteration_no)
);
```

Iteration 是一个优化周期。

例如：

- Iteration 1：参数扫描。
- Iteration 2：源码热点优化。
- Iteration 3：组合优化。
- Iteration 4：Meta-Optimizer 改进搜索策略。

---

# 4. Agent 数据模型

## 4.1 Agent Registry

```sql
CREATE TABLE rsi_agent_definition (
    id UUID PRIMARY KEY,
    agent_name VARCHAR(64) NOT NULL,
    agent_type VARCHAR(64) NOT NULL,
    agent_version VARCHAR(64) NOT NULL,
    model_provider VARCHAR(64),
    model_name VARCHAR(128),
    prompt_version VARCHAR(64),
    tool_permissions JSONB NOT NULL DEFAULT '[]',
    config JSONB NOT NULL DEFAULT '{}',
    enabled BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE(agent_name, agent_version)
);
```

Agent Definition 描述 Agent 的能力和配置，不代表一次实际执行。

## 4.2 Agent Run

```sql
CREATE TABLE rsi_agent_run (
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES rsi_task(id),
    iteration_id UUID NOT NULL REFERENCES rsi_task_iteration(id),
    agent_definition_id UUID NOT NULL REFERENCES rsi_agent_definition(id),

    parent_run_id UUID REFERENCES rsi_agent_run(id),
    run_type VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,

    input_context JSONB NOT NULL DEFAULT '{}',
    output_context JSONB NOT NULL DEFAULT '{}',

    model_provider VARCHAR(64),
    model_name VARCHAR(128),
    prompt_hash VARCHAR(128),

    input_tokens BIGINT DEFAULT 0,
    output_tokens BIGINT DEFAULT 0,
    latency_ms BIGINT,

    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    error_message TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_agent_run_task
ON rsi_agent_run(task_id, iteration_id);
```

建议将 Agent 完整推理日志放对象存储，数据库只保存摘要、Token 成本、输入输出引用和状态。

同时需要支持敏感信息脱敏和日志保留策略。

## 4.3 Agent Task

如果未来需要并行 Agent，建议增加独立任务表。

```sql
CREATE TABLE rsi_agent_task (
    id UUID PRIMARY KEY,
    iteration_id UUID NOT NULL REFERENCES rsi_task_iteration(id),
    agent_type VARCHAR(64) NOT NULL,
    task_payload JSONB NOT NULL,
    priority INTEGER NOT NULL DEFAULT 100,
    status VARCHAR(32) NOT NULL,
    assigned_run_id UUID REFERENCES rsi_agent_run(id),
    deadline TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Agent Task 负责排队和调度；Agent Run 负责记录实际执行。

---

# 5. Finding 与 Hypothesis 数据模型

## 5.1 Finding：性能发现

```sql
CREATE TABLE rsi_finding (
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES rsi_task(id),
    iteration_id UUID NOT NULL REFERENCES rsi_task_iteration(id),
    agent_run_id UUID REFERENCES rsi_agent_run(id),

    finding_type VARCHAR(64) NOT NULL,
    severity VARCHAR(32),
    confidence NUMERIC(5,4),

    program_location JSONB,
    evidence JSONB NOT NULL,
    artifact_refs JSONB NOT NULL DEFAULT '[]',

    description TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Finding 必须有证据。

例如：

- CPU Profile。
- Heap Profile。
- Flame Graph。
- Call Graph。
- SQL Profile。
- Runtime Metrics。

不能只保存“AI 认为这里可能比较慢”。

## 5.2 Hypothesis：优化假设

```sql
CREATE TABLE rsi_hypothesis (
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES rsi_task(id),
    iteration_id UUID NOT NULL REFERENCES rsi_task_iteration(id),
    agent_run_id UUID REFERENCES rsi_agent_run(id),

    hypothesis_type VARCHAR(64) NOT NULL,
    description TEXT NOT NULL,

    related_findings JSONB NOT NULL DEFAULT '[]',
    proposed_changes JSONB NOT NULL,
    expected_effects JSONB NOT NULL,
    risk_assessment JSONB NOT NULL,

    validation_plan JSONB NOT NULL,
    confidence NUMERIC(5,4),

    status VARCHAR(32) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Hypothesis 和 Candidate 必须分开。

Hypothesis 是理论假设；Candidate 是可以实际构建和测试的修改方案。

---

# 6. Candidate 数据模型

## 6.1 Candidate 主表

```sql
CREATE TABLE rsi_candidate (
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES rsi_task(id),
    iteration_id UUID NOT NULL REFERENCES rsi_task_iteration(id),

    parent_candidate_id UUID REFERENCES rsi_candidate(id),
    hypothesis_id UUID REFERENCES rsi_hypothesis(id),

    candidate_type VARCHAR(64) NOT NULL,
    source_version_id UUID REFERENCES rsi_program_version(id),

    strategy_version_id UUID,
    status VARCHAR(32) NOT NULL,

    change_hash VARCHAR(128) NOT NULL,
    candidate_manifest JSONB NOT NULL,

    created_by_agent_run_id UUID REFERENCES rsi_agent_run(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE(task_id, change_hash)
);

CREATE INDEX idx_candidate_task
ON rsi_candidate(task_id, iteration_id);
```

## 6.2 Candidate Change

```sql
CREATE TABLE rsi_candidate_change (
    id UUID PRIMARY KEY,
    candidate_id UUID NOT NULL REFERENCES rsi_candidate(id),

    change_type VARCHAR(64) NOT NULL,
    target_path TEXT,
    before_value JSONB,
    after_value JSONB,

    patch_uri TEXT,
    patch_hash VARCHAR(128),

    risk_level VARCHAR(32),
    requires_restart BOOLEAN,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

change_type 可以包括：

- runtime_parameter
- source_patch
- build_flag
- dependency
- runtime_policy
- combined

所有源码 Patch 必须有 Hash 和存储位置。

不能只保存一个 LLM 生成的自然语言修改描述。

## 6.3 Candidate 版本原则

Candidate 一旦进入实验阶段，其修改内容必须不可变。

如果要修改，应创建新 Candidate，并关联 parent_candidate_id。

这样可以保证实验结果和源码版本一一对应。

---

# 7. Experiment 数据模型

## 7.1 Experiment 主表

```sql
CREATE TABLE rsi_experiment (
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES rsi_task(id),
    iteration_id UUID NOT NULL REFERENCES rsi_task_iteration(id),
    candidate_id UUID NOT NULL REFERENCES rsi_candidate(id),

    experiment_type VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,

    worker_id VARCHAR(128),
    execution_attempt INTEGER NOT NULL DEFAULT 1,

    source_hash VARCHAR(128) NOT NULL,
    config_hash VARCHAR(128) NOT NULL,
    environment_hash VARCHAR(128) NOT NULL,
    workload_hash VARCHAR(128) NOT NULL,

    experiment_spec_uri TEXT NOT NULL,
    manifest_uri TEXT,

    queued_at TIMESTAMPTZ,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,

    exit_code INTEGER,
    failure_reason TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_experiment_task
ON rsi_experiment(task_id, iteration_id);

CREATE INDEX idx_experiment_candidate
ON rsi_experiment(candidate_id);
```

一个 Candidate 可以有多个 Experiment。

例如：

- 不同负载。
- 不同环境。
- 多次重复实验。
- 正式 Benchmark。
- Diagnostic Profiling。

不能把它们合并为一次执行。

## 7.2 Experiment Artifact

```sql
CREATE TABLE rsi_experiment_artifact (
    id UUID PRIMARY KEY,
    experiment_id UUID NOT NULL REFERENCES rsi_experiment(id),

    artifact_type VARCHAR(64) NOT NULL,
    artifact_uri TEXT NOT NULL,
    artifact_hash VARCHAR(128),
    size_bytes BIGINT,

    metadata JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Artifact 类型：

- cpu_profile
- heap_profile
- flame_graph
- execution_log
- build_log
- test_report
- benchmark_report
- core_dump
- binary
- patch
- manifest

---

# 8. ClickHouse 性能指标模型

## 8.1 为什么不将指标放 PostgreSQL

假设：

- 每个实验持续 30 分钟。
- 每秒采集一次。
- 采集 20 个指标。
- 每天运行 1000 个实验。

数据规模：

30 × 60 × 20 × 1000 = 36,000,000 个指标值/天。

如果全部放 PostgreSQL，长期存储和聚合查询成本会比较高。

因此建议使用 ClickHouse。

## 8.2 统一指标表

```sql
CREATE TABLE rsi_experiment_metrics
(
    experiment_id UUID,
    task_id UUID,
    candidate_id UUID,

    timestamp DateTime64(3),
    metric_name LowCardinality(String),
    metric_value Float64,

    unit LowCardinality(String),
    labels Map(String, String)
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(timestamp)
ORDER BY
(
    experiment_id,
    metric_name,
    timestamp
);
```

建议指标：

CPU：

- cpu_usage_cores
- cpu_seconds
- cpu_seconds_per_request
- cpu_peak_cores

Memory：

- rss_bytes
- peak_rss_bytes
- heap_bytes
- allocation_bytes
- gc_bytes

Performance：

- throughput
- p50_latency_ms
- p95_latency_ms
- p99_latency_ms
- error_rate

Runtime：

- thread_count
- context_switches
- io_read_bytes
- io_write_bytes
- gc_pause_ms

## 8.3 指标设计原则

必须区分：

1. 瞬时指标。
2. 区间聚合指标。
3. 整次实验指标。

例如：

CPU Usage 是瞬时指标。

CPU-seconds 是一段时间的累计消耗。

CPU-seconds per request 是归一化指标。

对于不同吞吐量的实验，不能只比较 CPU 百分比，应该优先比较单位有效工作量的资源消耗。

同时，指标必须关联 workload_hash 和有效处理量，避免不同负载条件下的结果被错误比较。

## 8.4 Correctness Result

建议独立保存正确性验证结果：

```sql
CREATE TABLE rsi_correctness_result
(
    id UUID PRIMARY KEY,
    experiment_id UUID NOT NULL REFERENCES rsi_experiment(id),

    validation_type VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,

    expected_hash VARCHAR(128),
    actual_hash VARCHAR(128),

    details JSONB NOT NULL DEFAULT '{}',
    artifact_uri TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

验证类型：

- unit_test
- integration_test
- differential_test
- property_test
- fuzz_test
- output_compare
- invariant_check
- recovery_test
- workload_integrity

---

# 9. Evaluation 与 Pareto 数据模型

## 9.1 Evaluation

```sql
CREATE TABLE rsi_evaluation
(
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES rsi_task(id),
    candidate_id UUID NOT NULL REFERENCES rsi_candidate(id),

    evaluation_version VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,

    correctness_passed BOOLEAN NOT NULL,
    constraints_passed BOOLEAN NOT NULL,

    baseline_metrics JSONB NOT NULL,
    candidate_metrics JSONB NOT NULL,

    improvement JSONB NOT NULL,
    confidence JSONB NOT NULL DEFAULT '{}',

    decision_reason TEXT,
    evaluated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Evaluation 记录的是一次独立评价。

同一个 Candidate 可以随着补充实验产生新的 Evaluation，但旧评价不能被覆盖。

## 9.2 Pareto Front

```sql
CREATE TABLE rsi_pareto_member
(
    id UUID PRIMARY KEY,
    task_id UUID NOT NULL REFERENCES rsi_task(id),
    candidate_id UUID NOT NULL REFERENCES rsi_candidate(id),
    evaluation_id UUID NOT NULL REFERENCES rsi_evaluation(id),

    objective_values JSONB NOT NULL,
    generation INTEGER NOT NULL,

    active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    UNIQUE(task_id, candidate_id, generation)
);
```

Pareto Front 必须关联 Evaluation 版本。

当新的有效实验出现时，需要重新计算 Pareto 集，而不是简单追加。

---

# 10. Strategy 与 Meta-Optimizer 数据模型

## 10.1 Strategy Definition

```sql
CREATE TABLE rsi_strategy
(
    id UUID PRIMARY KEY,
    strategy_name VARCHAR(128) NOT NULL,
    strategy_type VARCHAR(64) NOT NULL,
    description TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

## 10.2 Strategy Version

```sql
CREATE TABLE rsi_strategy_version
(
    id UUID PRIMARY KEY,
    strategy_id UUID NOT NULL REFERENCES rsi_strategy(id),

    version VARCHAR(64) NOT NULL,
    parent_version_id UUID REFERENCES rsi_strategy_version(id),

    strategy_config JSONB NOT NULL,
    prompt_uri TEXT,
    workflow_uri TEXT,

    artifact_hash VARCHAR(128) NOT NULL,
    status VARCHAR(32) NOT NULL,

    created_by VARCHAR(128),
    approved_by VARCHAR(128),

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    approved_at TIMESTAMPTZ,

    UNIQUE(strategy_id, version)
);
```

## 10.3 Strategy Evaluation

```sql
CREATE TABLE rsi_strategy_evaluation
(
    id UUID PRIMARY KEY,
    strategy_version_id UUID NOT NULL
        REFERENCES rsi_strategy_version(id),

    evaluation_dataset_hash VARCHAR(128) NOT NULL,
    baseline_strategy_version_id UUID,

    metrics JSONB NOT NULL,
    status VARCHAR(32) NOT NULL,

    report_uri TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Meta-Optimizer 产生的新策略必须先经过独立评价。

建议使用历史任务回放、独立任务集和 Shadow Evaluation。

只有经过审批的策略版本才能成为正式默认版本。

---

# 11. Knowledge 数据模型

## 11.1 Knowledge Entry

```sql
CREATE TABLE rsi_knowledge
(
    id UUID PRIMARY KEY,

    knowledge_type VARCHAR(64) NOT NULL,
    title VARCHAR(256) NOT NULL,
    content TEXT NOT NULL,

    language VARCHAR(64),
    runtime VARCHAR(64),
    program_type VARCHAR(64),

    preconditions JSONB NOT NULL DEFAULT '{}',
    risks JSONB NOT NULL DEFAULT '{}',
    evidence_refs JSONB NOT NULL DEFAULT '[]',

    confidence NUMERIC(5,4),
    verification_status VARCHAR(32) NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

## 11.2 Knowledge Embedding

如果使用 pgvector：

```sql
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE rsi_knowledge_embedding
(
    knowledge_id UUID PRIMARY KEY
        REFERENCES rsi_knowledge(id),

    embedding_model VARCHAR(128) NOT NULL,
    embedding vector(1536) NOT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

1536 只是示例维度，实际必须和选用的 Embedding 模型一致。

## 11.3 知识可信度

知识建议区分：

- PROPOSED：AI 提出的推测。
- EXPERIMENTAL：已经有实验，但证据不足。
- VERIFIED：经过正确性和性能验证。
- REPRODUCED：在独立环境复现。
- INVALIDATED：后来被实验推翻。

这是非常重要的设计。

否则，模型可能不断引用过去未经验证的推测，最终形成错误知识循环。

---

# 12. Adapter 和 Worker 注册表

这部分延续前面的 Adapter SDK 设计。

建议增加：

- rsi_adapter_definition
- rsi_adapter_version
- rsi_adapter_capability
- rsi_worker
- rsi_worker_heartbeat

Adapter Registry 需要记录：

- Adapter 类型。
- SDK 版本。
- 支持的语言。
- 支持的运行时。
- 支持的目标程序类型。
- 支持的程序版本。
- 所需权限。
- 参数 Schema。
- 兼容性约束。

Worker Registry 需要记录：

- Worker ID。
- Worker 类型。
- CPU/Memory 能力。
- GPU 能力（如有）。
- 可用 Adapter。
- 当前任务。
- 心跳时间。
- 运行状态。

Worker 的能力应由 Scheduler 用于任务匹配，而不是让 Agent 自己任意选择 Worker。

---

# 13. 核心 API 设计

建议采用 REST + gRPC + 事件消息三种接口。

REST：用户和控制面。

gRPC：RSI Core、Worker、Adapter 之间的内部通信。

NATS JetStream：异步任务和状态事件。

## 13.1 创建优化任务

```http
POST /api/v1/tasks
Content-Type: application/json
```

请求：

```json
{
  "program_id": "uuid",
  "goal_id": "uuid",
  "baseline_version_id": "uuid",
  "name": "CPU and Memory Optimization",
  "budget": {
    "max_experiments": 200,
    "max_duration_hours": 24,
    "max_llm_tokens": 1000000
  },
  "options": {
    "enable_source_optimization": true,
    "enable_parameter_optimization": true,
    "enable_meta_optimization": false
  }
}
```

响应：

```json
{
  "task_id": "uuid",
  "status": "CREATED",
  "created_at": "2026-11-25T10:00:00Z"
}
```

## 13.2 查询任务状态

```http
GET /api/v1/tasks/{task_id}
```

响应：

```json
{
  "task_id": "uuid",
  "status": "OPTIMIZING",
  "current_iteration": 3,
  "progress": {
    "completed_experiments": 45,
    "running_experiments": 5,
    "failed_experiments": 3
  },
  "budget": {
    "experiments_remaining": 147
  }
}
```

## 13.3 暂停和恢复任务

```http
POST /api/v1/tasks/{task_id}/pause

POST /api/v1/tasks/{task_id}/resume

POST /api/v1/tasks/{task_id}/cancel
```

暂停任务不应直接杀死所有 Worker 进程。

应由 Experiment Manager 根据实验阶段决定：

- 未执行任务直接暂停。
- 正在运行的 Benchmark 完成当前安全边界后暂停。
- 可以安全中止的实验执行取消。
- 正在进行数据清理的实验完成清理。

## 13.4 查询 Candidate

```http
GET /api/v1/tasks/{task_id}/candidates
```

支持过滤：

- candidate_type
- status
- iteration
- parent_candidate_id
- evaluation_status

## 13.5 查询 Patch

```http
GET /api/v1/candidates/{candidate_id}/diff
```

返回：

- Patch 文件。
- Patch Hash。
- 修改说明。
- 修改文件列表。
- 风险评估。
- 对应 Hypothesis。

## 13.6 查询实验结果

```http
GET /api/v1/experiments/{experiment_id}
```

```http
GET /api/v1/experiments/{experiment_id}/metrics
```

```http
GET /api/v1/experiments/{experiment_id}/artifacts
```

大型 Profile 不直接通过 API 返回二进制内容。

应返回带访问权限控制的对象存储下载地址。

## 13.7 查询 Pareto Front

```http
GET /api/v1/tasks/{task_id}/pareto-front
```

返回：

```json
{
  "task_id": "uuid",
  "objectives": [
    "cpu_seconds_per_request",
    "peak_rss_bytes"
  ],
  "members": [
    {
      "candidate_id": "uuid",
      "cpu_seconds_per_request": 0.0008,
      "peak_rss_bytes": 1800000000,
      "throughput": 11000,
      "p99_latency_ms": 79
    }
  ]
}
```

---

# 14. 事件模型与消息机制

## 14.1 为什么需要事件驱动

RSI 的执行过程包含大量异步操作：

- Agent 执行。
- Candidate 生成。
- Worker 分配。
- Benchmark 完成。
- 评价完成。
- 策略更新。

不应该让一个 HTTP 请求一直等待整个优化任务完成。

建议使用事件驱动架构。

## 14.2 事件命名

建议采用：

```text
rsi.task.created
rsi.task.started
rsi.task.paused
rsi.task.completed

rsi.iteration.started
rsi.iteration.completed

rsi.agent.started
rsi.agent.completed
rsi.agent.failed

rsi.candidate.created
rsi.candidate.validated
rsi.candidate.rejected

rsi.experiment.queued
rsi.experiment.started
rsi.experiment.completed
rsi.experiment.failed

rsi.evaluation.completed
rsi.pareto.updated

rsi.strategy.proposed
rsi.strategy.evaluated
rsi.strategy.approved
```

## 14.3 事件统一格式

```json
{
  "event_id": "uuid",
  "event_type": "rsi.experiment.completed",
  "event_version": 1,
  "occurred_at": "2026-11-25T10:00:00Z",
  "task_id": "uuid",
  "iteration_id": "uuid",
  "aggregate_id": "uuid",
  "correlation_id": "uuid",
  "causation_id": "uuid",
  "payload": {
    "experiment_id": "uuid",
    "candidate_id": "uuid",
    "status": "COMPLETED"
  }
}
```

## 14.4 消息一致性

建议采用 Transactional Outbox。

核心业务事务：

1. 更新 PostgreSQL 状态。
2. 同一事务写入 Outbox。
3. Outbox Publisher 发布消息。
4. 消费者根据 event_id 去重。
5. 更新自己的业务状态。

不能依赖 PostgreSQL 更新成功后直接发送消息，因为服务可能在两者之间崩溃。

同时，JetStream 至少一次投递意味着消费者必须支持幂等处理。

## 14.5 任务状态和消息状态

数据库是业务状态的权威来源。

消息队列是任务分发和事件传播机制。

不能把消息队列中的消息是否存在作为任务状态的唯一依据。

---

# 15. 数据一致性与并发控制

## 15.1 状态机校验

所有状态变更必须经过状态机校验。

例如：

```text
CREATED -> QUEUED
QUEUED -> PREPARING
PREPARING -> BUILDING
BUILDING -> TESTING
TESTING -> BENCHMARKING
BENCHMARKING -> VALIDATING
VALIDATING -> COMPLETED
```

不允许任意跳转。

## 15.2 乐观锁

对 Task 和 Experiment 建议增加：

```sql
version BIGINT NOT NULL DEFAULT 0
```

更新时：

```sql
UPDATE rsi_task
SET status = 'PAUSED',
    version = version + 1,
    updated_at = now()
WHERE id = :id
  AND version = :expected_version;
```

如果更新行数为 0，说明状态已经被其他执行者修改，需要重新读取。

## 15.3 幂等性

以下接口必须支持 Idempotency-Key：

- 创建 Task。
- 创建 Experiment。
- Worker Claim。
- 提交实验结果。
- 创建 Candidate。

特别是 Worker 结果提交，必须避免网络重试导致同一个实验被重复计入。

## 15.4 Worker 租约

Worker Claim 任务时需要获取 Lease：

- lease_id。
- lease_expire_at。
- heartbeat_at。
- attempt_no。

Worker 失联后，Scheduler 判断租约是否到期，再决定是否重新调度。

不能因为 Worker 心跳暂时丢失就立即认定实验失败。

对于具有外部副作用的实验，需要先执行资源隔离和清理，再重新执行。

---

# 16. 数据保留和归档策略

不同数据应采用不同生命周期。

| 数据 | 建议策略 |
|---|---|
| Task | 长期保存 |
| Candidate | 长期保存 |
| Evaluation | 长期保存 |
| Strategy Version | 长期保存 |
| 实验原始指标 | 按策略保留 |
| Profile | 热数据与冷数据分层 |
| Build Artifact | 按项目策略保留 |
| Worker 日志 | 设置保留周期 |
| Agent 调试日志 | 脱敏后按周期归档 |

需要区分：

- 业务元数据。
- 可复现所需数据。
- 调试临时文件。

不能因为对象存储清理就导致历史优化结果无法复现。

对于被标记为 VERIFIED 或 REPRODUCED 的知识，至少要保留对应的实验 Manifest、关键指标和正确性报告引用。

---

# 17. 第一阶段建议实现的最小数据库集合

不要一开始就实现全部表。

建议 MVP 先完成以下 15 张核心表：

| 表 | 优先级 |
|---|---|
| rsi_project | P0 |
| rsi_program | P0 |
| rsi_program_version | P0 |
| rsi_goal | P0 |
| rsi_task | P0 |
| rsi_task_iteration | P0 |
| rsi_agent_definition | P0 |
| rsi_agent_run | P0 |
| rsi_finding | P0 |
| rsi_hypothesis | P0 |
| rsi_candidate | P0 |
| rsi_candidate_change | P0 |
| rsi_experiment | P0 |
| rsi_evaluation | P0 |
| rsi_experiment_artifact | P0 |

ClickHouse 第一阶段只需要统一指标表和必要的聚合视图。

Strategy、Knowledge、Pareto、复杂 Agent Task 可以随着功能推进逐步增加。

---

# 18. 数据模型验收标准

数据库和 API 设计完成后，至少验证以下场景：

1. 一个项目可以管理多个不同语言的程序。
2. 一个程序可以有多个不可变版本。
3. 一个 Task 可以包含多个 Iteration。
4. 一个 Iteration 可以调用多个不同 Agent。
5. 一个 Finding 可以关联多个 Hypothesis。
6. 一个 Hypothesis 可以产生多个 Candidate。
7. 一个 Candidate 可以执行多次 Experiment。
8. 一个 Experiment 必须绑定源码、配置、环境和负载 Hash。
9. 一个 Candidate 可以产生多次 Evaluation。
10. 一个 Task 可以维护动态更新的 Pareto 集。
11. 一个 Strategy 可以有多个不可变版本。
12. 一个 Strategy Version 可以通过历史任务回放进行评价。
13. Worker 失联后可以恢复任务调度。
14. 消息重复投递不会造成重复实验结果。
15. 历史实验可以依据 Manifest 重建运行环境。

**最终验收标准：从用户提交优化目标开始，到生成 Candidate、执行 Experiment、产生 Evaluation，再到更新 Strategy，整个过程都可以通过 Task ID 完整追溯。**