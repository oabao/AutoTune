package controlplane

import (
	"fmt"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ② 的节点 3-6（生成假设 → 记录 → 校验 → 定变更类型）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §4
//
// 这一节的核心不是「怎么生成假设」，而是**怎么拒掉坏假设**。
//
// 一次无效假设的代价链条：
//
//	占用预算 → 排队 → 物化 → 跑实验 → 得出「没改进」
//
// 而真正的原因可能是「这个参数程序根本不读」「这个变更物化不了」
// 「指标方向写反了」。系统会把这次当成「这个方向不行」记录下来 ——
// 几十次之后断定「没有优化空间」。

// ============================================================
// 变更类型（节点 6）
// ============================================================

// ChangeType 是候选变更的类型。
type ChangeType string

const (
	// ChangeParameter 是参数调整（只能在 ValidatedParameters 内）。
	ChangeParameter ChangeType = "PARAMETER"
	// ChangeConfig 是配置变更（文件或运行时 API）。
	ChangeConfig ChangeType = "CONFIG"
	// ChangeRuntime 是运行时变更（如 JVM 参数、GOGC）。
	ChangeRuntime ChangeType = "RUNTIME"
	// ChangeSource 是源码变更（需要源码可写 + 构建能力）。
	ChangeSource ChangeType = "SOURCE"
	// ChangeArtifact 是制品变更（换镜像/换二进制）。
	ChangeArtifact ChangeType = "ARTIFACT"
)

// SourceChange 是源码变更内容。
type SourceChange struct {
	File  string `json:"file"`
	Patch string `json:"patch"`
}

// ArtifactChange 是制品变更内容。
type ArtifactChange struct {
	Ref  string `json:"ref"`
	Hash string `json:"hash,omitempty"`
}

// CandidateChange 是一条候选变更。
type CandidateChange struct {
	Type ChangeType `json:"type"`

	// 参数变更
	Parameter string `json:"parameter,omitempty"`
	OldValue  any    `json:"old_value,omitempty"`
	NewValue  any    `json:"new_value,omitempty"`

	// 配置变更
	ConfigKey   string `json:"config_key,omitempty"`
	ConfigValue string `json:"config_value,omitempty"`

	// 运行时变更
	RuntimeKnob  string `json:"runtime_knob,omitempty"`
	RuntimeValue string `json:"runtime_value,omitempty"`

	// 源码 / 制品变更
	Source   *SourceChange   `json:"source,omitempty"`
	Artifact *ArtifactChange `json:"artifact,omitempty"`
}

// Fingerprint 返回变更的稳定指纹（用于去重）。
//
// 只拼「决定行为」的字段，不含 OldValue：
// old 值取决于起点，而「同一个目标变更」从不同起点出发是同一件事。
func (c CandidateChange) Fingerprint() string {
	switch c.Type {
	case ChangeParameter:
		return fmt.Sprintf("PARAM|%s|%v", c.Parameter, c.NewValue)
	case ChangeConfig:
		return fmt.Sprintf("CONFIG|%s|%s", c.ConfigKey, c.ConfigValue)
	case ChangeRuntime:
		return fmt.Sprintf("RUNTIME|%s|%s", c.RuntimeKnob, c.RuntimeValue)
	case ChangeSource:
		if c.Source != nil {
			return fmt.Sprintf("SOURCE|%s|%s", c.Source.File, c.Source.Patch)
		}
		return "SOURCE|"
	case ChangeArtifact:
		if c.Artifact != nil {
			return fmt.Sprintf("ARTIFACT|%s", c.Artifact.Ref)
		}
		return "ARTIFACT|"
	}
	return string(c.Type)
}

// DetermineChangeType 判定已校验 Profile 中与本次变更相关的能力。
// ValidateHypothesis 先检查完整声明；本函数只回答特定变更需要的维度。
//
// 必须依据 CapabilityProfile 而不是「看变更内容像什么」：
// 源码只读却判成 SOURCE 变更，③ 会尝试写文件然后失败 ——
// 而失败发生在 ③，那时已经消耗了一轮调度。
func DetermineChangeType(change CandidateChange, caps adapter.CapabilityProfile) (ChangeType, bool) {
	switch change.Type {
	case ChangeParameter:
		mode := caps.EffectiveParams()
		return change.Type, mode == adapter.ParamsModeDeclared || mode == adapter.ParamsModeDiscoverable
	case ChangeConfig:
		mode := caps.EffectiveConfig()
		return change.Type, mode == adapter.ConfigModeFile || mode == adapter.ConfigModeAPI
	case ChangeRuntime:
		mode := caps.EffectiveLifecycle()
		return change.Type, mode == adapter.LifecycleModeOneShot || mode == adapter.LifecycleModeLongRunning
	case ChangeSource:
		return change.Type, caps.EffectiveSource() == adapter.SourceModeWritable && caps.EffectiveBuild() == adapter.BuildModeSource
	case ChangeArtifact:
		return change.Type, caps.EffectiveBuild() == adapter.BuildModeArtifact
	}
	return change.Type, false
}

// ============================================================
// 假设草案（节点 3-4）
// ============================================================

// ExpectedEffect 是预期效果。
type ExpectedEffect struct {
	Metric    string    `json:"metric"`
	Direction Direction `json:"direction"`
}

// FalsificationRule 是可证伪规则。
//
// 必须是结构化的，不能只是一句自然语言描述：
// 「p99 应该会降低」无法判定证实还是证伪 ——
// 降多少算降？降到 99 算不算？
type FalsificationRule struct {
	Metric    string    `json:"metric"`
	Direction Direction `json:"direction"`
	Threshold float64   `json:"threshold"`
	// MinAbsolute 是绝对下限（可选）。
	//
	// 相对阈值在小基数指标上会失效：p99 从 0.1ms 降到 0.08ms
	// 是 20% 改进，但 0.02ms 的差在噪声里 ——
	// 此时需要绝对下限兜住。
	MinAbsolute *float64 `json:"min_absolute,omitempty"`
	// RequiredSamples 是最少样本数。
	RequiredSamples int `json:"required_samples,omitempty"`
}

// HypothesisDraft 是一条假设草案。
type HypothesisDraft struct {
	ID    string `json:"id"`
	Claim string `json:"claim"`
	// Mechanism 是机制说明（为什么这个变更会带来这个效果）。
	//
	// 必须有：没有机制的假设无法从失败中学习 ——
	// 失败了不知道为什么失败，下次还会生成同样的假设。
	Mechanism       string            `json:"mechanism"`
	EvidenceRefs    []string          `json:"evidence_refs,omitempty"`
	ExpectedEffects []ExpectedEffect  `json:"expected_effects"`
	Change          CandidateChange   `json:"change"`
	Falsification   FalsificationRule `json:"falsification"`
	// Exploratory 标记探索性假设（无证据支撑）。
	//
	// 允许无证据的探索，但必须显式标记：
	// 否则「我猜的」会被当成「有依据的判断」，预算分配就会被它占走。
	Exploratory bool `json:"exploratory,omitempty"`
}

// ============================================================
// 契约视图
// ============================================================

// HypothesisContract 是 ② 判定假设时需要的契约视图。
type HypothesisContract struct {
	ProgramID string `json:"program_id"`
	// Capability 是能力位。
	Capability adapter.CapabilityProfile `json:"capability"`
	// ValidatedParameters 是唯一合法的参数搜索空间。
	ValidatedParameters []SearchableParameter `json:"validated_parameters,omitempty"`
}

// ============================================================
// 校验（节点 5）
// ============================================================

// HypothesisValidation 是假设校验结果。
type HypothesisValidation struct {
	OK     bool   `json:"ok"`
	Code   string `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func reject(code, reason string) HypothesisValidation {
	return HypothesisValidation{OK: false, Code: code, Reason: reason}
}

// ValidateHypothesis 校验假设的可执行性与可物化性。
//
// 七道检查，任一不过即拒：
//
//	① 有可观测指标 —— 否则无法判定证实还是证伪
//	② 有方向         —— 「变了」不构成预期，变好还是变坏？
//	③ 有机制说明     —— 否则从失败中学不到东西
//	④ 变更类型被能力允许
//	⑤ 参数变更在 VALIDATED 列表内
//	⑥ 有可证伪规则
//	⑦ 变更内容完整（能物化）
func ValidateHypothesis(h HypothesisDraft, contract HypothesisContract, caps adapter.CapabilityProfile) HypothesisValidation {
	if len(h.ExpectedEffects) == 0 {
		return reject("NO_OBSERVABLE_METRIC",
			"没有可观测指标：无法判定证实还是证伪，实验做完了也不知道结论是什么")
	}

	for _, e := range h.ExpectedEffects {
		if e.Metric == "" {
			return reject("NO_OBSERVABLE_METRIC", "预期效果缺指标名")
		}
		if e.Direction == "" {
			return reject("NO_DIRECTION",
				fmt.Sprintf("指标 %s 缺方向：「会变化」不构成预期 —— 变好还是变坏？", e.Metric))
		}
	}

	// 机制说明：探索性假设可以没有明确机制，但必须标记为 exploratory
	if h.Mechanism == "" && !h.Exploratory {
		return reject("NO_MECHANISM",
			"缺机制说明：无法从失败中学习 —— 失败了不知道为什么，下次还会生成同样的假设")
	}

	// 先查完整声明，再判断具体类型。旧调用方传入的零值同样保留为未知。
	feasibility := adapter.CheckCapabilityFeasibility(&adapter.Manifest{CapabilityProfile: &caps})
	if feasibility.Status != adapter.FeasibilityVerified {
		return reject("CAPABILITY_UNVERIFIED", feasibility.Reason)
	}
	if _, ok := DetermineChangeType(h.Change, caps); !ok {
		return reject("CHANGE_NOT_MATERIALIZABLE",
			fmt.Sprintf("变更类型 %s 不被当前能力允许（能力位：build=%s source=%s config=%s params=%s）",
				h.Change.Type, caps.EffectiveBuild(), caps.EffectiveSource(), caps.EffectiveConfig(), caps.EffectiveParams()))
	}

	// 变更内容完整性
	if r := checkChangeComplete(h.Change); !r.OK {
		return r
	}

	// 参数变更必须在 VALIDATED 列表内
	if h.Change.Type == ChangeParameter {
		found := false
		for _, p := range contract.ValidatedParameters {
			if p.Name == h.Change.Parameter {
				found = true
				break
			}
		}
		if !found {
			return reject("PARAMETER_NOT_VALIDATED",
				fmt.Sprintf("参数 %s 不在 VALIDATED 列表内：改了程序可能根本不读，"+
					"实验会得出「改这个没用」的错误结论", h.Change.Parameter))
		}
	}

	// 可证伪规则
	if h.Falsification.Metric == "" {
		return reject("NO_FALSIFICATION",
			"缺可证伪规则：没有判定标准，实验做完也无法说「假设被推翻」还是「数据不够」")
	}
	if h.Falsification.Direction == "" {
		return reject("NO_FALSIFICATION",
			"可证伪规则缺方向：无法判断结果是证实还是证伪")
	}

	return HypothesisValidation{OK: true}
}

// checkChangeComplete 检查变更内容是否完整（能物化）。
func checkChangeComplete(c CandidateChange) HypothesisValidation {
	switch c.Type {
	case ChangeParameter:
		if c.Parameter == "" {
			return reject("CHANGE_INCOMPLETE", "参数变更缺参数名")
		}
		if c.NewValue == nil {
			return reject("CHANGE_INCOMPLETE", "参数变更缺目标值")
		}
	case ChangeConfig:
		if c.ConfigKey == "" {
			return reject("CHANGE_INCOMPLETE", "配置变更缺配置项")
		}
	case ChangeRuntime:
		if c.RuntimeKnob == "" {
			return reject("CHANGE_INCOMPLETE", "运行时变更缺调参项")
		}
	case ChangeSource:
		if c.Source == nil || c.Source.File == "" || c.Source.Patch == "" {
			return reject("CHANGE_INCOMPLETE", "源码变更缺文件或补丁内容")
		}
	case ChangeArtifact:
		if c.Artifact == nil || c.Artifact.Ref == "" {
			return reject("CHANGE_INCOMPLETE", "制品变更缺制品引用")
		}
	default:
		return reject("CHANGE_INCOMPLETE", fmt.Sprintf("未知变更类型 %q", c.Type))
	}
	return HypothesisValidation{OK: true}
}

// ============================================================
// 可证伪校验
// ============================================================

// MetricSchemaSet 是系统能观测的指标集合。
type MetricSchemaSet struct {
	Metrics []string `json:"metrics"`
}

func (s MetricSchemaSet) Has(metric string) bool {
	for _, m := range s.Metrics {
		if m == metric {
			return true
		}
	}
	return false
}

// FalsifiabilityStatus 是可证伪校验状态。
type FalsifiabilityStatus string

const (
	// Falsifiable 表示规则完整，可执行。
	Falsifiable FalsifiabilityStatus = "FALSIFIABLE"
	// FalsifiableNeedsUserInput 表示缺阈值/样本数等用户可补的信息。
	//
	// 单独一类而不直接拒：这些参数用户知道，补上就能用。
	// 直接拒等于把可以解决的问题当成不可解决。
	FalsifiableNeedsUserInput FalsifiabilityStatus = "NEEDS_USER_INPUT"
	// FalsifiableNot 表示原理上无法观测或比较。
	//
	// 与 NEEDS_USER_INPUT 的区别：补参数也没用 ——
	// 这个假设在这套系统里无法验证。
	FalsifiableNot FalsifiabilityStatus = "NOT_FALSIFIABLE"
)

// FalsifiabilityResult 是可证伪校验结果。
type FalsifiabilityResult struct {
	Status FalsifiabilityStatus `json:"status"`
	Reason string               `json:"reason"`
	// ConsumesBudget 表示该假设是否占用实验预算。
	//
	// NEEDS_USER_INPUT 和 NOT_FALSIFIABLE 都必须为 false：
	// 否则用户一直不补，预算被这些「待定」的假设占着。
	ConsumesBudget bool `json:"consumes_budget"`
}

// CheckFalsifiability 校验假设能否被证伪。
func CheckFalsifiability(
	h HypothesisDraft,
	metrics MetricSchemaSet,
	constraints []OptimizationConstraint,
) FalsifiabilityResult {
	// 指标不可观测 → 原理上无法验证
	if !metrics.Has(h.Falsification.Metric) {
		return FalsifiabilityResult{
			Status: FalsifiableNot,
			Reason: fmt.Sprintf("指标 %s 不在可观测集合内：这套系统无法验证此假设，补参数也没用",
				h.Falsification.Metric),
			ConsumesBudget: false,
		}
	}

	// 预期效果里的指标也要可观测
	for _, e := range h.ExpectedEffects {
		if !metrics.Has(e.Metric) {
			return FalsifiabilityResult{
				Status:         FalsifiableNot,
				Reason:         fmt.Sprintf("预期指标 %s 不可观测", e.Metric),
				ConsumesBudget: false,
			}
		}
	}

	// 硬约束冲突 → 不可执行
	for _, c := range constraints {
		if c.Hard {
			return FalsifiabilityResult{
				Status:         FalsifiableNot,
				Reason:         fmt.Sprintf("与硬约束冲突（%s）：%s", c.Kind, c.Detail),
				ConsumesBudget: false,
			}
		}
	}

	// 缺阈值 → 用户可补
	if h.Falsification.Threshold <= 0 {
		return FalsifiabilityResult{
			Status: FalsifiableNeedsUserInput,
			Reason: fmt.Sprintf("指标 %s 缺判定阈值：降/升多少才算改进？这个值需要用户确认",
				h.Falsification.Metric),
			ConsumesBudget: false,
		}
	}

	// 缺样本数 → 用户可补
	if h.Falsification.RequiredSamples <= 0 {
		return FalsifiabilityResult{
			Status:         FalsifiableNeedsUserInput,
			Reason:         "缺最少样本数：样本不足时统计检不出真实差异",
			ConsumesBudget: false,
		}
	}

	return FalsifiabilityResult{
		Status:         Falsifiable,
		Reason:         "规则完整可执行",
		ConsumesBudget: true,
	}
}

// ============================================================
// 风险评估
// ============================================================

// RiskLevel 是风险等级。
type RiskLevel string

const (
	RiskLow    RiskLevel = "LOW"
	RiskMedium RiskLevel = "MEDIUM"
	RiskHigh   RiskLevel = "HIGH"
	RiskReject RiskLevel = "REJECT"
)

// BlastRadius 是影响面。
type BlastRadius string

const (
	// BlastProcess 只影响本进程。
	BlastProcess BlastRadius = "PROCESS"
	// BlastService 影响整个服务。
	BlastService BlastRadius = "SERVICE"
	// BlastDependency 影响外部依赖（下游/上游）。
	BlastDependency BlastRadius = "DEPENDENCY"
	// BlastGlobal 影响全局（共享存储、配置中心）。
	BlastGlobal BlastRadius = "GLOBAL"
)

// RiskInput 是风险评估输入。
type RiskInput struct {
	ChangeType         ChangeType  `json:"change_type"`
	Reversible         bool        `json:"reversible"`
	CorrectnessCov     bool        `json:"correctness_coverage"`
	AffectsCorrectness bool        `json:"affects_correctness"`
	BlastRadius        BlastRadius `json:"blast_radius"`
	// BuildComplexity 是构建复杂度（源码变更通常更高）。
	BuildComplexity RiskLevel `json:"build_complexity,omitempty"`
}

// RiskAssessment 是风险评估结果。
type RiskAssessment struct {
	Reversibility     RiskLevel `json:"reversibility"`
	CorrectnessImpact RiskLevel `json:"correctness_impact"`
	BlastRadiusLevel  RiskLevel `json:"blast_radius"`
	Total             RiskLevel `json:"total"`
	RequiredApproval  bool      `json:"required_approval"`
	Reason            string    `json:"reason,omitempty"`
}

// AssessRisk 评估变更风险。
//
// 三条硬规则（不可通过审批放行）：
//
//	① 不可回滚                        → REJECT
//	② 影响正确性但无独立校验           → REJECT
//	③ 影响全局（共享存储/配置中心）     → REJECT 或审批
//
// 为什么「不可回滚」不接受审批放行：
// 审批解决的是「谁同意承担风险」，而不是「回不去」这件事。
// 一旦效果不好，环境永久脏了 —— 之后所有实验都在脏环境上跑。
func AssessRisk(in RiskInput) RiskAssessment {
	r := RiskAssessment{}

	r.Reversibility = RiskLow
	if !in.Reversible {
		r.Reversibility = RiskReject
	}

	r.CorrectnessImpact = RiskLow
	if in.AffectsCorrectness {
		if in.CorrectnessCov {
			r.CorrectnessImpact = RiskMedium
		} else {
			r.CorrectnessImpact = RiskReject
		}
	}

	switch in.BlastRadius {
	case BlastProcess:
		r.BlastRadiusLevel = RiskLow
	case BlastService:
		r.BlastRadiusLevel = RiskMedium
	case BlastDependency:
		r.BlastRadiusLevel = RiskHigh
	case BlastGlobal:
		r.BlastRadiusLevel = RiskReject
	default:
		r.BlastRadiusLevel = RiskMedium
	}

	// 硬拒
	if r.Reversibility == RiskReject {
		r.Total = RiskReject
		r.Reason = "不可回滚：审批无法解决「回不去」，一旦效果不好环境永久脏了"
		r.RequiredApproval = false
		return r
	}
	if r.CorrectnessImpact == RiskReject {
		r.Total = RiskReject
		r.Reason = "影响正确性但无独立校验：实验结果不可信 —— 可能快了但结果错了"
		return r
	}
	if r.BlastRadiusLevel == RiskReject {
		r.Total = RiskReject
		r.Reason = "影响全局（共享存储/配置中心）：一次实验会波及所有使用方"
		return r
	}

	// 取最高等级
	r.Total = RiskLow
	for _, l := range []RiskLevel{r.Reversibility, r.CorrectnessImpact, r.BlastRadiusLevel} {
		if riskOrder(l) > riskOrder(r.Total) {
			r.Total = l
		}
	}

	// 高风险需要审批
	r.RequiredApproval = r.Total == RiskHigh
	return r
}

func riskOrder(l RiskLevel) int {
	switch l {
	case RiskLow:
		return 1
	case RiskMedium:
		return 2
	case RiskHigh:
		return 3
	case RiskReject:
		return 4
	}
	return 0
}

// ============================================================
// 去重（节点 3 的一部分）
// ============================================================

// DuplicateHypothesis 是一条被判定为重复的假设。
type DuplicateHypothesis struct {
	Hypothesis  HypothesisDraft `json:"hypothesis"`
	DuplicateOf string          `json:"duplicate_of,omitempty"`
	Reason      string          `json:"reason"`
	// ConsumesBudget 恒为 false。
	ConsumesBudget bool `json:"consumes_budget"`
}

// DedupeResult 是去重结果。
type DedupeResult struct {
	Unique     []HypothesisDraft     `json:"unique"`
	Duplicates []DuplicateHypothesis `json:"duplicates"`
}

// DedupeHypotheses 去除重复假设（批内重复 + 与历史重复）。
//
// 「重复」按 CandidateChange.Fingerprint 判定，而不是按假设 ID 或 Claim 文本：
// 同一个变更可以用不同措辞描述，而 ID 是生成时随机分配的。
// 按文本去重会漏掉「换了说法但本质相同」的假设，按 ID 去重则完全无效。
func DedupeHypotheses(drafts []HypothesisDraft, history []CandidateChange) DedupeResult {
	res := DedupeResult{}
	seen := map[string]string{} // fingerprint → hypothesis ID

	// 历史指纹
	for _, h := range history {
		seen[h.Fingerprint()] = "HISTORY"
	}

	for _, d := range drafts {
		fp := d.Change.Fingerprint()
		if prev, ok := seen[fp]; ok {
			reason := fmt.Sprintf("与批内假设 %s 等价（指纹相同）", prev)
			if prev == "HISTORY" {
				reason = "该变更已在历史实验中试过：再试一次几乎必然得到同样结论"
			}
			res.Duplicates = append(res.Duplicates, DuplicateHypothesis{
				Hypothesis:     d,
				DuplicateOf:    prev,
				Reason:         reason,
				ConsumesBudget: false,
			})
			continue
		}
		seen[fp] = d.ID
		res.Unique = append(res.Unique, d)
	}

	return res
}

// ============================================================
// 对外出口
// ============================================================

// HypothesisRule 是一条规则说明。
type HypothesisRule struct {
	Subject string `json:"subject"`
	Rule    string `json:"rule"`
	Why     string `json:"why"`
}

// HypothesisValidationPlan 是节点 3-6 的对外说明。
type HypothesisValidationPlan struct {
	ChangeTypes    []string         `json:"change_types"`
	Falsifiability []string         `json:"falsifiability_statuses"`
	RiskLevels     []string         `json:"risk_levels"`
	Rules          []HypothesisRule `json:"rules"`
}

// BuildHypothesisValidationPlan 返回假设校验规则说明。
func BuildHypothesisValidationPlan() HypothesisValidationPlan {
	_ = ValidateHypothesis(HypothesisDraft{}, HypothesisContract{}, adapter.CapabilityProfile{})
	_ = CheckFalsifiability(HypothesisDraft{}, MetricSchemaSet{}, nil)
	_ = AssessRisk(RiskInput{})
	_ = DedupeHypotheses(nil, nil)

	return HypothesisValidationPlan{
		ChangeTypes: []string{
			string(ChangeParameter), string(ChangeConfig), string(ChangeRuntime),
			string(ChangeSource), string(ChangeArtifact),
		},
		Falsifiability: []string{
			string(Falsifiable), string(FalsifiableNeedsUserInput), string(FalsifiableNot),
		},
		RiskLevels: []string{string(RiskLow), string(RiskMedium), string(RiskHigh), string(RiskReject)},
		Rules: []HypothesisRule{
			{
				Subject: "可观测指标",
				Rule:    "每条假设必须声明至少一个可观测指标，且必须给方向",
				Why:     "「改这里会更快」不是假设，是愿望。没方向则「改进」这个词没有定义",
			},
			{
				Subject: "机制说明",
				Rule:    "必须有机制；探索性假设可豁免但须显式标记 Exploratory",
				Why:     "没机制的假设无法从失败中学习 —— 失败了不知道为什么，下一组还会生成同样的假设",
			},
			{
				Subject: "变更类型与能力位",
				Rule:    "SOURCE 需「可写 + 能构建」双条件；ARTIFACT 需 BuildModeArtifact；CONFIG 需非 NONE",
				Why:     "只判「可写」不够：能写文件但没法构建，改出来的源码不会变成可执行物，实验跑的还是旧程序 —— 结论会是「改这个没用」",
			},
			{
				Subject: "参数搜索空间",
				Rule:    "参数变更的参数名必须出现在 ValidatedParameters 内",
				Why:     "DECLARED/OBSERVED 的参数程序可能根本不读，那类实验会得出「改这个没用」的错误结论",
			},
			{
				Subject: "NEEDS_USER_INPUT",
				Rule:    "缺阈值/样本数 → NEEDS_USER_INPUT，不消耗预算、不创建候选",
				Why:     "这些参数用户知道，补上就能用，直接拒等于把可解问题当不可解；但不消耗预算，否则用户一直不补就把预算占着",
			},
			{
				Subject: "NOT_FALSIFIABLE",
				Rule:    "指标不可观测或与硬约束冲突 → NOT_FALSIFIABLE，拒绝",
				Why:     "补参数也没用 —— 这个假设在这套系统里无法验证",
			},
			{
				Subject: "风险硬拒",
				Rule:    "不可回滚 / 影响正确性但无校验 / 影响全局 → REJECT，不接受审批放行",
				Why:     "审批解决的是「谁同意承担风险」，而不是「回不去」这件事。一旦效果不好环境永久脏了",
			},
			{
				Subject: "去重按指纹",
				Rule:    "按 CandidateChange.Fingerprint 去重，含历史已试过的变更",
				Why:     "同一个变更可用不同措辞描述，按文本去重会漏；ID 是随机分配的，按 ID 去重完全无效",
			},
		},
	}
}
