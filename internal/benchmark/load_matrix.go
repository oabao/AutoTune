package benchmark

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
)

// 负载矩阵的默认容量与校验容差。
const (
	// defaultMaxCases 是未显式声明 max_cases 时的兜底上限，防止取值组合爆炸。
	defaultMaxCases = 64
	// weightTolerance 是权重之和的校验容差（浮点累加误差）。
	weightTolerance = 0.01
)

// LoadCase 是一个具体负载配置：纯键值，平台不理解语义。
//
// Params 的 key 对应 adapter.LoadDimension.Name，value 是该维度的一个取值字符串；
// 取值怎么翻译成实际压测参数，由提供 CaseRunner 的 Adapter 负责。
type LoadCase struct {
	// Name 是用例名（展示与日志用；为空时由 GenerateCases 自动生成）。
	Name string `json:"name"`
	// Params 是维度取值（key = 维度名）。
	Params map[string]string `json:"params"`
	// Weight 是该用例在综合评分中的权重（0-1，全部用例权重之和应为 1）。
	Weight float64 `json:"weight"`
}

// MatrixStrategy 是用例生成策略。
type MatrixStrategy string

const (
	// StrategyCartesian 按维度取值做笛卡尔积（全组合穷举）。
	StrategyCartesian MatrixStrategy = "cartesian"
	// StrategySampling 从全组合中均匀采样（需要 MaxCases 限制采样规模）。
	StrategySampling MatrixStrategy = "sampling"
	// StrategyExplicit 由用户显式列出用例（默认）。
	StrategyExplicit MatrixStrategy = "explicit"
)

// normalized 返回归一化后的策略（空值视为 explicit）。
func (s MatrixStrategy) normalized() MatrixStrategy {
	if strings.TrimSpace(string(s)) == "" {
		return StrategyExplicit
	}
	return MatrixStrategy(strings.ToLower(strings.TrimSpace(string(s))))
}

// EvalMethod 是多用例结果的聚合方式。
type EvalMethod string

const (
	// EvalWeightedMean 按用例权重求加权平均。
	EvalWeightedMean EvalMethod = "weighted_mean"
	// EvalWorstCase 取最差用例（保守评估）。
	EvalWorstCase EvalMethod = "worst_case"
)

// normalized 返回归一化后的聚合方式（空值视为 weighted_mean）。
func (e EvalMethod) normalized() EvalMethod {
	if strings.TrimSpace(string(e)) == "" {
		return EvalWeightedMean
	}
	return EvalMethod(strings.ToLower(strings.TrimSpace(string(e))))
}

// LoadMatrix 是负载用例集合。
//
// 设计要点：平台只做「用例生成 + 执行编排 + 结果聚合」，不含任何业务语义。
type LoadMatrix struct {
	// Cases 是用例清单。
	Cases []LoadCase `json:"cases"`
	// Strategy 是用例生成策略；用户显式给出 Cases 时该字段被忽略。
	Strategy MatrixStrategy `json:"strategy,omitempty"`
	// MaxCases 是自动生成时的用例上限（防止取值组合爆炸）。
	MaxCases int `json:"max_cases,omitempty"`
	// Evaluation 是多用例结果的聚合方式。
	Evaluation EvalMethod `json:"evaluation"`
}

