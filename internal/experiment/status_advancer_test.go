package experiment

import (
	"testing"
)

// TestStatusForNodeCoversAllNodes 验证 23 个节点每个都有明确答案。
//
// 允许「不映射」（返回 false），但不允许「漏了没想过」——
// 所以这里逐项列出期望，新增节点时这张表必须同步。
func TestStatusForNodeCoversAllNodes(t *testing.T) {
	expect := map[NodeCode]ExperimentStatus{
		NodeValidateInput:          ExperimentValidating,
		NodeCreateSnapshot:         ExperimentQueued,
		NodePrepareInputs:          ExperimentPreparing,
		NodeMaterializeCandidate:   ExperimentPreparing,
		NodeBuildOrFetchArtifact:   ExperimentBuilding,
		NodeApplyRuntimeChange:     ExperimentTesting,
		NodeDeployComponents:       ExperimentTesting,
		NodeProjectReadiness:             ExperimentTesting,
		NodeWarmup:                 ExperimentWarmingUp,
		NodeRunWorkload:            ExperimentBenchmarking,
		NodeCollectMetrics:         ExperimentCollecting,
		NodeReconcileDependencies:  ExperimentAggregating,
		NodeVerifyCorrectness:      ExperimentAggregating,
		NodeCheckWorkPoint:         ExperimentAggregating,
		NodeRepeatOrSupplement:     ExperimentAggregating,
		// 以下不映射
		NodePreflight:              "",
		NodeGenerateConclusion:     "",
		NodeCreateRetryIdentity:    "",
		NodeAbandonCandidate:       "",
		NodeCleanupAndRestore:      "",
		NodeVerifyRollback:         "",
		NodePersistEvidence:        "",
		NodeSubmitToCandidateMgr:   "",
	}

	all := AllNodeCodes()
	if len(all) != 23 {
		t.Fatalf("节点总数 = %d", len(all))
	}
	for _, c := range all {
		want, ok := expect[c]
		if !ok {
			t.Fatalf("节点 %s 没有期望值（新增节点必须同步这张表）", c)
		}
		got, mapped := StatusForNode(c)
		if want == "" {
			if mapped {
				t.Fatalf("节点 %s 不应映射状态，实际映射到 %s", c, got)
			}
			continue
		}
		if !mapped {
			t.Fatalf("节点 %s 应映射到 %s，实际不映射", c, want)
		}
		if got != want {
			t.Fatalf("节点 %s 映射 = %s，期望 %s", c, got, want)
		}
	}
}

// TestAdvancerFollowsNormalPath 验证正常路径能一路走到 COMPLETED。
//
// 这条是「状态机真的能跑通」的证据：若映射表有跳级
// （如 PREPARING → TESTING 缺 BUILDING），这里会红。
func TestAdvancerFollowsNormalPath(t *testing.T) {
	a := NewStatusAdvancer()

	// 按 23 节点顺序逐个推进
	for _, c := range AllNodeCodes() {
		if err := a.AdvanceForNode(c); err != nil {
			t.Fatalf("节点 %s 推进失败: %v", c, err)
		}
	}
	if err := a.Advance(ExperimentCompleted, NodeSubmitToCandidateMgr); err != nil {
		t.Fatalf("收尾推进失败: %v", err)
	}
	if a.Current() != ExperimentCompleted {
		t.Fatalf("最终状态 = %s，期望 COMPLETED", a.Current())
	}
}

// TestAdvancerRejectsSkip 验证不能跳级。
//
// 跳级意味着某些阶段从未执行，而报告上只看到一个「已完成」。
// 这是状态机存在的**唯一理由** —— 若允许跳级，它就是装饰。
func TestAdvancerRejectsSkip(t *testing.T) {
	a := NewStatusAdvancer() // CREATED
	// CREATED 直接到 COMPLETED：非法
	if err := a.Advance(ExperimentCompleted, NodeSubmitToCandidateMgr); err == nil {
		t.Fatal("CREATED 直接跳到 COMPLETED 被接受：中间阶段可被完全跳过")
	}
	if a.Current() != ExperimentCreated {
		t.Fatalf("非法推进后状态被改了: %s", a.Current())
	}
}

// TestAdvancerRejectsTransitionFromTerminal 验证终态无出边。
func TestAdvancerRejectsTransitionFromTerminal(t *testing.T) {
	a := NewStatusAdvancer()
	// 先走到 FAILED（CREATED → FAILED 在迁移表里是合法的：启动即失败）
	if err := a.Advance(ExperimentFailed, NodeValidateInput); err != nil {
		t.Fatalf("CREATED → FAILED 应合法: %v", err)
	}
	if err := a.Advance(ExperimentCompleted, NodeRunWorkload); err == nil {
		t.Fatal("FAILED 之后还能到 COMPLETED：终态有出边")
	}
}

