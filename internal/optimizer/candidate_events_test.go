package optimizer

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件在**规则引擎**这一侧验收同两条不变量（审计 R1/R2）：
//   - 候选应用失败必须 emit，且文案来自共享构造器（与 agent 侧逐字一致）；
//   - 回滚失败必须中止，不得继续在脏工程上测候选。

// applyFailAdapter 让 ApplyConfiguration 恒定失败（模拟非法参数 / 工程文件只读）。
type applyFailAdapter struct {
	*fakeAdapter
	reason string
}

func (a *applyFailAdapter) ApplyConfiguration(*adapter.Context, map[string]interface{}) (*adapter.Result, error) {
	return adapter.NewFailedResult(a.reason), nil
}

// rollbackFailAdapter 应用成功、回滚恒定失败（模拟权限不足 / 工程文件快照丢失）。
type rollbackFailAdapter struct {
	*fakeAdapter
}

func (a *rollbackFailAdapter) RollbackConfig(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewFailedResult("恢复工程文件失败: permission denied"), nil
}

// TestCandidateApplyFailedTextIsReadable 钉住共享文案的关键要素。
//
// 不逐字断言整句（改措辞是合理的），但必须保留三件事：
// 「应用失败」「已跳过」「不影响其余候选」—— 前两条是定位线索，第三条是给用户的定心丸
// （否则用户会以为整个任务废了）。具体原因必须被带上。
func TestCandidateApplyFailedTextIsReadable(t *testing.T) {
	got := CandidateApplyFailed(adapter.SkipCauseCandidateParamRejected, "参数 workers=2 不被该程序接受")
	// 码与原文必须**同时**出现在文案里：码回答「找谁修」，原文回答「发生了什么」。
	for _, want := range []string{"候选配置应用失败", "已跳过", "不影响其余候选", "workers=2",
		"CANDIDATE_PARAM_REJECTED"} {
		if !strings.Contains(got, want) {
			t.Fatalf("文案缺少 %q：%s", want, got)
		}
	}
	// 回滚失败的文案必须说清「为什么停」，否则用户只看到任务失败。
	rb := CandidateRollbackFailed(errStub("permission denied"))
	for _, want := range []string{"已中止优化", "继续测试会得到不可信数据", "permission denied"} {
		if !strings.Contains(rb, want) {
			t.Fatalf("回滚失败文案缺少 %q：%s", want, rb)
		}
	}
}

// errStub 是可读的 error（避免在断言里塞 errors.New 造成难读的输出）。
type errStub string

func (e errStub) Error() string { return string(e) }

// TestEngineEmitsApplyFailedEvent 验证规则引擎在应用失败时 emit 共享文案。
func TestEngineEmitsApplyFailedEvent(t *testing.T) {
	ad := &applyFailAdapter{fakeAdapter: &fakeAdapter{}, reason: "参数 workers 超出允许范围"}
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}}, benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-apply-fail"})
	log := &eventLog{}
	engine.SetObserver(log.observe)

	// ★ 本用例只关心「apply 失败时是否 emit 了共享文案」，不关心任务终态。
	// N45-c 之后「唯一候选也被跳过」会**中止**（那是正确的：什么都没测成不能出报告），
	// 而 apply 失败事件在 `continue` 之前就已经发出 ⇒ 事件断言仍然成立。
	// 这里显式允许中止，并把「中止 + 事件都在」作为新契约的一部分断言。
	_, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})
	if err == nil {
		t.Fatal("唯一候选 apply 失败 ⇒ 什么都没测成 ⇒ 必须中止（N45-c：不许产出成功状的空报告）")
	}
	want := CandidateApplyFailed(adapter.SkipCauseUnclassified, "参数 workers 超出允许范围")
	if !log.has(want) {
		t.Fatalf("引擎缺少应用失败事件（期望 %q），实际事件：\n%s", want, log.dump())
	}
}

// TestEngineAbortsOnRollbackFailure 验证规则引擎在回滚失败时中止。
func TestEngineAbortsOnRollbackFailure(t *testing.T) {
	ad := &rollbackFailAdapter{fakeAdapter: &fakeAdapter{}}
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{{"workers": 4}}}, benchmark.Workload{},
		benchmark.RunSpec{TaskID: "task-rollback-fail"})
	log := &eventLog{}
	engine.SetObserver(log.observe)

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1},
		&adapter.Context{ProgramID: "fake", WorkDir: t.TempDir()})

	if err == nil {
		t.Fatalf("回滚失败必须中止（否则后续候选都在脏工程上测），实际成功返回")
	}
	if !strings.Contains(err.Error(), "已中止优化") {
		t.Fatalf("错误信息应说明已中止，实际：%v", err)
	}
	if report != nil {
		t.Fatalf("中止时不应返回报告，实际 %d 个候选", len(report.Candidates))
	}
	if !log.has("回滚失败") {
		t.Fatalf("缺少回滚失败事件，实际：\n%s", log.dump())
	}
}
