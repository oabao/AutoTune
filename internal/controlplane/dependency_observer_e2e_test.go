package controlplane

// 本文件是执行期依赖采集的**端到端**验收：用真实 Adapter 实例跑通
// 「Adapter → CollectLiveFacts → ReconcileDependencies → 节点 13」整条链。
//
// 为什么必须用真实 Adapter 而不是测试替身：本任务的核心缺陷正是
// 「8 个 Adapter 全都没实现接口」，而测试替身恰好是实现了接口的那个假对象 ——
// 它永远不会暴露「真实 Adapter 漏实现」这个 bug。
//
// 依赖方向说明：controlplane 已通过 adapter/bootstrap 间接引用全部 Adapter，
// 这里直接引用不会引入新的依赖层次。

import (
	"context"
	"testing"

	"rsi-platform/internal/adapter/cppadapter"
	"rsi-platform/internal/adapter/csharpadapter"
	"rsi-platform/internal/adapter/goadapter"
	"rsi-platform/internal/adapter/javaadapter"
	"rsi-platform/internal/adapter/jsadapter"
	"rsi-platform/internal/adapter/phpadapter"
	"rsi-platform/internal/adapter/pulsar"
	"rsi-platform/internal/adapter/pyadapter"
	"rsi-platform/internal/adapter/rustadapter"
	"rsi-platform/internal/adapter/starrocks"
	"rsi-platform/internal/experiment"
)

// TestCollectLiveFactsFromRealGoAdapter 验证真实 go-adapter 能采到「零事实」。
//
// 这是「observed=true + 空事实」与「observed=false」区别的第一现场：
// go-demo 没有外部依赖，所以事实必须为空，但 observed 必须是 true。
// 两个断言必须同时成立 —— 只测 len==0 的实现可以返回 observed=false 蒙混过关，
// 而那正是本任务要消灭的误报。
func TestCollectLiveFactsFromRealGoAdapter(t *testing.T) {
	facts, observed := CollectLiveFacts(goadapter.New())
	if !observed {
		t.Fatal("真实 go-adapter 已实现观测能力，observed 必须为 true" +
			"（false 会让节点 13 退化成 UNOBSERVED，把「确实没有依赖」误报成「不知道有没有依赖」）")
	}
	if facts == nil {
		t.Fatal("应为非 nil 空切片")
	}
	if len(facts) != 0 {
		t.Fatalf("go-demo 不应有外部依赖事实: %v", facts)
	}
}

// TestRealGoAdapterYieldsSkippedNotUnobserved 验证端到端的五态判定不被污染。
//
// 无声明依赖（Expected 为空）时，结论必须是 SKIPPED（无需对账），
// 而**不是** UNOBSERVED（该对但没法对）。后者会让每一个 go 实验的报告上
// 都挂着「未核对依赖现状」—— 一条永远不会消失的假限定条件。
func TestRealGoAdapterYieldsSkippedNotUnobserved(t *testing.T) {
	live, observed := CollectLiveFacts(goadapter.New())
	for _, allowUnobserved := range []bool{false, true} {
		out := ReconcileDependencies(ReconcileInput{
			Live:            live,
			Observed:        observed,
			AllowUnobserved: allowUnobserved,
		})
		if out.Status != ReconcileSkipped {
			t.Fatalf("无期望依赖应 SKIPPED（allowUnobserved=%v），实际 %s（原因：%s）",
				allowUnobserved, out.Status, out.Reason)
		}
		if out.Qualified {
			t.Fatal("SKIPPED 不该标资格受限")
		}
	}
}

