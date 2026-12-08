package controlplane

// 本文件是 internal/controlplane 包内测试的**中性桩集合**（P1b）。
//
// 为什么要它：Core 不得 import 具体 Adapter 或 Composition Root（positioning §10.1），
// 而包内测试过去靠 bootstrap.Builtins() 拿「一套能跑的实现」。桩把这件事中性化：
// ID 不再是任何真实产品，断言只涉及 Core 语义。
//
// 反例警戒：桩**不得**用来替换「被测对象本身就是某个真实 Adapter」的用例 ——
// 那会让断言变成空断言。这类用例已迁到 tests/controlplanewiring（见 p1b-design §3）。
//
// 桩集合是**固定 4 个 Adapter**，每个都对应一类断言前提，删任何一个都会让某组用例
// 静默退化（仍然 PASS，但断言变空）：
//
//	go-adapter          语言类型 / Language "go" / 3 个负载维度（workers 5 值、size 3 值、
//	                    buffer_size 3 值且 Full=false）—— 维度形状镜像内置语言 Adapter，
//	                    使「笛卡尔积 5×3=15」「采样覆盖 workers 全取值」这两条断言强度不变
//	cpp-adapter         语言类型 / Language "cpp" / 1 个维度 —— 供 language=cpp 归一匹配
//	js-adapter          语言类型 / Language "javascript" / 声明 ServeEndpoint + LoadDriver
//	                    —— serve 三重条件的第 1、2 重（缺它 runner_serve_* 会静默退化成 once）
//	stub-domain-adapter 领域类型 / Language "cpp" / 3 个维度 + 1 个 DomainOperation
//	                    —— 领域能力清单与维度回退链
//
// # 为什么语言桩的 ID 与内置 demo 声明的 AdapterID 一致（而不是一律加 stub- 前缀）
//
// 内置程序声明（builtinPrograms：go-demo → "go-adapter" 等）本身就在 Core 里，
// 是 Core 的事实。程序相关的断言（如「内置程序必须暴露**真实已注册**的 Adapter ID」）
// 比的正是「注册表里有没有这个 ID」—— 桩若换个名字，那条断言就只能被删掉或改弱，
// 而它钉住的是一个真实历史缺陷（回退成 <程序ID>-adapter 的假 ID → 维度查不到）。
// `go-adapter` / `cpp-adapter` / `js-adapter` 不含任何产品 token，合法留在 Core。
//
// 消费点：adapter_service_test / adapter_handler_test / program_handler_test /
// plugin_registry_e2e_test / runner_serve_gc_test / runner_serve_eval_test /
// component_test / load_matrix_handler_test / load_dimensions_exposure_test。

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// stubAdapter 是最小 Adapter 桩：只回答 Manifest，其余生命周期全部返回成功。
//
// 为什么不复用真实 Adapter：包内测试只需要「Core 侧行为」，真实 Adapter 会让
// 断言依赖具体产品的参数语义（正是 P1b 要清除的耦合）。
type stubAdapter struct{ m *adapter.Manifest }

// Describe 返回桩的 Manifest（数据源）。
func (s stubAdapter) Describe() *adapter.Manifest { return s.m }

// Discover 返回 Manifest 里声明的语言（桩不做真实工程分析）。
//
// 为什么必须填 language：optimizer.AnalyzeProgram 从 Discover 的 Data["language"]
// 取值并展示到事件流里；留空会让「程序分析完成：语言=」这类事件变成不可读的噪声
// （断言不受影响，但排障时会误导）。
func (s stubAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	res := adapter.NewSuccessResult()
	res.Data = map[string]interface{}{"language": s.m.Language}
	return res, nil
}

