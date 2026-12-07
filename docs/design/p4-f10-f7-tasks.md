# P4 F10 + F7 实现任务分解

> 上游：`docs/design/p4-f10-f7-prd.md`（本文所有需求 ID 指向该文档）
> 约束：AGENTS.md（无消费点的字段不加 / 无生产者的枚举不定义 / 存量数据必须有默认值）
> 本文只做任务分解，不含实现代码。

## 0. 执行总则

1. **T01、T02 是一切的前提**，必须先合入。理由：F10 的「解除」是给隔离门禁装出口，而今天门禁本身漏判 —— 在漏判的清单上做解除，等于给失效的门禁装出口。
2. **T01 先于 T02**。写入侧修好，读取侧的 `OR rollback_dirty` 才不是一条永远为假的空分支（AGENTS.md「不许定义没有生产者的分支」）。
3. **F10 全线可开工**（T01–T12）。两处需用户拍板的值（默认超时、默认开关、权限点）各自收敛到**单一常量/单一校验处**，拍板后只改那一处 + 对应测试，不阻塞开工。
4. **F7 卡在拍板项 4（manifest 存储形态）**。T13 未定则 T14–T22 全部无法开工 —— 存储形态决定「有没有两张表」，进而决定写入器签名、读接口与页面分页方式。
5. 每条任务的「验收断言」都是**可执行断言**，须落成测试，不接受「改完即可」。

## 1. 依赖拓扑

```
T01 ──> T02 ──> T03 ──> T04 ──┬──> T05 ──┬──> T10
                              │          │
                              ├──> T06 ──┴──> T07 ──┬──> T11
                              │                     └──> T12
                              └──> T08 ──> T09 ─────> T11

T13* ──> T14 ──┬──> T15 ──> T17 ──> T18 ──> T22
               ├──> T16*
               └──> T19 ──┬──> T20
                          └──> T21
                            (* = 阻塞于用户拍板)
```

## 2. Stage 0 — 前置缺陷（必须先合入）

### T01 修复 `SaveExecutionJob` 漏写 `rollback_verified` / `rollback_dirty`

- **依赖**：无
- **改哪里**：`internal/store/execution_job_repository.go` → `SaveExecutionJob` 的 `clause.OnConflict.DoUpdates` 列表
- **改什么**：`AssignmentColumns` 补 `rollback_verified`、`rollback_dirty`。**不要顺手把 `isolation_since` / `isolation_released_*` 加进去**（那是 T03 的写入规则，加进去会被人为重算）
- **为什么它是第一**：不修这条，`rollback_dirty` 永远为 false ⇒ T02 补的 `OR rollback_dirty` 没有生产者，是不可达分支
- **验收断言**
  1. 断言：先 `SaveExecutionJob(attempted=true, succeeded=false, dirty=false)`，再以**同一 JobID** `SaveExecutionJob(attempted=true, succeeded=false, dirty=true)`，`LoadExecutionJob` 返回 `rollback_dirty == true`
  2. 断言：同场景下 `rollback_verified` 也能由 false 更新为 true（证明两列都真的在 `DoUpdates` 里）
  3. 断言（反向，防「只在 insert 分支生效」的假修）：先写 `dirty=true`，再以同一 JobID 写 `dirty=false`，读回为 `false`

### T02 修复 `ListJobsRequiringIsolation` 判据与 `RollbackRequiresIsolation()` 不一致

- **依赖**：T01
- **改哪里**：`internal/store/execution_job_repository.go` → `ListJobsRequiringIsolation` 的 `Where`
- **改什么**：把 `rollback_attempted = ? AND rollback_succeeded = ?` 改为 `((rollback_attempted = true AND rollback_succeeded = false) OR rollback_dirty = true)`。**此处暂不加 `isolation_released_at = 0` 过滤** —— 解除语义属 T04，混进这条会让 T02 的 diff 里两件事都看不清
- **验收断言**
  1. 断言：`(attempted=true, succeeded=true, dirty=true)` 的记录**被** `ListJobsRequiringIsolation` 返回（这是今天漏掉的最危险一格：`Succeeded=true` 无 error 可看）
  2. 断言：`(attempted=false, dirty=false)` 的记录**不被**返回
  3. 断言：`(attempted=true, succeeded=false)` 的记录**被**返回（原行为不回归）
  4. 断言：**表驱动 16 行**（4 个 bool 字段全组合）逐行比对「`ListJobsRequiringIsolation` 是否返回」== 「`RollbackRequiresIsolation()` 是否为真」，16 行全等

