package adapter

import (
	"fmt"
	"strings"
	"testing"
)

// 本文件是「能力声明 ↔ 接口实现」一致性校验的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §10
//
// 缺口：Adapter 有三处能力信息，彼此没有校验：
//  1. Manifest.Capabilities []string   —— 声明支持哪些能力模型
//  2. Manifest.CapabilityProfile       —— 这些能力做到什么程度
//  3. 实际实现的 Go 接口                —— 到底有没有那个方法
//
// 三者可以完全矛盾。最危险的场景：Profile 声明 Source=WRITABLE（能改源码），
// 但 Adapter 没实现 SourceOptimizationAdapter。核心流程按声明去调 ParseSource，
// 撞上 nil 接口或 panic —— 而这类错误往往在任务跑到一半才暴露，
// 已经烧掉了大量实验预算。
//
// 本 PR 只做「声明 ↔ 接口」一致性校验。校验必须在注册期执行，
// 不能等运行时。

// 测试用的最小 Adapter 实现，只实现 Adapter 基础接口。
type minimalAdapter struct {
	manifest *Manifest
}

func (a *minimalAdapter) Describe() *Manifest { return a.manifest }
func (a *minimalAdapter) Discover(ctx *Context) (*Result, error) {
	return &Result{}, nil
}
func (a *minimalAdapter) ValidateEnvironment(ctx *Context) (*Result, error) {
	return &Result{}, nil
}
func (a *minimalAdapter) Inspect(ctx *Context) (*Result, error) {
	return &Result{}, nil
}
func (a *minimalAdapter) DiscoverParameters(ctx *Context) (*Result, error) {
	return &Result{}, nil
}
func (a *minimalAdapter) ApplyConfiguration(ctx *Context, cfg map[string]interface{}) (*Result, error) {
	return &Result{}, nil
}
func (a *minimalAdapter) Start(ctx *Context) (*Result, error) { return &Result{}, nil }
func (a *minimalAdapter) Stop(ctx *Context) (*Result, error)  { return &Result{}, nil }
func (a *minimalAdapter) HealthCheck(ctx *Context) (*Result, error) {
	return &Result{}, nil
}
func (a *minimalAdapter) CollectMetrics(ctx *Context) (*Result, error) {
	return &Result{}, nil
}
func (a *minimalAdapter) Benchmark(ctx *Context) (*Result, error) { return &Result{}, nil }
func (a *minimalAdapter) ValidateCorrectness(ctx *Context) (*Result, error) {
	return &Result{}, nil
}

// TestValidateNoProfilePasses 钉住：没有 Profile 的旧 Adapter 不做接口校验。
//
// 为什么：项目里已有多个 Adapter 未声明 Profile。强制校验会让它们全部注册失败。
// 向后兼容是硬要求（AGENTS.md 第 2 条）。
func TestValidateNoProfilePasses(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID:         "legacy",
		Version:           "1.0.0",
		Type:              AdapterTypeLanguage,
		CapabilityProfile: nil,
	}}

	if err := ValidateAdapterCapabilities(a); err != nil {
		t.Fatalf("未声明 Profile 的 Adapter 不应校验失败：%v", err)
	}
}

// TestValidateSourceWritableRequiresInterface 钉住最危险的一条：
// 声明 Source=WRITABLE 却没有实现 SourceOptimizationAdapter。
//
// 后果：核心流程会调 ParseSource 拿到 nil 接口，或直接 panic。
func TestValidateSourceWritableRequiresInterface(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID: "claims-writable-no-impl",
		Version:   "1.0.0",
		Type:      AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeOneShot,
			Source:      SourceModeWritable, // 声明能改源码
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare,
			Rollback:    RollbackModeVersioned,
		},
	}}

	err := ValidateAdapterCapabilities(a)
	if err == nil {
		t.Fatal("声明 Source=WRITABLE 但未实现 SourceOptimizationAdapter，应校验失败")
	}
	if !strings.Contains(err.Error(), "SourceOptimizationAdapter") {
		t.Errorf("错误信息应指明缺失的接口名：%v", err)
	}
}

// TestValidateSourceReadableDoesNotRequireWriteInterface 钉住反面：
// Source=READABLE 只要求能读，不要求能写。
//
// 为什么必须区分：READABLE 的 Adapter 可能只做静态分析（比如只读的
// 代码扫描），强制它实现 ParseSource/ApplyPatch 会逼它写一堆空方法 ——
// 空方法比明确的「不支持」更危险，因为调用方无法区分。
func TestValidateSourceReadableDoesNotRequireWriteInterface(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID: "readable-only",
		Version:   "1.0.0",
		Type:      AdapterTypeLanguage,
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeOneShot,
			Source:      SourceModeReadable, // 只读
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare,
			Rollback:    RollbackModeVersioned,
		},
	}}

	if err := ValidateAdapterCapabilities(a); err != nil {
		t.Fatalf("Source=READABLE 不应要求写接口：%v", err)
	}
}

