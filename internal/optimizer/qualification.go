package optimizer

import (
	"fmt"

	"rsi-platform/internal/adapter"
)

// 本文件承载「候选数据具备/不具备评价资格」的**事实载体**（N32 P0-2 第 4 步）。
//
// # 为什么在 optimizer 里另立一个 Qualification 而不是复用 experiment.Qualification
//
// 全库唯一的资格实现是 `internal/experiment/orchestration.go:222`：
//
//	type Qualification struct {
//	    Node   NodeCode   // 产生该限定的**流水线节点**
//	    Code   string     // 稳定机器码
//	    Reason string
//	}
//
// 它的数据契约（Code + Reason）是对的，但 `Node` 是流水线节点码。
// `optimizer.Engine` / `agent.Runner` 里**没有节点、也没有 AttemptContext**
// （`AddQualification` 的调用点只有死路径 `pipeline.go:198/472`）。
// 硬塞一个 NodeCode 进来，就得在规则引擎里伪造一个节点身份 ——
// 那是把 ④ 的语义偷渡回生产路径，正是 N32 §3.2 明确禁止的
// 「不要引入节点状态」。
//
// 所以这里只对齐**语义**（Code 用同一套机器码字符串、Reason 同样给人看），
// 不对齐结构（没有 Node）。将来若两边合并，映射是 Code→Code 的直接对应。
//
// # 为什么资格与 Classification 必须分开
//
// 设计 §1.1 的核心是**保留事实、剥夺资格**：
//
//	Classification 回答「这个候选项本身好不好」（正确性/约束/回归判定）
//	Qualifications 回答「这份数据能不能拿来下结论」（环境是否可信）
//
// 回滚核验失败是**清理环节**的问题，不是候选的问题。把它写进 Classification
// 会把一个无辜的候选判成 INVALID（并让 ③ 换掉它），所以两条轴必须分开存。

// Qualification 是「资格受限」的一条记录（语义对齐 experiment.Qualification）。
type Qualification struct {
	// Code 是稳定机器码（对外契约，不要随意改字面值）。
	Code string `json:"code"`
	// Reason 是给人看的中文说明。
	Reason string `json:"reason,omitempty"`
}

// String 供日志/事件使用。
func (q Qualification) String() string {
	if q.Reason == "" {
		return q.Code
	}
	return q.Code + "：" + q.Reason
}

// 资格限定的机器码。
//
// 取值与 ④ 链路**完全一致**（`controlplane.ProjectWithFacts` /
// `experiment_status_projection.go:141` 用的是同名字符串）——
// 同一个事实在两条链路上必须是同一个码，否则汇总报表里「未核验」会变成两项。
const (
	// QualRollbackUnverified 表示回滚已执行但未经状态核对。
	QualRollbackUnverified = "ROLLBACK_UNVERIFIED"
	// QualRollbackFailed 表示回滚失败且环境状态未知。
	QualRollbackFailed = "ROLLBACK_FAILED"
	// QualRollbackEnvDirty 表示有证据表明环境仍是候选状态。
	QualRollbackEnvDirty = "ROLLBACK_ENV_DIRTY"

	// 依赖门禁的四个码（P1-3 T02）。
	//
	// 字符串**直接复用** adapter 包里的常量，不在这里重打一遍字面量：
	// 同一个事实在两条链路上必须是同一个码，手抄一次就多一次漂移机会。
	//
	// 剥夺与否见 disqualifyingCodes —— **其中两个必须显式登记为 false**，
	// 因为它们表示「结论仍可用，只是有保留」，而不是「数据不可用」。

	// QualDependencyUnobserved 表示一条依赖都没核对过（没法观测）。**剥夺**。
	QualDependencyUnobserved = adapter.QualDependencyUnobserved
	// QualDependencyDrifted 表示环境与声明不符（多出/换版）。**剥夺**。
	QualDependencyDrifted = adapter.QualDependencyDrifted
	// QualDependencyPartiallyUnprobed 表示声明的一部分依赖没探测，其余已核对。
	// **不剥夺**：核过的那部分仍可用；未探测是接线缺口，不是数据不可信。
	QualDependencyPartiallyUnprobed = adapter.QualDependencyPartiallyUnprobed
	// QualDependencyUnhealthy 表示探到不健康但未做声明对账。**不剥夺**：
	// 无声明时端点来源未经确认，把来源不明的事实当权威会误伤。
	QualDependencyUnhealthy = adapter.QualDependencyUnhealthy
)

// disqualifyingCodes 是「剥夺评价资格」的码集合。
//
// 未登记的码按**剥夺资格**处理（见 IsDisqualifying 的默认分支）：
// 新增码时忘登记，后果应该是「多判」而不是「把未核验的数据放进结论」。
//
// ★ 反过来说：**表示「有限保留」的码必须显式写 false**，否则它会静默变成
// 剥夺 —— 没有编译错误、没有运行期告警，只是数据悄悄进了「不可用」那一堆。
// 这就是下面两条 false 存在的全部理由，且各配一条断言（qualification_test.go）。
var disqualifyingCodes = map[string]bool{
	QualRollbackUnverified: true,
	QualRollbackFailed:     true,
	QualRollbackEnvDirty:   true,

	QualDependencyUnobserved: true,
	QualDependencyDrifted:    true,
	// 部分未探测：已核对的部分是有效结论，未探测的部分是接线缺口。
	// 剥夺它等于「少配一个环境变量 ⇒ 所有数据不可用」，与 ③ 的处置也矛盾。
	QualDependencyPartiallyUnprobed: false,
	// 未做声明对账时探到的不健康：端点可能本身就是平台缺省猜的，来源不明。
	QualDependencyUnhealthy: false,
}

