package optimizer

import (
	"fmt"
	"sort"
	"strings"
)

// 本文件实现「实际效应量门槛」的**解析与来源标注**（DEC-014）。
//
// # 单一职责边界
//
//   - 门槛的解算（指标声明优先、否则回落平台缺省）在此完成，是**纯查表**；
//   - 判定（拿这个门槛去比相对变化）在 evaluator.judgeMetricChange，是纯函数。
//
// 之所以把「解算」和「判定」分开：
//  1. judgeMetricChange 是判定逻辑的唯一收敛点，它必须能被单测穷举（传入各种
//     Significance + 门槛组合），不能在里面做 map 查找、也不能读 Goal；
//  2. 「这个数从哪来」是可追溯性要求（不静默降级）：来源必须在判定之前就确定下来，
//     并随判定结果一起进 reason，而不是判定后再去猜。

// practicalEffect 是「某个指标的实际效应量门槛」及其**来源**。
//
// 来源必须与数值一起传递，而不是让读代码的人去猜：同一个 10% 可能是
// 「jsadapter 为 cpu_seconds 声明的」也可能是「平台缺省恰好是 10%」，
// 两者的可信度与责任方完全不同（前者可被 Adapter 作者修正，后者要改平台默认）。
type practicalEffect struct {
	// Threshold 是判「这个变化值值不值得在意」的比例门槛（0.10 = 10%）。
	Threshold float64
	// Declared 为 true 表示该阈值由指标自己声明；false 表示回落平台缺省。
	Declared bool
	// OriginOverride 非空时**覆盖**上面两条推出的来源文案（第三种来源）。
	//
	// 目前只有回放路径会填它：阈值来自回放工件里记录的历史生效值
	// （OriginReplayArtifact）。它既不是「今天的指标声明」也不是「平台缺省」——
	// 用前两者任何一个来描述都是在报告里写假话，而这个假话恰好出现在
	// 「用户要复核历史判定」的时候，正是最不该出错的地方。
	OriginOverride string
}

// 阈值来源标签（进 reason 与事件文案）。
//
// 三个来源必须彼此可区分：用户看到 reason 时唯一想知道的是「这个数谁定的、
// 我可以找谁改」。Adapter 声明找 Adapter 作者；平台缺省要改平台默认；
// 回放工件记录则意味着「这是历史快照，改今天的 Adapter 不会影响已重放的那次判定」。
const (
	// OriginAdapterManifest 表示阈值取自指标自己的声明（Adapter Manifest）。
	OriginAdapterManifest = "指标声明"
	// OriginPlatformDefault 表示该指标未声明、回落平台缺省。
	OriginPlatformDefault = "平台缺省"
	// OriginReplayArtifact 表示阈值取自回放工件中记录的历史生效值。
	OriginReplayArtifact = "回放工件记录"
)

// source 返回阈值来源的可读标签（进 reason）。
func (p practicalEffect) source() string {
	if p.OriginOverride != "" {
		return "阈值来源：" + p.OriginOverride
	}
	if p.Declared {
		return "阈值来源：" + OriginAdapterManifest
	}
	return "阈值来源：" + OriginPlatformDefault
}

// describe 返回「门槛 + 来源」的完整说明，例如「最小实际效应 10%（阈值来源：指标声明）」。
//
// 门槛数值与来源必须成对出现：只给数值，用户不知道这 10% 是声明来的还是平台拍的；
// 只给来源，用户复核时又得回去翻配置。判定原因里全部用这一处生成，避免多处手拼
// 格式各自漂移（漂移的表现是「有的 reason 写来源、有的不写」，很难被发现）。
func (p practicalEffect) describe() string {
	return fmt.Sprintf("最小实际效应 %s（%s）", formatPercent(p.Threshold), p.source())
}

// formatPercent 把比例格式化成人读的百分比（0.1 → "10%"）。
//
// 用 %.6g 而不是 %.0f：阈值可能是 0.125、0.075 这类非整数百分比（例如按实测噪声带
// 取的值），四舍五入成整数会让 reason 与我判定的实际数值不一致 —— 用户据此复核会
// 发现「reason 说 13%，代码却按 12.5% 判」，那比不显示更糟。
// %.6g 同时避开浮点尾数：0.35*100 在 float64 里是 34.99999999999999，%.6g 得到 "35"。
func formatPercent(v float64) string {
	return fmt.Sprintf("%.6g%%", v*100)
}

