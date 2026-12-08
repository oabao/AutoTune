package replay

// 本文件是 P1-fix 的验收：**候选都测完了，但全部未达统计定论**时，
// 回放不得把「还没定论」读成「策略退化」。
//
// # 要修的缺陷（同一类病的第三次出现）
//
// `executor.go` 里已有两道门堵「前沿为空 ⇒ 被读成退化」：
//
//	R2（N45）—— 全部候选在**测量前**被跳过      ⇒ Skipped
//	T06      —— 资格剥夺导致数据**不可用**      ⇒ Skipped
//
// 第三格没人堵：**候选全部测完、数据可用，但统计上没有任何一个取得定论**
// （`ClassificationCount[PROMISING] > 0`、`ParetoFront` 空、`SkipsTotal == 0`、
// `QualificationsDisqualified == 0`）。这一格原先直接落到
// `Regression: improvement <= 0` ⇒ 「无法评价」被读成「评价为退化」⇒ 平台据此降级策略。
//
// 真实观测（P4 e2e 失败时）：`classes=map[PROMISING:12 REGRESSION:8]`、`front=0`、
// `SkipsTotal=0`、`QualificationsDisqualified=0` —— 两道既有门都不命中。
//
// # 四条纪律（本文件的断言逐条对应）
//
//	① 全未决 + front 空 + 无跳过 + 无剥夺 ⇒ Skipped（`Error` 非空），不判退化
//	② 部分跳过 + 其余未决              ⇒ 走 R2 那道门（`SkipsTotal > 0` 时 R3 不得命中）
//	③ 前沿非空                        ⇒ 照常判定，R3 不命中
//	④ 真退化（候选都测完且都判 REGRESSION）⇒ 仍然判退化（本门不得吞掉，见
//	   `qualification_skip_test.go` 的 `TestReplayJudgesRegressionWhenFrontEmptyWithoutDisqualification`）
//
// ④ 不在本文件里重写：那一格与 R3 的判据差异只体现在 `PROMISING` 这一个计数上，
// 而那条既有用例已经守着它（去掉 `ClassificationCount[PROMISING] > 0` 后它立刻红）。

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
)

// undecidedMetricsAdapter 让**每个候选**都拿不到目标指标 ⇒ 判 PROMISING。
//
// 构造手法（确定性，不依赖统计随机量，这一点很要紧）：
//   - **基线**在第一次 `ApplyConfiguration` 之前采集（它直接用工件里的
//     `ctx.Configuration` 起测）⇒ 那时返回 `cost` ⇒ 基线的 cost 均值成立；
//   - 候选循环每个候选都要先 apply ⇒ `applied` 置位后只返回别的指标
//     ⇒ `compareWithBaseline` 命中「基线有、候选没有」分支 ⇒ **如实**判 PROMISING。
//
// 为什么不用「噪声大到 p 值随机」来构造：那正是原 P4 用例的病 —— 把一个统计随机量
// 当确定量来断言，用例会在别的机器上随机红/绿。这里把「未定论」做成结构性的：**每个**
// 候选都缺目标指标，与采样噪声无关。
//
// ⚠️ 别退化成「按 workers 值区分基线/候选」：grid 搜索会重新测一次 workers=1
// （与基线同参数），那一个候选会得到 equal-metric ⇒ 「差异无实际意义」⇒ VALID ⇒
// 进前沿 ⇒ 前沿非空、R3 根本不该命中。第一版夹具就栽在这里。
type undecidedMetricsAdapter struct {
	*fakeAdapter
	applied bool
}

// ApplyConfiguration 记下「候选阶段已开始」，配置写入仍交给内层夹具。
func (a *undecidedMetricsAdapter) ApplyConfiguration(ctx *adapter.Context,
	cfg map[string]interface{}) (*adapter.Result, error) {
	a.applied = true
	return a.fakeAdapter.ApplyConfiguration(ctx, cfg)
}

// Benchmark 在候选阶段不给目标指标 cost（基线阶段照常给）。
func (a *undecidedMetricsAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	if !a.applied {
		return a.fakeAdapter.Benchmark(ctx)
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"elapsed_ms": {Value: 1, Unit: "ms"}},
	}, nil
}

// CollectMetrics 必须一起覆写，否则形同虚设。
//
// 原因：`fakeAdapter.CollectMetrics` 的接收者是 `*fakeAdapter`，里面调的是
// `f.Benchmark(ctx)` —— 那是**内层**的方法，Go 的嵌入不做虚分派，
// 于是候选测出来的仍是 cost（本夹具的覆写被绕过，用例假绿）。
// 这是 Go 嵌入复用的固有陷阱，写在这里以免下一个改夹具的人重踩。
func (a *undecidedMetricsAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return a.Benchmark(ctx)
}

