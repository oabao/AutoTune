# PRD（增量）：Adapter 插件化注册中心 — P2 阶段

> 本文档是 P2 阶段的**增量** PRD，仅描述 P2 变更部分，不重写 P0/P1。
> 上游：旧 PRD `docs/prd/plugin-registry-prd.md`（P2 原始 3 条）、P1 增量 PRD `docs/prd/plugin-registry-p1-prd.md`、P1 增量设计 `docs/design/plugin-registry-p1-design.md`、设计文档 `docs/archive/superseded/AdapterSDKAndExperimentWorker详细设计.md` §9（安全隔离）/ §13（插件开发发布规范）/ §14（DB）。
> 说明：P0/P1 已交付——编译期内置插件（bootstrap 唯一接线）+ `Resolve` 语言×领域组合 + 两表落库 + `enabled/disabled/error` 状态机 + `GET /adapters` + enable/disable + `rbac.ActionManageAdapters` + 前端 `/governance/adapters`。本文只补「外部插件」。

---

## 0. 项目信息

| 项 | 内容 |
|---|---|
| Language | 中文（与需求一致） |
| Programming Language | Go 1.22（后端 `internal/`）+ React/TS/Vite/AntD（前端 `web/`）；PostgreSQL（gorm） |
| Project Name | `plugin-registry`（P2 增量） |
| 原始需求复述 | 在 P0/P1「编译期内置插件 + 治理闭环」基础上，新增「外部插件制品与运行时加载」「外部插件容器隔离与权限强制」「插件兼容性门禁」三项，使平台能加载一个**非内置、独立打包**的插件并安全地注册/校验/展示。 |

---

## 1. 产品目标（P2 增量）

**一句话**：把注册中心从「只装编译期内置 Go 包」升级为「能加载独立打包的外部插件，并在加载/注册/调用全链路强制权限与兼容性校验」，同时不把第三方插件直接纳入平台进程（隔离运行）。

**三条可衡量目标**：

1. **端到端加载**：能上传/指定一个非内置、独立打包的外部插件制品，经校验后注册进 `adapter.Registry`，`GET /api/v1/adapters` 可见、`Resolve`/能力发现可按其声明命中，且不修改 RSI Core 任何 switch/接线代码。
2. **权限强制 + 越权审计**：外部插件只被允许调用其 `permission_manifest.allowed_operations` 声明的方法；越权调用 100% 被拒绝并写审计；隔离失败（进程拉起/健康检查失败）可回滚为 `error` 状态，不污染已注册插件。
3. **兼容性门禁**：注册/加载时强制调用 `ValidateCompatibility`（SDK 主版本 / OS / CPU 架构）并持久化结果；不兼容插件 100% 被拒绝注册或标记 `error`，且原因在前端可读。

---

## 2. 用户故事

1. **作为第三方/平台开发者**，我要上传一个独立打包的插件并声明能力与权限清单，平台校验兼容性后注册，之后它能像内置插件一样被 `Resolve`/能力发现选中，**这样**我能不触碰 RSI Core、不进入编译期接线就接入新语言/新领域能力。
2. **作为平台安全负责人**，我要在插件详情里看到外部插件的 `artifact_uri` 与 `permission_manifest` 全量，并确认越权调用被拦截且记审计，**这样**第三方插件无法访问平台未授权的资源（网络/文件系统/敏感方法）。
3. **作为平台运维**，我要在注册/加载时看到兼容性校验结果（SDK 主版本/OS/架构）与 `error` 原因，不兼容插件被拒绝或标 `error`、可重试，**这样**带病插件不会进入生产解析链路。

---

## 3. 实现边界决策建议（产品级落地建议，供架构师拍板）

> 本节是 P2 最关键的增量产出：明确「外部插件」在**当前 Go + 现有容器环境**里哪条路径是「最小可行、能真实端到端验证」的。所有结论均基于下述代码事实。

### 3.0 现有代码事实（依据）

