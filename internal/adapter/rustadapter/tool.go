package rustadapter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// 本文件提供 Rust 适配器内部的外部命令执行助手。
//
// 目标：所有 cargo/rustc 相关外部命令（cargo --version / build / 运行目标程序）
// 都带超时，避免 crate 下载卡在网络上、bond 链接器死锁、目标程序 hang 等场景
// 导致优化任务永久阻塞。`cargo build --release` 首次执行经常超过默认 600s（要拉 crate
// 并编译依赖树），故构建超时默认 1800s。

const (
	// toolTimeout 是轻量查询类工具（cargo --version 等）的默认超时。
	toolTimeout = 120 * time.Second
	// buildTimeoutDefault 是 cargo build 的默认超时（首次编译依赖树很慢）。
	buildTimeoutDefault = 1800 * time.Second
	// versionTimeout 是 `cargo --version` 这类探活命令的超时（冷启动也可能数秒）。
	versionTimeout = 30 * time.Second
	// programTimeout 是运行被优化目标程序的超时（大负载 benchmark 可能运行数分钟）。
	programTimeout = 300 * time.Second
	// envCargoBin 允许显式指定 cargo 可执行文件路径。
	envCargoBin = "RSI_CARGO_BIN"
)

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

// cargoBin 定位 cargo 可执行文件（不保证存在）：
// RSI_CARGO_BIN > ~/rsi-toolchain/cargo/bin/cargo > ~/.cargo/bin/cargo > PATH 中的 cargo。
func cargoBin() string {
	if p := strings.TrimSpace(os.Getenv(envCargoBin)); p != "" {
		return p
	}
	candidates := make([]string, 0, 2)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "rsi-toolchain", "cargo", "bin", "cargo"),
			filepath.Join(home, ".cargo", "bin", "cargo"),
		)
	}
	for _, cand := range candidates {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath("cargo"); err == nil {
		return p
	}
	return ""
}

// cargoInfo 探测 cargo 是否可用及其版本（ok=false 表示本机没有可用 Rust 工具链）。
//
// 探测失败不 panic、不阻塞：大量单测/演示环境没有 cargo，适配器必须优雅降级。
func cargoInfo() (path, version string, ok bool) {
	bin := cargoBin()
	if bin == "" {
		return "", "", false
	}
	out, err := runToolTimeout("", nil, versionTimeout, bin, "--version")
	if err != nil {
		return bin, "", false
	}
	return bin, strings.TrimSpace(string(out)), true
}

// rustcInfo 探测 rustc 版本（cargo 存在但 rustc 缺失属于安装异常，仅供诊断展示）。
func rustcInfo() (version string, ok bool) {
	out, err := runToolTimeout("", nil, versionTimeout, "rustc", "--version")
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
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

// envAssignment 把 "KEY=VALUE" 渲染成 shell 可变前缀赋值（`KEY='VALUE'`）。
func envAssignment(kv string) string {
	idx := strings.Index(kv, "=")
	if idx <= 0 {
		return kv
	}
	return kv[:idx] + "=" + shellQuote(kv[idx+1:])
}

// buildEnvPrefix 把「构建期环境变量 + 命令」拼成一条 shell 命令行。
//
// 之所以用命令行前缀而不是纯 exec.Cmd.Env：构建命令统一走 adapter.RunSpecified
// （`sh -c` 语义），这样本机/容器/远程三条执行路径的行为完全一致。
func buildEnvPrefix(env []string, args []string) string {
	parts := make([]string, 0, len(env)+1)
	for _, kv := range env {
		parts = append(parts, envAssignment(kv))
	}
	parts = append(parts, shellJoin(args))
	return strings.Join(parts, " ")
}

// buildEnv 返回构建期需要注入的环境变量（当前只有 RUSTFLAGS）。
func buildEnv(cfg map[string]interface{}) []string {
	if flags := rustFlags(cfg); flags != "" {
		return []string{"RUSTFLAGS=" + flags}
	}
	return nil
}
