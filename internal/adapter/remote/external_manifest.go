// Package remote 实现「外部插件加载机制」（P2）：
// tar.gz 制品解压 + SHA256 校验 + HTTP JSON-RPC 客户端 + remoteAdapter（实现 adapter.Adapter）
// + 受限子进程沙箱 + Manager 编排（注册/重试/重载/停止）。
//
// 铁律：本包只 import internal/adapter + internal/model + internal/store + stdlib + golang.org/x/sys，
// 不 import 任何领域包，不 import controlplane。唯一接线点 = cmd/rsi-web/main.go。
package remote

import (
	"rsi-platform/internal/adapter"
)

// ExternalManifest 是制品内 manifest.json 的磁盘 schema。
// 比 adapter.Manifest 多 entrypoint / checksum / capability_schemas 等外部插件特有字段。
type ExternalManifest struct {
	AdapterID             string                      `json:"adapter_id"`
	Name                  string                      `json:"name,omitempty"`
	Type                  string                      `json:"type"`
	Version               string                      `json:"version"`
	SDKVersion            string                      `json:"sdk_version"`
	Language              string                      `json:"language,omitempty"`
	CapabilityLevel       string                      `json:"capability_level,omitempty"`
	Capabilities          []string                    `json:"capabilities"`
	SupportedProgramTypes []string                    `json:"supported_program_types,omitempty"`
	SupportedLanguages    []string                    `json:"supported_languages,omitempty"`
	DomainOperations      []adapter.DomainOperation   `json:"domain_operations,omitempty"`
	ParameterSchemas      []adapter.ParameterSchema   `json:"parameter_schemas,omitempty"`
	MetricSchemas         []adapter.MetricSchema      `json:"metric_schemas,omitempty"`
	RuntimeRequirements   adapter.RuntimeRequirements `json:"runtime_requirements,omitempty"`
	PermissionManifest    adapter.PermissionManifest  `json:"permission_manifest"`
	Entrypoint            string                      `json:"entrypoint"`
	Checksum              string                      `json:"checksum,omitempty"`
	CapabilitySchemas     []CapabilitySchema          `json:"capability_schemas,omitempty"`
}

// CapabilitySchema 是能力的增量 Schema/约束（对齐 adapter_capability 表 P2 列）。
type CapabilitySchema struct {
	CapabilityName    string                 `json:"capability_name"`
	InputSchema       map[string]interface{} `json:"input_schema,omitempty"`
	OutputSchema      map[string]interface{} `json:"output_schema,omitempty"`
	SupportedVersions []string               `json:"supported_versions,omitempty"`
	Constraints       map[string]interface{} `json:"constraints,omitempty"`
}

// ToAdapterManifest 将磁盘 schema 转为核心包 adapter.Manifest。
// PermissionManifest 取地址赋值，使 Manifest.PermissionManifest != nil 成为「外部」判别位。
func (em *ExternalManifest) ToAdapterManifest() *adapter.Manifest {
	if em == nil {
		return nil
	}
	pm := em.PermissionManifest
	return &adapter.Manifest{
		AdapterID:             em.AdapterID,
		Name:                  em.Name,
		Version:               em.Version,
		SDKVersion:            em.SDKVersion,
		Type:                  adapter.AdapterType(em.Type),
		Language:              em.Language,
		CapabilityLevel:       adapter.CapabilityLevel(em.CapabilityLevel),
		Capabilities:          em.Capabilities,
		SupportedProgramTypes: em.SupportedProgramTypes,
		SupportedLanguages:    em.SupportedLanguages,
		DomainOperations:      em.DomainOperations,
		ParameterSchemas:      em.ParameterSchemas,
		MetricSchemas:         em.MetricSchemas,
		RuntimeRequirements:   em.RuntimeRequirements,
		PermissionManifest:    &pm,
	}
}
