package adapter

// P2 演进契约与候选准入判定。
//
// 本文件是 P2 的中性核心：只放类型、契约合法性校验、规范化、深拷贝、指纹与
// 唯一准入判定函数，不认识任何产品 ID（产品声明由各 Adapter 的 DefaultProgram()
// 生产，bootstrap 只做汇总接线）。
//
// 规格依据：docs/governance/p2-design.md §3.1 / §3.2 / §3.3。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// EvolutionLevel 是演进层级 L1..L5。
//
// 注意：它与 CapabilityLevel（L0..L4）不同源、不同值域，不得互相赋值或比较。
type EvolutionLevel string

const (
	LevelL1 EvolutionLevel = "L1"
	LevelL2 EvolutionLevel = "L2"
	LevelL3 EvolutionLevel = "L3"
	LevelL4 EvolutionLevel = "L4"
	LevelL5 EvolutionLevel = "L5"
)

// ParseEvolutionLevel 解析层级字符串；空值或词表外值返回 false。
func ParseEvolutionLevel(s string) (EvolutionLevel, bool) {
	l := EvolutionLevel(strings.ToUpper(strings.TrimSpace(s)))
	switch l {
	case LevelL1, LevelL2, LevelL3, LevelL4, LevelL5:
		return l, true
	}
	return "", false
}

// Rank 返回层级的序数（L1=1 .. L5=5）；非法值返回 0。
func (l EvolutionLevel) Rank() int {
	switch l {
	case LevelL1:
		return 1
	case LevelL2:
		return 2
	case LevelL3:
		return 3
	case LevelL4:
		return 4
	case LevelL5:
		return 5
	}
	return 0
}

// ChangeKind 是候选变更的类型；取值与 controlplane.ChangeType 的字符串一致。
type ChangeKind string

const (
	ChangeParameter ChangeKind = "PARAMETER"
	ChangeConfig    ChangeKind = "CONFIG"
	ChangeRuntime   ChangeKind = "RUNTIME"
	ChangeSource    ChangeKind = "SOURCE"
	ChangeArtifact  ChangeKind = "ARTIFACT"
)

// Valid 报告 ChangeKind 是否在词表内。
func (k ChangeKind) Valid() bool {
	switch k {
	case ChangeParameter, ChangeConfig, ChangeRuntime, ChangeSource, ChangeArtifact:
		return true
	}
	return false
}

// MinLevel 返回该变更类型的保守下界。
//
// 只用于展示 / 下界校验，不得作为 AdmissionFacts.Level 的缺省值参与判定 ⑤；
// 实际层级必须由 G2 从实际候选 + 冻结 schema 确定（§3.2.3 规则 6）。
func (k ChangeKind) MinLevel() EvolutionLevel {
	switch k {
	case ChangeParameter, ChangeConfig, ChangeRuntime:
		return LevelL1
	case ChangeSource:
		return LevelL2
	case ChangeArtifact:
		return LevelL3
	}
	return LevelL5
}

// TargetKind 是「禁止修改的边界」的目标类别。
type TargetKind string

const (
	TargetParam    TargetKind = "PARAM"
	TargetPath     TargetKind = "PATH"
	TargetModule   TargetKind = "MODULE"
	TargetTopology TargetKind = "TOPOLOGY"
)

// Valid 报告 TargetKind 是否在词表内。
func (t TargetKind) Valid() bool {
	switch t {
	case TargetParam, TargetPath, TargetModule, TargetTopology:
		return true
	}
	return false
}

// ForbiddenTarget 是一条禁止修改的边界。
type ForbiddenTarget struct {
	Kind  TargetKind `json:"kind"`
	Value string     `json:"value"`
}

// PriorRequirement 是绑定层级与变更类型的先验要求。
type PriorRequirement struct {
	Level       EvolutionLevel `json:"level"`
	ChangeTypes []string       `json:"change_types"`
	Items       []string       `json:"items"`
}

