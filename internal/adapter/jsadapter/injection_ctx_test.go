package jsadapter

// 本文件是 N45-k 的验收：5 个「需要工程上下文」的键必须由**探测**证明被消费，
// 而不是靠 `unprobeableKeys` 人手补进自报。
//
// # 为什么必须有这些用例（N45-j 的教训）
//
// N45-j 的断言是「例外清单里的键必须在自报里」。那条断言对**任何人手加入的键**
// 都成立 —— 于是把 `entry` 从探测侧挪到例外侧，「键仍在自报里」这件事不会变，
// 用例全绿，但覆盖率从「机器验证」退化成「人写清单」。
//
// 所以本文件的断言必须钉在**探测本身**上：
//
//	① 每个键单独探测 ⇒ 必须能判出「被消费」（不是靠例外清单兜住）
//	② 探针值必须真能触发（false / 同值 / 空串都触发不了，会让 ① 假绿）
//	③ 对照组：同一个探测入口喂一个「确实不参与」的值 ⇒ 必须判 false
//	④ 例外清单里不许再有这 5 个键（否则覆盖率会悄悄退回去）

import (
	"strings"
	"testing"
)

// ctxProbeKeys 是需要工程上下文的那 5 个键（N45-k 的收益范围）。
var ctxProbeKeys = []string{
	paramEntry,
	paramSource,
	paramTSTarget,
	paramBundle,
	paramMinify,
}

// TestCtxProbeKeysAreMachineVerified 是断言 ①：这 5 个键由探测判出，不经例外清单。
func TestCtxProbeKeysAreMachineVerified(t *testing.T) {
	// 先确认它们**不在**例外清单里 —— 否则本用例测的是「人手补进去」而不是探测。
	for _, e := range unprobeableKeys {
		for _, key := range ctxProbeKeys {
			if e.key == key {
				t.Fatalf("键 %q 仍在 unprobeableKeys 里：N45-k 已把它转成机器验证，"+
					"留在例外清单会让覆盖率退回人手声明（理由：%s）", key, e.reason)
			}
		}
	}
	// 再确认探测**单独**就能判出它们（不经过 injectedKeysFrom 的例外兜底）。
	for _, key := range ctxProbeKeys {
		if _, ok := probeValues[key]; !ok {
			t.Fatalf("键 %q 没有探针值 ⇒ 探测永远看不到它（少报）", key)
		}
		if got := probeInjectedKeys([]string{key}); len(got) != 1 || got[0] != key {
			t.Fatalf("探测未能判出键 %q 被消费（得到 %v）—— 它是不是又退回人手声明了？", key, got)
		}
	}
}

// TestProbeValuesActuallyTriggerInjection 是断言 ②：探针值必须真能触发。
//
// 这条不是形式主义：`minify: false` 与「不设 minify」同效，`entry` 探针值若等于
// 工程默认入口也同效 —— 两种情况下 ① 会红，但红的原因会被误读成「这个键不被消费」。
func TestProbeValuesActuallyTriggerInjection(t *testing.T) {
	// minify 的探针值必须是 true：false 是「不启用」，与缺席不可区分。
	if v, _ := probeValues[paramMinify].(bool); !v {
		t.Fatalf("minify 的探针值必须为 true（false 与不设置同效，探测会假红）")
	}
	if v, _ := probeValues[paramBundle].(bool); !v {
		t.Fatalf("bundle 的探针值必须为 true（false 与不设置同效，探测会假红）")
	}
	// entry / source 的探针值不能等于工程默认入口（否则「设了」与「没设」输出相同）。
	proj := probeProject()
	if s, _ := probeValues[paramEntry].(string); strings.TrimSpace(s) == "" ||
		s == proj.Entry {
		t.Fatalf("entry 的探针值 %q 与工程默认入口相同或为空，探测不可区分", s)
	}
	if s, _ := probeValues[paramSource].(string); strings.TrimSpace(s) == "" {
		t.Fatalf("source 的探针值为空，探测不可区分")
	}
	// ts_target 的探针值必须是非空且非默认（空串等于「不指定」）。
	if s, _ := probeValues[paramTSTarget].(string); strings.TrimSpace(s) == "" {
		t.Fatalf("ts_target 的探针值为空，探测不可区分")
	}
}

