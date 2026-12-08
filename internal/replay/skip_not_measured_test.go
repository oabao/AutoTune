package replay

// 本文件是 T05-R2（N45）的验收：**全部候选都在测量前被跳过**时，
// 回放不得把「什么都没测成」读成「策略退化」。
//
// # ⚠️ P1-fix 之后的走向（读本文件前先看这段）
//
// N45-c 起，「全部候选都被跳过」**不再走 R2 门**：`engine.Run` 在 `len(evals)==0` 时
// 直接返回 `NoMeasurementError`，replay 走 `engine.Run` 返回 err 的失败分支。
// 所以本文件里那条「全跳过」用例断言的是**引擎文案**（见下方 `TestReplaySkipsWhenAllCandidatesSkippedBeforeMeasuring`
// 的注释），R2 在今天的**唯一可命中形态**是「跳过一部分、其余也没拿到定论」——
// 那一格由 `undecided_skip_test.go` 的 `TestReplayPrefersSkipGateWhenPartiallySkipped`
// 与 `TestReplayStillJudgesRegressionWhenPartiallySkipped` 守着。
//
// 这里保留原文件名与用例名：它们记录的是当初的缺陷形态（跳过之后前沿为空），
// 改名会让历史决策记录失去锚点。但**判据归属已变**，别照文件名去 executor 里找「全跳过」。
//
// # 要修的缺陷
//
// 与 T06 是同一个病，只是走过另一条门：T06 堵的是「资格剥夺后前沿为空」，
// 这里堵的是「跳过之后前沿为空」。两者都表现为 Improvement 全 0、ParetoFront 空，
// 而回放若照常判定，就会把「**无法评价**」读成「**评价为退化**」并据此降级策略。
//
// # 三条纪律
//
//	① 有跳过 + front 空 + 无剥夺 + 有未决 ⇒ Skipped（Error 非空），不判退化
//	② 原因必须进 Notices（controlplane.replayNoticesOf 只读 Notices，不读 Error）
//	③ 判据不得放宽：真有候选被测且都退化时，仍然必须判退化（不得被本分支吞掉）

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/meta"
	"rsi-platform/internal/optimizer"
)

// skipAllCandidatesAdapter 让**每一个候选**在应用配置时被拒（带码）。
//
// 为什么这样能构造出「全跳过但基线成立」：基线采集不走 ApplyConfiguration
// （它直接用 ctx.Configuration 起测），所以基线照常成功；而候选循环每个候选都要先
// apply，于是全部在 APPLY 阶段被跳过 —— 正是 R2 要求的形态。
type skipAllCandidatesAdapter struct {
	*fakeAdapter
}

func (a *skipAllCandidatesAdapter) ApplyConfiguration(_ *adapter.Context, _ map[string]interface{}) (*adapter.Result, error) {
	// 用带码失败模拟「参数校验拒绝」：确定性失败，重试无意义。
	return adapter.NewFailedResultWithCause(adapter.SkipCauseCandidateParamRejected,
		"test-adapter 未声明参数 \"workers\""), nil
}

// TestReplaySkipsWhenAllCandidatesSkippedBeforeMeasuring 是 ① 与 ②。
func TestReplaySkipsWhenAllCandidatesSkippedBeforeMeasuring(t *testing.T) {
	art := newTestArtifact("task-n45-all-skipped")
	// 工件自带门槛 ⇒ 不产生「回落」说明，Notices 里只剩本用例关心的那一条。
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	var emitted []string
	ex := NewReplayExecutor(ExecutorOpts{Emit: func(taskID, message string) {
		emitted = append(emitted, taskID+"|"+message)
	}})

	res, err := ex.Execute(art, newTestScope("grid"), &skipAllCandidatesAdapter{fakeAdapter: &fakeAdapter{}})
	if err != nil {
		t.Fatalf("Execute 返回错误（这属于「无法评价」，不是编程错误）: %v", err)
	}

	// ① Skipped：Error 非空 ⇒ 不进 SuccessRate/Regression 分母，计入 SkippedTasks。
	if res.Error == "" {
		t.Fatalf("全部候选在测量前被跳过 ⇒ 必须是 Skipped（Error 非空），实际成功：%+v", res)
	}
	if res.Regression {
		t.Fatal("Skipped 不得判为退化：那会让平台按一条假结论降级策略")
	}
	if res.Improved {
		t.Fatal("Skipped 也不得判为改善")
	}
	// ② 原因必须进 Notices（用户可见说明只来自这里）。
	if len(res.Notices) == 0 {
		t.Fatalf("Skipped 的原因必须进 Notices：%+v", res)
	}
	// ★ N45-c 之后这条走的是 `engine.Run` 的**失败分支**：文案来自引擎
	// （`NoMeasurementError`），不再由 replay 自己拼。所以不再断言「不是策略退化」那句 ——
	// 那条读法现在由**结构**排除：`Regression == false` + `Error != ""`（上面已断言），
	// 而且 Improvement 根本没被计算（引擎没产报告）。
	//
	// 要求不变：文案必须说清「什么都没测成」并且带出原因码。
	if !strings.Contains(res.Notices[0], "未产出任何测量结果") {
		t.Fatalf("文案必须说清「什么都没测成」而不是「退化」: %q", res.Notices[0])
	}
	if !strings.Contains(res.Notices[0], "CANDIDATE_PARAM_REJECTED") {
		t.Fatalf("文案必须带出具体原因码（用户据此知道该换候选还是该重跑）: %q", res.Notices[0])
	}
	// ★ 用户可见原因的唯一出口是 Notices，而 Error 与它必须**是同一句**
	// （两套措辞迟早不一致：判定用一句、解释用另一句，比只有一句更难排查）。
	if res.Error != res.Notices[0] {
		t.Fatalf("Error 与 Notices 必须同源同文（不允许两套措辞）：Error=%q Notices=%q",
			res.Error, res.Notices)
	}
	if len(emitted) == 0 {
		t.Fatal("Skipped 必须 emit（否则用户只看到一条没有原因的跳过）")
	}
	t.Logf("回放读法：%s", res.Notices[0])
	// ③ 文案不得写「基础设施失败」：跳过里含确定性原因（参数被拒），
	// 那会让运维去查沙箱与网络，而真正该做的是换候选 / 改声明。
	if strings.Contains(res.Error, "基础设施") {
		t.Fatalf("文案不得写成「基础设施失败」（跳过里有确定性原因）: %q", res.Error)
	}
}

