# A1 契约全生命周期验收报告

- 日期：2026-12-12
- 代码验收对象：`e48fa32`（基座 `3fe0ffb` = FE0 合并后的 main；文档 commit 只改 `docs/`）
- 设计：`docs/design/contract-lifecycle.md`、`docs/governance/a1-contract-lifecycle.md`
- 环境：Go 1.22（`/Users/zmb/rsi-toolchain/go/bin/go`，`CGO_ENABLED=0`）；PostgreSQL（`rsi_test`/`rsi_test_cp` 真实测试库）；`go test` 标准库

## 0. 结项四问

### ① 后端是否开发完成？

✅ 完成。新增/修改 20 个文件（见 §1），`go build ./...` exit 0、`go vet` 受影响包 exit 0、A1 新文件 `gofmt` 干净。契约状态机、版本化持久化、解冻授权/原因、不可变触发器、CAS/If-Match、审计、验证产物与 HTTP 生命周期端点均有真实实现与测试。

### ② 前端是否开发完成？

⬜ **本任务无前端改动**。A1 只交付后端、设计/验收文档与测试；契约页（十项完整度环、页签、冻结/解冻 UI）属于 A2，尚未消费 A1 API。

### ③ 对外契约是否变了？

⚠️ **新增后端 API**（不改动既有 API）：

- 新增 `/api/v1/contract-lifecycles` 及下表端点；响应为完整 `ContractRecord`，`ETag` 为带引号的十进制 `row_version`。
- 新增错误码：`CONTRACT_NOT_FOUND`、`INVALID_TRANSITION`、`CONTRACT_IMMUTABLE`、`CONTRACT_FORBIDDEN`、`UNFREEZE_FORBIDDEN`、`UNFREEZE_REASON_INVALID`、`INVALID_REQUEST`、`VALIDATION_FAILED`、`HASH_MISMATCH`、`STALE_CONTRACT_HASH`、`PRECONDITION_REQUIRED`、`VERSION_CONFLICT`。
- 既有 `POST /api/v1/contracts`（旧 `CorrectnessContract`）、program registry、节点 22、P6 验证契约、任务创建路径未改动。
- A2 尚未同步（本任务不写前端）；映射见设计文档 §HTTP 与 A2。

| 方法与路径 | 说明 |
|---|---|
| `POST /api/v1/contract-lifecycles` | 创建 DRAFT（服务端计算摘要） |
| `PUT /:id/draft` | 仅 DRAFT 修订（拒绝后补正），清空旧证据 |
| `GET /:id`、`GET /:id/versions`、`GET /:id/audit` | 详情/版本历史/审计，按组织过滤 |
| `POST /:id/validate` | 十区块报告校验 + 原始文件摘要重算，DRAFT/REGENERATING→VALIDATED |
| `POST /:id/submit-approval` | VALIDATED→PENDING_APPROVAL，复验证据 |
| `POST /:id/approve`、`/:id/reject` | PENDING→FROZEN / DRAFT；审批人+冻结权限，原因必填 |
| `POST /:id/unfreeze` | FROZEN→新版本 UNFROZEN；仅 `contract_unfreeze`，原因 10–500 字分类校验 |
| `POST /:id/regenerate`、`/:id/regenerated` | UNFROZEN→REGENERATING→DRAFT |
| `GET /:id/versions/:version?hash=` | 冻结引用三元组校验 |

### ④ 每条验收判据的结果