// GenerateCases 按 Strategy + 维度定义生成用例。
//
// 语义：
//   - explicit：原样返回 Cases（深拷贝；名称缺失时自动补，全部权重为 0 时均分）；
//   - cartesian：对 Full=true 的维度做笛卡尔积，超过上限报错；
//     未标记 Full 的维度只取 Default 作为固定参数（无 Default 则不出现）；
//     若没有任何维度标记 Full，则全部维度都参与穷举（否则组合只剩一个用例）；
//   - sampling：先做全组合，再从全组合中均匀采样 MaxCases 个（确定性，不引入随机源）。
//
// 生成的用例默认权重均分。
func GenerateCases(m LoadMatrix, dims []adapter.LoadDimension) ([]LoadCase, error) {
	if err := adapter.ValidateDimensions(dims); err != nil {
		return nil, err
	}
	switch m.Strategy.normalized() {
	case StrategyExplicit:
		return explicitCases(m)
	case StrategyCartesian:
		full, err := cartesianCases(dims)
		if err != nil {
			return nil, err
		}
		limit := caseLimit(m.MaxCases)
		if len(full) > limit {
			return nil, fmt.Errorf("cartesian 生成的用例数 %d 超过上限 max_cases=%d：请减少维度取值，或改用 sampling 策略", len(full), limit)
		}
		return full, nil
	case StrategySampling:
		if m.MaxCases <= 0 {
			return nil, fmt.Errorf("sampling 策略必须指定 max_cases（>0）")
		}
		full, err := cartesianCases(dims)
		if err != nil {
			return nil, err
		}
		enumerated, _ := adapter.SplitLoadDimensions(dims)
		return sampleCases(full, enumerated, m.MaxCases), nil
	default:
		return nil, fmt.Errorf("未知用例生成策略: %s（支持 explicit / cartesian / sampling）", m.Strategy)
	}
}

// Validate 校验矩阵定义是否可用：
// Cases 非空、每个用例权重非负、权重之和为 1（容差 0.01）、Params 的 key 都在 dims 里。
func (m LoadMatrix) Validate(dims []adapter.LoadDimension) error {
	if len(m.Cases) == 0 {
		return fmt.Errorf("负载矩阵 cases 不能为空")
	}
	if m.MaxCases < 0 {
		return fmt.Errorf("负载矩阵 max_cases 不能为负: %d", m.MaxCases)
	}
	if err := adapter.ValidateDimensions(dims); err != nil {
		return err
	}
	known := make(map[string]bool, len(dims))
	for i := range dims {
		known[strings.TrimSpace(dims[i].Name)] = true
	}

	weightSum := 0.0
	for i := range m.Cases {
		c := m.Cases[i]
		label := displayCaseName(c, i)
		if c.Weight < 0 {
			return fmt.Errorf("用例 %q 的权重不能为负: %v", label, c.Weight)
		}
		if c.Weight > 1 {
			return fmt.Errorf("用例 %q 的权重不能大于 1: %v", label, c.Weight)
		}
		weightSum += c.Weight
		for key := range c.Params {
			if !known[strings.TrimSpace(key)] {
				return fmt.Errorf("用例 %q 的参数 %q 未在负载维度中声明", label, key)
			}
		}
	}
	if math.Abs(weightSum-1.0) > weightTolerance {
		return fmt.Errorf("用例权重之和必须为 1（当前 %.4f，容差 %.2f）", weightSum, weightTolerance)
	}

	switch m.Evaluation.normalized() {
	case EvalWeightedMean, EvalWorstCase:
		return nil
	default:
		return fmt.Errorf("未知聚合方式: %s（支持 weighted_mean / worst_case）", m.Evaluation)
	}
}

// caseLimit 返回本次生成允许的用例上限（未声明时使用默认上限）。
func caseLimit(maxCases int) int {
	if maxCases > 0 {
		return maxCases
	}
	return defaultMaxCases
}

// explicitCases 处理显式用例：深拷贝、补名称、零权重均分。
func explicitCases(m LoadMatrix) ([]LoadCase, error) {
	if len(m.Cases) == 0 {
		return nil, fmt.Errorf("explicit 策略必须显式给出 cases（当前为空）")
	}
	out := make([]LoadCase, 0, len(m.Cases))
	for i := range m.Cases {
		c := copyCase(m.Cases[i])
		if c.Weight < 0 {
			return nil, fmt.Errorf("用例 %d 的权重不能为负: %v", i+1, c.Weight)
		}
		if strings.TrimSpace(c.Name) == "" {
			c.Name = caseNameFromParams(c.Params, i)
		}
		out = append(out, c)
	}
	return equalizeWeights(out), nil
}

