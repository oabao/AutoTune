# P4 F10 + F7 PRD

> 来源：backlog F10（隔离实例的人工介入）、F7（统一 artifact manifest）。
> 前置事实（已核实，本文直接引用，不再调研）：
> `internal/model/execution_job.go`、`internal/store/execution_job_repository.go`、
> `internal/worker/dispatcher.go:508`、`internal/controlplane/build_stage.go:316`、
> `internal/adapter/config_snapshot.go`、`internal/controlplane/deploy_stage.go`、
> `internal/experiment/orchestration.go`（`CleanupFunc` / `RunCleanups`）。
> 硬约束：每加一个字段必须在本文写出消费点；不定义没有生产者的枚举值；存量数据必须有默认值。

---

## 1. 产品目标

### F10 隔离实例的解除机制

现状是一个**没有出口的状态**：`isQuarantined(workerID)` 按 worker 维度查「该 worker 名下是否存在隔离记录」，而全仓没有任何写入「这条隔离已解除」的地方。结果是某个 worker 一旦在脏环境上跑过一次，它就**永久**退出调度 —— 这既不是安全，也不是可用，是两者都没有：安全上它没有强制动作（人可以换个 worker 名重启），可用上池子只减不增。

| 目标 | 内容 |
|---|---|
| G1 隔离有出口 | 任何隔离记录最终都能进入「已解除」状态：有人确认，或超过配置时长。系统里不存在「永久隔离」。 |
| G2 解除有据可查 | 每次解除都必须回答：谁、何时、为什么、依据什么证据。且**解除只影响未来派发，不改变任何历史结果的评价资格**。 |
| G3 复发必再隔离 | 解除不削弱判据。同一实例解除后再次污染，必须立刻重新进入隔离 —— 解除是一次放行，不是一次豁免。 |

**必须钉死的两条判据**

1. **解除后再失败会不会立刻重新隔离？会。** 判据不是 worker 上的一个 `released bool`，而是「该 worker 名下**是否存在 `isolation_released_at = 0` 的隔离记录**」。解除是对既有记录打时间戳；新的失败是一条**新的** `ExecutionJob`（新 `job_id`），它天然不带解除标记，门禁立刻命中。
   —— 这条同时解释了为什么**不能**用 worker 级布尔：那会让一次解除变成永久豁免，是本节最容易写出的错误实现。P0-8 就是这条的守门测试。
2. **解除不回溯。** 解除不改 `RollbackAttempted/Succeeded/Verified/Dirty`，也不改 `RollbackVerdict.Eligible()` 的结论。已被判定不可用于有效评价的那批指标，解除后仍然不可用。"放行未来"与"洗白过去"是两件事，混在一起就等于用一次人为操作改写了实验结论。

### F7 统一 artifact manifest

要解决的**不是**「代码组织不好看」，是三类具体事故：

| 事故 | 今天的形态 | 后果 |
|---|---|---|
| A. 复现材料取不全 | 构建产物在 `artifact_index`（`registerArtifacts` 扫目录 + sha256）；配置快照只存在于 `replayConfigSnapshot` 内存结构，任务结束时被打进 **task 级** replay artifact，**没有 per-experiment 落点**；部署只有 `DeployOutput{Ready,Duration,Polls,CleanupFailed}`；清理是 `CleanupFunc` 闭包，`RunCleanups` 只返回 error | 「上次那个优化是用哪个二进制 + 哪份原配置跑的」答不出。要复现得翻三处记录，且第二条根本翻不到 —— 结论不可复现，报告只能当参考 |
| B. 残留无法归因 | `DeployOutput.CleanupFailed` 记了「清理失败」，制品本体在 `artifact_index` 里也登记了，但两者之间没有任何字段相连 | 发现一个跑了一周的残留进程，只能按时间猜它属于哪次实验。存储与进程泄漏都不可追 |
| C. 制品可信度不可判 | 四类各自算 hash，口径不同（`BuildArtifact.Hash` 标了 `omitempty`，可能为空；`ArtifactRecord.Hash` 是 sha256 hex），且不同记录之间不可交叉校验 | 「这份报告用的还是当初那份二进制吗」无法回答 —— 而这正是性能结论成立的前提 |

