# P3 验收报告 —— 候选协议骨架（CandidateChange 外层协议）

- 日期：2026-12-11
- 验收对象：`28761e0`（P3 实现提交；基座 `bdd47e3` = P2 全部完成后的 main）
- 设计决策：`docs/governance/p3-candidate-protocol.md`（八项绑定的生产者/消费者/缺失判定）
- 环境：`go version go1.22.5 darwin/arm64`，`CGO_ENABLED=0`，`/Users/zmb/rsi-toolchain/go/bin/go`；测试 `-p 1 -count=1`，P6/Pulsar/StarRocks 闭端口自跳过

## 0. 结项四问

### ① 后端是否开发完成？

✅ 完成。

- 新增 `adapter.CandidateChange`（`internal/adapter/candidate_change.go`）：`contract_version`、`contract_hash`、`evaluator_config_id`、`rollback_protocol_version`、`level`、`scopes`、`target_program_ids`、`dependency_prerequisites` 八项绑定；构造 `NewCandidateChange`、校验 `Validate`、依赖核对 `CheckDependencies`、深拷贝 `Clone`、canonical JSON + `Fingerprint`。
- G2 参数循环：`FreezeParameters` 后、预算前 `BindCandidateChange`（`internal/agent/agent.go`）；评价前 `optimizer.EvaluateBoundCandidate` 复核 `evaluator_config_id`。
- Worker：`JobSpec` 新增 `CandidateChange`（omitempty）、`BindCandidateExecution` 复制并追加 `candidate_change.v1` 能力；`Executor.Execute` 在 apply 前 `Validate` + `CheckDependencies`；旧 worker（无该能力）不能领取带信封的作业。
- 原始回执：
  ```text
  CGO_ENABLED=0 go build ./...   → BUILD_EXIT=0
  CGO_ENABLED=0 go vet ./...     → VET_EXIT=0
  gofmt -l <本次 13 个 Go 文件>  → GOFMT_EXIT=0（施工方未格式化；本机 gofmt -w 后复检 0）
  ```
  Codex 施工时未运行构建/测试；本机完成格式化与全部验证。

### ② 前端是否开发完成？

⬜ **本任务无前端改动**（`git diff --name-only bdd47e3 28761e0 | grep -c '^web/'` = 0）。P3 是中性协议层，不涉及页面/路由/接口字段。

### ③ 对外契约是否变了？

⚠️ 已变（仅 worker 内部协议，HTTP API 未变）。

- `worker.JobSpec` JSON 新增可选字段 `candidate_change`（`omitempty`）；旧作业/旧响应形状不变。
- worker 注册能力新增 `candidate_change.v1`；带信封的作业要求 worker 声明该能力（旧 worker 无法领取）。
- `GET/PUT /api/v1/programs/...`、准入响应、HTTP 状态码**未变**。
- 设计文档 §八项绑定逐项列出 JSON 字段名与消费点。

### ④ 每条验收判据的结果

| 判据 | 结果 | 原始输出 |
|---|---|---|
| 八项绑定逐项缺失/非法均被拒绝（字段名出现在错误中） | ✅ 8/8 | `TestCandidateChangeBindings` 8 字段 × missing/invalid 全 PASS（/tmp/p3-adapter-tests.log） |
| 指纹稳定 + 集合顺序/重数归一 + 任一绑定变化指纹变化 | ✅ | `TestCandidateChangeFingerprint`（8 个字段各自变化子用例）PASS |
| 快照/深拷贝/JSON 往返/显式空依赖/字段消费点冻结 | ✅ | `TestCandidateChangeSnapshots`、`TestCandidateChangeExplicitEmptyDependencies`、`TestCandidateChangeFieldConsumers`、`TestCandidateChangeValidatesSources` 全 PASS |
| 已有 P2 载荷被改后不得重新封装 | ✅ | `TestCandidateChangeDoesNotResealDamagedPayload` PASS |
| 评价配置身份：匹配时保留正确性判定，metric/constraint/threshold 变化必须停止评分 | ✅ | `TestBoundCandidateEvaluator` 4 子用例 PASS（/tmp/p3-optimizer-test.log） |
| Worker 往返/篡改/依赖漂移/未知回滚版本（摘要匹配） | ✅ | `TestWorkerCandidateChange` 5 子用例 PASS（/tmp/p3-worker-tests.log） |
| 旧 worker 不能领取带信封作业；升级后可领取；claim 副本隔离 | ✅ | `TestCandidateChangeWorkerNegotiation` PASS |
| 模型参数候选从 G2 到 claim 的绑定保持（真实四入口） | ✅ | `TestJobSpecFourWrappers` 5 子用例 PASS（/tmp/p3-wrappers-test.log）；新增 `requireModelCandidateChange` 校验指纹、目标、作用域、依赖与配置 |

## 1. 变异验证（八项绑定 + 五个消费者，独立 worktree）

在 `/Users/zmb/study/rsip-p3-mut`（detach `28761e0`）逐项单点变异，变异体均可编译：

