package controlplane

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/artifact"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// 候选「采纳」状态枚举（真实来源，非猜测）：
//   - statusAccepted：internal/statemachine/statemachine.go:69 中候选终态转换
//     `add(EntityCandidate, "EVALUATING", "ACCEPTED")`，即人工/流程显式采纳。
//   - statusApproved：internal/optimizer/evaluator.go:16 `ClassApproved = "APPROVED"`，
//     即评价流程给出的「可采纳」分类。
//   - statusPareto：internal/optimizer/evaluator.go:13 `ClassParetoOptimal`，非支配最优集合。
//
// 注意：Candidate.Status 落库值实际由 Persister.SaveOutcome 写成评价分类
// （见 internal/controlplane/persist.go:120 `c.Status = ec.Evaluation.Classification`），
// 因此既要兼容状态机枚举 ACCEPTED，也要兼容评价分类 APPROVED / PARETO_OPTIMAL。
const (
	statusAccepted = "ACCEPTED"
	statusApproved = optimizer.ClassApproved
	statusPareto   = optimizer.ClassParetoOptimal
)

// rejectedStatuses 是明确不可作为最终方案的候选状态（未通过正确性/约束/性能门禁）。
var rejectedStatuses = map[string]bool{
	optimizer.ClassInvalid:    true, // 正确性校验失败
	optimizer.ClassInfeasible: true, // 硬约束不满足
	optimizer.ClassRegression: true, // 性能明显退化
}

// 采纳判定口径（写入 selection_reason，供前端展示可解释性）。
const (
	reasonAccepted   = "显式采纳候选（状态 ACCEPTED/APPROVED）"
	reasonPareto     = "Pareto 最优候选（同级按改善幅度取最优）"
	reasonBestGain   = "未显式采纳，退化为改善幅度最大的有效候选"
	reasonNoMinimize = "目标未声明最小化指标，按候选创建顺序取最新"
)

// ErrNoAdoptedCandidate 表示任务还没有可作为「最终方案」导出的候选。
var ErrNoAdoptedCandidate = errors.New("暂无采纳候选")

// ErrNoPatch 表示采纳候选没有源码补丁（配置类候选天然无 patch）。
var ErrNoPatch = errors.New("该候选没有源码补丁")

// FinalCandidate 是「最终方案」的采纳候选摘要 + 完整配置（可下载）。
//
// JSON 字段即最终配置文件内容（`config` 为可直接应用的完整参数），
// 其余字段用于前端「最终方案」卡片展示与可解释性（为何选它）。
type FinalCandidate struct {
	TaskID          string                 `json:"task_id"`
	CandidateID     string                 `json:"candidate_id"`
	CandidateName   string                 `json:"candidate_name"`
	CandidateType   string                 `json:"candidate_type"`
	Status          string                 `json:"status"`
	SelectionReason string                 `json:"selection_reason"`
	Improvement     map[string]float64     `json:"improvement"`
	ImprovementAvg  *float64               `json:"improvement_avg,omitempty"`
	Baseline        map[string]float64     `json:"baseline"`
	Metrics         map[string]float64     `json:"metrics"`
	HasPatch        bool                   `json:"has_patch"`
	CandidateCount  int                    `json:"candidate_count"`
	Config          map[string]interface{} `json:"config"`
}

// finalCandidateView 是选择算法所需的候选只读视图（由 DB 行组装，便于纯函数测试）。
type finalCandidateView struct {
	ID          string
	Name        string
	Type        string
	Status      string
	Config      map[string]interface{}
	Metrics     map[string]float64
	Correctness bool
	CreatedAt   int64 // UnixNano，用于平局时「最早产生者优先」
	// 由 relativeImprovement 填充。
	improvement map[string]float64
	avgGain     float64
	hasGain     bool
}

// FinalReportHandler 提供「最终方案」查询与导出 API（配置 + 源码补丁）。
type FinalReportHandler struct {
	repo      *store.Repository
	artifacts *artifact.Manager
}

// NewFinalReportHandler 创建最终方案处理器。artifacts 可为 nil（此时 patch 仅回退到候选配置）。
func NewFinalReportHandler(repo *store.Repository, artifacts *artifact.Manager) *FinalReportHandler {
	return &FinalReportHandler{repo: repo, artifacts: artifacts}
}

