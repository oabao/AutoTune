# Adapter 插件化注册中心 — P1 增量架构设计 + 任务分解

> 文档对象：`plugin-registry`（P1 增量 PRD：`docs/prd/plugin-registry-p1-prd.md`）
> 上游：P0 架构 `docs/design/plugin-registry-design.md`；设计文档 `docs/archive/superseded/AdapterSDKAndExperimentWorker详细设计.md` §14
> 技术栈：Go 1.22（`internal/`）+ React/TS/Vite/AntD（`web/`），PostgreSQL（gorm）
> 状态：P1 落地设计（在 P0 已交付代码之上做**增量**）

---

## 0. 一句话结论

把 P0 的「只读内存注册中心」升级为「可观测 + 可持久化 + 可启停」的治理闭环：
- **内存 `adapter.Registry` 仍是唯一运行时事实源**（实例 + Manifest + 新增 runtime status）；
- **DB 只持久化「注册元数据快照 + status」**，启动时 `upsert 元数据`（不覆盖 status）+ `用 DB status 覆盖内存态`；
- **停用 = 硬停用**：从 `Resolve / ListBy* / ResolveLanguage / ResolveDomainByID` 立即排除，并**清空 `controlplane.Registry.resolutions` 缓存**；
- **`GET /api/v1/adapters` 切到统一数据源**（内存 manifest + 内存 status），新增 `POST /adapters/:id/enable|disable`。

---

## Part A：系统设计

### 1. 增量实现方案

#### 1.1 核心难题与解决路径

| # | 难题 | 解决路径 |
|---|---|---|
| 1 | **数据源脱节**：现有 `GET /api/v1/adapters` → `adminSvc.ListAdapters()` → 旧 `adapters` 表；`EnsureAdapter` 按 `reg.Programs()` 写 `adp_<programID>` 伪行（programID ≠ adapter_id） | 查询/控制统一切到 `adapter.Registry`（6 个真实 manifest）+ 新 `adapter_registry.status`；`EnsureAdapter` 启动写入移除 |
| 2 | **旧 `model.Adapter`/`adapters` 表与 §14 不一致** | 新建 `adapter_registry` + `adapter_capability` 两表；旧表**废弃不删**（兼容策略见 1.6） |
| 3 | **P0 无 status + Resolve 有缓存** | `adapterEntry` 加 `status`；`Resolve/ListBy*` 只命中 `enabled`；新增 `InvalidateResolutions()` 清缓存 |
| 4 | **内置 Adapter 是编译期 Go 实例，DB 无法重建** | 「实例编译期注册 + 状态持久化」模型（决策 D1） |
| 5 | **DB 不可用不能 500** | `List()` 只读内存（天然降级）；`enable/disable` 落库失败返回 503；`SyncFromRegistry` 跳过 |

#### 1.2 数据模型与映射（对齐 §14）

新建两个 Go struct（`internal/model/adapter_registry.go`），字段严格对齐 §14.1 / §14.2：

**§14.1 `adapter_registry` → `model.AdapterRegistry` → `Manifest` 映射**

| DB 列 | Go 字段 | 来源 `Manifest` |
|---|---|---|
| `id` | `ID`（主键） | `Manifest.AdapterID`（如 `go-adapter`） |
| `name` | `Name` | `Manifest.Name` |
| `type` | `Type` | `Manifest.Type`（generic/language/domain） |
| `version` | `Version` | `Manifest.Version` |
| `api_version` | `APIVersion` | `Manifest.SDKVersion` |
| `artifact_uri` | `ArtifactURI` | 内置留空（P2 OCI） |
| `capabilities` | `Capabilities []string`（JSONB） | `Manifest.Capabilities`（展示快照） |
| `supported_targets` | `SupportedTargets []string`（JSONB） | `Manifest.SupportedProgramTypes`（**命名不一致，显式映射**） |
| `supported_languages` | `SupportedLanguages []string`（JSONB） | `Manifest.SupportedLanguages` |
| `permission_manifest` | `PermissionManifest`（JSONB） | 内置 nil（P2 使用） |
| `status` | `Status`（**新增**） | DB 权威状态，启动覆盖内存态 |
| `created_at` / `updated_at` | `CreatedAt` / `UpdatedAt` | 落库时间 |

**§14.2 `adapter_capability` → `model.AdapterCapability`**

| DB 列 | Go 字段 | 来源 |
|---|---|---|
| `id` | `ID` | `newID("acp_")` |
| `adapter_id` | `AdapterID` | `Manifest.AdapterID` |
| `capability_name` | `CapabilityName` | 每个 `Manifest.Capabilities` 项 |
| `input_schema` / `output_schema` / `supported_versions` / `constraints` | 同名字段（JSONB） | **Manifest 未覆盖的增量字段，P1 内置为 nil** |