// TestAdvancerIsIdempotentForSameStatus 验证同状态推进不报错。
//
// 多个节点映射到同一状态是正常的（2/4/5 都到 PREPARING），
// 若这里报错，正常路径就跑不通。
func TestAdvancerIsIdempotentForSameStatus(t *testing.T) {
	a := NewStatusAdvancer()
	// 先正常走到 PREPARING（不能跳级：CREATED → PREPARING 非法）
	for _, c := range []NodeCode{NodeValidateInput, NodeCreateSnapshot, NodePrepareInputs} {
		if err := a.AdvanceForNode(c); err != nil {
			t.Fatalf("推进 %s 失败: %v", c, err)
		}
	}
	before := len(a.Changes())
	if err := a.Advance(ExperimentPreparing, NodePrepareInputs); err != nil {
		t.Fatalf("同状态推进应幂等，报错: %v", err)
	}
	if len(a.Changes()) != before {
		t.Fatal("同状态推进不应记一条变更（审计里会出现无意义的重复）")
	}
}

// TestAdvancerRecordsEveryChange 验证每次真实推进都有记录。
//
// 没有记录就无法回答「这次实验经过了哪些阶段」，
// 而这正是审计要问的第一个问题。
func TestAdvancerRecordsEveryChange(t *testing.T) {
	a := NewStatusAdvancer()
	_ = a.AdvanceForNode(NodeValidateInput)
	_ = a.AdvanceForNode(NodeCreateSnapshot)
	_ = a.AdvanceForNode(NodePrepareInputs)

	ch := a.Changes()
	if len(ch) != 3 {
		t.Fatalf("应记录 3 次推进，实际 %d", len(ch))
	}
	if ch[0].From != ExperimentCreated || ch[0].To != ExperimentValidating || ch[0].Trigger != NodeValidateInput {
		t.Fatalf("第 1 条记录不符: %+v", ch[0])
	}
	if ch[1].From != ExperimentValidating || ch[1].To != ExperimentQueued {
		t.Fatalf("第 2 条记录不符: %+v", ch[1])
	}
	if ch[2].From != ExperimentQueued || ch[2].To != ExperimentPreparing {
		t.Fatalf("第 3 条记录不符: %+v", ch[2])
	}
}

// TestPipelineAdvancesStatusPerNode 是 N22 的**接线验证**。
//
// 与上面几个的区别：
//
//	那几条测「推进器本身对不对」（纯逻辑）
//	这条测「管线有没有用它」（接线）
//
// 只有后者能发现「推进器写了但没人调」—— 这正是 N18 的教训
// （投影函数写好了，但没有任何生产调用）。
func TestPipelineAdvancesStatusPerNode(t *testing.T) {
	ctx, err := NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}
	a := NewStatusAdvancer()
	ctx.SetStatusAdvancer(a)

	h := func(input Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		return input, NodePassed, "", ""
	}
	if err := RunPipeline(ctx, nil, h); err != nil {
		t.Fatalf("RunPipeline: %v", err)
	}

	// 跑完 23 节点后必须到达 AGGREGATING（节点 16 是最后一个映射状态的）
	// 或更后（若实现把 COMPLETED 也推进了）
	got := a.Current()
	if got == ExperimentCreated {
		t.Fatal("跑完 23 节点状态仍是 CREATED：管线没有调用推进器")
	}
	if len(a.Changes()) < 8 {
		t.Fatalf("推进记录只有 %d 条，期望至少 8 条（阶段数）: %+v", len(a.Changes()), a.Changes())
	}

	// 每条记录都必须来自真实节点
	for _, c := range a.Changes() {
		if c.Trigger == "" {
			t.Fatalf("有推进记录没有触发节点: %+v", c)
		}
	}
}

// TestPipelineWithoutAdvancerStillWorks 是对照组：
// 没配推进器时管线必须照常工作（旧调用点不能被打断）。
func TestPipelineWithoutAdvancerStillWorks(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	// 不调用 SetStatusAdvancer
	h := func(input Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		return input, NodePassed, "", ""
	}
	if err := RunPipeline(ctx, nil, h); err != nil {
		t.Fatalf("未配推进器时管线不该失败: %v", err)
	}
}

// TestAdvancerFailureStopsPipeline 验证非法迁移会让管线停下。
//
// 状态机若只「记录问题」而不阻止执行，它就只是装饰。
func TestAdvancerFailureStopsPipeline(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	a := NewStatusAdvancer()
	// 把状态推到终态，后续节点推进必然非法
	_ = a.Advance(ExperimentFailed, NodeValidateInput)
	ctx.SetStatusAdvancer(a)

	h := func(input Artifact, code NodeCode) (Artifact, NodeStatus, string, string) {
		return input, NodePassed, "", ""
	}
	// 节点 2 要推 QUEUED，而 FAILED → QUEUED 非法
	if err := RunPipeline(ctx, nil, h); err == nil {
		t.Fatal("非法状态迁移却让管线跑完：状态机没有阻止执行")
	}
}
