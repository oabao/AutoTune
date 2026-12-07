# Adapter 插件化注册中心 — P2 增量架构设计 + 任务分解

> 文档对象：`plugin-registry`（P2 增量 PRD：`docs/prd/plugin-registry-p2-prd.md`）
> 上游：P1 增量设计 `docs/design/plugin-registry-p1-design.md`；设计文档 `docs/archive/superseded/AdapterSDKAndExperimentWorker详细设计.md` §9/§13/§14
> 技术栈：Go 1.22（`internal/`）+ React/TS/Vite/AntD（`web/`），PostgreSQL（gorm）
> 状态：P2 落地设计（在 P0/P1 已交付代码之上做**增量**）

---

## 0. 一句话结论

在 P1「编译期内置插件 + 治理闭环」之上，新增一条**与内置插件完全对称的「外部插件」注册链路**：

- 外部插件 = **tar.gz 制品**（`manifest.json` + entrypoint + SHA256），平台解压到专用目录；
- 协议 = **HTTP JSON-RPC**（`POST /invoke`，`{method, context}` → `Result`），`remoteAdapter` 实现 `adapter.Adapter` 12 方法逐方法转发；
- 隔离 = **受限子进程**（专用目录 / 最小环境 / 仅 127.0.0.1 / rlimit / 低权限用户，尽力而为 + 降级可见），不引入真实容器运行时；
- 权限 = `permission_manifest`（12 方法白名单 + network/filesystem/shell/resource）**注册时静态校验 + 调用时运行时强制**，越权 100% 拒绝并写审计；
- 兼容性 = 复用 `adapter.ValidateCompatibility`，**静态不兼容（SDK 主版本 / OS / arch / 未声明 OS·arch）= 硬拒绝；动态失败（拉起 / 健康检查）= 标 `error` + 持久化 `error_reason`，可重试**。

**最关键架构决策**：外部插件加载机制整体放在**独立子包 `internal/adapter/remote`**，`internal/adapter` 核心包与 `internal/controlplane`（RSI Core）都**不 import** 它；唯一接线点是 `cmd/rsi-web/main.go`（composition root）。这是「领域扩展不成为 RSI Core 依赖」同一原则在「外部插件加载机制」上的复刻——机制本身可插拔，将来换 gRPC/OCI 只替换 remote 包，SDK 契约与注册中心不动。

---

## Part A：系统设计

### 1. 增量实现方案

#### 1.1 核心难题与解决路径

| # | 难题 | 解决路径 |
|---|---|---|
| 1 | `adapter.Manifest` 缺 `PermissionManifest` 字段（只存在于 `model.AdapterRegistry` / DTO） | 在核心包新增 `internal/adapter/permission.go`（类型 + 校验），`Manifest` 补 `*PermissionManifest` 字段 |
| 2 | `manifestToInfo`/`manifestToRegistry` 硬编码内置值 | 以 `m.PermissionManifest != nil` 为「外部」判别位，分支填充 `source/permissions/permission_manifest/artifact_uri` |
| 3 | 外部插件需实现 `Adapter` 接口却非进程内实例 | `remoteAdapter`（HTTP 转发代理）实现 12 方法，复用同一 `adapter.Registry`/`Resolve` |
| 4 | 兼容性门禁 + 失败分层落库 | 复用 `adapter.ValidateCompatibility`；新增 `compatibility_result`(JSONB) + `error_reason`(TEXT) 两列 |
| 5 | 受限子进程隔离（不引入容器运行时） | `Supervisor`：专用目录 + 最小环境 + 仅回环端口 + `rlimit`(Linux) + 低权限用户(Linux root 时)；macOS/非 root 降级为 best-effort |
| 6 | 权限强制位置 | 注册时静态校验（`remote/permission.go`）+ 调用时运行时校验（`remoteAdapter` 每个方法入口） |
| 7 | 外部插件「重启后不丢」且不破坏降级 | 内存 `adapterEntry` 扩 `artifact_uri/error_reason/compatibility`；启动由 `remote.Manager.ReloadPersisted` 重建实例 + 恢复状态 |

#### 1.2 对产品经理 5 条边界建议的「采纳 / 调整」决策

| # | PM 建议 | 决策 | 理由与细化 |
|---|---|---|---|
| 1 | 协议 = HTTP JSON-RPC（`POST /invoke`） | **采纳** | `go.mod` 无 grpc/OCI，`Context`/`Result` 已全 JSON-tag，12 方法同步短请求无流式 → 零新依赖、可 curl 调试、任意语言起 HTTP server 即可接入 |
| 2 | 隔离 = 受限子进程模拟 | **采纳 + 补「尽力而为 + 降级可见」** | 不引入容器运行时；Linux 用 rlimit + 低权限用户 + 专用目录 + 最小环境；macOS/非 root 无 namespace 时降级为 `best_effort`，隔离级别写入兼容性结果并在详情可见，**不因宿主能力不足而拒绝加载**（否则 macOS 开发环境无法端到端验证） |
| 3 | 制品 = tar.gz 本地路径 + manifest.json + entrypoint + SHA256 | **采纳** | `artifact_uri` 存受控本地路径 + 内容哈希，格式预留 `oci://`；不引入真实 OCI registry |
| 4 | 权限清单 = 12 方法白名单 + network + filesystem + shell + resource | **采纳 + 补 deny 平台兜底** | 平台强制合并 `deny` 最小集合 `{/etc, /root, /var/run/docker.sock, /proc, /sys}`，即使插件未声明 |
| 5 | 兼容性失败分层（静态拒绝 / 动态标 error） | **采纳** | 静态不兼容（SDK 主版本 / OS / arch / 未声明 OS·arch）→ 400 硬拒绝、不落库；动态失败（拉起 / 健康检查）→ `error` + `error_reason` 持久化、可重试 |

#### 1.3 关键分层决策：外部插件加载机制放在哪

