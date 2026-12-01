package replay

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rsi-platform/internal/adapter"
)

// RebuildContext 由可回放工件重建一个全新的 adapter.Context。
//
// 隔离保证：
//   - Configuration / Environment / BuildSpec 全部深拷贝，回放引擎对 Configuration 的原地修改
//     不会泄漏回在线上下文。
//   - source 型且存在 SourceSnapshot 时，把源码内容物化到独立临时 worktree，WorkDir 指向该副本；
//     binary/docker 型复用 ConfigSnapshot.WorkDir（P0 复用预编译二进制，见设计 §1.2 诚实边界）。
//
// 返回 cleanup 函数用于清理临时 worktree（无 worktree 时为 no-op）。
func RebuildContext(art *ReplayArtifact) (*adapter.Context, func(), error) {
	if art == nil {
		return nil, nil, fmt.Errorf("回放工件为空")
	}
	ctx := &adapter.Context{
		ProgramID:      art.ProgramID,
		ProgramVersion: art.ConfigSnapshot.ProgramVersion,
		WorkDir:        art.ConfigSnapshot.WorkDir,
		Environment:    CloneEnv(art.ConfigSnapshot.Environment),
		Configuration:  CloneConfig(art.ConfigSnapshot.Configuration),
		Build:          CloneBuildSpec(art.BuildSpec),
	}

	cleanup := func() {}

	if art.SourceType == "source" && art.SourceSnapshot != nil && strings.TrimSpace(art.SourceSnapshot.Content) != "" {
		root, err := os.MkdirTemp("", "rsi-replay-")
		if err != nil {
			return nil, nil, fmt.Errorf("创建回放 worktree 失败: %w", err)
		}
		cleanup = func() { _ = os.RemoveAll(root) }

		relFile := art.SourceSnapshot.File
		if strings.TrimSpace(relFile) == "" {
			relFile = "main.go"
		}
		dst := filepath.Join(root, relFile)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			cleanup()
			return nil, nil, fmt.Errorf("创建源码目录失败: %w", err)
		}
		if err := os.WriteFile(dst, []byte(art.SourceSnapshot.Content), 0o644); err != nil {
			cleanup()
			return nil, nil, fmt.Errorf("物化源码快照失败: %w", err)
		}
		// Go 单文件源码：生成最简 go.mod，使语言 Adapter 的 Discover 与构建能在 worktree 根工作。
		if strings.HasSuffix(relFile, ".go") {
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module rsi-replay\n\ngo 1.22\n"), 0o644); err != nil {
				cleanup()
				return nil, nil, fmt.Errorf("生成 go.mod 失败: %w", err)
			}
		}
		ctx.WorkDir = root
	}

	return ctx, cleanup, nil
}