// partialSkipThenUndecidedAdapter 让**第一个**候选在 apply 阶段被拒（计入 SkipsTotal），
// 其余候选照常测量但都判 PROMISING。
//
// 用来构造「部分跳过 + 其余未决」那一格：R3 的条件里 `SkipsTotal == 0` 因此不成立，
// 必须由 R2 出面。**这一格是 `SkipsTotal == 0` 这个条件的唯一可区分场景** ——
// 少了它，R3 会抢在 R2 前面用一句「候选已测量完成」盖掉「有候选根本没执行」这条事实，
// 用户会去查「为什么统计没定论」而不是「那个候选为什么没跑起来」。
type partialSkipThenUndecidedAdapter struct {
	*undecidedMetricsAdapter
	applies int
}

func (a *partialSkipThenUndecidedAdapter) ApplyConfiguration(ctx *adapter.Context,
	cfg map[string]interface{}) (*adapter.Result, error) {
	a.applies++
	if a.applies == 1 {
		return adapter.NewFailedResultWithCause(adapter.SkipCauseCandidateParamRejected,
			"夹具：第一个候选被参数校验拒绝"), nil
	}
	return a.undecidedMetricsAdapter.ApplyConfiguration(ctx, cfg)
}

// TestReplaySkipsWhenAllCandidatesUndecided 是 ①：全未决 ⇒ Skipped，不判退化。
//
// 变异守点（V1）：去掉 R3 门后本用例必须红 —— 那时 `Regression` 会变成 true。
func TestReplaySkipsWhenAllCandidatesUndecided(t *testing.T) {
	art := newTestArtifact("task-p1fix-all-undecided")
	// 工件自带门槛 ⇒ 不产生「回落」说明，Notices 里只剩本用例关心的那一条。
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	var emitted []string
	ex := NewReplayExecutor(ExecutorOpts{Emit: func(taskID, message string) {
		emitted = append(emitted, taskID+"|"+message)
	}})

	res, err := ex.Execute(art, newTestScope("grid"), &undecidedMetricsAdapter{fakeAdapter: &fakeAdapter{}})
	if err != nil {
		t.Fatalf("Execute 返回错误（这属于「无法评价」，不是编程错误）: %v", err)
	}

	// ① Skipped：Error 非空 ⇒ 不进 SuccessRate/Regression 的分母，计入 SkippedTasks。
	if res.Error == "" {
		t.Fatalf("候选全部未达统计定论 ⇒ 必须是 Skipped（Error 非空），实际成功：%+v", res)
	}
	// ★ 这一条是本缺陷的正面断言：原先它会变成 true（improvement <= 0）。
	if res.Regression {
		t.Fatal("未达统计定论不得判为退化：那会让平台按一条假结论降级策略")
	}
	if res.Improved {
		t.Fatal("没有定论也不得判为改善")
	}
	// ② 原因必须进 Notices（controlplane.replayNoticesOf 只读 Notices，不读 Error）。
	if len(res.Notices) == 0 {
		t.Fatalf("Skipped 的原因必须进 Notices：%+v", res)
	}
	if res.Error != res.Notices[len(res.Notices)-1] {
		t.Fatalf("Error 与 Notices 必须同源同文（不允许两套措辞）：Error=%q Notices=%v",
			res.Error, res.Notices)
	}
	if len(emitted) == 0 {
		t.Fatal("Skipped 必须 emit（否则用户只看到一条没有原因的跳过）")
	}

	// ③ 文案三件事：测完了几个 / 未达定论（不是退化）/ 怎么办（加轮次或降噪声）。
	if !strings.Contains(res.Error, "已测量完成") {
		t.Fatalf("文案必须说清「测完了」而不是「全被跳过」（后者是假话）: %q", res.Error)
	}
	if !strings.Contains(res.Error, "PROMISING") {
		t.Fatalf("文案必须点名「尚需更多实验」（用户据此知道结论未定）: %q", res.Error)
	}
	if !strings.Contains(res.Error, "未达统计定论") {
		t.Fatalf("文案必须说清是「未达定论」而不是「退化」: %q", res.Error)
	}
	if !strings.Contains(res.Error, "采样轮次") {
		t.Fatalf("文案必须给出「怎么办」（加轮次 / 降噪声）: %q", res.Error)
	}
	// ④ 两条错读法都不得出现：写成「跳过」会把排障方向指向「候选为什么没执行」，
	//    写成「基础设施失败」会指向沙箱与网络 —— 而这两件事都没发生。
	//    （「策略退化」允许出现，但只能是否定式「把它读成策略退化会……」：
	//    文案必须让平台知道这条结论不能被当成退化，与 allSkippedNotice 同一体例。）
	if !strings.Contains(res.Error, "而不是判为退化") {
		t.Fatalf("文案必须明确排除「退化」读法: %q", res.Error)
	}
	for _, banned := range []string{"跳过", "基础设施"} {
		if strings.Contains(res.Error, banned) {
			t.Fatalf("文案不得出现 %q（会把平台或运维送去错误方向）: %q", banned, res.Error)
		}
	}
	t.Logf("回放读法：%s", res.Error)
}