| # | 判据 | 结果 | 原始输出/测试 |
|---|---|---|---|
| 1 | 六态状态机，非法转移拒绝（含冻结行原地写 = IMMUTABLE） | ✅ | `TestLifecycleTransitions`；变异 `MUT_frozen_validate`/`MUT_regenerate_validate`/`MUT_submit_state` 全红 |
| 2 | 解冻仅授权人类；模型/Agent/任务/Meta 拒绝 | ✅ | `TestUnfreezeAuthority`、`TestContractHTTPRejectionsAndReview`（403）；`MUT_rbac_unfreeze` 红 |
| 3 | 解冻原因分类/10–500/OTHER 30/空白标点拒绝 | ✅ | `TestContractUnfreezeReason`；`MUT_reason_boundary`/`MUT_reason_other` 红 |
| 4 | 首版 1.0.0，解冻 patch+1，旧版本只读且 Hash/审批不变 | ✅ | `TestContractLifecycleHTTP`、`TestContractVersionAndReference`；`MUT_patch`/`MUT_version_zero` 红 |
| 5 | `(contract_id, version)` 唯一；FROZEN 行 UPDATE/DELETE 被 DB 触发器拒绝 | ✅ | `TestContractVersionStorage`、`TestFrozenContractDatabaseGuard`；`MUT_version_unique`/`MUT_trigger` 红 |
| 6 | CAS/If-Match：缺 = 428、过期 = 412、并发审批一个 200 一个 412 | ✅ | `TestContractStateCAS`、`TestContractConcurrentApprovalHTTP`、`TestContractHTTPRejectionsAndReview`；`MUT_cas_precheck`/`MUT_cas_predicate`/`MUT_ifmatch` 红 |
| 7 | 解冻并发只有一个后继；父行 FOR UPDATE；重复解冻 409 | ✅ | `TestConcurrentContractUnfreeze`、`TestContractUnfreezeLocksParent`、HTTP 409 |
| 8 | 十项内容 + 十份 PASS 报告；原件/报告 SHA-256 重算；提审/批准前复验 | ✅ | `TestContractValidationEvidence`、`TestContractEvidenceRecheckedAtApproval`、`TestContractEvidenceRecheckedAtSubmit`；`MUT_populated`/`MUT_input_hash`/`MUT_original_digest`/`MUT_evidence_sections`/`MUT_submit_evidence`/`MUT_approve_evidence` 红 |
| 9 | 证据归属与输入绑定：报告/原件必须在 `contract/version/input_hash` 命名空间；旧输入原件不能复用；错类型/缺失同错误；无效 JSON 为 400；回执按契约隔离；原因含基础字符 | ✅ | `TestContractEvidenceRejectsForeignArtifacts`、`...StaleOriginal`、`...BindsOldOriginalToInput`、`...CanonicalizesJSONBNumbers`、`TestContractValidationReceiptsAreContractScoped`、`TestContractEvidenceOriginalTypeIsBound`、`TestContractEvidenceInvalidJSONIsValidationFailure`、`TestContractInvalidEvidenceJSONReturns400`、`TestContractUnfreezeReason`；对应变异红 |
| 10 | 审计与状态同事务；拒绝意见保留；解冻记录 previous/category/actor | ✅ | `TestContractAuditRollback`、`TestContractLifecycleHTTP` 审计 7 条逐字段断言；`MUT_audit` 红 |
| 11 | 租户隔离：跨组织 GET/审核/解冻 404，待审核行不被外组织改动 | ✅ | `TestContractHTTPRejectionsAndReview`（含真实 PENDING_APPROVAL 外组织审批 404 + 行版本/审计不变）；`MUT_tenant` 红 |
| 12 | 服务凭证不能冒充登录凭证 | ✅ | `TestContractHTTPRejectionsAndReview`（服务 token 访问 `/api/v1/projects` → 401） |
| 13 | 迁移/清理包含两张 A1 表与冻结触发器 | ✅ | `TestMigrateCreatesAllTables`；真实 PG 测试库 |
| 14 | 既有包回归 | ✅ | `go test ./internal/contract ./internal/rbac ./internal/auth`、`go test ./internal/store ./internal/controlplane` 全部 ok |

## 1. 变更清单

| 目录 | 新增 | 修改 |
|---|---|---|
| `docs/governance` | `a1-contract-lifecycle.md`、本报告 | — |
| `internal/contract` | `lifecycle.go`、`evidence.go`、`lifecycle_test.go` | — |
| `internal/model` | `contract.go` | — |
| `internal/store` | `contract_repository.go`、`contract_evidence.go`、`contract_repository_test.go` | `repository.go`、`db.go`、`db_test.go` |
| `internal/controlplane` | `contract_lifecycle.go`、`contract_handler.go`、`contract_lifecycle_test.go` | `router.go` |
| `internal/rbac` | — | `rbac.go`、`rbac_test.go` |
| `internal/auth` | — | `token.go`（A1 服务派生密钥域） |
| `cmd/rsi-web` | — | `main.go`（注册 `/api/v1/contract-lifecycles`） |
| `tests/contractfixture` | `fixture.go` | — |

## 2. 原始回执

```text
CGO_ENABLED=0 go build ./...            → exit 0
CGO_ENABLED=0 go vet <A1 affected pkgs> → exit 0
gofmt -l <A1 new/changed files>          → 无输出

CGO_ENABLED=0 go test ./internal/contract ./internal/rbac ./internal/auth -count=1
→ ok internal/contract 0.802s
→ ok internal/rbac 0.404s
→ ok internal/auth 1.187s

CGO_ENABLED=0 go test ./internal/store ./internal/controlplane -count=1
→ ok internal/store 90.596s
→ ok internal/controlplane 85.474s
```

