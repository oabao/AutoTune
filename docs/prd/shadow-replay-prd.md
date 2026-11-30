# PRD：Shadow Evaluation 离线重放（影子评估回放）

## 0. 项目信息

| 项 | 内容 |
|---|---|
| Language | 中文（与需求一致） |
| Programming Language | Go 1.22（后端现有栈，P0 不涉及前端改动） |
| Project Name | `shadow-replay` |
| 分支 | `feature/shadow-replay` |
| 原始需求复述 | 把「影子评估」从「比较外部喂入的两组现成数字」升级为「真实离线回放」：平台保存历史优化任务（源码 + 配置 + 工作负载 + 基线结果）为可回放工件，影子评估时用候选策略**真实重跑**这些历史任务，得到真实结果后再与当前策略对比，决定是否晋级，从而防止过拟合与「虚假的策略有效」。 |

---

## 1. 背景与现状盘点（代码事实）

> 本节是 PRD 的立论依据，结论全部来自对当前 `feature/shadow-replay` 分支代码的阅读，非泛泛而谈。

### 1.1 现状缺陷（为什么必须做）

1. `internal/meta/meta.go` 的 `MetaOptimizer` 只是「骨架」：
   - `ShadowEvaluate(current, candidate StrategyMetrics)` 仅比较两组**已经算好的** `StrategyMetrics`（SuccessRate/AvgImprovement/Tasks 三个数字）。
   - `ValidateCandidate(s, candidateOutcomes []TaskOutcome)` 里，`candidateOutcomes` 是**调用方直接喂进来的现成结果**；`curr := EvaluateStrategy(m.history)` 的注释自己承认「MVP：假定 ACTIVE 的历史表现来自 m.history」。
   - `MetaOptimizer.history` 只是 `[]TaskOutcome`（`TaskID + Improved + Improvement` 三个数字），**不包含任何能重跑任务的信息**。
2. `internal/controlplane/meta.go` 的 `MetaService.RunIteration` 才是真正的「影子评估」入口，它的「评估」是一条**伪规则**：
   ```go
   successRate := successRateOf(history)
   passed := successRate < 0.5  // 历史成功率偏低就晋级，纯属占位
   ```
   它从未重放任何任务，只是 `collectHistory()` 把 `ListHistoricalTasks()` 里的 `Improvement` 数字抽出来喂给 LLM 生成策略候选。
3. `internal/controlplane/persist.go` 落库时**丢失了重放所需的一切**：
   - 工作负载落的是占位符（`ensureWorkload` 写死 `"默认负载"/"synthetic"/{"reproducible":true}`），**不是运行时真实用的 `benchmark.Workload`**。
   - 不落源码快照、不落初始配置快照（`adapter.Context.Configuration`）、不落 `BuildSpec`、不落 Adapter 版本、不落当时 ACTIVE 的策略版本（`OptimizationTask.StrategyVersionID` 字段在 `model` 里有，但 `CreateTask` 从未填充）。

### 1.2 可复用的现有组件

| 组件 | 用途 | 对回放的复用点 |
|---|---|---|
| `internal/optimizer.Engine` | 规则化优化闭环（Analyze→基线→搜索→实验→评价→Pareto） | **P0 回放执行器直接复用它**；给定 `searcher + seed` 结果确定，是「可复现回放」的底座 |
| `internal/optimizer.Searcher`（`GridSearch`/`RandomSearch`） | 搜索算法 | `search_algorithm` 策略的真实作用点，规则化路径确定 |
| `internal/benchmark.Engine` + `Workload` + `RunSpec` | 确定性 Benchmark 执行（正确性前后检查 + 多轮 + 统计） | 回放中的「真实产出 outcomes」的原子执行原语 |
| `internal/agent.Runner` | LLM 多 Agent 优化闭环 | 已从 `meta.Registry.GetActive` 读取 `prompt/search_algorithm/budget_allocation/candidate_ranking` 策略——**策略回灌的接线已存在**，P1 LLM 回放复用它 |
| `internal/meta.Registry` | 策略版本化 + 晋级/回滚 | 晋级/回滚 gate 已有；**缺 `Clone`（隔离快照）与持久化** |
| `internal/adapter.Context` + `BuildSpec` | 程序上下文 + 构建/测试/验证契约 | 是工件的「配置快照」载体 |
| `internal/adapter/sourceutil.CreateWorktree` | 把源码复制到独立临时目录 | 回放隔离的源码副本（已在源码优化环节使用） |
| `internal/sandbox.Sandbox` | 超时 + 进程组 kill + 工作目录隔离 + MaxRSS | 二进制/docker 型程序回放的执行隔离原语 |
| `internal/worker.Manager` | Worker 调度/租约/故障检测 | 回放独立 worker 池的调度基础（隔离于在线任务） |
| `internal/artifact.Manager` | 文件落盘 + sha256 完整性 | 源码快照/回放结果追溯的存储底座 |
| `internal/model`（`ProgramVersion`/`Workload`/`OptimizationTask`/`Candidate`/`Experiment`/`Artifact`） | DB 数据模型 | **schema 已预留** `SourceHash/SourceRevision/RuntimeConfig/WorkloadConfig/BaselineMetrics/StrategyVersionID/BenchmarkConfig` 等字段，只是 Persister 没填 |

