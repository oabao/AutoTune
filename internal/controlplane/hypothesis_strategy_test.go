package controlplane

import (
	"testing"
)

// ============================================================
// PR ②-4：搜索计划、策略与组预算（节点 7-9）
//
// 节点 7：生成候选搜索计划
// 节点 8：选择探索与利用策略
// 节点 9：设置组级预算、停止条件和失败计数
//
// 两个核心约束：
//
//	① 策略选择必须确定性 —— 同一份信号两次运行必须选同一策略
//	② ② 只能在 ①-B 给的池内细分，不能增加任务级预算
// ============================================================

// TestSelectStrategy_Deterministic 验证策略选择是确定性的。
//
// 同一份信号输入，两次调用必须返回同一策略。
//
// 不确定性来源通常是「带随机」或「遍历 map」：
// 前者让实验不可复现，后者在 Go 里每次运行顺序都不同。
// 而「不可复现的策略选择」意味着同一组实验换个时间跑
// 结论可能不同 —— 那所有对比都失去意义。
func TestSelectStrategy_Deterministic(t *testing.T) {
	signals := StrategySignals{
		HistoricalImprovementRate: 0.4,
		EvidenceConfidence:        0.85,
		DuplicateRate:             0.1,
		RecentInconclusiveRate:    0.05,
		OpportunityCount:          1,
		RiskLevel:                 RiskMedium,
		RemainingExperiments:      20,
	}

	first := SelectStrategy(signals, StrategyPolicy{Version: "v1"})
	for i := 0; i < 20; i++ {
		if got := SelectStrategy(signals, StrategyPolicy{Version: "v1"}); got != first {
			t.Fatalf("策略选择必须确定性：第 %d 次得到 %s，首次是 %s", i+2, got, first)
		}
	}
}

// TestSelectStrategy_HighConfidenceConvergedIsExploit 验证收敛时选纯利用。
//
// 高置信度 + 有历史改进 + 机会很少 → 候选空间已经摸清楚了。
// 此时撒网式探索是浪费预算，应在已知有效的方向附近微调。
func TestSelectStrategy_HighConfidenceConvergedIsExploit(t *testing.T) {
	got := SelectStrategy(StrategySignals{
		HistoricalImprovementRate: 0.5,
		EvidenceConfidence:        0.9,
		DuplicateRate:             0.05,
		OpportunityCount:          1,
		RemainingExperiments:      30,
	}, StrategyPolicy{Version: "v1"})

	if got != ExploitOnly {
		t.Errorf("高置信 + 有改进 + 机会少 应选 EXPLOIT_ONLY，实际 %s", got)
	}
}

// TestSelectStrategy_NoHistoryIsPureExplore 验证无历史时选纯探索。
//
// 没有任何历史证据时，「利用」没有可依据的对象 ——
// 硬选 EXPLOIT_ONLY 会让系统在第一个方向上反复微调，
// 而那个方向可能根本不是瓶颈。
func TestSelectStrategy_NoHistoryIsPureExplore(t *testing.T) {
	got := SelectStrategy(StrategySignals{
		HistoricalImprovementRate: 0,
		EvidenceConfidence:        0.3,
		OpportunityCount:          0,
		RemainingExperiments:      30,
	}, StrategyPolicy{Version: "v1"})

	if got != PureExplore {
		t.Errorf("无历史时应选 PURE_EXPLORE，实际 %s", got)
	}
}

// TestSelectStrategy_PreviousVoidIsRecovery 验证上组 VOID 后选恢复性探索。
//
// VOID 表示上一组因基础设施故障或依赖饱和作废。
// 此时应重跑原本想验证的方向，而不是重新撒网 ——
// 前者信息量更高（瓶颈已分析过），后者等于从头再来。
func TestSelectStrategy_PreviousVoidIsRecovery(t *testing.T) {
	got := SelectStrategy(StrategySignals{
		PreviousVoid:              true,
		EvidenceConfidence:        0.7,
		OpportunityCount:          3,
		HistoricalImprovementRate: 0.2,
		RemainingExperiments:      20,
	}, StrategyPolicy{Version: "v1"})

	if got != RecoveryExplore {
		t.Errorf("上组 VOID 应选 RECOVERY_EXPLORE，实际 %s", got)
	}
}

