package controlplane

import (
	"context"
	"fmt"

	"rsi-platform/internal/experiment"
	"rsi-platform/internal/knowledge"
)

// 本文件实现 ④-7d 的四个节点：
//
//	节点 4  prepare_inputs                —— 透传占位
//	节点 19 abandon_candidate_if_exhausted —— 候选耗尽判定
//	节点 22 persist_evidence              —— 证据落库
//	节点 23 submit_to_candidate_manager   —— 本轮提交

// nodePrepareInputs 处理节点 experiment.NodePrepareInputs。
//
// **透传占位，与节点 20 同类**（codex 第七轮评估后的唯一结论）。
//
// 为什么不做实际检查：
//
//	候选快照完整性由节点 2 MaterializeExperimentSnapshot 负责；
//	候选源码写入 source/ 由节点 5 MaterializeCandidate 负责。
//	在这里再检查一遍「文件是否存在」只是重复，且重复检查会让人
//	误以为这里还有额外保障 —— 而实际上它查的和节点 2 查的是同一件事。
//
// 为什么保留而不是从 23 节点里删掉：
//
//	23 个 node_code 是数据契约（experiment_node_runs 唯一键），
//	删掉就是数据不兼容；且报告需要一条记录说明这一环被考虑过。
//
// **关键**：必须带机器码 INPUTS_PREPARED_UPSTREAM，不能留空。
// 判 PASSED + 空码等于宣称「这里检查通过」，而实际什么都没检查 ——
// 报告里会出现一个不存在的验证环节。
func nodePrepareInputs(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	return carried, experiment.NodePassed, "INPUTS_PREPARED_UPSTREAM",
		"执行输入由节点 2（快照完整性）与节点 5（候选源码物化）覆盖，本阶段无独立职责"
}

// nodeAbandonCandidate 处理节点 experiment.NodeAbandonCandidate。
//
// 回答一个问题：这个候选还值不值得再试？
//
// 依据**两组事实**，缺一不可：
//
//	预算余额            —— CandidateBudgetHandle.Available()
//	本轮失败是否可重试  —— AbandonDeps.AllowRetry
//
// 刻意不看「最后一次失败内容」：只看最后一次失败会把偶发失败
// 误判成候选不行，而用户拍板的语义是「瞬时抖动不算候选问题」。
func nodeAbandonCandidate(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	b := deps.Abandon.Budget
	if b == nil {
		// 没有预算事实就无从判断「还值不值得试」。
		// 判「保留」会让耗尽的候选无限重试；判「放弃」会误杀好候选。
		return carried, experiment.NodeBlocked, "BUDGET_HANDLE_MISSING",
			"缺候选预算句柄，无法判定是否耗尽"
	}

	avail := b.Available()
	if avail.Experiments > 0 && deps.Abandon.AllowRetry {
		return carried, experiment.NodeSkipped, "", fmt.Sprintf(
			"候选仍有预算（实验 %d / 重试 %d）且失败可重试，不放弃",
			avail.Experiments, avail.Retries)
	}

	reason := fmt.Sprintf("候选耗尽：剩余预算（实验 %d / 重试 %d），本轮失败可重试=%v",
		avail.Experiments, avail.Retries, deps.Abandon.AllowRetry)
	return carried, experiment.NodeFailed, "CANDIDATE_EXHAUSTED", reason
}

