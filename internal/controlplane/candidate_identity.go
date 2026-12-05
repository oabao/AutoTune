package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// 本文件实现 ③ 的节点 2（候选身份与父子关系）与节点 4（冻结候选指纹）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §5
//
// 核心区分：
//
//	candidate_id   = 唯一实例 ID，允许同一逻辑候选有多个 retry
//	candidate_hash = 内容哈希，同一内容跨运行可相同
//
// 三层指纹各司其职（不重复）：
//
//	CandidateChange.Fingerprint()  语义表示，用于候选去重（粗筛）
//	ComputeCandidateHash()         候选完整内容哈希
//	optimizer.QuadHash             实验条件键（候选 + 契约 + 环境 + 数据）

// ============================================================
// 候选身份
// ============================================================

// CandidateIdentityKind 是候选身份类型。
type CandidateIdentityKind string

const (
	// LogicalCandidate 是逻辑候选（一个优化想法的实例）。
	LogicalCandidate CandidateIdentityKind = "LOGICAL"
	// RetryCandidate 是逻辑候选的重试版本（C1 → C1-R1 → C1-R2）。
	RetryCandidate CandidateIdentityKind = "RETRY"
)

// CandidateIdentity 是候选身份。
//
// C1 / C1-R1 / C1-R2 是同一个逻辑候选的三个尝试版本：
//
//	C1   : LogicalID=C1, RootID=C1, ParentID="",    RetryNo=0
//	C1-R1: LogicalID=C1, RootID=C1, ParentID=C1,    RetryNo=1
//	C1-R2: LogicalID=C1, RootID=C1, ParentID=C1-R1, RetryNo=2
type CandidateIdentity struct {
	CandidateID string `json:"candidate_id"`
	// LogicalID 是它所属的逻辑候选 ID。
	//
	// retry 沿用父的 LogicalID：它们不是新的优化想法。
	// 若 retry 产生新 LogicalID，② 会以为这是三个不同想法 ——
	// 候选计数虚增、预算被稀释，而「3 个候选全退步」
	// 实际是「1 个候选试了 3 次」。
	LogicalID string `json:"logical_id"`
	// RootID 是链路根（永远等于逻辑候选自身的 CandidateID）。
	RootID   string                `json:"root_id"`
	ParentID string                `json:"parent_id,omitempty"`
	RetryNo  int                   `json:"retry_no"`
	Kind     CandidateIdentityKind `json:"kind"`
}

// NewCandidateIdentity 生成逻辑候选身份。
//
// 确定性生成（不含随机、不含时间）：
// 不确定性会让「同一轮重跑」产生不同 candidate_id，
// 而已落库的候选就无法关联 —— 重放时对不上。
func NewCandidateIdentity(roundID string, ordinal int) CandidateIdentity {
	id := fmt.Sprintf("cand_%s_%d", roundID, ordinal)
	return CandidateIdentity{
		CandidateID: id,
		LogicalID:   id,
		RootID:      id,
		RetryNo:     0,
		Kind:        LogicalCandidate,
	}
}

// NewRetryIdentity 生成 retry 身份。
//
// retryNo 必须 > 0：0 表示逻辑候选本身，允许 0 会让
// 「retry」与「原候选」身份混淆。
func NewRetryIdentity(parent CandidateIdentity, retryNo int) (CandidateIdentity, error) {
	if parent.CandidateID == "" {
		return CandidateIdentity{}, fmt.Errorf("父候选缺 CandidateID")
	}
	if retryNo <= 0 {
		return CandidateIdentity{}, fmt.Errorf("retry 序号必须 > 0，实际 %d", retryNo)
	}

	return CandidateIdentity{
		CandidateID: fmt.Sprintf("%s-R%d", parent.CandidateID, retryNo),
		// 沿用父的 LogicalID 与 RootID
		LogicalID: parent.LogicalID,
		RootID:    parent.RootID,
		ParentID:  parent.CandidateID,
		RetryNo:   retryNo,
		Kind:      RetryCandidate,
	}, nil
}

