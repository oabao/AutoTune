package controlplane

import (
	"os"
	"strings"
	"testing"
)

// TestExecuteWiresRequestRoundsIntoAgentRunner 是「rounds 语义分裂」的接线守卫。
//
// # 为什么用静态检查而不是行为测试
//
// execute() 需要 registry / adapter / benchmark / docker 假实现才能跑起来，用行为测试
// 覆盖这一行的成本远大于它的价值。而这里要守的不变量极其简单且稳定：
// **请求里的 Rounds 必须同时传给「优化迭代轮数」**（压测轮数已在 NewEngineWithRounds 传过）。
//
// 真机背景：Runner 构造时把迭代轮数写死 3，请求的 rounds 只给了压测引擎。
// 用户传 rounds=1 期待「只迭代一轮」，实际跑满 3 轮、调用 3 次 agent，
// 任务耗时 10 分钟起步，且界面上没有任何迹象说明这一点。
//
// 行为层面的正确性由 agent.TestSetRoundsControlsIterationCount 保证（那里真跑循环、
// 数轮次事件）；这条只保证「接线没被删掉」。
func TestExecuteWiresRequestRoundsIntoAgentRunner(t *testing.T) {
	src, err := os.ReadFile("runner.go")
	if err != nil {
		t.Fatalf("读取 runner.go 失败: %v", err)
	}
	body := string(src)

	// 定位 execute 里创建 agent Runner 的那段（ar := agent.New(...) 到下一个 ar.Set 调用块结束）。
	idx := strings.Index(body, "ar := agent.New(")
	if idx < 0 {
		t.Fatal("runner.go 里找不到 ar := agent.New(...)：execute 的结构可能已变化，请更新本守卫")
	}
	// 取创建点之后 2000 字节作为「接线区」，足够覆盖全部 ar.Set* 调用。
	tail := body[idx:]
	if len(tail) > 2000 {
		tail = tail[:2000]
	}
	if !strings.Contains(tail, "ar.SetRounds(rounds)") {
		t.Fatalf("execute 必须把请求的 rounds 传给 agent Runner（ar.SetRounds(rounds)）。\n"+
			"漏了这一行，请求里的 rounds 只影响压测采样数，优化迭代轮数会停在构造默认值 3 ——\n"+
			"用户传 rounds=1 却跑 3 轮、调用 3 次 agent，且界面无任何提示。\n"+
			"创建点附近的代码：\n%s", tail[:min(800, len(tail))])
	}

	// 压测引擎那一侧的接线也要在（两者是同一个 rounds 的两个去处）。
	if !strings.Contains(body, "benchmark.NewEngineWithRounds(rounds)") {
		t.Fatal("execute 必须把 rounds 传给压测引擎（NewEngineWithRounds(rounds)）")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
