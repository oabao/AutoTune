package jsadapter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// 本文件实现 SourceOptimizationAdapter（D03 §3.2，L3 源码优化能力）。
//
// JS/TS 的源码分析与 Go/C++/Java 的差异：
//   - 没有可直接调用的官方语法分析库（且铁律禁止新增依赖），因此采用
//     「注释/字符串屏蔽 + 正则 + 括号匹配」的轻量方案定位函数定义；
//   - 热点定位优先走 Node 内置的 `--cpu-prof`（产出 .cpuprofile JSON），
//     解析失败时回退到函数名启发式；
//   - Profile 格式是 V8 结构化 JSON，比 Go 的 pprof 文本更可靠，因此解析逻辑独立实现。

// hotspotLimit 是热点函数返回上限（与 goadapter 的 pprof -nodecount=10 对齐）。
const hotspotLimit = 10

// sourceFilePath 解析源码分析目标文件，返回（绝对路径, 相对工程根的展示路径, 工程）。
//
// 优先级：source 参数 > 入口文件；若工程是 TypeScript 且入口是 dist/ 下的 JS，
// 则优先回退到对应的 src/*.ts 源码（分析产物 JS 意义有限）。
func sourceFilePath(ctx *adapter.Context) (string, string, *project, error) {
	dir := adapter.ContractWorkDir(ctx)
	proj, err := detectProject(dir)
	if err != nil {
		return "", "", nil, err
	}
	if s := configString(ctx, paramSource); s != "" {
		abs := resolvePath(proj.Root, s)
		if !fileExists(abs) {
			return "", "", nil, fmt.Errorf("源码文件不存在: %s", abs)
		}
		return abs, relTo(proj.Root, abs), proj, nil
	}
	if proj.Entry == "" {
		return "", "", nil, fmt.Errorf("未找到可分析的源码文件，请通过 source 参数指定")
	}
	if cand := typescriptCounterpart(proj); cand != "" {
		return cand, relTo(proj.Root, cand), proj, nil
	}
	return proj.Entry, relTo(proj.Root, proj.Entry), proj, nil
}

// typescriptCounterpart 在 TypeScript 工程里把 dist/build 下的 JS 入口映射回 src 下的 .ts 源码。
func typescriptCounterpart(proj *project) string {
	if proj == nil || !proj.TypeScript || proj.Entry == "" || detectSourceLanguage(proj.Entry) != "javascript" {
		return ""
	}
	base := strings.TrimSuffix(filepath.Base(proj.Entry), filepath.Ext(proj.Entry))
	for _, dir := range []string{"src", "lib", ""} {
		for _, ext := range []string{".ts", ".tsx"} {
			cand := filepath.Join(proj.Root, dir, base+ext)
			if fileExists(cand) {
				return cand
			}
		}
	}
	return ""
}

// relTo 返回 path 相对 root 的展示路径（无法相对化时返回原路径）。
func relTo(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return path
}

// detectSourceLanguage 根据扩展名判断源码语言。
func detectSourceLanguage(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ts", ".mts", ".cts", ".tsx":
		return "typescript"
	default:
		return "javascript"
	}
}

// ParseSource 解析 JS/TS 源码结构（函数列表 + 完整源码）。
func (a *Adapter) ParseSource(ctx *adapter.Context) (*adapter.Result, error) {
	path, rel, proj, err := sourceFilePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, rerr := os.ReadFile(path)
	if rerr != nil {
		return adapter.NewFailedResult("读取源码失败: " + rerr.Error()), nil
	}
	src := string(b)
	lang := detectSourceLanguage(path)
	funcs := listFunctions(src)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file": rel,
			// root 告诉调用方「我算 file 时用的基目录是哪个」（接口约定见 adapter.SourceOptimizationAdapter）。
			//
			// 本适配器的工程根是 ContractWorkDir（= WorkDir + Build.SourceDir），而不是 WorkDir：
			// 有 SourceDir 的工程（examples/js-demo）里两者不同。调用方必须用
			// <WorkDir>/<root>/<file> 才能拼回真实文件；只给 file 而让调用方假定基目录是
			// WorkDir，就会拼出 <WorkDir>/index.js —— 那个文件不存在。
			"root":       rootRel(ctx, proj),
			"source":     src,
			"language":   lang,
			"functions":  funcs,
			"lines":      len(strings.Split(src, "\n")),
			"typescript": proj.TypeScript,
		},
	}, nil
}

