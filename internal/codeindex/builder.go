package codeindex

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"rsi-platform/internal/adapter/sourceutil"
)

// 本文件实现项目级索引构建：
// 目录遍历（大仓库保护）→ 单文件解析 → 跨文件符号聚合 → 反向索引。
//
// 构建流程（Build）：
//  1. filepath.WalkDir 遍历 root，跳过 ExcludeDirs / 非目标扩展名 / 超大文件 / 软链接；
//  2. 每个文件读入内存 → sourceutil.ParseModel 得到函数与类；
//  3. 函数/类转 Symbol；调用关系 = 单文件精确调用（AST/正则）∪ 跨文件候选（body 扫描）；
//  4. 用**全项目符号名集合**解析候选，得到真正的 Calls（这一步才把跨文件边建起来）；
//  5. finalize 建立反向索引 CalledBy 与检索用的正/反向名索引。

// BuildOptions 建索引选项。
type BuildOptions struct {
	// Extensions 参与索引的文件扩展名，如 [".cpp",".h",".cc",".hpp"]；
	// 为空时按 language 推断默认值（见 DefaultExtensions）。
	Extensions []string
	// ExcludeDirs 跳过的目录名（如 build / third_party / node_modules）；
	// 为空时用 DefaultExcludeDirs。
	ExcludeDirs []string
	// MaxFiles 最多索引文件数（防止巨型仓库撑爆内存），0 = 默认 5000。
	MaxFiles int
	// MaxFileSizeBytes 单文件超过此大小跳过，0 = 默认 2MB。
	MaxFileSizeBytes int64
	// FollowSymlinks 是否跟随软链接，默认 false。
	FollowSymlinks bool
}

// DefaultExcludeDirs 默认跳过的目录（构建产物、三方依赖、隐藏目录、测试目录）。
var DefaultExcludeDirs = []string{
	"build", "dist", "target", "out", "bin", "obj",
	"third_party", "thirdparty", "vendor", "node_modules",
	".git", ".svn", "test", "tests", "__pycache__", ".idea", ".vscode",
}

const (
	// defaultMaxFiles 是默认的最大索引文件数。
	defaultMaxFiles = 5000
	// defaultMaxFileSizeBytes 是默认的单文件大小上限（2MB）。
	defaultMaxFileSizeBytes int64 = 2 << 20
	// maxCallsPerSymbol 是单符号保留的调用边上限（防止个别巨型函数把索引撑爆）。
	maxCallsPerSymbol = 256
	// detectLanguageMaxEntries 是语言推断时最多扫描的文件系统条目数。
	detectLanguageMaxEntries = 4000
)

// pendingSymbol 是构建期的中间符号：Symbol + 尚未解析的调用候选。
type pendingSymbol struct {
	sym   Symbol
	cands []string
}

// builder 是一次建索引过程的可变状态。
type builder struct {
	root     string
	lang     sourceutil.Language
	langName string
	opts     BuildOptions

	exts    map[string]bool
	exclude map[string]bool

	files   []string
	syms    []pendingSymbol
	skips   map[string]int
	skipped int
}

