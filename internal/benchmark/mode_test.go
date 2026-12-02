package benchmark

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件验证「候选评价模式」的三重条件判定与五种 reason（设计 B7 / C8 / F-补1）。
//
// 为什么这一层值得单独测：模式判定是零回归的边界——一旦判错，8 个既有适配器会被
// 拖进 serve 分支（编译期没改、运行期行为变了，最难发现的一类回归）。

// stubAdapter 是模式判定用的最小适配器。
//
// 内嵌 adapter.Adapter 接口承载「本测试用不到的方法」：ResolveEvalMode 只做能力断言
// （LoadDriverOf / ServeEndpointOf），一次都不会调用 Discover / Benchmark 等方法。
// 显式实现 Describe 是因为它被 ServeEngine 的矩阵路径用来构造 lowerIsBetter 表。
type stubAdapter struct {
	adapter.Adapter
	// driver 是压测能力（nil = 未实现 LoadDriver）。
	driver adapter.LoadDriver
	// endpoint 是 serve 端口声明（nil = 未声明端口）。
	endpoint *adapter.ServeEndpoint
	// manifest 是能力声明（nil → 兜底一个最小 Manifest）。
	manifest *adapter.Manifest
}

func (s *stubAdapter) Describe() *adapter.Manifest {
	if s.manifest != nil {
		return s.manifest
	}
	return &adapter.Manifest{AdapterID: "stub"}
}

func (s *stubAdapter) LoadDriver(ctx *adapter.Context) adapter.LoadDriver {
	return s.driver
}

func (s *stubAdapter) ServeEndpoint(ctx *adapter.Context) *adapter.ServeEndpoint {
	return s.endpoint
}

// stubDriver 是模式判定用的空驱动（判定只看接口是否实现，不调用任何方法）。
type stubDriver struct{}

func (stubDriver) BuildLoadPlan(ctx *adapter.Context, spec adapter.LoadSpec) (*adapter.LoadPlan, error) {
	return &adapter.LoadPlan{Command: "true", Protocol: adapter.LoadProtocolV1}, nil
}

func (stubDriver) ProbePath(ctx *adapter.Context) string { return "/" }

func (stubDriver) VerifyProbe(ctx *adapter.Context, body []byte) error { return nil }

// dockerContext 构造「runtime 配了 docker」的上下文。
func dockerContext() *adapter.Context {
	return &adapter.Context{
		ProgramID: "prog-1",
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:20-alpine"},
			Client:  &adapter.Environment{Kind: adapter.EnvDocker, Image: "alpine:3"},
		},
	}
}

func TestResolveEvalModeServeWhenAllConditionsMet(t *testing.T) {
	a := &stubAdapter{
		driver:   stubDriver{},
		endpoint: &adapter.ServeEndpoint{ContainerPort: 8080, Path: "/healthz"},
	}
	got := ResolveEvalMode(a, dockerContext(), false)
	if got.Mode != EvalModeServe {
		t.Fatalf("三重条件都满足时应判 serve，实际 mode=%q reason=%q", got.Mode, got.Reason)
	}
	if !got.IsServe() {
		t.Fatal("IsServe 应与 Mode 保持一致")
	}
	if got.Reason != "" {
		t.Fatalf("走 serve 时 reason 必须为空（否则事件里会出现自相矛盾的文案），实际 %q", got.Reason)
	}
}

func TestResolveEvalModeOnceWithoutLoadDriver(t *testing.T) {
	a := &stubAdapter{endpoint: &adapter.ServeEndpoint{ContainerPort: 8080}}
	got := ResolveEvalMode(a, dockerContext(), false)
	if got.Mode != EvalModeOnce || got.Reason != ReasonNoLoadDriver {
		t.Fatalf("未实现 LoadDriver 应判 once / ReasonNoLoadDriver，实际 mode=%q reason=%q", got.Mode, got.Reason)
	}
}

