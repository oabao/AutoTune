// Package agent 实现 RSI Core 的多 Agent 协作优化循环（严格对齐 D02 §5/§6）。
//
// 角色与职责（D02 §5.2）：
//   - Planner     制定优化计划（阶段序列），只读，调度 Agent
//   - Analyst     分析程序与性能瓶颈，输出必须带证据（Finding）
//   - Hypothesis  将瓶颈转化为可验证优化假设（含预期/风险/验证方法）
//   - Optimizer   生成候选配置（说明原因/预期影响/风险/验证方法）
//   - Experiment  通过确定性引擎执行 Benchmark（真实工具，不交给模型判断）
//   - Evaluator   独立评价（正确性→约束→性能→统计可信度），复用 optimizer.Evaluate
//
// 协作机制（D02 §6.1）：状态机驱动 + 结构化任务 + 工具调用，而非自由对话。
// 未配置模型时（client 为 nil），Run 返回错误，由上层回退到规则化 Engine。
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
	"rsi-platform/internal/artifact"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/codingagent"
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

// Runner 是 LLM 驱动的优化 Agent 编排器。
type Runner struct {
	knowledge    *knowledge.Store
	priorContext knowledge.PriorContext
	sourceID     string
	contract     adapter.FrozenContract
	Admission    *adapter.AdmissionMonitor
	resolver     llm.Resolver
	adapter      adapter.Adapter
	bench        *benchmark.Engine
	workload     benchmark.Workload
	spec         benchmark.RunSpec
	observer     optimizer.Observer
	strategies   *meta.Registry      // 可选：ACTIVE 策略回灌（prompt 等）
	workerMgr    *worker.Manager     // 可选：Worker 调度（领取/租约/归还/故障检测）
	workerID     string              // 执行实验的 Worker ID
	dispatcher   *worker.Dispatcher  // 可选：分布式分发通道（nil=进程内执行）
	codingAgent  *codingagent.Client // 可选：本地 coding agent（源码优化「编码」环节委托给它）
	artifactMgr  *artifact.Manager   // 可选：构建制品/日志/源码 patch 归档（D03 §6.2 Step 10）
	rounds       int                 // 自回归轮数上限

	// rollback 累计本次任务对用户工程文件的回滚情况（结束时统一告知用户，见 Run 的 defer）。
	rollback adapter.RollbackTracker

	// depPolicy 是依赖门禁的策略位（P1-3 T03）。零值 = 宽松。
	// 与 optimizer.Engine 同口径：零值即正确缺省，严格是调用方显式立场。
	depPolicy adapter.DependencyPolicy

	// depBaseQuals 是**基线期**依赖门禁产出的资格限定（描述整轮运行的环境）。
	//
	// 为什么存字段而不是给 RunSourceOptimization 加参数：加参数要改 9 处测试调用点，
	// 而那些调用点构造的是「源码优化」的局部场景，与基线无关 —— 为一次传递
	// 让 9 个测试跟着改，会把不相关的耦合带进测试。
	//
	// 生命周期：Run 在基线门禁之后写入（每次 Run 都覆盖，含 resume 分支），
	// 因此不存在跨任务的脏值。Run 之外读它没有意义（零值 = 无结论）。
	depBaseQuals []optimizer.Qualification

	// ckptStore 是可选检查点存储：非 nil 时每轮结束落库检查点，支持断点续跑；
	// nil 时行为与未引入检查点前完全一致（不落库、不恢复）。
	ckptStore CheckpointStore
	// taskID 是显式声明的任务 ID（检查点归属）；为空时回退 spec.TaskID。
	taskID string
	// resume 是 ResumeFrom 注入、Run 消费一次的续跑状态。
	resume *resumeState

	// serveRunner 是 serve 模式候选评价的采样引擎 seam（nil = 不启用 serve 模式）。
	// 生命周期不在这里：Start / Stop 由 optimizer.ServeEvaluator 收口（不变量 C10-3）。
	serveRunner optimizer.ServeRunner
	// evalMode 是调用方显式指定的评价模式；空串表示自动判定（benchmark.ResolveEvalMode）。
	// 用空串而不是再加一个 bool：空串天然是「没指定」的零值，所有构造方式都会落到自动判定，
	// 不会因为漏调一个 setter 就静默停在 once。
	evalMode benchmark.EvalMode

	// searchStrategy 是**用户在界面上显式选择**的搜索算法（grid / random / auto）。
	// 空字符串与 auto 等价：表示用户没有偏好，算法完全由 strategies 里的 ACTIVE 策略决定。
	// 见 SetSearchStrategy / effectiveSearchAlgorithm 的优先级说明。
	searchStrategy string

	// genLimits 是「模型每轮必须产出多少」的下限/上限（每轮候选数、假设数）。
	// 零值 = 未配置 → generationLimits() 会填成 optimizer.DefaultGenerationLimits()。
	// 见 SetGenerationLimits 与 enforce* 系列函数。
	genLimits optimizer.GenerationLimits
}

// agentMaxCandidateNotes 是单个候选最多展开的数据可信度提示条数。
//
// 与 optimizer 侧同名常量取同一值（5）：serve 会为每个失败窗口产出一条提示，逐条展开
// 会把事件流刷满，而同类原因对用户的可操作性完全相同（剩余条数合并成一条说明）。
const agentMaxCandidateNotes = 5

// New 创建 Agent Runner。resolver 为 nil 或未启用时不可用（上层应回退规则化搜索）。
func New(resolver llm.Resolver, a adapter.Adapter, be *benchmark.Engine, wl benchmark.Workload, spec benchmark.RunSpec, frozen ...adapter.FrozenContract) *Runner {
	return &Runner{resolver: resolver, adapter: a, bench: be, workload: wl, spec: spec, rounds: 3, contract: adapter.TaskContract(frozen), Admission: &adapter.AdmissionMonitor{}}
}

func (r *Runner) admit(role string, req adapter.GateRequest) *adapter.AdmissionRejection {
	return r.Admission.Check(role, req)
}

// SetKnowledgeStore shares the service cache for hypothesis history and prior retrieval.
func (r *Runner) SetKnowledgeStore(s *knowledge.Store) { r.knowledge = s }

// SetObserver 注入进度事件观察者。
func (r *Runner) SetObserver(o optimizer.Observer) { r.observer = o }

// SetStrategyRegistry 注入策略注册表（Meta-Optimizer 回灌：ACTIVE 策略影响后续优化）。
func (r *Runner) SetStrategyRegistry(reg *meta.Registry) { r.strategies = reg }

// SetWorkerScheduler 注入 Worker 调度（D04 §16.3：实验执行经 Worker 领取/租约/归还）。
func (r *Runner) SetWorkerScheduler(mgr *worker.Manager, workerID string) {
	r.workerMgr = mgr
	r.workerID = workerID
}

// SetDispatcher 注入分布式分发通道（nil=候选评价进程内执行）。
func (r *Runner) SetDispatcher(d *worker.Dispatcher) { r.dispatcher = d }

// SetCodingAgent 注入本地 coding agent（源码优化「编码」环节委托给它自主改码）。
func (r *Runner) SetCodingAgent(c *codingagent.Client) { r.codingAgent = c }

// SetRounds 设置**优化迭代轮数**（不是压测轮数，两者是不同的东西）。
//
//	优化迭代轮数：跑几轮「分析→假设→生成候选→实验→评估」闭环。每轮都可能调用一次
//	              agent 生成候选，是任务耗时的主要来源。上限 3 轮时启用「每轮重新分析」。
//	压测轮数：   单个候选在一次实验里跑几次采样（benchmark.NewEngineWithRounds）。
//	              它决定指标统计的样本量，不影响迭代次数。
//
// 为什么需要显式设置（真实困惑）：Runner 构造时把迭代轮数写死成 3，
// 而 CreateTaskRequest.Rounds 只传给了压测引擎。于是用户传 rounds=1 期待「只迭代一轮」，
// 实际却跑满 3 轮、调用 agent 3 次，任务耗时 10 分钟起步 —— 参数名一样、语义不同，
// 用户没有任何办法察觉。现在由 controlplane 用同一个值同时设置两处，并在此说明差异。
//
// rounds <= 0 时忽略（保持构造时的默认值），避免调用方漏传就把轮数设成 0。
func (r *Runner) SetRounds(rounds int) {
	if rounds > 0 {
		r.rounds = rounds
	}
}

// SetSearchStrategy 设置**用户在界面上显式选择**的搜索算法（grid / random / auto）。
//
// 为什么需要这个 setter（真实缺陷）：controlplane 收到 CreateTaskRequest.SearchStrategy 后，
// 只在「无模型 → 规则化 Engine」那条分支读了它；agent 路径从头到尾没有读过这个字段。
// 后果是任务走 LLM 多 Agent 自回归时（正常情况），界面上那个搜索策略选择**完全不生效**，
// 走到规则兜底时用的还是注册表 ACTIVE 策略，而整个界面没有任何提示 ——
// 又一个「操作看起来成功、实际没生效」的例子。
//
// 优先级（见 effectiveSearchAlgorithm，实现集中在 optimizer.ResolveSearchStrategy）：
// 用户显式指定 > Meta-Optimizer 的 ACTIVE search_algorithm 策略 > 默认 grid。
// 用户选 auto / 未传时不会削弱策略进化：算法照旧由 ACTIVE 策略决定。
// 无法识别的值按 auto 处理（与 ResolveSearchStrategy 一致），归一化在这里不做报错 ——
// 校验属于入口层（controlplane.Create 会对非法值直接返回 400）。
func (r *Runner) SetSearchStrategy(s string) {
	r.searchStrategy = strings.ToLower(strings.TrimSpace(s))
}

// SetGenerationLimits 设置「模型每轮必须产出多少」的下限/上限（每轮候选数、假设数）。
//
// 为什么需要（真实缺陷）：假设数量的要求此前是**写死**在提示词里的字符串
// （"请提出 2~4 条可验证的优化假设"），事后校验只有「不能为空」。于是模型只返回 1 条
// 完全合法 —— 用户配不出「至少 3 条」，也看不到「模型偷懒」这件事。
// 候选数量同理：`propose` 把 n 传给模型，但模型给 1 个也算合格
// （nonEmptyConfigs 只看 len>0），一轮实验预算因此跑不满。
//
// 传零值（未配置）时按 optimizer.DefaultGenerationLimits() 生效：默认下限仍然拦得住
// 「只给 1 条」这种最极端的偷懒，同时不改变「用户什么都不配」时的行为。
func (r *Runner) SetGenerationLimits(l optimizer.GenerationLimits) { r.genLimits = l }

// generationLimits 返回本次运行实际使用的产出量配置（未配置 → 默认值）。
//
// 归一化用 optimizer.GenerationLimits.Normalized()（而非报错版）：agent 是执行侧，
// 校验归入口层（controlplane.Create 对非法配置直接返回 400）。执行侧再报一次错只会
// 让同一个问题出现两个说法。
func (r *Runner) generationLimits() optimizer.GenerationLimits { return r.genLimits.Normalized() }

// SetArtifactManager 注入产物管理器（源码优化的构建制品/日志/patch 归档）。
func (r *Runner) SetArtifactManager(m *artifact.Manager) { r.artifactMgr = m }

// emit 上报一条进度事件。
//
// round 是事件所属的自回归轮次：0 表示不属于任何轮次（DISCOVERING / BASELINING /
// ANALYZING / 源码优化等阶段），1..N 表示第 N 轮迭代产生的事件。前端据此按轮次分组
// 展示「每轮生成了什么候选、结果如何」，并画出轮次维度的指标演进。
func (r *Runner) emit(role, typ, stage string, round int, msg string) {
	if r.observer != nil {
		r.observer(optimizer.Event{Role: role, Type: typ, Stage: stage, Round: round, Message: msg})
	}
}

// emitRoundProgress 上报「第 N 轮」的进度事件（轮次透传给 emit，供前端按轮分组）。
func (r *Runner) emitRoundProgress(round int, stage, msg string) {
	r.emit("optimizer", "status", stage, round, msg)
}

// enabled 报告是否存在可用模型。
func (r *Runner) enabled() bool {
	return r.resolver != nil && r.resolver.Enabled()
}

// clientFor 按角色返回客户端；未配置返回 nil。
func (r *Runner) clientFor(role string) *llm.Client {
	if r.resolver == nil {
		return nil
	}
	return r.resolver.ClientFor(role)
}

// optimizerPrompt 返回当前 ACTIVE 的 prompt 策略（Meta-Optimizer 回灌），无则用默认。
func (r *Runner) optimizerPrompt() string {
	if r.strategies != nil {
		if s := r.strategies.GetActive(string(meta.StrategyPrompt)); s != nil {
			if p, ok := s.Config["prompt"].(string); ok && strings.TrimSpace(p) != "" {
				return p
			}
		}
	}
	return optimizerSystem
}

// searchAlgorithm 返回 ACTIVE search_algorithm 策略指定的算法（grid/random，无则空）。
//
// 这是**策略进化（Meta-Optimizer）的默认值**，不是用户的选择：用户的选择存在
// r.searchStrategy 里，两者由 effectiveSearchAlgorithm 按优先级合成。
func (r *Runner) searchAlgorithm() string {
	if r.strategies != nil {
		if s := r.strategies.GetActive(string(meta.StrategySearchAlgorithm)); s != nil {
			if alg, ok := s.Config["algorithm"].(string); ok {
				return alg
			}
		}
	}
	return ""
}

// effectiveSearchAlgorithm 返回本次 run **实际使用**的搜索算法（grid / random，永不为空）。
//
// 优先级：用户显式指定 > ACTIVE 策略 > 默认 grid。优先级本身的实现只在
// optimizer.ResolveSearchStrategy 一处，本方法只负责把两个来源喂进去 ——
// controlplane 的规则化 Engine 路径用同一个函数解析，两条路径的次序不会漂移。
func (r *Runner) effectiveSearchAlgorithm() string {
	return optimizer.ResolveSearchStrategy(r.searchStrategy, r.searchAlgorithm())
}

// searchStrategySource 用人话说清「这次用的算法是谁定的」。
//
// 为什么要专门写这个：搜索策略是唯一一个「有两个来源、还可能互相覆盖」的运行参数。
// 只报算法名的话，用户看到 random 无法判断是自己的选择生效了、还是策略进化给的，
// 而这两件事的排查方向完全不同（一个是界面/API 传参，一个是策略注册表）。
// 因此事件流里必须带上来源，且覆盖发生时要点明被覆盖的 ACTIVE 策略值。
// 文案实现与 controlplane 的规则化路径共用 optimizer.DescribeSearchStrategySource。
func (r *Runner) searchStrategySource() string {
	return optimizer.DescribeSearchStrategySource(r.searchStrategy, r.searchAlgorithm())
}

// exploreRatio 返回 ACTIVE budget_allocation 策略的探索比例（0~1，无则 0）。
func (r *Runner) exploreRatio() float64 {
	if r.strategies != nil {
		if s := r.strategies.GetActive(string(meta.StrategyBudgetAllocation)); s != nil {
			if v, ok := s.Config["explore_ratio"].(float64); ok {
				return v
			}
		}
	}
	return 0
}

// rankingMetric 返回 ACTIVE candidate_ranking 策略指定的优先排序指标（无则空）。
func (r *Runner) rankingMetric() string {
	if r.strategies != nil {
		if s := r.strategies.GetActive(string(meta.StrategyCandidateRanking)); s != nil {
			if m, ok := s.Config["metric"].(string); ok {
				return m
			}
		}
	}
	return ""
}

