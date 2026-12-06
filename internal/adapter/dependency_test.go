package adapter

import (
	"encoding/json"
	"net"
	"testing"
)

// 本文件测试执行期依赖采集能力的**契约本身**（接口与事实结构）。
//
// 实现方的行为由各自包的测试覆盖；这里只钉住三件会被下游依赖、
// 改了就悄悄破坏兼容性的事实：
//  1. LiveDependencyFact 的 JSON 形状（事实会落库，tag 变了等于改数据格式）；
//  2. 「观测过但没有依赖」的表示（非 nil 空切片）；
//  3. 增强接口能表达「无法观测」。

// TestLiveDependencyFactJSONShape 钉住落库格式。
//
// 这些字段与下沉前 controlplane 侧的定义逐字段一致；先下沉接口再把 tag
// 顺手改了，会让已存的依赖事实读出来全是零值 —— 而且不会报错。
func TestLiveDependencyFactJSONShape(t *testing.T) {
	f := LiveDependencyFact{
		ID:           "redis",
		Kind:         "tcp",
		Endpoint:     "127.0.0.1:6379",
		Healthy:      true,
		Version:      "7.0.11",
		ObservedAtMs: 1700000000000,
	}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	want := map[string]any{
		"id":             "redis",
		"kind":           "tcp",
		"endpoint":       "127.0.0.1:6379",
		"healthy":        true,
		"version":        "7.0.11",
		"observed_at_ms": float64(1700000000000),
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("字段 %s 的 JSON 值不对: 期望 %v，实际 %v（完整: %s）", k, v, got[k], raw)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("字段数不对（多了或少了一个落库字段）: %s", raw)
	}
}

// TestLiveDependencyFactVersionOmitEmpty 钉住版本字段的 omitempty。
//
// 没观测到版本是常态（TCP 探测拿不到版本）。若不 omitempty，每条事实都会
// 带一个 "version":""，读数据的人无法区分「版本是空串」与「没观测版本」。
func TestLiveDependencyFactVersionOmitEmpty(t *testing.T) {
	raw, err := json.Marshal(LiveDependencyFact{ID: "x", Kind: "tcp", Endpoint: "y"})
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("反序列化失败: %v", err)
	}
	if _, ok := got["version"]; ok {
		t.Fatalf("空版本不应出现在 JSON 里: %s", raw)
	}
}

// TestNoExternalDependencyFactsIsEmptyNonNil 验证「确认没有依赖」的表示。
//
// 非 nil + len==0：len 是判据，非 nil 是给人看的（明确的「就是没有」，
// 而不是「忘了填」）。
func TestNoExternalDependencyFactsIsEmptyNonNil(t *testing.T) {
	facts := NoExternalDependencyFacts()
	if facts == nil {
		t.Fatal("应为非 nil 空切片（nil 会让人以为是漏填）")
	}
	if len(facts) != 0 {
		t.Fatalf("应无事实，实际 %v", facts)
	}
}

// TestPureComputeObservationSemantics 验证纯计算程序的观测结论。
//
// 关键：Observed 必须是 true。改成 false 会让每个纯计算实验都被判
// UNOBSERVED（「未核对依赖现状」），把干净实验记成有遗留问题。
func TestPureComputeObservationSemantics(t *testing.T) {
	obs := PureComputeObservation("纯计算")
	if !obs.Observed {
		t.Fatal("纯计算程序观测过，Observed 必须为 true（false 会被判成 UNOBSERVED）")
	}
	if len(obs.Facts) != 0 {
		t.Fatalf("纯计算程序不应有外部依赖事实: %v", obs.Facts)
	}
	if obs.Reason == "" {
		t.Fatal("应说明结论依据")
	}
}

// TestProbeTCPAlive 验证探测原语的两个方向。
//
// 两个方向都要测：恒定返回 true 的实现能过「活着→true」，恒定返回 false
// 的实现能过「死了→false」，只有一对都测才能证明它**真的探测了**。
func TestProbeTCPAlive(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	live := ln.Addr().String()
	if !ProbeTCPAlive(live, DependencyProbeTimeout) {
		t.Fatalf("端口 %s 正在监听，应判存活", live)
	}
	// 关掉后同一个地址必然无人监听。
	_ = ln.Close()
	if ProbeTCPAlive(live, DependencyProbeTimeout) {
		t.Fatalf("端口 %s 已关闭，不该判存活", live)
	}
}

// TestProbeTCPAliveInvalidAddr 验证非法地址返回 false 而不是 panic。
//
// 观测跑在候选循环里，一个畸形地址把整条实验链打崩是不可接受的。
func TestProbeTCPAliveInvalidAddr(t *testing.T) {
	if ProbeTCPAlive("这不是地址", DependencyProbeTimeout) {
		t.Fatal("非法地址不该判存活")
	}
}

// TestDependencyObservationCanExpressUnobservable 验证增强接口能表达「无法观测」。
//
// 这是最小接口做不到的事：ObserveDependencies 只有一个事实切片返回值，
// 「零事实」既可能是「确认没有」也可能是「没法查」。若这条语义丢失，
// 对账只能二选一，两种误报必居其一。
func TestDependencyObservationCanExpressUnobservable(t *testing.T) {
	obs := DependencyObservation{
		Observed: false,
		Reason:   "未配置集群地址",
	}
	if obs.Observed {
		t.Fatal("无法观测时 Observed 必须为 false")
	}
	if obs.Reason == "" {
		t.Fatal("无法观测必须说明缺什么（否则排障无从下手）")
	}
}