> **能力唯一源原则（决策 D4）**：`Manifest.Capabilities / DomainOperations` 是唯一能力事实源；`adapter_registry.capabilities` 仅是展示快照；`adapter_capability` 只落增量 Schema/约束，P1 内置插件按能力名 seed 一行、增量字段为 `nil`，P2 外部插件再补。

#### 1.3 状态机（`enabled / disabled / error`）

- 状态类型与常量定义在 **`internal/adapter/status.go`**（`adapter.AdapterStatus`），`model` 层只用字符串 + `default:enabled`，**避免 `model`→`adapter` 反向依赖**。
- `adapterEntry` 增加 `status AdapterStatus`，`Register` 时默认 `enabled`。
- 新增 `Registry.SetStatus(id, status) error`（校验合法性 + 存在性）与 `Registry.Status(id) (AdapterStatus, error)`。
- **语义分层**（关键，避免「查询层 vs 解析层」冲突）：
  - **底层访问**（返回全部，供展示/详情）：`Get` / `GetManifest` / `List` —— 不感知状态，仍返回被停用条目。
  - **解析层**（只命中可用）：`ListByLanguage` / `ListByCapability` / `ListByType` / `ResolveLanguage` / `ResolveDomainByID` —— 只取 `status == enabled`（`error` 预留，P1 同样视为不可解析，见 1.7）。
  - **治理层**（`AdapterService`）：返回全部并附带 `status`，前端据此渲染色点与启停按钮。
- **`error` 语义**：本期内置插件默认 `enabled`，`error` 仅预留（由未来「注册/兼容性校验失败」写入）；HTTP 只暴露 enable/disable，不暴露 set error。

#### 1.4 Resolve 缓存失效（P0 `resolutions` map）

- `controlplane.Registry` 新增 `InvalidateResolutions()`：加 `resolveMu` 锁后 `r.resolutions = make(map[string]*Resolution)`。
- 一个 Adapter 状态变化会同时影响多个程序（如停用 `cpp-adapter` 影响 `cpp-demo` 与 `starrocks`），且 map 极小（≤6 项），**全量清空**最简单可靠，不做按 key 精准失效。
- `Resolve` 只缓存**成功**结果，失败不缓存；因此停用后清缓存，下一次 `Resolve` 立即重新解析并返回「无可用 Adapter」错误，不会回放旧缓存。

#### 1.5 API 改造（P1-4）

- **统一数据源**：`AdapterService`（`internal/controlplane/adapter_service.go`）持有 `areg *adapter.Registry`（manifest + runtime status）+ `repo *store.Repository`（持久化状态，可 nil）。
  - `List(filter)` 只读内存 `areg.List()` + `areg.Status(id)`，DB 不可用天然降级、不 500。
  - `SetStatus(id, status)`：先校验存在 + 合法性 → **先落库**（`repo.UpdateAdapterStatus`）→ 成功后改内存（`areg.SetStatus`）→ 由 handler 调 `reg.InvalidateResolutions()`。
- **GET `/api/v1/adapters`**：`type / language / status` 三 query 过滤；`language` 按 `adapter.CanonicalLanguage(query) == Manifest.Language` 匹配（与 UI 列一致：starrocks→cpp、pulsar→java）。
- **POST `/api/v1/adapters/:id/enable|disable`**：幂等（已启用再 enable 返回 200）；不存在 id → 404；DB 不可用 → 503；未授权 → 403。
- **权限**（决策 D5）：新增 `rbac.ActionManageAdapters = "manage_adapters"`，授予 `organization_admin`（`*`）与 `project_owner`；不占用 `manage_models` 语义。
- **审计**：`adminSvc.Audit("system", "adapter.enable"|"adapter.disable", id, "OK", "")`；`adminSvc` 为 nil（DB 不可用）时跳过审计、不 500。

#### 1.6 旧表 / `EnsureAdapter` 去留（决策 D2：**废弃不删**）

- 移除 `cmd/rsi-web/main.go` 启动循环里的 `persister.EnsureAdapter(p.ID, ...)`（不再写 `adp_<programID>` 伪行）。
- 保留 `model.Adapter`、`adapters` 表、`Persister.EnsureAdapter`、`repo.GetAdapter/ListAdapters` 及其测试（**不 DROP、不改语义**），仅加 `// Deprecated: P1 起改用 adapter_registry` 注释。
- `GET /api/v1/adapters` 切新数据源后，前端两个存量消费页（`ProjectsPage` 适配器 tab、`IntegrationsPage`）随新 DTO 更新列 —— **治理页不断**。

