package optimizer

// AgentRole 是 Agent 角色（D02 §5.2）。
type AgentRole string

const (
	RolePlanner    AgentRole = "planner"
	RoleAnalyst    AgentRole = "analyst"
	RoleHypothesis AgentRole = "hypothesis"
	RoleOptimizer  AgentRole = "optimizer"
	RoleExperiment AgentRole = "experiment"
	RoleEvaluator  AgentRole = "evaluator"
	RoleMeta       AgentRole = "meta_optimizer"
)

// Agent 是 Agent 抽象（D02 §5）。
//
// Agent 必须通过平台工具执行任务，不能直接访问数据库或 Worker 宿主机（plan.md P4-03）。
// MVP 说明：本阶段以规则化流程实现各角色职责，真实 LLM 推理在接入模型网关后启用；
// Agent 接口用于约束角色边界与权限，不引入自由 LLM 对话。
type Agent interface {
	Role() AgentRole
}

// TaskContext 是 Agent 之间传递的结构化上下文（D02 §6.3）。
//
// 各 Agent 依据 ID 从平台获取所需内容，避免上下文膨胀。
type TaskContext struct {
	TaskID          string                `json:"task_id"`
	Goal            *Goal                 `json:"goal"`
	Program         *ProgramInfo          `json:"program"`
	Baseline        map[string]float64    `json:"baseline"`
	Candidates      []*EvaluatedCandidate `json:"candidates"`
	BudgetRemaining int                   `json:"budget_remaining"`
}
