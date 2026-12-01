package sourceutil

import (
	"regexp"
	"strings"
)

// 本文件实现统一源码分析结果（D03 §3.3.1）：
// 不同语言输出统一的 Program Model（函数 + 位置 + 调用关系 + 依赖），
// 作为「精准上下文供给」与「函数知识模型」的地基。

// Function 统一程序模型中的函数。
type Function struct {
	Name          string   `json:"name"`
	QualifiedName string   `json:"qualified_name,omitempty"` // 新增：如 math::sum / A::sum / Main.sum
	Owner         string   `json:"owner,omitempty"`          // 新增：直接归属作用域，如 A / math / Main
	File          string   `json:"file,omitempty"`
	LineStart     int      `json:"line_start,omitempty"`
	LineEnd       int      `json:"line_end,omitempty"`
	Calls         []string `json:"calls,omitempty"`
}

// Dependency 统一程序模型中的依赖（Go import / Python import / C++ include / Java import）。
type Dependency struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Module 统一程序模型中的模块（一组函数）。
type Module struct {
	Name      string     `json:"name"`
	Functions []Function `json:"functions"`
}

// Class 统一程序模型中的类/结构体/接口/枚举（新增维度，P0-6）。
type Class struct {
	Name          string `json:"name"`
	QualifiedName string `json:"qualified_name,omitempty"`
	Kind          string `json:"kind,omitempty"` // class / struct / interface / enum / union
	LineStart     int    `json:"line_start,omitempty"`
	LineEnd       int    `json:"line_end,omitempty"`
}

// ProgramModel 统一源码分析结果（D03 §3.3.1）。
type ProgramModel struct {
	ProgramID    string       `json:"program_id,omitempty"`
	Language     string       `json:"language,omitempty"`
	ParseEngine  string       `json:"parse_engine,omitempty"` // 新增：ast | regex
	Modules      []Module     `json:"modules,omitempty"`
	Classes      []Class      `json:"classes,omitempty"`    // 新增
	Namespaces   []string     `json:"namespaces,omitempty"` // 新增
	Dependencies []Dependency `json:"dependencies,omitempty"`
}

// ParseModel 从源码解析统一程序模型（函数 + 位置 + 调用关系 + 依赖）。
//
// C++/Java 走 AST 精确解析（失败/语法错误/疑似漏提取时降级正则）；go/python 保持正则路径不变。
// file 用于标注函数所在文件；module 名由 file 推导。
func ParseModel(src string, lang Language, programID, file string) ProgramModel {
	if m, ok := parseModelAST(src, lang, programID, file); ok {
		return m
	}
	return parseModelRegex(src, lang, programID, file)
}

// parseModelRegex 是原有正则解析路径（go/python 与 cpp/java 降级共用）。
func parseModelRegex(src string, lang Language, programID, file string) ProgramModel {
	funcs := parseFunctions(src, lang, file)
	model := ProgramModel{
		ProgramID:    programID,
		Language:     lang.Name,
		ParseEngine:  "regex",
		Dependencies: parseDependencies(src, lang),
	}
	if len(funcs) > 0 {
		model.Modules = []Module{{Name: moduleName(file), Functions: funcs}}
	}
	return model
}

// parseModelAST 尝试用 AST 解析 cpp/java；返回 ok=false 时由 ParseModel 降级正则。
func parseModelAST(src string, lang Language, programID, file string) (ProgramModel, bool) {
	if lang.Name != "cpp" && lang.Name != "java" {
		return ProgramModel{}, false
	}
	sp := newSymbolParser(lang.Name)
	if sp == nil {
		return ProgramModel{}, false
	}
	st, err := sp.Parse(src)
	if err != nil || st == nil {
		return ProgramModel{}, false
	}
	// 疑似漏提取：AST 未找到任何函数但正则能找到，说明 AST 覆盖有缺口，降级正则兜底。
	if len(st.Functions) == 0 && len(parseFunctions(src, lang, file)) > 0 {
		return ProgramModel{}, false
	}
	return symbolTableToModel(st, programID, lang.Name, file), true
}

// symbolTableToModel 将 AST 中间符号表映射回扩展版 ProgramModel。
func symbolTableToModel(st *SymbolTable, programID, langName, file string) ProgramModel {
	model := ProgramModel{
		ProgramID:    programID,
		Language:     langName,
		ParseEngine:  "ast",
		Classes:      classesFromSyms(st.Classes),
		Namespaces:   st.Namespaces,
		Dependencies: st.Dependencies,
	}
	if len(st.Functions) > 0 {
		funcs := make([]Function, 0, len(st.Functions))
		for _, f := range st.Functions {
			funcs = append(funcs, Function{
				Name:          f.Name,
				QualifiedName: f.QualifiedName,
				Owner:         f.Owner,
				File:          file,
				LineStart:     f.LineStart,
				LineEnd:       f.LineEnd,
				Calls:         f.Calls,
			})
		}
		model.Modules = []Module{{Name: moduleName(file), Functions: funcs}}
	}
	return model
}

