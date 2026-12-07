# PRD（增量）：Adapter 插件化注册中心 — P1 阶段

> 本文档是 P1 阶段的**增量** PRD，仅描述 P1 变更部分，不重写 P0。
> 上游：旧 PRD `docs/prd/plugin-registry-prd.md`；架构 `docs/design/plugin-registry-design.md`；
> 设计文档 `docs/archive/superseded/AdapterSDKAndExperimentWorker详细设计.md` §14。
> 说明：P0 已交付——`internal/adapter/bootstrap` 唯一接线层、`Resolve`（语言×领域组合）、4 处 switch 删除、领域能力 Manifest 驱动；`adapter.Registry` 为内存态注册中心。

---

## 0. 项目信息

| 项 | 内容 |
|---|---|
| Language | 中文（与需求一致） |
| Programming Language | Go（后端 `internal/`）+ React/TS/Vite/AntD（前端 `web/`）；PostgreSQL（`gorm`） |
| Project Name | `plugin-registry`（P1 增量） |
| 原始需求复述 | 在 P0「内存态注册中心 + 编译期内置插件」基础上，补齐「插件可观测（前端管理页）」「注册信息跨重启不丢（DB 落表）」「插件可启停（状态机）」「查询/控制 API」四项治理能力。 |

---

## 1. 产品目标（P1 增量）

**一句话**：把 P0 的「只读内存注册中心」升级为「可观测 + 可持久化 + 可启停」的插件治理闭环，使平台运维无需改代码即可看到全部 Adapter、灰度启停、并在重启后保留注册信息与状态。

**三条可衡量目标**：

1. **可观测**：前端新增「插件管理页」，一次性展示全部 6 个内置 Adapter 的 `adapter_id / type / version / capabilities / status / permissions`，支持按 `type / language / status` 筛选与详情查看。
2. **跨重启不丢**：`adapter_registry` 与 `adapter_capability` 两表落库（对齐 §14），服务重启后插件注册元数据与 `status` 完整恢复，前端展示与内存态一致。
3. **可启停**：每个 Adapter 具备 `enabled / disabled / error` 状态；被停用的 Adapter 不再被 `Resolve` 命中，前端/API 控制幂等生效，停用/启用即时反映到解析结果。

---

## 2. 用户故事

1. **作为平台运维**，我要在「插件管理页」看到所有 Adapter 的 id/类型/版本/能力/状态/权限，并能按类型、语言、状态筛选，**这样**我能快速定位某个插件当前是否健康、声明了哪些能力。
2. **作为平台运维**，我要能一键停用某个 Adapter（如某个领域 Adapter 连接异常），停用后相关程序的解析自动降级或报「无可用 Adapter」，**这样**我能隔离问题插件而不影响平台其它能力。
3. **作为平台运维**，我要在服务重启后仍看到之前的插件启用/停用状态，**这样**灰度决策不会因重启而丢失、无需每次手动重新停用。
4. **作为平台开发者**，我要通过 `GET /api/v1/adapters` 拿到与前端列表字段一一对应的结构化数据，并通过 enable/disable 接口幂等控制插件，**这样**前端与第三方工具都能以同一套 API 做插件治理。

---

## 3. 需求池（P1，每条含验收标准）

### P1-1 前端「插件管理页」（Should Have）

- 描述：`web/` 新增插件管理页，列表展示所有 Adapter，支持筛选、启用/停用、详情抽屉。数据来自 P1-4 的 `GET /api/v1/adapters`。
- 验收标准：
  - 列表列含 `adapter_id / type / version / capabilities / status / permissions`，其中 `capabilities` 以 Tag 展示（`Cap*` 常量映射中文可读标签），`status` 以色点+文案展示（enabled=绿 / disabled=灰 / error=红）。
  - 筛选栏含 `type`（language/domain/generic）、`language`、`status` 三个下拉；筛选即时生效且与后端过滤参数一致。
  - 「停用/启用」按钮带二次确认；操作后状态即时刷新（乐观更新 + 失败回滚），不整页刷新。
  - 「详情」抽屉展示完整 Manifest：SDK 版本、能力分级 L0~L4、支持语言/程序类型、`DomainOperations`（领域操作）、`ParameterSchemas` / `MetricSchemas` / `RuntimeRequirements` 摘要；`permissions` 对内置插件显示「内置（无隔离）」。
  - 数据加载失败显示可重试的错误态；空列表显示空态（但内置插件场景不应为空）。

### P1-2 数据库落表 `adapter_registry` + `adapter_capability`（Should Have）

