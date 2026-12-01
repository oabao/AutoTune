package replay

import (
	"strings"

	"rsi-platform/internal/adapter"
)

// CaptureSourceSnapshot 采集 source 型程序的源码快照（复用 SourceOptimizationAdapter.ParseSource）。
//
// 仅当 Adapter 实现了 SourceOptimizationAdapter 且 ParseSource 成功返回非空源码时才会返回
// 非 nil 快照；否则返回 nil（binary/docker 型程序或无源码能力的 Adapter 无需源码快照）。
func CaptureSourceSnapshot(a adapter.Adapter, ctx *adapter.Context) *SourceSnapshot {
	if a == nil || ctx == nil {
		return nil
	}
	sa, ok := a.(adapter.SourceOptimizationAdapter)
	if !ok {
		return nil
	}
	res, err := sa.ParseSource(ctx)
	if err != nil || res == nil || res.Status != adapter.StatusSuccess {
		return nil
	}
	file, _ := res.Data["file"].(string)
	content, _ := res.Data["source"].(string)
	if strings.TrimSpace(content) == "" {
		return nil
	}
	return &SourceSnapshot{
		File:    file,
		Content: content,
		SHA256:  ComputeSHA256([]byte(content)),
	}
}
