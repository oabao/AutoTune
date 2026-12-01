package csharpadapter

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
// 针对 .cs 源码：解析（函数/类/入口点）、热点定位、函数级 Patch。
// 与 cpp/java 一致，函数定位/替换复用 sourceutil 的括号式引擎，
// 语言差异通过本地 sourceutil.Language 预设表达（C# 与 Java 同为 {} 界定的 C 风格语言）。
// 诚实声明：本阶段不引入 tree-sitter-c-sharp 依赖（铁律：不新增 Go 依赖），
// 因此函数识别是正则降级路径，对属性/表达式体成员（=>）不保证识别。

// csLang 是 C# 的 sourceutil 语言预设（{} 界定函数体，方法名可由签名正则捕获）。
var csLang = sourceutil.Language{
	Name: "csharp",
	FuncPattern: regexp.MustCompile(
		`\b([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^{};()]*>)?\s*\([^;{}]*\)\s*(?:where[^{;]*)?\{`),
	FuncKeyword:    "",
	BraceDelimited: true,
}

// classDeclRe 匹配类型声明（class / record / struct / interface）。
var classDeclRe = regexp.MustCompile(`\b(?:class|record|struct|interface)\s+([A-Za-z_][A-Za-z0-9_]*)`)

// csNonFunctionNames 是「看起来像函数定义、实际不是方法」的 C# 关键字与常见调用形态。
var csNonFunctionNames = map[string]bool{
	"if": true, "for": true, "foreach": true, "while": true, "switch": true,
	"catch": true, "using": true, "lock": true, "fixed": true, "checked": true,
	"unchecked": true, "when": true, "nameof": true, "typeof": true, "sizeof": true,
	"base": true, "this": true, "get": true, "set": true, "init": true,
	"add": true, "remove": true, "operator": true, "new": true, "return": true,
	"await": true, "yield": true, "throw": true, "else": true, "do": true,
	"try": true, "finally": true, "delegate": true, "unsafe": true,
}

// hotspotKeywords 是热点命名的启发式关键词（与 cpp/java 适配器降级策略一致）。
var hotspotKeywords = []string{
	"sum", "calc", "compute", "process", "work", "handle", "parallel", "loop",
	"aggregate", "reduce", "bench", "run", "main",
}

// functionsOf 提取 C# 方法名（去重并过滤控制流/关键字误匹配）。
func functionsOf(src string) []string {
	raw := sourceutil.ListFunctions(src, csLang)
	out := make([]string, 0, len(raw))
	for _, name := range raw {
		if csNonFunctionNames[strings.ToLower(name)] {
			continue
		}
		// 方法名通常首字母大写或为已知运算名；全小写的单字符/常见关键字已被上面过滤。
		out = append(out, name)
	}
	return out
}

// classesOf 提取类型声明名（去重）。
func classesOf(src string) []string {
	matches := classDeclRe.FindAllStringSubmatch(src, -1)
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

// resolveSourceFile 定位待分析的 .cs 源码文件：
// 配置 source_file > 契约源目录下的 Program.cs > WorkDir 扫描结果。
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
		filepath.Join(base, "Program.cs"),
		filepath.Join(base, "src", "Program.cs"),
		filepath.Join(base, "src", "Main.cs"),
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	sources := collectFiles(base, isCSharpSource)
	if len(sources) == 0 {
		return "", fmt.Errorf("未在 %s 下找到 .cs 源码文件", base)
	}
	return primarySource(base, sources), nil
}

// ParseSource 解析 C# 源码结构（函数、类、模型），返回完整源码与统计。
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
	model := sourceutil.ParseModel(src, csLang, ctx.ProgramID, rel)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":         rel,
			"source":       src,
			"functions":    functionsOf(src),
			"classes":      classesOf(src),
			"has_main":     entryPointRe.MatchString(src),
			"model":        model,
			"lines":        len(strings.Split(src, "\n")),
			"parse_engine": model.ParseEngine,
		},
	}, nil
}

// AnalyzeSource 分析源码（返回函数/类/行数等结构化摘要）。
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
			"classes":   r.Data["classes"],
			"has_main":  r.Data["has_main"],
			"lines":     r.Data["lines"],
		},
	}, nil
}

// LocateHotspots 定位候选热点方法。
//
// 降级策略（与 cppadapter 一致）：.NET 侧真实采样需要 dotnet-trace/perfview 等外部工具，
// 本机通常不可用且会显著拖慢流程，因此先用命名启发式（sum/process/handle/...）给出候选，
// 真实 Profile 驱动定位在 P3（Profiling Plane）接入 dotnet-trace 后再替换本实现。
func (a *Adapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := a.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	funcs, _ := r.Data["functions"].([]string)
	hotspots := hotspotCandidates(funcs)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"hotspots":     hotspots,
			"method":       "naming_heuristic",
			"source_file":  r.Data["file"],
			"degrade_note": "未接入 dotnet-trace 采样，热点基于命名启发式",
		},
	}, nil
}

// ApplyPatch 应用源码 Patch（D03 §3.3 结构化）。
//
// 支持两种 patch：
//   - {"function": "<方法名>", "code": "<完整新方法定义>"}  方法级替换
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
		replaced, rerr := sourceutil.ReplaceFunction(src, fn, code, csLang)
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
