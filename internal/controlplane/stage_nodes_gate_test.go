package controlplane

import (
	"context"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
	"rsi-platform/internal/optimizer"
)

// 本文件覆盖 ④-7c 的三个节点：1（输入校验）/ 3（能力预检）/ 18（重试身份）。
//
// 三者都是「前置检查」类节点，共同约束：**必须复用已有判定函数**，
// 不得在节点里重新实现一遍判定逻辑。重复实现的后果是两套口径各自演化，
// 最后「节点说通过、阶段层说不通过」。

// ---------- 节点 1 validate_input ----------

// TestNode1RejectsHardConstraintViolation 验证硬约束违规被拒。
//
// 复用 ValidateCandidateConstraints —— 不在节点里重写约束判断。
// 断言 VERDICT 与机器码，而不只是「状态不是 PASSED」：
// 违规必须是 REJECTED_HARD_CONSTRAINT，不能笼统判 FAILED，
// 否则 ③ 无法区分「候选不行」与「平台出问题」。
func TestNode1RejectsHardConstraintViolation(t *testing.T) {
	deps := StageDeps{
		Validation: ValidationDeps{
			// 硬约束：latency 必须 <= 100，但候选参数必然违反
			Input: ConstraintCheckInput{
				Candidate: frozenParamCandidate("workers", 4),
				Schema:    []adapter.ParameterSchema{workerSchema()},
				Baseline:  map[string]float64{"latency": 500},
				Goal:      goalWithHardConstraint("latency", "<=", 100),
			},
		},
	}
	h := NewStageHandler(context.Background(), deps)
	_, st, code, reason := h(nil, experiment.NodeValidateInput)

	if st != experiment.NodeFailed {
		t.Fatalf("硬约束违规应 FAILED，实际 %s（%s：%s）", st, code, reason)
	}
	if code != "REJECTED_HARD_CONSTRAINT" {
		t.Fatalf("机器码 = %q，期望 REJECTED_HARD_CONSTRAINT（不能笼统判 FAILED）", code)
	}
}

// TestNode1PassesOnSatisfiedConstraints 是对照组。
//
// 没有这一条，把节点 1 写成「一律 FAILED」也能让上面通过。
func TestNode1PassesOnSatisfiedConstraints(t *testing.T) {
	deps := StageDeps{
		Validation: ValidationDeps{
			Input: ConstraintCheckInput{
				Candidate: frozenParamCandidate("workers", 4),
				Schema:    []adapter.ParameterSchema{workerSchema()},
				Baseline:  map[string]float64{"latency": 50},
				Goal:      goalWithHardConstraint("latency", "<=", 100),
			},
		},
	}
	h := NewStageHandler(context.Background(), deps)
	_, st, code, reason := h(nil, experiment.NodeValidateInput)
	if st != experiment.NodePassed {
		t.Fatalf("合法输入应 PASSED，实际 %s（%s：%s）", st, code, reason)
	}
}

// TestNode1BlockedWhenVerdictIsBlocked 验证「判不了」不冒充「不通过」。
//
// 约束指标缺失时 ValidateCandidateConstraints 返回 BLOCKED。
// 节点必须原样转成 BLOCKED —— 判 FAILED 会让候选被错误淘汰，
// 而根因是基线数据不全，与候选无关。
func TestNode1BlockedWhenVerdictIsBlocked(t *testing.T) {
	deps := StageDeps{
		Validation: ValidationDeps{
			Input: ConstraintCheckInput{
				Candidate: frozenParamCandidate("workers", 4),
				Schema:    []adapter.ParameterSchema{workerSchema()},
				// Baseline 里没有 latency ⇒ 判不了
				Baseline: map[string]float64{},
				Goal:     goalWithHardConstraint("latency", "<=", 100),
			},
		},
	}
	h := NewStageHandler(context.Background(), deps)
	_, st, code, _ := h(nil, experiment.NodeValidateInput)
	if st != experiment.NodeBlocked {
		t.Fatalf("约束指标缺失应 BLOCKED，实际 %s（%s）", st, code)
	}
}

// ---------- 节点 3 preflight ----------

