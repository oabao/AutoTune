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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
	"rsi-platform/internal/artifact"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/codingagent"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

// Runner 是 LLM 驱动的优化 Agent 编排器。
type Runner struct {
	resolver    llm.Resolver
	adapter     adapter.Adapter
	bench       *benchmark.Engine
	workload    benchmark.Workload
	spec        benchmark.RunSpec
	observer    optimizer.Observer
	strategies  *meta.Registry      // 可选：ACTIVE 策略回灌（prompt 等）
	workerMgr   *worker.Manager     // 可选：Worker 调度（领取/租约/归还/故障检测）
	workerID    string              // 执行实验的 Worker ID
	dispatcher  *worker.Dispatcher  // 可选：分布式分发通道（nil=进程内执行）
	codingAgent *codingagent.Client // 可选：本地 coding agent（源码优化「编码」环节委托给它）
	artifactMgr *artifact.Manager   // 可选：构建制品/日志/源码 patch 归档（D03 §6.2 Step 10）
	rounds      int                 // 自回归轮数上限

	// rollback 累计本次任务对用户工程文件的回滚情况（结束时统一告知用户，见 Run 的 defer）。
	rollback adapter.RollbackTracker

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
}

// agentMaxCandidateNotes 是单个候选最多展开的数据可信度提示条数。
//
// 与 optimizer 侧同名常量取同一值（5）：serve 会为每个失败窗口产出一条提示，逐条展开
// 会把事件流刷满，而同类原因对用户的可操作性完全相同（剩余条数合并成一条说明）。
const agentMaxCandidateNotes = 5

