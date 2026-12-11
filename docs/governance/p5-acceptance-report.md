# P5 验收报告 —— 知识库扩展（先验六字段 + 真实消费点）

- 日期：2026-12-11
- 验收对象：`9733741`（P5 实现提交；批次基座 `4e1eb80` = P4 合并后的 main）
- 设计文档：`docs/governance/p5-knowledge-prior.md`
- 环境：`go version go1.22.5 darwin/arm64`，`CGO_ENABLED=0`，`/Users/zmb/rsi-toolchain/go/bin/go`；测试 `-p 1 -count=1`；P6 闭端口自跳过（`PULSAR_ADMIN_URL=http://127.0.0.1:1`、`STARROCKS_DSN=root@tcp(127.0.0.1:1)/`）

## 0. 结项四问

### ① 后端是否开发完成？

✅ 完成。33 文件（23 修改 + 10 新增；+1451/−175）：

- **六字段**：`knowledge.Knowledge` 增加 `Source`、`Hypothesis`、`ExpectedDelta`、`Validity`；`Scope` 增加 `ProgramID`；`Evidence` 增加 `SourceTaskID`（`internal/knowledge/knowledge.go`、`internal/model/persist.go:11-47`）。字段语义与生产者/消费者见设计文档 §六字段。
- **来源可信度**：`EXPERIMENT` / `ADAPTER_IMPORT` / `MODEL_HYPOTHESIS` 三个真实来源；`sourceAllowsLevel` 在 `Knowledge.Validate` 写入时强制上限（`internal/knowledge/prior.go:40`、`internal/knowledge/knowledge.go:111`）。没有生产者的 `MODEL_WEB` 未定义（设计 §不做什么）。
- **已验证隔离**：`Store.VerifiedPriors(ctx)` 独立查询（`internal/knowledge/prior.go:120`）；`verified` 谓词要求 ACTIVE + EXPERIMENT + VALIDATED_PATTERN + K4 + 六字段完整 + 实验/制品证据 + 程序/语言/领域/运行时/版本/参数匹配（`internal/knowledge/prior.go:83`）。
- **适用与失效**：`PriorContext` 由 `optimizer.AnalyzeProgram` 的真实发现 + 搜索空间构造（`internal/optimizer/program.go:57`）；程序/版本/参数名精确匹配，未验证版本优先，缺参数/未知版本/冲突版本/非 ACTIVE 均排除。
- **真实消费点**：`agent.Run` 在发现参数后构造 `priorContext`（`internal/agent/agent.go:409`）；每轮 `propose` 读取 `VerifiedPriors` 并注入本地 Agent 与直连模型的候选生成上下文（`internal/agent/agent.go:1369`）。
- **生产端**：`ExtractKnowledge` 从实验结论生成六字段（`internal/knowledge/extractor.go:31-110`）；任务完成后先保存候选指标制品，再抽取知识（`internal/controlplane/runner.go:865-908`）；模型假设按 K2 留档（`internal/agent/knowledge.go`）；Adapter 静态知识在启动时按导入来源落库（`cmd/rsi-web/main.go:431`、`internal/knowledge/store.go:84`）。
- **持久化**：`knowledge_items` 新增 `source`/`hypothesis`/`expected_delta`/`validity` 四个可空列与 `scope.program_id`、`evidence.source_task_id`（JSONB）；写穿 upsert、Hydrate、重复导入保留废弃状态（`internal/store/repository.go:692-713`、`internal/knowledge/persist.go`）。旧行新增列为 NULL，来源为空 ⇒ 不进入已验证查询。

原始回执：

```text
CGO_ENABLED=0 go build ./...   → BUILD_EXIT=0
CGO_ENABLED=0 go vet ./...     → VET_EXIT=0
gofmt -l <P5 改动/新增 .go>    → GOFMT_EXIT=0（0 行输出）
```

### ② 前端是否开发完成？

✅ 完成（本任务有前端改动）：

- `web/src/api/types.ts`：`KnowledgeItem` 增加 `source`/`hypothesis`/`expected_delta`/`scope`/`evidence`/`validity` 可选字段。
- `web/src/pages/knowledge/priorDetails.ts`：来源标签、六字段与证据/版本/失效参数展示。
- `web/src/pages/knowledge/KnowledgeDetails.tsx`：展开行渲染。
- `PatternsPage`/`IssuesPage`/`HistoryPage`：来源列、展开详情；K4 不再用绿色徽标冒充「已验证」。
- `web/tests/knowledgePrior.test.ts` + `web/package.json` 的 `test:knowledge-prior` 入口。

原始回执：

