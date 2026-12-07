package adapter

import (
	"errors"
	"testing"
)

func validManifest(id string) *Manifest {
	return &Manifest{
		AdapterID:  id,
		Version:    "1.0.0",
		SDKVersion: "1.0",
		Type:       AdapterTypeLanguage,
		Language:   "go",
		Capabilities: []string{
			CapProgramDiscovery, CapParameterDiscovery, CapBenchmark,
		},
		SupportedLanguages: []string{"go"},
		RuntimeRequirements: RuntimeRequirements{
			SupportedOS:            []string{"linux"},
			SupportedArchitectures: []string{"amd64", "arm64"},
		},
	}
}

func TestRegistryRegisterAndGet(t *testing.T) {
	r := NewRegistry()
	m := validManifest("go-adapter")
	f := &fakeAdapter{manifest: m}
	if err := r.Register(f); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	got, err := r.Get("go-adapter")
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if got.Describe().AdapterID != "go-adapter" {
		t.Errorf("查询返回错误 adapter")
	}
	gm, err := r.GetManifest("go-adapter")
	if err != nil || gm.AdapterID != "go-adapter" {
		t.Errorf("GetManifest 失败")
	}
}

func TestRegistryRegisterDuplicateRejected(t *testing.T) {
	r := NewRegistry()
	f := &fakeAdapter{manifest: validManifest("go-adapter")}
	if err := r.Register(f); err != nil {
		t.Fatalf("首次注册失败: %v", err)
	}
	if err := r.Register(f); !errors.Is(err, ErrAdapterExists) {
		t.Errorf("重复注册应返回 ErrAdapterExists，实际: %v", err)
	}
}

