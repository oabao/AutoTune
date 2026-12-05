package controlplane

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 本文件实现 ①-A 节点 22：人工确认并冻结契约。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 22
//
// 冻结是 ①-A 的**分水岭**：
//
//	冻结前，环境/依赖/数据/能力都是「可以再改改」的；
//	冻结后，它们变成后续所有实验的前提。
//
// 如果冻结不严格（比如能偷偷改能力位），后果是整个优化链失效：
// 实验 A 在 8 核环境跑，实验 B 在 16 核跑，数字一比就是「B 更快」，
// 实际只是机器变了。这类错误在统计上看不出来 ——
// 因为两边都「正常」，只是前提不同。

// ErrContractFrozen 表示契约已冻结，拒绝修改。
var ErrContractFrozen = errors.New("contract is frozen: create a new access run to change it")

// CodeStaleApproval 表示审批携带的 hash 与当前契约不一致。
const CodeStaleApproval = "STALE_APPROVAL_HASH"

// CodeFreezePrecondition 表示冻结前置条件不满足。
const CodeFreezePrecondition = "CONTRACT_FREEZE_PRECONDITION_FAILED"

// ContractApprovalStatus 是审批状态。
type ContractApprovalStatus string

const (
	// ContractApprovalPending 表示等待人工审批。
	ContractApprovalPending ContractApprovalStatus = "PENDING"
	// ContractApprovalApproved 表示已批准。
	ContractApprovalApproved ContractApprovalStatus = "APPROVED"
	// ContractApprovalRejected 表示已拒绝。
	ContractApprovalRejected ContractApprovalStatus = "REJECTED"
)

// ContractApproval 是一次人工审批记录。
type ContractApproval struct {
	Status ContractApprovalStatus `json:"status"`
	// ContractHash 是审批时用户看到的契约 hash。
	//
	// 必须与当前契约 hash 一致，否则说明用户在审批一个已经变了的东西。
	ContractHash string    `json:"contract_hash"`
	ApprovedBy   string    `json:"approved_by,omitempty"`
	ApprovedAt   time.Time `json:"approved_at,omitempty"`
	Reason       string    `json:"reason,omitempty"`
}

// FrozenContract 是冻结后的不可变契约快照。
//
// 为什么同时存 Input 而不只存 hash：
// hash 只能证明「没变」，不能回答「当时算的是什么」。
// 事后排查「为什么这个契约看起来不对」时，
// 必须能看到当时的完整输入。
type FrozenContract struct {
	ContractID   string         `json:"contract_id"`
	ContractHash string         `json:"contract_hash"`
	Hashes       ContractHashes `json:"hashes"`
	// Input 是契约 hash 的完整输入（不可变副本）。
	Input ContractHashInput `json:"input"`

	ApprovedBy    string    `json:"approved_by"`
	ApprovedAt    time.Time `json:"approved_at"`
	SchemaVersion string    `json:"schema_version"`
	FrozenAt      time.Time `json:"frozen_at"`
}

// FreezeContractInput 是节点 22 的输入。
type FreezeContractInput struct {
	Approval *ContractApproval `json:"approval,omitempty"`
}

// FreezeContractOutput 是节点 22 的产出。
type FreezeContractOutput struct {
	Frozen FrozenContract `json:"frozen"`
}

// CanFreezeContract 检查冻结前置条件。
//
// 即使节点 20/21 都是 DONE，仍要独立再检查一遍：
//
//	状态恢复、重放、外部篡改都可能让「节点状态为 DONE」
//	与「上下文实际含有效结论」不一致。
//	冻结是分水岭，这里的重复检查不是冗余，是最后一道防线。
func CanFreezeContract(ctx AccessContext) error {
	if ctx.Validation == nil {
		return fmt.Errorf("缺少验证结果")
	}

	// 节点 20、21 必须 DONE
	for _, node := range []int{20, 21} {
		r, ok := ctx.Validation.Get(node)
		if !ok {
			return fmt.Errorf("节点 %d 尚无结果", node)
		}
		if r.Status != NodeStatusDone && r.Status != NodeStatusSkipped {
			return fmt.Errorf("节点 %d 状态为 %s", node, r.Status)
		}
	}

	// 正确性必须稳定
	switch ctx.Validation.Correctness.Stability {
	case StabilityStable, StabilityStableWithTolerance:
		// ok
	default:
		return fmt.Errorf("正确性结论为 %s：不稳定则任何优化效果都无法归因",
			ctx.Validation.Correctness.Stability)
	}

	// 必须有工作点
	//
	// 没有工作点，基线采集就没有固定负载，
	// 两次测出的性能数字不可比。
	if ctx.Validation.WorkPoint == nil {
		return fmt.Errorf("缺少稳定工作点：没有固定负载，基线与实验数字不可比")
	}

	// 四类 hash 必须齐备
	if ctx.ContractHashes.ContractHash == "" {
		return fmt.Errorf("缺少 contract_hash")
	}
	if ctx.ContractHashes.EnvFingerprint == "" {
		return fmt.Errorf("缺少 env_fingerprint")
	}
	if ctx.ContractHashes.DependencyHash == "" {
		return fmt.Errorf("缺少 dependency_hash")
	}
	if ctx.ContractHashes.DatasetVersionHash == "" {
		return fmt.Errorf("缺少 dataset_version_hash")
	}

	// 不得有 BLOCKED 残留
	for node, r := range ctx.Validation.Results {
		if r.Status == NodeStatusBlocked {
			return fmt.Errorf("节点 %d 仍处于阻断状态（%s）", node, r.Code)
		}
	}

	return nil
}

