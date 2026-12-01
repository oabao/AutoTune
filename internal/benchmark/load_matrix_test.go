package benchmark

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// dimsTwoByTwo 返回两个参与穷举的维度（2x2 = 4 个组合）。
func dimsTwoByTwo() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: "concurrency", Label: "并发度", Values: []string{"1", "8"}, Default: "1", Full: true},
		{Name: "batch_size", Label: "批量大小", Values: []string{"100", "1000"}, Full: true},
	}
}

// dimsWithFixed 返回「一个穷举维度 + 一个固定维度」。
func dimsWithFixed() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: "concurrency", Values: []string{"1", "8"}, Full: true},
		{Name: "timeout_ms", Values: []string{"100", "200"}, Default: "100", Full: false},
	}
}

// dimsLarge 返回 3 个维度、每维 4 个取值（4*4*4 = 64 个组合）。
func dimsLarge() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: "dim_a", Values: []string{"1", "2", "3", "4"}, Full: true},
		{Name: "dim_b", Values: []string{"1", "2", "3", "4"}, Full: true},
		{Name: "dim_c", Values: []string{"1", "2", "3", "4"}, Full: true},
	}
}

// dimsHuge 返回 3 个维度、每维 5 个取值（125 个组合，超过默认上限 64）。
func dimsHuge() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: "dim_a", Values: []string{"1", "2", "3", "4", "5"}, Full: true},
		{Name: "dim_b", Values: []string{"1", "2", "3", "4", "5"}, Full: true},
		{Name: "dim_c", Values: []string{"1", "2", "3", "4", "5"}, Full: true},
	}
}

