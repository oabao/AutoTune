// Package optimizer 实现 RSI Core 与 Optimization Engine（D02、D07）。
//
// 负责优化目标管理、程序分析、搜索空间、搜索算法、候选管理、独立评价与编排闭环。
package optimizer

import "fmt"

// Constraint 是硬约束（D02 §3.2 constraints）。
type Constraint struct {
	Metric   string  `json:"metric"`
	Operator string  `json:"operator"` // >= <= > < ==
	Value    float64 `json:"value"`
}

// Goal 是结构化的优化目标（D02 §3.2）。
type Goal struct {
	ID             string       `json:"goal_id"`
	Minimize       []string     `json:"minimize"`
	Constraints    []Constraint `json:"constraints"`
	MaxExperiments int          `json:"max_experiments"`
}

// validOperators 是合法的约束操作符（D07 §3.4 受限表达式，禁止任意表达式）。
var validOperators = map[string]bool{
	">=": true, "<=": true, ">": true, "<": true, "==": true,
}

// Validate 校验 Goal 完整性（D02 §3.4：所有 Agent 与 Evaluator 必须遵循该契约）。
func (g *Goal) Validate() error {
	if len(g.Minimize) == 0 {
		return fmt.Errorf("minimize 目标不能为空")
	}
	for _, c := range g.Constraints {
		if c.Metric == "" {
			return fmt.Errorf("约束 metric 不能为空")
		}
		if !validOperators[c.Operator] {
			return fmt.Errorf("非法约束操作符 %q", c.Operator)
		}
	}
	if g.MaxExperiments <= 0 {
		return fmt.Errorf("实验预算必须大于 0")
	}
	return nil
}

// Check 判断给定指标值是否满足该约束。
func (c *Constraint) Check(value float64) bool {
	switch c.Operator {
	case ">=":
		return value >= c.Value
	case "<=":
		return value <= c.Value
	case ">":
		return value > c.Value
	case "<":
		return value < c.Value
	case "==":
		return value == c.Value
	default:
		return false
	}
}
