# Shadow Evaluation 离线重放 — 增量架构设计

> 分支 `feature/shadow-replay` · Go 1.22 · CGO_ENABLED=0
> 输入 PRD：`docs/prd/shadow-replay-prd.md`
> 本文是「影子评估回放」的**增量**设计 + 任务分解，供 Engineer 实施、QA 验收。

---

## Part A：系统设计

### 1. 实现方案与框架选型

#### 1.1 难点分析

1. **「回放」的最小原子单位是优化闭环，不是单次 benchmark。** 现有 `optimizer.Engine.Run` 已经是「Analyze→Baseline→发现参数→搜索→实验→评价→Pareto→Report」的确定性闭环，`searcher` 由外部注入且 `RandomSearch` 支持固定 seed、`GridSearch` 天然确定。因此 P0 **不需要重造执行原语**，只需在「隔离作用域」下复用它。
2. **隔离是正确性前提。** 影子回放与在线任务并发时，二者会争抢同一个 `adapter.Context.Configuration` 与同一个目标程序。必须在三处隔离：上下文（重建 Context + 深拷贝 + 独立 worktree/沙箱目录）、策略（`meta.Registry.Clone()` + 回放作用域内临时 ACTIVE）、资源（独立 worker 池 + 沙箱进程组 + `restoreComponentConfig` 恢复领域配置副作用）。
3. **包依赖环。** `meta` 是领域层（策略版本化），`replay` 需要读 `meta.Strategy/Registry/StrategyMetrics`；若让 `meta.MetaOptimizer` 反向 import `replay` 触发回放，会形成 `meta ↔ replay` 环。**决策**：新增 `internal/replay` 包只依赖 `meta/optimizer/benchmark/adapter/artifact/worker`（全是非领域、非 controlplane 包）；编排下沉到 `controlplane.MetaService`（它本来就 import 二者）。`meta.MetaOptimizer` 瘦身为「注册表操作门面」，旧 `ValidateCandidate(candidateOutcomes)` 的「内部触发回放」语义改由 `MetaService.RunIteration` 实现。

#### 1.2 框架/组件选型（全部复用，不新增第三方依赖）

| 需求 | 复用组件 | 说明 |
|---|---|---|
| 规则化回放闭环 | `internal/optimizer.Engine` | P0 底座；`Searcher` 由候选 `search_algorithm` 决定，`RandomSearch` 固定 seed 确定 |
| 确定性 benchmark 原语 | `internal/benchmark.Engine` + `Workload` + `RunSpec` | 回放中产出真实 `TaskOutcome` 的原子执行 |
| 策略隔离快照 | `internal/meta.Registry.Clone()`（新增） | 候选只在回放作用域 ACTIVE，绝不在共享注册表临时 Promote |
| 上下文重建 | `internal/adapter.Context` + `BuildSpec` | 工件「配置快照」载体 |
| 源码独立副本 | `internal/adapter/sourceutil.CreateWorktree` | source 型程序回放隔离的源码副本 |
| 沙箱/超时/进程组 | `internal/sandbox.Sandbox`（P0 仅作为约束/工作目录原语） | 规则化 Engine 进程内同步执行，P0 不强制 cgroup |
| 独立 worker 池 | `internal/worker.Manager` | 回放用独立实例 + `replay-worker`，与在线 worker 租约隔离（P1 LLM 回放完整接线，P0 预置） |
| 工件落盘 + sha256 | `internal/artifact.Manager` | ReplayArtifact 序列化落盘 + 完整性校验 |
| 领域配置副作用恢复 | `controlplane.restoreComponentConfig`（现有） | 回放结束恢复 StarRocks/Pulsar 配置 |

**P0 边界（诚实声明）**：规则化 `optimizer.Engine` 的 benchmark 是进程内同步执行，不经过 `worker.Manager`（只有 `agent.Runner.runExperiment` 才走 worker 租约）。因此 P0 的「资源隔离」实际生效的是**上下文隔离 + 策略隔离 + worktree 隔离 + 独立 worker 池实例（预置，P1 才真正消费）**；cgroup/namespace/容器级隔离仍属部署层（D08/P8），不在本次范围。

#### 1.3 核心流程设计

