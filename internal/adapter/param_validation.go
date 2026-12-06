package adapter

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// 本文件是「候选参数校验」的**唯一实现**（N46）。
//
// # 为什么必须存在
//
// 修复前，只有 csharp/rust 两个 Adapter 的 ApplyConfiguration 会校验参数；
// go/cpp/java/js/py/php 六个只做内存合并（adapter.ApplyConfig），零校验。
// 于是出现下面这条完全无声的失败链：
//
//	候选含 "worker": 8（少写一个 s）
//	  ⇒ 适配器的映射表里没有这个键，值不被注入
//	  ⇒ 目标程序用默认值（workers=4）运行
//	  ⇒ 测量结果 == 基线
//	  ⇒ 但 apply 返回 SUCCESS
//	  ⇒ 优化器把这次测量当成「这个方向没用」甚至「回归」
//	  ⇒ **有数、有候选、有结论，全是假的**
//
// 这与 N43（StarRocks BE 对未知 key 返回 200 却什么都不做）同一族缺陷：
// 系统对「我听不懂你的请求」这件事保持了沉默。静默丢弃比报错危险得多 ——
// 报错会被人修，静默会被当成结论。
//
// # 白名单不是新发明的约束
//
// Manifest.ParameterSchemas 与 Manifest.LoadDimensions 本来就是权威声明：
// 前者声明「可调参数 + 类型 + 上下界 + 枚举」，后者声明「适配器 Benchmark
// 运行路径上真正读取的负载维度」。本文件做的事只有一件 —— **让已有的声明
// 真正生效**，而不是在 Adapter 里各写一套 if 判断。
//
// # 三类键的区别（不要混为一谈）
//
//	可调参数（ParameterSchemas）  有类型/区间/枚举 ⇒ 校验类型 + 取值
//	已声明维度（LoadDimensions）  只有名字与候选值示例，没有 Type/Minimum/Maximum
//	                              ⇒ 只校验「是否声明」+ 非 nil，**不发明取值约束**
//	内部运行期键（Reserved）      由平台/适配器自己写入（command / task_id / cargo_toml…）
//	                              ⇒ 允许出现，跳过取值校验
//
// 第三类是必须的：JobSpec 装配时平台会把 command 注入 Configuration
// （controlplane.JobSpecSource），它不属于「可调参数」，但它**确实会出现在
// 候选配置里**。把它误判成「未知参数」会让每个源码型程序的实验直接失败。

// ParamValidatorOptions 是 NewParamValidator 的可选配置。
type ParamValidatorOptions struct {
	// Subject 是错误文案里指代本适配器的名称（如 "go-adapter"）。
	//
	// 必须填：排障时「谁拒绝了这个参数」与「拒绝了哪个参数」同等重要，
	// 尤其是在多条 Adapter 共用一个任务、日志混在一起的时候。
	Subject string

	// Reserved 是内部运行期配置键：由平台或适配器自身写入，不属于可调参数。
	// 允许出现在候选配置里，跳过取值校验。
	Reserved []string

	// Declared 是「已在 Manifest 里声明、但没有类型/区间约束」的键，
	// 通常来自 LoadDimensions（见 LoadDimensionNames）。
	// 它们被适配器真正读取，因此必须接受，但**不发明取值约束**。
	Declared []string

	// ExtraCheck 是语言特有的额外校验（如 RUSTFLAGS 的字符集限制），
	// 在通用类型/区间校验通过之后执行。仅对已声明的可调参数生效。
	ExtraCheck func(name string, value interface{}) error
}

// ParamValidator 按 Manifest 的声明校验候选参数。
//
// 并发安全：构造完成后只读，可安全地被多个 goroutine 共享。
type ParamValidator struct {
	subject  string
	schemas  []ParameterSchema
	index    map[string]ParameterSchema
	params   []string // 可调参数名（字典序，用于错误文案）
	reserved map[string]struct{}
	declared map[string]struct{}
	extra    func(name string, value interface{}) error
}

// defaultValidatorSubject 是未显式声明 Subject 时的兜底名称。
const defaultValidatorSubject = "该 Adapter"

