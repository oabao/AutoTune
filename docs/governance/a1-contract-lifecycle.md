# A1 契约全生命周期

施工目录为 `/home/ubuntu/zmb/x/x1/xx/xx1/rsi-platform-a1`。委托基座为 `3fe0ffb`，当前源码挂载未提供可读取的 Git HEAD。计划 §0.1 与 §2 均将 A1 排在已合并的 FE0 后面。M6 命中的 P2-R16、P2-fix2 的未完成标记位于历史说明中，当前 P2 已验收。A2、A3、A6 和 B1 消费 A1。A1 状态：✅ 本地验收通过（构建/vet/gofmt 干净、受影响包全绿、38/38 变异红（逐项 `--- FAIL`，独立 GOCACHE；证据绑定 v2 + 回执按契约隔离））；验收证据见 `docs/governance/a1-acceptance-report.md`，待 codex 合并审阅。

## 版本记录和消费点

权威状态图 §3 列出六个冻结态，包括重生成直接验证的分支。§8 的“七个”与枚举不符，此处采用状态图和 A1 委托的六态。审批记录独立使用 PENDING、APPROVED、REJECTED。首次创建、解冻新版本时 approval 为 null。

共享值结构置于 internal/model，internal/contract 直接复用其冻结态和产物类型，只依赖值结构与 RBAC。model 保持现有依赖方向。事务内校验、原件读取和审计使用同一个 Repository；控制面负责身份、命令解码和 HTTP 错误映射。列表和详情使用同一条数据库记录的 JSON 表示。

| 名称 | 生产者 → 消费点 |
|---|---|
| contract_id | 平台生成带前缀的随机 ID → URL、复合主键、审计与引用 |
| organization_id | 已验签会话的组织 → 每次查询和变更的租户条件 |
| program_id | 草案提交者 → 版本与程序关联、摘要输入；重生成时核对同一程序 |
| version | 事务内的版本分配器 → 历史列表、审计、引用、复合主键 |
| freeze_state | 状态机 → 下一次转移、A2 状态点、数据库冻结触发器 |
| contract_hash | 平台重算，提交者可附预期值 → 验证输入、审批、解冻、三元组、ETag 之外的内容比对 |
| hashes | 采集器提交的指纹字典 → 摘要和 A2 环境/依赖页签；验证门检查 env_fingerprint、dependency_hash、dataset_version_hash、source_tree_hash、renderer_policy_hash。程序画像的 source_type 为 docker 时还须提供 image_digest，提交的镜像摘要必须合法 |
| content | 草案生产者提交的 JSON 对象 → 摘要、验证器逐区块匹配与 A2 详情/版本比较 |
| agent | 草案生产者填写实际使用的 Agent，可省略 → 详情与版本出处 |
| model | 草案生产者填写实际使用的模型，可省略 → 详情与版本出处 |
| source_commit | 草案生产者 → 摘要、源码证据和 A2 顶栏 |
| validation_artifacts | 平台从已存原始报告提取 → 提审门、人工审批、详情与旧快照 |
| approval | 提审、批准、拒绝 → A2 冻结记录与审批门。status 为审批态，contract_hash 绑定所审内容，approved_by 来自登录身份，approved_at 为决定时刻，reason 保留人工意见。重复提审前的决定仍可在审计中读取 |
| unfreeze | 解冻事务 → 新行出处、A2 原因与审计。previous_version 指向旧快照，category、text 为分类与解释，actor、at 为解冻人和时间 |
| row_version | 每次成功写入递增，创建为 1，子版本继承旧值再加 1 → ETag、CAS、最新行与历史排序 |
| created_at | 分配版本时的平台时钟 → 历史展示；草案内容生成/替换的时刻取对应 create、edit-draft 或 regenerated 事件时间 |
| updated_at | 最后一次成功写入的平台时钟 → 最后变更时间、历史展示 |
| schema_version | 平台指定的 A1 摘要格式 → 持久化解释、版本重放 |
| hash | 指定版本的只读请求携带的摘要或审计事件已提交的摘要 → 引用校验、调用者保存的三元组与历史比较 |