// classesFromSyms 将 ClassSym 切片转换为 Class 切片。
func classesFromSyms(syms []ClassSym) []Class {
	out := make([]Class, 0, len(syms))
	for _, c := range syms {
		out = append(out, Class{
			Name:          c.Name,
			QualifiedName: c.QualifiedName,
			Kind:          c.Kind,
			LineStart:     c.LineStart,
			LineEnd:       c.LineEnd,
		})
	}
	return out
}

// moduleName 从文件路径推导模块名（去目录与扩展名；空则用 "<main>"）。
func moduleName(file string) string {
	if file == "" {
		return "<main>"
	}
	base := file
	if i := strings.LastIndexAny(base, "/\\"); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndex(base, "."); i > 0 {
		base = base[:i]
	}
	if base == "" {
		return file
	}
	return base
}

// funcLoc 是函数定义在源码中的位置（字节偏移）。
type funcLoc struct {
	name      string
	lineStart int
	bodyStart int
	bodyEnd   int
}

// parseFunctions 提取带位置与调用关系的函数列表。
func parseFunctions(src string, lang Language, file string) []Function {
	masked := maskComments(src, lang) // 屏蔽注释/字符串，避免污染函数定位与调用提取
	locs := locateFunctions(masked, lang)
	nameSet := make(map[string]bool, len(locs))
	for _, l := range locs {
		nameSet[l.name] = true
	}
	funcs := make([]Function, 0, len(locs))
	for _, l := range locs {
		funcs = append(funcs, Function{
			Name:      l.name,
			File:      file,
			LineStart: lineOf(src, l.lineStart),
			LineEnd:   lineOf(src, l.bodyEnd),
			Calls:     extractCalls(masked, l.bodyStart, l.bodyEnd, nameSet),
		})
	}
	return funcs
}

// locateFunctions 枚举所有函数定义的位置。
func locateFunctions(src string, lang Language) []funcLoc {
	var locs []funcLoc
	if lang.BraceDelimited {
		if lang.FuncKeyword != "" {
			locs = locateKeywordFuncs(src, lang)
		} else {
			locs = locateBraceFuncs(src, lang)
		}
	} else {
		locs = locateIndentedFuncs(src)
	}
	return locs
}

// locateKeywordFuncs 定位带关键字语言的函数（Go：`func name(`）。
func locateKeywordFuncs(src string, lang Language) []funcLoc {
	var locs []funcLoc
	key := lang.FuncKeyword
	from := 0
	for {
		idx := strings.Index(src[from:], key)
		if idx < 0 {
			break
		}
		abs := from + idx
		nameStart := abs + len(key)
		nameEnd := nameStart
		for nameEnd < len(src) && isIdentChar(src[nameEnd]) {
			nameEnd++
		}
		name := src[nameStart:nameEnd]
		if name == "" {
			from = abs + len(key)
			continue
		}
		open := strings.Index(src[abs:], "{")
		if open < 0 {
			from = abs + len(key)
			continue
		}
		bodyStart := abs + open
		end, ok := FindMatchingBrace(src, bodyStart)
		if !ok {
			from = abs + len(key)
			continue
		}
		locs = append(locs, funcLoc{name: name, lineStart: abs, bodyStart: bodyStart, bodyEnd: end})
		from = end + 1
	}
	return locs
}

// locateBraceFuncs 定位无关键字括号语言（C++/Java：`ret name(...) {`）。
func locateBraceFuncs(src string, lang Language) []funcLoc {
	var locs []funcLoc
	seen := map[string]bool{}
	// FuncPattern 捕获组 1 = 函数名（可能误报控制流，用黑名单排除）。
	matches := lang.FuncPattern.FindAllStringSubmatchIndex(src, -1)
	for _, m := range matches {
		if len(m) < 4 {
			continue
		}
		name := src[m[2]:m[3]]
		if controlFlowKeywords[name] || seen[name] {
			continue
		}
		parenOpen := m[3] // 捕获组 1 结束即 '(' 附近；精确定位 '('
		for parenOpen < len(src) && src[parenOpen] != '(' {
			parenOpen++
		}
		parenClose, ok := FindMatchingParen(src, parenOpen)
		if !ok {
			continue
		}
		j := parenClose + 1
		for j < len(src) && isSpace(src[j]) {
			j++
		}
		if j >= len(src) || src[j] != '{' {
			continue // 是调用/声明，非定义
		}
		end, ok := FindMatchingBrace(src, j)
		if !ok {
			continue
		}
		lineStart := m[0]
		for lineStart > 0 && src[lineStart-1] != '\n' {
			lineStart--
		}
		locs = append(locs, funcLoc{name: name, lineStart: lineStart, bodyStart: j, bodyEnd: end})
		seen[name] = true
	}
	return locs
}

