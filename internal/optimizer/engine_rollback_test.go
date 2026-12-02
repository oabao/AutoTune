package optimizer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/benchmark"
)

// 本文件覆盖「参数实验失败后仍然恢复用户工程文件」这条路径（D03 §3.3 原则二安全阀）。
//
// 事故形态：适配器把候选配置写进 examples/rust-demo/Cargo.toml，
// 候选实验失败/任务结束都没有回滚 → 用户的仓库被永久改写成某个候选的 profile，
// 并留下 Cargo.toml.rsi-orig。
//
// 手法（无需 docker、无需真实 Rust 工具链）：
//   - 在临时目录里铺一个 rust 工程骨架 + 一个「假的已构建产物」target/release/rust-demo（sh 脚本）；
//   - 脚本检测 Cargo.toml 是否被写入了候选 profile（opt-level = "z"），是则 exit 1，
//     精确模拟「候选配置一应用、程序就跑挂」这条失败路径；
//   - 跑完整的 optimizer.Engine.Run（基线 → 应用候选 → 实验失败 → 回滚）。

// fixedSearcher 返回预先给定的候选配置（确定性，不依赖随机数）。
type fixedSearcher struct {
	configs []map[string]interface{}
}

func (s fixedSearcher) Propose(space *SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(s.configs))
	for i, c := range s.configs {
		if n > 0 && i >= n {
			break
		}
		out = append(out, c)
	}
	return out
}

// newRollbackFixture 铺一个 rust 工程骨架 + 假产物脚本，返回项目根与 Cargo.toml 原文。
func newRollbackFixture(t *testing.T, failOnCandidate bool) (dir string, originalToml string) {
	t.Helper()
	dir = t.TempDir()
	toml := `[package]
name = "rust-demo"
version = "1.0.0"
edition = "2021"

[[bin]]
name = "rust-demo"
path = "src/main.rs"

[profile.release]
opt-level = 3
lto = false
codegen-units = 16
panic = "unwind"
`
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatalf("创建 src 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(toml), 0o644); err != nil {
		t.Fatalf("写入 Cargo.toml 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.rs"), []byte("fn main() {}\n"), 0o644); err != nil {
		t.Fatalf("写入 main.rs 失败: %v", err)
	}

	// 假产物：正常时输出目标程序协议 JSON；被写入候选 profile 后 exit 1。
	guard := ""
	if failOnCandidate {
		guard = "if grep -q 'opt-level = \"z\"' Cargo.toml 2>/dev/null; then exit 1; fi\n"
	}
	script := "#!/bin/sh\n" + guard +
		"printf '%s\\n' '{\"status\":\"ok\",\"throughput\":100,\"latency_ms\":1,\"cpu_seconds\":0.001," +
		"\"memory_bytes\":1024,\"checksum\":\"ok\",\"correctness\":true}'\n"
	bin := filepath.Join(dir, "target", "release", "rust-demo")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatalf("创建 target/release 失败: %v", err)
	}
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假产物失败: %v", err)
	}
	return dir, toml
}

// runEngineForRollback 跑一次 Engine.Run 并返回收集到的事件文案。
func runEngineForRollback(t *testing.T, dir string) (messages []string, err error) {
	t.Helper()
	actx := &adapter.Context{
		ProgramID:     "rust-demo",
		WorkDir:       dir,
		Configuration: map[string]interface{}{"size": 1000, "workers": 2},
	}
	engine := NewEngine(
		rustadapter.New(),
		benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"opt_level": "z"}}},
		benchmark.Workload{ID: "rollback-wl"},
		benchmark.RunSpec{ExperimentID: "exp-rollback", TaskID: "task-rollback", ProgramID: "rust-demo", AdapterID: "rust-adapter"},
	)
	engine.SetObserver(func(e Event) { messages = append(messages, e.Stage+"|"+e.Message) })
	goal := &Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}
	if _, runErr := engine.Run(goal, actx); runErr != nil {
		return messages, runErr
	}
	return messages, nil
}

// TestEngineRun_RollsBackAfterFailedCandidate 覆盖失败路径：
// 候选配置被写进 Cargo.toml 后实验失败，任务结束时工程文件必须恢复原样。
func TestEngineRun_RollsBackAfterFailedCandidate(t *testing.T) {
	dir, original := newRollbackFixture(t, true)

	messages, err := runEngineForRollback(t, dir)
	if err != nil {
		t.Fatalf("Engine.Run 不应失败（候选实验失败不应让整个任务失败）: %v\n事件:\n%s", err, strings.Join(messages, "\n"))
	}

	got, readErr := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if readErr != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", readErr)
	}
	if string(got) != original {
		t.Fatalf("失败路径下 Cargo.toml 必须恢复原样\n--- 原始 ---\n%s\n--- 实际 ---\n%s", original, string(got))
	}
	if _, statErr := os.Stat(filepath.Join(dir, "Cargo.toml.rsi-orig")); !os.IsNotExist(statErr) {
		t.Fatalf("回滚后不应残留 Cargo.toml.rsi-orig（err=%v）", statErr)
	}
	if len(messages) == 0 {
		t.Fatalf("应至少产生事件")
	}
	if !containsMessage(messages, "已恢复被修改的工程文件") {
		t.Fatalf("应向用户报告「已恢复被修改的工程文件」，实际事件:\n%s", strings.Join(messages, "\n"))
	}
}

// TestEngineRun_RollsBackAfterSuccessfulCandidate 覆盖正常路径：
// 候选评价成功后同样回滚（否则任务结束用户的工程仍停在最后一个候选的 profile 上）。
func TestEngineRun_RollsBackAfterSuccessfulCandidate(t *testing.T) {
	dir, original := newRollbackFixture(t, false)

	messages, err := runEngineForRollback(t, dir)
	if err != nil {
		t.Fatalf("Engine.Run 不应失败: %v\n事件:\n%s", err, strings.Join(messages, "\n"))
	}
	got, readErr := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if readErr != nil {
		t.Fatalf("读取 Cargo.toml 失败: %v", readErr)
	}
	if string(got) != original {
		t.Fatalf("正常路径下 Cargo.toml 也必须恢复原样\n--- 原始 ---\n%s\n--- 实际 ---\n%s", original, string(got))
	}
	if _, statErr := os.Stat(filepath.Join(dir, "Cargo.toml.rsi-orig")); !os.IsNotExist(statErr) {
		t.Fatalf("回滚后不应残留 Cargo.toml.rsi-orig（err=%v）", statErr)
	}
	if !containsMessage(messages, "已恢复被修改的工程文件") {
		t.Fatalf("应向用户报告「已恢复被修改的工程文件」，实际事件:\n%s", strings.Join(messages, "\n"))
	}
}

// containsMessage 判断事件文案里是否出现了指定片段。
func containsMessage(messages []string, want string) bool {
	for _, m := range messages {
		if strings.Contains(m, want) {
			return true
		}
	}
	return false
}
