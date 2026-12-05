package controlplane

import (
	"time"
)

// 本文件是 ①-A 的「接入公共契约」：节点输入、输出、共享上下文。
//
// 为什么需要单独立这一层 ——
//
// PR #43 的执行器签名是：
//
//	type NodeExecutor func(input interface{}) (NodeStatus, error)
//
// 它只能回答「这个节点成没成」，回答不了「这个节点产出了什么」。
// 于是节点 2 算出的 env_fingerprint、节点 3 绑定的 WorkerID、
// 节点 5 建出的工作区路径都无处安放：
//   - 塞闭包变量 → 进程重启即丢，崩溃恢复后重建会重复绑定、重复建目录
//   - 塞全局 map → 并发多 AccessRun 互相覆盖
//   - 塞进 input interface{} → 下游要靠类型断言猜，改一处炸一片
//
// 而节点 21/22/23（Hash 校验、冻结契约、采集基线）的**全部工作**
// 就是证明「当时用的环境、依赖、绑定关系是什么」，
// 拿不到前序产物就无法完成冻结。
//
// 所以先把「产物载体」和「不可变结果」定下来，再填节点。

// NodeStatusNeedsUserInput 表示节点需要用户补充输入才能继续。
//
// 与 FAILED / BLOCKED 的区别：
//   - FAILED：「这次没成」，修好可以重试
//   - BLOCKED：「条件不满足」，重试无用，需改环境或改程序
//   - NEEDS_USER_INPUT：**不是错误**，是流程在等人
//
// 设计文档 §2 节点 4 明确要求「依赖信息不足 → NEEDS_USER_INPUT」。
// 若用 FAILED 冒充，前端只能显示「执行失败」，
// 用户不知道该去填哪张表、补哪个字段。
const NodeStatusNeedsUserInput NodeStatus = "NEEDS_USER_INPUT"

// CodeNeedsUserInput 是 NEEDS_USER_INPUT 的稳定机器码。
//
// 有它前端才能分流：看到这个码就弹补全表单，而不是弹「重试」按钮。
const CodeNeedsUserInput = "NEEDS_USER_INPUT"

// ============================================================
// 节点产物
// ============================================================

// EnvironmentSnapshot 是环境快照（节点 2 产出）。
//
// 字段严格对应设计文档 §5.1 的 env_fingerprint 维度：
// OS / 内核 / CPU / 内存 / 依赖版本。
//
// 刻意不含 hostname、IP、采集时间、Worker ID：
// 这些在同一台机器重跑会变，若纳入指纹，
// 「同一环境」会被判成不同环境，缓存永远命中不了。
type EnvironmentSnapshot struct {
	// SchemaVersion 参与指纹计算。
	//
	// 没有它，将来给快照加一个字段时，
	// 新旧两种口径可能算出相同指纹，静默复用错误的缓存结果。
	SchemaVersion string `json:"schema_version"`
	OS            string `json:"os"`
	Kernel        string `json:"kernel"`
	CPU           CPUDescription `json:"cpu"`
	// MemoryMB 统一用 MB。不存 "16Gi" 这类带单位的字符串，
	// 否则 "16Gi" 与 "16384MB" 会被当成两个不同环境。
	MemoryMB     int64               `json:"memory_mb"`
	Dependencies []DependencyVersion `json:"dependencies"`
	// Fingerprint 是规范化后的 SHA-256（见 environment_fingerprint.go）。
	Fingerprint string `json:"fingerprint"`
}

// CPUDescription 是参与指纹计算的 CPU 信息。
type CPUDescription struct {
	Model   string `json:"model"`
	Arch    string `json:"arch"`
	Logical int    `json:"logical"`
}

