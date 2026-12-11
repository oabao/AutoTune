# P3 候选协议骨架

## 范围与协议边界

模型提供参数草案。Agent 在 G2 从实际写集、冻结的参数 schema、任务契约及本轮评价配置构造可执行候选。外层采用 `adapter.CandidateChange`，与 `FrozenContract`、`AdmissionFacts`、`PayloadBinding` 同属中性协议层。控制面与 worker 均可消费，无须反向导入。参数内层继续用 `ParameterExecution.Configuration`。变更类别沿用 `AdmissionFacts.Kind`，具体载荷通过对应的 P2 执行摘要关联到信封。C0 扩展类型时应从实际变更生成同一组绑定，并对相应的具体载荷重建执行摘要。假设阶段的 `controlplane.CandidateChange` 是已有的五类内层表达。

本轮交付模型参数循环（含该循环的规则补量）到 worker 的路径。五类 DSL 与候选生成归 C0。对象关系迁移归 P4，分层验证契约治理归 P6。全局计划 §2 中 P2-release 已完成，P4、P5、P6 均在 P3 之后。

## 八项绑定

表内路径相对仓库根目录。校验列的短文件名 `candidate_change.go` 指 `internal/adapter/candidate_change.go`。worker 在 `internal/worker/executor.go:216` 调用同一校验函数。

| 信封 JSON / Go 类型 | 取值与生产者 | 消费者与缺失、非法判定 |
|---|---|---|
| `contract_version` / `*int` | 任务从注册数据冻结正文版本（`internal/controlplane/runner.go:226`、`internal/adapter/admission_gate.go:23`），构造器取其值（`candidate_change.go:41`） | `candidate_change.go:62` 对照冻结头与正文。缺字段、null、负数或版本不一致均报错。保留 P2 显式版本 0 |
| `contract_hash` / `string` | 同一快照的 Hash，算法为 `ContractHash`（`internal/adapter/evolution.go:305`），由 `candidate_change.go:42` 绑定 | `candidate_change.go:65` 对照冻结头、正文重算值及正文已填写的 Hash。缺失、伪造、正文漂移均报错 |
| `evaluator_config_id` / `string` | `internal/agent/agent.go:307` 取本轮参数评价配置 ID，由 `internal/optimizer/candidate_evaluator.go:34` 对目标指标、约束及各目标的生效阈值和来源求 SHA-256 | `candidate_change.go:70` 校验小写十六进制 SHA-256。评分入口 `internal/optimizer/candidate_evaluator.go:44` 对照实际配置。缺失、畸形或错配报错 |
| `rollback_protocol_version` / `int` | 平台给现行 `AssessRollback` 核验语义命名版本 1（`internal/adapter/rollback_verify.go:10`），由 `candidate_change.go:44` 装入 | `candidate_change.go:73` 拒绝缺失、0 或未知版本。通过后，worker 的实际回滚消费同一套语义（`internal/worker/executor.go:327`） |
| `level` / `EvolutionLevel` | `internal/adapter/admission_gate.go:158` 从参数执行形态产生 L1，`candidate_change.go:45` 取冻结事实 | `candidate_change.go:76` 要求合法且等于冻结层级。缺失、未知或错配报错 |
| `scopes` / `[]string` | `internal/adapter/admission_gate.go:160` 按实际写键读取冻结 schema 的 scope，`candidate_change.go:46` 取其集合 | `candidate_change.go:80`、`candidate_change.go:84` 拒绝空集合、词表外值或与事实不一致的集合 |
| `target_program_ids` / `[]string` | `internal/adapter/admission_gate.go:149` 取实际运行上下文 ProgramID，`candidate_change.go:47` 形成单元素集合 | `candidate_change.go:89` 对照 JobSpec.ProgramID。空集合、非法 ID、其他 ID 或多个不同目标报错。P4 出现真实可调度对象后可引入带类型的引用 |
| `dependency_prerequisites` / `[]string` | `internal/adapter/manifest.go:195` 声明执行期外部依赖，`candidate_change.go:48` 取候选适配器声明的快照 | `candidate_change.go:92`、`candidate_change.go:96` 拒绝缺字段、null 或非法裸 ID。`internal/worker/executor.go:233` 读取已解析适配器，`candidate_change.go:110` 对照集合。缺 manifest 或声明漂移报错。显式 [] 表示读到零条声明 |

## 评价、回滚与前置的取舍

`EvaluatedBest.Validate`（internal/controlplane/evaluator_gate.go:45）在推进全局最优前核验 CandidateID、EvaluationID、EvaluatorID、Verdict 与 EvidenceHash。`AcceptedVersion.Validate`（internal/controlplane/hypothesis_evidence.go:105）也读取事后凭据。候选创建时能确定的是即将调用的参数评价器及其配置。故字段名明确为 evaluator_config_id。保持评价入口实际遍历目标与约束的顺序（会影响首条失败原因），阈值使用同一 Goal 的生效值。以后若引入可选评价器实现，需要在选择器处绑定实现身份。冻结契约已有 VerificationByLevel，仍随契约 Hash 绑定。模型的 verification 文案不授予执行权限。

