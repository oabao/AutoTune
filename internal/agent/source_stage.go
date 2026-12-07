package agent

// 本文件是 N45-e：源码候选的**阶段失败**必须进跳过记录（N45 的最后一格）。
//
// # 之前为什么没有记录（N45 实施时如实登记为缺口）
//
// `runSourceOptimization` 用 `fmt.Errorf("解析源码失败")` / `"编译失败: …"` /
// `"正确性验证失败: …"` 这类**拼出来的字符串**返回错误，调用方只有
// 「emit 一条 '源码优化跳过: ' 事件」这一个出口。于是：
//
//	报告上少了一个候选，而 Skips 里没有它 ⇒ 用户不知道这一格去哪了；
//	按「谁该修」它多半属于候选缺陷（CANDIDATE_DEFECT），但没有任何可判的载体。
//
// 登记时写的补它的两个前提是：
//
//	① 把「未启用」与「候选失败」分开 —— 否则「源码优化根本没开始」也会被
//	   记成「一个候选被跳过」，凭空多出一条（会计恒等式坏掉）。
//	② 失败带码 —— 否则按文案归类就是关键词表。
//
// # 本文件怎么满足这两条
//
//	① `sourceStageError` 只在「解析之后」的失败上构造；「未启用」四类
//	   （适配器不支持 / 模型未配置）在 `runSourceOptimization` 里**提前返回**，
//	   调用方用 `IsSourceNotEnabled` 识别并**不**记跳过。
//	② 码由产生方（本文件）直接给，不看文案；`Cause` 与 `Reason` 并列保留，
//	   Reason 里仍然带原始错误原文（排障第一手信息不丢）。
//
// # 码的选择依据（全部落在既有 12 个码里，不新增枚举）
//
//	ParseSource 失败       → ENVIRONMENT_NOT_READY（读工程/源码是执行面的事）
//	工作树创建失败          → ENVIRONMENT_NOT_READY（同上：磁盘/权限）
//	ApplyPatch 失败        → CANDIDATE_DEFECT（候选给的代码写不进去）
//	Build 失败             → CANDIDATE_DEFECT（候选代码编译不过）
//	RunTests 失败          → CANDIDATE_DEFECT（候选改了业务语义，测试不过）
//	无热点 / 模型出错        → 未归因（不知道是谁的事，如实留空）
//
// 「正确性验证失败」**不**记跳过：正确性失败是「测了、结论 INVALID」，
// 不是「没测成」——两者在报告上是不同的一栏（见 skip_report.go 文件头三轴）。
// 本文件只覆盖「根本没走到测量」的那几段。

import (
	"errors"
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
)

// ============================================================
// 分类（码的唯一产出点）
// ============================================================

// sourceStage 是源码候选的阶段名（**位置**，不含原因）。
//
// # 为什么先定阶段、再由阶段推出码
//
// `TestNoInlinedSkipCauseLiterals` 要求两条执行体不内联原因码常量：分类只允许
// 出现在 `Classify*Skip` 里。理由很实在 —— 一旦调用点能各写各的码，参数候选
// 与源码候选就会对同一类失败给出不同码，而**没有任何断言会红**。
//
// 所以构造点只声明「哪个阶段失败了」，码/位置全部由 `ClassifySourceStageFailure`
// 一次决定。加阶段必须同时加分类分支（`TestClassifySourceStageFailureCoversAll` 盯着）。
type sourceStage string

const (
	srcStageParse      sourceStage = "parse_source"
	srcStageWorktree   sourceStage = "create_worktree"
	srcStageAgent      sourceStage = "coding_agent"
	srcStageTamper     sourceStage = "test_tamper_check"
	srcStageNoHotspot  sourceStage = "locate_hotspot"
	srcStagePropose    sourceStage = "propose_patch"
	srcStageApplyPatch sourceStage = "apply_patch"
	srcStageBuild      sourceStage = "build"
)

// AllSourceStages 返回全部阶段（完备性断言用，顺序固定）。
func AllSourceStages() []sourceStage {
	return []sourceStage{
		srcStageParse, srcStageWorktree, srcStageAgent, srcStageTamper,
		srcStageNoHotspot, srcStagePropose, srcStageApplyPatch, srcStageBuild,
	}
}

