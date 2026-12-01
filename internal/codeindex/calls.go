package codeindex

import (
	"regexp"
)

// 本文件提供「跨文件调用候选」提取：补齐单文件解析看不到的跨文件调用关系。
//
// 为什么需要它：sourceutil.ParseModel 产出的 Function.Calls 只包含**本文件内**的调用
// （其内部用当前文件的函数名集合做过滤，跨文件目标会被丢弃）。项目级索引必须采用
// 「先收集候选名 → 再用全项目符号名解析」的两段式策略，才能把 a.cpp → b.cpp 的边建起来。

// callCandidatePattern 匹配标识符调用：`name(` / `name<T>(` / `obj.name(` / `ns::name(`。
//
// 捕获组 1 为紧邻 '(' 的标识符（限定符天然被丢弃：`math::sum(` 匹配到 `sum`）。
var callCandidatePattern = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^<>()\n]{0,120}>\s*)?\(`)

// callNoiseNames 是调用候选里的噪声名（控制流/语言关键字），提前剔除以免污染候选集合。
var callNoiseNames = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "case": true,
	"catch": true, "return": true, "new": true, "delete": true, "throw": true,
	"try": true, "do": true, "else": true, "goto": true, "sizeof": true,
	"typedef": true, "using": true, "namespace": true, "class": true,
	"struct": true, "enum": true, "union": true, "template": true,
	"defined": true, "decltype": true, "alignof": true, "static_assert": true,
	"__attribute__": true, "operator": true,
}

// extractCallCandidates 从源码片段提取调用候选名。
//
// 处理：屏蔽注释/字符串 → 正则提取 → 去限定符 → 去噪声 → 按出现序去重。
// 候选是否真的是一次「对本项目符号的调用」由调用方用全项目符号名集合判定。
func extractCallCandidates(segment, langName string) []string {
	if segment == "" {
		return nil
	}
	masked := maskSource(segment, langName)
	matches := callCandidatePattern.FindAllStringSubmatch(masked, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		name := stripQualifier(m[1])
		if name == "" || callNoiseNames[name] || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// 屏蔽器的状态机状态。
const (
	maskNormal = iota
	maskLineComment
	maskBlockComment
	maskString
	maskRune
	maskRawString
)

// maskSource 把注释与字符串字面量替换为等长空格（保持偏移不变）。
//
// 目的：避免注释里的 `// 调用 compact_room()` 或字符串里的 "foo()" 被误当成真实调用。
// `#` 行注释只对 python 生效（C/C++ 的 `#` 是预处理指令，不能屏蔽）。
//
// 已知限制：python 的三引号字符串按普通引号成对处理，含引号的 docstring 可能被
// 多屏蔽或少屏蔽若干字符；这只影响「候选召回」的精度，不会破坏索引正确性。
func maskSource(src, langName string) string {
	b := []byte(src)
	n := len(b)
	hashComments := langName == "python"
	state := maskNormal
	escaped := false
	for i := 0; i < n; i++ {
		ch := b[i]
		switch state {
		case maskLineComment:
			if ch == '\n' {
				state = maskNormal
				continue
			}
			b[i] = ' '
		case maskBlockComment:
			b[i] = ' '
			if ch == '*' && i+1 < n && b[i+1] == '/' {
				b[i+1] = ' '
				state = maskNormal
				i++
			}
		case maskString:
			b[i] = ' '
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				state = maskNormal
			}
		case maskRune:
			b[i] = ' '
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '\'' {
				state = maskNormal
			}
		case maskRawString:
			b[i] = ' '
			if ch == '`' {
				state = maskNormal
			}
		default:
			switch {
			case ch == '/' && i+1 < n && b[i+1] == '/':
				b[i], b[i+1] = ' ', ' '
				state = maskLineComment
				i++
			case ch == '/' && i+1 < n && b[i+1] == '*':
				b[i], b[i+1] = ' ', ' '
				state = maskBlockComment
				i++
			case hashComments && ch == '#':
				b[i] = ' '
				state = maskLineComment
			case ch == '"':
				b[i] = ' '
				state = maskString
			case ch == '\'':
				b[i] = ' '
				state = maskRune
			case ch == '`':
				b[i] = ' '
				state = maskRawString
			}
		}
	}
	return string(b)
}
