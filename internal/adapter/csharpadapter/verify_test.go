package csharpadapter

// 本文件覆盖 N41：C# 适配器的**回滚核验**（adapter.RollbackVerifier）。
//
// # C# 为什么必须实现核验
//
// ApplyConfiguration 会把运行期调优项**固化进产物里的 runtimeconfig.json**
// （writeRuntimeConfig → os.WriteFile）。那是磁盘上的外部状态，
// 读回来逐键一比就知道回滚到底有没有生效 —— 所以本适配器不能声明
// RollbackConfigIsVerifiableNoop，必须实打实地核对。
//
// # 只看 RollbackConfig 的返回值会漏掉什么（P0-2 的那类病）
//
//	① 写失败但返回 success（权限/IO 问题被吞掉）；
//	② 路径推导算错，写到了另一个目录（用户的产物目录原封不动）；
//	③ 写进去了，但写进去的不是实验前那份内容；
//	④ 只 merge 不删键：候选新增的参数在回滚后仍留在文件里（残留）。
//
// 四种形态下 RollbackConfig 都可能返回 success。核验要按事实把 ①②③④ 分开查出。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// verifyBaselineRuntimeConfig 是「实验前」那一份产物 runtimeconfig.json。
//
// 刻意只带一个 configProperties 键，这样候选新增的键（HeapHardLimit）
// 在回滚后是否残留可以被单独观察到。
const verifyBaselineRuntimeConfig = `{
  "runtimeOptions": {
    "tfm": "net8.0",
    "configProperties": {
      "System.GC.Server": false
    }
  }
}
`

// newVerifyProject 铺一个「已发布」的 C# 工程：WorkDir/bin/rsi-publish/Demo.runtimeconfig.json。
//
// 用默认发布目录而不是自定义 output_dir：默认路径是 outputDirOf 的取值，
// 与 writeRuntimeConfig 的推导完全一致（核验必须用**同样**的路径推导）。
func newVerifyProject(t *testing.T) (dir, rtPath string) {
	t.Helper()
	dir = t.TempDir()
	outDir := filepath.Join(dir, "bin", "rsi-publish")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("创建发布目录失败: %v", err)
	}
	rtPath = filepath.Join(outDir, "Demo.runtimeconfig.json")
	if err := os.WriteFile(rtPath, []byte(verifyBaselineRuntimeConfig), 0o644); err != nil {
		t.Fatalf("写入 runtimeconfig.json 失败: %v", err)
	}
	return dir, rtPath
}

// applyCtx 构造一次应用用的 Context（空初始配置，回滚目标是「无调优项」）。
func applyCtx(dir string) *adapter.Context {
	return &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
}

// propsOfRuntimeConfig 读回文件并解析出 configProperties（失败即 t.Fatalf）。
func propsOfRuntimeConfig(t *testing.T, path string) map[string]interface{} {
	t.Helper()
	props, err := parseRuntimeConfigProps([]byte(readFileOrFail(t, path)))
	if err != nil {
		t.Fatalf("解析 %s 的 configProperties 失败: %v", path, err)
	}
	return props
}

// TestVerifyRolledBack_PassesAfterRealRollback 正常路径：真回滚之后核验必须通过。
func TestVerifyRolledBack_PassesAfterRealRollback(t *testing.T) {
	dir, rtPath := newVerifyProject(t)
	a := New()

	if res, err := a.ApplyConfiguration(applyCtx(dir), map[string]interface{}{
		ParamGCServer: true, ParamGCConcurrent: false,
	}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if got := propsOfRuntimeConfig(t, rtPath); got["System.GC.Server"] != true {
		t.Fatalf("前置条件不成立：应用配置后 System.GC.Server 应为 true，实际 %v", got["System.GC.Server"])
	}
	if _, err := a.RollbackConfig(applyCtx(dir)); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("真回滚之后核验应通过，实际 %v", err)
	}
	// 文件内容必须回到实验前那份（逐字节）。
	if got := readFileOrFail(t, rtPath); got != verifyBaselineRuntimeConfig {
		t.Fatalf("回滚后 runtimeconfig.json 未恢复为实验前内容，实际:\n%s", got)
	}
}