// Run 执行完整的多 Agent 优化闭环。
func (r *Runner) Run(goal *optimizer.Goal, actx *adapter.Context) (*optimizer.Report, error) {
	if goal == nil {
		return nil, fmt.Errorf("optimization goal missing")
	}
	bound, bindErr := r.spec.BindExecution(actx, r.workload, goal.Object)
	if bindErr != nil {
		return nil, bindErr
	}
	if !r.enabled() {
		return nil, fmt.Errorf("agent: 未配置模型，无法执行 LLM 驱动优化")
	}
	previousSpec := r.spec
	r.spec = bound
	defer func() { r.spec = previousSpec }()
	actx = bound.ExecutionContext(actx)
	if v := r.contract.Verification; v != nil {
		actx.Build = adapter.CloneBuildSpec(v.Build)
	}

	if err := goal.Validate(); err != nil {
		return nil, err
	}

	// 指标级实际效应量门槛（DEC-014）：由 Adapter Manifest 声明，未声明的指标回落平台缺省。
	//
	// 与 engine 侧同一口径：Adapter 是唯一知道「这个指标的 10% 算不算大」的一方，
	// 在 Run 的入口取一次就接进了整条评价链（参数候选与源码候选都用它）。
	// 用副本不改写入参：GoalHash 与报告要看到用户原样提交的 Goal。
	evalGoal, err := goal.WithPracticalEffects(r.adapter.Describe().PracticalEffects()).ParameterGoal(r.contract)
	if err != nil {
		return nil, err
	}
	evaluatorConfigID, err := evalGoal.EvaluatorConfigID()
	if err != nil {
		return nil, err
	}
	r.emit("evaluator", "status", "EVALUATING", 0,
		evalGoal.PracticalEffectsSummary(""))

	// 并发安全（真机事故根因）：Adapters 是进程级单例，而「apply → 实验 → rollback」
	// 依赖适配器实例上的快照（snapshot / tomlBackups）。两个任务并发跑同一 Adapter 时，
	// A 的 rollback 会把 B 的快照与备份一起清掉 —— B 的工程文件永远回不来，且 B 的实验
	// 可能测的是基线配置（假数据）。这里按**适配器实例**加锁，让这段临界区串行；
	// 不同适配器（不同语言的程序）仍是并行的。
	// defer 顺序：unlock 注册最早 → 最后执行，保证「先回滚、再放锁」。
	unlock := adapter.LockAdapter(r.adapter)
	defer unlock()

	// 任务开始时的**原始配置**快照（深拷贝）。
	//
	// 为什么需要它：actx.Configuration 在整轮任务里被反复改写（每个候选 ApplyConfiguration、
	// 适配器 Build 写入派生键）。而「候选配置」的语义是**相对程序原始状态的一组覆盖** ——
	// 没有这份快照，第二候选就是在第一候选改过的 map 上继续合并，源码优化也会继承
	// 最后一个候选的值，于是「收益」里混进了配置差异。
	baselineConfig := adapter.CloneConfiguration(actx.Configuration)
	actx.Candidate = nil
	defer func() { actx.Candidate = nil }()

	ctx, cancel := context.WithTimeout(context.Background(), agentRunTimeout())
	defer cancel()

	// 0. 断点续跑：消费 ResumeFrom 注入的检查点状态（一次性）。
	//
	// 目标哈希在这里再校验一次：ResumeFrom 不传 goal 时不会校验，而「目标变了就不能复用
	// 旧结果」是硬约束，必须在真正跑之前拦下。
	// 放在回滚 defer 之前：续跑被拒时不必注册 defer（什么也没改）。
	resume := r.takeResume()
	if resume != nil {
		if err := validateGoalHash(resume.goalHash, goal); err != nil {
			return nil, err
		}
		// 配置校验必须在复用 baseline 之前：baseline 是在**当时那份配置**下测的，
		// 配置变了还沿用它，回归判定会把「配置差异」当成「优化收益」。
		if err := validateConfigHash(resume.configHash, baselineConfig); err != nil {
			return nil, err
		}
		r.emit("planner", "status", "RESUMING", 0, fmt.Sprintf(
			"从检查点续跑：已恢复第 %d 轮的 %d 个候选结果，下一轮为第 %d 轮",
			resume.round, len(resume.evals), resume.round+1))
	}

	// 兜底回滚（D03 §3.3 原则二安全阀）：适配器把候选配置写进用户工程文件时
	// （如 Rust 改写 Cargo.toml 的 [profile.release]），任务结束后必须恢复原样���
	// 放在最前面注册，覆盖所有退出路径：正常完成 / 返回错误 / ctx 取消 / panic。
	// defer 顺序（LIFO）：先执行真正的回滚，再由 reportRollback 把「恢复了哪些文件 /
	// 失败原因」作为一条系统事件告知用户；回滚失败不影响任务结果。
	r.rollback.Reset()
	defer r.reportRollback()
	// 任务收尾：**忽略**回滚错误（保持原语义 —— 回滚是收尾动作，不能让原本成功的任务
	// 变成失败）。候选循环里的回滚则会检查返回值并中止，两处语义不同是刻意的。
	defer func() { _ = r.rollback.Rollback(r.adapter, actx) }()

	// serve 容器孤儿回收（L3 兜底，见 serve_gc.go）。
	//
	// defer 顺序（LIFO）是关键：本行注册**晚于**上面两个 rollback defer，因此**先于**它们执行
	// —— 先杀容器、再回滚工程文件。理由：serve 容器活着时会读挂载的工程目录，边回滚边被读
	// 会读到「一半旧一半新」的中间状态（构建产物与源码不匹配），排查成本极高。
	// 回收失败只 log，不影响任务结果。
	defer r.reapTaskServe(actx)

	// 1. Planner：分析程序、制定优化计划（D02 §5.2.1）。
	r.emit("planner", "status", "DISCOVERING", 0, "正在分析程序并发现可调参数…")
	program, err := optimizer.AnalyzeProgram(r.adapter, actx)
	if err != nil {
		return nil, err
	}
	space, err := optimizer.BuildSpace(program.Parameters)
	if err != nil {
		return nil, err
	}
	if len(space.Parameters) == 0 {
		return nil, fmt.Errorf("未发现可调参数")
	}
	r.emit("planner", "status", "DISCOVERING", 0, fmt.Sprintf("程序分析完成：语言=%s，发现 %d 个可调参数", program.Language, len(space.Parameters)))

	r.priorContext = program.PriorContext(actx, space)
	if resume != nil {
		// Historical checkpoints have no measured program version for the restored baseline.
		r.priorContext.Version = ""
	}
	plan := planStages(goal)
	r.emit("planner", "status", "PLANNING", 0, fmt.Sprintf("优化计划：%s", strings.Join(stageNames(plan), " → ")))

	// 2. 基线采集（Experiment Agent 执行）。续跑时直接复用检查点里的基线：
	// 基线是一次完整压测，重复采集纯属浪费（长任务是按天计的）。
	//
	// 模式只解析一次：actx 在一次 Run 内不变，重复解析只会让事件文案漂移。
	// 必须在基线之前解析——基线本身就按模式分流（once 是自报量、serve 是平台独立发压，
	// 两者指标名与量纲不同，混用会让回归判定整段失效）。
	decision := r.resolveEvalMode(actx)
	r.emitEvalMode(decision)
	mode := decision.Mode

	// 依赖门禁（P1-3 T03）—— 顺序与规则引擎一致：模式 → 依赖 → 基线。
	//
	// 与 optimizer.Engine 用同一个门禁、同一份文案（DependencyGateNotice），
	// 两条执行体说同一句话；两处各写一遍的下场是用户以为遇到了两种问题。
	// 基线期结论 baseQuals 会挂到每个候选（含源码候选）上。
	baseGate := adapter.GateDependencies(adapter.SnapshotDependencies(r.adapter), r.depPolicy)
	r.emit("experiment", "status", "BASELINING", 0, optimizer.DependencyGateNotice("基线", baseGate))
	if baseGate.Block {
		// 含「可重试」：环境问题，重跑可能成功，与「配置错误」处置不同。
		return nil, fmt.Errorf("依赖不可用（可重试），无法采集可信基线：%s", baseGate.Reason)
	}
	baseQuals := optimizer.DependencyQualifications(baseGate)
	// 源码候选（L3）也挂同一份基线期结论：它和参数候选用的是同一环境的同一份事实。
	r.depBaseQuals = baseQuals

	var baseline map[string]float64
	// baselineStats 是基线的每指标采样分布：统计显著判定（D02 §9.4）是双样本检验，
	// 只有均值做不了 —— 少了它，所有候选都会因为「基线样本不足」被判 PROMISING。
	var baselineStats map[string]benchmark.MetricStats
	if resume != nil && len(resume.baseline) > 0 {
		baseline = cloneMetrics(resume.baseline)
		baselineStats = cloneMetricStats(resume.baselineStats)
		r.emit("experiment", "status", "BASELINING", 0,
			fmt.Sprintf("复用检查点基线指标（免重复采集）：%s", formatMetrics(baseline)))
		if len(baselineStats) == 0 {
			// 静默降级禁止：历史检查点没存分布时，本轮所有候选都只能判「无法判定」，
			// 用户必须知道这不是候选的问题。
			r.emit("experiment", "status", "BASELINING", 0,
				"检查点未记录基线采样分布（旧版本检查点），本轮无法做统计显著判定：候选的退化判定将一律为 PROMISING（需重跑基线才能恢复判定能力）")
		}
	} else {
		r.emit("experiment", "status", "BASELINING", 0, "开始采集基线指标…")
		baseline, baselineStats, err = r.runBaselineForWithStats(actx, mode)
		if err != nil {
			return nil, err
		}
		r.emit("experiment", "status", "BASELINING", 0, fmt.Sprintf("基线采集完成：%s", formatMetrics(baseline)))
	}

	// 3. Analyst：读基线指标，输出带证据的 Finding（D02 §5.2.2）。
	r.emit("analyst", "status", "ANALYZING", 0, "AI 分析基线指标，定位性能瓶颈…")
	scopes := adapter.ParameterScopes(program.Parameters)
	req := adapter.BranchRequest(r.contract, adapter.ChangeParameter, "F2", adapter.AdmissionCandidateID(actx.ProgramID))
	if denied := r.admit("G1-config-branch", req); denied != nil {
		return nil, denied
	}
	findings, err := r.analyze(ctx, actx, goal, baseline, space)
	if err != nil {
		return nil, fmt.Errorf("Analyst 分析失败: %w", err)
	}
	for _, f := range findings {
		r.emit("analyst", "finding", "ANALYZING", 0, fmt.Sprintf("发现[%s, 置信度%.0f%%]：%s", f.Type, f.Confidence*100, f.Observation))
	}

	// 4. Hypothesis：把 Finding 转化为可验证假设（D02 §5.2.3）。
	r.emit("hypothesis", "status", "ANALYZING", 0, "AI 形成优化假设…")
	hyps, err := r.hypothesize(ctx, actx, goal, space, findings)
	if err != nil {
		return nil, fmt.Errorf("Hypothesis 生成失败: %w", err)
	}
	r.recordHypotheses(actx.TaskID, hyps)
	for _, h := range hyps {
		r.emit("hypothesis", "hypothesis", "ANALYZING", 0, fmt.Sprintf("假设[%s]：%s（预期 %s）", h.Confidence, h.Hypothesis, h.Expected))
	}

	// 5. 自回归：Optimizer 生成候选 → Experiment 执行 → Evaluator 评价 → 回灌（D02 §6.2）。
	if r.optimizerPrompt() != optimizerSystem {
		r.emit("optimizer", "status", "OPTIMIZING", 0, "已加载 ACTIVE 策略的 prompt（Meta-Optimizer 回灌生效）")
	}
	// 搜索算法的来源必须显式上报：用户界面上有一个 Grid/Random 选择，若不说清「这次到底
	// 用没用你选的那个」，用户只能靠猜（此前 agent 路径根本没读这个字段，见 SetSearchStrategy）。
	// 同时说明它作用在哪一步：候选正常情况下由模型生成，算法只管模型失效时的规则兜底。
	r.emit("optimizer", "status", "OPTIMIZING", 0,
		fmt.Sprintf("规则兜底搜索算法：%s（%s）；候选由模型生成，算法仅用于模型不可用时兜底",
			r.effectiveSearchAlgorithm(), r.searchStrategySource()))
	cm := optimizer.NewCandidateManager()
	// 预算门：在执行候选前预占额度，结束后按实际结果释放。
	//
	// 为什么不能只靠下面的 `len(evals) < goal.MaxExperiments`：
	//  1. 实验中途失败被 delete(tested) 后重试时 evals 不增加，但实验已跑过
	//     → 实际次数会超过上限
	//  2. 续跑时 evals 从检查点恢复，「已经烧掉几次实验」无法还原
	//     → 续跑后又能跑满一整个预算，总次数翻倍
	// 账本记的是「预占/消耗」，更接近真实资源使用。
	gate := newBudgetGate(optimizer.BudgetLimits{MaxExperiments: goal.MaxExperiments})
	var evals []*optimizer.EvaluatedCandidate
	// skips 收集「测量前跳过」的逐候选记录（N45），跨轮累加。
	//
	// 为什么在循环里收集而不是事后从 evals 反推：跳过的候选**从不进入 evals**
	// （这是本次修复的核心约束），唯一证据来源就是产生跳过的那一刻。
	var skips []optimizer.SkipRecord
	// F-补4 第 2/3 条事件：候选级「因资源指标不可得被判 INFEASIBLE」与任务级覆盖率告警。
	var coverage optimizer.ResourceCoverage
	// memo 取代原来的 tested map：键从「配置内容」升级为「四元组」。
	//
	// 为什么：同一个配置在不同契约/环境/数据集下结果完全不同，
	// 却因为配置内容一样被当成「已测过」跳过。
	// 契约收紧后旧结论已不成立，但配置没变 → 从不重测 → 报告里出现站不住的结论。
	memo := newExperimentMemoFromSpec(r.spec)
	startRound := resumeStartRound(resume)
	if resume != nil {
		// 续跑：恢复「已完成评价的候选 + 已测配置」，从检查点的下一轮开始迭代。
		// 候选 ID / 配置 / 评价原样保留（报告与 Pareto 排序据此产出，不重跑实验）。
		evals = append(evals, resume.evals...)
		// 续跑：用检查点里的键恢复记忆表。
		//
		// 注意这里假设「续跑时契约/环境/数据集未变」—— 若变了，
		// 旧的 quad key 与新的不匹配，自然不命中（宁可重测也不错误复用）。
		resumeKeys := make([]string, 0, len(resume.tested))
		for key := range resume.tested {
			resumeKeys = append(resumeKeys, key)
		}
		memo = newExperimentMemoFromKeys(r.spec.TaskID, r.spec.AdapterVersion, r.spec.ProgramID, resumeKeys)
		// 关键：把「已烧掉的实验次数」写回账本。
		// 不做这一步的话，续跑后又能跑满一整个预算，总次数翻倍。
		gate = newBudgetGateFromUsage(optimizer.BudgetLimits{MaxExperiments: goal.MaxExperiments}, len(evals))
	}
	roundSize := maxInt(1, (goal.MaxExperiments+r.rounds-1)/r.rounds)
	firstRoundSize := roundSize
	if ratio := r.exploreRatio(); ratio > 0 && ratio < 1 {
		// 探索比例：首轮粗扫描分配更多候选，其余轮均分精调（budget_allocation 回灌）。
		firstRoundSize = maxInt(1, int(float64(goal.MaxExperiments)*ratio))
		r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf("已加载 ACTIVE budget_allocation 策略：探索比例 %.0f%%", ratio*100))
	}

	// 产出量配置必须显式报一次：用户配了「每轮 3~5 个候选 / 至少 3 条假设」，
	// 不主动说明生效值的话，唯一能确认它生效的方式是数事件流里的实验条数。
	lim := r.generationLimits()
	r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf("模型产出量配置：%s", lim.Describe()))

	// 配置与预算矛盾时必须提前说清：每轮上限 × 轮数 < 总预算，意味着这一趟跑不满预算。
	// 不说的话用户只会看到「预算 40，实际测了 16 个」而找不到原因（这是本次新增
	// 「每轮上限」带来的新可能，必须自己解释自己）。
	if maxByRounds := lim.CandidatesPerRoundMax * r.rounds; maxByRounds < goal.MaxExperiments {
		r.emit("optimizer", "error", "OPTIMIZING", 0, fmt.Sprintf(
			"配置与预算冲突：每轮候选上限 %d 个 × 最多 %d 轮 = 最多 %d 个候选 < 实验预算 %d 个。本次最多只会测 %d 个候选；要跑满预算请调大「每轮候选数上限」或轮数",
			lim.CandidatesPerRoundMax, r.rounds, maxByRounds, goal.MaxExperiments, maxByRounds))
	}

	capNoticed := false   // 「每轮候选数被上限收窄」只说明一次，避免每轮重复
	floorNoticed := false // 「下限被预算限制」同理只说明一次
	for round := startRound; round <= r.rounds && len(evals) < goal.MaxExperiments; round++ {
		remaining := goal.MaxExperiments - len(evals)
		if remaining <= 0 {
			break
		}
		// 本轮的依赖阻断计数（P1-3 §4.3.1）：**某一轮的非空候选集合被全部阻断
		// 就立即中止**，不等后续轮次 —— 后续轮次要烧 LLM 调用，而环境不会在
		// 同一秒自己好。
		depBlockedThisRound, depGatedThisRound := 0, 0
		depBlockedReason := ""
		n := roundSize
		if round == 1 {
			n = firstRoundSize
		}
		// 每轮候选数按用户配的上限夹一次（防模型/防预算算出「一轮几十个」把耗时打爆）。
		// 只在真的改变时说明，且整趟只说明一次 —— 每轮一条同样的话会把事件流刷满。
		if capped := lim.CapCandidates(n); capped != n {
			if !capNoticed {
				r.emit("optimizer", "status", "OPTIMIZING", round, fmt.Sprintf(
					"每轮候选数按配置收窄：按「预算 ÷ 轮数」算出 %d 个，超过配置上限 %d 个，本轮改为 %d 个（总量可能因此跑不满预算；要跑满请调大每轮候选上限或调小轮数）",
					n, lim.CandidatesPerRoundMax, capped))
				capNoticed = true
			}
			n = capped
		}
		n = minInt(n, remaining)
		// 用户把下限配得比「本轮能测的数量」还高时要说清：否则他会以为配置没生效。
		// 默认下限撞上预算耗尽属于正常收尾，不提示（见 DemandExceedsBudget）。
		if lim.DemandExceedsBudget(n) && !floorNoticed {
			r.emit("optimizer", "status", "OPTIMIZING", round, fmt.Sprintf(
				"每轮候选下限配置为 %d 个，但本轮按剩余预算只应测 %d 个：本轮按 %d 个要求模型（下限受预算限制无法满足）",
				lim.CandidatesPerRoundMin, n, n))
			floorNoticed = true
		}
		stage := "OPTIMIZING"
		if round > 1 {
			stage = "ITERATING"
		}
		r.emitRoundProgress(round, stage, fmt.Sprintf("第 %d 轮：Optimizer 生成候选配置…", round))

		proposals, err := r.propose(ctx, actx, goal, baseline, space, hyps, evals, n, round)
		if err != nil {
			// 兜底时点名算法：这是搜索策略唯一真正生效的时刻，不说清就等于用户永远不知道
			// 自己选的那个算法有没有被用上。
			r.emit("optimizer", "status", stage, round,
				fmt.Sprintf("第 %d 轮候选生成失败：%v，回退规则采样（%s）", round, err, r.effectiveSearchAlgorithm()))
			proposals = r.ruleFallback(space, n)
		}

		for _, proposal := range proposals {
			cfg := normalizeConfig(proposal, space)
			// Preserve unmatched proposed keys until prescreen can report the incomplete fact.
			for k, v := range proposal {
				if _, known := scopes[k]; !known {
					cfg[k] = v
				}
			}
			key := configKey(cfg)
			if memo.IsTested(cfg) {
				continue
			}
			execution := adapter.ParameterInputs(actx.ProgramID, actx.WorkDir, baselineConfig, cfg)
			manifest := r.adapter.Describe()
			execution.AdapterID, execution.AdapterVersion = manifest.ExecutionIdentity(r.spec.AdapterID, r.spec.AdapterVersion)
			payload := adapter.FreezeParameters(adapter.AdmissionCandidateID(actx.ProgramID), r.contract, scopes, execution)
			req := adapter.GateRequest{AdmissionRequest: payload.Request, CandidateID: payload.ID, FormID: r.configForm(actx, mode)}
			if denied := r.admit("G2-candidate-loop", req); denied != nil {
				skips = append(skips, optimizer.AdmissionSkip(denied, cfg))
				r.emit("optimizer", "status", stage, round, denied.Error())
				continue
			}
			actx.Candidate = &payload
			if err := payload.BindCandidateChange(evaluatorConfigID, manifest); err != nil {
				actx.Candidate = nil
				return nil, fmt.Errorf("candidate %s: %w", payload.ID, err)
			}
			scoringChange := payload.Execution.Change.Clone()
			memo.MarkTested(cfg)

			// 实验前预占一次预算额度。拿不到 = 额度耗尽，停止本趟搜索。
			// 放在应用配置之前：应用配置本身就要动工程文件、消耗资源，
			// 若在应用后才预占，一个预算已满的任务仍会先改一次工程。
			r.Admission.Attempt.Add(1)
			attemptID := gate.beginAttempt(key)
			if attemptID == "" {
				r.emit("optimizer", "error", "OPTIMIZING", round,
					fmt.Sprintf("实验预算已耗尽（%s），停止继续测试候选", gate.describe()))
				return nil, errBudgetExhausted
			}

			applied, aerr := ApplyCandidateConfig(r.adapter, actx, baselineConfig, cfg)
			// ★ 候选先登记再应用（N45 前移，与 optimizer.Engine 同）：应用失败正是
			// **最需要**候选 ID 的一类跳过 —— 用户要能拿报告里的 candidate_id 去
			// 事件流里找到那一条。前移之前 apply 失败分支根本没有候选可引用。
			c := cm.AddWithID(payload.ID, cfg, "")
			if aerr != nil || (applied != nil && applied.Status != adapter.StatusSuccess) {
				// 应用失败也要回滚：适配器可能在报告失败前已经动过工程文件。
				// 但这里的回滚失败要中止 —— 工程脏了，后面每个候选都会测出假数据。
				if rerr := r.rollback.Rollback(r.adapter, actx); rerr != nil {
					return nil, r.abortByRollbackFailure(round, rerr)
				}
				// ★ 撤掉「已测」标记：这个配置**从未被测量过**，只是应用阶段就失败了。
				// 若保留标记，本轮后续轮次会跳过它（`if tested[key] { continue }`），
				// 续跑时也会跳过（tested 进检查点），最终报告里它等价于「测了但没结果」——
				// 而实际情况是「根本没测」。delete 只作用于本次 run 的 map（续跑时是恢复出来的
				// 那份，同样只影响本 run），语义正是「这次没测成，下次还能试」。
				memo.Untest(cfg)
				// 应用失败属于「没跑成」，归还预占额度（不能算作一次实验消耗）。
				gate.cancelAttempt(attemptID)
				// 分类只认适配器给的码（含 (StatusFailed, nil) 这个载体），认不出就是未知。
				cause := optimizer.ClassifyApplySkip(aerr, applied)
				reason := resultError(applied, aerr)
				skips = append(skips, optimizer.SkipRecord{
					CandidateID: c.ID,
					Config:      cfg,
					Stage:       optimizer.SkipStageApply,
					Cause:       cause,
					Reason:      reason,
				})
				// 跳过必须带原因（文案与规则引擎共用，避免两处执行体措辞漂移）。
				r.emit("experiment", "error", "EXPERIMENTING", round,
					optimizer.CandidateApplyFailed(cause, reason))
				continue
			}

			// ★ N45-d：apply 报成功但注入路径不消费候选的键 ⇒ 没有被真正应用。
			// 与规则引擎同一判据（ClassifyInjectionSkip），处置也一致：回滚 + 跳过。
			// 为什么必须跳过而不是继续测：候选的键没生效 ⇒ 指标等于基线 ⇒
			// 平台会把「什么都没改」读成「这个方向没用」（N46 的键级形态）。
			if cause, detail, bad := optimizer.ClassifyInjectionSkip(applied, adapter.SortedConfigKeys(cfg)); bad {
				if rerr := r.rollback.Rollback(r.adapter, actx); rerr != nil {
					return nil, r.abortByRollbackFailure(round, rerr)
				}
				memo.Untest(cfg)
				gate.cancelAttempt(attemptID)
				skips = append(skips, optimizer.SkipRecord{
					CandidateID: c.ID,
					Config:      cfg,
					Stage:       optimizer.SkipStageApply,
					Cause:       cause,
					Reason:      detail,
				})
				r.emit("experiment", "error", "EXPERIMENTING", round,
					optimizer.CandidateApplyFailed(cause, detail))
				continue
			}

			// ★ N45-d §1.3：成功路径上的告警（静态参数可能未在运行时生效 / 状态不可回滚）。
			// 与规则引擎同一处置：不影响放行，但必须进事件流。
			if applied != nil && len(applied.Warnings) > 0 {
				r.emitNotes(round, "候选 "+shortID(c.ID)+" ", applied.Warnings)
			}

			// 候选依赖门禁（P1-3 T03）：apply 成功、测量未开始 ⇒ 阻断能省机器时间；
			// 但**正确性**的要求是回滚必须先于 continue，否则下一个候选跑在脏配置上，
			// 指标被污染且看不出来。两者冲突时永远选回滚（与 optimizer.Engine 同）。
			curGate := adapter.GateDependencies(adapter.SnapshotDependencies(r.adapter), r.depPolicy)
			depGatedThisRound++
			if curGate.Block {
				if rerr := r.rollback.Rollback(r.adapter, actx); rerr != nil {
					return nil, r.abortByRollbackFailure(round, rerr)
				}
				// 这个配置**从未被测量**：撤掉「已测」标记，续跑时还能再试
				// （理由同 apply 失败分支）。
				memo.Untest(cfg)
				// 没跑成 ⇒ 归还预占额度，不能算作一次实验消耗。
				gate.cancelAttempt(attemptID)
				depBlockedThisRound++
				depBlockedReason = curGate.Reason
				// 门禁跳过的原因码只有一处实现（optimizer.ClassifyGateSkip）。
				skips = append(skips, optimizer.SkipRecord{
					CandidateID: c.ID,
					Config:      cfg,
					Stage:       optimizer.SkipStagePrecheck,
					Cause:       optimizer.ClassifyGateSkip(curGate),
					Reason:      curGate.Reason,
				})
				r.emit("experiment", "status", "EVALUATING", round,
					optimizer.CandidateDependencyBlocked(shortID(c.ID), curGate.Reason))
				continue
			}

			r.emit("experiment", "experiment", "EXPERIMENTING", round, fmt.Sprintf("执行实验：%s", formatConfig(cfg)))

			run := r.evaluateCandidate(actx, key, mode)
			if run.result == nil {
				// 实验确实跑了（只是结果不计入打分），按消耗记账：
				// 机器时间、构建资源、数据准备都已实际占用。
				gate.endAttempt(attemptID, false)
				// 两种「跳过」（窗口不足 / 基础设施失败）都在这里汇合：原因由
				// evaluateCandidate 组装成可直接展示的文案，绝不静默 continue。
				skips = append(skips, optimizer.SkipRecord{
					CandidateID: c.ID,
					Config:      cfg,
					Stage:       run.stage,
					Cause:       run.cause,
					Reason:      run.skipReason,
				})
				r.emit("experiment", "experiment", "EXPERIMENTING", round,
					fmt.Sprintf("%s（%s）",
						optimizer.CandidateNotScored("候选", run.cause, run.skipReason), gate.describe()))
				if rerr := r.rollback.Rollback(r.adapter, actx); rerr != nil {
					return nil, r.abortByRollbackFailure(round, rerr)
				}
				continue
			}
			// 可信度提示在拿到候选 ID 之后透出，事件里才能对应上「是哪一个候选的数据降级了」。
			r.emitNotes(round, "候选 "+shortID(c.ID)+" ", run.notes)
			ev, err := optimizer.EvaluateTaskCandidate(r.contract, payload.Request, scoringChange, actx.ProgramID, nil, run.result, baseline, baselineStats, evalGoal)
			if err != nil {
				gate.endAttempt(attemptID, false)
				if rerr := r.rollback.Rollback(r.adapter, actx); rerr != nil {
					return nil, r.abortByRollbackFailure(round, rerr)
				}
				return nil, fmt.Errorf("candidate %s: %w", c.ID, err)
			}
			gate.endAttempt(attemptID, true)
			evals = append(evals, &optimizer.EvaluatedCandidate{Candidate: c, Evaluation: ev})
			r.emit("evaluator", "evaluation", "EVALUATING", round,
				EvaluationSummary("候选 "+shortID(c.ID), ev))
			// 资源指标不可得导致的 INFEASIBLE 必须单独说清（F-补4 第 2 条）：
			// 否则用户只会看到「候选不满足约束」，误以为是被测程序的问题。
			if msg := coverage.Observe("候选 "+shortID(c.ID)+" ", run.result, goal, ev.Classification); msg != "" {
				r.emit("evaluator", "error", "EVALUATING", round, msg)
			}
			// 候选评价完即回滚：下一个候选（以及后续源码优化）必须从干净的工程状态出发，
			// 否则后续候选是在上一个候选改过的 Cargo.toml/profile 上做实验，基线不可信。
			// 回滚失败 ⇒ 后面全是脏数据，直接中止（理由见 abortByRollbackFailure）。
			//
			// 资格限定只挂在**继续跑下去**的那条路径上（与 Engine.Run 一致）：
			// 中止时 Run 返回 (nil, err)，挂上去的限定没有消费者，
			// 资格事件还会与「已中止优化」重复说同一件事。
			if rerr := r.rollback.Rollback(r.adapter, actx); rerr != nil {
				return nil, r.abortByRollbackFailure(round, rerr)
			}
			r.attachRollbackQualification(round, evals[len(evals)-1])
			r.attachDependencyQualification(round, evals[len(evals)-1], baseQuals, curGate)
		}

		// 本轮结束：落库检查点（未注入 CheckpointStore 时 no-op，保存失败只记日志）。
		//
		// memo.Keys() 返回四元组键列表，转成 map 以保持检查点格式不变
		// （老检查点里的键是 configKey，新键是 quad key —— 两者不冲突，
		//  因为续跑时若四元组变化，旧键自然不命中，宁可重测）。
		testedSnapshot := make(map[string]bool, len(memo.Keys()))
		for _, k := range memo.Keys() {
			testedSnapshot[k] = true
		}
		r.saveCheckpoint(goal, round, evals, testedSnapshot, baseline, baselineStats, baselineConfig)

		// ★ 本轮非空候选集合被**全部**阻断 ⇒ 立即中止，不许继续烧后续轮次、
		// 也不许产出「成功状的空报告」（P1-3 §4.3.1）。
		//
		// 判据用「进过门禁的候选数」—— 本格的语义是**可重试的环境问题**，
		// 文案比下面那格（N45-c）更具体，所以要它先赢。
		if depBlockedThisRound > 0 && depBlockedThisRound == depGatedThisRound {
			return nil, fmt.Errorf(
				"第 %d 轮的 %d 个候选全部因外部依赖不可用被跳过（可重试）：%s；"+
					"后续轮次不再执行，本次未产出任何测量结果，不生成报告",
				round, depBlockedThisRound, depBlockedReason)
		}
	}

	// ★ 一个候选都没产出测量结果 ⇒ 中止（N45-c，与 optimizer.Engine **同一判据、同一 helper**）。
	//
	// # 位置与引擎侧不同，这是刻意的
	//
	// agent 是**多轮**的：某一轮全灭不代表任务无望（下一轮模型可能提出能 apply 的候选），
	// 所以「什么都没测成」是**任务级**判据，只能放在轮循环之后。
	// 而轮内的 `depBlockedThisRound == depGatedThisRound` 是**优化**（环境不会自己好，
	// 别烧后续轮次），语义不同，**保留不动**。
	//
	// # 判据按结果不按机制
	//
	// 与引擎侧同理：机制判据会让相同终局得到相反处置。唯一必须守的旧约束是
	// **中止文案不得声称是依赖问题** —— 由 `NoMeasurementError` 按码自身的判据生成。
	//
	// # 计数用「实际进入过测量的候选数」
	//
	// 不能用 `goal.MaxExperiments`（那是预算）：实测过它会报出「全部 2 个候选」而实际只试了 1 个。
	// 本格存在的意义就是「说清到底发生了什么」，数字错了等于没说清。
	//
	// # 支 B（有候选但一条 skip 都没记）在本路径上**可达**
	//
	// `memo.IsTested(cfg) { continue }` 命中去重时不写 skip 记录 —— 那是**合法的不测**
	// （这批提案都测过了），不是失败原因。`NoMeasurementError` 单独有一支文案说清它，
	// 并进「有跳过记录」那一支会让用户去查环境。
	if len(evals) == 0 {
		return nil, optimizer.NoMeasurementError(len(evals)+len(skips), skips)
	}

	// 任务级覆盖率告警（F-补4 第 3 条）：超过一半候选都因资源指标不可得被淘汰，
	// 说明这批约束在当前环境下不成立，用户最需要的是「别信这批约束」的明确信号。
	if msg := coverage.Alert(); msg != "" {
		r.emit("system", "error", "EVALUATING", 0, msg)
	}

	// 5.5 Source 优化（L3：adapter 支持源码优化且 optimizer_source 已配置时）。
	// 源码候选与参数候选必须用同一份带阈值的目标：否则「源码改动」这条路径会退回
	// 平台缺省门槛，而报告里两条路径的 REGRESSION 看起来同样权威 —— 静默降级。
	var sourceErr error
	if _, supported := r.adapter.(adapter.SourceOptimizationAdapter); supported && r.clientFor(llm.RoleOptimizerSource) != nil {
		sourceID := adapter.AdmissionCandidateID(actx.ProgramID)
		req := adapter.BranchRequest(r.contract, adapter.ChangeSource, "F5", sourceID)
		if denied := r.admit("G1-source-branch", req); denied != nil {
			skips = append(skips, optimizer.AdmissionSkip(denied, nil))
			sourceErr = denied
		}
		r.sourceID = sourceID
	}
	if sourceErr == nil {
		sourceErr = r.RunSourceOptimization(ctx, evalGoal, baseline, baselineStats, baselineConfig, actx, cm, &evals, mode, &skips)
	}
	r.sourceID = ""
	routeSourceOutcome(sourceErr, &skips, func(msg string) {
		r.emit("optimizer", "status", "OPTIMIZING", 0, msg)
	})

	// 6. Pareto 排序（Evaluator 层）。
	//
	// 与 optimizer.Engine 共用 SelectFrontInputs：除了「未被证伪」，
	// 还要求「数据具备评价资格」（N32 P0-2）。两处各写一遍必然漂移，
	// 而漂移的后果是「LLM 路径按资格过滤、规则引擎路径不过滤」——
	// 同一份数据在两条路径上得出不同结论且没有任何报错。
	valid := optimizer.SelectFrontInputs(evals)
	front := optimizer.ParetoFront(valid, goal.Minimize)
	if m := r.rankingMetric(); m != "" {
		// candidate_ranking 策略：Pareto 前沿内按指定指标升序（回灌生效）。
		sort.SliceStable(front, func(i, j int) bool {
			return front[i].Evaluation.Metrics[m] < front[j].Evaluation.Metrics[m]
		})
		r.emit("evaluator", "status", "EVALUATING", 0, fmt.Sprintf("已加载 ACTIVE candidate_ranking 策略：按 %s 排序", m))
	}
	for _, f := range front {
		f.Evaluation.Classification = optimizer.ClassParetoOptimal
	}

	// PracticalEffects 从**评价用的那份 goal**（evalGoal）解算：报告里的 Goal 是用户
	// 原样提交的那份（用户端未开放阈值声明，见 optimizer.Goal.PracticalEffects），
	// 只有 evalGoal 知道这次判定实际按什么门槛判的（含回落的平台缺省）。
	report := optimizer.BuildReport(goal, baseline, evals, front)
	report.ExperimentID = r.spec.ExperimentID
	report.PriorContext = r.priorContext
	report.PracticalEffects = evalGoal.EffectivePracticalEffects()
	// 跳过记录的唯一写入口（N45）：明细/计数/总数一次落定。
	// 与 report.PracticalEffects 同一做法 —— BuildReport 签名保持不变。
	optimizer.AttachSkips(report, skips)
	// 收口事件：一句话回答「预算的几个候选分别去哪了」。
	// 未归因计数恒在（即使是 0），否则「没有任何未归因」与「忘了统计」不可区分。
	r.emit("evaluator", "status", "EVALUATING", 0, optimizer.SkipSummaryLine(report))
	return report, nil
}

