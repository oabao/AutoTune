package global

import (
	"fmt"
	"sort"
)

// Range 是资源范围（min/target/max，D11 §11.2）。
type Range struct {
	Min    float64 `json:"min"`
	Target float64 `json:"target"`
	Max    float64 `json:"max"`
}

// ResourceBudget 是程序资源预算（D11 §11.2）。
type ResourceBudget struct {
	CPU      Range `json:"cpu"`
	MemoryGB Range `json:"memory_gb"`
}

// Allocation 是资源分配结果。
type Allocation struct {
	ProgramID string  `json:"program_id"`
	CPU       float64 `json:"cpu"`
	MemoryGB  float64 `json:"memory_gb"`
}

// Allocate 按优先级在节点容量约束下分配资源预算（D11 §8.3 Greedy，MVP）。
//
// 先保障 P0/P1 的 target，超容量时缩减到 min；仍不足则报错。
func Allocate(t *Topology, budgets map[string]ResourceBudget) ([]Allocation, error) {
	// 按节点分组，节点内按优先级排序。
	nodePrograms := make(map[string][]*Program)
	for _, p := range t.Programs {
		nodePrograms[p.NodeID] = append(nodePrograms[p.NodeID], p)
	}
	var out []Allocation
	for nodeID, progs := range nodePrograms {
		node := t.Nodes[nodeID]
		if node == nil {
			return nil, fmt.Errorf("节点 %s 不存在", nodeID)
		}
		sort.Slice(progs, func(i, j int) bool { return progs[i].Priority < progs[j].Priority })

		remainingCPU := node.CPUAllocatable
		remainingMem := node.MemoryAllocatable
		for _, p := range progs {
			b, ok := budgets[p.ID]
			if !ok {
				continue
			}
			cpu := b.CPU.Target
			mem := b.MemoryGB.Target
			// 超容量则缩减到 min。
			if cpu > remainingCPU {
				cpu = b.CPU.Min
			}
			if mem > remainingMem {
				mem = b.MemoryGB.Min
			}
			if cpu > remainingCPU || mem > remainingMem {
				return nil, fmt.Errorf("节点 %s 资源不足：程序 %s 最低需求 cpu=%.1f mem=%.1f 超过剩余 cpu=%.1f mem=%.1f",
					nodeID, p.ID, cpu, mem, remainingCPU, remainingMem)
			}
			remainingCPU -= cpu
			remainingMem -= mem
			out = append(out, Allocation{ProgramID: p.ID, CPU: cpu, MemoryGB: mem})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ProgramID < out[j].ProgramID })
	return out, nil
}
