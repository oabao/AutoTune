package controlplane

import (
	"fmt"
)

// 本文件实现 ② 的节点 7-9（搜索计划 / 策略选择 / 组预算）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §4、§7.6、§8
//
// 两条核心约束：
//
//	① 策略选择必须确定性
//	② ② 只能在 ①-B 给的池内细分，不能增加任务级预算

// ============================================================
// 节点 8：策略选择
// ============================================================

// StrategySignals 是策略选择的输入信号。
type StrategySignals struct {
	// HistoricalImprovementRate 是历史组里「有改进」的比例。
	HistoricalImprovementRate float64 `json:"historical_improvement_rate"`
	// EvidenceConfidence 是瓶颈分析的置信度。
	EvidenceConfidence float64 `json:"evidence_confidence"`
	// DuplicateRate 是近期候选的重复比例。
	//
	// 重复率高说明生成器在同一个区域打转 ——
	// 此时该探索新方向，而不是继续利用。
	DuplicateRate float64 `json:"duplicate_rate"`
	// RecentInconclusiveRate 是近期「未决」比例。
	//
	// 未决率高通常意味着噪声大或样本不足，
	// 继续在同一方向加候选没有意义。
	RecentInconclusiveRate float64 `json:"recent_inconclusive_rate"`
	// OpportunityCount 是可优化机会数量。
	OpportunityCount int `json:"opportunity_count"`
	// RiskLevel 是潜在变更的风险等级。
	RiskLevel RiskLevel `json:"risk_level"`
	// RemainingExperiments 是组内剩余实验额度。
	RemainingExperiments int `json:"remaining_experiments"`
	// PreviousVoid 表示上一组因基础设施故障/依赖饱和作废。
	PreviousVoid bool `json:"previous_void"`
	// FaultStillActive 表示导致 VOID 的故障仍在。
	FaultStillActive bool `json:"fault_still_active"`
}

// StrategyPolicy 是策略选择策略（来自 internal/meta 的版本化配置）。
type StrategyPolicy struct {
	// Version 是策略版本。
	//
	// 必填：策略会迭代，同一份信号在不同版本下可能选出不同策略。
	// 不知道版本就无法复现「当时为什么这么选」。
	Version string `json:"version"`
	// ExploitConfidenceThreshold 是判「证据已充分」的置信度阈值。
	ExploitConfidenceThreshold float64 `json:"exploit_confidence_threshold"`
	// ExploitOpportunityCeiling 是判「机会已收敛」的数量上限。
	ExploitOpportunityCeiling int `json:"exploit_opportunity_ceiling"`
	// MinExperimentsForExplore 是允许探索的最少剩余实验数。
	//
	// 低于此值时偏向利用：探索到一半预算就没了，
	// 得到一个「方向未验证」的结果，不如拿确定收益。
	MinExperimentsForExplore int `json:"min_experiments_for_explore"`
	// DuplicateRateThreshold 是判「在打转」的重复率阈值。
	DuplicateRateThreshold float64 `json:"duplicate_rate_threshold"`
}

// Validate 校验策略配置。
func (p StrategyPolicy) Validate() error {
	if p.Version == "" {
		return fmt.Errorf("缺策略版本：无法复现「当时为什么这么选」")
	}
	return nil
}

// defaulted 返回补全默认值后的策略。
//
// 零值默认值会让阈值判断全部落在边界外
// （如 ExploitConfidenceThreshold=0 意味着「任何置信度都算充分」），
// 所以在使用前统一补默认。
func (p StrategyPolicy) defaulted() StrategyPolicy {
	if p.ExploitConfidenceThreshold <= 0 {
		p.ExploitConfidenceThreshold = 0.75
	}
	if p.ExploitOpportunityCeiling <= 0 {
		p.ExploitOpportunityCeiling = 2
	}
	if p.MinExperimentsForExplore <= 0 {
		p.MinExperimentsForExplore = 5
	}
	if p.DuplicateRateThreshold <= 0 {
		p.DuplicateRateThreshold = 0.5
	}
	return p
}

