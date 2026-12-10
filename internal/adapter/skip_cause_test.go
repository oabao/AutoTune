package adapter

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// 本文件是 T01（N45 跳过原因契约层）的验收。
//
// 三条断言，缺一条就有一个方向失效：
//
//	TestSkipCauseCompleteness            —— 每个登记过的取值都在 AllSkipCauses() 里，
//	                                        且零值不在里面（零值 = 不知道，不是一类）
//	TestSkipCausePredicateTable          —— 三个判据逐条对表（含方向）
//	TestUnknownSkipCauseTightensByDefault —— 未登记取值与零值一律**收紧**
//
// 第三条是本次修复的护栏：没有它，某个 switch 加一句
// `default: return SkipCauseEnvironmentNotReady` 就会把「未归因」的跳过永久伪装成
// 环境问题 —— 而那正是 N45 想消灭的东西。

// TestSkipCauseCompleteness 断言枚举完备性与唯一性。
func TestSkipCauseCompleteness(t *testing.T) {
	all := AllSkipCauses()
	if len(all) != 13 {
		t.Fatalf("登记的原因码应为 13 个，实际 %d 个：%v", len(all), all)
	}
	seen := make(map[SkipCause]bool, len(all))
	for _, c := range all {
		if c == SkipCauseUnclassified {
			t.Fatalf("AllSkipCauses() 不得包含零值：零值的语义是「不知道」，不是一类原因")
		}
		if !c.Known() {
			t.Fatalf("%q 在 AllSkipCauses() 里却 Known()==false", c)
		}
		if seen[c] {
			t.Fatalf("原因码重复登记：%q", c)
		}
		seen[c] = true
		// 码值必须与常量名字面一致（防止有人复制粘贴后忘了改字符串）。
		if string(c) == "" || strings.ToUpper(string(c)) != string(c) {
			t.Fatalf("码值必须是非空大写：%q", c)
		}
	}
	if SkipCauseUnclassified.Known() {
		t.Fatal("零值不得被当成已知原因码")
	}
	if _, ok := seen[SkipCauseUnclassified]; ok {
		t.Fatal("零值出现在已知集合中")
	}
}

// TestSkipCausePredicateTable 逐条钉住三个判据（值 + 方向）。
//
// 用显式表而不是在测试里重写一遍 switch：判据的**意图**（谁该修）必须写在断言里，
// 否则把两条同时改错（例如 Retriable 与 BlamesCandidate 互换）仍然会绿。
func TestSkipCausePredicateTable(t *testing.T) {
	cases := []struct {
		cause       SkipCause
		retriable   bool
		blames      bool
		needsAudit  bool
		whyItMatter string
	}{
		{SkipCauseAdmissionDenied, false, false, false,
			"按冻结契约拒绝；具体原因由准入事件记录"},
		{SkipCauseCandidateParamRejected, false, true, false,
			"确定性失败：重试一万次都是同一个结果；是候选给的参数被拒"},
		{SkipCauseCandidateDefect, false, true, false,
			"候选自己崩了/编不过：重试无意义，责任在候选"},
		{SkipCauseSnapshotUnavailable, true, false, false,
			"读不到原值：连通性/超时，重跑可能就好；不怪候选"},
		{SkipCauseSnapshotKeyMissing, false, false, true,
			"读成功但没这个键：重试无用，需对账声明；但不冤枉候选"},
		{SkipCauseDependencyBlocked, true, false, false,
			"依赖不可用：环境问题，可重试"},
		{SkipCauseEnvironmentNotReady, true, false, false,
			"执行面没就绪：可重试"},
		{SkipCauseSampleInsufficient, true, false, false,
			"窗口不足：可重试；负载形状/隔离问题"},
		{SkipCausePlatformWiring, false, false, true,
			"平台接线缺口：重试与换候选都无效，必须改代码 / 对账装配"},
		{SkipCauseTargetRejectedValue, false, false, true,
			"目标明确拒绝取值：同一个值重试无用；不怪候选（平台不知道目标的真实边界，N45-g）；" +
				"目标是否有未登记的取值约束需人判"},
		{SkipCauseParamKeyNotFound, false, true, false,
			"全量参数表里没有这个键（N45-d 之后首次有依据怪候选）：改候选（拼写/版本），重试无用"},
		{SkipCauseParamNotInChangeableSet, false, false, true,
			"键不在可动态变更集里（读数本身只是可变集，判不到拼写）：核对「是否只能改配置文件」"},
		{SkipCauseParamAcceptedButIgnored, false, false, true,
			"声明说可调、注入路径不消费：改 Adapter 注入实现（N46 缺陷的键级形态）"},
	}
	for _, tc := range cases {
		if got := tc.cause.Retriable(); got != tc.retriable {
			t.Fatalf("%q.Retriable() = %v，期望 %v（%s）", tc.cause, got, tc.retriable, tc.whyItMatter)
		}
		if got := tc.cause.BlamesCandidate(); got != tc.blames {
			t.Fatalf("%q.BlamesCandidate() = %v，期望 %v（%s）", tc.cause, got, tc.blames, tc.whyItMatter)
		}
		if got := tc.cause.NeedsDeclarationAudit(); got != tc.needsAudit {
			t.Fatalf("%q.NeedsDeclarationAudit() = %v，期望 %v（%s）", tc.cause, got, tc.needsAudit, tc.whyItMatter)
		}
	}
	if len(cases) != len(AllSkipCauses()) {
		t.Fatalf("判据表覆盖 %d 个取值，枚举有 %d 个：新增取值必须同时补进本表",
			len(cases), len(AllSkipCauses()))
	}
}

