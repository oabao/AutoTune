package worker

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件针对 N46 的执行侧缺口：worker 原先只判 `err != nil`，
// 而适配器 SDK 把「候选参数不合法」表达成 (StatusFailed, nil)（见 adapter.NewFailedResult）。
// 只判 err 会把「参数被拒绝」当成「应用成功」，接着在默认配置上跑一次 Benchmark ——
// 指标等于基线，却记在这个候选名下：有数、有候选、有结论，全是假的。

// rejectedApplyAdapter 是「校验失败但 error 为 nil」的适配器形态。
type rejectedApplyAdapter struct {
	*fakeAdapter
	reason string
}

// ApplyConfiguration 复刻真实适配器的返回形态：Result.Status = FAILED，err = nil。
func (a *rejectedApplyAdapter) ApplyConfiguration(_ *adapter.Context, _ map[string]interface{}) (*adapter.Result, error) {
	a.applyCalls++
	return adapter.NewFailedResult(a.reason), nil
}

// TestExecuteFailsWhenApplyResultIsFailedAndNamesParameter 是本文件的复现用例。
func TestExecuteFailsWhenApplyResultIsFailedAndNamesParameter(t *testing.T) {
	base := newFakeAdapter()
	reason := `py-adapter 未声明参数 "threads"：它不会被注入目标程序（程序将按默认值运行，指标等于基线却报成功，实验结论会失真）；是否想写 "workers"？`
	ad := &rejectedApplyAdapter{fakeAdapter: base, reason: reason}

	ex := NewExecutor(func(string) (adapter.Adapter, error) { return ad, nil })
	res := ex.Execute(admittedJob(JobSpec{ExperimentID: "exp-n46", AdapterID: "py-adapter"}))

	if res.Err() == nil {
		t.Fatal("apply 返回 Status=FAILED 时执行必须失败（否则会在默认配置上跑出「等于基线」的假指标）")
	}
	// 文案必须带上适配器给出的原因：它是唯一说得清「哪个参数、为什么被拒」的地方。
	if !strings.Contains(res.Err().Error(), "threads") {
		t.Fatalf("失败原因应保留适配器的参数级说明，实际 %q", res.Err().Error())
	}
	if !res.Rollback.Attempted {
		t.Fatalf("apply 失败后必须尝试回滚，实际 Rollback = %+v", res.Rollback)
	}
	if base.rollbackCalls != 1 {
		t.Fatalf("回滚次数 = %d，期望 1", base.rollbackCalls)
	}
	if base.applyCalls != 1 {
		t.Fatalf("apply 次数 = %d，期望恰好 1", base.applyCalls)
	}
}
