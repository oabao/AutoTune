package sourceutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CreateWorktree 将源文件复制到独立临时目录（worktree），返回 worktree 根与清理函数。
//
// 复制 relFile 到 root/relFile（保持相对结构，如 examples/go-demo/main.go），
// 并在 root 生成最简 go.mod（供 Go 单文件程序构建，go-demo 仅依赖标准库）。
// 这实现 D03 §6.2 Step 2「创建独立 Worktree」，避免源码优化直接改动工作目录、
// 消除并发任务间的文件污染。
func CreateWorktree(workDir, relFile string) (root string, cleanup func(), err error) {
	if strings.TrimSpace(workDir) == "" || strings.TrimSpace(relFile) == "" {
		return "", nil, fmt.Errorf("worktree 需要 workDir 与 relFile")
	}
	src := filepath.Join(workDir, relFile)
	if _, err := os.Stat(src); err != nil {
		return "", nil, fmt.Errorf("源文件不存在: %s", src)
	}
	root, err = os.MkdirTemp("", "rsi-worktree-")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(root) }

	dst := filepath.Join(root, relFile)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		cleanup()
		return "", nil, err
	}
	if err := copyFile(src, dst); err != nil {
		cleanup()
		return "", nil, err
	}

	// Go 单文件程序：生成最简 go.mod，使 `go build ./examples/<p>` 在 worktree 根可执行。
	if strings.HasSuffix(relFile, ".go") {
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module rsi-worktree\n\ngo 1.22\n"), 0o644); err != nil {
			cleanup()
			return "", nil, err
		}
	}
	return root, cleanup, nil
}

// copyFile 复制单个文件。
func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}
