package optimizer

import "fmt"

// GenerationLimits 是「模型每轮必须产出多少」的下限/上限配置（创建任务时的运行参数）。
//
// # 为什么需要它（真实缺陷）
//
// 候选数与假设数的**要求**此前是写死在提示词里的字符串（"请提出 2~4 条假设"、
// "请提出 %d 个候选"），而事后校验只有「不能为空」一条。于是模型返回 1 条也算合格：
//
//   - 假设：1 条假设就够了，本轮候选生成只拿到这一条上下文；
//   - 候选：一轮只要 1 个候选，实验预算跑不满，用户配的「预算 40」变成「实际测 8 个」，
//     而界面上没有任何东西说明这一点。
//
// 两者都是「模型偷懒」——单次调用成本最低的合法输出。数量下限的作用就是把「合法」收紧到
// 「符合用户预期」，上限的作用是反过来防止模型一次吐几十个候选把单轮耗时和实验预算打爆。
//
// # 命名理由
//
//   - candidates_per_round_*：`max_experiments` 是**总预算**，`rounds` 是**轮数**，
//     两者相处得到「每轮该测几个」这个隐含值。名字里必须带 per_round，否则和总预算混淆
//     （曾经就出现过 rounds 与压测采样轮数同名不同义的坑，见 Runner.SetRounds 的注释）。
//   - hypotheses_*：假设只在任务开始时生成一次（不进轮次循环），所以不带 per_round。
//   - min/max 放在后缀而不是 min_candidates_per_round：前端字段分组与按字母序排列时
//     同一组的键会相邻，用户一眼能看出这是一对。
//
// # 零值语义
//
// 四个字段全部为 0 表示「没配置」→ 用 Default* 常量。这样：
//   - 老任务行（迁移后新增列为 0）读回来仍是默认行为，不会因为缺列变成「下限 0」；
//   - 前端不传 generation_limits 时行为与本次改动前完全一致（除了默认下限生效）。
type GenerationLimits struct {
	// CandidatesPerRoundMin 是**每轮至少**要拿到几个候选。模型给得更少时按「模型偷懒」
	// 处理（规则采样补足 + 事件说明，见 agent.Runner.propose）。
	CandidatesPerRoundMin int `json:"candidates_per_round_min"`
	// CandidatesPerRoundMax 是**每轮至多**要几个候选：既用于把「预算 ÷ 轮数」算出的每轮
	// 目标数夹住，也用于截断模型超量返回的候选（避免单轮把实验预算一次跑穿）。
	CandidatesPerRoundMax int `json:"candidates_per_round_max"`
	// HypothesesMin 是假设数量的下限。低于它按「模型偷懒」处理：重试一次，仍不足则
	// 明确告知用户（平台不代模型编造假设，见 agent.Runner.hypothesize）。
	HypothesesMin int `json:"hypotheses_min"`
	// HypothesesMax 是假设数量的上限（超出的截断，避免提示词与上下文被灌爆）。
	HypothesesMax int `json:"hypotheses_max"`
}

const (
	// DefaultCandidatesPerRoundMin 默认每轮最少 2 个候选。
	//
	// 为什么不是 1：1 等于「没有下限」，模型返回 1 个仍然合法，偷懒照旧。
	// 为什么是 2：单轮只有 1 个候选时，本轮内部没有任何比较（既看不出该参数方向，
	// 也无法判断指标波动是否来自噪声），2 个是「能形成一次对照」的最小值。
	DefaultCandidatesPerRoundMin = 2
	// DefaultCandidatesPerRoundMax 默认每轮最多 8 个候选。
	//
	// 一次实验是完整的 apply → benchmark → rollback，几十秒到几分钟；单轮几十个候选
	// 会让任务耗时按小时计，而同一轮的候选之间并不互相利用信息（那是跨轮的事）。
	DefaultCandidatesPerRoundMax = 8
	// DefaultHypothesesMin / DefaultHypothesesMax 与改动前写死在提示词里的 "2~4 条" 一致，
	// 保证默认行为不漂移（此前只有「不能为空」校验，下限实际上一直没有生效过）。
	DefaultHypothesesMin = 2
	DefaultHypothesesMax = 4

	// MaxCandidatesPerRoundCeiling / MaxHypothesesCeiling 是配置本身的硬上限。
	//
	// 超过这个量级的配置一定不是「调优」而是「打爆机器」：每轮 64 个候选 × 3 轮 = 192 次
	// 完整实验。拒绝而不是截断，因为截断会让用户以为配置生效了自己写的数。
	MaxCandidatesPerRoundCeiling = 64
	MaxHypothesesCeiling         = 16
)

