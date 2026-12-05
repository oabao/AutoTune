package adapter

import (
	"strings"
	"testing"
)

// 本文件是 CapabilityProfile 的 TDD 红灯测试（先写测试，后写实现）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §10 DomainAdapter
// 核心诉求：把「能力有无」升级为「能力分级」，使核心流程能按能力组合决定
// 走哪条路径、跳过哪些节点，而无需认识任何具体程序或技术。

// TestCapabilityProfileZeroValueIsAllNone 钉住空值语义：
// 零值 Profile 必须表示「什么都不能做」，而不是「什么都能做」。
//
// 为什么重要：如果零值表示「全部可用」，任何忘了填 Profile 的 Adapter 都会
// 被当成满能力，核心流程会去调用它根本没实现的方法 —— 这是最危险的默认值方向。
//
// 注意：Go 的零值是空字符串 ""，语言层面做不到「零值就是 NONE」。
// 因此本测试断言的是「Effective* 读出来必须是 NONE」——
// 归一化收在 Effective* 这一层，调用方不需要任何 if 判断。
func TestCapabilityProfileZeroValueIsAllNone(t *testing.T) {
	var p CapabilityProfile

	checks := []struct {
		name string
		got  string
		want string
	}{
		{"Build", string(p.EffectiveBuild()), "NONE"},
		{"Lifecycle", string(p.EffectiveLifecycle()), "NONE"},
		{"Params", string(p.EffectiveParams()), "NONE"},
		{"Config", string(p.EffectiveConfig()), "NONE"},
		{"Source", string(p.EffectiveSource()), "NONE"},
		{"Workload", string(p.EffectiveWorkload()), "NONE"},
		{"Correctness", string(p.EffectiveCorrectness()), "NONE"},
		{"Rollback", string(p.EffectiveRollback()), "NONE"},
		{"Reconciliation", string(p.EffectiveReconciliation()), "NONE"},
	}

	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("零值 CapabilityProfile.%s = %q，想要 %q；零值必须表示「不可用」", c.name, c.got, c.want)
		}
	}
}

// TestCapabilityProfileBlocksWithoutCorrectness 钉住：没有正确性能力必须阻断优化。
//
// 依据：需求文档第 7 节必要条件第 5 条「可判断输出或行为正确」；
// 设计文档 §10.3「correctness === 'NONE' → BLOCKED_MISSING_CORRECTNESS」。
func TestCapabilityProfileBlocksWithoutCorrectness(t *testing.T) {
	p := CapabilityProfile{
		Build:       BuildModeSource,
		Lifecycle:   LifecycleModeOneShot,
		Workload:    WorkloadModeInputArgs,
		Rollback:    RollbackModeVersioned,
		Correctness: CorrectnessModeNone, // 故意缺失
	}

	blocked := p.Blockers()
	if len(blocked) != 1 {
		t.Fatalf("期望恰好 1 个阻断项（缺正确性），实际 %d 个：%v", len(blocked), blocked)
	}
	if blocked[0].Code != BlockerMissingCorrectness {
		t.Errorf("阻断码 = %q，想要 %q", blocked[0].Code, BlockerMissingCorrectness)
	}
	if blocked[0].Field != "Correctness" {
		t.Errorf("阻断字段 = %q，想要 Correctness", blocked[0].Field)
	}
}

// TestCapabilityProfileBlocksWithoutRollback 钉住：没有回滚能力必须阻断优化。
//
// 依据：需求文档第 10 节第 7 条「回滚成功并完成状态核对」是候选接受门禁；
// 设计文档 §10.3「rollback === 'NONE' → BLOCKED_MISSING_ROLLBACK」。
func TestCapabilityProfileBlocksWithoutRollback(t *testing.T) {
	p := CapabilityProfile{
		Build:       BuildModeSource,
		Lifecycle:   LifecycleModeOneShot,
		Workload:    WorkloadModeInputArgs,
		Correctness: CorrectnessModeOutputCompare,
		Rollback:    RollbackModeNone, // 故意缺失
	}

	blocked := p.Blockers()
	if len(blocked) != 1 {
		t.Fatalf("期望恰好 1 个阻断项（缺回滚），实际 %d 个：%v", len(blocked), blocked)
	}
	if blocked[0].Code != BlockerMissingRollback {
		t.Errorf("阻断码 = %q，想要 %q", blocked[0].Code, BlockerMissingRollback)
	}
}

