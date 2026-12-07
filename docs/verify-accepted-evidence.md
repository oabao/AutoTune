# ACCEPTED 项核实证据表

> **核实时间**：2026-12-03
> **依据 commit**：`736ccf7`（`main`，分支 `docs/verify-accepted-status`）
> **核实方法**：
> 1. 静态阅读：`文件:行` 原文引用，不凭印象。
> 2. 生产路径判定：`grep -rn "rsi-platform/internal/<pkg>" --include="*.go" internal/ cmd/ | grep -v "^internal/<pkg>/" | grep -v "_test.go"`。**只被测试引用 = 从未在生产路径执行过**。
> 3. 字段真用判定：同名字段/常量是否在 `Run()` / 决策点被读取，还是仅声明。
> 4. 工具链自检：`CGO_ENABLED=0 go build ./...` ✅、`CGO_ENABLED=0 go vet ./...` ✅、`gofmt -l internal/` 空 ✅。
> 5. 全量测试（排除 pulsar）：**1 项 flaky 失败**（`internal/agent TestSourceOptimizationMetricsIndependentOfCandidatePollution`，性能隔离断言对机器负载敏感；单跑重试通过）。其余 26 包全绿。
>
> **状态枚举来源**：`TASKS.md:3` —— `TODO / IN_PROGRESS / BLOCKED / IMPLEMENTED / TESTING / ACCEPTED / REJECTED`。
> 本表只使用这 7 个值，未自造 `PARTIAL` / `PLACEHOLDER` / `DONE`。

## 0. 先纠正一个计数事实

`grep -c "ACCEPTED" TASKS.md` 返回 **54**，但其中 1 次命中来自 `TASKS.md:3` 的枚举定义行（`… / ACCEPTED / REJECTED`）。

**`TASKS.md` 任务总行数 = 53，ACCEPTED 行数 = 53。实际待核实项是 53 项，不是 54 项。**

```
$ grep -c "^| P[0-9]-" TASKS.md            → 53
$ grep "^| P[0-9]-" TASKS.md | grep -c ACCEPTED → 53
$ grep -c "ACCEPTED" TASKS.md              → 54  ← 多出的 1 次是第 3 行枚举定义
```

---

## 结论汇总

| 保持 ACCEPTED | 降级为 IMPLEMENTED | 降级为 TESTING | 降级为 BLOCKED | 降级为 TODO | 合计 |
|---|---|---|---|---|---|
| **20 项** | **31 项** | **1 项** | 0 项 | **1 项** | 53 项 |

> 降级率 **33/53 = 62%**（31 项 IMPLEMENTED + 1 项 TESTING + 1 项 TODO）。
> P6-04 经复核由「保持 ACCEPTED」改判为 `TESTING`（原 21 项 ACCEPTED → 20 项），改判理由见该节「降级理由 1」。
> 其中最集中的两类问题：
> - **A 类「库存在但从未接入生产路径」**：`internal/production`(8 项)、`internal/experiment`、`internal/statemachine`、`internal/knowledge/domain`、`global.Controller`、`global.SLOGuard`、`meta.Registry.Rollback` —— 合计 **15 项**。
> - **B 类「字段/常量有定义但无实现语义」**：能力分级 L0-L4、`sandbox.Limits` 的 5 个字段、`Candidate.ParentID`、`Evaluate` 的 Statistical 步骤、`Workload.DatasetHash` —— 合计 **6 项**。

---

## 逐项证据

### P0 设计文档整理与项目工程初始化

#### P0-01 设计材料整理（索引、依赖关系、冲突清单、接口清单）
- **判定**：保持 ACCEPTED
- **证据**：
  - `docs/archive/development/phase-P0/design-understanding.md:12` —— `## 2. 设计文档索引（D01~D11）`
  - `docs/archive/development/phase-P0/design-understanding.md:42` —— `## 5. 设计冲突清单（P0 发现）`；`:46` `| C01 | 文档版本号不一致（V1.0~V1.9） | …`；`:47` `| C02 | 技术栈 Go vs Python | …（DEC-001 已决策 Go 为主）`
  - `docs/archive/development/phase-P0/design-understanding.md:50` —— `## 6. 尚未定义的接口清单`
  - `docs/archive/development/phase-P0/design-understanding.md:21` —— `## 3. 模块依赖关系`
  - `docs/` 下 16 份详细设计文档实体存在（`RSI 平台总体架构设计.md` 等）
- **说明**：四项交付物（索引/依赖/冲突/接口清单）逐项有对应章节且非空，属文档类任务，达标。

#### P0-02 项目工程初始化（Go 目录结构 cmd/internal/sdk/api/schemas/migrations/deployments/tests）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `docs/archive/acceptance/phase-P0-acceptance-report.md:19` —— 「新建目录：`internal/*`（10 个模块）、`sdk/`、`api/`、`schemas/`、`migrations/`、`deployments/`、`examples/`、`tests/`」
  - 实测（`ls`）：`cmd` ✅ `internal` ✅ `tests` ✅ `examples` ✅；**`sdk`、`api`、`schemas`、`migrations`、`deployments` 五个目录均不存在**
- **实际具备**：`cmd/{rsi-web,rsi-worker,rsi-cli,rsi-server,rsi-loadgen}`、`internal/`（26 个包）、`tests/`（5 个 e2e 文件）、`scripts/`、`Makefile`、`go.mod`
- **实际缺失**：任务明确列出的 7 个目录中有 5 个（`sdk/api/schemas/migrations/deployments`）从未落地；验收报告对它们的陈述与仓库现状不符
- **说明**：工程骨架可用且远超「能编译」，但任务写死的接口/迁移/部署目录交付物缺失，不能算完整。

#### P0-03 工程规范（代码格式/测试/API版本/迁移/日志/错误码/配置/Git/CI）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - CI：`ls -la .github/workflows/` → `NO .github`（**仓库无 `.github` 目录，CI 完全不存在**）
  - 错误码：`grep -rn "ErrCode\|ErrorCode" --include="*.go" internal/` → **0 命中**
  - 日志：`grep -rln "slog\|zap\|logrus" --include="*.go" internal/ cmd/` → 仅 `internal/controlplane/login_e2e_test.go`（测试文件）；生产代码一律裸用标准库 `log.Printf`
  - 配置：无配置模块，`os.Getenv` 散落在 `cmd/rsi-web/main.go:80,156,219,…` 等 13+ 处
  - 迁移：无 `migrations/` 目录，只有 GORM `AutoMigrate`（`internal/store/db.go:70-72`）
- **实际具备**：`Makefile:9-19` 提供 `build / test / vet / fmt` 四个目标；`gofmt -l internal/` 空；`docs/development/branch-and-pr-workflow.md` 有 Git 分支流程
- **实际缺失**：**CI（零配置）**、**错误码体系（零实现）**、**日志规范（无统一 logger）**、**配置管理模块**、**API 版本规范文档**、**显式 migration 文件**
- **说明**：9 个子项里 3 项（格式/测试/Git）成立，6 项缺失，其中「CI」是完全的零交付。这条最容易被误读为「工程化完善」。

#### P0-04 架构基线（C4 图、容器图、模块依赖图、数据流图、部署拓扑图）
- **判定**：保持 ACCEPTED
- **证据**：
  - `docs/architecture/architecture-baseline.md:5` —— `## 1. C4 Context（系统上下文）`（ASCII 框图）
  - `:24` —— `## 2. Container（容器/服务）`
  - `:38` —— `## 3. 模块依赖（internal/ 包划分）`
  - `:53` —— `## 4. 核心数据流`
  - `:63` —— `## 5. 部署拓扑（MVP 单机 → 企业 K8s）`
  - 另有 `architecture_plan.html`（图形化五平面架构）
- **说明**：5 类图全部有对应章节。
- **✅ 附带发现的文档失真（已修，不改变本条判定）**：`architecture-baseline.md` 原第 2/3 节的图里画了 `experiment` 包和 `Agent Runtime (Python)`，但 `internal/experiment` **在代码里零生产引用**（见 P3-03），且 Agent Runtime 是 Go 实现（`internal/agent`），不是 Python。图为设计意图而非实际代码结构。已按代码现状修正容器图（`(Go)`）与模块依赖图（`experiment` 移出依赖链、补 `agent`/`store`/`model`），并在图下补「本图反映代码现状」说明。

---

### P1 Control Plane 与核心数据模型

#### P1-01 核心数据模型（14 实体）
- **判定**：保持 ACCEPTED（附两条需记录的偏差）
- **证据**：
  - `internal/store/db.go:39-66` —— `allModels` 实际 `AutoMigrate` **27 个模型**
  - `internal/model/model.go` 18 个核心 struct（`:24 Organization` … `:423 ModelProfile`）+ `persist.go`/`adapter_registry.go`/`meta_iteration.go`/`program_registry.go`/`task_checkpoint.go` 另 12 个 = **30 个 struct**
  - `internal/store/repository.go` 共 **78 个方法**，覆盖 Organization/Project/Program/ProgramVersion/Workload/Contract/Goal/Task/Candidate/Experiment/Evaluation/Adapter/AdapterCapability/User/Membership/ModelProfile/Knowledge/ArtifactRecord 等
- **实际具备**：14 实体要求被**大幅超出**（27 张表在线上表结构里），核心链路的实体全部有 Repository 读写方法
- **偏差 1（死表）**：`model.Artifact`（`model.go:331`）与 `model.ExperimentAttempt`（`model.go:289`）被 AutoMigrate 建表，但**全仓无任何生产实例化**
  - `grep -rn "model.NewExperimentAttempt\|model.Artifact{" internal/ cmd/ | grep -v _test` → 只有定义处 `model.go:302`，无调用方
  - `model.Artifact` 已被 `model.ArtifactRecord`（`persist.go:52`，注释「精确镜像 artifact.Artifact，不复用休眠的 model.Artifact（语义不一致）」）取代
- **偏差 2（表述过时）**：TASKS.md 写的「14 实体」在代码里已是 27 表 / 30 struct，表述与现状不一致（数量超出，不是缺陷，但描述失真）
- **说明**：能力达成，但「14 实体」这个表述已过时，且存在 2 张建了表却永远没数据行的休眠表。

#### P1-02 数据库实现（PostgreSQL + Migration + Repository + 乐观锁）
- **判定**：保持 ACCEPTED
- **证据**：
  - PostgreSQL：`internal/store/db.go:4` `"gorm.io/driver/postgres"`；`:12` `DefaultDSN = "host=localhost user=rsi … port=5432"`；5 套独立测试库 DSN（`:12/15/18/22/26`）
  - Migration：`db.go:70-72` `func Migrate(db *gorm.DB) error { return db.AutoMigrate(allModels...) }`
  - Repository：`repository.go:24 NewRepository` + 78 个方法
  - 乐观锁：`repository.go:16-17` `var ErrVersionConflict = errors.New("version conflict")`；`:234-237` `// 仅当当前 version 匹配时才更新，否则返回 ErrVersionConflict` + `Where("id = ? AND version = ?", taskID, expectedVersion)`
- **说明**：4 项全部真实且接入生产（`cmd/rsi-web/main.go:153-156` 用 `RSI_DB_DSN` 连接）。Migration 是 AutoMigrate 而非版本化脚本，但任务未要求版本化。

#### P1-03 核心 API（Project/Program/Workload/Goal/Task/Candidate/Experiment）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/controlplane/router.go:18-27`（10 条路由）：`POST /organizations`、`POST|GET /projects`、`POST|GET /programs`、`POST /workloads`、`POST /contracts`、`POST /goals`、`POST /tasks`、`GET /tasks/:id`
  - `cmd/rsi-web/main.go` 另有 42 条：`GET|POST|PUT|DELETE /programs…`(`:751-764`)、`GET|POST /optimization/tasks…`(`:1214-1271`)
  - **Candidate / Experiment 无任何独立端点**：`grep -n 'api\.\(GET\|POST\|PUT\|DELETE\)' cmd/rsi-web/main.go internal/controlplane/router.go | grep -iE "candidate|experiment"` → **0 命中**
- **实际具备**：Project / Program / Workload / Goal / Task 五个资源的完整 CRUD 或创建+查询端点，且全部挂了 RBAC 权限点
- **实际缺失**：Candidate 与 Experiment 只是作为 Task 详情的嵌套数据被读出（`runner.Get(id)` 返回的 Task 内含 Report），**没有独立的 create/list/get 端点**，外部无法单独查询某个 Candidate 或 Experiment
- **说明**：7 个资源里 5 个达标、2 个只能间接读到，不满足任务列出的完整集合。

#### P1-04 状态机（Task/Candidate/Experiment + 合法性检查 + 幂等）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/statemachine/statemachine.go:20 type Machine`、`:84 func (m *Machine) CanTransition(entityType, from, to string) bool` —— 实现完整：Task 主链 `:16-19`、迭代回环 `:46-49`、Candidate 链 `:60-68`、Experiment 链 `:70-79`
  - **但 `internal/statemachine` 在非测试代码里零引用**：
    ```
    $ grep -rn "internal/statemachine" --include="*.go" internal/ cmd/ | grep -v "^internal/statemachine/" | grep -v "_test.go"
    internal/controlplane/final_report.go:20://   - statusAccepted：internal/statemachine/statemachine.go:69 中候选终态转换
    ```
    仅 1 条**注释**引用，无 import、无 `CanTransition` 调用（`grep -rn "CanTransition" | grep -v "_test\|^internal/statemachine/"` → 0）
  - 生产路径的状态推进是直接赋值，无合法性检查：
    - `internal/controlplane/runner.go:301` `t.Status = "CANCELLED"`
    - `internal/controlplane/runner.go:627` `t.Status = "COMPLETED"`
    - `internal/controlplane/runner.go:1044` `live.Status = "CREATED"`
    - `internal/controlplane/persist.go:284` `prg.Status = "READY"`
