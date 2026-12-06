package optimizer

// 本文件是依赖门禁在**规则引擎侧的接线面**（P1-3 T03）。
//
// # 这里只有翻译与文案，没有判定
//
// 判定（判定树、NotProbed 语义、五态映射）在 `internal/adapter/dependency_reconcile.go`：
//
//	adapter.SnapshotDependencies  → 声明 + 观测 → 门禁输入
//	adapter.GateDependencies      → 判定树 → 结论
//	optimizer.DependencyQualifications → 结论 → 资格限定（本文件）
//
// 为什么判定不在这里：`optimizer` 与 `benchmark` 都不 import `controlplane`，
// 而判定原本在 controlplane —— 这正是 P1-3 要把它下沉到 adapter 的原因。
// 判定与翻译分处两层，也与 N32 P0-2 的形状严格同构
// （`adapter.AssessRollback` 产结论 → `optimizer.RollbackQualifications` 只翻译），
// 于是"为什么回滚的判定在 adapter、依赖的判定在 optimizer"这个问题不会产生。
//
// # 文案为什么收口在这里
//
// 两条执行体（`Engine.Run` 与 `Runner.Run`）必须说同一句话。两处各写一遍的
// 下场是措辞漂移，而漂移的后果不是难看：用户会以为遇到了两种不同的问题。

