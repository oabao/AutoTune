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
//	problems —— 可归因，但报告内部不自洽（自相矛盾 / 记账不同步）。逐条 `t.Error`
//	             更合适：一条挂了不掩盖其余各条。
//
// # 为什么写成函数而不是直接内联断言（P1-fix review 修的就是这里）
//
// 内联版本有一段假红，只在「全候选 VALID 但全被资格剥夺」那一格触发，而那一格
// 用 e2e 跑很难稳定构造出来 —— 删掉守卫的下一次改动不会被任何人拦住。
// 抽出来之后 `TestFrontDiagnosis` 用手搓 report 把**每个方向**都钉住（含「不许假红」）。
//
// # 本函数的判据依赖两条**外部不变量**（改坏了等于关掉这些断言）
//
//	① 前沿非空时 `ParetoFront` 必返回 ≥1（支配关系反对称 ⇒ 有限集合极大元不被支配）
//	   ⇒ **本函数只在 `len(ParetoFront) == 0` 的 report 上执行**。所以下面的计数判据
//	   全部只在「前沿为空」这个前提下成立，**不能搬到「前沿非空」的场景去用**：
//	   那时 `PARETO_OPTIMAL` 恒 ≥1，任何「> 0」判据都会变成永远报警的假红。
//	② `SelectFrontInputs` 只对 `Qualified()` 的候选赋 `DOMINATED`（`qualification.go:230-232`）。
//	   这正是不许用 `ClassValid` 当「有定论」代理的原因（见下），
//	   也是为什么改成 `DOMINATED/PARETO_OPTIMAL` 之后那个形态会**静默**（不再报）：
//	   `{VALID:N>0}, disq==0, front==0` 在生产路径上产不出来，但若 ② 被改坏，它会静默通过。
//	   **不许多加一条 `ClassValid` 判据去兜底** —— 那会把报告时点被污染的取值重新引进判据。
func frontDiagnosis(report *optimizer.Report) (fatal string, problems []string) {
	if report == nil || len(report.ParetoFront) > 0 {
		return "", nil
	}
	cc := report.ClassificationCount
	promising := cc[optimizer.ClassPromising]
	disq := report.QualificationsDisqualified

	// frontPassed = 「候选曾被前沿筛选阶段处理过」的计数。
	//
	// 这两个分类**只在 `SelectFrontInputs` / `ParetoFront` 跑过时才被赋值**
	// （`qualification.go:232` 打 `DOMINATED`、`engine.go:899` 打 `PARETO_OPTIMAL`）。
	// 所以在「本函数前提 `front == 0`」下它们非零 ⇒ 分类与前沿**记账不同步**
	// —— 这是接线缺陷，比「漏筛某个候选」更准确（漏筛是其中一个成因）。
	//
	// ★ 不能用 `ClassValid` 当「有定论」的代理：报告时点残留的 `VALID` 只可能是
	// 「判 VALID 但资格不合格」那批（合格的 VALID 已被原地改写成 DOMINATED），
	// 而那批按设计不入知识库。用它会在「全 VALID 但全被剥夺」那格**假红**，
	// 并给出错误的归因（真因在资格侧，归 T06）。
	//
	// ★ `disq == 0` 守卫**不能省**：本判据依赖上述不变量 ②。若哪天 `SelectFrontInputs`
	// 改成对不合格候选也标分类，`disq > 0 && frontPassed > 0` 就会同时成立，
	// 没有守卫就会报一句错误的「记账不同步」。按**今天的实现**推，这个守卫恒真无害；
	// 但防御断言的目的是挡住「前提被改坏」，所以留着。
	frontPassed := cc[optimizer.ClassParetoOptimal] + cc[optimizer.ClassDominated]

	// 先判「记账不同步」：它比「给不出理由」更**具体**，归因指向前沿筛选/分类记账，
	// 而不是让读者去查归因链。与 R2/R3 那条「不许抢判定」同一纪律：更具体的先出面。
	if frontPassed > 0 && disq == 0 {
		problems = append(problems, fmt.Sprintf(
			"前沿为空但有 %d 个候选已带 DOMINATED/PARETO_OPTIMAL ⇒ 分类与前沿记账不同步"+
				"（候选不可能既过前沿筛选又不在前沿里）：classes=%v", frontPassed, cc))
	}
	// 既没有未决、也没有前沿记账、也没有剥夺 ⇒ 报告真的给不出任何理由。
	// 这是本缺陷的正面形态（P4 失败时 `classes={PROMISING:12 REGRESSION:8}` 就走这里放过）。
	if promising == 0 && frontPassed == 0 && disq == 0 {
		return fmt.Sprintf("前沿为空但报告给不出理由（PROMISING=%d，"+
			"DOMINATED/PARETO_OPTIMAL=%d，资格剥夺=%d）：这正是 replay 把「无法评价」"+
			"读成「退化」的那个洞", promising, frontPassed, disq), nil
	}
	// 空前沿却声称有改善 ⇒ 自相矛盾（改善率只从 frontier 取）。
	for m, v := range report.Improvement {
		if v != 0 {
			problems = append(problems, fmt.Sprintf("前沿为空时 %s 的改善率应为 0，实际 %v", m, v))
		}
	}
	return "", problems
}
