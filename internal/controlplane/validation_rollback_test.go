package controlplane

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 本文件是 ①-A 节点 20（验证回滚、恢复和清理）的规格测试。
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

// TestVerifyRollback_AllThreeMustSucceed 验证回滚/恢复/清理三者缺一不可。
func TestVerifyRollback_AllThreeMustSucceed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	ws := r.Context().Workspace.RootPath
	beforeHash := StateHash(t, ws)

	status, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{
			Kind: "version-pin", Success: true,
			Command: "deploy --version v1",
		},
		Restore: &RestoreExecution{
			Kind: "restart", Success: true,
			Command: "restart app",
		},
		Cleanup: &CleanupExecution{
			Success: true,
			Scope:   "build-artifacts",
		},
		BeforeStateHash: beforeHash,
	})
	if err != nil {
		t.Fatalf("节点 20 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	v, _ := r.Context().Validation.Get(20)
	if v.Status != NodeStatusDone {
		t.Errorf("结果应为 DONE，实际 %s", v.Status)
	}
}

// TestVerifyRollback_RollbackFailureIsBlocked 验证回滚失败阻断。
//
// 为什么是 BLOCKED 而不是 FAILED：
//
//	回滚失败意味着**环境已脏**。重试一次回滚不会让状态变干净 ——
//	可能已经把文件改了一半、进程停了一半。
//	此时继续任何实验都是错数据。
func TestVerifyRollback_RollbackFailureIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	status, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{
			Kind: "version-pin", Success: false,
			Error: "deploy failed: image not found",
		},
		Restore: &RestoreExecution{Kind: "restart", Success: true},
		Cleanup: &CleanupExecution{Success: true},
	})
	if err == nil {
		t.Fatal("回滚失败应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED（环境已脏，重试无用），实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyRollback)
	if res.Code != CodeRollbackFailed {
		t.Errorf("错误码应为 %s，实际 %s", CodeRollbackFailed, res.Code)
	}
}

// TestVerifyRollback_RestoreFailureIsBlocked 验证恢复失败阻断。
//
// 回滚成功但恢复失败：变更已撤销，但运行状态还停在坏的那一份。
// 用户看到的是「服务仍然不可用」，和没回滚一样。
func TestVerifyRollback_RestoreFailureIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	status, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "version-pin", Success: true},
		Restore:  &RestoreExecution{Kind: "restart", Success: false, Error: "port still in use"},
		Cleanup:  &CleanupExecution{Success: true},
	})
	if err == nil {
		t.Fatal("恢复失败应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyRollback)
	if res.Code != CodeRestoreFailed {
		t.Errorf("错误码应为 %s，实际 %s", CodeRestoreFailed, res.Code)
	}
}

// TestVerifyRollback_CleanupFailureIsBlocked 验证清理失败阻断。
//
// 清理失败不阻断的后果是渐进的：每轮实验漏一份产物，
// 磁盘慢慢满，几十轮之后才以「磁盘不足」的形式爆出来 ——
// 那时已经很难追溯到是清理没做好。
func TestVerifyRollback_CleanupFailureIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	status, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "version-pin", Success: true},
		Restore:  &RestoreExecution{Kind: "restart", Success: true},
		Cleanup:  &CleanupExecution{Success: false, Error: "permission denied"},
	})
	if err == nil {
		t.Fatal("清理失败应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyRollback)
	if res.Code != CodeCleanupFailed {
		t.Errorf("错误码应为 %s，实际 %s", CodeCleanupFailed, res.Code)
	}
}

// TestVerifyRollback_StateHashMismatchIsBlocked 验证回滚后状态不一致阻断。
//
// 只信「回滚命令返回成功」是不够的：
// 命令可能部分成功（文件还原了但进程没停、端口没释放）。
// 必须核对回滚后的状态 hash 与回滚前一致。
func TestVerifyRollback_StateHashMismatchIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	status, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "version-pin", Success: true},
		Restore:  &RestoreExecution{Kind: "restart", Success: true},
		Cleanup:  &CleanupExecution{Success: true},
		BeforeStateHash: "sha256:aaaa",
		// 回滚后状态不同 —— 命令说成功，实际没还原干净
		AfterStateHash: "sha256:bbbb",
	})
	if err == nil {
		t.Fatal("回滚后状态不一致应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyRollback)
	if res.Code != CodeStateMismatch {
		t.Errorf("错误码应为 %s，实际 %s", CodeStateMismatch, res.Code)
	}
}

// TestVerifyRollback_MissingCapabilityIsBlocked 验证缺能力直接阻断。
//
// 与节点 11（发现阶段）呼应：那时发现缺能力就阻断，
// 这里是执行阶段的最后确认 —— 防「状态恢复/重放绕过了节点 11」。
func TestVerifyRollback_MissingRestoreCapabilityIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	status, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "version-pin", Success: true},
		// 缺 Restore
		Cleanup: &CleanupExecution{Success: true},
	})
	if err == nil {
		t.Fatal("缺恢复能力应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyRollback)
	if res.Code != CodeMissingRestore {
		t.Errorf("错误码应为 %s，实际 %s", CodeMissingRestore, res.Code)
	}
}

// TestVerifyRollback_BlockedPropagatesToFreeze 验证阻断会阻止契约冻结。
//
// 这是最关键的传播：回滚没验证通过就冻结契约，
// 等于拿一份「不知道能不能恢复」的契约去做后续所有实验。
func TestVerifyRollback_BlockedPropagatesToFreeze(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	_, _ = r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "k", Success: false, Error: "boom"},
		Restore:  &RestoreExecution{Kind: "r", Success: true},
		Cleanup:  &CleanupExecution{Success: true},
	})

	for _, id := range []AccessNodeID{
		AccessNodeVerifyHash,
		AccessNodeFreezeContract,
		AccessNodeCollectBaseline,
		AccessNodeEnterEvolution,
	} {
		if r.CanProceed(id) {
			t.Errorf("节点 20 阻断后 %s 不应可执行（回滚未验证就冻结契约是安全事故）", id)
		}
	}
}

