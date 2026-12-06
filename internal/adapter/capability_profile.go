package adapter

import (
	"encoding/json"
	"fmt"
)

// 本文件实现 CapabilityProfile：把「能力有无」升级为「能力分级」。
//
// 设计依据：docs/design/evolution-core-flow-design.md §10 DomainAdapter
//
// 为什么需要分级而不是布尔能力——
//
// 现有的 Manifest.Capabilities []string 只回答「有没有这项能力」，无法回答
// 「这项能力做到什么程度」。而核心流程必须按程度决定路径：
//   - Build=SOURCE 要走构建；Build=ARTIFACT 直接取制品；Build=NONE 跳过构建节点
//   - Lifecycle=ONE_SHOT 禁止 waitReady；LONG_RUNNING 必须先 waitReady
//   - Correctness=NONE 必须阻断优化（没有正确性就无法判断候选是否合法）
//
// 如果只有布尔能力，核心流程只能靠类型断言去猜，猜错就会调用不存在的实现，
// 且这种错误在运行时才暴露。分级能力让「能不能走这条路」在声明期就可判定。
//
// 与现有 Capabilities 的关系：并存、不替代。Capabilities 表达「声明支持哪些能力模型」，
// CapabilityProfile 表达「这些能力做到什么程度」。两者由 Contract Test 交叉校验，
// 不在此处强制（那会破坏现有 Adapter 的兼容性）。

// BuildMode 描述候选变更如何成为可执行物。
type BuildMode string

const (
	// BuildModeNone 表示不需要构建：程序或产物已就绪，变更仅涉及运行时数据。
	BuildModeNone BuildMode = "NONE"
	// BuildModeSource 表示需要从源码构建。
	BuildModeSource BuildMode = "SOURCE"
	// BuildModeArtifact 表示直接使用预构建制品，不做构建。
	BuildModeArtifact BuildMode = "ARTIFACT"
)

// LifecycleMode 描述程序的生命周期形态。
//
// 这是「通用性」的关键：不能假定程序都是常驻服务。
// 批处理、CLI、编译器都是一次性执行，没有「启动后保持运行」的概念。
type LifecycleMode string

const (
	// LifecycleModeNone 表示无生命周期概念（仅静态分析等场景）。
	LifecycleModeNone LifecycleMode = "NONE"
	// LifecycleModeLongRunning 表示常驻运行（服务、守护进程）。
	LifecycleModeLongRunning LifecycleMode = "LONG_RUNNING"
	// LifecycleModeOneShot 表示执行一次即结束（批处理、CLI、编译器）。
	LifecycleModeOneShot LifecycleMode = "ONE_SHOT"
)

// ParamsMode 描述参数可发现程度。
type ParamsMode string

const (
	// ParamsModeNone 表示没有可调参数。
	ParamsModeNone ParamsMode = "NONE"
	// ParamsModeDeclared 表示参数由 Adapter 静态声明（ParameterSchema）。
	ParamsModeDeclared ParamsMode = "DECLARED"
	// ParamsModeDiscoverable 表示参数可由 Adapter 主动探测发现。
	ParamsModeDiscoverable ParamsMode = "DISCOVERABLE"
)

// ConfigMode 描述配置变更方式。
type ConfigMode string

const (
	// ConfigModeNone 表示不支持配置变更。
	ConfigModeNone ConfigMode = "NONE"
	// ConfigModeFile 表示通过配置文件变更。
	ConfigModeFile ConfigMode = "FILE"
	// ConfigModeAPI 表示通过运行时 API 变更。
	ConfigModeAPI ConfigMode = "API"
)

// SourceMode 描述源码可访问程度。
type SourceMode string

const (
	// SourceModeNone 表示无源码（只有制品）。
	SourceModeNone SourceMode = "NONE"
	// SourceModeReadable 表示可读不可改（只做分析，不生成 Patch）。
	SourceModeReadable SourceMode = "READABLE"
	// SourceModeWritable 表示可读可改（支持源码级优化）。
	SourceModeWritable SourceMode = "WRITABLE"
)

// WorkloadMode 描述工作负载的形态。
//
// 这是「通用性」的第二个关键：压测请求流只对服务成立。
// 批处理喂数据集文件，编译器喂源码文件集，都不能套用请求流模型。
type WorkloadMode string

