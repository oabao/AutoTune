package controlplane

import (
	"context"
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
	// Reason 是给人看的说明。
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
		if isCandidateAttributableWarmupFailure(failReason) {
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
func isCandidateAttributableWarmupFailure(reason string) bool {
	lower := strings.ToLower(reason)
	for _, k := range candidateCrashKeywords {
		if strings.Contains(lower, strings.ToLower(k)) {
			return true
		}
	}
	return false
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
