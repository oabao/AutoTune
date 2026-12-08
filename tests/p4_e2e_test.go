package e2e

import (
	"fmt"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// TestP4EndToEndOptimization 验证 P4 MVP 闭环（plan.md §9.4）：
// 创建目标 → 采集基线 → 发现参数 → 生成候选 → 运行实验 → 验证正确性 → 评价性能 → 输出报告。
func TestP4EndToEndOptimization(t *testing.T) {
	bin := buildDemo(t)
	ga := goadapter.New()
	actx := &adapter.Context{
		ProgramID: "go-demo",
		// 基线配置：workers 取较大值，使搜索空间能覆盖更低 workers 找到改善。
		Configuration: map[string]interface{}{"command": bin, "size": 1000000, "workers": 32},
	}
	be := benchmark.NewEngineWithRounds(3)
	searcher := &optimizer.GridSearch{} // 保证覆盖 workers 范围端点
	goal := &optimizer.Goal{
		ID:             "goal-1",
		Minimize:       []string{"cpu_seconds", "memory_bytes"},
		Constraints:    []optimizer.Constraint{{Metric: "throughput", Operator: ">=", Value: 0}},
		MaxExperiments: 20,
	}
	spec := benchmark.RunSpec{
		ExperimentID: "exp-1", TaskID: "task-1", ProgramID: "go-demo", AdapterID: "go-adapter",
	}
	engine := optimizer.NewEngine(ga, be, searcher, benchmark.Workload{ID: "wl-1"}, spec)

	report, err := engine.Run(goal, actx)
	if err != nil {
		t.Fatalf("优化闭环失败: %v", err)
	}

	if len(report.Baseline) == 0 {
		t.Errorf("基线应非空")
	}
	if len(report.Candidates) == 0 {
		t.Errorf("应生成并评价候选")
	}
	// 空前沿是**合法**结果（没有任何候选取得统计定论），但必须**可归因**。
	// 判定逻辑抽到 frontDiagnosis 里，好让每个方向都能被手搓 report 的单测钉住
	// （写在 e2e 里只能靠跑整条闭环才碰得到某个方向）。
	if fatal, problems := frontDiagnosis(report); fatal != "" {
		t.Fatal(fatal)
	} else {
		for _, p := range problems {
			t.Error(p)
		}
	}
	for _, m := range goal.Minimize {
		if _, ok := report.Improvement[m]; !ok {
			t.Errorf("改善率应含 %s", m)
		}
	}
	t.Logf("baseline=%v improvement=%v candidates=%d front=%d classes=%v",
		report.Baseline, report.Improvement, len(report.Candidates), len(report.ParetoFront), report.ClassificationCount)
}

// frontDiagnosis 判定「前沿为空」这一状态是否**可归因**、且**不自相矛盾**。
//
// 返回 (fatal, problems)：
//
//	fatal    —— 非空 = 报告给不出任何理由。这是本缺陷的正面形态（「无法评价」会被
//	             上层读成「评价为退化」），必须让调用方 `t.Fatal` 而不是 `t.Error`：
//	             后面的断言都建立在「这份报告说得清自己」之上。
//	problems —— 可归因，但报告内部不自洽（自相矛盾 / 漏筛）。逐条 `t.Error` 更合适：
//	             一条挂了不掩盖其余各条。
//
// # 为什么写成函数而不是直接内联断言（P1-fix review 修的就是这里）
//
// 内联版本有一段假红，只在「全候选 VALID 但全被资格剥夺」那一格触发，而那一格
// 用 e2e 跑很难稳定构造出来 —— 删掉守卫的下一次改动不会被任何人拦住。
// 抽出来之后 `TestFrontDiagnosis` 用手搓 report 把**每个方向**都钉住（含「不许假红」）。
func frontDiagnosis(report *optimizer.Report) (fatal string, problems []string) {
	if report == nil || len(report.ParetoFront) > 0 {
		return "", nil
	}
	promising := report.ClassificationCount[optimizer.ClassPromising]
	disq := report.QualificationsDisqualified
	// 有候选已取得统计定论（VALID / PARETO_OPTIMAL）。
	//
	// ★ 别用 `promising == 0` 当「已有定论」的代理：前者只说明「没有未决」，
	// 后者要求真的有候选跑完了全部判定。两者在「全剥夺」那一格会分叉
	// （classes={VALID:10}、disq=10、front=0 完全合法）—— 用代理就会**假红**，
	// 而且报错文案「漏筛」是错误归因（真因是资格剥夺，归 T06 那格）。
	// 所以两个条件都要：`decided > 0` **且** `disq == 0`。
	decided := report.ClassificationCount[optimizer.ClassValid] +
		report.ClassificationCount[optimizer.ClassParetoOptimal]

	// 先判「漏筛」：它比「给不出理由」更**具体**（有候选跑完全部判定却没进前沿），
	// 归因指向前沿筛选，而不是让读者去查归因链。与 R2/R3 那条「不许抢判定」同一纪律：
	// 更具体的结论先出面。（PARETO_OPTIMAL 存在而前沿为空在正常路径上不可能 ——
	// 分类是在遍历 front 时打的 —— 所以这是纯防御断言，命中即接线缺陷。）
	if decided > 0 && disq == 0 {
		problems = append(problems, fmt.Sprintf(
			"前沿为空且有候选已取得统计定论（VALID/PARETO_OPTIMAL=%d）⇒ 前沿筛选漏了候选："+
				"classes=%v", decided, report.ClassificationCount))
	}
	// 既没有未决、也没有定论、也没有剥夺 ⇒ 报告真的给不出任何理由。这是本缺陷的正面形态。
	if promising == 0 && decided == 0 && disq == 0 {
		return fmt.Sprintf("前沿为空但报告给不出理由（PROMISING=%d，VALID/PARETO_OPTIMAL=%d，"+
			"资格剥夺=%d）：这正是 replay 把「无法评价」读成「退化」的那个洞",
			promising, decided, disq), nil
	}
	// 空前沿却声称有改善 ⇒ 自相矛盾（改善率只从 frontier 取）。
	for m, v := range report.Improvement {
		if v != 0 {
			problems = append(problems, fmt.Sprintf("前沿为空时 %s 的改善率应为 0，实际 %v", m, v))
		}
	}
	return "", problems
}
