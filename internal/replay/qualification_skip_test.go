package replay

// 本文件是 T06 的验收：把「数据不可用」与「策略退化」区分开。
//
// # 要修的缺陷
//
// 资格被剥夺的候选不进 Pareto 前沿 ⇒ `report.Improvement` 为空 ⇒
// 若照常判定，回放会把「**无法评价**」读成「**评价为退化**」，
// 平台据此降级策略 —— 按一条假结论做决策。
//
// # 三条纪律（本文件的断言逐条对应）
//
//	① 全剥夺 ⇒ Skipped（`Error` 非空），不判退化
//	② 部分剥夺 ⇒ **照常判定**（仍有可比对象；全剔是过度丢弃）+ 说明
//	③ 原因必须同时进 `Notices` —— 「用户能不能看懂」取决于 `Notice`，
//	   不取决于 `Error`（`controlplane.replayNoticesOf` 只读 `Notices`）
//
// 文案还不得写「基础设施失败」：那会让运维去查沙箱与编译，
// 而真因是「这个 Adapter 提供不了可核验/可观测的数据」。

import (
	"context"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// unverifiedRollbackAdapter 是「有能力回滚但无核验」的 Adapter（csharp/php/pulsar/starrocks 的形态）。
//
// 关键：它**不实现** `VerifyRolledBack`，也不声明 `RollbackConfigIsVerifiableNoop`
// ⇒ 每个候选都会得到 `RollbackUnverified` ⇒ 全部失去资格。
type unverifiedRollbackAdapter struct {
	*fakeAdapter
	calls int
}

// RollbackConfig 成功返回（不报错），但没有任何核验能力。
func (a *unverifiedRollbackAdapter) RollbackConfig(_ *adapter.Context) (*adapter.Result, error) {
	a.calls++
	return adapter.NewSuccessResult(), nil
}

// halfNoopRollbackAdapter 是「一半候选可免核验、一半不可」的 Adapter。
//
// 用于构造**部分剥夺**：`AssessRollback` 在「无核验能力」分支下会问
// `RollbackConfigIsVerifiableNoop`，返回 true 的候选得到 `VerifiedNoop`（无码），
// 其余的得到 `Unverified`（有码）。于是前沿由**无码**候选构成、同时存在有码候选。
//
// ⚠️ 这是「部分剥夺」唯一可构造的形态：一旦某候选带剥夺码，它就不进前沿 ——
// 所以「部分剥夺 + front 非空」必然意味着**部分候选有码、部分没有**。
type halfNoopRollbackAdapter struct {
	*fakeAdapter
	noopCalls int
}

// RollbackConfig 成功返回。
func (a *halfNoopRollbackAdapter) RollbackConfig(_ *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// RollbackConfigIsVerifiableNoop 交替返回 true/false（第 1 次 true ⇒ 该候选免核验）。
func (a *halfNoopRollbackAdapter) RollbackConfigIsVerifiableNoop(_ context.Context) bool {
	a.noopCalls++
	return a.noopCalls%2 == 1
}

// TestReplaySkipsWhenAllCandidatesDisqualified 是 ①：全剥夺 ⇒ Skipped。
func TestReplaySkipsWhenAllCandidatesDisqualified(t *testing.T) {
	art := newTestArtifact("task-t06-all")
	// 工件自带门槛 ⇒ 不产生「回落」说明，Notices 里只剩本用例关心的那一条。
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	var emitted []string
	ex := NewReplayExecutor(ExecutorOpts{Emit: func(taskID, message string) {
		emitted = append(emitted, taskID+"|"+message)
	}})

	res, err := ex.Execute(art, newTestScope("grid"), &unverifiedRollbackAdapter{fakeAdapter: &fakeAdapter{}})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}

	// ① Skipped：Error 非空（`validResults` 据此排除，`skippedTaskCount` 据此计数）。
	if res.Error == "" {
		t.Fatalf("全部候选失去资格 ⇒ 必须是 Skipped（Error 非空），实际成功：%+v", res)
	}
	// ② 原因必须同时进 Notices —— 用户可见的说明只来自这里。
	if len(res.Notices) == 0 {
		t.Fatalf("Skipped 的原因必须进 Notices（replayNoticesOf 只读 Notices，不读 Error）：%+v", res)
	}
	if !strings.Contains(res.Notices[0], "资格") {
		t.Fatalf("Notices 应说清是资格问题: %q", res.Notices[0])
	}
	if len(emitted) == 0 {
		t.Fatal("Skipped 必须 emit（否则用户只看到一条没有原因的跳过）")
	}
	// ③ 文案不得变成「基础设施失败」：那会把排障方向指向沙箱与编译。
	if strings.Contains(res.Error, "基础设施") {
		t.Fatalf("文案不得写「基础设施失败」（真因是数据不可用，不是沙箱/编译）: %q", res.Error)
	}
	// ④ 不是「退化」：Improved/Regression 两个字段都不能把这次读成退化结论。
	if res.Regression {
		t.Fatal("Skipped 不得判为退化：那会让平台按假结论降级策略")
	}
	if res.Improved {
		t.Fatal("Skipped 也不得判为改善")
	}
	// ⑤ 必须点名具体码（用户据此知道该补核验能力还是配环境变量）。
	if !strings.Contains(res.Error, "ROLLBACK_") && !strings.Contains(res.Error, "DEPENDENCY_") {
		t.Fatalf("文案应带出具体资格码: %q", res.Error)
	}
}

// TestReplayJudgesNormallyWhenPartiallyDisqualified 是 ②：部分剥夺 ⇒ 照常判定 + 说明。
func TestReplayJudgesNormallyWhenPartiallyDisqualified(t *testing.T) {
	art := newTestArtifact("task-t06-partial")
	// 同上：隔离掉「回落」说明，确保 Notices 只反映资格处置。
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	res, err := ex.Execute(art, newTestScope("grid"), &halfNoopRollbackAdapter{fakeAdapter: &fakeAdapter{}})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("部分剥夺时仍有可比候选，应照常判定而不是 Skipped: %s", res.Error)
	}
	if len(res.Notices) == 0 {
		t.Fatal("部分剥夺必须在 Notices 里说明「结论只基于可用候选」")
	}
	if !strings.Contains(res.Notices[0], "部分") {
		t.Fatalf("说明应写明是「部分」候选不可用: %q", res.Notices[0])
	}
	// 照常判定的证据：改善率按**可用**候选算出来了。
	if res.Improvement <= 0 {
		t.Fatalf("部分剥夺时改善率应按可用候选算出（>0），实际 %v —— "+
			"若为 0 说明把可用候选也一起剔了（过度丢弃）: %+v", res.Improvement, res)
	}
	if !res.Improved {
		t.Fatalf("有可用候选且改善 ⇒ Improved 应为 true: %+v", res)
	}
}

