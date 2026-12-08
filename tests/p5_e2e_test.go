package e2e

import (
	"fmt"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/optimizer"
)

// TestP5KnowledgeExtraction 验证实验完成后自动沉淀知识（plan.md §10.3）。
//
// # 本用例断言的是「不变量」，不是「本轮一定有结论」
//
// 这条链路的下游有一层**统计随机量**：一个候选是否取得统计定论，取决于
// go-demo 这次跑出来的样本分布（样本不足 / 差异不显著 ⇒ PROMISING）。所以
// 「本轮存在 K4（已验证模式）」在夹具上是概率事件（实测 20 轮里约 14 轮有、6 轮没有），
// 把它写成 `if len(valid) == 0 { t.Errorf(...) }` 就是把随机量当确定量 —— 必然假红。
//
// 真正确定的是两端之间的**因果关系**：
//
//	有统计定论 ⇒ 必须沉淀出 K4         （链路必须通，不许静默丢知识）
//	无统计定论 ⇒ 必须不产出 K4         （知识库不许被未定论/被支配的候选污染）
//	无定论且零知识 ⇒ 必须能说清为什么  （「全未决」「全资格剥夺」「全被证伪」都是合法零）
//
// 这三条对每个候选都成立，与样本分布无关，因此可以重复运行。
func TestP5KnowledgeExtraction(t *testing.T) {
	bin := buildDemo(t)
	ga := goadapter.New()
	actx := &adapter.Context{
		ProgramID:     "go-demo",
		Configuration: map[string]interface{}{"command": bin, "size": 1000000, "workers": 32},
	}
	be := benchmark.NewEngineWithRounds(3)
	searcher := &optimizer.GridSearch{}
	goal := &optimizer.Goal{
		ID:             "goal-1",
		Minimize:       []string{"cpu_seconds", "memory_bytes"},
		Constraints:    []optimizer.Constraint{{Metric: "throughput", Operator: ">=", Value: 0}},
		MaxExperiments: 12,
	}
	spec := benchmark.RunSpec{
		ExperimentID: "exp-1", TaskID: "task-1", ProgramID: "go-demo", AdapterID: "go-adapter",
	}
	engine := optimizer.NewEngine(ga, be, searcher, benchmark.Workload{ID: "wl-1"}, spec)
	store := knowledge.NewStore()
	engine.SetKnowledgeStore(store)

	// 报告必须接住：本轮到底有没有候选取得统计定论，只能从分类计数里读。
	report, err := engine.Run(goal, actx)
	if err != nil {
		t.Fatalf("优化失败: %v", err)
	}

	// 有效参数组合（K4 已验证模式）。**它是否为空由本轮统计结果决定**，不是缺陷信号。
	valid := store.Query(knowledge.Filter{Type: knowledge.TypeValidatedPattern})

	// 不变量：三态断言（有定论 / 无定论 / 无定论且零知识）见 p5KnowledgeInvariantViolations。
	for _, violation := range p5KnowledgeInvariantViolations(report, store) {
		// 「归因不明」是 fatal：它意味着这份报告连自己为什么是零都说不清，
		// 后面「知识必须有证据」之类的断言都建立在「报告说得清自己」之上。
		if violation.Code == p5UnexplainedZeroKnowledge {
			t.Fatalf("%v", violation)
		}
		t.Error(violation)
	}

	// 与不变量无关、对所有 K4 恒真的结构约束：知识必须有证据来源（D05 §11.3）。
	for _, k := range valid {
		if len(k.Evidence.SourceExperimentIDs) == 0 {
			t.Errorf("知识必须有证据来源")
		}
	}

	t.Logf("沉淀知识 %d 条，其中有效模式 %d 条；分类计数=%v；资格剥夺=%d；判为「有定论」=%d",
		store.Count(), len(valid), report.ClassificationCount,
		report.QualificationsDisqualified, p5DecidedCount(report))
}

