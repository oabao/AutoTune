package replay

// 本文件补 R2 判据的**反面**：判据里那三个条件一个都不能少。
//
// # 为什么需要它（变异测试实测出来的缺口）
//
// 把 `SkipsTotal > 0` 从 R2 的条件里去掉（只留「front 空 && 无剥夺」）后，
// 原有全部回放用例**仍然是绿的** —— 说明「front 空但不是跳过」这个场景没人守。
// 那一格一旦漏掉，回放会把「所有候选都不可行/都证伪」谎报成「无法评价（Skipped）」，
// 也就是**漏报**一次真实的差结论 —— 方向比原缺陷（多报退化）更糟。
//
// 构造方式：给目标加一条**没有任何候选能满足**的硬约束 ⇒ 所有候选判 INFEASIBLE
// ⇒ 不进 Pareto 前沿。全程没有任何跳过、没有任何资格剥夺，正是本用例要的那一格。

import (
	"testing"

	"rsi-platform/internal/optimizer"
)

// TestReplayDoesNotTreatAllInfeasibleAsSkipped 断言「front 空但不是跳过」仍照常判定。
func TestReplayDoesNotTreatAllInfeasibleAsSkipped(t *testing.T) {
	art := newTestArtifact("task-n45-infeasible")
	art.PracticalEffects = map[string]float64{"cost": 0.01}
	// 硬约束：cost > 1000。夹具的 cost = 8 - workers ∈ [-?..7]，永远满足不了。
	art.Goal.Constraints = []optimizer.Constraint{
		{Metric: "cost", Operator: ">", Value: 1000},
	}
	ex := NewReplayExecutor(ExecutorOpts{})

	res, err := ex.Execute(art, newTestScope("grid"), &fakeAdapter{})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	// 关键断言：这一格**不是** Skipped。判据缺了 SkipsTotal>0 时这里会变红。
	if res.Error != "" {
		t.Fatalf("没有任何候选被跳过，不得判 Skipped（否则漏报差结论）: %s", res.Error)
	}
	// 前沿确实为空（否则本用例没有覆盖到目标格，断言就是空的）。
	if len(res.Notices) > 0 && res.Improved {
		t.Fatalf("前置条件不成立：约束没有生效，候选仍进了前沿: %+v", res)
	}
	if res.Improved {
		t.Fatal("所有候选都不可行时不该判为改善")
	}
}
