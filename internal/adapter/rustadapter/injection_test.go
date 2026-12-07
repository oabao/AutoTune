package rustadapter

// 本文件是 N45-j 在 Rust 上的验收（形状与 js 一致，但覆盖率更高 —— 构建器都收 cfg）。

import (
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// TestProbeDistinguishesInjection 硬约束 ①：探测必须能说「不」（经**生产路径**）。
//
// 走 `injectedKeysFrom` 而不是 `probeInjectedKeys`：后者是 helper，变异它不会红，
// 只有经生产路径喂诱饵键才能抓住「直接返回全部候选」的假实现（js 那边实测过）。
func TestProbeDistinguishesInjection(t *testing.T) {
	a := New()
	got := a.injectedKeysFrom([]string{ParamRayonThreads, "__probe_never_injected__"})
	joined := strings.Join(got, ",")
	if strings.Contains(joined, "__probe_never_injected__") {
		t.Fatalf("探测把「绝不会被注入」的键报成已注入（多报）：%v", got)
	}
	if !strings.Contains(joined, ParamRayonThreads) {
		t.Fatalf("探测漏掉了确实会被注入的键 %q：%v", ParamRayonThreads, got)
	}
}

// TestProbeIsPerKey 硬约束 ②：单独探测，互不带入。
func TestProbeIsPerKey(t *testing.T) {
	a := New()
	only := strings.Join(a.injectedKeysFrom([]string{ParamRayonThreads}), ",")
	if strings.Contains(only, ParamTokioWorkerThreads) {
		t.Fatalf("只设 rayon_threads 却把 tokio_worker_threads 也算成注入：%s", only)
	}
}

// TestInjectedKeysAreIdempotent 硬约束 ③：不依赖 map 迭代顺序。
func TestInjectedKeysAreIdempotent(t *testing.T) {
	a := New()
	first := strings.Join(a.injectedKeys(), ",")
	for i := 0; i < 5; i++ {
		if got := strings.Join(a.injectedKeys(), ","); got != first {
			t.Fatalf("自报清单不稳定（第 %d 次）：%q vs %q", i, got, first)
		}
	}
}

// TestInjectedCoversEveryDeclaredKey 硬约束 ④：声明键必须全覆盖（少报最疼）。
func TestInjectedCoversEveryDeclaredKey(t *testing.T) {
	a := New()
	covered := map[string]bool{}
	for _, k := range a.injectedKeys() {
		covered[k] = true
	}
	for _, schema := range parameterSchemas() {
		if !covered[schema.Name] {
			t.Fatalf("声明的可调参数 %q 不在自报里（少报 ⇒ 候选会被误跳过）\n自报：%v", schema.Name, a.injectedKeys())
		}
	}
	for _, dim := range loadDimensions() {
		if !covered[dim.Name] {
			t.Fatalf("声明的负载维度 %q 不在自报里", dim.Name)
		}
	}
}

// TestUnprobeableKeysAreInReportOrExplicitlyNot 例外清单三个方向 + 防空转。
func TestUnprobeableKeysAreInReportOrExplicitlyNot(t *testing.T) {
	a := New()
	in := map[string]bool{}
	for _, k := range a.injectedKeys() {
		in[k] = true
	}
	if len(unprobeableKeys) == 0 {
		t.Fatal("例外清单被清空？若探测真覆盖了它们，请删掉本测试并说明")
	}
	var yes, no int
	for _, e := range unprobeableKeys {
		if strings.TrimSpace(e.reason) == "" {
			t.Fatalf("例外 %q 没写理由", e.key)
		}
		if e.inReport {
			yes++
			if !in[e.key] {
				t.Fatalf("例外 %q 标记 inReport:true 但不在自报里（少报 ⇒ 用户手写该键会被误判成未注入）", e.key)
			}
		} else {
			no++
			if in[e.key] {
				t.Fatalf("例外 %q 标记 inReport:false 却在自报里（多报 ⇒ 假确认）", e.key)
			}
		}
	}
	if yes == 0 || no == 0 {
		t.Fatalf("例外清单必须同时含 true/false 样本，实际 %d/%d", yes, no)
	}
}

// TestProbeTableCoversEverySchemaKey 同源守卫：声明键必须落在「可探测 ∪ 例外」。
func TestProbeTableCoversEverySchemaKey(t *testing.T) {
	unprobeable := map[string]bool{}
	for _, e := range unprobeableKeys {
		if e.inReport {
			unprobeable[e.key] = true
		}
	}
	for _, schema := range parameterSchemas() {
		if _, ok := probeValues[schema.Name]; ok {
			continue
		}
		if unprobeable[schema.Name] {
			continue
		}
		t.Fatalf("声明的可调参数 %q 既不在探测表、也不在例外清单里（探测永远看不到它 ⇒ 少报）", schema.Name)
	}
	// 反向：探测表里每个键都必须在**构建器源码**里被读取过（防「多报」的另一种形态）。
	reads := lookupNames(t, "parameters.go", "build.go")
	for key := range probeValues {
		ident := identOfKey(key)
		if ident == "" {
			t.Fatalf("探测键 %q 找不到常量标识符（常量改名了？）", key)
		}
		if !reads[ident] {
			t.Fatalf("探测键 %q（%s）在构建器源码里没有被 lookup 读取过 —— 它不该在探测表里", key, ident)
		}
	}
}

// TestRealApplyReportsInjection 生产者连着：真实 apply 结果能接上平台判定。
func TestRealApplyReportsInjection(t *testing.T) {
	a := New()
	// 无 Cargo.toml 的临时目录：profile 为空 ⇒ 不写文件，仍应成功并自报。
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{ParamRayonThreads: 4})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("apply 应成功，实际 %+v err=%v", res, err)
	}
	if !res.Injected.Reported {
		t.Fatal("必须自报（否则「声明了却不注入」不可见）")
	}
	report := adapter.ReconcileInjectedParams([]string{ParamRayonThreads, "__never__"}, res.Injected, "rust-adapter")
	code, ok := report.Cause()
	if !ok || code != adapter.SkipCauseParamAcceptedButIgnored {
		t.Fatalf("未被消费的键必须产生 PARAM_ACCEPTED_BUT_IGNORED，实际 (%q,%v)", code, ok)
	}
}