const (
	// WorkloadModeNone 表示无工作负载定义（不可执行）。
	WorkloadModeNone WorkloadMode = "NONE"
	// WorkloadModeRequestStream 表示请求流（服务型程序）。
	WorkloadModeRequestStream WorkloadMode = "REQUEST_STREAM"
	// WorkloadModeFileSet 表示文件集（批处理、编译器）。
	WorkloadModeFileSet WorkloadMode = "FILE_SET"
	// WorkloadModeInputArgs 表示命令行入参（CLI）。
	WorkloadModeInputArgs WorkloadMode = "INPUT_ARGS"
)

// CorrectnessMode 描述正确性验证方式。
type CorrectnessMode string

const (
	// CorrectnessModeNone 表示无正确性能力 —— 必须阻断优化。
	CorrectnessModeNone CorrectnessMode = "NONE"
	// CorrectnessModeOutputCompare 表示输出比对（字节/结构化/哈希）。
	CorrectnessModeOutputCompare CorrectnessMode = "OUTPUT_COMPARE"
	// CorrectnessModeBehavioral 表示行为验证（响应语义、状态机、协议符合性）。
	CorrectnessModeBehavioral CorrectnessMode = "BEHAVIORAL"
)

// RollbackMode 描述回滚方式。
type RollbackMode string

const (
	// RollbackModeNone 表示无回滚能力 —— 必须阻断优化。
	RollbackModeNone RollbackMode = "NONE"
	// RollbackModeVersioned 表示按版本回退（镜像 tag、二进制版本）。
	RollbackModeVersioned RollbackMode = "VERSIONED"
	// RollbackModeSnapshot 表示按快照恢复（文件系统、数据库）。
	RollbackModeSnapshot RollbackMode = "SNAPSHOT"
)

// ReconciliationMode 描述对账能力。
//
// 只有存在外部依赖或数据流时才需要，因此 NONE 是正常取值而非缺陷。
type ReconciliationMode string

const (
	// ReconciliationModeNone 表示无需对账（无外部依赖）。
	ReconciliationModeNone ReconciliationMode = "NONE"
	// ReconciliationModeProducerConsumer 表示生产/消费对账（六元）。
	ReconciliationModeProducerConsumer ReconciliationMode = "PRODUCER_CONSUMER"
)

// CapabilityProfile 是 Adapter 的分级能力声明。
//
// 零值语义：全部为 NONE，即「什么都不能做」。
// 这个方向是刻意的 —— 忘记填写的 Adapter 会被阻断，而不是被当成满能力去调用
// 它没实现的方法。安全失败优于静默越权。
type CapabilityProfile struct {
	Build          BuildMode          `json:"build"`
	Lifecycle      LifecycleMode      `json:"lifecycle"`
	Params         ParamsMode         `json:"params"`
	Config         ConfigMode         `json:"config"`
	Source         SourceMode         `json:"source"`
	Workload       WorkloadMode       `json:"workload"`
	Correctness    CorrectnessMode    `json:"correctness"`
	Rollback       RollbackMode       `json:"rollback"`
	Reconciliation ReconciliationMode `json:"reconciliation"`
	// Warmup 声明预热失败的处置策略（P0-1，phase-4-consensus §1.2）。
	//
	// 零值（未声明）⇒ 按 Lifecycle 推导（见 EffectiveWarmupPolicy），
	// 不写进 JSON（omitempty）⇒ 既有 Adapter 的 contract_hash 不变。
	Warmup WarmupMode `json:"warmup,omitempty"`
}

// BlockerCode 是可阻断优化的能力缺失码。
//
// 命名对齐需求文档第 7 节与第 10 节的状态码约定。
type BlockerCode string

const (
	// BlockerMissingCorrectness 表示缺少正确性能力。
	BlockerMissingCorrectness BlockerCode = "BLOCKED_MISSING_CORRECTNESS"
	// BlockerMissingRollback 表示缺少回滚能力。
	BlockerMissingRollback BlockerCode = "BLOCKED_MISSING_ROLLBACK"
)

