package adapter

import (
	"fmt"
	"sort"
	"strings"
)

// 本文件是**参数对账的判定层**（N45-d）：回答「这个参数为什么没生效」，
// 并且**只回答归因，不改放行**。
//
// # 为什么需要它
//
// N45 给「测量前跳过」定了 8 类原因码，但有一条链一直落在零值（未归因）：
//
//	候选要改的键不在目标的真实可改集里
//	  ⇒ 今天的实现只能报 SNAPSHOT_KEY_MISSING（「读到了快照但没有这个键」）
//	  ⇒ 而它**同时**可能是「候选拼错了」/「声明把一个不可变更的参数放进来了」/
//	     「集群版本不支持」
//
// N45 的原文已经承认这一点（「谁是错的在对账之前不可知」）。本文件做的事只有一件：
// 把「对账之前」这个词换成**可执行的条件** —— 信息其实一直在手里，只是被丢掉了。
//
//	有些读数带「可变性」标记（由读数方自己解析，Core 不假设它一定存在）
//	有的读数能回答「这个键在不在」（全量读数 ⇒「没有这个键」是可判的）
//	部分 Admin API 的读数只是可变集（所以「不在里面」≠「拼错了」）
//
// # 三条纪律
//
//  1. **纯函数**：不读时钟、不读环境、不发起任何 I/O。判定力由**数据源形状**决定
//     （ParamCatalogKind），不由运行环境决定 —— 所以不存在「这台机器能判、那台不能」。
//  2. **未观测 ⇒ 不产生结论**：读数不带全貌时 Observed=false，调用方回到今天的行为
//     （SNAPSHOT_KEY_MISSING）。「缺证据」的后果是**回到今天**，不是换一个结论。
//  3. **零值不兼两义**：PresenceUnknown 是「不知道」，与「不存在」严格分开；
//     ParamFinding 用 Confirmed 布尔而不是「码为零即确认」（同族纪律：
//     Healthy=false 兼两义、nil vs []、snapshot[k]==""）。
//
// # 明确不做
//
//   - 不携带「取值域」概念：对账只回答「键在不在、可不可改」，不回答「值合不合理」
//     （那是 N45-g 的地盘，结论是平台不推断边界）。
//   - 不新增任何外部读：证据只来自「本次 apply 已经在做的那次读数」。
//   - 不用于放行：见 ParamEvidence 的注释与各 verdict 的说明。

// Presence 是一个键在「真实参数集」里的状态。
type Presence int

const (
	// PresenceUnknown 表示这次读数没有给出这个键的状态（零值 = 不知道）。
	//
	// 与 PresenceAbsent 严格分开：前者是「没法判」，后者是「判过了，不存在」。
	// 把两者混成一个零值会让「读数不全」被读成「键不存在」，进而冤死候选。
	PresenceUnknown Presence = iota
	// PresenceAbsent 表示读数**确实**没有这个键（仅在读数是全量表时有意义）。
	PresenceAbsent
	// PresencePresent 表示键存在（全量读数里有它）。
	//
	// # 为什么「存在」就是全部结论（真机实测，N45-d §1.3）
	//
	// 初稿还有一格 PresenceImmutable（读数标记「不可变」⇒ 判不可变更），实测否掉了它：
	// 读数里的可变性标记是**当前状态**，不是**能力约束** —— 用状态判能力会把「其实改得动」的
	// 合法候选静默拒掉。那比死码严重：死码不产生结论，它会生产错误结论。
	// 所以这一格只说「存在」，能不能改交给下发的真实结果（拒绝 ⇒ TARGET_REJECTED_VALUE）。
	//
	// 完整实测记录（操作、前后读数、回滚结果）见
	// docs/decisions/n45d-param-reconcile-decision.md §1.3。
	// 该事实的代码侧守门在领域 Adapter 的参数读数测试里（本包不重复产品实例，
	// 避免同一事实两处写法、两处漂移）。
	PresencePresent
	// PresenceMutable 表示键存在，且这次读数本身**就是可动态变更集**（某些 Admin API 的读数形状）。
	PresenceMutable
)

// String 便于排障输出（不参与任何判定）。
func (p Presence) String() string {
	switch p {
	case PresenceAbsent:
		return "ABSENT"
	case PresencePresent:
		return "PRESENT"
	case PresenceMutable:
		return "PRESENT_MUTABLE"
	default:
		return "UNKNOWN"
	}
}

