package controlplane

import (
	"context"
	"errors"
	"strings"

	"rsi-platform/internal/experiment"
	"rsi-platform/internal/warmup"
)

// 本文件实现 ④-3 的「Worker/Sandbox 执行边界」：把底层执行面的失败
// 翻译成 ④ 的语义。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §6.1（④-3）、§7（失败映射）
//
// 这一层不重新实现队列 —— 队列/租约/能力匹配由 internal/worker 负责。
// 本层只回答一个问题：**这个失败该记在谁头上**。
//
// 为什么这个问题必须有唯一答案：
//
//	④ 的结论会经 ③ 的 MapToRoundStatus 变成 ② 看到的六类状态。
//	  「租约丢失」若被记成候选失败 ⇒ ② 以为「这个方向不行」，
//	  一个好候选被永久淘汰；而真相是 Worker 挂了，候选根本没被测过。
//
// 由此得到一条方向性选择（本文件最重要的一条）：
//
//	**认不出的失败判基础设施故障，不判候选问题。**
//	判错方向的两个代价不对称：
//	  判成基础设施 ⇒ 最多多试一次（可修复）
//	  判成候选问题 ⇒ 好候选被永久淘汰（不可修复）

// DispatchFailure 是一次派发/执行失败的分类结果。
type DispatchFailure struct {
	// Status 是 ④ 的执行状态。
	Status experiment.ExperimentStatus
	// InvalidKind 供 ③ 分流六类状态（INFRA / DEPENDENCY）。
	InvalidKind InvalidKind
	// CandidateProblem 标记「这是候选自己的问题」。
	//
	// 单独立一个布尔而不只看 Status：Status 是 ④ 的枚举，
	// 而「要不要换候选」是 ③/② 的决策依据。两者语义不同层，
	// 让下游从 Status 反推 CandidateProblem 会写成散落各处的 switch。
	CandidateProblem bool
	// Reason 是给人看的中文原因。
	Reason string
}

// ToFailureFlags 把分类结果转成 ④-1 的失败标志位。
//
// 必须在同一处转换：两套分类各写各的时，「租约丢失」在一处是 infra、
// 在另一处是候选问题 —— 而最终落库的只有一个值，
// 谁覆盖谁取决于调用顺序。
func (f DispatchFailure) ToFailureFlags() experiment.FailureFlags {
	switch f.Status {
	case experiment.ExperimentCancelled:
		return experiment.FailureFlags{Cancelled: true}
	case experiment.ExperimentTimeout:
		return experiment.FailureFlags{TimedOut: true}
	case experiment.ExperimentResourceExceeded:
		return experiment.FailureFlags{ResourceExceeded: true}
	case experiment.ExperimentEnvironmentInvalid:
		return experiment.FailureFlags{EnvironmentInvalid: true}
	case experiment.ExperimentInfrastructureInvalid:
		return experiment.FailureFlags{InfrastructureInvalid: true}
	case experiment.ExperimentFailed:
		// 走到这里且标了候选问题 ⇒ 正确性/候选内容问题
		if f.CandidateProblem {
			return experiment.FailureFlags{CorrectnessFailed: true}
		}
		return experiment.FailureFlags{InfrastructureInvalid: true}
	default:
		// 未知状态一律按基础设施故障处理（可重试方向）
		return experiment.FailureFlags{InfrastructureInvalid: true}
	}
}