```text
MUT_Bind_contract_version            RC=1 fails=4
MUT_Bind_contract_hash               RC=1 fails=4
MUT_Bind_evaluator_config_id         RC=1 fails=4（改为 `if false && (...)`，imports 保留）
MUT_Bind_rollback_protocol_version   RC=1 fails=4
MUT_Bind_level                       RC=1 fails=4
MUT_Bind_scopes                      RC=1 fails=4
MUT_Bind_target_program_ids          RC=1 fails=4
MUT_Bind_dependency_prerequisites    RC=1 fails=4（同上，条件置假）
MUT_Consumer_CheckDependencies       RC=1 fails=2（changed_manifest 红）
MUT_Consumer_EvaluateBound           RC=1 fails=4（metric/constraint/threshold 红）
MUT_Consumer_BindGuard               RC=1 fails=1（DamagedPayload 红）
MUT_Consumer_ForCandidateChange      RC=1 fails=1（Negotiation 红）
MUT_Consumer_ExecutorValidate        RC=1 fails=2（unsupported_version_with_matching_digest 红）
CONTROL_ADAPTER_RC=0
CONTROL_WORKER_RC=0
```

样例：`contract_version/missing` 在被删检查后得到 `got <nil>`；`EvaluateBoundCandidate` 去掉身份比较后按不同 constraint/threshold 继续评分（红）。**八项绑定与五个消费者均为承重检查**。变异 worktree 已清理。

## 2. 回归

### 定向包（全绿）

```text
go test -p 1 ./internal/adapter ./internal/optimizer ./internal/worker ./internal/agent ./tests
→ 全部 ok（/tmp/p3-test1.log）
```

P2 已验收的包（`adapter`/`controlplane`/`worker`/`agent`/`tests`）在上述回归中保持绿。

### 全量 `./internal/... ./cmd/... ./tests/...`

`REGRESSION_EXIT=1`，3 组失败均已归属为**既有/环境问题**，与 P3 无关：

| 失败 | 归属证据 |
|---|---|
| `internal/llm TestConfigFromEnv_Unset` | 本机 shell 设置了 `ANTHROPIC_BASE_URL`，`ConfigFromEnv` 按其既有回退返回 ok；`env -u ANTHROPIC_BASE_URL -u ANTHROPIC_AUTH_TOKEN -u ANTHROPIC_MODEL go test ./internal/llm` → ok。P3 对 `internal/llm` 零改动。 |
| `tests/agentwiring TestSourceOptimizationMetricsIndependentOfCandidatePollution` | AGENTS 规则 6b 记录的负载敏感 flake；在 P2-fix1 基线 `9c2ef41` 上同样失败（/tmp/p2fix1-base-agent.log）。 |
| `tests/controlplanewiring TestEndToEndRealProgramWithRealAdapter` / `TestEndToEndThroughProductionAssembly` | 在 **P3 之前基线 `bdd47e3` + `bin/go-demo`** 的独立 worktree 上同样复现 `DECLARATION_INVALID: 冻结契约 Version/Hash 与契约正文不一致`（/tmp/p3-base-e2e.log）；此前 worktree 缺 `bin/go-demo` 时该用例被 `t.Skip`，故未暴露。 |

## 3. 设计决策与遗留

- **Evaluator ID 的取值**：事后凭据 `EvaluatorID` 只在评价后存在；候选创建时可确定的是即将调用的参数评价器配置。故字段名为 `evaluator_config_id`，内容 = 目标指标顺序、约束顺序、各指标生效阈值与来源的 canonical SHA-256（`optimizer.Goal.EvaluatorConfigID`）；评价前再次计算并比对，配置变化即停止评分。
- **回滚协议版本**：`RollbackProtocolVersion = 1` 命名现行 `AssessRollback` 的判定/核验语义（`internal/adapter/rollback_verify.go`）；worker 在执行前校验，未知版本拒绝。
- **目标 Object 集合**：P4 未做对象抽象，本任务用 `target_program_ids` 的单元素集合，`Validate` 拒绝多目标/空目标；P4 出现真实可调度对象后可替换为带类型引用。
- **依赖前置**：取候选适配器 `Manifest.Dependencies` 的冻结快照；worker 侧 `CheckDependencies` 对照已解析适配器的声明。可用性观测仍归 `GateDependencies`；`PriorRequirement` 是知识先验，不能替代执行依赖。
- **遗留**：五类 DSL/C0 候选生成不在本任务；P4 对象抽象、P5 知识先验消费、P6 分层验证契约治理均未触碰；P2-fix1 的 JS 程序级 once/serve、Pulsar 六项对账仍为既有遗留。

## 4. 结论

P3 的八项绑定、指纹/快照、评价配置身份、worker 往返/协商与四入口集成均有原始回执；八项绑定与五个消费者的承重性由可编译变异证明。**P3 ✅ 完成（可合并）**。

## 5. 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/p3-adapter-tests.log`、`/tmp/p3-optimizer-test.log`、`/tmp/p3-worker-tests.log`、`/tmp/p3-wrappers-test.log` | 定点测试 verbose 输出 |
| `/tmp/p3-test1.log`、`/tmp/p3-regression.log` | 定向包与全量回归 |
| `/tmp/p3-mut-*.log` | 8 绑定 + 5 消费者变异与对照 |
| `/tmp/p3-base-e2e.log` | 基线 `bdd47e3` 的 controlplanewiring 复现 |
| `/tmp/p3-build.out`、`/tmp/p3-vet.out`、`/tmp/p3-gofmt.out` | build/vet/gofmt 回执 |
