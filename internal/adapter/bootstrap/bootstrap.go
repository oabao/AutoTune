// Package bootstrap 是内置 Adapter 的唯一注册接线层（Composition Root）。
//
// 铁律：RSI Core（internal/controlplane）与核心 adapter 包不得在编译期 import 任何
// 具体领域/语言 Adapter（starrocks/pulsar/cppadapter/javaadapter/pyadapter/goadapter）。
// 全部具体 Adapter 的 import 收敛于此包与 cmd/rsi-web/main.go。
package bootstrap

import (
	"rsi-platform/internal/adapter"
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
)

// Instances 返回全部内置 Adapter 实例（语言 + 领域，含默认领域连接配置）。
func Instances() []adapter.Adapter {
	return []adapter.Adapter{
		goadapter.New(),
		pyadapter.New(),
		cppadapter.New(),
		javaadapter.New(),
		jsadapter.New(),
		csharpadapter.New(),
		phpadapter.New(),
		rustadapter.New(),
		starrocks.New("root@tcp(127.0.0.1:9030)/"),
		pulsar.New("http://127.0.0.1:8080", "pulsar://127.0.0.1:6650"),
	}
}

// RegisterAll 将内置 Adapter 注册进 r（幂等：重复注册的 ErrAdapterExists 被忽略）。
func RegisterAll(r *adapter.Registry) {
	if r == nil {
		return
	}
	for _, a := range Instances() {
		_ = r.Register(a)
	}
}

// Builtins 创建并返回已注册全部内置 Adapter 的注册中心。
func Builtins() *adapter.Registry {
	r := adapter.NewRegistry()
	RegisterAll(r)
	return r
}
