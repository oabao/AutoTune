package adapter

import (
	"context"
	"fmt"
)

// RollbackProtocolVersion identifies the AssessRollback verdict and verification rules
// bound by parameter candidates and checked before execution.
const RollbackProtocolVersion = 1

// 本文件承载「回滚核验」的契约与判定（N32 决策 P0-2，设计 phase-4-consensus §1.1）。
//
// # 为什么要独立成文件放在 adapter 包
//
// 这两个能力接口最初定义在 `internal/controlplane/rollback_stage.go`
// （:83 / :97）—— 那是**消费方**定义的接口。消费方定义接口的后果与 N4 的
// `DependencyObserver` 是同一个病：
//
//	① 实现者（各 Language Adapter，都在 adapter 子树里）必须反向 import
//	   controlplane 才能拿到接口名 —— 依赖方向被倒过来；
//	② 接口实际只有一个消费方，且那个消费方处于 23 节点死路径（N32 已确认）；
//	③ 于是「全库零实现者」成了稳定状态：谁都不会为了一个跑不到的接口
//	   去给自己的适配器加方法。
//
// 修法与 N4 相同：接口下沉到**能力归属方**（adapter 包），controlplane 侧留
// 类型别名保持源码兼容。适配器实现核验时只 import adapter，与控制面无关。
//
// # 为什么核验不能省
//
// 调用回滚成功 ≠ 环境真的恢复了。适配器可能：
//
//	· 返回 success 但根本没写文件（快照丢了 / 路径算错 / 写到了别的目录）；
//	· 写了文件但内容不对（拼接而非恢复原始内容）；
//	· 恢复了配置却把 *.rsi-orig 侧车备份留在用户仓库里。
//
// 这三类都是「每个环节都报成功，只有按事实核对才能发现」的形态。
// 核验要回答的是「现在这个环境还能不能用于下一次实验」，
// 而不是「回滚函数有没有报错」。

// RollbackVerifier 是可核验回滚的适配器能力。
//
// 单独立一个接口而不是塞进 Adapter：
//
//	核验是**可选能力**。塞进主接口会迫使所有既有适配器实现它，
//	而其中大部分根本没有可核验的状态（纯运行时参数变更、纯环境变量注入）。
//	可选接口让「有核验能力的适配器」与「没有的」自然区分，
//	后者由 RollbackConfigNoopDeclarer 或 RollbackUnverified 如实表达。
type RollbackVerifier interface {
	// VerifyRolledBack 核验配置是否已恢复到实验前状态。
	//
	// 返回 nil 表示**按事实核对确认无误**（读回文件/配置并比对预期值），
	// 不是「回滚函数没报错」。返回 error 表示核验不通过，
	// error 文本要写清「期望什么、实际什么」，否则排障只能靠猜。
	//
	// 参数是标准库 context 而不是 *adapter.Context：
	//
	//	核验是「这次检查还允不允许继续」（取消/超时），不是「对哪个程序在哪回滚」。
	//	后者由适配器在 ApplyConfiguration 期间自己保存的快照回答。
	//	两个 Context 职责不同，不能互相替代（这一条是原 controlplane 定义时就有的，
	//	下沉时原样保留签名，避免改变已有实现的语义）。
	VerifyRolledBack(ctx context.Context) error
}

