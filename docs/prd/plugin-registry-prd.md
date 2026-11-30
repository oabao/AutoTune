# PRD：Adapter 插件化注册中心体系

## 0. 项目信息

| 项 | 内容 |
|---|---|
| Language | 中文（与需求一致） |
| Programming Language | Go（后端，现有栈）+ React（前端 rsi-web） |
| Project Name | `plugin-registry` |
| 原始需求复述 | 「这些特性的 adapter，以后增加新的模块要怎么管理？」——期望加新模块（新的语言/领域系统/程序）时，不再改核心 switch，而是「写一个 Adapter 包 + 注册一行 + 声明能力」，平台自动发现、按能力选择、自动组合。 |

---

## 1. 产品目标

**一句话**：将 RSI 平台从「核心代码里 `switch programID` 硬编码选 Adapter」演进为「统一 Adapter 注册中心 + 按能力/语言/类型选择 + 语言与领域 Adapter 自动组合」的插件化接入体系，使新增模块的改动收敛为「1 个 Adapter 包 + 1 行注册 + 1 份能力声明」。

**三条可衡量目标**：

1. **核心零改动接入**：新增一门语言 / 一个领域系统 / 一个程序，只需新增 Adapter 包并注册，`internal/controlplane/programs.go` 与 `component.go` 中的 `switch programID`（`programDef` 列表、`Adapter()`、`Context()`、`domainCapabilityDefs()` 共 4 处硬编码）不再需要任何修改。
2. **注册中心单事实源**：`internal/adapter.Registry`（已实现 Register/Get/List/ListByLanguage/ListByCapability/ValidateCompatibility）成为唯一事实来源，`internal/controlplane.Registry` 的 Adapter 选择、Context 生成、领域能力发现全部改由它驱动，硬编码 switch 相关代码删除 100%（仅保留测试中的断言）。
3. **自动组合闭环**：平台能对目标程序自动完成「语言 Adapter + 领域 Adapter」组合（如 StarRocks = C++ 语言 + StarRocks Domain；Pulsar = Java 语言 + Pulsar Domain），并生成接入能力报告（可用能力 / 受限能力 / L0~L4 分级）；现有 6 个程序（go/py/cpp/java demo、starrocks、pulsar）功能回归全部通过。

---

## 2. 用户故事

1. **作为平台开发者**，我要接入一门新语言（例如 Rust），只需写一个 Rust Language Adapter 包（复用 sourceutil 语言无关引擎）并注册一行，平台即可按语言自动选中它，**这样**我不用触碰核心 `Adapter()` switch。
2. **作为平台开发者**，我要接入一个新领域系统（例如 Kafka），只需写一个 Domain Adapter 包并在 Manifest 里声明领域能力，平台自动发现并把它与对应语言 Adapter 组合，**这样**领域知识不进入 RSI Core。
3. **作为平台运维**，我要在插件管理页看到所有已注册 Adapter 的 `adapter_id / type / version / capabilities / status / 权限`，并能启用/停用某个 Adapter，**这样**我能安全地灰度插件、隔离有问题的插件。
4. **作为接入用户**，我在接入一个新程序时，平台按「程序类型 → 语言 → 领域」自动匹配并组合 Adapter，生成接入能力报告，**这样**我一眼就知道哪些优化能力可用、哪些受限（如只给二进制就只能做运行时/参数优化）。
5. **作为平台安全负责人**，我要看到每个（外部）插件的权限清单与隔离级别，并在加载/注册时强制做 SDK/API/OS/架构兼容性校验，**这样**第三方插件不会越权访问平台敏感资源。

---

## 3. 需求池

### P0 — 注册中心接线替代硬编码 switch + 按能力选择（Must Have）

**P0-1 注册中心成为唯一事实来源**
- 描述：`internal/adapter.Registry` 成为 Adapter 选择与能力查询的唯一来源；`controlplane.Registry` 持有该实例并委托查询，废弃其内部 `adapters map + switch`。
- 验收标准：`controlplane.Registry.Adapter(programID)` 不再包含 `switch programID`；`grep -rn "switch programID" internal/controlplane/` 返回 0 条（测试除外）。