// TestCapabilityProfileBlocksBothWhenBothMissing 钉住：两项都缺时要报两项。
//
// 为什么重要：只报第一项会让用户修完一个又撞一个，体验上像「永远修不完」。
func TestCapabilityProfileBlocksBothWhenBothMissing(t *testing.T) {
	p := CapabilityProfile{
		Build:     BuildModeSource,
		Lifecycle: LifecycleModeOneShot,
		Workload:  WorkloadModeInputArgs,
	}

	blocked := p.Blockers()
	if len(blocked) != 2 {
		t.Fatalf("期望 2 个阻断项，实际 %d 个：%v", len(blocked), blocked)
	}
}

// TestCapabilityProfileFullPasses 钉住：能力齐全时无阻断。
func TestCapabilityProfileFullPasses(t *testing.T) {
	p := CapabilityProfile{
		Build:          BuildModeSource,
		Lifecycle:      LifecycleModeLongRunning,
		Params:         ParamsModeDeclared,
		Config:         ConfigModeFile,
		Source:         SourceModeWritable,
		Workload:       WorkloadModeRequestStream,
		Correctness:    CorrectnessModeBehavioral,
		Rollback:       RollbackModeVersioned,
		Reconciliation: ReconciliationModeProducerConsumer,
	}

	if blocked := p.Blockers(); len(blocked) != 0 {
		t.Fatalf("能力齐全时不应有阻断，实际 %d 个：%v", len(blocked), blocked)
	}
}

// TestCapabilityProfileValidCombosAccepted 钉住 §10.2 合法性矩阵里的 6 种合法组合。
//
// 依据：设计文档 §10.2「能力组合合法性矩阵」。
func TestCapabilityProfileValidCombosAccepted(t *testing.T) {
	cases := []struct {
		name      string
		build     BuildMode
		lifecycle LifecycleMode
	}{
		{"源码+常驻", BuildModeSource, LifecycleModeLongRunning},
		{"源码+一次性", BuildModeSource, LifecycleModeOneShot},
		{"制品+常驻", BuildModeArtifact, LifecycleModeLongRunning},
		{"制品+一次性", BuildModeArtifact, LifecycleModeOneShot},
		{"无构建+常驻", BuildModeNone, LifecycleModeLongRunning},
		{"无构建+一次性", BuildModeNone, LifecycleModeOneShot},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := CapabilityProfile{
				Build:       c.build,
				Lifecycle:   c.lifecycle,
				Workload:    WorkloadModeInputArgs,
				Correctness: CorrectnessModeOutputCompare,
				Rollback:    RollbackModeVersioned,
			}
			if err := p.Validate(); err != nil {
				t.Errorf("合法组合被拒：%v", err)
			}
		})
	}
}

// TestCapabilityProfileInvalidCombosRejected 钉住非法组合必须被拒。
//
// 关键非法组合：lifecycle=ONE_SHOT 但 workload=NONE。
// 一次性执行却没有工作负载定义 = 根本无从执行，属于自相矛盾的能力声明。
func TestCapabilityProfileInvalidCombosRejected(t *testing.T) {
	cases := []struct {
		name    string
		profile CapabilityProfile
		wantSub string
	}{
		{
			name: "一次性执行但无工作负载",
			profile: CapabilityProfile{
				Lifecycle:   LifecycleModeOneShot,
				Workload:    WorkloadModeNone,
				Correctness: CorrectnessModeOutputCompare,
				Rollback:    RollbackModeVersioned,
			},
			wantSub: "Workload",
		},
		{
			name: "常驻执行但无工作负载",
			profile: CapabilityProfile{
				Lifecycle:   LifecycleModeLongRunning,
				Workload:    WorkloadModeNone,
				Correctness: CorrectnessModeOutputCompare,
				Rollback:    RollbackModeVersioned,
			},
			wantSub: "Workload",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.profile.Validate()
			if err == nil {
				t.Fatalf("非法组合未被拒绝，期望错误包含 %q", c.wantSub)
			}
			if !strings.Contains(err.Error(), c.wantSub) {
				t.Errorf("错误信息未提到 %q：%v", c.wantSub, err)
			}
		})
	}
}

