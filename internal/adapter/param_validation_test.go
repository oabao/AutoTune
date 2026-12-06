package adapter

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// 本文件是「候选参数校验」共享实现（param_validation.go）的单元测试。
// 各 Adapter 的 ApplyConfiguration 行为用例在各自的包里。

// errUnknownTestValue 是 ExtraCheck 用例里的哨兵错误。
var errUnknownTestValue = errors.New("非法字符")

// testSchemas 返回一份覆盖全部类型的最小 Schema 集合。
func testSchemas() []ParameterSchema {
	return []ParameterSchema{
		{Name: "workers", Type: "integer", Default: 4, Minimum: 1, Maximum: 64},
		{Name: "buffer_size", Type: "integer", Default: 0, Minimum: 0, Maximum: 1024},
		{Name: "gc_server", Type: "boolean", Default: false},
		{Name: "ratio", Type: "float", Default: 0.5, Minimum: 0.0, Maximum: 1.0},
		{Name: "mode", Type: "enum", Default: "b", Enum: []string{"a", "b"}},
		{Name: "entry", Type: "string", Default: ""},
	}
}

// newTestValidator 构造一个带内部键与负载维度的校验器。
func newTestValidator() *ParamValidator {
	return NewParamValidator(testSchemas(), ParamValidatorOptions{
		Subject:  "test-adapter",
		Reserved: []string{"command", "task_id"},
		Declared: []string{"size", "workers", ""}, // workers 已在 Schema 里，应被 Schema 覆盖
	})
}

// TestParamValidator_RejectsUnknownParameter 是本轮缺陷的直接断言：
// 未知参数必须失败，且文案要点名参数、给出正确写法、列出可用参数。
func TestParamValidator_RejectsUnknownParameter(t *testing.T) {
	v := newTestValidator()
	err := v.Validate("worker", 8) // 漏写一个 s
	if err == nil {
		t.Fatalf("未声明参数必须被拒绝（否则会被静默丢弃：指标等于基线却报成功）")
	}
	msg := err.Error()
	for _, want := range []string{"test-adapter", `"worker"`, `"workers"`, "不会被注入", "可调参数"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("错误文案应包含 %q，实际 %q", want, msg)
		}
	}
}

// TestParamValidator_RejectsUnknownWithoutSuggestion 证明没有接近写法时不硬猜。
func TestParamValidator_RejectsUnknownWithoutSuggestion(t *testing.T) {
	v := newTestValidator()
	err := v.Validate("zzzzzzzz", 1)
	if err == nil {
		t.Fatalf("未声明参数必须被拒绝")
	}
	if strings.Contains(err.Error(), "是否想写") {
		t.Fatalf("没有接近的参数名时不应给出拼写建议，实际 %q", err.Error())
	}
}

// TestParamValidator_AcceptsReservedAndDeclared 证明合法键没有被误伤。
func TestParamValidator_AcceptsReservedAndDeclared(t *testing.T) {
	v := newTestValidator()
	for _, c := range []struct {
		name  string
		value interface{}
	}{
		{"command", nil},        // 内部键：连 nil 都不校验
		{"task_id", "task-1"},   // 内部键
		{"size", 1000000},       // 已声明维度：无区间约束
		{"workers", 8},          // 可调参数
	} {
		if err := v.Validate(c.name, c.value); err != nil {
			t.Fatalf("%s 应被接受，实际 %v", c.name, err)
		}
	}
}

// TestParamValidator_RejectsNilDeclaredValue 证明已声明维度的 nil 被拒绝。
func TestParamValidator_RejectsNilDeclaredValue(t *testing.T) {
	v := newTestValidator()
	err := v.Validate("size", nil)
	if err == nil {
		t.Fatalf("size=nil 应被拒绝（会被拼成 --size=<nil>）")
	}
	if !strings.Contains(err.Error(), "size") || !strings.Contains(err.Error(), "nil") {
		t.Fatalf("文案应点名参数与 nil，实际 %q", err.Error())
	}
}

