package experiment

import (
	"errors"
	"fmt"
	"time"
)

// 本文件实现 ④-5b 的**编排器**：把 23 个节点按顺序串起来执行。
//
// 契约在 orchestration.go（节点标识/状态/上下文/清理），
// 本文件补「怎么跑」。
//
// 编排器要回答的全部问题只有五个：
//
//	① 下一个该跑谁                ⇒ AttemptContext.NextNode（已有）
//	② 跑失败了怎么停              ⇒ 停住，后续节点保持 PENDING
//	③ 无论成败（含 panic）怎么清理 ⇒ defer + RunCleanups（逆序 + 幂等）
//	④ 节点之间怎么传产物          ⇒ 最近一次非空产物
//	⑤ 被取消时怎么处理            ⇒ 记 CANCELLED 并停住，仍清理
//
// 第 ③ 条的「含 panic」是 codex 评审补上的：清理原先只在主循环后执行，
// 而 panic 会跳过那里 —— 编排器掌握**全部资源清理责任**
// （部署的进程、应用的配置），一次编程错误就留下永久残留。
//
// 第 ⑤ 条同样是评审补上的：不加取消检查时，一次已被取消的实验会
// 继续把 23 个节点跑完 —— 而它跑出的数字既不能入缓存也不能比较。
//
// 刻意不做的事：
//
//	· 不判断「这个节点该不该跑」—— 那是节点自己的事（返回 SKIPPED）
//	· 不重试 —— 重试是「另起一次 Attempt」的语义（新 RetryNo）
//	· 不改评价结论 —— 评价在 ③
//	· **不支持节点回跳**（节点 16 补采样回到节点 11）——
//	  见 §「已知限制」
//
// 已知限制（诚实标注）：
//
//	当前是**纯线性推进**。节点 16 `repeat_or_supplement` 若真的需要
//	回到节点 11 重新采样，本实现无法表达 —— 它只能返回 FAILED/BLOCKED。
//	补采样环需要显式的控制流转移（Transition：Continue/Jump/Abort），
//	这是 ④-5d 的工作。在此之前，节点 16 在 handler 里如实返回
//	BLOCKED + NOT_IMPLEMENTED，不伪造「补采样已做」。

// Artifact 是一份**节点产物**（L1）。
//
// # 为什么需要这个接口而不是继续用 `any`
//
// 本包是叶包（只依赖 internal/worker），而产物类型（今天只有
// `controlplane.StageOutput`）在上层。所以不能直接把 `any` 换成具体类型 ——
// 那会让 experiment → controlplane 成环。
//
// 但 `any` 也不是免费的：它把「有一条产物链」这件事**外置到运行时**。
// 任何下游都能传任何东西，而字段访问只能靠类型断言；
// 断言失败要么 panic，要么（更糟）被 `if x, ok := ...; !ok { return nil }` 静默吞掉。
//
// `Artifact` 是**不透明契约**：本包只负责「把同一个东西沿链传下去」，
// 不关心它里面有什么；而「传下去的东西必须确实是产物」由编译器保证。
//
// 实现它只需要一个方法 —— 这让 `StageOutput` 这类类型几乎无成本地满足契约，
// 同时使「随手传个字符串/map 进去」变成编译错误。
type Artifact interface {
	// ArtifactKind 返回产物种类的稳定标识（用于日志与排错，**不参与**流程判定）。
	//
	// 为什么不要求更多方法：本包对产物的唯一操作是「非 nil 就往后传」。
	// 要求更多能让接口看起来更"有用"，但那是把上层的知识倒灌进叶包。
	ArtifactKind() string
}

// NodeHandler 是单个节点的执行体。
//
// 入参 input 是**最近一次非空产物**（上游节点产出），nil 表示「还没有产物」。
// 返回 (output, status, errorCode, reason)：
//
//	status 决定编排器怎么走（PASSED/SKIPPED 继续，其余停住）
//	output 非 nil 时会被传给下游；nil 表示「本节点无产物，沿用上游的」
type NodeHandler func(input Artifact, code NodeCode) (output Artifact, status NodeStatus, errorCode, reason string)