// DependencyVersion 是一条依赖版本记录。
//
// 用切片而非 map：map 的遍历顺序随机，
// 直接序列化会让同一环境每次算出不同指纹。
// 切片在计算前按 Name 排序（见 canonicalize）。
type DependencyVersion struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ResourcePolicy 是资源策略（节点 2 产出）。
//
// 注意：这里**只登记，不预占**。
//
// 预占属于 budget_ledger（实验级预算）和 worker.Lease（执行租约）。
// 在节点 2 预占有两个问题：
//  1. 此时还没有候选、没有实验身份，不知道要占哪一份
//  2. 后续节点失败（如节点 4 等人补依赖）时，预占会长期悬空
type ResourcePolicy struct {
	CPU            int    `json:"cpu"`
	MemoryMB       int64  `json:"memory_mb"`
	DiskMB         int64  `json:"disk_mb"`
	NetworkMode    string `json:"network_mode"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	MaxConcurrency int    `json:"max_concurrency"`
	MaxExperiments int    `json:"max_experiments"`
	MaxRetries     int    `json:"max_retries"`
	// Hash 是策略的稳定摘要，供审计比对「这次用的策略和上次是否一致」。
	Hash string `json:"hash"`
}

// BindingRecord 是接入期的控制面绑定关系（节点 3 产出）。
//
// 与 worker.Lease 的分工（关键，避免双重扣减）：
//   - worker.Lease：执行 Job 的**资源租约**，负责 CPU/内存占用与过期
//   - BindingRecord：**控制面**绑定，说明「本次接入用哪个 Worker/Sandbox」
//
// BindingRecord 只持有 LeaseID 引用，不重复表达资源占用。
// 若两者都记资源量，取消时必然出现「释放了两遍」或「一遍都没释放」。
type BindingRecord struct {
	WorkerID  string `json:"worker_id"`
	AgentID   string `json:"agent_id"`
	SandboxID string `json:"sandbox_id"`
	// LeaseID 引用 worker 包的真实租约；本结构不重复记录资源量。
	LeaseID  string    `json:"lease_id"`
	LeaseKind string   `json:"lease_kind"`
	ExpiresAt time.Time `json:"expires_at"`
	// Generation 在换绑时递增。
	//
	// 必须记录：换绑后审计要能回答「这个任务用过几个 Worker、
	// 每个用了多久、为什么换」，只留最后一个是查不出来的。
	Generation int      `json:"generation"`
	Capabilities []string `json:"capabilities"`
	// PrevWorkerID 记录被换掉的 Worker，用于追查「换绑是否掩盖了故障」。
	PrevWorkerID string `json:"prev_worker_id,omitempty"`
}

// DependencyManifest 是外部依赖清单（节点 4 产出）。
type DependencyManifest struct {
	Dependencies []DependencySpec `json:"dependencies"`
	// AllowNone 显式声明「本程序确实没有外部依赖」。
	//
	// 与「没填」区分：设计文档 §2 节点 9/19 允许无依赖，
	// 但必须是有意声明，而不是漏填被当成无依赖。
	AllowNone bool `json:"allow_none"`
	// Degraded 表示有可选依赖不可达，流程可继续但需审计。
	Degraded bool   `json:"degraded"`
	Hash     string `json:"hash"`
}

// DependencySpec 是单条外部依赖。
type DependencySpec struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Endpoint 不含凭证。凭证只能通过 CredentialRef 引用。
	Endpoint string `json:"endpoint,omitempty"`
	Port     int    `json:"port,omitempty"`
	Version  string `json:"version,omitempty"`
	// CredentialRef 只存引用（如 secret://name），**绝不存明文**。
	//
	// 明文一旦落库，会同时出现在数据库、审计日志、前端接口三处，
	// 后续任何一处泄露都不可挽回。
	CredentialRef string `json:"credential_ref,omitempty"`
	Required      bool   `json:"required"`
	CheckMode     string `json:"check_mode,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
}

// WorkspaceRecord 是隔离工作区（节点 5 产出）。
type WorkspaceRecord struct {
	WorkspaceID string `json:"workspace_id"`
	RootPath    string `json:"root_path"`
	ProgramID   string `json:"program_id"`
	AccessRunID string `json:"access_run_id"`
	// State 取值 CREATED / CLEANING / CLEANED / CLEANUP_FAILED。
	//
	// 必须显式：节点 20 要「验证回滚、恢复和清理」，
	// 如果工作区只有路径没有状态，节点 20 无法判断
	// 这次清理是「已干净」还是「从没清过」。
	State string `json:"state"`
	// CleanupToken 供节点 20 执行最终回收，避免重算清理范围。
	CleanupToken string    `json:"cleanup_token"`
	CreatedAt    time.Time `json:"created_at"`
}

// ============================================================
// 接入上下文
// ============================================================

