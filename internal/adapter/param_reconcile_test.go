package adapter

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// 本文件是 N45-d T01 的验收：**判据树**逐格对表。
//
// 为什么逐格写而不是「跑几个例子」：判据树的价值全在**边界**上 ——
// 「ABSENT 但作用域没观测」与「ABSENT 且作用域已知」必须落到不同的码，
// 一旦有人把顺序调换或把两个条件合并，只有逐格断言才会红。
//
// 另外三条结构性约束也在本文件里：
//
//	TestParamFindingCannotEncodeTwoMeanings —— Confirmed 与 Code 不共用零值语义
//	TestReconcileUnobservedProducesNoConclusion —— 未观测 ⇒ 不产生结论（回到今天）
//	TestReconcileInjectionReportDistinguishesNotReported —— 「没自报」≠「一个都没注入」

// evidence 是构造证据的助手（把「键 → 状态」写成表，读起来与判据树一一对应）。
func evidence(catalog ParamCatalogKind, observed, observedScope bool, present map[string]Presence, requested ...string) ParamEvidence {
	return ParamEvidence{
		Requested:     requested,
		Present:       present,
		Catalog:       catalog,
		Observed:      observed,
		ObservedScope: observedScope,
		Source:        "测试读数",
	}
}

// TestReconcileDomainParamsTable 逐格钉住领域侧判据树。
//
// ★ 表里**没有**「存在但不可变更」这一格，因为真机实测把它删掉了（§1.3）：
// 真机实测：「就地变更」命令对 IsMutable=false 的参数照样成功、值真的变，
// 连 IsMutable 都被翻成 true。若还留那一格，产物就是「把会成功的候选静默拒掉」。
func TestReconcileDomainParamsTable(t *testing.T) {
	cases := []struct {
		name     string
		ev       ParamEvidence
		wantCode SkipCause
		wantOK   bool // 是否产生了「未确认」结论
	}{
		{
			name:     "全量表：存在 ⇒ 确认（能不能改交给下发结果）",
			ev:       evidence(ParamCatalogFull, true, true, map[string]Presence{"k": PresencePresent}, "k"),
			wantOK:   false,
			wantCode: SkipCauseUnclassified,
		},
		{
			name:     "存在且读数本身是可变集 ⇒ 确认",
			ev:       evidence(ParamCatalogMutableSetOnly, true, true, map[string]Presence{"k": PresenceMutable}, "k"),
			wantOK:   false,
			wantCode: SkipCauseUnclassified,
		},
		{
			name: "全量表：没有 + 作用域已知 ⇒ PARAM_KEY_NOT_FOUND",
			ev: evidence(ParamCatalogFull, true, true,
				map[string]Presence{"k": PresenceAbsent}, "k"),
			wantCode: SkipCauseParamKeyNotFound,
			wantOK:   true,
		},
		{
			name: "全量表：没有但作用域未观测 ⇒ 不可判（不许怪候选）",
			ev: evidence(ParamCatalogFull, true, false,
				map[string]Presence{"k": PresenceAbsent}, "k"),
			wantCode: SkipCauseSnapshotKeyMissing,
			wantOK:   true,
		},
		{
			name: "可变集读数：不在可变集里 ⇒ PARAM_NOT_IN_CHANGEABLE_SET（判不到拼错，不猜）",
			ev: evidence(ParamCatalogMutableSetOnly, true, true,
				map[string]Presence{"k": PresenceAbsent}, "k"),
			wantCode: SkipCauseParamNotInChangeableSet,
			wantOK:   true,
		},
		{
			name: "可变集读数：不在可变集里且作用域未观测 ⇒ 仍不可判（先收紧）",
			ev: evidence(ParamCatalogMutableSetOnly, true, false,
				map[string]Presence{"k": PresenceAbsent}, "k"),
			wantCode: SkipCauseSnapshotKeyMissing,
			wantOK:   true,
		},
		{
			// ★ 关键的一格：Present 里**没有**这个键 = PresenceUnknown（不知道），
			// 不是 PresenceAbsent（判过了，不存在）。把两者混成一个零值，
			// 「读数不全」就会被读成「键不存在」⇒ 冤死候选。
			name:     "状态未知（Present 里没有这个键）⇒ 不可判",
			ev:       evidence(ParamCatalogFull, true, true, map[string]Presence{}, "k"),
			wantCode: SkipCauseSnapshotKeyMissing,
			wantOK:   true,
		},
	}
	for _, tc := range cases {
		rep := ReconcileDomainParams(tc.ev)
		code, ok := rep.Cause()
		if ok != tc.wantOK {
			t.Fatalf("%s：是否产生结论不对（got ok=%v，want %v；findings=%+v）", tc.name, ok, tc.wantOK, rep.Findings)
		}
		if ok && code != tc.wantCode {
			t.Fatalf("%s：码不对，got %q want %q（findings=%+v）", tc.name, code, tc.wantCode, rep.Findings)
		}
		if tc.wantOK && rep.AllConfirmed() {
			t.Fatalf("%s：有未确认结论时 AllConfirmed 必须为 false", tc.name)
		}
	}
}

