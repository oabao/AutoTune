package controlplane

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/auth"
	"rsi-platform/internal/store"
)

func newTestRouter(t *testing.T) (*gin.Engine, *auth.Signer) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	h := NewHandler(NewService(repo), repo)
	signer := newTestSigner(t)
	return SetupRouter(h, repo, signer), signer
}

func doJSON(r *gin.Engine, signer *auth.Signer, method, path string, body interface{}) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	token, _, _ := signer.Issue("usr_test", "project_owner", "org_test")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCreateOrganizationAPI(t *testing.T) {
	r, signer := newTestRouter(t)
	w := doJSON(r, signer, "POST", "/api/v1/organizations", map[string]string{"name": "数据平台部"})
	if w.Code != http.StatusCreated {
		t.Fatalf("期望 201，实际 %d，body=%s", w.Code, w.Body.String())
	}
}

func TestCreateTaskWithoutGoalReturns400(t *testing.T) {
	r, signer := newTestRouter(t)
	// 建 org/project/program/workload/contract，缺 goal
	orgW := doJSON(r, signer, "POST", "/api/v1/organizations", map[string]string{"name": "org"})
	var org map[string]interface{}
	_ = json.Unmarshal(orgW.Body.Bytes(), &org)
	prjW := doJSON(r, signer, "POST", "/api/v1/projects", map[string]string{
		"organization_id": org["id"].(string), "name": "项目"})
	var prj map[string]interface{}
	_ = json.Unmarshal(prjW.Body.Bytes(), &prj)
	prgW := doJSON(r, signer, "POST", "/api/v1/programs", map[string]string{
		"organization_id": org["id"].(string), "project_id": prj["id"].(string),
		"name": "transactions-agg", "program_type": "batch", "source_type": "git"})
	var prg map[string]interface{}
	_ = json.Unmarshal(prgW.Body.Bytes(), &prg)

	doJSON(r, signer, "POST", "/api/v1/workloads", map[string]interface{}{
		"program_id": prg["id"].(string), "name": "w", "workload_type": "synthetic"})
	doJSON(r, signer, "POST", "/api/v1/contracts", map[string]interface{}{
		"program_id": prg["id"].(string), "name": "c", "contract_version": "1.0"})

	w := doJSON(r, signer, "POST", "/api/v1/tasks", map[string]string{
		"program_id": prg["id"].(string), "task_name": "任务"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("缺 Goal 应返回 400，实际 %d，body=%s", w.Code, w.Body.String())
	}
}

func TestFullJourneyViaAPI(t *testing.T) {
	r, signer := newTestRouter(t)
	org := doJSON(r, signer, "POST", "/api/v1/organizations", map[string]string{"name": "org"})
	var orgM map[string]interface{}
	_ = json.Unmarshal(org.Body.Bytes(), &orgM)

	prj := doJSON(r, signer, "POST", "/api/v1/projects", map[string]string{
		"organization_id": orgM["id"].(string), "name": "项目"})
	var prjM map[string]interface{}
	_ = json.Unmarshal(prj.Body.Bytes(), &prjM)

	prg := doJSON(r, signer, "POST", "/api/v1/programs", map[string]string{
		"organization_id": orgM["id"].(string), "project_id": prjM["id"].(string),
		"name": "transactions-agg", "program_type": "batch", "source_type": "git"})
	var prgM map[string]interface{}
	_ = json.Unmarshal(prg.Body.Bytes(), &prgM)

	doJSON(r, signer, "POST", "/api/v1/workloads", map[string]interface{}{
		"program_id": prgM["id"].(string), "name": "w", "workload_type": "synthetic"})
	doJSON(r, signer, "POST", "/api/v1/contracts", map[string]interface{}{
		"program_id": prgM["id"].(string), "name": "c", "contract_version": "1.0"})
	doJSON(r, signer, "POST", "/api/v1/goals", map[string]interface{}{
		"program_id": prgM["id"].(string), "goal_name": "g",
		"objective_schema": map[string]interface{}{"minimize": []string{"elapsed_ms"}}})

	w := doJSON(r, signer, "POST", "/api/v1/tasks", map[string]string{
		"program_id": prgM["id"].(string), "task_name": "调优任务"})
	if w.Code != http.StatusCreated {
		t.Fatalf("完整旅程应返回 201，实际 %d，body=%s", w.Code, w.Body.String())
	}
}
