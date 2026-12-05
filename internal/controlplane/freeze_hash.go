package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ①-A 节点 21：校验契约/环境/依赖/数据版本 Hash。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 21、§5.1、§5.2
//
// 节点 21 是**冻结边界的第一道门**：
//
//	之前 20 个节点各自采了证据，但那些证据是散落的、可变的。
//	节点 21 把它们压成四个不可变的 hash，
//	让后续环节能回答最基本的问题：
//	「这次优化，是在哪个程序、哪个环境、哪份数据上做的？」
//
// hash 算错的两个方向，代价不对称：
//
//	多算（纳入 RunID/时间戳）：同一契约每次跑出不同 hash，
//	  缓存永不命中，契约冻结反复失败 —— 明显、易查
//	漏算（漏掉 WorkPoint/数据版本）：换了负载或数据却复用旧基线，
//	  后续所有对比建立在不同前提上，结论全错 —— 隐蔽、致命

// contractSchemaVersion 是契约 hash 输入的结构版本。
//
// 参与 hash：将来给 ContractHashInput 加字段时，
// 新旧口径必须算出不同 hash，否则会静默复用不兼容的旧契约。
const contractSchemaVersion = "rsi-contract-v1"

// contractAlgorithmVersion 是 hash 算法版本。
//
// 与 schema 版本分开：schema 管「算了哪些字段」，algorithm 管「怎么算」。
// 将来把 sha256 换成别的算法，或改规范化的细节，
// 都要升这个版本号，否则新旧 hash 无法区分。
const contractAlgorithmVersion = "sha256-canonical-json-v1"

// 节点 21 的错误码。
const (
	// CodeDatasetVersionMissing 表示缺少数据集版本。
	CodeDatasetVersionMissing = "DATASET_VERSION_MISSING"
	// CodeEnvHashMismatch 表示环境指纹与重算结果不一致。
	CodeEnvHashMismatch = "ENV_HASH_MISMATCH"
	// CodeDependencyHashMismatch 表示依赖 hash 与重算结果不一致。
	CodeDependencyHashMismatch = "DEPENDENCY_HASH_MISMATCH"
	// CodeValidationIncomplete 表示前序验证未完成。
	CodeValidationIncomplete = "VALIDATION_INCOMPLETE"
)

// DatasetVersion 是数据集版本描述。
//
// 为什么每个字段都要 hash 进 dataset_version_hash：
//
//	ContentHash   内容变了 → 数据不同
//	SampleIDHash  样本集合变了（增删样本但内容哈希可能没变）
//	SchemaHash    字段结构变了 → 旧解析逻辑可能读错列
//	Split         SEARCH/CONFIRMATION/HOLDOUT 混用 → 拿验证集调参，结论虚高
//
// Split 尤其关键：如果搜索和确认用了同一份数据，
// 所谓「确认」只是在拟合噪声，这是最经典的评估作弊。
type DatasetVersion struct {
	DatasetID string `json:"dataset_id"`
	Version   string `json:"version"`
	// ContentHash 是数据内容摘要。
	ContentHash string `json:"content_hash"`
	// SampleIDHash 是样本 ID 集合摘要。
	//
	// 与 ContentHash 分开：样本集合可能变了（增删样本）
	// 但内容哈希算法只看已有样本的内容，变化反映不出来。
	SampleIDHash string `json:"sample_id_hash"`
	// SchemaHash 是字段结构摘要。
	SchemaHash string `json:"schema_hash"`
	// Split 取值 SEARCH / CONFIRMATION / HOLDOUT。
	Split string `json:"split"`
	// Provenance 是数据来源说明（审计用）。
	Provenance string `json:"provenance,omitempty"`
}

// ContractHashes 是节点 21 产出的四类 hash。
type ContractHashes struct {
	ContractHash       string `json:"contract_hash"`
	EnvFingerprint     string `json:"env_fingerprint"`
	DependencyHash     string `json:"dependency_hash"`
	DatasetVersionHash string `json:"dataset_version_hash"`
	AlgorithmVersion   string `json:"algorithm_version"`
	ComputedAt         time.Time `json:"computed_at,omitempty"`
}

