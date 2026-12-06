package warmup

import (
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 internal/warmup 的判定规则单测（分流逻辑的唯一实现）。

func TestClassifyReason(t *testing.T) {
	cases := []struct {
		name   string
		reason string
		want   Kind
	}{
		{"依赖不可达", "dial tcp 127.0.0.1:9042: connect: connection refused", KindDependency},
		{"候选崩溃（Go panic）", "panic: runtime error: index out of range", KindCandidateDefect},
		{"程序未启动", "program not started: ./app missing", KindProgramNotStarted},
		{"部署失败", "deploy failed: image pull backoff", KindProgramNotStarted},
		{"瞬时超时", "first round timeout", KindTransient},
		{"认不出", "something entirely new happened", KindUnspecified},
		{
			// 顺序敏感：依赖进程自己 panic 时不得归罪候选。
			name:   "依赖报错里带 panic",
			reason: "dependency unavailable: upstream panicked",
			want:   KindDependency,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ClassifyReason(c.reason); got != c.want {
				t.Errorf("ClassifyReason(%q) = %q, want %q", c.reason, got, c.want)
			}
		})
	}
}

func TestIsCandidateAttributable(t *testing.T) {
	cases := []struct {
		kind   Kind
		reason string
		want   bool
	}{
		// 结构化证据优先：依赖类即使带 panic 文案也不归罪候选。
		{KindDependency, "dependency unavailable: panic: boom", false},
		{KindProgramNotStarted, "panic: ", false},
		{KindTransient, "panic: ", false},
		{KindCandidateDefect, "任意文案", true},
		// 无结构化证据时退回关键词。
		{KindUnspecified, "segmentation fault", true},
		{KindUnspecified, "something else", false},
	}
	for _, c := range cases {
		if got := IsCandidateAttributable(c.kind, c.reason); got != c.want {
			t.Errorf("IsCandidateAttributable(%q, %q) = %v, want %v", c.kind, c.reason, got, c.want)
		}
	}
}

func TestKindOfErrorUsesStructuredCodeOnly(t *testing.T) {
	// 结构化码：直接取，不看文案。
	coded := NewCodedError(KindProgramNotStarted, "启动失败", errors.New("exit 1"))
	if k, ok := KindOfError(coded); !ok || k != KindProgramNotStarted {
		t.Errorf("结构化码应识别为 PROGRAM_NOT_STARTED，实际 (%q, %v)", k, ok)
	}
	// 包装后仍可识别（错误链）。
	wrapped := errors.Join(errors.New("上下文"), coded)
	if k, ok := KindOfError(wrapped); !ok || k != KindProgramNotStarted {
		t.Errorf("包装后应仍识别结构化码，实际 (%q, %v)", k, ok)
	}
	// 无结构化码：必须返回 ok=false（不得从文案猜）。
	if k, ok := KindOfError(errors.New("program not started")); ok || k != KindUnspecified {
		t.Errorf("无结构化码时不得猜类别，实际 (%q, %v)", k, ok)
	}
	// nil 安全。
	if k, ok := KindOfError(nil); ok || k != KindUnspecified {
		t.Errorf("nil 应返回 (Unspecified,false)，实际 (%q, %v)", k, ok)
	}
}

func TestCodedErrorUnwrapKeepsCause(t *testing.T) {
	cause := errors.New("底层原因")
	err := NewCodedError(KindDependency, "依赖不可达", cause)
	if !errors.Is(err, cause) {
		t.Errorf("必须保留原始错误链，errors.Is 失败")
	}
	if err.Error() == "" {
		t.Errorf("Error() 不得为空")
	}
}

