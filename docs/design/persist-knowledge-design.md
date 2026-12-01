# 增量架构设计：知识库 / 产物 / Worker 状态持久化

> 分支：`feature/persist-knowledge`（基于 `shadow-replay`）
> 上游 PRD：`docs/prd/persist-knowledge-prd.md`
> 现状代码：`internal/knowledge/store.go`、`internal/artifact/artifact.go`、`internal/worker/worker.go`、`internal/store/{repository.go,db.go}`、`internal/model/`、`internal/controlplane/persist.go`、`cmd/rsi-web/main.go`、`internal/adapter/remote/manager.go`

本设计把 `knowledge`（纯内存）、`artifact`（内存索引 + 磁盘文件）、`worker`（纯内存注册表）三个包的运行态升级为「真实持久化 + 启动从 DB 重建」，并严格复用现有 `store.Repository` + GORM 基建，不另起炉灶。

---

## 1. 实现方案

### 1.1 核心挑战与总体判断

| 挑战 | 判断 |
|---|---|
| 三个包现状全是内存态 | knowledge 纯 map；artifact 内存 map + `os.WriteFile`；worker 纯 map。需在不破坏既有读路径与测试的前提下注入 repo |
| 既有测试以「无参构造」调用 | 需让 `NewStore()` / `NewManager(rootDir)` / `NewManager(ttl)` 继续可用（repo 为 nil 时回归纯内存） |
| 复用 vs 新建 | 复用 `store.Repository` 的 `clause.OnConflict` 幂等 upsert / 全量 list 模式（参照 `UpsertAdapterRegistry` / `ListAdapterRegistries`） |
| 启动重建失败不 panic | `Hydrate()` 返回 error，由 composition root 记录告警并继续（内存空态/降级态） |
| 领域包 ↔ 数据层 | 领域包直接依赖 `*store.Repository`（与 `adapter/remote.NewManager(cfg, repo)` 一致），不引入新框架 |

### 1.2 关键技术决策

1. **可选 repo 用「变参」表达**（保证既有测试零改动）：
   - `knowledge.NewStore(repo ...*store.Repository)`
   - `artifact.NewManager(rootDir string, repo ...*store.Repository)`
   - `worker.NewManager(leaseTTL time.Duration, repo ...*store.Repository)`
   - `controlplane.NewKnowledgeService(repo ...*store.Repository)`
   - 变参在 `len(repo)==0` 时等价于「无参」；传入单个 `nil` 也安全（`repo[0]==nil` → 纯内存）。这与 `remote.NewManager(cfg, repo)` 的 nil-safe 约定一致，但保留了旧调用签名。

2. **三个包的「写穿」语义有意区分**（详见 §1.4）：
   - knowledge / artifact：**DB 为权威，写穿失败即整体失败**（DB 写失败不污染内存）。
   - worker：**内存为权威（调度正确性优先），DB 为尽力快照**（liveness 是运行时概念，DB 只是可观测 + 重启名单来源）。

3. **JSONB 字段用「镜像 struct + `serializer:json`」而非 `map[string]interface{}`**：避免 `int`→`float64` 与 `[]string`→`[]interface{}` 的往返失真。`model` 包定义与领域字段一一对应的小型 struct（`KnowledgeScope` / `KnowledgeEvidence` / `WorkerResources`），GORM 的 `serializer:json` 对 struct 同样适用（与现有 `[]string`/`map` 的用法同机制）。

4. **worker 双池共用一张表的问题**：`main.go` 现有 `workerManager`（主池，`GET /api/workers` 只读它）与 `replayWorkerManager`（影子回放池）两个实例。二者若共用 `worker_registry` 表会互相污染 `List()`。**决策：仅主 `workerManager` 注入 repo + Hydrate；`replayWorkerManager` 保持纯内存（repo=nil）**，回放 worker 是内部影子设施，无持久化价值。

### 1.3 三包持久化语义（对齐 PRD §3，纳为约束）

- **knowledge**：全量落库（DB 权威、内存为查询缓存）。`Create` 写穿（`UpsertKnowledge`）、`Deprecate` 写穿（`UpdateKnowledgeStatus`）、启动 `Hydrate()` 全量重建。读路径 `Query(Filter)` 仍走内存 map 遍历（行为/测试不变）。
- **artifact**：内存索引下沉 DB，文件仍在磁盘。`Save` = 写文件 → 写 DB 行 → 写内存索引；DB 写失败回删已写文件（补偿）；启动从 DB 重建索引（不扫磁盘）。新建专用表 `artifact_index`，不复用休眠的 `model.Artifact`。
- **worker**：注册信息落库、重启标记 `OFFLINE`（不存「在线性」、不存 lease）。`Register/Heartbeat/DetectFailures` 写内存后尽力 upsert 快照；启动 `Hydrate()` 先 `MarkWorkersOffline()` 再加载名单进内存（全部 OFFLINE）。