回滚版本描述回滚动作、状态核验、免核验声明和回滚结论。是否成功由实际回滚结果决定。新版 worker 发布 `candidate_change.v1`（`internal/worker/protocol.go:23`）。JobSpec 绑定时要求同一能力，领取作业沿原有匹配路径筛选（`internal/worker/worker.go:244`）。P2 的最低 worker 版本与门禁保留。旧作业沿原有执行身份校验。新作业的执行摘要覆盖信封，丢整封也会导致原摘要不匹配。

依赖前置只承诺候选冻结了哪些外部依赖声明。可用性继续由既有 SnapshotDependencies / GateDependencies 表达。空声明同样允许后续观测到真实依赖。PriorRequirement 是按层级和变更类型关联的知识先验，不能替代执行依赖，也不能预填成已满足的证明。P4/C0 若引入跨对象或跨候选的前置关系，须同时接入真实生产者与调度消费者。

## 不可变性与证据链

信封保存冻结头和事实的引用值，契约正文、实际写集、层级推导和准入决定均以 P2 为权威。构造、入队、claim 时复制引用字段。集合按字节序排序去重，缺失依赖数组与显式空数组分别编码为 null 与 []。canonical JSON 用固定结构体字段顺序、无 HTML 转义、无末尾换行。信封指纹是这些字节的小写 SHA-256。它标识绑定组合。一次具体候选执行另由 CandidateID 和 P2 PayloadHash 标识，同一信封可以约束不同的参数值。

模型响应经现有参数规整后形成 ParameterExecution。旧的无信封执行保持原 JSON 形状（新增字段使用 omitempty）。原 G2 先裁决，信封在申请预算前绑定。P3 扩展执行身份时须保留已冻结的原始载荷与事实，worker 从实际 JobSpec 重建执行身份。传输中删除或改动信封会触发 P2 的 BINDING_MISMATCH。P3 特有的协议错误返回具体字段名，并沿现有任务或 worker 错误通道上报。拒绝、执行及后续评价可由候选 ID 关联。协议字段及实际消费者须有独立的错误用例与 JSON 往返用例。

## 验收状态

工作目录为 `/home/ubuntu/zmb/x/x1/xx/xx1/rsi-platform-p3`（施工副本，无 `.git`）。用户给定基座为 main `bdd47e3`，实现提交为 `28761e0`。

> **验收后补记（2026-12-11）**：本机已在 `28761e0` 上完成 `gofmt`/`go build`/`go vet`、八项绑定 + 五个消费者的可编译变异、定点与全量回归；八项绑定 `missing/invalid` 与消费者负例全部按预期变红，未变异对照绿。结果与原始回执见 `docs/governance/p3-acceptance-report.md`。

## 验收用例与读取点

`internal/adapter/candidate_change_test.go:30` 的 `TestCandidateChangeBindings/<JSON 字段>/missing` 和 `.../invalid` 对应字段表每行的校验。各子用例修改一项，在完整的 G2 正样本上要求该字段自己的错误。补充用例 `TestCandidateChangeValidatesSources` 覆盖头与正文漂移、两侧同为非法层级或 scope，以及执行对象集合异常。

| 判据 | 用例 |
|---|---|
| 绑定集合的顺序、重数、逐项变化与 SHA-256 | `TestCandidateChangeFingerprint` |
| JSON 往返、克隆隔离、显式空声明、字段消费者 | `TestCandidateChangeSnapshots`、`TestCandidateChangeExplicitEmptyDependencies`、`TestCandidateChangeFieldConsumers` |
| 已变动的 G2 参数不得重新封装 | `TestCandidateChangeDoesNotResealDamagedPayload` |
| 实际评分配置变化时停止评分，匹配时保留正确性判定 | `TestBoundCandidateEvaluator` |
| 验证真实来源、归一化参数、G2 快照、claim JSON 和 worker 执行 | `TestJobSpecFourWrappers/agent_candidateJobSpec`（`tests/job_spec_wrappers_test.go:215` 与 `:217`） |
| 缺整封、替换评价 ID、依赖漂移、合法摘要中的未知回滚版本 | `TestWorkerCandidateChange` |
| 旧 worker 的作业匹配、升级后领取、队列与领取副本隔离 | `TestCandidateChangeWorkerNegotiation` |

施工交付限定于代码、测试和设计文档；施工时点未运行构建/测试/格式化/vet/变异。验收后补记：上述验证已在 `28761e0` 由本机完成，见 `p3-acceptance-report.md`。
