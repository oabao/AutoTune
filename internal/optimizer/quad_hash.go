package optimizer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// 本文件实现「四元组指纹」：判断两次实验是否处于完全相同的条件。
//
// 设计依据：docs/design/evolution-core-flow-design.md §9；codex 评审风险三
//
// 解决什么问题——
//
// 现有 Dedup 只按配置内容去重（configKey 只序列化 cfg）。这在一批候选内部
// 去重是对的，但不能用于「跨实验复用结果」。
//
// 因为同一个配置在不同条件下结果完全不同：
//   - 契约变了（正确性规则收紧）：旧的「通过」可能已不成立
//   - 环境变了（CPU/内核/依赖版本）：性能数字不可比
//   - 数据集变了：输入分布不同，吞吐不可比
//
// 只按 cfg 判重，就会把旧实验结论当成新实验事实 —— 这是最隐蔽的错误：
// 不会报错，只会让优化报告里出现一个「看起来很好但站不住」的结论。
//
// 四元组（candidate + contract + env + dataset）任一不同就不算同一实验。

// QuadHash 是一次实验的完整条件指纹。
//
// 零值语义：四项全空，Complete() == false，表示「不可缓存」。
// 这个方向是刻意的 —— 忘记赋值时走重跑（浪费一次实验），
// 而不是错误命中旧结果（得到错误结论）。
type QuadHash struct {
	// CandidateHash 是候选变更内容的哈希（参数/配置/源码/制品）。
	CandidateHash string `json:"candidate_hash"`
	// ContractHash 是契约版本哈希（含正确性规则、硬约束、评价口径）。
	ContractHash string `json:"contract_hash"`
	// EnvFingerprint 是环境指纹（OS/内核/CPU/内存/依赖版本）。
	EnvFingerprint string `json:"env_fingerprint"`
	// DatasetVersion 是数据集版本标识。
	DatasetVersion string `json:"dataset_version"`
}

// NewQuadHash 从候选配置与三项元数据构造四元组。
//
// CandidateHash 由配置自动计算，其余三项调用方提供
// （它们来自契约、环境、数据集，不在候选配置里）。
func NewQuadHash(cfg map[string]interface{}, contractHash, envFingerprint, datasetVersion string) QuadHash {
	return QuadHash{
		CandidateHash:  configKey(cfg),
		ContractHash:   contractHash,
		EnvFingerprint: envFingerprint,
		DatasetVersion: datasetVersion,
	}
}

// Complete 表示四项是否齐全（可用作缓存键）。
func (q QuadHash) Complete() bool {
	return q.CandidateHash != "" &&
		q.ContractHash != "" &&
		q.EnvFingerprint != "" &&
		q.DatasetVersion != ""
}

// CacheKey 返回缓存键。不完整时返回空串，调用方据此走重跑。
//
// 为什么返回空串而不是返回一个"部分键"：
// 部分键会让调用方误以为可以缓存，而缺项意味着「无法证明条件相同」。
// 空串是明确的「不可用」信号，且不会与任何有效键碰撞
// （有效键一定以 "quad:" 开头且非空）。
//
// 格式使用长度前缀而非固定分隔符：
//
//	quad:<len>:<candidate>|<len>:<contract>|...
//
// 理由：用简单分隔符（如 "|"）时，
// CandidateHash="ab" + ContractHash="c" 与 CandidateHash="a" + ContractHash="bc"
// 会拼出同一个键，导致不同条件错误命中同一缓存。
// 长度前缀让每段边界明确，不可能碰撞。
func (q QuadHash) CacheKey() string {
	if !q.Complete() {
		return ""
	}
	return fmt.Sprintf("quad:%d:%s|%d:%s|%d:%s|%d:%s",
		len(q.CandidateHash), q.CandidateHash,
		len(q.ContractHash), q.ContractHash,
		len(q.EnvFingerprint), q.EnvFingerprint,
		len(q.DatasetVersion), q.DatasetVersion,
	)
}

// Digest 返回 CacheKey 的 SHA-256，用于存储或日志（避免键过长）。
//
// 与 CacheKey 分开：CacheKey 用于内存 map 查找（可读性好，便于排查），
// Digest 用于落库与日志（定长，不会因为 hash 字段过长撑爆索引）。
func (q QuadHash) Digest() string {
	key := q.CacheKey()
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// SameExperiment 判断两个四元组是否代表同一次实验条件。
//
// 用 Digest 比较而非逐字段比较：Digest 已经把「长度前缀」处理过，
// 不会出现字段边界错位导致的假相等。
func (q QuadHash) SameExperiment(other QuadHash) bool {
	a, b := q.Digest(), other.Digest()
	if a == "" || b == "" {
		// 任一不完整时不能断定「相同」—— 无法证明条件一致
		return false
	}
	return a == b
}
