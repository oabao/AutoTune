# ④ 实验执行层 · 与 codex 的共识定论

> ⚠️ 本文 :125 / :310 / :343 依赖的 23 节点执行路径已由 N32 废弃，见 docs/decisions/adr-001-④执行层以n32为准.md
>
> 本文档是 ④ 开工前的**唯一依据**。任何与本文档冲突的实现都视为错误。
> 达成时间：2026-12-05，达成方式：用户提问 → 我（Claude）与 codex 三轮往返 + 两轮事实核对 → 用户拍板。

## 0. 三轮讨论的结论来源

| 轮次 | 议题 | 产出 |
|---|---|---|
| 第 1 轮 | ④ 23 节点现状盘点、PR 切分、高危点、失败映射 | `/tmp/codex_4.md` |
| 第 2 轮 | 五处代码事实冲突（回滚/预热/状态/契约/PR 规模） | `/tmp/codex_4b.md` |
| 第 3 轮 | 用户拍板后，请 codex 对其余项给定论 | `/tmp/codex_4c.md` |
| 第 4 轮 | 纠正 codex 三处事实错误，求修正定论 | `/tmp/codex_4d.md` |

---

## 1. 用户拍板（不可再讨论）

### 1.1 回滚失败

**结论：保留原始指标数据，但禁止进入有效评价。**

| 情况 | 指标保留 | 可进评价 |
|---|---:|---:|
| 回滚成功且核验通过 | 是 | 是 |
| 回滚失败但可证明未改动外部状态 | 是 | 可进 |
| 回滚失败且状态未知 | 是（作为原始事实） | 否 |
| 回滚失败且确认环境仍为候选状态 | 是（作为诊断数据） | 否 |
| 回滚失败并污染后续实验 | 原实验保留，整批隔离 | 否 |

必须同时做：`Worker/Adapter 实例 → 隔离`，后续实验禁止继续使用该实例。

> 这一条推翻了 `internal/worker/executor.go:74` 现有的注释「回滚失败只忽略，不能把成功任务判失败」。
> 那条注释记录的是一个真实事故的修复（之前完全不回滚），但「只忽略」仍是不安全的一侧。
> 正确做法不是把 `defer` 改成"失败就丢 BenchmarkResult"，而是**保留事实、剥夺资格**。

### 1.2 预热失败

**结论：按错误类型分流，不一律阻断也不一律忽略。**

| 预热失败原因 | 处理 |
|---|---|
| 程序未启动 / 依赖不可达 / 部署失败 | **阻断**，判 `INFRASTRUCTURE_INVALID` |
| 瞬时抖动，且正式轮次正常、正确性通过 | 记 `warmup_degraded` 告警后**继续** |
| Adapter 声明预热是 readiness gate 且未就绪 | **阻断** |
| 预热阶段发现数据集/服务端/依赖不可用 | **阻断** |
| Adapter 不支持预热 | 直接跳过，不算失败 |

默认策略：通用 Adapter `WARN_AND_CONTINUE`；长驻服务、分布式 Adapter、需 JIT/缓存/连接就绪的 Adapter `BLOCK_ON_NOT_READY`。

> 推翻 `internal/benchmark/benchmark.go:147` 的 `_, _ = a.Benchmark(actx)`（无条件忽略错误）。
> 新语义：`Benchmark` 的错误必须分类，不能只返回裸 `error`。

---

## 2. 状态语义（codex 定论，已按事实纠正）

### 2.1 ④ 的 `ExperimentStatus` 固定 18 态

事实核对：`internal/experiment/experiment.go:21-40` 现有 **17** 态（codex 首轮误称 18）。
计算：17 − `WAITING_APPROVAL` + `INFRASTRUCTURE_INVALID` + `ROLLBACK_FAILED` = **18**。

新增两个：

```go
ExperimentInfrastructureInvalid ExperimentStatus = "INFRASTRUCTURE_INVALID"
ExperimentRollbackFailed        ExperimentStatus = "ROLLBACK_FAILED"
```

移除一个：`ExperimentWaitingApproval`（`experiment.go:38`）—— 审批属于 ③ 评价/晋级层，不属于执行层。

