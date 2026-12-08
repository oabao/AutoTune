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
// ⑤ 部分跳过 + 其余**全判 REGRESSION** ⇒ 仍然判退化，不许被 R2 吞成 Skipped
//    （`TestReplayStillJudgesRegressionWhenPartiallySkipped`；这是 P1-fix review
//    补 R2 的 ④ 之后堵掉的**漏报退化**洞）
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

// CollectMetrics **不必**覆写（P1-fix review 修正了这里的错误说法）。
//
// 原本我写了「必须一起覆写，否则 fakeAdapter 内层调用绕过虚分派」—— 那是错的：
// benchmark 引擎走的是 `adapter.Adapter` 接口，调 `a.Benchmark(actx)`
// （`benchmark.go:178`、`warmup.go:108`），是**接口动态分派**，覆写直接生效。
// `CollectMetrics` 在本仓库的非测试代码里没有任何引擎侧调用方（只有各 Adapter 自己实现），
// 所以覆写它既是死代码、又会给下一个人一个错的因果解释。
// （实测佐证：本例的夹具只覆写 `Benchmark`，候选就如实拿不到 `cost`。）

// partialSkipThenUndecidedAdapter 让**第一个**候选在 apply 阶段被拒（计入 SkipsTotal），
// 其余候选照常测量但都判 PROMISING。
//
// 用来构造「部分跳过 + 其余未决」那一格：R3 的条件里 `SkipsTotal == 0` 因此不成立，
// 必须由 R2 出面。**这一格是 `SkipsTotal == 0` 这个条件的唯一可区分场景** ——
// 少了它，R3 会用一句「候选已测量完成」盖掉「有候选根本没执行」这条事实，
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

// firstApplyFailsWorseAdapter 让**第一个**候选 apply 被拒（计入 SkipsTotal），其余候选
// 照常测量且**全部显著退化**。
//
// 用来构造「部分跳过 + 其余全判 REGRESSION」那一格 —— P1-fix review 补 R2 的 ④ 之前，
// 这一格会被 R2 判成 Skipped，也就是**把一份已经测出来的完整差结论丢掉**（漏报退化）。
//
// ⚠️ 委托的是 `worseAfterBaselineAdapter.ApplyConfiguration`（**外层**），
// 不是 `….fakeAdapter.ApplyConfiguration`（内层）：内层那次不会置 `applied`，
// 于是候选仍按 `8 - workers` 算，用例会变成「有改善」——同一个坑上一版刚踩过。
type firstApplyFailsWorseAdapter struct {
	*worseAfterBaselineAdapter
	applies int
}

func (a *firstApplyFailsWorseAdapter) ApplyConfiguration(ctx *adapter.Context,
	cfg map[string]interface{}) (*adapter.Result, error) {
	a.applies++
	if a.applies == 1 {
		return adapter.NewFailedResultWithCause(adapter.SkipCauseCandidateParamRejected,
			"夹具：第一个候选被参数校验拒绝"), nil
	}
	return a.worseAfterBaselineAdapter.ApplyConfiguration(ctx, cfg)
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
// 那时 R3 命中，文案变成「候选已测量完成」，而事实是有一个候选**根本没被执行**。
// 两句文案指向两个完全不同的排障方向。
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
	if !strings.Contains(res.Error, "在测量前被跳过") {
		t.Fatalf("应由 R2（有跳过门）给出原因，实际 %q", res.Error)
	}
	// ★ R2 文案必须说实话（P1-fix review 修的假话）：不能说「全部」「什么都没测成」——
	// 本门唯一可命中形态下必然有候选测完了（`engine.go` 在 `len(evals)==0` 时就中止了）。
	if strings.Contains(res.Error, "全部") || strings.Contains(res.Error, "什么都没测成") {
		t.Fatalf("R2 文案不得声称「全部被跳过 / 什么都没测成」（实际有候选测完了）: %q", res.Error)
	}
	// 也不得退化成 R3 的说法：其余候选确实没拿到定论，但不能说「没有候选没测成」。
	if !strings.Contains(res.Error, "已完成测量") {
		t.Fatalf("R2 文案必须说清「其余 N 个已完成测量」（否则读者以为一个都没跑）: %q", res.Error)
	}
	t.Logf("回放读法（R2 门）：%s", res.Error)
}