// ValidateEnvironment 返回空成功结果（桩不校验环境）。
func (s stubAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// Inspect 返回空成功结果（桩不做真实分析）。
func (s stubAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// DiscoverParameters 返回一个数值型可调参数。
//
// ★ 这个非空返回是 runner_serve_* 用例成立的前提：optimizer.Engine.Run 在
// 「发现 0 个可调参数」时会**早退**，模式判定根本不会执行 —— 于是 serve 断言
// 会因为「压根没走到判定」而失败（或更糟：等着 once 的事件却拿到了分析错误）。
// 参数取通用名 workers（上下界齐全 ⇒ 规则采样在无模型兜底路径上可枚举）。
func (s stubAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	res := adapter.NewSuccessResult()
	res.Parameters = []adapter.ParameterSchema{
		{
			Name:        "workers",
			Type:        "integer",
			Description: "桩参数（并发度）",
			Default:     4,
			Minimum:     1,
			Maximum:     8,
		},
	}
	return res, nil
}

// ApplyConfiguration 返回空成功结果（桩不做真实下发）。
func (s stubAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// Start 返回空成功结果（桩不做真实启动）。
func (s stubAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// Stop 返回空成功结果（桩不做真实停止）。
func (s stubAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// HealthCheck 返回空成功结果（桩不做真实探活）。
func (s stubAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// CollectMetrics 返回空成功结果（桩不产出指标）。
func (s stubAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// Benchmark 返回空成功结果（桩不做真实压测）。
func (s stubAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// ValidateCorrectness 返回空成功结果（桩不做真实校验）。
func (s stubAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return adapter.NewSuccessResult(), nil
}

// stubDomainAdapter 在 stubAdapter 之上实现领域操作契约。
//
// 刻意只实现 1 个 op：这样「实现了 DomainOperationInvoker ≠ 支持所有 op」
// 这条不变量才能在包内被钉住（TestSupportsDomainOpRejectsUndeclaredOp）。
type stubDomainAdapter struct{ stubAdapter }

// stubDomainOperationName 是桩领域 Adapter 唯一声明的操作名。
const stubDomainOperationName = "collect_stub_metrics"

// SupportsDomainOperation 由自己的 Manifest.DomainOperations 派生（决策 D4）。
func (a stubDomainAdapter) SupportsDomainOperation(op string) bool {
	for _, d := range a.m.DomainOperations {
		if d.Name == op {
			return true
		}
	}
	return false
}

// InvokeDomainOperation 返回固定成功结果（桩不做真实领域操作）。
func (a stubDomainAdapter) InvokeDomainOperation(ctx *adapter.Context, op string, params map[string]interface{}) (*adapter.Result, error) {
	res := adapter.NewSuccessResult()
	res.Data = map[string]interface{}{"operation": op}
	return res, nil
}

// stubServeAdapter 在 stubAdapter 之上声明 serve 能力（ServeExposer + LoadDriverProvider）。
//
// 为什么必须有一个这样的桩：serve 三重条件是「实现 LoadDriver + 声明 ServeEndpoint +
// runtime=docker」。前两重若不被桩满足，runner_serve_* 的用例会**静默退化成 once 路径
// 而仍然通过** —— 这是本批最危险的改桩点（p1b-design §6.7(b) 要求做反向验证）。
type stubServeAdapter struct{ stubAdapter }

// ServeEndpoint 声明容器端口（serve 判定的第二重条件）。
func (a stubServeAdapter) ServeEndpoint(ctx *adapter.Context) *adapter.ServeEndpoint {
	return &adapter.ServeEndpoint{ContainerPort: 8080, Path: "/"}
}

// LoadDriver 返回压测驱动（serve 判定的第一重条件）。
func (a stubServeAdapter) LoadDriver(ctx *adapter.Context) adapter.LoadDriver {
	return stubLoadDriver{}
}

// stubLoadDriver 是最小压测驱动：产出可执行命令、固定探针路径、永远通过的校验。
//
// 用例只走到「模式判定 → 事件 → 基线失败」就结束（假 docker 不会真起容器），
// 因此这里的具体内容不参与断言，但**必须存在** —— 返回 nil 等价于「没有压测能力」。
type stubLoadDriver struct{}

// BuildLoadPlan 产出最小可执行压测计划（两个占位符由平台在执行前替换）。
//
// 为什么用占位符而不是真实地址：占位符是平台契约（LoadPlaceholderLoadgen /
// LoadPlaceholderTarget），桩不需要也不应该知道「在哪发压」。
func (stubLoadDriver) BuildLoadPlan(ctx *adapter.Context, spec adapter.LoadSpec) (*adapter.LoadPlan, error) {
	return &adapter.LoadPlan{
		Command:  adapter.LoadPlaceholderLoadgen + " --target " + adapter.LoadPlaceholderTarget,
		Protocol: adapter.LoadProtocolV1,
	}, nil
}

// ProbePath 返回业务探针路径。
func (stubLoadDriver) ProbePath(ctx *adapter.Context) string { return "/" }

// VerifyProbe 永远通过（桩没有业务语义可校验）。
func (stubLoadDriver) VerifyProbe(ctx *adapter.Context, body []byte) error { return nil }

// stubDim 声明一个负载维度的完整形态（Name/Values 非空、Default 落在 Values 内是有效性要求）。
func stubDim(name, def string, full bool, values ...string) adapter.LoadDimension {
	return adapter.LoadDimension{
		Name:    name,
		Label:   name,
		Values:  values,
		Default: def,
		Full:    full,
	}
}

// stubManifest 构造桩 Manifest（统一 Version/SDKVersion，避免各桩不一致）。
func stubManifest(id string, typ adapter.AdapterType, language string) *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:       id,
		Name:            id,
		Version:         "0.0.1",
		SDKVersion:      "1.0",
		Type:            typ,
		Language:        language,
		CapabilityLevel: adapter.CapabilityBenchmark,
		Capabilities:    []string{adapter.CapProgramDiscovery, adapter.CapParameterDiscovery},
	}
}

// stubAdapterRegistry 返回固定 4 个 Adapter 的注册中心（见文件头注释的职责表）。
//
// 每次调用都新建实例：用例之间不共享可变状态（Adapter status 会在
// plugin_registry_e2e_test 里被改，共享实例会让用例相互污染）。
func stubAdapterRegistry(t *testing.T) *adapter.Registry {
	t.Helper()
	r := adapter.NewRegistry()

	lang := stubAdapter{m: stubManifest("go-adapter", adapter.AdapterTypeLanguage, "go")}
	// 维度形状与 go-adapter 一致（workers 5 值 × size 3 值；buffer_size Full=false）：
	// 让「穷举 15 个用例」「采样覆盖 workers 全取值」这两条断言保留原有强度。
	lang.m.LoadDimensions = []adapter.LoadDimension{
		stubDim("workers", "4", true, "1", "4", "8", "16", "32"),
		stubDim("size", "1000000", true, "100000", "1000000", "10000000"),
		stubDim("buffer_size", "0", false, "0", "64", "1024"),
	}

	cpp := stubAdapter{m: stubManifest("cpp-adapter", adapter.AdapterTypeLanguage, "cpp")}
	cpp.m.LoadDimensions = []adapter.LoadDimension{
		stubDim("workers", "1", true, "1", "2"),
	}

	js := stubServeAdapter{stubAdapter{m: stubManifest("js-adapter", adapter.AdapterTypeLanguage, "javascript")}}

	domain := stubDomainAdapter{stubAdapter{m: stubManifest("stub-domain-adapter", adapter.AdapterTypeDomain, "cpp")}}
	domain.m.LoadDimensions = []adapter.LoadDimension{
		stubDim("workers", "1", true, "1", "2"),
		stubDim("batch_size", "100", true, "100", "1000"),
		stubDim("buffer_size", "0", false, "0", "64"),
	}
	domain.m.DomainOperations = []adapter.DomainOperation{
		{
			Name:        stubDomainOperationName,
			Capability:  adapter.CapDomainQueryProfile,
			Label:       "桩领域指标",
			Description: "桩领域 Adapter 声明的唯一领域操作",
		},
	}

	for _, a := range []adapter.Adapter{lang, cpp, js, domain} {
		if err := r.Register(a); err != nil {
			t.Fatalf("注册桩 Adapter %s 失败: %v", a.Describe().AdapterID, err)
		}
	}
	return r
}

// stubProgramDecls 提供一条领域程序声明，使 DomainCapabilities / loadDimensionsOf
// 的路径在包内仍可测（否则领域型程序只能在迁出的产品用例里被覆盖）。
func stubProgramDecls() []adapter.ProgramDecl {
	return []adapter.ProgramDecl{
		{
			ID:            "stub-domain-program",
			Name:          "桩领域程序",
			Language:      "C++",
			AdapterID:     "stub-domain-adapter",
			DomainAdapter: "stub-domain-adapter",
			Minimize:      []string{"cpu_seconds"},
			ProgramType:   "distributed",
			SourceType:    "docker",
		},
	}
}

// newStubRegistry 构造「桩 Adapter 集合 + 桩领域程序声明」的 Registry。
func newStubRegistry(t *testing.T) *Registry {
	t.Helper()
	return NewRegistryWithAdapters(t.TempDir(), t.TempDir(), stubAdapterRegistry(t), stubProgramDecls()...)
}