- **实际具备**：完整、有测试（`statemachine_test.go` 88 行）的 Task/Candidate/Experiment 三套状态机；乐观锁提供并发幂等基础（`UpdateTaskStatus` 带 expectedVersion）
- **实际缺失**：状态机**从未在生产路径执行过**。没有任何一次状态变更被 `CanTransition` 校验，非法转换在生产环境不会被拒绝
- **说明**：典型 A 类问题——库写得很完整，但接线漏了，等于能力不存在。

#### P1-05 权限体系（认证/RBAC/审计）
- **判定**：保持 ACCEPTED
- **证据**：
  - 认证（真实密码校验 + 签名 token）：
    - `internal/controlplane/auth.go:11` `"golang.org/x/crypto/bcrypt"`；`:71` `bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password))`
    - `internal/auth/token.go:1-5` —— 「token 格式：base64url(payload_json) "." base64url(HMAC-SHA256(derivedKey, payload_json))…签名密钥通过域分离派生自 RSI_SECRET_KEY（32 字节）」
  - RBAC（7 角色 × 8 权限点 + 中间件强制）：
    - `internal/rbac/rbac.go:6-13` 7 个角色；`:17-24` 8 个 Action；`:26-48` rolePermissions 表
    - `internal/controlplane/middleware.go:53-66 RequirePermission` → `:59 if !rbac.HasPermission(role, action) { … c.Abort() }`
    - 实际挂载：`internal/controlplane/router.go:18,19,21,23,24,25,26`；`cmd/rsi-web/main.go:590,761`
  - 审计（中间件 + 落库）：
    - `internal/controlplane/router.go:16` `api.Use(RequireAuth(signer), Audit(repo))` —— **全局挂载**
    - `middleware.go:70-82` `Audit` → `_ = repo.Create(model.NewAuditLog(actor, c.Request.Method+" "+c.FullPath(), …))`
    - 业务侧显式审计 12 处：`cmd/rsi-web/main.go:246,522,631,723,859,907,952,1071,1086,1102,1129,1231`
    - `internal/controlplane/admin.go:42 ListAuditLogs` + `:86 Audit`
- **说明**：三件套（认证/RBAC/审计）全部真实实现且**全部接入生产中间件链路**，是本轮核实里完成度最高的项之一。`ROADMAP.md` 里「前端真实登录 P1-05 仅 header 模拟」是已完成的旧待办，当前已是 bcrypt+HMAC 真实现。

---

### P2 Generic Adapter SDK 与程序接入

#### P2-01 Adapter Manifest（Adapter ID/Version/能力分级 L0-L4/参数 Schema/指标 Schema/运行时要求）
- **判定**：保持 ACCEPTED（附 1 条重要备注）
- **证据**：
  - `internal/adapter/manifest.go:112-152 type Manifest` —— `AdapterID`(`:114`)、`Version`(`:120`)、`SDKVersion`(`:122`)、`Type`(`:124`)、`CapabilityLevel`(`:127`)、`Capabilities`(`:129`)、`ParameterSchemas`(`:145`)、`MetricSchemas`(`:147`)、`RuntimeRequirements`(`:149`)
  - 能力分级常量：`manifest.go:28-36` `CapabilityObserve="L0"` … `CapabilityAdvancedOptimization="L4"`
  - 参数 Schema：`manifest.go:156-181 type ParameterSchema`（Name/Type/Default/Min/Max/Enum/Scope/Mutability/Risk/RestartRequired）
  - 指标 Schema：`manifest.go:184-194 type MetricSchema`（Name/Type/Unit/LowerIsBetter）
  - 运行时要求：`manifest.go:197-210 type RuntimeRequirements`（OS/Arch/Tools/MemoryMB/CPUCores/DiskMB）
- **⚠️ 备注（L0-L4 只有声明，没有分级判定）**：
  - `CapabilityLevel` 的全部读取点只有 3 处，且**全部是格式校验或透传**：
    - `internal/adapter/registry.go:332-333` `if m.CapabilityLevel != "" && !validCapabilityLevel(m.CapabilityLevel) { return fmt.Errorf("%w: 非法 capability_level %q"…) }` —— 只校验字符串属不属于 5 个合法值
    - `internal/adapter/remote/external_manifest.go:59` `CapabilityLevel: adapter.CapabilityLevel(em.CapabilityLevel)` —— 透传
    - `internal/controlplane/adapter_service.go:167` `CapabilityLevel: string(m.CapabilityLevel)` —— 透传给前端展示
  - **没有任何代码依据 L0/L1/L2/L3/L4 做能力门禁**（例如「L2 才能跑 benchmark」「L3 才能改源码」）。`grep -rn "\.CapabilityLevel" internal/ cmd/ | grep -v _test` 无第 4 个读取点
  - 真正的能力门禁走的是 `Capabilities []string` + `SupportsCapability`（`registry.go:237` `if e.manifest.SupportsCapability(cap)`），与 L0-L4 无关
  - 注意：`internal/adapter/container.go` 里的 `L1/L2/L3` 是完全无关的另一套语义（serve 探活层级：L1 运行态 / L2 HTTP / L3 日志心跳），不是 Adapter 能力分级
- **说明**：Manifest 作为「能力声明模型」6 个字段齐全，达标；但「能力分级 L0-L4」在语义上是**纯元数据**，平台从未按级别决定任何行为。

#### P2-02 Generic Adapter SDK（12 个方法）
- **判定**：保持 ACCEPTED（附 1 条备注）
- **证据**：
  - `internal/adapter/sdk.go:6-45 type Adapter interface` —— 12 个方法逐个有定义：`Describe`(`:9`)、`Discover`(`:12`)、`ValidateEnvironment`(`:15`)、`Inspect`(`:18`)、`DiscoverParameters`(`:21`)、`ApplyConfiguration`(`:25`)、`Start`(`:30`)、`Stop`(`:33`)、`HealthCheck`(`:36`)、`CollectMetrics`(`:39`)、`Benchmark`(`:42`)、`ValidateCorrectness`(`:44`)
  - 扩展接口：`SourceOptimizationAdapter`(`:61-72`，6 方法)、`EvidenceAdapter`(`:105`)、`DistributedSystemAdapter`(`:112-124`，5 方法)
  - 平台侧实际调用点数（排除 adapter 包自身与测试）：`Describe`=8、`Discover`=3、`Inspect`=2、`DiscoverParameters`=2、`ApplyConfiguration`=3、`Start`=4、`Stop`=14、`Benchmark`=2、`ValidateCorrectness`=2
- **⚠️ 备注（3 个方法平台侧零调用）**：
  - `ValidateEnvironment` / `HealthCheck` / `CollectMetrics` 在 `internal/`、`cmd/` 里除「定义」「permission.go 的操作名常量」「适配器实现」外**无调用方**
  - `grep -rn "ValidateEnvironment" internal/ cmd/ | grep -v _test` → 只有 `permission.go:22,36`（权限操作名字符串）+ 各适配器的实现函数，**无一处平台代码发起调用**
  - `HealthCheck` 同理（`permission.go:28,37`）；`CollectMetrics` 同理（`permission.go:29,37`）
  - serve 就绪判定走的是 `internal/adapter/container.go` 自己的 L1/L2/L3 探活（`:1148 waitServeReady`），不经过 `Adapter.HealthCheck`
  - benchmark 指标采集走 `Adapter.Benchmark`（`benchmark.go:154` `m, err := a.Benchmark(actx)`），不经过 `Adapter.CollectMetrics`
- **说明**：SDK 契约本身（12 接口）完整且被所有适配器实现，作为「接口定义交付物」达标；但有 1/4 的方法（3/12）在平台侧是死方法，写适配器的人会以为这三个会被调用，实际永远不会。

#### P2-03 Adapter Registry（注册/版本管理/能力管理/兼容性验证/Contract Test）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - 注册：`internal/adapter/registry.go:52 func (r *Registry) Register(a Adapter) error` —— `:55 m := a.Describe()`、`:56 validateManifest(m)`、`:63-66` 同 ID 同版本返回 `ErrAdapterExists`、同 ID 升级保留既有状态
  - 版本管理：`registry.go:63-66`（`existing.manifest.Version == m.Version` 去重升级）+ `:416 majorVersion(v)`
  - 能力管理：`registry.go:233 ListByCapability`、`:237 SupportsCapability`
  - 兼容性验证：`registry.go:399 func ValidateCompatibility(m *Manifest, rt RuntimeInfo) error`；`internal/adapter/compatibility.go:14 CompatibilityResult`（SDKCompatible/OSCompatible/ArchCompatible/IsolationLevel/CheckedAt）
  - **Contract Test 不存在**：`grep -rni "contracttest\|contract test\|契约测试" --include="*.go" internal/ cmd/` 仅 2 处**注释**提到必须做：
    - `manifest.go:6` —— 「每个 Adapter 必须通过 Capability Manifest 声明自身能力，**并通过 Contract Test 证明能力可用**」
    - `manifest.go:113` —— 「注意：Manifest 是能力声明，不是能力证明——Adapter 注册时仍需通过 Contract Test」
  - 实际注册流程（`registry.go:52-72`）只做 `validateManifest`（字段格式）+ 存在性检查，**没有任何一个方法真的调用一遍 Adapter 的 12 个接口来证明能力可用**
  - `internal/adapter/contract.go` 里的 `RunCorrectnessContract` 是**业务正确性契约**（对比输出/不变量断言），与「能力 Contract Test」是两回事
- **实际具备**：注册 / 版本去重与升级 / 能力索引查询 / 兼容性校验（SDK 主版本 + OS + Arch + 隔离级别），4 项真实且接入生产（`bootstrap.Builtins()` → `cmd/rsi-web/main.go:316`）
- **实际缺失**：**Contract Test（能力可用性证明）** —— 设计文档两处明写必须有，代码里零实现。这是「声明即可注册」与「证明才能注册」的差别
- **说明**：5 项里 4 项成立、1 项完全缺失，且缺失的是安全/可信最关键的那一项。

#### P2-04 通用 Go 示例程序（参数配置/运行指标/可重复负载/正确性验证/启停/版本识别）
- **判定**：保持 ACCEPTED
- **证据**：
  - `examples/go-demo/main.go`（257 行）
  - 参数配置：`main.go:47-52` —— `-mode`(`once/bench/serve`)、`-workers`、`-buffer`、`-size`、`-profile`、`-version`
  - 版本识别：`main.go:29 const version = "1.0.0"`；`:52 -version flag`；`:57 fmt.Println("go-demo " + version)`
  - 可重复负载：`-size`/`-workers` 确定性地驱动并行求和负载
  - 运行指标：`-profile` 输出 CPU profile（供 `goadapter.LocateHotspots` 消费，`goadapter/source.go:105`）
  - 正确性验证：`examples/go-demo/main_test.go` + `goadapter.ValidateCorrectness`（`goadapter.go:206`）
  - 启停：`goadapter.Start/Stop/HealthCheck`（`goadapter.go:125/143/158`）
- **说明**：6 项全部有对应实现，且被 goadapter 端到端消费（`goadapter_e2e_test.go`）。

#### P2-05 Language Adapter 基础能力（Go，预留 C/C++/Java/Python/Rust 扩展接口）
- **判定**：保持 ACCEPTED
- **证据**：
  - `goadapter` 12 个 SDK 方法全实现：`goadapter/goadapter.go:44 Describe`、`:56 Discover`、`:76 ValidateEnvironment`、`:88 Inspect`、`:107 DiscoverParameters`、`:115 ApplyConfiguration`、`:125 Start`、`:143 Stop`、`:158 HealthCheck`、`:171 CollectMetrics`、`:188 Benchmark`、`:206 ValidateCorrectness`
  - 源码优化 7 方法：`goadapter/source.go:66 ParseSource`、`:90 AnalyzeSource`、`:105 LocateHotspots`、`:135 CollectProfile`、`:177 ApplyPatch`、`:211 Build`、`:252 RunTests`
  - **实际情况大幅超出「预留接口」要求**：不止预留，7 个语言适配器全部实现，共 26092 行
    - `cppadapter`（`cppadapter.go:309 ValidateEnvironment` / `:340` 段注释「Start/Stop/HealthCheck：一次性 CLI」/ `:347 HealthCheck`）
    - `javaadapter`（`javaadapter.go:45 Capabilities` / `:297 ValidateEnvironment` / `:339 CollectMetrics`）
    - `pyadapter`（`pyadapter/adapter.go:26 Capabilities`）、`rustadapter`（`rustadapter.go:119 ValidateEnvironment` / `:416 HealthCheck` / `:531 CollectMetrics`，953 行）
    - `csharpadapter`（`csharpadapter.go:776`）、`jsadapter`（`jsadapter/jsadapter.go`，607 行 + 9 辅助文件）、`phpadapter`（`phpadapter/phpadapter.go`，621 行 + 6 辅助文件）
  - 语言归一化：`manifest.go:78-100 CanonicalLanguage`（处理 `C#`/`csharp`/`cs`/`.net`/`dotnet` 别名）
- **说明**：任务只要求 Go + 预留扩展，实际是 8 语言全实现（含 C/C++/Java/Python/Rust/C#/JS/PHP），验收口径应更新。

---

### P3 Experiment Plane 与 Worker 执行体系

