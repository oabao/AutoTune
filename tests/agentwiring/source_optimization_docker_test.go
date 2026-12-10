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
	"rsi-platform/tests/admissioninput"
)

// 本文件是「源码优化阶段容器执行」的真实端到端用例（默认跳过，需本机 docker + 本地 rust 镜像）。
//
// 它复现真实事故链路：worktree → 生成 Patch → 容器内构建 → 容器内运行 → Benchmark，
// 与 POST /optimization/tasks 走的是同一套 Runner 代码（只把模型换成本地 stub，
// 因为 stub 返回的 Patch 是「把热点函数原样写回」，语义等价，可编译可验证）。
//
// 启用：
//
//	RSI_REAL_DOCKER_IMAGE=<本地已有 rust 镜像> go test -run TestRealDocker_RunSourceOptimization -v ./internal/agent/
func TestRealDocker_RunSourceOptimization(t *testing.T) {
	image := os.Getenv("RSI_REAL_DOCKER_IMAGE")
	if image == "" {
		t.Skip("未设置 RSI_REAL_DOCKER_IMAGE，跳过源码优化端到端验证")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根失败: %v", err)
	}
	srcPath := filepath.Join(repoRoot, "examples", "rust-demo", "src", "main.rs")

	stub := newPatchStub(t, srcPath)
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
	a := rustadapter.New()
	be := benchmark.NewEngineWithRounds(1)
	runner := agent.New(resolver, a, be, benchmark.Workload{ID: "source-wl"}, benchmark.RunSpec{
		ExperimentID: "exp-stub", TaskID: "task-stub", ProgramID: "rust-demo", AdapterID: "rust-adapter",
	}, admissioninput.SourceContract())

	var events []string
	runner.SetObserver(func(e optimizer.Event) {
		events = append(events, e.Stage+": "+e.Message)
	})

	goal := &optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}
	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate

	if err := runner.RunSourceOptimization(context.Background(), goal, map[string]float64{"cpu_seconds": 0.001}, nil, nil, actx, cm, &evals, benchmark.EvalModeOnce); err != nil {
		t.Fatalf("源码优化失败（关键：错误里不应再出现 could not find Cargo.toml）: %v\n事件:\n%s", err, strings.Join(events, "\n"))
	}
	if len(evals) != 1 {
		t.Fatalf("应产出 1 个源码候选，实际 %d", len(evals))
	}
	for _, line := range events {
		if strings.Contains(line, "could not find") || strings.Contains(line, "Cargo.toml") {
			t.Fatalf("事件里仍出现工程文件缺失错误: %s", line)
		}
	}
	t.Logf("源码优化成功，候选=%d 事件=%d 条", len(evals), len(events))
	for _, line := range events {
		t.Logf("  %s", line)
	}
	// worktree 必须已清理（不留垃圾）。
	if _, err := os.Stat(filepath.Join(repoRoot, ".rsi", "worktrees")); err == nil {
		entries, _ := os.ReadDir(filepath.Join(repoRoot, ".rsi", "worktrees"))
		if len(entries) != 0 {
			t.Fatalf(".rsi/worktrees 下残留了 %d 个目录", len(entries))
		}
	}
}

// newPatchStub 是本地的 OpenAI 兼容桩：把「热点函数」的名字找出来，
// 从真实源码里截出该函数的原文作为 Patch 代码返回（语义等价的 no-op Patch），
// 于是「改码 → 构建 → 正确性 → Benchmark」全链路可以脱离真实模型跑通。
func newPatchStub(t *testing.T, srcPath string) *httptest.Server {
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
		name := hotspotOf(user)
		src, err := os.ReadFile(srcPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		code := functionSource(string(src), name)
		if code == "" {
			http.Error(w, "找不到热点函数 "+name, http.StatusInternalServerError)
			return
		}
		patch, _ := json.Marshal(map[string]string{
			"function":  name,
			"code":      code,
			"rationale": "stub：原样写回热点函数，用于验证容器内构建/运行链路",
		})
		resp, _ := json.Marshal(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"role": "assistant", "content": string(patch)}},
			},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	})
	return httptest.NewServer(handler)
}

