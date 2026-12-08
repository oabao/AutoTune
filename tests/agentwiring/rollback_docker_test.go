package agentwiring

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
)

// 本文件是「参数优化任务结束后恢复用户工程文件」的真实端到端验证（默认跳过）。
//
// 事故形态：跑完一个 rust-demo 参数优化任务后，examples/rust-demo/Cargo.toml 被永久改成
// 某个候选的 profile（lto="fat" / codegen-units=1 / strip=true），并留下 Cargo.toml.rsi-orig。
//
// 启用：RSI_REAL_DOCKER_IMAGE=<本地已有 rust 镜像> go test -run TestRealDocker_ParamOptimizationRestoresProjectFiles -v ./internal/agent/
func TestRealDocker_ParamOptimizationRestoresProjectFiles(t *testing.T) {
	image := os.Getenv("RSI_REAL_DOCKER_IMAGE")
	if image == "" {
		t.Skip("未设置 RSI_REAL_DOCKER_IMAGE，跳过参数优化回滚的真实容器验证")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根失败: %v", err)
	}
	tomlPath := filepath.Join(repoRoot, "examples", "rust-demo", "Cargo.toml")
	original, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", err)
	}
	// 兜底：即使断言失败也要把用户工程文件还原，绝不把测试现场留在仓库里。
	t.Cleanup(func() { _ = os.WriteFile(tomlPath, original, 0o644) })

	stub := newMultiRoleStub(t, filepath.Join(repoRoot, "examples", "rust-demo", "src", "main.rs"))
	defer stub.Close()

	resolver := llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL:   stub.URL + "/v1",
		APIKey:    "stub",
		Model:     "stub",
		APIFormat: llm.FormatOpenAI,
	}})
	env := &adapter.Environment{Kind: adapter.EnvDocker, Image: image}
	actx := &adapter.Context{
		ProgramID:    "rust-demo",
		WorkDir:      repoRoot,
		Build:        &adapter.BuildSpec{SourceDir: filepath.Join("examples", "rust-demo")},
		Environments: &adapter.ProgramEnvironments{Build: env, Runtime: env},
		Configuration: map[string]interface{}{
			"size":       200000,
			"workers":    4,
			"iterations": 2,
		},
	}

	var events []string
	runner := agent.New(resolver, rustadapter.New(), benchmark.NewEngineWithRounds(1),
		benchmark.Workload{ID: "param-wl"},
		benchmark.RunSpec{ExperimentID: "exp-rb", TaskID: "task-rb", ProgramID: "rust-demo", AdapterID: "rust-adapter"})
	runner.SetObserver(func(e optimizer.Event) { events = append(events, e.Role+"/"+e.Stage+": "+e.Message) })

	goal := &optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2}
	report, err := runner.Run(goal, actx)
	if err != nil {
		t.Fatalf("参数优化任务失败: %v\n事件:\n%s", err, strings.Join(events, "\n"))
	}
	if report == nil {
		t.Fatalf("应返回报告")
	}
	t.Logf("任务完成：候选 %d 个，事件 %d 条", len(report.Candidates), len(events))

	// 核心断言：任务结束后用户工程文件必须与任务开始前逐字节一致。
	after, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", err)
	}
	if string(after) != string(original) {
		t.Fatalf("任务结束后 Cargo.toml 被污染（应恢复原样）\n--- 任务前 ---\n%s\n--- 任务后 ---\n%s\n事件:\n%s",
			string(original), string(after), strings.Join(events, "\n"))
	}
	if _, statErr := os.Stat(tomlPath + ".rsi-orig"); !os.IsNotExist(statErr) {
		t.Fatalf("任务结束后不应残留 Cargo.toml.rsi-orig（err=%v）", statErr)
	}
	if !hasEvent(events, "已恢复被修改的工程文件") {
		t.Fatalf("应向用户报告「已恢复被修改的工程文件」，实际事件:\n%s", strings.Join(events, "\n"))
	}
	for _, e := range events {
		if strings.Contains(e, "已恢复") {
			t.Logf("回复用户的事件：%s", e)
		}
	}
}

// hasEvent 判断事件列表里是否包含指定片段。
func hasEvent(events []string, want string) bool {
	for _, e := range events {
		if strings.Contains(e, want) {
			return true
		}
	}
	return false
}

// newMultiRoleStub 是覆盖 4 个角色的本地 OpenAI 兼容桩：
// analyst / hypothesis / optimizer_param / optimizer_source。
//
// 候选配置刻意选「会真正改写 Cargo.toml 的 profile 参数」——
// 这正是真机事故里被永久写进仓库的那几个键。
func newMultiRoleStub(t *testing.T, srcPath string) *httptest.Server {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		user := ""
		for _, m := range req.Messages {
			if m.Role == "user" {
				user = m.Content
			}
		}
		var content string
		switch {
		case strings.Contains(user, "请生成一个函数级优化 Patch"):
			name := hotspotOf(user)
			src, readErr := os.ReadFile(srcPath)
			if readErr != nil {
				http.Error(w, readErr.Error(), http.StatusInternalServerError)
				return
			}
			code := functionSource(string(src), name)
			if code == "" {
				http.Error(w, "找不到热点函数 "+name, http.StatusInternalServerError)
				return
			}
			content = mustJSON(t, map[string]string{
				"function": name, "code": code, "rationale": "stub：原样写回热点函数",
			})
		case strings.Contains(user, "请提出") && strings.Contains(user, "个新的候选配置"):
			content = mustJSON(t, map[string]interface{}{
				"candidates": []map[string]interface{}{
					{"config": map[string]interface{}{"opt_level": "z", "lto": "fat"}, "rationale": "体积优先"},
					{"config": map[string]interface{}{"codegen_units": 1, "strip": "true"}, "rationale": "单 CU + 剥离符号"},
				},
			})
		case strings.Contains(user, "请提出") && strings.Contains(user, "可验证的优化假设"):
			content = mustJSON(t, map[string]interface{}{
				"hypotheses": []map[string]interface{}{
					{"hypothesis": "调整 profile 可降低 CPU 时间", "reasoning": "stub", "confidence": "medium",
						"expected": "cpu_seconds 下降", "risk": "编译变慢", "verification": "benchmark"},
				},
			})
		default:
			content = mustJSON(t, map[string]interface{}{
				"findings": []map[string]interface{}{
					{"finding_id": "finding-001", "type": "cpu_hotspot", "metric": "cpu_seconds",
						"observation": "CPU 时间偏高", "evidence": "stub", "confidence": 0.8},
				},
			})
		}
		resp, _ := json.Marshal(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"role": "assistant", "content": content}},
			},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	})
	return httptest.NewServer(handler)
}

// mustJSON 把值序列化成 JSON 字符串（失败即 Fatal）。
func mustJSON(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("序列化 stub 响应失败: %v", err)
	}
	return string(b)
}

var _ = context.Background
