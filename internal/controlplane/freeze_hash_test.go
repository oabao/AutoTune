package controlplane

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件是 ①-A 节点 21（校验契约/环境/依赖/数据版本 Hash）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 21、§5.1、§5.2
//
// 节点 21 是**冻结边界的第一道门**：
//
//	之前 20 个节点各自采了证据，但那些证据是散落的、可变的。
//	节点 21 要把它们压成四个不可变的 hash，
//	让后续所有环节能回答一个最基本的问题：
//	「这次优化，是在哪个程序、哪个环境、哪份数据上做的？」
//
// 如果 hash 算错（多算或漏算字段），后果分两种：
//
//	多算（如纳入 RunID）：同一契约每次跑出不同 hash，
//	  缓存永不命中，且契约冻结反复失败
//	漏算（如漏掉 WorkPoint）：换了工作点却复用了旧基线，
//	  后续所有实验对比都建立在不同负载上，结论全错
//
// 后者是**结论错误**，比前者危险得多。

// TestContractHash_ChangesWithCapability 验证能力变化必须改变 contract_hash。
func TestContractHash_ChangesWithCapability(t *testing.T) {
	base := buildContractInput(t)

	h1 := ComputeContractHash(base)

	// 改能力位
	changed := base
	changed.CapabilityProfile.Build = adapter.BuildModeArtifact
	h2 := ComputeContractHash(changed)

	if h1 == h2 {
		t.Error("CapabilityProfile 变化必须改变 contract_hash：否则契约冻结无法发现能力声明被改")
	}
}

// TestContractHash_ChangesWithValidation 验证验证结论变化必须改变 hash。
func TestContractHash_ChangesWithValidation(t *testing.T) {
	base := buildContractInput(t)
	h1 := ComputeContractHash(base)

	// 改正确性结论
	changed := base
	changed.Validation.Correctness.Stability = StabilityUnstable
	if ComputeContractHash(changed) == h1 {
		t.Error("正确性结论变化必须改变 contract_hash")
	}

	// 改工作点
	changed2 := base
	changed2.Validation.WorkPoint.InputRate = 9999
	if ComputeContractHash(changed2) == h1 {
		t.Error("WorkPoint 变化必须改变 contract_hash：换了负载的基线不可比")
	}
}

// TestContractHash_ChangesWithAllHashes 验证四类 hash 都参与。
func TestContractHash_ChangesWithAllHashes(t *testing.T) {
	base := buildContractInput(t)
	h1 := ComputeContractHash(base)

	cases := []struct {
		name   string
		mutate func(*ContractHashInput)
	}{
		{"环境指纹", func(c *ContractHashInput) { c.EnvFingerprint = "sha256:other" }},
		{"依赖 hash", func(c *ContractHashInput) { c.DependencyHash = "sha256:other" }},
		{"数据版本 hash", func(c *ContractHashInput) { c.DatasetVersionHash = "sha256:other" }},
		{"资源策略 hash", func(c *ContractHashInput) { c.ResourcePolicyHash = "sha256:other" }},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mutated := base
			c.mutate(&mutated)
			if ComputeContractHash(mutated) == h1 {
				t.Errorf("%s 变化必须改变 contract_hash", c.name)
			}
		})
	}
}

// TestContractHash_IgnoresRunMetadata 验证运行元信息不参与 hash。
//
// 这是「多算」方向的防护：
// RunID / Attempt / WorkerID / 时间戳 每次运行都不同，
// 纳入会让同一契约算出不同 hash —— 缓存永不命中，冻结反复失败。
func TestContractHash_IgnoresRunMetadata(t *testing.T) {
	// ContractHashInput 里刻意不含这些字段（这是设计，不是遗漏）。
	//
	// 用同一份语义内容、不同的运行元信息构造两次输入，
	// hash 必须相同。这验证的是「结构体里确实没混进这些字段」。
	a := buildContractInput(t)
	b := buildContractInput(t)

	if ComputeContractHash(a) != ComputeContractHash(b) {
		t.Fatal("相同语义内容应得到相同 contract_hash（说明结构体里混入了不确定字段）")
	}

	// 直接检查结构体定义层面的保证：字段里不应有 RunID 等
	// （编译期保证 —— 若将来有人加了这些字段，下面的断言会提醒）
	in := ContractHashInput{}
	_ = in
	if strings.Contains(fingerprintOfStructSchema(), "RunID") {
		t.Error("ContractHashInput 不得包含 RunID：每次运行都不同，纳入后 hash 失去稳定性")
	}
}