// Blocker 是一条能力缺失记录。
type Blocker struct {
	Code  BlockerCode `json:"code"`
	Field string      `json:"field"`
	// Reason 是可直接展示给用户的中文说明。
	Reason string `json:"reason"`
}

// Blockers 返回所有导致「不可进入优化」的能力缺失。
//
// 只有正确性和回滚是硬性阻断：
//   - 没有正确性，无法判断候选是否合法，任何"优化"结论都不可信
//   - 没有回滚，候选应用后无法恢复，违反安全优先原则
//
// 其余能力缺失只影响路径（跳过该节点），不阻断整个优化。
func (p CapabilityProfile) Blockers() []Blocker {
	var out []Blocker

	// 注意：用 Effective 归一化后的值比较。
	// Go 的零值是空字符串 ""，不是 "NONE"；若直接和 "NONE" 比较，
	// 忘记赋值的 Profile 既不会被判阻断、也不会走正常路径，属于静默漏判。
	if p.EffectiveCorrectness() == CorrectnessModeNone {
		out = append(out, Blocker{
			Code:   BlockerMissingCorrectness,
			Field:  "Correctness",
			Reason: "缺少正确性验证能力：无法判断候选是否改变程序行为，优化结论不可信",
		})
	}
	if p.EffectiveRollback() == RollbackModeNone {
		out = append(out, Blocker{
			Code:   BlockerMissingRollback,
			Field:  "Rollback",
			Reason: "缺少回滚能力：候选应用后无法恢复，违反安全优先原则",
		})
	}

	return out
}

// 归一化访问器。
//
// 存在的原因：Go 的零值是空字符串 ""，而业务语义上「未声明」必须等价于 NONE。
// 表格驱动测试也要求零值 Profile 的每个字段读出来就是 "NONE"。
// 与其在每个调用点写 if x == "" { x = "NONE" }（必然有人漏写），
// 不如把归一化收敛到这一层，调用方只用 Effective* 读。

// EffectiveBuild 返回归一化后的 Build（零值视为 NONE）。
func (p CapabilityProfile) EffectiveBuild() BuildMode {
	if p.Build == "" {
		return BuildModeNone
	}
	return p.Build
}

// EffectiveLifecycle 返回归一化后的 Lifecycle（零值视为 NONE）。
func (p CapabilityProfile) EffectiveLifecycle() LifecycleMode {
	if p.Lifecycle == "" {
		return LifecycleModeNone
	}
	return p.Lifecycle
}

// EffectiveParams 返回归一化后的 Params（零值视为 NONE）。
func (p CapabilityProfile) EffectiveParams() ParamsMode {
	if p.Params == "" {
		return ParamsModeNone
	}
	return p.Params
}

// EffectiveConfig 返回归一化后的 Config（零值视为 NONE）。
func (p CapabilityProfile) EffectiveConfig() ConfigMode {
	if p.Config == "" {
		return ConfigModeNone
	}
	return p.Config
}

// EffectiveSource 返回归一化后的 Source（零值视为 NONE）。
func (p CapabilityProfile) EffectiveSource() SourceMode {
	if p.Source == "" {
		return SourceModeNone
	}
	return p.Source
}

// EffectiveWorkload 返回归一化后的 Workload（零值视为 NONE）。
func (p CapabilityProfile) EffectiveWorkload() WorkloadMode {
	if p.Workload == "" {
		return WorkloadModeNone
	}
	return p.Workload
}

// EffectiveCorrectness 返回归一化后的 Correctness（零值视为 NONE）。
func (p CapabilityProfile) EffectiveCorrectness() CorrectnessMode {
	if p.Correctness == "" {
		return CorrectnessModeNone
	}
	return p.Correctness
}

// EffectiveRollback 返回归一化后的 Rollback（零值视为 NONE）。
func (p CapabilityProfile) EffectiveRollback() RollbackMode {
	if p.Rollback == "" {
		return RollbackModeNone
	}
	return p.Rollback
}

// EffectiveReconciliation 返回归一化后的 Reconciliation（零值视为 NONE）。
func (p CapabilityProfile) EffectiveReconciliation() ReconciliationMode {
	if p.Reconciliation == "" {
		return ReconciliationModeNone
	}
	return p.Reconciliation
}

