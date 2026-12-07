package agent

import (
	"strings"
	"testing"

	"rsi-platform/internal/optimizer"
)

// 本文件守住「参数清单把模型的判断依据交到它手里」。
//
// # 为什么这件事值得专门写测试
//
// 这段文本是模型决定「调哪些参数、调成什么值」的唯一依据。它少一个字段，模型就多猜一次；
// 猜错的代价是一次真实实验（几秒到几十秒）+ 一份被摊薄的搜索预算。
//
// 反过来，这段文本**多一句「建议范围/推荐梯度」**同样是错：那就变成平台在替模型做收敛决策，
// 而 RSI 的立身之本恰恰是「策略由模型按证据自己判断」。所以用例同时检查「该有的都有」
// 和「不该有的没有」。

// sampleSpace 构造一个覆盖各种边界形态的参数空间。
//
// 数值参数都带 DomainKnown: true —— 它们在这里是**手写的最小示例**，Min/Max 就是真实
// 取值域。零值 false 的语义是「取值域未知」（N45-g），那种参数渲染时会打印
// 「取值域未知」而不是 Min~Max，本文件的下方用例正是据此区分两种渲染。
func sampleSpace() *optimizer.SearchSpace {
	return &optimizer.SearchSpace{Parameters: []optimizer.Parameter{
		{
			Name: "gc_interval", Type: "integer", Min: 0, Max: 10000000, Default: 0, DomainKnown: true,
			Description: "强制 GC 间隔（分配次数；0 表示交给 V8 自适应）",
			Scope:       "runtime", Mutability: "static", Risk: "medium",
		},
		{
			Name: "jitless", Type: "boolean", Default: false,
			Description: "禁用 JIT", Scope: "runtime", Mutability: "static", Risk: "high",
		},
		{
			Name: "ts_target", Type: "enum", Enum: []string{"", "ES5", "ESNext"}, Default: "",
			Description: "编译目标，留空使用 tsconfig.json",
		},
		{
			// 没有描述、没有语义字段：渲染不能留下空尾巴。
			Name: "size", Type: "integer", Min: 1000, Max: 100000000, Default: 1000000, DomainKnown: true,
		},
	}}
}

// TestFormatSpaceCarriesDecisionInputs 验证模型做判断所需的四类信息都在场。
func TestFormatSpaceCarriesDecisionInputs(t *testing.T) {
	out := formatSpace(sampleSpace())

	// 1. 说明（最重要）：没有它，模型只能靠参数名猜。
	if !strings.Contains(out, "强制 GC 间隔（分配次数；0 表示交给 V8 自适应）") {
		t.Fatalf("缺少参数说明：\n%s", out)
	}
	// 2. 默认值：决定「调它意味着偏离什么」。
	if !strings.Contains(out, "默认=0") {
		t.Fatalf("缺少 gc_interval 的默认值：\n%s", out)
	}
	// 3. 风险与可变性：帮模型判断代价与影响面。
	for _, want := range []string{"risk=medium", "mutability=static", "scope=runtime"} {
		if !strings.Contains(out, want) {
			t.Fatalf("缺少 %s：\n%s", want, out)
		}
	}
	// 4. enum 必须列出全部候选值，且空串要显式表达（它是有含义的取值：留空=用 tsconfig）。
	if !strings.Contains(out, `enum: ""/ES5/ESNext`) {
		t.Fatalf("enum 未完整列出（空串必须显示为 \"\"）：\n%s", out)
	}
	if !strings.Contains(out, `默认=""`) {
		t.Fatalf("空串默认值必须显示为 \"\"，否则会被读成「数据缺失」：\n%s", out)
	}
}

// TestFormatSpaceRendersNumbersReadably 验证大整数边界不用科学计数法。
//
// `1e+07` 这类渲染会让模型自己换算，换算错了就是「超范围取值」——白跑一次实验。
func TestFormatSpaceRendersNumbersReadably(t *testing.T) {
	out := formatSpace(sampleSpace())
	if !strings.Contains(out, "0~10000000") {
		t.Fatalf("整数边界应原样输出，不应出现科学计数法：\n%s", out)
	}
	if strings.Contains(out, "e+") {
		t.Fatalf("不应出现科学计数法：\n%s", out)
	}
}

// TestFormatSpaceNoDanglingSeparator 验证没有描述的参数不会留下孤立分隔符。
func TestFormatSpaceNoDanglingSeparator(t *testing.T) {
	out := formatSpace(sampleSpace())
	for _, line := range strings.Split(out, "\n") {
		if strings.HasSuffix(strings.TrimSpace(line), "—") {
			t.Fatalf("出现孤立的描述分隔符：%q", line)
		}
		if strings.Contains(line, "—  ") || strings.Contains(line, "——") {
			t.Fatalf("分隔符格式异常：%q", line)
		}
	}
	// 无描述的参数仍然要有名称、范围与默认值（信息不能因为缺描述而整体消失）。
	var sizeLine string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "size") {
			sizeLine = line
		}
	}
	if !strings.Contains(sizeLine, "1000~100000000") || !strings.Contains(sizeLine, "默认=1000000") {
		t.Fatalf("无描述参数仍应输出范围与默认值，实际：%q", sizeLine)
	}
}

// TestFormatSpaceHasNoPrescriptiveAdvice 验证渲染层不夹带收敛建议。
//
// 这一段是「不许由平台定义收敛策略」的守门：一旦有人在这里写「建议调小」「优先调这个」，
// 模型就从「自己判断」退化成「照着平台指的方向做」。
func TestFormatSpaceHasNoPrescriptiveAdvice(t *testing.T) {
	out := formatSpace(sampleSpace())
	for _, banned := range []string{"建议", "推荐", "优先调", "优先考虑", "梯度", "应该调整", "最好"} {
		if strings.Contains(out, banned) {
			t.Fatalf("参数清单出现收敛建议 %q（那是模型的判断，平台不得替它做）：\n%s", banned, out)
		}
	}
}

// TestFormatSpaceEdgeCases 验证空/ nil 输入不会 panic 或输出空串。
func TestFormatSpaceEdgeCases(t *testing.T) {
	if got := formatSpace(nil); got != "（无）" {
		t.Fatalf("nil 空间应输出占位符，实际 %q", got)
	}
	if got := formatSpace(&optimizer.SearchSpace{}); got != "（无）" {
		t.Fatalf("空空间应输出占位符，实际 %q", got)
	}
}

// TestOptimizerPromptAllowsPartialConfig 守住「可以只调一部分参数」这条指令在场。
//
// 历史 prompt 只写「config 只能使用给定参数名」，被模型理解成「这些参数都得填」，
// 于是每个候选都把 16 个参数填满，预算被摊薄。这段指令是把「调哪些」的决定权
// 交还模型的关键，删了就退回旧行为，因此必须有测试盯着。
func TestOptimizerPromptAllowsPartialConfig(t *testing.T) {
	for _, want := range []string{"只为其中一部分参数指定取值", "未指定的参数保持程序当前值", "不要为了填满"} {
		if !strings.Contains(optimizerSystem, want) {
			t.Fatalf("optimizer system prompt 缺少关键指令 %q（模型会重新倾向于填满所有参数）：\n%s",
				want, optimizerSystem)
		}
	}
	// 同时不能给死梯度或指定参数名（那等于平台替模型定策略）。
	for _, banned := range []string{"建议范围", "推荐值", "固定梯度", "步长建议"} {
		if strings.Contains(optimizerSystem, banned) {
			t.Fatalf("prompt 出现收敛建议 %q，越界了：\n%s", banned, optimizerSystem)
		}
	}
}