// practicalEffectFor 解算某指标的门槛：**指标声明优先，未声明回落平台缺省**。
//
// 只做查表，不做任何判定，也绝不返回「无门槛」这种第三种状态：每个指标都必然有一个
// 生效门槛，差别只在于来源（这正是 reason 里要写清的东西）。
//
// g 为 nil（缺省目标）时全部回落平台缺省：nil Goal 表示「没有声明任何东西」，
// 与「声明了但没声明这个指标」等价。
func (g *Goal) practicalEffectFor(metric string) practicalEffect {
	if g != nil {
		if v := g.verification; v != nil {
			if threshold, ok := v.MetricEffects[metric]; ok {
				return practicalEffect{Threshold: threshold, Declared: true, OriginOverride: "冻结契约 " + v.ID}
			}
		}
		if v, ok := g.PracticalEffects[metric]; ok && v > 0 {
			return practicalEffect{Threshold: v, Declared: true, OriginOverride: g.practicalEffectOrigin}
		}
	}
	return practicalEffect{Threshold: defaultPracticalEffect}
}

// WithPracticalEffects 返回**带指标阈值声明**的目标副本（原 Goal 不变）。
//
// # 为什么返回副本而不是原地写字段
//
// 传入的 Goal 来自调用方（controlplane 的任务 DTO / 单测 / replay 工件），它的
// 序列化结果与 GoalHash 都被别处依赖：
//   - GoalHash 参与检查点续跑的「目标变了不许复用旧结果」校验；
//   - 报告里的 goal 字段是用户提交的原样记录。
//
// 阈值是**运行时由 Adapter 声明派生**的信息，把人家的输入改写掉会让「用户提交的
// 目标」与「平台实际用的目标」不再是同一份东西。副本让两者都成立：
// 报告与哈希看到原始目标，评价看到带阈值的副本。
//
// declared 为空时直接返回 g（没有任何声明，副本与原件等价，省一次分配）。
func (g *Goal) WithPracticalEffects(declared map[string]float64) *Goal {
	// origin 留空：走 practicalEffectFor 的默认来源判定（声明 / 平台缺省）。
	return g.WithPracticalEffectsFrom(declared, "")
}

// WithPracticalEffectsFrom 是 WithPracticalEffects 的**带来源**版本（回放路径用）。
//
// origin 非空时，所有被声明（含被判为「已记录」）的指标来源文案都会写成 origin，
// 而不是「指标声明」—— 回放用的门槛来自历史工件，把它标成「指标声明」会让
// 用户以为改今天的 Adapter 就能改变那次历史判定的结论。
//
// 只有 declared 非空时 origin 才有意义：declared 为空说明一个指标都没记录，
// 此时评价全程走平台缺省，origin 无处可挂（这也是为什么这里返回 g 本身）。
func (g *Goal) WithPracticalEffectsFrom(declared map[string]float64, origin string) *Goal {
	if g == nil || len(declared) == 0 {
		return g
	}
	out := *g
	out.PracticalEffects = make(map[string]float64, len(declared))
	for k, v := range declared {
		if v > 0 {
			out.PracticalEffects[k] = v
		}
	}
	if len(out.PracticalEffects) == 0 {
		return g
	}
	out.practicalEffectOrigin = origin
	// Minimize / Constraints 是切片，副本共享底层数组。这里不深拷贝是**刻意的**：
	// 评价路径只读这两个字段，而深拷贝会让「报告里的 goal」与「评价用的 goal」
	// 变成两份可独立漂移的数据 —— 共享只读数据比复制更安全。
	return &out
}

