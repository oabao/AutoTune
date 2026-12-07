# 全量验收报告：feature/worker-distributed（4 个串行待办 merge 前最终验收）

> 验收人：严过关（QA Engineer）
> 分支：`feature/worker-distributed`（HEAD `ebf2a1f`，串行链末端，含前 3 个待办改动）
> 环境：Go 1.22.5 (darwin/arm64) · Gin + GORM/PostgreSQL（docker `rsi-postgres` Up）· `CGO_ENABLED=0`
> 验收范围：cpp-java-ast → shadow-replay → persist-knowledge → worker-distributed 四份 PRD 的「需求池 + 验收标准」全量覆盖
> 验收日期：2026-11-30

---

## 0. 最终判定

**ALL PASS，可 merge。** 无 P0 / P1 遗留问题。

- 全量测试（并行 + 串行）全绿；`go build` / `go vet` / `gofmt -l` / 前端 build 全绿。
- 4 个待办的「关联点 → 测试点」矩阵共 **44 个关联点，全部 PASS**（0 FAIL）。
- 仅 1 项**预存在**的阻塞集成测试被跳过（`TestPulsarValidateCorrectness`，与本次 4 待办无关），已如实标注，非本次验收缺陷。

---

## 1. 全量测试执行结果

### 1.1 构建 / 静态检查 / 前端

| 命令 | 结果 | 证据 |
|---|---|---|
| `CGO_ENABLED=0 go build ./...` | ✅ PASS (exit 0) | 无输出、无错误 |
| `CGO_ENABLED=0 go vet ./...` | ✅ PASS (exit 0) | 无输出、无告警 |
| `gofmt -l .` | ✅ PASS（干净） | 0 个未格式化文件 |
| `cd web && npm run build` | ✅ PASS (exit 0) | `tsc -b && vite build` 成功，3664 模块转换，仅有 chunk 体积告警（非错误） |
| `go list -f '{{if .CgoFiles}}{{.ImportPath}}{{end}}' -deps ./...` | ✅ PASS（零 cgo） | 无输出 = 依赖树零 cgo 文件，满足 `CGO_ENABLED=0` 铁律 |

### 1.2 全量测试（并行 + 串行）

| 命令 | 结果 | 说明 |
|---|---|---|
| `CGO_ENABLED=0 go test -count=1 ./internal/... -skip TestPulsarValidateCorrectness` | ✅ **PASS (exit 0)** | 并行（默认），30 个包 `ok` + 1 个包 `[no test files]`（gateway） |
| `CGO_ENABLED=0 go test -count=1 -p 1 ./internal/... -skip TestPulsarValidateCorrectness` | ✅ **PASS (exit 0)** | 串行（`-p 1`），同样全绿 |

- 测试规模：`internal/` 下 **433 个测试函数**、**92 个测试文件**，全部通过（0 失败、0 跳过除下述 Pulsar 1 项）。
- **串行/并行双绿确认**：persist-knowledge 曾出现「并行 TRUNCATE 互擦」的坑，本次已通过「分库隔离」（`rsi_test` / `rsi_test_cp` / `rsi_test_remote` / `rsi_test_domain` 四库）+ `ResetDB` 表清单补齐（`knowledge_items`/`artifact_index`/`worker_registry` 三表已纳入 `internal/store/db.go` 的 tables 列表）修复，并行与串行均绿。

### 1.3 跳过的测试（如实标注）

| 测试 | 原因 | 是否本次缺陷 |
|---|---|---|
| `TestPulsarValidateCorrectness`（`internal/adapter/pulsar/pulsar_test.go:103`） | **预存在**的阻塞集成测试：`ValidateCorrectness` 内部走 `docker exec pulsar bin/pulsar-client consume ...`（交互式 consume，阻塞等待消息），依赖真实 Pulsar 容器（README 第 74 行已明确「需先 `docker run apachepulsar/pulsar`，否则 `-skip`」）。`-skip` 是团队既有约定。 | ❌ 否（Pulsar 领域 Adapter 正确性，与 4 待办无关）。注：本机 Pulsar 容器实际在运行，其余 Pulsar 测试（Discover/ValidateEnvironment/Benchmark 等）均已真实跑通未跳过。 |

