package benchmark

import (
	"log"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/warmup"
)

// 本文件是 P0-1「预热失败分流」在**实际执行路径**上的落地。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §1.2
//
// 改造前（benchmark.go 的预热调用）：
//
//	_, _ = a.Benchmark(actx)   // ← 错误被完全丢弃
//
// 为什么会出事：预热失败若是「程序根本没起来」，后面 3 个正式轮次照样跑，
// 采到的是一堆垃圾数据，而报告看起来完全正常 —— 每轮都「成功」返回了数字，
// 状态 COMPLETED，**没有任何信号**说明这次实验不该被采信。
//
// 改造后：错误按类型分流（规则实现在 internal/warmup，与 ④ 阶段化流水线共用同一份），
// 阻断时返回可判别的 *warmup.BlockedError（上层据此判 INFRASTRUCTURE_INVALID），
// 降级时把 warmup_degraded 写进 BenchmarkResult.Warmup。

// WarmupReport 是预热阶段的结论，随 BenchmarkResult 一起持久化。
//
// 为什么必须落在结果里（而不是只写日志）：
// 「这次预热是降级的、样本可能偏冷」是一个**会被下游用来解释指标质量**的事实。
// 只存在于中间返回值时，用户看到的是一个完整成功的结果，
// 无法解释「为什么这批数字比上次差」。
type WarmupReport struct {
	// Executed 表示预热轮实际执行过（Skipped 为其反面）。
	Executed bool `json:"executed"`
	// Skipped 表示未执行预热（WarmupSeconds=0 或 Adapter 不支持）。
	Skipped bool `json:"skipped,omitempty"`
	// SkipReason 说明为什么跳过。
	SkipReason string `json:"skip_reason,omitempty"`
	// Degraded 表示预热失败但已降级继续（warmup_degraded 告警）。
	Degraded bool `json:"degraded,omitempty"`
	// Policy 是本次判定使用的处置策略。
	Policy adapter.WarmupMode `json:"policy,omitempty"`
	// FailureKind 是失败的**结构化类别**（缺失时为关键词表归类结果）。
	FailureKind warmup.Kind `json:"failure_kind,omitempty"`
	// FailureStage 是失败阶段的结构化信号（Adapter 可上报）。
	//
	// ⚠️ N31：**今天没有任何生产者，且唯一的消费方在已废弃的执行路径上**。
	//
	// # 为什么它是空的（不是「还没接」而是「接不上」）
	//
	// 这个信号要回答「失败只发生在预热首轮，还是持续到稳态」。而 `runWarmup`
	// 的语义是「跑一次、失败就分流」—— **失败后不会再跑正式轮次**，
	// 所以「后续轮次是否恢复」这个信息在那一刻**尚未产生**。任何在预热期
	// 填这个字段的适配器都只能靠猜，而猜出来的 FIRST_ROUND 会让受污染样本
	// 进主统计（正是 F12 要防的形态）。
	//
	// 全仓 `Warmup()` 的生产实现数为 0（三个实现者全在测试里），
	// 所以连「适配器上报」这条路今天也不存在。
	//
	// # 唯一的消费方在死路径上
	//
	// `controlplane.warmupScopeOf` → `experiment.PrepareSamplesForStats` 的
	// `WarmupScope`，属 ④ 的 23 节点流水线 —— N32 已判定它不是执行路径。
	// 活跃路径（`optimizer.Runner` / `agent.Runner`）**完全不读本字段**：
	// 它只看预热是否 `Degraded`（告警），以及失败是否带结构化错误码（跳过或阻断）。
	//
	// # 因此本字段的诚实状态是
	//
	//	零值（不知道）是**正确且唯一**的取值 —— 不是我漏填。
	//	守卫生效边界：`internal/optimizer/n31_stage_has_no_producer_test.go`
	//	（如果有人真的给活路径接了 Stage，那条用例会红，迫使同时修这里与文档）。
	FailureStage warmup.Stage `json:"failure_stage,omitempty"`
	// Reason 是人可读说明（不参与机器判定）。
	Reason string `json:"reason,omitempty"`
}

// warmupReportOf 把分流结论转成可持久化的报告。
func warmupReportOf(out warmup.Outcome) WarmupReport {
	return WarmupReport{
		Executed:     !out.Skipped,
		Skipped:      out.Skipped,
		SkipReason:   out.SkipReason,
		Degraded:     out.Degraded,
		Policy:       out.Policy,
		FailureKind:  out.Kind,
		FailureStage: out.Stage,
		Reason:       out.Reason,
	}
}

// runWarmup 执行预热并按规则分流。
//
// 返回的 error 仅在**阻断**时非 nil，且类型为 *warmup.BlockedError。
// 降级（warmup_degraded）不返回 error：它是告警，不是失败 ——
// 返回 error 会让上层把一次可用实验当成失败丢掉。
func (e *Engine) runWarmup(a adapter.Adapter, actx *adapter.Context, workload Workload) (WarmupReport, error) {
	var manifest *adapter.Manifest
	if a != nil {
		manifest = a.Describe()
	}

	req := warmup.Request{
		WarmupSeconds: workload.WarmupSeconds,
		Capability:    warmup.CapabilityOf(a, manifest),
	}

	out := warmup.Run(req, func() (*adapter.Result, error) {
		return a.Benchmark(actx)
	})

	if out.Degraded {
		// 必须留下痕迹：降级不是「什么都没发生」，而是「这次样本可能偏冷」。
		log.Printf("警告：预热降级（warmup_degraded），继续正式采集（策略 %s，类别 %s）：%s",
			out.Policy, out.Kind, out.Reason)
	}
	return warmupReportOf(out), out.Err()
}
