package controlplane

import (
	"encoding/json"
	"errors"
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// ErrDBUnavailable 表示数据库不可用（POST 落库失败时返回 503）。
var ErrDBUnavailable = errors.New("数据库不可用")

// AdapterFilter 是插件查询的过滤条件（GET /api/v1/adapters 的 type/language/status）。
type AdapterFilter struct {
	Type     string // generic/language/domain
	Language string // go/python/cpp/java（按 Manifest.Language 归一匹配）
	Status   string // enabled/disabled/error
}

// AdapterInfo 是治理层对外暴露的 Adapter DTO（统一数据源 = 内存 manifest + 内存 status）。
type AdapterInfo struct {
	AdapterID             string                    `json:"adapter_id"`
	Name                  string                    `json:"name"`
	Type                  string                    `json:"type"`
	Version               string                    `json:"version"`
	SDKVersion            string                    `json:"sdk_version"`
	Language              string                    `json:"language"`
	CapabilityLevel       string                    `json:"capability_level"`
	Capabilities          []string                  `json:"capabilities"`
	SupportedLanguages    []string                  `json:"supported_languages"`
	SupportedProgramTypes []string                  `json:"supported_program_types"`
	DomainOperations      []adapter.DomainOperation `json:"domain_operations,omitempty"`
	// LoadDimensions 是该 Adapter 声明的负载维度（前端「新增程序」据此动态渲染矩阵表单）。
	LoadDimensions      []adapter.LoadDimension      `json:"load_dimensions,omitempty"`
	ParameterSchemas    []adapter.ParameterSchema    `json:"parameter_schemas,omitempty"`
	MetricSchemas       []adapter.MetricSchema       `json:"metric_schemas,omitempty"`
	RuntimeRequirements adapter.RuntimeRequirements  `json:"runtime_requirements,omitempty"`
	Status              string                       `json:"status"`
	Permissions         string                       `json:"permissions"`
	PermissionManifest  map[string]interface{}       `json:"permission_manifest,omitempty"`
	Source              string                       `json:"source"`                 // builtin | external
	ArtifactURI         string                       `json:"artifact_uri,omitempty"` // 外部插件制品地址
	ErrorReason         string                       `json:"error_reason,omitempty"` // 外部插件运行时错误
	Compatibility       *adapter.CompatibilityResult `json:"compatibility,omitempty"`
}

// AdapterService 是插件治理的统一数据源服务：
// 组合「内存 adapter.Registry（manifest + runtime status）」与「store.Repository（持久化状态，可 nil）」。
type AdapterService struct {
	areg *adapter.Registry
	repo *store.Repository // nil = DB 不可用
}

// NewAdapterService 创建插件治理服务。repo 为 nil 时仅提供内存态查询（降级）。
func NewAdapterService(areg *adapter.Registry, repo *store.Repository) *AdapterService {
	if areg == nil {
		areg = adapter.NewRegistry()
	}
	return &AdapterService{areg: areg, repo: repo}
}

// List 只读内存返回全部 Adapter（附 status），DB 不可用天然降级、不 500。
// 返回按 AdapterID 排序，保证确定性。
func (s *AdapterService) List(f AdapterFilter) []AdapterInfo {
	manifests := s.areg.List()
	out := make([]AdapterInfo, 0, len(manifests))
	for _, m := range manifests {
		status, err := s.areg.Status(m.AdapterID)
		if err != nil {
			status = adapter.StatusEnabled
		}
		if f.Type != "" && string(m.Type) != f.Type {
			continue
		}
		if f.Language != "" && m.Language != adapter.CanonicalLanguage(f.Language) {
			continue
		}
		if f.Status != "" && string(status) != f.Status {
			continue
		}
		out = append(out, manifestToInfo(m, status,
			s.areg.ArtifactURI(m.AdapterID), s.areg.ErrorReason(m.AdapterID), s.areg.Compatibility(m.AdapterID)))
	}
	return out
}

// Get 返回单个 Adapter 详情（底层访问，不感知状态，供详情展示）。
func (s *AdapterService) Get(adapterID string) (*AdapterInfo, error) {
	m, err := s.areg.GetManifest(adapterID)
	if err != nil {
		return nil, err
	}
	status, err := s.areg.Status(adapterID)
	if err != nil {
		status = adapter.StatusEnabled
	}
	info := manifestToInfo(m, status,
		s.areg.ArtifactURI(m.AdapterID), s.areg.ErrorReason(m.AdapterID), s.areg.Compatibility(m.AdapterID))
	return &info, nil
}

// SetStatus 先落库再改内存：校验合法性 + 存在性 → 持久化 → 同步内存态。
//
// 幂等：对已处于目标状态的 Adapter 再次调用仍返回 nil（200）。
// 不存在返回 adapter.ErrAdapterNotFound；DB 不可用返回 ErrDBUnavailable。
func (s *AdapterService) SetStatus(adapterID string, status adapter.AdapterStatus) error {
	if !adapter.IsValidStatus(string(status)) {
		return fmt.Errorf("invalid adapter status: %q", status)
	}
	// 校验存在（不存在的 id 由 areg.Status 返回 ErrAdapterNotFound）。
	if _, err := s.areg.Status(adapterID); err != nil {
		return err
	}
	if s.repo == nil {
		return ErrDBUnavailable
	}
	if err := s.repo.UpdateAdapterStatus(adapterID, string(status)); err != nil {
		return err
	}
	return s.areg.SetStatus(adapterID, status)
}

// SyncFromRegistry 启动时同步：upsert 元数据快照 + seed capability + 用 DB status 覆盖内存态。
// repo 为 nil（DB 不可用）时跳过，内存保持全 enabled（降级）。
func (s *AdapterService) SyncFromRegistry() error {
	if s.repo == nil {
		return nil
	}
	for _, m := range s.areg.List() {
		if err := s.repo.UpsertAdapterRegistry(manifestToRegistry(m)); err != nil {
			return err
		}
		for _, cap := range m.Capabilities {
			if err := s.repo.UpsertAdapterCapability(model.NewAdapterCapability(m.AdapterID, cap)); err != nil {
				return err
			}
		}
	}
	statuses, err := s.repo.ListAdapterStatuses()
	if err != nil {
		return err
	}
	for id, status := range statuses {
		if !adapter.IsValidStatus(status) {
			continue
		}
		if _, err := s.areg.Status(id); err == nil {
			_ = s.areg.SetStatus(id, adapter.AdapterStatus(status))
		}
	}
	return nil
}

// manifestToInfo 将内存 Manifest + runtime status + P2 运行时元数据映射为治理层 DTO。
// 判别位：m.PermissionManifest != nil ⇔ 外部插件。
func manifestToInfo(m *adapter.Manifest, status adapter.AdapterStatus, uri, errorReason string, compat *adapter.CompatibilityResult) AdapterInfo {
	info := AdapterInfo{
		AdapterID:             m.AdapterID,
		Name:                  m.Name,
		Type:                  string(m.Type),
		Version:               m.Version,
		SDKVersion:            m.SDKVersion,
		Language:              m.Language,
		CapabilityLevel:       string(m.CapabilityLevel),
		Capabilities:          m.Capabilities,
		SupportedLanguages:    m.SupportedLanguages,
		SupportedProgramTypes: m.SupportedProgramTypes,
		DomainOperations:      m.DomainOperations,
		LoadDimensions:        m.LoadDimensions,
		ParameterSchemas:      m.ParameterSchemas,
		MetricSchemas:         m.MetricSchemas,
		RuntimeRequirements:   m.RuntimeRequirements,
		Status:                string(status),
		ErrorReason:           errorReason,
		Compatibility:         compat,
	}
	if m.PermissionManifest != nil {
		info.Source = "external"
		info.Permissions = "外部（受限子进程）"
		info.PermissionManifest = permissionToMap(m.PermissionManifest)
		info.ArtifactURI = uri
	} else {
		info.Source = "builtin"
		info.Permissions = "内置（无隔离）"
	}
	return info
}

// permissionToMap 将权限清单转为 JSON 友好 map（落库/响应用）。
func permissionToMap(pm *adapter.PermissionManifest) map[string]interface{} {
	if pm == nil {
		return nil
	}
	b, err := json.Marshal(pm)
	if err != nil {
		return nil
	}
	var m map[string]interface{}
	_ = json.Unmarshal(b, &m)
	return m
}

// manifestToRegistry 将 Manifest 映射为 adapter_registry 行（对齐 §14.1）。
//
// Status 置零值，使 INSERT 走 DB default:enabled；Upsert 冲突时也不会覆盖 status。
// 内置插件 PermissionManifest 为 nil；外部插件由 remote 包自建行（含 artifact_uri/compat），
// 此处仅在传入外部 manifest 时填充权限清单以保持字段对齐。
func manifestToRegistry(m *adapter.Manifest) *model.AdapterRegistry {
	return &model.AdapterRegistry{
		ID:                 m.AdapterID,
		Name:               m.Name,
		Type:               string(m.Type),
		Version:            m.Version,
		APIVersion:         m.SDKVersion,
		ArtifactURI:        "",
		Capabilities:       m.Capabilities,
		SupportedTargets:   m.SupportedProgramTypes,
		SupportedLanguages: m.SupportedLanguages,
		PermissionManifest: permissionToMap(m.PermissionManifest),
	}
}