| 目标 | 内容 |
|---|---|
| G1 一次看全 | 一个实验用到的**全部**可复现材料（构建 / 配置快照 / 部署 / 清理）在一个清单里列全，覆盖四类，不靠人拼。 |
| G2 材料可信 | 每条材料带 hash 与状态，且**只靠清单本身**就能定位到字节并复核 hash。 |
| G3 关系可追 | 部署指向它部署的那份构建产物，清理指向它清理的那个部署；未被任何实验引用的制品可识别。 |

---

## 2. 用户故事

**F10**

1. 作为平台管理员，我希望在 Worker 池看到**哪些实例被隔离、因为哪次执行、从什么时候开始**，以便判断是该修环境还是该换实例。
2. 作为平台管理员，我希望在确认环境已重建或已清理后**手动解除**某个实例的隔离，并留下处置说明，以便一个已经修好的实例不必永久退出调度。
3. 作为值班工程师，我希望隔离在**超过配置时长后自动解除**，以便夜间无人值守时池子不会被慢慢抽空。
4. 作为审计员，我希望每次解除（人工与自动）都能在审计日志里查到谁、何时、为什么，以便事后追问「是谁放行的」。
5. 作为调度器（系统视角），我希望解除只影响未来派发、不改变历史结果的评价资格，以便一次解除不会把脏环境跑出来的数字洗白。

**F7**

6. 作为性能工程师，我希望在一个地方看全某个实验的所有可复现材料，以便不用翻三处记录就能把实验重跑一遍。
7. 作为排障人，我希望「清理失败」的记录能指回它没清掉的那个部署，以便找到残留进程属于哪次实验。
8. 作为审核人，我希望每条制品都带 hash 与状态，以便判断「这份报告用的二进制还是不是当初那份」。
9. 作为平台运维，我希望找出没有被任何实验引用的制品，以便回收存储。

---

## 3. 需求池

### F10

