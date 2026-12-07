package jsadapter

// 本文件是 N45-j 在 JS/TS 上的验收。
//
// 这里的守卫比 goadapter 的「共用映射表」更重，因为 js 没有一张现成的表：注入分两处、
// 且由**值**驱动条件化（值非法 / 为 0 / 布尔 false ⇒ 对应 flag 或 env 不出现）。
//
// 四条硬约束（团队负责人点名，缺一条就会造出「永远返回全部键」或「永远返回空」的假守卫）：
//
//	① 探测必须**能区分**注入与不注入（喂一个绝不会被注入的键 ⇒ 必须不在结果里）
//	② 每个键单独探测，不能被别的键「带进去」（NODE_OPTIONS 是拼接的，这是 js 特有风险）
//	③ 幂等（同一现场调两次，结果相同 —— 不依赖 map 迭代顺序）
//	④ 对照：用探针值构造的 config，`Covers(全部声明键)` 为空

import (
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// TestProbeDistinguishesInjection 是硬约束 ①：探测必须能说「不」。
//
// 没有这条，「直接返回 schema 全部键」的假实现也能通过全部其它断言 ——
// 而那正是「多报」方向的缺陷（平台据此认为键被消费，其实没有）。
func TestProbeDistinguishesInjection(t *testing.T) {
	// ★ 必须走**生产路径**（`injectedKeysFrom`，`injectedKeys()` 就是它的调用者）。
	// 早先这个用例直接调 `probeInjectedKeys`，于是「把探测换成 return 全部候选」的假实现
	// **照样全绿**（实测过）—— 那正是这条硬约束要防的东西。
	a := New()
	got := a.injectedKeysFrom([]string{paramWorkers, "__probe_never_injected__"})
	joined := strings.Join(got, ",")
	if strings.Contains(joined, "__probe_never_injected__") {
		t.Fatalf("探测把「绝不会被注入」的键报成已注入（多报）：%v", got)
	}
	if !strings.Contains(joined, paramWorkers) {
		t.Fatalf("探测漏掉了确实会被注入的键 %q：%v", paramWorkers, got)
	}
}

// TestProbeIsPerKey 是硬约束 ②：单独探测，互不带入。
func TestProbeIsPerKey(t *testing.T) {
	// 只设 workers：uv_threadpool_size 不该因此被报成已注入。
	only := probeInjectedKeys([]string{paramWorkers})
	if strings.Contains(strings.Join(only, ","), paramUVThreadpoolSize) {
		t.Fatalf("只设 %q 却把 %q 也算成注入（被带进去了）：%v", paramWorkers, paramUVThreadpoolSize, only)
	}
}

// TestInjectedKeysAreIdempotent 是硬约束 ③。
func TestInjectedKeysAreIdempotent(t *testing.T) {
	a := New()
	first := strings.Join(a.injectedKeys(), ",")
	for i := 0; i < 5; i++ {
		if got := strings.Join(a.injectedKeys(), ","); got != first {
			t.Fatalf("自报清单不稳定（第 %d 次）：%q vs %q", i, got, first)
		}
	}
}

// TestInjectedCoversEveryDeclaredKey 是硬约束 ④（对照组）。
//
// 每个**声明过的**可调参数都必须出现在自报里 —— 否则候选改它时，平台会判
// `PARAM_ACCEPTED_BUT_IGNORED` 并跳过这个候选（少报，最疼的那个方向）。
func TestInjectedCoversEveryDeclaredKey(t *testing.T) {
	a := New()
	keys := a.injectedKeys()
	covered := make(map[string]bool, len(keys))
	for _, k := range keys {
		covered[k] = true
	}
	for _, schema := range parameterSchemas() {
		if !covered[schema.Name] {
			t.Fatalf("声明的可调参数 %q 不在自报里（少报 ⇒ 候选会被误跳过）\n自报：%v", schema.Name, keys)
		}
	}
	for _, dim := range loadDimensions() {
		if !covered[dim.Name] {
			t.Fatalf("声明的负载维度 %q 不在自报里\n自报：%v", dim.Name, keys)
		}
	}
}

// TestRealApplyResultFeedsPlatformCheck 是「生产者真的连着」的端到端一段。
func TestRealApplyResultFeedsPlatformCheck(t *testing.T) {
	a := New()
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{paramWorkers: 4})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("apply 应成功，实际 %+v err=%v", res, err)
	}
	if !res.Injected.Reported {
		t.Fatal("必须自报注入清单（否则「声明了却不注入」永远不可见）")
	}
	// 全覆盖 ⇒ 不产生结论。
	if report := adapter.ReconcileInjectedParams([]string{paramWorkers, paramMaxOldSpaceSize},
		res.Injected, "js-adapter"); len(report.Unconfirmed()) != 0 {
		t.Fatalf("声明的键都被消费，不该有未确认结论：%+v", report.Findings)
	}
	// 不消费的键 ⇒ 差集 ⇒ 该码出现。
	report := adapter.ReconcileInjectedParams([]string{"__never_injected__"}, res.Injected, "js-adapter")
	if code, ok := report.Cause(); !ok || code != adapter.SkipCauseParamAcceptedButIgnored {
		t.Fatalf("未被消费的键必须产生 PARAM_ACCEPTED_BUT_IGNORED，实际 (%q,%v)", code, ok)
	}
}

