package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// ManagerConfig 是外部插件 Manager 的接线配置（由 composition root 注入）。
type ManagerConfig struct {
	// ArtifactsDir 是制品解压根目录（如 .rsi/plugins）。
	ArtifactsDir string
	// Runtime 是宿主 OS/arch/SDKVersion（兼容性门禁输入）。
	Runtime adapter.RuntimeInfo
	// Audit 是审计回调（越权拦截/注册等）。可为 nil。
	Audit AuditFunc
	// HTTPTimeout 是单次调用超时兜底（权限清单 timeout_seconds 优先）。
	HTTPTimeout time.Duration
	// ReadyTimeout 是 spawn 后 healthz 就绪探测超时（默认 10s）。
	ReadyTimeout time.Duration
}

// Manager 编排外部插件生命周期：注册 / 重试 / 启动重载 / 停止。
type Manager struct {
	cfg  ManagerConfig
	repo *store.Repository

	mu    sync.Mutex
	procs map[string]*Supervisor // adapter_id → 运行中进程
	// managed 记录外部插件 ID（含 error/disabled 态）。
	managed map[string]bool
	// regMu 串行化 Register/Retry 的「查重 + 标记」关键段（不跨 spawn 持有，避免与 startAndRegister 的 m.mu 死锁）。
	regMu sync.Mutex
}

// RegisterSpec 是注册外部插件的输入。
type RegisterSpec struct {
	AdapterID   string
	ArtifactURI string
	Status      adapter.AdapterStatus // 初值，默认 enabled
}

// NewManager 构造 Manager。repo 可为 nil（纯内存态，不持久化）。
func NewManager(cfg ManagerConfig, repo *store.Repository) *Manager {
	if cfg.ArtifactsDir == "" {
		cfg.ArtifactsDir = ".rsi/plugins"
	}
	// 统一为绝对路径，避免 exec.Cmd.Dir 与相对 Path 解析叠加（Go 1.19+ 相对 Path 按 Dir 解析）。
	if abs, err := filepath.Abs(cfg.ArtifactsDir); err == nil {
		cfg.ArtifactsDir = abs
	}
	if cfg.HTTPTimeout <= 0 {
		cfg.HTTPTimeout = 30 * time.Second
	}
	if cfg.ReadyTimeout <= 0 {
		cfg.ReadyTimeout = 10 * time.Second
	}
	_ = os.MkdirAll(cfg.ArtifactsDir, 0o755)
	return &Manager{
		cfg:     cfg,
		repo:    repo,
		procs:   make(map[string]*Supervisor),
		managed: make(map[string]bool),
	}
}

// Register 注册外部插件：解压 → 静态校验（权限+兼容）→ 落库 → spawn → healthz → 注册内存态。
//
// 返回语义：
//   - 静态失败（制品/权限/兼容）→ (nil, err)，不落库；
//   - 动态失败（拉起/健康检查）→ (manifest, err)，已置 error + 持久化 error_reason，可重试；
//   - 成功 → (manifest, nil)。
func (m *Manager) Register(areg *adapter.Registry, spec RegisterSpec) (*adapter.Manifest, error) {
	if areg == nil {
		return nil, errors.New("registry 不能为空")
	}
	if strings.TrimSpace(spec.AdapterID) == "" {
		return nil, errors.New("adapter_id 不能为空")
	}
	if strings.TrimSpace(spec.ArtifactURI) == "" {
		return nil, errors.New("artifact_uri 不能为空")
	}
	if strings.HasPrefix(spec.ArtifactURI, "oci://") {
		return nil, errors.New("oci:// 制品本期不支持")
	}
	spec.ArtifactURI = normalizeArtifactURI(spec.ArtifactURI)

	m.regMu.Lock()
	defer m.regMu.Unlock()

	if _, err := areg.GetManifest(spec.AdapterID); err == nil {
		return nil, fmt.Errorf("adapter 已存在: %s", spec.AdapterID)
	}

	mf, em, finalDir, compat, err := m.prepareArtifact(spec.ArtifactURI)
	if err != nil {
		return nil, err
	}
	if mf.AdapterID != spec.AdapterID {
		_ = os.RemoveAll(finalDir)
		return nil, fmt.Errorf("manifest adapter_id(%s) 与请求(%s) 不一致", mf.AdapterID, spec.AdapterID)
	}

	// 静态通过后落库元数据 + capability。
	if m.repo != nil {
		if err := m.repo.UpsertAdapterRegistry(buildRegistryRow(mf, spec.ArtifactURI, compat)); err != nil {
			return nil, fmt.Errorf("落库失败: %w", err)
		}
		m.upsertCapabilities(mf, em)
	}

	m.markManaged(spec.AdapterID)

	_, derr := m.startAndRegister(areg, mf, em, finalDir, spec.ArtifactURI, compat)
	if derr != nil {
		// 动态失败：已置 error + 持久化，返回 manifest 供上层 201 展示 error 状态。
		return mf, derr
	}
	return mf, nil
}

