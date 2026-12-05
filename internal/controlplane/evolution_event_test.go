package controlplane

import (
	"testing"

	"rsi-platform/internal/statemachine"
)

// ============================================================
// PR-4.2：事件优先级与终止原因统一
//
// 为什么要把两者接起来而不是各留一份：
//
//	ResolveStopReason(StopInput) 是「业务结果」——
//	  为什么停？达到目标？预算耗尽？契约失效？
//
//	statemachine.EventKind 是「并发裁决优先级」——
//	  两个事件同时到时，谁生效？
//
// 现在 ResolveStopReason 里写了一条独立的 if 链来做优先级判定，
// 而 statemachine 里也有一套优先级表。两套同时存在时，
// 一旦有人调整其中一处，另一个路径的结论就变了 ——
// 而且这种不一致只在「两个事件恰好并发」时才暴露，
// 平时测试全过，线上偶发。
// ============================================================

// TestResolveEvent_PriorityMatchesStatemachine 验证事件裁决复用通用表。
//
// 不新建 TARGET_REACHED / BUDGET_EXHAUSTED 等 EventKind：
// 它们不参与危险事件抢占（不会有「目标达成」和「用户取消」同时到
// 需要裁决优先级的场景），统一归为 NORMAL 即可。
//
// 新增这几个类型的坏处：优先级表要跟着扩，
// 而它们的优先级填多少都是拍脑袋 —— 拍出来的数字没有业务含义。
func TestResolveEvent_PriorityMatchesStatemachine(t *testing.T) {
	// 契约失效压过一切
	if got := ResolveEvent(StopInput{
		ContractMismatch: true,
		CancelRequested:  true,
		RollbackFailed:   true,
	}); got != statemachine.EventContractMismatch {
		t.Errorf("契约不一致应胜出，实际 %s", got)
	}

	// 回滚失败压过取消
	if got := ResolveEvent(StopInput{
		RollbackFailed:  true,
		CancelRequested: true,
	}); got != statemachine.EventRollbackFail {
		t.Errorf("回滚失败应压过取消，实际 %s", got)
	}

	// 取消压过普通完成
	if got := ResolveEvent(StopInput{
		CancelRequested: true,
		TargetReached:   true,
	}); got != statemachine.EventCancel {
		t.Errorf("取消应压过目标达成，实际 %s", got)
	}

	// 三个完成类原因都是 NORMAL
	for _, in := range []StopInput{
		{TargetReached: true},
		{BudgetExhausted: true},
		{NoImprovementLimitHit: true},
	} {
		if got := ResolveEvent(in); got != statemachine.EventNormal {
			t.Errorf("正常完成类原因应为 NORMAL，实际 %s（输入 %+v）", got, in)
		}
	}

	// 什么都没发生
	if got := ResolveEvent(StopInput{}); got != statemachine.EventNormal {
		t.Errorf("无事件时应为 NORMAL，实际 %s", got)
	}
}

// TestResolveEvent_ConsistentWithResolve 验证自建链与通用裁决结论一致。
//
// 这是「统一」的可执行证明：
//
//	对任意输入，ResolveEvent 的结果必须等于
//	用 statemachine.Resolve 两两裁决全部事件的结果。
//
// 两边不一致就说明有一处漏改 —— 而漏改的那处，
// 平时不报错，只在并发场景下给出不同结论。
func TestResolveEvent_ConsistentWithResolve(t *testing.T) {
	// 枚举 2^4 = 16 种组合（rollback/cancel/target/budget 四个位）
	for mask := 0; mask < 16; mask++ {
		in := StopInput{
			RollbackFailed:  mask&1 != 0,
			CancelRequested: mask&2 != 0,
			TargetReached:   mask&4 != 0,
			BudgetExhausted: mask&8 != 0,
		}

		// 逐项收集事件，再用通用 Resolve 两两合并
		acc := statemachine.EventNormal
		if in.TargetReached || in.BudgetExhausted {
			acc = statemachine.Resolve(acc, statemachine.EventNormal)
		}
		if in.CancelRequested {
			acc = statemachine.Resolve(acc, statemachine.EventCancel)
		}
		if in.RollbackFailed {
			acc = statemachine.Resolve(acc, statemachine.EventRollbackFail)
		}

		if got := ResolveEvent(in); got != acc {
			t.Errorf("mask=%d：ResolveEvent=%s，通用裁决=%s（不一致）", mask, got, acc)
		}
	}
}

