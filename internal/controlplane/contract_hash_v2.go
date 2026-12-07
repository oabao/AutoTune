package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// 本文件实现 ContractHash v2 的字段组成与规范化。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §3；codex 评审（③/④ 共识）
//
// v1 只算「契约文件里写了什么」。但实验条件还包括：
//
//	跑的是什么负载 / 用什么正确性策略 / 预热策略 / 回滚策略 /
//	哪个版本的 Adapter
//
// 这些一变，同一个契约下的实验就不可比了。后果不是报错，而是
// **静默复用**：换了 benchmark 负载却命中旧缓存，报告里出现一个
// 「看起来很好但站不住」的数字。
//
// v2 的职责就一句话：把「实验是否处于同一条件」这件事算全。
//
// 三条最容易写错的点：
//
//	① 字段漏算 → 条件变了但 hash 不变 → 静默复用（最危险，无声）
//	② 规范化不到位 → 同一份契约两次算出不同 hash → 缓存永不命中
//	③ 把运行期信息算进去 → 每次跑都换 hash → 同样永不命中
//
// ② 和 ③ 的表现都是「怎么老在重跑」，没人会怀疑是 hash 的问题 ——
// 所以规范化规则必须显式成文并逐条测试。

// ContractSchemaVersionV2 是 v2 契约 hash 的结构版本。
//
// 与 v1 分开命名的常量（而不是改 v1 的值）：
// 让调用方在编译期就能看出自己用的是哪一版口径 ——
// 悄悄改 v1 的值会让所有已冻结的契约 hash 静默失效。
const ContractSchemaVersionV2 = "rsi-contract-v2"

// CandidateSnapshotHashInput 是候选物化快照的四元 hash。
//
// 四个分开存而不是合成一个：出问题时能回答「是源码变了、
// 是构建产物变了、还是制品变了」—— 合成一个就只能说「反正变了」。
type CandidateSnapshotHashInput struct {
	// CandidateHash 是 ③ 的 ComputeCandidateHash 产出。
	CandidateHash string `json:"candidate_hash"`
	// SourceHash 是源码快照 hash。
	SourceHash string `json:"source_hash"`
	// BuildHash 是构建产物 hash（无构建能力时为空）。
	BuildHash string `json:"build_hash"`
	// ArtifactHash 是制品 hash（无制品能力时为空）。
	ArtifactHash string `json:"artifact_hash"`
}

// ContractHashInputV2 是 v2 契约 hash 的输入。
//
// 与 ContractHashInput（v1）分开定义而不是扩展它：
//
//	v1 的 ContractHashInput 是 ①-A 节点 21 在**契约冻结时**组装的，
//	它的字段来自 AccessContext。v2 多出来的负载/策略/Adapter 版本
//	在契约冻结那一刻还不一定全部确定（负载来自实验规格）。
//	合并成一个结构体会迫使 ①-A 去填它还拿不到的字段 ——
//	于是只能填零值，而零值会被算进 hash（等于「假装知道了」）。
type ContractHashInputV2 struct {
	SchemaVersion string `json:"schema_version"`

	ProgramID         string                     `json:"program_id"`
	CandidateSnapshot CandidateSnapshotHashInput `json:"candidate_snapshot"`
	Configuration     map[string]any             `json:"configuration"`
	Workload          benchmark.Workload         `json:"workload"`

	CorrectnessPolicyHash string `json:"correctness_policy_hash"`
	WarmupPolicyHash      string `json:"warmup_policy_hash"`
	RollbackPolicyHash    string `json:"rollback_policy_hash"`
	ResourcePolicyHash    string `json:"resource_policy_hash"`

	AdapterID      string `json:"adapter_id"`
	AdapterVersion string `json:"adapter_version"`

	CapabilityProfile adapter.CapabilityProfile `json:"capability_profile"`

	DependencyHash     string `json:"dependency_hash"`
	EnvFingerprint     string `json:"env_fingerprint"`
	DatasetVersionHash string `json:"dataset_version_hash"`
}

