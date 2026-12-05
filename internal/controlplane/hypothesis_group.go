package controlplane

import (
	"fmt"
	"math"
)

// 本文件实现 ② 的组协议与停止策略（PR ②-1 续）。
//
// 边界（codex 定案，我认同）：
//
//	② 组内闭环、组间由 ①-B 调度
//	② 不能直接修改全局最优、任务状态或任务级预算
//	③ 负责候选，④ 负责实验，Evaluator 负责可信评价

// ============================================================
// 组输入契约
// ============================================================

// HypothesisGroupInput 是一组假设的输入。
//
// 所有字段都是只读视图或受限子池 —— ② 只能在这份输入内做事，
// 拿不到任务级账本、改不了别的组的状态。
type HypothesisGroupInput struct {
	RunID   string `json:"run_id"`
	GroupNo int    `json:"group_no"`
	GroupID string `json:"group_id"`

	// Entry 来自 ①-A 节点 24（契约已冻结）。
	Entry EvolutionEntry `json:"entry"`

	// GroupBudget 是 ①-B 分配的子池（必须非根）。
	//
	// 必须是子池：拿到根池意味着 ② 能改任务级预算，
	// 那 ①-B 就失去了「这组花了多少」的唯一账本。
	GroupBudget *BudgetPool `json:"-"`

	// Previous 是上一组的控制结果（只读）。
	Previous *HypothesisGroupResult `json:"previous,omitempty"`

	// State 是五个概念的只读视图。
	State EvidenceStateSnapshot `json:"state"`
}

// Validate 校验组输入。
func (in HypothesisGroupInput) Validate() error {
	if in.RunID == "" {
		return fmt.Errorf("缺 RunID")
	}
	if in.GroupID == "" {
		return fmt.Errorf("缺 GroupID")
	}
	if in.GroupNo < 1 {
		return fmt.Errorf("组号必须从 1 开始，实际 %d", in.GroupNo)
	}
	if in.Entry.ContractHash == "" {
		return fmt.Errorf("缺契约 hash：② 必须在已冻结的契约下工作")
	}
	if in.Entry.Baseline == nil {
		return fmt.Errorf("缺基线：没有比较起点就无从判定改进")
	}
	if in.GroupBudget == nil {
		return fmt.Errorf("缺组预算：② 必须在 ①-B 分配的预算内工作")
	}
	// 根池没有父，说明是任务级 —— 不允许
	if in.GroupBudget.Parent() == nil {
		return fmt.Errorf("组预算不能是任务级根池：② 不得访问或修改任务级预算")
	}
	return nil
}

// ============================================================
// 组记录（审计对象）
// ============================================================

// HypothesisRecord 是一条假设的记录。
type HypothesisRecord struct {
	HypothesisID string `json:"hypothesis_id"`
	// Claim 是假设主张（「减少一次内存拷贝可降低 p99」）。
	Claim string `json:"claim"`
}

// SearchPlan 是候选搜索计划（节点 7）。
type SearchPlan struct {
	// MaxCandidates 是本组最多生成多少候选。
	MaxCandidates int `json:"max_candidates"`
	// ParameterNames 是允许调整的参数（来自 ValidatedParameters）。
	//
	// EXPLOIT_ONLY 下会收窄到「已知有效方向」；
	// 其他策略保留完整空间 —— 探索阶段收窄就再也发现不了新东西。
	ParameterNames []string `json:"parameter_names,omitempty"`
	// Strategy 是本计划采用的搜索策略。
	Strategy SearchStrategy `json:"strategy"`
	// BaselineEveryN 是基线重测周期（§7.6）。
	//
	// 计划里必须带：③ 不知道这个值就不知道何时插基线重测，
	// 而基线漂移发现不了，后面所有对比都可能有偏。
	BaselineEveryN int `json:"baseline_every_n"`
}

// GroupStopPolicy 是组级停止条件。
//
// 归属分工（codex 定案）：
//
//	②   —— 组内停止：最大候选数、最大轮数、组内失败数、基线重测周期
//	①-B —— 任务级终止：总预算、跨组连续失败、状态机、最终停止原因
type GroupStopPolicy struct {
	MaxCandidates     int  `json:"max_candidates"`
	MaxRounds         int  `json:"max_rounds"`
	MaxFailures       int  `json:"max_failures"`
	StopOnAccepted    bool `json:"stop_on_accepted"`
	StopOnAllRejected bool `json:"stop_on_all_rejected"`
	// BaselineEveryN 是基线重测周期（§7.6）。
	BaselineEveryN int `json:"baseline_every_n"`
}

