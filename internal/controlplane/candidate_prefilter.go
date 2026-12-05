package controlplane

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/optimizer"
)

// 本文件实现 ③ 的「硬约束与依赖预筛」。
//
// 设计依据：docs/design/evolution-core-flow-design.md §5；codex 评审 ③-3
//
// 存在理由——
//
//	评价层要跑实验才有数据。但「这个候选根本不可能合法」不跑实验就能判定：
//	参数越界、枚举值不存在、类型不符、依赖参数没开、依赖组件不可达。
//	把这些留到评价层，等于用一次真实实验去验证一个已知错误 ——
//	而那笔实验会消耗预算、污染实验缓存，还可能把程序跑到一个
//	需要人工收拾的状态。
//
// 四态而不是两态（这是本文件最重要的设计决定）：
//
//	PASS                        确定合法
//	REJECTED_HARD_CONSTRAINT    确定不合法
//	BLOCKED                     当前无法验证（依赖不可达等）
//	INVALID_INPUT               输入本身残缺（参数不存在、类型不符）
//
// 为什么「当前无法验证」必须单列一态：
//
//	压成 PASS，所有降级场景静默放过 —— 失败发生在之后的实验里，
//	报告上看不出根因，只是「这个候选没效果」。
//	压成 REJECT，外部依赖临时不可达就会永久丢弃一个好候选。
//	这两种压缩在单元测试里都极容易通过，因为测试只需要断言「不是 X」。

// PrefilterVerdict 是预筛判定。
type PrefilterVerdict string

const (
	// PrefilterPass 表示确定合法，可以进入后续步骤。
	PrefilterPass PrefilterVerdict = "PASS"
	// PrefilterRejectedHardConstraint 表示确定不合法（违反硬约束/前置条件）。
	PrefilterRejectedHardConstraint PrefilterVerdict = "REJECTED_HARD_CONSTRAINT"
	// PrefilterBlocked 表示当前无法验证（依赖不可达、约束指标无基线）。
	PrefilterBlocked PrefilterVerdict = "BLOCKED"
	// PrefilterInvalidInput 表示候选输入本身残缺（参数不存在、类型不符）。
	PrefilterInvalidInput PrefilterVerdict = "INVALID_INPUT"
)

// 预筛错误哨兵，供上层用 errors.Is 分流 retry 策略。
var (
	// ErrPrefilterRejected 对应确定不合法：不该 retry，换候选。
	ErrPrefilterRejected = errors.New("候选违反硬约束")
	// ErrPrefilterBlocked 对应无法验证：可 retry（依赖可能恢复）。
	ErrPrefilterBlocked = errors.New("候选预筛受外部条件阻塞")
	// ErrPrefilterInvalid 对应输入残缺：不该 retry，说明生成端有问题。
	ErrPrefilterInvalid = errors.New("候选输入非法")
)

// ConstraintCheckInput 是硬约束校验的输入。
type ConstraintCheckInput struct {
	Candidate CandidateRecord
	// Schema 是 Adapter 声明的参数 schema（界、类型、枚举）。
	Schema []adapter.ParameterSchema
	// Goal 带硬约束列表。
	Goal optimizer.Goal
	// Baseline 是基线指标值，用于判定硬约束是否满足。
	//
	// 缺某个约束指标时判 BLOCKED —— 不是 PASS。
	// 「指标值未知」与「指标值满足约束」是两件事。
	Baseline map[string]float64
	// Params 是参数发现事实（含 Dependencies）。
	Params []ParameterFact
	// CurrentConfig 是当前生效的配置值，用于判断依赖参数是否已满足前置条件。
	CurrentConfig map[string]any
}

// ConstraintCheckResult 是硬约束校验结果。
type ConstraintCheckResult struct {
	Verdict PrefilterVerdict
	// Reason 是稳定可复现的说明文本（不含时间/随机/map 顺序）。
	Reason string
}

// DependencyCheckInput 是依赖预筛的输入。
type DependencyCheckInput struct {
	Candidate CandidateRecord
	// Topology 是发现到的组件拓扑（节点 9 产出）。
	Topology []TopologyNode
	// Observed 是实际探到的依赖事实。
	Observed []DependencyFact
	// Required 是候选显式要求的组件 ID（如配置里引用的 backend）。
	Required []string
}

