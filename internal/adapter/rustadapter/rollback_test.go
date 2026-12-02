package rustadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件验证「候选配置改写 Cargo.toml → 回滚 → 文件与原始逐字节一致」，
// 这是参数优化结束后不污染用户工程的关键闭环（真机事故：lto="fat" 被永久留在仓库里）。

// readOrFail 读文件（失败即 Fatal）。
func readOrFail(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(b)
}

// TestRollbackConfig_RestoresCargoToml 覆盖：apply 改写 → rollback 恢复原样。
func TestRollbackConfig_RestoresCargoToml(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original := readOrFail(t, tomlPath)

	a := New()
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{},
	}
	applied, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		ParamOptLevel:     "z",
		ParamLTO:          "fat",
		ParamCodegenUnits: 1,
		ParamStrip:        "true",
	})
	if err != nil || applied.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", applied, err)
	}
	modified := readOrFail(t, tomlPath)
	if modified == original {
		t.Fatalf("应用配置后 Cargo.toml 应被改写（否则本用例无意义）")
	}
	if !strings.Contains(modified, `opt-level = "z"`) || !strings.Contains(modified, `lto = "fat"`) {
		t.Fatalf("改写内容不符合预期：\n%s", modified)
	}

	res, err := a.RollbackConfig(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚失败: %+v err=%v", res, err)
	}
	if got, _ := res.Data["rolled_back"].(bool); !got {
		t.Fatalf("应报告 rolled_back=true，实际 %+v", res.Data)
	}
	restored, _ := res.Data["restored_cargo_toml"].([]string)
	if len(restored) != 1 || restored[0] != tomlPath {
		t.Fatalf("应报告被恢复的 Cargo.toml，实际 %v", res.Data["restored_cargo_toml"])
	}
	if got := readOrFail(t, tomlPath); got != original {
		t.Fatalf("回滚后 Cargo.toml 必须与原始逐字节一致\n--- 原始 ---\n%s\n--- 回滚后 ---\n%s", original, got)
	}
	// 侧车备份必须被删掉（否则用户仓库里会残留 *.rsi-orig）。
	if _, statErr := os.Stat(tomlPath + ".rsi-orig"); !os.IsNotExist(statErr) {
		t.Fatalf("回滚后不应残留 %s.rsi-orig（err=%v）", tomlPath, statErr)
	}
}

// TestRollbackConfig_Idempotent 覆盖：重复回滚安全，且第二次报告 rolled_back=false。
func TestRollbackConfig_Idempotent(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original := readOrFail(t, tomlPath)

	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamOptLevel: "s"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if _, err := a.RollbackConfig(ctx); err != nil {
		t.Fatalf("第一次回滚失败: %v", err)
	}
	after, err := a.RollbackConfig(ctx)
	if err != nil {
		t.Fatalf("第二次回滚不应报错（幂等）: %v", err)
	}
	if after.Status != adapter.StatusSuccess {
		t.Fatalf("第二次回滚应为 SUCCESS，实际 %+v", after)
	}
	if got, _ := after.Data["rolled_back"].(bool); got {
		t.Fatalf("第二次回滚应报告 rolled_back=false（已无快照），实际 %+v", after.Data)
	}
	if got := readOrFail(t, tomlPath); got != original {
		t.Fatalf("重复回滚后文件不应再变化")
	}
}

// TestRollbackConfig_NoSnapshot 覆盖：从未 apply 过时回滚是安全 no-op。
func TestRollbackConfig_NoSnapshot(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original := readOrFail(t, tomlPath)

	a := New()
	res, err := a.RollbackConfig(&adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}})
	if err != nil {
		t.Fatalf("无快照时回滚不应报错: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("无快照时应返回 SUCCESS，实际 %+v", res)
	}
	if got, _ := res.Data["rolled_back"].(bool); got {
		t.Fatalf("无快照时应 rolled_back=false，实际 %+v", res.Data)
	}
	if got := readOrFail(t, tomlPath); got != original {
		t.Fatalf("无快照时不应改动 Cargo.toml")
	}

	// ctx 为 nil：返回结构化失败（不 panic、不返回 error）。
	bad, err := a.RollbackConfig(nil)
	if err != nil {
		t.Fatalf("ctx 为 nil 时不应返回 Go error: %v", err)
	}
	if bad.Status != adapter.StatusFailed {
		t.Fatalf("ctx 为 nil 应返回 FAILED，实际 %+v", bad)
	}
}