// hotspotOf 从提示词里取「热点函数：a, b」中的第一个函数名。
func hotspotOf(prompt string) string {
	const marker = "热点函数："
	idx := strings.Index(prompt, marker)
	if idx < 0 {
		return ""
	}
	rest := prompt[idx+len(marker):]
	if end := strings.IndexAny(rest, "\n"); end >= 0 {
		rest = rest[:end]
	}
	first := strings.Split(rest, ",")[0]
	return strings.TrimSpace(first)
}

// functionSource 从 Rust 源码里截出 `fn <name>(...) { ... }` 的完整原文（括号配平）。
func functionSource(src, name string) string {
	if name == "" {
		return ""
	}
	idx := strings.Index(src, "fn "+name+"(")
	if idx < 0 {
		return ""
	}
	start := strings.LastIndex(src[:idx], "\n") + 1
	open := strings.Index(src[idx:], "{")
	if open < 0 {
		return ""
	}
	depth := 0
	for i := idx + open; i < len(src); i++ {
		switch src[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return src[start : i+1]
			}
		}
	}
	return ""
}

// TestLocalSourceWorktreeStaysOutOfProject 守着本机零回归（默认会跑，无需 docker）：
//
// local 模式（environments 为空）下 worktree 必须仍建在系统临时目录，
// 工程目录里不得出现 .rsi/worktrees；源码优化要么成功（宿主有工具链），
// 要么因「宿主没有工具链」失败 —— 但绝不能是「找不到工程文件」。
func TestLocalSourceWorktreeStaysOutOfProject(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根失败: %v", err)
	}
	stub := newPatchStub(t, filepath.Join(repoRoot, "examples", "rust-demo", "src", "main.rs"))
	defer stub.Close()

	resolver := llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL:   stub.URL + "/v1",
		APIKey:    "stub",
		Model:     "stub",
		APIFormat: llm.FormatOpenAI,
	}})
	actx := &adapter.Context{
		ProgramID:     "rust-demo",
		WorkDir:       repoRoot,
		Build:         &adapter.BuildSpec{SourceDir: filepath.Join("examples", "rust-demo")},
		Configuration: map[string]interface{}{"size": 200000, "workers": 4, "iterations": 2},
	}
	if base := agent.WorktreeBaseDir(actx); base != "" {
		t.Fatalf("本机模式 worktreeBaseDir 必须为空串，实际 %q", base)
	}

	runner := agent.New(resolver, rustadapter.New(), benchmark.NewEngineWithRounds(1),
		benchmark.Workload{ID: "source-wl"}, benchmark.RunSpec{TaskID: "task-local", ProgramID: "rust-demo", AdapterID: "rust-adapter"}, admissioninput.SourceContract())
	goal := &optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}
	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate

	err = runner.RunSourceOptimization(context.Background(), goal, map[string]float64{"cpu_seconds": 0.001}, nil, nil, actx, cm, &evals, benchmark.EvalModeOnce)

	// 零回归第一断言：工程目录里不得出现 worktree 目录。
	if entries, readErr := os.ReadDir(filepath.Join(repoRoot, ".rsi", "worktrees")); readErr == nil && len(entries) != 0 {
		t.Fatalf("本机模式不应在工程目录下留 worktree，实际 %d 个", len(entries))
	}
	if err == nil {
		// 宿主有工具链：应当完整跑通。
		if len(evals) != 1 {
			t.Fatalf("应产出 1 个源码候选，实际 %d", len(evals))
		}
		return
	}
	// 宿主没有工具链（本机常态）：失败点必须与 worktree/工程文件无关。
	if strings.Contains(err.Error(), "Cargo.toml") || strings.Contains(err.Error(), "工程文件") {
		t.Fatalf("本机模式下不应出现工程文件缺失错误: %v", err)
	}
	t.Logf("本机无 Rust 工具链，源码优化按预期在工具链门禁处失败: %v", err)
}