// TestUnprobeableKeysAreInReportOrExplicitlyNot 钉住例外清单的**两个方向 + 理由**。
//
// # 为什么这条必须存在（团队负责人的变异抓到的缺口）
//
// 他把 `injectedKeysFrom` 里「把例外键补进自报」那段删掉，**三条探测用例全绿** ——
// 因为 `TestProbeTableCoversEverySchemaKey` 覆盖的是「**能被探测的**键全覆盖」，
// 而例外键恰恰不在探测表里，天然管不到它们。
//
// 于是 7 个 `inReport:true` 的键会从自报里消失 ⇒ 平台以为它们没被注入 ⇒ 用户手写
// ContextConfig 里设了 `entry` / `ts_target` 会被误判成 `PARAM_ACCEPTED_BUT_IGNORED`
// —— **好配置被跳过**（少报方向，也是本项最疼的方向）。
//
// 探测侧与例外侧必须各有一条反向断言，否则一侧失效时另一侧兜不住：
//
//	探测侧：诱饵键 ⇒ 必须**不**在自报里（TestProbeDistinguishesInjection）
//	例外侧：例外键 ⇒ 必须**在**自报里（本用例）
func TestUnprobeableKeysAreInReportOrExplicitlyNot(t *testing.T) {
	a := New()
	keys := a.injectedKeys()
	in := make(map[string]bool, len(keys))
	for _, k := range keys {
		in[k] = true
	}

	if len(unprobeableKeys) == 0 {
		t.Fatal("例外清单被清空了？若探测真的覆盖了它们，请删掉本测试并说明")
	}
	var reportTrue, reportFalse int
	for _, e := range unprobeableKeys {
		// ③ 理由必须非空：这份清单的全部价值就是「为什么它例外」。
		if strings.TrimSpace(e.reason) == "" {
			t.Fatalf("例外 %q 没写理由（空理由等于「我不知道为什么，但它例外」）", e.key)
		}
		switch {
		case e.inReport:
			reportTrue++
			// ① inReport:true ⇒ 必须在自报里（少报方向的守卫）。
			if !in[e.key] {
				t.Fatalf("例外 %q 标记为 inReport:true，但不在自报里（少报 ⇒ 用户手写该键会被误判成未注入而跳过）\n自报：%v", e.key, keys)
			}
		default:
			reportFalse++
			// ② inReport:false ⇒ 必须不在（多报方向的守卫；同时防「忽略 inReport 字段」的实现）。
			if in[e.key] {
				t.Fatalf("例外 %q 标记为 inReport:false，却出现在自报里（多报 ⇒ 假确认）\n自报：%v", e.key, keys)
			}
		}
	}
	// 两个方向都必须有样本，否则这个用例可能只是空转。
	if reportTrue == 0 || reportFalse == 0 {
		t.Fatalf("例外清单必须同时含 inReport:true 与 false 的样本，实际 %d/%d", reportTrue, reportFalse)
	}
}

