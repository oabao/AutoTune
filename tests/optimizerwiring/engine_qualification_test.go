package optimizerwiring

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

// 本文件是 N32 P0-2 第 4 步的**端到端**验收：资格限定必须真的出现在报告里，
// 并且不改变「回滚失败不判任务失败」的原语义。
//
// 载体选择：两个适配器跑同一个 fixture（真 rust 工程 + 假产物），唯一差别是
// 外层是否暴露 VerifyRolledBack —— 其余行为（含真的回写 Cargo.toml）完全相同。
// 因此两条用例的差异只可能来自「核验能力」，不会掺进适配器实现差异。

// rollbackWithoutVerify 只暴露 RollbackConfig，**不暴露** VerifyRolledBack。
//
// 这是当前生产里绝大多数适配器的真实形态：会回滚，但没人能核对回滚结果。
// 用内嵌 adapter.Adapter 接口（而不是 *rustadapter.Adapter）来收窄方法集：
// 直接内嵌具体类型会把 VerifyRolledBack 一起提升进来，测的就不是「无核验能力」了。
type rollbackWithoutVerify struct {
	adapter.Adapter
}

func (w *rollbackWithoutVerify) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	rb, ok := w.Adapter.(adapter.ConfigRollbacker)
	if !ok {
		return adapter.NewSuccessResult(), nil
	}
	return rb.RollbackConfig(ctx)
}

// ObserveDependencies / ObserveDependencyStatus 透传被包裹适配器的依赖观测能力。
//
// ★ 必须显式转发（P1-3 T03）：本 fixture 的目的是「**只**隐藏 VerifyRolledBack」，
// 而内嵌 adapter.Adapter 接口会把依赖观测这两个方法一起收窄掉 —— 于是
// `SnapshotDependencies` 拿到 Observed=false，门禁判 UNOBSERVED 并给候选挂
// DEPENDENCY_UNOBSERVED，测出来的差异就掺进了「依赖没核对」这个无关因素。
//
// 也就是说：转发不是为了让测试变绿，是为了让 fixture 恢复它自己声称的语义
// （两条用例的唯一差别只能是核验能力）。
func (w *rollbackWithoutVerify) ObserveDependencies() []adapter.LiveDependencyFact {
	if o, ok := w.Adapter.(adapter.DependencyObserver); ok {
		return o.ObserveDependencies()
	}
	return adapter.NoExternalDependencyFacts()
}

// ObserveDependencyStatus 同上（优先用被包裹适配器自报的观测结论）。
func (w *rollbackWithoutVerify) ObserveDependencyStatus() adapter.DependencyObservation {
	if o, ok := w.Adapter.(adapter.DependencyObservationReporter); ok {
		return o.ObserveDependencyStatus()
	}
	return adapter.PureComputeObservation("测试夹具：被包裹适配器不支持依赖观测，按纯计算处理")
}

// runEngineWithAdapter 用给定适配器跑一次 Engine.Run（1 个候选），返回报告与事件。
func runEngineWithAdapter(t *testing.T, dir string, ad adapter.Adapter) (*optimizer.Report, []string, error) {
	t.Helper()
	actx := &adapter.Context{
		ProgramID:     "rust-demo",
		WorkDir:       dir,
		Configuration: map[string]interface{}{"size": 1000, "workers": 2},
	}
	engine := optimizer.NewEngine(
		ad,
		benchmark.NewEngineWithRounds(3),
		fixedSearcher{configs: []map[string]interface{}{{"opt_level": "z"}}},
		benchmark.Workload{ID: "qual-wl"},
		benchmark.RunSpec{ExperimentID: "exp-qual", TaskID: "task-qual", ProgramID: "rust-demo", AdapterID: "rust-adapter"},
	)
	var messages []string
	engine.SetObserver(func(e optimizer.Event) { messages = append(messages, e.Stage+"|"+e.Message) })
	report, err := engine.Run(&optimizer.Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1}, actx)
	return report, messages, err
}

