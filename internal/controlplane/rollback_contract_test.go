package controlplane

import (
	"context"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件针对一个**测试夹具掩盖的实质缺陷**（2026-12-06 发现）。
//
// `ConfigApplier` 曾被声明为：
//
//	RollbackConfiguration(ctx context.Context) (*adapter.Result, error)
//
// 而项目里真实的回滚能力接口是 `adapter.ConfigRollbacker`：
//
//	RollbackConfig(ctx *adapter.Context) (*adapter.Result, error)
//
// 两个方法名、参数类型都不同。于是：
//
//	· 全部 rollback_stage_test.go 的夹具都实现了**虚构的那个签名**，
//	  15 个测试全绿；
//	· 但任何真实 Adapter（RustAdapter / GoAdapter / CSharpAdapter）
//	  都断言不上 ConfigApplier —— 生产路径上 ApplyRunRollback
//	  拿不到任何真实适配器。
//
// 这正是「夹具自造接口 ⇒ 测的是夹具不是产品」的典型形态：
// 测试没有一条是假的，但它们合起来证明的事情是假的。

// realShapeAdapter 只实现项目里**真实存在**的回滚能力接口
// （`adapter.ConfigRollbacker`），不带任何 controlplane 自定义签名。
type realShapeAdapter struct {
	rollbackCalls int
}

func (r *realShapeAdapter) RollbackConfig(*adapter.Context) (*adapter.Result, error) {
	r.rollbackCalls++
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

// TestApplyRunRollbackAcceptsRealAdapter 是核心对照。
//
// 传一个**真实形状**的适配器进去，回滚必须真的被调用。
// 改签名之前这条测试编译不过（realShapeAdapter 不满足 ConfigApplier），
// 正是它把「夹具自造接口」这件事暴露出来。
func TestApplyRunRollbackAcceptsRealAdapter(t *testing.T) {
	a := &realShapeAdapter{}

	var applier ConfigApplier = a
	rep := ApplyRunRollback(context.Background(), applier, nil, nil)

	if !rep.Attempted {
		t.Fatal("必须尝试回滚")
	}
	if !rep.Succeeded {
		t.Fatalf("回滚应成功，实际 Reason = %q", rep.Reason)
	}
	if a.rollbackCalls != 1 {
		t.Fatalf("真实适配器的 RollbackConfig 调用 %d 次，期望 1", a.rollbackCalls)
	}
}

// TestConfigApplyAndRollbackMatchesRealAdapter 验证节点 7 的能力断言
// 对真实形状的适配器成立。
//
// 改之前这里必然失败：真实适配器没有 `RollbackConfiguration` 方法，
// 类型断言返回 ok=false ⇒ 节点 7 一律走「无配置应用能力，跳过」，
// 配置从未真正 apply 过。
func TestConfigApplyAndRollbackMatchesRealAdapter(t *testing.T) {
	a := &realShapeAdapterWithApply{realShapeAdapter: &realShapeAdapter{}}

	if _, ok := any(a).(configApplyAndRollback); !ok {
		t.Fatal("真实形状的适配器必须满足 configApplyAndRollback")
	}
}

// realShapeAdapterWithApply 在真实回滚接口之外补上 ApplyConfiguration。
type realShapeAdapterWithApply struct {
	*realShapeAdapter
}

func (r *realShapeAdapterWithApply) ApplyConfiguration(*adapter.Context, map[string]interface{}) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}