1. **采集（Recorder）**：`Runner.run` 在 `actx := r.reg.Context(...)` 之后、engine 执行**之前**，深拷贝初始 `Configuration/Environment/BuildSpec`（因为 `ApplyConfiguration` 会原地改写 `actx.Configuration`，执行完的 ctx 不是「初始配置」）；在 `report` 产出、任务置 COMPLETED 前，`Recorder.Capture` 组装六要素工件并序列化落盘（整个工件一个 manifest digest + sha256 校验）。**Workload 真实取值源**：当前请求 DTO `CreateTaskRequest` 不含 Workload 字段，`Runner.run` 在执行点才构造 `wl := benchmark.Workload{ID:"wl-1", WarmupSeconds: r.reg.WarmupSeconds(req.ProgramID)}` 并传给 `optimizer.NewEngine/agent.New`；工件里的 `Workload` **直接取这个执行点变量 `wl`**（与 engine 实际使用的是同一值），不再落 `persist.ensureWorkload` 的占位符（见 §1.4-③）。
2. **回放（ReplayExecutor）**：`Execute(art, scope, adapter)` 从工件重建全新 `adapter.Context`（深拷贝配置 + 独立 WorkDir）→ 读 `scope` 中 ACTIVE 的 `search_algorithm` 构造 searcher（grid / random+`art.StrategyContext.ReplaySeed`）→ `optimizer.NewEngine(...).Run(goal, ctx)` → 归一化为 `ReplayResult`。
3. **对比（ShadowEvaluator）**：在回放任务集上对齐候选 vs 当前的真实 `ReplayResult`，产出 `ComparisonResult{Current, Candidate, RegressionRate, Passed, Reason}`，替换旧 `ShadowEvaluate` 与 `successRate<0.5`。
4. **gate（MetaService.RunIteration）**：`collectArtifacts → ProposeImprovement → Register(CANDIDATE) → 回放 → 对比 → Passed 才 Promote`；`search_algorithm` 走 P0 规则化回放，`prompt/budget_allocation/candidate_ranking` 等 LLM 类**保守不自动晋级**（保持 CANDIDATE 人工审批），禁止用规则化结果替 LLM 策略背书。

#### 1.4 范围边界与已决策事项（团队已拍板，非待确认）

① **隔离粒度（轻隔离）**：P0 采用**轻隔离** = 独立 worktree（`sourceutil.CreateWorktree`，source 型）+ 独立 worker 池（`worker.Manager` 独立实例 + `replay-worker`）+ 深拷贝 Context；**进程级强隔离（cgroup/namespace）明确留 P1**。如实标注：当前 `sandbox.Sandbox` 是「检测式」内存限制（执行后按 MaxRSS 判定）、无 cgroup/namespace，P0 不强上，仅作为「超时 + 进程组 kill + 工作目录隔离」原语。

② **回放触发时机（同步）**：P0 影子回放在 `RunIteration` 内**同步串联执行**（回放任务集小，P1 再考虑异步）。**回放失败处理**：`Execute` 返回硬错误（adapter 无法解析、重建失败等）→ `RunIteration` **不 panic、不中断主流程**，记录错误日志，该任务计入 `Skipped`，最终 `Promoted=false` 且候选保持 CANDIDATE（保守不晋级）。

③ **Workload 根因（已确认代码事实）**：`persist.ensureWorkload` 写死 `"默认负载"/"synthetic"/{"reproducible":true}` 占位符，**与运行时真实 Workload 无关**；请求 DTO `CreateTaskRequest`（`internal/controlplane/dto.go`）无 Workload 字段，真实 `benchmark.Workload` 是 `Runner.run` 执行点才构造的 `wl := benchmark.Workload{ID:"wl-1", WarmupSeconds: r.reg.WarmupSeconds(req.ProgramID)}`（`DurationSeconds/Concurrency/RequestRate` 现为零值）。**采集点取执行点变量 `wl`（与传入 engine 的同一变量）**；若未来请求层携带 Workload，采集点不变（仍取执行点变量），保证「工件 Workload == 运行时 Workload」。

④ **工件整体完整性**：`ReplayArtifact.ManifestHash` = **整个工件 payload 的 sha256**（覆盖六要素的 manifest digest），`SourceSnapshot.SHA256` 仅覆盖源码文件内容。P0 即计算并落盘 `ManifestHash`（成本极低），验收 G2 的 sha256 校验以 `ManifestHash` 为准，而非仅校验 SourceSnapshot。

⑤ **P0 回放覆盖的程序类型（明确边界，避免 P0-2 验收虚化）**：P0 规则化 `optimizer.Engine` 回放**仅适用单进程 `SourceType=binary` 的语言 demo（go-demo / py-demo / cpp-demo / java-demo）**——它们由预编译 `demoBin` 运行、benchmark 进程内同步执行、快速、无外部状态副作用、可确定复现。**docker 型 domain 程序（starrocks / pulsar）不纳入 P0 回放任务集**：分布式/集群、benchmark 重且有外部状态副作用、`SourceType=docker`（无本地源码快照、镜像 digest 可能漂移），规则化进程内回放不可靠，留 P1（容器级隔离 + 异步 worker + 镜像重建）。回放任务集选择由 `Recorder.List()` 按 `SourceType == "binary"`（可再叠加 `ProgramType == "service"`）过滤，保证 P0-2「同工件同候选同 seed 两次结果一致」可落地。

> 说明：团队 review 口径中「go/py/cpp/java 是 source 型、starrocks/pulsar 是 domain 型」与代码 `programDef.SourceType` 标注略有出入（代码里 go/py/cpp/java 为 `binary`、starrocks/pulsar 为 `docker`）。本设计**以代码事实为准**：P0 回放边界按 `SourceType=binary` 单进程 demo 划定，效果与「只回放语言 demo、domain 留 P1」的意图一致。

---

### 2. 文件列表（新增 / 修改，精确相对路径）

#### 新增 `internal/replay/`（新包，零第三方依赖，仅依赖内部非领域包）

