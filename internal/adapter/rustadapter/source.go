package rustadapter

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// 本文件实现 SourceOptimizationAdapter（D03 §3.2，L3 源码优化能力）。
//
// 针对 .rs 源码：解析（函数/类型/入口点）、热点定位、函数级 Patch。
// 函数替换复用 sourceutil 的括号式引擎，语言差异通过本地 sourceutil.Language
// 预设表达（Rust 与 Go 同为 {} 界定的 C 风格语言，且都有 `fn` 关键字）。
//
// 诚实声明：本阶段不引入 tree-sitter-rust 依赖（铁律：不新增 Go 依赖），
// 因此函数识别是正则降级路径：宏展开不保证识别，泛型函数的替换不保证成功。

// rustLang 是 Rust 的 sourceutil 语言预设（{} 界定函数体，`fn` 关键字可精确定位）。
var rustLang = sourceutil.Language{
	Name:           "rust",
	FuncPattern:    regexp.MustCompile(`\bfn\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^{;()]*>)?\s*\(`),
	FuncKeyword:    "fn ",
	BraceDelimited: true,
}

// rustEntryPointRe 匹配 Rust 入口点 `fn main(`（含 pub/async/unsafe 修饰）。
var rustEntryPointRe = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+main\s*\(`)

// rustFnRe 是与 rustLang.FuncPattern 同源的本包副本。
//
// 之所以不直接用 sourceutil.ListFunctions：它内置的 C 风格关键字黑名单包含 "new"，
// 而 `fn new()` 是 Rust 最常见的构造器命名，必须保留。因此本包自带注释屏蔽 + 匹配，
// 只过滤真正的语言关键字（见 rustNonFunctionNames）。
var rustFnRe = rustLang.FuncPattern

// rustTypeDeclRe 匹配 Rust 类型声明（struct / enum / trait / union / type）。
var rustTypeDeclRe = regexp.MustCompile(`\b(?:struct|enum|trait|union|type)\s+([A-Za-z_][A-Za-z0-9_]*)`)

// rustNonFunctionNames 是「看起来像函数定义、实际不是」的 Rust 关键字。
var rustNonFunctionNames = map[string]bool{
	"if": true, "for": true, "while": true, "loop": true, "match": true,
	"return": true, "let": true, "unsafe": true, "impl": true, "trait": true,
	"mod": true, "use": true, "where": true, "move": true, "async": true,
	"await": true, "dyn": true, "ref": true, "mut": true, "const": true,
}

// hotspotKeywords 是热点命名的启发式关键词（与 cpp/csharp 适配器降级策略一致）。
var hotspotKeywords = []string{
	"sum", "calc", "compute", "process", "work", "handle", "parallel", "par_iter",
	"loop", "aggregate", "reduce", "fold", "bench", "run", "main", "fib", "hash",
	"sort", "search", "alloc",
}

// maskRust 把 Rust 注释与字符串/字符字面量的内容替换为空格（保留换行与字节长度）。
//
// 目的：避免注释里的 `fn foo(` 或字符串里的伪代码被误识别为函数定义。
// 支持：// 行注释、嵌套 /* */ 块注释、普通字符串（含转义）、raw 字符串 r".."/r#".."#、
// 字符字面量（区分于生命周期标注 'a）。
func maskRust(src string) string {
	out := []byte(src)
	n := len(src)
	mask := func(from, to int) {
		if from < 0 {
			from = 0
		}
		if to > n {
			to = n
		}
		for k := from; k < to; k++ {
			if out[k] != '\n' && out[k] != '\r' {
				out[k] = ' '
			}
		}
	}
	for i := 0; i < n; {
		c := src[i]
		switch {
		case c == '/' && i+1 < n && src[i+1] == '/':
			j := i
			for j < n && src[j] != '\n' {
				j++
			}
			mask(i, j)
			i = j
		case c == '/' && i+1 < n && src[i+1] == '*':
			depth := 1
			j := i + 2
			for j < n && depth > 0 {
				if j+1 < n && src[j] == '/' && src[j+1] == '*' {
					depth++
					j += 2
					continue
				}
				if j+1 < n && src[j] == '*' && src[j+1] == '/' {
					depth--
					j += 2
					continue
				}
				j++
			}
			mask(i, j)
			i = j
		case c == '"':
			j := i + 1
			for j < n {
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == '"' {
					break
				}
				j++
			}
			mask(i+1, j)
			if j < n {
				j++
			}
			i = j
		case c == 'r' && i+1 < n && (src[i+1] == '"' || src[i+1] == '#'):
			hashes := 0
			j := i + 1
			for j < n && src[j] == '#' {
				hashes++
				j++
			}
			if j < n && src[j] == '"' {
				j++
				closing := `"` + strings.Repeat("#", hashes)
				if idx := strings.Index(src[j:], closing); idx >= 0 {
					mask(j, j+idx)
					i = j + idx + len(closing)
					continue
				}
			}
			i++
		case c == '\'':
			// 真正的字符字面量：'\n' 或 'x'；否则是生命周期标注（'a），直接跳过引号。
			if i+2 < n && src[i+1] == '\\' {
				if off := strings.IndexByte(src[i+2:], '\''); off >= 0 {
					mask(i+1, i+2+off)
					i = i + 3 + off
					continue
				}
			}
			if i+2 < n && src[i+2] == '\'' {
				mask(i+1, i+2)
				i += 3
				continue
			}
			i++
		default:
			i++
		}
	}
	return string(out)
}

