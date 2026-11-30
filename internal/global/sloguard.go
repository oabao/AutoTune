package global

import "fmt"

// ProgramSLO 是程序级 SLO 约束（D11 §7.3）。
type ProgramSLO struct {
	P99Max        float64 `json:"p99_max"`
	ThroughputMin float64 `json:"throughput_min"`
	ErrorRateMax  float64 `json:"error_rate_max"`
}

// SLOGuard 是全局 SLO 保护器（D11 §2.3.9），判断资源调整是否影响业务。
type SLOGuard struct {
	slos map[string]ProgramSLO
}

// NewSLOGuard 创建 SLO 保护器。
func NewSLOGuard(slos map[string]ProgramSLO) *SLOGuard {
	return &SLOGuard{slos: slos}
}

// Check 判断某程序的指标是否满足其 SLO，返回违规项。
func (g *SLOGuard) Check(programID string, metrics map[string]float64) (bool, []string) {
	slo, ok := g.slos[programID]
	if !ok {
		return true, nil // 未定义 SLO 则不校验
	}
	var violations []string
	if v, ok := metrics["p99_latency_ms"]; ok && slo.P99Max > 0 && v > slo.P99Max {
		violations = append(violations, "p99_latency_ms")
	}
	if v, ok := metrics["throughput"]; ok && slo.ThroughputMin > 0 && v < slo.ThroughputMin {
		violations = append(violations, "throughput")
	}
	if v, ok := metrics["error_rate"]; ok && slo.ErrorRateMax > 0 && v > slo.ErrorRateMax {
		violations = append(violations, "error_rate")
	}
	return len(violations) == 0, violations
}

// Snapshot 返回当前分配快照（用于回滚，D11 §11.5）。
func (c *Controller) Snapshot() []Allocation {
	out := make([]Allocation, 0, len(c.alloc))
	for _, a := range c.alloc {
		out = append(out, a)
	}
	return out
}

// Restore 恢复分配快照（回滚资源调整）。
func (c *Controller) Restore(snapshot []Allocation) {
	c.alloc = make(map[string]Allocation, len(snapshot))
	for _, a := range snapshot {
		c.alloc[a.ProgramID] = a
	}
	c.version++
}

// ApplyAllocation 应用一次资源调整（受控执行，D11 §11.5）。
//
// 必须通过节点剩余容量校验，超容量拒绝（防止超分配）。
func (c *Controller) ApplyAllocation(programID string, cpu float64) error {
	p, ok := c.top.Programs[programID]
	if !ok {
		return fmt.Errorf("程序 %s 不存在", programID)
	}
	node := c.top.Nodes[p.NodeID]
	if node == nil {
		return fmt.Errorf("节点 %s 不存在", p.NodeID)
	}
	// 计算节点已分配 CPU（排除当前程序，便于原地调整）。
	var used float64
	for pid, a := range c.alloc {
		if pid != programID {
			if op, ok := c.top.Programs[pid]; ok && op.NodeID == p.NodeID {
				used += a.CPU
			}
		}
	}
	if cpu > node.CPUAllocatable-used {
		return fmt.Errorf("超出节点剩余容量：请求 %.1f > 剩余 %.1f", cpu, node.CPUAllocatable-used)
	}
	c.alloc[programID] = Allocation{ProgramID: programID, CPU: cpu}
	c.version++
	return nil
}
