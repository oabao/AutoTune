package phpadapter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// 本文件实现 SourceOptimizationAdapter（D03 §3.2，L3 源码优化能力）。
//
// PHP 源码分析的取舍：
//   - 不引入新依赖（铁律），因此用「注释/字符串/heredoc 屏蔽 + 正则 + 括号匹配」
//     的轻量方案定位函数定义（与 jsadapter 一致的策略）；
//   - 热点定位优先走 Xdebug 的 cachegrind profile（真实耗时），
//     不可用时回退到「命名关键词 + 调用点频次」启发式；
//   - 函数级 Patch 用「屏蔽后源码定位 + 原始源码切片」的方式写回，保证注释与
//     字符串内容不被破坏。

// hotspotLimit 是热点函数返回上限（与 goadapter 的 pprof -nodecount=10 对齐）。
const hotspotLimit = 10

// xdebugProfileName 是 Xdebug profiler 的输出文件名（显式指定，避免随机后缀）。
const xdebugProfileName = "rsi.cachegrind"

// sourceFilePath 解析源码分析目标文件，返回（绝对路径, 相对工程根的展示路径, 工程）。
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
	return proj.Entry, relTo(proj.Root, proj.Entry), proj, nil
}

// ParseSource 解析 PHP 源码结构（函数列表 + 完整源码）。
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
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":       rel,
			"source":     src,
			"language":   "php",
			"functions":  listPHPFunctions(src),
			"lines":      len(strings.Split(src, "\n")),
			"frameworks": proj.Frameworks,
		},
	}, nil
}

// AnalyzeSource 分析源码（函数列表 + 行数 + 工程信息）。
func (a *Adapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	r, err := a.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"file":       r.Data["file"],
			"language":   r.Data["language"],
			"functions":  r.Data["functions"],
			"lines":      r.Data["lines"],
			"frameworks": r.Data["frameworks"],
		},
	}, nil
}

// LocateHotspots 定位热点函数（D03 §10.4：优先 Profile 驱动，回退命名启发式）。
func (a *Adapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	if res, err := a.CollectProfile(ctx); err == nil && res.Status == adapter.StatusSuccess {
		if hs, ok := res.Data["hotspots"].([]string); ok && len(hs) > 0 {
			return &adapter.Result{
				Status: adapter.StatusSuccess,
				Data:   map[string]interface{}{"hotspots": hs, "source": "xdebug-cachegrind"},
			}, nil
		}
	}
	r, err := a.ParseSource(ctx)
	if err != nil || r.Status != adapter.StatusSuccess {
		return r, err
	}
	funcs, _ := r.Data["functions"].([]string)
	src, _ := r.Data["source"].(string)
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"hotspots": heuristicHotspots(funcs, src), "source": "heuristic"},
	}, nil
}

