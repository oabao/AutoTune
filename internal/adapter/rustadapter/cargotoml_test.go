package rustadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testCargoToml 是一份最小 Cargo.toml（无 [profile.release] 段，用于「新建段」用例）。
const testCargoToml = `[package]
name = "rust-demo"
version = "0.1.0"
edition = "2021"

[dependencies]
serde = "1"
`

// withReleaseProfile 是已存在 [profile.release] 与相邻 [profile.dev] 的样本，
// 用于验证「只改 release 段、不动 dev 段」。
const withReleaseProfile = `[package]
name = "rust-demo"
version = "0.1.0"
edition = "2021"

[profile.release]
opt-level = 0
lto = false
incremental = true

[profile.dev]
opt-level = 0
debug = true

[dependencies]
serde = "1"
`

func TestParseCargoToml_PackageFields(t *testing.T) {
	m := parseCargoToml("/tmp/demo/Cargo.toml", testCargoToml)
	if m.PackageName != "rust-demo" {
		t.Errorf("package name = %q, 期望 rust-demo", m.PackageName)
	}
	if m.PackageVersion != "0.1.0" {
		t.Errorf("version = %q, 期望 0.1.0", m.PackageVersion)
	}
	if m.Edition != "2021" {
		t.Errorf("edition = %q, 期望 2021", m.Edition)
	}
	if !m.IsBin() {
		t.Errorf("[package] name 存在即应视为可运行 crate")
	}
	if m.HasLib || m.HasBinSection || m.IsWorkspace {
		t.Errorf("不应识别出 lib/bin/workspace：%+v", m)
	}
	// [dependencies] 里的 name= 不能污染 [package] name。
	if m.PackageName == "serde" {
		t.Errorf("[dependencies] 的键被误当成 package name")
	}
}

func TestParseCargoToml_BinsLibWorkspace(t *testing.T) {
	content := `[workspace]
members = [
  "core",
  "cli",
]

[package]
name = "wrapper"

[lib]
name = "wrapper_lib"

[[bin]]
name = "alpha"
path = "src/bin/alpha.rs"

[[bin]]
name = "beta"
`
	m := parseCargoToml("Cargo.toml", content)
	if !m.IsWorkspace {
		t.Error("应识别 [workspace]")
	}
	if !m.HasLib {
		t.Error("应识别 [lib]")
	}
	if !m.HasBinSection {
		t.Error("应识别 [[bin]]")
	}
	if len(m.BinNames) != 2 || m.BinNames[0] != "alpha" || m.BinNames[1] != "beta" {
		t.Errorf("bin names = %v, 期望 [alpha beta]", m.BinNames)
	}
	// 多行数组成员 "core" / "cli" 不能被误判为 key=value。
	if m.PackageName != "wrapper" {
		t.Errorf("package name = %q, 期望 wrapper", m.PackageName)
	}
}

func TestApplyCargoProfile_CreatesSection(t *testing.T) {
	profile := map[string]string{
		"codegen-units": "1",
		"lto":           `"fat"`,
		"opt-level":     "3",
	}
	out, err := applyCargoProfile(testCargoToml, profile)
	if err != nil {
		t.Fatalf("applyCargoProfile 失败: %v", err)
	}
	if !strings.Contains(out, "[profile.release]") {
		t.Fatalf("应新建 [profile.release] 段：\n%s", out)
	}
	// 键按字典序输出，保证结果确定性。
	wantOrder := []string{"codegen-units = 1", `lto = "fat"`, "opt-level = 3"}
	last := -1
	for _, line := range wantOrder {
		idx := strings.Index(out, line)
		if idx < 0 {
			t.Fatalf("缺少 %q：\n%s", line, out)
		}
		if idx < last {
			t.Fatalf("键顺序不稳定，%q 出现在前者之前：\n%s", line, out)
		}
		last = idx
	}
	// 原有内容必须保留。
	if !strings.Contains(out, `serde = "1"`) {
		t.Errorf("原有 [dependencies] 被破坏：\n%s", out)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("结果应以换行结尾")
	}
}

func TestApplyCargoProfile_ReplacesKeysInPlace(t *testing.T) {
	out, err := applyCargoProfile(withReleaseProfile, map[string]string{
		"opt-level": "3",
		"lto":       `"thin"`,
	})
	if err != nil {
		t.Fatalf("applyCargoProfile 失败: %v", err)
	}
	if strings.Contains(out, "opt-level = 0\nlto = false") {
		t.Fatalf("release 段旧值未被替换：\n%s", out)
	}
	if !strings.Contains(out, "opt-level = 3\nlto = \"thin\"") {
		t.Errorf("release 段替换后内容不符：\n%s", out)
	}
	// [profile.dev] 段必须原样保留。
	devIdx := strings.Index(out, "[profile.dev]")
	if devIdx < 0 || !strings.Contains(out[devIdx:], "opt-level = 0") {
		t.Errorf("[profile.dev] 段被破坏：\n%s", out)
	}
	// incremental 未被指定 → 保持原值。
	if !strings.Contains(out, "incremental = true") {
		t.Errorf("未指定的键不应被改动：\n%s", out)
	}
}