// TestP5KnowledgeInvariantTable 用构造夹具把不变量的**每个状态**都走一遍。
//
// 真实链路每轮只落在其中一种状态（有定论 或 无定论），所以只靠端到端用例
// 无法确定性地证明「另一条守卫也会响」—— 守卫写错了可能连续多轮都是绿的。
// 这里用最小夹具（分类计数 + 知识库）把四种合法形态与三种违规形态逐条钉住，
// 顺带钉住两个容易写错的边界：
//
//	① 「VALID 但资格剥夺」**不算**有定论（它不入知识库，见 engine.go:909-911）；
//	   这一形态**不手搓计数**，而是走生产函数链（SelectFrontInputs → ParetoFront →
//	   BuildReport）造出来 —— 见 p5DisqualifiedOnlyReport 的理由。
//	② 「候选全被证伪」那一轮知识库非空但零 K4 —— 归因明确，不许报「归因不明」。
func TestP5KnowledgeInvariantTable(t *testing.T) {
	// p5StoreWith 按分类造知识库：走生产抽取器，避免手搓 Knowledge 与校验规则漂移。
	p5StoreWith := func(t *testing.T, classifications ...string) *knowledge.Store {
		t.Helper()
		store := knowledge.NewStore()
		for i, class := range classifications {
			out := knowledge.ExperimentOutcome{
				ExperimentID:   "exp-fixture",
				CandidateID:    fmt.Sprintf("cand-%d", i),
				Classification: class,
				Config:         map[string]interface{}{"size": 1000 * (i + 1)},
				Metrics:        map[string]float64{"cpu_seconds": float64(i + 1)},
				Language:       "go",
			}
			for _, k := range knowledge.ExtractKnowledge(out) {
				if err := store.Create(k); err != nil {
					t.Fatalf("造夹具失败（分类 %s）: %v", class, err)
				}
			}
		}
		return store
	}

	// p5ReportWith 造最小报告：分类计数 + 资格剥夺数就是判定不变量所需的全部输入。
	p5ReportWith := func(counts map[string]int, disqualified int) *optimizer.Report {
		cc := make(map[string]int, len(counts))
		for class, n := range counts {
			cc[class] = n
		}
		return &optimizer.Report{
			ClassificationCount:        cc,
			QualificationsDisqualified: disqualified,
		}
	}

	cases := []struct {
		name        string
		report      *optimizer.Report
		store       *knowledge.Store
		wantDecided int // 「有定论」的候选数（p5DecidedCount 的输出），与 want 分开断言
		want        []p5InvariantCode
	}{
		{
			name:        "有定论且沉淀出 K4（合法）",
			report:      p5ReportWith(map[string]int{optimizer.ClassParetoOptimal: 2, optimizer.ClassDominated: 3}, 0),
			store:       p5StoreWith(t, optimizer.ClassParetoOptimal, optimizer.ClassParetoOptimal),
			wantDecided: 2,
			want:        nil,
		},
		{
			name:        "有定论却没有 K4（沉淀链路断）",
			report:      p5ReportWith(map[string]int{optimizer.ClassParetoOptimal: 2}, 0),
			store:       p5StoreWith(t),
			wantDecided: 2,
			want:        []p5InvariantCode{p5MissingValidatedPattern},
		},
		{
			name:        "无定论：全未决 + 零知识（合法）",
			report:      p5ReportWith(map[string]int{optimizer.ClassPromising: 4}, 0),
			store:       p5StoreWith(t, optimizer.ClassPromising, optimizer.ClassPromising),
			wantDecided: 0,
			want:        nil,
		},
		{
			// ★ 这一格专门防「decided 用 VALID 计数」的错：生产函数链造出来的报告里
			// VALID:3、disq:3、零前沿、零知识。若 decided 含 ClassValid ⇒ 3 > 0 ⇒ 误报
			// MISSING_VALIDATED_PATTERN（「沉淀链路断了」），而真因是资格剥夺、按设计不产知识。
			name:        "无定论：全候选 VALID 但全被资格剥夺（生产函数链构造）",
			report:      p5DisqualifiedOnlyReport(3),
			store:       p5StoreWith(t),
			wantDecided: 0,
			want:        nil,
		},
		{
			name:        "无定论：全被证伪 + 只有 K1 负向知识（合法，归因明确）",
			report:      p5ReportWith(map[string]int{"INVALID": 2, "REGRESSION": 1}, 0),
			store:       p5StoreWith(t, "INVALID", "INVALID", "REGRESSION"),
			wantDecided: 0,
			want:        nil,
		},
		{
			// 常驻探针（防「DOMINATED 按对称美学加进 decided」）：
			// 这是一份**自相矛盾**的报告 —— 零前沿却带着 DOMINATED、知识库里还有 K4。
			// 生产路径推不出它，所以它只能手搓；它的用途不是描述现实，而是把
			// 「decided 一旦虚高，污染检查就会失效」这件事变成机器可验的。
			//
			// ★ 失效形态是**漏报**，不是错报：decided 一旦 >0，函数就在 `return nil`
			// 处提前返回，下面 else 里的污染检查根本到不了 ⇒ 被污染的 K4 **一条都不报**
			// （变异实测 got []，不是 [MISSING_VALIDATED_PATTERN]）。
			// 「错报成沉淀链路断了」只在 k4==0 时才会出现，别把两者混为一谈。
			name:        "不一致报告：无前沿 + DOMINATED:3 + 有 K4（污染不许被 decided 虚高掩盖）",
			report:      p5ReportWith(map[string]int{optimizer.ClassDominated: 3}, 0),
			store:       p5StoreWith(t, optimizer.ClassParetoOptimal),
			wantDecided: 0,
			want:        []p5InvariantCode{p5PollutedValidatedPattern},
		},
		{
			name:        "无定论却产出 K4（知识库被污染）",
			report:      p5ReportWith(map[string]int{optimizer.ClassPromising: 1}, 0),
			store:       p5StoreWith(t, optimizer.ClassParetoOptimal),
			wantDecided: 0,
			want:        []p5InvariantCode{p5PollutedValidatedPattern},
		},
		{
			name:        "零定论 + 零 PROMISING + 零资格剥夺 + 零知识（归因不明）",
			report:      p5ReportWith(map[string]int{}, 0),
			store:       p5StoreWith(t),
			wantDecided: 0,
			want:        []p5InvariantCode{p5UnexplainedZeroKnowledge},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Logf("分类计数=%v；资格剥夺=%d；「有定论」=%d；知识库 %d 条",
				tc.report.ClassificationCount, tc.report.QualificationsDisqualified,
				p5DecidedCount(tc.report), tc.store.Count())
			// 先钉住「有定论」的判定本身：不变量只是它的下游消费者，
			// 判定口径错了（例如把 VALID 算进来），下游断言全都会跟着错。
			if got := p5DecidedCount(tc.report); got != tc.wantDecided {
				t.Fatalf("「有定论」候选数不符：got %d，want %d（分类计数=%v，资格剥夺=%d）",
					got, tc.wantDecided, tc.report.ClassificationCount, tc.report.QualificationsDisqualified)
			}
			got := p5Codes(p5KnowledgeInvariantViolations(tc.report, tc.store))
			if len(got) != len(tc.want) {
				t.Fatalf("违反项数量不符：got %v，want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("第 %d 条违反项不符：got %v，want %v", i, got, tc.want)
				}
			}
		})
	}
}

