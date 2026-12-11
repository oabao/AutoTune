# P4 验收报告 —— 优化对象抽象（全链路六类引用）

- 日期：2026-12-11
- 验收对象：`bb4d520`（P4 实现 `a7f5489` + 三个测试补钉 `cf71e34`/`a3159e6`/`bb4d520`；批次基座 `f49c2a9` = P3 合并后的 main）
- 设计文档：`docs/governance/p4-object-abstraction.md`
- 环境：`go version go1.22.5 darwin/arm64`，`CGO_ENABLED=0`，`/Users/zmb/rsi-toolchain/go/bin/go`；测试 `-p 1 -count=1`；P6 闭端口自跳过（`PULSAR_ADMIN_URL=http://127.0.0.1:1`、`STARROCKS_DSN=root@tcp(127.0.0.1:1)/`）

## 0. 结项四问

### ① 后端是否开发完成？

✅ 完成。改动 47 文件（37 个 Go 文件，+1806/−109）：

- **对象身份**：`model.ObjectRef{Kind,ID}`、`ProgramKind`、`ObjectRefs`、`ExecutionProgram`（`internal/model/object.go:11`、`:51`）；`Program.ObjectRef()` 优先注册键（`internal/model/object.go:32`）。
- **六类引用**：
  - Workload/Goal/Task：`internal/model/model.go` 三处 `Object` 字段 + 构造函数填充；三表 `object_kind`/`object_id`。
  - RunSpec：`Objects model.ObjectRefs` + `BindExecution`（`internal/benchmark/object.go:13`）、旧标量/新集合互投影（`project`，同文件 `:71`）。
  - BenchmarkResult：`Object *model.ObjectRef` + `ObjectResults`/`GroupResults`（`internal/benchmark/object.go:187`、`:232`）。
  - 指标聚合：`MetricSamples map[model.ObjectRef]map[string][]float64`（同文件 `:202`）。
- **单对象执行边界**：任务入口（`internal/controlplane/object.go:13`）、作业装配、`Dispatcher.Enqueue`/`EnqueueBatch`、Worker 执行前（`internal/worker/executor.go:192`、`internal/worker/job.go:251`）、Optimizer/Agent、once/serve 入口统一用 `ExecutionProgram` 拒绝 2 个及以上对象。
- **DB 迁移**：`store.Migrate` 单事务扩列 + 回填 + 写触发器（`internal/store/db.go:77`、`internal/store/object_migration.go:13`）；`BindRegistryKey`（同文件 `:79`）。
- **P3 对齐**：`CandidateChange.TargetObjects()` 投影为 `model.ObjectRefs`（`internal/adapter/candidate_change.go:59`），`Validate` 继续对照执行目标。

原始回执：

```text
CGO_ENABLED=0 go build ./...   → BUILD_EXIT=0
CGO_ENABLED=0 go vet ./...     → VET_EXIT=0
gofmt -l <批次 37 个 .go 文件>  → GOFMT_EXIT=0（0 行输出）
```

### ② 前端是否开发完成？

✅ 完成（本任务有前端改动）：

- `web/src/api/types.ts`：`ObjectRef`、`Goal.object`、`OptimizationTask.object`、`CreateTaskRequest` 的 `program_id | objects` 联合类型。
- `web/src/pages/optimization/taskObject.ts`：`programTarget` 双写、`taskObjectLabel` 显示回退。
- `web/src/pages/optimization/TasksPage.tsx:125` 程序列使用 `taskObjectLabel`；`:250` 创建任务使用 `programTarget(program.id)`。
- 测试：`web/tests/taskObject.test.ts`（4 例）、`web/package.json` 新增 `test:task-object`。

原始回执：

```text
npm run test:task-object        → tests 4 / pass 4 / fail 0
npm run test:evolution-admission→ [SUMMARY] RUN=14 PASS=14 FAIL=0
npm run build                   → exit 0（tsc -b && vite build，✓ built in 3.68s）
```

**Chrome 有头真机（真实后端，非拦截伪造）**：`scripts/dev-server.sh` 启动 `:8088` 后，同一浏览器 context 登录 `admin/admin123` → 任务页；再打开「新建优化任务」选 Go 示例程序，**拦截并中止** `POST /api/v1/optimization/tasks` 仅取证，不创建任务：

```text
after_login_url=http://127.0.0.1:8088/
task_rows[0]=[task_dc9325…, Python 示例程序（求和负载）, cpu_seconds + memory_bytes, FAILED, …]
has_program_names=true  has_object_kind_leak=false
capture={"program_id":"go-demo","objects":[{"kind":"program","id":"go-demo"}], …}
capture_ok=true
```

产物：`/tmp/p4-chrome-tasks.png`、`/tmp/p4-chrome-drawer.png`、`/tmp/p4-chrome-tasks.innerText.txt`、`/tmp/p4-chrome.out`。