// Retry 对 error/disabled 外部插件重新拉起 + 健康检查 + 重算兼容性。
func (m *Manager) Retry(areg *adapter.Registry, adapterID string) error {
	old, err := areg.GetManifest(adapterID)
	if err != nil {
		return err
	}
	if old.PermissionManifest == nil {
		return errors.New("内置插件不支持重试")
	}
	uri := areg.ArtifactURI(adapterID)
	if uri == "" {
		return errors.New("artifact_uri 为空")
	}
	uri = normalizeArtifactURI(uri)

	m.regMu.Lock()
	defer m.regMu.Unlock()

	// 停旧进程（若有）。
	m.stopProc(adapterID)

	mf, em, finalDir, compat, err := m.prepareArtifact(uri)
	if err != nil {
		// 静态重算失败 → 保留 error + 原因。
		prev := areg.Compatibility(adapterID)
		m.setRuntimeState(areg, old, uri, prev, adapter.StatusError, err.Error(), nil)
		return err
	}
	if mf.AdapterID != adapterID {
		return fmt.Errorf("manifest adapter_id(%s) 与请求(%s) 不一致", mf.AdapterID, adapterID)
	}

	if m.repo != nil {
		if err := m.repo.UpsertAdapterRegistry(buildRegistryRow(mf, uri, compat)); err != nil {
			return err
		}
		m.upsertCapabilities(mf, em)
	}

	_, derr := m.startAndRegister(areg, mf, em, finalDir, uri, compat)
	return derr
}

// ReloadPersisted 启动时从 DB 重建外部插件实例并恢复状态。
// repo 为 nil 时直接返回（纯内存态无需重载）。
func (m *Manager) ReloadPersisted(areg *adapter.Registry) error {
	if m.repo == nil {
		return nil
	}
	rows, err := m.repo.ListAdapterRegistries()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.ArtifactURI == "" {
			continue // 内置插件
		}
		if _, err := areg.GetManifest(row.ID); err == nil {
			continue // 已在内存（防御）
		}
		m.markManaged(row.ID)
		uri := normalizeArtifactURI(row.ArtifactURI)

		mf, em, finalDir, compat, perr := m.prepareArtifact(uri)
		if perr != nil {
			// 制品已不可用 → 用行快照恢复状态。
			// disabled 保持 disabled；enabled/error 一律降级 error 并写 error_reason，
			// 绝不以「死 client + enabled」恢复（否则 Resolve 命中却调用必败）。
			mf = manifestFromRow(&row)
			compat = adapter.CompatibilityFromMap(row.CompatibilityResult)
			if row.Status == string(adapter.StatusDisabled) {
				m.setRuntimeState(areg, mf, uri, compat, adapter.StatusDisabled, row.ErrorReason, nil)
				continue
			}
			reason := row.ErrorReason
			if reason == "" {
				reason = perr.Error()
			}
			m.setRuntimeState(areg, mf, uri, compat, adapter.StatusError, reason, nil)
			continue
		}
		if mf.AdapterID != row.ID {
			// manifest id 与注册行不一致（数据异常）→ 降级 error，避免静默消失。
			compat = adapter.CompatibilityFromMap(row.CompatibilityResult)
			m.setRuntimeState(areg, mf, uri, compat, adapter.StatusError,
				fmt.Sprintf("manifest adapter_id(%s) 与注册行(%s) 不一致", mf.AdapterID, row.ID), nil)
			continue
		}
		if row.Status == string(adapter.StatusDisabled) {
			// 停用态不拉起，恢复为 disabled 死代理。
			m.setRuntimeState(areg, mf, uri, compat, adapter.StatusDisabled, row.ErrorReason, nil)
			continue
		}
		// enabled/error：尝试拉起 + healthz。
		_, _ = m.startAndRegister(areg, mf, em, finalDir, uri, compat)
	}
	return nil
}

// Stop 终止外部插件子进程（幂等）。停用由 AdapterService.SetStatus 落库。
func (m *Manager) Stop(adapterID string) error {
	sup := m.takeProc(adapterID)
	if sup != nil {
		return sup.Stop()
	}
	return nil
}

