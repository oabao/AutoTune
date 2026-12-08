package controlplane

import "testing"

// 本文件只保留**产品无关**的领域能力断言（P1b）。
//
// 产品侧的能力清单断言（具体 op 名 / Label / Description 与跨产品负例）已迁到
// tests/controlplanewiring/component_test.go —— 它们验的是「某个真实领域 Adapter
// 声明了哪 6/8 项能力」，属于产品事实，Core 不得引用具体 Adapter（positioning §10.1）。
//
// ★ P1a §5.7.2(a) 曾把「本文件零改动」当作 supportsDomainOp 行为等价的 canary。
// P1b 之后该 canary 不再原地存在，替代物是：
//   - 迁出侧：tests/controlplanewiring 用 DomainCapabilities 断言同一组 6/8 项与跨产品负例；
//   - 留侧：下面的 TestSupportsDomainOpRejectsUndeclaredOp（中性桩）钉住
//     「实现了 DomainOperationInvoker ≠ 支持所有 op」。

// TestDomainCapabilitiesDemoNil 断言纯语言程序没有任何领域能力。
func TestDomainCapabilitiesDemoNil(t *testing.T) {
	r := newStubRegistry(t)
	for _, id := range []string{"go-demo", "py-demo", "cpp-demo", "java-demo"} {
		if caps := r.DomainCapabilities(id); caps != nil {
			t.Errorf("%s 应无领域能力，实际 %v", id, caps)
		}
	}
}

// TestSupportsDomainOpRejectsUndeclaredOp 用**中性**领域 Adapter 钉住 P1a 的核心不变量：
// 「实现了 DomainOperationInvoker ≠ 支持所有 op」，支持集合只能由 Adapter 自己的
// Manifest.DomainOperations 回答（决策 D4）。产品侧的同型断言见 tests/controlplanewiring。
//
// 原用例调的是未导出的 r.supportsDomainOp；迁出侧无法访问它，因此这里改写为等价导出面
// （DomainCapabilities）并在留侧用包内可见的 supportsDomainOp 同时钉住断言：
// 只看 bool 的写法漏掉「清单里根本没有这一项」的可能，两处合起来才完整。
func TestSupportsDomainOpRejectsUndeclaredOp(t *testing.T) {
	r := newStubRegistry(t)

	res, err := r.Resolve("stub-domain-program")
	if err != nil {
		t.Fatalf("Resolve(stub-domain-program) 失败: %v", err)
	}
	if res.DomainAdapter == nil {
		t.Fatal("桩领域程序应解析出领域 Adapter")
	}

	// ① 声明的 op 必须为 true。
	if !r.supportsDomainOp(res.DomainAdapter, stubDomainOperationName) {
		t.Errorf("桩领域 Adapter 应支持自己声明的 %q", stubDomainOperationName)
	}
	// ② 未声明的 op 必须为 false（跨 Adapter 的 op 名问到本 Adapter 上是最常见的误用）。
	if r.supportsDomainOp(res.DomainAdapter, "collect_backlog_metrics") {
		t.Errorf("桩领域 Adapter 不应支持未声明的 op")
	}

	// ③ 清单面：未声明的 op 根本不出现在能力清单里（比只看 bool 更强）。
	names := map[string]bool{}
	for _, c := range r.DomainCapabilities("stub-domain-program") {
		names[c.Name] = true
	}
	if !names[stubDomainOperationName] {
		t.Errorf("能力清单应包含声明的 %q，实际 %v", stubDomainOperationName, names)
	}
	if names["collect_backlog_metrics"] {
		t.Errorf("能力清单不应包含未声明的 op，实际 %v", names)
	}
}