### ③ 对外契约是否变了？

⚠️ 已变，但全部为**加字段/加可选查询**，旧请求与旧客户端仍可用：

| 契约 | 变化 | 旧客户端行为 |
|---|---|---|
| `model.Workload`/`OptimizationGoal`/`OptimizationTask` JSON | 新增 `object`；保留 `program_id` | 忽略未知字段；旧行由迁移回填 |
| `controlplane.Task`/`Goal` JSON | 新增 `object,omitempty` | 同上 |
| `CreateTaskRequest` JSON | 新增 `objects`；`program_id` 仍接受 | 旧请求走原标量路径 |
| 资源 API `POST /workloads`、`/goals`、`/tasks` | 接受 `object` 或单元素 `objects`；多目标/身份冲突返回 400 | 旧 `program_id` 必填语义不变；缺目标时 Gin 报 `required_without_all` |
| `worker.JobSpec` JSON | 新增 `objects`（无 omitempty，旧作业为 `null`） | 旧 worker 标准解码，忽略未知字段（P2 R4 已核实） |
| `benchmark.RunSpec`/`ServeRunSpec` JSON | 新增 `objects`；serve 平铺并加 `workload_object,omitempty` | 旧 JSON 无 `objects` 时读为一个程序引用 |
| `BenchmarkResult` JSON | 新增 `object,omitempty` | 旧 `program_id` 结果可还原对象 |
| `GET /api/v1/jobs`（含 worker jobs） | 可选 `group_by=object` 时新增 `results_by_object` | 默认响应不变 |

未变：HTTP 状态码语义（400 仅多目标/冲突时新增）、任务创建成功仍 202、P3 的 `target_program_ids` 线格式与指纹输入。

### ④ 每条验收判据的结果

| # | 判据（设计文档 §交付状态） | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | 工作负载、目标、任务的字段与 JSON 往返 | ✅ | `TestObjectReferences`（workload/goal/task 3 子例）、`TestObjectRunSpec`（8 子例）、`TestOptimizerGoalObjectJSON`、`TestBenchmarkWorkloadObjectJSON` PASS |
| 2 | 旧库三表回填、重复迁移、老写入者、类型化写入、冲突 | ✅ | `TestObjectMigrationFromProgramRows` 9 子例 PASS（`Migrate` 调两次；隔离 PostgreSQL schema 从旧列结构迁移）；真实 dev 库另见 §3 |
| 3 | 工作台历史、资源 HTTP、重建执行身份、外部负载 | ✅ | `TestWorkbenchObjectSurvivesPersistence`、`TestTaskObjectAdmission`、`TestResourceTaskRejectsTwoObjectsHTTP`、`TestWorkbenchRejectsForeignDefaultWorkload`、`TestWorkbenchRejectsRegisteredKeyOwnedByResource` PASS |
| 4 | RunSpec 集合与旧 JSON、once/serve 拒绝、结果兼容和分组、单对象统计、多对象同名指标 | ✅ | `TestRunSpecWireProjection` 9 子例、`TestObjectRunSpec`、`TestMetricSamplesByObject`、`TestMetricGroupsIncludeObjectKind`、`TestGroupMeasuredResults`（含匿名旧结果）PASS |
| 5 | 多对象装配、入队与批次原子性、Worker 解析前拒绝、Optimizer/Agent 执行前拒绝 | ✅ | `TestJobAssemblyRejectsMultiObject`、`TestWorkerObjectBoundary` 6 子例、`TestServeObjectsCheckedBeforeStart`、`TestAgentObjectAdmission` 2 子例 PASS |
| 6 | P3 投影、独立目标与 G3 摘要、回放快照与 jobs 分组 HTTP | ✅ | `TestCandidateTargetObjectProjection`、`TestJobCandidateCannotReplaceDeclaredObject`、`TestWorkerObjectBoundary/typed_target_must_match_signed_payload`、`TestCaptureDetachesObjectReferences`、`TestJobResultsByObjectHTTP` PASS |
| 7 | 页面双写、历史显示与旧响应回退 | ✅ | `test:task-object` 4/4 PASS；Chrome 请求载荷 `program_id+objects` 实测；构建 exit 0 |

P4 定点 verbose 汇总：`-run 'Object|CannotReplaceDeclaredObject'` → **56 RUN / 56 PASS / 0 FAIL**（含 2 条名字中含 `Objective` 的既有 Pareto 用例，一并复跑）。构造性空集大小写、资源 HTTP 400 等用例在包级全量运行中亦为绿。

## 1. 变异验证（独立 worktree，20 项）

