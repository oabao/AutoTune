package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
	"rsi-platform/tests/admissioninput"
)

// 本文件是「源码优化整链路」在**不依赖 docker、不依赖真实模型**条件下的端到端用例。
//
// 它盯的是两件最容易悄悄坏掉的事：
//  1. 源码候选的评价口径必须跟着 serve/once 走（P2）。整链路跑一遍才能证明
//     RunSourceOptimization 真的调到了 evaluateSourceCandidate，而不是各自为政；
//  2. 整链路绝不触碰分布式分发（worktree 只在宿主）。
//
// 桩的层次：适配器只实现被用到的方法；模型用本地 OpenAI 兼容 stub 返回一个
// 语义等价的 Patch；serve 采样用脚本化的假引擎。这样用例跑的是**生产同一条代码路径**，
// 只是把外部世界换成可控输入。

// sourceE2EAdapter 是源码优化链路所需的最小适配器桩。
//
// 刻意**不**内嵌 adapter.EvidenceAdapter：本用例要覆盖「适配器没有证据能力」的降级路径，
// 内嵌会让类型断言意外成功（nil 接口被调用直接 panic）。
type sourceE2EAdapter struct {
	adapter.Adapter

	file string
	src  string
	// root 是「工程根相对 WorkDir」的声明（为空表示工程根就是 WorkDir）。
	// 与真实适配器的契约一致（见 adapter.SourceOptimizationAdapter 的 ParseSource 说明）。
	root string

	parseCalls  int
	buildCalls  int
	testCalls   int
	patchCalls  int
	startCalls  int
	stopCalls   int
	locateCalls int
	locatedIn   string
	benchCalls  int
	handle      *adapter.ServeHandle
}

// Describe 返回空 Manifest（理由同 flakyAdapter：接口方法必须显式实现，见 DEC-014）。
//
// 本桩不声明任何指标阈值 ⇒ 源码候选的评价一律回落平台缺省，
// 与这些用例此前（没有任何声明）的行为一致。
func (a *sourceE2EAdapter) Describe() *adapter.Manifest { return &adapter.Manifest{} }

func (a *sourceE2EAdapter) ParseSource(*adapter.Context) (*adapter.Result, error) {
	a.parseCalls++
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"file": a.file, "root": a.root, "source": a.src, "language": "javascript"},
	}, nil
}

func (a *sourceE2EAdapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	return a.ParseSource(ctx)
}

func (a *sourceE2EAdapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	a.locatedIn = ctx.WorkDir
	a.locateCalls++
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"hotspots": []string{"foo"}, "source": "heuristic"},
	}, nil
}

func (a *sourceE2EAdapter) ApplyPatch(ctx *adapter.Context, patch map[string]interface{}) (*adapter.Result, error) {
	a.patchCalls++
	code, ok := patch["code"].(string)
	if !ok || patch["function"] != "foo" {
		return adapter.NewFailedResult("expected a foo replacement"), nil
	}
	path := filepath.Join(ctx.WorkDir, a.file)
	input, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	updated := strings.Replace(string(input), "function foo() { return 0; }", code, 1)
	return adapter.NewSuccessResult(), os.WriteFile(path, []byte(updated), 0644)
}

func (a *sourceE2EAdapter) Build(*adapter.Context) (*adapter.Result, error) {
	a.buildCalls++
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"build": adapter.BuildResult{Status: "ok", DurationMs: 1}},
	}, nil
}

func (a *sourceE2EAdapter) RunTests(*adapter.Context) (*adapter.Result, error) {
	a.testCalls++
	return adapter.NewSuccessResult(), nil
}

func (a *sourceE2EAdapter) Start(*adapter.Context) (*adapter.Result, error) {
	a.startCalls++
	if a.handle == nil {
		a.handle = &adapter.ServeHandle{Kind: adapter.EnvDocker, Key: "stub", Network: "rsi-eval-stub"}
	}
	return adapter.NewSuccessResult(), nil
}

func (a *sourceE2EAdapter) Stop(*adapter.Context) (*adapter.Result, error) {
	a.stopCalls++
	a.handle = nil
	return adapter.NewSuccessResult(), nil
}

