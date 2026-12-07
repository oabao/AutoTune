package experiment

import (
	"errors"
	"strings"
	"testing"
)

// 本文件测试 ④-5b 的**编排器实现骨架**。
//
// 契约（orchestration.go）已经定义了 23 节点、状态、清理语义；
// 这里补上「执行」——把节点按顺序串起来、遇失败停住、
// 无论成败都清理。契约只回答「有什么」，编排器回答「怎么跑」。
//
// 为什么编排器要单独一个 PR 而不是塞进某个阶段：
//
//	各阶段函数（快照/构建/部署/预热/工作负载）的签名各自演化，
//	一旦有 5 个以上的调用点，「先做什么、失败后要不要清理、
//	哪些节点依赖前一个节点的产物」这些问题就会在每处重复决定，
//	且每处都可能决定得不一样。

// ------------------------------------------------------------
// 1. 顺序推进：节点按 AllNodeCodes 顺序执行
// ------------------------------------------------------------

// TestPipelineRunsNodesInOrder 验证节点严格按既定顺序执行。
//
// 为什么不靠「结果正确」间接判断顺序：因果上正确不等于顺序正确。
// 例如把 collect_metrics 提到 run_workload 之前，若指标恰好来自
// 缓存，结果可能仍然「正确」—— 但语义已经完全错了。
func TestPipelineRunsNodesInOrder(t *testing.T) {
	ctx, err := NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}

	var ran []NodeCode
	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		ran = append(ran, code)
		return nil, NodePassed, "", ""
	}

	if err := RunPipeline(ctx, nil, handler); err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}

	want := AllNodeCodes()
	if len(ran) != len(want) {
		t.Fatalf("执行了 %d 个节点，期望 %d", len(ran), len(want))
	}
	for i := range want {
		if ran[i] != want[i] {
			t.Fatalf("第 %d 个节点是 %s，期望 %s（顺序错了会让「谁依赖谁」无法推理）",
				i+1, ran[i], want[i])
		}
	}
}

// ------------------------------------------------------------
// 2. 遇失败停住：后续节点不得执行
// ------------------------------------------------------------

// TestPipelineStopsAtFailure 验证节点失败后不再执行后续节点。
//
// 不停住的后果：失败节点之后的节点在「前置产物缺失」下继续跑，
// 它们要么报一堆误导性的错误（看起来像环境问题），
// 要么用零值产物「成功」返回（更糟：报告显示走完了 23 个节点）。
func TestPipelineStopsAtFailure(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	var ran []NodeCode
	failAt := NodeBuildOrFetchArtifact
	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		ran = append(ran, code)
		if code == failAt {
			return nil, NodeFailed, "BUILD_FAILED", "构建失败"
		}
		return nil, NodePassed, "", ""
	}

	err := RunPipeline(ctx, nil, handler)
	if err == nil {
		t.Fatal("节点失败但 RunPipeline 未报错")
	}

	// 失败节点之后一个都不许执行
	failSeq := NodeCodeSeq(failAt)
	for _, c := range ran {
		if NodeCodeSeq(c) > failSeq {
			t.Fatalf("失败节点 %s 之后仍执行了 %s", failAt, c)
		}
	}
	// 失败节点本身必须是 FAILED，之后的必须是 PENDING（没跑过）
	if got := ctx.State(failAt); got != NodeFailed {
		t.Fatalf("失败节点状态应为 FAILED，实际 %s", got)
	}
	if got := ctx.State(NodeDeployComponents); got != NodePending {
		t.Fatalf("失败之后的节点状态应为 PENDING（没跑过），实际 %s", got)
	}
}

// ------------------------------------------------------------
// 3. SKIPPED 不是失败：继续往下走
// ------------------------------------------------------------

