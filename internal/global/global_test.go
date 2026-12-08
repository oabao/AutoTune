package global

import "testing"

func TestTopologyColocatedPrograms(t *testing.T) {
	top := NewTopology()
	top.AddNode(&Node{ID: "node-1", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddNode(&Node{ID: "node-2", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddProgram(&Program{ID: "prog-a", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "prog-b", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "gateway", NodeID: "node-2", Priority: P2})

	// 同节点程序（潜在干扰）。
	colocated := top.ColocatedPrograms("prog-a")
	if len(colocated) != 1 || colocated[0].ID != "prog-b" {
		t.Fatalf("prog-a 的同节点程序应为 prog-b，实际 %d 个", len(colocated))
	}
	// 至少 3 个程序。
	if len(top.Programs) != 3 {
		t.Errorf("应管理 3 个程序，实际 %d", len(top.Programs))
	}
}

func TestTopologyInterferencePairs(t *testing.T) {
	top := NewTopology()
	top.AddNode(&Node{ID: "node-1", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddProgram(&Program{ID: "prog-a", NodeID: "node-1"})
	top.AddProgram(&Program{ID: "prog-b", NodeID: "node-1"})
	top.AddProgram(&Program{ID: "gateway", NodeID: "node-1"})

	pairs := top.InterferencePairs()
	// 3 个程序同节点 → C(3,2) = 3 对。
	if len(pairs) != 3 {
		t.Errorf("应有 3 对潜在干扰，实际 %d", len(pairs))
	}
}

func TestDetectInterference(t *testing.T) {
	// 干扰矩阵：prog-a 对 prog-b 的 disk 干扰 0.8。
	matrix := InterferenceMatrix{
		{"prog-a", "prog-b", DimCPU}:     0.3,
		{"prog-a", "prog-b", DimDisk}:    0.8,
		{"prog-b", "prog-a", DimCPU}:     0.5,
		{"prog-b", "prog-a", DimNetwork}: 0.7,
	}
	det := DetectInterference(matrix, 0.5)
	// 识别出 ≥2 种干扰。
	dims := map[ResourceDim]bool{}
	for _, d := range det {
		dims[d.Dim] = true
	}
	if len(dims) < 2 {
		t.Errorf("应识别至少 2 种干扰，实际 %v", dims)
	}
}

func TestAllocateWithinCapacity(t *testing.T) {
	top := NewTopology()
	top.AddNode(&Node{ID: "node-1", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddProgram(&Program{ID: "prog-a", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "prog-b", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "gateway", NodeID: "node-1", Priority: P2})

	budgets := map[string]ResourceBudget{
		"prog-a":  {CPU: Range{4, 8, 12}, MemoryGB: Range{8, 16, 24}},
		"prog-b":  {CPU: Range{4, 6, 12}, MemoryGB: Range{8, 12, 24}},
		"gateway": {CPU: Range{1, 2, 4}, MemoryGB: Range{2, 4, 8}},
	}
	alloc, err := Allocate(top, budgets)
	if err != nil {
		t.Fatalf("分配失败: %v", err)
	}
	// 总 CPU 不超过节点可分配。
	var totalCPU float64
	for _, a := range alloc {
		totalCPU += a.CPU
	}
	if totalCPU > 16 {
		t.Errorf("总 CPU %.1f 超过节点容量 16", totalCPU)
	}
	if len(alloc) != 3 {
		t.Errorf("应分配 3 个程序，实际 %d", len(alloc))
	}
}

func TestProcessRequestConflict(t *testing.T) {
	top := NewTopology()
	top.AddNode(&Node{ID: "node-1", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddProgram(&Program{ID: "prog-a", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "prog-b", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "gateway", NodeID: "node-1", Priority: P2})

	alloc, _ := Allocate(top, map[string]ResourceBudget{
		"prog-a":  {CPU: Range{4, 8, 12}},
		"prog-b":  {CPU: Range{4, 6, 12}},
		"gateway": {CPU: Range{1, 2, 4}},
	})

	c := NewController(top, alloc)
	// 超出容量的请求应被拒绝/缩减。
	req := ResourceRequest{RequestID: "r-1", ProgramID: "prog-b", RequestedCPU: 10}
	decision, err := c.ProcessRequest(req)
	if err != nil {
		t.Fatalf("处理请求失败: %v", err)
	}
	if decision.Decision == DecisionApproved && decision.AllocatedCPU > 8 {
		t.Errorf("超出容量的请求不应全额批准: %+v", decision)
	}
	_ = decision
}
