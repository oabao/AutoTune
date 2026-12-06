package controlplane

// F12 修复后的正向契约测试。
//
// 复现文件（f12_warmup_scope_repro_test.go）证明「文案不再参与判定」；
// 本文件证明「结构化信号**真的**参与判定」——
// 只证明前者会得到一个「什么都不判」的假修复（永远 UNKNOWN）。
//
// 双向都要守：
//
//	文案像 ALL、结构化说 FIRST_ROUND ⇒ FIRST_ROUND（结构化赢）
//	文案像 FIRST_ROUND、结构化说 STEADY_STATE ⇒ ALL（结构化赢）
//	没有结构化 ⇒ UNKNOWN（不知道就说不知道）

import (
	"context"
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// TestF12StructuredStageDecidesScope 证明结构化字段压过文案。
//
// 每条用例的 Reason 都**故意**和期望结论相反：
// 若实现里还残留任何 Reason 匹配，这些用例必然失败。
func TestF12StructuredStageDecidesScope(t *testing.T) {
	cases := []struct {
		name   string
		stage  WarmupFailureStage
		reason string
		want   experiment.WarmupScope
	}{
		{
			name:   "结构化说首轮，文案像整体崩溃",
			stage:  WarmupFailureStageFirstRound,
			reason: "崩溃 crash panic 重连 抖动 不稳定", // 旧实现会判 ALL
			want:   experiment.WarmupScopeFirstRound,
		},
		{
			name:   "结构化说稳态，文案像首轮",
			stage:  WarmupFailureStageSteadyState,
			reason: "首轮 first round 冷启动 首次", // 旧实现会判 FIRST_ROUND
			want:   experiment.WarmupScopeAll,
		},
		{
			name:   "未提供结构化信号",
			stage:  WarmupFailureStageUnspecified,
			reason: "首轮预热超时",
			want:   experiment.WarmupScopeUnknown,
		},
		{
			name:   "未登记的阶段取值",
			stage:  WarmupFailureStage("SOMETHING_NEW"),
			reason: "首轮预热超时",
			want:   experiment.WarmupScopeUnknown,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := warmupScopeOf(&WarmupOutput{
				Degraded:     true,
				FailureStage: c.stage,
				Reason:       c.reason,
			})
			if got != c.want {
				t.Fatalf("FailureStage=%q Reason=%q ⇒ %s，期望 %s",
					c.stage, c.reason, got, c.want)
			}
		})
	}
}

// TestF12NilWarmupIsNotDegraded 对照：nil / 非降级 ⇒ ALL（= 不限制范围）。
func TestF12NilWarmupIsNotDegraded(t *testing.T) {
	if got := warmupScopeOf(nil); got != experiment.WarmupScopeAll {
		t.Fatalf("nil 预热结果应 ALL（不是降级，无需限制），实际 %s", got)
	}
	if got := warmupScopeOf(&WarmupOutput{}); got != experiment.WarmupScopeAll {
		t.Fatalf("未降级应 ALL，实际 %s", got)
	}
}

// ---------- RunWarmup 侧：结构化信号从哪来 ----------

// f12ResultWarmer 返回固定 adapter.Result，用于验证 Data 上报通道。
type f12ResultWarmer struct{ res *adapter.Result }

func (w *f12ResultWarmer) Warmup(_ context.Context) (*adapter.Result, error) {
	return w.res, nil
}