- **`internal/adapter`（核心包）**：只放 **SDK 契约 + 内存注册中心**。新增 `permission.go` / `compatibility.go` 是因为「权限清单」「兼容性结果」本就属于 SDK 契约（§13.4 所需权限 / §10.3 兼容性），是所有 adapter（内置/外部）共享的稳定内核。**不放** HTTP 客户端 / 子进程 spawn。
- **`internal/adapter/remote`（新子包）**：外部插件加载机制（HTTP 客户端 + 子进程沙箱 + remoteAdapter + Manager 编排）。只 `import internal/adapter` + `internal/model` + `internal/store` + stdlib + `golang.org/x/sys`，**不 import 任何领域包，不 import controlplane**。
- **`internal/controlplane`（RSI Core）**：治理层（`AdapterService` + DTO + 持久化），**不 import `remote`**，延续「controlplane 编译期不依赖领域/机制包」铁律。
- **`cmd/rsi-web/main.go`（composition root）**：唯一接线 `remote.Manager`，注册/重试/启动 reload 都在这里编排。

依赖方向（无环）：

```mermaid
graph LR
    adapter[internal/adapter 核心] --> model[internal/model]
    remote[internal/adapter/remote] --> adapter
    remote --> model
    remote --> store[internal/store]
    cp[internal/controlplane] --> adapter
    cp --> model
    cp --> store
    main[cmd/rsi-web/main.go] --> cp
    main --> remote
    main --> adapter
    bootstrap[internal/adapter/bootstrap] --> adapter
```

#### 1.4 外部插件 HTTP 线协议契约

**端点**：`POST http://127.0.0.1:<port>/invoke`
**就绪探测**：`GET http://127.0.0.1:<port>/healthz` → `200 {"ok":true}`（独立于业务方法 `health_check`）
**鉴权**：`Authorization: Bearer <RSI_PLUGIN_TOKEN>`（随机 token 注入环境变量，回环 + token 双保险）

**请求**（`{method, context}`，`apply_configuration` 的 `configuration` 合并进 `context.configuration`）：

```json
{
  "method": "discover",
  "request_id": "req-8f3a1c",
  "context": {
    "program_id": "go-demo",
    "work_dir": "/workspace",
    "environment": {},
    "configuration": {}
  }
}
```

`method` 取值 ∈ 12 方法名（snake_case）：`describe` / `discover` / `validate_environment` / `inspect` / `discover_parameters` / `apply_configuration` / `start` / `stop` / `health_check` / `collect_metrics` / `benchmark` / `validate_correctness`。

**响应**（`200` + 完整 `adapter.Result` JSON）：

```json
{ "status": "SUCCESS", "process_id": 0, "health": "", "metrics": {}, "parameters": [], "data": {}, "job_id": "", "error": "" }
```

**错误语义**：
- `200` + `Result.status=FAILED` = 业务逻辑失败（方法已执行，返回结构化失败）→ `remoteAdapter` 返回 `(result, nil)`；
- 非 `200` / 连接失败 / 超时 = 传输/协议失败 → `remoteAdapter` 返回 `(nil, err)`，由上层记 `error_reason`。

**超时 / 重试 / 幂等**：
- 单次调用超时 = `resource_limits.timeout_seconds`（默认 300s），经 `http.Client.Timeout` 生效；
- **平台不自动重试**（幂等由插件保证；`ApplyConfiguration` 已在 SDK 要求幂等）；
- `request_id` 仅用于关联日志/审计，不做平台侧去重。

**端口 / 发现**：**平台分配**。`Manager` 取 `127.0.0.1` 空闲端口，经 `RSI_PLUGIN_PORT` / `RSI_PLUGIN_TOKEN` 注入子进程环境，插件不自报端口（避免冲突与信任问题）。

#### 1.5 制品格式与加载流程

制品 = `tar.gz`，内含：

```
plugin-v1.0.0.tar.gz
├── manifest.json      # ExternalManifest（能力 + 权限 + 兼容性 + entrypoint + 可选 checksum + capability_schemas）
├── bin/plugin         # entrypoint（可执行）
└── ...（插件自带的其它资源）
```

平台流程：上传/指定 `artifact_uri` → 解压到 `.rsi/plugins/<adapter_id>/<version>/` → 校验 `manifest.json` 存在且合法、entrypoint 存在且可执行、SHA256 匹配（若 `manifest.checksum` 声明）→ 静态校验（权限 + 兼容性）→ 落库 → spawn → healthz → 注册。

#### 1.6 权限强制位置

1. **注册时（静态）** `remote.ValidatePermissionManifest`：
   - 未知 key 拒绝（strict schema）；
   - `allowed_operations` 取值 ⊆ 12 方法集合、非空；
   - `network_access` ∈ `{none, localhost, allowlist}`；`allowlist` 必须非空 `allowed_hosts`；
   - `filesystem`：`read_only ∩ read_write ∩ deny = ∅`（路径冲突拒绝）；`deny` 合并平台兜底最小集合；
   - `resource_limits`：`memory_mb>0`、`cpu_cores>0`、`timeout_seconds>0` 且上限有界。
2. **调用时（运行时）** `remoteAdapter.invoke` 每次方法调用前 `perm.Allows(op)`：
   - 越权 → **不转发**，返回 `Result{Status: FAILED, Error: "permission denied: operation not allowed"}` + 审计 `adapter.permission_denied`（含 adapter_id / operation / 时间）。
   - `describe` 恒放行（`Describe()` 本地返回 manifest，不转发）。

网络/文件系统/shell 由隔离层按清单尽力执行（§1.7），不属于协议层。

#### 1.7 受限子进程隔离的具体实现

- **专用目录**：`.rsi/plugins/<adapter_id>/<version>/` 为 `cmd.Dir`；`read_only/read_write/deny` 路径清单写入环境变量 `RSI_PLUGIN_FS_RO` / `RSI_PLUGIN_FS_RW` / `RSI_PLUGIN_FS_DENY`（插件侧自约束），平台侧在转发前校验 `context.WorkDir` 等路径不落 `deny`（belt-and-suspenders）。
- **最小环境**：清空宿主环境，仅保留 `PATH / HOME / TMPDIR / LANG / RSI_PLUGIN_*` 白名单；`network_access=none` 时剥离 `HTTP_PROXY/HTTPS_PROXY/ALL_PROXY/NO_PROXY`。
- **禁外网（尽力而为）**：进程只被注入 `127.0.0.1` 监听端口；`allowed_hosts` 经 `RSI_PLUGIN_ALLOWED_HOSTS` 注入由插件自约束；宿主级出网阻断（iptables/firewall）不在本期（P2 后续）。
- **资源限制**：Linux 用 `unix.Prlimit`（`RLIMIT_AS`←memory_mb、`RLIMIT_NPROC`、`RLIMIT_NOFILE`）；CPU 核数经 `GOMAXPROCS` 类环境 + `RSI_PLUGIN_CPU_CORES` 告知（不强制 cgroup，需 root）；macOS/Windows 走 `sandbox_other.go` 降级（仅 `Setrlimit` 尽力）。
- **低权限用户**：Linux 且进程为 root 时用 `SysProcAttr.Credential` 切到 `nobody`（或配置 uid/gid）；否则同用户运行并标记 best-effort。
- **隔离级别**：`process_sandbox`（Linux root + uid 切换 + rlimit 全部生效）vs `best_effort`（其余宿主），写入 `CompatibilityResult.IsolationLevel`，前端可见。
- **回滚**：spawn 失败 / healthz 超时 → `Supervisor.Stop()`（若已拉起）+ 置 `error` + 持久化 `error_reason`，不影响其它已注册插件。