**P0-2 Adapter 工厂注册化**
- 描述：各语言/领域 Adapter 通过「构造器 + Manifest」在启动时注册（`reg.Register(goadapter.New())`、`reg.Register(starrocks.New(...))` 等）。每个 Adapter 的 Manifest 声明 `type / language / capabilities / supported_languages`。
- 验收标准：新增 Adapter 只需新增一个 `Register` 调用 + 一个包，不改 controlplane 核心；注册重复/非法 Manifest 时返回 `ErrAdapterExists` / `ErrInvalidManifest`。

**P0-3 按能力/语言/类型选择 + 自动组合**
- 描述：新增选择/组合接口（如 `Resolve(requirements)` 或 `ListByLanguage` + `ListByCapability` 组合），根据目标程序的 `language + program_type + 所需 capability` 选出语言 Adapter 与领域 Adapter 并组合成一个「程序接入单元」。
- 验收标准：`starrocks` 解析出 C++ 语言 Adapter + StarRocks Domain Adapter；`pulsar` 解析出 Java 语言 Adapter + Pulsar Domain Adapter；`go-demo` 只解析出 Go 语言 Adapter（无领域）且不报错。

**P0-4 Context 声明化**
- 描述：程序上下文（`command / size / workers` 等）从 `Context()` 的 switch 硬编码改为 `programDef` 声明配置 + 语言 Adapter 默认值合成；`Context()` 由 program 声明驱动。
- 验收标准：新增程序时 Context 无需新增 switch 分支；现有 6 个程序的 Context 字段（command/size/workers）与迁移前完全一致。

**P0-5 领域能力自动发现去硬编码**
- 描述：领域能力清单由 Domain Adapter 的 `Manifest.Capabilities`（已含 `CapDomain*` 常量）驱动，删除 `component.go` 中 `domainCapabilityDefs()` 的 `switch programID`；「能力是否可用」仍由类型断言（`StarRocksComponentAdapter` / `PulsarComponentAdapter`）判断。
- 验收标准：`DomainCapabilities(programID)` 不再依赖 programID 硬编码映射；新增领域系统只需其 Domain Adapter 在 Manifest 声明能力即可被前端动态展示。

### P1 — 插件制品 / 数据库落表 / 前端插件管理页（Should Have）

**P1-1 插件管理页（rsi-web）**
- 描述：前端新增「插件管理」页，列表展示所有已注册 Adapter，支持启用/停用；数据来自后端插件查询 API。
- 验收标准：列表字段含 `adapter_id / type / version / capabilities / status / 权限`；点击启用/停用后状态即时更新并持久化；详见 §4 UI 设计。

**P1-2 数据库落表**
- 描述：按设计文档 §14 建 `adapter_registry`（id/name/type/version/api_version/artifact_uri/capabilities/supported_targets/supported_languages/permission_manifest/status/created_at）与 `adapter_capability`（id/adapter_id/capability_name/input_schema/output_schema/supported_versions/constraints）两张表，启动时将内存 registry 落表、并支持从表重建。
- 验收标准：重启服务后插件列表与状态不丢失；`adapter_registry.status` 与前端展示一致。

**P1-3 插件状态机**
- 描述：Adapter 增加 `status`（enabled/disabled/error）；被停用的 Adapter 不再被 `Resolve`/`ListByLanguage`/`ListByCapability` 命中。
- 验收标准：停用某语言 Adapter 后，解析该语言程序返回「无可用 Adapter」或降级提示，不 panic。

**P1-4 插件查询/控制 API**
- 描述：新增 `GET /api/v1/adapters`（列表，支持 type/language/status 过滤）、`POST /api/v1/adapters/{id}/enable`、`POST /api/v1/adapters/{id}/disable`。
- 验收标准：API 返回结构与前端列表字段一一对应；幂等（重复 enable 不报错）。

### P2 — 外部插件容器隔离 / 权限清单 / 运行时插件加载（Nice to Have）

**P2-1 外部插件制品与运行时加载**
- 描述：支持外部插件以 OCI 镜像 / gRPC / HTTP 协议形式加载（设计文档 §13.3），不限于编译期内置 Go 包。
- 验收标准：能加载一个非内置、独立打包的插件并正常注册到 registry。

**P2-2 外部插件容器隔离与权限强制**
- 描述：外部插件运行于独立容器/受限进程，权限清单（permission_manifest）强制校验，越权调用被拒绝并记录审计日志（设计文档 §13.2、§9）。
- 验收标准：外部插件尝试访问未声明权限的资源时被拦截；隔离失败可回滚、不污染平台。

