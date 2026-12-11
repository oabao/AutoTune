# P2 发布门禁补齐报告（判据 1 BASE 侧 vet + 判据 5/6/7/8）

- 日期：2026-12-11
- 验收对象：`36b98e6b27a6f7800d0907e58298d828c87e21ea`（P2 验收对象；独立 worktree `/Users/zmb/study/rsip-p2-release`，detached）
- 依据：`docs/governance/p2-design.md` §9.1 判据 1/5/6/7/8 与 §9.2 逐条结果口径；P2 验收报告 §4 的「本批未重取」项
- 环境：`go version go1.22.5 darwin/arm64`，`CGO_ENABLED=0`，`/Users/zmb/rsi-toolchain/go/bin/go`；Chrome for Testing 151.0.7922.34（Playwright 缓存，有头）；PostgreSQL 16.16（docker `rsi-postgres`）
- **执行披露（如实）**：
  1. 宿主机无 `psql`（P2 首轮 `EXPORT_EXIT=127`），本报告的 DB 读回一律 `docker exec rsi-postgres psql -U rsi -d rsi_test_p2`；HTTP 服务与 psql 指向同一物理库 `rsi_test_p2`（独立于 `go test ./internal/store` 使用的 `rsi_test`）。
  2. 服务由 `36b98e6` worktree 的 `scripts/dev-server.sh` 构建并启动（`RSI_DB_DSN=...dbname=rsi_test_p2`，`RSI_WEB_ADDR=:8088`）。启动前停掉了 8088 上遗留的 P2-tdd 旧服务（pid 8358，cwd `/Users/zmb/study/RSIPlateform-p2-tdd`）；两者不是同一对象。
  3. Chrome 取证用 `playwright-core` + Chrome for Testing，`headless:false`；因 Playwright `browser.newPage()` 不共享 localStorage，脚本改为**同一 browser context** 内先登录再开三页（§9.1 示例脚本默认已登录，未含登录步骤；本报告如实披露该适配）。
  4. 判据 5 的态②要求 `LEVEL_ABOVE_CEILING`，而 go-demo 初始契约为 L2；因此先执行判据 6 的收紧更新（`max_level=L1`），再执行 Chrome 三态。态②是规格所述的「高层事实防御夹具」，不宣称生产自然产生。

## 判据 1 · 构建 / gofmt / go vet（BASE 侧双份 + 诊断身份 + 坏/好样本）

BASE=`7c9a400`（P2 报告使用的改动集 BASE），AFTER=`36b98e6`。BASE worktree `/tmp/p2-vet-base`，AFTER worktree `/Users/zmb/study/rsip-p2-release`（显式 `cd`，不共用）。

```bash
BASE=7c9a400; AFTER=36b98e6
git worktree remove --force /tmp/p2-vet-base; git worktree prune
git worktree add --detach /tmp/p2-vet-base "$BASE"
( cd /tmp/p2-vet-base && CGO_ENABLED=0 go build ./... > /tmp/p2-vet-base-build.log 2>&1 ); BASE_BUILD_EXIT=$?
( cd /Users/zmb/study/rsip-p2-release && CGO_ENABLED=0 go build ./... > /tmp/p2-build.log 2>&1 ); AFTER_BUILD_EXIT=$?
FILES=$(git -C /Users/zmb/study/rsip-p2-release diff --name-only "$BASE..$AFTER" -- '*.go')
gofmt -l $FILES > /tmp/p2-gofmt.log 2>&1; GOFMT_EXIT=$?
( cd /tmp/p2-vet-base && CGO_ENABLED=0 go vet -json ./... > /tmp/p2-vet-before.log 2>&1 ); VET_BASE_EXIT=$?
( cd /Users/zmb/study/rsip-p2-release && CGO_ENABLED=0 go vet -json ./... > /tmp/p2-vet-after.log 2>&1 ); VET_AFTER_EXIT=$?
# 诊断身份 = (包路径, 文件全路径, 行, 列, message) 五元组；NEW_DIAG = after − before
```

