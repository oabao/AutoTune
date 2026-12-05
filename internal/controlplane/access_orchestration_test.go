package controlplane

import (
	"strings"
	"testing"
)

// 本文件是「①-A 接入编排骨架」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2（①-A 24 节点）
//
// 为什么要先搭骨架而不是直接实现全部节点——
//
// 24 个节点如果一次性全写，很可能是 24 个空壳：
// 每个都打了日志、返回了 OK，但没有任何真实副作用。
// 那种「看起来完成」的代码比明确报 NOT_IMPLEMENTED 更危险 ——
// 它会让人以为流程能跑，直到真接一个程序时才发现全是假的。
//
// 骨架的价值在于：
//  1. 节点顺序、依赖、状态机被固定下来（这是最难改的部分）
//  2. 每个节点有明确的状态契约（PENDING/RUNNING/DONE/SKIPPED/FAILED/BLOCKED）
//  3. 未实现的节点明确返回 NOT_IMPLEMENTED，不假装成功
//  4. 后续每个 PR 填实 1-3 个节点，都有明确的验收边界

// TestAccessPlanHas24Nodes 钉住：必须严格 24 个节点，顺序与设计文档一致。
//
// 数量与顺序是流程定义本身。少一个说明漏了步骤，
// 顺序错说明依赖关系理解错了（如「人工冻结」跑到「依赖摸底」前面）。
func TestAccessPlanHas24Nodes(t *testing.T) {
	nodes := AccessPlan()

	if len(nodes) != 24 {
		t.Fatalf("①-A 应有 24 个节点，实际 %d", len(nodes))
	}

	// 首尾必须正确
	if nodes[0].ID != AccessNodeRegisterProgram {
		t.Errorf("首个节点应为登记程序，实际 %s", nodes[0].ID)
	}
	if nodes[len(nodes)-1].ID != AccessNodeEnterEvolution {
		t.Errorf("末个节点应为进入进化入口，实际 %s", nodes[len(nodes)-1].ID)
	}

	// 关键顺序：人工冻结必须在最终位置之前，依赖摸底在其之前
	idx := map[AccessNodeID]int{}
	for i, n := range nodes {
		idx[n.ID] = i
	}
	// 关键在于「先后关系」而非绝对位置
	orderChecks := [][2]AccessNodeID{
		{AccessNodeDiscoverDependency, AccessNodeCheckDepCapacity}, // 先发现依赖，再摸底
		{AccessNodeCheckDepCapacity, AccessNodeFreezeContract},     // 摸底在冻结前
		{AccessNodeVerifyCorrectness, AccessNodeFreezeContract},    // 验证正确性在冻结前
		{AccessNodeFreezeContract, AccessNodeCollectBaseline},      // 冻结在基线前
		{AccessNodeCollectBaseline, AccessNodeEnterEvolution},      // 基线在进入进化前
	}
	for _, pair := range orderChecks {
		if idx[pair[0]] >= idx[pair[1]] {
			t.Errorf("顺序错误：%s 应在 %s 之前", pair[0], pair[1])
		}
	}
}

// TestAccessPlanNodesHaveMetadata 钉住：每个节点都有可读名称、分组、必选性。
//
// 缺这些信息的话，前端无法渲染进度，日志也无法解释「卡在哪一步」。
func TestAccessPlanNodesHaveMetadata(t *testing.T) {
	for _, n := range AccessPlan() {
		if n.ID == "" {
			t.Error("节点 ID 不应为空")
		}
		if n.Name == "" {
			t.Errorf("节点 %s 缺少可读名称", n.ID)
		}
		if n.Group == "" {
			t.Errorf("节点 %s 缺少分组", n.ID)
		}
	}
}

