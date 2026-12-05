package controlplane

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// 本文件是 PR1「接入公共契约」的规格测试。
//
// 为什么需要这一层 ——
//
// PR #43 的 NodeExecutor(input) (NodeStatus, error) 只能返回状态，
// 节点 2 算出的环境指纹、节点 3 绑定的 WorkerID、节点 5 建出的工作区路径
// 都无处安放，后续节点（尤其 21/22/23 的 hash 校验与冻结）拿不到。
//
// 这些测试是「产物真的传下去了」的可执行证明，
// 不是「结构体字段存在」的形式检查。

// TestNodeResult_OutputFlowsToNextNode 验证节点产物能被后续节点读到。
//
// 这是 PR1 的核心验收：如果产物传不下去，节点 2-5 写了也白写。
func TestNodeResult_OutputFlowsToNextNode(t *testing.T) {
	r := newAccessRun()

	// 节点 2 产出环境指纹
	r.Register(AccessNodeRegisterEnvironment, func(in *AccessNodeInput) (NodeResult, error) {
		return NodeResult{
			Status: NodeStatusDone,
			Output: EnvironmentSnapshot{Fingerprint: "sha256:abc123"},
		}, nil
	})

	// 节点 3 读取节点 2 的产物
	var seen string
	r.Register(AccessNodeBindAgent, func(in *AccessNodeInput) (NodeResult, error) {
		// 走上下文读前序产物，而不是靠闭包变量 —— 闭包在跨进程恢复时不存在
		if in.Context != nil {
			seen = in.Context.Environment.Fingerprint
		}
		return NodeResult{Status: NodeStatusDone}, nil
	})

	if _, err := r.Step(AccessNodeRegisterEnvironment, nil); err != nil {
		t.Fatalf("节点 2 执行失败：%v", err)
	}
	if _, err := r.Step(AccessNodeBindAgent, nil); err != nil {
		t.Fatalf("节点 3 执行失败：%v", err)
	}

	if seen != "sha256:abc123" {
		t.Errorf("节点 3 应读到节点 2 的环境指纹，实际读到 %q", seen)
	}
}

// TestNodeStatus_NeedsUserInputIsDistinct 验证 NEEDS_USER_INPUT 是独立状态。
//
// 不能让执行器用 FAILED 冒充：FAILED 是「这次没成，修了可重试」，
// NEEDS_USER_INPUT 是「等人补信息，重试无用」。
// 两者混用会让前端无法提示用户去填表单，只会显示「执行失败」。
func TestNodeStatus_NeedsUserInputIsDistinct(t *testing.T) {
	if NodeStatusNeedsUserInput == NodeStatusFailed {
		t.Fatal("NEEDS_USER_INPUT 不能与 FAILED 同值")
	}
	if NodeStatusNeedsUserInput == NodeStatusBlocked {
		t.Fatal("NEEDS_USER_INPUT 不能与 BLOCKED 同值")
	}
	if string(NodeStatusNeedsUserInput) != "NEEDS_USER_INPUT" {
		t.Errorf("状态字面量应为 NEEDS_USER_INPUT，实际 %q", NodeStatusNeedsUserInput)
	}

	// 设计文档 §2 节点 4 明确要求依赖不足时返回 NEEDS_USER_INPUT
	if NodeStatusNeedsUserInput != "NEEDS_USER_INPUT" {
		t.Error("状态值需与设计文档字面量一致，便于审计日志对照")
	}
}

// TestNodeResult_CodeAndReason 验证失败时能区分机器码与给人看的原因。
//
// 只有 error 字符串的话，前端无法按类型分流（比如 NEEDS_USER_INPUT 要弹表单）。
func TestNodeResult_CodeAndReason(t *testing.T) {
	r := newAccessRun()

	r.Register(AccessNodeFillDependency, func(in *AccessNodeInput) (NodeResult, error) {
		return NodeResult{
			Status: NodeStatusNeedsUserInput,
			Code:   CodeNeedsUserInput,
			Reason: "缺少 topic 名称",
		}, nil
	})

	status, err := r.Step(AccessNodeFillDependency, nil)
	if err != nil {
		t.Fatalf("NEEDS_USER_INPUT 不应产生 error（它不是程序错误）：%v", err)
	}
	if status != NodeStatusNeedsUserInput {
		t.Errorf("状态应为 NEEDS_USER_INPUT，实际 %s", status)
	}

	res, ok := r.LastResult(AccessNodeFillDependency)
	if !ok {
		t.Fatal("应能取到节点结果")
	}
	if res.Code != CodeNeedsUserInput {
		t.Errorf("错误码应为 %s，实际 %s", CodeNeedsUserInput, res.Code)
	}
	if !strings.Contains(res.Reason, "topic") {
		t.Errorf("原因应包含缺失字段名，实际 %q", res.Reason)
	}
}

