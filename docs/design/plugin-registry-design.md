# Adapter 插件化注册中心体系 — 系统架构设计 + 任务分解

> 文档对象：`plugin-registry`（PRD：`docs/prd/plugin-registry-prd.md`）
> 上游设计依据：`docs/archive/superseded/AdapterSDKAndExperimentWorker详细设计.md`（重点 §2.4 / §3.5 / §13 / §14）
> 技术栈：Go 1.22 后端（`internal/`）+ React/TS/Vite/AntD 前端（`web/`），PostgreSQL
> 状态：P0 落地设计；P1/P2 边界说明

---

## Part A：系统设计

### 1. 实现方案 + 框架选型

#### 1.1 核心难题

1. **硬编码 switch 消灭**：`internal/controlplane` 存在 4 处按 `programID` 的硬编码逻辑
   （`Adapter()`、`Context()`、`domainCapabilityDefs()` 三个 `switch programID`，以及
   `programMeta()` 的 `switch`），必须收敛为「注册中心驱动 + 声明式配置」。
2. **领域扩展不成为 RSI Core 依赖（铁律）**：`controlplane` 目前 `import starrocks / pulsar`，
   必须在编译期解耦，同时保留「语言 Adapter + 领域 Adapter」自动组合能力。
3. **语言 × 领域两层组合**：StarRocks = C++ 语言 + StarRocks 领域；Pulsar = Java 语言 +
   Pulsar 领域；demo = 仅语言。组合既要产出可展示的「接入单元」，又要保证 6 程序行为回归不变。
4. **领域能力清单去硬编码**：`domainCapabilityDefs()` 的能力元数据列表按 `programID` 写死，
   要改为由 Domain Adapter 的 Manifest 声明驱动。

#### 1.2 选型结论

| 决策点 | 结论 | 理由 |
|---|---|---|
| 注册中心 | **复用** `internal/adapter.Registry`（已实现 Register/Get/List/ListByLanguage/ListByCapability/ValidateCompatibility），只做增量扩展 | PRD P0 明确「唯一事实源」，不重造 |
| 领域解耦方式 | **工厂/实例注入（Composition Root）**：新增 `internal/adapter/bootstrap` 作为唯一「注册接线层」，在 `cmd/rsi-web/main.go` 组装注册中心并注入 `controlplane`；`controlplane` 只依赖 `adapter` 包接口，不 import 具体领域包 | 满足铁律 + 符合「写一个 Adapter 包 + 注册一行」 |
| 组合机制 | 在 `controlplane` 引入 `Resolution`（程序接入单元）与 `Resolve(programID)`；`Adapter()` 返回 `Resolution.Primary`（领域优先，否则语言），**保持原返回类型不变** | 领域操作/回滚仍走类型断言，零行为回归 |
| 语言归一化 | `adapter.CanonicalLanguage`：`"Go"→go, "Python"→python, "C++"→cpp, "Java"→java` | 消除 `programDef.Language` 与 `Manifest.SupportedLanguages` 大小写不一致 |
| 领域能力元数据 | `Manifest` 新增 `DomainOperations []DomainOperation`（name/label/description/capability），元数据随 Adapter 包自带 | 新增领域系统零 Core 改动 |
| 能力可用性 | 保留类型断言（`StarRocksComponentAdapter` / `PulsarComponentAdapter`），`supportsDomainOp` 按操作名分发 | 对齐 D03 §3.5「缺省回退通用生命周期」 |
| 本期边界 | **仅「语言 + 领域」两层组合**；Runtime/Benchmark 多 Adapter 链式编排、外部 OCI/gRPC/HTTP 插件、权限清单/容器隔离、`adapter_registry`/`adapter_capability` 落表 **推迟到 P1/P2** | 见 PRD §3/§5，避免过度设计 |

#### 1.3 P0 / P1 / P2 边界

- **P0（本期做）**：注册中心接线替代硬编码 switch；按语言/类型选择 + 两层组合；Context 声明化；
  领域能力清单由 Manifest 驱动；6 程序回归不变。
- **P1（后续）**：`adapter_registry`/`adapter_capability` 落表 + 从表重建；插件状态机（enabled/disabled/error）；
  插件查询/控制 API；前端插件管理页。