// DependencyCheckResult 是依赖预筛结果。
type DependencyCheckResult struct {
	Verdict PrefilterVerdict
	Reason  string
}

// ============================================================
// 硬约束校验
// ============================================================

// ValidateCandidateConstraints 校验候选的硬约束与参数合法性。
//
// 判定顺序固定（先便宜后昂贵、先确定后不确定）：
//
//	① 候选已冻结
//	② 变更内容完整
//	③ 参数类型与界/枚举
//	④ 参数依赖的前置条件
//	⑤ Goal 硬约束是否可求值、是否满足
//
// 顺序固定是为了让 reason 可复现：同一候选永远在同一处被拒，
// 而不是「今天因为越界、明天因为依赖」。
func ValidateCandidateConstraints(in ConstraintCheckInput) ConstraintCheckResult {
	// ① 冻结
	if !in.Candidate.Frozen {
		return ConstraintCheckResult{
			Verdict: PrefilterInvalidInput,
			Reason:  "候选未冻结：未冻结的候选内容可被改动，任何校验结论都不成立",
		}
	}

	ch := in.Candidate.Change
	// ② 变更完整
	if reason, bad := incompleteChange(ch); bad {
		return ConstraintCheckResult{Verdict: PrefilterInvalidInput, Reason: reason}
	}

	// ③ 参数合法性（仅参数类变更需要；配置/源码类由物化与构建把关）
	if ch.Type == ChangeParameter || ch.Type == ChangeRuntime {
		if r := checkParamAgainstSchema(ch, in.Schema); r.Verdict != PrefilterPass {
			return r
		}
		// ④ 依赖前置条件
		if r := checkParamDependency(ch, in.Params, in.CurrentConfig); r.Verdict != PrefilterPass {
			return r
		}
	}

	// ⑤ 硬约束
	return checkGoalConstraints(in.Goal, in.Baseline)
}

// incompleteChange 判断变更内容是否残缺。
func incompleteChange(ch CandidateChange) (string, bool) {
	switch ch.Type {
	case ChangeParameter:
		if ch.Parameter == "" {
			return "参数变更缺参数名", true
		}
		if ch.NewValue == nil {
			return "参数变更缺新值", true
		}
	case ChangeRuntime:
		if ch.RuntimeKnob == "" {
			return "运行时变更缺开关名", true
		}
		if ch.RuntimeValue == "" {
			return "运行时变更缺目标值", true
		}
	case ChangeConfig:
		if ch.ConfigKey == "" || ch.ConfigValue == "" {
			return "配置变更缺目标文件或内容", true
		}
	case ChangeSource:
		if ch.Source == nil || ch.Source.File == "" {
			return "源码变更缺文件", true
		}
		if ch.Source.Patch == "" {
			return "源码变更缺内容", true
		}
	case ChangeArtifact:
		if ch.Artifact == nil || ch.Artifact.Ref == "" {
			return "制品变更缺引用", true
		}
	default:
		return fmt.Sprintf("未知变更类型 %q", ch.Type), true
	}
	return "", false
}

// checkParamAgainstSchema 按 schema 校验参数取值。
func checkParamAgainstSchema(ch CandidateChange, schema []adapter.ParameterSchema) ConstraintCheckResult {
	name := ch.Parameter
	if ch.Type == ChangeRuntime {
		name = ch.RuntimeKnob
	}
	var ps *adapter.ParameterSchema
	for i := range schema {
		if schema[i].Name == name {
			ps = &schema[i]
			break
		}
	}
	if ps == nil {
		// 找不到参数 = 不可能生效。判 INVALID_INPUT 而非 PASS：
		// 参数名拼错、参数在本次契约里被移除、schema 版本不匹配，
		// 三种情况写下去的配置程序都不认，实验结果会显示「无变化」，
		// 而真实原因是「根本没生效」。
		return ConstraintCheckResult{
			Verdict: PrefilterInvalidInput,
			Reason:  fmt.Sprintf("参数 %q 不在 Adapter schema 内（写入后不会生效）", name),
		}
	}

	target := ch.NewValue
	if ch.Type == ChangeRuntime {
		target = ch.RuntimeValue
	}

	if reason, bad := checkParamType(ps, target); bad {
		return ConstraintCheckResult{Verdict: PrefilterInvalidInput, Reason: reason}
	}
	// 枚举外属于「确定不合法」而非「输入残缺」：类型对、只是不允许这个值。
	// 区分二者有意义 —— 前者换候选，后者说明生成端给了错误类型。
	if ps.Type == "enum" {
		if s, _ := target.(string); !enumContains(ps.Enum, s) {
			return ConstraintCheckResult{
				Verdict: PrefilterRejectedHardConstraint,
				Reason:  fmt.Sprintf("参数 %q 取值 %q 不在枚举 %v 内", ps.Name, s, ps.Enum),
			}
		}
	}
	return checkParamBounds(ps, target)
}