## 3. Stage 1 — F10 隔离解除

### T03 `ExecutionJob` 新增 4 列 + 迁移 + `isolation_since` 置位规则

- **依赖**：T01、T02
- **改哪里**：
  - `internal/model/execution_job.go`：`ExecutionJob` 增 `IsolationSince int64` / `IsolationReleasedAt int64` / `IsolationReleasedBy string` / `IsolationReleaseReason string`，gorm tag 分别 `not null;default:0` ×2、`size:64;not null;default:''`、`type:text`
  - `internal/store/execution_job_repository.go`：`SaveExecutionJob` 内实现「置位」——若 `rec.RollbackRequiresIsolation()` 且库内该 Job 的 `isolation_since == 0`，置为 now
  - `internal/store/db.go`：`ExecutionJob{}` 已在 `allModels` 中，无需新增，但要确认 `AutoMigrate` 会加列
- **改什么**：只加列 + 只在「由非隔离转为隔离」时置位一次，之后不可变。**四个字段一律不进 `DoUpdates`**（否则补报会覆盖解除事实或重置起算点）
- **存量兼容**：4 列全有默认值；历史行迁移后 `isolation_since=0, released_at=0`
- **验收断言**
  1. 断言：保存一条满足 `RollbackRequiresIsolation()` 的记录后，`isolation_since != 0`
  2. 断言：保存一条不满足的记录后，`isolation_since == 0`
  3. 断言：同一 JobID 二次保存（仍隔离）后 `isolation_since` **等值**（不被刷新 —— 这是自动解除起算点的正确性前提）
  4. 断言：首次保存为非隔离、补报为隔离 ⇒ `isolation_since` 由 0 变非 0
  5. 断言：已解除（`released_at != 0`）后补报同一 Job ⇒ `isolation_released_at` / `_by` / `_reason` 三者均不被覆盖
  6. 断言：在只含旧列的历史数据上跑 `Migrate`，旧行可正常查出且 4 个新字段为 0/0/''/''，既有查询不报错

### T04 隔离查询层重写 + `JobPersister` 接口扩展

- **依赖**：T03
- **改哪里**：
  - `internal/store/execution_job_repository.go`：新增 `ListActiveIsolation(limit int)`（判据 = T02 的条件 `AND isolation_released_at = 0`）与 `ListIsolationRecordsByWorker(workerID string)`（**不带** released 过滤，含已解除，供展示历史）
  - `internal/worker/dispatcher.go`：`JobPersister` 接口补这两个方法
  - `internal/worker/testharness_test.go`（或现有 fake persister）：补齐实现，否则 `go build`/测试编译失败
- **改什么**：两个方法各有消费者，不是「顺手多写一个」：`ListActiveIsolation` → 门禁 + 自动解除写回；`ListIsolationRecordsByWorker` → 解除弹窗证据列表 + Worker 池隔离列
- **验收断言**
  1. 断言：同一 worker 三条记录（1 条 `released_at != 0`，2 条为 0）⇒ `ListActiveIsolation` 返回 2 条
  2. 断言：同上数据 ⇒ `ListIsolationRecordsByWorker` 返回 3 条，且按 `isolation_since` 倒序
  3. 断言：`go build ./... && go vet ./...` 通过，且 `JobPersister` 的**全部**实现（含测试 fake）都补齐新方法
  4. 断言：`ListActiveIsolation` 的返回集合在 16 组合表驱动测试中与 `(RollbackRequiresIsolation() && released_at == 0)` 逐行相等

### T05 门禁改造 `isQuarantined`