摘要算法为 `sha256:` 加小写十六进制 SHA-256。输入为 UTF-8 的 `rsi-contract-lifecycle-v1:` 后接 PostgreSQL 对 `{program_id,source_commit,hashes,content}` 的 `jsonb::text`。使用核心函数 sha256，无需数据库扩展。对象键顺序/空白以数据库存储表示为准，数字直接进 JSONB，保留大整数；十进制数的存储精度属于此格式。生成者、审批、证据、时间、版本不参与摘要。建草案与重生成可省略 contract_hash，由响应提供权威值；传入值与重算不一致时拒绝。审批和解冻均要求回传已审阅的摘要。

## 转移和身份

| 来源 → 目标 | 动作与触发者 | 角色和前置条件 | 拒绝 |
|---|---|---|---|
| 初始 → DRAFT | create，HUMAN / PLATFORM / AGENT / MODEL | 人需 contract_write；提交程序、源码版本、指纹对象和内容对象 | INVALID_REQUEST / HASH_MISMATCH |
| DRAFT 或 REGENERATING → VALIDATED | validate，PLATFORM 或授权 HUMAN | 人需 contract_write；十个区块各有本版本、本摘要的通过报告 | VALIDATION_FAILED |
| VALIDATED → PENDING_APPROVAL | submit-approval，PLATFORM | 核对内容摘要及已存验证产物；写 PENDING 和审批摘要 | VALIDATION_FAILED / STALE_CONTRACT_HASH |
| PENDING_APPROVAL → FROZEN | approve，HUMAN | 同时具有 contract_review 和 contract_freeze；已审 hash、登录身份、意见与 PENDING 记录齐全。确认覆盖正确性、依赖能力与回滚 | STALE_CONTRACT_HASH / CONTRACT_FORBIDDEN / INVALID_REQUEST |
| PENDING_APPROVAL → DRAFT | reject，HUMAN | contract_review；记录登录人和非空拒绝意见，保留证据 | INVALID_REQUEST / CONTRACT_FORBIDDEN |
| FROZEN → 新版本 UNFROZEN | unfreeze，HUMAN | project_owner 或 organization_admin；原版本/Hash、显式确认和原因 | UNFREEZE_FORBIDDEN / UNFREEZE_REASON_INVALID / STALE_CONTRACT_HASH / VERSION_CONFLICT |
| UNFROZEN → REGENERATING | regenerate，PLATFORM | 对解冻事务已分配的子版本启动重生成 | INVALID_TRANSITION |
| REGENERATING → DRAFT | regenerated，AGENT / MODEL / PLATFORM | 同一程序的新草案；重算 Hash，清空旧验证及审批 | INVALID_REQUEST / HASH_MISMATCH |

矩阵以外的转移返回 INVALID_TRANSITION，对冻结行发起原地写入返回 CONTRACT_IMMUTABLE。DRAFT 内另有修订命令 edit-draft，记录同态审计。任何角色越权返回 403。授权先于数据库写入。人类角色沿用登录 token 的 sub、role、org；角色作用域沿用现有组织成员关系。机器凭证使用同一签名器的 A1 专属派生密钥，签名 role 表示 PLATFORM、AGENT、MODEL 或只读 TASK，签名 sub 为服务身份。仅持有服务端签名器的组件可签发。A1 鉴权组分别验签，普通业务鉴权组只认可用户登录密钥。HTTP 请求体、X-User-* 以及 X-Actor-* 均不提供身份。TASK、META_OPTIMIZER 及未知类型没有写权限。

组织管理员沿用 *。项目负责人有五项契约权限，审批人有 read/review/freeze，开发者有 read/write，性能工程师、查看者、审计员有 read；审计员保留原有 view_audit。平台、Agent、模型可读取同组织记录，写权限由上表按动作限定。专属签名域的 TASK 身份只可校验本组织冻结版本三元组，供多个任务读取相同历史证据。