// DefaultGenerationLimits 返回默认配置。
func DefaultGenerationLimits() GenerationLimits {
	return GenerationLimits{
		CandidatesPerRoundMin: DefaultCandidatesPerRoundMin,
		CandidatesPerRoundMax: DefaultCandidatesPerRoundMax,
		HypothesesMin:         DefaultHypothesesMin,
		HypothesesMax:         DefaultHypothesesMax,
	}
}

// NormalizeGenerationLimits 把「未配置」（<=0）的字段填成默认值，并校验上下限关系。
//
// 返回 error 的三种情况：
//  1. 任一字段为负数（前端/调用方传了脏值，不能猜意图）；
//  2. 下限 > 上限（自相矛盾的配置，无论怎么执行都必然违反其中一条）；
//  3. 超过硬上限（见 MaxCandidatesPerRoundCeiling 的理由）。
//
// 为什么不静默纠正（例如 min > max 时自动交换）：用户写反了就是写反了，
// 悄悄交换会让他以为「我配的 8~2 生效了」，而实际跑的是 2~8 —— 又一个「操作看起来
// 成功、语义已经变了」。归属 AGENTS.md 第 9 条（诚实报告）的同一条原则。
func NormalizeGenerationLimits(raw GenerationLimits) (GenerationLimits, error) {
	for _, f := range []struct {
		name string
		v    int
	}{
		{"candidates_per_round_min", raw.CandidatesPerRoundMin},
		{"candidates_per_round_max", raw.CandidatesPerRoundMax},
		{"hypotheses_min", raw.HypothesesMin},
		{"hypotheses_max", raw.HypothesesMax},
	} {
		if f.v < 0 {
			return raw, fmt.Errorf("%s 不能为负数（收到 %d）；不配置请留空或填 0，表示使用默认值", f.name, f.v)
		}
	}

	out := raw
	// 记下「上限本来没配」：只配下限（例如「至少 5 条假设」）时，上限必须跟着抬，
	// 否则会撞出一条「下限 5 大于上限 4」的错误 —— 而用户根本没写过 4，那是默认值。
	candMaxUnset := out.CandidatesPerRoundMax == 0
	hypMaxUnset := out.HypothesesMax == 0
	if out.CandidatesPerRoundMin == 0 {
		out.CandidatesPerRoundMin = DefaultCandidatesPerRoundMin
	}
	if out.CandidatesPerRoundMax == 0 {
		out.CandidatesPerRoundMax = DefaultCandidatesPerRoundMax
	}
	if out.HypothesesMin == 0 {
		out.HypothesesMin = DefaultHypothesesMin
	}
	if out.HypothesesMax == 0 {
		out.HypothesesMax = DefaultHypothesesMax
	}
	// 只写了下限时把上限抬到下限：用户没写上限 = 要求「至少 N 个/条」，
	// 归一成「N~N」是最贴近意图的读法。生效区间会随事件流一起报给用户（见 Describe），
	// 所以这不是隐式改动 —— 用户看得到这次按什么区间跑。
	if candMaxUnset && out.CandidatesPerRoundMax < out.CandidatesPerRoundMin {
		out.CandidatesPerRoundMax = out.CandidatesPerRoundMin
	}
	if hypMaxUnset && out.HypothesesMax < out.HypothesesMin {
		out.HypothesesMax = out.HypothesesMin
	}

	if out.CandidatesPerRoundMin > out.CandidatesPerRoundMax {
		return raw, fmt.Errorf("每轮候选数下限 %d 大于上限 %d：这两个值是区间，下限必须 ≤ 上限",
			out.CandidatesPerRoundMin, out.CandidatesPerRoundMax)
	}
	if out.HypothesesMin > out.HypothesesMax {
		return raw, fmt.Errorf("假设数下限 %d 大于上限 %d：这两个值是区间，下限必须 ≤ 上限",
			out.HypothesesMin, out.HypothesesMax)
	}
	if out.CandidatesPerRoundMax > MaxCandidatesPerRoundCeiling {
		return raw, fmt.Errorf("每轮候选数上限 %d 超过允许的最大值 %d（单轮实验次数直接决定任务耗时）",
			out.CandidatesPerRoundMax, MaxCandidatesPerRoundCeiling)
	}
	if out.HypothesesMax > MaxHypothesesCeiling {
		return raw, fmt.Errorf("假设数上限 %d 超过允许的最大值 %d", out.HypothesesMax, MaxHypothesesCeiling)
	}
	return out, nil
}

