package controlplane

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// ============================================================
// PR ②-3：假设生成、风险与可证伪校验（节点 3-6）
//
// 节点 3：生成一个或多个候选假设
// 节点 4：记录证据、机制、预期方向和风险
// 节点 5：执行风险、约束和可证伪校验（含 NEEDS_USER_INPUT 出口）
// 节点 6：确定变更类型（参数/配置/运行时/源码/制品）
//
// 这一节的核心不是「怎么生成假设」，而是「怎么拒掉坏假设」。
//
// 一次无效假设的代价：占用预算 → 跑完实验 → 得出「没改进」→
// 但真正的原因可能是「这个参数程序根本不读」「这个变更物化不了」
// 「指标方向写反了」。而系统会把这次当成「这个方向不行」记录下来，
// 几十次之后断定「没有优化空间」。
// ============================================================

// TestValidateHypothesis_RejectsNoObservableMetric 验证没有可观测指标的假设被拒。
//
// 「改这里会更快」不是假设，是愿望。
// 没有指标就无法判定证实还是证伪，实验做完了也不知道结论是什么。
func TestValidateHypothesis_RejectsNoObservableMetric(t *testing.T) {
	h := HypothesisDraft{
		ID:        "hyp_1",
		Claim:     "减少一次内存拷贝会更快",
		Mechanism: "避免 buf 复制",
		Change:    CandidateChange{Type: ChangeParameter, Parameter: "buffer.copy", NewValue: 0},
		// ExpectedEffects 为空
		Falsification: FalsificationRule{Metric: "latency_p99", Direction: DirectionLower},
	}

	res := ValidateHypothesis(h, testContract("SOURCE"), testCapability())
	if res.OK {
		t.Fatal("没有可观测指标的假设不应通过")
	}
	if res.Reason == "" {
		t.Error("必须说明拒绝原因")
	}
	if res.Code != "NO_OBSERVABLE_METRIC" {
		t.Errorf("错误码应为 NO_OBSERVABLE_METRIC，实际 %s", res.Code)
	}
}

// TestValidateHypothesis_RejectsNoDirection 验证缺方向被拒。
//
// 「改了这个指标会变」不构成预期 —— 变好还是变坏？
// 没有方向，「改进」这个词就没有定义。
func TestValidateHypothesis_RejectsNoDirection(t *testing.T) {
	h := HypothesisDraft{
		ID:     "hyp_1",
		Claim:  "调整批大小会改变吞吐",
		Change: CandidateChange{Type: ChangeParameter, Parameter: "batch.size", NewValue: 512},
		ExpectedEffects: []ExpectedEffect{
			{Metric: "throughput", Direction: ""}, // 方向缺失
		},
		Falsification: FalsificationRule{Metric: "throughput"},
	}

	res := ValidateHypothesis(h, testContract("SOURCE"), testCapability())
	if res.OK {
		t.Fatal("缺方向的假设不应通过")
	}
	if res.Code != "NO_DIRECTION" {
		t.Errorf("错误码应为 NO_DIRECTION，实际 %s", res.Code)
	}
}

// TestValidateHypothesis_RejectsUnmaterializableChange 验证无法物化的变更被拒。
//
// 「优化算法」听起来很好，但如果程序没有源码写权限，
// 这个变更根本无法变成可执行的东西 —— 生成的候选只能在
// ③ 才发现物化不了，那时已经消耗了排队和执行的开销。
func TestValidateHypothesis_RejectsUnmaterializableChange(t *testing.T) {
	h := HypothesisDraft{
		ID:        "hyp_1",
		Claim:     "把归并排序换成快排",
		Mechanism: "快排常数因子更小，减少比较次数",
		Change: CandidateChange{
			Type:   ChangeSource,
			Source: &SourceChange{File: "sort.go", Patch: "-mergeSort\n+quickSort"},
		},
		ExpectedEffects: []ExpectedEffect{
			{Metric: "latency_p99", Direction: DirectionLower},
		},
		Falsification: FalsificationRule{Metric: "latency_p99", Direction: DirectionLower, Threshold: 5},
	}

	// 能力：源码只可读不可写，无构建能力
	caps := testCapability()
	caps.Build = adapter.BuildModeNone
	caps.Source = adapter.SourceModeReadable
	res := ValidateHypothesis(h, testContract("NONE"), caps)
	if res.OK {
		t.Fatal("源码不可写时应拒绝源码变更")
	}
	if res.Code != "CHANGE_NOT_MATERIALIZABLE" {
		t.Errorf("错误码应为 CHANGE_NOT_MATERIALIZABLE，实际 %s", res.Code)
	}
}

