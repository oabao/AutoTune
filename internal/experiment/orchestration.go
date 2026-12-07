package experiment

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// 本文件实现 ④ 的**统一编排契约**：23 节点的标识、执行上下文与状态。
//
// 依据：codex 第二阶段评审的意见（关键路线调整）
//
//	「不能等到 ④-8 才补编排器；那会把各阶段函数之间隐含的
//	  生命周期问题集中暴露。应在 ④-5b 之前先做编排器契约，
//	  在 ④-5d 前完成第一版实现。」
//
// 为什么必须先有契约——
//
//	当前已有 5 个独立的「阶段函数」（快照/构建/回滚/部署/预热），
//	它们各自有输入输出，但**没有任何东西强制它们的顺序、
//	失败转移与清理保证**。直接往下堆功能会有三个后果：
//
//	  · 每个函数签名各自演化，最后不得不加一层适配器把这些差异抹平
//	  · 「哪个阶段失败了要不要清理」这类问题在每个调用点重复决定
//	  · 23 节点的落库记录缺少统一的状态机，无法回答「这一轮走到哪了」
//
// 本文件只定义**契约**，不含执行逻辑 —— 执行由编排器（下一 PR）实现。

// NodeCode 是 ④ 的 23 个节点标识。
//
// 取值固定（与 `experiment_node_runs.node_code` 的唯一键对应）：
// 改了就是数据不兼容，且历史记录无法与当前代码对齐。
type NodeCode string

const (
	NodeValidateInput          NodeCode = "validate_input"
	NodeCreateSnapshot         NodeCode = "create_snapshot"
	NodePreflight              NodeCode = "preflight"
	NodePrepareInputs          NodeCode = "prepare_inputs"
	NodeMaterializeCandidate   NodeCode = "materialize_candidate"
	NodeBuildOrFetchArtifact   NodeCode = "build_or_fetch_artifact"
	NodeApplyRuntimeChange     NodeCode = "apply_runtime_change"
	NodeDeployComponents       NodeCode = "deploy_components"
	// NodeProjectReadiness 把**部署阶段已算好**的就绪结论投影成节点状态。
	//
	// # 为什么名字是 ProjectReadiness 而不是 CheckReady（F5）
	//
	// 旧名 `NodeCheckReady`（代码 `check_ready`）会让人以为这一步**执行就绪检查**，
	// 而它根本不检查：`DeployAndWait` 在 LONG_RUNNING 轮询里已经完成了探测，
	// 本节点只读 `DeployOutput.Ready` 并映射成 PASSED / FAILED / SKIPPED。
	//
	// 这个差别不是措辞洁癖：读旧名的人会去找「就绪探测的实现在哪」，
	// 找到的却是一段 switch —— 然后怀疑实现残缺，或者更糟，在别处**再实现一遍**
	// 探测，于是「谁来判就绪」变成两处，结论随调用顺序漂移。
	//
	// # 机器码保持 "check_ready" 不变
	//
	// 它出现在已落库的报告与事件流里。改码会让历史工件与新代码对不上，
	// 而这条改动的目的只是让**读代码的人**不被误导 —— 机器码不是给人读的。
	NodeProjectReadiness NodeCode = "check_ready"
	NodeWarmup                 NodeCode = "warmup"
	NodeRunWorkload            NodeCode = "run_workload"
	NodeCollectMetrics         NodeCode = "collect_metrics"
	NodeReconcileDependencies  NodeCode = "reconcile_dependencies"
	NodeVerifyCorrectness      NodeCode = "verify_correctness"
	NodeCheckWorkPoint         NodeCode = "check_work_point"
	NodeRepeatOrSupplement     NodeCode = "repeat_or_supplement"
	NodeGenerateConclusion     NodeCode = "generate_conclusion"
	NodeCreateRetryIdentity    NodeCode = "create_retry_identity"
	NodeAbandonCandidate       NodeCode = "abandon_candidate_if_exhausted"
	NodeCleanupAndRestore      NodeCode = "cleanup_and_restore"
	NodeVerifyRollback         NodeCode = "verify_rollback"
	NodePersistEvidence        NodeCode = "persist_evidence"
	NodeSubmitToCandidateMgr   NodeCode = "submit_to_candidate_manager"
)

