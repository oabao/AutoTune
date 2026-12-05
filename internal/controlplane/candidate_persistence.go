package controlplane

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"rsi-platform/internal/optimizer"
)

// 本文件实现 ③ 的「不可变持久化」与「回传 ②」。
//
// 设计依据：docs/design/evolution-core-flow-design.md §11；codex 评审 ③-8
//
// 两件必须分开看的事：
//
//	持久化：候选 / 实验 / 评价都是**事实**，只能追加，不能覆盖
//	回传：把本轮结论变成 ② 认识的六类状态
//
// 为什么「不能覆盖」是硬要求——
//
//	候选被覆盖后，「这个候选到底试的是什么」永远答不上来，
//	而衡量一个候选是否值得接受，全部依赖这个问题的答案。
//
//	实验被覆盖后，一次真实的性能退化会消失 —— 因为它「后来又跑了一次」。
//	而那次退化是真实发生过的：它可能就是被接受版本变慢的原因。
//
// 为什么回传必须保留六类而不是压成「好/不好」——
//
//	DEPENDENCY_SATURATED 丢失后，ReceiveCandidateRound 的
//	DependencySaturated 永远为 false，组级决策会判成「这个方向不行」——
//	而真相是「依赖没起来，这轮白跑了」。处置完全不同：
//	前者换候选，后者重试。
//
// 同理 INFRASTRUCTURE_INVALID（机器故障，不该怪候选）、
// INCONCLUSIVE（样本不够，不是失败）也各有独立语义。
// 把任一压平，都会让 ② 在错误的事实上做组级决策。

// ============================================================
// 评价 → ② 六类状态
// ============================================================

// 回传状态的关键词标记。
//
// 用 Reason 里的显式标记而不是新增结构体字段：
//
//	③ 内部的评价结论（ClassValid / ClassRegression / ...）与 ② 的
//	六类状态不是一一对应 —— 比如 INVALID 在 ② 侧要分成
//	INVALID / INFRASTRUCTURE_INVALID / DEPENDENCY_SATURATED 三种。
//	让 ③ 的评价结构体直接携带 ② 的状态会让两个包的分层倒置。
const (
	// reasonMarkDependencySaturated 标记依赖饱和。
	reasonMarkDependencySaturated = "DEPENDENCY_SATURATED"
	// reasonMarkInfraInvalid 标记基础设施故障。
	reasonMarkInfraInvalid = "INFRASTRUCTURE_INVALID"
)

// MapToRoundStatus 把 ③ 的评价结论映射成 ② 的六类状态。
//
// 映射规则（顺序敏感，先判更具体的无效原因）：
//
//	无效 且 原因标 DEPENDENCY_SATURATED  ⇒ DEPENDENCY_SATURATED
//	无效 且 原因标 INFRASTRUCTURE_INVALID ⇒ INFRASTRUCTURE_INVALID
//	无效（其它）                          ⇒ INVALID
//	相对原始基线退化                      ⇒ REGRESSION
//	显著退化                              ⇒ REGRESSION
//	不显著 / 样本不足                     ⇒ INCONCLUSIVE
//	两方向都改善                          ⇒ ACCEPTED
func MapToRoundStatus(eval CandidateRoundEvaluation) CandidateRoundStatus {
	invalid := eval.Classification == optimizer.ClassInvalid

	if invalid {
		// 优先用结构化分类。
		switch eval.InvalidKind {
		case InvalidDependency:
			return CandidateDependencySaturated
		case InvalidInfra:
			return CandidateInfraInvalid
		}
		// 兼容只有原因文本的调用方（如同步路径未填 InvalidKind）。
		// 文本匹配只作为兜底，不作为主判定 —— 措辞一变就会压平状态。
		reason := strings.ToUpper(eval.Reason)
		if strings.Contains(reason, reasonMarkDependencySaturated) {
			return CandidateDependencySaturated
		}
		if strings.Contains(reason, reasonMarkInfraInvalid) {
			return CandidateInfraInvalid
		}
		return CandidateInvalid
	}

	// 相对原始基线退化：即便统计上相对当前版本有改善，也不能接受 ——
	// 连续演进里逐步小改善会累积成整体退步。
	if eval.RegressedVsOriginal {
		return CandidateRegression
	}

	switch eval.Classification {
	case optimizer.ClassRegression:
		return CandidateRegression
	case optimizer.ClassValid, optimizer.ClassParetoOptimal:
		return CandidateAccepted
	default:
		// PROMISING / 未知分类：证据不足，既不是成功也不是失败
		return CandidateInconclusive
	}
}