// 失败原因的关键词表。
//
// 用关键词而不是结构化错误码：底层 internal/worker / adapter / sandbox
// 各自返回 error，改造它们加错误码是大工程且会影响既有测试。
// 关键词表的代价是「措辞一变就认不出」——
// 但配合「认不出判 infra」的兜底方向，认不出的代价只是多试一次，
// 不会把好候选淘汰。
var (
	leaseLostKeywords = []string{
		"lease expired", "lease not found", "lease lost",
		"lease_", "worker offline", "worker not found",
		"worker unavailable", "no online worker",
	}
	timeoutKeywords = []string{
		"timeout", "timed out", "deadline exceeded", "超时",
	}
	resourceKeywords = []string{
		"out of memory", "oom", "resource exceeded", "resource insufficient",
		"cpu limit", "disk full", "no space left", "内存不足", "资源超限",
	}
	dependencyKeywords = []string{
		"dependency unavailable", "dependency not ready", "connection refused",
		"no such host", "dial tcp", "依赖不可达", "依赖不可用",
	}
	// 候选问题：构建失败、语法错误、编译错误。
	//
	// 只认「确定性」的编译/语法错误。依赖下载失败虽然也发生在构建阶段，
	// 但它不是候选的错 —— 所以必须用更具体的关键词，
	// 且依赖类关键词先于构建类匹配（见 ClassifyDispatchFailure 的顺序）。
	buildErrorKeywords = []string{
		"build failed", "compile error", "compilation failed",
		"syntax error", "undefined:", "cannot find package",
		"构建失败", "编译失败", "语法错误",
	}
)

// ClassifyDispatchFailure 判定一次失败该记在谁头上。
//
// 判定顺序（先具体后笼统，顺序敏感）：
//
//	① ctx 超时 / 取消      —— 这两个是 context 的哨兵，最确定
//	② 依赖不可达           —— 必须在「构建失败」之前判：
//	                          依赖下载失败也报 "build failed"，
//	                          但那是环境问题不是候选问题
//	③ 租约丢失 / Worker 不可用 ⇒ 基础设施
//	④ 资源超限（OOM 等）   ⇒ 资源超限
//	⑤ 构建/编译错误        ⇒ 候选问题
//	⑥ 其它                 ⇒ 基础设施（兜底方向见文件头）
func ClassifyDispatchFailure(err error) DispatchFailure {
	if err == nil {
		return DispatchFailure{Reason: "无错误"}
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return DispatchFailure{
			Status: experiment.ExperimentTimeout,
			Reason: "执行超时",
		}
	}
	if errors.Is(err, context.Canceled) {
		return DispatchFailure{
			Status: experiment.ExperimentCancelled,
			Reason: "执行被取消",
		}
	}

	msg := strings.ToLower(err.Error())

	// ② 依赖不可达：必须在构建类之前。
	// 依赖下载失败也报 "build failed"，但它不是候选的错。
	if containsAny(msg, dependencyKeywords) {
		return DispatchFailure{
			Status:      experiment.ExperimentInfrastructureInvalid,
			InvalidKind: InvalidDependency,
			Reason:      "依赖不可达：" + err.Error(),
		}
	}
	if containsAny(msg, leaseLostKeywords) {
		return DispatchFailure{
			Status: experiment.ExperimentInfrastructureInvalid,
			Reason: "Worker 租约丢失或不可用（候选未被实际执行）：" + err.Error(),
		}
	}
	// 文本型超时（非 context 哨兵）
	if containsAny(msg, timeoutKeywords) {
		return DispatchFailure{
			Status: experiment.ExperimentTimeout,
			Reason: "执行超时：" + err.Error(),
		}
	}
	if containsAny(msg, resourceKeywords) {
		return DispatchFailure{
			Status: experiment.ExperimentResourceExceeded,
			Reason: "资源超限：" + err.Error(),
		}
	}
	if containsAny(msg, buildErrorKeywords) {
		return DispatchFailure{
			Status:           experiment.ExperimentFailed,
			CandidateProblem: true,
			Reason:           "候选内容导致构建/编译失败：" + err.Error(),
		}
	}

	// ⑥ 兜底：基础设施故障（可重试方向）
	//
	// 这一条是刻意的方向选择：
	//   判成基础设施 ⇒ 最多多试一次（可修复）
	//   判成候选问题 ⇒ 好候选被永久淘汰（不可修复）
	return DispatchFailure{
		Status: experiment.ExperimentInfrastructureInvalid,
		Reason: "未识别的执行失败，按基础设施故障处理（可重试）：" + err.Error(),
	}
}

// containsAny 判断 msg 是否含任一关键词。
func containsAny(msg string, keywords []string) bool {
	for _, k := range keywords {
		if strings.Contains(msg, k) {
			return true
		}
	}
	return false
}