// checkParamType 校验类型。
func checkParamType(ps *adapter.ParameterSchema, v any) (string, bool) {
	switch ps.Type {
	case "integer":
		if _, ok := asInt(v); !ok {
			return fmt.Sprintf("参数 %q 是 integer，收到 %v（%T）", ps.Name, v, v), true
		}
	case "float":
		if _, ok := asFloat(v); !ok {
			return fmt.Sprintf("参数 %q 是 float，收到 %v（%T）", ps.Name, v, v), true
		}
	case "boolean", "bool":
		switch v.(type) {
		case bool:
		default:
			return fmt.Sprintf("参数 %q 是 boolean，收到 %v（%T）", ps.Name, v, v), true
		}
	case "string":
		switch v.(type) {
		case string:
		default:
			return fmt.Sprintf("参数 %q 是 string，收到 %v（%T）", ps.Name, v, v), true
		}
	case "enum":
		if _, ok := v.(string); !ok {
			return fmt.Sprintf("参数 %q 是 enum，收到 %v（%T）", ps.Name, v, v), true
		}
		if len(ps.Enum) == 0 {
			return fmt.Sprintf("参数 %q 声明为 enum 但没给候选值列表", ps.Name), true
		}
	}
	// 未知类型不拦：Adapter 可能引入新类型，拦截会让新 Adapter 全部不可用。
	// 但这属于「无法验证」而不是「已验证合法」——
	// 交给上游的 Adapter 校验路径处理，这里如实放行。
	return "", false
}

// checkParamBounds 校验数值界。
func checkParamBounds(ps *adapter.ParameterSchema, v any) ConstraintCheckResult {
	if ps.Minimum != nil {
		if minV, ok := asFloat(ps.Minimum); ok {
			if cur, ok2 := asFloat(v); ok2 && cur < minV {
				return ConstraintCheckResult{
					Verdict: PrefilterRejectedHardConstraint,
					Reason:  fmt.Sprintf("参数 %q 取值 %v 低于下界 %v", ps.Name, v, minV),
				}
			}
		}
	}
	if ps.Maximum != nil {
		if maxV, ok := asFloat(ps.Maximum); ok {
			if cur, ok2 := asFloat(v); ok2 && cur > maxV {
				return ConstraintCheckResult{
					Verdict: PrefilterRejectedHardConstraint,
					Reason:  fmt.Sprintf("参数 %q 取值 %v 高于上界 %v", ps.Name, v, maxV),
				}
			}
		}
	}
	return ConstraintCheckResult{Verdict: PrefilterPass, Reason: "参数取值合法"}
}