// runExperiment 执行一次实验（D04 §16.3）。
//
// 若配置了 Worker 调度，则经「故障检测 → 领取租约 → 执行 → 归还租约」生命周期；
// 否则直接经 benchmark 引擎执行（单机兜底，保持向后兼容）。
func (r *Runner) runExperiment(actx *adapter.Context, jobID string) (*benchmark.BenchmarkResult, error) {
	if r.workerMgr == nil || r.workerID == "" {
		return r.bench.RunBenchmark(r.adapter, actx, r.workload, r.spec)
	}
	if off := r.workerMgr.DetectFailures(); containsStr(off, r.workerID) {
		return nil, fmt.Errorf("worker %s 离线", r.workerID)
	}
	// 资源需求与 runCandidate 用同一个来源（worker.DefaultRunRequirements）：
	// 进程内路径与分布式路径对「一个候选评价要多少资源」必须给出同一个答案，
	// 否则同一次实验在两条路径上消耗的配额不同，而账面上看不出来。
	lease, err := r.workerMgr.Assign(r.workerID, jobID, worker.DefaultRunRequirements())
	if err != nil {
		return nil, fmt.Errorf("worker 调度失败: %w", err)
	}
	defer r.workerMgr.ReleaseLease(lease.LeaseID)
	return r.bench.RunBenchmark(r.adapter, actx, r.workload, r.spec)
}