| ID | 优先级 | 需求 | 不做的后果 |
|---|---|---|---|
| F10-1 | **P0** | **先修判据**：`ListJobsRequiringIsolation` 的 WHERE 与 `RollbackRequiresIsolation()` 对齐，补上 `rollback_dirty`（现只覆盖 `attempted && !succeeded`） | 最危险的一类污染（适配器**报成功**、核验发现仍脏，`Succeeded=true` 无 error 可看）压根不进隔离清单 ⇒ 门禁对这类实例完全失效。此时加「解除」是在一个漏判的清单上做放行 |
| F10-2 | **P0** | **先修写入**：`SaveExecutionJob` 的 upsert `DoUpdates` 补 `rollback_verified` / `rollback_dirty`（现漏这两列） | 补报（at-least-once 重投）时 dirty 事实写不进库 ⇒ `rollback_dirty` 永远是 false ⇒ F10-1 补的分支**没有任何生产者**，成为不可达 case。与 AGENTS.md「不许定义没有生产者的分支」直接冲突 |
| F10-3 | **P0** | `ExecutionJob` 新增 4 列：`isolation_since` / `isolation_released_at` / `isolation_released_by` / `isolation_release_reason`，全部带默认值（0 / 0 / '' / ''），不进 upsert 的 `DoUpdates` | 没有「已解除」的落点，人工解除无处记录、自动解除无可查证据。解除只能做成内存标记 ⇒ 进程重启即失效（`ExecutionJob` 当初落库就是为了解决同类问题） |
| F10-4 | **P0** | 门禁改为「`isolation_released_at = 0` 的记录才算未解除」；查询失败**仍按隔离处理**（保留现有保守方向） | 解除后实例仍被拦（功能不成立）；若顺手把失败方向改成放行，库抖动时全部脏实例被派活 —— 这是比原 bug 更坏的回退 |
| F10-5 | **P0** | **人工解除**接口：粒度为 **Worker**（一次性标记该 worker 名下全部未解除记录）；要求必填处置说明、可选证据引用；写审计 `worker.isolation.release` | 永久隔离无出口，脏实例只能靠改 worker 名绕过 —— 绕过会让隔离记录与实例失去对应关系，等于把审计也一起丢了 |
| F10-6 | **P0** | **超时自动解除**：`RSI_ISOLATION_AUTO_RELEASE_TIMEOUT`，默认 `24h`，允许 `0`/`off` 关闭，合法范围 `[1h, 720h]`，**非法值启动失败** | 无人值班时池子持续缩小；非法值若静默回退，会出现「以为关了其实开着」或反之，在安全相关配置上不可接受 |
| F10-7 | **P0** | 自动解除**留痕**：判定过期时写回 `released_at=now` / `released_by=system-auto` / `reason` 含生效超时值；写入点放在**读隔离清单的接口**，不放 `Claim` 热路径 | 自动解除变成不可查的隐式行为：实例突然又能接活了，没人解释得了。而放热路径会在每次派发都写一次库 |
| F10-8 | **P0** | **复发守门测试**：解除 → 该实例再次产生一条隔离事实 → 门禁立刻再次命中 | 解除退化成一次性永久豁免（worker 级 bool 实现必然如此）。这是本节唯一的不可逆失效模式 |
| F10-9 | **P0** | 解除不回溯：不改 `Rollback*` 四列，不改 `RollbackVerdict.Eligible()` 结果 | 一次人为解除把脏环境跑出的指标洗白进有效评价 —— 比隔离卡死严重得多 |
| F10-10 | P1 | Worker 池页面：隔离列 + 解除弹窗（含证据列表）+ 当前自动解除配置横幅 | 只有 API，运维得用 curl；「解除前必须看到证据」这条要求在界面上就没落实，等于没有 |
| F10-11 | P1 | 启动日志打印生效的超时值与来源（env / 默认 / 关闭） | 值班人不知道现在是 24h 还是关闭，出事时只能读源码 |
| F10-12 | P2 | 结构化处置类型（`REBUILT` / `CLEANED_VERIFIED`） | 只有自由文本，统计「多少是重建、多少是清理」要多一步人工归类。**现在不做**：两者消费点完全相同（都只是放行 + 留痕），现在加就是造一条没有分支走它的枚举值域。等真有「按处置类型出报表」的需求再加 |
| F10-13 | P2 | 按程序/池覆盖超时值 | 所有池子共用一个窗口。**现在不做**：没有证据表明不同程序需要不同窗口，先观察 |
| F10-14 | P2 | Worker 退役动作（置 OFFLINE + 不再注册） | 「放弃该实例」只能靠人工别再启动它。**注意**：这是**独立于解除的另一个动作**，不该塞进解除的 reason 枚举里 —— 它的结局是「不再接活」，而解除的结局是「重新接活」，两者相反 |

**F10 解除动作的语义（写进实现，不能含糊）**

- **解除对象是 Worker，不是单条 Job。** 门禁是 worker 级的；若允许按单条 job 解除，会出现「清了最新那条、更早的还在」——人以为解除了，实际没有。所以解除 = 该 worker 名下**全部** `isolation_released_at = 0` 的记录在同一次操作里打上同一个 `released_at` / `released_by`。
- **不区分「已修复」与「已放弃」，用自由文本 `reason` 承载。** 见 F10-12 / F10-14。
- **自动解除的起算点是「最近一次污染事实」，即该 worker 名下未解除记录中 `isolation_since` 的最大值。** 不能按最早一条算：一个实例连续隔离三次，最早那条 24h 到期会把后两次一起放行，而最近一次可能一小时前才变脏。也不能按 `updated_at` 算：`updated_at` 会被同一 Job 的**无关补报**刷新，导致隔离时长被被动延长。
- **为什么加 `isolation_since` 而不是复用 `created_at`**：`created_at` 是 Job 记录首次落库的时间。存在「首次回传 SUCCEEDED（不隔离）→ 之后补报回滚失败（变隔离）」的真实序列，此时 `created_at` 早于污染时刻，按它起算会**偏早解除** —— 偏早是不安全方向。

