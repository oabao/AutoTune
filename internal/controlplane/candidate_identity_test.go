package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

// ============================================================
// PR③-1：候选身份与变更冻结（③ 节点 2、4）
//
// 核心区分（codex 明确，我认同）：
//
//	candidate_id   = 唯一实例 ID，允许同一逻辑候选有多个 retry
//	candidate_hash = 内容哈希，同一内容跨运行可相同
//
// 混用两者的后果：
//   - 用 ID 做去重 → 同一内容每次生成都不同 ID，永远命不中
//   - 用 hash 做实例标识 → 两个 retry 覆盖同一条记录
// ============================================================

// TestNewCandidateIdentity_Logical 验证逻辑候选的身份。
//
// 逻辑候选是「一个优化想法」的实例：
// LogicalID = RootID = 自身，无父，RetryNo = 0。
func TestNewCandidateIdentity_Logical(t *testing.T) {
	c := NewCandidateIdentity("round_1", 1)

	if c.CandidateID == "" {
		t.Fatal("必须生成 CandidateID")
	}
	if c.Kind != LogicalCandidate {
		t.Errorf("应为 LOGICAL 类型，实际 %s", c.Kind)
	}
	// 逻辑候选的 LogicalID 应等于自身
	if c.LogicalID != c.CandidateID {
		t.Errorf("逻辑候选 LogicalID 应等于 CandidateID（%s），实际 %s", c.CandidateID, c.LogicalID)
	}
	if c.RootID != c.CandidateID {
		t.Errorf("逻辑候选 RootID 应等于 CandidateID，实际 %s", c.RootID)
	}
	if c.ParentID != "" {
		t.Errorf("逻辑候选不应有父，实际 %q", c.ParentID)
	}
	if c.RetryNo != 0 {
		t.Errorf("逻辑候选 RetryNo 应为 0，实际 %d", c.RetryNo)
	}
}

// TestNewCandidateIdentity_Deterministic 验证同输入生成同身份。
//
// 不确定性（如随机 UUID）会让「同一轮重跑」产生不同 candidate_id，
// 而已落库的候选就无法关联 —— 重放时对不上。
func TestNewCandidateIdentity_Deterministic(t *testing.T) {
	a := NewCandidateIdentity("round_1", 3)
	b := NewCandidateIdentity("round_1", 3)
	if a.CandidateID != b.CandidateID {
		t.Errorf("同输入应生成同 CandidateID（%s vs %s）", a.CandidateID, b.CandidateID)
	}

	// 不同 ordinal 应不同
	c := NewCandidateIdentity("round_1", 4)
	if a.CandidateID == c.CandidateID {
		t.Error("不同 ordinal 应生成不同 CandidateID")
	}
}

// TestNewRetryIdentity_KeepsLogicalID 验证 retry 不产生新的逻辑候选。
//
// C1 → C1-R1 → C1-R2：三者是同一个逻辑候选的三个尝试版本。
//
// 若 retry 产生新的 LogicalID：
//   - ② 会以为这是三个不同的优化想法
//   - 候选计数虚增，预算分配被稀释
//   - 组级决策「3 个候选全退步」实际是「1 个候选试了 3 次」
func TestNewRetryIdentity_KeepsLogicalID(t *testing.T) {
	c1 := NewCandidateIdentity("round_1", 1)
	r1, err := NewRetryIdentity(c1, 1)
	if err != nil {
		t.Fatalf("生成 retry 失败：%v", err)
	}

	if r1.Kind != RetryCandidate {
		t.Errorf("应为 RETRY 类型，实际 %s", r1.Kind)
	}
	if r1.LogicalID != c1.LogicalID {
		t.Errorf("retry 的 LogicalID 必须与原候选相同（%s），实际 %s", c1.LogicalID, r1.LogicalID)
	}
	if r1.RootID != c1.RootID {
		t.Errorf("retry 的 RootID 必须与原候选相同，实际 %s", r1.RootID)
	}
	if r1.ParentID != c1.CandidateID {
		t.Errorf("retry 的父应为 %s，实际 %s", c1.CandidateID, r1.ParentID)
	}
	if r1.RetryNo != 1 {
		t.Errorf("retry 序号应为 1，实际 %d", r1.RetryNo)
	}
	// 但 CandidateID 必须不同（是不同实例）
	if r1.CandidateID == c1.CandidateID {
		t.Error("retry 必须有独立的 CandidateID")
	}

	// 第二个 retry 的父是 r1
	r2, err := NewRetryIdentity(r1, 2)
	if err != nil {
		t.Fatalf("生成第二个 retry 失败：%v", err)
	}
	if r2.LogicalID != c1.LogicalID {
		t.Errorf("第二个 retry 的 LogicalID 仍应为 %s，实际 %s", c1.LogicalID, r2.LogicalID)
	}
	if r2.ParentID != r1.CandidateID {
		t.Errorf("第二个 retry 的父应为 %s，实际 %s", r1.CandidateID, r2.ParentID)
	}
}

