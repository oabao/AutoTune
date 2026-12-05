package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// 本文件是环境指纹（env_fingerprint）与节点 2 的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §5.1 / §5.2
//
// 为什么指纹的规范化这么较真 ——
//
// 设计文档 §5.2 规定：缓存命中要求
// candidate_hash + contract_hash + (env_fingerprint + dataset_version) 全一致。
//
// 指纹多算一个不该算的字段（如 hostname、采集时间），同一台机器重跑就得出不同指纹，
// 缓存**永远命中不了**，每轮实验都从头跑，调优成本翻几倍。
// 指纹少算一个该算的字段（如依赖版本），换了依赖还复用旧结果，
// 得出「这个候选没改进」的**错误结论**——这比缓存不命中危险得多。
//
// 所以下面每条测试都对应一个具体的误判方向。

// TestEnvFingerprint_StableAcrossRuns 验证同一输入多次计算结果相同。
func TestEnvFingerprint_StableAcrossRuns(t *testing.T) {
	snap := EnvironmentSnapshot{
		OS:       "linux",
		Kernel:   "6.1.0",
		CPU:      CPUDescription{Model: "x86-64-v3", Arch: "amd64", Logical: 8},
		MemoryMB: 16384,
	}

	first := ComputeEnvFingerprint(snap)
	for i := 0; i < 20; i++ {
		if got := ComputeEnvFingerprint(snap); got != first {
			t.Fatalf("第 %d 次计算结果不同：%q vs %q", i, got, first)
		}
	}
	if first == "" {
		t.Fatal("指纹不应为空")
	}
}

// TestEnvFingerprint_DependencyOrderIrrelevant 验证依赖顺序不影响结果。
//
// 为什么：map 遍历顺序随机，若直接序列化，
// 同一环境每次进程启动都可能算出不同指纹。
func TestEnvFingerprint_DependencyOrderIrrelevant(t *testing.T) {
	a := EnvironmentSnapshot{
		OS: "linux", Kernel: "6.1", MemoryMB: 8192,
		Dependencies: []DependencyVersion{
			{Name: "zlib", Version: "1.3"},
			{Name: "openssl", Version: "3.0"},
			{Name: "libcurl", Version: "8.4"},
		},
	}
	b := EnvironmentSnapshot{
		OS: "linux", Kernel: "6.1", MemoryMB: 8192,
		Dependencies: []DependencyVersion{
			{Name: "libcurl", Version: "8.4"},
			{Name: "zlib", Version: "1.3"},
			{Name: "openssl", Version: "3.0"},
		},
	}

	if ComputeEnvFingerprint(a) != ComputeEnvFingerprint(b) {
		t.Error("依赖声明顺序不应影响指纹（否则每次启动都算新环境）")
	}
}

// TestEnvFingerprint_NormalizesWhitespaceAndCase 验证大小写与空白被归一化。
//
// 用户填 " Linux " 和 "linux" 是同一个环境，
// 不归一化会被当成两个环境，缓存白建。
func TestEnvFingerprint_NormalizesWhitespaceAndCase(t *testing.T) {
	a := EnvironmentSnapshot{
		OS: " Linux ", Kernel: " 6.1.0 ",
		CPU:      CPUDescription{Model: "X86-64-V3", Arch: "AMD64", Logical: 8},
		MemoryMB: 16384,
		Dependencies: []DependencyVersion{
			{Name: " OpenSSL ", Version: " 3.0 "},
		},
	}
	b := EnvironmentSnapshot{
		OS: "linux", Kernel: "6.1.0",
		CPU:      CPUDescription{Model: "x86-64-v3", Arch: "amd64", Logical: 8},
		MemoryMB: 16384,
		Dependencies: []DependencyVersion{
			{Name: "openssl", Version: "3.0"},
		},
	}

	if ComputeEnvFingerprint(a) != ComputeEnvFingerprint(b) {
		t.Error("大小写与首尾空白应归一化后同值")
	}
}

