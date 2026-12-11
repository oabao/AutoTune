package agent

import (
	"errors"
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/worker"
)

// 本文件是 LLM Runner 的 serve 分流（PR-B2，设计 C8 / F-补1 / B6）。
//
// # 为什么这里不写生命周期
//
// 「准备任务网络 → Start → 取句柄 → RunServe → defer Stop」只有**一处**实现：
// optimizer.ServeEvaluator（不变量 C10-3）。本文件只做三件事：
//
//	1. 判定本次运行用哪种模式（optimizer.ResolveEvalModeFor，与规则化引擎同一份实现）；
//	2. 把 serve 采样的三种结果翻译成本包的三种走向（计入打分 / 跳过候选 / 基线失败）；
//	3. 把采样引擎产出的可信度提示透出到本包的事件流（本包事件多一个轮次维度）。
//
// 之所以要求「同一份实现」而不是各写一份：serve 的三态语义（窗口不足 / 基础设施失败 /
// 正确性失败）在两条执行路径上必须完全一致，否则同一个候选在「有模型」与「无模型」两种
// 部署下会得到不同处置，报告不可比且极难排查。

// SetServeRunner 注入 serve 模式的采样引擎（生产实现：benchmark.NewServeEngine() 的返回值）。
//
// nil 表示不启用 serve 模式：此时即使 ResolveEvalMode 判定为 serve，也会降级回 once
// 并 emit「未注入 ServeRunner」这条接线缺陷原因，不会静默拿不到结果。
func (r *Runner) SetServeRunner(sr optimizer.ServeRunner) { r.serveRunner = sr }

// SetEvalMode 显式指定候选评价模式；传空串恢复自动判定（benchmark.ResolveEvalMode）。
//
// 组装处（controlplane）已经做过一次判定（含「分发已启用则强制 once」这条闸），
// 显式传入可保证两处判定不会因为注入时机不同而分叉。
func (r *Runner) SetEvalMode(mode benchmark.EvalMode) { r.evalMode = mode }

// resolveEvalMode 返回本次运行使用的评价模式（含降级与判定理由）。
//
// 「分发已启用」传 r.dispatcher != nil：serve 必须强制进程内执行——worker.JobSpec
// 不携带执行环境（Part A9），worker 上不存在 serve 容器。
func (r *Runner) resolveEvalMode(actx *adapter.Context) benchmark.EvalModeDecision {
	return optimizer.ResolveEvalModeFor(r.adapter, actx, r.evalMode, r.dispatcher != nil, r.serveRunner != nil)
}

// emitEvalMode 把评价模式与判定依据透出到事件流（F-补1：非 serve 必须带具体原因）。
func (r *Runner) emitEvalMode(d benchmark.EvalModeDecision) {
	if d.IsServe() {
		r.emit("experiment", "status", "EVALUATING", 0,
			"候选评价模式：serve 长驻（平台在压测客户端环境独立发压；指标 = 客户端观测的延迟/吞吐 + 平台采到的资源消耗，与基线同一口径）")
		return
	}
	reason := strings.TrimSpace(d.Reason)
	if reason == "" {
		reason = "未给出原因"
	}
	// 走 once 必须带具体原因：用户配好了 docker 环境却看到「自测量」时，
	// 只有这条 reason 能区分「能力缺失」与「配置没生效」。
	r.emit("experiment", "status", "EVALUATING", 0,
		fmt.Sprintf("候选评价模式：once 自测量（原因：%s；候选指标由被测程序自报）", reason))
}

// candidateEval 是一次候选评价的三种结果（与 optimizer.runCandidate 的语义一一对应）。
//
//	Result 非 nil            → 有可评价数据（含正确性失败：那是候选自身问题，照常计入）
//	skipReason 非空且无 Result → 跳过该候选（不静默 continue：事件里必须有可读原因）
type candidateEval struct {
	// result 是可进打分的结果。
	result *benchmark.BenchmarkResult
	// skipReason 是「为什么跳过这个候选」的可读文案。
	skipReason string
	// cause 是 skipReason 的结构化原因码（N45）；零值 = 未能归因。
	cause adapter.SkipCause
	// stage 是跳过发生的位置（APPLY / PRECHECK / MEASURE）。
	//
	// 本文件只产「测量」阶段的跳过：调用本函数时配置已经应用成功。
	stage optimizer.SkipStage
	// notes 是 serve 采样透出的数据可信度提示。
	notes []string
}

