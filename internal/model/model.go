// Package model 定义 RSI 平台核心数据模型（对应 docs《核心数据模型》3~7 节）。
//
// 14 个核心实体，统一使用带前缀的全局唯一 ID（文档 2.2 节），
// 关键关系字段保持结构化（外键列），扩展字段用 JSONB（map）。
package model

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

func newID(prefix string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func now() time.Time {
	return time.Now().UTC()
}

// Organization 组织/租户（文档 3.2）。
type Organization struct {
	ID          string    `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	Description string    `gorm:"type:text" json:"description"`
	Status      string    `gorm:"size:32;not null;default:ACTIVE" json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Version     int64     `gorm:"not null;default:1" json:"version"`
}

func NewOrganization(name string) *Organization {
	n := now()
	return &Organization{ID: newID("org_"), Name: name, Status: "ACTIVE",
		CreatedAt: n, UpdatedAt: n, Version: 1}
}

// Project 项目（文档 3.3）。
type Project struct {
	ID             string                 `gorm:"primaryKey" json:"id"`
	OrganizationID string                 `gorm:"index;not null" json:"organization_id"`
	Name           string                 `gorm:"size:128;not null" json:"name"`
	Description    string                 `gorm:"type:text" json:"description"`
	OwnerID        string                 `json:"owner_id"`
	Status         string                 `gorm:"size:32;not null;default:ACTIVE" json:"status"`
	Settings       map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"settings"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`
	Version        int64                  `gorm:"not null;default:1" json:"version"`
}

func NewProject(orgID, name string) *Project {
	n := now()
	return &Project{ID: newID("prj_"), OrganizationID: orgID, Name: name,
		Status: "ACTIVE", Settings: map[string]interface{}{},
		CreatedAt: n, UpdatedAt: n, Version: 1}
}

// Program 目标程序（文档 3.4）。
type Program struct {
	// RegistryKey maps the workbench execution identity to this program row.
	RegistryKey     string                 `json:"-" gorm:"index"`
	ID              string                 `gorm:"primaryKey" json:"id"`
	OrganizationID  string                 `gorm:"index;not null" json:"organization_id"`
	ProjectID       string                 `gorm:"index;not null" json:"project_id"`
	Name            string                 `gorm:"size:128;not null" json:"name"`
	Description     string                 `gorm:"type:text" json:"description"`
	ProgramType     string                 `gorm:"size:64;not null" json:"program_type"`
	SourceType      string                 `gorm:"size:32;not null" json:"source_type"`
	SourceConfig    map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"source_config"`
	AdapterManifest map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"adapter_manifest"`
	// BuildSpec 是构建/测试/验证/部署契约（D03 §3.3 + D06 §4.6），含多检查项正确性契约。
	BuildSpec map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"build_spec"`
	Status    string                 `gorm:"size:32;not null;default:DISCOVERING" json:"status"`
	CreatedAt time.Time              `json:"created_at"`
	UpdatedAt time.Time              `json:"updated_at"`
	Version   int64                  `gorm:"not null;default:1" json:"version"`
}

func NewProgram(orgID, prjID, name, programType, sourceType string) *Program {
	n := now()
	return &Program{ID: newID("prg_"), OrganizationID: orgID, ProjectID: prjID,
		Name: name, ProgramType: programType, SourceType: sourceType,
		Status: "DISCOVERING", SourceConfig: map[string]interface{}{},
		AdapterManifest: map[string]interface{}{},
		CreatedAt:       n, UpdatedAt: n, Version: 1}
}

// ProgramVersion 程序版本（文档 3.5）。
type ProgramVersion struct {
	ID                     string                 `gorm:"primaryKey" json:"id"`
	ProgramID              string                 `gorm:"index;not null" json:"program_id"`
	VersionName            string                 `gorm:"size:128" json:"version_name"`
	SourceRevision         string                 `gorm:"size:256" json:"source_revision"`
	SourceHash             string                 `gorm:"size:128" json:"source_hash"`
	BuildConfig            map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"build_config"`
	RuntimeConfig          map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"runtime_config"`
	EnvironmentFingerprint map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"environment_fingerprint"`
	AdapterVersion         string                 `gorm:"size:64" json:"adapter_version"`
	CreatedAt              time.Time              `json:"created_at"`
}

func NewProgramVersion(programID string) *ProgramVersion {
	return &ProgramVersion{ID: newID("pvr_"), ProgramID: programID,
		BuildConfig: map[string]interface{}{}, RuntimeConfig: map[string]interface{}{},
		EnvironmentFingerprint: map[string]interface{}{}, CreatedAt: now()}
}

// Workload 工作负载/测试集（文档 3.6）。
type Workload struct {
	Object         ObjectRef              `gorm:"embedded;embeddedPrefix:object_" json:"object"`
	ID             string                 `gorm:"primaryKey" json:"id"`
	ProgramID      string                 `gorm:"index;not null" json:"program_id"`
	Name           string                 `gorm:"size:128;not null" json:"name"`
	WorkloadType   string                 `gorm:"size:64;not null" json:"workload_type"`
	DatasetHash    string                 `gorm:"size:128" json:"dataset_hash"`
	WorkloadConfig map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"workload_config"`
	Reproducible   bool                   `json:"reproducible"`
	CreatedAt      time.Time              `json:"created_at"`
}

func NewWorkload(programID, name, workloadType string, config map[string]interface{}) *Workload {
	if config == nil {
		config = map[string]interface{}{}
	}
	return &Workload{ID: newID("wl_"), Object: ProgramObject(programID), ProgramID: programID, Name: name,
		WorkloadType: workloadType, WorkloadConfig: config, CreatedAt: now()}
}

// CorrectnessContract 正确性契约（文档 3.7）。
type CorrectnessContract struct {
	ID              string                 `gorm:"primaryKey" json:"id"`
	ProgramID       string                 `gorm:"index;not null" json:"program_id"`
	Name            string                 `gorm:"size:128;not null" json:"name"`
	ContractVersion string                 `gorm:"size:64;not null" json:"contract_version"`
	ContractSchema  map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"contract_schema"`
	Mandatory       bool                   `json:"mandatory"`
	CreatedAt       time.Time              `json:"created_at"`
}

func NewContract(programID, name, version string, schema map[string]interface{}) *CorrectnessContract {
	if schema == nil {
		schema = map[string]interface{}{}
	}
	return &CorrectnessContract{ID: newID("cc_"), ProgramID: programID, Name: name,
		ContractVersion: version, ContractSchema: schema, Mandatory: true, CreatedAt: now()}
}

// OptimizationGoal 优化目标（文档 4.1）。
type OptimizationGoal struct {
	Object            ObjectRef              `gorm:"embedded;embeddedPrefix:object_" json:"object"`
	ID                string                 `gorm:"primaryKey" json:"id"`
	ProgramID         string                 `gorm:"index;not null" json:"program_id"`
	GoalName          string                 `gorm:"size:128;not null" json:"goal_name"`
	ObjectiveSchema   map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"objective_schema"`
	ConstraintSchema  map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"constraint_schema"`
	OptimizationScope map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"optimization_scope"`
	SearchBudget      map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"search_budget"`
	ApprovalPolicy    map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"approval_policy"`
	CreatedAt         time.Time              `json:"created_at"`
}

func NewGoal(programID, name string, objective, constraint, scope, budget map[string]interface{}) *OptimizationGoal {
	if objective == nil {
		objective = map[string]interface{}{}
	}
	if constraint == nil {
		constraint = map[string]interface{}{}
	}
	if scope == nil {
		scope = map[string]interface{}{}
	}
	if budget == nil {
		budget = map[string]interface{}{}
	}
	return &OptimizationGoal{ID: newID("goal_"), Object: ProgramObject(programID), ProgramID: programID, GoalName: name,
		ObjectiveSchema: objective, ConstraintSchema: constraint,
		OptimizationScope: scope, SearchBudget: budget,
		ApprovalPolicy: map[string]interface{}{}, CreatedAt: now()}
}

// OptimizationTask 优化任务（文档 4.2）。
type OptimizationTask struct {
	FrozenVerification    []byte    `gorm:"type:jsonb" json:"-"`
	Object                ObjectRef `gorm:"embedded;embeddedPrefix:object_" json:"object"`
	ID                    string    `gorm:"primaryKey" json:"id"`
	OrganizationID        string    `gorm:"index;not null" json:"organization_id"`
	ProjectID             string    `gorm:"index;not null" json:"project_id"`
	ProgramID             string    `gorm:"index;not null" json:"program_id"`
	ProgramVersionID      string    `gorm:"not null" json:"program_version_id"`
	GoalID                string    `gorm:"not null" json:"goal_id"`
	WorkloadID            string    `gorm:"not null" json:"workload_id"`
	CorrectnessContractID string    `gorm:"not null" json:"correctness_contract_id"`
	TaskName              string    `gorm:"size:128;not null" json:"task_name"`
	Status                string    `gorm:"size:32;not null;default:CREATED" json:"status"`
	ExecutionMode         string    `gorm:"size:32;not null" json:"execution_mode"`
	StrategyVersionID     string    `json:"strategy_version_id"`
	// SearchStrategy / Rounds 是任务的**运行参数**（用户创建任务时选的搜索策略与迭代轮数）。
	//
	// 为什么必须落库：两者此前都只活在内存态里，「一键重跑」（Runner.Rerun）从任务行重建
	// CreateTaskRequest 时拿不到它们，于是重跑静默用默认 grid + 3 轮 —— 用户在两次任务上
	// 看到不同结果，却没有任何字段能解释这份差异。属于「操作看起来成功、语义已经丢了」。
	//
	// 取值：search_strategy ∈ {grid, random, auto}（见 optimizer.NormalizeSearchStrategy）；
	// rounds 是优化迭代轮数（不是压测采样轮数）。新增列由 store.Migrate 的 AutoMigrate 补齐。
	SearchStrategy string `gorm:"size:16;not null;default:auto" json:"search_strategy"`
	Rounds         int    `gorm:"not null;default:0" json:"rounds"`
	// CandidatesPerRoundMin/Max、HypothesesMin/Max 是「模型每轮最少/最多产出多少」的配置
	// （见 optimizer.GenerationLimits）。它们与上面两个字段同属「任务运行参数」，一起落库
	// 的理由也相同：重跑/续跑必须复现同一个配置，否则「同一个实验」只是一句空话。
	//
	// 0 表示「未配置 → 用默认值」（老任务行迁移后即为 0）。归一化只在入口
	// （controlplane.Runner.Create）做一次，执行侧一律用归一化后的值，避免各处各自解释 0。
	CandidatesPerRoundMin int                    `gorm:"not null;default:0" json:"candidates_per_round_min"`
	CandidatesPerRoundMax int                    `gorm:"not null;default:0" json:"candidates_per_round_max"`
	HypothesesMin         int                    `gorm:"not null;default:0" json:"hypotheses_min"`
	HypothesesMax         int                    `gorm:"not null;default:0" json:"hypotheses_max"`
	SearchBudget          map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"search_budget"`
	// SkipRecords 是本次任务「测量前跳过」的逐候选记录（N45）。
	//
	// # 为什么是任务级列而不是候选级
	//
	// 被跳过的候选**没有候选行**（它连测量都没进，没有评价、没有指标），
	// 挂到 candidates 表上等于为一个「不存在的结果」造一行。跳过是任务级的会计信息：
	// 「预算 8，5 个有结论，3 个没测（2 个需对账 + 1 个可重试）」。
	//
	// # 为什么可空（nil 有意义）
	//
	//	nil  = 该行写于本列引入之前 ⇒ **未记录**（"不知道"）
	//	[]   = 记录过、确实没有跳过（"核对过，无问题"）
	//
	// 两者结论相反，所以列必须可空，且消费方必须以
	// `controlplane.Report.SkipsStatus` 为准（多数语言把 JSON null 与 [] 都读成空数组）。
	// 新增列由 store.Migrate 的 AutoMigrate 补齐。
	SkipRecords     []SkipRecordRecord     `gorm:"type:jsonb;serializer:json" json:"skip_records"`
	BudgetConsumed  map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"budget_consumed"`
	BaselineMetrics map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"baseline_metrics"`
	Hypothesis      string                 `gorm:"type:text" json:"hypothesis"`
	Improvement     map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"improvement"`
	// LastError 记录任务失败/中断原因（如「服务重启中断，需要手动重跑」），供页面与运维排查。
	LastError   string     `gorm:"type:text" json:"last_error"`
	StartedAt   *time.Time `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	Version     int64      `gorm:"not null;default:1" json:"version"`
}

// TerminalTaskStatuses 是优化任务的终态集合。
//
// 非终态（CREATED/DISCOVERING/BASELINING/.../EVALUATING 等）表示任务「应该在跑」，
// 进程重启后这些任务不可能继续（执行器在进程内），必须被标记为 INTERRUPTED。
var TerminalTaskStatuses = []string{"COMPLETED", "FAILED", "CANCELLED", "INTERRUPTED"}

// IsTerminalTaskStatus 判断任务状态是否终态。
func IsTerminalTaskStatus(status string) bool {
	for _, s := range TerminalTaskStatuses {
		if s == status {
			return true
		}
	}
	return false
}

func NewTask(orgID, prjID, prgID, pvrID, goalID, wlID, ccID, name string) *OptimizationTask {
	n := now()
	return &OptimizationTask{ID: newID("task_"), OrganizationID: orgID, ProjectID: prjID,
		Object: ProgramObject(prgID), ProgramID: prgID, ProgramVersionID: pvrID, GoalID: goalID, WorkloadID: wlID,
		CorrectnessContractID: ccID, TaskName: name, Status: "CREATED",
		ExecutionMode: "EXPERIMENT", SearchBudget: map[string]interface{}{},
		BudgetConsumed: map[string]interface{}{}, CreatedAt: n, UpdatedAt: n, Version: 1}
}

// Candidate 优化候选（文档 4.4）。
type Candidate struct {
	ID                string                 `gorm:"primaryKey" json:"id"`
	TaskID            string                 `gorm:"index;not null" json:"task_id"`
	HypothesisID      string                 `json:"hypothesis_id"`
	ParentCandidateID string                 `gorm:"index" json:"parent_candidate_id"`
	CandidateType     string                 `gorm:"size:32;not null" json:"candidate_type"`
	CandidateName     string                 `gorm:"size:128" json:"candidate_name"`
	SourceRevision    string                 `gorm:"size:256" json:"source_revision"`
	SourcePatchHash   string                 `gorm:"size:128" json:"source_patch_hash"`
	Configuration     map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"configuration"`
	DependencyChanges map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"dependency_changes"`
	BuildChanges      map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"build_changes"`
	StrategyVersionID string                 `json:"strategy_version_id"`
	Status            string                 `gorm:"size:32;not null;default:GENERATED" json:"status"`
	CreatedAt         time.Time              `json:"created_at"`
	Version           int64                  `gorm:"not null;default:1" json:"version"`
}

func NewCandidate(taskID, candidateType string, config map[string]interface{}) *Candidate {
	if config == nil {
		config = map[string]interface{}{}
	}
	return &Candidate{ID: newID("cnd_"), TaskID: taskID, CandidateType: candidateType,
		Configuration: config, DependencyChanges: map[string]interface{}{},
		BuildChanges: map[string]interface{}{}, Status: "GENERATED", CreatedAt: now(), Version: 1}
}

// Experiment 实验实例（文档 5.1）。
type Experiment struct {
	ID                     string                 `gorm:"primaryKey" json:"id"`
	TaskID                 string                 `gorm:"index;not null" json:"task_id"`
	CandidateID            string                 `gorm:"index;not null" json:"candidate_id"`
	Status                 string                 `gorm:"size:32;not null;default:CREATED" json:"status"`
	WorkerPool             string                 `gorm:"size:128" json:"worker_pool"`
	EnvironmentFingerprint map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"environment_fingerprint"`
	BenchmarkConfig        map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"benchmark_config"`
	ExecutionSummary       map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"execution_summary"`
	StartedAt              *time.Time             `json:"started_at"`
	CompletedAt            *time.Time             `json:"completed_at"`
	CreatedAt              time.Time              `json:"created_at"`
}

func NewExperiment(taskID, candidateID string, env, benchmark map[string]interface{}) *Experiment {
	if env == nil {
		env = map[string]interface{}{}
	}
	if benchmark == nil {
		benchmark = map[string]interface{}{}
	}
	return &Experiment{ID: newID("exp_"), TaskID: taskID, CandidateID: candidateID,
		Status: "CREATED", EnvironmentFingerprint: env, BenchmarkConfig: benchmark,
		ExecutionSummary: map[string]interface{}{}, CreatedAt: now()}
}

// ExperimentAttempt 实验尝试（文档 5.2，区分基础设施失败与程序失败）。
type ExperimentAttempt struct {
	ID            string     `gorm:"primaryKey" json:"id"`
	ExperimentID  string     `gorm:"index;not null" json:"experiment_id"`
	AttemptNumber int        `gorm:"not null" json:"attempt_number"`
	WorkerID      string     `gorm:"size:128" json:"worker_id"`
	Status        string     `gorm:"size:32;not null" json:"status"`
	FailureType   string     `gorm:"size:64" json:"failure_type"`
	FailureReason string     `gorm:"type:text" json:"failure_reason"`
	StartedAt     *time.Time `json:"started_at"`
	CompletedAt   *time.Time `json:"completed_at"`
	CreatedAt     time.Time  `json:"created_at"`
}

func NewExperimentAttempt(experimentID string, attemptNumber int) *ExperimentAttempt {
	return &ExperimentAttempt{ID: newID("att_"), ExperimentID: experimentID,
		AttemptNumber: attemptNumber, Status: "CREATED", CreatedAt: now()}
}

// Evaluation 评价结果（文档 5.3）。
type Evaluation struct {
	ID                   string                 `gorm:"primaryKey" json:"id"`
	TaskID               string                 `gorm:"index;not null" json:"task_id"`
	CandidateID          string                 `gorm:"index;not null" json:"candidate_id"`
	BaselineEvaluationID string                 `json:"baseline_evaluation_id"`
	EvaluationStatus     string                 `gorm:"size:32;not null" json:"evaluation_status"`
	CorrectnessResult    map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"correctness_result"`
	ConstraintResult     map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"constraint_result"`
	PerformanceResult    map[string]interface{} `gorm:"type:jsonb;serializer:json;not null" json:"performance_result"`
	StatisticalResult    map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"statistical_result"`
	ParetoStatus         string                 `gorm:"size:32" json:"pareto_status"`
	DecisionReason       string                 `gorm:"type:text" json:"decision_reason"`
	// Qualifications 是这次评价的**资格限定**（T05）。
	//
	// # 为什么放 Evaluation 而不是 Candidate
	//
	// 资格是**评价期**产物（`EvaluatedCandidate.Qualifications` 与 `Evaluation` 同生）。
	// 放进 `Candidate`（upsert 的稳定行）时，「同一候选被评价两次」的资格无处安放 ——
	// 第二次评价会覆盖第一次，而两次的环境结论可能不同。
	//
	// # 为什么是可空列（nil 有意义）
	//
	//	nil   = 该行写于 T05 之前，**资格未记录** ⇒ 消费方必须表达为「不知道」
	//	[]    = 记录过，且**确实没有资格问题**
	//
	// 这两种情况结论相反，所以列必须可空，且**契约层用它区分时必须以
	// `controlplane.Candidate.QualificationsStatus` 为准**（多数语言把 JSON
	// `null` 与 `[]` 都读成空数组）。存两套表示一定会漂移。
	//
	// # 为什么不用 JSONB 复用（塞 StatisticalResult 之类）
	//
	// 语义重载。资格既不是统计量也不是正确性结论 —— 本轮已经为「一个字段表示两件事」
	// 付过两次代价（`Healthy=false` 曾同时表示"不健康"与"没探"；`Error` 曾只能表示
	// "基础设施失败"）。
	Qualifications []QualificationRecord `gorm:"type:jsonb;serializer:json" json:"qualifications"`
	CreatedAt      time.Time             `json:"created_at"`
}

// QualificationRecord 是一条资格限定的**落库形态**。
//
// 与 `optimizer.Qualification` 字段一一对应但不直接复用类型：`model` 是被
// `store`/`controlplane`/`replay` 共用的最底层包，让它依赖 `optimizer` 会把
// 依赖方向倒过来。转换在 `controlplane` 一侧做（那里两边都能 import）。
type QualificationRecord struct {
	// Code 是稳定机器码（如 DEPENDENCY_PARTIALLY_UNPROBED）。
	Code string `json:"code"`
	// Reason 是给人看的中文说明。
	Reason string `json:"reason,omitempty"`
}

// SkipRecordRecord 是一条「候选没有被测到」的**落库形态**（N45）。
//
// 与 optimizer.SkipRecord 字段一一对应但不直接复用类型：model 是被 store /
// controlplane / replay 共用的最底层包，让它依赖 optimizer 会把依赖方向倒过来。
// 转换在 controlplane 一侧做（那里两边都能 import）。
//
// 三个派生布尔（可重试 / 怪候选 / 需对账）**不落库**：它们由原因码**计算**出来
// （adapter.SkipCause 的判据方法）。落库等于把同一事实存两份，而两份必然会漂移
// —— 判据改一次，历史行里仍是旧结论，读的人无从知道该信哪个。
type SkipRecordRecord struct {
	// CandidateID 供与事件流对账（源码候选可能为空）。
	CandidateID string `json:"candidate_id,omitempty"`
	// Config 是没被测到的那一组参数。
	Config map[string]interface{} `json:"config,omitempty"`
	// Stage 是位置轴：APPLY / PRECHECK / MEASURE。
	Stage string `json:"stage"`
	// Cause 是原因码（空串 = 未归因）。
	Cause string `json:"cause"`
	// Reason 是原样保留的自由文本（含具体错误）。
	Reason string `json:"reason"`
}

func NewEvaluation(taskID, candidateID string) *Evaluation {
	return &Evaluation{ID: newID("eva_"), TaskID: taskID, CandidateID: candidateID,
		EvaluationStatus: "PENDING", CorrectnessResult: map[string]interface{}{},
		ConstraintResult: map[string]interface{}{}, PerformanceResult: map[string]interface{}{},
		StatisticalResult: map[string]interface{}{}, CreatedAt: now()}
}

// Artifact 实验产物（文档 6）。
type Artifact struct {
	ID             string                 `gorm:"primaryKey" json:"id"`
	OrganizationID string                 `gorm:"index;not null" json:"organization_id"`
	ProjectID      string                 `gorm:"index;not null" json:"project_id"`
	TaskID         string                 `gorm:"index" json:"task_id"`
	CandidateID    string                 `gorm:"index" json:"candidate_id"`
	ExperimentID   string                 `gorm:"index" json:"experiment_id"`
	ArtifactType   string                 `gorm:"size:64;not null" json:"artifact_type"`
	ObjectURI      string                 `gorm:"type:text;not null" json:"object_uri"`
	ContentHash    string                 `gorm:"size:128;not null" json:"content_hash"`
	SizeBytes      int64                  `gorm:"not null" json:"size_bytes"`
	ContentType    string                 `gorm:"size:128" json:"content_type"`
	Metadata       map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"metadata"`
	CreatedAt      time.Time              `json:"created_at"`
}

func NewArtifact(artifactType, objectURI, contentHash string) *Artifact {
	return &Artifact{ID: newID("art_"), ArtifactType: artifactType, ObjectURI: objectURI,
		ContentHash: contentHash, Metadata: map[string]interface{}{}, CreatedAt: now()}
}

// Adapter 适配器注册（文档 7）。
type Adapter struct {
	ID                    string                   `gorm:"primaryKey" json:"id"`
	AdapterName           string                   `gorm:"size:128;not null" json:"adapter_name"`
	AdapterType           string                   `gorm:"size:32;not null" json:"adapter_type"`
	AdapterVersion        string                   `gorm:"size:64;not null" json:"adapter_version"`
	SDKVersion            string                   `gorm:"size:64;not null" json:"sdk_version"`
	ImageURI              string                   `gorm:"type:text" json:"image_uri"`
	ImageDigest           string                   `gorm:"size:256" json:"image_digest"`
	Capabilities          []map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"capabilities"`
	SupportedLanguages    []string                 `gorm:"type:jsonb;serializer:json" json:"supported_languages"`
	SupportedProgramTypes []string                 `gorm:"type:jsonb;serializer:json" json:"supported_program_types"`
	Signature             map[string]interface{}   `gorm:"type:jsonb;serializer:json" json:"signature"`
	Status                string                   `gorm:"size:32;not null" json:"status"`
	CreatedAt             time.Time                `json:"created_at"`
}

func NewAdapter(name, adapterType, version, sdkVersion string) *Adapter {
	return &Adapter{ID: newID("adp_"), AdapterName: name, AdapterType: adapterType,
		AdapterVersion: version, SDKVersion: sdkVersion, Status: "REGISTERED",
		Capabilities: []map[string]interface{}{}, SupportedLanguages: []string{},
		SupportedProgramTypes: []string{}, CreatedAt: now()}
}

// User 用户（docs《核心数据模型》17 节权限模型）。
type User struct {
	ID           string    `gorm:"primaryKey" json:"id"`
	Name         string    `gorm:"size:128;not null;uniqueIndex" json:"name"`
	Email        string    `gorm:"size:256" json:"email"`
	PasswordHash string    `gorm:"size:256" json:"-"` // bcrypt 哈希，绝不明文存储，不序列化到任何响应
	CreatedAt    time.Time `json:"created_at"`
}

func NewUser(name string) *User {
	return &User{ID: newID("usr_"), Name: name, CreatedAt: now()}
}

// Membership 用户与组织的关系 + 角色（docs RBAC）。
type Membership struct {
	ID             string    `gorm:"primaryKey" json:"id"`
	UserID         string    `gorm:"index;not null" json:"user_id"`
	OrganizationID string    `gorm:"index;not null" json:"organization_id"`
	Role           string    `gorm:"size:64;not null" json:"role"`
	CreatedAt      time.Time `json:"created_at"`
}

func NewMembership(userID, orgID, role string) *Membership {
	return &Membership{ID: newID("mem_"), UserID: userID, OrganizationID: orgID,
		Role: role, CreatedAt: now()}
}

// AuditLog 操作审计（docs《ControlPlane》16.2 审计事件）。
type AuditLog struct {
	ID        string    `gorm:"primaryKey" json:"id"`
	Actor     string    `gorm:"size:128;not null" json:"actor"`
	Action    string    `gorm:"size:64;not null" json:"action"`
	Resource  string    `gorm:"size:256" json:"resource"`
	Result    string    `gorm:"size:32;not null" json:"result"`
	Detail    string    `gorm:"type:text" json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

func NewAuditLog(actor, action, resource, result string) *AuditLog {
	return &AuditLog{ID: newID("aud_"), Actor: actor, Action: action,
		Resource: resource, Result: result, CreatedAt: now()}
}

// ModelProfile 模型接入配置（DEC-009：Model Gateway 按角色路由的配置单元）。
//
// 每行对应一个「角色槽」（default/analyst/hypothesis/optimizer_param/optimizer_source/...）。
// AuthToken 是敏感字段，通过 json:"-" 避免序列化到任何 API 响应；不进日志。
type ModelProfile struct {
	ID             string    `gorm:"primaryKey" json:"id"`
	Role           string    `gorm:"size:64;uniqueIndex;not null" json:"role"`
	BaseURL        string    `gorm:"size:512;not null" json:"base_url"`
	APIFormat      string    `gorm:"size:32;not null;default:openai" json:"api_format"`
	Model          string    `gorm:"size:128;not null" json:"model"`
	AuthToken      string    `gorm:"size:512" json:"-"`
	Temperature    float64   `json:"temperature"`
	MaxTokens      int       `json:"max_tokens"`
	TimeoutSeconds int       `json:"timeout_seconds"`
	Enabled        bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// NewModelProfile 创建模型配置。
func NewModelProfile(role, baseURL, apiFormat, model, authToken string) *ModelProfile {
	n := now()
	return &ModelProfile{
		ID: newID("mdl_"), Role: role, BaseURL: baseURL, APIFormat: apiFormat,
		Model: model, AuthToken: authToken, Enabled: true,
		Temperature: 0.3, MaxTokens: 4096, TimeoutSeconds: 60,
		CreatedAt: n, UpdatedAt: n,
	}
}