// ClassifySourceStageFailure 是源码候选阶段失败的**唯一**分类点：返回（位置, 原因码）。
//
// # 逐阶段判据（为什么不按「谁听起来像个错」分）
//
//	parse / worktree / agent / propose —— **执行面**：读工程、建隔离目录、调模型，
//	    这些失败与候选内容无关，重试有可能变好 ⇒ ENVIRONMENT_NOT_READY。
//	tamper / apply_patch / build —— **候选内容**：改了测试、给的代码写不进去、
//	    代码编译不过，重试同一份输入必然再失败 ⇒ CANDIDATE_DEFECT。
//	no_hotspot —— **不知道**：拿不到热点可能是程序形状，也可能是平台没采到证据。
//	    ⇒ 零值码（一等结果，不是「忘了填」）。这一格最容易被误判成「候选不行」。
//
// 位置恒为 APPLY：这些阶段都发生在「配置/代码生效」之前，测量还没开始。
// （唯一在生效之后的是依赖门禁，它由 `ClassifyGateSkip` 负责，位置 PRECHECK。）
func ClassifySourceStageFailure(stage sourceStage) (optimizer.SkipStage, adapter.SkipCause) {
	switch stage {
	case srcStageParse, srcStageWorktree, srcStageAgent, srcStagePropose:
		return optimizer.SkipStageApply, adapter.SkipCauseEnvironmentNotReady
	case srcStageTamper, srcStageApplyPatch, srcStageBuild:
		return optimizer.SkipStageApply, adapter.SkipCauseCandidateDefect
	case srcStageNoHotspot:
		return optimizer.SkipStageApply, adapter.SkipCauseUnclassified
	default:
		// 未登记的阶段：如实留空，不就近归到任何已知类别。
		return optimizer.SkipStageApply, adapter.SkipCauseUnclassified
	}
}

// newSourceStageFailure 按阶段构造失败（构造点只给阶段 + 文案，不给码）。
func newSourceStageFailure(stage sourceStage, reason string, wrapped error) *sourceStageError {
	pos, cause := ClassifySourceStageFailure(stage)
	return &sourceStageError{stage: pos, cause: cause, reason: reason, wrapped: wrapped}
}

// sourceStageError 是源码优化**阶段失败**的结构化载体。
//
// 它是 error（既有调用链全是 error 返回），同时带码与位置，调用方用
// `AsSourceStageError` 取回。刻意不实现 `adapter.SkipCauser`：
//
//	SkipCauser 的语义是「这个错误应当被翻译成一条 SkipRecord」，而
//	本路径的记录动作**只有调用方一处**（带 Config 与 Stage 的完整记录）。
//	让错误自己实现 SkipCauser，会诱使别处 `errors.As` 后重复记录同一件事。
type sourceStageError struct {
	stage  optimizer.SkipStage
	cause  adapter.SkipCause
	reason string
	wrapped error
}

// Error 实现 error（保留原始错误原文，排障信息不丢）。
func (e *sourceStageError) Error() string {
	if e == nil {
		return ""
	}
	if e.wrapped != nil {
		if e.reason == "" {
			return e.wrapped.Error()
		}
		return e.reason + "：" + e.wrapped.Error()
	}
	return e.reason
}

// Unwrap 保留原始错误链。
func (e *sourceStageError) Unwrap() error { return e.wrapped }

// Stage 返回失败位置（APPLY：候选没生效；PRECHECK：已生效、测量未开始）。
func (e *sourceStageError) Stage() optimizer.SkipStage { return e.stage }

// Cause 返回结构化原因码（零值 = 未归因）。
func (e *sourceStageError) Cause() adapter.SkipCause { return e.cause }

// Reason 返回人读文案（含原始错误）。
func (e *sourceStageError) Reason() string { return e.Error() }

// newSourceStageError 构造阶段失败。
//
// wrapped 可为 nil；reason 是给**记录**用的一句话（会进报告的 `reason` 字段）。
func newSourceStageError(stage optimizer.SkipStage, cause adapter.SkipCause,
	reason string, wrapped error) *sourceStageError {
	return &sourceStageError{stage: stage, cause: cause, reason: reason, wrapped: wrapped}
}

// AsSourceStageError 从错误链取回阶段失败。
//
// 取不到 ⇒ (nil, false)：调用方据此知道「这不是一次走到了候选产出的失败」
// （例如「源码优化未启用」），**不许**据此补记录。
func AsSourceStageError(err error) (*sourceStageError, bool) {
	var se *sourceStageError
	if err == nil || !errors.As(err, &se) {
		return nil, false
	}
	return se, true
}

// ============================================================
// 「未启用」的识别（前置条件 ①）
// ============================================================

// sourceNotEnabledError 表示「源码优化这一轮根本没开始」。
//
// 与 `sourceStageError` 的区别是**结论相反**：这里没有产生过任何候选，
// 记成「一个候选被跳过」会让会计恒等式凭空多一条。
type sourceNotEnabledError struct {
	reason string
}

