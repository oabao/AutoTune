package starrocks

import "fmt"

// 本文件是「实验前是静态参数」告警文案的**唯一所有者**（P1a-fix1）。
//
// # 为什么文案在领域 Adapter 侧
//
// 这两句话解释的是**本产品的**「静态参数」语义：
//   - 就地变更命令成功只说明配置表变了，不说明运行时行为生效（是否需重启是本产品的机制）；
//   - 可变性标记被永久翻转，回滚恢复不了，而核验只比取值 ⇒ 核验看不见的漂移。
//
// Core 无从得知这些机制，写一个「中立措辞」也只是把某个产品的解释搬到 Core 里 ——
// 第二个产品套上去就是错的。所以 Core 只留一个 `map[string][]string` 透传字段
// （adapter.ParamEvidence.StaticNotes），文案逐字留在本产品里。
//
// # 键与文案必须同源（这就是合并字段的理由）
//
// 返回值的**键**同时是「该参数实验前是静态」这一事实的声明（Core 只用键做门控）。
// 初稿把它拆成「键列表 + 文案表」两个字段，于是「声明了键却忘了文案」静默通过 ——
// 静态告警就这么消失了，没有任何东西报错。合并成一个 map 后该状态不可表达，
// 而「值为空」由 adapter.ReconcileDomainParams 的契约校验拦下（返回 error，
// 调用点转成 PLATFORM_WIRING 失败结果）。
//
// # 门控不在本文件
//
// 本文件**无条件**为每个「实验前静态」的键生成文案；「要不要透传出去」由
// adapter.ReconcileDomainParams 的四条门控决定（已观测 + 属于请求键 +
// finding.Confirmed + 键在 StaticNotes 中）。这里不重复判断，避免两处门控漂移。

// staticParamNotes 返回 need 里「实验前是静态参数」的键 → 该键的两条告警文案。
//
// 键不在 catalog 里、或 catalog 为 nil（读数不带全貌）⇒ 不产生该键的条目：
// 「没有读数」不许被当成「静态」，那会在证据不足时凭空造出告警。
//
// 单键内两条文案的顺序固定（先「可能未生效」，后「不可回滚」）—— 那是给人读的顺序，
// 测试里逐字钉住；最终输出顺序由 Core 按请求键排序决定，所以这里不做排序。
func staticParamNotes(need []string, catalog map[string]feParamEntry) map[string][]string {
	if catalog == nil {
		return nil
	}
	out := make(map[string][]string, len(need))
	for _, key := range need {
		entry, ok := catalog[key]
		if !ok || !entry.Static {
			continue
		}
		out[key] = []string{
			fmt.Sprintf("参数 %s 在实验前是静态参数（IsMutable=false）：`admin set` 成功只说明配置表里的值变了，"+
				"**不说明运行时行为已生效**（静态参数通常需要重启）；若该候选的指标与基线相同，"+
				"不能据此判定「这个参数没用」（N45-i）", key),
			fmt.Sprintf("本次变更把参数 %s 从静态提升为动态（IsMutable 由 false 变 true），这个副作用**不可回滚**："+
				"取值可以写回原值，动态能力状态恢复不了，而回滚核验只比对取值 ⇒ 这是一处核验看不见的环境漂移（N45-i）", key),
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
