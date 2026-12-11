# P2-fix1 验收报告 —— 10 个内置 Adapter 的 CapabilityProfile 与契约能力可实现性检查

- 日期：2026-12-11
- 验收对象（代码/测试/施工报告所在提交）：`f7df1cff3980c4ddc91c8345077b401e33d1b267`（下称 `f7df1cf`；本报告与计划状态更新为其后的文档提交）
- 施工报告：`docs/governance/p2-fix1-implementation-report.md`（施工时点记录，其中「未运行」均指该时点；运行结果见本报告）
- 环境：`go version go1.22.5 darwin/arm64`，`CGO_ENABLED=0`，`/Users/zmb/rsi-toolchain/go/bin/go`；所有包测试 `-p 1 -count=1`；P6 / Pulsar / StarRocks 测试用闭端口环境（`PULSAR_ADMIN_URL=http://127.0.0.1:1`、`STARROCKS_DSN=root@tcp(127.0.0.1:1)/`）使其按既有逻辑 `t.Skip`，不伪造通过。

## 0. 结项四问

### ① 后端是否开发完成？

✅ 完成。

- 10 个内置 Adapter 的 `Describe().CapabilityProfile` 全部非 nil，十项分级逐项填写：`goadapter`、`pyadapter`、`cppadapter`、`javaadapter`、`jsadapter`、`csharpadapter`、`phpadapter`、`rustadapter`、`starrocks`、`pulsar`。
- 新增纯函数 `adapter.CheckCapabilityFeasibility(*Manifest) CapabilityFeasibility`（`internal/adapter/capability_feasibility.go`）：nil Manifest / nil Profile / 九个必填维度空串 / 非法枚举（含 Warmup）/ 组合或 Manifest 交叉矛盾 ⇒ `UNVERIFIED`；完整合法 ⇒ `VERIFIED`。
- `Registry.CapabilityFeasibility(programID)`（`internal/controlplane/resolve.go`）按主 Adapter（领域优先）投影。
- `DetermineChangeType`（`internal/controlplane/hypothesis_validation.go`）改用 `Effective*` 访问器，修掉 `""` 被当作允许的假绿方向；`ValidateHypothesis` 先分流 `CAPABILITY_UNVERIFIED`，再判变更类型。
- 原始回执：
  ```text
  $ CGO_ENABLED=0 go build ./...        → BUILD_EXIT=0（/tmp/p2fix1-final-build.log，0 字节）
  $ CGO_ENABLED=0 go vet ./...          → VET_EXIT=0（/tmp/p2fix1-final-vet.log，0 字节）
  $ gofmt -l <本次改动的 19 个 .go 文件> → GOFMT_EXIT=0（无输出；/tmp/p2fix1-final-gofmt.log）
  ```
  说明：施工方未运行 gofmt；本机首次检查发现 3 个文件未对齐，`gofmt -w` 格式化后复检为 0。

### ② 前端是否开发完成？

✅ 完成（本任务有前端改动）。

- `web/src/pages/projects/evolutionAdmission.ts`：`contractBadges` 改为消费后端 `feasibility`，仅当 `status === 'VERIFIED'` 且 `reason` 非空才显示「Adapter 能力已校验（VERIFIED）」；缺失/UNVERIFIED 仍显示「可实现性未校验（UNVERIFIED）」，不渲染成 PASS。
- `web/src/pages/projects/ProgramPage.tsx`：契约区块展示 `feasibility.reason`；PUT 响应无该字段时安全回退。
- `web/src/api/types.ts`：`EvolutionContractResponse.feasibility?` 为可选字段，兼容旧 GET 与 PUT。
- 原始回执：
  ```text
  $ cd web && npm run test:evolution-admission
  [SUMMARY] RUN=14 PASS=14 FAIL=0                            # /tmp/p2fix1-web-test.log
  $ cd web && npm run build
  ✓ built in 3.60s                                           # WEB_BUILD_EXIT=0
  ```
- Chrome 有头真机（Chrome for Testing，`headless:false`）：
  ```text
  go-demo    states=["declared","verified","unchecked"]  Adapter 能力已校验（VERIFIED）
  starrocks  states=["declared","verified","unchecked"]  Adapter 能力已校验（VERIFIED）
  ```
  截图与正文：`/tmp/p2fix1-ui-go-demo.png`、`/tmp/p2fix1-ui-go-demo.innerText.txt`、`/tmp/p2fix1-ui-starrocks.png`、`/tmp/p2fix1-ui-starrocks.innerText.txt`。页面同时显示原因「Adapter 能力分级声明完整且一致」，候选准入区仍为「未校验」。

### ③ 对外契约是否变了？

⚠️ 已变（新增只读字段，前端已同步）。