#### P3-01 Worker Manager（注册/心跳/能力识别/调度/故障检测/任务恢复）
- **判定**：保持 ACCEPTED
- **证据**：六项逐条
  - **注册**：`internal/worker/worker.go:104 func (m *Manager) Register(w *Worker) error`
  - **心跳**：`worker.go:126 func (m *Manager) Heartbeat(workerID string) error`；接收端 `internal/controlplane/worker_handler.go:124 if err := h.mgr.Heartbeat(workerID)`；发送端 `internal/worker/agent.go:72 go a.heartbeatLoop(ctx)` → `:101 func (a *Agent) heartbeatLoop`
  - **能力识别**：`worker.go:175 func (m *Manager) ListByCapability(cap string)`、`:388 hasCapability`；调度侧 `internal/worker/dispatcher.go:297 hasAllCapabilities`、`:222 CanDispatch`
  - **调度**：`worker.go:214 func (m *Manager) Assign(workerID, jobID string, req Requirements) (*Lease, error)`；`dispatcher.go:94 Claim`、`:68 Enqueue`、`:75 EnqueueBatch`、`:264 DispatchAndWait`
  - **故障检测**：`worker.go:188 func (m *Manager) DetectFailures() []string` —— `:197 if now.Sub(w.LastHeartbeat) > m.leaseTTL { w.Status = StatusOffline … }`；**周期执行已装配**：`cmd/rsi-web/main.go:417-424` `go func() { t := time.NewTicker(10 * time.Second) … _ = workerManager.DetectFailures(); _ = dispatcher.RequeueExpiredJobs() }()`
  - **任务恢复**：`dispatcher.go:162 func (d *Dispatcher) RequeueExpiredJobs() []string`（`// 把过期 lease 对应的 Job 重置为 PENDING、attempt+1、重新入队`）；同上一处 10s ticker 周期调用
  - **真分布式 Worker 独立进程**：`cmd/rsi-worker/main.go:1-5` —— 「通过 HTTP 向平台控制面注册/心跳/领任务（claim），在自身进程内复用 adapter/benchmark/sandbox 执行原语真实执行 benchmark，再回传结果」；`internal/worker/agent.go:56 func (a *Agent) Run` 主循环注册→心跳→claim→执行→回传
- **说明**：6 项全部真实实现**且全部接入生产路径**（main.go 的 ticker 是两个 goroutine 真在跑，不是只写了函数）。`ROADMAP.md` 里「Worker 真正分布式执行 P3-01 进程内内存态」这条待办已被 `feature/worker-distributed` 补齐（`agent.go`/`client.go`/`protocol.go`/`worker_handler.go` 全套）。
- **遗留局限（不影响本条判定）**：Job 队列是内存态（`dispatcher.go:28 // Dispatcher 维护控制面内存态 Job 队列`，`jobs map[string]*Job` + `queue []string`），控制面进程重启会丢未完成 Job；WorkerRecord 有落库但 Job 本身没有。

#### P3-02 Sandbox（CPU/Memory/Disk/PID/Network/Filesystem/Timeout 隔离）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/sandbox/sandbox.go:1-8` —— 文档注释原文：
    - `:4` 「真实强制：执行超时（context + 进程组 kill）、工作目录隔离、子进程隔离、CPU/MaxRSS 采集。」
    - `:5` 「检测式：内存上限在执行后依据真实 MaxRSS 判定超限（非 cgroup 强制）。」
    - `:6-7` 「**字段预留**：CPU 配额 / Disk / PID / Network 在本机（darwin）无 cgroup/namespace，参数已建模，真实强制在部署层（D08/P8）落地，本阶段仅记录。」
  - 字段逐条（`sandbox.go:23-30`）：
    - `:23 CPUQuota … // 核数（cgroup 参数，本机仅记录）`
    - `:24 MemoryLimitMB … // 内存上限（检测式）`
    - `:25 DiskLimitMB … // 磁盘上限（预留）`
    - `:26 PIDLimit … // PID 上限（预留）`
    - `:27 NetworkAllowed … // 是否允许网络（预留）`
    - `:28 TimeoutSeconds … // 执行超时（真实强制）`
    - `:29 ReadOnlyRootFS … // 只读根（预留，需 mount namespace）`
  - `Run()` 实际读取的字段（`sandbox.go:67-137`）只有 `TimeoutSeconds`(`:68`) 与 `MemoryLimitMB`(`:134`)；`CPUQuota`/`DiskLimitMB`/`PIDLimit`/`NetworkAllowed`/`ReadOnlyRootFS` **在 `Run()` 里零读取**
- **实际具备**：Timeout 真实强制（`ctx` + `:92 syscall.Kill(-c.Process.Pid, syscall.SIGKILL)` 整进程组 kill）、`WaitDelay` 防孙进程阻塞(`:81`)、工作目录隔离(`:77-79`)、CPU/MaxRSS 采集(`:112-115`)、检测式内存超限判定(`:133-136`)
- **实际缺失**：CPU 配额、Disk、PID、Network、ReadOnlyRootFS **5 项全部只记录不强制**
- **说明**：7 个隔离维度里只有 2 个（Timeout / Memory）真的生效，另 5 个是字段占位。任务标题写的是完整隔离矩阵，实际是 2/7。

#### P3-03 Experiment Manager（实验生命周期 CREATED→…→COMPLETED）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - 实现完整、无缺陷：`internal/experiment/experiment.go`（314 行）
    - 生命周期 18 个状态：`:22-40` `CREATED/VALIDATING/QUEUED/PREPARING/BUILDING/TESTING/WARMING_UP/BENCHMARKING/COLLECTING/AGGREGATING/COMPLETED` + 异常态 `FAILED/CANCELLED/TIMEOUT/RESOURCE_EXCEEDED/ENVIRONMENT_INVALID/WAITING_APPROVAL`
    - Job 模型（Experiment 拆多 Job）：`:59-71` 11 个 JobStatus；`:74-82` 7 种 JobType（BUILD/UNIT_TEST/CORRECTNESS/WARMUP/BENCHMARK/PROFILE/AGGREGATE）
    - 转换与重试：`:191 Transition`、`:227 TransitionJob`、`:242 RetryJob`
    - 恢复协调器：`reconciler.go:22 func (r *Reconciler) Reconcile() int`
  - **但整个包在非测试代码里零引用**：
    ```
    $ grep -rn "internal/experiment" --include="*.go" internal/ cmd/ | grep -v "^internal/experiment/" | grep -v "_test.go"
    （空）
    ```
    `internal/experiment/` 只有 4 个文件：`experiment.go`、`experiment_test.go`、`reconciler.go`、`reconciler_test.go`。没有任何 `main.go` 装配、没有 HTTP 端点、没有 controlplane 调用
- **实际具备**：完整生命周期状态机 + Job 拆分 + 转换合法性检查 + 重试 + 过期 lease 重排（`reconciler.go:28 for _, lease := range r.workers.ExpiredLeases()`）
- **实际缺失**：从未接入生产路径。生产环境的「实验」是 `controlplane/runner.go` 直接跑 benchmark 循环 + `model.Experiment` 落库表达，**不经过 Experiment Manager**，因此生命周期状态机、Job 拆分、重试恢复在生产里全部不存在
- **说明**：典型 A 类问题。这是本轮核实里「代码质量最高但接线最彻底缺失」的一项——314 行精心实现 + 完整测试，一行都没进生产。

#### P3-04 Benchmark Engine（Dataset/Workload/Warmup/Benchmark/Metrics/Result/Reproduction）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：7 项逐条
  - Workload ✅：`internal/benchmark/benchmark.go:24-31 type Workload`（DurationSeconds/WarmupSeconds/Concurrency/RequestRate）
  - Warmup ✅ 真实执行：`benchmark.go:136-139` `if workload.WarmupSeconds > 0 { _, _ = a.Benchmark(actx) }`，注释「正式采集前先跑一轮丢弃结果，预热 JIT 编译、缓存、连接池」；serve 路径 `serve_benchmark.go:476 resolveServeWarmupSeconds` + `:517 runServeWarmup`
  - Benchmark ✅：`benchmark.go:105 RunBenchmark`，多轮 `:139 for i := 0; i < e.rounds; i++ { m, err := a.Benchmark(actx) }`
  - Metrics ✅：`benchmark.go:33-38 MetricStats{Values/Mean/Median/StdDev}`、`:198 computeStats`
  - Result ✅：`benchmark.go:58-74 BenchmarkResult`（含 ExperimentID/CandidateID/TaskID/ProgramID/AdapterID/AdapterVersion/WorkloadID/Configuration）
  - **Dataset ✗（只有 hash 字符串）**：`benchmark.go:24 Workload` 里没有 Dataset；只有 `internal/model/model.go:115 DatasetHash string`（`Workload` 表的一个 128 字节列）与 `internal/controlplane/handler.go:46 DatasetHash`。全仓无 Dataset 实体、无数据集版本、无数据集内容引用
  - **Reproduction △（不在 benchmark 内，由 replay 模块间接承载）**：`grep -rni "reproduc\|复现" internal/benchmark/` 只有 3 条「结果可读且可复现」的注释性表述（`load_matrix.go:382`、`mode.go:75`、`load_matrix_test.go:660`），**benchmark 包内没有可复现性工件/重跑入口**
- **实际具备**：Workload / Warmup / Benchmark 多轮 / Metrics(Mean/Median/StdDev) / Result 全关联；正确性前后检查（`:124-131` 前置、`:170-179` 后置）；负载矩阵（`load_matrix.go` + `load_matrix_runner.go`）
- **实际缺失**：Dataset 只有 hash 占位（无实体、无管理）；Reproduction 不在本包（能力上由 `internal/replay` 的 `ReplayArtifact` 提供，见 P9-03，但那是另一个任务的交付物）
- **说明**：7 项里 5 项实打实，Dataset 是半项（只有 hash 字段），Reproduction 是跨任务借的。

#### P3-05 Artifact Manager（程序版本/配置/补丁/构建产物/日志/Profile/结果）
- **判定**：保持 ACCEPTED
- **证据**：
  - `internal/artifact/artifact.go:24-33` 9 种类型：`SOURCE / BINARY / BUILD_LOG / TEST_REPORT / PROFILE / METRICS / BENCHMARK / ENVIRONMENT / REPLAY_ARTIFACT`
  - 逐项对照：程序版本+配置+补丁→`ArtifactSource`(源码与 patch)；构建产物→`ArtifactBinary`；日志→`ArtifactBuildLog`；Profile→`ArtifactProfile`；结果→`ArtifactBenchmark`/`ArtifactMetrics`；另有 `ArtifactTestReport`、`ArtifactEnvironment`、`ArtifactReplay` 三个超出要求
  - 接入生产：`cmd/rsi-web/main.go:405-406` `artifactManager := artifact.NewManager(".rsi/artifacts", repo)` + `runner.SetArtifactManager(artifactManager)`；`main.go:1204` `api.GET("/artifacts", … artifactManager.List())`
  - 持久化：`internal/artifact/persist.go:10`（写穿）+ `model.ArtifactRecord`（`persist.go:52`，注释「精确镜像 artifact.Artifact」）
- **说明**：7 类产物全覆盖且超出，落盘 + 落库 + 端点三层都在生产路径上。

---

### P4 RSI Core 与 Optimization Engine

#### P4-01 Goal Manager（优化目标解析/Objective/Constraints/Workload/Budget/Goal Validation）
- **判定**：保持 ACCEPTED
- **证据**：
  - `internal/optimizer/goal.go:8-13 type Constraint`（Metric/Operator/Value）、`:15-21 type Goal`（ID/Minimize/Constraints/MaxExperiments）
  - Objective：`goal.go:17 Minimize []string`
  - Constraints：`goal.go:18 Constraints []Constraint` + `:29 Check(value float64) bool` 六种操作符
  - Budget：`goal.go:20 MaxExperiments int`
  - Goal Validation：`goal.go:29-45 Validate()` —— `:42 if g.MaxExperiments <= 0 { return fmt.Errorf("实验预算必须大于 0") }`、`:33 if !validOperators[c.Operator]`（`:23-25` 只允许 `>= <= > < ==`，注释「受限表达式，禁止任意表达式」）
  - Validation 接入生产 4 处：`internal/optimizer/engine.go:323`、`internal/agent/agent.go:188`、`internal/controlplane/runner.go:210`、`:1027`
  - Workload：绑定在任务创建（`internal/model/model.go:110 type Workload` + `DatasetHash`），`handler.go:141 h.svc.AddWorkload(… req.WorkloadConfig, req.DatasetHash)`；实验时注入 `optimizer.Goal` + `benchmark.Workload`
- **说明**：6 项全部有实现且校验在 4 个生产入口强制执行。

#### P4-02 Program Analyzer（程序结构/运行环境/参数空间/性能指标/资源瓶颈/可优化范围）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/optimizer/program.go:8-14 type ProgramInfo` —— 全部字段只有 5 个：`ProgramID`、`Language`、`Module`、`GoVersion`、`Parameters`
  - `program.go:16-18` 注释原文：「AnalyzeProgram 通过 Adapter 采集程序信息（D07 §3.3 来源一：Adapter 真实发现）。**复用 Adapter 的 Discover / Inspect / DiscoverParameters，不做源码静态分析（L3 能力后续）**」
  - `program.go:5` 注释原文：「ProgramInfo 是目标程序的统一分析结果（**D02 §4 Program Model 的 MVP 子集**）」
  - 函数体仅 19-36 行：`a.Discover`→`language`/`module`；`a.Inspect`→`module`/`go_version`；`a.DiscoverParameters`→`Parameters`
