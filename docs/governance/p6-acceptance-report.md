# P6 验收报告 —— 层级契约冻结机制

- 日期：2026-12-11
- 验收对象：`b654f4b`（P6 实现 `2a1c87d` + 测试补钉 `9012002`/`b654f4b`；批次基座 `1403a38` = P5 合并后的 main）
- 设计文档：`docs/governance/p6-layer-contracts.md`
- 环境：`go version go1.22.5 darwin/arm64`，`CGO_ENABLED=0`，`/Users/zmb/rsi-toolchain/go/bin/go`；测试 `-p 1 -count=1`；P6 闭端口自跳过（`PULSAR_ADMIN_URL=http://127.0.0.1:1`、`STARROCKS_DSN=root@tcp(127.0.0.1:1)/`）

## 0. 结项四问

### ① 后端是否开发完成？

✅ 完成。53 文件（42 修改 + 11 新增；+2238/−123）：

- **验证契约**：`adapter.VerificationContract`（ID/version/level/changes/targets/evidence/correctness/method/min_rounds/metric_effects），五个内置定义 `verification.l1.default` … `verification.l5.modules`（`internal/adapter/verification.go`）。
- **解析与自校验**：`EvolutionContract.ResolveVerification` + `ValidateDeclaration`：未知/空/未覆盖 MaxLevel/层级错配均拒绝；`ApprovedVerification` 记录与被批准正文摘要绑定（`internal/adapter/{verification,evolution}.go`）。
- **冻结绑定**：`FreezeVerification` 生成 `FrozenVerification`（Build/Layers/EvaluatorID/MetricEffects）与 `verification_hash`；任务创建时写入 `optimization_tasks.frozen_verification`；`FrozenContract`、`PayloadBinding`、`CandidateChange`、`JobSpec` 全链路携带并在执行/评价前复核（`internal/controlplane/{runner,persist}.go`、`internal/worker/{job,executor,dispatcher,protocol}.go`、`internal/adapter/{evolution,admission_gate,candidate_change}.go`）。
- **候选不可改**：任务请求、只读预筛、模型提议均以 `DisallowUnknownFields` 拒绝 level/verification_id/阈值/轮次/统计方法等覆盖；模型只能原样回显分配到的 `target_contract_id`（`internal/controlplane/verification_input.go`、`internal/agent/verification_input.go`）。
- **新验证方式**：`POST /api/v1/programs/:id/verification-approvals` 走 `ActionApprove` + If-Match CAS；普通 PUT 不得写审批记录；已批准定义与摘要不一致/权限不足分别返回 400/403/412/428（`internal/controlplane/verification_approval.go`）。
- **评价消费**：evaluator 按冻结契约执行正确性检查、统计方法、最少轮次与实际效应阈值；旧任务/旧 JobSpec 无快照时走原协议（`internal/optimizer/{verification,evaluator,practical_effect}.go`）。
- **持久化/API**：`optimization_tasks.frozen_verification` 可空 JSONB；程序契约 GET/PUT 返回 `verification_contracts`/`verification_hashes`；worker 新增 `frozen_verification.v1` 能力（`internal/model/model.go`、`internal/controlplane/evolution_handler.go`、`internal/worker/protocol.go`）。

原始回执：

```text
CGO_ENABLED=0 go build ./...   → BUILD_EXIT=0
CGO_ENABLED=0 go vet ./...     → VET_EXIT=0
gofmt -l <P6 改动/新增 .go>    → GOFMT_EXIT=0（0 行输出）
```

施工方交付后本机修复 1 处编译错误（`internal/controlplane/service.go` 的 `goalFromModel(&goals[0])` 指针参数），并完成 gofmt；未改动设计语义。

### ② 前端是否开发完成？

✅ 完成（本任务有前端改动）：

- `web/src/api/types.ts`：`VerificationContract`、`approved_verification`、`verification_contracts`/`verification_hashes`。
- `web/src/pages/projects/evolutionAdmission.ts`：契约详情展示层级绑定、版本、SHA-256、批准人或平台发布来源、统计方法与最少轮次。
- `web/tests/evolutionAdmission.test.ts`：新增验证契约展示用例。