## 验证产物

验证端点接收 `validation_artifacts` 数组，每个元素为已有 Artifact Manager 的 TEST_REPORT 索引 ID。验证器先用 Save 保存原始观测，再将其内容地址 evidence_uri 写入 JSON 信封，以 TEST_REPORT 保存。地址格式为 `artifact://<索引 ID>/sha256:<64 位小写 hex>`。版本服务仅从索引解析文件位置，分别重算原始观测和报告文件的 SHA-256，要求观测摘要同时符合报告声明和索引。提审、批准时重新读取两者。原始制品必须在执行这些操作的服务实例上可读。A1 消费验证器结果，目标程序的运行留在 Worker/Sandbox。

**入库绑定（v2）**：报告制品必须存放在 `contract.ValidationReportNamespace(contract_id,version,input_hash)` 命名空间，原始观测必须存放在 `contract.ValidationEvidenceNamespace(contract_id,version,section,input_hash)`。两个命名空间都是这四个/五个值的 SHA-256 前缀串，由可信 Artifact 索引在打开文件前核对；仅改 `source_commit` 也会改变 input hash，旧原件因此不能为新修订作证。索引查询把命名空间条件下推，越界、缺失、错误类型统一返回 `VALIDATION_FAILED: validation evidence unavailable`，不向调用方区分。

**内容规范**：原件内容与契约区块输入都经 PostgreSQL `CAST(... AS jsonb)::text` 规范化后比较，因此 `1e2` 与 `100` 等价、相邻大整数仍不等；原始文件 SHA-256 仍独立校验。区块/重复/信封字段等结构检查先于原件内容检查，保持原拒绝语义。

**回执隔离**：`contract_validation_receipts` 复合主键 `(contract_id, artifact_id)`；同一全局 UUID 可在不同契约各自登记，同一契约跨修订换件仍拒绝。原件类型仅允许 METRICS/PROFILE/BENCHMARK/BUILD_LOG/ENVIRONMENT，错类型与缺失同错误体。JSONB 转换失败立即返回 `VALIDATION_FAILED`（不再在已中止事务上继续查询），HTTP 首/末区块均为 400。解冻原因至少含一个基础可显示字符（排除 Mn/Me/Cf，如变体选择符/纯组合符）。

| 信封字段 | 生产者 → 消费点 |
|---|---|
| section | 验证器 → 依次核对 program_profile、environment_resource、dependency_hashes、lifecycle_checks、parameters、renderers、test_correctness_benchmark、dependency_baseline、rollback、topology；每项内容和证据均须存在 |
| artifact_id | 验证器生成的 UUID → 查重及审计；与 Artifact Manager 分配的存储索引 ID 分开 |
| input_hash | 验证器将原件绑定到 contract_id、version 与本次实际输入摘要 → 状态机逐项与目标记录对照 |
| producer | 原件中的 adapter / worker / evaluator / human → 来源校验和详情；human 附 human_role、session_id 供登录审计 |
| observed_at | 生产者 UTC 时间 → 报告时序；平台接收时间取该次验证审计的 created_at |
| human_role | 人工验证的签署信息 → human 来源门与审计 |
| session_id | 人工验证的登录会话审计 ID → human 来源门与登录事件关联 |
| status | 验证器给出原始结论，审批记录由平台写入独立审批态 → PASS 门、A2 审批态展示 |
| failure_code | 验证器在 FAIL/BLOCKED 时提供 → 缺失处理和错误响应 |
| evidence_uri | 验证器将原始观测的索引 ID 和 SHA-256 写入报告 → 平台独立读取、重算并比对，A2 定位原件 |
| report_uri | 平台以已验报告摘要和索引 ID 生成 → 提审和批准时重新获取同一份报告，检测两次审阅间的变更 |