// p5InvariantCode 标识一条不变量违反的类别。
//
// 用枚举而不是自由文本，是为了让表驱动用例能断言到**具体哪一条守卫**响了：
// 每个错误类别的成因不同（沉淀链路断 / 知识库被污染 / 归因不明），
// 用文本匹配会在改文案时静默失效。
type p5InvariantCode string

const (
	// p5WiringBroken：入参缺失（报告或知识库为 nil）—— 测试接线缺陷，不是产品行为。
	p5WiringBroken p5InvariantCode = "WIRING_BROKEN"
	// p5MissingValidatedPattern：有候选取得统计定论，却没有沉淀出任何 K4。
	p5MissingValidatedPattern p5InvariantCode = "MISSING_VALIDATED_PATTERN"
	// p5PollutedValidatedPattern：没有候选取得统计定论，却产出了 K4。
	p5PollutedValidatedPattern p5InvariantCode = "POLLUTED_VALIDATED_PATTERN"
	// p5UnexplainedZeroKnowledge：零 K4、零知识，且找不到任何归因。
	p5UnexplainedZeroKnowledge p5InvariantCode = "UNEXPLAINED_ZERO_KNOWLEDGE"
)

// p5Violation 是一条不变量违反记录。
type p5Violation struct {
	Code   p5InvariantCode
	Detail string
}

// String 让 t.Error 直接打出可读的失败原因（含类别，便于定位是哪条守卫）。
func (v p5Violation) String() string {
	return fmt.Sprintf("[%s] %s", v.Code, v.Detail)
}

// p5Codes 抽取违反项的类别序列（顺序由判定路径决定，稳定）。
func p5Codes(violations []p5Violation) []p5InvariantCode {
	if len(violations) == 0 {
		return nil
	}
	codes := make([]p5InvariantCode, 0, len(violations))
	for _, v := range violations {
		codes = append(codes, v.Code)
	}
	return codes
}