// EvolutionContract 是程序声明的演进契约（六项字段）。
//
// 唯一权威副本是 model.ProgramRegistry 的 JSONB 列；代码里的 programDef.Evolution
// 只作种子 / 缺失回填。契约 Version 与 program_registry 的独立行版本列是两个量，
// 契约 Version 不参与 CAS / ETag / If-Match。
type EvolutionContract struct {
	Version int    `json:"version"`
	Hash    string `json:"hash"`

	Declared             bool                            `json:"declared"`
	MaxLevel             EvolutionLevel                  `json:"max_level"`
	Scopes               []string                        `json:"scopes"`
	AllowedChangeTypes   []string                        `json:"allowed_change_types"`
	ForbiddenTargets     []ForbiddenTarget               `json:"forbidden_targets"`
	VerificationByLevel  map[string]string               `json:"verification_by_level"`
	ApprovedVerification map[string]ApprovedVerification `json:"approved_verification,omitempty"`
	Priors               []PriorRequirement              `json:"priors"`
	ApprovalLevel        string                          `json:"approval_level"`
	ApprovalRoles        []string                        `json:"approval_roles"`
}

// AdmissionFacts 只由 G2 产出并冻结；字段由 Q1 给定，不新增。
type AdmissionFacts struct {
	Kind          ChangeKind
	Level         EvolutionLevel
	TouchedScopes []string
	Targets       []ForbiddenTarget
}

// FrozenContract 是任务创建时冻结的契约副本。
type FrozenContract struct {
	Verification     *FrozenVerification `json:"verification,omitempty"`
	VerificationHash string              `json:"verification_hash,omitempty"`
	Version          int
	Hash             string
	Body             EvolutionContract
}

// Declared 返回冻结契约是否为显式声明。
func (f FrozenContract) Declared() bool { return f.Body.Declared }

// PayloadBinding 绑定「事实 ↔ 实际执行载荷」。
type PayloadBinding struct {
	VerificationHash string `json:"verification_hash,omitempty"`
	ContractHash     string
	FactsHash        string
	PayloadHash      string
	Writes           []ForbiddenTarget
}

// AdmissionStage 三值闭合，不允许空值。
type AdmissionStage string

const (
	StageBranch    AdmissionStage = "STAGE_BRANCH"
	StagePrescreen AdmissionStage = "STAGE_PRESCREEN"
	StageExecution AdmissionStage = "STAGE_EXECUTION"
)

// AdmissionRequest 是一次准入判定的完整输入。
type AdmissionRequest struct {
	Contract FrozenContract
	Facts    AdmissionFacts
	Binding  PayloadBinding
	Stage    AdmissionStage
}

// AdmissionVerdict 是准入三态：PASS / REJECTED / INVALID。
type AdmissionVerdict string

const (
	VerdictPass     AdmissionVerdict = "PASS"
	VerdictRejected AdmissionVerdict = "REJECTED"
	VerdictInvalid  AdmissionVerdict = "INVALID"
)

// 判定失败码（唯一字面量落点，M-I / M-F / M-X / M-Y 等变异按此定位）。
const (
	CodeStageMissing       = "STAGE_MISSING"
	CodeDeclarationInvalid = "DECLARATION_INVALID"
	CodeKindUnknown        = "KIND_UNKNOWN"
	CodeLevelUnknown       = "LEVEL_UNKNOWN"
	CodeFactsIncomplete    = "FACTS_INCOMPLETE"
	CodeLevelAboveCeiling  = "LEVEL_ABOVE_CEILING"
	CodeKindNotAllowed     = "KIND_NOT_ALLOWED"
	CodeScopeNotAllowed    = "SCOPE_NOT_ALLOWED"
	CodeForbiddenTarget    = "FORBIDDEN_TARGET"
	CodeBindingMismatch    = "BINDING_MISMATCH"
)

// Admission 是判定结果。
type Admission struct {
	Verdict        AdmissionVerdict
	Code           string
	Reason         string
	EffectiveLevel EvolutionLevel
	Declared       bool
}

// 合法词表。
var (
	scopeVocabulary = map[string]bool{
		"runtime": true,
		"env":     true,
		"jvm":     true,
		"build":   true,
		"dynamic": true,
	}
	approvalVocabulary = map[string]bool{
		"create_program": true,
		"approve":        true,
	}
)

