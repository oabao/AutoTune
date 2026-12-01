package controlplane

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/artifact"
	"rsi-platform/internal/auth"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// finalTestEnv 是「最终方案」测试环境：真实 Repository + Artifact Manager + 业务鉴权路由。
type finalTestEnv struct {
	router    *gin.Engine
	signer    *auth.Signer
	repo      *store.Repository
	artifacts *artifact.Manager
}

// newFinalTestEnv 构造测试环境（依赖本地 PostgreSQL，未就绪则跳过）。
func newFinalTestEnv(t *testing.T) *finalTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过集成测试: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	am := artifact.NewManager(t.TempDir(), repo)
	signer := newTestSigner(t)

	r := gin.New()
	api := r.Group("/api/v1", RequireAuth(signer))
	NewFinalReportHandler(repo, am).Register(api)
	return &finalTestEnv{router: r, signer: signer, repo: repo, artifacts: am}
}

// get 发起带 Bearer token 的 GET 请求。
func (e *finalTestEnv) get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	token, _, err := e.signer.Issue("usr_final", "project_owner", "org_test")
	if err != nil {
		t.Fatalf("签发 token 失败: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	return w
}

// seedTask 落库一个任务 + 目标（含 minimize 与基线指标）。
func (e *finalTestEnv) seedTask(t *testing.T, taskID string, minimize []string, baseline map[string]float64) *model.OptimizationTask {
	t.Helper()
	obj := map[string]interface{}{}
	if minimize != nil {
		mm := make([]interface{}, 0, len(minimize))
		for _, m := range minimize {
			mm = append(mm, m)
		}
		obj["minimize"] = mm
	}
	goal := model.NewGoal("prg_t", "g", obj, nil, nil, nil)
	goal.ID = "goal_" + taskID
	if err := e.repo.Create(goal); err != nil {
		t.Fatalf("创建 goal 失败: %v", err)
	}

	task := model.NewTask("org_t", "prj_t", "prg_t", "pvr_t", goal.ID, "wl_t", "cc_t", "最终方案任务 "+taskID)
	task.ID = taskID
	task.Status = "COMPLETED"
	task.BaselineMetrics = map[string]interface{}{}
	for k, v := range baseline {
		task.BaselineMetrics[k] = v
	}
	if err := e.repo.Create(task); err != nil {
		t.Fatalf("创建 task 失败: %v", err)
	}
	return task
}

// candSpec 是测试候选的声明。
type candSpec struct {
	ID          string
	Name        string
	Type        string
	Status      string
	Config      map[string]interface{}
	Metrics     map[string]float64
	Correctness bool
	CreatedAt   time.Time
}

// seedCandidate 落库候选 + 一条评价（评价状态与候选状态一致）。
func (e *finalTestEnv) seedCandidate(t *testing.T, taskID string, s candSpec) {
	t.Helper()
	cfg := s.Config
	if cfg == nil {
		cfg = map[string]interface{}{}
	}
	createdAt := s.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	c := &model.Candidate{
		ID:                s.ID,
		TaskID:            taskID,
		CandidateType:     s.Type,
		CandidateName:     s.Name,
		Configuration:     cfg,
		DependencyChanges: map[string]interface{}{},
		BuildChanges:      map[string]interface{}{},
		Status:            s.Status,
		CreatedAt:         createdAt,
		Version:           1,
	}
	if err := e.repo.Create(c); err != nil {
		t.Fatalf("创建 candidate 失败: %v", err)
	}

	perf := map[string]interface{}{}
	for k, v := range s.Metrics {
		perf[k] = v
	}
	ev := model.NewEvaluation(taskID, s.ID)
	ev.ID = "eva_" + s.ID
	ev.EvaluationStatus = s.Status
	ev.CorrectnessResult = map[string]interface{}{"passed": s.Correctness}
	ev.PerformanceResult = perf
	ev.ParetoStatus = s.Status
	if err := e.repo.Create(ev); err != nil {
		t.Fatalf("创建 evaluation 失败: %v", err)
	}
}

// decodeBody 解析响应体为 map。
func decodeBody(t *testing.T, body []byte) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("响应体非 JSON: %v，body=%s", err, string(body))
	}
	return m
}