// ============================================================
// 不可变存储（候选）
// ============================================================

// CandidateImmutableStore 是候选记录的追加式存储。
type CandidateImmutableStore struct {
	mu   sync.RWMutex
	byID map[string]CandidateRecord
	// order 保留追加顺序（审计要按发生顺序看）
	order []string
}

// NewCandidateImmutableStore 创建存储。
func NewCandidateImmutableStore() *CandidateImmutableStore {
	return &CandidateImmutableStore{byID: map[string]CandidateRecord{}}
}

// Append 追加一条候选记录。
//
// 同 ID 同内容 ⇒ 幂等返回（重放时不报错）；
// 同 ID 不同内容 ⇒ 报错（历史不可改写）。
func (s *CandidateImmutableStore) Append(rec CandidateRecord) error {
	id := rec.Identity.CandidateID
	if id == "" {
		return fmt.Errorf("候选缺 CandidateID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if prev, ok := s.byID[id]; ok {
		return judgeImmutability("候选", id, candidateFingerprint(prev), candidateFingerprint(rec))
	}
	s.byID[id] = rec
	s.order = append(s.order, id)
	return nil
}

// Get 返回候选副本。
func (s *CandidateImmutableStore) Get(id string) (CandidateRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.byID[id]
	return rec, ok
}

// All 按追加顺序返回全部候选副本。
func (s *CandidateImmutableStore) All() []CandidateRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]CandidateRecord, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.byID[id])
	}
	return out
}

// candidateFingerprint 是候选记录的比对指纹。
func candidateFingerprint(rec CandidateRecord) string {
	raw, _ := json.Marshal(struct {
		Hash      string          `json:"hash"`
		Change    CandidateChange `json:"change"`
		Manifest  string          `json:"manifest"`
		Frozen    bool            `json:"frozen"`
	}{
		Hash:     rec.CandidateHash,
		Change:   rec.Change,
		Manifest: rec.MaterializedManifestHash,
		Frozen:   rec.Frozen,
	})
	return string(raw)
}

// ============================================================
// 不可变存储（实验）
// ============================================================

// ExperimentRecord 是一次实验的事实记录。
type ExperimentRecord struct {
	ExperimentID  string   `json:"experiment_id"`
	CandidateID   string   `json:"candidate_id"`
	LogicalID     string   `json:"logical_id,omitempty"`
	CandidateHash string   `json:"candidate_hash"`
	ContractHash  string   `json:"contract_hash,omitempty"`
	EnvFingerprint string  `json:"env_fingerprint,omitempty"`
	DatasetVersion string  `json:"dataset_version,omitempty"`
	RetryNo       int      `json:"retry_no,omitempty"`
	ResultState   DispatchState `json:"result_state"`
	Metrics       map[string]float64   `json:"metrics,omitempty"`
	Samples       map[string][]float64 `json:"samples,omitempty"`
	FailureReason string `json:"failure_reason,omitempty"`
	// FromCache 标记这条事实来自缓存复用。
	//
	// 必须记录：报告里要能指出「这条数据来自历史实验」，
	// 否则用户会以为是本次跑的。
	FromCache   bool   `json:"from_cache,omitempty"`
	SourceRunID string `json:"source_run_id,omitempty"`
}

// ExperimentImmutableStore 是实验事实的追加式存储。
type ExperimentImmutableStore struct {
	mu   sync.RWMutex
	byID map[string]ExperimentRecord
	order []string
}

// NewExperimentImmutableStore 创建存储。
func NewExperimentImmutableStore() *ExperimentImmutableStore {
	return &ExperimentImmutableStore{byID: map[string]ExperimentRecord{}}
}

// Append 追加一条实验事实。
func (s *ExperimentImmutableStore) Append(rec ExperimentRecord) error {
	if rec.ExperimentID == "" {
		return fmt.Errorf("实验缺 ExperimentID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if prev, ok := s.byID[rec.ExperimentID]; ok {
		return judgeImmutability("实验", rec.ExperimentID,
			experimentFingerprint(prev), experimentFingerprint(rec))
	}
	s.byID[rec.ExperimentID] = cloneExperimentRecord(rec)
	s.order = append(s.order, rec.ExperimentID)
	return nil
}

// Get 返回实验事实副本。
func (s *ExperimentImmutableStore) Get(id string) (ExperimentRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.byID[id]
	if !ok {
		return ExperimentRecord{}, false
	}
	return cloneExperimentRecord(rec), true
}

// All 按追加顺序返回全部实验事实副本。
func (s *ExperimentImmutableStore) All() []ExperimentRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ExperimentRecord, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, cloneExperimentRecord(s.byID[id]))
	}
	return out
}

