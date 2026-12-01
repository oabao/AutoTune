package jsadapter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// 本文件提供 JavaScript/TypeScript 适配器内部的外部命令执行助手。
//
// 铁律：所有外部命令必须带超时（exec.CommandContext），避免 node / npm / tsc
// 等工具 hang 导致优化任务永久阻塞。唯一例外是 Start 启动的常驻服务进程：
// 它是「长时间存活」的目标程序，生命周期由 Stop 终结（见 startProcess）。

const (
	// toolTimeout 是构建/分析类外部工具的默认超时（node --version、tsc、--cpu-prof 等）。
	toolTimeout = 120 * time.Second

	// defaultProgramTimeoutSeconds 是运行被优化目标程序的默认超时（秒）。
	// Node 程序的大负载 benchmark 可能运行数分钟；可通过 program_timeout_seconds 参数调整。
	defaultProgramTimeoutSeconds = 300
)

// environ 返回当前进程的环境变量（抽成函数便于测试与统一替换语义）。
func environ() []string { return os.Environ() }

// runTool 带默认超时执行外部工具并返回合并输出（替代裸 exec.Command）。
func runTool(dir string, env []string, name string, args ...string) ([]byte, error) {
	return runToolTimeout(dir, env, toolTimeout, name, args...)
}

// runToolTimeout 带指定超时执行外部工具并返回合并输出。
//
// dir 非空时作为工作目录；env 非 nil 时整体替换进程环境变量（与 exec.Cmd.Env 语义一致）。
// 超时后 ctx 取消会终止子进程，返回的错误包含「超时」字样，便于上层识别并给出明确提示。
func runToolTimeout(dir string, env []string, timeout time.Duration, name string, args ...string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	if cctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("工具 %s 执行超时（%s）", name, timeout)
	}
	return out, err
}

// startProcess 启动一个常驻后台进程（Node HTTP 服务 / cluster 主进程场景）。
//
// 与 runTool 的差异：Start 的目标程序是「长生命周期」进程，不能用超时约束，
// 因此这里保留裸 cmd.Start() 语义；Stop 会调用 terminateProcess 终结进程组。
// 子进程被放入独立进程组（Setpgid），保证 node cluster fork 出的 worker 子进程
// 能被一并清理，避免端口/内存泄漏。
func startProcess(dir string, env []string, name string, args ...string) (*exec.Cmd, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if env != nil {
		cmd.Env = env
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// terminateProcess 终止进程及其整个进程组（先 SIGTERM，宽限期后 SIGKILL）。
//
// 返回 nil 表示进程已退出或已被回收（幂等）。
func terminateProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	// 先礼后兵：SIGTERM 给目标程序留出优雅退出（关闭 HTTP 监听、flush 日志）的机会。
	if err := syscall.Kill(-pid, syscall.SIGTERM); err != nil {
		// 进程组不存在时退回单进程信号，仍失败则说明进程已退出。
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(3 * time.Second):
	}
	// 宽限期后仍未退出：强制终止整个进程组。
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	return nil
}
