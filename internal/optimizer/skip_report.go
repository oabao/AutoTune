package optimizer

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件是「候选没有被测到」在报告上的**载体与文案**（N45）。
//
// # 报告上的第三条轴
//
//	Classification            测了，好不好
//	Qualification             测了，数据能不能用
//	SkipRecord（本文件）       没测，为什么没测
//
// 三者并列、互不替代。跳过**不给分类、不挂资格**：没有数据可谈「好不好」，
// 也没有数据可谈「数据能不能用」。

// SkipStage 表示「跳过发生在哪个位置」。
//
// # 为什么单独成轴而不是编进原因码
//
// 位置由代码位置决定（**不可能猜错**），原因由产生方决定（**可能缺**）。两者正交。
// 混成一个枚举会让「同一个原因出现在不同位置」变成两个码，以后每加一个跳过点就要
// 重新枚举一遍原因 —— 而那正是「一个事实一个码」要避免的分裂。
type SkipStage string

const (
	// SkipStageApply 配置未生效（工程/集群未被本候选改动，或已回滚）。
	SkipStageApply     SkipStage = "APPLY"
	SkipStageAdmission SkipStage = "ADMISSION"
	// SkipStagePrecheck 配置已生效、测量未开始（当前唯一来源：依赖门禁）。
	SkipStagePrecheck SkipStage = "PRECHECK"
	// SkipStageMeasure 测量已开始、未产出可比数据。
	SkipStageMeasure SkipStage = "MEASURE"
)

// Known 报告本阶段取值是否是登记过的。
func (s SkipStage) Known() bool {
	switch s {
	case SkipStageApply, SkipStagePrecheck, SkipStageMeasure, SkipStageAdmission:
		return true
	default:
		return false
	}
}

// SkipRecord 是**一个候选没有被测到**的完整记录。
type SkipRecord struct {
	// CandidateID 供与事件流对账。
	//
	// 参数候选必有（候选在应用配置**之前**就已登记）；源码候选可能为空 ——
	// 它的登记点在源码路径末尾，前移会改动该路径的错误语义，而 Config 里的
	// source_patch 足以定位。
	CandidateID string `json:"candidate_id,omitempty"`
	// Config 是没被测到的那一组参数（深拷贝，不持有调用方引用）。
	Config map[string]interface{} `json:"config,omitempty"`
	// Stage 是位置轴（APPLY / PRECHECK / MEASURE）。
	Stage SkipStage `json:"stage"`
	// Cause 是原因码（零值 = 未归因）。与 Reason 是**并列**关系，不是替代。
	Cause adapter.SkipCause `json:"cause"`
	// Reason 原样保留既有自由文本（含 `%v` 的具体错误）。
	//
	// 它是排障第一手信息（bad address / EACCES / lease expired），任何「把它换成
	// 枚举」的改法都会丢东西。码给人做判断，原文给人做定位。
	Reason string `json:"reason"`
}

// SkipCountsOf 按原因码计数（唯一实现，明细/总数/计数三者由此对齐）。
//
// 键是码的**原文**：未归因记为空串键（零值 = 不知道，不另造一个名字，
// 否则「码」与「键」会变成同一事实的两套表示，而两套表示必然漂移）。
//
// ★ **只记出现过的码**：某个码一个都没有时，它的键**不出现**（不是 `: 0`）。
// 报告是**可复算**的载体，`Σ SkipCounts == SkipsTotal` 是硬不变量；
// 往计数表里塞一个 `"": 0` 会让「哪些码真的出现过」这个集合不可信
// （读的人无法区分「这个键是统计写下的」还是「构造时铺的底」）。
//
// 与之**刻意不对称**的是收口事件（SkipSummaryLine）：那里「未归因 0 个」必须写出来。
// 事件是一次性的（漏了就再也看不到），报告是可复算的（缺的键能靠明细重算）。
//
//	事件回答「归因链有没有断」——所以 0 也要写；
//	报告回答「断在哪」——所以只列存在的码。
//
// ⚠️ 这个不对称是刻意的。看到不一致就去「统一」会把上面那条不变量弄坏：
// 把 0 塞进报告，`Σ` 仍然成立，但「存在过的码」这个集合从此不可靠；
// 把 0 从事件里删掉，则「这一轮没有任何未归因」与「这一版忘了统计」不可区分。
func SkipCountsOf(skips []SkipRecord) map[string]int {
	counts := make(map[string]int, len(AllSkipCauseStrings()))
	for _, s := range skips {
		counts[string(s.Cause)]++
	}
	return counts
}