// Validate 校验能力组合的合法性。
//
// 校验两类问题：
//  1. 枚举值是否合法（拼写错误必须显式报错，不能静默当成 NONE）
//  2. 组合是否自洽（声明了执行能力却定义不出执行什么，属于自相矛盾）
//
// 注意：空字符串 "" 视为「未声明」，等价于 NONE，视为合法。
// 只有非空且不在枚举内的值才报错 —— 这样忘记赋值的 Profile 会走阻断路径
// （见 Blockers），而不是在 Validate 处炸掉，语义上更合理：
// 「没声明正确性」应该是「阻断优化」，而不是「配置错误」。
func (p CapabilityProfile) Validate() error {
	if err := validateBuildMode(p.EffectiveBuild()); err != nil {
		return err
	}
	if err := validateLifecycleMode(p.EffectiveLifecycle()); err != nil {
		return err
	}
	if err := validateParamsMode(p.EffectiveParams()); err != nil {
		return err
	}
	if err := validateConfigMode(p.EffectiveConfig()); err != nil {
		return err
	}
	if err := validateSourceMode(p.EffectiveSource()); err != nil {
		return err
	}
	if err := validateWorkloadMode(p.EffectiveWorkload()); err != nil {
		return err
	}
	if err := validateCorrectnessMode(p.EffectiveCorrectness()); err != nil {
		return err
	}
	if err := validateRollbackMode(p.EffectiveRollback()); err != nil {
		return err
	}
	if err := validateReconciliationMode(p.EffectiveReconciliation()); err != nil {
		return err
	}
	// Warmup 校验的是**声明值**，不是 EffectiveWarmupPolicy 的推导结果：
	// 推导结果恒为合法枚举，校验它等于什么都没校验（拼写错误会被漏掉）。
	if !IsValidWarmupMode(p.Warmup) {
		return fmt.Errorf("Warmup 取值非法：%q（允许空/NONE/WARN_AND_CONTINUE/BLOCK_ON_NOT_READY）", p.Warmup)
	}
	// 组合自洽性：声明了可执行的生命周期，就必须能定义出工作负载。
	// 否则是「能执行但不知道执行什么」，属于自相矛盾的能力声明。
	lifecycle := p.EffectiveLifecycle()
	if lifecycle != LifecycleModeNone && p.EffectiveWorkload() == WorkloadModeNone {
		return fmt.Errorf(
			"能力组合不自洽：Lifecycle=%s 表示程序可执行，但 Workload=NONE 无法定义执行什么",
			lifecycle,
		)
	}

	return nil
}

// RequiresWaitReady 表示执行前是否必须先等待就绪。
//
// 常驻程序启动后需要等待服务可用；一次性程序每次执行自带启停，没有「等待就绪」阶段。
// 这个区分让核心流程不必认识任何具体程序 —— 只问 Adapter 要什么，不问它是什么。
func (p CapabilityProfile) RequiresWaitReady() bool {
	return p.EffectiveLifecycle() == LifecycleModeLongRunning
}

// Step 是核心流程中可能被跳过的节点标识。
type Step string

const (
	// StepBuild 是构建/制品准备节点。
	StepBuild Step = "build"
	// StepWorkload 是执行工作负载节点。
	StepWorkload Step = "workload"
	// StepCorrectness 是正确性验证节点。
	StepCorrectness Step = "correctness"
	// StepReconciliation 是依赖/数据流对账节点。
	StepReconciliation Step = "reconciliation"
)

// SkipStep 判断某个核心流程节点是否应被跳过。
//
// 依据：设计文档 §10.3 —— 能力为 NONE 时跳过该节点，并在流程实例中记录 SKIPPED。
// 这里只做判定，不做记录（记录是流程实例的职责）。
func (p CapabilityProfile) SkipStep(s Step) bool {
	switch s {
	case StepBuild:
		// 只有 SOURCE 才真正需要「构建」这个动作。
		//
		// NONE  → 无构建产物，跳过
		// ARTIFACT → 直接取预构建制品，不执行构建，同样跳过
		// SOURCE → 必须构建，不跳过
		//
		// 为什么 ARTIFACT 也算跳过：核心流程的「构建/制品准备」节点
		// 语义是「执行构建动作」。ARTIFACT 模式取制品是「获取」不是「构建」，
		// 而获取动作在准备阶段已经完成。若这里不跳过，编排会去调用
		// 一个 ARTIFACT Adapter 并未实现的 Build 方法 —— 见 capability_matrix.go
		// 的矩阵：ARTIFACT 不要求实现 build 相关接口。
		return p.EffectiveBuild() != BuildModeSource
	case StepWorkload:
		return p.EffectiveWorkload() == WorkloadModeNone
	case StepCorrectness:
		return p.EffectiveCorrectness() == CorrectnessModeNone
	case StepReconciliation:
		return p.EffectiveReconciliation() == ReconciliationModeNone
	}
	return false
}