// cloneExperimentRecord 深拷贝（读出去后调用方修改不得污染存储）。
func cloneExperimentRecord(rec ExperimentRecord) ExperimentRecord {
	out := rec
	if rec.Metrics != nil {
		out.Metrics = make(map[string]float64, len(rec.Metrics))
		for k, v := range rec.Metrics {
			out.Metrics[k] = v
		}
	}
	if rec.Samples != nil {
		out.Samples = make(map[string][]float64, len(rec.Samples))
		for k, v := range rec.Samples {
			cp := make([]float64, len(v))
			copy(cp, v)
			out.Samples[k] = cp
		}
	}
	return out
}

// experimentFingerprint 是实验事实的比对指纹（排序后序列化，保证可比）。
func experimentFingerprint(rec ExperimentRecord) string {
	keys := make([]string, 0, len(rec.Metrics))
	for k := range rec.Metrics {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	normMetrics := make([]string, 0, len(keys))
	for _, k := range keys {
		normMetrics = append(normMetrics, fmt.Sprintf("%s=%v", k, rec.Metrics[k]))
	}
	sort.Strings(normMetrics)

	sampleKeys := make([]string, 0, len(rec.Samples))
	for k := range rec.Samples {
		sampleKeys = append(sampleKeys, k)
	}
	sort.Strings(sampleKeys)
	normSamples := make([]string, 0, len(sampleKeys))
	for _, k := range sampleKeys {
		normSamples = append(normSamples, fmt.Sprintf("%s=%v", k, rec.Samples[k]))
	}

	return fmt.Sprintf("state=%s|metrics=%s|samples=%s|reason=%s|hash=%s|retry=%d",
		rec.ResultState, strings.Join(normMetrics, ","), strings.Join(normSamples, ","),
		rec.FailureReason, rec.CandidateHash, rec.RetryNo)
}

// ============================================================
// 不可变存储（评价）
// ============================================================

// EvaluationImmutableStore 是评价结论的追加式存储。
type EvaluationImmutableStore struct {
	mu   sync.RWMutex
	byID map[string]CandidateRoundEvaluation
	order []string
}

// NewEvaluationImmutableStore 创建存储。
func NewEvaluationImmutableStore() *EvaluationImmutableStore {
	return &EvaluationImmutableStore{byID: map[string]CandidateRoundEvaluation{}}
}

// Append 追加一条评价。
func (s *EvaluationImmutableStore) Append(e CandidateRoundEvaluation) error {
	if e.CandidateID == "" {
		return fmt.Errorf("评价缺 CandidateID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if prev, ok := s.byID[e.CandidateID]; ok {
		return judgeImmutability("评价", e.CandidateID,
			evaluationFingerprint(prev), evaluationFingerprint(e))
	}
	s.byID[e.CandidateID] = cloneEvaluation(e)
	s.order = append(s.order, e.CandidateID)
	return nil
}

// Get 返回评价副本。
func (s *EvaluationImmutableStore) Get(id string) (CandidateRoundEvaluation, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.byID[id]
	if !ok {
		return CandidateRoundEvaluation{}, false
	}
	return cloneEvaluation(e), true
}

// All 按追加顺序返回全部评价副本。
func (s *EvaluationImmutableStore) All() []CandidateRoundEvaluation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]CandidateRoundEvaluation, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, cloneEvaluation(s.byID[id]))
	}
	return out
}

// cloneEvaluation 深拷贝。
func cloneEvaluation(e CandidateRoundEvaluation) CandidateRoundEvaluation {
	out := e
	out.Benefit.VersusCurrentAccepted = cloneFloatMap(e.Benefit.VersusCurrentAccepted)
	out.Benefit.VersusOriginalBaseline = cloneFloatMap(e.Benefit.VersusOriginalBaseline)
	if e.Samples != nil {
		out.Samples = make(map[string][]float64, len(e.Samples))
		for k, v := range e.Samples {
			cp := make([]float64, len(v))
			copy(cp, v)
			out.Samples[k] = cp
		}
	}
	return out
}