### 1.3 缺口（需要新建）

1. **`ReplayArtifact`（可回放工件）结构** 及其**采集器**（任务完成时把源码/配置/负载/基线/策略上下文快照下来并序列化落盘）。
2. **`ReplayExecutor`（回放执行器）**：从工件重建 `adapter.Context` + worktree/沙箱，在「隔离策略作用域」下用候选策略重跑优化闭环，产出真实 `ReplayResult`。
3. **`ShadowEvaluator`（影子评估对比器）**：在回放任务集上对比「候选策略 vs 当前策略」的真实结果，替代现在的「两组数字非降」判断与 `successRate < 0.5` 伪规则。
4. **策略注册表 `Clone` + 持久化**（P1）与「回放作用域内的临时 ACTIVE」机制。
5. **回放运行/结果的持久化与追溯**（P1）：`ReplayRun`/`ReplayResult` 落表或复用 `Artifact`。

---

## 2. 产品目标

**一句话**：将 RSI 的「影子评估」从「比较外部喂入的两组数字」升级为「基于可回放工件的真实离线重放」，使候选策略的晋级/回滚建立在真实历史任务重跑结果之上，从而防过拟合、防「虚假的策略有效」。

**三条可衡量目标**：

1. **伪评估 100% 下线**：`internal/controlplane/meta.go` 中 `successRate < 0.5` 占位判定被真实回放替换；`internal/meta/meta.go` 的 `ValidateCandidate` 不再接受调用方直接喂入 `candidateOutcomes`，改为内部触发回放。
2. **工件完整性**：每个 `COMPLETED` 优化任务都产出一份 `ReplayArtifact`，含 `source snapshot + 初始配置 + BuildSpec + 工作负载 + Goal + 基线 + 策略上下文` 六要素，且经 `sha256` 校验可通过（复用 `artifact.Manager`）。
3. **回放可复现（P0 范围）**：同一历史任务 + 同一候选策略 + 同一固定 seed，规则化回放两次产出相同的 `TaskOutcome`（Reproducibility Rate = 100%），作为影子评估可信度的前提。

---

## 3. 用户故事

1. **作为 Meta-Optimizer（策略自进化）**，我要在提出一条候选策略后，平台把它放到**历史任务集上真实重跑**并与当前策略的同类重跑结果对比，**这样**只有「在未见过的历史任务上确实更好」的策略才会被晋级，避免在产生它的那一个任务上过拟合。
2. **作为平台运维**，我要看到每次影子评估的**完整重放报告**（跑了哪些历史任务、每个任务下候选 vs 当前的改善率/实验次数/退化率），**这样**我能审计「为什么这条策略被晋级/被否决」，而不是只看到一个 `passed: true/false`。
3. **作为平台安全/资源负责人**，我要确保影子回放在**隔离环境**（独立 worktree/沙箱/独立 worker 池）里跑，绝不干扰正在运行的在线优化任务，**这样**影子评估「看不见、也不污染」线上任务（这正是「shadow」的本义）。
4. **作为接入用户**，我关心平台升级 Meta 策略后，我的程序不会被一条「只对 demo 有效、对我没用」的策略拖累，**这样**我信任策略晋级是经过跨程序历史任务验证的。

---

## 4. 核心设计判断（回放如何执行 / 如何隔离）

> 团队最需要想清楚的两点，单独给出结论与依据。