func almostEqual(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// fakeCaseRunner 用回调模拟用例执行，便于构造各种成功/失败/panic 场景。
type fakeCaseRunner struct {
	fn func(ctx context.Context, c LoadCase) (*CaseResult, error)
}

func (f fakeCaseRunner) RunCase(ctx context.Context, c LoadCase) (*CaseResult, error) {
	return f.fn(ctx, c)
}

// ---- GenerateCases：explicit ----

func TestGenerateCasesExplicitKeepsOrder(t *testing.T) {
	m := LoadMatrix{
		Strategy:   StrategyExplicit,
		Evaluation: EvalWeightedMean,
		Cases: []LoadCase{
			{Name: "first", Params: map[string]string{"concurrency": "1"}, Weight: 0.7},
			{Name: "second", Params: map[string]string{"concurrency": "8"}, Weight: 0.3},
		},
	}
	cases, err := GenerateCases(m, dimsTwoByTwo())
	if err != nil {
		t.Fatalf("显式策略不应报错，实际: %v", err)
	}
	if len(cases) != 2 {
		t.Fatalf("用例数应为 2，实际 %d", len(cases))
	}
	if cases[0].Name != "first" || cases[1].Name != "second" {
		t.Fatalf("用例顺序被改写: %+v", cases)
	}
	if cases[0].Weight != 0.7 || cases[1].Weight != 0.3 {
		t.Fatalf("显式权重不应被改写: %+v", cases)
	}
}

func TestGenerateCasesExplicitDeepCopy(t *testing.T) {
	origin := map[string]string{"concurrency": "1"}
	m := LoadMatrix{
		Strategy: StrategyExplicit,
		Cases:    []LoadCase{{Name: "c1", Params: origin, Weight: 1}},
	}
	cases, err := GenerateCases(m, dimsTwoByTwo())
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	cases[0].Params["concurrency"] = "999"
	if origin["concurrency"] != "1" {
		t.Fatalf("生成结果应深拷贝参数，原始参数被污染: %v", origin)
	}
}

func TestGenerateCasesExplicitEmpty(t *testing.T) {
	m := LoadMatrix{Strategy: StrategyExplicit, Evaluation: EvalWorstCase}
	if _, err := GenerateCases(m, dimsTwoByTwo()); err == nil {
		t.Fatal("显式策略缺用例时应报错")
	}
}

func TestGenerateCasesExplicitEqualizesMissingWeights(t *testing.T) {
	m := LoadMatrix{
		Strategy: StrategyExplicit,
		Cases: []LoadCase{
			{Name: "c1", Params: map[string]string{"concurrency": "1"}},
			{Name: "c2", Params: map[string]string{"concurrency": "8"}},
		},
	}
	cases, err := GenerateCases(m, dimsTwoByTwo())
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	if !almostEqual(cases[0].Weight, 0.5) || !almostEqual(cases[1].Weight, 0.5) {
		t.Fatalf("零权重应均分为 0.5，实际 %v / %v", cases[0].Weight, cases[1].Weight)
	}
}

func TestGenerateCasesExplicitNegativeWeight(t *testing.T) {
	m := LoadMatrix{
		Strategy: StrategyExplicit,
		Cases:    []LoadCase{{Name: "c1", Weight: -0.5}},
	}
	if _, err := GenerateCases(m, dimsTwoByTwo()); err == nil {
		t.Fatal("负权重应报错")
	}
}

func TestGenerateCasesExplicitFillsName(t *testing.T) {
	m := LoadMatrix{
		Strategy: StrategyExplicit,
		Cases:    []LoadCase{{Params: map[string]string{"concurrency": "8", "batch_size": "100"}, Weight: 1}},
	}
	cases, err := GenerateCases(m, dimsTwoByTwo())
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	if cases[0].Name != "batch_size=100,concurrency=8" {
		t.Fatalf("自动命名应按字典序拼接，实际 %q", cases[0].Name)
	}
}

// ---- GenerateCases：cartesian ----

func TestGenerateCasesCartesianProduct(t *testing.T) {
	m := LoadMatrix{Strategy: StrategyCartesian, Evaluation: EvalWeightedMean}
	cases, err := GenerateCases(m, dimsTwoByTwo())
	if err != nil {
		t.Fatalf("笛卡尔积失败: %v", err)
	}
	if len(cases) != 4 {
		t.Fatalf("2x2 应为 4 个用例，实际 %d", len(cases))
	}
	seen := map[string]bool{}
	for _, c := range cases {
		key := c.Params["concurrency"] + "/" + c.Params["batch_size"]
		if seen[key] {
			t.Fatalf("组合重复: %s", key)
		}
		seen[key] = true
		if c.Name == "" {
			t.Fatal("用例名不应为空")
		}
	}
	for _, want := range []string{"1/100", "1/1000", "8/100", "8/1000"} {
		if !seen[want] {
			t.Fatalf("缺少组合 %s，实际 %v", want, seen)
		}
	}
}

func TestGenerateCasesCartesianFixedDimension(t *testing.T) {
	m := LoadMatrix{Strategy: StrategyCartesian}
	cases, err := GenerateCases(m, dimsWithFixed())
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	if len(cases) != 2 {
		t.Fatalf("仅 1 个维度参与穷举，应为 2 个用例，实际 %d", len(cases))
	}
	for _, c := range cases {
		if c.Params["timeout_ms"] != "100" {
			t.Fatalf("非穷举维度应固定取 Default=100，实际 %q", c.Params["timeout_ms"])
		}
	}
}

func TestGenerateCasesCartesianWithoutDefault(t *testing.T) {
	dims := []adapter.LoadDimension{
		{Name: "concurrency", Values: []string{"1", "8"}, Full: true},
		{Name: "opt_flag", Values: []string{"on"}, Full: false},
	}
	cases, err := GenerateCases(LoadMatrix{Strategy: StrategyCartesian}, dims)
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	for _, c := range cases {
		if _, ok := c.Params["opt_flag"]; ok {
			t.Fatalf("无 Default 的非穷举维度不应出现在参数里: %+v", c.Params)
		}
	}
}

func TestGenerateCasesCartesianOverLimit(t *testing.T) {
	m := LoadMatrix{Strategy: StrategyCartesian, MaxCases: 10}
	if _, err := GenerateCases(m, dimsLarge()); err == nil {
		t.Fatal("超过 max_cases 应报错")
	}
}

func TestGenerateCasesCartesianDefaultLimit(t *testing.T) {
	// 125 个组合 > 默认上限 64。
	m := LoadMatrix{Strategy: StrategyCartesian}
	_, err := GenerateCases(m, dimsHuge())
	if err == nil {
		t.Fatal("超过默认上限应报错")
	}
	if !strings.Contains(err.Error(), "max_cases=64") {
		t.Fatalf("错误信息应提示默认上限，实际: %v", err)
	}
}

func TestGenerateCasesCartesianNoDimension(t *testing.T) {
	if _, err := GenerateCases(LoadMatrix{Strategy: StrategyCartesian}, nil); err == nil {
		t.Fatal("没有维度时笛卡尔积应报错")
	}
}

func TestGenerateCasesCartesianDeduplicatesValues(t *testing.T) {
	dims := []adapter.LoadDimension{
		{Name: "concurrency", Values: []string{"1", "1", " 8 ", ""}, Full: true},
	}
	cases, err := GenerateCases(LoadMatrix{Strategy: StrategyCartesian}, dims)
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	if len(cases) != 2 {
		t.Fatalf("空白/重复取值应被去重，应为 2 个用例，实际 %d", len(cases))
	}
}

func TestGenerateCasesCartesianWeightsEqual(t *testing.T) {
	cases, err := GenerateCases(LoadMatrix{Strategy: StrategyCartesian}, dimsTwoByTwo())
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	sum := 0.0
	for _, c := range cases {
		sum += c.Weight
		if !almostEqual(c.Weight, 0.25) {
			t.Fatalf("生成用例应均分权重，实际 %v", c.Weight)
		}
	}
	if !almostEqual(sum, 1.0) {
		t.Fatalf("权重和应为 1，实际 %v", sum)
	}
}

// ---- GenerateCases：sampling ----

func TestGenerateCasesSamplingReduces(t *testing.T) {
	m := LoadMatrix{Strategy: StrategySampling, MaxCases: 8}
	cases, err := GenerateCases(m, dimsLarge())
	if err != nil {
		t.Fatalf("采样失败: %v", err)
	}
	if len(cases) != 8 {
		t.Fatalf("应采样 8 个用例，实际 %d", len(cases))
	}
	seen := map[string]bool{}
	for _, c := range cases {
		key := c.Params["dim_a"] + "/" + c.Params["dim_b"] + "/" + c.Params["dim_c"]
		if seen[key] {
			t.Fatalf("采样结果不应重复: %s", key)
		}
		seen[key] = true
	}
}

func TestGenerateCasesSamplingKeepsAll(t *testing.T) {
	m := LoadMatrix{Strategy: StrategySampling, MaxCases: 100}
	cases, err := GenerateCases(m, dimsTwoByTwo())
	if err != nil {
		t.Fatalf("采样失败: %v", err)
	}
	if len(cases) != 4 {
		t.Fatalf("组合数小于上限时应全取，实际 %d", len(cases))
	}
}

func TestGenerateCasesSamplingWithoutMax(t *testing.T) {
	m := LoadMatrix{Strategy: StrategySampling}
	if _, err := GenerateCases(m, dimsLarge()); err == nil {
		t.Fatal("sampling 缺 max_cases 应报错")
	}
}

// ---- GenerateCases：异常输入 ----

func TestGenerateCasesUnknownStrategy(t *testing.T) {
	m := LoadMatrix{Strategy: MatrixStrategy("magic")}
	if _, err := GenerateCases(m, dimsTwoByTwo()); err == nil {
		t.Fatal("未知策略应报错")
	}
}

func TestGenerateCasesInvalidDimension(t *testing.T) {
	dims := []adapter.LoadDimension{{Name: "concurrency"}}
	if _, err := GenerateCases(LoadMatrix{Strategy: StrategyCartesian}, dims); err == nil {
		t.Fatal("维度没有取值时应报错")
	}
}

// ---- Validate ----

func TestValidateOK(t *testing.T) {
	m := LoadMatrix{
		Evaluation: EvalWeightedMean,
		Cases: []LoadCase{
			{Name: "c1", Params: map[string]string{"concurrency": "1"}, Weight: 0.6},
			{Name: "c2", Params: map[string]string{"batch_size": "100"}, Weight: 0.4},
		},
	}
	if err := m.Validate(dimsTwoByTwo()); err != nil {
		t.Fatalf("合法矩阵不应报错: %v", err)
	}
}

func TestValidateWeightSum(t *testing.T) {
	m := LoadMatrix{
		Evaluation: EvalWeightedMean,
		Cases: []LoadCase{
			{Name: "c1", Weight: 0.5},
			{Name: "c2", Weight: 0.2},
		},
	}
	if err := m.Validate(dimsTwoByTwo()); err == nil {
		t.Fatal("权重和为 0.7 应报错")
	}
}

func TestValidateWeightTolerance(t *testing.T) {
	m := LoadMatrix{
		Evaluation: EvalWorstCase,
		Cases: []LoadCase{
			{Name: "c1", Weight: 0.505},
			{Name: "c2", Weight: 0.5},
		},
	}
	if err := m.Validate(dimsTwoByTwo()); err != nil {
		t.Fatalf("0.005 偏差应落在 0.01 容差内: %v", err)
	}
}

func TestValidateUnknownParamKey(t *testing.T) {
	m := LoadMatrix{
		Evaluation: EvalWeightedMean,
		Cases:      []LoadCase{{Name: "c1", Params: map[string]string{"unknown_dim": "1"}, Weight: 1}},
	}
	if err := m.Validate(dimsTwoByTwo()); err == nil {
		t.Fatal("未声明的参数 key 应报错")
	}
}

func TestValidateEmptyCases(t *testing.T) {
	m := LoadMatrix{Evaluation: EvalWeightedMean}
	if err := m.Validate(dimsTwoByTwo()); err == nil {
		t.Fatal("空用例应报错")
	}
}

func TestValidateNegativeWeight(t *testing.T) {
	m := LoadMatrix{
		Evaluation: EvalWeightedMean,
		Cases: []LoadCase{
			{Name: "c1", Weight: -0.2},
			{Name: "c2", Weight: 1.2},
		},
	}
	if err := m.Validate(dimsTwoByTwo()); err == nil {
		t.Fatal("负权重应报错")
	}
}

func TestValidateUnknownEvaluation(t *testing.T) {
	m := LoadMatrix{
		Evaluation: EvalMethod("median"),
		Cases:      []LoadCase{{Name: "c1", Weight: 1}},
	}
	if err := m.Validate(dimsTwoByTwo()); err == nil {
		t.Fatal("未知聚合方式应报错")
	}
}

func TestValidateDuplicateDimensionName(t *testing.T) {
	dims := []adapter.LoadDimension{
		{Name: "concurrency", Values: []string{"1"}},
		{Name: "concurrency", Values: []string{"8"}},
	}
	m := LoadMatrix{Evaluation: EvalWeightedMean, Cases: []LoadCase{{Name: "c1", Weight: 1}}}
	if err := m.Validate(dims); err == nil {
		t.Fatal("维度名重复应报错")
	}
}

// ---- RunMatrix：聚合 ----

// matrixTwoCases 返回一个两用例矩阵（权重 0.75 / 0.25）。
func matrixTwoCases(evaluation EvalMethod) LoadMatrix {
	return LoadMatrix{
		Evaluation: evaluation,
		Cases: []LoadCase{
			{Name: "fast", Params: map[string]string{"concurrency": "1"}, Weight: 0.75},
			{Name: "slow", Params: map[string]string{"concurrency": "8"}, Weight: 0.25},
		},
	}
}

func TestRunMatrixWeightedMeanDirections(t *testing.T) {
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		res := NewCaseResult(c)
		if c.Name == "fast" {
			res.Metrics = map[string]float64{"metric_low_better": 10, "metric_high_better": 1000}
		} else {
			res.Metrics = map[string]float64{"metric_low_better": 50, "metric_high_better": 200}
		}
		return res, nil
	}}
	lower := map[string]bool{"metric_low_better": true} // 仅该指标越低越好

	out, err := RunMatrix(context.Background(), matrixTwoCases(EvalWeightedMean), runner, lower)
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	// 越低越好的指标：0.75*10 + 0.25*50 = 20
	if !almostEqual(out.Aggregate["metric_low_better"], 20) {
		t.Fatalf("越低越好指标的加权平均应为 20，实际 %v", out.Aggregate["metric_low_better"])
	}
	// 越高越好的指标：0.75*1000 + 0.25*200 = 800
	if !almostEqual(out.Aggregate["metric_high_better"], 800) {
		t.Fatalf("越高越好指标的加权平均应为 800，实际 %v", out.Aggregate["metric_high_better"])
	}
	if out.Failed != 0 || out.Incomplete {
		t.Fatalf("全部成功时不应标记失败: failed=%d incomplete=%v", out.Failed, out.Incomplete)
	}
}

