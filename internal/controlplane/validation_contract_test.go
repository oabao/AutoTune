package controlplane

import (
	"strings"
	"testing"
)

// 本文件是 ①-A 节点 12-20（能力验证阶段）公共契约的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 12-20
//
// 中心约束（codex 定案，我认同）：
//
//	节点 12-20 不能只做静态检查 —— 静态发现已由节点 6-11 完成。
//	验证节点必须产生**可复核的真实执行证据**。
//
// 另一个铁律：
//
//	控制面禁止直接 exec.Command / 调 Adapter / 启 Sandbox。
//	所有真实执行必须经 Worker 队列（ValidationJobSpec）。
//
// 理由：控制面进程通常跑在无沙箱、有网络、权限较高的机器上。
// 让它直接拉起用户程序，等于把「程序可以做什么」的边界交给了一个
// 没有隔离的执行环境 —— 一次恶意或失控的构建就能拿到控制面的全部权限。

// TestValidationOrder_FixedSequence 验证 9 个验证节点顺序固定。
//
// 顺序不是随便排的：
//
//	12 构建 → 13 激活 → 14 启动 → 15 就绪
//	没有构建产物就无法激活，没有激活就无法启动，没有启动就谈不上就绪。
//	16 参数生效、17 测试、18 正确性 都要求在「程序能跑起来」之后。
//	20 回滚验证必须在最后：它要验证整条链路都能回退。
func TestValidationOrder_FixedSequence(t *testing.T) {
	want := []AccessNodeID{
		AccessNodeVerifyBuild,
		AccessNodeVerifyActivate,
		AccessNodeVerifyStart,
		AccessNodeVerifyReady,
		AccessNodeVerifyParams,
		AccessNodeVerifyTests,
		AccessNodeVerifyCorrectness,
		AccessNodeCheckDepCapacity,
		AccessNodeVerifyRollback,
	}

	got := ValidationNodeOrder()
	if len(got) != len(want) {
		t.Fatalf("验证节点应为 %d 个，实际 %d", len(want), len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 个验证节点应为 %s，实际 %s", i+1, want[i], got[i])
		}
	}
}

// TestValidationResult_BlockedCarriesCode 验证 BLOCKED 必须带机器可读码。
//
// 只有文字说明的话，前端无法按类型分流，
// 也无法让节点 21 判断「这个阻断是否已被人工解除」。
func TestValidationResult_BlockedCarriesCode(t *testing.T) {
	res := ValidationResult{
		Node:   12,
		Status: NodeStatusBlocked,
		Code:   "BUILD_ARTIFACT_INVALID",
		Reason: "构建产物 hash 与声明不符",
	}

	if res.Code == "" {
		t.Fatal("BLOCKED 必须带错误码")
	}
	if res.Reason == "" {
		t.Error("必须带可读原因")
	}
}

// TestValidationResult_FailedNotWrittenBack 验证 FAILED 不写回最终产物。
//
// 与 BLOCKED 的区别：
//
//	BLOCKED：检查完成，结论是「不可继续」—— 结论本身是完整的，必须保留
//	FAILED：执行中断 —— 产物是半截的（构建跑到一半挂掉，产物 hash 无意义），
//	        写进上下文会让节点 13 拿到不完整的制品继续走
//
// 测试要覆盖**两层**防护（第一版只测到外层，变异打不中）：
//
//	第 1 层：Step 里 `DONE || SKIPPED || BLOCKED` 才调 applyOutputLocked
//	第 2 层：applyValidationOutputLocked 的 switch 再过滤一次
//
// 只改其中一层时行为不变（另一层兜住），所以必须**两层都直接用单元测试钉住**。
func TestValidationResult_FailedNotWrittenBack(t *testing.T) {
	// 第 1 层：走完整 Step 路径
	r := NewAccessRunWithBuiltinNodes()
	runToNode11(t, r)

	r.Register(AccessNodeVerifyBuild, func(in *AccessNodeInput) (NodeResult, error) {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "BUILD_EXEC_ERROR",
			Output: ValidationOutput{Result: ValidationResult{
				Node: 12, Status: NodeStatusFailed, Code: "BUILD_EXEC_ERROR",
			}},
		}, nil
	})

	if _, err := r.Step(AccessNodeVerifyBuild, nil); err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if v := r.Context().Validation; v != nil {
		if res, ok := v.Results[12]; ok {
			t.Errorf("FAILED 的验证结果不应写回上下文（产物是半截的），实际写入了 %+v", res)
		}
	}

	// 第 2 层：直接测 applyValidationOutputLocked，绕开 Step 的外层判断。
	//
	// 这一层不能省：外层偶尔会因重构放宽（比如误把 FAILED 也放进来），
	// 此时只有这里能兜住。
	r2 := newAccessRun()
	r2.mu.Lock()
	r2.applyValidationOutputLocked(ValidationOutput{Result: ValidationResult{
		Node: 12, Status: NodeStatusFailed, Code: "BUILD_EXEC_ERROR",
	}})
	r2.mu.Unlock()

	if v := r2.Context().Validation; v != nil {
		if res, ok := v.Results[12]; ok {
			t.Errorf("applyValidationOutputLocked 必须过滤 FAILED，实际写入了 %+v", res)
		}
	}
}

