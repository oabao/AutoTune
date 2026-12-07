package controlplane

import (
	"context"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件实现「前置门禁」类节点（④-7c）：
//
//	节点 1 validate_input         —— 输入合法性
//	节点 3 preflight              —— 适配器能力预检
//	节点 18 create_retry_identity —— 重试身份
//
// 三者的共同约束：**必须复用已有判定函数**，节点里只做
// 「把已有结论翻译成节点状态」这一件事。
//
// 为什么这条约束这么硬：判定逻辑一旦在节点里重写一遍，
// 就出现两个口径。它们会各自演化，最后的表现是
// 「预筛说 REJECTED，节点说 PASSED」——而报告只展示节点，
// 于是预筛的结论被静默覆盖。

// nodeValidateInput 处理节点 experiment.NodeValidateInput。
//
// 复用 ValidateCandidateConstraints（candidate_prefilter.go:122）。
func nodeValidateInput(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	r := ValidateCandidateConstraints(deps.Validation.Input)

	// 四态一一对应，不做归并。
	//
	// 尤其 INVALID_INPUT 不能并进 FAILED：前者是「这份输入本身
	// 不成立」（未冻结、字段残缺），后者是「输入成立但不满足约束」。
	// 并在一起会让 ③ 把「调用方传错了」记成「候选不合格」。
	switch r.Verdict {
	case PrefilterPass:
		return carried, experiment.NodePassed, "", r.Reason
	case PrefilterRejectedHardConstraint:
		return carried, experiment.NodeFailed, "REJECTED_HARD_CONSTRAINT", r.Reason
	case PrefilterBlocked:
		// 判不了：约束所需事实缺失。
		// 判 FAILED 会让候选被错误淘汰，而根因是基线数据不全。
		return carried, experiment.NodeBlocked, "INPUT_VERDICT_BLOCKED", r.Reason
	case PrefilterInvalidInput:
		return carried, experiment.NodeFailed, "INVALID_INPUT", r.Reason
	default:
		// 新增了判定态但这里没处理：宁可 BLOCKED 暴露出来，
		// 也不要落到某个「看起来合理」的默认分支。
		return carried, experiment.NodeBlocked, "UNKNOWN_VERDICT",
			"未知的预筛结论：" + string(r.Verdict)
	}
}

// nodePreflight 处理节点 experiment.NodePreflight。
//
// 复用 adapter.PreflightCapabilities（adapter/preflight.go:70）。
func nodePreflight(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	a, ok := deps.Preflight.Adapter.(adapter.Adapter)
	if !ok || a == nil {
		return carried, experiment.NodeBlocked, "ADAPTER_MISSING",
			"缺适配器，无法做能力预检"
	}

	res := adapter.PreflightCapabilities(a)
	carried.Preflight = &res

	if len(res.Blockers) > 0 {
		// 带出预检结论（含 Blockers）再判 BLOCKED。
		//
		// 只返回 BLOCKED 而不带结论，调用方无法区分
		// 「真的检出了阻断项」与「节点硬编码返回 BLOCKED」，
		// 也无法告诉用户缺的是哪个能力。
		return carried, experiment.NodeBlocked, "ADAPTER_CAPABILITY_BLOCKED",
			res.Summary()
	}
	return carried, experiment.NodePassed, "", res.Summary()
}

// nodeCreateRetryIdentity 处理节点 experiment.NodeCreateRetryIdentity。
//
// 复用 NewRetryIdentity（candidate_identity.go:86）。
//
// 不在这里拼 "C1-R2" 字符串：拼接会漏掉 LogicalID/RootID/ParentID
// 的一致性，而这三个字段是 ③ 判定「同一个逻辑候选」的唯一依据。
// 拼错的后果是候选计数虚增、预算被稀释 —— 「3 个候选全退步」
// 实际是「1 个候选试了 3 次」。
func nodeCreateRetryIdentity(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	parent := deps.Retry.Parent
	if parent.CandidateID == "" {
		return carried, experiment.NodeBlocked, "RETRY_PARENT_MISSING",
			"缺父候选身份，无法生成重试身份"
	}
	if deps.Retry.RetryNo <= 0 {
		// retryNo=0 会产出一个「重试 0 次」的身份，
		// 等于把普通候选伪装成重试候选。
		return carried, experiment.NodeFailed, "RETRY_NO_INVALID",
			"重试序号必须 >= 1"
	}

	id, err := NewRetryIdentity(parent, deps.Retry.RetryNo)
	if err != nil {
		return carried, experiment.NodeFailed, "RETRY_IDENTITY_FAILED", err.Error()
	}
	carried.RetryIdentity = &id
	return carried, experiment.NodePassed, "", ""
}
