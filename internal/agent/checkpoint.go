package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"rsi-platform/internal/optimizer"
)

// checkpointSaveTimeout 是单次检查点落库的超时上限。
//
// 检查点保存绝不能拖住优化主流程（一次 benchmark 是秒级，落库必须远低于它）；
// 超时即放弃本次保存并记日志，下一轮还会再存一次。
const checkpointSaveTimeout = 10 * time.Second

// ErrGoalChanged 表示检查点记录的优化目标与本次目标不一致。
//
// 语义：目标是评价口径的一部分（minimize / constraints / max_experiments 变了，
// 旧候选的 VALID/REGRESSION 分类就不再成立），因此绝不能拿旧结果给新目标背书。
var ErrGoalChanged = errors.New("优化目标已变更，检查点不能复用")

// ErrNilCheckpoint 表示传入的检查点为空。
var ErrNilCheckpoint = errors.New("检查点为空")

// Checkpoint 是续跑所需的最小状态快照。
//
// 三个字段对应执行器迭代循环里「只在内存」的状态：
//   - Evals    已完成评价的候选（续跑后直接进入报告与 Pareto 排序）
//   - Tested   已测过的配置 key（续跑后不再重复执行同样的实验）
//   - Baseline 基线指标（续跑免去重新压测基线）
//
// Round 是「已完成到第几轮」，续跑从 Round+1 开始；GoalHash 用于校验目标没变。
type Checkpoint struct {
	TaskID   string                          `json:"task_id"`
	Round    int                             `json:"round"`
	Evals    []*optimizer.EvaluatedCandidate `json:"evals"`
	Tested   []string                        `json:"tested"`
	Baseline map[string]float64              `json:"baseline"`
	GoalHash string                          `json:"goal_hash"`
}

// CheckpointStore 是检查点存储接口（由 controlplane 实现，agent 不依赖具体存储）。
//
// 抽出接口的两个理由：① agent 包不依赖 DB，单测可用内存实现；② 允许未来换对象存储
// 而不改执行器。
type CheckpointStore interface {
	// SaveCheckpoint 保存一个轮次检查点（同一任务同一轮重复保存应幂等覆盖）。
	SaveCheckpoint(ctx context.Context, ckpt *Checkpoint) error
	// LoadLatest 读取某任务最新（round 最大）的检查点；无则返回 (nil, nil)。
	LoadLatest(ctx context.Context, taskID string) (*Checkpoint, error)
}

// resumeState 是 ResumeFrom 解析出的续跑内部状态（Run 在迭代前消费一次）。
type resumeState struct {
	round    int
	goalHash string
	evals    []*optimizer.EvaluatedCandidate
	tested   map[string]bool
	baseline map[string]float64
}