- **依赖**：T04
- **改哪里**：`internal/worker/dispatcher.go` → `isQuarantined`、`Claim`、`NewDispatcher`（或新增 setter）；`cmd/rsi-web/main.go` 注入超时
- **改什么**：
  - 把「拉 1000 条全表再内存过滤 worker」改为调 `ListActiveIsolation`（判据交给 SQL）
  - **判据必须带时间下界**：只算「未解除 **且** `isolation_since > now - 生效超时`」的记录。超时一到门禁立即放行，**不依赖任何人打开页面**（见 PRD 修订：留痕写回不承担放行职责）
  - Dispatcher 需要拿到生效超时（`NewDispatcher(mgr)` 现签名只有 mgr）⇒ 加构造参数或 `SetIsolationAutoRelease(timeout, enabled)`，由 `main.go` 在 T08 解析后注入。**关闭自动解除时下界为「不设下界」**（纯人工）
  - **查询失败仍返回 true**（保守方向保留，不动）
  - **`Claim` 全程零写库**（见 T09 断言 6）
- **验收断言**
  1. 断言：worker 名下有 1 条未解除隔离记录且**未过期** ⇒ `Claim(workerID)` 返回 `ok == false`
  2. 断言：该记录 `released_at != 0` 后，`Claim(workerID)` 不再因隔离返回 `ok == false`（队列有活时能派发）
  3. 断言（**超时自己生效，不等人开页面**）：`isolation_since = now-25h`、超时 24h、**从未调用过任何读接口** ⇒ `Claim(workerID)` 返回 `ok != false`，且此时该记录 `released_at` **仍为 0**（放行不依赖写回）
  4. 断言：超时关闭（`off`）⇒ `isolation_since = now-30d` 的记录仍使 `Claim` 返回 `ok == false`
  5. 断言：注入返回 error 的 persister ⇒ `Claim` 仍返回 `ok == false`（失败方向不回归）
  6. 断言：persist 为 nil（纯内存态）时行为与改造前一致，不 panic；且此时不因缺超时配置而 panic

### T06 解除服务（人工 `ReleaseIsolation`）+ 审计

- **依赖**：T04
- **改哪里**：新增 `internal/worker/isolation_release.go`（或就近放 dispatcher 同包）；审计调 `internal/controlplane/admin.go` → `AdminService.Audit`
- **改什么**：
  - `ReleaseIsolation(workerID, actor, reason, evidenceURI string) (releasedCount int, releasedAt int64, err error)`
  - **粒度是 Worker**：一次性标记该 worker 名下**全部** `released_at == 0` 的记录（同一 `releasedAt`、同一 `releasedBy`）
  - `reason` 必填（空 ⇒ error）；`evidenceURI` 可选，拼进审计 detail
  - 写审计 action=`worker.isolation.release`，resource=`workerID`，detail 含 reason / evidence / releasedCount
  - 无未解除记录 ⇒ 返回 error（**不是静默 0 成功**）
- **验收断言**
  1. 断言：worker 有 2 条未解除记录 ⇒ `releasedCount == 2`
  2. 断言：解除后 `ListActiveIsolation` 不再含该 worker 的记录
  3. 断言：审计表新增且仅新增 1 条 `action == "worker.isolation.release"` 的记录，detail 含 `reason` 原文
  4. 断言：解除前后该 worker 所有记录的 `RollbackAttempted/Succeeded/Verified/Dirty` **四列逐一相等**（解除不回溯，F10-9）
  5. 断言：重复调用第二次 ⇒ 返回 error 且不新增审计记录
  6. 断言：`reason == ""` ⇒ 返回 error 且库中 `released_at` 仍为 0

### T07 解除 HTTP 接口 + 权限

- **依赖**：T06
- **改哪里**：`internal/controlplane/` 新增 handler（挂 `/api/v1`）；`cmd/rsi-web/main.go` 注册 `POST /api/v1/workers/:worker_id/isolation/release` 与 `GET /api/v1/workers/:worker_id/isolation`；`GET /api/v1/workers` 响应扩 `isolation` 字段
- **改什么**：
  - 请求 `{reason(必填,<=500), evidence_uri(可选)}`；响应 `{released_count, released_at}`
  - 未被隔离 ⇒ `409`；缺 `reason` ⇒ `400`；无权限 ⇒ `403`
  - `GET /workers` 的 `isolation`：`{quarantined, since, released_at, released_by, reason, job_id, auto_release_at}`；`auto_release_at = since + 生效超时`（关闭时为 0）
