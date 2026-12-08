package agentwiring

// ★ 本文件是**有意的重复**，与 internal/agent 下的同名夹具各一份。
//
// 为什么不能共享：留在 Core 的测试仍需这些夹具，而迁出的测试（本包）也需要。
// 若把夹具放到 `internal/agent/` 下的共享包，`corePackages` 会递归把它算作 Core 包，
// 且依赖边按传递闭包计算 ⇒ 「Core → 夹具包 → 具体 Adapter」仍是一条边 —— 方向相反，
// 正是 P1e-B 要消灭的东西。
//
// ⇒ **改动时两处同步**，不要试图合并成一份。
//
// 来源：
//   flakyAdapter        ← internal/agent/candidate_skip_test.go
//   patchStubWith       ← internal/agent/source_e2e_test.go
//   assertEventContains ← internal/agent/agent_bridge_test.go

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

type flakyAdapter struct {
	adapter.Adapter

	failApplyTimes int  // 前 N 次 ApplyConfiguration 返回失败
	failRollback   bool // RollbackConfig 返回失败
	applyCalls     int
	rollbackCalls  int
	failReason     string
}

func (a *flakyAdapter) Describe() *adapter.Manifest { return &adapter.Manifest{} }

// ObserveDependencies 声明「观测过、确认没有外部依赖」（P1-3 T03）。
//
// 为什么这个 fixture 必须实现它：`adapter.Adapter` 接口不含依赖观测，
// 不实现就会被门禁判 UNOBSERVED（「没核对过依赖现状」）并给每个候选挂
// DEPENDENCY_UNOBSERVED —— 于是本文件的断言会看到两条限定，
// 而它要测的只是「回滚未核验」这一条。
//
// 语义上也必须如此：这是一个假适配器（纯计算，没有外部依赖），
// 与 8 个内置 demo 同形。语言类适配器都实现了 DependencyObserver，
// 不实现的话，这个桩就不像它要模拟的那一类。
func (a *flakyAdapter) ObserveDependencies() []adapter.LiveDependencyFact {
	return adapter.NoExternalDependencyFacts()
}
func (a *flakyAdapter) Discover(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{"language": "fake"}}, nil
}
func (a *flakyAdapter) Inspect(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{}}, nil
}
func (a *flakyAdapter) DiscoverParameters(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Parameters: []adapter.ParameterSchema{
			{Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 8,
				Description: "worker 数", Scope: "env", Mutability: "dynamic", Risk: "low"},
		},
	}, nil
}
func (a *flakyAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	a.applyCalls++
	if a.applyCalls <= a.failApplyTimes {
		reason := a.failReason
		if reason == "" {
			reason = "参数 workers=2 不被该程序接受"
		}
		return adapter.NewFailedResult(reason), nil
	}
	adapter.ApplyConfig(ctx, cfg)
	return adapter.NewSuccessResult(), nil
}
func (a *flakyAdapter) ValidateCorrectness(*adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}
func (a *flakyAdapter) Benchmark(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{
		Status:  adapter.StatusSuccess,
		Metrics: map[string]adapter.MetricValue{"latency_ms": {Value: 10, Unit: "ms"}},
	}, nil
}
func (a *flakyAdapter) RollbackConfig(*adapter.Context) (*adapter.Result, error) {
	a.rollbackCalls++
	if a.failRollback {
		return adapter.NewFailedResult("恢复工程文件失败: permission denied"), nil
	}
	return adapter.NewSuccessResult(), nil
}

func patchStubWith(t *testing.T, fn, code string) *httptest.Server {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		patch, _ := json.Marshal(map[string]string{
			"function":  fn,
			"code":      code,
			"rationale": "stub：原样写回目标函数，用于验证链路",
		})
		resp, _ := json.Marshal(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"role": "assistant", "content": string(patch)}},
			},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	})
	return httptest.NewServer(handler)
}

func assertEventContains(t *testing.T, events []string, want string) {
	t.Helper()
	for _, e := range events {
		if strings.Contains(e, want) {
			return
		}
	}
	t.Fatalf("事件流里没有包含 %q 的记录，实际：\n%s", want, strings.Join(events, "\n"))
}