// AccessContext 是一次 ①-A 执行共享的全部状态。
//
// 它就是节点之间的「唯一传参通道」：
// 每个节点读自己需要的前序产物，写自己的产物，
// 不通过闭包、全局变量或 input interface{} 传递。
type AccessContext struct {
	RunID     string `json:"run_id"`
	ProgramID string `json:"program_id"`
	// Attempt 是本次接入的运行序号（重跑整个 ①-A 时递增）。
	Attempt int `json:"attempt"`

	Environment    EnvironmentSnapshot `json:"environment"`
	ResourcePolicy ResourcePolicy      `json:"resource_policy"`
	Binding        BindingRecord       `json:"binding"`
	Dependencies   DependencyManifest  `json:"dependencies"`
	Workspace      WorkspaceRecord     `json:"workspace"`

	// Discovery 是节点 6-11 汇聚的发现结果。
	//
	// 与 CapabilityProfile（Adapter 声明）分开存放，不可互相覆盖：
	// 声明是「我说我能做什么」，发现是「这次实际查到了什么」。
	// 合并成一个字段就再也无法回答「声明与实际是否一致」。
	Discovery *DiscoveryResult `json:"discovery,omitempty"`

	// Validation 是节点 12-20 的验证结果。
	//
	// 与 Discovery 分开：发现是「查到了什么能力」，
	// 验证是「这些能力真的能跑通吗」。
	// 合并会让节点 21 的 Hash 校验分不清「声明」「发现」「验证」三层信息。
	Validation *ValidationState `json:"validation,omitempty"`

	// Dataset 是本次接入使用的数据集版本。
	//
	// 设计文档 §5.2：缓存命中需 candidate_hash + contract_hash +
	// (env_fingerprint + dataset_version) 全一致。
	// 没有它就无法回答「这次用的是哪份数据」。
	Dataset DatasetVersion `json:"dataset"`

	// ContractHashes 是节点 21 产出的四类 hash。
	ContractHashes ContractHashes `json:"contract_hashes,omitempty"`

	// ContractApproval 是节点 22 的人工审批记录。
	ContractApproval *ContractApproval `json:"contract_approval,omitempty"`
	// FrozenContract 是冻结后的不可变契约快照。
	//
	// 非 nil 即表示契约已冻结，此后上下文不可修改。
	FrozenContract *FrozenContract `json:"frozen_contract,omitempty"`

	// Baseline 是节点 23 采集并确认的基线快照。
	Baseline *BaselineSnapshot `json:"baseline,omitempty"`

	// EvolutionEntry 是节点 24 产出的、交给 ①-B 的交接物。
	//
	// ①-B 只消费它，不直接读可变的 Discovery/Validation：
	// 否则未来某处改了上下文，已进入进化的任务会读到不同前提。
	EvolutionEntry *EvolutionEntry `json:"evolution_entry,omitempty"`
}

// AccessNodeInput 是传给执行器的入参。
type AccessNodeInput struct {
	RunID   string        `json:"run_id"`
	Context *AccessContext `json:"context"`
	// Payload 是本次调用的即时输入（如用户在表单里填的字段）。
	Payload interface{} `json:"-"`
}

// NodeResult 是执行器的返回。
//
// 相比 PR #43 的 (NodeStatus, error)，多了三样东西：
//   - Output：产物，写回 AccessContext 对应字段
//   - Code：稳定机器码，供前端分流（不是给人看的）
//   - Reason：给人看的原因，中文、可直接展示
//
// 分工必须清楚：Code 变了是接口契约变更，Reason 可以随意改文案。
// 若把中文文案当判断依据，改一句话就断下游。
type NodeResult struct {
	Status NodeStatus `json:"status"`
	Output interface{} `json:"output,omitempty"`
	Code   string      `json:"code,omitempty"`
	Reason string      `json:"reason,omitempty"`
}

// NodeSnapshot 是 accessRun 的可持久化快照。
type NodeSnapshot struct {
	RunID     string                   `json:"run_id"`
	ProgramID string                   `json:"program_id"`
	Attempt   int                      `json:"attempt"`
	States    map[AccessNodeID]NodeStatus `json:"states"`
	Context   AccessContext            `json:"context"`
	Results   map[AccessNodeID]NodeResult `json:"results"`
}
