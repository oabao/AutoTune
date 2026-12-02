package sourceutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件覆盖源码优化 worktree 的两条硬约束（D6）：
//  1. 可见性：容器执行时 worktree 必须建在宿主 workDir 之下（否则容器内看不到源码）；
//  2. 可构建性：worktree 必须带上工程清单（Cargo.toml / *.csproj / package.json …）。
//
// 同时守住本机零回归：baseDir 为空时 worktree 仍建在系统临时目录。

// writeFile 写一个文件（自动建父目录）。
func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", rel, err)
	}
}

// newRustProject 铺一个最小 Rust 工程（Cargo.toml + src/main.rs + 干扰项）。
func newRustProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "Cargo.toml", "[package]\nname = \"demo\"\nversion = \"0.1.0\"\n")
	writeFile(t, dir, "Cargo.lock", "# lock\n")
	writeFile(t, dir, "src/main.rs", "fn main() {}\n")
	writeFile(t, dir, "src/lib.rs", "// 同目录但不是源文件，不参与 worktree 复制\n")
	writeFile(t, dir, "README.md", "# 不在白名单内\n")
	writeFile(t, dir, "target/release/demo", "binary\n")
	return dir
}

// TestCreateWorktree_LocalUsesTempDir 是本机零回归用例：
// baseDir 为空时 worktree 仍建在系统临时目录（不落到工程目录里）。
func TestCreateWorktree_LocalUsesTempDir(t *testing.T) {
	dir := newRustProject(t)
	root, cleanup, err := CreateWorktree(dir, filepath.Join("src", "main.rs"))
	if err != nil {
		t.Fatalf("CreateWorktree 失败: %v", err)
	}
	defer cleanup()

	if strings.HasPrefix(filepath.ToSlash(root), filepath.ToSlash(dir)+"/") {
		t.Fatalf("本机模式 worktree 不应建在工程目录内: %q", root)
	}
	if !strings.HasPrefix(filepath.ToSlash(root), filepath.ToSlash(os.TempDir())) {
		t.Fatalf("本机模式 worktree 应建在系统临时目录，实际 %q", root)
	}
	if _, err := os.Stat(filepath.Join(root, "src", "main.rs")); err != nil {
		t.Fatalf("worktree 缺少源文件: %v", err)
	}
	// 工程清单必须一起复制（否则 worktree 内构建不了）。
	if _, err := os.Stat(filepath.Join(root, "Cargo.toml")); err != nil {
		t.Fatalf("worktree 缺少 Cargo.toml: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Cargo.lock")); err != nil {
		t.Fatalf("worktree 缺少 Cargo.lock: %v", err)
	}
	// 白名单之外的文件与目录不得复制（尤其不能把整个仓库搬进来）。
	for _, unwanted := range []string{"README.md", filepath.Join("target", "release", "demo"), filepath.Join("src", "lib.rs")} {
		if _, err := os.Stat(filepath.Join(root, unwanted)); err == nil {
			t.Errorf("worktree 不应复制 %s", unwanted)
		}
	}
}

// TestCreateWorktreeIn_BaseDirInsideWorkDir 覆盖 D6-1：容器场景 worktree 落在 workDir 之下。
func TestCreateWorktreeIn_BaseDirInsideWorkDir(t *testing.T) {
	dir := newRustProject(t)
	base := filepath.Join(dir, ".rsi", "worktrees")
	root, cleanup, err := CreateWorktreeIn(dir, filepath.Join("src", "main.rs"), base)
	if err != nil {
		t.Fatalf("CreateWorktreeIn 失败: %v", err)
	}
	if !strings.HasPrefix(filepath.ToSlash(root), filepath.ToSlash(base)+"/") {
		t.Fatalf("worktree 应建在 baseDir 之下: root=%q base=%q", root, base)
	}
	if _, err := os.Stat(filepath.Join(root, "Cargo.toml")); err != nil {
		t.Fatalf("worktree 缺少 Cargo.toml: %v", err)
	}
	cleanup()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("cleanup 后 worktree 应被删除: %v", err)
	}
}

// TestCreateWorktreeIn_UniqueDirs 保证并发任务的 worktree 不会撞名。
func TestCreateWorktreeIn_UniqueDirs(t *testing.T) {
	dir := newRustProject(t)
	base := filepath.Join(dir, ".rsi", "worktrees")
	r1, c1, err := CreateWorktreeIn(dir, filepath.Join("src", "main.rs"), base)
	if err != nil {
		t.Fatalf("第一次创建失败: %v", err)
	}
	defer c1()
	r2, c2, err := CreateWorktreeIn(dir, filepath.Join("src", "main.rs"), base)
	if err != nil {
		t.Fatalf("第二次创建失败: %v", err)
	}
	defer c2()
	if r1 == r2 {
		t.Fatalf("两个 worktree 目录不应相同: %q", r1)
	}
}