// TestCapabilityProfileUnknownModeRejected 钉住：非法枚举值必须被拒。
//
// 为什么重要：能力位是配置/JSON 输入的，拼写错误必须显式报错，
// 不能被静默当成 NONE（那会让合法的 Adapter 神秘地「能力消失」）。
func TestCapabilityProfileUnknownModeRejected(t *testing.T) {
	p := CapabilityProfile{
		Build:       BuildMode("SOURCE_TYPO"),
		Lifecycle:   LifecycleModeOneShot,
		Workload:    WorkloadModeInputArgs,
		Correctness: CorrectnessModeOutputCompare,
		Rollback:    RollbackModeVersioned,
	}

	err := p.Validate()
	if err == nil {
		t.Fatal("非法枚举值未被拒绝")
	}
	if !strings.Contains(err.Error(), "Build") {
		t.Errorf("错误信息未指明是 Build 字段：%v", err)
	}
}

// TestCapabilityProfileSkipsForNone 钉住 capability=NONE 时核心流程应跳过对应节点。
//
// 依据：设计文档 §10.3「capabilities().X === 'NONE' → 核心流程跳过对应节点，
// 流程实例记录 SKIPPED」。这里只验证「跳过判定」本身是纯函数可达的。
func TestCapabilityProfileSkipsForNone(t *testing.T) {
	p := CapabilityProfile{
		Build:          BuildModeNone, // 不构建
		Lifecycle:      LifecycleModeOneShot,
		Workload:       WorkloadModeInputArgs,
		Correctness:    CorrectnessModeOutputCompare,
		Rollback:       RollbackModeVersioned,
		Reconciliation: ReconciliationModeNone, // 无外部依赖
	}

	if !p.SkipStep(StepBuild) {
		t.Error("Build=NONE 时应跳过构建节点")
	}
	if !p.SkipStep(StepReconciliation) {
		t.Error("Reconciliation=NONE 时应跳过对账节点")
	}
	if p.SkipStep(StepWorkload) {
		t.Error("Workload 非 NONE 时不应跳过工作负载节点")
	}
	if p.SkipStep(StepCorrectness) {
		t.Error("Correctness 非 NONE 时不应跳过正确性节点")
	}
}

// TestCapabilityProfileWaitReadyRules 钉住 §10.2 的互斥规则。
//
// 依据：设计文档 §10.2「LONG_RUNNING → 必须 waitReady 后才能 runWorkload；
// ONE_SHOT → 禁止 waitReady」。
func TestCapabilityProfileWaitReadyRules(t *testing.T) {
	longRunning := CapabilityProfile{Lifecycle: LifecycleModeLongRunning}
	if !longRunning.RequiresWaitReady() {
		t.Error("LONG_RUNNING 必须要求 waitReady")
	}

	oneShot := CapabilityProfile{Lifecycle: LifecycleModeOneShot}
	if oneShot.RequiresWaitReady() {
		t.Error("ONE_SHOT 禁止 waitReady")
	}

	none := CapabilityProfile{Lifecycle: LifecycleModeNone}
	if none.RequiresWaitReady() {
		t.Error("Lifecycle=NONE 不应要求 waitReady")
	}
}

// TestCapabilityProfileJSONRoundTrip 钉住 JSON 序列化可用且零值仍为 NONE。
//
// 为什么重要：Manifest 要从 JSON 反序列化（Adapter 声明、外部插件），
// 反序列化后零值保护必须依然成立。
func TestCapabilityProfileJSONRoundTrip(t *testing.T) {
	orig := CapabilityProfile{
		Build:          BuildModeSource,
		Lifecycle:      LifecycleModeLongRunning,
		Params:         ParamsModeDiscoverable,
		Config:         ConfigModeAPI,
		Source:         SourceModeWritable,
		Workload:       WorkloadModeRequestStream,
		Correctness:    CorrectnessModeBehavioral,
		Rollback:       RollbackModeSnapshot,
		Reconciliation: ReconciliationModeProducerConsumer,
	}

	data, err := orig.MarshalJSONStable()
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}

	var back CapabilityProfile
	if err := back.UnmarshalJSONStable(data); err != nil {
		t.Fatalf("反序列化失败：%v（原始 JSON：%s）", err, data)
	}

	if back != orig {
		t.Errorf("往返后不一致：\n原始 = %+v\n还原 = %+v", orig, back)
	}
}