// ParamCatalogKind 是**这次读数的形状**，也就是判定力（N45-d §3.2）。
//
// 判定力由数据源决定，不由运行环境决定：同一个 Adapter 在所有环境里读同一个端点、
// 返回同样形状的数据 ⇒ 判定力恒定。
type ParamCatalogKind string

const (
	// ParamCatalogFull 是**全量**参数表（能回答「这个键在不在」的读数）。两判：存在 / 不存在。
	//
	// 「可变性」不构成第三种判定力 —— 见 PresencePresent 的注释与 §1.3：
	// 读数里那位「可变性」标记只用来出「实验前是静态参数」的告警，**不参与能不能改的判定**。
	ParamCatalogFull ParamCatalogKind = "FULL"
	// ParamCatalogMutableSetOnly 只是**可动态变更集**（只能回答「在不在这个集合里」的读数）。
	// 一判：在 / 不在这个集合里。**判不到拼错** —— 不在集合里既可能是写法错，
	// 也可能是一个只能改配置文件的参数，两者在没有全量表时不可区分。
	ParamCatalogMutableSetOnly ParamCatalogKind = "MUTABLE_SET_ONLY"
)

// ParamEvidence 是一次对账的证据。
//
// ★ 构造点只允许 4 处（领域 Adapter 的三个快照读函数 + 语言 Adapter 的
// ApplyConfiguration 返回点），由 param_reconcile_static_test.go 的静态守卫扫字面量。
// 理由：证据必须来自「本次操作已经在做的那个动作」；多一处构造点就多一条可能
// 编造证据的路径，而编造的证据会产出看起来理直气壮的错归因。
//
// 字段表（每个字段都必须写消费点 —— AGENTS.md「不许无消费者字段」）：
//
//	Requested     → 消费点：ReconcileDomainParams 逐键判定（sortedCopy 保证输出稳定）
//	Present       → 消费点：ReconcileDomainParams → domainFinding（单键状态判定）
//	Catalog       → 消费点：domainFinding 的 ABSENT 分支（决定「不存在」能不能说出口）
//	Observed      → 消费点：ReconcileDomainParams 首行的早退 + Report.Observed
//	ObservedScope → 消费点：domainFinding 的 ABSENT 分支（作用域未观测 ⇒ 先收紧到不可判）
//	Source        → 消费点：sourceName（只进文案，不参与判定）
//	StaticNotes   → 消费点：ReconcileDomainParams 的告警门控 + 逐键透传（见下方字段注释）
type ParamEvidence struct {
	// Requested 是候选要改的键（构造函数会排序，输出稳定）。
	Requested []string
	// Present 是真实集里每个键的状态（只填读到的键；缺失即 PresenceUnknown）。
	Present map[string]Presence
	// Catalog 是这次读数的形状（决定 ABSENT 意味着什么）。
	Catalog ParamCatalogKind
	// Observed 表示**这次证据是否足以判定**。
	//
	// false 的三种来源（都由产生方判断，理由必须写在产生方）：
	//   - 读数不带全貌（例如注入了只返回 map[string]string 的测试缝）；
	//   - 作用域未观测（不知道这个键该去哪一边的参数表里找）；
	//   - 读数本身不完整。
	//
	// ★ Observed=false ⇒ 本文件**不产生任何结论**，调用方回到今天的行为。
	Observed bool
	// ObservedScope 表示「这个键应该出现在哪张参数表里」是确定的。
	//
	// 领域侧的意义：领域读数对未知键有**默认作用域**（读数方自己的路由规则），所以一个属于 B 侧的参数被
	// 路由到 A 侧时无论如何都「找不到」。没有这个记账点就判「键不存在」，必然冤死候选。
	ObservedScope bool
	// Source 是读数来源的人读名称（只进文案，不参与判定）。
	Source string

	// StaticNotes 是「实验前是静态参数」的逐键告警文案，**由领域 Adapter 生成**，Core 只透传。
	//
	// 键存在 ⇒ 该参数实验前是静态的；值是该键的人读告警（**必须非空**）。
	//
	// 为什么文案在 Adapter 侧：它解释的是该产品自己的「静态参数」语义（是否需重启、
	// 能否回滚），Core 无从得知，也不该猜。给一个中立措辞同样是在 Core 里留
	// 「某个产品的一套解释」，第二个产品套上去就是错的。
	//
	// ★ 合并存放的理由：初稿用 StaticAtStart（判定）+ StaticWarnings（文案）两个字段，
	// 于是「声明了静态键却没给文案」在类型上可表达 —— 一个产品漏填，静态告警就
	// **静默消失**，没有任何东西报错。合并后该状态不可表达，只剩「值为空」一种
	// 无效输入，由 ReconcileDomainParams 的契约校验统一拦下（返回 error，不静默）。
	//
	// ★ 这不参与「能不能改」的判定（§1.3 / §7-8）：键在不在本表里只决定
	// 「要不要出这份告警」。真机证明这类参数改得动、值真的变，用它判「不可改」
	// 会把合法候选静默拒掉（比死码严重：它生产错误结论）。
	//
	// 消费点：ReconcileDomainParams —— 按「已观测 + 属于请求键 + finding.Confirmed +
	// 键在 StaticNotes 中」四条门控，把文案按请求键顺序追加到 ParamReconcileReport.Warnings。
	StaticNotes map[string][]string
}