// TestAccessRunReportsNotImplemented 钉住：未实现的节点必须明确报 NOT_IMPLEMENTED。
//
// 这是骨架最核心的契约：不能假装成功。
// 一个「所有节点都返回 OK」的骨架会让人误以为流程可用。
func TestAccessRunReportsNotImplemented(t *testing.T) {
	r := newAccessRun()

	// 走到第一个节点就应该停下（因为还没实现）
	state, err := r.Step(AccessNodeRegisterProgram, nil)

	if err == nil && state != NodeStatusNotImplemented {
		t.Errorf("未实现的节点应返回 NOT_IMPLEMENTED 状态或错误，实际 state=%s err=%v", state, err)
	}
	if state != NodeStatusNotImplemented {
		t.Errorf("未实现节点状态应明确为 %s，实际 %s", NodeStatusNotImplemented, state)
	}
}

// TestAccessRunStopsOnBlocked 钉住：BLOCKED 必须中止后续节点。
//
// 场景：缺正确性能力 → 后续所有节点都不该跑。
// 继续跑会把「没有正确性」的假设当成已验证事实。
func TestAccessRunStopsOnBlocked(t *testing.T) {
	r := newAccessRun()

	// 人为把靠前的节点标为 BLOCKED（第 2 位）
	r.ForceState(AccessNodeRegisterEnvironment, NodeStatusBlocked)

	// 其**后续**节点不可继续
	if r.CanProceed(AccessNodeDiscoverProgram) {
		t.Error("前序节点 BLOCKED 时，后续节点不应可继续")
	}
	// 但**更前面**的节点不受影响（阻断只向后传播）
	if !r.CanProceed(AccessNodeRegisterProgram) {
		t.Error("阻断不应向前传播：更靠前的节点应仍可执行")
	}
}

// TestAccessRunTracksProgress 钉住：能查询任一节点的当前状态。
func TestAccessRunTracksProgress(t *testing.T) {
	r := newAccessRun()

	// 初始全部 PENDING
	for _, n := range AccessPlan() {
		if got := r.StateOf(n.ID); got != NodeStatusPending {
			t.Errorf("初始状态 %s 应为 PENDING，实际 %s", n.ID, got)
		}
	}

	r.ForceState(AccessNodeRegisterProgram, NodeStatusDone)

	if got := r.StateOf(AccessNodeRegisterProgram); got != NodeStatusDone {
		t.Errorf("设置后应为 DONE，实际 %s", got)
	}
	if got := r.StateOf(AccessNodeRegisterEnvironment); got != NodeStatusPending {
		t.Errorf("未触碰的节点应仍为 PENDING，实际 %s", got)
	}
}

// TestAccessRunSummary 钉住：能生成可读进度摘要（供前端与日志）。
func TestAccessRunSummary(t *testing.T) {
	r := newAccessRun()
	r.ForceState(AccessNodeRegisterProgram, NodeStatusDone)
	r.ForceState(AccessNodeRegisterEnvironment, NodeStatusDone)

	s := r.Summary()
	if s == "" {
		t.Fatal("摘要不应为空")
	}
	if !strings.Contains(s, "2") {
		t.Errorf("摘要应体现已完成数量，实际 %q", s)
	}
}

// TestAccessRunSkipsOptionalNodes 钉住：无依赖时「依赖摸底」应可跳过。
//
// 设计文档 §2 节点 19：无外部依赖则跳过。
// 跳过必须是显式状态（SKIPPED），不能记成 DONE ——
// 否则审计时分不清「真的做了」和「不需要做」。
func TestAccessRunSkipsOptionalNodes(t *testing.T) {
	r := newAccessRun()

	if !r.IsOptional(AccessNodeCheckDepCapacity) {
		t.Error("依赖能力摸底应为可选节点（无依赖时可跳过）")
	}
	if !r.IsOptional(AccessNodeDiscoverDependency) {
		t.Error("依赖发现应为可选节点")
	}
	// 正确性验证不是可选 —— 缺它必须阻断
	if r.IsOptional(AccessNodeVerifyCorrectness) {
		t.Error("正确性验证不应为可选节点（缺它必须阻断）")
	}
}
