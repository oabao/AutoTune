package experiment

import (
	"errors"
	"strings"
	"testing"
)

// 本文件测试 ④ 的统一编排契约：23 节点标识、AttemptContext、清理语义。
//
// 依据：codex 第二阶段评审的关键路线调整
//
//	「不能等到 ④-8 才补编排器；那会把各阶段函数之间隐含的
//	  生命周期问题集中暴露。应在 ④-5b 之前先做编排器契约。」
//
// 本文件的测试重点不是「功能能跑」，而是**契约的不变量**：
// 哪些状态组合不允许、哪些顺序必须保证、哪些信息不能丢。

// ============================================================
// 1. 23 个节点标识完整且唯一
// ============================================================

// TestAllNodeCodesAre23AndUnique 钉住节点总数与唯一性。
//
// 节点数变化意味着落库表、编排器、报告全要跟着改 ——
// 不能被无声地夹带进某个功能 PR。
func TestAllNodeCodesAre23AndUnique(t *testing.T) {
	codes := AllNodeCodes()
	if len(codes) != 23 {
		t.Fatalf("④ 应有 23 个节点，实际 %d", len(codes))
	}
	seen := map[NodeCode]bool{}
	for _, c := range codes {
		if c == "" {
			t.Fatal("存在空节点码")
		}
		if seen[c] {
			t.Fatalf("节点码重复: %s", c)
		}
		seen[c] = true
	}
	// 顺序必须稳定（两次调用相同）
	again := AllNodeCodes()
	for i := range codes {
		if codes[i] != again[i] {
			t.Fatalf("节点顺序不稳定，第 %d 项不同", i)
		}
	}
}

// TestNodeCodeSeqIsOneBased 验证序号从 1 开始且连续。
func TestNodeCodeSeqIsOneBased(t *testing.T) {
	if NodeCodeSeq(NodeValidateInput) != 1 {
		t.Fatalf("首节点序号应为 1，实际 %d", NodeCodeSeq(NodeValidateInput))
	}
	if NodeCodeSeq(NodeSubmitToCandidateMgr) != 23 {
		t.Fatalf("末节点序号应为 23，实际 %d", NodeCodeSeq(NodeSubmitToCandidateMgr))
	}
	if NodeCodeSeq(NodeCode("not_a_node")) != 0 {
		t.Fatal("未知节点序号应为 0")
	}
}

// TestNodeCodesMatchConsensusDoc 验证节点码与共识文档一致。
//
// 落库唯一键 (experiment_attempt_id, node_code) 依赖这些取值，
// 改一个字就是数据不兼容。
func TestNodeCodesMatchConsensusDoc(t *testing.T) {
	want := []string{
		"validate_input", "create_snapshot", "preflight", "prepare_inputs",
		"materialize_candidate", "build_or_fetch_artifact", "apply_runtime_change",
		"deploy_components", "check_ready", "warmup", "run_workload",
		"collect_metrics", "reconcile_dependencies", "verify_correctness",
		"check_work_point", "repeat_or_supplement", "generate_conclusion",
		"create_retry_identity", "abandon_candidate_if_exhausted",
		"cleanup_and_restore", "verify_rollback", "persist_evidence",
		"submit_to_candidate_manager",
	}
	got := AllNodeCodes()
	if len(got) != len(want) {
		t.Fatalf("节点数不符: %d vs %d", len(got), len(want))
	}
	for i, w := range want {
		if string(got[i]) != w {
			t.Fatalf("第 %d 个节点码应为 %q，实际 %q", i+1, w, got[i])
		}
	}
}

// ============================================================
// 2. 节点状态语义
// ============================================================

// TestSkippedIsSuccessButDistinguishable 验证 SKIPPED 算「走过去」
// 但**明确区别于 PASSED**。
//
// 混在一起会怎样：报告里「对账通过」与「没做对账」长得一样，
// 审计会以为真的对过账。
func TestSkippedIsSuccessButDistinguishable(t *testing.T) {
	if !NodeSkipped.IsSuccess() {
		t.Fatal("SKIPPED 应算走过去（条件性节点跳过不是失败）")
	}
	if NodeSkipped == NodePassed {
		t.Fatal("SKIPPED 与 PASSED 必须是不同取值")
	}
	if !NodeSkipped.IsTerminal() {
		t.Fatal("SKIPPED 应是终态")
	}
}

// TestTerminalStatesSet 验证终态集合正确。
func TestTerminalStatesSet(t *testing.T) {
	terminals := []NodeStatus{NodePassed, NodeFailed, NodeSkipped, NodeBlocked}
	for _, s := range terminals {
		if !s.IsTerminal() {
			t.Fatalf("%s 应是终态", s)
		}
	}
	for _, s := range []NodeStatus{NodePending, NodeRunning} {
		if s.IsTerminal() {
			t.Fatalf("%s 不该是终态（否则编排器会跳过它）", s)
		}
	}
}

// ============================================================
// 3. AttemptContext 初始化
// ============================================================

