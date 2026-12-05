package controlplane

import (
	"testing"
)

// ============================================================
// PR ②-2：瓶颈分析与机会模型（节点 1-2）
//
// 节点 1：汇总当前最优、Pareto 集和历史证据
// 节点 2：分析瓶颈和可优化空间
//
// 这是整个 ② 最影响调优效果的节点，也是最容易糊弄的：
// 「分析瓶颈」听起来像 profiling，但很多程序接不进来。
// 关键是不能把「没有 profiling 数据」当成「没有瓶颈」——
// 那会导致系统在真正有优化空间的程序上直接放弃。
// ============================================================

// TestAnalyzeBottleneck_LimitedWithoutProfiling 验证无 profiling 时返回 LIMITED。
//
// 这是本 PR 最重要的一条：
//
//	没有 profiling ≠ 没有瓶颈
//
// 把它当成「无瓶颈」，系统会立刻建议停止 ——
// 而实际可能只是这个程序没接 profiling 能力。
// 正确做法是返回 ANALYSIS_LIMITED，降低候选风险与预算，
// 但不阻断整个任务。
func TestAnalyzeBottleneck_LimitedWithoutProfiling(t *testing.T) {
	an := AnalyzeBottleneck(BottleneckInput{
		// 只给了历史指标，没有 profile/trace。
		//
		// 置信度刻意给到 1.0：这样 best = 1.0×0.6 = 0.6 已接近阈值，
		// 若判定逻辑漏掉 hasProfile 这道检查，就会判成 CONCISE。
		// 给 0.6 的置信度反而测不出（0.6×0.6=0.36 远低于阈值，
		// 删掉检查也判不出 CONCISE）。
		MetricEvidence: []BottleneckEvidence{
			{Kind: EvidenceMetric, Metric: "latency_p99", Value: 100, Scope: "service", Confidence: 1.0},
		},
	})

	// 指标权重 0.6 → best = 0.6，低于 0.7 阈值，
	// 但真正的原因是「没有 profile」，两者都要被判为 LIMITED。
	if an.Status != AnalysisLimited {
		t.Errorf("只有指标证据时应为 ANALYSIS_LIMITED，实际 %s", an.Status)
	}
	// 不能宣称「无机会」
	if an.Confidence >= 0.8 {
		t.Errorf("无 profiling 时置信度不应达到 0.8，实际 %.2f —— 那是编造的把握", an.Confidence)
	}
}

// TestAnalyzeBottleneck_ProfileRaisesConfidence 验证有 profile 时置信度上升。
func TestAnalyzeBottleneck_ProfileRaisesConfidence(t *testing.T) {
	limited := AnalyzeBottleneck(BottleneckInput{
		MetricEvidence: []BottleneckEvidence{
			{Kind: EvidenceMetric, Metric: "latency_p99", Value: 100, Confidence: 0.6},
		},
	})

	full := AnalyzeBottleneck(BottleneckInput{
		MetricEvidence: []BottleneckEvidence{
			{Kind: EvidenceMetric, Metric: "latency_p99", Value: 100, Confidence: 0.6},
		},
		ProfileEvidence: []BottleneckEvidence{
			{Kind: EvidenceProfile, Metric: "cpu.copy_user", Value: 42, Scope: "hot_path", Confidence: 0.9},
			{Kind: EvidenceProfile, Metric: "cpu.syscall", Value: 18, Scope: "hot_path", Confidence: 0.9},
		},
	})

	if full.Status != AnalysisConclusive {
		t.Errorf("有 profile 时应为 CONCISE，实际 %s", full.Status)
	}
	if full.Confidence <= limited.Confidence {
		t.Errorf("有 profile 的置信度应高于只有指标（%.2f vs %.2f）", full.Confidence, limited.Confidence)
	}
}