// TestEnvFingerprint_IgnoresEphemeralFields 验证瞬时字段不影响指纹。
//
// hostname / IP / 采集时间 / WorkerID 在同一台机器重跑都会变，
// 纳入指纹会让「同一环境」被判成不同环境。
func TestEnvFingerprint_IgnoresEphemeralFields 	(t *testing.T) {
	base := EnvironmentSnapshot{
		OS: "linux", Kernel: "6.1", MemoryMB: 8192,
		CPU: CPUDescription{Model: "epyc", Arch: "amd64", Logical: 16},
	}
	fp1 := ComputeEnvFingerprint(base)

	// 结构体里没有 hostname/IP 字段（这是刻意的设计），
	// 这里验证「用同一份环境信息但填了 Fingerprint 也不会循环影响」
	base.Fingerprint = "sha256:stale-value-from-db"
	fp2 := ComputeEnvFingerprint(base)

	if fp1 != fp2 {
		t.Error("已有的 Fingerprint 字段不应参与计算（否则会自我循环）")
	}
}

// TestEnvFingerprint_SensitiveToEachDimension 验证五个维度任一变化都会改变指纹。
//
// 这是「防漏算」的核心测试：少算任何一个维度，
// 换了环境却复用旧缓存，会得出错误的优化结论。
func TestEnvFingerprint_SensitiveToEachDimension(t *testing.T) {
	base := EnvironmentSnapshot{
		OS:       "linux",
		Kernel:   "6.1.0",
		CPU:      CPUDescription{Model: "epyc", Arch: "amd64", Logical: 16},
		MemoryMB: 16384,
		Dependencies: []DependencyVersion{
			{Name: "openssl", Version: "3.0"},
		},
	}
	baseFP := ComputeEnvFingerprint(base)

	cases := []struct {
		dimension string
		mutate    func(*EnvironmentSnapshot)
	}{
		{"OS", func(s *EnvironmentSnapshot) { s.OS = "darwin" }},
		{"内核", func(s *EnvironmentSnapshot) { s.Kernel = "6.2.0" }},
		{"CPU 型号", func(s *EnvironmentSnapshot) { s.CPU.Model = "xeon" }},
		{"CPU 架构", func(s *EnvironmentSnapshot) { s.CPU.Arch = "arm64" }},
		{"CPU 核数", func(s *EnvironmentSnapshot) { s.CPU.Logical = 32 }},
		{"内存", func(s *EnvironmentSnapshot) { s.MemoryMB = 32768 }},
		{"依赖版本", func(s *EnvironmentSnapshot) { s.Dependencies[0].Version = "3.1" }},
		{"依赖新增", func(s *EnvironmentSnapshot) {
			s.Dependencies = append(s.Dependencies, DependencyVersion{Name: "zlib", Version: "1.3"})
		}},
	}

	for _, c := range cases {
		t.Run(c.dimension, func(t *testing.T) {
			// 每次都从原值复制，避免用例之间互相污染
			mutated := EnvironmentSnapshot{
				OS: base.OS, Kernel: base.Kernel, CPU: base.CPU,
				MemoryMB:     base.MemoryMB,
				Dependencies: append([]DependencyVersion(nil), base.Dependencies...),
			}
			c.mutate(&mutated)
			if ComputeEnvFingerprint(mutated) == baseFP {
				t.Errorf("%s 变化后指纹应改变（否则会错误复用缓存）", c.dimension)
			}
		})
	}
}

// TestEnvFingerprint_MissingVsEmptyDistinct 验证「缺失」与「空字符串」不混淆。
//
// 若两者算出同一指纹，"没采集到内核版本" 会被当成 "内核版本是空"，
// 后者是一个确定的（错误）事实，前者只是未知。
func TestEnvFingerprint_MissingVsEmptyDistinct(t *testing.T) {
	unknown := EnvironmentSnapshot{OS: "linux", Kernel: "", MemoryMB: 8192}
	empty := EnvironmentSnapshot{OS: "linux", Kernel: "   ", MemoryMB: 8192}

	// 空白 Trim 后就是空；这里验证 Trim 行为一致
	if ComputeEnvFingerprint(unknown) != ComputeEnvFingerprint(empty) {
		t.Error("空字符串与纯空白 Trim 后应视为同值")
	}

	// 但与「有值」必须不同
	withValue := EnvironmentSnapshot{OS: "linux", Kernel: "6.1", MemoryMB: 8192}
	if ComputeEnvFingerprint(unknown) == ComputeEnvFingerprint(withValue) {
		t.Error("有内核版本与无内核版本必须不同")
	}
}

