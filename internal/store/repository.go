package store

import (
	"context"
	"errors"
	"math"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"rsi-platform/internal/model"
)

// ErrNotFound 记录不存在。
var ErrNotFound = errors.New("not found")

// ErrVersionConflict 乐观锁冲突（并发更新失败）。
var ErrVersionConflict = errors.New("version conflict")

// Repository 统一数据访问层（对应 docs《核心数据模型》3 节 + 13.2 独立 Repository）。
type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) DB() *gorm.DB { return r.db }

func (r *Repository) WithContext(ctx context.Context) *Repository {
	return NewRepository(r.db.WithContext(ctx))
}

// Transaction binds all repository operations in fn to the same transaction.
func (r *Repository) Transaction(fn func(*Repository) error) error {
	return r.db.Transaction(func(tx *gorm.DB) error { return fn(NewRepository(tx)) })
}

// ---- 通用 ----

func (r *Repository) Create(entity interface{}) error {
	switch entity.(type) {
	case *model.Workload, *model.OptimizationGoal, *model.OptimizationTask:
		// Include the compatibility projection filled by the database for old writers.
		return r.db.Clauses(clause.Returning{}).Create(entity).Error
	}
	return r.db.Create(entity).Error
}

// ---- Organization ----

func (r *Repository) GetOrganization(id string) (*model.Organization, error) {
	var org model.Organization
	if err := r.db.First(&org, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &org, nil
}

func (r *Repository) ListOrganizations() ([]model.Organization, error) {
	var list []model.Organization
	err := r.db.Order("created_at").Find(&list).Error
	return list, err
}

// ---- Project ----

func (r *Repository) GetProject(id string) (*model.Project, error) {
	var p model.Project
	if err := r.db.First(&p, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (r *Repository) ListProjects(orgID string) ([]model.Project, error) {
	var list []model.Project
	err := r.db.Where("organization_id = ?", orgID).Order("created_at").Find(&list).Error
	return list, err
}

// ---- Program ----

func (r *Repository) GetProgram(id string) (*model.Program, error) {
	var p model.Program
	if err := r.db.First(&p, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

// GetProgramByObject resolves the logical identity to the original resource row.
func (r *Repository) GetProgramByObject(ref model.ObjectRef) (*model.Program, error) {
	if err := ref.MatchProgram(""); err != nil {
		return nil, err
	}
	var p model.Program
	err := r.db.Where("coalesce(nullif(registry_key, ''), id) = ?", ref.ID).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &p, err
}

func (r *Repository) ListPrograms(projectID string) ([]model.Program, error) {
	var list []model.Program
	err := r.db.Where("project_id = ?", projectID).Order("created_at").Find(&list).Error
	return list, err
}

// SaveProgramBuildSpec 保存程序的构建/测试/验证/部署契约（D03 §3.3 + D06 §4.6）。
func (r *Repository) SaveProgramBuildSpec(id string, spec map[string]interface{}) error {
	return r.db.Model(&model.Program{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{"build_spec": spec, "updated_at": gorm.Expr("now()")}).Error
}

// GetProgramBuildSpec 读取程序的构建/测试/验证/部署契约。
func (r *Repository) GetProgramBuildSpec(id string) (map[string]interface{}, error) {
	var p model.Program
	if err := r.db.First(&p, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return p.BuildSpec, nil
}

// ---- Workload ----

func (r *Repository) ListWorkloads(programID string) ([]model.Workload, error) {
	var list []model.Workload
	err := r.db.Where("program_id = ?", programID).Find(&list).Error
	return list, err
}

// ---- CorrectnessContract ----

func (r *Repository) ListContracts(programID string) ([]model.CorrectnessContract, error) {
	var list []model.CorrectnessContract
	err := r.db.Where("program_id = ?", programID).Find(&list).Error
	return list, err
}

// ---- OptimizationGoal ----

func (r *Repository) GetGoal(id string) (*model.OptimizationGoal, error) {
	var g model.OptimizationGoal
	if err := r.db.First(&g, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &g, nil
}

func (r *Repository) ListGoals(programID string) ([]model.OptimizationGoal, error) {
	var list []model.OptimizationGoal
	err := r.db.Where("program_id = ?", programID).Find(&list).Error
	return list, err
}

// ---- ProgramVersion ----

func (r *Repository) ListProgramVersions(programID string) ([]model.ProgramVersion, error) {
	var list []model.ProgramVersion
	err := r.db.Where("program_id = ?", programID).Find(&list).Error
	return list, err
}

func (r *Repository) GetProgramVersion(id string) (*model.ProgramVersion, error) {
	var v model.ProgramVersion
	if err := r.db.First(&v, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &v, nil
}

func (r *Repository) GetWorkload(id string) (*model.Workload, error) {
	var w model.Workload
	if err := r.db.First(&w, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &w, nil
}

func (r *Repository) GetContract(id string) (*model.CorrectnessContract, error) {
	var c model.CorrectnessContract
	if err := r.db.First(&c, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &c, nil
}

// ---- OptimizationTask ----

func (r *Repository) GetTask(id string) (*model.OptimizationTask, error) {
	var t model.OptimizationTask
	if err := r.db.First(&t, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &t, nil
}

func (r *Repository) ListTasksByProject(projectID string) ([]model.OptimizationTask, error) {
	var list []model.OptimizationTask
	err := r.db.Where("project_id = ?", projectID).Order("created_at DESC").Find(&list).Error
	return list, err
}

// ---- Candidate ----

func (r *Repository) ListCandidates(taskID string) ([]model.Candidate, error) {
	var list []model.Candidate
	err := r.db.Where("task_id = ?", taskID).Order("created_at").Find(&list).Error
	return list, err
}

// ---- Experiment ----

func (r *Repository) ListExperiments(taskID string) ([]model.Experiment, error) {
	var list []model.Experiment
	err := r.db.Where("task_id = ?", taskID).Find(&list).Error
	return list, err
}

// ---- Evaluation ----

func (r *Repository) ListEvaluations(candidateID string) ([]model.Evaluation, error) {
	var list []model.Evaluation
	err := r.db.Where("candidate_id = ?", candidateID).Find(&list).Error
	return list, err
}

// ---- 乐观锁更新（文档 15.4：更新使用乐观锁，避免并发覆盖）----

// UpdateTaskStatus 带乐观锁地更新任务状态。
// 仅当当前 version 匹配时才更新，否则返回 ErrVersionConflict。
func (r *Repository) UpdateTaskStatus(taskID string, expectedVersion int64, status string) error {
	res := r.db.Model(&model.OptimizationTask{}).
		Where("id = ? AND version = ?", taskID, expectedVersion).
		Updates(map[string]interface{}{
			"status":     status,
			"updated_at": gorm.Expr("now()"),
			"version":    gorm.Expr("version + 1"),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrVersionConflict
	}
	return nil
}

// SetTaskStatus 直接更新任务状态（无乐观锁，供执行状态机推进）。
func (r *Repository) SetTaskStatus(taskID, status string) error {
	return r.db.Model(&model.OptimizationTask{}).
		Where("id = ?", taskID).
		Updates(map[string]interface{}{"status": status, "updated_at": gorm.Expr("now()")}).Error
}

// FinishTask 将任务置为终态并记录完成时间。
func (r *Repository) FinishTask(taskID, status string, completedAt time.Time) error {
	return r.db.Model(&model.OptimizationTask{}).
		Where("id = ?", taskID).
		Updates(map[string]interface{}{
			"status":       status,
			"completed_at": completedAt,
			"updated_at":   gorm.Expr("now()"),
		}).Error
}

// SaveTaskResult 保存任务执行结果摘要（基线/假设/改善率）。
func (r *Repository) SaveTaskResult(taskID string, baseline, improvement map[string]interface{}, hypothesis string) error {
	return r.db.Model(&model.OptimizationTask{}).
		Where("id = ?", taskID).
		Updates(map[string]interface{}{
			"baseline_metrics": baseline,
			"hypothesis":       hypothesis,
			"improvement":      improvement,
		}).Error
}

// SaveTaskSkips 落库任务的「测量前跳过」记录（N45）。
//
// # 为什么单独一个方法而不是塞进 SaveTaskResult
//
// 语义不同：SaveTaskResult 写的是「结论摘要」（基线/改善率/假设），跳写的是
// 「哪些候选没进结论」。合成一次更新会让「跳过记录写失败」把结论摘要一起回滚，
// 而两者对用户的重要性完全不同（结论优先）。
//
// # nil 与 [] 的区别必须在 SQL 里保留
//
// nil ⇒ 写 SQL NULL（本列引入之前/未记录）；[] ⇒ 写 jsonb `[]`（记录过、没跳过）。
// 两者结论相反，所以**不能**在校验时把 nil 提升成空切片。
func (r *Repository) SaveTaskSkips(taskID string, recs []model.SkipRecordRecord) error {
	// 用**结构体** + Select 而不是 map：只有结构体路径会走字段上的
	// `serializer:json`（map 路径会把 Go 切片原样丢给数据库，得到
	// 「column is of type jsonb but expression is of type record」）。
	//
	// Select 不能省：不加它，GORM 会跳过零值字段 —— 而 nil（未记录）与
	// 空切片（记录过、没跳过）**恰恰**是本列唯一有意义的两个「空」值，
	// 跳过它们等于让「未记录」永远写不进去。
	row := &model.OptimizationTask{ID: taskID, SkipRecords: recs}
	return r.db.Model(&model.OptimizationTask{}).
		Where("id = ?", taskID).
		Select("skip_records").
		Updates(row).Error
}

// ListAllTasks 列出全部任务（按创建时间倒序）。
func (r *Repository) ListAllTasks() ([]model.OptimizationTask, error) {
	var list []model.OptimizationTask
	err := r.db.Order("created_at DESC").Find(&list).Error
	return list, err
}

// TaskRunParams 是任务的可复现运行参数（创建时确定，执行期间不再变化）。
//
// 为什么要在 store 里单独定一个结构体而不是给 SaveTaskRunParams 加参数：这已经是 6 个
// 同进同出的字段，位置参数（尤其是 4 个 int）极易传错顺序，而错序不会报错，只会让任务
// 用错配置跑完 —— 属于最难发现的一类缺陷。
//
// 这里只用基础类型、不引用 optimizer.GenerationLimits：store 是数据访问层，
// 让它在编译期依赖优化器领域模型会把「换一种配置表达方式」变成跨层改动。
type TaskRunParams struct {
	SearchStrategy        string
	Rounds                int
	CandidatesPerRoundMin int
	CandidatesPerRoundMax int
	HypothesesMin         int
	HypothesesMax         int
}

// SaveTaskRunParams 落库任务的运行参数（搜索策略 / 迭代轮数 / 产出量上下限），单列轻量更新。
//
// 独立成一个方法而不是塞进 SaveTask：创建任务时只有这几列有值，其余结果列要等任务跑完
// 才有内容；把整行 upsert 提前到创建阶段会写入一堆空值，反而掩盖「结果还没产生」。
//
// 为什么必须能落库：这些值决定了「用什么算法采样」「迭代几轮」「每轮产出多少」，
// 是任务可复现性的一部分。不落库则一键重跑必然静默换回默认值，两次任务的差异无迹可循。
func (r *Repository) SaveTaskRunParams(taskID string, p TaskRunParams) error {
	return r.db.Model(&model.OptimizationTask{}).
		Where("id = ?", taskID).
		Updates(map[string]interface{}{
			"search_strategy":          p.SearchStrategy,
			"rounds":                   p.Rounds,
			"candidates_per_round_min": p.CandidatesPerRoundMin,
			"candidates_per_round_max": p.CandidatesPerRoundMax,
			"hypotheses_min":           p.HypothesesMin,
			"hypotheses_max":           p.HypothesesMax,
			"updated_at":               gorm.Expr("now()"),
		}).Error
}

// SaveTask 幂等 upsert 任务行（含状态/预算/基线/假设/改善率/错误等可变列）。
//
// 冲突(id)时只覆盖可变列，不覆盖 created_at，避免重复写入把创建时间刷新成「刚创建」。
// 用于「任务快照整体落库」场景（启动恢复、手动重跑、外部补偿）。
func (r *Repository) SaveTask(t *model.OptimizationTask) error {
	if t == nil || t.ID == "" {
		return errors.New("SaveTask: 任务 ID 不能为空")
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"status", "execution_mode", "strategy_version_id", "search_strategy", "rounds",
			"candidates_per_round_min", "candidates_per_round_max", "hypotheses_min", "hypotheses_max",
			"search_budget", "budget_consumed", "baseline_metrics", "hypothesis", "improvement",
			"skip_records",
			"last_error", "started_at", "completed_at", "updated_at", "version",
		}),
	}).Create(t).Error
}

// ListRunningTasks 返回全部非终态任务（进程重启后需要被标记为 INTERRUPTED 的候选集）。
//
// 终态集合见 model.TerminalTaskStatuses；用 NOT IN 而非等值匹配，避免新增中间态时漏过滤。
func (r *Repository) ListRunningTasks() ([]*model.OptimizationTask, error) {
	var list []model.OptimizationTask
	err := r.db.Where("status NOT IN ?", model.TerminalTaskStatuses).
		Order("created_at").Find(&list).Error
	if err != nil {
		return nil, err
	}
	out := make([]*model.OptimizationTask, 0, len(list))
	for i := range list {
		out = append(out, &list[i])
	}
	return out, nil
}

// SaveTaskProgress 更新任务的进度计数（budget_consumed），单列轻量更新。
//
// 仅用于「候选/实验产出」这类高频但字段少的进度落库，避免每次都写整行任务。
func (r *Repository) SaveTaskProgress(taskID string, consumed map[string]interface{}) error {
	if consumed == nil {
		consumed = map[string]interface{}{}
	}
	return r.db.Model(&model.OptimizationTask{}).
		Where("id = ?", taskID).
		Updates(map[string]interface{}{
			"budget_consumed": consumed,
			"updated_at":      gorm.Expr("now()"),
		}).Error
}

// MarkTaskInterrupted 把任务标记为 INTERRUPTED 并记录中断原因（写 last_error）。
func (r *Repository) MarkTaskInterrupted(taskID, reason string) error {
	return r.db.Model(&model.OptimizationTask{}).
		Where("id = ?", taskID).
		Updates(map[string]interface{}{
			"status":       "INTERRUPTED",
			"last_error":   reason,
			"completed_at": time.Now().UTC(),
			"updated_at":   gorm.Expr("now()"),
		}).Error
}

// UpsertCandidate 幂等 upsert 候选行（冲突 id 时覆盖可变列，保留 created_at）。
//
// 相比 Create 更稳：任务重跑/重试时同一候选不会因主键冲突失败，也不会产生重复行。
func (r *Repository) UpsertCandidate(c *model.Candidate) error {
	if c == nil || c.ID == "" {
		return errors.New("UpsertCandidate: 候选 ID 不能为空")
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"task_id", "hypothesis_id", "parent_candidate_id", "candidate_type",
			"candidate_name", "source_revision", "source_patch_hash", "configuration",
			"dependency_changes", "build_changes", "strategy_version_id", "status", "version",
		}),
	}).Create(c).Error
}

// UpsertExperiment 幂等 upsert 实验行（冲突 id 时覆盖状态与执行摘要）。
func (r *Repository) UpsertExperiment(e *model.Experiment) error {
	if e == nil || e.ID == "" {
		return errors.New("UpsertExperiment: 实验 ID 不能为空")
	}
	if e.EnvironmentFingerprint == nil {
		e.EnvironmentFingerprint = map[string]interface{}{}
	}
	if e.BenchmarkConfig == nil {
		e.BenchmarkConfig = map[string]interface{}{}
	}
	if e.ExecutionSummary == nil {
		e.ExecutionSummary = map[string]interface{}{}
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"status", "worker_pool", "environment_fingerprint", "benchmark_config",
			"execution_summary", "started_at", "completed_at",
		}),
	}).Create(e).Error
}

// UpdateCandidateStatus 带乐观锁地更新候选状态。
func (r *Repository) UpdateCandidateStatus(candidateID string, expectedVersion int64, status string) error {
	res := r.db.Model(&model.Candidate{}).
		Where("id = ? AND version = ?", candidateID, expectedVersion).
		Updates(map[string]interface{}{
			"status":  status,
			"version": gorm.Expr("version + 1"),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrVersionConflict
	}
	return nil
}

// UpsertProject 项目名在组织内唯一，重复则冲突（文档 3.3 UNIQUE(organization_id, name)）。
func (r *Repository) UpsertProject(p *model.Project) error {
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "organization_id"}, {Name: "name"}},
		DoNothing: true,
	}).Create(p).Error
}

// ---- ModelProfile（DEC-009：模型网关按角色路由）----

// GetModelProfile 按角色读取模型配置。
func (r *Repository) GetModelProfile(role string) (*model.ModelProfile, error) {
	var p model.ModelProfile
	if err := r.db.First(&p, "role = ?", role).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

// ListModelProfiles 读取全部模型配置。
func (r *Repository) ListModelProfiles() ([]model.ModelProfile, error) {
	var list []model.ModelProfile
	err := r.db.Order("role").Find(&list).Error
	return list, err
}

// UpsertModelProfile 按角色 upsert 模型配置（role 唯一）。
func (r *Repository) UpsertModelProfile(p *model.ModelProfile) error {
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "role"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"base_url", "api_format", "model", "auth_token", "temperature",
			"max_tokens", "timeout_seconds", "enabled", "updated_at",
		}),
	}).Create(p).Error
}