- **P2（后续）**：外部插件（OCI 镜像 / gRPC / HTTP）运行时加载；容器隔离与 permission_manifest 强制；
  兼容性门禁（`ValidateCompatibility` 强制 + 持久化）。

---

### 2. 文件列表（相对路径）

#### 新增文件

| 文件 | 职责 |
|---|---|
| `internal/adapter/bootstrap/bootstrap.go` | 内置 Adapter 唯一注册接线层（`RegisterAll` / `Builtins`），import 全部具体 Adapter |
| `internal/adapter/bootstrap/bootstrap_test.go` | 注册接线单测（6 个 Adapter、重复注册、Manifest 合法） |
| `internal/controlplane/resolve.go` | `Resolution` 类型 + `Resolve()` 组合逻辑 + `Adapter()` 委托 + `NewRegistryWithAdapters` 构造 |
| `internal/controlplane/resolve_test.go` | 组合解析单测（starrocks/pulsar/demo 的 Resolve 断言） |
| `internal/controlplane/component_test.go` | 领域能力清单（Manifest 驱动）回归单测 |
| `internal/controlplane/programs_test.go` | programDef 声明 + Context 迁移前后一致性回归单测 |
| `internal/controlplane/discovery_report_test.go` | 6 程序 `Discover` 报告字段回归单测 |

#### 修改文件

| 文件 | 变更点 |
|---|---|
| `internal/adapter/registry.go` | 新增 `ListByType` / `ResolveLanguage` / `ResolveDomainByID` |
| `internal/adapter/manifest.go` | 新增 `CanonicalLanguage` / `DomainOperation` 类型 / `Manifest.DomainOperations` 字段 + 校验 |
| `internal/adapter/registry_test.go` | 补新 API 单测 |
| `internal/adapter/starrocks/starrocks.go` | `defaultManifest()` 增加 `DomainOperations` |
| `internal/adapter/pulsar/pulsar.go` | `defaultManifest()` 增加 `DomainOperations` |
| `internal/controlplane/programs.go` | 删除 `Adapter()`/`Context()` switch；`programDef` 增声明字段；`builtinPrograms()` 抽取；`Context()` 声明化；`programMeta()` 迁入并去 switch |
| `internal/controlplane/component.go` | 删除 `domainCapabilityDefs()`/`starrocksDomainCapabilities`/`pulsarDomainCapabilities`；`DomainCapabilities` 由 Manifest 驱动 |
| `internal/controlplane/runner.go` | `programMeta()` 迁移至 programs.go（调用点改为字段驱动） |
| `internal/controlplane/dto.go` | `DiscoveryReport` 增 `language_adapter` / `domain_adapter` 字段 |
| `cmd/rsi-web/main.go` | 用 `bootstrap.Builtins()` + `controlplane.NewRegistryWithAdapters()` 接线；`adapterType` 判断改为声明式 |

---

### 3. 数据结构和接口

#### 3.1 关键 Go 接口/类型签名