// nodePersistEvidence 处理节点 experiment.NodePersistEvidence。
//
// 把本次实验的原始事实落成一条 RAW_EVIDENCE 知识条目。
//
// 为什么是 TypeRawEvidence + K0Raw 而不是更"有价值"的类型：
// 实验证据是**原始数据**，不是结论。写成 VALIDATED_PATTERN 就违反
// AGENTS.md 的禁止事项「不允许将未验证的优化结论写入已验证知识库」，
// 而且 Validate() 会要求它带实验证据 —— 那会诱导实现方去伪造证据字段。
func nodePersistEvidence(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	d := deps.Evidence
	if d.Store == nil {
		return carried, experiment.NodeBlocked, "EVIDENCE_STORE_MISSING",
			"缺证据仓储，无法落库"
	}
	if d.ExperimentID == "" {
		// 没关联实验的证据在审计时无法定位来源，等于没存。
		return carried, experiment.NodeBlocked, "EXPERIMENT_ID_MISSING",
			"缺实验 ID，证据无法关联来源"
	}

	k := &knowledge.Knowledge{
		Source:      knowledge.SourceExperiment,
		ID:          "raw:" + d.ExperimentID,
		Type:        knowledge.TypeRawEvidence,
		Title:       "实验原始证据 " + d.ExperimentID,
		Description: evidenceDescription(d),
		Evidence: knowledge.Evidence{
			SourceExperimentIDs: []string{d.ExperimentID},
			ArtifactIDs:         d.ArtifactIDs,
		},
		Confidence: knowledge.Confidence{Level: knowledge.K0Raw},
		Status:     knowledge.StatusActive,
	}
	if err := d.Store.Create(k); err != nil {
		return carried, experiment.NodeFailed, "EVIDENCE_PERSIST_FAILED", err.Error()
	}
	carried.EvidenceIDs = append(carried.EvidenceIDs, k.ID)
	return carried, experiment.NodePassed, "", ""
}

// evidenceDescription 生成可读摘要。
//
// 指标值不写进描述：那是「结论」，出现在 K0 证据的文案里会被
// 人当成已验证事实。描述只说明「存了什么」。
func evidenceDescription(d EvidenceDeps) string {
	s := fmt.Sprintf("候选 %s 的实验原始事实：%d 个样本指标", d.CandidateID, len(d.Samples))
	if len(d.ArtifactIDs) > 0 {
		s += fmt.Sprintf("，%d 个制品", len(d.ArtifactIDs))
	}
	return s
}

// nodeSubmitToCandidateMgr 处理节点 experiment.NodeSubmitToCandidateMgr。
//
// 复用 RoundSubmissionStore.Submit（candidate_persistence.go:444）。
//
// 提交是**一次性的整轮提交**，不是逐候选提交：
// ③ 收到半份轮次会按它做淘汰决策，而缺失的候选就这样被静默剔除 ——
// 比不提交更糟。
func nodeSubmitToCandidateMgr(
	carried *StageOutput, deps StageDeps, gctx context.Context,
	reg CleanupRegistrar, cleanupCtx func() (context.Context, context.CancelFunc),
) (experiment.Artifact, experiment.NodeStatus, string, string) {
	d := deps.CandidateManager
	if d.Store == nil || d.RoundID == "" || d.GroupID == "" {
		return carried, experiment.NodeBlocked, "SUBMISSION_INPUT_MISSING",
			"缺提交必需字段（Store / RoundID / GroupID）"
	}

	items := carried.CandidateRoundItems
	if len(items) == 0 {
		// 空轮次不提交：提交一个空轮次会让 ③ 以为「这一轮没有任何候选」，
		// 而实际上是「这一轮还没准备好」。两者在聚合结果上无法区分。
		return carried, experiment.NodeSkipped, "EMPTY_ROUND",
			"本轮没有候选，跳过提交"
	}

	sub := RoundSubmission{RoundID: d.RoundID, GroupID: d.GroupID, Candidates: items}
	if err := d.Store.Submit(sub); err != nil {
		return carried, experiment.NodeFailed, "SUBMISSION_FAILED", err.Error()
	}

	agg, ok := d.Store.Aggregate(d.RoundID)
	if !ok {
		// 提交成功却读不回聚合：说明 Store 的实现有问题，不能假装正常。
		return carried, experiment.NodeFailed, "SUBMISSION_AGGREGATE_MISSING",
			"提交成功但读不回轮次聚合结果"
	}
	a := agg
	carried.SubmissionAggregate = &a
	return carried, experiment.NodePassed, "", ""
}
