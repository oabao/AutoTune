package optimizer

import (
	"fmt"
	"strings"
)

// 搜索策略标识（API 字段 search_strategy 与前端选项的合法取值）。
//
// 这三个值同时是「用户意图」的表达，必须能区分 **显式选择** 与 **没有偏好**：
// 前端默认值曾是 grid，于是「用户什么都没选」和「用户就要 grid」在协议层无法区分，
// 两种意图被当成同一件事处理。auto 的存在就是为了把这两者分开。
const (
	// SearchStrategyGrid 对角网格采样（GridSearch）。
	SearchStrategyGrid = "grid"
	// SearchStrategyRandom 独立均匀随机采样（RandomSearch）。
	SearchStrategyRandom = "random"
	// SearchStrategyAuto 由 Meta-Optimizer 的 ACTIVE search_algorithm 策略决定；无 ACTIVE 策略时回落 grid。
	SearchStrategyAuto = "auto"
)

// NormalizeSearchStrategy 归一化 API/前端传入的搜索策略。
//
//   - 空字符串、auto（含大小写/空白差异）→ auto，表示「用户没有偏好，交给策略进化决定」；
//   - grid / random → 同名常量，表示**用户显式指定**；
//   - 其它值 → 返回错误。
//
// 为什么未知值必须报错而不是回落 grid：本函数服务的正是「用户选了但不生效」这个缺陷 ——
// 前端发来的值被静默当成 grid，用户在界面上看到自己的选择、实际跑的却是另一种算法。
// 用一个静默回落去修另一个静默回落，等于把同一个病换个地方再犯一次。
func NormalizeSearchStrategy(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", SearchStrategyAuto:
		return SearchStrategyAuto, nil
	case SearchStrategyGrid:
		return SearchStrategyGrid, nil
	case SearchStrategyRandom:
		return SearchStrategyRandom, nil
	default:
		return "", fmt.Errorf("未知搜索策略 %q：仅支持 grid（对角网格采样）/ random（独立随机采样）/ auto（跟随策略进化）", raw)
	}
}

// ResolveSearchStrategy 按「用户显式指定 > 注册表 ACTIVE 策略 > 默认 grid」解析实际使用的算法。
//
// 优先级理由（为什么用户选择排在策略进化之前）：
//  1. 用户在界面上点的那一下是**针对这一个任务**的显式指令；ACTIVE 策略是**全局学出来的默认值**。
//     一次性的显式指令压过全局默认，才符合「谁更具体谁优先」的一般原则；反过来会让界面控件变成装饰。
//  2. Meta-Optimizer 并没有被削弱：默认值就是 auto（见 NormalizeSearchStrategy 的空值语义），
//     用户不做选择时算法完全由 ACTIVE 策略决定；只有用户明确选了 grid/random 才会覆盖，
//     且覆盖这件事会在任务事件流里写一条「用户选择 X 覆盖 ACTIVE 策略的 Y」——
//     策略进化是否被违背是可见的，而不是悄悄发生。
//  3. 参数非法时的次序也是确定的：requested 无法识别 → 视为 auto；active 无法识别 → 视为无策略。
//
// 注意：本函数只决定「算法标识」，不判断算法在当前路径上是否真的被用到 ——
// LLM 多 Agent 路径下候选由模型生成，规则采样只在模型生成失败时兜底（详见 agent.ruleFallback）。
func ResolveSearchStrategy(requested, active string) string {
	if s, err := NormalizeSearchStrategy(requested); err == nil && s != SearchStrategyAuto {
		return s
	}
	if s, err := NormalizeSearchStrategy(active); err == nil && s != SearchStrategyAuto {
		return s
	}
	return SearchStrategyGrid
}

// NewSearcher 按算法标识构造 Searcher 实现。
//
// seed 只对随机搜索有意义（固定种子可复现，见 NewRandomSearch）；网格采样是确定性的，忽略 seed。
// 无法识别/auto 一律回落 GridSearch —— 到达本函数的值应已经过 ResolveSearchStrategy 归一化，
// 这里的回落只是保证「构造不出 nil」，不是给用户看的语义。
func NewSearcher(alg string, seed int64) Searcher {
	if s, err := NormalizeSearchStrategy(alg); err == nil && s == SearchStrategyRandom {
		return NewRandomSearch(seed)
	}
	return &GridSearch{}
}

// DescribeSearchStrategySource 用人话说清「这次用的算法是谁定的」。
//
// 搜索策略是唯一一个「有两个来源、还可能互相覆盖」的运行参数：用户的选择与策略进化
// （Meta-Optimizer ACTIVE 策略）。只报算法名不够 —— 用户看到 random 无法判断是自己的选择
// 生效了、还是策略进化给的，而两者的排查方向完全不同。覆盖发生时必须点名被覆盖的值，
// 否则「策略进化被用户选择盖掉」这件事会悄悄发生。
//
// 文案实现集中在这里，agent 的规则兜底事件与 controlplane 的规则化路径事件共用，
// 避免两处措辞漂移成两种说法。
func DescribeSearchStrategySource(requested, active string) string {
	user, err := NormalizeSearchStrategy(requested)
	act, _ := NormalizeSearchStrategy(active)
	switch {
	case err == nil && user != SearchStrategyAuto:
		if act != SearchStrategyAuto && act != user {
			return fmt.Sprintf("用户选择 %s，覆盖 ACTIVE 策略的 %s", user, act)
		}
		return fmt.Sprintf("用户选择 %s", user)
	case act != SearchStrategyAuto:
		return fmt.Sprintf("未指定，跟随 ACTIVE search_algorithm 策略 %s", act)
	default:
		return "未指定且无 ACTIVE 策略，使用默认 grid"
	}
}
