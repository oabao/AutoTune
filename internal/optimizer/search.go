package optimizer

import (
	"math"
	"math/rand"
)

// Searcher 是搜索算法统一接口（D07 §6.2 Search Controller）。
type Searcher interface {
	// Propose 在给定搜索空间上生成 n 个候选配置。
	Propose(space *SearchSpace, n int) []map[string]interface{}
}

// RandomSearch 是随机搜索（D07 §5.1，第一批实现）。
type RandomSearch struct {
	rng *rand.Rand
}

// NewRandomSearch 创建带固定种子的随机搜索器（可复现）。
func NewRandomSearch(seed int64) *RandomSearch {
	return &RandomSearch{rng: rand.New(rand.NewSource(seed))}
}

// Propose 随机生成 n 个候选配置。
func (r *RandomSearch) Propose(space *SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, n)
	for i := 0; i < n; i++ {
		cfg := make(map[string]interface{}, len(space.Parameters))
		for _, p := range space.Parameters {
			cfg[p.Name] = r.sample(p)
		}
		out = append(out, cfg)
	}
	return out
}

func (r *RandomSearch) sample(p Parameter) interface{} {
	switch p.Type {
	case "integer":
		span := int64(p.Max - p.Min)
		if span <= 0 {
			return int(p.Min)
		}
		return int(p.Min) + int(r.rng.Int63n(span+1))
	case "float":
		return p.Min + r.rng.Float64()*(p.Max-p.Min)
	case "boolean":
		return r.rng.Intn(2) == 1
	case "enum":
		if len(p.Enum) == 0 {
			return p.Default
		}
		return p.Enum[r.rng.Intn(len(p.Enum))]
	default:
		return p.Default
	}
}

// GridSearch 是网格搜索（D07 §5.2 / §4.2 单参数扫描，第一批实现）。
//
// MVP 采用对角网格采样：第 i 个候选的每个参数取第 i 个均匀网格点，
// 既覆盖参数范围端点，又避免高维笛卡尔积爆炸。
type GridSearch struct{}

// Propose 生成 n 个网格候选配置。
func (g *GridSearch) Propose(space *SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, n)
	for i := 0; i < n; i++ {
		cfg := make(map[string]interface{}, len(space.Parameters))
		for _, p := range space.Parameters {
			cfg[p.Name] = g.gridValue(p, i, n)
		}
		out = append(out, cfg)
	}
	return out
}

func (g *GridSearch) gridValue(p Parameter, i, n int) interface{} {
	if n <= 1 {
		return p.Default
	}
	t := float64(i) / float64(n-1) // 0..1
	switch p.Type {
	case "integer":
		v := p.Min + t*(p.Max-p.Min)
		return int(math.Round(v))
	case "float":
		return p.Min + t*(p.Max-p.Min)
	case "boolean":
		return i%2 == 0
	case "enum":
		if len(p.Enum) == 0 {
			return p.Default
		}
		idx := i * len(p.Enum) / n
		if idx >= len(p.Enum) {
			idx = len(p.Enum) - 1
		}
		return p.Enum[idx]
	default:
		return p.Default
	}
}
