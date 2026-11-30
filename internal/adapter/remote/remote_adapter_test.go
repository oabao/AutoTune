package remote

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"

	"rsi-platform/internal/adapter"
)

// newTestClient 由 httptest server 构造 HTTPClient。
func newTestClient(ts *httptest.Server) *HTTPClient {
	u, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(u.Port())
	return NewHTTPClient(port, "secret", 0)
}

func TestRemoteAdapterForwardsAllowedOperation(t *testing.T) {
	var hits int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"SUCCESS","data":{"ok":true}}`))
	}))
	defer ts.Close()

	pm := &adapter.PermissionManifest{AllowedOperations: []string{"discover"}}
	ra := NewRemoteAdapter(&adapter.Manifest{AdapterID: "x"}, pm, newTestClient(ts), nil)
	res, err := ra.Discover(&adapter.Context{ProgramID: "p"})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("已授权调用应转发成功: res=%v err=%v", res, err)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("应恰好转发 1 次，实际 %d", hits)
	}
}

func TestRemoteAdapterDeniesUnauthorizedOperation(t *testing.T) {
	var hits int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"status":"SUCCESS"}`))
	}))
	defer ts.Close()

	pm := &adapter.PermissionManifest{AllowedOperations: []string{"discover", "inspect"}}
	var audits []string
	ra := NewRemoteAdapter(&adapter.Manifest{AdapterID: "demo"}, pm, newTestClient(ts), func(action, resource, result, detail string) {
		audits = append(audits, action+"|"+resource+"|"+result+"|"+detail)
	})
	res, err := ra.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{"a": 1})
	if err != nil {
		t.Fatalf("越权应返回结构化失败而非 error: %v", err)
	}
	if res.Status != adapter.StatusFailed || res.Error != "permission denied: operation not allowed" {
		t.Fatalf("越权返回错误: %+v", res)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("越权不应触发 HTTP 转发，实际命中 %d", hits)
	}
	if len(audits) != 1 || audits[0] != "adapter.permission_denied|demo|DENIED|apply_configuration" {
		t.Fatalf("越权应写审计，实际 %v", audits)
	}
}

func TestRemoteAdapterDescribeAlwaysLocal(t *testing.T) {
	var hits int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
	}))
	defer ts.Close()

	pm := &adapter.PermissionManifest{AllowedOperations: []string{}}
	ra := NewRemoteAdapter(&adapter.Manifest{AdapterID: "x"}, pm, newTestClient(ts), nil)
	if got := ra.Describe(); got == nil || got.AdapterID != "x" {
		t.Fatalf("Describe 应本地返回 manifest: %v", got)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("Describe 不应转发，实际命中 %d", hits)
	}
}

func TestHTTPClientHealthzAndInvoke(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/healthz":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/invoke":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"SUCCESS","process_id":123}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	c := newTestClient(ts)
	if err := c.Healthz(); err != nil {
		t.Fatalf("healthz 失败: %v", err)
	}
	res, err := c.Invoke("start", &adapter.Context{})
	if err != nil || res.Status != "SUCCESS" || res.ProcessID != 123 {
		t.Fatalf("invoke 失败: res=%+v err=%v", res, err)
	}
}
