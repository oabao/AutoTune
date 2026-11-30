package remote

import (
	"rsi-platform/internal/adapter"
)

// AuditFunc 是审计回调签名（对齐 AdminService.Audit(action, resource, result, detail)）。
// 由 composition root（main.go）注入，避免 remote 包依赖 controlplane。
type AuditFunc func(action, resource, result, detail string)

// RemoteAdapter 实现 adapter.Adapter 12 方法，逐方法转发到外部插件进程，
// 并在每个转发方法入口做权限强制（perm.Allows）。
type RemoteAdapter struct {
	manifest *adapter.Manifest
	perm     *adapter.PermissionManifest
	client   *HTTPClient
	audit    AuditFunc
}

// NewRemoteAdapter 构造远程代理。audit 可为 nil（无审计时静默）。
func NewRemoteAdapter(m *adapter.Manifest, pm *adapter.PermissionManifest, c *HTTPClient, audit AuditFunc) *RemoteAdapter {
	return &RemoteAdapter{manifest: m, perm: pm, client: c, audit: audit}
}

// Describe 本地返回 manifest（describe 恒放行，不转发）。
func (r *RemoteAdapter) Describe() *adapter.Manifest { return r.manifest }

// Discover 转发 discover。
func (r *RemoteAdapter) Discover(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpDiscover, ctx, nil)
}

// ValidateEnvironment 转发 validate_environment。
func (r *RemoteAdapter) ValidateEnvironment(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpValidateEnvironment, ctx, nil)
}

// Inspect 转发 inspect。
func (r *RemoteAdapter) Inspect(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpInspect, ctx, nil)
}

// DiscoverParameters 转发 discover_parameters。
func (r *RemoteAdapter) DiscoverParameters(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpDiscoverParameters, ctx, nil)
}

// ApplyConfiguration 转发 apply_configuration，configuration 合并进 context.configuration。
func (r *RemoteAdapter) ApplyConfiguration(ctx *adapter.Context, configuration map[string]interface{}) (*adapter.Result, error) {
	return r.invoke(adapter.OpApplyConfiguration, ctx, configuration)
}

// Start 转发 start。
func (r *RemoteAdapter) Start(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpStart, ctx, nil)
}

// Stop 转发 stop。
func (r *RemoteAdapter) Stop(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpStop, ctx, nil)
}

// HealthCheck 转发 health_check。
func (r *RemoteAdapter) HealthCheck(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpHealthCheck, ctx, nil)
}

// CollectMetrics 转发 collect_metrics。
func (r *RemoteAdapter) CollectMetrics(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpCollectMetrics, ctx, nil)
}

// Benchmark 转发 benchmark。
func (r *RemoteAdapter) Benchmark(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpBenchmark, ctx, nil)
}

// ValidateCorrectness 转发 validate_correctness。
func (r *RemoteAdapter) ValidateCorrectness(ctx *adapter.Context) (*adapter.Result, error) {
	return r.invoke(adapter.OpValidateCorrectness, ctx, nil)
}

// invoke 是运行时权限强制点：越权不转发，返回结构化 FAILED + 审计；已授权则 HTTP 转发。
func (r *RemoteAdapter) invoke(op string, ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	if !r.perm.Allows(op) {
		r.auditDenied(op)
		return &adapter.Result{Status: adapter.StatusFailed, Error: "permission denied: operation not allowed"}, nil
	}

	callCtx := ctx
	if cfg != nil {
		// apply_configuration：configuration 合并进 context.configuration。
		if callCtx == nil {
			callCtx = &adapter.Context{}
		}
		clone := *callCtx
		merged := make(map[string]interface{}, len(callCtx.Configuration)+len(cfg))
		for k, v := range callCtx.Configuration {
			merged[k] = v
		}
		for k, v := range cfg {
			merged[k] = v
		}
		clone.Configuration = merged
		callCtx = &clone
	}
	return r.client.Invoke(op, callCtx)
}

func (r *RemoteAdapter) auditDenied(op string) {
	if r.audit == nil {
		return
	}
	r.audit("adapter.permission_denied", r.manifest.AdapterID, "DENIED", op)
}