原始回执：

```text
npm run test:evolution-admission → [SUMMARY] RUN=15 PASS=15 FAIL=0
npm run test:task-object         → pass 4 / fail 0
npm run test:knowledge-prior     → pass 2 / fail 0
npm run build                    → exit 0（tsc -b && vite build）
```

**Chrome 有头真机（真实后端）**：登录后打开 `/programs/go-demo`：

```text
url=http://127.0.0.1:8088/programs/go-demo
has_l1=true  has_l2=true  has_method=true  has_rounds=true  hash_count=2
对应验证契约  L1 → verification.l1.default v1 · ce32784d…ad160 · 平台内置 · bootstrap-welch.v1，至少 3 轮
             L2 → verification.l2.source v1 · ddfcbcc5…aa34d2 · 平台内置 · bootstrap-welch.v1，至少 3 轮
```

产物：`/tmp/p6-chrome-contract.png`、`/tmp/p6-chrome-contract.innerText.txt`、`/tmp/p6-chrome.out`。

### ③ 对外契约是否变了？

⚠️ 已变，但均为加字段/加可选接口，旧任务与旧客户端兼容：

| 契约 | 变化 | 兼容 |
|---|---|---|
| `EvolutionContract` JSON | 新增 `approved_verification,omitempty`；普通 PUT 写该字段被拒绝（须走审批 POST） | 旧契约无该字段，hash/语义不变 |
| 程序契约 GET/PUT 响应 | 新增 `verification_contracts`、`verification_hashes` | 旧字段与 `contract` 形状不变 |
| `POST /api/v1/programs/:id/verification-approvals` | 新增人工审批入口；权限/摘要/CAS 错误 403/400/412/428；成功 204 + ETag | 新入口，不影响旧调用 |
| `CandidateChange` JSON | 新增 `verification_hash,omitempty` | P3 八项绑定与旧信封形状不变 |
| `PayloadBinding` JSON | 新增 `verification_hash,omitempty` | 旧载荷省略该字段 |
| `JobSpec` / `FrozenContract` | 新增 `frozen_contract.verification` / `verification_hash`；worker 能力 `frozen_verification.v1` | 旧 worker 不能领取新 P6 作业；旧作业走原路径 |
| `optimization_tasks` | 新增可空 `frozen_verification` JSONB；任务 GET 不新增字段 | 旧行 NULL，旧任务原协议 |
| `GET /api/v1/programs/:id/evolution-contract` | 未知/未注册验证 ID 返回 400 `DECLARATION_INVALID` | 11 个内置程序均可解析；用户程序遗留未知 ID 见 §4 |

### ④ 每条验收判据的结果

