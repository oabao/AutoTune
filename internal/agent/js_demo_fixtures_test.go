package agent

// ★ 本文件是**有意的重复**，与 tests/agentwiring/worktree_source_test.go 各一份。
//
// 为什么不能共享：这些 js-demo 夹具原定义在 worktree_source_test.go，P1e-B 把该文件
// 迁到 tests/agentwiring，但**留在 Core 的测试仍在使用**（agent_bridge_test.go 等）。
// 放进 `internal/agent/` 下的共享包也不行：`corePackages` 递归把它算作 Core 包，
// 依赖边还走传递闭包 ⇒ 「Core → 夹具包 → 具体 Adapter」仍是一条边。
//
// ⇒ **改动时两处同步**，不要试图合并成一份。
//
// 来源：tests/agentwiring/worktree_source_test.go (P1e-B)

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"rsi-platform/internal/adapter"
)

func requireNodeBinary(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("未安装 Node.js，跳过 JS 真机用例")
	}
}

func jsDemoContext(repo string) *adapter.Context {
	return &adapter.Context{
		ProgramID: "js-demo-copy",
		WorkDir:   repo,
		Build:     &adapter.BuildSpec{SourceDir: filepath.Join("examples", "js-demo")},
	}
}

func jsDemoProject(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	projDir := filepath.Join(repo, "examples", "js-demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("创建示例目录失败: %v", err)
	}
	files := map[string]string{
		"package.json": `{"name":"js-demo-copy","version":"1.0.0","main":"index.js"}`,
		"index.js": `'use strict';
function sumLoop(n) {
  let total = 0;
  for (let i = 0; i < n; i += 1) { total += i % 7; }
  return total;
}
console.log(JSON.stringify({
  status: 'ok', latency_ms: 1, cpu_seconds: 0, throughput: 1,
  memory_bytes: 1, checksum: 'c' + sumLoop(200000), correctness: true,
}));
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(projDir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", name, err)
		}
	}
	return repo
}