// ComputeContractHashV2 计算 v2 契约 hash。
//
// 返回空串表示拒绝计算（缺关键字段、含 NaN/Inf、序列化失败）。
// 返回空串而不是报错：调用方统一的处理是「hash 不可用 ⇒ 不能缓存」，
// 而报错会让 ①-A 的节点 21 直接失败 —— 那会阻断整条接入链，
// 而实际上只是「这次不能复用缓存」。
func ComputeContractHashV2(in ContractHashInputV2) string {
	if reason, bad := validateV2Input(in); bad {
		_ = reason
		return ""
	}
	raw, err := canonicalizeV2(in)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(append([]byte(ContractSchemaVersionV2+":"), raw...))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// validateV2Input 校验 v2 输入的关键字段。
//
// 这些字段缺失时算出的 hash 虽然「有值」，但语义不完整：
// 缺环境指纹时「这次在什么环境跑的」无从回答，
// 而性能数字跨环境完全不可比 —— 那样的 hash 不该被用于缓存。
func validateV2Input(in ContractHashInputV2) (string, bool) {
	if strings.TrimSpace(in.SchemaVersion) == "" {
		return "缺 schema 版本：分不清 v1/v2 口径", true
	}
	if strings.TrimSpace(in.EnvFingerprint) == "" {
		return "缺环境指纹：性能数字跨环境不可比", true
	}
	if strings.TrimSpace(in.AdapterVersion) == "" {
		return "缺 Adapter 版本：不同版本的采集口径可能不同", true
	}
	return "", false
}

// canonicalizeV2 把输入序列化成规范化 JSON。
//
// 规范化规则（对应共识文档 §3.3，逐条有对应测试）：
//
//	1. 字符串 TrimSpace；枚举统一大写
//	2. map 按 key UTF-8 字节序升序
//	3. 集合字段排序
//	4. 空 map 与 nil map 统一编码 {}
//	5. 空 slice 与 nil slice 统一编码 []
//	6. 缺失可选字段用零值，禁止由调用顺序隐式补默认
//	7. 默认值必须在构造输入前写入（不在 hash 层做）
//	8. 浮点用 strconv.FormatFloat(v,'g',-1,64)
//	9. NaN / ±Inf 拒绝
//	10. 排除时间；duration 用整数
//	11. 用 encoding/json.Marshal，字段顺序由显式结构体决定
//	12. sha256("rsi-contract-v2:" + canonical_json)
func canonicalizeV2(in ContractHashInputV2) ([]byte, error) {
	// 配置必须先规范化成有序形式，并校验浮点
	cfg, err := canonicalConfig(in.Configuration)
	if err != nil {
		return nil, err
	}

	// 显式 payload 结构：字段顺序由这个结构体的定义顺序固定，
	// 不依赖 map 遍历（那是 Go 里最常见的「同一份数据两个 hash」来源）。
	payload := struct {
		SchemaVersion string                     `json:"schema_version"`
		ProgramID     string                     `json:"program_id"`
		Candidate     CandidateSnapshotHashInput `json:"candidate_snapshot"`
		Configuration string                     `json:"configuration"`

		WorkloadID              string `json:"workload_id"`
		WorkloadDurationSeconds int    `json:"workload_duration_seconds"`
		WorkloadWarmupSeconds   int    `json:"workload_warmup_seconds"`
		WorkloadConcurrency     int    `json:"workload_concurrency"`
		WorkloadRequestRate     int    `json:"workload_request_rate"`

		CorrectnessPolicyHash string `json:"correctness_policy_hash"`
		WarmupPolicyHash      string `json:"warmup_policy_hash"`
		RollbackPolicyHash    string `json:"rollback_policy_hash"`
		ResourcePolicyHash    string `json:"resource_policy_hash"`

		AdapterID      string `json:"adapter_id"`
		AdapterVersion string `json:"adapter_version"`

		CapabilityBuild       string `json:"capability_build"`
		CapabilityLifecycle   string `json:"capability_lifecycle"`
		CapabilityCorrectness string `json:"capability_correctness"`
		CapabilityRollback    string `json:"capability_rollback"`

		DependencyHash     string `json:"dependency_hash"`
		EnvFingerprint     string `json:"env_fingerprint"`
		DatasetVersionHash string `json:"dataset_version_hash"`
	}{
		SchemaVersion: strings.ToLower(strings.TrimSpace(in.SchemaVersion)),
		ProgramID:     strings.TrimSpace(in.ProgramID),
		Candidate: CandidateSnapshotHashInput{
			CandidateHash: strings.TrimSpace(in.CandidateSnapshot.CandidateHash),
			SourceHash:    strings.TrimSpace(in.CandidateSnapshot.SourceHash),
			BuildHash:     strings.TrimSpace(in.CandidateSnapshot.BuildHash),
			ArtifactHash:  strings.TrimSpace(in.CandidateSnapshot.ArtifactHash),
		},
		Configuration:           cfg,
		WorkloadID:              strings.TrimSpace(in.Workload.ID),
		WorkloadDurationSeconds: in.Workload.DurationSeconds,
		WorkloadWarmupSeconds:   in.Workload.WarmupSeconds,
		WorkloadConcurrency:     in.Workload.Concurrency,
		WorkloadRequestRate:     in.Workload.RequestRate,
		CorrectnessPolicyHash:   strings.TrimSpace(in.CorrectnessPolicyHash),
		WarmupPolicyHash:        strings.TrimSpace(in.WarmupPolicyHash),
		RollbackPolicyHash:      strings.TrimSpace(in.RollbackPolicyHash),
		ResourcePolicyHash:      strings.TrimSpace(in.ResourcePolicyHash),
		AdapterID:               strings.TrimSpace(in.AdapterID),
		AdapterVersion:          strings.TrimSpace(in.AdapterVersion),
		// 能力位统一大写：adapter 侧有的写 "SOURCE" 有的写 "source"，
		// 不统一会把同一份能力算成两种契约。
		CapabilityBuild:       strings.ToUpper(strings.TrimSpace(string(in.CapabilityProfile.Build))),
		CapabilityLifecycle:   strings.ToUpper(strings.TrimSpace(string(in.CapabilityProfile.Lifecycle))),
		CapabilityCorrectness: strings.ToUpper(strings.TrimSpace(string(in.CapabilityProfile.Correctness))),
		CapabilityRollback:    strings.ToUpper(strings.TrimSpace(string(in.CapabilityProfile.Rollback))),
		DependencyHash:        strings.TrimSpace(in.DependencyHash),
		EnvFingerprint:        strings.TrimSpace(in.EnvFingerprint),
		DatasetVersionHash:    strings.TrimSpace(in.DatasetVersionHash),
	}

	return json.Marshal(payload)
}

// canonicalConfig 把配置 map 规范成稳定的 JSON 字符串。
//
// 返回字符串而非嵌套结构：encoding/json 对 map 的键是**排序后**输出的
// （Go 1.12+ 保证），但嵌套 map 里的数值类型差异（int vs float64）
// 仍可能产生不同结果。先自行规范化成有序的键值对数组，
// 再序列化这个数组，就完全摆脱了对 json 库 map 行为的依赖。
func canonicalConfig(cfg map[string]any) (string, error) {
	if len(cfg) == 0 {
		// nil 与空 map 统一编码 {}
		return "{}", nil
	}
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v, err := canonicalValue(cfg[k])
		if err != nil {
			return "", err
		}
		parts = append(parts, fmt.Sprintf("%s=%s", strings.TrimSpace(k), v))
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

// canonicalValue 把单个配置值规范成稳定字符串。
func canonicalValue(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "null", nil
	case bool:
		if x {
			return "true", nil
		}
		return "false", nil
	case string:
		return "s:" + strings.TrimSpace(x), nil
	case int:
		return fmt.Sprintf("n:%d", int64(x)), nil
	case int8:
		return fmt.Sprintf("n:%d", int64(x)), nil
	case int16:
		return fmt.Sprintf("n:%d", int64(x)), nil
	case int32:
		return fmt.Sprintf("n:%d", int64(x)), nil
	case int64:
		return fmt.Sprintf("n:%d", x), nil
	case uint:
		return fmt.Sprintf("n:%d", uint64(x)), nil
	case uint64:
		return fmt.Sprintf("n:%d", x), nil
	case float32:
		return canonicalFloat(float64(x))
	case float64:
		return canonicalFloat(x)
	}
	// 其它类型（slice / 嵌套 map）用 json 序列化后参与
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("配置值无法规范化: %w", err)
	}
	return "j:" + string(b), nil
}

// canonicalFloat 按 'g'、-1 精度规范化浮点。
//
// 这一步是「0.5 与 0.50 算同一 hash」的关键：
// 用 %f 会得到 0.500000，用默认 json 可能得到 0.5 或 5e-01。
// 'g' + -1 表示「最短且能精确还原的表示」，是唯一稳定的选择。
func canonicalFloat(f float64) (string, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		// NaN 序列化后是 null，会让所有含 NaN 的契约撞同一个 hash ——
		// 而它们的内容可能完全不同。必须拒绝，不能静默降级。
		return "", fmt.Errorf("配置含 NaN/Inf，拒绝计算 hash")
	}
	// 整数值统一成整数形式：16.0 与 16 是同一个配置值，
	// 不统一会让「写了 16 和填了 16.0」算出两个契约。
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return fmt.Sprintf("n:%d", int64(f)), nil
	}
	return "f:" + strconvFormatFloat(f), nil
}

// strconvFormatFloat 用 'g' / -1 精度格式化浮点（最短可还原表示）。
func strconvFormatFloat(f float64) string {
	return strconv.FormatFloat(f, 'g', -1, 64)
}
