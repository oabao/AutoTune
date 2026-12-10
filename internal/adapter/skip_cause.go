package adapter

import (
	"errors"
	"fmt"
)

// 本文件定义「候选没有被测量」的**结构化原因**（N45）。
//
// # 为什么需要它
//
// 报告里只有两处与「候选少了一个」相关：`Candidates`（测了、有评价）与
// `QualificationsDisqualified`（测了但数据不可用）。**测量前跳过**只有自由文本
// （`skipReason string`，直接进事件），既不可判、也不可计数、更进不了报告。
// 于是用户看到「预算 8 个候选，报告里只有 5 个」时无从知道该找谁修。
//
// # 为什么定义在 adapter 而不是 optimizer
//
// 判定在产生方，翻译在消费方 —— 与 P0-2 / P1-3 严格同构：
//
//	adapter.AssessRollback     → optimizer.RollbackQualifications
//	adapter.GateDependencies   → optimizer.DependencyQualifications
//
// 本项没有「翻译」这一步：optimizer 直接复用本类型的取值（同
// optimizer.Qualification 复用 QualDependency* 常量的做法）。造第二个枚举必然分裂。
//
// # 三条设计原则（优先于穷举）
//
//  1. **按「谁该修」分类，不按「发生在哪」分类。** 位置是已知的结构，单独成轴
//     （optimizer.SkipStage），不占原因码；原因码只回答「下一步动作是什么」。
//  2. **码由产生方给，不许下游从文案猜。** 关键词表「措辞一变就认不出」已经在本仓库
//     吃过一次亏（dispatch_boundary.go 的教训）。同一包里 warmup.Coder + KindOfError
//     是现成的正确形状，本文件照它的样子做。
//  3. **认不出就说认不出。** 零值 SkipCauseUnclassified 是**一等结果**，必须计数、
//     必须显形；不许默认落进任何一个已知类别。

// SkipCause 是「候选没有被测量」的结构化原因。
//
// 零值是**不知道**（不是「没跳过」，也不是「环境问题」）：产生方没有给出码时如实留空，
// 读者据此去看 Reason 原文。这个计数是「还有哪条链没归因」的度量 —— 它必须恒在，
// 因为「这一轮没有任何未归因」与「这一版忘了统计未归因」在文案上必须可区分。
type SkipCause string