// TestF12RunWarmupReadsStageFromAdapterData 证明上报通道打通。
//
// 失败通过 res.Status != SUCCESS 表达（不是 err），
// 阶段通过 res.Data[WarmupFailureStageKey] 表达 —— 两者都是结构化输入。
func TestF12RunWarmupReadsStageFromAdapterData(t *testing.T) {
	for _, stage := range []string{"FIRST_ROUND", "STEADY_STATE", "  first_round  "} {
		w := &f12ResultWarmer{res: &adapter.Result{
			Status: adapter.StatusFailed,
			Error:  "warmup failed",
			Data:   map[string]interface{}{WarmupFailureStageKey: stage},
		}}
		out, err := RunWarmup(context.Background(), w, WarmupInput{
			WarmupSeconds: 10,
			Policy:        WarmupPolicyWarnAndContinue,
		})
		if err != nil {
			t.Fatalf("stage=%q WARN 策略不应报错: %v", stage, err)
		}
		if out.FailureStage == WarmupFailureStageUnspecified {
			t.Fatalf("上报 %q 后 FailureStage 仍为未提供 ⇒ 通道没打通", stage)
		}
	}
}

// TestF12RunWarmupRejectsUnusableStageValue 证明坏输入不被当成信号。
//
// 上报方给错值/错类型时必须留空 ⇒ UNKNOWN。
// 若这里「猜」了一个，就等于把缺陷换个地方重犯。
func TestF12RunWarmupRejectsUnusableStageValue(t *testing.T) {
	bad := []interface{}{
		"BANANA",
		"",
		42,
		[]string{"FIRST_ROUND"},
		nil,
	}
	for _, v := range bad {
		w := &f12ResultWarmer{res: &adapter.Result{
			Status: adapter.StatusFailed,
			Error:  "warmup failed",
			Data:   map[string]interface{}{WarmupFailureStageKey: v},
		}}
		out, err := RunWarmup(context.Background(), w, WarmupInput{
			WarmupSeconds: 10,
			Policy:        WarmupPolicyWarnAndContinue,
		})
		if err != nil {
			t.Fatalf("v=%v 不应报错: %v", v, err)
		}
		if out.FailureStage != WarmupFailureStageUnspecified {
			t.Fatalf("上报值 %#v 不可用，FailureStage 却成了 %q（不许猜）",
				v, out.FailureStage)
		}
		if got := warmupScopeOf(&out); got != experiment.WarmupScopeUnknown {
			t.Fatalf("v=%v ⇒ 范围 %s，应为 UNKNOWN", v, got)
		}
	}
}

// TestF12RunWarmupMissingStageKeyStaysUnspecified 覆盖「有 Result 但没有该键」。
//
// 这与「Result 为 nil」是**不同分支**：前者说明 Adapter 报了结果、
// 只是没报阶段；后者连结果都没有。两者都必须留空，
// 但只有分别测到才能保证两条分支都没被写成「兜底一个默认值」。
func TestF12RunWarmupMissingStageKeyStaysUnspecified(t *testing.T) {
	results := []*adapter.Result{
		{Status: adapter.StatusFailed, Error: "warmup failed"},                                 // Data == nil
		{Status: adapter.StatusFailed, Error: "warmup failed", Data: map[string]interface{}{}}, // 空 Data
		{Status: adapter.StatusFailed, Error: "warmup failed", Data: map[string]interface{}{
			"something_else": "value", // 有 Data 但无该键
		}},
	}
	for _, res := range results {
		out, err := RunWarmup(context.Background(), &f12ResultWarmer{res: res}, WarmupInput{
			WarmupSeconds: 10,
			Policy:        WarmupPolicyWarnAndContinue,
		})
		if err != nil {
			t.Fatalf("WARN 策略不应报错: %v", err)
		}
		if out.FailureStage != WarmupFailureStageUnspecified {
			t.Fatalf("Data=%v 没有阶段键，FailureStage 却成了 %q（凭空补值）",
				res.Data, out.FailureStage)
		}
		if got := warmupScopeOf(&out); got != experiment.WarmupScopeUnknown {
			t.Fatalf("Data=%v ⇒ 范围 %s，应为 UNKNOWN", res.Data, got)
		}
	}
}