// GoalHash 计算优化目标的稳定哈希（用于续跑时校验目标没变）。
//
// 「稳定」的含义：与声明顺序无关（minimize 与 constraints 都先规范化再排序），
// 与空白差异无关（指标名去首尾空白、空名丢弃），只看语义三元组
// （最小化指标集合、约束集合、实验预算）。
func GoalHash(goal *optimizer.Goal) string {
	if goal == nil {
		return ""
	}
	minimize := make([]string, 0, len(goal.Minimize))
	seen := make(map[string]bool, len(goal.Minimize))
	for _, m := range goal.Minimize {
		name := strings.TrimSpace(m)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		minimize = append(minimize, name)
	}
	sort.Strings(minimize)

	constraints := make([]string, 0, len(goal.Constraints))
	for _, c := range goal.Constraints {
		constraints = append(constraints, fmt.Sprintf("%s%s%v",
			strings.TrimSpace(c.Metric), c.Operator, c.Value))
	}
	sort.Strings(constraints)

	canonical := struct {
		Minimize       []string `json:"minimize"`
		Constraints    []string `json:"constraints"`
		MaxExperiments int      `json:"max_experiments"`
	}{minimize, constraints, goal.MaxExperiments}

	b, err := json.Marshal(canonical)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// validateGoalHash 校验检查点记录的目标哈希与当前目标是否一致（空哈希视为「未记录」，放行）。
func validateGoalHash(ckptHash string, goal *optimizer.Goal) error {
	if strings.TrimSpace(ckptHash) == "" {
		return nil
	}
	want := GoalHash(goal)
	if ckptHash != want {
		return fmt.Errorf("%w：检查点目标哈希 %s，当前目标哈希 %s", ErrGoalChanged, ckptHash, want)
	}
	return nil
}

// ValidateResumeGoal 校验检查点与给定目标是否匹配。
//
// 供 controlplane 在真正提交续跑前拦错（快速失败，避免重启执行器后才发现目标已变）。
func ValidateResumeGoal(ckpt *Checkpoint, goal *optimizer.Goal) error {
	if ckpt == nil {
		return ErrNilCheckpoint
	}
	return validateGoalHash(ckpt.GoalHash, goal)
}

// SetCheckpointStore 注入检查点存储（nil = 不启用检查点与续跑，行为与未引入检查点时一致）。
func (r *Runner) SetCheckpointStore(store CheckpointStore) { r.ckptStore = store }

// SetTaskID 显式声明当前 Runner 执行的任务 ID（检查点按任务归属）。
//
// 未显式设置时回退到 RunSpec.TaskID（controlplane 创建引擎时已填），两者都为空则跳过落库。
func (r *Runner) SetTaskID(id string) { r.taskID = id }

// currentTaskID 返回当前任务 ID（显式声明优先，其次 RunSpec）。
func (r *Runner) currentTaskID() string {
	if id := strings.TrimSpace(r.taskID); id != "" {
		return id
	}
	return strings.TrimSpace(r.spec.TaskID)
}

// ResumeFrom 从检查点恢复内部状态，使下一次 Run 从 Round+1 轮继续。
//
// 可选传入 goal 用于立即校验 GoalHash：不传时只校验检查点自身一致性，由 Run 在拿到
// 目标后再次校验（两条路径都会拒绝目标已变的续跑）。
//
// 校验失败返回 error 且不改动任何内部状态；成功则状态一次性待 Run 消费
// （消费后清空，避免误在后续 Run 上重复生效）。
func (r *Runner) ResumeFrom(ckpt *Checkpoint, goal ...*optimizer.Goal) error {
	if ckpt == nil {
		return ErrNilCheckpoint
	}
	if ckpt.Round < 0 {
		return fmt.Errorf("检查点轮次非法: %d", ckpt.Round)
	}
	if ckpt.TaskID != "" && r.currentTaskID() != "" && ckpt.TaskID != r.currentTaskID() {
		return fmt.Errorf("检查点属于任务 %s，与当前任务 %s 不一致", ckpt.TaskID, r.currentTaskID())
	}
	for _, g := range goal {
		if g == nil {
			continue
		}
		if err := validateGoalHash(ckpt.GoalHash, g); err != nil {
			return err
		}
	}

	evals := make([]*optimizer.EvaluatedCandidate, 0, len(ckpt.Evals))
	tested := make(map[string]bool, len(ckpt.Tested)+len(ckpt.Evals))
	for _, ev := range ckpt.Evals {
		if ev == nil || ev.Candidate == nil || ev.Evaluation == nil {
			continue // 残缺快照直接丢弃：宁可少恢复一条，也不让后续报告 panic
		}
		if ev.Candidate.Config == nil {
			ev.Candidate.Config = map[string]interface{}{}
		}
		if ev.Evaluation.Metrics == nil {
			ev.Evaluation.Metrics = map[string]float64{}
		}
		evals = append(evals, ev)
	}
	for _, key := range ckpt.Tested {
		if k := strings.TrimSpace(key); k != "" {
			tested[k] = true
		}
	}
	// 兜底：历史检查点若没带 tested 列表，用恢复的候选配置重建 key，
	// 保证「已测过的配置不会在续跑时被再测一遍」这条核心语义不丢。
	for _, ev := range evals {
		tested[configKey(ev.Candidate.Config)] = true
	}

	r.resume = &resumeState{
		round:    ckpt.Round,
		goalHash: ckpt.GoalHash,
		evals:    evals,
		tested:   tested,
		baseline: cloneMetrics(ckpt.Baseline),
	}
	return nil
}

// resumeStartRound 返回续跑应从第几轮开始（无续跑状态时从第 1 轮开始）。
//
// 语义：检查点记录的 Round 是「已完成到第几轮」，因此续跑从 Round+1 开始，
// 绝不允许重跑已完成轮次（否则检查点毫无意义）。
func resumeStartRound(st *resumeState) int {
	if st == nil {
		return 1
	}
	return st.round + 1
}

// takeResume 取出并清空待消费的续跑状态（Run 每次只消费一次）。
func (r *Runner) takeResume() *resumeState {
	st := r.resume
	r.resume = nil
	return st
}

// saveCheckpoint 在轮次结束时保存检查点（未注入 CheckpointStore 时 no-op）。
//
// 铁律：保存失败只记日志，绝不让优化任务失败——检查点是加速恢复的手段，不是正确性前提。
func (r *Runner) saveCheckpoint(goal *optimizer.Goal, round int, evals []*optimizer.EvaluatedCandidate,
	tested map[string]bool, baseline map[string]float64) {
	if r.ckptStore == nil {
		return
	}
	taskID := r.currentTaskID()
	if taskID == "" {
		return
	}

	keys := make([]string, 0, len(tested))
	for k := range tested {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	ckpt := &Checkpoint{
		TaskID:   taskID,
		Round:    round,
		Evals:    append([]*optimizer.EvaluatedCandidate(nil), evals...),
		Tested:   keys,
		Baseline: cloneMetrics(baseline),
		GoalHash: GoalHash(goal),
	}

	ctx, cancel := context.WithTimeout(context.Background(), checkpointSaveTimeout)
	defer cancel()
	if err := r.ckptStore.SaveCheckpoint(ctx, ckpt); err != nil {
		log.Printf("警告：任务 %s 第 %d 轮检查点保存失败（不影响优化主流程）: %v", taskID, round, err)
		return
	}
	// Stage 留空：检查点不是状态机跃迁，不应改写任务状态（只作为可回放的过程事件）。
	r.emit("planner", "status", "", round,
		fmt.Sprintf("第 %d 轮检查点已保存（%d 个候选结果），中断后可从此继续", round, len(evals)))
}

// cloneMetrics 拷贝指标 map（检查点与内存状态互不影响）。
func cloneMetrics(in map[string]float64) map[string]float64 {
	if in == nil {
		return nil
	}
	out := make(map[string]float64, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
