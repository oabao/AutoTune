package optimizer

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// fakeAdapter 实现 adapter.Adapter，用于 Program Analyzer 单元测试。
type fakeAdapter struct{}

func (f *fakeAdapter) Describe() *adapter.Manifest { return &adapter.Manifest{AdapterID: "fake"} }
func (f *fakeAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{
		"language": "go", "module": "example.com/demo",
	}}, nil
}
func (f *fakeAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{
		"module": "example.com/demo", "go_version": "1.22",
	}}, nil
}
func (f *fakeAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: []adapter.ParameterSchema{
		{Name: "workers", Type: "integer", Scope: "runtime", Minimum: 1, Maximum: 64},
	}}, nil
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
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (f *fakeAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func TestAnalyzeProgram(t *testing.T) {
	info, err := AnalyzeProgram(&fakeAdapter{}, &adapter.Context{ProgramID: "p-1"})
	if err != nil {
		t.Fatalf("分析失败: %v", err)
	}
	if info.ProgramID != "p-1" {
		t.Errorf("ProgramID 错误")
	}
	if info.Language != "go" {
		t.Errorf("语言识别错误: %s", info.Language)
	}
	if info.Module != "example.com/demo" {
		t.Errorf("module 识别错误: %s", info.Module)
	}
	if info.GoVersion != "1.22" {
		t.Errorf("go 版本识别错误: %s", info.GoVersion)
	}
	if len(info.Parameters) != 1 || info.Parameters[0].Name != "workers" {
		t.Errorf("参数发现错误: %+v", info.Parameters)
	}
}