// TestCreateWorktreeIn_CleansUpOnFailure 覆盖失败路径：源文件不存在时不能残留目录。
func TestCreateWorktreeIn_CleansUpOnFailure(t *testing.T) {
	dir := newRustProject(t)
	base := filepath.Join(dir, ".rsi", "worktrees")
	if _, _, err := CreateWorktreeIn(dir, "src/missing.rs", base); err == nil {
		t.Fatalf("源文件不存在时应返回错误")
	}
	entries, err := os.ReadDir(base)
	if err == nil && len(entries) != 0 {
		t.Fatalf("失败路径残留了 worktree 目录: %v", entries)
	}
}

// TestCreateWorktree_GoGeneratesGoMod 守住 Go 单文件程序的既有行为。
func TestCreateWorktree_GoGeneratesGoMod(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "main.go", "package main\n\nfunc main() {}\n")
	root, cleanup, err := CreateWorktree(dir, "main.go")
	if err != nil {
		t.Fatalf("CreateWorktree 失败: %v", err)
	}
	defer cleanup()
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("Go worktree 应生成最简 go.mod: %v", err)
	}
}

// TestProjectManifests_NestedSourceDir 覆盖「WorkDir=仓库根 + SourceDir=examples/xxx」布局：
// 清单在 examples/xxx/ 下，必须沿 relFile 的祖先链向上找到它。
func TestProjectManifests_NestedSourceDir(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "examples/rust-demo/Cargo.toml", "[package]\nname = \"rust-demo\"\n")
	writeFile(t, repo, "examples/rust-demo/src/main.rs", "fn main() {}\n")
	writeFile(t, repo, "examples/csharp-demo/CSharpDemo.csproj", "<Project />\n")
	writeFile(t, repo, "examples/js-demo/package.json", "{}\n")
	writeFile(t, repo, "examples/js-demo/events.db", "not a manifest\n")

	got := ProjectManifests(repo, "examples/rust-demo/src/main.rs")
	want := []string{"examples/rust-demo/Cargo.toml"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("ProjectManifests = %v, 期望 %v", got, want)
	}

	// 兄弟工程的文件不能被顺带复制（只沿当前文件的祖先链查找）。
	for _, p := range got {
		if strings.Contains(p, "csharp-demo") || strings.Contains(p, "js-demo") {
			t.Fatalf("不应复制其它工程的清单: %v", got)
		}
	}

	// 后缀白名单：*.csproj 必须被识别。
	got = ProjectManifests(repo, "examples/csharp-demo/Program.cs")
	if strings.Join(got, ",") != "examples/csharp-demo/CSharpDemo.csproj" {
		t.Fatalf("csproj 未被识别: %v", got)
	}

	// 各语言的清单文件名白名单。
	for _, tc := range []struct{ rel, file string }{
		{"examples/js-demo/index.js", "examples/js-demo/package.json"},
	} {
		if got := ProjectManifests(repo, tc.rel); len(got) != 1 || got[0] != tc.file {
			t.Errorf("ProjectManifests(%q) = %v, 期望 [%s]", tc.rel, got, tc.file)
		}
	}
}

// TestProjectManifests_RootLayout 覆盖「WorkDir=工程根」布局（清单就在根目录）。
func TestProjectManifests_RootLayout(t *testing.T) {
	dir := newRustProject(t)
	got := ProjectManifests(dir, filepath.Join("src", "main.rs"))
	want := "Cargo.lock,Cargo.toml"
	if strings.Join(got, ",") != want {
		t.Fatalf("ProjectManifests = %v, 期望 %s（已排序）", got, want)
	}
}

// TestProjectManifests_EmptyInputs 边界：空入参返回 nil，不 panic。
func TestProjectManifests_EmptyInputs(t *testing.T) {
	if got := ProjectManifests("", "src/main.rs"); got != nil {
		t.Errorf("空 workDir 应返回 nil，实际 %v", got)
	}
	if got := ProjectManifests(t.TempDir(), ""); got != nil {
		t.Errorf("空 relFile 应返回 nil，实际 %v", got)
	}
}