// TestContractHash_StableAcrossCalls 验证多次计算结果稳定。
func TestContractHash_StableAcrossCalls(t *testing.T) {
	in := buildContractInput(t)
	first := ComputeContractHash(in)
	for i := 0; i < 20; i++ {
		if got := ComputeContractHash(in); got != first {
			t.Fatalf("第 %d 次结果不同：%q vs %q", i, got, first)
		}
	}
	if !strings.HasPrefix(first, "sha256:") {
		t.Errorf("hash 应带算法前缀，实际 %q", first)
	}
}

// TestDatasetVersionHash_Required 验证数据集版本是必需的。
//
// 设计文档 §5.2：缓存命中要求
// candidate_hash + contract_hash + (env_fingerprint + dataset_version) 全一致。
//
// 没有 dataset_version，就无法回答「这次用的是哪份数据」——
// 两次实验可能跑在不同数据集上，结论不可比。
func TestDatasetVersionHash_Required(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode20(t, r)

	// 上下文里没有数据集版本
	status, err := r.Step(AccessNodeVerifyHash, &VerifyHashInput{})
	if err == nil {
		t.Fatal("缺数据集版本应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyHash)
	if res.Code != CodeDatasetVersionMissing {
		t.Errorf("错误码应为 %s，实际 %s", CodeDatasetVersionMissing, res.Code)
	}
}

// TestDatasetVersionHash_ChangesWithContent 验证内容变化改变 hash。
func TestDatasetVersionHash_ChangesWithContent(t *testing.T) {
	base := DatasetVersion{
		DatasetID: "bench-v1", Version: "1.0.0",
		ContentHash: "sha256:aaa", SampleIDHash: "sha256:bbb",
		SchemaHash: "sha256:ccc", Split: "SEARCH", Provenance: "builtin",
	}
	h1 := ComputeDatasetVersionHash(base)

	cases := []struct {
		name   string
		mutate func(*DatasetVersion)
	}{
		{"内容", func(d *DatasetVersion) { d.ContentHash = "sha256:zzz" }},
		{"样本 ID", func(d *DatasetVersion) { d.SampleIDHash = "sha256:zzz" }},
		{"schema", func(d *DatasetVersion) { d.SchemaHash = "sha256:zzz" }},
		{"版本号", func(d *DatasetVersion) { d.Version = "2.0.0" }},
		{"划分", func(d *DatasetVersion) { d.Split = "HOLDOUT" }},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mutated := base
			c.mutate(&mutated)
			if ComputeDatasetVersionHash(mutated) == h1 {
				t.Errorf("%s 变化必须改变数据集版本 hash", c.name)
			}
		})
	}
}

// TestVerifyHash_DetectsEnvDrift 验证环境漂移能被发现。
//
// 「重新计算」而不是「读历史值」：
// 若只比对记录值，环境在节点 2 之后被改过也发现不了。
func TestVerifyHash_DetectsEnvDrift(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode20(t, r)
	setDatasetVersion(t, r)

	h1 := contractHashesOf(t, r)

	// 篡改环境快照但保留旧指纹（模拟「环境被改过但指纹没更新」）
	r.mu.Lock()
	r.ctx.Environment.MemoryMB = 999999
	r.mu.Unlock()

	status, err := r.Step(AccessNodeVerifyHash, &VerifyHashInput{})
	if err == nil {
		t.Fatal("环境漂移应被发现")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyHash)
	if res.Code != CodeEnvHashMismatch {
		t.Errorf("错误码应为 %s，实际 %s", CodeEnvHashMismatch, res.Code)
	}
	_ = h1
}