```text
npm run test:knowledge-prior    → tests 2 / pass 2 / fail 0
npm run test:task-object        → pass 4 / fail 0
npm run test:evolution-admission→ [SUMMARY] RUN=14 PASS=14 FAIL=0
npm run build                   → exit 0（tsc -b && vite build）
```

**Chrome 有头真机（真实后端）**：重启 P5 服务后，登录 `admin/admin123` → `/knowledge/history`：

```text
headers = ["", "来源", "类型", "标题", "可信度", "时间"]
rows=20  unknown_source_rows=13  import_source_rows=7
first_row = ["", "适配器导入", "结构化事实", "Pulsar Broker 单位消息 CPU 消耗高", "K1", "2026/12/11 21:25:11"]
old K4 row = ["", "来源未知", "实验模式", "有效参数组合: {...}", "K4", "2026/12/3 13:27:06"]
details = 知识主张/程序/语言/领域/运行环境/进化假设/实测差值/任务 ID/实验 ID/制品 ID/已验证版本/未验证版本/任一参数缺失即失效
```

旧 K4 行明确显示「来源未知 / 实验模式」，展开详情对缺失字段显示「未记录」；适配器导入 7 条显示「适配器导入」，来源与历史等级没有被混用。产物：`/tmp/p5-chrome-history.png`、`/tmp/p5-chrome-details.png`、`/tmp/p5-chrome-patterns.png`、`/tmp/p5-chrome.out`。

### ③ 对外契约是否变了？

⚠️ 已变，但为**加字段**，旧客户端可用：

| 契约 | 变化 | 兼容 |
|---|---|---|
| `GET /api/v1/knowledge` | 条目增加可选 `source`、`hypothesis`、`expected_delta`、`scope.program_id`、`evidence.source_task_id`、`validity`；保留 `items` 包装与 `type=pattern/issue` 筛选 | 旧客户端忽略未知字段；旧行新增字段省略/NULL |
| 知识写入 | **无新增 HTTP 写入口**；人工上传/模型联网检索没有真实调用方，本任务不做（设计 §范围） | 现有只读接口不变 |
| Worker / 任务 / 候选协议 | 未改 | P1–P4 语义不变 |

未变：任务创建/评价/对象引用/Worker 协议/JobSpec/`CandidateChange`。

### ④ 每条验收判据的结果

| # | 判据（设计文档 §验收记录） | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | 六字段完整、缺失及非法值 | ✅ | `TestPriorQuery` 32 RUN：`complete` 正例 + 30 个独立损坏维度（claim/scope/hypothesis/effect/evidence/invalidation/status/source/type/version…）+ 快照/精确名单 |
| 2 | 来源越级与上限 | ✅ | `TestPriorSourceCeilings` 9 RUN（experiment K4 通过；K5/导入 K4/模型 K4/未知来源拒绝）；`TestPriorImportPreservesDeprecation` |
| 3 | K4 已验证隔离 | ✅ | `TestPriorQuery/{experimented_only,missing_experiment,blank_artifact,missing_validity,unknown_origin,model_cannot_promote,import_cannot_promote}` 全红于对应变异 |
| 4 | 适用版本/条件/失效状态 | ✅ | `TestPriorQuery/{other_program,other_language,other_domain,other_runtime,version_prefix,wildcard_version,unknown_marker,unknown_version,unverified_overrides_verified,parameter_removed,missing_parameter_among_many,superseded}`；`TestPriorExactLists` |
| 5 | 真实候选生成消费（适用条目生效、不适用排除） | ✅ | `TestKnowledgePriorChangesEvaluatedCandidate` 5 RUN：首轮 `workers=6`；次轮适用 `7`，不同版本/领域/已废弃均 `6`；读回制品并核对候选/实验/指标 |
| 6 | 失去评价资格不得发布先验 | ✅ | `TestPriorDoesNotPublishDisqualifiedMeasurement` PASS（制品保留、知识为 0） |
| 7 | 旧表迁移、重复迁移、JSONB 往返、重启读取 | ✅ | `TestPriorLegacyMigrationAndHydrate` PASS（隔离 schema 旧表 → `Migrate` 两次 → Hydrate；旧 K4 不进先验；写穿/重复导入保留废弃） |
| 8 | HTTP 契约、旧 K4 展示 | ✅ | `TestKnowledgeCatalogHTTP` PASS（空数组、类型筛选、六字段、旧行 `source/validity` 为空） |
| 9 | 前端字段消费 | ✅ | `test:knowledge-prior` 2/2；Chrome 历史页来源列/13 条旧行「来源未知」/7 条导入行/展开六字段 |
| 10 | P1–P4 回归 | ✅ | 定向 14 包全绿；全量 47 包 ok；仅 2 组既有失败（agentwiring、controlplanewiring），均在基座 `4e1eb80` 或以单跑对照复现（详见 §2） |