// ============================================================
// 结构化失败（codex 评审要求：关键词表降为兜底）
// ============================================================

// FailureCode 是稳定的失败错误码。
//
// 为什么必须有它（codex 评审的核心意见）：
//
//	关键词表是**脆弱**的：`"connection reset by peer"`、TLS 证书错误、
//	registry rate limit、DNS SERVFAIL 都不在词表里，而
//	「措辞一变就认不出」意味着分类结果随错误文案漂移 ——
//	同一类故障今天判 infra、明天判候选问题。
//
//	结构化错误让分类**不依赖措辞**：Adapter / Worker / Builder
//	在出错时给出稳定的 Code，控制面按 Code 判定。
//	关键词表只保留给旧 Adapter 兜底，且兜底结果固定为
//	INFRASTRUCTURE_INVALID（可重试方向）。
type FailureCode string

const (
	// CodeLeaseLost 表示 Worker 租约丢失/过期。
	CodeLeaseLost FailureCode = "LEASE_LOST"
	// CodeWorkerUnavailable 表示 Worker 离线或不可用。
	CodeWorkerUnavailable FailureCode = "WORKER_UNAVAILABLE"
	// CodeTimeout 表示执行超时。
	CodeTimeout FailureCode = "TIMEOUT"
	// CodeResourceExceeded 表示资源超限（OOM / CPU / 磁盘）。
	CodeResourceExceeded FailureCode = "RESOURCE_EXCEEDED"
	// CodeDependencyUnavailable 表示外部依赖不可达。
	CodeDependencyUnavailable FailureCode = "DEPENDENCY_UNAVAILABLE"
	// CodeDependencySaturated 表示依赖容量饱和。
	CodeDependencySaturated FailureCode = "DEPENDENCY_SATURATED"
	// CodeBuildFailed 表示构建失败（候选内容导致）。
	CodeBuildFailed FailureCode = "BUILD_FAILED"
	// CodeCompileError 表示编译错误（候选内容导致）。
	CodeCompileError FailureCode = "COMPILE_ERROR"
	// CodeCorrectnessFailed 表示正确性验证失败（候选内容导致）。
	CodeCorrectnessFailed FailureCode = "CORRECTNESS_FAILED"
	// CodeCancelled 表示被取消。
	CodeCancelled FailureCode = "CANCELLED"
	// CodeEnvironmentInvalid 表示环境/契约不一致。
	CodeEnvironmentInvalid FailureCode = "ENVIRONMENT_INVALID"
	// CodeUnknown 表示未识别的失败（兜底 infra）。
	CodeUnknown FailureCode = "UNKNOWN"
)

// CodedError 是带稳定错误码的错误。
//
// 实现这个接口的错误**优先按 Code 分类**，关键词表不参与。
type CodedError interface {
	error
	FailureCode() FailureCode
}

// ClassifyDispatchFailureCoded 按结构化错误码分类（优先路径）。
//
// 返回 (分类结果, 是否走了结构化路径)。
// 走结构化路径时**完全不看错误文案** —— 这是它与
// ClassifyDispatchFailure 的根本区别。
func ClassifyDispatchFailureCoded(err error) (DispatchFailure, bool) {
	if err == nil {
		return DispatchFailure{Reason: "无错误"}, false
	}
	var ce CodedError
	if !errors.As(err, &ce) {
		return DispatchFailure{}, false
	}
	return dispatchFailureOfCode(ce.FailureCode(), err), true
}