| 事实 | 结论 |
|---|---|
| `go.mod` **无** `google.golang.org/grpc`、**无** docker/containerd/firecracker/OCI SDK（`google.golang.org/protobuf` 仅为间接依赖） | gRPC 需新增依赖 + proto 代码生成；OCI 需引入容器运行时，工程最重 |
| 平台已有 gin（HTTP 服务）与标准库 `net/http`（客户端）；`adapter.Context` / `adapter.Result` **全部字段已带 JSON tag** | HTTP JSON-RPC 零新依赖、可直接复用现有输入输出类型做线协议 |
| `adapter.Adapter` 接口为 **12 个同步方法**（Describe/Discover/ValidateEnvironment/Inspect/DiscoverParameters/ApplyConfiguration/Start/Stop/HealthCheck/CollectMetrics/Benchmark/ValidateCorrectness），输入 `*Context`、输出 `*Result`，无流式/长连接需求 | gRPC 的流式优势在本阶段用不上 |
| `adapter.Manifest` **没有 `PermissionManifest` 字段**；该字段只存在于 `model.AdapterRegistry`（JSONB，内置 nil）与 `AdapterInfo` DTO | P2 必须在 `Manifest` 上补 `PermissionManifest` 字段，否则外部插件无法声明权限 |
| `controlplane.adapter_service.go` 的 `manifestToInfo` 硬编码 `Permissions:"内置（无隔离）"`、`PermissionManifest: nil`；`manifestToRegistry` 硬编码 `ArtifactURI:""`、`PermissionManifest:nil` | P2 需让这两处按「内置/外部」分支填充 |
| `adapter.ValidateCompatibility(m, rt)` 已存在，校验 SDK 主版本 / OS / 架构（OS/架构取自 `Manifest.RuntimeRequirements`） | 兼容性门禁可**直接复用**，无需新写校验逻辑 |
| `adapterEntry` 只存 `adapter Adapter`（进程内实例）；`Registry.Register` 走 `validateManifest` | 外部插件需要一个「实现 `Adapter` 接口的远程代理（remoteAdapter）」接入，复用同一注册表与 `Resolve` |
| `model.AdapterRegistry` 已预留 `artifact_uri`、`permission_manifest` 列；`adapter_capability` 已预留 `input_schema/output_schema/supported_versions/constraints`（P1 全 nil） | P2 落库时直接填充，无需迁移新表结构（仅需新增 `error_reason`/兼容性结果等少量列，见 §4） |

### 3.1 协议：本期先做 **HTTP JSON-RPC**，gRPC/OCI 后续

- **建议**：外部插件以一个**独立进程**暴露 HTTP 端口（或由平台 spawn 后注入端口），平台用一个实现 `Adapter` 接口的 `remoteAdapter` 通过 JSON over HTTP 逐方法转发（`POST /invoke`，body=`{method, context}`，返回 `Result`）。
- **取舍**：
  - **HTTP（推荐本期）**：零新依赖、复用 `Context/Result` 线协议、插件作者门槛最低（任意语言起个 HTTP server 即可）、可被 curl 调试、端到端可验证最快。
  - **gRPC**：类型安全 + 流式，但需新增 `grpc` 依赖、定义 `.proto`（12 方法）、引入 protoc 代码生成（改构建工具链）、插件侧需实现 gRPC server；本阶段 12 个同步短请求/响应无流式需求，性价比低。
  - **OCI 容器**：隔离最强，但需容器运行时 + 镜像仓库 + 拉取/摘要/签名校验，`go.mod` 无 docker SDK，工程最重；且「协议」与「隔离」应解耦，OCI 属于隔离/制品层而非协议层。
- **结论**：HTTP 先落地；gRPC 作为 P2 后续可选增强（同一 12 方法映射即可）；OCI 镜像与真实容器运行时单独成里程碑，不在本期。

### 3.2 隔离：本期用「受限子进程」模拟，不引入真实容器运行时

- **建议**：spawn 外部插件为受限子进程——专用工作目录、独立最小环境变量、默认禁外网（仅 localhost 回环）、资源限制（内存/CPU/超时/最大并发，Linux 用 rlimit/cgroup 视宿主能力）、尽量以低权限用户运行；隔离策略由 `permission_manifest` 驱动。
- **回滚语义**：进程拉起失败 / 健康检查失败 → 插件状态置 `error` + 记录 `error_reason`，**不影响**已注册的内置/其它插件（无全局污染）；可「重试/启用」再拉起。
- **真实 OCI 容器（docker/containerd/firecracker）**：作为 P2 后续/独立里程碑，本期仅预留 `artifact_uri`（OCI 引用格式）与隔离层接口位，不引入真实 registry/运行时。