**P2-3 插件兼容性门禁**
- 描述：注册/加载时强制调用 `ValidateCompatibility`（SDK 主版本 / OS / CPU 架构）并持久化校验结果，前端展示兼容性状态。
- 验收标准：不兼容插件被拒绝注册或标记为 `error` 状态并给出原因。

---

## 4. UI 设计稿（文字描述）

### 4.1 插件管理页

- **顶部**：页面标题「插件管理」+ 右侧「注册插件」按钮（P2 外部插件上传入口，P0/P1 内置插件由启动时自动注册，展示只读 + 启停）。
- **筛选栏**：按 `type`（language / domain / generic）、`language`、`status`（enabled / disabled / error）下拉筛选。
- **列表列**：
  | adapter_id | type | version | language | capabilities | status | permissions | 操作 |
  |---|---|---|---|---|---|---|---|
  | go-adapter | language | 1.0.0 | Go | 源码分析/构建/… | 启用 | 内置（无） | 停用 · 详情 |
  | starrocks-adapter | domain | 1.0.0 | C++ | Compaction 指标/查询 Profile/配置回滚/… | 启用 | BE 配置读写 | 停用 · 详情 |
  | pulsar-adapter | domain | 1.0.0 | Java | 消息完整性/故障恢复/Broker 指标/… | 启用 | Broker 配置读写 | 停用 · 详情 |

- **capabilities**：以标签（Tag）形式展示，`Cap*` 常量映射为中文可读标签（复用 `capabilityLabel`），过多时折叠 +「+N」。
- **status**：色点 + 文案（启用=绿、停用=灰、错误=红）。
- **permissions**：权限清单摘要（内置插件显示「内置（无隔离）」；外部插件显示其 permission_manifest 摘要）。
- **操作**：启用/停用按钮（二次确认）；「详情」抽屉展示完整 Manifest（SDK 版本、能力分级 L0~L4、支持语言/程序类型/OS/架构、参数/指标 Schema）。

### 4.2 接入新程序流程（向导式）

1. **步骤 1 · 程序信息**：输入/选择目标程序（名称、程序类型 executable/service/distributed_application/…、源码位置或二进制路径、主语言可手动指定）。
2. **步骤 2 · 语言匹配**：平台按语言自动匹配 Language Adapter，展示「已匹配：Go Adapter（v1.0.0）」；无匹配时提示「该语言暂无 Adapter，可降级为通用运行时/参数优化」。
3. **步骤 3 · 领域组合**：根据程序类型/名称自动匹配 Domain Adapter（可选），展示「已组合：StarRocks Domain Adapter」，允许手动切换/移除。
4. **步骤 4 · 能力报告**：生成接入能力报告——列出「可用能力」（语言能力 + 领域能力）、「受限能力」（如缺少 L3 源码优化、缺少 L4 分布式联合调优）、「能力分级 L0~L4」概览，并给出可执行的优化路径建议。

---

## 5. 待确认问题

1. **外部插件是否本期做？** P0/P1 仅覆盖内置 Go 插件注册接线 + 管理页；外部插件（独立容器/受限进程、gRPC/HTTP 协议）是否明确推迟到 P2？
2. **插件制品格式**：P0/P1 建议先采用「纯 Go 内置包 + 编译期注册」，OCI 容器镜像/独立制品留给 P2——是否同意暂不引入 OCI？
3. **能力编排的复杂度边界**：本期「自动组合」是否只支持「语言 + 领域」两层叠加（一对一），还是需要拆出 Runtime/Benchmark Adapter 的多 Adapter 链式编排（设计文档 §2.1 五类 Adapter）？建议本期先限定「语言 + 领域」两层，避免过度设计。
4. **数据库表是否本期建**：P1 落表（`adapter_registry`/`adapter_capability`）是否本期做，还是先用内存 registry + 前端只读展示？若做，是否沿用现有 PostgreSQL（对齐 §14），还是复用现有持久化层（`persist.go`）？
5. **能力缺口降级策略**：当所需能力无任何 Adapter 声明时，是硬失败，还是按设计原则 §1.3「可降级」回退到通用 Adapter 并明确提示受限？建议采用「降级 + 报告提示」，需确认。