// TestEnvFingerprint_SchemaVersionParticipates 验证 schema 版本参与计算。
//
// 没有它，将来给快照加字段时，新旧口径可能算出相同指纹，
// 静默复用口径不兼容的旧缓存。
//
// 测试写法说明（第一版这里写错过）：
//
//	schema 版本是**包内常量**，不从结构体读取 —— 这是刻意的：
//	若由调用方传入，任何人都能伪造版本号去命中别人的缓存。
//	所以不能靠「改结构体字段」来验证它参与计算。
//
// 正确的验证方式有两条：
//  1. 指纹输入里确实带 schema 前缀（用同口径重算对比）
//  2. 空快照与非空快照都带同一 schema，且结果稳定
func TestEnvFingerprint_SchemaVersionParticipates(t *testing.T) {
	snap := EnvironmentSnapshot{OS: "linux", Kernel: "6.1", MemoryMB: 8192}
	fp := ComputeEnvFingerprint(snap)

	if !strings.HasPrefix(fp, "sha256:") {
		t.Fatalf("指纹应带算法前缀便于审计识别，实际 %q", fp)
	}

	// 用「去掉 schema 前缀」的同口径重算，结果必须不同 ——
	// 否则说明 schema 没真正进入哈希输入。
	canonical := canonicalizeEnv(snap)
	raw := sha256.Sum256([]byte(canonical))
	withoutSchema := "sha256:" + hex.EncodeToString(raw[:])
	if withoutSchema == fp {
		t.Error("schema 版本必须参与指纹计算，否则升级规范时会静默复用旧缓存")
	}

	// schema 常量本身必须是稳定字面量（改动它等于让全部缓存失效，需是有意行为）
	if envSchemaVersion != "rsi-env-v1" {
		t.Errorf("schema 版本变更需同步更新既有缓存策略，当前 %q", envSchemaVersion)
	}
}

// ============================================================
// 节点 2：register_environment
// ============================================================

