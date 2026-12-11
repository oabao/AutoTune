# P5 知识先验与候选生成

状态为 ✅ 已完成。本文是施工设计；本机验收对象 `9733741`（批次基座 `4e1eb80`），构建/测试/迁移/变异结果见 `docs/governance/p5-acceptance-report.md`。

## 六字段与来源

| 六字段 | Go 类型、JSON 与 knowledge_items 列 | 生产与消费 | 拒绝进入候选上下文的条件 |
|---|---|---|---|
| 知识主张 | string，description，text | ExtractKnowledge 记录实验结论，提案阶段展示 | 空或全空白 |
| 适用条件 | Scope，scope，jsonb | AnalyzeProgram 发现目标，抽取时固定程序、语言、领域和运行方式，Verified 匹配 | 缺程序、语言、运行方式，列表含空值或作用域不匹配 |
| 进化假设 | string，hypothesis，text | 用被测配置生成可复测假设，提案阶段结合本轮假设使用 | 空白或无可复测的配置 |
| 预期影响 | map[string]float64，expected_delta，jsonb | 抽取同指标的候选实测均值减基线均值，提案阶段读取具名差值 | 无共同指标、空键、非有限值；不承诺下一次有相同变化 |
| 证据链 | Evidence，evidence，jsonb | 实验身份和候选 METRICS 制品写入成功后的实际 ID。检索结果随附二者 | 任一组为空或有空白 ID |
| 失效条件 | *Validity，validity，jsonb | 实验版本形成显式名单，被测配置键形成 invalid_if_missing_parameters；建候选前与本轮参数清单逐一比对 | 未知版本、缺规则、任一参数消失、命中 unverified_versions 或不在 verified_versions |

来源使用 source 标量列。写入时 Knowledge.Validate 检查类型与来源，读取时再次检查。旧行 source 为空表示来源未知。

| 来源 | 实际生产者 | 最高证据等级 | 可复用条件 |
|---|---|---|---|
| EXPERIMENT | 独立评价后的 ExtractKnowledge；节点 22 产原始证据 | K4；节点 22 固定 K0 | 仅已验证类、K4、完整且当前适用；本期单次实验没有跨场景 K5 生产者 |
| ADAPTER_IMPORT | 启动时加载 Adapter 提供的结构化事实和假设 | 事实 K1、假设 K2 | 作为目录记录。重启导入保留已有行的状态 |
| MODEL_HYPOTHESIS | Agent 完成假设生成和数量校验后 | K2 | 保存原始假设供历史查阅，模型自报置信度不能授予 K4 |
| 空 | 老行和兼容调用 | 保留原等级供审计 | 来源未知的记录不能复用 |

## 适用与失效

PriorContext 来自本次目标分析，包含 ProgramID、Language、Domain、Runtime、Version、Parameters。程序 ID、版本、参数名区分大小写，使用精确相等；不同字段取交集，同一维度的名单取并集。包含星号的版本和 unknown 占位值不能代表已测版本。语言、领域与运行方式取 Adapter 的标识。无领域的记录仅匹配同样无领域的上下文。运行方式按 SDK 的环境类型语义确定。版本采用目标程序版本或 Adapter 实际发现的程序版本；两者冲突时视为未知。Adapter 自身版本、构建工具版本和数据库的占位版本均不能充当程序版本。

Store.VerifiedPriors(ctx) 的读门逐项要求 ACTIVE、EXPERIMENT、VALIDATED_PATTERN、K4、六字段完整并适用于 ctx。K5 属于既有等级定义，仓库没有多场景泛化验证生产者，本期没有来源可发布 K5。unverified_versions 优先于已验证版本。已废弃、缺字段或缺实验/制品引用的 K4 仍可在历史中查阅。按知识 ID 稳定返回，每条携带证据；本期采用确定性适用门槛，无历史校准依据的相似度权重不参与排序。

## 生产与消费