// MarshalJSONStable 序列化为稳定 JSON（字段顺序固定）。
//
// 为什么单独提供：能力声明要被哈希进 contract_hash。用 map 序列化时字段顺序
// 不稳定，同一份能力会算出不同哈希，导致「契约 Hash 不一致」的假报警。
func (p CapabilityProfile) MarshalJSONStable() ([]byte, error) {
	return json.Marshal(p)
}

// UnmarshalJSONStable 从 JSON 还原。
//
// 还原后必须重新校验：外部传入的 JSON 可能含非法枚举。
func (p *CapabilityProfile) UnmarshalJSONStable(data []byte) error {
	var tmp CapabilityProfile
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	if err := tmp.Validate(); err != nil {
		return err
	}
	*p = tmp
	return nil
}

func validateBuildMode(m BuildMode) error {
	switch m {
	case BuildModeNone, BuildModeSource, BuildModeArtifact:
		return nil
	}
	return fmt.Errorf("Build 取值非法：%q（允许 NONE/SOURCE/ARTIFACT）", m)
}

func validateLifecycleMode(m LifecycleMode) error {
	switch m {
	case LifecycleModeNone, LifecycleModeLongRunning, LifecycleModeOneShot:
		return nil
	}
	return fmt.Errorf("Lifecycle 取值非法：%q（允许 NONE/LONG_RUNNING/ONE_SHOT）", m)
}

func validateParamsMode(m ParamsMode) error {
	switch m {
	case ParamsModeNone, ParamsModeDeclared, ParamsModeDiscoverable:
		return nil
	}
	return fmt.Errorf("Params 取值非法：%q（允许 NONE/DECLARED/DISCOVERABLE）", m)
}

func validateConfigMode(m ConfigMode) error {
	switch m {
	case ConfigModeNone, ConfigModeFile, ConfigModeAPI:
		return nil
	}
	return fmt.Errorf("Config 取值非法：%q（允许 NONE/FILE/API）", m)
}

func validateSourceMode(m SourceMode) error {
	switch m {
	case SourceModeNone, SourceModeReadable, SourceModeWritable:
		return nil
	}
	return fmt.Errorf("Source 取值非法：%q（允许 NONE/READABLE/WRITABLE）", m)
}

func validateWorkloadMode(m WorkloadMode) error {
	switch m {
	case WorkloadModeNone, WorkloadModeRequestStream, WorkloadModeFileSet, WorkloadModeInputArgs:
		return nil
	}
	return fmt.Errorf("Workload 取值非法：%q（允许 NONE/REQUEST_STREAM/FILE_SET/INPUT_ARGS）", m)
}

func validateCorrectnessMode(m CorrectnessMode) error {
	switch m {
	case CorrectnessModeNone, CorrectnessModeOutputCompare, CorrectnessModeBehavioral:
		return nil
	}
	return fmt.Errorf("Correctness 取值非法：%q（允许 NONE/OUTPUT_COMPARE/BEHAVIORAL）", m)
}

func validateRollbackMode(m RollbackMode) error {
	switch m {
	case RollbackModeNone, RollbackModeVersioned, RollbackModeSnapshot:
		return nil
	}
	return fmt.Errorf("Rollback 取值非法：%q（允许 NONE/VERSIONED/SNAPSHOT）", m)
}

func validateReconciliationMode(m ReconciliationMode) error {
	switch m {
	case ReconciliationModeNone, ReconciliationModeProducerConsumer:
		return nil
	}
	return fmt.Errorf("Reconciliation 取值非法：%q（允许 NONE/PRODUCER_CONSUMER）", m)
}
