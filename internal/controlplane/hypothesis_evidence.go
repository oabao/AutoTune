package controlplane

import (
	"errors"
	"fmt"
	"time"
)

// 本文件实现 ② 策略/假设层的证据状态与组协议（PR ②-1）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §4
//
// 核心问题：§4.1 要求「维护五个概念，不混用」——
//
//	原始基线 / 当前接受版本 / 历史最佳 / 本组最佳 / 本轮 Pareto 前沿
//
// 而 ①-B 只有一个 BestCandidateID 字段，把五个压成了一个。
// 后果直接违反 §4.1 的另一条：
//
//	「退步组不得覆盖当前最优，但必须保留为历史证据（不得删除）」
//
// 一个可覆盖的字符串字段做不到「保留但不覆盖」——
// 「历史最佳被回滚」这个事实无处存放，只能把记录删掉。
// 所以必须拆成五个独立结构。

// ============================================================
// 概念一：原始基线（不可变）
// ============================================================

// MetricSummary 是一个指标的摘要值。
type MetricSummary struct {
	Value float64 `json:"value"`
	// Count 是样本数。0 表示未采样（只给了点值）。
	Count int `json:"count,omitempty"`
}

// OriginalBaseline 是原始基线（①-A 节点 23 采集）。
//
// 不可变：它是所有收益计算的起点。
// 允许修改的话，「优化了多少」这个数字可以随时被调整 ——
// 那就不是度量，是宣称。
type OriginalBaseline struct {
	BaselineID      string                   `json:"baseline_id"`
	ContractHash    string                   `json:"contract_hash"`
	EnvironmentHash string                   `json:"environment_hash"`
	DatasetVersion  string                   `json:"dataset_version"`
	Metrics         map[string]MetricSummary `json:"metrics"`
	WorkPoint       WorkPoint                `json:"work_point"`
	// Immutable 是显式标记。
	//
	// 不靠「约定不改」：约定在代码里看不出来，新人接手时
	// 直接赋值一次就破了。显式标记 + 唯一修改入口才拦得住。
	Immutable   bool      `json:"immutable"`
	CollectedAt time.Time `json:"collected_at"`
}

// ErrBaselineImmutable 表示试图修改原始基线。
var ErrBaselineImmutable = errors.New("原始基线不可变：它是所有收益计算的起点")

// ============================================================
// 概念二：当前接受版本
// ============================================================

// EvaluationVerdict 是 Evaluator 对候选的判定。
type EvaluationVerdict string

const (
	// VerdictAccepted 表示候选被接受（可信、有改进）。
	VerdictAccepted EvaluationVerdict = "ACCEPTED"
	// VerdictRegression 表示候选有效但退化。
	VerdictRegression EvaluationVerdict = "REGRESSION"
	// VerdictInconclusive 表示结果不确定（数据不足/噪声大）。
	VerdictInconclusive EvaluationVerdict = "INCONCLUSIVE"
	// VerdictInvalid 表示实验本身无效（不能用于任何结论）。
	VerdictInvalid EvaluationVerdict = "INVALID"
)

// AcceptedVersion 是当前接受版本。
//
// 与「历史最佳」的区别：
//
//	当前接受版本 = 当前部署/运行的版本
//	历史最佳     = 曾经被 Evaluator 确认的最高质量版本
//
// 两者会不同：历史最佳因环境不兼容、回滚、部署失败或人工撤回
// 而不再运行时，当前接受版本会退回到别的版本，但历史最佳记录必须保留。
type AcceptedVersion struct {
	CandidateID   string            `json:"candidate_id"`
	CandidateHash string            `json:"candidate_hash"`
	EvaluatorID   string            `json:"evaluator_id"`
	Verdict       EvaluationVerdict `json:"verdict"`
	EvidenceHash  string            `json:"evidence_hash"`
	AcceptedAt    time.Time         `json:"accepted_at"`
}