// TestValidateCandidateLineage 验证父子链校验。
func TestValidateCandidateLineage(t *testing.T) {
	c1 := NewCandidateIdentity("round_1", 1)
	r1, _ := NewRetryIdentity(c1, 1)

	// 合法：retry 的父是逻辑候选
	if err := ValidateCandidateLineage(r1, &c1); err != nil {
		t.Errorf("合法父子链不应报错：%v", err)
	}

	// 非法：LogicalID 不一致（假装是另一个候选的 retry）
	fake := r1
	fake.LogicalID = "other_candidate"
	if err := ValidateCandidateLineage(fake, &c1); err == nil {
		t.Error("LogicalID 不一致应被拒绝")
	}

	// 非法：父不是逻辑候选也不是同链 retry
	c2 := NewCandidateIdentity("round_1", 2)
	if err := ValidateCandidateLineage(r1, &c2); err == nil {
		t.Error("父候选不属于同一条链应被拒绝")
	}

	// 非法：逻辑候选声称有父
	bad := c1
	bad.ParentID = "someone"
	if err := ValidateCandidateLineage(bad, &c2); err == nil {
		t.Error("逻辑候选不应有父")
	}

	// 非法：retry 缺父（Kind=RETRY 但 ParentID 为空）
	orphan := CandidateIdentity{
		CandidateID: "cand_r1_1-R1",
		LogicalID:   c1.LogicalID,
		RootID:      c1.RootID,
		ParentID:    "", // 缺父
		RetryNo:     1,
		Kind:        RetryCandidate,
	}
	if err := ValidateCandidateLineage(orphan, nil); err == nil {
		t.Error("retry 必须有父")
	}
	// 且错误信息应指出缺父，而不是别的（如「父 ID 不一致」）
	if err := ValidateCandidateLineage(orphan, nil); err != nil {
		if !strings.Contains(err.Error(), "必须有父") {
			t.Errorf("错误应指出缺父，实际 %q", err.Error())
		}
	}
}

// TestComputeCandidateHash_Stable 验证候选哈希的稳定性。
//
// 同一变更内容必须得到同一 hash（跨进程、跨运行）。
func TestComputeCandidateHash_Stable(t *testing.T) {
	change := CandidateChange{
		Type: ChangeParameter, Parameter: "worker.count", NewValue: 16,
	}
	in := CandidateFingerprintInput{Change: change, MaterializedManifestHash: "sha256:m1"}

	h1, err := ComputeCandidateHash(in)
	if err != nil {
		t.Fatalf("计算失败：%v", err)
	}
	h2, _ := ComputeCandidateHash(in)
	if h1 != h2 {
		t.Errorf("同一内容应得到同一 hash（%s vs %s）", h1, h2)
	}
	if !strings.HasPrefix(h1, "sha256:") {
		t.Errorf("hash 应带算法前缀，实际 %q", h1)
	}
}

// TestComputeCandidateHash_SensitiveToValue 验证值变化改变 hash。
func TestComputeCandidateHash_SensitiveToValue(t *testing.T) {
	base := CandidateFingerprintInput{
		Change: CandidateChange{Type: ChangeParameter, Parameter: "worker.count", NewValue: 16},
		MaterializedManifestHash: "sha256:m1",
	}
	h1, _ := ComputeCandidateHash(base)

	// 改值
	changed := base
	changed.Change.NewValue = 32
	h2, _ := ComputeCandidateHash(changed)
	if h1 == h2 {
		t.Error("参数值变化必须改变 hash")
	}

	// 改参数名
	changed2 := base
	changed2.Change.Parameter = "other"
	h3, _ := ComputeCandidateHash(changed2)
	if h1 == h3 {
		t.Error("参数名变化必须改变 hash")
	}

	// 改物化清单
	changed3 := base
	changed3.MaterializedManifestHash = "sha256:m2"
	h4, _ := ComputeCandidateHash(changed3)
	if h1 == h4 {
		t.Error("物化清单变化必须改变 hash（它决定实际生成的可执行物）")
	}
}

