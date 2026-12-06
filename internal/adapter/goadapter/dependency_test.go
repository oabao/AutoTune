package goadapter

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件测试 Go Adapter 的执行期依赖采集（对账节点 13）。

// TestGoAdapterReportsObservedWithNoFacts 是本任务最关键的断言。
//
// go-demo 纯计算、无外部依赖，正确结论是「观测过 + 零条事实」：
//
//	observed=true  ⇒ 期望为空时对账判 SKIPPED（无外部依赖，无需对账）
//	observed=false ⇒ 对账判 UNOBSERVED，报告上写「本次实验未核对依赖现状」
//
// 后者是把「确实没有依赖」误报成「不知道有没有依赖」—— 每个 go 实验都会
// 平白多一条资格限制。所以这里断言的是 Observed==true 且 len(Facts)==0，
// 两者缺一都不算通过。
func TestGoAdapterReportsObservedWithNoFacts(t *testing.T) {
	g := New()
	obs := g.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("go-demo 无外部依赖是确定结论，Observed 必须为 true（false 会被判 UNOBSERVED）")
	}
	if obs.Facts == nil {
		t.Fatal("应为非 nil 空切片：nil 在阅读时无法与「没采集」区分")
	}
	if len(obs.Facts) != 0 {
		t.Fatalf("go-demo 不应报告任何外部依赖: %v", obs.Facts)
	}
	if obs.Reason == "" {
		t.Fatal("应说明结论依据")
	}
}

// TestGoAdapterObserveDependenciesMatchesStatus 验证两个接口口径一致。
//
// 最小接口与增强接口描述同一件事，给出不同答案就是埋雷：
// 消费方随机走哪条路径会得到不同结论。
func TestGoAdapterObserveDependenciesMatchesStatus(t *testing.T) {
	g := New()
	facts := g.ObserveDependencies()
	obs := g.ObserveDependencyStatus()
	if len(facts) != len(obs.Facts) {
		t.Fatalf("两个接口口径不一致: %d vs %d", len(facts), len(obs.Facts))
	}
}

// TestGoAdapterImplementsObserverInterfaces 验证接口真的被实现。
//
// 用运行期断言再钉一遍：编译期断言（dependency.go 里的 var _）在包内，
// 若有人为了「编译不过」而删掉它，这条测试仍然会失败。
func TestGoAdapterImplementsObserverInterfaces(t *testing.T) {
	var g any = New()
	if _, ok := g.(adapter.DependencyObserver); !ok {
		t.Fatal("GoAdapter 必须实现 adapter.DependencyObserver")
	}
	if _, ok := g.(adapter.DependencyObservationReporter); !ok {
		t.Fatal("GoAdapter 必须实现 adapter.DependencyObservationReporter")
	}
}

// TestGoAdapterNilReceiverDoesNotPanic 验证 nil 接收者不 panic。
//
// 观测不该因为「Adapter 还没初始化」就崩掉整条实验链：
// 返回「无依赖」与返回 panic 之间，前者至少还是可诊断的。
func TestGoAdapterNilReceiverDoesNotPanic(t *testing.T) {
	var g *GoAdapter
	obs := g.ObserveDependencyStatus()
	if !obs.Observed {
		t.Fatal("nil 接收者时该 Adapter 仍然没有外部依赖，Observed 应为 true")
	}
	if len(obs.Facts) != 0 {
		t.Fatalf("不应有事实: %v", obs.Facts)
	}
}
