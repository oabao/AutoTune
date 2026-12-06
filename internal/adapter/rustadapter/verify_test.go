package rustadapter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 N32 P0-2：Rust 适配器的**回滚核验**。
//
// 全平台的适配器里只有这一支会把候选配置写进用户仓库里的源文件
// （Cargo.toml 的 [profile.release] + <file>.rsi-orig 侧车备份），
// 因此也只有这一支能「读回文件按事实核对」。核验要回答三个问题：
//
//	① 还有没有未恢复的快照；
//	② 读回来的内容是否等于实验前那份；
//	③ 侧车备份有没有残留在用户仓库里。

// TestVerifyRolledBack_PassesAfterRealRollback 正常路径：真回滚之后核验必须通过。
func TestVerifyRolledBack_PassesAfterRealRollback(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original := readOrFail(t, tomlPath)

	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		ParamOptLevel: "z", ParamLTO: "fat", ParamCodegenUnits: 1,
	}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if got := readOrFail(t, tomlPath); got == original {
		t.Fatal("前置条件不成立：应用配置后 Cargo.toml 应已被改写")
	}
	if _, err := a.RollbackConfig(&adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("真回滚之后核验应通过，实际 %v", err)
	}
}

// TestVerifyRolledBack_DetectsPendingSnapshot 有快照没恢复（回滚根本没跑完）必须被查出。
//
// 这是「回滚函数报成功但什么都没做」的最常见形态：快照还在，
// 说明恢复动作压根没执行或中途失败。
func TestVerifyRolledBack_DetectsPendingSnapshot(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamLTO: "fat"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	// 故意不调 RollbackConfig（等价于回滚没生效）。
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("存在未恢复的快照时核验必须失败")
	}
	if !strings.Contains(err.Error(), "仍未回滚") {
		t.Fatalf("错误文案应指出剩余未回滚的文件，实际 %v", err)
	}
}

// TestVerifyRolledBack_DetectsContentMismatch 内容没恢复对必须被查出。
//
// 模拟「回滚报成功、文件也写了，但写进去的不是原始内容」——
// 只看 RollbackConfig 的返回值的实现会把它当成功。
func TestVerifyRolledBack_DetectsContentMismatch(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original := readOrFail(t, tomlPath)

	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamLTO: "fat"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if _, err := a.RollbackConfig(&adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	// 回滚之后有人（或某段清理逻辑）又把候选内容写了回去。
	if err := os.WriteFile(tomlPath, []byte(original+"\n[profile.release]\nlto = \"fat\"\n"), 0o644); err != nil {
		t.Fatalf("篡改工程文件失败: %v", err)
	}
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("内容与实验前不一致时核验必须失败")
	}
	if !strings.Contains(err.Error(), "内容与实验前不一致") {
		t.Fatalf("错误文案应指出内容不一致，实际 %v", err)
	}
}

// TestVerifyRolledBack_DetectsResidualSidecar 侧车备份残留必须被查出。
//
// 真机事故现象之一：内容恢复对了，但 <Cargo.toml>.rsi-orig 被留在用户仓库里，
// 用户下次 git status 会看到一个自己没创建过的文件。
func TestVerifyRolledBack_DetectsResidualSidecar(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original := readOrFail(t, tomlPath)

	a := New()
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamLTO: "fat"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if _, err := a.RollbackConfig(&adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	// 回滚已把侧车备份删掉，这里重建一份模拟「清理失败」。
	if err := os.WriteFile(tomlPath+cargoTomlBackupSuffix, []byte(original), 0o644); err != nil {
		t.Fatalf("重建侧车备份失败: %v", err)
	}
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("侧车备份残留时核验必须失败")
	}
	if !strings.Contains(err.Error(), "残留侧车备份") {
		t.Fatalf("错误文案应指出侧车备份残留，实际 %v", err)
	}
}

// TestRollbackTrackerWithRustAdapter_LyingRollbackIsCaught 端到端：
// 用真实的 adapter.RollbackTracker 走一遍 Rust 适配器，核验结论必须落到
// 「已核验」上（这是 production 路径上唯一能拿到真核验的适配器）。
func TestRollbackTrackerWithRustAdapter_LyingRollbackIsCaught(t *testing.T) {
	dir := newTestRustProject(t)
	a := New()
	var tr adapter.RollbackTracker
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamLTO: "fat"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	// 第一次回滚：真回滚 + 核验通过。
	if err := tr.Rollback(a, &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}); err != nil {
		t.Fatalf("回滚不应报错: %v", err)
	}
	if as := tr.Last(); as.Verdict != adapter.RollbackVerified || !as.Eligible() {
		t.Fatalf("真回滚之后结论应为 VERIFIED 且具备资格，实际 %+v", as)
	}

	// 第二次：改写文件后**不**回滚直接评估 ⇒ 必须被核验拦下。
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{ParamOptLevel: "z"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("二次应用配置失败: %+v err=%v", res, err)
	}
	// 绕过 RollbackConfig 直接把快照清掉，模拟「适配器报成功但没恢复」：
	// 这是 production 里最难发现的一类，只有核验能抓到。
	a.forgetTomlBackup(filepath.Join(dir, "Cargo.toml"))
	if err := a.VerifyRolledBack(context.Background()); err == nil {
		t.Fatal("工程文件仍是候选内容时核验必须失败（这正是假成功的形态）")
	}
}