- **权限**：先按 **org_admin**（拍板项 1 未定，收敛到单一处 `canReleaseIsolation(ctx) bool`，拍板后只改这一个函数）
- **验收断言**
  1. 断言：非 org_admin 请求 ⇒ 403，且库中记录 `released_at` 仍为 0
  2. 断言：org_admin + 合法 body ⇒ 200 且 `released_count` == 事前 `ListActiveIsolation` 中该 worker 的记录数
  3. 断言：缺 `reason` ⇒ 400 且未解除
  4. 断言：`reason` 长度 501 ⇒ 400
  5. 断言：worker 未被隔离 ⇒ 409，且响应体含「当前无未解除隔离」
  6. 断言：`GET /workers` 对已隔离 worker 返回 `isolation.quarantined == true` 且 `auto_release_at == since + 超时`；对未隔离 worker 返回 `quarantined == false`

### T08 超时配置解析 `RSI_ISOLATION_AUTO_RELEASE_TIMEOUT`

- **依赖**：T04
- **改哪里**：`cmd/rsi-web/main.go`（读取处）+ 一个集中的 `parseIsolationAutoRelease(getenv func(string) string) (time.Duration, bool, error)`
- **改什么**：
  - 默认 `24h`；`""`（未设置）⇒ 默认；`0` / `off` ⇒ 关闭（返回 `release=false`）
  - 合法范围 `[1h, 720h]`；**非法值（含 <1h、>720h、非 duration 字符串）⇒ 启动返回 error**（安全相关配置不静默降级）
  - 启动日志打印生效值与来源（env / 默认 / 关闭）
- **默认值单点**：`24h` 与「默认开启」写成**一个常量 + 一个注释**，拍板项 2/3 落定后只改这里
- **验收断言**
  1. 断言：未设置 env ⇒ `(24h, true, nil)`
  2. 断言：`=off` 与 `=0` ⇒ `release == false` 且无 error
  3. 断言：`=30m` ⇒ 返回 error（低于下限）
  4. 断言：`=900h` ⇒ 返回 error（超上限）
  5. 断言：`=abc` ⇒ 返回 error
  6. 断言：`=48h` ⇒ 返回 `(48h, true, nil)`，且启动日志包含 `48h`

### T09 自动解除留痕写回 + 幂等

- **依赖**：T08、T04
- **改哪里**：T07 的 `GET /api/v1/workers/:worker_id/isolation` 与 `GET /api/v1/workers` 处理路径（**不是** `Claim`）；写回逻辑放 `internal/worker/isolation_release.go`
- **改什么**：
  - `AutoReleaseIfExpired(workerID) (released bool, err error)`：起算点 = 该 worker **未解除记录中 `isolation_since` 的最大值**；`now - max(since) >= timeout` ⇒ 批量标记 `released_at=now` / `released_by="system-auto"` / `reason` 含生效超时值
  - **本任务的职责只是「留痕」，不是「放行」。** 放行由 T05 的门禁做纯读时间比较完成 —— 超时生效不依赖任何人打开页面。这条分工写错会导致「没人值班时池子照样抽空」，与不做 F10 的后果完全一样
  - 关闭自动解除时该函数直接返回 `(false, nil)`
  - 写审计（actor=`system-auto`），幂等：第二次调用不改 `released_at`、不新增审计
  - **不在 `Claim` 热路径调用**（否则每次派发写一次库）
- **验收断言**
  1. 断言：`since = now-25h`、超时 24h ⇒ 调接口后该记录 `released_at != 0` 且 `released_by == "system-auto"` 且 `reason` 含 `24h`
  2. 断言：`since = now-23h` ⇒ 仍隔离（`released_at == 0`）
  3. 断言：同一 worker 两条未解除记录（`since = now-30h` 与 `now-2h`）⇒ **都不解除**（按 MAX(since) 起算，未到期。若按最早一条算会误放行，这条断言就是防这个）
  4. 断言：超时关闭 ⇒ `since = now-30d` 的记录仍隔离
  5. 断言：连续调用两次 ⇒ 第二次 `released_at` 不变、审计记录数不变
  6. 断言：`Claim` 路径不产生任何 UPDATE（用只读 persister / 写入计数器 fake 断言写次数为 0）
  7. 断言（职责边界）：超时未到期时调读接口 ⇒ `released_at` 不变、无审计；超时已到期时**只**调 `Claim` 不调读接口 ⇒ 门禁已放行（T05 断言 3）且 `released_at` 仍为 0 —— 证明「放行」与「留痕」是两条独立路径