| 文件 | 职责 |
|---|---|
| `internal/replay/artifact.go` | `ReplayArtifact`/`SourceSnapshot`/`ConfigSnapshot`/`StrategyContext`/`CaptureSpec` + 深拷贝 + 规范化序列化 + `DeriveReplaySeed` |
| `internal/replay/recorder.go` | `Recorder`：采集工件、sha256 落盘（复用 `artifact.Manager`）、内存态 `List/Get` |
| `internal/replay/source_snapshot.go` | source 型程序源码快照采集（`SourceOptimizationAdapter.ParseSource` 包装） |
| `internal/replay/context.go` | 回放上下文重建（深拷贝配置 + worktree/独立 WorkDir） |
| `internal/replay/executor.go` | `ReplayExecutor` + `ReplayResult` + searcher 构造 + `Report→ReplayResult` 归一化 |
| `internal/replay/evaluator.go` | `ShadowEvaluator` + `ComparisonResult` + 指标计算 + 门禁判定 |
| `internal/replay/artifact_test.go` | 工件深拷贝/序列化/sha256 一致性/`DeriveReplaySeed` 确定性 |
| `internal/replay/executor_test.go` | 同工件同候选同 seed 回放 2 次确定性 + 配置不泄漏回在线上下文 |
| `internal/replay/evaluator_test.go` | 三场景（全面占优 / 全面退化 / 平均好但退化率高）+ 无基线兜底 + 失败剔除 |

#### 修改

| 文件 | 变更 |
|---|---|
| `internal/meta/strategy.go` | 新增 `Registry.Clone()`（深拷贝策略 + Config map） |
| `internal/meta/meta.go` | 扩展 `StrategyMetrics`（+`MedianImprovement`/`ExperimentsUsed`）；删除 `ShadowEvaluate`/`ShadowResult`/`MetaOptimizer.history`/`ValidateCandidate`（被 `replay.ShadowEvaluator` 取代）；`NewMetaOptimizer(r)` 去掉 history 参数 |
| `internal/meta/meta_test.go` | 更新：删除旧 `TestShadowEvaluate`/`TestMetaOptimizerClosedLoop`，新增 `StrategyMetrics` 扩展与 `Registry.Clone` 深拷贝测试 |
| `internal/artifact/artifact.go` | 新增 `ArtifactReplay ArtifactType = "REPLAY_ARTIFACT"` |
| `internal/controlplane/runner.go` | `Runner` 增加 `recorder *replay.Recorder` + `SetRecorder`；`run()` 采集 hook（初始配置深拷贝 + 完成后 `Capture`） |
| `internal/controlplane/meta.go` | `MetaService` 注入 `programs/recorder/executor/evaluator`；重写 `RunIteration` gate；删除 `successRateOf` |
| `internal/controlplane/dto.go` | `MetaIterationResult` 增加 `ReplayCount/Skipped` 字段 |
| `internal/controlplane/meta_test.go`（新增） | gate 分流（search_algorithm 走回放晋级 / LLM 类保守不晋级）与 `ReplayCount` 断言 |
| `cmd/rsi-web/main.go` | 组装 `Recorder`/`ReplayExecutor`/`ShadowEvaluator`（独立 `worker.Manager` + `replay-worker`），传入 `NewMetaService` |

> 说明：不改动 `internal/adapter/sourceutil/*`（分支已基于 cpp-java-ast，铁律）；不改动 6 个内置程序（go-demo/py-demo/cpp-demo/java-demo/starrocks/pulsar）的在线优化主链路。

---

### 3. 数据结构与接口签名

