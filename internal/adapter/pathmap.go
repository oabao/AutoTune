package adapter

import (
	"fmt"
	"path/filepath"
	"strings"
)

// 本文件解决「宿主路径 → 容器内路径表达」这一执行层契约问题。
//
// 背景（真机实测）：容器内并不存在宿主机上的绝对路径，把宿主绝对路径
// （如 /Users/zmb/study/RSIPlateform/examples/rust-demo/target/release/rust-demo）
// 拼进 `sh -c` 命令，容器里只会得到 `sh: not found`（exit 127）；
// 而改用相对容器工作目录的路径（./target/release/rust-demo）则一切正常。
//
// 关键基石：BuildSpec.SourceDir 使「run 的 workDir」（= WorkDir + SourceDir）
// 恰好就是被挂载进容器的宿主目录，因此「相对 workDir 的路径」在容器内天然有效。

// containerPathPrefix 是相对路径的强制前缀。
//
// 必须带 "./"：`sh` 对不含斜杠的词会做 PATH 查找（`rust-demo` → 去 PATH 里找命令），
// 加上 "./" 才明确表达「当前目录下的文件」。
const containerPathPrefix = "./"

// NeedsContainerPaths 判断该环境是否需要「容器内路径表达」（即 Kind == docker）。
//
// nil / local / remote 均返回 false：local 与宿主同机，绝对路径天然有效；
// remote 本轮未支持（执行前即被拒绝），不需要路径改写。
func NeedsContainerPaths(env *Environment) bool {
	return effectiveKind(env) == EnvDocker
}

// EnvPath 把宿主路径 p 转为「在 env 内可用的路径表达」。
//
// 语义（第二个返回值为 false 表示该路径在 env 内不可表达）：
//   - env 为 nil 或 Kind != docker（local/remote）→ 原样返回 (p, true)，保证既有行为零回归；
//   - Kind == docker：
//   - p 为空 → ("", true)；
//   - p 不是绝对路径（"node"/"dotnet"/"php"/"cargo" 这类裸名，或调用方已给出的相对路径）
//     → 原样返回 (p, true)，由容器内 PATH / 当前工作目录解析；
//   - p 是 workDir 之内的绝对路径 → 返回 ("./"+rel, true)，用 '/' 归一；
//   - p 是 workDir 之外的绝对路径 → 返回 (p, false)，由调用方（MustEnvPath）给出可操作错误；
//   - workDir 为空 → 无法构造相对路径，返回 (p, false)。
//
// 注意：返回值是「纯路径字符串」，调用方仍须自行做 shell 引用（如 shellQuote），
// 本函数不做任何转义，也不做任何字符串替换。
func EnvPath(env *Environment, hostWorkDir, p string) (string, bool) {
	if !NeedsContainerPaths(env) {
		return p, true
	}
	if strings.TrimSpace(p) == "" {
		return "", true
	}
	if !filepath.IsAbs(p) {
		// 裸命令名 / 已是相对路径：容器内可自行解析，保持原样。
		return p, true
	}
	if strings.TrimSpace(hostWorkDir) == "" {
		// 没有工作目录就没有挂载点，绝对路径无处安放。
		return p, false
	}
	rel, ok := WorkDirRelative(hostWorkDir, p)
	if !ok {
		return p, false
	}
	if rel == "." {
		// p 就是 workDir 本身：容器内即当前目录，带斜杠避免被当成命令名。
		return containerPathPrefix, true
	}
	return containerPathPrefix + rel, true
}

// MustEnvPath 是 EnvPath 的便捷版：不可表达时返回统一文案的 error。
//
// what 用于补充说明该路径是什么（如 "可执行文件"、"入口脚本"），拼在错误尾部，
// 便于用户定位是哪一项配置出了问题。
func MustEnvPath(env *Environment, hostWorkDir, p, what string) (string, error) {
	out, ok := EnvPath(env, hostWorkDir, p)
	if ok {
		return out, nil
	}
	subject := strings.TrimSpace(what)
	if subject == "" {
		subject = "该路径"
	}
	if strings.TrimSpace(hostWorkDir) == "" {
		// 没有 workDir 时「不在工作目录之内」说不通，给出真正的成因与修法。
		return "", fmt.Errorf("容器环境未声明工作目录，无法把路径 %s 表达为容器内相对路径；请为该环境配置 work_dir，或为该路径增加环境 Mounts（%s）", p, subject)
	}
	return "", fmt.Errorf(
		"路径 %s 不在工作目录 %s 之内，容器执行时不可见；请改用相对 work_dir 的路径，或为该路径增加环境 Mounts（%s）",
		p, hostWorkDir, subject)
}

// WorkDirRelative 计算 p 相对 workDir 的 '/'-分隔相对路径（纯函数，供单测）。
//
// 返回 ok=false 表示：入参为空、workDir 无法绝对化，或 p 越出 workDir（含 `..` 逃逸）。
// 同一路径返回 (".", true)。
//
// macOS 上 /tmp、/var 等是指向 /private/... 的符号链接，同一目录会有两种绝对路径写法；
// 这里对两侧都做「最长可解析前缀」的符号链接归一，避免误判越界。
func WorkDirRelative(workDir, p string) (string, bool) {
	base := strings.TrimSpace(workDir)
	target := strings.TrimSpace(p)
	if base == "" || target == "" {
		return "", false
	}
	baseNorm, ok := normalizeHostPath(base)
	if !ok {
		return "", false
	}
	targetNorm, ok := normalizeHostPath(target)
	if !ok {
		return "", false
	}
	rel, err := filepath.Rel(baseNorm, targetNorm)
	if err != nil {
		return "", false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// normalizeHostPath 把路径绝对化并尽力解析符号链接。
//
// 策略：先尝试整体 EvalSymlinks；失败（目标或中间目录尚不存在，例如编译产物还不存在）
// 时，向上找到第一个可解析的祖先目录，再把剩余部分原样拼回。
// EvalSymlinks 失败**不是**错误——路径不存在是常态，不能因此报错。
func normalizeHostPath(p string) (string, bool) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	abs = filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, true
	}
	dir, rest := abs, ""
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			// 已经到根目录仍解析不出，退化为绝对路径本身。
			return abs, true
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(resolved, rest), true
		}
	}
}

// sameHostPath 判断两个宿主路径是否指向同一位置（绝对化 + 符号链接归一后比较）。
func sameHostPath(a, b string) bool {
	left, ok := normalizeHostPath(a)
	if !ok {
		return false
	}
	right, ok := normalizeHostPath(b)
	if !ok {
		return false
	}
	return left == right
}
