package phpadapter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// 本文件提供 PHP 适配器内部的外部命令执行助手。
//
// 铁律：所有外部命令必须带超时（context.WithTimeout），避免 php / composer /
// php-fpm 等工具 hang 导致优化任务永久阻塞。常驻服务进程（serve）不在这里管理：
// 启动/停止/探活统一收敛到 adapter.StartServe / StopServe / CheckServeHealth
// （local 走宿主进程组，docker 走 serve 容器），适配器侧不再有第二份生命周期实现。

const (
	// toolTimeout 是探测/分析类外部工具的默认超时（php --version、php -m、php -l 等）。
	toolTimeout = 120 * time.Second

	// defaultProgramTimeoutSeconds 是运行被优化目标程序的默认超时（秒）。
	// PHP CLI 的大负载 benchmark 可能运行数分钟；可通过 program_timeout_seconds 调整。
	defaultProgramTimeoutSeconds = 300
)

// environ 返回当前进程的环境变量（抽成函数便于统一替换语义）。
func environ() []string { return os.Environ() }

// phpBin 定位 PHP 可执行文件（RSI_PHP_BIN > PATH 中的 php）。
func phpBin() string {
	if p := strings.TrimSpace(os.Getenv("RSI_PHP_BIN")); p != "" {
		return p
	}
	return "php"
}

// composerBin 定位 composer 可执行文件（RSI_COMPOSER_BIN > PATH 中的 composer）。
func composerBin() string {
	if p := strings.TrimSpace(os.Getenv("RSI_COMPOSER_BIN")); p != "" {
		return p
	}
	return "composer"
}

// fpmBin 定位 php-fpm 可执行文件（RSI_PHP_FPM_BIN > PATH 中的 php-fpm）。
func fpmBin() string {
	if p := strings.TrimSpace(os.Getenv("RSI_PHP_FPM_BIN")); p != "" {
		return p
	}
	return "php-fpm"
}

// lookPath 是 exec.LookPath 的薄封装（保持单一入口，便于测试替换语义）。
func lookPath(name string) (string, error) {
	return exec.LookPath(name)
}

// runTool 带默认超时执行外部工具并返回合并输出（替代裸 exec.Command）。
func runTool(dir string, env []string, name string, args ...string) ([]byte, error) {
	return runToolTimeout(dir, env, toolTimeout, name, args...)
}

// runToolTimeout 带指定超时执行外部工具并返回合并输出。
//
// dir 非空时作为工作目录；env 非 nil 时整体替换进程环境变量（与 exec.Cmd.Env 语义一致）。
// 超时后 ctx 取消会终止子进程，错误信息包含「超时」字样，便于上层给出明确提示。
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
