package experiment

import (
	"testing"
)

// 本文件覆盖 backlog N2 的**真实语义**（2026-12-06 重做）。
//
// 第一版我实现了一套「回跳时复用可复用节点产物」的机制，
// 但变异测试三项未检出，追查后发现：
//
//	唯一的回跳目标是节点 11（run_workload，见
//	controlplane/stage_handler.go:571），而可复用节点
//	（2/4/5/6/7/8）序号都**小于** 11 —— resetFrom 本来就
//	只重置 `Seq >= 11` 的节点，它们根本不在重置范围内。
//
// 也就是说那套机制在**当前唯一的回跳路径上一次也不会被调用**。
// 按「不伪造功能」的原则撤掉，改为用测试**如实锁定当前语义**，
// 并在回跳目标将来变早时立即报警。

// TestJumpToWorkloadRerunsOnlySamplingNodes 锁定 16 → 11 的重跑范围。
//
// 这是当前唯一的回跳路径。断言两件事：
//
//	① 节点 11~16 全部重跑（补采样必须重新采样，否则等于没回跳）
//	② 节点 1~10 **不受影响**（候选/制品/部署都没变）
//
// 第 ② 条是 backlog N2 的真正答案：**当前实现已经不会重复
// 物化/构建/部署** —— 因为它们序号小于目标，resetFrom 不会碰它们。
// N2 原本描述的「会重复物化/构建」在 16→11 这条路径上并不成立。
//
// 但如果将来有人把回跳目标改成节点 5（比如「改了源码要重新构建」），
// 第 ② 条会立刻红 —— 那时才需要真正的产物复用策略。
func TestJumpToWorkloadRerunsOnlySamplingNodes(t *testing.T) {
	ctx, err := NewAttemptContext("e1", "c1", "c1", 0)
	if err != nil {
		t.Fatalf("NewAttemptContext: %v", err)
	}
	all := AllNodeCodes()

	// 前 16 个节点都已完成（模拟跑到补采样判定）
	for _, c := range all[:16] {
		_ = ctx.RecordResult(NodeResult{Code: c, Status: NodePassed})
	}

	resetFrom(ctx, NodeRunWorkload)

	// ① 采样类节点必须重跑
	for _, c := range []NodeCode{
		NodeRunWorkload, NodeCollectMetrics, NodeReconcileDependencies,
		NodeVerifyCorrectness, NodeCheckWorkPoint, NodeRepeatOrSupplement,
	} {
		if got := ctx.State(c); got != NodePending {
			t.Fatalf("节点 %s 在回跳目标之后，必须重跑，实际 %s", c, got)
		}
	}

	// ② 目标之前的节点不得被触碰
	for _, c := range all[:10] {
		if got := ctx.State(c); got != NodePassed {
			t.Fatalf("节点 %s 在回跳目标之前，不应被重置，实际 %s"+
				"（若回跳目标改成更早节点，这里会红 —— 那时才需要产物复用策略）", c, got)
		}
	}
}

// TestResetFromDropsStaleResults 验证被重置的节点旧结果被删掉。
//
// 只改状态不删结果，会让 Result() 返回上一轮的数字 ——
// 下游读到的是「上一次采样的结论」，而状态显示它还没跑。
func TestResetFromDropsStaleResults(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	_ = ctx.RecordResult(NodeResult{
		Code: NodeCollectMetrics, Status: NodePassed, Reason: "第一轮采集",
	})

	resetFrom(ctx, NodeCollectMetrics)

	if r, ok := ctx.Result(NodeCollectMetrics); ok {
		t.Fatalf("重置后仍能读到旧结果：%+v（下游会读到上一轮的数字）", r)
	}
}

// TestResetFromToSnapshotInvalidatesDownstream 锁定「回跳到节点 2」的语义。
//
// 这是一条**当前不存在但将来可能需要**的回跳（改了候选内容要重来）。
// 它锁定的不变量是：回跳到节点 2 时，节点 5/6/7/8 的产物全部作废 ——
// 因为它们依赖新快照。
//
// 有了这条测试，将来若有人实现「回跳时复用产物」，必须先想清楚
// 「快照变了，产物还能不能复用」，而不能笼统地一律复用。
func TestResetFromToSnapshotInvalidatesDownstream(t *testing.T) {
	ctx, _ := NewAttemptContext("e1", "c1", "c1", 0)
	for _, c := range AllNodeCodes()[:10] {
		_ = ctx.RecordResult(NodeResult{Code: c, Status: NodePassed})
	}

	resetFrom(ctx, NodeCreateSnapshot)

	for _, c := range AllNodeCodes()[1:10] {
		if got := ctx.State(c); got != NodePending {
			t.Fatalf("回跳到节点 2 时，依赖新快照的节点 %s 必须重跑，实际 %s", c, got)
		}
	}
	// 节点 1 在目标之前，不受影响
	if got := ctx.State(NodeValidateInput); got != NodePassed {
		t.Fatalf("节点 1 在目标之前，不应被重置，实际 %s", got)
	}
}