// TestUnknownSkipCauseTightensByDefault 断言「认不出就说认不出」。
//
// 两个输入：零值（产生方没给码）与未登记取值（有人加了常量却忘了登记）。
// 两者都必须：不重试、不怪候选、不宣称平台要修 —— 也就是「什么都不断言」。
func TestUnknownSkipCauseTightensByDefault(t *testing.T) {
	for _, c := range []SkipCause{SkipCauseUnclassified, SkipCause("SOMETHING_NOT_REGISTERED")} {
		if c.Retriable() {
			t.Fatalf("%q.Retriable() 必须为 false：自动重试一个未知失败只会烧机器时间", c)
		}
		if c.BlamesCandidate() {
			t.Fatalf("%q.BlamesCandidate() 必须为 false：判成候选会让好候选被永久淘汰", c)
		}
		if c.NeedsDeclarationAudit() {
			t.Fatalf("%q.NeedsDeclarationAudit() 必须为 false：未知不能宣称任何处置", c)
		}
	}
}

// TestSkipCauseStringIsNotACode 断言 String() 只供人读。
func TestSkipCauseStringIsNotACode(t *testing.T) {
	if got := SkipCauseUnclassified.String(); got != "UNCLASSIFIED" {
		t.Fatalf("零值的可读占位应为 UNCLASSIFIED，实际 %q", got)
	}
	// 占位**不是**码：它不能反过来被当成已知取值（否则「未归因」会被读成一类）。
	if SkipCause("UNCLASSIFIED").Known() {
		t.Fatal("String() 的占位不得被当成已登记的码")
	}
	if got := SkipCauseDependencyBlocked.String(); got != "DEPENDENCY_BLOCKED" {
		t.Fatalf("已知码的 String() 应原样返回码值，实际 %q", got)
	}
}

// TestCauseOfErrorSurvivesWrapping 断言码能穿过 %w 包装（排障链不能吃掉码）。
func TestCauseOfErrorSurvivesWrapping(t *testing.T) {
	inner := NewSkipCauseError(SkipCauseCandidateParamRejected, "未声明参数 %q", "worker")
	wrapped := fmt.Errorf("应用配置失败: %w", inner)
	got, ok := CauseOfError(wrapped)
	if !ok || got != SkipCauseCandidateParamRejected {
		t.Fatalf("包装后应仍能取回码，实际 (%q, %v)", got, ok)
	}
	// 文案零损失：两层包装都还在。
	if msg := wrapped.Error(); !strings.Contains(msg, "应用配置失败") || !strings.Contains(msg, `未声明参数 "worker"`) {
		t.Fatalf("包装后的文案丢了信息：%s", msg)
	}
}