// lookupNames 扫源码里 `lookupInt(cfg, <ident>)` / `lookupString` / `lookupBool` /
// `configString(cfg, <ident>, …)` 的标识符。
func lookupNames(t *testing.T, files ...string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	markers := []string{"lookupInt(cfg, ", "lookupString(cfg, ", "lookupBool(cfg, ", "configString(cfg, "}
	for _, f := range files {
		blob, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", f, err)
		}
		src := string(blob)
		for _, m := range markers {
			for i := 0; ; {
				idx := strings.Index(src[i:], m)
				if idx < 0 {
					break
				}
				start := i + idx + len(m)
				end := strings.IndexAny(src[start:], ",)")
				if end < 0 {
					break
				}
				ident := strings.TrimSpace(src[start : start+end])
				if ident != "" && !strings.ContainsAny(ident, " \"") {
					out[ident] = true
				}
				i = start + end
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("没扫到任何 lookup 读取 —— 守卫会永远绿")
	}
	return out
}

// identOfKey 把配置键映射回常量标识符（守卫两侧的桥，完备性由反向断言强制）。
func identOfKey(key string) string {
	switch key {
	case ParamOptLevel:
		return "ParamOptLevel"
	case ParamLTO:
		return "ParamLTO"
	case ParamCodegenUnits:
		return "ParamCodegenUnits"
	case ParamPanic:
		return "ParamPanic"
	case ParamStrip:
		return "ParamStrip"
	case ParamIncremental:
		return "ParamIncremental"
	case ParamTargetCPU:
		return "ParamTargetCPU"
	case ParamTargetFeatures:
		return "ParamTargetFeatures"
	case ParamJobs:
		return "ParamJobs"
	case ParamRayonThreads:
		return "ParamRayonThreads"
	case ParamTokioWorkerThreads:
		return "ParamTokioWorkerThreads"
	case ParamMallocArenaMax:
		return "ParamMallocArenaMax"
	case ParamWorkers:
		return "ParamWorkers"
	case ParamSize:
		return "ParamSize"
	case ParamIterations:
		return "ParamIterations"
	default:
		return ""
	}
}

// TestFailurePathDoesNotReport 钉住「失败路径不带自报」的语义。
//
// # 为什么这条必须有（团队负责人要求：认可的判断要变成断言）
//
// `ApplyConfiguration` 在「写 Cargo.toml 失败」时返回 FAILED。那种情况下配置**没有落地**，
// 「哪些键会被消费」这个问题没有意义 ⇒ 不带自报（`Reported=false`），平台也就不会去判
// `requested ⊆ injected`。
//
// 若将来有人「顺手」在失败路径也带上自报，就会造出「配置没落地、但平台以为键被消费了」
// 的假确认 —— 比不报更糟。
//
// ★ 断言的是 `Reported == false`，**不是**「Injected 为零值」：
// `Reported` 是语义位（「有没有自报能力/有没有自报」），零值是实现细节。
// 断言零值会把「以后加个字段」变成误报（同「有没有 vs 值是什么」那条纪律）。
func TestFailurePathDoesNotReport(t *testing.T) {
	a := New()
	// 空 workDir + 带 profile 键 ⇒ 找不到 Cargo.toml ⇒ 写失败分支。
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{ParamOptLevel: "3"})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("写入失败时必须返回 FAILED，实际 %+v", res)
	}
	if res.Injected.Reported {
		t.Fatalf("失败路径**不得**自报（配置未落地 ⇒「哪些键被消费」没有意义 ⇒ 平台不该判），实际 %+v", res.Injected)
	}
}

