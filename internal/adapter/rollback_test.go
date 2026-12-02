package adapter

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
)

// 本文件覆盖「实验结束后恢复用户工程文件」的契约（D03 §3.3 原则二安全阀）。
//
// 背景（真机事故）：适配器把候选配置写进用户工程文件（Rust 改 Cargo.toml），
// 但没有任何调用方回滚 → 用户的仓库被永久改写，还留下 *.rsi-orig 备份。

// fakeRollbackAdapter 是只实现回滚能力的假适配器（不实现完整 Adapter 接口也不影响断言，
// 因为 RollbackConfiguration 只做类型断言）。
type fakeRollbackAdapter struct {
	Adapter // 内嵌接口：未实现的方法会 panic，本用例只用到回滚相关路径

	res *Result
	err error
	// callCount 必须原子：TestRollbackTracker_ConcurrentSafe 会从 8 个 goroutine 并发调用
	// RollbackConfig（回滚可能来自实验循环与 defer 两处），普通 int 自增在 -race 下会报数据竞争。
	callCount atomic.Int64
}

func (f *fakeRollbackAdapter) RollbackConfig(ctx *Context) (*Result, error) {
	f.callCount.Add(1)
	return f.res, f.err
}

// plainAdapter 不实现 ConfigRollbacker（模拟只改内存配置的适配器）。
type plainAdapter struct{ Adapter }

// TestRollbackConfiguration_UnsupportedIsNoop 未实现回滚能力的适配器不应报错。
func TestRollbackConfiguration_UnsupportedIsNoop(t *testing.T) {
	out, err := RollbackConfiguration(plainAdapter{}, &Context{})
	if err != nil {
		t.Fatalf("不支持回滚时不应报错: %v", err)
	}
	if out.Supported {
		t.Fatalf("plainAdapter 不应被判定为支持回滚")
	}
}

// TestRollbackConfiguration_ReadsOutcome 适配器结果要能区分「没快照」与「真回滚了」。
func TestRollbackConfiguration_ReadsOutcome(t *testing.T) {
	// 无快照：rolled_back=false，files 为空。
	a := &fakeRollbackAdapter{res: &Result{Status: StatusSuccess, Data: map[string]interface{}{
		"rolled_back":         false,
		"restored_cargo_toml": []string{},
	}}}
	out, err := RollbackConfiguration(a, &Context{})
	if err != nil || !out.Supported || out.RolledBack || len(out.RestoredFiles) != 0 {
		t.Fatalf("无快照时应为 rolled_back=false 且无文件，实际 %+v err=%v", out, err)
	}

	// 有快照：rolled_back=true，带出被恢复的文件（用于展示给用户）。
	a = &fakeRollbackAdapter{res: &Result{Status: StatusSuccess, Data: map[string]interface{}{
		"rolled_back":         true,
		"restored_cargo_toml": []string{"/repo/examples/rust-demo/Cargo.toml"},
	}}}
	out, err = RollbackConfiguration(a, &Context{})
	if err != nil || !out.RolledBack {
		t.Fatalf("应读到 rolled_back=true，实际 %+v err=%v", out, err)
	}
	if len(out.RestoredFiles) != 1 || out.RestoredFiles[0] != "/repo/examples/rust-demo/Cargo.toml" {
		t.Fatalf("应带出被恢复的文件，实际 %v", out.RestoredFiles)
	}

	// 适配器返回 FAILED：转成 error 交给上层展示。
	a = &fakeRollbackAdapter{res: NewFailedResult("回滚 Cargo.toml 失败: permission denied")}
	if _, err := RollbackConfiguration(a, &Context{}); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("失败结果应转成 error，实际 %v", err)
	}
}

// TestRollbackTracker_Message 覆盖面向用户的文案：区分「已恢复」「失败」「无事可报」。
func TestRollbackTracker_Message(t *testing.T) {
	// 1) 什么都没发生 → 不刷事件。
	var empty RollbackTracker
	empty.Rollback(plainAdapter{}, &Context{})
	if msg := empty.Message(); msg != "" {
		t.Fatalf("无回滚内容时不应有文案，实际 %q", msg)
	}

	// 2) 恢复了文件 → 「已恢复被修改的工程文件：<path>」，且多个文件去重。
	var ok RollbackTracker
	a := &fakeRollbackAdapter{res: &Result{Status: StatusSuccess, Data: map[string]interface{}{
		"rolled_back":         true,
		"restored_cargo_toml": []string{"/repo/Cargo.toml"},
	}}}
	ok.Rollback(a, &Context{})
	ok.Rollback(a, &Context{}) // 幂等：重复回滚不应重复列出
	msg := ok.Message()
	if !strings.Contains(msg, "已恢复被修改的工程文件") || !strings.Contains(msg, "/repo/Cargo.toml") {
		t.Fatalf("文案应说明恢复了哪些文件，实际 %q", msg)
	}
	if strings.Count(msg, "/repo/Cargo.toml") != 1 {
		t.Fatalf("重复回滚不应重复列文件，实际 %q", msg)
	}

	// 3) 回滚失败 → 告警文案，且 Rollback 本身不返回 error（不能把任务判失败）。
	var bad RollbackTracker
	bad.Rollback(&fakeRollbackAdapter{res: NewFailedResult("permission denied")}, &Context{})
	msg = bad.Message()
	for _, want := range []string{"恢复被修改的工程文件失败", "permission denied", ".rsi-orig"} {
		if !strings.Contains(msg, want) {
			t.Errorf("失败文案应包含 %q，实际 %q", want, msg)
		}
	}

	// 4) Reset 后重新计时（任务复用同一 Runner 时不串台）。
	bad.Reset()
	if msg := bad.Message(); msg != "" {
		t.Fatalf("Reset 后不应再有文案，实际 %q", msg)
	}
}

// TestRollbackTracker_ConcurrentSafe 并发调用不 panic（回滚可能来自实验循环与 defer 两处）。
func TestRollbackTracker_ConcurrentSafe(t *testing.T) {
	var tr RollbackTracker
	a := &fakeRollbackAdapter{res: &Result{Status: StatusSuccess, Data: map[string]interface{}{
		"rolled_back":         true,
		"restored_cargo_toml": []string{"/repo/Cargo.toml"},
	}}}
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func(n int) {
			defer func() { done <- struct{}{} }()
			tr.Rollback(a, &Context{})
			_ = tr.Message()
			if n == 0 {
				tr.Reset()
			}
		}(i)
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	_ = fmt.Sprint(tr.Message())
}
