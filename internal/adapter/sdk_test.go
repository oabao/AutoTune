package adapter

import (
	"testing"
)

// fakeAdapter 是用于接口组合测试的内存实现。
type fakeAdapter struct {
	manifest *Manifest
}

func (f *fakeAdapter) Describe() *Manifest { return f.manifest }
func (f *fakeAdapter) Discover(ctx *Context) (*Result, error) {
	return &Result{Status: StatusSuccess, Data: map[string]interface{}{"language": "go"}}, nil
}
func (f *fakeAdapter) ValidateEnvironment(ctx *Context) (*Result, error) {
	return NewSuccessResult(), nil
}
func (f *fakeAdapter) Inspect(ctx *Context) (*Result, error) {
	return NewSuccessResult(), nil
}
func (f *fakeAdapter) DiscoverParameters(ctx *Context) (*Result, error) {
	return &Result{Status: StatusSuccess, Parameters: []ParameterSchema{{Name: "worker_threads", Type: "integer"}}}, nil
}
func (f *fakeAdapter) ApplyConfiguration(ctx *Context, cfg map[string]interface{}) (*Result, error) {
	return NewSuccessResult(), nil
}
func (f *fakeAdapter) Start(ctx *Context) (*Result, error) {
	return &Result{Status: StatusSuccess, ProcessID: 1234, Health: HealthHealthy}, nil
}
func (f *fakeAdapter) Stop(ctx *Context) (*Result, error) {
	return NewSuccessResult(), nil
}
func (f *fakeAdapter) HealthCheck(ctx *Context) (*Result, error) {
	return &Result{Status: StatusSuccess, Health: HealthHealthy}, nil
}
func (f *fakeAdapter) CollectMetrics(ctx *Context) (*Result, error) {
	return &Result{Status: StatusSuccess, Metrics: map[string]MetricValue{
		"cpu_cores": {Value: 2.5, Unit: "cores"},
		"rss_bytes": {Value: 1073741824, Unit: "bytes"},
	}}, nil
}
func (f *fakeAdapter) Benchmark(ctx *Context) (*Result, error) {
	return &Result{Status: StatusSuccess, Metrics: map[string]MetricValue{
		"throughput": {Value: 11000, Unit: "req_per_sec"},
	}}, nil
}
func (f *fakeAdapter) ValidateCorrectness(ctx *Context) (*Result, error) {
	return &Result{Status: StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
}

// 编译期断言 fakeAdapter 实现了 Adapter 接口。
var _ Adapter = (*fakeAdapter)(nil)

func TestAdapterInterfaceComposition(t *testing.T) {
	f := &fakeAdapter{manifest: &Manifest{AdapterID: "go-adapter", Type: AdapterTypeLanguage}}
	var a Adapter = f
	if a.Describe().AdapterID != "go-adapter" {
		t.Errorf("Describe 返回错误 Manifest")
	}
}

func TestResultStructuredStatus(t *testing.T) {
	r := NewSuccessResult()
	if r.Status != StatusSuccess {
		t.Errorf("成功结果状态错误: %s", r.Status)
	}
	f := NewFailedResult("env missing")
	if f.Status != StatusFailed || f.Error != "env missing" {
		t.Errorf("失败结果应为结构化错误")
	}
}

func TestResultMetricsHaveUnits(t *testing.T) {
	f := &fakeAdapter{manifest: &Manifest{}}
	r, _ := f.CollectMetrics(&Context{})
	for name, m := range r.Metrics {
		if m.Unit == "" {
			t.Errorf("指标 %s 缺少单位（D03 §11.2）", name)
		}
	}
	if r.Metrics["cpu_cores"].Unit != "cores" {
		t.Errorf("cpu_cores 单位错误")
	}
}

func TestResultStartHasProcessAndHealth(t *testing.T) {
	f := &fakeAdapter{manifest: &Manifest{}}
	r, _ := f.Start(&Context{})
	if r.ProcessID == 0 {
		t.Errorf("启动结果应包含进程号")
	}
	if r.Health != HealthHealthy {
		t.Errorf("启动结果健康状态错误")
	}
}