// Validate 校验该版本是否「可信」。
//
// §4.1：当前最优只能由 Evaluator 根据可信结果更新。
// 四个字段缺任一都不可信：
//
//	CandidateID  —— 不知道是谁
//	EvaluatorID  —— 不知道谁判的
//	Verdict      —— 判定不是 ACCEPTED
//	EvidenceHash —— 无法回溯证据，事后无法复核
func (v AcceptedVersion) Validate() error {
	if v.CandidateID == "" {
		return fmt.Errorf("缺候选 ID：无法确认是哪个候选被接受")
	}
	if v.EvaluatorID == "" {
		return fmt.Errorf("缺 Evaluator ID：当前最优只能由 Evaluator 更新（§4.1）")
	}
	if v.Verdict != VerdictAccepted {
		return fmt.Errorf("判定必须是 ACCEPTED，实际 %s", v.Verdict)
	}
	if v.EvidenceHash == "" {
		return fmt.Errorf("缺证据 hash：事后无法复核这次接受是否成立")
	}
	return nil
}

// ============================================================
// 概念三：历史最佳
// ============================================================

// HistoricalBest 是历史最佳。
//
// 只被「更好的结果」替代，绝不被退步组覆盖，
// 也绝不被回滚删除（§4.1）。
type HistoricalBest struct {
	CandidateID   string             `json:"candidate_id"`
	CandidateHash string             `json:"candidate_hash"`
	Score         map[string]float64 `json:"score"`
	EvidenceRef   string             `json:"evidence_ref"`
	AcceptedAt    time.Time          `json:"accepted_at"`
	// StillDeployed 表示是否仍在部署。
	//
	// 回滚后变 false，但记录保留 ——
	// 「曾经有一个更好的版本，但因为环境不兼容回滚了」
	// 是后续实验中极有价值的信息。
	StillDeployed bool `json:"still_deployed"`
}

// ============================================================
// 概念四：本组最佳
// ============================================================

// GroupBest 是本组最佳（一组假设内的最优候选）。
//
// 单独存放而不覆盖 HistoricalBest：本组最佳是本组的局部最优，
// 可能比历史最佳差 —— 直接覆盖会让全局最优随本轮结果倒退。
type GroupBest struct {
	GroupID       string             `json:"group_id"`
	CandidateID   string             `json:"candidate_id"`
	EvaluationRef string             `json:"evaluation_ref"`
	Score         map[string]float64 `json:"score"`
}

// ============================================================
// 概念五：本轮 Pareto 前沿
// ============================================================

// RoundParetoFront 是一轮候选的 Pareto 前沿。
//
// 保留整条前沿而不只保留最优点：多目标时「最优」不唯一，
// 只留一个点等于提前替用户做了取舍判断。
type RoundParetoFront struct {
	RoundID        string   `json:"round_id"`
	CandidateIDs   []string `json:"candidate_ids"`
	EvaluationRefs []string `json:"evaluation_refs"`
	ComputedBy     string   `json:"computed_by"`
}

// ============================================================
// 证据状态容器
// ============================================================

// EvolutionEvidenceState 是五个概念的容器。
type EvolutionEvidenceState struct {
	OriginalBaseline OriginalBaseline             `json:"original_baseline"`
	CurrentAccepted  AcceptedVersion              `json:"current_accepted"`
	HistoricalBest   HistoricalBest               `json:"historical_best"`
	GroupBest        map[string]GroupBest         `json:"group_best"`
	RoundPareto      map[string]RoundParetoFront  `json:"round_pareto"`
}

// NewEvolutionEvidenceState 创建证据状态（基线自动标记不可变）。
func NewEvolutionEvidenceState(baseline OriginalBaseline) *EvolutionEvidenceState {
	if baseline.CollectedAt.IsZero() {
		baseline.CollectedAt = time.Now()
	}
	baseline.Immutable = true
	return &EvolutionEvidenceState{
		OriginalBaseline: baseline,
		GroupBest:        map[string]GroupBest{},
		RoundPareto:      map[string]RoundParetoFront{},
	}
}

