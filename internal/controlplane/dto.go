// Package controlplane 实现 Control Plane 的 Web API 层（对齐 ControlPlane §13 与 §6 工作台）。
//
// 它把 RSI Core（optimizer/adapter/benchmark）的能力包装成前端可消费的干净 DTO，
// 并负责任务状态机、Agent 事件流与 SSE 推送。LLM + Agent 自回归在后续接入后复用同一事件通道。
package controlplane

import (
	"rsi-platform/internal/optimizer"
)

// Constraint 是硬约束（D02 §3.2）。
type Constraint struct {
	Metric   string  `json:"metric"`
	Operator string  `json:"operator"`
	Value    float64 `json:"value"`
}

// Goal 是结构化的优化目标。
type Goal struct {
	GoalID         string       `json:"goal_id,omitempty"`
	Minimize       []string     `json:"minimize"`
	Constraints    []Constraint `json:"constraints"`
	MaxExperiments int          `json:"max_experiments"`
}

// Program 是前端展示的程序元数据。
type Program struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Language string   `json:"language"`
	Minimize []string `json:"minimize"`
	Status   string   `json:"status"`
	Adapter  string   `json:"adapter"`
}

// Parameter 是统一参数模型（D07 §3.1）。
type Parameter struct {
	Name    string      `json:"name"`
	Type    string      `json:"type"`
	Min     float64     `json:"min,omitempty"`
	Max     float64     `json:"max,omitempty"`
	Step    float64     `json:"step,omitempty"`
	Enum    []string    `json:"enum,omitempty"`
	Default interface{} `json:"default,omitempty"`
}

// FunctionInfo 是统一程序模型中的函数摘要（D03 §3.3.1）。
type FunctionInfo struct {
	Name          string   `json:"name"`
	QualifiedName string   `json:"qualified_name,omitempty"` // 新增：如 math::sum / A::sum / Main.sum
	Owner         string   `json:"owner,omitempty"`          // 新增：直接归属作用域，如 A / math / Main
	LineStart     int      `json:"line_start,omitempty"`
	LineEnd       int      `json:"line_end,omitempty"`
	Calls         []string `json:"calls,omitempty"`
}

// DomainCapability 是领域能力摘要（D03 §3.5 Component Adapter）。
type DomainCapability struct {
	Name        string `json:"name"`        // 操作名，如 collect_compaction_metrics
	Label       string `json:"label"`       // 中文标签
	Description string `json:"description"` // 描述
	Available   bool   `json:"available"`   // 当前 Adapter 是否实现该领域能力
}

// DiscoveryReport 是程序自动发现报告（ControlPlane §4.4）。
type DiscoveryReport struct {
	ProgramID          string             `json:"program_id"`
	Language           string             `json:"language"`
	Module             string             `json:"module"`
	ParseEngine        string             `json:"parse_engine,omitempty"` // 新增：ast | regex
	GoVersion          string             `json:"go_version,omitempty"`
	Parameters         []Parameter        `json:"parameters"`
	Capabilities       []string           `json:"capabilities"`
	Limitations        []string           `json:"limitations"`
	Functions          []FunctionInfo     `json:"functions,omitempty"`
	Dependencies       []string           `json:"dependencies,omitempty"`
	LanguageAdapter    string             `json:"language_adapter,omitempty"`
	DomainAdapter      string             `json:"domain_adapter,omitempty"`
	DomainCapabilities []DomainCapability `json:"domain_capabilities,omitempty"`
}

// Candidate 是优化候选（D02 §8.3 + 评价）。
type Candidate struct {
	CandidateID    string                 `json:"candidate_id"`
	ParentID       string                 `json:"parent_id"`
	Config         map[string]interface{} `json:"config"`
	Classification string                 `json:"classification"`
	Metrics        map[string]float64     `json:"metrics"`
	Correctness    bool                   `json:"correctness"`
}

// MetricStats 是单指标统计量。
type MetricStats struct {
	Mean   float64 `json:"mean"`
	Median float64 `json:"median"`
	StdDev float64 `json:"stddev"`
}

// Experiment 是候选的一次实验执行。
type Experiment struct {
	ExperimentID string                 `json:"experiment_id"`
	CandidateID  string                 `json:"candidate_id"`
	Status       string                 `json:"status"`
	Rounds       int                    `json:"rounds"`
	Metrics      map[string]MetricStats `json:"metrics"`
	Correctness  bool                   `json:"correctness"`
}