语义固定：

- `ENVIRONMENT_INVALID` —— 契约、环境、依赖、数据版本不一致
- `INFRASTRUCTURE_INVALID` —— 程序未启动、依赖不可达、部署失败等基础设施失败
- `ROLLBACK_FAILED` —— 回滚失败；原始指标保留，但**永远不得进入有效评价**
- `FAILED` —— 执行过程中的一般可重试失败
- `COMPLETED` —— 执行完成，**不代表评价通过**

### 2.2 三层状态不合并，只做投影

```text
④ ExperimentStatus（18 态，执行事实）
        ↓ ProjectExperimentStatus()
③ DispatchState（6 态，控制面投影）
        ↓ 取事实结果后
Evaluator 分类（INVALID / REGRESSION / PROMISING / PARETO_OPTIMAL / APPROVED）
```

投影函数位置：`internal/controlplane/experiment_dispatcher.go`

```go
func ProjectExperimentStatus(s experiment.ExperimentStatus) DispatchState
```

完整映射（**禁止用 default 兜底**）：

| ④ ExperimentStatus | ③ DispatchState |
|---|---|
| `CREATED` | `PENDING` |
| `VALIDATING` | `RUNNING` |
| `QUEUED` | `PENDING` |
| `PREPARING` | `RUNNING` |
| `BUILDING` | `RUNNING` |
| `TESTING` | `RUNNING` |
| `WARMING_UP` | `RUNNING` |
| `BENCHMARKING` | `RUNNING` |
| `COLLECTING` | `RUNNING` |
| `AGGREGATING` | `RUNNING` |
| `COMPLETED` | `SUCCEEDED` |
| `FAILED` | `FAILED` |
| `CANCELLED` | `CANCELLED` |
| `TIMEOUT` | `FAILED` |
| `RESOURCE_EXCEEDED` | `FAILED` |
| `ENVIRONMENT_INVALID` | `FAILED` |
| `INFRASTRUCTURE_INVALID` | `FAILED` |
| `ROLLBACK_FAILED` | `FAILED` |

**关键约束**：`SUCCEEDED` 的定义必须是「指标存在 + 正确性通过 + 回滚成功且核验通过」四项同时成立。少一项就投影成 `SUCCEEDED`，会造成「控制面已成功 → 评价层已采纳 → 执行面又失败」的不可逆错账。

`ROLLBACK_FAILED` 映射到 `FAILED` 后，③ 必须从结果载荷读取细分原因（`FailureReason = "ROLLBACK_FAILED"`），不能只靠 `DispatchState` 区分。

**防护测试**：18 个输入状态逐项断言，禁止 `default`；变异把 `ROLLBACK_FAILED` 改映射成 `SUCCEEDED` 必须失败。

### 2.3 ①-A 的 24 节点 与 ④ 的 23 节点 是两套

| | ①-A | ④ |
|---|---|---|
| 次数 | 一次性（契约冻结后不重跑） | 每次实验执行 |
| 节点数 | 24 | 23 |
| 落库表 | `access_runs` + `access_node_runs` | `experiment_node_runs` |
| 谁用 | ①-A 恢复用 | ④ 审计/恢复用 |

**④ 不复用 ①-A 的表。**

---

## 3. ContractHash（codex 定论）

位置：`internal/controlplane/freeze_hash.go:36`

**必须升级**：`rsi-contract-v1` → `rsi-contract-v2`
`contractAlgorithmVersion` 不变（`sha256-canonical-json-v1`，算法没改）。

### 3.1 纳入字段