// TestParamValidator_TypeAndRangeChecks 覆盖类型/区间/枚举校验。
func TestParamValidator_TypeAndRangeChecks(t *testing.T) {
	v := newTestValidator()
	bad := []struct {
		name  string
		value interface{}
		want  string
	}{
		{"workers", "eight", "整数"},
		{"workers", 0, "下界"},
		{"workers", 65, "上界"},
		{"gc_server", "maybe", "布尔"},
		{"ratio", "half", "数值"},
		{"ratio", 1.5, "上界"},
		{"mode", "c", "不在候选"},
		{"mode", 3, "字符串枚举"},
		{"entry", 42, "字符串"},
	}
	for _, c := range bad {
		err := v.Validate(c.name, c.value)
		if err == nil {
			t.Fatalf("%s=%v 应被拒绝", c.name, c.value)
		}
		if !strings.Contains(err.Error(), c.name) || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s=%v 的文案应同时含参数名与原因（%q），实际 %q", c.name, c.value, c.want, err.Error())
		}
	}
}

// TestParamValidator_NormalizesLooseTypes 证明宽松取值被归一化，未声明键原样返回。
func TestParamValidator_NormalizesLooseTypes(t *testing.T) {
	v := newTestValidator()
	if got := v.Normalize("workers", float64(8)); got != 8 {
		t.Fatalf("float64(8) 应归一化为 int 8，实际 %v (%T)", got, got)
	}
	if got := v.Normalize("gc_server", "false"); got != false {
		t.Fatalf("\"false\" 应归一化为 bool false，实际 %v", got)
	}
	if got := v.Normalize("ratio", "0.25"); got != 0.25 {
		t.Fatalf("\"0.25\" 应归一化为 float64 0.25，实际 %v (%T)", got, got)
	}
	if got := v.Normalize("command", "/x/bin"); got != "/x/bin" {
		t.Fatalf("未声明的键应原样返回，实际 %v", got)
	}
}

// TestParamValidator_NormalizeConfiguration 证明整份配置校验 + 归一化，
// 且失败时**不返回部分结果**（不允许「一半新一半旧」）。
func TestParamValidator_NormalizeConfiguration(t *testing.T) {
	v := newTestValidator()
	out, err := v.NormalizeConfiguration(map[string]interface{}{
		"workers":  float64(8),
		"size":     json.Number("1000000"),
		"command":  "/x/bin",
	})
	if err != nil {
		t.Fatalf("合法配置不应失败: %v", err)
	}
	if out["workers"] != 8 {
		t.Fatalf("workers 应被归一化为 int，实际 %v (%T)", out["workers"], out["workers"])
	}
	if out["size"] != json.Number("1000000") {
		t.Fatalf("已声明维度应原样保留（无类型约束 ⇒ 不归一化），实际 %v (%T)", out["size"], out["size"])
	}
	if out["command"] != "/x/bin" {
		t.Fatalf("内部键应原样保留，实际 %v", out["command"])
	}

	out, err = v.NormalizeConfiguration(map[string]interface{}{"workers": 8, "worker": 8})
	if err == nil {
		t.Fatalf("含未声明键的配置应失败")
	}
	if out != nil {
		t.Fatalf("失败时不应返回部分归一化结果，实际 %v", out)
	}
}

// TestParamValidator_ErrorIsDeterministic 证明多个非法键时报错稳定（按 key 字典序）。
func TestParamValidator_ErrorIsDeterministic(t *testing.T) {
	v := newTestValidator()
	cfg := map[string]interface{}{"zz_unknown": 1, "aa_unknown": 2, "mm_unknown": 3}
	for i := 0; i < 20; i++ {
		err := v.ValidateConfiguration(cfg)
		if err == nil || !strings.Contains(err.Error(), "aa_unknown") {
			t.Fatalf("应稳定报字典序第一个非法键 aa_unknown，实际 %v", err)
		}
	}
}

// TestParamValidator_LoadDimensionNames 证明负载维度名被正确提取并去重（Schema 优先）。
func TestParamValidator_LoadDimensionNames(t *testing.T) {
	dims := []LoadDimension{{Name: "size"}, {Name: "workers"}, {Name: " "}}
	names := LoadDimensionNames(dims)
	if len(names) != 2 || names[0] != "size" || names[1] != "workers" {
		t.Fatalf("维度名提取不符: %v", names)
	}
	v := NewParamValidator(testSchemas(), ParamValidatorOptions{Declared: names})
	// workers 同时出现在 Schema 与维度里：以 Schema 为准（有区间约束）。
	if err := v.Validate("workers", 0); err == nil {
		t.Fatalf("workers 应仍按 Schema 校验区间（0 被拒绝）")
	}
}