func TestApplyCargoProfile_AppendsMissingKey(t *testing.T) {
	out, err := applyCargoProfile(withReleaseProfile, map[string]string{"strip": `"debuginfo"`})
	if err != nil {
		t.Fatalf("applyCargoProfile 失败: %v", err)
	}
	releaseIdx := strings.Index(out, "[profile.release]")
	devIdx := strings.Index(out, "[profile.dev]")
	stripIdx := strings.Index(out, `strip = "debuginfo"`)
	if stripIdx < releaseIdx || stripIdx > devIdx {
		t.Fatalf("strip 应插入 release 段内（%d < %d < %d）：\n%s", releaseIdx, stripIdx, devIdx, out)
	}
}

func TestApplyCargoProfile_EmptyProfileIsNoop(t *testing.T) {
	out, err := applyCargoProfile(withReleaseProfile, nil)
	if err != nil {
		t.Fatalf("applyCargoProfile 失败: %v", err)
	}
	if out != withReleaseProfile {
		t.Errorf("空 profile 必须原样返回")
	}
}

func TestApplyCargoProfile_Idempotent(t *testing.T) {
	profile := map[string]string{"opt-level": "3", "lto": `"fat"`, "codegen-units": "1"}
	once, err := applyCargoProfile(testCargoToml, profile)
	if err != nil {
		t.Fatalf("第一次应用失败: %v", err)
	}
	twice, err := applyCargoProfile(once, profile)
	if err != nil {
		t.Fatalf("第二次应用失败: %v", err)
	}
	if once != twice {
		t.Errorf("重复应用应幂等：\n--- once ---\n%s\n--- twice ---\n%s", once, twice)
	}
}

func TestApplyCargoProfileToFile_BackupAndRollback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Cargo.toml")
	if err := os.WriteFile(path, []byte(testCargoToml), 0o644); err != nil {
		t.Fatalf("写入 Cargo.toml 失败: %v", err)
	}

	a := New()
	profile := map[string]string{"lto": `"fat"`, "opt-level": "3"}
	if err := a.applyCargoProfileToFile(path, profile); err != nil {
		t.Fatalf("applyCargoProfileToFile 失败: %v", err)
	}
	patched, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取改写后的文件失败: %v", err)
	}
	if string(patched) == testCargoToml {
		t.Fatalf("文件应被改写")
	}
	if _, ok := a.tomlBackups[path]; !ok {
		t.Errorf("应记录内存快照")
	}
	// 侧车备份必须存在（进程重启后仍可回滚）。
	if _, err := os.Stat(path + cargoTomlBackupSuffix); err != nil {
		t.Errorf("侧车备份缺失: %v", err)
	}

	// 再应用一次：幂等，且不得覆盖侧车备份（否则回滚目标会被「逼近」到上次改写结果）。
	if err := a.applyCargoProfileToFile(path, profile); err != nil {
		t.Fatalf("第二次 applyCargoProfileToFile 失败: %v", err)
	}
	base, err := os.ReadFile(path + cargoTomlBackupSuffix)
	if err != nil {
		t.Fatalf("读取侧车备份失败: %v", err)
	}
	if string(base) != testCargoToml {
		t.Errorf("侧车备份必须是原始内容，实际:\n%s", base)
	}

	restored, err := a.rollbackCargoToml()
	if err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if len(restored) != 1 || restored[0] != path {
		t.Errorf("回滚列表 = %v, 期望 [%s]", restored, path)
	}
	back, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("回滚后读取失败: %v", err)
	}
	if string(back) != testCargoToml {
		t.Errorf("回滚后内容应与原始一致：\n实际:\n%s\n期望:\n%s", back, testCargoToml)
	}
	if _, err := os.Stat(path + cargoTomlBackupSuffix); !os.IsNotExist(err) {
		t.Errorf("回滚后应清理侧车备份")
	}
	// 幂等：没有快照时回滚返回空列表且不报错。
	again, err := a.rollbackCargoToml()
	if err != nil || len(again) != 0 {
		t.Errorf("无快照回滚应为空成功，实际 %v err=%v", again, err)
	}
}

func TestBinaryNameOf_PrefersConfigThenBinThenPackage(t *testing.T) {
	m := &CargoManifest{PackageName: "demo", BinNames: []string{"alpha", "beta"}}
	if got := binaryNameOf(nil, m); got != "alpha" {
		t.Errorf("无配置时应取首个 [[bin]]，实际 %q", got)
	}
	if got := binaryNameOf(map[string]interface{}{ParamBinName: "beta"}, m); got != "beta" {
		t.Errorf("显式 bin_name 应优先，实际 %q", got)
	}
	if got := binaryNameOf(nil, &CargoManifest{PackageName: "demo"}); got != "demo" {
		t.Errorf("无 [[bin]] 时应回退 package name，实际 %q", got)
	}
}

func TestLocateBinary(t *testing.T) {
	dir := t.TempDir()
	release := filepath.Join(dir, "target", "release")
	if err := os.MkdirAll(release, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if got := locateBinary(dir, "demo"); got != "" {
		t.Fatalf("文件不存在时应返回空，实际 %q", got)
	}
	bin := filepath.Join(release, "demo")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("写入二进制失败: %v", err)
	}
	if got := locateBinary(dir, "demo"); got != bin {
		t.Errorf("locateBinary = %q, 期望 %q", got, bin)
	}
}