// TestNewAttemptContextInitializesAllPending 验证 23 个节点全初始化成 PENDING。
//
// 未初始化的状态读取时会被当成「未执行」，而「未执行」与
// 「还没轮到」是两件事 —— 后者意味着编排器会去执行它。
func TestNewAttemptContextInitializesAllPending(t *testing.T) {
	c, err := NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}
	for _, code := range AllNodeCodes() {
		if got := c.State(code); got != NodePending {
			t.Fatalf("节点 %s 初始状态应为 PENDING，实际 %s", code, got)
		}
	}
}

// TestNewAttemptContextRejectsIncompleteIdentity 验证身份残缺被拒。
//
// 缺 LogicalID 时重试链断裂：C1-R1 会变成一个独立的逻辑候选，
// 而 ② 会以为这是两个不同的想法。
func TestNewAttemptContextRejectsIncompleteIdentity(t *testing.T) {
	cases := []struct{ name, exp, cand, logical string }{
		{"缺 ExperimentID", "", "c1", "c1"},
		{"缺 CandidateID", "e1", "", "c1"},
		{"缺 LogicalID", "e1", "c1", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewAttemptContext(tc.exp, tc.cand, tc.logical, 0); err == nil {
				t.Fatalf("%s 未被拒绝", tc.name)
			}
		})
	}
	// 负 RetryNo 也拒
	if _, err := NewAttemptContext("e1", "c1", "c1", -1); err == nil {
		t.Fatal("负 RetryNo 未被拒绝")
	}
}

// ============================================================
// 4. 记录结果的不变量
// ============================================================

// TestRecordResultRejectsDoubleTerminal 验证终态不得改写。
//
// 允许改写的话，「这一轮走到哪了」会反复变化，
// 恢复时就无法确定从哪个节点继续 —— 而重跑一个已通过的
// 昂贵节点（如构建）是纯浪费。
func TestRecordResultRejectsDoubleTerminal(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	if err := c.RecordResult(NodeResult{Code: NodeBuildOrFetchArtifact, Status: NodePassed}); err != nil {
		t.Fatalf("首次记录: %v", err)
	}
	err := c.RecordResult(NodeResult{Code: NodeBuildOrFetchArtifact, Status: NodeFailed})
	if err == nil {
		t.Fatal("终态被改写了（恢复进度会乱）")
	}
	if !strings.Contains(err.Error(), string(NodeBuildOrFetchArtifact)) {
		t.Fatalf("错误信息应指出节点: %v", err)
	}
}

// TestRecordResultRejectsUnknownNode 验证未知节点码被拒。
func TestRecordResultRejectsUnknownNode(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	if err := c.RecordResult(NodeResult{Code: NodeCode("bogus"), Status: NodePassed}); err == nil {
		t.Fatal("未知节点码未被拒绝")
	}
}

// TestNextNodeFollowsDeclarationOrder 验证推进顺序。
func TestNextNodeFollowsDeclarationOrder(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	if got := c.NextNode(); got != NodeValidateInput {
		t.Fatalf("首个待执行节点应是 validate_input，实际 %s", got)
	}
	_ = c.RecordResult(NodeResult{Code: NodeValidateInput, Status: NodePassed})
	if got := c.NextNode(); got != NodeCreateSnapshot {
		t.Fatalf("第二个应是 create_snapshot，实际 %s", got)
	}
	// 跳过也算走过去
	_ = c.RecordResult(NodeResult{Code: NodeCreateSnapshot, Status: NodeSkipped})
	if got := c.NextNode(); got != NodePreflight {
		t.Fatalf("SKIPPED 后应推进到 preflight，实际 %s", got)
	}
}

// TestFailedNodeReturnsEarliest 验证返回**最早**的失败节点。
//
// 排障要从最早的失败看起：后面的失败往往是前一个的连锁反应。
func TestFailedNodeReturnsEarliest(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	_ = c.RecordResult(NodeResult{Code: NodeDeployComponents, Status: NodeFailed})
	_ = c.RecordResult(NodeResult{Code: NodeVerifyCorrectness, Status: NodeFailed})
	if got := c.FailedNode(); got != NodeDeployComponents {
		t.Fatalf("应返回最早的失败节点 deploy_components，实际 %s", got)
	}
	// Blocked 也算
	c2, _ := NewAttemptContext("e1", "c2", "c2", 0)
	_ = c2.RecordResult(NodeResult{Code: NodePreflight, Status: NodeBlocked})
	if got := c2.FailedNode(); got != NodePreflight {
		t.Fatalf("BLOCKED 应被算作失败节点，实际 %s", got)
	}
}

// TestProgressCountsTerminals 验证进度统计。
func TestProgressCountsTerminals(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	done, total := c.Progress()
	if done != 0 || total != 23 {
		t.Fatalf("初始进度应为 0/23，实际 %d/%d", done, total)
	}
	_ = c.RecordResult(NodeResult{Code: NodeValidateInput, Status: NodePassed})
	_ = c.RecordResult(NodeResult{Code: NodeCreateSnapshot, Status: NodeSkipped})
	done, _ = c.Progress()
	if done != 2 {
		t.Fatalf("进度应为 2，实际 %d", done)
	}
}

