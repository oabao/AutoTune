package cppadapter

import (
	"context"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

// 本文件提供 C++ 适配器内部的外部命令执行助手。
//
// 目标：把所有裸 `exec.Command` 替换为带超时的执行方式，避免 g++ / sample /
// 被优化的目标程序 hang 导致优化任务永久阻塞。
// 其中 `cpp-demo-bin` 直接是被优化的目标程序，是最高风险点：
// 一处是前台执行（runToolTimeout），另一处是采样场景的后台启动（startTool）。

const (
	// toolTimeout 是构建/分析类外部工具的默认超时（g++ 编译、sample 采样等）。
	toolTimeout = 120 * time.Second
	// programTimeout 是运行被优化目标程序的超时（大负载 benchmark 可能运行数分钟）。
	programTimeout = 300 * time.Second
)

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

// startTool 后台启动外部程序，保留 `cmd.Start()` 的「立即返回」语义，
// 同时附加「最长存活时间」保护：超过 timeout 仍未结束就强制 kill，避免无限挂起。
//
// 返回的进程由调用方负责（典型用法 `defer stop()`）：stop 幂等，
// 会停止看门狗、kill 进程（若仍存活）并回收子进程，避免僵尸进程。
// 超时被强制终止时，调用方可通过 cmd.ProcessState 观察到失败。
func startTool(dir string, env []string, timeout time.Duration, name string, args ...string) (*exec.Cmd, func(), error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if env != nil {
		cmd.Env = env
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	// watchdog：到点后强制终止子进程（Kill 幂等，进程已退出时返回错误可忽略）。
	timer := time.AfterFunc(timeout, func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	var once sync.Once
	stop := func() {
		once.Do(func() {
			timer.Stop()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			// 回收子进程，避免僵尸（Kill 之后 Wait 会立即返回）。
			_ = cmd.Wait()
		})
	}
	return cmd, stop, nil
}
