package adapter

// ProgramDecl 是「随平台一起出厂的可优化程序」的**中性声明**（P1b）。
//
// # 为什么它不在 Core
//
// 内置程序表原来写死在 internal/controlplane/programs.go 的 builtinPrograms() 里，
// 其中若干条是**具体产品**（含版本号与展示名）。Core 不得出现产品名
// （platform-positioning §10.1），而这类声明的正确归属是：
//
//	产品/样本声明  → 该产品自己的 adapter 包（internal/adapter/<product>/）
//	汇总与接线     → Composition Root（internal/adapter/bootstrap）
//	消费与组装     → Core（本结构体是 Core 唯一认识的中性形态）
//
// # 为什么字段只有这 8 个
//
// 本结构体只为「领域型（distributed）内置程序」服务 —— 语言 demo 全部留在
// Core 的 builtinPrograms()（它们不含产品名，且带 BuildSpec/Environments/
// ContextConfig 等大量字段）。因此这里只声明产品侧真正会填的字段，
// 不做 programDef 的镜像：多一个字段就必须有生产者与消费者（AGENTS.md）。
//
// 消费点：controlplane.NewRegistryWithAdapters（组装成 programDef，Builtin=true）。
// 生产者：各领域 Adapter 包自己的 DefaultProgram（见 internal/adapter/bootstrap.Programs
// 的汇总清单）。本结构体刻意不点名任何具体产品 —— 那是 Composition Root 的事。
type ProgramDecl struct {
	// ID 是程序 ID（URL 路径 / DB 主键 / 前端路由都用它，一旦发布不可改）。
	ID string
	// Name 是展示名（GET /api/v1/programs 的 name 字段）。
	Name string
	// Language 是展示语言（"C++"/"Java"），由 controlplane 归一化后解析语言 Adapter。
	Language string
	// AdapterID 是程序的主 Adapter（真实已注册 ID，供负载维度查找）。
	AdapterID string
	// DomainAdapter 是领域 Adapter ID（非空即「领域型程序」）。
	DomainAdapter string
	// Minimize 是默认优化目标指标（越小越好）。
	Minimize []string
	// ProgramType 是 service/cli/distributed。
	ProgramType string
	// SourceType 是 binary/docker/source。
	SourceType string
	// Evolution 是该程序的 P2 演进契约声明（代码只作种子/缺失回填，DB 为权威）。
	Evolution EvolutionContract
}