验证事务在 contract_validation_receipts 按 artifact_id（UUID 主键）登记 report_hash（报告文件 SHA-256）。同一 UUID 和同一份原件重试复用登记；相同 UUID 改报不同字节返回 VALIDATION_FAILED。此约束跨草案修订、拒绝与重新提审生效。原件身份幂等，与状态写操作必须匹配当前 ETag 分别检查。登记、转移和审计一并回滚。

## 并发、不可变与审计

首版 1.0.0。版本号采用无前导零的 major.minor.patch；A1 只分配 patch，Schema 兼容/不兼容升级需另行定义迁移。普通变更在一个事务内读取目标、判定状态、按 contract_id/version/row_version 比较更新一行并插入审计；更新零行是 412。

解冻以 If-Match 定位原行并 SELECT FOR UPDATE，检查冻结态、重算摘要、比对已审阅值，事务内计算 patch+1 并 INSERT。新行携带原内容及解冻记录，approval 和验证产物清空。复合主键 (contract_id,version) 使同一原行只有一个直接后继。两个请求即使依次拿到同一旧行锁，也只有一次插入和一次审计，重复提交返回 409 VERSION_CONFLICT。随后的各版本继续单调分配 row_version，历史 ETag 不会误中另一版本。

解冻需要 confirmed=true，category 为 SOURCE_CHANGED、DEPENDENCY_CHANGED、VALIDATION_DEFECT、ROLLBACK_REQUIRED、OTHER。text 去首尾空白后计 Unicode 码点，10–500 个，OTHER 为 30–500 个，至少含一个可见的非空白、非标点字符。旧版本冻结态/摘要/审批/行版本不变。触发器对 OLD.freeze_state=FROZEN 的 UPDATE（含改状态）和 DELETE 一律抛错。引用按指定版本逐项校验并重算摘要；多次 GET 可用于已有任务重放。

使用现有 audit_logs。事务内写 actor、action（contract. 加 HTTP 动作名）、resource（contract_id）、result、created_at；detail 为 JSON，含 actor_type、role、contract_id、version、from、to、hash、reason。解冻另记 previous_version、category，version 为新版本。首次创建的 from 为空。审计失败回滚写入；外层事务失败也回滚审计。审批历史可按契约读出。GET 只读。

| 其余字段 | 生产者 → 消费点 |
|---|---|
| approved_by | 批准请求回显签名 sub，服务从实际会话记入批准/拒绝记录 → 身份比对与审批人展示 |
| approved_at | 平台审批决定时刻 → A2 人工确认时间 |
| reason | 人工批准或拒绝意见，解冻事件取 text → 审批记录及按版本读取的历史 |
| previous_version | 解冻事务从锁定原行取得 → 新版本来源和审计 |
| category | 解冻人选择 → 分类白名单、OTHER 长度门与审计 |
| text | 解冻人填写 → Unicode 原因校验、新版本记录、事件 reason |
| confirmed | 解冻人显式提交 → 解冻事务的确认门 |
| actor | 签名 sub → 版本解冻人及 audit_logs 操作者 |
| at | 平台解冻时钟 → 新版本的解冻记录 |
| actor_type | 登录或 A1 服务签名域及机器角色 → 状态机类型门与审计身份 |
| role | 已验签身份 → RBAC 与契约事件责任归属 |
| from | 变更前读取的冻结态 → 事件起点 |
| to | 状态机产出的冻结态 → 事件终点 |
| report_hash | 从已校验 report_uri 取出的摘要 → UUID 登记防止同名换件 |
| old_version | 锁定的冻结快照 → 解冻响应和客户端保留旧引用 |
| new_version | 事务新插入的行 → 客户端切换版本和 ETag |
| items | 版本/审计查询 → A2 历史列表 |
| code | 错误映射 → A2 区分重新加载、重新审阅和权限拒绝 |
| error | 校验器或 HTTP 错误映射 → 拒绝详情展示 |

