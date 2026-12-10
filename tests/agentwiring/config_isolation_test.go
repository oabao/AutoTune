package agentwiring

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/jsadapter"
	"rsi-platform/internal/agent"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/llm"
	"rsi-platform/internal/optimizer"
	"rsi-platform/tests/admissioninput"
)

// 本文件是「配置污染」修复的验收核心：**同一份源码，有没有先跑过参数候选，
// 源码候选的指标必须一致**。
//
// # 为什么这条用例比任何单测都重要
//
// 污染的特征是「指标有数、候选标 PROMISING、事件流完整」—— 从报告上看不出任何异常，
// 唯一能暴露它的问题是「这个收益是谁带来的」。所以验收不能断言「ctx 里那个 map 变了没变」
// （那只是手段），必须断言**最终指标**：把「跑过 3 个候选」这个真实前置动作做出来，
// 再比两次源码优化的结果。
//
// 修复前实测差距是量级级别（workers=1 的候选把源码候选的 latency 从 ~20ms 拉到 ~0.9ms），
// 因此 30% 的容差既能覆盖测量噪声，又不可能放过污染。

// sumChunkPatch 是与 examples/js-demo 里 sumChunkSync 语义完全等价的补丁（no-op），
// 保证两次运行的**代码**完全一致 —— 这样指标差异只可能来自配置。
const sumChunkPatch = `function sumChunkSync(chunk) {
  let sum = 0;
  for (let i = chunk.start; i < chunk.end; i += 1) {
    sum += i;
  }
  return sum;
}`

// realJSDemoRepo 把仓库里真实的 examples/js-demo 复制成「仓库根 + examples/js-demo」的结构。
//
// 为什么不用合成固件：合成固件里的 latency_ms 是写死的常量（为了方便别的用例断言），
// 用它做 A/B 会得出「M1 == M2」的假结论 —— 配置改了什么都不影响常量。
// 这条用例必须是**真实测量**的程序，否则它证明不了任何东西。
func realJSDemoRepo(t *testing.T) string {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("..", "..", "examples", "js-demo"))
	if err != nil {
		t.Fatalf("解析示例目录失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(src, "index.js")); err != nil {
		t.Skipf("找不到 examples/js-demo: %v", err)
	}
	repo := t.TempDir()
	dst := filepath.Join(repo, "examples", "js-demo")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	entries, rerr := os.ReadDir(src)
	if rerr != nil {
		t.Fatalf("读取示例目录失败: %v", rerr)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue // 示例目录是平铺的，不处理子目录
		}
		data, ferr := os.ReadFile(filepath.Join(src, e.Name()))
		if ferr != nil {
			t.Fatalf("读取 %s 失败: %v", e.Name(), ferr)
		}
		if werr := os.WriteFile(filepath.Join(dst, e.Name()), data, 0o644); werr != nil {
			t.Fatalf("写入 %s 失败: %v", e.Name(), werr)
		}
	}
	return repo
}

// TestSourceOptimizationMetricsIndependentOfCandidatePollution 是本文件的核心用例。
func TestSourceOptimizationMetricsIndependentOfCandidatePollution(t *testing.T) {
	requireNodeBinary(t)
	repo := realJSDemoRepo(t)

	stub := patchStubWith(t, "sumChunkSync", sumChunkPatch)
	t.Cleanup(stub.Close)
	resolver := llm.NewGateway(map[string]llm.Config{llm.RoleDefault: {
		BaseURL: stub.URL + "/v1", APIKey: "stub", Model: "stub", APIFormat: llm.FormatOpenAI,
	}})

	// 任务原始配置：workers=4（这正是 js-demo 慢的那个配置，与 workers=1 相差约 20 倍）。
	baseCfg := map[string]interface{}{
		"workers": 4, "size": 100000, "rounds": 1, "mode_flag": "--mode",
	}

	// runOnce 跑一次源码优化，返回源码候选的 latency_ms。
	// polluted=true 时先模拟「跑了 3 个参数候选且不回滚配置」——这正是历史真实行为。
	runOnce := func(polluted bool) float64 {
		t.Helper()
		actx := jsDemoContext(repo)
		actx.TaskID = "task-config-isolation"
		actx.Configuration = adapter.CloneConfiguration(baseCfg)

		ad := jsadapter.New()
		if polluted {
			for _, cfg := range []map[string]interface{}{
				{"workers": 1},
				{"workers": 2},
				{"workers": 1, "uv_threadpool_size": 8},
			} {
				if _, err := ad.ApplyConfiguration(actx, cfg); err != nil {
					t.Fatalf("模拟候选配置失败: %v", err)
				}
			}
			// 前提校验：污染确实发生了（否则这个用例什么也没证明）。
			if diffs := adapter.DiffConfiguration(baseCfg, actx.Configuration); len(diffs) == 0 {
				t.Fatalf("模拟污染失败：actx.Configuration 与原始配置相同")
			}
		}

		r := agent.New(resolver, ad, benchmark.NewEngineWithRounds(2), benchmark.Workload{},
			benchmark.RunSpec{TaskID: "task-config-isolation", ProgramID: "js-demo"}, admissioninput.SourceContract())
		r.SetTaskID("task-config-isolation")
		var events []string
		r.SetObserver(func(e optimizer.Event) { events = append(events, e.Message) })

		cm := optimizer.NewCandidateManager()
		var evals []*optimizer.EvaluatedCandidate
		// ★ 传 baseCfg 作为基线配置：无论 actx 当前被改成什么，源码压测都必须用它。
		err := r.RunSourceOptimization(context.Background(),
			&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 1},
			map[string]float64{"latency_ms": 20}, nil,
			adapter.CloneConfiguration(baseCfg), actx, cm, &evals, benchmark.EvalModeOnce)
		if err != nil {
			t.Fatalf("源码优化失败（polluted=%v）: %v", polluted, err)
		}
		if len(evals) != 1 {
			t.Fatalf("应产出 1 个源码候选，实际 %d", len(evals))
		}
		// 第 3 层断言的事件必须在场：说明压测口径确实校验过。
		assertEventContains(t, events, "压测口径校验通过")
		return evals[0].Evaluation.Metrics["latency_ms"]
	}

	// 交替各跑 3 次取中位数。
	//
	// 为什么不是各跑一次：这个指标是「起 4 个 worker 的墙钟延迟」，对机器负载非常敏感。
	// 全量测试里并行跑着 docker 用例时，单次采样能漂 50% 以上 —— 那是噪声，不是污染。
	// 交替（A、B、A、B…）而不是先跑完 A 再跑 B，是为了让负载漂移同时作用在两侧。
	var m1s, m2s []float64
	for i := 0; i < 3; i++ {
		m1s = append(m1s, runOnce(false)) // 情况 A：只跑源码优化
		m2s = append(m2s, runOnce(true))  // 情况 B：先跑过 3 个参数候选
	}
	m1, m2 := medianFloat(m1s), medianFloat(m2s)
	t.Logf("M1（无污染）样本=%v 中位数=%.4f ms", m1s, m1)
	t.Logf("M2（先跑过候选）样本=%v 中位数=%.4f ms", m2s, m2)

	denom := math.Max(m1, m2)
	if denom <= 0 {
		t.Fatalf("指标异常：M1=%.4f M2=%.4f", m1, m2)
	}
	// 说明：本用例的**主判据**其实是第 3 层断言（配置不一致时 RunSourceOptimization 直接
	// 返回错误，用例随即失败），它是确定性的、不受机器负载影响。下面这条数值比较是
	// 第二道防线：万一有人把断言删了，指标上的量级差异（污染时约 95%）仍然能被抓住。
	rel := math.Abs(m1-m2) / denom
	if rel > 0.3 {
		t.Fatalf("源码候选指标被候选配置污染了：M1=%.4f ms，M2=%.4f ms，相对差 %.1f%%（阈值 30%%）。"+
			"源码优化的压测口径必须与基线逐字段相同，否则「收益」里混进了配置差异", m1, m2, rel*100)
	}
}

