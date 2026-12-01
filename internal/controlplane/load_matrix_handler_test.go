package controlplane

import (
	"net/http"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// starrocksMatrixRequest 返回一个「只声明策略、由平台按 Adapter 维度生成用例」的请求。
func starrocksMatrixRequest(id string) ProgramRequest {
	return ProgramRequest{
		ID:          id,
		Name:        "矩阵程序",
		AdapterID:   "starrocks-adapter",
		Minimize:    []string{"cpu_used_pct"},
		ProgramType: "distributed",
		SourceType:  "docker",
		LoadMatrix: &benchmark.LoadMatrix{
			Strategy:   benchmark.StrategyCartesian,
			Evaluation: benchmark.EvalWeightedMean,
		},
	}
}

// TestProgramLoadMatrixGenerated 验证「只给策略」时平台按 Manifest 维度生成用例。
func TestProgramLoadMatrixGenerated(t *testing.T) {
	_, r := newProgramTestEnv(t)
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", starrocksMatrixRequest("mtx-gen"))
	if code != http.StatusCreated {
		t.Fatalf("创建应返回 201，实际 %d: %s", code, string(body))
	}
	p := decodeProgramDTO(t, body)
	if p.LoadMatrix == nil {
		t.Fatal("响应应回传 load_matrix")
	}
	if len(p.LoadMatrix.Cases) == 0 {
		t.Fatal("平台应按维度生成用例")
	}
	if p.LoadMatrix.Evaluation != benchmark.EvalWeightedMean {
		t.Fatalf("聚合方式应回传 weighted_mean，实际 %q", p.LoadMatrix.Evaluation)
	}
	sum := 0.0
	for _, c := range p.LoadMatrix.Cases {
		sum += c.Weight
		if len(c.Params) == 0 {
			t.Fatalf("生成的用例应带维度取值: %+v", c)
		}
	}
	if sum < 0.99 || sum > 1.01 {
		t.Fatalf("生成用例的权重和应为 1，实际 %v", sum)
	}
	if len(p.LoadDimensions) == 0 {
		t.Fatal("Program DTO 应透出 Adapter 声明的负载维度（供前端渲染表单）")
	}
}

// TestProgramLoadMatrixDimensionsFromManifest 验证维度声明直接来自 Adapter Manifest。
func TestProgramLoadMatrixDimensionsFromManifest(t *testing.T) {
	reg, _ := newProgramTestEnv(t)
	manifest := reg.AdapterManifest("starrocks-adapter")
	if manifest == nil {
		t.Fatal("starrocks-adapter 应已注册")
	}
	if len(manifest.LoadDimensions) == 0 {
		t.Fatal("starrocks-adapter 应声明 load_dimensions")
	}
	if err := adapter.ValidateDimension(manifest.LoadDimensions[0]); err != nil {
		t.Fatalf("维度声明应自洽: %v", err)
	}
	p, ok := reg.ProgramInfo("starrocks")
	if !ok {
		t.Fatal("内置程序 starrocks 应存在")
	}
	if len(p.LoadDimensions) != len(manifest.LoadDimensions) {
		t.Fatalf("Program DTO 维度数应与 Manifest 一致，实际 %d / %d", len(p.LoadDimensions), len(manifest.LoadDimensions))
	}
}

// TestProgramLoadMatrixExplicitCases 验证显式用例被原样保存（strategy 不覆盖用户输入）。
func TestProgramLoadMatrixExplicitCases(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := starrocksMatrixRequest("mtx-explicit")
	req.LoadMatrix = &benchmark.LoadMatrix{
		Strategy:   benchmark.StrategyCartesian,
		Evaluation: benchmark.EvalWorstCase,
		Cases: []benchmark.LoadCase{
			{Name: "small", Params: map[string]string{"bench_mode": "static"}, Weight: 0.5},
			{Name: "large", Params: map[string]string{"bench_mode": "compaction"}, Weight: 0.5},
		},
	}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("创建应返回 201，实际 %d: %s", code, string(body))
	}
	p := decodeProgramDTO(t, body)
	if p.LoadMatrix == nil || len(p.LoadMatrix.Cases) != 2 {
		t.Fatalf("显式用例应被原样保存: %+v", p.LoadMatrix)
	}
	if p.LoadMatrix.Cases[0].Name != "small" || p.LoadMatrix.Cases[1].Name != "large" {
		t.Fatalf("显式用例顺序应保持不变: %+v", p.LoadMatrix.Cases)
	}
	if p.LoadMatrix.Evaluation != benchmark.EvalWorstCase {
		t.Fatalf("聚合方式应保存为 worst_case，实际 %q", p.LoadMatrix.Evaluation)
	}
}