// TestFinalConfigWithAdoptedCandidate 场景一：有显式采纳（ACCEPTED）候选 → 返回其完整配置。
func TestFinalConfigWithAdoptedCandidate(t *testing.T) {
	env := newFinalTestEnv(t)
	taskID := "task_adopted"
	env.seedTask(t, taskID, []string{"cpu_seconds"}, map[string]float64{"cpu_seconds": 10})
	env.seedCandidate(t, taskID, candSpec{
		ID:          "cnd_acc",
		Name:        "workers=16",
		Type:        "parameter",
		Status:      "ACCEPTED",
		Config:      map[string]interface{}{"workers": 16.0, "size": 1000000.0},
		Metrics:     map[string]float64{"cpu_seconds": 8},
		Correctness: true,
	})
	// 另一个改善更大但未采纳的候选（验证显式采纳优先）。
	env.seedCandidate(t, taskID, candSpec{
		ID:          "cnd_val",
		Name:        "workers=32",
		Type:        "parameter",
		Status:      "VALID",
		Config:      map[string]interface{}{"workers": 32.0},
		Metrics:     map[string]float64{"cpu_seconds": 1},
		Correctness: true,
	})

	w := env.get(t, "/api/v1/tasks/"+taskID+"/final-config")
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", w.Code, w.Body.String())
	}
	disposition := w.Header().Get("Content-Disposition")
	if !strings.Contains(disposition, "attachment") || !strings.Contains(disposition, "final-config-"+taskID+".json") {
		t.Errorf("Content-Disposition 应带附件文件名，实际 %q", disposition)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type 应为 JSON，实际 %q", ct)
	}

	body := decodeBody(t, w.Body.Bytes())
	if body["candidate_id"] != "cnd_acc" {
		t.Errorf("应采纳显式 ACCEPTED 候选 cnd_acc，实际 %v", body["candidate_id"])
	}
	if body["candidate_name"] != "workers=16" {
		t.Errorf("候选名应为 workers=16，实际 %v", body["candidate_name"])
	}
	if body["candidate_type"] != "parameter" {
		t.Errorf("候选类型应为 parameter，实际 %v", body["candidate_type"])
	}
	if body["has_patch"] != false {
		t.Errorf("配置类候选 has_patch 应为 false，实际 %v", body["has_patch"])
	}
	if reason, _ := body["selection_reason"].(string); !strings.Contains(reason, "显式采纳") {
		t.Errorf("selection_reason 应说明显式采纳，实际 %q", reason)
	}
	avg, ok := body["improvement_avg"].(float64)
	if !ok || avg < 0.19 || avg > 0.21 {
		t.Errorf("改善幅度应约 0.2（10→8），实际 %v", body["improvement_avg"])
	}
	cfg, ok := body["config"].(map[string]interface{})
	if !ok {
		t.Fatalf("config 缺失或类型错误: %v", body["config"])
	}
	if cfg["workers"] != 16.0 {
		t.Errorf("config.workers 应为 16，实际 %v", cfg["workers"])
	}
	if body["candidate_count"] != 2.0 {
		t.Errorf("候选总数应为 2，实际 %v", body["candidate_count"])
	}

	// raw=1：仅返回配置本体（便于脚本直接应用）。
	raw := env.get(t, "/api/v1/tasks/"+taskID+"/final-config?raw=1")
	if raw.Code != http.StatusOK {
		t.Fatalf("raw=1 期望 200，实际 %d", raw.Code)
	}
	rawBody := decodeBody(t, raw.Body.Bytes())
	if _, hasMeta := rawBody["task_id"]; hasMeta {
		t.Errorf("raw=1 不应包含元数据字段，实际 %v", rawBody)
	}
	if rawBody["workers"] != 16.0 {
		t.Errorf("raw=1 应只含配置本体，实际 %v", rawBody)
	}
}

// TestFinalConfigNoAdoptedCandidate 场景二：任务没有任何候选 → 404 + 明确文案（不返回空对象）。
func TestFinalConfigNoAdoptedCandidate(t *testing.T) {
	env := newFinalTestEnv(t)
	taskID := "task_empty"
	env.seedTask(t, taskID, []string{"cpu_seconds"}, map[string]float64{"cpu_seconds": 10})

	w := env.get(t, "/api/v1/tasks/"+taskID+"/final-config")
	if w.Code != http.StatusNotFound {
		t.Fatalf("无候选期望 404，实际 %d，body=%s", w.Code, w.Body.String())
	}
	body := decodeBody(t, w.Body.Bytes())
	if body["code"] != "NO_ADOPTED_CANDIDATE" {
		t.Errorf("code 应为 NO_ADOPTED_CANDIDATE，实际 %v", body["code"])
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, "暂无采纳候选") {
		t.Errorf("应返回明确提示，实际 %q", msg)
	}

	// patch 端点同样给明确错误（不是空响应）。
	w = env.get(t, "/api/v1/tasks/"+taskID+"/final-patch")
	if w.Code != http.StatusNotFound {
		t.Fatalf("无候选 patch 期望 404，实际 %d", w.Code)
	}
}