- **逐项对照**：程序结构 △（只有 module，无调用图/模块拓扑）、运行环境 ✗（`ValidateEnvironment` 未调用）、参数空间 ✅（`Parameters []adapter.ParameterSchema`）、性能指标 ✗（在 benchmark 包，不在 Analyzer）、资源瓶颈 ✗（在 `resource_notice.go` 的降级事件里，不在 Analyzer）、可优化范围 ✗
- **实际具备**：语言识别、模块名、Go 版本、参数空间（4 类信息），3 个 Adapter 调用真实执行（`engine.go:354`、`agent.go:253`）
- **实际缺失**：运行环境、性能指标、资源瓶颈、可优化范围 4 个维度不在 Program Analyzer 里
- **说明**：6 个维度只有 1.5 个（参数空间满分 + 程序结构半分）。代码自己诚实标注为「MVP 子集」，但 TASKS.md 记的是完整 6 维度 ACCEPTED。

#### P4-03 Agent Runtime（Planner/Analyst/Hypothesis/Optimizer/Experiment/Evaluator Agent）
- **判定**：保持 ACCEPTED
- **证据**：
  - 角色定义：`internal/optimizer/agent.go:6-14` —— `RolePlanner / RoleAnalyst / RoleHypothesis / RoleOptimizer / RoleExperiment / RoleEvaluator` + `RoleMeta`
  - 实际 LLM 驱动实现（`internal/agent/agent.go`，7549 行）：
    - Planner：`:227 r.emit("planner", "status", "RESUMING"…)`、`:252`、`:267 r.emit("planner", "status", "PLANNING", …)`（规则化阶段编排，注释 `:648-651` `{Name:"baseline_analysis", Agent:"analyst"…}`）
    - Analyst：`:690 c := r.clientFor(llm.RoleAnalyst)`；`:293-299` 真实 LLM finding；prompt `:616 analystRole`
    - Hypothesis：`:725 c := r.clientFor(llm.RoleHypothesis)`；`:303-309`；prompt `:620`
    - Optimizer：`:761 r.clientFor(llm.RoleOptimizerParam)`；`:792 r.clientFor(llm.RoleOptimizerSource)`
    - Experiment：确定性 `benchmark.Engine`（注释 `:8` 「Experiment 通过确定性引擎执行 Benchmark（真实工具，不交给模型判断）」）
    - Evaluator：复用 `optimizer.Evaluate`（`:445 front := optimizer.ParetoFront(valid, goal.Minimize)`）
  - LLM 网关角色表：`internal/llm/gateway.go:7-11` `RoleAnalyst/RoleHypothesis/RoleOptimizerParam/RoleOptimizerSource/RoleMetaOptimizer`
  - 接入生产：`cmd/rsi-web/main.go:376 runner := controlplane.NewRunner(reg, gw, persister, strategies)`（`gw` 即 LLM gateway）；`internal/controlplane/runner.go:142 NewRunner(reg *Registry, resolver llm.Resolver, …)`
  - 未配模型时降级：`agent.go:11` 注释「未配置模型时（client 为 nil），Run 返回错误，由上层回退到规则化 Engine」
- **说明**：6 个角色全部有真实实现且 4 个走真实 LLM 调用（analyst/hypothesis/optimizer_param/optimizer_source），Planner 规则化 + Experiment 确定性引擎是**设计要求**（`AGENTS.md` 规则 6、`agent.go:8` 注释），不是偷工。降级路径（无模型→规则化 Engine）也在生产路径里。

#### P4-04 Search Space Builder（Continuous/Integer/Categorical/Boolean/Ordinal/Conditional/Derived/Structured/Source 九种）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/optimizer/space.go:10` —— `Type    string      \`json:"type"\` // integer / float / boolean / enum` —— **只有 4 种**
  - `space.go:58` `const nonTunableParamType = "string"` —— `string` 明确**不进**搜索空间（注释解释了原因：会被写成空串破坏程序运行）
  - 全仓无 Ordinal / Conditional / Derived / Structured / Source：
    - `grep -rniE "ordinal|conditional|derived|structured" --include="*.go" internal/optimizer/` → 搜索空间相关 0 命中
    - `grep -rni "Source.*param\|source_type.*param" internal/optimizer/space.go` → 无
- **实际具备**：integer / float / boolean / enum 四种（+ 显式排除 string），配 `Min/Max/Step/Enum/Default` + 4 个透传语义字段（`Description/Scope/Mutability/Risk`，注释 `:14-36` 说明「这四个字段不参与任何搜索计算…只影响候选是怎么被想出来的」）
- **实际缺失**：Ordinal / Conditional（条件依赖）/ Derived（派生参数）/ Structured（结构化参数）/ Source（源码级参数）5 种
- **说明**：任务要求 9 种，实现 4 种，缺失 5 种。其中 Conditional 与 Derived 缺失意味着**参数耦合关系无法表达**，这是调优质量的实际天花板。

#### P4-05 Search Engine（Grid/Random 第一批；TPE/LHS 第二批；Evolution/NSGA-II/LLM 第三批）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/optimizer/search.go` 全文 **103 行，只有 2 个算法**：`:15 RandomSearch` + `:25 (r *RandomSearch) Propose`；`:56 GridSearch` + `:66 (g *GridSearch) Propose`
  - `search.go:8-13 type Searcher interface { Propose(space *SearchSpace, n int) []map[string]interface{} }`
  - 全仓无第二批/第三批算法：
    ```
    $ grep -rniE "TPE|NSGA|LatinHypercube|\bLHS\b|bayes|ExpectedImprovement" --include="*.go" internal/ | grep -v _test.go
    （空）
    ```
- **实际具备**：第一批 Grid + Random（RandomSearch 带固定种子可复现，`search.go:20 NewRandomSearch(seed int64)`）
- **实际缺失**：第二批 TPE / LHS；第三批 Evolution / NSGA-II / LLM 驱动搜索 —— **全部 5 个算法零实现**
- **说明**：任务用分号写清了三批交付节奏，代码只完成第一批。TASKS.md 记 ACCEPTED 等于把「第一批完成」表述成「三批完成」。

#### P4-06 Candidate Manager（生成/版本/父子/差异/排序/Pareto Front）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：6 项逐条
  - 生成 ✅：`internal/optimizer/candidate.go:36 func (m *CandidateManager) Add(config map[string]interface{}, parentID string) *Candidate`
  - 排序 ✅（去重）：`candidate.go:49 Dedup`、`:64 configKey`（确定性 key）
  - Pareto Front ✅：`candidate.go:81 ParetoFront(evals []*EvaluatedCandidate, objectives []string)`、`:102 dominates`；**接入生产**：`engine.go:463 front := ParetoFront(valid, goal.Minimize)`、`agent.go:445 front := optimizer.ParetoFront(valid, goal.Minimize)`
  - 父子 △（字段有，链路从未建立）：`candidate.go:15 ParentID string`；但**全部 3 个生产调用点传的都是空串**：
    - `internal/optimizer/engine.go:413 c := cm.Add(cfg, "")`
    - `internal/agent/agent.go:402 c := cm.Add(cfg, "")`
    - `internal/agent/agent.go:977 c := cm.Add(cfg, "")`
  - **版本 ✗**：`Candidate` struct（`candidate.go:12-16`）只有 `ID / Config / ParentID`，无 Version 字段；`internal/model/model.go:234 Candidate` 也无版本号
  - **差异 ✗**：全仓无候选配置 diff：`grep -rniE "func .*Diff|configDiff|Patch diff|候选差异" --include="*.go" internal/optimizer/` → 0 命中（`patch` 只有 `SourceOptimizationAdapter.ApplyPatch`，是源码 patch 不是配置 diff）
- **实际具备**：候选生成、配置去重、Pareto 非支配排序（真实接入 engine 与 agent 两条主链路）
- **实际缺失**：**版本**（无字段）、**差异**（无任何 diff 函数）、**父子关系**（字段在，但生产永远传空串，候选树是平的）
- **说明**：6 项里 3 项实打实（生成/排序/Pareto）、1 项半死（父子）、2 项零实现（版本/差异）。`ParetoFront` 是真接入的，这点不能贬。

#### P4-07 Evaluator（Correctness/Constraint/Performance/Statistical/Regression/Pareto）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：6 项逐条（`internal/optimizer/evaluator.go`）
  - Correctness ✅：`:54-63` `if !res.Correctness.Passed { eval.Classification = ClassInvalid … }`
  - Constraint ✅：`:65-81` 逐条硬约束，缺指标保守判 `ClassInfeasible`
  - Performance ✅：`:83-95` 与基线比
  - Regression ✅：`:20-24` `const regressionThreshold = 0.30`（注释「MVP 用 30%（go-demo 的 CPU/内存指标量级小、噪声大，5% 会误判）；**后续接入 Bootstrap Confidence Interval 后收紧为统计显著判定（D02 §9.4）**」）；`:89 if baseOK && candOK && cand > base*(1+regressionThreshold)`
  - **Statistical ✗（只是轮次计数）**：`:93-97`
    ```go
    // 4. Statistical Confidence：轮次不足标记 PROMISING（D02 §9.3 / D04 §11.2 初筛 3 轮）。
    if res.Rounds < 3 {
        eval.Classification = ClassPromising
        eval.Reason = fmt.Sprintf("采样轮次不足（%d < 3），暂无法做统计判定", res.Rounds)
        return eval
    }
    ```
    没有置信区间、没有显著性检验、没有 Bootstrap。`grep -rniE "bootstrap|confidence interval|t-test|p-value|significan" --include="*.go" internal/optimizer/` → 0 命中
  - Pareto △（在 Candidate Manager 里，不在 Evaluator）：`candidate.go:81`，由 `engine.go:463` 在候选集合层做，注释 `evaluator.go:44-45` 已说明「Pareto 非支配排序由 Candidate Manager 在候选集合层完成」
- **实际具备**：Correctness / Constraint / Performance / Regression（阈值 30%）/ Pareto（跨包）
- **实际缺失**：Statistical Confidence —— 只有 `Rounds < 3` 一个计数判断，无任何统计推断。代码注释两处（`:22-23`、`:43`）自认「统计可信度 MVP 简化为轮次>=3」
- **说明**：6 项里 4 项在 Evaluator 内实现 + Pareto 跨包实现，Statistical 是空壳。任务标题里的「Statistical」与实现差距最大。

---

### P5 Knowledge & Data Plane

#### P5-01 知识模型（Raw Evidence/Structured Facts/Hypothesis/Validated Pattern/Generalized Knowledge）
- **判定**：保持 ACCEPTED
- **证据**：
  - `internal/knowledge/knowledge.go:13-19` 五层：`TypeRawEvidence="RAW_EVIDENCE"` / `TypeStructuredFact="STRUCTURED_FACT"` / `TypeHypothesis="HYPOTHESIS"` / `TypeValidatedPattern="VALIDATED_PATTERN"` / `TypeGeneralized="GENERALIZED_KNOWLEDGE"`
  - 可信度 K0~K5：`knowledge.go:26-33`
  - 状态：`knowledge.go:36-43` 5 个（ACTIVE/DEPRECATED/SUPERSEDED/INCOMPATIBLE/NEEDS_REVALIDATION）
  - **层级与可信度不可混淆的强制校验**：`knowledge.go:75-83 allowedLevels` 表 + `:87 levelAllowed` + `:104-116 Validate()` —— `:108 if !levelAllowed(k.Type, k.Confidence.Level) { return fmt.Errorf("知识类型 %s 不允许可信度 %s"…) }`
  - **「不能把 LLM 推测当已验证知识」的强制校验**：`knowledge.go:111-115` `if k.Type == TypeValidatedPattern || k.Type == TypeGeneralized { if len(k.Evidence.SourceExperimentIDs) == 0 { return fmt.Errorf("%s 必须有实验证据来源", k.Type) } }`
  - 证据与范围：`:47-51 Scope`（Language/Domain/Runtime）、`:54-57 Evidence`（SourceExperimentIDs/ArtifactIDs）
- **说明**：5 层知识 + 6 级可信度 + 交叉约束校验，比任务要求更严（多了「已验证知识必须有实验证据」这条硬门禁）。

#### P5-02 知识存储（PostgreSQL 元数据/指标/产物/向量检索）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - 元数据 ✅：`internal/model/persist.go:34-46 type Knowledge`（表 `knowledge_items`）；`internal/store/repository.go:601 UpsertKnowledge`、`:612 ListKnowledge`、`:619 UpdateKnowledgeStatus`
  - 写穿 ✅：`internal/knowledge/store.go:44-75 Create` —— `:63 if s.repo != nil { if err := s.repo.UpsertKnowledge(knowledgeToModel(k)); err != nil { return err } }`；注释 `:41` 原文「严格写穿：先落库（幂等 upsert，重复 ID 覆盖不报错），落库失败不写内存」
  - 启动重建 ✅：`internal/knowledge/store.go:127`（Hydrate）+ `cmd/rsi-web/main.go:429 hydrateRuntime(knowledgeSvc, artifactManager, workerManager)`
  - **向量检索 ✗ 零实现**：
    ```
    $ grep -rniE "vector|embedding|pgvector|similarity|cosine" --include="*.go" internal/knowledge/ internal/store/ internal/model/
    （空）
    ```
- **实际具备**：PostgreSQL 关系型元数据存储（严格写穿 + 启动 Hydrate + 状态流转）
- **实际缺失**：**向量检索零实现** —— 无 embedding 生成、无向量列、无相似度检索、无 pgvector 依赖
- **说明**：4 项里 3 项真实（元数据/写穿/重建），向量检索是「设计里写了、代码里没有」。当前检索能力仅 `Filter` 的标量等值过滤。