// TestNode3BlocksOnMissingCapability 验证缺能力时 BLOCKED 且带出阻断项。
//
// 复用 adapter.PreflightCapabilities。
// 关键断言是 `Preflight.Blockers` 非空 —— 只断言状态是 BLOCKED
// 无法区分「真的检出了阻断项」与「节点硬编码返回 BLOCKED」。
func TestNode3BlocksOnMissingCapability(t *testing.T) {
	// 注意：**必须**给 CapabilityProfile。
	// 未声明 profile 时 PreflightCapabilities 走「能力未知、不产生阻断」
	// 的兼容分支（preflight.go:101-104）—— 那是刻意的旧 Adapter 兼容，
	// 不是缺陷。要验阻断就得给真实的 profile。
	a := &capabilityAdapter{
		manifest: &adapter.Manifest{
			AdapterID:         "bare",
			CapabilityLevel:   adapter.CapabilityBenchmark,
			CapabilityProfile: &adapter.CapabilityProfile{
				// Correctness/Rollback 留零值 ⇒ Effective 归一到 NONE ⇒ 两个阻断
			},
		},
	}
	deps := StageDeps{Preflight: PreflightDeps{Adapter: a}}
	h := NewStageHandler(context.Background(), deps)

	out, st, code, reason := h(nil, experiment.NodePreflight)
	if st != experiment.NodeBlocked {
		t.Fatalf("缺能力应 BLOCKED，实际 %s（%s：%s）", st, code, reason)
	}
	if code != "ADAPTER_CAPABILITY_BLOCKED" {
		t.Fatalf("机器码 = %q", code)
	}
	so, ok := out.(*StageOutput)
	if !ok || so.Preflight == nil {
		t.Fatalf("必须带出预检结论，实际 %#v", out)
	}
	if len(so.Preflight.Blockers) == 0 {
		t.Fatal("Blockers 为空：无法区分「真的检出阻断」与「硬编码 BLOCKED」")
	}
}

// TestNode3PassesWithRequiredCapabilities 是对照组。
func TestNode3PassesWithRequiredCapabilities(t *testing.T) {
	a := &capabilityAdapter{
		manifest: &adapter.Manifest{
			AdapterID:       "full",
			CapabilityLevel: adapter.CapabilityBenchmark,
			Capabilities:    []string{adapter.CapBenchmark, adapter.CapCorrectnessValidation},
			CapabilityProfile: &adapter.CapabilityProfile{
				Correctness: adapter.CorrectnessModeOutputCompare,
				Rollback:    adapter.RollbackModeSnapshot,
			},
		},
	}
	deps := StageDeps{Preflight: PreflightDeps{Adapter: a}}
	h := NewStageHandler(context.Background(), deps)

	out, st, code, reason := h(nil, experiment.NodePreflight)
	if st != experiment.NodePassed {
		t.Fatalf("能力齐备应 PASSED，实际 %s（%s：%s）", st, code, reason)
	}
	so := out.(*StageOutput)
	if so.Preflight == nil || len(so.Preflight.Blockers) != 0 {
		t.Fatalf("不应有阻断项，实际 %+v", so.Preflight)
	}
}

// TestNode3BlockedWithoutAdapter 验证缺适配器时不假装检过。
func TestNode3BlockedWithoutAdapter(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{})
	_, st, code, _ := h(nil, experiment.NodePreflight)
	if st != experiment.NodeBlocked {
		t.Fatalf("无适配器应 BLOCKED，实际 %s", st)
	}
	if code != "ADAPTER_MISSING" {
		t.Fatalf("机器码 = %q", code)
	}
}

// ---------- 节点 18 create_retry_identity ----------