选择方案 (b)。Runner.execute 将 Web 服务使用的同一 Store 交给 agent.Runner。每轮 propose 请求获取当前可用先验，把结构化实验记录连同版本和证据放入本地 Agent 或直连模型的候选上下文。模型生成的新配置仍走既有预算、归一化、G2、绑定、执行与独立评价。测试使用真实 Store、Agent.Run 和能根据检索结果选择配置的模型替身，观察最终候选的参数。规则搜索继续通过既有参数发现和采样；负向记录保留供审计，未获证据支持的拒绝规则不进入 G2。

规则引擎及 Agent 报告携带发现时上下文。任务完成后按候选保存指标制品，再抽取知识；失去评价资格、源码候选或不具备可比基线等情况不能产生可复用的参数先验。失败/不完整实验的已知版本可记录为未验证。恢复的旧检查点缺少原始版本证明，不能用新发现给旧评价补证。源程序未给出版本或可检查的失效条件时字段留空。

## 持久化与接口

沿用 GORM AutoMigrate、DB 权威、写穿及 Hydrate。新增列可空，旧行按 SQL NULL 的零值语义读取，不凭 K4 补来源、版本、制品或假设。重复迁移不修改已保存的新记录。普通历史查询与独立先验查询分开。GET /api/v1/knowledge 保留 items、类型筛选与旧字段，增加可选 source、hypothesis、expected_delta、validity、scope.program_id 和 evidence.source_task_id。模式页、历史页和问题页同步显示来源和证据，并解释历史等级与当前适用性。没有人工上传调用方，沿用只读 HTTP 接口。

## 范围和验收

模型联网检索、人工上传、图谱、向量检索、ClickHouse、P6 冻结及 C0 DSL 均在本次范围之外。验收覆盖字段断言、三类来源的上限、版本与运行上下文、失效优先、真实候选生成、适用/排除对照、旧表迁移与 JSONB 写穿重建。执行者需分别运行 Go 单元/集成、PostgreSQL、前端及独立变异检查。本次仅编写，未作验收判定。

### 实验身份和旧数据

启用持久化时先保存候选、评价和实验行，证据与 METRICS 共用该行的主键。SaveOutcome 失败则跳过本轮知识发布。纯内存运行使用本次 benchmark 的 ExperimentID。没有实验 ID 的旧调用仅保留 task 引用，可复测的历史模式以 K3 / NEEDS_REVALIDATION 入目录。任务 ID 无法替代实验 ID。制品保存失败时不写其引用，后续检索无法通过证据门。交付前产生的旧行即使标记 K4，也保留原始分类供审计。启动导入遇到同 ID 的旧行保留原行。

HTTP 的 pattern/issue 参数继续筛选历史类型；页面展示历史证据和版本，当前任务的适用性由生成端匹配。实验模式的 ID 使用实验与候选 ID；新持久化实验使用实际实验主键。动态查询信任受控生产者成功写入的引用，不在每轮提示生成时重读制品文件。候选取到独立快照，历史调用方持有的 map / slice 不能借别名修改已验证记录。

## 工作树定位

下表是本次编辑后的文件位置。符号名用于行号变化后的查找。

| 六字段 | 生产点 | 验证或消费点 |
|---|---|---|
| 知识主张 | `internal/knowledge/extractor.go:48` | `internal/knowledge/prior.go:90` |
| 适用条件 | `internal/optimizer/program.go:57` | `internal/knowledge/prior.go:97` |
| 进化假设 | `internal/knowledge/extractor.go:55` | `internal/knowledge/prior.go:90` |
| 预期影响 | `internal/knowledge/extractor.go:83` | `internal/knowledge/prior.go:74` |
| 证据链 | `internal/controlplane/runner.go:894` | `internal/knowledge/prior.go:93` |
| 失效条件 | `internal/knowledge/extractor.go:99` | `internal/knowledge/prior.go:111` |