func (a *sourceE2EAdapter) ServeHandleOf(*adapter.Context) *adapter.ServeHandle { return a.handle }

// Benchmark / ValidateCorrectness 是 once 路径（进程内自测量）所需的最小实现。
//
// 注意指标必须放在 Result.Metrics 里：benchmark.Engine 只从 Metrics 取数（Data 不进统计），
// 放错位置的症状是「跑通了但指标是空的」，evaluator 会判 PROMISING 而看不出原因。
func (a *sourceE2EAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	a.benchCalls++
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{
			"latency_ms":  {Value: 9.0, Unit: "ms"},
			"cpu_seconds": {Value: 0.01, Unit: "s"},
		},
	}, nil
}

func (a *sourceE2EAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// patchStubServer 是 OpenAI 兼容桩：固定返回一个「函数体改成 return 1」的 Patch。
//
// 用固定常量而不是「回写原文」：本用例不关心 Patch 的内容是否高明，
// 只关心这条链路（生成 Patch → 应用 → 构建 → 测试 → 评价）是否接通。
func patchStubServer(t *testing.T) *httptest.Server {
	t.Helper()
	return patchStubWith(t, "foo", "function foo() { return 1; }")
}

// patchStubWith 返回「固定回写指定函数」的 OpenAI 兼容桩（供不同固件复用）。
func patchStubWith(t *testing.T, fn, code string) *httptest.Server {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		patch, _ := json.Marshal(map[string]string{
			"function":  fn,
			"code":      code,
			"rationale": "stub：原样写回目标函数，用于验证链路",
		})
		resp, _ := json.Marshal(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"role": "assistant", "content": string(patch)}},
			},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	})
	return httptest.NewServer(handler)
}

// newSourceE2E 构造一条「源码优化整链路」所需的全部桩，返回 runner 与适配器。
func newSourceE2E(t *testing.T) (*Runner, *sourceE2EAdapter, string) {
	t.Helper()
	work := t.TempDir()
	src := "function foo() { return 0; }\nmodule.exports = { foo };\n"
	if err := os.WriteFile(filepath.Join(work, "index.js"), []byte(src), 0o644); err != nil {
		t.Fatalf("写入源码失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, "package.json"), []byte(`{"name":"stub","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatalf("写入 manifest 失败: %v", err)
	}

	stub := patchStubServer(t)
	t.Cleanup(stub.Close)
	resolver := llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: stub.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})

	ad := &sourceE2EAdapter{file: "index.js", src: src}
	r := New(resolver, ad, benchmark.NewEngineWithRounds(1), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-source-e2e"}, admissioninput.SourceContract())
	r.SetTaskID("task-source-e2e")
	return r, ad, work
}

// CheckCodingAgentSourceAdmission drives the coding-agent case of T16.
func CheckCodingAgentSourceAdmission(t *testing.T) {
	r, ad, work := newSourceE2E(t)
	body := r.contract.Body
	body.ForbiddenTargets = []adapter.ForbiddenTarget{{Kind: adapter.TargetPath, Value: ad.file}}
	body.Hash = ""
	r.contract = adapter.FreezeContract(body)
	r.SetCodingAgent(fakeCodingAgent(t))
	original := filepath.Join(work, ad.file)
	t.Setenv("RSI_FAKE_MODE", "patch")
	t.Setenv("RSI_FAKE_PROTECTED", original)
	t.Setenv("RSI_FAKE_TOUCH", ad.file)

	var evals []*optimizer.EvaluatedCandidate
	var events []adapter.AdmissionRejection
	r.Admission.Sink = func(ev adapter.AdmissionRejection) error {
		events = append(events, ev)
		return nil
	}
	err := r.RunSourceOptimization(context.Background(), &optimizer.Goal{MaxExperiments: 1},
		nil, nil, nil, &adapter.Context{ProgramID: "fixture", WorkDir: work},
		optimizer.NewCandidateManager(), &evals, benchmark.EvalModeOnce)
	if ad.buildCalls != 0 || ad.testCalls != 0 || ad.benchCalls != 0 || len(evals) != 0 {
		t.Fatalf("after terminal refusal: builds=%d tests=%d benchmarks=%d evaluations=%d",
			ad.buildCalls, ad.testCalls, ad.benchCalls, len(evals))
	}
	var rejection *adapter.AdmissionRejection
	if !errors.As(err, &rejection) || rejection.Code != adapter.CodeForbiddenTarget ||
		len(events) != 1 || events[0].RoleID != "G3-source-final" || events[0].CandidateID != rejection.CandidateID {
		t.Fatalf("terminal refusal=%v events=%+v", err, events)
	}
	if ad.locatedIn == "" || ad.locatedIn == work {
		t.Fatalf("expected generator copy, got %q", ad.locatedIn)
	}
	if _, err := os.Stat(ad.locatedIn); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected copy %q: %v", ad.locatedIn, err)
	}
	if data, err := os.ReadFile(original); err != nil || string(data) != ad.src {
		t.Fatalf("protected source %q: %v", data, err)
	}
}