// TestCoverageLowerBound 给「可探测比例」加下界（防例外清单单向增长）。
//
// 例外清单只增不减是这个机制最可能的腐化方式：某个键因为重构变得不可探测时，
// 顺手挪进例外清单**不会有任何断言变红**。这条下界把「悄悄退化」变成红灯。
//
// 实测覆盖：15/16 可探测（1 条例外：bin_name）。下界取 80%（16×0.8=12.8 ⇒ 至少 13 个）。
func TestCoverageLowerBound(t *testing.T) {
	total := len(parameterSchemas()) + len(loadDimensions())
	probeable := 0
	for _, schema := range parameterSchemas() {
		if _, ok := probeValues[schema.Name]; ok {
			probeable++
		}
	}
	for _, dim := range loadDimensions() {
		if _, ok := probeValues[dim.Name]; ok {
			probeable++
		}
	}
	if total == 0 {
		t.Fatal("没有声明键？先确认 parameterSchemas/loadDimensions 是否还在")
	}
	ratio := float64(probeable) / float64(total)
	t.Logf("可探测覆盖：%d/%d = %.0f%%（例外 %d 条）", probeable, total, ratio*100, len(unprobeableKeys))
	if probeable < int(float64(total)*0.8) && ratio < 0.8 {
		t.Fatalf("可探测比例跌到 %.0f%%（%d/%d），低于 80%% 下界：\\n"+
			"这通常意味着某个键**从可探测退化成例外**了。请确认那是必要的（例如构建器新增了工程上下文依赖），"+
			"若只是把键挪进例外清单来「让它过」，应该修探测而不是改下界", ratio*100, probeable, total)
	}
}

// TestKeysInBothEnvAndArgsDetectedIfEitherChanges 证明「两处任一变化即算」。
//
// # 为什么这条必须有（团队负责人要求）
//
// `workers` / `size` / `iterations` 同时出现在**运行时环境变量**与**命令行参数**里。
// 若探测实现成「两处都必须变化才算注入」，这类键会**全部漏报**（少报，最疼的方向）。
//
// ★ Rust 没有「只进 args 不进 env」的键，所以两侧各用一次**单独**演示：
//
//	env 侧单独充分：`rayon_threads` 只进 env ⇒ 必须被判注入
//	args 侧单独充分：直接比较 `workloadArgs` 的产出（`size` 确实改变它）
//
// 两者合起来等价于「任一变化即算」—— 因为 `joinedInjection` 把两处**拼接**后比较，
// 任何一处不同都会让整体不同。
func TestKeysInBothEnvAndArgsDetectedIfEitherChanges(t *testing.T) {
	a := New()

	// env 侧单独充分：rayon_threads 只在 runtimeEnvironment 里出现。
	if got := strings.Join(runtimeEnvironment(map[string]interface{}{ParamRayonThreads: 4}), ","); got == "" {
		t.Fatal("前置条件变了：rayon_threads 不再进 env")
	}
	if !contains(a.injectedKeys(), ParamRayonThreads) {
		t.Fatal("只进 env 的键必须被判注入（否则 env 侧没被纳入比较）")
	}

	// args 侧单独充分：size 确实改变 workloadArgs 的产出。
	argsWith := strings.Join(workloadArgs(map[string]interface{}{ParamSize: 1000}, "bench"), " ")
	argsBase := strings.Join(workloadArgs(nil, "bench"), " ")
	if argsWith == argsBase {
		t.Fatal("前置条件变了：size 不再影响 workloadArgs")
	}
	// 而完整探测也必须判它注入（证明 args 的变化被纳入比较）。
	if !contains(a.injectedKeys(), ParamSize) {
		t.Fatal("同时进 env 与 args 的键必须被判注入（任一变化即算）")
	}
	for _, key := range []string{ParamWorkers, ParamIterations} {
		if !contains(a.injectedKeys(), key) {
			t.Fatalf("同时进 env 与 args 的键 %q 必须被判注入", key)
		}
	}
}

func contains(keys []string, want string) bool {
	for _, k := range keys {
		if k == want {
			return true
		}
	}
	return false
}
