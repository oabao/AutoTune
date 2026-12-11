# P6 层级验证契约

状态为 ✅ 已完成（验收对象 `b654f4b`）。设计依据为定位 §2.3、§4.1，P2 §3.2.3、§3.3、§9，P3 八项绑定和 contract-lifecycle 的不可变边界。M6 扫描命中 P2-R16、P2-fix2 的历史文字，两行状态列均已完成。P1–P5 为本阶段的已验收前置；原始回执见 `docs/governance/p6-acceptance-report.md`。

## 数据和授权边界

程序的 VerificationByLevel 继续保存 level → ID。内置 ID 对应平台发布的不可覆盖 v1 定义。新增方式在程序注册表已有 evolution_contract JSONB 中追加完整定义、审批主体和被批准的内容摘要，以全新 ID 发布。只有认证审批路由可以写这些记录，普通程序编辑只能引用。沿用 If-Match、数据库行 CAS 与提交后发布；审批绑定传入的已审摘要，正文变动必须重新审阅。内置发布的信任来源是平台发行版本，没有虚构的人工账号。动态注册复用 ActionApprove。审批入口与任务/模型入口分离。

| 正文/派生字段 | 来源与语义 | 拒绝条件 |
|---|---|---|
| ID、version、level | 内置表或审批请求。版本为正整数，映射键与层级精确匹配 | 空白、非法层级、未知 ID、覆盖内置或已注册 ID |
| 允许变更类型、写对象 | 层级定义中的 ChangeKind 和 TargetKind，和 P2 许可取交集 | 实际类型或任一目标不被允许 |
| 证据、正确性 | 层级协议指定基准与正确性；L2 另需要局部实现写集与成功的源码测试 | 协议未知、证据不足、测试失败 |
| 指标、最小实际效应 | 固定任务 Goal 的目标/约束。契约显式指标阈值优先，其次是创建时的 manifest 阈值，最后是 v1 缺省 5% | 阈值非正、非有限；缺测量不给确定性性能结论 |
| 统计、最小轮次 | v1 使用现有 bootstrap/Welch、alpha 0.05、10000 重采样，保留零方差判定。最少 3 轮，可经审批收紧 | 不支持的算法、低于协议下限 |
| hash、批准与冻结 | SHA-256 覆盖规范 JSON 正文。程序记录保留批准人及批准 hash。平台构造只读任务快照，摘要亦覆盖基准配置身份和阈值 | 记录、正文、任务摘要、候选引用任一不符 |

CorrectnessContract 决定被测程序实际执行的断言，BuildSpec 决定如何构建和运行测试，层级契约只选择平台已经实现的检查与结果证据。节点 22 的接入冻结继续处理环境、依赖及数据集。执行链使用 adapter.FrozenContract，checkpoint 和 JobSpec 已有该载体。

## 五层定义

| 层 | 内置 ID | 允许变更及证据 | 正确性、性能、批准 |
|---|---|---|---|
| L1 参数 | verification.l1.default | 参数/配置/运行参数，实际参数写集和两侧目标指标样本 | benchmark 正确性，v1 统计及指标阈值；新标准需 approve |
| L2 局部实现 | verification.l2.source | SOURCE，实际路径、局部实现分类、构建及程序测试结果 | 源码测试和 benchmark 正确性，同一统计协议；新标准需 approve |
| L3 计算方法 | verification.l3.method | SOURCE/ARTIFACT，路径，小规模实验 | 需要方法对照实验和运行正确性；同一最低性能协议与审批 |
| L4 架构 | verification.l4.topology | 配置/源码，拓扑，多组件端到端实验 | 需要拓扑端到端正确性；同一最低性能协议与审批 |
| L5 跨模块重构 | verification.l5.modules | 源码，模块，跨模块运行覆盖 | 需要跨模块不变量验证和运行覆盖；同一最低性能协议与审批 |