// TestStep_IdempotentByAttemptKey 验证同一 (run,node,attempt) 重放不产生重复产物。
//
// 为什么要测：重试若不去重，节点 3 会重复绑 Worker、节点 5 会重复建目录，
// 每次重试漏一份资源。
func TestStep_IdempotentByAttemptKey(t *testing.T) {
	r := newAccessRun()

	calls := 0
	r.Register(AccessNodeCreateWorkspace, func(in *AccessNodeInput) (NodeResult, error) {
		calls++
		return NodeResult{
			Status: NodeStatusDone,
			Output: WorkspaceRecord{WorkspaceID: "ws_1", RootPath: "/tmp/ws_1"},
		}, nil
	})

	if _, err := r.Step(AccessNodeCreateWorkspace, nil); err != nil {
		t.Fatalf("首次执行失败：%v", err)
	}

	// 同 attempt 再推进一次：应复用已提交产物，不重新执行
	status, err := r.Step(AccessNodeCreateWorkspace, nil)
	if err != nil {
		t.Fatalf("重放不应报错：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("重放应返回已完成状态，实际 %s", status)
	}
	if calls != 1 {
		t.Errorf("同一 attempt 重放不应重复执行执行器，实际执行 %d 次", calls)
	}
}

// TestStep_DoneNotOverwrittenByRetry 验证 DONE 不会被普通重试覆盖。
//
// 真实事故场景：节点已成功建好工作区，调度器因超时误判失败又重试一次，
// 若允许覆盖，会把成功状态改回 RUNNING，审计上留下「同一节点成功后又失败」。
func TestStep_DoneNotOverwrittenByRetry(t *testing.T) {
	r := newAccessRun()

	shouldFail := false
	r.Register(AccessNodeCreateWorkspace, func(in *AccessNodeInput) (NodeResult, error) {
		if shouldFail {
			return NodeResult{Status: NodeStatusFailed}, errors.New("模拟失败")
		}
		return NodeResult{Status: NodeStatusDone}, nil
	})

	if _, err := r.Step(AccessNodeCreateWorkspace, nil); err != nil {
		t.Fatalf("首次执行应成功：%v", err)
	}

	shouldFail = true
	status, _ := r.Step(AccessNodeCreateWorkspace, nil)
	if status != NodeStatusDone {
		t.Errorf("DONE 节点不应被重试覆盖为 %s", status)
	}
	if got := r.StateOf(AccessNodeCreateWorkspace); got != NodeStatusDone {
		t.Errorf("状态应保持 DONE，实际 %s", got)
	}
}

// TestStep_BlockedNotOverwrittenByRetry 验证 BLOCKED 不会被自动重试覆盖。
//
// BLOCKED 是「条件不满足，重试无用」。允许覆盖会掩盖真实阻断原因，
// 让运维以为是临时故障，反复重试而不去修根因。
//
// 测试构造要点（第一版这里写错过）：
//   第二次执行必须返回 **DONE**，才能区分「保护生效」与「执行器本来就不成功」。
//   若两次都返回 BLOCKED，删掉保护测试依旧通过 —— 测不出任何东西。
func TestStep_BlockedNotOverwrittenByRetry(t *testing.T) {
	r := newAccessRun()

	blocked := true
	r.Register(AccessNodeVerifyRollback, func(in *AccessNodeInput) (NodeResult, error) {
		if blocked {
			return NodeResult{
				Status: NodeStatusBlocked,
				Code:   "NO_ROLLBACK",
				Reason: "缺回滚能力",
			}, nil
		}
		// 假设运维「修好了」，重试这次能成功
		return NodeResult{Status: NodeStatusDone}, nil
	})

	if _, err := r.Step(AccessNodeVerifyRollback, nil); err != nil {
		t.Fatalf("BLOCKED 不应产生 error：%v", err)
	}

	// 即使执行器这次「能成功」，BLOCKED 也不能被自动重试抹掉
	blocked = false
	status, _ := r.Step(AccessNodeVerifyRollback, nil)
	if status != NodeStatusBlocked {
		t.Errorf("BLOCKED 不应被重试覆盖，实际 %s", status)
	}
	if got := r.StateOf(AccessNodeVerifyRollback); got != NodeStatusBlocked {
		t.Errorf("状态应保持 BLOCKED，实际 %s", got)
	}
}

// TestStep_ConcurrentSameNodeOnlyOneExecutes 验证同一节点并发只有一个有效 attempt。
//
// 为什么要测：两个调度器同时推进同一节点（如双 master），
// 不去重会两次绑定 Worker / 两次建目录，其中一个必然泄漏。
//
// 测试构造要点（第一版这里写错过，必须记下来）：
//   执行器必须**真的阻塞一会儿**，否则第一个 goroutine 执行太快，
//   后面的 goroutine 到达时状态已是 DONE，走「已终结」分支直接返回，
//   根本不会碰到并发保护 —— 那样即使删掉保护，测试也照样通过。
//   用 started/done 两个 channel 把执行器卡在中间，
//   才能保证其余 goroutine 真的在 Running 期间到达。
func TestStep_ConcurrentSameNodeOnlyOneExecutes(t *testing.T) {
	r := newAccessRun()

	var mu sync.Mutex
	calls := 0
	started := make(chan struct{})
	release := make(chan struct{})

	r.Register(AccessNodeBindAgent, func(in *AccessNodeInput) (NodeResult, error) {
		mu.Lock()
		calls++
		first := calls == 1
		mu.Unlock()
		if first {
			close(started)
			// 卡住执行器，直到所有并发 goroutine 都已进入 Step
			<-release
		}
		return NodeResult{Status: NodeStatusDone}, nil
	})

	// 先让第一个 goroutine 进入执行器
	go func() { _, _ = r.Step(AccessNodeBindAgent, nil) }()
	<-started

	// 此时节点处于 RUNNING，再放 7 个并发的推进
	var wg sync.WaitGroup
	for i := 0; i < 7; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = r.Step(AccessNodeBindAgent, nil)
		}()
	}

	// 给并发 goroutine 时间真正进入 Step
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Errorf("并发推进同一节点只应执行一次，实际 %d 次", calls)
	}
}