// IsManaged 判断 adapter_id 是否为外部插件（含 error/disabled 态）。
func (m *Manager) IsManaged(adapterID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.managed[adapterID]
}

// StopAll 终止全部运行中的外部插件进程（进程退出时清理）。
func (m *Manager) StopAll() {
	m.mu.Lock()
	procs := make([]*Supervisor, 0, len(m.procs))
	for id, sup := range m.procs {
		procs = append(procs, sup)
		delete(m.procs, id)
	}
	m.mu.Unlock()
	for _, sup := range procs {
		_ = sup.Stop()
	}
}

// markManaged 标记 adapter_id 为外部插件（线程安全）。
func (m *Manager) markManaged(adapterID string) {
	m.mu.Lock()
	m.managed[adapterID] = true
	m.mu.Unlock()
}

// takeProc 取出并删除运行中的进程（不阻塞地返回），调用方负责 Stop。
func (m *Manager) takeProc(adapterID string) *Supervisor {
	m.mu.Lock()
	sup := m.procs[adapterID]
	delete(m.procs, adapterID)
	m.mu.Unlock()
	return sup
}

// stopProc 取出并停止运行中的进程（幂等）。
func (m *Manager) stopProc(adapterID string) {
	if sup := m.takeProc(adapterID); sup != nil {
		_ = sup.Stop()
	}
}

// prepareArtifact 解压 + 权限静态校验 + 兼容门禁 + 搬入最终目录。
// 静态失败返回 error（不落库）。
func (m *Manager) prepareArtifact(uri string) (*adapter.Manifest, *ExternalManifest, string, *adapter.CompatibilityResult, error) {
	uri = normalizeArtifactURI(uri)
	staging, err := os.MkdirTemp(m.cfg.ArtifactsDir, "staging-")
	if err != nil {
		return nil, nil, "", nil, fmt.Errorf("创建暂存目录失败: %w", err)
	}
	defer os.RemoveAll(staging)

	em, _, err := LoadArtifact(uri, staging)
	if err != nil {
		return nil, nil, "", nil, err
	}

	pm := em.PermissionManifest
	if err := ValidatePermissionManifest(&pm); err != nil {
		return nil, nil, "", nil, err
	}
	em.PermissionManifest = pm

	mf := em.ToAdapterManifest()

	// 外部插件强制声明 OS/arch（禁止静默通过）。
	if len(mf.RuntimeRequirements.SupportedOS) == 0 || len(mf.RuntimeRequirements.SupportedArchitectures) == 0 {
		return nil, nil, "", nil, errors.New("外部插件必须声明 OS/架构")
	}
	if err := adapter.ValidateCompatibility(mf, m.cfg.Runtime); err != nil {
		return nil, nil, "", nil, err
	}
	compat := adapter.BuildCompatibilityResult(mf, m.cfg.Runtime, sandboxIsolation())

	finalDir := filepath.Join(m.cfg.ArtifactsDir, mf.AdapterID, mf.Version)
	if err := os.MkdirAll(filepath.Dir(finalDir), 0o755); err != nil {
		return nil, nil, "", nil, err
	}
	_ = os.RemoveAll(finalDir)
	if err := os.Rename(staging, finalDir); err != nil {
		return nil, nil, "", nil, err
	}
	return mf, em, finalDir, compat, nil
}

// startAndRegister 拉起进程 + healthz + 注册内存态（成功 enabled；失败 error）。
func (m *Manager) startAndRegister(areg *adapter.Registry, mf *adapter.Manifest, em *ExternalManifest, finalDir, uri string, compat *adapter.CompatibilityResult) (*Supervisor, error) {
	pm := mf.PermissionManifest
	if pm == nil {
		return nil, errors.New("permission_manifest 为空")
	}
	sup, err := StartProcess(mf.AdapterID, finalDir, entrypointPath(finalDir, em.Entrypoint), *pm)
	if err != nil {
		reason := fmt.Sprintf("拉起进程失败: %v", err)
		m.setRuntimeState(areg, mf, uri, compat, adapter.StatusError, reason, nil)
		return nil, errors.New(reason)
	}
	if err := sup.WaitReady(m.cfg.ReadyTimeout); err != nil {
		_ = sup.Stop()
		reason := fmt.Sprintf("健康检查失败: %v", err)
		m.setRuntimeState(areg, mf, uri, compat, adapter.StatusError, reason, nil)
		return nil, errors.New(reason)
	}

	m.setRuntimeState(areg, mf, uri, compat, adapter.StatusEnabled, "", sup)

	m.mu.Lock()
	m.procs[mf.AdapterID] = sup
	m.mu.Unlock()
	return sup, nil
}