func TestRunMatrixWeightedMeanAsymmetricWeights(t *testing.T) {
	// 用「权重不同 + 方向不同」反向验证：若方向处理写反，聚合值会明显偏移。
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		res := NewCaseResult(c)
		if c.Name == "fast" {
			res.Metrics = map[string]float64{"metric_low_better": 10}
		} else {
			res.Metrics = map[string]float64{"metric_low_better": 100}
		}
		return res, nil
	}}
	out, err := RunMatrix(context.Background(), matrixTwoCases(EvalWeightedMean), runner, map[string]bool{"metric_low_better": true})
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	// 0.75*10 + 0.25*100 = 32.5（若把方向取反，会得到 -32.5）
	if !almostEqual(out.Aggregate["metric_low_better"], 32.5) {
		t.Fatalf("越低越好指标的加权平均应为 32.5，实际 %v", out.Aggregate["metric_low_better"])
	}
}

func TestRunMatrixWorstCaseDirections(t *testing.T) {
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		res := NewCaseResult(c)
		if c.Name == "fast" {
			res.Metrics = map[string]float64{"metric_low_better": 10, "metric_high_better": 1000}
		} else {
			res.Metrics = map[string]float64{"metric_low_better": 50, "metric_high_better": 200}
		}
		return res, nil
	}}
	out, err := RunMatrix(context.Background(), matrixTwoCases(EvalWorstCase), runner, map[string]bool{"metric_low_better": true})
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if !almostEqual(out.Aggregate["metric_low_better"], 50) {
		t.Fatalf("越低越好指标的最差取值应取最大值 50，实际 %v", out.Aggregate["metric_low_better"])
	}
	if !almostEqual(out.Aggregate["metric_high_better"], 200) {
		t.Fatalf("越高越好指标的最差取值应取最小值 200，实际 %v", out.Aggregate["metric_high_better"])
	}
}

