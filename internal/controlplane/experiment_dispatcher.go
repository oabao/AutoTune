package controlplane

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"rsi-platform/internal/experiment"
	"rsi-platform/internal/optimizer"
)

// 本文件实现 ③ 的 ExperimentDispatcher 适配层。
//
// 设计依据：docs/design/evolution-core-flow-design.md §10；codex 评审 ③-6
//
// 边界（本层存在的全部理由）：
//
//	③ 是控制面，④ 是执行面。控制面直接调 Worker / Adapter 内部实现时，
//	④ 内部一变（换队列、换租约实现、换沙箱）就要改 ③ ——
//	而 ③ 只关心「这次实验做完了吗、事实是什么」，不关心「怎么做的」。
//
// 三条职责，仅此而已：
//
//	Dispatch   发起实验
//	Cancel     取消
//	GetResult  取事实结果
//
// 明确的越界禁令：
//
//	本层不产出 VALID / REGRESSION / PARETO 之类的评价结论。
//	一旦它能给，「实验跑成什么样」与「这个候选值不值得接受」就混在一处，
//	而后者需要统计检验与双收益口径 —— 那是 ③-7 的职责。
//	本层的状态集合里刻意没有任何一个看起来像结论的值。

// DispatchState 是执行状态（只描述执行事实，不含评价）。
type DispatchState string

const (
	// DispatchPending 表示已登记未派发。
	DispatchPending DispatchState = "PENDING"
	// DispatchRunning 表示已派发，结果尚未产生。
	DispatchRunning DispatchState = "RUNNING"
	// DispatchSucceeded 表示实验正常结束并产出了指标。
	DispatchSucceeded DispatchState = "SUCCEEDED"
	// DispatchFailed 表示实验失败（必须带原因）。
	DispatchFailed DispatchState = "FAILED"
	// DispatchCancelled 表示被取消。
	DispatchCancelled DispatchState = "CANCELLED"
	// DispatchUnknown 表示该 ID 从未派发过。
	//
	// 与 FAILED 严格区分：判成 FAILED 会让上层把「流程写错了」
	// 记账到候选头上，候选被错误淘汰。
	DispatchUnknown DispatchState = "UNKNOWN"
)

// ExperimentRequest 是一次实验的执行请求。
//
// 携带四元组而不只带 candidate_hash：
// 执行侧需要知道契约与环境，才能在正确的条件下跑；
// 结果回写缓存时也要用同一个四元组作键。
type ExperimentRequest struct {
	ExperimentID       string `json:"experiment_id"`
	CandidateID        string `json:"candidate_id"`
	LogicalCandidateID string `json:"logical_candidate_id"`

	CandidateHash  string `json:"candidate_hash"`
	ContractHash   string `json:"contract_hash"`
	EnvFingerprint string `json:"env_fingerprint"`
	DatasetVersion string `json:"dataset_version"`

	// WorkspaceRoot 是物化后的工作区根目录（③-2 产出）。
	WorkspaceRoot string `json:"workspace_root"`
	// RetryNo 是重试序号（0 = 首次）。
	RetryNo int `json:"retry_no"`
}

// Validate 校验请求完整性。
func (r ExperimentRequest) Validate() error {
	if r.ExperimentID == "" {
		return fmt.Errorf("缺实验 ID：没有 ID 就无法取消、无法取结果")
	}
	q := QuadOf(r)
	if !q.Complete() {
		return fmt.Errorf("四元组不完整（候选=%q 契约=%q 环境=%q 数据=%q）："+
			"缺项无法证明实验条件，结果既不能入缓存也不能比较",
			r.CandidateHash, r.ContractHash, r.EnvFingerprint, r.DatasetVersion)
	}
	return nil
}

// QuadOf 返回请求对应的四元组。
func QuadOf(r ExperimentRequest) optimizer.QuadHash {
	return optimizer.QuadHash{
		CandidateHash:  r.CandidateHash,
		ContractHash:   r.ContractHash,
		EnvFingerprint: r.EnvFingerprint,
		DatasetVersion: r.DatasetVersion,
	}
}

// ExperimentHandle 是派发句柄。
//
// 只有 ID 与状态：不加任何评价字段。
// 想在这里加 Verdict 的人请注意 —— 那属于 ③-7，且会让
// 「实验事实」与「候选是否被接受」永久耦合。
type ExperimentHandle struct {
	ExperimentID string        `json:"experiment_id"`
	State        DispatchState `json:"state"`
}