原始输出（`/tmp/p2-release-c1.out`、`/tmp/p2-c1-diag.out`）：

```text
BASE=7c9a400
AFTER=36b98e6
GOFMT_FILES=109 个 .go 文件（改动集总数 185 文件）
BASE_BUILD_EXIT=0
AFTER_BUILD_EXIT=0
GOFMT_EXIT=0
VET_BASE_EXIT=0
VET_AFTER_EXIT=0
BASE_DIAG=0 AFTER_DIAG=0 NEW_DIAG=0
NEW_DIAGNOSTICS=[]
```

坏/好样本对照（`/tmp/p2-c1-samples.out`）：

```text
PIPELINE_EXIT=0
VET_BAD_EXIT=1
GOFMT_BAD_LINES=1
VET_GOOD_EXIT=0
GOFMT_GOOD_LINES=0
./main.go:3:13: fmt.Printf format %d has arg "x" of wrong type string
```

判定：`AFTER_BUILD_EXIT=0`、`GOFMT_EXIT=0` 且 `/tmp/p2-gofmt.log` 为空（109 个改动集文件）、`VET_AFTER_EXIT=0`、两份 vet 诊断均为 0、`NEW_DIAG=0`；坏样本 vet 失败/ gofmt 命中、好样本通过。**判据 1 完整取证 ✅**。

## 判据 5 · Chrome 有头三态

三页：① go-demo 契约详情（真实 GET）；② go-demo 准入校验提交 `kind=SOURCE, level=L2`（L1 契约来自判据 6 的收紧）；③ 仅拦截 `GET /programs/go-demo/evolution-contract` 把 `declared` 改为 `false`，其余请求真实后端，页面显示「路由拦截构造，不冒充真实后端」。

原始输出：

```text
CHROME_EXIT=0
LOGIN_URL http://127.0.0.1:8088/
PASS_LINES_1=0
PASS_LINES_2=0
PASS_LINES_3=0
STATE1_SIX_LABELS_ONCE=OK
STATE2_REQUIRED_TOKENS=OK
STATE3_FULL_MARKER_AND_BADGE=OK
STATE_CHECKS=PASS
STATE2_COUNTS={"L1": 3, "L2": 3, "REJECTED": 1, "LEVEL_ABOVE_CEILING": 1}
BADGES=[{"testid":"contract-badge","state":"undeclared","text":"未声明"}]
```

产物：`/tmp/p2-shot-1.png`、`/tmp/p2-shot-2.png`、`/tmp/p2-shot-3.png`；三份 `.innerText.txt`；`/tmp/p2-shot-3.badges.json`；`/tmp/p2-chrome.log`；`/tmp/p2-c5-assert.out`。**判据 5 ✅**。

## 判据 6 · 428 / 412 / 409 / 403（同一 DSN，psql 直查行版本）

服务与 DB 读回同一 `rsi_test_p2`；B3 夹具由 T34 `business_conflict_409` 子用例真实导出（`/tmp/p2-b3-fixture.json`：`{"program_id":"go-demo"...}`；body `{"declared":false}`）。

```text
DSN_EXIT=0
PostgreSQL 16.16 (Debian 16.16-1.pgdg13+1) ...
PROGRAMS_EXIT=0 ID=go-demo
GET_V0_EXIT=0 ETAG_V0=0
ROW_VERSION_V0=0
UPDATE_EXIT=0 HTTP=200 ETAG_V1=1 STALE_ETAG=0
ETAG_V1=1 ROW_VERSION_AFTER=1
b1 CURL_EXIT=0 HTTP=428        body {"code":"PRECONDITION_REQUIRED","error":"需要 If-Match"}
b2 CURL_EXIT=0 HTTP=412        body {"code":"VERSION_CONFLICT","error":"version conflict"}
b3 CURL_EXIT=0 HTTP=409        body {"code":"BUSINESS_CONFLICT","error":"已声明的演进契约不能撤销为未声明"}
b4a CURL_EXIT=0 HTTP=403       body {"error":"APPROVAL_REQUIRED"}
b4a_viewer CURL_EXIT=0 HTTP=403 body {"error":"权限不足"}
B_STATUS_MATRIX=PASS (b1/b2/b3/b4a/b4a_viewer; b4b 在判据 7 发并断言 200)
ORG_ID=org_demo ROLE_NOAPPROVE=developer
```