// ParamFinding 是一个键的对账结论。
//
// ★ Confirmed 与 Code 的分工是刻意的：Confirmed=true 时 Code 必须为零值。
// 不用「码为零即确认」是因为零值 SkipCause 的语义是「不知道」—— 让它同时表示
// 「确认无误」会重演本项目反复在杀的那类「零值兼两义」。
type ParamFinding struct {
	// Key 是被判定的参数名。
	Key string
	// Confirmed 表示这个键已确认可用（存在且可变更）。
	Confirmed bool
	// Code 是未确认时的原因码（Confirmed=true 时为零值）。
	Code SkipCause
	// Detail 是逐键明细（进 Reason，人读）。
	Detail string
}

// ParamReconcileReport 是一次对账的结果。
type ParamReconcileReport struct {
	// Observed 与证据一致：false 表示本次**没有**产生结论。
	Observed bool
	// Findings 是逐键结论（按 Key 排序，输出稳定）。
	Findings []ParamFinding
	// Warnings 是「有证据但不足以判定」的说明（人读，进事件/日志）。
	Warnings []string
}

// Unconfirmed 返回未被确认的结论（顺序稳定）。
func (r ParamReconcileReport) Unconfirmed() []ParamFinding {
	out := make([]ParamFinding, 0, len(r.Findings))
	for _, f := range r.Findings {
		if !f.Confirmed {
			out = append(out, f)
		}
	}
	return out
}

// AllConfirmed 报告「有结论且每个键都确认了」。
//
// Observed=false 时返回 false —— 「没有结论」不等于「一切正常」。
func (r ParamReconcileReport) AllConfirmed() bool {
	if !r.Observed || len(r.Findings) == 0 {
		return false
	}
	return len(r.Unconfirmed()) == 0
}

// paramCausePrecedence 是「多个键各有结论时挂哪个码」的固定顺序。
//
// 顺序按**可执行性**排：先说读者立刻能动手的那件事。
//
//	PARAM_KEY_NOT_FOUND   改候选（拼写/版本）—— 用户自己能修
//	PARAM_NOT_CHANGEABLE  对账搜索空间/声明 —— 要人核对
//	SNAPSHOT_KEY_MISSING  不可判 —— 只能看原文
//
// 其余码不会出现在本文件的结论里（本文件只产出这四个之一）。
func paramCausePrecedence(c SkipCause) int {
	switch c {
	case SkipCauseCandidateParamRejected, SkipCauseParamKeyNotFound:
		return 0
	case SkipCauseParamNotInChangeableSet, SkipCauseParamAcceptedButIgnored:
		return 1
	case SkipCauseSnapshotKeyMissing:
		return 2
	default:
		return 3
	}
}

