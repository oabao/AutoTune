package controlplane

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// newAdapterTestRouter 构造仅注册 GET /adapters/:id 的最小路由（无 DB，纯内存）。
//
// 用桩集合：本文件验的是「处理器能按 ID 返回 DTO / 未知 ID 返回 404」，
// 与哪个真实产品被查无关（p1b-design §3.7）。
func newAdapterTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	svc := newStubAdapterService(t)
	r.GET("/api/v1/adapters/:id", GetAdapterHandler(svc))
	return r
}

func TestGetAdapterHandlerOK(t *testing.T) {
	r := newAdapterTestRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/adapters/go-adapter", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d，body=%s", w.Code, w.Body.String())
	}
	var info AdapterInfo
	if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil {
		t.Fatalf("响应体解析失败: %v", err)
	}
	if info.AdapterID != "go-adapter" {
		t.Fatalf("adapter_id 应为 go-adapter，实际 %s", info.AdapterID)
	}
}

func TestGetAdapterHandlerNotFound(t *testing.T) {
	r := newAdapterTestRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/adapters/nope", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("期望 404，实际 %d，body=%s", w.Code, w.Body.String())
	}
}