### 1.4 写穿/失败语义细节

**knowledge（严格写穿，DB 权威）**
- `Create`：校验 → 默认 `Status`/`CreatedAt` → `repo.UpsertKnowledge`（失败返回 error，**不写内存**）→ 写内存。
  - repo==nil 时保留旧行为：重复 ID 返回 `ErrKnowledgeExists`。
  - repo!=nil 时幂等：重复 ID upsert 覆盖、不报错（满足 PRD P0-1「不产生重复行、不报错覆盖」）。
- `Deprecate`：内存查存在（不存在返回 `ErrKnowledgeNotFound`）→ `repo.UpdateKnowledgeStatus(id, DEPRECATED)`（失败返回 error，**不翻内存**）→ 翻内存 status。
- `Hydrate`：`repo==nil` 直接返回；否则 `ListKnowledge` → 构建新 map → 原子替换。失败时不动旧 map（保持空态）。

**artifact（写文件 → 写 DB → 写内存，DB 权威）**
- `Save`：`os.WriteFile`（不变）→ 构造 `Artifact` → `repo.CreateArtifactRecord`（失败 `os.Remove(uri)` 补偿 + 返回 error，**不写内存**）→ 写内存。
- `Hydrate`：`ListArtifactRecords` → 重建 map（不扫磁盘；有文件无 DB 行 = 孤儿，P0 不进列表）。

**worker（内存权威 + DB 尽力快照）**
- `Register`：加锁 → 写内存（LastHeartbeat/默认 status）→ `repo!=nil` 时 `UpsertWorker` 快照；快照失败仅 `log.Printf`，**不向调用方返回 DB 错误**（liveness 已生效）。
- `Heartbeat`：加锁 → 更新内存 → 尽力 upsert 快照；仅对「worker 不存在」返回 `ErrWorkerNotFound`。
- `DetectFailures`：标记 OFFLINE（内存）→ 对每个被置离线的 worker 尽力 upsert（签名不变，仍返回 `[]string`）。
- `Hydrate`：`MarkWorkersOffline()`（`WHERE status <> 'OFFLINE'` 置 OFFLINE，幂等）→ `ListWorkers` → 重建 map（兜底强制 `StatusOffline`）。

> 说明：worker 与 knowledge/artifact 的差异是有意为之——worker 是「活体」，DB 仅作快照，DB 短暂不可用时调度必须继续可用（对应 PRD §2 用户故事 4 的「DB 不可用降级纯内存」）。

---

## 2. 文件列表

### 2.1 新增文件

| 相对路径 | 内容 |
|---|---|
| `internal/model/persist.go` | 3 个 entity + 3 个镜像 struct + `TableName()` |
| `internal/knowledge/persist.go` | `Store.Hydrate()` + `knowledgeToModel` / `knowledgeFromModel` |
| `internal/artifact/persist.go` | `Manager.Hydrate()` + `artifactToModel` / `artifactFromModel` |
| `internal/worker/persist.go` | `Manager.Hydrate()` + `workerToRecord` / `workerFromRecord` |
| `cmd/rsi-web/persist.go` | `hydrateRuntime(...)` 启动重建编排助手 |
| `internal/model/persist_test.go` | entity 构造 + TableName 断言（纯单元） |
| `internal/store/persist_repository_test.go` | 三表 upsert/list/mark-offline 往返（PG 集成，未就绪 skip） |
| `internal/knowledge/persist_test.go` | 转换往返（纯单元）+ 写穿/Hydrate（PG 集成，skip） |
| `internal/artifact/persist_test.go` | 转换往返 + 写穿补偿 + Hydrate（PG 集成，skip） |
| `internal/worker/persist_test.go` | 转换往返 + Hydrate 置 OFFLINE（PG 集成，skip） |
| `internal/controlplane/persist_wiring_test.go` | 端到端：注入 repo → 写穿 → 新建实例 Hydrate → 断言一致性（PG 集成，skip） |

### 2.2 修改文件