## 1. 变异验证（独立 worktree，27 项）

在 `/Users/zmb/study/rsip-p5-mut`（detach `9733741`）逐项单点变异；每项先 `go build ./...` 确认变异体可编译，再跑定向测试，随后 `git restore` 并确认 `git status --porcelain` 为空。**27/27 变异体 BUILD_EXIT=0、TEST_RC=1**；未变异基线三包定向测试全绿（`/tmp/p5-base-tests.log`）。

| 变异 | 改动点 | 变红用例 |
|---|---|---|
| `MUT_status` | 去掉 `Status==ACTIVE` | `TestPriorQuery/{complete,superseded,missing_status}` |
| `MUT_source` | 去掉 `Source==EXPERIMENT` | `unknown_origin`、`model_cannot_promote`、`import_cannot_promote` |
| `MUT_type_level` | 去掉类型/K4 检查 | `experimented_only`、`wrong_type` |
| `MUT_claim` | 去掉知识主张非空 | `blank_claim` |
| `MUT_hypothesis` | 去掉进化假设非空 | `blank_hypothesis` |
| `MUT_expected_delta` | 去掉差值校验 | `missing_effect`、`nonfinite_effect`、`invalid_metric` |
| `MUT_evidence_experiment` | 去掉实验证据非空 | `missing_experiment` |
| `MUT_evidence_artifact` | 去掉制品证据非空 | `blank_artifact` |
| `MUT_scope_program` | 去掉程序匹配 | `missing_program`、`other_program` |
| `MUT_scope_language_runtime` | 去掉语言/运行时匹配 | `other_language`、`other_runtime`、`malformed_language_list` |
| `MUT_scope_domain` | 去掉领域匹配 | `other_domain`、`TestPriorExactLists` |
| `MUT_unverified_precedence` | 去掉未验证版本优先 | `unverified_overrides_verified` |
| `MUT_verified_version_member` | 去掉已验证版本名单 | `version_prefix` |
| `MUT_invalidation_list` | 去掉失效条件非空 | `missing_invalidation` |
| `MUT_parameter_loop` | 去掉参数缺失检查 | `parameter_removed`、`missing_parameter_among_many` |
| `MUT_unknown_version` | 放过 unknown/通配版本 | `unknown_marker`、`wildcard_version` |
| `MUT_wildcard_version` | 只放过 `*` | `wildcard_version` |
| `MUT_nil_validity` | 放过 nil validity | `missing_validity`（nil deref） |
| `MUT_source_ceiling` | 去掉写入来源上限 | `TestPriorSourceCeilings` |
| `MUT_import_forces_source` | 导入不强制来源 | `TestPriorImportPreservesDeprecation` |
| `MUT_consumer_injection` | 候选生成不注入先验 | 次轮仍 `workers=6`（want 7） |
| `MUT_artifact_wiring` | 制品 ID 写成非实际保存值 | `artifacts.Get` 失败 → 证据链断裂 |
| `MUT_hydrate_validity` | Hydrate 丢 validity | `TestPriorLegacyMigrationAndHydrate` |
| `MUT_context_conflict` | 版本冲突取后值 | `TestDiscoveredPriorContext/conflict` |
| `MUT_producer_invalidation` | 抽取不写失效参数 | `TestPriorQuery` |
| `MUT_consumer_context` | 消费端上下文置空 | `TestKnowledgePriorChangesEvaluatedCandidate` |
| `MUT_model_hypothesis_source` | 模型假设标成实验来源 | 假设写入被拒 → 测试红 |

结论：六字段、来源上限、Verified 读门、PriorContext 匹配、失效优先、真实消费与制品证据均有承重断言；每个变异体可编译，未变异基线绿，满足「删掉它就红」。

## 2. 回归

### 定向包（全绿）

```text
go test -p 1 -count=1 ./internal/knowledge ./internal/controlplane ./internal/optimizer \
  ./internal/agent ./internal/adapter ./internal/adapter/bootstrap ./internal/adapter/pulsar \
  ./internal/adapter/starrocks ./internal/store ./internal/model ./internal/benchmark \
  ./internal/worker ./internal/replay ./tests
→ RC=0，14 包全部 ok（/tmp/p5-targeted-full.log）
```

### 全量 `./internal/... ./cmd/... ./tests/...`

`RC=1`；47 包 ok，2 组失败，均与 P5 无关：