// TestAnalyzeBottleneck_DependencySaturatedIsHardLimit 验证依赖饱和被判为硬上限。
//
// codex 明确区分三种：
//
//	可通过变更绕开的瓶颈        → 可以生成候选
//	当前工作点的硬容量上限      → 候选不能进 ③，实验会标记 DEPENDENCY_SATURATED
//	环境无效导致的假瓶颈        → 同上
//
// 混为一谈的后果：把「下游队列满了」当成「程序本身慢」，
// 于是让程序更快的改动全部无效 —— 因为瓶颈不在程序里。
// 而这会得出「优化无效」的错误结论。
func TestAnalyzeBottleneck_DependencySaturatedIsHardLimit(t *testing.T) {
	an := AnalyzeBottleneck(BottleneckInput{
		MetricEvidence: []BottleneckEvidence{
			{Kind: EvidenceMetric, Metric: "latency_p99", Value: 500, Confidence: 0.8},
		},
		Dependency: &DependencyContext{
			StableWorkPoint: WorkPoint{
				InputRate: 1000, AcceptedRate: 1000, ProducedRate: 1000,
				QueueGrowth: 50, // 队列持续增长
				Stable:      false,
			},
			SaturationSignals: []SaturationSignal{
				{Kind: "QUEUE_GROWTH", Ref: "dep_queue", Value: 50},
			},
		},
	})

	if len(an.Constraints) == 0 {
		t.Fatal("依赖饱和必须产出至少一条约束")
	}
	found := false
	for _, c := range an.Constraints {
		if c.Kind == ConstraintDependencyCapacity {
			found = true
		}
	}
	if !found {
		t.Errorf("应产出 CONSTRAINT_DEPENDENCY_CAPACITY，实际约束：%+v", an.Constraints)
	}

	// 饱和的依赖不能作为「可绕开的机会」
	for _, op := range an.Opportunities {
		if op.Feasible && op.TargetMetric == "dep_queue" {
			t.Error("依赖饱和不应被当成可绕开的机会")
		}
	}
}

// TestAnalyzeBottleneck_NoEvidenceCannotClaimHighConfidence 验证无证据不能高置信度。
//
// 「我觉得这里慢」不是证据。无证据时置信度必须为 0，
// 否则调用方会拿这个数字当依据生成高风险候选。
func TestAnalyzeBottleneck_NoEvidenceCannotClaimHighConfidence(t *testing.T) {
	an := AnalyzeBottleneck(BottleneckInput{})

	if an.Confidence > 0.2 {
		t.Errorf("无任何证据时置信度应接近 0，实际 %.2f", an.Confidence)
	}
	if an.Status == AnalysisConclusive {
		t.Error("无证据不应判为 CONCISE")
	}
}

// TestEstimateOpportunity_RequiresNoiseFloor 验证机会估计必须给噪声底。
//
// 没有噪声底就无法判断「可检测的最小增益」——
// 而不可检测的改进即使真实存在，实验也证明不了。
// 缺噪声底时应判 Feasible=false 并说明原因。
func TestEstimateOpportunity_RequiresNoiseFloor(t *testing.T) {
	// 缺噪声底
	bad := EstimateOpportunity(OpportunityInput{
		TargetMetric: "latency_p99",
		Direction:    DirectionLower,
		CurrentValue: 100,
		// NoiseFloor 未给（0）
	})
	if bad.Feasible {
		t.Error("缺噪声底时应判不可行：无法判断改进是否可检测")
	}
	if bad.Reason == "" {
		t.Error("必须说明为什么不可行")
	}

	// 给了噪声底：最小可检测增益 = max(2*noise, current*minRelGain)
	good := EstimateOpportunity(OpportunityInput{
		TargetMetric: "latency_p99",
		Direction:    DirectionLower,
		CurrentValue: 100,
		NoiseFloor:   1.5,
		MinRelGain:   0.02, // 相对 2%
	})
	if !good.Feasible {
		t.Fatalf("应判可行，实际不可行：%s", good.Reason)
	}
	// 2*1.5 = 3.0，100*0.02 = 2.0 → 取大者 3.0（绝对量主导）
	if got := good.MinDetectableGain; got != 3.0 {
		t.Errorf("最小可检测增益应为 3.0（max(2×噪声, 当前×相对阈值)），实际 %.2f", got)
	}

	// 相对增益主导的场景：大基数 + 小噪声
	//
	// 这条单独构造才能测出「两者取大」：
	// 上一条里 2×噪声 本来就更大，去掉取大逻辑结果不变。
	big := EstimateOpportunity(OpportunityInput{
		TargetMetric: "latency_p99",
		Direction:    DirectionLower,
		CurrentValue: 10000, // 大基数
		NoiseFloor:   5,     // 2*5 = 10
		MinRelGain:   0.05,  // 10000*0.05 = 500
	})
	if got := big.MinDetectableGain; got != 500 {
		t.Errorf("大基数时相对阈值应主导（期望 500），实际 %.2f —— 只看噪声会让 10ms 的改进被当成有意义", got)
	}
}