// TestF12RunWarmupIgnoresWordingForStage 证明 RunWarmup 不从错误文案推阶段。
//
// 覆盖降级路径与阻断路径两种：无论走哪条，FailureStage 都必须是「未提供」。
func TestF12RunWarmupIgnoresWordingForStage(t *testing.T) {
	wordings := []string{
		"首轮预热超时",                   // 降级路径
		"crash on the first round", // 阻断路径（crashed 关键字）
		"panic: runtime error",     // 阻断路径（候选崩溃）
		"steady state flapping",    // 降级路径
	}
	for _, w := range wordings {
		// 阻断路径会返回 error，这里只关心 out.FailureStage ——
		// RunWarmup 在分流**之前**就已填好结构化信号。
		out, _ := RunWarmup(context.Background(), &f12Warmer{err: errors.New(w)}, WarmupInput{
			WarmupSeconds: 10,
			Policy:        WarmupPolicyWarnAndContinue,
		})
		if out.FailureStage != WarmupFailureStageUnspecified {
			t.Fatalf("文案 %q 被当成结构化信号 ⇒ FailureStage=%q", w, out.FailureStage)
		}
	}
}

// ---------- 归因：强证据优先，弱证据兜底 ----------

// f12CodedCrash 是「Code 说依赖不可达，但文案像候选 panic」的错误。
//
// 真实场景：依赖进程自己 panic，报错文本里带 "panic: "。
// 只靠关键词会把这件事算到候选头上 —— 候选被永久淘汰，且无法修复。
func TestF12AttributionPrefersStructuredKind(t *testing.T) {
	err := &codedErr{
		code: CodeDependencyUnavailable,
		msg:  "连接依赖失败：panic: goroutine died (dependency side)",
	}
	kind := warmupFailureKindOf(err)
	if kind != WarmupFailureKindDependency {
		t.Fatalf("Code=DEPENDENCY_UNAVAILABLE 应映射 Dependency，实际 %q", kind)
	}
	if candidateAttributableWarmupFailure(kind, err.Error()) {
		t.Fatal("结构化说依赖不可达，却被文案里的 panic 翻案归罪候选")
	}
}

// TestF12AttributionKeywordFallbackPreserved 证明弱证据路径没被删掉。
//
// 没有 Code 的旧 Adapter 仍然只能靠关键词 —— 这条路径必须保留，
// 否则所有旧 Adapter 的候选崩溃都会被记成 infra，坏候选永远换不掉。
func TestF12AttributionKeywordFallbackPreserved(t *testing.T) {
	if !candidateAttributableWarmupFailure(
		WarmupFailureKindUnspecified, "panic: runtime error: index out of range") {
		t.Fatal("无结构化码时应退回关键词表识别候选 panic")
	}
	if candidateAttributableWarmupFailure(
		WarmupFailureKindUnspecified, "connection refused") {
		t.Fatal("无结构化码时依赖不可达不应归罪候选")
	}
}

// TestF12AttributionKindMatrix 覆盖全部 Kind 的归因方向。
func TestF12AttributionKindMatrix(t *testing.T) {
	cases := []struct {
		kind WarmupFailureKind
		msg  string
		want bool
	}{
		{WarmupFailureKindCandidateDefect, "随便写点什么都算候选问题", true},
		{WarmupFailureKindDependency, "panic: dependency crashed", false},
		{WarmupFailureKindInfrastructure, "panic: worker died", false},
		{WarmupFailureKindUnknown, "panic: unknown", false},
		{WarmupFailureKindUnspecified, "panic: candidate", true},
	}
	for _, c := range cases {
		if got := candidateAttributableWarmupFailure(c.kind, c.msg); got != c.want {
			t.Errorf("kind=%q msg=%q ⇒ %v，期望 %v", c.kind, c.msg, got, c.want)
		}
	}
}

// ---------- 报告可追溯 ----------

