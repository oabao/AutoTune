package controlplane

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件实现 ④-5a：预热策略与 readiness 结果。
//
// 依据：用户拍板（docs/design/phase-4-consensus.md §1.2）
//
// 用户拍板：**按错误类型分流**，不一律阻断也不一律忽略。
//
//	程序未启动 / 依赖不可达 / 部署失败       ⇒ 阻断
//	瞬时抖动，正式轮次正常、正确性通过        ⇒ 记 warmup_degraded 后继续
//	Adapter 声明预热是 readiness gate 且未就绪 ⇒ 阻断
//	Adapter 不支持预热                        ⇒ 跳过，不算失败
//
// 为什么必须分流——
//
//	一律忽略（改造前 `_, _ = a.Benchmark(actx)`）时：
//	  程序根本没起来，后面 3 轮全是垃圾数据，而报告看起来完全正常 ——
//	  因为每轮都「成功」返回了数字。
//	一律阻断时：
//	  一次瞬时抖动就废掉整次实验，重试预算消耗变快，
//	  而抖动的成因往往与候选无关（宿主机噪声、GC 时机）。

// WarmupPolicy 是预热失败策略。
type WarmupPolicy string

const (
	// WarmupPolicyWarnAndContinue 表示抖动时降级继续（通用程序的默认）。
	WarmupPolicyWarnAndContinue WarmupPolicy = "WARN_AND_CONTINUE"
	// WarmupPolicyBlockOnNotReady 表示任何失败都阻断
	// （长驻服务、分布式适配器：预热是建立连接/加载缓存 /
	// JIT 就绪的必要步骤，不是「优化」）。
	WarmupPolicyBlockOnNotReady WarmupPolicy = "BLOCK_ON_NOT_READY"
)

// WarmupInput 是一次预热的输入。
type WarmupInput struct {
	ExperimentID string
	// WarmupSeconds 为 0 表示无需预热。
	WarmupSeconds int
	// Policy 是失败策略。
	Policy WarmupPolicy
}

// WarmupFailureStage 表示预热失败发生在**哪个阶段**。
//
// 这是**结构化信号**，不是从 Reason 反推的结论（F12）。
//
// 为什么必须是独立的字段而不是关键词匹配 Reason：
//
//	Reason 是**自由文本**，给人读的。用它对机器判定会得到两个错误语义：
//
//	  ① 同一事实、措辞不同 ⇒ 结论不同
//	     "首轮预热超时"        ⇒ 命中 "首轮"  ⇒ FIRST_ROUND
//	     "超时发生在预热的第一轮" ⇒ 两组都不命中 ⇒ UNKNOWN
//	  ② 文案同时命中两类关键词时，结论取决于源码里 for 循环的先后
//	     "首轮崩溃后重连成功" 既像 FIRST_ROUND 又像 ALL
//
//	结论必须由**事实**决定，不能由文案和循环顺序决定。
//
// 谁能给出这个信号：**执行预热的一方**（Adapter / Warmer）。
// 只有它知道失败发生在第几轮、后续轮次是否恢复。
// 它通过 adapter.Result.Data[WarmupFailureStageKey] 上报。
type WarmupFailureStage string

const (
	// WarmupFailureStageUnspecified 表示**未提供**结构化阶段信号。
	//
	// 这是零值，也是默认值。语义是「不知道」——不是「没有失败」。
	// 判定侧必须把它当成 UNKNOWN（按全部轮次保守处理），
	// **绝不能**从 Reason 文案猜一个出来。
	WarmupFailureStageUnspecified WarmupFailureStage = ""
	// WarmupFailureStageFirstRound 表示失败只发生在预热首轮，
	// 后续轮次恢复正常（典型：首轮连接池未建立、首轮 JIT 未完成）。
	WarmupFailureStageFirstRound WarmupFailureStage = "FIRST_ROUND"
	// WarmupFailureStageSteadyState 表示失败持续到稳态
	// （典型：进程反复崩溃、依赖间歇不可达、环境一直抖动）。
	WarmupFailureStageSteadyState WarmupFailureStage = "STEADY_STATE"
)

