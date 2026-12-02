package csharpadapter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件提供 C#/.NET 适配器内部的外部命令执行助手。
//
// 目标：所有 dotnet 相关外部命令（dotnet --version / restore / publish / 运行目标程序）
// 都带超时，避免 NuGet 还原卡在网络、MSBuild 死锁、目标程序 hang 等场景导致优化任务永久阻塞。
// dotnet restore + publish 首次执行可能很慢（几分钟到十几分钟），故构建超时默认 1800s。

const (
	// toolTimeout 是轻量查询类工具（dotnet --version 等）的默认超时。
	toolTimeout = 120 * time.Second
	// buildTimeoutDefault 是 dotnet publish/restore 的默认超时（首次还原 NuGet 包很慢）。
	buildTimeoutDefault = 1800 * time.Second
	// versionTimeout 是 `dotnet --version` 这类探活命令的超时（SDK 冷启动也可能数秒）。
	versionTimeout = 30 * time.Second
	// programTimeout 是运行被优化目标程序的超时（大负载 benchmark 可能运行数分钟）。
	programTimeout = 300 * time.Second
	// envDotnetBin 允许显式指定 dotnet 可执行文件路径。
	envDotnetBin = "RSI_DOTNET_BIN"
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
	if timeout <= 0 {
		timeout = toolTimeout
	}
	cctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if env != nil {
		cmd.Env = env
	}
	// WaitDelay 确保孙进程仍持有输出管道时 Wait 不会永久阻塞。
	cmd.WaitDelay = 500 * time.Millisecond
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
func startTool(dir string, env []string, timeout time.Duration, name string, args ...string) (*exec.Cmd, func(), error) {
	if timeout <= 0 {
		timeout = programTimeout
	}
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if env != nil {
		cmd.Env = env
	}
	cmd.WaitDelay = 500 * time.Millisecond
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

// dotnetBin 定位 dotnet 可执行文件（不保证存在）：
// RSI_DOTNET_BIN > ~/rsi-toolchain/dotnet/dotnet > ~/.dotnet/dotnet > PATH 中的 dotnet。
func dotnetBin() string {
	if p := strings.TrimSpace(os.Getenv(envDotnetBin)); p != "" {
		return p
	}
	candidates := []string{}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "rsi-toolchain", "dotnet", "dotnet"),
			filepath.Join(home, ".dotnet", "dotnet"),
		)
	}
	for _, cand := range candidates {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath("dotnet"); err == nil {
		return p
	}
	return ""
}

// dotnetInfo 探测 dotnet 是否可用及其版本（ok=false 表示本机没有可用 SDK）。
//
// 探测失败不 panic、不阻塞：大量单测/演示环境没有 .NET SDK，适配器必须优雅降级。
func dotnetInfo() (path, version string, ok bool) {
	bin := dotnetBin()
	if bin == "" {
		return "", "", false
	}
	out, err := runToolTimeout("", nil, versionTimeout, bin, "--version")
	if err != nil {
		return bin, "", false
	}
	return bin, strings.TrimSpace(string(out)), true
}

// dotnetProgram 返回本次执行要使用的 dotnet 命令名（D2：门禁按环境判定）。
//
//   - 本机执行（env 为 nil/local）→ 返回宿主探测到的绝对路径；探测不到时 ok=false，
//     由调用方给出可操作错误（与改造前完全一致，零回归）；
//   - docker/remote → 返回裸名 "dotnet"：容器内不存在宿主绝对路径，SDK 由镜像/远端提供，
//     宿主机有没有装 dotnet 与本次执行无关，因此不做宿主探测否决。
func dotnetProgram(env *adapter.Environment) (string, bool) {
	if !adapter.HostToolchainRequired(env) {
		return "dotnet", true
	}
	bin, _, ok := dotnetInfo()
	return bin, ok
}

// envPrefix 把「KEY=VALUE 环境变量 + 一条命令」拼成 shell 命令行。
//
// 容器/远端统一走 adapter.RunSpecified（`sh -c` 语义），因此运行时调优变量
// 用命令前缀注入而不是 exec.Cmd.Env，保证三条执行路径行为一致。
func envPrefix(env []string, command string) string {
	parts := make([]string, 0, len(env)+1)
	for _, kv := range env {
		parts = append(parts, envAssignment(kv))
	}
	parts = append(parts, command)
	return strings.Join(parts, " ")
}

// envAssignment 把 "KEY=VALUE" 渲染成 shell 前缀赋值（`KEY='VALUE'`）。
func envAssignment(kv string) string {
	idx := strings.Index(kv, "=")
	if idx <= 0 {
		return kv
	}
	return kv[:idx] + "=" + shellQuote(kv[idx+1:])
}

// shellJoin 把命令与参数拼成一条可被 `sh -c` 安全执行的命令行（单引号转义）。
//
// 远程/容器环境走 adapter.RunSpecified（shell 语义），必须避免参数里的空格/引号被误解释。
func shellJoin(args []string) string {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

// shellQuote 单引号包裹参数，内部的单引号用 '\” 转义。
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
