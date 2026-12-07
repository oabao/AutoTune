package agent

// 本文件是 N45-e 的验收：源码候选的阶段失败必须进 Skips，而「未启用」不许进。
//
// # 为什么要测分流而不只测构造
//
// `sourceStageError` 的构造很容易测，但真正决定报告正确性的是**调用方怎么分流**：
//
//	把「未启用」也记成跳过 ⇒ 会计恒等式凭空多一条（预算里没有这个候选）
//	把「阶段失败」漏掉     ⇒ 报告少一个候选且 Skips 里找不到它（本项要修的原缺陷）
//
// 这两个错误都在分发层，不在构造层。所以主断言钉在 `routeSourceOutcome` 上 ——
// 它正是生产调用点调用的那一个函数（不是它的替身）。
//
// # 对照要求
//
// 每个断言都必须有「另一个分支不会发生」的对照，否则「恒定记录」或「恒定不记录」
// 的假实现也能通过。

import (
	"fmt"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
)

// TestRouteSourceOutcomeNotEnabledRecordsNothing 是分流的第一侧：
// 「未启用」**不许**产生 SkipRecord，但事件必须说出来（不能静默）。
func TestRouteSourceOutcomeNotEnabledRecordsNothing(t *testing.T) {
	cases := []error{
		newSourceNotEnabled("adapter 不支持源码优化"),
		newSourceNotEnabled("optimizer_source 未配置模型"),
		// 包装一层仍要认得（%w），否则调用链上一加包装就退化成「阶段失败」。
		fmt.Errorf("外层包装: %w", newSourceNotEnabled("optimizer_source 未配置模型")),
	}
	for _, err := range cases {
		var skips []optimizer.SkipRecord
		var events []string
		routeSourceOutcome(err, &skips, func(m string) { events = append(events, m) })

		if len(skips) != 0 {
			t.Fatalf("「未启用」不该产生跳过记录（会让会计恒等式凭空多一条），实际 %+v（err=%v）", skips, err)
		}
		if len(events) != 1 || !strings.Contains(events[0], "未启用") {
			t.Fatalf("「未启用」必须有一条事件且点明未启用，实际 %v", events)
		}
		if !IsSourceNotEnabled(err) {
			t.Fatalf("IsSourceNotEnabled 应认出 %v", err)
		}
	}
}

// TestRouteSourceOutcomeStageFailureIsRecorded 是分流的第二侧：
// 阶段失败必须记一条，且**码与位置原样搬运**（不在消费方重新归类）。
func TestRouteSourceOutcomeStageFailureIsRecorded(t *testing.T) {
	for _, stage := range AllSourceStages() {
		t.Run(string(stage), func(t *testing.T) {
			wantPos, wantCause := ClassifySourceStageFailure(stage)
			err := newSourceStageFailure(stage, "阶段 "+string(stage)+" 失败", fmt.Errorf("原始错误"))
			var skips []optimizer.SkipRecord
			routeSourceOutcome(err, &skips, func(string) {})
			if len(skips) != 1 {
				t.Fatalf("阶段失败必须记一条跳过记录，实际 %d 条", len(skips))
			}
			got := skips[0]
			if got.Stage != wantPos {
				t.Fatalf("位置必须原样搬运：期望 %q 实际 %q", wantPos, got.Stage)
			}
			if got.Cause != wantCause {
				t.Fatalf("码必须原样搬运（消费方不许重新归类）：期望 %q 实际 %q", wantCause, got.Cause)
			}
			if strings.TrimSpace(got.Reason) == "" {
				t.Fatal("Reason 不许为空（原文是排障第一手信息）")
			}
			if !strings.Contains(got.Reason, "原始错误") {
				t.Fatalf("Reason 必须带原始错误原文，实际 %q", got.Reason)
			}
			// Config 不能是空 map：空 map 在 JSON 里会消失，读者无法区分源码/参数候选。
			if got.Config["source"] != "source_optimization" {
				t.Fatalf("Config 必须带源码候选定位串，实际 %+v", got.Config)
			}
			// 位置必须是登记过的取值（否则报告里的 stage 会让读者无从解读）。
			if !got.Stage.Known() {
				t.Fatalf("位置 %q 不是登记过的取值", got.Stage)
			}
		})
	}
}

