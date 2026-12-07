package csharpadapter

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
