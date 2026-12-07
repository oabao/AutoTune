package agent

import (
	"go/scanner"
	"go/token"
	"os"
	"regexp"
	"strings"
	"testing"
)

// 本文件是 T04 的静态守卫（设计 R5）：两条执行体必须走**同一份**分类与文案实现。
//
// # 为什么需要它
//
// 两条执行体（optimizer.Engine 与 agent.Runner）是两次独立实现，历史事故就是它们漂移：
// agent 侧曾经**根本没有**「候选配置应用失败」这条事件，于是生产主路径上「候选少了一个」
// 完全无从定位。N45 又把「跳过原因」引入了两条路径，同样的漂移风险再来一次 ——
// 这次漂移的后果是「同一个失败在有模型/无模型两种部署下得到不同的原因码」，
// 报告不可比，且没有任何报错。
//
// # 守卫什么
//
//  1. 每个跳过点都必须调用 Classify*Skip（分类只有一处实现）；
//  2. AttachSkips / SkipSummaryLine 各调用**恰好一次**（三字段一次落定、收口事件不漏）；
//  3. 不许内联原因码常量 —— 谁写 `adapter.SkipCauseXxx` 就变红。
//     内联的写法看起来无害，但它让「分类分叉」重新合法：两处一旦不同，没有断言会红。
//
// # 为什么剥注释
//
// 源码里的注释大量提到这些函数名（解释「为什么走共享实现」），直接做子串匹配会
// 让注释掉整个调用点仍然绿 —— 那是这类失效最常见的方式（比整行删除更常见）。

// TestBothExecutionPathsClassifySkips 断言两条执行体都走共享分类。
func TestBothExecutionPathsClassifySkips(t *testing.T) {
	engine := readCodeOnly(t, "../optimizer/engine.go")
	source := readCodeOnly(t, "agent.go")
	serveEval := readCodeOnly(t, "serve_eval.go")

	// 规则引擎：三个跳过点各有一份分类。
	mustContainCode(t, engine, "ClassifyApplySkip(", "engine.go 的 apply 跳过点必须走 ClassifyApplySkip（分类只有一处实现）")
	mustContainCode(t, engine, "ClassifyGateSkip(", "engine.go 的门禁跳过点必须走 ClassifyGateSkip")
	mustContainCode(t, engine, "ClassifyServeSkip(", "engine.go 的 serve 跳过点必须走 ClassifyServeSkip")
	mustContainCode(t, engine, "ClassifyMeasureSkip(", "engine.go 的测量跳过点必须走 ClassifyMeasureSkip")
	mustContainCode(t, engine, "AttachSkips(report, skips)", "engine.go 的跳过记录必须经 AttachSkips 一次落定")
	mustContainCode(t, engine, "SkipSummaryLine(report)", "engine.go 必须发收口事件（未归因计数恒在）")

	// LLM 执行体：apply / 门禁 / 收口 在 agent.go，serve 与测量分类在 serve_eval.go。
	mustContainCode(t, source, "ClassifyApplySkip(", "agent.go 的 apply 跳过点必须走 ClassifyApplySkip")
	mustContainCode(t, source, "ClassifyGateSkip(", "agent.go 的门禁跳过点必须走 ClassifyGateSkip")
	mustContainCode(t, source, "AttachSkips(report, skips)", "agent.go 的跳过记录必须经 AttachSkips 一次落定")
	mustContainCode(t, source, "SkipSummaryLine(report)", "agent.go 必须发收口事件")
	mustContainCode(t, serveEval, "ClassifyServeSkip(", "serve_eval.go 的 serve 跳过点必须走 ClassifyServeSkip")
	mustContainCode(t, serveEval, "ClassifyMeasureSkip(", "serve_eval.go 的测量跳过点必须走 ClassifyMeasureSkip")
}