// TestClassifySourceStageFailureCoversAll 钉住分类的**完备性**与**方向**。
//
// # 为什么需要这条
//
// 分类一旦漏一个阶段，`default` 会把它归成「未归因」—— 报告上还是一条记录，
// 看不出问题，但「该修代码」与「该改候选」的处置就错了。所以必须：
//
//	① 每个登记过的阶段都必须被**显式**分支覆盖（不是靠 default）
//	② 两个方向的样本都必须存在（全环境 / 全候选 都是坏实现）
//	③ 未归因只允许出现在「确实不知道」的阶段上
func TestClassifySourceStageFailureCoversAll(t *testing.T) {
	// ① 直接检查分支：用「同阶段两次调用结果相同」+「不同阶段至少出现两种码」不充分，
	// 这里改成检查**每个阶段都不是走 default 落进未归因**（no_hotspot 除外）。
	var env, cand, unclass int
	for _, stage := range AllSourceStages() {
		pos, cause := ClassifySourceStageFailure(stage)
		if pos != optimizer.SkipStageApply {
			t.Fatalf("阶段 %q 的位置应为 APPLY（这些阶段都在测量之前），实际 %q", stage, pos)
		}
		switch cause {
		case adapter.SkipCauseEnvironmentNotReady:
			env++
		case adapter.SkipCauseCandidateDefect:
			cand++
		case adapter.SkipCauseUnclassified:
			unclass++
		default:
			t.Fatalf("阶段 %q 的码 %q 不在本函数的判据表里（新增码必须显式加入并写理由）", stage, cause)
		}
	}
	// ② 三个方向都要有样本。
	if env == 0 || cand == 0 {
		t.Fatalf("分类必须有环境侧与候选侧两侧样本，实际 env=%d cand=%d", env, cand)
	}
	// ③ 未归因只允许 no_hotspot 一个来源。
	if unclass != 1 {
		t.Fatalf("未归因只应来自「找不到热点」这一格（不知道是谁的事），实际 %d 个阶段", unclass)
	}
	if _, cause := ClassifySourceStageFailure(srcStageNoHotspot); cause != adapter.SkipCauseUnclassified {
		t.Fatal("找不到热点必须保持未归因（它可能是程序形状，也可能是平台没采到证据）")
	}
	// 对照组：未登记的阶段必须落未归因，**不许**就近归到已知类别。
	if _, cause := ClassifySourceStageFailure(sourceStage("__no_such_stage__")); cause != adapter.SkipCauseUnclassified {
		t.Fatalf("未登记阶段必须如实留空，实际 %q", cause)
	}
}

// TestClassifySourceStageFailurePinsEachStage 是 M8 变异暴露出的缺口补丁。
//
// # 为什么必须有这条（真实踩到的假绿）
//
// 上一条用例统计「环境侧个数 / 候选侧个数」，两边各 4 与 3。把 `tamper`
// 从候选侧挪到环境侧后，**两边数量互换但仍然都 > 0** ⇒ 用例全绿，而
// 「候选改了测试」从此被归成「环境问题，可重试」—— 恰好是最该修方向的那一格。
//
// 教训与项目里已有的规则同源：**复合谓词（计数 > 0）只能覆盖最容易命中的分支**，
// 必须逐项钉死期望值，否则改坏一格的代价被另一格的余量抵消。
func TestClassifySourceStageFailurePinsEachStage(t *testing.T) {
	env, cand, unclass := adapter.SkipCauseEnvironmentNotReady,
		adapter.SkipCauseCandidateDefect, adapter.SkipCauseUnclassified
	want := map[sourceStage]adapter.SkipCause{
		srcStageParse:      env,
		srcStageWorktree:   env,
		srcStageAgent:      env,
		srcStagePropose:    env,
		srcStageTamper:     cand, // ← M8 就是这一格被换走而没人发现
		srcStageApplyPatch: cand,
		srcStageBuild:      cand,
		srcStageNoHotspot:  unclass,
	}
	// 完备性：登记的阶段必须与期望表**完全一致**（双向，多一个少一个都红）。
	if len(want) != len(AllSourceStages()) {
		t.Fatalf("期望表 %d 项，登记阶段 %d 项 —— 新增阶段必须同时写期望码", len(want), len(AllSourceStages()))
	}
	for _, stage := range AllSourceStages() {
		exp, ok := want[stage]
		if !ok {
			t.Fatalf("阶段 %q 没有期望码（新增阶段必须显式写进本表）", stage)
		}
		if _, got := ClassifySourceStageFailure(stage); got != exp {
			t.Fatalf("阶段 %q 的分类变了：期望 %q 实际 %q。\n"+
				"改之前请确认：执行面失败才可重试；候选内容失败重试无意义；"+
				"不知道是谁的事就留未归因", stage, exp, got)
		}
	}
}