#### P5-03 Knowledge API（Create/Query/Update/Validate/Deprecate）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - Query ✅：`cmd/rsi-web/main.go:1183-1197` `api.GET("/knowledge", …)` —— `:1187 ListByType(TypeValidatedPattern)`（type=pattern）、`:1189 ListByType(TypeStructuredFact)`（type=issue）、`:1191 ListAll()`
  - Validate ✅（但只在内部 Create 时）：`knowledge.go:104 Validate`，由 `store.go:50 if err := k.Validate(); err != nil` 调用
  - Create △（无端点，仅内部自动化）：`internal/controlplane/knowledge_service.go:29 PersistTaskKnowledge` → `:43 for _, k := range knowledge.ExtractKnowledge(out) { _ = s.store.Create(k) }`；由 `cmd/rsi-web/main.go:403 runner.SetKnowledgeService(knowledgeSvc)` 在任务结束时自动触发
  - **Update ✗**：无 `PUT/PATCH /knowledge` 端点，无 update 方法（`grep -n "api\.\(PUT\|PATCH\)" cmd/rsi-web/main.go | grep -i knowledge` → 0）
  - **Deprecate ✗**：`UpdateKnowledgeStatus`（`repository.go:619`）存在但**无任何调用方**（`grep -rn "UpdateKnowledgeStatus" internal/ cmd/ | grep -v _test` → 只有定义），无端点、无服务方法调它
- **实际具备**：Query 端点（3 种视图）+ Create 自动化管道 + Validate 校验
- **实际缺失**：Create 端点、Update 端点/方法、Deprecate 端点/接线 —— 5 个操作里只有 Query 有对外 HTTP 入口，用户无法通过 API 增/改/废知识
- **说明**：任务列的是 5 个 API 操作，实现的是「读能用、写只能靠系统自动」。

#### P5-04 知识抽取（从实验结果提取有效/失败参数组合、瓶颈、假设、模式）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/knowledge/extractor.go:22 func ExtractKnowledge(out ExperimentOutcome) []*Knowledge`，全文 60 行
  - 有效组合 ✅：`:29-42` `case "PARETO_OPTIMAL", "VALID":` → `Type: TypeValidatedPattern`、`Confidence: {Level: K4Validated, Score: 0.8}`
  - 失败组合 ✅：`:43-53` `case "INVALID", "INFEASIBLE", "REGRESSION":` → `Type: TypeStructuredFact`、`Confidence: {Level: K1Observed, Score: 1.0}`（注释 `:21`「正确性失败/约束违反/退化 → 结构化事实（K1 负向知识）」）
  - **瓶颈 ✗**：全函数无 bottleneck 相关分支；`ExperimentOutcome`（`:9-16`）字段只有 `ExperimentID/CandidateID/Classification/Config/Metrics/Language`，**没有瓶颈字段可抽取**
  - **假设 ✗**：无 `TypeHypothesis` 分支（`grep -n "TypeHypothesis" internal/knowledge/extractor.go` → 0）
  - **模式 ✗**：无跨实验聚合/模式归纳（每次只处理单个 `ExperimentOutcome`，无多实验结果合并）
  - 接入生产 ✅：`internal/optimizer/engine.go:471 for _, k := range knowledge.ExtractKnowledge(`；`internal/controlplane/knowledge_service.go:43`
- **实际具备**：有效参数组合（→VALIDATED_PATTERN/K4）、失败参数组合（→STRUCTURED_FACT/K1），两条真实接入生产（engine 与 knowledge_service 双入口）
- **实际缺失**：瓶颈、假设、模式 3 项零实现
- **说明**：4 类知识里 2 类实现。`TypeHypothesis` 枚举定义了但抽取器从不产出它——意味着知识库里永远不会有假设层知识，五层模型实际只用两层。

#### P5-05 知识检索（按程序/语言/版本/参数/瓶颈/目标检索）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/knowledge/store.go:19-26 type Filter` —— 全部字段只有 5 个：
    ```go
    type Filter struct {
        Type     KnowledgeType   // 按知识类型
        Status   KnowledgeStatus // 按状态
        Level    ConfidenceLevel // 按可信度
        Language string          // 按语言
        Domain   string          // 按领域
    }
    ```
  - `store.go:92 func (s *Store) Query(f Filter) []*Knowledge` —— 逐字段等值过滤
  - 任务要求的 6 个维度逐个对照：**程序 ✗**（无 ProgramID 字段，`Knowledge.Scope`(`knowledge.go:47-51`) 只有 Language/Domain/Runtime）、**语言 ✅**、**版本 ✗**（无版本维度）、**参数 ✗**（参数只存在 Title 字符串里：`extractor.go:35 "有效参数组合: " + configStr(out.Config)`，无法结构化检索）、**瓶颈 ✗**（无瓶颈字段）、**目标 ✗**（无 Goal/Objective 维度）
- **实际具备**：按 类型 / 状态 / 可信度 / 语言 / 领域 五个维度过滤
- **实际缺失**：程序、版本、参数、瓶颈、目标 5 个维度全部缺失；参数信息退化为 Title 里的人可读字符串，不可检索
- **说明**：任务要求的 6 个领域维度只有「语言」1 个实现。当前「检索」实际是标签等值过滤，与「按瓶颈/目标检索」的设计意图差距很大。

---

### P6 Pulsar 和 StarRocks Domain Adapter

#### P6-01 Pulsar Domain Adapter（组件发现/版本/参数/指标/Workload/Benchmark/正确性/配置）
- **判定**：保持 ACCEPTED
- **证据**：
  - 规模：`internal/adapter/pulsar/` 3 个源文件 715 行（`pulsar.go` 327 + `component.go` 349 + `tool.go` 39）
  - 12 个 SDK 方法全实现：`pulsar.go:37 Describe`、`:54 Discover`、`:73 ValidateEnvironment`、`:81 Inspect`、`:90 DiscoverParameters`、`:113 ApplyConfiguration`、`:118 Start`、`:122 Stop`、`:127 HealthCheck`、`:135 CollectMetrics`、`:156 Benchmark`、`:180 ValidateCorrectness`
  - 真实协议而非 mock：`pulsar.go:40 connect()`、`:207 getJSON(path)`（Admin REST API）、`:220 post(path)`、`:234 runPulsarClient(args...)`（pulsar-client CLI）
  - 领域组件能力（Component Adapter，`component.go`）：`:20 GetBrokerConfig`、`:33 CollectPublishMetrics`、`:49 CollectConsumeMetrics`、`:65 CollectBacklogMetrics`、`:83 ValidateMessageIntegrity`、`:120 ValidateRecovery`、`:173 collectTopicStats`、`:250 restartBroker`、`:260 waitBrokerReady`、`:275 mergeBrokerMetrics`、`:286 ApplyBrokerConfig`、`:325 RollbackConfig`
  - 覆盖任务 8 项：组件发现 ✅(`:54`)、版本 ✅(Discover 内)、参数 ✅(`:90`)、指标 ✅(`:135` + 3 个 Collect*Metrics)、Workload ✅(`:156 Benchmark`)、Benchmark ✅、正确性 ✅(`:180` + `:83`+`:120`)、配置 ✅(`:113` + `:286`+`:325`)
  - 接入生产：`internal/adapter/bootstrap/bootstrap.go:34 pulsar.New("http://127.0.0.1:8080", "pulsar://127.0.0.1:6650")` → `cmd/rsi-web/main.go:316 areg := bootstrap.Builtins()`；程序注册 `internal/controlplane/programs.go:263 {ID: "pulsar", …, AdapterID: "pulsar-adapter", DomainAdapter: "pulsar-adapter"}`
- **说明**：实现实在（Admin API + CLI 真实调用），8 项能力齐全，且在 bootstrap → registry → 程序表三层接线完整。

#### P6-02 StarRocks Domain Adapter（FE/BE/Query Profile/Compaction/Benchmark/正确性/配置）
- **判定**：保持 ACCEPTED
- **证据**：
  - 规模：`internal/adapter/starrocks/` 3 个源文件 1597 行（`starrocks.go` 582 + `compaction_bench.go` 653 + `component.go` 362）
  - 12 个 SDK 方法全实现：`starrocks.go:40 Describe`、`:66 Discover`、`:89 ValidateEnvironment`、`:101 Inspect`、`:109 DiscoverParameters`、`:173 ApplyConfiguration`、`:227 Start`、`:231 Stop`、`:236 HealthCheck`、`:249 CollectMetrics`、`:272 Benchmark`、`:314 ValidateCorrectness`
  - 真实协议：`starrocks.go:43 connect() (*sql.DB, error)`（MySQL 协议，依赖 `github.com/go-sql-driver/mysql`）
  - 领域组件能力（`component.go`）：`:32 GetBEConfigs`、`:48 CollectCompactionMetrics`、`:67 CollectQueryProfile`、`:99 ApplyBEConfig`、`:139 RollbackConfig`、`:193 ValidateData`、`:200 setBEConfig`、`:218 fetchBEConfigs`；`:509 queryBackendConfig`（`[]byte` 转 string 的 `stringVal` helper，是验收报告 QA P0 修复项的落地点）
  - Compaction 专项：`compaction_bench.go` 653 行（独立 Compaction Benchmark）
  - 覆盖任务 7 项：FE/BE ✅(`:66 Discover` + `:32 GetBEConfigs`)、Query Profile ✅(`:67`)、Compaction ✅(`:48` + 653 行专项)、Benchmark ✅(`:272` + `compaction_bench.go`)、正确性 ✅(`:314` + `:193 ValidateData`)、配置 ✅(`:173` + `:99`+`:139`)
  - 接入生产：`bootstrap.go:33 starrocks.New("root@tcp(127.0.0.1:9030)/")`；`programs.go:262 {ID: "starrocks", …, DomainAdapter: "starrocks-adapter"}`
- **说明**：1597 行，FE/BE 双维度 + Compaction 专项 + Query Profile，能力项全齐且真实连库。

#### P6-03 领域知识（参数约束/瓶颈/Compaction 知识/Benchmark/正确性检查）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - 内容真实存在且质量不错：`internal/knowledge/domain/domain.go` 99 行
    - `:16 func StarRocksKnowledge() []*knowledge.Knowledge` —— 4 条：`:17-26` Compaction CPU 瓶颈（K1）、`:28-36` Backlog 约束（K1）、`:38-49` 降并发假设（K2）、`:51-60` 数据一致性正确性检查（K1）
    - `:65 func PulsarKnowledge() []*knowledge.Knowledge` —— 3 条：`:66-75` Broker CPU 瓶颈（K1）、`:77-87` 批处理假设（K2）、`:89-98` 投递语义约束（K1）
  - **但整个包在非测试代码里零引用**：
    ```
    $ grep -rn "StarRocksKnowledge\|PulsarKnowledge\|knowledge/domain" --include="*.go" internal/ cmd/ | grep -v _test
    internal/knowledge/domain/domain.go:13:// StarRocksKnowledge 返回 …
    internal/knowledge/domain/domain.go:16:func StarRocksKnowledge() …
    internal/knowledge/domain/domain.go:62:// PulsarKnowledge 返回 …
    internal/knowledge/domain/domain.go:65:func PulsarKnowledge() …
    ```
    仅 4 处命中，全部在定义文件自身。**没有任何调用方**：没有灌进 `knowledge.Store`、没有通过 `GET /knowledge` 透出、没有被注入到任何 prompt
- **实际具备**：7 条结构化领域知识（瓶颈 2 / 假设 2 / 约束 3），内容与 D07 §11/§12 一致，可信度分级诚实（K1 观察 vs K2 假设区分清楚）
- **实际缺失**：**从未被加载**。知识库在运行时永远只有「实验抽取出来的」知识（P5-04 那 2 类），这 7 条精心写的领域知识对系统行为零影响
- **补充**：「参数约束」这一子项实际由 Adapter 的 `DiscoverParameters` 提供（`starrocks.go:109` 发现 1504 个参数带 Min/Max/Enum），不在 domain knowledge 包里
- **说明**：A 类问题。内容是真的，接线是零。`docs/archive/acceptance/phase-P6-acceptance-report.md:22` 把 `internal/knowledge/domain/` 记为 P6-03 交付物「✅」，交付物确实存在，但从未生效。

#### P6-04 端到端自动优化（两个程序接入 RSI Core 完整优化任务）
- **判定**：改判 → `TESTING`（原判「保持 ACCEPTED」，复核推翻）
- **证据（结构接入，成立）**：
  - 两个程序注册进 RSI Core 的程序表，带 DomainAdapter 绑定：`internal/controlplane/programs.go:262-263`
    ```go
    {ID: "starrocks", …, AdapterID: "starrocks-adapter", Minimize: ["query_latency_ms","base_compaction_cost_time_ms"], ProgramType: "distributed", SourceType: "docker", DomainAdapter: "starrocks-adapter"},
    {ID: "pulsar",    …, AdapterID: "pulsar-adapter",    Minimize: ["latency_ms","msg_backlog"],                    ProgramType: "distributed", SourceType: "docker", DomainAdapter: "pulsar-adapter"},
    ```
  - 编译期接口断言（证明不改 Core 即可接入）：`tests/p6_e2e_test.go:15 var _ adapter.Adapter = (*starrocks.Adapter)(nil)`
  - 真实集群 e2e 测试存在：`tests/p6_e2e_test.go`（112 行）、`tests/p6_pulsar_e2e_test.go`（89 行）
  - 验收报告有 QA 独立验证 + P0/P1 缺陷修复记录：`docs/archive/acceptance/phase-P6-acceptance-report.md:1-80`，`:10` 「Pulsar 4.0.2 与 StarRocks 4.0.11 两个 Domain Adapter 真实接入（Docker 部署，非 mock）」；`:56-72` QA 首轮不通过 → P0/P1a/P1b 修复 → 复审 ACCEPTED