### T10 复发守门 + 不回溯测试

- **依赖**：T05、T06、T09
- **改哪里**：`internal/worker/` 测试文件（`isolation_release_test.go` 新建）
- **改什么**：三条不可逆失效模式的守门测试
- **验收断言**
  1. 断言（复发再隔离，F10-8）：解除 worker → 写入一条**新 job_id** 的隔离事实 → `Claim(workerID)` 再次返回 `ok == false`
  2. 断言（不回溯，F10-9）：解除前后用同一组入参调 `RollbackVerdict.Eligible()`，两次结果**相等**；且该 job 的 `Rollback*` 四列逐一相等
  3. 断言（不洗白）：解除后该实验的「是否有资格进入有效评价」结论仍为「无资格」
  4. 断言（拒绝 worker 级布尔实现）：解除后**不**存在任何使「同 worker 后续任意失败都不再隔离」的路径 —— 用「解除 + 两次连续新失败」证明两次都被拦

### T11 Worker 池页面（隔离列 + 解除弹窗 + 配置横幅）

- **依赖**：T07、T09
- **改哪里**：`web/src/pages/resources/WorkerPoolsPage.tsx`、`web/src/api/client.ts`、`web/src/api/types.ts`
- **改什么**：
  - 「隔离」列：`正常` / `已隔离 · 起始 <since> · 已 <N>h`；行尾「解除隔离」按钮（无权限禁用）
  - 解除弹窗：上半证据列表（`GET /workers/:id/isolation`：job_id / 实验 / 候选 / 起始 / `rollback_error` / `dirty`），下半必填「处置说明」+ 可选「证据引用」；确认按钮文案含后果说明
  - 页头横幅常驻显示当前自动解除配置（关闭时显示「已关闭：隔离需人工解除」）
- **验收断言**
  1. 断言：`isolation.quarantined == true` 的行显示「已隔离」Tag 与解除按钮；`false` 的行显示「正常」且按钮禁用
  2. 断言：自动解除关闭时横幅文本含「已关闭」
  3. 断言：解除成功后列表重新拉取，该行变为「正常」
  4. 断言：处置说明为空时确认按钮不可点（前端拦截）且不发请求

### T12 任务工作区隔离告警

- **依赖**：T07（`GET /workers` 已带 `isolation`）
- **改哪里**：`web/src/pages/optimization/TaskWorkspace.tsx`
- **改什么**：本次执行所在 worker 已被隔离时，在结果区显示告警「本次执行所在实例 `<id>` 已被隔离，结果不可用于有效评价」
- **验收断言**
  1. 断言：worker 隔离时告警出现且文本含 worker id
  2. 断言：worker 正常时无告警元素（不显示空容器）

## 4. Stage 2 — F7 统一 manifest

> **以下两处不是「格式统一」，是真实功能缺口，工作量与其它任务不同量级：**
>
> - **T16 配置快照无 per-experiment 落点**：今天 `replayConfigSnapshot` 只在内存里，任务结束时被塞进 **task 级** replay artifact（`Runner.captureReplayArtifact`）。「按实验取一份配置快照」这件事**从来没有实现过**，不是改字段名。
> - **T18 清理结果无逐条记录**：`experiment.AttemptContext.RunCleanups` 只 `errors.Join` 成一个 error，`CleanupRegistrar` 只是注入闭包。要按条记录，得改 `RunCleanups` 的返回形态 + `pipeline.go:138/364` 两处 defer 的错误合并逻辑。这也是新增能力，不是补格式。

### T13 ⛔ manifest 数据模型 + 字段冻结守卫（阻塞于拍板项 4）

