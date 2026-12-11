package bootstrap

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
)

// TestBuiltinsHasSixAdapters 校验内置 Adapter 集合：数量与 Instances() 一致，且每类都有关键 Adapter。
//
// 说明：数量断言不再写死数字——内置 Adapter 会随语言支持持续增加（如 C#/.NET、JavaScript），
// 写死数字会让「新增一个语言适配器」必然打破无关用例。这里改为「与 Instances() 一致 + 关键 ID 齐备」。
func TestBuiltinsHasSixAdapters(t *testing.T) {
	r := Builtins()
	manifests := r.List()
	if want := len(Instances()); len(manifests) != want {
		t.Fatalf("期望 %d 个内置 Adapter，实际 %d", want, len(manifests))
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
		"js-adapter":        adapter.AdapterTypeLanguage,
		"csharp-adapter":    adapter.AdapterTypeLanguage,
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
	if got, want := len(r.List()), len(Instances()); got != want {
		t.Errorf("重复注册后应仍为 %d 个，实际 %d", want, got)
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

// TestBuiltinsLoadDimensionsSelfConsistent 校验全部内置 Adapter 声明的负载维度自洽。
//
// 断言：每个声明了 load_dimensions 的 Adapter，其维度都能通过 adapter.ValidateDimensions
// （name 非空、values 非空、default 落在 values 内、name 不重复）。
// 该用例是「Adapter 侧声明维度」的安全网：新增/修改维度时不会悄悄写出非法声明。
func TestBuiltinsLoadDimensionsSelfConsistent(t *testing.T) {
	r := Builtins()
	withDims := 0
	for _, m := range r.List() {
		if len(m.LoadDimensions) == 0 {
			continue
		}
		withDims++
		if err := adapter.ValidateDimensions(m.LoadDimensions); err != nil {
			t.Errorf("%s 的负载维度声明不合法: %v", m.AdapterID, err)
		}
		for _, d := range m.LoadDimensions {
			if len(d.EffectiveValues()) == 0 {
				t.Errorf("%s 的维度 %s 没有有效取值", m.AdapterID, d.Name)
			}
			if d.Label == "" {
				t.Errorf("%s 的维度 %s 缺少 Label（前端需要展示名）", m.AdapterID, d.Name)
			}
			if d.Description == "" {
				t.Errorf("%s 的维度 %s 缺少 Description（前端需要说明）", m.AdapterID, d.Name)
			}
		}
	}
	// 语言 Adapter 全部声明了维度（cpp/java 至少声明 size），Pulsar 不读配置故不声明。
	if withDims < 9 {
		t.Fatalf("应有至少 9 个内置 Adapter 声明负载维度，实际 %d", withDims)
	}
}

// These are the grades of the adapter's own benchmark path. Check the raw
// required fields (an effective NONE would also match an omitted declaration).
func TestBuiltinCapabilityProfiles(t *testing.T) {
	want := map[string][10]string{
		"go-adapter":        {"SOURCE", "ONE_SHOT", "DECLARED", "NONE", "WRITABLE", "INPUT_ARGS", "OUTPUT_COMPARE", "NONE", "NONE", "WARN_AND_CONTINUE"},
		"python-adapter":    {"SOURCE", "ONE_SHOT", "DECLARED", "NONE", "WRITABLE", "INPUT_ARGS", "OUTPUT_COMPARE", "NONE", "NONE", "WARN_AND_CONTINUE"},
		"cpp-adapter":       {"SOURCE", "ONE_SHOT", "NONE", "NONE", "WRITABLE", "INPUT_ARGS", "OUTPUT_COMPARE", "NONE", "NONE", "WARN_AND_CONTINUE"},
		"java-adapter":      {"SOURCE", "ONE_SHOT", "NONE", "NONE", "WRITABLE", "INPUT_ARGS", "OUTPUT_COMPARE", "NONE", "NONE", "WARN_AND_CONTINUE"},
		"js-adapter":        {"SOURCE", "ONE_SHOT", "DECLARED", "NONE", "WRITABLE", "INPUT_ARGS", "OUTPUT_COMPARE", "NONE", "NONE", "WARN_AND_CONTINUE"},
		"csharp-adapter":    {"SOURCE", "ONE_SHOT", "DECLARED", "FILE", "WRITABLE", "INPUT_ARGS", "OUTPUT_COMPARE", "SNAPSHOT", "NONE", "WARN_AND_CONTINUE"},
		"php-adapter":       {"SOURCE", "ONE_SHOT", "DECLARED", "NONE", "WRITABLE", "INPUT_ARGS", "OUTPUT_COMPARE", "SNAPSHOT", "NONE", "WARN_AND_CONTINUE"},
		"rust-adapter":      {"SOURCE", "ONE_SHOT", "DECLARED", "FILE", "WRITABLE", "INPUT_ARGS", "OUTPUT_COMPARE", "SNAPSHOT", "NONE", "WARN_AND_CONTINUE"},
		"starrocks-adapter": {"NONE", "LONG_RUNNING", "DISCOVERABLE", "API", "NONE", "REQUEST_STREAM", "OUTPUT_COMPARE", "SNAPSHOT", "NONE", "BLOCK_ON_NOT_READY"},
		"pulsar-adapter":    {"NONE", "LONG_RUNNING", "DISCOVERABLE", "API", "NONE", "REQUEST_STREAM", "BEHAVIORAL", "SNAPSHOT", "NONE", "BLOCK_ON_NOT_READY"},
	}
	for _, a := range Instances() {
		m := a.Describe()
		if m == nil {
			t.Fatalf("%T has no manifest", a)
		}
		t.Run(m.AdapterID, func(t *testing.T) {
			p := m.CapabilityProfile
			if p == nil {
				t.Fatal("missing CapabilityProfile")
			}
			if err := p.Validate(); err != nil {
				t.Fatal(err)
			}
			if err := adapter.ValidateCapabilityProfile(m); err != nil {
				t.Fatal(err)
			}
			// The built-in SNAPSHOT grades refer to configuration snapshots.
			_, canRestoreConfig := a.(adapter.ConfigRollbacker)
			if canRestoreConfig != (p.Rollback == adapter.RollbackModeSnapshot) {
				t.Errorf("Rollback=%s, implements ConfigRollbacker=%t", p.Rollback, canRestoreConfig)
			}
			got := [10]string{
				string(p.Build), string(p.Lifecycle), string(p.Params), string(p.Config), string(p.Source),
				string(p.Workload), string(p.Correctness), string(p.Rollback), string(p.Reconciliation), string(p.EffectiveWarmupPolicy()),
			}
			if expected, exists := want[m.AdapterID]; !exists || got != expected {
				t.Errorf("%s: got %v, want %v", m.AdapterID, got, expected)
			}
		})
		delete(want, m.AdapterID)
	}
	for id := range want {
		t.Errorf("missing adapter %s", id)
	}
}