// TestReplayUnaffectedWhenNoQualificationCodes 是 ③：正常程序不受影响。
//
// fakeAdapter 没有回滚能力 ⇒ `NOT_ATTEMPTED` ⇒ 不产生任何资格码
// ⇒ 既不 Skipped 也不该有说明。
func TestReplayUnaffectedWhenNoQualificationCodes(t *testing.T) {
	art := newTestArtifact("task-t06-clean")
	// 同上：正常程序也带门槛，才能断言 Notices 为空。
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	res, err := ex.Execute(art, newTestScope("grid"), &fakeAdapter{})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if res.Error != "" {
		t.Fatalf("无资格码时不该 Skipped: %s", res.Error)
	}
	if len(res.Notices) != 0 {
		t.Fatalf("无资格码时不该有说明（否则正常程序凭空多噪音）: %v", res.Notices)
	}
	if !res.Improved || res.Regression {
		t.Fatalf("正常程序应照常判为改善: %+v", res)
	}
}

// worseAfterBaselineAdapter 让**所有**候选都比基线差（候选 cost 恒为 100，基线 cost = 7）。
//
// 用来构造「`front` 为空但**没有**任何资格剥夺」——那是**真的退化**，
// 必须照常判为 Regression，**不许**被 T06 的 Skipped 分支吞掉。
//
// 这条用例是判据的**唯一可区分场景**（与 §4.3.1 里「全部 apply 失败」那条同理）：
// 若判据写成「front 空就 Skipped」，它立刻红 —— 那会把「策略真的退化」
// 谎报成「无法评价」，方向比原缺陷更糟（原缺陷是多报退化，改错是漏报退化）。
//
// # ⚠️ P1-fix review 修掉的夹具缺陷：这个夹具以前是假的
//
// 旧版只覆写 `Benchmark` 让它**恒定**返回 cost=100，注释却写「基线约 7」——
// 但基线那一轮走的也是 `a.Benchmark`（`benchmark.go:178`），于是**基线也成了 100**。
// 实测（P1-fix 复核）：`baseline=map[cost:100] front=3 classes=map[PARETO_OPTIMAL:3]`
// ⇒ 候选与基线相等 ⇒ 零方差 +「差异无实际意义」⇒ VALID ⇒ **进前沿**。
// 也就是说，用它写的两条用例（本文件与 `skip_not_measured_test.go` 各一条）
// 断言 `Regression==true` 是**碰巧**成立的（improvement=0 ⇒ Regression=true），
// 而它们声称的「front 空 + 全 REGRESSION」场景**一次都没被构造出来** ——
// 于是「去掉 PROMISING 条件后谁红」这个方向长期以来**无人看守**。
//
// 修法：用 `applied` 标志区分基线轮与候选轮（理由同 `undecidedMetricsAdapter`）：
// 基线在第一次 `ApplyConfiguration` 之前采集 ⇒ 走内层夹具（cost = 8 - workers = 7）；
// 候选轮先 apply ⇒ 恒返回 100 ⇒ 统计显著且效应量巨大 ⇒ REGRESSION，且不进前沿。
type worseAfterBaselineAdapter struct {
	*fakeAdapter
	applied bool
}

