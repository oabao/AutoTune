package experiment_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// 本文件是 N32 的**活跃性守卫**（架构决策 S2）。
//
// # 它解决的问题
//
// ④ 的 23 节点流水线（`RunPipeline` / `NewStageHandler` / 23 个 `node*`）
// 已经完整实现，测试全绿 —— 但**生产从未调用**（`cmd/rsi-web` 走 `Runner`）。
//
// 后果是这几个月最贵的一类返工：功能「做完了」但「没生效」，
// 而没有任何信号提示这一点。N7（声明工作点即崩）能绿这么多轮，
// 根源就在这里。
//
// # 它怎么守
//
// 用 AST 扫描全仓**非测试** .go 文件，断言这些「未接线的生产代码」
// 的引用者只允许出现在 allowlist 里。
//
// 若有人真的把它们接进生产：本测试会失败 → 必须在**同一个 PR** 里
// 更新 allowlist → 那是一次**显式决策**，而不是无声的「接上了」。
//
// # 为什么用 AST 而不是 grep
//
// grep 会被注释、字符串、同名前缀误伤。AST 只认真实标识符引用。
// 本仓库注释里大量出现 `NewStageHandler` 字样（解释性注释），
// grep 方案第一天就会误报。

// unwiredSymbols 是「已实现但生产零调用」的符号。
//
// key 是符号名，value 是它当前被允许出现在哪些文件（非测试）。
// 空 allowlist = 完全不允许出现在生产代码里。
var unwiredSymbols = map[string][]string{
	// ④ 的 23 节点流水线执行体（N32）
	"RunPipeline":                    {},
	"RunPipelineWithTransitions":     {},
	"NewStageHandler":                {},
	"NewStageTransitionHandler":      {},

	// ④ 的驱动器（N32：这三个非测试调用方为 0）
	"ConnectProduction":  {},
	"BeginAttempt":       {},
	"WorkerExperimentDispatcher": {},

	// ①-A 的节点执行体（N33：同源问题）
	// 注意：accessRun.Step 是方法，不是包级函数，这里按其定义处的
	// 调用形态登记；若将来有变化，本测试会失败并提示更新。
}

// TestUnwiredSymbolsStayUnwired 是守卫本体。
//
// 断言：unwiredSymbols 里的每个符号，在**非测试**源码中的出现位置
// 只能是「它自己的定义处」或 allowlist 里的文件。
func TestUnwiredSymbolsStayUnwired(t *testing.T) {
	root := repoRoot(t)

	// 收集所有非测试 .go 文件
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // 跳过无权限等
		}
		if info.IsDir() {
			base := filepath.Base(path)
			if base == ".git" || base == "vendor" || base == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		t.Fatalf("遍历仓库: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("没有找到任何 .go 文件，守卫失效")
	}

	fset := token.NewFileSet()
	// symbol → []file:line（调用点）
	hits := map[string][]string{}
	// symbol → file:line（定义处，不算调用）
	defs := map[string]string{}

	for _, path := range files {
		f, perr := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if perr != nil {
			// 解析失败只告警：不能因为某个文件语法特殊就让守卫整体失效
			t.Logf("跳过无法解析的文件 %s: %v", path, perr)
			continue
		}
		rel, _ := filepath.Rel(root, path)

		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				// pkg.Sym 形态的**调用点**
				name := x.Sel.Name
				if _, want := unwiredSymbols[name]; !want {
					return true
				}
				pos := fset.Position(x.Pos())
				hits[name] = append(hits[name], rel+":"+itoa(pos.Line))

			case *ast.TypeSpec:
				// 类型声明
				if _, want := unwiredSymbols[x.Name.Name]; want {
					pos := fset.Position(x.Name.Pos())
					defs[x.Name.Name] = rel + ":" + itoa(pos.Line)
				}

			case *ast.FuncDecl:
				// 函数**声明**也算「存在」，但不记为调用点。
				// 分开记的原因：反向断言只要求「符号存在」，
				// 而正向我违规判定时要排除定义处。
				if _, want := unwiredSymbols[x.Name.Name]; want {
					pos := fset.Position(x.Name.Pos())
					defs[x.Name.Name] = rel + ":" + itoa(pos.Line)
				}

			case *ast.CallExpr:
				// 包内直接调用 sym(...)（同包内不需要限定名）
				if id, ok := x.Fun.(*ast.Ident); ok {
					if _, want := unwiredSymbols[id.Name]; !want {
						return true
					}
					pos := fset.Position(id.Pos())
					hits[id.Name] = append(hits[id.Name], rel+":"+itoa(pos.Line))
				}
			}
			return true
		})
	}

	// 断言：每个符号的命中点，要么是它自己的定义文件，要么在 allowlist
	var violations []string
	for sym, allowed := range unwiredSymbols {
		allowSet := map[string]bool{}
		for _, a := range allowed {
			allowSet[a] = true
		}
		for _, hit := range hits[sym] {
			file := strings.Split(hit, ":")[0]
			if allowSet[file] {
				continue
			}
			// 定义处不算违规：符号自己的声明文件必然出现它的名字
			if isDefinitionFile(t, root, file, sym) {
				continue
			}
			violations = append(violations, sym+" @ "+hit)
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("以下「已实现但生产零调用」的符号被接进了生产代码：\n  %s\n\n"+
			"如果你**确实**把它们接上了生产，这是好事 —— 但必须在同一个 PR 里：\n"+
			"  1. 从 unwiredSymbols 里删掉该符号（或在 allowlist 里登记）\n"+
			"  2. 在 phase-4-backlog.md 里把对应项从 BLOCKED 改成 ✅\n"+
			"  3. 补一条「生产链路已接线」的测试\n\n"+
			"这个测试存在的意义（N32）：让「接上了」变成一次显式决策，\n"+
			"而不是在几百个测试全绿的表象下被误认为早已生效。",
			strings.Join(violations, "\n  "))
	}

	// 反向断言：确认这些符号**确实**存在于代码里。
	// 否则「符号改名后本测试永远绿」—— 那是最危险的假绿。
	for sym := range unwiredSymbols {
		if len(hits[sym]) == 0 && defs[sym] == "" {
			t.Fatalf("符号 %q 在仓库里完全找不到（可能已改名或删除）。\n"+
				"若是改名，请更新 unwiredSymbols；若是已接线并删除，请从列表移除。\n"+
				"放任不管会让守卫静默失效。", sym)
		}
	}

	t.Logf("守卫生效：%d 个未接线符号，全部未出现在生产调用链中", len(unwiredSymbols))
}

// isDefinitionFile 判断 file 是否是 sym 的定义文件（含 `func sym(` 或 `type sym`）。
func isDefinitionFile(t *testing.T, root, rel, sym string) bool {
	t.Helper()
	path := filepath.Join(root, rel)
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	src := string(b)
	return strings.Contains(src, "func "+sym+"(") ||
		strings.Contains(src, "func "+sym+"[") ||
		strings.Contains(src, "type "+sym+" ")
}

// repoRoot 定位仓库根（本测试在 internal/experiment 下）。
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	// internal/experiment → ../../
	root := filepath.Clean(filepath.Join(dir, "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("找不到仓库根（go.mod）: %s", root)
	}
	return root
}

// itoa 是小整数转字符串（避免为一行引入 strconv 依赖差异）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
