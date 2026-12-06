// Package controlplane 实现 Control Plane 的 Web API 层（对齐 ControlPlane §13 与 §6 工作台）。
//
// 它把 RSI Core（optimizer/adapter/benchmark）的能力包装成前端可消费的干净 DTO，
// 并负责任务状态机、Agent 事件流与 SSE 推送。LLM + Agent 自回归在后续接入后复用同一事件通道。
package controlplane

import (
	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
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
//
// 前 6 个字段是历史契约（前端列表/任务页已依赖），不得改名或删除；
// 其余为「程序注册」能力新增的字段（omitempty，内置 demo 不配置时为缺省）。
type Program struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Language string   `json:"language"`
	Minimize []string `json:"minimize"`
	Status   string   `json:"status"`
	Adapter  string   `json:"adapter"`

	// AdapterID 是解析该程序使用的 Adapter ID（内置 demo 为空，展示用 Adapter 字段）。
	AdapterID string `json:"adapter_id,omitempty"`
	// Workers / WarmupSeconds 是程序声明的并行度与预热时长。
	Workers       int `json:"workers,omitempty"`
	WarmupSeconds int `json:"warmup_seconds,omitempty"`
	// ProgramType / SourceType 是资源链与组合所需的分类（service/cli/distributed、binary/docker/source）。
	ProgramType string `json:"program_type,omitempty"`
	SourceType  string `json:"source_type,omitempty"`
	// DomainAdapter 是可选的领域适配器 ID。
	DomainAdapter string `json:"domain_adapter,omitempty"`
	// ContextConfig 是程序上下文默认配置（已解析 $demoBin / $workDir 模板）。
	ContextConfig map[string]interface{} `json:"context_config,omitempty"`
	// Environments 是编译/运行/压测客户端三类环境（nil = 全部本机执行）。
	Environments *adapter.ProgramEnvironments `json:"environments,omitempty"`
	// BuildSpec 是构建/测试/验证契约（用户声明）。
	BuildSpec *adapter.BuildSpec `json:"build_spec,omitempty"`
	// LoadMatrix 是负载矩阵配置（nil = 未配置，走单场景 Benchmark 历史路径）。
	LoadMatrix *benchmark.LoadMatrix `json:"load_matrix,omitempty"`
	// LoadDimensions 是 Adapter Manifest 声明的负载维度（null/省略 = 该 Adapter 不支持矩阵）。
	LoadDimensions []adapter.LoadDimension `json:"load_dimensions,omitempty"`
	// Builtin 标记内置程序（内置程序不可删除）。
	Builtin bool `json:"builtin"`
	// CreatedAt / UpdatedAt 是注册/更新时间（RFC3339）。
	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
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
	// Reason 是分类的可读原因，来自评价落库的 correctness_result.reason。
	// 前端据此把「候选无效」展开成「为什么无效」，不必再去后台翻日志。
	//
	// 非 VALID 时是失败原因；VALID 时若非空，则是统计判定的补充说明
	// （仓库侧 correctness_result.reason_kind=statistical_note，见 DEC-013）。
	Reason string `json:"reason,omitempty"`

	// Qualifications 是这份候选数据**不具备/受限评价资格**的记录（P1-3 T02）。
	//
	// 为什么必须有：`optimizer.EvaluatedCandidate.Qualifications` 早就存在，
	// 但它只出现在原始 optimizer.Report 里，控制面逐字段拷贝时漏了这一项 ——
	// 于是 API/前端看不到任何一个资格限定（P0-2 只修了「产生与消费」，
	// 没修「可见性」）。用户会看到「候选被排除在前沿外」却没有任何理由。
	//
	// 与 Classification 正交：分类回答「候选本身好不好」，这里回答
	// 「这份数据能不能用来下结论」。分类不改，资格照样记录。
	Qualifications []CandidateQualification `json:"qualifications,omitempty"`
}