// ApplyConfiguration 记下「候选阶段已开始」，配置写入仍交给内层夹具。
func (a *worseAfterBaselineAdapter) ApplyConfiguration(ctx *adapter.Context,
	cfg map[string]interface{}) (*adapter.Result, error) {
	a.applied = true
	return a.fakeAdapter.ApplyConfiguration(ctx, cfg)
}

// Benchmark 候选阶段恒定返回比基线更差的 cost（100），基线阶段照常（cost=7）。
func (a *worseAfterBaselineAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	if !a.applied {
		return a.fakeAdapter.Benchmark(ctx)
	}
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"cost": {Value: 100, Unit: "u"}},
	}, nil
}

// TestReplayJudgesRegressionWhenFrontEmptyWithoutDisqualification 守住判据不能被放宽。
func TestReplayJudgesRegressionWhenFrontEmptyWithoutDisqualification(t *testing.T) {
	art := newTestArtifact("task-t06-worse")
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	ex := NewReplayExecutor(ExecutorOpts{})

	res, err := ex.Execute(art, newTestScope("grid"), &worseAfterBaselineAdapter{fakeAdapter: &fakeAdapter{}})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	// 前沿为空、且没有任何资格剥夺 ⇒ 是**真的退化**，不是「无法评价」。
	if res.Error != "" {
		t.Fatalf("「front 空但无剥夺」是真退化，不得判 Skipped（否则漏报退化）: %s", res.Error)
	}
	if !res.Regression {
		t.Fatalf("所有候选都比基线差 ⇒ 应判退化，实际 %+v", res)
	}
	if len(res.Notices) != 0 {
		t.Fatalf("没有资格剥夺时不该出现资格说明: %v", res.Notices)
	}
}
