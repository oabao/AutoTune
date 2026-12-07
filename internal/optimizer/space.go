package optimizer

import (
	"rsi-platform/internal/adapter"
)

// Parameter 是搜索空间中的参数（D07 §3.1 统一参数模型）。
type Parameter struct {
	Name string `json:"name"`
	Type string `json:"type"` // integer / float / boolean / enum
	Min  float64 `json:"min,omitempty"`
	Max  float64 `json:"max,omitempty"`

	// DomainKnown 表示 Min/Max 是**真实的取值域**，而不是「没有取值域」被压成的零值。
	//
	// # 为什么必须有一个独立状态位（N45-g 的根因）
	//
	// 参数来源有两种截然不同的形态：
	//
	//	程序内声明的参数（js/rust/python…）：适配器同时给出 Minimum 与 Maximum
	//	配置中心式的目标（StarRocks FE/BE、Pulsar）：只给出「参数名 → 当前值」，
	//	  数据源本身**没有边界**（FE 的 show config 只有 Key/Value/IsMutable，
	//	  BE 的 /varz 只有 key=value，Pulsar 的 /configuration/values 只有 key→value）
	//
	// 旧实现用 `toFloat(s.Minimum)` 把「没有下界」压成 0，于是两种形态在 Parameter 里
	// 长得一模一样（Min=0, Max=0），下游只能猜。猜错的后果不是「参数没生效」那种保守
	// 失败，而是**把 0 当成一个有依据的取值写进目标**：规则采样算出的 span=0 ⇒ 返回 Min
	// ⇒ 一次搜索把发现到的全部数值参数（FE ~500 + BE ~700）一起写成 0，再经 apply
	// 路径真的下发。集群可能因为没有任何工作线程而不做压缩，报告却说「候选 A：VALID」。
	//
	// # 为什么不能用 Min==Max==0 猜
	//
	// 零宽取值域（Minimum=0, Maximum=0）是**合法声明**（例如「这个参数在当前版本里
	// 恒为 0」）。用值去猜「有没有」会同时犯两个方向的错：把「没有边界」认成「边界是 0」
	// （就是本缺陷），以及把「边界确实是 0~0」认成「没有边界」。这与本项目反复出现的
	// 「有没有 vs 值是什么」是同一条纪律（Healthy=false 兼两义、nil vs []、
	// snapshot[k]==""）——「有没有」只能由状态位表达。
	//
	// 本字段只对 integer / float 有意义：boolean 的两个取值与 enum 的候选值由类型自身
	// 给出，不依赖 Min/Max（见 Samplable）。
	//
	// 刻意不用 omitempty：false 必须显式出现在序列化结果里。省略掉就分不清
	// 「序列化方声明了取值域未知」与「这个字段来自不认识它的旧版本」。
	DomainKnown bool        `json:"domain_known"`
	Step        float64     `json:"step,omitempty"`
	Enum        []string    `json:"enum,omitempty"`
	Default     interface{} `json:"default,omitempty"`

	// 以下四个字段是 Adapter 在 ParameterSchema 里声明的**语义信息**，原样透传。
	//
	// # 为什么必须透传，而不是「搜索算法用不到就丢掉」
	//
	// 候选配置不是算法生成的，是**模型判断出来的**（RSI 的本质：调哪些参数、调成什么、
	// 梯度多大，由模型在归因阶段自己决定，平台不写死收敛策略）。而模型要判断，就必须
	// 知道每个参数是什么：
	//
	//	dc_interval(integer:0~10000000)                              ← 只有类型边界
	//	gc_interval(integer:0~10000000, 默认0, risk=medium, static)   ← 能判断「它是什么」
	//	  — 强制 GC 间隔（分配次数；0 表示交给 V8 自适应）
	//
	// 前者模型完全无法判断该不该动它；实测中模型因此倾向于「每个参数都填一个值」，
	// 把预算摊在 16 个参数上，其中大部分与目标无关。
	//
	// 这四个字段**不参与任何搜索计算**（grid/random 兜底路径不看它们），
	// 它们只影响「候选是怎么被想出来的」，因此放在这里不会改变任何既有算法行为。
	Description string `json:"description,omitempty"`
	Scope       string `json:"scope,omitempty"`
	Mutability  string `json:"mutability,omitempty"`
	Risk        string `json:"risk,omitempty"`
}

// SearchSpace 是统一搜索空间（D07 §3）。
type SearchSpace struct {
	Parameters []Parameter `json:"parameters"`
}

