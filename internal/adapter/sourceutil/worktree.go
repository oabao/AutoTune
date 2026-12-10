package sourceutil

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 本文件实现源码优化用的隔离 Worktree（D03 §6.2 Step 2）。
//
// 两个必须同时满足的约束（否则容器执行时源码优化必然失败）：
//  1. **可见性**：worktree 必须能被执行环境看见。执行层只挂载「本次执行的 WorkDir」
//     （`-v <hostWorkDir>:<containerWorkDir>`），因此当编译/运行环境是 docker 时，
//     worktree 必须建在宿主 workDir 之下（见 CreateWorktreeIn 的 baseDir 参数），
//     不能建在系统临时目录（容器内看不到，Docker Desktop 默认也不共享 /var/folders）。
//  2. **可构建性**：worktree 里只有源文件是不够的，必须带上工程清单
//     （Cargo.toml / *.csproj / package.json / composer.json …），否则
//     `cargo build` 会直接报 `could not find Cargo.toml in ...`。
//     清单文件由 ProjectManifests 按白名单挑选，不复制整个仓库。

// worktreeDirPattern 是 worktree 目录名前缀（MkdirTemp 追加随机后缀，天然并发唯一）。
const worktreeDirPattern = "rsi-worktree-"

// maxWorktreeManifestBytes 是单个清单文件的大小上限（包管理器锁文件可能很大，
// 但超过该值基本意味着选错了文件，宁可不复制也不要把 worktree 撑爆）。
const maxWorktreeManifestBytes = 16 << 20

// maxWorktreeManifests 是复制清单文件的数量上限（防止在巨型工程里复制出成百上千个工程文件）。
const maxWorktreeManifests = 32

// worktreeManifestNames 是各语言构建所需的工程清单文件名白名单（精确匹配）。
//
// 只收「构建必需」的声明文件：源码目录、产物目录、依赖缓存一律不进 worktree。
var worktreeManifestNames = map[string]bool{
	// Rust
	"Cargo.toml": true, "Cargo.lock": true,
	// JavaScript / TypeScript
	"package.json": true, "package-lock.json": true, "pnpm-lock.yaml": true,
	"yarn.lock": true, "tsconfig.json": true,
	// PHP
	"composer.json": true, "composer.lock": true,
	// C / C++
	"CMakeLists.txt": true, "Makefile": true, "makefile": true, "GNUmakefile": true,
	// Go
	"go.mod": true, "go.sum": true,
	// Python
	"pyproject.toml": true, "requirements.txt": true, "setup.py": true, "setup.cfg": true,
	// .NET 工程级配置
	"global.json": true, "Directory.Build.props": true, "Directory.Build.targets": true,
	"NuGet.config": true, "nuget.config": true, "NuGet.Config": true,
}

// worktreeManifestExts 是工程清单文件的后缀白名单（小写比较，覆盖多种项目类型）。
var worktreeManifestExts = map[string]bool{
	".csproj": true, ".fsproj": true, ".vbproj": true, ".sln": true,
	".props": true, ".targets": true,
}

// CreateWorktree 将源文件复制到独立临时目录（worktree），返回 worktree 根与清理函数。
//
// 这是「本机执行」的经典路径：worktree 建在系统临时目录，复制 relFile（保持相对结构，
// 如 examples/rust-demo/src/main.rs）并补上工程清单文件；Go 单文件程序额外生成最简 go.mod。
//
// 容器执行请用 CreateWorktreeIn 并传入 workDir 之下的 baseDir（否则容器内看不到 worktree）。
func CreateWorktree(workDir, relFile string) (root string, cleanup func(), err error) {
	return CreateWorktreeIn(workDir, relFile, "")
}

