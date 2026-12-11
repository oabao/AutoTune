package controlplane

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// 默认资源链的确定性 ID（幂等：先查后建）。
const (
	defaultOrgID     = "org_default"
	defaultProjectID = "prj_default"
)

// ResourceRefs 是创建任务所需的程序级资源链 ID（不含 goal，goal 是任务级）。
type ResourceRefs struct {
	Object         model.ObjectRef
	OrganizationID string
	ProjectID      string
	ProgramID      string
	VersionID      string
	WorkloadID     string
	ContractID     string
}

// Persister 负责执行工作台的资源链保证与任务/产物落库（复用 model + store，对齐《核心数据模型》）。
type Persister struct {
	repo *store.Repository
}

// NewPersister 创建持久化器。
func NewPersister(repo *store.Repository) *Persister {
	return &Persister{repo: repo}
}

// EnsureBaseResources 幂等确保某程序的程序级资源链（org/project/program/version/workload/contract）。
func (p *Persister) EnsureBaseResources(programID, programName, programType, sourceType string) (*ResourceRefs, error) {
	if err := p.ensureOrganization(); err != nil {
		return nil, err
	}
	if err := p.ensureProject(); err != nil {
		return nil, err
	}
	prg, err := p.ensureProgram(programID, programName, programType, sourceType)
	if err != nil {
		return nil, err
	}
	ver, err := p.ensureVersion(prg.ID, programID)
	if err != nil {
		return nil, err
	}
	wl, err := p.ensureWorkload(prg.ID, programID)
	if err != nil {
		return nil, err
	}
	if wl.ProgramID != prg.ID || wl.Object != prg.ObjectRef() {
		return nil, fmt.Errorf("%w: workload %s belongs to %v, expected %v", errTaskObjectConflict, wl.ID, wl.Object, prg.ObjectRef())
	}
	cc, err := p.ensureContract(prg.ID, programID)
	if err != nil {
		return nil, err
	}
	return &ResourceRefs{
		Object:         prg.ObjectRef(),
		OrganizationID: defaultOrgID,
		ProjectID:      defaultProjectID,
		ProgramID:      prg.ID,
		VersionID:      ver.ID,
		WorkloadID:     wl.ID,
		ContractID:     cc.ID,
	}, nil
}

// CreateTask 落库创建任务：为任务新建 goal + task，返回 model 任务（含生成的 ID）。
func (p *Persister) CreateTask(refs *ResourceRefs, goal Goal, name string) (*model.OptimizationTask, error) {
	frozen, err := freezeStoredCriteria(p.repo, refs.Object.ID, goal)
	if err != nil {
		return nil, err
	}
	return p.createTask(refs, goal, name, frozen)
}