// IsNumeric 报告参数类型是否是数值型（integer / float）。
//
// 只有数值型参数需要「取值域」才能被采样与钳制：boolean 只有两个取值，
// enum 的候选值由 Enum 列表给出，两者都不依赖 Min/Max。
func (p Parameter) IsNumeric() bool {
	return p.Type == "integer" || p.Type == "float"
}

// Samplable 报告规则采样（grid / random）能否为该参数产出一个**有依据的值**。
//
// 数值型参数必须在 Space 里声明了真实取值域（DomainKnown）才算可采样：取值域未知时
// 规则采样没有任何依据决定取什么值，任何值都是编的 —— 而编出来的 0 会被真的写进目标。
//
// 非数值型参数恒可采样：它的取值集合由类型自身给出，不需要取值域。
func (p Parameter) Samplable() bool {
	if !p.IsNumeric() {
		return true
	}
	return p.DomainKnown
}

// SamplableParameters 返回规则采样能为其产出有依据的值的参数子集。
//
// # 为什么需要它（调用方真正的判断依据）
//
// 规则采样器会静默跳过不可采样的参数（它无权决定那些参数该取什么值）。上层因此需要
// 一个**可判定的前置条件**来回答「这条路径在这批参数上到底能不能产出候选」：
// 返回空子集就表示一个候选也产不出来，此时必须如实失败/降级，而不是产出一份
// 「生成 0 个候选」的成功形状报告。
func SamplableParameters(space *SearchSpace) []Parameter {
	if space == nil {
		return nil
	}
	out := make([]Parameter, 0, len(space.Parameters))
	for _, p := range space.Parameters {
		if p.Samplable() {
			out = append(out, p)
		}
	}
	return out
}

// DomainlessParameters 返回「数值型但没有声明取值域」的参数。
//
// 供失败文案点名用：只有说清「哪些参数没有取值域」，用户才知道这是目标的数据源限制
// （配置中心只有 key→value），而不是自己少配了什么。
func DomainlessParameters(space *SearchSpace) []Parameter {
	if space == nil {
		return nil
	}
	out := make([]Parameter, 0, len(space.Parameters))
	for _, p := range space.Parameters {
		if p.IsNumeric() && !p.DomainKnown {
			out = append(out, p)
		}
	}
	return out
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
		lo, hi, known := paramBounds(s)
		p := Parameter{
			Name:        s.Name,
			Type:        s.Type,
			Enum:        s.Enum,
			Default:     s.Default,
			Min:         lo,
			Max:         hi,
			DomainKnown: known,
			// 语义信息透传（见 Parameter 的字段注释）：模型据此判断「值不值得调」。
			Description: s.Description,
			Scope:       s.Scope,
			Mutability:  s.Mutability,
			Risk:        s.Risk,
		}
		space.Parameters = append(space.Parameters, p)
	}
	return space, nil
}

// paramBounds 解出参数的取值域，并**同时**回答「这个取值域是否真的存在」。
//
// 返回值 known 与 lo/hi 是两件事：「有没有取值域」和「取值域是什么」。旧实现只返回
// 一个 float64，缺一个边界就等于返回 0 —— 于是「没有下界」与「下界是 0」在本包里
// 不可区分，规则采样据此把 0 当成合法取值写进目标（N45-g）。
//
// 判定规则（刻意保守）：
//   - 非数值类型（boolean / enum）→ 取值域由类型自身给出，known=true（不看 Min/Max）；
//   - 数值类型只有 Minimum 与 Maximum **同时**给全、且都能解析成数字时才是 known。
//     只给一侧时不猜另一侧：缺上界时任何「取多大」都是编的，而缺下界的「从 0 开始」
//     恰恰是本缺陷的形态。
func paramBounds(s adapter.ParameterSchema) (lo, hi float64, known bool) {
	if s.Type != "integer" && s.Type != "float" {
		return 0, 0, true
	}
	if s.Minimum == nil || s.Maximum == nil {
		return 0, 0, false
	}
	lo, okLo := toFloat(s.Minimum)
	hi, okHi := toFloat(s.Maximum)
	if !okLo || !okHi {
		return 0, 0, false
	}
	return lo, hi, true
}

// toFloat 将参数边界值安全转换为 float64，并报告它到底是不是一个数字。
//
// ★ 第二个返回值是**必需**的：旧签名（只返回 float64）用 0 表示「转换失败」，
// 而 0 本身是合法的边界值 —— 这正是 N45-g 的根因（`toFloat(nil)==0` 让「没有下界」
// 变成「下界是 0」）。需要「有没有」的地方不能靠值来猜。
func toFloat(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case float64:
		return n, true
	case float32:
		return float64(n), true
	default:
		return 0, false
	}
}
