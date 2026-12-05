package worker

import (
	"fmt"
	"strings"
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

	// 回滚相关（供 RunWithRollback 测试编排）
	applyErr      error
	rollbackErr   error
	rollbackCalls int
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

// ============================================================
// 回滚报告：不能把「回滚失败」吞成静默成功
// ============================================================
//
// 历史背景：executor.go 原注释写着「回滚失败只忽略，不能把成功任务判失败」。
// 那条注释记录的是一个真实事故的修复（之前完全不回滚），
// 但「只忽略」仍是不安全的一侧：环境可能还是候选状态，
// 而后续实验会在脏环境上跑，性能数字看起来完全正常。
//
// 用户拍板后的语义：**保留原始指标，但禁止进入有效评价 + 隔离实例。**
// 所以需要把回滚结果**带出来**，而不是丢掉或忽略。

// rollbackFailingAdapter 是一个回滚必然失败的适配器。
type rollbackFailingAdapter struct {
	rollbackCalls int
}

func (r *rollbackFailingAdapter) RollbackConfig(_ *adapter.Context) (*adapter.Result, error) {
	r.rollbackCalls++
	return nil, fmt.Errorf("restore failed: permission denied")
}

// TestExecutorRunWithRollbackReportsRollbackOutcome 验证回滚结果被带出。
//
// 断言的是「报告里能看出回滚失败了」，而不是「Run 返回 error」——
// 因为用户拍板的是**保留数据、剥夺资格**，不是判整个任务失败。
func TestExecutorRunWithRollbackReportsRollbackOutcome(t *testing.T) {
	// 这里只验证适配器层的回滚调用与结果，不构造完整 Worker 环境
	r := &rollbackFailingAdapter{}
	_, err := adapter.RollbackConfiguration(r, &adapter.Context{})
	if err == nil {
		t.Fatal("回滚失败未被报告")
	}
	if r.rollbackCalls != 1 {
		t.Fatalf("回滚被调了 %d 次", r.rollbackCalls)
	}
	if !strings.Contains(err.Error(), "permission") {
		t.Fatalf("回滚失败原因丢失: %v", err)
	}
}

// TestRunWithRollbackReturnsRollbackFailure 验证回滚失败被带出，
// **同时指标仍然返回**。
//
// 这是用户拍板的直接落地：保留事实（指标）、剥夺资格（回滚失败）。
// 断言两件事同时成立，缺一不可：
//
//	只断言「回滚失败被带出」→ 实现可能顺手把指标丢了（废掉有效数据）
//	只断言「指标还在」      → 实现可能静默忽略回滚失败（脏数据进决策）
func TestRunWithRollbackReturnsRollbackFailure(t *testing.T) {
	fa := newFakeAdapter()
	fa.rollbackErr = fmt.Errorf("restore failed: permission denied")
	ex := NewExecutor(func(string) (adapter.Adapter, error) { return fa, nil })

	spec := JobSpec{
		JobID:         "job-rb",
		ProgramID:     "go-demo",
		AdapterID:     "go-adapter",
		Configuration: map[string]interface{}{"workers": 4},
		Workload:      benchmark.Workload{ID: "wl-1"},
		Rounds:        2,
		Source:        SourceRef{Type: "local", WorkDir: "/tmp", Command: "/bin/go-demo"},
	}

	res, st, err := ex.RunWithRollback(spec)
	if err != nil {
		t.Fatalf("RunWithRollback 不该因回滚失败而整体失败（用户拍板：保留数据）: %v", err)
	}
	if res == nil {
		t.Fatal("回滚失败时把指标丢了（一次清理问题废掉了本来有效的数据）")
	}
	if !st.Attempted {
		t.Fatal("未尝试回滚")
	}
	if st.Succeeded {
		t.Fatal("回滚失败却报成功")
	}
	if st.Err == nil {
		t.Fatal("回滚失败没有带出原因")
	}
	if !strings.Contains(st.Err.Error(), "permission") {
		t.Fatalf("回滚失败原因丢失: %v", st.Err)
	}
}

// TestRunWithRollbackSuccessIsClean 是对照组：回滚成功时状态干净。
func TestRunWithRollbackSuccessIsClean(t *testing.T) {
	fa := newFakeAdapter()
	ex := NewExecutor(func(string) (adapter.Adapter, error) { return fa, nil })

	spec := JobSpec{
		JobID: "job-ok", ProgramID: "go-demo", AdapterID: "go-adapter",
		Configuration: map[string]interface{}{"workers": 4},
		Workload:      benchmark.Workload{ID: "wl-1"},
		Rounds:        1,
		Source:        SourceRef{Type: "local", WorkDir: "/tmp", Command: "/bin/go-demo"},
	}
	res, st, err := ex.RunWithRollback(spec)
	if err != nil {
		t.Fatalf("RunWithRollback: %v", err)
	}
	if res == nil {
		t.Fatal("结果为空")
	}
	if !st.Succeeded || st.Err != nil {
		t.Fatalf("回滚成功却状态不干净: %+v", st)
	}
}

// TestRunWithRollbackApplyFailureStillRollsBack 验证应用配置失败时
// 仍要尝试回滚。
//
// 应用可能部分写入（先改了 A 再改 B 时 B 失败）——
// 不回滚的话，用户的工程文件处于「一半新一半旧」的状态。
func TestRunWithRollbackApplyFailureStillRollsBack(t *testing.T) {
	fa := newFakeAdapter()
	fa.applyErr = fmt.Errorf("apply failed: read-only file")
	ex := NewExecutor(func(string) (adapter.Adapter, error) { return fa, nil })

	spec := JobSpec{
		JobID: "job-apply-fail", ProgramID: "go-demo", AdapterID: "go-adapter",
		Configuration: map[string]interface{}{"workers": 4},
		Workload:      benchmark.Workload{ID: "wl-1"},
		Rounds:        1,
		Source:        SourceRef{Type: "local", WorkDir: "/tmp", Command: "/bin/go-demo"},
	}
	_, _, err := ex.RunWithRollback(spec)
	if err == nil {
		t.Fatal("应用失败应报错")
	}
	if fa.rollbackCalls == 0 {
		t.Fatal("应用失败后未回滚（可能已部分写入，工程文件会一半新一半旧）")
	}
}
