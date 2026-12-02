package optimizer

import (
	"fmt"
	"strings"

	"rsi-platform/internal/benchmark"
)

// 本文件实现设计 F-补4（第 1249 行）的三条「资源指标降级/不可得」事件。
//
// # 为什么必须有这三条事件
//
// serve 模式的资源指标只可能来自**平台侧采样**（cgroup / docker stats），客户端上报的
// 只有延迟与吞吐。镜像不具备 cgroup 读取能力时整条降级链会一路落到 unavailable，
// 而「硬约束检查」对缺失指标的处理是**保守判 INFEASIBLE**。
// 于是会出现「所有候选都 INFEASIBLE、Pareto 前沿为空」——看起来像候选质量问题，
// 实际是环境缺陷。这三条事件把两种情况明确区分开：
//
//	第 1 条（降级到 docker stats）：由采样引擎产出（ServeRunSummary.Degraded 里的
//	    「资源指标已降级为 docker stats」提示），调用方按数据可信度提示原样透出——本文件不重复实现；
//	第 2 条（候选因资源指标不可得被判 INFEASIBLE）：Observe 的返回值；
//	第 3 条（任务级覆盖率告警）：Alert 的返回值。
//
// # 为什么用「有没有 cpu_seconds」判资源指标是否可得
//
// `ServeRunSummary.ResourceSrc` 为空既可能是「cgroup 正常」也可能是「一次都没采到」，
// 无法区分（PR #19 的 QA 报告结论）。`benchmark.MetricCPUSeconds` 是导出给上层做这个判断的
// 常量，它的存在与否就是唯一可靠依据——客户端永远不会上报这个名字的指标。

// ResourceCoverageThreshold 是任务级告警阈值：**超过**该比例的候选因资源指标不可得被淘汰，
// 说明是环境性缺陷而不是候选质量问题（设计 F-补4 定稿 50%）。
const ResourceCoverageThreshold = 0.5

// ResourceCoverage 统计「候选因资源指标不可得被判 INFEASIBLE」的占比（F-补4 第 2/3 条事件）。
//
// 值语义：零值可用（两个计数从 0 开始），规则化引擎与 LLM Runner 各自持有一个实例。
type ResourceCoverage struct {
	// total 是已评价的候选数（分母：只算真的跑出结果的候选，跳过与基础设施失败不计）。
	total int
	// eliminated 是因资源指标不可得被判 INFEASIBLE 的候选数（分子）。
	eliminated int
}

// Observe 观察一个已评价的候选，返回第 2 条事件文案（不需要发事件时返回空串）。
//
// subject 是事件主语（调用方传「候选 <ID> 」这类前缀，与其它事件文案保持一致）。
// 只在「被判 INFEASIBLE 且缺的是资源指标」时告警：仅仅缺指标但被别的规则判为
// INVALID / REGRESSION 时不需要这条噪音。
func (c *ResourceCoverage) Observe(subject string, result *benchmark.BenchmarkResult, goal *Goal, classification string) string {
	if c == nil || result == nil {
		return ""
	}
	c.total++
	if hasResourceMetrics(result) {
		return ""
	}
	if classification != ClassInfeasible {
		return ""
	}
	missing := missingConstraintMetrics(result, goal)
	if len(missing) == 0 {
		// 判 INFEASIBLE 但缺的不是任何一个硬约束指标：不是资源指标的问题，
		// 交回给既有的评价事件（这里不能凭空造一条误报）。
		return ""
	}
	c.eliminated++
	return fmt.Sprintf(
		"%s因资源指标不可得被判 INFEASIBLE（不是候选质量问题：资源指标只来自平台侧采样，通常是镜像不具备 cgroup 读取能力）：约束 %s",
		subject, strings.Join(missing, " / "))
}

// Alert 返回任务级覆盖率告警文案（未超过阈值返回空串）。
//
// 阈值用「严格大于 50%」：恰好一半属于正常噪声边界（个别镜像 / 个别窗口抖动），
// 高于它才说明整批数据都缺资源指标。
func (c *ResourceCoverage) Alert() string {
	if c == nil || c.total == 0 || c.eliminated == 0 {
		return ""
	}
	ratio := float64(c.eliminated) / float64(c.total)
	if ratio <= ResourceCoverageThreshold {
		return ""
	}
	return fmt.Sprintf(
		"当前环境下资源约束可能不适用（%d/%d 个候选因资源指标不可得被淘汰，占 %.0f%%），建议检查镜像是否支持 cgroup 读取，或调整 constraints",
		c.eliminated, c.total, ratio*100)
}

// hasResourceMetrics 报告结果里是否带上了资源采样指标（唯一可靠依据，见文件头）。
func hasResourceMetrics(result *benchmark.BenchmarkResult) bool {
	if result == nil {
		return false
	}
	_, ok := result.Metrics[benchmark.MetricCPUSeconds]
	return ok
}

// missingConstraintMetrics 返回「硬约束声明了、但结果里没有」的指标名（保持约束声明顺序）。
func missingConstraintMetrics(result *benchmark.BenchmarkResult, goal *Goal) []string {
	if result == nil || goal == nil {
		return nil
	}
	missing := make([]string, 0, len(goal.Constraints))
	for _, c := range goal.Constraints {
		if _, ok := result.Metrics[c.Metric]; ok {
			continue
		}
		missing = append(missing, c.Metric)
	}
	return missing
}
