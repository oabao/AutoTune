package controlplane

import "testing"

// 本文件只保留**必须构造 programDef** 的维度回退链用例（P1b）。
//
// 判据（p1b-design §3.1 J3）：RegisterProgram 的入参是未导出的 programDef，
// 跨包无法构造 ⇒ 无法迁出。其余用例只依赖导出 API 且断言真实内置 Adapter 的
// 维度数（J1/J2 产品事实），已迁到 tests/controlplanewiring/load_dimensions_exposure_test.go。

// TestLoadDimensionsFallbackChain 验证维度查找的容错链（兼容历史数据）。
//
// 回退链本身是 Core 语义（adapter_id → domain_adapter → <程序ID>-adapter），
// 与具体产品无关；这里用桩 ID，把「链走通」与「某个产品的维度有几个」分开验。
func TestLoadDimensionsFallbackChain(t *testing.T) {
	reg := newStubRegistry(t)

	// 场景 1：adapter_id 缺失，但 domain_adapter 命中 —— 应取到领域 Adapter 的维度。
	legacyDomain := programDef{
		ID:            "legacy-domain",
		Name:          "历史领域程序",
		Language:      "C++",
		DomainAdapter: "stub-domain-adapter",
		Minimize:      []string{"cpu_used_pct"},
		ProgramType:   "distributed",
		SourceType:    "docker",
	}
	if err := reg.RegisterProgram(legacyDomain); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if info, ok := reg.ProgramInfo("legacy-domain"); !ok {
		t.Fatal("程序不存在")
	} else if len(info.LoadDimensions) != 3 {
		t.Fatalf("应通过 domain_adapter 取到 3 个维度，实际 %d", len(info.LoadDimensions))
	}

	// 场景 2：什么都不填 —— 仅靠 <程序ID>-adapter 回退，取不到维度（返回空，不 panic）。
	legacyBare := programDef{
		ID:          "legacy-bare",
		Name:        "历史无适配器程序",
		Language:    "Go",
		Minimize:    []string{"cpu_seconds"},
		ProgramType: "service",
		SourceType:  "source",
	}
	if err := reg.RegisterProgram(legacyBare); err != nil {
		t.Fatalf("注册失败: %v", err)
	}
	if info, ok := reg.ProgramInfo("legacy-bare"); !ok {
		t.Fatal("程序不存在")
	} else if len(info.LoadDimensions) != 0 {
		t.Fatalf("无任何可用 Adapter 时应返回空维度，实际 %d", len(info.LoadDimensions))
	}
}