// Register 把 API 注册到业务鉴权路由组（`/api/v1` + RequireAuth）。
func (h *FinalReportHandler) Register(api *gin.RouterGroup) {
	api.GET("/tasks/:id/final-config", h.FinalConfig)
	api.GET("/tasks/:id/final-patch", h.FinalPatch)
}

// finalResolution 是一次「最终方案」解析的完整结果。
type finalResolution struct {
	Task      *model.OptimizationTask
	Minimize  []string
	Baseline  map[string]float64
	Candidate *finalCandidateView
	Reason    string
	Total     int
}

// FinalConfig 返回采纳候选的完整配置 JSON（默认含元数据信封；`?raw=1` 仅返回配置本体）。
func (h *FinalReportHandler) FinalConfig(c *gin.Context) {
	taskID := c.Param("id")
	res, err := h.resolve(taskID)
	if err != nil {
		writeFinalError(c, err)
		return
	}
	patch, _ := h.readPatch(res.Candidate)
	final := FinalCandidate{
		TaskID:          taskID,
		CandidateID:     res.Candidate.ID,
		CandidateName:   res.Candidate.Name,
		CandidateType:   res.Candidate.Type,
		Status:          res.Candidate.Status,
		SelectionReason: res.Reason,
		Improvement:     nonNilMetrics(res.Candidate.improvement),
		Baseline:        nonNilMetrics(res.Baseline),
		Metrics:         nonNilMetrics(res.Candidate.Metrics),
		HasPatch:        len(patch) > 0,
		CandidateCount:  res.Total,
		Config:          nonNilConfig(res.Candidate.Config),
	}
	if res.Candidate.hasGain {
		avg := res.Candidate.avgGain
		final.ImprovementAvg = &avg
	}

	// raw=1：只输出可直接应用的配置本体（便于脚本消费），仍是下载响应。
	if raw := strings.ToLower(c.Query("raw")); raw == "1" || raw == "true" {
		h.writeDownload(c, "config-"+safeFileToken(taskID)+".json", final.Config)
		return
	}
	h.writeDownload(c, "final-config-"+safeFileToken(taskID)+".json", final)
}

// FinalPatch 返回采纳候选的源码 patch 文本（Artifact SOURCE，回退到候选配置里的 source_diff）。
func (h *FinalReportHandler) FinalPatch(c *gin.Context) {
	taskID := c.Param("id")
	res, err := h.resolve(taskID)
	if err != nil {
		writeFinalError(c, err)
		return
	}
	patch, err := h.readPatch(res.Candidate)
	if err != nil || len(patch) == 0 {
		c.JSON(http.StatusNotFound, gin.H{
			"error":          "采纳候选没有源码补丁（配置类候选无源码改动）",
			"code":           "NO_PATCH",
			"candidate_id":   res.Candidate.ID,
			"candidate_type": res.Candidate.Type,
		})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "final-"+safeFileToken(taskID)+".patch"))
	c.Data(http.StatusOK, "text/plain; charset=utf-8", patch)
}

// resolve 读取任务 / 目标 / 候选（含评价），确定采纳的候选。
func (h *FinalReportHandler) resolve(taskID string) (*finalResolution, error) {
	if h.repo == nil {
		return nil, ErrDBUnavailable
	}
	task, err := h.repo.GetTask(taskID)
	if err != nil {
		return nil, err // store.ErrNotFound / 底层错误由 writeFinalError 映射
	}

	minimize := []string{}
	if goal, err := h.repo.GetGoal(task.GoalID); err == nil && goal != nil {
		minimize = minimizeFromSchema(goal.ObjectiveSchema)
	}
	baseline := metricsToFloat(task.BaselineMetrics)

	cands, err := h.repo.ListCandidates(taskID)
	if err != nil {
		return nil, err
	}
	views := make([]*finalCandidateView, 0, len(cands))
	for i := range cands {
		views = append(views, h.candidateView(&cands[i]))
	}
	chosen, reason, err := selectFinalCandidate(views, baseline, minimize)
	if err != nil {
		return nil, err
	}
	return &finalResolution{
		Task:      task,
		Minimize:  minimize,
		Baseline:  baseline,
		Candidate: chosen,
		Reason:    reason,
		Total:     len(views),
	}, nil
}