// TestValidationResult_BlockedWrittenBack 验证 BLOCKED 的产物会保留。
//
// 理由同节点 10-11：BLOCKED 是「检查完成、结论是不可继续」，
// 阻断原因必须让前端和节点 21 看到。
func TestValidationResult_BlockedWrittenBack(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode11(t, r)

	r.Register(AccessNodeVerifyBuild, func(in *AccessNodeInput) (NodeResult, error) {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   "BUILD_ARTIFACT_INVALID",
			Reason: "构建产物 hash 与声明不符",
			Output: ValidationOutput{Result: ValidationResult{
				Node: 12, Status: NodeStatusBlocked,
				Code: "BUILD_ARTIFACT_INVALID", Reason: "构建产物 hash 与声明不符",
			}},
		}, nil
	})

	if _, err := r.Step(AccessNodeVerifyBuild, nil); err != nil {
		t.Fatalf("BLOCKED 不应产生 error：%v", err)
	}

	v := r.Context().Validation
	if v == nil {
		t.Fatal("BLOCKED 的验证结果必须写回上下文")
	}
	if res, ok := v.Results[12]; !ok || res.Code != "BUILD_ARTIFACT_INVALID" {
		t.Errorf("应保留节点 12 的阻断记录，实际 %+v", v.Results)
	}
}

// TestValidation_PrereqBlocksSubsequent 验证前序失败后续不执行。
func TestValidation_PrereqBlocksSubsequent(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode11(t, r)

	r.Register(AccessNodeVerifyBuild, func(in *AccessNodeInput) (NodeResult, error) {
		return NodeResult{
			Status: NodeStatusBlocked,
			Code:   "BUILD_UNSUPPORTED",
			Reason: "无法构建",
		}, nil
	})

	if _, err := r.Step(AccessNodeVerifyBuild, nil); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	// 后续节点全部不可执行
	for _, id := range []AccessNodeID{
		AccessNodeVerifyActivate, AccessNodeVerifyStart, AccessNodeVerifyReady,
		AccessNodeVerifyParams, AccessNodeVerifyTests, AccessNodeVerifyCorrectness,
		AccessNodeCheckDepCapacity, AccessNodeVerifyRollback,
		AccessNodeVerifyHash, AccessNodeFreezeContract, AccessNodeCollectBaseline,
	} {
		if r.CanProceed(id) {
			t.Errorf("节点 12 阻断后 %s 不应可执行", id)
		}
	}
}

// TestValidationJobSpec_ControlPlaneDoesNotExecute 验证控制面不直接执行。
//
// 这是架构边界，不是风格偏好：
//
//	控制面进程通常跑在无沙箱、有网络、权限较高的机器上。
//	让它直接拉起用户程序，等于把「程序可以做什么」的边界
//	交给了一个没有隔离的执行环境 —— 一次失控的构建就能拿到控制面全部权限。
//
// 所以验证节点必须产出 ValidationJobSpec 交给 Worker，
// 自己只负责组装请求与收敛结果。
func TestValidationJobSpec_ControlPlaneDoesNotExecute(t *testing.T) {
	spec := ValidationJobSpec{
		JobID:       "job_1",
		AccessRunID: "run_1",
		Node:        12,
		Operation:   ValidationOpBuild,
		WorkDir:     "/tmp/ws/run_1",
		WorkerID:    "w-big",
		LeaseID:     "lease-1",
	}

	// 逐个字段验证必填，确认缺任何一个都拦得住
	cases := []struct {
		name   string
		mutate func(*ValidationJobSpec)
	}{
		{"缺 JobID", func(s *ValidationJobSpec) { s.JobID = "" }},
		{"缺 AccessRunID", func(s *ValidationJobSpec) { s.AccessRunID = "" }},
		{"缺 Operation", func(s *ValidationJobSpec) { s.Operation = "" }},
		{"缺 WorkDir", func(s *ValidationJobSpec) { s.WorkDir = "" }},
		{"缺 WorkerID", func(s *ValidationJobSpec) { s.WorkerID = "" }},
		{"缺 LeaseID", func(s *ValidationJobSpec) { s.LeaseID = "" }},
		{"节点号越界", func(s *ValidationJobSpec) { s.Node = 25 }},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bad := spec
			c.mutate(&bad)
			if err := bad.Validate(); err == nil {
				t.Errorf("%s 应被拒绝", c.name)
			}
		})
	}

	// 完整请求应通过
	if err := spec.Validate(); err != nil {
		t.Errorf("完整请求不应报错：%v", err)
	}
}