### 4.1 「回放」到底重跑什么 —— 重跑的是**整个优化闭环**，不是单个 Benchmark

一个「历史任务」的本质是「在给定程序 + 源码 + 初始配置 + 工作负载 + Goal 下，用某条策略跑一遍优化闭环，产出的 Pareto 最优改善率」。因此回放的原子单位是**一次 `optimizer.Engine.Run` / `agent.Runner.Run`**，而非一次 `benchmark.RunBenchmark`。

- **P0（确定性回放）**：用规则化 `optimizer.Engine` 重跑，`searcher` 由候选策略的 `search_algorithm`（grid/random）决定 + 固定 seed。结果确定、可复现、无 LLM 成本，是「防虚假有效」的最小可信底座。
- **P1（LLM 回放）**：用 `agent.Runner` 重跑，候选策略的 `prompt/search_algorithm/budget_allocation/candidate_ranking` 以「回放作用域内的临时 ACTIVE」生效。LLM 非确定 → 每个任务需跑 N 次并做统计对比（配对 bootstrap / 中位数 + 置信区间）。

**关键诚实点**：现有 5 类策略中，只有 `search_algorithm` 在规则化引擎上**有确定效果**（grid vs random）；`prompt / budget_allocation / candidate_ranking / knowledge_retrieval` 只作用于 LLM 路径。因此 **P0 规则化回放只能对 `search_algorithm` 类策略做出可信影子评估**；其余策略必须走 P1 LLM 回放。这一点需在晋级 gate 里按策略类型分流（见 §5 P0-4）。

### 4.2 隔离 —— 回放必须「独立上下文 + 独立执行资源」，绝不触碰在线任务

影子评估与在线优化任务并发时，二者会争抢同一个 `adapter.Context`（共享 `Configuration`）与同一个目标程序实例。回放必须：

1. **上下文隔离**：回放执行器**重建**一个全新 `adapter.Context`，`Configuration` 深拷贝、`WorkDir` 指向**独立 worktree**（`sourceutil.CreateWorktree`）或**沙箱目录**（`sandbox.NewSandboxWithWorkDir`），不回用 `controlplane.Registry.Context()` 返回的在线上下文。
2. **策略隔离**：候选策略**只在回放作用域内**被当作 ACTIVE。实现为 `meta.Registry.Clone()` 出独立快照，把候选版本置 ACTIVE 后注入回放执行器；**绝不在共享注册表上临时 Promote/回滚**（否则并发在线任务会读到半晋级态）。
3. **资源隔离**：回放经**独立 worker 池**（`worker.Manager` + 独立 `workerID`/label）或独立沙箱进程组调度，与在线任务的 worker 池分开；受限资源（CPU/内存/超时）由 `sandbox.Limits` 强制。
4. **配置副作用隔离**：沿用 `Runner.run` 已有的 `defer restoreComponentConfig(a, actx)` 模式，回放结束后恢复领域配置，消除参数优化对长驻服务的副作用。

---

## 5. 需求池

### P0 — 真实回放闭环（Must Have）

#### P0-1 可回放工件 `ReplayArtifact` 的定义与采集

- **描述**：新增工件模型（建议 `internal/replay` 包或 `internal/meta` 内扩展），字段至少含：
  - `ProgramID / AdapterID / AdapterVersion / SourceType`（binary/docker/source）
  - `SourceSnapshot`：`{ File, Content, SHA256 }`（source 型程序，复用 `sourceutil` 读取 + `artifact.Manager` 落盘 `ArtifactSource`）
  - `ConfigSnapshot`：`adapter.Context.Configuration`（任务启动时初值）+ `Environment` + `BuildSpec`
  - `Workload`：完整 `benchmark.Workload`（`DurationSeconds/WarmupSeconds/Concurrency/RequestRate`）
  - `Goal`：完整 `optimizer.Goal`（`Minimize/Constraints/MaxExperiments`）
  - `Baseline`：`report.Baseline`（`map[string]float64`）
  - `StrategyContext`：任务运行时的 `StrategyVersionID` + `ReplaySeed`（用于确定性回放）