// EffectivePracticalEffects 返回本目标下**本次判定实际生效**的完整门槛表
// （指标名 → 比例）：已记录的指标用记录值，未记录的指标补上平台缺省。
//
// # 为什么需要「完整」而不只是「已声明」
//
// 已声明的值只回答「谁为哪些指标拍过数」；而报告与回放工件要回答的是
// 「这次判定到底按什么阈值判的」—— 未声明的指标照样按平台缺省参与判定，
// 漏掉它们会让读报告的人以为「这些指标没有门槛」，也让回放无法复现：
// 平台缺省一旦改动，老工件重放宽出来的结论就会和当初不一样。
//
// 指标集合 = Minimize（判定只对 minimize 目标逐项做）∪ 已声明的指标
// （声明了但不在 Minimize 里的也可能出现在事件流里，一并记录）。
//
// 解算口径与 practicalEffectFor 完全一致（同样的 map 键、同样的 >0 过滤），
// 否则会出现「报告写的门槛」与「判定用的门槛」不是同一个数的严重不一致。
//
// g 为 nil 或没有任何指标时返回 nil（没有判定就没有「生效门槛」）。
func (g *Goal) EffectivePracticalEffects() map[string]float64 {
	if g == nil {
		return nil
	}
	out := make(map[string]float64, len(g.Minimize)+len(g.PracticalEffects))
	for _, m := range g.Minimize {
		if m == "" {
			// 空指标名不参与判定（evaluator 里会因基线缺失直接跳过），不记进报告。
			continue
		}
		if v, ok := g.PracticalEffects[m]; ok && v > 0 {
			out[m] = v
			continue
		}
		out[m] = defaultPracticalEffect
	}
	for name, v := range g.PracticalEffects {
		if v <= 0 || name == "" {
			continue
		}
		out[name] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// PracticalEffectsSummary 生成「本次生效的实际效应量门槛」的一行可读说明。
//
// 用来在事件流里显式上报，回答「这个数到底是从哪来的」：用户看到候选被判 VALID/
// REGRESSION 之前，就能知道每个指标用的门槛是自己声明的还是平台缺省。
// 不输出的后果是用户只能从 reason 里逐个反推，或者干脆不知道有这回事。
//
// declared 为空或全为非法值时返回「全部使用平台缺省」的说明。
func PracticalEffectsSummary(declared map[string]float64) string {
	return PracticalEffectsSummaryFrom(declared, "")
}

// PracticalEffectsSummaryFrom 生成带**来源标签**的生效门槛汇总（回放路径用）。
//
// origin 为空时输出与 PracticalEffectsSummary 逐字一致（既有的在线事件文案不变）。
// origin 非空时有两处差别：
//   - 文案里写出「来源：<origin>」，用户一眼能看出这批数字不是今天的 Adapter 声明；
//   - 兜底说明改成「未记录的指标回落平台缺省 %s」，而不是「其余指标使用平台缺省」——
//     回放读的是历史快照，它不可能知道「其余指标」有哪些，只能陈述「没记录的」。
//     这处措辞差别决定了用户会不会误以为「历史那次判定也是按今天的缺省算的」。
func PracticalEffectsSummaryFrom(declared map[string]float64, origin string) string {
	valid := make(map[string]float64, len(declared))
	for k, v := range declared {
		if v > 0 {
			valid[k] = v
		}
	}
	if len(valid) == 0 {
		if origin == "" {
			return fmt.Sprintf("指标实际效应量门槛：全部使用平台缺省 %s（没有 Adapter 为该指标声明 practical_effect_threshold）",
				formatPercent(defaultPracticalEffect))
		}
		return fmt.Sprintf("指标实际效应量门槛：来源 %s 未记录任何指标，全部回落平台缺省 %s",
			origin, formatPercent(defaultPracticalEffect))
	}
	names := make([]string, 0, len(valid))
	for name := range valid {
		names = append(names, name)
	}
	// 排序保证事件文案稳定：map 遍历顺序随机会让同一次任务两次运行的事件流不一致，
	// 而事件流是对比测试与用户复盘的依据。
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, fmt.Sprintf("%s=%s", name, formatPercent(valid[name])))
	}
	if origin == "" {
		return fmt.Sprintf("指标实际效应量门槛：%s；其余指标使用平台缺省 %s",
			strings.Join(parts, "、"), formatPercent(defaultPracticalEffect))
	}
	return fmt.Sprintf("指标实际效应量门槛（来源：%s）：%s；未记录的指标回落平台缺省 %s",
		origin, strings.Join(parts, "、"), formatPercent(defaultPracticalEffect))
}