// TestStopReason_ContractMismatchBeatsTarget 验证业务优先级不被事件裁决改变。
//
// 事件是 CONTRACT_MISMATCH，但业务原因必须仍是「契约无效」，
// 不能因为事件优先级高就变成别的。
//
// 反过来也一样：业务上说「达到目标」，不能因为事件是 NORMAL
// 就认为它优先级低而不该终止 —— 事件优先级只用于并发裁决，
// 不决定「要不要终止」。
func TestStopReason_ContractMismatchBeatsTarget(t *testing.T) {
	cases := []struct {
		name string
		in   StopInput
		want EvolutionStopReason
	}{
		{
			name: "契约不一致压过目标达成",
			in:   StopInput{ContractMismatch: true, TargetReached: true},
			want: StopReasonContractInvalid,
		},
		{
			name: "回滚失败压过目标达成",
			in:   StopInput{RollbackFailed: true, TargetReached: true},
			want: StopReasonRollbackFailed,
		},
		{
			name: "取消压过预算耗尽",
			in:   StopInput{CancelRequested: true, BudgetExhausted: true},
			want: StopReasonCancelled,
		},
		{
			name: "仅目标达成",
			in:   StopInput{TargetReached: true},
			want: StopReasonTargetReached,
		},
		{
			name: "仅预算耗尽",
			in:   StopInput{BudgetExhausted: true},
			want: StopReasonBudgetExhausted,
		},
		{
			name: "仅无改进",
			in:   StopInput{NoImprovementLimitHit: true},
			want: StopReasonNoImprovement,
		},
		{
			name: "什么都没发生",
			in:   StopInput{},
			want: StopReasonNone,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ResolveStopReason(c.in); got != c.want {
				t.Errorf("期望 %s，实际 %s", c.want, got)
			}
		})
	}
}

// TestStopReasonToEvent_Mapping 验证业务原因到事件的映射表完整。
//
// 每种终止原因都必须能映射到一个事件 ——
// 漏映射的话，落库时 EventKind 是空串，审计记录出现
// 「这次迁移不知道因为什么事件触发」的空洞。
func TestStopReasonToEvent_Mapping(t *testing.T) {
	want := map[EvolutionStopReason]statemachine.EventKind{
		StopReasonTargetReached:    statemachine.EventNormal,
		StopReasonNoImprovement:    statemachine.EventNormal,
		StopReasonBudgetExhausted:  statemachine.EventNormal,
		StopReasonContractInvalid:  statemachine.EventContractMismatch,
		StopReasonRollbackFailed:   statemachine.EventRollbackFail,
		StopReasonCancelled:        statemachine.EventCancel,
	}

	// 除 None（未终止）外，所有已知原因都必须有映射
	all := []EvolutionStopReason{
		StopReasonTargetReached, StopReasonNoImprovement, StopReasonBudgetExhausted,
		StopReasonContractInvalid, StopReasonRollbackFailed, StopReasonCancelled,
	}
	for _, r := range all {
		ev, ok := want[r]
		if !ok {
			t.Fatalf("测试本身漏了 %s", r)
		}
		if got := EventKindOfStopReason(r); got != ev {
			t.Errorf("%s 应映射到 %s，实际 %s", r, ev, got)
		}
	}

	// 未终止不应映射出任何事件（否则会把「还没停」写成一次迁移）
	if got := EventKindOfStopReason(StopReasonNone); got != "" {
		t.Errorf("StopReasonNone 不应映射到事件，实际 %s", got)
	}
}

// TestPauseIsNotStopReason 验证暂停不是终止原因。
//
// 暂停不进入终态、不释放预算、不影响连续无改进计数。
// 如果把它塞进 StopReason，它就会被当作「结束了」来落库，
// 暂停中的任务再也恢复不了。
func TestPauseIsNotStopReason(t *testing.T) {
	// ResolveEvent 里没有暂停位：StopInput 不含 PauseRequested 字段
	// （编译期保证 —— 加这个字段需要同时想清楚「暂停后状态往哪走」）
	in := StopInput{}
	if got := ResolveEvent(in); got != statemachine.EventNormal {
		t.Errorf("暂停不应出现在终止事件裁决里，实际 %s", got)
	}
}