| # | 判据 | 结果 | 原始输出/用例 |
|---|---|---|---|
| 1 | L1–L5 发布定义与内置 11 程序解析 | ✅ | `TestVerificationLayers` 5 层正例 + 4 负例；`TestRegisteredVerificationLayers` 11 程序（9 语言 × L1/L2 + 2 领域 × L1 = 20 项映射）全 PASS |
| 2 | 未知/空/缺 MaxLevel/层级错配拒绝 | ✅ | `TestVerificationLayers/{unknown,empty,missing_max,wrong_level}`；`AdmitCandidate` 返回 `DECLARATION_INVALID` |
| 3 | 快照不可漂移（摘要/层数/已批准正文/Build 深拷贝） | ✅ | `TestVerificationSnapshotIsolation` 8 子例（含 reseal 后的多余层）；`TestFrozenDefinitionFieldsAreReviewed` 10 字段逐一篡改；`TestVerificationBuildRulesDetached` |
| 4 | Worker 执行前复核（缺快照/层/候选头/绑定哈希/能力协商） | ✅ | `TestWorkerFrozenVerification` 8 子例：合法候选通过；6 类篡改均在解析 adapter 前拒绝；旧能力 worker 不能领取 P6 作业；缺快照错误文案实测 |
| 5 | 候选/请求/模型不能改验证标准 | ✅ | `TestTaskRejectsVerificationOverrides` 6 字段×2 形态；`TestAdmissionPreviewRejectsPolicyOverrides` 4 形态；`TestProposalRejectsVerificationOverrides` 7 字段×3 形态；`TestProposalCanOnlyReferenceAssignedContract`；`TestSourceVerificationProtectsTestAndReferenceFiles` |
| 6 | 审批身份/摘要/CAS/历史隔离 | ✅ | `TestVerificationApprovalAndTaskFreeze`（真实 DB/HTTP/RBAC/CAS，旧任务与新任务快照不同）；`TestVerificationApprovalRecordIntegrity` 3 子例 + 读路径；`TestApproveVerificationGuards`（权限/摘要内部守卫）；`TestVerificationResumeKeepsTaskAnchor` 4 子例；`TestCapturePreservesReviewedVerification` |
| 7 | 评价决定来自契约（阈值/轮次/正确性） | ✅ | `TestFrozenVerificationEvaluation`：同一 100→110 测量在 5% 契约判 `REGRESSION`、20% 判 `VALID`、4 轮契约对 3 轮判 `PROMISING`；foreign evaluator/task snapshot、changed definition 均拒绝；`TestSourceVerificationNeedsTestResult` 缺失/失败/成功测试结果对照 |
| 8 | 契约展示与 P3/P4/P5 兼容 | ✅ | 前端 `test:evolution-admission` 15/15 + Chrome；`TestJobSpecFourWrappers` 5 子例保留 P3 八项绑定；P6 定向 10 包全绿；全量回归见 §2 |
| 9 | 真实库迁移旧行不伪造 | ✅ | dev 库 77 条旧任务 `frozen_verification` 全 NULL；GET 契约返回 L1/L2 定义与摘要；审批 428/400 失败后 program_registry 未变（§3） |

## 1. 变异验证（独立 worktree）

在 `/Users/zmb/study/rsip-p6-mut`（detach `b654f4b`）逐项单点变异；每项先 `go build ./...` 确认变异体可编译，再跑定向测试，随后 `git restore` 并确认 `git status --porcelain` 为空。**25/26 变异体 BUILD_EXIT=0、TEST_RC=1**；1 项 `MUT_task_hash_eval` 仍绿，原因是 P3 `change.Validate` 在更深一层先拒绝了同一条件，属**冗余防御**（已在报告披露，不作为独立判据）。未变异基线 adapter/optimizer/worker 定向测试全绿。

| 变异 | 改动点 | 变红用例 |
|---|---|---|
| `MUT_resolve_unknown` | 未知验证 ID 回落内置定义 | `TestVerificationLayers` |
| `MUT_missing_max` | 去掉 MaxLevel 覆盖检查 | `TestVerificationLayers` |
| `MUT_digest` | 快照摘要比较置假 | `TestVerificationSnapshotIsolation` |
| `MUT_layers_count` | 去掉快照层数一致检查 | `TestVerificationSnapshotIsolation`（reseal 的多余层） |
| `MUT_approved_drift` | 去掉与已批准正文的摘要比较 | `TestFrozenDefinitionFieldsAreReviewed` |
| `MUT_evidence_gate` | 放过 L3–L5 专用证据缺失 | `TestVerificationScopeAndHigherLayerEvidence` |
| `MUT_change_kind` | 去掉变更类型检查 | `TestVerificationScopeAndHigherLayerEvidence` |
| `MUT_target_kind` | 去掉写对象检查 | `TestVerificationScopeAndHigherLayerEvidence` |
| `MUT_validate_method` | 放过未知统计方法 | `TestApprovedVerificationValidation` |
| `MUT_validate_evidence` | 放过空证据协议 | `TestApprovedVerificationValidation` |
| `MUT_validate_rounds` | 放过低于 3 轮 | `TestApprovedVerificationValidation` |
| `MUT_negative_effect` | 放过负阈值 | `TestApprovedVerificationValidation` |
| `MUT_reserved_id` | 允许覆盖内置 ID | `TestApprovedVerificationValidation` |
| `MUT_approval_permission` | 去掉审批权限检查 | `TestApproveVerificationGuards` |
| `MUT_approval_hash` | 去掉审批摘要检查 | `TestApproveVerificationGuards` |
| `MUT_task_strict` | 任务请求允许未知控制字段 | `TestTaskRejectsVerificationOverrides` |
| `MUT_proposal_strict` | 模型提议允许未知控制字段 | `TestProposalRejectsVerificationOverrides` |
| `MUT_preview_override` | 预筛允许覆盖验证定义 | `TestAdmissionPreviewRejectsPolicyOverrides` |
| `MUT_worker_snapshot` | 放过缺冻结快照的 P6 作业 | `TestWorkerFrozenVerification/missing_snapshot_message` |
| `MUT_eval_rounds` | 去掉最少轮次证据门 | `TestFrozenVerificationEvaluation` |
| `MUT_eval_goal` | 去掉冻结评价者身份比较 | `TestVerificationGoalRejectsForeignEvaluator` |
| `MUT_source_tests` | 放过缺失/失败的源码测试 | `TestSourceVerificationNeedsTestResult` |
| `MUT_build_clone` | Build 快照浅拷贝 | `TestVerificationBuildRulesDetached` |
| `MUT_approved_read_hash` | 读路径放过摘要不符的审批记录 | `TestVerificationApprovalRecordIntegrity` |
| `MUT_task_hash_eval`（绿） | 去掉评价入口的任务快照哈希比较 | 仍绿：P3 `change.Validate` 在更深一层先拒绝同一条件；保留为冗余快速失败，不单独计为承重判据 |

