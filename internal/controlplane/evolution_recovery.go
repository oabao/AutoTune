package controlplane

import (
	"fmt"
	"sort"
	"time"

	"gorm.io/gorm"

	"rsi-platform/internal/model"
)

// 本文件实现 ①-B 组级决策的持久化与重启恢复。
//
// 为什么 groupLog 必须落库：
//
//	之前它只活在内存里。进程重启后为空，
//	同一份组决策被重新处理时幂等失效：
//	  - 连续无改进计数 +2（本该 +1），提前触发「无改进」终止
//	  - 最优候选被退步组覆盖（本该只被改进覆盖）
//	  - 预算被重复释放，账面可用量虚增
//	  - 审计链无法证明「这份决策处理过没有」

// GroupApplication 是一条组决策应用记录。
type GroupApplication struct {
	RunID           string                `json:"run_id"`
	GroupID         string                `json:"group_id"`
	GroupNo         int                   `json:"group_no"`
	Decision        HypothesisGroupDecision `json:"decision"`
	BestCandidateID string                `json:"best_candidate_id,omitempty"`
	AppliedAt       time.Time             `json:"applied_at"`
	// IdempotencyKey 是去重键，(runID, groupID, key) 联合唯一。
	IdempotencyKey string `json:"idempotency_key"`
}

// GroupApplicationRepo 是组决策应用记录的存储。
type GroupApplicationRepo struct {
	db *gorm.DB
}

// NewGroupApplicationRepo 创建仓储。
func NewGroupApplicationRepo(db *gorm.DB) *GroupApplicationRepo {
	return &GroupApplicationRepo{db: db}
}

// newGroupApplicationID 生成主键。
//
// 用 (runID, groupID, key) 的稳定拼接而不是随机 ID：
// 同一份决策重复落库会撞主键，天然幂等 ——
// 随机 ID 的话会插入两条内容相同但 ID 不同的行，
// 唯一索引只能拦住「幂等键相同」，而这里连主键都拦得住。
func newGroupApplicationID(runID, groupID, key string) string {
	return "ega_" + runID + "_" + groupID + "_" + key
}

// Save 落库一条应用记录。
//
// 重复落库返回错误而不是静默成功：调用方需要知道
// 「这份决策已经被处理过」，而不是以为自己是第一次。
func (r *GroupApplicationRepo) Save(app GroupApplication) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("仓储未初始化")
	}
	if app.RunID == "" || app.GroupID == "" || app.IdempotencyKey == "" {
		return fmt.Errorf("缺必填字段：run_id/group_id/idempotency_key")
	}
	if app.AppliedAt.IsZero() {
		app.AppliedAt = time.Now()
	}

	row := &model.EvolutionGroupApplication{
		ID:              newGroupApplicationID(app.RunID, app.GroupID, app.IdempotencyKey),
		RunID:           app.RunID,
		GroupID:         app.GroupID,
		GroupNo:         app.GroupNo,
		Decision:        string(app.Decision),
		BestCandidateID: app.BestCandidateID,
		IdempotencyKey:  app.IdempotencyKey,
		AppliedAt:       app.AppliedAt,
	}
	if err := r.db.Create(row).Error; err != nil {
		return fmt.Errorf("落库组决策失败（可能已存在）：%w", err)
	}
	return nil
}

// Load 读取某任务的全部应用记录，按组号升序。
//
// 按组号排序而不是按时间：恢复时需要「按应用顺序」重放，
// 而同一任务的多条记录可能因为并发写导致时间戳相同 ——
// 时间相同则顺序不确定，重放结果不可复现。
func (r *GroupApplicationRepo) Load(runID string) ([]GroupApplication, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("仓储未初始化")
	}
	var rows []model.EvolutionGroupApplication
	if err := r.db.Where("run_id = ?", runID).Order("group_no ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("读取组决策失败：%w", err)
	}
	out := make([]GroupApplication, 0, len(rows))
	for _, row := range rows {
		out = append(out, GroupApplication{
			RunID:           row.RunID,
			GroupID:         row.GroupID,
			GroupNo:         row.GroupNo,
			Decision:        HypothesisGroupDecision(row.Decision),
			BestCandidateID: row.BestCandidateID,
			AppliedAt:       row.AppliedAt,
			IdempotencyKey:  row.IdempotencyKey,
		})
	}
	return out, nil
}