// TestValidateHypothesis_ParameterMustBeValidated 验证参数变更必须在 VALIDATED 列表内。
//
// 这是「参数三态」在 ② 侧的落地：
// 只有 VALIDATED 的参数能进搜索空间，其余（DECLARED/OBSERVED）
// 改了程序可能根本不读 —— 那类实验会得出「改这个没用」的错误结论。
func TestValidateHypothesis_ParameterMustBeValidated(t *testing.T) {
	contract := testContract("SOURCE")
	contract.ValidatedParameters = []SearchableParameter{
		{Name: "worker.count", Type: "int"},
	}

	h := HypothesisDraft{
		ID:        "hyp_1",
		Claim:     "增加 worker 数可提高吞吐",
		Mechanism: "更多并行度可减少排队",
		Change: CandidateChange{
			Type:      ChangeParameter,
			Parameter: "cache.size", // 不在 VALIDATED 列表
			NewValue:  1024,
		},
		ExpectedEffects: []ExpectedEffect{
			{Metric: "throughput", Direction: DirectionHigher},
		},
		Falsification: FalsificationRule{Metric: "throughput", Direction: DirectionHigher, Threshold: 5},
	}

	res := ValidateHypothesis(h, contract, testCapability())
	if res.OK {
		t.Fatal("未验证参数不应通过：改了程序可能根本不读")
	}
	if res.Code != "PARAMETER_NOT_VALIDATED" {
		t.Errorf("错误码应为 PARAMETER_NOT_VALIDATED，实际 %s", res.Code)
	}
}

// TestValidateHypothesis_ParameterInListPasses 验证 VALIDATED 参数可以通过。
func TestValidateHypothesis_ParameterInListPasses(t *testing.T) {
	contract := testContract("SOURCE")
	contract.ValidatedParameters = []SearchableParameter{{Name: "worker.count", Type: "int"}}

	h := HypothesisDraft{
		ID:        "hyp_1",
		Claim:     "增加 worker 数可提高吞吐",
		Mechanism: "更多并行度可减少排队",
		Change: CandidateChange{
			Type: ChangeParameter, Parameter: "worker.count", NewValue: 16,
		},
		ExpectedEffects: []ExpectedEffect{{Metric: "throughput", Direction: DirectionHigher}},
		Falsification: FalsificationRule{
			Metric: "throughput", Direction: DirectionHigher, Threshold: 5, RequiredSamples: 5,
		},
	}

	res := ValidateHypothesis(h, contract, testCapability())
	if !res.OK {
		t.Fatalf("VALIDATED 参数应通过，实际拒绝：%s (%s)", res.Code, res.Reason)
	}
}

// TestCheckFalsifiability_NeedsUserInput 验证缺阈值时返回 NEEDS_USER_INPUT。
//
// 缺阈值是可以补的（用户知道 p99 降多少算有意义），
// 所以不能直接拒 —— 那是把可以解决的问题当成不可解决。
//
// 但 NEEDS_USER_INPUT 不消耗实验预算、不创建候选：
// 否则用户一直不补，预算就被这些「待定」的假设占着。
func TestCheckFalsifiability_NeedsUserInput(t *testing.T) {
	h := HypothesisDraft{
		ID:              "hyp_1",
		Claim:           "减少拷贝降低 p99",
		Change:          CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		ExpectedEffects: []ExpectedEffect{{Metric: "latency_p99", Direction: DirectionLower}},
		Falsification: FalsificationRule{
			Metric:    "latency_p99",
			Direction: DirectionLower,
			// Threshold 缺失
		},
	}

	res := CheckFalsifiability(h, MetricSchemaSet{Metrics: []string{"latency_p99"}}, nil)
	if res.Status != FalsifiableNeedsUserInput {
		t.Errorf("缺阈值应为 NEEDS_USER_INPUT，实际 %s", res.Status)
	}
	if res.ConsumesBudget {
		t.Error("NEEDS_USER_INPUT 不应消耗实验预算")
	}
}

