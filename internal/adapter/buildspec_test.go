package adapter

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRunShellCommand 校验正常执行路径保持原有行为（workDir 生效 + 输出被捕获）。
func TestRunShellCommand(t *testing.T) {
	dir := t.TempDir()
	out, err := RunShellCommand(dir, "pwd")
	if err != nil {
		t.Fatalf("RunShellCommand 意外失败: %v", err)
	}
	// macOS 上 /var 与 /private/var 存在符号链接差异，归一化后再比较。
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("解析临时目录失败: %v", err)
	}
	got, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("解析 pwd 输出失败: %v", err)
	}
	if want != got {
		t.Fatalf("workDir 未生效: want %q, got %q", want, got)
	}
}

// TestRunShellCommandExitError 校验非零退出码仍返回 *exec.ExitError（contract.go 依赖该类型断言）。
func TestRunShellCommandExitError(t *testing.T) {
	out, err := RunShellCommand("", "exit 3")
	if err == nil {
		t.Fatal("期望非零退出码返回错误，实际为 nil")
	}
	if _, ok := err.(*exec.ExitError); !ok {
		t.Fatalf("期望 *exec.ExitError，实际 %T: %v", err, err)
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		t.Fatalf("期望无输出，实际 %q", s)
	}
}

// TestRunShellCommandTimeout 校验超时会终止卡死命令并返回含「超时」字样的错误。
func TestRunShellCommandTimeout(t *testing.T) {
	start := time.Now()
	_, err := RunShellCommandTimeout("", "sleep 30", 200*time.Millisecond)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("期望超时返回错误，实际为 nil")
	}
	if !strings.Contains(err.Error(), "超时") {
		t.Fatalf("错误信息应包含「超时」，实际: %v", err)
	}
	// 若没有真正 kill 子进程，这里会阻塞约 30s；给 10s 宽限避免 CI 抖动误判。
	if elapsed > 10*time.Second {
		t.Fatalf("超时未生效，耗时 %s", elapsed)
	}
}

// TestRunShellCommandTimeoutFallback 校验 timeout <= 0 时回退默认超时而非立即取消。
func TestRunShellCommandTimeoutFallback(t *testing.T) {
	out, err := RunShellCommandTimeout("", "echo ok", 0)
	if err != nil {
		t.Fatalf("timeout<=0 应回退默认超时，实际失败: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "ok" {
		t.Fatalf("期望输出 ok，实际 %q", got)
	}
}

// TestRunShellCommandCapturesStderr 校验 stderr 与 stdout 合并捕获（原有 CombinedOutput 语义）。
func TestRunShellCommandCapturesStderr(t *testing.T) {
	out, err := RunShellCommand("", "echo to-stderr >&2; exit 1")
	if err == nil {
		t.Fatal("期望非零退出码返回错误，实际为 nil")
	}
	if got := strings.TrimSpace(string(out)); got != "to-stderr" {
		t.Fatalf("期望捕获 stderr 输出 to-stderr，实际 %q", got)
	}
}
