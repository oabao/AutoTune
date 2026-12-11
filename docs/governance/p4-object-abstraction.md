# P4 优化对象引用

依据为 [平台定位 §7.5、§10.7](../architecture/platform-positioning.md) 和[全局计划 §2](../development/global-development-plan.md)。状态为 🟡 进行中。本文记录本轮源码设计与待验收判据。

## 对象身份

`internal/model.ObjectRef{Kind, ID string}` 用两个字段共同标识一个优化对象。JSON 例为 `{"kind":"program","id":"demo"}`。`Program.ObjectRef()` 提供程序的对象身份。程序目录继续管理接入、版本、配置和生命周期。model 包提供共享值类型，控制面、协议和 benchmark 可以引用这个类型，无需通过额外的 Object 主表取得身份。P5 的知识、P6 的契约可以据此关联对象。

数据层允许记录有合法 kind 和 ID 的引用。集合用 `model.ObjectRefs` 表示，RunSpec 保留顺序，序列化时拒绝重复引用。程序是当前唯一可以提交执行的 kind。旧匿名 benchmark 数据允许缺少归属，仍在原结果列表可见。对象分组视图仅纳入可归属的观测。

## 六类引用的生产与消费

下表行号为本次工作树视图，Go 源文件路径相对于 `internal/`。三张资源表的“对象列”均指 `object_kind`、`object_id`，另保留已有 `program_id` 列与索引。

| 引用 | Go 字段与 JSON | DB | 生产者 | 消费者 | 兼容 |
|---|---|---|---|---|---|
| Workload | `model.Workload.Object ObjectRef`、`benchmark.Workload.Object *ObjectRef`，均为 `object` | workloads 对象列 | `controlplane/service.go:51` 保存资源归属，`controlplane/runner.go:598` 将目标放入运行负载 | `controlplane/persist.go:64` 检查已有负载，`benchmark/benchmark.go:128` 对照本次目标 | 旧资源按 program_id 入库，旧运行负载可继承本次执行身份 |
| Goal | `model.OptimizationGoal.Object ObjectRef`、`controlplane.Goal.Object`、`optimizer.Goal.Object *ObjectRef`，均为 `object` | optimization_goals 对象列 | `controlplane/service.go:69`、`controlplane/persist.go:89`，`controlplane/dto.go:528` 转为优化目标 | `optimizer/engine.go:539`、`agent/agent.go:297` 在发现参数、调用模型前核对 | 旧目标从任务绑定补齐，目标检查点哈希与评价配置标识继续按原评分字段生成 |
| Task | `model.OptimizationTask.Object ObjectRef`、`controlplane.Task.Object *ObjectRef` 对应 `object`；`CreateTaskRequest.Objects ObjectRefs` 对应 `objects` | optimization_tasks 对象列 | `controlplane/runner.go:286` 生成内存 DTO，`controlplane/persist.go:96` 落库 | `controlplane/service.go:118` 对照 goal 与 workload，`controlplane/persist.go:581` 恢复历史，`controlplane/runner.go:1113` 重跑 | 历史 DTO 保留资源行原始 program_id；重跑、续跑以逻辑身份定位注册项 |
| RunSpec | `benchmark.RunSpec.Objects model.ObjectRefs`、`worker.JobSpec.Objects model.ObjectRefs` 对应 `objects` | 无独立对象集合列；集合经 JSON 传输 | `controlplane/runner.go:592` 生成运行输入，`worker/job.go:153` 装配作业 | `benchmark/object.go:13` 在执行前绑定，`worker/job.go:251` 检查入队和执行对象 | 单个程序保留 program_id；多对象集合的 program_id 为空；旧 JSON 的标量读为一个程序引用 |
| BenchmarkResult | `benchmark.BenchmarkResult.Object *model.ObjectRef` 对应 `object`；`ObjectResults` 通过 `object`、`results` 归集实验 | 无独立结果表迁移；沿用结果 JSON | `benchmark/benchmark.go:133`、`benchmark/serve_benchmark.go:326` 生成 once、serve 结果 | `worker/dispatcher.go:266` 验证租约对象，`benchmark/object.go:232` 分组，`controlplane/worker_handler.go:209` 输出 | 旧 program_id 可还原对象；旧 worker 的匿名回包可用独立租约补齐 |
| 指标聚合 | `benchmark.MetricSamples` 为 `map[model.ObjectRef]map[string][]float64`，每个对象的结果保留 `metrics` | 运行内存；统计随结果 JSON 传递 | `benchmark/benchmark.go:206` 按轮采样，`benchmark/serve_benchmark.go:613` 按窗口采样 | `benchmark/object.go:211` 按对象、指标调用 computeStats；`benchmark/benchmark.go:212` 与 `benchmark/serve_benchmark.go:623` 取当前对象的统计 | 保留原始样本、均值、中位数、总体标准差及矩阵方差传播口径；不同候选的结果分开保存 |