// New 创建 Agent Runner。resolver 为 nil 或未启用时不可用（上层应回退规则化搜索）。
func New(resolver llm.Resolver, a adapter.Adapter, be *benchmark.Engine, wl benchmark.Workload, spec benchmark.RunSpec) *Runner {
	return &Runner{resolver: resolver, adapter: a, bench: be, workload: wl, spec: spec, rounds: 3}
}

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
	if !r.enabled() {
		return nil, fmt.Errorf("agent: 未配置模型，无法执行 LLM 驱动优化")
	}
	if err := goal.Validate(); err != nil {
		return nil, err
	}

	// 并发安全（真机事故根因）：Adapters 是进程级单例，而「apply → 实验 → rollback」
	// 依赖适配器实例上的快照（snapshot / tomlBackups）。两个任务并发跑同一 Adapter 时，
	// A 的 rollback 会把 B 的快照与备份一起清掉 —— B 的工程文件永远回不来，且 B 的实验
	// 可能测的是基线配置（假数据）。这里按**适配器实例**加锁，让这段临界区串行；
	// 不同适配器（不同语言的程序）仍是并行的。
	// defer 顺序：unlock 注册最早 → 最后执行，保证「先回滚、再放锁」。
	unlock := adapter.LockAdapter(r.adapter)
	defer unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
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
	defer r.rollback.Rollback(r.adapter, actx)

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
	var baseline map[string]float64
	if resume != nil && len(resume.baseline) > 0 {
		baseline = cloneMetrics(resume.baseline)
		r.emit("experiment", "status", "BASELINING", 0,
			fmt.Sprintf("复用检查点基线指标（免重复采集）：%s", formatMetrics(baseline)))
	} else {
		r.emit("experiment", "status", "BASELINING", 0, "开始采集基线指标…")
		baseline, err = r.runBaselineFor(actx, mode)
		if err != nil {
			return nil, err
		}
		r.emit("experiment", "status", "BASELINING", 0, fmt.Sprintf("基线采集完成：%s", formatMetrics(baseline)))
	}

	// 3. Analyst：读基线指标，输出带证据的 Finding（D02 §5.2.2）。
	r.emit("analyst", "status", "ANALYZING", 0, "AI 分析基线指标，定位性能瓶颈…")
	findings, err := r.analyze(ctx, goal, baseline, space)
	if err != nil {
		return nil, fmt.Errorf("Analyst 分析失败: %w", err)
	}
	for _, f := range findings {
		r.emit("analyst", "finding", "ANALYZING", 0, fmt.Sprintf("发现[%s, 置信度%.0f%%]：%s", f.Type, f.Confidence*100, f.Observation))
	}

	// 4. Hypothesis：把 Finding 转化为可验证假设（D02 §5.2.3）。
	r.emit("hypothesis", "status", "ANALYZING", 0, "AI 形成优化假设…")
	hyps, err := r.hypothesize(ctx, goal, findings)
	if err != nil {
		return nil, fmt.Errorf("Hypothesis 生成失败: %w", err)
	}
	for _, h := range hyps {
		r.emit("hypothesis", "hypothesis", "ANALYZING", 0, fmt.Sprintf("假设[%s]：%s（预期 %s）", h.Confidence, h.Hypothesis, h.Expected))
	}

	// 5. 自回归：Optimizer 生成候选 → Experiment 执行 → Evaluator 评价 → 回灌（D02 §6.2）。
	if r.optimizerPrompt() != optimizerSystem {
		r.emit("optimizer", "status", "OPTIMIZING", 0, "已加载 ACTIVE 策略的 prompt（Meta-Optimizer 回灌生效）")
	}
	if alg := r.searchAlgorithm(); alg != "" {
		r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf("已加载 ACTIVE search_algorithm 策略：%s", alg))
	}
	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate
	// F-补4 第 2/3 条事件：候选级「因资源指标不可得被判 INFEASIBLE」与任务级覆盖率告警。
	var coverage optimizer.ResourceCoverage
	tested := make(map[string]bool)
	startRound := resumeStartRound(resume)
	if resume != nil {
		// 续跑：恢复「已完成评价的候选 + 已测配置」，从检查点的下一轮开始迭代。
		// 候选 ID / 配置 / 评价原样保留（报告与 Pareto 排序据此产出，不重跑实验）。
		evals = append(evals, resume.evals...)
		for key := range resume.tested {
			tested[key] = true
		}
	}
	roundSize := maxInt(1, (goal.MaxExperiments+r.rounds-1)/r.rounds)
	firstRoundSize := roundSize
	if ratio := r.exploreRatio(); ratio > 0 && ratio < 1 {
		// 探索比例：首轮粗扫描分配更多候选，其余轮均分精调（budget_allocation 回灌）。
		firstRoundSize = maxInt(1, int(float64(goal.MaxExperiments)*ratio))
		r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf("已加载 ACTIVE budget_allocation 策略：探索比例 %.0f%%", ratio*100))
	}

	for round := startRound; round <= r.rounds && len(evals) < goal.MaxExperiments; round++ {
		remaining := goal.MaxExperiments - len(evals)
		if remaining <= 0 {
			break
		}
		n := roundSize
		if round == 1 {
			n = firstRoundSize
		}
		n = minInt(n, remaining)
		stage := "OPTIMIZING"
		if round > 1 {
			stage = "ITERATING"
		}
		r.emitRoundProgress(round, stage, fmt.Sprintf("第 %d 轮：Optimizer 生成候选配置…", round))

		proposals, err := r.propose(ctx, goal, baseline, space, hyps, evals, n)
		if err != nil {
			r.emit("optimizer", "status", stage, round, fmt.Sprintf("第 %d 轮候选生成失败：%v，回退规则采样", round, err))
			proposals = r.ruleFallback(space, n)
		}

		for _, cfg := range proposals {
			cfg = normalizeConfig(cfg, space)
			key := configKey(cfg)
			if tested[key] {
				continue
			}
			tested[key] = true

			applied, aerr := r.adapter.ApplyConfiguration(actx, cfg)
			if aerr != nil || (applied != nil && applied.Status != adapter.StatusSuccess) {
				// 应用失败也要回滚：适配器可能在报告失败前已经动过工程文件。
				r.rollback.Rollback(r.adapter, actx)
				continue
			}
			r.emit("experiment", "experiment", "EXPERIMENTING", round, fmt.Sprintf("执行实验：%s", formatConfig(cfg)))

			run := r.evaluateCandidate(actx, key, mode)
			if run.result == nil {
				// 两种「跳过」（窗口不足 / 基础设施失败）都在这里汇合：原因由
				// evaluateCandidate 组装成可直接展示的文案，绝不静默 continue。
				r.emit("experiment", "experiment", "EXPERIMENTING", round,
					fmt.Sprintf("候选未计入打分：%s", run.skipReason))
				r.rollback.Rollback(r.adapter, actx)
				continue
			}
			c := cm.Add(cfg, "")
			// 可信度提示在拿到候选 ID 之后透出，事件里才能对应上「是哪一个候选的数据降级了」。
			r.emitNotes(round, "候选 "+shortID(c.ID)+" ", run.notes)
			ev := optimizer.Evaluate(run.result, baseline, goal)
			evals = append(evals, &optimizer.EvaluatedCandidate{Candidate: c, Evaluation: ev})
			r.emit("evaluator", "evaluation", "EVALUATING", round,
				fmt.Sprintf("候选 %s → %s（%s）", shortID(c.ID), ev.Classification, formatMetrics(ev.Metrics)))
			// 资源指标不可得导致的 INFEASIBLE 必须单独说清（F-补4 第 2 条）：
			// 否则用户只会看到「候选不满足约束」，误以为是被测程序的问题。
			if msg := coverage.Observe("候选 "+shortID(c.ID)+" ", run.result, goal, ev.Classification); msg != "" {
				r.emit("evaluator", "error", "EVALUATING", round, msg)
			}
			// 候选评价完即回滚：下一个候选（以及后续源码优化）必须从干净的工程状态出发，
			// 否则后续候选是在上一个候选改过的 Cargo.toml/profile 上做实验，基线不可信。
			r.rollback.Rollback(r.adapter, actx)
		}

		// 本轮结束：落库检查点（未注入 CheckpointStore 时 no-op，保存失败只记日志）。
		r.saveCheckpoint(goal, round, evals, tested, baseline)
	}

	// 任务级覆盖率告警（F-补4 第 3 条）：超过一半候选都因资源指标不可得被淘汰，
	// 说明这批约束在当前环境下不成立，用户最需要的是「别信这批约束」的明确信号。
	if msg := coverage.Alert(); msg != "" {
		r.emit("system", "error", "EVALUATING", 0, msg)
	}

	// 5.5 Source 优化（L3：adapter 支持源码优化且 optimizer_source 已配置时）。
	if err := r.runSourceOptimization(ctx, goal, baseline, actx, cm, &evals); err != nil {
		r.emit("optimizer", "status", "OPTIMIZING", 0, "源码优化跳过: "+err.Error())
	}

	// 6. Pareto 排序（Evaluator 层）。
	var valid []*optimizer.EvaluatedCandidate
	for _, ev := range evals {
		if ev.Evaluation.Classification == optimizer.ClassValid {
			ev.Evaluation.Classification = optimizer.ClassDominated
			valid = append(valid, ev)
		}
	}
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

	return optimizer.BuildReport(goal, baseline, evals, front), nil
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
	lease, err := r.workerMgr.Assign(r.workerID, jobID, worker.Requirements{CPU: 1, MemoryMB: 512})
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
	req := worker.Requirements{CPU: 1, MemoryMB: 512}
	spec := worker.NewJobSpec(actx, r.spec, r.workload, r.bench.Rounds(), req)
	if r.adapter != nil {
		if m := r.adapter.Describe(); m != nil {
			spec.AdapterID = m.AdapterID
			spec.AdapterVersion = m.Version
			spec.Requirements.Capabilities = canonicalCaps(m.SupportedLanguages)
		}
	}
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

