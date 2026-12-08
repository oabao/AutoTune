package controlplanewiring

// 本文件是「程序接入单元解析」的产品接线验收：内置的领域程序（含版本号的真实产品声明）
// 必须能解析出「语言 Adapter × 领域 Adapter」的正确组合（P0-3）。
//
// 为什么不能留在 internal/controlplane：断言里必须点名具体产品的 Adapter ID ——
// 而那条 ID 的存在性、以及它是否真是 domain 类型，都只有真实 Adapter 能回答（J1+J2）。

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/controlplane"
)

// newRegistryWithBuiltins 构造已注册全部内置 Adapter + 全部出厂程序声明的 Registry。
//
// 这里允许（也必须）import bootstrap：本包是产品接线验收层（见 doc.go）。
// 注意：迁出包必须用限定名 controlplane.*（不再有包内可见性）。
func newRegistryWithBuiltins(t *testing.T) *controlplane.Registry {
	t.Helper()
	return controlplane.NewRegistryWithAdapters(t.TempDir(), t.TempDir(),
		bootstrap.Builtins(), bootstrap.Programs()...)
}

func TestResolveStarrocks(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	res, err := r.Resolve("starrocks")
	if err != nil {
		t.Fatalf("Resolve(starrocks) 失败: %v", err)
	}
	if res.Language == nil || res.Language.AdapterID != "cpp-adapter" {
		t.Errorf("starrocks 语言适配器应 cpp-adapter，实际 %v", res.Language)
	}
	if res.Domain == nil || res.Domain.AdapterID != "starrocks-adapter" {
		t.Errorf("starrocks 领域适配器应 starrocks-adapter，实际 %v", res.Domain)
	}
	if res.Primary == nil || res.Primary.Describe().AdapterID != "starrocks-adapter" {
		t.Errorf("starrocks Primary 应为领域适配器")
	}
}

func TestResolvePulsar(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	res, err := r.Resolve("pulsar")
	if err != nil {
		t.Fatalf("Resolve(pulsar) 失败: %v", err)
	}
	if res.Language == nil || res.Language.AdapterID != "java-adapter" {
		t.Errorf("pulsar 语言适配器应 java-adapter，实际 %v", res.Language)
	}
	if res.Domain == nil || res.Domain.AdapterID != "pulsar-adapter" {
		t.Errorf("pulsar 领域适配器应 pulsar-adapter，实际 %v", res.Domain)
	}
	if res.Primary == nil || res.Primary.Describe().AdapterID != "pulsar-adapter" {
		t.Errorf("pulsar Primary 应为领域适配器")
	}
}

func TestResolveGoDemoNoDomain(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	res, err := r.Resolve("go-demo")
	if err != nil {
		t.Fatalf("Resolve(go-demo) 失败: %v", err)
	}
	if res.Language == nil || res.Language.AdapterID != "go-adapter" {
		t.Errorf("go-demo 语言适配器应 go-adapter，实际 %v", res.Language)
	}
	if res.Domain != nil {
		t.Errorf("go-demo 不应有领域适配器，实际 %v", res.Domain)
	}
	if res.Primary == nil || res.Primary.Describe().AdapterID != "go-adapter" {
		t.Errorf("go-demo Primary 应为 go-adapter")
	}
}

func TestResolveUnknownProgram(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	if _, err := r.Resolve("nope"); err == nil {
		t.Errorf("未知程序应报错")
	}
}

func TestAdapterDelegatesToPrimary(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	if a := r.Adapter("starrocks"); a == nil || a.Describe().AdapterID != "starrocks-adapter" {
		t.Errorf("Adapter(starrocks) 应返回领域适配器")
	}
	if a := r.Adapter("go-demo"); a == nil || a.Describe().AdapterID != "go-adapter" {
		t.Errorf("Adapter(go-demo) 应返回 go-adapter")
	}
}

func TestResolveCaches(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	a, err := r.Resolve("pulsar")
	if err != nil {
		t.Fatalf("Resolve(pulsar) 失败: %v", err)
	}
	b, err := r.Resolve("pulsar")
	if err != nil {
		t.Fatalf("Resolve(pulsar) 第二次失败: %v", err)
	}
	if a != b {
		t.Errorf("Resolve 应缓存同一 *Resolution 实例")
	}
}

// TestInvalidateResolutions 验证「停用 Adapter + 清缓存 ⇒ 程序解析失败」。
//
// 迁出后不再能访问 r.registry（未导出字段），因此显式持有构造用的 areg 变量：
// 这反而是更好的写法 —— 用例自己知道「我改的是哪个注册中心」，
// 而不是从 Registry 里反查内部字段。
func TestInvalidateResolutions(t *testing.T) {
	areg := bootstrap.Builtins()
	r := controlplane.NewRegistryWithAdapters(t.TempDir(), t.TempDir(), areg, bootstrap.Programs()...)
	if _, err := r.Resolve("starrocks"); err != nil {
		t.Fatalf("Resolve(starrocks) 失败: %v", err)
	}
	if err := areg.SetStatus("starrocks-adapter", adapter.StatusDisabled); err != nil {
		t.Fatalf("SetStatus 失败: %v", err)
	}
	r.InvalidateResolutions()
	if _, err := r.Resolve("starrocks"); err == nil {
		t.Errorf("停用并失效缓存后 Resolve(starrocks) 应报错")
	}
}
