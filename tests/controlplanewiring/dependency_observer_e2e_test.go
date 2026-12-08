package controlplanewiring

// 本文件是执行期依赖采集的**端到端**验收：用真实 Adapter 实例跑通
// 「Adapter → CollectLiveFacts → ReconcileDependencies → 节点 13」整条链。
//
// 为什么必须用真实 Adapter 而不是测试替身（J2）：本任务的核心缺陷正是
// 「8 个 Adapter 全都没实现接口」，而测试替身恰好是实现了接口的那个假对象 ——
// 它永远不会暴露「真实 Adapter 漏实现」这个 bug。
//
// 归属（p1b-design §7 R4）：被测对象是 controlplane 的 CollectLiveFacts /
// ReconcileDependencies / 节点 13 分派，因此归 controlplanewiring 而不是 adapterwiring。
//
// 节点 13 的调用方式已从 nodeReconcileDependencies（未导出）改为
// NewStageHandler（导出，且是生产入口）—— 等价且额外覆盖了分派 switch。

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
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/experiment"
)

// runReconcileNode 用生产入口（NewStageHandler）驱动节点 13。
//
// 为什么不用未导出的 nodeReconcileDependencies：跨包不可见。用导出的 StageHandler
// 不只是绕开可见性 —— 它同时验证了「节点码确实被分派到这个实现」，
// 证据强度比直调节点函数更高。
func runReconcileNode(t *testing.T, deps controlplane.ReconcileDeps) (*controlplane.StageOutput, experiment.NodeStatus, string, string) {
	t.Helper()
	handler := controlplane.NewStageHandler(context.Background(), controlplane.StageDeps{
		Reconcile: deps,
		// Orchestration 留零值：NewStageHandler 会补默认的 no-op 清理注册与默认清理超时。
	})
	carried := &controlplane.StageOutput{}
	raw, status, code, reason := handler(carried, experiment.NodeReconcileDependencies)

	// ★ 验的是「节点把结论写进**传入的**那个 StageOutput」，所以判据必须是指针身份。
	//
	// 为什么要专门守着这件事：节点的契约是「就地写 carried」，下游（报告组装）拿的
	// 就是自己传进去的那个对象。若节点改成返回新对象、原对象不写，报告里就看不到
	// 观测证据 —— 而**返回值里什么都有**，所以「读返回值」的写法会照样通过。
	//
	// 迁移时这里曾写成 `carried = out`（把返回值覆盖回输入），等于把这条契约静默丢掉：
	// 断言全部改读返回值，节点怎么写都不影响结论。P1b 二次复审发现。
	// 注意用 `out != carried`（指针身份）而不是内容相等 —— 内容相等抓不到「写了新对象」。
	if raw != nil {
		out, ok := raw.(*controlplane.StageOutput)
		if !ok {
			t.Fatalf("handler 返回值类型应为 *controlplane.StageOutput，实际 %T", raw)
		}
		if out != carried {
			t.Errorf("节点必须把结论写回**传入的** StageOutput 实例，实际返回了新对象"+
				"（传入对象的内容：%+v）—— 下游拿的是自己传进去的那个对象，新对象里的结论会丢", carried)
		}
	}
	return carried, status, code, reason
}