func TestEffectiveWarmupPolicyDerivation(t *testing.T) {
	cases := []struct {
		name    string
		profile adapter.CapabilityProfile
		want    adapter.WarmupMode
	}{
		{
			name:    "未声明 + 无生命周期 ⇒ 通用默认 WARN",
			profile: adapter.CapabilityProfile{},
			want:    adapter.WarmupModeWarnAndContinue,
		},
		{
			name:    "ONE_SHOT ⇒ WARN",
			profile: adapter.CapabilityProfile{Lifecycle: adapter.LifecycleModeOneShot},
			want:    adapter.WarmupModeWarnAndContinue,
		},
		{
			name:    "LONG_RUNNING ⇒ BLOCK（需等就绪，预热是必要步骤）",
			profile: adapter.CapabilityProfile{Lifecycle: adapter.LifecycleModeLongRunning},
			want:    adapter.WarmupModeBlockOnNotReady,
		},
		{
			name: "显式声明覆盖 Lifecycle 推导",
			profile: adapter.CapabilityProfile{
				Lifecycle: adapter.LifecycleModeLongRunning,
				Warmup:    adapter.WarmupModeWarnAndContinue,
			},
			want: adapter.WarmupModeWarnAndContinue,
		},
		{
			name:    "显式 NONE ⇒ 不支持预热",
			profile: adapter.CapabilityProfile{Warmup: adapter.WarmupModeNone},
			want:    adapter.WarmupModeNone,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.profile.EffectiveWarmupPolicy(); got != c.want {
				t.Errorf("EffectiveWarmupPolicy() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestValidateRejectsIllegalWarmupMode(t *testing.T) {
	p := adapter.CapabilityProfile{Warmup: adapter.WarmupMode("warn")}
	if err := p.Validate(); err == nil {
		t.Errorf("拼写错误的 Warmup 取值必须报错（不得静默当成 NONE）")
	}
	// 合法值不得被误判
	ok := adapter.CapabilityProfile{Warmup: adapter.WarmupModeWarnAndContinue}
	if err := ok.Validate(); err != nil {
		t.Errorf("合法 Warmup 取值不应报错: %v", err)
	}
}

func TestCapabilityOf(t *testing.T) {
	// nil 适配器 + nil manifest：默认 WARN 且支持预热。
	cap := CapabilityOf(nil, nil)
	if cap.Policy != adapter.WarmupModeWarnAndContinue || !cap.Supported || cap.ReadinessGate {
		t.Errorf("默认能力事实错误: %+v", cap)
	}
	// manifest 声明 LONG_RUNNING：BLOCK 策略，但**不是**显式 gate。
	manifest := &adapter.Manifest{
		AdapterID:         "svc",
		CapabilityProfile: &adapter.CapabilityProfile{Lifecycle: adapter.LifecycleModeLongRunning},
	}
	cap = CapabilityOf(nil, manifest)
	if cap.Policy != adapter.WarmupModeBlockOnNotReady {
		t.Errorf("长驻服务策略应为 BLOCK，实际 %q", cap.Policy)
	}
	if cap.ReadinessGate {
		t.Errorf("Lifecycle 推导的 BLOCK 不是「显式声明的 gate」，两者来源不同")
	}
	if cap.Declared {
		t.Errorf("策略来自 Lifecycle 推导时 Declared 应为 false")
	}
	// 适配器接口优先于 manifest（实例比静态声明权威）。
	cap = CapabilityOf(gateStub{}, manifest)
	if !cap.ReadinessGate {
		t.Errorf("Adapter 显式声明 gate 时必须置 ReadinessGate")
	}
	// 声明不支持预热。
	cap = CapabilityOf(supportStub{false}, nil)
	if cap.Supported {
		t.Errorf("Adapter 声明不支持预热时 Supported 应为 false")
	}
}

type gateStub struct{}

func (gateStub) WarmupIsReadinessGate() bool { return true }

type supportStub struct{ support bool }

func (s supportStub) SupportsWarmup() bool { return s.support }

// TestStageOfResult 覆盖结构化阶段信号的提取（缺失/非法 ⇒ Unspecified）。
func TestStageOfResult(t *testing.T) {
	cases := []struct {
		name string
		res  *adapter.Result
		want Stage
	}{
		{"nil 结果", nil, StageUnspecified},
		{"无 Data", &adapter.Result{Status: adapter.StatusFailed}, StageUnspecified},
		{"合法值", &adapter.Result{Data: map[string]interface{}{StageKey: "FIRST_ROUND"}}, StageFirstRound},
		{"小写归一", &adapter.Result{Data: map[string]interface{}{StageKey: " steady_state "}}, StageSteadyState},
		{"非法值", &adapter.Result{Data: map[string]interface{}{StageKey: "ALL"}}, StageUnspecified},
		{"类型不符", &adapter.Result{Data: map[string]interface{}{StageKey: 42}}, StageUnspecified},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := StageOfResult(c.res); got != c.want {
				t.Errorf("StageOfResult = %q, want %q", got, c.want)
			}
		})
	}
}

// TestRunSkipConditions 覆盖两条跳过条件（不执行任何动作）。
func TestRunSkipConditions(t *testing.T) {
	called := false
	run := func() (*adapter.Result, error) {
		called = true
		return nil, nil
	}

	out := Run(Request{WarmupSeconds: 0, Capability: Capability{Supported: true}}, run)
	if !out.Skipped || called {
		t.Errorf("WarmupSeconds=0 应跳过且不执行: %+v called=%v", out, called)
	}

	called = false
	out = Run(Request{WarmupSeconds: 5, Capability: Capability{Supported: false}}, run)
	if !out.Skipped || called {
		t.Errorf("不支持预热应跳过且不执行: %+v called=%v", out, called)
	}
	if out.Err() != nil {
		t.Errorf("跳过不算失败，不得返回 error")
	}
}

// TestClassifyStatusFailure 覆盖「err==nil 但 Status 非 SUCCESS」。
func TestClassifyStatusFailure(t *testing.T) {
	req := Request{WarmupSeconds: 1, Capability: Capability{Supported: true, Policy: adapter.WarmupModeWarnAndContinue}}
	out := Classify(req, &adapter.Result{Status: adapter.StatusFailed, Error: "boom"}, nil)
	if !out.Degraded {
		t.Fatalf("WARN 策略下应降级，实际 %+v", out)
	}
	if out.Kind != KindUnspecified {
		t.Errorf("认不出类别时应如实留空，实际 %q", out.Kind)
	}
	if out.Qualification() == nil {
		t.Errorf("降级必须给出可持久化的告警项（warmup_degraded）")
	}
}