// checkParamDependency 校验参数依赖的前置条件。
//
// 为什么这必须拦：改了 cache_size 但 cache_enabled=false，
// 实验会显示「完全无影响」—— 报告结论是「cache_size 不重要」，
// 而真相是「根本没走到那段代码」。这类错误极难从报告上发现，
// 因为数字本身是真实的。
func checkParamDependency(ch CandidateChange, params []ParameterFact, current map[string]any) ConstraintCheckResult {
	name := ch.Parameter
	if ch.Type == ChangeRuntime {
		name = ch.RuntimeKnob
	}
	var deps []string
	for _, p := range params {
		if p.Name == name {
			deps = p.Dependencies
			break
		}
	}
	if len(deps) == 0 {
		return ConstraintCheckResult{Verdict: PrefilterPass, Reason: "无参数依赖"}
	}

	// 依赖按名字排序后再检查，保证 reason 稳定
	sorted := make([]string, len(deps))
	copy(sorted, deps)
	sort.Strings(sorted)

	for _, d := range sorted {
		val, present := current[d]
		if !present {
			// 前置参数值未知 ⇒ 无法判定它是否已开 ⇒ BLOCKED
			return ConstraintCheckResult{
				Verdict: PrefilterBlocked,
				Reason: fmt.Sprintf("参数 %q 依赖 %q，但 %q 的当前值未知，无法判定前置条件是否满足",
					name, d, d),
			}
		}
		if !isTruthy(val) {
			return ConstraintCheckResult{
				Verdict: PrefilterRejectedHardConstraint,
				Reason: fmt.Sprintf("参数 %q 依赖 %q，但 %q 当前为 %v（未开启）——单独改动 %q 不会生效",
					name, d, d, val, name),
			}
		}
	}
	return ConstraintCheckResult{Verdict: PrefilterPass, Reason: "参数依赖已满足"}
}

// enumContains 判断枚举是否包含某值。
func enumContains(enum []string, v string) bool {
	for _, e := range enum {
		if e == v {
			return true
		}
	}
	return false
}

// isTruthy 判断依赖前置条件是否已满足。
//
// 只认「明确开启」：true / 非零数值 / 非空非 "false" 字符串。
// 认不出来的值判 false —— 依赖未满足方向是安全的（拒绝而非放过）。
func isTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s != "" && s != "false" && s != "0" && s != "off" && s != "disabled" && s != "no"
	}
	return false
}

// checkGoalConstraints 校验 Goal 硬约束。
func checkGoalConstraints(goal optimizer.Goal, baseline map[string]float64) ConstraintCheckResult {
	if len(goal.Constraints) == 0 {
		return ConstraintCheckResult{Verdict: PrefilterPass, Reason: "无硬约束"}
	}
	for _, c := range goal.Constraints {
		v, ok := baseline[c.Metric]
		if !ok {
			// 「指标值未知」与「满足约束」是两件事
			return ConstraintCheckResult{
				Verdict: PrefilterBlocked,
				Reason: fmt.Sprintf("硬约束 %s %s %v 的指标 %q 无基线值，无法求值",
					c.Metric, c.Operator, c.Value, c.Metric),
			}
		}
		if !c.Check(v) {
			return ConstraintCheckResult{
				Verdict: PrefilterRejectedHardConstraint,
				Reason: fmt.Sprintf("违反硬约束：%s = %v 不满足 %s %v",
					c.Metric, v, c.Operator, c.Value),
			}
		}
	}
	return ConstraintCheckResult{Verdict: PrefilterPass, Reason: "硬约束全部满足"}
}

// ============================================================
// 依赖预筛
// ============================================================