#### 1.7 边界说明（避免过度设计）

- `error` 状态 P1 不自动产生；解析层把「非 enabled」统一视为不可解析（`error` 与 `disabled` 同待遇），未来引入健康检查时无需改解析逻辑。
- `adapter_capability` 的增量 Schema/约束 P1 全部为 nil，仅在 P2 外部插件时填充；P1 seed 只保证表结构 + 能力名锚点可展示。
- 不引入外部插件注册 / OCI / 权限清单（P2）。

---

### 2. 文件列表（相对路径）

#### 新增文件

| 文件 | 职责 |
|---|---|
| `internal/adapter/status.go` | `AdapterStatus` 类型 + 三态常量 + `IsValidStatus` |
| `internal/model/adapter_registry.go` | `AdapterRegistry` / `AdapterCapability` 两 struct（对齐 §14） |
| `internal/controlplane/adapter_service.go` | `AdapterInfo` DTO + `AdapterService{List/Get/SetStatus/SyncFromRegistry}` + manifest↔DB 映射 |
| `internal/controlplane/adapter_service_test.go` | 统一数据源/过滤/幂等/降级 单测 |
| `internal/controlplane/plugin_registry_e2e_test.go` | 端到端：启动落库 → 停用 → Resolve 降级 → 缓存失效 → 重启读 status |
| `web/src/pages/governance/PluginRegistryPage.tsx` | 插件管理页（列表/筛选/启停/详情抽屉） |

#### 修改文件

| 文件 | 变更点 |
|---|---|
| `internal/adapter/registry.go` | `adapterEntry.status`；`SetStatus`/`Status`；`ListBy*`/`ResolveLanguage`/`ResolveDomainByID` 只取 enabled |
| `internal/adapter/registry_test.go` | 状态机 + 过滤单测 |
| `internal/controlplane/resolve.go` | 新增 `InvalidateResolutions()` |
| `internal/controlplane/resolve_test.go` | 缓存失效单测 |
| `internal/controlplane/persist.go` | `EnsureAdapter` 标 `// Deprecated`（保留方法，不再从 main 调用） |
| `internal/store/db.go` | `allModels` + `ResetDB` 注册两新表 |
| `internal/store/repository.go` | `UpsertAdapterRegistry` / `GetAdapterStatus` / `ListAdapterStatuses` / `UpdateAdapterStatus` / `UpsertAdapterCapability` |
| `internal/store/repository_test.go` | 两表 upsert 幂等 + status 不覆盖 单测 |
| `internal/rbac/rbac.go` | 新增 `ActionManageAdapters` + 角色授权 + `AllActions` |
| `internal/rbac/rbac_test.go` | 新权限点单测 |
| `cmd/rsi-web/main.go` | 移除 `EnsureAdapter` 循环 → `adapterSvc.SyncFromRegistry()`；wire `AdapterService`；改造 `GET /adapters`；新增 enable/disable 路由 + 审计 + 缓存失效 |
| `web/src/api/types.ts` | `AdapterInfo` 换成新 DTO；新增 `AdapterStatus` 类型 |
| `web/src/api/client.ts` | `listAdapters(filter)` + `enableAdapter` / `disableAdapter` |
| `web/src/App.tsx` | 新增 `/governance/adapters` 路由 |
| `web/src/layout/AppLayout.tsx` | 治理菜单新增「插件管理 Plugins」 |
| `web/src/pages/projects/ProjectsPage.tsx` | 适配器 tab 列对齐新 DTO |
| `web/src/pages/admin/IntegrationsPage.tsx` | 列对齐新 DTO |

---

### 3. 数据结构与接口签名

