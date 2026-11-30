package global

import "testing"

// QA 回归：ProcessRequest 必须持久化授予结果 + 排除申请程序自身。
// 场景：节点 16，pulsar=6、starrocks=6；pulsar 申请 +8（6→8），应 APPROVED 8（不饿死申请程序）。
func TestProcessRequestAccumulates(t *testing.T) {
	top := NewTopology()
	top.AddNode(&Node{ID: "node-1", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddProgram(&Program{ID: "pulsar", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "starrocks", NodeID: "node-1", Priority: P1})

	alloc := []Allocation{
		{ProgramID: "pulsar", CPU: 6},
		{ProgramID: "starrocks", CPU: 6},
	}
	c := NewController(top, alloc)

	// pulsar 申请 +8（从 6 到 8），排除自身后剩余 16-6=10，8 ≤ 10 → 应全额批准。
	r1, err := c.ProcessRequest(ResourceRequest{RequestID: "r-1", ProgramID: "pulsar", RequestedCPU: 8})
	if err != nil {
		t.Fatalf("申请失败: %v", err)
	}
	if r1.Decision != DecisionApproved || r1.AllocatedCPU != 8 {
		t.Fatalf("pulsar 申请 8 应全额批准，实际 %+v（反向饿死申请程序是 bug）", r1)
	}

	// 第二次 starrocks 申请 +8（6→8），此时节点已分配 pulsar=8、starrocks=6，剩余 16-8=8，8 ≤ 8 → 应批准。
	r2, err := c.ProcessRequest(ResourceRequest{RequestID: "r-2", ProgramID: "starrocks", RequestedCPU: 8})
	if err != nil {
		t.Fatalf("申请失败: %v", err)
	}
	if r2.Decision != DecisionApproved || r2.AllocatedCPU != 8 {
		t.Fatalf("starrocks 申请 8 应批准，实际 %+v", r2)
	}
	// 累计 = 16，不超节点容量。
	if r1.AllocatedCPU+r2.AllocatedCPU > 16 {
		t.Errorf("累计分配应 ≤ 节点容量 16，实际 %v+%v", r1.AllocatedCPU, r2.AllocatedCPU)
	}
}

// QA 回归：ApplyAllocation 超容量应拒绝。
func TestApplyAllocationCapacityCheck(t *testing.T) {
	top := NewTopology()
	top.AddNode(&Node{ID: "node-1", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddProgram(&Program{ID: "pulsar", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "starrocks", NodeID: "node-1", Priority: P1})

	alloc, _ := Allocate(top, map[string]ResourceBudget{
		"pulsar":    {CPU: Range{4, 8, 12}},
		"starrocks": {CPU: Range{4, 8, 12}},
	})
	c := NewController(top, alloc)

	// 写 100 CPU（节点仅 16）应被拒绝。
	if err := c.ApplyAllocation("pulsar", 100); err == nil {
		t.Errorf("超容量 ApplyAllocation 应拒绝")
	}
}