// ValidationContractInput 是契约 hash 里纳入的验证结论子集。
//
// 只纳入**结论性**字段（状态、稳定性、工作点），
// 不纳入 StartedAt/FinishedAt/WorkerID 等运行元信息。
type ValidationContractInput struct {
	Build       ValidationResult                   `json:"build"`
	Activate    ValidationResult                   `json:"activate"`
	Start       ValidationResult                   `json:"start"`
	Ready       ValidationResult                   `json:"ready"`
	Parameters  map[string]ParameterVerification   `json:"parameters"`
	Tests       ValidationResult                   `json:"tests"`
	Correctness CorrectnessVerification            `json:"correctness"`
	WorkPoint   WorkPoint                          `json:"work_point"`
	Rollback    ValidationResult                   `json:"rollback"`
}

// ContractHashInput 是 contract_hash 的**完整**输入。
//
// 刻意不含以下字段（多算会让 hash 失去稳定性）：
//
//	RunID / Attempt      每次运行都不同
//	WorkerID / LeaseID   换台机器就变
//	StartedAt/FinishedAt 必然不同
//	CleanupToken         随机生成
//	日志内容             受日志量影响
//
// 必须包含以下字段（漏算会让契约失去意义）：
//
//	CapabilityProfile    能力声明
//	Discovery            发现结论
//	Validation           验证结论（含 WorkPoint、正确性稳定性）
//	三类 hash            环境/依赖/数据
//	ResourcePolicyHash   资源策略
type ContractHashInput struct {
	SchemaVersion string `json:"schema_version"`
	ProgramID     string `json:"program_id"`

	CapabilityProfile adapter.CapabilityProfile `json:"capability_profile"`
	Discovery         DiscoveryResult           `json:"discovery"`
	Validation        ValidationContractInput   `json:"validation"`

	ResourcePolicyHash string `json:"resource_policy_hash"`
	DependencyHash     string `json:"dependency_hash"`
	EnvFingerprint     string `json:"env_fingerprint"`
	DatasetVersionHash string `json:"dataset_version_hash"`
}