// recordingAdapter 记录每次 ApplyConfiguration 时**看到的** ctx.Configuration，
// 用于验证「每个候选都从原始配置出发」。
type recordingAdapter struct {
	adapter.Adapter
	seen []map[string]interface{}
}

// Describe 返回空 Manifest（理由同 flakyAdapter：接口方法必须显式实现，见 DEC-014）。
func (a *recordingAdapter) Describe() *adapter.Manifest { return &adapter.Manifest{} }

func (a *recordingAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	// 复制一份快照：ctx.Configuration 之后会被换成新 map，直接存引用会读到后续状态。
	a.seen = append(a.seen, adapter.CloneConfiguration(ctx.Configuration))
	// 与真实适配器一致：走统一合并入口（这样「基座」的差异才会体现在最终状态上）。
	adapter.ApplyConfig(ctx, cfg)
	return adapter.NewSuccessResult(), nil
}

// TestApplyCandidateConfigStartsFromBaseline 守住第 2 层里候选循环那一行。
//
// 这一行的存在意义：候选 B 没写 workers，它必须继承**程序的原始 workers**，
// 而不是候选 A 改过的 workers。少了它，「未指定的参数保持程序当前值」会退化成
// 「保持上一个候选的值」，而报告上看不出任何异常。
func TestApplyCandidateConfigStartsFromBaseline(t *testing.T) {
	base := map[string]interface{}{"workers": 4, "size": 1000}
	actx := &adapter.Context{Configuration: adapter.CloneConfiguration(base)}
	rec := &recordingAdapter{}

	if _, err := agent.ApplyCandidateConfig(rec, actx, base, map[string]interface{}{"workers": 1}); err != nil {
		t.Fatalf("应用候选 1 失败: %v", err)
	}
	if _, err := agent.ApplyCandidateConfig(rec, actx, base, map[string]interface{}{"size": 2000}); err != nil {
		t.Fatalf("应用候选 2 失败: %v", err)
	}

	if len(rec.seen) != 2 {
		t.Fatalf("应有 2 次应用，实际 %d", len(rec.seen))
	}
	// 候选 2 看到的基座：workers 必须是 4（原始值），不能是候选 1 写进去的 1。
	if got := rec.seen[1]["workers"]; got != 4 {
		t.Fatalf("候选 2 的基座被候选 1 污染了：workers=%v（应为原始值 4）", got)
	}
	if got := rec.seen[1]["size"]; got != 1000 {
		t.Fatalf("候选 2 的基座应含原始 size=1000，实际 %v", got)
	}
	// 最终上下文 = 原始配置 + 候选 2。
	if got := actx.Configuration["workers"]; got != 4 {
		t.Fatalf("最终配置应保持原始 workers=4，实际 %v", got)
	}
	if got := actx.Configuration["size"]; got != 2000 {
		t.Fatalf("最终配置应含候选 2 的 size=2000，实际 %v", got)
	}
}

// medianFloat 返回中位数（空集合返回 0）。
func medianFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	return sorted[len(sorted)/2]
}