// TestCheckFalsifiability_NotFalsifiable 验证无法观测的假设被拒。
//
// 规则要求观测的指标不在指标集合里 —— 这不是「缺参数」，
// 而是这个假设在这套系统里无法验证。补参数也没用。
func TestCheckFalsifiability_NotFalsifiable(t *testing.T) {
	h := HypothesisDraft{
		ID:     "hyp_1",
		Claim:  "改这里代码更好看",
		Change: CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		ExpectedEffects: []ExpectedEffect{
			{Metric: "code_readability", Direction: DirectionHigher}, // 不可观测
		},
		Falsification: FalsificationRule{
			Metric: "code_readability", Direction: DirectionHigher, Threshold: 1,
		},
	}

	res := CheckFalsifiability(h, MetricSchemaSet{Metrics: []string{"latency_p99", "throughput"}}, nil)
	if res.Status != FalsifiableNot {
		t.Errorf("不可观测的指标应为 NOT_FALSIFIABLE，实际 %s", res.Status)
	}
	if res.ConsumesBudget {
		t.Error("不可证伪的假设不应消耗预算")
	}
}

// TestAssessRisk_IrreversibleRejected 验证不可回滚的变更被拒。
//
// 不可回滚意味着一旦效果不好，环境就永久脏了。
// 这不是「风险高」，是「不能做」—— 有批准也不行，
// 因为批准无法解决「回不去」这件事。
func TestAssessRisk_IrreversibleRejected(t *testing.T) {
	r := AssessRisk(RiskInput{
		ChangeType:     ChangeSource,
		Reversible:     false,
		CorrectnessCov: false,
		BlastRadius:    BlastService,
	})

	if r.Total != RiskReject {
		t.Errorf("不可回滚应判 REJECT，实际 %s", r.Total)
	}
	if r.RequiredApproval {
		t.Error("不可回滚不该靠审批放行：审批无法解决「回不去」")
	}
}

// TestAssessRisk_CorrectnessWithoutCoverage 验证动正确性且无覆盖时被拒。
//
// 「改这个可能改变输出格式，但我们没有正确性校验」
// —— 这种情况下的实验结果不可信：可能快了但结果错了。
func TestAssessRisk_CorrectnessWithoutCoverage(t *testing.T) {
	r := AssessRisk(RiskInput{
		ChangeType:         ChangeSource,
		Reversible:         true,
		CorrectnessCov:     false,
		AffectsCorrectness: true,
		BlastRadius:        BlastService,
	})

	if r.Total != RiskReject {
		t.Errorf("影响正确性且无校验应判 REJECT，实际 %s", r.Total)
	}
	if r.Reason == "" {
		t.Error("必须说明原因")
	}
}

// TestAssessRisk_HighButApprovable 验证高风险可回滚+有覆盖时需审批。
//
// 这类变更不该直接拒（它可能正是最有价值的方向），
// 但必须有审批 —— 因为它影响面大。
func TestAssessRisk_HighButApprovable(t *testing.T) {
	r := AssessRisk(RiskInput{
		ChangeType:         ChangeSource,
		Reversible:         true,
		CorrectnessCov:     true,
		AffectsCorrectness: true,
		BlastRadius:        BlastDependency, // 影响外部依赖
	})

	if r.Total == RiskReject {
		t.Error("可回滚且正确性有覆盖时不应直接拒绝")
	}
	if !r.RequiredApproval {
		t.Error("影响外部依赖时应要求审批")
	}
}