```go
// ===== internal/meta/strategy.go（新增）=====
// Clone 深拷贝策略注册表：每个 Strategy 深拷贝其 Config map，
// 返回的独立注册表可安全地在回放作用域内 Promote/改状态，绝不污染共享注册表。
func (r *Registry) Clone() *Registry

// ===== internal/meta/meta.go（升级）=====
type StrategyMetrics struct {
    SuccessRate       float64 `json:"success_rate"`
    AvgImprovement    float64 `json:"avg_improvement"`
    MedianImprovement float64 `json:"median_improvement"`
    ExperimentsUsed   float64 `json:"experiments_used"` // 跨任务平均「获得改善所需实验次数」
    Tasks             int     `json:"tasks"`
}
// 保留：EvaluateStrategy(outcomes []TaskOutcome) StrategyMetrics
// 删除：ShadowEvaluate / ShadowResult / MetaOptimizer.ValidateCandidate / MetaOptimizer.history
// 简化：NewMetaOptimizer(r *Registry) *MetaOptimizer（保留 ProposeStrategy/Promote/Rollback）

// ===== internal/replay/artifact.go（新增）=====
type SourceSnapshot struct {
    File    string `json:"file"`    // 相对 WorkDir 的源文件路径
    Content string `json:"content"` // 源码全文
    SHA256  string `json:"sha256"`  // Content 的 sha256（与 artifact.Manager 一致）
}

type ConfigSnapshot struct {
    ProgramVersion string                 `json:"program_version"`
    WorkDir        string                 `json:"work_dir"`
    Environment    map[string]string      `json:"environment"`
    Configuration  map[string]interface{} `json:"configuration"` // 任务启动时初值（深拷贝）
}

type StrategyContext struct {
    ReplaySeed       int64          `json:"replay_seed"`       // 归属工件，由 TaskID 确定性派生
    ActiveStrategies map[string]int `json:"active_strategies"` // strategy_type → 当时 ACTIVE version（审计）
}

type ReplayArtifact struct {
    TaskID          string             `json:"task_id"`
    ProgramID       string             `json:"program_id"`
    AdapterID       string             `json:"adapter_id"`
    AdapterVersion  string             `json:"adapter_version"`
    SourceType      string             `json:"source_type"` // binary/docker/source
    Rounds          int                `json:"rounds"`      // benchmark 轮次
    SourceSnapshot  *SourceSnapshot    `json:"source_snapshot,omitempty"`
    ConfigSnapshot  ConfigSnapshot     `json:"config_snapshot"`
    BuildSpec       *adapter.BuildSpec `json:"build_spec,omitempty"`
    Workload        benchmark.Workload `json:"workload"`
    Goal            *optimizer.Goal    `json:"goal"`
    Baseline        map[string]float64 `json:"baseline"`
    StrategyContext StrategyContext    `json:"strategy_context"`
    File            string             `json:"-"` // 落盘 URI（artifact.Manager.StorageURI）
    ManifestHash    string             `json:"-"` // 整个工件 payload 的 sha256（manifest digest，覆盖六要素）
    CapturedAt      time.Time          `json:"captured_at"`
}

type CaptureSpec struct {
    TaskID           string
    ProgramID        string
    AdapterID        string
    AdapterVersion   string
    SourceType       string
    Rounds           int
    SourceSnapshot   *SourceSnapshot
    ConfigSnapshot   ConfigSnapshot
    BuildSpec        *adapter.BuildSpec
    Workload         benchmark.Workload
    Goal             *optimizer.Goal
    Baseline         map[string]float64
    ActiveStrategies map[string]int
}

// 深拷贝与派生工具
func CloneConfig(map[string]interface{}) map[string]interface{}
func CloneEnv(map[string]string) map[string]string
func CloneBuildSpec(*adapter.BuildSpec) *adapter.BuildSpec
func DeriveReplaySeed(taskID string) int64 // FNV-1a 64，跨重启确定
func (a *ReplayArtifact) Payload() ([]byte, error) // 规范化 JSON（不含 File/ManifestHash/CapturedAt），其 sha256 = ManifestHash

// ===== internal/replay/recorder.go（新增）=====
type Recorder struct { /* artifacts *artifact.Manager; mu; byTask map[string]*ReplayArtifact */ }
func NewRecorder(am *artifact.Manager) *Recorder
func (r *Recorder) Capture(spec CaptureSpec) (*ReplayArtifact, error)
func (r *Recorder) List() []*ReplayArtifact          // 按 TaskID 稳定排序
func (r *Recorder) Get(taskID string) (*ReplayArtifact, bool)

// ===== internal/replay/context.go（新增）=====
func RebuildContext(art *ReplayArtifact) (*adapter.Context, func(), error)
// 返回重建后的 Context（Configuration/Environment/BuildSpec 深拷贝、WorkDir 指向独立副本/临时目录）
// 与 cleanup 函数；source 型 + SourceSnapshot 存在时 materialize 到临时 worktree。

// ===== internal/replay/executor.go（新增）=====
type ExecutorOpts struct {
    Worker   *worker.Manager // 独立 worker 池（P0 预置，P1 消费）；nil = 单机直连
    WorkerID string
    Rounds   int // 0 = 使用工件内 Rounds
}

type ReplayExecutor struct { /* worker, workerID, rounds */ }
func NewReplayExecutor(opts ExecutorOpts) *ReplayExecutor
func (e *ReplayExecutor) Execute(art *ReplayArtifact, scope *meta.Registry, a adapter.Adapter) (*ReplayResult, error)

type ReplayResult struct {
    TaskID          string             `json:"task_id"`
    StrategyID      string             `json:"strategy_id"`      // search_algorithm
    StrategyVersion int                `json:"strategy_version"` // 回放作用域内 ACTIVE 版本
    Improved        bool               `json:"improved"`         // Improvement > 0
    Improvement     float64            `json:"improvement"`      // 多目标中的最大改善率
    ExperimentsUsed int                `json:"experiments_used"` // 首个改善候选的 1-based 序号；无改善则 = 候选总数
    Regression      bool               `json:"regression"`       // Improvement <= 0（本次回放相对基线无有效改善）
    Baseline        map[string]float64 `json:"baseline"`
    Error           string             `json:"error,omitempty"` // 基础设施失败（重建/编译/沙箱）；非空 = Skipped
}

// ===== internal/replay/evaluator.go（新增）=====
type ComparisonResult struct {
    Current        meta.StrategyMetrics `json:"current"`
    Candidate      meta.StrategyMetrics `json:"candidate"`
    RegressionRate float64              `json:"regression_rate"` // 候选相对当前「退化任务占比」
    SkippedTasks   int                  `json:"skipped_tasks"`   // 因基础设施失败剔除的任务数
    Passed         bool                 `json:"passed"`
    Reason         string               `json:"reason,omitempty"`
}

type ShadowEvaluator struct {
    RegressionTolerance float64 // 候选 vs 当前单任务退化容忍，默认 0.05
    MinReplayTasks      int     // 剔除失败后最少任务数，默认 2
}
func NewShadowEvaluator() *ShadowEvaluator
func (e *ShadowEvaluator) Metrics(results []*ReplayResult) meta.StrategyMetrics
func (e *ShadowEvaluator) Compare(current, candidate []*ReplayResult) ComparisonResult
func (e *ShadowEvaluator) EvaluateWithoutBaseline(candidate []*ReplayResult) ComparisonResult

// ===== internal/controlplane/runner.go（修改）=====
func (r *Runner) SetRecorder(rec *replay.Recorder)

// ===== internal/controlplane/meta.go（修改）=====
type MetaService struct {
    persister *Persister
    llmMeta   *meta.LLMStrategyOptimizer
    registry  *meta.Registry
    optimizer *meta.MetaOptimizer
    programs  *Registry              // 程序/Adapter 解析（回放重建 adapter 用）
    recorder  *replay.Recorder       // 可回放工件采集
    executor  *replay.ReplayExecutor // 规则化回放执行器
    evaluator *replay.ShadowEvaluator
}
func NewMetaService(p *Persister, resolver llm.Resolver, reg *meta.Registry,
    prog *Registry, recorder *replay.Recorder, executor *replay.ReplayExecutor,
    evaluator *replay.ShadowEvaluator) *MetaService

// ===== internal/controlplane/dto.go（修改）=====
type MetaIterationResult struct {
    // ...既有字段不变...
    ReplayCount int `json:"replay_count"` // 实际参与回放的任务数
    Skipped     int `json:"skipped"`      // 基础设施失败剔除数
}
```

