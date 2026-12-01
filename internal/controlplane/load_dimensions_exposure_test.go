package controlplane

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestAdapterInfoExposesLoadDimensions 验证治理层 Adapter DTO 透出 load_dimensions。
//
// 回归场景：前端「新增程序」表单需要按 Adapter 动态渲染负载维度输入，
// 之前 AdapterInfo 没有该字段，导致矩阵功能对用户完全不可见。
func TestAdapterInfoExposesLoadDimensions(t *testing.T) {
	svc := newBuiltinAdapterService()

	cases := []struct {
		adapterID string
		wantDims  int
	}{
		{"go-adapter", 3},
		{"python-adapter", 2},
		{"cpp-adapter", 1},
		{"java-adapter", 1},
		{"js-adapter", 4},
		{"csharp-adapter", 3},
		{"rust-adapter", 6},
		{"php-adapter", 3},
		{"starrocks-adapter", 3},
		{"pulsar-adapter", 0},
	}
	for _, c := range cases {
		info, err := svc.Get(c.adapterID)
		if err != nil {
			t.Fatalf("获取 %s 失败: %v", c.adapterID, err)
		}
		if len(info.LoadDimensions) != c.wantDims {
			t.Fatalf("%s 的 load_dimensions 应有 %d 个维度，实际 %d", c.adapterID, c.wantDims, len(info.LoadDimensions))
		}
		for _, d := range info.LoadDimensions {
			if d.Name == "" || len(d.Values) == 0 {
				t.Fatalf("%s 的维度声明不完整: %+v", c.adapterID, d)
			}
		}
	}

	// List 与 Get 必须一致（同一数据源）。
	byID := map[string]int{}
	for _, info := range svc.List(AdapterFilter{}) {
		byID[info.AdapterID] = len(info.LoadDimensions)
	}
	for _, c := range cases {
		if got := byID[c.adapterID]; got != c.wantDims {
			t.Fatalf("List 中 %s 的维度数应为 %d，实际 %d", c.adapterID, c.wantDims, got)
		}
	}
}

// TestGetAdapterHandlerReturnsLoadDimensions 验证 HTTP 响应体真的带 load_dimensions 字段。
func TestGetAdapterHandlerReturnsLoadDimensions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/adapters/:id", GetAdapterHandler(newBuiltinAdapterService()))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/adapters/go-adapter", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("期望 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 先用「原始 JSON」确认字段名存在（前端按字段名取值，不能被 omitempty 吃掉）。
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("响应体解析失败: %v", err)
	}
	if _, ok := raw["load_dimensions"]; !ok {
		t.Fatalf("响应体缺少 load_dimensions 字段，实际字段: %v", keysOfRaw(raw))
	}

	var dims []struct {
		Name   string   `json:"name"`
		Values []string `json:"values"`
	}
	if err := json.Unmarshal(raw["load_dimensions"], &dims); err != nil {
		t.Fatalf("load_dimensions 解析失败: %v", err)
	}
	if len(dims) != 3 {
		t.Fatalf("go-adapter 应有 3 个维度，实际 %d", len(dims))
	}
	names := map[string]bool{}
	for _, d := range dims {
		names[d.Name] = true
		if len(d.Values) == 0 {
			t.Fatalf("维度 %s 缺少取值", d.Name)
		}
	}
	for _, want := range []string{"workers", "size", "buffer_size"} {
		if !names[want] {
			t.Fatalf("go-adapter 缺少维度 %s，实际 %v", want, names)
		}
	}
}

// keysOfRaw 返回 map 的键集合（测试断言辅助）。
func keysOfRaw(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestBuiltinProgramsExposeLoadDimensions 验证 6 个内置程序各自能取到对应 Adapter 的维度。
//
// 回归场景：内置程序历史上 AdapterID 为空，programDTO 回退成 <程序ID>-adapter（不存在的 ID），
// 导致 loadDimensionsOf 查不到维度 —— 矩阵功能对全部内置 demo 都是空的。
func TestBuiltinProgramsExposeLoadDimensions(t *testing.T) {
	reg, _ := newProgramTestEnv(t)

	cases := []struct {
		programID  string
		wantAdapte string
		wantDims   int
	}{
		{"go-demo", "go-adapter", 3},
		{"py-demo", "python-adapter", 2},
		{"cpp-demo", "cpp-adapter", 1},
		{"java-demo", "java-adapter", 1},
		{"starrocks", "starrocks-adapter", 3},
		{"pulsar", "pulsar-adapter", 0}, // Pulsar 不读配置，故不声明维度
	}
	for _, c := range cases {
		info, ok := reg.ProgramInfo(c.programID)
		if !ok {
			t.Fatalf("内置程序 %s 不存在", c.programID)
		}
		if info.Adapter != c.wantAdapte {
			t.Fatalf("%s 的 adapter 应为 %s，实际 %s", c.programID, c.wantAdapte, info.Adapter)
		}
		if info.AdapterID != c.wantAdapte {
			t.Fatalf("%s 的 adapter_id 应为 %s，实际 %q", c.programID, c.wantAdapte, info.AdapterID)
		}
		if !reg.AdapterExists(info.Adapter) {
			t.Fatalf("%s 的 adapter 未在 Registry 注册: %s", c.programID, info.Adapter)
		}
		if len(info.LoadDimensions) != c.wantDims {
			t.Fatalf("%s 应透出 %d 个维度，实际 %d", c.programID, c.wantDims, len(info.LoadDimensions))
		}
	}
}

// TestLoadDimensionsFallbackChain 验证维度查找的容错链（兼容历史数据）。
func TestLoadDimensionsFallbackChain(t *testing.T) {
	reg, _ := newProgramTestEnv(t)

	// 场景 1：adapter_id 缺失，但 domain_adapter 命中 —— 应取到领域 Adapter 的维度。
	legacyDomain := programDef{
		ID:            "legacy-domain",
		Name:          "历史领域程序",
		Language:      "C++",
		DomainAdapter: "starrocks-adapter",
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
