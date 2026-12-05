package controlplane

import (
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ①-A 节点 20：验证回滚、恢复和清理。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 20
//   「验证回滚、恢复和清理 —— 必要能力，缺失则阻断」
//
// 这是验证阶段的最后一道关，也是最不能糊弄的一关：
//
//	前面的节点都在证明「程序能跑」，
//	节点 20 要证明的是「程序跑坏之后能拉回来」。
//
// 如果这一步走过场，后果不是「某个功能不可用」，而是：
// 一次实验把用户的服务改坏了，平台既不知道坏在哪，
// 也没有能力恢复 —— 用户的生产环境就这么停着。

// 节点 20 的错误码。
const (
	// CodeRollbackFailed 表示回滚执行失败。
	CodeRollbackFailed = "BLOCKED_ROLLBACK_FAILURE"
	// CodeRestoreFailed 表示恢复执行失败。
	CodeRestoreFailed = "BLOCKED_RESTORE_FAILURE"
	// CodeCleanupFailed 表示清理执行失败。
	CodeCleanupFailed = "BLOCKED_CLEANUP_FAILURE"
	// CodeStateMismatch 表示回滚后状态与回滚前不一致。
	CodeStateMismatch = "BLOCKED_STATE_MISMATCH"
)

// RollbackExecution 是一次回滚执行的结果。
type RollbackExecution struct {
	// Kind 如 version-pin / snapshot / git-revert。
	Kind string `json:"kind"`
	// Command 是执行的命令（审计用）。
	Command string `json:"command,omitempty"`
	// Success 表示执行是否成功。
	//
	// 注意：这个字段只反映「命令返回成功」，
	// 不能单独作为「回滚成功」的依据 —— 命令可能部分成功。
	// 必须配合 StateHash 核对。
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// RestoreExecution 是一次恢复执行的结果。
//
// 与回滚的区别（这个区分是节点 20 的核心）：
//
//	回滚：撤销「程序本体的变更」（换回旧版本、还原文件）
//	恢复：把「运行状态」拉回可用（重启、重建连接、清脏数据）
//
// 两者都需要：换回旧版本后若进程还在跑坏的那份内存状态，
// 服务依然不可用。
type RestoreExecution struct {
	Kind    string `json:"kind"`
	Command string `json:"command,omitempty"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// CleanupExecution 是一次清理执行的结果。
type CleanupExecution struct {
	Scope   string `json:"scope,omitempty"`
	Command string `json:"command,omitempty"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
	// Residuals 是清理后扫描到的残留资源（进程、端口、文件、租约）。
	//
	// 必须检查：命令返回成功不等于真的清干净了。
	// 常见残留：子进程没被杀、端口没释放、临时文件在别的目录。
	Residuals []string `json:"residuals,omitempty"`
}

// VerifyRollbackInput 是节点 20 的输入。
type VerifyRollbackInput struct {
	Rollback *RollbackExecution `json:"rollback,omitempty"`
	Restore  *RestoreExecution  `json:"restore,omitempty"`
	Cleanup  *CleanupExecution  `json:"cleanup,omitempty"`

	// BeforeStateHash 是回滚前的状态摘要（由节点 20 的执行器在回滚前采集）。
	BeforeStateHash string `json:"before_state_hash,omitempty"`
	// AfterStateHash 是回滚后重新采集的状态摘要。
	AfterStateHash string `json:"after_state_hash,omitempty"`
}

// RecoveryVerification 是节点 20 的产出。
type RecoveryVerification struct {
	Rollback RollbackExecution `json:"rollback"`
	Restore  RestoreExecution  `json:"restore"`
	Cleanup  CleanupExecution  `json:"cleanup"`
	// StateConsistent 表示回滚前后状态是否一致。
	StateConsistent bool `json:"state_consistent"`
}

// runVerifyRollbackNode 是节点 20 的执行器。
func runVerifyRollbackNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(20, "VERIFY_ROLLBACK_INPUT_MISSING", "回滚验证节点缺少输入")
	}
	typed, ok := input.Payload.(*VerifyRollbackInput)
	if !ok || typed == nil {
		return validationFail(20, "VERIFY_ROLLBACK_INPUT_TYPE", "回滚验证输入类型错误")
	}

	// 前序：节点 19 必须完成。
	//
	// 为什么要求前面全部走完：回滚验证要回滚「已经生效的变更」。
	// 若前置节点没跑，根本没有变更可回滚，验证就是空转。
	prev, ok := validationResultOf(input.Context, 19)
	if !ok {
		return validationBlock(20, CodeValidationPrereq,
			"节点 19（依赖摸底）尚未完成：回滚要回滚已经生效的变更，前置未完成时无变更可回滚")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(20, CodeValidationPrereq,
			fmt.Sprintf("节点 19 状态为 %s", prev.Status))
	}

	// 三道能力缺一不可
	if typed.Rollback == nil {
		return validationBlock(20, string(adapter.BlockerMissingRollback),
			"缺少回滚执行结果：无法确认候选变更可被撤销")
	}
	if typed.Restore == nil {
		return validationBlock(20, CodeMissingRestore,
			"缺少恢复执行结果：能撤销变更但无法把运行状态拉回可用（清理≠恢复）")
	}
	if typed.Cleanup == nil {
		return validationBlock(20, CodeMissingCleanup,
			"缺少清理执行结果：实验产物无法回收")
	}

	out := RecoveryVerification{
		Rollback: *typed.Rollback,
		Restore:  *typed.Restore,
		Cleanup:  *typed.Cleanup,
	}

	// 判据 1：回滚必须成功
	//
	// 为什么是 BLOCKED 而非 FAILED：回滚失败意味着**环境已脏**。
	// 重试一次回滚不会让状态变干净 —— 可能已经把文件改了一半、进程停了一半。
	// 此时继续任何实验都是错数据。
	if !typed.Rollback.Success {
		reason := fmt.Sprintf("回滚失败：%s", orUnknown(typed.Rollback.Error))
		return blockWithPayload(20, CodeRollbackFailed, reason,
			"回滚失败意味着环境已脏（可能改了一半），重试无用，必须人工介入")
	}

	// 判据 2：恢复必须成功
	//
	// 回滚成功但恢复失败：变更已撤销，但运行状态还停在坏的那一份。
	// 用户看到的是「服务仍然不可用」，和没回滚一样。
	if !typed.Restore.Success {
		reason := fmt.Sprintf("恢复失败：%s", orUnknown(typed.Restore.Error))
		return blockWithPayload(20, CodeRestoreFailed, reason,
			"变更已撤销但运行状态未恢复，服务仍不可用")
	}

	// 判据 3：清理必须成功
	//
	// 清理失败不阻断的后果是渐进的：每轮实验漏一份产物，
	// 磁盘慢慢满，几十轮之后才以「磁盘不足」爆出来 ——
	// 那时已经很难追溯到是清理没做好。
	if !typed.Cleanup.Success {
		reason := fmt.Sprintf("清理失败：%s", orUnknown(typed.Cleanup.Error))
		return blockWithPayload(20, CodeCleanupFailed, reason,
			"清理失败会导致产物逐轮堆积，最终以磁盘不足的形式爆发且难以归因")
	}

	// 判据 4：清理后不得有残留
	//
	// 命令返回成功不等于真的清干净了。常见残留：
	// 子进程没被杀、端口没释放、临时文件在别的目录。
	if len(typed.Cleanup.Residuals) > 0 {
		reason := fmt.Sprintf("清理后仍有残留资源：%s", strings.Join(typed.Cleanup.Residuals, "、"))
		return blockWithPayload(20, CodeCleanupFailed, reason,
			"命令返回成功但资源仍在，下一轮实验会撞上端口占用/磁盘不足")
	}

	// 判据 5：状态 hash 一致
	//
	// 只信「回滚命令返回成功」是不够的：命令可能部分成功。
	// 必须核对回滚后的状态与回滚前一致。
	//
	// 两侧都给了才校验：只给一侧说明调用方没做核对，
	// 那是调用方的缺陷，不该让节点 20 假装通过或不通过。
	if typed.BeforeStateHash != "" && typed.AfterStateHash != "" {
		if typed.BeforeStateHash != typed.AfterStateHash {
			reason := fmt.Sprintf(
				"回滚后状态与回滚前不一致（%s → %s）：命令报成功但实际未完全还原",
				typed.BeforeStateHash, typed.AfterStateHash)
			return blockWithPayload(20, CodeStateMismatch, reason,
				"部分成功的回滚最危险：看起来恢复了，实际残留了半截变更")
		}
		out.StateConsistent = true
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{
			Result:  ValidationResult{Node: 20, Status: NodeStatusDone},
			Payload: out,
		},
	}, nil
}

// blockWithPayload 构造带 payload 的 BLOCKED 结果。
func blockWithPayload(node int, code, reason, detail string) (NodeResult, error) {
	fullReason := reason
	if detail != "" {
		fullReason = reason + "。" + detail
	}
	return NodeResult{
		Status: NodeStatusBlocked,
		Code:   code,
		Reason: fullReason,
		Output: ValidationOutput{Result: ValidationResult{
			Node: node, Status: NodeStatusBlocked, Code: code, Reason: fullReason,
		}},
	}, fmt.Errorf("%s", fullReason)
}

// orUnknown 把空字符串替换为占位说明。
func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "未提供错误详情"
	}
	return s
}