```go
type ContractHashInput struct {
    SchemaVersion string `json:"schema_version"`

    ProgramID         string                     `json:"program_id"`
    CandidateSnapshot CandidateSnapshotHashInput `json:"candidate_snapshot"`
    Configuration     map[string]any             `json:"configuration"`
    Workload          benchmark.Workload         `json:"workload"`

    CorrectnessPolicyHash string `json:"correctness_policy_hash"`
    WarmupPolicyHash      string `json:"warmup_policy_hash"`
    RollbackPolicyHash    string `json:"rollback_policy_hash"`
    ResourcePolicyHash    string `json:"resource_policy_hash"`

    AdapterID      string `json:"adapter_id"`
    AdapterVersion string `json:"adapter_version"`

    CapabilityProfile adapter.CapabilityProfile `json:"capability_profile"`
    Discovery         DiscoveryResult           `json:"discovery"`
    Validation        ValidationContractInput   `json:"validation"`

    DependencyHash     string `json:"dependency_hash"`
    EnvFingerprint     string `json:"env_fingerprint"`
    DatasetVersionHash string `json:"dataset_version_hash"`
}

type CandidateSnapshotHashInput struct {
    CandidateHash string `json:"candidate_hash"`
    SourceHash    string `json:"source_hash"`
    BuildHash     string `json:"build_hash"`
    ArtifactHash  string `json:"artifact_hash"`
}
```

### 3.2 明确排除字段

```text
WorkerID  LeaseID  JobID  ExperimentID  RunID
Attempt   RetryNo  StartedAt  FinishedAt  CreatedAt  UpdatedAt
CleanupToken  随机 nonce  日志正文  运行时 PID
机器 hostname  临时工作目录  重试原因  调度队列时间
```

环境的稳定事实只能进 `EnvFingerprint`，不能把 hostname / WorkerID 写进契约。

### 3.3 规范化规则（12 条，缺一条就会「同一份契约两次算出不同 hash」）

1. 字符串 `TrimSpace`；枚举统一大写
2. map 按 key UTF-8 字节序升序转排序切片
3. 所有集合字段排序后序列化
4. 空 map 与 nil map 统一编码 `{}`
5. 空 slice 与 nil slice 统一编码 `[]`
6. 缺失可选字段用零值；禁止由调用顺序隐式补默认
7. 默认值必须在构造 `ContractHashInput` 前显式写入
8. 浮点用 `strconv.FormatFloat(v, 'g', -1, 64)`，禁止本地化格式
9. `NaN` / `+Inf` / `-Inf` 直接拒绝计算
10. 排除时间；duration 用整数毫秒或整数秒
11. JSON 用 `encoding/json.Marshal`，字段顺序由显式 canonical payload 决定
12. 最终：`sha256("rsi-contract-v2:" + canonical_json)`，输出 `sha256:<小写hex>`

### 3.4 QuadHash 不扩成五元组

保持四元组。改动只在：缓存**只接受 v2 契约的命中**，防止旧契约污染新实验。

---

## 4. 快照来源（codex 定论）

**④ 不得自行创建快照。**

| 快照类型 | 唯一产出者 | 函数/字段 |
|---|---|---|
| 基线快照 | ①-A 节点 23 | `runCollectBaselineNode()` @ `baseline_entry.go:137` → `BaselineOutput.Baseline` |
| 候选源码/配置快照 | ③ 持久化 + replay 工件 | `candidate_persistence.go` / `internal/replay/source_snapshot.go` / `runner.go:captureReplayArtifact` |

阻断规则：

- 缺节点 23 已确认的基线 ⇒ 拒绝执行，`BASELINE_MISSING`
- 缺候选源码/配置快照 ⇒ 拒绝执行，`CANDIDATE_SNAPSHOT_MISSING`
- **不允许「降级执行并标记」**

---

## 5. 落库设计（codex 定论）

### 5.1 ④ 的节点执行表

```text
internal/model/experiment_node_run.go
internal/store/experiment_node_runs.go
（迁移注册在 internal/store/db.go）
```

关键字段：`CandidateID` / `ExperimentID` / `ExperimentAttemptID` / `NodeNo`(1-23) / `NodeCode` / `Status` / `Attempt` / `InputSnapshot`(jsonb) / `OutputSnapshot`(jsonb) / `ErrorCode` / `ErrorReason` / `WorkerID` / `SandboxID` / `ArtifactIDs`(jsonb) / 时间戳。

唯一键：

```sql
UNIQUE (experiment_attempt_id, node_no)
UNIQUE (experiment_attempt_id, node_code)
```

