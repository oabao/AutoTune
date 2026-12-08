package controlplane

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/replay"
)

// ---- 测试用确定性 Adapter（真实执行逻辑，非空方法）----

type metaTestAdapter struct{}

func (m *metaTestAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       "go-adapter",
		Name:            "Meta Test Go Adapter",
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
// 为什么测试夹具需要它：`adapter.Adapter` 接口不含依赖观测，不实现就会被
// 门禁判 UNOBSERVED 并给每个候选挂一个**剥夺资格**的码 —— 回放出来的候选
// 因此进不了 Pareto 前沿，`report.Improvement` 为空，影子评估会得出
// 「候选成功率为 0」。那是夹具没表达「这是个纯计算适配器」的后果，
// 不是被测行为。
//
// 语义上也必须如此：本夹具冒充 go-adapter（纯计算，无外部依赖），
// 与真实的 goadapter 同形 —— 真实实现是有的。
func (m *metaTestAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return adapter.NoExternalDependencyFacts()
}

func (m *metaTestAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"language": "go", "module": "test"}}, nil
}

func (m *metaTestAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (m *metaTestAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"module": "test"}}, nil
}

func (m *metaTestAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Parameters: []adapter.ParameterSchema{
			{Name: "workers", Type: "integer", Default: 1, Minimum: 1, Maximum: 8, Scope: "runtime"},
		},
	}, nil
}

func (m *metaTestAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if ctx.Configuration == nil {
		ctx.Configuration = map[string]interface{}{}
	}
	for k, v := range cfg {
		ctx.Configuration[k] = v
	}
	return adapter.NewSuccessResult(), nil
}

func (m *metaTestAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (m *metaTestAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (m *metaTestAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

func (m *metaTestAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return m.Benchmark(ctx)
}

func (m *metaTestAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	workers := 1
	if ctx != nil {
		switch v := ctx.Configuration["workers"].(type) {
		case int:
			workers = v
		case float64:
			workers = int(v)
		}
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"cost": {Value: float64(8 - workers), Unit: "u"}},
	}, nil
}

func (m *metaTestAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"passed": true}}, nil
}

// newMetaTestPrograms 构造一个 go-demo 解析到 metaTestAdapter 的 controlplane.Registry。
func newMetaTestPrograms(t *testing.T) *Registry {
	t.Helper()
	areg := adapter.NewRegistry()
	_ = areg.Register(&metaTestAdapter{})
	return NewRegistryWithAdapters(t.TempDir(), t.TempDir(), areg)
}

// newTestResolver 构造一个返回指定 StrategyImprovement JSON 的 httptest LLM Resolver。
func newTestResolver(t *testing.T, improvementJSON string) llm.Resolver {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]interface{}{"content": improvementJSON}},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return llm.NewGateway(map[string]llm.Config{
		llm.RoleMetaOptimizer: {
			BaseURL:   srv.URL,
			Model:     "test-model",
			APIFormat: llm.FormatOpenAI,
		},
	})
}

// newMetaTestService 构造含回放三件套的 MetaService。
func newMetaTestService(t *testing.T, resolver llm.Resolver, reg *meta.Registry, rec *replay.Recorder) *MetaService {
	t.Helper()
	return NewMetaService(nil, resolver, reg, newMetaTestPrograms(t), rec,
		replay.NewReplayExecutor(replay.ExecutorOpts{}), replay.NewShadowEvaluator())
}

// captureGoDemoArtifact 向 recorder 采集一份确定性工件（初始 workers=1，grid 可改善）。
func captureGoDemoArtifact(t *testing.T, rec *replay.Recorder, taskID string) {
	t.Helper()
	if _, err := rec.Capture(replay.CaptureSpec{
		TaskID:         taskID,
		ProgramID:      "go-demo",
		AdapterID:      "go-adapter",
		AdapterVersion: "1.0.0",
		SourceType:     "binary",
		Rounds:         3,
		ConfigSnapshot: replay.ConfigSnapshot{
			WorkDir:       "",
			Configuration: map[string]interface{}{"workers": 1},
		},
		Workload: benchmark.Workload{ID: "wl-1"},
		Goal:     &optimizer.Goal{ID: "g", Minimize: []string{"cost"}, MaxExperiments: 3},
		Baseline: map[string]float64{"cost": 7.0},
	}); err != nil {
		t.Fatalf("采集回放工件失败: %v", err)
	}
}

func TestRunIterationLLMClassConservative(t *testing.T) {
	reg := meta.NewRegistry()
	rec := replay.NewRecorder(nil)
	svc := newMetaTestService(t,
		newTestResolver(t, `{"type":"prompt","config":{"prompt":"x"},"rationale":"改进 prompt"}`),
		reg, rec)

	res, err := svc.RunIteration(context.Background())
	if err != nil {
		t.Fatalf("RunIteration 失败: %v", err)
	}
	if res.Promoted {
		t.Errorf("LLM 类候选应保守不晋级，实际 %+v", res)
	}
	if res.ShadowPassed {
		t.Errorf("LLM 类候选 ShadowPassed 应为 false")
	}
	if res.ShadowReason != "LLM 回放未启用，需人工审批" {
		t.Errorf("ShadowReason 错误: %s", res.ShadowReason)
	}
	if reg.GetActive("prompt") != nil {
		t.Errorf("LLM 类候选不应被自动晋级")
	}
}

