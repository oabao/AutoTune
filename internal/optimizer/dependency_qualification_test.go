package optimizer

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件守「依赖资格码」的登记与语义（P1-3 T02）。
//
// # 为什么这个包里的登记必须显式到「逐个码断言」
//
// `IsDisqualifying` 对**未登记**的码默认返回 true（qualification.go 的默认分支）。
// 这个默认方向是对的（宁可多判，也不要把未核对的数据放进结论），但它带来一个
// 静默失效：
//
//	表示「有保留但数据可用」的码漏登记 ⇒ 静默变成剥夺
//	  ⇒ 用户看到「候选没进 Pareto」却没有任何人能说清为什么，
//	    测试也不会红（默认值恰好替它兜住了错误答案的方向）。
//
// 因此下面两条缺一不可：
//  1. 逐个断言 `IsDisqualifying` 的取值（钉语义）；
//  2. 直接断言 map 里有这四个键（钉「显式登记」这件事本身，
//     不依赖 IsDisqualifying 的默认值行为）。
//
// # 不许动的东西
//
// `IsDisqualifying` 对**未登记码返回 true** 是结构性的 fail-closed 保险
// （见 qualification_test.go 的 TestIsDisqualifying_UnknownCodeIsConservative）。
// 不要为了「省掉本文件这张表」把它改成「委托 adapter 的登记表」：
// 委托方案一旦有人写成单返回值，未知码就会落到「不剥夺」—— 方向反了，
// 且是最危险的方向（静默把未核验数据放进结论）。两张表 + 交叉校验才是稳态。

// TestDependencyQualificationCodesRegistered 断言 4 个依赖码都**显式**登记过。
//
// 这条不能写成「用 IsDisqualifying 反推」：剥夺的两个码即使漏登记，
// IsDisqualifying 也会因为默认 true 而返回正确答案 —— 那时这条测试会绿，
// 而「登记」这件事其实没做。
func TestDependencyQualificationCodesRegistered(t *testing.T) {
	codes := []string{
		QualDependencyUnobserved,
		QualDependencyDrifted,
		QualDependencyPartiallyUnprobed,
		QualDependencyUnhealthy,
	}
	for _, code := range codes {
		if _, ok := disqualifyingCodes[code]; !ok {
			t.Fatalf("码 %s 没有在 disqualifyingCodes 里显式登记："+
				"未登记会走默认 true，表示「有保留」的码会静默变成剥夺", code)
		}
	}
}

// TestIsDisqualifyingForDependencyCodes 钉住四个码的剥夺语义。
func TestIsDisqualifyingForDependencyCodes(t *testing.T) {
	// 不得剥夺：数据仍可用，只是有保留。
	if IsDisqualifying(QualDependencyPartiallyUnprobed) {
		t.Fatal("部分未探测不得剥夺资格（若这条红了，多半是漏登记 disqualifyingCodes）；" +
			"核过的那部分是有效结论，未探测是接线缺口，不是数据不可信")
	}
	if IsDisqualifying(QualDependencyUnhealthy) {
		t.Fatal("未做声明对账时探到不健康只是建议性提示，不得剥夺资格" +
			"（端点来源未经声明确认，来源不明的事实不能当权威）")
	}
	// 必须剥夺：没有可用的核对结论。
	if !IsDisqualifying(QualDependencyUnobserved) {
		t.Fatal("全部未探测必须剥夺资格：一条都没核对过，结论没有依据")
	}
	if !IsDisqualifying(QualDependencyDrifted) {
		t.Fatal("依赖漂移必须剥夺资格：环境与声明不符，结论不可比")
	}
}

// TestDependencyQualificationRegistryMatchesAdapter 交叉校验两张登记表。
//
// 剥夺与否在 adapter（生产结论的地方，用于断言「Status 不得比 codes 乐观」）
// 与 optimizer（消费结论的地方，用于筛 Pareto 前沿）各有一份。
// 两份必然要一致，而一致不能靠人记 —— 靠这条红测试。
func TestDependencyQualificationRegistryMatchesAdapter(t *testing.T) {
	codes := []string{
		QualDependencyUnobserved,
		QualDependencyDrifted,
		QualDependencyPartiallyUnprobed,
		QualDependencyUnhealthy,
	}
	for _, code := range codes {
		want := adapter.DependencyQualificationDisqualifies(code)
		if got := IsDisqualifying(code); got != want {
			t.Fatalf("码 %s 的剥夺语义两处不一致：adapter=%v optimizer=%v", code, want, got)
		}
	}
	// 码的字面值也必须逐字一致（同一事实在两条链路上是同一个码）。
	pairs := map[string]string{
		QualDependencyUnobserved:        adapter.QualDependencyUnobserved,
		QualDependencyDrifted:           adapter.QualDependencyDrifted,
		QualDependencyPartiallyUnprobed: adapter.QualDependencyPartiallyUnprobed,
		QualDependencyUnhealthy:         adapter.QualDependencyUnhealthy,
	}
	for got, want := range pairs {
		if got != want {
			t.Fatalf("码字面值漂移：optimizer=%q adapter=%q", got, want)
		}
	}
}