判定：`ETAG_V0=ROW_VERSION_V0=0`、`ETAG_V1=ROW_VERSION_AFTER=1` 且 `ETAG_V0 != ETAG_V1`；两类 403 的 body 不混用（`APPROVAL_REQUIRED` vs `权限不足`）。**判据 6 ✅**（B4b 在判据 7）。

## 判据 7 · 三个 key + 收紧 200 + 三个负样本

主取证（`/tmp/p2-release-c7.out`、`/tmp/p2-judge7-keys.txt`）：

```text
V_BEFORE=1 V_AFTER_403=1 V_AFTER_WINDOW=1 PROJ_AFTER_EXIT=0 PROJ_DIFF_EXIT=0
db_unchanged=PASS
no_auto_retry=PASS
memory_not_published=PASS
B4B_TIGHTEN drop=SOURCE max_level=L1
B4B_DIFF_EXIT=1 B4B_DIFF_BYTES=289
b4b CURL_EXIT=0 HTTP=200
B4B_CODE=200 ETAG_V2=2 ROW_VERSION_B4B=2
JUDGE7_OK
```

三个 key 的负样本（独立 worktree `/Users/zmb/study/rsip-p2-release-mut`，detach `36b98e6`；每次单点修改→构建→跑同一 key 采集脚本→复原）：

| 负样本 | 单点构造 | 目标 key 观测 |
|---|---|---|
| A `db_unchanged` | `updateProgram` 捕获 `errApprovalRequired` 后继续 `SaveRegistryProgram`，事务后返回 403 | `db_unchanged=FAIL`（`V_BEFORE=2 → V_AFTER_403=3`） |
| B `no_auto_retry` | 403 分支后 1s 异步 `SaveRegistryProgram`（模拟自动重试写库） | `no_auto_retry=FAIL`（`V_AFTER_403=3 → V_AFTER_WINDOW=4`） |
| C `memory_not_published` | 403 前 `publishProgram` 放宽后的契约；同时让 GET 优先读内存（见披露） | `memory_not_published=FAIL`（`PROJ_DIFF=1`；另两 key PASS） |

**披露**：GET 在 `repo != nil` 时按 DB 读（`evolution_handler.go` 的 `readEvolutionContract`），因此「只改内存不写库」的单点变异无法改变投影；负样本 C 增加了一处读路径「内存优先」变异（两点变异），才使该 key 可红。A/B 变异会同时改变投影里的 `evolution_version`，因此 `memory_not_published` 也会连带 FAIL——这是 key 定义（全字段投影含行版本）的副作用，不是 C 的替代。目标 key 的隔离性：A 主要红 `db_unchanged`、B 主要红 `no_auto_retry`、C 仅红 `memory_not_published`。**判据 7 ✅**。

## 判据 8 · JobSpec 字段集合 + 4 入口 + 8-B

```text
JOBSPEC_NOW_LINES=18
AdapterID AdapterVersion AdmissionFacts Attempt CandidateID Configuration ExperimentID
FrozenContract IdempotencyKey JobID PayloadBinding ProgramID Requirements Rounds
SandboxLimits Source TaskID Workload
MISSING_BASE_FIELDS=0
FROZEN_DIFF=0 FACTS_DIFF=0 BINDING_DIFF=0
FOUR_WRAPPERS=4
```