// PanicError 是「节点 panic 但清理已完成」时返回的错误。
//
// 为什么不直接重新 panic：
//
//	panic 已经在最内层被 recover 了一次。若在编排器里再 panic 出去，
//	上层的 recover（如果有）拿不到节点信息。用错误承载能让
//	「哪个节点 panic、原始值是什么、清理是否失败」三者一起上报。
//
// 但**不是所有 panic 都转成错误**：对于「没有上层 recover」的场景
// （例如直接调用 RunPipeline 的 main 路径），转成错误反而丢掉了
// panic 的堆栈。因此这里选择「返回 PanicError」，由调用方决定
// 是否重新 panic —— 而 PanicError 带 Value 字段，可以原样再抛。
type PanicError struct {
	// Node 是发生 panic 的节点。
	Node NodeCode
	// Value 是 recover 到的原始值。
	Value any
	// CleanupErr 是清理过程中的错误（nil 表示清理干净）。
	CleanupErr error
}

func (e *PanicError) Error() string {
	msg := fmt.Sprintf("节点 %s 执行时 panic：%v", e.Node, e.Value)
	if e.CleanupErr != nil {
		// 清理失败必须单独报：环境可能未恢复，而 panic 是另一个问题
		msg += fmt.Sprintf("；清理也失败：%v", e.CleanupErr)
	}
	return msg
}

// Unwrap 暴露清理错误，让 errors.Is/As 能穿透。
func (e *PanicError) Unwrap() error { return e.CleanupErr }

// RunPipeline 按既定顺序执行剩余节点。
//
// 已终结的节点被跳过（恢复语义），从第一个非终态节点开始。
// 遇到第一个非成功节点即停住 —— 后续节点保持 PENDING。
// 无论过程如何结束（正常/失败/panic/取消），最后一定执行清理。
//
// 返回的错误按优先级：
//
//	① panic（含节点信息与原始值）—— 编程错误，必须最先暴露
//	② 节点失败（含 BLOCKED）—— 主要失败原因
//	③ 清理失败 —— 补充信息，用 errors.Join 一并带出
//	④ 上下文取消 —— 记 CANCELLED
func RunPipeline(ctx *AttemptContext, input Artifact, handler NodeHandler) (err error) {
	if ctx == nil {
		return fmt.Errorf("编排上下文为空")
	}
	if handler == nil {
		// 静默通过会让报告显示「23 个节点全部 PASSED」而实际什么都没做
		return fmt.Errorf("没有节点执行体：拒绝在未执行的情况下报告成功")
	}

	// 清理必须用 defer —— panic 会跳过主循环之后的所有语句。
	//
	// 采用具名返回值 + defer 修改：清理错误要么并入已有错误，
	// 要么单独成为错误。不能静默。
	defer func() {
		cleanupErr := ctx.RunCleanups(nil)
		if cleanupErr == nil {
			return
		}
		cleanupErr = fmt.Errorf("清理失败：%w", cleanupErr)

		var pe *PanicError
		switch {
		case errors.As(err, &pe):
			// panic 路径：把清理错误挂到 PanicError 上（不覆盖原错误）
			if pe.CleanupErr == nil {
				pe.CleanupErr = cleanupErr
			}
		case err != nil:
			err = errors.Join(err, cleanupErr)
		default:
			err = cleanupErr
		}
	}()

	carried := input // 最近一次非空产物

	for {
		code := ctx.NextNode()
		if code == "" {
			break
		}

		// 取消检查：已取消的实验不该继续跑完 23 个节点 ——
		// 它跑出的数字既不能入缓存也不能比较。
		if ctx.Canceled() {
			_ = ctx.RecordResult(NodeResult{
				Code: code, Status: NodeBlocked,
				ErrorCode: "CANCELED", Reason: "上下文已取消，停止编排",
			})
			return fmt.Errorf("编排被取消（停在节点 %s）", code)
		}

		// 状态推进（N22 接线点，与 RunPipelineWithTransitions 同构）。
		if adv := ctx.StatusAdvancer(); adv != nil {
			if aerr := adv.AdvanceForNode(code); aerr != nil {
				_ = ctx.RecordResult(NodeResult{
					Code: code, Status: NodeBlocked,
					ErrorCode: "INVALID_STATUS_TRANSITION", Reason: aerr.Error(),
				})
				return aerr
			}
		}

		started := time.Now()
		output, status, code2, reason, nodePanic := runNodeSafely(handler, carried, code)
		elapsed := time.Since(started).Milliseconds()

		if nodePanic != nil {
			// panic 的节点记 FAILED：留 PENDING 会被排障误读成
			// 「还没轮到」，而真相是「它炸了」。
			_ = ctx.RecordResult(NodeResult{
				Code: code, Status: NodeFailed,
				ErrorCode: "NODE_PANIC", Reason: fmt.Sprintf("节点 panic：%v", nodePanic),
				DurationMs: elapsed,
			})
			return &PanicError{Node: code, Value: nodePanic}
		}

		// 校验 handler 返回的状态：非终态是编程错误
		if !status.IsTerminal() {
			msg := fmt.Sprintf("节点 %s 返回了非终态状态 %q（handler 必须给出终态）", code, status)
			_ = ctx.RecordResult(NodeResult{
				Code: code, Status: NodeFailed,
				ErrorCode: "INVALID_HANDLER_STATUS", Reason: msg,
				DurationMs: elapsed,
			})
			return fmt.Errorf("%s", msg)
		}

		if rerr := ctx.RecordResult(NodeResult{
			Code: code, Status: status,
			Output: output, ErrorCode: code2, Reason: reason,
			DurationMs: elapsed,
		}); rerr != nil {
			return rerr
		}

		if status.IsSuccess() {
			if code2 != "" {
				ctx.AddQualification(Qualification{Node: code, Code: code2, Reason: reason})
			}
			// 只有非空产物才替换 —— 中间节点的 nil 不能抹掉上游产物。
			// 否则 run_workload 拿不到快照目录，只能自己再取一遍，
			// 而两次获取之间环境可能已经变了。
			if output != nil {
				carried = output
			}
			continue
		}

		// 非成功：停住。后续节点保持 PENDING —— 它们**没跑过**，
		// 记成 SKIPPED 会让「23 个节点走完了」的假象出现在报告里。
		return failureErrorOf(code, status, code2, reason)
	}

	return nil
}