---

### 4. 程序调用流程

#### 4.1 类图（classDiagram）

见随附 `docs/design/shadow-replay-class.mermaid`；核心关系：`ReplayArtifact` 组合 `SourceSnapshot/ConfigSnapshot/StrategyContext` 并引用 `benchmark.Workload/optimizer.Goal/adapter.BuildSpec`；`Recorder` 产出 `ReplayArtifact` 并经 `artifact.Manager` 落盘；`ReplayExecutor` 消费 `ReplayArtifact + meta.Registry(Clone) + adapter.Adapter` 产出 `ReplayResult`；`ShadowEvaluator` 消费 `ReplayResult` 产出 `ComparisonResult`。

```mermaid
classDiagram
    class ReplayArtifact {
        +string TaskID
        +string ProgramID
        +string AdapterID
        +string AdapterVersion
        +string SourceType
        +int Rounds
        +SourceSnapshot SourceSnapshot
        +ConfigSnapshot ConfigSnapshot
        +BuildSpec BuildSpec
        +Workload Workload
        +Goal Goal
        +map~string,float64~ Baseline
        +StrategyContext StrategyContext
        +string File
        +string ManifestHash
        +time.Time CapturedAt
        +Payload() []byte
    }
    class SourceSnapshot {
        +string File
        +string Content
        +string SHA256
    }
    class ConfigSnapshot {
        +string ProgramVersion
        +string WorkDir
        +map~string,string~ Environment
        +map~string,interface~ Configuration
    }
    class StrategyContext {
        +int64 ReplaySeed
        +map~string,int~ ActiveStrategies
    }
    class ReplayResult {
        +string TaskID
        +string StrategyID
        +int StrategyVersion
        +bool Improved
        +float64 Improvement
        +int ExperimentsUsed
        +bool Regression
        +map~string,float64~ Baseline
        +string Error
    }
    class ComparisonResult {
        +StrategyMetrics Current
        +StrategyMetrics Candidate
        +float64 RegressionRate
        +int SkippedTasks
        +bool Passed
        +string Reason
    }
    class Recorder {
        -artifact.Manager artifacts
        -map~string,ReplayArtifact~ byTask
        +Capture(CaptureSpec) *ReplayArtifact
        +List() []*ReplayArtifact
        +Get(string) (*ReplayArtifact, bool)
    }
    class ReplayExecutor {
        -worker.Manager worker
        -string workerID
        -int rounds
        +Execute(art, scope, adapter) *ReplayResult
    }
    class ShadowEvaluator {
        -float64 RegressionTolerance
        -int MinReplayTasks
        +Metrics([]*ReplayResult) StrategyMetrics
        +Compare(current, candidate) ComparisonResult
        +EvaluateWithoutBaseline(candidate) ComparisonResult
    }
    class meta.Registry {
        +Clone() *Registry
        +Register(s) error
        +GetActive(id) *Strategy
        +Promote(id, version) error
        +Rollback(id) error
    }
    class meta.Strategy {
        +string ID
        +int Version
        +StrategyType Type
        +map~string,interface~ Config
        +StrategyStatus Status
    }
    class meta.StrategyMetrics {
        +float64 SuccessRate
        +float64 AvgImprovement
        +float64 MedianImprovement
        +float64 ExperimentsUsed
        +int Tasks
    }
    class optimizer.Engine {
        +Run(goal, ctx) *Report
    }
    class adapter.Context
    class benchmark.Workload
    class artifact.Manager {
        +Save(expID, candID, type, data) *Artifact
    }

    ReplayArtifact *-- SourceSnapshot
    ReplayArtifact *-- ConfigSnapshot
    ReplayArtifact *-- StrategyContext
    ReplayArtifact --> benchmark.Workload
    ReplayArtifact --> adapter.Context
    Recorder --> ReplayArtifact
    Recorder --> artifact.Manager
    ReplayExecutor --> ReplayResult
    ReplayExecutor --> optimizer.Engine
    ReplayExecutor --> meta.Registry
    ShadowEvaluator --> ReplayResult
    ShadowEvaluator --> ComparisonResult
    ComparisonResult --> meta.StrategyMetrics
    meta.Registry *-- meta.Strategy
```