// cartesianCases 对参与穷举的维度做笛卡尔积，其余维度固定取默认值。
func cartesianCases(dims []adapter.LoadDimension) ([]LoadCase, error) {
	enumerated, fixed := adapter.SplitLoadDimensions(dims)
	if len(enumerated) == 0 {
		return nil, fmt.Errorf("没有可用于穷举的负载维度：请检查 Adapter Manifest 的 load_dimensions 声明")
	}

	candidates := make([][]string, 0, len(enumerated))
	for i := range enumerated {
		values := enumerated[i].EffectiveValues()
		if len(values) == 0 {
			return nil, fmt.Errorf("负载维度 %q 没有有效取值", enumerated[i].Name)
		}
		candidates = append(candidates, values)
	}

	baseParams := make(map[string]string, len(fixed))
	for i := range fixed {
		if def := fixed[i].EffectiveDefault(); def != "" {
			baseParams[strings.TrimSpace(fixed[i].Name)] = def
		}
	}

	out := make([]LoadCase, 0, defaultMaxCases)
	positions := make([]int, len(candidates))
	for {
		params := make(map[string]string, len(baseParams)+len(candidates))
		for key, val := range baseParams {
			params[key] = val
		}
		for i := range candidates {
			params[strings.TrimSpace(enumerated[i].Name)] = candidates[i][positions[i]]
		}
		out = append(out, LoadCase{Name: caseNameFromParams(params, len(out)), Params: params})
		if !advancePositions(positions, candidates) {
			break
		}
	}
	return equalizeWeights(out), nil
}

// advancePositions 把进位游标推进一格；耗尽全部组合时返回 false。
func advancePositions(positions []int, candidates [][]string) bool {
	for i := len(positions) - 1; i >= 0; i-- {
		positions[i]++
		if positions[i] < len(candidates[i]) {
			return true
		}
		positions[i] = 0
	}
	return false
}

// sampleCases 从全组合中做分层确定性采样，至多取 max 个用例。
//
// 算法分三阶段（全程不使用随机源，同一输入必得同一输出）：
//  1. 覆盖优先：依次遍历每个参与穷举的维度及其取值，挑一个尚未选中的用例，
//     优先挑「能同时覆盖最多未覆盖取值」的那个（贪心集合覆盖，同分取序号最小）；
//  2. 均衡补齐：剩余名额每轮挑「加入后各维度取值分布最均衡」的用例
//     （最小化同值出现次数，同分取序号最小），避免某一取值反复重复。
//
// 为什么不能只用等距取点：全组合是按维度声明顺序展开的（最后一维变化最快），
// 等距取点会系统性漏掉靠前维度的后半段取值 —— 例如 2×3×2 取 6 个时，
// 第一维后半段、倒数第二维的后几个取值会被完全采样不到。
func sampleCases(full []LoadCase, enumerated []adapter.LoadDimension, max int) []LoadCase {
	if max <= 0 || len(full) <= max {
		return cloneCases(full)
	}

	dimNames := make([]string, 0, len(enumerated))
	covered := make(map[string]map[string]bool, len(enumerated))
	for i := range enumerated {
		name := strings.TrimSpace(enumerated[i].Name)
		dimNames = append(dimNames, name)
		cells := make(map[string]bool, len(enumerated[i].Values))
		for _, v := range enumerated[i].EffectiveValues() {
			cells[v] = false
		}
		covered[name] = cells
	}

	selected := make([]bool, len(full))
	picked := make([]int, 0, max)

	// counts 记录每个维度每个取值在已选用例中出现的次数（用于均衡分布）。
	counts := make(map[string]map[string]int, len(enumerated))
	for _, name := range dimNames {
		counts[name] = make(map[string]int, 4)
	}

	// gainOf 返回该用例还能新覆盖多少个（维度,取值）单元。
	gainOf := func(c LoadCase) int {
		gain := 0
		for _, name := range dimNames {
			v, ok := c.Params[name]
			if !ok {
				continue
			}
			if done, exists := covered[name][v]; exists && !done {
				gain++
			}
		}
		return gain
	}
	// spreadOf 返回该用例在已选用例中的最大同值次数：越小说明加进来后分布越均衡。
	spreadOf := func(c LoadCase) int {
		maxCount := 0
		for _, name := range dimNames {
			v, ok := c.Params[name]
			if !ok {
				continue
			}
			if n := counts[name][v]; n > maxCount {
				maxCount = n
			}
		}
		return maxCount
	}
	// record 把用例计入已选集合：更新覆盖状态与取值计数。
	record := func(c LoadCase) {
		for _, name := range dimNames {
			v, ok := c.Params[name]
			if !ok {
				continue
			}
			if _, exists := covered[name][v]; exists {
				covered[name][v] = true
			}
			counts[name][v]++
		}
	}

	// 阶段一：分层覆盖，保证每个维度的每个取值至少出现一次（名额够时）。
coverAll:
	for i := range enumerated {
		name := dimNames[i]
		for _, val := range enumerated[i].EffectiveValues() {
			if covered[name][val] {
				continue
			}
			best, bestGain := -1, -1
			for idx := range full {
				if selected[idx] || full[idx].Params[name] != val {
					continue
				}
				if gain := gainOf(full[idx]); gain > bestGain {
					best, bestGain = idx, gain
				}
			}
			if best < 0 {
				continue
			}
			selected[best] = true
			picked = append(picked, best)
			record(full[best])
			if len(picked) >= max {
				break coverAll
			}
		}
	}

	// 阶段二：名额补齐 —— 每轮挑「加入后分布最均衡」的用例（最小化同值最大次数），
	// 同分取序号最小者。相比「等距取点补齐」，它能避免某一取值被反复重复、
	// 另一取值只出现一次的边缘偏斜；同时仍然完全确定，无随机源。
	for len(picked) < max {
		best, bestSpread := -1, 0
		for idx := range full {
			if selected[idx] {
				continue
			}
			if spread := spreadOf(full[idx]); best < 0 || spread < bestSpread {
				best, bestSpread = idx, spread
			}
		}
		if best < 0 {
			break
		}
		selected[best] = true
		picked = append(picked, best)
		record(full[best])
	}

	// 输出按全组合顺序排列，保证结果可读且可复现。
	sort.Ints(picked)
	out := make([]LoadCase, 0, len(picked))
	for _, idx := range picked {
		c := copyCase(full[idx])
		// 采样后集合变小，原权重（按全组合均分）不再成立，交给 equalizeWeights 重新均分。
		c.Weight = 0
		out = append(out, c)
	}
	return equalizeWeights(out)
}