// rootRel 返回工程根相对 ctx.WorkDir 的表达（用 '/' 分隔；工程根就是 WorkDir 时返回空串）。
//
// 与 ParseSource 的 file 字段配套使用：调用方按 filepath.Join(WorkDir, root, file) 还原目标文件。
// 返回空串而不是 "." 是有意的：零值天然表示「没有额外层级」，调用方不需要特判两种写法。
func rootRel(ctx *adapter.Context, proj *project) string {
	if ctx == nil || proj == nil {
		return ""
	}
	workDir, err := filepath.Abs(ctx.WorkDir)
	if err != nil || strings.TrimSpace(ctx.WorkDir) == "" {
		return ""
	}
	rel, rerr := filepath.Rel(workDir, proj.Root)
	if rerr != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// AnalyzeSource 分析源码（MVP：函数列表 + 行数 + 语言统计）。
func (a *Adapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := a.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":      r.Data["file"],
			"language":  r.Data["language"],
			"functions": r.Data["functions"],
			"lines":     r.Data["lines"],
		},
	}, nil
}

// LocateHotspots 定位热点函数（D03 §10.4：优先 Profile 驱动，回退命名启发式）。
//
// Data 里的 diagnostics_path / diagnostics_rel 会透传给上游：热点函数名只够做「函数级替换」，
// 而真正让 agent 自己判断问题所在的是诊断文件。两者必须同时给到，缺一个都会退化成猜。
func (a *Adapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	if res, err := a.CollectProfile(ctx); err == nil && res != nil && res.Status == adapter.StatusSuccess {
		if hs, ok := res.Data["hotspots"].([]string); ok && len(hs) > 0 {
			data := map[string]interface{}{"hotspots": hs, "source": "cpuprofile"}
			for _, k := range []string{"diagnostics_path", "diagnostics_rel", "evidence_dir", "summary"} {
				if v, ok := res.Data[k]; ok {
					data[k] = v
				}
			}
			return &adapter.Result{Status: adapter.StatusSuccess, Data: data}, nil
		}
	}
	r, err := a.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	funcs, _ := r.Data["functions"].([]string)
	hotspots := heuristicHotspots(funcs)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"hotspots": hotspots, "source": "heuristic"},
	}, nil
}

// hotspotNameHints 是命名启发式的关键词（Profile 不可用时的降级路径）。
var hotspotNameHints = []string{"sum", "main", "run", "bench", "compute", "loop", "work", "hot", "process"}