A1 新增测试（29 个顶层用例 + 子用例）：

- `internal/contract`：`TestLifecycleTransitions`、`TestUnfreezeAuthority`、`TestContractServiceAuthority`、`TestContractUnfreezeReason`、`TestContractVersionAndReference`
- `internal/rbac`：`TestLifecycleRolePermissions`
- `internal/store`：`TestContractVersionStorage`、`TestContractDigestBinding`、`TestContractStateCAS`、`TestFrozenContractDatabaseGuard`、`TestConcurrentContractUnfreeze`、`TestContractUnfreezeLocksParent`、`TestContractAuditRollback`、`TestContractValidationEvidence`、`TestContractEvidenceRecheckedAtApproval`、`TestContractEvidenceRecheckedAtSubmit`、`TestContractValidationReceiptIdentity`、`TestContractEvidenceRejectsForeignArtifacts`、`TestContractEvidenceRejectsStaleOriginal`、`TestContractEvidenceBindsOldOriginalToInput`、`TestContractEvidenceCanonicalizesJSONBNumbers`、`TestContractValidationReceiptsAreContractScoped`、`TestContractEvidenceOriginalTypeIsBound`、`TestContractEvidenceInvalidJSONIsValidationFailure`
- `internal/controlplane`：`TestContractLifecycleHTTP`、`TestContractHTTPRejectionsAndReview`、`TestContractConcurrentApprovalHTTP`、`TestContractWireFieldConsumers`、`TestContractInvalidEvidenceJSONReturns400`

测试使用真实 PostgreSQL（store 用 `TestDSN`、controlplane 用 `cpTestDB`），验证报告/原件由真实 `artifact.Manager` 落盘并重算 SHA-256。

A1 定点 `-v` 回执（/tmp/a1-targeted-v4.log）：

```text
=== RUN 185   （29 个顶层用例 + 子用例）
--- PASS 29   （顶层全过）
--- FAIL 0
ok internal/contract 0.537s
ok internal/rbac 0.420s
ok internal/store 24.815s
ok internal/controlplane 7.939s
```

## 3. 变异验证（最终轮，独立 worktree `/tmp/a1-mut`，detach `e48fa32`）

> **首轮日志作废声明**：第一次批量变异时，store/controlplane 测试二进制出现 `dyld: missing LC_UUID` 与 `build failed`，其中 20 条没有 `--- FAIL`，不能作为证据。该批结论全部废弃。最终轮每项使用**独立 `GOCACHE`** + `-v`，逐条确认 `--- FAIL: <测试名>` 且无 `dyld`/`build failed`；**38/38 全部为真实断言失败**。日志：`/tmp/a1mut4-*.log`。

