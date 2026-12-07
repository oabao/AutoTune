package agent

import (
	"strings"
	"testing"

	"rsi-platform/internal/optimizer"
)

// 本文件守住 N45-g 的脸 2 与脸 3：提示词不许骗模型，钳制不许靠巧合。
//
// # 脸 2（收益最大的一行）
//
// 领域程序的提示词里每个数值参数长这样：
//
//	compaction_threads(integer: 0~0, 默认=8, risk=medium, scope=be)
//
// 「合法区间 0~0、默认 8」是自相矛盾的谎话。模型要么照 0~0 输出 0，要么无视值域
// 自己猜幅度 —— 而这条是**主路径**（模型），它的输入被系统性污染比 fallback 写 0
// 更普遍。
//
// # 脸 3（靠巧合正确）
//
// clamp 的第二个分支是 `if hi > lo && v > hi`。`hi==lo==0` 时它不成立，于是
// clamp(8, 0, 0) 返回 8 —— 模型给的值原样透传。**这是巧合**：一旦有人把 `hi > lo`
// 改成 `hi >= lo`（看起来更像是「钳到上界」的正确写法），整条主路径立刻变成全 0。
// 巧合必须写成意图。

// unknownDomainParam 是 StarRocks BE 参数的真实形态：有当前值，没有边界。
func unknownDomainParam() optimizer.Parameter {
	return optimizer.Parameter{
		Name: "compaction_threads", Type: "integer", Default: 8,
		Risk: "medium", Scope: "be", Mutability: "dynamic",
	}
}

// TestFormatSpaceDoesNotFakeZeroDomain 断言提示词不再打印「0~0」。
func TestFormatSpaceDoesNotFakeZeroDomain(t *testing.T) {
	out := formatSpace(&optimizer.SearchSpace{Parameters: []optimizer.Parameter{unknownDomainParam()}})
	if strings.Contains(out, "0~0") {
		t.Fatalf("取值域未知的参数不得被印成「0~0」（这等于告诉模型「合法区间是 0~0」，"+
			"而同一行还写着默认=8 —— 自相矛盾，模型只能照 0 输出）：\n%s", out)
	}
	if !strings.Contains(out, "取值域未知") {
		t.Fatalf("必须如实说明取值域未知（模型才知道该按当前值量级自己判断幅度）：\n%s", out)
	}
	// 默认值必须留着：它是模型判断「幅度该多大」的唯一参照物（当前值）。
	if !strings.Contains(out, "默认=8") {
		t.Fatalf("默认值（=当前值）必须保留，否则模型失去唯一的量级参照：\n%s", out)
	}
	// 类型仍要打印：integer 与 float 的取值形态不同。
	if !strings.Contains(out, "integer") {
		t.Fatalf("类型必须保留：\n%s", out)
	}
	// 实测渲染落一份到 -v 日志：这一行是模型看到的原文。
	t.Logf("无边界参数在提示词里的实测渲染：%s", out)
}

// TestFormatSpaceKeepsBoundsWhenKnown 断言「已知取值域」的渲染零变化。
func TestFormatSpaceKeepsBoundsWhenKnown(t *testing.T) {
	p := optimizer.Parameter{Name: "workers", Type: "integer", Min: 1, Max: 64, Default: 4, DomainKnown: true}
	out := formatSpace(&optimizer.SearchSpace{Parameters: []optimizer.Parameter{p}})
	if !strings.Contains(out, "1~64") {
		t.Fatalf("取值域已知时必须照旧打印区间：\n%s", out)
	}
	if strings.Contains(out, "取值域未知") {
		t.Fatalf("取值域已知时不得说未知：\n%s", out)
	}
}