```go
// ---------- internal/adapter/status.go（新增） ----------
type AdapterStatus string

const (
    StatusEnabled  AdapterStatus = "enabled"
    StatusDisabled AdapterStatus = "disabled"
    StatusError    AdapterStatus = "error"
)

// IsValidStatus 判断状态是否合法。
func IsValidStatus(s string) bool

// ---------- internal/adapter/registry.go（修改） ----------
type adapterEntry struct {
    manifest *Manifest
    adapter  Adapter
    status   AdapterStatus // 默认 enabled
}

// SetStatus 幂等设置 Adapter 状态（校验合法性 + 存在性）。
func (r *Registry) SetStatus(adapterID string, status AdapterStatus) error

// Status 返回 Adapter 当前状态。
func (r *Registry) Status(adapterID string) (AdapterStatus, error)

// 解析层改造：以下方法仅命中 status == enabled：
//   ListByLanguage / ListByCapability / ListByType / ResolveLanguage / ResolveDomainByID
// 底层访问（返回全部，不感知状态）保持不变：
//   Get / GetManifest / List

// ---------- internal/controlplane/resolve.go（修改） ----------
// InvalidateResolutions 清空 Resolve 缓存；Adapter 状态变更后调用。
func (r *Registry) InvalidateResolutions()

// ---------- internal/model/adapter_registry.go（新增） ----------
type AdapterRegistry struct {
    ID                 string                 `gorm:"primaryKey" json:"id"`
    Name               string                 `gorm:"size:128;not null" json:"name"`
    Type               string                 `gorm:"size:32;not null;index" json:"type"`
    Version            string                 `gorm:"size:64;not null" json:"version"`
    APIVersion         string                 `gorm:"size:64;not null" json:"api_version"`
    ArtifactURI        string                 `gorm:"type:text" json:"artifact_uri"`
    Capabilities       []string               `gorm:"type:jsonb;serializer:json" json:"capabilities"`
    SupportedTargets   []string               `gorm:"type:jsonb;serializer:json" json:"supported_targets"`
    SupportedLanguages []string               `gorm:"type:jsonb;serializer:json" json:"supported_languages"`
    PermissionManifest map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"permission_manifest"`
    Status             string                 `gorm:"size:32;not null;default:enabled;index" json:"status"`
    CreatedAt          time.Time              `json:"created_at"`
    UpdatedAt          time.Time              `json:"updated_at"`
}

