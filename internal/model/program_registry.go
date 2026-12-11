package model

import (
	"bytes"
	"encoding/json"
	"time"
)

// ContractJSON keeps JSONB numbers exact when GORM's JSON serializer reads a row.
type ContractJSON map[string]interface{}

func (m *ContractJSON) UnmarshalJSON(data []byte) error {
	var value map[string]interface{}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&value); err != nil {
		return err
	}
	*m = value
	return nil
}

const ProgramRegistryVersionColumn = "evolution_version"

// ProgramRegistry 是「可优化程序注册表」的持久化实体（表 program_registry）。
//
// 与既有 model.Program（项目内目标程序实例，表 programs，ID 前缀 prg_）分表存放：
//   - program_registry 存的是**控制平面可选的程序定义**（此前写死在
//     internal/controlplane/programs.go 的 6 个 demo + 用户通过 API 注册的程序）；
//   - programs 存的是某个项目下的一次接入实例（与组织/项目/版本/契约绑定）。
//
// 两者语义不同、生命周期不同（注册表跨项目复用，实例属于项目），故不复用同一张表，
// 避免「注册一个程序」误判为「在项目里创建了一个接入实例」。
//
// 复合字段（minimize / context_config / environments / build_spec）统一用 JSONB 存储：
// model 包不依赖 adapter 包，adapter.ProgramEnvironments / adapter.BuildSpec 由
// controlplane 层序列化为 JSON map 后写入，避免 model 反向依赖 adapter 造成循环。
type ProgramRegistry struct {
	// ID 是程序标识（也用作适配器 / 任务的 program_id）。
	ID string `gorm:"primaryKey;size:128" json:"id"`
	// Name 是程序展示名。
	Name string `gorm:"size:256;not null" json:"name"`
	// Language 是主语言展示值（Go/Python/C++/Java…）。
	Language string `gorm:"size:64" json:"language"`
	// AdapterID 是解析程序的适配器 ID（如 go-adapter）。
	AdapterID string `gorm:"size:128;index" json:"adapter_id"`
	// Minimize 是默认优化目标指标列表（不能为空）。
	Minimize []string `gorm:"type:jsonb;serializer:json" json:"minimize"`
	// Workers 是程序声明的并行度。
	Workers int `json:"workers"`
	// WarmupSeconds 是预热时长（0 = 不预热）。
	WarmupSeconds int `json:"warmup_seconds"`
	// ProgramType 是 service / cli / distributed。
	ProgramType string `gorm:"size:32" json:"program_type"`
	// SourceType 是 binary / docker / source。
	SourceType string `gorm:"size:32" json:"source_type"`
	// DomainAdapter 是可选的领域适配器 ID。
	DomainAdapter string `gorm:"size:128" json:"domain_adapter,omitempty"`
	// ContextConfig 是程序上下文默认配置（声明化，含 $demoBin / $workDir 模板）。
	ContextConfig map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"context_config"`
	// Environments 是编译 / 运行 / 压测客户端三类环境的 JSON 快照（adapter.ProgramEnvironments）。
	Environments map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"environments"`
	// BuildSpec 是构建/测试/验证契约的 JSON 快照（adapter.BuildSpec）。
	BuildSpec map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"build_spec"`
	// EvolutionContract is nil on pre-migration rows. An explicit declaration may be empty.
	EvolutionContract ContractJSON `gorm:"type:jsonb;serializer:json" json:"evolution_contract"`
	EvolutionVersion  int64        `gorm:"not null;default:0" json:"evolution_version"`
	// LoadMatrix 是负载矩阵的 JSON 快照（benchmark.LoadMatrix；空表示未配置）。
	LoadMatrix map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"load_matrix"`
	// Builtin 标记内置程序（每次启动按代码声明同步；不可删除）。
	Builtin bool `gorm:"not null;default:false;index" json:"builtin"`
	// Status 是注册状态（READY 表示可被选为优化目标）。
	Status    string    `gorm:"size:32;not null;default:READY" json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName 固定表名为 program_registry。
func (ProgramRegistry) TableName() string { return "program_registry" }

// NewProgramRegistry 组装一条程序注册记录（默认 READY、非内置、空集合就绪）。
func NewProgramRegistry(id, name string) *ProgramRegistry {
	n := now()
	return &ProgramRegistry{
		ID:            id,
		Name:          name,
		Minimize:      []string{},
		ContextConfig: map[string]interface{}{},
		Status:        "READY",
		Builtin:       false,
		CreatedAt:     n,
		UpdatedAt:     n,
	}
}