## 多对象数据与单对象执行

任务入口、作业装配、单条及批量入队、Worker、Optimizer、Agent、once/serve 入口统一使用单对象执行约束。两个对象的拒绝原因为 `execution supports exactly one object, got 2 objects`。批次中的每个作业先完成绑定检查，包含多目标的作业不能造成部分入队。每个作业单独绑定同一集合中的一个程序时，可以独立提交；调用方提交单条多对象作业时，平台不拆单。serve 在网络准备及启动目标前检查，Worker 在解析适配器前检查。旧低层调用若只传标量且上下文与标签不同，以实际执行上下文归属结果。显式对象必须与上下文、负载及目标一致。

统计以 `(kind, id, metric)` 为键。同一个 ID 出现在不同 kind 时，各自计算采样统计。HTTP 分组视图保留各实验的候选、正确性和统计信息，按输入中对象首次出现的顺序返回。

## P3 的签名目标

`CandidateChange.target_program_ids` 是协议中目标身份的唯一存储。生产者写入已冻结的执行程序；`adapter/candidate_change.go:59` 将规范化的 ID 集合投影为程序引用。`Validate` 对照独立的执行目标。JobSpec 的显式目标不能由候选载荷覆盖。G3 基于原标量复核 P2 摘要，Worker 再检查类型化引用。八项信封、规范 JSON、指纹输入和 worker 能力协商沿用 P3 格式，无需迁移已签名信封。目标不一致的诊断包含实际的去重目标数。ForbiddenTarget 继续约束候选修改的写目标。

## DB、HTTP 与前端兼容

- `store.Migrate` 在同一事务内扩列、回填并安装写入触发器。工作台键 x 对应数据库行 prg_x。按默认组织、项目、属于该程序的确定性版本 pvr_x 识别历史工作台行，将注册键记入 `programs.registry_key`。普通程序保留完整主键，包括开头的 prg_。只有旧工作台构建配置、尚无版本的行待首次显式注册时绑定。表达式唯一索引限制逻辑 ID 冲突。
- 三张资源表从程序目录回填。旧写入者只写 program_id 时触发器补齐对象列；只写程序对象时触发器反查资源行；不一致的双写失败。资源 API 的 program_id 仍指数据库资源行，工作台执行 API 的 program_id 指注册键。查历史任务时两者可以不同。
- 资源 API 的 POST workloads、goals、tasks 接受 program_id、object 或单元素 objects；工作台 POST optimization/tasks 接受旧 program_id 或 objects；GET 任务的新增 object 可由旧客户端忽略。工作台创建成功仍返回 202、task_id 和 warnings。多目标或显式身份冲突返回 400。资源请求缺少所有目标时，Gin 对 ProgramID 报 required_without_all。工作台缺少目标报 task requires program_id or exactly one object。
- JobSpec 增加 objects；ServeRunSpec 平铺传输原选项，并可带 workload_object。GET /api/v1/jobs 及 worker 的 jobs 列表支持 group_by=object，额外返回 results_by_object。默认仍返回原 jobs 列表。
- 前端 `web/src/api/types.ts` 声明类型，`web/src/pages/optimization/taskObject.ts` 从单选结果构造同值的新旧字段。任务列表显示程序名，其次为逻辑对象 ID，再回退到旧 program_id。页面接线见 `web/src/pages/optimization/TasksPage.tsx:125`、`:250`。

