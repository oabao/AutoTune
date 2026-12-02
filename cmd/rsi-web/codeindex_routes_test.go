package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/codeindex"
	"rsi-platform/internal/rbac"
)

// 本文件验证代码索引 HTTP API 的路由挂载、参数解析与错误码。

// newCodeIndexTestServer 造一个只挂代码索引路由的测试服务器（带管理员身份）。
func newCodeIndexTestServer(t *testing.T, root string) (*gin.Engine, *codeindex.Store) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	store := codeindex.NewStore()
	api := r.Group("/api/v1", func(c *gin.Context) {
		// 模拟 RequireAuth 写入的身份（RequirePermission 依赖 user_role）。
		c.Set("user_id", "u-1")
		c.Set("user_role", rbac.RoleOrgAdmin)
		c.Next()
	})
	mountCodeIndexRoutes(api, store, func(id string) bool { return id == "p1" })
	_ = root
	return r, store
}

// doJSON 发起一次请求并解码响应体。
func doJSON(t *testing.T, r *gin.Engine, method, path string, body interface{}) (int, map[string]interface{}) {
	t.Helper()
	var buf *bytes.Buffer
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("请求体序列化失败: %v", err)
		}
		buf = bytes.NewBuffer(raw)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var decoded map[string]interface{}
	if w.Body.Len() > 0 {
		_ = json.Unmarshal(w.Body.Bytes(), &decoded)
	}
	return w.Code, decoded
}