// p5DisqualifiedOnlyReport 用**生产函数链**造出「全候选 VALID 但全被资格剥夺」那一轮的报告：
//
//	Evaluation{VALID} × n → SelectFrontInputs → ParetoFront → BuildReport
//
// # 为什么这里不能手搓 ClassificationCount
//
// 这一格的语义恰恰在于**报告时点 VALID 的含义已经变了**：
// SelectFrontInputs（qualification.go:232）会把每个「VALID && Qualified」原地改写为
// DOMINATED，只有「VALID 但 !Qualified」还保留 VALID。所以「VALID 计数」在这一格
// 天然虚高 —— 手搓 `map[string]int{ClassValid: 3}` 只是把结论抄一遍，证明不了
// 生产链路真的会产生它。走一遍生产函数，夹具的合法性由产品代码自己给出。
//
// 期望结果（由产品语义决定，不是由断言决定）：
//
//	ClassificationCount = {VALID: n}     —— 全部留在 VALID 因为全都不合格
//	ParetoFront         = 空
//	QualificationsDisqualified = n
//	⇒ p5DecidedCount = 0（只数 PARETO_OPTIMAL）
//
// 这正是「decided 若含 ClassValid 就会误报沉淀链路断」的现场。
func p5DisqualifiedOnlyReport(n int) *optimizer.Report {
	const (
		cpuMetric    = "cpu_seconds"
		memoryMetric = "memory_bytes"
	)
	goal := &optimizer.Goal{ID: "goal-fixture", Minimize: []string{cpuMetric, memoryMetric}}
	evals := make([]*optimizer.EvaluatedCandidate, 0, n)
	for i := 0; i < n; i++ {
		evals = append(evals, &optimizer.EvaluatedCandidate{
			Candidate: &optimizer.Candidate{
				ID:     fmt.Sprintf("cand-%d", i),
				Config: map[string]interface{}{"workers": 2 * (i + 1)},
			},
			Evaluation: &optimizer.Evaluation{
				Classification: optimizer.ClassValid,
				Correctness:    true,
				Metrics: map[string]float64{
					cpuMetric:    float64(i+1) * 0.001,
					memoryMetric: float64(1000 * (i + 1)),
				},
			},
			// ROLLBACK_FAILED 是**剥夺**资格的码（disqualifyingCodes 里为 true）：
			// 它表达「清理环节没核验完，这份数据不能拿来下结论」，与候选本身好坏无关。
			Qualifications: []optimizer.Qualification{{
				Code:   optimizer.QualRollbackFailed,
				Reason: "夹具：回滚失败且环境状态未知 ⇒ 数据不具备评价资格",
			}},
		})
	}
	valid := optimizer.SelectFrontInputs(evals)          // 全 !Qualified ⇒ 返回空，且不改分类
	front := optimizer.ParetoFront(valid, goal.Minimize) // 空
	return optimizer.BuildReport(goal, map[string]float64{}, evals, front)
}

// p5DecidedCount 返回「本轮取得统计定论」的候选数。
//
// # 为什么只有 PARETO_OPTIMAL，不含 VALID，也不含 DOMINATED
//
// 已按生产代码核实（BuildReport 的调用点在 Pareto 排序**之后**：engine.go:897-901 排序
// → engine.go:930 才组装报告），所以 ClassificationCount 记的是**终局分类**，不是排序前的分类：
//
//	① VALID 不计入 —— SelectFrontInputs（qualification.go:220-236）已把每个
//	   「VALID 且 Qualified」改写成 DOMINATED，只剩「VALID 但资格被剥夺」还叫 VALID。
//	   而这些候选被 engine.go:909-911 的 `if !ev.Qualified() { continue }` 挡在知识库之外，
//	   它们**必然**不产 K4。若把 VALID 计入「有定论」，那么「全资格剥夺」那一轮
//	   （真实存在，且此时零 K4 是正确结果）会被误判成「沉淀链路断了」。
//	② DOMINATED 不计入 —— 它确实是统计定论，但 knowledge.ExtractKnowledge
//	   （extractor.go:29）只对 "PARETO_OPTIMAL" / "VALID" 产 K4，DOMINATED 落到
//	   `default: return nil`，即**不产任何知识**。它进分子会让不变量自相矛盾。
//	③ 剩下的 PARETO_OPTIMAL 与 K4 是 1:1 的：
//	   前沿成员全部来自 SelectFrontInputs ⇒ 全部 Qualified() ⇒ 不会被 909-911 跳过；
//	   知识 ID 为 k-<ExperimentID>-<CandidateID>，逐候选唯一 ⇒ 一条候选恰好一条 K4。
//
// 于是「K4 条数 == PARETO_OPTIMAL 计数」是构造性等式，不变量断言才有意义。
//
// # ★ 「有定论 ⇒ 有 K4」只能读成**存在性**
//
// knowledge.ExtractKnowledge 的 `default: return nil`（extractor.go:52）同时覆盖
// **PROMISING 和 DOMINATED**：这两类都不产知识，而它们都真实地出现在一届运行里
// （DOMINATED 就是「统计上有定论、但被支配」的候选）。所以不变量那条
// 「有定论 ⇒ 必须产出 K4」只断言 **len(valid) != 0（存在至少一条）**，
// 而不是「每个有定论的候选都要有一条 K4」。
//
// 上面 ③ 的 1:1 等式**只对 PARETO_OPTIMAL 成立**（分子只有它）。若哪天有人把
// DOMINATED 也算进分子，等式立刻不成立 —— 此时**正确做法是退回存在性断言**，
// 绝不能反过来「给被支配候选补一条 K4」：那是把未验证的优化结论写进已验证知识库，
// 正是 AGENTS.md 明令禁止的事。这也是 DOMINATED 不许进分子的第二个理由。
func p5DecidedCount(report *optimizer.Report) int {
	if report == nil {
		return 0
	}
	// ⚠️ 只能取 PARETO_OPTIMAL。别「顺手」把 ClassValid / ClassDominated 加进来：
	//   + ClassValid   ⇒ 「全候选 VALID 但全被资格剥夺」轮误报「沉淀链路断了」
	//                    （现场见 p5DisqualifiedOnlyReport 造的夹具）；
	//   + ClassDominated ⇒ 污染检查整段失效（decided>0 直接 return nil），
	//                    现场见表驱动的「不一致报告」探针。
	// 完整论证在本函数上方的注释里；动这一行之前先读那两处夹具。
	// nil map 索引返回零值，无需额外判空。
	return report.ClassificationCount[optimizer.ClassParetoOptimal]
}

