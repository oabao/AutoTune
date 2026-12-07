// Package warmup 收敛「预热失败如何分流」的判定规则。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §1.2（用户拍板，不可再讨论）
//
//	预热失败原因                                 处理
//	程序未启动 / 依赖不可达 / 部署失败            阻断（INFRASTRUCTURE_INVALID）
//	瞬时抖动，正式轮次正常、正确性通过             记 warmup_degraded 后继续
//	Adapter 声明预热是 readiness gate 且未就绪     阻断
//	预热阶段发现数据集/服务端/依赖不可用           阻断
//	Adapter 不支持预热                            直接跳过，不算失败
//
// # 为什么这个包存在（而不是把规则写在调用方）
//
// 同一套规则有两个消费者：
//
//	internal/benchmark    —— 实际执行预热的路径（Runner / Worker 都走它）
//	internal/controlplane —— 阶段化的 ④ 流水线（节点 11）
//
// 而 `internal/benchmark` **不能** import `internal/controlplane`
// （controlplane → benchmark 已存在，反过去成环）。规则若写在 controlplane 里，
// 真实执行路径就只能放弃复用、另写一套 —— 那正是「两套判定各写各的、
// 结论随调用顺序漂移」的来源。
//
// 因此把规则下沉到这里（本包只依赖 internal/adapter 与标准库，无环），
// controlplane 侧改为复用本包的判定函数（见 warmup_stage.go 的类型别名与委托）。
package warmup