// staticWarnFixture 是 Core **完全不解释**的「领域文案」夹具（P1a-fix1）。
//
// ★ 刻意与任何真实产品的文案毫无关系，且刻意是 3 条（真实领域侧今天给 2 条）：
//   - 与真实文案无关 ⇒ 证明 Core 不解析、不改写、不依赖具体措辞；
//   - 条数与真实值不同 ⇒ 证明 Core 里没有「应该是两条」这个隐含假设。
//
// 若将来有人在 Core 里重新拼文案（把产品语义搬回来），这些字符串就会消失或走样 ⇒ 断言红。
func staticWarnFixture() []string {
	return []string{"领域告警甲", "领域告警乙", "领域告警丙"}
}

// TestStaticParamNeverBlocksButWarns 是 §1.3 的核心守门。
//
// 实验前是静态参数**不得**影响放行 —— 这一位只用来出告警；
// 而告警文案的所有者是**领域 Adapter**（解释的是该产品自己的静态参数语义），
// Core 只做逐字透传。所以本用例断言的是「完整透传」：数量、顺序、全文三者都比。
func TestStaticParamNeverBlocksButWarns(t *testing.T) {
	want := staticWarnFixture()
	ev := evidence(ParamCatalogFull, true, true, map[string]Presence{"k": PresencePresent}, "k")
	ev.StaticAtStart = []string{"k"}
	ev.StaticWarnings = map[string][]string{"k": want}

	rep := ReconcileDomainParams(ev)
	if code, ok := rep.Cause(); ok {
		t.Fatalf("实验前静态**不得**产生拒绝结论（真机证明这类参数改得动），实际 %q", code)
	}
	if !rep.AllConfirmed() {
		t.Fatalf("静态参数必须被放行，实际 findings=%+v", rep.Findings)
	}
	if len(rep.Warnings) != len(want) {
		t.Fatalf("告警必须与领域提供的一致：期望 %d 条，实际 %d 条：%v", len(want), len(rep.Warnings), rep.Warnings)
	}
	// ★ 全文 + 顺序 + 数量一起比：Core 里只要还有一处改写/拼接/重排，这里就红。
	// （比改前的「Contains 一条关键短语」更强，不是削弱。）
	if !reflect.DeepEqual(rep.Warnings, want) {
		t.Fatalf("Core 必须**逐字**透传领域文案（不改写、不重排）：\n got=%v\nwant=%v", rep.Warnings, want)
	}
	// 告警不是码：码表里不得因此多出任何东西。
	if !rep.AllConfirmed() && len(rep.Unconfirmed()) != 0 {
		t.Fatal("告警不得伪装成未确认结论")
	}
}

// TestStaticWarnOnlyOnReleasedKeys 断言告警只挂在**放行**的键上。
//
// 判不通过的键根本不会被应用，对它出「可能没生效」的告警会让读者以为
// 「应用了但可能没生效」，方向指反。
//
// ★ 夹具**必须真的提供文案**：不提供时「没有告警」既可解释为「门控生效」，
// 也可解释为「输入本来就是空的」—— 那样这条用例是假通过。
func TestStaticWarnOnlyOnReleasedKeys(t *testing.T) {
	ev := evidence(ParamCatalogFull, true, true, map[string]Presence{"k": PresenceAbsent}, "k")
	ev.StaticAtStart = []string{"k"}
	ev.StaticWarnings = map[string][]string{"k": {"领域告警甲"}}
	rep := ReconcileDomainParams(ev)
	if len(rep.Warnings) != 0 {
		t.Fatalf("判不通过的键不得产出「可能没生效」的告警，实际 %v", rep.Warnings)
	}
	if code, ok := rep.Cause(); !ok || code != SkipCauseParamKeyNotFound {
		t.Fatalf("缺键应仍落 PARAM_KEY_NOT_FOUND，实际 (%q,%v)", code, ok)
	}
}

