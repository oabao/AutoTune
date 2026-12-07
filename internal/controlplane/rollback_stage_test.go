package controlplane

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件测试 ④-4c：配置应用、串行锁、回滚与回滚核验。
//
// 依据：用户拍板（docs/archive/superseded/phase-4-consensus.md §1.1）+ ④-4c
//
// 用户拍板的核心：
//
//	**保留原始指标，但禁止进入有效评价 + 隔离 Worker 实例。**
//
// 不做「失败就丢掉结果」——那会因一次清理问题废掉本来有效的数据。
// 正确做法是**保留事实、剥夺资格**。
//
// 为什么要「核验」而不只是「调用回滚」——
//
//	调用回滚成功 ≠ 环境真的恢复了。
//	适配器可能返回 success 而实际没恢复（bug）、
//	也可能恢复了配置但留下了临时文件（残留）。
//	核验要回答的是「现在这个环境还能不能用于下一次实验」，
//	而不是「回滚函数有没有报错」。

// ============================================================
// 夹具
// ============================================================

// fakeConfigAdapter 是可编排的配置适配器。
type fakeConfigAdapter struct {
	mu sync.Mutex

	applyCalls    int
	rollbackCalls int

	applyErr    error
	rollbackErr error
	// rollbackResult 让回滚返回非 success
	rollbackResult *adapter.Result
	// verifyErr 模拟「核验失败」（回滚报成功但状态没恢复）
	verifyErr error

	// order 记录调用顺序，用于验证串行
	order []string
	// applyDelay 让 apply 慢一点，便于验证串行
	applyDelay time.Duration
}

func (f *fakeConfigAdapter) ApplyConfiguration(_ context.Context, _ map[string]interface{}) (*adapter.Result, error) {
	if f.applyDelay > 0 {
		time.Sleep(f.applyDelay)
	}
	f.mu.Lock()
	f.applyCalls++
	f.order = append(f.order, "apply")
	f.mu.Unlock()
	if f.applyErr != nil {
		return nil, f.applyErr
	}
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

func (f *fakeConfigAdapter) RollbackConfig(_ *adapter.Context) (*adapter.Result, error) {
	f.mu.Lock()
	f.rollbackCalls++
	f.order = append(f.order, "rollback")
	f.mu.Unlock()
	if f.rollbackErr != nil {
		return nil, f.rollbackErr
	}
	if f.rollbackResult != nil {
		return f.rollbackResult, nil
	}
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

func (f *fakeConfigAdapter) VerifyRolledBack(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.order = append(f.order, "verify")
	return f.verifyErr
}

func (f *fakeConfigAdapter) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.applyCalls, f.rollbackCalls
}

// ============================================================
// 1. 回滚报告：三态必须区分
// ============================================================

// TestRollbackReportSucceededWhenVerified 验证回滚成功且核验通过。
func TestRollbackReportSucceededWhenVerified(t *testing.T) {
	a := &fakeConfigAdapter{}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)

	if !rep.Attempted {
		t.Fatal("未尝试回滚")
	}
	if !rep.Succeeded {
		t.Fatalf("回滚成功却判失败: %+v", rep)
	}
	if !rep.Verified {
		t.Fatalf("未做核验（回滚函数返回成功不等于环境真的恢复）: %+v", rep)
	}
}

// TestRollbackReportFailedWhenAdapterErrors 验证适配器报错时判回滚失败。
func TestRollbackReportFailedWhenAdapterErrors(t *testing.T) {
	a := &fakeConfigAdapter{rollbackErr: errors.New("restore failed: permission denied")}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)

	if rep.Succeeded {
		t.Fatal("适配器报错却判回滚成功")
	}
	if rep.Reason == "" {
		t.Fatal("失败没有原因")
	}
	if !strings.Contains(rep.Reason, "permission") {
		t.Fatalf("原因丢失底层信息: %q", rep.Reason)
	}
}