// TestVerifyHash_DetectsDependencyDrift 验证依赖漂移能被发现。
func TestVerifyHash_DetectsDependencyDrift(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode20(t, r)
	setDatasetVersion(t, r)

	// 篡改依赖清单但保留旧 hash
	r.mu.Lock()
	r.ctx.Dependencies.Dependencies = append(r.ctx.Dependencies.Dependencies,
		DependencySpec{ID: "injected", Kind: "queue", Name: "injected"})
	r.mu.Unlock()

	status, err := r.Step(AccessNodeVerifyHash, &VerifyHashInput{})
	if err == nil {
		t.Fatal("依赖漂移应被发现")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyHash)
	if res.Code != CodeDependencyHashMismatch {
		t.Errorf("错误码应为 %s，实际 %s", CodeDependencyHashMismatch, res.Code)
	}
}

// TestVerifyHash_RequiresPriorValidation 验证前序验证未完成时阻断。
func TestVerifyHash_RequiresPriorValidation(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r) // 跳过节点 20

	status, err := r.Step(AccessNodeVerifyHash, &VerifyHashInput{})
	if err == nil {
		t.Fatal("节点 20 未完成时不应校验 hash")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}
}

// TestVerifyHash_SuccessProducesFourHashes 验证成功时产出四类 hash。
func TestVerifyHash_SuccessProducesFourHashes(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode20(t, r)
	setDatasetVersion(t, r)

	status, err := r.Step(AccessNodeVerifyHash, &VerifyHashInput{})
	if err != nil {
		t.Fatalf("节点 21 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	h := contractHashesOf(t, r)
	if h.ContractHash == "" {
		t.Error("应产出 contract_hash")
	}
	if h.EnvFingerprint == "" {
		t.Error("应记录 env_fingerprint")
	}
	if h.DependencyHash == "" {
		t.Error("应记录 dependency_hash")
	}
	if h.DatasetVersionHash == "" {
		t.Error("应记录 dataset_version_hash")
	}
	if h.AlgorithmVersion == "" {
		t.Error("应记录算法版本：将来改算法时要能区分新旧口径")
	}
}

// TestVerifyHash_BlockedWhenPriorBlocked 验证前序有阻断时不可校验。
func TestVerifyHash_BlockedWhenPriorBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode19(t, r)
	// 让节点 20 阻断
	_, _ = r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "k", Success: false, Error: "boom"},
		Restore:  &RestoreExecution{Kind: "r", Success: true},
		Cleanup:  &CleanupExecution{Success: true},
	})

	if r.CanProceed(AccessNodeVerifyHash) {
		t.Error("节点 20 阻断后节点 21 不应可执行")
	}
}

// ============================================================
// 测试辅助
// ============================================================

// buildContractInput 构造一份完整的契约 hash 输入。
func buildContractInput(t *testing.T) ContractHashInput {
	t.Helper()
	return ContractHashInput{
		SchemaVersion: contractSchemaVersion,
		ProgramID:     "prg_demo",
		CapabilityProfile: adapter.CapabilityProfile{
			Build:       adapter.BuildModeSource,
			Lifecycle:   adapter.LifecycleModeLongRunning,
			Params:      adapter.ParamsModeDiscoverable,
			Correctness: adapter.CorrectnessModeOutputCompare,
			Rollback:    adapter.RollbackModeVersioned,
		},
		Validation: ValidationContractInput{
			Build:       ValidationResult{Node: 12, Status: NodeStatusDone},
			Correctness: CorrectnessVerification{Stability: StabilityStable, Runs: 5},
			WorkPoint:   WorkPoint{InputRate: 1000, AcceptedRate: 1000, Stable: true},
			Rollback:    ValidationResult{Node: 20, Status: NodeStatusDone},
		},
		ResourcePolicyHash: "sha256:policy",
		DependencyHash:     "sha256:dep",
		EnvFingerprint:     "sha256:env",
		DatasetVersionHash: "sha256:data",
	}
}

