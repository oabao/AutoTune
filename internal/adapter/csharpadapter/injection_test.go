package csharpadapter

// 本文件是 N45-j 在 Rust 上的验收（形状与 js 一致，但覆盖率更高 —— 构建器都收 cfg）。

import (
	"os"
	"path/filepath"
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
	got := a.injectedKeysFrom([]string{ParamGCServer, "__probe_never_injected__"})
	joined := strings.Join(got, ",")
	if strings.Contains(joined, "__probe_never_injected__") {
		t.Fatalf("探测把「绝不会被注入」的键报成已注入（多报）：%v", got)
	}
	if !strings.Contains(joined, ParamGCServer) {
		t.Fatalf("探测漏掉了确实会被注入的键 %q：%v", ParamGCServer, got)
	}
}

// TestProbeIsPerKey 硬约束 ②：单独探测，互不带入。
func TestProbeIsPerKey(t *testing.T) {
	a := New()
	only := strings.Join(a.injectedKeysFrom([]string{ParamGCServer}), ",")
	if strings.Contains(only, ParamGCConcurrent) {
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
	// 本包**没有** inReport:true 的例外（探测覆盖了全部声明键，含构建维度）——
	// 所以这里只要求清单非空；「声明键必须进自报」由 TestInjectedCoversEveryDeclaredKey 负责。
	// （js 那边的例外清单同时有两种样本，那边保留更强的断言。）
	_ = yes
	if no == 0 {
		t.Fatalf("本包应至少有一条 inReport:false 的留痕例外（command），实际 0")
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
	reads := lookupNames(t, "parameters.go")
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
		map[string]interface{}{ParamGCServer: 4})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("apply 应成功，实际 %+v err=%v", res, err)
	}
	if !res.Injected.Reported {
		t.Fatal("必须自报（否则「声明了却不注入」不可见）")
	}
	report := adapter.ReconcileInjectedParams([]string{ParamGCServer, "__never__"}, res.Injected, "csharp-adapter")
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
	markers := []string{"lookupInt(cfg, ", "lookupString(cfg, ", "lookupBool(cfg, ",
		"configString(cfg, ", "configBool(cfg, "}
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
	m := map[string]string{
		ParamGCServer: "ParamGCServer", ParamGCConcurrent: "ParamGCConcurrent",
		ParamGCRetainVM: "ParamGCRetainVM", ParamGCHeapHardLimitMB: "ParamGCHeapHardLimitMB",
		ParamGCHeapCount: "ParamGCHeapCount", ParamTieredCompilation: "ParamTieredCompilation",
		ParamTieredPGO: "ParamTieredPGO", ParamThreadPoolMinThreads: "ParamThreadPoolMinThreads",
		ParamThreadPoolMaxThreads: "ParamThreadPoolMaxThreads",
		ParamInvariantGlobalization: "ParamInvariantGlobalization",
		ParamConfiguration: "ParamConfiguration", ParamSelfContained: "ParamSelfContained",
		ParamRuntimeIdentifier: "ParamRuntimeIdentifier", ParamPublishReadyToRun: "ParamPublishReadyToRun",
		ParamReadyToRun: "ParamReadyToRun", ParamWorkers: "ParamWorkers",
		ParamSize: "ParamSize", ParamIterations: "ParamIterations",
	}
	return m[key]
}

// TestFailurePathDoesNotReport 钉住「失败路径不带自报」（团队负责人要求把认可的判断变成断言）。
//
// 写 runtimeconfig.json 失败时配置**没有落地** ⇒「哪些键会被消费」没有意义 ⇒ `Reported=false`
// ⇒ 平台不会判 `requested ⊆ injected`。若将来有人在失败路径也带自报，就会造出
// 「配置没落地、平台却以为键被消费了」的假确认。
//
// ★ 断言 `Reported == false`，**不断言零值**：`Reported` 是语义位，零值是实现细节。
func TestFailurePathDoesNotReport(t *testing.T) {
	dir := t.TempDir()
	// 夹具：一个**不可读**的 runtimeconfig.json ⇒ `writeRuntimeConfig` 里 os.ReadFile 失败
	// ⇒ 走「固化 runtimeconfig.json 失败」分支。
	//
	// 为什么不用「非法 JSON」：`mergeRuntimeConfig` 对不完整 JSON 是容错的（实测返回 SUCCESS），
	// 那会让本用例变成测另一个行为。不可读文件是稳定的失败触发点。
	// outputDirOf 的默认产物目录是 <buildDir>/bin/rsi-publish，不是 ctx.WorkDir 本身。
	outDir := filepath.Join(dir, "bin", "rsi-publish")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("准备夹具失败: %v", err)
	}
	rc := filepath.Join(outDir, "Demo.runtimeconfig.json")
	if err := os.WriteFile(rc, []byte(`{"runtimeOptions":{"tfm":"net8.0"}}`), 0o644); err != nil {
		t.Fatalf("准备夹具失败: %v", err)
	}
	if err := os.Chmod(rc, 0o000); err != nil {
		t.Fatalf("准备夹具失败: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(rc, 0o644) })
	a := New()
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: dir},
		map[string]interface{}{ParamGCServer: true})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("写入失败时必须返回 FAILED，实际 %+v", res)
	}
	if res.Injected.Reported {
		t.Fatalf("失败路径**不得**自报，实际 %+v", res.Injected)
	}
}

// TestCoverageLowerBound 给可探测比例加下界（例外清单只增不减是最可能的腐化方式）。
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
		t.Fatal("没有声明键？")
	}
	ratio := float64(probeable) / float64(total)
	t.Logf("可探测覆盖：%d/%d = %.0f%%（例外 %d 条）", probeable, total, ratio*100, len(unprobeableKeys))
	if ratio < 0.8 {
		t.Fatalf("可探测比例跌到 %.0f%%（%d/%d），低于 80%% 下界：通常意味着某个键从可探测退化成例外了", ratio*100, probeable, total)
	}
}

// TestKeysInBothEnvAndArgsDetectedIfEitherChanges 证明「两处任一变化即算」。
//
// 若实现成「两处都必须变化才算」，同时进 env 与 args 的键会全部漏报。
func TestKeysInBothEnvAndArgsDetectedIfEitherChanges(t *testing.T) {
	a := New()
	for _, key := range []string{ParamWorkers, ParamSize, ParamIterations} {
		if !containsKey(a.injectedKeys(), key) {
			t.Fatalf("同时进 env 与 args 的键 %q 必须被判注入（任一变化即算）", key)
		}
	}
	// 前置条件：这类键确实在 args 里。
	withArgs := strings.Join(workloadArgs(map[string]interface{}{ParamWorkers: 4}, "bench"), " ")
	if withArgs == strings.Join(workloadArgs(nil, "bench"), " ") {
		t.Fatal("前置条件变了：workers 不再影响 workloadArgs")
	}
}

func containsKey(keys []string, want string) bool {
	for _, k := range keys {
		if k == want {
			return true
		}
	}
	return false
}