// ConservativeDefaultContract 返回「未声明」程序的保守默认契约：
// Declared=false、L1、只允许 PARAMETER/CONFIG。
//
// 未声明只跳过 ⑦/⑧（用空集合反证越界）；⑤/⑥/④ 仍照常执行，①②照常执行。
func ConservativeDefaultContract() EvolutionContract {
	return conservativeDefaultBody()
}

// conservativeDefaultBody 是 ConservativeDefaultContract 的实际内容，
// 单独成函数是为了让 M-H 能只替换返回体、保留函数签名。
func conservativeDefaultBody() EvolutionContract {
	return EvolutionContract{
		Declared:           false,
		MaxLevel:           LevelL1,
		AllowedChangeTypes: []string{string(ChangeParameter), string(ChangeConfig)},
	}
}

// unlimitedContractBody 是 M-H 使用的「不限」契约（全部层级、全部变更类型、全部作用域）。
func unlimitedContractBody() EvolutionContract {
	return EvolutionContract{
		Declared:           false,
		MaxLevel:           LevelL5,
		AllowedChangeTypes: []string{"PARAMETER", "CONFIG", "RUNTIME", "SOURCE", "ARTIFACT"},
		Scopes:             []string{"runtime", "env", "jvm", "build", "dynamic"},
	}
}

// CloneEvolutionContract 深拷贝契约（含切片与 map）。
func CloneEvolutionContract(c EvolutionContract) EvolutionContract {
	out := c
	out.Scopes = append([]string(nil), c.Scopes...)
	out.AllowedChangeTypes = append([]string(nil), c.AllowedChangeTypes...)
	out.ForbiddenTargets = append([]ForbiddenTarget(nil), c.ForbiddenTargets...)
	out.ApprovalRoles = append([]string(nil), c.ApprovalRoles...)
	if c.ApprovedVerification != nil {
		out.ApprovedVerification = make(map[string]ApprovedVerification, len(c.ApprovedVerification))
		for id, rec := range c.ApprovedVerification {
			rec.Definition = rec.Definition.clone()
			out.ApprovedVerification[id] = rec
		}
	}
	if c.VerificationByLevel != nil {
		out.VerificationByLevel = make(map[string]string, len(c.VerificationByLevel))
		for k, v := range c.VerificationByLevel {
			out.VerificationByLevel[k] = v
		}
	}
	if c.Priors != nil {
		out.Priors = make([]PriorRequirement, len(c.Priors))
		for i, p := range c.Priors {
			out.Priors[i] = p
			out.Priors[i].ChangeTypes = append([]string(nil), p.ChangeTypes...)
			out.Priors[i].Items = append([]string(nil), p.Items...)
		}
	}
	return out
}

