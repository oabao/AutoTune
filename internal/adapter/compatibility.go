package adapter

import (
	"encoding/json"
	"strings"
	"time"
)

// CurrentSDKVersion 是当前宿主平台遵循的 Adapter SDK 主版本（与 6 个内置插件对齐）。
const CurrentSDKVersion = "1.0"

// 隔离级别（P2 受限子进程，降级可见）。
const (
	// IsolationProcessSandbox 表示 Linux root + uid 切换 + rlimit 全部生效。
	IsolationProcessSandbox = "process_sandbox"
	// IsolationBestEffort 表示其余宿主（macOS / 非 root），隔离为尽力而为。
	IsolationBestEffort = "best_effort"
)

// CompatibilityResult 是插件兼容性校验结果快照（P2 兼容性门禁，落 JSONB + 镜像内存）。
type CompatibilityResult struct {
	// SDKCompatible 表示 SDK 主版本匹配。
	SDKCompatible bool `json:"sdk_compatible"`
	// OSCompatible 表示 OS 匹配。
	OSCompatible bool `json:"os_compatible"`
	// ArchCompatible 表示 CPU 架构匹配。
	ArchCompatible bool `json:"arch_compatible"`
	// SDKVersion 是插件声明的 SDK 版本。
	SDKVersion string `json:"sdk_version"`
	// RuntimeSDKVersion 是宿主平台 SDK 版本。
	RuntimeSDKVersion string `json:"runtime_sdk_version"`
	// OS 是宿主 OS。
	OS string `json:"os"`
	// Architecture 是宿主 CPU 架构。
	Architecture string `json:"architecture"`
	// IsolationLevel 是隔离级别（process_sandbox / best_effort）。
	IsolationLevel string `json:"isolation_level"`
	// CheckedAt 是校验时间。
	CheckedAt time.Time `json:"checked_at"`
	// Error 是不兼容原因（全部兼容时为空）。
	Error string `json:"error,omitempty"`
}

// BuildCompatibilityResult 对 manifest 生成兼容性结果快照（逐项 sdk/os/arch + 隔离级别 + 时间）。
//
// 注册/重试/重载时在 ValidateCompatibility 通过后调用；也用于失败态记录（逐项布尔独立计算）。
func BuildCompatibilityResult(m *Manifest, rt RuntimeInfo, isolation string) *CompatibilityResult {
	if isolation == "" {
		isolation = IsolationBestEffort
	}
	res := &CompatibilityResult{
		SDKVersion:        m.SDKVersion,
		RuntimeSDKVersion: rt.SDKVersion,
		OS:                rt.OS,
		Architecture:      rt.Architecture,
		IsolationLevel:    isolation,
		CheckedAt:         time.Now().UTC(),
		SDKCompatible:     true,
		OSCompatible:      true,
		ArchCompatible:    true,
	}

	var reasons []string
	if rt.SDKVersion != "" && majorVersion(m.SDKVersion) != majorVersion(rt.SDKVersion) {
		res.SDKCompatible = false
		reasons = append(reasons, "SDK 版本不兼容: adapter="+m.SDKVersion+" runtime="+rt.SDKVersion)
	}
	rr := m.RuntimeRequirements
	if rt.OS != "" && len(rr.SupportedOS) > 0 && !contains(rr.SupportedOS, rt.OS) {
		res.OSCompatible = false
		reasons = append(reasons, "OS 不兼容: 需要 "+strings.Join(rr.SupportedOS, ",")+"，实际 "+rt.OS)
	}
	if rt.Architecture != "" && len(rr.SupportedArchitectures) > 0 && !contains(rr.SupportedArchitectures, rt.Architecture) {
		res.ArchCompatible = false
		reasons = append(reasons, "架构不兼容: 需要 "+strings.Join(rr.SupportedArchitectures, ",")+"，实际 "+rt.Architecture)
	}
	res.Error = strings.Join(reasons, "; ")
	return res
}

// ToMap 将结果转为 JSONB 友好 map（落库 adapter_registry.compatibility_result）。
func (c *CompatibilityResult) ToMap() map[string]interface{} {
	if c == nil {
		return nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return nil
	}
	var m map[string]interface{}
	_ = json.Unmarshal(b, &m)
	return m
}

// CompatibilityFromMap 从 JSONB map 还原结果（启动 ReloadPersisted 恢复用）。
func CompatibilityFromMap(m map[string]interface{}) *CompatibilityResult {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	var c CompatibilityResult
	if err := json.Unmarshal(b, &c); err != nil {
		return nil
	}
	return &c
}
