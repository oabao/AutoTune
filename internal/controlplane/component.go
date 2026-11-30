package controlplane

// 本文件实现 Component Adapter 领域能力（D03 §3.5）的发现与调用。
//
// 领域能力是领域扩展，不成为 RSI Core 依赖：RSI Core 通过类型断言可选发现
// （StarRocksComponentAdapter / PulsarComponentAdapter），缺省时回退通用生命周期。
// 领域能力清单的元数据来自 Domain Adapter 的 Manifest.DomainOperations（P0-5）。

import (
	"fmt"

	"rsi-platform/internal/adapter"
)

// DomainCapabilities 返回程序的领域能力清单。
//
// 清单由 Domain Adapter 的 Manifest.DomainOperations 驱动（不再按 programID 硬编码），
// 「能力是否可用」仍由类型断言判定（StarRocksComponentAdapter / PulsarComponentAdapter）。
func (r *Registry) DomainCapabilities(programID string) []DomainCapability {
	res, err := r.Resolve(programID)
	if err != nil || res == nil || res.Domain == nil {
		return nil
	}
	ops := res.Domain.DomainOperations
	if len(ops) == 0 {
		return nil
	}
	a := res.DomainAdapter
	out := make([]DomainCapability, 0, len(ops))
	for _, op := range ops {
		out = append(out, DomainCapability{
			Name:        op.Name,
			Label:       op.Label,
			Description: op.Description,
			Available:   r.supportsDomainOp(a, op.Name),
		})
	}
	return out
}

// supportsDomainOp 判断 Adapter 是否支持指定领域操作。
func (r *Registry) supportsDomainOp(a adapter.Adapter, op string) bool {
	switch op {
	// StarRocks 领域能力。
	case "get_be_configs", "collect_compaction_metrics", "collect_query_profile",
		"apply_be_config", "validate_data":
		_, ok := a.(adapter.StarRocksComponentAdapter)
		return ok
	// rollback_config 是 StarRocks / Pulsar 共有的领域操作名。
	case "rollback_config":
		_, sr := a.(adapter.StarRocksComponentAdapter)
		_, pl := a.(adapter.PulsarComponentAdapter)
		return sr || pl
	// Pulsar 领域能力。
	case "get_broker_config", "collect_publish_metrics", "collect_consume_metrics",
		"collect_backlog_metrics", "validate_message_integrity", "validate_recovery",
		"apply_broker_config":
		_, ok := a.(adapter.PulsarComponentAdapter)
		return ok
	default:
		return false
	}
}

// InvokeDomainOperation 分发领域操作，返回结构化结果。
//
// cfg 仅用于 apply_be_config / apply_broker_config（要变更的配置项）；其余操作为 nil。
func (r *Registry) InvokeDomainOperation(programID, op string, cfg map[string]interface{}) (*adapter.Result, error) {
	res, err := r.Resolve(programID)
	if err != nil {
		return nil, err
	}
	a := res.DomainAdapter
	ctx := r.Context(programID)

	switch op {
	// StarRocks 领域能力。
	case "get_be_configs":
		return callStarRocks(a, ctx, func(s adapter.StarRocksComponentAdapter) (*adapter.Result, error) {
			return s.GetBEConfigs(ctx)
		})
	case "collect_compaction_metrics":
		return callStarRocks(a, ctx, func(s adapter.StarRocksComponentAdapter) (*adapter.Result, error) {
			return s.CollectCompactionMetrics(ctx)
		})
	case "collect_query_profile":
		return callStarRocks(a, ctx, func(s adapter.StarRocksComponentAdapter) (*adapter.Result, error) {
			return s.CollectQueryProfile(ctx)
		})
	case "apply_be_config":
		return callStarRocks(a, ctx, func(s adapter.StarRocksComponentAdapter) (*adapter.Result, error) {
			return s.ApplyBEConfig(ctx, cfg)
		})
	case "validate_data":
		return callStarRocks(a, ctx, func(s adapter.StarRocksComponentAdapter) (*adapter.Result, error) {
			return s.ValidateData(ctx)
		})
	case "rollback_config":
		// rollback_config 是 StarRocks / Pulsar 共有操作名，按 Adapter 类型分发。
		if s, ok := a.(adapter.StarRocksComponentAdapter); ok {
			return s.RollbackConfig(ctx)
		}
		if p, ok := a.(adapter.PulsarComponentAdapter); ok {
			return p.RollbackConfig(ctx)
		}
		return nil, fmt.Errorf("adapter 不支持配置回滚")

	// Pulsar 领域能力。
	case "get_broker_config":
		return callPulsar(a, ctx, func(s adapter.PulsarComponentAdapter) (*adapter.Result, error) {
			return s.GetBrokerConfig(ctx)
		})
	case "collect_publish_metrics":
		return callPulsar(a, ctx, func(s adapter.PulsarComponentAdapter) (*adapter.Result, error) {
			return s.CollectPublishMetrics(ctx)
		})
	case "collect_consume_metrics":
		return callPulsar(a, ctx, func(s adapter.PulsarComponentAdapter) (*adapter.Result, error) {
			return s.CollectConsumeMetrics(ctx)
		})
	case "collect_backlog_metrics":
		return callPulsar(a, ctx, func(s adapter.PulsarComponentAdapter) (*adapter.Result, error) {
			return s.CollectBacklogMetrics(ctx)
		})
	case "validate_message_integrity":
		return callPulsar(a, ctx, func(s adapter.PulsarComponentAdapter) (*adapter.Result, error) {
			return s.ValidateMessageIntegrity(ctx)
		})
	case "validate_recovery":
		return callPulsar(a, ctx, func(s adapter.PulsarComponentAdapter) (*adapter.Result, error) {
			return s.ValidateRecovery(ctx)
		})
	case "apply_broker_config":
		return callPulsar(a, ctx, func(s adapter.PulsarComponentAdapter) (*adapter.Result, error) {
			return s.ApplyBrokerConfig(ctx, cfg)
		})

	default:
		return nil, fmt.Errorf("未知领域操作: %s", op)
	}
}

func callStarRocks(a adapter.Adapter, ctx *adapter.Context, fn func(adapter.StarRocksComponentAdapter) (*adapter.Result, error)) (*adapter.Result, error) {
	s, ok := a.(adapter.StarRocksComponentAdapter)
	if !ok {
		return nil, fmt.Errorf("adapter 不支持 StarRocks 领域能力")
	}
	return fn(s)
}

func callPulsar(a adapter.Adapter, ctx *adapter.Context, fn func(adapter.PulsarComponentAdapter) (*adapter.Result, error)) (*adapter.Result, error) {
	p, ok := a.(adapter.PulsarComponentAdapter)
	if !ok {
		return nil, fmt.Errorf("adapter 不支持 Pulsar 领域能力")
	}
	return fn(p)
}

// restoreComponentConfig 在任务结束后恢复领域配置（消除参数优化的配置副作用）。
//
// 通过类型断言可选调用：StarRocks 回滚 BE/FE 配置、Pulsar 回滚 Broker 运行时配置；
// 无领域回滚能力或无需回滚时静默跳过。失败不阻断任务结果（尽力而为）。
func restoreComponentConfig(a adapter.Adapter, ctx *adapter.Context) {
	if s, ok := a.(adapter.StarRocksComponentAdapter); ok {
		_, _ = s.RollbackConfig(ctx)
	}
	if p, ok := a.(adapter.PulsarComponentAdapter); ok {
		_, _ = p.RollbackConfig(ctx)
	}
}
