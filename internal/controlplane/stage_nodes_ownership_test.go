package controlplane

import (
	"context"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件针对 backlog B2「apply/rollback 双层所有权」在**控制面一侧**的表现。
//
// 已核实的两处重复（2026-12-06）：
//
//	stage_nodes_runtime.go:44   节点 7 直接 ApplyConfiguration
//	stage_nodes_runtime.go:52   节点 7 注册 cleanup 去 ApplyRunRollback
//	worker/executor.go:156/176  worker 也 apply / rollback
//
// 唯一正确归属（codex 结论，采纳）：执行层拥有一次执行内
// apply → run → rollback 的原子生命周期；控制面只提交请求、
// 接收结果、记录事实。否则两条路径对同一配置各做一次，
// 计数翻倍、回滚顺序颠倒，且「哪一层对回滚失败负责」无法回答。

// ownershipAdapter 记录 apply/rollback 次数。
//
// 用计数而非布尔：双层所有权的症状是次数变 2。
type ownershipAdapter struct {
	applyCalls    int
	rollbackCalls int
}

func (o *ownershipAdapter) Describe() *adapter.Manifest {
	return &adapter.Manifest{AdapterID: "ownership", CapabilityLevel: adapter.CapabilityBenchmark}
}
func (o *ownershipAdapter) Discover(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) ValidateEnvironment(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) Inspect(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) ApplyConfiguration(*adapter.Context, map[string]interface{}) (*adapter.Result, error) {
	o.applyCalls++
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) Start(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) Stop(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) HealthCheck(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Health: adapter.HealthUnknown}, nil
}
func (o *ownershipAdapter) CollectMetrics(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (o *ownershipAdapter) RollbackConfig(*adapter.Context) (*adapter.Result, error) {
	o.rollbackCalls++
	return adapter.NewSuccessResult(), nil
}

// TestNode7DelegatesApplyToExecutionLayer 是本组核心对照。
//
// 节点 7 在「执行层拥有 apply」的模式下**不得自己 apply**。
// 只有走 `ApplyOwnedByNode` 这种显式声明「本次没有执行层接管」
// 的旧路径时，节点 7 才自己 apply + 注册回滚。
func TestNode7DelegatesApplyToExecutionLayer(t *testing.T) {
	a := &ownershipAdapter{}
	deps := StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Runtime: RuntimeDeps{
			Applier:      a,
			Config:       map[string]interface{}{"level": 2},
			ApplyOwnedBy: ApplyOwnerExecutionLayer,
		},
	}
	h := NewStageHandler(context.Background(), deps)

	_, st, code, reason := h(nil, experiment.NodeApplyRuntimeChange)
	if !st.IsSuccess() {
		t.Fatalf("执行层接管时节点 7 应放行，实际 %s（%s：%s）", st, code, reason)
	}
	if a.applyCalls != 0 {
		t.Fatalf("执行层接管时节点 7 仍 apply 了 %d 次（双层所有权）", a.applyCalls)
	}
}

// TestNode7SelfAppliesWhenDeclared 是对照组：
// 显式声明由节点 7 拥有时，必须真的 apply 一次并注册回滚。
// 没有这一条，把 apply 全删也能让上一条测试通过。
func TestNode7SelfAppliesWhenDeclared(t *testing.T) {
	a := &ownershipAdapter{}
	var registered []experiment.CleanupFunc
	deps := StageDeps{
		Orchestration: OrchestrationDeps{
			RegisterCleanup: func(fn experiment.CleanupFunc) { registered = append(registered, fn) },
		},
		Runtime: RuntimeDeps{
			Applier:      a,
			Config:       map[string]interface{}{"level": 2},
			ApplyOwnedBy: ApplyOwnerNode,
		},
	}
	h := NewStageHandler(context.Background(), deps)

	_, st, _, reason := h(nil, experiment.NodeApplyRuntimeChange)
	if st != experiment.NodePassed {
		t.Fatalf("节点自持模式应成功，实际 %s（%s）", st, reason)
	}
	if a.applyCalls != 1 {
		t.Fatalf("apply 次数 = %d，期望 1", a.applyCalls)
	}
	if len(registered) != 1 {
		t.Fatalf("应注册 1 个回滚动作，实际 %d", len(registered))
	}
	// 回滚动作必须真的调到适配器
	if err := registered[0](nil); err != nil {
		t.Fatalf("回滚动作失败: %v", err)
	}
	if a.rollbackCalls != 1 {
		t.Fatalf("rollback 次数 = %d，期望 1", a.rollbackCalls)
	}
}

// TestNode7RejectsUnknownApplyOwner 验证零值不被默认成「节点自持」。
//
// 零值若默认成 ApplyOwnerNode，新增调用点忘了声明就会静默回到双层所有权。
// 宁可让节点 7 明确失败，也不让「没人声明」变成「节点接管」。
func TestNode7RejectsUnknownApplyOwner(t *testing.T) {
	a := &ownershipAdapter{}
	deps := StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Runtime: RuntimeDeps{
			Applier: a,
			Config:  map[string]interface{}{"level": 2},
			// ApplyOwnedBy 留空 = 未声明
		},
	}
	h := NewStageHandler(context.Background(), deps)

	_, st, code, _ := h(nil, experiment.NodeApplyRuntimeChange)
	if st != experiment.NodeBlocked {
		t.Fatalf("未声明所有权时应 BLOCKED，实际 %s", st)
	}
	if code != "APPLY_OWNER_UNDECLARED" {
		t.Fatalf("机器码 = %q，期望 APPLY_OWNER_UNDECLARED", code)
	}
	if a.applyCalls != 0 {
		t.Fatalf("未声明所有权时不得 apply，实际 %d 次", a.applyCalls)
	}
}

// TestNode7SkipsBeforeOwnerCheck 锁定「先判能力、再判所有权」的顺序。
//
// 两条规则的优先级不是风格问题：
// 适配器根本没 apply 能力时（纯参数化程序），不存在「谁来 apply」，
// 也就无所谓所有权声明。若先判所有权，这类程序会被判 BLOCKED ——
// 用一条为「双层所有权」设的规则去惩罚一个不相干的情形。
//
// 本测试同时是「纵深防御」的反面教材：不能只断言「最终是 SKIPPED」
// 就完事，必须构造「没有 Applier 且 ApplyOwnedBy 也未声明」这个
// 唯一能区分两种顺序的输入。
func TestNode7SkipsBeforeOwnerCheck(t *testing.T) {
	deps := StageDeps{
		Orchestration: OrchestrationDeps{RegisterCleanup: func(experiment.CleanupFunc) {}},
		Runtime: RuntimeDeps{
			// Applier 为 nil，ApplyOwnedBy 也是零值 —— 两种「问题」同时存在
		},
	}
	h := NewStageHandler(context.Background(), deps)

	_, st, code, reason := h(nil, experiment.NodeApplyRuntimeChange)
	if st != experiment.NodeSkipped {
		t.Fatalf("无 apply 能力应 SKIPPED（而非 BLOCKED），实际 %s/%s（%s）", st, code, reason)
	}
	if code != "" {
		t.Fatalf("SKIPPED 不应带机器码，实际 %q", code)
	}
}