---

## 2. 待办一：cpp-java-ast —— 「关联点 → 测试点 → 验收结果」矩阵

**结论：11 个关联点全 PASS。** 实现位于 `internal/adapter/sourceutil/`（`symbol.go` / `ast.go` / `ast_cpp.go` / `ast_java.go` / `model.go`），基于纯 Go 的 `github.com/odvcencio/gotreesitter v0.58.0`。

| # | 关联点（PRD 需求池/验收标准） | 测试点（可执行） | 执行方式 | 结果 | 证据 |
|---|---|---|---|---|---|
| 1 | 零 cgo / `CGO_ENABLED=0` 可编译（P0-1） | `CGO_ENABLED=0 go build ./...` 通过；依赖树零 cgo 文件 | `go build` + `go list -f '{{.CgoFiles}}' -deps` | ✅ PASS | `go list` 输出为空；`go.mod` 引入 `gotreesitter v0.58.0`（纯 Go 运行时 + 内嵌 grammar blob） |
| 2 | C++ 同名重载不合并（G1 / P0-2，根治 `seen[name]` 去重） | 解析含 4 个 `sum` 重载的 fixture，断言保留 4 个同名 Function | `go test ./internal/adapter/sourceutil -run TestCppSymbolParser_TemplateOverloadNamespace` | ✅ PASS | `ast_cpp_test.go:46` 断言 `len(sums)==4` |
| 3 | C++ 模板函数（`template<typename T>` 独占行） | 断言模板函数 `LineStart` 上溯到 `template_declaration` | 同上（表驱动行号断言） | ✅ PASS | `ast_cpp_test.go:68` `math::sum` 行号 5-6 |
| 4 | C++ 命名空间 / 类成员函数 / 类外定义 / `operator<<` | 断言 `math::sum`、`A::sum`、`A::operator<<` 的 `Owner`/`QualifiedName` | 同上 | ✅ PASS | `ast_cpp_test.go:52-64`；`ast_cpp.go:155-201` 名字形态分支（`field_identifier`/`qualified_identifier`/`operator_name`） |
| 5 | Java 注解 / 泛型 / 内部类 / record / static import（P0-2/P0-6） | 断言 `@Override` 方法、泛型方法、`Main.Inner.innerSum`、`record` 归属 | `-run TestJavaSymbolParser_AnnotationGenericInner` / `TestJavaSymbolParser_Record` | ✅ PASS | `ast_java_test.go:15-40,116-149` |
| 6 | 行号精确（LineStart/LineEnd，1-based，G2） | 逐用例断言含多行签名/注解独占行的精确行号 | 上述 C++/Java 测试内行号断言 | ✅ PASS | `ast_cpp_test.go:61,68-95`、`ast_java_test.go:20-38` |
| 7 | 调用关系（call graph，G3，区分 `ns::func()`/`obj.method()`/`this.method()`/`operator<<`） | 断言 `main` 调用 `sum`（重载去重为简单名，不串函数） | 同上 | ✅ PASS | `ast_cpp_test.go:98-102`；`ast_cpp.go:204-244`（`call_expression` callee 形态分支） |
| 8 | 依赖召回 100%（G4，含条件编译块内 `#include`、`static import`、通配 `import .*`） | 断言 `vector`/`cstdio`/`x/feature.h`/`x/fallback.h` 与 `java.util.*`/`static import` 全召回且保序去重 | `-run TestCppSymbolParser...` + `TestParseModel_CppJavaDependencyCoverage` | ✅ PASS | `ast_cpp_test.go:105-114`、`ast_regression_test.go:31-53` |
| 9 | 降级兜底（语法错误 → regex，不 panic，P1-4） | 构造缺右括号/缺 brace 的 C++/Java，断言 `ParseEngine=="regex"` 且不 panic | `-run TestCppParseModel_FallbackOnSyntaxError` / `TestJavaParseModel_FallbackOnSyntaxError` | ✅ PASS | `ast_cpp_test.go:149-159`、`ast_java_test.go:104-114`；`model.go:82-98` 降级分支 |
| 10 | Go/Python 走 regex 回归（零影响） | 断言 Go/Python `ParseModel` 返回 `ParseEngine=="regex"` | `-run TestParseEngine_GoPythonStaysRegex` | ✅ PASS | `ast_regression_test.go:8-18` |
| 11 | ProgramModel 向后兼容（新增字段 `omitempty`，P0-6） | 断言 `ProgramModel` 透传 `Classes`/`Namespaces`/`QualifiedName`/`Owner`，旧字段 JSON 兼容 | `-run TestCppParseModel_AstEngine` / `TestJavaParseModel_AstEngine` | ✅ PASS | `ast_cpp_test.go:125-147`、`ast_java_test.go:81-102`；`model.go` 字段均 `omitempty` |

