package sourceutil

import (
	"strconv"
	"strings"
)

// 本文件实现「精准上下文供给」：从统一程序模型切出「热点函数 + 直接调用关系 + 依赖」，
// 供 LLM 源码优化在真实大代码库上只看到它该看的那一小块（D03 §3.3.1 + D05 函数知识模型）。

// indexFunctions 建立函数名 → 函数索引（跨模块）。
func indexFunctions(model ProgramModel) map[string]Function {
	m := make(map[string]Function)
	for _, mod := range model.Modules {
		for _, f := range mod.Functions {
			if _, ok := m[f.Name]; !ok {
				m[f.Name] = f
			}
		}
	}
	return m
}

// stripQualifier 去掉包/类限定前缀（如 "main.parallelSum" → "parallelSum"、"(String, Object)" 等 Profile 噪声）。
func stripQualifier(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

// sliceFunction 按行号从源码切出函数片段。
func sliceFunction(src string, f Function) string {
	lines := strings.Split(src, "\n")
	if f.LineStart < 1 || f.LineEnd < f.LineStart {
		return ""
	}
	start := f.LineStart - 1
	end := f.LineEnd
	if end > len(lines) {
		end = len(lines)
	}
	if start >= len(lines) {
		return ""
	}
	return strings.Join(lines[start:end], "\n")
}

// SliceContext 构建精准上下文：热点函数及其直接调用的函数（深度 1）+ 依赖列表。
//
// hotspotNames 可能带包/类前缀（Go pprof 的 "main.parallelSum"、Java JFR 的 "Main.sum"），
// 会自动去限定符匹配到模型中的函数。
func SliceContext(src string, model ProgramModel, hotspotNames []string) string {
	byName := indexFunctions(model)
	var sb strings.Builder

	emitted := make(map[string]bool)
	var queue []string
	for _, h := range hotspotNames {
		name := stripQualifier(h)
		if f, ok := byName[name]; ok && f.Name != "" {
			queue = append(queue, f.Name)
		}
	}

	// 广度优先，深度 2（热点函数 + 其直接调用函数），避免上下文爆炸。
	for depth := 0; depth < 2 && len(queue) > 0; depth++ {
		var next []string
		for _, name := range queue {
			if emitted[name] {
				continue
			}
			f := byName[name]
			if f.Name == "" {
				continue
			}
			emitted[name] = true
			sb.WriteString("函数 " + name + "（行 " + strconv.Itoa(f.LineStart) + "-" + strconv.Itoa(f.LineEnd) + "）:\n")
			sb.WriteString(sliceFunction(src, f))
			sb.WriteString("\n\n")
			for _, c := range f.Calls {
				if !emitted[c] {
					if cf, ok := byName[c]; ok && cf.Name != "" {
						next = append(next, cf.Name)
					}
				}
			}
		}
		queue = next
	}

	if len(model.Dependencies) > 0 {
		sb.WriteString("依赖:\n")
		for _, d := range model.Dependencies {
			sb.WriteString("- " + d.Name + "\n")
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}