- **依赖**：**用户拍板项 4**（`artifact_index` 单条 MANIFEST + JSON 文件 / 两张新表）
- **改哪里**：`internal/artifact/manifest.go`（新建）、`internal/model/`（若走两张表）、`internal/store/db.go`（`allModels` 注册，若走两张表）
- **改什么**：`ArtifactManifest` + `ManifestEntry`，字段集严格按 PRD §4.2 的 11 个字段，一个不多
- **验收断言**
  1. 断言：字段集冻结测试 —— `ManifestEntry` 的字段集 == 冻结列表，增/删任一字段测试失败
  2. 断言：冻结列表逐行存在 `名称 → 消费点：…` 标注（照 `TestFailureFactsFieldSetIsFrozen` 的写法，MN14/MN15 可抓）
  3. 断言：按 kind 分流的校验规则单测：`BUILD` 且 `hash == ""` ⇒ 报错；`DEPLOY` 且 `hash == ""` ⇒ 通过；`status != OK` 且 `reason == ""` ⇒ 报错
  4. 断言：`entries` 中不存在 `kind` 取值域外的值（枚举收口在单一 `ValidateKind`）

### T14 ManifestWriter（Append / Finalize / 补 SKIPPED）

- **依赖**：T13
- **改哪里**：`internal/artifact/manifest_writer.go`（新建）
- **改什么**：`Append(entry)` / `Finalize(experimentID)`；`Finalize` 负责为该实验**未执行**的阶段补 `status=SKIPPED` 行；同实验内 `(path, hash)` 去重
- **验收断言**
  1. 断言：同实验 Append 两条 `(path, hash)` 相同 ⇒ 存储层只有 1 条
  2. 断言：某阶段未执行 ⇒ `Finalize` 后存在该 kind 的 entry 且 `status == SKIPPED`、`reason != ""`
  3. 断言：`Finalize` 幂等 —— 连续两次不产生重复 entry
  4. 断言：`Finalize` 之后再 `Append` ⇒ 返回 error（已封存的清单不可事后改）

### T15 BUILD 生产点接入

- **依赖**：T14
- **改哪里**：`internal/controlplane/build_stage.go` → `registerArtifacts` 之后的产出点（不改 `registerArtifacts` 的签名与行为）
- **改什么**：把 `BuildOutput.Artifacts`（`ArtifactRecord{RelPath,Hash,Size}`）逐条写成 `kind=BUILD` 的 entry；`BuildOutput.Skipped` 时写 1 条 `SKIPPED` + 复用 `SkipReason`
- **验收断言**
  1. 断言：一次成功构建后 manifest 中 `kind == BUILD` 的 entry 数 == `len(BuildOutput.Artifacts)`，且逐条 `hash` 相等
  2. 断言：用 entries 重算的 BuildHash == `BuildOutput.BuildHash`（A5：证明不是第二套 hash 算法）
  3. 断言：`BuildOutput.Skipped == true` ⇒ 存在 1 条 `kind=BUILD, status=SKIPPED`，`reason == SkipReason` 原文

### T16 ⛔ 配置快照生产点（**真实缺口** + 阻塞于拍板项 5）

- **依赖**：T14、**用户拍板项 5**（每实验拍 / 候选首次物化拍并复用）
- **改哪里**：`internal/controlplane/runner.go`（`replayConfigSnapshot` 的产生点，约 543 行）+ 新建快照落盘；接入 `ManifestWriter`
- **改什么**：把配置快照**真正落成 per-experiment 的制品**（今天它只活在内存并被打进 task 级 replay artifact），再登记为 `kind=CONFIG_SNAPSHOT` 的 entry
- **验收断言**
  1. 断言：一次实验后 manifest 中存在 `kind=CONFIG_SNAPSHOT` 的 entry，且其 `hash` == 落盘快照文件的 sha256
  2. 断言：`ReadConfigSnapshot` 失败路径 ⇒ 存在 `status=FAILED` 的 CONFIG_SNAPSHOT entry 且 `reason` 非空（**不允许静默缺失**）
  3. 断言：快照内容 `json.Unmarshal` 可还原为 key→value 映射，且键数与该实验实际要改的键集合一致

### T17 DEPLOY 生产点接入 + `refs → BUILD`