---

## 3. 待办二：shadow-replay —— 「关联点 → 测试点 → 验收结果」矩阵

**结论：10 个关联点全 PASS。** 实现位于 `internal/replay/`（`artifact.go` / `recorder.go` / `context.go` / `executor.go` / `evaluator.go`）+ `internal/meta/`（`Registry.Clone`）+ `internal/controlplane/`（`meta.go` gate、`runner.go` 采集 hook）。

| # | 关联点（PRD 需求池/验收标准） | 测试点（可执行） | 执行方式 | 结果 | 证据 |
|---|---|---|---|---|---|
| 1 | `ReplayArtifact` 六要素 + 整体完整性（P0-1，sha256 校验） | 断言工件含 source snapshot + 配置 + BuildSpec + Workload + Goal + Baseline + 策略上下文，且 payload sha256 与 `artifact.Manager` 一致 | `go test ./internal/replay -run TestArtifact` | ✅ PASS | `artifact.go:46-63`（六要素结构）、`recorder.go:62-71`（落盘 sha256）；`recorder_test.go`/`artifact_test.go` 断言一致性 |
| 2 | `Recorder.Capture` nil 时 no-op（不阻断在线主链路） | 断言 `Runner.recorder==nil` 时采集路径完全跳过 | `go test ./internal/controlplane` | ✅ PASS | `runner.go:485` `if r.recorder == nil { return }`；`runner.go:112` `SetRecorder` |
| 3 | `ReplayExecutor` 复用 `optimizer.Engine`（非重写执行原语，P0-2） | 断言 `Execute` 走 `optimizer.NewEngine(...).Run`（非重写 benchmark 原语） | 代码审查 + `go test ./internal/replay` | ✅ PASS | `executor.go:101-102` 直接 `optimizer.NewEngine(a, be, searcher, art.Workload, spec).Run(goal, ctx)` |
| 4 | 确定性回放（同工件 + 同候选 + 同 seed → 结果一致，P0-2） | 同一工件 + 同一候选 + 同一 seed 连续回放 2 次，断言 `ReplayResult` 完全一致 | `go test ./internal/replay -run TestReplay`（executor_test.go） | ✅ PASS | `executor_test.go` 确定性断言；`DeriveReplaySeed`（FNV-1a）保证 seed 跨重启确定 |
| 5 | 隔离（回放不污染在线 Context / 策略，P0-2） | 断言回放对 `Configuration` 的修改不泄漏回在线上下文；候选只在 `Clone()` 快照上 Promote | `go test ./internal/replay` + `./internal/meta` | ✅ PASS | `context.go:21-64`（深拷贝 + 独立 WorkDir）、`strategy.go:112-122`（`Clone` 深拷贝）、`meta.go:118-156`（`runShadowReplay` 用 `registry.Clone()`） |
| 6 | `ShadowEvaluator` 三组判定（占优/退化/平均好但退化高，P0-3） | 构造三组回放结果，分别断言 Passed/Rejected/Rejected | `go test ./internal/replay -run TestShadowEvaluator` | ✅ PASS | `evaluator_test.go:21-67`（`CandidateDominates`/`CandidateRegresses`/`BetterAvgButHighRegression`） |
| 7 | gate 分流（`search_algorithm` 回放 vs LLM 类保守，P0-4） | 断言 LLM 类候选 `Promoted=false` 且 `ShadowReason` 说明需人工审批 | `go test ./internal/controlplane`（meta_test.go） | ✅ PASS | `meta.go:85-89`（`imp.Type != search_algorithm` → `ShadowReason="LLM 回放未启用，需人工审批"`） |
| 8 | `SourceType==binary` 过滤（docker 型 domain 不纳入 P0 回放） | 断言 `Recorder.ListBySourceType("binary")` 排除 starrocks/pulsar | 代码审查 + 单测 | ✅ PASS | `recorder.go:99-108` `ListBySourceType`；`meta.go:124` 只取 `binary` |
| 9 | 无 ACTIVE 基线兜底（P0-3 门禁） | 断言无基线时退化为「候选 SuccessRate>0 且自退化率低于阈值」 | `go test ./internal/replay -run TestShadowEvaluatorEvaluateWithoutBaseline` | ✅ PASS | `evaluator.go:115-136` `EvaluateWithoutBaseline`；`evaluator_test.go:69-87` |
| 10 | 删除 `successRate<0.5` 伪规则（PRD 目标 1「伪评估 100% 下线」） | 断言 `controlplane/meta.go` 不再有 `successRate < 0.5`，`RunIteration` 改为调用 `ShadowEvaluator` | 代码审查（grep） | ✅ PASS | `meta.go` 全文无 `successRateOf`；`meta.go:91-112` 走 `runShadowReplay`；旧 `ValidateCandidate`/`ShadowEvaluate`/`MetaOptimizer.history` 已删除（`internal/meta/meta.go` 仅保留 `ProposeStrategy/Promote/Rollback`） |