// TestReplayPrefersSkipGateWhenPartiallySkipped 是 ②：`SkipsTotal > 0` 时走 R2 那道门。
//
// 变异守点（V2）：把 R3 条件里的 `SkipsTotal == 0` 去掉后本用例必须红 ——
// 那时 R3 排在 R2 之前命中，文案变成「候选已测量完成」，而事实是有一个候选
// **根本没被执行**。两句文案指向两个完全不同的排障方向。
func TestReplayPrefersSkipGateWhenPartiallySkipped(t *testing.T) {
	art := newTestArtifact("task-p1fix-partial-skip")
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	ad := &partialSkipThenUndecidedAdapter{undecidedMetricsAdapter: &undecidedMetricsAdapter{
		fakeAdapter: &fakeAdapter{}}}
	res, err := ex.Execute(art, newTestScope("grid"), ad)
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	// 两格终局相同（front 空、无剥夺）：都必须 Skipped，不许静默算进 regression。
	if res.Error == "" {
		t.Fatalf("前沿为空且无剥夺 ⇒ 必须是 Skipped: %+v", res)
	}
	if res.Regression {
		t.Fatal("Skipped 不得判为退化")
	}
	if len(res.Notices) == 0 {
		t.Fatal("Skipped 的原因必须进 Notices")
	}
	// ★ 判定归属：有候选被跳过时，原因必须由 R2 出（说明「有候选没测成」），
	// 不能由 R3 出（那会把「没跑起来」说成「跑完了但没定论」）。
	if strings.Contains(res.Error, "已测量完成") {
		t.Fatalf("有候选被跳过时不得由「全未决」那道门给原因（事实是有候选没执行）: %q", res.Error)
	}
	if !strings.Contains(res.Error, "什么都没测成") {
		t.Fatalf("应由 R2（全跳过门）给出原因，实际 %q", res.Error)
	}
	// 顺序即语义：R2 的判据里 `SkipsTotal > 0` 只说明「有跳过」，文案说「全部」——
	// 这一格的文案近似已记账（见 executor.go 里 R2 的注释），但**归因方向**仍比
	// 「跑完了但没定论」更接近事实：确实有候选一个结果都没产出。
	t.Logf("回放读法（R2 门）：%s", res.Error)
}

// TestReplayJudgesNormallyWhenFrontNonEmpty 是 ③：前沿非空 ⇒ R3 不命中，照常判定。
//
// 这是判据**不得放宽**的那一侧：若把 R3 写成「有 PROMISING 就 Skipped」或
// 「front 空就 Skipped」，正常程序（有候选取得定论并进前沿）会立刻红。
func TestReplayJudgesNormallyWhenFrontNonEmpty(t *testing.T) {
	art := newTestArtifact("task-p1fix-front-non-empty")
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	res, err := ex.Execute(art, newTestScope("grid"), &fakeAdapter{})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	// 正常程序（cost = 8 - workers）⇒ 最小化目标明显改善 ⇒ front 非空、判改善。
	if res.Error != "" {
		t.Fatalf("前沿非空时不得判 Skipped（否则漏报改善/退化）: %s", res.Error)
	}
	if !res.Improved || res.Regression {
		t.Fatalf("正常程序应照常判为改善: %+v", res)
	}
	// 门槛已由工件提供 ⇒ 不产生「回落」说明 ⇒ R3 若误命中必有 Notices。
	if len(res.Notices) != 0 {
		t.Fatalf("R3 不该在前沿非空时命中（否则正常程序凭空多一条「未达定论」: %v", res.Notices)
	}
}

// TestUndecidedSkippedNoticeSaysMeasuredCount 钉住文案里的「测完了几个」。
//
// 这条数不是装饰：把它写成 0 或省略，用户会以为「一个候选都没跑」——
// 与 R2 的「什么都没测成」混为一谈，而去查一个并不存在的执行问题。
func TestUndecidedSkippedNoticeSaysMeasuredCount(t *testing.T) {
	art := newTestArtifact("task-p1fix-notice")
	report := &optimizer.Report{
		Candidates:          make([]*optimizer.EvaluatedCandidate, 5),
		ClassificationCount: map[string]int{optimizer.ClassPromising: 5},
	}
	got := undecidedSkippedNotice(art, report)
	if !strings.Contains(got, "（5 个）") {
		t.Fatalf("文案必须带出「测完了几个」，实际 %q", got)
	}
	if !strings.Contains(got, "5 个候选判定为") {
		t.Fatalf("文案必须带出未定论的候选数，实际 %q", got)
	}
	// nil 报告不得 panic（口径与 skipCauseCodesOf / disqualifiedCodesOf 一致）。
	if got := undecidedSkippedNotice(art, nil); got == "" {
		t.Fatal("nil 报告也应给出可读说明")
	}
}