// runCandidate 执行一次候选评价：有在线远端 worker 走分布式分发，否则回退进程内。
//
// 回退判断点（设计 §回退路径）：dispatcher==nil || !HasOnlineWorker() → runExperiment
// （进程内 bench，仍经 workerMgr 记账）。DispatchAndWait error 直接返回，由调用方
// emit 后 continue 跳过该候选（与现有 berr!=nil 分支同语义）。
func (r *Runner) runCandidate(actx *adapter.Context, jobID string) (*benchmark.BenchmarkResult, error) {
	if r.dispatcher == nil {
		return r.runExperiment(actx, jobID)
	}
	spec := r.candidateJobSpec(actx)
	// 只有存在「能力 + 资源都匹配」的在线远端 worker 才走分布式，否则回退进程内，
	// 避免能力不匹配时入队后无人认领（P1-1）。
	if !r.dispatcher.CanDispatch(spec.Requirements) {
		return r.runExperiment(actx, jobID)
	}
	res, err := r.dispatcher.DispatchAndWait(context.Background(), spec)
	if err != nil {
		return nil, fmt.Errorf("分布式执行失败: %w", err)
	}
	return res, nil
}

func (r *Runner) configForm(actx *adapter.Context, mode benchmark.EvalMode) string {
	if mode != benchmark.EvalModeServe && r.dispatcher != nil && r.dispatcher.CanDispatch(r.candidateJobSpec(actx).Requirements.ForCandidateChange().ForVerification(r.contract)) {
		return "F2"
	}
	return "F4"
}