// CreateWorktreeIn 在 baseDir 下创建 worktree；baseDir 为空时退化为系统临时目录。
//
// baseDir 非空时必须位于「会被挂载进容器的宿主 workDir」之内（调用方负责判定，
// 见 agent.WorktreeBaseDir）：只有这样容器内才能看到 worktree 的源码。
//
// 返回的 cleanup 幂等，失败路径也会清理，保证不残留临时目录。
func CreateWorktreeIn(workDir, relFile, baseDir string) (root string, cleanup func(), err error) {
	if strings.TrimSpace(workDir) == "" || strings.TrimSpace(relFile) == "" {
		return "", nil, fmt.Errorf("worktree 需要 workDir 与 relFile")
	}
	if !filepath.IsLocal(relFile) || filepath.Clean(relFile) == "." {
		return "", nil, fmt.Errorf("worktree 源文件必须位于工程内: %q", relFile)
	}
	src := filepath.Join(workDir, relFile)
	if _, err := os.Stat(src); err != nil {
		return "", nil, fmt.Errorf("源文件不存在: %s", src)
	}
	root, err = makeWorktreeDir(baseDir)
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(root) }

	dst := filepath.Join(root, relFile)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		cleanup()
		return "", nil, err
	}
	if err := copyFile(src, dst); err != nil {
		cleanup()
		return "", nil, err
	}

	// 工程清单：没有它们，worktree 内的构建会在第一步就失败（找不到工程文件）。
	for _, rel := range ProjectManifests(workDir, relFile) {
		target := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			cleanup()
			return "", nil, err
		}
		if err := copyFile(filepath.Join(workDir, rel), target); err != nil {
			cleanup()
			return "", nil, err
		}
	}

	// Go 单文件程序：生成最简 go.mod，使 `go build ./examples/<p>` 在 worktree 根可执行。
	if strings.HasSuffix(relFile, ".go") {
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module rsi-worktree\n\ngo 1.22\n"), 0o644); err != nil {
			cleanup()
			return "", nil, err
		}
	}
	return root, cleanup, nil
}

// makeWorktreeDir 创建 worktree 目录：baseDir 为空走系统临时目录，否则建在 baseDir 之下。
//
// 不复用 /tmp 作为兜底：容器执行时若悄悄退化成临时目录，就会重新出现「容器内看不到 worktree」
// 的假成功，因此 baseDir 建不出来时直接报错，把问题暴露在创建工作tree 的这一步。
func makeWorktreeDir(baseDir string) (string, error) {
	if strings.TrimSpace(baseDir) == "" {
		return os.MkdirTemp("", worktreeDirPattern)
	}
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return "", fmt.Errorf("创建 worktree 父目录失败（%s）: %w", baseDir, err)
	}
	dir, err := os.MkdirTemp(baseDir, worktreeDirPattern)
	if err != nil {
		return "", fmt.Errorf("创建 worktree 目录失败（%s）: %w", baseDir, err)
	}
	return dir, nil
}

// ProjectManifests 返回 worktree 需要复制的工程清单文件（相对 workDir 的 '/' 路径，已排序）。
//
// 扫描范围是「relFile 所在目录 → 逐级向上直到 workDir 根」，但每级只挑白名单文件，
// 不递归进子目录：既能覆盖 `WorkDir=仓库根 + SourceDir=examples/xxx` 的布局
// （清单在 examples/xxx/Cargo.toml），也能覆盖 `WorkDir=工程根` 的布局（清单在根）。
//
// 不复制整个仓库：白名单之外的文件（源码、依赖缓存、构建产物）一律不进 worktree。
func ProjectManifests(workDir, relFile string) []string {
	root := strings.TrimSpace(workDir)
	rel := strings.TrimSpace(filepath.ToSlash(relFile))
	if root == "" || rel == "" {
		return nil
	}
	out := make([]string, 0, 4)
	seen := make(map[string]bool, 4)
	dir := filepath.Dir(filepath.FromSlash(rel))
	for {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err == nil {
			for _, e := range entries {
				if e.IsDir() || !isWorktreeManifest(e.Name()) {
					continue
				}
				if len(out) >= maxWorktreeManifests {
					break
				}
				candidate := filepath.ToSlash(filepath.Join(dir, e.Name()))
				if seen[candidate] {
					continue
				}
				info, statErr := e.Info()
				if statErr != nil || info.Size() > maxWorktreeManifestBytes {
					continue
				}
				seen[candidate] = true
				out = append(out, candidate)
			}
		}
		if dir == "." || dir == "" || dir == string(filepath.Separator) {
			break
		}
		dir = filepath.Dir(dir)
	}
	sort.Strings(out)
	return out
}

