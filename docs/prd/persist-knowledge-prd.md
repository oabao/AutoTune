# PRD：知识库 / 产物 / Worker 状态持久化

> 本 PRD 描述 RSI 平台「核心运行态跨重启不丢」能力补强，把 knowledge、artifact、worker 三个包从「内存态 / 半内存态」升级为「真实持久化 + 启动时从 DB 重建」。
> 上游：`internal/knowledge/store.go`、`internal/artifact/artifact.go`、`internal/worker/worker.go`、`internal/store/repository.go`、`internal/store/db.go`、`internal/controlplane/persist.go`、`internal/model/`。
> 分支：`feature/persist-knowledge`。

---

## 0. 项目信息

| 项 | 内容 |
|---|---|
| Language | 中文（与需求一致） |
| Programming Language | Go 1.22 + GORM + PostgreSQL（后端 `internal/`）；前端无新增 |
| Project Name | `persist-knowledge` |
| 原始需求复述 | 让平台的核心状态（知识库条目、产物索引、Worker 注册状态）跨重启不丢，从「内存态/半内存态」升级为「真实持久化 + 启动时从 DB 重建」。 |

---

## 1. 产品目标

**一句话**：让知识库条目、产物元数据索引、Worker 注册信息从「重启即丢」变为「落库 + 启动重建」，平台重启后核心状态可恢复、可列举、可检索。

**三条可衡量目标**：

1. **重启一致性**：服务重启后，`GET /api/knowledge`、`GET /api/artifacts`、`GET /api/workers` 返回的条目集合与重启前一致（knowledge/artifact 全字段一致；worker 的 id/能力/标签/资源总额一致，`status` 按语义重置为 `OFFLINE`）。
2. **零数据丢失**：knowledge 的 `Create/Deprecate`、artifact 的 `Save` 在 DB 落库成功后才视为成功；重启后能从 DB 100% 重建内存态，无条目丢失、无重复。
3. **无行为回归 + 可降级**：现有 knowledge/artifact/worker 包单测（`repo=nil` 路径）保持通过；生产在 DB 不可用时降级为纯内存态（读接口不 500），DB 恢复后自动重连/重建。

---

## 2. 用户故事

1. **作为平台使用者**，我要在服务重启后仍能看到之前沉淀的知识条目与已生成的实验产物列表，**这样**我积累的优化结论不会因一次重启而消失。
2. **作为平台运维**，我要在重启后仍能看到 Worker 池的注册名单（有哪些节点、什么能力），并明确知道「这些节点当前已离线、等待重新心跳」，**这样**我能区分「节点从未注册」与「节点掉线」两种情况。
3. **作为平台开发者**，我要复用现有 `store.Repository` + `store.Migrate` 基建给三个包接 DB（repo 可传 nil 以保留纯内存测试路径），**这样**接持久化不需要另起一套存储框架。
4. **作为平台使用者**，我要能在 DB 短暂不可用时仍正常创建任务、浏览（内存降级），**这样**平台可用性不被数据库单点拖垮。

---

## 3. 三个包的持久化语义结论（核心判断）

### 3.1 knowledge —— 全量落库（DB 为权威，内存为查询缓存）

- **结论**：knowledge 条目是平台积累的**核心资产**，应**全量持久化**，所有字段（含嵌套 `Scope` / `Evidence` / `Confidence`）落库。
- **语义**：`Create` 写穿（write-through）到 DB；`Deprecate` 同步更新 DB `status`；启动时从 DB 全量 hydrate 回内存 map。
- **读路径**：P0 保持现状——`Store.Query(Filter)` 仍走内存 map 遍历（行为不变、测试不变）；DB 只作为**持久化真源 + 启动重建源**，不做实时查询。DB 侧检索/索引优化放 P1。
- **写入时机**：`Create` 校验通过 → 写 DB → 写内存；`Deprecate` → 改 DB `status` → 改内存。二者失败时保持内存态不脏（先 DB 后内存，或 DB 失败直接返回错误、不写内存）。

### 3.2 artifact —— 内存索引下沉为 DB 记录（文件仍在磁盘，DB 存元数据 + URI）