**重试语义**：生成 `C1-R2` 时创建**新的** `ExperimentAttempt` 和新的 23 条节点记录。节点内部的 `Attempt` 是该节点自身的执行次数，不替代新的 `experiment_attempt_id`。

23 个 `node_code` 固定：

```text
validate_input
create_snapshot
preflight
prepare_inputs
materialize_candidate
build_or_fetch_artifact
apply_runtime_change
deploy_components
check_ready
warmup
run_workload
collect_metrics
reconcile_dependencies
verify_correctness
check_work_point
repeat_or_supplement
generate_conclusion
create_retry_identity
abandon_candidate_if_exhausted
cleanup_and_restore
verify_rollback
persist_evidence
submit_to_candidate_manager
```

### 5.2 ①-A 的两张表（**目前完全不存在**）

事实核对：`internal/model/` 现有表中无 `access_runs` / `access_node_runs`；`grep AccessRun internal/model/` 返回空 —— **①-A 的 24 节点现在完全不落库**，只存在于 `controlplane.AccessContext` 内存结构。

`access_runs`：`id / run_id / program_id / attempt / status / context_snapshot / 时间戳`
唯一键 `UNIQUE (run_id, attempt)`

`access_node_runs`：`id / access_run_id / node_no / node_code / status / input_snapshot / output_snapshot / error_code / error_reason / 时间戳`
唯一键 `UNIQUE (access_run_id, node_no)`、`UNIQUE (access_run_id, node_code)`

### 5.3 三层持久化边界

```text
①-A：持久化接入节点证据
③  ：持久化候选及实验不可变业务对象
④  ：持久化执行 Job、原始指标、执行日志、执行结果
```

`candidate_persistence.go` **只存**候选快照/身份/不可变元数据，**不存**执行节点历史。
跨层关联字段：`experiment_id` / `candidate_id` / `contract_hash` / `snapshot_id`。

---

## 6. ④ 的 PR 清单（14 个，按依赖排序）

### 6.0 前置：①-A 持久化（必须先做）

| PR | 范围 | 依赖 | 类型 |
|---|---|---|---|
| **P-①A-persist** | `internal/model/access_run.go` + `access_node_run.go` + `internal/store/db.go` 迁移 + Repository + AccessRun 快照序列化/恢复 + 24 节点持久化测试（幂等、进程重启恢复） | 无 | 新增为主 |

**理由**：④ 要求「23 节点全部落库」，但 ①-A 连基础的 run/节点表都没有。若跳过，④ 的 `experiment_node_runs` 的 `snapshot_id` 关联字段将指向不存在的表。

### 6.1 ④ 主体

| PR | 范围 | 必须等谁 | 类型 |
|---|---|---|---|
| ④-1 | 执行契约、18 态迁移、`ProjectExperimentStatus` 18→6 映射 | P-①A-persist | 改已有 + 新增 |
| ④-2 | `ExecutionPlan`、ContractHash v2、能力与资源校验 | ④-1 | **改已有**（freeze_hash.go） |
| ④-3 | Worker/Sandbox 执行边界、Lease、取消、超时 | ④-1、④-2 | 新增 |
| ④-4a | 快照物化与 `SnapshotHash` 校验 | ④-2、④-3 | 新增 |
| ④-4b | 构建与产物登记 | ④-4a | 新增 |
| ④-4c | 配置应用、锁、回滚、回滚核验 | ④-4a、④-4b | **改已有**（executor.go） |
| ④-4d | 部署、启动、readiness、清理 | ④-4c | 新增 |
| ④-5a | 预热策略与 readiness 结果 | ④-4d | **改已有**（benchmark.go） |
| ④-5b | 正式工作负载与指标采集 | ④-5a | 新增 |
| ④-5c | 正确性前后检查 | ④-5b | 新增 |
| ④-5d | 指标/样本/配置/环境/回滚对账 | ④-5c | 新增 |
| ④-6 | ④ 状态到 ③ `DispatchState` 投影落地 | ④-5d | 改已有 |
| ④-7 | 失败分类、重试、取消、恢复、审计 | ④-6 | 新增 |
| ④-8 | 端到端验收 + 故障注入 | ④-7 | 新增（测试） |