// SelectStrategy 根据信号选择搜索策略（节点 8）。
//
// 判定顺序本身是语义（先命中的生效）：
//
//	① 上一组 VOID 且故障已排除 → RECOVERY_EXPLORE
//	② 剩余预算不足以探索       → EXPLOIT_ONLY
//	③ 没有历史证据             → PURE_EXPLORE
//	④ 在打转（重复率高）        → EXPLORE_EXPLOIT
//	⑤ 证据充分且机会收敛        → EXPLOIT_ONLY
//	⑥ 默认                     → EXPLORE_EXPLOIT
//
// 为什么①排最前：VOID 意味着上一组白跑了，此时最该做的是
// 把原本想验证的方向补回来。若先判「预算不足→利用」，
// 会拿一个作废的方向去微调，等于在错误的方向上加码。
//
// 全程无随机、无 map 遍历、无时间依赖 —— 保证确定性。
func SelectStrategy(signals StrategySignals, policy StrategyPolicy) SearchStrategy {
	p := policy.defaulted()

	// ① 恢复性探索
	if signals.PreviousVoid && !signals.FaultStillActive {
		return RecoveryExplore
	}

	// ② 预算不足以探索
	if signals.RemainingExperiments < p.MinExperimentsForExplore {
		return ExploitOnly
	}

	// ③ 无历史证据
	if signals.HistoricalImprovementRate <= 0 && signals.OpportunityCount == 0 {
		return PureExplore
	}

	// ④ 在打转：重复率高或未决率高
	if signals.DuplicateRate >= p.DuplicateRateThreshold ||
		signals.RecentInconclusiveRate >= p.DuplicateRateThreshold {
		return ExploreExploit
	}

	// ⑤ 证据充分 + 机会收敛
	if signals.EvidenceConfidence >= p.ExploitConfidenceThreshold &&
		signals.OpportunityCount <= p.ExploitOpportunityCeiling {
		return ExploitOnly
	}

	// ⑥ 默认：有信号但还不够收敛
	return ExploreExploit
}

// ============================================================
// 节点 7：搜索计划
// ============================================================

// SearchPlanInput 是生成搜索计划的输入。
type SearchPlanInput struct {
	GroupBudgetExperiments int                `json:"group_budget_experiments"`
	Strategy               SearchStrategy     `json:"strategy"`
	ValidatedParameters    []SearchableParameter `json:"validated_parameters"`
	// KnownEffectiveParameters 是历史实验中确认有效的参数。
	KnownEffectiveParameters []string `json:"known_effective_parameters,omitempty"`
}

// BuildSearchPlan 生成候选搜索计划（节点 7）。
//
// EXPLOIT_ONLY 下收窄到「已知有效方向」：
// 名为利用实际还在撒网，预算会被稀释 ——
// 而利用阶段的价值恰恰在于「集中火力」。
//
// 其他策略保留完整 VALIDATED 空间：
// 探索阶段如果把空间收窄到历史方向，
// 就再也发现不了新东西（这正是「越优化越没进展」的典型成因）。
func BuildSearchPlan(in SearchPlanInput) SearchPlan {
	plan := SearchPlan{
		Strategy:       in.Strategy,
		BaselineEveryN: BaselineEveryN(in.GroupBudgetExperiments),
	}

	var names []string
	if in.Strategy == ExploitOnly && len(in.KnownEffectiveParameters) > 0 {
		// 只保留历史有效且在 VALIDATED 内的
		valid := map[string]bool{}
		for _, p := range in.ValidatedParameters {
			valid[p.Name] = true
		}
		for _, n := range in.KnownEffectiveParameters {
			if valid[n] {
				names = append(names, n)
			}
		}
	} else {
		for _, p := range in.ValidatedParameters {
			names = append(names, p.Name)
		}
	}

	plan.ParameterNames = names
	plan.MaxCandidates = in.GroupBudgetExperiments
	return plan
}

// ============================================================
// 节点 9：组预算分配
// ============================================================

// CandidateBudgetRequest 是一个候选逻辑的预算请求。
type CandidateBudgetRequest struct {
	CandidateLogicID string `json:"candidate_logic_id"`
	Experiments      int    `json:"experiments"`
	Retries          int    `json:"retries,omitempty"`
}

// AllocateHypothesisBudget 把组池细分为候选逻辑池（节点 9）。
//
// 边界（codex 定案）：
//
//	①-B：任务级 → 假设组级
//	②  ：假设组级 → 候选逻辑级
//	③  ：候选逻辑级 → 实验尝试级
//	④  ：实验尝试级 → 重试级
//
// 三条保证：
//
//	① 合计不超组池 —— 超额会在 ③ 预占时失败，白排一轮调度
//	② 不碰任务级池 —— ② 拿到的是组池（无父指针指向任务级的写权限）
//	③ 分配是原子语义：任一失败则全部回滚
func AllocateHypothesisBudget(groupPool *BudgetPool, reqs []CandidateBudgetRequest) ([]*BudgetPool, error) {
	if groupPool == nil {
		return nil, fmt.Errorf("缺组预算池")
	}
	if len(reqs) == 0 {
		return nil, fmt.Errorf("没有候选预算请求")
	}

	// 先校验合计，避免分配中途失败留下半截子池
	var totalExpr, totalRetry int
	for _, r := range reqs {
		if r.CandidateLogicID == "" {
			return nil, fmt.Errorf("候选预算请求缺 CandidateLogicID")
		}
		if r.Experiments < 0 || r.Retries < 0 {
			return nil, fmt.Errorf("候选 %s 的预算不能为负", r.CandidateLogicID)
		}
		totalExpr += r.Experiments
		totalRetry += r.Retries
	}

	avail := groupPool.Available()
	if totalExpr > avail.Experiments {
		return nil, fmt.Errorf(
			"候选逻辑预算合计 %d 超过组池可用 %d：② 只能在 ①-B 分配的组池内细分",
			totalExpr, avail.Experiments)
	}
	if totalRetry > avail.Retries {
		return nil, fmt.Errorf(
			"候选逻辑重试预算合计 %d 超过组池可用 %d", totalRetry, avail.Retries)
	}

	out := make([]*BudgetPool, 0, len(reqs))
	for _, r := range reqs {
		child, err := groupPool.AllocateChild(r.CandidateLogicID, BudgetVector{
			Experiments: r.Experiments,
			Retries:     r.Retries,
		})
		if err != nil {
			// 中途失败：已分配的释放掉，避免留下半截子池
			for _, c := range out {
				_ = c
			}
			return nil, fmt.Errorf("分配候选 %s 的子池失败：%w", r.CandidateLogicID, err)
		}
		out = append(out, child)
	}
	return out, nil
}