// candidateView 把 DB 候选行（+ 最新一条评价）组装为只读视图。
//
// 状态取值口径与 Persister.loadCandidates 保持一致：有评价时以评价状态为准。
func (h *FinalReportHandler) candidateView(c *model.Candidate) *finalCandidateView {
	v := &finalCandidateView{
		ID:          c.ID,
		Name:        c.CandidateName,
		Type:        candidateTypeOf(c),
		Status:      c.Status,
		Config:      c.Configuration,
		Metrics:     map[string]float64{},
		Correctness: false,
		CreatedAt:   c.CreatedAt.UnixNano(),
	}
	if evs, err := h.repo.ListEvaluations(c.ID); err == nil && len(evs) > 0 {
		ev := evs[0] // 与 loadCandidates 一致：取第一条（最新写入）评价
		if ev.EvaluationStatus != "" {
			v.Status = ev.EvaluationStatus
		}
		v.Metrics = metricsToFloat(ev.PerformanceResult)
		v.Correctness = boolOf(ev.CorrectnessResult["passed"])
	}
	return v
}

// candidateTypeOf 归一到前端展示口径：parameter（配置）/ source（源码）。
//
// 落库时 CandidateType 已由 Persister.SaveOutcome 写成 parameter/source；
// 这里再兜底识别配置里带源码改动键的候选（历史数据可能只有配置键）。
func candidateTypeOf(c *model.Candidate) string {
	t := strings.ToLower(strings.TrimSpace(c.CandidateType))
	if t == "source" || t == "parameter" {
		return t
	}
	if _, ok := c.Configuration["source_patch"]; ok {
		return "source"
	}
	if _, ok := c.Configuration["source_diff"]; ok {
		return "source"
	}
	if t == "" {
		return "parameter"
	}
	return t
}

// selectFinalCandidate 是「采纳候选」判定核心（纯函数，便于单测覆盖各降级分支）。
//
// 判定优先级（每级内部按改善幅度降序，平局取更早创建者）：
//  1. 显式采纳：Status ∈ {ACCEPTED, APPROVED}；
//  2. Pareto 最优：Status == PARETO_OPTIMAL 且正确性通过；
//  3. 改善幅度最大：正确性通过且未被否决（INVALID/INFEASIBLE/REGRESSION）的候选。
//
// 无候选，或全部候选均被否决/缺评价数据时返回 ErrNoAdoptedCandidate（带原因文案）。
func selectFinalCandidate(views []*finalCandidateView, baseline map[string]float64, minimize []string) (*finalCandidateView, string, error) {
	if len(views) == 0 {
		return nil, "", fmt.Errorf("%w：该任务尚未产生任何候选", ErrNoAdoptedCandidate)
	}
	for _, v := range views {
		v.improvement, v.avgGain, v.hasGain = relativeImprovement(baseline, v.Metrics, minimize)
	}

	accepted := pickBest(filterViews(views, func(v *finalCandidateView) bool {
		return v.Status == statusAccepted || v.Status == statusApproved
	}))
	if accepted != nil {
		return accepted, reasonAccepted, nil
	}

	pareto := pickBest(filterViews(views, func(v *finalCandidateView) bool {
		return v.Status == statusPareto && v.Correctness
	}))
	if pareto != nil {
		return pareto, reasonPareto, nil
	}

	valid := pickBest(filterViews(views, func(v *finalCandidateView) bool {
		return v.Correctness && !rejectedStatuses[v.Status]
	}))
	if valid != nil {
		if len(minimize) == 0 {
			return valid, reasonNoMinimize, nil
		}
		return valid, reasonBestGain, nil
	}

	return nil, "", fmt.Errorf(
		"%w：共 %d 个候选，均未通过正确性校验或已被否决（INVALID/INFEASIBLE/REGRESSION），或缺少评价数据",
		ErrNoAdoptedCandidate, len(views))
}

// filterViews 按谓词过滤候选视图（保持入参顺序）。
func filterViews(views []*finalCandidateView, keep func(*finalCandidateView) bool) []*finalCandidateView {
	out := make([]*finalCandidateView, 0, len(views))
	for _, v := range views {
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}

// pickBest 在候选集合中取改善幅度最大者；平局取更早创建者（保证结果确定）。
// 全部候选都无改善数据时，退回「最新创建者」，保证不返回空。
func pickBest(views []*finalCandidateView) *finalCandidateView {
	if len(views) == 0 {
		return nil
	}
	sorted := make([]*finalCandidateView, len(views))
	copy(sorted, views)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.hasGain != b.hasGain {
			return a.hasGain // 有改善数据的优先
		}
		if a.hasGain && a.avgGain != b.avgGain {
			return a.avgGain > b.avgGain
		}
		return a.CreatedAt < b.CreatedAt
	})
	return sorted[0]
}