- **⚠️ 降级理由 1（e2e 从未经过 Core 编排 →「完整优化任务」无证据）**：两个 e2e 测试是**手工拼装底层原语**，既不经过 `optimizer.Engine.Run`，也不经过 `controlplane.Runner`：
  - `tests/p6_e2e_test.go:57 optimizer.BuildSpace` → `:63 s := optimizer.NewRandomSearch(42)` → `:69 be.RunBenchmark` → `:84-95` 手写 `for` 循环 `a.ApplyConfiguration` → `be.RunBenchmark` → `optimizer.Evaluate`；`tests/p6_pulsar_e2e_test.go:51-` 同构
  - 反向校验：`grep -rn "optimizer.Engine\|Engine.Run\|controlplane.NewRunner\|controlplane.Runner" tests/*.go` → **0 命中**。e2e 测试自身从不实例化 Core、也不驱动 Core 的编排循环
  - 任务原文是「两个程序接入 RSI Core **完整优化任务**」。手工拼原语只证明「Adapter 与原语能配合跑通」，不能证明「Core 的 Engine/Agent 会为 Pulsar/StarRocks 正确编排一条完整优化任务」——候选生成 → 配置下发 → benchmark → 评估 → 失败回滚 → 知识沉淀这整条链路没有任何一段被端到端覆盖
- **⚠️ 局限 2（测试 skip-gated，不可在 CI 复现）**：`tests/p6_e2e_test.go:30-31` `if err != nil || dr.Status != adapter.StatusSuccess { t.Skipf("StarRocks 不可用: %v %s", err, dr.Error) }`、`p6_pulsar_e2e_test.go:30-31` 同构 —— 容器不在时整条测试被跳过（Skip 而非 Fail，不产生任何回归信号）。当前环境跑全量测试时这两个文件必然 skip，且仓库**零 CI**（P0-03 已确认无 `.github`），因此「端到端跑通」的证据仅来自验收报告的一次性人工验证，没有任何自动化回归保护
- **说明**：按 `TESTING`（结构接入但端到端验证未完成）记录。之所以不是 `IMPLEMENTED`：结构接入确实做了——注册表绑定 + 程序表 `DomainAdapter` 绑定（`programs.go:262-263`）+ 编译期接口断言（`p6_e2e_test.go:15`）三层都在生产路径上，Adapter 自身能力真实（见 P6-01/P6-02）；之所以不到 `ACCEPTED`：欠的正是「经 Core 编排的完整优化任务」这一条，而这是任务的**核心语义**，且现有 e2e 因为绕过 Core + skip-gated 双重原因，无法作为该语义的证据。

---

### P7 Production Optimization Plane

> **整个包的统一证据（适用于 P7-01 ~ P7-08）**：
> ```
> $ grep -rn "rsi-platform/internal/production" --include="*.go" internal/ cmd/ | grep -v "^internal/production/" | grep -v "_test.go"
> （空）
> ```
> `cmd/rsi-web/main.go` 的 import 块里**没有** `internal/production`；无任何 HTTP 端点路由到该包；无 controlplane 调用；无 main.go 装配。
> 包内 3 个源文件 409 行（`promotion.go` 167 + `deployment.go` 115 + `rollback.go` 127）+ 5 个测试文件 387 行，**只有自己的测试在用**。

#### P7-01 Candidate Promotion（晋级状态机 + 晋级检查）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/production/promotion.go:14-42` 24 个晋级状态（`PROMOTION_EXPERIMENTED` … `PRODUCTION_ACTIVE` + 10 个异常态）
  - `:73 type PromotionRequest`、`:115`（状态机转换函数）、`:157 func canTransition[T comparable]`
  - 晋级检查：`:126 AssessRisk`、`:143 EvaluatePolicy`
- **实际具备**：完整晋级状态机 + 风险评级 + 策略决策（库代码质量不差，`promotion_test.go` 覆盖）
- **实际缺失**：从未接入生产路径。生产里候选的「晋级」只有 `model.Candidate` 的 `ACCEPTED/REJECTED` 二态（`internal/statemachine/statemachine.go:66-67` 且该状态机也没接线），没有 24 态晋级流
- **说明**：A 类。

#### P7-02 Production Policy Engine（风险 R0-R3 + 策略决策）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/production/promotion.go:44-52` `RiskLevel`（R0~R3）、`:54-64` `PolicyDecision`
  - `:126 AssessRisk`、`:143 EvaluatePolicy`
- **实际缺失**：零生产调用方（同 P7 统一证据）。生产环境的「策略」只有 `internal/meta` 的搜索策略，与此处生产变更策略无关
- **说明**：A 类。

#### P7-03 Deployment Planner（部署计划 + 灰度状态机）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/production/deployment.go:9-25` `DeploymentStatus`、`:27-31 type Stage`、`:33-56 type Deployment`、`:58/:69/:78`（计划与灰度推进函数）
- **实际缺失**：零生产调用方，无任何真实部署执行
- **说明**：A 类。

#### P7-04 Change Approval（审批门禁，Agent 无权自批）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/production/rollback.go:9-21` `ApprovalDecision`、`:23-29 type ApprovalRecord`、`:31-35 type ApprovalGate`、`:37 NewApprovalGate`、`:49/:61/:73/:79`（Approve/Reject/IsApproved 等）
  - 测试证明「Agent 不能自批」：`internal/production/audit_test.go:8-24` —— `:10 TestAgentCannotSelfApprove`；`:12 if err := g.Approve("d-1", "agent-bob"); !errors.Is(err, ErrNotApprover)`；`:17` 合法审批者 `approver-human` 通过
- **实际具备**：审批门禁逻辑正确且有测试守护（Agent 自批被拒绝）
- **实际缺失**：零生产调用方。生产的审批体现在 `rbac.ActionApprove`（`internal/rbac/rbac.go:21`）的权限点，但**没有任何地方执行这个权限点**：`grep -rn "ActionApprove" internal/ cmd/ | grep -v _test` → 只有 `rbac.go:21` 定义与 `admin.go:102` 的描述表，**无 `RequirePermission(rbac.ActionApprove)` 的路由**
- **说明**：A 类。而且「审批」整条链在生产里是断的——权限点定义了、中间件支持了，但没有一条路由要求它。

#### P7-05 Rollout Controller（灰度控制 + 异常停止）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/production/deployment.go:58/:69/:78` 灰度推进 + 异常停止逻辑
- **实际缺失**：零生产调用方
- **说明**：A 类。

#### P7-06 Rollout Monitor + SLO Evaluator
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/production/deployment.go:83-92 type SLO`、`:94 func EvaluateSLO`
- **实际缺失**：零生产调用方。另注意 `internal/global/sloguard.go:18 NewSLOGuard` 是**另一套** SLO 实现，同样零调用方（见 P8-05）——两套 SLO 代码都写了，两套都没接线
- **说明**：A 类，且存在重复实现。

#### P7-07 Rollback Controller（回滚 + 状态核对）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/production/rollback.go:85-94 RollbackStatus`、`:96-100 type RollbackController`、`:102 NewRollbackController`、`:109`（回滚执行）
- **实际缺失**：零生产调用方。注意与 `internal/adapter/rollback.go`（`RollbackTracker`，被 `engine.go:342/400/420/443`、`agent.go:241/375/397/417` 真实调用）是两件事——**真实的配置回滚有，生产部署回滚没有**
- **说明**：A 类。

#### P7-08 审计（状态转换事件 + 审批留痕）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/production/promotion.go:66-71 type AuditEvent`
  - **通用审计真实存在**：`internal/controlplane/middleware.go:70-82 Audit` 中间件，`router.go:16` 全局挂载，落 `model.AuditLog`，12 处显式业务审计（`cmd/rsi-web/main.go:246…1231`）
  - **但生产平面的状态转换/审批留痕不存在**：因为 P7-01~P7-07 全部没接线，生产平面不产生任何状态转换事件；`production.AuditEvent` 结构体从未被实例化（`grep -rn "AuditEvent{" --include="*.go" internal/production/ | grep -v _test` → 0）
- **实际具备**：通用 HTTP 操作审计（谁在什么时候调了哪个接口）
- **实际缺失**：生产变更平面特有的「状态转换事件 + 审批留痕」——晋级状态变化、审批人、审批理由、灰度阶段推进这些事件一条都不会产生
- **说明**：把「有审计系统」当成「P7 审计达标」是误判。这里降级是因为**被审计的对象不存在**。

---

### P8 Multi-Program Global Optimizer

#### P8-01 Resource Topology Manager（多节点资源拓扑）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/global/topology.go:10-18 ResourceDim`、`:20-28 Priority`、`:30-37 type Node`、`:39-44 type Program`、`:46-50 type Topology`
  - `:52 NewTopology`、`:57 AddNode`、`:62 AddProgram`、`:67 ColocatedPrograms`、`:88 InterferencePairs`
  - **接入生产**：`cmd/rsi-web/main.go:469-481`
    ```go
    topo := global.NewTopology()
    topo.AddNode(&global.Node{ID: "local-node", CPUCores: 16, MemoryGB: 32, CPUAllocatable: 12, MemoryAllocatable: 24})
    for _, p := range reg.Programs() {
        topo.AddProgram(&global.Program{ID: p.ID, NodeID: "local-node", Priority: global.P2})
        …
    }
    quotaAllocations := []global.Allocation{}
    if allocs, err := global.Allocate(topo, quotaBudgets); err == nil { quotaAllocations = allocs }
    ```
  - 唯一消费点：`main.go:1198-1200 api.GET("/quotas", … {"allocations": quotaAllocations})` —— 只是启动时算一次，给前端展示用
- **实际具备**：拓扑数据结构 + 同节点共置判定 + 干扰候选对生成 + 一次性配额计算（在启动时执行，非 mock）
- **实际缺失**：**「多节点」不存在** —— 硬编码单个 `local-node`（16 核 / 32GB），不读真实主机信息、不持久化、运行期不更新；拓扑不参与任何优化决策（优化引擎完全不知道配额）
- **说明**：数据结构完整、代码被执行了，但运行形态是「单节点硬编码 + 启动时算一次给页面看」。`ROADMAP.md` 把它列为已 ACCEPTED，实际是 MVP 骨架。

#### P8-02 Workload Modeler（多程序负载建模）
- **判定**：降级 → `TODO`
- **证据**：
  ```
  $ grep -rniE "workload ?model|负载建模|loadmodel|Placement|放置" --include="*.go" internal/ cmd/
  （空）
  ```
  - `internal/global/` 5 个源文件逐个看：`topology.go`（节点/程序/拓扑）、`budget.go`（配额分配）、`controller.go`（资源申请决策）、`interference.go`（干扰识别）、`sloguard.go`（SLO 校验）—— **没有任何一个文件涉及「负载建模」**（吞吐/延迟/资源占用随负载变化的模型、程序间负载相关性、峰值特性）
  - 最接近的是 `benchmark.Workload`（`internal/benchmark/benchmark.go:24-31`），但那是**单次基准测试的负载参数**（Duration/Concurrency/RequestRate），不是「多程序负载建模」
- **实际具备**：无
- **实际缺失**：全部。无负载模型结构体、无建模算法、无负载预测、无程序间负载关联分析
- **说明**：这是本轮核实里**唯一一项代码零存在的**。P8-02 与 P8-03/P8-04/P8-05 不同：后三者至少有可读的函数与结构体，P8-02 连字段都没有。所以只能用 `TODO`，不能用 `IMPLEMENTED`（`IMPLEMENTED` 的语义是「代码存在且能编译，但能力不完整」）。

#### P8-03 Interference Detector（资源干扰识别）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - `internal/global/interference.go:6-11 InterferenceKey`（Source/Target/Dim）、`:13 InterferenceMatrix map[InterferenceKey]float64`、`:16-22 type Interference`、`:24 func DetectInterference(matrix InterferenceMatrix, threshold float64) []Interference`
  - **全仓无生产调用方**：`grep -rn "DetectInterference" --include="*.go" internal/ cmd/ | grep -v _test` → 只有 `interference.go:24` 定义本身
  - **核心输入无任何生产填充**：`InterferenceMatrix` 是 `map[InterferenceKey]float64`，`grep -rn "InterferenceMatrix{" --include="*.go" internal/ cmd/ | grep -v _test` → 0 命中。即矩阵在生产中永远是空的，`DetectInterference` 即使被调用也只会返回空切片
  - 唯一相关的生产代码是 `topology.go:88 InterferencePairs()`（返回同节点程序**对**，只是候选集），但它也没被 `DetectInterference` 消费
- **实际具备**：阈值筛选 + 确定性排序的纯函数（逻辑正确，有测试）
- **实际缺失**：调用方、矩阵数据来源、干扰度量方法（注释 `:23` 自认「MVP 规则/实验模拟」）
- **说明**：A 类 + B 类叠加。函数是纯函数（吃一个矩阵出结果），但矩阵从来没人生成。这是最容易被误读的一项：`DetectInterference` 名字很实、逻辑很干净，但它等于一个永不执行的筛子。