// AllSkipCauseStrings 返回全部登记过原因码的字符串形式（顺序固定，供稳定文案）。
func AllSkipCauseStrings() []string {
	all := adapter.AllSkipCauses()
	out := make([]string, 0, len(all))
	for _, c := range all {
		out = append(out, string(c))
	}
	return out
}

// AttachSkips 是报告三字段的**唯一**写入入口：明细 / 计数 / 总数一次落定。
//
// # 为什么三者同时存在
//
//	Skips      —— 明细：哪一组参数、什么原因、原文（排障唯一线索）
//	SkipCounts —— 按码计数：一眼看出「3 个没测，其中 2 个要平台对账」
//	SkipsTotal —— 一个数：给**只关心「测了几个」**的下游用
//
// 资格剥夺那边刻意**不**按码统计（对下游而言「数据不可用」是同一件事，按码统计会
// 诱使下游只处理它认识的码）。本项正相反：不同码的处置不同，必须按码；而为了不让
// 「只关心总数」的下游被迫枚举码，单独给出 SkipsTotal。
//
// 三者由本函数一次写死：`SkipsTotal != len(Skips)` 或计数之和不等 ⇒ 就是 bug
// （不变量测试盯着）。调用方**不许**分别赋值。
//
// # 为什么 Skips 是「非 nil 空切片」而不是 nil
//
// nil 在本契约里必须专指「这份报告没有记录过跳过」（历史工件），
// 与「记录过、确实一个都没跳过」结论相反。调用本函数即表示「记录过」。
func AttachSkips(r *Report, skips []SkipRecord) {
	if r == nil {
		return
	}
	out := make([]SkipRecord, 0, len(skips))
	for _, s := range skips {
		rec := SkipRecord{
			CandidateID: s.CandidateID,
			Stage:       s.Stage,
			Cause:       s.Cause,
			Reason:      s.Reason,
		}
		// 深拷贝：调用方随后会继续复用/改写同一份 map（每个候选都从基线克隆一次），
		// 持有引用会让报告里的「没测的那组参数」在事后变成别人的参数。
		if s.Config != nil {
			rec.Config = adapter.CloneConfiguration(s.Config)
		}
		out = append(out, rec)
	}
	r.Skips = out
	r.SkipCounts = SkipCountsOf(out)
	r.SkipsTotal = len(out)
}

// SkipSummaryLine 是一次运行结束时那条收口事件（两条执行体共用）。
//
// # 文案里必须**无条件**列出未归因计数（即使是 0）
//
// 「只在非零时显示」会让两种完全不同的状态长得一模一样：
//
//	这一轮确实没有任何未归因的跳过    ← 好消息
//	这一版忘了统计未归因的跳过        ← 缺陷，且被前者的措辞掩盖
//
// 被折叠掉的区分等于没有区分，而「缺省/零值」恰恰是最容易被折叠的那一格。
// 这个 `0` 与「忘统计」在文案上必须可区分 —— 它是本项唯一能回答
// 「这一版的归因链有没有断」的数。
//
// ★ 与报告里的 SkipCounts **刻意不对称**（那不是 bug，别去统一）：
//
//	事件（本函数）  一次性载体 ⇒ 「未归因 0 个」必须写，漏了就再也看不到；
//	报告 SkipCounts 可复算载体 ⇒ 只列**出现过**的码，不铺 `"": 0` 的底
//	                            （Σ SkipCounts == SkipsTotal 且「存在过的码」
//	                             这个集合必须可信）。
//
// 一句话：**事件回答「有没有断」，报告回答「断在哪」。**
//
// # 预算口径
//
// 结尾的「N 个预算未生成候选」= 预算 − 有结论的 − 未测量的（负数按 0 处理）。
// 它不是报告字段：那个差额的原因只有执行体知道（每轮上限 / 轮数 / 去重），
// 已有专门事件解释它；报告层再造一个字段会与那些事件重复，而且算不出正确值。
func SkipSummaryLine(r *Report) string {
	if r == nil {
		return "本次运行没有报告：无法给出候选预算与跳过统计（运行在产出报告前中止）"
	}
	budget := 0
	if r.Goal != nil {
		budget = r.Goal.MaxExperiments
	}
	scored := len(r.Candidates)
	total := r.SkipsTotal
	notGenerated := budget - scored - total
	if notGenerated < 0 {
		// 超预算不是本项的错误（续跑恢复、去重后的重算都会出现），但也不能写成负数。
		notGenerated = 0
	}
	return fmt.Sprintf("本次预算 %d 个候选：%d 个有评价结论；%d 个未测量（%s）；未归因 %d 个；%d 个预算未生成候选",
		budget, scored, total, skipCauseBreakdown(r.SkipCounts), r.unclassifiedSkips(), notGenerated)
}

