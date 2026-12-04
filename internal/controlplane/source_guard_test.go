package controlplane

import (
	"go/scanner"
	"go/token"
	"strings"
	"testing"
)

// 本文件是「源码接线守卫」的公共工具。
//
// # 为什么需要它（由 team-lead 实测发现）
//
// 上一轮的守卫直接对源码做 `strings.Contains("ar.SetSearchStrategy(req.SearchStrategy)")`。
// 把那一行改成注释（`// DISABLED: ar.SetSearchStrategy(...)`）后测试**依然通过** ——
// 因为 `strings.Contains` 匹配到了注释里的字符串。注释掉接线是这类失效最常见的方式
// （比整行删除更常见：删除会让 diff 更显眼，注释则像一次临时试验），
// 于是「挡住这种失效」正是守卫最该做的事情。
//
// 做法：用标准库 go/scanner 把注释抹成空格（保留换行与其余源码的位置），
// 再对「只剩代码」的文本做匹配。用词法分析而不是正则，是因为 `//` 也会出现在字符串
// 字面量里（例如本文件里那些文案），正则剥注释会把字符串内容一起吃掉。

// stripGoComments 返回把注释替换为空格后的源码（长度与行结构保持不变）。
//
// 注释外的字节原样保留，因此按偏移定位/截取窗口的守卫逻辑不受影响。
// 解析失败（非 Go 源码）时返回原文：守卫宁可误报「找不到」，也不要因为语法错误
// 静默放行。
func stripGoComments(src string) string {
	out := []byte(src)
	fset := token.NewFileSet()
	file := fset.AddFile("guard.go", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, []byte(src), func(_ token.Position, msg string) {}, scanner.ScanComments)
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

// mustContainGoCode 断言源码里存在 want 这段**可执行代码**（注释中的同名文本不算）。
//
// 断言用「只保留代码的源码」匹配，所以注释掉该行会让断言失败。
func mustContainGoCode(t *testing.T, src, want, why string) {
	t.Helper()
	if !strings.Contains(stripGoComments(src), want) {
		t.Fatalf("%s\n（守卫要求源码里存在这段代码：%q；整行删除或注释掉都会命中本断言）", why, want)
	}
}

// mustContainGoCodeInOrder 断言若干代码片段都存在，且**按给定顺序**出现。
//
// 为什么还要管顺序：「接线存在但接错了位置」是删不掉的失效方式 —— 例如把
// `ar.SetSearchStrategy(...)` 挪到 `ar.Run(...)` 之后（写在返回值之后等于没接），
// 或者挪到 `ar.SetRounds(...)` 之前（看似正常，实际被后续逻辑覆盖）。纯存在性检查
// 对这两种都无能为力，而从行为上测（真跑 execute）成本高得多。
func mustContainGoCodeInOrder(t *testing.T, src string, snippets []string, why string) {
	t.Helper()
	code := stripGoComments(src)
	cursor := 0
	for _, want := range snippets {
		idx := strings.Index(code[cursor:], want)
		if idx < 0 {
			t.Fatalf("%s\n守卫要求以下片段按顺序出现，%q 缺失或位置不对（顺序：%v）",
				why, want, snippets)
		}
		cursor += idx + len(want)
	}
}

// TestStripGoCommentsIgnoresCommentedOutCode 是守卫自身的守卫。
//
// 没有它的话，「剥注释」这一步失效（比如 scanner 用错、注释被原样返回）会让所有接线
// 守卫重新变成「注释掉也算通过」，而那种回归是**静默**的：所有测试仍然全绿。
// 这里直接验证「注释里的代码不参与匹配」这件事本身。
func TestStripGoCommentsIgnoresCommentedOutCode(t *testing.T) {
	sample := "func f() {\n\t// ar.SetSearchStrategy(req.SearchStrategy)\n\t" +
		"/* ar.SetSearchStrategy(req.SearchStrategy) */\n\ts := \"// ar.SetSearchStrategy(req.SearchStrategy)\"\n}\n"
	stripped := stripGoComments(sample)

	if got := strings.Count(stripped, "ar.SetSearchStrategy(req.SearchStrategy)"); got != 1 {
		t.Fatalf("剥注释后应只剩 1 处真实代码（字符串字面量里的那份不算注释，必须保留），实际 %d 处：\n%s", got, stripped)
	}
	if !strings.Contains(stripped, "s := \"// ar.SetSearchStrategy(req.SearchStrategy)\"") {
		t.Fatalf("字符串字面量里的 // 被误当成注释剥掉了（会把真实代码吃空）：\n%s", stripped)
	}
	// 行数与原文一致：守卫的「窗口截取」依赖行结构不变。
	if strings.Count(stripped, "\n") != strings.Count(sample, "\n") {
		t.Fatalf("剥注释改变了行结构：原文 %d 行，结果 %d 行", strings.Count(sample, "\n"), strings.Count(stripped, "\n"))
	}
}

// TestMustContainGoCodeRejectsCommentedOutLine 证明守卫对「两种破坏方式」都敏感：
// 注释掉该行、整行删除，都必须让断言失败。
//
// 用 t.Run + 子测试里起一个内嵌 *testing.T 的方式做不到（子测试无法在自身内部继续跑
// 一个会 Fatal 的断言），因此这里直接验证底层函数的行为：这两种输入都必须匹配不到。
func TestMustContainGoCodeRejectsCommentedOutLine(t *testing.T) {
	const want = "ar.SetSearchStrategy(req.SearchStrategy)"

	live := "func execute() {\n\tar := agent.New(nil, nil, nil, nil, spec)\n\t" + want + "\n}\n"
	if !strings.Contains(stripGoComments(live), want) {
		t.Fatalf("正常接线必须匹配到，否则守卫对真实代码误报")
	}

	commented := "func execute() {\n\tar := agent.New(nil, nil, nil, nil, spec)\n\t// DISABLED: " + want + "\n}\n"
	if strings.Contains(stripGoComments(commented), want) {
		t.Fatalf("注释掉的接线不能算存在 —— 这正是上一轮守卫漏掉的失效方式")
	}

	deleted := "func execute() {\n\tar := agent.New(nil, nil, nil, nil, spec)\n}\n"
	if strings.Contains(stripGoComments(deleted), want) {
		t.Fatalf("整行删除后不能算存在")
	}
}