#### P8-04 Global Optimization Controller + Resource Allocator
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - **Resource Allocator ✅ 已接入**：`internal/global/budget.go:31 func Allocate(t *Topology, budgets map[string]ResourceBudget) ([]Allocation, error)` —— `cmd/rsi-web/main.go:480 if allocs, err := global.Allocate(topo, quotaBudgets); err == nil { quotaAllocations = allocs }`（启动时执行一次，结果给 `GET /quotas`）
  - **Global Optimization Controller ✗ 无生产调用方**：`internal/global/controller.go:40 func NewController(t *Topology, alloc []Allocation) *Controller`
    - `grep -rn "NewController\|ProcessRequest\|ApplyAllocation\|\.Snapshot()\|\.Restore(" --include="*.go" internal/global/budget.go internal/global/topology.go internal/global/sloguard.go internal/global/interference.go cmd/ internal/controlplane/ | grep -v _test` → 0
    - `Controller.ProcessRequest`(`controller.go:49`)、`ApplyAllocation`(sloguard.go 段内 `:65`)、`Snapshot`/`Restore` 全部零调用
- **实际具备**：Greedy 配额分配（`budget.go:31-71`，按 Priority 排序、超容量缩减到 Min、不足报错）真实执行；`Controller` 的超分配检测 / 版本号 / 快照回滚逻辑完整
- **实际缺失**：`Controller` 完全没接线 —— 运行时没有任何「Local Optimizer 申请资源 → Global Controller 裁决」的路径；配额只是启动时算一次，任务运行期间不参与调度
- **说明**：2 个交付物里 1 个接入、1 个没接入。任务写「+」连接，不能整体算达标。

#### P8-05 Placement Optimizer + SLO Guard
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - **Placement Optimizer ✗ 零实现**：无任何 placement 相关代码（`grep -rni "placement\|放置" --include="*.go" internal/ cmd/` → 0 命中）。最接近的是 `topology.go:67 ColocatedPrograms`（返回同节点其他程序）与 `:88 InterferencePairs`（返回同节点程序对），但两者都只是**查询**，没有任何「重新放置以优化」的算法
  - **SLO Guard △ 库存在但零调用**：`internal/global/sloguard.go:6-11 ProgramSLO`、`:13-15 type SLOGuard`、`:18 func NewSLOGuard(slos map[string]ProgramSLO) *SLOGuard`、`:23 func (g *SLOGuard) Check(programID string, metrics map[string]float64) (bool, []string)`
    - `grep -rn "NewSLOGuard" --include="*.go" internal/ cmd/ | grep -v _test` → 只有 `sloguard.go:18` 定义
    - 调用方为零，`Check` 从未执行
- **实际具备**：SLO 校验逻辑（p99_latency_ms / throughput / error_rate 三指标 + 未定义 SLO 时放行，`sloguard.go:23-40`）
- **实际缺失**：Placement Optimizer 完全不存在；SLO Guard 无调用方
- **说明**：Placement 部分零代码（严格说该子项是 `TODO`），但 SLO Guard 有实体代码，整体按 `IMPLEMENTED` 记（按能力单元判定，主要能力缺失）。

---

### P9 Meta-Optimizer 与 RSI 自我进化

#### P9-01 Strategy Registry（策略注册 + 版本管理）
- **判定**：保持 ACCEPTED
- **证据**：
  - `internal/meta/strategy.go:11-19` 5 种 StrategyType；`:22-27` 4 种 StrategyStatus（CANDIDATE/APPROVED/ACTIVE/RETIRED）
  - `:36-43 type Strategy{ID, Version, Type, Config, Status}`
  - **注册 + 自动版本递增**：`:55 NewRegistry`、`:60 func (r *Registry) Register(s *Strategy) error` —— `:62 s.Version = len(list) + 1`（同 ID 版本自增）
  - 版本查询：`:68 GetActive`、`:78 List`（按 Version 升序，`:80 sort.Slice`）
  - 晋级：`:85 Promote` —— `:92 if target.Status != StrategyCandidate && target.Status != StrategyApproved` 拒绝非法晋级，`:99-101` 旧 ACTIVE 转 RETIRED
  - 隔离快照：`:112 Clone`（深拷贝 Config，注释 `:104-111`「候选只在 Clone 出的快照上 Promote，绝不污染共享注册表」）
  - 接入生产：`cmd/rsi-web/main.go:375 strategies := meta.NewRegistry()` → `:488 controlplane.NewMetaService(persister, gw, strategies, …)`；`:708 api.GET("/meta/strategies", … metaSvc.ListStrategies())`
- **说明**：注册 / 版本自增 / 状态流转 / 隔离克隆四项齐全且全部有生产调用方。
- **遗留局限**：纯内存（`strategy.go:49-51 strategies map[string][]*Strategy`），进程重启策略版本历史全丢——任务未要求持久化，不扣分但要记录。

#### P9-02 Meta-Optimizer（策略生成/评价）
- **判定**：保持 ACCEPTED
- **证据**：
  - **策略生成 ✅（LLM 驱动，接入生产）**：`internal/meta/llm_optimizer.go:37 NewLLMStrategyOptimizer`、`:42`（`ProposeImprovement`）；`internal/controlplane/meta.go:77 imp, err := s.llmMeta.ProposeImprovement(ctx, history)` → `:78-79 id := string(imp.Type); candidate := s.optimizer.ProposeStrategy(id, imp.Type, imp.Config)`；`:75 history, err := s.collectHistory()`
  - `internal/meta/meta.go:75 NewMetaOptimizer`、`:80 ProposeStrategy`（`// Meta-Optimizer 产出 Strategy Candidate`）、`:87 Promote`、`:92 Rollback`
  - **策略评价 ✅（由 replay.ShadowEvaluator 真实承担，接入生产）**：`meta.go:103 comparison, replayCount, err := s.runShadowReplay(candidate)` → `:110 result.ShadowPassed = comparison.Passed`；`internal/replay/evaluator.go:37 NewShadowEvaluator`、`:44-52 Metrics`（SuccessRate/AvgImprovement/RegressionRate 统计）、`:65 EvaluateWithoutBaseline`、`:115 Compare`
  - 端点：`cmd/rsi-web/main.go:638 api.POST("/meta/optimize", …)` → `:642 res, err := metaSvc.RunIteration(c.Request.Context())`
- **⚠️ 备注（`meta.EvaluateStrategy` 是死代码）**：`internal/meta/meta.go:28 func EvaluateStrategy(outcomes []TaskOutcome) StrategyMetrics` —— `grep -rn "EvaluateStrategy" --include="*.go" internal/ cmd/ | grep -v _test` → 只有定义本身。评价实际走 `replay.ShadowEvaluator`（`meta.go:66` 注释已解释：「影子评估…已下沉到 controlplane.MetaService 编排，由 internal/replay.ShadowEvaluator 承担，避免 meta ↔ replay 依赖环。本门面仅保留策略候选的生成与晋级/回滚的注册表操作」）
- **说明**：生成与评价两条路都真实接入生产（LLM 生成 + 真实离线回放评价），一次「生成→回放→评价→晋级」迭代是完整闭环。`EvaluateStrategy` 的死亡不构成能力缺失，但代码里有误导性死函数。

#### P9-03 Historical Task Replay（历史任务回放）
- **判定**：保持 ACCEPTED
- **证据**：
  - **采集侧（每个任务完成都采，真实执行）**：`internal/replay/recorder.go:28 Capture(spec CaptureSpec)`、`:80 List`、`:99 ListBySourceType`、`:111 Get`
    - 注入：`cmd/rsi-web/main.go:409-410 replayRecorder := replay.NewRecorder(artifactManager); runner.SetRecorder(replayRecorder)`
    - 触发：`internal/controlplane/runner.go:618 r.captureReplayArtifact(task, req, a, goal, wl, rounds, report, initSnapshot)`；`:791 func (r *Runner) captureReplayArtifact`；`:835 if _, err := r.recorder.Capture(spec); err != nil`
    - 工件七要素：`internal/replay/artifact.go:14-20 SourceSnapshot`(File/Content/SHA256)、`:22-27 ConfigSnapshot`(ProgramVersion/WorkDir/Environment/Configuration)、`:30-35 StrategyContext`(ReplaySeed/ActiveStrategies)、`:38+ ReplayArtifact`
  - **源码快照**：`internal/replay/source_snapshot.go:13 CaptureSourceSnapshot`
  - **回放执行侧**：`internal/replay/executor.go:28 NewReplayExecutor`、`:31`（Execute）、`:177 restoreComponentConfig`、`internal/replay/context.go:21 RebuildContext`
  - **确定性种子**：`artifact.go:201 DeriveReplaySeed`（注释 `:31`「由 TaskID 确定性派生」）
  - **接入生产**：`cmd/rsi-web/main.go:455-465` 独立 `replayWorkerManager` + `:463 replayExecutor := replay.NewReplayExecutor(...)` → `:489` 注入 `NewMetaService`
  - **跨包依赖防环**：`artifact.go:7-9` 注释「依赖方向（防环铁律）：replay → {meta, optimizer, benchmark, adapter, artifact, worker}；不依赖 controlplane 与任何领域包」
- **说明**：采集（任务结束时真实落工件）+ 回放（隔离作用域真实重跑）双端都在生产路径上，工件七要素齐全，种子由 TaskID 确定性派生保证可复现。`ROADMAP.md` 里「Shadow Evaluation 离线重放 P9-04 仅占位接口」这条待办已被 `feature/shadow-replay` 补齐。

#### P9-04 Shadow Evaluation（影子评估）
- **判定**：保持 ACCEPTED
- **证据**：
  - `internal/controlplane/meta.go:182 func (s *MetaService) runShadowReplay(candidate *meta.Strategy) (replay.ComparisonResult, int, error)` —— 全文 `:182-227`，真实执行：
    - `:185-187` 组件缺失时明确报错：`if s.recorder == nil || s.executor == nil || s.evaluator == nil { return …, fmt.Errorf("回放组件未装配（recorder/executor/evaluator）") }`
    - `:190 artifacts := s.recorder.ListBySourceType("binary")`（`// P0 只回放 SourceType==binary 的工件：docker 型 domain 不纳入，避免对真实集群产生外部状态副作用`）
    - `:204-212` 无 ACTIVE 基线时：`candidateScope := s.registry.Clone()` → `Promote` → 逐工件 `executeReplay` → `s.evaluator.EvaluateWithoutBaseline(candResults)`
    - `:214-226` 有基线时：`currentScope` 与 `candidateScope` 双跑 → `s.evaluator.Compare(curResults, candResults)`（**同一批工件上对比候选 vs 当前**）
  - `internal/replay/evaluator.go:13-21 ComparisonResult{Current, Candidate, RegressionRate, SkippedTasks, Passed, Reason}`；`:28-30` 门禁语义注释；`:44 Metrics` 真实统计；`:186 selfRegressionRate`；`:115 Compare`、`:65 EvaluateWithoutBaseline`
  - **触发路径（有端点）**：
    - 手动：`cmd/rsi-web/main.go:638 api.POST("/meta/optimize", …)` → `metaSvc.RunIteration` → `internal/controlplane/meta.go:86 RunIteration` → `:103 comparison, replayCount, err := s.runShadowReplay(candidate)` → `:118-120 if comparison.Passed { s.optimizer.Promote(id, candidate.Version); result.Promoted = true }`
    - 自动：`main.go:492-503` `metaCfg := controlplane.MetaSchedulerConfigFromEnv()` → `if metaCfg.Enabled { metaScheduler.Start(context.Background()) }`（`RSI_META_ENABLED` 默认 false，见下条）
  - 落库可观测：`internal/controlplane/meta.go:135-160 recordIteration` → `:154 row.ShadowPassed = result.ShadowPassed`、`:155 row.ShadowReason`；`internal/model/meta_iteration.go:13 MetaIteration`
- **说明**：这是本轮核实里**最出乎意料的正向发现**——不是占位接口，是「Clone 隔离 → 双跑回放 → 真实统计对比 → 门禁判定 → 通过才 Promote」的完整闭环，且有两个触发入口（手动端点 + 定时调度器）和落库记录。
- **已知局限（不改变判定）**：`meta.go:95-99` 只有 `imp.Type == meta.StrategySearchAlgorithm` 才走影子回放，其余 4 种策略类型明确给出降级理由「LLM 回放未启用，需人工审批」；且需已有 `SourceType=binary` 的工件，无工件时 `:191` 明确报错「无可回放工件」。这两条是**诚实降级**而非伪装成功。

#### P9-05 Strategy Promotion/Rollback（策略晋级/回滚）
- **判定**：降级 → `IMPLEMENTED`
- **证据**：
  - **晋级 ✅ 完整且有端点**：
    - `internal/meta/strategy.go:85 func (r *Registry) Promote(id string, version int) error`
    - `internal/meta/meta.go:87 func (m *MetaOptimizer) Promote(id string, version int) error`
    - `internal/controlplane/meta.go:119 if err := s.optimizer.Promote(id, candidate.Version)`（影子评估通过后自动晋级）
    - `internal/controlplane/meta.go:271 if err := s.optimizer.Promote(id, target.Version)`（手动晋级服务内）
    - 端点：`cmd/rsi-web/main.go:713 api.POST("/meta/strategies/:id/promote")` → `:717 version, err := metaSvc.Promote(c.Param("id"))` + `:723 adminSvc.Audit("system", "meta.strategy.promote", …)`
  - **回滚 ✗ 零调用方**：
    - `internal/meta/strategy.go:173-174` —— `// Rollback 回滚到上一个「曾经 ACTIVE」的版本（当前 ACTIVE 之前的最近 RETIRED 版本）` + `func (r *Registry) Rollback(id string) error`
    - `internal/meta/meta.go:92 func (m *MetaOptimizer) Rollback(id string) error { return m.registry.Rollback(id) }`
    - **两处都无调用方**：`grep -rn "\.Rollback(\|MetaOptimizer.Rollback" --include="*.go" internal/ cmd/ | grep -v _test` 的命中全部是 `internal/optimizer/engine.go:342/400/420/443` 与 `internal/agent/agent.go:241/375/397/417` 的 `e.rollback.Rollback(e.adapter, actx)`——那是**适配器配置回滚**（`internal/adapter/rollback.go`），与策略回滚完全无关
    - `internal/controlplane/meta.go:181` 仅在注释里出现「Rollback」二字（「绝不在共享注册表临时 Promote/Rollback」），无实际调用
    - **无回滚端点**：`cmd/rsi-web/main.go` 的 meta 路由只有 `POST /meta/optimize`、`GET /meta/scheduler`、`POST /meta/scheduler/run`、`GET /meta/iterations`、`GET /meta/strategies`、`POST /meta/strategies/:id/promote`、`POST /meta/strategies` —— **没有 rollback 路由**
