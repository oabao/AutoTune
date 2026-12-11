package optimizer

// CandidateVisibility identifies a discarded proposal within a task's model output.
// Each record accounts for one original input position, including repeated empty configs.
type CandidateVisibility struct {
	CandidateID string `json:"candidate_id"`
	Stage       string `json:"stage"`
	Count       int    `json:"count"`
}

// Event 是优化过程中的结构化进度事件，供 Control Plane 实时推送到前端。
// 角色与类型对齐 D02 §5.2 的 Agent 角色与前端 Agent 事件流，Stage 对齐 ControlPlane §6.2 任务状态机。
// Round 是事件所属的自回归轮次（0 = 不属于任何轮次，如发现/基线/首次分析阶段）。
type Event struct {
	Role    string `json:"role"`            // planner / analyst / hypothesis / optimizer / experiment / evaluator
	Type    string `json:"type"`            // status / finding / hypothesis / candidate / experiment / evaluation
	Stage   string `json:"stage,omitempty"` // DISCOVERING / BASELINING / OPTIMIZING / EXPERIMENTING / EVALUATING
	Round   int    `json:"round,omitempty"` // 0 = 非轮次阶段；1..N = 第 N 轮迭代
	Message string `json:"message"`         // 人类可读描述

	Visibility *CandidateVisibility `json:"candidate_visibility,omitempty"`
}

// Observer 是可选的事件观察者。注入后引擎在关键节点回调，用于 UI 实时反馈。
type Observer func(Event)