| 相对路径 | 改动 |
|---|---|
| `internal/knowledge/store.go` | `Store` 增 `repo` 字段；`NewStore` 改变参；`Create`/`Deprecate` 写穿 |
| `internal/artifact/artifact.go` | `Manager` 增 `repo` 字段；`NewManager` 改变参；`Save` 写穿 + 补偿 |
| `internal/worker/worker.go` | `Manager` 增 `repo` 字段；`NewManager` 改变参；`Register`/`Heartbeat`/`DetectFailures` 写快照 |
| `internal/controlplane/knowledge_service.go` | `NewKnowledgeService` 改变参；增 `Hydrate()` |
| `internal/store/repository.go` | 新增 7 个方法（§3.2） |
| `internal/store/db.go` | `allModels` + `ResetDB` tables 追加三表 |
| `cmd/rsi-web/main.go` | 三 manager 注入 repo + `hydrateRuntime` 调用；`replayWorkerManager` 保持无参 |

---

## 3. 数据结构与接口签名

### 3.1 model 三实体（`internal/model/persist.go`）

```go
// 镜像 knowledge.Scope / knowledge.Evidence / worker.Resources，避免跨模块依赖。
type KnowledgeScope struct {
    Language []string `json:"language,omitempty"`
    Domain   []string `json:"domain,omitempty"`
    Runtime  []string `json:"runtime,omitempty"`
}

type KnowledgeEvidence struct {
    SourceExperimentIDs []string `json:"source_experiment_ids,omitempty"`
    ArtifactIDs         []string `json:"artifact_ids,omitempty"`
}

type WorkerResources struct {
    CPUTotal          int `json:"cpu_total"`
    CPUAvailable      int `json:"cpu_available"`
    MemoryTotalMB     int `json:"memory_total_mb"`
    MemoryAvailableMB int `json:"memory_available_mb"`
}

type Knowledge struct {
    ID              string            `gorm:"primaryKey" json:"id"`
    KnowledgeType   string            `gorm:"size:64;not null;index" json:"knowledge_type"`
    Title           string            `gorm:"size:512;not null" json:"title"`
    Description     string            `gorm:"type:text" json:"description"`
    Scope           KnowledgeScope    `gorm:"type:jsonb;serializer:json" json:"scope"`
    Evidence        KnowledgeEvidence `gorm:"type:jsonb;serializer:json" json:"evidence"`
    ConfidenceLevel string            `gorm:"size:32;not null" json:"confidence_level"`
    ConfidenceScore float64           `json:"confidence_score"`
    Status          string            `gorm:"size:32;not null;default:ACTIVE;index" json:"status"`
    CreatedAt       time.Time         `json:"created_at"`
}
func (Knowledge) TableName() string { return "knowledge_items" }

type ArtifactRecord struct {
    ID           string    `gorm:"primaryKey" json:"id"`
    ExperimentID string    `gorm:"index;not null" json:"experiment_id"`
    CandidateID  string    `gorm:"index" json:"candidate_id"`
    Type         string    `gorm:"size:64;not null" json:"type"`
    Hash         string    `gorm:"size:128;not null" json:"hash"`
    Size         int64     `gorm:"not null" json:"size"`
    ContentType  string    `gorm:"size:128" json:"content_type"`
    StorageURI   string    `gorm:"type:text;not null" json:"storage_uri"`
    CreatedAt    time.Time `json:"created_at"`
}
func (ArtifactRecord) TableName() string { return "artifact_index" }

type WorkerRecord struct {
    ID            string            `gorm:"primaryKey" json:"id"`
    Status        string            `gorm:"size:32;not null;default:OFFLINE;index" json:"status"`
    Resources     WorkerResources   `gorm:"type:jsonb;serializer:json" json:"resources"`
    Capabilities  []string          `gorm:"type:jsonb;serializer:json" json:"capabilities"`
    Labels        map[string]string `gorm:"type:jsonb;serializer:json" json:"labels"`
    LastHeartbeat time.Time         `json:"last_heartbeat"`
    CreatedAt     time.Time         `json:"created_at"`
    UpdatedAt     time.Time         `json:"updated_at"`
}
func (WorkerRecord) TableName() string { return "worker_registry" }
```

> 表名决策：PRD §P0-3 正文写 `worker_records`，但 team-lead 约束与 `adapter_registry` 命名一致为 `worker_registry`。**本设计采用 `worker_registry`**（见 §8 待明确）。

