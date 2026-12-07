package optimizer

import (
	"fmt"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件是 N45-g 与 N45（跳过原因体系）的**交叉点**。
//
// # 要守的那条链
//
// N45-g 之后的语义是：取值域未知的参数，平台**不再用假边界改写模型给的值**
// （见 agent.coerceParam）。于是下面这条链变得可达：
//
//	模型给 compaction_threads=999999（提示词已如实说明「取值域未知」，模型只能按
//	  当前值量级判断幅度，给超了是完全可能的）
//	⇒ 平台原样下发（不改写成 0、不钳制）
//	⇒ 目标侧拒绝这个取值
//	⇒ **候选被跳过并记录原因**，本轮继续跑其它候选
//
// 为什么必须钉住最后一格：如果没有它，将来有人改 param_validation 或 coerceParam
// 时，「超范围值」就可能一路穿过到 Benchmark —— 目标根本没改成那个值，测量结果
// 等于基线，而平台把它读成「这个方向没用」。那正是 N46 的病（参数没生效但报成功）
// 借 N45-g 的修复重演一次。
//
// 归因粒度：本用例的第一版断言的是「落到未归因」（当时领域适配器对「目标拒绝取值」
// 没有码）。补上 TARGET_REJECTED_VALUE 之后改为断言具体码 —— 链没变，只是这句话
// 从「需人工判断」变成了可执行的一句话。
//
// # 为什么用替身而不是真的 StarRocks
//
// 这里要验的是**平台侧的处置**（跳过记录、是否进测量、本轮是否失败），不需要真集群。
// 替身的 ApplyConfiguration 与 internal/adapter/starrocks/starrocks.go 的写失败路径
// **同形**：返回 (StatusFailed, nil) 且不带码 —— 目标拒绝取值时它就是那样返回的。

// rejectingDomainAdapter 是「目标侧有自己的合法范围」的适配器替身。
//
// 参数发现给的是配置中心式形态（有当前值、没有边界），而 apply 时目标按自己的能力
// 上限拒绝过大的值 —— 这正是真实 StarRocks BE 的行为：/varz 不告诉你边界，
// 但你写一个它不接受的值，它会拒绝。
type rejectingDomainAdapter struct {
	*fakeAdapter

	// maxAccepted 是目标侧真正接受的取值上限（平台不知道它 —— 数据源里没有）。
	maxAccepted int64
	// benchCalls 是 Benchmark 被调用的次数：基线一次，每个真的进入测量的候选一次。
	benchCalls int
	// applied 记录每次 apply 收到的配置原文（用来断言值没有被改写）。
	applied []map[string]interface{}
}

func (a *rejectingDomainAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Parameters: []adapter.ParameterSchema{
		{Name: "compaction_threads", Type: "integer", Default: "8", Description: "BE 配置", Scope: "be"},
	}}, nil
}

func (a *rejectingDomainAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	a.applied = append(a.applied, cfg)
	for _, key := range adapter.SortedConfigKeys(cfg) {
		n, ok := cfg[key].(int)
		if !ok {
			return adapter.NewFailedResult(fmt.Sprintf("参数 %s 的取值 %v 不是整数", key, cfg[key])), nil
		}
		if int64(n) < 1 || int64(n) > a.maxAccepted {
			// ★ 与 starrocks.go 的 BE 写失败同形：目标回了响应并拒绝。
			// 生产实现（setBEConfig）用 adapter.NewTargetRejection 承载这个事实，
			// 上层据此带上 TARGET_REJECTED_VALUE（N45-g 下游）。
			msg := fmt.Sprintf("BE 参数变更失败: invalid value %d for %s (allowed 1..%d)", n, key, a.maxAccepted)
			rej := adapter.NewTargetRejection(key, 400, msg, nil)
			return adapter.NewFailedResultWithCause(adapter.SkipCauseTargetRejectedValue, rej.Error()), nil
		}
	}
	if ctx.Configuration == nil {
		ctx.Configuration = make(map[string]interface{}, len(cfg))
	}
	for k, v := range cfg {
		ctx.Configuration[k] = v
	}
	return adapter.NewSuccessResult(), nil
}

func (a *rejectingDomainAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	a.benchCalls++
	return adapter.NewSuccessResult(), nil
}

