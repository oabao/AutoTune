package model

import "time"

// AdapterRegistry 是插件注册元数据快照（对齐设计文档 §14.1 adapter_registry 表）。
//
// 该表只持久化「注册元数据 + status」，实例仍由 bootstrap.Builtins() 编译期注册；
// status 列是 DB 权威状态，启动时由 AdapterService.SyncFromRegistry 覆盖内存态。
type AdapterRegistry struct {
	// ID 是 Adapter 唯一标识（Manifest.AdapterID，如 "go-adapter"）。
	ID string `gorm:"primaryKey" json:"id"`
	// Name 是可读名称。
	Name string `gorm:"size:128;not null" json:"name"`
	// Type 是 Adapter 层次：generic / language / domain。
	Type string `gorm:"size:32;not null;index" json:"type"`
	// Version 是 Adapter 自身版本。
	Version string `gorm:"size:64;not null" json:"version"`
	// APIVersion 是所遵循的 Adapter SDK 版本（Manifest.SDKVersion）。
	APIVersion string `gorm:"size:64;not null" json:"api_version"`
	// ArtifactURI 是制品地址（内置插件留空，P2 OCI 使用）。
	ArtifactURI string `gorm:"type:text" json:"artifact_uri"`
	// Capabilities 是能力展示快照（唯一能力源仍是 Manifest.Capabilities）。
	Capabilities []string `gorm:"type:jsonb;serializer:json" json:"capabilities"`
	// SupportedTargets 来自 Manifest.SupportedProgramTypes（命名不一致，显式映射）。
	SupportedTargets []string `gorm:"type:jsonb;serializer:json" json:"supported_targets"`
	// SupportedLanguages 来自 Manifest.SupportedLanguages。
	SupportedLanguages []string `gorm:"type:jsonb;serializer:json" json:"supported_languages"`
	// PermissionManifest 是权限清单（内置 nil，P2 使用）。
	PermissionManifest map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"permission_manifest"`
	// ErrorReason 是运行时错误原因（P2：拉起/健康检查失败可重试）。
	ErrorReason string `gorm:"type:text" json:"error_reason"`
	// CompatibilityResult 是兼容性校验结果快照（P2 JSONB）。
	CompatibilityResult map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"compatibility_result"`
	// Status 是 DB 权威状态（default:enabled），校验统一走 adapter.IsValidStatus。
	Status string `gorm:"size:32;not null;default:enabled;index" json:"status"`
	// CreatedAt 是首次落库时间（Upsert 冲突时不覆盖）。
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt 是最近更新时间。
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName 固定表名为 adapter_registry（对齐设计文档 §14.1）。
func (AdapterRegistry) TableName() string { return "adapter_registry" }

// AdapterCapability 是插件能力的增量 Schema/约束（对齐设计文档 §14.2 adapter_capability 表）。
//
// 能力唯一源原则（决策 D4）：Manifest.Capabilities / DomainOperations 是唯一能力事实源，
// 本表只落 Manifest 未覆盖的增量字段（input/output schema、supported_versions、constraints），
// P1 内置插件按能力名 seed 一行、增量字段为 nil，P2 外部插件再补。
type AdapterCapability struct {
	// ID 是行主键（newID("acp_")）。
	ID string `gorm:"primaryKey" json:"id"`
	// AdapterID 关联的 Adapter（Manifest.AdapterID）。
	AdapterID string `gorm:"size:128;not null;uniqueIndex:idx_adapter_capability" json:"adapter_id"`
	// CapabilityName 是能力名（每个 Manifest.Capabilities 项）。
	CapabilityName string `gorm:"size:128;not null;uniqueIndex:idx_adapter_capability" json:"capability_name"`
	// InputSchema 是输入 Schema（P1 为 nil）。
	InputSchema map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"input_schema"`
	// OutputSchema 是输出 Schema（P1 为 nil）。
	OutputSchema map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"output_schema"`
	// SupportedVersions 是支持的版本（P1 为 nil）。
	SupportedVersions []string `gorm:"type:jsonb;serializer:json" json:"supported_versions"`
	// Constraints 是约束（P1 为 nil）。
	Constraints map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"constraints"`
}

// TableName 固定表名为 adapter_capability（对齐设计文档 §14.2）。
func (AdapterCapability) TableName() string { return "adapter_capability" }

// NewAdapterCapability 为某 Adapter 的某能力名创建 capability 行（P1 增量字段为 nil）。
func NewAdapterCapability(adapterID, capabilityName string) *AdapterCapability {
	return &AdapterCapability{
		ID:             newID("acp_"),
		AdapterID:      adapterID,
		CapabilityName: capabilityName,
	}
}