- **采集时机**：`Runner.run` 在 `report` 产出后、任务置 COMPLETED 前，调用 `Recorder.Capture(task, req, actx, report)` 生成工件并落盘/落库。
- **验收标准**：
  1. `go test ./...` 通过；为 demo 程序跑一次优化后，能读到含上述六要素的工件，`SourceSnapshot.SHA256` 与 `artifact.Manager` 存的源码哈希一致。
  2. `Workload` 字段与运行时 `benchmark.Workload` 完全一致（不再是被 `persist.ensureWorkload` 替换的占位符）。
  3. `ConfigSnapshot` 与任务启动时 `actx.Configuration` 深拷贝相等；`Goal` 与 `req.Goal` 归一化后一致。

#### P0-2 回放执行器 `ReplayExecutor`

- **描述**：新建 `ReplayExecutor`，输入 = 一份 `ReplayArtifact` + 一条候选 `Strategy`，输出 = 真实 `ReplayResult`。执行链路：
  1. 由工件重建 `adapter.Context`（深拷贝配置，`WorkDir` 指向 `sourceutil.CreateWorktree` 副本，或 `sandbox` 目录）。
  2. `meta.Registry.Clone()` → 快照中把候选策略置 ACTIVE → 作为回放执行器的策略作用域。
  3. 调用 `optimizer.Engine.Run(goal, ctx)`（P0 规则化，`searcher` 按候选 `search_algorithm` + 固定 seed 构造）或 `agent.Runner.Run`（P1 LLM）。
  4. 由 `Report` 计算 `ReplayResult{ TaskID, StrategyVersion, Improved, Improvement, ExperimentsUsed, Regression, Baseline }`，归一化为 `meta.TaskOutcome`。
- **复用**：`optimizer.Engine` / `benchmark.Engine` / `adapter.Adapter` / `sourceutil.CreateWorktree` / `sandbox.Sandbox` / `worker.Manager` 全部复用，不重写执行原语。
- **验收标准**：
  1. 用同一工件 + 同一候选策略 + 同一 seed 连续回放 2 次，`ReplayResult` 完全一致（确定性）。
  2. 回放过程中对 `adapter.Context.Configuration` 的修改不泄漏回在线 `controlplane.Registry` 的上下文（跑完断言在线配置未被污染）。
  3. 回放走独立 worker 池/沙箱时，不占用在线任务 worker 的租约（`worker.Manager` 实例隔离）。

#### P0-3 影子评估对比器 `ShadowEvaluator`（替换现有 `ShadowEvaluate`）

- **描述**：升级 `StrategyMetrics` 为更完整的对比指标集，并在**回放任务集**上做「候选 vs 当前」对比，替代「两组数字非降」与 `successRate < 0.5` 两条旧逻辑。指标至少含：
  - `SuccessRate`（有改善任务占比）
  - `AvgImprovement` / `MedianImprovement`
  - `RegressionRate`（退化任务占比，防「平均改善好但一半任务退化」）
  - `ExperimentsUsed`（获得改善所需的实验次数，对应设计文档 §10.4「Experiments per Improvement」）
- **通过门禁（MVP 确定性回放）**：候选**不显著退化**（`RegressionRate` 不高于当前策略 + 阈值），且 `SuccessRate` 或 `AvgImprovement` 至少一个**严格更好**，才 `Passed`。无 ACTIVE 基线时退化为「候选 SuccessRate > 0 且 RegressionRate 低于阈值」。
- **验收标准**：
  1. 单测：构造「候选全面占优 / 全面退化 / 平均好但退化率高」三组回放结果，`ShadowEvaluator` 分别返回 Passed/Rejected/Rejected（退化率高不通过）。
  2. 删除 `internal/controlplane/meta.go` 的 `successRate < 0.5` 判定，`RunIteration` 改为调用 `ShadowEvaluator`。

#### P0-4 晋级/回滚 gate 接入（按策略类型分流）

- **描述**：`MetaService.RunIteration` 全流程改为：`collectArtifacts → ProposeImprovement → Register(CANDIDATE) → ReplayExecutor 重放 → ShadowEvaluator 对比 → Passed 则 Promote`。
  - `search_algorithm` 类 → 走 P0 规则化回放。
  - `prompt/budget_allocation/candidate_ranking` 类 → P1 LLM 回放未就绪前，**保守不自动晋级**（保持 CANDIDATE，交由人工 `Promote` 审批），禁止用规则化结果替 LLM 策略背书。