- **依赖**：T14、T15
- **改哪里**：`internal/controlplane/deploy_stage.go`（`DeployOutput` 产出点，约 288/314 行的 `CleanupFailed` 赋值附近）
- **改什么**：写 `kind=DEPLOY` 的 entry；`refs` 填本次部署所用 BUILD entry 的 `manifest_id`；`DeployOutput.Skipped` ⇒ `SKIPPED`
- **验收断言**
  1. 断言：一次成功部署后存在 `kind=DEPLOY` 的 entry，且 `len(refs) == 1`，`refs[0]` == 该实验 BUILD entry 的 `manifest_id`
  2. 断言：`DeployOutput.Skipped == true` ⇒ 该 DEPLOY entry `status == SKIPPED`
  3. 断言：实验无构建（ARTIFACT 模式）时 DEPLOY entry 的 `refs` 为空数组，**不是**含空串的数组

### T18 CLEANUP 生产点接入（**真实缺口**）

- **依赖**：T17
- **改哪里**：`internal/experiment/orchestration.go` → `AttemptContext.RunCleanups` 返回形态；`internal/experiment/pipeline.go` 两处 defer（约 138、364 行）的错误合并；`internal/controlplane/stage_handler.go` 的 `CleanupRegistrar` 注入处
- **改什么**：让 `RunCleanups` 的**逐条结果**可见（哪一条成功、哪一条失败、失败原因），再逐条登记 `kind=CLEANUP` 的 entry，`refs` 指向被清理的 DEPLOY entry
  - 注意：`pipeline.go` 两处 defer 的现有语义（panic 挂 `PanicError.CleanupErr`、`RetryRequired` 优先级、`errors.Join`）**必须原样保留**，只是数据来源从「一个合并 error」换成「逐条结果 + 合并 error」
- **验收断言**
  1. 断言：注册 2 个 cleanup、其中第 2 个返回 error ⇒ manifest 有 2 条 CLEANUP entry，1 条 `OK`、1 条 `FAILED`，`FAILED.reason` 含底层错误文本
  2. 断言：`RunCleanups` 返回的合并 error 非空 **当且仅当** manifest 中 FAILED 的 CLEANUP entry 数 > 0
  3. 断言：`CleanupFailed == true` 的部署必然存在引用它的 CLEANUP entry（A3）
  4. 断言（不回归）：panic 路径下 `PanicError.CleanupErr` 仍被填充；`RetryRequired` 仍优先于清理错误
  5. 断言：`RunCleanups` 幂等性不回归 —— 重复调用仍只执行一次

### T19 manifest 读接口 + 导出

- **依赖**：T14
- **改哪里**：`internal/controlplane/` 新增 handler，挂 `GET /api/v1/experiments/:experiment_id/manifest` 与 `.../manifest/export`
- **改什么**：`{available, unavailable_reason, manifest}`；`available=false` 时 `manifest` 为 `null`
- **验收断言**
  1. 断言（A7）：无 manifest 的历史实验 ⇒ `available == false` 且 `manifest == null`，**不返回** `entries: []`
  2. 断言：有 manifest 的实验 ⇒ 响应中按 kind 分组计数与库内数据一致
  3. 断言：导出响应 `Content-Disposition` 为 attachment，且 body 能 `json.Unmarshal` 回 `ArtifactManifest`，含 `schema_version`

### T20 制品存储页 manifest 视图 + 孤儿标记

- **依赖**：T19
- **改哪里**：`web/src/pages/resources/ArtifactStoragePage.tsx`、`web/src/api/client.ts`
- **改什么**：平铺 / 按实验（manifest）视图切换；按 kind 分四组；孤儿 entry 标灰 + 页脚计数
- **验收断言**
  1. 断言：manifest 视图下 ACTION 类（DEPLOY/CLEANUP）的 size 列显示 `—` 而不是 `0 B`
  2. 断言：`status != OK` 的行带 reason tooltip，且 tooltip 文本 == 接口返回的 reason
  3. 断言：孤儿计数 == 接口返回的「无入边且无出边的 FILE entry」数量
  4. 断言：`available == false` 的实验行显示「无完整清单」，不显示空表格

### T21 实验详情「复现材料」区块

- **依赖**：T19
- **改哪里**：`web/src/pages/optimization/ResultsPage.tsx` / `ExperimentsPage.tsx`
- **改什么**：四类 entry 计数 + 状态最差项 + 「导出清单」按钮
- **验收断言**
  1. 断言：四类计数与接口分组计数逐一相等
  2. 断言：`available == false` 时显示「该实验产生于 manifest 统一之前，无完整清单」，隐藏导出按钮

