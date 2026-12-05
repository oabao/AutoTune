package controlplane

import (
	"rsi-platform/internal/experiment"
)

// 本文件实现 ④ → ③ 的状态投影（backlog F9）。
//
// 依据 docs/design/phase-4-consensus.md §2.2：
//
//	④ ExperimentStatus（18 态，执行事实）
//	        ↓ ProjectExperimentStatus()
//	③ DispatchState（6 态，控制面投影）
//
// 三层状态**不合并，只做投影**。④ 的 18 态描述"执行到了哪一步"，
// ③ 的 6 态描述"控制面该认为这次实验成不成"。合并会让
// 「执行细节」与「对候选的结论」互相污染。

// SuccessFacts 是判定「实验真的成功」所需的四项事实。
//
// 设计约束（§2.2 关键约束）：SUCCEEDED 的定义是
// **指标存在 + 正确性通过 + 回滚成功 + 核验通过** 四项同时成立。
//
// 为什么必须四项齐备而不能只看指标：
//
//	「实验跑完了、有数字」与「这次实验的结论可信」是两件事。
//	缺正确性 ⇒ 不知道候选有没有改变程序行为；
//	缺回滚   ⇒ 环境是脏的，那份数字对应的环境无从确认。
//	只要少一项就投影成 SUCCEEDED，就会造成
//	「控制面已成功 → 评价层已采纳 → 执行面又失败」的**不可逆错账**
//	（不可逆是因为候选已被记为改进）。
type SuccessFacts struct {
	HasMetrics        bool
	CorrectnessPassed bool
	RollbackSucceeded bool
	RollbackVerified  bool
}

// ProjectExperimentStatus 把 ④ 的执行状态投影为 ③ 的派发状态。
//
// 第二个返回值 known 表示该状态是否被识别。**刻意不提供 default 兜底**：
//
//	default 会让新增状态时自动获得某个投影。而投影决定
//	「控制面认为这次实验成不成功」—— 新状态若静默落到 SUCCEEDED，
//	就是上面说的不可逆错账。宁可让调用方显式处理 unknown。
//
// 映射表（顺序无关，逐项显式）：
//
//	CREATED / QUEUED                          → PENDING
//	VALIDATING / PREPARING / BUILDING /
//	TESTING / WARMING_UP / BENCHMARKING /
//	COLLECTING / AGGREGATING                  → RUNNING
//	COMPLETED                                 → SUCCEEDED
//	CANCELLED                                 → CANCELLED
//	FAILED / TIMEOUT / RESOURCE_EXCEEDED /
//	ENVIRONMENT_INVALID /
//	INFRASTRUCTURE_INVALID / ROLLBACK_FAILED  → FAILED
//
// 注意 ROLLBACK_FAILED → FAILED 之后，③ 必须从结果载荷读取细分原因
// （FailureReason = "ROLLBACK_FAILED"），不能只靠 DispatchState 区分 ——
// 否则「回滚失败」与「候选本身不达标」在控制面看起来一样。
func ProjectExperimentStatus(s experiment.ExperimentStatus) (DispatchState, bool) {
	switch s {
	// 未开始
	case experiment.ExperimentCreated, experiment.ExperimentQueued:
		return DispatchPending, true

	// 进行中（每一个都必须显式列出，不用「其余都算 RUNNING」）
	case experiment.ExperimentValidating,
		experiment.ExperimentPreparing,
		experiment.ExperimentBuilding,
		experiment.ExperimentTesting,
		experiment.ExperimentWarmingUp,
		experiment.ExperimentBenchmarking,
		experiment.ExperimentCollecting,
		experiment.ExperimentAggregating:
		return DispatchRunning, true

	// 正常结束
	case experiment.ExperimentCompleted:
		return DispatchSucceeded, true

	// 取消是独立的终态，不与失败合并：
	// 「用户主动停」与「跑坏了」在审计上必须分开。
	case experiment.ExperimentCancelled:
		return DispatchCancelled, true

	// 各类失败：控制面统一投影为 FAILED，
	// 细分原因由结果载荷承载（见上方注释）。
	case experiment.ExperimentFailed,
		experiment.ExperimentTimeout,
		experiment.ExperimentResourceExceeded,
		experiment.ExperimentEnvironmentInvalid,
		experiment.ExperimentInfrastructureInvalid,
		experiment.ExperimentRollbackFailed:
		return DispatchFailed, true
	}

	// 未知状态：不兜底。
	return DispatchUnknown, false
}