// AllNodeCodes 返回 23 个节点标识（按执行顺序）。
//
// 顺序固定，不来自 map 遍历 —— map 遍历顺序随机会让
// 「节点列表」在界面上每次刷新都变，也让人没法对账。
func AllNodeCodes() []NodeCode {
	return []NodeCode{
		NodeValidateInput, NodeCreateSnapshot, NodePreflight, NodePrepareInputs,
		NodeMaterializeCandidate, NodeBuildOrFetchArtifact, NodeApplyRuntimeChange,
		NodeDeployComponents, NodeProjectReadiness, NodeWarmup, NodeRunWorkload,
		NodeCollectMetrics, NodeReconcileDependencies, NodeVerifyCorrectness,
		NodeCheckWorkPoint, NodeRepeatOrSupplement, NodeGenerateConclusion,
		NodeCreateRetryIdentity, NodeAbandonCandidate, NodeCleanupAndRestore,
		NodeVerifyRollback, NodePersistEvidence, NodeSubmitToCandidateMgr,
	}
}

// NodeCodeSeq 返回节点在流水线中的序号（1-based）；未知返回 0。
func NodeCodeSeq(c NodeCode) int {
	for i, code := range AllNodeCodes() {
		if code == c {
			return i + 1
		}
	}
	return 0
}

// NodeStatus 是单个节点的执行状态。
type NodeStatus string

const (
	// NodePending 表示尚未执行。
	NodePending NodeStatus = "PENDING"
	// NodeRunning 表示执行中。
	NodeRunning NodeStatus = "RUNNING"
	// NodePassed 表示执行成功。
	NodePassed NodeStatus = "PASSED"
	// NodeFailed 表示执行失败（非可跳过）。
	NodeFailed NodeStatus = "FAILED"
	// NodeSkipped 表示按条件跳过（如无依赖时跳过对账）。
	//
	// 与 PASSED 必须区分：报告里「对账通过」与「没做对账」
	// 是两件事，混在一起会让审计以为真的对过账。
	NodeSkipped NodeStatus = "SKIPPED"
	// NodeBlocked 表示因前置条件不满足而无法执行。
	NodeBlocked NodeStatus = "BLOCKED"
)

// IsTerminal 判断节点是否已终止。
func (s NodeStatus) IsTerminal() bool {
	switch s {
	case NodePassed, NodeFailed, NodeSkipped, NodeBlocked:
		return true
	}
	return false
}

// IsSuccess 判断节点是否算「走过去了」（含 SKIPPED）。
//
// SKIPPED 算走过去：条件性节点（预热/对账）跳过不代表失败。
// 但**调用方必须能看到它是 SKIPPED** —— 所以本方法叫 IsSuccess
// 而不是 IsPassed，避免被误读成「真的执行并通过了」。
func (s NodeStatus) IsSuccess() bool {
	return s == NodePassed || s == NodeSkipped
}