// ExperimentResult 是一次实验的事实结果。
type ExperimentResult struct {
	ExperimentID string        `json:"experiment_id"`
	State        DispatchState `json:"state"`
	// Metrics 是指标均值。
	Metrics map[string]float64 `json:"metrics,omitempty"`
	// Samples 是指标原始样本（统计层复算置信区间要用）。
	Samples map[string][]float64 `json:"samples,omitempty"`
	// FailureReason 是失败原因（FAILED 时必填）。
	FailureReason string `json:"failure_reason,omitempty"`

	// Stage 是 ④ 的执行状态（18 态，执行事实的权威来源）。
	//
	// 有了它，State 就**不要**由执行面自己填 —— 应由服务层
	// 通过 ProjectWithFacts 推导。理由（backlog N18）：
	//
	//	执行面自己判「成不成」与「跑到哪」是两件事。
	//	一旦执行面直接填 State='SUCCEEDED'，服务层就无从发现
	//	「指标有了但回滚失败」这类情形 —— 那份指标会被当作
	//	有效结果采纳，而环境其实还停在候选状态。
	Stage experiment.ExperimentStatus `json:"stage,omitempty"`
	// Facts 是四项成功事实（Stage == COMPLETED 时用于判定）。
	Facts SuccessFacts `json:"facts,omitempty"`
}

// HasMetrics 判断结果是否带指标。
func (r ExperimentResult) HasMetrics() bool { return len(r.Metrics) > 0 }

// ExperimentDispatcher 是执行面端口。
//
// 由 ④ 实现（真实现调 Worker/Sandbox），③ 只依赖这个接口。
type ExperimentDispatcher interface {
	Dispatch(ctx context.Context, req ExperimentRequest) (ExperimentHandle, error)
	Cancel(ctx context.Context, id string) error
	GetResult(ctx context.Context, id string) (ExperimentResult, error)
}

// 服务层错误哨兵。
var (
	// ErrExperimentIDConflict 表示同一实验 ID 被用于不同内容。
	ErrExperimentIDConflict = errors.New("同一实验 ID 被用于不同的实验条件")
	// ErrExperimentResultIncomplete 表示结果缺必要事实。
	ErrExperimentResultIncomplete = errors.New("实验结果不完整")
)

// ExperimentService 是 ③ 使用执行面的唯一入口。
//
// 它在 ExperimentDispatcher 之上加三件事（这些是控制面职责，不是执行面职责）：
//
//	① 请求校验（四元组、ID）
//	② 幂等（同 ID 同内容只派发一次；同 ID 不同内容报冲突）
//	③ 结果完整性校验（失败必须有原因、成功必须有指标）
type ExperimentService struct {
	disp ExperimentDispatcher

	mu sync.Mutex
	// dispatched 记录已派发的实验：ID → 四元组（用于冲突检测）
	dispatched map[string]optimizer.QuadHash
	// cancelled 记录已取消的 ID
	cancelled map[string]bool
}

// NewExperimentService 创建服务。
func NewExperimentService(disp ExperimentDispatcher) *ExperimentService {
	return &ExperimentService{
		disp:       disp,
		dispatched: map[string]optimizer.QuadHash{},
		cancelled:  map[string]bool{},
	}
}

// Dispatch 发起实验。
//
// 幂等：同 ID 同四元组重复调用只派发一次（网络重试不该把实验跑两遍，
// 否则两遍结果互相覆盖而预算只扣一次，账目与事实都对不上）。
//
// 冲突：同 ID 不同四元组直接报错。这种情形下缓存里
// experiment_id 与四元组会对不上，事后无法判断哪条数据属于哪次实验。
func (s *ExperimentService) Dispatch(ctx context.Context, req ExperimentRequest) (ExperimentHandle, error) {
	if err := req.Validate(); err != nil {
		return ExperimentHandle{}, err
	}
	q := QuadOf(req)

	// 检查与登记在同一临界区完成：
	// 分开写时两个 goroutine 会同时通过幂等检查再都派发。
	s.mu.Lock()
	if prev, ok := s.dispatched[req.ExperimentID]; ok {
		if !prev.SameExperiment(q) {
			s.mu.Unlock()
			return ExperimentHandle{}, fmt.Errorf(
				"%w：%s 已用于候选 %s，现在又用于候选 %s",
				ErrExperimentIDConflict, req.ExperimentID, prev.CandidateHash, q.CandidateHash)
		}
		state := DispatchRunning
		if s.cancelled[req.ExperimentID] {
			state = DispatchCancelled
		}
		s.mu.Unlock()
		return ExperimentHandle{ExperimentID: req.ExperimentID, State: state}, nil
	}
	s.dispatched[req.ExperimentID] = q
	s.mu.Unlock()

	h, err := s.disp.Dispatch(ctx, req)
	if err != nil {
		// 派发失败：撤回登记，允许重试同一 ID。
		// 不撤回的话，一次基础设施抖动会让这个实验 ID 永久不可用。
		s.mu.Lock()
		delete(s.dispatched, req.ExperimentID)
		s.mu.Unlock()
		return ExperimentHandle{}, fmt.Errorf("派发实验 %s 失败：%w", req.ExperimentID, err)
	}
	return h, nil
}