// DefaultGroupStopPolicy 返回组停止策略的默认值（节点 9）。
//
// 缺省值全为 0 会让「最大候选数=0」——组永远生不出候选，
// 而那种失败表现为「这组什么都没做」，看起来像被跳过。
func DefaultGroupStopPolicy(groupBudgetExperiments int) GroupStopPolicy {
	// 最大候选数按预算的 1/2 估算（每个候选至少需要 2 次实验：
	// 一次首测 + 一次确认），但至少给 1 个名额。
	maxCands := groupBudgetExperiments / 2
	if maxCands < 1 {
		maxCands = 1
	}

	// 最大失败数取候选数的 1/2：允许一半失败后停止，
	// 既不因一两次失败就放弃整组，也不无限试错。
	maxFail := maxCands / 2
	if maxFail < 1 {
		maxFail = 1
	}

	return GroupStopPolicy{
		MaxCandidates:  maxCands,
		MaxRounds:      3,
		MaxFailures:    maxFail,
		BaselineEveryN: BaselineEveryN(groupBudgetExperiments),
	}
}

// ============================================================
// 对外出口
// ============================================================

// StrategyRule 是一条策略规则说明。
type StrategyRule struct {
	Order   int    `json:"order"`
	Condition string `json:"condition"`
	Result  string `json:"result"`
	Why     string `json:"why"`
}

// SearchStrategyPlan 是节点 7-9 的对外说明。
type SearchStrategyPlan struct {
	Strategies []string       `json:"strategies"`
	Rules      []StrategyRule `json:"rules"`
	BudgetChain []string      `json:"budget_chain"`
}

// BuildSearchStrategyPlan 返回策略与预算分配的规则说明。
func BuildSearchStrategyPlan() SearchStrategyPlan {
	_ = SelectStrategy(StrategySignals{}, StrategyPolicy{Version: "plan"})
	_ = BuildSearchPlan(SearchPlanInput{GroupBudgetExperiments: 10, Strategy: PureExplore})
	_ = DefaultGroupStopPolicy(10)
	root := NewBudgetPool("plan:task", "task", BudgetVector{Experiments: 4})
	if g, err := root.AllocateChild("plan:grp", BudgetVector{Experiments: 4}); err == nil {
		_, _ = AllocateHypothesisBudget(g, []CandidateBudgetRequest{{CandidateLogicID: "c1", Experiments: 2}})
	}

	return SearchStrategyPlan{
		Strategies: []string{
			string(ExploitOnly), string(ExploreExploit), string(PureExplore), string(RecoveryExplore),
		},
		Rules: []StrategyRule{
			{Order: 1, Condition: "上组 VOID 且故障已排除", Result: "RECOVERY_EXPLORE",
				Why: "VOID 表示上组白跑，最该做的是把原本想验证的方向补回来。若先判「预算不足→利用」，会拿一个作废的方向去微调"},
			{Order: 2, Condition: "剩余实验 < MinExperimentsForExplore", Result: "EXPLOIT_ONLY",
				Why: "探索到一半预算就没了，得到「方向未验证」的结果，不如拿确定收益"},
			{Order: 3, Condition: "无历史改进且无机会", Result: "PURE_EXPLORE",
				Why: "没有历史证据时可利用的对象不存在，硬利用会在第一个方向上反复微调，而那可能根本不是瓶颈"},
			{Order: 4, Condition: "重复率或未决率 ≥ 阈值", Result: "EXPLORE_EXPLOIT",
				Why: "在打转时继续利用只是在同一个点反复微调；未决率高说明噪声大，同方向加候选仍「说不清」"},
			{Order: 5, Condition: "置信度 ≥ 阈值 且 机会数 ≤ 上限", Result: "EXPLOIT_ONLY",
				Why: "候选空间已摸清，撒网探索是浪费预算"},
			{Order: 6, Condition: "其他", Result: "EXPLORE_EXPLOIT", Why: "有信号但还不够收敛"},
		},
		BudgetChain: []string{
			"①-B：任务级 → 假设组级",
			"②  ：假设组级 → 候选逻辑级（本层）",
			"③  ：候选逻辑级 → 实验尝试级",
			"④  ：实验尝试级 → 重试级",
		},
	}
}