// ComputeDatasetVersionHash 计算数据集版本 hash。
//
// 只纳入稳定字段，不含时间/路径/访问凭证。
func ComputeDatasetVersionHash(v DatasetVersion) string {
	payload := struct {
		DatasetID    string `json:"dataset_id"`
		Version      string `json:"version"`
		ContentHash  string `json:"content_hash"`
		SampleIDHash string `json:"sample_id_hash"`
		SchemaHash   string `json:"schema_hash"`
		Split        string `json:"split"`
		Provenance   string `json:"provenance"`
	}{
		DatasetID:    normalizeToken(v.DatasetID),
		Version:      normalizeToken(v.Version),
		ContentHash:  normalizeToken(v.ContentHash),
		SampleIDHash: normalizeToken(v.SampleIDHash),
		SchemaHash:   normalizeToken(v.SchemaHash),
		Split:        normalizeToken(v.Split),
		Provenance:   normalizeToken(v.Provenance),
	}

	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(append([]byte("rsi-dataset-v1:"), b...))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ComputeContractHash 计算契约 hash。
//
// 算法：sha256("rsi-contract-v1:" + canonical_json(input))
//
// 规范化处理：
//   - 参数 map 转成按名字排序的切片（map 遍历顺序随机）
//   - 所有 hash 字符串统一指向前缀（防两个不同口径的 hash 撞在一起）
func ComputeContractHash(in ContractHashInput) string {
	// 参数 map 排序后再序列化。
	//
	// 直接 Marshal map 时 Go 会按键排序（sortKeys），
	// 但显式转成切片更稳妥：万一将来换成别的序列化实现，
	// 也不依赖「它会帮我排序」这个隐含假设。
	params := make([]ParameterVerification, 0, len(in.Validation.Parameters))
	for _, name := range sortedKeys(in.Validation.Parameters) {
		params = append(params, in.Validation.Parameters[name])
	}

	payload := struct {
		SchemaVersion      string                         `json:"schema_version"`
		ProgramID          string                         `json:"program_id"`
		CapabilityProfile  adapter.CapabilityProfile      `json:"capability_profile"`
		Discovery          DiscoveryResult                `json:"discovery"`
		Build              ValidationResult               `json:"build"`
		Activate           ValidationResult               `json:"activate"`
		Start              ValidationResult               `json:"start"`
		Ready              ValidationResult               `json:"ready"`
		Parameters         []ParameterVerification        `json:"parameters"`
		Tests              ValidationResult               `json:"tests"`
		Correctness        CorrectnessVerification        `json:"correctness"`
		WorkPoint          WorkPoint                      `json:"work_point"`
		Rollback           ValidationResult               `json:"rollback"`
		ResourcePolicyHash string                         `json:"resource_policy_hash"`
		DependencyHash     string                         `json:"dependency_hash"`
		EnvFingerprint     string                         `json:"env_fingerprint"`
		DatasetVersionHash string                         `json:"dataset_version_hash"`
	}{
		SchemaVersion:      in.SchemaVersion,
		ProgramID:          normalizeToken(in.ProgramID),
		CapabilityProfile:  in.CapabilityProfile,
		Discovery:          in.Discovery,
		Build:              in.Validation.Build,
		Activate:           in.Validation.Activate,
		Start:              in.Validation.Start,
		Ready:              in.Validation.Ready,
		Parameters:         params,
		Tests:              in.Validation.Tests,
		Correctness:        in.Validation.Correctness,
		WorkPoint:          in.Validation.WorkPoint,
		Rollback:           in.Validation.Rollback,
		ResourcePolicyHash: in.ResourcePolicyHash,
		DependencyHash:     in.DependencyHash,
		EnvFingerprint:     in.EnvFingerprint,
		DatasetVersionHash: in.DatasetVersionHash,
	}

	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(append([]byte(contractSchemaVersion+":"), b...))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// sortedKeys 返回 map 的有序键列表。
func sortedKeys(m map[string]ParameterVerification) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// 简单插入排序：参数数量在几十量级，不值得引入 sort 包依赖
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// VerifyHashInput 是节点 21 的输入。
type VerifyHashInput struct {
	// ExpectedContractHash 若提供，则比对重算结果与它是否一致。
	//
	// 用途：恢复/重放时确认契约未被篡改。
	// 不提供时只做「重算确认没漂移」，不比对历史值。
	ExpectedContractHash string `json:"expected_contract_hash,omitempty"`
}

// VerifyHashOutput 是节点 21 的产出。
type VerifyHashOutput struct {
	Hashes ContractHashes `json:"hashes"`
}

// runVerifyHashNode 是节点 21 的执行器。
func runVerifyHashNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return validationFail(21, "VERIFY_HASH_INPUT_MISSING", "Hash 校验节点缺少输入")
	}
	typed, ok := input.Payload.(*VerifyHashInput)
	if !ok || typed == nil {
		return validationFail(21, "VERIFY_HASH_INPUT_TYPE", "Hash 校验输入类型错误")
	}

	ctx := input.Context
	if ctx == nil || ctx.Validation == nil {
		return validationBlock(21, CodeValidationIncomplete,
			"缺少验证结果：Hash 校验要把前 20 个节点的证据压成契约，缺证据无从校验")
	}

	// 前序：节点 20 必须完成
	prev, ok := validationResultOf(ctx, 20)
	if !ok {
		return validationBlock(21, CodeValidationIncomplete,
			"节点 20（回滚验证）尚未完成")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(21, CodeValidationIncomplete,
			fmt.Sprintf("节点 20 状态为 %s：回滚未验证通过不可冻结契约", prev.Status))
	}

	// 数据集版本必须先声明
	//
	// 设计文档 §5.2 要求缓存命中需 dataset_version 参与。
	// 允许为空的话，冻结出来的契约无法回答「用的哪份数据」，
	// 两次实验跑在不同数据上却共用缓存 —— 结论不可比。
	if strings.TrimSpace(ctx.Dataset.DatasetID) == "" ||
		strings.TrimSpace(ctx.Dataset.ContentHash) == "" {
		return validationBlock(21, CodeDatasetVersionMissing,
			"缺少数据集版本（dataset_id / content_hash）：没有它无法回答「这次用的是哪份数据」，缓存与基线都不可比")
	}

	// 重新计算环境指纹，与记录值比对
	//
	// 「重算」而不是「读历史值」：若环境在节点 2 之后被改过，
	// 只比对记录值发现不了 —— 读到的是同一个旧值。
	actualEnv := ComputeEnvFingerprint(ctx.Environment)
	if actualEnv != ctx.Environment.Fingerprint {
		return validationBlock(21, CodeEnvHashMismatch,
			fmt.Sprintf("环境指纹与重算结果不一致（记录 %s，重算 %s）：环境在登记后被改动过",
				ctx.Environment.Fingerprint, actualEnv))
	}

	// 重新计算依赖 hash 并比对
	//
	// 不跳过「记录值为空」的情况：hash 为空本身说明节点 4 没真正完成，
	// 跳过校验会让一份没有依赖 hash 的契约被冻结出去。
	actualDep := ComputeDependencyHash(ctx.Dependencies.Dependencies, ctx.Dependencies.AllowNone)
	if ctx.Dependencies.Hash == "" {
		return validationBlock(21, CodeDependencyHashMismatch,
			"依赖 hash 缺失：节点 4 未完整产出依赖清单 hash，无法确认依赖未被改动")
	}
	if actualDep != ctx.Dependencies.Hash {
		return validationBlock(21, CodeDependencyHashMismatch,
			fmt.Sprintf("依赖 hash 与重算结果不一致（记录 %s，重算 %s）：依赖清单在确认后被改动过",
				ctx.Dependencies.Hash, actualDep))
	}

	// 计算数据集版本 hash
	datasetHash := ComputeDatasetVersionHash(ctx.Dataset)
	if datasetHash == "" {
		return validationFail(21, "DATASET_HASH_COMPUTE_ERROR", "数据集版本 hash 计算失败")
	}

	// 组装契约 hash 输入并计算
	contractIn := BuildContractHashInput(*ctx, datasetHash)
	contractHash := ComputeContractHash(contractIn)
	if contractHash == "" {
		return validationFail(21, "CONTRACT_HASH_COMPUTE_ERROR", "契约 hash 计算失败")
	}

	// 若给了期望值，比对（恢复/重放场景）
	if typed.ExpectedContractHash != "" && typed.ExpectedContractHash != contractHash {
		return validationBlock(21, "CONTRACT_HASH_MISMATCH",
			fmt.Sprintf("契约 hash 与期望值不一致（期望 %s，实际 %s）：契约内容被改动过",
				typed.ExpectedContractHash, contractHash))
	}

	hashes := ContractHashes{
		ContractHash:       contractHash,
		EnvFingerprint:     actualEnv,
		DependencyHash:     actualDep,
		DatasetVersionHash: datasetHash,
		AlgorithmVersion:   contractAlgorithmVersion,
		ComputedAt:         time.Now(),
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{
			Result:  ValidationResult{Node: 21, Status: NodeStatusDone},
			Payload: VerifyHashOutput{Hashes: hashes},
		},
	}, nil
}