// unclassifiedSkips 返回未归因（零值码）的跳过数。
func (r *Report) unclassifiedSkips() int {
	if r == nil {
		return 0
	}
	return r.SkipCounts[string(adapter.SkipCauseUnclassified)]
}

// skipCauseBreakdown 生成「码×N 处置短语」清单（顺序固定：登记顺序，再按字典序补未登记码）。
//
// 未归因**不在**这里列：它有恒在的独立段落（见 SkipSummaryLine）。同一件事在一句话里
// 出现两次、两处可能不一致，是最不划算的冗余。
func skipCauseBreakdown(counts map[string]int) string {
	if len(counts) == 0 {
		return "无跳过"
	}
	parts := make([]string, 0, len(counts))
	emitted := make(map[string]bool, len(counts))
	for _, code := range AllSkipCauseStrings() {
		n := counts[code]
		emitted[code] = true
		if n <= 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s×%d %s", code, n, skipCauseDisposition(adapter.SkipCause(code))))
	}
	// 未登记的码（有人加了常量却忘了登记，或从外部工件读进来）：仍然显形，
	// 「认不出就说认不出」在文案上也要成立。未知的处置一律「需人工判断」。
	rest := make([]string, 0, 2)
	for code, n := range counts {
		if emitted[code] || code == "" || n <= 0 {
			continue
		}
		rest = append(rest, code)
	}
	sort.Strings(rest)
	for _, code := range rest {
		parts = append(parts, fmt.Sprintf("%s×%d 未登记的原因码，需人工判断", code, counts[code]))
	}
	if len(parts) == 0 {
		// 走到这里只有一个可能：全部跳过都是未归因。说清楚，别留一句空括号。
		return "全部未归因，见下"
	}
	return strings.Join(parts, "、")
}

// skipCauseDisposition 把一个原因码翻译成「下一步该做什么」（人读）。
//
// 三句短语各对应一个判据方法，**不另写一套 switch**：处置来自码自身的判据，
// 否则「判据说 A、文案说 B」迟早发生。优先级固定为
// 可重试 > 怪候选 > 需对账：一个码同时满足多条时，先说「重跑能不能好」——
// 那是读者最先想知道的。
func skipCauseDisposition(c adapter.SkipCause) string {
	switch {
	case c.Retriable():
		return "环境可重试"
	case c.BlamesCandidate():
		return "候选问题"
	case c.NeedsDeclarationAudit():
		return "需对账 Adapter 声明"
	default:
		return "需人工判断"
	}
}

// NoMeasurementError 组装「一个候选都没产出测量结果」的错误（N45-c）。
//
// # 为什么这个函数存在（不是「顺手拼句话」）
//
// 中止时 `AttachSkips` 走不到 ⇒ `SkipCounts` 不成形、报告不落库 ⇒ **用户只剩这一句 error**。
// 不把归因写进来，我们只是把「一份看起来成功的空报告」换成「一份信息量很低的 FAILED」——
// 好一些，但两者都不该要。
//
// # 三段式（缺一段都少一类信息）
//
//	① 结论：全部 N 个候选未产出任何测量结果，不生成报告
//	② 原因分布：CANDIDATE_PARAM_REJECTED×5、SNAPSHOT_KEY_MISSING×3（顺序固定，便于对账）
//	③ 处置：**按码自身的判据**（BlamesCandidate / Retriable）生成，不写关键词表
//
// ★ ③ 由判据生成的意义：「可重试」这个词只会在**确实全部可重试**时出现 ——
// 这正好守住 `dependency_gate_test.go` 那条旧洞见（不得把 apply 失败冒充成依赖问题）。
// 本函数的文案**绝不出现「依赖」字样**，由 TestNoMeasurementWordingNeverClaimsDependency 钉住。
//
// # 三支，不许合并
//
//	A `len(skips)>0`              ：有跳过记录 ⇒ 带分布 + 处置
//	B `len(skips)==0 && total>0`  ：有候选但一条跳过也没记 —— **agent 专用**：
//	                               `memo.IsTested(cfg) { continue }` 命中去重时不写 skip。
//	                               这是**合法的不测**（这批提案都已测过），不是失败原因；
//	                               并进 A 会让用户去查环境。
//	C `total==0`                  ：没有任何候选进入测量。Engine 侧已被 N45-g 的
//	                               `configs==0` 提前拦下（那里带「可采样参数 N 个」），
//	                               所以本支在 Engine 不可达；保留是为了让 helper 自洽。
func NoMeasurementError(total int, skips []SkipRecord) error {
	switch {
	case len(skips) > 0:
		counts := SkipCountsOf(skips)
		msg := fmt.Sprintf("全部 %d 个候选未产出任何测量结果，不生成报告：%s。%s",
			total, skipCountList(counts), noMeasurementDisposition(counts))
		// ★ 有未归因时必须带一条原文：对已归因的码，处置短语就是可执行信息；
		// 对未归因的码**只有原文**是可执行信息 —— 只写「未归因×1」等于什么都没说
		// （N45 的既有立场：未归因的处置就是「看 Reason 原文」，而这里没有报告可看）。
		if counts[string(adapter.SkipCauseUnclassified)] > 0 {
			if first := firstSkipReason(skips); first != "" {
				msg += "；第一条未归因的原因：" + first
			}
		}
		return errors.New(msg)
	case total > 0:
		return fmt.Errorf("全部 %d 个候选都与此前已测的配置重复，本次没有新的测量结果，不生成报告："+
			"这是**合法的不测**（提案都被测过了），不是失败原因，不必排查环境", total)
	default:
		return fmt.Errorf("本次没有任何候选进入测量，不生成报告")
	}
}