func TestResolveEvalModeOnceWithoutServeEndpoint(t *testing.T) {
	a := &stubAdapter{driver: stubDriver{}}
	got := ResolveEvalMode(a, dockerContext(), false)
	if got.Mode != EvalModeOnce || got.Reason != ReasonNoServeEndpoint {
		t.Fatalf("未声明 ServeEndpoint 应判 once / ReasonNoServeEndpoint，实际 mode=%q reason=%q", got.Mode, got.Reason)
	}
}

func TestResolveEvalModeOnceWhenRuntimeEnvMissing(t *testing.T) {
	a := &stubAdapter{driver: stubDriver{}, endpoint: &adapter.ServeEndpoint{ContainerPort: 8080}}
	got := ResolveEvalMode(a, &adapter.Context{ProgramID: "prog-1"}, false)
	if got.Mode != EvalModeOnce || got.Reason != ReasonNoRuntimeEnv {
		t.Fatalf("未配置 runtime 应判 once / ReasonNoRuntimeEnv，实际 mode=%q reason=%q", got.Mode, got.Reason)
	}
	// nil Context 同样不能 panic（内置 demo 路径会传 nil）。
	if got = ResolveEvalMode(a, nil, false); got.Mode != EvalModeOnce || got.Reason != ReasonNoRuntimeEnv {
		t.Fatalf("nil Context 应判 once / ReasonNoRuntimeEnv，实际 mode=%q reason=%q", got.Mode, got.Reason)
	}
}

func TestResolveEvalModeOnceWhenRuntimeNotDocker(t *testing.T) {
	a := &stubAdapter{driver: stubDriver{}, endpoint: &adapter.ServeEndpoint{ContainerPort: 8080}}
	actx := dockerContext()
	actx.Environments.Runtime = &adapter.Environment{Kind: adapter.EnvLocal}
	got := ResolveEvalMode(a, actx, false)
	if got.Mode != EvalModeOnce || got.Reason != ReasonRuntimeNotDocker {
		t.Fatalf("runtime 不是 docker 应判 once / ReasonRuntimeNotDocker，实际 mode=%q reason=%q", got.Mode, got.Reason)
	}
}

func TestResolveEvalModeOnceWhenWorkerDispatchEnabled(t *testing.T) {
	a := &stubAdapter{
		driver:   stubDriver{},
		endpoint: &adapter.ServeEndpoint{ContainerPort: 8080},
	}
	got := ResolveEvalMode(a, dockerContext(), true)
	if got.Mode != EvalModeOnce || got.Reason != ReasonWorkerDispatchEnabled {
		t.Fatalf("worker 分发启用时应判 once / ReasonWorkerDispatchEnabled，实际 mode=%q reason=%q", got.Mode, got.Reason)
	}
}

// TestResolveEvalModeReasonsAreDistinct 断言五种 reason 互不相同且非空。
//
// 理由：controlplane 的事件文案直接带 reason，两种原因撞成同一句话时，用户无法判断
// 该去改适配器还是改环境配置（F-补1 的全部意义就在这里）。
func TestResolveEvalModeReasonsAreDistinct(t *testing.T) {
	reasons := []string{
		ReasonNoLoadDriver,
		ReasonNoServeEndpoint,
		ReasonRuntimeNotDocker,
		ReasonWorkerDispatchEnabled,
		ReasonNoRuntimeEnv,
	}
	seen := make(map[string]bool, len(reasons))
	for _, reason := range reasons {
		if reason == "" {
			t.Fatal("reason 不能为空")
		}
		if seen[reason] {
			t.Fatalf("reason 重复：%q", reason)
		}
		seen[reason] = true
	}
}

// TestEvalModeValues 固定两个模式取值的字面量（它们会进 DB / 事件流，不能随手改名）。
func TestEvalModeValues(t *testing.T) {
	if EvalModeOnce != "once" || EvalModeServe != "serve" {
		t.Fatalf("EvalMode 取值必须是 once / serve，实际 %q / %q", EvalModeOnce, EvalModeServe)
	}
}