// evaluateCandidate 执行一次候选评价，分支顺序固定且不可调换：
//
//  1. serve 模式且注入了 ServeRunner → 平台独立发压（**必须在分发之前**）；
//  2. 否则走既有路径：有在线 worker 走分布式分发，否则进程内自测量。
//
// 顺序不能反：serve 模式下若先走分发，请求会被发到 worker，而 worker 上不存在 serve
// 容器，于是得到「目标起不来」的二次失败——看起来像被测程序的问题，实际是接线问题。
func (r *Runner) evaluateCandidate(actx *adapter.Context, jobID string, mode benchmark.EvalMode) candidateEval {
	if mode == benchmark.EvalModeServe && r.serveRunner != nil {
		out := r.serveEvaluation(actx)
		// 分类只在这里做一次（唯一实现 optimizer.ClassifyServeSkip）：serve 三态的
		// 分流由 ServeOutcome 的字段结构决定，不从文案猜。
		cause, stage := optimizer.ClassifyServeSkip(out)
		switch {
		case out.Err != nil:
			// 基础设施失败：跳过该候选，任务继续（不能让一个候选的容器抖动拖垮整轮优化）。
			return candidateEval{
				skipReason: fmt.Sprintf("serve 评测无法执行（跳过该候选，不是任务失败）：%v", out.Err),
				cause:      cause,
				stage:      stage,
				notes:      out.Notes,
			}
		case out.InsufficientErr != nil:
			// 数据不可比：跳过该候选。硬凑一个结果只会污染 Pareto 前沿。
			return candidateEval{
				skipReason: fmt.Sprintf("serve 采样数据不可比（跳过该候选，不是任务失败；已执行 %d 个窗口）：%v",
					out.Windows, out.InsufficientErr),
				cause: cause,
				stage: stage,
				notes: out.Notes,
			}
		}
		return candidateEval{result: out.Result, notes: out.Notes}
	}
	res, err := r.runCandidate(actx, jobID)
	if err != nil {
		// ★ N36：远端失败现在带结构化事实（worker.RemoteFailure 实现了
		// adapter.SkipCauser / warmup.Coder），所以这里只剩一件事 —— **用 Stage 选对分类器**。
		// 在此之前所有远端失败一律走 ClassifyMeasureSkip，于是一次「远端 apply 失败」
		// 会被按 measure 分类、落进错误的处置分支。
		cause, stage := classifyRemoteFailure(err)
		return candidateEval{
			skipReason: fmt.Sprintf("实验执行失败（跳过该候选）：%v", err),
			cause:      cause,
			stage:      stage,
		}
	}
	return candidateEval{result: res}
}