// TestDetermineChangeType 验证节点 6 的变更类型判定与能力位一致。
//
// 判定必须依据 CapabilityProfile，不能凭假设内容猜：
// 源码只读却判成 SOURCE 变更，③ 会尝试写文件然后失败。
func TestDetermineChangeType(t *testing.T) {
	cases := []struct {
		name     string
		change   CandidateChange
		caps     adapter.CapabilityProfile
		wantType ChangeType
		wantOK   bool
	}{
		{
			name:     "参数变更",
			change:   CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
			caps:     adapter.CapabilityProfile{Params: adapter.ParamsModeDeclared},
			wantType: ChangeParameter, wantOK: true,
		},
		{
			name:     "配置变更-文件",
			change:   CandidateChange{Type: ChangeConfig, ConfigKey: "k", ConfigValue: "v"},
			caps:     adapter.CapabilityProfile{Config: adapter.ConfigModeFile},
			wantType: ChangeConfig, wantOK: true,
		},
		{
			name:   "配置变更-不支持",
			change: CandidateChange{Type: ChangeConfig, ConfigKey: "k", ConfigValue: "v"},
			caps:   adapter.CapabilityProfile{Config: adapter.ConfigModeNone},
			wantOK: false,
		},
		{
			name:     "源码变更-可写",
			change:   CandidateChange{Type: ChangeSource, Source: &SourceChange{File: "a.go"}},
			caps:     adapter.CapabilityProfile{Source: adapter.SourceModeWritable, Build: adapter.BuildModeSource},
			wantType: ChangeSource, wantOK: true,
		},
		{
			name:   "源码变更-可读不可写",
			change: CandidateChange{Type: ChangeSource, Source: &SourceChange{File: "a.go"}},
			caps:   adapter.CapabilityProfile{Source: adapter.SourceModeReadable, Build: adapter.BuildModeSource},
			wantOK: false,
		},
		{
			name:     "制品变更-有构建",
			change:   CandidateChange{Type: ChangeArtifact, Artifact: &ArtifactChange{Ref: "img:1"}},
			caps:     adapter.CapabilityProfile{Build: adapter.BuildModeArtifact},
			wantType: ChangeArtifact, wantOK: true,
		},
		{
			name:   "制品变更-无构建",
			change: CandidateChange{Type: ChangeArtifact, Artifact: &ArtifactChange{Ref: "img:1"}},
			caps:   adapter.CapabilityProfile{Build: adapter.BuildModeNone},
			wantOK: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := DetermineChangeType(c.change, c.caps)
			if ok != c.wantOK {
				t.Fatalf("可行性判定应为 %v，实际 %v", c.wantOK, ok)
			}
			if c.wantOK && got != c.wantType {
				t.Errorf("变更类型应为 %s，实际 %s", c.wantType, got)
			}
		})
	}
}

// TestGenerateHypotheses_RejectsDuplicate 验证重复假设被拒且不消耗预算。
//
// 搜索模型已经试过的方向再试一遍，几乎必然得到同样结论 ——
// 而每试一次要花真实预算。
func TestGenerateHypotheses_RejectsDuplicate(t *testing.T) {
	out := DedupeHypotheses(
		[]HypothesisDraft{
			{
				ID:     "h1",
				Change: CandidateChange{Type: ChangeParameter, Parameter: "worker.count", NewValue: 16},
			},
			{
				// 与 h1 等价（同参数同值）
				ID:     "h2",
				Change: CandidateChange{Type: ChangeParameter, Parameter: "worker.count", NewValue: 16},
			},
			{
				ID:     "h3",
				Change: CandidateChange{Type: ChangeParameter, Parameter: "worker.count", NewValue: 32},
			},
		},
		nil,
	)

	if len(out.Unique) != 2 {
		t.Errorf("应去重到 2 条，实际 %d", len(out.Unique))
	}
	if len(out.Duplicates) != 1 {
		t.Errorf("应记录 1 条重复，实际 %d", len(out.Duplicates))
	}
	// 重复的不能算作「消耗预算的候选」
	if out.Duplicates[0].ConsumesBudget {
		t.Error("重复假设不应消耗预算")
	}
}

