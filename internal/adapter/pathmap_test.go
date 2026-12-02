package adapter

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestNeedsContainerPaths 校验「是否需要容器内路径表达」的判定（只认 docker）。
func TestNeedsContainerPaths(t *testing.T) {
	cases := []struct {
		name string
		env  *Environment
		want bool
	}{
		{"nil 环境按 local 处理", nil, false},
		{"空 Kind 按 local 处理", &Environment{}, false},
		{"local", &Environment{Kind: EnvLocal}, false},
		{"docker", &Environment{Kind: EnvDocker}, true},
		{"remote 本轮未支持，无需改写", &Environment{Kind: EnvRemote}, false},
		{"未知类型不改写", &Environment{Kind: EnvKind("k8s")}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NeedsContainerPaths(tc.env); got != tc.want {
				t.Fatalf("NeedsContainerPaths(%+v) = %v, want %v", tc.env, got, tc.want)
			}
		})
	}
}

// TestEnvPath 表驱动覆盖 EnvPath 的全部语义分支（含本机零回归）。
func TestEnvPath(t *testing.T) {
	const work = "/host/proj"
	dockerEnv := func() *Environment { return &Environment{Kind: EnvDocker, Image: "alpine:latest"} }

	cases := []struct {
		name    string
		env     *Environment
		workDir string
		in      string
		want    string
		wantOK  bool
	}{
		// ---- 本机零回归：env 为 nil / local 时逐字节原样返回 ----
		{"nil 环境原样返回", nil, work, "/host/proj/bin/x", "/host/proj/bin/x", true},
		{"local 环境原样返回", &Environment{Kind: EnvLocal}, work, "/host/proj/bin/x", "/host/proj/bin/x", true},
		{"remote 环境原样返回", &Environment{Kind: EnvRemote}, work, "/host/proj/bin/x", "/host/proj/bin/x", true},

		// ---- docker：裸命令名交给容器 PATH 解析 ----
		{"docker 裸名 node", dockerEnv(), work, "node", "node", true},
		{"docker 裸名 cargo", dockerEnv(), work, "cargo", "cargo", true},
		{"docker 裸名 dotnet", dockerEnv(), work, "dotnet", "dotnet", true},
		{"docker 已是相对路径原样返回", dockerEnv(), work, "./target/release/x", "./target/release/x", true},

		// ---- docker：workDir 内的绝对路径 → "./<rel>" ----
		{"docker 产物绝对路径", dockerEnv(), work, "/host/proj/target/release/rust-demo", "./target/release/rust-demo", true},
		{"docker 嵌套子目录", dockerEnv(), work, "/host/proj/a/b/c", "./a/b/c", true},
		{"docker workDir 本身", dockerEnv(), work, "/host/proj", "./", true},
		{"docker workDir 带尾斜杠", dockerEnv(), work + "/", "/host/proj/src/index.js", "./src/index.js", true},

		// ---- docker：越界 / 不可表达 ----
		{"docker workDir 之外", dockerEnv(), work, "/opt/other/bin", "/opt/other/bin", false},
		{"docker 前缀相同的兄弟目录", dockerEnv(), work, "/host/proj-sibling/x", "/host/proj-sibling/x", false},
		{"docker .. 越界", dockerEnv(), work, "/host/proj/../secret/x", "/host/proj/../secret/x", false},
		{"docker 空 workDir", dockerEnv(), "", "/host/proj/bin/x", "/host/proj/bin/x", false},

		// ---- docker：空路径 ----
		{"docker 空路径", dockerEnv(), work, "", "", true},

		// ---- docker：特殊字符（返回值是纯路径，不做任何转义） ----
		{"docker 空格与中文", dockerEnv(), work, "/host/proj/构建 产物/程序 名", "./构建 产物/程序 名", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := EnvPath(tc.env, tc.workDir, tc.in)
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("EnvPath(%+v, %q, %q) = (%q, %v), want (%q, %v)",
					tc.env, tc.workDir, tc.in, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

// TestEnvPathRealTempDir 用真实临时目录验证「同目录不同写法」都能归一（含 macOS 符号链接别名）。
func TestEnvPathRealTempDir(t *testing.T) {
	dir := t.TempDir()
	env := &Environment{Kind: EnvDocker, Image: "alpine:latest"}
	bin := filepath.Join(dir, "target", "release", "rust-demo")

	got, ok := EnvPath(env, dir, bin)
	if !ok || got != "./target/release/rust-demo" {
		t.Fatalf("EnvPath = (%q, %v), want (\"./target/release/rust-demo\", true)", got, ok)
	}

	// macOS：t.TempDir() 返回 /var/folders/...，其真实路径是 /private/var/folders/...；
	// 用真实路径作为 workDir、原始路径作为输入（或反之）都应判定为「在之内」。
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved == dir {
		t.Skipf("当前平台无符号链接别名（%s），跳过别名用例", runtime.GOOS)
	}
	got, ok = EnvPath(env, resolved, bin)
	if !ok || got != "./target/release/rust-demo" {
		t.Fatalf("别名 workDir 下 EnvPath = (%q, %v), want (\"./target/release/rust-demo\", true)", got, ok)
	}
}

// TestWorkDirRelative 校验相对路径计算的边界（同路径 / 子路径 / 越界 / 空值）。
func TestWorkDirRelative(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		workDir string
		p       string
		want    string
		wantOK  bool
	}{
		{"同路径", "/host/proj", "/host/proj", ".", true},
		{"子路径", "/host/proj", "/host/proj/a/b", "a/b", true},
		{"尾斜杠", "/host/proj/", "/host/proj/a", "a", true},
		{"越界", "/host/proj", "/host/other", "", false},
		{"前缀相同的兄弟目录", "/host/proj", "/host/proj-2/x", "", false},
		{".. 逃逸", "/host/proj", "/host/proj/../x", "", false},
		{"空 workDir", "", "/host/proj/x", "", false},
		{"空路径", "/host/proj", "", "", false},
		{"真实目录下的不存在的产物", dir, filepath.Join(dir, "out", "bin", "demo"), "out/bin/demo", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := WorkDirRelative(tc.workDir, tc.p)
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("WorkDirRelative(%q, %q) = (%q, %v), want (%q, %v)",
					tc.workDir, tc.p, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

// TestMustEnvPath 校验不可表达时给出可操作错误，可表达时与 EnvPath 一致。
func TestMustEnvPath(t *testing.T) {
	env := &Environment{Kind: EnvDocker, Image: "alpine:latest"}
	const work = "/host/proj"

	got, err := MustEnvPath(env, work, "/host/proj/target/release/rust-demo", "可执行文件")
	if err != nil || got != "./target/release/rust-demo" {
		t.Fatalf("可表达路径不应报错: got=%q err=%v", got, err)
	}

	_, err = MustEnvPath(env, work, "/opt/other/bin/tool", "可执行文件")
	if err == nil {
		t.Fatal("workDir 之外的路径应报错")
	}
	for _, want := range []string{"路径 /opt/other/bin/tool", "不在工作目录 " + work + " 之内", "Mounts", "可执行文件"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("错误文案缺少 %q: %v", want, err)
		}
	}

	_, err = MustEnvPath(env, "", "/opt/bin/tool", "入口脚本")
	if err == nil || !strings.Contains(err.Error(), "未声明工作目录") {
		t.Fatalf("空 workDir 应给出成因明确的错误，实际: %v", err)
	}
	if !strings.Contains(err.Error(), "入口脚本") {
		t.Fatalf("错误文案应包含 what 说明，实际: %v", err)
	}

	// 本机模式永远可表达（零回归）。
	if got, err := MustEnvPath(nil, "", "/any/where/bin", "可执行文件"); err != nil || got != "/any/where/bin" {
		t.Fatalf("nil 环境应原样返回: got=%q err=%v", got, err)
	}
}