- 描述：新建两表对齐 §14，启动时将内存态 `adapter.Registry` 的 Manifest 元数据 upsert 落库，并用 DB 中的 `status` 覆盖内存态，实现「注册信息 + 状态」跨重启不丢。实例仍由 `bootstrap.Builtins()` 编译期注册（内置插件无法从 DB 重建 Go 实例）。
- 字段对齐（§14 → `Manifest`）：
  - `adapter_registry`：`id`→`Manifest.AdapterID`、`name`→`Manifest.Name`、`type`→`Manifest.Type`、`version`→`Manifest.Version`、`api_version`→`Manifest.SDKVersion`、`capabilities`→`Manifest.Capabilities`(JSONB)、`supported_targets`→`Manifest.SupportedProgramTypes`(JSONB，**命名不一致需映射**)、`supported_languages`→`Manifest.SupportedLanguages`(JSONB)、`permission_manifest`（内置留空，P2 使用）、`status`（新增列）、`created_at`；`artifact_uri` 内置插件留空（P2 OCI）。
  - `adapter_capability`：`adapter_id`→`Manifest.AdapterID`、`capability_name`→ 每个 `Capabilities` 项；`input_schema / output_schema / supported_versions / constraints` 为 Manifest 未覆盖的增量字段（见 §6 待确认 4）。
- 验收标准：
  - `store.Migrate` 后生成 `adapter_registry` 与 `adapter_capability` 两表，字段与 §14 一致（含 `status` 与 `created_at`）。
  - 服务启动后，`adapter_registry` 至少含 6 行（go/python/cpp/java/starrocks/pulsar-adapter），`capabilities` 等 JSONB 列可反序列化回 `[]string`。
  - 停用某 Adapter → 重启服务 → `status` 仍为 `disabled`（跨重启不丢）。
  - 落库幂等：重复启动不产生重复行、不覆盖用户手动设置的状态。

### P1-3 插件状态机 `enabled / disabled / error`（Should Have）

- 描述：`adapter.Registry` 的内存条目增加 `status` 字段（默认 `enabled`）；被停用的 Adapter 不再被 `Resolve` / `ListBy*` / `Get`（或明确返回「已停用」）命中。状态变更需失效 `controlplane.Registry` 的 `Resolve` 缓存。
- 验收标准：
  - `status` 三态合法：`enabled / disabled / error`；非法状态被拒绝。
  - 停用 `starrocks-adapter` 后，`Resolve("starrocks")` 不再返回该 Domain Adapter（返回「无可用 Adapter」或降级为仅语言 Adapter，不 panic）；重新启用后恢复正常。
  - 停用某语言 Adapter 后，该语言程序的 `Resolve` 返回明确错误/降级提示，`ListByLanguage`/`ListByCapability`/`ListByType` 均不再命中。
  - `Resolve` 缓存失效：状态变更后下一次 `Resolve` 立即反映新状态（不能返回旧缓存结果）。
  - `error` 状态可由「注册/兼容性校验失败」写入（本期内置插件默认 `enabled`，`error` 仅预留），前端能正确展示红色错误态。

### P1-4 插件查询/控制 API（Should Have）

- 描述：改造现有 `GET /api/v1/adapters` 为「内存态注册中心 + DB 状态」统一数据源，新增 `POST /api/v1/adapters/:id/enable` 与 `POST /api/v1/adapters/:id/disable`。
- 验收标准：
  - `GET /api/v1/adapters` 支持 `type` / `language` / `status` 三个 query 过滤；返回结构与前端列表字段一一对应（`adapter_id / type / version / capabilities / status / permissions / supported_languages / ...`）。
  - `POST /api/v1/adapters/:id/enable` 与 `/disable` 幂等（对已启用 Adapter 再 enable 返回 200 不报错；对不存在 id 返回 404）。
  - 控制接口需权限（复用 `rbac.ActionManageModels` 或新增 `ActionManageAdapters`，见 §6），未授权返回 403。
  - 控制动作写入审计日志（`adminSvc.Audit("system", "adapter.enable/disable", id, ...)`）。
  - 数据库不可用时，`GET /api/v1/adapters` 仍可从内存态返回列表（降级，不 500）；控制接口可返回 503「数据库不可用」。

---

## 4. UI 设计稿（插件管理页，文字描述）

- **顶部**：标题「插件管理」+ 说明文案「内置插件由启动时自动注册，此处提供状态查询与启停」；右侧暂不提供「注册插件」按钮（外部插件上传属 P2）。
- **筛选栏**：三个下拉——`type`（全部 / language / domain / generic）、`language`（全部 / go / python / cpp / java）、`status`（全部 / enabled / disabled / error）；右侧「刷新」按钮。
- **列表列**：
  | adapter_id | type | version | language | capabilities | status | permissions | 操作 |
  |---|---|---|---|---|---|---|---|
  | go-adapter | language | 1.0.0 | go | 源码分析/构建/… | ● 启用 | 内置（无隔离） | 停用 · 详情 |
  | python-adapter | language | 1.0.0 | python | … | ● 启用 | 内置（无隔离） | 停用 · 详情 |
  | cpp-adapter | language | 1.0.0 | cpp | … | ● 启用 | 内置（无隔离） | 停用 · 详情 |
  | java-adapter | language | 1.0.0 | java | … | ● 启用 | 内置（无隔离） | 停用 · 详情 |
  | starrocks-adapter | domain | 1.0.0 | cpp | Compaction 指标/查询 Profile/配置回滚/… | ● 启用 | 内置（无隔离） | 停用 · 详情 |
  | pulsar-adapter | domain | 1.0.0 | java | 消息完整性/故障恢复/Broker 指标/… | ● 启用 | 内置（无隔离） | 停用 · 详情 |

