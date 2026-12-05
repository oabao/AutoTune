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
// 编排器要回答的全部问题只有四个：
//
//	① 下一个该跑谁            ⇒ AttemptContext.NextNode（已有）
//	② 跑失败了怎么停          ⇒ 停住，后续节点保持 PENDING
//	③ 无论成败怎么清理        ⇒ 委托 RunCleanups（逆序 + 幂等）
//	④ 节点之间怎么传产物      ⇒ 最近一次非空产物
//
// 刻意不做的事：
//
//	· 不判断「这个节点该不该跑」—— 那是节点自己的事（返回 SKIPPED）
//	· 不重试 —— 重试是「另起一次 Attempt」的语义（新 RetryNo）
//	· 不改评价结论 —— 评价在 ③
//
// 这四条边界是它不会被越写越大的前提。

// NodeHandler 是单个节点的执行体。
//
// 入参 input 是**最近一次非空产物**（上游节点产出）。
// 返回 (output, status, errorCode, reason)：
//
//	status 决定编排器怎么走（PASSED/SKIPPED 继续，其余停住）
//	output 非 nil 时会被传给下游；nil 表示「本节点无产物，沿用上游的」
type NodeHandler func(input any, code NodeCode) (output any, status NodeStatus, errorCode, reason string)

// RunPipeline 按既定顺序执行剩余节点。
//
// 已终结的节点被跳过（恢复语义），从第一个非终态节点开始。
// 遇到第一个非成功节点即停住 —— 后续节点保持 PENDING。
// 无论过程如何结束，最后一定执行清理。
//
// 返回的错误按优先级：
//
//	① 节点失败（含 BLOCKED）—— 这是主要失败原因，必须先报
//	② 清理失败 —— 补充信息，用 errors.Join 一并带出
//
// 为什么不把清理失败作为主错误：节点失败的根因在上层看来更重要
// （它决定要不要重试、是不是候选问题），清理失败只是「环境可能脏」。
// 但两者都要报，因为清理失败需要隔离实例。
func RunPipeline(ctx *AttemptContext, input any, handler NodeHandler) error {
	if ctx == nil {
		return fmt.Errorf("编排上下文为空")
	}
	if handler == nil {
		// 静默通过会让报告显示「23 个节点全部 PASSED」而实际什么都没做
		return fmt.Errorf("没有节点执行体：拒绝在未执行的情况下报告成功")
	}

	var nodeErr error
	carried := input // 最近一次非空产物

	for {
		code := ctx.NextNode()
		if code == "" {
			break
		}

		started := time.Now()
		output, status, code2, reason := handler(carried, code)
		elapsed := time.Since(started).Milliseconds()

		// 校验 handler 返回的状态：非终态是编程错误
		if !status.IsTerminal() {
			nodeErr = fmt.Errorf("节点 %s 返回了非终态状态 %q（handler 必须给出终态）", code, status)
			_ = ctx.RecordResult(NodeResult{
				Code: code, Status: NodeFailed,
				ErrorCode: "INVALID_HANDLER_STATUS", Reason: nodeErr.Error(),
				DurationMs: elapsed,
			})
			break
		}

		if err := ctx.RecordResult(NodeResult{
			Code: code, Status: status,
			Output: output, ErrorCode: code2, Reason: reason,
			DurationMs: elapsed,
		}); err != nil {
			nodeErr = err
			break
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
		nodeErr = failureErrorOf(code, status, code2, reason)
		break
	}

	// 无论成败都清理。失败时环境更可能脏（配置改了一半、进程还活着）。
	cleanupErr := ctx.RunCleanups(nil)

	switch {
	case nodeErr != nil && cleanupErr != nil:
		return errors.Join(nodeErr, fmt.Errorf("清理失败：%w", cleanupErr))
	case nodeErr != nil:
		return nodeErr
	case cleanupErr != nil:
		return fmt.Errorf("清理失败：%w", cleanupErr)
	}
	return nil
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