五个定义供声明校验器与冻结器解析。当前九个语言示例各声明 L1/L2，两个领域程序各声明 L1。现有执行器只产出 L1 参数事实与 L2 局部源码事实。L3–L5 可以被预绑定，但在专用实验事实具备生产者前，执行门拒绝这些层级；不授予任何新程序能力，也不制造实验事实。

## 冻结、评价与升级

创建时从程序而非请求取声明，校验非空、MaxLevel 覆盖与逐条解析。声明错误返回 DECLARATION_INVALID。实际层级由受信执行形态决定。从快照按层取唯一规则。G2/G3 核验写集，worker claim 要求支持新协议的能力。评价前重新计算任务摘要、核对任务目标和目标契约引用。程序契约的 version/hash、对象投影和 P5 先验保持原有语义。只对新任务打开绑定；旧队列与无新字段的检查点走已有兼容入口。新任务缺失快照但仍带绑定时拒绝降级。

候选模型输出可提供参数配置、假设、预期影响、风险和验证建议文本。控制面派生执行信封。请求和候选在反序列化时显式拒绝未经声明的控制字段；候选不能通过嵌套的执行信封重选层级或统计参数。合法参数名位于程序参数命名空间，最终按冻结 schema 检查。

程序契约 GET/PUT 返回按层索引的 verification_contracts 与 verification_hashes。contract.approved_verification 保存程序自定义标准的审批记录。前端在现有项目契约详情显示 ID、版本、SHA-256、批准人或平台发布来源，以及统计方法和最少轮次。任务详情 GET 无新增字段。程序定义沿用 evolution_contract JSONB。任务表增加可空 frozen_verification JSONB，store.Migrate 的 AutoMigrate 建列，创建任务和快照同次写入，历史行保留 SQL NULL。A1 的跨程序版本服务、解冻/重生成、时间线在需要独立版本寻址或跨程序复用时接入。C0 DSL、P5 先验写入、系统调度与模型联网检索均在本期范围之外。

## 验收口径

单独覆盖解析、冻结、任务绑定、准入、worker 消费、候选输入拒绝、审批身份与摘要、同数据在两份契约下的真实评价。本机验收已完成：P6 定点 105 RUN/105 PASS、独立 worktree 25/26 可编译变异红（1 项冗余防御）、全量回归无新增失败；原始回执见 `docs/governance/p6-acceptance-report.md`。

## 解析与执行协议