// runFreezeContractNode 是节点 22 的执行器。
func runFreezeContractNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(22, "FREEZE_INPUT_MISSING", "冻结契约节点缺少输入")
	}
	typed, ok := input.Payload.(*FreezeContractInput)
	if !ok || typed == nil {
		return validationFail(22, "FREEZE_INPUT_TYPE", "冻结契约输入类型错误")
	}

	ctx := input.Context
	if ctx == nil {
		return validationBlock(22, CodeFreezePrecondition, "缺少接入上下文")
	}

	// 前置条件检查（独立于节点状态）
	if err := CanFreezeContract(*ctx); err != nil {
		return validationBlock(22, CodeFreezePrecondition,
			fmt.Sprintf("冻结前置条件不满足：%v", err))
	}

	// 没有审批信息：流程在等人
	if typed.Approval == nil {
		return NodeResult{
			Status: NodeStatusNeedsUserInput,
			Code:   CodeNeedsUserInput,
			Reason: fmt.Sprintf(
				"契约待人工确认：请审阅 contract_hash=%s 后批准或拒绝",
				ctx.ContractHashes.ContractHash),
		}, nil
	}

	// 审批的 hash 必须与当前一致
	//
	// 防的是「审批了旧版本契约」：用户打开审批页面看到 hash=X，
	// 中途有人改了配置（hash 变成 Y），用户点「通过」时若服务端不校验，
	// 就会把 Y 冻结成 X 的审批结果 —— 审批的是一个他没见过的东西。
	if typed.Approval.ContractHash != ctx.ContractHashes.ContractHash {
		return validationBlock(22, CodeStaleApproval,
			fmt.Sprintf(
				"审批的契约 hash（%s）与当前契约（%s）不一致：契约在审批期间被修改，请重新审阅",
				typed.Approval.ContractHash, ctx.ContractHashes.ContractHash))
	}

	switch typed.Approval.Status {
	case ContractApprovalApproved:
		// 继续往下，构造冻结契约

	case ContractApprovalRejected:
		return validationBlock(22, "CONTRACT_REJECTED",
			fmt.Sprintf("契约被拒绝：%s。需修改配置后重新发起接入",
				orUnknown(typed.Approval.Reason)))

	case ContractApprovalPending, "":
		return NodeResult{
			Status: NodeStatusNeedsUserInput,
			Code:   CodeNeedsUserInput,
			Reason: "契约待人工确认：审批状态仍为 PENDING",
		}, nil

	default:
		return validationFail(22, "FREEZE_UNKNOWN_APPROVAL_STATUS",
			fmt.Sprintf("未知的审批状态：%s", typed.Approval.Status))
	}

	// 审批人必填：审计要回答「谁批准了这份契约」
	if strings.TrimSpace(typed.Approval.ApprovedBy) == "" {
		return validationFail(22, "FREEZE_NO_APPROVER",
			"缺少审批人：审计必须能回答「谁批准了这份契约」")
	}

	// 构造冻结契约
	//
	// 复用 BuildContractHashInput 而不是重建一份：
	// 两处各写一份的话字段迟早不一致，
	// 那时冻结的契约与校验的 hash 对不上，排查非常困难。
	contractIn := BuildContractHashInput(*ctx, ctx.ContractHashes.DatasetVersionHash)

	frozen := FrozenContract{
		ContractID:    "ctr_" + randomID(),
		ContractHash:  ctx.ContractHashes.ContractHash,
		Hashes:        ctx.ContractHashes,
		Input:         contractIn,
		ApprovedBy:    typed.Approval.ApprovedBy,
		ApprovedAt:    typed.Approval.ApprovedAt,
		SchemaVersion: contractSchemaVersion,
		FrozenAt:      time.Now(),
	}
	if frozen.ApprovedAt.IsZero() {
		frozen.ApprovedAt = time.Now()
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{
			Result:  ValidationResult{Node: 22, Status: NodeStatusDone},
			Payload: FreezeContractOutput{Frozen: frozen},
		},
	}, nil
}

// randomID 生成随机标识。
func randomID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// MutateFrozen 在冻结后拒绝修改上下文。
//
// 这是「不可变」的执行点：任何想在冻结后改东西的代码路径，
// 都必须经过这里，从而拿到明确的 ErrContractFrozen，
// 而不是静默改掉一个已经被所有人引用的前提。
func (r *accessRun) MutateFrozen(fn func(*AccessContext)) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.ctx.FrozenContract != nil {
		return ErrContractFrozen
	}
	fn(r.ctx)
	return nil
}

// IsFrozen 判断契约是否已冻结。
func (r *accessRun) IsFrozen() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ctx.FrozenContract != nil
}