## 交付状态与验收结果

施工目录为 `/home/ubuntu/zmb/x/x1/xx/xx1/rsi-platform-p4`；任务给定基座为 dfac952。后端、前端、迁移与测试源码已交付。本机验收对象 `bb4d520`（实现 `a7f5489` + 测试补钉 `cf71e34`/`a3159e6`/`bb4d520`），批次基座 `f49c2a9`。

| 判据 | 测试入口（路径相对仓库根） | 验收结果 |
|---|---|---|
| 工作负载、目标、任务的字段与 JSON 往返 | internal/model/object_test.go、internal/benchmark/object_test.go、internal/optimizer/object_test.go | ✅ `TestObjectReferences`、`TestObjectRunSpec`、`TestOptimizerGoalObjectJSON`、`TestBenchmarkWorkloadObjectJSON` 全 PASS |
| 旧库三表回填、重复迁移、老写入者、类型化写入、冲突 | internal/store/object_migration_test.go，在隔离 PostgreSQL schema 内从旧列结构迁移 | ✅ `TestObjectMigrationFromProgramRows` 9 子例 PASS；真实 dev 库三表空对象 0 行、触发器 3 表就位 |
| 工作台历史、资源 HTTP、重建执行身份、外部负载 | internal/controlplane/object_test.go | ✅ `TestWorkbenchObjectSurvivesPersistence`、`TestTaskObjectAdmission`、`TestResourceTaskRejectsTwoObjectsHTTP`、两个 Workbench 拒绝用例 PASS |
| RunSpec 集合与旧 JSON、once/serve 拒绝、结果兼容和分组、单对象统计、多对象同名指标 | internal/benchmark/object_test.go | ✅ `TestRunSpecWireProjection` 9 子例、`TestObjectRunSpec` 8 子例、`TestMetricSamplesByObject`、`TestMetricGroupsIncludeObjectKind`、`TestGroupMeasuredResults` PASS |
| 多对象装配、入队与批次原子性、Worker 解析前拒绝、Optimizer/Agent 执行前拒绝 | internal/controlplane/object_test.go、internal/worker/object_test.go、internal/optimizer/object_test.go、internal/agent/object_test.go | ✅ `TestJobAssemblyRejectsMultiObject`、`TestWorkerObjectBoundary` 6 子例、`TestServeObjectsCheckedBeforeStart`、`TestAgentObjectAdmission` PASS |
| P3 投影、独立目标与 G3 摘要、回放快照与 jobs 分组 HTTP | internal/adapter/object_test.go、internal/worker/object_test.go、internal/replay/object_test.go、internal/controlplane/object_test.go | ✅ `TestCandidateTargetObjectProjection`、`TestJobCandidateCannotReplaceDeclaredObject`、`TestCaptureDetachesObjectReferences`、`TestJobResultsByObjectHTTP` PASS |
| 页面双写、历史显示与旧响应回退 | web/tests/taskObject.test.ts，入口 test:task-object | ✅ 4/4 PASS；`npm run build` exit 0；Chrome 有头实测请求体同时含 `program_id` 与 `objects` |

以上为人工验收入口。本机已完成 Go 构建、格式、vet、P1–P3 定向回归、P4 单元及集成、前端构建与测试、独立 worktree 20 项可编译变异正反对照；全量回归的 2 组失败均在基座 `f49c2a9` 逐字复现（既有 flake / controlplanewiring 既有缺陷）。原始回执与逐项变异见 `docs/governance/p4-acceptance-report.md`。仓库仍无 CI，**未安排周期执行者**；本批为人工执行。

## 范围

系统级任务调度、长周期实验、训练作业、C0 候选 DSL、P5 知识库和 P6 分层契约均在本阶段之外。决策请求为无。