// TestF12ScopeNoteExplainsMissingSignal 证明「按全部轮次处理」有据可查。
//
// 只给结论不给依据时，用户无法区分「平台不敢判」与「平台判错了」。
func TestF12ScopeNoteExplainsMissingSignal(t *testing.T) {
	w := &WarmupOutput{Degraded: true, Reason: "预热降级"}
	note := warmupScopeNoteOf(w)
	if note == "" {
		t.Fatal("未提供结构化信号时必须说明，否则报告里只有一个保守结论")
	}
	if !strings.Contains(note, WarmupFailureStageKey) {
		t.Fatalf("说明里应指出缺哪个结构化键: %q", note)
	}

	// 有结构化依据时也要说清依据是什么（不能只说「未知」）
	w2 := &WarmupOutput{Degraded: true, FailureStage: WarmupFailureStageFirstRound}
	if note := warmupScopeNoteOf(w2); !strings.Contains(note, "FIRST_ROUND") {
		t.Fatalf("有结构化依据时应指出取值: %q", note)
	}
}

// TestF12CollectMetricsHonoursStructuredScope 是**端到端行为**断言。
//
// 结构化说 FIRST_ROUND ⇒ 只有首轮被标降级、被排除，第 2/3 轮仍是干净样本。
// 这是本缺陷真正的业务后果：旧实现把「首轮」猜错时，
// 要么全标降级（白扔样本），要么把污染样本当干净数据。
func TestF12CollectMetricsHonoursStructuredScope(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})
	in := &StageOutput{
		Warmup: &WarmupOutput{
			Degraded:     true,
			FailureStage: WarmupFailureStageFirstRound,
			// 文案故意写成「整体崩溃」，证明它不参与判定
			Reason: "崩溃 crash 重连",
		},
		Samples: []experiment.MetricSample{
			experiment.NewMetricSample(1, map[string]float64{"m": 1}),
			experiment.NewMetricSample(2, map[string]float64{"m": 2}),
			experiment.NewMetricSample(3, map[string]float64{"m": 3}),
		},
	}
	out, st, code, reason := h(in, experiment.NodeCollectMetrics)
	carried, ok := out.(*StageOutput)
	if !ok || carried == nil || carried.Selection == nil {
		t.Fatalf("缺选择结果: %T", out)
	}
	if carried.Selection.DegradedExcluded != 1 {
		t.Fatalf("FIRST_ROUND 应只排除首轮 1 个降级样本，实际排除 %d 个（%s/%s %s）",
			carried.Selection.DegradedExcluded, st, code, reason)
	}
	for _, s := range carried.Selection.Primary {
		if s.Round == 1 {
			t.Fatal("第 1 轮应被排除")
		}
		if s.WarmupDegraded {
			t.Fatalf("第 %d 轮不该被标降级（首轮之外未受影响）", s.Round)
		}
	}
	if carried.ScopeNote == "" {
		t.Fatal("应留下范围判定依据")
	}
}

// TestF12CollectMetricsDegradesAllWhenStageMissing 是上一条的对照组。
//
// 缺结构化信号 ⇒ UNKNOWN ⇒ 归一 ALL ⇒ 全部样本被排除。
// 「不知道」的代价是保守，不是静默放行。
func TestF12CollectMetricsDegradesAllWhenStageMissing(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
	})
	in := &StageOutput{
		Warmup: &WarmupOutput{Degraded: true, Reason: "首轮预热超时"}, // 文案说首轮，但没结构化信号
		Samples: []experiment.MetricSample{
			experiment.NewMetricSample(1, map[string]float64{"m": 1}),
			experiment.NewMetricSample(2, map[string]float64{"m": 2}),
			experiment.NewMetricSample(3, map[string]float64{"m": 3}),
		},
	}
	out, _, _, _ := h(in, experiment.NodeCollectMetrics)
	carried := out.(*StageOutput)
	if carried.Selection.DegradedExcluded != 3 {
		t.Fatalf("未知范围应全部排除（宁少用不误用），实际排除 %d 个",
			carried.Selection.DegradedExcluded)
	}
	if !strings.Contains(carried.ScopeNote, WarmupFailureStageKey) {
		t.Fatalf("ScopeNote 应指出缺结构化信号: %q", carried.ScopeNote)
	}
}
