package optimizer

import (
	"context"
	"errors"
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件把「一次 serve 评测的完整生命周期」收敛成**唯一**的可复用执行器。
//
// # 为什么必须抽出来，而不是让 agent 包也写一遍
//
// serve 评测的编排有 6 个必须一次做对的细节：准备任务网络 → Start → 取句柄 → RunServe →
// 三态区分 → defer Stop。规则化引擎（本包 Engine）与 LLM Runner（agent 包）都要用同一套，
// 各写一份 = 同样的边界条件各错一次（PR-A 已经踩过「Start 后忘 defer」这类坑）。
// 因此这里只有一处实现，两个调用方都委托过来；本文件因此也是 serve 生命周期的唯一收口
// （不变量 C10-3），agent 侧不得再出现第二套 Start / Stop / 清理分支。
//
// # 与 ServeRunner seam 的关系
//
// ServeRunner 是「采样怎么做」的 seam（由调用方注入 benchmark 实现）；ServeEvaluator 是
// 「采样前后怎么编排」的实现。两者职责不重叠：换采样引擎不用动编排，改编排不用动采样。

// ServeOutcome 是一次 serve 评测的原始结果（三种状态由调用方区别对待）。
//
// 三态不可混淆（设计 B6 失败路径矩阵）：
//   - Err == nil && InsufficientErr == nil → Result 可进打分。**正确性失败也算有数据**：
//     候选自己算错了是有效实验信息，交给 Evaluate 判 INVALID 后照常进报告；
//   - InsufficientErr != nil → 数据不可比（有效窗口不足），跳过该候选、任务继续；
//   - Err != nil → 基础设施失败（窗口数 <3 / 句柄缺失 / 无压测能力 / 目标不可达 / 中途不健康）。
//     候选路径跳过该候选；基线路径由调用方升级为任务失败（没有可信基线的优化没有意义）。
type ServeOutcome struct {
	// Result 是可进打分的结果（正确性失败时也有值）。
	Result *benchmark.BenchmarkResult
	// Windows 是实际执行的采样窗口数（事件与跳过原因都会用到）。
	Windows int
	// Notes 是数据可信度提示（资源指标降级 / 环境未隔离 / 窗口失败等）。
	Notes []string
	// InsufficientErr 非 nil 表示有效窗口不足：数据不可比，跳过候选（不是基础设施失败）。
	InsufficientErr error
	// Err 非 nil 表示基础设施失败。
	Err error

	// Wiring 表示 Err 是**平台自己的接线缺口**（N45）。
	//
	// # 为什么要一个字段而不是读文案
	//
	// 本文件有 5 处失败是「少注入了一个东西」：adapter 为空 / 未注入采样引擎 /
	// 适配器没实现句柄提供者 / Start 报成功却没登记句柄 / 采样引擎没返回结果。
	// 它们的共同点是**重试一万次都一样**，与「目标不可达」这类可重试的环境失败
	// 处置完全相反。唯一能区分它们的信号本来是中文括号里的「接线缺陷」四个字 ——
	// 以它为判据就是关键词表（措辞一改就认不出），所以改成显式置位。
	//
	// 置位的 5 处见 Evaluate。
	Wiring bool
}

// serveEvalEmit 是执行器的事件出口（nil = 静默）。
//
// 用函数而不是 optimizer.Observer：agent 侧的事件回调多一个 round 维度，签名不同；
// 这里只要求「能发一条消息」，由两个调用方各自适配成自己的事件模型。
type serveEvalEmit func(role, typ, stage, msg string)

// ServeEvaluator 执行「准备网络 → 起目标 → 采样 → 停目标」的完整 serve 评测。
//
// 值类型 + 无内部状态：同一实例可以被并发使用，调用方也不需要为每个候选新建。
type ServeEvaluator struct {
	// Adapter 用于 Start / Stop 与按 ctx 取句柄。
	Adapter adapter.Adapter
	// Runner 是 serve 采样引擎（生产实现：*benchmark.Engine）。
	Runner ServeRunner
	// TaskID 用于任务专属压测网络的命名（"rsi-eval-<前 12 位>"）。
	//
	// 为空表示本次任务没有任务 ID：不建网络（网络名会退化成全局共享的 rsi-eval-default，
	// 并发任务会互相解析到对方的容器，见不变量 C10-4），并 emit 一条可操作告警。
	TaskID string
	// Emit 透出告警（当前用于「没有 TaskID，无法建任务网络」这类配置问题）。
	Emit serveEvalEmit
}

// Evaluate 执行一次 serve 评测。
//
// 生命周期（不变量 C10-3）：Start 之后的 defer Stop 只在本函数里注册一次，成功 / 正确性失败 /
// 窗口不足 / 基础设施失败的全部退出路径都经过它，调用方不需要（也不允许）再写清理分支。
func (s *ServeEvaluator) Evaluate(actx *adapter.Context, spec benchmark.ServeRunSpec) ServeOutcome {
	bound, err := spec.RunSpec.BindExecution(actx, benchmark.Workload{Object: spec.WorkloadObject}, nil)
	if err != nil {
		return ServeOutcome{Err: err, Wiring: true}
	}
	spec.RunSpec = bound
	actx = bound.ExecutionContext(actx)

	if s.Adapter == nil {
		return ServeOutcome{Err: errors.New("serve 评测拒绝执行：adapter 为空（接线缺陷）"), Wiring: true}
	}
	if s.Runner == nil {
		return ServeOutcome{Err: errors.New("serve 评测拒绝执行：未注入 serve 采样引擎（接线缺陷）"), Wiring: true}
	}

	// 任务专属压测网络必须在 Start **之前**准备好：serve 容器只在 `docker run` 那一刻入网，
	// 之后再让它进网络只能重建容器。
	s.prepareNetwork(actx)
	// 网络名只有一个来源：actx.EvalNetwork。serve 容器侧（适配器透传 ServeRequest）与
	// 客户端侧（ServeRunSpec.NetworkName）都读它 ⇒ 两侧不可能指向不同网络。
	if actx != nil {
		spec.NetworkName = actx.EvalNetworkName()
	}

	// 走适配器自己的 Start：Bin / Args / ContainerCommand 是适配器的内部知识（node 怎么起、
	// 端口怎么传），平台层自己拼一份等于把启动命令复制成两份，而两份命令必然漂移
	// （改了适配器忘了平台层，表现为「真机起不来」）。
	startRes, startErr := s.Adapter.Start(actx)
	// 回收注册紧跟 Start、且**不区分成功失败**：Start 可能在「目标已创建、句柄尚未登记」的
	// 位置失败，而 Stop 对未启动的目标是幂等的。一个无条件 defer 覆盖全部路径，
	// 任何 if 分支里都不需要再写第二次清理（写第二次就是资源泄漏 bug 的温床）。
	defer s.stop(actx)

	if startErr != nil {
		return ServeOutcome{Err: fmt.Errorf("启动 serve 目标失败：%w", startErr)}
	}
	if startRes == nil || startRes.Status != adapter.StatusSuccess {
		return ServeOutcome{Err: errors.New("启动 serve 目标失败：" + resultMessage(startRes))}
	}

	// 句柄只能从适配器取：ok=false 是「适配器没开放句柄」（接线缺陷），h==nil 是
	// 「开放了但当前没有存活句柄」（启动失败或已被回收），两者的排障方向不同，必须分开报。
	h, ok := adapter.ServeHandleOf(s.Adapter, actx)
	if !ok {
		return ServeOutcome{Err: errors.New(
			"适配器未实现 ServeHandleProvider：serve 模式下平台拿不到句柄，无法确认目标是否真的就绪（接线缺陷）"),
			Wiring: true}
	}
	if h == nil {
		return ServeOutcome{Err: errors.New(
			"serve 句柄为空：Start 报告成功但适配器没有登记句柄（接线缺陷）"), Wiring: true}
	}

	// 引擎的 Run / 本函数都没有 context 参数（既有 API，本轮不改），因此这里用 background：
	// 取消能力由容器层的 ctx 监听与任务级孤儿回收兜底，采样本身不需要额外取消源。
	summary, err := s.Runner.RunServe(context.Background(), s.Adapter, actx, h, spec)
	if err != nil {
		// 判定顺序不可调换：先判「窗口不足」——它虽然也是 error，语义却是「这批数据不可比」，
		// 处置是跳过候选而不是中止任务。
		notes := summaryNotes(summary)
		if errors.Is(err, benchmark.ErrInsufficientWindows) {
			return ServeOutcome{InsufficientErr: err, Windows: summaryWindows(summary), Notes: notes}
		}
		// 其余 error（窗口数 <3 / 无压测能力 / 目标不可达 / 采样中途不健康）= 基础设施失败。
		return ServeOutcome{Err: err, Windows: summaryWindows(summary), Notes: notes}
	}
	if summary == nil || summary.Benchmark == nil {
		return ServeOutcome{Err: errors.New("serve 评测未返回结果（summary/benchmark 为空，接线缺陷）"), Wiring: true}
	}
	// 走到这里没有 error：Status==CORRECTNESS_FAILED 也**照常返回结果**，由上层交给
	// Evaluate 判 INVALID —— 候选算错了是有效实验信息，不是失败，更不该被跳过。
	return ServeOutcome{Result: summary.Benchmark, Windows: summary.Windows, Notes: summary.Degraded}
}

// prepareNetwork 确保任务专属压测网络存在，并把名字写进 actx.EvalNetwork。
//
// 只有「serve 与压测客户端都在容器里」才需要网络：客户端在宿主时目标地址是已发布的
// 127.0.0.1:<HostPort>（不变量 C10-1），本来就能通，再建一个网络纯属白增 docker 资源。
//
// 幂等性：每个候选都会走一次 Ensure，但它是 inspect-then-create，代价是一次 docker
// network inspect（几十毫秒）。**刻意不缓存**：缓存会让「网络被外部误删」变成整轮全废，
// 而不是下一个候选自愈。
//
// ★ 这里绝不 Remove：矩阵模式下多个用例、基线+候选共用同一网络，每候选建一次删一次
// 会把别的候选正在跑的窗口打断。任务级 Remove 归任务收口处（controlplane 的 defer）。
func (s *ServeEvaluator) prepareNetwork(actx *adapter.Context) {
	if actx == nil || !adapter.NeedsEvalNetwork(actx.RuntimeEnvironment(), actx.ClientEnvironment()) {
		return
	}
	if s.TaskID == "" {
		// 没有 TaskID ⇒ 网络名会退化成全局共享的 rsi-eval-default（C10-4 禁止）。
		// 不建网络、不中止：不会产生共享资源，因此不存在数据污染；后果只是容器内的压测
		// 客户端解析不到 serve（bad address）⇒ 该候选窗口不足被跳过。把缺 TaskID 升级成
		// 整轮失败，会让「手动指定客户端容器环境」的调试场景完全无法运行，却换不来安全性。
		s.emit("experiment", "status", "EVALUATING",
			"本次任务没有 TaskID：跳过任务专属压测网络（容器内的压测客户端将无法按容器名访问 serve，候选会因窗口不足被跳过）。请为任务分配唯一 TaskID")
		return
	}
	net, err := adapter.EnsureEvalNetwork(context.Background(), s.TaskID)
	if err != nil {
		// 网络建不出来 ⇒ 容器内客户端必然解析不到 serve 容器。这里把网络名留空
		// （不写 actx.EvalNetwork），后续采样会以「目标不可达」失败并被跳过；
		// 具体原因由这条事件透出，避免用户只看到下游的 `bad address`。
		s.emit("system", "error", "EVALUATING",
			fmt.Sprintf("准备任务专属压测网络失败（容器内的压测客户端将无法访问 serve）：%v", err))
		return
	}
	actx.EvalNetwork = net.Name
}

// stop 回收 serve 目标（best effort：回收失败不影响已采到的数据）。
//
// 为什么不把失败变成任务失败：数据已经采完，Stop 失败只留下资源残留，而三层防泄漏
// （容器层 ctx 监听 / StopServe / 任务级孤儿回收）会兜底。把清理不彻底升级成
// 「整轮优化作废」，代价与收益完全不成比例。
func (s *ServeEvaluator) stop(actx *adapter.Context) {
	res, err := s.Adapter.Stop(actx)
	if err != nil {
		s.emit("experiment", "status", "EVALUATING",
			fmt.Sprintf("serve 目标回收失败（不影响已采集的结果，残留目标由孤儿回收按 TTL 兜底）：%v", err))
		return
	}
	if res != nil && res.Status != adapter.StatusSuccess {
		s.emit("experiment", "status", "EVALUATING",
			fmt.Sprintf("serve 目标回收未成功（不影响已采集的结果）：%s", resultMessage(res)))
	}
}

// emit 调用事件出口（nil 时静默）。
func (s *ServeEvaluator) emit(role, typ, stage, msg string) {
	if s.Emit != nil {
		s.Emit(role, typ, stage, msg)
	}
}

// ServeRunSpecFor 组装一次 serve 采样的输入（两条执行路径共用）。
//
// 为什么必须共用：ServeRunSpec 有 6 个字段是「漏了就会静默错」的——
//   - ClientEnv 决定目标地址口径（漏了会把容器客户端当成本机，解析出 127.0.0.1）；
//   - RuntimeEnv 随结果透出，缺了用户无法判断「谁跑在哪」；
//   - NetworkName 决定客户端能否与 serve 同网络；
//   - Concurrency / RequestRate 决定负载；
//   - WarmupSeconds 决定预热；
//   - Rounds 决定窗口数（<3 会被 RunServe 入口硬拒绝，C10-2）。
//
// Target / WorkDir / DurationSeconds 故意不填：RunServe 会按 serve 句柄与窗口时长覆盖它们，
// 填了也会被忽略，而「填了却没用」最容易被误读成「平台没按我的配置打」。
func ServeRunSpecFor(runSpec benchmark.RunSpec, wl benchmark.Workload, rounds int, actx *adapter.Context) benchmark.ServeRunSpec {
	spec := benchmark.ServeRunSpec{
		RunSpec:        runSpec,
		WorkloadObject: wl.Object,
		Load: adapter.LoadSpec{
			Concurrency: wl.Concurrency,
			RequestRate: wl.RequestRate,
		},
		Rounds:        rounds,
		WarmupSeconds: wl.WarmupSeconds,
	}
	if actx != nil {
		spec.ClientEnv = actx.ClientEnvironment()
		spec.RuntimeEnv = actx.RuntimeEnvironment()
		spec.NetworkName = actx.EvalNetworkName()
	}
	return spec
}

// ResolveEvalModeFor 解析「本次运行用哪种候选评价模式」，是 serve 分流判定的**唯一**实现。
//
// 三种来源，优先级从高到低：
//  1. 调用方显式指定（含「显式要求 once」这条用户可读原因）；
//  2. 自动判定 benchmark.ResolveEvalMode（能力声明 + ServeEndpoint + runtime 是否容器 + 分发闸）；
//  3. 降级：判定为 serve 但没注入 ServeRunner → 记成接线缺陷并回退 once。
//
// 为什么收敛成一个函数：规则化引擎与 LLM Runner 两处都要判同一套条件，各写一份必然
// 在「第 3 条降级」这类边缘分支上漂移，而漂移的后果是「判定 serve 却按 once 跑」——
// 指标名与量纲全不同，用户拿到的报告看起来正常但完全不可比。
//
// dispatchEnabled 传「本路径是否真的会把请求分发出去」：serve 必须强制进程内执行
// （分发请求不携带执行环境，worker 上不存在 serve 容器）。
func ResolveEvalModeFor(a adapter.Adapter, actx *adapter.Context, explicit benchmark.EvalMode,
	dispatchEnabled, serveRunnerReady bool) benchmark.EvalModeDecision {
	switch explicit {
	case benchmark.EvalModeServe:
		if !serveRunnerReady {
			return benchmark.EvalModeDecision{Mode: benchmark.EvalModeOnce, Reason: ReasonNoServeRunner}
		}
		return benchmark.EvalModeDecision{Mode: benchmark.EvalModeServe}
	case benchmark.EvalModeOnce:
		return benchmark.EvalModeDecision{Mode: benchmark.EvalModeOnce, Reason: ReasonEvalModeForced}
	}
	decision := benchmark.ResolveEvalMode(a, actx, dispatchEnabled)
	if decision.IsServe() && !serveRunnerReady {
		return benchmark.EvalModeDecision{Mode: benchmark.EvalModeOnce, Reason: ReasonNoServeRunner}
	}
	return decision
}