// TestSelectStrategy_VoidNotRecoveredStaysPureExplore 验证故障未排除时不进恢复。
//
// 故障还在的情况下重跑只会再 VOID 一次，白烧预算。
func TestSelectStrategy_VoidNotRecoveredStaysPureExplore(t *testing.T) {
	got := SelectStrategy(StrategySignals{
		PreviousVoid:         true,
		FaultStillActive:     true, // 故障未排除
		OpportunityCount:     2,
		RemainingExperiments: 20,
	}, StrategyPolicy{Version: "v1"})

	if got == RecoveryExplore {
		t.Error("故障未排除时不应进入恢复性探索：重跑只会再 VOID 一次")
	}
}

// TestSelectStrategy_LowBudgetIsExploit 验证预算紧张时偏向利用。
//
// 余量很少时做纯探索，大概率探索到一半预算就没了 ——
// 得到一个「方向未验证」的结果，不如在已知方向上拿到确定收益。
func TestSelectStrategy_LowBudgetIsExploit(t *testing.T) {
	got := SelectStrategy(StrategySignals{
		HistoricalImprovementRate: 0.3,
		EvidenceConfidence:        0.6,
		OpportunityCount:          5,
		RemainingExperiments:      2, // 只剩 2 次
	}, StrategyPolicy{Version: "v1", MinExperimentsForExplore: 5})

	if got != ExploitOnly {
		t.Errorf("预算不足探索下限时应选 EXPLOIT_ONLY，实际 %s", got)
	}
}

// TestBuildSearchPlan_BaselineEveryN 验证搜索计划包含基线重测周期。
//
// §7.6 要求每 N 个候选重测一次基线。
// 计划里不带这个值，③ 就不知道什么时候插基线重测 ——
// 而基线漂移发现不了，后面所有对比都可能有偏。
func TestBuildSearchPlan_BaselineEveryN(t *testing.T) {
	plan := BuildSearchPlan(SearchPlanInput{
		GroupBudgetExperiments: 50,
		Strategy:               ExploreExploit,
		ValidatedParameters: []SearchableParameter{
			{Name: "a", Type: "int"}, {Name: "b", Type: "int"},
		},
	})

	// ceil(50/10) = 5
	if plan.BaselineEveryN != 5 {
		t.Errorf("基线重测周期应为 5，实际 %d", plan.BaselineEveryN)
	}
	if plan.Strategy != ExploreExploit {
		t.Errorf("策略应写入计划，实际 %s", plan.Strategy)
	}
	if len(plan.ParameterNames) != 2 {
		t.Errorf("参数名应写入计划，实际 %v", plan.ParameterNames)
	}
}

// TestAllocateHypothesisBudget_CannotExceedGroupPool 验证子池合计不超组池。
//
// ② 只能在 ①-B 给的池内细分。超额分配的话，
// 候选逻辑池总额会超过组池 —— 实际执行时「预占失败」，
// 但那已经是 ③ 的事了，白排了一轮调度。
func TestAllocateHypothesisBudget_CannotExceedGroupPool(t *testing.T) {
	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 100})
	group, err := root.AllocateChild("grp_1", BudgetVector{Experiments: 20})
	if err != nil {
		t.Fatalf("分配组池失败：%v", err)
	}

	// 3 个候选逻辑各 10 = 30 > 20
	if _, err := AllocateHypothesisBudget(group, []CandidateBudgetRequest{
		{CandidateLogicID: "c1", Experiments: 10},
		{CandidateLogicID: "c2", Experiments: 10},
		{CandidateLogicID: "c3", Experiments: 10},
	}); err == nil {
		t.Fatal("子池合计超过组池应报错")
	}

	// 合计 20 正好等于组池 → 允许
	res, err := AllocateHypothesisBudget(group, []CandidateBudgetRequest{
		{CandidateLogicID: "c1", Experiments: 10},
		{CandidateLogicID: "c2", Experiments: 10},
	})
	if err != nil {
		t.Fatalf("合计不超组池时应允许：%v", err)
	}
	if len(res) != 2 {
		t.Errorf("应分配 2 个子池，实际 %d", len(res))
	}
}