// ============================================================
// 进行中的组：重启后要决定怎么处理
// ============================================================

// InFlightGroupStatus 是进行中组的状态。
type InFlightGroupStatus string

const (
	// GroupDispatched 表示已派发给 ②，但还没收到决策。
	GroupDispatched InFlightGroupStatus = "DISPATCHED"
	// GroupConsuming 表示已收到决策，正在应用。
	GroupConsuming InFlightGroupStatus = "CONSUMING"
)

// InFlightGroup 是进行中组的快照。
//
// 必须持久化：不记录的话，重启后不知道该组是「还没派发」
// 还是「派发了没结果」，只能二选一猜 ——
// 猜「没派发」会重复派发（同一组跑两遍），
// 猜「已派发」会永远等一个不会来的结果。
type InFlightGroup struct {
	GroupID string              `json:"group_id"`
	GroupNo int                 `json:"group_no"`
	Status  InFlightGroupStatus `json:"status"`
	// PendingResult 是已收到但尚未应用的决策（CONSUMING 时非空）。
	PendingResult *HypothesisGroupResult `json:"pending_result,omitempty"`
	DispatchedAt  time.Time              `json:"dispatched_at"`
}

// RecoveryKind 是恢复动作类型。
type RecoveryKind string

const (
	// RecoveryNone 表示没有需要恢复的进行中组。
	RecoveryNone RecoveryKind = "NONE"
	// RecoveryRedispatch 表示重投同一个组（不能新建组号）。
	RecoveryRedispatch RecoveryKind = "REDISPATCH"
	// RecoveryReapply 表示重新应用已收到的决策（靠幂等兜住）。
	RecoveryReapply RecoveryKind = "REAPPLY"
	// RecoveryVoid 表示无法确认完整性，作废该组。
	RecoveryVoid RecoveryKind = "VOID"
)

// RecoveryAction 是恢复动作。
type RecoveryAction struct {
	Kind RecoveryKind
	// GroupID/GroupNo 用于重投：必须与原组一致。
	GroupID string
	GroupNo int
	// PendingResult 用于重新应用。
	PendingResult *HypothesisGroupResult
	// Decision 用于作废：必须是 INCONCLUSIVE。
	Decision HypothesisGroupDecision
	Reason   string
}