// TestFinalConfigAllCandidatesRejected 场景二补充：候选全被正确性否决 → 仍 404 + 明确提示。
func TestFinalConfigAllCandidatesRejected(t *testing.T) {
	env := newFinalTestEnv(t)
	taskID := "task_rejected"
	env.seedTask(t, taskID, []string{"cpu_seconds"}, map[string]float64{"cpu_seconds": 10})
	env.seedCandidate(t, taskID, candSpec{
		ID: "cnd_invalid", Name: "坏配置", Type: "parameter", Status: "INVALID",
		Config: map[string]interface{}{"workers": 1.0}, Metrics: map[string]float64{"cpu_seconds": 1}, Correctness: false,
	})

	w := env.get(t, "/api/v1/tasks/"+taskID+"/final-config")
	if w.Code != http.StatusNotFound {
		t.Fatalf("全被否决期望 404，实际 %d，body=%s", w.Code, w.Body.String())
	}
	body := decodeBody(t, w.Body.Bytes())
	if body["code"] != "NO_ADOPTED_CANDIDATE" {
		t.Errorf("code 应为 NO_ADOPTED_CANDIDATE，实际 %v", body["code"])
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, "1 个候选") {
		t.Errorf("提示应含候选数量，实际 %q", msg)
	}
}

// TestFinalPatchWithoutSourceArtifact 场景三：采纳候选存在但没有 patch（无 Artifact 且无 source_diff）。
func TestFinalPatchWithoutSourceArtifact(t *testing.T) {
	env := newFinalTestEnv(t)
	taskID := "task_nopatch"
	env.seedTask(t, taskID, []string{"cpu_seconds"}, map[string]float64{"cpu_seconds": 10})
	env.seedCandidate(t, taskID, candSpec{
		ID: "cnd_src_nopatch", Name: "源码候选（未归档 diff）", Type: "source", Status: "ACCEPTED",
		Config:  map[string]interface{}{"source_patch": "sum", "rationale": "源码优化候选"},
		Metrics: map[string]float64{"cpu_seconds": 7}, Correctness: true,
	})

	w := env.get(t, "/api/v1/tasks/"+taskID+"/final-patch")
	if w.Code != http.StatusNotFound {
		t.Fatalf("无 patch 期望 404，实际 %d，body=%s", w.Code, w.Body.String())
	}
	body := decodeBody(t, w.Body.Bytes())
	if body["code"] != "NO_PATCH" {
		t.Errorf("code 应为 NO_PATCH，实际 %v", body["code"])
	}
	if body["candidate_id"] != "cnd_src_nopatch" {
		t.Errorf("应回带候选 ID，实际 %v", body["candidate_id"])
	}

	// final-config 应如实告知 has_patch=false，前端据此禁用下载按钮。
	cfgW := env.get(t, "/api/v1/tasks/"+taskID+"/final-config")
	if cfgW.Code != http.StatusOK {
		t.Fatalf("final-config 期望 200，实际 %d", cfgW.Code)
	}
	if got := decodeBody(t, cfgW.Body.Bytes())["has_patch"]; got != false {
		t.Errorf("has_patch 应为 false，实际 %v", got)
	}
}

// TestFinalPatchFromSourceArtifact 源码候选有 SOURCE Artifact → 返回 unified diff 文本附件。
func TestFinalPatchFromSourceArtifact(t *testing.T) {
	env := newFinalTestEnv(t)
	taskID := "task_patch"
	env.seedTask(t, taskID, []string{"cpu_seconds"}, map[string]float64{"cpu_seconds": 10})
	env.seedCandidate(t, taskID, candSpec{
		ID: "cnd_src", Name: "内联热点函数", Type: "source", Status: "ACCEPTED",
		Config:  map[string]interface{}{"source_patch": "sum", "source_diff": "diff --git a/demo.go b/demo.go\n+// fallback"},
		Metrics: map[string]float64{"cpu_seconds": 6}, Correctness: true,
	})

	// 归档 SOURCE Artifact（模拟 internal/agent/agent.go archiveBuildArtifacts 落盘）。
	patch := "diff --git a/demo.go b/demo.go\n--- a/demo.go\n+++ b/demo.go\n@@ -1 +1 @@\n-old\n+new\n"
	if _, err := env.artifacts.Save("source-cnd_src", "cnd_src", artifact.ArtifactSource, []byte(patch)); err != nil {
		t.Fatalf("保存 SOURCE Artifact 失败: %v", err)
	}

	w := env.get(t, "/api/v1/tasks/"+taskID+"/final-patch")
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Errorf("Content-Type 应为 text/plain，实际 %q", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "final-"+taskID+".patch") {
		t.Errorf("Content-Disposition 应带 .patch 文件名，实际 %q", cd)
	}
	if w.Body.String() != patch {
		t.Errorf("patch 内容应与 Artifact 一致，实际 %q", w.Body.String())
	}

	// 优先 Artifact：配置里虽有 source_diff 回退值，也应返回 Artifact 内容。
	cfgW := env.get(t, "/api/v1/tasks/"+taskID+"/final-config")
	if got := decodeBody(t, cfgW.Body.Bytes())["has_patch"]; got != true {
		t.Errorf("has_patch 应为 true，实际 %v", got)
	}
}

