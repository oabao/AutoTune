package jsadapter

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

// 本文件负责「把运行时证据探针装进被分析工程」。
//
// # 为什么探针要落到被测工程目录里，而不是编译进平台进程
//
// 探针是一个 Node 模块，必须由 **被分析的那个 node 进程**（以及它 fork 出的 worker）
// 加载。而该进程可能跑在本机，也可能跑在容器里（runtime 环境声明了 docker）。
// 容器只挂载了宿主的工作目录，宿主临时目录（os.MkdirTemp）在容器里根本不存在——
// 把探针写在 /tmp 下，本地能跑、容器里必然 `Cannot find module`。
// 因此探针与会话产物统一放在工程根之下的 `.rsi/` 子树：
//
//	<root>/.rsi/probe/rsi_probe.cjs      ← 探针模块（--require 的目标）
//	<root>/.rsi/evidence/                ← 证据与诊断报告（agent 要读的就是这里）
//
// 用 `.rsi` 前缀的两条理由：
//  1. 点是隐藏目录，任何 `node_modules` / 构建 / 打包工具默认忽略，不影响被测工程；
//  2. 平台自己的 worktree 约定（internal/agent 的 worktreeDirName）也用 `.rsi/worktrees`，
//     命名一致，用户一眼能认出「这是 RSI 的东西，不是我的源码」。

//go:embed probe/rsi_probe.cjs
var probeSource []byte

// probeFileName 是探针模块的文件名（--require 的目标）。
const probeFileName = "rsi_probe.cjs"

// evidenceRootName 是工程内 RSI 私有子树的目录名。
const evidenceRootName = ".rsi"

// evidenceProbeDir 返回探针目录（相对工程根）。
func evidenceProbeDir() string { return filepath.Join(evidenceRootName, "probe") }

// evidenceOutputDir 返回证据输出目录（相对工程根）。
func evidenceOutputDir() string { return filepath.Join(evidenceRootName, "evidence") }

// evidenceProbeRelPath 返回探针模块相对工程根的路径（统一用 '/'，供命令行表达）。
func evidenceProbeRelPath() string {
	return filepath.ToSlash(filepath.Join(evidenceProbeDir(), probeFileName))
}

// installProbe 把内嵌的探针模块写入工程根之下，返回其绝对路径。
//
// 每次采集都重写一遍：探针是平台产物而非用户文件，重写保证「跑的是当前版本的探针」，
// 避免上一轮遗留的旧探针让本轮诊断拿到不存在的字段（静默降级最难排查）。
func installProbe(root string) (string, error) {
	dir := filepath.Join(root, evidenceProbeDir())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建探针目录失败（%s）: %w", dir, err)
	}
	path := filepath.Join(dir, probeFileName)
	if err := os.WriteFile(path, probeSource, 0o644); err != nil {
		return "", fmt.Errorf("写入探针模块失败（%s）: %w", path, err)
	}
	return path, nil
}

// ensureEvidenceDir 创建证据输出目录（相对工程根），返回绝对路径。
func ensureEvidenceDir(root string) (string, error) {
	dir := filepath.Join(root, evidenceOutputDir())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建证据目录失败（%s）: %w", dir, err)
	}
	return dir, nil
}
