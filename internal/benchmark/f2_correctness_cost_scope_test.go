package benchmark

// 本文件是 F2 的范围守卫：`ValidateCorrectness` 的调用次数必须与**事实**一致。
//
// # F2 的原始判断与核实结果
//
// 登记时写的是「7 次 `ValidateCorrectness` 成本未评估」，并标「转 ④-7，
// 需引擎返回输出证据才能复用」。
//
// 核实后：
//
//	活跃路径（`Engine.RunBenchmark`）只调 **2 次** —— 前置 1 次 + 后置 1 次。
//	「7 次」来自 `controlplane.ValidateCorrectnessRuns`（5 次一致性检查 + 前后各 1 次），
//	而它属于 ④ 的 23 节点流水线（`stage_nodes_verify.go`）—— N32 已判定非执行路径。
//
// 所以「复用输出以避免重复执行」这件事在今天**没有可优化的对象**：
// 2 次调用分别发生在采集**之前**与**之后**，中间是数十秒的压测 ——
// 前置的结果在后置时必须重新检查（那正是「跑负载把程序跑坏了」要发现的事），
// 复用前置输出等于跳过这次检查。
//
// # 本守卫做什么
//
// 钉住「活路径只调 2 次」这个事实。一旦有人加第三次（例如为了省成本把
// 一轮采集拆成两次 RunBenchmark 调用），本用例会红，迫使他回答
// 「这一额外检查发现什么前置/后置发现不了的问题」。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"testing"
)

// TestRunBenchmarkCallsCorrectnessExactlyTwice 钉住调用次数。
func TestRunBenchmarkCallsCorrectnessExactlyTwice(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "benchmark.go", nil, 0)
	if err != nil {
		t.Fatalf("解析 benchmark.go 失败: %v", err)
	}

	var count int
	var lines []int
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "RunBenchmark" {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "ValidateCorrectness" {
				return true
			}
			count++
			lines = append(lines, fset.Position(call.Pos()).Line)
			return true
		})
	}
	if count == 0 {
		t.Fatal("RunBenchmark 里一次 ValidateCorrectness 都没找到 —— 正确性检查被删了？")
	}
	if count != 2 {
		t.Fatalf("RunBenchmark 调了 %d 次 ValidateCorrectness（行 %v），期望 2 次（前置 + 后置）。\n\n"+
			"F2 的结论是「活路径只有 2 次、无可复用对象」——\n"+
			"加第三次必须回答：这次额外检查能发现前置/后置发现不了的什么问题？\n"+
			"如果只是想省成本，请注意前置与后置检查之间隔着整段压测，\n"+
			"复用前置输出等于跳过「跑负载把程序跑坏了」的检查。", count, lines)
	}
}

// TestCorrectnessRunsIsNotOnActivePath 钉住「7 次」那个数字的来源不在活路径。
func TestCorrectnessRunsIsNotOnActivePath(t *testing.T) {
	b, err := os.ReadFile("benchmark.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(b)
	for _, banned := range []string{"ValidateCorrectnessRuns", "CorrectnessInput"} {
		if containsStr(src, banned) {
			t.Fatalf("benchmark 包里出现了 %q —— 说明 5 次一致性检查被接进了活路径。"+
				"那会变成 7 次调用，F2 的成本问题随之成立，必须同时给出成本评估。", banned)
		}
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