// ---- User ----

func (r *Repository) ListUsers() ([]model.User, error) {
	var list []model.User
	err := r.db.Order("created_at").Find(&list).Error
	return list, err
}

// GetUserByName 按登录名查询用户；不存在返回 ErrNotFound。
func (r *Repository) GetUserByName(name string) (*model.User, error) {
	var u model.User
	if err := r.db.First(&u, "name = ?", name).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

// GetUserByID 按 ID 查询用户；不存在返回 ErrNotFound。
func (r *Repository) GetUserByID(id string) (*model.User, error) {
	var u model.User
	if err := r.db.First(&u, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

// ---- Membership ----

func (r *Repository) ListMemberships(orgID string) ([]model.Membership, error) {
	var list []model.Membership
	err := r.db.Where("organization_id = ?", orgID).Find(&list).Error
	return list, err
}

// ListMembershipsByUser 返回某用户的全部成员关系（按 created_at 升序，供登录解析角色/组织）。
func (r *Repository) ListMembershipsByUser(userID string) ([]model.Membership, error) {
	var list []model.Membership
	err := r.db.Where("user_id = ?", userID).Order("created_at").Find(&list).Error
	return list, err
}

// ---- Adapter ----

func (r *Repository) GetAdapter(id string) (*model.Adapter, error) {
	var a model.Adapter
	if err := r.db.First(&a, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &a, nil
}

func (r *Repository) ListAdapters() ([]model.Adapter, error) {
	var list []model.Adapter
	err := r.db.Order("created_at").Find(&list).Error
	return list, err
}

// ---- AdapterRegistry / AdapterCapability（P1 插件注册中心落表，对齐 §14）----

// UpsertAdapterRegistry 幂等 upsert 插件注册元数据。
// 冲突(id)时只更新元数据列，绝不覆盖 status / created_at。
func (r *Repository) UpsertAdapterRegistry(row *model.AdapterRegistry) error {
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"name", "type", "version", "api_version", "artifact_uri",
			"capabilities", "supported_targets", "supported_languages",
			"permission_manifest", "error_reason", "compatibility_result", "updated_at",
		}),
	}).Create(row).Error
}