// runNodeSafely 执行单个节点并把 panic 转成返回值。
//
// 单独抽出来是为了让 panic 的 recover 范围最小 ——
// 只包 handler 调用，不包记录状态。记录状态时的 panic
// 属于编排器自身的 bug，应该原样暴露。
func runNodeSafely(handler NodeHandler, input Artifact, code NodeCode) (
	output Artifact, status NodeStatus, errorCode, reason string, panicked any,
) {
	defer func() {
		if r := recover(); r != nil {
			panicked = r
		}
	}()
	output, status, errorCode, reason = handler(input, code)
	return
}

// failureErrorOf 把节点失败转成错误。
func failureErrorOf(code NodeCode, status NodeStatus, errorCode, reason string) error {
	switch {
	case errorCode != "" && reason != "":
		return fmt.Errorf("节点 %s %s（%s）：%s", code, status, errorCode, reason)
	case errorCode != "":
		return fmt.Errorf("节点 %s %s（%s）", code, status, errorCode)
	case reason != "":
		return fmt.Errorf("节点 %s %s：%s", code, status, reason)
	default:
		return fmt.Errorf("节点 %s %s", code, status)
	}
}

// ============================================================
// 带控制流转移的编排（④-5d）
// ============================================================

// TransitionHandler 是返回控制流去向的节点执行体。
//
// 与 NodeHandler 的区别只是多返回一个 Transition。
// 保留 NodeHandler 是为了不破坏既有调用方（线性流程足够时
// 不必关心转移）。
type TransitionHandler func(input Artifact, code NodeCode) (
	output Artifact, status NodeStatus, errorCode, reason string, tr Transition)

// RetryRequired 表示本次尝试需要重试。
//
// 为什么用专门的错误类型而不是普通 error：
//
//	「需要重试」是**结论**，不是故障。上层要据此：
//	  · 消耗一次重试预算
//	  · 新建 RetryNo 的 AttemptContext
//	  · 保留本次失败的证据
//	而普通 error 会被当成「流程坏了」，可能导致整个实验终止。
type RetryRequired struct {
	// FailedNode 是判定需要重试的节点。
	FailedNode NodeCode
	// Reason 是重试原因。
	Reason string
}

func (e *RetryRequired) Error() string {
	return fmt.Sprintf("节点 %s 判定需要重试：%s", e.FailedNode, e.Reason)
}

// asRetryRequired 在错误链里找 *RetryRequired。
//
// 必须用 errors.As 而不是直接类型断言（codex 评审 A5 指出的 bug）：
//
//	清理失败时编排器会用 errors.Join(err, cleanupErr) 包一层。
//	直接断言 err.(*RetryRequired) 在那一刻就失效了 ——
//	外部调用方识别不出「需要重试」，把它当成普通故障，
//	可能直接终止整个实验（而真相是「重试一次就好」）。
func asRetryRequired(err error, target **RetryRequired) bool {
	return errors.As(err, target)
}