// TestRunSourceOptimizationUsesServeEvaluationInServeMode 是本文件的核心用例：
// serve 模式下，源码候选取到的必须是 serve 口径的指标，且全程不碰分布式分发。
func TestRunSourceOptimizationUsesServeEvaluationInServeMode(t *testing.T) {
	r, ad, work := newSourceE2E(t)
	serveRunner := &fakeAgentServeRunner{summary: serveSummary(map[string]float64{
		"latency_p99_ms": 8, "throughput": 1200, "cpu_seconds": 1.2,
	})}
	r.SetServeRunner(serveRunner)
	r.SetEvalMode(benchmark.EvalModeServe)
	// 一碰就 panic：serve 路径若误触分发，用例立刻红。
	r.SetDispatcher(panicDispatcher())

	var events []string
	r.SetObserver(func(e optimizer.Event) { events = append(events, e.Stage+": "+e.Message) })

	actx := &adapter.Context{ProgramID: "stub", TaskID: "task-source-e2e", WorkDir: work}
	goal := &optimizer.Goal{Minimize: []string{"latency_p99_ms"}, MaxExperiments: 1}
	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate

	if err := r.RunSourceOptimization(context.Background(), goal,
		map[string]float64{"latency_p99_ms": 10}, nil, nil,
		actx, cm, &evals, benchmark.EvalModeServe); err != nil {
		t.Fatalf("源码优化失败: %v\n事件:\n%s", err, strings.Join(events, "\n"))
	}

	// 1. 链路各环节都真的跑了。
	if ad.parseCalls == 0 || ad.patchCalls != 1 || ad.buildCalls != 1 || ad.testCalls != 1 {
		t.Fatalf("链路不完整: parse=%d patch=%d build=%d test=%d",
			ad.parseCalls, ad.patchCalls, ad.buildCalls, ad.testCalls)
	}
	// 2. 评价走 serve：采样引擎被调用一次，生命周期 1 次 Start + 1 次 Stop。
	if serveRunner.calls != 1 {
		t.Fatalf("serve 模式下源码候选必须经 ServeRunner 采样一次，实际 %d", serveRunner.calls)
	}
	if ad.startCalls != 1 || ad.stopCalls != 1 {
		t.Fatalf("serve 生命周期必须 1 次 Start + 1 次 Stop，实际 start=%d stop=%d", ad.startCalls, ad.stopCalls)
	}
	// 3. 候选进打分，且用的是 serve 指标名（与基线同名）—— 这正是回归判定能生效的前提。
	if len(evals) != 1 {
		t.Fatalf("应产出 1 个源码候选，实际 %d", len(evals))
	}
	if _, ok := evals[0].Evaluation.Metrics["latency_p99_ms"]; !ok {
		t.Fatalf("源码候选的指标应来自 serve（含 latency_p99_ms），实际 %v", evals[0].Evaluation.Metrics)
	}
	if _, ok := evals[0].Evaluation.Metrics["latency_ms"]; ok {
		t.Fatalf("源码候选不应出现 once 自测量的 latency_ms（口径混用会让回归判定失效）")
	}
	// 4. 候选配置记录的是「改了哪个函数」，便于归档与复现。
	if got, _ := evals[0].Candidate.Config["source_patch"].(string); got != "foo" {
		t.Fatalf("source_patch 应为 foo，实际 %q", got)
	}
}

