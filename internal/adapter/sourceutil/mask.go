package sourceutil

// 本文件在源码分析前「屏蔽」注释与字符串字面量（替换为等长空格），
// 避免函数定位/依赖提取被注释内容污染（如注释里的 "O(n)" 被误判为函数签名）。
// 关键：所有「状态内字符」（含起始/结束引号、注释定界符）都必须屏蔽，
// 否则残留引号会误导后续括号匹配。

// maskComments 按语言屏蔽注释与字符串，保持字节长度不变（偏移/行号不变）。
func maskComments(src string, lang Language) string {
	if lang.Name == "python" {
		return maskPython(src)
	}
	return maskCStyle(src)
}

// maskCStyle 屏蔽 C 风格注释与字符串（Go/C++/Java）：//  /* */  "..."  '...'  `...`。
func maskCStyle(src string) string {
	b := []byte(src)
	n := len(b)
	var inLine, inBlock, inStr, inRune, inRaw, escaped bool
	for i := 0; i < n; i++ {
		ch := b[i]
		if inLine {
			if ch == '\n' {
				inLine = false
			} else {
				b[i] = ' '
			}
			continue
		}
		if inBlock {
			b[i] = ' '
			if ch == '*' && i+1 < n && b[i+1] == '/' {
				b[i+1] = ' '
				inBlock = false
				i++
			}
			continue
		}
		if inRaw {
			b[i] = ' '
			if ch == '`' {
				inRaw = false
			}
			continue
		}
		if inStr {
			b[i] = ' '
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if inRune {
			b[i] = ' '
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '\'' {
				inRune = false
			}
			continue
		}
		switch ch {
		case '/':
			if i+1 < n && b[i+1] == '/' {
				b[i], b[i+1] = ' ', ' '
				inLine = true
				i++
			} else if i+1 < n && b[i+1] == '*' {
				b[i], b[i+1] = ' ', ' '
				inBlock = true
				i++
			}
		case '"':
			inStr = true
			b[i] = ' '
		case '\'':
			inRune = true
			b[i] = ' '
		case '`':
			inRaw = true
			b[i] = ' '
		}
	}
	return string(b)
}

// maskPython 屏蔽 Python 注释与字符串：#  "..."  '...'  ”'...”'  """..."""。
func maskPython(src string) string {
	b := []byte(src)
	n := len(b)
	var inHash, inStr, inRune, inTripleS, inTripleD, escaped bool
	for i := 0; i < n; i++ {
		ch := b[i]
		if inHash {
			if ch == '\n' {
				inHash = false
			} else {
				b[i] = ' '
			}
			continue
		}
		if inTripleD {
			b[i] = ' '
			if ch == '"' && i+2 < n && b[i+1] == '"' && b[i+2] == '"' {
				b[i+1], b[i+2] = ' ', ' '
				inTripleD = false
				i += 2
			}
			continue
		}
		if inTripleS {
			b[i] = ' '
			if ch == '\'' && i+2 < n && b[i+1] == '\'' && b[i+2] == '\'' {
				b[i+1], b[i+2] = ' ', ' '
				inTripleS = false
				i += 2
			}
			continue
		}
		if inStr {
			b[i] = ' '
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if inRune {
			b[i] = ' '
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '\'' {
				inRune = false
			}
			continue
		}
		switch ch {
		case '#':
			inHash = true
			b[i] = ' '
		case '"':
			if i+2 < n && b[i+1] == '"' && b[i+2] == '"' {
				b[i], b[i+1], b[i+2] = ' ', ' ', ' '
				inTripleD = true
				i += 2
			} else {
				inStr = true
				b[i] = ' '
			}
		case '\'':
			if i+2 < n && b[i+1] == '\'' && b[i+2] == '\'' {
				b[i], b[i+1], b[i+2] = ' ', ' ', ' '
				inTripleS = true
				i += 2
			} else {
				inRune = true
				b[i] = ' '
			}
		}
	}
	return string(b)
}
