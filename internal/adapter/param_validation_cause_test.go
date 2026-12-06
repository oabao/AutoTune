package adapter

// 本文件是 T02「参数被拒时要给码」的验收（N45）。
//
// # 为什么要单独守
//
// 参数被拒是「测量前跳过」里**唯一一类确定性失败**：重试一万次都是同一个结果，
// 处置是换候选或改搜索空间。它与「快照读不到（可重试）」在文案上可能长得很像
// （都提到参数），但处置完全相反 —— 所以必须由一个码区分，而不是让人去读文案。
//
// # 一条硬约束：只加码，不改文案
//
// N46 的文案断言必须原样通过（那些断言里的「可调参数清单 / 已声明维度清单」是
// G3 场景下人类判断「是谁声明太窄」的唯一依据）。所以本文件同时断言两者：
// 码存在，且文案里的关键信息一字不少。

import (
	"strings"
	"testing"
)

// newCauseTestValidator 构造一个带类型/区间/枚举约束、已声明维度与额外检查的校验器，
// 覆盖 Validate 的全部四条拒绝路径。
func newCauseTestValidator() *ParamValidator {
	return NewParamValidator([]ParameterSchema{
		{Name: "workers", Type: "integer", Minimum: 1, Maximum: 8},
		{Name: "mode", Type: "enum", Enum: []string{"fast", "safe"}},
	}, ParamValidatorOptions{
		Subject:  "test-adapter",
		Reserved: []string{"command"},
		Declared: []string{"size"},
		ExtraCheck: func(name string, value interface{}) error {
			if name == "workers" && value == 7 {
				return newErr("workers=7 被适配器的额外检查拒绝")
			}
			return nil
		},
	})
}

// newErr 是最小的 error 构造（避免依赖 fmt）。
type newErr string

func (e newErr) Error() string { return string(e) }

// TestParamRejectionsCarryCause 逐条覆盖四条拒绝路径。
func TestParamRejectionsCarryCause(t *testing.T) {
	v := newCauseTestValidator()

	cases := []struct {
		name  string
		param string
		value interface{}
		// wantText 是文案里必须保留的关键信息（不逐字断言整句：措辞可以改，
		// 但「点名参数 + 指出去哪查」这两件事不能丢）。
		wantText string
	}{
		{"未声明参数", "worker", 8, "worker"},        // 少一个 s（真实事故的形态）
		{"类型不符", "workers", "eight", "workers"}, // 字符串给了整数位
		{"越界", "workers", 99, "workers"},        // 超过上界
		{"不在枚举内", "mode", "turbo", "turbo"},     // 枚举外的取值
		{"已声明但取值为 nil", "size", nil, "size"},    // 会被拼成 --size=<nil>
		{"适配器额外检查拒绝", "workers", 7, "workers=7 被适配器的额外检查拒绝"},
	}
	for _, tc := range cases {
		err := v.Validate(tc.param, tc.value)
		if err == nil {
			t.Fatalf("%s：应当被拒（夹具写错了）", tc.name)
		}
		cause, ok := CauseOfError(err)
		if !ok {
			t.Fatalf("%s：被拒的错误必须带原因码（否则报告只能从文案猜）", tc.name)
		}
		if cause != SkipCauseCandidateParamRejected {
			t.Fatalf("%s：原因码应为 CANDIDATE_PARAM_REJECTED，实际 %q", tc.name, cause)
		}
		if !strings.Contains(err.Error(), tc.wantText) {
			t.Fatalf("%s：文案必须保留 %q（N46 的可读性不能因为加码而退化），实际 %q",
				tc.name, tc.wantText, err.Error())
		}
	}
}

// TestAcceptedValuesCarryNoCause 断言「通过校验」不产生任何码。
//
// 这一条看似显然，但它挡住一类方向性错误：把 paramRejected 写成「无论成败都包一层」，
// 于是合法候选也带着「参数被拒」的码，报告会把正常候选算成跳过。
func TestAcceptedValuesCarryNoCause(t *testing.T) {
	v := newCauseTestValidator()
	for _, tc := range []struct {
		param string
		value interface{}
	}{
		{"workers", 4},
		{"mode", "fast"},
		{"size", 20000},       // 已声明维度：只要求非 nil
		{"command", "./demo"}, // 内部运行期键：允许出现
	} {
		if err := v.Validate(tc.param, tc.value); err != nil {
			t.Fatalf("%s=%v 不应被拒，实际 %v", tc.param, tc.value, err)
		}
	}
	// 没有校验器（nil）= 不做校验，也不产生码（凭空空转会让所有候选被跳过）。
	var nilValidator *ParamValidator
	if err := nilValidator.Validate("anything", 1); err != nil {
		t.Fatalf("nil 校验器必须放行，实际 %v", err)
	}
}

// TestValidateConfigurationPropagatesCause 断言整份配置校验也带码。
//
// 这是真实的调用入口（适配器 ApplyConfiguration 里调的是它），只测 Validate 不够：
// 一旦这里把错误重新包装成 fmt.Errorf("%w") 但丢掉码，报告上就全是「未归因」。
func TestValidateConfigurationPropagatesCause(t *testing.T) {
	v := newCauseTestValidator()
	err := v.ValidateConfiguration(map[string]interface{}{"workers": 4, "typo": 1})
	if err == nil {
		t.Fatal("含未声明参数时应当被拒")
	}
	cause, ok := CauseOfError(err)
	if !ok || cause != SkipCauseCandidateParamRejected {
		t.Fatalf("整份配置校验必须保留原因码，实际 (%q,%v)：%v", cause, ok, err)
	}
}

// TestUnknownParamErrorKeepsDeclarationLists 断言 G3 的判别依据还在文案里。
//
// G3（Adapter 声明过窄、误伤合法候选）归不进任何一类，本设计如实记
// CANDIDATE_PARAM_REJECTED 并**可能冤枉候选**。人类唯一能识别这种误判的依据，
// 就是文案里那份「可调参数清单 / 已声明维度清单」—— 声明太窄时它会明显短于
// 真实参数集。所以这两段不许因为「加个码就够了」而被删掉。
func TestUnknownParamErrorKeepsDeclarationLists(t *testing.T) {
	err := newCauseTestValidator().Validate("worker", 8)
	msg := err.Error()
	for _, want := range []string{"可调参数", "workers", "mode", "已声明的负载维度", "size"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("文案缺少 %q（G3 的人类判别依据不能丢）：%s", want, msg)
		}
	}
}