// evaluateSourceCandidate 评价一个**源码候选**（worktree 副本上改过源码的候选）。
//
// 与 evaluateCandidate 的两点差异，都来自「worktree 是宿主本地副本」这个事实：
//
//  1. **必须与参数候选同口径**：serve 模式下走 optimizer.ServeEvaluator。
//     否则源码候选拿到的是程序自报的 latency_ms，而基线是压测客户端产出的
//     latency_p99_ms —— 名字对不上，evaluator 的回归判定整段跳过，
//     一个明显变慢的候选会被判 VALID。源码优化出来的成果无法被证明，等于白跑。
//
//  2. **绝不走分布式分发**：worktree 只存在于宿主磁盘，远端 worker 上没有这个目录。
//     分发过去只会得到「入口文件不存在」的二次失败，看起来像候选的问题、
//     实际是接线问题。因此这里刻意不复用 runCandidate 的分发分支。
func (r *Runner) evaluateSourceCandidate(actx *adapter.Context, jobID string, mode benchmark.EvalMode) candidateEval {
	if mode == benchmark.EvalModeServe && r.serveRunner != nil {
		out := r.serveEvaluation(actx)
		// 与参数候选同一份分类实现（源码候选不是「另一套语义」）。
		cause, stage := optimizer.ClassifyServeSkip(out)
		switch {
		case out.Err != nil:
			return candidateEval{
				skipReason: fmt.Sprintf("serve 评测无法执行（跳过源码候选，不是任务失败）：%v", out.Err),
				cause:      cause,
				stage:      stage,
				notes:      out.Notes,
			}
		case out.InsufficientErr != nil:
			return candidateEval{
				skipReason: fmt.Sprintf("serve 采样数据不可比（跳过源码候选，不是任务失败；已执行 %d 个窗口）：%v",
					out.Windows, out.InsufficientErr),
				cause: cause,
				stage: stage,
				notes: out.Notes,
			}
		}
		return candidateEval{result: out.Result, notes: out.Notes}
	}
	res, err := r.runExperiment(actx, jobID)
	if err != nil {
		// 与参数候选同一处置（N36）：远端失败按它自报的 Stage 选分类器。
		cause, stage := classifyRemoteFailure(err)
		return candidateEval{
			skipReason: fmt.Sprintf("实验执行失败（跳过源码候选）：%v", err),
			cause:      cause,
			stage:      stage,
		}
	}
	return candidateEval{result: res}
}

// serveEvaluation 调用统一的 serve 执行器（生命周期不在这里，见文件头）。
func (r *Runner) serveEvaluation(actx *adapter.Context) optimizer.ServeOutcome {
	ev := optimizer.ServeEvaluator{
		Adapter: r.adapter,
		Runner:  r.serveRunner,
		// 任务 ID 的取值优先级与检查点 / 容器回收一致：显式 SetTaskID > spec.TaskID。
		// 网络名由它派生（rsi-eval-<前 12 位>），为空则不建网络（见 ServeEvaluator）。
		TaskID: r.currentTaskID(),
		// 本包事件带轮次维度：生命周期事件不属于任何轮次，固定传 0。
		Emit: func(role, typ, stage, msg string) { r.emit(role, typ, stage, 0, msg) },
	}
	return ev.Evaluate(actx, optimizer.ServeRunSpecFor(r.spec, r.workload, r.bench.Rounds(), actx))
}

// runBaselineFor 按评价模式采集基线指标。
//
// 为什么基线也必须分流：once 模式的指标由被测程序**自报**（latency_ms / memory_bytes），
// serve 模式由压测客户端**独立产出**（latency_p99_ms / error_rate / cpu_seconds），
// 两者名字与量纲都不同。基线走 once 而候选走 serve 时，baseline 里有的键在候选结果里
// 根本不存在，evaluator 的回归判定会整段跳过，明显退化的候选
// 也会被判 VALID —— 回归判定形同虚设。
func (r *Runner) runBaselineFor(actx *adapter.Context, mode benchmark.EvalMode) (map[string]float64, error) {
	means, _, err := r.runBaselineForWithStats(actx, mode)
	return means, err
}

