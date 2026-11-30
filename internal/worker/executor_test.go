package worker

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/sandbox"
)

// fakeAdapter 是最小 adapter.Adapter 实现，用于验证 Executor 的编排逻辑。
type fakeAdapter struct {
	manifest      *adapter.Manifest
	cfg           map[string]interface{}
	limits        sandbox.Limits
	benchCalls    int
	validateCalls int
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

func TestExecutorRunOrchestratesAdapter(t *testing.T) {
	fa := newFakeAdapter()
	ex := NewExecutor(func(id string) (adapter.Adapter, error) {
		if id != "go-adapter" {
			t.Fatalf("resolve 收到 %q", id)
		}
		return fa, nil
	})

	spec := JobSpec{
		JobID:         "job-1",
		ProgramID:     "go-demo",
		AdapterID:     "go-adapter",
		Configuration: map[string]interface{}{"workers": 4},
		Workload:      benchmark.Workload{ID: "wl-1"},
		Rounds:        3,
		SandboxLimits: sandbox.Limits{TimeoutSeconds: 15},
		Source:        SourceRef{Type: "local", WorkDir: "/tmp", Command: "/bin/go-demo"},
	}

	res, err := ex.Run(spec)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != benchmark.StatusCompleted {
		t.Fatalf("status = %s", res.Status)
	}
	if fa.benchCalls != 3 {
		t.Fatalf("benchCalls = %d，期望 3", fa.benchCalls)
	}
	if fa.validateCalls != 2 {
		t.Fatalf("validateCalls = %d，期望 2（前置+后置）", fa.validateCalls)
	}
	if fa.limits.TimeoutSeconds != 15 {
		t.Fatalf("sandbox limits 未注入: %+v", fa.limits)
	}
	if fa.cfg["command"] != "/bin/go-demo" {
		t.Fatalf("command 未放入配置: %+v", fa.cfg)
	}
	if fa.cfg["workers"] != 4 {
		t.Fatalf("候选配置未应用: %+v", fa.cfg)
	}
	if res.Metrics["throughput"] == nil || res.Metrics["throughput"].Mean != 100 {
		t.Fatalf("metrics 统计错误: %+v", res.Metrics)
	}
}

// ---- 真实 go-demo 执行（验证 Executor 复用 goadapter + benchmark + sandbox 原语）----

var (
	demoOnce sync.Once
	demoBin  string
	demoErr  error
)

func buildGoDemo(t *testing.T) string {
	t.Helper()
	demoOnce.Do(func() {
		dir, err := os.MkdirTemp("", "rsi-demo-")
		if err != nil {
			demoErr = err
			return
		}
		bin := filepath.Join(dir, "go-demo")
		cmd := exec.Command(testGoBin(), "build", "-o", bin, "rsi-platform/examples/go-demo")
		cmd.Dir = testModuleRoot()
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOPROXY=https://goproxy.cn,direct")
		if out, err := cmd.CombinedOutput(); err != nil {
			demoErr = err
			t.Logf("go-demo 构建输出: %s", out)
			return
		}
		demoBin = bin
	})
	if demoErr != nil {
		t.Fatalf("构建 go-demo 失败: %v", demoErr)
	}
	return demoBin
}

func TestExecutorRunWithRealGoDemo(t *testing.T) {
	bin := buildGoDemo(t)
	ga := goadapter.New()
	ex := NewExecutor(func(id string) (adapter.Adapter, error) {
		if id != "go-adapter" {
			t.Fatalf("resolve 收到 %q", id)
		}
		return ga, nil
	})

	spec := JobSpec{
		JobID:         "job-real",
		ProgramID:     "go-demo",
		AdapterID:     "go-adapter",
		Configuration: map[string]interface{}{"size": 10000, "workers": 2},
		Workload:      benchmark.Workload{ID: "wl-1"},
		Rounds:        2,
		SandboxLimits: sandbox.Limits{TimeoutSeconds: 30},
		Source:        SourceRef{Type: "local", WorkDir: t.TempDir(), Command: bin},
	}

	res, err := ex.Run(spec)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != benchmark.StatusCompleted {
		t.Fatalf("status = %s", res.Status)
	}
	if !res.Correctness.Passed {
		t.Fatalf("正确性应通过")
	}
	if res.Rounds != 2 {
		t.Fatalf("rounds = %d，期望 2", res.Rounds)
	}
	if res.Metrics["throughput"] == nil || res.Metrics["cpu_seconds"] == nil {
		t.Fatalf("缺少指标: %+v", res.Metrics)
	}
}

// testGoBin 定位 Go 工具链（优先 RSI_GO_BIN，其次本地 toolchain，最后系统 go）。
func testGoBin() string {
	if p := os.Getenv("RSI_GO_BIN"); p != "" {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		cand := filepath.Join(home, "rsi-toolchain", "go", "bin", "go")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "go"
}

// testModuleRoot 向上查找含 go.mod 的目录作为项目根。
func testModuleRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return wd
		}
	}
}