// Cancel 取消实验。
//
// 已出结果的不受影响：事实一旦产生就不能被「取消」抹掉 ——
// 否则一次真实的性能退化实验会因为随手取消而从报告里消失。
func (s *ExperimentService) Cancel(ctx context.Context, id string) error {
	s.mu.Lock()
	if _, ok := s.dispatched[id]; !ok {
		s.mu.Unlock()
		return fmt.Errorf("实验 %s 未派发，无法取消", id)
	}
	// 已出结果的取消是空操作
	if r, err := s.disp.GetResult(ctx, id); err == nil && isTerminalState(r.State) {
		s.mu.Unlock()
		return nil
	}
	s.cancelled[id] = true
	s.mu.Unlock()

	if err := s.disp.Cancel(ctx, id); err != nil {
		return fmt.Errorf("取消实验 %s 失败：%w", id, err)
	}
	return nil
}

// GetResult 取实验事实结果，并校验完整性。
//
// 两种「不完整」必须报错而不是放行：
//
//	失败无原因  ⇒ 上层无法判断该重试还是换候选
//	成功无指标  ⇒ 统计层拿到空样本会判 INCONCLUSIVE（看似保守），
//	              而真实原因是实验根本没产出数据
func (s *ExperimentService) GetResult(ctx context.Context, id string) (ExperimentResult, error) {
	s.mu.Lock()
	_, known := s.dispatched[id]
	cancelled := s.cancelled[id]
	s.mu.Unlock()

	// 已取消的：如实返回 CANCELLED。
	// 允许「取消后仍返回成功」的话，已放弃的实验会带着数据进入评价 ——
	// 而它可能是在资源被回收、性能严重劣化的状态下跑出来的。
	if cancelled {
		return ExperimentResult{ExperimentID: id, State: DispatchCancelled}, nil
	}

	r, err := s.disp.GetResult(ctx, id)
	if err != nil {
		return ExperimentResult{}, fmt.Errorf("取实验 %s 结果失败：%w", id, err)
	}
	if r.ExperimentID == "" {
		r.ExperimentID = id
	}

	// ④ 状态优先（backlog N18 接线点）：
	//
	// 执行面只要报了 Stage，State 就必须由投影**推导**，
	// 不允许执行面自己填 —— 否则「指标有了但回滚失败」这种情形
	// 会带着 SUCCEEDED 一路走到评价层。
	//
	// 投影同时给出 FailureReason（如 ROLLBACK_FAILED），
	// 下游据此区分「回滚失败」与「候选本身不达标」。
	if r.Stage != "" {
		state, reason := ProjectWithFacts(r.Stage, r.Facts)
		r.State = state
		if reason != "" {
			r.FailureReason = reason
		}
	}
	if r.State == "" {
		r.State = inferStateForEmpty(known)
	}

	switch r.State {
	case DispatchFailed:
		if r.FailureReason == "" {
			return ExperimentResult{}, fmt.Errorf(
				"%w：实验 %s 失败但没给原因，无法判断该重试还是换候选",
				ErrExperimentResultIncomplete, id)
		}
	case DispatchSucceeded:
		if !r.HasMetrics() {
			return ExperimentResult{}, fmt.Errorf(
				"%w：实验 %s 报成功但无指标（下游会判 INCONCLUSIVE，而真实原因是没产出数据）",
				ErrExperimentResultIncomplete, id)
		}
	}
	return r, nil
}

// inferStateForEmpty 在执行面没给状态时推断一个安全的默认值。
//
// 两个默认值方向相反，但都是安全的一侧：
//
//	本层登记过 ⇒ RUNNING：还在跑，继续等（不假装完成，也不假装失败）
//	本层没登记 ⇒ UNKNOWN：从未派发（判 FAILED 会把流程错误记账到候选头上，
//	             候选会被错误淘汰）
//
// 抽成独立函数是为了能被直接测到：这两个分支在 GetResult 里
// 由 known 互斥，任何一个被改坏时另一条路径都会遮住它 ——
// 典型纵深防御，只能靠对函数本身断言。
func inferStateForEmpty(known bool) DispatchState {
	if !known {
		return DispatchUnknown
	}
	return DispatchRunning
}

// isTerminalState 判断是否为终态。
func isTerminalState(s DispatchState) bool {
	switch s {
	case DispatchSucceeded, DispatchFailed, DispatchCancelled, DispatchUnknown:
		return true
	}
	return false
}
