package global

import "fmt"

// Decision 是资源申请决策（D11 §11.3）。
type Decision string

const (
	DecisionApproved Decision = "APPROVED"
	DecisionReduced  Decision = "REDUCED"
	DecisionRejected Decision = "REJECTED"
)

// ResourceRequest 是 Local Optimizer 的资源申请（D11 §11.3）。
type ResourceRequest struct {
	RequestID    string  `json:"request_id"`
	ProgramID    string  `json:"program_id"`
	RequestedCPU float64 `json:"requested_cpu"`
}

// ResourceDecision 是全局协调决策（D11 §11.3，含决策版本）。
type ResourceDecision struct {
	RequestID    string   `json:"request_id"`
	Decision     Decision `json:"decision"`
	AllocatedCPU float64  `json:"allocated_cpu"`
	Version      int      `json:"decision_version"`
	Reason       string   `json:"reason,omitempty"`
}

// Controller 是 Global Optimization Controller（D11 §2.3.1）。
//
// 协调 Local Optimizer 的资源申请，避免超分配（D11 §11.4 冲突解决）。
type Controller struct {
	top     *Topology
	alloc   map[string]Allocation
	version int
}

// NewController 创建全局控制器，传入拓扑与初始分配。
func NewController(t *Topology, alloc []Allocation) *Controller {
	m := make(map[string]Allocation, len(alloc))
	for _, a := range alloc {
		m[a.ProgramID] = a
	}
	return &Controller{top: t, alloc: m, version: 0}
}

// ProcessRequest 处理资源申请：检查节点剩余容量，超限则缩减或拒绝（D11 §11.3/§11.4）。
func (c *Controller) ProcessRequest(req ResourceRequest) (*ResourceDecision, error) {
	p, ok := c.top.Programs[req.ProgramID]
	if !ok {
		return nil, fmt.Errorf("程序 %s 不存在", req.ProgramID)
	}
	node := c.top.Nodes[p.NodeID]
	if node == nil {
		return nil, fmt.Errorf("节点 %s 不存在", p.NodeID)
	}

	// 计算节点已分配 CPU（排除当前申请程序自身，避免把申请程序反向缩减）。
	var usedCPU float64
	for pid, a := range c.alloc {
		if pid == req.ProgramID {
			continue
		}
		if op, ok := c.top.Programs[pid]; ok && op.NodeID == p.NodeID {
			usedCPU += a.CPU
		}
	}
	remaining := node.CPUAllocatable - usedCPU

	c.version++
	allocated := req.RequestedCPU
	decision := DecisionApproved
	reason := ""
	if req.RequestedCPU > remaining {
		if remaining <= 0 {
			return &ResourceDecision{
				RequestID: req.RequestID, Decision: DecisionRejected,
				AllocatedCPU: 0, Version: c.version, Reason: "节点无剩余 CPU",
			}, nil
		}
		allocated = remaining
		decision = DecisionReduced
		reason = fmt.Sprintf("超出节点剩余容量，缩减到 %.1f", remaining)
	}
	// 持久化授予结果，保证多次申请累积检测超分配（D11 §11.4）。
	if decision != DecisionRejected {
		c.alloc[req.ProgramID] = Allocation{ProgramID: req.ProgramID, CPU: allocated}
	}
	return &ResourceDecision{
		RequestID: req.RequestID, Decision: decision,
		AllocatedCPU: allocated, Version: c.version, Reason: reason,
	}, nil
}