// BuildContractHashInput 从上下文组装契约 hash 输入。
//
// 单独成函数而非内联：节点 22（冻结）也要用同一份输入存进 FrozenContract，
// 两处若各写一份，字段迟早不一致 —— 那时冻结的契约与校验的 hash 对不上，
// 排查会非常困难。
func BuildContractHashInput(ctx AccessContext, datasetHash string) ContractHashInput {
	val := ValidationContractInput{}
	if ctx.Validation != nil {
		if r, ok := ctx.Validation.Get(12); ok {
			val.Build = r
		}
		if r, ok := ctx.Validation.Get(13); ok {
			val.Activate = r
		}
		if r, ok := ctx.Validation.Get(14); ok {
			val.Start = r
		}
		if r, ok := ctx.Validation.Get(15); ok {
			val.Ready = r
		}
		if r, ok := ctx.Validation.Get(17); ok {
			val.Tests = r
		}
		if r, ok := ctx.Validation.Get(20); ok {
			val.Rollback = r
		}
		val.Parameters = ctx.Validation.ParameterResults
		val.Correctness = ctx.Validation.Correctness
		if ctx.Validation.WorkPoint != nil {
			val.WorkPoint = *ctx.Validation.WorkPoint
		}
	}

	profile := adapter.CapabilityProfile{}
	if ctx.Discovery != nil {
		// 从发现结果回填能力位，供契约 hash 使用。
		//
		// 用 Effective 而非 Declared：Effective 是「实际可用」的能力，
		// 契约约束的应该是实际能力，不是声称的能力。
		profile.Build = adapter.BuildMode(ctx.Discovery.Build.Fact.Effective)
		profile.Lifecycle = adapter.LifecycleMode(ctx.Discovery.Lifecycle.Fact.Effective)
		profile.Correctness = adapter.CorrectnessMode(ctx.Discovery.Tests.Fact.Effective)
		profile.Rollback = adapter.RollbackMode(ctx.Discovery.Rollback.Fact.Effective)
	}

	disc := DiscoveryResult{}
	if ctx.Discovery != nil {
		disc = *ctx.Discovery
	}

	return ContractHashInput{
		SchemaVersion:      contractSchemaVersion,
		ProgramID:          ctx.ProgramID,
		CapabilityProfile:  profile,
		Discovery:          disc,
		Validation:         val,
		ResourcePolicyHash: ctx.ResourcePolicy.Hash,
		DependencyHash:     ctx.Dependencies.Hash,
		EnvFingerprint:     ctx.Environment.Fingerprint,
		DatasetVersionHash: datasetHash,
	}
}
