package optimizer

import (
	"fmt"

	"rsi-platform/internal/adapter"
)

// 本文件收口「候选被跳过」这条事件的文案，供两处执行体共用。
//
// # 为什么两处必须用同一份文案
//
// 「候选配置应用失败，已跳过」是用户在任务详情里看到的东西，而它可能来自两条完全不同的
// 执行路径：
//
//	agent.Run   —— LLM 驱动（生产主路径）
//	Engine.Run  —— 规则化兜底（模型不可用时）
//
// 两处如果各写一句话，用户会看到两种措辞、以为是两种不同的问题；更糟的是历史上
// agent 侧**根本没有**这条事件（只有 engine 有），于是「候选少了一个」在生产路径上
// 完全无从定位 —— 这种漂移本身就是缺陷。
//
// 因此文案定义在这里，两处都调它；`internal/agent` 与 `internal/optimizer` 各有一条
// 静态测试盯着调用点，谁再内联一个手写字符串就会变红。
//
// # N45：文案里必须同时有原因码与原文
//
// 码回答「下一步该找谁修」，原文（含 `%v` 的具体错误：bad address / EACCES /
// lease expired）回答「到底发生了什么」。两者是并列关系，谁替换谁都会丢掉一半信息。

// skipCauseTag 把原因码渲染成事件文案里的固定片段。
//
// 未归因时刻意写「未归因」而不是留空或写一个猜测的码：读者需要知道
// 「这一版没能归因」，而不是被一个看起来确定的码误导。
func skipCauseTag(cause adapter.SkipCause) string {
	if cause == adapter.SkipCauseUnclassified {
		return "原因码 未归因"
	}
	return "原因码 " + string(cause)
}

// CandidateApplyFailed 返回「候选配置应用失败，已跳过」的事件文案。
//
// # 为什么码是一个**独立参数**，而不是拼进 reason
//
// 两个参数回答两个不同的问题，它们的读者也不同：
//
//	cause  —— 机器/下游读：决定「重跑有没有用」「该找候选还是找平台」
//	reason —— 人读：排障第一手信息（具体错误原文）
//
// 一旦合并成一个字符串，调用方就只剩下两个坏选择：要么在下游重新从文案里解析码
// （那就是关键词表：措辞一改就认不出），要么放弃结构化（回到 N45 之前的现状）。
// 更糟的是「合并」这个动作看起来像是简化 —— 下一个人接手的是一句
// `CandidateApplyFailed(cause + "：" + reason)`，从此码与原文的边界只存在于
// 分隔符里，而分隔符会被文案改写顺手改掉。
//
// 所以：**码单独传，不许拼进 reason**。这条注释就是写给那个想合并的人看的。
//
// 注释不写，下一个人合并参数时没有任何阻力 —— 而合并**不会**编译报错、
// 不会让任何现有断言变红（事件文案看起来一模一样），只会让下游的「按码分类」
// 悄悄退化成「从文案猜原因」。那正是 N45 要消灭的东西，且退化后无人察觉。
func CandidateApplyFailed(cause adapter.SkipCause, reason string) string {
	return "候选配置应用失败，已跳过（不影响其余候选；" + skipCauseTag(cause) + "）：" + reason
}

// CandidateNotScored 返回「测量已开始但没产出可比数据 ⇒ 未计入打分」的事件文案。
//
// 与 CandidateApplyFailed 分开的理由：这句的前提是配置**已经生效**、测量**已经开始**，
// 而 apply 失败是配置都没生效。两件事的处置方向不同（一个要查负载/窗口/目标，
// 一个要查参数/工程），措辞混用会让排障从第一句话就走错方向。
//
// subject 由调用方给（规则引擎传「候选 <前 8 位 ID>」，LLM 执行体传「候选」或
// 「源码候选」）—— 两条执行体对候选的称呼既有差异，不强行统一。
func CandidateNotScored(subject string, cause adapter.SkipCause, reason string) string {
	return fmt.Sprintf("%s 未计入打分（%s）：%s", subject, skipCauseTag(cause), reason)
}

// CandidateRollbackFailed 返回「候选回滚失败 → 中止优化」的事件文案。
//
// 为什么这里的处理是「中止」而不是「跳过」：应用失败只是这一个候选没跑成，工程还是干净的；
// 而回滚失败意味着**工程可能停留在上一个候选的状态**，后续每个候选都会在脏工程上测量，
// 而基线是原始工程测出来的 —— 那批数据不是「差一点」，而是系统性错误。
// 继续跑只会生产更多看起来正常的假数据，所以宁可立即停。
//
// ★ 它**不进** SkipRecord：整轮中止时没有报告可写（Run 返回 (nil, err)）。
// 这是与「跳过」并列的第三个阶段：测量前跳过 / 评价后剥夺 / 环境脏 ⇒ 整轮中止。
func CandidateRollbackFailed(cause error) string {
	return "候选回滚失败，已中止优化：工程可能停留在上一个候选的状态，" +
		"继续测试会得到不可信数据（基线来自原始工程），因此不再测后续候选。原因：" + cause.Error()
}