// AttemptContext 是一次实验尝试的编排上下文。
//
// 核心职责：**把「这次尝试」的所有可变状态收在一处**，
// 让 23 个节点共享同一份进度与句柄，而不是各自传参。
//
// 为什么叫 Attempt 而不是 Experiment：
// 一次实验（Experiment）可以有多次尝试（C1 / C1-R1 / C1-R2）。
// 每次尝试独立跑 23 节点、独立落一份节点记录 —— 这是重试语义的基础。
type AttemptContext struct {
	// 身份
	ExperimentID string
	CandidateID  string
	LogicalID    string
	RetryNo      int
	// SnapshotHash 是 ④-4a 物化的快照 hash。
	SnapshotHash string
	// ContractHash 是 v2 契约 hash（④-2）。
	ContractHash string
	// EnvFingerprint 是环境指纹。
	EnvFingerprint string
	// DatasetVersionHash 是数据版本 hash。
	DatasetVersionHash string

	// Policy 是本次尝试的策略。
	Policy AttemptPolicy

	// 进度
	states  map[NodeCode]NodeStatus
	details map[NodeCode]NodeResult

	// 清理句柄
	//
	// 关键：**部署成功的句柄必须留在上下文里**。
	// 若只在某个函数的局部变量里，成功路径就没有人能清理它 ——
	// 进程一直跑着（codex 评审指出的真实泄漏）。
	cleanups []CleanupFunc

	// execCount 是各节点的**实际执行次数**（回跳会重复执行同一节点）。
	//
	// 为什么要单独统计：State() 只看最终状态 —— 回跳后目标节点
	// 被重置为 PENDING 再跑一遍，State 只反映最后一次。
	// 「这个节点跑了几次」只能靠计数器回答。
	execCount map[NodeCode]int

	// qualifications 是「成功了但资格受限」的记录。
	//
	// 依据 codex 评审 B2：节点 13 在依赖漂移时返回 PASSED +
	// DEPENDENCY_DRIFTED，但成功分支只看 status，机器码留在
	// NodeResult 里 —— 上层拿不到「这次实验条件漂移了」。
	//
	// 限定条件必须提到 Attempt 层，才能进入证据与报告。
	qualifications []Qualification

	// 是否已清理（幂等）
	cleaned bool

	// ctx 是本次尝试的上下文（用于取消检查与清理超时）。
	//
	// 可为 nil（旧调用方），此时视为「永不取消」。
	ctx context.Context
	// cleanupTimeout 是单个清理动作的超时上限。
	//
	// 为什么必须有上限（codex 评审）：清理闭包若用无限期的
	// context.Background()，Stop/rollback 卡住时 RunPipeline
	// 会永久阻塞 —— 表现为「实验卡死」，且没有任何超时错误。
	//
	// 0 表示用 DefaultCleanupTimeout。
	cleanupTimeout time.Duration

	// jumpBudget 是回跳预算（backlog N10）。
	//
	// 为什么挂在上下文上而不是作为 RunPipelineWithTransitions 的
	// 外部参数：外部参数**不随 Attempt 持久化**。进程重启/断点恢复后
	// 调用方重新 NewJumpBudget —— 预算归零，一个永远补不够样本的
	// 候选可以无限回跳。而「无限回跳」正是预算要防的那件事。
	jumpBudget *JumpBudget

	// statusAdvancer 把节点推进到阶段状态（N22）。
	//
	// 可为 nil（旧调用点）：此时不推进状态，行为与之前一致。
	// 但**生产路径必须配它** —— 否则状态机只是装饰，
	// 状态由各调用点自行赋值，跳级无人阻止。
	statusAdvancer *StatusAdvancer
}

// DefaultCleanupTimeout 是单个清理动作的默认超时。
//
// 取 30s：停止进程 + 恢复配置通常远低于此；超时意味着
// 「清理本身出问题了」，此时继续等只是让整个实验卡住。
const DefaultCleanupTimeout = 30 * time.Second

// Qualification 是一条「成功了但资格受限」的记录。
//
// 与失败区分：失败决定「这次实验作不作废」，限定决定
// 「跑出来的结论能不能直接用」。
type Qualification struct {
	// Node 是产生该限定的节点。
	Node NodeCode
	// Code 是稳定机器码（如 DEPENDENCY_DRIFTED）。
	Code string
	// Reason 是给人看的说明。
	Reason string
}

// JumpBudget 返回本次尝试的回跳预算（首次访问时惰性创建）。
//
// 惰性创建而不是在 NewAttemptContext 里建：NewAttemptContext
// 有多个调用点（含测试与恢复路径），在那里建会让「恢复一个已有
// 预算的 Attempt」变成「新建一个满额预算」—— 正是要避免的。
//
// 同一 AttemptContext 反复取返回**同一个对象**，保证计数一致。
func (c *AttemptContext) JumpBudget() *JumpBudget {
	if c == nil {
		return nil
	}
	if c.jumpBudget == nil {
		c.jumpBudget = NewJumpBudget(DefaultMaxJumps)
	}
	return c.jumpBudget
}