// GetAdapterStatus 返回持久化 status；无记录返回 ErrNotFound。
func (r *Repository) GetAdapterStatus(id string) (string, error) {
	var row model.AdapterRegistry
	if err := r.db.First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrNotFound
		}
		return "", err
	}
	return row.Status, nil
}

// ListAdapterStatuses 一次加载全部 id→status。
func (r *Repository) ListAdapterStatuses() (map[string]string, error) {
	var rows []model.AdapterRegistry
	if err := r.db.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.ID] = row.Status
	}
	return out, nil
}

// UpdateAdapterStatus 更新持久化 status。
func (r *Repository) UpdateAdapterStatus(id, status string) error {
	return r.db.Model(&model.AdapterRegistry{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{"status": status, "updated_at": gorm.Expr("now()")}).Error
}

// UpdateAdapterRuntimeState 更新持久化运行时状态（status + error_reason + compatibility_result）。
// 供外部插件注册/重试/重载后的状态与错误原因持久化（P2）。
func (r *Repository) UpdateAdapterRuntimeState(id, status, errorReason string, compat map[string]interface{}) error {
	return r.db.Model(&model.AdapterRegistry{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"status":               status,
			"error_reason":         errorReason,
			"compatibility_result": compat,
			"updated_at":           gorm.Expr("now()"),
		}).Error
}

// ListAdapterRegistries 返回全量注册行（启动 ReloadPersisted 用）。
func (r *Repository) ListAdapterRegistries() ([]model.AdapterRegistry, error) {
	var list []model.AdapterRegistry
	err := r.db.Find(&list).Error
	return list, err
}

// UpsertAdapterCapability 幂等 seed 能力行。
// 冲突(adapter_id, capability_name)时 DoNothing（不覆盖 P2 增量 Schema/约束）。
func (r *Repository) UpsertAdapterCapability(row *model.AdapterCapability) error {
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "adapter_id"}, {Name: "capability_name"}},
		DoNothing: true,
	}).Create(row).Error
}