// IsDisqualifying 判断某个码是否剥夺评价资格。
func IsDisqualifying(code string) bool {
	if code == "" {
		return false
	}
	if known, ok := disqualifyingCodes[code]; ok {
		return known
	}
	return true
}

// RollbackQualifications 把 adapter 层的回滚结论翻译成资格限定。
//
// 只对**不具备资格**的结论产出限定（`Eligible()==false`）；
// 已核验/已证明干净的结论不产出任何东西 —— 那才是正常路径，
// 给它挂一条限定会让「有限定」这个信号失去意义。
//
// 翻译表（与 adapter.RollbackVerdict.Eligible 保持一致，两处都由测试盯着）：
//
//	UNVERIFIED            → ROLLBACK_UNVERIFIED
//	FAILED_UNKNOWN_STATE  → ROLLBACK_FAILED
//	FAILED_ENV_DIRTY      → ROLLBACK_ENV_DIRTY
//	其余（含空 verdict）   → 无
func RollbackQualifications(as adapter.RollbackAssessment) []Qualification {
	var code string
	switch as.Verdict {
	case adapter.RollbackUnverified:
		code = QualRollbackUnverified
	case adapter.RollbackFailedUnknown:
		code = QualRollbackFailed
	case adapter.RollbackFailedDirty:
		code = QualRollbackEnvDirty
	default:
		return nil
	}
	return []Qualification{{Code: code, Reason: as.Reason}}
}

// AddQualification 记录一条资格限定（幂等：同码只记一次）。
//
// 幂等是必要的：同一个候选可能在评价后、收尾处各触发一次回滚核验，
// 重复记录会让报告里看起来「受限了很多次」。
func (e *EvaluatedCandidate) AddQualification(qs ...Qualification) {
	if e == nil {
		return
	}
	for _, q := range qs {
		if q.Code == "" || e.hasQualification(q.Code) {
			continue
		}
		e.Qualifications = append(e.Qualifications, q)
	}
}

// hasQualification 判断是否已记录某个码。
func (e *EvaluatedCandidate) hasQualification(code string) bool {
	if e == nil {
		return false
	}
	for _, q := range e.Qualifications {
		if q.Code == code {
			return true
		}
	}
	return false
}

// Qualified 返回这份候选数据是否具备进入有效评价的资格。
//
// nil 候选视为不具备（没有事实就没有资格，保守方向）。
func (e *EvaluatedCandidate) Qualified() bool {
	if e == nil {
		return false
	}
	for _, q := range e.Qualifications {
		if IsDisqualifying(q.Code) {
			return false
		}
	}
	return true
}

// QualificationCodes 返回全部限定码（供事件/报告展示）。
func (e *EvaluatedCandidate) QualificationCodes() []string {
	if e == nil || len(e.Qualifications) == 0 {
		return nil
	}
	codes := make([]string, 0, len(e.Qualifications))
	for _, q := range e.Qualifications {
		codes = append(codes, q.Code)
	}
	return codes
}

// SelectFrontInputs 挑出可以进入 Pareto 排序的候选，并把它们默认标为 DOMINATED。
//
// 两条执行体（Engine.Run / Runner.Run）共用本函数，理由与 candidate_events.go 相同：
// 两处各写一遍的筛选条件必然漂移，而漂移的后果是「LLM 路径按资格过滤、规则引擎路径
// 不过滤」——同一份数据在两条路径上得出不同结论，且没有任何报错。
//
// 两个条件：
//
//	① Classification == VALID   —— 候选项本身没被证伪；
//	② Qualified()               —— 这份数据有资格参与比较。
//
// 第 ② 条**不改 Classification**：资格受限的候选仍以原来的分类留在报告里
// （保留事实），只是不进前沿、不进改善率、不入知识。把它改成 DOMINATED 会
// 伪装成「候选质量问题」，而它其实是清理环节的问题。
func SelectFrontInputs(evals []*EvaluatedCandidate) []*EvaluatedCandidate {
	out := make([]*EvaluatedCandidate, 0, len(evals))
	for _, ev := range evals {
		if ev == nil || ev.Evaluation == nil {
			continue
		}
		if ev.Evaluation.Classification != ClassValid {
			continue
		}
		if !ev.Qualified() {
			continue
		}
		ev.Evaluation.Classification = ClassDominated
		out = append(out, ev)
	}
	return out
}

// QualificationNotice 返回「该候选数据不具备评价资格」的事件文案。
//
// 与 CandidateApplyFailed / CandidateRollbackFailed 同一收口原则：
// 两条执行体必须说同一句话，否则用户会以为遇到了两种不同的问题。
func QualificationNotice(candidateID string, qs []Qualification) string {
	if len(qs) == 0 {
		return ""
	}
	codes := make([]string, 0, len(qs))
	reason := ""
	for _, q := range qs {
		codes = append(codes, q.Code)
		if reason == "" && q.Reason != "" {
			reason = q.Reason
		}
	}
	return fmt.Sprintf(
		"候选 %s 的数据不具备评价资格（%v）：%s；指标与分类仍保留在报告中，"+
			"但不参与 Pareto 前沿、改善率与知识沉淀 —— 回滚与清理是平台侧问题，不是候选的问题",
		candidateID, codes, reason)
}
