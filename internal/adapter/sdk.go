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
//
// # ParseSource 返回值的路径约定（必须实现方与调用方一致）
//
// Data["file"] 是「目标源码文件」的路径，调用方（agent.RunSourceOptimization）会用它
// 重建一份 worktree 副本：`CreateWorktreeIn(base, file)`。因此 Data 必须同时给出基目录：
//
//	Data["file"]  —— 目标文件路径，相对于 Data["root"]（见下）表达；
//	Data["root"]  —— 工程根，相对于 ctx.WorkDir 表达，用 '/' 分隔；
//	                空串或 "." 表示「工程根就是 ctx.WorkDir」。
//
// 为什么必须显式声明 root，而不是让调用方假定 base == ctx.WorkDir：
// 有 SourceDir 的多目录工程（如 examples/js-demo，BuildSpec.SourceDir="examples/js-demo"）
// 里，适配器眼里的「工程根」是 <WorkDir>/examples/js-demo，它返回的 file 也相对于那里
// （"index.js"）。调用方若仍从 ctx.WorkDir 拼 "index.js"，拼出来是 <WorkDir>/index.js
// —— 文件不存在，worktree 建不出来，整段源码优化静默跳过。
// 历史上就是这样漏的：其余 demo 的 SourceDir 为空，两个口径恰好重合，问题被掩盖。
//
// 声明 root 之后，调用方能把 file 精确还原成绝对路径，且 worktree 的布局（工程根 = 副本根）
// 与原工程一致，适配器后续的 Build / RunTests / ApplyPatch 都不需要改。
type SourceOptimizationAdapter interface {
	ParseSource(ctx *Context) (*Result, error)
	AnalyzeSource(ctx *Context) (*Result, error)
	LocateHotspots(ctx *Context) (*Result, error)
	ApplyPatch(ctx *Context, patch map[string]interface{}) (*Result, error)
	Build(ctx *Context) (*Result, error)
	RunTests(ctx *Context) (*Result, error)
}

// EvidenceAdapter 是「能产出结构化性能诊断材料」的可选能力接口。
//
// # 为什么单独抽一个接口，而不是塞进 SourceOptimizationAdapter
//
// LocateHotspots 的契约只有「给我热点函数名」，这是**给平台用**的（函数级 Patch 需要精确
// 函数名）。而「让负责改代码的 agent 自己判断问题在哪」需要的是一整份证据：调用树、占比、
// 位置归因、在算/在等的拆分、以及（可能的）线程内部画像。
//
// 两者信息量差一个数量级，如果合并成一个接口：
//   - 所有已实现 SourceOptimizationAdapter 的适配器都被迫改造（Go/C++/Java/Python/PHP/Rust…）；
//   - 没有证据能力的适配器只能返回空，调用方无法区分「没有证据」与「证据是空的」。
//
// 抽成可选接口后，只有真正具备采集能力的适配器实现它，调用方用类型断言探测，
// 不支持的适配器走「无诊断文件」的降级路径（task 里如实说明，而不是假装有）。
//
// Data 约定（实现方必须提供）：
//   - "hotspots"         []string  热点函数名（可为空，调用方会自行降级）
//   - "diagnostics_path"  string   诊断文件的绝对路径（agent 直接读它）
//   - "diagnostics_rel"   string   诊断文件相对工程根的路径（展示与跨环境引用）
//   - "summary"           string   一行摘要（用于事件流）
type EvidenceAdapter interface {
	CollectEvidence(ctx *Context) (*Result, error)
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
