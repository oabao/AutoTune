package worker

// 本文件钉住 N36 传输类型的**契约细节**（端到端在 remote_failure_e2e_test.go）。
//
// 重点是两条容易「看起来对但结果是错的」的规则：
//
//	① 无码时**不得**实现 adapter.SkipCauser —— 否则会遮蔽预热码（遮蔽陷阱）
//	② 未知码必须降级为未归因 —— 否则报告里会出现一个没有处置规则的码

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/warmup"
)

// TestRemoteFailureWithoutCauseDoesNotImplementSkipCauser 是遮蔽陷阱的守门。
//
// 这条只能运行时断言（Go 不能写「不实现某接口」的编译期断言），所以它必须存在：
//
//	ClassifyMeasureSkip: ①哨兵 → ②CauseOfError（ok 即终止）→ ③skipCauseOfWarmup
//
// 若无条件实现 SkipCauser，② 会以 (Unclassified, true) 终止 ⇒ ③ 被跳过 ⇒
// `KindCandidateDefect` 被吞 ⇒ 候选 panic 又变回「未归因」（G1 原症状）。
func TestRemoteFailureWithoutCauseDoesNotImplementSkipCauser(t *testing.T) {
	err := NewRemoteFailure("j1", "boom", FailureFacts{Stage: FailureStageMeasure,
		WarmupKind: string(warmup.KindCandidateDefect)})

	if _, ok := err.(adapter.SkipCauser); ok {
		t.Fatal("无码的 RemoteFailure **不得**实现 SkipCauser：那会让 CauseOfError 以 ok=true 终止，" +
			"把 WarmupKind 遮蔽成未归因（N36 §6.2）")
	}
	if _, ok := adapter.CauseOfError(err); ok {
		t.Fatal("无码时 CauseOfError 必须返回 ok=false")
	}
	// 但预热类别必须仍能被取到（它走的是 warmup.Coder 这条路，不是 SkipCauser）。
	if got, ok := warmup.KindOfError(err); !ok || got != warmup.KindCandidateDefect {
		t.Fatalf("预热类别必须能取回，实际 (%q,%v)", got, ok)
	}
}

// TestRemoteFailureWithCauseImplementsSkipCauser 是另一半：有码时必须实现。
func TestRemoteFailureWithCauseImplementsSkipCauser(t *testing.T) {
	err := NewRemoteFailure("j1", "boom", FailureFacts{Cause: string(adapter.SkipCauseParamKeyNotFound)})
	causer, ok := err.(adapter.SkipCauser)
	if !ok {
		t.Fatal("有码的 RemoteFailure 必须实现 SkipCauser")
	}
	if got := causer.SkipCause(); got != adapter.SkipCauseParamKeyNotFound {
		t.Fatalf("码必须原样传回，实际 %q", got)
	}
	// 有码时仍然要能给出预热类别（两个契约并存，互不遮蔽）。
	if got, ok := warmup.KindOfError(err); !ok || got != warmup.KindUnspecified {
		t.Fatalf("没有预热码时应为 KindUnspecified，实际 (%q,%v)", got, ok)
	}
}

// TestUnknownCauseDowngradesToUnclassified 钉住反向兼容（N36 §4.3）。
//
// 新 worker 可能带着比本控制面更新的码来。原样塞进报告会让报告出现一个
// **没有处置规则**的码（`skipCauseDisposition` 只能落「需人工判断」，
// 而用户读到的是一串平台不认识的字符串）。降级成未归因才是诚实的。
func TestUnknownCauseDowngradesToUnclassified(t *testing.T) {
	err := NewRemoteFailure("j1", "boom", FailureFacts{Cause: "A_CODE_FROM_THE_FUTURE"})
	causer, ok := err.(adapter.SkipCauser)
	if !ok {
		t.Fatal("有码（即使未知）仍应实现 SkipCauser：让分类器拿到「未归因」而不是「无载体」")
	}
	if got := causer.SkipCause(); got != adapter.SkipCauseUnclassified {
		t.Fatalf("未知码必须降级为未归因，实际 %q", got)
	}
}

// TestRemoteFailureErrorKeepsPrefixAndText 钉住文案（N36 §7-6：不改）。
func TestRemoteFailureErrorKeepsPrefixAndText(t *testing.T) {
	cases := []struct{ text, want string }{
		{"应用配置失败: x", "远端执行失败: 应用配置失败: x"},
		{"", "远端执行失败（worker 未给出原因）"},
		{"   ", "远端执行失败（worker 未给出原因）"},
	}
	for _, tc := range cases {
		if got := NewRemoteFailure("j", tc.text, FailureFacts{}).Error(); got != tc.want {
			t.Fatalf("文案不对：text=%q got %q want %q", tc.text, got, tc.want)
		}
	}
}