// TestRollbackReportFailedWhenAdapterReturnsFailure 验证适配器返回非 success 判失败。
//
// 这一条容易被漏：err 为 nil 但 Status=FAILED。
// 只看 err 的实现会把它当成回滚成功 —— 而环境可能还是候选状态。
func TestRollbackReportFailedWhenAdapterReturnsFailure(t *testing.T) {
	a := &fakeConfigAdapter{
		rollbackResult: &adapter.Result{
			Status: adapter.StatusFailed,
			Error:  "could not restore app.yaml",
		},
	}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)
	if rep.Succeeded {
		t.Fatal("适配器返回 FAILED 却判回滚成功（环境可能还是候选状态）")
	}
	if !strings.Contains(rep.Reason, "app.yaml") {
		t.Fatalf("原因丢失: %q", rep.Reason)
	}
}

// TestRollbackReportFailedWhenVerifyFails 是本节最关键的一条：
// 回滚函数报成功，但核验发现状态没恢复。
//
// 这是最危险的情形：调用链上每一环都「成功」，
// 只有核验能发现环境其实还是脏的。不核验的话，
// 下一次实验会在脏环境上跑，而它的性能数字看起来完全正常。
func TestRollbackReportFailedWhenVerifyFails(t *testing.T) {
	a := &fakeConfigAdapter{
		verifyErr: errors.New("配置项 workers 仍为 16（期望恢复到 4）"),
	}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)

	if rep.Succeeded {
		t.Fatal("核验失败却判回滚成功：下一次实验会在脏环境上跑，而它的数字看起来完全正常")
	}
	if rep.Verified {
		t.Fatal("核验失败却标 Verified")
	}
	if !strings.Contains(rep.Reason, "workers") {
		t.Fatalf("原因要说清具体哪一项没恢复: %q", rep.Reason)
	}
}

// ============================================================
// 2. 回滚失败 ⇒ 剥夺评价资格（用户拍板）
// ============================================================

// TestRollbackFailureBarsEvaluation 验证回滚失败时结果被抓为
// 「不可用于评价」，但**保留**原始指标。
//
// 用户拍板：不做「失败就丢结果」，而是「保留事实、剥夺资格」。
// 丢掉的话，一次清理问题会废掉本来有效的数据；
// 不剥夺资格的话，脏环境下测出的数字会参与优化决策。
func TestRollbackFailureBarsEvaluation(t *testing.T) {
	metrics := map[string]float64{"latency_p99": 88}
	samples := map[string][]float64{"latency_p99": {86, 88, 90}}

	got := FinishExperiment(ExperimentFinishInput{
		Metrics: metrics,
		Samples: samples,
		Rollback: RollbackReport{
			Attempted: true,
			Succeeded: false,
			Verified:  false,
			Reason:    "核验失败：workers 仍为 16",
		},
	})

	// 指标必须保留
	if len(got.Metrics) == 0 || got.Metrics["latency_p99"] != 88 {
		t.Fatal("回滚失败时把原始指标丢了（一次清理问题废掉了本来有效的数据）")
	}
	if len(got.Samples["latency_p99"]) != 3 {
		t.Fatal("原始样本丢失")
	}
	// 但不得进评价
	if got.Evaluable {
		t.Fatal("回滚失败的结果仍被标为可用于评价（脏环境下的数字会参与决策）")
	}
	if len(got.Qualifications) == 0 {
		t.Fatal("没有说明为什么不可评价")
	}
}

// TestRollbackSuccessKeepsEvaluable 是对照组：回滚成功且核验通过时可评价。
func TestRollbackSuccessKeepsEvaluable(t *testing.T) {
	got := FinishExperiment(ExperimentFinishInput{
		Metrics: map[string]float64{"latency_p99": 88},
		Rollback: RollbackReport{
			Attempted: true, Succeeded: true, Verified: true,
		},
	})
	if !got.Evaluable {
		t.Fatalf("回滚成功却不可评价: %+v", got.Qualifications)
	}
}