- 声明自校验的现有函数名为 `ValidateDeclaration`。声明必须覆盖 MaxLevel，并校验每个已声明的映射。P2 允许稀疏映射，实际候选所在层没有绑定就拒绝。未声明程序沿用 P2 保守 L1，并冻结平台 L1 定义。程序声明、任务创建遇到非法映射，HTTP 返回 400 和 `DECLARATION_INVALID`，原因给出出错的映射键或 ID。G2/G3 的引用或写集不符使用 `BINDING_MISMATCH`。P2 的只读预筛接口仍接受事实和写集，使用 URL 指定程序的服务器端契约。
- 内置声明按源码计有 20 个绑定。go-demo、py-demo、cpp-demo、java-demo、csharp-demo、js-demo、js-serve-demo、rust-demo、php-demo 各有 L1/L2，starrocks、pulsar 各有 L1。P4 的 PROGRAM 对象仍标识实际运行对象。表中的 PATH、PARAM、TOPOLOGY、MODULE 表达候选写入目标，不能触发多程序执行。
- 人审入口为 `POST /api/v1/programs/:id/verification-approvals`。认证客户端提交 `{"definition": …, "reviewed_hash": …}`，并提供 GET 读到的 `If-Match`。审阅方按 `VerificationContract.Digest()` 计算 SHA-256，输入为该类型的 UTF-8 规范 JSON，采用结构体字段声明顺序，使用空值省略规则和 Go JSON 的有序 map 键。服务端从已认证身份取批准人。缺权限 403，摘要不符 400 / `STALE_APPROVAL_HASH`，缺行版本 428，行版本冲突 412，成功 204 并返回新 ETag。普通 PUT 写审批记录直接拒绝。每个新修订使用未占用的 ID，已有 ID 的定义禁止替换。现有方法支持按指标复核阈值、收紧轮次和允许范围。真正新增统计算法或正确性协议，须先交付受信实现，发布新的方法标识，并对引用它的新定义执行同一审批。
- 三个摘要承担不同职责。P3 的 `contract_hash` 指向程序演进声明。`FrozenContract.verification_hash` 和 `PayloadBinding.verification_hash` 指向整个任务快照，含程序契约 hash、五层中实际声明的定义、BuildSpec、原始评价配置身份与 manifest 阈值。`CandidateChange.verification_hash` 指向本次实际层级的定义。程序版本不替代任何一个摘要。快照只读性由值拷贝、任务台账、控制面生成的 JobSpec 和执行前复核共同建立。SHA-256 是内容身份，批准身份来自 RBAC 和程序行的写入权限，工作队列属于受信控制面。
- 参数模型和函数补丁都可回显平台给出的 `target_contract_id`。缺省时由平台按实际层级绑定，引用其他 ID 会产生具名错误。候选配置只能写已发现的参数。任务及候选提交 `level`、`verification_id`、`metric_effects`、`min_rounds`、`method` 等额外控制字段会在 JSON 解码时收到 unknown field 错误。假设、证据、预期效果与验证建议文本可以参与提议。模型输出被拒后已有的重新提议或规则采样会产生独立候选，原载荷不会进入执行。
- L2 使用宿主隔离工作树。独立扫描实际写集，保护测试文件和已声明的参考文件，检查局部实现分类，再绑定受信候选头。构建成功、RunTests 成功后，实际 benchmark 结果还要经过与参数候选相同的正确性与性能评价。L3–L5 的专用证据（小规模方法对照、多组件端到端、跨模块运行覆盖与领域事实）目前没有执行生产者，三层的预绑定定义可解析，但任何执行都会被阻断。
- 评价使用有序的目标指标和硬约束。新任务先还原和核对创建时的评价配置，再用实际层级的批准阈值。阈值优先级为层级定义、创建时 manifest、v1 缺省。v1 继承 DEC-014 的交叉检验、零方差分支和现有阈值比较，最少轮次同时检查基线和候选样本数及候选实际完成轮次。请求的采样轮数可以更低，此时即使均值差很大也不给出确定性性能结论。参数与源码依各自契约评价。阈值来自新定义时，评价原因标记定义 ID。
- 正常执行入口与仅创建资源台账的 `POST /api/v1/tasks` 均写冻结快照。资源入口按已有目标与注册的程序检查冻结，它没有运行时 adapter 实例，使用层级覆盖和平台缺省。执行入口同时冻结实际 adapter 的指标声明。恢复以原任务台账摘要校验 checkpoint；显式重新创建任务时读取当时生效的程序定义。回放工件捕获原快照并将其交回规则引擎。旧行、旧工件和旧 JobSpec 缺少 P6 字段时使用原有执行协议。历史程序声明里若已有未注册的验证 ID，进入准入时会收到明确错误。新任务只派给声明 `frozen_verification.v1` 能力且满足 P3 等其他要求的 worker。
- 契约内容跨程序共享、解冻、重新生成、历史版本服务和审批时间线依赖 A1，触发条件是需要跨程序寻址或修改已冻结任务。P6 的程序级追加批准和新任务选择已可用。C0 DSL、联网模型、P5 先验写入标准及系统调度不在这条执行链内。

## 字段和生产消费位置

下列位置取自施工目录的工作树视图。位置漂移时可按同表字段名或函数名重新定位。

