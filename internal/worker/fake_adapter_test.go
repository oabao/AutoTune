package worker

import (
	"rsi-platform/internal/adapter"
	"rsi-platform/internal/sandbox"
)

// ★ 本夹具在 internal/worker 与 tests/workerwiring 各一份，是**有意的重复**：
// 留在 Core 的测试（agent_test.go / executor_apply_rejection_test.go）与迁出的测试
// （tests/workerwiring/）都需要它，而跨包共享会让 Core 依赖 tests/（方向相反，
// 正是 P1f 要消灭的）。**改动时两处同步** —— 不要试图合并成一份。
//
// 出处：原先只在 internal/worker/executor_test.go 里定义；P1f-2 把该文件整体迁到
// tests/workerwiring/ 时，为保留留在 Core 的依赖方，把夹具块抽成了本文件。

// fakeAdapter 是最小 adapter.Adapter 实现，用于验证 Executor 的编排逻辑。
type fakeAdapter struct {
	manifest      *adapter.Manifest
	cfg           map[string]interface{}
	limits        sandbox.Limits
	benchCalls    int
	validateCalls int

	// 回滚相关（供 RunWithRollback 测试编排）
	applyErr      error
	rollbackErr   error
	rollbackCalls int
	// applyCalls 统计 apply 次数。用计数而非布尔：B2「双层所有权」的症状是
	// 次数变成 2，布尔标志抓不到。
	applyCalls int
}

func newFakeAdapter() *fakeAdapter {
	return &fakeAdapter{
		manifest: &adapter.Manifest{
			AdapterID:          "go-adapter",
			Version:            "1.0.0",
			SDKVersion:         "1.0",
			Type:               adapter.AdapterTypeLanguage,
			Language:           "go",
			CapabilityLevel:    adapter.CapabilityBenchmark,
			Capabilities:       []string{adapter.CapBenchmark, adapter.CapCorrectnessValidation},
			SupportedLanguages: []string{"go"},
		},
	}
}

func (f *fakeAdapter) Describe() *adapter.Manifest { return f.manifest }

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
	f.applyCalls++
	if f.applyErr != nil {
		return nil, f.applyErr
	}
	if ctx.Configuration == nil {
		ctx.Configuration = map[string]interface{}{}
	}
	for k, v := range cfg {
		ctx.Configuration[k] = v
	}
	f.cfg = ctx.Configuration
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
}
func (f *fakeAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	f.benchCalls++
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"throughput": {Value: 100, Unit: "ops_per_sec"}},
	}, nil
}
func (f *fakeAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	f.validateCalls++
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) SetSandboxLimits(l sandbox.Limits) { f.limits = l }

// RollbackConfig 让 fakeAdapter 具备回滚能力（adapter.ConfigRollbacker）。
func (f *fakeAdapter) RollbackConfig(_ *adapter.Context) (*adapter.Result, error) {
	f.rollbackCalls++
	if f.rollbackErr != nil {
		return nil, f.rollbackErr
	}
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}