// ---- AuditLog ----

func (r *Repository) ListAuditLogs(limit int) ([]model.AuditLog, error) {
	var list []model.AuditLog
	err := r.db.Order("created_at DESC").Limit(limit).Find(&list).Error
	return list, err
}

// ---- Knowledge（P0：知识库写穿，DB 为权威）----

// UpsertKnowledge 幂等 upsert 知识条目。
// 冲突(id)时覆盖除 created_at 外的全部字段（重复创建不产生重复行、不报错覆盖）。
func (r *Repository) UpsertKnowledge(row *model.Knowledge) error {
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"knowledge_type", "title", "description", "scope", "evidence",
			"source", "hypothesis", "expected_delta", "validity",
			"confidence_level", "confidence_score", "status",
		}),
	}).Create(row).Error
}

// ImportKnowledge preserves the existing row, including a deprecated or legacy
// entry with the same ID. Return the authoritative row to the startup cache.
func (r *Repository) ImportKnowledge(row *model.Knowledge) (*model.Knowledge, error) {
	var saved model.Knowledge
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error; err != nil {
			return err
		}
		return tx.First(&saved, "id = ?", row.ID).Error
	})
	return &saved, err
}

// ListKnowledge 返回全量知识条目（启动 Hydrate 用）。
func (r *Repository) ListKnowledge() ([]model.Knowledge, error) {
	var list []model.Knowledge
	err := r.db.Find(&list).Error
	return list, err
}