// PrefilterDependencies 校验候选依赖的组件是否可达。
//
// 判定：
//
//	候选显式要求的组件都在拓扑里、且有观测证据 ⇒ PASS
//	组件在拓扑里但没观测证据                      ⇒ BLOCKED（没起 / 端口探不通）
//	组件不在拓扑里                                ⇒ BLOCKED（无法确认是否存在）
//
// 一律 BLOCKED 而不是 REJECT：依赖不可达是**临时状态**。
// 判 REJECT 会把一个好候选永久丢弃；判 PASS 会让实验在无后端的情况下
// 跑出一个「快得离谱」的假结果。
func PrefilterDependencies(in DependencyCheckInput) DependencyCheckResult {
	required := in.Required
	if len(required) == 0 {
		derived, candidates := deriveRequiredComponents(in.Candidate)
		if len(derived) == 0 && len(candidates) > 0 {
			// 候选把某个值当作组件引用（如 backend: redis），但它既不在拓扑里、
			// 也没有观测证据 —— 无法确认是否可用。
			// 判 BLOCKED 而不是 PASS：无后端跑出来的「快得离谱」是假结果。
			return DependencyCheckResult{
				Verdict: PrefilterBlocked,
				Reason: fmt.Sprintf("候选引用的组件 %q 不在发现到的拓扑内（无法确认是否可用）",
					candidates[0]),
			}
		}
		required = derived
	}
	if len(required) == 0 {
		return DependencyCheckResult{Verdict: PrefilterPass, Reason: "候选未要求外部组件"}
	}

	// 排序保证 reason 稳定
	sorted := make([]string, len(required))
	copy(sorted, required)
	sort.Strings(sorted)

	topo := make(map[string]bool, len(in.Topology))
	for _, n := range in.Topology {
		topo[n.ID] = true
	}
	observed := make(map[string]bool, len(in.Observed))
	for _, f := range in.Observed {
		observed[f.ID] = true
	}

	for _, id := range sorted {
		if !topo[id] {
			return DependencyCheckResult{
				Verdict: PrefilterBlocked,
				Reason:  fmt.Sprintf("候选要求组件 %q，但它不在发现到的拓扑内（无法确认是否可用）", id),
			}
		}
		if !observed[id] {
			return DependencyCheckResult{
				Verdict: PrefilterBlocked,
				Reason:  fmt.Sprintf("组件 %q 在拓扑内但无观测证据（未启动或不可达）", id),
			}
		}
	}
	return DependencyCheckResult{Verdict: PrefilterPass, Reason: "依赖组件全部可达"}
}

// dependencyKeyHint 是「该键的值指向一个外部组件」的键名线索。
//
// 为什么需要线索而不是「把配置里每个值都当组件名猜」：
// 后者会把日志路径、端口、注释全当依赖，预筛立刻变成永远 BLOCKED，
// 整个 ③ 走不下去。只在这些明确的接缝键上推断。
var dependencyKeyHint = map[string]bool{
	"backend": true, "store": true, "datasource": true, "database": true,
	"db": true, "cache": true, "queue": true, "broker": true,
	"redis": true, "kafka": true, "mq": true, "upstream": true,
	"provider": true, "registry": true,
}

// deriveRequiredComponents 从候选变更内容里推出它要求的外部组件。
//
// 返回两个列表：
//
//	derived    已知在拓扑内的组件（可继续验证观测证据）
//	candidates 被当作组件引用、但拓扑里找不到的值
//
// 刻意只认 dependencyKeyHint 里的键，不做泛化猜测。
func deriveRequiredComponents(rec CandidateRecord) ([]string, []string) {
	ch := rec.Change
	if ch.Type != ChangeConfig {
		return nil, nil
	}
	known := map[string]bool{}
	seen := map[string]bool{}
	var derived, candidates []string
	for _, line := range strings.Split(ch.ConfigValue, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		idx := strings.Index(trimmed, ":")
		if idx < 0 {
			idx = strings.Index(trimmed, "=")
		}
		if idx < 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(trimmed[:idx]))
		key = strings.TrimSuffix(key, "=")
		val := strings.TrimSpace(trimmed[idx+1:])
		if !dependencyKeyHint[key] || val == "" || seen[val] {
			continue
		}
		seen[val] = true
		if known[val] {
			derived = append(derived, val)
		} else {
			candidates = append(candidates, val)
		}
	}
	sort.Strings(derived)
	sort.Strings(candidates)
	return derived, candidates
}

// configMentionsValue 判断配置内容里是否把某值赋给了某个键。
//
// 只匹配「: value」或「= value」形态，不匹配注释与纯文本提及。
func configMentionsValue(content, v string) bool {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if idx := strings.Index(trimmed, ":"); idx >= 0 {
			if strings.TrimSpace(trimmed[idx+1:]) == v {
				return true
			}
		}
		if idx := strings.Index(trimmed, "="); idx >= 0 {
			if strings.TrimSpace(trimmed[idx+1:]) == v {
				return true
			}
		}
	}
	return false
}

// ============================================================
// 类型辅助
// ============================================================

func asInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float64:
		if x == float64(int64(x)) {
			return int64(x), true
		}
		return 0, false
	case float32:
		if float64(x) == float64(int64(x)) {
			return int64(x), true
		}
		return 0, false
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}