func TestRegistryRegisterInvalidManifest(t *testing.T) {
	cases := []struct {
		name string
		m    *Manifest
	}{
		{"nil manifest", nil},
		{"empty adapter id", &Manifest{Version: "1.0.0", SDKVersion: "1.0", Type: AdapterTypeLanguage, Capabilities: []string{CapBenchmark}}},
		{"empty version", &Manifest{AdapterID: "x", SDKVersion: "1.0", Type: AdapterTypeLanguage, Capabilities: []string{CapBenchmark}}},
		{"bad type", &Manifest{AdapterID: "x", Version: "1.0.0", SDKVersion: "1.0", Type: AdapterType("bogus"), Capabilities: []string{CapBenchmark}}},
		{"no capabilities", &Manifest{AdapterID: "x", Version: "1.0.0", SDKVersion: "1.0", Type: AdapterTypeLanguage}},
		// G2 补齐：Manifest 完整性校验。
		{"bad capability level", &Manifest{AdapterID: "x", Version: "1.0.0", SDKVersion: "1.0", Type: AdapterTypeLanguage, Language: "go", CapabilityLevel: "BOGUS_L9", Capabilities: []string{CapBenchmark}}},
		{"language adapter missing language", &Manifest{AdapterID: "x", Version: "1.0.0", SDKVersion: "1.0", Type: AdapterTypeLanguage, Capabilities: []string{CapBenchmark}}},
		{"unknown capability", &Manifest{AdapterID: "x", Version: "1.0.0", SDKVersion: "1.0", Type: AdapterTypeLanguage, Language: "go", Capabilities: []string{"bogus_cap"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := NewRegistry()
			f := &fakeAdapter{manifest: c.m}
			if err := r.Register(f); !errors.Is(err, ErrInvalidManifest) {
				t.Errorf("应返回 ErrInvalidManifest，实际: %v", err)
			}
		})
	}
}

func TestRegistryListByLanguage(t *testing.T) {
	r := NewRegistry()
	goM := validManifest("go-adapter")
	goM.Language = "go"
	javaM := validManifest("java-adapter")
	javaM.Language = "java"
	javaM.SupportedLanguages = []string{"java"}
	_ = r.Register(&fakeAdapter{manifest: goM})
	_ = r.Register(&fakeAdapter{manifest: javaM})

	goList := r.ListByLanguage("go")
	if len(goList) != 1 || goList[0].AdapterID != "go-adapter" {
		t.Errorf("ListByLanguage(go) 应只返回 go-adapter，实际 %d 个", len(goList))
	}
}

func TestRegistryListByCapability(t *testing.T) {
	r := NewRegistry()
	m1 := validManifest("a")
	m1.Capabilities = []string{CapBenchmark}
	m2 := validManifest("b")
	m2.Capabilities = []string{CapProfiling}
	_ = r.Register(&fakeAdapter{manifest: m1})
	_ = r.Register(&fakeAdapter{manifest: m2})

	list := r.ListByCapability(CapBenchmark)
	if len(list) != 1 || list[0].AdapterID != "a" {
		t.Errorf("ListByCapability(benchmark) 应只返回 a，实际 %d 个", len(list))
	}
}

func TestRegistryValidateCompatibility(t *testing.T) {
	m := validManifest("go-adapter")

	if err := ValidateCompatibility(m, RuntimeInfo{OS: "linux", Architecture: "arm64", SDKVersion: "1.0"}); err != nil {
		t.Errorf("兼容环境应通过，实际: %v", err)
	}
	if err := ValidateCompatibility(m, RuntimeInfo{OS: "windows", Architecture: "arm64", SDKVersion: "1.0"}); err == nil {
		t.Errorf("OS 不匹配应报错")
	}
	if err := ValidateCompatibility(m, RuntimeInfo{OS: "linux", Architecture: "s390x", SDKVersion: "1.0"}); err == nil {
		t.Errorf("架构不匹配应报错")
	}
	if err := ValidateCompatibility(m, RuntimeInfo{OS: "linux", Architecture: "arm64", SDKVersion: "2.0"}); err == nil {
		t.Errorf("SDK 主版本不一致应报错")
	}
}

func TestRegistryGetNotFound(t *testing.T) {
	r := NewRegistry()
	if _, err := r.Get("nope"); !errors.Is(err, ErrAdapterNotFound) {
		t.Errorf("未注册 adapter 应返回 ErrAdapterNotFound，实际: %v", err)
	}
}

func TestRegistryListByType(t *testing.T) {
	r := NewRegistry()
	lang := validManifest("lang-a")
	lang.Type = AdapterTypeLanguage
	domain := validManifest("domain-a")
	domain.Type = AdapterTypeDomain
	_ = r.Register(&fakeAdapter{manifest: lang})
	_ = r.Register(&fakeAdapter{manifest: domain})

	got := r.ListByType(AdapterTypeDomain)
	if len(got) != 1 || got[0].AdapterID != "domain-a" {
		t.Errorf("ListByType(domain) 应只返回 domain-a，实际 %d 个", len(got))
	}
}

func TestRegistryResolveLanguage(t *testing.T) {
	r := NewRegistry()
	// validManifest 的 Language 为 "go"、Type 为 language。
	_ = r.Register(&fakeAdapter{manifest: validManifest("go-adapter")})
	javaM := validManifest("java-adapter")
	javaM.Language = "java"
	javaM.SupportedLanguages = []string{"java"}
	_ = r.Register(&fakeAdapter{manifest: javaM})

	a, m, err := r.ResolveLanguage("Go")
	if err != nil || a == nil || m == nil || m.AdapterID != "go-adapter" {
		t.Fatalf("ResolveLanguage(Go) 应返回 go-adapter，实际 err=%v m=%v", err, m)
	}
	if _, _, err := r.ResolveLanguage("Rust"); !errors.Is(err, ErrAdapterNotFound) {
		t.Errorf("未注册语言应返回 ErrAdapterNotFound，实际 %v", err)
	}
}

func TestRegistryResolveDomainByID(t *testing.T) {
	r := NewRegistry()
	domain := validManifest("test-domain-adapter")
	domain.Type = AdapterTypeDomain
	_ = r.Register(&fakeAdapter{manifest: domain})

	a, m, err := r.ResolveDomainByID("test-domain-adapter")
	if err != nil || a == nil || m == nil || m.AdapterID != "test-domain-adapter" {
		t.Fatalf("ResolveDomainByID(test-domain-adapter) 失败: err=%v m=%v", err, m)
	}

	// 语言类型调用 ResolveDomainByID 应报错。
	_ = r.Register(&fakeAdapter{manifest: validManifest("go-adapter")})
	if _, _, err := r.ResolveDomainByID("go-adapter"); err == nil {
		t.Errorf("对 language 类型调用 ResolveDomainByID 应报错")
	}
	if _, _, err := r.ResolveDomainByID("nope"); !errors.Is(err, ErrAdapterNotFound) {
		t.Errorf("未注册应返回 ErrAdapterNotFound，实际 %v", err)
	}
}

func TestRegistryStatusLifecycle(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(&fakeAdapter{manifest: validManifest("go-adapter")})

	if st, err := r.Status("go-adapter"); err != nil || st != StatusEnabled {
		t.Fatalf("默认 status 应为 enabled，实际 %s err=%v", st, err)
	}
	if err := r.SetStatus("go-adapter", StatusDisabled); err != nil {
		t.Fatalf("停用失败: %v", err)
	}
	if st, _ := r.Status("go-adapter"); st != StatusDisabled {
		t.Fatalf("status 应为 disabled，实际 %s", st)
	}

	// 底层访问仍返回停用条目（供详情展示）。
	if _, err := r.Get("go-adapter"); err != nil {
		t.Errorf("停用后 Get 仍应返回条目: %v", err)
	}
	if _, err := r.GetManifest("go-adapter"); err != nil {
		t.Errorf("停用后 GetManifest 仍应返回条目: %v", err)
	}
	if list := r.List(); len(list) != 1 {
		t.Errorf("停用后 List 仍应返回全部条目，实际 %d", len(list))
	}

	// 解析层不再命中 disabled。
	if got := r.ListByLanguage("go"); len(got) != 0 {
		t.Errorf("停用后 ListByLanguage 应为空，实际 %d", len(got))
	}

	// 重新启用恢复。
	if err := r.SetStatus("go-adapter", StatusEnabled); err != nil {
		t.Fatalf("启用失败: %v", err)
	}
	if got := r.ListByLanguage("go"); len(got) != 1 {
		t.Errorf("启用后 ListByLanguage 应命中 1 个，实际 %d", len(got))
	}
}

func TestRegistrySetStatusInvalid(t *testing.T) {
	r := NewRegistry()
	_ = r.Register(&fakeAdapter{manifest: validManifest("go-adapter")})
	if err := r.SetStatus("go-adapter", AdapterStatus("bogus")); err == nil {
		t.Errorf("非法状态应报错")
	}
}

func TestRegistrySetStatusNotFound(t *testing.T) {
	r := NewRegistry()
	if err := r.SetStatus("nope", StatusDisabled); !errors.Is(err, ErrAdapterNotFound) {
		t.Errorf("未注册应返回 ErrAdapterNotFound，实际 %v", err)
	}
}

func TestRegistryResolveExcludesDisabledDomain(t *testing.T) {
	r := NewRegistry()
	domain := validManifest("test-domain-adapter")
	domain.Type = AdapterTypeDomain
	_ = r.Register(&fakeAdapter{manifest: domain})

	if _, _, err := r.ResolveDomainByID("test-domain-adapter"); err != nil {
		t.Fatalf("停用前应命中: %v", err)
	}
	if err := r.SetStatus("test-domain-adapter", StatusDisabled); err != nil {
		t.Fatalf("停用失败: %v", err)
	}
	if _, _, err := r.ResolveDomainByID("test-domain-adapter"); !errors.Is(err, ErrAdapterNotFound) {
		t.Errorf("停用后应返回 ErrAdapterNotFound，实际 %v", err)
	}
}
