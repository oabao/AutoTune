// Command plugin 是 remote 包端到端测试用的最小外部插件进程。
//
// 实现外部插件 HTTP 线协议：
//   - GET  /healthz → 200 {"ok":true}
//   - POST /invoke  {method, context} → adapter.Result
//
// 端口与 token 由平台经 RSI_PLUGIN_PORT / RSI_PLUGIN_TOKEN 注入。
package main

import (
	"encoding/json"
	"net/http"
	"os"
)

type invokeRequest struct {
	Method  string                 `json:"method"`
	Context map[string]interface{} `json:"context"`
}

func main() {
	token := os.Getenv("RSI_PLUGIN_TOKEN")
	port := os.Getenv("RSI_PLUGIN_PORT")
	if port == "" {
		port = "18080"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r, token) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/invoke", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r, token) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req invokeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(handle(req.Method))
	})

	_ = http.ListenAndServe("127.0.0.1:"+port, mux)
}

func authorized(r *http.Request, token string) bool {
	return r.Header.Get("Authorization") == "Bearer "+token
}

func handle(method string) map[string]interface{} {
	switch method {
	case "discover":
		return map[string]interface{}{
			"status": "SUCCESS",
			"data":   map[string]interface{}{"language": "python", "module": "demo", "remote": true},
		}
	case "inspect":
		return map[string]interface{}{
			"status": "SUCCESS",
			"data":   map[string]interface{}{"module": "demo", "remote": true},
		}
	case "health_check":
		return map[string]interface{}{"status": "SUCCESS", "health": "HEALTHY"}
	case "collect_metrics":
		return map[string]interface{}{
			"status": "SUCCESS",
			"metrics": map[string]interface{}{
				"requests": map[string]interface{}{"value": 42, "unit": "count"},
			},
		}
	case "apply_configuration":
		return map[string]interface{}{"status": "SUCCESS", "data": map[string]interface{}{"applied": true}}
	default:
		return map[string]interface{}{"status": "FAILED", "error": "not implemented"}
	}
}