```go
// ---------- internal/adapter/manifest.go ----------

// CanonicalLanguage 归一化语言标识："Go"/"golang"→"go"，"C++"/"cpp"→"cpp"，
// "Python"→"python"，"Java"→"java"；其余 lower+trim。
func CanonicalLanguage(lang string) string

// DomainOperation 是领域能力操作元数据（D03 §3.5，P0-5）。
// 由 Domain Adapter 在 Manifest 中声明，供前端动态展示领域能力与可用性。
type DomainOperation struct {
    Name        string `json:"name"`        // 操作名（前端 POST /programs/:id/component/:op）
    Capability  string `json:"capability"`  // 关联的 CapDomain* 能力常量
    Label       string `json:"label"`       // 中文标签
    Description string `json:"description"` // 描述
}

// Manifest 新增字段：
type Manifest struct {
    // ... 现有字段不变 ...
    DomainOperations []DomainOperation `json:"domain_operations,omitempty"` // 领域能力操作清单
}

// ---------- internal/adapter/registry.go ----------

// ListByType 返回指定类型（generic/language/domain）的 Adapter Manifest。
func (r *Registry) ListByType(t AdapterType) []*Manifest

// ResolveLanguage 按归一化语言选择唯一的 Language Adapter（实例 + Manifest）。
// 无匹配返回 fmt.Errorf("%w: language %q", ErrAdapterNotFound, key)。
func (r *Registry) ResolveLanguage(lang string) (Adapter, *Manifest, error)

// ResolveDomainByID 按 AdapterID 选择 Domain Adapter（实例 + Manifest）。
// 类型不是 domain 或不存在时返回错误。
func (r *Registry) ResolveDomainByID(adapterID string) (Adapter, *Manifest, error)

// ---------- internal/adapter/bootstrap/bootstrap.go ----------

// RegisterAll 将内置 Adapter 注册进 r（语言 + 领域，含默认领域连接配置）。
func RegisterAll(r *adapter.Registry)

// Builtins 创建并返回已注册全部内置 Adapter 的注册中心。
func Builtins() *adapter.Registry

// ---------- internal/controlplane/programs.go ----------

type programDef struct {
    ID            string
    Name          string
    Language      string                 // 主语言（展示值："Go"/"C++"/"Java"）
    Minimize      []string
    Workers       int
    WarmupSeconds int
    ProgramType   string                 // service/cli/distributed（供资源链 + 组合）
    SourceType    string                 // binary/docker/source
    DomainAdapter string                 // 可选：领域 Adapter ID（如 "starrocks-adapter"）
    ContextConfig map[string]interface{} // 程序上下文默认配置（声明化）
}

// builtinPrograms 是内置程序的声明式数据源（唯一事实源，非逻辑硬编码）。
func builtinPrograms() []programDef

// programMeta 由 programDef 字段驱动（不再 switch programID）。
func programMeta(programID string) (programType, sourceType string)

// ---------- internal/controlplane/resolve.go ----------

// Resolution 是「程序接入单元」：语言 Adapter × 领域 Adapter 的组合解析结果。
type Resolution struct {
    ProgramID       string
    Language        *adapter.Manifest // 语言 Adapter Manifest（可能 nil）
    Domain          *adapter.Manifest // 领域 Adapter Manifest（可能 nil）
    LanguageAdapter adapter.Adapter   // 语言 Adapter 实例
    DomainAdapter   adapter.Adapter   // 领域 Adapter 实例（可能 nil）
    Primary         adapter.Adapter   // 生命周期主实现（domain 优先，否则 language）
}

// NewRegistryWithAdapters 注入 adapter.Registry（唯一事实源）。
func NewRegistryWithAdapters(workDir, demoBin string, areg *adapter.Registry) *Registry

// NewRegistry 兼容旧签名：内部使用空 adapter.Registry（供测试/降级）。
func NewRegistry(workDir, demoBin string) *Registry

// Resolve 解析程序的接入单元（带缓存，复用连接池/领域状态）。
func (r *Registry) Resolve(programID string) (*Resolution, error)

// Adapter 返回程序生命周期主 Adapter（不再 switch）。
func (r *Registry) Adapter(programID string) adapter.Adapter

// Context 由 programDef.ContextConfig + Workers + WorkDir 声明合成（不再 switch）。
func (r *Registry) Context(programID string) *adapter.Context
```

#### 3.2 类图