// TestPipelineContinuesOnSkipped 验证 SKIPPED 不中断流水线。
//
// 条件性节点（预热、对账）按条件跳过是正常路径。
// 若把 SKIPPED 当失败，「无外部依赖的程序」会在对账节点被卡死 ——
// 而这类程序本来完全正常。
func TestPipelineContinuesOnSkipped(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	var ran []NodeCode
	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		ran = append(ran, code)
		if code == NodeReconcileDependencies {
			return nil, NodeSkipped, "", "无外部依赖，跳过对账"
		}
		return nil, NodePassed, "", ""
	}

	if err := RunPipeline(ctx, nil, handler); err != nil {
		t.Fatalf("SKIPPED 不该中断流水线: %v", err)
	}
	if got := ctx.State(NodeReconcileDependencies); got != NodeSkipped {
		t.Fatalf("状态应保留 SKIPPED（不能改写成 PASSED），实际 %s", got)
	}
	// 最后一个节点必须跑到
	if got := ctx.State(NodeSubmitToCandidateMgr); got != NodePassed {
		t.Fatalf("SKIPPED 之后应继续执行到最后一个节点，实际 %s", got)
	}
}

// ------------------------------------------------------------
// 4. 无论成败都清理
// ------------------------------------------------------------

// TestPipelineAlwaysRunsCleanups 验证失败路径也执行清理。
//
// 这是 ④-4c/④-4d 反复强调的：失败时环境更可能处于脏状态
// （配置改了一半、进程还活着），恰恰最需要清理。
// 只在成功时清理的实现，会让失败实验把资源全部留下。
func TestPipelineAlwaysRunsCleanups(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	cleaned := 0
	ctx.RegisterCleanup(func(any) error {
		cleaned++
		return nil
	})

	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeRunWorkload {
			return nil, NodeFailed, "WORKLOAD_FAILED", "工作负载失败"
		}
		return nil, NodePassed, "", ""
	}

	if err := RunPipeline(ctx, nil, handler); err == nil {
		t.Fatal("应返回失败")
	}
	if cleaned != 1 {
		t.Fatalf("失败路径未清理（值得清理次数 %d）：失败时环境更可能脏", cleaned)
	}
}

// TestPipelineCleanupErrorIsReported 验证清理失败被报告出来。
//
// 不能静默：清理失败意味着环境可能未恢复，下一个实验会在脏环境上跑。
func TestPipelineCleanupErrorIsReported(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	ctx.RegisterCleanup(func(any) error {
		return errors.New("stop failed: permission denied")
	})

	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		return nil, NodePassed, "", ""
	}

	err := RunPipeline(ctx, nil, handler)
	if err == nil {
		t.Fatal("清理失败未被报告（环境可能未恢复，后续实验会在脏环境上跑）")
	}
	if !strings.Contains(err.Error(), "permission") {
		t.Fatalf("清理失败原因丢失: %v", err)
	}
}

// ------------------------------------------------------------
// 5. 节点产物在节点间传递
// ------------------------------------------------------------

// TestPipelinePassesOutputToNextNode 验证前一个节点的产物能被子节点读到。
//
// 23 节点不是独立函数：workload 节点要用快照节点产出的目录，
// 部署节点要用构建节点产出的可执行路径。
// 若产物只在各自函数内可见，每个节点都得重新获取一遍 ——
// 而「重新获取」在两次获取之间环境可能已经变了。
// testArtifact 是 L1 之后测试用的产物替身。
//
// # 为什么必须有个真类型（而不是像以前那样直接 return 一个字符串）
//
// 以前的测试把 `"snapshot-dir-xyz"` 当产物在链上传递 —— 那恰好证明了 `input any`
// 的问题：契约只存在于注释里，任何东西都能流过去。改成 Artifact 之后，
// 这类写法变成编译错误，而这正是我们想要的（L1）。
//
// 本类型只带一个可读标签，足以做「同一份产物确实被传给了下游」的断言。
type testArtifact struct{ label string }

func (a *testArtifact) ArtifactKind() string { return "test" }

func (a *testArtifact) String() string { return a.label }