4 入口实际坐标（36b98e6）：`internal/agent/agent.go:942`、`internal/worker/adapter_identity.go:146`、`internal/controlplane/job_spec_source.go:182`、`internal/controlplane/runner.go:834`；四处的 `FrozenContract/AdmissionFacts/PayloadBinding` 赋值分别位于 `:948-950`、`:155-157`、`:218-220`、`:843-845`（`/tmp/p2-jobspec-wrappers.txt`）。

```text
T36_EXIT=0（TestJobSpecFourWrappers：agent_candidateJobSpec / worker_NewJobSpecWithAdapter /
           RegistryJobSpecSource_BuildJobSpecForRun / controlplane_remoteJobSpec / json_roundtrip，6 RUN 全 PASS）
T15_EXIT=0（TestExecutorDetectsTamperedContract/payload_binding_mismatch）
T37_EXIT=0（TestOldWorkerClaimRejected/below_min_worker_version + missing_prerecheck_capability，3 RUN 全 PASS）
```

8-B 运行时证据（`/tmp/p2-judge8b-claim.log`）：

```text
old_worker_rejected worker_version=0 min_worker_version=2 reason=min_worker_version
new_worker_allowed job=job lease=...
standard_json_decoder decoded job=job
old_worker_rejected worker_version=1 min_worker_version=2 reason=min_worker_version
old_worker_rejected worker_version=2 min_worker_version=2 reason=execution_prerecheck.v1
```

坐标：`internal/worker/client.go:63` / `:70` 标准 `json.Unmarshal`（无 `DisallowUnknownFields`）；`internal/worker/worker.go:218` 版本检查、`:222` 能力检查。**判据 8 ✅**。

## 结论与遗留

- 判据 1 的 BASE 侧双份 vet + `NEW_DIAG=0` + 坏/好样本：✅
- 判据 5 Chrome 有头三态（六项/五项口径、未声明完整标记、无 PASS）：✅
- 判据 6 428/412/409/403 + ETag/行版本同 DSN 直查：✅
- 判据 7 三 key + 收紧 200 + 三个负样本：✅
- 判据 8 JobSpec 字段集合/三组结构/4 入口/JSON 往返/8-B：✅

**P2 发布门禁补齐完成。** 遗留仅为本报告披露的执行适配（psql 走 docker、Chrome 登录改用共享 context、判据 5 态②依赖判据 6 的 L1 收紧、负样本 C 需读路径变异），均不改变判据语义。

## 证据索引

| 文件 | 内容 |
|---|---|
| `/tmp/p2-release-c1.out`、`/tmp/p2-c1-diag.out`、`/tmp/p2-c1-samples.out` | 判据 1 全部输出 |
| `/tmp/p2-vet-before.log`、`/tmp/p2-vet-after.log`、`/tmp/p2-vet-base-build.log`、`/tmp/p2-build.log`、`/tmp/p2-gofmt.log` | 判据 1 原始日志 |
| `/tmp/p2-shot-{1,2,3}.png`、`.innerText.txt`、`/tmp/p2-shot-3.badges.json`、`/tmp/p2-chrome.log`、`/tmp/p2-c5-assert.out` | 判据 5 |
| `/tmp/p2-release-c67.out`、`/tmp/p2-b{1,2,3,4a,4a_viewer}.{code,headers,json}`、`/tmp/p2-b3-fixture.json` | 判据 6 |
| `/tmp/p2-release-c7.out`、`/tmp/p2-judge7-keys.txt`、`/tmp/p2-judge7-proj.diff`、`/tmp/p2-mut-keys-{A,B,C}.txt` | 判据 7 与负样本 |
| `/tmp/p2-c8-identity.out`、`/tmp/p2-jobspec-wrappers.log`、`/tmp/p2-jobspec-same-kind-changed-payload.log`、`/tmp/p2-judge8b-claim.log` | 判据 8 |