// TestRemoteFailureOfSeesBothShapes 断言两种形态都能取回事实。
//
// 控制面读 Stage/Warnings 走 RemoteFailureOf，分类走 errors.As(SkipCauser)，
// 两条路必须对**两种**形态都成立，否则「有码」与「无码」会各丢一半能力。
func TestRemoteFailureOfSeesBothShapes(t *testing.T) {
	withCause := NewRemoteFailure("j1", "boom", FailureFacts{Stage: FailureStageApply,
		Cause: string(adapter.SkipCauseParamKeyNotFound), Warnings: []string{"w1"}})
	rf, ok := RemoteFailureOf(withCause)
	if !ok || rf.FailureStage() != FailureStageApply {
		t.Fatalf("带码形态应取回 apply 阶段，实际 (%+v,%v)", rf, ok)
	}
	if len(rf.FailureWarnings()) != 1 {
		t.Fatalf("告警必须能取回，实际 %v", rf.FailureWarnings())
	}

	noCause := NewRemoteFailure("j2", "boom", FailureFacts{Stage: FailureStageMeasure})
	rf2, ok := RemoteFailureOf(noCause)
	if !ok || rf2.FailureStage() != FailureStageMeasure {
		t.Fatalf("无码形态也应取回 measure 阶段，实际 (%+v,%v)", rf2, ok)
	}

	// 不是远端失败 ⇒ 明确 ok=false（不许就近归类）。
	if _, ok := RemoteFailureOf(errors.New("本地错误")); ok {
		t.Fatal("普通错误不该被认成远端失败")
	}
	if _, ok := RemoteFailureOf(nil); ok {
		t.Fatal("nil 不该被认成远端失败")
	}
}

// TestFailureFactsIsZero 钉住零值自证（零值 = 旧 worker）。
func TestFailureFactsIsZero(t *testing.T) {
	if !(FailureFacts{}).IsZero() {
		t.Fatal("零值 Facts 必须自证为空")
	}
	for name, facts := range map[string]FailureFacts{
		"stage":   {Stage: FailureStageApply},
		"cause":   {Cause: "X"},
		"warmup":  {WarmupKind: "Y"},
		"windows": {InsufficientWindows: true},
		"warns":   {Warnings: []string{"w"}},
	} {
		if facts.IsZero() {
			t.Fatalf("只填 %s 时不得自证为空（那会让旧 worker 判定把新事实当没有）", name)
		}
	}
}

// TestInfraFailureExitsCarryNoFacts 钉住「三个基础设施出口不填 Facts」（N36 §7-9）。
//
// 这条测的不是行为，而是**防「顺手补全」**：这个仓库里「为了让字段看起来完整而编一个值」
// 造成的事故已经够多了。硬塞一个 Stage 只有两条路 ——
//   ① 走 ClassifyApplySkip ⇒ `SkipRecord.Stage` 记成 apply，但错误发生在前置装配期，
//      而 `SkipStage` 没有 dispatch 取值（只有 Apply/Precheck/Measure）；
//   ② 在传输层判 ENVIRONMENT_NOT_READY ⇒ 改 ClassifyMeasureSkip 的映射（违反 §7-3）。
// 两条都比「留零值」更糟：零值 = 按 measure 分类 = 今天的行为。
func TestInfraFailureExitsCarryNoFacts(t *testing.T) {
	cases := []struct {
		name    string
		resolve func(string) (adapter.Adapter, error)
	}{
		{"解析器未配置", nil},
		{"解析报错", func(string) (adapter.Adapter, error) { return nil, errors.New("boom") }},
		{"解析为 nil", func(string) (adapter.Adapter, error) { return nil, nil }},
	}
	for _, tc := range cases {
		ex := NewExecutor(tc.resolve)
		res := ex.Execute(JobSpec{JobID: "j", AdapterID: "missing"})
		if res.Err() == nil {
			t.Fatalf("%s：应返回错误", tc.name)
		}
		if !res.Failure.IsZero() {
			t.Fatalf("%s：基础设施出口**不得**填 Facts（零值 = 按 measure 分类 = 今天的行为），实际 %+v",
				tc.name, res.Failure)
		}
		if cause := optimizer.ClassifyMeasureSkip(res.Err()); cause != adapter.SkipCauseUnclassified {
			t.Fatalf("%s：结论必须仍是未归因，实际 %q", tc.name, cause)
		}
	}
}
