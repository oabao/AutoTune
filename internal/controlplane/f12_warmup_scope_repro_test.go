package controlplane

// F12 缺陷复现（先红后修）。
//
// 缺陷本体：`warmupScopeOf` 对 `WarmupOutput.Reason`（**自由文本**）
// 做中英文关键词匹配来决定「预热降级的影响范围」。
//
// 由此产生两个可观测的错误语义：
//
//	① 同一个事实，只因文案措辞不同 ⇒ 结论不同
//	② 文案同时命中两组关键词时，结论由**代码里的 for 循环顺序**决定
//
// 本文件只写复现，不写修复。修复见 stage_handler.go / warmup_stage.go。
// 复现断言的目标值就是**正确语义**（结构化信号驱动），因此在修复前必然失败。

import (
	"context"
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// ============================================================
// ① 文案改一个字就判错
// ============================================================

// TestF12ReproSameFactDifferentWording 复现缺陷 ①。
//
// 「首轮预热超时」与「预热在首轮超时」是**同一个事实**，
// 只是一个把「首轮」放在开头、一个放在中间。
//
// 现状：
//
//	"首轮预热超时"   ⇒ 命中 "首轮"   ⇒ FIRST_ROUND
//	"预热在首轮超时" ⇒ 两组都不命中   ⇒ UNKNOWN
//
// 正确语义：Reason 是给人看的文案，**不参与判定**。
// 两者都没有提供结构化失败信号，因此都必须是 UNKNOWN
// ——「不知道」是诚实的答案，「猜成 FIRST_ROUND」不是。
func TestF12ReproSameFactDifferentWording(t *testing.T) {
	wordings := []string{
		"首轮预热超时",
		"预热在首轮超时",
		"超时发生在预热的第一轮",
		"warmup timed out on the first round",
		"on the first round, warmup timed out",
	}
	for _, w := range wordings {
		got := warmupScopeOf(&WarmupOutput{Degraded: true, Reason: w})
		if got != experiment.WarmupScopeUnknown {
			t.Errorf("Reason=%q ⇒ %s；同义文案必须得到同一结论，"+
				"且未提供结构化信号时应为 UNKNOWN（文案不参与判定）", w, got)
		}
	}
}

// ============================================================
// ② 同时命中两组时，结论由循环顺序决定
// ============================================================

// TestF12ReproAmbiguousWordingIsNotGuessed 复现缺陷 ②。
//
// "首轮崩溃后重连成功" 同时含：
//
//	"首轮" ⇒ FIRST_ROUND 组
//	"崩溃" ⇒ ALL 组
//
// 现状：代码先查 ALL 组 ⇒ 判 ALL。
// 若有人把两个 for 循环调换顺序 ⇒ 同一句话变成 FIRST_ROUND。
//
// 也就是说：**结论取决于源码里 for 循环的先后**，而不是取决于事实。
// 正确语义：这种文案本身是**歧义的**，平台无从判断 ⇒ UNKNOWN。
func TestF12ReproAmbiguousWordingIsNotGuessed(t *testing.T) {
	ambiguous := []string{
		"首轮崩溃后重连成功",
		"首轮 panic 但后续正常",
		"crash on first round only",
	}
	for _, w := range ambiguous {
		got := warmupScopeOf(&WarmupOutput{Degraded: true, Reason: w})
		if got != experiment.WarmupScopeUnknown {
			t.Errorf("Reason=%q ⇒ %s；歧义文案不得靠关键词先后猜测，应为 UNKNOWN", w, got)
		}
	}
}

// TestF12ReproWordingDecidesScopeEndToEnd 是缺陷 ① 的端到端复现。
//
// 走真实入口 RunWarmup：预热失败、Reason 由**错误文案**拼成。
// 现状下 Reason 里出现 "首轮" 就被判 FIRST_ROUND，
// 于是「只有首轮被标记降级」⇒ 主体样本被当成干净数据。
//
// 正确语义：RunWarmup 拿不到结构化阶段信息时，必须诚实留
// 「未提供」⇒ UNKNOWN ⇒ 归一为 ALL（宁少用不误用）。
func TestF12ReproWordingDecidesScopeEndToEnd(t *testing.T) {
	a := &f12Warmer{err: errors.New("首轮预热超时")}
	out, err := RunWarmup(context.Background(), a, WarmupInput{
		ExperimentID:  "exp-f12",
		WarmupSeconds: 30,
		Policy:        WarmupPolicyWarnAndContinue,
	})
	if err != nil {
		t.Fatalf("WARN 策略下降级不应返回错误: %v", err)
	}
	if !out.Degraded {
		t.Fatalf("应判降级，实际 %+v", out)
	}
	if got := warmupScopeOf(&out); got != experiment.WarmupScopeUnknown {
		t.Fatalf("降级范围由错误文案「首轮预热超时」推出 %s；"+
			"文案不参与判定，未提供结构化信号应为 UNKNOWN", got)
	}
}

// f12Warmer 是只返回固定错误的最小预热实现。
type f12Warmer struct{ err error }

func (w *f12Warmer) Warmup(_ context.Context) (*adapter.Result, error) { return nil, w.err }