// TestGenerateHypotheses_RejectsAlreadyTried 验证与历史实验重复的假设被拒。
func TestGenerateHypotheses_RejectsAlreadyTried(t *testing.T) {
	// 历史里试过 worker.count=16
	history := []CandidateChange{
		{Type: ChangeParameter, Parameter: "worker.count", NewValue: 16},
	}

	out := DedupeHypotheses([]HypothesisDraft{
		{
			ID:     "h1",
			Change: CandidateChange{Type: ChangeParameter, Parameter: "worker.count", NewValue: 16},
		},
	}, history)

	if len(out.Unique) != 0 {
		t.Errorf("已试过的变更不应再生成，实际 %d 条", len(out.Unique))
	}
}

// testContract 构造测试用契约视图。
func testContract(buildMode string) HypothesisContract {
	return HypothesisContract{
		ProgramID: "prog_1",
		Capability: adapter.CapabilityProfile{
			Build:  adapter.BuildMode(buildMode),
			Source: adapter.SourceModeWritable,
			Params: adapter.ParamsModeDeclared,
			Config: adapter.ConfigModeFile,
		},
	}
}

// testCapability 返回一份完整能力。
func testCapability() adapter.CapabilityProfile {
	return adapter.CapabilityProfile{
		Build:          adapter.BuildModeSource,
		Source:         adapter.SourceModeWritable,
		Params:         adapter.ParamsModeDeclared,
		Config:         adapter.ConfigModeFile,
		Lifecycle:      adapter.LifecycleModeLongRunning,
		Workload:       adapter.WorkloadModeRequestStream,
		Correctness:    adapter.CorrectnessModeOutputCompare,
		Rollback:       adapter.RollbackModeSnapshot,
		Reconciliation: adapter.ReconciliationModeNone,
	}
}

// TestValidateHypothesis_RejectsNoMechanism 验证缺机制说明被拒。
//
// 没有机制的假设无法从失败中学习：
// 失败了不知道为什么失败，下一组还会生成同样的假设。
// 探索性假设可以没有机制，但必须显式标记 Exploratory。
func TestValidateHypothesis_RejectsNoMechanism(t *testing.T) {
	contract := testContract("SOURCE")
	contract.ValidatedParameters = []SearchableParameter{{Name: "p", Type: "int"}}

	base := HypothesisDraft{
		ID:    "hyp_1",
		Claim: "调整 p 会更快",
		// Mechanism 为空，且未标记 Exploratory
		Change:          CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		ExpectedEffects: []ExpectedEffect{{Metric: "latency_p99", Direction: DirectionLower}},
		Falsification:   FalsificationRule{Metric: "latency_p99", Direction: DirectionLower, Threshold: 5, RequiredSamples: 5},
	}

	res := ValidateHypothesis(base, contract, testCapability())
	if res.OK {
		t.Fatal("缺机制说明应被拒（未标记探索性）")
	}
	if res.Code != "NO_MECHANISM" {
		t.Errorf("错误码应为 NO_MECHANISM，实际 %s", res.Code)
	}

	// 显式标记探索性 → 允许
	base.Exploratory = true
	res2 := ValidateHypothesis(base, contract, testCapability())
	if !res2.OK {
		t.Errorf("标记为探索性后应允许，实际拒绝：%s (%s)", res2.Code, res2.Reason)
	}
}