Go 命令映射为 Actor.Kind/ID/Role/Org 取签名类型、sub、role、org，分别供类型门、审计、RBAC、租户过滤使用。ContractChange.ValidationArtifacts 取制品索引 ID 供原件解析，ReviewedHash、ApprovedBy、Reason 供审阅校验和审计，Draft 供修订或重生成重新绑定内容。ContractFork 的两个成员映射到上表的 old_version、new_version。

## HTTP 与 A2

基路径 **/api/v1/contract-lifecycles**。新路由使用独立鉴权组。单条读写响应为上述 record，ETag 为带双引号的十进制 row_version。除创建外所有 POST 必须提供 If-Match（亦接受既有 API 使用的裸十进制）。错误体为 `{"code":"…","error":"…"}`。提交的 JSON 只接受该操作的字段。

| 方法与相对路径 | 请求 JSON 或查询 | 成功响应 |
|---|---|---|
| POST / | program_id、source_commit、hashes、content；可选 contract_hash、agent、model | 201 record |
| PUT /:id/draft | 同创建，需 If-Match；仅在 DRAFT 接受同一程序的修订，包含拒绝后补正；人需 contract_write，机器权限与建草案相同 | 200 record；重算摘要、清空旧证据，旧意见留在审计 |
| GET /:id | 可选 ?version=，省略取最新 | 200 record |
| GET /:id/versions | 无 | 200 {items:[record,…]}，最新在前 |
| GET /:id/audit | 无 | 200 {items:[audit_log,…]}，按事件时间读取 detail |
| POST /:id/validate | {validation_artifacts:[存储索引 ID,…]}；重生成内容已变时先交新草案 | 200 record |
| POST /:id/submit-approval | 空体或 {} | 200 record |
| POST /:id/approve | {contract_hash,approved_by,reason}；approved_by 必须等于签名 sub | 200 record |
| POST /:id/reject | {reason} | 200 record |
| POST /:id/unfreeze | {contract_hash,category,text,confirmed:true} | 201 {old_version:record,new_version:record}，ETag 属新行 |
| POST /:id/regenerate | 空体或 {} | 200 record |
| POST /:id/regenerated | 与创建相同的草案 | 200 record |
| GET /:id/versions/:version | 必填 ?hash= | 200 {contract_id,version,hash} |

认证失败 401，权限不足 403；行或版本缺失（包括跨组织读取）404 CONTRACT_NOT_FOUND；状态、不可变边界、过期审批摘要、引用摘要不符及重复分配 409；行版本不匹配 412 VERSION_CONFLICT；缺 If-Match 428 PRECONDITION_REQUIRED；畸形请求、原因无效或验证未通过 400；未配置持久化 503；存储/事务错误 500。

A2 将页面设计的 id/status 映射到 contract_id/freeze_state，冻结记录取 approval，解冻来源取 unfreeze，历史取 items，来源/区块从 content 和 validation_artifacts 读取；Build Spec 继续走程序接口。十项完整度聚合、页面动画、引用任务计数留给真实消费端。

A2 可以先保存尚未补齐的草案。例如下列创建请求将得到 DRAFT、平台计算的 contract_hash 和 ETag，空的区块和指纹会在验证门列出缺项。

```json
{"program_id":"example","source_commit":"a84f978","hashes":{},"content":{"program_profile":{"entry":"cmd/app"}}}
```

人类使用既有登录凭证。受信组件通过 `signer.ContractServices().Issue(subject, kind, organizationID)` 签发专用凭证，权限取决于签名的 kind。审批请求为 `{"contract_hash":"<GET 返回的摘要>","approved_by":"<登录用户 ID>","reason":"已确认正确性、依赖能力及回滚证据"}`。解冻请求为 `{"contract_hash":"<冻结版本摘要>","category":"SOURCE_CHANGED","text":"上游入口提交更新，需要重新验证启动和回滚","confirmed":true}`。两者均使用对应 GET 的 If-Match，版本历史每项都是完整 record。