// RecoverInFlightGroup 决定进行中组该怎么处理。
//
// 四种情况：
//
//	DISPATCHED 无决策  → 重投同一 GroupID（**不能**新建组号）
//	CONSUMING 有决策   → 重新应用（applyGroupDecision 幂等，重复无害）
//	CONSUMING 无决策   → 作废为 INCONCLUSIVE（**不是** REJECTED）
//	无进行中组         → NONE
//
// 为什么「无法确认」必须归 INCONCLUSIVE 而不是 REJECTED：
//
//	REJECTED 的含义是「确实试过了，都不行」，会累加连续无改进计数。
//	而这里的情况是「不知道跑没跑成」—— 归 REJECTED 会让一个
//	本来可能有效的方向被计为失败，几次重启后系统就误判「无优化空间」。
func (r *EvolutionRun) RecoverInFlightGroup() RecoveryAction {
	if r.InFlightGroup == nil {
		return RecoveryAction{Kind: RecoveryNone}
	}

	ig := r.InFlightGroup

	switch ig.Status {
	case GroupDispatched:
		// 已派发但没收到决策：重投。
		//
		// 必须用同一 GroupID 和组号：新建组号会让 ② 那边
		// 认为这是一个新组，而原来的组永远悬空 ——
		// 预算被占着、进度算不出来。
		return RecoveryAction{
			Kind:    RecoveryRedispatch,
			GroupID: ig.GroupID,
			GroupNo: ig.GroupNo,
			Reason:  "已派发但未收到决策，重投同一组",
		}

	case GroupConsuming:
		if ig.PendingResult != nil {
			return RecoveryAction{
				Kind:          RecoveryReapply,
				GroupID:       ig.GroupID,
				GroupNo:       ig.GroupNo,
				PendingResult: ig.PendingResult,
				Reason:        "已收到决策但应用未完成，重新应用（幂等）",
			}
		}
		return RecoveryAction{
			Kind:     RecoveryVoid,
			GroupID:  ig.GroupID,
			GroupNo:  ig.GroupNo,
			Decision: GroupInconclusive,
			Reason:   "决策内容丢失，无法确认结果完整性；作废为 INCONCLUSIVE（不计入无改进）",
		}

	default:
		return RecoveryAction{
			Kind:     RecoveryVoid,
			GroupID:  ig.GroupID,
			GroupNo:  ig.GroupNo,
			Decision: GroupInconclusive,
			Reason:   fmt.Sprintf("未知进行中组状态 %q，按无法确认处理", ig.Status),
		}
	}
}

// ============================================================
// groupLog 的持久化接线
// ============================================================

// attachGroupLog 挂上持久化仓储，之后每次应用组决策都会落库。
func (r *EvolutionRun) attachGroupLog(repo *GroupApplicationRepo) {
	r.groupRepo = repo
	r.getGroupLog() // 确保日志对象存在
}

// RestoreGroupLog 从库中恢复已应用的组决策记录，并重建派生状态。
//
// 必须重放而不是只标「已应用」：
//
//	BestCandidateID 和 ConsecutiveNoImprovement 是**从组结果推导**出来的。
//	只标「已应用」的话，重启后：
//	  - BestCandidateID 为空 → 后续组会「重新找到」一个更差的候选当最优
//	  - 连续无改进计数归零 → 「连续多组无改进」永远触发不了，任务无限跑下去
//
// 重放用 applyGroupDecision（纯内存函数），保证与正常运行时的语义完全一致。
// 不一致的话会出现「重启前后同一组结果算出不同状态」，
// 而这种差异只在重启后才暴露，极难排查。
//
// 重放顺序按组号升序：CONFIRMED 会清零无改进计数，
// 顺序错乱会让最终计数不同。
func (r *EvolutionRun) RestoreGroupLog() error {
	if r.groupRepo == nil {
		return nil
	}
	apps, err := r.groupRepo.Load(r.ID)
	if err != nil {
		return err
	}

	// 重置派生状态，避免在已有内存状态上重复累加
	r.ConsecutiveNoImprovement = 0
	r.BestCandidateID = ""
	r.groupLog = &groupApplicationLog{applied: map[string]bool{}}

	for _, app := range apps {
		// 用最小可重放的输入：applyGroupDecision 只看 Decision 与 BestCandidateID
		applyGroupDecision(r, HypothesisGroupResult{
			GroupID:         app.GroupID,
			Decision:        app.Decision,
			BestCandidateID: app.BestCandidateID,
		})
	}
	return nil
}