**并行说明**：④-4b 与 ④-4c 可并行编写（集成须在 ④-4c 之后）；④-5b 与 ④-5c 可并行。其余严格串行。

### 6.2 ④-8 的定位（澄清我原先的疑问）

**④-8 不是「只写测试」的 PR。** 所有单元/契约测试必须已分摊在前置实现 PR 中。

④-8 只验证**跨模块不变量**：

```text
快照来源正确                         ContractHash 一致
Worker/Sandbox 路径未绕过            预热失败正确分流
回滚失败隔离实例                     原始指标仍可读取
无效实验未进入评价                   23 节点记录完整
③ DispatchState 投影正确             重启/重试后状态可恢复
```

产出物：`e2e_experiment_test.go` / `fault_injection_test.go` / `docs/acceptance/phase-④-8-acceptance-report.md`。

---

## 7. ④ → ③ 的失败映射（结构化，不靠文本）

③ 侧已有 `InvalidKind` 优先、`Reason` 兜底的机制（`candidate_persistence.go`）。

| 底层失败 | ④ 分类 | ③ 回传 |
|---|---|---|
| Worker 离线 / Lease 丢失 / Worker 崩溃 / 资源预检失败 / 环境快照不一致 | `InvalidInfra` | `INFRASTRUCTURE_INVALID` |
| OOM / CPU / 磁盘 / 网络硬限制 | `InvalidInfra`（目标进程超限除外，见下） | `INFRASTRUCTURE_INVALID` |
| 制品仓库临时不可达 | `InvalidInfra` + 可重试 | 首次 `INFRASTRUCTURE_INVALID`；重试耗尽仍同 |
| 外部依赖不可达 / queued 持续增长 / accepted-produce 不满足 | `InvalidDependency` | `DEPENDENCY_SATURATED` |
| 候选 Hash / 契约 Hash / 输入不一致 | `InvalidCandidate` | `INVALID` |
| 源码编译错误 / 配置非法 / 物化内容不一致 | `InvalidCandidate` | `INVALID` |
| 正确性校验失败 | `InvalidCandidate` | `INVALID` |
| **回滚失败** | 专用 `ROLLBACK_FAILED` | `INVALID` + 全局 `BLOCKED_ROLLBACK_FAILURE` |
| 统计样本不足 / 不显著 | **不是 INVALID** | `INCONCLUSIVE` |
| 候选真实退化 | **不是 INVALID** | `REGRESSION` |

**绝不能被归成「候选有问题」的失败**：Worker 崩溃、Lease 丢失、调度超时、OOM/CPU/磁盘/网络不足、环境漂移、宿主机污染、依赖服务不可达或容量饱和、制品仓库/数据集存储/控制面暂时不可用、回滚失败。

构建失败的细分：候选源码/配置导致的**确定性**编译错误 ⇒ `INVALID`；编译器/SDK/依赖仓库/Worker 环境导致的 ⇒ `INFRASTRUCTURE_INVALID` 或可重试基础设施失败。

---

## 8. 高危点（「不报错但结论错」）

| # | 错误表现 | 为什么难发现 | 怎么防 |
|---|---|---|---|
| 1 | Worker/环境故障被记成候选 INVALID | 实验确实返回 FAILED，流程表面正常 | 故障注入，断言映射为 `InvalidInfra`，且**不增加假设失败计数** |
| 2 | 回滚失败仍返回成功 | 指标本身合理，污染在后续实验才显现 | Adapter + Workspace 双重回滚失败测试；断言后续实验被阻断 |
| 3 | 预热数据混入正式样本 / 预热失败静默继续 | 均值方差仍看起来正常 | 预热调用计数 + 样本来源标记 + 预热失败分流的变异测试 |
| 4 | 把均值当原始样本做统计 | CI 过窄，审计只看均值看不出来 | 契约测试要求 `Samples` 非空；断言 BCa 输入来自原始样本 |
| 5 | 只看当前接受版本，不看原始基线 | 每轮局部比较都成立 | 构造三轮累积退化，断言 `RegressedVsOriginal=true` |
| 6 | 依赖不可达时跑出「异常快」结果 | Benchmark 正常结束，只是工作量变少 | 对账测试：`accepted ≥ produced×(1-容忍率)` 且 queued 不持续增长 |
| 7 | 多次查看仍用固定 α=0.05 | 单次统计全部通过 | 固定 K 的 alpha spending 属性测试，断言第 k 次用**增量** α |