### T22 端到端验收（A1–A7 汇总）

- **依赖**：T15、T16、T17、T18、T19
- **改哪里**：`internal/controlplane/manifest_e2e_test.go`（新建）
- **改什么**：三个场景跑通并同时断言 A1/A2/A3/A5/A6/A7
- **验收断言**
  1. 断言（A1）：成功实验与构建失败实验各一次，`kind` 集合与实际执行阶段一致，跳过阶段以 `SKIPPED + reason` 出现
  2. 断言（A2）：每个 FILE 类 entry 按 path 读回 `storage_uri` 字节，重算 sha256 == `entry.hash`（真读文件、真算 hash）
  3. 断言（A3）：清理失败实验 ⇒ FAILED 的 CLEANUP entry 存在且 refs 指向该实验 DEPLOY entry
  4. 断言（A5）：同实验 BUILD entries 重算 BuildHash == `BuildOutput.BuildHash`
  5. 断言（A6）：字段冻结守卫测试与逐字段消费点标注测试通过
  6. 断言（A7）：无 manifest 的历史实验 `available == false`

## 5. 阻塞与拍板映射

| 拍板项 | 影响任务 | 处理方式 |
|---|---|---|
| 1. 解除权限（org_admin / 允许 project_owner） | T07 | **可开工**：先按 org_admin，收敛到单一 `canReleaseIsolation()`；拍板后只改该函数 + 一条权限测试 |
| 2. 默认超时值（24h？） | T08 | **可开工**：常量单点，拍板后改常量 + 断言 1 |
| 3. 自动解除默认开关（开 / 关） | T08 | **可开工**：同上 |
| 4. manifest 存储形态（单条 + JSON / 两张表） | **T13 及全部下游** | **阻塞**：决定有无两张表，进而决定 T14 写入器签名、T19 分页、T20 视图实现。未定前 T13–T22 不开工 |
| 5. 配置快照粒度（每实验拍 / 候选首次物化拍并复用） | T16 | **阻塞**：直接决定 T16 的落盘位置与次数 |

**可立即开工的完整顺序**：T01 → T02 → T03 → T04 → {T05, T06, T08} → {T07, T09} → T10 → {T11, T12}

**注**：T05/T06 与 T08 之间无依赖，可并行；T07 依赖 T06，T09 依赖 T08，二者可并行；T10 需等 T05/T06/T09 全部完成。

## 6. 修订记录

### R1（画设计图时发现 PRD 漏洞，已就地更正 T05 / T09）

**原写法**：自动解除的「留痕写回」放在读隔离清单接口，门禁只按「未解除」过滤。

**漏洞**：解除标记要等人打开页面才补写，而门禁只认「未解除」⇒ **超时已过、实例仍在被拦**。没人值班时池子照样抽空，与不做 F10 的后果完全一样 —— 自动解除等于没做。

**更正**（把「放行」与「留痕」拆成两条独立路径）：

| 职责 | 归属 | 语义 |
|---|---|---|
| 放行 | T05 门禁 | 只认「未解除 **且** 未过期」的记录，纯读时间比较、零写库。超时一到立即放行，不依赖任何人打开页面 |
| 留痕 | T09 读接口 | 判定已过期时补写解除标记 + 审计，仅供展示与追溯，**不承担放行职责** |

连带改动：T05 新增断言 3（超时后只调 `Claim`、从不调读接口，也必须放行且 `released_at` 仍为 0）、断言 4（关闭自动解除时不做时间过滤）、断言 6（缺超时配置不 panic）；T05「改哪里」补 `NewDispatcher` / setter 与 `main.go` 注入；T09 新增断言 7（证明放行与留痕是两条独立路径）。

**依据**：`docs/design/p4-f10-f7-design.md` §1（`EXPIRED` 状态）与 §3（时序图路径一 / 路径二）。

> 本条不改 PRD 正文，PRD 里 F10-6 / F10-7 的需求表述仍然成立（「超时自动解除」+「自动解除要留痕」），只是职责落点被拆开了。设计图比字段表更耐久，正是因为它逼出了这条时序矛盾。