#### 4.2 时序图（sequenceDiagram）

随附 `docs/design/shadow-replay-sequence.mermaid`：

```mermaid
sequenceDiagram
    autonumber
    participant U as User/API
    participant R as controlplane.Runner
    participant RC as replay.Recorder
    participant AM as artifact.Manager
    participant MS as controlplane.MetaService
    participant LLM as meta.LLMStrategyOptimizer
    participant RG as meta.Registry(共享)
    participant EX as replay.ReplayExecutor
    participant SE as replay.ShadowEvaluator

    Note over R,AM: ① 在线优化任务完成时采集可回放工件（Runner.run 内）
    R->>RC: Capture(CaptureSpec{初始Config深拷贝+BuildSpec+Workload+Goal+Baseline+StrategyContext})
    RC->>AM: Save(TaskID, ArtifactReplay, payload)
    AM-->>RC: Artifact{Hash(sha256),URI}
    RC-->>R: *ReplayArtifact

    Note over U,SE: ② 一轮 Meta 优化（影子评估 gate）
    U->>MS: RunIteration(ctx)
    MS->>MS: collectHistory() → []meta.TaskOutcome
    MS->>LLM: ProposeImprovement(ctx, history)
    LLM-->>MS: StrategyImprovement{Type,Config,Rationale}
    MS->>RG: Register(candidate) → CANDIDATE(version=N+1)
    alt candidate.Type == search_algorithm（P0 规则化回放）
        MS->>RC: List() → 回放任务集（按 SourceType==binary 过滤）
        Note over MS: P0 同步串联回放（任务集小）；P1 再异步
        MS->>RG: Clone() → currentScope
        MS->>RG: Clone() → candidateScope；candidateScope.Promote(candidate) 仅作用域内 ACTIVE
        loop 每个 ReplayArtifact
            MS->>EX: Execute(art, currentScope, adapter)
            Note over EX: 重建Context(深拷贝+独立WorkDir) → 读ACTIVE search_algorithm → 构造searcher(grid/random+固定seed) → optimizer.Engine.Run
            EX-->>MS: ReplayResult(curr)
            MS->>EX: Execute(art, candidateScope, adapter)
            EX-->>MS: ReplayResult(cand)
        end
        MS->>SE: Compare(currResults, candResults)
        SE-->>MS: ComparisonResult{Passed,Reason,RegressionRate}
        alt Passed
            MS->>RG: Promote(id, candidate.Version)（共享注册表真正晋级）
        else Rejected / 回放硬错误 / 剩余任务 < MinReplayTasks
            MS->>MS: 保守不晋级：保持 CANDIDATE + 记录错误日志（不中断主流程）
        end
    else prompt/budget_allocation/candidate_ranking 等 LLM 类
        MS->>MS: Promoted=false, Reason="LLM 回放未启用，需人工审批"
    end
    MS-->>U: MetaIterationResult
```

---

### 5. 已决策事项与剩余待明确

#### 5.1 已决策（团队拍板，实施即按此执行）

| # | 事项 | 落定结论 |
|---|---|---|
| 1 | 隔离粒度 | **P0 轻隔离** = 独立 worktree（source 型）+ 独立 worker 池 + 深拷贝 Context + 沿用 `restoreComponentConfig`；**cgroup/namespace 进程级强隔离留 P1**（`sandbox` 现为检测式内存限制、无 cgroup，如实标注）。 |
| 2 | 回放触发时机 | **P0 同步串联**（`RunIteration` 内，任务集小）；回放硬错误 → 不 panic、不中断主流程、记错误日志、`Promoted=false`、候选保持 CANDIDATE。 |
| 3 | Workload 取值源 | 取 `Runner.run` 执行点变量 `wl`（与传入 engine 同一值），**不落 `persist.ensureWorkload` 占位符**；请求 DTO 无 Workload 字段（已确认代码事实）。 |
| 4 | 工件完整性 | `ReplayArtifact.ManifestHash` = **整个工件 payload 的 sha256**（manifest digest 覆盖六要素），`SourceSnapshot.SHA256` 仅源码文件；P0 即计算并落盘。 |
| 5 | P0 程序类型边界 | **仅 `SourceType=binary` 单进程语言 demo（go/py/cpp/java）**；docker 型 domain（starrocks/pulsar）留 P1。回放任务集按 `SourceType==binary` 过滤。 |