- `GET /api/v1/programs/:id/evolution-contract` 成功响应新增顶层对象：
  ```json
  "feasibility": { "status": "VERIFIED" | "UNVERIFIED", "reason": "string" }
  ```
- 契约正文、冻结 Hash、`evolution_version`、ETag、HTTP 状态码、准入响应（`/candidate-admission`）均未变。
- `PUT /api/v1/programs/:id/evolution-contract` 响应保持旧形状（省略 `feasibility`）；前端类型已标为可选并有「旧响应缺字段保持未校验」用例。
- 前端已同步（见 ②）；GET 集成测试 `TestEvolutionContractGETCapabilityFeasibility` 断言响应中的状态与原因。

### ④ 每一条验收判据的结果

| 判据 | 结果 | 原始输出 |
|---|---|---|
| 10 个内置 Adapter 十项分级填满且合法（`Validate` + `ValidateCapabilityProfile`） | ✅ 10/10 | `go test -v ./internal/adapter/bootstrap -run TestBuiltinCapabilityProfiles` → 10 个 `TestBuiltinCapabilityProfiles/<adapter>` 全 PASS（/tmp/p2fix1-cf-bootstrap.log） |
| 11 个内置程序的可实现性检查返回 `VERIFIED` 而非 `UNVERIFIED` | ✅ 11/11 | `go test -v ./tests -run TestBuiltinProgramCapabilityFeasibility` → go/py/cpp/java/csharp/js/js-serve/rust/php/starrocks/pulsar 全 PASS（/tmp/p2fix1-cf-accept.log） |
| 每项分级有独立变异用例（删掉该维度检查必须红） | ✅ 10/10 | 独立 worktree（`/Users/zmb/study/rsip-p2fix1-mut`，detach `f7df1cf`）逐项删除 `capability_feasibility.go` 的维度条目/`IsValidWarmupMode` 守卫 → 对应子用例全部 `RC=1`、`--- FAIL`；样例：`Build="": got {Status:VERIFIED ...}, want UNVERIFIED naming Build`（/tmp/p2fix1-mut-Build.log … /tmp/p2fix1-mut-Warmup.log） |
| 交叉校验与 nil 分流同样是承重检查 | ✅ 3/3 | 删除 `ValidateCapabilityProfile` 调用 ⇒ `inconsistent_manifest` 红；`m==nil` 分支删除 ⇒ `no_manifest` 红；`p==nil` 分支删除 ⇒ `no_profile` 红（/tmp/p2fix1-mut-CrossCheck.log、…-NilManifest.log、…-NilProfile.log） |
| 变异对照（未变异必须绿） | ✅ | 同一 worktree 复原后 `TestCapabilityFeasibility` → `ok`（/tmp/p2fix1-mut-Control.log） |
| §3.3.3 零值假绿方向修复 | ✅ | `TestDetermineChangeTypeUnknownMode`（PARAMETER/CONFIG/RUNTIME × 零值/非法）PASS；`TestHypothesisDivertsUnverifiedProfile`（目标维度合法、Rollback 缺失/非法仍先分流）PASS（/tmp/p2fix1-cf-cp.log） |
| 契约 GET 投影真实消费 | ✅ | `TestEvolutionContractGETCapabilityFeasibility/cpp-demo`（语言 Adapter 有声明）与 `/stub-domain-program`（领域 Adapter 无 Profile ⇒ UNVERIFIED）PASS（/tmp/p2fix1-cf-cp.log） |
| 前端三态 | ✅ | `RUN=14 PASS=14 FAIL=0`；Chrome 有头两程序 VERIFIED（见 ②） |

## 1. 回归

### 已跑的包（全绿）

```text
go test -count=1 -p 1 -timeout 600s \
  ./internal/adapter ./internal/adapter/bootstrap ./internal/controlplane \
  ./internal/benchmark ./internal/warmup ./tests
→ 全部 ok（/tmp/p2fix1-test1.log）

go test -count=1 -p 1 -timeout 900s ./internal/optimizer ./internal/agent
→ ok（/tmp/p2fix1-test2.log）

go test -count=1 -p 1 ./internal/adapter/{goadapter,pyadapter,cppadapter,javaadapter,jsadapter,csharpadapter,phpadapter,rustadapter}
→ 8/8 ok（/tmp/p2fix1-test3.log）

闭端口：go test -p 1 ./internal/adapter/pulsar ./internal/adapter/starrocks
→ ok（/tmp/p2fix1-test4.log）
```

`./internal/... ./cmd/... ./tests/...` 全量（同一个 `go test`，`-p 1`）**不是全绿**，3 个失败逐条归属如下（均与 P2-fix1 无关）：