### 3.3 制品格式：可执行程序包（tar.gz）+ `manifest.json`，本地上传/受控路径，不引入 OCI registry

- **建议**：外部插件 = 一个 tar.gz，内含：`manifest.json`（能力 + 权限 + 兼容性声明）+ 可执行文件（entrypoint，约定如 `bin/plugin`）+ 可选 `checksum`。平台解压到专用目录、校验 SHA256（可选签名 P2 后续）。
- `artifact_uri` 本期存「受控本地/对象存储路径 + 内容哈希」，格式预留 `oci://` 前缀供未来扩展；真实 OCI registry 不在本期。

### 3.4 权限清单（`permission_manifest`）Schema 与校验点

> 对齐 §13.4「所需权限」+ §9 安全隔离，并与 `Adapter` 12 方法对齐。字段名统一 snake_case，全量以 JSONB 落库。

```json
{
  "allowed_operations": ["discover", "inspect", "collect_metrics"],
  "network_access": "none",
  "allowed_hosts": [],
  "filesystem": {
    "read_only": ["/data"],
    "read_write": ["/workspace"],
    "deny": ["/etc", "/root", "/var/run/docker.sock"]
  },
  "allow_shell": false,
  "resource_limits": { "memory_mb": 512, "cpu_cores": 1, "timeout_seconds": 300 }
}
```

- `allowed_operations`：**必填**白名单，取值 ∈ 12 方法名（`describe` 默认放行，其余按需声明）；不声明则默认拒绝调用。
- `network_access`：`none`（默认，禁外网）/ `localhost` / `allowlist`（配合 `allowed_hosts`）。
- `filesystem`：只读/可写/拒绝三类路径，用于隔离层挂载/权限策略；`deny` 至少包含宿主机敏感目录。
- `allow_shell`：默认 `false`（外部插件默认不允许执行宿主 shell）。
- `resource_limits`：作为受限进程的资源上限（超时对同步调用生效）。

**校验点（两处）**：
1. **注册时（静态）**：schema 合法性——未知 key 拒绝、`allowed_operations` 取值必须在 12 方法集合、`deny`/`read_only`/`read_write` 无路径冲突、`resource_limits` 数值合法。
2. **调用时（运行时）**：`remoteAdapter` 在每个方法调用前检查 `allowed_operations`；越权 → 返回结构化 `Result{Status:FAILED, Error:"permission denied: operation not allowed"}` + 写审计（`adapter.permission_denied`）。网络/文件系统由隔离层按清单执行，不属于协议层。

### 3.5 兼容性门禁的失败处理：**静态不兼容 = 拒绝注册；动态失败 = 标记 `error` + 可重试**

| 失败类型 | 判定时机 | 处理 | 原因是否前端可见 |
|---|---|---|---|
| SDK 主版本不匹配 | 注册时（离线） | **硬拒绝**注册（400），不落库/不进 registry | 是（返回体 + 提示） |
| OS / 架构不匹配（插件已声明 supported_os/arch） | 注册时（离线） | **硬拒绝**注册（400） | 是 |
| 未声明 supported_os/supported_arch 的外部插件 | 注册时（离线） | **拒绝**（外部插件强制要求声明 OS/arch，禁止静默通过） | 是 |
| 进程拉起失败 / 健康检查失败 / 运行期越权或崩溃 | 加载时（动态） | **标记 `error`** + 持久化 `error_reason`，可「重试/启用」 | 是 |

> 理由：SDK 主版本不同意味着接口契约不同，OS/arch 不符意味着当前宿主跑不起来，属于「静态可离线判定且不可修复」→ 拒绝更干净、不污染 registry；进程能否真正拉起/健康，只有动态执行才知道 → 用 `error` 表达「已注册但不可用」，符合 P1 预留的 `error` 语义（由「注册/兼容性校验失败」写入）。

---

## 4. 需求池（P2，每条含验收标准）

### P2-1 外部插件制品与运行时加载（Must Have）

