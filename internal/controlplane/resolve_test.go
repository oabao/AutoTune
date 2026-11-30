package controlplane

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
)

// newRegistryWithBuiltins 构造已注册全部内置 Adapter 的 controlplane.Registry。
func newRegistryWithBuiltins(t *testing.T) *Registry {
	t.Helper()
	areg := bootstrap.Builtins()
	return NewRegistryWithAdapters(t.TempDir(), t.TempDir(), areg)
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

func TestInvalidateResolutions(t *testing.T) {
	r := newRegistryWithBuiltins(t)
	if _, err := r.Resolve("starrocks"); err != nil {
		t.Fatalf("Resolve(starrocks) 失败: %v", err)
	}
	if err := r.registry.SetStatus("starrocks-adapter", adapter.StatusDisabled); err != nil {
		t.Fatalf("SetStatus 失败: %v", err)
	}
	r.InvalidateResolutions()
	if _, err := r.Resolve("starrocks"); err == nil {
		t.Errorf("停用并失效缓存后 Resolve(starrocks) 应报错")
	}
}