#### 1.8 兼容性门禁接线 + 失败分层落库

- 常量：新增 `adapter.CurrentSDKVersion = "1.0"`（与 6 个内置插件 `SDKVersion:"1.0"` 对齐）。
- `runtime = adapter.RuntimeInfo{OS: runtime.GOOS, Architecture: runtime.GOARCH, SDKVersion: adapter.CurrentSDKVersion}`。
- 注册时强制 `adapter.ValidateCompatibility(m, runtime)`，另加一条「外部插件必须声明 OS/arch」前置检查（`len(SupportedOS)==0 || len(SupportedArchitectures)==0` → 400）。
- 结果持久化为 `CompatibilityResult` JSONB（逐项 sdk/os/arch + 校验时间 + isolation_level + error），运行时镜像进 `adapterEntry.compatibility`。
- 失败分层：

| 失败 | 时机 | 处理 | 前端 |
|---|---|---|---|
| SDK 主版本不匹配 | 注册时 | 400，不落库 | 表单顶部 |
| OS / arch 不匹配（已声明） | 注册时 | 400，不落库 | 表单顶部 |
| 未声明 OS / arch | 注册时 | 400，不落库 | 表单顶部 |
| 制品缺失 manifest.json / entrypoint 不可执行 / SHA256 不符 | 注册时 | 400，不落库 | 表单顶部 |
| 进程拉起失败 / healthz 超时 / 运行期越权或崩溃 | 加载时 | `error` + `error_reason`，可重试 | 列表红点 + 详情 |

---

### 2. 文件列表（相对路径）

#### 新增文件（后端）

| 文件 | 职责 |
|---|---|
| `internal/adapter/permission.go` | `PermissionManifest` / `FilesystemPermissions` / `ResourceLimits` / `NetworkAccess` 类型 + 12 方法操作常量 + `Allows(op)` |
| `internal/adapter/compatibility.go` | `CompatibilityResult` 结构 + `CurrentSDKVersion` + `IsolationLevel` 常量 + `BuildCompatibilityResult(m, rt)` |
| `internal/adapter/remote/external_manifest.go` | `ExternalManifest`（manifest.json 磁盘 schema）+ `CapabilitySchema` + `ToAdapterManifest()` |
| `internal/adapter/remote/permission.go` | 注册时静态校验（strict schema / 12 方法集合 / 路径冲突 / deny 兜底合并 / 资源上限） |
| `internal/adapter/remote/artifact.go` | tar.gz 解压 + SHA256 校验 + entrypoint 可执行校验 + 专用目录管理 |
| `internal/adapter/remote/client.go` | HTTP JSON-RPC 客户端（`Invoke(method, ctx)` + `Healthz()`） |
| `internal/adapter/remote/remote_adapter.go` | `RemoteAdapter` 实现 `adapter.Adapter`（权限强制 + 转发） |
| `internal/adapter/remote/process.go` | `Supervisor`（spawn 受限子进程 / 最小环境 / WaitReady / Stop） |
| `internal/adapter/remote/sandbox_linux.go` | Linux 资源限制 + 低权限用户（`//go:build linux`） |
| `internal/adapter/remote/sandbox_other.go` | 非 Linux 降级实现（`//go:build !linux`） |
| `internal/adapter/remote/manager.go` | `Manager`（Register / Retry / ReloadPersisted / Stop / IsManaged 编排 + 落库） |
| `internal/adapter/remote/manager_test.go` | 权限静态校验 / 兼容门禁 / remoteAdapter 越权拦截 / 制品解压单测 |
| `internal/controlplane/adapter_registration.go` | 注册/上传 DTO（`RegisterAdapterRequest` / `RegisterPreview` / `UploadResult`）+ 错误哨兵（不 import remote） |

#### 新增文件（演示外部插件）

| 文件 | 职责 |
|---|---|
| `examples/remote-plugin-demo/manifest.json` | 外部插件能力 + 权限 + 兼容性声明（demo） |
| `examples/remote-plugin-demo/plugin.py` | Python HTTP 插件（实现 discover/inspect/health_check） |
| `examples/remote-plugin-demo/build.sh` | 打包 tar.gz（含 entrypoint + SHA256 打印） |

#### 修改文件（后端）

| 文件 | 变更点 |
|---|---|
| `internal/adapter/manifest.go` | `Manifest` 补 `PermissionManifest *PermissionManifest` 字段 |
| `internal/adapter/registry.go` | `adapterEntry` 扩 `artifactURI/errorReason/compatibility` + `SetArtifactURI`/`ArtifactURI`/`SetErrorReason`/`ErrorReason`/`SetCompatibility`/`Compatibility` |
| `internal/model/adapter_registry.go` | `AdapterRegistry` 补 `ErrorReason`(TEXT) + `CompatibilityResult`(JSONB) 两字段 |
| `internal/store/repository.go` | `UpdateAdapterRuntimeState` + `ListAdapterRegistries`；`UpsertAdapterRegistry` DoUpdates 列表补 `error_reason/compatibility_result` |
| `internal/controlplane/adapter_service.go` | `AdapterInfo` DTO 扩 `source/artifact_uri/error_reason/compatibility`；`manifestToInfo`/`manifestToRegistry` 按「内置/外部」分支填充 |
| `cmd/rsi-web/main.go` | wire `remote.Manager`；启动 `ReloadPersisted`；新增 `POST /adapters`、`POST /adapters/upload`；enable/disable 对「外部」分支处理 |