// TestOutOfRangeValueIsSkippedAndNeverMeasured 是 N45-g × N45 的交叉验收。
//
// 断言四件事，缺一条这条链就又断了：
//
//	① 值原样到达 apply（999999，没有被改写成 0 或被钳到某个假上界）；
//	② 目标拒绝 ⇒ 候选被**跳过并记录**（Stage=APPLY + Reason 原文），不是静默 continue；
//	③ 被拒绝的候选**从未进入 Benchmark**（否则就是把「没改成功」测成结论）；
//	④ 一个候选被目标拒绝不判任务失败，本轮继续测其它候选。
func TestOutOfRangeValueIsSkippedAndNeverMeasured(t *testing.T) {
	ad := &rejectingDomainAdapter{fakeAdapter: &fakeAdapter{}, maxAccepted: 4096}
	engine := NewEngine(ad, benchmark.NewEngineWithRounds(1),
		fixedSearcher{configs: []map[string]interface{}{
			// 模型给的候选：远超目标能力（平台没有边界可参考，这是合法输入）
			{"compaction_threads": 999999},
			// 同一轮里的合法候选：用来证明「跳过」不等于「整轮失败」
			{"compaction_threads": 8},
		}},
		benchmark.Workload{}, benchmark.RunSpec{TaskID: "task-n45g-cross"})

	report, err := engine.Run(&Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 2},
		&adapter.Context{ProgramID: "domainless", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("单个候选被目标拒绝是可跳过的，Run 不应失败：%v", err)
	}

	// ① 值原样到达 apply。
	if len(ad.applied) != 2 {
		t.Fatalf("两个候选都应到达 apply，实际 %d 次", len(ad.applied))
	}
	if got, ok := ad.applied[0]["compaction_threads"].(int); !ok || got != 999999 {
		t.Fatalf("模型给的值必须原样下发（N45-g：不许用假边界改写），实际 %v", ad.applied[0]["compaction_threads"])
	}

	// ② 跳过必须有记录，且原因原文保留。
	if report.SkipsTotal != 1 {
		t.Fatalf("应有 1 条跳过记录（被目标拒绝的那个候选），实际 %d 条：%+v", report.SkipsTotal, report.Skips)
	}
	skip := report.Skips[0]
	if skip.Stage != SkipStageApply {
		t.Fatalf("被目标拒绝发生在 apply 阶段，实际阶段 %q", skip.Stage)
	}
	if !strings.Contains(skip.Reason, "invalid value 999999") {
		t.Fatalf("跳过原因必须保留目标拒绝的原文（用户据此判断该换候选还是改目标），实际 %q", skip.Reason)
	}
	if skip.CandidateID == "" {
		t.Fatal("跳过记录必须带 candidate_id：否则用户在事件流里找不到对应的那一条")
	}
	if got, ok := skip.Config["compaction_threads"].(int); !ok || got != 999999 {
		t.Fatalf("跳过记录要保留被拒的配置原文（不是被改写后的值），实际 %v", skip.Config["compaction_threads"])
	}

	// ③ 被拒绝的候选从未进入测量：基线 1 次 + 合法候选 1 次 = 2 次。
	if ad.benchCalls != 2 {
		t.Fatalf("被目标拒绝的候选不得进入 Benchmark：期望 benchCalls=2（基线 1 + 合法候选 1），实际 %d"+
			"（多出来的那次就是「没改成功却被测成结论」）", ad.benchCalls)
	}

	// ④ 本轮继续：跳过 1 个、测成 1 个；报告里不该出现被跳过的那个候选。
	if len(report.Candidates) != 1 {
		t.Fatalf("应只有合法候选进入报告，实际 %d 个：%+v", len(report.Candidates), report.Candidates)
	}
	if got, ok := report.Candidates[0].Candidate.Config["compaction_threads"].(int); !ok || got != 8 {
		t.Fatalf("进入报告的应是合法候选（8），实际 %+v", report.Candidates[0].Candidate.Config)
	}

	// ⑤ 归因必须落到具体码（TARGET_REJECTED_VALUE），且方向正确。
	//
	// 这一格原本是 SkipCauseUnclassified（领域适配器的 apply 写失败不给码）。
	// 现在 N45-g 的结论把「模型给出超范围值」变成**设计上允许的输入**，它的处置
	// 就必须可读：换候选（改幅度），不重试、不怪候选（平台不知道目标的真实边界）。
	if skip.Cause != adapter.SkipCauseTargetRejectedValue {
		t.Fatalf("目标拒绝取值应带 TARGET_REJECTED_VALUE，实际 %q（Reason：%s）", skip.Cause, skip.Reason)
	}
	if skip.Cause.Retriable() {
		t.Fatalf("TARGET_REJECTED_VALUE 不得可重试：同一个值再下发一万次还是被拒，实际 %+v", skip.Cause)
	}
	if skip.Cause.BlamesCandidate() {
		t.Fatalf("TARGET_REJECTED_VALUE 不得怪候选：平台不知道目标的真实边界（N45-g），实际 %+v", skip.Cause)
	}
	if !skip.Cause.NeedsDeclarationAudit() {
		t.Fatalf("TARGET_REJECTED_VALUE 需对账：目标是否有未登记的取值约束要人判，实际 %+v", skip.Cause)
	}
	t.Logf("交叉实测：Stage=%s Cause=%q（处置：需对账 Adapter 声明）SkipsTotal=%d Candidates=%d benchCalls=%d",
		skip.Stage, skip.Cause, report.SkipsTotal, len(report.Candidates), ad.benchCalls)
}