// UpdateKnowledgeStatus 更新知识的 status（Deprecate 写穿）。
func (r *Repository) UpdateKnowledgeStatus(id, status string) error {
	return r.db.Model(&model.Knowledge{}).
		Where("id = ?", id).
		Update("status", status).Error
}

// ---- Artifact（P0：产物索引下沉 DB，文件仍在磁盘）----

// CreateArtifactRecord 新增产物索引行（Save 写穿）。
func (r *Repository) CreateArtifactRecord(row *model.ArtifactRecord) error {
	return r.db.Create(row).Error
}

// ArtifactRecordsByID resolves durable storage locations without depending on
// a process-local artifact cache. Missing IDs are absent from the result.
func (r *Repository) ArtifactRecordsByID(ids []string) ([]model.ArtifactRecord, error) {
	var rows []model.ArtifactRecord
	err := r.db.Where("id IN ?", ids).Order("id").Find(&rows).Error
	return rows, err
}

// ArtifactRecordsInNamespace resolves only artifacts owned by the expected
// contract binding. Missing and foreign references are indistinguishable.
func (r *Repository) ArtifactRecordsInNamespace(ids []string, namespace string) ([]model.ArtifactRecord, error) {
	var rows []model.ArtifactRecord
	err := r.db.Where("id IN ? AND experiment_id = ?", ids, namespace).Order("id").Find(&rows).Error
	return rows, err
}