结论：五层解析、声明覆盖、快照摘要/层数/已批准正文、来源与写集、审批权限/摘要/读路径、候选覆盖拒绝、worker 缺快照、评价轮次/阈值/源码测试/构建快照、冻结评价者身份均有承重断言；每个变异体可编译，未变异基线绿。

## 2. 回归

### 定向包（全绿，`b654f4b`）

```text
go test -p 1 -count=1 ./internal/adapter ./internal/controlplane ./internal/optimizer \
  ./internal/worker ./internal/agent ./internal/replay ./internal/model \
  ./internal/benchmark ./internal/store ./tests
→ RC=0，10 包全部 ok（/tmp/p6-targeted-final.log）
```

P6 定点 verbose：**105 RUN / 105 PASS / 0 FAIL**（`/tmp/p6-verbose-final.log`），覆盖五层解析、11 个内置程序、快照篡改、候选越权、审批、worker、评价 A/B 与迁移用例。

### 全量 `./internal/... ./cmd/... ./tests/...`

`RC=1`；47 包 ok，2 组失败，均与 P6 无关：

| 失败 | 归属证据 |
|---|---|
| `tests/agentwiring TestSourceOptimizationMetricsIndependentOfCandidatePollution` | 基座 `1403a38` 单跑同样失败、同样文案「未定位到热点函数…profile 未命中目标程序自身的代码」（`/tmp/p6-base-agent.log`）；P3/P5 验收报告已登记为既有负载敏感 flake |
| `tests/controlplanewiring TestEndToEndRealProgramWithRealAdapter` / `TestEndToEndThroughProductionAssembly` | 基座 `1403a38` + `bin/go-demo` 同样 `DECLARATION_INVALID: 冻结契约 Version/Hash 与契约正文不一致`，第二例同为下游「装配链路没跑出指标」（`/tmp/p6-base-control.log`）；与 P3/P4 报告登记的既有缺陷一致 |

**负载披露**：第一次全量回归与 P6 dev 服务/Chrome 取证并行，另出现两个单跑可通过的负载敏感失败（`tests/agentwiring TestSourceCandidateBlockedWhenDeclaredDependencyMissing` HEAD 连跑 3 次 2 过 1 挂、基座单跑 PASS；`tests/optimizerwiring TestEngineRunNoDependenciesKeepsCandidatesInFront` HEAD/基座单跑均 PASS）。停止服务后在安静机器上重跑，结果即上表；P6 未引入新的确定性回归失败。

⇒ P6 未引入新的回归失败。


## 3. 真实库、API 与前端取证

`scripts/dev-server.sh start` 在 dev 库（docker `rsi-postgres` / `rsi`）执行真实 `store.Migrate`；服务 `HTTP=200`。直查：