// locateIndentedFuncs 定位缩进语言（Python：`def name(`）。
func locateIndentedFuncs(src string) []funcLoc {
	var locs []funcLoc
	lines := strings.Split(src, "\n")
	offset := 0
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(trimmed, "def ") {
			offset += len(line) + 1
			continue
		}
		rest := strings.TrimPrefix(trimmed, "def ")
		nameEnd := 0
		for nameEnd < len(rest) && isIdentChar(rest[nameEnd]) {
			nameEnd++
		}
		name := rest[:nameEnd]
		if name == "" {
			offset += len(line) + 1
			continue
		}
		defIndent := len(line) - len(trimmed)
		// 函数体结束于：缩进 <= defIndent 的非空行（或文件末尾）。
		bodyEndLine := i
		for j := i + 1; j < len(lines); j++ {
			l := lines[j]
			tr := strings.TrimLeft(l, " \t")
			if tr == "" {
				continue
			}
			if len(l)-len(tr) <= defIndent {
				break
			}
			bodyEndLine = j
		}
		// bodyStart = def 行之后；bodyEnd = bodyEndLine 行末尾偏移（不含末尾换行）。
		bodyStart := offset + len(line) + 1
		bodyEnd := 0
		for k := 0; k <= bodyEndLine; k++ {
			bodyEnd += len(lines[k])
			if k < bodyEndLine {
				bodyEnd++
			}
		}
		locs = append(locs, funcLoc{name: name, lineStart: offset, bodyStart: bodyStart, bodyEnd: bodyEnd})
		offset += len(line) + 1
	}
	return locs
}

// isIdentChar 判断是否为标识符字符。
func isIdentChar(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// lineOf 计算字节偏移对应的行号（1-based）。
func lineOf(src string, offset int) int {
	if offset < 0 {
		return 0
	}
	if offset > len(src) {
		offset = len(src)
	}
	return strings.Count(src[:offset], "\n") + 1
}

// extractCalls 在函数体范围内提取对「本程序函数」的调用（按出现顺序去重）。
func extractCalls(src string, bodyStart, bodyEnd int, nameSet map[string]bool) []string {
	if bodyStart < 0 || bodyEnd > len(src) || bodyEnd <= bodyStart {
		return nil
	}
	body := src[bodyStart:bodyEnd]
	re := regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	var calls []string
	seen := map[string]bool{}
	for _, m := range re.FindAllStringSubmatchIndex(body, -1) {
		if len(m) < 4 {
			continue
		}
		name := body[m[2]:m[3]]
		if nameSet[name] && !controlFlowKeywords[name] && !seen[name] {
			seen[name] = true
			calls = append(calls, name)
		}
	}
	return calls
}

// parseDependencies 按语言提取依赖。
// 注意：依赖提取不屏蔽字符串（Go import / C++ include 的依赖名就在引号/尖括号里），
// 依赖正则足够精确，注释里的伪 import 属极小概率边缘情况。
func parseDependencies(src string, lang Language) []Dependency {
	var deps []Dependency
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" && !seen[name] {
			seen[name] = true
			deps = append(deps, Dependency{Name: name})
		}
	}
	switch lang.Name {
	case "go":
		// import ( "a" "b" ) 与 import "a"。
		for _, m := range regexp.MustCompile(`import\s*\(\s*([^)]*)\)`).FindAllStringSubmatch(src, -1) {
			for _, l := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
				add(l[1])
			}
		}
		for _, m := range regexp.MustCompile(`import\s+"([^"]+)"`).FindAllStringSubmatch(src, -1) {
			add(m[1])
		}
	case "python":
		for _, m := range regexp.MustCompile(`(?m)^\s*import\s+([A-Za-z_][A-Za-z0-9_]*)`).FindAllStringSubmatch(src, -1) {
			add(m[1])
		}
		for _, m := range regexp.MustCompile(`(?m)^\s*from\s+([A-Za-z_][A-Za-z0-9_.]*)`).FindAllStringSubmatch(src, -1) {
			add(m[1])
		}
	case "cpp":
		for _, m := range regexp.MustCompile(`#include\s*[<"]([^>"]+)[>"]`).FindAllStringSubmatch(src, -1) {
			add(m[1])
		}
	case "java":
		for _, m := range regexp.MustCompile(`import\s+([A-Za-z_][A-Za-z0-9_.]*)\s*;`).FindAllStringSubmatch(src, -1) {
			add(m[1])
		}
	}
	return deps
}