// NewParamValidator 构造一个校验器（schemas 为 nil 时只接受 Reserved/Declared 键）。
func NewParamValidator(schemas []ParameterSchema, opts ParamValidatorOptions) *ParamValidator {
	subject := strings.TrimSpace(opts.Subject)
	if subject == "" {
		subject = defaultValidatorSubject
	}
	v := &ParamValidator{
		subject:  subject,
		schemas:  append([]ParameterSchema(nil), schemas...),
		index:    make(map[string]ParameterSchema, len(schemas)),
		params:   make([]string, 0, len(schemas)),
		reserved: make(map[string]struct{}, len(opts.Reserved)),
		declared: make(map[string]struct{}, len(opts.Declared)),
		extra:    opts.ExtraCheck,
	}
	for _, s := range v.schemas {
		// 同名重复声明以先出现的为准：后者只能覆盖 key 的可见性，不能让
		// 「同一个参数有两个边界」出现在白名单里。
		if _, dup := v.index[s.Name]; dup {
			continue
		}
		v.index[s.Name] = s
		v.params = append(v.params, s.Name)
	}
	sort.Strings(v.params)
	for _, name := range opts.Reserved {
		if n := strings.TrimSpace(name); n != "" {
			v.reserved[n] = struct{}{}
		}
	}
	for _, name := range opts.Declared {
		if n := strings.TrimSpace(name); n != "" {
			// 已在 ParameterSchemas 里声明的键以 Schema 为准（有约束优于无约束）。
			if _, isParam := v.index[n]; isParam {
				continue
			}
			v.declared[n] = struct{}{}
		}
	}
	return v
}