// p5KnowledgeInvariantViolations 校验知识沉淀的三态不变量，返回全部违反项（空 = 不变量成立）。
//
// 不变量（不是排名断言，也不承诺本轮一定有结论）：
//
//	有统计定论   ⇒ 必须产出 K4      —— 沉淀链路必须通
//	无统计定论   ⇒ 必须不产出 K4    —— 知识库不许被污染
//	无定论零知识 ⇒ 必须能归因       —— 不许「什么都不说」
//
// 「能归因」的三种合法解释（都是**产品正确行为**，不是缺陷）：
//
//	① 有候选未决（PROMISING）：样本不足或差异不显著，等更多实验；
//	② 有候选资格被剥夺：数据不可用于评价 ⇒ 按设计不入知识库（engine.go:909-911）；
//	③ 候选全被证伪 / 不可行 / 退化：零 K4 时 store.Count() 正是这批 K1 负向知识，
//	   即「本轮有结论，只是结论都是负向的」。
//
// 三者皆无且知识库为空 ⇒ 既没产出任何结论，也没有统计层面的原因 ⇒ 归因不明（真缺陷）。
func p5KnowledgeInvariantViolations(report *optimizer.Report, store *knowledge.Store) []p5Violation {
	if report == nil || store == nil {
		return []p5Violation{{
			Code:   p5WiringBroken,
			Detail: "报告或知识库为 nil，无法校验知识沉淀不变量（测试接线缺陷）",
		}}
	}

	k4 := store.Query(knowledge.Filter{Type: knowledge.TypeValidatedPattern})
	decided := p5DecidedCount(report)

	if decided > 0 {
		if len(k4) == 0 {
			return []p5Violation{{
				Code: p5MissingValidatedPattern,
				Detail: fmt.Sprintf(
					"有 %d 个候选进入 Pareto 前沿，却没有产出任何已验证模式（K4）——沉淀链路断了",
					decided),
			}}
		}
		return nil
	}

	// 以下为「本轮无候选进入前沿」：这一刻零 K4 是**正确结果**，不是缺陷。
	violations := make([]p5Violation, 0, 2)
	if len(k4) != 0 {
		violations = append(violations, p5Violation{
			Code: p5PollutedValidatedPattern,
			Detail: fmt.Sprintf(
				"本轮无候选进入前沿，却产出了 %d 条已验证模式（K4）——知识库被污染", len(k4)),
		})
	}

	// 零 K4 必须能归因。零 K4 时 store.Count() 就是 K1 负向知识的条数（见③）。
	promising := report.ClassificationCount[optimizer.ClassPromising]
	if promising == 0 && report.QualificationsDisqualified == 0 && store.Count() == 0 {
		violations = append(violations, p5Violation{
			Code:   p5UnexplainedZeroKnowledge,
			Detail: "既无前沿成员、也无 PROMISING、也无资格剥夺，却没有任何知识——归因不明",
		})
	}
	return violations
}