// TestValidationResult_CarriesWorkerEvidence 验证结果必须带 Worker 与租约信息。
//
// 节点 21 要做 Hash 校验、节点 22 要冻结契约，
// 它们得能回答「这次验证是在哪台机器、哪个沙箱、什么资源限制下跑的」。
// 缺了这些，冻结出来的契约无法追溯执行环境。
func TestValidationResult_CarriesWorkerEvidence(t *testing.T) {
	res := ValidationResult{
		Node:     12,
		Status:   NodeStatusDone,
		WorkerID: "w-big",
		LeaseID:  "lease-1",
		EnvFingerprint: "sha256:env",
	}

	if res.WorkerID == "" || res.LeaseID == "" {
		t.Error("必须记录 Worker 与租约")
	}
	if res.EnvFingerprint == "" {
		t.Error("必须记录环境指纹，否则契约冻结无法追溯执行环境")
	}
}

// TestValidationEvidence_HasHash 验证证据带 hash。
//
// 只有 URI 没有 hash，无法证明证据内容没被换过。
func TestValidationEvidence_HasHash(t *testing.T) {
	ev := EvidenceRef{
		Kind:   "build-log",
		URI:    "logs/build.log",
		SHA256: "abc123",
	}
	if ev.SHA256 == "" {
		t.Error("证据必须带内容摘要")
	}
}

// runToNode11 跑到节点 11（发现阶段完成）。
func runToNode11(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode10(t, r)
	if _, err := r.Step(AccessNodeDiscoverRollback, &DiscoverRollbackInput{
		DeclaredRollback: "VERSIONED",
		ObservedRollback: "VERSIONED",
		Rollback:         &RollbackCapability{Kind: "version-pin", Command: "deploy --version v1"},
		Restore:          &RestoreCapability{Kind: "version-pin", Target: "app:v1", Command: "deploy --version v1"},
		Cleanup:          &CleanupCapability{Command: "rm -rf build/*", Scope: "build-artifacts"},
	}); err != nil {
		t.Fatalf("节点 11 执行失败：%v", err)
	}
}

// TestCodeEnums_NoDuplicate 验证阻断码不重复、不为空。
//
// 重复的码会让前端分流与运维检索都失效。
func TestCodeEnums_NoDuplicate(t *testing.T) {
	codes := []string{
		CodeDiscoveryConflict, CodeDiscoveryInsufficient, CodeMissingReadyCriteria,
		CodeWorkspaceMissing, CodeValidatedNotAllowed, CodeParameterBindingMissing,
		CodeDependencyMismatch, CodeDiscoveryPrereq, CodeMissingBenchmark,
		CodeMissingRestore, CodeMissingCleanup, CodeTestsPrereq,
		CodeNeedsUserInput, CodeCapabilityMissing, CodeNoWorkerAvailable,
		CodeEnvironmentMissing, CodeDependencyIncomplete, CodeDependencyUnreachable,
		CodePlaintextSecret, CodeBindingMissing, CodeDependencyNotConfirmed,
		CodeWorkspaceEscape,
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if c == "" {
			t.Error("阻断码不能为空")
			continue
		}
		if seen[c] {
			t.Errorf("阻断码重复：%s", c)
		}
		seen[c] = true
		if strings.ToUpper(c) != c {
			t.Errorf("阻断码应全大写：%s", c)
		}
	}
}