在 `/Users/zmb/study/rsip-p4-mut`（detach `bb4d520`）逐项单点变异；每项先 `go build ./...` 确认变异体可编译，再跑定向测试，随后 `git restore` 并确认 `git status --porcelain` 为空（`RESTORED_DIRTY=''`）。**20/20 变异体 BUILD_EXIT=0、TEST_RC=1**；未变异基线 9 包同组测试全绿（`/tmp/p4-base-object-tests.log`）。

| 变异 | 改动点 | 变红用例 |
|---|---|---|
| `MUT_obj_len` | `ExecutionProgram` 的 `len != 1` 守卫放行 2 个 | `TestObjectRunSpec/once_refuses_before_adapter`、`TestServeObjectsCheckedBeforeStart`、`TestTaskObjectAdmission/multi_rejected_before_registry`、`TestWorkerObjectBoundary/{batch,direct,multi}`、`TestAgentObjectAdmission`（5 包） |
| `MUT_obj_kind` | 去掉 `Kind != program` 检查 | `TestTaskObjectAdmission/unknown_kind` |
| `MUT_obj_legacy_conflict` | 去掉 `legacy != ref.ID` 检查 | `TestObjectRunSpec/legacy_program_conflict` |
| `MUT_bind_ctx` | 去掉显式对象 vs 适配器上下文核对 | `TestObjectRunSpec/typed_object_conflicts_with_context` |
| `MUT_controlplane_goal` | 去掉任务 goal 对象一致性检查 | `TestTaskObjectAdmission/goal_mismatch` |
| `MUT_metric_kind` | 指标分组键丢弃 `Kind` | `TestMetricGroupsIncludeObjectKind`（`TestMetricSamplesByObject` 仍绿，作同批对照） |
| `MUT_group_results` | 所有观测归入同一对象组 | `TestGroupMeasuredResults`、`TestJobResultsByObjectHTTP` |
| `MUT_group_anonymous` | 去掉匿名旧结果的跳过分支 | `TestGroupMeasuredResults/anonymous_legacy_result_stays_ungrouped` |
| `MUT_result_lease` | 去掉结果对象与租约对象核对 | `TestRunSpecWireProjection/result_for_a_different_lease` |
| `MUT_migration_backfill` | 三表对象列回填 WHERE 置假 | `workload_backfill`/`goal_backfill`/`task_backfill`/`ordinary_id_is_opaque` 等 |
| `MUT_migration_trigger` | 写入触发器 `WHEN (false)` | `legacy_writer_after_migration`、`object_only_write_restores_foreign_key`、`reject_conflicting_projection` |
| `MUT_replay_clone` | `ObjectRef.Clone` 返回原指针 | `TestCaptureDetachesObjectReferences` |
| `MUT_target_objects` | P3 `TargetObjects` 返回 nil | `TestCandidateTargetObjectProjection`、`TestCandidateChangeValidatesSources/two_targets` |
| `MUT_candidate_target_check` | 去掉 `Validate` 的目标集合核对 | `TestCandidateChangeValidatesSources/{two_targets,empty_target}` |
| `MUT_worker_early_guard` | 去掉 Worker 解析适配器前的多对象守卫 | `TestWorkerObjectBoundary/incomplete_job_checks_objects_first` |
| `MUT_runspec_hydrate` | 去掉旧 `program_id` → 集合的水合 | `TestRunSpecWireProjection/{old_wire_hydrates_set,serve_options_stay_on_wire}` |
| `MUT_result_hydrate` | 去掉旧结果的 `program_id` → 对象水合 | `TestObjectRunSpec/legacy_result`、`TestRunSpecWireProjection/result_for_a_different_lease` |
| `MUT_registry_backfill` | 跳过 `programs.registry_key` 回填 | `workload/goal/task_backfill`、`legacy_writer_after_migration` 等 |
| `MUT_registry_binding` | 去掉 `BindRegistryKey` 的 RowsAffected 守卫 | `registry_binding_cannot_reassign_ordinary_program` |
| `MUT_program_objectref` | `Program.ObjectRef()` 不优先注册键 | `TestWorkbenchObjectSurvivesPersistence` |

结论：六类引用、单对象执行、旧数据兼容、迁移回填/触发器、P3 投影均有**承重**断言；每个变异体均可编译，未变异基线绿，满足「删掉它就红」。

**验收期间补钉的两处覆盖缺口**（施工方测试未覆盖，均已加入并通过上述变异）：

- 显式对象与 `adapter.Context` 执行身份不一致的拒绝（`cf71e34`）。
- 不完整/未签名作业仍优先报多对象错误（`a3159e6`）。
- 匿名旧结果不进入对象分组（`bb4d520`）。

## 2. 回归

### 定向包（全绿，验收对象 `bb4d520`）

```text
go test -p 1 -count=1 ./internal/model ./internal/benchmark ./internal/optimizer \
  ./internal/controlplane ./internal/worker ./internal/agent ./internal/replay \
  ./internal/store ./internal/adapter ./tests
→ RC=0，10 包全部 ok（/tmp/p4-targeted-final.log）
```