// TestStaticWarningsGatedByDomainGates 逐条钉住四条门控与「不设默认文案」。
//
// 四条门控（缺一不可）：已观测、属于请求键、finding.Confirmed、在 StaticAtStart 中。
// 另加两条零值纪律：本字段为 nil ⇒ 不造告警；缺某个键 ⇒ 那个键不造告警。
//
// 为什么逐条写：门控是「省略一句文案」的判定，合并条件后仍然会绿 —— 只有逐条
// 把「提供但不该透传」的输入喂进去，才会暴露某一个门被删掉。
func TestStaticWarningsGatedByDomainGates(t *testing.T) {
	t.Run("本字段为 nil ⇒ 不造告警", func(t *testing.T) {
		ev := evidence(ParamCatalogFull, true, true, map[string]Presence{"k": PresencePresent}, "k")
		ev.StaticAtStart = []string{"k"}
		ev.StaticWarnings = nil
		rep := ReconcileDomainParams(ev)
		if len(rep.Warnings) != 0 {
			t.Fatalf("领域未提供文案时 Core 不得自己造告警（否则就是在猜产品语义），实际 %v", rep.Warnings)
		}
		if !rep.AllConfirmed() {
			t.Fatalf("没有告警不影响放行，实际 findings=%+v", rep.Findings)
		}
	})

	t.Run("缺某个键 ⇒ 那个键不造告警", func(t *testing.T) {
		ev := evidence(ParamCatalogFull, true, true,
			map[string]Presence{"a": PresencePresent, "b": PresencePresent}, "a", "b")
		ev.StaticAtStart = []string{"a", "b"}
		ev.StaticWarnings = map[string][]string{"a": {"领域告警甲"}}
		rep := ReconcileDomainParams(ev)
		if !reflect.DeepEqual(rep.Warnings, []string{"领域告警甲"}) {
			t.Fatalf("只有提供了文案的键才出告警（b 无文案 ⇒ 不出），实际 %v", rep.Warnings)
		}
	})

	t.Run("finding 未确认 ⇒ 不透传", func(t *testing.T) {
		ev := evidence(ParamCatalogFull, true, true, map[string]Presence{"k": PresenceAbsent}, "k")
		ev.StaticAtStart = []string{"k"}
		ev.StaticWarnings = map[string][]string{"k": {"领域告警甲"}}
		rep := ReconcileDomainParams(ev)
		if len(rep.Warnings) != 0 {
			t.Fatalf("未确认的键不会被应用，不得出「应用了但可能没生效」的告警，实际 %v", rep.Warnings)
		}
	})

	t.Run("键不在 StaticAtStart ⇒ 不透传", func(t *testing.T) {
		ev := evidence(ParamCatalogFull, true, true, map[string]Presence{"k": PresencePresent}, "k")
		ev.StaticAtStart = nil // 领域没说它是静态
		ev.StaticWarnings = map[string][]string{"k": {"领域告警甲"}}
		rep := ReconcileDomainParams(ev)
		if len(rep.Warnings) != 0 {
			t.Fatalf("不在 StaticAtStart 里的键不得出静态告警（门控位与文案必须一致），实际 %v", rep.Warnings)
		}
	})

	t.Run("键不是请求键 ⇒ 不透传", func(t *testing.T) {
		ev := evidence(ParamCatalogFull, true, true, map[string]Presence{"k": PresencePresent}, "k")
		ev.StaticAtStart = []string{"k", "other"}
		ev.StaticWarnings = map[string][]string{
			"k":     {"领域告警甲"},
			"other": {"不该出现的告警：other 不在请求键里"},
		}
		rep := ReconcileDomainParams(ev)
		if !reflect.DeepEqual(rep.Warnings, []string{"领域告警甲"}) {
			t.Fatalf("只有请求键的文案才透传（取值域就是 ev.Requested），实际 %v", rep.Warnings)
		}
	})

	t.Run("多键 ⇒ 按请求键顺序拼接，每键保留自己的顺序", func(t *testing.T) {
		ev := evidence(ParamCatalogFull, true, true,
			map[string]Presence{"z": PresencePresent, "a": PresencePresent}, "z", "a")
		ev.StaticAtStart = []string{"z", "a"}
		ev.StaticWarnings = map[string][]string{
			"z": {"z-甲", "z-乙"},
			"a": {"a-甲"},
		}
		rep := ReconcileDomainParams(ev)
		// sortedCopy(Requested) ⇒ a 在 z 前；每键内部顺序与领域提供的一致。
		want := []string{"a-甲", "z-甲", "z-乙"}
		if !reflect.DeepEqual(rep.Warnings, want) {
			t.Fatalf("告警顺序应「按请求键排序 + 每键内部保序」，\n got=%v\nwant=%v", rep.Warnings, want)
		}
	})
}