// TestVerifyRolledBack_DetectsPendingSnapshot 快照没清（回滚没跑或中途失败）必须被查出。
//
// 这是「回滚函数报成功但什么都没做」的最常见形态：基线还在，
// 说明恢复动作压根没执行。
func TestVerifyRolledBack_DetectsPendingSnapshot(t *testing.T) {
	dir, _ := newVerifyProject(t)
	a := New()

	if res, err := a.ApplyConfiguration(applyCtx(dir), map[string]interface{}{ParamGCServer: true}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	// 故意不调 RollbackConfig（等价于回滚没生效）。
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("存在未回滚的 runtimeconfig 快照时核验必须失败")
	}
	if !strings.Contains(err.Error(), "仍未回滚") {
		t.Fatalf("错误文案应指出快照未清，实际 %v", err)
	}
}

// TestVerifyRolledBack_DetectsContentNotRestored 回滚报成功、文件也写了，
// 但写进去的不是实验前那份内容 —— 必须被逐键比对查出。
func TestVerifyRolledBack_DetectsContentNotRestored(t *testing.T) {
	dir, rtPath := newVerifyProject(t)
	a := New()

	if res, err := a.ApplyConfiguration(applyCtx(dir), map[string]interface{}{ParamGCServer: true}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if _, err := a.RollbackConfig(applyCtx(dir)); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	// 回滚之后有人（或某段清理/重建逻辑）又把候选内容写了回去。
	tampered := `{"runtimeOptions":{"tfm":"net8.0","configProperties":{"System.GC.Server":true}}}`
	if err := os.WriteFile(rtPath, []byte(tampered), 0o644); err != nil {
		t.Fatalf("篡改产物文件失败: %v", err)
	}
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("产物内容与实验前不一致时核验必须失败")
	}
	if !strings.Contains(err.Error(), "未恢复") {
		t.Fatalf("错误文案应指出参数未恢复，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "期望") || !strings.Contains(err.Error(), "实际") {
		t.Fatalf("错误文案应写清期望与实际，实际 %v", err)
	}
}

// TestVerifyRolledBack_DetectsResidualProperty 候选新增的键在回滚后仍有残留必须被查出。
//
// 这正是 writeRuntimeConfig「只 merge、不删键」的形态：基线里没有 System.GC.HeapHardLimit，
// 回滚把基线属性写回去了，但这个候选新增的键仍留在文件里 —— 环境没恢复到实验前。
func TestVerifyRolledBack_DetectsResidualProperty(t *testing.T) {
	dir, rtPath := newVerifyProject(t)
	a := New()

	if res, err := a.ApplyConfiguration(applyCtx(dir), map[string]interface{}{ParamGCHeapHardLimitMB: 2048}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if got := propsOfRuntimeConfig(t, rtPath); got["System.GC.HeapHardLimit"] == nil {
		t.Fatalf("前置条件不成立：应用配置后应写入 System.GC.HeapHardLimit，实际 %v", got)
	}
	if _, err := a.RollbackConfig(applyCtx(dir)); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	// 模拟「只 merge 不删键」：基线属性在，候选新增键也在。
	merged := `{"runtimeOptions":{"tfm":"net8.0","configProperties":{"System.GC.Server":false,"System.GC.HeapHardLimit":2147483648}}}`
	if err := os.WriteFile(rtPath, []byte(merged), 0o644); err != nil {
		t.Fatalf("写入残留形态文件失败: %v", err)
	}
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("候选新增的参数残留时核验必须失败")
	}
	if !strings.Contains(err.Error(), "残留") {
		t.Fatalf("错误文案应指出残留参数，实际 %v", err)
	}
}

// TestRollbackConfig_RemovesCandidateOnlyProperty 回滚必须撤销候选新增的键。
//
// 这条用例是针对「merge 无法删键」的真实缺陷：RollbackConfig 若仍走
// writeRuntimeConfig 的合并写回，候选新增的 System.GC.HeapHardLimit 会留在产物里 ——
// 那就等于「报成功但没恢复」。恢复实验前那份内容才是正确语义。
func TestRollbackConfig_RemovesCandidateOnlyProperty(t *testing.T) {
	dir, rtPath := newVerifyProject(t)
	a := New()

	if res, err := a.ApplyConfiguration(applyCtx(dir), map[string]interface{}{ParamGCHeapHardLimitMB: 2048}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	rb, err := a.RollbackConfig(applyCtx(dir))
	if err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	// 被恢复的产物文件要通过 restored_ 约定上报（用户需要知道改过哪个文件）。
	restored, _ := rb.Data["restored_runtime_config"].([]string)
	if len(restored) != 1 || restored[0] != rtPath {
		t.Fatalf("应报告被恢复的 runtimeconfig.json %s，实际 %v", rtPath, rb.Data["restored_runtime_config"])
	}
	if got := propsOfRuntimeConfig(t, rtPath); len(got) != 1 || got["System.GC.Server"] != false {
		t.Fatalf("回滚后 configProperties 应只剩实验前那一项，实际 %v", got)
	}
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("回滚后核验应通过，实际 %v", err)
	}
}

// TestVerifyRolledBack_DetectsFileCreatedWhereNoneExisted 实验前没有产物文件，
// 回滚后却出现了一个 —— 这是「路径算错、写到了不该去的地方」的形态。
func TestVerifyRolledBack_DetectsFileCreatedWhereNoneExisted(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "bin", "rsi-publish")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("创建发布目录失败: %v", err)
	}
	a := New()
	// 无 runtimeconfig.json 时应用配置不落盘（writeRuntimeConfig 提前返回）。
	if res, err := a.ApplyConfiguration(applyCtx(dir), map[string]interface{}{ParamGCServer: true}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if _, err := a.RollbackConfig(applyCtx(dir)); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("本来就无文件可写时核验应通过，实际 %v", err)
	}
	// 回滚之后目录里冒出一个 runtimeconfig.json。
	if err := os.WriteFile(filepath.Join(outDir, "Demo.runtimeconfig.json"), []byte(verifyBaselineRuntimeConfig), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("实验前不存在的产物文件在回滚后出现时必须核验失败")
	}
	if !strings.Contains(err.Error(), "却出现") {
		t.Fatalf("错误文案应指出多出的文件，实际 %v", err)
	}
}