### 8.1 依赖对账（节点 13 的语义）**已在生产路径生效**（P1-3 T01–T03）

> 本节只记**现状与边界**。判定规则与理由见 `docs/design/p13-dependency-reconcile-decision.md`。

| 项 | 现状 |
|---|---|
| 判定位置 | `internal/adapter/dependency_reconcile.go`：`SnapshotDependencies`（声明+观测→快照）、`GateDependencies`（判定树）、`ReconcileDependencies`（两侧齐全时的严格五态，语义未改） |
| 翻译与文案 | `internal/optimizer/dependency_gate.go`：`DependencyQualifications` / `DependencyGateNotice` / `CandidateDependencyBlocked`（两条执行体共用同一份） |
| 接线点 | `optimizer/engine.go`：基线门禁（`runBaseline` 前）+ 候选门禁（`cm.Add` 后、`runCandidate` 前）；`agent/agent.go`：基线 + 参数候选 + **源码候选**（三处缺一不可） |
| 期望侧来源 | `adapter.Manifest.Dependencies`（能力级、裸 ID），由 `SnapshotDependencies` 映射成 `DependencySnapshot.Expected` |
| 资格去重 | `AddQualification` 按码去重；`disqualifyingCodes` 中 `DEPENDENCY_UNOBSERVED`/`DEPENDENCY_DRIFTED` 剥夺，`DEPENDENCY_PARTIALLY_UNPROBED`/`DEPENDENCY_UNHEALTHY` **不剥夺** |

**判定树（无声明与有声明分两条）**：

```
① !Observed                      ⇒ UNOBSERVED（剥夺，不阻断；严格模式 RequireObservable ⇒ BLOCKED）
② Observed && 无声明 && 零事实    ⇒ NO_DEPENDENCIES（不写 PASSED：没有声明就没有「一致」）
③ Observed && 无声明 && 有事实    ⇒ LIVE_HEALTHY / LIVE_UNHEALTHY（建议性，不剥夺）
④ Observed && 有声明              ⇒ 委托五态；声明项部分未探测 ⇒ PARTIALLY_UNPROBED（不剥夺）
                                                  一条都没核对 ⇒ UNOBSERVED（剥夺）
```

**全阻断 ⇒ 中止**：某一非空候选批被**全部**阻断时返回可重试错误，不产出报告
（否则 `evals` 空 ⇒ 前沿空 ⇒ `Improvement` 全 0 ⇒ 上游置 COMPLETED，等于把「什么都没测」报成「测了没改善」）。
判据的分母是**进过门禁的候选数**（不是全部配置数，否则「部分 apply 失败 + 其余全阻断」会漏）。

**必须一并知道的三条限制（不要写成"已完成一切"）**：

1. **`VersionDrift` 生产不可达**：声明侧不携带版本（`Manifest.Dependencies` 是 `[]string`），
   `ExpectedVersions` 生产恒为空。版本对账要等**程序级**声明（β）。该分支只由测试构造 snapshot 覆盖。
2. **资格在任务重启后不可见**（T05）：实时响应里 `Candidate.Qualifications` 可见，
   但资格未持久化，跨重启读历史任务时看不到。**不得**表述为「资格全程可追溯」。
3. **回放（shadow replay）同样跑依赖门禁**：回放不是重放历史数字而是今天重测
   （`engine.Run` 内部真跑 benchmark），工件只钉规则（`PracticalEffects`）不钉事实（依赖健康）。
   因此同一工件在不同时刻回放**可能**得出不同结论 —— 这是回放的固有性质，不是门禁引入的缺陷。
   也**不得**表述为「回放结论不受依赖门禁影响」。