// TestCollectLiveFactsFromRealGoAdapter 验证真实 go-adapter 能采到「零事实」。
//
// 这是「observed=true + 空事实」与「observed=false」区别的第一现场：
// go-demo 没有外部依赖，所以事实必须为空，但 observed 必须是 true。
// 两个断言必须同时成立 —— 只测 len==0 的实现可以返回 observed=false 蒙混过关，
// 而那正是本任务要消灭的误报。
func TestCollectLiveFactsFromRealGoAdapter(t *testing.T) {
	facts, observed := controlplane.CollectLiveFacts(goadapter.New())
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
	live, observed := controlplane.CollectLiveFacts(goadapter.New())
	for _, allowUnobserved := range []bool{false, true} {
		out := controlplane.ReconcileDependencies(controlplane.ReconcileInput{
			Live:            live,
			Observed:        observed,
			AllowUnobserved: allowUnobserved,
		})
		if out.Status != controlplane.ReconcileSkipped {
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
	live, observed := controlplane.CollectLiveFacts(goadapter.New())
	out := controlplane.ReconcileDependencies(controlplane.ReconcileInput{
		Expected:        []string{"redis"},
		Live:            live,
		Observed:        observed,
		AllowUnobserved: true, // 宽松模式：若 observed 被误报为 false，这里会退化成 UNOBSERVED
	})
	if out.Status != controlplane.ReconcileBlocked {
		t.Fatalf("观测过但事实为空 ⇒ 依赖不可用，应 BLOCKED，实际 %s（%s）",
			out.Status, out.Reason)
	}
	if out.Status == controlplane.ReconcileUnobserved {
		t.Fatal("不得退化为 UNOBSERVED：真实的 go-adapter 有观测能力")
	}
	if len(out.Missing) != 1 {
		t.Fatalf("应报出缺失的 redis，实际 %v", out.Missing)
	}
}

// TestNodeReconcileDependenciesWithRealGoAdapter 验证节点 13 的接线。
//
// 走的是**生产分派入口**（NewStageHandler → nodeReconcileDependencies），
// 确认 Adapter 的观测结论能被节点消费并映射成 NodeSkipped —— 而不是在节点里被吞掉或错判。
func TestNodeReconcileDependenciesWithRealGoAdapter(t *testing.T) {
	carried, status, code, reason := runReconcileNode(t, controlplane.ReconcileDeps{
		Required: true,
		Observer: goadapter.New(),
		// Expected 为空：go-demo 没有外部依赖
	})
	if status != experiment.NodeSkipped {
		t.Fatalf("无外部依赖应 NodeSkipped，实际 %s（code=%s reason=%s）", status, code, reason)
	}
	if code != "" {
		t.Fatalf("SKIPPED 不该带机器码，实际 %q", code)
	}
	if carried.Reconcile == nil {
		t.Fatal("节点必须把对账结论写进 StageOutput（否则报告里看不到观测证据）")
	}
	if carried.Reconcile.Status != controlplane.ReconcileSkipped {
		t.Fatalf("落库状态应为 SKIPPED，实际 %s", carried.Reconcile.Status)
	}
}

// TestNodeReconcileDependenciesUnobservedWhenNoObserver 验证「没有观测能力」时
// 节点仍然判 UNOBSERVED（宽松模式），而不是把缺失的观测能力藏起来。
//
// 这是反向验证：Adapter 不实现接口时绝不能静默通过。
func TestNodeReconcileDependenciesUnobservedWhenNoObserver(t *testing.T) {
	carried, status, code, _ := runReconcileNode(t, controlplane.ReconcileDeps{
		Required:        true,
		Observer:        struct{}{}, // 不实现 DependencyObserver
		Expected:        []string{"redis"},
		AllowUnobserved: true,
	})
	if status != experiment.NodePassed {
		t.Fatalf("宽松模式下 UNOBSERVED 应继续执行，实际 %s", status)
	}
	if code != "DEPENDENCY_UNOBSERVED" {
		t.Fatalf("机器码应为 DEPENDENCY_UNOBSERVED，实际 %q", code)
	}
	if carried.Reconcile == nil || carried.Reconcile.Status != controlplane.ReconcileUnobserved {
		t.Fatalf("落库状态应为 UNOBSERVED，实际 %+v", carried.Reconcile)
	}
}

// TestCollectLiveFactsRejectsNonObserver 验证不实现接口的对象返回 observed=false。
//
// 这是 UNOBSERVED 的**唯一来源**，丢了它「无法观测」就无从表达 ——
// 所有 Adapter 都会被当成「观测过」，对账变成摆设。
func TestCollectLiveFactsRejectsNonObserver(t *testing.T) {
	facts, observed := controlplane.CollectLiveFacts(struct{}{})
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
	facts, observed := controlplane.CollectLiveFacts(nilGo)
	if observed {
		t.Fatal("类型化 nil 指针不该被当成有效观测者")
	}
	if len(facts) != 0 {
		t.Fatalf("不应返回事实: %v", facts)
	}
}

// TestCollectLiveFactsNilObserver 验证 nil 观测者。
func TestCollectLiveFactsNilObserver(t *testing.T) {
	if _, observed := controlplane.CollectLiveFacts(nil); observed {
		t.Fatal("nil 不该被判成支持采集")
	}
}

// TestAllBuiltinAdaptersObserveDependencies 逐个验收 10 个 Adapter。
//
// 分两类，期望值不同，都如实写在表里：
//
//	pureCompute：内置 demo 纯计算 ⇒ observed=true + 零事实（不是 UNOBSERVED）
//	configured ：domain Adapter 没配地址 ⇒ observed=false（不知道连哪）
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
			facts, observed := controlplane.CollectLiveFacts(c.observer)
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
			out := controlplane.ReconcileDependencies(controlplane.ReconcileInput{
				Live:     facts,
				Observed: observed,
			})
			if out.Status != controlplane.ReconcileSkipped {
				t.Fatalf("应为 SKIPPED，实际 %s（%s）", out.Status, out.Reason)
			}
		})
	}
}