// ValidateCandidateLineage 校验父子链。
//
// 四条规则：
//
//	① 逻辑候选不能有父
//	② retry 必须有父
//	③ retry 的 LogicalID 必须与父一致
//	④ 父必须属于同一条链（LogicalID 相同）
func ValidateCandidateLineage(c CandidateIdentity, parent *CandidateIdentity) error {
	if c.CandidateID == "" {
		return fmt.Errorf("缺 CandidateID")
	}

	switch c.Kind {
	case LogicalCandidate:
		if c.ParentID != "" {
			return fmt.Errorf("逻辑候选 %s 不应有父（实际 %q）", c.CandidateID, c.ParentID)
		}
		if c.RetryNo != 0 {
			return fmt.Errorf("逻辑候选的 RetryNo 应为 0，实际 %d", c.RetryNo)
		}
		if c.LogicalID != c.CandidateID {
			return fmt.Errorf("逻辑候选的 LogicalID 应等于自身，实际 %s vs %s", c.LogicalID, c.CandidateID)
		}
		return nil

	case RetryCandidate:
		if c.ParentID == "" {
			return fmt.Errorf("retry %s 必须有父", c.CandidateID)
		}
		if parent == nil {
			return fmt.Errorf("retry %s 缺父候选信息，无法校验链路", c.CandidateID)
		}
		if parent.CandidateID != c.ParentID {
			return fmt.Errorf("父 ID 不一致：声明 %s，实际传入 %s", c.ParentID, parent.CandidateID)
		}
		if c.LogicalID != parent.LogicalID {
			return fmt.Errorf(
				"LogicalID 不一致（retry=%s，父=%s）：retry 不得引入新的逻辑候选",
				c.LogicalID, parent.LogicalID)
		}
		if c.RootID != parent.RootID {
			return fmt.Errorf("RootID 不一致（retry=%s，父=%s）", c.RootID, parent.RootID)
		}
		return nil

	default:
		return fmt.Errorf("未知候选类型 %q", c.Kind)
	}
}

// ============================================================
// 候选哈希（节点 4）
// ============================================================

// ErrCandidateNotFrozen 表示候选已冻结。
var ErrCandidateNotFrozen = errors.New("候选已冻结，不可修改")

// CandidateFingerprintInput 是候选哈希的输入。
//
// 刻意**不含** contract_hash / env_fingerprint / dataset_version：
// 那些是实验条件，属于 optimizer.QuadHash 的职责。
//
// 若这里包含它们，同一候选在不同环境算出不同 hash ——
// 候选去重失效，而「跨环境复用候选」正是免重复生成的关键。
type CandidateFingerprintInput struct {
	Change CandidateChange `json:"change"`
	// MaterializedManifestHash 是物化清单哈希。
	//
	// 必须有：hash 要反映**实际生成的可执行物**，
	// 而不只是「意图」。同一个参数值，物化出的配置文件格式
	// 可能因模板版本不同而不同。
	MaterializedManifestHash string `json:"materialized_manifest_hash"`
	// MultiFileChanges 是多文件变更（源码类）的稳定排序列表。
	MultiFileChanges []SourceChange `json:"multi_file_changes,omitempty"`
}

// candidateSchemaVersion 是候选哈希的口径版本。
//
// 与契约哈希一样独立版本号：改了算法或规范化细节都要升它，
// 否则新旧 hash 无法区分。
const candidateSchemaVersion = "rsi-candidate-v1"