// TestNode18CreatesRetryIdentity 验证重试身份由已存在的身份推导。
//
// 复用 NewRetryIdentity（candidate_identity.go）—— 不在节点里拼
// "C1-R2" 这种字符串。拼接会漏掉 LogicalID/RootID/ParentID 的一致性，
// 而这三个字段是 ③ 判定「同一个逻辑候选」的依据。
func TestNode18CreatesRetryIdentity(t *testing.T) {
	deps := StageDeps{
		Orchestration: OrchestrationDeps{},
		// 语义核实（candidate_identity.go:94）：NewRetryIdentity 是在
		// **父的 CandidateID 后追加** -R<n>，不是替换已有的 -R 段。
		// 所以 "C1" + retryNo=2 ⇒ "C1-R2"。
		Retry: RetryDeps{
			Parent:  CandidateIdentity{CandidateID: "C1", LogicalID: "C1", RootID: "C1"},
			RetryNo: 2,
		},
	}
	h := NewStageHandler(context.Background(), deps)
	out, st, code, reason := h(nil, experiment.NodeCreateRetryIdentity)
	if st != experiment.NodePassed {
		t.Fatalf("生成重试身份应 PASSED，实际 %s（%s：%s）", st, code, reason)
	}
	so := out.(*StageOutput)
	if so.RetryIdentity == nil {
		t.Fatal("未产出重试身份")
	}
	got := so.RetryIdentity
	if got.CandidateID != "C1-R2" {
		t.Fatalf("ID = %q，期望 C1-R2", got.CandidateID)
	}
	// 这三个字段必须与父身份一致 —— 拼接字符串最容易漏的就是它们
	if got.LogicalID != "C1" || got.RootID != "C1" {
		t.Fatalf("逻辑身份不一致: %+v", got)
	}
	if got.ParentID != "C1" {
		t.Fatalf("ParentID = %q，期望 C1", got.ParentID)
	}
	if got.Kind != RetryCandidate {
		t.Fatalf("Kind = %q，期望 RETRY", got.Kind)
	}
}

// TestNode18BlockedWithoutParent 验证缺父身份时不凭空造一个。
func TestNode18BlockedWithoutParent(t *testing.T) {
	h := NewStageHandler(context.Background(), StageDeps{})
	_, st, code, _ := h(nil, experiment.NodeCreateRetryIdentity)
	if st != experiment.NodeBlocked {
		t.Fatalf("无父身份应 BLOCKED，实际 %s", st)
	}
	if code != "RETRY_PARENT_MISSING" {
		t.Fatalf("机器码 = %q", code)
	}
}

// TestNode18RejectsInvalidRetryNo 验证重试序号非法时拒绝。
//
// retryNo <= 0 会让 NewRetryIdentity 产出一个"重试 0 次"的身份，
// 那等于把普通候选伪装成重试候选。
func TestNode18RejectsInvalidRetryNo(t *testing.T) {
	deps := StageDeps{
		Retry: RetryDeps{
			Parent:  CandidateIdentity{CandidateID: "C1", LogicalID: "C1", RootID: "C1"},
			RetryNo: 0,
		},
	}
	h := NewStageHandler(context.Background(), deps)
	_, st, code, _ := h(nil, experiment.NodeCreateRetryIdentity)
	if st != experiment.NodeFailed {
		t.Fatalf("retryNo=0 应 FAILED，实际 %s", st)
	}
	if code != "RETRY_NO_INVALID" {
		t.Fatalf("机器码 = %q", code)
	}
}

// capabilityAdapter 是只用于 preflight 的最小适配器。
type capabilityAdapter struct {
	manifest *adapter.Manifest
}

func (c *capabilityAdapter) Describe() *adapter.Manifest { return c.manifest }
func (c *capabilityAdapter) Discover(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) ValidateEnvironment(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) Inspect(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) ApplyConfiguration(*adapter.Context, map[string]interface{}) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) Start(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) Stop(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) HealthCheck(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
}
func (c *capabilityAdapter) CollectMetrics(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (c *capabilityAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// frozenParamCandidate 造一个已冻结的参数类候选（ValidateCandidateConstraints
// 第一步就查 Frozen，未冻结一律 INVALID_INPUT）。
func frozenParamCandidate(param string, value any) CandidateRecord {
	return CandidateRecord{
		Identity: CandidateIdentity{CandidateID: "C1", LogicalID: "C1", RootID: "C1"},
		Change:   CandidateChange{Type: ChangeParameter, Parameter: param, NewValue: value},
		Frozen:   true,
	}
}

// workerSchema 是参数 schema 夹具（字段名是 Minimum/Maximum，不是 Min/Max）。
func workerSchema() adapter.ParameterSchema {
	return adapter.ParameterSchema{
		Name: "workers", Type: "integer", Minimum: 1, Maximum: 64,
	}
}

// goalWithHardConstraint 造一个只含单条硬约束的目标。
func goalWithHardConstraint(metric, op string, val float64) optimizer.Goal {
	return optimizer.Goal{
		ID:          "g1",
		Constraints: []optimizer.Constraint{{Metric: metric, Operator: op, Value: val}},
	}
}