// Cause 返回应挂到这次失败上的码（按固定优先级）。
//
// ok=false 表示「没有可归因的结论」：全部确认，或本次未观测。
// 这两种情形调用方处理方式不同（前者继续，后者回到今天的行为），所以必须能分开：
// 用 AllConfirmed() / Observed 判断，**不要**拿本函数的 ok 兼作两义。
func (r ParamReconcileReport) Cause() (SkipCause, bool) {
	bad := r.Unconfirmed()
	if len(bad) == 0 {
		return SkipCauseUnclassified, false
	}
	best := bad[0].Code
	for _, f := range bad[1:] {
		if paramCausePrecedence(f.Code) < paramCausePrecedence(best) {
			best = f.Code
		}
	}
	return best, true
}

// Details 把未确认的逐键明细合成一句（进 Result.Error / SkipRecord.Reason）。
func (r ParamReconcileReport) Details() string {
	bad := r.Unconfirmed()
	if len(bad) == 0 {
		return ""
	}
	parts := make([]string, 0, len(bad))
	for _, f := range bad {
		parts = append(parts, f.Detail)
	}
	return strings.Join(parts, "；")
}

// ReconcileDomainParams 按判据树判定领域侧的参数对账（顺序固定，不允许重排）。
//
//	!Observed                                  ⇒ 不产生结论
//	PRESENT / MUTABLE                          ⇒ 放行、不下结论（实验前是静态参数时附领域提供的告警）
//	ABSENT && !ObservedScope                   ⇒ SNAPSHOT_KEY_MISSING（作用域未观测，不可判）
//	ABSENT && 读数只是可变集                   ⇒ PARAM_NOT_IN_CHANGEABLE_SET（判不到拼错，不猜）
//	ABSENT && 全量表                           ⇒ PARAM_KEY_NOT_FOUND（首次有依据怪候选）
//	UNKNOWN                                    ⇒ SNAPSHOT_KEY_MISSING
//
// ★ 没有「存在但不可变更」这一支：已有实测反例证明，不能仅凭读数里的可变性标记
// 就判候选「不可改」—— 那个标记是**当前状态**，不是**能力约束**（§1.3）。
// 把状态当能力会把「其实改得动」的合法候选静默拒掉，那比死码严重：死码不产生结论，它会生产错误结论。
//
// ⚠️ 不要把这条实测反例扩大成「**任何**参数都能就地变更」的普遍结论：
// 它只证明「存在『标记说不可变、实际照样改得动』的参数」这一种情形，
// 因此 Core 的正确做法是**不据此判定**，而不是断言反方向。
//
// 顺序理由：`dependency_reconcile.go` 的教训 —— 两个判定各自顺序固定，不要靠标志位
// 互相覆盖。这里每个分支的判据互斥，顺序只决定「谁先说」，因此必须写死。
//
// # 证据契约（第二个返回值）
//
// 满足四条门控（已观测 + 属于请求键 + finding.Confirmed + 键在 StaticNotes 中）的
// 静态键，**必须**带着非空、且每条非空白的告警文案；否则返回 error 并**点名缺哪个键**。
//
// 为什么是 error 而不是「静默跳过」：漏填的后果是「静态告警消失」，报告里只是少了两句
// 话，没有任何东西看起来不对 —— 而这份告警恰恰是「这次成功可能不算数」的唯一提示。
// 把缺陷变成异常，才能让第一个接入的产品自己先炸，而不是让测量的读者在错误的前提下
// 下结论。
//
// ★ 契约错误时**不返回半份报告**（返回零值那份，Warnings 为空）：半份报告比没有更危险 ——
// 它的 Findings 是全的，AllConfirmed() 可能为 true，调用方会当成完整结论用。
//
// ★ Core 不规定「必须几条」：条数与措辞都是产品的语义，由领域 Adapter 自己在测试里守。
func ReconcileDomainParams(ev ParamEvidence) (ParamReconcileReport, error) {
	rep := ParamReconcileReport{Observed: ev.Observed}
	if !ev.Observed {
		rep.Warnings = append(rep.Warnings,
			fmt.Sprintf("本次读数（%s）不带全貌，无法判定这些参数是否可改：%s；按「不可判」处理",
				sourceName(ev.Source), strings.Join(sortedCopy(ev.Requested), "、")))
		return rep, nil
	}
	for _, key := range sortedCopy(ev.Requested) {
		presence, ok := ev.Present[key]
		if !ok {
			presence = PresenceUnknown
		}
		finding := domainFinding(key, presence, ev)
		rep.Findings = append(rep.Findings, finding)
		// 告警只挂在**放行**的键上：判不通过时它根本不会被应用，告警没有意义，
		// 反而会让读者以为「应用了但可能没生效」。
		//
		// ★ 四条门控缺一不可：已观测（上面已早退）+ 属于请求键（本循环的取值域）
		// + finding.Confirmed（本行）+ 键在 StaticNotes 中（本行）。
		// 文案来自 ev.StaticNotes —— Core 只透传，不生成、不兜底、不改写。
		if !finding.Confirmed {
			continue
		}
		notes, isStatic := ev.StaticNotes[key]
		if !isStatic {
			continue
		}
		if err := checkStaticNotes(ev.Source, key, notes); err != nil {
			return ParamReconcileReport{}, err
		}
		rep.Warnings = append(rep.Warnings, notes...)
	}
	return rep, nil
}