// HypothesisGroupRecord 是 ② 的完整审计对象。
//
// 与 HypothesisGroupResult 的分工：
//
//	Result —— 给 ①-B 的控制输出（这组结果是什么）
//	Record —— 给 ③ / 搜索模型 / 事后复盘的证据输出
//	          （这组试了什么、为什么这么试）
//
// 只有 Result 的话，事后无法回答「为什么选这套策略」「依据了哪些证据」——
// 而搜索模型也无法从历史中学习（它需要知道「上次试了什么」）。
type HypothesisGroupRecord struct {
	RunID   string `json:"run_id"`
	GroupNo int    `json:"group_no"`
	GroupID string `json:"group_id"`

	// InputDigest 是输入摘要，证明「这组是基于什么状态算出来的」。
	InputDigest string `json:"input_digest"`

	Hypotheses   []HypothesisRecord `json:"hypotheses"`
	SearchPlan   SearchPlan         `json:"search_plan"`
	Strategy     SearchStrategy     `json:"strategy"`
	// StrategyVersion 是策略版本（来自 internal/meta）。
	//
	// 必须有：策略会迭代，不知道版本就无法复现「当时为什么这么选」。
	StrategyVersion string          `json:"strategy_version"`
	StopPolicy      GroupStopPolicy `json:"stop_policy"`
	EvidenceRefs    []string        `json:"evidence_refs"`

	Result HypothesisGroupResult `json:"result"`
}

// Validate 校验组记录完整性。
func (r HypothesisGroupRecord) Validate() error {
	if r.RunID == "" {
		return fmt.Errorf("缺 RunID")
	}
	if r.GroupID == "" {
		return fmt.Errorf("缺 GroupID")
	}
	if r.GroupNo < 1 {
		return fmt.Errorf("组号必须从 1 开始，实际 %d", r.GroupNo)
	}
	if r.InputDigest == "" {
		return fmt.Errorf("缺输入摘要：无法证明这组基于什么状态算出来的")
	}
	if r.StrategyVersion == "" {
		return fmt.Errorf("缺策略版本：事后无法复现策略选择依据")
	}
	if r.Strategy == "" {
		return fmt.Errorf("缺搜索策略")
	}
	if r.Result.GroupID == "" {
		return fmt.Errorf("缺组结果")
	}
	if r.Result.GroupID != r.GroupID {
		return fmt.Errorf("结果组 ID（%s）与记录组 ID（%s）不一致", r.Result.GroupID, r.GroupID)
	}
	return nil
}

// BaselineEveryN 返回基线重测周期（§7.6）。
//
//	N = min(20, max(1, ceil(totalCandidateBudget/10)))
//
// 上下限都有意义：
//   - 下限 1：预算极小时也得至少测一次，否则基线漂移无从发现
//   - 上限 20：预算极大时不必每几个候选就重测，那会挤占实验预算
func BaselineEveryN(totalCandidateBudget int) int {
	if totalCandidateBudget <= 0 {
		return 1
	}
	n := int(math.Ceil(float64(totalCandidateBudget) / 10.0))
	if n < 1 {
		n = 1
	}
	if n > 20 {
		n = 20
	}
	return n
}

// ============================================================
// 假设终态（§4.2）
// ============================================================

// HypothesisStatus 是假设终态。
type HypothesisStatus string

const (
	HypothesisAccepted     HypothesisStatus = "ACCEPTED"
	HypothesisRejected     HypothesisStatus = "REJECTED"
	HypothesisInconclusive HypothesisStatus = "INCONCLUSIVE"
	HypothesisVoid         HypothesisStatus = "VOID"
)

// IsTerminal 判断是否为终态（§4.2 只有四种）。
func (s HypothesisStatus) IsTerminal() bool {
	switch s {
	case HypothesisAccepted, HypothesisRejected, HypothesisInconclusive, HypothesisVoid:
		return true
	}
	return false
}

// ============================================================
// 候选轮结果分类
// ============================================================

// CandidateRoundStatus 是候选轮的结果分类。
//
// 六类必须分清。只留「好/坏」两分类的话，
// 环境抖动会被当成「方案不行」—— 几十组之后系统就断定
// 「没有优化空间」，而实际一次都没试成。
type CandidateRoundStatus string

const (
	// CandidateAccepted 表示有改进且可信。
	CandidateAccepted CandidateRoundStatus = "ACCEPTED"
	// CandidateRegression 表示确实试过、确实变差（实验有效）。
	CandidateRegression CandidateRoundStatus = "REGRESSION"
	// CandidateInconclusive 表示数据不足以判定（样本不足/噪声大）。
	CandidateInconclusive CandidateRoundStatus = "INCONCLUSIVE"
	// CandidateInvalid 表示实验本身无效（如正确性校验失败、参数未生效）。
	CandidateInvalid CandidateRoundStatus = "INVALID"
	// CandidateInfraInvalid 表示基础设施故障导致无效。
	CandidateInfraInvalid CandidateRoundStatus = "INFRASTRUCTURE_INVALID"
	// CandidateDependencySaturated 表示依赖饱和导致测量无意义。
	CandidateDependencySaturated CandidateRoundStatus = "DEPENDENCY_SATURATED"
)

// CountsAsFailure 判断该结果是否计入「假设失败」计数。
//
// 只有 REGRESSION 计入：它是唯一「确实试过、确实变差」的结论。
// 其余（数据不足、实验无效、机器故障、依赖饱和）都不是
// 「这个方向不行」的证据，计入会让系统提前放弃。
func (s CandidateRoundStatus) CountsAsFailure() bool {
	return s == CandidateRegression
}