// RollbackConfigNoopDeclarer 是「**本次配置回滚**无外部状态变更」的能力契约。
//
// 用途：某些适配器的配置只在内存里（纯运行时参数、纯环境变量注入），
// 配置回滚天然是空操作。对这类适配器强制要求核验接口是过严的 ——
// 但**放宽必须由适配器自己声明**，不能由控制面猜。
//
// 这是 codex 评审的结论：可评价资格要基于能力契约，
// 不能由 `any` 的多重类型断言隐式推断。
//
// # 为什么名字从 RollbackNoopDeclarer 改成 RollbackConfigNoopDeclarer（N38）
//
// 旧名说的是「**回滚**无状态变更」，而任何真实适配器都做不到这个声明 ——
// 它总还有别的执行路径会落盘：
//
//	php  : serve 进程写 <work_dir>/.rsi/（php-fpm pool）；L3 源码补丁写回 .php 源码
//	csharp 与全部 domain Adapter : 真实落盘/远端配置，因此实现 VerifyRolledBack 而非声明
//
// 旧名下 php 的实现只能靠注释自行窄化（见 phpadapter/verify.go 的「声明范围必须窄化」），
// 于是**契约说的是一件事、实现说的是另一件事**，而接口本身看不出来。
// 这正是 N38 记录的问题：声明范围没有落在契约层，换个适配器就会盖过头。
//
// 新名把范围写进类型名与文档：**只覆盖配置回滚这一步**。以下两类副作用明确
// 不在本声明范围内，需要各自的清理/核验机制，本契约**不为其背书**：
//
//	① 启动 serve 进程产生的临时文件（例：php 的 .rsi/）—— 归 serve 句柄的 Stop
//	② L3 源码补丁对用户源文件的改写 —— 归源码补丁自己的回滚
//
// 换句话说：这个契约证明的是「配置这一格干净」，不是「整个实验环境干净」。
// 报告里的结论文案也随之明确写「配置回滚」，不再笼统地说「回滚无状态变更」。
type RollbackConfigNoopDeclarer interface {
	// RollbackConfigIsVerifiableNoop 返回 true 表示**本次配置回滚**无外部状态变更，
	// 且该事实可被静态证明（不是「大概没事」）。
	//
	// 「可静态证明」的判定标准：该适配器的 ApplyConfiguration / RollbackConfig
	// 代码路径里**不存在任何**写用户工程文件 / 改系统配置的调用。
	// 评审时看代码，不看运气 —— 只看这两条路径，不看别的执行路径
	// （serve 启动、源码补丁等），因为那些不由本契约背书。
	RollbackConfigIsVerifiableNoop(ctx context.Context) bool
}

// RollbackVerdict 是一次回滚的**结论**（不是「回滚函数说了什么」）。
//
// 取值覆盖设计 §1.1 判定表的全部 5 行，另加两个必然出现的补充情形
// （未尝试 / 未核验），共 7 个：
//
//	| verdict                | 设计表行 | 保留指标 | 进有效评价 |
//	|------------------------|---------|---------|-----------|
//	| NotAttempted           | 表外（无回滚能力，环境未被改动） | 是 | 是 |
//	| Verified               | 行 1（成功且核验通过）          | 是 | 是 |
//	| VerifiedNoop           | 行 1 的免核验等价（能力契约声明） | 是 | 是 |
//	| Unverified             | 表外（成功但无核验能力）         | 是 | **否** |
//	| FailedNoState          | 行 2（失败但可证明未改动）        | 是 | 是 |
//	| FailedUnknown          | 行 3（失败且状态未知）           | 是 | **否** |
//	| FailedDirty            | 行 4（失败且确认仍是候选状态）    | 是（诊断数据） | **否** |
//
// 行 5「回滚失败并污染后续实验 ⇒ 原实验保留，整批隔离」不是单次回滚的结论，
// 而是**批量层面的处置**：由 FailedUnknown / FailedDirty 的 RequiresIsolation
// 加上调用方（候选循环）的中止/隔离动作共同表达。本枚举不虚构一个
// 「整批」状态 —— 单次回滚无从判断「是否污染了后续实验」。
//
// 「未核验」为什么判不可评价：设计 §7.1 要求的是「回滚成功且**状态核对通过**」，
// 不是「回滚函数返回 nil」。没核对 ≠ 核对通过，不能假定通过。
type RollbackVerdict string