// relativeImprovement 计算候选相对基线的分指标改善率（正数 = 变好），并给出均值。
//
// minimize 为空时退化为「基线 ∩ 候选指标」交集；基线与候选指标均缺失时 ok=false。
func relativeImprovement(baseline, metrics map[string]float64, minimize []string) (map[string]float64, float64, bool) {
	keys := minimize
	if len(keys) == 0 {
		keys = make([]string, 0, len(metrics))
		for k := range metrics {
			if _, ok := baseline[k]; ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys) // 无 minimize 声明时按字典序，保证可复现
	}
	out := make(map[string]float64, len(keys))
	sum := 0.0
	for _, k := range keys {
		base, ok := baseline[k]
		if !ok || base == 0 {
			continue
		}
		cur, ok := metrics[k]
		if !ok {
			continue
		}
		gain := (base - cur) / base
		out[k] = gain
		sum += gain
	}
	if len(out) == 0 {
		return out, 0, false
	}
	return out, sum / float64(len(out)), true
}

// readPatch 读取采纳候选的源码 patch：优先 Artifact(SOURCE)，回退到配置里的 source_diff。
func (h *FinalReportHandler) readPatch(v *finalCandidateView) ([]byte, error) {
	if v == nil {
		return nil, ErrNoPatch
	}
	if h.artifacts != nil {
		for _, a := range h.artifacts.ListByCandidate(v.ID, artifact.ArtifactSource) {
			data, err := h.artifacts.Read(a.ID)
			if err != nil || len(strings.TrimSpace(string(data))) == 0 {
				continue
			}
			return data, nil
		}
	}
	if s, ok := v.Config["source_diff"].(string); ok && strings.TrimSpace(s) != "" {
		return []byte(s), nil
	}
	return nil, ErrNoPatch
}

// writeDownload 以附件形式输出 JSON（浏览器直接下载）。
func (h *FinalReportHandler) writeDownload(c *gin.Context, filename string, payload interface{}) {
	body, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "序列化失败: " + err.Error()})
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

// writeFinalError 把解析错误映射为统一错误体（前端据 code 给出明确提示）。
func writeFinalError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrDBUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用", "code": "DB_UNAVAILABLE"})
	case errors.Is(err, store.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "任务不存在", "code": "TASK_NOT_FOUND"})
	case errors.Is(err, ErrNoAdoptedCandidate):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "NO_ADOPTED_CANDIDATE"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "code": "INTERNAL"})
	}
}

// minimizeFromSchema 从 goal.objective_schema 解析 minimize 指标名列表。
func minimizeFromSchema(schema map[string]interface{}) []string {
	out := []string{}
	if schema == nil {
		return out
	}
	switch mm := schema["minimize"].(type) {
	case []interface{}:
		for _, m := range mm {
			if s, ok := m.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case []string:
		for _, s := range mm {
			if s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// metricsToFloat 把 JSONB map 归一为 float64 map（JSONB 数字反序列化为 float64）。
func metricsToFloat(m map[string]interface{}) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = floatOf(v)
	}
	return out
}

// floatOf 把任意数值型 JSON 值转为 float64（非数值返回 0）。
func floatOf(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0
		}
		return f
	default:
		return 0
	}
}

// boolOf 把任意 JSON 值转为 bool（仅 true 与 "true" 视为真）。
func boolOf(v interface{}) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(b, "true")
	default:
		return false
	}
}

// nonNilMetrics 保证 JSON 输出为 {} 而非 null（前端不必判空）。
func nonNilMetrics(m map[string]float64) map[string]float64 {
	if m == nil {
		return map[string]float64{}
	}
	return m
}

// nonNilConfig 保证配置字段为 {} 而非 null。
func nonNilConfig(c map[string]interface{}) map[string]interface{} {
	if c == nil {
		return map[string]interface{}{}
	}
	return c
}

// safeFileToken 把任务 ID 净化为安全的下载文件名片段（仅保留字母数字与 ._-）。
func safeFileToken(s string) string {
	if s == "" {
		return "task"
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}