// TestEstimateOpportunity_NoiseExceedsHeadroom 验证噪声大于提升空间时不可行。
//
// 如果噪声底本身就超过了「理论最大提升」，那么任何改进
// 都淹没在噪声里 —— 此时实验做多少次都得不出结论。
// 直说不可行比反复烧预算更诚实。
func TestEstimateOpportunity_NoiseExceedsHeadroom(t *testing.T) {
	// 当前 10，噪声 8 → 2*8=16 > 理论可提升量（最多降到 0，即 10）
	op := EstimateOpportunity(OpportunityInput{
		TargetMetric: "err_rate",
		Direction:    DirectionLower,
		CurrentValue: 10,
		NoiseFloor:   8,
		MinRelGain:   0.01,
	})
	if op.Feasible {
		t.Error("噪声超过提升空间时应判不可行")
	}
}

// TestBuildDependencyContext 验证从依赖发现结果构造上下文。
func TestBuildDependencyContext(t *testing.T) {
	ctx := BuildDependencyContext(DependencyDiscovery{
		Topology: []TopologyNode{{ID: "db", Role: "database"}, {ID: "mq", Role: "queue"}},
		DataFlows: []DataFlow{{From: "svc", To: "db", Kind: "write"}},
		Hash:      "sha256:dep",
	}, WorkPoint{InputRate: 1000, AcceptedRate: 1000, ProducedRate: 1000, Stable: true})

	if ctx.TopologyHash != "sha256:dep" {
		t.Errorf("拓扑 hash 应来自 DependencyDiscovery.Hash，实际 %q", ctx.TopologyHash)
	}
	if !ctx.StableWorkPoint.Stable {
		t.Error("工作点应保留 Stable 标记")
	}
	// 工作点稳定且队列不增长 → 无饱和信号
	if len(ctx.SaturationSignals) != 0 {
		t.Errorf("稳定工作点不应产出饱和信号，实际 %+v", ctx.SaturationSignals)
	}

	// 队列增长 → 有饱和信号
	ctx2 := BuildDependencyContext(DependencyDiscovery{Hash: "h"}, WorkPoint{
		InputRate: 1000, AcceptedRate: 1000, ProducedRate: 1000,
		QueueGrowth: 30, Stable: false,
	})
	if len(ctx2.SaturationSignals) == 0 {
		t.Error("队列增长应产出饱和信号")
	}
}

// TestAggregateHistoryEvidence 验证节点 1 汇总历史证据。
//
// 节点 1 的职责是「把已有信息整理成可分析的形状」。
// 它不做判断，只保证信息不丢 —— 尤其「退步组的历史」
// 必须在里面（§4.1 要求保留为历史证据）。
func TestAggregateHistoryEvidence(t *testing.T) {
	ev := AggregateHistoryEvidence(HistoryInput{
		Baseline: OriginalBaseline{
			BaselineID: "base_1",
			Metrics:    map[string]MetricSummary{"latency_p99": {Value: 100}},
		},
		GroupBests: []GroupBest{
			{GroupID: "grp_1", CandidateID: "c1", Score: map[string]float64{"latency_p99": 95}},
			{GroupID: "grp_2", CandidateID: "c2", Score: map[string]float64{"latency_p99": 110}}, // 退步组也要留
		},
		HistoricalBest: HistoricalBest{CandidateID: "c1", Score: map[string]float64{"latency_p99": 95}},
	})

	if ev.Baseline.BaselineID != "base_1" {
		t.Error("基线必须包含")
	}
	// 退步组的历史必须保留（§4.1 不得删除）
	if len(ev.GroupBests) != 2 {
		t.Errorf("两组历史都应保留（含退步组），实际 %d", len(ev.GroupBests))
	}
	if ev.HistoricalBest.CandidateID != "c1" {
		t.Errorf("历史最佳应为 c1，实际 %q", ev.HistoricalBest.CandidateID)
	}
}