- **验收标准**：
  1. `RunIteration` 对 `search_algorithm` 候选走完整「回放→对比→晋级」，`MetaIterationResult.ShadowPassed/Promoted` 与回放结果一致。
  2. 对 LLM 类候选，`Promoted=false` 且 `ShadowReason` 说明「LLM 回放未启用，需人工审批」。
  3. 回滚路径（`Rollback`）保持可用，不因回放引入而失效。

---

### P1 — 持久化 / 任务集选择 / 可追溯（Should Have）

#### P1-1 历史任务集与工件的持久化

- **描述**：`ReplayArtifact` 与 `ReplayResult` 落库（复用 `model.Artifact` + 新增 `ReplayRun`/`ReplayResult` 或复用 `model.ProgramVersion/Workload` 已预留字段），跨重启可重建回放任务集；`meta.Registry` 增加持久化（或由 DB 重建策略版本）。
- **验收标准**：重启后 `ListReplayArtifacts()` 仍返回完整工件集合；`Registry` 从 DB 重建后 `GetActive` 结果与重启前一致。

#### P1-2 回放任务集的选择/采样策略

- **描述**：提供按「程序类型 / 时间窗口 / 结果多样性 / 抽样上限」筛选回放任务集的能力；默认「跨程序类型 + 近 N 个 COMPLETED 任务 + 上限 M」抽样，避免只在一个程序上验证（对齐设计文档 §10.1「新策略必须在多个程序类型上验证」）。
- **验收标准**：抽样函数对同一输入产出确定性子集；默认采样跨 ≥ 2 个程序类型；超出上限自动截断。

#### P1-3 回放结果可追溯

- **描述**：每次影子评估生成 `ReplayRun` 记录（候选策略版本、回放任务清单、每个任务的候选/当前结果、结论），可审计「为什么晋级/否决」。
- **验收标准**：`ReplayRun` 记录含全部任务级明细；前端/CLI 可按 `strategy_version` 查询历史影子评估报告。

---

### P2 — 性能 / 增量 / 前端报告（Nice to Have）

- **P2-1 回放性能优化**：回放任务集并行执行（独立 worker 池内并发）、缓存「当前策略在同一工件上的回放结果」避免重复跑基线（当前策略结果只随工件变化，不随候选变化）。
- **P2-2 增量回放**：仅对「工件 hash 或策略版本变化」的任务重新回放，未变化任务复用上次结果。
- **P2-3 前端影子评估报告**：在现有治理工作台新增「影子评估」页，展示候选 vs 当前的指标对比、任务级明细、晋级/否决理由（依赖 P1-3 追溯数据）。

---

## 6. UI 相关

- **P0 不涉及前端**：核心是后端 `internal/meta` + `internal/controlplane` + 新 `internal/replay` 的闭环改造。
- **P1/P2 才需要前端**（P2-3）：在治理工作台新增影子评估报告页。P0 阶段如需人工审批入口，复用现有 `MetaService.Promote`（已有 HTTP 暴露，`controlplane/handler.go` 已接线），无需新增页面。

---

## 7. 待确认问题（Open Questions）

1. **回放执行环境的粒度**：P0 用「独立 worktree + 规则化引擎 + 可选独立 worker 池」是否满足隔离诉求，还是必须强制「独立沙箱进程/容器 + 独立 worker 池」？（涉及 `sandbox` 当前仅「检测式」内存限制、无 cgroup/namespace 的能力边界，见 `sandbox.go` 顶部诚实声明。）
2. **历史任务工件的存储位置**：P0 先用 `artifact.Manager`（文件 + sha256）落盘、P1 再落 DB，还是 P0 直接落 DB（`model` schema 已预留字段但 Persister 从未填）？这决定 P0 的工期与跨重启能力。
3. **候选策略来源与确定性 seed 管理**：`ReplaySeed` 由谁生成、是否随工件固定保存？LLM 回放（P1）的 N 次重跑次数与统计判定阈值（显著性水平、置信区间方法）如何定？
4. **回放失败与依赖漂移的处理**：历史程序依赖已变（如源码外部依赖版本升级、Docker 镜像 digest 失效）导致回放无法编译/运行，是「剔除该任务」还是「计为退化/失败」？这直接影响 `RegressionRate` 语义与晋级 gate。
5. **回放与在线任务的并发资源配额**：影子回放的 CPU/内存/worker 预算上限如何配置？是否需要「回放只能在空闲窗口跑」或独立的资源配额表，避免影子评估抢占在线优化吞吐？