// TestStep_ExecutorCanCallbackStateOf 验证执行器在锁外调用。
//
// 这是 PR #43 就有的约束，PR1 改签名后必须继续成立：
// 执行器回调 StateOf / CanProceed 若在持锁状态，会直接死锁。
func TestStep_ExecutorCanCallbackStateOf(t *testing.T) {
	r := newAccessRun()

	done := make(chan struct{})
	r.Register(AccessNodeRegisterEnvironment, func(in *AccessNodeInput) (NodeResult, error) {
		// 回调自身状态 —— 持锁时这里会永久阻塞
		_ = r.StateOf(AccessNodeRegisterEnvironment)
		_ = r.CanProceed(AccessNodeRegisterEnvironment)
		close(done)
		return NodeResult{Status: NodeStatusDone}, nil
	})

	if _, err := r.Step(AccessNodeRegisterEnvironment, nil); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	select {
	case <-done:
	default:
		t.Fatal("执行器回调 StateOf 未完成，说明执行器仍在持锁状态运行（会死锁）")
	}
}

// TestStep_NeedsUserInputBlocksSubsequent 验证 NEEDS_USER_INPUT 阻断后续节点。
//
// 为什么必须阻断：节点 4 等人补依赖信息时，
// 节点 5 若照常建工作区，会按不完整依赖清单配置挂载和网络；
// 用户补完后这些配置已按错误前提生效，只能推倒重来。
func TestStep_NeedsUserInputBlocksSubsequent(t *testing.T) {
	r := newAccessRun()

	r.Register(AccessNodeFillDependency, func(in *AccessNodeInput) (NodeResult, error) {
		return NodeResult{
			Status: NodeStatusNeedsUserInput,
			Code:   CodeNeedsUserInput,
			Reason: "缺少 topic 名称",
		}, nil
	})

	if _, err := r.Step(AccessNodeFillDependency, nil); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	if r.CanProceed(AccessNodeCreateWorkspace) {
		t.Error("节点 4 等待用户输入时，节点 5 不应可执行")
	}
	if r.CanProceed(AccessNodeFreezeContract) {
		t.Error("等待用户输入时，契约冻结更不应可执行")
	}
}

