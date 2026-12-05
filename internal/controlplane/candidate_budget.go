package controlplane

import (
	"errors"
	"fmt"
	"sync"
)

// 本文件实现 ③ 的「候选—实验—重试」预算门面。
//
// 设计依据：docs/design/evolution-core-flow-design.md §8；codex 评审 ③-5
//
// 层级（与 evolution_budget.go 的五级池对应）：
//
//	①-B task
//	  └── ② group
//	       └── ③ candidate    ← 本文件负责这一层的门面
//	            └── ④ attempt
//	                 └── ④ retry
//
// 为什么不直接让 ④ 的实验层操作 BudgetPool：
//
//	池子本身只回答「还有没有额度」，不回答「哪一级该扣什么」。
//	后者是业务规则：把规则散在实验层的每个入口，每加一个入口要重写一遍，
//	并且极容易写成「重试又拿一笔新的候选预算」——
//	那会让一个反复失败的想法吃掉本该分给其它候选的额度，
//	而报告上只显示「这组的其它候选没机会试」。
//
// 三条规则在本文件被强制执行（对应测试逐条钉住）：
//
//	① 每个**逻辑**候选最多 N 次实验尝试（不是每个实验实例）
//	② 可修复失败只消耗 Retries，不重新获得候选预算
//	③ retry 沿用父的 LogicalID，不产生新的逻辑候选
//
// 规则 ③ 不是形式要求：retry 生成新 LogicalID 时，② 会以为这是三个不同想法 ——
// 候选计数虚增、预算被稀释，而「3 个候选全退步」实际是「1 个候选试了 3 次」。

// RetryReason 是重试原因（决定是否可重试）。
//
// 只登记已知原因，未知原因一律拒绝重试：
// 让「不知道是什么错」也能重试，等于把无限重试伪装成有节制的重试。
type RetryReason string

const (
	// RetryInfraTimeout 是基础设施超时（可重试）。
	RetryInfraTimeout RetryReason = "INFRA_TIMEOUT"
	// RetryInfraUnavailable 是执行环境临时不可用（可重试）。
	RetryInfraUnavailable RetryReason = "INFRA_UNAVAILABLE"
	// RetryArtifactFetch 是制品获取失败（可重试）。
	RetryArtifactFetch RetryReason = "ARTIFACT_FETCH"
	// RetryTransient 是其它明确的瞬时故障（可重试）。
	RetryTransient RetryReason = "TRANSIENT"
)

// retryableReasons 是允许重试的原因集合。
var retryableReasons = map[RetryReason]bool{
	RetryInfraTimeout:     true,
	RetryInfraUnavailable: true,
	RetryArtifactFetch:    true,
	RetryTransient:        true,
}

// ErrBudgetRetryNotAllowed 表示该失败原因不允许重试。
var ErrBudgetRetryNotAllowed = errors.New("该失败原因不允许重试")

// CandidateBudgetHandle 是一个逻辑候选的预算句柄。
//
// 所有预占都经过它，④ 的实验层拿不到底层的 BudgetPool。
// 这样「重试不能开新预算」不是靠调用方自觉，而是**结构上做不到**：
// retry 只能走 ReserveRetry，而它只能消耗 Retries。
type CandidateBudgetHandle struct {
	mu sync.Mutex

	pool *BudgetPool
	// logicalID 是本候选的逻辑 ID，所有 retry 共享它。
	logicalID string
	rootID    string
	parentID  string

	// 活跃实验预占：experimentID → reservation
	experiments map[string]*ExperimentReservation
	// 活跃重试预占：序号 → reservation
	retries map[string]*RetryReservation
	// nextRetryNo 是下一个重试序号（从 1 开始）。
	nextRetryNo int

	// lastCommittedIdentity 是最近一次成功提交的候选身份。
	// retry 从它派生，保证父子链不断。
	lastCommittedIdentity CandidateIdentity
}

// ExperimentReservation 是一次实验预占。
type ExperimentReservation struct {
	ExperimentID string `json:"experiment_id"`
	// poolReservationID 是池内预占 ID（由 BudgetPool.Reserve 返回）。
	//
	// 必须保存它：BudgetPool.Release 按此 ID 查活跃预占。
	// 自己按规则"猜"一个 ID（如 poolID-序号）依赖池的实现细节，
	// 猜错时 Release 是空操作 —— 表现为额度悄悄没归还。
	poolReservationID string
	// released / committed 互斥，且都只能置一次 ——
	// 否则重复释放可以把额度刷回来，重复提交可以凭空多出一份消耗。
	released  bool
	committed bool
}