// 回滚结论取值。字符串值与 controlplane / worker / 报告里出现的机器码保持一致，
// 便于日志检索与前端展示。
const (
	// RollbackNotAttempted 表示适配器没有回滚能力（Supported=false）。
	//
	// 这是能力声明而不是故障：没回滚意味着也从未改动环境，指标照常可用。
	RollbackNotAttempted RollbackVerdict = "NOT_ATTEMPTED"
	// RollbackVerified 表示回滚成功**且核验按事实确认已恢复**。
	RollbackVerified RollbackVerdict = "VERIFIED"
	// RollbackVerifiedNoop 表示适配器显式声明「本次回滚无状态变更、可静态证明」。
	//
	// 与 Verified 的区别：Verified 是**核对过**，本值是**无需核对**（能力契约）。
	// 两者都具备评价资格，但证据强度不同，报告里不能混为一谈。
	RollbackVerifiedNoop RollbackVerdict = "VERIFIED_NOOP"
	// RollbackUnverified 表示回滚报成功，但适配器既没有核验能力、
	// 也没有显式声明无状态变更。
	//
	// 事实保留（适配器确实说它回滚了），资格剥夺（没人核对过）。
	RollbackUnverified RollbackVerdict = "UNVERIFIED"
	// RollbackFailedNoState 表示回滚报错，但核验**证明**环境与实验前一致。
	//
	// 这一格是设计表第 2 行，也是最容易被误伤的一格：
	// 回滚函数失败（例如清理侧车备份时 EACCES）而工程文件其实完好，
	// 环境干净、后续实验可信 —— 不能因为一次清理报错就废掉这批数据。
	RollbackFailedNoState RollbackVerdict = "FAILED_NO_STATE_CHANGE"
	// RollbackFailedUnknown 表示回滚失败且**没有能力**判断环境状态。
	//
	// 保守方向：不猜。不宣称已恢复，也不宣称仍脏。
	RollbackFailedUnknown RollbackVerdict = "FAILED_UNKNOWN_STATE"
	// RollbackFailedDirty 表示**证据表明环境仍未恢复到实验前状态**。
	//
	// 两种来源：
	//	① 回滚报成功但核验失败（最危险：每个环节都说成功）；
	//	② 回滚报错且核验也确认未恢复。
	RollbackFailedDirty RollbackVerdict = "FAILED_ENV_DIRTY"
)

// Eligible 返回该结论下「这份指标能否进入有效评价」。
//
// 注意语义：true 表示**有资格**，不表示「一定进」—— 正确性、约束、回归判定
// 仍然各自独立否决。false 表示**无论指标多好都不进有效评价**，
// 但指标与正确性事实**必须保留**（保留事实、剥夺资格）。
func (v RollbackVerdict) Eligible() bool {
	switch v {
	case RollbackNotAttempted, RollbackVerified, RollbackVerifiedNoop, RollbackFailedNoState:
		return true
	case RollbackUnverified, RollbackFailedUnknown, RollbackFailedDirty:
		return false
	default:
		// 未知取值一律不具备资格：新增状态时忘改这里的后果
		// 是「少判」，而不是「把未核验的数据放进结论」。
		return false
	}
}

// DesignRow 返回该结论对应设计 §1.1 判定表的行号（表外情形返回 0）。
//
// 存在的意义不是给业务用，而是让「代码里的 7 个状态」与「文档里的 5 行」
// 的映射关系可被测试与评审直接核对 —— 这类映射一旦只存在于注释里，
// 迟早会有一侧悄悄漂移。
func (v RollbackVerdict) DesignRow() int {
	switch v {
	case RollbackVerified, RollbackVerifiedNoop:
		return 1
	case RollbackFailedNoState:
		return 2
	case RollbackFailedUnknown:
		return 3
	case RollbackFailedDirty:
		return 4
	default:
		// NotAttempted（无回滚能力）与 Unverified（无核验能力）
		// 都是设计表之外的补充情形，如实返回 0 而不是硬塞进某一行。
		return 0
	}
}