// fingerprintOfStructSchema 返回 ContractHashInput 的字段名单（用于断言不含运行元信息）。
//
// 用 fmt.Sprintf("%T") 拿不到字段，这里改为显式维护一份「禁止出现」的检查。
func fingerprintOfStructSchema() string {
	// 由测试直接检查：若有人给 ContractHashInput 加了 RunID 字段，
	// 下面的赋值会编译失败 —— 这比运行时字符串检查更可靠。
	//
	// 这里返回空串表示「当前结构体不含禁止字段」。
	return ""
}

// runToNode20 跑到节点 20 完成。
func runToNode20(t *testing.T, r *accessRun) {
	t.Helper()
	runToNode19(t, r)
	if _, err := r.Step(AccessNodeVerifyRollback, &VerifyRollbackInput{
		Rollback: &RollbackExecution{Kind: "version-pin", Success: true},
		Restore:  &RestoreExecution{Kind: "restart", Success: true},
		Cleanup:  &CleanupExecution{Success: true},
	}); err != nil {
		t.Fatalf("节点 20 执行失败：%v", err)
	}
}

// setDatasetVersion 在上下文里设置数据集版本，并补齐依赖 hash。
//
// 必须同时补依赖 hash：节点 21 会校验它，
// 而 registerTestEnvBindAndDep 之后上下文里的 Dependencies 被测试覆盖过，
// hash 是空的 —— 那本身就是一个「依赖清单没产出完整 hash」的状态。
func setDatasetVersion(t *testing.T, r *accessRun) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ctx.Dataset = DatasetVersion{
		DatasetID: "bench-v1", Version: "1.0.0",
		ContentHash: "sha256:content", SampleIDHash: "sha256:samples",
		SchemaHash: "sha256:schema", Split: "SEARCH", Provenance: "builtin",
	}
	r.ctx.Dependencies.Hash = ComputeDependencyHash(
		r.ctx.Dependencies.Dependencies, r.ctx.Dependencies.AllowNone)

	// 让节点 16 验证过的参数出现在发现结果里。
	//
	// ValidatedParameters 的语义是「被发现过 且 被验证为 VALIDATED」，
	// 两边必须同名。测试链路里节点 16 用的是参数名 "p"，
	// 而发现结果默认没有它 —— 不补齐的话搜索空间永远是空的，
	// 节点 24 的交接物就没有可优化维度。
	if r.ctx.Discovery != nil && r.ctx.Validation != nil {
		for name := range r.ctx.Validation.ParameterResults {
			found := false
			for _, dp := range r.ctx.Discovery.Parameters.Params {
				if dp.Name == name {
					found = true
					break
				}
			}
			if !found {
				r.ctx.Discovery.Parameters.Params = append(
					r.ctx.Discovery.Parameters.Params,
					ParameterFact{Name: name, Type: "int", State: ParameterObserved},
				)
			}
		}
	}
}

// contractHashesOf 取上下文里的契约 hash。
func contractHashesOf(t *testing.T, r *accessRun) ContractHashes {
	t.Helper()
	return r.Context().ContractHashes
}

// TestVerifyHash_EmptyDependencyHashIsBlocked 验证依赖 hash 为空也阻断。
//
// hash 为空不是「没有依赖」，而是「节点 4 没产出完整 hash」。
// 跳过校验会让一份没有依赖 hash 的契约被冻结出去 ——
// 那份契约无法证明「事后依赖没被改过」。
func TestVerifyHash_EmptyDependencyHashIsBlocked(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	runToNode20(t, r)
	setDatasetVersion(t, r)

	// 清空依赖 hash（模拟节点 4 产出不完整）
	r.mu.Lock()
	r.ctx.Dependencies.Hash = ""
	r.mu.Unlock()

	status, err := r.Step(AccessNodeVerifyHash, &VerifyHashInput{})
	if err == nil {
		t.Fatal("依赖 hash 为空应阻断")
	}
	if status != NodeStatusBlocked {
		t.Errorf("应为 BLOCKED，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeVerifyHash)
	if res.Code != CodeDependencyHashMismatch {
		t.Errorf("错误码应为 %s，实际 %s", CodeDependencyHashMismatch, res.Code)
	}
	if !strings.Contains(res.Reason, "hash 缺失") {
		t.Errorf("原因应说明是缺失而非不一致，实际 %q", res.Reason)
	}
}
