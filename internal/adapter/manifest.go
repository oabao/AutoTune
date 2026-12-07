// Package adapter 定义 RSI 通用程序接入体系的 Adapter 模型。
//
// 依据 D03《Language Adapter SDK 与通用程序接入体系设计 V1.5》：
//   - Adapter 分为 Generic / Language / Domain 三层。
//   - 能力分级 L0~L4（Observe / Parameter Tuning / Benchmark / Source Optimization / Advanced）。
//   - 每个 Adapter 必须通过 Capability Manifest 声明自身能力，并通过 Contract Test 证明能力可用。
package adapter

import "strings"

// AdapterType 描述 Adapter 所属层次（D03 §1.3）。
type AdapterType string

const (
	// AdapterTypeGeneric 是 Generic Adapter：所有程序必须实现的基础能力。
	AdapterTypeGeneric AdapterType = "generic"
	// AdapterTypeLanguage 是 Language Adapter：语言特有能力（Go/C++/Java/Python/Rust）。
	AdapterTypeLanguage AdapterType = "language"
	// AdapterTypeDomain 是 Domain Adapter：复杂程序/产品的领域能力（数据库、消息中间件等）。
	AdapterTypeDomain AdapterType = "domain"
)

// CapabilityLevel 是 Adapter 能力分级（D03 §2.1）。
type CapabilityLevel string

const (
	// CapabilityObserve L0：运行状态和指标采集。
	CapabilityObserve CapabilityLevel = "L0"
	// CapabilityParameterTuning L1：参数发现和运行参数调优。
	CapabilityParameterTuning CapabilityLevel = "L1"
	// CapabilityBenchmark L2：自动 Benchmark 和正确性验证。
	CapabilityBenchmark CapabilityLevel = "L2"
	// CapabilitySourceOptimization L3：源码分析、Patch、构建、测试。
	CapabilitySourceOptimization CapabilityLevel = "L3"
	// CapabilityAdvancedOptimization L4：多进程、分布式系统、跨组件联合调优。
	CapabilityAdvancedOptimization CapabilityLevel = "L4"
)

// 预定义能力名称（D03 §2.2 Capability Manifest）。
const (
	CapProgramDiscovery        = "program_discovery"
	CapParameterDiscovery      = "parameter_discovery"
	CapRuntimeTuning           = "runtime_tuning"
	CapProfiling               = "profiling"
	CapBenchmark               = "benchmark"
	CapCorrectnessValidation   = "correctness_validation"
	CapSourceAnalysis          = "source_analysis"
	CapSourcePatch             = "source_patch"
	CapBuild                   = "build"
	CapDependencyTuning        = "dependency_tuning"
	CapDistributedOptimization = "distributed_optimization"
)

// 领域能力名称（D03 §3.5 Component Adapter 领域扩展）。
//
// 这些是领域扩展能力，不应成为 RSI Core 的依赖：RSI Core 通过类型断言可选发现，
// 仅用于前端展示领域能力与领域指标采集。
const (
	// CapDomainCompactionMetrics 采集 Compaction 领域指标（列存/LSM 引擎的通用概念）。
	CapDomainCompactionMetrics = "domain_compaction_metrics"
	// CapDomainQueryProfile 采集查询 Profile / 延迟分布。
	CapDomainQueryProfile = "domain_query_profile"
	// CapDomainConfigRollback 领域配置安全变更与回滚（适用任何「先读原值再下发」的目标）。
	CapDomainConfigRollback = "domain_config_rollback"
	// CapDomainDataValidation 领域数据正确性验证。
	CapDomainDataValidation = "domain_data_validation"
	// CapDomainMessageIntegrity 消息完整性验证。
	CapDomainMessageIntegrity = "domain_message_integrity"
	// CapDomainRecoveryValidation 故障恢复验证。
	CapDomainRecoveryValidation = "domain_recovery_validation"
	// CapDomainBrokerMetrics 采集发布/消费/积压指标。
	CapDomainBrokerMetrics = "domain_broker_metrics"
)