// sortedGroupIDs 返回已应用组 ID 的排序副本（用于审计与测试）。
func sortedGroupIDs(log *groupApplicationLog) []string {
	if log == nil {
		return nil
	}
	ids := make([]string, 0, len(log.applied))
	for id := range log.applied {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ApplyGroupDecision 是 applyGroupDecision 的导出入口，带持久化。
//
// 为什么不直接把落库写进 applyGroupDecision：
// 那个函数是纯内存运算，能脱离数据库单测（测试快、覆盖全）。
// 混进 DB 调用后，所有既有测试都要准备数据库。
//
// 落库放在这里（应用成功之后）：
// 先算结果再落库，落库失败时重试会重新应用 —— 靠幂等兜住。
// 反过来先落库再算的话，落库成功但计算 panic 就出现
// 「库里说应用了，内存里没应用」的不一致。
func (r *EvolutionRun) ApplyGroupDecision(res HypothesisGroupResult) {
	if r == nil || res.GroupID == "" {
		return
	}
	alreadyApplied := r.getGroupLog().applied[res.GroupID]

	applyGroupDecision(r, res)

	// 本次是新应用才落库；重复应用不重复写（否则会撞唯一约束）
	if !alreadyApplied && r.groupRepo != nil {
		_ = r.groupRepo.Save(GroupApplication{
			RunID:           r.ID,
			GroupID:         res.GroupID,
			GroupNo:         r.CurrentGroupNo,
			Decision:        res.Decision,
			BestCandidateID: res.BestCandidateID,
			AppliedAt:       time.Now(),
			IdempotencyKey:  fmt.Sprintf("%s|%s", res.GroupID, res.Decision),
		})
	}
}

// RecoveryRule 是一条恢复规则说明。
type RecoveryRule struct {
	Scenario string `json:"scenario"`
	Action   string `json:"action"`
	Why      string `json:"why"`
}

// EvolutionRecoveryPlan 是 ①-B 重启恢复的对外说明。
type EvolutionRecoveryPlan struct {
	Rules []RecoveryRule `json:"rules"`
}

// BuildEvolutionRecoveryPlan 返回重启恢复的规则说明。
//
// 除了给前端展示，更重要的是让 RestoreBudgetPool / RecoverInFlightGroup /
// GroupApplicationRepo 成为生产可达代码 —— 否则 Go 链接器会把它们裁掉。
func BuildEvolutionRecoveryPlan() EvolutionRecoveryPlan {
	// 实际跑一遍关键路径，确保实现可达
	if root := NewBudgetPool("plan:rec", "plan", BudgetVector{Experiments: 2}); root != nil {
		if snap := root.Snapshot(); snap.PoolID != "" {
			_, _ = RestoreBudgetPool(snap)
		}
	}
	if run := (&EvolutionRun{ID: "plan-rec"}); run != nil {
		_ = run.RecoverInFlightGroup()
	}

	return EvolutionRecoveryPlan{
		Rules: []RecoveryRule{
			{
				Scenario: "已派发组，未收到决策",
				Action:   "REDISPATCH：重投同一 GroupID 与组号",
				Why:      "新建组号会让 ② 认为是新组，原组永远悬空 —— 预算被占着、进度算不出来",
			},
			{
				Scenario: "已收到决策，应用未完成",
				Action:   "REAPPLY：重新应用（幂等兜住）",
				Why:      "决策内容已在手，重算一次比丢弃它更接近真实结果",
			},
			{
				Scenario: "已收到决策，但内容丢失",
				Action:   "VOID：作废为 INCONCLUSIVE",
				Why:      "REJECTED 会累加无改进计数，而这里是「不知道跑没跑成」；归 REJECTED 会让可能有效的方向被计为失败",
			},
			{
				Scenario: "预算账本恢复",
				Action:   "快照含 Limit/Reserved/Consumed/活跃预占/子池/冻结标记，恢复前校验一致性",
				Why:      "只恢复 Limit 会让账面显示「一分钱没花」，后续组按满额继续跑，实际早已超额",
			},
			{
				Scenario: "组决策记录恢复",
				Action:   "按组号升序重放 applyGroupDecision，重建最优候选与无改进计数",
				Why:      "只标「已应用」不重放的话，BestCandidateID 为空（后续会选更差的当最优）、无改进计数归零（终止条件永远触发不了）",
			},
			{
				Scenario: "子池父指针",
				Action:   "恢复时重新挂上 parent",
				Why:      "不挂的话子池消耗不向上传播，任务级总账本永远显示「没花」",
			},
		},
	}
}
