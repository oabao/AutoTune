package experiment

// 本文件是 L1 的守卫：节点产物的契约必须是 `Artifact`，不许退回 `any`。
//
// # 为什么这条守卫必须存在
//
// `any` 的退化**没有任何编译错误**、也没有任何行为测试会红 —— 它只是让
// 「随便传个东西」重新合法。而一旦有人为了少写一个 `ArtifactKind` 方法
// 把它改回 `any`，同一次改动里通常不会有任何其它症状。
//
// 事实依据（本项修复时实测）：旧的测试直接把 `"snapshot-dir-xyz"`（字符串）
// 当产物在链上传递。那不是测试写得随意，而是契约本来就允许 ——
// 契约只写在注释里时，测试会成为「契约有多松」的忠实记录。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// TestNodeHandlerUsesArtifactNotAny 钉住两个 handler 类型的签名。
func TestNodeHandlerUsesArtifactNotAny(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "pipeline.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("解析 pipeline.go 失败: %v", err)
	}

	checked := map[string]bool{}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			name := ts.Name.Name
			if name != "NodeHandler" && name != "TransitionHandler" {
				continue
			}
			ft, ok := ts.Type.(*ast.FuncType)
			if !ok {
				t.Fatalf("%s 不是函数类型？", name)
			}
			// 入参与出参都必须出现 Artifact，且**不许**出现 any。
			var params, results []string
			add := func(fl *ast.FieldList, dst *[]string) {
				if fl == nil {
					return
				}
				for _, fld := range fl.List {
					*dst = append(*dst, typeString(fld.Type))
				}
			}
			add(ft.Params, &params)
			add(ft.Results, &results)
			joined := strings.Join(append(params, results...), ",")
			if strings.Contains(joined, "any") {
				t.Fatalf("%s 的签名里还有 any（%s）。\n"+
					"L1：产物契约必须是 Artifact —— 退回 any 会让「随手传个字符串当产物」重新合法，"+
					"且**没有任何编译错误或测试会红**。", name, joined)
			}
			if !strings.Contains(joined, "Artifact") {
				t.Fatalf("%s 的签名里没有 Artifact（%s）", name, joined)
			}
			checked[name] = true
		}
	}
	for _, want := range []string{"NodeHandler", "TransitionHandler"} {
		if !checked[want] {
			t.Fatalf("没检查到 %s（改名了？本守卫需要同步）", want)
		}
	}
}

// TestArtifactContractIsMinimal 钉住契约的**最小性**。
//
// Artifact 只要求一个方法，这是刻意的：本包对产物的唯一操作是「非 nil 就往后传」。
// 如果有人往这个接口里加字段级方法（GetXxx() ...），说明上层的知识正在倒灌进叶包 ——
// 那会让 experiment 反过来依赖产物内部结构，环依赖随之出现。
func TestArtifactContractIsMinimal(t *testing.T) {
	src := mustReadL1(t, "pipeline.go")
	start := strings.Index(src, "type Artifact interface {")
	if start < 0 {
		t.Fatal("没找到 Artifact 定义（被删/改名了？）")
	}
	body := src[start:]
	if end := strings.Index(body, "}"); end >= 0 {
		body = body[:end]
	}
	// 去掉注释行后再数方法。
	var methods int
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "type Artifact") {
			continue
		}
		methods++
	}
	if methods != 1 {
		t.Fatalf("Artifact 应当只有 1 个方法（ArtifactKind），实际 %d 个。\n"+
			"加方法意味着本包开始关心产物内部结构 —— 那是环依赖的开始。", methods)
	}
}

func typeString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.InterfaceType:
		// `interface{}` 与 `any` 等价，两者都必须被判出来。
		return "any"
	case *ast.Ellipsis:
		return "..." + typeString(v.Elt)
	case *ast.StarExpr:
		return "*" + typeString(v.X)
	case *ast.SelectorExpr:
		return typeString(v.X) + "." + v.Sel.Name
	default:
		return "?"
	}
}

// mustReadL1 读取原始文件（含注释）。
func mustReadL1(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(b)
}