// Build 遍历 root 建立跨文件代码索引。
//
// 单个文件的读取/解析失败不会中断整体建索引（跳过并计入 SkipReasons），
// 只有 root 本身不可用（不存在/不是目录/无权限）才返回 error。
func Build(root string, lang sourceutil.Language, opts BuildOptions) (*Index, error) {
	if strings.TrimSpace(lang.Name) == "" {
		return nil, errors.New("codeindex: 未指定语言")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("codeindex: 解析目录失败: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("codeindex: 目录不可用: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("codeindex: %s 不是目录", abs)
	}

	b := &builder{
		root:     abs,
		lang:     lang,
		langName: lang.Name,
		opts:     normalizeBuildOptions(opts, lang.Name),
		skips:    make(map[string]int, 8),
	}
	b.exts = make(map[string]bool, len(b.opts.Extensions))
	for _, e := range b.opts.Extensions {
		ext := strings.ToLower(strings.TrimSpace(e))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		b.exts[ext] = true
	}
	b.exclude = make(map[string]bool, len(b.opts.ExcludeDirs))
	for _, d := range b.opts.ExcludeDirs {
		if name := strings.TrimSpace(d); name != "" {
			b.exclude[strings.ToLower(name)] = true
		}
	}
	if err := b.walk(); err != nil {
		return nil, err
	}
	return b.result(), nil
}

// normalizeBuildOptions 填充默认值。
func normalizeBuildOptions(opts BuildOptions, langName string) BuildOptions {
	out := opts
	if len(out.Extensions) == 0 {
		out.Extensions = DefaultExtensions(langName)
	}
	if len(out.ExcludeDirs) == 0 {
		out.ExcludeDirs = DefaultExcludeDirs
	}
	if out.MaxFiles <= 0 {
		out.MaxFiles = defaultMaxFiles
	}
	if out.MaxFileSizeBytes <= 0 {
		out.MaxFileSizeBytes = defaultMaxFileSizeBytes
	}
	return out
}

// skip 记录一次跳过事件（原因 + 总数）。
func (b *builder) skip(reason string) {
	b.skips[reason]++
	b.skipped++
}

// walk 遍历目录并索引目标文件。
func (b *builder) walk() error {
	return filepath.WalkDir(b.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			b.skip(skipWalkError)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path == b.root {
				return nil
			}
			if b.exclude[strings.ToLower(d.Name())] {
				b.skip(skipExcludedDir)
				return fs.SkipDir
			}
			return nil
		}
		if !b.matchExt(d.Name()) {
			return nil // 非目标扩展名：属于正常过滤，不计数
		}
		if len(b.files) >= b.opts.MaxFiles {
			b.skip(skipMaxFiles)
			return fs.SkipAll
		}
		info, statErr := b.fileInfo(path, d)
		if statErr != nil {
			b.skip(skipStatError)
			return nil
		}
		if info.Size() > b.opts.MaxFileSizeBytes {
			b.skip(skipTooLarge)
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			b.skip(skipReadError)
			return nil
		}
		rel, relErr := filepath.Rel(b.root, path)
		if relErr != nil {
			b.skip(skipPathError)
			return nil
		}
		rel = filepath.ToSlash(rel)
		b.files = append(b.files, rel)
		b.indexFile(rel, string(src))
		return nil
	})
}

// fileInfo 取文件大小信息（软链接按需解析到目标）。
func (b *builder) fileInfo(path string, d fs.DirEntry) (fs.FileInfo, error) {
	if d.Type()&os.ModeSymlink != 0 {
		if !b.opts.FollowSymlinks {
			b.skip(skipSymlink)
			return nil, os.ErrInvalid
		}
		return os.Stat(path) // 跟随到目标
	}
	return d.Info()
}

// matchExt 判断文件名扩展名是否参与索引。
func (b *builder) matchExt(name string) bool {
	return b.exts[strings.ToLower(filepath.Ext(name))]
}

// indexFile 解析单个文件并收集符号（跨文件调用候选在此时一并采集）。
func (b *builder) indexFile(rel, src string) {
	model := sourceutil.ParseModel(src, b.lang, "", rel)
	lines := strings.Split(src, "\n")
	found := 0
	for _, mod := range model.Modules {
		for _, f := range mod.Functions {
			if f.Name == "" {
				continue
			}
			cands := make([]string, 0, len(f.Calls)+8)
			cands = append(cands, f.Calls...)
			// 补充「跨文件候选」：解析器只返回本文件内调用，这里扫函数体拿全量候选。
			cands = append(cands, extractCallCandidates(bodySegment(lines, f.LineStart, f.LineEnd), b.langName)...)
			kind := KindFunction
			if f.Owner != "" {
				kind = KindMethod // 无类信息时先按 owner 判定，finalize 会再校正命名空间函数
			}
			b.syms = append(b.syms, pendingSymbol{
				sym: Symbol{
					Name:          f.Name,
					QualifiedName: f.QualifiedName,
					Kind:          kind,
					File:          rel,
					LineStart:     f.LineStart,
					LineEnd:       f.LineEnd,
					Language:      b.langName,
					Owner:         f.Owner,
				},
				cands: cands,
			})
			found++
		}
	}
	for _, c := range model.Classes {
		if c.Name == "" {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(c.Kind))
		if kind == "" {
			kind = KindClass
		}
		b.syms = append(b.syms, pendingSymbol{
			sym: Symbol{
				Name:          c.Name,
				QualifiedName: c.QualifiedName,
				Kind:          kind,
				File:          rel,
				LineStart:     c.LineStart,
				LineEnd:       c.LineEnd,
				Language:      b.langName,
				Owner:         ownerOf(c.QualifiedName),
			},
		})
		found++
	}
	if found == 0 {
		// 解析成功但没有符号：多为纯声明头文件/空文件，记录以便观测，不算错误。
		b.skip(skipNoSymbols)
	}
}