func TestRunMatrixPartialFailure(t *testing.T) {
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		if c.Name == "slow" {
			return nil, errors.New("采集超时")
		}
		res := NewCaseResult(c)
		res.Metrics = map[string]float64{"metric_low_better": 10}
		return res, nil
	}}
	out, err := RunMatrix(context.Background(), matrixTwoCases(EvalWeightedMean), runner, map[string]bool{"metric_low_better": true})
	if err != nil {
		t.Fatalf("部分失败不应返回错误: %v", err)
	}
	if out.Failed != 1 {
		t.Fatalf("失败用例数应为 1，实际 %d", out.Failed)
	}
	if !out.Incomplete {
		t.Fatal("有失败用例时应标记 Incomplete")
	}
	if len(out.Cases) != 2 {
		t.Fatalf("结果应保留全部用例（含失败），实际 %d", len(out.Cases))
	}
	// 只剩一个成功用例，聚合权重会重新归一化到 1。
	if !almostEqual(out.Aggregate["metric_low_better"], 10) {
		t.Fatalf("聚合应只统计成功用例，实际 %v", out.Aggregate["metric_low_better"])
	}
}

func TestRunMatrixAllFailed(t *testing.T) {
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		return nil, errors.New("执行器不可用")
	}}
	out, err := RunMatrix(context.Background(), matrixTwoCases(EvalWeightedMean), runner, nil)
	if err == nil {
		t.Fatal("全部用例失败时应返回错误")
	}
	if out != nil {
		t.Fatalf("全部失败时不应返回结果，实际 %+v", out)
	}
}

