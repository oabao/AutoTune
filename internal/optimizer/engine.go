package optimizer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/knowledge"
)

// Report 是优化报告（plan.md §9.4 MVP 验收输出）。
type Report struct {
	// Knowledge extraction consumes the discovery and benchmark identities of this run.
	PriorContext        knowledge.PriorContext `json:"-"`
	ExperimentID        string                 `json:"-"`
	Goal                *Goal                  `json:"goal"`
	Baseline            map[string]float64     `json:"baseline"`
	Candidates          []*EvaluatedCandidate  `json:"candidates"`
	ParetoFront         []*EvaluatedCandidate  `json:"pareto_front"`
	Improvement         map[string]float64     `json:"improvement"` // 最优候选相对基线的改善率
	ClassificationCount map[string]int         `json:"classification_count"`

	// PracticalEffects 是本次判定**实际生效**的指标门槛表（指标名 → 比例），
	// 含回落到平台缺省的指标（由 (*Goal).EffectivePracticalEffects 解算）。
	//
	// # 为什么报告里必须有它
	//
	// 报告里的 Goal 是**用户原样提交**的那份（里面没有阈值：用户端未开放声明，
	// 见 Goal.PracticalEffects 的注释）。于是只看报告无法回答「这批候选是按什么
	// 门槛判的」—— 而阈值是运行时从 Adapter Manifest 派生的，Adapter 升级一次，
	// 同一份数据重算得出的分类就可能不同。把它记在报告里，判定结论才自证：
	// 同一个 VALID/REGRESSION 背后用的是哪个数，一目了然。
	//
	// 字段名与 Goal.PracticalEffects、回放工件的 practical_effects 保持一致，
	// 三者是同一件事的三个视角：输入契约 / 生效快照 / 历史快照。
	PracticalEffects map[string]float64 `json:"practical_effects,omitempty"`

	// QualificationsDisqualified 是**因资格被剥夺而没有进入 Pareto 前沿**的候选数。
	//
	// 语义：`Qualified()==false` 的候选数，**任一来源**（依赖门禁的
	// DEPENDENCY_*、回滚核验的 ROLLBACK_*）。不按码逐个统计 —— 对下游
	// （报告读者 / 回放评估）而言「这份数据不可用」是同一件事，
	// 而按码统计会诱使下游只处理它认识的那几个码。
	//
	// # 为什么报告里必须有它（T06）
	//
	// 被剥夺的候选不进前沿 ⇒ `Improvement` 为空 ⇒ 下游（回放）会把
	// 「**无法评价**」读成「**评价为退化**」，进而按一条假结论降级策略。
	// 报告必须能自己回答「前沿为什么是空的」：是候选都退化，还是数据不可用。
	//
	// 与 §4.3.1 的全阻断中止是**并列**关系，不是替代：
	//
	//	全阻断          ⇒ **测量前**跳过 ⇒ 没有数据 ⇒ 中止任务、不产出报告
	//	资格剥夺（本字段）⇒ **评价后**过滤 ⇒ 有数据但不可用 ⇒ 报告照出、计数记录
	//
	// 混在一起会让「什么都没测」与「测了但数据不可用」再次不可区分。
	QualificationsDisqualified int `json:"qualifications_disqualified,omitempty"`

	// Skips / SkipCounts / SkipsTotal 是「测量前跳过」的三份记录（N45）。
	//
	// # 为什么三者同时存在
	//
	//	Skips      —— 明细：哪一组参数、什么原因（APPLY/PRECHECK/MEASURE）、原文
	//	SkipCounts —— 按码计数：一眼看出「3 个没测，其中 2 个是平台要修的」
	//	SkipsTotal —— 一个数：给只关心「测了几个」的下游用
	//
	// 三者由 AttachSkips 一次写死，**不许分别赋值**：不相等就是 bug。
	//
	// # 与 QualificationsDisqualified 的关系：按构造互斥
	//
	// 被跳过的候选从不进入 evals（跳过发生在评价之前），所以本字段数不到它们，
	// 反之亦然。于是「预算 8、报告 5 个候选」这件事有了会计恒等式：
	//
	//	MaxExperiments = len(Candidates) + SkipsTotal + 从未生成候选
	//
	// 前两项都在报告里，第三项由事件流解释（每轮上限 / 轮数 / 去重）。
	//
	// # nil 与 [] 的区别（下游禁止用 len()==0 判断）
	//
	//	nil（字段缺失）—— 这份报告**没有记录过**跳过（历史工件），结论是「不知道」
	//	[]              —— 记录过，且**确实一个都没跳过**
	//
	// 两者结论相反。多数字段带 omitempty，所以空切片会被省略 —— 这正是为什么
	// 「知不知道」必须由一个显式的状态位表达（controlplane 侧 skips_status）。
	//
	// # SkipCounts 只列**出现过**的码（与收口事件刻意不对称）
	//
	// 某个码计数为 0 时它的键**不出现**，不是 `"": 0`：本字段是**可复算**的，
	// `Σ SkipCounts == SkipsTotal` 是硬不变量，而塞一个零值底会让「哪些码真的
	// 出现过」这个集合不可信。收口事件（SkipSummaryLine）相反 —— 那里「未归因 0 个」
	// 必须写出来，因为事件是一次性的，漏了就再也看不到。
	//
	//	事件回答「归因链有没有断」；报告回答「断在哪」。
	//
	// ⚠️ 别把这两处「统一」：统一任何一个方向都会丢掉上面某一条区分。
	Skips      []SkipRecord   `json:"skips,omitempty"`
	SkipCounts map[string]int `json:"skip_counts,omitempty"`
	SkipsTotal int            `json:"skips_total,omitempty"`
}

// BenchRunner 是「候选评价执行」的 seam：由 controlplane 注入分布式分发实现，
// 默认（nil）走进程内 benchmark.Engine.RunBenchmark。optimizer 不 import worker，
// 接口只用 adapter/benchmark 类型，保持依赖方向干净。
type BenchRunner interface {
	Run(actx *adapter.Context, spec benchmark.RunSpec) (*benchmark.BenchmarkResult, error)
}

// ServeRunner 是 serve 模式候选评价的 seam：由调用方注入 benchmark 层的 serve 采样引擎
// （生产实现就是 benchmark.NewServeEngine() 返回的 *benchmark.Engine）。
//
// # 为什么签名与 *benchmark.Engine.RunServe 逐字一致
//
// 设计 C8 写的是 `RunServe(ctx, actx, spec benchmark.ServeEvalSpec) (*benchmark.ServeRun, error)`，
// 但那两个类型在实现里并不存在：真实入参是「adapter + ctx + 已启动的 serve 句柄 +
// ServeRunSpec」，真实出参是 ServeRunSummary。为了不丢失设计 C8 的意图、又避免造出两套
// 并存的模型（两套模型必然分裂），这里按**真实签名**定义 seam，并用下面的编译期断言
// 把它长期钉在 benchmark.Engine 上：RunServe 一旦改签名，本包立刻编译失败，
// 而不是等到运行期才发现注入的实现不满足接口。
//
// # 为什么入参里有 adapter 与 serve 句柄
//
// serve 采样需要「在压测客户端环境发压」+「读被测容器的资源计数」，两者都只能由
// benchmark 层经 adapter 与句柄完成。句柄由 optimizer 收口（Start / Stop 都在这里），
// 作为入参传入后实现**不创建也不销毁**任何目标（不变量 C10-3：生命周期只有一个收口点）。
//
// # 与 BenchRunner 互斥
//
// serve 模式自己起目标与压测客户端，而 worker 分发的请求不携带执行环境，
// 静默把 serve 请求丢给 worker 只会得到「worker 上没有 serve 容器」的二次失败。
// 因此 runCandidate 的分支顺序是 serve → 分布式 → 进程内，不可调换。
type ServeRunner interface {
	RunServe(ctx context.Context, a adapter.Adapter, actx *adapter.Context, h *adapter.ServeHandle,
		spec benchmark.ServeRunSpec) (*benchmark.ServeRunSummary, error)
}