// TestRunSourceOptimizationOnceModeKeepsSelfMeasurement 证明 once 模式零回归：
// 仍走进程内自测量，且不会去动 serve 采样引擎。
func TestRunSourceOptimizationOnceModeKeepsSelfMeasurement(t *testing.T) {
	r, ad, work := newSourceE2E(t)
	serveRunner := &fakeAgentServeRunner{summary: serveSummary(map[string]float64{"latency_p99_ms": 8})}
	r.SetServeRunner(serveRunner)
	r.SetDispatcher(panicDispatcher())

	actx := &adapter.Context{ProgramID: "stub", TaskID: "task-source-e2e", WorkDir: work}
	goal := &optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}
	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate

	// onceStub 的行为由适配器决定；这里用真实 jsadapter 不合适（无 node 依赖），
	// 因此只断言「不触达 serve」这条硬约束：自测量具体产出什么由 benchmark 决定。
	if err := r.RunSourceOptimization(context.Background(), goal,
		map[string]float64{"cpu_seconds": 0.01}, nil, nil,
		actx, cm, &evals, benchmark.EvalModeOnce); err != nil {
		t.Fatalf("once 模式源码优化失败: %v", err)
	}
	if len(evals) != 1 {
		t.Fatalf("once 模式应产出 1 个源码候选，实际 %d", len(evals))
	}
	if _, ok := evals[0].Evaluation.Metrics["latency_ms"]; !ok {
		t.Fatalf("once 模式应使用程序自报指标，实际 %v", evals[0].Evaluation.Metrics)
	}
	if serveRunner.calls != 0 {
		t.Fatalf("once 模式不得触达 ServeRunner，实际 %d", serveRunner.calls)
	}
	if ad.startCalls != 0 {
		t.Fatalf("once 模式不得启动 serve 目标，实际 %d", ad.startCalls)
	}
}

// TestRunSourceOptimizationWithoutHotspotsFailsClearly 证明「拿不到热点」时明确失败，
// 而不是像以前那样硬编码一个具体函数名兜底。
func TestRunSourceOptimizationWithoutHotspotsFailsClearly(t *testing.T) {
	r, ad, work := newSourceE2E(t)
	// 让 LocateHotspots 返回空热点（模拟 profile 未命中业务代码）。
	emptyHotspots := &emptyHotspotAdapter{sourceE2EAdapter: ad}
	r2 := New(r.resolver, emptyHotspots, benchmark.NewEngineWithRounds(1), benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-source-e2e"})
	r2.SetTaskID("task-source-e2e")

	actx := &adapter.Context{ProgramID: "stub", TaskID: "task-source-e2e", WorkDir: work}
	cm := optimizer.NewCandidateManager()
	var evals []*optimizer.EvaluatedCandidate

	err := r2.RunSourceOptimization(context.Background(),
		&optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1},
		map[string]float64{"cpu_seconds": 0.01}, nil, nil,
		actx, cm, &evals, benchmark.EvalModeOnce)

	if err == nil {
		t.Fatalf("拿不到热点时必须明确失败（不得硬编码函数名兜底）")
	}
	if !strings.Contains(err.Error(), "未定位到热点函数") {
		t.Fatalf("失败原因应可读且指向热点缺失，实际: %v", err)
	}
	for _, banned := range []string{"parallelSum", "sumChunkSync"} {
		if strings.Contains(err.Error(), banned) {
			t.Fatalf("错误信息不得出现示例程序专属函数名 %q: %v", banned, err)
		}
	}
	if ad.patchCalls != 0 {
		t.Fatalf("热点缺失时不应盲目生成 Patch")
	}
}

// emptyHotspotAdapter 把 LocateHotspots 改成返回空热点。
type emptyHotspotAdapter struct {
	*sourceE2EAdapter
}

func (a *emptyHotspotAdapter) LocateHotspots(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data:   map[string]interface{}{"hotspots": []string{}, "source": "profile"},
	}, nil
}
