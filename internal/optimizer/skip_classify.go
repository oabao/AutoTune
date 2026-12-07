package optimizer

import (
	"errors"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/warmup"
)

// 本文件是「候选为什么没被测到」的**唯一**分类实现（N45）。
//
// # 三条硬规矩
//
//  1. **只认结构化信号**：errors.Is / errors.As / 结构化字段。
//     不读中文文案、不建关键词表 —— 措辞一改判定就漂移，同一类失败今天归环境
//     明天归候选。仓库里已有一次教训：靠关键词表识别失败的实现，一旦文案改写就
//     完全失效。
//  2. **零值一律收紧**：认不出就是 SkipCauseUnclassified，**不许**就近归类。
//     零值的三个判据全部 false（不重试、不怪候选、不宣称要修哪里）。
//  3. **产生方给码**：本文件只做「取码 / 归纳」，码由 adapter 侧（参数校验、
//     快照读取）与执行编排侧（serve 三态）给出。
//
// # 「判定」与「分类」的分工
//
//	参数是否合法           → adapter.ParamValidator（判完顺手给码）
//	快照读不到还是缺键     → adapter.ReadConfigSnapshot / MissingSnapshotKeys
//	预热失败算哪一类       → warmup.KindOfError（既有结构化码）
//	serve 走哪个结局       → ServeOutcome 的四个字段（Wiring / InsufficientErr / Err）
//	上述结论 ⇒ 一个原因码  → 本文件（唯一实现）
//
// 分类只有一处实现，所以「同一个失败在两条执行体上得出不同原因码」这件事
// 在结构上不可能发生。

// ClassifyApplySkip 分类「配置应用失败」的跳过原因。
//
// 顺序 = 适配器码 → 预热码 → 未知。只信码，不猜文案。
//
// # 为什么这里没有「默认归环境」
//
// apply 阶段的失败里混着两类完全无法区分的情形：工程文件只读 / 权限不足（环境）、
// 以及适配器把「参数不合法」表达成 (StatusFailed, nil) 而忘了给码（候选）。
// 在没有码的前提下，「听起来像环境」不是证据 —— 归成环境等于让用户反复重跑一个
// 确定性失败，而归成候选则会让好候选被永久淘汰。所以这里如实记未知，
// 把判别的活留给 Reason 原文（含具体错误）与对账能力。
func ClassifyApplySkip(err error, res *adapter.Result) adapter.SkipCause {
	// ① 适配器给的码（两个载体都看：error 与 (StatusFailed, nil)）。
	if c, ok := adapter.CauseOf(err, res); ok {
		return c
	}
	// ② 预热失败的结构化类别（适配器可能在 apply 期间就探到了程序起不来）。
	if c, ok := skipCauseOfWarmup(err); ok {
		return c
	}
	// ③ 认不出。
	return adapter.SkipCauseUnclassified
}

// ClassifyMeasureSkip 分类「测量未产出可比数据」的跳过原因。
//
// 顺序 = 窗口不足哨兵 → 适配器码 → 预热码 → 未知。
//
// 哨兵必须排第一：它虽然也是 error，语义却是「这批数据不可比」（跳过该候选），
// 与「基础设施失败」处置不同，而后者才是这一类里最容易被误读成任务失败的那一档。
//
// 分布式路径的错误到不了有效的码（跨进程只传了字符串），会如实落到未知。
func ClassifyMeasureSkip(err error) adapter.SkipCause {
	if err != nil && errors.Is(err, benchmark.ErrInsufficientWindows) {
		return adapter.SkipCauseSampleInsufficient
	}
	if c, ok := adapter.CauseOfError(err); ok {
		return c
	}
	if c, ok := skipCauseOfWarmup(err); ok {
		return c
	}
	return adapter.SkipCauseUnclassified
}

// ClassifyServeSkip 分类 serve 路径的跳过原因与阶段。
//
// 阶段恒为「测量」：走到 serve 评测时配置已经应用成功，测量已经开始。
//
// # 为什么非接线的 Err 一律是「环境未就绪」
//
// 这不是从文案猜的，而是**产生方已经把三类结局分进了不同字段**：
//
//	Wiring           ⇒ 平台接线缺口（重试无效）
//	InsufficientErr  ⇒ 有效窗口不足（数据不可比）
//	Err              ⇒ 剩下的只有执行面失败：目标启动失败 / 目标不可达 /
//	                   采样中途不健康
//
// 也就是说「剩下这一格是什么」由 ServeOutcome 的三分结构决定（结构可知），
// 不依赖任何措辞。apply 阶段没有这种三分结构，所以那边认不出就记未知 ——
// 两个函数的默认分支不同，是因为**可得的结构不同**，不是因为标准不同。
func ClassifyServeSkip(out ServeOutcome) (adapter.SkipCause, SkipStage) {
	switch {
	case out.InsufficientErr != nil:
		return ClassifyMeasureSkip(out.InsufficientErr), SkipStageMeasure
	case out.Err != nil:
		if out.Wiring {
			return adapter.SkipCausePlatformWiring, SkipStageMeasure
		}
		// 适配器/执行层若自己给了更具体的码，以它为准。
		if c, ok := adapter.CauseOfError(out.Err); ok {
			return c, SkipStageMeasure
		}
		return adapter.SkipCauseEnvironmentNotReady, SkipStageMeasure
	}
	return adapter.SkipCauseUnclassified, SkipStageMeasure
}