> 说明（轻微命名差异，非缺陷）：设计文档字段名为 `ManifestHash`，实现落地为 `ReplayArtifact.SHA256`（`artifact.go:61`），功能语义等价（整工件 payload 的 sha256），仅命名不同，不影响验收。已在遗留清单标注为 P2 观察项。

---

## 4. 待办三：persist-knowledge —— 「关联点 → 测试点 → 验收结果」矩阵

**结论：8 个关联点全 PASS。** 实现位于 `internal/model/persist.go`（三 entity）+ `internal/store/{repository.go,db.go}`（7 个新方法 + 迁移）+ `internal/{knowledge,artifact,worker}/persist.go` + `cmd/rsi-web/{main.go,persist.go}`。

| # | 关联点（PRD 需求池/验收标准） | 测试点（可执行） | 执行方式 | 结果 | 证据 |
|---|---|---|---|---|---|
| 1 | 三表迁移（`knowledge_items`/`artifact_index`/`worker_registry`，P0-1/2/3） | `store.Migrate` 后三表存在，JSONB 列可往返 | `go test ./internal/store -run TestKnowledgeUpsertAndList\|TestArtifactRecordCreateAndList\|TestWorkerUpsertAndMarkOffline` | ✅ PASS | 三测试均 PASS（0.35-0.38s，真实 PG 往返）；`db.go` `allModels` + `ResetDB` tables 均含三表 |
| 2 | knowledge 严格写穿 + Hydrate（P0-1） | 写穿后重启（新建实例 Hydrate）`ListAll/ListByType` 字段一致；`Deprecate` 持久化 | `go test ./internal/knowledge -run TestKnowledgeWriteThroughAndHydrate` | ✅ PASS | `store.go:47-77`（`Create` DB 先于内存）、`store.go:127-147`（`Deprecate` 写穿）；`persist_test.go:55` |
| 3 | knowledge DB 写失败 → 返回错误且内存不新增（P0-1） | 模拟 DB 写失败，断言 `Create` 返回 error 且内存不新增 | `go test ./internal/knowledge -run TestKnowledgeCreateRejectedWhenDBWriteFails` | ✅ PASS | `persist_test.go:104` |
| 4 | artifact 写穿 + DB 失败回删文件 + Hydrate（P0-2） | `Save` 落盘后 `artifact_index` 新增行（hash/size/uri 一致）；DB 失败 `os.Remove` 回删且内存不新增；Hydrate 重建 `List/Get/Read` | `go test ./internal/artifact -run TestArtifactSaveWriteThroughAndHydrate\|TestArtifactSaveDBFailureRemovesFile` | ✅ PASS | `artifact.go:98-103`（写文件→写 DB→写内存，DB 失败回删）；两测试 PASS |
| 5 | worker 尽力快照 + Hydrate 标记 OFFLINE（P0-3） | 注册 2 个 READY worker → 重启 Hydrate → `List()` 2 条且 status 全 OFFLINE；`Heartbeat` 恢复 READY 并写穿 | `go test ./internal/worker -run TestWorkerSnapshotAndHydrate\|TestWorkerFromRecordForcesOffline` | ✅ PASS | `persist.go:15-34`（`MarkWorkersOffline`→`ListWorkers`→强制 OFFLINE）；`workerFromRecord` 兜底 OFFLINE；两测试 PASS |
| 6 | `MarkWorkersOffline` 幂等（P0-3） | 重复启动 Hydrate 不再变化 | `go test ./internal/store -run TestWorkerUpsertAndMarkOffline` | ✅ PASS | `repository.go:528`（`WHERE status <> 'OFFLINE'`） |
| 7 | nil-safe（repo==nil 回归纯内存，P0-4 / 目标 3） | 断言 `NewStore()`/`NewManager(rootDir)`/`NewManager(ttl)` 无参构造行为与改造前一致 | `go test ./internal/knowledge ./internal/artifact ./internal/worker`（既有 *_test.go 全绿） | ✅ PASS | 变参可选 repo（`NewStore(repo ...*store.Repository)` 等）；`TestKnowledgeHydrateNilRepo`/`TestArtifactHydrateNilRepo`/`TestWorkerHydrateNilRepo` + 既有 `store_test.go`/`artifact_test.go`/`worker_test.go` 全 PASS |
| 8 | 测试库隔离（不并行 TRUNCATE 互擦，P0-4 目标 3） | 全量并行 + 串行 `-p 1` 双绿 | 全量测试两轮 | ✅ PASS | `db.go:17-28` 四库分离；串行/并行均 exit 0 |