// TestRollbackNotSupportedIsNotFailure 验证适配器不支持回滚时不算失败。
//
// 「不支持回滚」是能力声明，不是故障。判成失败会让所有
// 无回滚能力的适配器永远不可评价 —— 而它们根本没改动任何东西。
func TestRollbackNotSupportedIsNotFailure(t *testing.T) {
	got := FinishExperiment(ExperimentFinishInput{
		Metrics:  map[string]float64{"m": 1},
		Rollback: RollbackReport{Attempted: false, Succeeded: false, Verified: false},
	})
	if !got.Evaluable {
		t.Fatalf("不支持回滚被判成不可评价（无回滚能力的适配器永远不可评价）: %+v", got.Qualifications)
	}
}

// ============================================================
// 3. 串行锁：同一适配器实例的 apply→run→rollback 必须串行
// ============================================================

// TestRollbackHappensAfterApply 验证顺序正确：apply 先、rollback 后。
func TestRollbackHappensAfterApply(t *testing.T) {
	a := &fakeConfigAdapter{}
	if _, err := a.ApplyConfiguration(context.Background(), nil); err != nil {
		t.Fatalf("apply: %v", err)
	}
	_ = ApplyRunRollback(context.Background(), a, nil, nil)

	a.mu.Lock()
	order := append([]string{}, a.order...)
	a.mu.Unlock()

	if len(order) < 2 {
		t.Fatalf("调用顺序不全: %v", order)
	}
	if order[0] != "apply" {
		t.Fatalf("第一步应是 apply，实际 %v", order)
	}
	// 最后一个动作是回滚或核验
	last := order[len(order)-1]
	if last != "rollback" && last != "verify" {
		t.Fatalf("最后一步应是 rollback/verify，实际 %v", order)
	}
}

// ============================================================
// 4. 失败原因归入 ④-3 的分类
// ============================================================

// TestRollbackFailureIsNotCandidateProblem 验证回滚失败不判候选问题。
//
// 回滚失败是清理环节的问题，与候选内容无关。
// 判成候选问题会让 ③ 换掉一个好候选 —— 而它可能只是
// 适配器的回滚实现有 bug。
func TestRollbackFailureIsNotCandidateProblem(t *testing.T) {
	a := &fakeConfigAdapter{rollbackErr: errors.New("restore failed")}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)

	if rep.Succeeded {
		t.Fatal("应判失败")
	}
	// 回滚失败必须能被识别为「需要隔离实例」，而不是候选问题
	if rep.CandidateProblem {
		t.Fatal("回滚失败被判候选问题（会换掉一个好候选，而根因可能是适配器 bug）")
	}
	if !rep.RequiresIsolation {
		t.Fatal("回滚失败未标 RequiresIsolation（后续实验会继续用脏实例）")
	}
}

// ============================================================
// 5. 核验必须真的被调用
// ============================================================

// TestVerifyAlwaysCalledAfterSuccessfulRollback 验证回滚报成功后必须调核验。
//
// 只调回滚不核验时，「回滚函数返回 success 但实际没恢复」的情形
// 完全无法发现 —— 而这正是回滚实现最常见的 bug。
func TestVerifyAlwaysCalledAfterSuccessfulRollback(t *testing.T) {
	a := &fakeConfigAdapter{}
	_ = ApplyRunRollback(context.Background(), a, nil, nil)

	a.mu.Lock()
	order := append([]string{}, a.order...)
	a.mu.Unlock()

	found := false
	for _, o := range order {
		if o == "verify" {
			found = true
		}
	}
	if !found {
		t.Fatalf("回滚报成功后没调核验（回滚实现 bug 无法发现）: %v", order)
	}
}

// TestVerifyNotCalledWhenRollbackFails 验证回滚已失败时不再调核验。
//
// 没回滚成功就没有「恢复后状态」可核验，再调一次只会得到一个
// 必然失败的结论，把真实原因（回滚本身失败）掩盖成「核验失败」。
func TestVerifyNotCalledWhenRollbackFails(t *testing.T) {
	a := &fakeConfigAdapter{rollbackErr: errors.New("restore failed")}
	_ = ApplyRunRollback(context.Background(), a, nil, nil)

	a.mu.Lock()
	order := append([]string{}, a.order...)
	a.mu.Unlock()

	for _, o := range order {
		if o == "verify" {
			t.Fatalf("回滚失败后仍调了核验（会把真实原因掩盖成核验失败）: %v", order)
		}
	}
}

