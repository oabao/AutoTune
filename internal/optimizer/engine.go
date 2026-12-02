package optimizer

import (
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/knowledge"
)

// Report 是优化报告（plan.md §9.4 MVP 验收输出）。
type Report struct {
	Goal                *Goal                 `json:"goal"`
	Baseline            map[string]float64    `json:"baseline"`
	Candidates          []*EvaluatedCandidate `json:"candidates"`
	ParetoFront         []*EvaluatedCandidate `json:"pareto_front"`
	Improvement         map[string]float64    `json:"improvement"` // 最优候选相对基线的改善率
	ClassificationCount map[string]int        `json:"classification_count"`
}

// BenchRunner 是「候选评价执行」的 seam：由 controlplane 注入分布式分发实现，
// 默认（nil）走进程内 benchmark.Engine.RunBenchmark。optimizer 不 import worker，
// 接口只用 adapter/benchmark 类型，保持依赖方向干净。
type BenchRunner interface {
	Run(actx *adapter.Context, spec benchmark.RunSpec) (*benchmark.BenchmarkResult, error)
}

// Engine 是 Optimization Engine 编排（D02 §6.2 协作流程的规则化实现）。
type Engine struct {
	adapter     adapter.Adapter
	benchmark   *benchmark.Engine
	searcher    Searcher
	workload    benchmark.Workload
	spec        benchmark.RunSpec
	store       *knowledge.Store // 可选：实验后自动沉淀知识
	observer    Observer         // 可选：进度事件观察者
	benchRunner BenchRunner      // 可选：候选评价分布式执行 seam（nil=进程内）

	// rollback 累计本次运行对用户工程文件的回滚情况（结束时统一告知用户）。
	rollback adapter.RollbackTracker
}

// NewEngine 创建优化引擎。
func NewEngine(a adapter.Adapter, be *benchmark.Engine, s Searcher, wl benchmark.Workload, spec benchmark.RunSpec) *Engine {
	return &Engine{adapter: a, benchmark: be, searcher: s, workload: wl, spec: spec}
}

// SetBenchRunner 注入候选评价执行 seam（分布式分发）；nil 表示进程内执行。
func (e *Engine) SetBenchRunner(br BenchRunner) {
	e.benchRunner = br
}

// runCandidate 执行一次候选评价：有 benchRunner 走注入通道，否则进程内。
func (e *Engine) runCandidate(actx *adapter.Context) (*benchmark.BenchmarkResult, error) {
	if e.benchRunner != nil {
		return e.benchRunner.Run(actx, e.spec)
	}
	return e.benchmark.RunBenchmark(e.adapter, actx, e.workload, e.spec)
}

// SetKnowledgeStore 注入知识库，使实验完成后自动沉淀知识（D05 §11，plan.md §10.3）。
func (e *Engine) SetKnowledgeStore(s *knowledge.Store) {
	e.store = s
}

// SetObserver 注入进度事件观察者，用于 Control Plane 实时反馈。
func (e *Engine) SetObserver(o Observer) {
	e.observer = o
}

// emit 在观察者存在时回调一个进度事件。
func (e *Engine) emit(role, typ, stage, msg string) {
	if e.observer != nil {
		e.observer(Event{Role: role, Type: typ, Stage: stage, Message: msg})
	}
}

