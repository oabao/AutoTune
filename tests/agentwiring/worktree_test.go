package agentwiring

import (
	"os"
	"path/filepath"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/adapter/sourceutil"
	"rsi-platform/internal/agent"
)

// 本文件覆盖 D6：源码优化 worktree 的容器可见性。
//
// 生产事故形态（真机验证暴露）：任务配置 build=runtime=docker 时，源码优化阶段报
//   error: could not find `Cargo.toml` in `/rsi/work` or any parent directory
// 两个成因叠加：worktree 建在宿主临时目录（容器看不到）+ 只复制了源文件（没有工程清单）。

// TestWorktreeBaseDir_LocalKeepsTempDir 是本机零回归用例：非容器环境不落工程目录。
func TestWorktreeBaseDir_LocalKeepsTempDir(t *testing.T) {
	cases := []struct {
		name string
		ctx  *adapter.Context
	}{
		{"nil 上下文", nil},
		{"未配置环境", &adapter.Context{WorkDir: "/repo"}},
		{"local 环境", &adapter.Context{WorkDir: "/repo", Environments: &adapter.ProgramEnvironments{
			Build:   &adapter.Environment{Kind: adapter.EnvLocal},
			Runtime: &adapter.Environment{Kind: adapter.EnvLocal},
		}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := agent.WorktreeBaseDir(tc.ctx); got != "" {
				t.Fatalf("本机模式 baseDir 必须为空串（走系统临时目录），实际 %q", got)
			}
		})
	}
}

// TestWorktreeBaseDir_DockerUsesWorkDirSubdir 覆盖 D6-1：容器环境 worktree 落在 workDir 之下。
func TestWorktreeBaseDir_DockerUsesWorkDirSubdir(t *testing.T) {
	docker := func() *adapter.Environment {
		return &adapter.Environment{Kind: adapter.EnvDocker, Image: "rust:alpine"}
	}
	want := filepath.Join("/repo", ".rsi", "worktrees")
	cases := []struct {
		name string
		ctx  *adapter.Context
	}{
		{"编译环境是 docker", &adapter.Context{WorkDir: "/repo", Environments: &adapter.ProgramEnvironments{Build: docker()}}},
		{"运行环境是 docker", &adapter.Context{WorkDir: "/repo", Environments: &adapter.ProgramEnvironments{Runtime: docker()}}},
		{"编译+运行都是 docker", &adapter.Context{WorkDir: "/repo", Environments: &adapter.ProgramEnvironments{Build: docker(), Runtime: docker()}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := agent.WorktreeBaseDir(tc.ctx); got != want {
				t.Fatalf("worktreeBaseDir = %q，期望 %q", got, want)
			}
		})
	}
}

// TestRealDocker_SourceWorktreeVisibleInContainer 是真实容器验证用例（默认跳过）。
//
// 启用：RSI_REAL_DOCKER_IMAGE=<本地已有 rust 镜像> go test -run TestRealDocker_SourceWorktree -v ./internal/agent/
//
// 它复现源码优化阶段失败的那一步：在 worktree 副本上执行容器内构建。
func TestRealDocker_SourceWorktreeVisibleInContainer(t *testing.T) {
	image := os.Getenv("RSI_REAL_DOCKER_IMAGE")
	if image == "" {
		t.Skip("未设置 RSI_REAL_DOCKER_IMAGE，跳过真实容器验证")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根失败: %v", err)
	}
	env := &adapter.Environment{Kind: adapter.EnvDocker, Image: image}
	actx := &adapter.Context{
		ProgramID:    "rust-demo",
		WorkDir:      repoRoot,
		Build:        &adapter.BuildSpec{SourceDir: filepath.Join("examples", "rust-demo")},
		Environments: &adapter.ProgramEnvironments{Build: env, Runtime: env},
	}

	relFile := filepath.Join("examples", "rust-demo", "src", "main.rs")
	base := agent.WorktreeBaseDir(actx)
	if base == "" {
		t.Fatalf("docker 环境下 worktreeBaseDir 不应为空")
	}
	root, cleanup, err := sourceutil.CreateWorktreeIn(actx.WorkDir, relFile, base)
	if err != nil {
		t.Fatalf("创建 worktree 失败: %v", err)
	}
	defer cleanup()
	t.Logf("worktree: %s", root)

	projDir := filepath.Join(root, "examples", "rust-demo")
	if _, err := os.Stat(filepath.Join(projDir, "Cargo.toml")); err != nil {
		t.Fatalf("worktree 缺少 Cargo.toml（这正是 could not find Cargo.toml 的成因）: %v", err)
	}

	wtCtx := agent.CloneContext(actx, root, false, nil) // rust-demo 的 file 相对 WorkDir，布局保持原结构
	a := rustadapter.New()
	res, err := a.Build(&wtCtx)
	if err != nil || res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("容器内构建 worktree 失败: err=%v res=%+v", err, res)
	}
	// 产物必须落在 worktree 内（隔离执行，不污染原工程）。
	if _, err := os.Stat(filepath.Join(projDir, "target", "release", "rust-demo")); err != nil {
		t.Fatalf("容器构建未在 worktree 内产出可执行文件: %v", err)
	}

	// 正确性验证：容器内运行 worktree 产物（相对路径执行）。
	checks, err := a.RunTests(&wtCtx)
	if err != nil || checks == nil || checks.Status != adapter.StatusSuccess {
		t.Fatalf("worktree 产物容器内运行失败: err=%v res=%+v", err, checks)
	}
	t.Logf("容器内构建+运行成功：%v", checks.Data)

	// 清理后 worktree 必须彻底消失（不留垃圾目录）。
	cleanup()
	if _, statErr := os.Stat(root); !os.IsNotExist(statErr) {
		t.Fatalf("cleanup 后 worktree 仍存在: %v", statErr)
	}
}
