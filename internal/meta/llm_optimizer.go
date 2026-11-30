package meta

import (
	"context"
	"fmt"
	"strings"

	"rsi-platform/internal/llm"
)

// 本文件实现 LLM 驱动的策略生成（D02 §5.2.7 Meta-Optimizer Agent）。
//
// 用 meta_optimizer 槽位的模型分析历史任务结果，提出策略改进候选。
// 约束（D02 §5.2.7）：只改进策略（prompt/搜索/预算/排序），不修改 Evaluator 的正确性门禁与安全约束，
// 也不能自行宣布策略有效——有效性必须经影子评估（由 controlplane 编排的离线回放 + 对比）。

// StrategyImprovement 是 LLM 生成的策略改进。
type StrategyImprovement struct {
	Type      StrategyType           `json:"type"`
	Config    map[string]interface{} `json:"config"`
	Rationale string                 `json:"rationale"`
}

const metaOptimizerSystem = `你是 RSI 平台的 Meta-Optimizer Agent，负责优化 RSI 自身的优化策略。
基于历史优化任务的结果，提出一条可落地的策略改进。你只能改进策略（prompt/搜索参数/预算分配/候选排序），
绝不能修改 Evaluator 的正确性约束与安全门禁，也不能宣称策略已有效（有效性需经影子评估）。
只输出一个 JSON 对象，不要输出其它文字。格式：
{"type":"prompt|budget_allocation|search_algorithm|candidate_ranking","config":{...},"rationale":"改进理由"}
当 type=prompt 时，config 需含 {"prompt":"改进后的 Optimizer system prompt（保留原有结构化 JSON 输出要求）"}。`

// LLMStrategyOptimizer 是 LLM 驱动的策略生成器。
type LLMStrategyOptimizer struct {
	resolver llm.Resolver
}

// NewLLMStrategyOptimizer 创建 LLM 策略生成器。
func NewLLMStrategyOptimizer(resolver llm.Resolver) *LLMStrategyOptimizer {
	return &LLMStrategyOptimizer{resolver: resolver}
}

// client 返回 meta_optimizer 槽位的模型客户端（未配置返回 nil）。
func (o *LLMStrategyOptimizer) client() *llm.Client {
	if o.resolver == nil {
		return nil
	}
	return o.resolver.ClientFor(llm.RoleMetaOptimizer)
}

// ProposeImprovement 分析历史任务，提出一条策略改进。
func (o *LLMStrategyOptimizer) ProposeImprovement(ctx context.Context, history []TaskOutcome) (*StrategyImprovement, error) {
	cl := o.client()
	if cl == nil {
		return nil, fmt.Errorf("meta_optimizer 角色未配置模型")
	}
	user := fmt.Sprintf("历史优化任务（%d 个）：%s\n请分析失败或低收益的原因，提出一条策略改进。",
		len(history), formatOutcomes(history))
	var out StrategyImprovement
	if err := cl.CompleteJSON(ctx, metaOptimizerSystem, user, &out); err != nil {
		return nil, err
	}
	if out.Type == "" || out.Config == nil {
		return nil, fmt.Errorf("模型未返回有效策略改进")
	}
	out.Type = normalizeType(out.Type)
	return &out, nil
}

// formatOutcomes 将历史任务结果格式化为简洁文本。
func formatOutcomes(history []TaskOutcome) string {
	if len(history) == 0 {
		return "(无历史)"
	}
	parts := make([]string, 0, len(history))
	for _, o := range history {
		status := "失败"
		if o.Improved {
			status = fmt.Sprintf("改善 %.1f%%", o.Improvement*100)
		}
		parts = append(parts, fmt.Sprintf("%s(%s)", o.TaskID, status))
	}
	return strings.Join(parts, ", ")
}

// normalizeType 将 LLM 输出的类型归一化为合法 StrategyType（非法值兜底 prompt）。
func normalizeType(t StrategyType) StrategyType {
	switch t {
	case StrategySearchAlgorithm, StrategyCandidateRanking, StrategyBudgetAllocation,
		StrategyKnowledgeRetrieval, StrategyPrompt:
		return t
	default:
		return StrategyPrompt
	}
}