// TestReconcileUnobservedProducesNoConclusion 断言「未观测 ⇒ 回到今天」。
//
// 这是四道防线里的第二道：能力缺失时的后果必须是**回到今天的行为**，
// 不是换一个结论。所以 Observed=false 时 Findings 必须为空、Cause 必须 ok=false。
func TestReconcileUnobservedProducesNoConclusion(t *testing.T) {
	rep := ReconcileDomainParams(evidence(ParamCatalogFull, false, true,
		map[string]Presence{}, "k"))
	if rep.Observed {
		t.Fatal("证据未观测时 Report.Observed 必须为 false")
	}
	if len(rep.Findings) != 0 {
		t.Fatalf("未观测不得产生结论，实际 %+v", rep.Findings)
	}
	if code, ok := rep.Cause(); ok {
		t.Fatalf("未观测不得给出码，实际 %q", code)
	}
	if rep.AllConfirmed() {
		t.Fatal("未观测不是「一切正常」：AllConfirmed 必须为 false")
	}
	if len(rep.Warnings) == 0 {
		t.Fatal("未观测必须留下一条说明（否则「不可判」与「没跑」不可区分）")
	}
}

// TestReconcileDomainMultiKeyPrecedence 断言多键时的码优先级固定且可执行性优先。
//
// 候选一次改多个键时，报告里只挂得下一个码。优先级按**读者能不能立刻动手**排：
// 键不存在（改候选）> 不在可变集（对账）> 不可判。逐个明细都在 Details() 里，不丢证据。
func TestReconcileDomainMultiKeyPrecedence(t *testing.T) {
	rep := ReconcileDomainParams(ParamEvidence{
		Requested: []string{"a_absent", "b_unknown"},
		Present: map[string]Presence{
			"a_absent": PresenceAbsent,
		},
		Catalog:       ParamCatalogFull,
		Observed:      true,
		ObservedScope: true,
		Source:        "测试读数",
	})
	code, ok := rep.Cause()
	if !ok || code != SkipCauseParamKeyNotFound {
		t.Fatalf("最可执行的是「键不存在」，应挂 PARAM_KEY_NOT_FOUND，实际 (%q,%v)", code, ok)
	}
	details := rep.Details()
	for _, key := range []string{"a_absent", "b_unknown"} {
		if !strings.Contains(details, key) {
			t.Fatalf("Details 必须逐键点名（不丢证据），缺 %s：%s", key, details)
		}
	}
	if len(rep.Unconfirmed()) != 2 {
		t.Fatalf("两个键都未确认，实际 %d 个", len(rep.Unconfirmed()))
	}

	// 可变集读数侧：不在可变集（对账）优先于「不可判」。
	rep2 := ReconcileDomainParams(ParamEvidence{
		Requested:     []string{"a_absent", "b_unknown"},
		Present:       map[string]Presence{"a_absent": PresenceAbsent},
		Catalog:       ParamCatalogMutableSetOnly,
		Observed:      true,
		ObservedScope: true,
		Source:        "测试读数",
	})
	if code, ok := rep2.Cause(); !ok || code != SkipCauseParamNotInChangeableSet {
		t.Fatalf("可变集读数里缺键应优先落 PARAM_NOT_IN_CHANGEABLE_SET，实际 (%q,%v)", code, ok)
	}
}

// TestReconcileDomainSortedOutput 断言输出顺序稳定（同一份证据两次结果逐字节一致）。
func TestReconcileDomainSortedOutput(t *testing.T) {
	ev := evidence(ParamCatalogFull, true, true,
		map[string]Presence{}, "z_key", "a_key", "m_key")
	first := ReconcileDomainParams(ev).Details()
	ev.Requested = []string{"m_key", "z_key", "a_key"} // 换个入参顺序
	if second := ReconcileDomainParams(ev).Details(); first != second {
		t.Fatalf("输出必须与入参顺序无关：\n%s\n%s", first, second)
	}
}