// ClassifyGateSkip 分类「依赖门禁阻断」的跳过原因。
//
// 判据唯一来源是 DependencyVerdict.Block（== true 才可能走到这里）。做成函数而不是
// 在两条执行体里各写一次 `adapter.SkipCauseDependencyBlocked`：那种写法看起来无害，
// 但它让「内联原因码」重新合法 —— 下一个人就会在别处也内联一个，而两处一旦分叉
// （有人把门禁跳过改成环境未就绪），没有任何断言会红。静态守卫盯着这两处调用。
func ClassifyGateSkip(v adapter.DependencyVerdict) adapter.SkipCause {
	if v.Block {
		return adapter.SkipCauseDependencyBlocked
	}
	return adapter.SkipCauseUnclassified
}

// skipCauseOfWarmup 把预热的**结构化**失败类别映射成跳过原因码。
//
// 映射表（warmup.Kind 的七个取值全部覆盖）：
//
//	KindProgramNotStarted / KindDependency / KindInfrastructure → 环境未就绪
//	KindCandidateDefect                                        → 候选缺陷
//	KindTransient / KindUnspecified / KindUnknown              → 未知
//
// 后三个必须落未知：KindUnspecified 是「上报方没给码」（语义是「不知道」而不是
// 「没有失败」），KindUnknown 是「给了码但平台没登记」，KindTransient 是「抖动」——
// 三者都不能冒充一个确定的原因。
func skipCauseOfWarmup(err error) (adapter.SkipCause, bool) {
	kind, ok := warmup.KindOfError(err)
	if !ok {
		return adapter.SkipCauseUnclassified, false
	}
	switch kind {
	case warmup.KindProgramNotStarted, warmup.KindDependency, warmup.KindInfrastructure:
		return adapter.SkipCauseEnvironmentNotReady, true
	case warmup.KindCandidateDefect:
		return adapter.SkipCauseCandidateDefect, true
	default:
		// KindTransient / KindUnspecified / KindUnknown：认不出，如实留空。
		return adapter.SkipCauseUnclassified, false
	}
}

// ClassifyInjectionSkip 判定「声明说可调、注入路径却不消费」的键（N45-d）。
//
// 返回的 detail 直接进 SkipRecord.Reason；ok=false 表示**没有结论**
// （适配器未自报，或请求的键全部被注入）。
//
// # 这一格为什么必须存在
//
// 今天的 apply 只回答「配到 ctx 里了吗」，不回答「运行路径会读它吗」。两者之间有一格
// 完全空的缝：
//
//	键通过了声明校验（白名单）
//	  ⇒ 注入表里没有它
//	  ⇒ 程序用默认值跑
//	  ⇒ 指标等于基线
//	  ⇒ 但 apply 返回 SUCCESS，平台把这次测量当成「这个方向没用」
//
// 这正是 N46 的原始缺陷形态，只是发生在**键级**而不是拼写级：有数、有候选、有结论，
// 全是假的。所以这里不是「顺手多加一条校验」，而是把 N46 没覆盖到的那一格补上。
//
// # 为什么判据来自适配器自报，而不是平台自己列一份注入表
//
// 平台不可能知道每个适配器注入了什么（8 个 Adapter 有 4 种注入形态：inline 表、
// 拼 CLI flag、改 Cargo.toml、改 runtimeconfig.json）。自己列一份就是第四份会漂移的
// 清单，而「声明说会注入、代码其实不注入」恰恰是最危险的方向（给人虚假的安心）。
// 所以判据是**行为自报**：注入路径那段代码自己枚举。
//
// # 两层 Reported 检查是刻意的（不是冗余）
//
// 本函数与 adapter.ReconcileInjectedParams 各自都判一次「未自报 ⇒ 不做结论」：
// 前者是本调用点的短路（不产生任何差集计算），后者是纯函数层的纪律（任何调用者都成立）。
// 任一层被削弱，行为都仍然正确 —— 这是纵深防御，不是重复。
func ClassifyInjectionSkip(res *adapter.Result, requested []string) (adapter.SkipCause, string, bool) {
	if res == nil || !res.Injected.Reported {
		// 未自报 ⇒ 不产生结论（与今天完全一致）。绝不当成「一个都没注入」。
		return adapter.SkipCauseUnclassified, "", false
	}
	report := adapter.ReconcileInjectedParams(requested, res.Injected, "本 Adapter")
	if code, ok := report.Cause(); ok {
		return code, report.Details(), true
	}
	return adapter.SkipCauseUnclassified, "", false
}
