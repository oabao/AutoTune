package bootstrap

import (
	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/pulsar"
	"rsi-platform/internal/adapter/starrocks"
	"rsi-platform/internal/knowledge"
)

// Programs 返回随平台出厂的内置程序声明（领域型）。
//
// # 为什么与 Instances() 分开放、但必须放在同一个包里
//
// Instances() 决定「注册哪些 Adapter」，Programs() 决定「出厂哪些程序」——
// 两者必须一致：有 domain Adapter 而没有对应程序，前端列表里就少一条；
// 有程序而没有 Adapter，Resolve 会报「解析领域适配器失败」。
// 放在同一个包，是为了让 programs_test.go 的漂移守卫（见下）能同时看见两者。
//
// # 消费点
//
// cmd/rsi-web/main.go → controlplane.NewRegistryWithAdapters(..., bootstrap.Programs()...)
func Programs() []adapter.ProgramDecl {
	return []adapter.ProgramDecl{
		starrocks.DefaultProgram(),
		pulsar.DefaultProgram(),
	}
}

// Knowledge returns the static declarations of the built-in domain adapters.
func Knowledge() []*knowledge.Knowledge {
	return append(starrocks.StarRocksKnowledge(), pulsar.PulsarKnowledge()...)
}
