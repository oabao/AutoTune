package controlplane

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是「能力预检接入 AdapterService」的 TDD 测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2（①-A）、§10.3
//
// 为什么要接进 API——
//
// 上一 PR 做出了 PreflightCapabilities，但它没有任何调用方，
// Go 链接器直接把这段代码裁掉了（二进制大小不变即证据）。
// 判定层不接进可观测的出口 = 等于没做：用户看不到，编排也没用。
//
// 接入点选 AdapterService.Get：它是「查看某个 Adapter 详情」的唯一入口，
// 前端在这里展示「这个 Adapter 能不能优化、为什么不能」。
//
// 注意：测试必须走 AdapterService 而不是直接调 manifestToInfo ——
// 预检要检查接口实现，必须拿到 Adapter 实例；manifestToInfo 只有 Manifest。
// 这也保证了测试验的是「用户实际看到的路径」。

// preflightTestAdapter 是测试用 Adapter，可通过字段控制实现的接口。
type preflightTestAdapter struct {
	manifest *adapter.Manifest
	// writable 为 true 时实现 SourceOptimizationAdapter（用嵌入指针模拟）
	*noopSourceAdapter
}

// noopSourceAdapter 只实现接口，不做任何事（测试用）。
type noopSourceAdapter struct{}

func (n *noopSourceAdapter) ParseSource(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (n *noopSourceAdapter) AnalyzeSource(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (n *noopSourceAdapter) LocateHotspots(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (n *noopSourceAdapter) GeneratePatch(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (n *noopSourceAdapter) ApplyPatch(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (n *noopSourceAdapter) RunTests(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}

// 实现基础 Adapter 接口
func (a *preflightTestAdapter) Describe() *adapter.Manifest { return a.manifest }
func (a *preflightTestAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}
func (a *preflightTestAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{}, nil
}

// newPreflightService 构造一个只装了指定 Adapter 的 AdapterService。
func newPreflightService(t *testing.T, a adapter.Adapter) *AdapterService {
	t.Helper()
	reg := adapter.NewRegistry()
	if err := reg.Register(a); err != nil {
		t.Fatalf("注册 Adapter 失败：%v", err)
	}
	return NewAdapterService(reg, nil)
}

// TestAdapterInfoCarriesPreflight 钉住：AdapterInfo 必须带能力预检结论。
func TestAdapterInfoCarriesPreflight(t *testing.T) {
	a := &preflightTestAdapter{manifest: &adapter.Manifest{
		AdapterID:    "test-full",
		Name:         "完整能力",
		Version:      "1.0.0",
		SDKVersion:   "1.0",
		Type:         adapter.AdapterTypeLanguage,
		Language:     "go",
		Capabilities: []string{adapter.CapBuild},
		CapabilityProfile: &adapter.CapabilityProfile{
			Build:       adapter.BuildModeSource,
			Lifecycle:   adapter.LifecycleModeOneShot,
			Workload:    adapter.WorkloadModeInputArgs,
			Correctness: adapter.CorrectnessModeOutputCompare,
			Rollback:    adapter.RollbackModeVersioned,
		},
	}}

	svc := newPreflightService(t, a)
	info, err := svc.Get("test-full")
	if err != nil {
		t.Fatalf("Get 失败：%v", err)
	}

	if info.CapabilityPreflight == nil {
		t.Fatal("AdapterInfo 必须带能力预检结论")
	}
	if !info.CapabilityPreflight.Known {
		t.Error("已声明 Profile 时 Known 应为 true")
	}
	if !info.CapabilityPreflight.CanOptimize {
		t.Errorf("能力齐全时应可优化，摘要：%s", info.CapabilityPreflight.Summary)
	}
	if info.CapabilityPreflight.Summary == "" {
		t.Error("应生成可读摘要")
	}
}

// TestAdapterInfoPreflightBlocksMissingCorrectness 钉住：缺正确性时前端能看到原因。
//
// 用户看到「不可优化」无从下手；看到「缺少正确性验证能力」才知道该做什么。
func TestAdapterInfoPreflightBlocksMissingCorrectness(t *testing.T) {
	a := &preflightTestAdapter{manifest: &adapter.Manifest{
		AdapterID:    "test-no-correctness",
		Version:      "1.0.0",
		SDKVersion:   "1.0",
		Type:         adapter.AdapterTypeLanguage,
		Language:     "go",
		Capabilities: []string{adapter.CapBuild},
		CapabilityProfile: &adapter.CapabilityProfile{
			Build:       adapter.BuildModeSource,
			Lifecycle:   adapter.LifecycleModeOneShot,
			Workload:    adapter.WorkloadModeInputArgs,
			Correctness: adapter.CorrectnessModeNone,
			Rollback:    adapter.RollbackModeVersioned,
		},
	}}

	svc := newPreflightService(t, a)
	info, err := svc.Get("test-no-correctness")
	if err != nil {
		t.Fatalf("Get 失败：%v", err)
	}

	if info.CapabilityPreflight == nil {
		t.Fatal("必须带预检结论")
	}
	if info.CapabilityPreflight.CanOptimize {
		t.Error("缺正确性时不应可优化")
	}
	if len(info.CapabilityPreflight.Blockers) != 1 {
		t.Fatalf("应有 1 个阻断，实际 %d", len(info.CapabilityPreflight.Blockers))
	}
	if info.CapabilityPreflight.Summary == "" {
		t.Error("摘要不应为空")
	}
}

// TestAdapterInfoPreflightUnknownForLegacy 钉住：旧 Adapter 显示「未知」而非「不可优化」。
//
// 这两种说法对用户的含义完全不同：
//   - 「未知」→ 平台没依据判断，可能需要补充声明
//   - 「不可优化」→ 程序确实做不到
func TestAdapterInfoPreflightUnknownForLegacy(t *testing.T) {
	a := &preflightTestAdapter{manifest: &adapter.Manifest{
		AdapterID:    "test-legacy",
		Version:      "1.0.0",
		SDKVersion:   "1.0",
		Type:         adapter.AdapterTypeLanguage,
		Language:     "go",
		Capabilities: []string{adapter.CapBuild},
		// 无 CapabilityProfile
	}}

	svc := newPreflightService(t, a)
	info, err := svc.Get("test-legacy")
	if err != nil {
		t.Fatalf("Get 失败：%v", err)
	}

	if info.CapabilityPreflight == nil {
		t.Fatal("即使是旧 Adapter 也要带预检结论（标为未知）")
	}
	if info.CapabilityPreflight.Known {
		t.Error("未声明 Profile 时 Known 应为 false")
	}
	if info.CapabilityPreflight.CanOptimize {
		t.Error("未知时不应承诺可优化")
	}
}

// TestAdapterInfoPreflightSkipsSteps 钉住：跳过节点清单要透出到 API。
//
// 前端可据此展示「本次优化实际走几条路径」——用户能看出
// 「这个程序不需要构建」，而不是以为平台漏了步骤。
func TestAdapterInfoPreflightSkipsSteps(t *testing.T) {
	a := &preflightTestAdapter{manifest: &adapter.Manifest{
		AdapterID:    "test-artifact",
		Version:      "1.0.0",
		SDKVersion:   "1.0",
		Type:         adapter.AdapterTypeLanguage,
		Language:     "go",
		Capabilities: []string{adapter.CapBuild},
		CapabilityProfile: &adapter.CapabilityProfile{
			Build:          adapter.BuildModeArtifact, // 不构建
			Lifecycle:      adapter.LifecycleModeOneShot,
			Workload:       adapter.WorkloadModeFileSet,
			Correctness:    adapter.CorrectnessModeOutputCompare,
			Rollback:       adapter.RollbackModeSnapshot,
			Reconciliation: adapter.ReconciliationModeNone,
		},
	}}

	svc := newPreflightService(t, a)
	info, err := svc.Get("test-artifact")
	if err != nil {
		t.Fatalf("Get 失败：%v", err)
	}

	if info.CapabilityPreflight == nil {
		t.Fatal("必须带预检结论")
	}
	skipped := info.CapabilityPreflight.SkippedSteps
	if skipped == nil {
		t.Fatal("SkippedSteps 不应为 nil（空也要是空切片，便于前端渲染）")
	}
	foundBuild := false
	for _, s := range skipped {
		if s == "build" {
			foundBuild = true
		}
	}
	if !foundBuild {
		t.Errorf("ARTIFACT 模式下 build 应出现在跳过清单，实际：%v", skipped)
	}
}

// TestAdapterListCarriesPreflight 钉住：列表也要带预检（前端列表页展示可否优化）。
func TestAdapterListCarriesPreflight(t *testing.T) {
	a := &preflightTestAdapter{manifest: &adapter.Manifest{
		AdapterID:    "list-test",
		Version:      "1.0.0",
		SDKVersion:   "1.0",
		Type:         adapter.AdapterTypeLanguage,
		Language:     "go",
		Capabilities: []string{adapter.CapBuild},
		CapabilityProfile: &adapter.CapabilityProfile{
			Build:       adapter.BuildModeSource,
			Lifecycle:   adapter.LifecycleModeOneShot,
			Workload:    adapter.WorkloadModeInputArgs,
			Correctness: adapter.CorrectnessModeOutputCompare,
			Rollback:    adapter.RollbackModeVersioned,
		},
	}}

	svc := newPreflightService(t, a)
	list := svc.List(AdapterFilter{})
	if len(list) != 1 {
		t.Fatalf("应有 1 个 Adapter，实际 %d", len(list))
	}
	if list[0].CapabilityPreflight == nil {
		t.Fatal("列表项必须带预检结论")
	}
	if !list[0].CapabilityPreflight.CanOptimize {
		t.Error("能力齐全时应可优化")
	}
}