// LoadDimensionNames 返回负载维度声明的键名（供 ParamValidatorOptions.Declared 使用）。
//
// 取的是 LoadDimension.Name 而不是 Values：Values 只是「矩阵表单里的候选取值示例」，
// 不是参数取值域（同一个 size 写成 500000 完全合法）。
func LoadDimensionNames(dims []LoadDimension) []string {
	out := make([]string, 0, len(dims))
	for _, d := range dims {
		if n := strings.TrimSpace(d.Name); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// Schemas 返回构造时传入的参数 Schema（防御性拷贝）。
func (v *ParamValidator) Schemas() []ParameterSchema {
	if v == nil {
		return nil
	}
	return append([]ParameterSchema(nil), v.schemas...)
}

// TunableNames 返回全部可调参数名（字典序）。
func (v *ParamValidator) TunableNames() []string {
	if v == nil {
		return nil
	}
	return append([]string(nil), v.params...)
}

// AcceptedNames 返回全部被接受的键名（可调参数 + 已声明维度 + 内部键，字典序）。
//
// 「被接受」不等于「有约束」：只有 TunableNames 里的键会做类型与区间校验。
func (v *ParamValidator) AcceptedNames() []string {
	if v == nil {
		return nil
	}
	out := make([]string, 0, len(v.params)+len(v.declared)+len(v.reserved))
	out = append(out, v.params...)
	for name := range v.declared {
		out = append(out, name)
	}
	for name := range v.reserved {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Knows 报告 name 是否被本 Adapter 接受（可调参数 / 已声明维度 / 内部键）。
func (v *ParamValidator) Knows(name string) bool {
	if v == nil {
		return true // 没有校验器 = 不做校验
	}
	if _, ok := v.index[name]; ok {
		return true
	}
	if _, ok := v.declared[name]; ok {
		return true
	}
	_, ok := v.reserved[name]
	return ok
}

// Schema 返回参数名对应的 Schema。
func (v *ParamValidator) Schema(name string) (ParameterSchema, bool) {
	if v == nil {
		return ParameterSchema{}, false
	}
	s, ok := v.index[name]
	return s, ok
}

// Validate 校验单个候选参数：先判「是否声明」，再判类型与取值。
//
// # 拒绝一律带结构化原因码（N45）
//
// 参数被拒是「测量前跳过」的一大类，而报告只看文案无从判断该找谁修。四条拒绝路径
// （未声明 / 已声明但取值为 nil / 类型或区间不符 / 适配器自定义检查）都由
// paramRejected 统一打上 SkipCauseCandidateParamRejected ——
// **一个事实一个码**，不在调用方各写一套判断。
func (v *ParamValidator) Validate(name string, value interface{}) error {
	if v == nil {
		return nil
	}
	schema, ok := v.index[name]
	if !ok {
		if _, ok := v.reserved[name]; ok {
			return nil
		}
		if _, ok := v.declared[name]; ok {
			return paramRejected(v.validateDeclared(name, value))
		}
		return paramRejected(v.unknownParamError(name))
	}
	if err := v.validateBySchema(schema, name, value); err != nil {
		return paramRejected(err)
	}
	if v.extra != nil {
		return paramRejected(v.extra(name, value))
	}
	return nil
}

// paramRejected 给「候选参数被拒」的错误标上原因码（文案逐字不变）。
//
// 只加码、不改文案：既有的文案断言（N46 那一批）必须原样通过，而排障第一手信息
// 恰恰在那段文案里。已经带码的错误原样返回 —— 更具体的码不该被这一层覆盖。
//
// ★ 已知误判方向（G3）：Adapter 的 ParameterSchemas 声明过窄时，同一个函数会拒绝一个
// **合法**候选，而本类归因是「怪候选」。能区分两者的信息（当前真实支持的可调参数集）
// 在仓库里不存在，所以不假装能区分；unknownParamError 已经把「可调参数清单 / 已声明
// 维度清单」写进文案，人类据此能看出声明太窄。
func paramRejected(err error) error {
	if err == nil {
		return nil
	}
	var causer SkipCauser
	if errors.As(err, &causer) {
		return err
	}
	return NewSkipCauseError(SkipCauseCandidateParamRejected, "%s", err.Error())
}

// ValidateConfiguration 校验一整份候选配置（按 key 字典序，保证错误可复现）。
func (v *ParamValidator) ValidateConfiguration(cfg map[string]interface{}) error {
	if v == nil || len(cfg) == 0 {
		return nil
	}
	for _, name := range sortedKeys(cfg) {
		if err := v.Validate(name, cfg[name]); err != nil {
			return err
		}
	}
	return nil
}

// validateDeclared 校验「已声明但没有取值约束」的键：只拒绝 nil。
//
// nil 必须拒绝：它会被写进 ctx.Configuration，而消费者是
// `if v, ok := cfg[key]; ok` —— ok 为 true 但 v 是 nil，最终拼出
// `--size=<nil>` 这种既不是有效取值、也不会报错的参数。
func (v *ParamValidator) validateDeclared(name string, value interface{}) error {
	if value == nil {
		return fmt.Errorf("%s 参数 %q 的取值为 nil：无法注入目标程序，请给出具体取值或从候选里删除该键", v.subject, name)
	}
	return nil
}

// validateBySchema 按 Schema 声明的类型/区间/枚举校验取值。
func (v *ParamValidator) validateBySchema(schema ParameterSchema, name string, value interface{}) error {
	switch schema.Type {
	case "boolean":
		if _, ok := ParameterBool(value); !ok {
			return fmt.Errorf("%s 参数 %s 需要布尔值，实际 %v（%T）%s", v.subject, name, value, value, describeSchema(schema))
		}
	case "integer":
		n, ok := ParameterInt(value)
		if !ok {
			return fmt.Errorf("%s 参数 %s 需要整数，实际 %v（%T）%s", v.subject, name, value, value, describeSchema(schema))
		}
		if min, ok := ParameterInt(schema.Minimum); ok && n < min {
			return fmt.Errorf("%s 参数 %s 取值 %d 小于下界 %d%s", v.subject, name, n, min, describeSchema(schema))
		}
		if max, ok := ParameterInt(schema.Maximum); ok && n > max {
			return fmt.Errorf("%s 参数 %s 取值 %d 超过上界 %d%s", v.subject, name, n, max, describeSchema(schema))
		}
	case "float", "number":
		n, ok := ParameterFloat(value)
		if !ok {
			return fmt.Errorf("%s 参数 %s 需要数值，实际 %v（%T）%s", v.subject, name, value, value, describeSchema(schema))
		}
		if min, ok := ParameterFloat(schema.Minimum); ok && n < min {
			return fmt.Errorf("%s 参数 %s 取值 %v 小于下界 %v%s", v.subject, name, n, min, describeSchema(schema))
		}
		if max, ok := ParameterFloat(schema.Maximum); ok && n > max {
			return fmt.Errorf("%s 参数 %s 取值 %v 超过上界 %v%s", v.subject, name, n, max, describeSchema(schema))
		}
	case "enum":
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s 参数 %s 需要字符串枚举值，实际 %v（%T），候选：%s",
				v.subject, name, value, value, strings.Join(schema.Enum, "、"))
		}
		for _, candidate := range schema.Enum {
			if str == candidate {
				return nil
			}
		}
		return fmt.Errorf("%s 参数 %s 取值 %q 不在候选 %s 内", v.subject, name, str, strings.Join(schema.Enum, "、"))
	case "string":
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%s 参数 %s 需要字符串，实际 %v（%T）", v.subject, name, value, value)
		}
	default:
		// 未知类型不做判断：Adapter 声明了一个平台还不认识的类型时，
		// 报错的是声明方而不是候选方，硬拒会把合法候选挡在门外。
		return nil
	}
	return nil
}

// unknownParamError 生成「未声明参数」的错误。
//
// 文案必须同时给出三件事，否则排障时仍然只能猜：
//  1. 是哪个参数被拒（点名）；
//  2. 为什么拒（它不会被注入 ⇒ 指标等于基线却报成功）；
//  3. 正确写法是什么（编辑距离建议 + 可用参数清单）。
func (v *ParamValidator) unknownParamError(name string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s 未声明参数 %q：它不会被注入目标程序（程序将按默认值运行，指标等于基线却报成功，实验结论会失真）",
		v.subject, name)
	if guess := closestParamName(name, v.params); guess != "" {
		fmt.Fprintf(&b, "；是否想写 %q？", guess)
	}
	if len(v.params) == 0 {
		b.WriteString("；本 Adapter 未声明任何可调参数")
	} else {
		fmt.Fprintf(&b, "；可调参数：%s", strings.Join(v.params, "、"))
	}
	if len(v.declared) > 0 {
		fmt.Fprintf(&b, "；已声明的负载维度：%s", strings.Join(sortedSetKeys(v.declared), "、"))
	}
	return fmt.Errorf("%s", b.String())
}