```mermaid
classDiagram
    class Adapter {
        <<interface>>
        +Describe() *Manifest
        +Discover(ctx) (*Result, error)
        +Inspect(ctx) (*Result, error)
        +DiscoverParameters(ctx) (*Result, error)
        +ApplyConfiguration(ctx, cfg) (*Result, error)
        +CollectMetrics(ctx) (*Result, error)
        +Benchmark(ctx) (*Result, error)
        +ValidateCorrectness(ctx) (*Result, error)
    }
    class SourceOptimizationAdapter {
        <<interface>>
        +ParseSource(ctx) (*Result, error)
        +Build(ctx) (*Result, error)
    }
    class StarRocksComponentAdapter {
        <<interface>>
        +GetBEConfigs(ctx) (*Result, error)
        +CollectCompactionMetrics(ctx) (*Result, error)
        +ApplyBEConfig(ctx, cfg) (*Result, error)
        +RollbackConfig(ctx) (*Result, error)
    }
    class PulsarComponentAdapter {
        <<interface>>
        +GetBrokerConfig(ctx) (*Result, error)
        +CollectBacklogMetrics(ctx) (*Result, error)
        +ApplyBrokerConfig(ctx, cfg) (*Result, error)
        +RollbackConfig(ctx) (*Result, error)
    }
    class Manifest {
        +AdapterID string
        +Version string
        +SDKVersion string
        +Type AdapterType
        +Language string
        +Capabilities []string
        +SupportedLanguages []string
        +SupportedProgramTypes []string
        +SupportedOperations []string
        +DomainOperations []DomainOperation
    }
    class DomainOperation {
        +Name string
        +Capability string
        +Label string
        +Description string
    }
    class Registry {
        -entries map~string~adapterEntry
        +Register(a Adapter) error
        +Get(id) Adapter
        +ListByType(t) []*Manifest
        +ResolveLanguage(lang) (Adapter,*Manifest,error)
        +ResolveDomainByID(id) (Adapter,*Manifest,error)
    }
    class controlplane_Registry {
        -registry *adapter.Registry
        -programs []programDef
        -resolutions map~string~Resolution
        +Resolve(programID) (*Resolution, error)
        +Adapter(programID) Adapter
        +Context(programID) *Context
        +DomainCapabilities(programID) []DomainCapability
    }
    class Resolution {
        +Language *Manifest
        +Domain *Manifest
        +LanguageAdapter Adapter
        +DomainAdapter Adapter
        +Primary Adapter
    }
    class bootstrap {
        <<package>>
        +RegisterAll(r *adapter.Registry)
        +Builtins() *adapter.Registry
    }

    Manifest "1" *-- "0..*" DomainOperation
    Adapter ..> Manifest : Describe
    controlplane_Registry o-- Registry : 持有唯一事实源
    controlplane_Registry o-- Resolution : 缓存
    Resolution o-- Adapter : Language/Domain/Primary
    bootstrap ..> Registry : RegisterAll 注入
    StarRocksComponentAdapter ..|> Adapter
    PulsarComponentAdapter ..|> Adapter
    SourceOptimizationAdapter ..|> Adapter
```

---

### 4. 程序调用流程

#### 4.1 接入新程序 8 步 → 代码映射

| 步骤（D03 §2.4） | 代码映射 |
|---|---|
| 1. 识别程序类型 | `programDef.ProgramType`（声明式） |
| 2. 识别语言 | `programDef.Language` → `adapter.CanonicalLanguage` |
| 3. 识别运行时 | 本期由语言 Adapter `ValidateEnvironment` + `RuntimeRequirements` 表达（P1 增强） |
| 4. 识别构建系统 | `Discover` 时语言 Adapter `Discover()` 返回 `build_system`；或 `BuildSpec.BuildSystem` |
| 5. 查询 Adapter | `adapter.Registry.ResolveLanguage(lang)` / `ResolveDomainByID(programDef.DomainAdapter)` |
| 6. 组合 Adapter | `controlplane.Registry.Resolve(programID)` → `Resolution{Language, Domain, Primary}` |
| 7. 检查能力满足优化目标 | `Manifest.Capabilities` + `CapabilityLevel` → `DiscoveryReport.Capabilities/Limitations` |
| 8. 生成接入能力报告 | `Discover()` → `DiscoveryReport`（含 language_adapter/domain_adapter + DomainCapabilities） |

#### 4.2 时序图