| 载体或字段 | 生产者 | 消费者 |
|---|---|---|
| VerificationContract / id、version、level | `internal/adapter/verification.go:39`、`internal/controlplane/verification_approval.go:60` | `internal/adapter/verification.go:81`、`internal/adapter/verification.go:132`、`web/src/pages/projects/evolutionAdmission.ts:46` |
| changes、targets | `internal/adapter/verification.go:44`、`internal/controlplane/verification_approval.go:35` | `internal/adapter/verification.go:254`、`internal/adapter/verification.go:258` |
| evidence、correctness | `internal/adapter/verification.go:43`、`internal/adapter/verification.go:46` | `internal/adapter/verification.go:262`、`internal/optimizer/verification.go:92`、`internal/benchmark/benchmark.go:150` |
| method 与 v1 的 α、重采样数、缺省效应 | `internal/adapter/verification.go:28`、`internal/adapter/verification.go:29`、`internal/adapter/verification.go:30`、`internal/adapter/verification.go:32` | `internal/adapter/verification.go:84`、`internal/optimizer/significance.go:365`、`internal/optimizer/significance.go:463`、`internal/optimizer/evaluator.go:65` |
| min_rounds、metric_effects | `internal/adapter/verification.go:40`、`internal/controlplane/verification_approval.go:36` | `internal/optimizer/verification.go:125`、`internal/optimizer/practical_effect.go:95` |
| ApprovedVerification / approved_verification[id] 的 definition、approved_by、approved_hash | `internal/controlplane/verification_approval.go:36`、`internal/adapter/verification.go:293` | `internal/adapter/verification.go:132`、`web/src/pages/projects/evolutionAdmission.ts:45` |
| 审批请求 definition、reviewed_hash 与路由权限 | `internal/controlplane/verification_approval.go:55`、`internal/controlplane/evolution_handler.go:29` | `internal/controlplane/verification_approval.go:22`、`internal/controlplane/verification_approval.go:28`、`internal/controlplane/program_handler.go:446` |
| FrozenVerification / build、layers、evaluator_id、metric_effects | `internal/adapter/verification.go:171`、`internal/adapter/verification.go:181` | `internal/worker/executor.go:281`、`internal/adapter/verification.go:242`、`internal/optimizer/verification.go:29`、`internal/optimizer/verification.go:24` |
| FrozenContract.verification、verification_hash（冻结状态） | `internal/adapter/verification.go:183`、`internal/adapter/verification.go:184` | `internal/adapter/verification.go:203`、`internal/adapter/evolution.go:706` |
| PayloadBinding.verification_hash 与 CandidateChange.verification_hash | `internal/adapter/admission_gate.go:52`、`internal/adapter/candidate_change.go:61`、`internal/agent/agent.go:1796` | `internal/adapter/evolution.go:777`、`internal/adapter/candidate_change.go:106`、`internal/optimizer/verification.go:69` |
| 参数与源码提议 target_contract_id | `internal/agent/verification_input.go:31`、`internal/agent/agent.go:1405`、`internal/agent/agent.go:1565` | `internal/agent/agent.go:1393`、`internal/agent/agent.go:1568` |
| worker 能力 frozen_verification.v1 与 JobSpec.FrozenContract | `internal/worker/protocol.go:29`、`internal/worker/job.go:245` | `internal/worker/dispatcher.go:121`、`internal/worker/executor.go:224`、`internal/worker/executor.go:227` |
| OptimizationTask.frozen_verification 与 Task.verificationHash | `internal/controlplane/persist.go:109`、`internal/controlplane/service.go:129`、`internal/controlplane/runner.go:291` | `internal/controlplane/persist.go:608`、`internal/controlplane/runner.go:1282` |
| Goal.verification、CaptureSpec.Verification、ReplayArtifact.verification | `internal/optimizer/verification.go:32`、`internal/controlplane/runner.go:1010`、`internal/replay/recorder.go:44` | `internal/optimizer/evaluator.go:155`、`internal/replay/recorder.go:34`、`internal/replay/executor.go:231` |
| API / TS verification_contracts、verification_hashes | `internal/controlplane/evolution_handler.go:79` | `web/src/pages/projects/evolutionAdmission.ts:43`、`web/src/pages/projects/evolutionAdmission.ts:46` |

