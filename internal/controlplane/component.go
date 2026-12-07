package controlplane

// 本文件实现 Domain Adapter 领域能力（D03 §3.5）的发现与调用。
//
// 领域能力是领域扩展，不成为 RSI Core 依赖：RSI Core 通过**通用契约**
// （adapter.DomainOperationInvoker / adapter.DomainStateRestorer）可选发现，
// 缺省时回退通用生命周期。领域能力清单的元数据来自 Domain Adapter 的
// Manifest.DomainOperations（P0-5）。
//
// ★ 本文件**不出现任何领域操作名常量、映射表、case 分支**：操作名是
// Adapter 与用户之间的协议（见 internal/adapter/component.go 的文件注释），
// Core 只负责转达。新增一个 Domain Adapter 不需要改本文件。

import (
	"fmt"

	"rsi-platform/internal/adapter"
)

// DomainCapabilities 返回程序的领域能力清单。
//
// 元数据来自 Domain Adapter 的 Manifest.DomainOperations（不再按 programID 硬编码），
// 「能力是否可用」由 Adapter 自答（见 adapter.DomainOperationInvoker）。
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
//
// 唯一依据是 Adapter 自己的回答（实现方从自己的 Manifest.DomainOperations 派生）。
// Core 不保存、不推断任何操作名 —— 这是 P1 的核心不变量：一旦这里出现操作名，
// 新增 Domain Adapter 就必须改 Core，等于「产品结构」挪到了 Core 里。
func (r *Registry) supportsDomainOp(a adapter.Adapter, op string) bool {
	inv, ok := a.(adapter.DomainOperationInvoker)
	if !ok {
		return false
	}
	return inv.SupportsDomainOperation(op)
}

// InvokeDomainOperation 转发领域操作，返回结构化结果。
//
// cfg 仅用于配置变更类操作（要变更的配置项）；其余操作为 nil。
// 签名与语义与 P1a 之前**完全一致** —— HTTP 层（cmd/rsi-web/main.go:919）与
// 前端（web/src/api/client.ts:312）无需任何改动。
func (r *Registry) InvokeDomainOperation(programID, op string, cfg map[string]interface{}) (*adapter.Result, error) {
	res, err := r.Resolve(programID)
	if err != nil {
		return nil, err
	}
	inv, ok := res.DomainAdapter.(adapter.DomainOperationInvoker)
	if !ok {
		return nil, fmt.Errorf("adapter 不支持领域能力操作: %s", op)
	}
	return inv.InvokeDomainOperation(r.Context(programID), op, cfg)
}

// restoreComponentConfig 在任务结束后恢复领域配置（消除参数优化的配置副作用）。
//
// 通过可选契约调用：有 DomainStateRestorer 就恢复，无则静默跳过（尽力而为，
// 不阻断任务结果）。回滚是否**真的成功**由 RollbackVerifier 另有通道核验，
// 不靠这里。
//
// 消费点：internal/controlplane/runner.go:537 的 defer。
func restoreComponentConfig(a adapter.Adapter, ctx *adapter.Context) {
	if rs, ok := a.(adapter.DomainStateRestorer); ok {
		_, _ = rs.RestoreDomainState(ctx)
	}
}