// TestProbeTableCoversEverySchemaKey 是同源守卫（结构约束那一层）。
//
// 探测表若漏了一个声明过的键，那个键就**永远探测不到** ⇒ 少报。
// 所以「声明过的键必须都在探测表里」是结构约束，与行为探测互补、不能互换。
func TestProbeTableCoversEverySchemaKey(t *testing.T) {
	// 声明过的键必须落在「可探测」或「已记理由的例外」之一 —— 两者都不落就是少报。
	unprobeable := make(map[string]bool, len(unprobeableKeys))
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
			continue // 已显式记理由（见 unprobeableKeys）
		}
		t.Fatalf("声明的可调参数 %q 既不在探测表、也不在例外清单里（探测永远看不到它 ⇒ 少报）", schema.Name)
	}
	// 反向：探测表里不该有连读取都没发生的键（多报的另一种形态）。
	// 用源码扫描兜底：每个探测键都应在生产源码里被 config* 读取。
	//
	// ★ N45-k 起分两组扫描：注入内容类键在 run.go / project.go 被读取，
	// 需要工程上下文类键在 build.go / source.go 被读取。**两组都必须扫**，
	// 只扫一组会让另一组的新探测键完全失去反向断言（守卫形同虚设）。
	readsRuntime := configReadIdents(t, "run.go", "project.go", "build.go", "source.go")
	for key := range probeValues {
		ident := identOfKey(key)
		if ident == "" {
			t.Fatalf("探测键 %q 找不到对应常量标识符（配置常量改名了？）", key)
		}
		if !readsRuntime[ident] {
			t.Fatalf("探测键 %q（%s）在生产源码里没有被读取过 —— 它不该在探测表里", key, ident)
		}
	}
}

// configReadIdents 扫源码里 `configInt|configString|configBool|configValue(ctx, <ident>)` 的标识符。
func configReadIdents(t *testing.T, files ...string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	markers := []string{"configInt(ctx, ", "configString(ctx, ", "configBool(ctx, ", "configValue(ctx, "}
	for _, f := range files {
		blob, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", f, err)
		}
		src := string(blob)
		for _, marker := range markers {
			for i := 0; ; {
				idx := strings.Index(src[i:], marker)
				if idx < 0 {
					break
				}
				start := i + idx + len(marker)
				end := strings.IndexByte(src[start:], ')')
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
		t.Fatal("没扫到任何 config* 读取 —— 守卫会永远绿")
	}
	return out
}

// identOfKey 把配置键映射回源码里的常量标识符。
//
// 与 cpp 的守卫同理：源码写标识符、自报写值，守卫两边的桥必须显式存在，
// 且它的完备性由 `TestProbeTableCoversEverySchemaKey` 的反向断言强制。
func identOfKey(key string) string {
	switch key {
	case paramMaxOldSpaceSize:
		return "paramMaxOldSpaceSize"
	case paramMaxSemiSpaceSize:
		return "paramMaxSemiSpaceSize"
	case paramGCInterval:
		return "paramGCInterval"
	case paramOptimizeForSize:
		return "paramOptimizeForSize"
	case paramJitless:
		return "paramJitless"
	case paramExposeGC:
		return "paramExposeGC"
	case paramWorkers:
		return "paramWorkers"
	case paramUVThreadpoolSize:
		return "paramUVThreadpoolSize"
	case paramSize:
		return "paramSize"
	case paramRounds:
		return "paramRounds"
	case paramModeFlag:
		return "paramModeFlag"
	case paramRunArgs:
		return "paramRunArgs"
	case paramBenchArgs:
		return "paramBenchArgs"
	case paramEntry:
		return "paramEntry"
	case paramSource:
		return "paramSource"
	case paramTSTarget:
		return "paramTSTarget"
	case paramBundle:
		return "paramBundle"
	case paramMinify:
		return "paramMinify"
	default:
		return ""
	}
}