import (
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// DependencyQualifications 把依赖门禁结论翻译成资格限定。
//
// 翻译**以结论自带的码为准**（`v.QualificationCodes`），不看 `v.Status`：
//
//	Status 是结论（给人看的轻重），Code 才是明细（机器读的语义）。
//	两者由 adapter 侧的不变量测试保证「Status 不比 codes 乐观」；
//	这里若改成 `switch v.Status` 重新推导码，就等于把那层保证丢了 ——
//	一旦结论允许双码（DRIFTED + PARTIALLY_UNPROBED），按 Status 只能出一个。
//
// 剥夺与否由 `IsDisqualifying` 决定（登记表在 qualification.go）：
//
//	DEPENDENCY_UNOBSERVED        剥夺   —— 一条都没核对过，结论没有依据
//	DEPENDENCY_DRIFTED           剥夺   —— 环境与声明不符，结论不可比
//	DEPENDENCY_PARTIALLY_UNPROBED 不剥夺 —— 核过的部分是有效结论，其余是接线缺口
//	DEPENDENCY_UNHEALTHY         不剥夺 —— 未做声明对账时的不健康只是建议
//
// BLOCKED 不产出资格：候选在**测量前**就被跳过，没有数据，
// 也就没有「这份数据能不能用」可谈。任何「先跑再判 BLOCKED」的写法
// 都是把「跳过」与「资格」两件事混在一起。
//
// Reason 统一用整条结论的 `v.Reason`（不为每个码编不同理由）：
// `QualificationNotice` 已经把多个码拼在一起说，再按码拆理由会让两处文本
// 互相矛盾；机器读的是码，reason 是整条结论的人类上下文。
func DependencyQualifications(v adapter.DependencyVerdict) []Qualification {
	if v.Block || len(v.QualificationCodes) == 0 {
		return nil
	}
	qs := make([]Qualification, 0, len(v.QualificationCodes))
	for _, code := range v.QualificationCodes {
		if code == "" {
			continue
		}
		qs = append(qs, Qualification{Code: code, Reason: v.Reason})
	}
	if len(qs) == 0 {
		return nil
	}
	return qs
}

// dedupeQualifications 按码去重（保持首次出现的顺序）。
//
// 为什么需要：基线期结论与该候选测量前的结论常常是同一条（例如同一份观测下
// 两侧都是 UNOBSERVED）。直接拼起来交给 QualificationNotice 会让事件里写成
// 「[DEPENDENCY_UNOBSERVED DEPENDENCY_UNOBSERVED]」—— 用户会以为踩了两个问题。
// AddQualification 本身按码去重（报告里只有一条），所以这里只需处理**文案**。
// DedupeQualifications 是 dedupeQualifications 的导出别名（供 agent 包复用同一口径）。
func DedupeQualifications(qs []Qualification) []Qualification { return dedupeQualifications(qs) }

func dedupeQualifications(qs []Qualification) []Qualification {
	if len(qs) <= 1 {
		return qs
	}
	seen := make(map[string]bool, len(qs))
	out := make([]Qualification, 0, len(qs))
	for _, q := range qs {
		if q.Code == "" || seen[q.Code] {
			continue
		}
		seen[q.Code] = true
		out = append(out, q)
	}
	return out
}

// DependencyGateNotice 是「依赖现状」事件文案（基线期与候选期共用）。
//
// scope 是给读者的位置标记（"基线" / "候选 abc123"），不是机器字段。
//
// 必须包含三样东西，缺一样都会让这条事件失去用途：
//
//	结论与理由 —— 为什么是这个结论
//	观测视角   —— 分布式分发时测量在 worker 上，而门禁探的是控制面网络路径，
//	             不写清会让人拿控制面的事实去解释 worker 上的失败（决策文档 R4）
//	未探测原因 —— 用户唯一能据以自救的信息（缺哪个配置），
//	             只有 ID 时他只知道"有一项没核对"，不知道要设什么
func DependencyGateNotice(scope string, v adapter.DependencyVerdict) string {
	parts := make([]string, 0, 4)
	parts = append(parts, fmt.Sprintf("依赖现状（%s）：%s", scope, v.Reason))
	parts = append(parts, fmt.Sprintf("结论 %s", string(v.Status)))

	if scope := probeScopeLabel(v.ProbeScope); scope != "" {
		parts = append(parts, "观测视角 "+scope)
	}
	if fp := factHashPrefix(v.FactHash); fp != "" {
		parts = append(parts, "事实指纹 "+fp)
	}
	msg := strings.Join(parts, "；")

	if len(v.NotProbedNotes) > 0 {
		msg += "。**未做探测**（配置后即可核对）：" + strings.Join(v.NotProbedNotes, "；")
	}
	if v.Block {
		msg += "。该结论会阻断本次运行或该候选：依赖不可用属环境问题，可重试"
	}
	return msg
}

// CandidateDependencyBlocked 是「候选因依赖不可用被跳过」的文案。
//
// 与 CandidateApplyFailed / CandidateRollbackFailed 同一收口原则：
// 两条执行体说同一句话。文案必须说清三件事 ——
//
//	可重试（环境问题，不是候选的问题）
//	该候选**未被测量**（所以报告里没有它，不是它被淘汰了）
//	原因码（N45：本类恒为 DEPENDENCY_BLOCKED，写进文案以便与报告对账）
//
// 原因码用常量而不是字面量：本类没有第二种可能（判据唯一来源是
// DependencyVerdict.Block），所以不需要另加一个参数去表达它 ——
// 加参数会让调用方误以为这里可以传别的码。
//
// ★ 若将来真要给它加一个码参数：**码必须单独传，不许拼进 reason**。
// 注释不写，下一个人合并参数时没有任何阻力 —— 而合并不会编译报错、不会让任何
// 现有断言变红（文案看起来一样），只会让下游的「按码分类」退化成「从文案猜原因」。
func CandidateDependencyBlocked(candidateID, reason string) string {
	return fmt.Sprintf(
		"候选 %s 因外部依赖不可用被跳过（可重试，环境问题而非候选问题；原因码 %s）：%s；"+
			"本次未测量该候选，因此它不出现在报告与 Pareto 前沿中",
		candidateID, adapter.SkipCauseDependencyBlocked, reason)
}

// probeScopeLabel 把观测视角常量翻译成中文短语。
//
// 未知识别原样返回：将来若有人加了新的视角，宁可露出原字符串，
// 也不要静默省略 —— 省略会让读者以为事实来自他自己的环境。
func probeScopeLabel(scope string) string {
	switch scope {
	case "":
		return ""
	case adapter.ProbeScopeControlPlane:
		return "控制面进程（不是被测机器）"
	default:
		return scope
	}
}

// factHashPrefix 取事实指纹前 8 位（事件流里的可读标识）。
//
// 前 8 位足以在**一次运行内**区分依赖状态的变化，而完整 64 位会把事件刷得读不下去。
func factHashPrefix(hash string) string {
	const n = 8
	if len(hash) < n {
		return hash
	}
	return hash[:n]
}