### 全量 `./internal/... ./cmd/... ./tests/...`

`RC=1`；47 包 ok，2 组失败，**均在 P4 基座 `f49c2a9` 上逐字复现**（独立 worktree `/Users/zmb/study/rsip-p4-base`，并复制 `bin/go-demo` 以解除 skip）：

| 失败 | 复现证据 |
|---|---|
| `tests/agentwiring TestSourceOptimizationMetricsIndependentOfCandidatePollution` | 基座 `f49c2a9` 单跑同样失败、同样文案「未定位到热点函数…profile 未命中目标程序自身的代码」（`/tmp/p4-base-agentwiring.log`）；P3 验收报告已登记为既有 flake，P4 对 `tests/agentwiring` 无源码改动 |
| `tests/controlplanewiring TestEndToEndRealProgramWithRealAdapter` / `TestEndToEndThroughProductionAssembly` | 基座 `f49c2a9` 同样 `DECLARATION_INVALID: 冻结契约 Version/Hash 与契约正文不一致`，第二例同为下游「装配链路没跑出指标」（`/tmp/p4-base-controlplanewiring.log`）；与 P3 报告登记的 controlplanewiring 既有缺陷一致 |

⇒ P4 未引入新的回归失败。

## 3. 真实库迁移与运行证据

`scripts/dev-server.sh start` 在 dev 库（docker `rsi-postgres` / `rsi`）执行了真实 `store.Migrate`；服务就绪 `HTTP=200`，日志无 migration 错误。直查结果：

```text
3 张表 object_kind/object_id 均存在
3 张表均有 rsi_program_object 触发器（INSERT + UPDATE 两条）
workloads 空对象 kind 行 = 0 / 108
optimization_goals 空对象 kind 行 = 0 / 151
optimization_tasks 空对象 kind 行 = 0 / 77
programs.registry_key 非空 = 10 / 158（prg_go-demo→go-demo、prg_py-demo→py-demo）
optimization_tasks 按对象分布：program/go-demo 28、program/py-demo 14、program/js-demo 9 …
```

这说明回填不是测试库特例：真实存量行在同一事务迁移后全部获得 `program.object_id`，且未破坏旧 `program_id`。

## 4. 设计决策与遗留

- **对象身份 = (kind, id)**：`ObjectRef` 两字段共同作指标聚合键；`program_id` 是兼容投影，不是身份。
- **多对象数据、单对象执行**：集合可表达、可存储、可分租；执行入口统一拒绝 ≠1。系统级多对象调度属后续系统能力，不在 P4。
- **工作台注册键 vs 资源行主键**：资源 API 的 `program_id` 仍指数据库行（`prg_x`），工作台执行 API 的 `program_id` 指注册键（`x`）；历史任务两者可不同，`Task.executionProgram()` 用类型化对象解析执行身份。
- **P3 线格式不变**：`target_program_ids` 仍是签名目标唯一存储；`TargetObjects()` 只是读取投影，不回写、不改指纹。
- **遗留**：无新增功能遗留；多对象调度、P5 知识库、P6 契约治理均为计划内后续任务。**执行者**：本批全部验证为人工执行，仓库仍无 CI（AGENTS 规则 6b），故不写「已验证（含执行者）」的自动兜底。

## 5. 结论

P4 的六类引用、三表迁移/回填/触发器、旧 JSON 与旧行兼容、单对象执行边界、结果与指标按对象归集、P3 目标投影均有原始回执与可编译变异证明；前端类型/页面/请求双写经单测、构建与真实 Chrome 验证。全量回归无 P4 新增失败。**P4 ✅ 完成（可合并）**。

## 6. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/p4-build.out`、`/tmp/p4-vet.out`、`/tmp/p4-gofmt.out` | build/vet/gofmt 回执 |
| `/tmp/p4-targeted-final.log`、`/tmp/p4-object-verbose.log` | 定向包与 P4 定点 verbose |
| `/tmp/p4-regression.log`、`/tmp/p4-base-agentwiring.log`、`/tmp/p4-base-controlplanewiring.log` | 全量回归与基座复现 |
| `/tmp/p4-mut-*.log`、`/tmp/p4-mut-summary.txt`、`/Users/zmb/study/p4_mutation_driver.py` | 20 项变异与基线对照 |
| `/tmp/p4-fe-task-object.log`、`/tmp/p4-fe-evolution.log`、`/tmp/p4-fe-build.log` | 前端测试与构建 |
| `/tmp/p4-chrome.out`、`/tmp/p4-chrome-tasks.png`、`/tmp/p4-chrome-drawer.png`、`/tmp/p4-chrome-tasks.innerText.txt` | Chrome 有头取证 |
| `/tmp/rsi-web.log` | dev 服务日志（迁移/启动） |