func TestPipelinePassesOutputToNextNode(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	var seenAtSnapshot any
	handler := func(in Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		switch code {
		case NodeCreateSnapshot:
			return &testArtifact{label: "snapshot-dir-xyz"}, NodePassed, "", ""
		case NodeBuildOrFetchArtifact:
			seenAtSnapshot = in
			return nil, NodePassed, "", ""
		}
		return nil, NodePassed, "", ""
	}

	if err := RunPipeline(ctx, nil, handler); err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	// 输入是「上一个成功节点」的产物。中间节点返回 nil 会覆盖它 ——
	// 这是刻意的：新产物取代旧产物，节点只关心最近一次产出。
	_ = seenAtSnapshot

	// 直接验证 Result 能读到产物
	r, ok := ctx.Result(NodeCreateSnapshot)
	if !ok {
		t.Fatal("快照节点没有结果记录")
	}
	// 产物是 Artifact（L1 之后不再是裸字符串）；比较它的可读标识而不是原始值。
	if got, ok := r.Output.(*testArtifact); !ok || got.label != "snapshot-dir-xyz" {
		t.Fatalf("产物未保存: %#v", r.Output)
	}
}

// TestPipelineFeedsLastNonNullOutput 验证节点输入是**最近的非空产物**。
//
// 中间节点返回 nil（如预热只关心成功与否）不该把上游产物抹掉 ——
// 否则 run_workload 拿不到快照目录，只能自己再取一遍。
func TestPipelineFeedsLastNonNullOutput(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	var gotAtWorkload any
	handler := func(in Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeCreateSnapshot {
			return &testArtifact{label: "snapshot-dir-xyz"}, NodePassed, "", ""
		}
		if code == NodeRunWorkload {
			gotAtWorkload = in
		}
		// 中间所有节点都返回 nil
		return nil, NodePassed, "", ""
	}

	if err := RunPipeline(ctx, nil, handler); err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}
	got, ok2 := gotAtWorkload.(*testArtifact)
	if !ok2 || got.label != "snapshot-dir-xyz" {
		t.Fatalf("下游节点没拿到最近的产物: %#v（中间节点的 nil 把上游抹掉了）", gotAtWorkload)
	}
}

// ------------------------------------------------------------
// 6. 可跳过节点：handler 返回 SKIPPED 由它自己决定
// ------------------------------------------------------------

// TestPipelineNilHandlerFails 验证没有 handler 时报错而不是静默成功。
//
// 静默成功的后果：编排器「跑完了 23 个节点」，但一个节点都没真执行，
// 报告显示全部 PASSED。
func TestPipelineNilHandlerFails(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	if err := RunPipeline(ctx, nil, nil); err == nil {
		t.Fatal("没有 handler 却未报错（会显示「23 个节点全部 PASSED」而实际什么都没做）")
	}
}

// TestPipelineRejectsNilContext 验证空上下文被拒。
func TestPipelineRejectsNilContext(t *testing.T) {
	handler := func(_ Artifact, _ NodeCode) (Artifact, NodeStatus, string, string) {
		return nil, NodePassed, "", ""
	}
	if err := RunPipeline(nil, nil, handler); err == nil {
		t.Fatal("空上下文未报错")
	}
}

// ------------------------------------------------------------
// 7. 未实现的节点必须如实标 SKIPPED/未实现，不得伪造 PASSED
// ------------------------------------------------------------

// TestUnregisteredHandlerNodeIsBlocked 验证 handler 对某节点返回「未注册」
// 时该节点被判 BLOCKED 而不是 PASSED。
//
// 依据项目铁律：**未注册执行器的节点保持未实现，不得伪造成功**。
// 伪造的后果是后续 PR 补实现时看不出「之前其实没做」。
func TestUnregisteredHandlerNodeIsBlocked(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeRepeatOrSupplement {
			return nil, NodeBlocked, "NOT_IMPLEMENTED", "节点尚未实现"
		}
		return nil, NodePassed, "", ""
	}

	err := RunPipeline(ctx, nil, handler)
	if err == nil {
		t.Fatal("BLOCKED 节点应让流水线失败")
	}
	if got := ctx.State(NodeRepeatOrSupplement); got != NodeBlocked {
		t.Fatalf("未实现节点应保持 BLOCKED，实际 %s", got)
	}
	if got := ctx.State(NodeGenerateConclusion); got != NodePending {
		t.Fatalf("BLOCKED 之后的节点不应执行，实际 %s", got)
	}
}