// RetryReservation 是一次重试预占。
type RetryReservation struct {
	ExperimentID      string            `json:"experiment_id"`
	Reason            RetryReason       `json:"reason"`
	Identity          CandidateIdentity `json:"identity"`
	poolReservationID string
	released          bool
	committed         bool
}

// RetryHandle 是重试句柄（带派生出的候选身份）。
type RetryHandle struct {
	Identity CandidateIdentity `json:"identity"`
	Reason   RetryReason       `json:"reason"`
}

// AllocateCandidateBudget 为逻辑候选分配预算句柄。
//
// 拒绝 retry 候选：retry 必须沿用父句柄（见规则 ③）。
// 若这里放行，一次重试就多出一份额度，「1 个候选试 3 次」
// 会静默变成「3 个候选各试 1 次」。
func AllocateCandidateBudget(pool *BudgetPool, rec CandidateRecord) (*CandidateBudgetHandle, error) {
	if pool == nil {
		return nil, fmt.Errorf("预算池为空")
	}
	if rec.Identity.CandidateID == "" {
		return nil, fmt.Errorf("候选缺 CandidateID")
	}
	if rec.Identity.Kind == RetryCandidate {
		return nil, fmt.Errorf(
			"retry 候选 %s 不得独立分配预算：重试须沿用父候选 %s 的句柄（只消耗 Retries）",
			rec.Identity.CandidateID, rec.Identity.LogicalID)
	}
	if rec.Identity.LogicalID == "" {
		return nil, fmt.Errorf("候选缺 LogicalID")
	}

	return &CandidateBudgetHandle{
		pool:                  pool,
		logicalID:             rec.Identity.LogicalID,
		rootID:                rec.Identity.RootID,
		parentID:              rec.Identity.CandidateID,
		experiments:           map[string]*ExperimentReservation{},
		retries:               map[string]*RetryReservation{},
		nextRetryNo:           1,
		lastCommittedIdentity: rec.Identity,
	}, nil
}

// LogicalID 返回逻辑候选 ID。
func (h *CandidateBudgetHandle) LogicalID() string { return h.logicalID }

// Available 返回本候选池的可用额度。
func (h *CandidateBudgetHandle) Available() BudgetVector {
	return h.pool.Available()
}

// Consumed 返回本候选池的已消耗额度。
func (h *CandidateBudgetHandle) Consumed() BudgetVector {
	u := h.pool.Usage()
	return BudgetVector{Experiments: u.ExperimentsConsumed, Retries: u.RetriesConsumed}
}

// ReserveExperiment 预占一次实验。
//
// 同一 experimentID 只能预占一次：不拦的话，重试同一实验会在账本上
// 留下两条预占而提交时只提交一条 —— 另一条永远挂着，额度永久泄漏。
func (h *CandidateBudgetHandle) ReserveExperiment(experimentID string) (*ExperimentReservation, error) {
	if experimentID == "" {
		return nil, fmt.Errorf("实验 ID 为空")
	}
	h.mu.Lock()
	if _, dup := h.experiments[experimentID]; dup {
		h.mu.Unlock()
		return nil, fmt.Errorf("实验 %s 已预占过，不得重复预占（会永久泄漏额度）", experimentID)
	}
	h.mu.Unlock()

	pres, err := h.pool.Reserve(BudgetVector{Experiments: 1})
	if err != nil {
		return nil, fmt.Errorf("候选 %s 的实验预算不足：%w", h.logicalID, err)
	}

	res := &ExperimentReservation{
		ExperimentID:      experimentID,
		poolReservationID: pres.ID,
	}
	h.mu.Lock()
	h.experiments[experimentID] = res
	h.mu.Unlock()
	return res, nil
}