### F7

| ID | 优先级 | 需求 | 不做的后果 |
|---|---|---|---|
| F7-1 | **P0** | 定义权威字段集：`ArtifactManifest`（实验级）+ `ManifestEntry`（行级），字段见 §4；按 `kind` 分流校验规则 | 四类继续各记一处，「一次看全」不成立；§1 的事故 A/B/C 一个都关不掉 |
| F7-2 | **P0** | 四个生产点接入同一写入器：`BuildStage`（已有 hash/size）、配置快照（当前**无 per-experiment 落点**，只在内存）、`DeployStage`（只有 Ready/Duration/CleanupFailed）、`Cleanup`（`CleanupRegistrar` 只有闭包，`RunCleanups` 只返回 error） | 清单永远缺 2–3 类 —— 一个「统一」了但四类里只有两类有数据的 manifest，比现状更糟：它看起来是全的 |
| F7-3 | **P0** | 父子引用（按 `manifest_id`）：`DEPLOY.refs → BUILD entry`；`CLEANUP.refs → DEPLOY entry` | 事故 B 关不掉（清理失败无法归因到具体部署）；回滚不知道退到哪份二进制 |
| F7-4 | **P0** | 状态与原因同源：`status=SKIPPED/FAILED` 时 `reason` 必填，文案复用既有字段（`BuildOutput.SkipReason` / `DeployOutput.CleanupReason`），**不新造词汇** | 清单里出现空壳行：有记录，但看不出这份材料为何不存在。同一件事出现第二套措辞 |
| F7-5 | **P0** | 存量兼容：旧实验读 manifest 返回 `available=false` + 明确原因，**不返回空 `entries` 冒充** | 「没有记录」与「记录为空」混同 —— 与本仓 `LoadExecutionJob` 刻意不返回零值同一条教训（前者意味着「不知道」，后者意味着「确实没有」） |
| F7-6 | **P0** | 字段集冻结守卫测试，照 `internal/worker/failure_facts_test.go` 的 `TestFailureFactsFieldSetIsFrozen` 写法：冻结字段集 + 逐行断言每个字段有「名称 → 消费点：…」标注 | 新字段随手加，一年后又长出 N36 那三类反例（放错类别 / 无生产者 / 有生产者没消费者） |
| F7-7 | P1 | 配置快照独立落盘（现在只随 **task 级** replay artifact 存在） | 「这次实验改之前的原值是什么」按实验取不回；事故 A 只关掉一半 |
| F7-8 | P1 | 制品存储页：平铺 / 按实验（manifest）视图切换；孤儿标记 | 数据齐了但看不见，等于没做 |
| F7-9 | P1 | BUILD entry 标出可执行入口（复用 `BuildOutput.Executable`，F8 已有） | 复现时还得猜启动哪个文件 —— F8 修过同一个坑（`<ws>/bin/<name>` 猜法） |
| F7-10 | P1 | 复现材料清单导出（JSON） | 只能截图，清单还是要人抄 |
| F7-11 | P2 | 孤儿制品自动回收 | 存储只增不减。**现在不做**：回收不可逆，先有「可识别」（F7-8）再谈「自动删」 |
| F7-12 | P2 | 改造 `BuildArtifact.Hash` 的 `omitempty` 口径 | 同一文件两处登记可能一处无 hash。**现在不做**：manifest 只认自己算的 hash，不信任外部传入值，因此不需要动旧结构 |

**F7 验收：怎么算「统一了」（可执行、可断言）**