// TestValidateDistributedRequiresInterface 钉住：声明分布式能力必须实现对应接口。
func TestValidateDistributedRequiresInterface(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID:    "claims-distributed",
		Version:      "1.0.0",
		Type:         AdapterTypeDomain,
		Capabilities: []string{CapDistributedOptimization}, // 声明分布式
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeLongRunning,
			Workload:    WorkloadModeRequestStream,
			Correctness: CorrectnessModeBehavioral,
			Rollback:    RollbackModeVersioned,
		},
	}}

	err := ValidateAdapterCapabilities(a)
	if err == nil {
		t.Fatal("声明 CapDistributedOptimization 但未实现 DistributedSystemAdapter，应校验失败")
	}
	if !strings.Contains(err.Error(), "DistributedSystemAdapter") {
		t.Errorf("错误信息应指明 DistributedSystemAdapter：%v", err)
	}
}

// TestValidateProfileAndCapabilitiesMismatch 钉住：Profile 与 Capabilities 必须一致。
//
// 已由 Manifest 交叉校验覆盖（PR #30），这里再验一次是因为
// ValidateAdapterCapabilities 是统一入口，必须把这条也包含进来。
func TestValidateProfileAndCapabilitiesMismatch(t *testing.T) {
	a := &minimalAdapter{manifest: &Manifest{
		AdapterID:    "mismatch",
		Version:      "1.0.0",
		Type:         AdapterTypeLanguage,
		Capabilities: []string{CapSourcePatch}, // 声明能打补丁
		CapabilityProfile: &CapabilityProfile{
			Build:       BuildModeSource,
			Lifecycle:   LifecycleModeOneShot,
			Source:      SourceModeNone, // 却说无源码
			Workload:    WorkloadModeInputArgs,
			Correctness: CorrectnessModeOutputCompare,
			Rollback:    RollbackModeVersioned,
		},
	}}

	err := ValidateAdapterCapabilities(a)
	if err == nil {
		t.Fatal("Capabilities 与 Profile 矛盾时应校验失败")
	}
}

// TestCapabilityMatrixTable 钉住：能力位 → 必需接口的映射表是完备的。
//
// 这张表是「哪项能力需要哪个接口」的唯一真相来源。
// 测试它完备，是为了防止将来加了新能力位却忘了加接口要求。
func TestCapabilityMatrixTable(t *testing.T) {
	// 每个非 NONE 的 Source 模式都必须有对应的接口要求说明
	// （READABLE 无强制接口，WRITABLE 要求 SourceOptimizationAdapter）
	matrix := CapabilityInterfaceMatrix()

	for _, entry := range matrix {
		if entry.Mode == "" {
			t.Errorf("矩阵条目的 Mode 不应为空：%+v", entry)
		}
		if entry.CapabilityField == "" {
			t.Errorf("矩阵条目必须指明能力字段：%+v", entry)
		}
		// 需要接口的条目必须写明理由，否则维护者不知道为什么
		if entry.RequiredInterface != "" && entry.Reason == "" {
			t.Errorf("要求接口的条目必须写明理由：%+v", entry)
		}
	}

	// 至少要有 WRITABLE 这一条（最危险的那条）
	found := false
	for _, e := range matrix {
		if e.Mode == "WRITABLE" && e.RequiredInterface == "SourceOptimizationAdapter" {
			found = true
			break
		}
	}
	if !found {
		t.Error("矩阵必须包含 WRITABLE → SourceOptimizationAdapter")
	}
}

// TestValidateAllCombinationsReachable 穷举六种 build/lifecycle 组合，
// 确认校验不会对合法组合误报。
func TestValidateAllCombinationsReachable(t *testing.T) {
	builds := []BuildMode{BuildModeNone, BuildModeSource, BuildModeArtifact}
	lifecycles := []LifecycleMode{LifecycleModeLongRunning, LifecycleModeOneShot}

	for _, b := range builds {
		for _, l := range lifecycles {
			name := fmt.Sprintf("%s_%s", b, l)
			t.Run(name, func(t *testing.T) {
				a := &minimalAdapter{manifest: &Manifest{
					AdapterID: "combo-" + name,
					Version:   "1.0.0",
					Type:      AdapterTypeLanguage,
					CapabilityProfile: &CapabilityProfile{
						Build:       b,
						Lifecycle:   l,
						Workload:    WorkloadModeInputArgs,
						Correctness: CorrectnessModeOutputCompare,
						Rollback:    RollbackModeVersioned,
					},
				}}
				if err := ValidateAdapterCapabilities(a); err != nil {
					t.Errorf("合法组合 %s 被误报：%v", name, err)
				}
			})
		}
	}
}
