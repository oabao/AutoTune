package pyadapter

// 本文件是 N45-j 在 cpp 上的验收。
//
// Python 的可调面很小（`workers`）但负载维度多一个 `size`，两者都在 `runPyDemo` 里
// 拼进命令行。自报必须覆盖**声明键的并集**（schema ∪ loadDimensions），
// 否则候选改 `size` 时会被误判成未注入而跳过。

import (
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// TestInjectionIsReported 是主用例。
func TestInjectionIsReported(t *testing.T) {
	if got := parameterSchemas(); len(got) != 1 {
		t.Fatalf("前置条件变了：本包原本只有 1 个可调参数（workers），实际 %d 个", len(got))
	}

	a := New()
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{paramSize: 1000})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("apply 应成功，实际 %+v err=%v", res, err)
	}
	if !res.Injected.Reported {
		t.Fatal("必须自报（否则「没有可调参数」会被读成「没有注入」）")
	}
	// ★ 关键：注入必须是**声明键的并集**（schema 的 workers + 负载维度 size）。
	for _, key := range []string{paramWorkers, paramSize} {
		if missing := res.Injected.Covers([]string{key}); len(missing) != 0 {
			t.Fatalf("自报清单缺 %q（实际 %v）：没有可调参数不等于没有注入", key, res.Injected.Keys)
		}
	}
	// 反向：`command` 是 Reserved（平台会写），但**本适配器不消费它** ⇒ 不得列入自报。
	// 这条是「多报」方向的守卫，也是同源守卫第一次运行抓到的那处真实缺陷。
	if missing := res.Injected.Covers([]string{cfgKeyCommand}); len(missing) == 0 {
		t.Fatalf("command 不该进自报：cpp 的 sourcePath 硬编码路径、运行路径不读它（实际自报 %v）", res.Injected.Keys)
	}
}

// TestInjectionDetectsUnconsumedKey 是「生产者真的连着」的对照。
//
// 一个 cpp 不消费的键 ⇒ 差集 ⇒ 平台会判 `PARAM_ACCEPTED_BUT_IGNORED`。
// 这是本包唯一的真实价值（没有候选路径，只有用户手写 ContextConfig 会撞到）。
func TestInjectionDetectsUnconsumedKey(t *testing.T) {
	a := New()
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{paramSize: 1000})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	report := adapter.ReconcileInjectedParams([]string{paramSize, "gc_threads"}, res.Injected, "cpp-adapter")
	code, ok := report.Cause()
	if !ok || code != adapter.SkipCauseParamAcceptedButIgnored {
		t.Fatalf("未被消费的键必须产生 PARAM_ACCEPTED_BUT_IGNORED，实际 (%q,%v)", code, ok)
	}
	if !strings.Contains(report.Details(), "gc_threads") {
		t.Fatalf("明细必须点名该键：%s", report.Details())
	}
}

// knownConfigConsts 把源码里的**标识符**映射到它的字符串值。
//
// 守卫必须能回答「源码读的键」与「表里列的键」是不是同一批，而源码写的是常量名、
// 表里写的是值 —— 这里就是那座桥。
//
// ★ 它自己的完备性由守卫强制：源码里出现任何不在本表里的标识符 ⇒ 守卫直接红，
// 并提示「加进来，并决定它该不该进 injectedConfigKeys」。所以新增一个被读取的键
// **必须**同时回答那两个问题，不能只是编译通过。
var knownConfigConsts = map[string]string{
	"paramSize":    paramSize,
	"paramWorkers": paramWorkers,
}