// CanonicalJSON 产出确定性 JSON：字段顺序由结构体固定、map key 由 encoding/json
// 排序、不转义 HTML、末尾无换行。调用方不得各自 json.Marshal 契约。
func CanonicalJSON(v interface{}) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// ContractHash 返回契约内容的 canonical SHA-256（十六进制）。
func ContractHash(c EvolutionContract) string {
	cc := normalizeContractForHash(c)
	cc.Hash = "" // Hash 不参与自身计算
	b, err := CanonicalJSON(cc)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// FactsHash 返回冻结事实集合的 canonical SHA-256。
func FactsHash(f AdmissionFacts) string {
	ff := f
	ff.TouchedScopes = normalizeStringSet(f.TouchedScopes)
	ff.Targets = normalizeTargets(f.Targets)
	b, err := CanonicalJSON(ff)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// normalizeContractForHash 规范化参与指纹的集合，并把 nil 切片统一成空切片。
func normalizeContractForHash(c EvolutionContract) EvolutionContract {
	out := CloneEvolutionContract(c)
	out.Scopes = normalizeStringSet(out.Scopes)
	out.AllowedChangeTypes = normalizeStringSet(out.AllowedChangeTypes)
	out.ForbiddenTargets = normalizeTargets(out.ForbiddenTargets)
	out.ApprovalRoles = normalizeStringSet(out.ApprovalRoles)
	if out.VerificationByLevel == nil {
		out.VerificationByLevel = map[string]string{}
	}
	for i := range out.Priors {
		out.Priors[i].ChangeTypes = normalizeStringSet(out.Priors[i].ChangeTypes)
		out.Priors[i].Items = normalizeStringSet(out.Priors[i].Items)
	}
	return out
}

// normalizeStringSet 去重并按字节序排序；nil 返回空切片。
func normalizeStringSet(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := append([]string(nil), in...)
	sort.Strings(out)
	uniq := out[:0]
	for _, s := range out {
		if len(uniq) == 0 || uniq[len(uniq)-1] != s {
			uniq = append(uniq, s)
		}
	}
	return uniq
}

// normalizeTargets 去重并按 (kind,value) 排序；nil 返回空切片。
func normalizeTargets(in []ForbiddenTarget) []ForbiddenTarget {
	if len(in) == 0 {
		return []ForbiddenTarget{}
	}
	out := append([]ForbiddenTarget(nil), in...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Value < out[j].Value
	})
	uniq := out[:0]
	for _, t := range out {
		if len(uniq) == 0 || uniq[len(uniq)-1] != t {
			uniq = append(uniq, t)
		}
	}
	return uniq
}

// normalizeAdmissionSets 在判定前统一规范化所有输入集合（§3.2.3 规则 2）。
func normalizeAdmissionSets(req AdmissionRequest) AdmissionRequest {
	req.Facts.TouchedScopes = normalizeStringSet(req.Facts.TouchedScopes)
	req.Facts.Targets = normalizeTargets(req.Facts.Targets)
	req.Binding.Writes = normalizeTargets(req.Binding.Writes)
	req.Contract.Body.Scopes = normalizeStringSet(req.Contract.Body.Scopes)
	req.Contract.Body.ForbiddenTargets = normalizeTargets(req.Contract.Body.ForbiddenTargets)
	return req
}

// validateDeclaration 校验声明（§3.2.3 规则 4）。Declared=false 跳过。
func validateDeclaration(c EvolutionContract) error {
	if !c.Declared {
		return nil
	}
	if err := validateDeclarationFields(c); err != nil {
		return err
	}
	return nil
}

// validateDeclarationFields 是五項合法性 + 禁止边界词表校验。
// 单独成函数是为了让 M-AC 只删调用、保留 validateDeclaration 的 Declared 分支。
func validateDeclarationFields(c EvolutionContract) error {
	maxLevel, ok := ParseEvolutionLevel(string(c.MaxLevel))
	if !ok {
		return fmt.Errorf("MaxLevel 非法: %q", c.MaxLevel)
	}
	if len(c.AllowedChangeTypes) == 0 {
		return fmt.Errorf("AllowedChangeTypes 为空")
	}
	for _, k := range c.AllowedChangeTypes {
		if !ChangeKind(k).Valid() {
			return fmt.Errorf("AllowedChangeTypes 含非法值: %q", k)
		}
	}
	if len(c.Scopes) == 0 {
		return fmt.Errorf("Scopes 为空")
	}
	for _, s := range c.Scopes {
		if !scopeVocabulary[s] {
			return fmt.Errorf("Scopes 含非法值: %q", s)
		}
	}
	if len(c.VerificationByLevel) == 0 {
		return fmt.Errorf("VerificationByLevel 为空")
	}
	for k, v := range c.VerificationByLevel {
		if _, ok := ParseEvolutionLevel(k); !ok {
			return fmt.Errorf("VerificationByLevel 含非法层级: %q", k)
		}
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("VerificationByLevel[%q] 为空", k)
		}
		if _, err := c.ResolveVerification(EvolutionLevel(k)); err != nil {
			return err
		}
	}
	if _, ok := c.VerificationByLevel[string(maxLevel)]; !ok {
		return fmt.Errorf("VerificationByLevel 未覆盖 MaxLevel %q", maxLevel)
	}
	if !approvalVocabulary[c.ApprovalLevel] {
		return fmt.Errorf("ApprovalLevel 非法: %q", c.ApprovalLevel)
	}
	for _, t := range c.ForbiddenTargets {
		if !t.Kind.Valid() {
			return fmt.Errorf("ForbiddenTargets 含非法 Kind: %q", t.Kind)
		}
		if strings.TrimSpace(t.Value) == "" {
			return fmt.Errorf("ForbiddenTargets 含空 Value")
		}
		if t.Kind == TargetPath {
			if _, err := normalizeTargetValue(t.Kind, t.Value); err != nil {
				return fmt.Errorf("ForbiddenTargets PATH 非法: %q: %w", t.Value, err)
			}
		}
	}
	return nil
}