**描述**：支持以「独立打包的可执行程序包 + HTTP JSON-RPC 协议」加载外部插件，不限于编译期内置 Go 包。新增 `remoteAdapter` 实现 `adapter.Adapter` 12 方法（HTTP 转发），复用同一 `adapter.Registry`/`Resolve` 链路。制品格式为 tar.gz（含 `manifest.json` + entrypoint + 校验和），本地上传/受控路径，`artifact_uri` 落库（格式预留 `oci://`）。

**实现边界（决策）**：HTTP JSON-RPC（§3.1）+ 受限子进程（§3.2）+ tar.gz 制品（§3.3）。

**验收标准**：
- 上传一个非内置、独立打包的 demo 外部插件（如实现 `discover`/`inspect` 的 Python HTTP 插件）→ 平台解压/校验 → spawn 进程 → 健康检查 → 注册成功，`GET /api/v1/adapters` 列表出现该插件且 `type/version/capabilities` 正确。
- 该插件可被 `ListByCapability`/`Resolve` 按其声明能力命中（不修改任何 RSI Core switch/接线）。
- 外部插件与内置插件在 `Resolve` 组合链路中行为一致：语言型外部插件可被 `ResolveLanguage` 选中；domain 型可被 `ResolveDomainByID` 选中。
- 制品缺失 `manifest.json`、entrypoint 不可执行、SHA256 不符 → 注册失败并返回明确原因，不产生半注册状态。
- `adapter_registry.artifact_uri` 正确持久化（内置仍为空）；`adapter_capability` 的 `input_schema/output_schema/supported_versions/constraints` 从外部 `manifest.json` 填充（内置仍 nil）。

### P2-2 外部插件隔离与权限强制（Must Have）

**描述**：外部插件运行于受限子进程（专用目录、最小环境、默认禁外网、资源限制、低权限用户，§3.2）；`permission_manifest` 在注册时静态校验 + 调用时运行时校验，越权调用拒绝并记审计（对齐 §9/§13.2）。

**实现边界（决策）**：受限子进程模拟隔离（§3.2）+ 权限清单 schema/校验点（§3.4）。真实容器运行时不在本期。

**验收标准**：
- 注册时校验 `permission_manifest`：未知 key、非法操作名、路径冲突、非法资源限制均被拒绝并返回具体字段错误。
- 运行时强制：构造一个 `allowed_operations:["discover","inspect"]` 的插件，平台调用其 `ApplyConfiguration`/`Start` → 返回 `FAILED` 结构化错误（`permission denied`），**不**实际转发到插件进程。
- 越权调用写审计日志（`adapter.permission_denied`，含 adapter_id / operation / 时间），可在审计视图/日志中检索。
- 隔离失败回滚：进程拉起失败或健康检查超时 → 插件置 `error` 并记录 `error_reason`；已注册的其它插件（内置/外部）状态与解析结果不受影响（无全局污染）。
- 默认禁外网：外部插件在未声明 `network_access:allowlist` 时，访问非 localhost 被隔离层阻断（或等价证明）。
- 内置插件仍显示「内置（无隔离）」、无 `permission_manifest`，行为与 P1 完全一致（回归不破坏）。

### P2-3 插件兼容性门禁（Must Have）

**描述**：注册/加载时强制调用 `adapter.ValidateCompatibility`（SDK 主版本 / OS / 架构），结果持久化，前端展示；失败按 §3.5 分层处理（静态不兼容拒绝、动态失败标 `error`）。

**实现边界（决策）**：复用现有 `ValidateCompatibility`（§3.0）；失败处理分层（§3.5）。

**验收标准**：
- 注册外部插件时，`ValidateCompatibility` 被强制调用：SDK 主版本不一致 → 拒绝注册（400，含 `SDK 版本不兼容: adapter=x runtime=y` 类原因）；OS 或架构不支持 → 拒绝注册并给出「需要 vs 实际」原因。
- 外部插件未声明 `supported_os`/`supported_arch` → 拒绝注册并提示「外部插件必须声明 OS/架构」。
- 校验结果持久化：`adapter_registry` 新增兼容性结果/`error_reason` 字段（或等价 JSONB），重启后不丢；`GET /api/v1/adapters/:id` 返回该结果。
- 动态失败（进程拉起失败/健康检查失败）→ 状态 `error` + 原因持久化，前端可见并可「重试/启用」。
- 兼容的插件注册成功后状态为 `enabled`（或被禁用策略覆盖），`Resolve` 正常命中；不兼容插件**不得**出现在 `Resolve`/`ListBy*` 的 enabled 结果中。