// TestSourceStageNamesAreDistinct 防「两个阶段共用一个名字」导致分类表被静默合并。
func TestSourceStageNamesAreDistinct(t *testing.T) {
	seen := map[sourceStage]bool{}
	for _, s := range AllSourceStages() {
		if string(s) == "" {
			t.Fatal("阶段名不许为空")
		}
		if seen[s] {
			t.Fatalf("阶段名 %q 重复", s)
		}
		seen[s] = true
	}
	if len(seen) < 8 {
		t.Fatalf("登记的阶段数少于源码优化真实失败出口数（应为 8），实际 %d", len(seen))
	}
}

// TestRouteSourceOutcomeMeasuredFailureIsNotSkip 是第三侧（最容易被改坏的一侧）：
// 正确性验证失败**不是**跳过。
//
// 它测了、只是结论不是「通过」—— 归进 Skips 会让同一件事在报告里出现两栏
// （既像「没测成」又像「测了不可信」），读者无法判断该信哪一栏。
func TestRouteSourceOutcomeMeasuredFailureIsNotSkip(t *testing.T) {
	// 注意：这正是 agent.go 里 RunTests 失败时时保留的**原错误形态**（普通 fmt.Errorf）。
	err := fmt.Errorf("正确性验证失败: %s", "期望 42 实际 41")
	var skips []optimizer.SkipRecord
	var events []string
	routeSourceOutcome(err, &skips, func(m string) { events = append(events, m) })

	if len(skips) != 0 {
		t.Fatalf("正确性失败属于「测了但结论不可信」，不该记成跳过，实际 %+v", skips)
	}
	if len(events) != 1 {
		t.Fatalf("仍必须有一条事件（不能静默），实际 %v", events)
	}
	if IsSourceNotEnabled(err) {
		t.Fatal("普通错误不该被认出「未启用」")
	}
	// 对照：同一段文案如果被**误**包成阶段失败，就必须记 —— 说明判定靠的是类型不是文案。
	wrapped := newSourceStageFailure(srcStageBuild, "正确性验证失败", nil)
	var skips2 []optimizer.SkipRecord
	routeSourceOutcome(wrapped, &skips2, func(string) {})
	if len(skips2) != 1 {
		t.Fatal("对照组失败：判定只看类型（结构化载体），不看文案")
	}
}

// TestSourceStageErrorKeepsWrappedChain 钉住「原文不丢」。
func TestSourceStageErrorKeepsWrappedChain(t *testing.T) {
	inner := fmt.Errorf("tsc: error TS2304")
	se := newSourceStageFailure(srcStageBuild, "编译失败", inner)
	if !strings.Contains(se.Error(), "TS2304") {
		t.Fatalf("文案必须带原始错误原文，实际 %q", se.Error())
	}
	if se.Unwrap() == nil || se.Unwrap().Error() != inner.Error() {
		t.Fatal("Unwrap 必须保留原始错误链")
	}
	// 无原始错误时不应产出「：」尾巴。
	bare := newSourceStageFailure(srcStageBuild, "编译失败", nil)
	if strings.HasSuffix(bare.Error(), "：") {
		t.Fatalf("无原始错误时不该留下分隔符：%q", bare.Error())
	}
}

// TestRouteSourceOutcomeAppendsToExistingSkips 确保源码候选的跳过记录**累加**在
// 参数候选之后，而不是覆盖。
//
// 覆盖型 bug 在真机上表现是「报告里只有源码候选的跳过，参数候选全不见了」——
// 而两者共用一个切片，这是本项唯一会改动既有会计恒等式的地方。
func TestRouteSourceOutcomeAppendsToExistingSkips(t *testing.T) {
	skips := []optimizer.SkipRecord{{
		CandidateID: "c-1",
		Stage:       optimizer.SkipStagePrecheck,
		Cause:       adapter.SkipCauseDependencyBlocked,
		Reason:      "依赖不可达",
	}}
	routeSourceOutcome(newSourceStageFailure(srcStageBuild, "编译失败", nil), &skips, func(string) {})

	if len(skips) != 2 {
		t.Fatalf("必须累加（参数候选 1 条 + 源码候选 1 条），实际 %d 条", len(skips))
	}
	if skips[0].CandidateID != "c-1" {
		t.Fatal("原有记录不许被覆盖/重排")
	}
}

// TestNilErrorRoutesNothing 是空转守卫：成功路径不许产生任何记录或事件。
func TestNilErrorRoutesNothing(t *testing.T) {
	var skips []optimizer.SkipRecord
	var events []string
	routeSourceOutcome(nil, &skips, func(m string) { events = append(events, m) })
	if len(skips) != 0 || len(events) != 0 {
		t.Fatalf("成功路径不该产生记录/事件，实际 skips=%v events=%v", skips, events)
	}
}