// WarmupFailureStageKey 是 Adapter 在 adapter.Result.Data 里上报
// 「预热失败阶段」的结构化键。
//
// 取值应为 WarmupFailureStage 的字符串形式（FIRST_ROUND / STEADY_STATE）。
// 无法上报时**不要填**：留空 ⇒ 平台诚实判 UNKNOWN。
// 不要填一个「看起来对」的值——那会把不确定性变成假结论。
const WarmupFailureStageKey = "warmup_failure_stage"

// WarmupFailureKind 是预热失败的**结构化类别**。
//
// 与 Stage 分离，因为两者回答不同问题：
//
//	Stage 回答「影响多大范围」（决定样本是否可用）
//	Kind  回答「算谁的错」（决定重试还是换候选）
//
// 由 CodedError 的错误码映射而来（见 warmupFailureKindOf）。
// 没有结构化错误码时留空 ⇒ 归因退回关键词表（弱证据，方向保守）。
type WarmupFailureKind string

const (
	// WarmupFailureKindUnspecified 表示未提供结构化类别。
	WarmupFailureKindUnspecified WarmupFailureKind = ""
	// WarmupFailureKindCandidateDefect 表示候选内容本身有问题。
	WarmupFailureKindCandidateDefect WarmupFailureKind = "CANDIDATE_DEFECT"
	// WarmupFailureKindDependency 表示外部依赖不可达/饱和。
	WarmupFailureKindDependency WarmupFailureKind = "DEPENDENCY_UNAVAILABLE"
	// WarmupFailureKindInfrastructure 表示执行面/环境问题。
	WarmupFailureKindInfrastructure WarmupFailureKind = "INFRASTRUCTURE"
	// WarmupFailureKindUnknown 表示 Code 已给但平台未登记该类别。
	WarmupFailureKindUnknown WarmupFailureKind = "UNKNOWN"
)

// WarmupOutput 是预热结果。
type WarmupOutput struct {
	// Skipped 表示未执行预热（不支持或 WarmupSeconds=0）。
	Skipped bool `json:"skipped"`
	// SkipReason 说明为什么跳过。
	SkipReason string `json:"skip_reason,omitempty"`
	// Degraded 表示预热失败但选择继续。
	//
	// 必须记录：报告里要能看出「这次预热是降级的、样本可能偏冷」。
	// 只存在于中间返回值时，用户看到的是一个完整成功的结果。
	Degraded bool `json:"degraded"`
	// Blocked 表示预热失败且必须阻断。
	Blocked bool `json:"blocked"`
	// FailureStage 是失败阶段的**结构化信号**（决定降级影响范围）。
	//
	// 零值 = 未提供 ⇒ 判定侧判 UNKNOWN。详见 WarmupFailureStage。
	FailureStage WarmupFailureStage `json:"failure_stage,omitempty"`
	// FailureKind 是失败的**结构化类别**（决定归因方向）。
	//
	// 零值 = 未提供 ⇒ 归因退回关键词表。
	FailureKind WarmupFailureKind `json:"failure_kind,omitempty"`
	// Reason 是给人看的说明。
	//
	// **不参与任何机器判定**（F12）。机器判定只读 FailureStage /
	// FailureKind。改文案不应改变任何结论 —— 这是本字段的契约。
	Reason string `json:"reason,omitempty"`
}

// Qualifications 返回应随结果一起持久化的提示项。
//
// 降级必须能追溯到报告里，否则「这次预热是降级的」这个事实
// 在最终结论中完全消失。
func (o WarmupOutput) Qualifications() []string {
	if !o.Degraded {
		return nil
	}
	out := []string{"预热降级：样本可能偏冷，结果未达最佳预热状态"}
	if o.Reason != "" {
		out = append(out, o.Reason)
	}
	return out
}

// WarmupError 是预热阻断的失败分类。
type WarmupError struct {
	Failure DispatchFailure
	Err     error
}

func (e *WarmupError) Error() string {
	return fmt.Sprintf("预热阻断（%s）：%s", e.Failure.Status, e.Failure.Reason)
}