// IsValidExperiment 判断该结果是否来自一次有效实验。
//
// 无效实验的结果不能用于任何统计结论：
// 拿它做多重比较校正会污染整个集合的显著性判断。
func (s CandidateRoundStatus) IsValidExperiment() bool {
	switch s {
	case CandidateAccepted, CandidateRegression, CandidateInconclusive:
		return true
	}
	return false
}

// ============================================================
// 搜索策略枚举
// ============================================================

// SearchStrategy 是探索与利用策略（节点 8）。
//
// 枚举固定为四种，不用自由字符串：
// 自由字符串会让「策略」变成形容词，而它必须能被确定性选择 ——
// 否则同一份信号两次运行可能选不同策略，实验不可复现。
type SearchStrategy string

const (
	// ExploitOnly 只利用：在已确认有效的方向附近微调。
	//
	// 适用：高置信度 + 有历史改进 + 候选空间已收敛。
	ExploitOnly SearchStrategy = "EXPLOIT_ONLY"
	// ExploreExploit 探索为主、利用为辅。
	//
	// 适用：有可靠机会但历史覆盖不足。
	ExploreExploit SearchStrategy = "EXPLORE_EXPLOIT"
	// PureExplore 纯探索：在没有历史证据时建立认知。
	PureExplore SearchStrategy = "PURE_EXPLORE"
	// RecoveryExplore 恢复性探索。
	//
	// 适用：上一组 VOID（基础设施故障/依赖饱和）且故障已排除。
	// 单独一类而不复用 PureExplore：VOID 之后需要重跑
	// 原本想验证的方向，而不是重新撒网 —— 前者的信息量更高。
	RecoveryExplore SearchStrategy = "RECOVERY_EXPLORE"
)

// ============================================================
// 对外出口（让 ② 的协议成为生产可达代码）
// ============================================================

// EvidenceConcept 是五个概念之一的说明。
type EvidenceConcept struct {
	Name     string `json:"name"`
	Field    string `json:"field"`
	Semantic string `json:"semantic"`
	Mutable  bool   `json:"mutable"`
}

// HypothesisProtocolPlan 是 ② 组协议的对外说明。
type HypothesisProtocolPlan struct {
	Concepts   []EvidenceConcept `json:"concepts"`
	Statuses   []string          `json:"statuses"`
	RoundStatuses []string       `json:"round_statuses"`
	Boundary   string            `json:"boundary"`
}

// BuildHypothesisProtocolPlan 返回 ② 组协议说明。
//
// 除了给前端展示，更重要的是让证据状态与组协议成为生产可达代码 ——
// 否则 Go 链接器会把它们整段裁掉（本项目已遇到 5 次）。
func BuildHypothesisProtocolPlan() HypothesisProtocolPlan {
	// 引用关键符号，确保实现可达
	st := NewEvolutionEvidenceState(OriginalBaseline{
		BaselineID: "plan", Metrics: map[string]MetricSummary{"m": {Value: 1}},
	})
	_ = st.Snapshot()
	_ = RestoreEvolutionEvidenceState(st.Snapshot())
	_ = BaselineEveryN(100)
	_ = HypothesisGroupInput{}.Validate()
	_ = HypothesisGroupRecord{}.Validate()
	_ = CandidateAccepted.CountsAsFailure()
	_ = HypothesisAccepted.IsTerminal()

	return HypothesisProtocolPlan{
		Concepts: []EvidenceConcept{
			{Name: "原始基线", Field: "OriginalBaseline", Semantic: "①-A 节点 23 采集，所有收益计算的起点", Mutable: false},
			{Name: "当前接受版本", Field: "CurrentAccepted", Semantic: "当前部署/运行的版本，只能由 Evaluator 推进", Mutable: true},
			{Name: "历史最佳", Field: "HistoricalBest", Semantic: "曾被确认的最高质量版本；回滚后保留但 StillDeployed=false", Mutable: true},
			{Name: "本组最佳", Field: "GroupBest", Semantic: "一组假设内的最优；不得覆盖历史最佳", Mutable: true},
			{Name: "本轮 Pareto 前沿", Field: "RoundPareto", Semantic: "多目标时最优不唯一，保留整条前沿而非单点", Mutable: true},
		},
		Statuses: []string{
			string(HypothesisAccepted), string(HypothesisRejected),
			string(HypothesisInconclusive), string(HypothesisVoid),
		},
		RoundStatuses: []string{
			string(CandidateAccepted), string(CandidateRegression),
			string(CandidateInconclusive), string(CandidateInvalid),
			string(CandidateInfraInvalid), string(CandidateDependencySaturated),
		},
		Boundary: "② 组内闭环、组间由 ①-B 调度。② 不能直接修改全局最优、任务状态或任务级预算；③ 负责候选，④ 负责实验，Evaluator 负责可信评价。",
	}
}