// Run 执行完整优化闭环（plan.md §9.4 MVP 8 步）。
//
// 目标 → 基线 → 发现参数 → 构建搜索空间 → 生成候选 → 实验 → 评价 → Pareto → 报告。
func (e *Engine) Run(goal *Goal, actx *adapter.Context) (*Report, error) {
	if err := goal.Validate(); err != nil {
		return nil, err
	}

	// 并发安全：Adapters 是进程级单例，「apply → 实验 → rollback」依赖实例上的快照
	// （snapshot / tomlBackups）。同一实例上的两个任务并发时会互相清快照，导致工程文件
	// 静默污染。这里按**适配器实例**加锁串行该临界区（不同语言的适配器仍并行）。
	// 注册最早 → 最后执行，保证「先回滚、再放锁」。
	unlock := adapter.LockAdapter(e.adapter)
	defer unlock()

	// 兜底回滚（D03 §3.3 原则二安全阀）：适配器可能把候选配置写进用户工程文件
	// （如 Rust 改写 Cargo.toml 的 [profile.release]），运行结束必须恢复原样。
	// 放在最前面注册 → 覆盖正常完成/返回错误/panic 全部退出路径。
	// LIFO：先回滚，再由 reportRollback 把结果作为一条系统事件告知用户。
	e.rollback.Reset()
	defer e.reportRollback()
	defer e.rollback.Rollback(e.adapter, actx)

	// 1. 分析程序 + 发现参数（D07 §3.3）。
	e.emit("planner", "status", "DISCOVERING", "正在分析程序并发现可调参数…")
	program, err := AnalyzeProgram(e.adapter, actx)
	if err != nil {
		return nil, err
	}
	e.emit("planner", "status", "DISCOVERING", fmt.Sprintf("程序分析完成：语言=%s，发现 %d 个可调参数", program.Language, len(program.Parameters)))

	// 2. 采集基线（D02 §7.1 阶段一 Baseline）。
	e.emit("experiment", "status", "BASELINING", "开始采集基线指标…")
	baseline, err := e.runBaseline(actx)
	if err != nil {
		return nil, err
	}
	e.emit("experiment", "status", "BASELINING", fmt.Sprintf("基线采集完成：%s", formatMetrics(baseline)))

	// 3. 构建搜索空间。
	space, err := BuildSpace(program.Parameters)
	if err != nil {
		return nil, err
	}
	if len(space.Parameters) == 0 {
		return nil, fmt.Errorf("未发现可调参数")
	}

	// 4. 生成候选（去重）。
	configs := Dedup(e.searcher.Propose(space, goal.MaxExperiments))
	e.emit("optimizer", "candidate", "OPTIMIZING", fmt.Sprintf("生成 %d 个候选配置", len(configs)))

	// 5. 执行实验 + 评价（D02 §9.2 评价六步前三步）。
	cm := NewCandidateManager()
	var evals []*EvaluatedCandidate
	for _, cfg := range configs {
		// 应用候选配置（幂等覆盖）。检查结构化结果状态，失败则跳过该候选。
		applied, err := e.adapter.ApplyConfiguration(actx, cfg)
		if err != nil || (applied != nil && applied.Status != adapter.StatusSuccess) {
			// 应用失败也要回滚：适配器可能在报告失败前已经动过工程文件。
			e.rollback.Rollback(e.adapter, actx)
			continue
		}
		// 执行 Benchmark（多轮 + 正确性前后检查）。
		res, err := e.runCandidate(actx)
		if err != nil {
			e.rollback.Rollback(e.adapter, actx)
			continue // 基础设施失败，跳过该候选
		}
		c := cm.Add(cfg, "")
		ev := Evaluate(res, baseline, goal)
		evals = append(evals, &EvaluatedCandidate{Candidate: c, Evaluation: ev})
		e.emit("evaluator", "evaluation", "EVALUATING", fmt.Sprintf("候选 %s 评价完成：%s（%s）", shortID(c.ID), ev.Classification, formatMetrics(ev.Metrics)))
		// 评价完即回滚：下一个候选必须从干净的工程状态出发，否则基线不可信。
		e.rollback.Rollback(e.adapter, actx)
	}

	// 6. Pareto Front（对通过正确性/约束/性能的候选做非支配排序）。
	var valid []*EvaluatedCandidate
	for _, ev := range evals {
		if ev.Evaluation.Classification == ClassValid {
			ev.Evaluation.Classification = ClassDominated // 默认被支配，进入 front 的改 PARETO_OPTIMAL
			valid = append(valid, ev)
		}
	}
	front := ParetoFront(valid, goal.Minimize)
	for _, f := range front {
		f.Evaluation.Classification = ClassParetoOptimal
	}

	// 7. 知识自动沉淀（D05 §11，在 Pareto 排序后使用最终分类，避免被支配候选误记为有效）。
	if e.store != nil {
		for _, ev := range evals {
			for _, k := range knowledge.ExtractKnowledge(knowledge.ExperimentOutcome{
				ExperimentID:   e.spec.ExperimentID,
				CandidateID:    ev.Candidate.ID,
				Classification: ev.Evaluation.Classification,
				Config:         ev.Candidate.Config,
				Metrics:        ev.Evaluation.Metrics,
				Language:       program.Language,
			}) {
				_ = e.store.Create(k)
			}
		}
	}

	// 8. 报告。
	return BuildReport(goal, baseline, evals, front), nil
}

// reportRollback 把本次运行的工程文件回滚情况汇总成一条系统事件告知用户。
//
// 只在「确实恢复了文件」或「回滚失败」时发事件；回滚失败只告警，不影响优化结果。
func (e *Engine) reportRollback() {
	if msg := e.rollback.Message(); msg != "" {
		e.emit("system", "status", "EVALUATING", msg)
	}
}

// runBaseline 采集基线指标（默认配置下多轮 Benchmark）。
func (e *Engine) runBaseline(actx *adapter.Context) (map[string]float64, error) {
	res, err := e.benchmark.RunBenchmark(e.adapter, actx, e.workload, e.spec)
	if err != nil {
		return nil, fmt.Errorf("基线采集失败: %w", err)
	}
	if !res.Correctness.Passed {
		if reason := strings.TrimSpace(res.Correctness.Reason); reason != "" {
			return nil, fmt.Errorf("基线正确性校验失败: %s", reason)
		}
		return nil, fmt.Errorf("基线正确性校验失败")
	}
	return extractMeans(res), nil
}

// BuildReport 组装优化报告（目标/基线/候选/Pareto/改善率/分类计数）。
// 供规则化 Engine 与 LLM Agent Runner 复用。
func BuildReport(goal *Goal, baseline map[string]float64, evals, front []*EvaluatedCandidate) *Report {
	report := &Report{
		Goal:                goal,
		Baseline:            baseline,
		Candidates:          evals,
		ParetoFront:         front,
		Improvement:         make(map[string]float64),
		ClassificationCount: make(map[string]int),
	}
	for _, ev := range evals {
		report.ClassificationCount[ev.Evaluation.Classification]++
	}
	// 改善率：对每个 minimize 目标，取 Pareto Front 中该目标的最优值。
	for _, m := range goal.Minimize {
		base, ok := baseline[m]
		if !ok {
			continue
		}
		best := base
		for _, f := range front {
			if v, ok := f.Evaluation.Metrics[m]; ok && v < best {
				best = v
			}
		}
		if base != 0 {
			report.Improvement[m] = (base - best) / base
		} else {
			report.Improvement[m] = 0
		}
	}
	return report
}

// formatMetrics 将指标映射格式化为紧凑的 "k=v, k=v" 字符串（用于事件消息）。
func formatMetrics(m map[string]float64) string {
	if len(m) == 0 {
		return "(无指标)"
	}
	parts := make([]string, 0, len(m))
	for k, v := range m {
		parts = append(parts, fmt.Sprintf("%s=%.3f", k, v))
	}
	return strings.Join(parts, ", ")
}

// shortID 截取 ID 前缀用于日志/事件消息展示。
func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}