func TestRunIterationSearchAlgorithmNoArtifacts(t *testing.T) {
	reg := meta.NewRegistry()
	rec := replay.NewRecorder(nil)
	svc := newMetaTestService(t,
		newTestResolver(t, `{"type":"search_algorithm","config":{"algo":"grid"},"rationale":"grid"}`),
		reg, rec)

	res, err := svc.RunIteration(context.Background())
	if err != nil {
		t.Fatalf("RunIteration 失败: %v", err)
	}
	if res.Promoted {
		t.Errorf("无工件时应不晋级，实际 %+v", res)
	}
	if res.ShadowReason == "LLM 回放未启用，需人工审批" {
		t.Errorf("search_algorithm 应走回放路径而非 LLM 保守分支")
	}
	if res.ReplayCount != 0 || res.Skipped != 0 {
		t.Errorf("无工件时 ReplayCount/Skipped 应为 0，实际 %+v", res)
	}
}

func TestRunIterationSearchAlgorithmReplayPromote(t *testing.T) {
	reg := meta.NewRegistry()
	rec := replay.NewRecorder(nil)
	captureGoDemoArtifact(t, rec, "task-a")
	captureGoDemoArtifact(t, rec, "task-b")

	svc := newMetaTestService(t,
		newTestResolver(t, `{"type":"search_algorithm","config":{"algo":"grid"},"rationale":"grid better"}`),
		reg, rec)

	res, err := svc.RunIteration(context.Background())
	if err != nil {
		t.Fatalf("RunIteration 失败: %v", err)
	}
	if !res.ShadowPassed || !res.Promoted {
		t.Fatalf("无基线且候选改善应晋级，实际 %+v", res)
	}
	if res.ReplayCount != 2 {
		t.Errorf("ReplayCount 应为 2，实际 %d", res.ReplayCount)
	}
	if res.Skipped != 0 {
		t.Errorf("Skipped 应为 0，实际 %d", res.Skipped)
	}
	active := reg.GetActive("search_algorithm")
	if active == nil || active.Version != 1 {
		t.Errorf("晋级后 ACTIVE search_algorithm 应为 v1，实际 %+v", active)
	}
}

func TestRunIterationFiltersDockerArtifacts(t *testing.T) {
	reg := meta.NewRegistry()
	rec := replay.NewRecorder(nil)
	captureGoDemoArtifact(t, rec, "task-bin") // binary 工件

	// docker 工件（多节点服务型目标）不应被纳入 P0 回放任务集。
	if _, err := rec.Capture(replay.CaptureSpec{
		TaskID:         "task-docker",
		ProgramID:      "svc-docker-program",
		AdapterID:      "svc-domain-adapter",
		AdapterVersion: "1.0.0",
		SourceType:     "docker",
		Rounds:         3,
		ConfigSnapshot: replay.ConfigSnapshot{Configuration: map[string]interface{}{}},
		Workload:       benchmark.Workload{ID: "wl-1"},
		Goal:           &optimizer.Goal{ID: "g", Minimize: []string{"cost"}, MaxExperiments: 3},
	}); err != nil {
		t.Fatalf("采集 docker 工件失败: %v", err)
	}

	svc := newMetaTestService(t,
		newTestResolver(t, `{"type":"search_algorithm","config":{"algo":"grid"},"rationale":"grid"}`),
		reg, rec)

	res, err := svc.RunIteration(context.Background())
	if err != nil {
		t.Fatalf("RunIteration 失败: %v", err)
	}
	// docker 应被过滤（不计入 Skipped），只回放 1 个 binary 工件。
	if res.Skipped != 0 {
		t.Errorf("docker 工件应被过滤而非作为基础设施失败剔除，Skipped=%d", res.Skipped)
	}
	if res.ReplayCount != 1 {
		t.Errorf("应只回放 1 个 binary 工件，ReplayCount=%d", res.ReplayCount)
	}
	// 仅 1 个有效回放任务 < MinReplayTasks(2)，保守不晋级（这是过滤后的正确行为）。
	if res.Promoted {
		t.Errorf("仅 1 个有效回放任务应保守不晋级，实际 %+v", res)
	}
}

func TestRunnerRecorderNilNoOp(t *testing.T) {
	reg := NewRegistry(t.TempDir(), t.TempDir())
	r := NewRunner(reg, nil, nil, nil)
	// 默认未注入 recorder，采集应为 no-op（不 panic、不报错）。
	r.captureReplayArtifact(&Task{TaskID: "task-x"}, CreateTaskRequest{ProgramID: "go-demo"},
		nil, nil, benchmark.Workload{}, 3, nil, nil)
	if r.recorder != nil {
		t.Errorf("未注入 Recorder 时应为 nil")
	}
}