### 3.2 `store.Repository` 新增方法（`internal/store/repository.go`）

```go
// ---- Knowledge ----
func (r *Repository) UpsertKnowledge(row *model.Knowledge) error
// OnConflict(id) DoUpdates: knowledge_type,title,description,scope,evidence,
//   confidence_level,confidence_score,status（不覆盖 created_at）
func (r *Repository) ListKnowledge() ([]model.Knowledge, error)
func (r *Repository) UpdateKnowledgeStatus(id, status string) error

// ---- Artifact ----
func (r *Repository) CreateArtifactRecord(row *model.ArtifactRecord) error
func (r *Repository) ListArtifactRecords() ([]model.ArtifactRecord, error)

// ---- Worker ----
func (r *Repository) UpsertWorker(row *model.WorkerRecord) error
// OnConflict(id) DoUpdates: status,resources,capabilities,labels,last_heartbeat,updated_at
func (r *Repository) ListWorkers() ([]model.WorkerRecord, error)
func (r *Repository) MarkWorkersOffline() error
// UPDATE worker_registry SET status='OFFLINE', updated_at=now() WHERE status <> 'OFFLINE'
```

### 3.3 三个包构造函数签名变化

```go
// internal/knowledge/store.go
func NewStore(repo ...*store.Repository) *Store
func (s *Store) Hydrate() error          // 在 internal/knowledge/persist.go

// internal/artifact/artifact.go
func NewManager(rootDir string, repo ...*store.Repository) *Manager
func (m *Manager) Hydrate() error        // 在 internal/artifact/persist.go

// internal/worker/worker.go
func NewManager(leaseTTL time.Duration, repo ...*store.Repository) *Manager
func (m *Manager) Hydrate() error        // 在 internal/worker/persist.go

// internal/controlplane/knowledge_service.go
func NewKnowledgeService(repo ...*store.Repository) *KnowledgeService
func (s *KnowledgeService) Hydrate() error
```

---

## 4. 程序调用流程

时序图见 `docs/design/persist-knowledge-sequence.mermaid`（类图见 `docs/design/persist-knowledge-class.mermaid`）。

- **启动**：`main` → `initData()`（内含 `store.Open` + `store.Migrate`）→ 三 manager 注入 repo → `hydrateRuntime` 依次 `Hydrate()` → `router.Run`。
- **运行写穿**：knowledge `Create`（DB 先于内存）、artifact `Save`（文件→DB→内存，DB 失败回删文件）、worker `Heartbeat`（内存先于 DB 快照）。
- **重启一致性**：全部内存态由 DB 重建；worker 的非 OFFLINE 记录在 Hydrate 中统一被置 OFFLINE。

---

## 5. 任务分解

### 5.1 所需第三方包

**无新增第三方依赖。** 复用既有 `gorm.io/gorm` 与 `gorm.io/gorm/clause`（`serializer:json` 为 GORM 内置机制，无需 `gorm.io/datatypes`）。

### 5.2 任务列表（有序，可独立验收）

| Task | 名称 | 源文件 | 依赖 | 优先级 |
|---|---|---|---|---|
| T01 | 持久化数据层基建（三 entity + Repository 方法 + 迁移） | `internal/model/persist.go`(新)、`internal/store/repository.go`(改)、`internal/store/db.go`(改)、`internal/model/persist_test.go`(新)、`internal/store/persist_repository_test.go`(新) | — | P0 |
| T02 | knowledge 写穿 + Hydrate + 服务注入 | `internal/knowledge/store.go`(改)、`internal/knowledge/persist.go`(新)、`internal/controlplane/knowledge_service.go`(改)、`internal/knowledge/persist_test.go`(新) | T01 | P0 |
| T03 | artifact 写穿（含补偿）+ Hydrate | `internal/artifact/artifact.go`(改)、`internal/artifact/persist.go`(新)、`internal/artifact/persist_test.go`(新) | T01 | P0 |
| T04 | worker 快照落库 + Hydrate（标记 OFFLINE） | `internal/worker/worker.go`(改)、`internal/worker/persist.go`(新)、`internal/worker/persist_test.go`(新) | T01 | P0 |
| T05 | composition root 接线 + 启动重建 + 端到端验收 | `cmd/rsi-web/main.go`(改)、`cmd/rsi-web/persist.go`(新)、`internal/controlplane/persist_wiring_test.go`(新) | T02,T03,T04 | P0 |

### 5.3 各任务验收要点