// SetJumpBudget 替换回跳预算（恢复路径用）。
//
// 恢复时必须用它把持久化下来的计数装回来，而不是让它惰性创建
// 一个满额的。传 nil 表示「不允许回跳」（保守方向）。
func (c *AttemptContext) SetJumpBudget(b *JumpBudget) {
	if c == nil {
		return
	}
	c.jumpBudget = b
}

// SetStatusAdvancer 装配状态推进器（nil 表示不推进）。
func (c *AttemptContext) SetStatusAdvancer(a *StatusAdvancer) {
	if c == nil {
		return
	}
	c.statusAdvancer = a
}

// StatusAdvancer 返回当前推进器（可能为 nil）。
func (c *AttemptContext) StatusAdvancer() *StatusAdvancer {
	if c == nil {
		return nil
	}
	return c.statusAdvancer
}

// IncExecCount 记录一次节点执行（由编排器在每次执行前调用）。
func (c *AttemptContext) IncExecCount(code NodeCode) {
	if c == nil {
		return
	}
	if c.execCount == nil {
		c.execCount = make(map[NodeCode]int)
	}
	c.execCount[code]++
}

// ExecCount 返回某节点的执行次数。
//
// 回跳的唯一可靠证据：State 会因重置而看不出重跑，
// 而调用次数是单调递增的。
func (c *AttemptContext) ExecCount(code NodeCode) int {
	if c == nil {
		return 0
	}
	return c.execCount[code]
}

// AddQualification 记录一条限定。
//
// 幂等：同一节点同一码只记一次 —— 回跳会重复经过某节点，
// 重复记录会让报告看起来像「漂移了很多次」。
func (c *AttemptContext) AddQualification(q Qualification) {
	if c == nil || q.Code == "" {
		return
	}
	for _, ex := range c.qualifications {
		if ex.Node == q.Node && ex.Code == q.Code {
			return
		}
	}
	c.qualifications = append(c.qualifications, q)
}

// Qualifications 返回限定条件（副本）。
func (c *AttemptContext) Qualifications() []Qualification {
	if c == nil {
		return nil
	}
	out := make([]Qualification, len(c.qualifications))
	copy(out, c.qualifications)
	return out
}

// HasQualification 判断是否存在某机器码的限定。
func (c *AttemptContext) HasQualification(code string) bool {
	if c == nil {
		return false
	}
	for _, q := range c.qualifications {
		if q.Code == code {
			return true
		}
	}
	return false
}

// NodeResult 是单个节点的执行结果。
type NodeResult struct {
	Code   NodeCode
	Status NodeStatus
	// Output 是节点产物（供后续节点读取，序列化后落库）。
	Output any
	// ErrorCode 是稳定机器码。
	ErrorCode string
	// Reason 是给人看的中文原因。
	Reason string
	// DurationMs 是节点耗时。
	DurationMs int64
}

// CleanupFunc 是清理动作。
//
// 返回错误表示清理失败 —— 调用方**必须**把它记录下来，
// 不能像历史代码那样「只写日志」。
type CleanupFunc func(ctx any) error

// AttemptPolicy 是一次尝试的策略集合。
type AttemptPolicy struct {
	// RequiresBaseline 表示本次实验是否需要性能基线。
	RequiresBaseline bool
	// WarmupPolicy 是预热失败策略。
	WarmupPolicy string
	// ReconcileRequired 表示是否需要依赖对账（无外部依赖时为 false）。
	ReconcileRequired bool
}