// CollectProfile 用 Xdebug profiler 采集 CPU Profile 并解析热点函数（D03 §10.4）。
//
// Xdebug 的输出是 cachegrind 格式：它把「自身耗时」与「子调用耗时」分开记录，
// 因此解析出的热点是真正值得优化的函数，而不是总耗时最长（往往只是入口）的函数。
func (a *Adapter) CollectProfile(ctx *adapter.Context) (*adapter.Result, error) {
	spec, err := a.newRunSpec(ctx, runModeBench)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	defer cleanupTempFiles(spec.TempFiles)

	tmpDir, terr := os.MkdirTemp("", "rsi-phpprof-")
	if terr != nil {
		return adapter.NewFailedResult("创建临时目录失败: " + terr.Error()), nil
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	profArgs := []string{
		"-d", "xdebug.mode=profile",
		"-d", "xdebug.start_with_request=yes",
		"-d", "xdebug.output_dir=" + tmpDir,
		"-d", "xdebug.profiler_output_name=" + xdebugProfileName,
	}
	// SAPI 选项必须位于入口脚本之前：spec.Args 的前缀正是 phpOptionArgs。
	insertAt := len(phpOptionArgs(ctx))
	if insertAt > len(spec.Args) {
		insertAt = len(spec.Args)
	}
	args := make([]string, 0, len(spec.Args)+len(profArgs))
	args = append(args, spec.Args[:insertAt]...)
	args = append(args, profArgs...)
	args = append(args, spec.Args[insertAt:]...)

	profSpec := &runSpec{Dir: spec.Dir, Bin: spec.Bin, Args: args, Env: spec.Env, Entry: spec.Entry}
	out, runErr := adapter.RunSpecified(context.Background(), ctx.RuntimeEnvironment(), profSpec.Dir, profSpec.command(), programTimeoutSeconds(ctx))
	if runErr != nil {
		return adapter.NewFailedResult("profile 采集失败: " + runErr.Error() + "\n" + truncateText(string(out), 800)), nil
	}
	data, rerr := os.ReadFile(filepath.Join(tmpDir, xdebugProfileName))
	if rerr != nil {
		return adapter.NewFailedResult("未产出 profile 文件（很可能未安装 Xdebug 扩展）: " + rerr.Error()), nil
	}
	hotspots := parseCachegrind(data)
	if len(hotspots) == 0 {
		return adapter.NewFailedResult("未从 cachegrind 文件解析到热点函数"), nil
	}
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"hotspots": hotspots, "profile": xdebugProfileName},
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
		replaced, rerr := replacePHPFunction(src, fn, code)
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

// phpFuncPatterns 是 PHP 函数/方法定义的候选正则。
//
// PHP 的函数与方法都使用 `function` 关键字（方法只是多了修饰符），
// 因此单个模式即可覆盖 `function foo(` / `public function foo(` / `function &foo(`。
var phpFuncPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?m)\bfunction\s+&?\s*([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
}

// listPHPFunctions 提取源码中的函数名（去重、保持出现顺序）。
func listPHPFunctions(src string) []string {
	masked := maskPHPComments(src)
	seen := map[string]bool{}
	var out []string
	for _, re := range phpFuncPatterns {
		for _, m := range re.FindAllStringSubmatch(masked, -1) {
			if len(m) < 2 {
				continue
			}
			name := m[1]
			if name == "" || seen[name] {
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

// maskPHPComments 把注释、字符串与 heredoc/nowdoc 内容替换为空格（保持长度与换行不变）。
//
// 长度保持不变是为了让「正则匹配位置」可以直接用于原始源码的下标切片
// （ApplyPatch 依赖这一点）。PHP 的字符集比 JS 更杂：除了 // 与 /* */，
// 还有 # 单行注释，以及可能跨越几十行的 heredoc —— 都在这里统一屏蔽。
func maskPHPComments(src string) string {
	const (
		stCode = iota
		stLineComment
		stBlockComment
		stSingleQuote
		stDoubleQuote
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
			case c == '#' && !(i+1 < len(src) && src[i+1] == '['):
				// PHP 的 # 单行注释；但 `#[...]` 是 PHP 8 的属性语法（不是注释），
				// 必须放行，否则一行内写完属性 + 方法的定义会被整行屏蔽而漏检。
				state = stLineComment
				out[i] = ' '
			case c == '/' && i+1 < len(src) && src[i+1] == '*':
				state = stBlockComment
				out[i] = ' '
			case c == '<' && i+2 < len(src) && src[i+1] == '<' && src[i+2] == '<':
				if end, ok := heredocEnd(src, i); ok {
					for k := i; k < end && k < len(src); k++ {
						if src[k] != '\n' && src[k] != '\r' {
							out[k] = ' '
						}
					}
					i = end - 1
				}
			case c == '\'':
				state = stSingleQuote
			case c == '"':
				state = stDoubleQuote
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
		default: // 字符串内部
			if c == '\\' && i+1 < len(src) {
				out[i] = ' '
				if src[i+1] != '\n' {
					out[i+1] = ' '
				}
				i++
				continue
			}
			if (state == stSingleQuote && c == '\'') || (state == stDoubleQuote && c == '"') {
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

// heredocEnd 定位 heredoc/nowdoc 的结束位置（返回结束行内容的末下标）。
//
// 找不到结束标识时返回 ok=false：此时不屏蔽，交由后续逻辑按普通代码处理，
// 避免「一个残缺 heredoc」把整个文件都屏蔽掉。
func heredocEnd(src string, start int) (int, bool) {
	j := start + 3 // 跳过 <<<
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	quote := byte(0)
	if j < len(src) && (src[j] == '\'' || src[j] == '"') {
		quote = src[j]
		j++
	}
	identStart := j
	for j < len(src) && isPHPIdentChar(src[j]) {
		j++
	}
	if j == identStart {
		return 0, false
	}
	ident := src[identStart:j]
	if quote != 0 && j < len(src) && src[j] == quote {
		j++
	}
	// 从下一行开始查找结束标识（PHP 7.3+ 允许结束标识缩进）。
	from := j
	for from < len(src) {
		lineEnd := strings.IndexByte(src[from:], '\n')
		end := len(src)
		if lineEnd >= 0 {
			end = from + lineEnd
		}
		line := strings.TrimLeft(src[from:end], " \t")
		if strings.HasPrefix(line, ident) {
			rest := strings.TrimSpace(line[len(ident):])
			if rest == "" || rest == ";" {
				return end, true
			}
		}
		from = end + 1
	}
	return 0, false
}

// isPHPIdentChar 判断字节是否可作为 PHP 标识符字符（ASCII 简化版）。
func isPHPIdentChar(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// phpReplacePatterns 是「可用于函数级替换」的定义形态（必须能唯一定位函数体）。
var phpReplacePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?m)^[ \t]*(?:(?:public|private|protected|static|final|abstract|readonly)\s+)*function\s+&?\s*%s\s*\(`),
}

// replacePHPFunction 把源码中的指定函数整体替换为 newCode。
//
// 使用「屏蔽后的源码」定位，再用原始源码下标切片，保证写回内容不被屏蔽影响。
func replacePHPFunction(src, funcName, newCode string) (string, error) {
	masked := maskPHPComments(src)
	quoted := regexp.QuoteMeta(funcName)
	for _, tmpl := range phpReplacePatterns {
		re, err := regexp.Compile(fmt.Sprintf(tmpl.String(), quoted))
		if err != nil {
			continue
		}
		loc := re.FindStringIndex(masked)
		if loc == nil {
			continue
		}
		// 匹配以 '(' 结尾：先做括号配对找到参数表结束，再跳到函数体 '{'。
		parenOpen := loc[1] - 1
		if parenOpen < 0 || masked[parenOpen] != '(' {
			continue
		}
		parenClose, ok := sourceutil.FindMatchingParen(masked, parenOpen)
		if !ok {
			continue
		}
		bodyOpen, ok := skipToBodyBrace(masked, parenClose+1)
		if !ok {
			continue
		}
		if out, ok := splicePHPFunction(src, masked, loc[0], bodyOpen, newCode); ok {
			return out, nil
		}
	}
	return "", fmt.Errorf("未找到函数 %s（支持 function 声明与带修饰符的类方法）", funcName)
}

// skipToBodyBrace 从 from 开始跳过空白与返回类型注解，返回函数体 '{' 的下标。
//
// 保护逻辑：允许的间隔长度上限 128 字符，且不允许出现 ';'——否则说明命中的是
// 抽象方法声明（`function foo();`）或接口定义，此时必须放弃该候选而不是误替换。
func skipToBodyBrace(masked string, from int) (int, bool) {
	const maxGap = 128
	j := from
	for j < len(masked) && j-from <= maxGap {
		switch masked[j] {
		case ' ', '\t', '\r', '\n':
			j++
			continue
		case ':':
			// PHP 返回类型注解（如 `: int` / `: ?array`）：跳到 '{' 或 ';' 为止。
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

// splicePHPFunction 把 src 中 [matchStart 所在行的行首, bodyOpen 的配对 '}'] 替换为 newCode。
func splicePHPFunction(src, masked string, matchStart, bodyOpen int, newCode string) (string, bool) {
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

// hotspotNameHints 是命名启发式的关键词（Profile 不可用时的降级路径）。
//
// PHP 生态的热点函数名高度集中在「求和/循环/查询/渲染/处理」这几类，
// 命中关键词后再按调用点频次排序，通常能给出可用的候选列表。
var hotspotNameHints = []string{
	"sum", "total", "calc", "compute", "loop", "work", "hot", "bench", "run", "main",
	"process", "handle", "render", "query", "parse", "sort", "find", "fib", "benchmark",
}

// heuristicHotspots 按「关键词命中 + 调用点频次」挑选候选热点。
//
// 调用点频次来自屏蔽后源码中 `name(` 的出现次数——被调用越多的函数越可能是热点。
// 一个都没命中关键词且没有调用点时，退回函数定义顺序的前若干个，保证不会返回空。
func heuristicHotspots(funcs []string, src string) []string {
	masked := maskPHPComments(src)
	type scored struct {
		name  string
		score int
	}
	list := make([]scored, 0, len(funcs))
	for _, f := range funcs {
		score := 0
		if masked != "" {
			score += strings.Count(masked, f+"(")
		}
		lower := strings.ToLower(f)
		for _, hint := range hotspotNameHints {
			if strings.Contains(lower, hint) {
				score += 10
				break
			}
		}
		list = append(list, scored{name: f, score: score})
	}
	// 分数降序；同分按函数名升序，保证结果确定性（便于实验复现）。
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].name < list[j].name
	})
	out := make([]string, 0, hotspotLimit)
	for _, e := range list {
		if len(out) >= hotspotLimit {
			break
		}
		out = append(out, e.name)
	}
	return out
}

// parseCachegrind 解析 Xdebug 的 cachegrind profile，返回按自身耗时降序的函数名。
//
// cachegrind 文本结构（节选）：
//
//	fn=(2) sum            ← 当前函数（自身耗时记录紧随其后）
//	4 5000 400
//	cfn=(3) array_sum     ← 子调用：其后的耗时是「被调函数」的，不计入 sum 自身
//	calls=1 0 0
//	4 2000 100
//
// 因此只累加「fn= 之后、cfn=/calls= 之前」的耗时列，得到的是自身耗时（self cost），
// 这正是优化的目标。php:: 前缀是 PHP 内部函数，统一过滤。
func parseCachegrind(data []byte) []string {
	counts := map[string]int64{}
	current := ""
	inCallee := false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "fn="):
			current = cleanCachegrindName(strings.TrimPrefix(line, "fn="))
			inCallee = false
		case strings.HasPrefix(line, "cfn="), strings.HasPrefix(line, "cfl="),
			strings.HasPrefix(line, "calls="):
			inCallee = true
		case strings.HasPrefix(line, "fl="), strings.HasPrefix(line, "fi="),
			strings.HasPrefix(line, "fe="), strings.HasPrefix(line, "events:"),
			strings.HasPrefix(line, "positions:"), strings.HasPrefix(line, "version:"),
			strings.HasPrefix(line, "creator:"), strings.HasPrefix(line, "cmd:"),
			strings.HasPrefix(line, "part:"), strings.HasPrefix(line, "summary:"):
			// 元信息行：不影响当前函数状态。
		default:
			if inCallee || current == "" {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			if _, err := strconv.Atoi(fields[0]); err != nil {
				continue // 非「行号 耗时」结构（如自定义头）
			}
			cost, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				continue
			}
			counts[current] += cost
		}
	}
	type kv struct {
		name  string
		count int64
	}
	list := make([]kv, 0, len(counts))
	for name, c := range counts {
		list = append(list, kv{name: name, count: c})
	}
	// 自身耗时降序；相同时按名字升序，保证确定性。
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
	return out
}

// cleanCachegrindName 清理 cachegrind 函数名：去掉 `(N) ` 前缀与 PHP 内部函数。
func cleanCachegrindName(raw string) string {
	name := strings.TrimSpace(raw)
	if strings.HasPrefix(name, "(") {
		if idx := strings.Index(name, ")"); idx >= 0 {
			name = strings.TrimSpace(name[idx+1:])
		}
	}
	// PHP 内部函数（php::strlen 等）不是用户可优化的源码，直接忽略。
	if strings.HasPrefix(name, "php::") || name == "" {
		return ""
	}
	if strings.Contains(name, "{closure}") || strings.Contains(name, "{main}") {
		return ""
	}
	// 匿名 include/require 也是运行时机制，不属于可优化热点。
	if name == "include" || name == "require" || name == "require_once" || name == "include_once" {
		return ""
	}
	return name
}