**PRD §7 其余 5 个 Open Question 落定**（不再列为待确认）：

| PRD OQ | 落定结论 |
|---|---|
| 工件存储位置 | P0 `artifact.Manager`（文件+sha256）+ `Recorder` 内存态 `List/Get`；DB 落库（`ReplayRun/ReplayResult`）留 P1。 |
| ReplaySeed 归属 + LLM N 次 | 归属工件（`TaskID`→FNV-1a 派生，随工件固定保存），候选与当前共用；LLM 回放 P1 每任务 N=5 + 配对中位数差异 + 95% 自举置信区间（α=0.05）。 |
| 回放失败 | 基础设施失败（重建/编译/沙箱/worker 不可用）→ 剔除计 `Skipped`（不进指标分母）；策略导致的退化 → 正常计指标；剔除后剩余 < `MinReplayTasks`(2) → 不晋级。 |
| 并发资源配额 | P0 串行 + 独立 `worker.Manager` + 固定 `Requirements{CPU:1, MemoryMB:512}`，不新增全局配额表；并行化留 P2-1。 |

#### 5.2 剩余待明确/假设（不阻塞 P0，实施按假设执行）

- `demoBin` 是 `buildDemo()` 产出的临时路径，跨重启可能失效；P0 回放限定同进程生命周期，跨重启源码/二进制重建属 P1。
- `meta.Registry` 现无并发锁；P0 不改其并发语义（共享注册表仅 `Register` + 最终 `Promote` 变更，回放只作用于 `Clone` 出的快照），与现状一致。
- `SourceSnapshot` 仅在 adapter 实现 `SourceOptimizationAdapter` 且 `ParseSource` 可返回源码时采集（go-demo 可采到 `examples/go-demo/main.go`），用于追溯/未来源码重建；P0 binary 回放复用 `ConfigSnapshot.Configuration["command"]` 指向的预编译二进制。

---

## Part B：任务分解

### 6. 依赖包

- 无新增第三方依赖。全部复用 `internal/`（`meta/optimizer/benchmark/adapter/artifact/worker/sandbox`）+ Go 标准库。
- 构建环境：`export PATH="$HOME/rsi-toolchain/go/bin:$PATH" GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=https://goproxy.cn,direct`；验收命令 `go test ./...`、`go build ./...`。

### 7. 任务列表（有序 + 依赖）

#### T01 — 数据层：replay 类型 + meta 扩展 + 工件落盘类型（P0）
- **文件**：
  - `internal/replay/artifact.go`（新增）
  - `internal/meta/strategy.go`（修改：`Registry.Clone()`）
  - `internal/meta/meta.go`（修改：`StrategyMetrics` 扩展 + 删除旧 `ShadowEvaluate/ShadowResult/ValidateCandidate/history`）
  - `internal/meta/meta_test.go`（修改：更新测试）
  - `internal/artifact/artifact.go`（修改：`ArtifactReplay`）
  - `internal/replay/artifact_test.go`（新增）
- **依赖**：无
- **验收**：`Clone()` 深拷贝后修改快照不影响共享注册表；`StrategyMetrics` 新字段可计算；`DeriveReplaySeed` 同 TaskID 确定；`Payload()` 可反序列化；`go test ./internal/meta/... ./internal/replay/... ./internal/artifact/...` 通过。

#### T02 — 采集层：Recorder + Runner 采集 hook（P0）
- **文件**：
  - `internal/replay/recorder.go`（新增）
  - `internal/replay/source_snapshot.go`（新增）
  - `internal/controlplane/runner.go`（修改：`SetRecorder` + `run()` 初始配置深拷贝 + 完成后 `Capture`）
  - `internal/replay/recorder_test.go`（新增）
- **依赖**：T01
- **验收**：为 demo 程序跑一次优化后能读到含六要素的工件，`ManifestHash`（整个工件 payload 的 sha256）与 `artifact.Manager` 存的 hash 一致、`SourceSnapshot.SHA256` 与源码文件 hash 一致；`Workload` 与 `Runner.run` 执行点变量 `wl` 完全一致（不再是被 `persist.ensureWorkload` 替换的占位符）；`ConfigSnapshot` 与任务启动时 `actx.Configuration` 深拷贝相等；Recorder 为 nil 时在线主链路行为不变（回归）。

#### T03 — 回放执行器 ReplayExecutor（P0）
- **文件**：
  - `internal/replay/context.go`（新增：`RebuildContext`）
  - `internal/replay/executor.go`（新增：`ReplayExecutor`/`ReplayResult`/`Execute`）
  - `internal/replay/executor_test.go`（新增）