// TestSkipCallSitesAreCountedExactly 断言调用点数量（漏一个就变红）。
//
// 数量的意义：AttachSkips 多次调用会让后一次覆盖前一次（丢记录）；SkipSummaryLine 漏掉
// 则「整轮没有任何未归因」与「忘了统计」再次不可区分。跳过的**记录点数**也必须精确 ——
// 每加一个跳过点而不记录，报告上就会凭空少一个候选（正是 N45 要消灭的那种缺陷）。
func TestSkipCallSitesAreCountedExactly(t *testing.T) {
	engine := readCodeOnly(t, "../optimizer/engine.go")
	source := readCodeOnly(t, "agent.go")

	// 四个参数候选跳过点（apply 失败 / 注入差集 / 门禁 / 测量）+ 两个源码候选跳过点。
	//
	// 「注入差集」（N45-d）是第四个：apply 报成功、注入路径却不用候选的键 ——
	// 那个候选没有被真正应用，必须跳过并记录，否则报告里又多一个「有数、有候选、
	// 有结论，全是假的」。
	if n := strings.Count(engine, "SkipRecord{"); n != 4 {
		t.Fatalf("engine.go 应有 4 个跳过记录点（apply 失败 / 注入差集 / 门禁 / 测量），实际 %d 个："+
			"新增跳过点时必须同步补记录，否则报告里会凭空少一个候选", n)
	}
	if n := strings.Count(source, "SkipRecord{"); n != 6 {
		t.Fatalf("agent.go 应有 6 个跳过记录点（参数候选 4 + 源码候选 2），实际 %d 个", n)
	}
	for name, src := range map[string]string{"engine.go": engine, "agent.go": source} {
		if n := strings.Count(src, "AttachSkips("); n != 1 {
			t.Fatalf("%s 里 AttachSkips 必须恰好调用 1 次（多次调用会互相覆盖），实际 %d 次", name, n)
		}
		if n := strings.Count(src, "SkipSummaryLine("); n != 1 {
			t.Fatalf("%s 里 SkipSummaryLine 必须恰好调用 1 次，实际 %d 次", name, n)
		}
	}
}

// TestNoInlinedSkipCauseLiterals 断言两条执行体不内联原因码常量。
//
// 正则匹配 `adapter.SkipCause` 后面紧跟大写字母的形态（即常量名），
// 类型引用（`adapter.SkipCause` 接空格/换行）不命中。
func TestNoInlinedSkipCauseLiterals(t *testing.T) {
	literal := regexp.MustCompile(`adapter\.SkipCause[A-Z]`)
	for _, path := range []string{"../optimizer/engine.go", "agent.go", "serve_eval.go"} {
		code := readCodeOnly(t, path)
		if loc := literal.FindString(code); loc != "" {
			t.Fatalf("%s 内联了原因码 %q：分类必须由 Classify*Skip 产出 —— "+
				"内联让「两条执行体分叉」重新合法，而分叉后没有任何断言会红", path, loc)
		}
	}
}

// mustContainCode 断言（已剥注释的）源码里存在 want。
func mustContainCode(t *testing.T, code, want, why string) {
	t.Helper()
	if !strings.Contains(code, want) {
		t.Fatalf("%s\n（守卫要求源码里存在这段代码：%q）", why, want)
	}
}

// readCodeOnly 读取源文件并把注释抹成空格（保留行结构，便于定位）。
//
// 与 controlplane/source_guard_test.go 的 stripGoComments 同一做法：用 go/scanner 做词法
// 分析而不是正则 —— `//` 也会出现在字符串字面量里，正则剥注释会把字符串内容吃掉。
func readCodeOnly(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	src := string(data)
	out := []byte(src)
	fset := token.NewFileSet()
	file := fset.AddFile(path, fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, []byte(src), func(_ token.Position, _ string) {}, scanner.ScanComments)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.COMMENT {
			continue
		}
		off := file.Offset(pos)
		for i := off; i < off+len(lit) && i < len(out); i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	return string(out)
}
