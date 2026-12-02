package optimizer

import (
	"rsi-platform/internal/adapter"
)

// Parameter 是搜索空间中的参数（D07 §3.1 统一参数模型）。
type Parameter struct {
	Name    string      `json:"name"`
	Type    string      `json:"type"` // integer / float / boolean / enum
	Min     float64     `json:"min,omitempty"`
	Max     float64     `json:"max,omitempty"`
	Step    float64     `json:"step,omitempty"`
	Enum    []string    `json:"enum,omitempty"`
	Default interface{} `json:"default,omitempty"`
}

// SearchSpace 是统一搜索空间（D07 §3）。
type SearchSpace struct {
	Parameters []Parameter `json:"parameters"`
}

// nonTunableParamType 是不进入搜索空间的参数类型。
//
// # 为什么 "string" 不能是搜索维度（这不是「少个参数」，而是会**破坏运行**）
//
// string 类型没有上下界与枚举，网格搜索 / 随机搜索对它只能产出**零值**（空串）。
// 而各适配器的 string 参数几乎全是「程序策略」而不是可调量：
//
//	js:  entry / source / run_args / bench_args / mode_flag
//	php: entry / docroot / router / php_ini / run_args
//
// 候选一旦把这些键写成空串，ApplyConfiguration 就会覆盖掉程序声明的策略。真机后果
// （PR-B2 实测）：js-demo 的 mode_flag 被抹掉 ⇒ serve 命令不再带 `--mode=serve`
// ⇒ 容器立刻以 exit=0 退出 ⇒ **每个候选都被跳过，serve 评测一个候选都出不来**。
// 因此它们必须留在程序配置里、不进搜索空间（用户要改就直接改程序配置）。
const nonTunableParamType = "string"

// BuildSpace 将 Adapter 的参数 Schema 转换为统一搜索空间（D07 §3.3 来源一：Adapter）。
func BuildSpace(schemas []adapter.ParameterSchema) (*SearchSpace, error) {
	space := &SearchSpace{Parameters: make([]Parameter, 0, len(schemas))}
	for _, s := range schemas {
		// string 类型不是可调量，理由见 nonTunableParamType。
		if s.Type == nonTunableParamType {
			continue
		}
		p := Parameter{
			Name:    s.Name,
			Type:    s.Type,
			Enum:    s.Enum,
			Default: s.Default,
			Min:     toFloat(s.Minimum),
			Max:     toFloat(s.Maximum),
		}
		space.Parameters = append(space.Parameters, p)
	}
	return space, nil
}

// toFloat 将参数边界值安全转换为 float64。
func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case int32:
		return float64(n)
	case float64:
		return n
	case float32:
		return float64(n)
	default:
		return 0
	}
}