// NewAttemptContext 创建编排上下文。
//
// 会校验 23 个节点的状态都初始化成 PENDING ——
// 未初始化的状态在读取时会被当成「未执行」，而
// 「未执行」与「还没轮到」是两件事。
func NewAttemptContext(experimentID, candidateID, logicalID string, retryNo int) (*AttemptContext, error) {
	if experimentID == "" {
		return nil, fmt.Errorf("缺 ExperimentID")
	}
	if candidateID == "" {
		return nil, fmt.Errorf("缺 CandidateID")
	}
	if logicalID == "" {
		return nil, fmt.Errorf("缺 LogicalID：重试必须沿用父候选的逻辑身份")
	}
	if retryNo < 0 {
		return nil, fmt.Errorf("RetryNo 不能为负，实际 %d", retryNo)
	}

	ctx := &AttemptContext{
		ExperimentID: experimentID,
		CandidateID:  candidateID,
		LogicalID:    logicalID,
		RetryNo:      retryNo,
		states:       make(map[NodeCode]NodeStatus, len(AllNodeCodes())),
		details:      make(map[NodeCode]NodeResult, len(AllNodeCodes())),
	}
	for _, c := range AllNodeCodes() {
		ctx.states[c] = NodePending
	}
	return ctx, nil
}

// WithContext 绑定上下文，供编排器做取消检查。
//
// 为什么不在 NewAttemptContext 里要求传 ctx：
// 既有调用方（测试、恢复流程）已有自己的上下文语义，
// 强制传入会波及无关代码。绑定是可选增强。
func (c *AttemptContext) WithContext(ctx context.Context) *AttemptContext {
	if c == nil {
		return c
	}
	c.ctx = ctx
	return c
}

// Canceled 报告上下文是否已取消。
//
// 未绑定上下文时返回 false（视为永不取消）——
// 这与「绑定了一个未取消的 context」在行为上一致，
// 不会让旧调用方突然全部被取消。
func (c *AttemptContext) Canceled() bool {
	if c == nil || c.ctx == nil {
		return false
	}
	return c.ctx.Err() != nil
}

// CleanupContext 返回一个**独立于业务上下文**、但有超时的清理上下文。
//
// 独立于业务上下文：请求 ctx 可能已经超时/取消，而清理不能
// 因为业务取消而被跳过 —— 那会让资源永久残留。
//
// 有超时：无限期等待会让清理卡死拖住整个实验。
//
// 调用方必须调用返回的 cancel。
func (c *AttemptContext) CleanupContext() (context.Context, context.CancelFunc) {
	timeout := DefaultCleanupTimeout
	if c != nil && c.cleanupTimeout > 0 {
		timeout = c.cleanupTimeout
	}
	return context.WithTimeout(context.Background(), timeout)
}

// SetCleanupTimeout 设置清理超时（供测试压缩等待时间）。
func (c *AttemptContext) SetCleanupTimeout(d time.Duration) {
	if c == nil {
		return
	}
	c.cleanupTimeout = d
}

// Context 返回绑定的上下文（可能为 nil）。
func (c *AttemptContext) Context() context.Context {
	if c == nil {
		return nil
	}
	return c.ctx
}

// RegisterCleanup 注册清理动作。
//
// 部署成功后**必须**调它把 Stop 注册进来，否则成功路径没人清理
// —— 这是资源泄漏的直接来源。
func (c *AttemptContext) RegisterCleanup(fn CleanupFunc) {
	if fn == nil {
		return
	}
	c.cleanups = append(c.cleanups, fn)
}

// CleanupCount 返回已注册的清理动作数（供测试与审计）。
func (c *AttemptContext) CleanupCount() int {
	if c == nil {
		return 0
	}
	return len(c.cleanups)
}

