package controlplanewiring

// 本文件是负载矩阵「按 Adapter 维度生成用例」的产品接线验收（原 load_matrix_handler_test.go
// 的迁出半边）。
//
// 迁出理由（J1）：`starrocksMatrixRequest` 的维度取值（bench_mode=static/compaction）、
// 维度个数与用例数量都由真实领域 Adapter 的 Manifest 决定 —— 桩无法复现，
// 复现了也只是「验证我自己写的常量」。
//
// 留侧（internal/controlplane/load_matrix_handler_test.go）保留必须访问未导出符号的
// 持久化往返与 loadDimensionsOf 用例（J3）。

import (
	"net/http"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/controlplane"
)

// starrocksMatrixRequest 返回一个「只声明策略、由平台按 Adapter 维度生成用例」的请求。
func starrocksMatrixRequest(id string) controlplane.ProgramRequest {
	return controlplane.ProgramRequest{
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
	_, r := newWiringEnv(t)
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
	reg, _ := newWiringEnv(t)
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
	_, r := newWiringEnv(t)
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
	_, r := newWiringEnv(t)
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
	_, r := newWiringEnv(t)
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
	_, r := newWiringEnv(t)
	req := starrocksMatrixRequest("mtx-empty")
	req.LoadMatrix = &benchmark.LoadMatrix{Evaluation: benchmark.EvalWeightedMean}
	code, body := doProgramJSON(t, r, http.MethodPost, "/programs", req)
	if code != http.StatusBadRequest {
		t.Fatalf("缺 cases 与 strategy 应返回 400，实际 %d: %s", code, string(body))
	}
}

// TestProgramWithoutLoadMatrixCompatible 验证未配置矩阵时行为完全不变（向后兼容）。
func TestProgramWithoutLoadMatrixCompatible(t *testing.T) {
	_, r := newWiringEnv(t)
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