func (e *WarmupError) Unwrap() error { return e.Err }

// Warmer 是预热能力的最小接口。
type Warmer interface {
	Warmup(ctx context.Context) (*adapter.Result, error)
}

// WarmupGateDeclarer 是「预热是 readiness 必要条件」的能力声明。
//
// 声明之后，预热失败即视为程序未就绪 —— **策略不能覆盖这个声明**。
// 长驻服务、分布式适配器的预热承担的是「建立连接、加载缓存、JIT 就绪」，
// 不是「多跑一轮让数字好看」。
type WarmupGateDeclarer interface {
	WarmupIsReadinessGate() bool
}

// WarmupSupporter 声明适配器是否支持预热。
type WarmupSupporter interface {
	SupportsWarmup() bool
}

// RunWarmup 执行预热并按策略分流失败。
//
// 判定顺序（先确定后不确定）：
//
//	① WarmupSeconds == 0                    ⇒ 跳过
//	② 不支持预热                              ⇒ 跳过（不算失败）
//	③ 适配器声明 readiness gate 且失败         ⇒ 阻断（策略不能覆盖）
//	④ 程序未启动 / 依赖不可达                  ⇒ 阻断
//	⑤ 其它失败 + BLOCK 策略                    ⇒ 阻断
//	⑥ 其它失败 + WARN 策略                    ⇒ 降级
func RunWarmup(ctx context.Context, a any, in WarmupInput) (WarmupOutput, error) {
	out := WarmupOutput{}

	// ① 无需预热
	if in.WarmupSeconds <= 0 {
		out.Skipped = true
		out.SkipReason = "WarmupSeconds=0，无需预热"
		return out, nil
	}

	w, ok := a.(Warmer)
	if !ok {
		out.Skipped = true
		out.SkipReason = "适配器无预热能力"
		return out, nil
	}

	// ② 不支持预热
	//
	// 判成失败会把所有不支持预热的适配器的实验都判失败 ——
	// 而它们本来就没有「预热」这个概念。
	if sup, ok := a.(WarmupSupporter); ok && !sup.SupportsWarmup() {
		out.Skipped = true
		out.SkipReason = "适配器声明不支持预热"
		return out, nil
	}

	// 执行预热
	res, err := w.Warmup(ctx)

	// ③ readiness gate：策略不能覆盖能力声明
	isGate := false
	if g, ok := a.(WarmupGateDeclarer); ok {
		isGate = g.WarmupIsReadinessGate()
	}

	// 失败的两种表达方式，都要判：
	//   err != nil                    —— 常规错误
	//   err == nil 但 Status 非 success —— 最容易漏的一处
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
		return out, nil
	}

	// 填**结构化**失败信号（F12）。
	//
	// 这两行是修复的核心：把「从 Reason 文案猜」换成「读结构化来源」。
	//
	//	FailureKind  ← 错误链里有没有 CodedError（强证据，稳定不随文案漂移）
	//	FailureStage ← Adapter 在 Result.Data 里显式上报的阶段
	//
	// 两者都可能拿不到：拿不到就**留空**，判定侧判 UNKNOWN。
	// 这里刻意**不**从 failReason 反推 —— 从文案反推就是把缺陷搬个地方。
	out.FailureKind = warmupFailureKindOf(err)
	out.FailureStage = warmupFailureStageOf(res)

	// ③ readiness gate 优先
	if isGate {
		out.Blocked = true
		out.Reason = "预热是 readiness 必要条件，失败即程序未就绪：" + failReason
		return out, &WarmupError{
			Failure: DispatchFailure{
				Status: experiment.ExperimentInfrastructureInvalid,
				Reason: out.Reason,
			},
			Err: err,
		}
	}

	// ④ 阻断类失败
	//
	// 注意「阻断决策」与「责任归属」是两件事（codex 评审）：
	//   · 阻断决策：这次实验还能不能继续（崩溃/未启动/依赖不可达 ⇒ 不能）
	//   · 责任归属：算谁的错（候选 panic ⇒ 候选；Worker 崩溃 ⇒ 基础设施）
	// 一律归 infra 会让「候选代码 panic」被当成机器问题，
	// 于是同一个 panic 候选被无限重试。
	if isBlockingWarmupFailure(failReason) {
		out.Blocked = true
		out.Reason = "预热遇到阻断类失败：" + failReason
		// 归因分两步，顺序很重要：
		//
		//	① 先判「明确由候选代码导致」⇒ 候选问题
		//	② 否则一律 infra
		//
		// 不能先走 ClassifyFailure 再降级：关键词表认不出 "panic: "
		// 这类候选崩溃（它不在 build 词表里），降级会把候选问题
		// 错标成 infra。
		var f DispatchFailure
		if candidateAttributableWarmupFailure(out.FailureKind, failReason) {
			f = DispatchFailure{
				Status:           experiment.ExperimentFailed,
				CandidateProblem: true,
				Reason:           "候选代码在预热阶段崩溃：" + failReason,
			}
		} else {
			// 复用结构化入口处理依赖/超时类
			f = ClassifyFailure(fmt.Errorf("%s", failReason))
			// 预热阶段的 "build failed" 不归罪候选（构建已在 ④-4b 做过）
			if f.CandidateProblem {
				f = DispatchFailure{
					Status: experiment.ExperimentInfrastructureInvalid,
					Reason: "预热阶段失败（非候选内容问题）：" + failReason,
				}
			}
		}
		return out, &WarmupError{Failure: f, Err: err}
	}

	// ⑤ BLOCK 策略
	if in.Policy == WarmupPolicyBlockOnNotReady {
		out.Blocked = true
		out.Reason = "预热失败且策略为 BLOCK_ON_NOT_READY：" + failReason
		return out, &WarmupError{
			Failure: DispatchFailure{
				Status: experiment.ExperimentInfrastructureInvalid,
				Reason: out.Reason,
			},
			Err: err,
		}
	}

	// ⑥ WARN 策略 ⇒ 降级
	//
	// 与 ④-3 的兜底方向一致（认不出判可重试），但预热这里
	// 降级比阻断更合适：预热本身不采数据，失败的影响是
	// 「样本可能偏冷」而非「数据无效」—— 真正无效的数据
	// 会在正式轮次的正确性检查里暴露。
	out.Degraded = true
	out.Reason = "预热失败但选择继续（样本可能偏冷）：" + failReason
	return out, nil
}