// ListArtifactRecords 返回全量产物索引（启动 Hydrate 用）。
func (r *Repository) ListArtifactRecords() ([]model.ArtifactRecord, error) {
	var list []model.ArtifactRecord
	err := r.db.Find(&list).Error
	return list, err
}

// ---- Worker（P0：注册信息落库，DB 为尽力快照）----

// UpsertWorker 幂等 upsert Worker 注册信息快照。
// 重注册时覆盖协议版本、能力与资源快照，包括旧 worker 的零版本。
func (r *Repository) UpsertWorker(row *model.WorkerRecord) error {
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"status", "worker_version", "resources", "capabilities", "labels", "last_heartbeat", "updated_at",
		}),
	}).Create(row).Error
}

// ListWorkers 返回全量 Worker 注册名单（启动 Hydrate 用）。
func (r *Repository) ListWorkers() ([]model.WorkerRecord, error) {
	var list []model.WorkerRecord
	err := r.db.Find(&list).Error
	return list, err
}

// MarkWorkersOffline 将 DB 中所有非 OFFLINE 的 Worker 置为 OFFLINE（幂等）。
// 用于重启 Hydrate：进程死后在线性即失效，统一标记后等待重新心跳。
func (r *Repository) MarkWorkersOffline() error {
	return r.db.Model(&model.WorkerRecord{}).
		Where("status <> ?", "OFFLINE").
		Updates(map[string]interface{}{"status": "OFFLINE", "updated_at": gorm.Expr("now()")}).Error
}