// TestFinalPatchFallsBackToSourceDiff 无 Artifact 时回退到候选配置里的 source_diff。
func TestFinalPatchFallsBackToSourceDiff(t *testing.T) {
	env := newFinalTestEnv(t)
	taskID := "task_patch_fallback"
	env.seedTask(t, taskID, []string{"cpu_seconds"}, map[string]float64{"cpu_seconds": 10})
	diff := "diff --git a/x.go b/x.go\n+// opt\n"
	env.seedCandidate(t, taskID, candSpec{
		ID: "cnd_src_fb", Name: "回退候选", Type: "source", Status: "ACCEPTED",
		Config:  map[string]interface{}{"source_patch": "x", "source_diff": diff},
		Metrics: map[string]float64{"cpu_seconds": 9}, Correctness: true,
	})

	w := env.get(t, "/api/v1/tasks/"+taskID+"/final-patch")
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", w.Code, w.Body.String())
	}
	if w.Body.String() != diff {
		t.Errorf("应回退到配置 source_diff，实际 %q", w.Body.String())
	}
}

// TestFinalConfigFallsBackToBestImprovement 无显式采纳时退化为「改善幅度最大的有效候选」。
func TestFinalConfigFallsBackToBestImprovement(t *testing.T) {
	env := newFinalTestEnv(t)
	taskID := "task_fallback"
	env.seedTask(t, taskID, []string{"cpu_seconds"}, map[string]float64{"cpu_seconds": 10})
	base := time.Now().UTC()
	env.seedCandidate(t, taskID, candSpec{
		ID: "cnd_dominated", Name: "被支配", Type: "parameter", Status: "DOMINATED",
		Config: map[string]interface{}{"workers": 8.0}, Metrics: map[string]float64{"cpu_seconds": 9},
		Correctness: true, CreatedAt: base,
	})
	env.seedCandidate(t, taskID, candSpec{
		ID: "cnd_pareto", Name: "Pareto 最优", Type: "parameter", Status: "PARETO_OPTIMAL",
		Config: map[string]interface{}{"workers": 16.0}, Metrics: map[string]float64{"cpu_seconds": 6},
		Correctness: true, CreatedAt: base.Add(time.Second),
	})
	env.seedCandidate(t, taskID, candSpec{
		ID: "cnd_gain_huge_invalid", Name: "改善巨大但正确性失败", Type: "parameter", Status: "INVALID",
		Config: map[string]interface{}{"workers": 64.0}, Metrics: map[string]float64{"cpu_seconds": 0.1},
		Correctness: false, CreatedAt: base.Add(2 * time.Second),
	})

	w := env.get(t, "/api/v1/tasks/"+taskID+"/final-config")
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", w.Code, w.Body.String())
	}
	body := decodeBody(t, w.Body.Bytes())
	if body["candidate_id"] != "cnd_pareto" {
		t.Errorf("应选 Pareto 最优候选，实际 %v", body["candidate_id"])
	}
	if reason, _ := body["selection_reason"].(string); !strings.Contains(reason, "Pareto") {
		t.Errorf("selection_reason 应说明 Pareto 最优，实际 %q", reason)
	}
}

// TestFinalConfigTaskNotFound 任务不存在 → 404 TASK_NOT_FOUND。
func TestFinalConfigTaskNotFound(t *testing.T) {
	env := newFinalTestEnv(t)
	w := env.get(t, "/api/v1/tasks/task_not_exist/final-config")
	if w.Code != http.StatusNotFound {
		t.Fatalf("期望 404，实际 %d", w.Code)
	}
	if code := decodeBody(t, w.Body.Bytes())["code"]; code != "TASK_NOT_FOUND" {
		t.Errorf("code 应为 TASK_NOT_FOUND，实际 %v", code)
	}
}

