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

// TestUnprobeableKeysAreDocumented 钉住「例外必须写理由」。
//
// 探测覆盖不到的键必须显式列出并说明原因 —— 否则「探测覆盖面」这件事会随着代码演化
// 悄悄缩小，而没有任何断言会红。
func TestUnprobeableKeysAreDocumented(t *testing.T) {
	if len(unprobeableKeys) == 0 {
		t.Fatal("例外清单被清空了？若探测真的覆盖了它们，请删掉本测试并说明")
	}
	for _, e := range unprobeableKeys {
		if strings.TrimSpace(e.reason) == "" {
			t.Fatalf("例外 %q 没写理由（例外清单的价值全在理由上）", e.key)
		}
	}
	// 例外里明确「不进自报」的键，必须真的不在自报里。
	a := New()
	keys := strings.Join(a.injectedKeys(), ",")
	if strings.Contains(keys, "command") {
		t.Fatalf("command 不该进自报（js 不读它），实际 %v", a.injectedKeys())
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
	// 用源码扫描兜底：每个探测键都应在 run.go / project.go 里被 config* 读取。
	reads := configReadIdents(t, "run.go", "project.go")
	for key := range probeValues {
		ident := identOfKey(key)
		if ident == "" {
			t.Fatalf("探测键 %q 找不到对应常量标识符（配置常量改名了？）", key)
		}
		if !reads[ident] {
			t.Fatalf("探测键 %q（%s）在运行路径里没有被读取过 —— 它不该在探测表里", key, ident)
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
	default:
		return ""
	}
}
