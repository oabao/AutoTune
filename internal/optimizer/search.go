package optimizer

import (
	"math"
	"math/rand"
)

// DomainRequirement 是「只能为有取值域的参数产值」的搜索器实现的可选能力。
//
// # 为什么是可选接口，而不是 Searcher 的必备方法
//
// 「需要取值域」是**规则采样算法自身的局限**（grid/random 除了 Min/Max 没有任何依据
// 决定取什么值），不是「候选生成」这件事的局限 —— 带上自己候选的 Searcher（测试夹具、
// 未来的模型驱动器）根本不需要取值域。要求每个 Searcher 实现都回答这个问题，等于把
// 规则采样的局限硬塞给所有实现，而它们大多答不上来。
//
// 用类型断言问「你是不是只能采样有界参数」，拿到的是实现方自己的声明；引擎据此决定
// 要不要在采基线之前先判「这个空间能产出候选吗」。
type DomainRequirement interface {
	// RequiresDomain 报告该搜索器是否只能为「声明了真实取值域」的参数产出值。
	RequiresDomain() bool
}

// requiresDomain 报告给定搜索器是否受「必须有取值域」的约束。
//
// 未实现 DomainRequirement 的搜索器按 false 处理（它自带候选，不依赖参数边界）；
// 这种搜索器若一个候选都产不出，由 Engine 的「configs 为空 ⇒ 不生成报告」兜底。
func requiresDomain(s Searcher) bool {
	if d, ok := s.(DomainRequirement); ok {
		return d.RequiresDomain()
	}
	return false
}

// Searcher 是搜索算法统一接口（D07 §6.2 Search Controller）。
type Searcher interface {
	// Propose 在给定搜索空间上生成候选配置。
	//
	// ★ 返回值可能**少于** n，也可能是空切片。规则采样只能为「可采样」的参数产出值
	// （见 Parameter.Samplable）：取值域未知的数值参数会被**跳过**，不写进候选配置。
	//
	// 为什么是「跳过」而不是「用一个兜底值填上」：兜底值只能是编的，而编出来的 0 会被
	// 真的写进被测目标（N45-g：一次搜索把全部无边界参数写成 0）。缺一个键的候选语义
	// 是明确的（「这个参数不动，保持当前值」），而写一个 0 的候选语义是「把目标改成 0」。
	//
	// 一个参数都产不出值时返回空切片，上层必须如实失败/降级，不许补 0。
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

// RequiresDomain 报告：随机采样只能为声明了真实取值域的参数产值（见 DomainRequirement）。
func (r *RandomSearch) RequiresDomain() bool { return true }

// Propose 随机生成 n 个候选配置（不可采样的参数不出现在候选里，见 Searcher.Propose）。
func (r *RandomSearch) Propose(space *SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, n)
	if space == nil {
		return out
	}
	for i := 0; i < n; i++ {
		cfg := make(map[string]interface{}, len(space.Parameters))
		for _, p := range space.Parameters {
			v, ok := r.sample(p)
			if !ok {
				continue
			}
			cfg[p.Name] = v
		}
		// 空配置 == 基线（什么都没改），它不是候选。跳过而不是把它当成候选，
		// 否则「全部参数取值域未知」会被包装成 n 个「与基线完全相同」的假实验。
		if len(cfg) == 0 {
			continue
		}
		out = append(out, cfg)
	}
	return out
}

// sample 为单个参数采样，ok=false 表示该参数不可采样（取值域未知）。
func (r *RandomSearch) sample(p Parameter) (interface{}, bool) {
	if !p.Samplable() {
		return nil, false
	}
	switch p.Type {
	case "integer":
		span := int64(p.Max - p.Min)
		if span <= 0 {
			return int(p.Min), true
		}
		return int(p.Min) + int(r.rng.Int63n(span+1)), true
	case "float":
		if p.Max <= p.Min {
			return p.Min, true
		}
		return p.Min + r.rng.Float64()*(p.Max-p.Min), true
	case "boolean":
		return r.rng.Intn(2) == 1, true
	case "enum":
		if len(p.Enum) == 0 {
			return p.Default, true
		}
		return p.Enum[r.rng.Intn(len(p.Enum))], true
	default:
		return p.Default, true
	}
}

// GridSearch 是网格搜索（D07 §5.2 / §4.2 单参数扫描，第一批实现）。
//
// MVP 采用对角网格采样：第 i 个候选的每个参数取第 i 个均匀网格点，
// 既覆盖参数范围端点，又避免高维笛卡尔积爆炸。
type GridSearch struct{}

// RequiresDomain 报告：网格采样只能为声明了真实取值域的参数产值（见 DomainRequirement）。
func (g *GridSearch) RequiresDomain() bool { return true }

// Propose 生成 n 个网格候选配置（不可采样的参数不出现在候选里，见 Searcher.Propose）。
func (g *GridSearch) Propose(space *SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, n)
	if space == nil {
		return out
	}
	for i := 0; i < n; i++ {
		cfg := make(map[string]interface{}, len(space.Parameters))
		for _, p := range space.Parameters {
			v, ok := g.gridValue(p, i, n)
			if !ok {
				continue
			}
			cfg[p.Name] = v
		}
		// 同 RandomSearch.Propose：空配置是基线，不是候选。
		if len(cfg) == 0 {
			continue
		}
		out = append(out, cfg)
	}
	return out
}

// gridValue 取第 i 个网格点，ok=false 表示该参数不可采样（取值域未知）。
//
// 不可采样的判定放在 n<=1 的兜底**之前**：兜底返回的是 Default（=当前值），
// 对取值域未知的参数它看起来「像是安全的」，但它会让「不动这个参数」与
// 「把它写成一个平台编的值」这两件事在候选里长得一样 —— 而本函数无权决定前者。
func (g *GridSearch) gridValue(p Parameter, i, n int) (interface{}, bool) {
	if !p.Samplable() {
		return nil, false
	}
	if n <= 1 {
		return p.Default, true
	}
	t := float64(i) / float64(n-1) // 0..1
	switch p.Type {
	case "integer":
		v := p.Min + t*(p.Max-p.Min)
		return int(math.Round(v)), true
	case "float":
		return p.Min + t*(p.Max-p.Min), true
	case "boolean":
		return i%2 == 0, true
	case "enum":
		if len(p.Enum) == 0 {
			return p.Default, true
		}
		idx := i * len(p.Enum) / n
		if idx >= len(p.Enum) {
			idx = len(p.Enum) - 1
		}
		return p.Enum[idx], true
	default:
		return p.Default, true
	}
}
