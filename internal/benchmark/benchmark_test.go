package benchmark

import (
	"math"
	"testing"

	"rsi-platform/internal/adapter"
)

// fakeAdapter 实现 adapter.Adapter，返回可控指标（用于多轮聚合测试）。
type fakeAdapter struct {
	correctnessPass bool
	metricValues    []map[string]adapter.MetricValue
	round           int
}

func (f *fakeAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{AdapterID: "fake"}
}
func (f *fakeAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	if f.round < len(f.metricValues) {
		m := f.metricValues[f.round]
		f.round++
		return &adapter.Result{Status: adapter.StatusSuccess, Metrics: m}, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess, Metrics: map[string]adapter.MetricValue{
		"throughput": {Value: 100, Unit: "ops_per_sec"},
	}}, nil
}
func (f *fakeAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	return f.CollectMetrics(ctx)
}
func (f *fakeAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	if f.correctnessPass {
		return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
	}
	return &adapter.Result{Status: adapter.StatusFailed, Error: "correctness failed"}, nil
}

func TestComputeStats(t *testing.T) {
	cases := []struct {
		values []float64
		mean   float64
		median float64
	}{
		{[]float64{1, 2, 3, 4, 5}, 3, 3},
		{[]float64{1, 2, 3, 4}, 2.5, 2.5},
		{[]float64{100, 200, 300}, 200, 200},
	}
	for _, c := range cases {
		s := computeStats(c.values)
		if math.Abs(s.Mean-c.mean) > 1e-9 {
			t.Errorf("mean 错误: got %v want %v", s.Mean, c.mean)
		}
		if math.Abs(s.Median-c.median) > 1e-9 {
			t.Errorf("median 错误: got %v want %v", s.Median, c.median)
		}
		if s.StdDev < 0 {
			t.Errorf("stddev 不应为负")
		}
	}
}

func TestComputeStatsStdDev(t *testing.T) {
	s := computeStats([]float64{1, 2, 3, 4, 5})
	// 总体标准差 sqrt(2) ≈ 1.41421。
	if math.Abs(s.StdDev-math.Sqrt(2)) > 1e-6 {
		t.Errorf("stddev 错误: got %v want %v", s.StdDev, math.Sqrt(2))
	}
}

func TestRunBenchmarkAggregatesRounds(t *testing.T) {
	f := &fakeAdapter{
		correctnessPass: true,
		metricValues: []map[string]adapter.MetricValue{
			{"throughput": {Value: 100, Unit: "ops_per_sec"}},
			{"throughput": {Value: 200, Unit: "ops_per_sec"}},
			{"throughput": {Value: 300, Unit: "ops_per_sec"}},
		},
	}
	e := NewEngineWithRounds(3)
	res, err := e.RunBenchmark(f, &adapter.Context{}, Workload{ID: "wl-1"}, RunSpec{ExperimentID: "exp-1", CandidateID: "cand-1"})
	if err != nil {
		t.Fatalf("benchmark 失败: %v", err)
	}
	if res.Rounds != 3 {
		t.Errorf("应执行 3 轮，实际 %d", res.Rounds)
	}
	th := res.Metrics["throughput"]
	if th == nil {
		t.Fatalf("缺少 throughput 统计")
	}
	if math.Abs(th.Mean-200) > 1e-9 {
		t.Errorf("mean 应为 200，实际 %v", th.Mean)
	}
	if res.Correctness.Passed != true {
		t.Errorf("正确性应通过")
	}
	if res.ExperimentID != "exp-1" || res.CandidateID != "cand-1" {
		t.Errorf("关联 ID 错误: %+v", res)
	}
}

func TestRunBenchmarkCorrectnessFailed(t *testing.T) {
	f := &fakeAdapter{correctnessPass: false}
	e := NewEngineWithRounds(3)
	res, err := e.RunBenchmark(f, &adapter.Context{}, Workload{ID: "wl-1"}, RunSpec{ExperimentID: "exp-1", CandidateID: "cand-1"})
	if err != nil {
		t.Fatalf("正确性失败不应返回 error，实际: %v", err)
	}
	if res.Correctness.Passed {
		t.Errorf("正确性失败应记录 passed=false")
	}
	if res.Status != StatusCorrectnessFailed {
		t.Errorf("状态应为 CORRECTNESS_FAILED，实际 %s", res.Status)
	}
}

func TestRunBenchmarkWarmup(t *testing.T) {
	// 首轮是冷启动值（1000），预热应丢弃它；正式 3 轮用 100/110/120。
	f := &fakeAdapter{
		correctnessPass: true,
		metricValues: []map[string]adapter.MetricValue{
			{"throughput": {Value: 1000, Unit: "ops_per_sec"}},
			{"throughput": {Value: 100, Unit: "ops_per_sec"}},
			{"throughput": {Value: 110, Unit: "ops_per_sec"}},
			{"throughput": {Value: 120, Unit: "ops_per_sec"}},
		},
	}
	e := NewEngineWithRounds(3)
	res, err := e.RunBenchmark(f, &adapter.Context{}, Workload{ID: "wl-1", WarmupSeconds: 1}, RunSpec{})
	if err != nil {
		t.Fatalf("benchmark 失败: %v", err)
	}
	th := res.Metrics["throughput"]
	if math.Abs(th.Mean-110) > 1e-9 {
		t.Fatalf("预热应丢弃首轮冷启动值，mean 应为 110，got %v", th.Mean)
	}
	if res.Rounds != 3 {
		t.Fatalf("正式轮次应仍为 3（预热不计入），got %d", res.Rounds)
	}
}