// ============================================================
// 5. 清理语义（codex 指出的真实泄漏点）
// ============================================================

// TestCleanupsRunInReverseOrder 验证清理按逆序执行。
//
// 部署顺序是「依赖先、应用后」，清理必须反过来（先停应用、再停依赖）。
// 正序清理会让应用进程在依赖已停的状态下被停止，产生无意义的错误日志。
func TestCleanupsRunInReverseOrder(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	var order []string
	c.RegisterCleanup(func(any) error { order = append(order, "dep"); return nil })
	c.RegisterCleanup(func(any) error { order = append(order, "app"); return nil })

	if err := c.RunCleanups(nil); err != nil {
		t.Fatalf("RunCleanups: %v", err)
	}
	if len(order) != 2 || order[0] != "app" || order[1] != "dep" {
		t.Fatalf("清理顺序应为 [app dep]（逆序），实际 %v", order)
	}
}

// TestCleanupFailureDoesNotStopOthers 验证单个清理失败不中断其余。
//
// 中断的话，一个无关紧要的清理失败会让真正需要清理的资源被漏掉 ——
// 而资源泄漏比「某个清理报错」严重得多。
func TestCleanupFailureDoesNotStopOthers(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	var ran []string
	c.RegisterCleanup(func(any) error { ran = append(ran, "first"); return nil })
	c.RegisterCleanup(func(any) error { ran = append(ran, "second"); return errors.New("boom") })
	c.RegisterCleanup(func(any) error { ran = append(ran, "third"); return nil })

	err := c.RunCleanups(nil)
	if err == nil {
		t.Fatal("有清理失败却返回 nil（失败被吞掉）")
	}
	if len(ran) != 3 {
		t.Fatalf("三个清理都应执行，实际 %v", ran)
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("失败原因丢失: %v", err)
	}
}

// TestCleanupsAreIdempotent 验证重复清理只执行一次。
func TestCleanupsAreIdempotent(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	calls := 0
	c.RegisterCleanup(func(any) error { calls++; return nil })

	_ = c.RunCleanups(nil)
	_ = c.RunCleanups(nil)
	if calls != 1 {
		t.Fatalf("重复清理执行了 %d 次（应 1 次）", calls)
	}
}

// TestCleanupCountReflectsRegistrations 验证能查到注册了几个清理动作。
//
// 这条用于防范 codex 指出的真实泄漏：**部署成功后必须注册清理**。
// 若成功路径没注册，CleanupCount 会是 0 —— 可被测试直接抓到。
func TestCleanupCountReflectsRegistrations(t *testing.T) {
	c, _ := NewAttemptContext("e1", "c1", "c1", 0)
	if c.CleanupCount() != 0 {
		t.Fatal("初始不应有清理动作")
	}
	c.RegisterCleanup(func(any) error { return nil })
	if c.CleanupCount() != 1 {
		t.Fatalf("应注册 1 个，实际 %d", c.CleanupCount())
	}
	// 注册 nil 应被忽略（而不是在清理时 panic）
	c.RegisterCleanup(nil)
	if c.CleanupCount() != 1 {
		t.Fatalf("nil 清理被计入，实际 %d", c.CleanupCount())
	}
}

// TestNilContextIsSafe 验证 nil 上下文上的查询不 panic。
//
// 编排器在「上下文没建起来就失败」的路径上会持有 nil，
// 而那时仍要能安全地问「有没有清理动作」。
func TestNilContextIsSafe(t *testing.T) {
	var c *AttemptContext
	if c.CleanupCount() != 0 {
		t.Fatal("nil 上下文的清理数应为 0")
	}
	if c.State(NodeValidateInput) != NodePending {
		t.Fatal("nil 上下文的状态应返回 PENDING")
	}
	if err := c.RunCleanups(nil); err != nil {
		t.Fatalf("nil 上下文清理应无错: %v", err)
	}
}

// TestAllNodesExplicitlyInitialized 验证 23 个节点**真的都在 map 里**，
// 而不是靠 State() 的 PENDING 兜底掩盖。
//
// 首次变异（初始化时漏掉最后一个节点）没被检出：
// 因为 State() 对缺失键返回 PENDING（兜底），
// 而所有断言都走 State() —— 兜底把「没初始化」变成「看起来是 PENDING」。
//
// 这两者有实际差别：
//   · 没初始化 ⇒ 将来若改 State() 的兜底值（比如改成 BLOCKED 表示
//     「编排器不认识这个节点」），那个节点会静默变成 BLOCKED；
//   · 初始化了 ⇒ 任何状态查询都基于明确写入的事实。
// 因此这里直接检查内部 map 的键集合。
func TestAllNodesExplicitlyInitialized(t *testing.T) {
	c, err := NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}
	if len(c.states) != 23 {
		t.Fatalf("应显式初始化 23 个节点状态，实际 %d（State() 的 PENDING 兜底会掩盖缺失）",
			len(c.states))
	}
	for _, code := range AllNodeCodes() {
		if _, ok := c.states[code]; !ok {
			t.Fatalf("节点 %s 未被显式初始化（靠 State() 兜底）", code)
		}
	}
}