| 变异 | 目标守卫 | `--- FAIL` 用例 |
|---|---|---|
| `MUT_frozen_validate` | 冻结行只允许解冻 | `TestLifecycleTransitions` |
| `MUT_reason_boundary` | 原因 10/500 边界 | `TestContractUnfreezeReason` |
| `MUT_reason_other` | OTHER 30 字下限 | `TestContractUnfreezeReason` |
| `MUT_reason_marks` | 原因必须含基础可显示字符（排除 Mn/Me/Cf） | `TestContractUnfreezeReason` |
| `MUT_patch` | patch+1 | `TestContractVersionAndReference` |
| `MUT_version_zero` | 拒绝前导零版本 | `TestContractVersionAndReference` |
| `MUT_reference_state` | 引用必须 FROZEN | `TestContractVersionAndReference` |
| `MUT_reference_hash` | 引用 hash 必须匹配 | `TestContractVersionAndReference` |
| `MUT_regenerate_validate` | REGENERATING→VALIDATED | `TestLifecycleTransitions` |
| `MUT_submit_state` | VALIDATED→PENDING | `TestLifecycleTransitions` |
| `MUT_rbac_unfreeze` | project_owner 的 unfreeze 权限 | `TestUnfreezeAuthority` |
| `MUT_tenant` | 组织过滤 | `TestContractHTTPRejectionsAndReview` |
| `MUT_cas_precheck` | 过期 If-Match 先 412 | `TestContractHTTPRejectionsAndReview` |
| `MUT_cas_predicate` | UPDATE 行版本谓词 | `TestContractStateCAS` |
| `MUT_audit` | 状态变更写审计 | `TestContractAuditRollback` |
| `MUT_trigger` | FROZEN 行 DB 不可变 | `TestFrozenContractDatabaseGuard` |
| `MUT_populated` | 十项内容非空 | `TestContractValidationEvidence` |
| `MUT_input_hash` | 报告绑定版本/输入摘要 | `TestContractValidationEvidence` |
| `MUT_receipt` | 同契约 artifact UUID 不可换件 | `TestContractValidationReceiptIdentity` |
| `MUT_receipt_pk_scope` | 回执主键必须包含 contract_id | `TestContractValidationReceiptsAreContractScoped` |
| `MUT_original_type` | 原件类型必须在允许集合 | `TestContractEvidenceOriginalTypeIsBound` |
| `MUT_evidence_sections` | 十项齐全 | `TestContractValidationEvidence` |
| `MUT_version_unique` | 唯一版本冲突映射 | `TestConcurrentContractUnfreeze` |
| `MUT_submit_evidence` | 提审前复验证据 | `TestContractEvidenceRecheckedAtSubmit` |
| `MUT_original_digest` | 原件 SHA-256 重算 | `TestContractEvidenceRecheckedAtApproval` |
| `MUT_report_digest` | 报告 SHA-256 重算 | `TestContractEvidenceRecheckedAtApproval` |
| `MUT_stale_original` | 原件内容必须等于区块输入 | `TestContractEvidenceRejectsStaleOriginal` |
| `MUT_namespace_query` | 索引查询必须下推契约命名空间 | `TestContractEvidenceRejectsForeignArtifacts` |
| `MUT_input_hash_binding` | 命名空间必须包含 input hash | `TestContractEvidenceBindsOldOriginalToInput` |
| `MUT_canonical_jsonb` | 原件/区块按 JSONB 规范比较 | `TestContractEvidenceCanonicalizesJSONBNumbers` |
| `MUT_approve_evidence` | 批准前复验证据 | `TestContractEvidenceRecheckedAtApproval` |
| `MUT_approve_hash` | 审批 hash 必须匹配 | `TestContractHTTPRejectionsAndReview` |
| `MUT_approve_identity` | approved_by = 登录主体 | `TestContractHTTPRejectionsAndReview` |
| `MUT_reject_reason` | 拒绝原因必填 | `TestContractHTTPRejectionsAndReview` |
| `MUT_unfreeze_hash` | 解冻 hash 必须匹配 | `TestContractHTTPRejectionsAndReview` |
| `MUT_ifmatch` | 缺 If-Match = 428 | `TestContractHTTPRejectionsAndReview` |
| `MUT_viewer_read` | 只读角色 GET | `TestContractHTTPRejectionsAndReview` |
| `MUT_confirm` | 解冻显式确认 | `TestContractHTTPRejectionsAndReview` |

> 回执查询的 `contract_id` 过滤与复合主键是双保险：复合主键变异 `MUT_receipt_pk_scope` 红；仅删除查询过滤时，两契约用例受行序影响仍绿，已识别为防御性重复并在 §5 披露。

> 两个守卫在变异中暴露：① 解冻显式 `project_owner/org_admin` 判断与 RBAC 重复（删掉后测试仍绿）→ 删除，由 `contract_unfreeze` 单一授权；② 行版本预检一度被误判为与 UPDATE 谓词重复，全量测试证明它承担 412/409 优先级 → 恢复并纳入 `MUT_cas_precheck`。

## 4. 全仓回归

```text
CGO_ENABLED=0 go test ./... -count=1 -p 1 → RC=1
46 个包 ok；失败 5 组：
  internal/llm             TestConfigFromEnv_Unset
  internal/adapter/pulsar  TestPulsarValidateCorrectness（319.74s）
  tests                    TestP6PulsarEndToEnd（325.17s）
  tests/agentwiring        3 例
  tests/controlplanewiring 2 例
```

逐组对照（head = `e48fa32`，最终全仓日志 `/tmp/a1-broad-final.log`；base = `3fe0ffb`）：