// CommitExperiment 提交实验预占（预占转消耗，不归还）。
func (h *CandidateBudgetHandle) CommitExperiment(res *ExperimentReservation) error {
	if res == nil {
		return fmt.Errorf("预占为空")
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	if res.released {
		return fmt.Errorf("实验 %s 的预占已释放，不能再提交（额度会凭空多出一份）", res.ExperimentID)
	}
	if res.committed {
		return nil // 幂等
	}
	// 提交：实际用量 = 预占量 ⇒ 归还 0
	h.pool.Release(res.poolReservationID, BudgetVector{Experiments: 1})
	res.committed = true
	return nil
}

// ReleaseExperiment 放弃实验预占（额度全额归还）。
func (h *CandidateBudgetHandle) ReleaseExperiment(res *ExperimentReservation) error {
	if res == nil {
		return fmt.Errorf("预占为空")
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	if res.committed {
		return fmt.Errorf("实验 %s 已提交，不能释放", res.ExperimentID)
	}
	if res.released {
		return nil // 幂等：重复释放不报错，但也不再加额度
	}
	h.pool.Release(res.poolReservationID, BudgetVector{})
	res.released = true
	return nil
}

// ReserveRetry 预占一次重试，并派生 retry 身份。
//
// 只消耗 Retries（规则 ②），且派生的身份沿用 LogicalID（规则 ③）。
func (h *CandidateBudgetHandle) ReserveRetry(reason RetryReason) (*RetryReservation, *RetryHandle, error) {
	if !retryableReasons[reason] {
		return nil, nil, fmt.Errorf("%w：原因 %q", ErrBudgetRetryNotAllowed, reason)
	}

	h.mu.Lock()
	retryNo := h.nextRetryNo
	parent := h.lastCommittedIdentity
	// 先占位，失败时回退 —— 否则并发两次 ReserveRetry 会拿到同一个序号
	h.nextRetryNo++
	h.mu.Unlock()

	identity, err := NewRetryIdentity(parent, retryNo)
	if err != nil {
		h.mu.Lock()
		h.nextRetryNo--
		h.mu.Unlock()
		return nil, nil, fmt.Errorf("派生 retry 身份失败: %w", err)
	}
	// 防御：派生出的身份必须沿用父 LogicalID。NewRetryIdentity 已保证，
	// 这里再核一次是因为「retry 变成新逻辑候选」的后果太隐蔽。
	if identity.LogicalID != h.logicalID {
		return nil, nil, fmt.Errorf(
			"retry 身份 LogicalID=%q 与父 %q 不一致（会让 ② 以为是新想法）",
			identity.LogicalID, h.logicalID)
	}

	pres, err := h.pool.Reserve(BudgetVector{Retries: 1})
	if err != nil {
		h.mu.Lock()
		h.nextRetryNo--
		h.mu.Unlock()
		return nil, nil, fmt.Errorf("候选 %s 的重试预算不足：%w", h.logicalID, err)
	}

	res := &RetryReservation{
		ExperimentID:      fmt.Sprintf("%s-R%d", identity.CandidateID, retryNo),
		Reason:            reason,
		Identity:          identity,
		poolReservationID: pres.ID,
	}
	h.mu.Lock()
	h.retries[retryKey(retryNo)] = res
	h.mu.Unlock()

	return res, &RetryHandle{Identity: identity, Reason: reason}, nil
}

// CommitRetry 提交重试预占。
func (h *CandidateBudgetHandle) CommitRetry(res *RetryReservation) error {
	if res == nil {
		return fmt.Errorf("重试预占为空")
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	if res.released {
		return fmt.Errorf("重试 %s 的预占已释放，不能再提交", res.ExperimentID)
	}
	if res.committed {
		return nil
	}
	h.pool.Release(res.poolReservationID, BudgetVector{Retries: 1})
	res.committed = true
	// 后续 retry 从这个身份派生，父子链不断
	h.lastCommittedIdentity = res.Identity
	return nil
}

// ReleaseRetry 放弃重试预占。
func (h *CandidateBudgetHandle) ReleaseRetry(res *RetryReservation) error {
	if res == nil {
		return fmt.Errorf("重试预占为空")
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	if res.committed {
		return fmt.Errorf("重试 %s 已提交，不能释放", res.ExperimentID)
	}
	if res.released {
		return nil
	}
	h.pool.Release(res.poolReservationID, BudgetVector{})
	res.released = true
	return nil
}

// retryKey 生成重试记录的键（按 RetryNo）。
func retryKey(retryNo int) string {
	return fmt.Sprintf("R%d", retryNo)
}