// TestVerifyRollback_RequiresAllPriorNodes 验证前序全部完成才可验证回滚。
func TestVerifyRollback_RequiresAllPriorNodes(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode18(t, r) // 只到 18，跳过 19

	status, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "k", Success: true},
		Restore:  &RestoreExecution{Kind: "r", Success: true},
		Cleanup:  &CleanupExecution{Success: true},
	})
	if err == nil {
		t.Fatal("节点 19 未完成时不应验证回滚")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}
}

// TestCleanupWorkspace_ReusableByNode20 验证节点 20 能复用工作区清理。
//
// 节点 5 产出的 CleanupToken 与 CleanupWorkspace 应当能被节点 20 直接使用，
// 而不是自己重算清理范围 —— 重算会漏（比如漏掉 runtime/ 下的临时文件）。
func TestCleanupWorkspace_ReusableByNode20(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	ws := r.Context().Workspace
	if ws.CleanupToken == "" {
		t.Fatal("节点 5 应产出 CleanupToken")
	}
	if _, err := os.Stat(ws.RootPath); err != nil {
		t.Fatalf("工作区应存在：%v", err)
	}

	// 放个文件确认不是只删空目录
	if err := os.WriteFile(filepath.Join(ws.RootPath, "logs", "x.log"), []byte("d"), 0o644); err != nil {
		t.Fatalf("写测试文件失败：%v", err)
	}

	if err := CleanupWorkspace(ws); err != nil {
		t.Fatalf("节点 20 应能复用节点 5 的清理能力：%v", err)
	}
	if _, err := os.Stat(ws.RootPath); !os.IsNotExist(err) {
		t.Error("清理后工作区应不存在")
	}
}

// ============================================================
// 测试辅助
// ============================================================

// StateHash 计算工作区状态的简单摘要（测试用）。
func StateHash(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	h := ""
	for _, e := range entries {
		h += e.Name() + ";"
	}
	return "sha256:" + h
}

// runToNode19 跑到节点 19 完成。
func runToNode19(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode18(t, r)
	if _, err := r.Step(AccessNodeCheckDepCapacity, &CheckDepCapacityInput{
		// 必须给实际工作点：冻结契约要求有固定负载，
		// 空工作点（InputRate=0）会被判为不稳定
		WorkPoint: WorkPoint{
			InputRate: 1000, AcceptedRate: 1000, ProducedRate: 1000,
			Duration: 30 * time.Second,
		},
		Tolerance: 0.05,
	}); err != nil {
		t.Fatalf("节点 19 执行失败：%v", err)
	}
}

// TestVerifyRollback_ResidualsIsBlocked 验证清理后有残留也阻断。
//
// 命令返回成功不等于真的清干净了。常见残留：
// 子进程没被杀、端口没释放、临时文件在别的目录。
//
// 不拦这个的后果会延迟爆发：下一轮实验撞上端口占用，
// 报错信息是「启动失败: address already in use」，
// 完全看不出根因是上一轮清理没干净。
func TestVerifyRollback_ResidualsIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)

	status, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "version-pin", Success: true},
		Restore:  &RestoreExecution{Kind: "restart", Success: true},
		Cleanup: &CleanupExecution{
			Success: true, // 命令报成功
			Residuals: []string{
				"端口 8080 仍被进程 12345 占用",
				"/tmp/ws/runtime/tmp.bin 残留 2GB",
			},
		},
	})
	if err == nil {
		t.Fatal("有残留资源应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyRollback)
	if res.Code != CodeCleanupFailed {
		t.Errorf("错误码应为 %s，实际 %s", CodeCleanupFailed, res.Code)
	}
	if !strings.Contains(res.Reason, "8080") {
		t.Errorf("原因应指出具体残留项，实际 %q", res.Reason)
	}
}