// TestParamValidator_NilValidatorIsNoop 证明 nil 校验器不做任何判断（便于可选接入）。
func TestParamValidator_NilValidatorIsNoop(t *testing.T) {
	var v *ParamValidator
	if err := v.Validate("anything", 1); err != nil {
		t.Fatalf("nil 校验器应放行: %v", err)
	}
	if err := v.ValidateConfiguration(map[string]interface{}{"x": 1}); err != nil {
		t.Fatalf("nil 校验器应放行: %v", err)
	}
	if got := v.Normalize("workers", 3); got != 3 {
		t.Fatalf("nil 校验器应原样返回，实际 %v", got)
	}
}

// TestParamValidator_ExtraCheck 证明语言特有的额外校验被调用。
func TestParamValidator_ExtraCheck(t *testing.T) {
	v := NewParamValidator(testSchemas(), ParamValidatorOptions{
		Subject:  "test-adapter",
		Reserved: []string{"command"},
		ExtraCheck: func(name string, value interface{}) error {
			if name == "entry" && strings.Contains(value.(string), "$(") {
				return errUnknownTestValue
			}
			return nil
		},
	})
	if err := v.Validate("entry", "$(id)"); err == nil {
		t.Fatalf("额外校验应拒绝命令注入字符")
	}
	if err := v.Validate("entry", "index.js"); err != nil {
		t.Fatalf("合法的 entry 应通过: %v", err)
	}
	// 额外校验只对已声明的可调参数生效（内部键必须原样放行）。
	if err := v.Validate("command", "$(id)"); err != nil {
		t.Fatalf("内部键不应触发额外校验: %v", err)
	}
}

// TestParameterCoercion 覆盖三个宽松取值归一化助手。
func TestParameterCoercion(t *testing.T) {
	bools := []struct {
		in   interface{}
		want bool
		ok   bool
	}{
		{true, true, true}, {false, false, true}, {"TRUE", true, true},
		{"0", false, true}, {"on", true, true}, {"off", false, true},
		{float64(0), false, true}, {float64(2), true, true},
		{int64(0), false, true}, {json.Number("1"), true, true},
		{"maybe", false, false}, {nil, false, false},
	}
	for _, c := range bools {
		got, ok := ParameterBool(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("ParameterBool(%#v) = (%v,%v)，期望 (%v,%v)", c.in, got, ok, c.want, c.ok)
		}
	}

	ints := []struct {
		in   interface{}
		want int
		ok   bool
	}{
		{7, 7, true}, {int64(8), 8, true}, {json.Number("9"), 9, true},
		{float64(10.9), 10, true}, {" 11 ", 11, true},
		{"x", 0, false}, {nil, 0, false},
	}
	for _, c := range ints {
		got, ok := ParameterInt(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("ParameterInt(%#v) = (%v,%v)，期望 (%v,%v)", c.in, got, ok, c.want, c.ok)
		}
	}

	floats := []struct {
		in   interface{}
		want float64
		ok   bool
	}{
		{1.5, 1.5, true}, {int(2), 2, true}, {"0.25", 0.25, true},
		{json.Number("3.5"), 3.5, true}, {"x", 0, false}, {nil, 0, false},
	}
	for _, c := range floats {
		got, ok := ParameterFloat(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("ParameterFloat(%#v) = (%v,%v)，期望 (%v,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

// TestParamValidator_CurrentValues 证明 discover_parameters 的 current 快照语义：
// 默认值铺底 + 当前配置覆盖（未声明的键不出现）。
func TestParamValidator_CurrentValues(t *testing.T) {
	v := newTestValidator()
	cur := v.CurrentValues(map[string]interface{}{"workers": float64(16), "unknown": 1})
	if cur["workers"] != 16 {
		t.Fatalf("workers 应被归一化为 int 16，实际 %v (%T)", cur["workers"], cur["workers"])
	}
	if cur["buffer_size"] != 0 {
		t.Fatalf("未配置的参数应取默认值，实际 %v", cur["buffer_size"])
	}
	if _, ok := cur["unknown"]; ok {
		t.Fatalf("未声明的键不应出现在 current 里，实际 %v", cur)
	}
}
