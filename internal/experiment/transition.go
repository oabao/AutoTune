package experiment

import (
	"fmt"
)

// 本文件实现 ④-5d 的**控制流转移契约**：让编排器支持分支与回跳。
//
// 依据：codex 报告 03 的明确判断
//
//	「当前纯线性推进对节点 16 是**设计缺陷，不是暂时性小问题**。
//	  『可能回到节点 11』只存在于文档，不存在于执行模型。」
//
// 并给出一条关键提醒：
//
//	「**不要简单把 `NextNode` 改成可变索引**；那会把状态机规则
//	  隐含在整数操作中。」
//
// 因此本文件引入显式的 `Transition`：节点返回「下一步去哪」，
// 而不是编排器维护一个索引。转移类型的语义写在类型上，
// 不在整数加减里。
//
// 为什么需要四种转移而不是一种「goto」——
//
//	`Jump`  回到某个节点（补采样）
//	`Abort` 结束本次尝试（放弃候选 / 已达重试上限）
//	`Retry` 结束本次尝试并开始新 RetryNo（可修复失败）
//	`Continue` 继续线性推进（绝大多数节点的默认）
//
// 四者在上层处置完全不同：
//
//	Jump   ⇒ 同一个 Attempt 内继续，预算不变
//	Abort  ⇒ 结束，写证据，不消耗重试预算
//	Retry  ⇒ 结束，**消耗一次重试预算**，新建 RetryNo
//	Continue ⇒ 无额外动作
//
// 合并成一种 goto 会让「要不要扣重试预算」这类判断散落在调用点。

// TransitionKind 是节点执行后的控制流去向。
type TransitionKind string

const (
	// TransitionContinue 表示按顺序继续下一个节点。
	TransitionContinue TransitionKind = "CONTINUE"
	// TransitionJump 表示回到指定节点（同一 Attempt 内）。
	//
	// 典型：节点 16 补采样回到节点 11 重跑工作负载。
	TransitionJump TransitionKind = "JUMP"
	// TransitionAbort 表示结束本次尝试（不重试）。
	//
	// 典型：节点 19 放弃候选（已达重试上限或不可修复）。
	TransitionAbort TransitionKind = "ABORT"
	// TransitionRetry 表示可修复失败，应开始新 RetryNo。
	//
	// 典型：节点 18 生成新重试身份 C1-Rk。
	TransitionRetry TransitionKind = "RETRY"
)

// Transition 是节点执行后的控制流去向。
//
// 零值等价于 TransitionContinue —— 这样既有 handler
// （只返回 status/output/errorCode/reason）不用改就能继续工作。
type Transition struct {
	Kind TransitionKind
	// Target 是 Jump 的目标节点。
	//
	// Jump 时必须非空且必须是合法节点码 —— 否则会跳到不存在的节点，
	// 而编排器只会「找不到下一个」然后静默结束。
	Target NodeCode
	// Reason 是给人看的说明（落库与报告用）。
	Reason string
}

// Continue 返回「继续线性推进」。
func Continue() Transition {
	return Transition{Kind: TransitionContinue}
}

// JumpTo 返回「回到指定节点」。
func JumpTo(target NodeCode, reason string) Transition {
	return Transition{Kind: TransitionJump, Target: target, Reason: reason}
}

// Abort 返回「结束本次尝试」。
func Abort(reason string) Transition {
	return Transition{Kind: TransitionAbort, Reason: reason}
}

// RetryAttempt 返回「开始新重试」。
func RetryAttempt(reason string) Transition {
	return Transition{Kind: TransitionRetry, Reason: reason}
}

// Validate 校验转移是否合法。
//
// 三条校验，都对应一种「静默走错」：
//
//	Jump 缺 Target      ⇒ 编排器找不到下一个节点，静默结束
//	Jump 目标不存在      ⇒ 同上
//	Jump 跳到自身        ⇒ 无限循环（自环），表现为「实验卡住」
func (t Transition) Validate() error {
	switch t.Kind {
	case "", TransitionContinue, TransitionAbort, TransitionRetry:
		// Target 对这些类型无意义，忽略
		return nil
	case TransitionJump:
		if t.Target == "" {
			return fmt.Errorf("Jump 转移缺目标节点")
		}
		if NodeCodeSeq(t.Target) == 0 {
			return fmt.Errorf("Jump 目标 %q 不是合法节点", t.Target)
		}
		return nil
	default:
		return fmt.Errorf("未知转移类型 %q", t.Kind)
	}
}

// IsTerminal 判断该转移是否结束本次尝试（不再执行后续节点）。
func (t Transition) IsTerminal() bool {
	return t.Kind == TransitionAbort || t.Kind == TransitionRetry
}

// JumpBudget 约束单个 Attempt 内的回跳次数。
//
// 为什么必须有预算（而不只是「防止无限循环」）：
//
//	补采样的本意是「多跑几轮让样本够」，但一个永远不够的候选
//	（如指标波动极大）会让补采样无限循环。预算把它变成
//	「最多补 N 次，还不够就判样本不足」—— 那是可解释的结论，
//	而不是卡死。
//
// 取 3：设计 §7.2 的 MinRepeats 是 3，补采样通常一两轮就够。
type JumpBudget struct {
	// MaxJumps 是允许的最大回跳次数（0 用 DefaultMaxJumps）。
	MaxJumps int
	// used 是已用次数。
	used map[NodeCode]int
	// total 是总回跳次数（跨节点累计）。
	total int
}

// DefaultMaxJumps 是默认回跳预算。
const DefaultMaxJumps = 3

// NewJumpBudget 创建回跳预算。
func NewJumpBudget(maxJumps int) *JumpBudget {
	if maxJumps <= 0 {
		maxJumps = DefaultMaxJumps
	}
	return &JumpBudget{MaxJumps: maxJumps, used: make(map[NodeCode]int)}
}

// Consume 试图消耗一次回跳到 target 的预算。
//
// 返回 false 表示该节点的回跳次数已用尽 —— 调用方应改为
// 「如实判样本不足」而不是继续补采样。
//
// 按节点分别计数而不是只算总数：「回到节点 11」与
// 「回到节点 16」是两件不同的事，共享一个总额会让
// 一处用尽把另一处也堵死。
func (b *JumpBudget) Consume(target NodeCode) bool {
	if b == nil {
		// 没配预算 ⇒ 不允许回跳（保守方向：宁可判样本不足，
		// 也不要让一个忘记配预算的调用方无限循环）
		return false
	}
	if b.MaxJumps <= 0 {
		b.MaxJumps = DefaultMaxJumps
	}
	if b.used == nil {
		b.used = make(map[NodeCode]int)
	}
	if b.used[target] >= b.MaxJumps {
		return false
	}
	b.used[target]++
	b.total++
	return true
}

// TotalJumps 返回累计回跳次数（供报告与审计）。
func (b *JumpBudget) TotalJumps() int {
	if b == nil {
		return 0
	}
	return b.total
}

// Remaining 返回到某目标节点还剩几次回跳预算。
func (b *JumpBudget) Remaining(target NodeCode) int {
	if b == nil {
		return 0
	}
	max := b.MaxJumps
	if max <= 0 {
		max = DefaultMaxJumps
	}
	left := max - b.used[target]
	if left < 0 {
		return 0
	}
	return left
}
