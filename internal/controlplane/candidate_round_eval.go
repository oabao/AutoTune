package controlplane

import (
	"fmt"
	"sort"

	"rsi-platform/internal/optimizer"
)

// 本文件实现 ③ 的「候选轮评价」：双收益、分类、Pareto 成员判定。
//
// 设计依据：docs/design/evolution-core-flow-design.md §9；codex 评审 ③-7
//
// 为什么是「包一层」而不是重写统计：
//
//	单候选的统计判定（BCa Bootstrap + Welch 交叉验证 + alpha spending + BH）
//	已经在 optimizer.Evaluate / EvaluateWithBaselineStats 里做完，
//	且有 DEC-013 的三条客户拍板语义。在 controlplane 重写一遍必然出现
//	两套阈值、两种口径，而报告上分不出哪条数据用的哪套。
//
// 本层真正要加的是**双收益**：
//
//	VersusCurrentAccepted  相对当前已接受版本
//	VersusOriginalBaseline 相对原始基线
//
// 只保存一个 Improvement 无法回答「相对当前版本有收益，但相对原始基线
// 已经退化」—— 而这正是连续演进里最常见也最容易被误判的情形：
// 每一步都小赚，累计下来比起点还差。
//
// 评价顺序固定（先便宜后昂贵、先确定后不确定）：
//
//	实验有效性 → 正确性 → 统计显著性 → 实际收益阈值
//	→ 当前最优收益 → 原始基线累计收益 → 分类 → Pareto 资格

// CandidateRoundInput 是单候选评价输入。
type CandidateRoundInput struct {
	CandidateID string
	// Candidate 是候选记录（可为零值，仅用于携带 hash）。
	Candidate CandidateRecord

	// Samples 是候选各指标原始样本。
	//
	// 必须是原始样本而非均值：BCa 与 Welch 都需要分布，
	// 只有均值时两种方法都退化成「无法判定」。
	Samples map[string][]float64 `json:"samples"`
	// CurrentAccepted 是当前已接受版本的同指标样本。
	CurrentAccepted map[string][]float64 `json:"current_accepted,omitempty"`
	// OriginalBaseline 是原始基线（不可变）的同指标样本。
	OriginalBaseline map[string][]float64 `json:"original_baseline,omitempty"`
	// Goal 提供 minimize 目标与实际效应量阈值。
	Goal optimizer.Goal

	// CorrectnessFailed 表示正确性检查失败。性能再好也不接受。
	CorrectnessFailed bool
	// ExperimentInvalid 表示实验本身无效（超时、回滚失败、环境无效等）。
	//
	// 对无效实验做统计判断会拿半截数据下结论 ——
	// 而这类数据往往是因为资源被抢、进程被 OOM 杀掉才不完整。
	ExperimentInvalid bool
	// InvalidReason 说明为什么无效。
	InvalidReason string
	// InvalidKind 是无效的结构化分类：INFRA / DEPENDENCY / （空=普通无效）。
	//
	// 必须结构化而不是靠解析 InvalidReason 文本：
	// 「worker 崩溃」「租约过期」「OOM」都属基础设施故障，
	// 要它们都恰好含某个关键词是不可能的。靠文本匹配时，
	// 一个措辞不同的故障就会被压成普通 INVALID ——
	// 而组级决策会把它算成「这个方向不行」。
	InvalidKind InvalidKind
}

// InvalidKind 是无效的结构化分类。
type InvalidKind string

const (
	// InvalidNone 表示普通无效（正确性失败、候选本身有问题）。
	InvalidNone InvalidKind = ""
	// InvalidInfra 表示基础设施故障（worker 崩溃、租约过期、OOM 等）。
	InvalidInfra InvalidKind = "INFRA"
	// InvalidDependency 表示依赖饱和（外部组件不可达）。
	InvalidDependency InvalidKind = "DEPENDENCY"
)