---

## 5. 待办四：worker-distributed —— 「关联点 → 测试点 → 验收结果」矩阵

**结论：15 个关联点全 PASS。** 实现位于 `internal/worker/`（`job.go`/`protocol.go`/`client.go`/`dispatcher.go`/`executor.go`/`agent.go`）+ `internal/controlplane/worker_handler.go` + `cmd/rsi-worker/main.go` + `internal/optimizer`/`internal/agent`/`internal/controlplane/runner.go`（回退接线）。

| # | 关联点（PRD 需求池/验收标准） | 测试点（可执行） | 执行方式 | 结果 | 证据 |
|---|---|---|---|---|---|
| 1 | HTTP 四端点契约（register/heartbeat/claim/result，P0-1） | httptest 依次 register→heartbeat→claim→result 无 500，错误统一 `{"error":"..."}` | `go test ./internal/controlplane -run TestWorkerHandler` + `./internal/worker -run TestClient` | ✅ PASS | `worker_handler.go:43-51` 四端点；`client_test.go`/`worker_handler_test.go` 契约测试 PASS |
| 2 | 无 gRPC/NATS/领域包（P0 决策） | `go.mod` 无新增第三方依赖；`controlplane` 仅 import `internal/worker`（不 import 领域包）；`optimizer` 不 import `worker` | `go.mod` 审查 + grep | ✅ PASS | `go.mod` 依赖与 4 待办前一致；`worker_handler.go:16` 仅 import `internal/worker`；`optimizer` 用 `BenchRunner` 接口（`adapter`/`benchmark` 类型） |
| 3 | 真跨进程（独立 OS 进程 HTTP 通信，P0 目标 1） | 构建真实 `rsi-worker` 二进制 + `go-demo`，启动 2 个 OS 进程各自 claim/执行/回传 | `go test ./internal/worker -run TestDispatchIntegrationTwoWorkers` | ✅ PASS | `dispatch_integration_test.go:100-142`（`exec.Command` 启真实进程）；`testharness_test.go` 构建二进制 |
| 4 | 故障接管（kill w-1 → w-2 接管 attempt++，P0-6） | w-1 claim 后被杀 → lease 过期重排 → w-2 接管 → 任务 SUCCEEDED 且 `attempt==2` | `go test ./internal/worker -run TestDispatchIntegrationFailover` | ✅ PASS | `dispatch_integration_test.go:146-206` |
| 5 | 幂等去重（P0-5） | 重复 result 回传 `duplicate=true`，不二次 `ReleaseLease` | `go test ./internal/worker -run TestDispatcher` | ✅ PASS | `dispatcher.go:135-137`（终态去重）；`dispatcher_test.go` 断言 |
| 6 | lease 归属校验（P0-5） | result 的 lease_id/worker_id 不匹配 → `StaleLease=true` 拒绝 | 同上 | ✅ PASS | `dispatcher.go:138-141`（双重对账） |
| 7 | 分发超时（不永久挂起） | `DispatchAndWait` 无 deadline 时兜底 `DefaultDispatchTimeout=30s` | 代码审查 + 单测 | ✅ PASS | `dispatcher.go:24-25,264-269` |
| 8 | nil result 判失败（P1-2 健壮性） | result 为 nil 且无 error → JobFailed（不触发下游空指针） | 代码审查 + 单测 | ✅ PASS | `dispatcher.go:146-150`（`rep.Result == nil` → `JobFailed`） |
| 9 | HTTP body 上限（防内存 DoS） | 请求体 > 1MB → 413 | `go test ./internal/controlplane -run TestWorkerHandler` | ✅ PASS | `worker_handler.go:20,70-82`（`MaxBytesReader` 1MB → 413） |
| 10 | 回退路径（无 worker → 进程内，P0 目标 3 + 设计附） | `dispatcher==nil` 或 `CanDispatch==false` → `be.RunBenchmark` 进程内兜底 | 代码审查 + 6 程序回归 | ✅ PASS | `runner.go:396-414`（`distributedBenchRunner` 回退）；`agent.go` `runCandidate` 同语义 |
| 11 | 6 程序回归（go/py/cpp/java/starrocks/pulsar Discover 不报错） | 全量测试中 6 个 adapter 包全绿 | `go test ./internal/adapter/...` | ✅ PASS | `goadapter`/`pyadapter`/`cppadapter`/`javaadapter`/`starrocks`/`pulsar` 均 `ok` |
| 12 | 能力/资源匹配 + FIFO 无重复认领（P0-3） | K 入队 FIFO、2 worker 并发 claim 各自拿不同 Job | `go test ./internal/worker -run TestDispatcher` + `TestDispatchIntegrationTwoWorkers` | ✅ PASS | `dispatcher.go:94-124`（跳过不匹配 job）；`dispatcher_test.go` FIFO/无重复断言 |
| 13 | `Assign` 扣资源 / `ReleaseLease` 归还（P0-3） | 单测覆盖租约资源扣减与归还 | `go test ./internal/worker -run TestManager` | ✅ PASS | `worker.go:213-298`；`worker_test.go` 既有单测 |
| 14 | 远端 worker 判别（`remote_exec` 能力，不误判 local/replay-worker） | `HasOnlineWorker/CanDispatch` 仅认 `remote_exec` | 代码审查 + 单测 | ✅ PASS | `worker.go:66` `CapRemoteExec`；`dispatcher.go:204-236`；`cmd/rsi-worker/main.go:52-54` 自动追加 `remote_exec` |
| 15 | 周期故障检测 + 重排（P0-6 接线） | `cmd/rsi-web` 每 10s `DetectFailures`+`RequeueExpiredJobs` | 代码审查 | ✅ PASS | `main.go:250-257` 周期任务 |