- **结论**：把 `Manager.artifacts map[string]*Artifact` 这个**内存索引**下沉为 DB 记录；文件本体**继续落在磁盘**（`os.WriteFile` 不变），DB 只存元数据（type/hash/size/content_type/storage_uri/created_at + experiment_id/candidate_id）。
- **语义**：`Save` = 写文件（不变）→ 写 DB 行（新增）→ 写内存索引（不变）。启动时从 DB 全量加载行 → 重建内存索引，使 `List / ListByExperiment / Get / Read` 跨重启可用。
- **文件 vs DB 的一致性**：DB 为索引权威。P0 只从 DB 重建（**不扫描磁盘**），因此「磁盘有文件但无 DB 行」的存量旧产物（本次改造前落盘的）在 P0 会被视为孤儿、不进列表——这是可接受的首发语义，P1 再提供重建扫描/清理。
- **字段映射**：`artifact.Artifact`（包内）与 `model.Artifact`（已有但**休眠**的 entity，见 §7 待确认 2）字段不对齐，建议**新建专用表** `artifact_index` 精确镜像包内 `artifact.Artifact`，避免强行塞进语义不同的 `model.Artifact`。

### 3.3 worker —— 注册信息落库，重启后「标记 OFFLINE」而非「清空」

- **结论**：worker 是「活体」概念（有心跳/租约）。**DB 只持久化注册信息快照**（id、资源总额、capabilities、labels、last_heartbeat、status），用于**可观测 + 重启重建名单**；**不**持久化「在线性」——进程死后在线性本身就不成立。
- **重启语义（推荐并明确）**：平台启动时加载 DB 中的 worker 名单；对 DB 里 `status != OFFLINE` 的记录统一**置为 `OFFLINE`**（可理解为 unreachable），等 worker 重新 `Register/Heartbeat` 后恢复 `READY`。**不采用「全部清空」**——清空会丢失 worker 身份/能力/标签，导致「从未注册」与「掉线」无法区分。
- **租约（lease）**：lease 是短生命周期运行时状态，且其关联的 `Runner.tasks` 本身是内存态（重启即丢），故 **P0 不持久化 lease**；重启后在途 lease 自然失效（不进内存）。P1 可选把 lease 落表作为**历史/对账**记录，但重启后一律按「已过期」处理、不重新武装。
- **现状影响说明**：当前 `cmd/rsi-web/main.go` 启动时硬编码注册 `local-worker` / `replay-worker` 并起心跳 goroutine，这两条每次启动都会重写。因此 worker 持久化的即时收益有限，主要价值在**面向未来外部/分布式 worker**（P2）的统一名单与掉线语义；本期以「定义正确语义 + 落表」为主。

---

## 4. 需求池（带验收标准）

### P0 —— 必须（Must Have）

#### P0-1 knowledge 全量落库 + 启动重建

- 描述：新增 `model.Knowledge` entity（表 `knowledge_items`，或复用命名约定），字段覆盖 `knowledge.Knowledge` 全部字段：`id`(pk)、`knowledge_type`、`title`、`description`(text)、`scope`(jsonb)、`evidence`(jsonb)、`confidence_level`、`confidence_score`、`status`、`created_at`。`store.Repository` 新增 `UpsertKnowledge / ListKnowledge / UpdateKnowledgeStatus`（复用 `clause.OnConflict` 幂等模式，参照 `UpsertAdapterRegistry`）。`KnowledgeService` 注入可选 repo，`Create/Deprecate` 写穿，启动时 `Hydrate()` 全量加载回内存。
- 验收标准：
  - `store.Migrate` 后生成 `knowledge_items` 表，JSONB 列可反序列化回 `Scope/Evidence`。
  - 创建 N 条知识 → 重启 → `ListAll()/ListByType()` 返回 N 条且字段一致（含 `status`）。
  - `Deprecate(id)` 后重启，该条 `status` 仍为 `DEPRECATED`。
  - `Create` 重复 id 幂等（不产生重复行、不报错覆盖）；DB 写失败时 `Create` 返回错误且内存不新增。
  - repo=nil 时 `NewKnowledgeService()` 行为与改造前完全一致（现有 `knowledge_service_test.go` 通过）。

#### P0-2 artifact 索引落库 + 启动重建