// TestReplayStillJudgesRegressionWhenNothingWasSkipped 是 ③：判据不得放宽。
//
// 这是本判据**唯一可区分**的场景（与 T06 的「front 空但无剥夺」同理）：
// 若把判据写成「front 空就 Skipped」，它立刻红 —— 那会把「策略真的退化」
// 谎报成「无法评价」，方向比原缺陷更糟（原缺陷是多报退化，改错是漏报退化）。
func TestReplayStillJudgesRegressionWhenNothingWasSkipped(t *testing.T) {
	art := newTestArtifact("task-n45-regression")
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	res, err := ex.Execute(art, newTestScope("grid"), &worseAfterBaselineAdapter{fakeAdapter: &fakeAdapter{}})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("没有跳过时不得判 Skipped（否则漏报退化）: %s", res.Error)
	}
	if !res.Regression {
		t.Fatalf("所有候选都比基线差 ⇒ 应判退化，实际 %+v", res)
	}
	if len(res.Notices) != 0 {
		t.Fatalf("没有跳过与剥夺时不该有说明: %v", res.Notices)
	}
}

// TestSkipCauseCodesOfShowsUnclassifiedExplicitly 断言未归因在回放文案里显形。
//
// 省略未归因会让「归因链断了」看起来像「没有问题」—— 而这一版最要紧的度量
// 恰恰是「还有多少跳过没被归因」。
func TestSkipCauseCodesOfShowsUnclassifiedExplicitly(t *testing.T) {
	report := optimizerReportForSkipTest()
	got := skipCauseCodesOf(report)
	if !strings.Contains(got, "未归因×2") {
		t.Fatalf("未归因必须显形（记成 未归因×N），实际 %q", got)
	}
	if !strings.Contains(got, "DEPENDENCY_BLOCKED×1") {
		t.Fatalf("已知码必须带计数，实际 %q", got)
	}
	// 顺序固定（排序）：DEPENDENCY_BLOCKED 在「未归因」之前（ASCII 小于中文）。
	if strings.Index(got, "DEPENDENCY_BLOCKED") > strings.Index(got, "未归因") {
		t.Fatalf("码清单必须稳定排序，实际 %q", got)
	}
	if got := skipCauseCodesOf(nil); got != "无跳过记录" {
		t.Fatalf("nil 报告应给出可读说明，实际 %q", got)
	}
}

// 小的构造辅助，避免在断言里写一大段字面量。
func optimizerReportForSkipTest() *optimizer.Report {
	return &optimizer.Report{
		SkipsTotal: 3,
		SkipCounts: map[string]int{"": 2, "DEPENDENCY_BLOCKED": 1},
	}
}

// firstApplyFailsUnverifiedAdapter 让**第一个**候选在 apply 阶段被拒，其余候选照常测量，
// 但整个 Adapter 没有回滚核验能力 ⇒ 其余候选全部失去资格。
//
// 用它构造「既跳过又剥夺」的那一格：两个分支都命中时，必须由**更具体**的那条
// （资格剥夺）给出原因 —— 因为「测了但数据不可用」比「有一个候选没测」更贴近
// 本次回放无法评价的真实原因。
type firstApplyFailsUnverifiedAdapter struct {
	*unverifiedRollbackAdapter
	applies int
}

func (a *firstApplyFailsUnverifiedAdapter) ApplyConfiguration(ctx *adapter.Context,
	cfg map[string]interface{}) (*adapter.Result, error) {
	a.applies++
	if a.applies == 1 {
		return adapter.NewFailedResultWithCause(adapter.SkipCauseCandidateParamRejected,
			"夹具：第一个候选被参数校验拒绝"), nil
	}
	return a.unverifiedRollbackAdapter.fakeAdapter.ApplyConfiguration(ctx, cfg)
}