// candidateJobSpec 组装候选评价的 JobSpec（agent 侧的**唯一**构造入口）。
//
// # 为什么不再自己拼（N27）
//
// 这里原本是第三份 JobSpec 构造拷贝：NewJobSpec + 「Describe() 覆盖
// AdapterID/Version + canonicalCaps 整体替换 Capabilities」。它与 controlplane 的
// 权威实现（worker.ResolveAdapterIdentity）语义并不相同（替换 vs 追加），只因为
// 本 Runner 传入的 Requirements 恰好没有初始 Capabilities 才看起来等价 ——
// 那种「恰好等价」是静默分叉的温床。
//
// worker 负责解析适配器身份与默认资源需求，本入口绑定 G2 已冻结的候选及其准入证据。
//
// 轮数用 r.bench.Rounds()（nil-safe，缺省 3），不是 r.rounds ——
// 后者是**优化迭代轮数**，与单次压测的采样轮数是不同的东西（见 SetRounds）。
func (r *Runner) candidateJobSpec(actx *adapter.Context) worker.JobSpec {
	jobCtx, candidate := worker.SplitJobCandidate(actx)
	spec := worker.NewJobSpecWithAdapter(
		jobCtx, r.spec, r.workload, r.bench.Rounds(), worker.DefaultRunRequirements(), r.adapter)
	if candidate != nil {
		spec.BindCandidateExecution(candidate, worker.JobAdmission{
			FrozenContract: candidate.Request.Contract,
			AdmissionFacts: candidate.Request.Facts,
			PayloadBinding: candidate.Request.Binding,
		})
	}
	return spec
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

// runBaseline 采集基线指标。
func (r *Runner) runBaseline(actx *adapter.Context) (map[string]float64, error) {
	means, _, err := r.runBaselineWithStats(actx)
	return means, err
}

// runBaselineWithStats 采集基线指标，并同时返回**每指标的采样分布**。
//
// 分布是统计显著判定（D02 §9.4）的输入；只保留均值会让候选的退化判定退化成
// 「基线样本不足 → 一律 PROMISING」（见 optimizer.EvaluateWithBaselineStats）。
func (r *Runner) runBaselineWithStats(actx *adapter.Context) (map[string]float64, map[string]benchmark.MetricStats, error) {
	res, err := r.runExperiment(actx, "baseline")
	if err != nil {
		return nil, nil, fmt.Errorf("基线采集失败: %w", err)
	}
	if !res.Correctness.Passed {
		if reason := strings.TrimSpace(res.Correctness.Reason); reason != "" {
			return nil, nil, fmt.Errorf("基线正确性校验失败: %s", reason)
		}
		return nil, nil, fmt.Errorf("基线正确性校验失败")
	}
	out := make(map[string]float64, len(res.Metrics))
	for name, stats := range res.Metrics {
		out[name] = stats.Mean
	}
	return out, optimizer.ExtractMetricStats(res), nil
}

// ---- 结构化 Agent 输出（对齐 D02 §5.2 各角色输出契约）----

type planStage struct {
	Name     string `json:"name"`
	Agent    string `json:"agent"`
	Priority int    `json:"priority"`
}

type finding struct {
	FindingID   string  `json:"finding_id"`
	Type        string  `json:"type"`
	Metric      string  `json:"metric"`
	Observation string  `json:"observation"`
	Evidence    string  `json:"evidence"`
	Confidence  float64 `json:"confidence"`
}

type hypothesis struct {
	Hypothesis   string `json:"hypothesis"`
	Reasoning    string `json:"reasoning"`
	Confidence   string `json:"confidence"`
	Expected     string `json:"expected"`
	Risk         string `json:"risk"`
	Verification string `json:"verification"`
}

// parameterProposalDraft is untrusted model output. G2 derives the execution
// envelope from platform inputs after normalizing the proposed parameter writes.
type parameterProposalDraft struct {
	TargetContractID string                 `json:"target_contract_id,omitempty"`
	Config           map[string]interface{} `json:"config"`
	Rationale        string                 `json:"rationale"`
	ExpectedImpact   string                 `json:"expected_impact"`
	Risk             string                 `json:"risk"`
	Verification     string                 `json:"verification"`
}

type findingsResult struct {
	Findings []finding `json:"findings"`
}

type hypothesesResult struct {
	Hypotheses []hypothesis `json:"hypotheses"`
}

type proposalsResult struct {
	Candidates []parameterProposalDraft `json:"candidates"`
	batch      *proposalBatch
}

// positions carries the original one-based response positions through empty-config filtering.
// The batch ID distinguishes responses even when a task resumes the same round.
type proposalBatch struct {
	id        string
	source    string
	round     int
	observer  optimizer.Observer
	positions []int
}

func (b *proposalBatch) record(stage string, position int) {
	if b == nil || b.observer == nil {
		return
	}
	id := fmt.Sprintf("%s/%s/%d", b.id, b.source, position)
	b.observer(optimizer.Event{
		Role: "optimizer", Type: "status", Round: b.round,
		Message:    fmt.Sprintf("%s：跳过 1 个候选（%s）", stage, id),
		Visibility: &optimizer.CandidateVisibility{CandidateID: id, Stage: stage, Count: 1},
	})
}

func (b *proposalBatch) recordTruncated(keep int) {
	for _, position := range b.positions[keep:] {
		b.record("TRUNCATED", position)
	}
}

type sourcePatchProposal struct {
	TargetContractID string `json:"target_contract_id,omitempty"`
	Function         string `json:"function"`
	Code             string `json:"code"`
	Rationale        string `json:"rationale"`
	ExpectedImpact   string `json:"expected_impact"`
}

// jsonOnlyInstruction 是「直连模型」路径的格式约束。
//
// 它**不能**出现在 agent 任务的 prompt 里：agent 的输出方式是「写文件」，要求它
// 「不要输出其它文字」会让它以为连诊断过程都不能打印，反而更容易不写文件。
const jsonOnlyInstruction = `只输出一个 JSON 对象，不要输出其它文字。格式：`

// 三个环节的 JSON 结构（schema）单独抽出来：直连模型路径拼进 system prompt，
// agent 路径拼进 task prompt。两边**共用同一份 schema** —— 否则一旦有人只改一边，
// 两条路径产出的东西就对不上；而回退路径平时不跑，这种错会藏很久。
const analystJSONShape = `{"findings":[{"finding_id":"finding-001","type":"cpu_hotspot|memory_high|latency_high|throughput_low","metric":"指标名","observation":"观察事实","evidence":"证据（基线数值）","confidence":0.0~1.0}]}`

const hypothesisJSONShape = `{"hypotheses":[{"hypothesis":"...","reasoning":"...","confidence":"high|medium|low","expected":"预期影响","risk":"潜在风险","verification":"验证方法"}]}`

const optimizerJSONShape = `{"candidates":[{"config":{参数名:值},"rationale":"原因","expected_impact":"预期影响","risk":"风险","verification":"验证方法"}]}`

const analystRole = `你是 RSI 平台的 Analyst Agent，负责分析性能瓶颈。基于给定基线指标与可调参数，定位最可能影响优化目标的瓶颈。`

const analystSystem = analystRole + "\n" + jsonOnlyInstruction + "\n" + analystJSONShape

const hypothesisRole = `你是 RSI 平台的 Hypothesis Agent，负责把性能瓶颈转化为可验证的优化假设。不要臆造证据，预期收益只能作为搜索优先级参考。`

const hypothesisSystem = hypothesisRole + "\n" + jsonOnlyInstruction + "\n" + hypothesisJSONShape

const optimizerRole = `你是 RSI 平台的 Optimizer Agent，负责生成参数候选配置。必须说明修改原因、预期影响、风险与验证方法；不得把候选直接视为有效优化。`

const optimizerConfigRule = `config 只能使用给定参数名，值必须是合法类型且在范围内。`

// optimizerPartialGuidance 把「调哪些参数」的决定权交还模型。
//
// 平台只提供参数语义（见 formatSpace），不定义收敛策略、不给梯度 —— 那是模型在归因
// 阶段该自己判断的事。这段指令同时对回退路径与 agent 路径生效。
const optimizerPartialGuidance = `关于「调哪些参数」：
- 你**可以只为其中一部分参数指定取值**；未指定的参数保持程序当前值（即列表里的默认值）。
- 不要为了填满而给参数随便取值。只调你有依据认为会影响目标的参数，其余留空。
- 每个参数都附带了说明、默认值、风险等级与可变性，请据此判断它是否值得调整、以及调到什么量级。
- 判断依据请写进 rationale：为什么选这个参数、为什么是这个值（引用证据或参数说明），
  以及为什么其它参数不需要动。平台只用 rationale 做归档，不会据此限制你。`

const optimizerSystem = optimizerRole + "\n" + jsonOnlyInstruction + "\n" + optimizerJSONShape +
	"\n" + optimizerConfigRule + "\n\n" + optimizerPartialGuidance

const sourceOptimizerSystem = `你是 RSI 平台的 Optimizer Agent（源码优化）。基于当前源码与性能基线，生成一个函数级的源码优化 Patch。
只输出一个 JSON 对象，不要输出其它文字。格式：
{"function":"函数名","code":"完整的新函数定义（Go 代码，含 func 关键字与大括号）","rationale":"优化原因","expected_impact":"预期影响"}
code 必须是完整、可编译的 Go 函数，保持函数签名与语义不变（结果必须与优化前一致），不得引入并发 bug。`

// planStages 制定优化计划（D02 §5.2.1，MVP 阶段序列）。
func planStages(goal *optimizer.Goal) []planStage {
	stages := []planStage{
		{Name: "baseline_analysis", Agent: "analyst", Priority: 1},
		{Name: "hypothesis_formation", Agent: "hypothesis", Priority: 2},
		{Name: "parameter_optimization", Agent: "optimizer", Priority: 3},
		{Name: "experiment_evaluation", Agent: "evaluator", Priority: 4},
	}
	_ = goal
	return stages
}

func stageNames(stages []planStage) []string {
	out := make([]string, 0, len(stages))
	for _, s := range stages {
		out = append(out, s.Name)
	}
	return out
}

// analyze 让 Analyst 定位瓶颈（D02 §5.2.2）。
//
// 执行载体优先 agent：agent 在程序目录里能自己读源码、跑命令、看运行表现，结论才可能
// 落在事实上。agent 未产出可用结论时回退到直连模型，并 emit 事件说明原因（不能静默）。
func (r *Runner) analyze(ctx context.Context, actx *adapter.Context, goal *optimizer.Goal, baseline map[string]float64, space *optimizer.SearchSpace) ([]finding, error) {
	user := fmt.Sprintf("优化目标：最小化 %s。\n基线指标：%s\n可调参数：%s\n请定位 2~4 个与目标最相关的瓶颈。",
		strings.Join(goal.Minimize, "、"), formatMetrics(baseline), formatSpace(space))

	workDir := workDirForAgent(actx)
	var out findingsResult
	agentErr := r.tryAgentStage(ctx, workDir, agentStage{
		Name: "analyst", Role: analystRole, Shape: analystJSONShape, Context: user,
	}, &out, func() error {
		if len(out.Findings) == 0 {
			return fmt.Errorf("agent 输出的 findings 为空")
		}
		return nil
	})
	r.emitAgentOutcome("analyst", "ANALYZING", "瓶颈分析", "analyst", agentErr)
	if agentErr == nil {
		return out.Findings, nil
	}

	c := r.clientFor(llm.RoleAnalyst)
	if c == nil {
		return nil, fmt.Errorf("analyst 角色未配置模型（且 agent 不可用：%v）", agentErr)
	}
	out = findingsResult{}
	r.Admission.Model.Add(1)
	if err := c.CompleteJSON(ctx, analystSystem, user, &out); err != nil {
		return nil, err
	}
	return out.Findings, nil
}

// hypothesize 把瓶颈发现转化为可验证假设（D02 §5.2.3）。
//
// 与 analyze 同构：优先 agent（它能自己去核实 findings 里提到的现象），失败回退直连模型。
//
// 数量上下限来自 GenerationLimits（此前 2~4 是写死在提示词里的字符串，事后只有
// 「不能为空」一条校验，模型给 1 条完全合法）。低于下限的处理见 enforceHypothesisCount。
func (r *Runner) hypothesize(ctx context.Context, actx *adapter.Context, goal *optimizer.Goal, space *optimizer.SearchSpace, findings []finding) ([]hypothesis, error) {
	lim := r.generationLimits()
	user := r.hypothesisRequest(goal, space, findings, lim, 0)

	workDir := workDirForAgent(actx)
	var out hypothesesResult
	agentErr := r.tryAgentStage(ctx, workDir, agentStage{
		Name: "hypothesis", Role: hypothesisRole, Shape: hypothesisJSONShape, Context: user,
	}, &out, func() error {
		if len(out.Hypotheses) == 0 {
			return fmt.Errorf("agent 输出的 hypotheses 为空")
		}
		return nil
	})
	r.emitAgentOutcome("hypothesis", "ANALYZING", "优化假设", "hypothesis", agentErr)

	var got []hypothesis
	vehicle := "agent 本地诊断"
	if agentErr == nil {
		got = out.Hypotheses
	} else {
		c := r.clientFor(llm.RoleHypothesis)
		if c == nil {
			return nil, fmt.Errorf("hypothesis 角色未配置模型（且 agent 不可用：%v）", agentErr)
		}
		out = hypothesesResult{}
		r.Admission.Model.Add(1)
		if err := c.CompleteJSON(ctx, hypothesisSystem, user, &out); err != nil {
			return nil, err
		}
		got = out.Hypotheses
		vehicle = "模型直连"
	}
	return r.enforceHypothesisCount(ctx, goal, space, findings, got, vehicle, lim), nil
}

// hypothesisRequest 组装假设环节的上下文（提示词）。
//
// 数量要求从配置读，不再写死：此前是 `请提出 2~4 条可验证的优化假设` 硬编码在字符串里，
// 用户既配不出别的区间，也改不动这两个数。lastCount > 0 表示这是**重试**，要把「上次给了
// 几条、为什么不行」说清楚 —— 只说「再给一次」，模型很可能还是给同样数量。
//
// 参数清单也必须给到假设阶段：findings 里会提到参数名，但只有清单能告诉模型该参数的
// 默认值与合法范围。缺了它，假设里的「调到 32~64」这类数字只能靠猜。
func (r *Runner) hypothesisRequest(goal *optimizer.Goal, space *optimizer.SearchSpace, findings []finding, lim optimizer.GenerationLimits, lastCount int) string {
	var ask string
	if lim.HypothesesMin == lim.HypothesesMax {
		ask = fmt.Sprintf("请提出恰好 %d 条可验证的优化假设。", lim.HypothesesMin)
	} else {
		ask = fmt.Sprintf("请提出 %d~%d 条可验证的优化假设（少于 %d 条视为未完成）。",
			lim.HypothesesMin, lim.HypothesesMax, lim.HypothesesMin)
	}
	if lastCount > 0 {
		ask += fmt.Sprintf("上一次你只给出了 %d 条，低于下限 %d 条 —— 这次必须给出不少于 %d 条，且每条各自独立、可验证（不要用同一条假设换句话重复凑数）。",
			lastCount, lim.HypothesesMin, lim.HypothesesMin)
	}
	return fmt.Sprintf("优化目标：最小化 %s。\n瓶颈发现：%s\n可调参数：%s\n%s",
		strings.Join(goal.Minimize, "、"), formatFindings(findings), formatSpace(space), ask)
}

// enforceHypothesisCount 事后校验假设数量：超上限截断、少于下限按「模型偷懒」处理。
//
// # 处理策略：重试一次，绝不补足，仍不足则明确告知并继续
//
//  1. **不补足**：假设是「模型对瓶颈的解释」。平台自己拼一条出来就是编造分析结论，
//     违反 D02「不要臆造证据」。候选可以补（规则采样是确定性的、可复现、可解释的），
//     假设不能补 —— 这两者的差别不是程度差别，而是「有没有事实来源」的差别。
//  2. **重试一次**：这是唯一既能逼模型多给几条、又不编造结论的手段。只重试一次是因为
//     每次重试都是一次完整调用；一个只肯给 1 条的模型第二次大概率还是 1 条，
//     无限重试会把任务卡死在第一步（而这一步还没有任何实验结果可以依据）。
//  3. **仍不足不阻断**：假设会在后续实验里被证伪/证实，条数少只影响候选生成的上下文宽度。
//     为此让整个任务失败，用户连「这条假设对不对」都验证不了 —— 代价远大于收益。
//
// 三种结果都必须 emit：达不到用户配的下限而什么都不说，等于配置是装饰。
func (r *Runner) enforceHypothesisCount(ctx context.Context, goal *optimizer.Goal, space *optimizer.SearchSpace, findings []finding, got []hypothesis, vehicle string, lim optimizer.GenerationLimits) []hypothesis {
	got = r.truncateHypotheses(got, vehicle, lim)
	if len(got) >= lim.HypothesesMin {
		return got
	}

	r.emit("hypothesis", "error", "ANALYZING", 0, fmt.Sprintf(
		"模型偷懒：%s 只给出 %d 条假设，低于配置下限 %d 条。平台不会代模型编造假设，改为用模型直连再要一次（只重试一次）",
		vehicle, len(got), lim.HypothesesMin))

	c := r.clientFor(llm.RoleHypothesis)
	if c == nil {
		r.emit("hypothesis", "error", "ANALYZING", 0, fmt.Sprintf(
			"无法重试：hypothesis 角色未配置模型。按实际 %d 条假设继续（下限 %d 条未达成）", len(got), lim.HypothesesMin))
		return got
	}

	var retry hypothesesResult
	retryUser := r.hypothesisRequest(goal, space, findings, lim, len(got))
	r.Admission.Model.Add(1)
	if err := c.CompleteJSON(ctx, hypothesisSystem, retryUser, &retry); err != nil {
		r.emit("hypothesis", "error", "ANALYZING", 0, fmt.Sprintf(
			"重试失败（%v）。按实际 %d 条假设继续（下限 %d 条未达成）", err, len(got), lim.HypothesesMin))
		return got
	}

	// 只在新结果**更多**时替换：条数一样时保留第一次的结果 —— agent 那次是带着本地诊断
	// 得出的，信息量不低于重试的这一次。
	if candidate := r.truncateHypotheses(retry.Hypotheses, "模型直连（重试）", lim); len(candidate) > len(got) {
		got = candidate
	}
	if len(got) < lim.HypothesesMin {
		r.emit("hypothesis", "error", "ANALYZING", 0, fmt.Sprintf(
			"重试后仍只有 %d 条假设（下限 %d 条）：按实际条数继续，任务不中断。不足的部分不会被平台编造，是否正确由后续实验负责证伪",
			len(got), lim.HypothesesMin))
		return got
	}
	r.emit("hypothesis", "status", "ANALYZING", 0, fmt.Sprintf(
		"重试后拿到 %d 条假设（下限 %d 条已满足）", len(got), lim.HypothesesMin))
	return got
}

// truncateHypotheses 按上限截断假设，并在真的截断时说明（用户配的 4 条上限必须可见）。
func (r *Runner) truncateHypotheses(got []hypothesis, vehicle string, lim optimizer.GenerationLimits) []hypothesis {
	if len(got) <= lim.HypothesesMax {
		return got
	}
	r.emit("hypothesis", "status", "ANALYZING", 0, fmt.Sprintf(
		"%s给出 %d 条假设，超过配置上限 %d 条：保留前 %d 条，其余 %d 条不进入候选生成的上下文",
		vehicle, len(got), lim.HypothesesMax, lim.HypothesesMax, len(got)-lim.HypothesesMax))
	return got[:lim.HypothesesMax]
}

// propose 生成参数候选配置（D02 §5.2.4）。
//
// 优先 agent：它能在程序目录里自己核实「这个参数在当前环境里到底是干什么的」，
// 而不是只从平台给的文字里推断。失败回退直连模型。
//
// n 是本轮**应测候选数**（上游已按预算与 GenerationLimits 夹好），round 只用于事件归属。
// 返回的切片可能被 enforceCandidateCount 调整过（补足下限 / 截断超量），调用方直接执行即可。
func (r *Runner) propose(ctx context.Context, actx *adapter.Context, goal *optimizer.Goal, baseline map[string]float64, space *optimizer.SearchSpace, hyps []hypothesis, evals []*optimizer.EvaluatedCandidate, n, round int) ([]map[string]interface{}, error) {
	lim := r.generationLimits()
	// 提示词里把要求说清（含下限），但不说明"达不到会被补足"：那等于告诉模型
	// 它可以少给、平台会替它补 —— 正是要防的那种偷懒。
	user := fmt.Sprintf("优化目标：最小化 %s。\n基线指标：%s\n可调参数：%s\n优化假设：%s\n历史实验结果：%s\n请提出 %d 个新的候选配置（少于 %d 个视为未完成）。",
		strings.Join(goal.Minimize, "、"), formatMetrics(baseline), formatSpace(space), formatHypotheses(hyps), formatEvals(evals), n, lim.CandidateFloor(n))
	if r.knowledge != nil {
		priors := r.knowledge.VerifiedPriors(r.priorContext)
		if len(priors) > 0 {
			data, err := json.Marshal(priors)
			if err != nil {
				return nil, fmt.Errorf("encode experiment priors: %w", err)
			}
			user += "\n适用于当前程序的历史实验证据（用于提出待验证候选）：\n" + string(data)
		}
	}
	target, err := r.contract.VerificationFor(adapter.LevelL1)
	if err != nil {
		return nil, err
	}
	user += contractReferencePrompt(target)
	validate := func(out proposalsResult) error {
		for _, draft := range out.Candidates {
			if err := checkProposalReference(target, draft.TargetContractID); err != nil {
				return err
			}
		}
		return nil
	}
	workDir := workDirForAgent(actx)

	batch := proposalBatch{id: adapter.AdmissionCandidateID(actx.ProgramID), source: "agent", round: round, observer: r.observer}
	out := proposalsResult{batch: &batch}
	var cfgs []map[string]interface{}
	agentErr := r.tryAgentStage(ctx, workDir, agentStage{
		Name: "optimizer", Role: optimizerRole, Shape: optimizerJSONShape,
		Guidance: optimizerConfigRule + "\n\n" + optimizerPartialGuidance,
		Context:  user,
	}, &out, func() error {
		if err := validate(out); err != nil {
			return err
		}
		cfgs = nonEmptyConfigs(out)
		if len(cfgs) == 0 {
			return fmt.Errorf("agent 输出的 candidates 里没有有效 config")
		}
		return nil
	})
	r.emitAgentOutcome("optimizer", "OPTIMIZING", "参数候选生成", "optimizer", agentErr)

	vehicle := "agent 本地诊断"
	if agentErr != nil {
		cl := r.clientFor(llm.RoleOptimizerParam)
		if cl == nil {
			return nil, fmt.Errorf("optimizer_param 角色未配置模型（且 agent 不可用：%v）", agentErr)
		}
		batch.source = "model"
		out = proposalsResult{batch: &batch}
		r.Admission.Model.Add(1)
		if err := cl.CompleteJSON(ctx, r.optimizerPrompt(), user, &out); err != nil {
			return nil, err
		}
		if err := validate(out); err != nil {
			return nil, err
		}
		cfgs = nonEmptyConfigs(out)
		vehicle = "模型直连"
	}
	return r.enforceCandidateCount(space, cfgs, n, round, vehicle, lim, evals, &batch), nil
}

// enforceCandidateCount 事后校验本轮候选数量：超量截断、少于下限补足，并 emit 处理过程。
//
// # 为什么「补足」而不是「重试」或「只告警」（这是本次的关键判断）
//
//   - 只告警解决不了问题：用户配了下限，就是要这一轮真的测够几个候选。告警完仍然只测
//     1 个，界面上「预算 40」与实际 8 次实验的差距照旧无解 —— 而这正是客户反馈的原话
//     「避免模型偷懒」。
//   - 重试最贵且最不可靠：候选生成这一环在 agent 路径上是一次完整的本地诊断（读源码、
//     跑命令，几十秒到几分钟），一个只肯给 1 个候选的模型再问一遍大概率还是 1 个。
//     假设那边选择重试，是因为假设**不能**由平台补（那是编造分析结论）；候选没有这个问题。
//   - 补足用的是平台已有的确定性机制：规则采样本来就是「模型不可用时的兜底通道」，
//     此刻正是模型产出不足，语义完全一致。补出来的候选与模型候选**走完全相同的
//     apply → benchmark → rollback → 评价流程**，不会被直接采纳；从哪来、补了几个，
//     都写在事件里（静默降级是明令禁止的）。
//
// 上限截断同样必要：循环内不再检查剩余预算，模型一次返回 50 个候选就会把本轮预算顶穿，
// 让「最多跑 N 次实验」这条承诺失效。
func (r *Runner) enforceCandidateCount(space *optimizer.SearchSpace, cfgs []map[string]interface{}, n, round int, vehicle string, lim optimizer.GenerationLimits, evals []*optimizer.EvaluatedCandidate, batch *proposalBatch) []map[string]interface{} {
	if n < 1 { // 防御：n 由上游保证 >=1，这里只是不让截断变成全丢
		n = 1
	}
	if len(cfgs) > n {
		r.emit("optimizer", "status", "OPTIMIZING", round, fmt.Sprintf(
			"候选数超过本轮应测数：%s 返回 %d 个，本轮按预算只测 %d 个，已截断（多出的 %d 个不进入实验，避免顶穿实验预算）",
			vehicle, len(cfgs), n, len(cfgs)-n))
		cfgs = cfgs[:n]
		batch.recordTruncated(n)
	}

	floor := lim.CandidateFloor(n)
	if len(cfgs) < floor {
		given := len(cfgs)
		if given == 0 {
			// An empty model response previously fell back to a full round of rule sampling.
			cfgs = r.ruleFallback(space, n)
		} else {
			cfgs = r.fillCandidates(space, cfgs, floor, evals)
		}
		r.emit("optimizer", "error", "OPTIMIZING", round, fmt.Sprintf(
			"模型偷懒：%s 只给出 %d 个候选，低于本轮下限 %d 个；已用规则采样（%s）补足到 %d 个 —— 补足的候选与模型候选走同样的实验与评价，不会被直接采纳",
			vehicle, given, floor, r.effectiveSearchAlgorithm(), len(cfgs)))
		if len(cfgs) < floor {
			r.emit("optimizer", "error", "OPTIMIZING", round, fmt.Sprintf(
				"规则采样只能补到 %d 个候选（其余采样点与已测/已有配置重复），仍低于下限 %d 个：本轮实验数会少于预期",
				len(cfgs), floor))
		}
	}
	return cfgs
}

// fillCandidates 用规则采样把候选补到 floor 个，跳过与「已测配置 / 本轮已有候选」重复的点。
//
// 为什么要去重：小参数空间里网格点很容易与已测配置重合，补进来的重复点会在 Run 里被
// `tested` 直接跳过 —— 结果就是「补了但没测」，仍然达不到下限，只是多了一条看着成功的日志。
func (r *Runner) fillCandidates(space *optimizer.SearchSpace, cfgs []map[string]interface{}, floor int, evals []*optimizer.EvaluatedCandidate) []map[string]interface{} {
	need := floor - len(cfgs)
	if need <= 0 {
		return cfgs
	}
	seen := make(map[string]bool, len(evals)+len(cfgs)+need)
	for _, ev := range evals {
		if ev == nil || ev.Candidate == nil {
			continue
		}
		seen[configKey(ev.Candidate.Config)] = true
	}
	for _, cfg := range cfgs {
		seen[configKey(normalizeConfig(cfg, space))] = true
	}
	// 多取一些再筛：网格采样在 need 很小时可能整批都被去重掉（比如空间里只有 3 个点）。
	out := cfgs
	for _, cfg := range r.ruleFallback(space, need*3+3) {
		if len(out) >= floor {
			break
		}
		key := configKey(cfg)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cfg)
	}
	return out
}