| 层次 | 文件位置 | 职责 |
|---|---|---|
| 实验沉淀 | `internal/controlplane/knowledge_service.go:49` | 提取资格合格的候选。原始证据节点保持 K0 |
| 节点 22 | `internal/controlplane/stage_nodes_persist.go:104` | 给原始实验事实标注来源 |
| 导入目录 | `internal/adapter/bootstrap/programs.go:30` | 两种内置领域 Adapter 提供已有静态声明 |
| 启动接线 | `cmd/rsi-web/main.go:431` | Hydrate 后导入 |
| 导入边界 | `internal/knowledge/store.go:84` | 导入时重标来源并执行写入校验 |
| 模型假设 | `internal/agent/knowledge.go:23` | 来自实际 hypothesize 的输出，写入类型和等级由平台指定 |
| 来源上限 | `internal/knowledge/prior.go:40` | Knowledge.Validate 在写入时调用 |
| 查询 | `internal/knowledge/prior.go:120` | 只返回 verified(ctx) 接受的条目 |
| 注入 | `internal/controlplane/runner.go:631` | 生成与写穿/Hydrate 使用同一 Store |
| 提案 | `internal/agent/agent.go:1369` | 本地 Agent、直连模型在正式提案阶段都读取含完整证据的上下文 |
| 八项绑定 | `internal/agent/agent.go:640` | 提案经过 G2 后进入已有绑定与评价路径 |
| 迁移 | `internal/store/db.go:79` | allModels 已含 model.Knowledge，新增四列使用 NULL 回填语义 |
| 写穿 | `internal/store/repository.go:697` | 冲突更新也写入全部新增列 |
| 重建 | `internal/knowledge/persist.go:49` | 从数据库还原原始版本、来源、证据与状态 |
| HTTP | `internal/controlplane/knowledge_service.go:91` | 返回保留历史的目录 |
| 前端 | `web/src/pages/knowledge/priorDetails.ts:12` | 三页展开记录时显示六字段与证据 |

## 验收记录

| 层次 | 判据 | 验收结果 |
|---|---|---|
| 后端字段、来源、适用性 | TestPriorQuery 每个损坏维度各自有具名子用例；TestPriorSourceCeilings 覆盖真实来源及越级；TestExperimentPriorRequiresMeasuredInputs、TestDiscoveredPriorContext、TestPriorExactLists、TestVerifiedPriorSnapshots 覆盖缺证据、发现冲突、精确名单与可变引用 | ✅ P5 定点 66 RUN / 66 PASS；关键判据由 27 项可编译变异逐项证伪 |
| 真实消费 | TestKnowledgePriorChangesEvaluatedCandidate 经两次 Runner.run、真实 Store、Worker 租约、Agent 和 Evaluator。第一轮实测配置 6 并读回制品；第二轮的预期配置分别为适用 7、不同版本 6、不同域 6、已废弃 6。TestPriorDoesNotPublishDisqualifiedMeasurement 走资格过滤、前沿、报告和发布链 | ✅ 5 RUN PASS；去掉消费注入后次轮仍为 6（变异红） |
| 迁移、写穿及导入 | TestPriorLegacyMigrationAndHydrate 在事务隔离的 schema 建旧表，调用两次 store.Migrate，检查旧 K4、冲突更新、JSONB 往返、重复导入保留废弃状态。TestPriorImportPreservesDeprecation 覆盖无 DB 模式 | ✅ PASS；真实 dev 库 29 条旧行 source 为空、7 条导入行有来源 |
| API 与前端 | TestKnowledgeCatalogHTTP 检查空数组、类型筛选、六字段及旧行。web/tests/knowledgePrior.test.ts 检查旧 K4 展示与实测差值、证据和失效参数 | ✅ HTTP 测试 PASS；`npm run test:knowledge-prior` 2/2；Chrome 历史页实测来源列与展开六字段 |
| 编译、格式、静态检查、P1–P4 回归和独立变异 | 构建 / gofmt / vet / 定向与全量回归 / 独立 worktree 变异 | ✅ build/vet/gofmt 全 0；定向 14 包全绿；全量 47 包 ok、仅 2 组既有失败且在基座复现；27/27 变异红、基线绿 |

验收由主理人在本机执行：Go 测试使用 `-p 1 -count=1`，PG 用例连 `TestDSNDomain`，前端测试入口为 `npm run test:knowledge-prior`（本次补入 `web/package.json`），变异在独立 worktree `/Users/zmb/study/rsip-p5-mut` 内逐项还原。仓库仍无 CI，未安排周期执行者；原始回执见 `docs/governance/p5-acceptance-report.md`。