// TestAssessRollback_CsharpVerifiedReachesEligible 端到端：真回滚 + 核验通过
// ⇒ FAILED 之外的正向结论 VERIFIED，且具备评价资格（这是「解除无法评价」的关键一步）。
func TestAssessRollback_CsharpVerifiedReachesEligible(t *testing.T) {
	dir, _ := newVerifyProject(t)
	a := New()
	if res, err := a.ApplyConfiguration(applyCtx(dir), map[string]interface{}{ParamGCServer: true}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	_, as, err := adapter.AssessRollback(a, applyCtx(dir))
	if err != nil {
		t.Fatalf("回滚不应报错: %v", err)
	}
	if as.Verdict != adapter.RollbackVerified {
		t.Fatalf("真回滚 + 核验通过应判 VERIFIED，实际 %+v", as)
	}
	if !as.Eligible() {
		t.Fatalf("VERIFIED 必须具备评价资格，实际 %+v", as)
	}
}

// TestAssessRollback_CsharpDirtyIsFailedEnvDirty 端到端：回滚写不进去（产物目录不可用）
// 且核验确认内容仍是候选 ⇒ 必须判 FAILED_ENV_DIRTY 并要求隔离（P0-2 的 7 状态体系）。
func TestAssessRollback_CsharpDirtyIsFailedEnvDirty(t *testing.T) {
	dir, rtPath := newVerifyProject(t)
	a := New()
	if res, err := a.ApplyConfiguration(applyCtx(dir), map[string]interface{}{ParamGCServer: true}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	// 让回滚写不进去：把发布目录整个换成一个同名普通文件（os.WriteFile 必报 ENOTDIR，
	// 与运行用户是否 root 无关）。
	outDir := filepath.Dir(rtPath)
	if err := os.RemoveAll(outDir); err != nil {
		t.Fatalf("删除发布目录失败: %v", err)
	}
	if err := os.WriteFile(outDir, []byte("not a dir"), 0o644); err != nil {
		t.Fatalf("占用发布目录路径失败: %v", err)
	}

	_, as, err := adapter.AssessRollback(a, applyCtx(dir))
	if err == nil {
		t.Fatal("回滚写失败时应返回回滚错误（供候选循环中止）")
	}
	if as.Verdict != adapter.RollbackFailedDirty {
		t.Fatalf("回滚失败且核验确认未恢复应判 FAILED_ENV_DIRTY，实际 %+v", as)
	}
	if as.Eligible() {
		t.Fatalf("FAILED_ENV_DIRTY 不得具备评价资格，实际 %+v", as)
	}
	if !as.RequiresIsolation {
		t.Fatalf("FAILED_ENV_DIRTY 必须要求隔离，实际 %+v", as)
	}
	if strings.TrimSpace(as.VerifyErr) == "" {
		t.Fatalf("应记录核验错误文本，实际 %+v", as)
	}
}