// TestReplayStillJudgesRegressionWhenPartiallySkipped 是 ⑤：部分跳过 + 其余全退化 ⇒
// **仍然判退化**，不许被 R2 吞成 Skipped。
//
// 变异守点（V4）：把 R2 的 ④（`PROMISING > 0`）去掉后本用例必须红 ——
// 那时 R2 命中、判 Skipped，于是一份**已经测出来的完整差结论被丢掉**（漏报退化）。
// 方向与原缺陷相反（原缺陷多报退化），同样不能接受：影子评估会少算一次真退化。
func TestReplayStillJudgesRegressionWhenPartiallySkipped(t *testing.T) {
	art := newTestArtifact("task-p1fix-partial-skip-regression")
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	ad := &firstApplyFailsWorseAdapter{worseAfterBaselineAdapter: &worseAfterBaselineAdapter{
		fakeAdapter: &fakeAdapter{}}}
	res, err := ex.Execute(art, newTestScope("grid"), ad)
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	// 其余候选都测完且都显著退化 ⇒ 有定论，必须如实判退化（不是「无法评价」）。
	if res.Error != "" {
		t.Fatalf("其余候选都已测出退化结论，不得判 Skipped（否则漏报退化）: %s", res.Error)
	}
	if !res.Regression {
		t.Fatalf("其余候选全比基线差 ⇒ 应判退化，实际 %+v", res)
	}
	if res.Improved {
		t.Fatal("都退化时不该判为改善")
	}
	// 没有剥夺、也没有「未定论」→ 不该有这几类说明（R2/R3 都不该出面）。
	for _, n := range res.Notices {
		if strings.Contains(n, "在测量前被跳过") || strings.Contains(n, "已测量完成") {
			t.Fatalf("有定论时不该出 Skipped 说明: %q", n)
		}
	}
}

// TestReplayJudgesRegressionWhenAllCandidatesRegressed 守 R3 的 ④（`PROMISING > 0`）。
//
// 变异守点（V4）：去掉 R3 的 ④ 后本用例必须红 —— 那时「front 空 + 无跳过 + 无剥夺」
// 一律判 Skipped，于是一份**测完且全判 REGRESSION** 的报告被读成「无法评价」（漏报退化）。
//
// # 为什么必须新写这一条（既有用例并没有守住它）
//
// `qualification_skip_test.go` 里那条 `TestReplayJudgesRegressionWhenFrontEmptyWithoutDisqualification`
// 声称构造的正是本格，但它用的旧夹具实际产出 `baseline=100 / front=3 / 全 PARETO_OPTIMAL`
// —— 它断言 `Regression==true` 只是碰巧（improvement=0），**从未**真的出现过空前沿。
// 夹具已在本轮修好，但本条仍单独存在：它把「skips==0 的退化格」与
// 「skips>0 的退化格」（下一条）分开钉，两格的守卫条件不是同一个。
func TestReplayJudgesRegressionWhenAllCandidatesRegressed(t *testing.T) {
	art := newTestArtifact("task-p1fix-all-regressed")
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	res, err := ex.Execute(art, newTestScope("grid"), &worseAfterBaselineAdapter{fakeAdapter: &fakeAdapter{}})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("候选全都测出退化结论，不得判 Skipped（否则漏报退化）: %s", res.Error)
	}
	if !res.Regression {
		t.Fatalf("候选全比基线差 ⇒ 应判退化，实际 %+v", res)
	}
	if res.Improved {
		t.Fatal("都退化时不该判为改善")
	}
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