// TestAllocateHypothesisBudget_CannotTouchTaskPool 验证 ② 不能改任务级账本。
//
// 这是「② 不得访问或修改任务级预算」的可执行证明：
// 分配前后任务级池的 Available 与 Usage 必须完全不变。
func TestAllocateHypothesisBudget_CannotTouchTaskPool(t *testing.T) {
	root := NewBudgetPool("task", "task", BudgetVector{Experiments: 100, Retries: 20})
	group, err := root.AllocateChild("grp_1", BudgetVector{Experiments: 20, Retries: 4})
	if err != nil {
		t.Fatalf("分配组池失败：%v", err)
	}

	beforeAvail := root.Available()
	beforeUsage := root.Usage()

	if _, err := AllocateHypothesisBudget(group, []CandidateBudgetRequest{
		{CandidateLogicID: "c1", Experiments: 10},
		{CandidateLogicID: "c2", Experiments: 10},
	}); err != nil {
		t.Fatalf("分配失败：%v", err)
	}

	if root.Available() != beforeAvail {
		t.Errorf("任务级可用量不应变化（前 %+v，后 %+v）", beforeAvail, root.Available())
	}
	if root.Usage() != beforeUsage {
		t.Errorf("任务级用量不应变化（前 %+v，后 %+v）", beforeUsage, root.Usage())
	}
}

// TestGroupStopPolicy_Defaults 验证停止策略有合理默认值。
//
// 缺省值全为 0 的话，「最大候选数=0」会让组永远生不出候选 ——
// 而那种失败表现为「这组什么都没做」，看起来像被跳过。
func TestGroupStopPolicy_Defaults(t *testing.T) {
	p := DefaultGroupStopPolicy(50)

	if p.MaxCandidates <= 0 {
		t.Errorf("最大候选数应有正值，实际 %d", p.MaxCandidates)
	}
	if p.MaxRounds <= 0 {
		t.Errorf("最大轮数应有正值，实际 %d", p.MaxRounds)
	}
	if p.BaselineEveryN != BaselineEveryN(50) {
		t.Errorf("基线周期应与 BaselineEveryN 一致（%d），实际 %d",
			BaselineEveryN(50), p.BaselineEveryN)
	}
	// 最大失败数不应超过最大候选数（否则失败保护永远触发不了）
	if p.MaxFailures > p.MaxCandidates {
		t.Errorf("最大失败数（%d）不应超过最大候选数（%d）", p.MaxFailures, p.MaxCandidates)
	}
}

// TestStrategyPolicy_VersionRequired 验证策略版本必填。
//
// 不知道版本就无法复现「当时为什么这么选」——
// 策略会迭代，同一份信号在不同版本下可能选出不同策略。
func TestStrategyPolicy_VersionRequired(t *testing.T) {
	if err := (StrategyPolicy{}).Validate(); err == nil {
		t.Error("缺策略版本应被拒绝")
	}
	if err := (StrategyPolicy{Version: "v1"}).Validate(); err != nil {
		t.Errorf("有版本不应报错：%v", err)
	}
}

// TestBuildSearchPlan_ExploitOnlyNarrowsSpace 验证 EXPLOIT_ONLY 收窄搜索空间。
//
// 纯利用策略下，搜索计划不应包含「未在历史中出现过的方向」。
// 否则名为利用，实际还在探索，预算被稀释。
func TestBuildSearchPlan_ExploitOnlyNarrowsSpace(t *testing.T) {
	plan := BuildSearchPlan(SearchPlanInput{
		GroupBudgetExperiments: 20,
		Strategy:               ExploitOnly,
		ValidatedParameters: []SearchableParameter{
			{Name: "a", Type: "int"}, {Name: "b", Type: "int"}, {Name: "c", Type: "int"},
		},
		KnownEffectiveParameters: []string{"a"},
	})

	if len(plan.ParameterNames) != 1 {
		t.Errorf("EXPLOIT_ONLY 下只应搜索已知有效方向（1 个），实际 %d 个：%v",
			len(plan.ParameterNames), plan.ParameterNames)
	}
	if len(plan.ParameterNames) > 0 && plan.ParameterNames[0] != "a" {
		t.Errorf("应只含参数 a，实际 %v", plan.ParameterNames)
	}
}