// ---- TaskEvent（Agent 事件落库 + 回放，事件时间是回放的唯一事实源）----

// CreateTaskEvent 追加一条任务事件（单条 insert，由 emit 同步调用）。
func (r *Repository) CreateTaskEvent(row *model.TaskEvent) error {
	return r.db.Create(row).Error
}

// ListTaskEvents 返回某任务的全部历史事件（按 seq 升序，保证与运行时推送顺序一致）。
func (r *Repository) ListTaskEvents(taskID string) ([]model.TaskEvent, error) {
	var list []model.TaskEvent
	err := r.db.Where("task_id = ?", taskID).Order("seq ASC").Find(&list).Error
	return list, err
}

// ---- ProgramRegistry（可优化程序注册表：内置 demo + 用户注册程序）----
//
// 方法名统一带 Registry 前缀，避免与既有的项目级 Program 方法
// （GetProgram / ListPrograms 操作 model.Program，表 programs）混淆。

// CreateRegistryProgram 新增一条程序注册记录（ID 冲突时返回错误）。
func (r *Repository) CreateRegistryProgram(row *model.ProgramRegistry) error {
	return r.db.Create(row).Error
}

// EnsureRegistryProgram 幂等插入程序注册记录（已存在则不覆盖）。
//
// 用于内置程序启动同步：内置声明以代码为唯一事实源，绝不能因为
// 「启动时同步」把用户在内置程序上配置过的 environments/build_spec 抹掉。
func (r *Repository) EnsureRegistryProgram(row *model.ProgramRegistry) error {
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoNothing: true,
	}).Create(row).Error
}

// UpdateRegistryProgramBuildSpec updates build_spec and its write metadata.
// Advancing the row version prevents an older full-program edit from undoing the repair.
func (r *Repository) UpdateRegistryProgramBuildSpec(id string, spec map[string]interface{}) error {
	return r.db.Model(&model.ProgramRegistry{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"build_spec":                       spec,
			"updated_at":                       time.Now().UTC(),
			model.ProgramRegistryVersionColumn: gorm.Expr("? + 1", clause.Column{Name: model.ProgramRegistryVersionColumn}),
		}).
		Error
}