```mermaid
sequenceDiagram
    autonumber
    participant FE as 前端/接入用户
    participant CP as controlplane.Registry
    participant AR as adapter.Registry
    participant LA as LanguageAdapter (go/cpp/java/python)
    participant DA as DomainAdapter (starrocks/pulsar)
    participant BOOT as bootstrap (Composition Root)

    Note over BOOT: 启动期接线（main.go）
    BOOT->>AR: RegisterAll() 注册 6 个 Adapter（实例 + Manifest）
    CP->>CP: NewRegistryWithAdapters(workDir, demoBin, AR)

    FE->>CP: GET /programs/:id/discovery-report
    CP->>CP: Resolve(programID)（带缓存）
    CP->>CP: find(programID) → programDef（Language/DomainAdapter/ProgramType）
    CP->>AR: ResolveLanguage(CanonicalLanguage(p.Language))
    AR-->>CP: LA 实例 + Manifest（language 类型）
    CP->>AR: ResolveDomainByID(p.DomainAdapter)  [DomainAdapter != ""]
    AR-->>CP: DA 实例 + Manifest（domain 类型）
    CP->>CP: Primary = DomainAdapter 优先，否则 LanguageAdapter

    CP->>CP: Context(programID) ← ContextConfig + Workers + WorkDir
    CP->>LA: Primary.Discover/Inspect/DiscoverParameters
    LA-->>CP: Result
    CP->>DA: (仅领域程序) Discover/DiscoverParameters/CollectMetrics
    DA-->>CP: Result
    CP->>CP: DomainCapabilities ← DA.Manifest.DomainOperations + 类型断言可用性
    CP-->>FE: DiscoveryReport（capabilities/limitations/language_adapter/domain_adapter）
```

#### 4.3 领域操作分发（保留类型断言，缺省回退）

```mermaid
sequenceDiagram
    autonumber
    participant FE as 前端
    participant CP as controlplane.Registry
    participant DA as DomainAdapter

    FE->>CP: POST /programs/:id/component/:op
    CP->>CP: Resolve(id) → DomainAdapter
    alt op 属于 StarRocks 能力
        CP->>DA: a.(StarRocksComponentAdapter).CollectCompactionMetrics(ctx)
    else op 属于 Pulsar 能力
        CP->>DA: a.(PulsarComponentAdapter).CollectBacklogMetrics(ctx)
    else 无领域能力
        CP-->>FE: error "adapter 不支持该领域能力"
    end
    DA-->>CP: *Result（结构化）
    CP-->>FE: {status, metrics, data, error}
```

---

### 5. 待明确事项（不阻塞，已按假设推进）

1. **`programDef` 列表是否保留为「数据源」**：PRD 目标「核心零改动接入」，本设计将 6 程序清单保留为
   `builtinPrograms()` **声明式数据**（新增程序 = 加 1 条数据 + 注册 1 个 Adapter + 1 份能力声明），
   逻辑 switch 全部删除。若要求「连数据清单都不在 controlplane」，可后续把 programDef 外置为
   YAML/DB（P1 落表时一并做）。**假设：保留为数据源。**
2. **Context.WorkDir 归一化**：迁移前 `starrocks/pulsar` 的 Context 不设 `WorkDir`（领域 Adapter 不用），
   声明化后统一设 `r.workDir`。领域 Adapter 不使用该字段，无行为影响。**假设：统一注入。**
3. **`Programs()` 的 `Adapter` 字段**：现为 `programID+"-adapter"`（部分恰好等于领域 Adapter ID），
   属历史遗留。本期保留不动（避免前端 churn），P1 插件页统一由注册中心驱动真实 ID。
   **假设：本期不改 `Programs().Adapter`。**
4. **`supportsDomainOp` 的 op→接口映射**：仍是「能力级」分发表（操作名→接口断言），非 `programID` 级
   硬编码，本期保留；完全数据化的领域操作探针注册表列为 P2 可选优化。**假设：本期保留该分发表。**
5. **领域 Adapter 连接配置来源**：starrocks DSN / pulsar URL 默认值由 `bootstrap.RegisterAll` 注入
   （Composition Root 语义），与迁移前一致；`programDef.AdapterConfig` 动态覆盖留待 P1（用户输入）。
   **假设：P0 用 bootstrap 默认配置。**

---

## Part B：任务分解

### 6. Required Packages（依赖包）

```
无新增第三方依赖（P0 为纯 Go 内置包接线，复用既有依赖）：
- github.com/gin-gonic/gin          已有（HTTP 层）
- gorm.io/gorm                      已有（数据层，P1 落表用）
- github.com/go-sql-driver/mysql    已有（StarRocks FE MySQL 协议）
```
> 前端 rsi-web 本期不新增依赖（P0 无前端改动；P1 插件管理页再加 AntD 组件）。

### 7. Task List（有序，含依赖与验收点）