> `internal/store/db.go` 无需改：`allModels` 已含 `AdapterRegistry`，`AutoMigrate` 自动加两列；`ResetDB` 已 TRUNCATE `adapter_registry`。
> `internal/rbac/rbac.go` 无需新增权限点：外部插件注册复用 `rbac.ActionManageAdapters`。

#### 修改文件（前端）

| 文件 | 变更点 |
|---|---|
| `web/src/api/types.ts` | `AdapterInfo` 扩 `source/artifact_uri/error_reason/compatibility` + 注册/上传/预览类型 |
| `web/src/api/client.ts` | `registerAdapter` + `uploadAdapterArtifact` |
| `web/src/pages/governance/PluginRegistryPage.tsx` | 「注册插件」抽屉表单（上传/预览/提交）+ 详情抽屉扩「制品/权限清单/兼容性」三区块 + `error` 状态红点 Tooltip + 「启用（重试）」 |

---

### 3. 数据结构与接口签名

#### 3.1 核心包 `internal/adapter`

```go
// ---------- internal/adapter/permission.go（新增） ----------
type NetworkAccess string

const (
    NetworkNone      NetworkAccess = "none"
    NetworkLocalhost NetworkAccess = "localhost"
    NetworkAllowlist NetworkAccess = "allowlist"
)

// 12 方法操作键（allowed_operations 白名单取值集合）。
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

var AllOperations = []string{
    OpDescribe, OpDiscover, OpValidateEnvironment, OpInspect, OpDiscoverParameters,
    OpApplyConfiguration, OpStart, OpStop, OpHealthCheck, OpCollectMetrics,
    OpBenchmark, OpValidateCorrectness,
}

type FilesystemPermissions struct {
    ReadOnly  []string `json:"read_only,omitempty"`
    ReadWrite []string `json:"read_write,omitempty"`
    Deny      []string `json:"deny,omitempty"`
}

type ResourceLimits struct {
    MemoryMB       int `json:"memory_mb,omitempty"`
    CPUCores       int `json:"cpu_cores,omitempty"`
    TimeoutSeconds int `json:"timeout_seconds,omitempty"`
}

type PermissionManifest struct {
    AllowedOperations []string              `json:"allowed_operations"`
    NetworkAccess     NetworkAccess         `json:"network_access,omitempty"`
    AllowedHosts      []string              `json:"allowed_hosts,omitempty"`
    Filesystem        FilesystemPermissions `json:"filesystem,omitempty"`
    AllowShell        bool                  `json:"allow_shell,omitempty"`
    ResourceLimits    ResourceLimits        `json:"resource_limits,omitempty"`
}

// Allows 判断是否允许调用某方法（describe 恒放行，其余按白名单）。
func (p *PermissionManifest) Allows(op string) bool

// ---------- internal/adapter/compatibility.go（新增） ----------
const CurrentSDKVersion = "1.0"

const (
    IsolationProcessSandbox = "process_sandbox"
    IsolationBestEffort     = "best_effort"
)

type CompatibilityResult struct {
    SDKCompatible     bool      `json:"sdk_compatible"`
    OSCompatible      bool      `json:"os_compatible"`
    ArchCompatible    bool      `json:"arch_compatible"`
    SDKVersion        string    `json:"sdk_version"`
    RuntimeSDKVersion string    `json:"runtime_sdk_version"`
    OS                string    `json:"os"`
    Architecture      string    `json:"architecture"`
    IsolationLevel    string    `json:"isolation_level"`
    CheckedAt         time.Time `json:"checked_at"`
    Error             string    `json:"error,omitempty"`
}

// BuildCompatibilityResult 对已通过 ValidateCompatibility 的 manifest 生成结果快照。
func BuildCompatibilityResult(m *Manifest, rt RuntimeInfo, isolation string) *CompatibilityResult

// ---------- internal/adapter/manifest.go（修改） ----------
type Manifest struct {
    // ...（既有字段不变）...
    // PermissionManifest 是外部插件权限清单；内置插件恒为 nil（P2）。
    PermissionManifest *PermissionManifest `json:"permission_manifest,omitempty"`
}

// ---------- internal/adapter/registry.go（修改） ----------
type adapterEntry struct {
    manifest      *Manifest
    adapter       Adapter
    status        AdapterStatus
    // P2 运行时治理元数据（内置插件均为零值）。
    artifactURI   string
    errorReason   string
    compatibility *CompatibilityResult
}

func (r *Registry) SetArtifactURI(id, uri string) error
func (r *Registry) ArtifactURI(id string) string
func (r *Registry) SetErrorReason(id, reason string) error
func (r *Registry) ErrorReason(id string) string
func (r *Registry) SetCompatibility(id string, c *CompatibilityResult) error
func (r *Registry) Compatibility(id string) *CompatibilityResult
```

#### 3.2 外部插件机制包 `internal/adapter/remote`

