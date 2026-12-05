package controlplane

import (
	"testing"
	"time"
)

// 本文件是 ①-A 节点 22（人工确认并冻结契约）的规格测试。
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
// 实际只是机器变了。这类错误在统计上看不出来，
// 因为两边都「正常」，只是前提不同。

// TestApproveContract_RequiresCurrentHash 验证审批必须携带当前 hash。
//
// 防的是「审批了旧版本契约」：
// 用户打开审批页面看到 hash=X，中途有人改了配置（hash 变成 Y），
// 用户点「通过」时若服务端不校验，就会把 Y 冻结成 X 的审批结果 ——
// 审批的是一个他没见过的东西。
func TestApproveContract_RequiresCurrentHash(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)
	current := r.Context().ContractHashes.ContractHash

	if current == "" {
		t.Fatal("节点 21 应产出 contract_hash")
	}

	// 用过期的 hash 审批
	status, err := r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status:       ContractApprovalApproved,
			ContractHash: "sha256:stale-hash-from-old-page",
			ApprovedBy:   "user@example.com",
			ApprovedAt:   time.Now(),
		},
	})
	if err == nil {
		t.Fatal("过期 hash 的审批应被拒绝")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeFreezeContract)
	if res.Code != CodeStaleApproval {
		t.Errorf("错误码应为 %s，实际 %s", CodeStaleApproval, res.Code)
	}
}

// TestApproveContract_BlockedWhenNode21NotDone 验证节点 21 未完成时阻断。
func TestApproveContract_BlockedWhenNode21NotDone(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode20(t, r) // 跳过 21

	status, err := r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status: ContractApprovalApproved, ContractHash: "sha256:x",
		},
	})
	if err == nil {
		t.Fatal("节点 21 未完成时不应冻结")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}
}

// TestApproveContract_BlockedWhenNode20Blocked 验证节点 20 阻断时不可冻结。
func TestApproveContract_BlockedWhenNode20Blocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)
	// 让节点 20 阻断
	_, _ = r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "k", Success: false, Error: "boom"},
		Restore:  &RestoreExecution{Kind: "r", Success: true},
		Cleanup:  &CleanupExecution{Success: true},
	})

	if r.CanProceed(AccessNodeFreezeContract) {
		t.Error("节点 20 阻断后不应可冻结契约")
	}
}

// TestApproveContract_RejectedStatusDoesNotFreeze 验证拒绝审批不产生冻结契约。
func TestApproveContract_RejectedStatusDoesNotFreeze(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)
	current := r.Context().ContractHashes.ContractHash

	status, err := r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status:       ContractApprovalRejected,
			ContractHash: current,
			ApprovedBy:   "user@example.com",
			Reason:       "工作点不符合预期",
		},
	})
	if err == nil {
		t.Fatal("拒绝审批不应产生冻结契约")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	if r.Context().FrozenContract != nil {
		t.Error("拒绝审批后不应存在冻结契约")
	}
}

// TestApproveContract_PendingDoesNotFreeze 验证待审批状态不冻结。
func TestApproveContract_PendingDoesNotFreeze(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)
	current := r.Context().ContractHashes.ContractHash

	status, _ := r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status:       ContractApprovalPending,
			ContractHash: current,
		},
	})
	if status != NodeStatusNeedsUserInput {
		t.Errorf("待审批应为 NEEDS_USER_INPUT（流程在等人），实际 %s", status)
	}
	if r.Context().FrozenContract != nil {
		t.Error("待审批不应冻结")
	}
}

// TestFreezeContract_ProducesImmutableSnapshot 验证冻结产出不可变快照。
func TestFreezeContract_ProducesImmutableSnapshot(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)
	hashes := r.Context().ContractHashes

	status, err := r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status:       ContractApprovalApproved,
			ContractHash: hashes.ContractHash,
			ApprovedBy:   "reviewer@example.com",
			ApprovedAt:   time.Now(),
		},
	})
	if err != nil {
		t.Fatalf("冻结失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	fc := r.Context().FrozenContract
	if fc == nil {
		t.Fatal("应产出冻结契约")
	}
	if fc.ContractID == "" {
		t.Error("冻结契约应有唯一 ID")
	}
	if fc.ContractHash != hashes.ContractHash {
		t.Errorf("冻结契约的 hash 应与节点 21 一致（%s vs %s）",
			fc.ContractHash, hashes.ContractHash)
	}
	if fc.ApprovedBy == "" {
		t.Error("必须记录审批人")
	}
	if fc.Input.SchemaVersion == "" {
		t.Error("必须保存完整的 hash 输入，供事后复核")
	}
}

// TestFrozenContract_RejectsMutation 验证冻结后不可修改。
//
// 这是冻结的核心语义。允许修改等于没冻结 ——
// 后续实验会读到被改过的前提而不自知。
func TestFrozenContract_RejectsMutation(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)
	freezeContract(t, r)

	// 冻结后再尝试修改上下文
	err := r.MutateFrozen(func(ctx *AccessContext) {
		ctx.Environment.MemoryMB = 999999
	})
	if err == nil {
		t.Fatal("冻结后修改上下文应被拒绝")
	}
	if err != ErrContractFrozen {
		t.Errorf("应返回 ErrContractFrozen，实际 %v", err)
	}
}