#### T01 — 注册中心接线骨架：查询/归一化 API + 内置插件注册（基础设施）
- **Source Files**：
  - `internal/adapter/registry.go`（改：`ListByType`/`ResolveLanguage`/`ResolveDomainByID`）
  - `internal/adapter/manifest.go`（改：`CanonicalLanguage`/`DomainOperation`/`Manifest.DomainOperations` + 校验）
  - `internal/adapter/bootstrap/bootstrap.go`（新增）
  - `internal/adapter/bootstrap/bootstrap_test.go`（新增）
  - `internal/adapter/registry_test.go`（改：新 API 单测）
- **Dependencies**：无
- **Priority**：P0
- **验收点（QA）**：
  - `go test ./internal/adapter/...` 通过；
  - `CanonicalLanguage("C++")=="cpp"`、`("Go")=="go"`、`("Python")=="python"`、`("Java")=="java"`；
  - `ResolveLanguage("Go")` 返回 `go-adapter`；`ResolveDomainByID("starrocks-adapter")` 返回 domain 实例；类型不符报错；
  - `bootstrap.Builtins()` 注册 6 个 Adapter；重复注册返回 `ErrAdapterExists`；非法 Manifest 返回 `ErrInvalidManifest`。

#### T02 — controlplane 声明化 + 组合解析 + 入口接线
- **Source Files**：
  - `internal/controlplane/programs.go`（改：`programDef` 新字段、`builtinPrograms()`、`Context()` 声明化、`programMeta()` 迁入去 switch、删除 `Adapter()`/`Context()` switch 与 `adapters` map）
  - `internal/controlplane/resolve.go`（新增：`Resolution` + `Resolve` + `Adapter` 委托 + `NewRegistryWithAdapters`/`NewRegistry`）
  - `internal/controlplane/runner.go`（改：`programMeta` 调用点）
  - `internal/controlplane/dto.go`（改：`DiscoveryReport` 增 `language_adapter`/`domain_adapter`）
  - `cmd/rsi-web/main.go`（改：`bootstrap.Builtins()` + `NewRegistryWithAdapters`；`adapterType` 判断改 `reg.SourceType`）
  - `internal/controlplane/resolve_test.go`（新增）
- **Dependencies**：T01
- **Priority**：P0
- **验收点（QA）**：
  - `grep -rn "switch programID" internal/controlplane/` 返回 0 条（测试除外）；
  - `Resolve("starrocks")` → Language=**cpp-adapter** + Domain=**starrocks-adapter**；`Resolve("pulsar")` → java + pulsar；`Resolve("go-demo")` → 仅 go-adapter、Domain 为 nil 且不报错；
  - `Adapter("starrocks")` 返回 domain 实例（非 nil），`Adapter("go-demo")` 返回 go-adapter；
  - `main.go` 编译通过，`GET /api/v1/programs` + `/programs/:id/discovery-report` 6 程序可用。

#### T03 — 领域能力清单 Manifest 驱动（去 programID 硬编码）
- **Source Files**：
  - `internal/adapter/starrocks/starrocks.go`（改：`defaultManifest()` 增 `DomainOperations`）
  - `internal/adapter/pulsar/pulsar.go`（改：`defaultManifest()` 增 `DomainOperations`）
  - `internal/controlplane/component.go`（改：删除 `domainCapabilityDefs()`/静态列表；`DomainCapabilities` 读 Manifest）
  - `internal/controlplane/component_test.go`（新增）
- **Dependencies**：T01（`DomainOperation` 类型）；可与 T02 并行
- **Priority**：P0
- **验收点（QA）**：
  - `domainCapabilityDefs` / `starrocksDomainCapabilities` / `pulsarDomainCapabilities` 删除；
  - `DomainCapabilities("starrocks")` 返回 6 项（get_be_configs…rollback_config），label/description 与迁移前一致，`Available` 由类型断言决定；
  - `DomainCapabilities("pulsar")` 返回 8 项；`DomainCapabilities("go-demo")` 返回 nil；
  - 前端 `domain_capabilities` 展示不变。

#### T04 — 回归验证与收尾（6 程序行为回归 + 硬编码清零校验）
- **Source Files**：
  - `internal/controlplane/programs_test.go`（新增：`Context` 字段迁移前后一致性断言）
  - `internal/controlplane/discovery_report_test.go`（新增：6 程序 `Discover` 报告字段一致性断言）
  - `internal/controlplane/runner_persist_test.go`（改/验证：`NewRegistry` 兼容签名不回归）