```go
// ---------- external_manifest.go（新增） ----------
// ExternalManifest 是制品内 manifest.json 的磁盘 schema（比 adapter.Manifest 多 entrypoint/checksum/capability_schemas）。
type ExternalManifest struct {
    AdapterID             string                       `json:"adapter_id"`
    Name                  string                       `json:"name,omitempty"`
    Type                  string                       `json:"type"`
    Version               string                       `json:"version"`
    SDKVersion            string                       `json:"sdk_version"`
    Language              string                       `json:"language,omitempty"`
    CapabilityLevel       string                       `json:"capability_level,omitempty"`
    Capabilities          []string                     `json:"capabilities"`
    SupportedProgramTypes []string                     `json:"supported_program_types,omitempty"`
    SupportedLanguages    []string                     `json:"supported_languages,omitempty"`
    DomainOperations      []adapter.DomainOperation    `json:"domain_operations,omitempty"`
    ParameterSchemas      []adapter.ParameterSchema    `json:"parameter_schemas,omitempty"`
    MetricSchemas         []adapter.MetricSchema       `json:"metric_schemas,omitempty"`
    RuntimeRequirements   adapter.RuntimeRequirements   `json:"runtime_requirements,omitempty"`
    PermissionManifest    adapter.PermissionManifest   `json:"permission_manifest"`
    Entrypoint            string                       `json:"entrypoint"`
    Checksum              string                       `json:"checksum,omitempty"`
    CapabilitySchemas     []CapabilitySchema           `json:"capability_schemas,omitempty"`
}

type CapabilitySchema struct {
    CapabilityName    string                 `json:"capability_name"`
    InputSchema       map[string]interface{} `json:"input_schema,omitempty"`
    OutputSchema      map[string]interface{} `json:"output_schema,omitempty"`
    SupportedVersions []string               `json:"supported_versions,omitempty"`
    Constraints       map[string]interface{} `json:"constraints,omitempty"`
}

func (em *ExternalManifest) ToAdapterManifest() *adapter.Manifest

// ---------- permission.go（新增） ----------
// ValidatePermissionManifest 静态校验并合并平台 deny 兜底。
func ValidatePermissionManifest(pm *adapter.PermissionManifest) error

// 平台强制兜底 deny 集合（即使插件未声明也合并）。
var MandatoryDenyPaths = []string{"/etc", "/root", "/var/run/docker.sock", "/proc", "/sys"}

// ---------- artifact.go（新增） ----------
func LoadArtifact(artifactURI, destDir string) (*ExternalManifest, string, error)
// 返回 (manifest, sha256, error)。解压 tar.gz → 校验 manifest.json/entrypoint/SHA256。

// ---------- client.go（新增） ----------
type HTTPClient struct {
    baseURL string
    token   string
    client  *http.Client
}
func NewHTTPClient(port int, token string, timeout time.Duration) *HTTPClient
func (c *HTTPClient) Invoke(method string, ctx *adapter.Context) (*adapter.Result, error)
func (c *HTTPClient) Healthz() error

// ---------- remote_adapter.go（新增） ----------
type AuditFunc func(action, resource, result, detail string)

type RemoteAdapter struct {
    manifest *adapter.Manifest
    perm     *adapter.PermissionManifest
    client   *HTTPClient
    audit    AuditFunc
}
func NewRemoteAdapter(m *adapter.Manifest, pm *adapter.PermissionManifest, c *HTTPClient, audit AuditFunc) *RemoteAdapter
func (r *RemoteAdapter) Describe() *Manifest { return r.manifest }
func (r *RemoteAdapter) Discover(ctx *Context) (*Result, error) { return r.invoke(adapter.OpDiscover, ctx, nil) }
func (r *RemoteAdapter) ValidateEnvironment(ctx *Context) (*Result, error)
func (r *RemoteAdapter) Inspect(ctx *Context) (*Result, error)
func (r *RemoteAdapter) DiscoverParameters(ctx *Context) (*Result, error)
func (r *RemoteAdapter) ApplyConfiguration(ctx *Context, cfg map[string]interface{}) (*Result, error)
func (r *RemoteAdapter) Start(ctx *Context) (*Result, error)
func (r *RemoteAdapter) Stop(ctx *Context) (*Result, error)
func (r *RemoteAdapter) HealthCheck(ctx *Context) (*Result, error)
func (r *RemoteAdapter) CollectMetrics(ctx *Context) (*Result, error)
func (r *RemoteAdapter) Benchmark(ctx *Context) (*Result, error)
func (r *RemoteAdapter) ValidateCorrectness(ctx *Context) (*Result, error)
// invoke：perm.Allows(op) 越权 → 返回 FAILED + 审计；否则 HTTP 转发。

// ---------- process.go（新增） ----------
type Supervisor struct {
    adapterID string
    workDir   string
    port      int
    token     string
    cmd       *exec.Cmd
}
func StartProcess(adapterID, workDir, entrypoint string, pm adapter.PermissionManifest) (*Supervisor, error)
func (s *Supervisor) WaitReady(timeout time.Duration) error // 轮询 GET /healthz
func (s *Supervisor) Stop() error

// ---------- manager.go（新增） ----------
type ManagerConfig struct {
    ArtifactsDir string               // .rsi/plugins
    Runtime      adapter.RuntimeInfo  // 宿主 OS/arch/SDKVersion
    Audit        AuditFunc
    HTTPTimeout  time.Duration
}

type Manager struct {
    cfg   ManagerConfig
    repo  *store.Repository
    mu    sync.Mutex
    procs map[string]*Supervisor // adapter_id → 运行中进程
}

func NewManager(cfg ManagerConfig, repo *store.Repository) *Manager
// Register：解压→静态校验(权限+兼容)→落库→register→spawn→healthz→置状态/error。静态失败返回 error（400），动态失败返回 (manifest, dynamicError) 且已置 error。
func (m *Manager) Register(areg *adapter.Registry, spec RegisterSpec) (*adapter.Manifest, error)
// Retry：对 error/disabled 外部插件重新 spawn + healthz + 重算兼容性。
func (m *Manager) Retry(areg *adapter.Registry, adapterID string) error
// ReloadPersisted：启动时从 DB 重建外部插件实例 + 恢复状态。
func (m *Manager) ReloadPersisted(areg *adapter.Registry) error
// Stop：停用外部插件时终止子进程。
func (m *Manager) Stop(adapterID string) error
func (m *Manager) IsManaged(adapterID string) bool
func (m *Manager) StopAll()

type RegisterSpec struct {
    AdapterID   string
    ArtifactURI string
    Status      adapter.AdapterStatus // 初值 enabled
}
```

#### 3.3 治理层 `internal/controlplane`（DTO 增量）

```go
// ---------- adapter_registration.go（新增，纯 DTO，不 import remote） ----------
type RegisterAdapterRequest struct {
    AdapterID   string `json:"adapter_id" binding:"required"`
    ArtifactURI string `json:"artifact_uri" binding:"required"`
}

type UploadResult struct {
    ArtifactURI string `json:"artifact_uri"`
    SHA256      string `json:"sha256"`
    SizeBytes   int64  `json:"size_bytes"`
}

type RegisterPreview struct {
    AdapterID           string                      `json:"adapter_id"`
    Name                string                      `json:"name"`
    Type                string                      `json:"type"`
    Version             string                      `json:"version"`
    SDKVersion          string                      `json:"sdk_version"`
    Language            string                      `json:"language"`
    CapabilityLevel     string                      `json:"capability_level"`
    Capabilities        []string                    `json:"capabilities"`
    SupportedLanguages  []string                    `json:"supported_languages"`
    RuntimeRequirements adapter.RuntimeRequirements `json:"runtime_requirements"`
    PermissionManifest  adapter.PermissionManifest  `json:"permission_manifest"`
    Entrypoint          string                      `json:"entrypoint"`
}

// ---------- adapter_service.go（修改） ----------
type AdapterInfo struct {
    // ...（既有字段不变）...
    Source          string                      `json:"source"`            // "builtin" | "external"
    ArtifactURI     string                      `json:"artifact_uri,omitempty"`
    ErrorReason     string                      `json:"error_reason,omitempty"`
    Compatibility   *adapter.CompatibilityResult `json:"compatibility,omitempty"`
    Permissions     string                      `json:"permissions"`      // 内置"内置（无隔离）"/外部"外部（受限子进程）"
    PermissionManifest map[string]interface{}   `json:"permission_manifest,omitempty"`
}
```