- 描述：新增 `model.ArtifactRecord` entity（表 `artifact_index`），字段镜像 `artifact.Artifact`：`id`(pk)、`experiment_id`、`candidate_id`、`type`、`hash`、`size`、`content_type`、`storage_uri`(text)、`created_at`。`store.Repository` 新增 `CreateArtifactRecord / ListArtifactRecords`。`artifact.Manager` 注入可选 repo：`Save` = 写文件（不变）→ 写 DB 行 → 写内存索引；启动 `Hydrate()` 从 DB 加载全部行重建内存 map。
- 验收标准：
  - `Save` 落盘后 `artifact_index` 新增一行，`hash`（sha256）、`size`、`storage_uri` 与返回的 `Artifact` 一致（**hash 随元数据一并落库**）。
  - 重启后 `List()` 返回与重启前一致（按 `created_at desc` 排序不变），`Get/ListByExperiment/Read` 可用。
  - 重启后 `Read(id)` 能从 `storage_uri` 读回文件内容，`sha256` 与 DB 中 `hash` 一致。
  - repo=nil 时 `NewManager(rootDir)` 行为与改造前完全一致（现有 `artifact_test.go` 通过）。
  - 存量旧文件（有文件无 DB 行）在 P0 不进入 `List()`（文档明确此语义）。

#### P0-3 worker 注册信息落库 + 重启标记 OFFLINE

- 描述：新增 `model.WorkerRecord` entity（表 `worker_records`），字段镜像 `worker.Worker`：`id`(pk)、`status`、`resources`(jsonb)、`capabilities`(jsonb)、`labels`(jsonb)、`last_heartbeat`。`store.Repository` 新增 `UpsertWorker / ListWorkers / MarkWorkersOffline`。`worker.Manager` 注入可选 repo：`Register/Heartbeat/DetectFailures` 写穿（upsert 快照）；启动 `Hydrate()` 加载名单，并将 DB 中非 `OFFLINE` 记录置 `OFFLINE` 后进内存。
- 验收标准：
  - `Register/Heartbeat` 后 `worker_records` 存在对应行，`resources/capabilities/labels` 可反序列化。
  - 注册两个 READY worker → 重启 → `List()` 仍返回 2 条（id/能力/标签/资源总额一致），且 `status` 均为 `OFFLINE`。
  - 重启后 `Heartbeat(id)` 使该 worker 恢复 `READY`（复用现有「心跳恢复在线」逻辑），并写穿 DB。
  - `MarkWorkersOffline` 幂等：已 OFFLINE 的重复启动不再变化。
  - repo=nil 时 `NewManager(ttl)` 行为与改造前完全一致（现有 `worker_test.go` 通过）。

#### P0-4 启动重建接线（composition root）

- 描述：在 `cmd/rsi-web/main.go`（现有 `repo/persister` 已就绪处）为三个 manager 注入 repo，并在 `Migrate` 后执行一次 `Hydrate()`（knowledge → artifact → worker，顺序无关但须在服务监听前完成）。改造需兼容 repo=nil（DB 不可用降级纯内存）。
- 验收标准：
  - 服务启动日志/流程在 `router.Run` 前完成 DB 重建；重建失败仅告警并降级内存态，不阻断启动。
  - DB 不可用（连不上）时 `GET /api/knowledge|/artifacts|/workers` 仍返回 200（内存态/空态），不 500。
  - 新增 entity 全部纳入 `store.Migrate` 的 `allModels` 与 `store.ResetDB` 的 tables 列表，测试隔离不遗漏。

---

### P1 —— 应该（Should Have）

#### P1-1 knowledge 查询/检索 DB 化 + 索引

- 描述：把 `Store.Query(Filter)` 从「内存 map 遍历」改为按需走 DB（或 DB 侧过滤 + 内存缓存），并为 `knowledge_type/status/confidence_level` 建索引；`scope.language/scope.domain` 数组检索用 JSONB 查询或 GIN 索引。
- 验收标准：`Query` 结果与内存遍历语义一致；`ListByType` 走索引、千条级知识库查询 < 100ms；索引列在 `Migrate` 中声明。

#### P1-2 artifact 元数据完整性校验 + 孤儿清理

- 描述：`Read` 时重算 sha256 与 DB `hash` 比对（不一致告警/标记）；提供「磁盘孤儿文件扫描 → 补建索引」与「DB 行缺文件 → 标记 MISSING」的对账能力。
- 验收标准：`Read` 检测到内容被篡改时返回明确错误（或标记 `hash_mismatch`）；对账命令可列出并清理孤儿文件/缺失行，不误删有效产物。

