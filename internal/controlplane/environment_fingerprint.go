package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// 本文件实现环境指纹与环境/策略的规范化。
//
// 设计依据：docs/design/evolution-core-flow-design.md §5.1 / §5.2
//
// 指纹的两种误判方向，代价不对称：
//
//	多算一个不该算的字段（hostname/时间/IP）
//	  → 同一台机器重跑算出不同指纹 → 缓存永远不命中 → 每轮实验重跑，调优成本翻倍
//	少算一个该算的字段（依赖版本）
//	  → 换了依赖却复用旧缓存 → 得出「这个候选没改进」的错误结论
//
// 后者是**结论错误**，比前者危险得多。所以宁可多算，也不能漏算。
// 但"多算"不能靠随意加字段 —— 只加「描述环境本身」的，不加「描述这次运行」的。

// envSchemaVersion 是环境快照的规范版本。
//
// 参与指纹计算：将来给快照加字段时，新旧口径必须算出不同指纹，
// 否则会静默复用口径不兼容的旧缓存。
const envSchemaVersion = "rsi-env-v1"

// ComputeEnvFingerprint 计算环境指纹。
//
// 算法：sha256("rsi-env-v1:" + canonical_json(normalized(snapshot)))
//
// 为什么要在哈希前做规范化，而不是直接 Marshal 结构体：
//
//   - 字段顺序：JSON Marshal 按结构体定义顺序，顺序一变指纹全变。
//     将来有人调整字段位置，所有缓存失效 —— 这种失效很隐蔽，没人会想到是排版改动。
//   - 依赖顺序：用户填依赖的先后顺序与语义无关，但会改变序列化结果。
//   - 大小写/空白：" Linux " 和 "linux" 是一个环境，不归一化会被当两个。
//   - 已有指纹：snapshot.Fingerprint 若参与计算会自我循环（算出 A → 写入 → 再算得 B）。
//
// 刻意不纳入的字段：
//
//	hostname / IP / 采集时间 / WorkerID / 临时路径
//	——这些是「这次运行」的属性，不是「环境」的属性。
//	同一台机器重跑会变，纳入则缓存永不命中。
func ComputeEnvFingerprint(snap EnvironmentSnapshot) string {
	canonical := canonicalizeEnv(snap)
	sum := sha256.Sum256([]byte(envSchemaVersion + ":" + canonical))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// canonicalEnv 是归一化后的快照表示。
//
// 单独定义而不是复用 EnvironmentSnapshot：
// 结构体将来会加字段（如采集来源），那些字段不该自动参与指纹。
// 显式列出参与计算的字段，加字段时必须主动决定是否纳入 —— 这是个强制检查点。
type canonicalEnv struct {
	Schema  string              `json:"schema"`
	OS      string              `json:"os"`
	Kernel  string              `json:"kernel"`
	CPU     canonicalCPU        `json:"cpu"`
	MemoryM int64               `json:"memory_mb"`
	Deps    []DependencyVersion `json:"deps"`
}

type canonicalCPU struct {
	Model   string `json:"model"`
	Arch    string `json:"arch"`
	Logical int    `json:"logical"`
}

// canonicalizeEnv 把快照规范化为确定的字节序列。
func canonicalizeEnv(snap EnvironmentSnapshot) string {
	norm := canonicalEnv{
		Schema: envSchemaVersion,
		OS:     normalizeToken(snap.OS),
		Kernel: normalizeToken(snap.Kernel),
		CPU: canonicalCPU{
			Model:   normalizeToken(snap.CPU.Model),
			Arch:    normalizeToken(snap.CPU.Arch),
			Logical: snap.CPU.Logical,
		},
		MemoryM: snap.MemoryMB,
	}

	// 依赖：先归一化每条 Name，再按 Name 排序。
	//
	// 排序必须在归一化之后：先排序再归一化的话，
	// "Zlib" 和 "zlib" 会被视为两个不同 key，指向同一条依赖却排在不同位置。
	deps := make([]DependencyVersion, 0, len(snap.Dependencies))
	for _, d := range snap.Dependencies {
		deps = append(deps, DependencyVersion{
			Name:    normalizeToken(d.Name),
			Version: normalizeToken(d.Version),
		})
	}
	sort.Slice(deps, func(i, j int) bool {
		if deps[i].Name != deps[j].Name {
			return deps[i].Name < deps[j].Name
		}
		// 同名依赖按版本排序，保证顺序完全确定
		return deps[i].Version < deps[j].Version
	})
	norm.Deps = deps

	// 用 json.Marshal 而非手拼字符串：
	// 手拼容易在值里含分隔符时产生碰撞（"a|b" 与 "a"、"b" 两种组合同形）。
	b, err := json.Marshal(norm)
	if err != nil {
		// 这里的字段全是字符串和整数，Marshal 不会失败。
		// 真失败说明结构被改坏了，返回空串让上层察觉（空指纹必然不命中缓存，是安全的降级）。
		return ""
	}
	return string(b)
}

// normalizeToken 归一化一个字符串标识。
//
// 只做两件事：去首尾空白、转小写。
//
// 不做更激进的处理（如替换内部空白）：
// CPU 型号 "AMD EPYC 7763" 内部的空格是有意义的，
// 替换掉会让不同型号碰撞成同一个。
func normalizeToken(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// ============================================================
// 资源策略
// ============================================================

// ComputeResourcePolicyHash 计算资源策略的稳定摘要。
//
// 用途：审计比对「这次用的资源策略和上次是否一致」。
// 与 env_fingerprint 分开算：
// 同一环境可以用不同资源策略跑（比如小规模试跑 vs 全量），
// 合并成一个 hash 就分不清「环境变了」还是「策略变了」。
func ComputeResourcePolicyHash(p ResourcePolicy) string {
	// 显式列出参与字段，不含 Hash 自身（否则自我循环）
	payload := struct {
		CPU            int    `json:"cpu"`
		MemoryMB       int64  `json:"memory_mb"`
		DiskMB         int64  `json:"disk_mb"`
		NetworkMode    string `json:"network_mode"`
		TimeoutSeconds int    `json:"timeout_seconds"`
		MaxConcurrency int    `json:"max_concurrency"`
		MaxExperiments int    `json:"max_experiments"`
		MaxRetries     int    `json:"max_retries"`
	}{
		CPU:            p.CPU,
		MemoryMB:       p.MemoryMB,
		DiskMB:         p.DiskMB,
		NetworkMode:    normalizeToken(p.NetworkMode),
		TimeoutSeconds: p.TimeoutSeconds,
		MaxConcurrency: p.MaxConcurrency,
		MaxExperiments: p.MaxExperiments,
		MaxRetries:     p.MaxRetries,
	}

	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ============================================================
// 节点 2：登记环境与资源策略
// ============================================================

// RegisterEnvironmentInput 是「登记环境与资源策略」节点的输入。
type RegisterEnvironmentInput struct {
	OS       string         `json:"os"`
	Kernel   string         `json:"kernel"`
	CPU      CPUDescription `json:"cpu"`
	MemoryMB int64          `json:"memory_mb"`
	// DependencyVersions 是可选的已有依赖版本（如编译器、运行时版本）。
	//
	// 节点 4 采集的是「外部服务依赖」（消息中间件/数据库…），
	// 这里记录的是「环境内的软件版本」，两者不能混：
	// 前者决定拓扑与对账，后者决定指纹。
	Dependencies []DependencyVersion `json:"dependencies,omitempty"`

	ResourcePolicy ResourcePolicy `json:"resource_policy"`
}

// RegisterEnvironmentOutput 是节点 2 的产出。
type RegisterEnvironmentOutput struct {
	Environment    EnvironmentSnapshot `json:"environment"`
	ResourcePolicy ResourcePolicy      `json:"resource_policy"`
}

// runRegisterEnvironmentNode 是节点 2 的执行器。
//
// 职责边界（与 codex 对齐的结论）：
//   - 只登记与校验，**不预占预算**
//   - 不绑定 Worker（节点 3）
//   - 不触碰工作区（节点 5）
//
// 为什么不在这里预占：
//  1. 此时没有候选、没有实验身份，不知道要占哪一份预算
//  2. 节点 4 可能在等用户补依赖，预占会长期悬空
//  3. budget_ledger 是实验级预算，worker.Lease 是执行租约，
//     两者的创建时机都在候选确定之后
func runRegisterEnvironmentNode(input *AccessNodeInput) (NodeResult, error) {
	if input == nil || input.Payload == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "ENV_INPUT_MISSING",
			Reason: "登记环境节点缺少输入",
		}, fmt.Errorf("登记环境节点缺少输入")
	}

	in, ok := input.Payload.(*RegisterEnvironmentInput)
	if !ok || in == nil {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "ENV_INPUT_TYPE",
			Reason: "登记环境节点输入类型错误：期望 *RegisterEnvironmentInput",
		}, fmt.Errorf("登记环境节点输入类型错误：期望 *RegisterEnvironmentInput")
	}

	// OS 必填：没有 OS 无法判断「同一环境」——
	// 同一份二进制在 linux 和 darwin 上性能完全不同。
	if strings.TrimSpace(in.OS) == "" {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "ENV_OS_MISSING",
			Reason: "缺少 OS：无法判断是否同一环境",
		}, fmt.Errorf("缺少 OS：无法判断是否同一环境")
	}

	// 内存必须为正：0 内存的环境不存在，填 0 说明没采集到。
	if in.MemoryMB <= 0 {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "ENV_MEMORY_INVALID",
			Reason: fmt.Sprintf("机器内存必须为正，实际 %d MB", in.MemoryMB),
		}, fmt.Errorf("机器内存必须为正，实际 %d MB", in.MemoryMB)
	}

	policy := in.ResourcePolicy

	// 资源策略校验：这些值错了会一路带到执行阶段才炸。
	if policy.CPU <= 0 {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "POLICY_CPU_INVALID",
			Reason: fmt.Sprintf("资源策略 CPU 必须为正，实际 %d", policy.CPU),
		}, fmt.Errorf("资源策略 CPU 必须为正，实际 %d", policy.CPU)
	}
	if policy.MemoryMB <= 0 {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "POLICY_MEMORY_INVALID",
			Reason: fmt.Sprintf("资源策略内存必须为正，实际 %d MB", policy.MemoryMB),
		}, fmt.Errorf("资源策略内存必须为正，实际 %d MB", policy.MemoryMB)
	}
	// 策略内存不能超过机器内存：
	// 超了意味着必然跑不起来，此时拦下比绑好 Worker 再失败便宜得多。
	if policy.MemoryMB > in.MemoryMB {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "POLICY_MEMORY_EXCEEDS_MACHINE",
			Reason: fmt.Sprintf("资源策略内存 %d MB 超过机器内存 %d MB", policy.MemoryMB, in.MemoryMB),
		}, fmt.Errorf("资源策略内存 %d MB 超过机器内存 %d MB", policy.MemoryMB, in.MemoryMB)
	}
	if policy.TimeoutSeconds <= 0 {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "POLICY_TIMEOUT_INVALID",
			Reason: fmt.Sprintf("超时时间必须为正，实际 %d 秒", policy.TimeoutSeconds),
		}, fmt.Errorf("超时时间必须为正，实际 %d 秒", policy.TimeoutSeconds)
	}
	if policy.DiskMB < 0 {
		return NodeResult{
			Status: NodeStatusFailed,
			Code:   "POLICY_DISK_INVALID",
			Reason: fmt.Sprintf("磁盘配额不能为负，实际 %d MB", policy.DiskMB),
		}, fmt.Errorf("磁盘配额不能为负，实际 %d MB", policy.DiskMB)
	}

	snap := EnvironmentSnapshot{
		SchemaVersion: envSchemaVersion,
		OS:            in.OS,
		Kernel:        in.Kernel,
		CPU:           in.CPU,
		MemoryMB:      in.MemoryMB,
		Dependencies:  in.Dependencies,
	}
	snap.Fingerprint = ComputeEnvFingerprint(snap)

	policy.Hash = ComputeResourcePolicyHash(policy)

	return NodeResult{
		Status: NodeStatusDone,
		Output: RegisterEnvironmentOutput{
			Environment:    snap,
			ResourcePolicy: policy,
		},
	}, nil
}
