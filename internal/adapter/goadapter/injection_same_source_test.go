package goadapter

// 本文件是 N45-d T02（第一阶段：go-adapter）的验收。
//
// 三条断言，缺一条这条链就断在某一处：
//
//	① 对照组：requested ⊆ injected 恒成立 ⇒ **不**产生 PARAM_ACCEPTED_BUT_IGNORED
//	② 生产者真的连着：拿**真实**的 ApplyConfiguration 结果，请求一个它不注入的键
//	   ⇒ 差集 ⇒ 该码出现（证明「自报」不是一份摆设）
//	③ 同源守卫：envMapping 只有一处定义，envOf 与 injectedKeys 都引用它
//	   （两份清单必然漂移，而那正是 N46 的病根）
//
// 另外一条不可省的断言：`size` 在 envMapping 里但**不在** ParameterSchemas
// （它是负载维度）。它仍然必须出现在自报里 —— 「能不能注入」是注入路径的事实，
// 不是搜索空间的事。

import (
	"go/scanner"
	"go/token"
	"os"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// applyOnce 跑一次真实的 ApplyConfiguration 并返回结果。
func applyOnce(t *testing.T, cfg map[string]interface{}) *adapter.Result {
	t.Helper()
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir(), Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, cfg)
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("apply 应成功，实际 %+v", res)
	}
	return res
}

// TestInjectionIsReportedAndCoversDeclaredKeys 是 ① 对照组 + 自报内容断言。
func TestInjectionIsReportedAndCoversDeclaredKeys(t *testing.T) {
	res := applyOnce(t, map[string]interface{}{paramWorkers: 8})

	if !res.Injected.Reported {
		t.Fatal("GoAdapter 必须自报注入清单（N45-d）：不自报则「声明了却不注入」永远不可见")
	}
	// 自报必须覆盖「本 Adapter 所有可调参数 + 负载维度 + 运行期键」。
	// size 只在 LoadDimensions 里（不在 ParameterSchemas），但它确实被注入 ⇒ 必须在。
	want := []string{paramWorkers, paramBufferSize, paramSize, cfgKeyCommand}
	for _, key := range want {
		if missing := res.Injected.Covers([]string{key}); len(missing) != 0 {
			t.Fatalf("自报清单缺 %q（实际自报 %v）", key, res.Injected.Keys)
		}
	}

	// ① 对照组：候选只要改它声明过的参数，就**不**应产生任何差集结论。
	report := adapter.ReconcileInjectedParams(
		[]string{paramWorkers, paramBufferSize}, res.Injected, "go-adapter")
	if code, ok := report.Cause(); ok {
		t.Fatalf("声明过的键全部会被注入，不应产生结论，实际 %q（%+v）", code, report.Findings)
	}
	if !report.AllConfirmed() {
		t.Fatalf("应全部确认，实际 %+v", report.Findings)
	}
}

// TestInjectionGapIsVisibleThroughRealResult 是 ② 生产者真的连着。
//
// 用**真实**的 ApplyConfiguration 结果，请求一个它不注入的键：
// 若自报是摆设（比如恒返回空清单或恒返回全部键），这条会红。
func TestInjectionGapIsVisibleThroughRealResult(t *testing.T) {
	res := applyOnce(t, map[string]interface{}{paramWorkers: 8})

	// gc_threads 是「声明了但注入路径不读」的那种键的替身（本 Adapter 没有它）。
	report := adapter.ReconcileInjectedParams(
		[]string{paramWorkers, "gc_threads"}, res.Injected, "go-adapter")
	code, ok := report.Cause()
	if !ok || code != adapter.SkipCauseParamAcceptedButIgnored {
		t.Fatalf("注入不了的键必须产生 PARAM_ACCEPTED_BUT_IGNORED，实际 (%q,%v)", code, ok)
	}
	if !strings.Contains(report.Details(), "gc_threads") {
		t.Fatalf("明细必须点名那个键：%s", report.Details())
	}
	// 已注入的键不能被连坐。
	for _, f := range report.Findings {
		if f.Key == paramWorkers && !f.Confirmed {
			t.Fatalf("workers 明明会被注入，不该被判未注入：%+v", f)
		}
	}
}