// CandidateQualification 是资格限定的对外形状。
//
// 为什么不直接暴露 optimizer.Qualification：DTO 是对外契约（API/前端），
// 让它指向内部类型意味着 optimizer 里加一个字段就静默改了 API 形状。
type CandidateQualification struct {
	// Code 是稳定机器码（如 DEPENDENCY_PARTIALLY_UNPROBED）。
	Code string `json:"code"`
	// Reason 是给人看的中文说明。
	Reason string `json:"reason,omitempty"`
	// Disqualifying 说明这条限定是否**剥夺**评价资格。
	//
	// 必须由服务端算好：前端若自己维护码表，新增码时会漂移成
	// 「提示」与「排除」不分 —— 而这两者的用户可见后果完全不同
	// （一个仍进 Pareto，一个不进）。
	Disqualifying bool `json:"disqualifying"`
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

	// PracticalEffects 是本次判定**实际生效**的指标门槛表（指标名 → 比例，含平台缺省）。
	//
	// 与 Goal 里的字段不是一回事：Goal 是**用户提交**的目标（用户端未开放阈值声明，
	// 所以那里永远没有这个键），这里是平台**实际用的**门槛（Adapter 声明 + 回落缺省）。
	// 放在报告层而不是 Goal 层，是因为它必须能被前端展示与事后复核 ——
	// 「这批候选按什么门槛判的」是结论的一部分，不该只存在于服务端日志里。
	PracticalEffects map[string]float64 `json:"practical_effects,omitempty"`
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

	// SearchStrategy / Rounds 是任务的运行参数（grid / random / auto；优化迭代轮数）。
	// 对外可见 + 落库，原因：重跑（Rerun）与续跑（ResumeTask）都要按原样复用它们，
	// 用户也需要能核对「这次任务到底是按什么策略跑的」。
	SearchStrategy string `json:"search_strategy,omitempty"`
	Rounds         int    `json:"rounds,omitempty"`
	// GenerationLimits 是本任务的产出量配置（每轮候选数 / 假设数区间），语义同
	// CreateTaskRequest.GenerationLimits。回填自 DB，供页面展示与重跑复用。
	GenerationLimits *optimizer.GenerationLimits `json:"generation_limits,omitempty"`
	Report           *Report                     `json:"report,omitempty"`
	Candidates       []Candidate                 `json:"candidates,omitempty"`
	Experiments      []Experiment                `json:"experiments,omitempty"`
	Events           []AgentEvent                `json:"events,omitempty"`

	// ResumedFromRound / EvalsRestored 仅在「从检查点续跑」的任务上有值：
	// 该任务从第 ResumedFromRound 轮之后继续，恢复了 EvalsRestored 个候选结果。
	ResumedFromRound int `json:"resumed_from_round,omitempty"`
	EvalsRestored    int `json:"evals_restored,omitempty"`
}

// CreateTaskRequest 是创建任务的请求体。
type CreateTaskRequest struct {
	ProgramID      string `json:"program_id"`
	Goal           Goal   `json:"goal"`
	SearchStrategy string `json:"search_strategy"` // grid / random / auto（空 = auto）
	Rounds         int    `json:"rounds"`
	// GenerationLimits 是本任务的产出量配置（每轮至少/至多几个候选、至少/至多几条假设）。
	//
	// 用值类型而不是指针：零值天然表示「没配置 → 用默认值」（见
	// optimizer.NormalizeGenerationLimits），调用方不需要区分「没传」和「传了全 0」。
	// 归一化与校验在 Runner.Create 里做一次，执行侧只看到合法值。
	GenerationLimits optimizer.GenerationLimits `json:"generation_limits"`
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
	// 资格逐条拷贝（含「是否剥夺」的服务端判定）。
	//
	// 这里漏拷贝过一次（P0-2 的残留缺口）：用户能看到候选被挡在前沿外，
	// 却看不到理由。逐字段拷贝的转换函数每加一个字段都要问一遍
	// 「不拷会不会让人看不懂报告」。
	if len(ec.Qualifications) > 0 {
		c.Qualifications = make([]CandidateQualification, 0, len(ec.Qualifications))
		for _, q := range ec.Qualifications {
			c.Qualifications = append(c.Qualifications, CandidateQualification{
				Code:          q.Code,
				Reason:        q.Reason,
				Disqualifying: optimizer.IsDisqualifying(q.Code),
			})
		}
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
		PracticalEffects:    r.PracticalEffects,
	}
	for _, ec := range r.Candidates {
		out.Candidates = append(out.Candidates, candidateFromOptimizer(ec))
	}
	for _, ec := range r.ParetoFront {
		out.ParetoFront = append(out.ParetoFront, candidateFromOptimizer(ec))
	}
	return out
}