`manifestToInfo` / `manifestToRegistry` 分支逻辑（判别位 `m.PermissionManifest != nil`）：

```go
func manifestToInfo(m *adapter.Manifest, status adapter.AdapterStatus, e adapterEntryView) AdapterInfo {
    external := m.PermissionManifest != nil
    info := AdapterInfo{ /* ...公共字段... */ Status: string(status) }
    if external {
        info.Source = "external"
        info.Permissions = "外部（受限子进程）"
        info.PermissionManifest = permissionToMap(m.PermissionManifest)
        info.ArtifactURI = e.artifactURI
    } else {
        info.Source = "builtin"
        info.Permissions = "内置（无隔离）"
    }
    info.ErrorReason = e.errorReason
    info.Compatibility = e.compatibility
    return info
}

func manifestToRegistry(m *adapter.Manifest, uri string, errorReason string, compat map[string]interface{}) *model.AdapterRegistry
// 内置：uri=""、PermissionManifest=nil；外部：uri/PermissionManifest/compat/error_reason 填充。
```

#### 3.4 数据层 `internal/model` / `internal/store`

```go
// ---------- internal/model/adapter_registry.go（修改） ----------
type AdapterRegistry struct {
    // ...（既有字段不变）...
    ErrorReason         string                 `gorm:"type:text" json:"error_reason"`                 // P2 新增
    CompatibilityResult map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"compatibility_result"` // P2 新增
}

// ---------- internal/store/repository.go（修改） ----------
// UpdateAdapterRuntimeState 更新 status + error_reason + compatibility_result。
func (r *Repository) UpdateAdapterRuntimeState(id, status, errorReason string, compat map[string]interface{}) error
// ListAdapterRegistries 返回全量行（启动 ReloadPersisted 用）。
func (r *Repository) ListAdapterRegistries() ([]model.AdapterRegistry, error)
// UpsertAdapterRegistry 的 DoUpdates 列追加 "error_reason", "compatibility_result"。
```

---

### 4. 程序调用流程

#### 4.1 注册外部插件（校验 → 落库 → 拉起 → health check → 调用转发 → 越权拦截）

```mermaid
sequenceDiagram
    autonumber
    participant FE as 前端注册表单
    participant H as main.go handler
    participant M as remote.Manager
    participant ART as remote.artifact
    participant PM as remote.permission
    participant CP as adapter.ValidateCompatibility
    participant AR as adapter.Registry
    participant REPO as store.Repository
    participant DB as PostgreSQL
    participant SUP as Supervisor
    participant PLG as 外部插件进程(HTTP)
    participant RA as RemoteAdapter
    participant AUD as adminSvc.Audit

    FE->>H: POST /api/v1/adapters {adapter_id, artifact_uri}
    H->>H: RequireAuth + RequirePermission(manage_adapters)
    H->>M: Register(areg, {adapter_id, artifact_uri})

    M->>ART: LoadArtifact(artifact_uri, .rsi/plugins/<id>/<ver>)
    ART-->>M: ExternalManifest + sha256（缺失 manifest.json/entrypoint 不可执行/SHA256 不符 → 400，不落库）

    M->>PM: ValidatePermissionManifest(pm)（静态：未知 key/非法操作名/路径冲突/资源非法 → 400）
    M->>M: ToAdapterManifest()
    M->>CP: ValidateCompatibility(m, runtime)
    alt SDK 主版本 / OS / arch 不匹配，或未声明 OS·arch
        CP-->>M: error → 400（硬拒绝，不落库）
    else 静态通过
        M->>M: BuildCompatibilityResult(m, runtime, isolation)
        M->>REPO: UpsertAdapterRegistry(row){artifact_uri, permission_manifest, compatibility_result}
        REPO->>DB: INSERT ... ON CONFLICT(id) DO UPDATE（元数据列）
        loop 每个 capability_schema
            M->>REPO: UpsertAdapterCapability(input/output/supported_versions/constraints)
        end
        M->>AR: Register(RemoteAdapter)（内存，status=enabled）
        M->>SUP: StartProcess(entrypoint, port, token, resource_limits)
        SUP->>PLG: spawn（专用目录 + 最小环境 + 仅 127.0.0.1 + rlimit）
        M->>SUP: WaitReady(10s) → GET /healthz
        alt 拉起失败 / healthz 超时
            M->>REPO: UpdateAdapterRuntimeState(id, "error", reason, compat)
            M->>AR: SetStatus(error) + SetErrorReason(reason)
            M-->>H: 201 {status:"error", error_reason}
        else 就绪
            M->>REPO: UpdateAdapterRuntimeState(id, "enabled", "", compat)
            M-->>H: 201 {adapter_id, status:"enabled"}
        end
    end
    H->>H: reg.InvalidateResolutions()
    H-->>FE: 201 结果（成功关抽屉刷新；error 高亮行）

    Note over AR,RA: 之后 Resolve 命中该外部插件，调用其方法
    AR->>RA: Discover(ctx)
    RA->>RA: perm.Allows("discover")?
    alt 未授权
        RA->>AUD: Audit("system","adapter.permission_denied",id,"DENIED",op)
        RA-->>AR: Result{Status:FAILED, Error:"permission denied: operation not allowed"}（不转发）
    else 已授权
        RA->>PLG: POST /invoke {method:"discover", context}
        PLG-->>RA: Result{Status:SUCCESS, ...}
        RA-->>AR: Result
    end