// skipCountList 生成「码×N」清单（**顺序固定**：先按登记顺序，再按字典序补未登记码）。
//
// 与 `skipCauseBreakdown` 的分工：那个带每码的处置短语（给报告读），本函数只列计数（给错误文案读，
// 处置统一放在第三段）。两份都从 `AllSkipCauseStrings` 取顺序，所以对账口径一致。
func skipCountList(counts map[string]int) string {
	parts := make([]string, 0, len(counts))
	emitted := make(map[string]bool, len(counts))
	for _, code := range AllSkipCauseStrings() {
		n := counts[code]
		emitted[code] = true
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%s×%d", code, n))
		}
	}
	// 未归因单独说：零值不是「一类原因」，但它必须显形（「全都不知道」与「都归好了」可区分）。
	if n := counts[string(adapter.SkipCauseUnclassified)]; n > 0 {
		emitted[string(adapter.SkipCauseUnclassified)] = true
		parts = append(parts, fmt.Sprintf("未归因×%d", n))
	}
	rest := make([]string, 0, 2)
	for code, n := range counts {
		if emitted[code] || n <= 0 {
			continue
		}
		rest = append(rest, code)
	}
	sort.Strings(rest)
	for _, code := range rest {
		parts = append(parts, fmt.Sprintf("%s×%d（未登记的原因码）", code, counts[code]))
	}
	if len(parts) == 0 {
		return "无跳过记录"
	}
	return strings.Join(parts, "、")
}

// noMeasurementDisposition 按**码自身的判据**生成第三段处置（三档，不写关键词表）。
//
//	全部 BlamesCandidate()  ⇒ 候选/声明问题（重试无效）
//	全部 Retriable()        ⇒ 环境问题（修好重试）
//	其余（混合 / 含未归因）  ⇒ 分别处置，只有「可重试」的那几类重跑才有意义
//
// 「全部」的判定必须同时要求**没有未归因**：未归因的 `Retriable()` 是 false、
// `BlamesCandidate()` 也是 false，混在里面还宣称「全部可重试」就是在替未知下结论。
func noMeasurementDisposition(counts map[string]int) string {
	known := 0
	allBlame, allRetry := true, true
	for _, code := range AllSkipCauseStrings() {
		if counts[code] <= 0 {
			continue
		}
		known++
		c := adapter.SkipCause(code)
		if !c.BlamesCandidate() {
			allBlame = false
		}
		if !c.Retriable() {
			allRetry = false
		}
	}
	hasUnclassified := counts[string(adapter.SkipCauseUnclassified)] > 0
	switch {
	case known > 0 && !hasUnclassified && allBlame:
		return "这些是候选/声明问题（重试无效）：请按原因修候选或 Adapter 声明，再重跑"
	case known > 0 && !hasUnclassified && allRetry:
		return "这些是环境问题：修好环境后重试"
	default:
		return "请按各原因分别处置；只有「可重试」的那几类重跑才有意义"
	}
}

// firstSkipReason 返回最早一条跳过记录的原因原文（按记录顺序，稳定）。
//
// 为什么中止文案需要它：对**已归因**的码，第三段的处置短语就是可执行信息；
// 对**未归因**的码，原文是**唯一**可执行信息 —— 而中止时没有报告可看
// （N45 的既有立场：未归因的处置就是「看 Reason 原文」）。
func firstSkipReason(skips []SkipRecord) string {
	for _, s := range skips {
		if strings.TrimSpace(s.Reason) != "" {
			return s.Reason
		}
	}
	return ""
}
