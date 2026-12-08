package controlplanewiring

// 本文件是「内置程序默认配置必须被它自己的 Adapter 接受」的产品接线验收（N46 回归护栏）。
//
// 迁出理由（J2）：它调用**真实** ApplyConfiguration —— 桩永远返回成功，
// 会让这条用例变成空断言（p1b-design §3.2 #7）。
//
// N46 让 ApplyConfiguration 对「适配器没有声明的配置键」直接失败。这条新失败路径
// 带来一个新的耦合点：**内置程序的 ContextConfig 必须与它自己 Adapter 的声明一致**
// （ParameterSchemas / LoadDimensions / 内部键）。一旦脱节，症状不是某个功能坏了，
// 而是**所有默认程序在建配置阶段就失败**，原因埋在一条参数级文案里 ——
// 排查成本极高，所以把这条约定钉成用例。

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/controlplane"
)

// TestBuiltinProgramConfigsAreAcceptedByTheirAdapters 是 N46 的回归护栏。
//
// 只检查语言 Adapter 的程序：领域 Adapter（领域型内置程序）的 ApplyConfiguration
// 要连真实集群，这里不碰。
func TestBuiltinProgramConfigsAreAcceptedByTheirAdapters(t *testing.T) {
	areg := bootstrap.Builtins()
	reg := controlplane.NewRegistryWithAdapters("", "/usr/local/bin/rsi-demo", areg, bootstrap.Programs()...)

	checked := 0
	for _, p := range reg.Programs() {
		if p.DomainAdapter != "" {
			continue // 领域程序的配置由领域 Adapter 连服务端校验，不在本用例范围
		}
		ad, err := areg.Get(p.AdapterID)
		if err != nil {
			t.Fatalf("程序 %s 声明的 AdapterID %q 未注册: %v", p.ID, p.AdapterID, err)
		}
		m, err := areg.GetManifest(p.AdapterID)
		if err != nil {
			t.Fatalf("程序 %s 的 Adapter %q 取 Manifest 失败: %v", p.ID, p.AdapterID, err)
		}
		if m.Type != adapter.AdapterTypeLanguage {
			continue
		}
		if len(p.ContextConfig) == 0 {
			continue
		}
		checked++

		ctx := &adapter.Context{
			ProgramID:     p.ID,
			Configuration: adapter.CloneConfiguration(p.ContextConfig),
		}
		// 工作目录留空：校验必须在**读工程文件之前**完成，因此这里不需要真实工程。
		res, applyErr := ad.ApplyConfiguration(ctx, adapter.CloneConfiguration(p.ContextConfig))
		if applyErr != nil {
			t.Fatalf("程序 %s（Adapter %s）应用默认配置返回执行错误: %v", p.ID, p.AdapterID, applyErr)
		}
		if res == nil || res.Status != adapter.StatusSuccess {
			reason := ""
			if res != nil {
				reason = res.Error
			}
			t.Fatalf("程序 %s 的默认 ContextConfig 被它自己的 Adapter %s 拒绝：%s\n"+
				"内置默认配置与 Adapter 声明脱节（缺 ParameterSchema / LoadDimension / 内部键声明），"+
				"会让该程序的所有默认任务在建配置阶段失败。配置：%v",
				p.ID, p.AdapterID, reason, p.ContextConfig)
		}
	}
	if checked == 0 {
		t.Fatal("没有检查到任何语言 Adapter 的内置程序配置，用例失去意义")
	}
	t.Logf("已校验 %d 个内置程序的默认配置", checked)
}
