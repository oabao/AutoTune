package controlplanewiring

// 本文件是本包的本地测试辅助（跨包不可见，因此必须自带一份）。
//
// 为什么不从 internal/controlplane 复用：那些 helper（doProgramJSON / newProgramTestEnv /
// decodeProgramDTO）都是 `_test.go` 里的**未导出**符号，Go 包边界不可见。
// 只复制最小必要集，不做「两个包各演化一份」的重复：
//
//	doProgramJSON    10 行 gin helper —— 两个包都需要，必然重复（允许）
//	newWiringEnv     本包专用：注入了出厂程序声明（留侧的 newProgramTestEnv 刻意不注入）
//	decodeProgramDTO 响应体解析（与留侧同名同义）

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/controlplane"
)

// doProgramJSON 发起 JSON 请求并返回状态码 + 原始响应体。
func doProgramJSON(t *testing.T, r *gin.Engine, method, path string, body interface{}) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("编码请求体失败: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

// decodeProgramDTO 解析响应体为 Program DTO。
func decodeProgramDTO(t *testing.T, body []byte) controlplane.Program {
	t.Helper()
	var p controlplane.Program
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("解析 Program 响应失败: %v, body=%s", err, string(body))
	}
	return p
}

// newWiringEnv 构造「真实内置 Adapter + 全部出厂程序声明 + 纯内存 Handler + 路由」。
//
// 与留侧 newProgramTestEnv 的唯一差别：**注入 bootstrap.Programs()**。
// 本包断言的是真实出厂集合（含领域程序），因此必须注入；留侧断言的是
// 「内置程序数量 == builtinPrograms()」，刻意不注入。
func newWiringEnv(t *testing.T) (*controlplane.Registry, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	reg := controlplane.NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo",
		bootstrap.Builtins(), bootstrap.Programs()...)
	r := gin.New()
	controlplane.NewProgramHandler(reg, nil).Register(r)
	return reg, r
}