// TestProgramLoadMatrixRejectsUnknownParam 验证未声明的参数名被拒绝。
func TestProgramLoadMatrixRejectsUnknownParam(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := starrocksMatrixRequest("mtx-bad-key")
	req.LoadMatrix = &benchmark.LoadMatrix{
		Evaluation: benchmark.EvalWeightedMean,
		Cases: []benchmark.LoadCase{
			{Name: "bad", Params: map[string]string{"not_declared": "1"}, Weight: 1},
		},
	}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusBadRequest {
		t.Fatalf("未声明的参数应返回 400，实际 %d: %s", code, string(body))
	}
}

// TestProgramLoadMatrixRejectsBadWeights 验证权重和校验生效。
func TestProgramLoadMatrixRejectsBadWeights(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := starrocksMatrixRequest("mtx-bad-weight")
	req.LoadMatrix = &benchmark.LoadMatrix{
		Evaluation: benchmark.EvalWeightedMean,
		Cases: []benchmark.LoadCase{
			{Name: "a", Params: map[string]string{"bench_mode": "static"}, Weight: 0.9},
			{Name: "b", Params: map[string]string{"bench_mode": "compaction"}, Weight: 0.9},
		},
	}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusBadRequest {
		t.Fatalf("权重和不为 1 应返回 400，实际 %d: %s", code, string(body))
	}
}

// TestProgramLoadMatrixRejectsEmptyStrategy 验证「没 cases 也没策略」时给出明确提示。
func TestProgramLoadMatrixRejectsEmptyStrategy(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := starrocksMatrixRequest("mtx-empty")
	req.LoadMatrix = &benchmark.LoadMatrix{Evaluation: benchmark.EvalWeightedMean}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusBadRequest {
		t.Fatalf("缺 cases 与 strategy 应返回 400，实际 %d: %s", code, string(body))
	}
}

// TestProgramWithoutLoadMatrixCompatible 验证未配置矩阵时行为完全不变（向后兼容）。
func TestProgramWithoutLoadMatrixCompatible(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := starrocksMatrixRequest("mtx-none")
	req.LoadMatrix = nil
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("创建应返回 201，实际 %d: %s", code, string(body))
	}
	p := decodeProgramDTO(t, body)
	if p.LoadMatrix != nil {
		t.Fatalf("未配置矩阵时 load_matrix 应为 nil: %+v", p.LoadMatrix)
	}
	if p.ID != "mtx-none" || len(p.Minimize) != 1 {
		t.Fatalf("历史字段不应受影响: %+v", p)
	}
}

// TestLoadMatrixPersistenceRoundTrip 验证矩阵能经 JSONB 快照往返（落库/回载不丢字段）。
func TestLoadMatrixPersistenceRoundTrip(t *testing.T) {
	def := programDef{
		ID:          "rt",
		Name:        "往返程序",
		Language:    "C++",
		AdapterID:   "starrocks-adapter",
		Minimize:    []string{"cpu_used_pct"},
		ProgramType: "distributed",
		SourceType:  "docker",
		LoadMatrix: &benchmark.LoadMatrix{
			Strategy:   benchmark.StrategySampling,
			MaxCases:   6,
			Evaluation: benchmark.EvalWeightedMean,
			Cases: []benchmark.LoadCase{
				{Name: "a", Params: map[string]string{"bench_mode": "static"}, Weight: 0.6},
				{Name: "b", Params: map[string]string{"bench_mode": "compaction"}, Weight: 0.4},
			},
		},
	}
	rec := programRecordFromDef(def, nil, timeZeroForTest())
	if len(rec.LoadMatrix) == 0 {
		t.Fatal("矩阵应被序列化进持久化实体")
	}
	back, _ := programDefFromRecord(rec)
	if back.LoadMatrix == nil {
		t.Fatal("回载后矩阵不应丢失")
	}
	if back.LoadMatrix.Evaluation != benchmark.EvalWeightedMean {
		t.Fatalf("聚合方式丢失: %q", back.LoadMatrix.Evaluation)
	}
	if back.LoadMatrix.Strategy != benchmark.StrategySampling || back.LoadMatrix.MaxCases != 6 {
		t.Fatalf("策略/上限丢失: %+v", back.LoadMatrix)
	}
	if len(back.LoadMatrix.Cases) != 2 || back.LoadMatrix.Cases[0].Name != "a" {
		t.Fatalf("用例丢失: %+v", back.LoadMatrix.Cases)
	}
	if back.LoadMatrix.Cases[1].Params["bench_mode"] != "compaction" {
		t.Fatalf("维度取值丢失: %+v", back.LoadMatrix.Cases[1].Params)
	}
}