// ============================================================
// 6. 无核验能力时必须区分「显式声明无变更」与「什么都没核对」
// ============================================================
//
// codex 评审后收紧：初版把「无核验能力」一律判可评价，
// 理由是「不想惩罚简单适配器」。但设计 §7.1 要求
// 「回滚成功且**状态核对通过**」——「没核对」不等于「核对通过」。
//
// 收紧后：适配器必须**显式声明**无状态变更（能力契约）才能免核验。

// noVerifyAdapter 有回滚能力但**没有**核验能力，也未声明无变更。
type noVerifyAdapter struct {
	rollbackCalls int
}

func (n *noVerifyAdapter) RollbackConfig(_ *adapter.Context) (*adapter.Result, error) {
	n.rollbackCalls++
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

// noopDeclaringAdapter 有回滚能力、无核验能力，但**显式声明**无状态变更。
type noopDeclaringAdapter struct{ noVerifyAdapter }

func (n *noopDeclaringAdapter) RollbackConfigIsVerifiableNoop(_ context.Context) bool { return true }

// TestRollbackWithoutVerifyIsNotEvaluable 验证既无核验能力、也未声明无变更时
// **不可评价**。
func TestRollbackWithoutVerifyIsNotEvaluable(t *testing.T) {
	a := &noVerifyAdapter{}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)

	if !rep.Attempted || !rep.Succeeded {
		t.Fatalf("回滚本身应成功: %+v", rep)
	}
	if rep.Verified {
		t.Fatal("无核验能力却标 Verified")
	}
	if rep.VerifiedNoop {
		t.Fatal("未声明无状态变更却标 VerifiedNoop")
	}

	got := FinishExperiment(ExperimentFinishInput{
		Metrics:  map[string]float64{"m": 1},
		Rollback: rep,
	})
	if got.Evaluable {
		t.Fatal("既无核验也未声明无变更，却判可评价（「没核对」不等于「核对通过」）")
	}
	if len(got.Qualifications) == 0 {
		t.Fatal("没有说明为什么不可评价")
	}
}

// TestRollbackWithNoopDeclarationIsEvaluable 验证显式声明无状态变更时可评价。
//
// 这是收紧后的唯一免核验路径：声明是**能力契约**，
// 由适配器自己给出，不由控制面猜测。
func TestRollbackWithNoopDeclarationIsEvaluable(t *testing.T) {
	a := &noopDeclaringAdapter{}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)

	if !rep.VerifiedNoop {
		t.Fatalf("显式声明无状态变更却未标 VerifiedNoop: %+v", rep)
	}
	got := FinishExperiment(ExperimentFinishInput{
		Metrics:  map[string]float64{"m": 1},
		Rollback: rep,
	})
	if !got.Evaluable {
		t.Fatalf("显式声明无状态变更却不可评价: %+v", got.Qualifications)
	}
}

// TestRollbackVerifyFailureOutranksNoopDeclaration 验证核验失败优先于免核验声明。
//
// 同时具备两种能力的适配器，若核验真的跑了且失败，
// 不能被「我声明了无变更」这句话抵掉 —— 事实优先于声明。
func TestRollbackVerifyFailureOutranksNoopDeclaration(t *testing.T) {
	a := &verifyFailingNoopAdapter{}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)

	if rep.Succeeded {
		t.Fatal("核验失败却判回滚成功")
	}
	got := FinishExperiment(ExperimentFinishInput{Rollback: rep})
	if got.Evaluable {
		t.Fatal("核验失败却判可评价（声明不能抵掉已发生的事实）")
	}
}

// verifyFailingNoopAdapter 同时有核验能力（且会失败）与免核验声明。
type verifyFailingNoopAdapter struct{ noVerifyAdapter }

func (v *verifyFailingNoopAdapter) VerifyRolledBack(context.Context) error {
	return errors.New("配置项 workers 仍为 16")
}
func (v *verifyFailingNoopAdapter) RollbackConfigIsVerifiableNoop(context.Context) bool { return true }
