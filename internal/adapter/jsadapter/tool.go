package jsadapter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// 本文件提供 JavaScript/TypeScript 适配器内部的外部命令执行助手。
//
// 铁律：所有外部命令必须带超时（exec.CommandContext），避免 node / npm / tsc
// 等工具 hang 导致优化任务永久阻塞。常驻服务进程（serve）不在这里管理：
// 它的启动/停止/探活统一收敛到 adapter.StartServe / StopServe / CheckServeHealth
// （local 走宿主进程组，docker 走 serve 容器），适配器侧不再有第二份生命周期实现。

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