// TestInjectedKeysMatchEveryConfigurationRead 是同源守卫。
//
// # 两个方向都强制（cpp 比 js 简单，因为这里没有「值驱动的条件注入」）
//
//	表 → 源码：`injectedConfigKeys` 里每个键，包内必须有 `Configuration[...]` 读取
//	源码 → 表：包内**任何** `Configuration[键]` 读取，键都必须在表里
//
// 反向强制在本包成立，因为读取处的条件只取决于**值**（`if ok`），与「这个键会不会被消费」
// 无关：只要提供了就会被消费。（js 那边有真正的值驱动条件注入，反向不成立 ——
// 见 jsadapter 的对应注释。）
func TestInjectedKeysMatchEveryConfigurationRead(t *testing.T) {
	idents := configurationReadIdents(t, "adapter.go")
	if len(idents) == 0 {
		t.Fatal("没扫到任何 Configuration 读取 —— 守卫会永远绿，先修守卫")
	}

	readValues := make(map[string]string, len(idents)) // 值 → 标识符（便于报错点名）
	for ident := range idents {
		value, ok := knownConfigConsts[ident]
		if !ok {
			t.Fatalf("源码读了 Configuration[%s]，但它不在 knownConfigConsts 里：\n"+
				"请把它加进本表，并回答「它该不该进 injectedConfigKeys」——"+
				"这两个问题必须一起回答，否则就是少报（好候选被误判成未注入）或多报（假确认）", ident)
		}
		readValues[value] = ident
	}

	inTable := make(map[string]bool, len(injectedConfigKeys))
	for _, k := range injectedConfigKeys {
		inTable[k] = true
		if _, ok := readValues[k]; !ok {
			t.Fatalf("表里的 %q 在源码里没有读取（多报：平台会据此认为它已被消费）", k)
		}
	}
	for value, ident := range readValues {
		if !inTable[value] {
			t.Fatalf("源码读了 %s（%q）但表里没有（少报：好候选会被误判成未注入而跳过）", ident, value)
		}
	}
}

// configurationReadIdents 扫源码里所有 `Configuration[<ident>]` 的**标识符**。
//
// 字符串字面量形态（`Configuration["x"]`）直接报错：本包的键都走常量，
// 出现字面量说明有人绕过了常量表 —— 那正是漂移的入口，早报比晚报好。
func configurationReadIdents(t *testing.T, files ...string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, f := range files {
		blob, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", f, err)
		}
		src := string(blob)
		for i := 0; ; {
			idx := strings.Index(src[i:], "Configuration[")
			if idx < 0 {
				break
			}
			start := i + idx + len("Configuration[")
			end := strings.IndexByte(src[start:], ']')
			if end < 0 {
				break
			}
			key := strings.TrimSpace(src[start : start+end])
			if strings.HasPrefix(key, "\"") {
				t.Fatalf("%s 用了字面量键 %s：本包的键必须走常量（否则同源守卫看不见它）", f, key)
			}
			if key != "" {
				out[key] = true
			}
			i = start + end
		}
	}
	return out
}

// TestCoverageLowerBound 给可探测比例加下界（防例外清单单向增长）。
func TestCoverageLowerBound(t *testing.T) {
	// ★ 分母必须是**去重的声明键并集**：`workers` 同时出现在 ParameterSchemas 与
	// LoadDimensions 里，按「两处各计一次」算会把它数成两个键，把比例稀释成 2/3 = 67%
	// —— 那是度量口径错误，不是覆盖不足（实测踩过）。
	declared := map[string]bool{}
	for _, s := range parameterSchemas() {
		declared[s.Name] = true
	}
	for _, d := range loadDimensions() {
		declared[d.Name] = true
	}
	total := len(declared)
	probeable := 0
	for _, k := range injectedConfigKeys {
		if declared[k] {
			probeable++
		}
	}
	if total == 0 {
		t.Fatal("没有声明键？")
	}
	ratio := float64(probeable) / float64(total)
	t.Logf("可探测覆盖：%d/%d = %.0f%%（去重后的声明键并集；例外 0 条）", probeable, total, ratio*100)
	if ratio < 0.8 {
		t.Fatalf("可探测比例跌到 %.0f%%（%d/%d），低于 80%% 下界", ratio*100, probeable, total)
	}
}

// TestFailurePathDoesNotReport 钉住「失败路径不自报」。
func TestFailurePathDoesNotReport(t *testing.T) {
	a := New()
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{"__unknown_key__": 1})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未知键必须被拒绝，实际 %+v", res)
	}
	// ★ 断言 `Reported`（语义位），不断言零值。
	if res.Injected.Reported {
		t.Fatalf("失败路径**不得**自报（配置未落地 ⇒ 平台不该判），实际 %+v", res.Injected)
	}
}
