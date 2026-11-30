package adapter

// Component Adapter（D03 §3.5）：补充具体产品的领域知识。
//
// 与 Generic / Language Adapter 不同，Component Adapter 是「领域扩展」——负责
// 软件版本识别、专用参数定义、专用性能指标、产品运行状态、领域正确性验证、
// 专用 Benchmark、安全的配置变更。这些接口只是领域扩展，不应成为 RSI Core 的依赖：
// RSI Core 通过类型断言（可选调用）发现并消费领域能力，缺省时回退通用生命周期。

// StarRocksComponentAdapter 是 StarRocks 领域能力扩展接口（D03 §3.5）。
//
// 案例目标（D03 §12.2）：降低 StarRocks BE Compaction CPU 峰值，同时降低查询干扰。
// 领域能力聚焦：BE 配置读取、Compaction 指标、查询 Profile、BE 配置安全变更与回滚、数据正确性验证。
type StarRocksComponentAdapter interface {
	// GetBEConfigs 读取 BE 配置（key=value）。
	GetBEConfigs(ctx *Context) (*Result, error)

	// CollectCompactionMetrics 采集 BE Compaction 领域指标（base/cumulative/update 三类）。
	CollectCompactionMetrics(ctx *Context) (*Result, error)

	// CollectQueryProfile 采集查询 Profile / 延迟分布（P50/P99/max，Query P99 验证）。
	CollectQueryProfile(ctx *Context) (*Result, error)

	// ApplyBEConfig 变更 BE 配置（安全：记录旧值，供 RollbackConfig 回滚）。
	ApplyBEConfig(ctx *Context, configuration map[string]interface{}) (*Result, error)

	// ValidateData 执行领域数据正确性验证。
	ValidateData(ctx *Context) (*Result, error)

	// RollbackConfig 回滚 BE 配置到 ApplyBEConfig 前的值。
	RollbackConfig(ctx *Context) (*Result, error)
}

// PulsarComponentAdapter 是 Pulsar 领域能力扩展接口（D03 §3.5）。
//
// 案例目标（D03 §12.3）：降低 Broker CPU/内存成本，同时保证消息可靠性和读写性能。
// 领域能力聚焦：Broker 配置读取、发布/消费/积压指标、消息完整性验证、故障恢复验证。
type PulsarComponentAdapter interface {
	// GetBrokerConfig 读取 Broker 运行时配置。
	GetBrokerConfig(ctx *Context) (*Result, error)

	// CollectPublishMetrics 采集发布（Publish）领域指标（速率/吞吐）。
	CollectPublishMetrics(ctx *Context) (*Result, error)

	// CollectConsumeMetrics 采集消费（Consume）领域指标（速率/吞吐）。
	CollectConsumeMetrics(ctx *Context) (*Result, error)

	// CollectBacklogMetrics 采集消息积压（Backlog）领域指标。
	CollectBacklogMetrics(ctx *Context) (*Result, error)

	// ValidateMessageIntegrity 执行消息完整性验证（序号连续、无丢失、无重复、无乱序）。
	ValidateMessageIntegrity(ctx *Context) (*Result, error)

	// ValidateRecovery 执行故障恢复验证（重启后消息不丢失）。
	ValidateRecovery(ctx *Context) (*Result, error)

	// ApplyBrokerConfig 变更 Broker 运行时配置（记录旧值，供 RollbackConfig 回滚）。
	ApplyBrokerConfig(ctx *Context, configuration map[string]interface{}) (*Result, error)

	// RollbackConfig 回滚 Broker 运行时配置到 ApplyBrokerConfig/ApplyConfiguration 前。
	RollbackConfig(ctx *Context) (*Result, error)
}