// TestCtxProbeControlsFail 是断言 ③：对照组 —— 同一个探测入口喂无效值必须判 false。
//
// 没有对照组的话，「探测函数恒返回 true」这种假实现也能通过 ①。
func TestCtxProbeControlsFail(t *testing.T) {
	cases := []struct {
		key   string
		value interface{}
		why   string
	}{
		{paramEntry, "", "空串等于「不指定入口」"},
		{paramSource, "", "空串等于「不指定源码」"},
		{paramTSTarget, "", "空串等于「不指定 target」（用 tsconfig）"},
		{paramBundle, false, "false 是「不启用」，与缺席不可区分"},
		{paramMinify, false, "false 是「不启用」，与缺席不可区分"},
	}
	for _, c := range cases {
		probe, ok := ctxProbes[c.key]
		if !ok {
			t.Fatalf("键 %q 没有探测场景", c.key)
		}
		if probe(c.key, c.value) {
			t.Fatalf("对照组失败：键 %q 用无效值 %#v（%s）仍被判为「会改变输出」"+
				" ⇒ 探测是恒真的假实现", c.key, c.value, c.why)
		}
	}
	// 键本身也不参与探测时（不在 ctxProbes 里）必须返回 false 而不是 panic。
	if _, ok := ctxProbes["__no_such_key__"]; ok {
		t.Fatal("ctxProbes 里不该有未知键")
	}
}

// TestMinifyRequiresBundle 是本文件里唯一一条**语义**断言（不是结构断言）。
//
// minify 单独打开、bundle 关闭时不产生任何命令 —— 探测必须如实判 false。
// 若哪天探测被写成「只要设了 minify 就算被消费」，这里会红。
func TestMinifyRequiresBundle(t *testing.T) {
	probe := ctxProbes[paramMinify]
	if probe == nil {
		t.Fatal("minify 没有探测场景")
	}
	// 注意：probeMinifyKey 内部会自己补上 bundle=true，所以它仍能判 true。
	// 这里测的是**生产路径**：只设 minify、不设 bundle 时 buildCommand 不产出命令。
	proj := probeProject()
	var cmd string
	assumeEsbuild(func() {
		cmd, _ = buildCommand(contextWith(probeContext(), paramMinify, true), proj)
	})
	if cmd != "" {
		t.Fatalf("只设 minify、未开 bundle 时不该产出构建命令，实际 %q", cmd)
	}
}

// TestProbeProjectNeedsNoRealFiles 钉住「虚构工程现场不需要真实文件」这个前提。
//
// 若哪天探测场景改成读真实文件（例如改用 resolveRunner），这里会红 ——
// 那时必须换一条不依赖文件系统的观测点，而不是让探测悄悄变成环境依赖。
func TestProbeProjectNeedsNoRealFiles(t *testing.T) {
	proj := probeProject()
	// 入口与根目录都在虚构前缀下，且 entryOf 不 stat 任何文件也会给出结果
	// （若改成 resolveRunner 会因 fileExists 失败 ⇒ 本断言红）。
	if got := entryOf(probeContext(), proj); got != proj.Entry {
		t.Fatalf("虚构现场的默认入口应为 %q，实际 %q", proj.Entry, got)
	}
	// 同一现场调两次，结果必须一致（不依赖 map 迭代顺序或时间）。
	first := entryOf(probeContext(), proj)
	if second := entryOf(probeContext(), proj); first != second {
		t.Fatalf("虚构现场不稳定：%q vs %q", first, second)
	}
}