// CandidateBenefit 是双收益。
//
// 两个字段必须都有：单个 Improvement 无法区分
// 「相对当前版本有收益」与「相对原始基线没退化」这两件事。
type CandidateBenefit struct {
	VersusCurrentAccepted  map[string]float64 `json:"versus_current_accepted"`
	VersusOriginalBaseline map[string]float64 `json:"versus_original_baseline"`
}

// CandidateRoundEvaluation 是单候选评价值。
type CandidateRoundEvaluation struct {
	CandidateID string `json:"candidate_id"`
	// Classification 复用 optimizer 的分类常量，不另立一套。
	Classification string `json:"classification"`
	Benefit        CandidateBenefit `json:"benefit"`
	// RegressedVsOriginal 标记「相对原始基线退化」。
	//
	// 单独立一个布尔而不仅靠 Benefit 里的负值：
	// 多目标时可能某个指标正、某个负，需要明确的判定结果而非让调用方自己聚合。
	RegressedVsOriginal bool `json:"regressed_vs_original"`
	// InvalidKind 透传输入的无效分类（供回传 ② 分流六类状态）。
	InvalidKind InvalidKind `json:"invalid_kind,omitempty"`
	// ParetoEligible 表示可进入 Pareto 前沿。
	//
	// 单独标出而不是让 BuildParetoFront 自己算：
	// 「能不能进前沿」是评价结论，「前沿里有谁」是集合运算。
	// 混在一处时，加了新分类（如 PROMISING）容易忘了同步过滤规则。
	ParetoEligible bool `json:"pareto_eligible"`
	// Reason 是稳定可复现的判定说明。
	Reason string `json:"reason"`

	// Samples 保留原始样本供 Pareto 比较（minimize 取均值）。
	Samples map[string][]float64 `json:"samples,omitempty"`
}

// EvaluateCandidateRound 评价单个候选。
func EvaluateCandidateRound(in CandidateRoundInput) CandidateRoundEvaluation {
	out := CandidateRoundEvaluation{
		CandidateID: in.CandidateID,
		Benefit: CandidateBenefit{
			VersusCurrentAccepted:  map[string]float64{},
			VersusOriginalBaseline: map[string]float64{},
		},
		Samples: in.Samples,
	}

	out.InvalidKind = in.InvalidKind

	// ① 实验有效性
	if in.ExperimentInvalid {
		out.Classification = optimizer.ClassInvalid
		reason := "实验无效，不做统计判断"
		if in.InvalidReason != "" {
			reason = "实验无效（" + in.InvalidReason + "），不做统计判断"
		}
		out.Reason = reason
		out.ParetoEligible = false
		return out
	}

	// ② 正确性
	if in.CorrectnessFailed {
		out.InvalidKind = InvalidNone
		out.Classification = optimizer.ClassInvalid
		out.Reason = "正确性检查未通过：性能再好也不能接受"
		out.ParetoEligible = false
		return out
	}

	// ③ 双收益（在统计判断之前就算，便于原因里引用）
	out.Benefit = computeDoubleBenefit(in)

	// ④~⑥ 分类
	cls, reason := classifyRound(in, out.Benefit)
	out.Classification = cls
	out.Reason = reason

	// ⑦ 相对原始基线退化判定
	out.RegressedVsOriginal = regressedAgainst(in.Goal.Minimize, out.Benefit.VersusOriginalBaseline)

	// ⑧ Pareto 资格
	out.ParetoEligible = cls == optimizer.ClassValid && !out.RegressedVsOriginal
	return out
}