## 迁移、回滚与交付边界

contract_records、contract_validation_receipts 并入 allModels。Migrate 的同一 PostgreSQL 事务负责 AutoMigrate、既有对象迁移及冻结函数/触发器安装，ResetDB 从模型清单派生 TRUNCATE。旧库没有生命周期记录，无需回填。回退应用可保留表、触发器和审计以便重新部署；如经授权回收数据，先归档所有版本、验证登记和审计，再依次删除冻结触发器、两张 A1 表和冻结函数，保留通用 audit_logs。

节点 22 继续处理接入冻结快照；其快照导入 A1、Runner 的绑定及执行前失效复核属于 B1/后续。program_registry 的 EvolutionVersion、P6 验证契约、既有任务创建和 CorrectnessContract 的 POST /api/v1/contracts 独立工作。A2 页面、A3 Renderer、A6 BaselineJob 和十项完整度 UI 聚合均由各自阶段交付。

## 施工交付与验收记录

后端代码与回归用例已编写。本任务无前端改动。对外新增本页列出的 A1 HTTP 契约、错误码和 ETag；A2 按字段映射接入。以下各行的运行结果见 `docs/governance/a1-acceptance-report.md`；本地已运行并记录回执。

| 判据 | 测试对象与入口 | 运行结果 |
|---|---|---|
| 合法与非法状态/动作、人机授权、原因、版本和引用 | internal/contract/lifecycle_test.go 的 TestLifecycleTransitions、TestUnfreezeAuthority、TestContractServiceAuthority、TestContractUnfreezeReason、TestContractVersionAndReference | ✅ 已运行 |
| 五项权限与既有审计权限 | internal/rbac/rbac_test.go 的 TestLifecycleRolePermissions | ✅ 已运行 |
| 两表迁移与清理、版本唯一、JSONB 精度与摘要绑定 | internal/store/db_test.go 的 TestMigrateCreatesAllTables，contract_repository_test.go 的 TestContractVersionStorage、TestContractDigestBinding、TestContractValidationReceiptIdentity | ✅ 已运行 |
| CAS 两次到达真实 UPDATE 仅一次提交；FROZEN 原行 UPDATE/DELETE 抛指定 SQLSTATE | TestContractStateCAS、TestFrozenContractDatabaseGuard | ✅ 已运行 |
| 并发解冻只有一个新版本，父行持有 FOR UPDATE 锁 | TestConcurrentContractUnfreeze、TestContractUnfreezeLocksParent（独立连接 NOWAIT） | ✅ 已运行 |
| 状态/产物 UUID 登记/审计同事务，外层回滚无孤立事件 | TestContractAuditRollback（真实 PG 约束拒绝审计插入及独立外层回滚） | ✅ 已运行 |
| 原始文件与报告摘要重算，损坏、伪造/重复报告、缺来源、缺区块、失败结论均拒绝 | TestContractValidationEvidence、TestContractEvidenceRecheckedAtApproval、TestContractValidationReceiptIdentity | ✅ 已运行 |
| 双签名域、HTTP 全流程、两任务引用、版本历史、拒绝后补正、重新验证、审计字段和错误码 | internal/controlplane/contract_lifecycle_test.go 的 TestContractLifecycleHTTP、TestContractHTTPRejectionsAndReview、TestContractConcurrentApprovalHTTP | ✅ 已运行 |
| 对外字段集及逐字段消费说明 | TestContractWireFieldConsumers | ✅ 已运行 |

上述用例归属普通 Go 包测试入口。store 使用 TestDSN，controlplane 使用 cpTestDB；仅连接不可用沿用 skip，迁移或断言失败由测试报错。构建、vet、gofmt、数据库迁移实跑、全仓回归与变异均已运行；结果见验收报告：38/38 变异红、受影响包全绿、全仓回归见报告 §4。
