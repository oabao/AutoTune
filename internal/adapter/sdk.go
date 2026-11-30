package adapter

// Adapter 是所有 Adapter 必须实现的核心接口（D03 §3.1 的 12 个基础接口）。
//
// 这属于 Generic Adapter 层：所有程序都必须实现的基础能力。
// 语言层（Language Adapter）和领域层（Domain Adapter）在此基础上叠加扩展接口。
type Adapter interface {
	// Describe 返回 Adapter 的元数据和能力声明（Manifest）。
	Describe() *Manifest

	// Discover 发现程序结构、版本和运行环境。
	Discover(ctx *Context) (*Result, error)

	// ValidateEnvironment 检查执行环境是否满足要求。
	ValidateEnvironment(ctx *Context) (*Result, error)

	// Inspect 分析程序结构和基础指标。
	Inspect(ctx *Context) (*Result, error)

	// DiscoverParameters 发现可调参数及其约束。
	DiscoverParameters(ctx *Context) (*Result, error)

	// ApplyConfiguration 应用候选配置（D03 §3.3 原则二：必须幂等）。
	ApplyConfiguration(ctx *Context, configuration map[string]interface{}) (*Result, error)

	// Start 启动目标程序。
	Start(ctx *Context) (*Result, error)

	// Stop 停止目标程序。
	Stop(ctx *Context) (*Result, error)

	// HealthCheck 检查目标程序状态。
	HealthCheck(ctx *Context) (*Result, error)

	// CollectMetrics 采集运行指标。
	CollectMetrics(ctx *Context) (*Result, error)

	// Benchmark 执行 Benchmark。
	Benchmark(ctx *Context) (*Result, error)

	// ValidateCorrectness 验证业务正确性。
	ValidateCorrectness(ctx *Context) (*Result, error)
}

// SourceOptimizationAdapter 是源码优化能力的扩展接口（D03 §3.2）。
//
// 只有达到 L3（Source Optimization）能力的 Adapter 才需要实现。
type SourceOptimizationAdapter interface {
	ParseSource(ctx *Context) (*Result, error)
	AnalyzeSource(ctx *Context) (*Result, error)
	LocateHotspots(ctx *Context) (*Result, error)
	ApplyPatch(ctx *Context, patch map[string]interface{}) (*Result, error)
	Build(ctx *Context) (*Result, error)
	RunTests(ctx *Context) (*Result, error)
}

// DistributedSystemAdapter 是分布式系统能力的扩展接口（D03 §3.2）。
//
// 只有达到 L4（Advanced Optimization）能力的 Adapter 才需要实现。
type DistributedSystemAdapter interface {
	DiscoverComponents(ctx *Context) (*Result, error)
	DiscoverTopology(ctx *Context) (*Result, error)
	CollectClusterMetrics(ctx *Context) (*Result, error)
	ApplyClusterConfiguration(ctx *Context, configuration map[string]interface{}) (*Result, error)
	ValidateClusterHealth(ctx *Context) (*Result, error)
}
