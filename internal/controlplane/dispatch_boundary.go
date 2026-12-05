package controlplane

import (
	"context"
	"errors"
	"strings"

	"rsi-platform/internal/experiment"
)

// 本文件实现 ④-3 的「Worker/Sandbox 执行边界」：把底层执行面的失败
// 翻译成 ④ 的语义。
//
// 依据：docs/design/phase-4-consensus.md §6.1（④-3）、§7（失败映射）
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