// TestOpportunity_NoOpportunityIsStopSuggestionNotTermination 验证无机会只是建议。
//
// codex 明确：Feasible=false 时不能直接宣称任务无优化空间，
// 只能给出「本组 STOP 建议」。最终是否终止由 ①-B 决定。
//
// 因为 ② 只看到本组视野：可能是本组假设方向不对，
// 而不是整个任务没空间。② 直接终止会掐掉还没试过的方向。
func TestOpportunity_NoOpportunityIsStopSuggestionNotTermination(t *testing.T) {
	// 用「高置信 profile 但占比极低」构造：
	// Status 会判为 CONCISE（有 profile 且置信度高），
	// 但因为占比 < 5% 不产出机会 —— 这正是要看的分支。
	an := AnalyzeBottleneck(BottleneckInput{
		ProfileEvidence: []BottleneckEvidence{
			{Kind: EvidenceProfile, Metric: "cpu.idle", Value: 1.0, Confidence: 0.95},
		},
	})

	if an.Status != AnalysisConclusive {
		t.Fatalf("本测试要求走到 CONCISE 分支，实际 %s（置信度 %.2f）", an.Status, an.Confidence)
	}
	if len(an.Opportunities) != 0 {
		t.Fatalf("占比 1%% 不应产出机会，实际 %d 个", len(an.Opportunities))
	}
	if !an.SuggestStop {
		t.Error("证据充分但无机会时，应给出 SuggestStop 建议")
	}
	// 分析结果本身不能携带「终止任务」的语义
	if an.TerminatesTask {
		t.Error("② 不能终止任务：终止由 ①-B 决定")
	}
}

// TestAnalyzeBottleneck_NoOpportunityWithoutProfile 验证无 profile 不产生可行机会。
//
// 指标说「p99 是 100ms」不构成机会 —— 不知道 100ms 花在哪，
// 就无法判断「能降到多少」。凭指标生成候选等于猜，
// 而猜出来的候选会消耗真实预算。
func TestAnalyzeBottleneck_NoOpportunityWithoutProfile(t *testing.T) {
	an := AnalyzeBottleneck(BottleneckInput{
		MetricEvidence: []BottleneckEvidence{
			{Kind: EvidenceMetric, Metric: "latency_p99", Value: 100, Confidence: 0.95},
		},
	})

	for _, op := range an.Opportunities {
		if op.Feasible {
			t.Errorf("只有指标证据时不应产出可行机会，实际 %+v", op)
		}
	}
}

// TestAnalyzeBottleneck_LowShareProfileNotOpportunity 验证低占比项不算机会。
//
// 占比低于 5% 的项：即便完全优化掉，总收益也有限，
// 而实验噪声通常就大于这个量级 —— 投预算进去大概率测不出差异。
func TestAnalyzeBottleneck_LowShareProfileNotOpportunity(t *testing.T) {
	an := AnalyzeBottleneck(BottleneckInput{
		ProfileEvidence: []BottleneckEvidence{
			{Kind: EvidenceProfile, Metric: "cpu.minor_thing", Value: 2.0, Confidence: 0.95}, // 2%
			{Kind: EvidenceProfile, Metric: "cpu.major_thing", Value: 40.0, Confidence: 0.95}, // 40%
		},
	})

	var lowShare *OptimizationOpportunity
	var majorFound bool
	for i := range an.Opportunities {
		if an.Opportunities[i].TargetMetric == "cpu.minor_thing" {
			lowShare = &an.Opportunities[i]
		}
		if an.Opportunities[i].TargetMetric == "cpu.major_thing" {
			majorFound = true
		}
	}
	if majorFound != true {
		t.Error("占比 40% 的项应被判为机会")
	}
	// 低占比项要么不出现，要么标记为不可行
	if lowShare != nil && lowShare.Feasible {
		t.Error("占比 2% 的项不应判为可行机会：优化掉也测不出差异")
	}
}