// functionsOf 提取 Rust 函数名（去重、保持出现顺序、过滤关键字误匹配）。
func functionsOf(src string) []string {
	matches := rustFnRe.FindAllStringSubmatch(maskRust(src), -1)
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		name := m[1]
		if seen[name] || rustNonFunctionNames[strings.ToLower(name)] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// typesOf 提取 Rust 类型声明名（struct/enum/trait/union/type，去重）。
func typesOf(src string) []string {
	matches := rustTypeDeclRe.FindAllStringSubmatch(maskRust(src), -1)
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, m[1])
	}
	return out
}

// hotspotCandidates 按命名启发式挑选热点候选（无匹配时回退全部函数，最多 10 个）。
func hotspotCandidates(funcs []string) []string {
	var hits []string
	for _, fn := range funcs {
		lower := strings.ToLower(fn)
		for _, kw := range hotspotKeywords {
			if strings.Contains(lower, kw) {
				hits = append(hits, fn)
				break
			}
		}
	}
	if len(hits) > 0 {
		return hits
	}
	if len(funcs) > 10 {
		return funcs[:10]
	}
	return funcs
}

// resolveSourceFile 定位待分析的 .rs 源码文件：
// 配置 source_file > src/main.rs > src/lib.rs > WorkDir 扫描结果。
func resolveSourceFile(ctx *adapter.Context) (string, error) {
	if ctx == nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return "", fmt.Errorf("源码优化需要 work_dir（源码目录）")
	}
	if explicit := configString(configOf(ctx), cfgKeySourceFile, ""); explicit != "" {
		path := explicit
		if !filepath.IsAbs(path) {
			path = filepath.Join(buildDir(ctx), explicit)
		}
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			return "", fmt.Errorf("指定的源码文件不存在: %s", path)
		}
		return path, nil
	}
	base := buildDir(ctx)
	for _, candidate := range []string{
		filepath.Join(base, "src", "main.rs"),
		filepath.Join(base, "src", "lib.rs"),
		filepath.Join(base, "main.rs"),
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	sources := collectFiles(base, isRustSource)
	if len(sources) == 0 {
		return "", fmt.Errorf("未在 %s 下找到 .rs 源码文件", base)
	}
	return primarySource(base, sources), nil
}

// ParseSource 解析 Rust 源码结构（函数、类型、模型），返回完整源码与统计。
func (a *Adapter) ParseSource(ctx *adapter.Context) (*adapter.Result, error) {
	path, err := resolveSourceFile(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return adapter.NewFailedResult("读取源码失败: " + err.Error()), nil
	}
	src := string(b)
	rel := relPath(ctx.WorkDir, path)
	model := sourceutil.ParseModel(src, rustLang, ctx.ProgramID, rel)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":         rel,
			"source":       src,
			"functions":    functionsOf(src),
			"types":        typesOf(src),
			"has_main":     rustEntryPointRe.MatchString(src),
			"model":        model,
			"lines":        len(strings.Split(src, "\n")),
			"parse_engine": model.ParseEngine,
		},
	}, nil
}

// AnalyzeSource 分析源码（返回函数/类型/行数等结构化摘要）。
func (a *Adapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := a.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":      r.Data["file"],
			"functions": r.Data["functions"],
			"types":     r.Data["types"],
			"has_main":  r.Data["has_main"],
			"lines":     r.Data["lines"],
		},
	}, nil
}

// LocateHotspots 定位候选热点函数。
//
// 降级策略（与 cpp/csharp 一致）：Rust 侧真实采样需要 perf/cargo-flamegraph 等外部工具，
// 本机通常不可用且会显著拖慢流程，因此先用命名启发式（sum/process/fold/...）给出候选，
// 真实 Profile 驱动定位在 P3（Profiling Plane）接入 perf 后替换本实现。
func (a *Adapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := a.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	funcs, _ := r.Data["functions"].([]string)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"hotspots":     hotspotCandidates(funcs),
			"method":       "naming_heuristic",
			"source_file":  r.Data["file"],
			"degrade_note": "未接入 perf/cargo-flamegraph 采样，热点基于命名启发式",
		},
	}, nil
}

// ApplyPatch 应用源码 Patch（D03 §3.3 结构化）。
//
// 支持两种 patch：
//   - {"function": "<函数名>", "code": "<完整新函数定义>"}  函数级替换
//   - {"content": "<整个新文件内容>"}                        文件级覆盖
func (a *Adapter) ApplyPatch(ctx *adapter.Context, patch map[string]interface{}) (*adapter.Result, error) {
	path, err := resolveSourceFile(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return adapter.NewFailedResult("读取源码失败: " + err.Error()), nil
	}
	src := string(b)

	newSrc := src
	if content, ok := patch["content"].(string); ok && strings.TrimSpace(content) != "" {
		newSrc = content
	} else {
		fn, _ := patch["function"].(string)
		code, _ := patch["code"].(string)
		if strings.TrimSpace(fn) == "" || strings.TrimSpace(code) == "" {
			return adapter.NewFailedResult("patch 需含 function+code 或 content"), nil
		}
		replaced, rerr := sourceutil.ReplaceFunction(src, fn, code, rustLang)
		if rerr != nil {
			return adapter.NewFailedResult(rerr.Error()), nil
		}
		newSrc = replaced
	}

	if err := os.WriteFile(path, []byte(newSrc), 0o644); err != nil {
		return adapter.NewFailedResult("写回源码失败: " + err.Error()), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"file": relPath(ctx.WorkDir, path)},
	}, nil
}
