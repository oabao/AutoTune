package agent

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// TestSetRoundsControlsIterationCount 是「rounds 语义分裂」的验收。
//
// 背景（真机发现的困惑）：Runner 构造时把**优化迭代轮数**写死成 3，而
// CreateTaskRequest.Rounds 只传给了压测引擎。用户传 rounds=1 期待「只迭代一轮」，
// 实际跑满 3 轮、调用 agent 3 次，任务耗时 10 分钟起步 —— 参数名一样、语义不同，
// 用户没有任何办法察觉。
//
// 这条用「发出几轮预算检查」的事件数来数实际迭代次数：每轮开头都会 emit 一条
// 「第 N 轮：Optimizer 生成候选配置…」。比断言 r.rounds 字段更强——它证明的是
// **循环真的按这个数跑**，而不是字段被设了但没被读。
func TestSetRoundsControlsIterationCount(t *testing.T) {
	cases := []struct {
		name        string
		rounds      int
		wantAtLeast int // 至少看到第 N 轮（MaxExperiments 会提前截断，所以是「至少」）
		wantAtMost  int // 绝对不能超过的轮次
	}{
		{"rounds=1 只迭代一轮", 1, 1, 1},
		{"rounds=2 迭代两轮", 2, 2, 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := New(multiShapeLLM(t, 2), &flakyAdapter{}, benchmark.NewEngineWithRounds(1),
				benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-rounds"})
			r.SetTaskID("task-rounds")
			r.SetRounds(tc.rounds)

			var roundMarks []string
			r.SetObserver(func(e optimizer.Event) {
				if containsRoundMark(e.Message) {
					roundMarks = append(roundMarks, e.Message)
				}
			})

			actx := &adapter.Context{ProgramID: "fake", TaskID: "task-rounds", WorkDir: t.TempDir()}
			// MaxExperiments 给足，避免「预算用完提前退出」掩盖轮数问题。
			_, _ = r.Run(&optimizer.Goal{Minimize: []string{"latency_ms"}, MaxExperiments: 10}, actx)

			if len(roundMarks) < tc.wantAtLeast {
				t.Fatalf("应至少迭代 %d 轮，实际看到 %d 条轮次事件：%v",
					tc.wantAtLeast, len(roundMarks), roundMarks)
			}
			if len(roundMarks) > tc.wantAtMost {
				t.Fatalf("迭代轮数超过设置值 %d，实际 %d 轮：%v —— SetRounds 没被循环读到",
					tc.wantAtMost, len(roundMarks), roundMarks)
			}
		})
	}
}

// TestSetRoundsIgnoresNonPositive 验证非法值不会把轮数设成 0（否则任务一轮都不跑）。
func TestSetRoundsIgnoresNonPositive(t *testing.T) {
	r := New(multiShapeLLM(t, 2), &flakyAdapter{}, benchmark.NewEngineWithRounds(1),
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-neg"})
	before := r.rounds

	r.SetRounds(0)
	if r.rounds != before {
		t.Fatalf("SetRounds(0) 不应改变轮数，实际从 %d 变成 %d", before, r.rounds)
	}
	r.SetRounds(-5)
	if r.rounds != before {
		t.Fatalf("SetRounds(-5) 不应改变轮数，实际从 %d 变成 %d", before, r.rounds)
	}
}

// containsRoundMark 判断事件是否为「第 N 轮：Optimizer 生成候选配置…」。
func containsRoundMark(msg string) bool {
	return strings.HasPrefix(msg, "第") &&
		strings.Contains(msg, "轮") &&
		strings.Contains(msg, "Optimizer 生成候选配置")
}