// TestBuildDependencyContext_QueueGrowthAloneIsSaturation 验证单凭队列增长即判饱和。
//
// 单独测这一条：Stable=false 本身也会产出信号，
// 所以「QueueGrowth>0 但 Stable=true」才能区分两个判断是否都生效。
//
// 实际业务里这个组合是存在的：队列在涨，但吞吐指标仍然稳定
// （因为队列还没满到影响延迟）。此时已经饱和了 ——
// 等延迟真的变差时，程序侧的任何优化都只是在追涨。
func TestBuildDependencyContext_QueueGrowthAloneIsSaturation(t *testing.T) {
	ctx := BuildDependencyContext(DependencyDiscovery{Hash: "h"}, WorkPoint{
		InputRate: 1000, AcceptedRate: 1000, ProducedRate: 1000,
		QueueGrowth: 30,
		Stable:      true, // 吞吐指标看起来稳定
	})

	found := false
	for _, s := range ctx.SaturationSignals {
		if s.Kind == "QUEUE_GROWTH" {
			found = true
		}
	}
	if !found {
		t.Errorf("队列增长本身即构成饱和信号（即使指标看起来稳定），实际信号：%+v", ctx.SaturationSignals)
	}
}

// TestAnalyzeBottleneck_OpportunityMakesNoStopSuggestion 验证有机会时不建议停止。
//
// 有可行机会还建议停止，等于白白放弃已经找到的方向。
func TestAnalyzeBottleneck_OpportunityMakesNoStopSuggestion(t *testing.T) {
	an := AnalyzeBottleneck(BottleneckInput{
		ProfileEvidence: []BottleneckEvidence{
			{Kind: EvidenceProfile, Metric: "cpu.copy_user", Value: 45, Confidence: 0.95},
		},
	})
	if len(an.Opportunities) == 0 {
		t.Fatal("应产出机会")
	}
	if an.SuggestStop {
		t.Error("有可行机会时不应建议停止")
	}
}

// TestAnalyzeBottleneck_TraceOnlyIsLimited 验证只有 trace（无 profile）仍是 LIMITED。
//
// 这条用来钉住 hasProfile 这道检查本身：
//
//	Trace 的权重是 0.85，置信度给 1.0 时 best = 0.85 > 0.7 阈值。
//	如果判定只看「置信度过阈值」，就会误判成 CONCISE ——
//	而 trace 只告诉你「哪个调用慢」，不告诉你「慢在哪条指令」。
//
//	只有 profile 才是机制级证据。两者的区别决定了能不能
//	据此生成「可物化」的候选。
func TestAnalyzeBottleneck_TraceOnlyIsLimited(t *testing.T) {
	an := AnalyzeBottleneck(BottleneckInput{
		OtherEvidence: []BottleneckEvidence{
			{Kind: EvidenceTrace, Metric: "span.db_query", Value: 200, Confidence: 1.0},
		},
	})

	// best = 1.0 × 0.85 = 0.85，已超阈值
	if an.Confidence < 0.7 {
		t.Fatalf("本测试要求置信度超过 0.7 阈值，实际 %.2f", an.Confidence)
	}
	if an.Status != AnalysisLimited {
		t.Errorf("只有 trace 没有 profile 时应为 LIMITED（trace 不说明慢在哪条指令），实际 %s", an.Status)
	}
}
