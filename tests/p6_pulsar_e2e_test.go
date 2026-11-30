package e2e

import (
	"os"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/pulsar"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 编译期断言 Pulsar Adapter 实现 adapter.Adapter 接口（P6 验收：不修改 RSI Core 即可接入）。
var _ adapter.Adapter = (*pulsar.Adapter)(nil)

func pulsarAdminURL() string {
	if u := os.Getenv("PULSAR_ADMIN_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:8080"
}

// TestP6PulsarEndToEnd 验证 Pulsar 进入统一优化流程（plan.md §11.3）。
func TestP6PulsarEndToEnd(t *testing.T) {
	a := pulsar.New(pulsarAdminURL(), "pulsar://127.0.0.1:6650")
	ctx := &adapter.Context{}

	// 1. 组件发现。
	dr, err := a.Discover(ctx)
	if err != nil || dr.Status != adapter.StatusSuccess {
		t.Skipf("Pulsar 不可用: %v %s", err, dr.Error)
	}
	if dr.Data["version"] == "" {
		t.Fatalf("应识别版本")
	}

	// 2. 参数发现 + 筛选 integer/boolean。
	pr, _ := a.DiscoverParameters(ctx)
	if pr.Status != adapter.StatusSuccess || len(pr.Parameters) == 0 {
		t.Fatalf("应发现参数")
	}
	var tunable []adapter.ParameterSchema
	for _, p := range pr.Parameters {
		if p.Type == "integer" || p.Type == "boolean" {
			tunable = append(tunable, p)
		}
	}
	if len(tunable) == 0 {
		t.Fatalf("应发现 integer/boolean 可调参数")
	}

	// 3. 构建搜索空间 + 生成候选 + 领域闭环。
	schemas := tunable
	if len(schemas) > 3 {
		schemas = schemas[:3]
	}
	space, err := optimizer.BuildSpace(schemas)
	if err != nil {
		t.Fatalf("构建搜索空间失败: %v", err)
	}
	s := optimizer.NewRandomSearch(42)
	configs := optimizer.Dedup(s.Propose(space, 3))

	be := benchmark.NewEngineWithRounds(2)
	spec := benchmark.RunSpec{ExperimentID: "exp-pulsar", ProgramID: "pulsar", AdapterID: "pulsar-adapter"}

	baseline, err := be.RunBenchmark(a, ctx, benchmark.Workload{ID: "pulsar-wl"}, spec)
	if err != nil {
		t.Fatalf("基线 Benchmark 失败: %v", err)
	}
	if !baseline.Correctness.Passed {
		t.Fatalf("基线正确性应通过")
	}

	runCount := 0
	for _, cfg := range configs {
		if _, err := a.ApplyConfiguration(ctx, cfg); err != nil {
			continue
		}
		if _, err := be.RunBenchmark(a, ctx, benchmark.Workload{ID: "pulsar-wl"}, spec); err == nil {
			runCount++
		}
	}
	if runCount == 0 {
		t.Errorf("应至少成功执行 1 个候选 Benchmark")
	}
	t.Logf("Pulsar 版本=%v broker=%v，可调参数=%d，候选执行=%d",
		dr.Data["version"], dr.Data["broker_count"], len(tunable), runCount)
}