#### P1-3 worker 租约持久化（历史/对账）

- 描述：新增 `model.LeaseRecord`（表 `lease_records`），`Assign/ReleaseLease/RenewLease` 落表；重启后作为历史记录保留，**不**重新武装为活租约。
- 验收标准：租约生命周期（assign→renew→release）在 `lease_records` 可追溯；重启后旧租约按过期处理，不占用 worker 资源。

---

### P2 —— 可选（Nice to Have）

- 知识向量检索语义（pgvector 接入，替换/增强现有规则化检索）。
- 产物冷热分层（本地磁盘 → 对象存储 S3/OSS，`storage_uri` 抽象为 URI，DB 记录热层/冷层位置）。
- knowledge 版本化 / 软删除历史（当前 `Deprecate` 只翻 status，不保留多版本）。

---

## 5. UI 相关

**P0 不改 UI**。现有三个只读端点 `GET /api/knowledge`、`GET /api/workers`、`GET /api/artifacts` 的**返回结构不变**，仅内容从「内存空态」变为「DB 重建后的持久内容」；消费这些端点的既有页面（知识库/资源中心）自动受益，无需改动。

- 后续可选（非本期）：为 worker 增加「在线/离线」状态色点与「最后心跳时间」列（数据已持久化，仅前端展示层）；artifact 增加「hash 校验结果/文件缺失」标识。均不阻塞 P0。

---

## 6. 接入点（接到哪、怎么接）

- **复用 `store.Repository` 模式**：新增方法全部放在 `internal/store/repository.go`（参照 `UpsertAdapterRegistry` / `ListAdapterRegistries` / `UpdateAdapterStatus` 的幂等 upsert 与全量 list 模式）；新 entity 放 `internal/model/`（带 `TableName()` 覆写，参照 `adapter_registry.go`）。
- **迁移**：`internal/store/db.go` 的 `allModels` 追加 `model.Knowledge / model.ArtifactRecord / model.WorkerRecord`（P1 追加 `model.LeaseRecord`）；`ResetDB` 的 tables 列表同步追加，避免测试并行 TRUNCATE 遗漏。
- **注入方式**：三个包构造函数增加**可选 repo 参数**（nil-safe），参照 `adapter/remote.NewManager(cfg, repo)` 的「repo 可为 nil（纯内存态）」约定，保证既有测试零改动。
- **重建时机**：`cmd/rsi-web/main.go` 在 `store.Migrate(db)` 之后、`router.Run` 之前，对已注入 repo 的三个 manager 依次调用 `Hydrate()`（worker 的 Hydrate 内含 `MarkWorkersOffline` 语义）。

---

## 7. 待确认问题

1. **worker 重启语义**：本期明确采用「DB 存注册信息 + 重启把非 OFFLINE 统一置 OFFLINE（unreachable）+ 等待重新心跳」。是否认可该「标记 OFFLINE」语义（而非「全部清空」）？
2. **artifact 表取舍**：现有 `model.Artifact`（表 `artifacts`）是**休眠 entity**（仅 AutoMigrate + 构造器 + 测试，无任何读写）。建议**新建专用表 `artifact_index`** 精确镜像包内 `artifact.Artifact`，同时评估是否废弃/停用休眠的 `model.Artifact`。是否认可新建，还是要求复用 `model.Artifact`（需扩展 `Save` 签名补 task/org/project）？
3. **knowledge 版本/软删除**：当前 `Deprecate` 只翻 `status`（`DEPRECATED`），不保留多版本。P0 是否只需「单行 + status 状态」即可（版本/软删除历史留 P2）？
4. **artifact 文件↔DB 不一致清理策略**：P0 拟「DB 为权威、只从 DB 重建、不扫磁盘」，因此存量旧文件（无 DB 行）暂不进列表。是否接受该首发语义，P1 再补对账/重建扫描？
5. **写文件与写 DB 的非原子边界**：`Save` 先 `os.WriteFile` 再 `CreateArtifactRecord`，两者跨文件系统/数据库无法原子。DB 写失败时的补偿策略是「回删已写文件」还是「保留文件待 P1 对账清理」？（建议先回删文件，简单且无残留。）
