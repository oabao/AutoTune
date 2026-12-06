package replay

import (
	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/optimizer"
)

// fakeAdapter 是回放测试用的确定性 Adapter：参数空间为 workers(1..8)，
// 指标 cost = 8 - workers（minimize，越小越好）。它提供真实的执行逻辑，非空方法/占位。
type fakeAdapter struct{}

func (f *fakeAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "test-adapter",
		Name:            "Test Adapter",
		Version:         "1.0.0",
		SDKVersion:      "1.0",
		Type:            adapter.AdapterTypeLanguage,
		Language:        "go",
		CapabilityLevel: adapter.CapabilityBenchmark,
		Capabilities: []string{
			adapter.CapProgramDiscovery,
			adapter.CapParameterDiscovery,
			adapter.CapRuntimeTuning,
			adapter.CapBenchmark,
			adapter.CapCorrectnessValidation,
		},
		SupportedLanguages: []string{"go"},
	}
}

// ObserveDependencies 声明「观测过、确认没有外部依赖」（P1-3 T03）。
//
// 为什么回放夹具必须实现它：回放走的是同一个 `optimizer.Engine.Run`，
// 因此**同样跑依赖门禁**（决策记录 §4.5）。不实现 ⇒ 门禁判 `UNOBSERVED`
// ⇒ 每个候选被剥夺资格 ⇒ 不进 Pareto ⇒ `report.Improvement` 为空
// ⇒ 回放结果 `Improved=false / Regression=true`，测试会以「grid 搜索没改善」
// 的形式失败 —— 失败信息完全不指向真实原因（依赖观测能力缺失）。
//
// 语义上也必须如此：本夹具是纯计算的假适配器（cost = 8 - workers），
// 与 8 个内置 demo 同形。
func (f *fakeAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return adapter.NoExternalDependencyFacts()
}

func (f *fakeAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"language": "go", "module": "test"}}, nil
}

func (f *fakeAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"module": "test"}}, nil
}

func (f *fakeAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Parameters: []adapter.ParameterSchema{
			{Name: "workers", Type: "integer", Default: 1, Minimum: 1, Maximum: 8, Scope: "runtime"},
		},
	}, nil
}

func (f *fakeAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx == nil {
		return adapter.NewFailedResult("ctx 不能为空"), nil
	}
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{})
	}
	for k, v := range cfg {
		ctx.Configuration[k] = v
	}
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
	return f.Benchmark(ctx)
}

func (f *fakeAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	workers := intOf(ctx.Configuration["workers"], 1)
	cost := float64(8 - workers)
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"cost": {Value: cost, Unit: "u"}},
	}, nil
}

func (f *fakeAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
}

func intOf(v interface{}, def int) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case float32:
		return int(n)
	default:
		return def
	}
}

// newTestArtifact 构造一个确定性可回放工件（初始 workers=1，基线 cost=7）。
func newTestArtifact(taskID string) *ReplayArtifact {
	return &ReplayArtifact{
		TaskID:         taskID,
		ProgramID:      "test",
		AdapterID:      "test-adapter",
		AdapterVersion: "1.0.0",
		SourceType:     "binary",
		Rounds:         3,
		ConfigSnapshot: ConfigSnapshot{
			WorkDir:       "",
			Configuration: map[string]interface{}{"workers": 1},
		},
		Workload: benchmark.Workload{ID: "wl-1"},
		Goal:     &optimizer.Goal{ID: "g", Minimize: []string{"cost"}, MaxExperiments: 3},
		StrategyContext: StrategyContext{
			ReplaySeed: DeriveReplaySeed(taskID),
		},
	}
}

// newTestScope 构造含 ACTIVE search_algorithm 策略的独立作用域。
func newTestScope(algo string) *meta.Registry {
	r := meta.NewRegistry()
	_ = r.Register(&meta.Strategy{
		ID:     "search_algorithm",
		Type:   meta.StrategySearchAlgorithm,
		Config: map[string]interface{}{"algo": algo},
		Status: meta.StrategyActive,
	})
	return r
}