- **实际具备**：策略晋级（状态前置校验 + 旧 ACTIVE 自动 RETIRED + 影子评估门禁 + 端点 + 审计）
- **实际缺失**：**策略回滚** —— `Registry.Rollback` 与 `MetaOptimizer.Rollback` 两个函数写好了、逻辑完整，但既无端点也无任何调用方。策略一旦晋级错，唯一补救手段是手工再 promote 一个旧版本（且旧版本必须仍是 ACTIVE/APPROVED 状态，Promote 的状态校验会挡住已 RETIRED 的版本 —— 也就是说回滚路径实际上被 `Promote` 的前置检查封死了）
- **说明**：任务写的是「晋级/回滚」两项能力，晋级满分、回滚零接线。这是本轮最值得注意的「半项达标」之一，因为回滚是安全兜底能力。

---

## 附录 A：按问题类型归类的降级项

### A 类：库代码存在，但从未接入生产路径（15 项）
| Task | 死代码位置 | 生产引用数 |
|---|---|---|
| P3-03 Experiment Manager | `internal/experiment/`（314 行） | **0** |
| P1-04 状态机 | `internal/statemachine/`（94 行） | **0**（仅 1 条注释引用） |
| P6-03 领域知识 | `internal/knowledge/domain/`（99 行） | **0** |
| P7-01 ~ P7-08（8 项） | `internal/production/`（409 行） | **0** |
| P8-03 干扰识别 | `global/interference.go:24 DetectInterference` | **0**（且输入矩阵无人填充） |
| P8-04 Global Controller | `global/controller.go:40 NewController` + ProcessRequest/ApplyAllocation/Snapshot/Restore | **0** |
| P8-05 SLO Guard | `global/sloguard.go:18 NewSLOGuard` + Check | **0** |
| P9-05 策略回滚 | `meta/strategy.go:174 Registry.Rollback` + `meta/meta.go:92` | **0** |

### B 类：字段/枚举有定义，但无实现语义（6 组 / 涉及 9 个 Task）
| Task | 具体缺失 |
|---|---|
| P2-01 | `CapabilityLevel` L0-L4 仅格式校验，无任何分级门禁 |
| P2-02 | `ValidateEnvironment` / `HealthCheck` / `CollectMetrics` 三个 SDK 方法平台侧零调用 |
| P3-02 | `CPUQuota` / `DiskLimitMB` / `PIDLimit` / `NetworkAllowed` / `ReadOnlyRootFS` 五个字段 `Run()` 里零读取 |
| P3-04 | `DatasetHash` 只是一个字符串列，无 Dataset 实体 |
| P4-06 | `Candidate.ParentID` 字段存在，3 个生产调用点全部传 `""` |
| P4-07 / P5-02 / P5-05 | `StatisticalResult` 字段（`model.go:317`）从未被赋值；`Filter` 无 vector/参数/瓶颈维度 |

### C 类：交付物数量显著少于任务描述（4 项）
| Task | 要求 | 实际 |
|---|---|---|
| P4-04 Search Space | 9 种参数类型 | 4 种（integer/float/boolean/enum） |
| P4-05 Search Engine | Grid/Random + TPE/LHS + Evolution/NSGA-II/LLM（7 个） | 2 个（Grid/Random） |
| P4-02 Program Analyzer | 6 个维度 | 1.5 个（参数空间 ✅ + 程序结构 半） |
| P5-04 知识抽取 | 4 类（有效/失败组合、瓶颈、假设、模式） | 2 类（有效/失败组合） |

### D 类：文档陈述与仓库现状不符（3 项）
| Task | 文档怎么说 | 实际 |
|---|---|---|
| P0-02 | 验收报告 `:19` 称已建 `sdk/api/schemas/migrations/deployments` | 5 个目录全不存在 |
| P0-03 | 任务含「CI」 | 无 `.github` 目录，CI 零配置 |
| P0-04 | 模块依赖图画了 `experiment` 包与 Python Agent Runtime | experiment 包零引用；Agent 是 Go 实现（**已按代码现状修正图**） |

---

## 附录 B：反向发现（比预期更实在的项）

以下 4 项经核实**比预想的扎实**，建议不要降级，并在文档里如实写明强度：

1. **P9-04 Shadow Evaluation**（原判断「摘要说占位，实际是真闭环」）—— `meta.go:182-227` 的 `runShadowReplay` 是「Clone 隔离影子注册表 → 同一批历史工件上候选/当前双跑 → `evaluator.Compare` 真实统计 → 只有 `Passed` 才 Promote」的真闭环，且有手动端点（`POST /meta/optimize`）+ 定时调度器两条触发路径 + `MetaIteration` 落库留痕。**不是占位接口**。
2. **P1-05 权限体系** —— bcrypt 真密码校验（`auth.go:71`）+ HMAC-SHA256 域分离签名 token（`auth/token.go:1-5`）+ 7 角色 × 8 权限点 RBAC 中间件（`middleware.go:53-66`）+ 全局挂载（`router.go:16`）+ 审计中间件落库 + 12 处显式业务审计。三件套全部在生产中间件链路上，无模拟部分。（`ROADMAP.md` 里「前端真实登录仅 header 模拟」是已完成旧待办。）
3. **P3-01 Worker Manager** —— 不只 6 项齐全，还有**独立 Worker 进程**（`cmd/rsi-worker/main.go` 通过 HTTP 注册/心跳/claim/执行/回传，`worker/agent.go:56 Run` 主循环）。故障检测与任务恢复是**真周期执行**：`main.go:417-424` 的 10s ticker 同时跑 `DetectFailures()` 与 `RequeueExpiredJobs()`。
4. **P2-05 Language Adapter** —— 任务只要求「Go + 预留扩展接口」，实际 8 种语言全实现（Go/C++/Java/Python/Rust/C#/JavaScript/PHP），共 26092 行，每语言均实现 12 SDK 方法 + 6 源码优化方法。验收口径应更新。

---

## 附录 C：当前仓库健康度（核实过程副产品）

| 项目 | 结果 |
|---|---|
| `CGO_ENABLED=0 go build ./...` | ✅ 通过 |
| `CGO_ENABLED=0 go vet ./...` | ✅ 0 告警 |
| `gofmt -l internal/` | ✅ 空输出 |
| 全量测试（排除 `/adapter/pulsar$`） | ⚠️ **1 项 flaky 失败**：`internal/agent TestSourceOptimizationMetricsIndependentOfCandidatePollution`（`config_isolation_test.go:167` —— 「源码候选指标被候选配置污染了：M1=82.2538 ms，M2=34.9473 ms，相对差 57.5%（阈值 30%）」）。单跑重试**通过**（3.149s ok），判定为性能隔离断言对机器负载敏感，非确定性失败。其余 26 包全绿（`benchmark` 44.4s、`controlplane` 28.9s、`store` 18.8s、`agent` 16.2s） |
| `.github/workflows` | ❌ 不存在 |
| 回归保护缺口 | P6 两个 e2e 测试容器不可用时 `t.Skipf` 跳过；无 CI ⇒ 这两个「端到端」验证在自动化环境里永不执行 |

---

## 附录 D：建议的 TASKS.md 改写（供审阅，未修改原文件）

仅列出需要变动的 33 行（保持 ACCEPTED 的 20 项不动）：

| Task | 现状态 | 建议状态 | 一句话理由 |
|---|---|---|---|
| P0-02 | ACCEPTED | IMPLEMENTED | `sdk/api/schemas/migrations/deployments` 5 目录缺失 |
| P0-03 | ACCEPTED | IMPLEMENTED | 无 CI、无错误码、无日志规范、无配置模块 |
| P1-03 | ACCEPTED | IMPLEMENTED | Candidate/Experiment 无独立端点 |
| P1-04 | ACCEPTED | IMPLEMENTED | statemachine 包零生产调用，状态变更无合法性校验 |
| P2-03 | ACCEPTED | IMPLEMENTED | Contract Test 完全缺失（仅 2 条注释要求） |
| P3-02 | ACCEPTED | IMPLEMENTED | 7 个隔离维度仅 Timeout/Memory 真实强制 |
| P3-03 | ACCEPTED | IMPLEMENTED | experiment 包零生产调用 |
| P3-04 | ACCEPTED | IMPLEMENTED | Dataset 仅 hash 字段；Reproduction 在 replay 包内 |
| P4-02 | ACCEPTED | IMPLEMENTED | Program Analyzer 仅覆盖 1.5/6 维度 |
| P4-04 | ACCEPTED | IMPLEMENTED | 4/9 参数类型 |
| P4-05 | ACCEPTED | IMPLEMENTED | 2/7 搜索算法 |
| P4-06 | ACCEPTED | IMPLEMENTED | 无版本、无差异；父子永远传空串 |
| P4-07 | ACCEPTED | IMPLEMENTED | Statistical 仅 `Rounds < 3` 计数 |
| P5-02 | ACCEPTED | IMPLEMENTED | 向量检索零实现 |
| P5-03 | ACCEPTED | IMPLEMENTED | 5 个 API 操作只有 Query 有端点 |
| P5-04 | ACCEPTED | IMPLEMENTED | 只抽有效/失败组合，无瓶颈/假设/模式 |
| P5-05 | ACCEPTED | IMPLEMENTED | 6 个检索维度只实现「语言」1 个 |
| P6-03 | ACCEPTED | IMPLEMENTED | 领域知识 7 条零加载 |
| P6-04 | ACCEPTED | **TESTING** | e2e 手工拼原语、绕过 Core 编排，且 skip-gated 无回归 |
| P7-01 | ACCEPTED | IMPLEMENTED | production 包零生产引用 |
| P7-02 | ACCEPTED | IMPLEMENTED | 同上 |
| P7-03 | ACCEPTED | IMPLEMENTED | 同上 |
| P7-04 | ACCEPTED | IMPLEMENTED | 同上（且 `rbac.ActionApprove` 无任何路由使用） |
| P7-05 | ACCEPTED | IMPLEMENTED | 同上 |
| P7-06 | ACCEPTED | IMPLEMENTED | 同上（且与 `global/sloguard.go` 重复实现） |
| P7-07 | ACCEPTED | IMPLEMENTED | 同上 |
| P7-08 | ACCEPTED | IMPLEMENTED | 通用审计真实，但被审计的生产状态转换不存在 |
| P8-01 | ACCEPTED | IMPLEMENTED | 单节点硬编码，启动算一次仅供展示 |
| P8-02 | ACCEPTED | **TODO** | 代码零存在（无结构体、无函数、无字段） |
| P8-03 | ACCEPTED | IMPLEMENTED | `DetectInterference` 零调用且输入矩阵无人填充 |
| P8-04 | ACCEPTED | IMPLEMENTED | `Allocate` 已接入；`Controller` 零调用 |
| P8-05 | ACCEPTED | IMPLEMENTED | Placement 零实现；`SLOGuard` 零调用 |
| P9-05 | ACCEPTED | IMPLEMENTED | 晋级完整；回滚零端点零调用 |

---

## 附录 E：行号勘误（2026-12-03 复核）

`93f31be` 的 commit message 与本文件早期草稿里，`tests/p6_e2e_test.go` 有 4 处行号引用不够精确（**结论不变**，仅行号需修正）。实测行号：

| 内容 | 早期引用（不准） | 实测行号 |
|---|---|---|
| `t.Skipf("StarRocks 不可用…")` | `:30` | **`:31`**（`:30` 是 `if err != nil \|\| dr.Status != adapter.StatusSuccess {`，整体引用应为 `:30-31`） |
| `optimizer.BuildSpace(schemas)` | `:54-64` | **`:57`** |
| `optimizer.NewRandomSearch(42)` | `:66` | **`:63`** |
| 候选评价手写循环 | `:83` | **`:84-95`**（`RunBenchmark` 基线在 `:69`、循环内在 `:88`） |

`tests/p6_pulsar_e2e_test.go` 的 skip 同为 `:30-31`。

**反向校验**（比列举调用链更有力，补记于此）：

```
$ grep -rn "optimizer.Engine\|Engine.Run\|controlplane.NewRunner\|controlplane.Runner\|agent.New(" tests/*.go
→ 0 命中（exit 1）
```

两个 e2e 测试自身**从不实例化 Core、也不驱动 Core 的编排循环**。因此 P6-04「完整优化任务」的缺口是整条链路——候选生成 → 配置下发 → benchmark → 评估 → 失败回滚 → 知识沉淀——没有任何一段被端到端覆盖。

> 说明：A 类（15 项）统计的是「库零生产引用」。P6-04 的问题性质不同（e2e 绕过编排），**未计入那 15 项**，计数无误。