// CanonicalLanguage 归一化语言标识（D03 §2.2 语言键约定）：
// "Go"/"golang"→"go"，"C++"/"cpp"→"cpp"，"Python"→"python"，"Java"→"java"；其余 lower+trim。
func CanonicalLanguage(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "go", "golang":
		return "go"
	case "c++", "cpp":
		return "cpp"
	case "python", "py":
		return "python"
	case "java":
		return "java"
	// C# 的显示名（"C#"）与常见别名必须归一到 Adapter Manifest 声明的语言键 "csharp"。
	// 坑：ResolveLanguage 用 `manifest.Language == CanonicalLanguage(程序语言)` 精确匹配，
	// 只把 "C#" 转小写会得到 "c#"，与 csharpadapter 的 Language="csharp" 不相等，
	// 结果就是「程序 xxx 无可用 Adapter（未注册适配器）」——注册了适配器却解析不到。
	case "c#", "csharp", "cs", ".net", "dotnet":
		return "csharp"
	default:
		return strings.ToLower(strings.TrimSpace(lang))
	}
}

// DomainOperation 是领域能力操作元数据（D03 §3.5，P0-5）。
// 由 Domain Adapter 在 Manifest 中声明，供前端动态展示领域能力与可用性。
type DomainOperation struct {
	// Name 是操作名（前端 POST /programs/:id/component/:op）。
	Name string `json:"name"`
	// Capability 是关联的 CapDomain* 能力常量。
	Capability string `json:"capability"`
	// Label 是中文标签。
	Label string `json:"label"`
	// Description 是描述。
	Description string `json:"description"`
}

