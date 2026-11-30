package adapter

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// 注册表相关错误（结构化错误，D03 §11.2）。
var (
	ErrAdapterNotFound = errors.New("adapter not found")
	ErrAdapterExists   = errors.New("adapter already exists")
	ErrInvalidManifest = errors.New("invalid adapter manifest")
)

// RuntimeInfo 描述运行环境，用于 Adapter 兼容性校验（D03 §10.3）。
type RuntimeInfo struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	SDKVersion   string `json:"sdk_version,omitempty"`
}

type adapterEntry struct {
	manifest *Manifest
	adapter  Adapter
}

// Registry 维护 Adapter 的注册、版本、能力与兼容性（D03 §10）。
//
// MVP 说明：每个 AdapterID 保存一个活跃版本；同 ID 同版本重复注册会被拒绝，
// 同 ID 不同版本注册视为升级（覆盖为最新）。多版本并存由实验绑定版本号保证，
// 在 P3（Experiment Plane）阶段落地，本阶段不引入额外版本维度。
type Registry struct {
	mu      sync.RWMutex
	entries map[string]adapterEntry
}

// NewRegistry 创建空的 Adapter 注册表。
func NewRegistry() *Registry {
	return &Registry{entries: make(map[string]adapterEntry)}
}

// Register 校验 Manifest 后注册 Adapter。
func (r *Registry) Register(a Adapter) error {
	if a == nil {
		return ErrInvalidManifest
	}
	m := a.Describe()
	if err := validateManifest(m); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing, ok := r.entries[m.AdapterID]; ok {
		if existing.manifest.Version == m.Version {
			return ErrAdapterExists
		}
	}
	r.entries[m.AdapterID] = adapterEntry{manifest: m, adapter: a}
	return nil
}

// Get 返回指定 AdapterID 的 Adapter。
func (r *Registry) Get(adapterID string) (Adapter, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[adapterID]
	if !ok {
		return nil, ErrAdapterNotFound
	}
	return e.adapter, nil
}

// GetManifest 返回指定 AdapterID 的 Manifest。
func (r *Registry) GetManifest(adapterID string) (*Manifest, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[adapterID]
	if !ok {
		return nil, ErrAdapterNotFound
	}
	return e.manifest, nil
}

// List 返回所有已注册 Adapter 的 Manifest（按 AdapterID 排序保证确定性）。
func (r *Registry) List() []*Manifest {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.entries))
	for id := range r.entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*Manifest, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.entries[id].manifest)
	}
	return out
}

// ListByLanguage 返回支持指定语言的 Adapter Manifest。
func (r *Registry) ListByLanguage(lang string) []*Manifest {
	return filterManifests(r.List(), func(m *Manifest) bool {
		return m.SupportsLanguage(lang)
	})
}

// ListByCapability 返回声明了指定能力的 Adapter Manifest。
func (r *Registry) ListByCapability(cap string) []*Manifest {
	return filterManifests(r.List(), func(m *Manifest) bool {
		return m.SupportsCapability(cap)
	})
}

// ListByType 返回指定类型（generic/language/domain）的 Adapter Manifest。
func (r *Registry) ListByType(t AdapterType) []*Manifest {
	return filterManifests(r.List(), func(m *Manifest) bool {
		return m.Type == t
	})
}

// ResolveLanguage 按归一化语言选择唯一的 Language Adapter（实例 + Manifest）。
// 无匹配返回 ErrAdapterNotFound。
func (r *Registry) ResolveLanguage(lang string) (Adapter, *Manifest, error) {
	key := CanonicalLanguage(lang)
	r.mu.RLock()
	ids := make([]string, 0, len(r.entries))
	for id := range r.entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var matches []adapterEntry
	for _, id := range ids {
		e := r.entries[id]
		if e.manifest.Type == AdapterTypeLanguage && e.manifest.Language == key {
			matches = append(matches, e)
		}
	}
	r.mu.RUnlock()
	if len(matches) == 0 {
		return nil, nil, fmt.Errorf("%w: language %q", ErrAdapterNotFound, key)
	}
	if len(matches) > 1 {
		return nil, nil, fmt.Errorf("%w: language %q 存在多个适配器", ErrAdapterNotFound, key)
	}
	return matches[0].adapter, matches[0].manifest, nil
}

// ResolveDomainByID 按 AdapterID 选择 Domain Adapter（实例 + Manifest）。
// 类型不是 domain 或不存在时返回错误。
func (r *Registry) ResolveDomainByID(adapterID string) (Adapter, *Manifest, error) {
	r.mu.RLock()
	e, ok := r.entries[adapterID]
	r.mu.RUnlock()
	if !ok {
		return nil, nil, fmt.Errorf("%w: %s", ErrAdapterNotFound, adapterID)
	}
	if e.manifest.Type != AdapterTypeDomain {
		return nil, nil, fmt.Errorf("%w: %s 不是 domain 类型（type=%s）", ErrAdapterNotFound, adapterID, e.manifest.Type)
	}
	return e.adapter, e.manifest, nil
}