// TestBuildSearchPlan_ExploreKeepsFullSpace 验证探索策略保留完整搜索空间。
//
// 与上一条形成对照：如果实现里「ELOIT_ONLY 收窄」写成了「总是收窄」，
// 探索策略下也会只剩历史方向 —— 那就再也发现不了新东西。
func TestBuildSearchPlan_ExploreKeepsFullSpace(t *testing.T) {
	plan := BuildSearchPlan(SearchPlanInput{
		GroupBudgetExperiments: 20,
		Strategy:               PureExplore,
		ValidatedParameters: []SearchableParameter{
			{Name: "a", Type: "int"}, {Name: "b", Type: "int"}, {Name: "c", Type: "int"},
		},
		KnownEffectiveParameters: []string{"a"},
	})

	if len(plan.ParameterNames) != 3 {
		t.Errorf("PURE_EXPLORE 下应保留全部 3 个参数，实际 %d 个：%v",
			len(plan.ParameterNames), plan.ParameterNames)
	}
}

// TestSelectStrategy_HighDuplicateRateIsExplore 验证在打转时转向探索。
//
// 构造要点：这个用例必须让「打转」成为唯一能改变结果的因素。
//
//	若信号同时满足「证据充分 + 机会收敛」，删掉打转检查会落到
//	EXPLOIT_ONLY —— 但打转检查排在前面，所以只有它能决定结果。
//
// 业务含义：重复率高说明生成器在同一区域打转，
// 此时继续「利用」只是在同一个点上反复微调 ——
// 预算花完也不会有新发现。
func TestSelectStrategy_HighDuplicateRateIsExplore(t *testing.T) {
	got := SelectStrategy(StrategySignals{
		HistoricalImprovementRate: 0.4,
		EvidenceConfidence:        0.9, // 证据充分
		OpportunityCount:          1,   // 机会收敛
		DuplicateRate:             0.8, // 但在打转
		RemainingExperiments:      30,
	}, StrategyPolicy{Version: "v1"})

	if got == ExploitOnly {
		t.Error("重复率过高时报 EXPLOIT_ONLY：会在同一个点反复微调，预算花完也无新发现")
	}
	if got != ExploreExploit {
		t.Errorf("打转时应转向 EXPLORE_EXPLOIT，实际 %s", got)
	}

	// 对照：重复率正常时，同样的证据/机会条件应选 EXPLOIT_ONLY
	// （证明上一条的结果确实由打转检查决定，而不是别的原因）
	got2 := SelectStrategy(StrategySignals{
		HistoricalImprovementRate: 0.4,
		EvidenceConfidence:        0.9,
		OpportunityCount:          1,
		DuplicateRate:             0.1, // 正常
		RemainingExperiments:      30,
	}, StrategyPolicy{Version: "v1"})
	if got2 != ExploitOnly {
		t.Errorf("对照组应选 EXPLOIT_ONLY，实际 %s", got2)
	}
}

// TestSelectStrategy_HighInconclusiveRateIsExplore 验证未决率高时转向探索。
//
// 未决率高通常意味着噪声大或样本不足 ——
// 在同一方向加候选没有意义，结果还是「说不清」。
func TestSelectStrategy_HighInconclusiveRateIsExplore(t *testing.T) {
	got := SelectStrategy(StrategySignals{
		HistoricalImprovementRate: 0.4,
		EvidenceConfidence:        0.9,
		OpportunityCount:          1,
		RecentInconclusiveRate:    0.7, // 未决率高
		RemainingExperiments:      30,
	}, StrategyPolicy{Version: "v1"})

	if got == ExploitOnly {
		t.Error("未决率过高时报 EXPLOIT_ONLY：同一方向加候选结果仍是「说不清」")
	}
}