// TestRealGoAdapterWithExpectedIsBlockedNotUnobserved 从**另一侧**钉住 observed 语义。
//
// 上一条测试（Expected 为空 ⇒ SKIPPED）对 observed 不敏感：ReconcileDependencies
// 在 Expected 为空时先短路返回 SKIPPED，根本不看 Observed。也就是说把
// go-adapter 改成 observed=false，那条测试照样通过 —— 这是一个真实的测试空洞，
// 必须用「声明了依赖」的输入补上：
//
//	observed=true  + 零事实 ⇒ BLOCKED（依赖真的没了 —— 环境问题，可重试）
//	observed=false          ⇒ UNOBSERVED（压根没能力核对）
//
// 只有这两条合起来，才能证明「确实没有依赖」没有被误报成「不知道有没有依赖」。
func TestRealGoAdapterWithExpectedIsBlockedNotUnobserved(t *testing.T) {
	live, observed := CollectLiveFacts(goadapter.New())
	out := ReconcileDependencies(ReconcileInput{
		Expected:        []string{"redis"},
		Live:            live,
		Observed:        observed,
		AllowUnobserved: true, // 宽松模式：若 observed 被误报为 false，这里会退化成 UNOBSERVED
	})
	if out.Status != ReconcileBlocked {
		t.Fatalf("观测过但事实为空 ⇒ 依赖不可用，应 BLOCKED，实际 %s（%s）",
			out.Status, out.Reason)
	}
	if out.Status == ReconcileUnobserved {
		t.Fatal("不得退化为 UNOBSERVED：真实的 go-adapter 有观测能力")
	}
	if len(out.Missing) != 1 {
		t.Fatalf("应报出缺失的 redis，实际 %v", out.Missing)
	}
}

// TestNodeReconcileDependenciesWithRealGoAdapter 验证节点 13 的接线。
//
// 走的是真实节点函数（stage_nodes_sampling.go），确认 Adapter 的观测结论
// 能被节点消费并映射成 NodeSkipped —— 而不是在节点里被吞掉或错判。
func TestNodeReconcileDependenciesWithRealGoAdapter(t *testing.T) {
	carried := &StageOutput{}
	deps := StageDeps{
		Reconcile: ReconcileDeps{
			Required: true,
			Observer: goadapter.New(),
			// Expected 为空：go-demo 没有外部依赖
		},
	}
	_, status, code, reason := nodeReconcileDependencies(carried, deps, context.Background(), nil, nil)
	if status != experiment.NodeSkipped {
		t.Fatalf("无外部依赖应 NodeSkipped，实际 %s（code=%s reason=%s）", status, code, reason)
	}
	if code != "" {
		t.Fatalf("SKIPPED 不该带机器码，实际 %q", code)
	}
	if carried.Reconcile == nil {
		t.Fatal("节点必须把对账结论写进 StageOutput（否则报告里看不到观测证据）")
	}
	if carried.Reconcile.Status != ReconcileSkipped {
		t.Fatalf("落库状态应为 SKIPPED，实际 %s", carried.Reconcile.Status)
	}
}

// TestNodeReconcileDependenciesUnobservedWhenNoObserver 验证「没有观测能力」时
// 节点仍然判 UNOBSERVED（宽松模式），而不是把缺失的观测能力藏起来。
//
// 这是反向验证：Adapter 不实现接口时绝不能静默通过。
func TestNodeReconcileDependenciesUnobservedWhenNoObserver(t *testing.T) {
	carried := &StageOutput{}
	deps := StageDeps{
		Reconcile: ReconcileDeps{
			Required:        true,
			Observer:        struct{}{}, // 不实现 DependencyObserver
			Expected:        []string{"redis"},
			AllowUnobserved: true,
		},
	}
	_, status, code, _ := nodeReconcileDependencies(carried, deps, context.Background(), nil, nil)
	if status != experiment.NodePassed {
		t.Fatalf("宽松模式下 UNOBSERVED 应继续执行，实际 %s", status)
	}
	if code != "DEPENDENCY_UNOBSERVED" {
		t.Fatalf("机器码应为 DEPENDENCY_UNOBSERVED，实际 %q", code)
	}
	if carried.Reconcile == nil || carried.Reconcile.Status != ReconcileUnobserved {
		t.Fatalf("落库状态应为 UNOBSERVED，实际 %+v", carried.Reconcile)
	}
}