// Normalize 把外部传入的宽松取值归一化为 Schema 类型（如 "true"→true、3.0→3）。
//
// 未声明 / 无类型约束的键原样返回：归一化只对「已知类型」有意义。
func (v *ParamValidator) Normalize(name string, value interface{}) interface{} {
	if v == nil {
		return value
	}
	schema, ok := v.index[name]
	if !ok {
		return value
	}
	switch schema.Type {
	case "boolean":
		if b, ok := ParameterBool(value); ok {
			return b
		}
	case "integer":
		if n, ok := ParameterInt(value); ok {
			return n
		}
	case "float", "number":
		if f, ok := ParameterFloat(value); ok {
			return f
		}
	}
	return value
}

// NormalizeConfiguration 校验并归一化一整份候选配置，返回可直接合并的新 map。
//
// 任一键校验失败即返回错误 —— 不做「部分应用」：一半新一半旧的配置会让
// 后续测量既不属于基线也不属于候选，是最难归因的一种状态。
func (v *ParamValidator) NormalizeConfiguration(cfg map[string]interface{}) (map[string]interface{}, error) {
	out := make(map[string]interface{}, len(cfg))
	if v == nil {
		for k, val := range cfg {
			out[k] = val
		}
		return out, nil
	}
	for _, name := range sortedKeys(cfg) {
		value := cfg[name]
		if err := v.Validate(name, value); err != nil {
			return nil, err
		}
		out[name] = v.Normalize(name, value)
	}
	return out, nil
}