const (
	// SkipCauseUnclassified 表示产生方没有给出原因码（零值）。
	//
	// 一等结果，不是错误：分布式测量的失败只跨进程传了字符串、部分适配器把失败
	// 表达成 (StatusFailed, nil) 而没有码 —— 这些情形本次**不假装**能分类。
	// 处置：看 Reason 原文。
	SkipCauseUnclassified SkipCause = ""

	// The frozen evolution contract blocked execution. The event carries
	// the precise verdict, including invalid declarations and bindings.
	SkipCauseAdmissionDenied SkipCause = "ADMISSION_DENIED"

	// SkipCauseCandidateParamRejected 表示候选给的参数被 ParamValidator 拒绝。
	//
	// 判据唯一来源：adapter.ParamValidator 的拒绝（未声明参数 / 类型不符 / 越界 /
	// 不在枚举内 / 取值为 nil）。
	//
	// 反例：参数**声明过**、但当前读数里没有这个键 ⇒ SkipCauseSnapshotKeyMissing。
	//
	// 处置：换候选或改搜索空间；**同一候选重试无意义**（确定性失败）。
	SkipCauseCandidateParamRejected SkipCause = "CANDIDATE_PARAM_REJECTED"

	// SkipCauseCandidateDefect 表示候选内容本身有问题（预热期崩溃、构建/编译失败）。
	//
	// 反例：程序**没起来**（warmup.KindProgramNotStarted）⇒ EnvironmentNotReady；
	// 正确性失败 ⇒ 根本不是跳过，进 INVALID。
	//
	// 处置：该候选作废。
	SkipCauseCandidateDefect SkipCause = "CANDIDATE_DEFECT"

	// SkipCauseSnapshotUnavailable 表示「实验前原值快照」有限重试后仍读不到。
	//
	// 判据唯一来源：ReadConfigSnapshot 返回错误（adapter.ConfigSnapshotUnavailableReason）。
	//
	// 反例：读成功但缺键 ⇒ SnapshotKeyMissing；工程文件只读 ⇒ 无码，落未归因。
	//
	// 处置：**可重试**（连通性/超时）；不怪候选。
	SkipCauseSnapshotUnavailable SkipCause = "SNAPSHOT_UNAVAILABLE"

	// SkipCauseSnapshotKeyMissing 表示读快照成功、但本次要改的键不在里面。
	//
	// 判据唯一来源：MissingSnapshotKeys 返回非空（adapter.ConfigSnapshotMissingReason）。
	//
	// 反例：取值**合法地**是空串 ⇒ 不是缺失（那里用 comma-ok 判定，见 MissingSnapshotKeys）。
	//
	// 处置：**对账** —— 参数声明 ↔ 当前真实支持的可调参数集。谁是错的在对账之前不可知，
	// 所以本类既不怪候选（BlamesCandidate=false）也不宣称可重试。
	SkipCauseSnapshotKeyMissing SkipCause = "SNAPSHOT_KEY_MISSING"

	// SkipCauseDependencyBlocked 表示依赖门禁判 Block。
	//
	// 判据唯一来源：adapter.DependencyVerdict.Block == true。
	//
	// 反例：UNOBSERVED / PARTIALLY_UNPROBED 不阻断（它们走资格，不跳过）。
	//
	// 处置：**可重试**。「全部候选都被阻断 ⇒ 中止任务」的既有语义不变。
	SkipCauseDependencyBlocked SkipCause = "DEPENDENCY_BLOCKED"

	// SkipCauseEnvironmentNotReady 表示执行面不满足：程序未启动、serve 目标启动失败、
	// worker 不可用/租约丢失。
	//
	// 判据唯一来源：结构化码（warmup.KindProgramNotStarted / KindDependency /
	// KindInfrastructure）。
	//
	// 反例：接线缺陷 ⇒ PlatformWiring（重试永远不好）；**无码**的权限/只读/磁盘满
	// ⇒ 未归因（不要因为「听起来像环境」就归环境）。
	//
	// 处置：**可重试**。
	SkipCauseEnvironmentNotReady SkipCause = "ENVIRONMENT_NOT_READY"

	// SkipCauseSampleInsufficient 表示测量已经开始、有效采样窗口不足。
	//
	// 判据唯一来源：errors.Is(err, benchmark.ErrInsufficientWindows)。
	//
	// 反例：采样中途不健康 / 目标不可达 ⇒ EnvironmentNotReady。
	//
	// 处置：可重试；更可能是负载形状或隔离问题（数据可信度提示里有证据）。
	SkipCauseSampleInsufficient SkipCause = "SAMPLE_INSUFFICIENT"

	// SkipCausePlatformWiring 表示平台自己的接线缺口（例如判定为 serve 却没注入采样引擎）。
	//
	// 判据唯一来源：结构化字段（optimizer.ServeOutcome.Wiring），**不是**文案里的
	// 「接线缺陷」四个字 —— 以文案为判据就是关键词表。
	//
	// 反例：任何**可能是环境**的失败。
	//
	// 处置：**改代码**；重试与换候选都无效。并进「环境（可重试）」会让用户反复重跑、
	// 每次都在同一处失败，最后把原因归到「这台机器不行」。
	SkipCausePlatformWiring SkipCause = "PLATFORM_WIRING"

	// SkipCauseTargetRejectedValue 表示**目标收到了这次下发，并明确拒绝了取值**。
	//
	// 判据唯一来源：adapter.TargetRejection —— 目标返回了响应（HTTP 非 2xx、
	// MySQL 错误包）而拒绝了这个值。**不是**关键词表：产生方在「已知自己正在下发
	// 参数值」的那几行代码上包码，不需要从文案里猜「像不像被拒」。
	//
	// 反例：连不上 / 超时 / 目标没响应 ⇒ 无码（那是环境，与「值不对」处置相反）。
	//
	// # 为什么这个码是 N45-g 的直接下游
	//
	// N45-g 确定了「平台不推断目标的取值范围」（数据源里没有边界，猜出来的边界会
	// 变成搜索空间的采样域 —— 错误边界比没有边界更难发现）。于是**模型给出超出目标
	// 能力范围的值是设计上允许的行为**，它的结局必须是可读的一句话，而不是
	// 「一个候选悄悄少了一次测量」。
	//
	// 处置：换候选（改幅度）或按目标文档改判别；**重试同一个值无意义**。
	// 不怪候选：平台不知道目标的真实边界，说「候选错」等于把自己不知道的事算在候选头上。
	// 需对账：目标是否存在「平台应当登记为已知限制」的取值约束，要人来判 ——
	// 平台**不**自动从拒绝里反推 Min/Max（那正是 N45-g 拒绝的做法）。
	SkipCauseTargetRejectedValue SkipCause = "TARGET_REJECTED_VALUE"

	// SkipCauseParamKeyNotFound 表示**全量参数表里没有这个键**。
	//
	// 判据唯一来源：ParamReconcileReport 的 PARAM_KEY_NOT_FOUND（读数支持判定「不存在」：
	// 全量表 + 作用域已观测）。这是 N45-d 之后**首次有依据**地把这类失败算在候选头上。
	//
	// 反例：读数只是「可动态变更集」⇒ 判不到拼写 ⇒ PARAM_NOT_CHANGEABLE；
	// 作用域未观测（不知道这个键该去哪边找）⇒ 不可判 ⇒ SNAPSHOT_KEY_MISSING。
	//
	// 处置：改候选（拼写 / 版本不符）；**同一候选重试无意义**。
	SkipCauseParamKeyNotFound SkipCause = "PARAM_KEY_NOT_FOUND"

	// SkipCauseParamNotInChangeableSet 表示键**不在「可动态变更集」里**。
	//
	// 判据唯一来源：Catalog==MUTABLE_SET_ONLY && Presence==ABSENT —— 读数是
	// 「可动态变更集」而不是全量参数表，而键不在其中。
	//
	// # 为什么码名陈述的是观测事实，不是推断的原因
	//
	// 「不在这个集合里」是读数的直接含义；「这个参数不可变更」是**推断**，而读数
	// 支持不了它。把它读成「不可变更」在真机上甚至是**错的**：真机实测（§1.3）
	// 「就地变更」命令对读数标记为「不可变」的参数照样成功、值真的变，连那个标记都被
	// 翻成「可变」⇒ 用实验前的可变性标记判「不可变更」会把合法候选静默拒掉。
	// 所以这个码只留给「读数本身只是可变集」的那种形状，并且只说它看到的事。
	// 完整实测记录见 docs/decisions/n45d-param-reconcile-decision.md §1.3。
	//
	// 反例：
	//   - 全量表缺键 ⇒ PARAM_KEY_NOT_FOUND（读数支持判定「不存在」）；
	//   - 存在但目标拒绝这个取值 ⇒ TARGET_REJECTED_VALUE（真机证明 set 会真的失败）。
	//
	// 处置：核对「该参数是否只能改配置文件」；**不判拼写**（读数不是全量表）。
	SkipCauseParamNotInChangeableSet SkipCause = "PARAM_NOT_IN_CHANGEABLE_SET"

	// SkipCauseParamAcceptedButIgnored 表示**声明说可以调，注入路径却不消费它**。
	//
	// 判据唯一来源：注入自报的差集（InjectionReport.Covers 非空）。
	//
	// 这一格在 N45-d 之前**完全不可见**：白名单放行、注入表里没有、程序用默认值跑、
	// apply 报 SUCCESS ⇒ 指标等于基线 ⇒ 平台把它读成「这个方向没用」。
	// 那正是 N46 的原始缺陷形态，只是发生在键级而不是拼写级。
	//
	// 反例：适配器未自报（Reported=false）⇒ 不可判，**不许**当成「一个都没注入」。
	//
	// 处置：改 Adapter 注入实现（声明了却不注入）；重试与换候选都无效。
	SkipCauseParamAcceptedButIgnored SkipCause = "PARAM_ACCEPTED_BUT_IGNORED"
)