// TestLoadMatrixPersistenceEmpty 验证未配置矩阵时快照为空且回载为 nil（向后兼容）。
func TestLoadMatrixPersistenceEmpty(t *testing.T) {
	def := programDef{ID: "empty", Name: "无矩阵", Minimize: []string{"cpu_used_pct"}}
	rec := programRecordFromDef(def, nil, timeZeroForTest())
	if len(rec.LoadMatrix) != 0 {
		t.Fatalf("未配置矩阵时快照应为空，实际 %+v", rec.LoadMatrix)
	}
	back, _ := programDefFromRecord(rec)
	if back.LoadMatrix != nil {
		t.Fatalf("回载后应为 nil，实际 %+v", back.LoadMatrix)
	}
}

// TestLoadDimensionsOfUnknownAdapter 验证未注册 Adapter 不透出维度（前端据此隐藏表单）。
func TestLoadDimensionsOfUnknownAdapter(t *testing.T) {
	reg, _ := newProgramTestEnv(t)
	if got := loadDimensionsOf(reg.registry, "no-such-adapter"); got != nil {
		t.Fatalf("未注册 Adapter 应返回 nil，实际 %+v", got)
	}
	if got := loadDimensionsOf(nil, "starrocks-adapter"); got != nil {
		t.Fatalf("Registry 为空时应返回 nil，实际 %+v", got)
	}
}

// timeZeroForTest 返回一个固定时间，避免测试依赖当前时钟。
func timeZeroForTest() time.Time {
	return time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
}

// TestProgramLoadMatrixGoAdapter 验证语言 Adapter（go-adapter）现在也能配置负载矩阵。
//
// 回归场景：Adapter 未声明 load_dimensions 时，提交 load_matrix 会被 400 拒绝
// （参数未在维度中声明）；此用例保证 go-adapter 已声明 workers/size/buffer_size 后可通过。
func TestProgramLoadMatrixGoAdapter(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := ProgramRequest{
		ID:        "mtx-go",
		Name:      "Go 矩阵程序",
		AdapterID: "go-adapter",
		Minimize:  []string{"cpu_seconds"},
		LoadMatrix: &benchmark.LoadMatrix{
			Strategy:   benchmark.StrategyCartesian,
			Evaluation: benchmark.EvalWeightedMean,
		},
	}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("go-adapter 程序带 load_matrix 应创建成功，实际 %d: %s", code, string(body))
	}
	p := decodeProgramDTO(t, body)
	if p.LoadMatrix == nil || len(p.LoadMatrix.Cases) == 0 {
		t.Fatalf("应生成非空用例: %+v", p.LoadMatrix)
	}
	if len(p.LoadDimensions) == 0 {
		t.Fatal("go-adapter 应透出负载维度")
	}
	// 每个参数名都必须来自声明的维度。
	declared := map[string]bool{}
	for _, d := range p.LoadDimensions {
		declared[d.Name] = true
	}
	for _, c := range p.LoadMatrix.Cases {
		if len(c.Params) == 0 {
			t.Fatalf("用例应带维度取值: %+v", c)
		}
		for key := range c.Params {
			if !declared[key] {
				t.Fatalf("用例参数 %q 未在维度声明中: %+v", key, declared)
			}
		}
	}
	// workers 5 个取值 × size 3 个取值 = 15（buffer_size 为固定维度）。
	if got := len(p.LoadMatrix.Cases); got != 15 {
		t.Fatalf("穷举维度 5x3 应生成 15 个用例，实际 %d", got)
	}
}

// TestProgramLoadMatrixSamplingBalanced 验证注册 API 上的采样同样不漏取值。
func TestProgramLoadMatrixSamplingBalanced(t *testing.T) {
	_, r := newProgramTestEnv(t)
	req := ProgramRequest{
		ID:        "mtx-sampling",
		Name:      "采样矩阵程序",
		AdapterID: "go-adapter",
		Minimize:  []string{"cpu_seconds"},
		LoadMatrix: &benchmark.LoadMatrix{
			Strategy:   benchmark.StrategySampling,
			MaxCases:   6,
			Evaluation: benchmark.EvalWorstCase,
		},
	}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusCreated {
		t.Fatalf("采样矩阵应创建成功，实际 %d: %s", code, string(body))
	}
	p := decodeProgramDTO(t, body)
	if len(p.LoadMatrix.Cases) != 6 {
		t.Fatalf("应采样 6 个用例，实际 %d", len(p.LoadMatrix.Cases))
	}
	counts := map[string]int{}
	for _, c := range p.LoadMatrix.Cases {
		counts[c.Params["workers"]]++
	}
	for _, d := range p.LoadDimensions {
		if d.Name != "workers" {
			continue
		}
		for _, v := range d.Values {
			if counts[v] == 0 {
				t.Fatalf("采样未覆盖 workers=%s，分布有偏: %v", v, counts)
			}
		}
	}
}