// isWorktreeManifest 判断文件名是否属于「构建必需的工程清单」白名单。
func isWorktreeManifest(name string) bool {
	if worktreeManifestNames[name] {
		return true
	}
	return worktreeManifestExts[strings.ToLower(filepath.Ext(name))]
}

// copyFile 复制单个文件。
func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

// CopyExtraLimits 是 CopyMatchingFiles 的规模上限。
//
// 必须设上限：worktree 是**临时副本**，用户工程里可能存在巨大的测试数据目录
// （录制流量、模型文件、数据集）。没有上限时一个极端工程能把磁盘写满，
// 而「复制测试资产」只是为了让 agent 能跑测试，不值这个代价。
type CopyExtraLimits struct {
	MaxFiles int
	MaxBytes int64
}

// DefaultCopyExtraLimits 是默认上限（2000 个文件 / 64MB）。
var DefaultCopyExtraLimits = CopyExtraLimits{MaxFiles: 2000, MaxBytes: 64 << 20}

// CopyMatchingFiles 把 srcRoot 下满足 match 的文件按相对路径复制到 dstRoot。
//
// 用途：worktree 默认只复制「目标源文件 + 工程清单」，对需要**运行测试**的场景不够 ——
// 测试文件不在副本里，agent 就没法自己跑测试，平台也没法比对测试文件是否被改动。
//
// 策略（match 由调用方提供）：本函数只管文件系统机制，不判断「什么算测试文件」——
// 那是调用方的领域知识，放在这里会让 sourceutil 依赖上层语义。
//
// 超限时**停止复制并如实返回**（copied/skipped），不静默成功：调用方需要知道
// 「副本里的测试资产是不完整的」，否则会得出「测试没改动」这种看似正常、实则没校验的结论。
func CopyMatchingFiles(srcRoot, dstRoot string, match func(rel string) bool, limits CopyExtraLimits) (copied int, skipped int, err error) {
	if strings.TrimSpace(srcRoot) == "" || strings.TrimSpace(dstRoot) == "" || match == nil {
		return 0, 0, fmt.Errorf("复制附加文件需要源目录、目标目录与匹配函数")
	}
	if limits.MaxFiles <= 0 {
		limits = DefaultCopyExtraLimits
	}
	var totalBytes int64
	walkErr := filepath.WalkDir(srcRoot, func(path string, d os.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			// 跳过依赖/构建/版本库目录，避免把 node_modules 里的测试文件也搬过来。
			if skipCopyDirs[name] || (strings.HasPrefix(name, ".") && name != "." && name != "..") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(srcRoot, path)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if !match(rel) {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			skipped++
			return nil
		}
		if copied >= limits.MaxFiles || totalBytes+info.Size() > limits.MaxBytes {
			skipped++
			return nil
		}
		dst := filepath.Join(dstRoot, filepath.FromSlash(rel))
		if merr := os.MkdirAll(filepath.Dir(dst), 0o755); merr != nil {
			return merr
		}
		if cerr := copyFile(path, dst); cerr != nil {
			skipped++
			return nil
		}
		copied++
		totalBytes += info.Size()
		return nil
	})
	return copied, skipped, walkErr
}

// skipCopyDirs 是复制附加文件时跳过的目录（依赖与构建产物，不是测试用例本体）。
var skipCopyDirs = map[string]bool{
	".git": true, ".rsi": true, ".hg": true, ".svn": true,
	"node_modules": true, "vendor": true, "dist": true, "build": true,
	"target": true, ".venv": true, "venv": true, "__pycache__": true,
	".next": true, ".nuxt": true, "coverage": true,
}
