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

// NodeHandler 是单个节点的执行体。
//
// 入参 input 是**最近一次非空产物**（上游节点产出）。
// 返回 (output, status, errorCode, reason)：
//
//	status 决定编排器怎么走（PASSED/SKIPPED 继续，其余停住）
//	output 非 nil 时会被传给下游；nil 表示「本节点无产物，沿用上游的」
type NodeHandler func(input any, code NodeCode) (output any, status NodeStatus, errorCode, reason string)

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
func RunPipeline(ctx *AttemptContext, input any, handler NodeHandler) (err error) {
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
func runNodeSafely(handler NodeHandler, input any, code NodeCode) (
	output any, status NodeStatus, errorCode, reason string, panicked any,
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