// normalizeTargetValue 按 TargetKind 规范化目标值（§3.2.3 规则 3）。
func normalizeTargetValue(kind TargetKind, value string) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", fmt.Errorf("空值")
	}
	switch kind {
	case TargetPath:
		v = strings.ReplaceAll(v, "\\", "/")
		if strings.HasPrefix(v, "/") {
			return "", fmt.Errorf("绝对路径")
		}
		if v == ".." || strings.HasPrefix(v, "../") || strings.Contains(v, "/../") {
			return "", fmt.Errorf("路径上跳")
		}
		v = path.Clean(v)
		if v == "." || v == ".." || strings.HasPrefix(v, "../") {
			return "", fmt.Errorf("路径非法")
		}
		return strings.TrimSuffix(v, "/"), nil
	case TargetParam, TargetModule, TargetTopology:
		return strings.ToLower(v), nil
	default:
		return "", fmt.Errorf("非法 TargetKind: %q", kind)
	}
}

// matchForbidden 返回第一个命中的禁止边界（按规范化后精确 / 目录前缀匹配）。
func matchForbidden(targets, forbidden []ForbiddenTarget) (ForbiddenTarget, bool) {
	for _, t := range targets {
		tv, err := normalizeTargetValue(t.Kind, t.Value)
		if err != nil {
			continue
		}
		for _, f := range forbidden {
			if f.Kind != t.Kind {
				continue
			}
			fv, err := normalizeTargetValue(f.Kind, f.Value)
			if err != nil {
				continue
			}
			switch f.Kind {
			case TargetPath:
				if tv == fv || strings.HasPrefix(tv, fv+"/") {
					return f, true
				}
			default:
				if tv == fv {
					return f, true
				}
			}
		}
	}
	return ForbiddenTarget{}, false
}

// scopesSubset 报告 facts 的每个 scope 是否都在契约允许集合内。
func scopesSubset(facts, allowed []string) bool {
	return firstScopeNotAllowed(facts, allowed) == ""
}

// firstScopeNotAllowed 返回排序后第一个不被允许的 scope；全部允许时返回空串。
// reason 引用它，保证乱序输入得到字节级相同的结果（T18 / M-P）。
func firstScopeNotAllowed(facts, allowed []string) string {
	allow := make(map[string]bool, len(allowed))
	for _, s := range allowed {
		allow[s] = true
	}
	for _, s := range facts {
		if !allow[s] {
			return s
		}
	}
	return ""
}

// factsComplete 检查 ④ 事实完整性（仅 G2/G3）。
func factsComplete(req AdmissionRequest) error {
	if len(req.Facts.TouchedScopes) == 0 {
		return fmt.Errorf("TouchedScopes 为空")
	}
	for _, s := range req.Facts.TouchedScopes {
		if !scopeVocabulary[s] {
			return fmt.Errorf("TouchedScopes 含未知 scope: %q", s)
		}
	}
	if len(req.Facts.Targets) == 0 {
		return fmt.Errorf("Targets 为空")
	}
	if err := validateTargets(req.Facts.Targets); err != nil {
		return err
	}
	if len(req.Binding.Writes) == 0 {
		return fmt.Errorf("PayloadBinding.Writes 为空")
	}
	return validateTargets(req.Binding.Writes)
}