// checkStaticNotes 校验领域提供的静态参数告警文案（证据契约的一部分）。
//
// 两个判据都必要：空切片是「忘了填」，空白字符串是「填了但等于没填」——
// 后者更难发现（报告里会出现一个空行），所以一并拦。
func checkStaticNotes(source, key string, notes []string) error {
	if len(notes) == 0 {
		return fmt.Errorf("参数证据契约错误：%s 把参数 %s 记为「实验前是静态」，却没有提供任何告警文案（StaticNotes 的值必须非空）；"+
			"静态告警不能静默消失 —— 请在该产品的 Adapter 里补文案", sourceName(source), key)
	}
	for i, note := range notes {
		if strings.TrimSpace(note) == "" {
			return fmt.Errorf("参数证据契约错误：%s 为参数 %s 提供的第 %d 条静态告警是空白（StaticNotes 的每一条都必须非空白）："+
				"空白告警等于没有告警", sourceName(source), key, i+1)
		}
	}
	return nil
}

// ParamEvidenceContractError 把证据契约错误翻译成**人读的失败文案**（领域 Adapter 调用点共用）。
//
// 为什么单独成型：各领域 Adapter 的每一处证据构造点都必须用同一句话，
// 否则同一个缺陷在不同产品里听起来是三件不同的事。
//
// 处置：这是**平台自己的接线缺口**（Adapter 声明了事实却没给文案），不是候选的问题，
// 调用方应挂 SkipCausePlatformWiring —— 重试与换候选都无效，只能改代码。
func ParamEvidenceContractError(err error) string {
	return fmt.Sprintf("参数对账的证据不完整，本次未应用任何变更（集群未改动）：%v", err)
}

// domainFinding 是判据树的单键实现（顺序即语义）。
func domainFinding(key string, presence Presence, ev ParamEvidence) ParamFinding {
	switch presence {
	case PresenceMutable, PresencePresent:
		// 存在 ⇒ 今天也会应用（可变性未知的读数不阻断，把「能不能改」留给下发结果）。
		return ParamFinding{Key: key, Confirmed: true}
	case PresenceAbsent:
		// ★ 顺序：先问「作用域观测到了吗」，再问「这次读数是什么形状」。
		//
		// 理由：ObservedScope=false 表示「这个键该去哪张参数表里找都不知道」。
		// 那种情况下，即便读数是「只有可变集」，我们也不能断言「它不在集合里」——
		// 我们可能根本查错了表。先收紧到「不可判」，比给一个看起来有依据的错结论安全。
		if !ev.ObservedScope {
			return ParamFinding{
				Key:  key,
				Code: SkipCauseSnapshotKeyMissing,
				Detail: fmt.Sprintf("参数 %s 在 %s 里读不到，但该键应去哪一侧的参数表里找**没有观测到**：不可判（不是「键不存在」）",
					key, sourceName(ev.Source)),
			}
		}
		if ev.Catalog == ParamCatalogMutableSetOnly {
			// 读数只是「可动态变更集」⇒ 不在里面既可能是写法错，也可能是只能改配置文件的参数。
			// **不猜**：如实说「不在这个集合里」，处置是对账。
			//
			// 码名刻意陈述**观测事实**（不在可变集内）而不是推断的原因（不可变更）：
			// 可变集读数读不出「存在但改不动」。同一句话在全量表上甚至是错的
			// （真机：静态参数也改得动），所以推断性的码名在这里会误导。
			return ParamFinding{
				Key:  key,
				Code: SkipCauseParamNotInChangeableSet,
				Detail: fmt.Sprintf("参数 %s 不在 %s 的可动态变更集里（该读数是可变集而不是全量参数表，无法区分「写法错」与「只能改配置文件」）",
					key, sourceName(ev.Source)),
			}
		}
		return ParamFinding{
			Key:  key,
			Code: SkipCauseParamKeyNotFound,
			Detail: fmt.Sprintf("参数 %s 不在 %s 的全量参数表里（读数支持判定「不存在」：拼写或版本不符）",
				key, sourceName(ev.Source)),
		}
	default:
		return ParamFinding{
			Key:    key,
			Code:   SkipCauseSnapshotKeyMissing,
			Detail: fmt.Sprintf("参数 %s 在 %s 里的状态未知：不可判", key, sourceName(ev.Source)),
		}
	}
}