// serveRunnerIsBenchmarkEngine 是 seam 与真实实现的编译期一致性断言（理由见 ServeRunner）。
var _ ServeRunner = (*benchmark.Engine)(nil)

// optimizer 侧追加的两条「走 once」的原因。
//
// benchmark/mode.go 的五条覆盖「能力 / 配置不满足」，这两条覆盖「调用方显式指定」与
// 「接线缺陷」。F-补1 的核心诉求是：只要判定结果不是 serve，就必须说清**具体是哪一条**，
// 否则用户配好了 docker 环境却看到「自测量」时无从判断是能力缺失还是配置没生效。
const (
	// ReasonEvalModeForced 表示调用方显式指定了 once（没有走自动判定）。
	ReasonEvalModeForced = "调用方显式指定 once 自测量（未走 serve 自动判定）"
	// ReasonNoServeRunner 表示已判定为 serve 但没注入 ServeRunner。
	ReasonNoServeRunner = "已判定为 serve 模式但未注入 ServeRunner（接线缺陷，已回退 once）"
)

// maxCandidateNotes 是单个候选最多展开的数据可信度提示条数。
//
// 上限的理由：serve 采样会为每个失败窗口产出一条提示，逐条展开会把事件流刷满，
// 而同类原因对用户的可操作性完全相同（剩余条数会合并成一条说明）。
const maxCandidateNotes = 5

// Engine 是 Optimization Engine 编排（D02 §6.2 协作流程的规则化实现）。
type Engine struct {
	contract    adapter.FrozenContract
	Admission   *adapter.AdmissionMonitor
	adapter     adapter.Adapter
	benchmark   *benchmark.Engine
	searcher    Searcher
	workload    benchmark.Workload
	spec        benchmark.RunSpec
	store       *knowledge.Store // 可选：实验后自动沉淀知识
	observer    Observer         // 可选：进度事件观察者
	benchRunner BenchRunner      // 可选：候选评价分布式执行 seam（nil=进程内）
	serveRunner ServeRunner      // 可选：serve 模式候选评价 seam（nil=不启用 serve 模式）

	// evalMode 是调用方显式指定的评价模式；空串表示自动判定（benchmark.ResolveEvalMode）。
	//
	// 用空串而不是再加一个 bool：空串天然是「没指定」的零值，Engine 的所有构造方式
	// （NewEngine / 结构体字面量）都会落到自动判定上，不会因为少调用一个 setter
	// 就静默停在 once。
	evalMode benchmark.EvalMode

	// rollback 累计本次运行对用户工程文件的回滚情况（结束时统一告知用户）。
	rollback adapter.RollbackTracker

	// depPolicy 是依赖门禁的策略位（P1-3 T03）。零值 = 宽松。
	//
	// 为什么字段而不是构造参数：零值就是正确缺省（宽松、可运行、如实标注），
	// 所有构造方式（NewEngine / 结构体字面量 / 回放）都自动落到它上面，
	// 不会因为少调一个 setter 就静默变成严格模式 —— 严格是调用方显式立场。
	depPolicy adapter.DependencyPolicy

	// pinnedPracticalEffects 是本次运行**必须沿用**的指标门槛表（回放专用）；
	// nil/空 = 按当前 Adapter 声明解算（在线路径的行为，与未加此字段前完全一致）。
	//
	// 存在的理由：回放的语义是「可复现地重放历史判定」。阈值是运行时从 Adapter
	// Manifest 派生的，Adapter 版本一变（有人改了 manifest 里的阈值），同一个工件
	// 重放就会得出不同判定 —— 那样回放只剩「可重跑」，不再「可复现」。
	// 由回放执行器用工件里的历史生效值注入（SetPinnedPracticalEffects）。
	pinnedPracticalEffects map[string]float64
}

// NewEngine 创建优化引擎。
func NewEngine(a adapter.Adapter, be *benchmark.Engine, s Searcher, wl benchmark.Workload, spec benchmark.RunSpec, frozen ...adapter.FrozenContract) *Engine {
	return &Engine{adapter: a, benchmark: be, searcher: s, workload: wl, spec: spec, contract: adapter.TaskContract(frozen), Admission: &adapter.AdmissionMonitor{}}
}

func (e *Engine) admit(role string, req adapter.GateRequest) *adapter.AdmissionRejection {
	return e.Admission.Check(role, req)
}

// SetBenchRunner 注入候选评价执行 seam（分布式分发）；nil 表示进程内执行。
func (e *Engine) SetBenchRunner(br BenchRunner) {
	e.benchRunner = br
}

// SetServeRunner 注入 serve 模式的候选评价 seam；nil 表示不启用 serve 模式。
//
// 注入 nil 之后即使自动判定得到 serve，引擎也会回退 once 并 emit 原因
// （ReasonNoServeRunner），不会静默拿不到结果——「判定成功但没接线」必须是可见的。
func (e *Engine) SetServeRunner(sr ServeRunner) {
	e.serveRunner = sr
}

// SetEvalMode 显式指定候选评价模式；传空串恢复自动判定（benchmark.ResolveEvalMode）。
//
// 为什么允许显式指定：组装处可能已经做过同一套判定（能力 + 配置 + 分发闸），
// 引擎再判一次会得到同一结论但多一条理由来源，显式传入可以让两处判定不会因为
// benchRunner 注入时机不同而分叉。
func (e *Engine) SetEvalMode(mode benchmark.EvalMode) {
	e.evalMode = mode
}

// resolveEvalMode 解析本次运行使用的候选评价模式（含降级与判定理由）。
//
// 三种来源，优先级从高到低：
//  1. 调用方显式 SetEvalMode（含「显式要求 once」这条用户可读原因）；
//  2. 自动判定 benchmark.ResolveEvalMode（能力声明 + runtime 是否容器 + 分发闸）；
//  3. 降级：判定为 serve 但没注入 ServeRunner → 记成接线缺陷并回退 once。
//
// 「分发已启用」这一条直接复用 `benchRunner != nil`：serve 必须强制进程内执行
// （分发请求不携带执行环境），这既是 ResolveEvalMode 的第四道闸，也是本包的既有事实。
func (e *Engine) resolveEvalMode(actx *adapter.Context) benchmark.EvalModeDecision {
	// 判定逻辑收敛在 ResolveEvalModeFor（agent 包的 LLM Runner 用同一份）：两处各写一份
	// 必然在「判定 serve 但没注入 runner」这类边缘分支上漂移，而漂移的后果是
	// 「判定 serve 却按 once 跑」——指标名与量纲全不同，报告看起来正常但完全不可比。
	//
	// 「分发已启用」直接复用 `benchRunner != nil`：serve 必须强制进程内执行
	// （分发请求不携带执行环境，worker 上不存在 serve 容器）。
	return ResolveEvalModeFor(e.adapter, actx, e.evalMode, e.benchRunner != nil, e.serveRunner != nil)
}

// emitEvalMode 把本次的评价模式与判定依据透出到事件流（F-补1）。
func (e *Engine) emitEvalMode(d benchmark.EvalModeDecision) {
	if d.IsServe() {
		e.emit("experiment", "status", "EVALUATING",
			"候选评价模式：serve 长驻（平台在压测客户端环境独立发压；指标 = 客户端观测的延迟/吞吐 + 平台采到的资源消耗，与基线同一口径）")
		return
	}
	reason := strings.TrimSpace(d.Reason)
	if reason == "" {
		reason = "未给出原因"
	}
	// 走 once 必须带具体原因：用户配好了 docker 环境却看到「自测量」时，
	// 只有这条 reason 能区分「能力缺失」与「配置没生效」。
	e.emit("experiment", "status", "EVALUATING",
		fmt.Sprintf("候选评价模式：once 自测量（原因：%s；候选指标由被测程序自报）", reason))
}