// computeDoubleBenefit 计算两个方向的收益。
//
// 口径：对 minimize 指标，「改善」= 变小 = 正收益。
//
//	benefit = (ref - cand) / |ref|
//
// 用 ref 而不是 cand 作分母：ref 是参照版本，不会随候选变化。
// 用 cand 作分母时同一份基线在不同候选下算出不同的「零点」，
// 跨候选不可比。
func computeDoubleBenefit(in CandidateRoundInput) CandidateBenefit {
	out := CandidateBenefit{
		VersusCurrentAccepted:  map[string]float64{},
		VersusOriginalBaseline: map[string]float64{},
	}
	keys := sortedMetricKeys(in.Samples)
	for _, m := range keys {
		cand := meanOf(in.Samples[m])
		if cur, ok := in.CurrentAccepted[m]; ok {
			out.VersusCurrentAccepted[m] = relativeBenefit(meanOf(cur), cand)
		}
		if base, ok := in.OriginalBaseline[m]; ok {
			out.VersusOriginalBaseline[m] = relativeBenefit(meanOf(base), cand)
		}
	}
	return out
}

// relativeBenefit 计算 (ref - cand) / |ref|。
//
// ref 为 0 时无法算相对值：返回 0 而不是 ±Inf ——
// Inf 会让下游的 max/min 全部失效，而 0 至少是「无信息」而不是「无穷改善」。
func relativeBenefit(ref, cand float64) float64 {
	if ref == 0 {
		return 0
	}
	abs := ref
	if abs < 0 {
		abs = -abs
	}
	return (ref - cand) / abs
}

// classifyRound 是 ④~⑥ 的核心分类。
//
// 复用 optimizer.EvaluateWithBaselineStats 的统计结论，只在其上叠加
// 「相对原始基线退化」这一层 —— 那正是 ③ 独有的判断。
func classifyRound(in CandidateRoundInput, benefit CandidateBenefit) (string, string) {
	goal := in.Goal

	// 没有目标指标 ⇒ 无法判断
	if len(goal.Minimize) == 0 {
		return optimizer.ClassPromising, "目标未声明 minimize 指标，无法判定改善方向"
	}

	// 先用 optimizer 的统计判定（BCa + Welch 交叉验证）
	cls := optimizer.ClassValid
	var notes []string
	for _, m := range goal.Minimize {
		cand, ok := in.Samples[m]
		if !ok {
			return optimizer.ClassInvalid, fmt.Sprintf("候选缺目标指标 %q 的采样", m)
		}
		ref, ok := in.CurrentAccepted[m]
		if !ok {
			// 当前版本没有该指标样本 ⇒ 无法比较，判 PROMISING 而非 VALID
			cls = optimizer.ClassPromising
			notes = append(notes, fmt.Sprintf("指标 %q 缺当前版本样本，无法比较", m))
			continue
		}

		sig := optimizer.CompareDistributions(ref, cand)
		switch {
		case !sig.Decided:
			// 样本不足 / 方差退化 ⇒ 不猜（DEC-013 第 7 条）
			cls = optimizer.ClassPromising
			notes = append(notes, fmt.Sprintf("指标 %q：%s", m, sig.Reason))
		case !sig.Significant:
			// 不显著 ⇒ PROMISING（DEC-013 第 3 条）
			if cls == optimizer.ClassValid {
				cls = optimizer.ClassPromising
			}
			notes = append(notes, fmt.Sprintf("指标 %q 差异不显著：%s", m, sig.Reason))
		default:
			// 显著：看方向
			v := benefit.VersusCurrentAccepted[m]
			if v < 0 {
				cls = optimizer.ClassRegression
				notes = append(notes, fmt.Sprintf(
					"指标 %q 显著退化（相对当前版本 %+.2f%%）", m, v*100))
				continue
			}
			// 显著改善：再看实际效应量阈值
			if eff, declared := goal.PracticalEffects[m]; declared && eff > 0 {
				if v < eff {
					cls = optimizer.ClassPromising
					notes = append(notes, fmt.Sprintf(
						"指标 %q 显著但改善 %.2f%% 未达实际效应量 %.2f%%",
						m, v*100, eff*100))
					continue
				}
			}
			notes = append(notes, fmt.Sprintf(
				"指标 %q 显著改善 %+.2f%%（相对当前版本）", m, v*100))
		}
	}

	// 叠加原始基线退化判定
	if regressedAgainst(goal.Minimize, benefit.VersusOriginalBaseline) {
		regressed := make([]string, 0, len(goal.Minimize))
		for _, m := range goal.Minimize {
			if v, ok := benefit.VersusOriginalBaseline[m]; ok && v < 0 {
				regressed = append(regressed, fmt.Sprintf("%s %+.2f%%", m, v*100))
			}
		}
		note := "相对原始基线已退化（" + joinStrings(regressed, "、") +
			"）：逐步小改善会累积成整体退步，不能按 VALID 接受"
		if cls == optimizer.ClassValid {
			cls = optimizer.ClassRegression
		}
		notes = append(notes, note)
	}

	return cls, joinStrings(notes, "；")
}

