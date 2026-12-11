// Package optimizer 实现 RSI Core 与 Optimization Engine（D02、D07）。
//
// 负责优化目标管理、程序分析、搜索空间、搜索算法、候选管理、独立评价与编排闭环。
package optimizer

import (
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
)

// Constraint 是硬约束（D02 §3.2 constraints）。
type Constraint struct {
	Metric   string  `json:"metric"`
	Operator string  `json:"operator"` // >= <= > < ==
	Value    float64 `json:"value"`
}

// Goal 是结构化的优化目标（D02 §3.2）。
type Goal struct {
	Object         *model.ObjectRef `json:"object,omitempty"`
	ID             string           `json:"goal_id"`
	Minimize       []string         `json:"minimize"`
	Constraints    []Constraint     `json:"constraints"`
	MaxExperiments int              `json:"max_experiments"`

	// PracticalEffects 是「各指标相对变化达到多少才算实际有意义」（指标名 → 比例，0.10 = 10%）。
	//
	// # 为什么挂在 Goal 上，而不是给 Evaluate 加参数
	//
	// Goal 本来就是**评价契约**（D02 §3.4：所有 Agent 与 Evaluator 必须遵循该契约），
	// 评价需要知道的「拿什么比、和谁比、多大算有意义」都属于它的语义。挂在这里，
	// Evaluate / EvaluateWithBaselineStats 的签名不必变动（否则 controlplane、agent、
	// replay、tests 里三十多个调用点都要跟着改一遍，而它们的语义一个都没变）。
	//
	// # 为什么是 map[string]float64 而不是 adapter.MetricSchema
	//
	// 评价层只需要「指标名 → 阈值」，不需要知道 Adapter 的存在。虽然 optimizer 目前
	// 已 import 了 adapter（BuildSpace 吃 adapter.ParameterSchema），但让**判定逻辑**
	// 直接吃 adapter 类型会把依赖方向固化：以后想给「非 Adapter 来源的指标」
	// （例如矩阵聚合、用户手工声明）配阈值，就得再造一条路径。map 是最小契约。
	// Adapter 侧由 (*adapter.Manifest).PracticalEffects() 投影成这个 map。
	//
	// 空/nil 表示「一个指标都没声明」，此时全部回落平台缺省（见 defaultPracticalEffect），
	// 并在判定原因里写明来源。由调用方（Engine.Run / Runner.Run）在拿到 Adapter 后填好；
	// 直接调用 Evaluate 的单测可以手填。
	//
	// # 当前只有 Adapter 能声明，用户端未开放（刻意如此，不是遗漏）
	//
	// 这个字段**不接用户输入**：controlplane 的 Goal DTO 上没有对应字段，
	// goalToOptimizer / goalFromOptimizer 都不转发它，接口调用方即使传了也会被丢弃。
	// 理由是「多大变化值得在意」取决于**指标的噪声结构**，而判断噪声需要实测数据，
	// 用户手里没有 —— 开放它最常见的结果是用户填一个低于噪声带的数字，
	// 于是噪声被盖章成结论。
	//
	// 若将来要开放，必须先定义 **用户 > Adapter > 缺省** 的优先级，并一起做到：
	//   - reason / 事件流要能区分「用户强制指定」「Adapter 声明」「平台缺省」三个来源，
	//     否则同一个 10% 有三种来路却长得一样，用户无从复核；
	//   - 用户值低于该指标实测噪声带时必须 emit 告警（不静默接受）。
	// 在这些定下来之前，保持「只有 Adapter 能声明」是**有意的最小面**。
	PracticalEffects map[string]float64 `json:"practical_effects,omitempty"`

	// practicalEffectOrigin 是 PracticalEffects 的**来源标签**（空 = 默认判定：
	// 有的标记为「指标声明」，多余的走「平台缺省」）。
	//
	// 刻意不导出、也不序列化：
	//   - 它不是用户提交的目标的一部分（GoalHash 与报告里的 goal 必须与用户提交的一致，
	//     多一个字段就变哈希，检查点续跑会被误判成「目标变了」）；
	//   - 只影响 reason/事件文案的来源标注，由 WithPracticalEffectsFrom 在副本上设置。
	// 目前唯一的非空取值是 OriginReplayArtifact（回放路径）。
	verification          *adapter.VerificationContract
	practicalEffectOrigin string
}

// validOperators 是合法的约束操作符（D07 §3.4 受限表达式，禁止任意表达式）。
var validOperators = map[string]bool{
	">=": true, "<=": true, ">": true, "<": true, "==": true,
}

func (g *Goal) validateCriteria() error {
	if len(g.Minimize) == 0 {
		return fmt.Errorf("minimize 目标不能为空")
	}
	for _, c := range g.Constraints {
		if c.Metric == "" {
			return fmt.Errorf("约束 metric 不能为空")
		}
		if !validOperators[c.Operator] {
			return fmt.Errorf("非法约束操作符 %q", c.Operator)
		}
	}
	return nil
}

// Validate 校验 Goal 完整性（D02 §3.4：所有 Agent 与 Evaluator 必须遵循该契约）。
func (g *Goal) Validate() error {
	if err := g.validateCriteria(); err != nil {
		return err
	}
	if g.MaxExperiments <= 0 {
		return fmt.Errorf("实验预算必须大于 0")
	}
	return nil
}

// Check 判断给定指标值是否满足该约束。
func (c *Constraint) Check(value float64) bool {
	switch c.Operator {
	case ">=":
		return value >= c.Value
	case "<=":
		return value <= c.Value
	case ">":
		return value > c.Value
	case "<":
		return value < c.Value
	case "==":
		return value == c.Value
	default:
		return false
	}
}