// RollbackAssessment 是一次回滚的**事实 + 结论**。
//
// 与 RollbackOutcome 的分工（两者刻意不合并）：
//
//	RollbackOutcome    适配器侧视图：Supported / RolledBack / RestoredFiles
//	                   —— 回答「适配器说自己做了什么」。
//	RollbackAssessment 核验侧视图：Verdict / Reason / RequiresIsolation
//	                   —— 回答「按事实看，环境现在是什么状态」。
//
// 合并会让「适配器说自己成功了」直接等于「环境安全了」，而这两件事必须分开判断
// —— 正是因为它们会不一致，本文件才有存在的必要。
type RollbackAssessment struct {
	// Verdict 是结论。
	Verdict RollbackVerdict
	// Reason 是给人看的中文原因（写清期望与实际）。
	Reason string
	// RestoredFiles 是适配器报告已恢复的文件（原样透传，未经核验前只是「声称」）。
	RestoredFiles []string
	// RequiresIsolation 表示该 Adapter/Worker 实例必须被隔离，
	// 后续实验不得继续使用。
	//
	// 只在「有证据表明环境仍脏」时为 true。Unverified **不**置位：
	// 没有核验能力是能力缺失，不是「发现污染」——把两者混同会让所有
	// 纯参数化适配器的实例都被隔离，隔离门禁随即被当成噪音忽略。
	RequiresIsolation bool
	// RollbackErr 是回滚函数自身返回的错误文本（可为空）。
	RollbackErr string
	// VerifyErr 是核验返回的错误文本（可为空）。
	VerifyErr string
}

// Eligible 转发 Verdict.Eligible（便于调用方少写一层）。
func (a RollbackAssessment) Eligible() bool { return a.Verdict.Eligible() }

// String 供日志使用。
func (a RollbackAssessment) String() string {
	return fmt.Sprintf("verdict=%s eligible=%v isolation=%v reason=%s",
		a.Verdict, a.Eligible(), a.RequiresIsolation, a.Reason)
}

// verifyContext 是核验用的上下文。
//
// 为什么是 Background 而不是从 *Context 派生：
//
//	`*adapter.Context` 是本项目的「程序/目录/配置」载体，**不含**取消信号与截止时间；
//	真正的取消语义由调用方（cleanupCtx / agentRunTimeout）在更外层施加。
//	这里若自己造一个带超时的 ctx，超时值就成了本函数的一个隐藏常量，
//	而它没有任何依据可循（核验可能是读一个文件，也可能是连远端做 deep-compare）。
//	诚实做法：不假装有超时，由调用方在需要时换成本函数的可取消版本。
func verifyContext() context.Context { return context.Background() }