// nonEmptyConfigs 过滤掉空 config 的候选（空 config 等于「什么都不改」，不是候选）。
func nonEmptyConfigs(out proposalsResult) []map[string]interface{} {
	cfgs := make([]map[string]interface{}, 0, len(out.Candidates))
	for i, cand := range out.Candidates {
		if len(cand.Config) == 0 {
			out.batch.record("FILTERED", i+1)
			continue
		}
		cfgs = append(cfgs, cand.Config)
		if out.batch != nil {
			out.batch.positions = append(out.batch.positions, i+1)
		}
	}
	return cfgs
}

// proposeSource 让 optimizer_source 槽位的模型基于当前源码生成一个函数级优化 Patch。
//
// 上下文供给（D03 §3.3.1 + D05 函数知识模型）：有统一程序模型时，只喂「热点函数 +
// 直接调用关系 + 依赖」的精准切片，而非整文件；无模型时回退整文件。
func (r *Runner) proposeSource(ctx context.Context, goal *optimizer.Goal, baseline map[string]float64, src string, model *sourceutil.ProgramModel, hotspots []string, evals []*optimizer.EvaluatedCandidate) (*sourcePatchProposal, error) {
	cl := r.clientFor(llm.RoleOptimizerSource)
	if cl == nil {
		return nil, fmt.Errorf("optimizer_source 角色未配置模型")
	}
	contextSrc := src
	if model != nil {
		if sliced := sourceutil.SliceContext(src, *model, hotspots); strings.TrimSpace(sliced) != "" {
			contextSrc = sliced
		}
	}
	user := fmt.Sprintf("优化目标：最小化 %s。\n基线指标：%s\n热点函数：%s\n历史结果：%s\n源码上下文（热点函数 + 调用关系 + 依赖）：\n%s\n请生成一个函数级优化 Patch。",
		strings.Join(goal.Minimize, "、"), formatMetrics(baseline), strings.Join(hotspots, ", "), formatEvals(evals), contextSrc)
	target, err := r.contract.VerificationFor(adapter.LevelL2)
	if err != nil {
		return nil, err
	}
	user += contractReferencePrompt(target)
	var out sourcePatchProposal
	if err := cl.CompleteJSON(ctx, sourceOptimizerSystem, user, &out); err != nil {
		return nil, err
	}
	if err := checkProposalReference(target, out.TargetContractID); err != nil {
		return nil, err
	}
	if out.Function == "" || strings.TrimSpace(out.Code) == "" {
		return nil, fmt.Errorf("模型未返回有效 Patch")
	}
	return &out, nil
}

// RunSourceOptimization 执行 L3 源码优化（D02 §7.2「源码级优化 = LLM Hypothesis + Patch Search」）。
//
// # 为什么导出
//
// 本阶段是一条可独立驱动的完整流程（读源码 → worktree → 采集证据 → 改码 → 验证 → 评价）。
// `tests/` 侧的接线用例需要从**包外**驱动**同一条**路径；若不导出，那些用例只能各自
// 复刻一份等价流程，而「复刻的测试通过」与「生产路径通过」会变成两件事 —— 这正是
// 本仓反复禁止的「三处拷贝看起来完全等价」。
//
// ⇒ 导出的是**阶段本身**（它本来就是 Runner 的一个真实步骤），不是为测试开的洞。
//
// 流程：读源码 → 创建独立 worktree → **采集性能证据** → 委托编码 agent 自主诊断并改码
// （无 agent 时回退 optimizer_source 生成函数 Patch）→ 在 worktree 副本上构建/正确性验证/
// Benchmark → 评价。
// 所有写操作都在 worktree 副本上（D03 §6.2 Step 2「创建独立 Worktree」），原文件只读、不污染。
//
// mode 必须传进来：源码候选和参数候选必须用**同一套打分口径**。serve 模式下若源码候选
// 仍走 once 自测量，它的指标名（latency_ms / memory_bytes）与基线（latency_p99_ms 等）
// 完全对不上，evaluator 的回归判定会整段跳过 —— 一个明显变慢的源码候选会被判 VALID。
func (r *Runner) RunSourceOptimization(ctx context.Context, goal *optimizer.Goal, baseline map[string]float64, baselineStats map[string]benchmark.MetricStats, baselineConfig map[string]interface{}, actx *adapter.Context, cm *optimizer.CandidateManager, evals *[]*optimizer.EvaluatedCandidate, mode benchmark.EvalMode, skipSink ...*[]optimizer.SkipRecord) error {
	if goal == nil {
		return fmt.Errorf("optimization goal missing")
	}
	bound, bindErr := r.spec.BindExecution(actx, r.workload, goal.Object)
	if bindErr != nil {
		return bindErr
	}
	previousSpec := r.spec
	r.spec = bound
	defer func() { r.spec = previousSpec }()
	actx = bound.ExecutionContext(actx)
	if v := r.contract.Verification; v != nil {
		if err := r.contract.CheckVerification(); err != nil {
			return err
		}
		actx.Build = adapter.CloneBuildSpec(v.Build)
	}

	// recordSkip 是本路径的「跳过记录」出口（N45）。
	//
	// # 为什么是变参而不是必选参数
	//
	// 本函数有 9 处既有调用点（多为只验某一行为的单测），加必选参数会让它们全部
	// 编译失败，而那些用例并不关心跳过记录。变参让「不传 = 不记录」成为默认，
	// 生产路径（Runner.Run）显式传 &skips。
	//
	// # 为什么源码候选也要记录
	//
	// 「源码候选没测成」与「参数候选没测成」在报告上是同一件事（都属测量前跳过）：
	// 只在一边记录，用户会看到「报告少了一个候选，但跳过清单里没有它」。
	//
	// 允许差别：CandidateID 可能为空 —— 本路径的登记点在后，前移会改动 worktree
	// 清理与错误语义；用 source_patch 足以定位（见 skipConfig）。
	recordSkip := func(rec optimizer.SkipRecord) {
		if len(skipSink) == 0 || skipSink[0] == nil {
			return
		}
		*skipSink[0] = append(*skipSink[0], rec)
	}
	sa, ok := r.adapter.(adapter.SourceOptimizationAdapter)
	if !ok {
		// ★ N45-e 前置条件 ①：这是「未启用」，不是「候选被跳过」。
		// 用专用错误类型，调用方据此**不**记 SkipRecord（否则会计恒等式凭空多一条）。
		return newSourceNotEnabled("adapter 不支持源码优化")
	}
	// baselineConfig 为空表示调用方没有提供「任务原始配置」（直接调用本函数的场景）。
	// 此时把当前配置当作基线 —— 语义上等价于「没有发生过候选改写」，后续断言仍然成立。
	if baselineConfig == nil {
		baselineConfig = adapter.CloneConfiguration(actx.Configuration)
	}
	if r.clientFor(llm.RoleOptimizerSource) == nil {
		return newSourceNotEnabled("optimizer_source 未配置模型")
	}

	parse, err := sa.ParseSource(actx)
	if err != nil || parse.Status != adapter.StatusSuccess {
		return newSourceStageFailure(srcStageParse, "源码候选在「解析源码」阶段失败，未进入构建与测量", sourceStageDetail(parse, err))
	}
	src, _ := parse.Data["source"].(string)
	if strings.TrimSpace(src) == "" {
		return newSourceStageFailure(srcStageParse, "源码候选在「解析源码」阶段失败：源码为空", nil)
	}
	file, _ := parse.Data["file"].(string)
	// 提取统一程序模型（函数 + 调用关系 + 依赖），用于精准上下文供给。
	var model *sourceutil.ProgramModel
	if m, ok := parse.Data["model"].(sourceutil.ProgramModel); ok {
		model = &m
	}

	// 创建独立 worktree：后续热点定位/应用 Patch/构建/测试/Benchmark 均在副本上，原文件只读。
	r.Admission.Worktree.Add(1)
	root, cleanup, wtCtx, werr := r.CreateSourceWorktree(actx, parse.Data, file, baselineConfig)
	if werr != nil {
		// 工作树创建失败是执行面（磁盘/权限/git），不是候选的问题 —— 归环境、可重试。
		return newSourceStageFailure(srcStageWorktree, "源码候选在「创建隔离工作树」阶段失败，未进入构建与测量", werr)
	}
	defer cleanup()

	// 第 3 层（可观测）：让配置污染可见。
	//
	// 源码候选的指标要和基线比，前提是两次压测的**配置完全相同**。这个前提此前没有任何
	// 断言，只能靠人肉发现（真机上表现成「源码补丁看起来快了 20 倍」）。这里直接拦：
	// 不一致就报错并说明差在哪，而不是产出一个漂亮的假收益。
	if diffs := adapter.DiffConfiguration(baselineConfig, wtCtx.Configuration); len(diffs) > 0 {
		msg := "源码优化的压测配置与基线不一致，候选收益不可信：" + strings.Join(diffs, "；")
		r.emit("optimizer", "error", "OPTIMIZING", 0, msg)
		// 这是平台自己的接线缺口（压测口径没锁住），重试与换候选都无效 —— 要改代码。
		return newSourceStageFailure(srcStageWorktree, msg, nil)
	}
	r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf(
		"源码优化压测口径校验通过：压测配置与基线逐字段一致（%d 项）", len(baselineConfig)))

	// 采集性能证据。这里**不再是「拿一个热点函数名」**：证据包括调用树、按位置归因、
	// 在算/在等的拆分与原始样本，落盘成 agent 可以直接读的文件。
	//
	// 关键设计：绝不在这里塞入任何方向性结论。热点的选择、问题的判断全部交给 agent，
	// 平台只负责「把客观观测值放到它手边」。历史上的实现把 parallelSum 这类具体函数名
	// 硬编码进来，对别的语言/别的程序是纯粹的错误信息，同时把 agent 限制在「只改那一个
	// 函数」的框里 —— 那是在限制模型，不是在帮它。
	evidence := r.collectSourceEvidence(sa, &wtCtx, root)
	hotspots := evidence.Hotspots

	r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf(
		"进入源码优化阶段（worktree 隔离执行；%s）", evidence.describe()))

	// 编码环节：优先委托本地 coding agent 在 worktree 副本上自主改码；
	// 无 agent 时回退「直接调 DeepSeek 生成函数级 patch + 平台 ApplyPatch」。
	//
	// candidateLabel 是候选标签（写进配置与事件），不再复用「热点函数名拼接」：
	// 热点可能为空（profile 没命中业务代码），拼出来会是空串，候选名变成 "source-"。
	before, err := snapshotSource(root)
	if err != nil {
		return err
	}
	original, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		return err
	}
	candidateLabel := ""
	var agentSummary, sourceDiff string
	if r.codingAgent != nil {
		task := buildSourceTask(goal, baseline, evidence, model, file)
		// 编码前取测试文件快照：agent 能改文件，就可能把测试改松来「通过」验证。
		// 快照必须在 agent 动手**之前**取，否则改动已经被吸收进基线，比对永远相等。
		guard := newTDDGuard(root)
		r.emit("optimizer", "status", "OPTIMIZING", 0, "委托本地 coding agent 在 worktree 副本上自主优化源码…")
		summary, err := r.codingAgent.OptimizeSource(ctx, root, task)
		if err != nil {
			// 编码 agent 是执行面的一部分（模型/超时），不是候选内容有问题。
			return newSourceStageFailure(srcStageAgent, "源码候选在「编码 agent 改码」阶段失败，未进入构建", err)
		}
		r.emit("optimizer", "hypothesis", "OPTIMIZING", 0, "coding agent 完成改码："+truncate(summary, 200))
		// 平台复验之前先做防篡改校验：测试被改过就说明「通过」不可信，直接拒掉候选，
		// 不必再花时间构建与压测。
		if changed := guard.verify(); len(changed) > 0 {
			r.emit("optimizer", "error", "OPTIMIZING", 0, tddViolationError(changed).Error())
			// 测试被改松来「通过」验证 = 候选内容不可信 ⇒ 候选缺陷。
			return newSourceStageFailure(srcStageTamper, "源码候选改动了测试用例（防篡改校验未通过），候选作废", tddViolationError(changed))
		}
		if guard.tracked() == 0 {
			r.emit("optimizer", "status", "OPTIMIZING", 0,
				"该工程未发现测试用例文件，本次跳过防篡改校验（正确性以平台契约检查为准）")
		} else {
			r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf(
				"防篡改校验通过：%d 个测试用例文件在编码前后完全一致", guard.tracked()))
		}
		agentSummary = summary
		// 计算 worktree 副本 vs 原源码的 diff，随候选持久化（D03 §6.2 Step 10 归档源码 Patch）。
		if newBytes, err := os.ReadFile(filepath.Join(root, file)); err == nil {
			sourceDiff = diffSource(src, string(newBytes), file)
		}
		candidateLabel = "coding-agent"
	} else {
		// 无编码 agent 的回退路径只支持「函数级 Patch」，因此必须先有热点函数名。
		// 拿不到热点就**明确报错**，不猜：以前这里会硬编码一个具体函数名兜底，
		// 对非该程序的工程是把 agent 指向一个不存在的函数，比失败更糟。
		if len(hotspots) == 0 {
			// 这一格**故意不归因**：拿不到热点可能是程序形状（profile 没命中自身代码），
			// 也可能是平台没采到证据 —— 平台不知道是谁的事，如实留空（零值码）。
			return newSourceStageFailure(srcStageNoHotspot,
				"未定位到热点函数，无法生成函数级源码 Patch：profile 未命中目标程序自身的代码。"+
					"请确认程序能以 bench 模式正常跑完；若需要「读源码自行定位」的能力，请启用编码 agent 模式", nil)
		}
		patch, perr := r.proposeSource(ctx, goal, baseline, src, model, hotspots, *evals)
		if perr != nil {
			// 模型/提示词侧失败：执行面问题，不是候选内容。
			return newSourceStageFailure(srcStagePropose, "源码候选在「生成函数级 Patch」阶段失败，未进入构建", perr)
		}
		r.emit("optimizer", "hypothesis", "OPTIMIZING", 0, fmt.Sprintf("生成源码 Patch：%s（%s）", patch.Function, patch.Rationale))
		r.Admission.Patch.Add(1)
		if ares, aerr := sa.ApplyPatch(&wtCtx, map[string]interface{}{"function": patch.Function, "code": patch.Code}); aerr != nil || ares == nil || ares.Status != adapter.StatusSuccess {
			// 候选给的代码写不进去（函数名不存在 / 边界不匹配）⇒ 候选缺陷。
			return newSourceStageFailure(srcStageApplyPatch, "源码候选在「应用 Patch」阶段失败，未进入构建", sourceStageDetail(ares, aerr))
		}
		candidateLabel = patch.Function
	}

	sourceID := r.sourceID
	if sourceID == "" {
		sourceID = adapter.AdmissionCandidateID(actx.ProgramID)
	}
	req, err := r.sourceRequest(root, file, string(original), sourceID, before)
	if err != nil {
		return err
	}
	if denied := r.admit("G3-source-final", req); denied != nil {
		recordSkip(optimizer.AdmissionSkip(denied, map[string]interface{}{"source_patch": candidateLabel}))
		return denied
	}
	var sourceChange *adapter.CandidateChange
	if r.contract.Verification != nil {
		sourceGoal, err := goal.VerificationGoal(r.contract, req.Facts.Level)
		if err != nil {
			return err
		}
		configID, err := sourceGoal.EvaluatorConfigID()
		if err != nil {
			return err
		}
		sourceChange, err = adapter.NewCandidateChange(r.contract, req.Facts, actx.ProgramID, configID, r.adapter.Describe())
		if err != nil {
			return err
		}
	}
	buildRes, err := sa.Build(&wtCtx)
	if err != nil || buildRes.Status != adapter.StatusSuccess {
		// 候选代码编译不过 ⇒ 候选缺陷（确定性失败，重试无意义）。
		return newSourceStageFailure(srcStageBuild, "源码候选在「编译」阶段失败，未进入测量", fmt.Errorf("%s", resultError(buildRes, err)))
	}
	// 结构化构建产物（D03 §6.2 Step 4）：补依赖清单并展示制品/哈希/时长。
	br, _ := buildRes.Data["build"].(adapter.BuildResult)
	if model != nil {
		for _, d := range model.Dependencies {
			br.Dependencies = append(br.Dependencies, d.Name)
		}
	}
	r.emit("experiment", "experiment", "EXPERIMENTING", 0, formatBuildResult(br))
	if strings.TrimSpace(br.StaticCheck) != "" {
		r.emit("experiment", "experiment", "EXPERIMENTING", 0, "静态检查："+truncate(br.StaticCheck, 200))
	}
	r.emit("experiment", "experiment", "EXPERIMENTING", 0, "源码已编译（worktree 副本），运行正确性验证…")
	res, testErr := sa.RunTests(&wtCtx)
	if testErr != nil || res == nil || res.Status != adapter.StatusSuccess {
		// ★ 这一格**不是**跳过：测试失败是「测了、结论 INVALID 的前置」。
		// 保留原错误形态（调用方 emit「正确性验证失败」），**不**改成 sourceStageError，
		// 否则报告会出现「一个候选被跳过」而实际上它应当进 INVALID。
		return fmt.Errorf("正确性验证失败: %s", resultError(res, testErr))
	}

	// 源码候选评价与参数候选同口径（serve 模式走 ServeEvaluator），但不走分布式分发：
	// worktree 只存在于宿主，远端 worker 上没有它，分发过去必然「入口文件不存在」。
	// 源码候选同样过门禁（P1-3 T03）。漏了这一处，同一份报告里会出现
	// 「参数候选被剥夺资格、源码候选不被剥夺」两种口径 —— 而它们用的是同一个
	// 环境的同一份依赖事实，读者无法判断该信哪一个。
	//
	// Block ⇒ 直接返回错误：调用方把它转成「源码优化跳过: …」事件，
	// 参数候选的报告不受影响（源码候选是增量路径，不是主路径）。
	srcGate := adapter.GateDependencies(adapter.SnapshotDependencies(r.adapter), r.depPolicy)
	r.emit("experiment", "status", "EXPERIMENTING", 0,
		optimizer.DependencyGateNotice("源码候选", srcGate))
	// 源码候选的 Config：本路径登记点在后（见下方 cm.Add），因此在这里先拼一份
	// 「足以定位是哪个候选」的最小配置，用于跳过记录（N45）。
	//
	// 为什么允许 CandidateID 为空：源码候选的登记点在本函数末尾，前移会改动
	// RunSourceOptimization 的错误语义与 worktree 清理时机；而 source_patch
	// （函数名 / coding-agent）+ rationale 足以让人定位。
	skipConfig := func() map[string]interface{} {
		return map[string]interface{}{"source_patch": candidateLabel, "rationale": "源码优化候选"}
	}
	if srcGate.Block {
		// 与参数候选的门禁跳过同形：配置已生效（源码已编译通过）、测量未开始。
		recordSkip(optimizer.SkipRecord{
			Config: skipConfig(),
			Stage:  optimizer.SkipStagePrecheck,
			Cause:  optimizer.ClassifyGateSkip(srcGate),
			Reason: srcGate.Reason,
		})
		return fmt.Errorf("%s", optimizer.CandidateDependencyBlocked("源码候选", srcGate.Reason))
	}

	run := r.evaluateSourceCandidate(&wtCtx, "source-"+candidateLabel, mode)
	if run.result == nil {
		recordSkip(optimizer.SkipRecord{
			Config: skipConfig(),
			Stage:  run.stage,
			Cause:  run.cause,
			Reason: run.skipReason,
		})
		return fmt.Errorf("源码候选未计入打分：%s", run.skipReason)
	}
	r.emitNotes(0, "源码候选", run.notes)

	cfg := map[string]interface{}{"source_patch": candidateLabel, "rationale": "源码优化候选"}
	if sourceDiff != "" {
		cfg["source_diff"] = sourceDiff
	}
	if agentSummary != "" {
		cfg["summary"] = agentSummary
	}
	evaluation, err := optimizer.EvaluateTaskCandidate(r.contract, req.AdmissionRequest, sourceChange, actx.ProgramID, res, run.result, baseline, baselineStats, goal)
	if err != nil {
		return err
	}
	c := cm.AddWithID(req.CandidateID, cfg, "")
	// 归档构建制品/日志/源码 patch（D03 §6.2 Step 10 归档和清理）。
	r.archiveBuildArtifacts(c.ID, br, sourceDiff)
	*evals = append(*evals, &optimizer.EvaluatedCandidate{Candidate: c, Evaluation: evaluation})
	r.attachDependencyQualification(0, (*evals)[len(*evals)-1], r.depBaseQuals, srcGate)
	r.emit("evaluator", "evaluation", "EVALUATING", 0,
		EvaluationSummary("源码候选 "+shortID(c.ID), evaluation))
	return nil
}