// blockingWarmupKeywords 是「必须阻断」的预热失败关键词。
//
// 与 ④-3 的失败分类共享同一套判断方向，但这里的判定更窄：
// 只有「程序根本没起来」与「依赖不可用」两类必须阻断。
// 其余（超时、抖动、未知）走策略。
var blockingWarmupKeywords = []string{
	// 程序根本没起来
	"program not started", "process exited", "deploy failed",
	"程序未启动",
	// 预热期间崩溃：程序活着但一加压就挂 —— 后面的正式轮次
	// 只会更糟，继续跑毫无意义。
	"crashed", "panic", "segmentation fault", "fatal error",
	"崩溃",
	// 依赖不可用
	"dependency unavailable", "dependency not ready",
	"connection refused", "no such host",
	"依赖不可达", "依赖不可用",
}

// candidateCrashKeywords 是「明确由候选代码导致」的崩溃。
//
// 与 blockingWarmupKeywords 分开，因为语义不同：
//   · blocking 回答「要不要阻断」
//   · candidateCrash 回答「算谁的错」
//
// 只有「候选自己的代码在预热时崩溃」才归罪候选。
// Worker/Sandbox 崩溃、依赖进程崩溃都不是候选的问题 ——
// 而归罪候选的代价是不可修复的（候选被永久淘汰）。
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