func filterManifests(list []*Manifest, pred func(*Manifest) bool) []*Manifest {
	out := make([]*Manifest, 0, len(list))
	for _, m := range list {
		if pred(m) {
			out = append(out, m)
		}
	}
	return out
}

// validateManifest 校验 Manifest 完整性（D03 §11.1 基础测试）。
func validateManifest(m *Manifest) error {
	if m == nil {
		return ErrInvalidManifest
	}
	if strings.TrimSpace(m.AdapterID) == "" {
		return fmt.Errorf("%w: adapter_id 不能为空", ErrInvalidManifest)
	}
	if strings.TrimSpace(m.Version) == "" {
		return fmt.Errorf("%w: version 不能为空", ErrInvalidManifest)
	}
	if strings.TrimSpace(m.SDKVersion) == "" {
		return fmt.Errorf("%w: sdk_version 不能为空", ErrInvalidManifest)
	}
	switch m.Type {
	case AdapterTypeGeneric, AdapterTypeLanguage, AdapterTypeDomain:
	default:
		return fmt.Errorf("%w: 非法 type %q", ErrInvalidManifest, m.Type)
	}
	// 能力分级合法性（L0~L4，允许空表示未声明）。
	if m.CapabilityLevel != "" && !validCapabilityLevel(m.CapabilityLevel) {
		return fmt.Errorf("%w: 非法 capability_level %q", ErrInvalidManifest, m.CapabilityLevel)
	}
	// Language Adapter 必须声明目标语言。
	if m.Type == AdapterTypeLanguage && strings.TrimSpace(m.Language) == "" {
		return fmt.Errorf("%w: language adapter 必须声明 language", ErrInvalidManifest)
	}
	if len(m.Capabilities) == 0 {
		return fmt.Errorf("%w: capabilities 不能为空", ErrInvalidManifest)
	}
	// Capabilities 必须是已知能力名。
	for _, c := range m.Capabilities {
		if !knownCapabilities[c] {
			return fmt.Errorf("%w: 未知能力 %q", ErrInvalidManifest, c)
		}
	}
	// DomainOperations 是领域能力操作清单（可空）；声明则须完整且关联已知能力。
	for _, op := range m.DomainOperations {
		if strings.TrimSpace(op.Name) == "" {
			return fmt.Errorf("%w: domain_operation name 不能为空", ErrInvalidManifest)
		}
		if strings.TrimSpace(op.Capability) == "" {
			return fmt.Errorf("%w: domain_operation %q capability 不能为空", ErrInvalidManifest, op.Name)
		}
		if !knownCapabilities[op.Capability] {
			return fmt.Errorf("%w: domain_operation %q 未知能力 %q", ErrInvalidManifest, op.Name, op.Capability)
		}
	}
	return nil
}

// knownCapabilities 是 D03 §2.2 Capability Manifest 定义的已知能力集合。
var knownCapabilities = map[string]bool{
	CapProgramDiscovery:        true,
	CapParameterDiscovery:      true,
	CapRuntimeTuning:           true,
	CapProfiling:               true,
	CapBenchmark:               true,
	CapCorrectnessValidation:   true,
	CapSourceAnalysis:          true,
	CapSourcePatch:             true,
	CapBuild:                   true,
	CapDependencyTuning:        true,
	CapDistributedOptimization: true,
	// 领域能力（D03 §3.5 Component Adapter）。
	CapDomainCompactionMetrics:  true,
	CapDomainQueryProfile:       true,
	CapDomainConfigRollback:     true,
	CapDomainDataValidation:     true,
	CapDomainMessageIntegrity:   true,
	CapDomainRecoveryValidation: true,
	CapDomainBrokerMetrics:      true,
}

func validCapabilityLevel(l CapabilityLevel) bool {
	switch l {
	case CapabilityObserve, CapabilityParameterTuning, CapabilityBenchmark,
		CapabilitySourceOptimization, CapabilityAdvancedOptimization:
		return true
	default:
		return false
	}
}

// ValidateCompatibility 校验 Adapter 与运行环境的兼容性（D03 §10.3）。
//
// 校验项：SDK 主版本、OS、CPU 架构。
func ValidateCompatibility(m *Manifest, rt RuntimeInfo) error {
	if m == nil {
		return ErrInvalidManifest
	}
	if rt.SDKVersion != "" && majorVersion(m.SDKVersion) != majorVersion(rt.SDKVersion) {
		return fmt.Errorf("SDK 版本不兼容: adapter=%s runtime=%s", m.SDKVersion, rt.SDKVersion)
	}
	rr := m.RuntimeRequirements
	if rt.OS != "" && len(rr.SupportedOS) > 0 && !contains(rr.SupportedOS, rt.OS) {
		return fmt.Errorf("OS 不兼容: 需要 %v，实际 %s", rr.SupportedOS, rt.OS)
	}
	if rt.Architecture != "" && len(rr.SupportedArchitectures) > 0 && !contains(rr.SupportedArchitectures, rt.Architecture) {
		return fmt.Errorf("架构不兼容: 需要 %v，实际 %s", rr.SupportedArchitectures, rt.Architecture)
	}
	return nil
}

func majorVersion(v string) string {
	if i := strings.Index(v, "."); i >= 0 {
		return v[:i]
	}
	return v
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