**已知未覆盖（T06）**：资格剥夺的候选不进 Pareto 前沿 ⇒ 改善率为空 ⇒ 影子评估判 `Regression`。
对「报回滚能力但无核验」的 Adapter，这条链会让每个候选都失去资格。报告侧目前**不自述**
「有几个候选被排除、为什么」，这是 T06 的范围。

#### T06 落地后的现状与**代价**（已实现）

`optimizer.Report.QualificationsDisqualified` 记录「`Qualified()==false` 的候选数」（任一来源：
`DEPENDENCY_*` 与 P0-2 的 `ROLLBACK_*` 走同一条链，不按码分别统计）；回放据此**两档**处置：

| 情形 | 处置 |
|---|---|
| `front` 空 **且** 有剥夺 | `ReplayResult.Error` 非空 ⇒ **Skipped**（不计入 `SuccessRate`/`Regression`，计入 `SkippedTasks`）+ `Notices` 一条说明 |
| 部分剥夺（`front` 非空） | **照常判定** + `Notices` 说明「结论只基于可用候选」 |

★ **代价必须说清，不许让人以为问题解决了**：

- T06 落地后，那 4 个程序（`csharp` / `php` / `pulsar` / `starrocks`）的回放会从
  「恒判退化」变成「**恒被 Skipped**」⇒ `Metrics.Tasks == 0` ⇒ 有效回放任务不足
  ⇒ **策略仍然不晋级**，只是理由正确了。
- 二者都不理想，但「**无法评价**」是诚实的；「**评价为退化**」会让平台按一条假结论降级策略。
- **T06 只让结论变诚实，不解决问题。** 并列待办：给这 4 个 Adapter 补 `VerifyRolledBack`，
  或在可静态证明无状态变更时实现 `RollbackNoopDeclarer`（当前**全库零实现**）。
- 不加第三种状态：`Error != ""` 已同时做到「不进分母 + 计入 Skipped + 带理由」；
  任何「必须与 Skipped 同样处理」的新取值，都是多一条忘改就静默算进 regression 的路。

**与 §4.3.1 全阻断中止是并列关系，不是替代**：全阻断发生在**测量前**（没有数据 ⇒ 中止、不产报告）；
资格剥夺发生在**评价后**（有数据但不可用 ⇒ 报告照出、计数记录）。合在一起会让
「什么都没测」与「测了但数据不可用」再次不可区分。

---

## 9. 会要求修改已完成代码的清单

1. `internal/experiment/experiment.go` —— 加 2 态、减 1 态、改迁移表
2. `internal/controlplane/freeze_hash.go` —— v1→v2 + 扩展 `ContractHashInput`
3. `internal/optimizer/quad_hash.go` —— 加 v2 隔离校验
4. `internal/controlplane/experiment_cache.go` —— v2 缓存隔离测试
5. `internal/controlplane/experiment_dispatcher.go` —— 18→6 显式映射 + 传递 `ROLLBACK_FAILED`
6. `internal/worker/executor.go` —— 预热分类 + 回滚失败隔离（**推翻现有注释语义**）
7. `internal/benchmark/benchmark.go` —— 预热错误分类（**推翻现有忽略语义**）
8. `internal/controlplane/candidate_persistence.go` —— 加 `snapshot_id` 关联＋禁④自造快照

---

## 10. 第一个 PR

**P-①A-persist：①-A 接入运行的持久化。**

范围（文件级）：

```text
internal/model/access_run.go              （新）
internal/model/access_node_run.go         （新）
internal/store/db.go                      （改：注册迁移 + ResetDB）
internal/store/access_run_repository.go   （新）
internal/controlplane/access_persist.go   （新：AccessContext 序列化/恢复）
+ 对应 _test.go
```

验收：

- 一次完整接入产生 1 条 `access_runs` + 24 条 `access_node_runs`
- 重试不覆盖原记录（唯一键 `(access_run_id, node_no)` 保证）
- 进程重启后能从库恢复 `AccessContext` 并继续
- 幂等：同 `(run_id, attempt)` 重复写入不产生重复记录