// ComputeCandidateHash 计算候选内容哈希。
func ComputeCandidateHash(in CandidateFingerprintInput) (string, error) {
	if in.Change.Type == "" {
		return "", fmt.Errorf("缺变更类型")
	}
	if in.MaterializedManifestHash == "" {
		return "", fmt.Errorf(
			"缺物化清单 hash：候选 hash 必须反映实际生成的可执行物，而非仅意图")
	}

	// 规范化：多文件按路径排序，保证「同一组变更以不同顺序提交」得到同一 hash
	files := make([]SourceChange, len(in.MultiFileChanges))
	copy(files, in.MultiFileChanges)
	sort.Slice(files, func(i, j int) bool { return files[i].File < files[j].File })

	canonical := struct {
		SchemaVersion string         `json:"schema_version"`
		Type          ChangeType     `json:"type"`
		Parameter     string         `json:"parameter,omitempty"`
		NewValue      string         `json:"new_value"`
		ConfigKey     string         `json:"config_key,omitempty"`
		ConfigValue   string         `json:"config_value,omitempty"`
		RuntimeKnob   string         `json:"runtime_knob,omitempty"`
		RuntimeValue  string         `json:"runtime_value,omitempty"`
		SourceFile    string         `json:"source_file,omitempty"`
		SourcePatch   string         `json:"source_patch,omitempty"`
		ArtifactRef   string         `json:"artifact_ref,omitempty"`
		ArtifactHash  string         `json:"artifact_hash,omitempty"`
		MultiFiles    []SourceChange `json:"multi_files,omitempty"`
		ManifestHash  string         `json:"manifest_hash"`
	}{
		SchemaVersion: candidateSchemaVersion,
		Type:          in.Change.Type,
		Parameter:     in.Change.Parameter,
		// 值统一转成字符串：不同数字类型（int/int64/float64）
		// 表示同一个值时，JSON 序列化可能不同，导致 hash 抖动
		NewValue:     normalizeValue(in.Change.NewValue),
		ConfigKey:    in.Change.ConfigKey,
		ConfigValue:  in.Change.ConfigValue,
		RuntimeKnob:  in.Change.RuntimeKnob,
		RuntimeValue: in.Change.RuntimeValue,
		MultiFiles:   files,
		ManifestHash: in.MaterializedManifestHash,
	}
	if in.Change.Source != nil {
		canonical.SourceFile = in.Change.Source.File
		canonical.SourcePatch = in.Change.Source.Patch
	}
	if in.Change.Artifact != nil {
		canonical.ArtifactRef = in.Change.Artifact.Ref
		canonical.ArtifactHash = in.Change.Artifact.Hash
	}

	raw, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("规范化失败：%w", err)
	}
	sum := sha256.Sum256(append([]byte(candidateSchemaVersion+":"), raw...))
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// normalizeValue 把任意值规范化为稳定字符串。
func normalizeValue(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return "s:" + x
	case bool:
		return "b:" + strconv.FormatBool(x)
	case int:
		return "n:" + strconv.FormatInt(int64(x), 10)
	case int32:
		return "n:" + strconv.FormatInt(int64(x), 10)
	case int64:
		return "n:" + strconv.FormatInt(x, 10)
	case float64:
		// 整数型的 float 转成整数字面量：
		// 16.0 与 16 是同一个值，不该产生不同 hash
		if x == float64(int64(x)) {
			return "n:" + strconv.FormatInt(int64(x), 10)
		}
		return "f:" + strconv.FormatFloat(x, 'g', -1, 64)
	case float32:
		return normalizeValue(float64(x))
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("?:%v", v)
		}
		return "j:" + string(raw)
	}
}

// ============================================================
// 候选记录（冻结）
// ============================================================

// CandidateRecord 是一条候选记录。
//
// 创建即冻结：候选内容一旦落库就不能改。
// 允许修改的话，「这个候选到底试的是什么」这个问题永远答不上来 ——
// 而这正是复用实验结果的前提。
type CandidateRecord struct {
	Identity CandidateIdentity `json:"identity"`
	Change   CandidateChange   `json:"change"`
	// CandidateHash 是内容哈希。
	CandidateHash string `json:"candidate_hash"`
	// MaterializedManifestHash 是物化清单哈希。
	MaterializedManifestHash string `json:"materialized_manifest_hash"`
	// Frozen 标记已冻结。
	Frozen bool `json:"frozen"`
}

// CandidateRecordInput 是创建候选记录的输入。
type CandidateRecordInput struct {
	Identity                 CandidateIdentity
	Change                   CandidateChange
	ManifestHash             string
	MultiFileChanges         []SourceChange
}

// NewCandidateRecord 创建并冻结候选记录。
func NewCandidateRecord(in CandidateRecordInput) (CandidateRecord, error) {
	h, err := ComputeCandidateHash(CandidateFingerprintInput{
		Change:                   in.Change,
		MaterializedManifestHash: in.ManifestHash,
		MultiFileChanges:         in.MultiFileChanges,
	})
	if err != nil {
		return CandidateRecord{}, err
	}
	return CandidateRecord{
		Identity:                 in.Identity,
		Change:                   in.Change,
		CandidateHash:            h,
		MaterializedManifestHash: in.ManifestHash,
		Frozen:                   true,
	}, nil
}

