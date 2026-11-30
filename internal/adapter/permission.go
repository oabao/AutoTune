package adapter

// NetworkAccess 描述外部插件的网络访问级别（P2 权限清单 §13.4）。
type NetworkAccess string

const (
	// NetworkNone 表示禁止外网（默认，仅保留回环）。
	NetworkNone NetworkAccess = "none"
	// NetworkLocalhost 表示仅允许访问本机回环地址。
	NetworkLocalhost NetworkAccess = "localhost"
	// NetworkAllowlist 表示仅允许访问 allowed_hosts 白名单主机。
	NetworkAllowlist NetworkAccess = "allowlist"
)

// 12 方法操作键（allowed_operations 白名单取值集合，snake_case）。
//
// describe 恒放行（Describe() 本地返回 manifest，不转发），其余 11 个转发方法
// 在运行时按此白名单强制。
const (
	OpDescribe            = "describe"
	OpDiscover            = "discover"
	OpValidateEnvironment = "validate_environment"
	OpInspect             = "inspect"
	OpDiscoverParameters  = "discover_parameters"
	OpApplyConfiguration  = "apply_configuration"
	OpStart               = "start"
	OpStop                = "stop"
	OpHealthCheck         = "health_check"
	OpCollectMetrics      = "collect_metrics"
	OpBenchmark           = "benchmark"
	OpValidateCorrectness = "validate_correctness"
)

// AllOperations 是权限白名单的唯一合法取值集合（12 方法操作键）。
var AllOperations = []string{
	OpDescribe, OpDiscover, OpValidateEnvironment, OpInspect, OpDiscoverParameters,
	OpApplyConfiguration, OpStart, OpStop, OpHealthCheck, OpCollectMetrics,
	OpBenchmark, OpValidateCorrectness,
}

// FilesystemPermissions 描述外部插件文件系统访问级别（P2 权限清单）。
type FilesystemPermissions struct {
	// ReadOnly 是只读路径清单。
	ReadOnly []string `json:"read_only,omitempty"`
	// ReadWrite 是可读写路径清单。
	ReadWrite []string `json:"read_write,omitempty"`
	// Deny 是拒绝访问路径清单（平台强制合并兜底敏感目录）。
	Deny []string `json:"deny,omitempty"`
}

// ResourceLimits 描述外部插件子进程资源上限（P2 权限清单）。
type ResourceLimits struct {
	// MemoryMB 是内存上限（MB），映射 RLIMIT_AS。
	MemoryMB int `json:"memory_mb,omitempty"`
	// CPUCores 是 CPU 核数（经环境变量告知，不强制 cgroup）。
	CPUCores int `json:"cpu_cores,omitempty"`
	// TimeoutSeconds 是单次同步调用的超时秒数（默认 300）。
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
}

// PermissionManifest 是外部插件权限清单（P2 权限强制，§13.4）。
//
// 内置插件恒为 nil；外部插件在注册时静态校验，在调用时运行时强制。
type PermissionManifest struct {
	// AllowedOperations 是 12 方法白名单（非空，取值 ∈ AllOperations）。
	AllowedOperations []string `json:"allowed_operations"`
	// NetworkAccess 是网络访问级别。
	NetworkAccess NetworkAccess `json:"network_access,omitempty"`
	// AllowedHosts 是 network_access=allowlist 时的主机白名单。
	AllowedHosts []string `json:"allowed_hosts,omitempty"`
	// Filesystem 是文件系统访问级别。
	Filesystem FilesystemPermissions `json:"filesystem,omitempty"`
	// AllowShell 是否允许执行宿主 shell（默认 false）。
	AllowShell bool `json:"allow_shell,omitempty"`
	// ResourceLimits 是子进程资源上限。nil 表示省略（缺省用平台默认值）。
	ResourceLimits *ResourceLimits `json:"resource_limits,omitempty"`
}

// Allows 判断是否允许调用某方法（describe 恒放行，其余按白名单）。
// nil 清单返回 false（除 describe 外全部拒绝）。
func (p *PermissionManifest) Allows(op string) bool {
	if op == OpDescribe {
		return true
	}
	if p == nil {
		return false
	}
	for _, o := range p.AllowedOperations {
		if o == op {
			return true
		}
	}
	return false
}
