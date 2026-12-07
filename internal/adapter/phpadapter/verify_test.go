package phpadapter

// 本文件覆盖 N41：PHP 适配器的 **RollbackConfigIsVerifiableNoop 声明**。
//
// # 为什么 PHP 可以声明「回滚可静态证明为无状态变更」
//
// ApplyConfiguration（phpadapter.go）只做两件事：
//
//	a.snapshot = copyConfig(ctx.Configuration)   // 内存快照
//	adapter.ApplyConfig(ctx, cfg)                // 合并进内存 map
//
// 它**不写任何文件**：既不改 php.ini，也不改 php-fpm 的 pool 配置，
// 配置只在运行时被翻译成 `-d key=value` / 环境变量注入。RollbackConfig 同样只改内存
// （ctx.Configuration = copyConfig(a.snapshot)）。所以本适配器的配置回滚
// 天然没有外部状态需要核对 —— 这是代码路径可静态证明的事实，不是「大概没事」。
//
// # 声明范围必须窄化（这一点很关键）
//
// 本声明只覆盖「**本次配置回滚**」：配置路径零文件副作用。
// 它**不**覆盖实验期间由 serve 进程写入 `<work_dir>/.rsi/` 的 php-fpm pool 配置
// （writeServeFPMConfig）—— 那是 serve 生命周期的清理责任（N38 记录过），
// 与配置回滚是两条独立的路径。把 `.rsi/` 残留一起盖进「无副作用」里是不诚实的：
// 一旦 serve 进程清理失败，用户目录里就会留下文件，而本声明并不能证明那里干净。
//
// 同理，source.go 里 L3 源码补丁的 os.WriteFile（改写用户 .php 源文件）
// 也不属于「本次配置回滚」的范围 —— 它由源码补丁阶段自己的回滚与核验负责。
//
// 换句话说：
//
//	能证明：配置回滚这一步不碰磁盘，因此「回滚后配置环境与实验前一致」恒成立。
//	不能证明：serve 进程的临时文件（.rsi/）、L3 源码补丁的源文件改动，
//	          这两者需要各自的清理/核验机制。

import (
	"context"
	"os"
	"testing"

	"rsi-platform/internal/adapter"
)

// TestRollbackConfigIsVerifiableNoop_DeclaresCapability PHP 必须声明「回滚无状态变更」，
// 且**不得**伪造一个 VerifyRolledBack 实现（那才是假证据）。
func TestRollbackConfigIsVerifiableNoop_DeclaresCapability(t *testing.T) {
	a := New()
	decl, ok := any(a).(adapter.RollbackConfigNoopDeclarer)
	if !ok {
		t.Fatal("PHP 适配器必须实现 adapter.RollbackConfigNoopDeclarer")
	}
	if !decl.RollbackConfigIsVerifiableNoop(context.Background()) {
		t.Fatal("PHP 的配置回滚无外部状态变更，声明应为 true")
	}
	// 声明免核验 ≠ 伪造核验。若本适配器也实现了 RollbackVerifier，
	// AssessRollback 会优先走「核验」路径，那份核验只能是恒真 —— 反而更弱。
	if _, isVerifier := any(a).(adapter.RollbackVerifier); isVerifier {
		t.Fatal("PHP 不应实现 VerifyRolledBack：配置回滚无外部状态，伪造核验是假证据")
	}
}

// TestAssessRollback_PhpIsVerifiedNoop 端到端：走统一的判定实现，
// 结论必须是 VERIFIED_NOOP 且具备评价资格（这是解除「无法评价」的那一格）。
func TestAssessRollback_PhpIsVerifiedNoop(t *testing.T) {
	a := New()
	ctx := &adapter.Context{
		WorkDir:       t.TempDir(),
		Configuration: map[string]interface{}{paramMemoryLimitMB: 256},
	}
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		paramMemoryLimitMB: 2048,
		paramOpcacheJIT:    "tracing",
	}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if v, _ := configInt(ctx, paramMemoryLimitMB); v != 2048 {
		t.Fatalf("前置条件不成立：应用后 memory_limit 应为 2048，实际 %d", v)
	}

	out, as, err := adapter.AssessRollback(a, ctx)
	if err != nil {
		t.Fatalf("回滚不应报错: %v", err)
	}
	if as.Verdict != adapter.RollbackVerifiedNoop {
		t.Fatalf("应判 VERIFIED_NOOP，实际 %+v", as)
	}
	if !as.Eligible() {
		t.Fatalf("VERIFIED_NOOP 必须具备评价资格，实际 %+v", as)
	}
	if !out.Supported || !out.RolledBack {
		t.Fatalf("应报告已执行回滚，实际 %+v", out)
	}
	// 声明之外仍然要有事实：内存配置确实回到实验前。
	if v, _ := configInt(ctx, paramMemoryLimitMB); v != 256 {
		t.Fatalf("回滚后 memory_limit 应恢复为 256，实际 %d", v)
	}
	if _, ok := ctx.Configuration[paramOpcacheJIT]; ok {
		t.Fatalf("回滚后不应保留候选新增参数，实际 %v", ctx.Configuration)
	}
}

// TestApplyRollback_ConfigPathTouchesNoFiles 是 Noop 声明的**事实依据**：
// 配置应用与配置回滚在 work_dir 里不产生任何文件（这就是「可静态证明」的可执行证据）。
//
// 注意范围：本用例只覆盖配置路径。serve 进程写的 .rsi/ 不在这里，
// 那属于 serve 生命周期，不能用本用例的结论去覆盖。
func TestApplyRollback_ConfigPathTouchesNoFiles(t *testing.T) {
	dir := t.TempDir()
	a := New()
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{paramMemoryLimitMB: 256},
	}
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{paramMemoryLimitMB: 2048}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if entries := listDir(t, dir); len(entries) != 0 {
		t.Fatalf("配置应用不应在 work_dir 产生文件，实际 %v", entries)
	}
	if _, err := a.RollbackConfig(ctx); err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if entries := listDir(t, dir); len(entries) != 0 {
		t.Fatalf("配置回滚不应在 work_dir 产生文件，实际 %v", entries)
	}
}

// listDir 列出目录内的条目名（目录不存在时返回空）。
func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读取目录 %s 失败: %v", dir, err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}