// AllSkipCauses 返回全部**非零值**取值（完备性断言用，顺序固定便于对账）。
//
// 新增取值必须同时加进本函数：漏了会让「完备性」断言在无人察觉的情况下失去意义。
func AllSkipCauses() []SkipCause {
	return []SkipCause{
		SkipCauseAdmissionDenied,
		SkipCauseCandidateParamRejected,
		SkipCauseCandidateDefect,
		SkipCauseSnapshotUnavailable,
		SkipCauseSnapshotKeyMissing,
		SkipCauseDependencyBlocked,
		SkipCauseEnvironmentNotReady,
		SkipCauseSampleInsufficient,
		SkipCausePlatformWiring,
		SkipCauseTargetRejectedValue,
		SkipCauseParamKeyNotFound,
		SkipCauseParamNotInChangeableSet,
		SkipCauseParamAcceptedButIgnored,
	}
}

// IsAdmissionDenied 报告候选是否因准入门禁拒绝而跳过。
func (c SkipCause) IsAdmissionDenied() bool {
	return c == SkipCauseAdmissionDenied
}

// Known 报告本取值是否是登记过的原因码（零值**不**算已知）。
func (c SkipCause) Known() bool {
	if c == SkipCauseUnclassified {
		return false
	}
	for _, known := range AllSkipCauses() {
		if c == known {
			return true
		}
	}
	return false
}