// TestCauseOfErrorNeverGuesses 断言无码就是无码 —— 不按文案归类。
//
// 这是本设计最容易被「顺手补齐」破坏的一条：一句
// `if strings.Contains(err.Error(), "重试") { return SnapshotUnavailable }`
// 就会让所有文案含「重试」的失败被永久归成一类，而措辞一改就再也认不出。
func TestCauseOfErrorNeverGuesses(t *testing.T) {
	texts := []string{
		"读取配置失败（重试 3 次仍失败）：bad address",
		"候选参数非法",
		"dependency blocked",
		"serve 采样有效窗口不足",
		"工程文件只读：EACCES",
	}
	for _, text := range texts {
		if c, ok := CauseOfError(errors.New(text)); ok {
			t.Fatalf("无码错误 %q 被归成了 %q：分类只认结构化码，不许读文案", text, c)
		}
	}
	if c, ok := CauseOfError(nil); ok || c != SkipCauseUnclassified {
		t.Fatalf("nil 错误应返回 (Unclassified,false)，实际 (%q,%v)", c, ok)
	}
}

// TestCauseOfSeesBothCarriers 断言两个失败载体的码都能被取到。
//
// 只支持 error 载体等于让 (StatusFailed, nil) 这一半失败形态重新无码。
func TestCauseOfSeesBothCarriers(t *testing.T) {
	// ① 结果载体（适配器最常见的形态）。
	res := NewFailedResultWithCause(SkipCauseSnapshotKeyMissing, "以下参数读不到当前值：x")
	if c, ok := CauseOf(nil, res); !ok || c != SkipCauseSnapshotKeyMissing {
		t.Fatalf("结果载体上的码应可取回，实际 (%q,%v)", c, ok)
	}
	// ② 错误载体。
	err := NewSkipCauseError(SkipCauseSnapshotUnavailable, "读取失败")
	if c, ok := CauseOf(err, nil); !ok || c != SkipCauseSnapshotUnavailable {
		t.Fatalf("错误载体上的码应可取回，实际 (%q,%v)", c, ok)
	}
	// ③ 两者都有：以错误链为准（码与调用方拼文案用的载体必须是同一个）。
	if c, ok := CauseOf(err, res); !ok || c != SkipCauseSnapshotUnavailable {
		t.Fatalf("两者都有码时应以错误链为准，实际 (%q,%v)", c, ok)
	}
	// ④ 都没有：无码。
	if _, ok := CauseOf(nil, NewFailedResult("工程文件只读")); ok {
		t.Fatal("无码结果（NewFailedResult）不得被当成已归因")
	}
	// ⑤ 零值码不算「有码」（NewFailedResultWithCause(Unclassified, …) 等价于没给）。
	if _, ok := CauseOf(nil, NewFailedResultWithCause(SkipCauseUnclassified, "只读")); ok {
		t.Fatal("零值码不得被当成已归因")
	}
}

// TestNewFailedResultKeepsLegacySemantics 断言既有构造器行为不变。
func TestNewFailedResultKeepsLegacySemantics(t *testing.T) {
	res := NewFailedResult("工程文件只读")
	if res.Status != StatusFailed || res.Error != "工程文件只读" || res.Cause != SkipCauseUnclassified {
		t.Fatalf("NewFailedResult 的既有语义被改变了：%+v", res)
	}
	withCause := NewFailedResultWithCause(SkipCauseEnvironmentNotReady, "启动失败")
	if withCause.Status != StatusFailed || withCause.Error != "启动失败" || withCause.Cause != SkipCauseEnvironmentNotReady {
		t.Fatalf("NewFailedResultWithCause 形状不对：%+v", withCause)
	}
}