// equalizeWeights 在「全部权重为 0」时把权重均分，其余情况保持原权重。
func equalizeWeights(cases []LoadCase) []LoadCase {
	if len(cases) == 0 {
		return cases
	}
	hasPositive := false
	for i := range cases {
		if cases[i].Weight > 0 {
			hasPositive = true
			break
		}
	}
	if hasPositive {
		return cases
	}
	share := 1.0 / float64(len(cases))
	for i := range cases {
		cases[i].Weight = share
	}
	return cases
}

// caseNameFromParams 依据参数生成可读用例名（key 字典序拼接，保证确定性）。
func caseNameFromParams(params map[string]string, seq int) string {
	if len(params) == 0 {
		return fmt.Sprintf("case-%d", seq+1)
	}
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, key := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(key)
		b.WriteString("=")
		b.WriteString(params[key])
	}
	if name := b.String(); name != "" {
		return name
	}
	return fmt.Sprintf("case-%d", seq+1)
}

// displayCaseName 返回用于错误提示的用例名（名称为空时回退到序号）。
func displayCaseName(c LoadCase, seq int) string {
	if name := strings.TrimSpace(c.Name); name != "" {
		return name
	}
	return fmt.Sprintf("case-%d", seq+1)
}

// copyCase 深拷贝单个用例（含 Params 映射）。
func copyCase(c LoadCase) LoadCase {
	out := LoadCase{Name: c.Name, Weight: c.Weight}
	if c.Params == nil {
		out.Params = map[string]string{}
		return out
	}
	out.Params = make(map[string]string, len(c.Params))
	for key, val := range c.Params {
		out.Params[key] = val
	}
	return out
}

// cloneCases 深拷贝用例切片。
func cloneCases(cases []LoadCase) []LoadCase {
	out := make([]LoadCase, 0, len(cases))
	for i := range cases {
		out = append(out, copyCase(cases[i]))
	}
	return out
}