import (
	"errors"
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// ============================================================
// 失败类别（Kind）：回答「算谁的错 / 有多严重」
// ============================================================

// Kind 是预热失败的**结构化类别**。
//
// 与 Stage 分离，因为两者回答不同问题：
//
//	Stage 回答「影响多大范围」（决定样本是否可用）
//	Kind  回答「这算哪一类失败」（决定阻断还是降级、归因给谁）
type Kind string

const (
	// KindUnspecified 表示未提供结构化类别（零值 = 不知道）。
	//
	// 语义是「不知道」而不是「没有失败」。判定侧必须退回弱证据（关键词表），
	// 并如实记录这是一次**未结构化**的判定。
	KindUnspecified Kind = ""
	// KindProgramNotStarted 表示程序根本没起来（未启动 / 部署失败 / 可执行物缺失）。
	//
	// 这是设计表里的第一行，也是本次修复针对的形态：程序起不来时，
	// 后续正式轮次采到的不是「偏冷的数字」而是垃圾，必须阻断。
	KindProgramNotStarted Kind = "PROGRAM_NOT_STARTED"
	// KindDependency 表示外部依赖不可达/饱和。
	KindDependency Kind = "DEPENDENCY_UNAVAILABLE"
	// KindCandidateDefect 表示候选内容本身有问题（预热期间崩溃）。
	KindCandidateDefect Kind = "CANDIDATE_DEFECT"
	// KindTransient 表示瞬时抖动（首轮冷启动超时、宿主机噪声、GC 时机）。
	KindTransient Kind = "TRANSIENT"
	// KindInfrastructure 表示执行面/环境问题（租约、超时、资源、环境不一致）。
	KindInfrastructure Kind = "INFRASTRUCTURE"
	// KindUnknown 表示上报方给了 Code 但平台未登记该类别。
	KindUnknown Kind = "UNKNOWN"
)

// blockingKinds 是「结构化类别 ⇒ 必须阻断」的集合。
//
// 只有设计表里明确要阻断的三类：程序未启动、依赖不可用、候选在预热期崩溃。
// 超时 / 资源 / 租约等（KindInfrastructure）**不**在此列：它们的成因往往与
// 候选无关（宿主机噪声），一律阻断会让一次抖动废掉整次实验。
var blockingKinds = map[Kind]bool{
	KindProgramNotStarted: true,
	KindDependency:        true,
	KindCandidateDefect:   true,
}

// IsBlockingKind 判断某个**结构化**类别是否必须阻断。
func IsBlockingKind(k Kind) bool { return blockingKinds[k] }

// ============================================================
// 失败阶段（Stage）：回答「影响多大范围」
// ============================================================

// Stage 表示预热失败发生在哪个阶段。
//
// 这是**结构化信号**，不是从 Reason 反推的结论（F12）。
// 谁能给出这个信号：**执行预热的一方**（Adapter / Warmer）——
// 只有它知道失败发生在第几轮、后续轮次是否恢复。
// 它通过 adapter.Result.Data[StageKey] 上报。
type Stage string

const (
	// StageUnspecified 表示**未提供**结构化阶段信号（零值 = 不知道）。
	//
	// 判定侧必须把它当成 UNKNOWN（按全部轮次保守处理），
	// **绝不能**从 Reason 文案猜一个出来。
	StageUnspecified Stage = ""
	// StageFirstRound 表示失败只发生在预热首轮，后续轮次恢复正常。
	StageFirstRound Stage = "FIRST_ROUND"
	// StageSteadyState 表示失败持续到稳态（进程反复崩溃、依赖间歇不可达）。
	StageSteadyState Stage = "STEADY_STATE"
)

// StageKey 是 Adapter 在 adapter.Result.Data 里上报「预热失败阶段」的结构化键。
//
// 取值应为 Stage 的字符串形式（FIRST_ROUND / STEADY_STATE）。
// 无法上报时**不要填**：留空 ⇒ 平台诚实判 UNKNOWN。
const StageKey = "warmup_failure_stage"

// ============================================================
// 结构化错误（强证据）
// ============================================================

// Coder 是「自带预热失败类别」的错误契约。
//
// 有它就不看错误文案：文案是给人读的，措辞一变（"program not started" /
// "程序未启动" / "exec: no such file or directory"）判定结果就漂移，
// 同一类失败今天阻断明天降级。结构化码把这件事从「文案工程」变成「契约」。
type Coder interface {
	error
	// WarmupFailureKind 返回预热的失败类别。
	WarmupFailureKind() Kind
}

// CodedError 是 Coder 的通用实现，供 Adapter / 执行层直接返回。
//
// 用法：
//
//	return nil, warmup.NewCodedError(warmup.KindProgramNotStarted,
//	    "启动失败：可执行物缺失", err)
//
// 包装不会吞掉原始错误：Unwrap 保留整条错误链，调用方仍可用 errors.Is 判定。
type CodedError struct {
	// K 是失败类别。
	K Kind
	// Message 是人可读说明（**不参与**任何机器判定）。
	Message string
	// Cause 是原始错误（可为 nil）。
	Cause error
}

// NewCodedError 构造一个带类别的错误。
func NewCodedError(k Kind, message string, cause error) *CodedError {
	return &CodedError{K: k, Message: message, Cause: cause}
}

// Error 实现 error。
func (e *CodedError) Error() string {
	if e == nil {
		return ""
	}
	msg := strings.TrimSpace(e.Message)
	if e.Cause != nil {
		if msg == "" {
			return e.Cause.Error()
		}
		return msg + "：" + e.Cause.Error()
	}
	if msg == "" {
		return string(e.K)
	}
	return msg
}

// Unwrap 保留原始错误链。
func (e *CodedError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// WarmupFailureKind 实现 Coder。
func (e *CodedError) WarmupFailureKind() Kind {
	if e == nil {
		return KindUnspecified
	}
	return e.K
}

// KindOfError 从错误链里提取**结构化**类别。
//
// 只认 Coder。没有结构化码时返回 (KindUnspecified, false) ——
// **不读** err.Error() 的文案。文案路径在 ClassifyReason 里，且被明确标注为弱证据。
func KindOfError(err error) (Kind, bool) {
	if err == nil {
		return KindUnspecified, false
	}
	var coder Coder
	if !errors.As(err, &coder) {
		return KindUnspecified, false
	}
	return coder.WarmupFailureKind(), true
}

// StageOfResult 从适配器结果里提取**结构化**失败阶段。
//
// 只读 adapter.Result.Data 里显式上报的键。缺失 / 类型不符 / 取值不认识
// ⇒ Unspecified。**绝不**退回到读 res.Error 的文案。
func StageOfResult(res *adapter.Result) Stage {
	if res == nil || len(res.Data) == 0 {
		return StageUnspecified
	}
	raw, ok := res.Data[StageKey]
	if !ok {
		return StageUnspecified
	}
	var s string
	switch v := raw.(type) {
	case string:
		s = v
	case Stage:
		s = string(v)
	default:
		// 类型不符：上报方给错了格式。不能猜，如实留空。
		return StageUnspecified
	}
	switch Stage(strings.ToUpper(strings.TrimSpace(s))) {
	case StageFirstRound:
		return StageFirstRound
	case StageSteadyState:
		return StageSteadyState
	default:
		return StageUnspecified
	}
}

// ============================================================
// 关键词表（弱证据兜底）
// ============================================================

// blockingWarmupKeywords 是「必须阻断」的预热失败关键词。
//
// 与 ④-3 的失败分类（controlplane.ClassifyFailure）共享同一套判断方向，
// 但这里的判定更窄：只有「程序根本没起来」「预热期间崩溃」「依赖不可用」必须阻断。
// 其余（超时、抖动、未知）走策略。
//
// 这是**弱证据**：措辞一变就认不出。因此方向保守 —— 认不出时按策略走，
// 通用程序的策略是 WARN_AND_CONTINUE（不误伤），长驻程序的策略是 BLOCK（不放行）。
var blockingWarmupKeywords = []string{
	// 程序根本没起来
	"program not started", "process exited", "deploy failed",
	"failed to start", "executable not found", "no such file or directory",
	"程序未启动", "启动失败",
	// 预热期间崩溃：程序活着但一加压就挂 —— 后面的正式轮次
	// 只会更糟，继续跑毫无意义。
	"crashed", "panic", "segmentation fault", "fatal error",
	"崩溃",
	// 依赖不可用
	"dependency unavailable", "dependency not ready",
	"connection refused", "no such host",
	"依赖不可达", "依赖不可用",
}

// dependencyKeywords 是「依赖不可达」的窄表（用于给 Kind 归类）。
var dependencyKeywords = []string{
	"dependency unavailable", "dependency not ready",
	"connection refused", "no such host", "dial tcp",
	"依赖不可达", "依赖不可用",
}

// candidateCrashKeywords 是「明确由候选代码导致」的崩溃。
//
// 与 blockingWarmupKeywords 分开，因为语义不同：
//   - blocking 回答「要不要阻断」
//   - candidateCrash 回答「算谁的错」
//
// 只有「候选自己的代码在预热时崩溃」才归罪候选。
// Worker/Sandbox 崩溃、依赖进程崩溃都不是候选的问题 ——
// 归罪候选的代价是不可修复的（候选被永久淘汰）。
var candidateCrashKeywords = []string{
	// Go
	"panic: ", "goroutine stack exceeded",
	// C/C++/Rust
	"segmentation fault", "double free", "stack overflow",
	// Java
	"java.lang.OutOfMemoryError", "java.lang.NullPointerException",
	// 通用：程序自己退出且无外部原因
	"process exited with code 139", "process exited with code 134",
}

// transientKeywords 是「瞬时抖动」的窄表（仅用于归类，不用于阻断）。
var transientKeywords = []string{
	"timeout", "timed out", "deadline exceeded", "connection reset",
	"temporarily unavailable", "超时", "抖动",
}

// IsBlocking 判断预热失败文案是否属于必须阻断的类型（弱证据）。
func IsBlocking(reason string) bool {
	lower := strings.ToLower(reason)
	for _, k := range blockingWarmupKeywords {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}

// IsCandidateAttributable 判断预热失败能否归罪候选代码。
//
// 方向与全局规则一致：**认不出的不归罪候选**（infra 可重试方向）。
// 归罪候选是不可修复的（永久淘汰），所以宁可多试一次。
func IsCandidateAttributable(kind Kind, reason string) bool {
	switch kind {
	case KindCandidateDefect:
		return true
	case KindDependency, KindInfrastructure, KindUnknown, KindProgramNotStarted, KindTransient:
		// 明确不是候选的问题：**不要**再让关键词表翻案。
		// 「依赖不可达」的报错里常常带 "panic"（依赖进程自己 panic），
		// 让关键词覆盖结构化结论会重新归罪候选。
		return false
	case KindUnspecified:
		return containsAny(strings.ToLower(reason), candidateCrashKeywords)
	default:
		// 未来新增的 Kind 未在此登记：保守退回弱证据。
		return containsAny(strings.ToLower(reason), candidateCrashKeywords)
	}
}

// ClassifyReason 按关键词表给失败文案归类（弱证据，永不返回确定性结论）。
//
// 优先级：依赖 > 候选崩溃 > 程序未启动 > 抖动 > 不知道。
//
// 顺序敏感：「依赖不可达」的报错里常常带 "panic"（依赖进程自己 panic），
// 若先判崩溃会把依赖问题错标成候选问题。
func ClassifyReason(reason string) Kind {
	lower := strings.ToLower(reason)
	if containsAny(lower, dependencyKeywords) {
		return KindDependency
	}
	if containsAny(lower, candidateCrashKeywords) {
		return KindCandidateDefect
	}
	if containsAny(lower, blockingWarmupKeywords) {
		return KindProgramNotStarted
	}
	if containsAny(lower, transientKeywords) {
		return KindTransient
	}
	return KindUnspecified
}

// containsAny 判断 msg 是否含任一关键词（msg 必须已小写）。
func containsAny(msg string, keywords []string) bool {
	for _, k := range keywords {
		if strings.Contains(msg, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// ============================================================
// 能力声明（Adapter 说自己属于哪一类）
// ============================================================

// Supporter 声明适配器是否支持预热。
//
// 不支持 ⇒ 直接跳过，**不算失败**。判成失败会把所有没有预热概念的
// 适配器的实验都判失败。
type Supporter interface {
	SupportsWarmup() bool
}

// GateDeclarer 声明「预热是 readiness 必要条件」。
//
// 声明之后，预热失败即视为程序未就绪 —— **策略不能覆盖这个声明**。
// 常驻服务、分布式适配器的预热承担的是「建立连接、加载缓存、JIT 就绪」，
// 不是「多跑一轮让数字好看」。
type GateDeclarer interface {
	WarmupIsReadinessGate() bool
}

// Capability 是一次预热的能力事实（已在声明期归一化，判定期不再猜）。
type Capability struct {
	// Policy 是归一化后的处置策略（未声明时按 Lifecycle 推导）。
	Policy adapter.WarmupMode
	// Supported 表示 Adapter 支持预热。
	Supported bool
	// ReadinessGate 表示预热是 readiness 必要条件（策略不能覆盖）。
	ReadinessGate bool
	// Declared 表示策略来自 Adapter 的**显式声明**（而非 Lifecycle 推导）。
	Declared bool
}

// CapabilityOf 汇总预热相关能力事实。
//
// 入参 a 是适配器实例（可为 nil：此时只看 manifest 声明）。
// 适配器实例上的可选接口优先于 manifest 声明 —— 实例比静态声明更权威，
// 与 remoteJobSpec 里 AdapterID 的取值顺序一致。
func CapabilityOf(a any, manifest *adapter.Manifest) Capability {
	cap := Capability{Policy: adapter.WarmupModeWarnAndContinue, Supported: true}

	if manifest != nil && manifest.CapabilityProfile != nil {
		profile := *manifest.CapabilityProfile
		cap.Policy = profile.EffectiveWarmupPolicy()
		cap.Declared = profile.Warmup != adapter.WarmupModeUnspecified
		cap.Supported = cap.Policy != adapter.WarmupModeNone
		// 只有**显式**声明 BLOCK_ON_NOT_READY 才算 readiness gate 声明；
		// 由 Lifecycle 推导出的 BLOCK 走策略分支（结论相同，但来源不同，
		// Reason 里要能看出是「声明的 gate」还是「推导的策略」）。
		cap.ReadinessGate = profile.Warmup == adapter.WarmupModeBlockOnNotReady
	}

	if s, ok := a.(Supporter); ok {
		cap.Supported = s.SupportsWarmup()
	}
	if g, ok := a.(GateDeclarer); ok && g.WarmupIsReadinessGate() {
		cap.ReadinessGate = true
	}
	return cap
}

// ============================================================
// 分流
// ============================================================

// Request 是一次预热分流的输入。
type Request struct {
	// WarmupSeconds 为 0（或负数）表示无需预热。
	WarmupSeconds int
	// Capability 是声明期归一化的能力事实。
	Capability Capability
	// Err 是预热执行返回的错误。
	Err error
	// Result 是预热执行返回的结果（err 为 nil 也可能失败：Status 非 SUCCESS）。
	Result *adapter.Result
}

// Outcome 是预热分流的结论。
//
// 三态互斥，且**都必须被记录**：Skipped / Degraded / Blocked 任一为真时
// 调用方都要把结论落到结果里。只存在于中间返回值时，
// 用户看到的是一个「看起来正常」的报告。
type Outcome struct {
	// Skipped 表示未执行预热。
	Skipped bool
	// SkipReason 说明为什么跳过。
	SkipReason string
	// Degraded 表示预热失败但选择继续（warmup_degraded）。
	Degraded bool
	// Blocked 表示预热失败且必须阻断。
	Blocked bool
	// Policy 是本次判定使用的策略。
	Policy adapter.WarmupMode
	// Kind 是失败类别（结构化优先，缺失时由关键词表归类；可能仍为 Unspecified）。
	Kind Kind
	// KindStructured 表示 Kind 来自结构化错误码（强证据），否则为弱证据。
	KindStructured bool
	// Stage 是失败阶段的结构化信号（可能为 Unspecified）。
	Stage Stage
	// Reason 是给人看的说明。
	//
	// **不参与任何机器判定**：机器判定只读 Kind / Stage / Policy。
	// 改文案不应改变任何结论 —— 这是本字段的契约。
	Reason string
	// Cause 是原始错误（可为 nil）。
	Cause error
}

// Qualification 返回应随结果一起持久化的告警项（warmup_degraded）。
func (o Outcome) Qualification() []string {
	if !o.Degraded {
		return nil
	}
	out := []string{"预热降级（warmup_degraded）：样本可能偏冷，结果未达最佳预热状态"}
	if o.Reason != "" {
		out = append(out, o.Reason)
	}
	return out
}

// BlockedError 是「预热阻断」的结构化错误。
//
// 为什么必须是一个**可判别的类型**而不是普通 error：
// 上层（controlplane.ClassifyFailure）要据此判 INFRASTRUCTURE_INVALID。
// 靠错误文案匹配太脆 —— 文案一改，实验就被错判成候选问题（不可修复方向）。
type BlockedError struct {
	// Kind 是失败类别。
	Kind Kind
	// Stage 是失败阶段信号。
	Stage Stage
	// Reason 是给人看的说明。
	Reason string
	// Cause 是原始错误。
	Cause error
}

// Error 实现 error。
func (e *BlockedError) Error() string {
	if e == nil {
		return ""
	}
	if e.Reason != "" {
		return e.Reason
	}
	return fmt.Sprintf("预热失败阻断（类别 %s）", e.Kind)
}

// Unwrap 保留原始错误链。
func (e *BlockedError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// WarmupFailureKind 实现 Coder：阻断错误本身也携带结构化类别，
// 这样上层无论从哪一层拿到的都是同一份事实。
func (e *BlockedError) WarmupFailureKind() Kind {
	if e == nil {
		return KindUnspecified
	}
	return e.Kind
}

// Err 返回阻断错误（未阻断时返回 nil）。
func (o Outcome) Err() error {
	if !o.Blocked {
		return nil
	}
	return &BlockedError{Kind: o.Kind, Stage: o.Stage, Reason: o.Reason, Cause: o.Cause}
}

// Run 执行预热并按规则分流。
//
// 判定顺序（先确定后不确定）：
//
//	① WarmupSeconds <= 0          ⇒ 跳过（无需预热）
//	② 不支持预热                   ⇒ 跳过（不算失败）
//	③ 无失败                       ⇒ 正常
//	④ Adapter 声明 readiness gate  ⇒ 阻断（策略不能覆盖声明）
//	⑤ 程序未启动 / 依赖不可达 / 崩溃 ⇒ 阻断
//	⑥ 其它失败 + BLOCK 策略         ⇒ 阻断
//	⑦ 其它失败 + WARN 策略          ⇒ 降级并记录
//
// run 为 nil 时不会执行任何动作（视为无预热执行体，跳过）。
func Run(req Request, run func() (*adapter.Result, error)) Outcome {
	out := Outcome{Policy: req.Capability.Policy.OrDefault()}

	// ① 无需预热
	if req.WarmupSeconds <= 0 {
		out.Skipped = true
		out.SkipReason = "WarmupSeconds=0，无需预热"
		return out
	}
	// ② 不支持预热
	if !req.Capability.Supported {
		out.Skipped = true
		out.SkipReason = "适配器声明不支持预热"
		return out
	}
	if run == nil {
		out.Skipped = true
		out.SkipReason = "无预热执行体"
		return out
	}

	res, err := run()
	return Classify(req, res, err)
}

// Classify 对一次预热执行结果做分流（不负责执行，便于单测每种失败形态）。
func Classify(req Request, res *adapter.Result, err error) Outcome {
	out := Outcome{Policy: req.Capability.Policy.OrDefault()}

	// 失败的两种表达方式，都要判：
	//   err != nil                       —— 常规错误
	//   err == nil 但 Status 非 success  —— 最容易漏的一处
	failed := false
	var failReason string
	if err != nil {
		failed = true
		failReason = err.Error()
	} else if res != nil && res.Status != "" && res.Status != adapter.StatusSuccess {
		failed = true
		failReason = strings.TrimSpace(res.Error)
		if failReason == "" {
			failReason = "适配器返回状态 " + res.Status
		}
	}
	if !failed {
		return out
	}

	// 结构化信号优先，缺失才退回关键词表（弱证据）。
	if kind, ok := KindOfError(err); ok {
		out.Kind, out.KindStructured = kind, true
	} else {
		out.Kind, out.KindStructured = ClassifyReason(failReason), false
	}
	out.Stage = StageOfResult(res)
	out.Cause = err

	// ④ readiness gate：策略不能覆盖能力声明
	if req.Capability.ReadinessGate {
		out.Blocked = true
		out.Reason = "预热是 readiness 必要条件（Adapter 显式声明），失败即程序未就绪：" + failReason
		return out
	}

	// ⑤ 阻断类失败（结构化类别优先；无结构化码时按关键词表）
	blocking := IsBlockingKind(out.Kind)
	if !out.KindStructured {
		blocking = IsBlocking(failReason)
	}
	if blocking {
		out.Blocked = true
		out.Reason = fmt.Sprintf("预热遇到阻断类失败（%s）：%s", describeKind(out.Kind), failReason)
		return out
	}

	// ⑥ BLOCK 策略
	if out.Policy == adapter.WarmupModeBlockOnNotReady {
		out.Blocked = true
		out.Reason = "预热失败且策略为 BLOCK_ON_NOT_READY：" + failReason
		return out
	}

	// ⑦ WARN 策略 ⇒ 降级
	//
	// 降级比阻断更合适：预热本身不采数据，失败的影响是「样本可能偏冷」
	// 而不是「数据无效」—— 真正无效的数据会在正式轮次的正确性检查里暴露。
	out.Degraded = true
	out.Reason = fmt.Sprintf("预热失败但选择继续（%s，样本可能偏冷）：%s", describeKind(out.Kind), failReason)
	return out
}

// describeKind 把类别渲染成可读中文（只用于 Reason，不参与判定）。
func describeKind(k Kind) string {
	switch k {
	case KindProgramNotStarted:
		return "程序未启动/部署失败"
	case KindDependency:
		return "依赖不可用"
	case KindCandidateDefect:
		return "候选代码在预热期崩溃"
	case KindTransient:
		return "瞬时抖动"
	case KindInfrastructure:
		return "执行面/环境问题"
	case KindUnknown:
		return "未登记的失败类别"
	case KindUnspecified:
		return "未归类的失败"
	default:
		return string(k)
	}
}