- **T01**：`Migrate` 后生成 `knowledge_items` / `artifact_index` / `worker_registry`；JSONB 往返无损；upsert 幂等；`MarkWorkersOffline` 幂等；`ResetDB` 不遗漏三表。
- **T02**：`Create/Deprecate` 写穿；`Hydrate` 重建后 `ListAll/ListByType` 字段一致；repo=nil 时 `knowledge_service_test.go` / `store_test.go` 全绿。
- **T03**：`Save` 落库 hash/size/uri 一致；DB 失败回删文件且内存不新增；`Hydrate` 重建后 `List/Get/Read` 可用；repo=nil 时 `artifact_test.go` 全绿。
- **T04**：`Register/Heartbeat` 落库；`Hydrate` 后 `List()` 全 OFFLINE；repo=nil 时 `worker_test.go` 全绿。
- **T05**：服务在 `router.Run` 前完成重建；重建失败仅告警不阻断；DB 不可用三只读端点仍 200。

---

## 6. 共享知识（跨切面约定）

- **变参可选 repo 约定**：三包构造函数一律 `func Xxx(... , repo ...*store.Repository)`；`len(repo)>0` 时取 `repo[0]`（可为 nil）。
- **领域包 → store 单向依赖**：`knowledge/artifact/worker` 依赖 `*store.Repository`（与 `adapter/remote` 同约定）；`model` 包不依赖任何领域包（镜像 struct 隔离）。
- **JSONB 统一机制**：`type:jsonb;serializer:json`；复合字段用 model 侧镜像 struct，标量字段直接列。
- **失败降级铁律**：`Hydrate()` 失败返回 error、由调用方告警并继续；绝不 panic、绝不阻断 `router.Run`。
- **时间**：沿用现有 `time.Time`（GORM 自动/显式填充），不强制 UTC（与现有 model 一致）。
- **测试分层**：纯单元（转换往返/TableName）无需 PG；DB 相关测试用 `store.TestDSN` / `store.TestDSNControlPlane` + `t.Skip` 未就绪即跳过；新增表已纳入 `ResetDB` 避免并行 TRUNCATE 互擦。

---

## 7. 依赖图

```mermaid
graph LR
    T01[T01 数据层基建] --> T02[T02 knowledge]
    T01 --> T03[T03 artifact]
    T01 --> T04[T04 worker]
    T02 --> T05[T05 composition root 接线]
    T03 --> T05
    T04 --> T05
```

---

## 8. 对 PRD §7 五个待确认问题的决策

1. **worker 重启语义**：✅ 认可「标记 OFFLINE」而非「清空」。实现为 `Hydrate` 先 `MarkWorkersOffline()`（幂等）再全量加载，进内存后兜底置 `OFFLINE`。
2. **artifact 表取舍**：✅ 新建专用表 `artifact_index`（镜像 `artifact.Artifact`），**保留**休眠 `model.Artifact` 不动（其 `model_test.go` 仍引用 `NewArtifact`，删除会破坏既有测试；是否废弃留 P1 独立清理，不并入本期）。
3. **knowledge 版本/软删除**：✅ P0 采用「单行 + status 状态」即可；多版本/软删除历史留 P2（`Deprecate` 仍只翻 status）。
4. **artifact 文件↔DB 不一致**：✅ 接受「DB 为权威、P0 只从 DB 重建、不扫磁盘」；存量孤儿文件不进列表，P1 补对账/重建扫描。
5. **Save 非原子补偿**：✅ 采用「DB 写失败 → 回删已写文件」（best-effort `os.Remove`，简单无残留），不保留文件等 P1。

### 待明确 / 假设（请 team-lead/PM 知悉）

- **表名**：PRD 正文 `worker_records` vs team-lead 约束 `worker_registry`，本设计取 `worker_registry`（与 `adapter_registry` 一致）。若需改回 `worker_records`，仅改 `WorkerRecord.TableName()` + `ResetDB` tables 一处即可。
- **worker 写穿语义**：本设计对 worker 采用「内存权威 + DB 尽力快照」（Register/Heartbeat 不因 DB 失败而报错），与 knowledge/artifact 的「严格写穿」不同——这是基于「worker 是活体、DB 仅快照」的判断。
- **replay-worker 不持久化**：仅主 `workerManager` 接 DB，`replayWorkerManager` 保持纯内存，避免双池共用一表导致 `GET /api/workers` 混入回放 worker。