// runBaselineForWithStats 与 runBaselineFor 同源，额外返回**每指标的采样分布**。
//
// 为什么需要分布：Evaluator 的性能退化判定已从「固定 30% 阈值」改为统计显著判定
// （D02 §9.4，Bootstrap + Welch 交叉验证），而那是**双样本**检验 ——
// 只有基线均值就做不了检验，所有候选都会退化成 PROMISING。
// 两个返回值必须来自同一次采集（同一批窗口/轮次），否则均值与分布讲的不是同一件事。
func (r *Runner) runBaselineForWithStats(actx *adapter.Context, mode benchmark.EvalMode) (map[string]float64, map[string]benchmark.MetricStats, error) {
	if mode != benchmark.EvalModeServe || r.serveRunner == nil {
		return r.runBaselineWithStats(actx)
	}
	out := r.serveEvaluation(actx)
	r.emitNotes(0, "基线", out.Notes)
	// 基线失败**必须中止任务**：没有可信基线就无法判断任何候选是否退化（回归判定、
	// 改善率全部以它为参照），因此「窗口不足」在这里也是 error，而不是跳过。
	switch {
	case out.Err != nil:
		return nil, nil, fmt.Errorf("基线采集失败: %w", out.Err)
	case out.InsufficientErr != nil:
		return nil, nil, fmt.Errorf(
			"serve 基线采样没有产出足够的有效窗口（已执行 %d 个），没有可信基线就无法判定候选是否退化: %w",
			out.Windows, out.InsufficientErr)
	case out.Result == nil:
		return nil, nil, errors.New("serve 基线采样未返回结果（接线缺陷）")
	}
	if !out.Result.Correctness.Passed {
		if reason := strings.TrimSpace(out.Result.Correctness.Reason); reason != "" {
			return nil, nil, fmt.Errorf("基线正确性校验失败: %s", reason)
		}
		return nil, nil, errors.New("基线正确性校验失败")
	}
	means := make(map[string]float64, len(out.Result.Metrics))
	for name, stats := range out.Result.Metrics {
		means[name] = stats.Mean
	}
	return means, optimizer.ExtractMetricStats(out.Result), nil
}

// emitNotes 把 serve 采样的数据可信度提示透出到事件流（超出上限时合并成一条）。
//
// 提示必须透出的理由：资源指标降级、客户端与被测未隔离都会让延迟/吞吐的可信度下降，
// 看数据的人必须知道，否则会把降级数据当精确结论用（F-补4 第 1 条事件就走这里）。
func (r *Runner) emitNotes(round int, subject string, notes []string) {
	if len(notes) == 0 {
		return
	}
	for i, note := range notes {
		if i >= agentMaxCandidateNotes {
			r.emit("experiment", "status", "EVALUATING", round, fmt.Sprintf(
				"%s 还有 %d 条数据可信度提示未展开（同类提示已合并）", subject, len(notes)-agentMaxCandidateNotes))
			return
		}
		r.emit("experiment", "status", "EVALUATING", round, fmt.Sprintf("%s数据可信度：%s", subject, note))
	}
}

// classifyRemoteFailure 按远端给出的阶段选分类器（N36 §6.4）。
//
// 这是 N36 在消费侧**唯一**的改动：分类逻辑一行没动（`Classify*Skip` 的判定顺序与
// 映射是契约），只是让「用哪个分类器」由**事实**（Stage）决定，而不是由
// 「我们只知道这是远端」决定。
//
//	Stage=apply    ⇒ ClassifyApplySkip（参数被拒 / 对账未通过 / 目标拒绝取值）
//	Stage=measure  ⇒ ClassifyMeasureSkip（候选 panic / 窗口不足 / 基础设施）
//	Stage 未知     ⇒ ClassifyMeasureSkip —— **今天的行为**，旧 worker 走这一条
//
// 未知一律走 measure 而不是「猜一个」：旧 worker 的报告里没有任何阶段信息，
// 猜 apply 会把一次测量期崩溃归成「换候选」，方向指反。
func classifyRemoteFailure(err error) (adapter.SkipCause, optimizer.SkipStage) {
	var denied *adapter.AdmissionRejection
	if errors.As(err, &denied) {
		return denied.SkipCause(), optimizer.SkipStageAdmission
	}
	if rf, ok := worker.RemoteFailureOf(err); ok {
		switch rf.FailureStage() {
		case worker.FailureStageApply:
			return optimizer.ClassifyApplySkip(err, nil), optimizer.SkipStageApply
		case worker.FailureStageMeasure:
			return optimizer.ClassifyMeasureSkip(err), optimizer.SkipStageMeasure
		}
	}
	return optimizer.ClassifyMeasureSkip(err), optimizer.SkipStageMeasure
}