func TestRunMatrixPanicRecovered(t *testing.T) {
	calls := 0
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		calls++
		if c.Name == "fast" {
			panic("模拟执行器崩溃")
		}
		res := NewCaseResult(c)
		res.Metrics = map[string]float64{"metric_low_better": 10}
		return res, nil
	}}
	out, err := RunMatrix(context.Background(), matrixTwoCases(EvalWeightedMean), runner, nil)
	if err != nil {
		t.Fatalf("单用例 panic 不应中断矩阵: %v", err)
	}
	if calls != 2 {
		t.Fatalf("panic 后仍应继续执行后续用例，实际执行 %d 次", calls)
	}
	if out.Failed != 1 {
		t.Fatalf("panic 用例应计入失败，实际 %d", out.Failed)
	}
	if !strings.Contains(out.Cases[0].Error, "panic") {
		t.Fatalf("panic 应记录为错误信息，实际 %q", out.Cases[0].Error)
	}
}

func TestRunMatrixNilRunner(t *testing.T) {
	if _, err := RunMatrix(context.Background(), matrixTwoCases(EvalWeightedMean), nil, nil); err == nil {
		t.Fatal("CaseRunner 为空应报错")
	}
}

func TestRunMatrixEmptyCases(t *testing.T) {
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		return NewCaseResult(c), nil
	}}
	if _, err := RunMatrix(context.Background(), LoadMatrix{Evaluation: EvalWeightedMean}, runner, nil); err == nil {
		t.Fatal("空用例应报错")
	}
}