// DefaultValues 返回全部可调参数的默认值（供 discover_parameters 的 current 展示）。
func (v *ParamValidator) DefaultValues() map[string]interface{} {
	if v == nil {
		return map[string]interface{}{}
	}
	out := make(map[string]interface{}, len(v.index))
	for name, schema := range v.index {
		out[name] = schema.Default
	}
	return out
}

// CurrentValues 返回「默认值 + 当前配置覆盖」的快照（未声明的键不出现）。
func (v *ParamValidator) CurrentValues(cfg map[string]interface{}) map[string]interface{} {
	out := v.DefaultValues()
	if v == nil {
		return out
	}
	for name := range v.index {
		if raw, ok := cfg[name]; ok {
			out[name] = v.Normalize(name, raw)
		}
	}
	return out
}

// describeSchema 生成「合法区间/候选」提示（无约束时返回空串）。
func describeSchema(schema ParameterSchema) string {
	parts := make([]string, 0, 1)
	if schema.Minimum != nil && schema.Maximum != nil {
		parts = append(parts, fmt.Sprintf("合法区间 %v-%v", schema.Minimum, schema.Maximum))
	} else if schema.Minimum != nil {
		parts = append(parts, fmt.Sprintf("下界 %v", schema.Minimum))
	} else if schema.Maximum != nil {
		parts = append(parts, fmt.Sprintf("上界 %v", schema.Maximum))
	}
	if schema.Default != nil {
		parts = append(parts, fmt.Sprintf("默认 %v", schema.Default))
	}
	if len(parts) == 0 {
		return ""
	}
	return "（" + strings.Join(parts, "，") + "）"
}

// sortedKeys 返回配置 map 的 key 字典序切片。
func sortedKeys(cfg map[string]interface{}) []string {
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// sortedSetKeys 返回集合的 key 字典序切片。
func sortedSetKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// maxParamNameDistance 是「拼写建议」接受的编辑距离上限。
//
// 取 2：参数名普遍长度 5~20，距离 1 覆盖漏写/多写/错位一个字符，
// 距离 2 覆盖相邻字符互换与漏写两个字符；再远就不是拼写错误了，
// 猜错反而误导排障。
const maxParamNameDistance = 2

// closestParamName 返回与 name 编辑距离最近的参数名（无足够接近者返回空串）。
func closestParamName(name string, candidates []string) string {
	target := strings.ToLower(strings.TrimSpace(name))
	if target == "" {
		return ""
	}
	best := ""
	bestDist := maxParamNameDistance + 1
	for _, c := range candidates {
		d := editDistance(target, strings.ToLower(c))
		if d < bestDist {
			best, bestDist = c, d
		}
	}
	return best
}

// editDistance 计算两个字符串的 Levenshtein 距离（插入/删除/替换，代价各为 1）。
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	curr := make([]int, len(rb)+1)
	for j := 0; j <= len(rb); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		curr[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			curr[j] = minInt(prev[j]+1, minInt(curr[j-1]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}
	return prev[len(rb)]
}

// minInt 返回两个整数中的较小者。
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---- 宽松取值归一化（各 Adapter 共用，不再各写一套）----

// ParameterBool 把 bool / "true" / "1" / 1 / json.Number 归一化为 bool。
func ParameterBool(v interface{}) (bool, bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true", "1", "yes", "on":
			return true, true
		case "false", "0", "no", "off":
			return false, true
		}
	case float64:
		return t != 0, true
	case float32:
		return t != 0, true
	case int:
		return t != 0, true
	case int32:
		return t != 0, true
	case int64:
		return t != 0, true
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n != 0, true
		}
	}
	return false, false
}

// ParameterInt 把 int / float64 / json.Number / 数字字符串归一化为 int。
func ParameterInt(v interface{}) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int32:
		return int(t), true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	case float32:
		return int(t), true
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n, true
		}
	}
	return 0, false
}

// ParameterFloat 把 float64 / int / json.Number / 数字字符串归一化为 float64。
func ParameterFloat(v interface{}) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int32:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		if n, err := t.Float64(); err == nil {
			return n, true
		}
	case string:
		if n, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
			return n, true
		}
	}
	return 0, false
}
