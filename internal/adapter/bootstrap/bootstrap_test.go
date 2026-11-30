package bootstrap

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
)

func TestBuiltinsHasSixAdapters(t *testing.T) {
	r := Builtins()
	manifests := r.List()
	if len(manifests) != 6 {
		t.Fatalf("期望 6 个内置 Adapter，实际 %d", len(manifests))
	}

	types := map[string]adapter.AdapterType{}
	for _, m := range manifests {
		types[m.AdapterID] = m.Type
	}
	expect := map[string]adapter.AdapterType{
		"go-adapter":        adapter.AdapterTypeLanguage,
		"python-adapter":    adapter.AdapterTypeLanguage,
		"cpp-adapter":       adapter.AdapterTypeLanguage,
		"java-adapter":      adapter.AdapterTypeLanguage,
		"starrocks-adapter": adapter.AdapterTypeDomain,
		"pulsar-adapter":    adapter.AdapterTypeDomain,
	}
	for id, typ := range expect {
		got, ok := types[id]
		if !ok {
			t.Errorf("缺少内置 Adapter %s", id)
			continue
		}
		if got != typ {
			t.Errorf("%s 类型期望 %s，实际 %s", id, typ, got)
		}
	}
}

func TestBuiltinsDomainOperationsDeclared(t *testing.T) {
	r := Builtins()

	sr, err := r.GetManifest("starrocks-adapter")
	if err != nil {
		t.Fatalf("starrocks manifest 缺失: %v", err)
	}
	if len(sr.DomainOperations) != 6 {
		t.Errorf("starrocks DomainOperations 期望 6 项，实际 %d", len(sr.DomainOperations))
	}

	pl, err := r.GetManifest("pulsar-adapter")
	if err != nil {
		t.Fatalf("pulsar manifest 缺失: %v", err)
	}
	if len(pl.DomainOperations) != 8 {
		t.Errorf("pulsar DomainOperations 期望 8 项，实际 %d", len(pl.DomainOperations))
	}
}

func TestRegisterAllIdempotent(t *testing.T) {
	r := adapter.NewRegistry()
	RegisterAll(r)
	RegisterAll(r) // 重复注册应被幂等忽略，不 panic、不改变数量
	if got := len(r.List()); got != 6 {
		t.Errorf("重复注册后应仍为 6 个，实际 %d", got)
	}
}

func TestDuplicateRegisterReturnsErrAdapterExists(t *testing.T) {
	r := adapter.NewRegistry()
	instances := Instances()
	if len(instances) < 1 {
		t.Fatal("Instances 不应为空")
	}
	if err := r.Register(instances[0]); err != nil {
		t.Fatalf("首次注册失败: %v", err)
	}
	if err := r.Register(instances[0]); !errors.Is(err, adapter.ErrAdapterExists) {
		t.Errorf("重复注册应返回 ErrAdapterExists，实际: %v", err)
	}
}