// SaveRegistryProgram replaces the mutable columns of an existing row at the
// caller's version. Creation uses CreateRegistryProgram or EnsureRegistryProgram.
func (r *Repository) SaveRegistryProgram(row *model.ProgramRegistry) error {
	doUpdates := []string{
		"name", "language", "adapter_id", "minimize", "workers", "warmup_seconds",
		"program_type", "source_type", "domain_adapter", "context_config",
		"environments", "build_spec", "builtin", "status", "updated_at",
		"evolution_contract",
		"evolution_version",
	}
	if row.EvolutionVersion == math.MaxInt64 {
		return errors.New("program registry row version exhausted")
	}
	next := *row
	next.EvolutionVersion++
	res := r.db.Model(&model.ProgramRegistry{}).Where("id = ?", row.ID).
		Where(clause.Eq{Column: model.ProgramRegistryVersionColumn, Value: row.EvolutionVersion}).
		Select(doUpdates).Updates(&next)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrVersionConflict
	}
	*row = next
	return nil
}

// GetRegistryProgram 按程序 ID 读取注册记录。
func (r *Repository) GetRegistryProgram(id string) (*model.ProgramRegistry, error) {
	var row model.ProgramRegistry
	if err := r.db.First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

// ListRegistryPrograms 返回全量程序注册记录（内置在前，其余按创建时间）。
func (r *Repository) ListRegistryPrograms() ([]model.ProgramRegistry, error) {
	var list []model.ProgramRegistry
	err := r.db.Order("builtin DESC, created_at ASC").Find(&list).Error
	return list, err
}

// DeleteRegistryProgram 删除程序注册记录（内置程序由上层拒绝，不在此处判定）。
func (r *Repository) DeleteRegistryProgram(id string) error {
	res := r.db.Delete(&model.ProgramRegistry{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- MetaIteration（Meta 自动进化迭代历史）----

// CreateMetaIteration 新增一条 Meta 迭代记录。
func (r *Repository) CreateMetaIteration(row *model.MetaIteration) error {
	return r.db.Create(row).Error
}

// ListMetaIterations 返回最近的 Meta 迭代记录（按开始时间倒序，limit<=0 时取默认 20 条）。
func (r *Repository) ListMetaIterations(limit int) ([]model.MetaIteration, error) {
	if limit <= 0 {
		limit = 20
	}
	var list []model.MetaIteration
	err := r.db.Order("started_at DESC").Limit(limit).Find(&list).Error
	return list, err
}

// GetLatestMetaIteration 返回最近一条 Meta 迭代记录；无记录返回 ErrNotFound。
func (r *Repository) GetLatestMetaIteration() (*model.MetaIteration, error) {
	var row model.MetaIteration
	if err := r.db.Order("started_at DESC").First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

// ---- TaskCheckpoint（任务检查点：断点续跑的状态快照）----

// SaveTaskCheckpoint 幂等 upsert 检查点行。
//
// 主键是 ckpt_<taskID>_<round>，同任务同轮重复保存只覆盖快照内容（重跑失败轮不堆重复行）。
func (r *Repository) SaveTaskCheckpoint(row *model.TaskCheckpoint) error {
	if row == nil || row.ID == "" {
		return errors.New("SaveTaskCheckpoint: 检查点 ID 不能为空")
	}
	if row.TaskID == "" {
		return errors.New("SaveTaskCheckpoint: 任务 ID 不能为空")
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"evals", "tested", "baseline", "goal_hash", "frozen_contract",
		}),
	}).Create(row).Error
}

// LoadLatestCheckpoint 返回某任务 round 最大的检查点（续跑的权威入口）。
//
// 无记录返回 ErrNotFound（调用方据此给出「无检查点，请用 Rerun 重跑」的明确提示）。
func (r *Repository) LoadLatestCheckpoint(taskID string) (*model.TaskCheckpoint, error) {
	var row model.TaskCheckpoint
	if err := r.db.Where("task_id = ?", taskID).Order("round DESC").First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

// ListTaskCheckpoints 返回某任务的全部检查点（按 round 升序，供页面展示轮次轨迹）。
func (r *Repository) ListTaskCheckpoints(taskID string) ([]model.TaskCheckpoint, error) {
	var list []model.TaskCheckpoint
	err := r.db.Where("task_id = ?", taskID).Order("round ASC").Find(&list).Error
	return list, err
}