// Normalized 返回归一化后的副本；只用于「已经过 NormalizeGenerationLimits 的配置」
// 在读取侧的兜底（例如老任务行的零值）。校验失败时回落默认值 —— 这里不返回 error，
// 因为读取侧没有「拒绝」的语义可用，而默认值是这个函数的唯一定义。
func (g GenerationLimits) Normalized() GenerationLimits {
	out, err := NormalizeGenerationLimits(g)
	if err != nil {
		return DefaultGenerationLimits()
	}
	return out
}

// IsDefault 报告配置是否等于默认值（用于「用户没改配置就不要刷事件」）。
func (g GenerationLimits) IsDefault() bool {
	return g.Normalized() == DefaultGenerationLimits()
}

// CapCandidates 把「实验预算 ÷ 轮数」算出的每轮目标数按**上限**夹住（并保证 >= 1）。
//
// 为什么这里只夹上限、不把低于下限的目标数抬上来：每轮目标数 n 是「预算 ÷ 轮数」的
// 除法结果，把它抬到下限意味着**多轮预算被前移到第一轮**。举个真事：预算 2、轮数 3 时
// n = ceil(2/3) = 1，抬到下限 2 会变成「第一轮把 2 个预算全用掉，任务做完一轮就结束」——
// 用户设的 3 轮迭代直接消失，且从界面上看不出原因。下限的本义是「模型不许比我们要的
// 少」，不是「平台替用户加预算」，所以它只体现在 CandidateFloor（事后校验）里。
//
// 调用方必须传入已归一化的配置（Normalized / NormalizeGenerationLimits 的返回值）。
func (g GenerationLimits) CapCandidates(n int) int {
	if n > g.CandidatesPerRoundMax {
		n = g.CandidatesPerRoundMax
	}
	if n < 1 {
		n = 1
	}
	return n
}

// CandidateFloor 返回本轮「模型至少要给几个候选」。
//
// want 是本轮上游按预算算出的目标数（已经 min(remaining) 过）。为什么要被 want 夹：
// 剩余预算只剩 1 个时，要求模型给 2 个候选是没有意义的 —— 第 2 个不会被执行，
// 却会被算成「模型偷懒」（假告警），或者补足后顶着预算上限多跑一次实验。
func (g GenerationLimits) CandidateFloor(want int) int {
	if want < 1 {
		want = 1
	}
	if g.CandidatesPerRoundMin < want {
		return g.CandidatesPerRoundMin
	}
	return want
}

// DemandExceedsBudget 报告「配置的下限比本轮能测的数量还多」这种情形该不该提示。
//
// 只有当用户显式把下限配得比默认值高时才提示（要求 >= 3 个但本轮只剩 1 个预算，
// 用户确实需要知道）。默认下限 2 撞上「剩余预算 1 个」是预算耗尽的正常收尾，
// 每次都报只会把事件流刷成噪声。
func (g GenerationLimits) DemandExceedsBudget(want int) bool {
	return g.CandidatesPerRoundMin > DefaultCandidatesPerRoundMin && g.CandidatesPerRoundMin > want
}

// Describe 生成填入事件流的配置摘要（用户要能一眼核对这次生效的区间）。
func (g GenerationLimits) Describe() string {
	return fmt.Sprintf("每轮候选 %d~%d 个、假设 %d~%d 条",
		g.CandidatesPerRoundMin, g.CandidatesPerRoundMax, g.HypothesesMin, g.HypothesesMax)
}