// TestInjectedKeysSharesEnvMapping 是 ③ 同源守卫。
//
// # 为什么需要它
//
// 「自报」与「真注入」一旦分叉，自报就变成第二份会漂移的清单 —— 那正是 N46 的病根
// （声明说可调、代码其实不消费）。结构性保证只有一条：两边引用**同一份** envMapping。
//
// 这条守卫用源码扫描：envMapping 只能有一处定义，且 envOf 与 injectedKeys 都必须引用它。
// 把表复制一份到 injectedKeys 里（最可能的「顺手」写法）会立刻变红。
func TestInjectedKeysSharesEnvMapping(t *testing.T) {
	src := readCodeOnly(t, "goadapter.go")

	// 注意：readCodeOnly 走 token 化，标点两侧有空格 —— 断言必须按 token 串写。
	if n := strings.Count(src, "envMapping = map [ string ] string {"); n != 1 {
		t.Fatalf("envMapping 必须恰好定义 1 次（多份定义就是两份会漂移的清单），实际 %d 次", n)
	}
	// 映射表不得在内联字面量里重建：出现 `"GODEMO_` 字面量的地方只应是 envMapping 那一处。
	if n := strings.Count(src, "GODEMO_WORKERS"); n != 1 {
		t.Fatalf("GODEMO_WORKERS 只应出现在 envMapping 里 1 次，实际 %d 次（说明有人复制了映射）", n)
	}
	// 两个读者都必须引用同一个标识符：`range envMapping` 恰好出现 2 次
	// （envOf 一次、injectedKeys 一次）。多出来的那次就是有人又写了一遍映射。
	if n := strings.Count(src, "range envMapping {"); n != 2 {
		t.Fatalf("`range envMapping` 应恰好 2 次（envOf + injectedKeys），实际 %d 次", n)
	}
	if !strings.Contains(src, "keys = append ( keys , cfgKeyCommand )") {
		t.Fatal("injectedKeys 必须包含 cfgKeyCommand：commandOf 会在运行路径上读它")
	}
}

// TestInjectedKeysIncludesLoadDimensionOnlyKey 钉住「size 也要自报」。
//
// size 刻意**不在** ParameterSchemas（它是负载维度，进搜索空间会让优化器靠改问题规模
// 刷分，破坏 DEC-014 口径），但它在 envMapping 里、运行路径真的读它。
// 若自报只列 ParameterSchemas，平台就会把「候选改了 size」判成未注入 —— 冤枉。
func TestInjectedKeysIncludesLoadDimensionOnlyKey(t *testing.T) {
	a := New()
	keys := a.injectedKeys()

	inDeclared := false
	for _, schema := range parameterSchemas() {
		if schema.Name == paramSize {
			inDeclared = true
		}
	}
	if inDeclared {
		t.Fatal("前置条件不成立：size 不该出现在 ParameterSchemas 里（DEC-014）")
	}
	found := false
	for _, key := range keys {
		if key == paramSize {
			found = true
		}
	}
	if !found {
		t.Fatalf("size 虽然只是负载维度，但注入路径真的读它 ⇒ 必须出现在自报里，实际 %v", keys)
	}
}

// readCodeOnly 读源码并剥掉注释，避免注释里提到这些名字就让守卫变绿。
//
// 与 agent/skip_wiring_test.go 的做法一致：注释掉整个赋值仍应算违规。
func readCodeOnly(t *testing.T, path string) string {
	t.Helper()
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	fset := token.NewFileSet()
	file := fset.AddFile(path, fset.Base(), len(blob))
	var sc scanner.Scanner
	sc.Init(file, blob, func(token.Position, string) {}, 0)
	var out strings.Builder
	for {
		_, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.COMMENT {
			continue
		}
		if lit != "" {
			out.WriteString(lit)
		} else {
			out.WriteString(tok.String())
		}
		out.WriteString(" ")
	}
	return out.String()
}