// isCandidateAttributableWarmupFailure 判断预热失败能否归罪候选代码。
//
// 方向与全局规则一致：**认不出的不归罪候选**（infra 可重试方向）。
// 归罪候选是不可修复的（永久淘汰），所以宁可多试一次。
//
// 这是**弱证据**路径：只在没有结构化 FailureKind 时使用。
// 强证据路径见 candidateAttributableWarmupFailure。
func isCandidateAttributableWarmupFailure(reason string) bool {
	lower := strings.ToLower(reason)
	for _, k := range candidateCrashKeywords {
		if strings.Contains(lower, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// candidateAttributableWarmupFailure 按**证据强度**判定归因（F12 同源缺陷）。
//
// 优先级：
//
//	① 结构化 FailureKind 存在 ⇒ 按它判（强证据，不看文案）
//	② 否则                   ⇒ 退回关键词表（弱证据，方向保守）
//
// 为什么需要这一层：只靠关键词时，`"panic: "` 换个写法（例如 Java 的
// `Exception in thread "main"`）就认不出，同一个候选今天归罪明天不归罪。
// 结构化码把这件事从「文案工程」变成「契约」。
func candidateAttributableWarmupFailure(kind WarmupFailureKind, reason string) bool {
	switch kind {
	case WarmupFailureKindCandidateDefect:
		return true
	case WarmupFailureKindDependency, WarmupFailureKindInfrastructure, WarmupFailureKindUnknown:
		// 明确不是候选的问题：**不要**再让关键词表翻案。
		// 「依赖不可达」的报错里常常带 "panic"（依赖进程自己 panic），
		// 让关键词覆盖结构化结论会重新归罪候选。
		return false
	case WarmupFailureKindUnspecified:
		return isCandidateAttributableWarmupFailure(reason)
	default:
		// 未来新增的 Kind 未在此登记：保守退回弱证据。
		return isCandidateAttributableWarmupFailure(reason)
	}
}

// warmupFailureKindOf 从错误链里提取**结构化**失败类别。
//
// 只认 CodedError。没有结构化错误码时返回 Unspecified（= 不知道），
// **不读 err.Error() 的文案**。
func warmupFailureKindOf(err error) WarmupFailureKind {
	if err == nil {
		return WarmupFailureKindUnspecified
	}
	var ce CodedError
	if !errors.As(err, &ce) {
		return WarmupFailureKindUnspecified
	}
	switch ce.FailureCode() {
	case CodeBuildFailed, CodeCompileError, CodeCorrectnessFailed:
		return WarmupFailureKindCandidateDefect
	case CodeDependencyUnavailable, CodeDependencySaturated:
		return WarmupFailureKindDependency
	case CodeLeaseLost, CodeWorkerUnavailable, CodeTimeout,
		CodeResourceExceeded, CodeCancelled, CodeEnvironmentInvalid:
		return WarmupFailureKindInfrastructure
	default:
		// Code 给了但平台未登记 ⇒ 明确「不知道类别」，
		// 与「未提供 Code」区分：前者说明执行面已经尽力上报。
		return WarmupFailureKindUnknown
	}
}

// warmupFailureStageOf 从适配器结果里提取**结构化**失败阶段。
//
// 只读 adapter.Result.Data 里显式上报的键。缺失 / 类型不符 / 取值不认识
// ⇒ Unspecified。**绝不**退回到读 res.Error 的文案。
func warmupFailureStageOf(res *adapter.Result) WarmupFailureStage {
	if res == nil || len(res.Data) == 0 {
		return WarmupFailureStageUnspecified
	}
	raw, ok := res.Data[WarmupFailureStageKey]
	if !ok {
		return WarmupFailureStageUnspecified
	}
	var s string
	switch v := raw.(type) {
	case string:
		s = v
	case WarmupFailureStage:
		s = string(v)
	default:
		// 类型不符：上报方给错了格式。不能猜，如实留空。
		return WarmupFailureStageUnspecified
	}
	switch WarmupFailureStage(strings.ToUpper(strings.TrimSpace(s))) {
	case WarmupFailureStageFirstRound:
		return WarmupFailureStageFirstRound
	case WarmupFailureStageSteadyState:
		return WarmupFailureStageSteadyState
	default:
		return WarmupFailureStageUnspecified
	}
}

// isBlockingWarmupFailure 判断预热失败是否属于必须阻断的类型。
func isBlockingWarmupFailure(reason string) bool {
	lower := strings.ToLower(reason)
	for _, k := range blockingWarmupKeywords {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}