| # | 断言 | 断言方式 |
|---|---|---|
| A1 | 任何进入终态的 experiment 都能取到 `available=true` 的 manifest，且出现的 `kind` 与实际执行阶段一致（跳过的阶段以 `SKIPPED` + reason 出现） | 集成测试跑「成功实验」与「构建失败实验」各一次，逐条断言 kind 集合 |
| A2 | 每个 FILE 类 entry（BUILD / CONFIG_SNAPSHOT）：按 path 找回 `storage_uri` 读字节，重算 sha256 == `entry.hash` | 测试内真读文件、真算 hash |
| A3 | 每个 `CleanupFailed=true` 的部署必然存在对应 `CLEANUP` entry（`status=FAILED`），且其 `refs` 指向该实验的 `DEPLOY` entry | 构造一次清理失败，断言 refs 连通性 |
| A4 | 每个 `DEPLOY` entry 的 `refs` 指向同实验的 `BUILD` entry（该实验有构建时）；每个 `CLEANUP` entry 的 `refs` 非空 | 同上 |
| A5 | 同实验内 BUILD entries 重算 `BuildHash`，与 `build_stage` 产出的 `BuildOutput.BuildHash` 相等（口径一致，不是第二套 hash 算法） | 复用 `computeBuildHash` 断言相等 |
| A6 | 字段冻结：每个字段至少有 1 个非空生产点，逐行标注消费点 | 静态守卫测试（同 `TestFailureFactsFieldSetIsFrozen`） |
| A7 | 旧实验：`available=false` + 原因文案；**不得**返回 `entries: []` 且 `available=true` | 用一条无 manifest 的历史实验记录断言 |

---

## 4. 数据模型建议（字段 + 消费点）

### 4.1 F10：`ExecutionJob` 新增 4 列

存量兼容：全部 `not null default`（`0` / `0` / `''` / `''`），不改变任何既有查询的返回行；迁移只加列。**不进 `SaveExecutionJob` 的 `DoUpdates`**（否则补报会覆盖解除事实或重置起算点）。

| 字段 | 类型 / 默认 | 写入者 | 消费点 |
|---|---|---|---|
| `isolation_since` | `int64`, default `0` | `SaveExecutionJob`：当记录满足 `RollbackRequiresIsolation()` 且库内原值为 `0` 时置 now；**之后不可变** | ① 自动解除起算点（未解除记录中取 **MAX**）② UI「隔离起始」与已隔离时长 ③ 审计详情里的「自何时起」 |
| `isolation_released_at` | `int64`, default `0` | 人工解除接口 / 自动解除的惰性写回 | ① **门禁判据**：只有 `= 0` 算未解除（否则解除无效）② `GET /workers` 的 `isolation.released_at` ③ 自动解除判定（过期写回）④ 复发守门测试的比较基准 |
| `isolation_released_by` | `varchar(64)`, default `''` | 同上 | ① UI「解除人」（人工填用户 ID，自动填 `system-auto`）② 审计详情，可与 `AdminService.Audit` 的 actor 交叉核对 ③ 区分「人工/自动」用于统计 |
| `isolation_release_reason` | `text`, default `''` | 同上（人工必填；自动写「超过 `<值>` 自动解除」） | ① UI tooltip ② 审计详情 ③ 「为什么这个实例又能接活了」的唯一解释来源 |

**刻意不加的字段及理由**（避免零值字段，遵守 AGENTS.md）

| 拟加字段 | 不加的理由 |
|---|---|
| `isolation_release_batch_id` | 唯一消费点是「UI 关联同一次操作的多条记录」，而 `(worker_id, isolation_released_at, isolation_released_by)` 三列已能关联（同一次操作同一时刻）。加了就是第二个真相源 |
| `isolation_count`（worker 级计数器） | 门禁不查它（判据是「存在未解除记录」）；「隔离过几次」可由 `COUNT(*) WHERE worker_id=? AND isolation_released_at != 0` 得出 |
| `isolation_disposition`（`REBUILT`/`CLEANED`/`DECOMMISSIONED` 枚举） | 前两值消费点完全相同（都只是放行 + 留痕），会造出没有分支走它的值域；第三值结局相反（不再接活），属另一动作（F10-14） |