// MutateChange 是修改候选内容的唯一入口（冻结后永远失败）。
//
// 提供这个「明确会失败」的入口而不是干脆不提供：
// 不提供的话，调用方会直接赋值 rec.Change.NewValue = ...
// 那连报错都没有，静默改掉。
func (r *CandidateRecord) MutateChange(fn func(*CandidateChange)) error {
	_ = fn
	if r.Frozen {
		return fmt.Errorf("%w：候选 %s", ErrCandidateNotFrozen, r.Identity.CandidateID)
	}
	return fmt.Errorf("候选记录不支持原地修改：修正应追加新版本并关联 supersedes_id")
}

// IsRetry 判断是否为 retry 候选。
func (r CandidateRecord) IsRetry() bool {
	return r.Identity.Kind == RetryCandidate
}

// DedupeKey 返回去重键（内容哈希）。
//
// 用 hash 而不是 CandidateID：同一内容每次生成都得到不同 ID，
// 用 ID 去重永远命不中。
func (r CandidateRecord) DedupeKey() string {
	return r.CandidateHash
}

var _ = strings.TrimSpace

// ============================================================
// 对外出口
// ============================================================

// CandidateRule 是一条候选层规则说明。
type CandidateRule struct {
	Subject string `json:"subject"`
	Rule    string `json:"rule"`
	Why     string `json:"why"`
}

// CandidateIdentityPlan 是 ③ 节点 2/4 的对外说明。
type CandidateIdentityPlan struct {
	IdentityKinds []string        `json:"identity_kinds"`
	HashExcludes  []string        `json:"hash_excludes"`
	Rules         []CandidateRule `json:"rules"`
}

// BuildCandidateIdentityPlan 返回候选身份的规则说明。
func BuildCandidateIdentityPlan() CandidateIdentityPlan {
	c := NewCandidateIdentity("plan", 1)
	r, _ := NewRetryIdentity(c, 1)
	_ = ValidateCandidateLineage(r, &c)
	_, _ = ComputeCandidateHash(CandidateFingerprintInput{
		Change: CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		MaterializedManifestHash: "plan:m",
	})
	_, _ = NewCandidateRecord(CandidateRecordInput{
		Identity: c, Change: CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		ManifestHash: "plan:m",
	})

	return CandidateIdentityPlan{
		IdentityKinds: []string{string(LogicalCandidate), string(RetryCandidate)},
		HashExcludes: []string{
			"contract_hash", "env_fingerprint", "dataset_version",
			"candidate_id", "retry_no", "timestamp", "worker_id",
		},
		Rules: []CandidateRule{
			{
				Subject: "三层指纹分工",
				Rule:    "CandidateChange.Fingerprint() 去重 / ComputeCandidateHash() 内容哈希 / optimizer.QuadHash 实验条件键",
				Why:     "三者职责不同。混用会导致「同一候选在不同环境算出不同 hash」→ 候选去重失效，而跨环境复用候选是免重复生成的关键",
			},
			{
				Subject: "candidate_id ≠ candidate_hash",
				Rule:    "id 是实例身份（retry 不同），hash 是内容身份（同内容跨运行相同）",
				Why:     "用 ID 去重永远命不中；用 hash 做实例标识则两个 retry 覆盖同一条记录",
			},
			{
				Subject: "retry 不引入新逻辑候选",
				Rule:    "C1-R1 沿用 C1 的 LogicalID/RootID，只 ParentID 与 RetryNo 变化",
				Why:     "若 retry 产生新 LogicalID，② 会以为这是三个不同想法 —— 候选计数虚增、预算被稀释，而「3 个候选全退步」实际是「1 个候选试了 3 次」",
			},
			{
				Subject: "哈希必须含物化清单",
				Rule:    "MaterializedManifestHash 为空则拒绝计算",
				Why:     "hash 要反映实际生成的可执行物，而非仅意图。同一个参数值，物化出的配置文件可能因模板版本不同而不同",
			},
			{
				Subject: "哈希规范化",
				Rule:    "多文件按路径排序；值统一转字符串（16 与 16.0 同 hash）；带 schema 版本",
				Why:     "不排序则提交顺序变化改变 hash；不归一化则 int/int64/float64 表示同值却算出不同 hash",
			},
			{
				Subject: "候选创建即冻结",
				Rule:    "MutateChange 永远失败，修正须追加新版本 + supersedes_id",
				Why:     "允许修改则「这个候选到底试的是什么」永远答不上来，而这正是复用实验结果的前提",
			},
		},
	}
}
