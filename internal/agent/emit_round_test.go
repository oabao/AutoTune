package agent

import (
	"testing"

	"rsi-platform/internal/optimizer"
)

// TestEmitForwardsRoundToObserver 验证 emit 把 round 透传到 optimizer.Event，
// 且非轮次阶段（round=0）不会被误标成轮次事件。
func TestEmitForwardsRoundToObserver(t *testing.T) {
	var got []optimizer.Event
	r := &Runner{}
	r.SetObserver(func(ev optimizer.Event) { got = append(got, ev) })

	r.emit("optimizer", "status", "ITERATING", 2, "第 2 轮：Optimizer 生成候选配置…")
	r.emit("planner", "status", "DISCOVERING", 0, "正在分析程序…")

	if len(got) != 2 {
		t.Fatalf("应收到 2 个事件，实际 %d", len(got))
	}
	if got[0].Round != 2 {
		t.Errorf("轮次事件 Round 应为 2，实际 %d", got[0].Round)
	}
	if got[0].Role != "optimizer" || got[0].Type != "status" || got[0].Stage != "ITERATING" {
		t.Errorf("轮次事件其它字段不应被改写: %+v", got[0])
	}
	if got[1].Round != 0 {
		t.Errorf("非轮次阶段 Round 应为 0，实际 %d", got[1].Round)
	}
}

// TestEmitRoundProgressCarriesRound 验证自回归循环使用的 emitRoundProgress 把轮次传下去
// （Run 的 for round := 1..N 循环通过它上报每轮进度，前端据此按轮分组）。
func TestEmitRoundProgressCarriesRound(t *testing.T) {
	var got []optimizer.Event
	r := &Runner{}
	r.SetObserver(func(ev optimizer.Event) { got = append(got, ev) })

	for round := 1; round <= 3; round++ {
		r.emitRoundProgress(round, "ITERATING", "第 N 轮生成候选")
	}

	if len(got) != 3 {
		t.Fatalf("应收到 3 个事件，实际 %d", len(got))
	}
	for i, ev := range got {
		if want := i + 1; ev.Round != want {
			t.Errorf("第 %d 个事件 Round 应为 %d，实际 %d", i, want, ev.Round)
		}
		if ev.Role != "optimizer" || ev.Stage != "ITERATING" {
			t.Errorf("emitRoundProgress 应固定 role=optimizer / stage=传入值: %+v", ev)
		}
	}
}

// TestEmitWithoutObserverDoesNotPanic 验证未注入 observer（规则化兜底路径）时 emit 安全 no-op。
func TestEmitWithoutObserverDoesNotPanic(t *testing.T) {
	r := &Runner{}
	r.emit("planner", "status", "CREATED", 0, "无观察者")
	r.emitRoundProgress(1, "OPTIMIZING", "无观察者")
}