// TestParamFindingCannotEncodeTwoMeanings 断言 Confirmed 与 Code 不共用零值语义。
//
// 若哪天有人把 Confirmed 去掉、改成「Code 为零即确认」，那么「未归因（不知道）」与
// 「确认无误」会再次不可区分 —— 这正是本项目反复在杀的那类「零值兼两义」。
func TestParamFindingCannotEncodeTwoMeanings(t *testing.T) {
	confirmed := ParamFinding{Key: "k", Confirmed: true}
	if confirmed.Code != SkipCauseUnclassified {
		t.Fatalf("确认的键不得同时携带码（got %q）：两者都填就是自相矛盾", confirmed.Code)
	}
	// 反向：未确认必须有码，且码是**已知**取值（防止有人填一个没登记的字符串）。
	rep := ReconcileDomainParams(evidence(ParamCatalogMutableSetOnly, true, true,
		map[string]Presence{"k": PresenceAbsent}, "k"))
	un := rep.Unconfirmed()
	if len(un) != 1 {
		t.Fatalf("应有 1 条未确认结论，实际 %+v", rep.Findings)
	}
	if !un[0].Code.Known() {
		t.Fatalf("未确认结论的码必须是登记过的取值，实际 %q", un[0].Code)
	}
	if un[0].Detail == "" {
		t.Fatal("未确认结论必须带逐键明细（报告里唯一的定位线索）")
	}
}

// ---- 语言侧：注入自报 ----

// TestReconcileInjectedParamsTable 逐格钉住语言侧判据树。
func TestReconcileInjectedParamsTable(t *testing.T) {
	// ① 未自报 ⇒ 不产生结论（与今天完全一致）。
	rep := ReconcileInjectedParams([]string{"workers", "gc_threads"}, InjectionReport{}, "go-adapter")
	if rep.Observed {
		t.Fatal("未自报时 Observed 必须为 false")
	}
	if code, ok := rep.Cause(); ok {
		t.Fatalf("未自报不得给出码（否则「没报」被当成「一个都没注入」），实际 %q", code)
	}
	if len(rep.Warnings) == 0 {
		t.Fatal("未自报必须留下说明")
	}

	// ② requested ⊆ injected ⇒ 全部确认。
	rep = ReconcileInjectedParams([]string{"workers"}, ReportedInjection([]string{"workers", "buffer_size"}), "go-adapter")
	if !rep.AllConfirmed() {
		t.Fatalf("已注入的键应确认，实际 %+v", rep.Findings)
	}

	// ③ requested ⊄ injected ⇒ 差集逐键一条 PARAM_ACCEPTED_BUT_IGNORED。
	rep = ReconcileInjectedParams([]string{"workers", "gc_threads"}, ReportedInjection([]string{"workers"}), "go-adapter")
	un := rep.Unconfirmed()
	if len(un) != 1 || un[0].Key != "gc_threads" {
		t.Fatalf("差集应逐键一条，实际 %+v", rep.Findings)
	}
	if un[0].Code != SkipCauseParamAcceptedButIgnored {
		t.Fatalf("差集的码应为 PARAM_ACCEPTED_BUT_IGNORED，实际 %q", un[0].Code)
	}
	if !strings.Contains(un[0].Detail, "gc_threads") || !strings.Contains(un[0].Detail, "go-adapter") {
		t.Fatalf("明细必须点名参数与适配器：%s", un[0].Detail)
	}
}

// TestInjectionReportDistinguishesNotReported 断言「没自报」与「报了但是空」严格可分。
//
// ★ 这条是零值纪律的直接体现：把 Injected 写成裸 []string 时，两者都会退化成
// len==0，而结论完全相反（「不知道」vs「确实一个都没注入」）。
func TestInjectionReportDistinguishesNotReported(t *testing.T) {
	var notReported InjectionReport // 零值
	empty := ReportedInjection(nil)

	if notReported.Reported {
		t.Fatal("零值 InjectionReport 必须是「未自报」")
	}
	if !empty.Reported {
		t.Fatal("ReportedInjection(nil) 必须是「已自报，且一个都没注入」")
	}
	if got := notReported.Covers([]string{"workers"}); got != nil {
		t.Fatalf("未自报时不得计算差集（没有证据），实际 %v", got)
	}
	if got := empty.Covers([]string{"workers"}); len(got) != 1 {
		t.Fatalf("已自报且为空 ⇒ 请求的键全部没注入，实际 %v", got)
	}
}