// Manifest 是 Adapter 的能力声明（D03 §2.2 与 plan.md P2-01）。
//
// 注意：Manifest 是能力声明，不是能力证明——Adapter 注册时仍需通过 Contract Test。
type Manifest struct {
	// AdapterID 是 Adapter 的唯一标识，例如 "go-adapter"。
	AdapterID string `json:"adapter_id"`
	// Name 是可读名称。
	Name string `json:"name,omitempty"`
	// Version 是 Adapter 自身版本（语义化版本）。
	Version string `json:"version"`
	// SDKVersion 是所遵循的 Adapter SDK 版本。
	SDKVersion string `json:"sdk_version"`
	// Type 是 Adapter 层次：generic / language / domain。
	Type AdapterType `json:"type"`
	// Language 是目标程序语言（Language/Domain Adapter 使用）。
	Language string `json:"language,omitempty"`
	// CapabilityLevel 是能力分级 L0~L4。
	CapabilityLevel CapabilityLevel `json:"capability_level"`

	// Capabilities 是声明支持的能力列表（见 Cap* 常量）。
	Capabilities []string `json:"capabilities"`
	// SupportedProgramTypes 是支持的程序类型（如 service / cli / library / distributed）。
	SupportedProgramTypes []string `json:"supported_program_types,omitempty"`
	// SupportedLanguages 是支持的语言列表。
	SupportedLanguages []string `json:"supported_languages"`
	// SupportedOperations 是支持的操作列表。
	SupportedOperations []string `json:"supported_operations,omitempty"`
	// Interfaces 是实现的 SDK 接口集合（如 describe / discover / benchmark）。
	Interfaces []string `json:"interfaces,omitempty"`
	// DomainOperations 是领域能力操作清单（Domain Adapter 声明，P0-5）。
	DomainOperations []DomainOperation `json:"domain_operations,omitempty"`
	// LoadDimensions 是 Adapter 声明的可变负载维度（领域无关的参数化容器）。
	//
	// 平台只负责「组合维度取值 + 编排执行 + 聚合结果」，取值语义完全由 Adapter 翻译；
	// 因此 RSI Core 不需要认识任何具体程序的参数名。
	LoadDimensions []LoadDimension `json:"load_dimensions,omitempty"`

	// Dependencies 声明本 Adapter 在**执行期**自身连接的外部依赖 ID
	// （P1-3 依赖对账的「期望侧」）。
	//
	// ★ 与 DependencyObserver 产出的 LiveDependencyFact.ID 是**同一个命名空间**，
	// 必须逐字一致 —— 两侧比对的就是这个字符串。声明侧与观测侧对不上时，
	// 后果是两个假结论：声明了没人报 ⇒ 永久「缺失」；报了没人声明 ⇒ 永久
	// 「未声明的依赖」⇒ DRIFTED。两处都由测试守着。
	//
	// ★ 易与 sourceutil.ProgramModel.Dependencies **同名不同物**：
	//
	//	本字段      = Adapter **执行期**自己连的外部依赖（集群/服务/端点）
	//	ProgramModel.Dependencies = 源码级的**包/模块**依赖（import 关系）
	//
	//	两者语义、来源、比对对象全不同，且分属不同层。同名是最容易再次误读的
	//	地方（N32 §4.2 第 4 条登记的同一类事故），所以看到 "dependencies" 先确认
	//	是哪一个：源码级依赖由 sourceutil 解析，本字段由 Adapter 手写声明。
	//
	// ★ 由 adapter.SnapshotDependencies 映射成 DependencySnapshot.Expected，
	// 再进 GateDependencies 判定（P1-3 T03 起，两条执行体 engine / agent 都已接线）。
	//
	// （T02 及之前本字段没有任何消费者 —— 若回看到那段历史：那时改声明
	// 不会有任何行为变化。这一步是有意分三段走的：先立载体、再接线、
	// 最后把标记改成完成态，避免留下一条在某段时间里是谎话的注释。）
	//
	// nil / 空 = 「**未声明**」，不等于「没有依赖」：
	//
	//	未声明时门禁只做 LIVE_* 判定（见 dependency_reconcile.go 的 ② ③ 格），
	//	不得推断出「一致」，也不得凭空补默认清单。
	//
	// 为什么声明即必需（没有 Required 字段）：五态里没有「可选依赖」这一格。
	// 不 required 的东西不要声明 —— 这样判定表不用扩展，也不会出现
	// 「声明了但缺了却不算问题」的自相矛盾。
	//
	// 为什么不参与任何哈希：Manifest 不进 ComputeContractHash（v1/v2）与
	// freeze_hash，新增字段对缓存/回放零波及（见 p13 决策文档 §3.3）。
	// ★ 元素是**裸 ID**，禁止编码任何附加信息（`"svc-fe@3.1"`、
	// `"svc-fe?required"`、`"svc-fe:http"` 一律不许）：ID 是两侧的**比对键**，
	// 必须与观测侧字面值完全相等。一旦把版本/必要性/观测方式混进字符串，
	// 声明侧与观测侧永远对不上，症状是**每一个实验都判 DRIFTED** ——
	// 而且看起来像环境问题，不像拼写问题。
	// 需要这些信息就加字段（并同步判定的每一格），不要往 ID 里塞。
	//
	// 为什么是 []string 而不是 []DependencyDeclaration（p13 决策文档 §3.1 已改）：
	// 结构上写不出来的东西不需要靠注释禁止。带 `Version` 的结构体只能写
	// 「★ 生产 Adapter 不得填」，而能力级 Adapter 根本无从知道用户集群版本 ——
	// 那个字段永远不会有生产来源，留着只会被误填成假报警源。
	// 代价：ExpectedVersions 在生产恒为空，VersionDrift 只能由测试构造覆盖。
	Dependencies []string `json:"dependencies,omitempty"`

	// PermissionManifest 是外部插件权限清单（P2 权限强制，§13.4）。
	// 内置插件恒为 nil；非 nil 即「外部」判别位，走远程加载路径。
	PermissionManifest *PermissionManifest `json:"permission_manifest,omitempty"`

	// ParameterSchemas 是参数 Schema（P2-01 的 Parameter Schema）。
	ParameterSchemas []ParameterSchema `json:"parameter_schemas,omitempty"`
	// MetricSchemas 是指标 Schema（P2-01 的 Metric Schema）。
	MetricSchemas []MetricSchema `json:"metric_schemas,omitempty"`
	// RuntimeRequirements 是运行环境要求（P2-01 的 Runtime Requirements）。
	RuntimeRequirements RuntimeRequirements `json:"runtime_requirements,omitempty"`

	// CapabilityProfile 是分级能力声明（见 capability_profile.go）。
	//
	// 与 Capabilities []string 的关系：并存、不替代。
	//   - Capabilities 回答「声明支持哪些能力模型」（粗粒度、布尔）
	//   - CapabilityProfile 回答「这些能力做到什么程度」（细粒度、分级）
	//
	// 为什么需要分级：核心流程必须按程度决定路径。例如 Build 是 SOURCE 还是
	// ARTIFACT 决定「走构建」还是「直接取制品」；Lifecycle 是 LONG_RUNNING 还是
	// ONE_SHOT 决定「要不要等 Ready」。只有布尔能力时，核心流程只能靠类型断言猜，
	// 猜错要到运行时才暴露。
	//
	// nil 表示「旧 Adapter 未声明分级能力」，平台按「未知」处理（放行但不保证），
	// 不做阻断。向后兼容是硬要求：项目里已有多个 Adapter 未填此字段。
	CapabilityProfile *CapabilityProfile `json:"capability_profile,omitempty"`
}

