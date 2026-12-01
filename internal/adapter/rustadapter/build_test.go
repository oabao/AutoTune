package rustadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildBinTarget(t *testing.T) {
	dir := t.TempDir()
	// 纯 lib crate：无 [[bin]]、无 src/main.rs → 不应带 --bin。
	libManifest := &CargoManifest{Dir: dir, PackageName: "mylib"}
	if name, ok := buildBinTarget(nil, libManifest); ok || name != "" {
		t.Errorf("纯 lib crate 不应指定 --bin，实际 (%q, %v)", name, ok)
	}

	// 有 src/main.rs → 用 package name 作为 bin 名。
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatalf("创建 src 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.rs"), []byte("fn main() {}\n"), 0o644); err != nil {
		t.Fatalf("写入 main.rs 失败: %v", err)
	}
	if name, ok := buildBinTarget(nil, libManifest); !ok || name != "mylib" {
		t.Errorf("src/main.rs 存在时应指定 --bin mylib，实际 (%q, %v)", name, ok)
	}

	// 显式 [[bin]] 优先于 package name。
	explicit := &CargoManifest{Dir: dir, PackageName: "mylib", BinNames: []string{"alpha"}, HasBinSection: true}
	if name, ok := buildBinTarget(nil, explicit); !ok || name != "alpha" {
		t.Errorf("[[bin]] 应优先，实际 (%q, %v)", name, ok)
	}

	// 配置项 bin_name 优先级最高。
	if name, ok := buildBinTarget(map[string]interface{}{ParamBinName: "beta"}, explicit); !ok || name != "beta" {
		t.Errorf("bin_name 配置应最优先，实际 (%q, %v)", name, ok)
	}

	// nil manifest 不应 panic。
	if name, ok := buildBinTarget(nil, nil); ok || name != "" {
		t.Errorf("nil manifest 应返回空，实际 (%q, %v)", name, ok)
	}
}

func TestCargoBuildArgs(t *testing.T) {
	m := &CargoManifest{PackageName: "demo", BinNames: []string{"demo"}, HasBinSection: true}
	got := strings.Join(cargoBuildArgs(nil, m), " ")
	if got != "build --release --bin demo" {
		t.Errorf("cargoBuildArgs = %q", got)
	}
	withJobs := strings.Join(cargoBuildArgs(map[string]interface{}{ParamJobs: 4}, m), " ")
	if withJobs != "build --release --bin demo -j 4" {
		t.Errorf("jobs 参数未生效: %q", withJobs)
	}
	// 纯 lib crate 不带 --bin。
	lib := &CargoManifest{Dir: t.TempDir(), PackageName: "mylib"}
	if got := strings.Join(cargoBuildArgs(nil, lib), " "); got != "build --release" {
		t.Errorf("lib crate 参数 = %q, 期望 \"build --release\"", got)
	}
}

func TestAbsentBinaryHint(t *testing.T) {
	dir := t.TempDir()
	if hint := absentBinaryHint(dir); !strings.Contains(hint, "target/release") {
		t.Errorf("提示应包含 target/release，实际 %q", hint)
	}
	if err := os.MkdirAll(filepath.Join(dir, "target", "release"), 0o755); err != nil {
		t.Fatalf("创建 target/release 失败: %v", err)
	}
	if hint := absentBinaryHint(dir); !strings.Contains(hint, "[[bin]]") {
		t.Errorf("已存在 target/release 时应提示检查 bin 名，实际 %q", hint)
	}
}