```

#### 4.2 启动 ReloadPersisted（外部插件跨重启恢复）

```mermaid
sequenceDiagram
    autonumber
    participant M as main.go
    participant B as bootstrap
    participant AS as AdapterService
    participant RM as remote.Manager
    participant AR as adapter.Registry
    participant REPO as store.Repository

    M->>B: Builtins() 注册 6 个内置 Adapter
    M->>AS: SyncFromRegistry()（仅内置：upsert 元数据 + 恢复内置 status）
    M->>RM: ReloadPersisted(areg)
    RM->>REPO: ListAdapterRegistries()
    REPO-->>RM: rows（含 artifact_uri != "" 的外部行）
    loop 每个外部行
        RM->>RM: 由行重建 Manifest + PermissionManifest + compat
        RM->>RM: StartProcess + WaitReady
        alt 就绪
            RM->>AR: Register(RemoteAdapter, status=row.Status)
        else 失败
            RM->>AR: Register(RemoteAdapter, status=error) + SetErrorReason
            RM->>REPO: UpdateAdapterRuntimeState(id,"error",reason,compat)
        end
    end
```

#### 4.3 外部插件「启用（重试）」与「停用」

```mermaid
sequenceDiagram
    autonumber
    participant FE as 前端
    participant H as main.go handler
    participant RM as remote.Manager
    participant AS as AdapterService
    participant AR as adapter.Registry

    FE->>H: POST /adapters/:id/enable（外部 error 插件）
    H->>H: RequirePermission(manage_adapters)
    alt remote.Manager.IsManaged(id)（外部）
        H->>RM: Retry(areg, id)（重新 spawn + healthz + 重算 compat）
        RM-->>H: nil 或 error
    else 内置
        H->>AS: SetStatus(id, enabled)（P1 逻辑）
    end
    H->>H: InvalidateResolutions() + Audit("adapter.enable")

    FE->>H: POST /adapters/:id/disable（外部）
    alt 外部
        H->>RM: Stop(id)（终止子进程）
        H->>AS: SetStatus(id, disabled)（落库 + 内存）
    else 内置
        H->>AS: SetStatus(id, disabled)
    end
```

---

## Part B：任务分解

### 6. Required Packages（依赖包）

```
后端（无新增第三方模块下载）：
- golang.org/x/sys v0.20.0（已作为间接依赖存在，本次提升为直接依赖；用于 unix.Prlimit 资源限制）
- 标准库：archive/tar, compress/gzip, crypto/sha256, encoding/json, net/http, os/exec, syscall, runtime, sync, errors
- 复用既有：github.com/gin-gonic/gin、gorm.io/gorm + postgres driver

前端（web/，无新增包）：
- 复用 antd（Upload/Form/Drawer/Tag/Tooltip）、@tanstack/react-query、react-router-dom
```

### 7. Task List（有序，含依赖与验收点）

#### T01 — 契约与数据层：权限/兼容性类型 + Manifest 补字段 + DB 两列 + 仓储（基础设施）

- **Source Files**：
  - `internal/adapter/permission.go`（新增：`PermissionManifest` + 12 操作常量 + `Allows`）
  - `internal/adapter/compatibility.go`（新增：`CompatibilityResult` + `CurrentSDKVersion` + `BuildCompatibilityResult`）
  - `internal/adapter/manifest.go`（改：`Manifest.PermissionManifest`）
  - `internal/adapter/registry.go`（改：`adapterEntry` 扩 3 个运行时字段 + setter/getter）
  - `internal/model/adapter_registry.go`（改：`ErrorReason`/`CompatibilityResult` 两列）
  - `internal/store/repository.go`（改：`UpdateAdapterRuntimeState`/`ListAdapterRegistries` + upsert 列追加）
- **Dependencies**：无
- **Priority**：P0
- **验收点**：`go build ./... && go test ./internal/adapter/... ./internal/store/...` 通过；`Migrate` 后 `adapter_registry` 新增 `error_reason`/`compatibility_result` 两列；`PermissionManifest.Allows` 对 12 方法白名单判定正确（describe 恒放行）；`UpsertAdapterRegistry` 不覆盖 `status/created_at` 且能写入新两列。

#### T02 — 外部插件机制包 `internal/adapter/remote`：制品加载 + 权限静态校验 + HTTP 客户端 + remoteAdapter + 子进程沙箱 + Manager

- **Source Files**（全部新增）：
  - `internal/adapter/remote/external_manifest.go`、`permission.go`、`artifact.go`、`client.go`、`remote_adapter.go`、`process.go`、`sandbox_linux.go`、`sandbox_other.go`、`manager.go`、`manager_test.go`
- **Dependencies**：T01（使用 `adapter.PermissionManifest` / `CompatibilityResult`）
- **Priority**：P0
- **验收点**：单测覆盖——制品解压/SHA256 不符/entrypoint 不可执行拒绝；权限静态校验（未知 key/非法操作名/路径冲突/deny 兜底合并）；`remoteAdapter` 未授权方法返回 `permission denied` 且不触发 HTTP 转发（用 `httptest` 断言）；`Manager.Register` 用 `httptest` 模拟插件进程走通 happy path；`sandbox_linux` 与 `sandbox_other` 均能编译。

#### T03 — 注册编排 + API 接线 + DTO：POST /adapters + upload + enable/disable 分支 + 兼容门禁 + 启动 Reload

- **Source Files**：
  - `internal/controlplane/adapter_registration.go`（新增：注册/上传/预览 DTO + 错误哨兵）
  - `internal/controlplane/adapter_service.go`（改：`AdapterInfo` DTO 扩字段 + `manifestToInfo`/`manifestToRegistry` 分支）
  - `cmd/rsi-web/main.go`（改：wire `remote.Manager` + `ReloadPersisted` + `POST /adapters` + `POST /adapters/upload` + enable/disable 外部分支）
- **Dependencies**：T01、T02
- **Priority**：P0
- **验收点**：`go build ./... && go test ./internal/controlplane/... ./internal/adapter/remote/...` 通过；`POST /adapters` 注册 demo 外部插件 → 201 `enabled`；SDK/OS/arch 不匹配或未声明 → 400 且不落库；spawn 失败 → `error` + `error_reason` 持久化；`GET /adapters` 返回 `source/artifact_uri/compatibility/error_reason`；`POST /adapters/:id/enable` 对 error 外部插件走 `Retry` 重新拉起；`POST /adapters/:id/disable` 对外部插件终止子进程；6 内置插件 `source=builtin`、`permissions=内置（无隔离）`，行为回归不变。

#### T04 — 演示外部插件 + 端到端回归验证

- **Source Files**：
  - `examples/remote-plugin-demo/manifest.json`、`examples/remote-plugin-demo/plugin.py`、`examples/remote-plugin-demo/build.sh`
  - `internal/adapter/remote/e2e_test.go`（新增：端到端——注册 → Resolve 命中 → 越权拦截 → 重启 Reload）
- **Dependencies**：T03
- **Priority**：P1
- **验收点**：`build.sh` 产出合法 tar.gz（含 manifest.json/entrypoint/SHA256）；`POST /adapters` 注册成功且 `GET /api/v1/adapters` 可见；该插件被 `ResolveLanguage`/`ResolveDomainByID` 或 `ListByCapability` 按声明能力命中（不改 RSI Core switch）；构造 `allowed_operations:["discover","inspect"]` 插件，调用 `ApplyConfiguration` → `FAILED` + 审计；`go test ./...` 全量绿（6 程序行为回归不变）。

#### T05 — 前端：注册插件表单 + 详情抽屉扩展 + error 状态展示

- **Source Files**：
  - `web/src/api/types.ts`（改：`AdapterInfo` 扩字段 + 注册/上传/预览类型）
  - `web/src/api/client.ts`（改：`registerAdapter`/`uploadAdapterArtifact`）
  - `web/src/pages/governance/PluginRegistryPage.tsx`（改：注册抽屉 + 详情三区块 + error Tooltip + 重试）
- **Dependencies**：T03（API 契约确定）
- **Priority**：P1
- **验收点**：`cd web && npm run build` 通过；「注册插件」抽屉支持上传 tar.gz（展示文件名 + SHA256 + 大小）与填写 artifact_uri 二选一；提交失败在表单顶部展示兼容性错误详情；详情抽屉新增「制品 / 权限清单 / 兼容性状态」三区块；`error` 状态红点 + Tooltip 展示 `error_reason` + 「启用（重试）」；内置插件仍显示「内置（无隔离）」且无制品区块。

### 8. Shared Knowledge（跨文件约定）

```
- 外部插件判别位：Manifest.PermissionManifest != nil ⇔ 外部；内置恒为 nil。artifact_uri 仅外部非空。
- 依赖方向（无环）：adapter 核心 ← remote / controlplane；controlplane 不 import remote；唯一接线点 = cmd/rsi-web/main.go。
- 12 方法操作键（snake_case）为权限白名单唯一取值集合：describe/discover/validate_environment/inspect/
  discover_parameters/apply_configuration/start/stop/health_check/collect_metrics/benchmark/validate_correctness；
  describe 恒放行（Describe() 本地返回不转发），运行时校验覆盖其余 11 个转发方法。