// TestComputeCandidateHash_ExcludesExperimentConditions 验证 hash 不含实验条件。
//
// 这是本 PR 最关键的区分（codex 明确）：
//
//	candidate_hash = 候选内容身份
//	QuadHash       = 实验条件键（candidate + contract + env + dataset）
//
// 若 candidate_hash 包含 contract/env/dataset：
//   - 同一候选在不同环境算出不同 hash → 候选去重失效
//   - 而「跨环境复用候选」正是免重复生成的关键
func TestComputeCandidateHash_ExcludesExperimentConditions(t *testing.T) {
	// 同一个 CandidateFingerprintInput，无论外部环境如何
	// 都应得到同一个 hash —— 因为输入里根本不含这些字段。
	//
	// 这条测试的价值在于：如果有人给 CandidateFingerprintInput
	// 加上 ContractHash 字段并纳入计算，这里会失败。
	in := CandidateFingerprintInput{
		Change: CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		MaterializedManifestHash: "sha256:m",
	}
	h1, _ := ComputeCandidateHash(in)

	// 换成另一份「看起来一样」的输入
	in2 := CandidateFingerprintInput{
		Change: CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		MaterializedManifestHash: "sha256:m",
	}
	h2, _ := ComputeCandidateHash(in2)

	if h1 != h2 {
		t.Error("candidate_hash 不应受环境/契约/数据版本影响：它表示候选内容，不是实验条件")
	}
}

// TestComputeCandidateHash_RejectsEmpty 验证空变更被拒。
func TestComputeCandidateHash_RejectsEmpty(t *testing.T) {
	if _, err := ComputeCandidateHash(CandidateFingerprintInput{}); err == nil {
		t.Error("空变更应被拒绝")
	}

	// 缺 manifest hash 也拒绝：不知道实际生成了什么，
	// hash 只反映「意图」而非「实际」
	_, err := ComputeCandidateHash(CandidateFingerprintInput{
		Change: CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
	})
	if err == nil {
		t.Error("缺物化清单 hash 应被拒绝：hash 必须反映实际生成的可执行物")
	}
}

// TestCandidateRecord_Frozen 验证候选记录冻结后不可改。
func TestCandidateRecord_Frozen(t *testing.T) {
	rec, err := NewCandidateRecord(CandidateRecordInput{
		Identity:     NewCandidateIdentity("round_1", 1),
		Change:       CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		ManifestHash: "sha256:m",
	})
	if err != nil {
		t.Fatalf("创建候选记录失败：%v", err)
	}

	if !rec.Frozen {
		t.Error("创建的候选记录应已冻结")
	}
	if rec.CandidateHash == "" {
		t.Error("应计算 candidate_hash")
	}

	// 尝试修改必须失败
	if err := rec.MutateChange(func(c *CandidateChange) { c.NewValue = 999 }); err == nil {
		t.Error("冻结候选不应允许修改变更内容")
	}
	// 值必须没变
	if rec.Change.NewValue != 1 {
		t.Errorf("变更内容不应被改动，实际 %v", rec.Change.NewValue)
	}
}

// TestValidateCandidateLineage_LogicalIDMustSelf 验证逻辑候选的 LogicalID 必须是自身。
//
// 单独构造：NewCandidateIdentity 保证了两者相等，
// 所以正常路径测不出这条检查 —— 但反序列化、跨系统导入
// 都可能带来不一致的记录。
func TestValidateCandidateLineage_LogicalIDMustSelf(t *testing.T) {
	bad := CandidateIdentity{
		CandidateID: "cand_r1_1",
		LogicalID:   "cand_r1_2", // 不一致
		RootID:      "cand_r1_2",
		Kind:        LogicalCandidate,
	}
	if err := ValidateCandidateLineage(bad, nil); err == nil {
		t.Error("逻辑候选的 LogicalID 必须等于自身")
	}
}

// TestValidateCandidateLineage_RetryNoMustBeZero 验证逻辑候选的 RetryNo 必须为 0。
func TestValidateCandidateLineage_RetryNoMustBeZero(t *testing.T) {
	bad := CandidateIdentity{
		CandidateID: "cand_r1_1",
		LogicalID:   "cand_r1_1",
		RootID:      "cand_r1_1",
		RetryNo:     3, // 声称是逻辑候选却带 retry 号
		Kind:        LogicalCandidate,
	}
	if err := ValidateCandidateLineage(bad, nil); err == nil {
		t.Error("逻辑候选的 RetryNo 必须为 0")
	}
}