// heuristicHotspots 按函数名关键词挑选候选热点；一个都没命中时退回前若干函数。
func heuristicHotspots(funcs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range funcs {
		lower := strings.ToLower(f)
		for _, hint := range hotspotNameHints {
			if strings.Contains(lower, hint) && !seen[f] {
				seen[f] = true
				out = append(out, f)
				break
			}
		}
		if len(out) >= hotspotLimit {
			break
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, f := range funcs {
		if len(out) >= hotspotLimit {
			break
		}
		out = append(out, f)
	}
	return out
}

// CollectProfile 采集性能画像并解析热点函数（D03 §10.4）。
//
// 历史实现只跑一次 `node --cpu-prof` 并返回函数名列表，存在两个致命盲区（实测确认）：
//   - `--cpu-prof` 只采**主线程**，Node 不为每个 worker 单独产出 profile，
//     于是「worker 里在算什么」在主线程火焰图上是空白；
//   - CPU 时间衡量不了「等待」——线程创建/阻塞等待期间主线程是 (idle)，
//     真实墙钟开销在 CPU profile 里几乎不可见。
//
// 现在委托给 CollectEvidence：它做主线程观测 + 两次运行 + 完整 profile 解析，
// 既返回热点函数名（保持本方法的对外契约），也落盘结构化诊断文件。
func (a *Adapter) CollectProfile(ctx *adapter.Context) (*adapter.Result, error) {
	res, err := a.CollectEvidence(ctx)
	if err != nil || res == nil || res.Status != adapter.StatusSuccess {
		return res, err
	}
	hotspots, _ := res.Data["hotspots"].([]string)
	if len(hotspots) == 0 {
		return adapter.NewFailedResult("未从 .cpuprofile 解析到热点函数"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   res.Data,
	}, nil
}

// ApplyPatch 应用源码 Patch（D03 §3.3 结构化）。
//
// 支持两种 patch：
//   - {"function": "<函数名>", "code": "<完整新函数定义>"}  函数级替换
//   - {"content": "<整个新文件内容>"}                       文件级覆盖
func (a *Adapter) ApplyPatch(ctx *adapter.Context, patch map[string]interface{}) (*adapter.Result, error) {
	path, _, _, err := sourceFilePath(ctx)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	b, rerr := os.ReadFile(path)
	if rerr != nil {
		return adapter.NewFailedResult("读取源码失败: " + rerr.Error()), nil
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
		replaced, rerr := replaceJSFunction(src, fn, code)
		if rerr != nil {
			return adapter.NewFailedResult(rerr.Error()), nil
		}
		newSrc = replaced
	}

	if werr := os.WriteFile(path, []byte(newSrc), 0o644); werr != nil {
		return adapter.NewFailedResult("写回源码失败: " + werr.Error()), nil
	}
	return adapter.NewSuccessResult(), nil
}

// ---- 源码解析助手 ----

// jsFuncPatterns 是 JS/TS 函数定义的候选正则（按「先精确后宽松」排序）。
var jsFuncPatterns = []*regexp.Regexp{
	// function foo(...) / async function foo(...)
	regexp.MustCompile(`(?m)(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`),
	// const foo = (...) => ... / const foo = function (...) / export const foo = ...
	regexp.MustCompile(`(?m)(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*(?:async\s*)?(?:function\s*)?\(`),
	// const foo = arg => ... / const foo = async arg => ...
	regexp.MustCompile(`(?m)(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*(?:async\s*)?[A-Za-z_$][A-Za-z0-9_$]*\s*=>`),
	// 类/对象方法：foo(...) { / async foo(...) { / foo(...): ReturnType {
	regexp.MustCompile(`(?m)^[ \t]*(?:public\s+|private\s+|protected\s+|static\s+|readonly\s+|async\s+|get\s+|set\s+)*([A-Za-z_$][A-Za-z0-9_$]*)\s*\([^)]*\)\s*(?::\s*[^{};]+)?\{`),
}

// jsKeywordBlacklist 排除被方法正则误匹配的语言关键字。
var jsKeywordBlacklist = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "catch": true,
	"return": true, "function": true, "else": true, "do": true, "try": true,
	"new": true, "typeof": true, "void": true, "delete": true, "in": true,
	"of": true, "case": true, "break": true, "continue": true, "await": true,
	"yield": true, "throw": true, "import": true, "export": true, "class": true,
	"interface": true, "type": true, "enum": true, "super": true, "this": true,
}

// listFunctions 提取源码中的函数名（去重、保持出现顺序、排除关键字）。
func listFunctions(src string) []string {
	masked := maskJSComments(src)
	seen := map[string]bool{}
	var out []string
	for _, re := range jsFuncPatterns {
		for _, m := range re.FindAllStringSubmatch(masked, -1) {
			if len(m) < 2 {
				continue
			}
			name := m[1]
			if name == "" || jsKeywordBlacklist[name] || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
			if len(out) >= 200 {
				return out
			}
		}
	}
	return out
}

// maskJSComments 把注释与字符串内容替换为空格（保持长度与换行不变）。
//
// 长度保持不变是为了让「正则匹配位置」可以直接用于原始源码的下标切片
// （ApplyPatch 依赖这一点）。屏蔽后括号/关键字既不会出现在注释里，
// 也不会出现在字符串字面量里，显著降低误匹配。
func maskJSComments(src string) string {
	const (
		stCode = iota
		stLineComment
		stBlockComment
		stSingleQuote
		stDoubleQuote
		stTemplate
	)
	out := []byte(src)
	state := stCode
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch state {
		case stCode:
			switch {
			case c == '/' && i+1 < len(src) && src[i+1] == '/':
				state = stLineComment
				out[i] = ' '
			case c == '/' && i+1 < len(src) && src[i+1] == '*':
				state = stBlockComment
				out[i] = ' '
			case c == '\'':
				state = stSingleQuote
			case c == '"':
				state = stDoubleQuote
			case c == '`':
				state = stTemplate
			}
		case stLineComment:
			if c == '\n' {
				state = stCode
			} else if c != '\r' {
				out[i] = ' '
			}
		case stBlockComment:
			if c == '*' && i+1 < len(src) && src[i+1] == '/' {
				out[i] = ' '
				out[i+1] = ' '
				i++
				state = stCode
			} else if c != '\n' && c != '\r' {
				out[i] = ' '
			}
		default: // 字符串 / 模板字面量内部
			if c == '\\' && i+1 < len(src) {
				out[i] = ' '
				if src[i+1] != '\n' {
					out[i+1] = ' '
				}
				i++
				continue
			}
			if (state == stSingleQuote && c == '\'') || (state == stDoubleQuote && c == '"') || (state == stTemplate && c == '`') {
				state = stCode
				continue
			}
			if c != '\n' && c != '\r' {
				out[i] = ' '
			}
		}
	}
	return string(out)
}

// jsReplaceCandidatePatterns 是「可用于函数级替换」的定义形态（必须能唯一定位函数体）。
var jsReplaceCandidatePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?m)(?:async\s+)?function\s+%s\s*\(`),
	regexp.MustCompile(`(?m)(?:export\s+)?(?:const|let|var)\s+%s\s*=\s*(?:async\s*)?(?:function\s*)?\(`),
	regexp.MustCompile(`(?m)(?:export\s+)?(?:const|let|var)\s+%s\s*=\s*(?:async\s*)?[A-Za-z_$][A-Za-z0-9_$]*\s*=>\s*\{`),
	regexp.MustCompile(`(?m)^[ \t]*(?:public\s+|private\s+|protected\s+|static\s+|readonly\s+|async\s+|get\s+|set\s+)*%s\s*\([^)]*\)\s*(?::\s*[^{};]+)?\{`),
}

// replaceJSFunction 把源码中的指定函数整体替换为 newCode。
//
// 使用「屏蔽后的源码」定位，再用原始源码下标切片，保证写回内容不被屏蔽影响。
func replaceJSFunction(src, funcName, newCode string) (string, error) {
	masked := maskJSComments(src)
	quoted := regexp.QuoteMeta(funcName)
	for _, tmpl := range jsReplaceCandidatePatterns {
		re, err := regexp.Compile(fmt.Sprintf(tmpl.String(), quoted))
		if err != nil {
			continue
		}
		loc := re.FindStringIndex(masked)
		if loc == nil {
			continue
		}
		if out, ok := replaceFunctionBody(src, masked, loc[0], loc[1], newCode); ok {
			return out, nil
		}
	}
	return "", fmt.Errorf("未找到函数 %s（支持 function 声明 / 箭头函数 / const 函数表达式 / 类方法）", funcName)
}

// replaceFunctionBody 在 masked 中定位函数体（{}），把 src 中对应的整段定义替换为 newCode。
//
// matchEnd 是正则匹配的结束下标：若匹配以 '{' 结尾，则该 '{' 即函数体起点；
// 否则需要从匹配内的 '(' 做括号匹配，再跳过 `=>` 与 TypeScript 返回类型注解。
func replaceFunctionBody(src, masked string, matchStart, matchEnd int, newCode string) (string, bool) {
	if matchEnd > matchStart && masked[matchEnd-1] == '{' {
		return spliceFunction(src, masked, matchStart, matchEnd-1, newCode)
	}
	relParen := strings.Index(masked[matchStart:matchEnd], "(")
	if relParen < 0 {
		return "", false
	}
	parenOpen := matchStart + relParen
	parenClose, ok := sourceutil.FindMatchingParen(masked, parenOpen)
	if !ok {
		return "", false
	}
	open, ok := skipToBodyBrace(masked, parenClose+1)
	if !ok {
		return "", false
	}
	return spliceFunction(src, masked, matchStart, open, newCode)
}

// skipToBodyBrace 从 from 开始跳过空白、`=>` 与 TypeScript 返回类型注解，返回函数体 '{' 的下标。
//
// 保护逻辑：允许的间隔长度上限 128 字符，且不允许出现 ';'——否则说明命中的是
// 「调用点」或「无花括号的表达式体箭头函数」，此时必须放弃该候选而不是误替换。
func skipToBodyBrace(masked string, from int) (int, bool) {
	const maxGap = 128
	j := from
	for j < len(masked) && j-from <= maxGap {
		switch masked[j] {
		case ' ', '\t', '\r', '\n':
			j++
			continue
		case '=':
			// 仅接受 `=>`
			if j+1 < len(masked) && masked[j+1] == '>' {
				j += 2
				continue
			}
			return 0, false
		case ':':
			// TypeScript 返回类型注解：跳到 '{' 或 ';' 为止。
			for j < len(masked) && masked[j] != '{' && masked[j] != ';' && j-from <= maxGap {
				j++
			}
			continue
		case '{':
			return j, true
		case ';':
			return 0, false
		default:
			return 0, false
		}
	}
	return 0, false
}

// spliceFunction 把 src 中 [matchStart 所在行的行首, bodyOpen 的配对 '}'] 替换为 newCode。
func spliceFunction(src, masked string, matchStart, bodyOpen int, newCode string) (string, bool) {
	end, ok := sourceutil.FindMatchingBrace(masked, bodyOpen)
	if !ok {
		return "", false
	}
	lineStart := matchStart
	for lineStart > 0 && src[lineStart-1] != '\n' {
		lineStart--
	}
	return src[:lineStart] + strings.TrimSpace(newCode) + "\n" + src[end+1:], true
}

// ---- Profile 解析 ----

// cpuProfileFile 是 V8 `.cpuprofile` 的结构（节点形态见 cpuProfileNodeFile）。
//
// Samples / StartTime / EndTime 只有「完整解析」（cpuprofile.go）会用到，但它们必须
// 和节点一起反序列化：profile 是一次性 JSON 解析，分两次读同一段字节纯属浪费。
type cpuProfileFile struct {
	Nodes      []cpuProfileNodeFile `json:"nodes"`
	Samples    []int                `json:"samples"`
	TimeDeltas []int64              `json:"timeDeltas"`
	StartTime  float64              `json:"startTime"`
	EndTime    float64              `json:"endTime"`
}

// cpuProfileInternalNames 是 V8 内部/非业务节点的函数名，解析时过滤掉。
var cpuProfileInternalNames = map[string]bool{
	"": true, "(root)": true, "(program)": true, "(idle)": true,
	"(garbage collector)": true, "(unknown)": true,
}

// parseCPUProfile 解析 V8 CPU Profile，按 hitCount 聚合出热点函数（降序）。
//
// 过滤规则：跳过 V8 内部节点、node:internal 内置模块、node_modules 第三方代码，
// 保证返回的是「目标程序自身」的热点，可直接用于源码 Patch。
func parseCPUProfile(data []byte) ([]string, error) {
	var prof cpuProfileFile
	if err := json.Unmarshal(data, &prof); err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, n := range prof.Nodes {
		name := n.CallFrame.FunctionName
		if cpuProfileInternalNames[name] {
			continue
		}
		url := n.CallFrame.URL
		if strings.Contains(url, "node_modules") || strings.HasPrefix(url, "node:") {
			continue
		}
		counts[name] += n.HitCount
	}
	type kv struct {
		name  string
		count int
	}
	list := make([]kv, 0, len(counts))
	for name, c := range counts {
		list = append(list, kv{name: name, count: c})
	}
	// 命中数降序；命中数相同时按函数名升序，保证结果确定性。
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		return list[i].name < list[j].name
	})
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, e.name)
		if len(out) >= hotspotLimit {
			break
		}
	}
	return out, nil
}