**判据变更后的两条查询**（都要加，各有消费者，不是「顺手多写一个」）

| 查询 | 判据 | 消费者 |
|---|---|---|
| `ListActiveIsolation(limit)` | `((rollback_attempted AND NOT rollback_succeeded) OR rollback_dirty) AND isolation_released_at = 0` | ① `isQuarantined` 门禁 ② 自动解除的惰性写回（读到这里） |
| `ListIsolationRecordsByWorker(workerID)` | 同上**不**带 `released_at` 过滤（含已解除，供展示历史） | ① 解除弹窗的证据列表 ② Worker 池的隔离列（最近一次 + 已解除标记） |

### 4.2 F7：`ArtifactManifest` / `ManifestEntry`

| 字段 | 必填性 | 消费点 |
|---|---|---|
| `manifest_id` | 必填（entry 级唯一） | ① `refs` 的引用目标 —— **必须是 id 而不是 hash**：hash 只在 FILE 类存在，`Cleanup → Deploy` 这类引用没有 hash 可指，用 hash 会退化成空串引用 ② 导出复现清单时的行 key ③ 按 id 取单条 entry 做复核 |
| `kind` | 必填，四值 `BUILD` / `CONFIG_SNAPSHOT` / `DEPLOY` / `CLEANUP` | ① UI 分组 ② 校验规则分流（前两者要求 `hash` 非空；后两者允许空）③ 断言「实际执行的阶段都有对应 entry」（A1）。四值各有唯一生产者，见 F7-2 |
| `experiment_id` | 新记录必填；存量可空 | ① 按实验取 manifest ② 孤儿扫描的归属判断 |
| `candidate_id` | 可空 | ① 同一实验多候选时按候选过滤 ② UI 候选列 ③ 复现时定位「哪个候选的产物」 |
| `path` | 必填 | ① 定位字节（FILE 类相对工作区 / `storage_uri`）② 同实验内去重（同 path 同 hash 不重复登记）③ 清理归因（哪个 path 没清掉）。ACTION 类填动作语义键（如 `deploy/<target>`） |
| `hash` | FILE 类必填非空（sha256 小写 hex，64 字符）；ACTION 类允许空 | ① A2 的复核 ② 事故 C：判断「还是不是当初那份」 ③ 同一制品跨实验复用识别。**按 kind 分流，不引入 `form` 枚举** |
| `size` | FILE 类必填 `>= 0`（空文件是 0，合法）；ACTION 类恒 0 | ① UI 大小列 ② 存储占用归因。ACTION 类 UI 显示 `—` 而非 `0 B`（否则读者以为「有个 0 字节文件」） |
| `status` | 必填 `OK` / `FAILED` / `SKIPPED`（三值均有生产者：`BuildOutput.Skipped` / `DeployOutput.Skipped` / `SkippedReadiness` / 构建失败 / `CleanupFailed`） | ① 判断「复现材料是否完整」② UI 状态列 ③ A1/A3 断言 |
| `reason` | `status != OK` 时必填 | ① UI tooltip ② 排障：这份材料为何不存在 ③ 与既有文案同源（F7-4），不产生第二套词汇 |
| `refs` | `DEPLOY` / `CLEANUP` 可填，FILE 类为空数组 | ① 父子关系（F7-3）：`DEPLOY → BUILD`（回滚时知道部署了哪份二进制）、`CLEANUP → DEPLOY`（`CleanupFailed` 时归因到具体部署） ② 孤儿检测（无入边且无出边的 FILE entry = 回收候选，F7-11 的判据） |
| `created_at` | 必填 | ① 时序展示 ② 与 `ExecutionJob` 时间做交叉校验（同一 job 的两条记录时间差不得为负） |

