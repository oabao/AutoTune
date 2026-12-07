package adapterwiring

// 本文件守 P1a 新增契约里**最容易被下一批改坏、而当时没有任何测试盯着**的两点：
//
//	① Manifest.DomainOperations 与 InvokeDomainOperation 的 switch 分支必须一一对应
//	② 未知 op 的 error 文案必须逐字是「未知领域操作: %s」
//
// # 为什么必须有 ①
//
// P1a 把 Core 的 `switch op` 搬进了两个产品包，同时把「哪些 op 存在」的事实留在
// Manifest.DomainOperations（决策 D4）。于是**同一件事有了两份表达**：
// manifest 声明决定 `SupportsDomainOperation`（⇒ 前端把该 op 显示为「可用」），
// switch 分支决定它能不能真的执行。两份漂移后的症状正是设计里写的那种：
// 「前端能点，点了报未知操作」—— 而且报的是「未知领域操作」，排障方向完全错。
//
// 实测：删掉 starrocks 的 `case "validate_data"` 后，`internal/adapter/starrocks`、
// `internal/controlplane`、`internal/replay`、`./tests/...` **全绿**（无任何用例覆盖
// InvokeDomainOperation 的分发）。故这里做静态比对，不依赖真实集群。
//
// # 为什么 ② 只能静态/契约级断言
//
// 该文案是 `POST /programs/:id/component/:op` 的 400 响应体，属对外契约；
// 走真实 op 需要 StarRocks FE / Pulsar Broker，故只用「manifest 里不存在的 op」
// 触发 default 分支 —— 这一条不碰网络。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/pulsar"
	"rsi-platform/internal/adapter/starrocks"
)

// adapterSrcDir 是 internal/adapter 的源码目录（go test 的工作目录 = tests/adapterwiring）。
const adapterSrcDir = "../../internal/adapter"

// dispatchedOps 静态解析 <pkg>/component.go 里 InvokeDomainOperation 的 switch，
// 返回其 case 分支上的全部 op 名字面量。
//
// 用 AST 而不是正则：starrocks/component.go 里另有一处
// `case "base_compaction", "cumulative_compaction", "update_compaction"`（Compaction
// 分类），正则会把它们当成领域操作名。
func dispatchedOps(t *testing.T, pkg string) []string {
	t.Helper()
	path := filepath.Join(adapterSrcDir, pkg, "component.go")
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}

	var body *ast.BlockStmt
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "InvokeDomainOperation" || fn.Body == nil {
			continue
		}
		body = fn.Body
		break
	}
	if body == nil {
		t.Fatalf("%s 里找不到 func InvokeDomainOperation（契约被改名或删除？）", path)
	}

	var ops []string
	ast.Inspect(body, func(n ast.Node) bool {
		cc, ok := n.(*ast.CaseClause)
		if !ok || cc.List == nil { // nil List = default
			return true
		}
		for _, e := range cc.List {
			bl, ok := e.(*ast.BasicLit)
			if !ok || bl.Kind != token.STRING {
				continue
			}
			s, uerr := strconv.Unquote(bl.Value)
			if uerr != nil {
				continue
			}
			ops = append(ops, s)
		}
		return true
	})
	sort.Strings(ops)
	return ops
}

// declaredOps 是 manifest 声明的 op 名（已排序）。
func declaredOps(m *adapter.Manifest) []string {
	out := make([]string, 0, len(m.DomainOperations))
	for _, op := range m.DomainOperations {
		out = append(out, op.Name)
	}
	sort.Strings(out)
	return out
}

// TestDomainOperationDispatchMatchesManifest 断言两个产品包的「声明」与「分发」集合相等。
//
// 两个方向都要判：
//   - 声明了但没 case ⇒ 前端显示可用、点了报「未知领域操作」（本文件存在的原因）
//   - 有 case 但没声明 ⇒ 能力永不出现在清单里，是死分支（且 API 名与能力清单脱钩）
func TestDomainOperationDispatchMatchesManifest(t *testing.T) {
	cases := []struct {
		pkg      string
		manifest *adapter.Manifest
	}{
		{"starrocks", starrocks.New("").Describe()},
		{"pulsar", pulsar.New("", "").Describe()},
	}
	for _, c := range cases {
		t.Run(c.pkg, func(t *testing.T) {
			declared := declaredOps(c.manifest)
			dispatched := dispatchedOps(t, c.pkg)
			if len(declared) == 0 {
				t.Fatalf("%s 的 manifest 未声明任何 DomainOperations（fixture 失效，不是通过）", c.pkg)
			}

			declaredSet := make(map[string]bool, len(declared))
			for _, op := range declared {
				declaredSet[op] = true
			}
			dispatchedSet := make(map[string]bool, len(dispatched))
			for _, op := range dispatched {
				dispatchedSet[op] = true
			}

			for _, op := range declared {
				if !dispatchedSet[op] {
					t.Errorf("%s: manifest 声明了 %q，但 InvokeDomainOperation 没有对应 case"+
						"（前端会显示为可用，用户点了却报「未知领域操作」）", c.pkg, op)
				}
			}
			for _, op := range dispatched {
				if !declaredSet[op] {
					t.Errorf("%s: InvokeDomainOperation 有 case %q，但 manifest 未声明"+
						"（该能力永远不会出现在 domain_capabilities 里）", c.pkg, op)
				}
			}
		})
	}
}

// TestUnknownDomainOperationErrorMessage 守 400 响应体的文案契约。
//
// 用 manifest 里不存在的 op 触发 default 分支：不建立任何网络连接。
func TestUnknownDomainOperationErrorMessage(t *testing.T) {
	const unknown = "op_not_declared_by_any_adapter"
	invokers := []struct {
		name string
		inv  adapter.DomainOperationInvoker
	}{
		{"starrocks", starrocks.New("")},
		{"pulsar", pulsar.New("", "")},
	}
	for _, c := range invokers {
		t.Run(c.name, func(t *testing.T) {
			_, err := c.inv.InvokeDomainOperation(nil, unknown, nil)
			if err == nil {
				t.Fatalf("未知 op 应返回 error，实际 nil")
			}
			want := "未知领域操作: " + unknown
			if err.Error() != want {
				t.Errorf("未知 op 错误文案不符（这是 POST /programs/:id/component/:op 的 400 响应体）\n got: %q\nwant: %q",
					err.Error(), want)
			}
		})
	}
}

// TestSourceScanSanity 确认 dispatchedOps 读到的确实是这两个文件里的真实分支，
// 防止路径写错后「读到空集合 ⇒ 两个集合都空 ⇒ 误判相等」这类假绿。
func TestSourceScanSanity(t *testing.T) {
	for _, pkg := range []string{"starrocks", "pulsar"} {
		path := filepath.Join(adapterSrcDir, pkg, "component.go")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("源码路径不存在: %s: %v", path, err)
		}
		if got := dispatchedOps(t, pkg); len(got) == 0 {
			t.Fatalf("%s: 解析到 0 个 case，扫描口径已失效（不允许静默通过）", pkg)
		}
		if !strings.Contains(strings.Join(dispatchedOps(t, pkg), ","), "rollback_config") {
			t.Errorf("%s: 解析结果里没有 rollback_config，扫描口径可疑", pkg)
		}
	}
}