// TestValidateHypothesis_SourceWritableButNoBuild 验证源码可写但无构建能力被拒。
//
// 这条单独测：源码变更有两个条件（可写 + 能构建）。
// 只测「不可写」的话，删掉「能构建」那道检查也测不出来 ——
// 而这两种失败的业务含义完全不同：
//
//	不可写   → 换不了源码
//	不能构建 → 换了也白换（实验跑的还是旧程序）
func TestValidateHypothesis_SourceWritableButNoBuild(t *testing.T) {
	h := HypothesisDraft{
		ID:        "hyp_1",
		Claim:     "改排序算法",
		Mechanism: "常数因子更小",
		Change: CandidateChange{
			Type:   ChangeSource,
			Source: &SourceChange{File: "sort.go", Patch: "+x"},
		},
		ExpectedEffects: []ExpectedEffect{{Metric: "latency_p99", Direction: DirectionLower}},
		Falsification:   FalsificationRule{Metric: "latency_p99", Direction: DirectionLower, Threshold: 5},
	}

	// 源码可写，但构建能力为 NONE
	caps := testCapability()
	caps.Build = adapter.BuildModeNone
	res := ValidateHypothesis(h, testContract("NONE"), caps)
	if res.OK {
		t.Fatal("源码可写但无法构建时应拒绝：改了也不会变成可执行物")
	}
	if res.Code != "CHANGE_NOT_MATERIALIZABLE" {
		t.Errorf("错误码应为 CHANGE_NOT_MATERIALIZABLE，实际 %s", res.Code)
	}
}

// TestValidateHypothesis_RejectsNoFalsification 验证缺可证伪规则被拒。
func TestValidateHypothesis_RejectsNoFalsification(t *testing.T) {
	contract := testContract("SOURCE")
	contract.ValidatedParameters = []SearchableParameter{{Name: "p", Type: "int"}}

	h := HypothesisDraft{
		ID:              "hyp_1",
		Claim:           "调整 p 会更快",
		Mechanism:       "减少排队",
		Change:          CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		ExpectedEffects: []ExpectedEffect{{Metric: "latency_p99", Direction: DirectionLower}},
		// Falsification.Metric 为空
	}

	res := ValidateHypothesis(h, contract, testCapability())
	if res.OK {
		t.Fatal("缺可证伪规则应被拒")
	}
	if res.Code != "NO_FALSIFICATION" {
		t.Errorf("错误码应为 NO_FALSIFICATION，实际 %s", res.Code)
	}

	// 有指标但缺方向
	h.Falsification.Metric = "latency_p99"
	res2 := ValidateHypothesis(h, contract, testCapability())
	if res2.OK {
		t.Fatal("可证伪规则缺方向也应被拒")
	}
	if res2.Code != "NO_FALSIFICATION" {
		t.Errorf("错误码应为 NO_FALSIFICATION，实际 %s", res2.Code)
	}
}

func TestDetermineChangeTypeUnknownMode(t *testing.T) {
	for _, kind := range []ChangeType{ChangeParameter, ChangeConfig, ChangeRuntime} {
		t.Run(string(kind), func(t *testing.T) {
			for _, caps := range []adapter.CapabilityProfile{
				{}, {Params: "INVALID", Config: "INVALID", Lifecycle: "INVALID"},
			} {
				if _, ok := DetermineChangeType(CandidateChange{Type: kind}, caps); ok {
					t.Errorf("%s allowed for %+v", kind, caps)
				}
			}
		})
	}
}

func TestHypothesisDivertsUnverifiedProfile(t *testing.T) {
	h := HypothesisDraft{
		Mechanism:       "adjust worker count",
		ExpectedEffects: []ExpectedEffect{{Metric: "latency", Direction: DirectionLower}},
		Change:          CandidateChange{Type: ChangeParameter, Parameter: "workers", NewValue: 2},
	}
	for _, value := range []adapter.RollbackMode{"", "INVALID"} {
		caps := testCapability()
		caps.Rollback = value // PARAMETER itself is supported.
		got := ValidateHypothesis(h, HypothesisContract{}, caps)
		if got.OK || got.Code != "CAPABILITY_UNVERIFIED" || !strings.Contains(got.Reason, "Rollback") {
			t.Errorf("Rollback=%q: got %+v", value, got)
		}
	}
}