// MutateOriginalBaseline 是修改原始基线的唯一入口（永远返回错误）。
//
// 提供一个「明确会失败」的入口，而不是干脆不提供：
// 不提供的话，调用方会直接赋值 st.OriginalBaseline.Metrics[...] = ...
// 那连报错都没有，静默改掉。
//
// 有这个函数，直接赋值的地方在 code review 时一眼能看出来
// （「为什么不用 MutateOriginalBaseline？」），而用了它的地方会立刻报错。
func (s *EvolutionEvidenceState) MutateOriginalBaseline(fn func(*OriginalBaseline)) error {
	_ = fn
	return ErrBaselineImmutable
}

// SetCurrentAccepted 设置当前接受版本，拒绝不可信来源。
func (s *EvolutionEvidenceState) SetCurrentAccepted(v AcceptedVersion) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("当前接受版本不可信：%w", err)
	}
	if v.AcceptedAt.IsZero() {
		v.AcceptedAt = time.Now()
	}
	s.CurrentAccepted = v
	return nil
}

// SetHistoricalBest 设置历史最佳。
//
// 刻意不校验「是否更好」：判断是否更好的依据是评分比较，
// 而评分方向（越大越好还是越小越好）由指标定义决定。
// 那层判断放在调用方（节点 12 的 Pareto 计算），
// 这里只负责「存放」。
func (s *EvolutionEvidenceState) SetHistoricalBest(b HistoricalBest) {
	if b.AcceptedAt.IsZero() {
		b.AcceptedAt = time.Now()
	}
	s.HistoricalBest = b
}

// SetGroupBest 设置某组的最佳。
func (s *EvolutionEvidenceState) SetGroupBest(groupID string, b GroupBest) {
	if s.GroupBest == nil {
		s.GroupBest = map[string]GroupBest{}
	}
	s.GroupBest[groupID] = b
}

// SetRoundPareto 设置某轮的 Pareto 前沿。
func (s *EvolutionEvidenceState) SetRoundPareto(roundID string, p RoundParetoFront) {
	if s.RoundPareto == nil {
		s.RoundPareto = map[string]RoundParetoFront{}
	}
	s.RoundPareto[roundID] = p
}

// EvidenceStateSnapshot 是证据状态的持久化快照。
type EvidenceStateSnapshot struct {
	OriginalBaseline OriginalBaseline            `json:"original_baseline"`
	CurrentAccepted  AcceptedVersion             `json:"current_accepted"`
	HistoricalBest   HistoricalBest              `json:"historical_best"`
	GroupBest        map[string]GroupBest        `json:"group_best"`
	RoundPareto      map[string]RoundParetoFront `json:"round_pareto"`
}

// Snapshot 生成快照。
func (s *EvolutionEvidenceState) Snapshot() EvidenceStateSnapshot {
	gb := make(map[string]GroupBest, len(s.GroupBest))
	for k, v := range s.GroupBest {
		gb[k] = v
	}
	rp := make(map[string]RoundParetoFront, len(s.RoundPareto))
	for k, v := range s.RoundPareto {
		rp[k] = v
	}
	return EvidenceStateSnapshot{
		OriginalBaseline: s.OriginalBaseline,
		CurrentAccepted:  s.CurrentAccepted,
		HistoricalBest:   s.HistoricalBest,
		GroupBest:        gb,
		RoundPareto:      rp,
	}
}

// RestoreEvolutionEvidenceState 从快照恢复。
//
// 恢复时强制把基线标回不可变：快照可能被外部篡改过
// （手工改库、导入旧数据），不强制的话，一条被改成
// Immutable=false 的记录会让基线变成可改的。
func RestoreEvolutionEvidenceState(snap EvidenceStateSnapshot) *EvolutionEvidenceState {
	gb := make(map[string]GroupBest, len(snap.GroupBest))
	for k, v := range snap.GroupBest {
		gb[k] = v
	}
	rp := make(map[string]RoundParetoFront, len(snap.RoundPareto))
	for k, v := range snap.RoundPareto {
		rp[k] = v
	}
	base := snap.OriginalBaseline
	base.Immutable = true
	return &EvolutionEvidenceState{
		OriginalBaseline: base,
		CurrentAccepted:  snap.CurrentAccepted,
		HistoricalBest:   snap.HistoricalBest,
		GroupBest:        gb,
		RoundPareto:      rp,
	}
}