// bodySegment 按 1-based 行号区间切出源码片段（用于调用候选提取）。
func bodySegment(lines []string, lineStart, lineEnd int) string {
	if lineStart < 1 || len(lines) == 0 {
		return ""
	}
	start := lineStart - 1
	if start >= len(lines) {
		return ""
	}
	end := lineEnd
	if end <= lineStart {
		end = lineStart
	}
	if end > len(lines) {
		end = len(lines)
	}
	return strings.Join(lines[start:end], "\n")
}

// result 把构建期符号收敛为 Index。
func (b *builder) result() *Index {
	// 1) 全项目符号名集合（简单名 + 限定名末段），用于解析调用候选。
	nameSet := make(map[string]bool, len(b.syms))
	for i := range b.syms {
		nameSet[b.syms[i].sym.Name] = true
		if seg := lastSegment(b.syms[i].sym.QualifiedName); seg != "" {
			nameSet[seg] = true
		}
	}

	// 2) 解析候选 → Symbol.Calls（跨文件边在这一步成立）。
	flat := make([]Symbol, 0, len(b.syms))
	for i := range b.syms {
		sym := b.syms[i].sym
		for _, cand := range b.syms[i].cands {
			callee := stripQualifier(cand)
			if callee == "" || callee == sym.Name || !nameSet[callee] {
				continue
			}
			sym.Calls = appendUnique(sym.Calls, callee)
			if len(sym.Calls) >= maxCallsPerSymbol {
				break
			}
		}
		flat = append(flat, sym)
	}

	// 3) 确定性排序后建立派生结构。
	sort.SliceStable(flat, func(i, j int) bool { return lessSymbol(flat[i], flat[j]) })
	files := make([]string, len(b.files))
	copy(files, b.files)
	sort.Strings(files)
	files = dedupStrings(files)

	idx := &Index{
		Root:         b.root,
		BuiltAt:      time.Now().UTC(),
		SkippedCount: b.skipped,
		SkipReasons:  b.skips,
		Files:        files,
	}
	idx.finalize(flat)
	return idx
}

// dedupStrings 去重已排序的字符串切片。
func dedupStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for i, s := range in {
		if i > 0 && s == in[i-1] {
			continue
		}
		out = append(out, s)
	}
	return out
}

// DetectLanguage 通过统计目录下目标文件的扩展名推断主导语言（最多扫描 4000 个条目）。
//
// 只识别 sourceutil 已支持的语言（go / python / cpp / java）。返回归一化语言名。
func DetectLanguage(root string, opts BuildOptions) (string, bool) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	if info, statErr := os.Stat(abs); statErr != nil || !info.IsDir() {
		return "", false
	}
	exclude := make(map[string]bool, len(DefaultExcludeDirs))
	dirs := opts.ExcludeDirs
	if len(dirs) == 0 {
		dirs = DefaultExcludeDirs
	}
	for _, d := range dirs {
		if name := strings.TrimSpace(d); name != "" {
			exclude[strings.ToLower(name)] = true
		}
	}

	counts := make(map[string]int, 4)
	entries := 0
	_ = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entries >= detectLanguageMaxEntries {
			return fs.SkipAll
		}
		entries++
		if d.IsDir() {
			if path != abs && exclude[strings.ToLower(d.Name())] {
				return fs.SkipDir
			}
			return nil
		}
		if _, langName, ok := LanguageForFile(d.Name()); ok {
			counts[langName]++
		}
		return nil
	})

	best := ""
	bestCount := 0
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names) // 并列时取字典序靠前者，保证确定性
	for _, name := range names {
		if counts[name] > bestCount {
			best, bestCount = name, counts[name]
		}
	}
	return best, best != ""
}