func validateTargets(targets []ForbiddenTarget) error {
	for _, t := range targets {
		if !t.Kind.Valid() {
			return fmt.Errorf("目标含非法 Kind: %q", t.Kind)
		}
		if _, err := normalizeTargetValue(t.Kind, t.Value); err != nil {
			return fmt.Errorf("目标 %s=%q 非法: %w", t.Kind, t.Value, err)
		}
	}
	return nil
}

// bindingAligned 检查 ⑨ G3：事实与载荷绑定对齐。
func bindingAligned(req AdmissionRequest) error {
	if req.Binding.ContractHash != req.Contract.Hash {
		return fmt.Errorf("ContractHash 不匹配")
	}
	if req.Binding.FactsHash != FactsHash(req.Facts) {
		return fmt.Errorf("FactsHash 不匹配")
	}
	if strings.TrimSpace(req.Binding.PayloadHash) == "" {
		return fmt.Errorf("PayloadHash 为空")
	}
	if !sameTargetSet(req.Facts.Targets, req.Binding.Writes) {
		return fmt.Errorf("事实 Targets 与实际 Writes 不一致")
	}
	return nil
}

func sameTargetSet(a, b []ForbiddenTarget) bool {
	aa := normalizeTargets(a)
	bb := normalizeTargets(b)
	if len(aa) != len(bb) {
		return false
	}
	for i := range aa {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}

// validStage 报告 stage 是否为三值之一。
func validStage(stage AdmissionStage) bool {
	switch stage {
	case StageBranch, StagePrescreen, StageExecution:
		return true
	}
	return false
}

// factsStageApplies 报告 ④ 事实完整性检查是否适用于该阶段：仅 G2/G3。
func factsStageApplies(stage AdmissionStage) bool {
	return stage == StagePrescreen || stage == StageExecution
}

// checkLevelCeiling 执行判定 ⑤；命中返回非 nil。
func checkLevelCeiling(req AdmissionRequest, level EvolutionLevel) *Admission {
	maxLevel := req.Contract.Body.MaxLevel
	if level.Rank() > maxLevel.Rank() {
		adm := Admission{
			Verdict:        VerdictRejected,
			Code:           CodeLevelAboveCeiling,
			Reason:         fmt.Sprintf("候选层级 %s 超过天花板 %s", level, maxLevel),
			EffectiveLevel: level,
			Declared:       req.Contract.Body.Declared,
		}
		return &adm
	}
	return nil
}

// checkScopeAndTarget 执行判定 ⑦/⑧；未声明契约跳过。
func checkScopeAndTarget(req AdmissionRequest) (Admission, bool) {
	if !req.Contract.Declared() {
		return Admission{}, false
	}
	if bad := firstScopeNotAllowed(req.Facts.TouchedScopes, req.Contract.Body.Scopes); bad != "" {
		return Admission{
			Verdict:        VerdictRejected,
			Code:           CodeScopeNotAllowed,
			Reason:         fmt.Sprintf("候选作用域 %s 不在契约允许集合内（候选 %d 个，允许 %d 个）", bad, len(req.Facts.TouchedScopes), len(req.Contract.Body.Scopes)),
			EffectiveLevel: req.Facts.Level,
			Declared:       req.Contract.Body.Declared,
		}, true
	}
	if t, ok := matchForbidden(req.Facts.Targets, req.Contract.Body.ForbiddenTargets); ok {
		return Admission{
			Verdict:        VerdictRejected,
			Code:           CodeForbiddenTarget,
			Reason:         fmt.Sprintf("候选修改了禁止边界 %s=%s", t.Kind, t.Value),
			EffectiveLevel: req.Facts.Level,
			Declared:       req.Contract.Body.Declared,
		}, true
	}
	return Admission{}, false
}

// AdmitCandidate 是唯一准入判定函数（§3.2.2 的 ①→⑨ 固定顺序）。
//
// 阶段从 req.Stage 读，签名不因 P3 而变；G1 只执行 ①②⑤⑥，
// G2/G3 另执行 ③④⑦⑧，G3 再执行 ⑨。
func AdmitCandidate(req AdmissionRequest) Admission {
	req = normalizeAdmissionSets(req)

	if !validStage(req.Stage) {
		return Admission{
			Verdict:  VerdictInvalid,
			Code:     CodeStageMissing,
			Reason:   "AdmissionStage 缺失或不在三值词表内",
			Declared: req.Contract.Body.Declared,
		}
	}

	// ① 冻结契约 Version/Hash 一致 + 契约自校验。
	if req.Contract.Version != req.Contract.Body.Version || req.Contract.Hash != ContractHash(req.Contract.Body) {
		return Admission{
			Verdict:  VerdictInvalid,
			Code:     CodeDeclarationInvalid,
			Reason:   "冻结契约 Version/Hash 与契约正文不一致",
			Declared: req.Contract.Body.Declared,
		}
	}
	if err := validateDeclaration(req.Contract.Body); err != nil {
		return Admission{
			Verdict:  VerdictInvalid,
			Code:     CodeDeclarationInvalid,
			Reason:   err.Error(),
			Declared: req.Contract.Body.Declared,
		}
	}

	if err := req.Contract.CheckVerification(); err != nil {
		return Admission{Verdict: VerdictInvalid, Code: CodeDeclarationInvalid, Reason: err.Error(), Declared: req.Contract.Declared()}
	}

	// ② Kind 合法。
	if !req.Facts.Kind.Valid() {
		return Admission{
			Verdict:  VerdictInvalid,
			Code:     CodeKindUnknown,
			Reason:   fmt.Sprintf("候选变更类型非法: %q", req.Facts.Kind),
			Declared: req.Contract.Body.Declared,
		}
	}

	// ③ 仅 G2/G3：G1 尚无候选，Level 由 G2 确定；这里用 L1 保守值参与 ⑤，
	// 不能把 MinLevel() 当实际层级。
	level := req.Facts.Level
	if req.Stage == StageBranch {
		if level == "" {
			level = LevelL1
		}
	} else {
		parsed, ok := ParseEvolutionLevel(string(level))
		if !ok {
			return Admission{
				Verdict:  VerdictInvalid,
				Code:     CodeLevelUnknown,
				Reason:   fmt.Sprintf("候选实际层级未知或非法: %q", level),
				Declared: req.Contract.Body.Declared,
			}
		}
		level = parsed
	}

	// ④ 仅 G2/G3（由 factsStageApplies 决定；M-AL 故意把它放宽到 G1）。
	if factsStageApplies(req.Stage) {
		if err := factsComplete(req); err != nil {
			return Admission{
				Verdict:        VerdictInvalid,
				Code:           CodeFactsIncomplete,
				Reason:         err.Error(),
				EffectiveLevel: level,
				Declared:       req.Contract.Body.Declared,
			}
		}
	}

	// ⑤ Level ≤ MaxLevel。
	if adm := checkLevelCeiling(req, level); adm != nil {
		return *adm
	}

	// ⑥ Kind ∈ AllowedChangeTypes。
	if !containsChangeKind(req.Contract.Body.AllowedChangeTypes, req.Facts.Kind) {
		return Admission{
			Verdict:        VerdictRejected,
			Code:           CodeKindNotAllowed,
			Reason:         fmt.Sprintf("候选变更类型 %s 不在契约允许集合内（允许 %d 类）", req.Facts.Kind, len(req.Contract.Body.AllowedChangeTypes)),
			EffectiveLevel: level,
			Declared:       req.Contract.Body.Declared,
		}
	}

	// ⑦⑧ 仅 G2/G3；未声明契约在 checkScopeAndTarget 内跳过。
	if factsStageApplies(req.Stage) {
		if adm, ok := checkScopeAndTarget(req); ok {
			return adm
		}
	}

	if factsStageApplies(req.Stage) {
		if req.Binding.VerificationHash != req.Contract.VerificationHash {
			return Admission{Verdict: VerdictRejected, Code: CodeBindingMismatch, Reason: "verification_hash differs from task", EffectiveLevel: level, Declared: req.Contract.Declared()}
		}
		policy, err := req.Contract.VerificationFor(level)
		if err == nil && policy != nil {
			err = policy.CheckFacts(req.Facts)
		}
		if err != nil {
			return Admission{Verdict: VerdictRejected, Code: CodeBindingMismatch, Reason: err.Error(), EffectiveLevel: level, Declared: req.Contract.Declared()}
		}
	}

	// ⑨ 仅 G3：事实与载荷绑定对齐。
	if req.Stage == StageExecution {
		if err := bindingAligned(req); err != nil {
			return Admission{
				Verdict:        VerdictRejected,
				Code:           CodeBindingMismatch,
				Reason:         err.Error(),
				EffectiveLevel: level,
				Declared:       req.Contract.Body.Declared,
			}
		}
	}

	return Admission{Verdict: VerdictPass, EffectiveLevel: level, Declared: req.Contract.Body.Declared}
}

// containsChangeKind 报告 kind 是否在 allowed 列表中。
func containsChangeKind(allowed []string, kind ChangeKind) bool {
	for _, k := range allowed {
		if ChangeKind(k) == kind {
			return true
		}
	}
	return false
}

// evolutionContractToMap 把契约转成 JSONB 可落库的 map。
//
// 数值用 json.Number 保留精确十进制，避免 float64 回推整型丢精度。
func evolutionContractToMap(c EvolutionContract) (map[string]interface{}, error) {
	b, err := CanonicalJSON(c)
	if err != nil {
		return nil, err
	}
	var m map[string]interface{}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

// evolutionContractFromMap 从 JSONB map 还原契约；整型字段走显式精确转换。
func evolutionContractFromMap(m map[string]interface{}) (EvolutionContract, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return EvolutionContract{}, err
	}
	var c EvolutionContract
	if err := json.Unmarshal(b, &c); err != nil {
		return EvolutionContract{}, err
	}
	// Version 走精确整型转换：JSONB number 先按 json.Number 保留，不能靠 float64 回推。
	if raw, ok := m["version"]; ok {
		v, err := numberToInt(raw)
		if err != nil {
			return EvolutionContract{}, err
		}
		c.Version = v
	}
	return c, nil
}

// EvolutionContractToMap 是 evolutionContractToMap 的导出入口（controlplane 消费）。
func EvolutionContractToMap(c EvolutionContract) (map[string]interface{}, error) {
	return evolutionContractToMap(c)
}

// EvolutionContractFromMap 是 evolutionContractFromMap 的导出入口（controlplane 消费）。
func EvolutionContractFromMap(m map[string]interface{}) (EvolutionContract, error) {
	return evolutionContractFromMap(m)
}

// WidensEvolutionContract compares the allowed levels, changes, scopes and
// targets using the same boundary semantics as candidate admission.
func WidensEvolutionContract(before, after EvolutionContract) bool {
	if !before.Declared {
		return false // first declaration
	}
	if after.MaxLevel.Rank() > before.MaxLevel.Rank() || !scopesSubset(after.Scopes, before.Scopes) {
		return true
	}
	for _, kind := range after.AllowedChangeTypes {
		if !containsChangeKind(before.AllowedChangeTypes, ChangeKind(kind)) {
			return true
		}
	}
	for _, target := range before.ForbiddenTargets {
		if _, covered := matchForbidden([]ForbiddenTarget{target}, after.ForbiddenTargets); !covered {
			return true
		}
	}
	return false
}

// ValidateDeclaration 是 validateDeclaration 的导出入口（T4 / controlplane 消费）。
func ValidateDeclaration(c EvolutionContract) error {
	return validateDeclaration(c)
}

// numberToInt 把 JSON number / int / int64 / float64 精确转 int。
func numberToInt(v interface{}) (int, error) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, err
		}
		return int(i), nil
	case float64:
		// A generic JSON decoder may already have rounded integers at this
		// boundary. Once rounded, the original version cannot be recovered.
		if n <= -(1<<53) || n >= 1<<53 {
			return 0, fmt.Errorf("契约版本超出 float64 精确整型范围: %v", n)
		}
		return int(n), nil
	case int:
		return n, nil
	case int64:
		return int(n), nil
	}
	return 0, fmt.Errorf("不支持的数值类型 %T", v)
}
