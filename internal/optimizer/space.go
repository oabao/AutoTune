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

// BuildSpace 将 Adapter 的参数 Schema 转换为统一搜索空间（D07 §3.3 来源一：Adapter）。
func BuildSpace(schemas []adapter.ParameterSchema) (*SearchSpace, error) {
	space := &SearchSpace{Parameters: make([]Parameter, 0, len(schemas))}
	for _, s := range schemas {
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