// dispatchFailureOfCode 把错误码映射成失败分类。
func dispatchFailureOfCode(code FailureCode, err error) DispatchFailure {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	switch code {
	case CodeCancelled:
		return DispatchFailure{
			Status: experiment.ExperimentCancelled,
			Reason: "执行被取消",
		}
	case CodeTimeout:
		return DispatchFailure{Status: experiment.ExperimentTimeout, Reason: "执行超时：" + msg}
	case CodeResourceExceeded:
		return DispatchFailure{
			Status: experiment.ExperimentResourceExceeded,
			Reason: "资源超限：" + msg,
		}
	case CodeEnvironmentInvalid:
		return DispatchFailure{
			Status: experiment.ExperimentEnvironmentInvalid,
			Reason: "环境无效：" + msg,
		}
	case CodeDependencyUnavailable, CodeDependencySaturated:
		// 两者都归依赖类：③ 侧都映射成 DEPENDENCY_SATURATED。
		// 区别是「不可达」重试可能成功，「饱和」需要扩容 ——
		// 但对「这次实验作废」的判断是一致的。
		return DispatchFailure{
			Status:      experiment.ExperimentInfrastructureInvalid,
			InvalidKind: InvalidDependency,
			Reason:      "依赖不可用（" + string(code) + "）：" + msg,
		}
	case CodeBuildFailed, CodeCompileError:
		return DispatchFailure{
			Status:           experiment.ExperimentFailed,
			CandidateProblem: true,
			Reason:           "候选内容导致构建/编译失败：" + msg,
		}
	case CodeCorrectnessFailed:
		return DispatchFailure{
			Status:           experiment.ExperimentFailed,
			CandidateProblem: true,
			Reason:           "正确性验证失败：" + msg,
		}
	case CodeLeaseLost, CodeWorkerUnavailable:
		return DispatchFailure{
			Status: experiment.ExperimentInfrastructureInvalid,
			Reason: "Worker 租约丢失或不可用（候选未被实际执行）：" + msg,
		}
	default:
		// 未登记的 Code 走 infra（与关键词兜底方向一致）
		return DispatchFailure{
			Status: experiment.ExperimentInfrastructureInvalid,
			Reason: "未识别的失败码 " + string(code) + "：" + msg,
		}
	}
}

// ClassifyFailure 是**推荐使用的入口**：先看结构化错误码，
// 没有再退回关键词表。
//
// 新代码都应该调它。直接调 ClassifyDispatchFailure 会绕过
// 结构化路径 —— 而那正是 codex 评审要求消除的脆弱点。
func ClassifyFailure(err error) DispatchFailure {
	if f, ok := classifyWarmupBlocked(err); ok {
		return f
	}
	if f, ok := ClassifyDispatchFailureCoded(err); ok {
		return f
	}
	return ClassifyDispatchFailure(err)
}

// classifyWarmupBlocked 把「预热阻断」错误翻译成 ④ 的执行状态。
//
// 为什么要单独这一条（P0-1）：
//
//	预热阻断是**在采集之前**就已确定的结论（程序未启动 / 依赖不可达 / 未就绪），
//	它必须稳定地判成 INFRASTRUCTURE_INVALID。若依赖关键词表兜底，
//	"program not started" 之类文案一变就会落进「未识别 ⇒ infra 可重试」，
//	甚至被误判成候选问题 —— 而「候选问题」是不可修复方向（好候选被永久淘汰）。
//
// 归因规则与 warmup_stage.go 一致：
//
//	候选在预热期崩溃 ⇒ 候选问题（ExperimentFailed + CandidateProblem）
//	依赖不可用       ⇒ INFRASTRUCTURE_INVALID + InvalidDependency（供 ③ 分流）
//	其余（未启动等）  ⇒ INFRASTRUCTURE_INVALID
func classifyWarmupBlocked(err error) (DispatchFailure, bool) {
	if err == nil {
		return DispatchFailure{}, false
	}
	var blocked *warmup.BlockedError
	if !errors.As(err, &blocked) {
		return DispatchFailure{}, false
	}
	switch blocked.Kind {
	case warmup.KindCandidateDefect:
		return DispatchFailure{
			Status:           experiment.ExperimentFailed,
			CandidateProblem: true,
			Reason:           blocked.Reason,
		}, true
	case warmup.KindDependency:
		return DispatchFailure{
			Status:      experiment.ExperimentInfrastructureInvalid,
			InvalidKind: InvalidDependency,
			Reason:      blocked.Reason,
		}, true
	default:
		return DispatchFailure{
			Status: experiment.ExperimentInfrastructureInvalid,
			Reason: blocked.Reason,
		}, true
	}
}