// TestNewSuccessResultWithInjection 断言成功结果能携带自报清单。
func TestNewSuccessResultWithInjection(t *testing.T) {
	res := NewSuccessResultWithInjection("b", "a")
	if res.Status != StatusSuccess {
		t.Fatalf("状态应为 SUCCESS，实际 %q", res.Status)
	}
	if !res.Injected.Reported || len(res.Injected.Keys) != 2 {
		t.Fatalf("自报清单不对：%+v", res.Injected)
	}
	if res.Injected.Keys[0] != "a" || res.Injected.Keys[1] != "b" {
		t.Fatalf("自报清单应排序（输出稳定）：%v", res.Injected.Keys)
	}
	// 全新构造的 Result 默认是「未自报」（零值），不是「一个都没注入」。
	if NewSuccessResult().Injected.Reported {
		t.Fatal("未显式自报的结果不得被当成「自报了空清单」")
	}
}

// ---- 协议字段守卫（P1a-fix1）----

// TestParamEvidenceFieldSetIsFrozen 冻结 ParamEvidence 的字段集，并要求每个字段
// 在类型注释的字段表里写出**消费点**（写法对齐 worker/failure_facts_test.go）。
//
// # 为什么需要它
//
// `StaticWarnings` 是本轮新增的透传字段（文案的所有权从 Core 挪到领域 Adapter）。
// 这类「只透传」的字段最容易长出「有生产者、无消费者」的死字段 —— 本项目在 N36
// 已经栽过两次（Facts.Warnings / InsufficientWindows）。静态分析分不清「读」与「写」，
// 所以这里只做两件真能拦住人的事：
//
//  1. 字段集**冻结**：加字段必须先改本文件（改的时候就会读到上面这段）；
//  2. 每个字段名必须在 `param_reconcile.go` 的字段表里有一行 `名称 → 消费点：…`。
//
// # 守卫自己也要被变异证明
//
//   - 新增一个字段而不加消费点 ⇒ ① 字段数不匹配红；② 逐行断言红（补进 want 之后）；
//   - 删掉某个字段的 `→ 消费点：` 那一行 ⇒ 逐行断言红；
//   - 把标注**挪到相邻字段那一行** ⇒ 逐行断言红（窗口式匹配在这里会过关 —— 见 failure_facts_test.go 的 MN17）。
func TestParamEvidenceFieldSetIsFrozen(t *testing.T) {
	typ := reflect.TypeOf(ParamEvidence{})
	want := []string{
		"Requested", "Present", "Catalog", "Observed", "ObservedScope", "Source",
		"StaticAtStart", "StaticWarnings",
	}
	if typ.NumField() != len(want) {
		t.Fatalf("ParamEvidence 现有 %d 个字段，期望 %d 个：**加字段前请先回答「它的消费点在哪」**，\n"+
			"并在 param_reconcile.go 的字段表里写出 `名称 → 消费点：…`（写不出就不许加 —— N36 的两次事故都源于此）；"+
			"同时把本测试的表补上", typ.NumField(), len(want))
	}
	blob, err := os.ReadFile("param_reconcile.go")
	if err != nil {
		t.Fatalf("读取 param_reconcile.go 失败: %v", err)
	}
	src := string(blob)
	for _, name := range want {
		if _, ok := typ.FieldByName(name); !ok {
			t.Fatalf("字段 %s 不见了（字段集应与本测试一致）", name)
		}
		// ★ 只看**这一行**：字段表在类型注释里（每行以 `//` 开头），而结构体里的
		// 声明行也以字段名开头 —— 必须要求「这一行同时有 → 消费点：」，
		// 否则声明行会被当成字段表（failure_facts_test.go 第一版正是这样误判的）。
		found := false
		for _, candidate := range strings.Split(src, "\n") {
			line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(candidate), "//"))
			if !strings.HasPrefix(line, name) {
				continue
			}
			if strings.Contains(line, "→ 消费点：") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("字段 %s 在类型注释的字段表里没有 `名称 → 消费点：…` 这一行：\n"+
				"写不出消费点的字段不许加（N36 里 Facts.Warnings 与 InsufficientWindows 都栽在这里）", name)
		}
	}
}