// TestCanFreezeContract_ChecksPreconditions 验证冻结前置条件。
//
// 即使节点 20/21 都 DONE，仍要独立再检查一遍：
// 状态恢复、重放、外部篡改都可能绕过前面的节点。
func TestCanFreezeContract_ChecksPreconditions(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)

	ctx := r.Context()
	if err := CanFreezeContract(ctx); err != nil {
		t.Fatalf("前置齐备时应可冻结：%v", err)
	}

	// 缺 WorkPoint
	broken := ctx
	broken.Validation = cloneValidationState(ctx.Validation)
	broken.Validation.WorkPoint = nil
	if err := CanFreezeContract(broken); err == nil {
		t.Error("缺 WorkPoint 时不应可冻结：基线不可比")
	}

	// 正确性不稳定
	broken2 := ctx
	broken2.Validation = cloneValidationState(ctx.Validation)
	broken2.Validation.Correctness.Stability = StabilityUnstable
	if err := CanFreezeContract(broken2); err == nil {
		t.Error("正确性不稳定时不应可冻结")
	}

	// 缺数据集版本 hash
	broken3 := ctx
	broken3.ContractHashes.DatasetVersionHash = ""
	if err := CanFreezeContract(broken3); err == nil {
		t.Error("缺数据集版本 hash 时不应可冻结")
	}
}

// TestFreezeContract_Idempotent 验证重复冻结不产生第二个契约。
func TestFreezeContract_Idempotent(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)
	freezeContract(t, r)
	first := r.Context().FrozenContract.ContractID

	// 重放（节点已 DONE，Step 直接返回）
	if _, err := r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status: ContractApprovalApproved,
			ContractHash: r.Context().ContractHashes.ContractHash,
		},
	}); err != nil {
		t.Fatalf("重放不应报错：%v", err)
	}

	if got := r.Context().FrozenContract.ContractID; got != first {
		t.Errorf("重放不应产生新契约：%s vs %s", first, got)
	}
}

// TestFreezeContract_BlockedPropagates 验证冻结阻断阻止后续节点。
func TestFreezeContract_BlockedPropagates(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)

	// 用过期 hash 触发阻断
	_, _ = r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status: ContractApprovalApproved, ContractHash: "sha256:stale",
		},
	})

	for _, id := range []AccessNodeID{AccessNodeCollectBaseline, AccessNodeEnterEvolution} {
		if r.CanProceed(id) {
			t.Errorf("冻结阻断后 %s 不应可执行", id)
		}
	}
}

// ============================================================
// 测试辅助
// ============================================================

// runToNode21 跑到节点 21 完成。
func runToNode21(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode20(t, r)
	setDatasetVersion(t, r)
	if _, err := r.Step(AccessNodeVerifyHash, &VerifyHashInput{}); err != nil {
		t.Fatalf("节点 21 执行失败：%v", err)
	}
}

// freezeContract 执行一次成功的冻结。
func freezeContract(t *testing.T, r *accessRun) {
	t.Helper()
	if _, err := r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status:       ContractApprovalApproved,
			ContractHash: r.Context().ContractHashes.ContractHash,
			ApprovedBy:   "reviewer@example.com",
			ApprovedAt:   time.Now(),
		},
	}); err != nil {
		t.Fatalf("冻结失败：%v", err)
	}
}

// cloneValidationState 深拷贝验证状态（测试构造用）。
func cloneValidationState(s *ValidationState) *ValidationState {
	if s == nil {
		return nil
	}
	out := &ValidationState{
		Results:     map[int]ValidationResult{},
		Correctness: s.Correctness,
	}
	for k, v := range s.Results {
		out.Results[k] = v
	}
	if s.WorkPoint != nil {
		wp := *s.WorkPoint
		out.WorkPoint = &wp
	}
	if s.ParameterResults != nil {
		out.ParameterResults = map[string]ParameterVerification{}
		for k, v := range s.ParameterResults {
			out.ParameterResults[k] = v
		}
	}
	return out
}

// TestFreezeContract_RequiresApprover 验证缺审批人时拒绝冻结。
//
// 没有审批人，冻结记录就无法回答「谁批准了这份契约」。
// 这在事后追责时是致命的：契约被冻结了，但没人认。
func TestFreezeContract_RequiresApprover(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode21(t, r)

	status, err := r.Step(AccessNodeFreezeContract, &FreezeContractInput{
		Approval: &ContractApproval{
			Status:       ContractApprovalApproved,
			ContractHash: r.Context().ContractHashes.ContractHash,
			// ApprovedBy 为空
		},
	})
	if err == nil {
		t.Fatal("缺审批人应拒绝冻结")
	}
	if status != NodeStatusFailed {
		t.Errorf("应为 FAILED（补审批人后可重试），实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeFreezeContract)
	if res.Code != "FREEZE_NO_APPROVER" {
		t.Errorf("错误码应为 FREEZE_NO_APPROVER，实际 %s", res.Code)
	}

	if r.Context().FrozenContract != nil {
		t.Error("缺审批人时不应产生冻结契约")
	}
}