// RunPipelineWithTransitions 按转移推进编排。
//
// 与 RunPipeline 的五处差异：
//
//	① 节点可返回 Jump ⇒ 回到目标节点重跑（同一 Attempt 内）
//	② 节点可返回 Abort ⇒ 结束尝试，**不报错**（正常决策）
//	③ 节点可返回 Retry ⇒ 结束尝试，返回 *RetryRequired
//	④ 回跳受 JumpBudget 约束（防无限循环）
//	⑤ 回跳时**重置目标节点及其后续节点**的状态
//
// 第 ⑤ 条最容易被漏：回到节点 11 重跑时，节点 11 之后的状态
// 仍是上一轮的 PASSED ⇒ NextNode 会从节点 16 之后继续，
// 相当于「回跳了但没重跑」。必须先把目标节点到末尾的状态
// 重置为 PENDING。
//
// 为什么不直接改 NextNode 的索引（codex 提醒）：
//
//	索引是**实现细节**，而「回到节点 11」是**语义**。
//	把语义编码成整数加减后，「哪些节点需要重跑」「哪些产物要保留」
//	这类规则就散落在索引运算里，无法在类型层面表达与检查。
//
// budget 参数**只用于覆盖**（如测试想用更小的预算）。
// 传 nil 时使用 ctx.JumpBudget() —— 预算随 Attempt 持久化，
// 恢复后接着算，不会因重新调用而满额重置（backlog N10）。
// 这正是把 budget 从「必填外部参数」改成「可选覆盖」的原因：
// 必填参数会让每个调用点都新建一份，谁都不知道上一个人用掉了多少。
func RunPipelineWithTransitions(
	ctx *AttemptContext, input Artifact, handler TransitionHandler, budget *JumpBudget,
) (err error) {
	if ctx == nil {
		return fmt.Errorf("编排上下文为空")
	}
	if handler == nil {
		return fmt.Errorf("没有节点执行体：拒绝在未执行的情况下报告成功")
	}
	if budget != nil {
		// 显式覆盖：装到上下文上，保证本函数内部与外部观察的是同一份预算
		ctx.SetJumpBudget(budget)
	}
	budget = ctx.JumpBudget()
	if budget == nil {
		// 上下文为空指针时上面已拦；这里只防「SetJumpBudget(nil) 后仍调用」。
		// 不允许回跳（保守方向：宁可判样本不足，也不要无限循环）。
		budget = NewJumpBudget(0)
	}

	defer func() {
		cleanupErr := ctx.RunCleanups(nil)
		if cleanupErr == nil {
			return
		}
		cleanupErr = fmt.Errorf("清理失败：%w", cleanupErr)

		var pe *PanicError
		var re *RetryRequired
		switch {
		case errors.As(err, &pe):
			if pe.CleanupErr == nil {
				pe.CleanupErr = cleanupErr
			}
		case errors.As(err, &re):
			// 重试结论优先：清理失败附在后面，不覆盖「需要重试」
			err = errors.Join(err, cleanupErr)
		case err != nil:
			err = errors.Join(err, cleanupErr)
		default:
			err = cleanupErr
		}
	}()

	carried := input

	for {
		code := ctx.NextNode()
		if code == "" {
			break
		}

		if ctx.Canceled() {
			_ = ctx.RecordResult(NodeResult{
				Code: code, Status: NodeBlocked,
				ErrorCode: "CANCELED", Reason: "上下文已取消，停止编排",
			})
			return fmt.Errorf("编排被取消（停在节点 %s）", code)
		}

		ctx.IncExecCount(code)

		// 状态推进（N22 接线点）。
		//
		// 放在执行**前**：状态表示「这一步正在发生」，
		// 而不是「这一步已经完成」。放在后会让控制面在整段
		// 执行期间看到上一个阶段的状态（典型症状：跑了几分钟的
		// benchmark 期间一直显示 PREPARING）。
		//
		// 非法迁移直接返回错误：状态机若只记录问题而不阻止执行，
		// 它就只是装饰。
		if adv := ctx.StatusAdvancer(); adv != nil {
			if aerr := adv.AdvanceForNode(code); aerr != nil {
				_ = ctx.RecordResult(NodeResult{
					Code: code, Status: NodeBlocked,
					ErrorCode: "INVALID_STATUS_TRANSITION", Reason: aerr.Error(),
				})
				return aerr
			}
		}

		started := time.Now()
		output, status, code2, reason, tr, nodePanic :=
			runNodeSafelyWithTransition(handler, carried, code)
		elapsed := time.Since(started).Milliseconds()

		if nodePanic != nil {
			_ = ctx.RecordResult(NodeResult{
				Code: code, Status: NodeFailed,
				ErrorCode: "NODE_PANIC", Reason: fmt.Sprintf("节点 panic：%v", nodePanic),
				DurationMs: elapsed,
			})
			return &PanicError{Node: code, Value: nodePanic}
		}

		if !status.IsTerminal() {
			msg := fmt.Sprintf("节点 %s 返回了非终态状态 %q（handler 必须给出终态）", code, status)
			_ = ctx.RecordResult(NodeResult{
				Code: code, Status: NodeFailed,
				ErrorCode: "INVALID_HANDLER_STATUS", Reason: msg,
				DurationMs: elapsed,
			})
			return fmt.Errorf("%s", msg)
		}

		// 转移合法性：非法转移必须当场报错，不能「找不到下一个就结束」
		if verr := tr.Validate(); verr != nil {
			_ = ctx.RecordResult(NodeResult{
				Code: code, Status: NodeFailed,
				ErrorCode: "INVALID_TRANSITION", Reason: verr.Error(),
				DurationMs: elapsed,
			})
			return fmt.Errorf("节点 %s 的转移非法：%w", code, verr)
		}

		if rerr := ctx.RecordResult(NodeResult{
			Code: code, Status: status,
			Output: output, ErrorCode: code2, Reason: reason,
			DurationMs: elapsed,
		}); rerr != nil {
			return rerr
		}

		// 转移优先于状态：某节点可以「成功但要求回跳」
		// （如补采样判定：本轮通过，但样本仍不足）。
		switch tr.Kind {
		case TransitionJump:
			if !budget.Consume(tr.Target) {
				// 预算用尽：不再回跳。这是**可解释的结论**，
				// 不是「卡死」。
				return fmt.Errorf(
					"节点 %s 请求回跳到 %s，但回跳预算已用尽（累计 %d 次）："+
						"候选的样本始终无法满足要求，应判样本不足",
					code, tr.Target, budget.TotalJumps())
			}
			// 重置目标节点及其后续：否则 NextNode 会跳过它们，
			// 相当于「回跳了但没重跑」。
			resetFrom(ctx, tr.Target)
			if output != nil {
				carried = output
			}
			continue
		case TransitionAbort:
			// 正常决策，不报错
			return nil
		case TransitionRetry:
			return &RetryRequired{FailedNode: code, Reason: tr.Reason}
		}

		if status.IsSuccess() {
			// 成功但带机器码 ⇒ 记限定条件（codex B2）。
			// 不记的话「这次实验条件漂移了」只留在 NodeResult 里，
			// 上层与报告都看不到。
			if code2 != "" {
				ctx.AddQualification(Qualification{Node: code, Code: code2, Reason: reason})
			}
			if output != nil {
				carried = output
			}
			continue
		}

		return failureErrorOf(code, status, code2, reason)
	}

	return nil
}

// resetFrom 把 target 及其后续节点的状态重置为 PENDING。
//
// 只重置状态与结果，**不动**已注册的清理动作：
// 回跳不是「重来」，前一轮的部署/配置仍然在生效，
// 清理由 RunCleanups 在最后统一执行。
func resetFrom(ctx *AttemptContext, target NodeCode) {
	startSeq := NodeCodeSeq(target)
	if startSeq == 0 {
		return
	}
	for _, code := range AllNodeCodes() {
		if NodeCodeSeq(code) < startSeq {
			continue
		}
		ctx.states[code] = NodePending
		delete(ctx.details, code)
	}
}

// runNodeSafelyWithTransition 执行单节点并把 panic 转成返回值。
func runNodeSafelyWithTransition(handler TransitionHandler, input Artifact, code NodeCode) (
	output Artifact, status NodeStatus, errorCode, reason string, tr Transition, panicked any,
) {
	defer func() {
		if r := recover(); r != nil {
			panicked = r
		}
	}()
	output, status, errorCode, reason, tr = handler(input, code)
	return
}