// RunCleanups 按**逆序**执行清理。
//
// 逆序是必须的：部署顺序是「依赖先、应用后」，清理必须反过来
// （先停应用、再停依赖）。正序清理会让应用进程在依赖已停的
// 状态下被停止，产生无意义的错误日志。
//
// 幂等：重复调用只执行一次。
//
// 返回所有清理错误（用 errors.Join 合并）：单个失败不能中断其余清理，
// 否则一个无关紧要的清理失败会让真正需要清理的资源被漏掉。
func (c *AttemptContext) RunCleanups(ctx any) error {
	if c == nil {
		return nil
	}
	if c.cleaned {
		return nil
	}
	c.cleaned = true

	var errs []error
	for i := len(c.cleanups) - 1; i >= 0; i-- {
		if err := c.cleanups[i](ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return joinErrors(errs)
}

// joinErrors 合并多个错误（Go 1.20+ 的 errors.Join 语义）。
func joinErrors(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}
	msgs := make([]string, 0, len(errs))
	for _, e := range errs {
		msgs = append(msgs, e.Error())
	}
	return fmt.Errorf("%d 个清理动作失败：%s", len(errs), strings.Join(msgs, "；"))
}

// State 读取节点状态。
func (c *AttemptContext) State(code NodeCode) NodeStatus {
	if c == nil || c.states == nil {
		return NodePending
	}
	if s, ok := c.states[code]; ok {
		return s
	}
	return NodePending
}

// Result 读取节点结果。
func (c *AttemptContext) Result(code NodeCode) (NodeResult, bool) {
	if c == nil || c.details == nil {
		return NodeResult{}, false
	}
	r, ok := c.details[code]
	return r, ok
}

// RecordResult 记录节点结果。
//
// 拒绝把已终态的节点改回非终态 —— 那会让「这一轮走到哪了」
// 反复变化，而恢复时无法确定从哪个节点继续。
func (c *AttemptContext) RecordResult(r NodeResult) error {
	if c == nil {
		return fmt.Errorf("上下文为空")
	}
	if NodeCodeSeq(r.Code) == 0 {
		return fmt.Errorf("未知节点 %q", r.Code)
	}
	if cur := c.State(r.Code); cur.IsTerminal() {
		return fmt.Errorf("节点 %s 已是终态 %s，不得重复记录（会把恢复进度搞乱）", r.Code, cur)
	}
	c.states[r.Code] = r.Status
	c.details[r.Code] = r
	return nil
}

// NextNode 返回下一个待执行节点；全部终结时返回空串。
//
// 顺序即 AllNodeCodes 的顺序 —— 编排器按它推进，
// 不自己维护「下一步该做什么」的状态（那份状态会与节点状态脱节）。
func (c *AttemptContext) NextNode() NodeCode {
	for _, code := range AllNodeCodes() {
		if !c.State(code).IsTerminal() {
			return code
		}
	}
	return ""
}

// FailedNode 返回第一个失败/阻断的节点；没有则返回空串。
//
// 「第一个」而不是「任意一个」：排障要从最早的失败看起，
// 后面的失败往往是前一个的连锁反应。
func (c *AttemptContext) FailedNode() NodeCode {
	for _, code := range AllNodeCodes() {
		s := c.State(code)
		if s == NodeFailed || s == NodeBlocked {
			return code
		}
	}
	return ""
}

// Progress 返回已完成节点数 / 总数。
func (c *AttemptContext) Progress() (done, total int) {
	total = len(AllNodeCodes())
	for _, code := range AllNodeCodes() {
		if c.State(code).IsTerminal() {
			done++
		}
	}
	return done, total
}

// AllResults 按节点序号返回已记录的节点结果。
//
// 只返回**已记录**的（未执行的节点不在其中）——
// 返回 23 个「PENDING 占位」会让调用方以为它们真的存在过。
//
// 顺序固定为 AllNodeCodes 的顺序，不来自 map 遍历：
// map 遍历顺序随机会让「结论里的节点列表」每次生成都不同，
// 落库后无法对账。
func (c *AttemptContext) AllResults() []NodeResult {
	if c == nil || c.details == nil {
		return nil
	}
	out := make([]NodeResult, 0, len(c.details))
	for _, code := range AllNodeCodes() {
		if r, ok := c.details[code]; ok {
			out = append(out, r)
		}
	}
	return out
}