// candidateRun 是一次候选评价的执行结果（三态）。
//
// 为什么不是 (result, error) 两态：serve 模式下有三种结果必须区别对待，混淆任意两种
// 都会产生用户可见的错误行为——
//
//	有效窗口不足（ErrInsufficientWindows）→ **跳过该候选**，任务继续。它表示「这批数据
//	    不可比」而不是「平台坏了」；当成任务失败会让一个候选的压测客户端抖动拖垮整轮优化。
//	基础设施失败（窗口数 <3 / 句柄为空 / 无压测能力 / 目标不可达 / 采样中途不健康）→ 跳过该候选。
//	CORRECTNESS_FAILED → **计入打分**。候选自己算错了，交给 Evaluate 判 INVALID 后照常
//	    进报告；丢掉它就等于把「哪个候选算错了」这条结论一起抹掉。
type candidateRun struct {
	// result 非 nil 表示有可评价数据（正确性失败的结果也算有数据）。
	result *benchmark.BenchmarkResult
	// skipReason 非空表示本候选不进打分，且该文案可直接进事件（不静默 continue）。
	skipReason string
	// skipCause 是 skipReason 的**结构化原因码**（N45）。零值 = 未能归因。
	//
	// 与 skipReason 并列而不是塞进文案：下游要按码判断「重跑有没有用」，
	// 而人手要看原文。两者一旦合成一个字符串，就回到「从文案猜」。
	skipCause adapter.SkipCause
	// notes 是 serve 采样透出的数据可信度提示（资源指标降级 / 环境未隔离等）。
	notes []string
}

// runCandidate 执行一次候选评价，分支顺序固定且不可调换：
//
//  1. serve 模式且注入了 ServeRunner → 平台独立发压（serve 采样）；
//  2. 注入了 BenchRunner → 分布式分发（既有）；
//  3. 否则 → 进程内 RunBenchmark（既有）。
//
// 顺序不能反：serve 模式下若先走分发，请求会被发到 worker，而 worker 上不存在 serve
// 容器（分发请求不携带执行环境），于是得到「目标起不来」的二次失败——
// 它看起来像被测程序的问题，实际是接线问题，排障成本极高。
func (e *Engine) runCandidate(actx *adapter.Context, mode benchmark.EvalMode) candidateRun {
	if mode == benchmark.EvalModeServe && e.serveRunner != nil {
		outcome := e.runServeEvaluation(actx)
		// 分类只在这里做一次（唯一实现见 skip_classify.go）：serve 三态的分流由
		// ServeOutcome 的字段结构决定，不从文案猜。
		cause, _ := ClassifyServeSkip(outcome)
		switch {
		case outcome.Err != nil:
			// 基础设施失败：跳过该候选，任务继续。
			return candidateRun{
				skipReason: fmt.Sprintf("serve 评测无法执行（跳过该候选，不是任务失败）：%v", outcome.Err),
				skipCause:  cause,
				notes:      outcome.Notes,
			}
		case outcome.InsufficientErr != nil:
			// 数据不可比：跳过该候选，任务继续。硬凑一个结果只会污染 Pareto 前沿。
			return candidateRun{
				skipReason: fmt.Sprintf("serve 采样数据不可比（跳过该候选，不是任务失败；已执行 %d 个窗口）：%v",
					outcome.Windows, outcome.InsufficientErr),
				skipCause: cause,
				notes:     outcome.Notes,
			}
		}
		return candidateRun{result: outcome.Result, notes: outcome.Notes}
	}
	if e.benchRunner != nil {
		res, err := e.benchRunner.Run(actx, e.spec)
		if err != nil {
			// 分布式路径的错误到不了结构化的码（跨进程只传了字符串），会落未知。
			return candidateRun{
				skipReason: fmt.Sprintf("分布式候选评价失败（跳过该候选）：%v", err),
				skipCause:  ClassifyMeasureSkip(err),
			}
		}
		return candidateRun{result: res}
	}
	res, err := e.benchmark.RunBenchmark(e.adapter, actx, e.workload, e.spec)
	if err != nil {
		return candidateRun{
			skipReason: fmt.Sprintf("候选实验执行失败（跳过该候选）：%v", err),
			skipCause:  ClassifyMeasureSkip(err),
		}
	}
	return candidateRun{result: res}
}

// runServeEvaluation 执行一次 serve 评测，是 serve 路径**唯一**的执行入口。
//
// 为什么候选与基线都走它：serve 模式下基线必须与候选同口径（同一套指标名与量纲），
// 否则回归判定会因为「候选指标在基线里不存在」而整段失效（详见 runBaseline 注释）。
// 把两者收在同一个函数里，也顺带保证了「serve 生命周期只有一个 defer」这条不变量
// 不会被第二个调用点破坏。
//
// 生命周期（不变量 C10-3）：Start 之后唯一的 defer Stop 就在本函数里，
// 成功 / 正确性失败 / 窗口不足 / 基础设施失败的全部退出路径都经过它，不写第二套清理分支。
//
// 前置条件：调用方必须保证 serveRunner 非 nil（两个调用点都已在模式判定里保证），
// 本函数不再重复判空——重复判空只会把「模式判定漏了接线」这件事藏起来。
func (e *Engine) runServeEvaluation(actx *adapter.Context) ServeOutcome {
	// 编排本身只有一处实现（serve_evaluator.go）：agent 包的 LLM Runner 走的是同一个
	// ServeEvaluator，因此「网络准备 / Start / 取句柄 / 三态区分 / defer Stop」不会被写第二遍
	// （不变量 C10-3）。本方法只负责把本引擎的依赖与事件出口递进去。
	ev := ServeEvaluator{
		Adapter: e.adapter,
		Runner:  e.serveRunner,
		TaskID:  e.spec.TaskID,
		Emit:    e.emit,
	}
	return ev.Evaluate(actx, ServeRunSpecFor(e.spec, e.workload, e.benchmark.Rounds(), actx))
}

// serveRunSpec 把本次任务的既有输入翻译成 serve 采样的输入。
//
// 字段拼装本身在 ServeRunSpecFor（两条执行路径共用同一份），这里只补齐本引擎的
// 「轮次 / 负载」来源：一处漏字段的典型后果是「容器客户端被当成本机、打 127.0.0.1」，
// 而这种错在数据上看不出来（延迟还挺好），所以拼装只允许有一个实现。
func (e *Engine) serveRunSpec(actx *adapter.Context) benchmark.ServeRunSpec {
	return ServeRunSpecFor(e.spec, e.workload, e.benchmark.Rounds(), actx)
}

// summaryWindows 取实际执行的采样窗口数（summary 为 nil 时 0）。
func summaryWindows(s *benchmark.ServeRunSummary) int {
	if s == nil {
		return 0
	}
	return s.Windows
}

// summaryNotes 取数据可信度提示（summary 为 nil 时 nil）。
func summaryNotes(s *benchmark.ServeRunSummary) []string {
	if s == nil {
		return nil
	}
	return s.Degraded
}

// resultMessage 取适配器结果里的可读失败原因（取不到时给兜底文案，避免事件里出现空括号）。
func resultMessage(r *adapter.Result) string {
	if r == nil {
		return "适配器返回了空结果"
	}
	if msg := strings.TrimSpace(r.Error); msg != "" {
		return msg
	}
	if msg, ok := r.Data["error"].(string); ok && strings.TrimSpace(msg) != "" {
		return msg
	}
	return fmt.Sprintf("适配器报告状态 %s（未给出原因）", r.Status)
}