// regressedAgainst 判断相对原始基线是否退化。
//
// 任一 minimize 指标变差即判退化：多目标里「一个改善一个倒退」
// 需要人决定，而把它算成「没退化」会让它自动进 Pareto 前沿。
func regressedAgainst(objectives []string, benefit map[string]float64) bool {
	for _, m := range objectives {
		if v, ok := benefit[m]; ok && v < 0 {
			return true
		}
	}
	return false
}

// BuildParetoFront 返回非支配候选的 ID 列表（按 ID 排序）。
//
// 只接收 ParetoEligible 的候选。过滤放在这里而不是调用方，
// 是为了让「谁能进前沿」只有一处规则：加了新分类却忘了同步过滤
// 是本模块最容易出现的一类错误。
//
// 输出排序：不排序的话前沿成员的顺序会随 map 遍历/输入顺序漂移，
// 而「哪个候选被记为最优」会随运行变化。
func BuildParetoFront(evals []CandidateRoundEvaluation, objectives []string) []string {
	eligible := make([]CandidateRoundEvaluation, 0, len(evals))
	for _, e := range evals {
		if e.ParetoEligible {
			eligible = append(eligible, e)
		}
	}
	if len(eligible) == 0 {
		return nil
	}

	// 每个候选的均值向量
	means := make([]map[string]float64, len(eligible))
	for i, e := range eligible {
		m := map[string]float64{}
		for _, obj := range objectives {
			if v, ok := e.Samples[obj]; ok && len(v) > 0 {
				m[obj] = meanOf(v)
			}
		}
		means[i] = m
	}

	var front []string
	for i := range eligible {
		dominated := false
		for j := range eligible {
			if i == j {
				continue
			}
			if dominatesMeans(means[j], means[i], objectives) {
				dominated = true
				break
			}
		}
		if !dominated {
			front = append(front, eligible[i].CandidateID)
		}
	}
	sort.Strings(front)
	return front
}

// dominatesMeans 判断 a 是否支配 b（所有目标 a<=b，且至少一个严格 <）。
//
// 缺任一目标值的候选不参与支配判定：
// 「某个指标没采到」不代表它更好，也不代表更差 —— 判它支配等于凭空造数据。
func dominatesMeans(a, b map[string]float64, objectives []string) bool {
	if len(objectives) == 0 {
		return false
	}
	strict := false
	for _, obj := range objectives {
		av, aOK := a[obj]
		bv, bOK := b[obj]
		if !aOK || !bOK {
			return false
		}
		if av > bv {
			return false
		}
		if av < bv {
			strict = true
		}
	}
	return strict
}

// ============================================================
// 小工具
// ============================================================

// meanOf 计算均值（空样本返回 0）。
func meanOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var sum float64
	for _, x := range v {
		sum += x
	}
	return sum / float64(len(v))
}

// sortedMetricKeys 返回排序后的指标名（保证遍历顺序稳定）。
func sortedMetricKeys(m map[string][]float64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// joinStrings 拼接字符串（去掉空段）。
func joinStrings(parts []string, sep string) string {
	out := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	res := ""
	for i, p := range out {
		if i > 0 {
			res += sep
		}
		res += p
	}
	return res
}