- **capabilities**：Tag 展示，`Cap*`/`CapDomain*` 常量映射中文标签，过多折叠为「+N」。
- **status**：色点 + 文案（启用=绿、停用=灰、错误=红）。
- **permissions**：内置插件统一显示「内置（无隔离）」；P2 起外部插件显示 `permission_manifest` 摘要。
- **操作**：状态为 `enabled` 时显示「停用」，`disabled` 时显示「启用」，`error` 时显示「启用（重试）」；均二次确认；「详情」打开右侧抽屉展示完整 Manifest。

---

## 5. 与旧 PRD P1 的差异 / 细化说明（基于 P0 已交付代码）

1. **数据源统一为 `adapter.Registry`**：旧 PRD P1-1 未明确数据源。当前代码里 `GET /api/v1/adapters` 走 `adminSvc.ListAdapters()` → `model.Adapter`（表 `adapters`），而 `EnsureAdapter` 是按 `reg.Programs()` 的 6 个程序 ID 写 `adp_<program>`，**与真实的 `bootstrap.Builtins()` 6 个 Adapter Manifest 脱节**（programID 如 `go-demo` ≠ adapter_id `go-adapter`）。P1 必须将查询/控制 API 的数据源切到真实 `adapter.Registry`（6 个 manifest），否则前端展示的是「程序伪 Adapter」而非「注册中心 Adapter」。
2. **`model.Adapter` 与 §14 表结构不一致**：现有 `adapters` 表字段（`adapter_name/adapter_type/adapter_version/image_uri/image_digest/signature/...`）与 §14 `adapter_registry`（`name/type/version/api_version/artifact_uri/permission_manifest/supported_targets/...`）不一致。P1 需新建 §14 两表并明确与旧 `adapters` 表的去留/迁移关系（见 §6 待确认 2）。
3. **状态字段是全新能力**：P0 的 `Manifest` 与 `adapterEntry` 均无 `status`，`Registry.Resolve` 有缓存（`resolutions map`）。P1-3 需同时补「状态字段 + Resolve/ListBy* 过滤 + 缓存失效」三件事，旧 PRD 仅笼统写「不再被 Resolve 命中」。
4. **控制接口权限**：现有控制类接口用 `controlplane.RequireAuth() + RequirePermission(rbac.ActionManageModels)`；当前无 `ActionManageAdapters`，P1 需决定复用或新增权限点（见 §6）。

---

## 6. 待确认问题

1. **状态机持久化方式**：内置 Adapter 是编译期 Go 实例（含连接配置、类型断言），DB 无法重建实例。建议采用「启动时 `bootstrap.Builtins()` 注册实例 + DB 只持久化注册元数据快照与 `status`，启动时用 DB `status` 覆盖内存态」，而非「DB 全量重建 registry」。是否认可该「实例编译期、状态持久化」模型？
2. **与现有 `model.Adapter` 实体 / `EnsureAdapter` 的关系**：当前 `adapters` 表（`model.Adapter`）+ `EnsureAdapter` 按 ProgramID 写伪 Adapter 行，与真实注册中心脱节且字段与 §14 不一致。P1 是**废弃/停用** `EnsureAdapter` 与旧 `adapters` 表，统一迁移到 `adapter_registry`（真实 manifest），还是保留旧表只做并列展示？需明确迁移策略。
3. **停用语义**：是「软停用（仅前端隐藏 + 不参与新 `Resolve`，但已缓存的 `Resolution` 与进行中任务不受影响）」还是「硬停用（立即从 `Resolve`/`ListBy*` 排除 + 失效缓存，进行中任务下次解析即降级）」？建议「硬停用 + 失效缓存」，但需确认对进行中优化任务的影响边界。
4. **`adapter_capability` 与 Manifest 的重复存储**：`Manifest.Capabilities / DomainOperations` 已在代码声明，`adapter_capability` 表若再存一份 `capabilities` 会造成双源漂移。建议 `adapter_capability` 只落 `Manifest` 未覆盖的增量字段（`capability_name` + `input_schema/output_schema/supported_versions/constraints`），`capabilities` 列表本身以 `Manifest` 为准（`adapter_registry.capabilities` 为展示快照）。是否同意「以 Manifest 为唯一能力源、表只存增量 Schema/约束」？