func TestRunMatrixCorrectnessFailed(t *testing.T) {
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		res := NewCaseResult(c)
		res.Metrics = map[string]float64{"metric_low_better": 10}
		if c.Name == "slow" {
			res.Correctness = CorrectnessResult{Passed: false, FailedRecords: 3}
		}
		return res, nil
	}}
	out, err := RunMatrix(context.Background(), matrixTwoCases(EvalWeightedMean), runner, map[string]bool{"metric_low_better": true})
	if err != nil {
		t.Fatalf("正确性失败不应返回错误: %v", err)
	}
	if out.Failed != 1 || !out.Incomplete {
		t.Fatalf("正确性失败应计入失败并标记不完整: failed=%d incomplete=%v", out.Failed, out.Incomplete)
	}
	// 失败用例的指标不参与聚合。
	if !almostEqual(out.Aggregate["metric_low_better"], 10) {
		t.Fatalf("聚合应排除正确性失败的用例，实际 %v", out.Aggregate["metric_low_better"])
	}
}

func TestRunMatrixMissingWeightsFallback(t *testing.T) {
	m := LoadMatrix{
		Evaluation: EvalWeightedMean,
		Cases: []LoadCase{
			{Name: "fast", Params: map[string]string{"concurrency": "1"}},
			{Name: "slow", Params: map[string]string{"concurrency": "8"}},
		},
	}
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		res := NewCaseResult(c)
		if c.Name == "fast" {
			res.Metrics = map[string]float64{"metric_low_better": 10}
		} else {
			res.Metrics = map[string]float64{"metric_low_better": 30}
		}
		return res, nil
	}}
	out, err := RunMatrix(context.Background(), m, runner, map[string]bool{"metric_low_better": true})
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if !almostEqual(out.Aggregate["metric_low_better"], 20) {
		t.Fatalf("缺省权重应退化为等权平均 20，实际 %v", out.Aggregate["metric_low_better"])
	}
}

func TestRunMatrixUnknownEvaluation(t *testing.T) {
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		return NewCaseResult(c), nil
	}}
	if _, err := RunMatrix(context.Background(), matrixTwoCases(EvalMethod("mode")), runner, nil); err == nil {
		t.Fatal("未知聚合方式应报错")
	}
}