**Manifest 本体**：`manifest_id` / `experiment_id` / `created_at` / `entries[]`，外加 `available` 与 `unavailable_reason`（存量实验用，F7-5）。

**刻意不做的**：不为 `kind` 之外再造一个「内容类型」字段（`artifact_index.Type` 是**内容类型** BINARY/METRICS，与「产生阶段」正交，复用会把两个维度压成一维）；不把 manifest 塞进 `DeployOutput`（那会让「制品」寄生在「某阶段的输出」上，回到现状）。

---

## 5. 接口建议

### F10

| 方法 + 路径 | 请求 / 响应要点 | 权限 | 消费者 |
|---|---|---|---|
| `GET /api/v1/workers`（扩展现有） | 响应 `workers[]` 增 `isolation`：`{quarantined: bool, since: int64, released_at: int64, released_by: string, reason: string, job_id: string, auto_release_at: int64}`；`auto_release_at` 由 `since + 生效超时` 算出（关闭时为 0） | 已有读权限 | Worker 池页面隔离列 |
| `GET /api/v1/workers/:worker_id/isolation` | 响应 `{records: [{job_id, experiment_id, candidate_id, since, rollback_attempted, rollback_succeeded, rollback_dirty, rollback_verified, rollback_error, released_at, released_by, release_reason}]}`；**此接口顺带执行自动解除的惰性写回**（F10-7），因此它是自动解除的唯一写入点 | 已有读权限 | 解除弹窗的证据列表；Worker 池历史 |
| `POST /api/v1/workers/:worker_id/isolation/release` | 请求 `{reason: string(必填, <=500), evidence_uri: string(可选)}`；响应 `{released_count: int, released_at: int64}`；已有 `released_at != 0` 的记录不重复计入；worker 未被隔离时返回 `409` + 「当前无未解除隔离」；写审计 `worker.isolation.release`（actor=当前用户，resource=workerID，detail 含 reason/evidence/released_count） | **org_admin**（或独立权限点 `worker:isolation:release`，见 §7-1） | Worker 池解除弹窗；审计日志页（零改动即出现） |

**为什么解除是 POST 一个动作、而不是 PATCH 一批记录**：解除的语义单位是 worker（§3），按记录 PATCH 会让调用方负责「把该 worker 的记录都找齐」，漏一条就静默半解除。

### F7

| 方法 + 路径 | 请求 / 响应要点 | 消费者 |
|---|---|---|
| `GET /api/v1/experiments/:experiment_id/manifest` | 响应 `{available: bool, unavailable_reason: string, manifest: {manifest_id, experiment_id, created_at, entries: [...]}}`；`available=false` 时 `manifest` 为 `null`（不返回空 entries） | 制品存储页 manifest 视图；实验详情「复现材料」区块 |
| `GET /api/v1/experiments/:experiment_id/manifest/export` | 返回 `application/json` 附件；内容同 manifest 接口 + `schema_version` | 复现材料导出（F7-10） |

内部写入入口（不作为 HTTP 暴露）：`ManifestWriter.Append(entry)` / `ManifestWriter.Finalize(experimentID)`，四个生产点共用；`Finalize` 负责补 `SKIPPED` 行（该阶段未执行时）。**不新增独立 router 前缀**，挂到已有 `/api/v1`。

---

## 6. UI 展示点

### F10

