package benchmark

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是 P0-1「预热失败分流」的**缺陷复现测试**（RED 优先）。
//
// 缺陷位置：benchmark.go 的预热调用 `_, _ = a.Benchmark(actx)` —— 无条件丢弃错误。
//
// 缺陷场景（docs/archive/superseded/phase-4-consensus.md §1.2 第一行）：
//
//	预热失败原因是「程序根本没启动」。此后的 3 个正式轮次在这个 Adapter 里
//	仍然返回「成功」的数字（真实世界里是重连失败后的空转数据 / 上一次的残留
//	结果 / 端口没起来的错误页被当成正常响应），于是整体判 COMPLETED，
//	报告看起来完全正常。
//
// 期望行为：预热阶段判出「程序未启动」必须**阻断**，整体失败，
// 并在上层判 INFRASTRUCTURE_INVALID（映射由 controlplane 侧测试证明）。

// warmupInfraFailAdapter 是一个「预热轮报基础设施失败、正式轮正常」的 Adapter。
//
// 刻意让正式轮返回好看的指标：这正是缺陷最危险的形态 ——
// 数字齐全、状态 COMPLETED，没人能看出预热根本没起来。
type warmupInfraFailAdapter struct {
	fakeAdapterBase

	// warmupErr 是预热轮（第一次 Benchmark 调用）返回的错误。
	warmupErr error
	// calls 记录 Benchmark 被调用的次数，用于区分预热轮与正式轮。
	calls int
}

func (a *warmupInfraFailAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	a.calls++
	if a.calls == 1 {
		// 预热轮：程序起不来。
		return nil, a.warmupErr
	}
	// 正式轮：返回「看起来正常」的数字。
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"throughput": {Value: 100, Unit: "ops_per_sec"}},
	}, nil
}

// fakeAdapterBase 提供 Adapter 接口的默认实现（只关心 Benchmark / ValidateCorrectness）。
type fakeAdapterBase struct {
	manifest *adapter.Manifest
}

func (f *fakeAdapterBase) Describe() *adapter.Manifest {
	if f.manifest != nil {
		return f.manifest
	}
	return &adapter.Manifest{AdapterID: "warmup-repro"}
}

func (f *fakeAdapterBase) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (f *fakeAdapterBase) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
}

// TestWarmupInfrastructureFailureMustBlock 是缺陷复现：预热「程序未启动」必须阻断。
//
// 注意断言方向：现在的实现会返回 (res, nil) ⇒ 本测试失败（RED）。
func TestWarmupInfrastructureFailureMustBlock(t *testing.T) {
	a := &warmupInfraFailAdapter{
		warmupErr: errors.New("program not started: fork/exec ./app: no such file or directory"),
	}
	e := NewEngineWithRounds(3)

	res, err := e.RunBenchmark(a, &adapter.Context{}, Workload{ID: "wl-1", WarmupSeconds: 1}, RunSpec{})
	if err == nil {
		rounds, status, mean := 0, "<nil>", 0.0
		if res != nil {
			rounds, status = res.Rounds, res.Status
			if th := res.Metrics["throughput"]; th != nil {
				mean = th.Mean
			}
		}
		t.Fatalf(
			"预热阶段「程序未启动」后 RunBenchmark 仍然成功返回：res=%v status=%s rounds=%d throughput.mean=%v；"+
				"错误被预热调用完全吞掉，后续正式轮次的 %d 个样本没有任何「预热已失败」的信号",
			res != nil, status, rounds, mean, rounds)
	}
	t.Logf("阻断成功：%v", err)
}