func (e *sourceNotEnabledError) Error() string { return e.reason }

// newSourceNotEnabled 构造「未启用」错误。
func newSourceNotEnabled(format string, args ...any) error {
	return &sourceNotEnabledError{reason: fmt.Sprintf(format, args...)}
}

// IsSourceNotEnabled 报告「这次源码优化根本没开始」。
//
// 调用方必须在记跳过**之前**用它分流：为 true 时不记记录、照常 emit 一条状态事件。
func IsSourceNotEnabled(err error) bool {
	var ne *sourceNotEnabledError
	return err != nil && errors.As(err, &ne)
}

// sourceStageDetail 把适配器结果与错误合成一个原始错误（供 reason 与 Unwrap 使用）。
//
// 适配器把失败表达成 (StatusFailed, nil) 是既有事实（N47 的教训），所以这里
// 必须同时看两个载体：只取 err 会在「参数/代码被拒但无 error」时丢掉全部信息。
func sourceStageDetail(res *adapter.Result, err error) error {
	switch {
	case res == nil:
		return err
	case err == nil:
		return fmt.Errorf("%s", res.Error)
	default:
		if res.Error == "" {
			return err
		}
		return fmt.Errorf("%s（%v）", res.Error, err)
	}
}

// ============================================================
// 分流（调用方的唯一入口）
// ============================================================

// sourceOutcomeKind 是「源码优化这一轮的结局」三分类。
//
// 单独成枚举而不是在调用点写 if：三分支的差别是**要不要记一条 SkipRecord**，
// 而记错了会让报告的会计恒等式失真 —— 这是必须能被直接断言的东西。
type sourceOutcomeKind int

const (
	// sourceOutcomeNotEnabled 表示源码优化根本没开始（无候选产生）。
	sourceOutcomeNotEnabled sourceOutcomeKind = iota
	// sourceOutcomeStageFailed 表示产生了一个候选、它在某个阶段失败（要记跳过）。
	sourceOutcomeStageFailed
	// sourceOutcomeMeasured 表示候选走到了测量/正确性验证 —— 失败也不属于「跳过」。
	sourceOutcomeMeasured
)

// classifySourceOutcome 是分流判定（纯函数，不写记录）。
func classifySourceOutcome(err error) (sourceOutcomeKind, *sourceStageError) {
	if err == nil {
		return sourceOutcomeMeasured, nil
	}
	if IsSourceNotEnabled(err) {
		return sourceOutcomeNotEnabled, nil
	}
	if se, ok := AsSourceStageError(err); ok {
		return sourceOutcomeStageFailed, se
	}
	// 正确性验证失败等：测了，只是结论不是「跳过」。
	return sourceOutcomeMeasured, nil
}

// routeSourceOutcome 把一次源码优化的结局落到跳过记录与事件上。
//
// # 三分支各自的理由
//
//	NotEnabled  ⇒ **不记**。记了会让「预算 = 有结论 + 未跳过 + 从未生成」
//	              凭空多出一条（那一轮根本没产生候选）。
//	StageFailed ⇒ 记一条。位置与码由产生方（source_stage.go 的构造点）给，
//	              这里**不按文案重新归类** —— 消费方重新归类就是关键词表。
//	Measured    ⇒ **不记**。正确性失败属于「测了、结论不可信」，是 INVALID 一栏，
//	              与「没测成」在报告上是不同的一栏（见 optimizer/skip_report.go 三轴）。
//
// # 为什么 Config 只放一个定位串
//
// 源码候选的 CandidateID 在登记点之后才存在（见 runSourceOptimization 的 recordSkip
// 注释），这里无法拿到。放 `source: source_optimization` 而不留空 map：
// 空 map 在 JSON 里会消失，读者将无法区分「源码候选」与「参数候选」的记录。
func routeSourceOutcome(err error, skips *[]optimizer.SkipRecord, emit func(string)) {
	if err == nil {
		return
	}
	kind, se := classifySourceOutcome(err)
	switch kind {
	case sourceOutcomeNotEnabled:
		emit("源码优化未启用: " + err.Error())
	case sourceOutcomeStageFailed:
		if skips != nil {
			*skips = append(*skips, optimizer.SkipRecord{
				Stage:  se.Stage(),
				Cause:  se.Cause(),
				Config: map[string]interface{}{"source": "source_optimization"},
				Reason: se.Reason(),
			})
		}
		emit("源码优化跳过: " + err.Error())
	default:
		emit("源码优化跳过: " + err.Error())
	}
}