// TestReplayPrefersDisqualificationWhenBothSkipAndDisqualificationPresent 守 R2 的第三个条件。
//
// 变异实测：把 `QualificationsDisqualified == 0` 从 R2 的条件里去掉后，
// 原有全部用例仍是绿的 —— 说明「既跳过又剥夺」这一格没人守。
// 丢了它，回放会把一份**有明确资格结论**（数据不可用）的报告说成「全被跳过了」，
// 用户会去查「为什么候选被跳过」，而真因是「Adapter 提供不了可核验的数据」。
func TestReplayPrefersDisqualificationWhenBothSkipAndDisqualificationPresent(t *testing.T) {
	art := newTestArtifact("task-n45-skip-and-disqualified")
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	ad := &firstApplyFailsUnverifiedAdapter{unverifiedRollbackAdapter: &unverifiedRollbackAdapter{fakeAdapter: &fakeAdapter{}}}
	res, err := ex.Execute(art, newTestScope("grid"), ad)
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if res.Error == "" {
		t.Fatalf("候选全部不可用 ⇒ 必须是 Skipped: %+v", res)
	}
	if len(res.Notices) == 0 {
		t.Fatal("Skipped 的原因必须进 Notices")
	}
	// 命中两格时，原因必须是「资格」那条（更具体），不是「有跳过」那条。
	if !strings.Contains(res.Notices[0], "资格") {
		t.Fatalf("既有跳过又有剥夺时应由资格剥夺给出原因，实际 %q", res.Notices[0])
	}
	// ★ P1-fix 之后 R2 的文案不再写「全部被跳过 / 什么都没测成」（那对它的可命中形态
	// 是假话），所以这里改钉「不许出现 R2 的那句特征」——断言强度不变，锚点跟着文案走。
	if strings.Contains(res.Notices[0], "在测量前被跳过") {
		t.Fatalf("不得把「数据不可用」说成「有候选被跳过」（处置方向完全不同）: %q", res.Notices[0])
	}
}

// TestEverySkippedPathWritesNotices 守「Error 有值但用户看不到」这整类。
//
// # 为什么要有这条（而不是靠上面的单条用例）
//
// N45-c 之后 `engine.Run` 在「全部跳过」时直接返回 err ⇒ replay 走**失败分支**，
// 而那条分支当时只写 `Error`、`Notices` 为空 ⇒ 用户看到一片空白
// （`controlplane.replayNoticesOf` 只读 Notices，完全不读 Error）。
//
// 同一个病还有其他入口：作用域无策略、重建上下文失败、工件缺 Goal。
// 这条用例把「Skipped ⇒ Notices 非空 且 Error == Notices[0] 且 emit 过」变成对**所有**
// 提前返回路径的统一要求 —— 新增一条 Skipped 分支时漏写 Notices，两条断言里至少红一条。
func TestEverySkippedPathWritesNotices(t *testing.T) {
	cases := []struct {
		name  string
		build func(t *testing.T) (*ReplayArtifact, *meta.Registry, adapter.Adapter)
	}{
		{
			name: "作用域无策略",
			build: func(t *testing.T) (*ReplayArtifact, *meta.Registry, adapter.Adapter) {
				return newTestArtifact("task-no-strategy"), meta.NewRegistry(), &fakeAdapter{}
			},
		},
		{
			name: "工件缺 Goal",
			build: func(t *testing.T) (*ReplayArtifact, *meta.Registry, adapter.Adapter) {
				art := newTestArtifact("task-no-goal")
				art.Goal = nil
				return art, newTestScope("grid"), &fakeAdapter{}
			},
		},
		{
			name: "全部跳过（engine.Run 失败分支）",
			build: func(t *testing.T) (*ReplayArtifact, *meta.Registry, adapter.Adapter) {
				return newTestArtifact("task-all-skip"), newTestScope("grid"),
					&skipAllCandidatesAdapter{fakeAdapter: &fakeAdapter{}}
			},
		},
	}
	for _, tc := range cases {
		art, scope, ad := tc.build(t)
		var emitted []string
		ex := NewReplayExecutor(ExecutorOpts{Emit: func(taskID, msg string) {
			emitted = append(emitted, msg)
		}})
		res, err := ex.Execute(art, scope, ad)
		if err != nil {
			t.Fatalf("%s：Execute 不应返回编程错误：%v", tc.name, err)
		}
		if res.Error == "" {
			t.Fatalf("%s：应判 Skipped（Error 非空）", tc.name)
		}
		if len(res.Notices) == 0 {
			t.Fatalf("%s：Skipped 的原因必须进 Notices（用户可见唯一出口）：%+v", tc.name, res)
		}
		if res.Notices[len(res.Notices)-1] != res.Error {
			t.Fatalf("%s：Error 与 Notices 必须同源同文，Error=%q Notices=%v",
				tc.name, res.Error, res.Notices)
		}
		if len(emitted) == 0 {
			t.Fatalf("%s：Skipped 必须 emit（事件流里也要有原因）", tc.name)
		}
	}
}