// Report 是优化报告。
type Report struct {
	Goal                Goal               `json:"goal"`
	Baseline            map[string]float64 `json:"baseline"`
	Candidates          []Candidate        `json:"candidates"`
	ParetoFront         []Candidate        `json:"pareto_front"`
	Improvement         map[string]float64 `json:"improvement"`
	ClassificationCount map[string]int     `json:"classification_count"`
}

// AgentEvent 是推送到前端的实时事件。
//
// Round 是事件所属的自回归轮次：0 表示「不属于任何轮次」（DISCOVERING / BASELINING /
// ANALYZING / 源码优化等阶段），1..N 表示第 N 轮迭代产生的事件，供前端按轮次分组、
// 画出「每轮指标演进」的时间轴。
type AgentEvent struct {
	Seq     int    `json:"seq"`
	Round   int    `json:"round,omitempty"`
	Role    string `json:"role"`
	Type    string `json:"type"`
	Stage   string `json:"stage,omitempty"`
	Message string `json:"message"`
	At      string `json:"at"`
}

// Task 是优化任务的完整状态。
type Task struct {
	TaskID      string             `json:"task_id"`
	ProgramID   string             `json:"program_id"`
	ProgramName string             `json:"program_name"`
	Status      string             `json:"status"`
	Goal        Goal               `json:"goal"`
	Baseline    map[string]float64 `json:"baseline,omitempty"`
	StartedAt   string             `json:"started_at"`
	FinishedAt  string             `json:"finished_at,omitempty"`
	Error       string             `json:"error,omitempty"`
	Hypothesis  string             `json:"hypothesis,omitempty"`
	Report      *Report            `json:"report,omitempty"`
	Candidates  []Candidate        `json:"candidates,omitempty"`
	Experiments []Experiment       `json:"experiments,omitempty"`
	Events      []AgentEvent       `json:"events,omitempty"`
}

// CreateTaskRequest 是创建任务的请求体。
type CreateTaskRequest struct {
	ProgramID      string `json:"program_id"`
	Goal           Goal   `json:"goal"`
	SearchStrategy string `json:"search_strategy"` // grid / random
	Rounds         int    `json:"rounds"`
}

// goalFromOptimizer 将 optimizer.Goal 转换为 DTO。
func goalFromOptimizer(g *optimizer.Goal) Goal {
	goal := Goal{
		GoalID:         g.ID,
		Minimize:       g.Minimize,
		MaxExperiments: g.MaxExperiments,
		Constraints:    make([]Constraint, 0, len(g.Constraints)),
	}
	for _, c := range g.Constraints {
		goal.Constraints = append(goal.Constraints, Constraint{Metric: c.Metric, Operator: c.Operator, Value: c.Value})
	}
	return goal
}

// goalToOptimizer 将 DTO 转换为 optimizer.Goal。
func goalToOptimizer(g Goal) *optimizer.Goal {
	goal := &optimizer.Goal{
		ID:             g.GoalID,
		Minimize:       g.Minimize,
		MaxExperiments: g.MaxExperiments,
		Constraints:    make([]optimizer.Constraint, 0, len(g.Constraints)),
	}
	for _, c := range g.Constraints {
		goal.Constraints = append(goal.Constraints, optimizer.Constraint{Metric: c.Metric, Operator: c.Operator, Value: c.Value})
	}
	return goal
}

// candidateFromOptimizer 将 optimizer.EvaluatedCandidate 转换为 DTO。
func candidateFromOptimizer(ec *optimizer.EvaluatedCandidate) Candidate {
	c := Candidate{
		CandidateID:    ec.Candidate.ID,
		ParentID:       ec.Candidate.ParentID,
		Config:         ec.Candidate.Config,
		Classification: ec.Evaluation.Classification,
		Metrics:        ec.Evaluation.Metrics,
		Correctness:    ec.Evaluation.Correctness,
	}
	if c.Config == nil {
		c.Config = map[string]interface{}{}
	}
	return c
}

// reportFromOptimizer 将 optimizer.Report 转换为 DTO。
func reportFromOptimizer(r *optimizer.Report) *Report {
	if r == nil {
		return nil
	}
	out := &Report{
		Goal:                goalFromOptimizer(r.Goal),
		Baseline:            r.Baseline,
		Improvement:         r.Improvement,
		ClassificationCount: r.ClassificationCount,
		Candidates:          make([]Candidate, 0, len(r.Candidates)),
		ParetoFront:         make([]Candidate, 0, len(r.ParetoFront)),
	}
	for _, ec := range r.Candidates {
		out.Candidates = append(out.Candidates, candidateFromOptimizer(ec))
	}
	for _, ec := range r.ParetoFront {
		out.ParetoFront = append(out.ParetoFront, candidateFromOptimizer(ec))
	}
	return out
}