type AdapterCapability struct {
    ID                string                 `gorm:"primaryKey" json:"id"`
    AdapterID         string                 `gorm:"size:128;not null;uniqueIndex:idx_adapter_capability" json:"adapter_id"`
    CapabilityName    string                 `gorm:"size:128;not null;uniqueIndex:idx_adapter_capability" json:"capability_name"`
    InputSchema       map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"input_schema"`
    OutputSchema      map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"output_schema"`
    SupportedVersions []string               `gorm:"type:jsonb;serializer:json" json:"supported_versions"`
    Constraints       map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"constraints"`
}

// ---------- internal/store/repository.go（修改） ----------
// UpsertAdapterRegistry：冲突(id)时只更新元数据列，不覆盖 status / created_at。
func (r *Repository) UpsertAdapterRegistry(row *model.AdapterRegistry) error
// GetAdapterStatus：返回持久化 status；无记录返回 ErrNotFound。
func (r *Repository) GetAdapterStatus(id string) (string, error)
// ListAdapterStatuses：一次加载全部 id→status。
func (r *Repository) ListAdapterStatuses() (map[string]string, error)
// UpdateAdapterStatus：更新 status。
func (r *Repository) UpdateAdapterStatus(id, status string) error
// UpsertAdapterCapability：冲突(adapter_id, capability_name)时 DoNothing（不覆盖 P2 增量 Schema）。
func (r *Repository) UpsertAdapterCapability(row *model.AdapterCapability) error

// ---------- internal/controlplane/adapter_service.go（新增） ----------
type AdapterFilter struct {
    Type     string // generic/language/domain
    Language string // go/python/cpp/java（按 Manifest.Language 归一匹配）
    Status   string // enabled/disabled/error
}

type AdapterInfo struct {
    AdapterID             string                     `json:"adapter_id"`
    Name                  string                     `json:"name"`
    Type                  string                     `json:"type"`
    Version               string                     `json:"version"`
    SDKVersion            string                     `json:"sdk_version"`
    Language              string                     `json:"language"`
    CapabilityLevel       string                     `json:"capability_level"`
    Capabilities          []string                   `json:"capabilities"`
    SupportedLanguages    []string                   `json:"supported_languages"`
    SupportedProgramTypes []string                   `json:"supported_program_types"`
    DomainOperations      []adapter.DomainOperation  `json:"domain_operations,omitempty"`
    ParameterSchemas      []adapter.ParameterSchema  `json:"parameter_schemas,omitempty"`
    MetricSchemas         []adapter.MetricSchema     `json:"metric_schemas,omitempty"`
    RuntimeRequirements   adapter.RuntimeRequirements `json:"runtime_requirements,omitempty"`
    Status                string                     `json:"status"`
    Permissions           string                     `json:"permissions"`                     // 内置固定 "内置（无隔离）"
    PermissionManifest    map[string]interface{}     `json:"permission_manifest,omitempty"`   // 内置 nil
}

var ErrDBUnavailable = errors.New("数据库不可用")

type AdapterService struct {
    areg *adapter.Registry
    repo *store.Repository // nil = DB 不可用
}

func NewAdapterService(areg *adapter.Registry, repo *store.Repository) *AdapterService
func (s *AdapterService) List(f AdapterFilter) []AdapterInfo
func (s *AdapterService) Get(adapterID string) (*AdapterInfo, error)
// SetStatus：先落库再改内存；repo 为 nil 返回 ErrDBUnavailable；不存在返回 adapter.ErrAdapterNotFound。
func (s *AdapterService) SetStatus(adapterID string, status adapter.AdapterStatus) error
// SyncFromRegistry：启动时 upsert 元数据 + seed capability + 用 DB status 覆盖内存态；repo nil 跳过。
func (s *AdapterService) SyncFromRegistry() error
```

#### 类图

```mermaid
classDiagram
    class AdapterStatus {
        <<enumeration>>
        enabled
        disabled
        error
    }
    class adapterEntry {
        +Manifest manifest
        +Adapter adapter
        +AdapterStatus status
    }
    class adapter_Registry {
        -map~string~adapterEntry entries
        +Register(a) error
        +Get(id) Adapter
        +GetManifest(id) *Manifest
        +List() []*Manifest
        +ListByLanguage(lang) []*Manifest
        +ListByCapability(cap) []*Manifest
        +ListByType(t) []*Manifest
        +ResolveLanguage(lang) (Adapter,*Manifest,error)
        +ResolveDomainByID(id) (Adapter,*Manifest,error)
        +SetStatus(id, status) error
        +Status(id) AdapterStatus
    }
    class controlplane_Registry {
        -registry *adapter.Registry
        -resolutions map~string~Resolution
        +Resolve(programID) *Resolution
        +InvalidateResolutions()
    }
    class AdapterService {
        -areg *adapter.Registry
        -repo *store.Repository
        +List(filter) []AdapterInfo
        +Get(id) *AdapterInfo
        +SetStatus(id, status) error
        +SyncFromRegistry() error
    }
    class AdapterInfo {
        +adapter_id string
        +type string
        +version string
        +sdk_version string
        +language string
        +capabilities []string
        +supported_languages []string
        +supported_program_types []string
        +domain_operations []DomainOperation
        +status string
        +permissions string
    }
    class AdapterRegistryModel {
        +ID string
        +Name string
        +Type string
        +Version string
        +APIVersion string
        +Capabilities []string
        +SupportedTargets []string
        +SupportedLanguages []string
        +PermissionManifest map
        +Status string
        +CreatedAt time
        +UpdatedAt time
    }
    class AdapterCapabilityModel {
        +ID string
        +AdapterID string
        +CapabilityName string
        +InputSchema map
        +OutputSchema map
        +SupportedVersions []string
        +Constraints map
    }
    class Repository {
        +UpsertAdapterRegistry(row) error
        +GetAdapterStatus(id) (string,error)
        +ListAdapterStatuses() map
        +UpdateAdapterStatus(id,status) error
        +UpsertAdapterCapability(row) error
    }

    adapter_Registry "1" *-- "0..*" adapterEntry
    adapterEntry --> AdapterStatus
    controlplane_Registry o-- adapter_Registry : 唯一事实源
    AdapterService o-- adapter_Registry : manifest + runtime status
    AdapterService o-- Repository : 持久化状态
    AdapterService ..> AdapterInfo : 产出
    AdapterService ..> AdapterRegistryModel : manifestToRegistry
    AdapterService ..> AdapterCapabilityModel : manifestToCapabilities
    Repository ..> AdapterRegistryModel
    Repository ..> AdapterCapabilityModel
```

---

### 4. 程序调用流程

#### 4.1 启动：upsert 落库 + DB status 覆盖内存态

```mermaid
sequenceDiagram
    autonumber
    participant M as main.go
    participant B as bootstrap
    participant AR as adapter.Registry
    participant AS as AdapterService
    participant R as store.Repository
    participant DB as PostgreSQL

    M->>B: Builtins() 注册 6 个内置 Adapter（status=enabled）
    B-->>M: *adapter.Registry
    M->>AS: NewAdapterService(areg, repo)
    M->>AS: SyncFromRegistry()

    alt repo == nil（DB 不可用）
        AS-->>M: 跳过落库，内存保持全 enabled（降级）
    else repo 可用
        loop 每个 manifest（go/python/cpp/java/starrocks/pulsar）
            AS->>AS: manifestToRegistry(m)
            AS->>R: UpsertAdapterRegistry(row)（冲突只更新元数据，不覆盖 status）
            R->>DB: INSERT ... ON CONFLICT(id) DO UPDATE（不含 status/created_at）
            loop 每个 capability
                AS->>R: UpsertAdapterCapability(adapter_id, capability_name)（DoNothing）
            end
        end
        AS->>R: ListAdapterStatuses()
        R->>DB: SELECT id,status FROM adapter_registry
        DB-->>R: map[id]status
        loop id→status
            AS->>AR: SetStatus(id, dbStatus)（DB 覆盖内存态）
        end
    end
```

#### 4.2 前端启停 + Resolve 缓存失效

```mermaid
sequenceDiagram
    autonumber
    participant FE as 前端插件管理页
    participant H as main.go handler
    participant AS as AdapterService
    participant AR as adapter.Registry
    participant R as store.Repository
    participant CP as controlplane.Registry
    participant AU as adminSvc.Audit

    FE->>H: POST /adapters/starrocks-adapter/disable
    H->>H: RequireAuth + RequirePermission(manage_adapters)
    H->>AS: SetStatus("starrocks-adapter", disabled)
    AS->>AR: Status(id) 校验存在
    alt 不存在
        AS-->>H: adapter.ErrAdapterNotFound → 404
    else repo == nil
        AS-->>H: ErrDBUnavailable → 503
    else 正常
        AS->>R: UpdateAdapterStatus(id, "disabled")
        R->>DB: UPDATE adapter_registry SET status='disabled'
        AS->>AR: SetStatus(id, disabled)（内存态同步）
        AS-->>H: nil
    end
    H->>CP: InvalidateResolutions()（清空 resolutions）
    H->>AU: Audit("system","adapter.disable",id,"OK","")
    H-->>FE: 200 {adapter_id,status:"disabled"}
```

#### 4.3 停用后的 Resolve（缓存已失效，disabled 被排除）

```mermaid
sequenceDiagram
    autonumber
    participant FE as 前端/接入用户
    participant CP as controlplane.Registry
    participant AR as adapter.Registry

    FE->>CP: Discover/Resolve("starrocks")
    CP->>CP: resolutions 已清空 → 重新解析
    CP->>AR: ResolveLanguage("cpp")（仅 enabled）
    AR-->>CP: cpp-adapter（enabled，命中）
    CP->>AR: ResolveDomainByID("starrocks-adapter")（仅 enabled）
    alt starrocks-adapter 已 disabled
        AR-->>CP: ErrAdapterNotFound（被过滤）
        CP-->>FE: error "解析领域适配器失败: 无可用 Adapter"
    else 已重新 enable
        AR-->>CP: starrocks-adapter 实例 + Manifest
        CP-->>FE: DiscoveryReport（正常）
    end
```

---

### 5. 待明确事项（已拍板，不阻塞）

- **D1 状态机持久化方式**：认可「实例编译期注册 + 状态持久化」。DB 只存元数据快照 + status，启动用 DB status 覆盖内存态；内置实例无法从 DB 重建 Go 实例（含连接配置），这是唯一可行模型。
- **D2 旧表 / `EnsureAdapter`**：**废弃不删**。移除 main 启动写入；保留 `model.Adapter`/`adapters` 表/`EnsureAdapter`/仓储方法与测试，仅标 `Deprecated`；前端两个存量页随新 DTO 更新，治理页不断。
- **D3 停用语义**：**硬停用 + 失效缓存**。停用立即从 `Resolve/ListBy*` 排除并清 `resolutions`；进行中任务仍持有已解析实例（不强制中断），下次 `Resolve` 即降级/报「无可用 Adapter」。
- **D4 能力存储**：**Manifest 为唯一能力源**。`adapter_registry.capabilities` 是展示快照；`adapter_capability` 只落增量 Schema/约束，P1 内置按能力名 seed 一行、增量为 nil。
- **D5 权限点**：**新增 `rbac.ActionManageAdapters = "manage_adapters"`**，授予 `organization_admin`（`*`）与 `project_owner`；不占用 `manage_models`。

---

## Part B：任务分解

### 6. Required Packages（依赖包）

```
无新增第三方依赖（复用既有依赖）：
- github.com/gin-gonic/gin      已有（HTTP 层）
- gorm.io/gorm + gorm.io/driver/postgres  已有（数据层）
- github.com/go-sql-driver/mysql  已有（StarRocks FE 协议，非本阶段改动）
前端（web/）：复用 antd / @tanstack/react-query / react-router-dom，无新增包。
```

### 7. Task List（有序，含依赖与验收点）

#### T01 — 数据层：两表模型 + 迁移 + Repository 仓储（基础设施）
- **Source Files**：
  - `internal/model/adapter_registry.go`（新增：`AdapterRegistry`/`AdapterCapability`）
  - `internal/store/db.go`（改：`allModels` + `ResetDB` 注册两表）
  - `internal/store/repository.go`（改：`UpsertAdapterRegistry`/`GetAdapterStatus`/`ListAdapterStatuses`/`UpdateAdapterStatus`/`UpsertAdapterCapability`）
  - `internal/store/repository_test.go`（改/新增：upsert 幂等 + status 不覆盖 单测）
- **Dependencies**：无
- **Priority**：P0
- **验收点**：`go test ./internal/store/...` 通过；`Migrate` 生成 `adapter_registry`/`adapter_capability` 两表且字段对齐 §14；重复 `UpsertAdapterRegistry` 不产生重复行、不覆盖已存在的 `status`/`created_at`；`UpsertAdapterCapability` 对 `(adapter_id, capability_name)` 幂等。

#### T02 — 内存注册中心状态机 + Resolve 缓存失效（与 T01 并行）
- **Source Files**：
  - `internal/adapter/status.go`（新增：`AdapterStatus` + 三态常量 + `IsValidStatus`）
  - `internal/adapter/registry.go`（改：`adapterEntry.status`、`SetStatus`/`Status`、`ListBy*`/`ResolveLanguage`/`ResolveDomainByID` 仅命中 enabled）
  - `internal/adapter/registry_test.go`（改：状态机 + 过滤单测）
  - `internal/controlplane/resolve.go`（改：`InvalidateResolutions`）
  - `internal/controlplane/resolve_test.go`（改：缓存失效单测）
- **Dependencies**：无（status 类型自包含）
- **Priority**：P0
- **验收点**：`go test ./internal/adapter/... ./internal/controlplane/...` 通过；停用 `starrocks-adapter` 后 `ResolveLanguage("cpp")` 仍命中、`ResolveDomainByID("starrocks-adapter")` 返回 `ErrAdapterNotFound`；重新启用恢复；`ListByLanguage/ListByCapability/ListByType` 不再命中 disabled；`InvalidateResolutions()` 后下一次 `Resolve` 立即反映新状态；`Get/GetManifest/List` 仍返回 disabled 条目（供详情展示）。

#### T03 — 后端统一数据源服务 + API 接线 + 权限/审计（核心）
- **Source Files**：
  - `internal/controlplane/adapter_service.go`（新增：`AdapterInfo` DTO + `AdapterService` + manifest↔DB 映射 + `ErrDBUnavailable`）
  - `internal/controlplane/adapter_service_test.go`（新增：List 过滤 / SetStatus 幂等 / DB 降级 单测）
  - `internal/controlplane/persist.go`（改：`EnsureAdapter` 标 `// Deprecated`）
  - `internal/rbac/rbac.go`（改：`ActionManageAdapters` + 授权 + `AllActions`）
  - `internal/rbac/rbac_test.go`（改：新权限点单测）
  - `cmd/rsi-web/main.go`（改：移除 `EnsureAdapter` 循环 → `adapterSvc.SyncFromRegistry()`；wire `AdapterService`；改造 `GET /adapters`；新增 enable/disable 路由 + `InvalidateResolutions` + 审计）
- **Dependencies**：T01、T02
- **Priority**：P0
- **验收点**：`go build ./... && go test ./internal/controlplane/... ./internal/rbac/...` 通过；`GET /adapters` 返回 6 个新结构（`adapter_id/type/version/capabilities/status/permissions/supported_languages`）且支持 `type/language/status` 过滤；`POST .../enable|disable` 幂等 200、不存在 404、未授权 403、DB 不可用 503；启停写审计；DB 不可用时 `GET /adapters` 仍 200（内存降级）。

#### T04 — 前端插件管理页（可观测 + 启停）
- **Source Files**：
  - `web/src/api/types.ts`（改：`AdapterInfo` 新 DTO + `AdapterStatus` 类型）
  - `web/src/api/client.ts`（改：`listAdapters(filter)` + `enableAdapter`/`disableAdapter`）
  - `web/src/pages/governance/PluginRegistryPage.tsx`（新增：列表/筛选/启停二次确认/详情抽屉/乐观更新）
  - `web/src/App.tsx`（改：新增 `/governance/adapters` 路由）
  - `web/src/layout/AppLayout.tsx`（改：治理菜单新增「插件管理 Plugins」）
- **Dependencies**：T03（API 契约确定）
- **Priority**：P0
- **验收点**：`cd web && npm run build` 通过；页面展示 6 个 Adapter，列含 `adapter_id/type/version/capabilities/status/permissions`；`type/language/status` 三下拉即时过滤；停用/启用二次确认 + 乐观更新 + 失败回滚；详情抽屉展示完整 Manifest（SDK 版本、能力、DomainOperations、Parameter/Metric/Runtime 摘要）；加载失败可重试、空态兜底。

#### T05 — 存量页适配 + 端到端回归验证
- **Source Files**：
  - `web/src/pages/projects/ProjectsPage.tsx`（改：适配器 tab 列对齐新 DTO）
  - `web/src/pages/admin/IntegrationsPage.tsx`（改：列对齐新 DTO）
  - `internal/controlplane/plugin_registry_e2e_test.go`（新增：启动落库 → 停用 → Resolve 降级 → 缓存失效 → 重启读 status 的端到端单测）
- **Dependencies**：T03、T04
- **Priority**：P1
- **验收点**：`go build ./... && go test ./...` 全量通过；6 程序（go-demo/py-demo/cpp-demo/java-demo/starrocks/pulsar）行为回归不变（P0 已有 programs_test/discovery_report_test 保持绿）；`grep -rn "EnsureAdapter(" cmd/rsi-web/main.go` 为 0（保留在 persist.go 标 Deprecated）；停用 starrocks → 重启 → status 仍 disabled；前端 ProjectsPage/IntegrationsPage 不崩且列正确。

### 8. Shared Knowledge（跨文件约定）

```
- 状态常量：adapter.StatusEnabled/Disabled/Error = "enabled"/"disabled"/"error"；
  model.AdapterRegistry.Status 存字符串（default:enabled），校验统一走 adapter.IsValidStatus。
- 语义分层：adapter.Registry 的 Get/GetManifest/List 返回全部（不感知状态）；
  ListBy*/ResolveLanguage/ResolveDomainByID 仅命中 enabled；治理层 AdapterService 返回全部 + status。
- 状态持久化方向：启动 SyncFromRegistry 用 DB status 覆盖内存；运行时 SetStatus 先落库再改内存；
  UpsertAdapterRegistry 冲突更新元数据列、绝不更新 status/created_at。
- 缓存失效：任何 Adapter 状态变更后，handler 必须调 reg.InvalidateResolutions()（全量清 resolutions）。
- 能力唯一源：Manifest.Capabilities/DomainOperations 为唯一事实源；adapter_registry.capabilities 为展示快照；
  adapter_capability 只存增量 schema/constraints，P1 内置为 nil。
- 权限：写操作 require RequireAuth + RequirePermission(rbac.ActionManageAdapters)；审计 adminSvc.Audit("system","adapter.<enable|disable>",id,"OK","")。
- DB 降级：GET 只读内存不 500；POST 落库失败 503；SyncFromRegistry 在 repo==nil 时跳过；审计 adminSvc==nil 时跳过。
- Adapter ID 约定（不变）：go-adapter/python-adapter/cpp-adapter/java-adapter/starrocks-adapter/pulsar-adapter。
- 领域解耦铁律（不变）：controlplane 与 adapter 核心包不 import 具体领域包；唯一接线点 bootstrap + main.go。
```

### 9. Task Dependency Graph

```mermaid
graph TD
    T01[T01 数据层：两表模型+迁移+仓储]
    T02[T02 内存状态机+缓存失效]
    T03[T03 统一数据源服务+API+权限审计]
    T04[T04 前端插件管理页]
    T05[T05 存量页适配+端到端回归]
    T01 --> T03
    T02 --> T03
    T03 --> T04
    T03 --> T05
    T04 --> T05
```

---

## 附：P1 增量设计要点速查

1. **状态机**：`adapter.AdapterStatus` + `adapterEntry.status`（默认 enabled）；解析层仅 enabled；`error` 预留。
2. **持久化**：`SyncFromRegistry()` 启动 upsert 元数据（不覆盖 status）+ `ListAdapterStatuses()` 覆盖内存态 + seed `adapter_capability`。
3. **缓存失效**：`controlplane.Registry.InvalidateResolutions()` 全量清 `resolutions`。
4. **统一 API**：`AdapterService` 组合「内存 manifest + 内存 status」；enable/disable 先落库再改内存 + 失效缓存 + 审计。
5. **旧表去留**：`EnsureAdapter`/`adapters` 表废弃不删，仅标 Deprecated；`GET /adapters` 与治理页切新数据源不中断。