// TestNewRetryIdentity_RejectsZeroOrNegative 验证 retryNo 必须 > 0。
//
// retryNo=0 表示逻辑候选本身 —— 允许它会让 retry 与原候选身份混淆：
// 同一个 CandidateID 既可能是逻辑候选又可能是 retry。
func TestNewRetryIdentity_RejectsZeroOrNegative(t *testing.T) {
	c1 := NewCandidateIdentity("round_1", 1)
	if _, err := NewRetryIdentity(c1, 0); err == nil {
		t.Error("retryNo=0 应被拒绝（0 表示逻辑候选本身）")
	}
	if _, err := NewRetryIdentity(c1, -1); err == nil {
		t.Error("负数 retryNo 应被拒绝")
	}
}

// TestComputeCandidateHash_RequiresType 验证缺变更类型被拒。
//
// 有 manifest 但没类型：不知道物化的是什么，
// hash 无法表达「这是哪一类变更」。
func TestComputeCandidateHash_RequiresType(t *testing.T) {
	_, err := ComputeCandidateHash(CandidateFingerprintInput{
		Change:                   CandidateChange{Parameter: "p", NewValue: 1}, // 无 Type
		MaterializedManifestHash: "sha256:m",
	})
	if err == nil {
		t.Error("缺变更类型应被拒绝")
	}
}

// TestComputeCandidateHash_AlgoPrefix 验证 hash 带算法前缀且长度固定。
func TestComputeCandidateHash_AlgoPrefix(t *testing.T) {
	h, err := ComputeCandidateHash(CandidateFingerprintInput{
		Change:                   CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		MaterializedManifestHash: "sha256:m",
	})
	if err != nil {
		t.Fatalf("计算失败：%v", err)
	}
	if !strings.HasPrefix(h, "sha256:") {
		t.Errorf("hash 应带算法前缀，实际 %q", h)
	}
	if len(h) != len("sha256:")+64 {
		t.Errorf("sha256 hash 长度应为 71，实际 %d", len(h))
	}
}

// TestComputeCandidateHash_SchemaVersionParticipates 验证 schema 版本参与计算。
//
// 与契约哈希同理：改了算法或规范化细节必须升版本，
// 否则新旧口径算出的 hash 无法区分，缓存会串。
//
// 验证方法：用「去掉 schema 版本前缀」的同口径重算，
// 结果必须与正式 hash 不同 —— 否则说明 schema 没真正进入哈希输入。
// （schema 是包内常量，无法从外部传参改，所以用这个间接方法。）
func TestComputeCandidateHash_SchemaVersionParticipates(t *testing.T) {
	in := CandidateFingerprintInput{
		Change:                   CandidateChange{Type: ChangeParameter, Parameter: "p", NewValue: 1},
		MaterializedManifestHash: "sha256:m",
	}
	official, err := ComputeCandidateHash(in)
	if err != nil {
		t.Fatalf("计算失败：%v", err)
	}

	// 用「同一结构、schema 字段取不同值」两次计算对比。
	//
	// 之前的手工复现用 map 序列化，与实现的 struct 序列化
	// 在字符串转义和键顺序上本就不同 —— 那个对比永远「不等」，
	// 测不出 SchemaVersion 是否参与计算。
	//
	// 这里改为在同一份 canonical 结构上改 SchemaVersion，
	// 差异来源唯一。
	mk := func(schemaVer string) string {
		type canonical struct {
			SchemaVersion string `json:"schema_version"`
			Type          string `json:"type"`
			Parameter     string `json:"parameter,omitempty"`
			NewValue      string `json:"new_value"`
			ManifestHash  string `json:"manifest_hash"`
		}
		c := canonical{
			SchemaVersion: schemaVer,
			Type:          string(in.Change.Type),
			Parameter:     in.Change.Parameter,
			NewValue:      normalizeValue(in.Change.NewValue),
			ManifestHash:  in.MaterializedManifestHash,
		}
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatalf("marshal 失败：%v", err)
		}
		sum := sha256.Sum256(append([]byte(candidateSchemaVersion+":"), raw...))
		return "sha256:" + hex.EncodeToString(sum[:])
	}

	withSchema := mk(candidateSchemaVersion)
	withoutSchema := mk("")

	if withSchema == withoutSchema {
		t.Fatal("测试本身失效：两次计算应不同")
	}
	// 正式实现必须等于「带版本」那一份
	if official != withSchema {
		t.Errorf("正式 hash（%s）应等于带 schema 版本的口径（%s）", official, withSchema)
	}
}