// CreateSourceWorktree 在 worktree 副本上重建目标程序，返回副本根与指向副本的上下文。
//
// # 为什么不能直接用 actx.WorkDir 当基目录（真实事故）
//
// 适配器的 ParseSource 返回的 file 是**相对于它自己的工程根**表达的。对 js-demo 来说，
// 工程根是 <repo>/examples/js-demo（BuildSpec.SourceDir 非空），file 是 "index.js"；
// 而旧实现拿 actx.WorkDir（= <repo>）去拼，拼出 <repo>/index.js —— 文件不存在：
//
//	源码优化跳过: 创建 worktree 失败: 源文件不存在: <repo>/index.js
//
// 这个 bug 长期没暴露，是因为其余 demo 的 SourceDir 为空，两个基目录恰好重合。
// 修法不是「在 agent 里写死 ContractWorkDir」——那样反而会打断那些 file 相对 WorkDir
// 表达的适配器（go/cpp/java/py/rust 都是如此）；正确做法是让适配器**自己声明**工程根
// （Data["root"]，见 adapter.SourceOptimizationAdapter 的契约），调用方按声明拼路径。
//
// # worktree 的布局
//
//   - 适配器声明了 root（工程根 ≠ WorkDir）：以工程根为基目录复制，副本的**根就是工程根**，
//     因此副本上下文的 Build.SourceDir 必须清空，否则 ContractWorkDir 会再拼一层
//     examples/js-demo，指向一个不存在的目录；
//   - 未声明 root：行为与历史完全一致（基目录 = WorkDir，保留 SourceDir，副本沿用原结构），
//     零回归。
//
// CreateSourceWorktree 为源码候选创建独立 worktree 副本。
//
// 为什么导出：`tests/agentwiring` 要驱动「创建 → 使用 → 清理」的完整时序。
// 清理时机是这条路径最容易出错的地方，必须走同一实现而不是模仿。
func (r *Runner) CreateSourceWorktree(actx *adapter.Context, parseData map[string]interface{}, file string, baselineConfig map[string]interface{}) (string, func(), adapter.Context, error) {
	base, flat, err := SourceProjectRoot(actx, parseData)
	if err != nil {
		return "", nil, adapter.Context{}, fmt.Errorf("创建 worktree 失败: %w", err)
	}
	// baseDir 决定 worktree 建在哪里：容器执行时必须落在宿主 workDir 之下，否则容器内看不到源码。
	root, cleanup, werr := sourceutil.CreateWorktreeIn(base, file, WorktreeBaseDir(actx))
	if werr != nil {
		return "", nil, adapter.Context{}, fmt.Errorf("创建 worktree 失败: %w", werr)
	}
	wtCtx := CloneContext(actx, root, flat, baselineConfig)

	// worktree 默认只带「目标源文件 + 工程清单」，测试用例不在里面 —— 那样 agent 没法
	// 自己跑测试，平台也没法比对测试是否被改动（防篡改会退化成「无文件可比」）。
	// 因此把测试资产按原相对结构补进副本。
	//
	// 两种布局都按 base → root 的相同相对路径复制：
	//   - 压平布局（flat）：base 是工程根、root 就是该工程的副本，测试落在 root 下；
	//   - 非压平：base 是 WorkDir、root 镜像 WorkDir 结构，测试仍落在原来那层子目录。
	// 超限时如实记录数量，不假装覆盖完整（否则「没发现改动」会变成假结论）。
	match := isTestPath
	if r.contract.Verification != nil {
		match = func(rel string) bool { return isTestPath(rel) || referencesVerificationFile(base, rel, wtCtx.Build) }
	}
	if copied, skipped, cerr := sourceutil.CopyMatchingFiles(base, root, match, sourceutil.DefaultCopyExtraLimits); cerr != nil {
		cleanup()
		return "", nil, adapter.Context{}, fmt.Errorf("复制测试资产到 worktree 失败: %w", cerr)
	} else if copied > 0 || skipped > 0 {
		r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf(
			"已把 %d 个测试用例文件复制进 worktree（超限跳过 %d 个）", copied, skipped))
	}
	return root, cleanup, wtCtx, nil
}

// SourceProjectRoot 解析「适配器眼里的工程根」，返回（基目录绝对路径, 是否压平布局）。
//
// 压平（flat）= 工程根与 WorkDir 不同 ⇒ 副本根就是工程根 ⇒ 副本上下文必须清空 SourceDir。
//
// SourceProjectRoot 从 adapter 的解析结果判定工程根，并返回是否「压平」。
//
// 为什么导出：压平与否决定副本上下文要不要清空 SourceDir，
// `tests/agentwiring` 需要对这个判定做包外断言。
func SourceProjectRoot(actx *adapter.Context, parseData map[string]interface{}) (string, bool, error) {
	workDir := ""
	if actx != nil {
		workDir = strings.TrimSpace(actx.WorkDir)
	}
	if workDir == "" {
		return "", false, fmt.Errorf("work_dir 为空，无法定位工程根")
	}
	raw, _ := parseData["root"].(string)
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "." {
		// 适配器未声明工程根（或工程根就是 WorkDir）：沿用历史行为。
		return workDir, false, nil
	}
	// 越界与绝对路径一律拒绝：root 由适配器给出，一旦是 "../../etc" 这类值，
	// worktree 就会复制到工程之外 —— 宁可失败也不做越界 IO。
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "..") {
		return "", false, fmt.Errorf("适配器声明的工程根非法（必须是 work_dir 之下的相对路径）: %q", raw)
	}
	abs := filepath.Join(workDir, filepath.FromSlash(raw))
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return "", false, fmt.Errorf("适配器声明的工程根不存在或不是目录: %s", abs)
	}
	return abs, true, nil
}

// truncate 截断过长的文本（用于事件展示），按 rune 边界截断，避免切在多字节 UTF-8 字符中间。
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// diffSource 用 git diff --no-index 计算两份源码的 unified diff（供候选持久化）。
// fileName 用于替换临时文件路径，使 diff 头部显示友好文件名。
func diffSource(oldSrc, newSrc, fileName string) string {
	if oldSrc == newSrc {
		return ""
	}
	if fileName == "" {
		fileName = "source"
	}
	oldFile, err := os.CreateTemp("", "rsi-old-*.src")
	if err != nil {
		return ""
	}
	defer os.Remove(oldFile.Name())
	if _, err := oldFile.WriteString(oldSrc); err != nil {
		return ""
	}
	_ = oldFile.Close()

	newFile, err := os.CreateTemp("", "rsi-new-*.src")
	if err != nil {
		return ""
	}
	defer os.Remove(newFile.Name())
	if _, err := newFile.WriteString(newSrc); err != nil {
		return ""
	}
	_ = newFile.Close()

	diffCtx, diffCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer diffCancel()
	out, _ := exec.CommandContext(diffCtx, "git", "diff", "--no-index", "--no-color", oldFile.Name(), newFile.Name()).CombinedOutput()
	diff := string(out)
	diff = strings.ReplaceAll(diff, oldFile.Name(), "a/"+fileName)
	diff = strings.ReplaceAll(diff, newFile.Name(), "b/"+fileName)
	return strings.TrimSpace(diff)
}

// archiveBuildArtifacts 归档构建制品/日志/源码 patch（D03 §6.2 Step 10 归档和清理）。
func (r *Runner) archiveBuildArtifacts(candidateID string, br adapter.BuildResult, sourceDiff string) {
	if r.artifactMgr == nil {
		return
	}
	expID := "source-" + candidateID
	for _, a := range br.Artifacts {
		if data, err := os.ReadFile(a.Path); err == nil {
			_, _ = r.artifactMgr.Save(expID, candidateID, artifact.ArtifactBinary, data)
		}
	}
	if br.Log != "" {
		_, _ = r.artifactMgr.Save(expID, candidateID, artifact.ArtifactBuildLog, []byte(br.Log))
	}
	if sourceDiff != "" {
		_, _ = r.artifactMgr.Save(expID, candidateID, artifact.ArtifactSource, []byte(sourceDiff))
	}
}

// resultError 归一化 Adapter 调用的失败信息：优先结构化 Error，其次 error，最后默认文案。
func resultError(res *adapter.Result, err error) string {
	if res != nil && strings.TrimSpace(res.Error) != "" {
		return res.Error
	}
	if err != nil {
		return err.Error()
	}
	return "操作未通过"
}

// formatBuildResult 格式化结构化构建结果，展示制品路径/哈希/大小/耗时。
func formatBuildResult(br adapter.BuildResult) string {
	if len(br.Artifacts) == 0 {
		return fmt.Sprintf("构建完成（耗时 %d ms）", br.DurationMs)
	}
	a := br.Artifacts[0]
	h := a.Hash
	if len(h) > 12 {
		h = h[:12]
	}
	return fmt.Sprintf("构建完成：制品 %s（sha256 %s…，%d 字节，耗时 %d ms）", a.Path, h, a.Size, br.DurationMs)
}

// reportRollback 把本次任务的工程文件回滚情况汇总成一条系统事件告知用户。
//
// 只在「确实恢复了文件」或「回滚失败」时发事件：纯内存配置的回滚对用户不可见，
// 不该在每个候选后刷屏。回滚失败只告警不返回错误 —— 收尾动作不能让任务失败。
func (r *Runner) reportRollback() {
	if msg := r.rollback.Message(); msg != "" {
		r.emit("system", "status", "EVALUATING", 0, msg)
	}
}

// WorktreeBaseDir 决定源码优化的 worktree 建在哪个父目录（返回空串 = 系统临时目录）。
//
// 为什么需要它：执行层只挂载「本次执行的 WorkDir」（`-v <hostWorkDir>:<containerWorkDir>`，
// `-w` 指向挂载点）。如果 worktree 建在宿主临时目录（/tmp、macOS 的 /var/folders/...），
// 容器里根本看不到它——源码优化阶段的构建会以
// `error: could not find `Cargo.toml` in /rsi/work` 这类形式失败，而错误信息完全指不到真实成因。
//
// 因此：编译或运行环境是容器时，把 worktree 放到 workDir 内的隐藏目录（见 worktreeDirName），
// 让「相对 workDir 的路径」在容器内天然成立；env 为 nil/local 时返回空串，
// worktree 仍建在系统临时目录（本机行为零回归，也不会污染工程目录）。
//
// WorktreeBaseDir 决定源码副本的基目录（容器内用挂载点，本机用临时目录）。
//
// 为什么导出：`tests/agentwiring` 要断言「副本建在容器可见的基目录」这一布局，
// 而那正是生产路径用的同一个判断 —— 不导出就只能复刻一份等价逻辑，
// 而复刻的断言通过不等于生产路径正确（本仓反复禁止「三处拷贝看起来完全等价」）。
func WorktreeBaseDir(actx *adapter.Context) string {
	if actx == nil {
		return ""
	}
	if adapter.NeedsContainerPaths(actx.BuildEnvironment()) || adapter.NeedsContainerPaths(actx.RuntimeEnvironment()) {
		return filepath.Join(actx.WorkDir, worktreeDirName)
	}
	return ""
}

// worktreeDirName 是容器场景下存放 worktree 的父目录（相对 workDir）。
//
// 用 ".rsi" 作为前缀：各语言适配器的源码扫描都把 ".rsi" 列入 skipScanDirs，
// 因此 worktree 副本不会被当成新的候选源码文件而污染发现/解析结果。
var worktreeDirName = filepath.Join(".rsi", "worktrees")