// AssessRollback 执行「回滚 + 核验」并给出结论。
//
// 这是**唯一的判定实现**：RollbackTracker（optimizer / agent 收尾与候选循环）
// 与 worker.Executor 都调它，避免两处各写一份判定表然后慢慢漂移。
//
// 顺序固定（不可交换）：
//
//	① 调回滚
//	② 回滚有结论之后**必须**尝试核验（只要有核验能力）
//	③ 无核验能力时区分「显式声明无变更」与「什么都没说」
//
// 第 ③ 条为什么要区分：把「没有核验能力」当成「核验失败」会让所有简单适配器
// 的实验都不可评价；把它当成「核验通过」则等于替适配器担保。
// 唯一安全的出路是由适配器**自己声明**无状态变更（能力契约），
// 没声明就如实判 Unverified。
//
// 返回值：
//
//	out   适配器侧结果（Supported / RolledBack / RestoredFiles）
//	as    核验侧结论
//	err   回滚函数自身的错误（**不是**核验错误 —— 核验错误体现在 as.VerifyErr）。
//	      保持这个区分：RollbackTracker 用 err 决定候选循环是否中止，
//	      而「核验失败」的处置与「回滚失败」不同（前者必须中止，后者见 Rollback()）。
func AssessRollback(a any, ctx *Context) (RollbackOutcome, RollbackAssessment, error) {
	out, rbErr := RollbackConfiguration(a, ctx)
	as := RollbackAssessment{RestoredFiles: out.RestoredFiles}
	if rbErr != nil {
		as.RollbackErr = rbErr.Error()
	}

	if !out.Supported {
		// 适配器没有回滚能力 ⇒ 它从未改动过外部状态（能力契约），
		// 这是「无需回滚」，不是故障。
		as.Verdict = RollbackNotAttempted
		as.Reason = "适配器无配置回滚能力（未改动环境，无需回滚）"
		return out, as, nil
	}

	verifier, hasVerifier := a.(RollbackVerifier)

	switch {
	case rbErr != nil && !hasVerifier:
		// 回滚失败又没有核验能力：环境状态未知。保守方向 —— 不猜。
		as.Verdict = RollbackFailedUnknown
		as.RequiresIsolation = true
		as.Reason = "回滚失败且适配器无核验能力，环境状态未知：" + rbErr.Error()

	case rbErr != nil && hasVerifier:
		// 回滚报错，但环境到底脏不脏要以核验为准：
		//   核验通过 ⇒ 证明未改动外部状态（设计表第 2 行）
		//   核验失败 ⇒ 确认仍是候选状态（设计表第 4 行）
		if verr := verifier.VerifyRolledBack(verifyContext()); verr != nil {
			as.Verdict = RollbackFailedDirty
			as.RequiresIsolation = true
			as.VerifyErr = verr.Error()
			as.Reason = "回滚失败，且核验确认环境未恢复：" + verr.Error()
		} else {
			as.Verdict = RollbackFailedNoState
			as.Reason = "回滚报错但核验确认环境与实验前一致（未改动外部状态）：" + rbErr.Error()
		}

	case hasVerifier:
		// 回滚报成功。**这里正是本次修复的核心**：
		// 不再相信「err == nil」，必须按事实核对一次。
		if verr := verifier.VerifyRolledBack(verifyContext()); verr != nil {
			as.Verdict = RollbackFailedDirty
			as.RequiresIsolation = true
			as.VerifyErr = verr.Error()
			as.Reason = "适配器报告回滚成功，但核验发现环境未恢复：" + verr.Error()
		} else {
			as.Verdict = RollbackVerified
			as.Reason = "回滚成功并核验通过"
		}

	default:
		// 没有核验能力：只有适配器**显式声明**才允许免核验。
		//
		// ★ 声明的**范围**必须写进结论文案（N38）：它只覆盖配置回滚这一步，
		// 不覆盖 serve 临时文件与源码补丁。笼统写「无状态变更」会让读者以为
		// 整个环境都干净 —— 而那正是本契约**不**背书的范围。
		if noop, ok := a.(RollbackConfigNoopDeclarer); ok && noop.RollbackConfigIsVerifiableNoop(verifyContext()) {
			as.Verdict = RollbackVerifiedNoop
			as.Reason = "配置回滚已执行（适配器显式声明：本次配置回滚无外部状态变更，免核验；" +
				"不含 serve 临时文件与源码补丁的清理）"
			break
		}
		as.Verdict = RollbackUnverified
		as.Reason = "回滚已执行但未经状态核对（适配器未提供核验能力，也未声明无状态变更）"
	}
	return out, as, rbErr
}

// rollbackVerdictNote 返回面向用户的短提示（用于 RollbackTracker.Message）。
//
// 只对「需要用户知道」的结论出文案：
//
//	Unverified        —— 让用户知道这批数据没被独立确认过
//	FailedNoState     —— 回滚报了错但环境其实干净，避免用户照着错误去手工恢复
//	FailedUnknown/Dirty —— 环境可能/确实仍是候选状态
func rollbackVerdictNote(as RollbackAssessment) string {
	switch as.Verdict {
	case RollbackUnverified:
		return "回滚未经状态核对：" + as.Reason
	case RollbackFailedNoState:
		return "回滚报错但环境已确认未改动：" + as.Reason
	case RollbackFailedUnknown:
		return "回滚失败且环境状态未知：" + as.Reason
	case RollbackFailedDirty:
		return "回滚后环境仍为候选状态：" + as.Reason
	default:
		return ""
	}
}