// TestStep_NeedsUserInputCanResumeAfterFix 验证用户补齐后能继续。
//
// 这是 NEEDS_USER_INPUT 与 BLOCKED 的核心区别：
// BLOCKED 重试无用（条件不满足），NEEDS_USER_INPUT 补完就能过。
// 若把它也设成终态，用户补完信息后只能重建整个 AccessRun。
func TestStep_NeedsUserInputCanResumeAfterFix(t *testing.T) {
	r := newAccessRun()

	missing := true
	r.Register(AccessNodeFillDependency, func(in *AccessNodeInput) (NodeResult, error) {
		if missing {
			return NodeResult{
				Status: NodeStatusNeedsUserInput,
				Code:   CodeNeedsUserInput,
				Reason: "缺少 topic",
			}, nil
		}
		return NodeResult{Status: NodeStatusDone}, nil
	})

	if _, err := r.Step(AccessNodeFillDependency, nil); err != nil {
		t.Fatalf("首次执行失败：%v", err)
	}
	if got := r.StateOf(AccessNodeFillDependency); got != NodeStatusNeedsUserInput {
		t.Fatalf("状态应为 NEEDS_USER_INPUT，实际 %s", got)
	}

	// 用户补完信息，重试
	missing = false
	status, err := r.Step(AccessNodeFillDependency, nil)
	if err != nil {
		t.Fatalf("补齐后重试不应报错：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("补齐后应转为 DONE，实际 %s", status)
	}

	// 后续节点恢复可执行
	if !r.CanProceed(AccessNodeCreateWorkspace) {
		t.Error("补齐后节点 5 应恢复可执行")
	}
}

// TestAccessContext_CarriesAllNodeOutputs 验证上下文承载 4 个节点的全部产物。
//
// 这些字段是节点 21/22/23 做 hash 校验与契约冻结的输入，
// 少一个就会在冻结阶段才发现拿不到数据。
func TestAccessContext_CarriesAllNodeOutputs(t *testing.T) {
	ctx := &AccessContext{
		RunID:     "run_1",
		ProgramID: "prg_demo",
		Attempt:   1,
	}
	ctx.Environment = EnvironmentSnapshot{OS: "linux", Fingerprint: "sha256:env"}
	ctx.ResourcePolicy = ResourcePolicy{CPU: 4, MemoryMB: 8192, TimeoutSeconds: 600}
	ctx.Binding = BindingRecord{WorkerID: "w_1", LeaseID: "lease_1"}
	ctx.Dependencies = DependencyManifest{AllowNone: true}
	ctx.Workspace = WorkspaceRecord{WorkspaceID: "ws_1", RootPath: "/tmp/ws_1"}

	// 逐项断言，避免「结构体存在但字段没接上」
	if ctx.Environment.Fingerprint == "" {
		t.Error("环境指纹应可承载")
	}
	if ctx.ResourcePolicy.TimeoutSeconds != 600 {
		t.Error("资源策略应可承载超时")
	}
	if ctx.Binding.LeaseID == "" {
		t.Error("绑定记录应可承载租约 ID")
	}
	if !ctx.Dependencies.AllowNone {
		t.Error("依赖清单应可承载空依赖声明")
	}
	if ctx.Workspace.RootPath == "" {
		t.Error("工作区记录应可承载根路径")
	}
}

// TestAccessRun_ContextSurvivesSnapshot 验证上下文可快照/恢复。
//
// 只放内存里无法支持崩溃恢复：进程一重启，
// 已绑定的 Worker、已建的工作区全丢，重建会泄漏上一轮的资源。
func TestAccessRun_ContextSurvivesSnapshot(t *testing.T) {
	r := newAccessRun()
	r.SetRunID("run_42")

	r.Register(AccessNodeRegisterEnvironment, func(in *AccessNodeInput) (NodeResult, error) {
		return NodeResult{
			Status: NodeStatusDone,
			Output: EnvironmentSnapshot{OS: "linux", Kernel: "6.1", Fingerprint: "sha256:xyz"},
		}, nil
	})
	if _, err := r.Step(AccessNodeRegisterEnvironment, nil); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	snap := r.Snapshot()
	if snap.RunID != "run_42" {
		t.Errorf("快照应保留 RunID，实际 %q", snap.RunID)
	}
	if snap.Context.Environment.Fingerprint != "sha256:xyz" {
		t.Errorf("快照应保留环境指纹，实际 %q", snap.Context.Environment.Fingerprint)
	}

	// 从快照恢复
	restored := newAccessRun()
	restored.Restore(snap)
	if got := restored.StateOf(AccessNodeRegisterEnvironment); got != NodeStatusDone {
		t.Errorf("恢复后节点状态应为 DONE，实际 %s", got)
	}
	if got := restored.Snapshot().Context.Environment.Fingerprint; got != "sha256:xyz" {
		t.Errorf("恢复后环境指纹应保留，实际 %q", got)
	}
}