func TestRunMatrixCaseEchoAndDuration(t *testing.T) {
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		return &CaseResult{Metrics: map[string]float64{"metric_low_better": 5}, Correctness: CorrectnessResult{Passed: true}}, nil
	}}
	out, err := RunMatrix(context.Background(), matrixTwoCases(EvalWorstCase), runner, nil)
	if err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if out.Cases[0].Case.Name != "fast" || out.Cases[1].Case.Name != "slow" {
		t.Fatalf("结果应回填用例信息: %+v", out.Cases)
	}
	for i, c := range out.Cases {
		if c.DurationMillis < 0 {
			t.Fatalf("第 %d 个用例耗时应非负，实际 %d", i+1, c.DurationMillis)
		}
		if c.Metrics == nil {
			t.Fatalf("第 %d 个用例指标不应为 nil", i+1)
		}
	}
	if out.Evaluation != EvalWorstCase {
		t.Fatalf("聚合方式应回填为 worst_case，实际 %q", out.Evaluation)
	}
}

func TestRunMatrixKeepsMatrixOrder(t *testing.T) {
	// 用例执行顺序应与矩阵声明顺序一致（保证结果可复现）。
	var order []string
	runner := fakeCaseRunner{fn: func(ctx context.Context, c LoadCase) (*CaseResult, error) {
		order = append(order, c.Name)
		return NewCaseResult(c), nil
	}}
	if _, err := RunMatrix(context.Background(), matrixTwoCases(EvalWeightedMean), runner, nil); err != nil {
		t.Fatalf("执行失败: %v", err)
	}
	if len(order) != 2 || order[0] != "fast" || order[1] != "slow" {
		t.Fatalf("执行顺序应与声明一致，实际 %v", order)
	}
}

func TestNewCaseResultDefaults(t *testing.T) {
	c := LoadCase{Name: "c1", Params: map[string]string{"concurrency": "1"}}
	res := NewCaseResult(c)
	if !res.Correctness.Passed {
		t.Fatal("NewCaseResult 默认应正确性通过")
	}
	if res.Metrics == nil {
		t.Fatal("NewCaseResult 应初始化指标映射")
	}
	res.Case.Params["concurrency"] = "8"
	if c.Params["concurrency"] != "1" {
		t.Fatal("NewCaseResult 应深拷贝用例参数")
	}
}

// TestGenerateCasesThenValidate 验证「生成 → 校验」闭环（生成结果必须能通过校验）。
func TestGenerateCasesThenValidate(t *testing.T) {
	// cartesian 需要上限 >= 64（全组合），sampling 取 20 个采样点。
	plans := []struct {
		strategy MatrixStrategy
		maxCases int
	}{
		{StrategyCartesian, 64},
		{StrategySampling, 20},
	}
	for _, plan := range plans {
		strategy := plan.strategy
		m := LoadMatrix{Strategy: strategy, MaxCases: plan.maxCases, Evaluation: EvalWeightedMean}
		cases, err := GenerateCases(m, dimsLarge())
		if err != nil {
			t.Fatalf("策略 %s 生成失败: %v", strategy, err)
		}
		m.Cases = cases
		if err := m.Validate(dimsLarge()); err != nil {
			t.Fatalf("策略 %s 生成结果未通过校验: %v", strategy, err)
		}
	}
}

// dimsTwoThreeTwo 返回 2×3×2 = 12 个组合的维度声明（模拟真实 Adapter 的三维声明）。
func dimsTwoThreeTwo() []adapter.LoadDimension {
	return []adapter.LoadDimension{
		{Name: "mode_a", Values: []string{"static", "compact"}, Default: "static", Full: true},
		{Name: "batches", Values: []string{"10", "20", "40"}, Default: "20", Full: true},
		{Name: "chunk", Values: []string{"2000", "5000"}, Default: "5000", Full: true},
	}
}