func (p *Persister) createTask(refs *ResourceRefs, goal Goal, name string, frozen adapter.FrozenContract) (*model.OptimizationTask, error) {
	g := model.NewGoal(refs.ProgramID, name+"-goal",
		map[string]interface{}{"minimize": goal.Minimize},
		map[string]interface{}{"constraints": constraintsToAny(goal.Constraints)},
		nil,
		map[string]interface{}{"max_experiments": goal.MaxExperiments})
	g.Object = refs.Object
	if goal.Object != nil && *goal.Object != g.Object {
		return nil, fmt.Errorf("%w: goal object %v differs from task object %v", errTaskObjectConflict, *goal.Object, g.Object)
	}
	g.ID = "goal_" + refs.ProgramID + "_" + nowID()
	t := model.NewTask(refs.OrganizationID, refs.ProjectID, refs.ProgramID,
		refs.VersionID, g.ID, refs.WorkloadID, refs.ContractID, name)
	t.Object = g.Object
	data, err := json.Marshal(frozen)
	if err != nil {
		return nil, err
	}
	t.FrozenVerification = data
	err = p.repo.Transaction(func(repo *store.Repository) error {
		if err := repo.Create(g); err != nil {
			return err
		}
		return repo.Create(t)
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// SetTaskStatus 同步任务状态（无乐观锁，供执行状态机推进）。
func (p *Persister) SetTaskStatus(taskID, status string) error {
	return p.repo.SetTaskStatus(taskID, status)
}

// SaveTaskRunParams 落库任务的运行参数（搜索策略 / 迭代轮数 / 每轮产出量上下限）。
//
// 只在创建任务时调用一次：这些值描述「这次任务是按什么方式、按什么产出量跑的」，
// 创建后不再变化。不落库的后果见 model.OptimizationTask.SearchStrategy 的注释
// （重跑静默换默认值）。
//
// 传 optimizer.GenerationLimits 而不是 store.TaskRunParams：后者是 store 层为避免
// 6 个位置参数错序而定的内部结构，不该出现在 controlplane 的调用签名里。
func (p *Persister) SaveTaskRunParams(taskID, searchStrategy string, rounds int, limits optimizer.GenerationLimits) error {
	return p.repo.SaveTaskRunParams(taskID, store.TaskRunParams{
		SearchStrategy:        searchStrategy,
		Rounds:                rounds,
		CandidatesPerRoundMin: limits.CandidatesPerRoundMin,
		CandidatesPerRoundMax: limits.CandidatesPerRoundMax,
		HypothesesMin:         limits.HypothesesMin,
		HypothesesMax:         limits.HypothesesMax,
	})
}

// SaveTask 整体 upsert 任务快照（启动恢复 / 手动重跑 / 外部补偿用）。
func (p *Persister) SaveTask(t *model.OptimizationTask) error {
	return p.repo.SaveTask(t)
}

// GetTaskRow 读取任务行（恢复流程需要原始 DB 字段，而非 DTO）。
func (p *Persister) GetTaskRow(taskID string) (*model.OptimizationTask, error) {
	return p.repo.GetTask(taskID)
}

// ListRunningTasks 返回全部非终态任务（进程重启后需要标记 INTERRUPTED 的候选集）。
func (p *Persister) ListRunningTasks() ([]*model.OptimizationTask, error) {
	return p.repo.ListRunningTasks()
}

// SaveTaskProgress 更新任务进度计数（budget_consumed），单列轻量更新。
func (p *Persister) SaveTaskProgress(taskID string, consumed map[string]interface{}) error {
	return p.repo.SaveTaskProgress(taskID, consumed)
}

// MarkTaskInterrupted 把任务标记为 INTERRUPTED + 记录原因，并在事件流尾部追加一条系统事件。
//
// 追加事件是 best-effort：回放 API 依赖事件表，重启后用户需要看到「为什么被中断」；
// 但事件写失败不能让恢复流程失败（只记日志）。
func (p *Persister) MarkTaskInterrupted(taskID, reason string) error {
	if err := p.repo.MarkTaskInterrupted(taskID, reason); err != nil {
		return err
	}
	p.appendSystemEvent(taskID, "INTERRUPTED", reason)
	return nil
}

// UpsertCandidate 幂等写入候选（SaveOutcome 与增量落库共用）。
func (p *Persister) UpsertCandidate(c *model.Candidate) error {
	return p.repo.UpsertCandidate(c)
}

// UpsertExperiment 幂等写入实验（SaveOutcome 与增量落库共用）。
func (p *Persister) UpsertExperiment(e *model.Experiment) error {
	return p.repo.UpsertExperiment(e)
}

// appendSystemEvent 在任务事件流尾部追加一条 planner/status 事件（best-effort）。
//
// seq 取「当前事件数 + 1」，保证与运行时 emit 分配的 seq 单调不冲突。
func (p *Persister) appendSystemEvent(taskID, stage, msg string) {
	seq := 1
	if rows, err := p.repo.ListTaskEvents(taskID); err == nil {
		seq = len(rows) + 1
	}
	row := model.NewTaskEvent(taskID, seq, 0, "planner", "status", stage, msg,
		time.Now().UTC().Format(time.RFC3339))
	if err := p.repo.CreateTaskEvent(row); err != nil {
		log.Printf("警告：任务 %s 恢复事件落库失败（不影响恢复流程）: %v", taskID, err)
	}
}

// FinishTask 将任务置为终态并记录完成时间。
func (p *Persister) FinishTask(taskID, status string) error {
	return p.repo.FinishTask(taskID, status, time.Now().UTC())
}

// SaveTaskResult 保存任务执行结果摘要（基线/假设/改善率），供跨重启完整重建。
func (p *Persister) SaveTaskResult(taskID string, baseline, improvement map[string]float64, hypothesis string) error {
	return p.repo.SaveTaskResult(taskID, metricsToAny(baseline), metricsToAny(improvement), hypothesis)
}

// CreateTaskEvent 落库一条任务事件（Agent 事件流写穿，供回放 API 读取）。
//
// 满足 controlplane.eventStore 接口：Runner.emit 在推 SSE 前调用它。
// 调用方（emit）按 best-effort 处理返回值，落库失败不会让优化任务失败。
func (p *Persister) CreateTaskEvent(row *model.TaskEvent) error {
	return p.repo.CreateTaskEvent(row)
}

// SaveOutcome 落库任务产物：每个候选 → Candidate + Evaluation + Experiment
// （对齐《核心数据模型》§4.4 / §5.1 / §5.3），外加任务级的跳过记录（N45）。
//
// 全部走 upsert：任务重跑或补偿重写时不会因主键冲突失败，也不会产生重复行。
// 实验行用确定性 ID（"exp_"+候选ID）保证「一个候选一次实验」幂等。
func (p *Persister) SaveOutcome(taskID string, report *optimizer.Report) error {
	if report == nil {
		return nil
	}
	// 跳过记录（N45）。**先写**：它比逐候选行更能解释「报告里为什么少了几个人」，
	// 而逐候选写入若中途失败，SkipRecords 至少已经落库，任务详情仍能读出缺口。
	//
	// report.Skips == nil ⇒ 传 nil ⇒ 落 SQL NULL ⇒ 历史路径读成 not_persisted。
	// report.Skips == [] ⇒ 落 jsonb [] ⇒ 读成「记录过、没跳过」。
	// 两者结论相反，所以这里不做任何「nil 归一化成空切片」的便利处理。
	var skipRecs []model.SkipRecordRecord
	if report.Skips != nil {
		skipRecs = skipRecordsToModel(report.Skips)
	}
	if err := p.repo.SaveTaskSkips(taskID, skipRecs); err != nil {
		return fmt.Errorf("跳过记录落库失败: %w", err)
	}
	for _, ec := range report.Candidates {
		if ec == nil || ec.Candidate == nil || ec.Evaluation == nil {
			continue
		}
		cType := "parameter"
		if _, ok := ec.Candidate.Config["source_patch"]; ok {
			cType = "source"
		}
		c := model.NewCandidate(taskID, cType, ec.Candidate.Config)
		c.ID = ec.Candidate.ID
		c.ParentCandidateID = ec.Candidate.ParentID
		c.Status = ec.Evaluation.Classification
		if err := p.repo.UpsertCandidate(c); err != nil {
			return fmt.Errorf("候选落库失败: %w", err)
		}

		ev := model.NewEvaluation(taskID, ec.Candidate.ID)
		ev.EvaluationStatus = ec.Evaluation.Classification
		// correctness_result 必须带上 reason：只有 {"passed": false} 时，UI 上除了
		// 「候选无效」再也看不到任何信息，排查只能靠人工复跑（真实事故的定位成本就在这里）。
		correctness := map[string]interface{}{"passed": ec.Evaluation.Correctness}
		if reason := strings.TrimSpace(ec.Evaluation.Reason); reason != "" {
			correctness["reason"] = reason
			// 分类为 VALID 时 Reason **不是失败原因**，而是统计判定的补充说明
			// （例如「统计显著退化 0.5%，未达最小实际效应 5%，不判退化」，见 optimizer.DEC-013）。
			// 用 reason_kind 把它们区分开：否则 UI 会把一条统计说明显示在「正确性」区块下，
			// 让人误以为候选算错了。字段是附加的，旧读法（只看 reason）行为不变。
			if ec.Evaluation.Classification == optimizer.ClassValid {
				correctness["reason_kind"] = "statistical_note"
			}
		}
		ev.CorrectnessResult = correctness
		ev.PerformanceResult = metricsToAny(ec.Evaluation.Metrics)
		// 资格落库（T05）。**空也写非 nil 空切片**：JSONB 里 `[]` 表示
		// 「记录过、确实没有资格问题」，而 NULL 表示「这行没记录」（T05 之前的旧行）。
		// 两者结论相反，所以这里必须显式 make 而不是留 nil。
		ev.Qualifications = qualificationsToRecords(ec.Qualifications)
		ev.ParetoStatus = ec.Evaluation.Classification
		if err := p.repo.Create(ev); err != nil {
			return fmt.Errorf("评价落库失败: %w", err)
		}

		if err := p.repo.UpsertExperiment(experimentFromEvaluation(taskID, ec)); err != nil {
			return fmt.Errorf("实验落库失败: %w", err)
		}
	}
	return nil
}

func candidateExperimentID(candidateID string) string { return "exp_" + candidateID }

// experimentFromEvaluation 由「候选 + 评价」构造一次实验记录（一个候选 → 一次实验）。
//
// 运行期 runner 只拿到最终 report（observer 事件是纯文本，不含结构化候选），
// 故实验行的 started_at/completed_at 都以任务完成时刻为准，execution_summary 存指标摘要。
func experimentFromEvaluation(taskID string, ec *optimizer.EvaluatedCandidate) *model.Experiment {
	exp := model.NewExperiment(taskID, ec.Candidate.ID, nil, nil)
	exp.ID = candidateExperimentID(ec.Candidate.ID)
	exp.Status = ec.Evaluation.Classification
	now := time.Now().UTC()
	exp.StartedAt = &now
	exp.CompletedAt = &now
	exp.ExecutionSummary = map[string]interface{}{
		"metrics":     metricsToAny(ec.Evaluation.Metrics),
		"correctness": ec.Evaluation.Correctness,
		"config":      ec.Candidate.Config,
	}
	return exp
}

// ---- 幂等 ensure 方法（固定 ID，先查后建）----

// EnsureAdapter 幂等注册适配器（固定 ID "adp_"+name），供治理工作台展示真实注册信息。
//
// Deprecated: P1 起改用 adapter_registry 表与 AdapterService（统一数据源为内存 adapter.Registry）。
// 该方法保留以兼容旧 adapters 表与既有测试，勿再从 main.go 调用。
func (p *Persister) EnsureAdapter(name, adapterType, version, sdkVersion string) error {
	id := "adp_" + name
	if _, err := p.repo.GetAdapter(id); err == nil {
		return nil
	}
	a := model.NewAdapter(name, adapterType, version, sdkVersion)
	a.ID = id
	return p.repo.Create(a)
}

func (p *Persister) ensureOrganization() error {
	if _, err := p.repo.GetOrganization(defaultOrgID); err == nil {
		return nil
	}
	org := model.NewOrganization("默认组织")
	org.ID = defaultOrgID
	return p.repo.Create(org)
}

func (p *Persister) ensureProject() error {
	if _, err := p.repo.GetProject(defaultProjectID); err == nil {
		return nil
	}
	prj := model.NewProject(defaultOrgID, "默认项目")
	prj.ID = defaultProjectID
	return p.repo.Create(prj)
}

func (p *Persister) ensureProgram(programID, name, programType, sourceType string) (*model.Program, error) {
	id := "prg_" + programID
	if prg, err := p.repo.GetProgram(id); err == nil {
		if prg.RegistryKey != programID {
			if prg.RegistryKey != "" || prg.OrganizationID != defaultOrgID || prg.ProjectID != defaultProjectID {
				return nil, fmt.Errorf("%w: program row %s is already owned by %v", errTaskObjectConflict, id, prg.ObjectRef())
			}
			if err := p.repo.BindRegistryKey(id, programID); err != nil {
				return nil, fmt.Errorf("%w: cannot bind program %s to %s: %w", errTaskObjectConflict, id, programID, err)
			}
			prg.RegistryKey = programID
		}
		return prg, nil
	}
	prg := model.NewProgram(defaultOrgID, defaultProjectID, name, programType, sourceType)
	prg.ID = id
	prg.RegistryKey = programID
	prg.Status = "READY"
	if err := p.repo.Create(prg); err != nil {
		// Distinguish a duplicate logical identity from the optional store
		// being unavailable. A different owner must also block in-memory runs.
		if owner, lookupErr := p.repo.GetProgramByObject(prg.ObjectRef()); lookupErr == nil {
			if owner.ID == id {
				return owner, nil
			}
			return nil, fmt.Errorf("%w: object %v belongs to program row %s", errTaskObjectConflict, prg.ObjectRef(), owner.ID)
		}
		return nil, err
	}
	return prg, nil
}

func (p *Persister) ensureVersion(programID, key string) (*model.ProgramVersion, error) {
	id := "pvr_" + key
	if ver, err := p.repo.GetProgramVersion(id); err == nil {
		return ver, nil
	}
	ver := model.NewProgramVersion(programID)
	ver.ID = id
	ver.VersionName = "v1"
	if err := p.repo.Create(ver); err != nil {
		return nil, err
	}
	return ver, nil
}

func (p *Persister) ensureWorkload(programID, key string) (*model.Workload, error) {
	id := "wl_" + key
	if wl, err := p.repo.GetWorkload(id); err == nil {
		return wl, nil
	}
	wl := model.NewWorkload(programID, "默认负载", "synthetic", map[string]interface{}{"reproducible": true})
	wl.ID = id
	wl.Object = model.ProgramObject(key)
	if err := p.repo.Create(wl); err != nil {
		return nil, err
	}
	return wl, nil
}

func (p *Persister) ensureContract(programID, key string) (*model.CorrectnessContract, error) {
	id := "cc_" + key
	if cc, err := p.repo.GetContract(id); err == nil {
		return cc, nil
	}
	cc := model.NewContract(programID, "默认正确性契约", "1.0", map[string]interface{}{"mandatory": true})
	cc.ID = id
	if err := p.repo.Create(cc); err != nil {
		return nil, err
	}
	return cc, nil
}

// SaveBuildSpec 保存程序的构建/测试/验证/部署契约（含多检查项正确性契约，D03 §3.3 + D06 §4.6）。
// 幂等：先确保程序资源存在，再落库。spec 为 nil 时清空契约。
//
// programType / sourceType 由调用方从程序声明里取（Registry.ProgramType / SourceType）：
// 本包不再自带「内置程序元数据查询」（原 programMeta 只认内置程序，用户程序永远是空值，
// 见 p1b-design §2.2）。
func (p *Persister) SaveBuildSpec(programID, name, programType, sourceType string, spec *adapter.BuildSpec) error {
	prg, err := p.ensureProgram(programID, name, programType, sourceType)
	if err != nil {
		return err
	}
	return p.repo.SaveProgramBuildSpec(prg.ID, buildSpecToAny(spec))
}

// LoadBuildSpec 读取程序的构建/测试/验证/部署契约；无契约或程序不存在时返回 nil。
func (p *Persister) LoadBuildSpec(programID string) (*adapter.BuildSpec, error) {
	m, err := p.repo.GetProgramBuildSpec("prg_" + programID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if len(m) == 0 {
		return nil, nil
	}
	return buildSpecFromAny(m), nil
}

// buildSpecToAny 将契约序列化为 JSONB 友好的 map（保留 Checks 多检查项）。
func buildSpecToAny(spec *adapter.BuildSpec) map[string]interface{} {
	if spec == nil {
		return nil
	}
	b, _ := json.Marshal(spec)
	var m map[string]interface{}
	_ = json.Unmarshal(b, &m)
	return m
}

// buildSpecFromAny 从 JSONB map 反序列化契约。
func buildSpecFromAny(m map[string]interface{}) *adapter.BuildSpec {
	b, _ := json.Marshal(m)
	var s adapter.BuildSpec
	_ = json.Unmarshal(b, &s)
	return &s
}

// ---- 历史加载（跨重启可查）----

// loadCandidates 从 DB 加载任务的候选 + 评价，重建 Candidate DTO。
func (p *Persister) loadCandidates(taskID string) []Candidate {
	cands, _ := p.repo.ListCandidates(taskID)
	out := make([]Candidate, 0, len(cands))
	for _, c := range cands {
		dto := Candidate{
			CandidateID:    c.ID,
			ParentID:       c.ParentCandidateID,
			Config:         c.Configuration,
			Classification: c.Status,
			Metrics:        map[string]float64{},
		}
		// 没有评价行 = 资格同样「没记录」：不能因为在循环外就落成"无问题"。
		dto.QualificationsStatus = QualificationsNotPersisted
		if evs, err := p.repo.ListEvaluations(c.ID); err == nil {
			for _, ev := range evs {
				dto.Classification = ev.EvaluationStatus
				dto.Metrics = metricsFromAny(ev.PerformanceResult)
				dto.Correctness = boolFromAny(ev.CorrectnessResult["passed"])
				dto.Reason, _ = ev.CorrectnessResult["reason"].(string)
				// 资格（T05）：nil 与 [] 结论相反，必须分开表达。
				//
				//	nil ⇒ 该行写于 T05 之前 ⇒ "不知道"（not_persisted）
				//	[]  ⇒ 记录过、确实无问题 ⇒ "recorded"
				//
				// 不允许把 nil 当成 [] —— 那是给未记录的事实盖章。
				if ev.Qualifications == nil {
					dto.QualificationsStatus = QualificationsNotPersisted
				} else {
					dto.QualificationsStatus = QualificationsRecorded
					dto.Qualifications = qualificationsFromRecords(ev.Qualifications)
				}
				break // 取最新一条评价
			}
		}
		out = append(out, dto)
	}
	return out
}

// ListHistoricalTasks 返回 DB 中的历史任务摘要（按创建时间倒序，含候选与 Pareto）。
func (p *Persister) ListHistoricalTasks() ([]Task, error) {
	list, err := p.repo.ListAllTasks()
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(list))
	for _, t := range list {
		task := Task{
			TaskID:      t.ID,
			ProgramID:   t.ProgramID,
			Object:      &t.Object,
			ProgramName: t.TaskName,
			Status:      t.Status,
			StartedAt:   t.CreatedAt.Format(time.RFC3339),
		}
		if t.CompletedAt != nil {
			task.FinishedAt = t.CompletedAt.Format(time.RFC3339)
		}
		if g, err := p.repo.GetGoal(t.GoalID); err == nil {
			task.Goal = goalFromModel(g)
		}
		task.Baseline = metricsFromAny(t.BaselineMetrics)
		task.Hypothesis = t.Hypothesis
		task.Candidates = p.loadCandidates(t.ID)
		task.Report = buildReportFromTask(task, metricsFromAny(t.Improvement), t.SkipRecords)
		out = append(out, task)
	}
	return out, nil
}

// buildReportFromTask 从任务 DTO 重建 Report（改善率 + Pareto 前沿 + 分类计数 + 跳过记录）。
//
// # 为什么要多一个 skips 参数而不是从 task.Candidates 反推
//
// 被跳过的候选**没有候选行**（它连测量都没进）。所以历史路径上「少了几个候选」
// 这件事，除了落库的跳过列之外没有任何证据来源。
//
// # nil 与 [] 必须分开表达（设计 R4）
//
//	skips == nil  ⇒ SkipsStatus = not_persisted（"不知道"）
//	skips == []   ⇒ SkipsStatus = recorded      （"核对过、没跳过"）
//
// 这条区分与 T05 的 QualificationsStatus 是同一个教训：**被折叠掉的区分等于没有区分**。
// 历史任务的旧行 NULL 若被读成「没有跳过」，用户会得出「报告里不少候选」的错误结论 ——
// 而真因是他那份报告根本没记录过这件事。
func buildReportFromTask(task Task, improvement map[string]float64, skips []model.SkipRecordRecord) *Report {
	report := &Report{
		Goal:                task.Goal,
		Baseline:            task.Baseline,
		Candidates:          task.Candidates,
		Improvement:         improvement,
		ClassificationCount: map[string]int{},
		ParetoFront:         []Candidate{},
	}
	for _, c := range task.Candidates {
		report.ClassificationCount[c.Classification]++
		if c.Classification == "PARETO_OPTIMAL" {
			report.ParetoFront = append(report.ParetoFront, c)
		}
	}
	if skips == nil {
		attachSkipFields(report, nil, SkipsNotPersisted)
	} else {
		attachSkipFields(report, skipRecordsFromModel(skips), SkipsRecorded)
	}
	return report
}

// GetHistoricalTask 从 DB 重建单个任务的完整 DTO（含候选/评价）。
func (p *Persister) GetHistoricalTask(taskID string) (*Task, error) {
	t, err := p.repo.GetTask(taskID)
	if err != nil {
		return nil, err
	}
	// 迁移前的老任务行这 4 列都是 0（0 = 未配置 → 默认值）。直接把 0 透出去会让页面
	// 显示「每轮 0~0 个候选」，而实际跑的是默认区间 —— 所以回填时归一化一次。
	limits := optimizer.GenerationLimits{
		CandidatesPerRoundMin: t.CandidatesPerRoundMin,
		CandidatesPerRoundMax: t.CandidatesPerRoundMax,
		HypothesesMin:         t.HypothesesMin,
		HypothesesMax:         t.HypothesesMax,
	}.Normalized()
	task := &Task{
		TaskID:      t.ID,
		ProgramID:   t.ProgramID,
		Object:      &t.Object,
		ProgramName: t.TaskName,
		Status:      t.Status,
		StartedAt:   t.CreatedAt.Format(time.RFC3339),
		// 运行参数必须回填：Rerun / ResumeTask 都靠历史任务重建请求，
		// 缺了这几项，「重跑」会变成「用默认参数重跑」还假装是同一个任务。
		SearchStrategy:   t.SearchStrategy,
		Rounds:           t.Rounds,
		GenerationLimits: &limits,
	}
	if len(t.FrozenVerification) != 0 {
		var frozen adapter.FrozenContract
		if err := json.Unmarshal(t.FrozenVerification, &frozen); err != nil {
			return nil, fmt.Errorf("invalid persisted task verification: %w", err)
		}
		if frozen.Verification == nil {
			return nil, fmt.Errorf("persisted task verification missing")
		}
		if err := frozen.CheckVerification(); err != nil {
			return nil, err
		}
		task.verificationHash = frozen.VerificationHash
	}
	if t.CompletedAt != nil {
		task.FinishedAt = t.CompletedAt.Format(time.RFC3339)
	}
	if g, err := p.repo.GetGoal(t.GoalID); err == nil {
		task.Goal = goalFromModel(g)
	}
	task.Baseline = metricsFromAny(t.BaselineMetrics)
	task.Hypothesis = t.Hypothesis
	task.Candidates = p.loadCandidates(t.ID)
	task.Report = buildReportFromTask(*task, metricsFromAny(t.Improvement), t.SkipRecords)
	return task, nil
}

// goalFromModel 从 model.OptimizationGoal 重建 Goal DTO。
func goalFromModel(g *model.OptimizationGoal) Goal {
	goal := Goal{Object: &g.Object, Minimize: []string{}, Constraints: []Constraint{}}
	if g.ObjectiveSchema != nil {
		if mm, ok := g.ObjectiveSchema["minimize"].([]interface{}); ok {
			for _, m := range mm {
				goal.Minimize = append(goal.Minimize, fmt.Sprint(m))
			}
		}
	}
	if g.ConstraintSchema != nil {
		if cs, ok := g.ConstraintSchema["constraints"].([]interface{}); ok {
			for _, c := range cs {
				cm, _ := c.(map[string]interface{})
				goal.Constraints = append(goal.Constraints, Constraint{
					Metric:   fmt.Sprint(cm["metric"]),
					Operator: fmt.Sprint(cm["operator"]),
					Value:    anyToFloat(cm["value"]),
				})
			}
		}
	}
	if g.SearchBudget != nil {
		if n, ok := g.SearchBudget["max_experiments"].(float64); ok {
			goal.MaxExperiments = int(n)
		}
	}
	return goal
}

func metricsFromAny(m map[string]interface{}) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = anyToFloat(v)
	}
	return out
}

func anyToFloat(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func boolFromAny(v interface{}) bool {
	b, _ := v.(bool)
	return b
}

// ---- 辅助 ----

func constraintsToAny(cs []Constraint) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(cs))
	for _, c := range cs {
		out = append(out, map[string]interface{}{
			"metric": c.Metric, "operator": c.Operator, "value": c.Value,
		})
	}
	return out
}

func metricsToAny(m map[string]float64) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func nowID() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

// ---- MetaIteration（Meta 自动进化迭代历史）----

// CreateMetaIteration 落库一条 Meta 迭代记录（供 MetaService 每轮结束时写入）。
func (p *Persister) CreateMetaIteration(row *model.MetaIteration) error {
	return p.repo.CreateMetaIteration(row)
}

// ListMetaIterations 返回最近的 Meta 迭代记录（按开始时间倒序，limit<=0 时取默认 20 条）。
func (p *Persister) ListMetaIterations(limit int) ([]model.MetaIteration, error) {
	return p.repo.ListMetaIterations(limit)
}

// GetLatestMetaIteration 返回最近一条 Meta 迭代记录（无记录返回 store.ErrNotFound）。
func (p *Persister) GetLatestMetaIteration() (*model.MetaIteration, error) {
	return p.repo.GetLatestMetaIteration()
}