- **Dependencies**：T02、T03
- **Priority**：P0
- **验收点（QA）**：
  - `go build ./... && go test ./...` 全量通过；
  - 6 程序（go-demo/py-demo/cpp-demo/java-demo/starrocks/pulsar）`Context` 的 `command/size/workers` 与迁移前完全一致；
  - 6 程序 `DiscoveryReport` 的 `capabilities/limitations/domain_capabilities` 与迁移前一致；
  - `grep -rn "switch programID" internal/controlplane/`（非 `_test.go`）为 0。

### 8. Shared Knowledge（跨文件约定）

```
- 语言归一化：唯一入口 adapter.CanonicalLanguage；Manifest.Language/SupportedLanguages 一律用小写
  key（go/python/cpp/java）；programDef.Language 是展示值（Go/Python/C++/Java），仅经 CanonicalLanguage 归一。
- programDef 新字段：ProgramType(service/cli/distributed)、SourceType(binary/docker/source)、
  DomainAdapter(领域 Adapter ID，空=纯语言程序)、ContextConfig(声明式上下文默认值)。
- Context 模板变量：ContextConfig 中字符串 "$demoBin"→r.demoBin、"$workDir"→r.workDir，其余原样。
- 能力常量命名：通用能力 CapXxx（capability 名，snake_case）；领域能力 CapDomainXxx；
  领域操作名（DomainOperation.Name）沿用现有 get_*/collect_*/apply_*/validate_*/rollback_config。
- Adapter ID 约定：go-adapter / python-adapter / cpp-adapter / java-adapter / starrocks-adapter / pulsar-adapter。
- 领域解耦铁律：controlplane 与 adapter（核心）包不得 import starrocks/pulsar/cppadapter/javaadapter/pyadapter/goadapter；
  唯一接线点 internal/adapter/bootstrap + cmd/rsi-web/main.go。
- 组合规则：Primary = DomainAdapter 优先，否则 LanguageAdapter；领域操作与配置回滚始终对 DomainAdapter 做类型断言。
- 错误语义：注册表沿用 ErrAdapterNotFound / ErrAdapterExists / ErrInvalidManifest；无匹配不 panic、返回错误或降级。
```

### 9. Task Dependency Graph

```mermaid
graph TD
    T01[T01 注册中心接线骨架<br/>adapter API + bootstrap]
    T02[T02 controlplane 声明化<br/>+ 组合解析 + main 接线]
    T03[T03 领域能力 Manifest 驱动]
    T04[T04 回归验证与收尾]
    T01 --> T02
    T01 --> T03
    T02 --> T04
    T03 --> T04
```

---

## 附：关键架构决策摘要

1. **领域解耦（铁律）方案**：新增 `internal/adapter/bootstrap` 作为唯一 Composition Root，用
   `RegisterAll()` 实例注册 6 个内置 Adapter；`cmd/rsi-web/main.go` 调用 `bootstrap.Builtins()` 并把
   注册中心注入 `controlplane.NewRegistryWithAdapters()`。`controlplane` 只依赖 `adapter` 包接口
   （`Adapter` / `Manifest` / 领域 `*ComponentAdapter` 接口），**编译期不 import 任何具体领域包**；
   组合通过 `Resolve()` 返回 `Resolution`，领域操作与配置回滚对 `Resolution.DomainAdapter` 做类型断言。
2. **消灭 switch**：`Adapter()`/`Context()`/`domainCapabilityDefs()`/`programMeta()` 四个 switch 全部
   移除；选择逻辑由 `adapter.Registry` 驱动，上下文由 `programDef` 声明驱动。
3. **语言×领域组合**：`Resolve(programID)` 依 `programDef.Language + DomainAdapter` 经
   `ResolveLanguage` + `ResolveDomainByID` 组合，`Primary` 领域优先，保持 6 程序回归不变。
4. **领域能力清单**：元数据迁入各 Domain Adapter 的 `Manifest.DomainOperations`，`DomainCapabilities`
   由 Manifest 驱动，可用性仍由类型断言判定——新增领域系统只需其 Adapter 声明能力即可被前端展示。
