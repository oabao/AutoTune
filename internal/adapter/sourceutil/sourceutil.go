// Package sourceutil 提供语言无关的源码优化公共能力（D03 §3.2 / §10.4）。
//
// 将「括号匹配」「函数定位/替换」「Profile 热点解析」等与具体语言无关的逻辑抽离，
// 供各语言 Adapter（Go/Python/C++/Java）复用，实现「多语言源码优化」的引擎共享。
package sourceutil

import (
	"fmt"
	"regexp"
	"strings"
)

// Language 描述一种语言的源码优化参数：函数签名模式、函数体边界、注释语法。
type Language struct {
	Name           string         // go / python / cpp / java
	FuncPattern    *regexp.Regexp // 匹配函数定义，捕获组 1 = 函数名
	FuncKeyword    string         // 用于定位函数定义（如 "func " / "def "）
	BraceDelimited bool           // true: 函数体用 {} 括号；false: 用缩进（Python）
}

// 语言预设。C++/Java 的完整签名解析依赖 AST，此处提供基础正则（用于函数发现），
// 函数替换统一走「函数名(参数){」定义匹配（区分调用，详见 ReplaceFunction）。
var (
	GoLang = Language{
		Name:           "go",
		FuncPattern:    regexp.MustCompile(`func\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		FuncKeyword:    "func ",
		BraceDelimited: true,
	}
	PythonLang = Language{
		Name:           "python",
		FuncPattern:    regexp.MustCompile(`(?m)^\s*def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`),
		FuncKeyword:    "def ",
		BraceDelimited: false,
	}
	CppLang = Language{
		Name: "cpp",
		FuncPattern: regexp.MustCompile(
			`\b([A-Za-z_][A-Za-z0-9_]*)\s*\([^;{}]*\)[^;{}]*\{`),
		FuncKeyword:    "",
		BraceDelimited: true,
	}
	JavaLang = Language{
		Name: "java",
		FuncPattern: regexp.MustCompile(
			`\b([A-Za-z_][A-Za-z0-9_]*)\s*\([^;{}]*\)[^;{}]*\{`),
		FuncKeyword:    "",
		BraceDelimited: true,
	}
)

// controlFlowKeywords 是控制流/语言关键字黑名单，用于从函数候选里排除
// `if (...)`/`for (...)`/`while (...)` 等被正则误匹配为函数定义的控制流语句。
var controlFlowKeywords = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "case": true,
	"catch": true, "return": true, "new": true, "delete": true, "throw": true,
	"try": true, "do": true, "else": true, "goto": true, "sizeof": true,
	"typedef": true, "using": true, "namespace": true, "class": true,
	"struct": true, "enum": true, "union": true,
}

// ListFunctions 提取源码中的函数名（去重，保持出现顺序，排除控制流关键字）。
func ListFunctions(src string, lang Language) []string {
	masked := maskComments(src, lang) // 屏蔽注释，避免注释内容被误判为函数
	matches := lang.FuncPattern.FindAllStringSubmatch(masked, -1)
	seen := make(map[string]bool)
	var out []string
	for _, m := range matches {
		if len(m) > 1 && !seen[m[1]] && !controlFlowKeywords[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// ReplaceFunction 将指定函数整体替换为 newCode。
//
// 支持两种函数体边界：
//   - 括号语言（Go/C++/Java）：从函数签名后的 '{' 做括号匹配。
//   - 缩进语言（Python）：从 def 行后收集所有更深缩进的行。
func ReplaceFunction(src, funcName, newCode string, lang Language) (string, error) {
	if lang.BraceDelimited {
		return replaceBraceDelimited(src, funcName, newCode, lang)
	}
	return replaceIndented(src, funcName, newCode)
}

// replaceBraceDelimited 替换括号语言（{} 界定函数体）的函数。
//
// 有关键字的语言（Go：`func name(...)`）用关键字精确定位；
// 无关键字的语言（C++/Java：`ret name(...)`）用「参数后是 '{'」区分定义与调用。
func replaceBraceDelimited(src, funcName, newCode string, lang Language) (string, error) {
	if lang.FuncKeyword != "" {
		sig := lang.FuncKeyword + funcName + "("
		idx := strings.Index(src, sig)
		if idx < 0 {
			return "", fmt.Errorf("未找到函数 %s", funcName)
		}
		open := strings.Index(src[idx:], "{")
		if open < 0 {
			return "", fmt.Errorf("函数 %s 缺少函数体", funcName)
		}
		bodyStart := idx + open
		end, ok := FindMatchingBrace(src, bodyStart)
		if !ok {
			return "", fmt.Errorf("函数 %s 函数体括号不匹配", funcName)
		}
		return src[:idx] + strings.TrimSpace(newCode) + "\n\n" + src[end+1:], nil
	}

	target := funcName + "("
	from := 0
	for {
		idx := strings.Index(src[from:], target)
		if idx < 0 {
			return "", fmt.Errorf("未找到函数 %s", funcName)
		}
		abs := from + idx
		// 从 '(' 找配对的 ')'。
		parenClose, ok := FindMatchingParen(src, abs+len(funcName))
		if !ok {
			return "", fmt.Errorf("函数 %s 参数括号不匹配", funcName)
		}
		// 跳过 ')' 后的空白。
		j := parenClose + 1
		for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
			j++
		}
		if j < len(src) && src[j] == '{' {
			end, ok := FindMatchingBrace(src, j)
			if !ok {
				return "", fmt.Errorf("函数 %s 函数体括号不匹配", funcName)
			}
			// 无关键字语言：回溯到行首作为替换起点（newCode 应含完整签名，如返回类型/修饰符）。
			lineStart := abs
			for lineStart > 0 && src[lineStart-1] != '\n' {
				lineStart--
			}
			return src[:lineStart] + strings.TrimSpace(newCode) + "\n\n" + src[end+1:], nil
		}
		// 是调用（参数后不是 '{'），继续搜索下一个。
		from = abs + len(target)
	}
}

// replaceIndented 替换缩进语言（Python）的函数：收集 def 后所有更深缩进的行。
func replaceIndented(src, funcName, newCode string) (string, error) {
	lines := strings.Split(src, "\n")
	defIdx := -1
	defIndent := 0
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "def "+funcName+"(") {
			defIdx = i
			defIndent = len(line) - len(strings.TrimLeft(line, " \t"))
			break
		}
	}
	if defIdx < 0 {
		return "", fmt.Errorf("未找到函数 %s", funcName)
	}
	// 函数体结束于：缩进 <= def 缩进 的非空行（或文件末尾）。
	end := defIdx
	for i := defIdx + 1; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" {
			continue // 空行忽略
		}
		indent := len(line) - len(trimmed)
		if indent <= defIndent {
			break
		}
		end = i
	}
	var out []string
	out = append(out, lines[:defIdx]...)
	out = append(out, strings.TrimRight(newCode, "\n"))
	out = append(out, lines[end+1:]...)
	return strings.Join(out, "\n"), nil
}

// FindMatchingBrace 从 src[open]（一个 '{'）开始找配对的 '}'，跳过字符串与注释。
func FindMatchingBrace(src string, open int) (int, bool) {
	depth := 0
	inLine := false
	inBlock := false
	inStr := false
	inRaw := false
	inRune := false
	escaped := false
	for i := open; i < len(src); i++ {
		ch := src[i]
		if inLine {
			if ch == '\n' {
				inLine = false
			}
			continue
		}
		if inBlock {
			if ch == '*' && i+1 < len(src) && src[i+1] == '/' {
				inBlock = false
				i++
			}
			continue
		}
		if inRaw {
			if ch == '`' {
				inRaw = false
			}
			continue
		}
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inStr = false
			}
			continue
		}
		if inRune {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '\'' {
				inRune = false
			}
			continue
		}
		switch ch {
		case '/':
			if i+1 < len(src) && src[i+1] == '/' {
				inLine = true
				i++
			} else if i+1 < len(src) && src[i+1] == '*' {
				inBlock = true
				i++
			}
		case '"':
			inStr = true
		case '`':
			inRaw = true
		case '\'':
			inRune = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

// FindMatchingParen 从 src[open]（一个 '('）开始找配对的 ')'，跳过字符串与字符字面量。
func FindMatchingParen(src string, open int) (int, bool) {
	depth := 0
	inStr := false
	inRune := false
	escaped := false
	for i := open; i < len(src); i++ {
		ch := src[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inStr = false
			}
			continue
		}
		if inRune {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '\'' {
				inRune = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '\'':
			inRune = true
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

// ParsePprofTop 从 `pprof -top`（或类似 flat 列表）文本输出中提取热点函数名。
// pkgPrefix 用于过滤目标程序自身的函数（如 "main."）；空串表示不过滤。
func ParsePprofTop(out, pkgPrefix string) []string {
	var hotspots []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue // 跳过 header/空行
		}
		name := fields[len(fields)-1]
		if i := strings.Index(name, "["); i >= 0 {
			name = name[:i] // 去掉 [file.go:line] 后缀
		}
		if pkgPrefix != "" && !strings.HasPrefix(name, pkgPrefix) {
			continue
		}
		if strings.Contains(name, ".") && !seen[name] {
			seen[name] = true
			hotspots = append(hotspots, name)
		}
	}
	return hotspots
}