---

## 5. UI 设计稿（文字描述，增量）

### 5.1 「注册插件」入口（P1 预留的右上角按钮启用）

- 插件管理页顶部右侧「注册插件」按钮（主色），点击打开**抽屉/弹窗表单**，字段：
  - `adapter_id`（必填，唯一校验）、`name`、`type`（generic/language/domain 下拉）、`version`、`sdk_version`、`language`（language/domain 时必填）、`capability_level`（L0~L4）、`capabilities`（多选 Tag）。
  - **制品**：二选一——「上传 tar.gz」或「填写 artifact_uri」；上传后展示文件名 + SHA256 + 大小。
  - **权限清单**：`permission_manifest` 用结构化表单 + 可切「JSON 编辑」；默认 `allowed_operations` 为空（全拒）、`network_access:none`、`allow_shell:false`，含「一键填充安全默认」按钮。
  - **兼容性声明**：`supported_os` / `supported_arch` 多选（外部插件必填）。
- 提交 → `POST /api/v1/adapters`；失败在表单顶部展示原因（含兼容性错误详情）；成功关闭抽屉、列表刷新并高亮新行。

### 5.2 插件详情抽屉扩展

在 P1 详情抽屉基础上新增三个区块：

1. **制品（Artifact）**：`artifact_uri`、内容哈希、制品大小、上传时间（内置插件显示「内置（无制品）」）。
2. **权限清单（Permission Manifest）**：结构化展示 `allowed_operations` / `network_access` / `filesystem` / `allow_shell` / `resource_limits`；内置插件显示「内置（无隔离）」。
3. **兼容性状态（Compatibility）**：`SDK 主版本` / `OS` / `架构` 逐项显示「✓ 兼容 / ✗ 不兼容」+ 校验时间 + 原因；`error` 状态插件额外展示 `error_reason`。

### 5.3 `error` 状态展示

- 列表 `status` 列：红色点 +「错误」，悬停/点击展示 `error_reason`（Tooltip 或抽屉内）。
- `error` 行操作按钮：`启用（重试）`——触发重新拉起 + 健康检查 + 重新 `ValidateCompatibility`；成功转 `enabled`，失败保留 `error` 并刷新 `error_reason`。
- 兼容性不兼容但被拒绝注册的插件**不出现在列表**（因未注册），其失败原因在「注册插件」表单内展示。

---

## 6. 待确认问题

1. **隔离层边界**：本期是否确认用「受限子进程（OS 级 rlimit/独立目录/禁外网/低权限用户）」模拟隔离，**不引入**真实容器运行时（docker/containerd/firecracker）？若宿主为 macOS/无 Linux namespace，禁网/资源限制的兜底程度如何约定（「尽力而为」还是「无法保证则不加载」）？
2. **HTTP 插件接口契约**：`remoteAdapter` 的线协议是否统一为 `POST /invoke`，`body={method, context}` → 返回 `Result`？超时/重试/幂等如何约定（`ApplyConfiguration` 已要求幂等）；插件进程的端口/发现方式（平台分配端口 vs 插件自报）由谁定？
3. **权限清单粒度**：本期 `allowed_operations` 是否只到 12 方法粒度即可（不做参数级/数据级权限）？`filesystem.deny` 的最小必含集合（如 `/etc` `/root` `/var/run/docker.sock`）是否需平台强制兜底，即使插件未声明？
4. **兼容性失败策略确认**：是否认可「SDK 主版本/OS/架构 = 硬拒绝注册；动态拉起/健康检查失败 = 标 `error` 可重试」的分层？还是希望兼容性失败统一「标记 error + 降级」（允许注册但不可解析）？
5. **制品与真实 registry**：本期制品是否确认走「tar.gz 本地上传/受控路径 + SHA256」，**不引入**真实 OCI registry？`artifact_uri` 的 `oci://` 前缀仅作格式预留？
6. **`error_reason` 与兼容性结果持久化**：确认在 `adapter_registry` 新增 `error_reason`（TEXT）与兼容性结果（JSONB，含 sdk/os/arch 逐项 + 校验时间）两列（或等价方案），并同步 `AdapterInfo` DTO？是否有更偏好的存储方式？