| 失败 | 归属证据 |
|---|---|
| `internal/llm TestConfigFromEnv_Unset` | 环境变量 `ANTHROPIC_BASE_URL` 在本机 shell 已设置，`ConfigFromEnv` 按其既有回退读出 ok=true；`env -u ANTHROPIC_BASE_URL -u ANTHROPIC_AUTH_TOKEN -u ANTHROPIC_MODEL go test ./internal/llm` → `ok`（/tmp/p2fix1-rerun-llm.log）。`internal/llm` 本任务零改动（`git status --short internal/llm` 为空）。 |
| `internal/adapter/jsadapter TestCollectEvidenceOnWorkerProgram` | AGENTS「规则 6b」记录的 300s program timeout，负载敏感；本次全量运行时本机另有 dev server/Chrome。单独复跑 `go test -run TestCollectEvidenceOnWorkerProgram ./internal/adapter/jsadapter` → `ok 0.825s`（/tmp/p2fix1-rerun-js.log）。 |
| `tests/agentwiring TestSourceOptimizationMetricsIndependentOfCandidatePollution` | 已知非确定性 profiling flake（AGENTS 规则 6b：报错指向「未定位到热点函数」，触发因子是负载/机器争用）。**在 P2-fix1 之前的基线 `9c2ef41` 上同样失败**（`git worktree` detach 后单跑 → 同样的 `未定位到热点函数`，/tmp/p2fix1-base-agent.log），故不是本任务引入。 |

### P2 已验收语义

- `AdmitCandidate` / 三处门禁 / 拒绝事件 / `scripts/mut` / §9.8 常量均未改动（`git diff 9c2ef41 f7df1cf --stat` 中不包含这些文件）。
- P2 的验收测试所在包（`./internal/adapter`、`./internal/controlplane`、`./tests`、`./internal/agent`、`./internal/worker`）在上述回归中全绿。

## 2. 施工方决策与遗留（如实）

- **Lifecycle 取「当前默认采样路径」**：语言 Adapter 全部 `ONE_SHOT`（`Benchmark` 走一次性执行），领域 Adapter `LONG_RUNNING`（外部集群）。`js-serve-demo` 的 serve 路径仍由既有 `ResolveEvalMode` / `StartServe` 分派，不读取本 Adapter 级 Profile；程序级 once/serve 双模式的显式投影列为遗留（施工报告 §7）。
- **Rollback**：`go/py/cpp/java/js` 无 `ConfigRollbacker` 实现（配置只进下一次启动参数，无持久副作用），声明 `NONE`。按既有 `Blockers()` 语义，这五个 Adapter 的预检会列出 `BLOCKED_MISSING_ROLLBACK`（`CanOptimize` 在 P2-fix1 前也因 Profile=nil 为 false，本次只是把「未知」变成「明确原因」）。当前生产编排未注入 `PreflightDeps`（stage 节点 3 的生产接线不在本任务范围），未观察到行为回归；若后续把该节点接回生产，需要连同「无持久副作用是否需要回滚」一起决策。
- **Pulsar 对账**：现有实现没有六项窗口计数（produced/accepted/rejected/queued/completed/failed + 收支核对），故 `Reconciliation=NONE`；领域消息完整性检查仍走既有入口。扩展词表或补六项实现列为遗留（施工报告 §7）。
- **PUT 响应不带 `feasibility`**：读取投影新增字段；写接口保持旧形状，前端类型可选并有回退用例。

## 3. 证据文件索引

| 文件 | 内容 |
|---|---|
| `/tmp/p2fix1-final-build.log`、`-vet.log`、`-gofmt.log` | build/vet/gofmt 回执（exit 0） |
| `/tmp/p2fix1-test1.log` … `-test4.log` | 定向与包级回归 |
| `/tmp/p2fix1-cf-unit.log`、`-cf-bootstrap.log`、`-cf-accept.log`、`-cf-cp.log` | 可实现性检查、10 Adapter、11 程序、GET/假设分流 |
| `/tmp/p2fix1-web-test.log`、`/tmp/p2fix1-web-build.log` | 前端 14/14、构建 |
| `/tmp/p2fix1-ui-go-demo.png`、`-ui-starrocks.png`（及 `.innerText.txt`、`.states.json`） | Chrome 有头取证 |
| `/tmp/p2fix1-mut-*.log` | 13 个变异（10 维度 + 交叉校验 + 2 nil 分支）与对照 |
| `/tmp/p2fix1-regression.log`、`-rerun-llm.log`、`-rerun-js.log`、`-base-agent.log` | 全量回归与三条失败的归属 |

## 4. 结论

P2-fix1 的四问均已回答；10 个 Adapter / 11 个程序的判据均有原始回执；十项分级的承重性由独立 worktree 的逐项变异证明。**本任务 ✅ 完成（可合并）**，遗留项（JS 程序级双模式投影、Pulsar 六项对账、五个语言 Adapter 的回滚语义）已在 §2 如实登记，均不阻塞 P2-fix1 的验收目标。