// String 返回码本身（未归因时返回可读占位，仅供人读，**不要**拿它当码用）。
func (c SkipCause) String() string {
	if c == SkipCauseUnclassified {
		return "UNCLASSIFIED"
	}
	return string(c)
}

// Retriable 报告「重跑一次有没有可能变好」。
//
// 默认分支一律 false（收紧）：自动重试一个确定性失败只会烧机器时间，而「该不该重试」
// 读的是人，不是循环。零值（不知道）同样不重试。
func (c SkipCause) Retriable() bool {
	switch c {
	case SkipCauseSnapshotUnavailable, SkipCauseDependencyBlocked,
		SkipCauseEnvironmentNotReady, SkipCauseSampleInsufficient:
		return true
	default:
		return false
	}
}

// BlamesCandidate 报告「这件事算不算候选的错」。
//
// 默认分支一律 false（收紧）：判错方向的两个代价不对称 ——
// 判成环境，最多多试一次；判成候选，好候选被永久淘汰。
// 零值（不知道）不怪候选。
func (c SkipCause) BlamesCandidate() bool {
	switch c {
	case SkipCauseCandidateParamRejected, SkipCauseCandidateDefect,
		SkipCauseParamKeyNotFound:
		return true
	default:
		return false
	}
}

// NeedsDeclarationAudit 报告「是否需要对账声明与实际能力」。
//
// 两类同源：键在读数里读不到（声明与实际参数集不符）与平台接线缺口（声明/装配不符）。
// 两者的共同点是**重试与换候选都无效**，必须有人去核对声明。
//
// 目标拒绝取值也算一类：目标存在平台没有登记的取值约束（版本差异、范围限制），
// 要不要把它登记成「已知限制」是人的判断 —— 平台不从拒绝里反推边界（N45-g）。
func (c SkipCause) NeedsDeclarationAudit() bool {
	return c == SkipCauseSnapshotKeyMissing || c == SkipCausePlatformWiring ||
		c == SkipCauseTargetRejectedValue || c == SkipCauseParamNotInChangeableSet ||
		c == SkipCauseParamAcceptedButIgnored
}