| 失败 | 归属证据 |
|---|---|
| `tests/agentwiring TestSourceOptimizationMetricsIndependentOfCandidatePollution` | 基座 `4e1eb80` 单跑同样失败、同样文案「未定位到热点函数…profile 未命中目标程序自身的代码」（`/tmp/p5-base-agentwiring.log`）；P3 验收报告已登记为既有 flake |
| `tests/agentwiring TestRunSourceOptimizationOnSourceDirProject` | 该用例**单跑在 P5 HEAD 与基座 `4e1eb80` 均 PASS**（0.51s / 0.27s）；全量并行时与上一条同因（`profile 未命中`）失败，属既有负载敏感的 profile 路径，P5 未改源码优化消费者 |
| `tests/controlplanewiring TestEndToEndRealProgramWithRealAdapter` / `TestEndToEndThroughProductionAssembly` | 基座 `4e1eb80` + `bin/go-demo` 同样 `DECLARATION_INVALID: 冻结契约 Version/Hash 与契约正文不一致`，第二例同为下游「装配链路没跑出指标」（`/tmp/p5-base-controlplanewiring.log`）；与 P3/P4 报告登记的既有缺陷一致 |

⇒ P5 未引入新的回归失败。


## 3. 真实库迁移与前端取证

`scripts/dev-server.sh start` 在 dev 库（docker `rsi-postgres` / `rsi`）执行真实 `store.Migrate`；服务 `HTTP=200`，日志无迁移错误。直查：

```text
knowledge_items 新列：source / hypothesis / expected_delta / validity 均存在
knowledge_items 统计：source 为空 29、ADAPTER_IMPORT 7、MODEL_HYPOTHESIS 0、EXPERIMENT 0、总计 36
旧行样例：id=... knowledge_type=VALIDATED_PATTERN confidence=K4 source=<null> validity IS NULL
导入行样例：pulsar-constraint-delivery-semantics STRUCTURED_FACT K1 ADAPTER_IMPORT validity IS NULL
```

这说明旧知识行在真实库迁移后保留原分类与证据，但来源/六字段为空 ⇒ `VerifiedPriors` 不会读取；启动导入的 7 条 Adapter 知识有明确来源且仍为 K1/K2。


## 4. 设计决策与遗留

- **消费点选型**：选择「Agent 每轮参数候选生成读取适用先验」（方案 b）。理由：真实链路上每次候选生成都会构造上下文；规则引擎仍是确定性兜底，不需要知识也能工作；G2 预筛的拒绝规则需要负向「已验证」知识，而本任务只允许 K4 实验模式进入已验证集合，负向记录仍是 K1/K2，不能冒充验证结论。
- **精确匹配**：程序 ID、版本、参数名均精确相等，不做语义相似度；未验证名单优先于已验证名单。跨程序/跨版本迁移不在本任务（需要相似度与迁移验证生产者）。
- **来源范围**：`MODEL_WEB`（模型联网检索）没有生产者，不定义枚举值；人工上传没有真实页面/调用方，不新增写接口。当前真实来源只有实验沉淀、Adapter 导入、模型假设。
- **K5**：仓库没有多场景泛化生产者，`TypeGeneralized`+K5 由来源上限拒绝，不进入已验证集合。
- **已知限制**：同一知识 ID 被重新写入时沿用既有 upsert 语义（会刷新 status）；本轮未改既有写穿行为，若需「废弃后不可被重写复活」应作为后续独立任务。
- **执行者**：本批全部验证为人工执行，仓库仍无 CI（AGENTS 规则 6b），故不写「已验证（含执行者）」的自动兜底。

## 5. 结论

P5 的六字段、来源可信度、已验证/未验证隔离、适用版本/条件/失效匹配、真实候选生成消费、旧行迁移与前端展示均有原始回执与可编译变异证明；全量回归无 P5 新增失败。**P5 ✅ 完成（可合并）**。

## 6. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/p5-build.out`、`/tmp/p5-vet.out`、`/tmp/p5-gofmt-before.txt` | build/vet/gofmt 回执 |
| `/tmp/p5-targeted-full.log`、`/tmp/p5-verbose.log` | 定向包与 P5 定点 verbose（66 RUN / 66 PASS） |
| `/tmp/p5-regression.log`、`/tmp/p5-base-agentwiring.log`、`/tmp/p5-base-controlplanewiring.log`、`/tmp/p5-agentwiring-single.log` | 全量回归与基座复现 |
| `/tmp/p5-mut-*.log`、`/tmp/p5-mut-summary.txt`、`/Users/zmb/study/p5_mutation_driver.py` | 27 项变异与基线对照 |
| `/tmp/p5-fe-knowledge.log`、`/tmp/p5-fe-task-object.log`、`/tmp/p5-fe-evolution.log`、`/tmp/p5-fe-build.log` | 前端测试与构建 |
| `/tmp/p5-chrome.out`、`/tmp/p5-chrome-history.png`、`/tmp/p5-chrome-details.png`、`/tmp/p5-chrome-patterns.png`、`/tmp/p5-chrome-history.innerText.txt` | Chrome 有头取证 |