// ParameterSchema 是统一参数模型（D03 §4.3）。
//
// 参数必须区分：用户可配置参数、环境变量、JVM 参数、编译参数、运行时动态参数等。
type ParameterSchema struct {
	// Name 是参数名。
	Name string `json:"name"`
	// Type 是参数类型：integer / float / boolean / string / enum。
	Type string `json:"type"`
	// Description 是参数说明。
	Description string `json:"description,omitempty"`
	// Default 是默认值（可为 int / float / string / bool 等）。
	Default interface{} `json:"default,omitempty"`
	// Minimum 是数值下界（整数/浮点参数）。
	Minimum interface{} `json:"minimum,omitempty"`
	// Maximum 是数值上界（整数/浮点参数）。
	Maximum interface{} `json:"maximum,omitempty"`
	// Enum 是枚举候选值（enum 类型参数）。
	Enum []string `json:"enum,omitempty"`
	// Scope 是作用域：runtime / env / jvm / build / dynamic。
	Scope string `json:"scope,omitempty"`
	// Mutability 是可变性：dynamic / static。
	Mutability string `json:"mutability,omitempty"`
	// Risk 是变更风险等级：low / medium / high。
	Risk string `json:"risk,omitempty"`
	// RestartRequired 表示修改后是否需要重启程序生效。
	RestartRequired bool `json:"restart_required"`
}

// MetricSchema 是统一指标模型（D03 §8 与 plan.md P2-01）。
type MetricSchema struct {
	// Name 是指标名。
	Name string `json:"name"`
	// Type 是指标类型：counter / gauge / histogram。
	Type string `json:"type"`
	// Unit 是单位（如 bytes / ms / req_per_sec）。
	Unit string `json:"unit,omitempty"`
	// Description 是指标说明。
	Description string `json:"description,omitempty"`
	// LowerIsBetter 表示该指标是否越低越好（用于多目标评价方向）。
	LowerIsBetter bool `json:"lower_is_better"`

	// PracticalEffectThreshold 是「该指标相对变化达到多少比例才算实际有意义」（如 0.10 = 10%）。
	//
	// # ① 这是**指标级**属性，不是全局策略
	//
	// P99 延迟的「有意义变化」和吞吐的「有意义变化」不是一个量级，CPU 秒和内存分配
	// 也不是。把它们压成一个全平台数字，等于用同一把尺子量噪声结构完全不同的指标 ——
	// 结论在指标之间不可比。因此「多大变化值得在意」由**声明该指标的一方**（Adapter）
	// 给出，而不是由 Evaluator 里的一个常量决定。
	//
	// 「改代码重编译」不算扩展点：真正能扩展的必须是不改代码就能变的东西。
	//
	// # ② 0 / 未声明的语义 = 没有声明，回落平台缺省
	//
	// 0 表示该 Adapter 没有为这个指标声明阈值，判定时回落到平台缺省
	// （optimizer.defaultPracticalEffect = 5%），且**必须在判定原因里写明「用的是平台缺省」**
	// （见 optimizer.practicalEffect.describe，不静默降级）。
	// 0 **不是**「任何变化都有实际意义」，那不可能是正确的语义：测量本身有噪声。
	//
	// # ③ 这个值不可能由统计推断得出
	//
	// 显著性问题（「差异是不是噪声」）有客观答案，交给 Bootstrap + Welch 检验；
	// 效应量问题（「差异值不值得在意」）是**业务判断**，同一份数据、同一个 p 值，
	// 对延迟敏感的交易链路和离线批处理会得到不同答案。统计只能告诉你差异有多真，
	// 永远不能告诉你差异有多重要 —— 后者只能由人（或声明该指标的人）给。
	//
	// JSON 兼容：omitempty 保证未声明时不改变既有 Manifest 的序列化结果，
	// 老版本 Adapter 的 manifest 不需要任何改动。
	PracticalEffectThreshold float64 `json:"practical_effect_threshold,omitempty"`
}

// RuntimeRequirements 描述 Adapter 运行环境要求（D03 §2.2 / plan.md P2-01）。
type RuntimeRequirements struct {
	// SupportedOS 是支持的操作系统。
	SupportedOS []string `json:"supported_os,omitempty"`
	// SupportedArchitectures 是支持的 CPU 架构（amd64 / arm64）。
	SupportedArchitectures []string `json:"supported_architectures,omitempty"`
	// Tools 是需要的工具链（如 go / pprof / perf）。
	Tools []string `json:"tools,omitempty"`
	// MemoryMB 是建议的最小内存（MB）。
	MemoryMB int `json:"memory_mb,omitempty"`
	// CPUCores 是建议的最小 CPU 核数。
	CPUCores int `json:"cpu_cores,omitempty"`
	// DiskMB 是建议的最小磁盘（MB）。
	DiskMB int `json:"disk_mb,omitempty"`
}