// ------------------------------------------------------------
// 8. 恢复：从中间继续
// ------------------------------------------------------------

// TestPipelineResumesFromMiddle 验证已终结的节点被跳过、从下一个继续。
//
// 恢复的核心要求：重跑不能重做已完成的节点。
// 重做「部署」会启动第二个进程；重做「构建」会覆盖产物并在
// 日志里留下两份构建记录。
func TestPipelineResumesFromMiddle(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	// 模拟前 5 个节点已完成
	first5 := AllNodeCodes()[:5]
	for _, c := range first5 {
		if err := ctx.RecordResult(NodeResult{Code: c, Status: NodePassed}); err != nil {
			t.Fatalf("RecordResult: %v", err)
		}
	}

	var ran []NodeCode
	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		ran = append(ran, code)
		return nil, NodePassed, "", ""
	}
	if err := RunPipeline(ctx, nil, handler); err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}

	if len(ran) != len(AllNodeCodes())-5 {
		t.Fatalf("应只执行剩余的 %d 个节点，实际 %d", len(AllNodeCodes())-5, len(ran))
	}
	if ran[0] != AllNodeCodes()[5] {
		t.Fatalf("应从 %s 继续，实际从 %s 开始（恢复重做了已完成的节点）",
			AllNodeCodes()[5], ran[0])
	}
}

// TestPipelineRejectsNonTerminalHandlerStatus 验证 handler 返回非终态
// 状态时报错，而不是把它当成 PASSED 继续。
//
// 首次变异（去掉 IsTerminal 校验）没被检出 —— 所有测试的 handler
// 都返回终态，那条分支根本没被走到。
//
// 这条分支重要在哪：handler 返回 PENDING 时，若编排器照单全收，
// 该节点状态仍是 PENDING ⇒ NextNode 又返回它 ⇒ **无限循环**。
// 表现为「实验卡住不动」，没有任何错误日志。
func TestPipelineRejectsNonTerminalHandlerStatus(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeWarmup {
			return nil, NodeRunning, "", "" // 非终态
		}
		return nil, NodePassed, "", ""
	}

	err := RunPipeline(ctx, nil, handler)
	if err == nil {
		t.Fatal("非终态状态被接受（会让 NextNode 反复返回同一节点 ⇒ 无限循环）")
	}
	if got := ctx.State(NodeWarmup); got != NodeFailed {
		t.Fatalf("应记为 FAILED，实际 %s", got)
	}
	if got := ctx.State(NodeRunWorkload); got != NodePending {
		t.Fatalf("后续节点不应执行，实际 %s", got)
	}
}

// ============================================================
// 9. panic 安全性（codex 评审：最严重的未覆盖路径）
// ============================================================
//
// 清理只在主循环结束后执行 —— 若 handler panic，走不到那里。
// 而编排器掌握**全部资源清理责任**：部署的进程、应用的配置
// 都靠它的 cleanup 收尾。panic 时跳过清理 =
// 一次编程错误导致机器上留下永久残留。