// InjectionReport 是「本次 apply 之后，适配器在运行路径上真正会消费哪些配置键」的自报。
//
// ★ 这是**行为自报**，不是第四份声明：它由注入路径那段代码自己枚举（与注入共用同一份
// 表/同一段代码），所以不存在「声明说会注入、代码其实不注入」的漂移源。
//
// Reported=false 表示适配器没有自报能力：调用方**不许**把它当成「一个都没注入」。
// 空 Keys + Reported=true 才是「确实一个都没注入」。
type InjectionReport struct {
	Reported bool     `json:"reported"`
	Keys     []string `json:"keys,omitempty"`
}

// ReportedInjection 构造一份「已自报」的注入清单。
func ReportedInjection(keys []string) InjectionReport {
	return InjectionReport{Reported: true, Keys: sortedCopy(keys)}
}

// Covers 返回 requested 里**没有**出现在注入清单里的键（顺序稳定）。
//
// 未自报时返回 nil：没有证据就不产生差集（绝不把「没报」当成「一个都没注入」）。
func (r InjectionReport) Covers(requested []string) []string {
	if !r.Reported {
		return nil
	}
	injected := make(map[string]struct{}, len(r.Keys))
	for _, k := range r.Keys {
		injected[k] = struct{}{}
	}
	missing := make([]string, 0, len(requested))
	for _, k := range requested {
		if _, ok := injected[k]; !ok {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	return missing
}

// ReconcileInjectedParams 判定语言侧的注入自报（判据树，顺序固定）。
//
//	未自报                                        ⇒ 不产生结论（与今天完全一致）
//	requested ⊄ injected                          ⇒ PARAM_ACCEPTED_BUT_IGNORED（差集逐键一条）
//	requested ⊆ injected                          ⇒ 确认
//
// 这一格今天**完全不可见**：白名单放行、注入表里没有、程序用默认值跑、apply 报 SUCCESS。
// 那正是 N46 的原始缺陷形态，只是发生在键级而不是拼写级。
func ReconcileInjectedParams(requested []string, injected InjectionReport, source string) ParamReconcileReport {
	rep := ParamReconcileReport{Observed: injected.Reported}
	if !injected.Reported {
		rep.Warnings = append(rep.Warnings,
			fmt.Sprintf("%s 未自报注入清单，无法判定这些键是否真的被注入：%s；按「不可判」处理",
				sourceName(source), strings.Join(sortedCopy(requested), "、")))
		return rep
	}
	missing := make(map[string]struct{}, len(requested))
	for _, k := range injected.Covers(requested) {
		missing[k] = struct{}{}
	}
	for _, key := range sortedCopy(requested) {
		if _, bad := missing[key]; bad {
			rep.Findings = append(rep.Findings, ParamFinding{
				Key:  key,
				Code: SkipCauseParamAcceptedButIgnored,
				Detail: fmt.Sprintf("参数 %s 通过了声明校验，但 %s 的注入路径不会消费它（声明说可以调，实际注入时被静默跳过）",
					key, sourceName(source)),
			})
			continue
		}
		rep.Findings = append(rep.Findings, ParamFinding{Key: key, Confirmed: true})
	}
	return rep
}

// sourceName 是读数来源的空值兜底（文案里不能出现空括号）。
func sourceName(s string) string {
	if strings.TrimSpace(s) == "" {
		return "本次读数"
	}
	return s
}