// TestCoerceParamKeepsModelValueWhenDomainUnknown 断言取值域未知时只做类型归一化。
//
// 模型自己判断出的幅度不能被平台用「假边界」改写。
func TestCoerceParamKeepsModelValueWhenDomainUnknown(t *testing.T) {
	p := unknownDomainParam()
	if got := coerceParam(16.0, p); got != 16 {
		t.Fatalf("取值域未知时整数应原样透传（只做类型归一化），8→16 请求得到 %v", got)
	}
	if got := coerceParam(16.7, p); got != 16 {
		t.Fatalf("取值域未知时仍须做整数截断，期望 16，实际 %v", got)
	}
	f := optimizer.Parameter{Name: "ratio", Type: "float", Default: 0.5}
	if got := coerceParam(0.75, f); got != 0.75 {
		t.Fatalf("取值域未知时浮点应原样透传，期望 0.75，实际 %v", got)
	}
}

// TestCoerceParamClampsKnownDegenerateDomain 断言**已知的零宽取值域**必须钳制。
//
// 修复前 clamp 用 `hi > lo` 判断上界，`Minimum=Maximum=5` 时上界分支不成立，
// clamp(8,5,5) 返回 8 —— 把模型给的值放进了合法区间之外。
// 这一条同时是「巧合必须写成意图」的守门：本用例修复前是红的。
func TestCoerceParamClampsKnownDegenerateDomain(t *testing.T) {
	p := optimizer.Parameter{Name: "fixed_point", Type: "integer", Min: 5, Max: 5, Default: 5, DomainKnown: true}
	if got := coerceParam(8.0, p); got != 5 {
		t.Fatalf("已知零宽取值域 5~5 必须钳到 5，实际 %v（clamp 的上界分支漏了 hi==lo 的情形）", got)
	}
	f := optimizer.Parameter{Name: "fixed_ratio", Type: "float", Min: 0, Max: 0, Default: 0, DomainKnown: true}
	if got := coerceParam(0.5, f); got != 0.0 {
		t.Fatalf("已知零宽取值域 0~0 必须钳到 0，实际 %v", got)
	}
}

// TestNormalizeConfigKeepsOutOfRangeValueForUnknownDomain 是 N45-g 与 N45 交叉链的**上半段**。
//
// 取值域未知时平台不再改写模型给的值，因此「模型给一个目标不接受的值」变得可达。
// 本用例钉住上半段：这个值必须**原样出现在归一化结果里**（既不被改写成 0、也不被
// 悄悄丢掉）。丢掉比改成 0 更隐蔽 —— 空配置等于基线，候选会变成「什么都不改」的假实验。
//
// 下半段（这个值到达 apply 之后：目标拒绝 ⇒ 候选被跳过并记录原因 ⇒ 不进 Benchmark）
// 在 optimizer 包的 TestOutOfRangeValueIsSkippedAndNeverMeasured 里。两半分开测是因为
// coerceParam（本包）与 apply/跳过（optimizer 包）之间没有共享函数，接缝就是
// 「候选配置 map」这个数据本身。
func TestNormalizeConfigKeepsOutOfRangeValueForUnknownDomain(t *testing.T) {
	space := &optimizer.SearchSpace{Parameters: []optimizer.Parameter{unknownDomainParam()}}
	got := normalizeConfig(map[string]interface{}{"compaction_threads": 999999.0}, space)
	v, ok := got["compaction_threads"]
	if !ok {
		t.Fatalf("模型给的值必须留在候选里（丢掉它会让候选等于基线），实际结果 %v", got)
	}
	if n, isInt := v.(int); !isInt || n != 999999 {
		t.Fatalf("取值域未知时不得改写模型给的值（期望 999999），实际 %v", v)
	}
}

// TestCoerceParamClampsKnownRange 是「已知取值域照旧钳制」的回归守门。

func TestCoerceParamClampsKnownRange(t *testing.T) {
	p := optimizer.Parameter{Name: "workers", Type: "integer", Min: 1, Max: 64, Default: 4, DomainKnown: true}
	if got := coerceParam(1000.0, p); got != 64 {
		t.Fatalf("已知上界必须钳制，期望 64，实际 %v", got)
	}
	if got := coerceParam(-3.0, p); got != 1 {
		t.Fatalf("已知下界必须钳制，期望 1，实际 %v", got)
	}
}