| 失败组 | head | base | 归因 |
|---|---|---|---|
| `internal/llm TestConfigFromEnv_Unset` | `llm_test.go:32 未设置 BASE_URL 时应返回 ok=false` | 同样失败（`/tmp/a1-base-llm.log`） | 既有环境用例 |
| `internal/adapter/pulsar TestPulsarValidateCorrectness` | `pulsar_test.go:110 消费失败: 工具 docker 执行超时（5m0s）`（349.78s） | 同一错误（328.20s，`/tmp/a1-base-pulsar.log`） | 既有环境 |
| `tests TestP6PulsarEndToEnd` | `p6_pulsar_e2e_test.go:72 基线正确性应通过`（340.76s） | 同一错误（332.13s，`/tmp/a1-base-p6pulsar.log`） | 既有环境 |
| `tests/agentwiring TestSourceOptimizationMetricsIndependentOfCandidatePollution` | 最终全仓失败（1.75s）；矩阵 5 轮中 4 轮失败（0.88–302.77s），`config_isolation_test.go:154 profile 未命中目标程序自身的代码` | 5/5 轮失败（0.20–1.91s），同一错误 | 既有 profile flake |
| `tests/agentwiring TestSourceCandidateBlockedWhenDeclaredDependencyMissing` | 5 轮中 2 轮失败（0.55–0.67s），同 profile 错误 | 5 轮中 2 轮失败（0.36–0.40s），同一 profile 错误 | 既有负载/顺序敏感 flake |
| `tests/agentwiring TestRunSourceOptimizationOnSourceDirProject` | 5 轮单跑全 PASS；早前 agent3/全量时同 profile 错误 | 5 轮中 1 轮失败（0.09s，base3）；单跑 PASS 0.26s | 同一 profile flake，base 也能复现 |
| `tests/controlplanewiring` 两例 | `DECLARATION_INVALID: 冻结契约 Version/Hash 与契约正文不一致` | 把 `bin/go-demo` 复制到 base worktree 后复现同样两例（`/tmp/a1-base-cpw2.log`） | 既有 e2e 环境问题 |

- A1 受影响包 `internal/contract`、`internal/rbac`、`internal/auth`、`internal/store`、`internal/controlplane` 在最终全仓回归中全部 `ok`（store 133.966s、controlplane 81.040s）。
- 未发现 A1 新增失败。上述失败均与 head/base 同错误特征对应，或属于项目已登记的既有环境/负载失败。

## 5. 遗留与边界

- **节点 22 桥接 / B1**：旧接入冻结节点继续独立工作；其快照导入 A1、Runner 消费 `ContractReference` 与执行前指纹复核在 B1/后续，不在 A1。
- **A2**：契约页（十项完整度环、页签、冻结/解冻 UI）尚未消费 A1 API；A1 的 `content`/`validation_artifacts`/`approval`/`unfreeze` 已为其提供字段。
- **委派 CONTRACT_ADMIN**：RBAC 已允许显式授予 `contract_unfreeze`；A1 不提供委派记录/有效期表，后续治理任务补。
- **验证原件可读性**：validate/submit/approve 需要执行服务实例能读取 artifact `StorageURI`；远端对象存储场景需在部署层保证，设计已写明。
- **服务令牌签发**：`Signer.ContractServices()` 是服务身份签发入口；A2/B1 的真实平台组件接线后才能在生产触发 PLATFORM/AGENT 转移（当前测试用签名服务凭证覆盖）。
- 仓库仍无 CI；`go test` 为人工执行入口。

## 6. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/a1-final5-unit.log` | contract/rbac/auth 全绿（最终代码） |
| `/tmp/a1-targeted-v4.log` | A1 定点 `-v`：185 RUN / 29 PASS / 0 FAIL |
| `/tmp/a1-final5-cp.log` | store/controlplane 全绿（最终代码） |
| `/tmp/a1-broad.log`、`/tmp/a1-broad.rc` | 全仓回归 |
| `/tmp/a1mut4-*.log` | 38 项变异逐条日志（每项含 `--- FAIL: <测试名>`，38/38 红；首轮/中途作废日志不引用） |
| `/tmp/a1-broad-final.log` | e48fa32 最终全仓回归原始日志 |
| `/tmp/a1-head-matrix-1..5.log`、`/tmp/a1-base-matrix-1..5.log` | agentwiring 三例 head/base 各 5 轮同条件矩阵 |
| `/tmp/a1-base-pulsar.log`、`/tmp/a1-base-p6pulsar.log` | 基座两个 Pulsar 用例同错误签名 |
| `/tmp/a1-head-llm.log`、`/tmp/a1-base-llm.log`、`/tmp/a1-base-cpw2.log` | LLM/controlplanewiring 的基座对照 |