- 线协议：POST /invoke {method, context} → Result；apply_configuration 的 configuration 合并进 context.configuration；
  GET /healthz 为就绪探测；端口平台分配，token 经 RSI_PLUGIN_TOKEN 注入；平台不自动重试（幂等由插件保证）。
- 兼容性：静态失败（SDK 主版本/OS/arch/未声明 OS·arch）= 400 硬拒绝不落库；动态失败（拉起/healthz）= error + error_reason 可重试。
- 隔离：deny 平台兜底合并 {/etc,/root,/var/run/docker.sock,/proc,/sys}；隔离级别 process_sandbox(linux+uid) / best_effort(其余) 落 CompatibilityResult.IsolationLevel。
- 状态持久化：状态/error_reason/compatibility 同时镜像内存(adapterEntry)与 DB；List/Get 只读内存保证 DB 不可用降级（P1 语义不变）。
- 缓存失效：外部插件注册/启停后必须 reg.InvalidateResolutions()（与 P1 一致）。
- 权限：注册/启停/重试复用 rbac.ActionManageAdapters；审计 action：adapter.register / adapter.enable / adapter.disable / adapter.permission_denied。
- manifest→row 映射有两处（字段对齐 §14，勿单边改动）：controlplane.manifestToRegistry（内置）与 remote（外部，自建 model.AdapterRegistry）。
- Adapter ID 约定不变：内置 6 个（go/python/cpp/java/starrocks/pulsar-adapter），外部插件 ID 由 manifest.json 声明、注册时唯一校验。
```

### 9. Task Dependency Graph

```mermaid
graph TD
    T01[T01 契约与数据层：权限/兼容类型+两列+仓储]
    T02[T02 remote 机制包：制品/权限/HTTP/沙箱/Manager]
    T03[T03 注册编排+API+DTO+兼容门禁接线]
    T04[T04 演示插件+端到端回归]
    T05[T05 前端注册表单+详情扩展]
    T01 --> T02
    T01 --> T03
    T02 --> T03
    T03 --> T04
    T03 --> T05
```

---

## 附：P2 待确认问题决策速查（6 问 + 5 边界，已拍板）

| 项 | 决策 |
|---|---|
| Q1 隔离边界 | 受限子进程模拟，不引入容器运行时；兜底「尽力而为 + 降级可见」，宿主能力不足不拒绝加载，隔离级别落库展示 |
| Q2 HTTP 契约 | 统一 `POST /invoke {method, context}`；configuration 并入 context；超时=timeout_seconds；不自动重试；端口平台分配 + token |
| Q3 权限粒度 | 12 方法粒度（不做参数/数据级）；deny 平台强制兜底 `{/etc,/root,/var/run/docker.sock,/proc,/sys}` |
| Q4 兼容性策略 | 认可分层：静态不兼容=400 硬拒绝；动态失败=error 可重试 |
| Q5 制品 | tar.gz 本地上传/受控路径 + SHA256，不引入 OCI registry；`oci://` 仅格式预留 |
| Q6 持久化 | 新增 `error_reason`(TEXT) + `compatibility_result`(JSONB) 两列，同步 AdapterInfo DTO，并镜像内存 registry 态 |
| 边界 1 协议 | 采纳 HTTP JSON-RPC |
| 边界 2 隔离 | 采纳受限子进程 + 降级可见 |
| 边界 3 制品 | 采纳 tar.gz + manifest.json + entrypoint + SHA256 |
| 边界 4 权限 | 采纳 12 方法白名单 + deny 兜底 |
| 边界 5 兼容分层 | 采纳静态拒绝 / 动态标 error |
