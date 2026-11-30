package global

import "testing"

// TestGlobalOptimizationClosedLoop 验证多程序全局优化闭环（plan.md §13.3 验收）。
func TestGlobalOptimizationClosedLoop(t *testing.T) {
	// 1. 资源拓扑：3 程序、2 节点。
	top := NewTopology()
	top.AddNode(&Node{ID: "node-1", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddNode(&Node{ID: "node-2", CPUCores: 16, MemoryGB: 64, CPUAllocatable: 16, MemoryAllocatable: 64})
	top.AddProgram(&Program{ID: "pulsar", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "starrocks", NodeID: "node-1", Priority: P1})
	top.AddProgram(&Program{ID: "gateway", NodeID: "node-2", Priority: P2})

	// 2. 干扰识别（≥2 种）。
	matrix := InterferenceMatrix{
		{"pulsar", "starrocks", DimCPU}:     0.3,
		{"pulsar", "starrocks", DimDisk}:    0.8,
		{"starrocks", "pulsar", DimNetwork}: 0.7,
	}
	interferences := DetectInterference(matrix, 0.5)
	if len(interferences) < 2 {
		t.Fatalf("应识别至少 2 种干扰，实际 %d", len(interferences))
	}

	// 3. 全局资源分配计划。
	budgets := map[string]ResourceBudget{
		"pulsar":    {CPU: Range{4, 8, 12}, MemoryGB: Range{8, 16, 24}},
		"starrocks": {CPU: Range{4, 6, 12}, MemoryGB: Range{8, 12, 24}},
		"gateway":   {CPU: Range{1, 2, 4}, MemoryGB: Range{2, 4, 8}},
	}
	alloc, err := Allocate(top, budgets)
	if err != nil {
		t.Fatalf("分配失败: %v", err)
	}

	// 4. 资源申请 + 冲突处理（超出容量缩减）。
	c := NewController(top, alloc)
	snapshot := c.Snapshot() // 回滚快照

	req := ResourceRequest{RequestID: "r-1", ProgramID: "starrocks", RequestedCPU: 20}
	decision, err := c.ProcessRequest(req)
	if err != nil {
		t.Fatalf("处理请求失败: %v", err)
	}
	if decision.Decision == DecisionApproved && decision.AllocatedCPU > 8 {
		t.Errorf("超出容量的请求不应全额批准: %+v", decision)
	}

	// 5. SLO 检查（违反时识别）。
	guard := NewSLOGuard(map[string]ProgramSLO{
		"pulsar": {P99Max: 30, ThroughputMin: 1000},
	})
	ok, violations := guard.Check("pulsar", map[string]float64{"p99_latency_ms": 50, "throughput": 1200})
	if ok || len(violations) == 0 {
		t.Errorf("P99 超限应违规，实际 ok=%v violations=%v", ok, violations)
	}

	// 6. 回滚（恢复到调整前）。
	c.Restore(snapshot)
	if _, err := c.ProcessRequest(ResourceRequest{RequestID: "r-2", ProgramID: "starrocks", RequestedCPU: 6}); err != nil {
		t.Errorf("回滚后应可正常处理请求: %v", err)
	}

	t.Logf("全局优化闭环：%d 程序、%d 干扰、%d 分配", len(top.Programs), len(interferences), len(alloc))
}
