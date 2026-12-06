package controlplane

// N7 的最小复现探针。
//
// 保留此文件的原因是它**只依赖节点函数**，不依赖任何夹具 ——
// 出问题时第一眼就能确认「声明目标工作点是否会崩」。
//
// 注意：探针必须**失败**在 panic 上。早期版本用 `t.Logf("【N7 复现成功】…")`
// 记录 panic 后继续，那种写法在缺陷存在时也是 PASS —— 一个永远绿的探针
// 比没有探针更坏（它会把「已知崩溃」包装成「已验证」）。

import (
	"context"
	"testing"

	"rsi-platform/internal/experiment"
)

func TestN7PanicProbe(t *testing.T) {
	carried := &StageOutput{}
	deps := StageDeps{Verify: VerifyDeps{TargetWorkPoint: 100, WorkPointEvaluator: nil}}

	panicked := false
	var st experiment.NodeStatus
	var code string
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
			}
		}()
		_, st, code, _ = nodeCheckWorkPoint(carried, deps, context.Background(), nil, nil)
	}()

	if panicked {
		t.Fatal("声明目标工作点 + 未注入 evaluator ⇒ panic；必须诚实 BLOCKED")
	}
	if st != experiment.NodeBlocked || code != "WORKPOINT_EVALUATOR_MISSING" {
		t.Fatalf("应 BLOCKED/WORKPOINT_EVALUATOR_MISSING，实际 %s/%s", st, code)
	}
	_ = experiment.NodeCheckWorkPoint
}