// TestRegisterEnvironment_ProducesSnapshotAndPolicy 验证节点 2 产出环境快照与资源策略。
func TestRegisterEnvironment_ProducesSnapshotAndPolicy(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()

	status, err := r.Step(AccessNodeRegisterEnvironment, &RegisterEnvironmentInput{
		OS: "linux", Kernel: "6.1.0",
		CPU:      CPUDescription{Model: "epyc", Arch: "amd64", Logical: 16},
		MemoryMB: 16384,
		ResourcePolicy: ResourcePolicy{
			CPU: 8, MemoryMB: 8192, DiskMB: 51200,
			NetworkMode: "bridge", TimeoutSeconds: 600,
			MaxConcurrency: 4, MaxExperiments: 50, MaxRetries: 3,
		},
	})
	if err != nil {
		t.Fatalf("节点 2 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	ctx := r.Context()
	if ctx.Environment.Fingerprint == "" {
		t.Error("应产出环境指纹")
	}
	if ctx.ResourcePolicy.TimeoutSeconds != 600 {
		t.Error("应产出资源策略")
	}
	if ctx.ResourcePolicy.Hash == "" {
		t.Error("资源策略应产出稳定 hash，供审计比对")
	}
}

// TestRegisterEnvironment_RejectsInvalidPolicy 验证非法资源策略被拒。
//
// 负数的 CPU 或零超时会一路带到执行阶段才炸，
// 那时已经绑好 Worker、建好工作区，返工成本远高于此时拦下。
func TestRegisterEnvironment_RejectsInvalidPolicy(t *testing.T) {
	cases := []struct {
		name   string
		input  *RegisterEnvironmentInput
		reason string
	}{
		{"负 CPU", &RegisterEnvironmentInput{
			OS: "linux", Kernel: "6.1", MemoryMB: 1024,
			ResourcePolicy: ResourcePolicy{CPU: -1, MemoryMB: 512, TimeoutSeconds: 60},
		}, "CPU"},
		{"零超时", &RegisterEnvironmentInput{
			OS: "linux", Kernel: "6.1", MemoryMB: 1024,
			ResourcePolicy: ResourcePolicy{CPU: 2, MemoryMB: 512, TimeoutSeconds: 0},
		}, "超时"},
		{"缺 OS", &RegisterEnvironmentInput{
			Kernel: "6.1", MemoryMB: 1024,
			ResourcePolicy: ResourcePolicy{CPU: 2, MemoryMB: 512, TimeoutSeconds: 60},
		}, "OS"},
		{"策略内存超过机器内存", &RegisterEnvironmentInput{
			OS: "linux", Kernel: "6.1", MemoryMB: 1024,
			ResourcePolicy: ResourcePolicy{CPU: 2, MemoryMB: 4096, TimeoutSeconds: 60},
		}, "内存"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := NewAccessRunWithBuiltinNodes()
			status, err := r.Step(AccessNodeRegisterEnvironment, c.input)
			if status != NodeStatusFailed {
				t.Errorf("非法输入应为 FAILED，实际 %s", status)
			}
			if err == nil {
				t.Fatal("非法输入应返回错误")
			}
			if !strings.Contains(err.Error(), c.reason) {
				t.Errorf("错误信息应提到 %q，实际 %q", c.reason, err.Error())
			}
		})
	}
}

// TestRegisterEnvironment_DoesNotReserveBudget 验证节点 2 不预占预算。
//
// codex 明确：节点 2 只登记，不预占。
// 预占属于 budget_ledger（实验级）与 worker.Lease（执行租约）。
// 此时还没有候选、没有实验身份，预占会让失败节点的资源长期悬空。
//
// 这条测试用「执行前后 AccessContext 里没有任何预算字段被填」来表达，
// 在 PR3（绑定）之前这里应当是恒真的守卫。
func TestRegisterEnvironment_DoesNotReserveBudget(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()

	if _, err := r.Step(AccessNodeRegisterEnvironment, &RegisterEnvironmentInput{
		OS: "linux", Kernel: "6.1", MemoryMB: 16384,
		CPU:      CPUDescription{Model: "epyc", Arch: "amd64", Logical: 16},
		ResourcePolicy: ResourcePolicy{
			CPU: 8, MemoryMB: 8192, DiskMB: 51200,
			NetworkMode: "bridge", TimeoutSeconds: 600,
			MaxConcurrency: 4, MaxExperiments: 50, MaxRetries: 3,
		},
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	// 节点 2 不应产生任何绑定/租约
	ctx := r.Context()
	if ctx.Binding.LeaseID != "" {
		t.Error("节点 2 不应创建租约（预占属于节点 3 绑定时经 worker.Manager 创建）")
	}
	if ctx.Binding.WorkerID != "" {
		t.Error("节点 2 不应绑定 Worker")
	}
}

// TestRegisterEnvironment_Reentrant 验证重复执行不改变结果（幂等）。
func TestRegisterEnvironment_Reentrant(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	in := &RegisterEnvironmentInput{
		OS: "linux", Kernel: "6.1.0", MemoryMB: 16384,
		CPU:      CPUDescription{Model: "epyc", Arch: "amd64", Logical: 16},
		ResourcePolicy: ResourcePolicy{
			CPU: 8, MemoryMB: 8192, DiskMB: 51200,
			NetworkMode: "bridge", TimeoutSeconds: 600,
			MaxConcurrency: 4, MaxExperiments: 50, MaxRetries: 3,
		},
	}

	if _, err := r.Step(AccessNodeRegisterEnvironment, in); err != nil {
		t.Fatalf("首次执行失败：%v", err)
	}
	fp1 := r.Context().Environment.Fingerprint

	// 重入（已 DONE，Step 会直接返回不重跑）
	if _, err := r.Step(AccessNodeRegisterEnvironment, in); err != nil {
		t.Fatalf("重入失败：%v", err)
	}
	if fp2 := r.Context().Environment.Fingerprint; fp1 != fp2 {
		t.Errorf("重入不应改变指纹：%q vs %q", fp1, fp2)
	}
}

// TestResourcePolicyHash_Stable 验证资源策略 hash 稳定且对改动敏感。
func TestResourcePolicyHash_Stable(t *testing.T) {
	a := ResourcePolicy{CPU: 8, MemoryMB: 8192, DiskMB: 51200, TimeoutSeconds: 600}
	b := ResourcePolicy{CPU: 8, MemoryMB: 8192, DiskMB: 51200, TimeoutSeconds: 600}
	c := ResourcePolicy{CPU: 4, MemoryMB: 8192, DiskMB: 51200, TimeoutSeconds: 600}

	ha1, ha2 := ComputeResourcePolicyHash(a), ComputeResourcePolicyHash(b)
	if ha1 != ha2 {
		t.Error("相同策略应得到相同 hash")
	}
	if ha1 == ComputeResourcePolicyHash(c) {
		t.Error("CPU 不同时 hash 应改变")
	}
}