// CloneContext 拷贝 Adapter 上下文，将 WorkDir 指向 worktree 根，Configuration 与 Build 深拷贝。
// 用于源码优化的隔离执行：在 worktree 副本上操作，不污染原上下文。
//
// clearSourceDir 为 true 时把 Build.SourceDir 清空：worktree 是「以工程根为基目录」复制的，
// 副本根就是工程根，再拼一次 SourceDir 会指向不存在的目录（真实事故，见 CreateSourceWorktree）。
//
// Build 必须深拷贝：`wt := *actx` 只复制了 *BuildSpec 指针，直接改 wt.Build.SourceDir
// 会把原任务上下文的 SourceDir 一起改掉 —— 那会让影子副本反过来污染真实任务。
// CloneContext 拷贝 Adapter 上下文，将 WorkDir 指向 worktree 根。
//
// config 非 nil 时用它覆盖副本的 Configuration —— 源码优化必须传「任务开始时的原始配置」，
// 不能沿用 actx 当前值（当前值可能带着最后一个参数候选的改动）。见 RunSourceOptimization。
//
// CloneContext 派生一个指向 worktree 副本的 adapter.Context。
//
// 为什么导出：`tests/agentwiring` 需要从包外构造**与生产同源**的副本上下文，
// 尤其 config 覆盖语义（必须用任务开始时的原始配置）—— 复刻会分叉。
func CloneContext(actx *adapter.Context, workDir string, clearSourceDir bool, config map[string]interface{}) adapter.Context {
	wt := *actx
	wt.Candidate = nil
	wt.WorkDir = workDir
	src := actx.Configuration
	if config != nil {
		src = config
	}
	// 深拷贝：副本里的适配器（Build 等）会往 Configuration 写派生键，浅拷贝会连带改到源头。
	wt.Configuration = adapter.CloneConfiguration(src)
	wt.Build = adapter.CloneBuildSpec(actx.Build)
	if clearSourceDir && wt.Build != nil {
		wt.Build.SourceDir = ""
	}
	return wt
}

// ---- 归一化与兜底 ----

// normalizeConfig 将模型输出的配置归一化到搜索空间（类型/范围钳制，丢弃未知参数）。
func normalizeConfig(raw map[string]interface{}, space *optimizer.SearchSpace) map[string]interface{} {
	// 只保留候选明确要改的参数，未提到的参数保持系统当前值。
	//
	// 之前会把全部参数用默认值补全，导致大参数空间（如某个配置中心式目标 890 个参数）
	// 的候选在 ApplyConfiguration 时把不可变静态参数也一并下发而失败。
	out := make(map[string]interface{}, len(raw))
	for _, p := range space.Parameters {
		v, ok := raw[p.Name]
		if !ok || v == nil {
			continue
		}
		out[p.Name] = coerceParam(v, p)
	}
	return out
}

// coerceParam 把模型给的取值归一化到搜索空间声明的形态。
//
// # 「取值范围钳制」只在取值域**已知**时做（N45-g）
//
// 取值域未知的参数（配置中心式目标：只有参数名 → 当前值）的 Min/Max 是零值兜底，
// 不是真实边界。拿它去钳制等于用「假边界」改写模型判断出的幅度：
//
//	取值域未知 + Min=Max=0 ⇒ clamp(16, 0, 0) 曾经返回 16，靠的是 clamp 里
//	`hi > lo` 这个巧合（见 clamp 的注释）。一旦那个巧合不成立，整条主路径会变成全 0。
//
// 现在把意图写死：取值域未知 ⇒ **只做类型归一化**（整数截断 / 布尔解析 / 枚举对齐），
// 范围判断交给模型（它有当前值可参照）。
func coerceParam(v interface{}, p optimizer.Parameter) interface{} {
	switch p.Type {
	case "integer":
		n := toFloat(v)
		if !p.DomainKnown {
			return int(n)
		}
		return int(clamp(n, p.Min, p.Max))
	case "float":
		f := toFloat(v)
		if !p.DomainKnown {
			return f
		}
		return clamp(f, p.Min, p.Max)
	case "boolean":
		return toBool(v)
	case "enum":
		s := fmt.Sprint(v)
		for _, e := range p.Enum {
			if e == s {
				return s
			}
		}
		if len(p.Enum) > 0 {
			return p.Enum[0]
		}
		return p.Default
	default:
		return v
	}
}

// ruleFallback 在模型生成失败时用规则采样兜底（保证闭环不中断）。
//
// 算法来源经 effectiveSearchAlgorithm 解析：用户显式选择 > ACTIVE 策略 > 默认 grid。
// 旧实现只读 ACTIVE 策略，用户界面上选的 Grid/Random 在这条路径上同样不生效 ——
// 而「模型生成失败」恰恰是用户最需要兜底行为符合预期的时候。
func (r *Runner) ruleFallback(space *optimizer.SearchSpace, n int) []map[string]interface{} {
	return optimizer.NewSearcher(r.effectiveSearchAlgorithm(), time.Now().UnixNano()).Propose(space, n)
}

// ---- 格式化助手 ----

// abortByRollbackFailure 记录「回滚失败 → 中止」的事件并构造返回给上层的错误。
//
// 为什么中止整个 Run 而不是「跳过后续候选、出个部分报告」：
//  1. 回滚失败说明**用户的工程文件可能没恢复**，这是需要人立刻知道的事故，
//     不该被一份「看起来正常、只是候选少了点」的报告盖住；
//  2. 源码优化会从当前工程复制 worktree，脏工程会被一起复制进去，后续测量同样无效；
//  3. 部分报告正是这次要消灭的模式 —— 有数、有结论、没人知道它是错的。
func (r *Runner) abortByRollbackFailure(round int, cause error) error {
	msg := optimizer.CandidateRollbackFailed(cause)
	r.emit("experiment", "error", "EXPERIMENTING", round, msg)
	return fmt.Errorf("%s", msg)
}

// attachDependencyQualification 把依赖门禁的结论记到候选上（P1-3 T03）。
//
// 与 optimizer.Engine 的同名方法同口径：合并「基线期结论」与「该候选测量前的结论」
// 后一次挂上，并共用 QualificationNotice 文案 —— 两条执行体不会各说各话。
//
// 三处调用点（参数候选、源码候选、以及未来任何新的候选来源）必须都有：
// 漏一处就会出现「一类候选被剥夺资格、另一类不被剥夺」，而它们用的是
// 同一环境的同一份事实。
func (r *Runner) attachDependencyQualification(
	round int, ev *optimizer.EvaluatedCandidate, baseQuals []optimizer.Qualification,
	gate adapter.DependencyVerdict,
) {
	if ev == nil {
		return
	}
	qs := make([]optimizer.Qualification, 0, len(baseQuals)+len(gate.QualificationCodes))
	qs = append(qs, baseQuals...)
	qs = append(qs, optimizer.DependencyQualifications(gate)...)
	if len(qs) == 0 {
		return
	}
	// 与规则引擎同口径：文案前按码去重（避免同一个码出现两次的误读）。
	ev.AddQualification(qs...)
	if msg := optimizer.QualificationNotice(shortID(ev.Candidate.ID), optimizer.DedupeQualifications(qs)); msg != "" {
		r.emit("evaluator", "status", "EVALUATING", round, msg)
	}
}

// attachRollbackQualification 把最近一次回滚的核验结论记到候选上（N32 P0-2）。
//
// 与 optimizer.Engine 的同名方法共用 RollbackQualifications / QualificationNotice：
// 映射表与文案只有一份，两条执行体不会各说各话。
func (r *Runner) attachRollbackQualification(round int, ev *optimizer.EvaluatedCandidate) {
	if ev == nil {
		return
	}
	qs := optimizer.RollbackQualifications(r.rollback.Last())
	if len(qs) == 0 {
		return
	}
	ev.AddQualification(qs...)
	if msg := optimizer.QualificationNotice(shortID(ev.Candidate.ID), qs); msg != "" {
		r.emit("evaluator", "status", "EVALUATING", round, msg)
	}
}

// EvaluationSummary 生成候选评价的一行事件文案。
//
// 非 VALID 分类**必须带原因**：只写「候选 x → INVALID（(无指标)）」等于把唯一可排查的
// 线索丢掉。真实事故里，就是因为事件流没带原因，「平台把 Node 不认的 flag 注进
// NODE_OPTIONS 导致进程 exit 9」被误读成「模型生成的候选质量差」，
// 白烧了两轮实验预算才靠人工复跑定位。
//
// EvaluationSummary 生成候选评价的一句话摘要。
//
// 为什么导出：文案是生产输出的一部分，`tests/agentwiring` 的 reason 面用例
// 要断言摘要与原因码的对应关系。
func EvaluationSummary(subject string, ev *optimizer.Evaluation) string {
	if ev == nil {
		return subject + " → 无评价结果"
	}
	line := fmt.Sprintf("%s → %s（%s）", subject, ev.Classification, formatMetrics(ev.Metrics))
	if reason := strings.TrimSpace(ev.Reason); reason != "" {
		// 原因可能来自子进程 stderr（多行、带缩进）。事件是「一行消息」的展示位，
		// 换行会把一条事件拆成好几条读起来像噪声，因此压成空格；原文仍完整落库。
		line += "；原因：" + strings.Join(strings.Fields(reason), " ")
	}
	return line
}

func formatMetrics(m map[string]float64) string {
	if len(m) == 0 {
		return "(无指标)"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%.3f", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

// formatSpace 把搜索空间渲染成「模型能据此做判断」的参数清单。
//
// # 渲染原则：写参数是什么，不写平台希望它怎么调
//
// 这段文本是模型决定「调哪些参数、调成什么值」的唯一依据。因此它必须回答模型真正会问的
// 四个问题，而不只是「取值范围是多少」：
//
//	类型与范围   —— 合法值域（不合法会被 coerceParam 修正，白花一次实验）
//	默认值       —— 不动它时程序在什么状态（这决定了「调它意味着偏离什么」）
//	风险/可变性  —— 改了要不要重启、代价多大（static 参数改错影响面更大）
//	说明         —— 它到底是什么（没有说明时，模型只能靠参数名猜）
//
// 这里**刻意不写**任何「建议调整范围 / 推荐梯度 / 优先调哪些」。哪些参数值得动是模型的
// 判断（RSI 的本质），平台一旦给了梯度就是在替它做主，也就不再是「按证据归因」了。
//
// 每行一个参数（而不是逗号连成一行）：16 个参数连成一行时，模型对中段参数的注意力会
// 明显下降，而「说明」等信息恰恰在行尾。
func formatSpace(space *optimizer.SearchSpace) string {
	if space == nil || len(space.Parameters) == 0 {
		return "（无）"
	}
	lines := make([]string, 0, len(space.Parameters))
	for _, p := range space.Parameters {
		lines = append(lines, "- "+formatParameterLine(p))
	}
	return strings.Join(lines, "\n")
}

// formatParamNumber 渲染参数边界值。
//
// 为什么不用 %v 直接打印 float64：整数边界会变成科学计数法（1e+07），
// 而参数边界几乎全是整数（0~10000000）。模型读到 1e+07 还要自己换算，
// 换算错了就会给出「超出范围」的值，白花一次实验。
func formatParamNumber(v float64) string {
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// formatParamValue 渲染默认值/枚举值。
//
// 空串必须显示成 ""，不能渲染成空：`ts_target` 的枚举里 "" 是**有含义的取值**
// （「留空使用 tsconfig.json」），渲染成空会变成 `enum: /ES5/...`、`默认=`，
// 模型会以为这是数据缺失，从而误判该参数不可用。
func formatParamValue(v interface{}) string {
	if s, ok := v.(string); ok {
		if s == "" {
			return `""`
		}
		return s
	}
	return fmt.Sprintf("%v", v)
}

// formatEnumValues 逐个渲染枚举值（空串同样显示为 ""）。
func formatEnumValues(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, formatParamValue(v))
	}
	return out
}

// formatParameterLine 渲染单个参数的一行描述（详见 formatSpace 的渲染原则）。
func formatParameterLine(p optimizer.Parameter) string {
	// 1. 名称与值域
	head := p.Name
	switch p.Type {
	case "enum":
		head += fmt.Sprintf("(enum: %s)", strings.Join(formatEnumValues(p.Enum), "/"))
	case "integer", "float":
		// ★ 取值域未知时**不许**打印 Min~Max（N45-g）。
		//
		// 无边界参数的 Min/Max 是 0（零值兜底，不是真实边界），直接打印会得到：
		//
		//	compaction_threads(integer: 0~0, 默认=8, risk=medium, scope=be)
		//
		// 「合法区间 0~0、默认 8」是自相矛盾的谎话。模型只有两种反应：照 0~0 输出 0
		// （于是集群被写成一个具体错值），或者无视这段值域自己猜幅度（于是「值域」这一行
		// 变成纯噪声）。而这是**主路径**（模型）的输入被系统性污染 —— 比规则采样写 0
		// 更普遍。所以要如实说「未知」，并把幅度判断明确交给模型（那是它的职责，
		// 平台不替它定梯度）。
		if !p.DomainKnown {
			head += fmt.Sprintf("(%s: 取值域未知，请按当前值量级自行判断幅度)", p.Type)
			break
		}
		head += fmt.Sprintf("(%s: %s~%s)", p.Type, formatParamNumber(p.Min), formatParamNumber(p.Max))
	default:
		head += "(" + p.Type + ")"
	}

	// 2. 属性（默认值 / 风险 / 可变性 / 作用域），只输出适配器真的声明了的项。
	//    用 nil 判断而不是「零值判断」：boolean 参数的默认值 false 是**有效信息**，
	//    按零值过滤会把「默认关闭」这个关键事实吞掉。
	var attrs []string
	if p.Default != nil {
		attrs = append(attrs, "默认="+formatParamValue(p.Default))
	}
	if p.Risk != "" {
		attrs = append(attrs, "risk="+p.Risk)
	}
	if p.Mutability != "" {
		attrs = append(attrs, "mutability="+p.Mutability)
	}
	if p.Scope != "" {
		attrs = append(attrs, "scope="+p.Scope)
	}
	if len(attrs) > 0 {
		head += ", " + strings.Join(attrs, ", ")
	}

	// 3. 说明。没有说明时不能留下孤零零的 " — " 尾巴（那会让模型以为说明缺失是「空描述」，
	//    也会让整段文本变得难读）。
	if desc := strings.TrimSpace(p.Description); desc != "" {
		return head + " — " + desc
	}
	return head
}

func formatFindings(fs []finding) string {
	if len(fs) == 0 {
		return "(无)"
	}
	parts := make([]string, 0, len(fs))
	for _, f := range fs {
		parts = append(parts, fmt.Sprintf("%s(%s):%s", f.Type, f.Metric, f.Observation))
	}
	return strings.Join(parts, "; ")
}

func formatHypotheses(hs []hypothesis) string {
	if len(hs) == 0 {
		return "(无)"
	}
	parts := make([]string, 0, len(hs))
	for _, h := range hs {
		parts = append(parts, fmt.Sprintf("%s[%s]", h.Hypothesis, h.Confidence))
	}
	return strings.Join(parts, "; ")
}

func formatEvals(evals []*optimizer.EvaluatedCandidate) string {
	if len(evals) == 0 {
		return "(无)"
	}
	parts := make([]string, 0, len(evals))
	for _, e := range evals {
		parts = append(parts, fmt.Sprintf("%s=%s", formatConfig(e.Candidate.Config), e.Evaluation.Classification))
	}
	return strings.Join(parts, "; ")
}

func formatConfig(cfg map[string]interface{}) string {
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, cfg[k]))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func configKey(cfg map[string]interface{}) string {
	return formatConfig(cfg)
}

func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func toBool(v interface{}) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(b, "true") || b == "1"
	case float64:
		return b != 0
	default:
		return false
	}
}

// clamp 把 v 钳制到 [lo, hi]。
//
// # 为什么上界分支必须是 `hi >= lo`（N45-g）
//
// 旧写法是 `if hi > lo && v > hi`。它的**初衷**是「不要用假的零值边界去钳制」：
// 调用方曾经把取值域未知的参数的 lo/hi 都传成 0，于是 hi==lo==0 时该分支被跳过，
// 模型给的值原样透传 —— 恰好是对的。
//
// 但「恰好对」不等于「对」：它把「取值域未知」这件事编码进了 `hi > lo` 这个算术巧合。
// 任何人把 `hi > lo` 改成看起来更正确的 `hi >= lo`，`clamp(8, 0, 0)` 就会返回 0，
// 整条主路径立刻变成「全部候选参数=0」—— 而那正是 N45-g 要杀的形态，且这种改动
// 看起来完全无害（「上界判断当然是 >=」）。
//
// 现在「取值域未知」由 coerceParam 用 DomainKnown 显式短路，clamp 只在**真的知道
// 边界**时被调用。于是这里可以表达真正的意图：hi==lo 是合法的零宽取值域
// （Minimum=Maximum），必须钳到那个唯一允许的值。
func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if hi >= lo && v > hi {
		return hi
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