// TestEngineRun_UnverifiedRollbackBarsQualification 无核验能力 ⇒ 候选带资格限定。
//
// 同时钉住三件事：
//
//	① 任务**不失败**、报告照出 —— 「回滚失败不判任务失败」的原语义不变；
//	② 指标与正确性事实保留 —— 「保留事实」；
//	③ 候选带 ROLLBACK_UNVERIFIED 且 Qualified()=false、不进 Pareto 前沿 —— 「剥夺资格」。
func TestEngineRun_UnverifiedRollbackBarsQualification(t *testing.T) {
	dir, original := newRollbackFixture(t, false)
	ad := &rollbackWithoutVerify{Adapter: rustadapter.New()}

	report, messages, err := runEngineWithAdapter(t, dir, ad)
	if err != nil {
		t.Fatalf("「未核验」不应让任务失败（那会把所有无核验能力的适配器都拒掉）: %v\n事件:\n%s",
			err, strings.Join(messages, "\n"))
	}
	if report == nil || len(report.Candidates) != 1 {
		t.Fatalf("报告与候选必须保留，实际 %+v", report)
	}
	ev := report.Candidates[0]

	// ② 事实保留
	if len(ev.Evaluation.Metrics) == 0 {
		t.Fatal("指标必须保留在报告里（保留事实、剥夺资格）")
	}
	// 非空性前提：分类必须是 VALID —— 否则「没进前沿」可能只是因为它本来就没资格竞争前沿，
	// 那样的断言是空的（这条测试的第一版就踩过：夹具只跑 1 轮，分类是 PROMISING，
	// 「不在前沿」的断言永远成立且什么都没证明）。夹具固定 3 轮（minRoundsForStatisticalVerdict）
	// 才能让分类落到 VALID，使下面的前沿断言真正有内容。
	if ev.Evaluation.Classification != optimizer.ClassValid {
		t.Fatalf("夹具前提不成立：分类应为 %s（否则前沿断言无效），实际 %s",
			optimizer.ClassValid, ev.Evaluation.Classification)
	}

	// ③ 资格剥夺
	if len(ev.Qualifications) != 1 || ev.Qualifications[0].Code != optimizer.QualRollbackUnverified {
		t.Fatalf("候选应带 %s 限定，实际 %+v", optimizer.QualRollbackUnverified, ev.Qualifications)
	}
	if ev.Qualified() {
		t.Fatal("未核验的回滚不得让候选具备评价资格")
	}
	// 唯一的候选是 VALID 却被剔除 ⇒ 前沿必须为空。
	// 这一条同时是「SelectFrontInputs 真的按资格过滤」的端到端证据。
	if len(report.ParetoFront) != 0 {
		ids := make([]string, 0, len(report.ParetoFront))
		for _, f := range report.ParetoFront {
			ids = append(ids, f.Candidate.ID)
		}
		t.Fatalf("资格受限的候选不得进入 Pareto 前沿，实际前沿=%v", ids)
	}
	if !containsMessage(messages, "不具备评价资格") {
		t.Fatalf("必须 emit「不具备评价资格」事件，实际:\n%s", strings.Join(messages, "\n"))
	}
	// 回滚本身仍然真的执行了（限定不是因为没回滚，而是因为没人核对）。
	if got, _ := os.ReadFile(filepath.Join(dir, "Cargo.toml")); string(got) != original {
		t.Fatal("工程文件仍必须被恢复（未核验 ≠ 未回滚）")
	}
}

// TestEngineRun_VerifiedRollbackKeepsQualificationEmpty 对照组：有核验且通过 ⇒ 无资格限定。
//
// 没有这条对照，「给所有候选都挂一条限定」也能让上一条通过。
func TestEngineRun_VerifiedRollbackKeepsQualificationEmpty(t *testing.T) {
	dir, _ := newRollbackFixture(t, false)

	report, messages, err := runEngineWithAdapter(t, dir, rustadapter.New())
	if err != nil {
		t.Fatalf("Engine.Run 不应失败: %v\n事件:\n%s", err, strings.Join(messages, "\n"))
	}
	if report == nil || len(report.Candidates) != 1 {
		t.Fatalf("报告与候选必须存在，实际 %+v", report)
	}
	ev := report.Candidates[0]
	if len(ev.Qualifications) != 0 {
		t.Fatalf("核验通过时不应产生任何资格限定，实际 %+v", ev.Qualifications)
	}
	if !ev.Qualified() {
		t.Fatal("核验通过的候选应具备评价资格")
	}
	// 与上面那条互为对照：同一 fixture、同为 VALID 起点的候选，只差「有没有核验能力」，
	// 前沿成员资格必须相反。没有这条对照，「前沿恒为空」也能让上一条通过。
	if ev.Evaluation.Classification != optimizer.ClassParetoOptimal {
		t.Fatalf("资格未受限的候选应走完 Pareto 排序成为 %s，实际 %s",
			optimizer.ClassParetoOptimal, ev.Evaluation.Classification)
	}
	if len(report.ParetoFront) != 1 || report.ParetoFront[0].Candidate.ID != ev.Candidate.ID {
		t.Fatalf("资格未受限的 VALID 候选必须进入 Pareto 前沿，实际前沿 %d 个", len(report.ParetoFront))
	}
	if containsMessage(messages, "不具备评价资格") {
		t.Fatalf("核验通过时不应 emit 资格受限事件，实际:\n%s", strings.Join(messages, "\n"))
	}
}
