package javaadapter

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// 本文件提供 Java 适配器内部的外部命令执行助手。
//
// 目标：把所有裸 `exec.Command` 替换为带超时的 `exec.CommandContext`，
// 避免 javac / java / jfr 等外部命令 hang 导致优化任务永久阻塞。
// 其中 `java -cp dir Main` 直接运行被优化的目标程序，是最高风险点。

const (
	// toolTimeout 是构建/分析类外部工具的默认超时（javac 编译、jfr 解析等）。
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