// setRuntimeState 将状态/原因/兼容性同时镜像内存(adapterEntry)与 DB，并注册/替换 RemoteAdapter 实例。
func (m *Manager) setRuntimeState(areg *adapter.Registry, mf *adapter.Manifest, uri string, compat *adapter.CompatibilityResult, status adapter.AdapterStatus, reason string, sup *Supervisor) {
	timeout := pluginTimeout(mf.PermissionManifest)
	port := 0
	token := ""
	if sup != nil {
		port = sup.port
		token = sup.token
	}
	ra := NewRemoteAdapter(mf, mf.PermissionManifest, NewHTTPClient(port, token, timeout), m.cfg.Audit)

	if _, err := areg.GetManifest(mf.AdapterID); err == nil {
		_ = areg.SetAdapter(mf.AdapterID, ra)
	} else {
		_ = areg.Register(ra)
	}
	_ = areg.SetStatus(mf.AdapterID, status)
	_ = areg.SetArtifactURI(mf.AdapterID, uri)
	_ = areg.SetCompatibility(mf.AdapterID, compat)
	_ = areg.SetErrorReason(mf.AdapterID, reason)

	if m.repo != nil {
		_ = m.repo.UpdateAdapterRuntimeState(mf.AdapterID, string(status), reason, compat.ToMap())
	}
}

func pluginTimeout(pm *adapter.PermissionManifest) time.Duration {
	if pm != nil && pm.ResourceLimits != nil && pm.ResourceLimits.TimeoutSeconds > 0 {
		return time.Duration(pm.ResourceLimits.TimeoutSeconds) * time.Second
	}
	return 300 * time.Second
}

// normalizeArtifactURI 将本地制品路径归一化为绝对路径（重启换 CWD 不失效）；
// oci:// 前缀与空串原样保留。
func normalizeArtifactURI(uri string) string {
	if uri == "" || strings.HasPrefix(uri, "oci://") {
		return uri
	}
	if abs, err := filepath.Abs(uri); err == nil {
		return abs
	}
	return uri
}

// buildRegistryRow 由 Manifest 构造 adapter_registry 行（外部插件专用，与 controlplane.manifestToRegistry 对齐）。
func buildRegistryRow(m *adapter.Manifest, uri string, compat *adapter.CompatibilityResult) *model.AdapterRegistry {
	return &model.AdapterRegistry{
		ID:                  m.AdapterID,
		Name:                m.Name,
		Type:                string(m.Type),
		Version:             m.Version,
		APIVersion:          m.SDKVersion,
		ArtifactURI:         uri,
		Capabilities:        m.Capabilities,
		SupportedTargets:    m.SupportedProgramTypes,
		SupportedLanguages:  m.SupportedLanguages,
		PermissionManifest:  permissionToMap(m.PermissionManifest),
		CompatibilityResult: compat.ToMap(),
	}
}

func (m *Manager) upsertCapabilities(mf *adapter.Manifest, em *ExternalManifest) {
	for _, cap := range mf.Capabilities {
		_ = m.repo.UpsertAdapterCapability(model.NewAdapterCapability(mf.AdapterID, cap))
	}
	for _, cs := range em.CapabilitySchemas {
		row := model.NewAdapterCapability(mf.AdapterID, cs.CapabilityName)
		row.InputSchema = cs.InputSchema
		row.OutputSchema = cs.OutputSchema
		row.SupportedVersions = cs.SupportedVersions
		row.Constraints = cs.Constraints
		_ = m.repo.UpsertAdapterCapability(row)
	}
}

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

func permissionFromMap(m map[string]interface{}) *adapter.PermissionManifest {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	var pm adapter.PermissionManifest
	if err := json.Unmarshal(b, &pm); err != nil {
		return nil
	}
	return &pm
}

// manifestFromRow 由注册行快照重建 Manifest（启动 Reload 制品不可用时的降级恢复）。
func manifestFromRow(row *model.AdapterRegistry) *adapter.Manifest {
	return &adapter.Manifest{
		AdapterID:             row.ID,
		Name:                  row.Name,
		Type:                  adapter.AdapterType(row.Type),
		Version:               row.Version,
		SDKVersion:            row.APIVersion,
		Capabilities:          row.Capabilities,
		SupportedProgramTypes: row.SupportedTargets,
		SupportedLanguages:    row.SupportedLanguages,
		PermissionManifest:    permissionFromMap(row.PermissionManifest),
	}
}