// TestCollectLiveFactsRejectsNonObserver 验证不实现接口的对象返回 observed=false。
//
// 这是 UNOBSERVED 的**唯一来源**，丢了它「无法观测」就无从表达 ——
// 所有 Adapter 都会被当成「观测过」，对账变成摆设。
func TestCollectLiveFactsRejectsNonObserver(t *testing.T) {
	facts, observed := CollectLiveFacts(struct{}{})
	if observed {
		t.Fatal("不实现接口却返回 observed=true")
	}
	if len(facts) != 0 {
		t.Fatalf("不应返回事实: %v", facts)
	}
}

// TestCollectLiveFactsTypedNilObserverIsUnobserved 验证类型化 nil 指针不被当成观测者。
//
// any 里放一个 (*goadapter.GoAdapter)(nil)，类型断言会**成功**（接口非 nil），
// 随后要么 panic，要么返回空事实被当成「确认无依赖」。必须判成不知道。
func TestCollectLiveFactsTypedNilObserverIsUnobserved(t *testing.T) {
	var nilGo *goadapter.GoAdapter
	facts, observed := CollectLiveFacts(nilGo)
	if observed {
		t.Fatal("类型化 nil 指针不该被当成有效观测者")
	}
	if len(facts) != 0 {
		t.Fatalf("不应返回事实: %v", facts)
	}
}

// TestCollectLiveFactsNilObserver 验证 nil 观测者。
func TestCollectLiveFactsNilObserver(t *testing.T) {
	if _, observed := CollectLiveFacts(nil); observed {
		t.Fatal("nil 不该被判成支持采集")
	}
}

// TestAllBuiltinAdaptersObserveDependencies 逐个验收 10 个 Adapter。
//
// 分三类，期望值不同，都如实写在表里：
//
//	pureCompute：内置 demo 纯计算 ⇒ observed=true + 零事实（不是 UNOBSERVED）
//	configured  ：domain Adapter 没配地址 ⇒ observed=false（不知道连哪）
//
// 这张表就是「哪些 Adapter 实现了、语义如何」的可执行清单。
func TestAllBuiltinAdaptersObserveDependencies(t *testing.T) {
	cases := []struct {
		name       string
		observer   any
		wantObserv bool
	}{
		{"go-adapter", goadapter.New(), true},
		{"cpp-adapter", cppadapter.New(), true},
		{"java-adapter", javaadapter.New(), true},
		{"js-adapter", jsadapter.New(), true},
		{"python-adapter", pyadapter.New(), true},
		{"csharp-adapter", csharpadapter.New(), true},
		{"php-adapter", phpadapter.New(), true},
		{"rust-adapter", rustadapter.New(), true},
		// domain Adapter：没有集群地址时「不知道」比「确认没有」诚实。
		{"starrocks-adapter(未配置)", starrocks.New(""), false},
		{"pulsar-adapter(未配置)", pulsar.New("", ""), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			facts, observed := CollectLiveFacts(c.observer)
			if observed != c.wantObserv {
				t.Fatalf("observed 期望 %v，实际 %v", c.wantObserv, observed)
			}
			if !c.wantObserv {
				if len(facts) != 0 {
					t.Fatalf("未观测不该有事实: %v", facts)
				}
				return
			}
			if len(facts) != 0 {
				t.Fatalf("纯计算 demo 不该有外部依赖事实: %v", facts)
			}
			// 纯计算 + 零事实 ⇒ 期望为空时必须是 SKIPPED，不能是 UNOBSERVED。
			out := ReconcileDependencies(ReconcileInput{
				Live:     facts,
				Observed: observed,
			})
			if out.Status != ReconcileSkipped {
				t.Fatalf("应为 SKIPPED，实际 %s（%s）", out.Status, out.Reason)
			}
		})
	}
}