func cloneFloatMap(m map[string]float64) map[string]float64 {
	if m == nil {
		return nil
	}
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// evaluationFingerprint 是评价的比对指纹。
//
// 含 Reason：只比 Classification 时，「VALID 但原因从『改善 20%』
// 改成『改善 2%』」这种差异会被判成相同而放过 —— 而结论强度已经变了。
func evaluationFingerprint(e CandidateRoundEvaluation) string {
	keys := make([]string, 0, len(e.Benefit.VersusOriginalBaseline))
	for k := range e.Benefit.VersusOriginalBaseline {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, e.Benefit.VersusOriginalBaseline[k]))
	}
	return fmt.Sprintf("cls=%s|regressed=%v|pareto=%v|reason=%s|vob=%s",
		e.Classification, e.RegressedVsOriginal, e.ParetoEligible, e.Reason,
		strings.Join(parts, ","))
}

// ============================================================
// 轮次提交（回传 ② 的入口）
// ============================================================

// RoundSubmission 是一轮结果提交。
type RoundSubmission struct {
	RoundID    string               `json:"round_id"`
	GroupID    string               `json:"group_id"`
	Candidates []CandidateRoundItem `json:"candidates"`
}

// RoundSubmissionStore 记录轮次提交并给出 ② 可用的汇总。
type RoundSubmissionStore struct {
	mu   sync.RWMutex
	byID map[string]RoundSubmission
	agg  map[string]CandidateRoundAggregate
	order []string
}

// NewRoundSubmissionStore 创建存储。
func NewRoundSubmissionStore() *RoundSubmissionStore {
	return &RoundSubmissionStore{
		byID: map[string]RoundSubmission{},
		agg:  map[string]CandidateRoundAggregate{},
	}
}

// Submit 提交一轮结果。
//
// 幂等：同轮同内容重复提交返回既有汇总（重放/恢复时同一轮会被提交两次；
// 报错的话恢复流程直接失败，而恢复本身是故障处理路径 ——
// 在最需要它工作的时候失败）。
//
// 冲突：同轮不同内容报错。历史轮次的结论不可改写，
// 否则「上轮为什么判失败」永远说不清。
func (s *RoundSubmissionStore) Submit(sub RoundSubmission) error {
	if sub.RoundID == "" {
		return fmt.Errorf("轮次缺 RoundID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if prev, ok := s.byID[sub.RoundID]; ok {
		return judgeImmutability("轮次", sub.RoundID,
			roundFingerprint(prev), roundFingerprint(sub))
	}
	// 汇总走既有 ReceiveCandidateRound，不另写一套计数逻辑：
	// 两套计数迟早会不一致，而报告上的数字用的是另一套。
	agg := ReceiveCandidateRound(CandidateRoundResult{
		RoundID:    sub.RoundID,
		GroupID:    sub.GroupID,
		Candidates: sub.Candidates,
	})
	s.byID[sub.RoundID] = RoundSubmission{
		RoundID:    sub.RoundID,
		GroupID:    sub.GroupID,
		Candidates: append([]CandidateRoundItem{}, sub.Candidates...),
	}
	s.agg[sub.RoundID] = agg
	s.order = append(s.order, sub.RoundID)
	return nil
}

// Aggregate 返回某轮的汇总。
func (s *RoundSubmissionStore) Aggregate(roundID string) (CandidateRoundAggregate, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	agg, ok := s.agg[roundID]
	return agg, ok
}

// Submissions 按提交顺序返回全部轮次。
func (s *RoundSubmissionStore) Submissions() []RoundSubmission {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]RoundSubmission, 0, len(s.order))
	for _, id := range s.order {
		sub := s.byID[id]
		sub.Candidates = append([]CandidateRoundItem{}, sub.Candidates...)
		out = append(out, sub)
	}
	return out
}

// roundFingerprint 是轮次内容的比对指纹（按候选 ID 排序）。
func roundFingerprint(sub RoundSubmission) string {
	items := make([]string, 0, len(sub.Candidates))
	for _, c := range sub.Candidates {
		items = append(items, fmt.Sprintf("%s=%s", c.CandidateID, c.Status))
	}
	sort.Strings(items)
	return fmt.Sprintf("group=%s|%s", sub.GroupID, strings.Join(items, ","))
}

// ============================================================
// 共用
// ============================================================

// judgeImmutability 统一处理「同内容幂等 / 不同内容冲突」。
//
// 抽成一个函数是为了让这条规则只有一处实现：
// 三个存储各写一遍时，很容易在某个里写成「覆盖」而没有提示。
func judgeImmutability(kind, id, prevFingerprint, newFingerprint string) error {
	if prevFingerprint == newFingerprint {
		return nil
	}
	return fmt.Errorf("%s %s 已存在且内容不同：%s记录不可覆盖，修正须追加新记录并关联 supersedes",
		kind, id, kind)
}