// ============================================================
// 结构化错误（码的唯一搬运方式）
// ============================================================

// SkipCauser 是「自带跳过原因码」的错误契约，与 warmup.Coder 同构。
//
// 有它就不看错误文案：文案是给人读的，措辞一变判定就漂移，同一类失败今天归环境
// 明天归候选。结构化码把这件事从「文案工程」变成「契约」。
type SkipCauser interface {
	error
	// SkipCause 返回本次失败的结构化原因码。
	SkipCause() SkipCause
}

// causeError 是 SkipCauser 的通用实现。
//
// 字段名刻意不用 Cause：本包已有 Result.Cause 与很多「cause error」参数，
// 同名不同物会让读者以为它们是一回事。
type causeError struct {
	cause SkipCause
	msg   string
	// wrapped 是原始错误（可为 nil）：Unwrap 保留整条链，调用方仍可用 errors.Is 判定。
	wrapped error
}

// Error 实现 error（有原始错误时把它接在文案末尾，排障信息不丢）。
func (e *causeError) Error() string {
	if e == nil {
		return ""
	}
	if e.wrapped != nil {
		if e.msg == "" {
			return e.wrapped.Error()
		}
		return e.msg + "：" + e.wrapped.Error()
	}
	return e.msg
}

// Unwrap 保留原始错误链。
func (e *causeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.wrapped
}

// SkipCause 实现 SkipCauser。
func (e *causeError) SkipCause() SkipCause {
	if e == nil {
		return SkipCauseUnclassified
	}
	return e.cause
}

// NewSkipCauseError 构造带码错误（%w 包装后仍可 errors.As 取回）。
//
// format/args 用于组装人可读文案（**不参与**任何机器判定）。
func NewSkipCauseError(c SkipCause, format string, args ...any) error {
	return &causeError{cause: c, msg: fmt.Sprintf(format, args...)}
}

// WrapSkipCauseError 构造带码错误并保留原始错误链。
//
// 与 NewSkipCauseError 的分工：这里把原始错误接在链尾，调用方既能用 errors.As 取码，
// 也能用 errors.Is 判定哨兵（例如 benchmark.ErrInsufficientWindows）。
func WrapSkipCauseError(c SkipCause, err error, format string, args ...any) error {
	return &causeError{cause: c, msg: fmt.Sprintf(format, args...), wrapped: err}
}

// CauseOfError 从错误链提取码。
//
// 没有码时返回 (SkipCauseUnclassified, false) —— **绝不猜**、绝不按文案归类。
func CauseOfError(err error) (SkipCause, bool) {
	if err == nil {
		return SkipCauseUnclassified, false
	}
	var causer SkipCauser
	if !errors.As(err, &causer) {
		return SkipCauseUnclassified, false
	}
	return causer.SkipCause(), true
}

// CauseOf 是「一次失败的结构化归因」的**唯一**提取入口：同时看错误链与结果两个载体。
//
// # 为什么必须同时看两条
//
// 适配器把「配置不合法」表达成 (StatusFailed, nil) 是既有事实（只判 err != nil 的
// 调用方因此完全失效过）。只支持 error 载体等于让一半失败形态重新无码。
//
// # 为什么错误链优先
//
// 两者都带码时以 err 为准：调用方拼文案用的也是 err（engine/agent 都是
// 「err != nil ⇒ reason = err.Error()」），码与文案必须来自同一个载体，
// 否则会出现「文案说 A、码说 B」。
func CauseOf(err error, res *Result) (SkipCause, bool) {
	if c, ok := CauseOfError(err); ok {
		return c, true
	}
	if res != nil && res.Cause != SkipCauseUnclassified {
		return res.Cause, true
	}
	return SkipCauseUnclassified, false
}