- **依赖**：T01（类型 + `Clone`）、T02（工件可构造，测试用 Recorder 或手工构造工件）
- **验收**：同一工件 + 同一候选 + 同一 seed 连续回放 2 次 `ReplayResult` 完全一致（确定性）；回放对 `Configuration` 的修改不泄漏回在线 `controlplane.Registry` 的上下文；`search_algorithm`（grid/random）正确影响 searcher；`ExperimentsUsed` 语义正确。

#### T04 — 影子评估对比器 ShadowEvaluator（P0）
- **文件**：
  - `internal/replay/evaluator.go`（新增：`ShadowEvaluator`/`ComparisonResult`/`Metrics`）
  - `internal/replay/evaluator_test.go`（新增）
  - `internal/meta/meta.go`（微调：`EvaluateStrategy` 补 `MedianImprovement`，保持与 `StrategyMetrics` 一致）
- **依赖**：T01
- **验收**：构造「候选全面占优 / 全面退化 / 平均好但退化率高」三组回放结果分别返回 Passed/Rejected/Rejected；无 ACTIVE 基线兜底正确；基础设施失败任务被剔除（`Skipped`）且剩余 < 2 时不通过。

#### T05 — gate 接入 + 编排 + 集成（P0）
- **文件**：
  - `internal/controlplane/meta.go`（修改：`MetaService` 注入新依赖 + 重写 `RunIteration` + 删除 `successRateOf`）
  - `internal/controlplane/dto.go`（修改：`MetaIterationResult` + `ReplayCount/Skipped`）
  - `internal/controlplane/meta_test.go`（新增：gate 分流 + 晋级断言）
  - `cmd/rsi-web/main.go`（修改：组装 `Recorder/ReplayExecutor/ShadowEvaluator` + 独立 replay worker 池 + 传入 `NewMetaService`）
- **依赖**：T01、T02、T03、T04
- **验收**：`RunIteration` 对 `search_algorithm` 候选走完整「回放→对比→晋级」，`MetaIterationResult.ShadowPassed/Promoted` 与回放结果一致；对 LLM 类候选 `Promoted=false` 且 `ShadowReason` 说明「LLM 回放未启用，需人工审批」；`Rollback` 路径可用；`successRate<0.5` 已删除；`go build ./...` + `go test ./...` 全绿；6 个内置程序在线优化主链路回归不变。

### 8. 共享知识（给 Engineer）

- **包依赖方向（铁律，防环）**：`replay → {meta, optimizer, benchmark, adapter, artifact, worker}`；`controlplane → replay`；`meta` 不 import `replay`；`replay`/`controlplane` 不 import 任何领域包（starrocks/pulsar）。
- **CGO_ENABLED=0**：replay 只用标准库 + 内部包，禁止引入 cgo 依赖。
- **隔离铁律**：候选只在 `scope := registry.Clone()` 上 `Promote`，**绝不在共享 `meta.Registry` 上临时 Promote/Rollback**；回放结束沿用 `defer restoreComponentConfig(a, actx)` 恢复领域配置副作用。
- **确定性**：随机搜索用 `optimizer.NewRandomSearch(art.StrategyContext.ReplaySeed)`；`ReplaySeed = DeriveReplaySeed(TaskID)`（FNV-1a），候选与当前同 seed。
- **失败语义**：`ReplayResult.Error != ""` ⇒ 基础设施失败 ⇒ 剔除（`Skipped`），不计入指标分母；无 Error 的 `Improved/Improvement` 才是策略真实表现。
- **`Improvement` 归一化**：与现有 `collectHistory` 一致 = `report.Improvement` 各目标的最大值；`Improved = Improvement > 0`。
- **`ExperimentsUsed` 定义**：`report.Candidates` 中第一个「相对基线有改善」候选的 1-based 序号；无改善 = `len(report.Candidates)`。
- **回归安全**：Recorder 为 nil 时采集为 no-op；采集/落盘失败不阻断在线任务（best-effort），只记日志/事件。
- **P0 回放任务集**：`Recorder.List()` 按 `SourceType == "binary"` 过滤（可再叠 `ProgramType == "service"`）；docker 型 domain（starrocks/pulsar）不纳入 P0 回放。
- **同步回放 + 失败保守**：P0 回放在 `RunIteration` 内同步串联；`Execute` 硬错误 → 该任务计 `Skipped`、记录错误日志、`Promoted=false`、候选保持 CANDIDATE，不中断主流程。
- **工件完整性**：`ReplayArtifact.ManifestHash` = 整个 payload 的 sha256（manifest digest），验收以它为准；`SourceSnapshot.SHA256` 仅源码文件。
- **测试优先**：每个新增包/函数配单测（AGENTS.md），测试失败必须修复。

### 9. 任务依赖图

```mermaid
graph TD
    T01[T01 数据层: replay 类型 + meta.Clone + StrategyMetrics 扩展]
    T02[T02 采集层: Recorder + Runner hook]
    T03[T03 执行器: ReplayExecutor]
    T04[T04 对比器: ShadowEvaluator]
    T05[T05 gate 接入 + 编排 + 集成]

    T01 --> T02
    T01 --> T03
    T01 --> T04
    T02 --> T05
    T03 --> T05
    T04 --> T05
```