| 位置 | 内容 |
|---|---|
| 资源中心 → Worker 池（`web/src/pages/resources/WorkerPoolsPage.tsx`） | 新增「隔离」列：`正常` / `已隔离 · 起始 <since> · 已 <N>h`；行尾「解除隔离」按钮（无权限时禁用并提示）。页头横幅常驻显示当前自动解除配置，如「隔离将在 24 小时后自动解除（`RSI_ISOLATION_AUTO_RELEASE_TIMEOUT`）」，关闭时显示「自动解除已关闭：隔离需人工解除」 |
| 解除弹窗（同上页） | 上半：该 worker 的隔离证据列表（job_id / 实验 / 候选 / 起始时刻 / `rollback_error` / `dirty` 标记）。下半：**必填**「处置说明」+ 可选「证据引用（URL/日志路径）」。确认按钮文案写清后果：「解除后该实例将重新接受派发；历史结果的有效性评价不变」 |
| 治理 → 审计日志（`AuditLogsPage.tsx`） | 零改动即出现 `worker.isolation.release` 事件；人工解除 actor 是用户，自动解除 actor 是 `system-auto`。**不新建页面** |
| 优化 → 任务工作区（`TaskWorkspace.tsx`） | 当本次执行所在 worker 已被隔离，在结果区显示告警：「本次执行所在实例 `<id>` 已被隔离，结果不可用于有效评价」。消费 `isolation.quarantined`，避免人看着正常数字去用 |
| 刻意不做 | 不做「一键解除全部」；不做「解除并重跑」（重跑是任务层的另一次创建，混进来会让解除带上「重跑成功才算解除」的隐含条件） |

### F7

| 位置 | 内容 |
|---|---|
| 资源中心 → 制品存储（`ArtifactStoragePage.tsx`） | 顶部视图切换「平铺 / 按实验（manifest）」。manifest 视图按 `kind` 分四组（构建产物 / 配置快照 / 部署 / 清理），列：路径、hash 前 16 位、大小（ACTION 类显示 `—`）、状态、引用（`部署 → 构建 #xxxx`、`清理 → 部署 #yyyy`）。`status != OK` 的行显示 reason tooltip；孤儿 entry（无入边）标灰并在页脚汇总计数 |
| 优化 → 结果页 / 实验详情（`ResultsPage.tsx` / `ExperimentsPage.tsx`） | 实验详情加「复现材料」区块：四类 entry 计数 + 状态最差项 + 「导出清单」按钮；`available=false` 时显示「该实验产生于 manifest 统一之前，无完整清单」 |
| 刻意不做 | 不做制品删除入口（回收是 P2，且要先有「可识别」） |

---

## 7. 待确认问题

1. **解除权限给谁？** 建议**只给 org_admin**（或独立权限点 `worker:isolation:release`）。备选：允许 project_owner 解除「自己项目任务所在 worker」—— 但 worker 是**跨项目共享资源**，按项目分权等于允许 A 项目替 B 项目放行一个可能还脏的实例。这条影响 RBAC 与审计责任归属，需要拍板。
2. **默认超时值 24h 是否符合你们的运维节奏？** 这个值等价于「人工介入窗口」。若实际是一周才巡检一次，24h 等于把人工路径变成摆设（基本全自动）；若是每班次巡检，24h 太长。需要你按真实值班频率定。
3. **自动解除默认开启还是默认关闭？** 我倾向**默认开启 24h**（当前「永久隔离」是明确缺陷，默认开启是修缺陷）；但纯安全视角可以默认关闭（一切解除必须人工）。这是安全 vs 可用的真实取舍，需要你拍。
4. **manifest 的存储形态？** 方案甲：落成 `artifact_index` 一条 `Type=MANIFEST` 记录 + JSON 文件本体（改动小、沿用现有写穿与 Hydrate，但只能按实验查）。方案乙：新建 `artifact_manifests` + `manifest_entries` 两张表（可 SQL 聚合、可按 hash 反查跨实验复用与孤儿，直接支撑 F7 目标 G3 与 F7-11，但多两张表 + 迁移 + 双写一致性）。**我倾向乙**，因为 F7 的 G3 靠 JSON 文件做不出来；但这是一次量级差异，需要你选。
5. **配置快照按实验拍一次的 IO 成本可以接受吗？** 现在 config snapshot 是**任务级**（engine 执行前的初始配置，只进 task 级 replay artifact）。F7-7 要求 per-experiment，等于每个候选多一次快照落盘。若单候选快照达 MB 级、候选上千，会明显增加存储与耗时 —— 需要确认是「每实验拍」还是「候选首次物化时拍一次并复用」。
