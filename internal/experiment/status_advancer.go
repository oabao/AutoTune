package experiment

// 本文件实现 ④ → ③ 的**状态推进器**（backlog N22）。
//
// codex 评审指出：「生产路径未调用 CanTransition」。
// 核实属实 —— `CanTransition` 有实现有测试，但状态由各调用点自行赋值，
// 没有一处保证「不能跳级」。
//
// 后果：状态可以「跳级」（如 CREATED 直接到 COMPLETED），
// 而跳级意味着某些阶段从未执行 —— 报告上却看不出。

import (
	"fmt"
)

// 本文件覆盖 backlog N22：状态机必须接入生产状态推进。
//
// codex 评审指出：「现有证据明确指出生产路径未调用 CanTransition」。
// 核实属实 —— `CanTransition` 有实现有测试，但生产上没人用它推进
// 实验状态；状态由各调用点自行赋值（或根本不赋值）。
//
// 后果：状态可以「跳级」（如 CREATED 直接到 COMPLETED），
// 而跳级意味着某些阶段从未执行 —— 报告上却看不出。
//
// 本文件补的是「节点 → 状态」的映射 + 受保护的状态推进器：
// 每次推进都过 CanTransition，非法迁移当场报错。

// StatusForNode 给出「某节点开始执行」时应处的状态。
//
// 映射依据 23 节点的语义分组（与 phase-4-consensus §2.1 一致）：
//
//	节点 1         → VALIDATING   （输入校验 = 验证阶段）
//	节点 2         → QUEUED       （快照 = 开始占资源，需排队）
//	节点 4/5       → PREPARING    （输入/物化 = 准备阶段）
//	节点 6         → BUILDING
//	节点 7/8/9     → TESTING      （配置/部署/就绪 = 试运行阶段）
//	节点 10        → WARMING_UP
//	节点 11        → BENCHMARKING
//	节点 12        → COLLECTING
//	节点 13/14/15/16 → AGGREGATING（对账/正确性/工作点/补采样判定）
//	节点 3/17~23   → 不改变状态（前置检查与收尾，不构成独立阶段）
//
// 刻意不让每个节点都有独立状态：18 个状态对应**阶段**，不是节点。
// 一节点一状态会让状态集合与节点集合同步演化，而状态是给控制面
// 做投影用的（6 态），粒度再细也投影不出来。
func StatusForNode(code NodeCode) (ExperimentStatus, bool) {
	switch code {
	case NodeValidateInput:
		return ExperimentValidating, true
	case NodeCreateSnapshot:
		// 快照是第一个「真正开始占用资源」的节点：入队后才轮得到它。
		//
		// 为什么 QUEUED 必须单独占一格：迁移表是
		// VALIDATING → QUEUED → PREPARING，跳过 QUEUED 就是跳级。
		// 「入队」在语义上也是真实的：多实验并行时，
		// 快照这一步要等调度空位。
		return ExperimentQueued, true
	case NodePrepareInputs, NodeMaterializeCandidate:
		return ExperimentPreparing, true
	case NodeBuildOrFetchArtifact:
		return ExperimentBuilding, true
	case NodeApplyRuntimeChange, NodeDeployComponents, NodeProjectReadiness:
		return ExperimentTesting, true
	case NodeWarmup:
		return ExperimentWarmingUp, true
	case NodeRunWorkload:
		return ExperimentBenchmarking, true
	case NodeCollectMetrics:
		return ExperimentCollecting, true
	case NodeReconcileDependencies, NodeVerifyCorrectness, NodeCheckWorkPoint, NodeRepeatOrSupplement:
		return ExperimentAggregating, true
	}
	// 节点 3（preflight）与 17~23：不推进阶段状态
	return "", false
}

// StatusAdvancer 把状态推进集中在**一处**，每次推进都过 CanTransition。
//
// 为什么不让各节点自己赋值：那样「谁能改成什么」散落在 23 处，
// 而状态机的不变量（终态无出边、不能跳级）没有任何一处保证。
type StatusAdvancer struct {
	current ExperimentStatus
	changes []StatusChange
}

// StatusChange 是一次状态推进的记录（供审计）。
type StatusChange struct {
	From   ExperimentStatus
	To     ExperimentStatus
	// Trigger 是触发推进的节点（空表示非节点触发）。
	Trigger NodeCode
}

// NewStatusAdvancer 从 CREATED 开始。
func NewStatusAdvancer() *StatusAdvancer {
	return &StatusAdvancer{current: ExperimentCreated}
}

// Current 返回当前状态。
func (a *StatusAdvancer) Current() ExperimentStatus {
	if a == nil {
		return ExperimentCreated
	}
	return a.current
}

// Advance 推进到目标状态，非法迁移返回错误。
//
// 幂等：目标与当前相同视为成功且不记变更 —— 多个节点映射到
// 同一状态（如 2/4/5 都到 PREPARING）是正常的，不该报错。
func (a *StatusAdvancer) Advance(to ExperimentStatus, trigger NodeCode) error {
	if a == nil {
		return nil
	}
	if to == "" {
		return nil
	}
	if a.current == to {
		return nil
	}
	if !CanTransition(a.current, to) {
		return fmt.Errorf("非法状态迁移 %s → %s（触发节点 %s）：跳级会让某些阶段从未执行",
			a.current, to, trigger)
	}
	a.changes = append(a.changes, StatusChange{From: a.current, To: to, Trigger: trigger})
	a.current = to
	return nil
}

// AdvanceForNode 按节点推进；节点不映射状态时什么都不做。
func (a *StatusAdvancer) AdvanceForNode(code NodeCode) error {
	to, ok := StatusForNode(code)
	if !ok {
		return nil
	}
	return a.Advance(to, code)
}

// Changes 返回全部推进记录（审计用）。
func (a *StatusAdvancer) Changes() []StatusChange {
	if a == nil {
		return nil
	}
	out := make([]StatusChange, len(a.changes))
	copy(out, a.changes)
	return out
}
