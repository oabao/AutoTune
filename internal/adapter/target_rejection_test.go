package adapter

import (
	"errors"
	"fmt"
	"testing"
)

// 本文件是 TARGET_REJECTED_VALUE（N45-g 下游）的契约层验收。
//
// 三条，缺一条就有一个方向失效：
//
//	TestTargetRejectionIsStructural      —— 判据是类型，不是文案（措辞改了也认得出）
//	TestAllTargetRejectionsNeedsAll      —— 「目标拒绝取值」必须对整批成立
//	TestTargetRejectionKeepsMessage      —— 文案一字不改（码是净增信息）

// TestTargetRejectionIsStructural 断言判别只认结构化证据。
//
// 这是本设计最容易被「顺手补齐」破坏的一条：一句
// `if strings.Contains(err.Error(), "invalid value") { return ... }`
// 就能让所有含该词的环境失败被永久归成「值被拒」，而措辞一改又全失效。
func TestTargetRejectionIsStructural(t *testing.T) {
	// ① 结构化证据 ⇒ 认得出。
	rej := NewTargetRejection("compact_threads", 400, "HTTP 400", nil)
	if !IsTargetRejection(rej) {
		t.Fatal("TargetRejection 必须被判成「目标拒绝取值」")
	}
	// ② 文案长得一模一样，但不是那个类型 ⇒ **不许**认。
	lookalike := errors.New("HTTP 400")
	if IsTargetRejection(lookalike) {
		t.Fatal("只有文案相像的普通错误不得被认成目标拒绝：判据是类型，不是措辞")
	}
	// ③ 其它已知形态（连接层、无码）⇒ 不认。
	for _, err := range []error{
		nil,
		fmt.Errorf("dial tcp 127.0.0.1:8040: connect: connection refused"),
		NewSkipCauseError(SkipCauseSnapshotUnavailable, "读取配置失败"),
		NewFailedResult("工程文件只读").toErrorForTest(),
	} {
		if IsTargetRejection(err) {
			t.Fatalf("%v 不得被认成目标拒绝", err)
		}
	}
}

// toErrorForTest 把无码失败结果转成错误，只为在上面那张表里统一形态。
func (r *Result) toErrorForTest() error {
	if r == nil {
		return nil
	}
	return errors.New(r.Error)
}

// TestTargetRejectionSurvivesWrapping 断言证据能穿过 %w 包装（排障链不能吃掉码）。
func TestTargetRejectionSurvivesWrapping(t *testing.T) {
	inner := NewTargetRejection("k", 400, "HTTP 400", nil)
	wrapped := fmt.Errorf("应用配置失败: %w", inner)
	got, ok := AsTargetRejection(wrapped)
	if !ok {
		t.Fatal("包装后应仍能取回目标拒绝证据")
	}
	if got.Key != "k" || got.Status != 400 {
		t.Fatalf("证据内容丢了：%+v", got)
	}
	if msg := wrapped.Error(); msg != "应用配置失败: HTTP 400" {
		t.Fatalf("包装后的文案不对：%s", msg)
	}
}

// TestTargetRejectionKeepsMessage 断言人读文案一字不改、原始错误链不丢。
func TestTargetRejectionKeepsMessage(t *testing.T) {
	cause := errors.New("Error 1105 (HY000): invalid value for compact_threads")
	rej := NewTargetRejection("compact_threads", 1105, "设置 compact_threads 失败: "+cause.Error(), cause)
	if rej.Error() != "设置 compact_threads 失败: Error 1105 (HY000): invalid value for compact_threads" {
		t.Fatalf("文案必须原样保留调用方组织的那句话，实际 %q", rej.Error())
	}
	if !errors.Is(rej, cause) {
		t.Fatal("原始错误链必须保留（errors.Is 仍应命中底层原因）")
	}
}

// TestAllTargetRejectionsNeedsAll 断言「整批都是拒绝」才算。
//
// 混着连接失败时结论对整次候选不成立 —— 此时必须如实留未归因（读者看 Reason 原文，
// 里面每个键的失败原因都在），而不是挑一个码盖住另一半。
func TestAllTargetRejectionsNeedsAll(t *testing.T) {
	rejected := NewTargetRejection("a", 400, "HTTP 400", nil)
	rejected2 := NewTargetRejection("b", 500, "HTTP 500", nil)
	transport := fmt.Errorf("dial tcp: connection refused")

	if AllTargetRejections(nil) {
		t.Fatal("没有失败谈不上「都是拒绝」")
	}
	if !AllTargetRejections([]error{rejected, rejected2}) {
		t.Fatal("全部是拒绝时应成立")
	}
	if AllTargetRejections([]error{rejected, transport}) {
		t.Fatal("混着连接失败时不得成立：那会用一个码盖住另一种失败")
	}
	if AllTargetRejections([]error{transport}) {
		t.Fatal("只有连接失败时不得成立")
	}
}

// TestTargetRejectedValuePredicates 钉住新码的判据方向。
//
// 三条都是**方向性**决定，不是风格：
//   - 不重试：同一个值再下发一万次还是被拒（重试只会白烧机器时间）；
//   - 不怪候选：平台不知道目标的真实边界（N45-g 的结论），把自己不知道的事算在
//     候选头上会让好候选被永久淘汰；
//   - 需对账：目标是否存在「应当登记为已知限制」的取值约束，要人来判 ——
//     平台**不**从拒绝里反推 Min/Max（那正是 N45-g 拒绝的做法）。
func TestTargetRejectedValuePredicates(t *testing.T) {
	c := SkipCauseTargetRejectedValue
	if c.Retriable() {
		t.Fatal("TARGET_REJECTED_VALUE.Retriable() 必须为 false：同一个值重试一万次都一样")
	}
	if c.BlamesCandidate() {
		t.Fatal("TARGET_REJECTED_VALUE.BlamesCandidate() 必须为 false：平台不知道目标的真实边界")
	}
	if !c.NeedsDeclarationAudit() {
		t.Fatal("TARGET_REJECTED_VALUE.NeedsDeclarationAudit() 必须为 true：目标是否有未登记的取值约束需人判")
	}
	if !c.Known() {
		t.Fatal("TARGET_REJECTED_VALUE 必须登记在 AllSkipCauses() 里")
	}
	if got := c.String(); got != "TARGET_REJECTED_VALUE" {
		t.Fatalf("码值应为 TARGET_REJECTED_VALUE，实际 %q", got)
	}
}
