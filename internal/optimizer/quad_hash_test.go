package optimizer

import (
	"strings"
	"testing"
)

// 本文件是「四元组指纹」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §9、codex 评审风险三
//
// 现状：Dedup 只按配置内容去重（configKey 只序列化 cfg）。
// 后果：同一个配置在「不同契约 / 不同环境 / 不同数据集」下得到的结果完全不同，
// 却被当成同一个东西去重或复用缓存 —— 把旧实验结果当成新实验事实。
//
// 这不是理论风险：契约变更（如正确性规则收紧）后，旧候选的「通过」结论
// 可能已不成立，但配置内容一点没变，只按 cfg 去重就会直接复用旧结论。
//
// 本 PR 引入四元组指纹：
//   candidate_hash + contract_hash + env_fingerprint + dataset_version
// 任一不同就不算同一个实验。

// TestQuadHashRequiresAllFour 钉住：四元组任一为空都不可用于缓存判定。
//
// 为什么必须全部非空：缺任一项时无法证明「两次实验是同一条件」。
// 缺契约 → 不知道验证标准是否变化
// 缺环境 → 不知道机器状态是否同构
// 缺数据集 → 不知道输入是否相同
// 宁可重跑（浪费一次实验）也不能错误复用（得到错误结论）。
func TestQuadHashRequiresAllFour(t *testing.T) {
	q := QuadHash{
		CandidateHash:  "c1",
		ContractHash:   "k1",
		EnvFingerprint: "e1",
		DatasetVersion: "d1",
	}
	if !q.Complete() {
		t.Error("四项齐全时应 Complete")
	}

	cases := []struct {
		name string
		q    QuadHash
	}{
		{"缺候选", QuadHash{ContractHash: "k", EnvFingerprint: "e", DatasetVersion: "d"}},
		{"缺契约", QuadHash{CandidateHash: "c", EnvFingerprint: "e", DatasetVersion: "d"}},
		{"缺环境", QuadHash{CandidateHash: "c", ContractHash: "k", DatasetVersion: "d"}},
		{"缺数据集", QuadHash{CandidateHash: "c", ContractHash: "k", EnvFingerprint: "e"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.q.Complete() {
				t.Error("缺项时不应 Complete")
			}
			if c.q.CacheKey() != "" {
				t.Error("不完整时 CacheKey 应为空（表示不可缓存）")
			}
		})
	}
}

// TestQuadHashCacheKeyStable 钉住：完整时 CacheKey 稳定且包含四段。
func TestQuadHashCacheKeyStable(t *testing.T) {
	q := QuadHash{
		CandidateHash:  "cand-abc",
		ContractHash:   "contract-xyz",
		EnvFingerprint: "env-123",
		DatasetVersion: "ds-v2",
	}

	k1 := q.CacheKey()
	k2 := q.CacheKey()
	if k1 != k2 {
		t.Error("同一 QuadHash 的 CacheKey 必须稳定")
	}
	if k1 == "" {
		t.Fatal("完整时 CacheKey 不应为空")
	}
	// 四段都要在键里出现，否则改了任何一项都可能命中旧缓存
	for _, part := range []string{"cand-abc", "contract-xyz", "env-123", "ds-v2"} {
		if !strings.Contains(k1, part) {
			t.Errorf("CacheKey 应包含 %q，实际 %q", part, k1)
		}
	}
}

// TestQuadHashDiffersWhenAnyPartDiffers 钉住：任一环节变化则键必不同。
//
// 这是本 PR 的核心价值。任一项漏了，就会出现「契约换了但命中旧缓存」。
func TestQuadHashDiffersWhenAnyPartDiffers(t *testing.T) {
	base := QuadHash{
		CandidateHash:  "c1",
		ContractHash:   "k1",
		EnvFingerprint: "e1",
		DatasetVersion: "d1",
	}
	baseKey := base.CacheKey()

	variants := []struct {
		name string
		q    QuadHash
	}{
		{"候选变", QuadHash{CandidateHash: "c2", ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d1"}},
		{"契约变", QuadHash{CandidateHash: "c1", ContractHash: "k2", EnvFingerprint: "e1", DatasetVersion: "d1"}},
		{"环境变", QuadHash{CandidateHash: "c1", ContractHash: "k1", EnvFingerprint: "e2", DatasetVersion: "d1"}},
		{"数据集变", QuadHash{CandidateHash: "c1", ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d2"}},
	}
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			if v.q.CacheKey() == baseKey {
				t.Errorf("%s 后 CacheKey 不应与原来相同：%q", v.name, baseKey)
			}
		})
	}
}

// TestQuadHashNoFieldDelimiterCollision 钉住：拼接不会因分隔符产生碰撞。
//
// 场景：CandidateHash="ab" + ContractHash="c" 与 CandidateHash="a" + ContractHash="bc"
// 若用简单字符串拼接会得到同一个键。用长度前缀或不可出现在 hash 里的分隔符避免。
func TestQuadHashNoFieldDelimiterCollision(t *testing.T) {
	q1 := QuadHash{CandidateHash: "ab", ContractHash: "c", EnvFingerprint: "e", DatasetVersion: "d"}
	q2 := QuadHash{CandidateHash: "a", ContractHash: "bc", EnvFingerprint: "e", DatasetVersion: "d"}

	if q1.CacheKey() == q2.CacheKey() {
		t.Error("不同字段组合不应产生相同 CacheKey（分隔符碰撞）")
	}
}

// TestConfigKeyIsSubsetOfCandidateHash 钉住：配置键与候选哈希可共存不冲突。
//
// Dedup 仍用配置键（同一批候选内去重），四元组用于跨实验缓存判定。
// 两者服务不同目的，不能互相替代。
func TestConfigKeyIsSubsetOfCandidateHash(t *testing.T) {
	cfg := map[string]interface{}{"workers": 4, "batch": 100}

	k := configKey(cfg)
	if k == "" {
		t.Fatal("configKey 不应为空")
	}

	// 配置键只反映配置内容，与契约/环境无关 —— 这是它不能用于缓存判定的原因
	q := QuadHash{CandidateHash: k, ContractHash: "k1", EnvFingerprint: "e1", DatasetVersion: "d1"}
	if q.CacheKey() == k {
		t.Error("四元组键不应等于配置键（否则等于忽略了契约/环境/数据集）")
	}
}

// TestQuadHashFromCandidate 钉住：能从候选构造四元组。
func TestQuadHashFromCandidate(t *testing.T) {
	cfg := map[string]interface{}{"workers": 4}

	q := NewQuadHash(cfg, "k1", "e1", "d1")

	if q.CandidateHash == "" {
		t.Error("CandidateHash 应由配置自动计算")
	}
	if q.ContractHash != "k1" || q.EnvFingerprint != "e1" || q.DatasetVersion != "d1" {
		t.Errorf("其余三项应原样保留：%+v", q)
	}
	if !q.Complete() {
		t.Error("构造后应 Complete")
	}
}

// TestQuadHashZeroValueIncomplete 钉住：零值不可缓存。
//
// 零值 Complete()==false 保证「忘记赋值」时走重跑而不是错误命中。
// 这个方向与 CapabilityProfile 的零值设计一致：安全失败优于静默越权。
func TestQuadHashZeroValueIncomplete(t *testing.T) {
	var q QuadHash
	if q.Complete() {
		t.Error("零值 QuadHash 不应 Complete")
	}
	if q.CacheKey() != "" {
		t.Error("零值 CacheKey 应为空")
	}
}
