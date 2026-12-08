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
// # 分层：真实生产路径不可达，函数层面可达
//
// 本函数见的是**已生成**的报告：`ParetoFront` 对非空输入必返回 ≥1 非支配点
// （支配关系反对称 ⇒ 有限集合极大元不被支配），而 `engine.go:897-898` 先
// `SelectFrontInputs` 再 `ParetoFront` ⇒ `front == 0` ⟺ 本轮没给任何候选打过
// `DOMINATED`/`PARETO_OPTIMAL`。所以下面两条在真实流水线上抓不到东西；
// 它们守的是**接线缺陷**（有人改了 `SelectFrontInputs` / 前沿记账 / 分类落库），
// 活性由 `TestFrontDiagnosis` 的手搓 report 保证。**别**据此认为
// 「生产触发不了的断言都该删」—— 那是比原缺陷更坏的一条通则。
//
// # 为什么 `disq == 0` 三条都保留
//
// 守卫的意义是「**前提被改坏时要能发现**」，不是「按当前实现推出来的多余条件」。
// 若哪天 `SelectFrontInputs` 对未 Qualified 的候选也赋分类，`disq > 0 && frontPassed > 0`
// 会同时成立 —— 删掉守卫就会误报「记账不同步」。①②③ 都出现 `disq` 不是重复，不要合并。
//
// # 为什么不能用 `ClassValid` 当「已取得定论」的代理
//
// `SelectFrontInputs` 把每个 `VALID && Qualified()` 原地改写成 DOMINATED，
// ⇒ 报告时点残留的 `VALID` 只可能是「曾判 VALID 但 !Qualified()」，而 `engine.go:906-911`
// 又不让它们进知识库 ⇒ 把它算进「有定论」必然虚高（P5 假红即由此来）。
// **但**它可以做**直接不变量**（② 的形状）：`disq == 0 ⇒ count(VALID) == 0` 是流水线的
// 必然结果。硬规则的准确表述是「不得把 ClassValid 当**定论代理**」，不是「绝不许出现」。
//
// # 前提依赖（抄用者必读）
//
// ①/② 依赖两件事：本函数**只在 `front == 0` 时**往下执行；`SelectFrontInputs`
// **先 `continue` 不合格者、再赋 `DOMINATED`**。谁把这套判据抄进不早返回的场景（如 P5），
// `frontPassed > 0` 在正常报告上恒真 ⇒ 变成**永远报警的假红**（与恒假同源，都是丢了前提）。
func frontDiagnosis(report *optimizer.Report) (fatal string, problems []string) {
	if report == nil || len(report.ParetoFront) > 0 {
		return "", nil
	}
	cc := report.ClassificationCount
	disq := report.QualificationsDisqualified
	promising := cc[optimizer.ClassPromising]
	// 前沿阶段分类：DOMINATED 由 SelectFrontInputs 赋（qualification.go:232），
	// PARETO_OPTIMAL 由 ParetoFront 赋（engine.go:899-900）——两者**共同**定义「前沿筛选跑过」。
	//
	// ★ 只取 PARETO_OPTIMAL 会漏掉另一半：「DOMINATED 已赋值而前沿为空」同样是记账不同步
	// （变异 M2 专门证明这一项承重，见 TestFrontDiagnosis 的 DOMINATED 用例）。
	frontPassed := cc[optimizer.ClassParetoOptimal] + cc[optimizer.ClassDominated]

	// ① 记账同步：前沿为空 ⇒ 不该有候选带着「前沿筛选阶段」的分类。
	if disq == 0 && frontPassed > 0 {
		problems = append(problems, fmt.Sprintf(
			"前沿为空但仍有 %d 个候选带前沿阶段分类（PARETO_OPTIMAL/DOMINATED）⇒ 分类与前沿记账不同步",
			frontPassed))
	}
	// ② 资格改写：SelectFrontInputs 只改写 Qualified() 的 VALID ⇒ 无剥夺却仍有 VALID =
	// 改写没跑全（① 抓不到的另一半：改写根本没发生，所以也不会留下 DOMINATED）。
	if disq == 0 && cc[optimizer.ClassValid] > 0 {
		problems = append(problems, fmt.Sprintf(
			"无资格剥夺却残留 %d 个 VALID 分类 ⇒ SelectFrontInputs 未处理它们（分类与资格记账不同步）",
			cc[optimizer.ClassValid]))
	}
	// ③ 一点理由都没有 —— 本缺陷的正面形态
	// （P4 失败时 `classes={PROMISING:12 REGRESSION:8}` 就走这里放过）。
	if promising == 0 && disq == 0 && frontPassed == 0 && cc[optimizer.ClassValid] == 0 {
		return fmt.Sprintf("前沿为空但报告给不出理由（PROMISING=%d，前沿阶段分类=%d，VALID=%d，资格剥夺=%d）："+
			"这正是 replay 把「无法评价」读成「退化」的那个洞",
			promising, frontPassed, cc[optimizer.ClassValid], disq), nil
	}
	// ④ 空前沿却声称有改善 ⇒ 自相矛盾（改善率只从 frontier 取）。
	for m, v := range report.Improvement {
		if v != 0 {
			problems = append(problems, fmt.Sprintf("前沿为空时 %s 的改善率应为 0，实际 %v", m, v))
		}
	}
	return "", problems
}