// SupportsCapability 判断 Adapter 是否声明了某个能力。
func (m *Manifest) SupportsCapability(cap string) bool {
	for _, c := range m.Capabilities {
		if c == cap {
			return true
		}
	}
	return false
}

// SupportsLanguage 判断 Adapter 是否支持某个语言。
func (m *Manifest) SupportsLanguage(lang string) bool {
	for _, l := range m.SupportedLanguages {
		if l == lang {
			return true
		}
	}
	return false
}

// SupportsInterface 判断 Adapter 是否实现了某个 SDK 接口。
func (m *Manifest) SupportsInterface(name string) bool {
	for _, i := range m.Interfaces {
		if i == name {
			return true
		}
	}
	return false
}

// DeclaresDomainOperation 报告本 Manifest 是否声明了某个领域操作（按 Name 精确匹配）。
//
// 消费点：各 Domain Adapter 的 SupportsDomainOperation（`internal/adapter/<domain>/component.go`
// 各一处）。它是「能力唯一源原则（决策 D4）」的机械落地：能力是否可用只能从
// Manifest.DomainOperations 读，不允许 Adapter 另存一份 op 白名单 —— 两份清单必然漂移，
// 漂移后的症状是「前端能点、点了报未知操作」。
//
// m 为 nil 时返回 false（未声明 = 不支持，不 panic）。
func (m *Manifest) DeclaresDomainOperation(op string) bool {
	if m == nil || op == "" {
		return false
	}
	for _, d := range m.DomainOperations {
		if d.Name == op {
			return true
		}
	}
	return false
}

// LowerIsBetterMap 从 Manifest 构造指标方向表（供 RunMatrix 聚合使用）。
//
// 这是 LowerIsBetter 的唯一来源（见 MetricSchema.LowerIsBetter），保证矩阵聚合
// 与前端展示用同一份声明，不各写一份；两处各写一份必然漂移，且漂移后表现为
// 「聚合值方向反了」，不会报错只会给出错误结论。
//
// 只收录 LowerIsBetter == true 的指标名：缺省语义是「越高越好」，
// 与既有 load_matrix_runner 的取值方式一致（查不到即 false）。
// m 为 nil 时返回非 nil 的空表，调用方可直接复用不必判空。
func LowerIsBetterMap(m *Manifest) map[string]bool {
	out := make(map[string]bool, 8)
	if m == nil {
		return out
	}
	for _, schema := range m.MetricSchemas {
		name := strings.TrimSpace(schema.Name)
		if name == "" || !schema.LowerIsBetter {
			continue
		}
		out[name] = true
	}
	return out
}

// PracticalEffects 汇总本 Manifest 中**显式声明**的实际效应量门槛（指标名 → 相对变化比例）。
//
// 这是「Adapter 声明 → Evaluator 判定」的投影点，只做一件事：把 MetricSchemas 里的
// 声明摊平成 map，交给不认识 adapter 包的评价层（optimizer 只吃 map[string]float64，
// 因此本次改动没有把 adapter 类型拖进评价函数的签名）。
//
// 只收录**已声明**（> 0）的指标：
//   - 未声明（0）的指标不出现在 map 里，评价层查不到就回落平台缺省，并在 reason 里
//     写明「平台缺省」——「没声明」这个事实本身必须可区分于「声明了 0%」；
//   - 负数同样不收：阈值是比例，负数没有意义，宁可让它走缺省（缺省路径会在 reason 中
//     暴露出来）也不要接受一个语义不明的值。
//
// m 为 nil 或没有任何声明时返回 nil（调用方传 nil 即可，无需判空）。
func (m *Manifest) PracticalEffects() map[string]float64 {
	if m == nil {
		return nil
	}
	var out map[string]float64
	for _, schema := range m.MetricSchemas {
		name := strings.TrimSpace(schema.Name)
		if name == "" || schema.PracticalEffectThreshold <= 0 {
			continue
		}
		if out == nil {
			out = make(map[string]float64, len(m.MetricSchemas))
		}
		out[name] = schema.PracticalEffectThreshold
	}
	return out
}