// TestGenerateCasesSamplingCoversEveryValue 验证分层采样不漏取值（分布无偏）。
//
// 这是回归测试：旧的「等距取点」实现下，2×3×2 取 6 个会系统性漏掉最后一维的
// 后半段取值（chunk=5000 一次都取不到），因为全组合按维度顺序展开时最后一维变化最快。
func TestGenerateCasesSamplingCoversEveryValue(t *testing.T) {
	dims := dimsTwoThreeTwo()
	m := LoadMatrix{Strategy: StrategySampling, MaxCases: 6, Evaluation: EvalWeightedMean}
	cases, err := GenerateCases(m, dims)
	if err != nil {
		t.Fatalf("采样失败: %v", err)
	}
	if len(cases) != 6 {
		t.Fatalf("应采样 6 个用例，实际 %d", len(cases))
	}

	// 每个维度的每个取值都至少出现一次。
	for _, d := range dims {
		counts := map[string]int{}
		for _, c := range cases {
			counts[c.Params[d.Name]]++
		}
		for _, v := range d.EffectiveValues() {
			if counts[v] == 0 {
				t.Fatalf("维度 %s 的取值 %q 未被采样覆盖（分布有偏）: %v", d.Name, v, counts)
			}
		}
	}

	// 反向偏斜保护：任一取值出现次数不应显著超过「名额 / 取值数」（允许 +1 的整数余量），
	// 否则说明采样把名额集中到了少数取值上（与「漏取值」相反的另一种偏斜）。
	for _, d := range dims {
		counts := map[string]int{}
		for _, c := range cases {
			counts[c.Params[d.Name]]++
		}
		limit := len(cases)/len(d.EffectiveValues()) + 1
		for _, v := range d.EffectiveValues() {
			if counts[v] > limit {
				t.Fatalf("维度 %s 的取值 %q 被过度采样（上限 %d）: %v", d.Name, v, limit, counts)
			}
		}
	}

	// 不允许重复用例。
	seen := map[string]bool{}
	for _, c := range cases {
		key := c.Params["mode_a"] + "/" + c.Params["batches"] + "/" + c.Params["chunk"]
		if seen[key] {
			t.Fatalf("采样结果出现重复用例: %s", key)
		}
		seen[key] = true
	}

	// 采样后权重应重新均分到 1。
	sum := 0.0
	for _, c := range cases {
		sum += c.Weight
	}
	if !almostEqual(sum, 1) {
		t.Fatalf("采样后权重和应为 1，实际 %v", sum)
	}
}

// TestGenerateCasesSamplingDeterministic 验证分层采样可复现（同一输入两次结果完全一致）。
func TestGenerateCasesSamplingDeterministic(t *testing.T) {
	dims := dimsTwoThreeTwo()
	m := LoadMatrix{Strategy: StrategySampling, MaxCases: 5}
	first, err := GenerateCases(m, dims)
	if err != nil {
		t.Fatalf("第一次采样失败: %v", err)
	}
	second, err := GenerateCases(m, dims)
	if err != nil {
		t.Fatalf("第二次采样失败: %v", err)
	}
	if len(first) != len(second) {
		t.Fatalf("两次采样用例数不一致: %d / %d", len(first), len(second))
	}
	for i := range first {
		if first[i].Name != second[i].Name {
			t.Fatalf("第 %d 个用例不一致（采样不可复现）: %q / %q", i+1, first[i].Name, second[i].Name)
		}
		for key, val := range first[i].Params {
			if second[i].Params[key] != val {
				t.Fatalf("第 %d 个用例参数 %s 不一致: %q / %q", i+1, key, val, second[i].Params[key])
			}
		}
	}
}

// TestGenerateCasesSamplingTightBudget 验证名额不足以覆盖全部取值时不报错（尽力而为）。
func TestGenerateCasesSamplingTightBudget(t *testing.T) {
	dims := dimsTwoThreeTwo()
	m := LoadMatrix{Strategy: StrategySampling, MaxCases: 2}
	cases, err := GenerateCases(m, dims)
	if err != nil {
		t.Fatalf("名额很小时也应能采样: %v", err)
	}
	if len(cases) != 2 {
		t.Fatalf("应采样 2 个用例，实际 %d", len(cases))
	}
}