// correctnessHint 取正确性失败的可读原因（空则兜底，避免事件里出现「（）」）。
func correctnessHint(res *benchmark.BenchmarkResult) string {
	if res != nil {
		if reason := strings.TrimSpace(res.Correctness.Reason); reason != "" {
			return reason
		}
	}
	return "未给出原因"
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

// SetPracticalEffectsPinned 注入「本次运行必须沿用」的指标门槛表（**回放专用**）。
//
// 非空时它**优先于** Adapter Manifest 的声明：Run 会把它当作生效门槛，来源标成
// OriginReplayArtifact（reason / 事件流都写「回放工件记录」）。
// 传 nil 或空 = 解除钉住，行为回到「按当前 Adapter 声明解算」（在线路径就是这样）。
//
// 深拷贝并只保留 >0 的值：
//   - 深拷贝是因为调用方传的是工件里的 map，引擎不该持有它的引用（回放期间工件
//     可能被别的 goroutine 读取，共享可变 map 是脏读隐患）；
//   - 过滤非法值是为了与 practicalEffectFor 的口径一致（<=0 视为未记录，
//     走平台缺省而不是「任何变化都有意义」）。
func (e *Engine) SetPracticalEffectsPinned(pinned map[string]float64) {
	if len(pinned) == 0 {
		e.pinnedPracticalEffects = nil
		return
	}
	out := make(map[string]float64, len(pinned))
	for k, v := range pinned {
		if v > 0 && k != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		e.pinnedPracticalEffects = nil
		return
	}
	e.pinnedPracticalEffects = out
}

// resolvePracticalEffects 解算本次运行生效的门槛表与来源标签。
//
// 优先级固定为：**注入的钉住值 > 当前 Adapter 声明**。
//
// 返回 (declared, origin)：declared 交给 goal.WithPracticalEffectsFrom，
// origin 进事件文案与 reason 的来源标注（空 = 走「声明 / 平台缺省」的默认判定）。
func (e *Engine) resolvePracticalEffects() (map[string]float64, string) {
	if len(e.pinnedPracticalEffects) > 0 {
		return e.pinnedPracticalEffects, OriginReplayArtifact
	}
	return e.adapter.Describe().PracticalEffects(), ""
}

// requireSamplable 校验规则采样在给定搜索空间上**至少能产出一个候选**（N45-g）。
//
// # 为什么这条校验存在
//
// 规则化路径（controlplane 的「未启用模型，使用规则化搜索」）是**活的生产分支**，
// 不是降级路径。它只能用 grid/random 生成候选，而这两个采样器只能为「有取值域」的
// 参数产出一个有依据的值。对「配置中心式」目标（只给参数名 → 当前值，没有边界），
// 旧实现在这里把全部数值参数写成 0 并照常下发 —— 那是**主动把错值写进目标**。
//
// 修复后这些参数不可采样，于是本函数把「这条路径在这个目标上跑不了」变成一句
// 明确的话，而不是一份看起来跑过了的空报告。
//
// # 代价（如实说明）
//
// 无模型部署下，这类目标不能再靠规则搜索优化。主路径（模型）**不受影响**：模型生成
// 候选只需要参数名、当前值（Adapter 的 Default 已填）、说明与可变性，不需要取值域。
// 因此补救办法不是「给规则采样编个范围」，而是「启用模型」——失败文案必须说清这一点。
//
// # 为什么判据挂在 Searcher 上（requiresDomain）而不是无条件执行
//
// 这条前置条件描述的是**规则采样算法自身的局限**（除了 Min/Max 没有别的依据决定取值），
// 不是「候选生成」这件事的局限。带上自己候选的 Searcher（测试夹具、未来的模型驱动器）
// 不需要取值域，对它们执行这条校验会把可用路径误判成不可用。判据由实现方声明
// （见 DomainRequirement），引擎只负责执行。
func requireSamplable(s Searcher, space *SearchSpace) error {
	if !requiresDomain(s) {
		return nil
	}
	if len(SamplableParameters(space)) > 0 {
		return nil
	}
	domainless := DomainlessParameters(space)
	examples := make([]string, 0, 3)
	for _, p := range domainless {
		if len(examples) >= 3 {
			break
		}
		examples = append(examples, p.Name)
	}
	sample := strings.Join(examples, "、")
	if len(domainless) > len(examples) {
		sample += " 等"
	}
	return fmt.Errorf("规则采样无法生成候选：本次发现 %d 个参数，其中 %d 个数值参数没有声明取值域（如 %s），"+
		"也没有其它可用维度；规则采样只能采样「同时给出上下界」的数值参数。"+
		"这类目标的参数来源（配置中心）只提供「参数名 → 当前值」，平台无法据此推出合法的取值范围，"+
		"而用 0 之类的值补齐会把无依据的值真的写进目标，因此本次任务按失败处理、不生成报告。"+
		"请启用模型后再优化这类目标：模型生成候选只需要参数名、当前值与参数说明，不需要取值域",
		len(space.Parameters), len(domainless), sample)
}

// Run 执行完整优化闭环（plan.md §9.4 MVP 8 步）。
//
// 发现参数 → 构建搜索空间（含规则采样可行性校验）→ 基线 → 生成候选 → 实验 → 评价 → Pareto → 报告。
//
// 「构建搜索空间」排在基线之前是有意的（N45-g）：空间构建是纯计算，而一旦发现
// 这批参数根本无法被规则采样（取值域未知），这条路径注定产不出候选 —— 那就不该
// 先让用户白等一场基线压测。
func (e *Engine) Run(goal *Goal, actx *adapter.Context) (*Report, error) {
	if goal == nil {
		return nil, fmt.Errorf("optimization goal missing")
	}
	bound, bindErr := e.spec.BindExecution(actx, e.workload, goal.Object)
	if bindErr != nil {
		return nil, bindErr
	}
	previousSpec := e.spec
	e.spec = bound
	defer func() { e.spec = previousSpec }()
	actx = bound.ExecutionContext(actx)
	if v := e.contract.Verification; v != nil {
		actx.Build = adapter.CloneBuildSpec(v.Build)
	}

	if err := goal.Validate(); err != nil {
		return nil, err
	}

	// 指标级实际效应量门槛（DEC-014）：由 Adapter Manifest 声明，未声明的指标回落平台缺省。
	//
	// # 为什么在这里取、为什么用副本
	//
	// Adapter 是唯一知道「这个指标的 10% 算不算大」的一方，而本函数是评价链的最上游，
	// 在它这里取一次就把声明接进了整条链（下游 Evaluate 只吃 map，不认识 adapter）。
	// 用副本（WithPracticalEffects 不改入参）是为了不改写调用方提交的目标：
	// 报告与 GoalHash 要看到用户原样提交的那份 Goal（理由见 Goal.PracticalEffects）。
	//
	// 事件流里显式报出生效门槛：否则用户只能逐个从 reason 反推，或者根本不知道
	// 「这个 5% 是谁定的」——「硬编码不可配置」的质疑正是这么产生的。
	//
	// origin 非空（回放：门槛来自工件里的历史生效值）时，文案会把它标出来，
	// 免得用户以为「改今天的 Adapter 能改变这次历史判定的结论」。
	declared, effectsOrigin := e.resolvePracticalEffects()
	evalGoal, err := goal.WithPracticalEffectsFrom(declared, effectsOrigin).ParameterGoal(e.contract)
	if err != nil {
		return nil, err
	}
	var configID string
	if e.contract.Verification != nil {
		configID, err = evalGoal.EvaluatorConfigID()
		if err != nil {
			return nil, err
		}
	}
	e.emit("evaluator", "status", "EVALUATING",
		evalGoal.PracticalEffectsSummary(effectsOrigin))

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
	// 任务收尾：忽略回滚错误（回滚失败不判任务失败，保持原语义）。
	// 候选循环里的回滚会检查返回值并中止 —— 两处语义不同是刻意的。
	defer func() { _ = e.rollback.Rollback(e.adapter, actx) }()

	// 任务开始时的原始配置快照（深拷贝）：每个候选都要从它出发重新合并。
	//
	// 原因与 agent 侧一致（见 adapter.ApplyConfig 的注释）：候选配置是「相对程序原始状态
	// 的一组覆盖」，若不重置，第二个候选就在第一个候选改过的 map 上继续合并 ——
	// 「未指定的参数保持程序当前值」会悄悄变成「保持上一个候选的值」，
	// 于是候选之间的差异被稀释，回归判定与改善率都不可信。
	baselineConfig := adapter.CloneConfiguration(actx.Configuration)
	actx.Candidate = nil
	defer func() { actx.Candidate = nil }()

	// 1. 分析程序 + 发现参数（D07 §3.3）。
	e.emit("planner", "status", "DISCOVERING", "正在分析程序并发现可调参数…")
	program, err := AnalyzeProgram(e.adapter, actx)
	if err != nil {
		return nil, err
	}
	e.emit("planner", "status", "DISCOVERING", fmt.Sprintf("程序分析完成：语言=%s，发现 %d 个可调参数", program.Language, len(program.Parameters)))

	// 2. 构建搜索空间 + 规则采样的可行性前置校验。
	//
	// # 为什么校验必须在基线**之前**
	//
	// 基线是一次完整压测（对真实目标是真打流量）。规则采样在没有取值域的参数上
	// 根本产不出候选项 —— 这条路径注定失败，那就别先让用户白等一场压测。
	//
	// # 为什么必须在这里失败，而不是「生成 0 个候选」继续往下跑
	//
	// 全部参数都不可采样时不失败会走到：configs 为空 ⇒ 循环不执行 ⇒ evals 为空 ⇒
	// Pareto 为空 ⇒ 产出一份「0 个候选、改善率全 0」的报告，而任务状态是 COMPLETED。
	// 那是一份**成功形状的空报告**（本族已禁了一路：SKIPPED 伪装成无需对账、
	// PASSED 伪装成核对过）。用户会以为「优化过了，这个方向没用」，
	// 真相是「这次一个实验都没做」。
	//
	// 反过来，也**不许**用 0 之类兜底值把候选凑出来：那会把编造的值真的写进目标
	// （N45-g 的原始形态）。诚实的少换伪造的多。
	space, err := BuildSpace(program.Parameters)
	if err != nil {
		return nil, err
	}
	if len(space.Parameters) == 0 {
		return nil, fmt.Errorf("未发现可调参数")
	}
	if err := requireSamplable(e.searcher, space); err != nil {
		return nil, err
	}

	priorContext := program.PriorContext(actx, space)

	// 3. 采集基线（D02 §7.1 阶段一 Baseline）。
	// 模式只解析一次：actx 在一次 Run 内不变，重复解析只会让事件文案漂移。
	decision := e.resolveEvalMode(actx)
	e.emitEvalMode(decision)
	mode := decision.Mode

	// 2.0 依赖门禁（P1-3 T03）—— 顺序是「模式 → 依赖 → 基线」。
	//
	// 为什么在基线**之前**：
	//
	//	① 基线是回归判定与改善率的参照物。依赖状态不对时采到的基线是「在坏条件下
	//	   正常记录的数」，后面每个候选都拿它比 —— 整份报告的偏差是系统性的，
	//	   不是噪声。省下这次构建+压测，比采一份不可信的基线更值。
	//	② 事件流读起来才是「先确认环境，再开始测」。
	//
	// 基线期结论（baseQuals）会挂到**每个候选**上：它描述的是整轮运行的环境，
	// 不是某一个候选的问题。AddQualification 按码去重，不会刷屏。
	baseGate := adapter.GateDependencies(adapter.SnapshotDependencies(e.adapter), e.depPolicy)
	e.emit("experiment", "status", "BASELINING", DependencyGateNotice("基线", baseGate))
	if baseGate.Block {
		// 文案必须含「可重试」：这是环境问题，用户重跑就可能成功，
		// 与「候选不可用」「配置错误」的处置完全不同（同 engine 里基线失败的既有文案）。
		return nil, fmt.Errorf("依赖不可用（可重试），无法采集可信基线：%s", baseGate.Reason)
	}
	baseQuals := DependencyQualifications(baseGate)

	e.emit("experiment", "status", "BASELINING", "开始采集基线指标…")
	baseline, baselineStats, baselineNotes, err := e.runBaseline(actx, mode)
	if err != nil {
		return nil, err
	}
	// 基线的可信度提示更要紧：它是回归判定与改善率的参照物，参照物失真时所有结论一起失真。
	e.emitNotes("基线", baselineNotes)
	e.emit("experiment", "status", "BASELINING", fmt.Sprintf("基线采集完成：%s", formatMetrics(baseline)))

	// 4. 生成候选（去重）。
	//
	// 规则采样会跳过取值域未知参数（见 Searcher.Propose）；requireSamplable 已保证
	// 至少有一个参数可采样，因此这里正常会得到 >=1 个候选。空结果只可能来自
	// 「注入的 Searcher 自己不产候选」这类接线问题 —— 同样不许往下跑出空报告。
	scopes := adapter.ParameterScopes(program.Parameters)
	req := adapter.BranchRequest(e.contract, adapter.ChangeParameter, "F1", adapter.AdmissionCandidateID(actx.ProgramID))
	if denied := e.admit("G1-engine-pregen", req); denied != nil {
		return nil, denied
	}
	e.Admission.Propose.Add(1)
	configs := Dedup(e.searcher.Propose(space, goal.MaxExperiments))
	if len(configs) == 0 {
		return nil, fmt.Errorf("规则采样没有产出任何候选（可采样参数 %d 个，搜索算法 %T）："+
			"本次一条实验都不会执行，不生成报告", len(SamplableParameters(space)), e.searcher)
	}
	e.emit("optimizer", "candidate", "OPTIMIZING", fmt.Sprintf("生成 %d 个候选配置", len(configs)))

	// 5. 执行实验 + 评价（D02 §9.2 评价六步前三步）。
	cm := NewCandidateManager()
	var evals []*EvaluatedCandidate
	// depBlocked 统计因依赖不可用被跳过的候选数（P1-3 §4.3.1）。
	// 单独计数而不是事后看 len(evals)==0：后者还会命中「全部 apply 失败 /
	// 全部基础设施失败」等既有语义，那种情况不属本任务处置范围。
	depBlocked := 0
	depBlockedReason := ""
	// depGated 是**进过依赖门禁**的候选数，即全阻断判定的分母。
	//
	// 为什么分母不是 len(configs)：apply 失败 / memo 命中等情况在门禁**之前**
	// continue，它们不进门禁。用 len(configs) 会让
	//     「3 个 apply 失败 + 2 个被阻断」⇒ depBlocked(2) != len(configs)(5)
	//     ⇒ 不中止 ⇒ evals 仍为空 ⇒ **照样产出空报告并置 COMPLETED**
	// §4.3.1 要堵的那件事会从旁边漏回去。
	//
	// 分母与 agent 侧必须一致（那边用 depGatedThisRound）：允许的差异只有粒度
	// （轮内 vs 全量），不允许分母不同 —— 两条执行体必须说同一句话。
	//
	// 改后不破坏既有语义：全部 apply 失败时 depGated == 0 ⇒ 不中止。
	depGated := 0
	// F-补4 第 2/3 条事件：候选级「因资源指标不可得被判 INFEASIBLE」与任务级覆盖率告警。
	var coverage ResourceCoverage
	// skips 收集「测量前跳过」的逐候选记录（N45）。报告层由 AttachSkips 一次落定。
	//
	// 为什么在循环里收集而不是事后从 evals 反推：跳过的候选**从不进入 evals**
	// （这是本次修复的核心约束），所以唯一的证据来源就是产生跳过的那一刻。
	var skips []SkipRecord
	for _, cfg := range configs {
		// 应用候选配置（幂等覆盖）。检查结构化结果状态，失败则跳过该候选。
		// 先把上下文恢复成原始配置，保证每个候选的「基座」相同。
		adapter.ResetConfiguration(actx, baselineConfig)
		// ★ 候选先登记再应用（N45 前移）：应用失败正是**最需要**候选 ID 的一类跳过 ——
		// 用户要能拿报告里的 candidate_id 去事件流里找到那一条。前移之前这一段是空的，
		// 因为 apply 失败分支根本没有候选可引用。
		//
		// 前移不改变任何既有语义：cm 只是登记与父子关系，不参与应用过程；
		// 而「登记了但没测」正是本次要如实记录的东西。
		execution := adapter.ParameterInputs(actx.ProgramID, actx.WorkDir, baselineConfig, cfg)
		execution.AdapterID, execution.AdapterVersion = e.adapter.Describe().ExecutionIdentity(e.spec.AdapterID, e.spec.AdapterVersion)
		payload := adapter.FreezeParameters(adapter.AdmissionCandidateID(actx.ProgramID), e.contract, scopes, execution)
		req := adapter.GateRequest{AdmissionRequest: payload.Request, CandidateID: payload.ID, FormID: "F1"}
		if denied := e.admit("G2-engine-loop", req); denied != nil {
			skips = append(skips, AdmissionSkip(denied, cfg))
			e.emit("optimizer", "status", "OPTIMIZING", denied.Error())
			continue
		}
		if e.contract.Verification != nil {
			if err := payload.BindCandidateChange(configID, e.adapter.Describe()); err != nil {
				return nil, err
			}
		}
		actx.Candidate = &payload
		e.Admission.Register.Add(1)
		c := cm.AddWithID(payload.ID, cfg, "")
		e.Admission.Apply.Add(1)
		applied, err := e.adapter.ApplyConfiguration(actx, cfg)
		if err != nil || (applied != nil && applied.Status != adapter.StatusSuccess) {
			// 应用失败也要回滚：适配器可能在报告失败前已经动过工程文件。
			// 回滚失败 ⇒ 工程脏了，后续候选都会测出假数据 ⇒ 立即中止。
			if rerr := e.rollback.Rollback(e.adapter, actx); rerr != nil {
				return nil, e.abortByRollbackFailure(rerr)
			}
			reason := resultMessage(applied)
			if err != nil {
				reason = err.Error()
			}
			// 分类：只认适配器给的码（含 (StatusFailed, nil) 这个载体），认不出就是未知。
			cause := ClassifyApplySkip(err, applied)
			skips = append(skips, SkipRecord{
				CandidateID: c.ID,
				Config:      cfg,
				Stage:       SkipStageApply,
				Cause:       cause,
				Reason:      reason,
			})
			// 跳过必须带原因：静默 continue 会让用户看到「候选少了一个」却无从定位。
			e.emit("experiment", "status", "EVALUATING", CandidateApplyFailed(cause, reason))
			continue
		}
		// ★ N45-d：apply 报成功，但注入路径**不消费**候选的键 ⇒ 这个候选没有被真正应用。
		//
		// 今天这一格完全不可见：白名单放行、注入静默跳过、程序用默认值跑、apply 返回
		// SUCCESS ⇒ 指标等于基线 ⇒ 平台把它读成「这个方向没用」。那正是 N46 的原始缺陷
		// 形态，只是发生在键级。所以这里必须回滚 + 跳过，绝不能往下测。
		//
		// 适配器未自报时（今天的全部 8 个 Adapter）本格**不产生任何行为变化**。
		if cause, detail, bad := ClassifyInjectionSkip(applied, adapter.SortedConfigKeys(cfg)); bad {
			if rerr := e.rollback.Rollback(e.adapter, actx); rerr != nil {
				return nil, e.abortByRollbackFailure(rerr)
			}
			skips = append(skips, SkipRecord{
				CandidateID: c.ID,
				Config:      cfg,
				Stage:       SkipStageApply,
				Cause:       cause,
				Reason:      detail,
			})
			e.emit("experiment", "status", "EVALUATING", CandidateApplyFailed(cause, detail))
			continue
		}
		// ★ N45-d §1.3：适配器在**成功**路径上报的告警（今天的来源：配置中心式目标的
		// 「实验前是静态参数」）。它们不影响放行，但限定「这份测量结果能不能当证据」：
		// 静态参数改完可能没在运行时生效 ⇒ 指标等于基线时不能判「这个参数没用」。
		// 静默丢弃等于让读者把「可能没生效」当成「已经生效」，所以必须进事件流。
		if applied != nil && len(applied.Warnings) > 0 {
			e.emitNotes("候选 "+shortID(c.ID)+" ", applied.Warnings)
		}

		// 候选依赖门禁（P1-3 T03）：apply 已成功、测量尚未开始 ⇒ 阻断能省下机器时间。
		//
		// 但**正确性**的理由比省时间更要紧：若判定要跳过这个候选，
		// 回滚必须在 continue 之前完成 —— 否则下一个候选跑在上一个候选留下的
		// 脏配置上，指标被污染，而那种污染在数据上看不出来。
		// 两者冲突时永远选回滚。
		depGated++
		curGate := adapter.GateDependencies(adapter.SnapshotDependencies(e.adapter), e.depPolicy)
		if curGate.Block {
			if rerr := e.rollback.Rollback(e.adapter, actx); rerr != nil {
				return nil, e.abortByRollbackFailure(rerr)
			}
			depBlocked++
			depBlockedReason = curGate.Reason
			// 门禁跳过的原因码只有一处实现（ClassifyGateSkip）：两条执行体都走它。
			skips = append(skips, SkipRecord{
				CandidateID: c.ID,
				Config:      cfg,
				Stage:       SkipStagePrecheck,
				Cause:       ClassifyGateSkip(curGate),
				Reason:      curGate.Reason,
			})
			e.emit("experiment", "status", "EVALUATING",
				CandidateDependencyBlocked(shortID(c.ID), curGate.Reason))
			continue
		}
		// 执行 Benchmark（多轮 + 正确性前后检查）；serve 模式下是平台独立发压。
		run := e.runCandidate(actx, mode)
		e.emitNotes("候选 "+shortID(c.ID)+" ", run.notes)
		if run.result == nil {
			// 三种结果里的两种「跳过」都在这里：窗口不足（数据不可比）与基础设施失败。
			// 两者的原因已由 runCandidate 组装成可直接展示的文案，绝不静默 continue。
			if rerr := e.rollback.Rollback(e.adapter, actx); rerr != nil {
				return nil, e.abortByRollbackFailure(rerr)
			}
			stage := SkipStageMeasure
			if run.skipCause.IsAdmissionDenied() {
				stage = SkipStageAdmission
			}
			skips = append(skips, SkipRecord{
				CandidateID: c.ID,
				Config:      cfg,
				Stage:       stage,
				Cause:       run.skipCause,
				Reason:      run.skipReason,
			})
			e.emit("evaluator", "status", "EVALUATING",
				CandidateNotScored("候选 "+shortID(c.ID), run.skipCause, run.skipReason))
			continue
		}
		if run.result.Status == benchmark.StatusCorrectnessFailed {
			// 与上面两种「跳过」严格区分：正确性失败是候选**自己算错了**，属于有效实验信息，
			// 交给 Evaluate 判 INVALID 后照常进报告（设计 B6 失败路径矩阵）。
			e.emit("evaluator", "finding", "EVALUATING", fmt.Sprintf(
				"候选 %s 正确性校验失败（%s）：这是候选自身的正确性问题，按 INVALID 计入报告而不是丢弃",
				shortID(c.ID), correctnessHint(run.result)))
		}
		ev, err := EvaluateTaskCandidate(e.contract, payload.Request, payload.Execution.Change, actx.ProgramID, nil, run.result, baseline, baselineStats, evalGoal)
		if err != nil {
			if rerr := e.rollback.Rollback(e.adapter, actx); rerr != nil {
				return nil, e.abortByRollbackFailure(rerr)
			}
			return nil, err
		}
		evals = append(evals, &EvaluatedCandidate{Candidate: c, Evaluation: ev})
		e.emit("evaluator", "evaluation", "EVALUATING", fmt.Sprintf("候选 %s 评价完成：%s（%s）", shortID(c.ID), ev.Classification, formatMetrics(ev.Metrics)))
		// 资源指标不可得导致的 INFEASIBLE 必须单独说清：否则用户只会看到
		// 「候选不满足约束」，误以为是被测程序的问题（设计 F-补4 第 2 条）。
		if msg := coverage.Observe("候选 "+shortID(c.ID)+" ", run.result, goal, ev.Classification); msg != "" {
			e.emit("evaluator", "error", "EVALUATING", msg)
		}
		// 评价完即回滚：下一个候选必须从干净的工程状态出发，否则基线不可信。
		// 回滚失败 ⇒ 后续候选全在脏工程上测 ⇒ 中止（理由见 abortByRollbackFailure）。
		//
		// 资格限定只挂在**继续跑下去**的那条路径上：中止时 Run 返回 (nil, err)，
		// 挂上去的限定没有任何消费者，而资格事件会与「已中止优化」重复说同一件事。
		if rerr := e.rollback.Rollback(e.adapter, actx); rerr != nil {
			return nil, e.abortByRollbackFailure(rerr)
		}
		e.attachRollbackQualification(evals[len(evals)-1])
		e.attachDependencyQualification(evals[len(evals)-1], baseQuals, curGate)
	}

	// ★ 全阻断 ⇒ 中止，不许产出「成功状的空报告」（P1-3 §4.3.1）。
	//
	// 若不中止：evals 为空 ⇒ 前沿为空 ⇒ Improvement 全 0、ClassificationCount 空，
	// 上游会把「什么都没测」置成 COMPLETED —— 用户拿到一份**成功形状的报告**。
	// 这一族我们已经禁了一路（SKIPPED 伪装成无需对账、PASSED 伪装成核对过），
	// 而这个更重：它不是一份「有保留」的报告，是一份「看起来跑过了」的报告。
	//
	// 判据必须是「全部候选都被依赖门禁阻断」—— 这一格的语义是**可重试的环境问题**，
	// 文案与处置都比下面那格更具体，所以要它先赢。
	//
	// 为什么这一格必须存在：基线门禁已在 §4.3 里 return nil, err，
	// 所以本格只在「基线通过、环境随后中途坏掉」时触发 —— 那种情况下
	// 候选门禁是唯一能发现它的地方。
	if depBlocked > 0 && depBlocked == depGated {
		return nil, fmt.Errorf(
			"全部 %d 个候选都因外部依赖不可用被跳过（可重试）：%s；"+
				"本次未产出任何测量结果，不生成报告", depBlocked, depBlockedReason)
	}

	// ★ 一个候选都没产出测量结果 ⇒ 中止（N45-c）。
	//
	// # 判据按**结果**，不按**机制**（推翻了本函数原先那条注释的结论）
	//
	// 原注释写「判据不能是 len(evals)==0，否则会命中『全部 apply 失败』等既有语义」。
	// 复核后它的**洞见保留、结论作废**：当年唯一的中止机制是依赖中止，而它的文案写死
	// 「因外部依赖不可用被跳过」—— 为了不让 apply 失败被冒充成依赖问题，只能用
	// `depBlocked == depGated` 这个**机制**判据。也就是说，那是**归因正确性**驱动的选择，
	// 被后人读成了「不许中止」。
	//
	// 而机制判据的后果是自相矛盾（见 TestMixedApplyFailureAndBlockStillAborts）：
	//
	//	全部 apply 失败                                   ⇒ 不中止
	//	部分 apply 失败 + 其余全被阻断（终局同样什么都没测成）⇒ 必须中止
	//
	// 同样的终局，相反的处置 —— 差别只在「跳过它们的是哪个机制」。所以现在按**结果**判。
	//
	// ⚠️ 唯一必须守的旧约束：**中止文案不得声称是依赖问题**。这条由
	// `NoMeasurementError` 的第三段（按码自身的判据生成）+ 用例共同守住。
	//
	// # 为什么是 `len(evals)==0`
	//
	//	run.result == nil（窗口不足 / 基础设施失败）⇒ 进 skips
	//	StatusCorrectnessFailed                      ⇒ **照常进 evals**（判 INVALID）
	//	有结果                                        ⇒ 进 evals
	//
	// ⇒ 严格等价于「一个候选都没产出过结果」。**「测成了但都算错」不进本格**
	// （那是有效信息），由 `TestAllInvalidCandidatesStillProduceReport` 钉住边界。
	//
	// # 与上面那格的关系
	//
	//	依赖门禁全阻断 ⇒ 更具体的「可重试」文案（上一格先赢：顺序即语义）
	//	其它原因        ⇒ 本格，文案由 NoMeasurementError 按真实原因生成
	//
	// `configs == 0` 不在本格重复判定 —— 它已被 N45-g 的前置校验拦下
	// （文案带「可采样参数 N 个」）。把两者合并会让两处文案漂移。
	if len(evals) == 0 {
		return nil, NoMeasurementError(len(configs), skips)
	}

	// 任务级覆盖率告警（F-补4 第 3 条）：超过一半候选都因资源指标不可得被淘汰，
	// 说明这批约束在当前环境下不成立，用户最需要的是「别信这批约束」的明确信号。
	// 放在 Pareto 之前：这条提示解释的是「为什么候选这么少」，应出现在结果之前。
	if msg := coverage.Alert(); msg != "" {
		e.emit("system", "error", "EVALUATING", msg)
	}

	// 6. Pareto Front（对通过正确性/约束/性能的候选做非支配排序）。
	//
	// 筛选条件收口在 SelectFrontInputs 里（与 agent.Runner 共用）：
	// 除了「未被证伪」，还要求「数据具备评价资格」（N32 P0-2）。
	// 资格受限的候选留在 evals 里（指标与分类都保留），只是不进前沿/改善率/知识。
	valid := SelectFrontInputs(evals)
	front := ParetoFront(valid, goal.Minimize)
	for _, f := range front {
		f.Evaluation.Classification = ClassParetoOptimal
	}

	// 7. 知识自动沉淀（D05 §11，在 Pareto 排序后使用最终分类，避免被支配候选误记为有效）。
	//
	// 资格受限的候选**不入知识库**（N32 P0-2）：AGENTS.md 的禁令是「不允许将未验证的
	// 优化结论写入已验证知识库」，而「回滚未核验」的候选恰恰是「结论本身算出来了，
	// 但环境是否可信没人核对」——它的 VALID 分类不能当作已验证结论沉淀下去。
	if e.store != nil {
		for _, ev := range evals {
			if !ev.Qualified() {
				continue
			}
			for _, k := range knowledge.ExtractKnowledge(knowledge.ExperimentOutcome{
				TaskID:         e.spec.TaskID,
				ExperimentID:   e.spec.ExperimentID,
				CandidateID:    ev.Candidate.ID,
				Classification: ev.Evaluation.Classification,
				Config:         ev.Candidate.Config,
				Metrics:        ev.Evaluation.Metrics,
				Context:        priorContext,
				Baseline:       baseline,
				Correctness:    ev.Evaluation.Correctness,
			}) {
				_ = e.store.Create(k)
			}
		}
	}

	// 8. 报告。
	//
	// PracticalEffects 从**评价用的那份 goal**（evalGoal）解算：报告里的 Goal 是用户
	// 原样提交的那份（不含阈值），只有 evalGoal 知道这次判定实际按什么门槛判的。
	report := BuildReport(goal, baseline, evals, front)
	report.PriorContext, report.ExperimentID = priorContext, e.spec.ExperimentID
	report.PracticalEffects = evalGoal.EffectivePracticalEffects()
	// 跳过记录的唯一写入口（N45）：明细/计数/总数一次落定。
	// 与 report.PracticalEffects 同一做法 —— BuildReport 签名保持不变（既有调用点零改动）。
	AttachSkips(report, skips)
	// 收口事件：一句话回答「预算的几个候选分别去哪了」。
	// 未归因计数恒在（即使是 0），否则「没有任何未归因」与「忘了统计」不可区分。
	e.emit("evaluator", "status", "EVALUATING", SkipSummaryLine(report))
	return report, nil
}

// reportRollback 把本次运行的工程文件回滚情况汇总成一条系统事件告知用户。
//
// 只在「确实恢复了文件」或「回滚失败」时发事件；回滚失败只告警，不影响优化结果。
func (e *Engine) reportRollback() {
	if msg := e.rollback.Message(); msg != "" {
		e.emit("system", "status", "EVALUATING", msg)
	}
}

// runBaseline 采集基线指标（默认配置下的评价）。
//
// ★ 基线必须与候选**同口径**（本轮重点之一，设计文档没写但必须做）：
// once 模式的指标由被测程序**自报**（latency_ms / memory_bytes），serve 模式的指标由平台
// 压测客户端**独立产出**（latency_p99_ms / error_rate / cpu_seconds），两者名字与量纲都不同。
// 若基线走 once 而候选走 serve，那么 baseline 里有的键在候选结果里根本不存在，
// evaluator 的回归判定会因为「候选指标缺失」整段跳过 —— 回归判定形同虚设，
// 明显退化的候选也会被判 VALID。所以这里按模式分流。
//
// 除均值外还返回**每指标的采样分布**（baselineStats）：统计显著判定（D02 §9.4）
// 是双样本检验，只有均值做不了。两者必须来自同一次采集，否则均值与分布讲的不是同一件事。
func (e *Engine) runBaseline(actx *adapter.Context, mode benchmark.EvalMode) (map[string]float64, map[string]benchmark.MetricStats, []string, error) {
	res, notes, err := e.baselineResult(actx, mode)
	if err != nil {
		return nil, nil, notes, fmt.Errorf("基线采集失败: %w", err)
	}
	if !res.Correctness.Passed {
		if reason := strings.TrimSpace(res.Correctness.Reason); reason != "" {
			return nil, nil, notes, fmt.Errorf("基线正确性校验失败: %s", reason)
		}
		return nil, nil, notes, fmt.Errorf("基线正确性校验失败")
	}
	return extractMeans(res), ExtractMetricStats(res), notes, nil
}

// baselineResult 按评价模式执行一次基线采集。
//
// 与候选的唯一差别是失败语义：基线失败**必须中止任务**——没有可信基线就无法判断任何
// 候选是否退化（回归判定、改善率全部以它为参照）。因此「窗口不足」与「基础设施失败」
// 在这里都是 error，而不是跳过。
func (e *Engine) baselineResult(actx *adapter.Context, mode benchmark.EvalMode) (*benchmark.BenchmarkResult, []string, error) {
	if mode == benchmark.EvalModeServe && e.serveRunner != nil {
		outcome := e.runServeEvaluation(actx)
		switch {
		case outcome.Err != nil:
			return nil, outcome.Notes, outcome.Err
		case outcome.InsufficientErr != nil:
			return nil, outcome.Notes, fmt.Errorf(
				"serve 基线采样没有产出足够的有效窗口（已执行 %d 个），没有可信基线就无法判定候选是否退化：%w",
				outcome.Windows, outcome.InsufficientErr)
		case outcome.Result == nil:
			return nil, outcome.Notes, errors.New("serve 基线采样未返回结果（接线缺陷）")
		}
		return outcome.Result, outcome.Notes, nil
	}
	res, err := e.benchmark.RunBenchmark(e.adapter, actx, e.workload, e.spec)
	return res, nil, err
}

// emitCandidateNotes 把候选的数据可信度提示透出到事件流（超出上限时合并成一条）。
//
// 提示必须透出的理由：资源指标降级、客户端与被测未隔离都会让「延迟/吞吐」的可信度下降，
// 看数据的人必须知道这一点，否则会把降级数据当精确结论用。
func (e *Engine) emitNotes(subject string, notes []string) {
	if len(notes) == 0 {
		return
	}
	for i, note := range notes {
		if i >= maxCandidateNotes {
			e.emit("experiment", "status", "EVALUATING", fmt.Sprintf(
				"%s 还有 %d 条数据可信度提示未展开（同类提示已合并）", subject, len(notes)-maxCandidateNotes))
			return
		}
		e.emit("experiment", "status", "EVALUATING", fmt.Sprintf("%s数据可信度：%s", subject, note))
	}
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
		if ev == nil || ev.Evaluation == nil {
			continue
		}
		report.ClassificationCount[ev.Evaluation.Classification]++
		// 资格剥夺计数：回答「前沿为什么可能是空的」（T06）。
		// 与「候选被证伪」（INVALID）分开：那是候选质量问题，这是数据可用性问题。
		if !ev.Qualified() {
			report.QualificationsDisqualified++
		}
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

// abortByRollbackFailure 记录「回滚失败 → 中止」的事件并返回错误。
//
// 与 agent 侧同一策略：回滚失败说明工程可能没恢复，后续每个候选的指标都会被污染，
// 而基线是原始工程测的 —— 那批数据的偏差不是噪声而是系统性错误。宁可中止，
// 也不要输出一份「看起来正常」的报告。
func (e *Engine) abortByRollbackFailure(cause error) error {
	msg := CandidateRollbackFailed(cause)
	e.emit("experiment", "error", "EVALUATING", msg)
	return fmt.Errorf("%s", msg)
}

// attachDependencyQualification 把依赖门禁的结论记到候选上（P1-3 T03）。
//
// 两个来源合并后一次挂上：
//
//	baseQuals —— 基线期的结论，描述**整轮运行的环境**，适用于每个候选
//	curGate   —— 该候选测量前的结论（部分未探测 / 漂移等会随候选变化）
//
// 合并而不是分两次 AddQualification：`QualificationNotice` 每次调用都会 emit
// 一条事件，分两次会让用户看到两条内容高度重叠的提示，并以为遇到了两个问题。
//
// 幂等由 AddQualification 保证（按码去重）：同一码在基线与候选期都出现时只留一条。
func (e *Engine) attachDependencyQualification(
	ev *EvaluatedCandidate, baseQuals []Qualification, gate adapter.DependencyVerdict,
) {
	if ev == nil {
		return
	}
	qs := make([]Qualification, 0, len(baseQuals)+len(gate.QualificationCodes))
	qs = append(qs, baseQuals...)
	qs = append(qs, DependencyQualifications(gate)...)
	if len(qs) == 0 {
		return
	}
	// 文案前按码去重：基线与候选期常常是同一条结论（同一份观测），
	// 直接拼起来会让事件写成「[DEPENDENCY_UNOBSERVED DEPENDENCY_UNOBSERVED]」，
	// 用户会以为踩了两个问题。报告侧由 AddQualification 去重，不受影响。
	ev.AddQualification(qs...)
	if msg := QualificationNotice(shortID(ev.Candidate.ID), dedupeQualifications(qs)); msg != "" {
		e.emit("evaluator", "status", "EVALUATING", msg)
	}
}

// attachRollbackQualification 把最近一次回滚的核验结论记到候选上（N32 P0-2 第 4 步）。
//
// 这是「保留事实、剥夺资格」在规则引擎里的**唯一落地形式**：
//
//	指标、原始采样、分类   → 全部保留在报告里（事实）
//	Pareto 前沿 / 改善率 / 知识沉淀 → 排除（资格）
//
// 之前的版本里，`Rollback` 只把结论存在 tracker 上（供任务结束汇总文案用），
// 候选自己不知道「我这份数据没人核对过」——于是它会照常参与 Pareto 排序并
// 进入知识库，即「默认 PASSED」。
func (e *Engine) attachRollbackQualification(ev *EvaluatedCandidate) {
	if ev == nil {
		return
	}
	qs := RollbackQualifications(e.rollback.Last())
	if len(qs) == 0 {
		return
	}
	ev.AddQualification(qs...)
	if msg := QualificationNotice(shortID(ev.Candidate.ID), qs); msg != "" {
		e.emit("evaluator", "status", "EVALUATING", msg)
	}
}