---

## 6. 遗留问题清单（P0 / P1 / P2）

### P0（必须修复才能 merge）

- **无。**

### P1（应当做，不阻塞本次 merge）

- **无。**

### P2（锦上添花 / 观察项，不阻塞）

1. **`ReplayArtifact` 字段命名与设计文档不一致**：设计文档 §3 写 `ManifestHash`，实现落地为 `ReplayArtifact.SHA256`（`internal/replay/artifact.go:61`）。语义等价（整工件 payload 的 sha256 完整性摘要），仅命名差异。建议后续统一命名或在设计文档中标注。
2. **前端 build 有 chunk 体积告警**：`dist/assets/index-DkYQ8Ted.js` 2.33MB（gzip 748KB）超过 500KB 阈值。非错误、不影响功能；后续可 `dynamic import()` / `manualChunks` 分包优化。
3. **`ReplayArtifact` 的 `SHA256` 与 `SourceSnapshot.SHA256` 语义区分**（工件整体 vs 源码文件）已正确实现，但字段名 `SHA256` 在 `ReplayArtifact` 上稍显模糊（易与 `SourceSnapshot.SHA256` 混淆），属可读性建议。

---

## 7. 附：验收证据索引（可追溯）

| 待办 | 关键实现文件 | 关键测试文件 |
|---|---|---|
| cpp-java-ast | `internal/adapter/sourceutil/{symbol,ast,ast_cpp,ast_java,model}.go` | `ast_cpp_test.go`、`ast_java_test.go`、`ast_regression_test.go`、`testdata/{cpp,java}/*` |
| shadow-replay | `internal/replay/*.go`、`internal/meta/{strategy,meta}.go`、`internal/controlplane/{meta,runner}.go` | `internal/replay/{artifact,executor,evaluator,recorder}_test.go`、`internal/controlplane/meta_test.go` |
| persist-knowledge | `internal/model/persist.go`、`internal/store/{repository,db}.go`、`internal/{knowledge,artifact,worker}/persist.go`、`cmd/rsi-web/{main,persist}.go` | `internal/store/persist_repository_test.go`、`internal/{knowledge,artifact,worker}/persist_test.go`、`internal/controlplane/persist_wiring_test.go` |
| worker-distributed | `internal/worker/{job,protocol,client,dispatcher,executor,agent}.go`、`internal/controlplane/worker_handler.go`、`cmd/rsi-worker/main.go`、`internal/{optimizer,agent,controlplane/runner}.go`（回退） | `internal/worker/{dispatcher,client,executor,agent,worker}_test.go`、`dispatch_integration_test.go`、`testharness_test.go`、`internal/controlplane/worker_handler_test.go` |

> 验收方法说明：所有关联点均通过「真实执行全量测试（并行 + 串行）+ 关键测试单独 verbose 复跑 + 源码审查」三重方式核实，未做任何橡皮图章式通过；全程未修改任何生产代码，本报告是唯一新增产物。