// TestFinalReportRequiresAuth 未认证 → 401（挂在业务鉴权组，匿名不可绕过）。
func TestFinalReportRequiresAuth(t *testing.T) {
	env := newFinalTestEnv(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/x/final-config", nil)
	w := httptest.NewRecorder()
	env.router.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("未认证期望 401，实际 %d", w.Code)
	}
}

// TestSelectFinalCandidatePure 纯函数级覆盖各降级分支（不依赖 DB）。
func TestSelectFinalCandidatePure(t *testing.T) {
	if _, _, err := selectFinalCandidate(nil, nil, nil); err == nil {
		t.Fatal("无候选应返回 ErrNoAdoptedCandidate")
	}

	baseline := map[string]float64{"cpu": 10}
	minimize := []string{"cpu"}
	mk := func(id, status string, cpu float64, ok bool, created int64) *finalCandidateView {
		return &finalCandidateView{
			ID: id, Status: status, Metrics: map[string]float64{"cpu": cpu},
			Correctness: ok, CreatedAt: created,
		}
	}

	// 1) ACCEPTED 优先于改善更大的 APPROVED 之外的其它状态。
	chosen, reason, err := selectFinalCandidate([]*finalCandidateView{
		mk("a", "VALID", 1, true, 1), mk("b", "ACCEPTED", 9, true, 2),
	}, baseline, minimize)
	if err != nil || chosen.ID != "b" || reason != reasonAccepted {
		t.Fatalf("应显式采纳 ACCEPTED 候选，实际 %+v / %q / %v", chosen, reason, err)
	}

	// 2) 无显式采纳时取 Pareto 且正确性通过者。
	chosen, reason, err = selectFinalCandidate([]*finalCandidateView{
		mk("a", "DOMINATED", 2, true, 1), mk("b", "PARETO_OPTIMAL", 5, true, 2),
	}, baseline, minimize)
	if err != nil || chosen.ID != "b" || reason != reasonPareto {
		t.Fatalf("应选 Pareto 最优，实际 %+v / %q / %v", chosen, reason, err)
	}

	// 3) 均为普通有效候选时取改善幅度最大者。
	chosen, reason, err = selectFinalCandidate([]*finalCandidateView{
		mk("a", "VALID", 9, true, 1), mk("b", "VALID", 5, true, 2),
	}, baseline, minimize)
	if err != nil || chosen.ID != "b" || reason != reasonBestGain {
		t.Fatalf("应取改善幅度最大者，实际 %+v / %q / %v", chosen, reason, err)
	}

	// 4) 只有被否决候选 → 错误。
	if _, _, err = selectFinalCandidate([]*finalCandidateView{
		mk("a", "INVALID", 1, false, 1), mk("b", "REGRESSION", 20, true, 2),
	}, baseline, minimize); err == nil {
		t.Fatal("全部被否决应返回 ErrNoAdoptedCandidate")
	}

	// 5) 目标未声明 minimize → 用指标交集，并给「按创建顺序」口径。
	chosen, reason, err = selectFinalCandidate([]*finalCandidateView{
		mk("a", "VALID", 9, true, 1),
	}, map[string]float64{"cpu": 10}, nil)
	if err != nil || chosen.ID != "a" || reason != reasonNoMinimize {
		t.Fatalf("无 minimize 时应可导出并标注口径，实际 %+v / %q / %v", chosen, reason, err)
	}
}

// TestRelativeImprovement 改善率计算：正数代表变好，基线缺失/为 0 时跳过。
func TestRelativeImprovement(t *testing.T) {
	got, avg, ok := relativeImprovement(
		map[string]float64{"a": 10, "b": 4, "zero": 0},
		map[string]float64{"a": 8, "b": 6, "zero": 1, "c": 3},
		[]string{"a", "b", "zero", "missing"},
	)
	if !ok {
		t.Fatal("应能计算出改善率")
	}
	if got["a"] != 0.2 {
		t.Errorf("a 改善率应为 0.2，实际 %v", got["a"])
	}
	if got["b"] != -0.5 {
		t.Errorf("b 改善率应为 -0.5，实际 %v", got["b"])
	}
	if _, exists := got["zero"]; exists {
		t.Errorf("基线为 0 的指标应跳过，实际 %v", got)
	}
	if avg != (0.2-0.5)/2 {
		t.Errorf("均值应为 -0.15，实际 %v", avg)
	}

	if _, _, ok := relativeImprovement(nil, map[string]float64{"a": 1}, []string{"a"}); ok {
		t.Error("无基线时不应声称有改善数据")
	}
}
