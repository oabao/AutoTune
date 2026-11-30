// Package global 实现 Multi-Program Global Optimizer（D11）。
//
// 负责资源拓扑、干扰识别、资源预算分配与全局优化协调，
// 在多个程序共享资源的场景下做全局资源优化，同时保障各程序 SLO。
package global

import "sort"

// ResourceDim 是资源维度（D11 §3.3）。
type ResourceDim string

const (
	DimCPU     ResourceDim = "cpu"
	DimMemory  ResourceDim = "memory"
	DimDisk    ResourceDim = "disk"
	DimNetwork ResourceDim = "network"
)

// Priority 是业务优先级（D11 §7.4，P0~P3）。
type Priority int

const (
	P0 Priority = 0 // 系统核心组件
	P1 Priority = 1 // 核心业务服务
	P2 Priority = 2 // 普通业务服务
	P3 Priority = 3 // 批处理/后台任务
)

// Node 是资源节点（D11 §3.3）。
type Node struct {
	ID                string  `json:"id"`
	CPUCores          float64 `json:"cpu_cores"`
	MemoryGB          float64 `json:"memory_gb"`
	CPUAllocatable    float64 `json:"cpu_allocatable"`
	MemoryAllocatable float64 `json:"memory_allocatable"`
}

// Program 是参与全局优化的程序（D11 §3.1）。
type Program struct {
	ID       string   `json:"id"`
	NodeID   string   `json:"node_id"`
	Priority Priority `json:"priority"`
}

// Topology 是资源拓扑（D11 §4）。
type Topology struct {
	Nodes    map[string]*Node
	Programs map[string]*Program
}

// NewTopology 创建空拓扑。
func NewTopology() *Topology {
	return &Topology{Nodes: make(map[string]*Node), Programs: make(map[string]*Program)}
}

// AddNode 添加资源节点。
func (t *Topology) AddNode(n *Node) {
	t.Nodes[n.ID] = n
}

// AddProgram 添加程序（含其运行节点）。
func (t *Topology) AddProgram(p *Program) {
	t.Programs[p.ID] = p
}

// ColocatedPrograms 返回与指定程序部署在同一节点的其他程序（D11 §4.1 潜在竞争）。
func (t *Topology) ColocatedPrograms(programID string) []*Program {
	p, ok := t.Programs[programID]
	if !ok {
		return nil
	}
	var out []*Program
	for _, other := range t.Programs {
		if other.ID != programID && other.NodeID == p.NodeID {
			out = append(out, other)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ProgramPair 是潜在资源竞争的程序对。
type ProgramPair struct {
	A, B string
}

// InterferencePairs 返回所有同节点程序对（潜在干扰候选，D11 §4.1）。
func (t *Topology) InterferencePairs() []ProgramPair {
	var pairs []ProgramPair
	ids := make([]string, 0, len(t.Programs))
	for id := range t.Programs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if t.Programs[ids[i]].NodeID == t.Programs[ids[j]].NodeID {
				pairs = append(pairs, ProgramPair{ids[i], ids[j]})
			}
		}
	}
	return pairs
}