## 施工交付与验收状态

| 判据 | 已写入的验收用例与预期 | 运行状态 |
|---|---|---|
| 发布定义与声明准入 | TestRegisteredVerificationLayers 检查真实注册表的 11 个程序。TestVerificationLayers 检查五个发布定义与未知、空、缺 MaxLevel、错层四个拒绝条件 | ✅ 11 程序/20 项映射与 5 层定义全 PASS；四类负例拒绝 |
| 快照不能漂移 | TestFrozenDefinitionFieldsAreReviewed 逐一改变十个正文字段，重算外层摘要后仍须对照批准正文拒绝。TestVerificationSnapshotIsolation 和 TestVerificationBuildRulesDetached 检查冻结配置及嵌套正确性规则 | ✅ 10 字段逐一篡改 + 8 类快照损坏（含 reseal 的多余层）全拒绝 |
| Worker 执行前拒绝 | TestWorkerFrozenVerification 比较合法 JobSpec 与损坏的快照、候选头、层和载荷绑定，观察被拒时 adapter 解析计数。TestJobSpecFourWrappers 覆盖实际构造入口 | ✅ 8 子例 PASS（合法通过、6 类篡改在解析前拒绝、旧能力 worker 不能领取、缺快照文案实测） |
| 候选不可重选 | TestTaskRejectsVerificationOverrides、TestAdmissionPreviewRejectsPolicyOverrides、TestProposalRejectsVerificationOverrides、TestProposalCanOnlyReferenceAssignedContract 和 TestSourceVerificationProtectsTestAndReferenceFiles 分别覆盖任务请求、只读预筛、模型信封、只读 ID 和实际写集 | ✅ 6 字段×2 形态 + 4 类预筛覆盖 + 7 字段×3 形态全拒绝；合法候选通过 |
| 审批与历史隔离 | TestVerificationApprovalAndTaskFreeze 使用签发的凭据、数据库 CAS、不同的进程内注册表和两次任务创建。TestVerificationApprovalRecordIntegrity 独立校验写入与读取。TestVerificationResumeKeepsTaskAnchor、TestCapturePreservesReviewedVerification 覆盖续跑与回放载体 | ✅ 真实 DB/HTTP/RBAC/CAS 审批与新旧任务快照隔离 PASS；权限/摘要内部守卫、续跑 4 子例、回放载体 PASS |
| 决定来自契约 | TestFrozenVerificationEvaluation 将同一份 100 → 110 的测量输入交给实际 evaluator。缺省 5% 预期 REGRESSION，批准的 20% 预期 VALID，要求四轮而仅有三轮预期 PROMISING。TestSourceVerificationNeedsTestResult 对照成功、失败、缺失的测试结果和缺失的层引用 | ✅ 5%/20%/4 轮三组判定与 foreign evaluator/task snapshot、changed definition 拒绝；源码测试 3 类全 PASS |
| 契约展示和兼容 | evolutionAdmission.test.ts 渲染自定义标准的 ID、版本、审核人、摘要和轮次。P3 的候选字段消费者测试保留八条原绑定，另检验 P6 的引用 | ✅ 前端 15/15 + 构建 + Chrome 实测 L1/L2 ID/版本/完整摘要/方法/轮次；P3 四入口保持 |

本机已完成 build/vet/gofmt、定向与全量回归、前端构建与测试、真实库迁移/API/Chrome 取证，以及独立 worktree 25/26 可编译变异（1 项冗余防御保持绿，已披露）。原始回执与逐项结果见 `docs/governance/p6-acceptance-report.md`；仓库仍无 CI，未安排周期执行者。状态更新为 ✅ 已完成（验收对象 `b654f4b`）。