// canonicalCaps 将 adapter 支持语言归一化为 worker capability（如 "Go" → "go"）。
func canonicalCaps(langs []string) []string {
	out := make([]string, 0, len(langs))
	for _, l := range langs {
		if c := adapter.CanonicalLanguage(l); c != "" {
			out = append(out, c)
		}
	}
	return out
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
	res, err := r.runExperiment(actx, "baseline")
	if err != nil {
		return nil, fmt.Errorf("基线采集失败: %w", err)
	}
	if !res.Correctness.Passed {
		if reason := strings.TrimSpace(res.Correctness.Reason); reason != "" {
			return nil, fmt.Errorf("基线正确性校验失败: %s", reason)
		}
		return nil, fmt.Errorf("基线正确性校验失败")
	}
	out := make(map[string]float64, len(res.Metrics))
	for name, stats := range res.Metrics {
		out[name] = stats.Mean
	}
	return out, nil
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

type candidateProposal struct {
	Config         map[string]interface{} `json:"config"`
	Rationale      string                 `json:"rationale"`
	ExpectedImpact string                 `json:"expected_impact"`
	Risk           string                 `json:"risk"`
	Verification   string                 `json:"verification"`
}

type findingsResult struct {
	Findings []finding `json:"findings"`
}

type hypothesesResult struct {
	Hypotheses []hypothesis `json:"hypotheses"`
}

type proposalsResult struct {
	Candidates []candidateProposal `json:"candidates"`
}

type sourcePatchProposal struct {
	Function       string `json:"function"`
	Code           string `json:"code"`
	Rationale      string `json:"rationale"`
	ExpectedImpact string `json:"expected_impact"`
}

const analystSystem = `你是 RSI 平台的 Analyst Agent，负责分析性能瓶颈。基于给定基线指标与可调参数，定位最可能影响优化目标的瓶颈。
只输出一个 JSON 对象，不要输出其它文字。格式：
{"findings":[{"finding_id":"finding-001","type":"cpu_hotspot|memory_high|latency_high|throughput_low","metric":"指标名","observation":"观察事实","evidence":"证据（基线数值）","confidence":0.0~1.0}]}`

const hypothesisSystem = `你是 RSI 平台的 Hypothesis Agent，负责把性能瓶颈转化为可验证的优化假设。不要臆造证据，预期收益只能作为搜索优先级参考。
只输出一个 JSON 对象，不要输出其它文字。格式：
{"hypotheses":[{"hypothesis":"...","reasoning":"...","confidence":"high|medium|low","expected":"预期影响","risk":"潜在风险","verification":"验证方法"}]}`

const optimizerSystem = `你是 RSI 平台的 Optimizer Agent，负责生成参数候选配置。必须说明修改原因、预期影响、风险与验证方法；不得把候选直接视为有效优化。
只输出一个 JSON 对象，不要输出其它文字。格式：
{"candidates":[{"config":{参数名:值},"rationale":"原因","expected_impact":"预期影响","risk":"风险","verification":"验证方法"}]}
config 只能使用给定参数名，值必须是合法类型且在范围内。`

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

func (r *Runner) analyze(ctx context.Context, goal *optimizer.Goal, baseline map[string]float64, space *optimizer.SearchSpace) ([]finding, error) {
	c := r.clientFor(llm.RoleAnalyst)
	if c == nil {
		return nil, fmt.Errorf("analyst 角色未配置模型")
	}
	user := fmt.Sprintf("优化目标：最小化 %s。\n基线指标：%s\n可调参数：%s\n请定位 2~4 个与目标最相关的瓶颈。",
		strings.Join(goal.Minimize, "、"), formatMetrics(baseline), formatSpace(space))
	var out findingsResult
	if err := c.CompleteJSON(ctx, analystSystem, user, &out); err != nil {
		return nil, err
	}
	return out.Findings, nil
}

func (r *Runner) hypothesize(ctx context.Context, goal *optimizer.Goal, findings []finding) ([]hypothesis, error) {
	c := r.clientFor(llm.RoleHypothesis)
	if c == nil {
		return nil, fmt.Errorf("hypothesis 角色未配置模型")
	}
	user := fmt.Sprintf("优化目标：最小化 %s。\n瓶颈发现：%s\n请提出 2~4 条可验证的优化假设。",
		strings.Join(goal.Minimize, "、"), formatFindings(findings))
	var out hypothesesResult
	if err := c.CompleteJSON(ctx, hypothesisSystem, user, &out); err != nil {
		return nil, err
	}
	return out.Hypotheses, nil
}

func (r *Runner) propose(ctx context.Context, goal *optimizer.Goal, baseline map[string]float64, space *optimizer.SearchSpace, hyps []hypothesis, evals []*optimizer.EvaluatedCandidate, n int) ([]map[string]interface{}, error) {
	cl := r.clientFor(llm.RoleOptimizerParam)
	if cl == nil {
		return nil, fmt.Errorf("optimizer_param 角色未配置模型")
	}
	user := fmt.Sprintf("优化目标：最小化 %s。\n基线指标：%s\n可调参数：%s\n优化假设：%s\n历史实验结果：%s\n请提出 %d 个新的候选配置。",
		strings.Join(goal.Minimize, "、"), formatMetrics(baseline), formatSpace(space), formatHypotheses(hyps), formatEvals(evals), n)
	var out proposalsResult
	if err := cl.CompleteJSON(ctx, r.optimizerPrompt(), user, &out); err != nil {
		return nil, err
	}
	cfgs := make([]map[string]interface{}, 0, len(out.Candidates))
	for _, cand := range out.Candidates {
		if len(cand.Config) > 0 {
			cfgs = append(cfgs, cand.Config)
		}
	}
	if len(cfgs) == 0 {
		return nil, fmt.Errorf("模型未返回有效候选")
	}
	return cfgs, nil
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
	var out sourcePatchProposal
	if err := cl.CompleteJSON(ctx, sourceOptimizerSystem, user, &out); err != nil {
		return nil, err
	}
	if out.Function == "" || strings.TrimSpace(out.Code) == "" {
		return nil, fmt.Errorf("模型未返回有效 Patch")
	}
	return &out, nil
}

// runSourceOptimization 执行 L3 源码优化（D02 §7.2「源码级优化 = LLM Hypothesis + Patch Search」）。
//
// 流程：读源码 → 创建独立 worktree → 定位热点 → optimizer_source 生成函数 Patch →
// 在 worktree 副本上应用/构建/正确性验证/Benchmark → 评价。
// 所有写操作都在 worktree 副本上（D03 §6.2 Step 2「创建独立 Worktree」），原文件只读、不污染。
func (r *Runner) runSourceOptimization(ctx context.Context, goal *optimizer.Goal, baseline map[string]float64, actx *adapter.Context, cm *optimizer.CandidateManager, evals *[]*optimizer.EvaluatedCandidate) error {
	sa, ok := r.adapter.(adapter.SourceOptimizationAdapter)
	if !ok {
		return fmt.Errorf("adapter 不支持源码优化")
	}
	if r.clientFor(llm.RoleOptimizerSource) == nil {
		return fmt.Errorf("optimizer_source 未配置模型")
	}

	parse, err := sa.ParseSource(actx)
	if err != nil || parse.Status != adapter.StatusSuccess {
		return fmt.Errorf("解析源码失败")
	}
	src, _ := parse.Data["source"].(string)
	if strings.TrimSpace(src) == "" {
		return fmt.Errorf("源码为空")
	}
	file, _ := parse.Data["file"].(string)
	// 提取统一程序模型（函数 + 调用关系 + 依赖），用于精准上下文供给。
	var model *sourceutil.ProgramModel
	if m, ok := parse.Data["model"].(sourceutil.ProgramModel); ok {
		model = &m
	}

	// 创建独立 worktree：后续热点定位/应用 Patch/构建/测试/Benchmark 均在副本上，原文件只读。
	// baseDir 决定 worktree 建在哪里：容器执行时必须落在宿主 workDir 之下，否则容器内看不到源码。
	root, cleanup, err := sourceutil.CreateWorktreeIn(actx.WorkDir, file, worktreeBaseDir(actx))
	if err != nil {
		return fmt.Errorf("创建 worktree 失败: %w", err)
	}
	defer cleanup()
	wtCtx := cloneContext(actx, root)

	var hotspots []string
	if h, herr := sa.LocateHotspots(&wtCtx); herr == nil && h.Status == adapter.StatusSuccess {
		hotspots, _ = h.Data["hotspots"].([]string)
	}
	if len(hotspots) == 0 {
		hotspots = []string{"parallelSum"}
	}

	r.emit("optimizer", "status", "OPTIMIZING", 0, fmt.Sprintf("进入源码优化阶段（热点：%s，worktree 隔离执行）", strings.Join(hotspots, ", ")))

	// 编码环节：优先委托本地 coding agent 在 worktree 副本上自主改码；
	// 无 agent 时回退「直接调 DeepSeek 生成函数级 patch + 平台 ApplyPatch」。
	patchFn := strings.Join(hotspots, ",")
	var agentSummary, sourceDiff string
	if r.codingAgent != nil {
		task := buildSourceTask(goal, baseline, hotspots, model, file)
		r.emit("optimizer", "status", "OPTIMIZING", 0, "委托本地 coding agent 在 worktree 副本上自主优化源码…")
		summary, err := r.codingAgent.OptimizeSource(ctx, root, task)
		if err != nil {
			return fmt.Errorf("coding agent 优化失败: %w", err)
		}
		r.emit("optimizer", "hypothesis", "OPTIMIZING", 0, "coding agent 完成改码："+truncate(summary, 200))
		agentSummary = summary
		// 计算 worktree 副本 vs 原源码的 diff，随候选持久化（D03 §6.2 Step 10 归档源码 Patch）。
		if newBytes, err := os.ReadFile(filepath.Join(root, file)); err == nil {
			sourceDiff = diffSource(src, string(newBytes), file)
		}
	} else {
		patch, err := r.proposeSource(ctx, goal, baseline, src, model, hotspots, *evals)
		if err != nil {
			return err
		}
		r.emit("optimizer", "hypothesis", "OPTIMIZING", 0, fmt.Sprintf("生成源码 Patch：%s（%s）", patch.Function, patch.Rationale))
		if _, err := sa.ApplyPatch(&wtCtx, map[string]interface{}{"function": patch.Function, "code": patch.Code}); err != nil {
			return fmt.Errorf("应用 Patch 失败: %w", err)
		}
		patchFn = patch.Function
	}

	buildRes, err := sa.Build(&wtCtx)
	if err != nil || buildRes.Status != adapter.StatusSuccess {
		return fmt.Errorf("编译失败: %s", resultError(buildRes, err))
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
	if res, err := sa.RunTests(&wtCtx); err != nil || res.Status != adapter.StatusSuccess {
		return fmt.Errorf("正确性验证失败: %s", resultError(res, err))
	}

	res, err := r.runExperiment(&wtCtx, "source-"+patchFn)
	if err != nil {
		return fmt.Errorf("Benchmark 失败: %w", err)
	}

	cfg := map[string]interface{}{"source_patch": patchFn, "rationale": "源码优化候选"}
	if sourceDiff != "" {
		cfg["source_diff"] = sourceDiff
	}
	if agentSummary != "" {
		cfg["summary"] = agentSummary
	}
	c := cm.Add(cfg, "")
	// 归档构建制品/日志/源码 patch（D03 §6.2 Step 10 归档和清理）。
	r.archiveBuildArtifacts(c.ID, br, sourceDiff)
	ev := optimizer.Evaluate(res, baseline, goal)
	*evals = append(*evals, &optimizer.EvaluatedCandidate{Candidate: c, Evaluation: ev})
	r.emit("evaluator", "evaluation", "EVALUATING", 0,
		fmt.Sprintf("源码候选 %s → %s（%s）", shortID(c.ID), ev.Classification, formatMetrics(ev.Metrics)))
	return nil
}

// buildSourceTask 生成给本地 coding agent 的明确优化任务。
func buildSourceTask(goal *optimizer.Goal, baseline map[string]float64, hotspots []string, model *sourceutil.ProgramModel, file string) string {
	var deps []string
	if model != nil {
		for _, d := range model.Dependencies {
			deps = append(deps, d.Name)
		}
	}
	return fmt.Sprintf(`你是资深性能优化工程师。请优化目标程序的源码，降低性能指标。

优化目标：最小化 %s
基线指标：%s
热点函数：%s
目标源码文件：%s
依赖：%s

要求：
1. 只修改目标源码文件（必要时可增删 import/依赖），不要改动无关代码。
2. 优先优化热点函数，可采用算法改进（闭式解、更优数据结构）、减少内存分配、并发优化等手段。
3. 保持函数签名与对外语义不变，确保功能正确。
4. 修改后运行编译/语法检查和正确性验证，确保不破坏功能。
5. 完成后用简洁中文说明：改了什么、为什么更快、验证结果（命令与退出码）。

请开始优化。`,
		strings.Join(goal.Minimize, "、"), formatMetrics(baseline), strings.Join(hotspots, ", "), file, strings.Join(deps, ", "))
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

// worktreeBaseDir 决定源码优化的 worktree 建在哪个父目录（返回空串 = 系统临时目录）。
//
// 为什么需要它：执行层只挂载「本次执行的 WorkDir」（`-v <hostWorkDir>:<containerWorkDir>`，
// `-w` 指向挂载点）。如果 worktree 建在宿主临时目录（/tmp、macOS 的 /var/folders/...），
// 容器里根本看不到它——源码优化阶段的构建会以
// `error: could not find `Cargo.toml` in /rsi/work` 这类形式失败，而错误信息完全指不到真实成因。
//
// 因此：编译或运行环境是容器时，把 worktree 放到 workDir 内的隐藏目录（见 worktreeDirName），
// 让「相对 workDir 的路径」在容器内天然成立；env 为 nil/local 时返回空串，
// worktree 仍建在系统临时目录（本机行为零回归，也不会污染工程目录）。
func worktreeBaseDir(actx *adapter.Context) string {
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

// cloneContext 拷贝 Adapter 上下文，将 WorkDir 指向 worktree 根，Configuration 深拷贝。
// 用于源码优化的隔离执行：在 worktree 副本上操作，不污染原上下文。
func cloneContext(actx *adapter.Context, workDir string) adapter.Context {
	wt := *actx
	wt.WorkDir = workDir
	if actx.Configuration != nil {
		cfg := make(map[string]interface{}, len(actx.Configuration))
		for k, v := range actx.Configuration {
			cfg[k] = v
		}
		wt.Configuration = cfg
	}
	return wt
}

// ---- 归一化与兜底 ----

// normalizeConfig 将模型输出的配置归一化到搜索空间（类型/范围钳制，丢弃未知参数）。
func normalizeConfig(raw map[string]interface{}, space *optimizer.SearchSpace) map[string]interface{} {
	// 只保留候选明确要改的参数，未提到的参数保持系统当前值。
	//
	// 之前会把全部参数用默认值补全，导致大参数空间（如 StarRocks 890 个参数）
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

func coerceParam(v interface{}, p optimizer.Parameter) interface{} {
	switch p.Type {
	case "integer":
		n := toFloat(v)
		return int(clamp(n, p.Min, p.Max))
	case "float":
		return clamp(toFloat(v), p.Min, p.Max)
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
// 若 ACTIVE search_algorithm 策略指定 random，则用随机采样，否则用网格采样。
func (r *Runner) ruleFallback(space *optimizer.SearchSpace, n int) []map[string]interface{} {
	if r.searchAlgorithm() == "random" {
		g := optimizer.NewRandomSearch(time.Now().UnixNano())
		return g.Propose(space, n)
	}
	g := optimizer.GridSearch{}
	return g.Propose(space, n)
}

// ---- 格式化助手 ----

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

func formatSpace(space *optimizer.SearchSpace) string {
	parts := make([]string, 0, len(space.Parameters))
	for _, p := range space.Parameters {
		switch p.Type {
		case "enum":
			parts = append(parts, fmt.Sprintf("%s(enum:%s)", p.Name, strings.Join(p.Enum, "/")))
		case "integer", "float":
			parts = append(parts, fmt.Sprintf("%s(%s:%v~%v)", p.Name, p.Type, p.Min, p.Max))
		default:
			parts = append(parts, fmt.Sprintf("%s(%s)", p.Name, p.Type))
		}
	}
	return strings.Join(parts, ", ")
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

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if hi > lo && v > hi {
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