// writeRouteProject 造一个两文件 C++ 假项目。
func writeRouteProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"a.cpp": `int helper(int v) {
    return v + 1;
}

int compact_room(int x) {
    return helper(x) * 2;
}
`,
		"main.cpp": `int main() {
    return compact_room(2);
}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatalf("写入假项目失败: %v", err)
		}
	}
	return root
}

func TestCodeIndexRoutes_BuildAndQuery(t *testing.T) {
	root := writeRouteProject(t)
	r, _ := newCodeIndexTestServer(t, root)

	// 建索引：不指定 language，走目录推断。
	code, body := doJSON(t, r, http.MethodPost, "/api/v1/programs/p1/code-index",
		map[string]interface{}{"root": root})
	if code != http.StatusOK {
		t.Fatalf("建索引应返回 200，实际 %d: %v", code, body)
	}
	if body["language"] != "cpp" {
		t.Fatalf("应推断语言为 cpp，实际 %v", body["language"])
	}
	if fc, _ := body["file_count"].(float64); int(fc) != 2 {
		t.Fatalf("应索引 2 个文件，实际 %v", body["file_count"])
	}

	// 统计。
	code, body = doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index", nil)
	if code != http.StatusOK {
		t.Fatalf("统计应返回 200，实际 %d: %v", code, body)
	}
	if sc, _ := body["symbol_count"].(float64); int(sc) < 3 {
		t.Fatalf("符号数应 >= 3，实际 %v", body["symbol_count"])
	}

	// 检索（模糊）。
	code, body = doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/search?name=compact&fuzzy=true", nil)
	if code != http.StatusOK {
		t.Fatalf("检索应返回 200，实际 %d: %v", code, body)
	}
	if count, _ := body["count"].(float64); int(count) != 1 {
		t.Fatalf("模糊检索 compact 应命中 1 个，实际 %v", body["count"])
	}

	// 检索（按 kind + file 过滤）。
	code, body = doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/search?file=main.cpp&kind=func", nil)
	if code != http.StatusOK {
		t.Fatalf("检索应返回 200，实际 %d: %v", code, body)
	}
	if count, _ := body["count"].(float64); int(count) != 1 {
		t.Fatalf("main.cpp 内应有 1 个函数，实际 %v", body["count"])
	}

	// 反向查询。
	code, body = doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/callers?name=helper", nil)
	if code != http.StatusOK {
		t.Fatalf("反向查询应返回 200，实际 %d: %v", code, body)
	}
	if count, _ := body["count"].(float64); int(count) < 1 {
		t.Fatalf("helper 应至少有 1 个调用方，实际 %v", body["count"])
	}

	// 正向查询 + 调用链。
	if code, body = doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/callees?name=main", nil); code != http.StatusOK {
		t.Fatalf("正向查询应返回 200，实际 %d: %v", code, body)
	}
	if count, _ := body["count"].(float64); int(count) != 1 {
		t.Fatalf("main 应调用 1 个符号，实际 %v", body["count"])
	}
	if code, body = doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/chain?name=helper&depth=2&direction=in", nil); code != http.StatusOK {
		t.Fatalf("调用链应返回 200，实际 %d: %v", code, body)
	}

	// 跨文件上下文（默认预算 + 显式预算）。
	code, body = doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/context?hotspots=compact_room", nil)
	if code != http.StatusOK {
		t.Fatalf("上下文应返回 200，实际 %d: %v", code, body)
	}
	text, _ := body["context"].(string)
	if text == "" || !bytes.Contains([]byte(text), []byte("=== file: ")) {
		t.Fatalf("上下文应含文件标注，实际 %q", text)
	}
	code, body = doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/context?hotspots=compact_room&max_symbols=1&include_callers=false", nil)
	if code != http.StatusOK {
		t.Fatalf("限预算上下文应返回 200，实际 %d: %v", code, body)
	}
	if stats, ok := body["stats"].(map[string]interface{}); ok {
		if inc, _ := stats["symbols_included"].(float64); int(inc) != 1 {
			t.Fatalf("max_symbols=1 应只含 1 个符号，实际 %v", stats["symbols_included"])
		}
		if truncated, _ := stats["truncated"].(bool); !truncated {
			t.Fatalf("应标记截断，实际 %v", stats["truncated"])
		}
	} else {
		t.Fatalf("响应应含 stats，实际 %v", body)
	}
}

func TestCodeIndexRoutes_Errors(t *testing.T) {
	root := writeRouteProject(t)
	r, _ := newCodeIndexTestServer(t, root)

	// 未知程序。
	if code, _ := doJSON(t, r, http.MethodGet, "/api/v1/programs/nope/code-index", nil); code != http.StatusNotFound {
		t.Fatalf("未知程序应返回 404，实际 %d", code)
	}

	// 未建索引。
	if code, _ := doJSON(t, r, http.MethodGet, "/api/v1/programs/p2/code-index", nil); code != http.StatusNotFound {
		t.Fatalf("未建索引应返回 404，实际 %d", code)
	}

	// 缺 root。
	if code, _ := doJSON(t, r, http.MethodPost, "/api/v1/programs/p1/code-index", map[string]interface{}{}); code != http.StatusBadRequest {
		t.Fatalf("缺 root 应返回 400，实际 %d", code)
	}

	// 不支持的语言。
	if code, _ := doJSON(t, r, http.MethodPost, "/api/v1/programs/p1/code-index",
		map[string]interface{}{"root": root, "language": "cobol"}); code != http.StatusBadRequest {
		t.Fatalf("不支持的语言应返回 400，实际 %d", code)
	}

	// root 不存在。
	if code, _ := doJSON(t, r, http.MethodPost, "/api/v1/programs/p1/code-index",
		map[string]interface{}{"root": filepath.Join(root, "missing"), "language": "cpp"}); code != http.StatusBadRequest {
		t.Fatalf("root 不存在应返回 400，实际 %d", code)
	}

	// 未建索引时检索/上下文应 404。
	for _, path := range []string{
		"/api/v1/programs/p2/code-index/search?name=x",
		"/api/v1/programs/p2/code-index/callers?name=x",
		"/api/v1/programs/p2/code-index/context?hotspots=x",
	} {
		if code, _ := doJSON(t, r, http.MethodGet, path, nil); code != http.StatusNotFound {
			t.Fatalf("%s 应返回 404，实际 %d", path, code)
		}
	}

	// 已建索引但缺 name / hotspots。
	if code, _ := doJSON(t, r, http.MethodPost, "/api/v1/programs/p1/code-index",
		map[string]interface{}{"root": root, "language": "cpp"}); code != http.StatusOK {
		t.Fatalf("建索引应返回 200，实际 %d", code)
	}
	if code, _ := doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/callers", nil); code != http.StatusBadRequest {
		t.Fatalf("缺 name 应返回 400，实际 %d", code)
	}
	if code, _ := doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/context", nil); code != http.StatusBadRequest {
		t.Fatalf("缺 hotspots 应返回 400，实际 %d", code)
	}
	if code, _ := doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/context?hotspots=no_such_fn", nil); code != http.StatusBadRequest {
		t.Fatalf("热点未命中应返回 400，实际 %d", code)
	}
	// 多次传参的 hotspots 也应支持。
	if code, body := doJSON(t, r, http.MethodGet, "/api/v1/programs/p1/code-index/context?hotspots=compact_room&hotspots=main", nil); code != http.StatusOK {
		t.Fatalf("多次传参 hotspots 应返回 200，实际 %d: %v", code, body)
	}
}

func TestSplitCSV(t *testing.T) {
	got := splitCSV(" a, b ,, a ,,c ")
	want := []string{"a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("splitCSV 结果不对: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("splitCSV 结果不对: %v", got)
		}
	}
	if len(splitCSV("")) != 0 {
		t.Fatal("空串应返回空切片")
	}
}