// ProjectWithFacts 在投影基础上再叠加「成功事实」判定。
//
// 只在 COMPLETED 时使用事实：其他状态下四项事实必然不全
// （指标还没产生），若也对它们求值就会把「进行中」报成「失败」。
//
// 返回第二值是失败原因码。成功或非 COMPLETED 时为空。
func ProjectWithFacts(s experiment.ExperimentStatus, f SuccessFacts) (DispatchState, string) {
	state, known := ProjectExperimentStatus(s)
	if !known {
		return DispatchUnknown, "UNKNOWN_EXPERIMENT_STATUS"
	}

	// 失败类状态：**必须带细分原因码**。
	//
	// 依据设计 §2.2：「ROLLBACK_FAILED 映射到 FAILED 后，③ 必须从
	// 结果载荷读取细分原因，不能只靠 DispatchState 区分」。
	//
	// 这一支此前漏了（只处理 COMPLETED），后果是 ③ 拿到
	// FAILED + 空原因，被 ExperimentService 的完整性校验拒掉 ——
	// 表现为「实验明明跑完了却取不到结果」。
	if state == DispatchFailed {
		return DispatchFailed, failureCodeOf(s)
	}

	if s != experiment.ExperimentCompleted {
		return state, ""
	}

	// 顺序固定：从「最该先看」的事实往后。
	// 有指标但正确性没过，比「没指标」更接近"跑通了但不合格"，
	// 所以先报 NO_METRICS（更根本的问题）。
	switch {
	case !f.HasMetrics:
		return DispatchFailed, "NO_METRICS"
	case !f.CorrectnessPassed:
		return DispatchFailed, "CORRECTNESS_FAILED"
	case !f.RollbackSucceeded:
		return DispatchFailed, "ROLLBACK_FAILED"
	case !f.RollbackVerified:
		return DispatchFailed, "ROLLBACK_UNVERIFIED"
	}
	return DispatchSucceeded, ""
}

// failureCodeOf 把失败类执行状态映射成稳定机器码。
//
// 取值**必须与设计文档一致**（§2.2 原文举例 `FailureReason = "ROLLBACK_FAILED"`）。
// 我一开始加了 `STAGE_` 前缀想与「事实判出的原因码」区分，但那是
// 自作主张 —— 设计既然指定了字面值，下游（③ 的分流逻辑）就是按
// 那个值写的。加前缀会让它匹配不上，而失败分流失效是静默的。
//
// 两者在语义上确实可以区分（状态机直接失败 vs 跑完但事实不合格），
// 但**区分手段不能是改值**：需要用区分时应当加一个独立字段，
// 而不是让同一个字段在不同来源下含义漂移。
func failureCodeOf(s experiment.ExperimentStatus) string {
	switch s {
	case experiment.ExperimentRollbackFailed:
		return "ROLLBACK_FAILED"
	case experiment.ExperimentTimeout:
		return "TIMEOUT"
	case experiment.ExperimentResourceExceeded:
		return "RESOURCE_EXCEEDED"
	case experiment.ExperimentEnvironmentInvalid:
		return "ENVIRONMENT_INVALID"
	case experiment.ExperimentInfrastructureInvalid:
		return "INFRASTRUCTURE_INVALID"
	case experiment.ExperimentFailed:
		return "FAILED"
	}
	return "UNKNOWN_FAILURE"
}