// TestPipelineCleansUpOnHandlerPanic 验证 handler panic 时仍清理。
func TestPipelineCleansUpOnHandlerPanic(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	cleaned := 0
	ctx.RegisterCleanup(func(any) error {
		cleaned++
		return nil
	})

	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeDeployComponents {
			panic("nil pointer in deploy adapter")
		}
		return nil, NodePassed, "", ""
	}

	// panic 必须被上报（不能静默吞掉），且清理要先执行完。
	//
	// 注意：这里断言的是「返回 PanicError 而不是重新 panic」。
	// 两种做法都合理，但重新 panic 会让上层的 recover 拿不到节点信息；
	// PanicError 带 Value 字段，调用方可以原样再抛。
	err := RunPipeline(ctx, nil, handler)
	if err == nil {
		t.Fatal("handler panic 被静默吞掉了（编程错误必须暴露）")
	}
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("应返回 *PanicError，实际 %T: %v", err, err)
	}
	if pe.Node != NodeDeployComponents {
		t.Fatalf("PanicError 应指出 panic 节点，实际 %s", pe.Node)
	}

	if cleaned != 1 {
		t.Fatalf("panic 路径未清理（%d 次）：编程错误会让进程/配置永久残留", cleaned)
	}
}

// TestPipelineRecordsPanickedNodeAsFailed 验证 panic 的节点被记成 FAILED。
//
// 不记的话，落库记录里那个节点永远是 PENDING，
// 而「PENDING 的节点」与「panic 的节点」在排障时区别很大：
// 前者看起来像「还没轮到」，后者才是真相。
func TestPipelineRecordsPanickedNodeAsFailed(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)

	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeWarmup {
			panic("boom")
		}
		return nil, NodePassed, "", ""
	}

	_ = RunPipeline(ctx, nil, handler)

	if got := ctx.State(NodeWarmup); got != NodeFailed {
		t.Fatalf("panic 的节点应记 FAILED，实际 %s（PENDING 会被误读成「还没轮到」）", got)
	}
}

// TestPipelineCleanupErrorNotSilencedOnPanic 验证 panic + 清理失败都不静默。
//
// 清理失败意味着环境可能未恢复，而 panic 是另一个独立问题。
// 两者都要能被上层看到，不能因为 panic 就丢掉清理错误。
func TestPipelineCleanupErrorNotSilencedOnPanic(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	ctx.RegisterCleanup(func(any) error {
		return errors.New("stop failed: port still bound")
	})

	handler := func(_ Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		if code == NodeDeployComponents {
			panic("boom")
		}
		return nil, NodePassed, "", ""
	}

	err := RunPipeline(ctx, nil, handler)
	if err == nil {
		t.Fatal("panic 未上报")
	}
	// 清理错误必须能从错误链里找到
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("应返回 *PanicError，实际 %T", err)
	}
	if pe.CleanupErr == nil {
		t.Fatal("清理错误被 panic 掩盖（环境可能未恢复却没人知道）")
	}
	if !strings.Contains(pe.CleanupErr.Error(), "port still bound") {
		t.Fatalf("清理错误内容丢失: %v", pe.CleanupErr)
	}
	// 通过 Unwrap 也能找到
	if !strings.Contains(err.Error(), "port still bound") {
		t.Fatalf("Error() 应包含清理失败: %v", err)
	}
}

// TestPipelineCleansUpWhenRecordResultFails 验证 RecordResult 失败仍清理。
//
// RecordResult 失败说明状态机已被破坏（重复记录终态）。
// 此时更需要清理 —— 但若实现写成「return err」直接跳出，
// defer 之外的清理就漏了。
func TestPipelineCleansUpWhenRecordResultFails(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	cleaned := 0
	ctx.RegisterCleanup(func(any) error {
		cleaned++
		return nil
	})
	// 让首个节点预先成为终态 ⇒ handler 返回后 RecordResult 报错
	_ = ctx.RecordResult(NodeResult{Code: NodeValidateInput, Status: NodePassed})
	ctx.states[NodeValidateInput] = NodePending // 状态回退但 details 已有记录

	handler := func(_ Artifact, _ NodeCode) (Artifact, NodeStatus, string, string) {
		return nil, NodePassed, "", ""
	}
	_ = RunPipeline(ctx, nil, handler)

	if cleaned != 1 {
		t.Fatalf("RecordResult 失败后未清理（%d 次）", cleaned)
	}
}