```text
optimization_tasks.frozen_verification 列存在（jsonb）
旧任务 77 行全部 NULL（77/77）——未伪造冻结快照
GET /programs/go-demo/evolution-contract → verification_contracts L1/L2 + verification_hashes
L1 = verification.l1.default v1 · ce32784d…；L2 = verification.l2.source v1 · ddfcbcc5…
POST verification-approvals 无 If-Match → 428 PRECONDITION_REQUIRED
POST 带 If-Match + 伪造 reviewed_hash → 400 STALE_APPROVAL_HASH
审批失败后 program_registry.evolution_version 仍为 1，未写 approved_verification
```

Chrome 真实页面取证见 §0②（L1/L2 的 ID、版本、完整 SHA-256、平台内置、方法、最少轮次均显示）。

## 4. 设计决策与遗留

- **冻结粒度**：任务创建时冻结「程序契约 hash + 实际声明的逐层定义 + BuildSpec + 评价配置身份 + manifest 阈值」的整体快照；`FrozenContract.verification_hash` 与 `PayloadBinding.verification_hash` 指向任务快照，`CandidateChange.verification_hash` 指向本次实际层级定义。三者职责不同，旧任务不因新审批改变。
- **不可改验证标准**：候选/模型没有选择层级的字段；模型只能回显平台分配的 `target_contract_id`。未知控制字段在 JSON 解码期拒绝，写集在 G2/G3/源码执行前复核。
- **新验证方式**：只允许审批已声明的层级绑定新 ID；`VerificationContract.Validate` 固定 v1 证据/正确性/统计方法，真正新增算法或正确性协议必须先交付受信实现并发布新方法标识，不能只靠审批请求改一个字符串。
- **L3–L5**：五层定义已发布并可预绑定；专用证据采集器/正确性检查尚无生产者，执行门 `CheckFacts` 会拒绝——不伪造执行事实。
- **遗留**：A1 的完整契约生命周期（DRAFT/UNFROZEN/REGENERATING、十项契约内容、跨程序版本服务、解冻时间线）未做，触发条件是需要跨程序寻址或修改已冻结任务；用户程序若已有未注册的验证 ID，GET 契约会返回 400 `DECLARATION_INVALID`（内置 11 程序均不受影响）；模型响应启用 `DisallowUnknownFields`，未知元数据字段会被拒绝并走既有重试/规则兜底。
- **执行者**：本批全部验证为人工执行，仓库仍无 CI（AGENTS 规则 6b），不写「已验证（含执行者）」的自动兜底。

## 5. 结论

P6 的五层验证契约、声明解析、任务冻结、候选覆盖拒绝、审批与摘要/CAS、worker 执行前复核、evaluator 契约消费、旧任务兼容与前端展示均有原始回执与可编译变异证明；全量回归无 P6 新增失败。**P6 ✅ 完成（可合并）**。

## 6. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/p6-build.out`、`/tmp/p6-vet.out`、`/tmp/p6-gofmt-before.txt` | build/vet/gofmt 回执 |
| `/tmp/p6-targeted-final.log`、`/tmp/p6-verbose-final.log` | 定向包与 P6 定点 verbose（105 RUN / 105 PASS） |
| `/tmp/p6-regression-final.log`、`/tmp/p6-base-agent.log`、`/tmp/p6-base-control.log` | 全量回归与基座复现 |
| `/tmp/p6-mut-*.log`、`/Users/zmb/study/p6_mutation_driver.py` | 25/26 变异与基线对照 |
| `/tmp/p6-fe-evolution.log`、`/tmp/p6-fe-task.log`、`/tmp/p6-fe-knowledge.log`、`/tmp/p6-fe-build.log` | 前端测试与构建 |
| `/tmp/p6-chrome.out`、`/tmp/p6-chrome-contract.png`、`/tmp/p6-chrome-contract.innerText.txt` | Chrome 有头取证 |
| `/tmp/p6-approval-428.json`、`/tmp/p6-approval-400.json` | 审批 428/400 真实 HTTP 回执 |
