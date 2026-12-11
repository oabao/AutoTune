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

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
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
	FrozenContract *adapter.FrozenContract         `json:"frozen_contract,omitempty"`
	TaskID         string                          `json:"task_id"`
	Round          int                             `json:"round"`
	Evals          []*optimizer.EvaluatedCandidate `json:"evals"`
	Tested         []string                        `json:"tested"`
	Baseline       map[string]float64              `json:"baseline"`
	// BaselineStats 是基线各指标的**采样分布**（均值之外的 Mean/StdDev/Values）。
	//
	// 为什么必须持久化：统计显著判定（D02 §9.4）是双样本检验，只有基线均值做不了 ——
	// 续跑若丢掉分布，续跑后的每个候选都会因为「基线样本不足」被判 PROMISING，
	// 而报告表面完全正常（有基线指标、有分类），用户只会觉得「续跑后判定变差了」。
	// 旧检查点没有该字段 ⇒ 为空，Run 会显式告警而不是静默降级。
	BaselineStats map[string]benchmark.MetricStats `json:"baseline_stats,omitempty"`
	GoalHash      string                           `json:"goal_hash"`
	// ConfigHash 是检查点记录时「程序原始配置」的哈希（见 ConfigHash 函数）。
	//
	// 为什么除 GoalHash 之外还要它：Baseline 是在**当时的程序配置**下测出来的。
	// 如果任务中断期间程序配置被改过（改 workers / 换镜像 / 调超时），续跑沿用旧 baseline
	// 去比新候选的指标，回归判定（统计显著 + 最小实际效应）与改善率全部失真 —— 而事件流只会显示
	// 「从检查点续跑：已恢复第 N 轮的 M 个候选结果」，看起来完全正常。
	// 空哈希视为「历史检查点未记录」，放行（与 GoalHash 同一兼容策略）。
	ConfigHash string `json:"config_hash,omitempty"`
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
	// configHash 是检查点记录时程序原始配置的哈希；Run 在复用 baseline 之前用它校验配置没变。
	configHash string
	evals      []*optimizer.EvaluatedCandidate
	tested     map[string]bool
	baseline   map[string]float64
	// baselineStats 是基线的每指标采样分布（统计显著判定要用；旧检查点可能为空）。
	baselineStats map[string]benchmark.MetricStats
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

// ConfigHash 计算「程序原始配置」的稳定哈希（用于续跑时校验配置没变）。
//
// # 为什么需要（与 GoalHash 并列的第二个前提）
//
// 检查点里的 Baseline 是在**当时的程序配置**下测出来的。续跑时如果程序配置已经变了
// （改了 workers / 换了镜像 / 调了超时 / 加了环境变量），就会出现：
//
//	baseline ← 旧配置测的
//	新候选   ← 新配置测的
//
// 两者的差里混进了「配置变化」这一项，而 Evaluator 会把它当成「优化的收益」。
// 回归判定（统计显著 + 最小实际效应）与改善率全部失真，且事件流只显示「从检查点续跑：已恢复
// 第 N 轮的 M 个候选结果」，看起来完全正常 —— 又一个「指标有数、结论有、没人知道是错的」。
//
// 「稳定」的含义与 GoalHash 一致：与 map 遍历顺序无关（JSON 编码对 key 排序）、
// 与数值表示无关（int(4) 与 float64(4) 归一成同一个 JSON 数字）。
func ConfigHash(cfg map[string]interface{}) string {
	// 复用 adapter 侧已经处理过「int 4 vs float64 4」归一化的 JSON 口径：
	// 配置从 DB 读出来是 float64，从代码写进去可能是 int，不归一会把同一份配置算成两个哈希。
	canonical := adapter.CanonicalConfigJSON(cfg)
	b, err := json.Marshal(struct {
		Config string `json:"config"`
	}{canonical})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ErrConfigChanged 表示检查点记录的程序配置与当前配置不一致。
var ErrConfigChanged = errors.New("程序配置已变更，检查点不能复用")

// validateConfigHash 校验检查点记录的配置哈希与当前配置是否一致（空哈希视为「未记录」，放行）。
func validateConfigHash(ckptHash string, cfg map[string]interface{}) error {
	if strings.TrimSpace(ckptHash) == "" {
		return nil
	}
	want := ConfigHash(cfg)
	if ckptHash != want {
		return fmt.Errorf("%w：检查点配置哈希 %s，当前配置哈希 %s（基线是在旧配置下测的，继续用会让收益失真）",
			ErrConfigChanged, ckptHash, want)
	}
	return nil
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

// ContractSnapshot restores historical checkpoints under the undeclared L1 ceiling.
func (ckpt *Checkpoint) ContractSnapshot() adapter.FrozenContract {
	if ckpt.FrozenContract == nil {
		return adapter.TaskContract(nil)
	}
	return ckpt.FrozenContract.Clone()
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

	frozen := ckpt.ContractSnapshot()
	if err := frozen.CheckVerification(); err != nil {
		return err
	}
	if r.contract.VerificationHash != "" && r.contract.VerificationHash != frozen.VerificationHash {
		return fmt.Errorf("checkpoint verification hash differs from task")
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

	r.contract = frozen
	r.resume = &resumeState{
		round:         ckpt.Round,
		goalHash:      ckpt.GoalHash,
		configHash:    ckpt.ConfigHash,
		evals:         evals,
		tested:        tested,
		baseline:      cloneMetrics(ckpt.Baseline),
		baselineStats: cloneMetricStats(ckpt.BaselineStats),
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
	tested map[string]bool, baseline map[string]float64, baselineStats map[string]benchmark.MetricStats,
	baselineConfig map[string]interface{}) {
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

	frozen := r.contract.Clone()
	ckpt := &Checkpoint{
		FrozenContract: &frozen,
		TaskID:         taskID,
		Round:          round,
		Evals:          append([]*optimizer.EvaluatedCandidate(nil), evals...),
		Tested:         keys,
		Baseline:       cloneMetrics(baseline),
		BaselineStats:  cloneMetricStats(baselineStats),
		GoalHash:       GoalHash(goal),
		// 记录「测出这个 Baseline 时程序是什么配置」：续跑时据此拒绝配置已变的复用。
		ConfigHash: ConfigHash(baselineConfig),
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

// cloneMetricStats 深拷贝每指标统计量（Values 切片必须复制：检查点与内存共用底层
// 数组时，后续任何一方的追加/排序都会悄悄改写另一方的历史数据）。
func cloneMetricStats(in map[string]benchmark.MetricStats) map[string]benchmark.MetricStats {
	if in == nil {
		return nil
	}
	out := make(map[string]benchmark.MetricStats, len(in))
	for k, v := range in {
		if len(v.Values) > 0 {
			v.Values = append([]float64(nil), v.Values...)
		}
		out[k] = v
	}
	return out
}
