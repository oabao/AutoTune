# P2 验收报告 —— Manifest 声明层级天花板 + 三处门禁

- 日期：2026-12-11
- 被验收对象（MUT_SHA / 构建与变异对象）：`36b98e6`（feat/p2-tdd-pr0；代码 `eb787ff` + 最终规格/测试/脚本）
- 首版报告终点：`d6f7cd7`；最终申报终点（冻结 `AFTER`）：本报告提交（由随包 `p2-frozen-receipt.log` 的同次命令+输出绑定到完整 SHA）
- 规格定稿（AFTER_BASE）：`4b1fd99` —— 据验收方定锚记录，重放前已指定（见 §6「基线记录」）；已检查区间 `4b1fd99..d6f7cd7` 含 PR0 脚本提交 `36b98e6`、`p2-design.md` 未再变；最终冻结回执见随包 `p2-frozen-receipt.log`（同次命令+输出绑定最终完整 `AFTER`）
- 规格：`docs/governance/p2-design.md`
  - §9.1 身份集：40 行 / 130 身份，`EXPECTED_SET_SHA256=b6be42a04b6c3e8c6aa2af12f8cf22e916698d9fde248fc74b826d545060bea2`
  - 判据 3 常量：M 63 / token 64 / D∪C 621 三元组 / 177 身份 / `EXPECTED_DESIGNATED_SHA256=1624fca772cfd97ab11fce3110889dbb4faef2288987167d82487733da52d8a2` / D 覆盖 130/130
  - §9.3 `S9_CODE_SHA256=c1fec28475723f42b852da6cf6da9427ebbfe6456ac8c35188f3ca3d6769b54b`

## 0. 二条承重锚（§9.8）

### 锚 1 · 判据 3（关系量：A 绿 ∧ A−X 红）

**执行口径（对齐 §9.1 原命令）**：执行方披露——已移除 `-skip`，采用 `-p 1`（只调包级并行度），P6 两个用例在闭端口下自跳过（无真实集群时本来就 `t.Skipf`，不是被排除）。M-F/M-AK/M-AL 的 P4/P5 连带在最终日志中有原始输出（被旧 skip 掩盖的真实连带）。

结果（`/tmp/p2-criterion3-final.out`，单一线程命令：bash 循环 + 判定端，退出码 0）：

```text
EXPECTED_T_ROWS=40
EXPECTED_DERIVED=130
TABLE_SUM=130
EXPECTED_SET_SHA256=b6be42a04b6c3e8c6aa2af12f8cf22e916698d9fde248fc74b826d545060bea2
EXPECTED_M_ROWS=63
EXPECTED_M_UNIQUE=63
EXPECTED_M_TOKENS=64
DESIGNATED_MUTS=63
DESIGNATED_ROWS=621
DESIGNATED_IDENTS=177
EXPECTED_DESIGNATED_SHA256=1624fca772cfd97ab11fce3110889dbb4faef2288987167d82487733da52d8a2
VERDICT=✅ 63/63 变异指定用例真红、无无关失败、断言关键字命中
```

同一次运行的外层回执（`/tmp/p2-c3-receipt.log`）：`MUT_SHA=36b98e6…`、命令 `bash /tmp/p2-criterion3-final.sh`、`RUN_EXIT=0`、判定端末行如上。

**历史如实记录（不美化）**：
1. 首轮以 `7c657bb` 跑 63 条时，判定端报 9 处违反（M-F/M-BC/M-BD/M-BG/M-BH 各多红一条 §9.1 身份；M-BF 多红 §9.1 外既有测试；M-AL/M-BE/M-BI 关键字活性缺失），逐条修正后为 `c866c11`+`eb787ff`；该轮外部 runner 残留旧常量，全程日志末行是 `❌ DESIGNATED_SET_SHA_MISMATCH`，用定稿判定器单独重判得到 `✅ 63/63`。
2. 该轮 runner 用了 `-skip`（偏离规格）。**执行方历史记录**：codex 复核指出后，先确认被 skip 的 P3/P4/P5 e2e 在干净 HEAD 上跑通、P6 在闭端口下自跳过，然后去掉 `-skip` 重放；无 skip 首轮发现上述 P4/P5 连带并登记为 C[m]（621 三元组 / 177 身份）。**最终日志直接证明**：M-F/M-AK/M-AL 各列出 `TestP4EndToEndOptimization`、`TestP5KnowledgeExtraction` 两个失败身份；外层回执只记录到 `bash /tmp/p2-criterion3-final.sh`，不能独立还原内部参数或证明「单一线程」。

### 锚 2 · 结构锚（存在性）

结构锚组成（build 回执绑定 `36b98e6`；guard/corehygiene 为执行方报告，原始日志随包）：

```text
GUARD_OK True
（CHANGED ['## §10','## §11','## §5','## §7','## §8','## §9','PREAMBLE_TITLE']；IDENTICAL 其余 10 节；
 OUT_OF_SCOPE []；S12_DIFF_LINES=0；S92_ROWS=9）
BUILD_EXIT=0                     # CGO_ENABLED=0 go build ./...（回执绑定 36b98e6）
CORE_EXIT=0                      # corehygiene（执行方报告；原始日志支持唯一一行 status=PASS、违规 0、依赖边 0）
status=PASS  违规 0  依赖边 0    # 唯一一行 status=PASS；口径指纹 9917e827358cac4f
```

## 1. 后端（判据 1：改动集口径已取；整行仍留部分项未取）

- 已取原始输出（构建回执绑定验收提交 `36b98e6`；其余标注归属）：
  - `CGO_ENABLED=0 go build ./...` → exit 0；回执在 detached worktree（`/tmp/p2-acc-build`，`git rev-parse HEAD=36b98e6b27a6f7800d0907e58298d828c87e21ea`）执行，含命令与 `BUILD_EXIT=0`（`/tmp/p2-build-receipt-36b98e6.log`）。
  - 改动集合（BASE=`7c9a400`..`36b98e6`）`gofmt -l` → 0 文件，`GOFMT_EXIT=0`（执行方报告；原始日志未随证据包）。
  - `CGO_ENABLED=0 go vet ./...` → exit 0，0 条诊断（执行方报告；原始日志未随证据包）。
- 未取证部分：§9.2 判据 1 整行还要求 BASE 侧 worktree 的 before/after 双份 `go vet -json` 与 `NEW_DIAG` 身份比较。AFTER 零诊断可推出「新增诊断=0」，但不等于整行取证完成。

## 2. 前端（本任务无前端改动；判据 5 仅引用 PR7 时点）

- 本任务（R16/PR8）无前端改动；PR7 三态展示在 `6529ad4` 完成。
- 本次未附 PR7 三图 / 三份 `innerText` / badge / `CHROME_EXIT`，只能表述为「引用 PR7 时点证据」，不能认证当前交付包。

## 3. 对外契约（按改动范围陈述）

- 本批未改生产 API 代码；本批改动（至最终申报终点）= 规格/测试 + `scripts/mut/M-BC…M-BJ` 8 条变异脚本 + 验收报告与定锚记录。未做 PR7 与最终提交的端点级契约 diff，不能声称所有端点已逐项比对。

## 4. 判据 1–9 取证（§9.2 清单；按 §9.8 只有判据 3 与结构锚承重）

| # | 判据 | 本批结果（按证据强度） | 原始输出/说明 |
|---|---|---|---|
| 1 | 构建 / gofmt / vet | ⚠️ 部分：build 0（回执随包，绑定 36b98e6）/ 改动集 gofmt 0 / AFTER vet 0 诊断（后两项为执行方报告）；缺 BASE 侧双记录与 NEW_DIAG 身份比较 | `/tmp/p2-build-receipt-36b98e6.log`、`/tmp/p2-gofmt-final.log`、`/tmp/p2-vet-final.log` |
| 2 | 130 身份逐条自跑 | ✅（Go 身份负向闸门）`EXPECTED=130 RUN=135 PASS=135 EVID_COUNT=130`；§9.2 整行另需前端 T19 / P6 运行时 skip 单列，本批未取 | `/tmp/p2-c2-final.out`、`/tmp/p2-t-ident/*.jsonl` |
| 3 | 63 条变异指定用例真红、无无关失败、关键字命中 | ✅ | 锚 1；`/tmp/p2-mut-status.tsv` 63 行全 build=0/test≠0 |
| 4 | corehygiene `status=PASS` | ✅（唯一一行 status=PASS / 违规 0 / 依赖边 0；`CORE_EXIT=0` 为执行方报告） | 锚 2；`/tmp/p2-corehygiene-final.log` |
| 5 | Chrome 有头三态 | ⚠️ 仅引用 PR7 时点；本次包未附三图/innerText/badge/退出码 | PR7 证据（未随包） |
| 6 | ETag/CAS 428·412·409·403 | ⚠️ 变异活性：M-AF→428、M-AO→412、M-AP→409、M-AQ/M-AS→403、M-AR→candidate-admission 200、M-AT→ETag/行版本；§9.2 整行的真实 program_id HTTP/ETag/DB 直查未在本批重取 | `/tmp/p2-mut/M-AF.fail.txt` 等 |
| 7 | 放宽无 approve 403 / 收紧 200 | ⚠️ M-AQ/M-AS 命中放宽无审批 `403`；其输出未单列「收紧 200」；三 key 未在本批重取 | 同上 |
| 8 | JobSpec 四入口 + 8-B 旧 worker | ⚠️ 四入口对应 M-AH/AY/AZ/BA，M-BB 对应 `json_roundtrip`；M-AI 红低版本/缺复校两子用例；§9.2 整行未合并取证 | `/tmp/p2-mut/M-AI.fail.txt` 等 |
| 9 | 五形态 form_id / 摘要 / 副作用 / 事件 diff | ✅（本批取证；成功回执见下，首轮失败亦保留） | 见下 |

### 判据 9 原始输出（本批实跑）

```text
EVIDENCE_SELFRUN=PASS rows=26 自跑 26 次 go test（内存判定）+ 隔离断言 + 正文 hash 唯一=26
（计数单位：26 份材料 = 24 次测试调用 + 2 份 N/A（F3/F4 real_branch_rejection）；生成器固定输出保留原样）
EVIDENCE_FILES=PASS (26 份逐文件：验证器自跑首行命令 + === RUN 身份 + --- PASS 身份 + 同路径隔离)
SUMMARY_MISSING=0 SUMMARY_EXTRA=0 SUMMARY_DUPLICATE=0
RUN_AB_SIDE_EFFECT=PASS (side_effect_count == max(counter_value); 唯一解析器)
FORM_DIFF_EXIT=0
EXPORT_EXIT=0 PROJ_EXIT=0 EVENTS_DIFF_EXIT=0   # 12 行对 12 行，diff 空
```

DB 成功回执（`/tmp/p2-c9-db-success.log`）：`current_database()=rsi_test_cp`、`admission_events=12`；`EXPORT_ROWS=12 FIXTURE_ROWS=12`、两份 TSV `sha256=75c842df…` 相同、`DIFF_BYTES=0`。
**首轮失败如实保留**：宿主机 `psql` 不在 PATH 时首跑为 `EXPORT_EXIT=127 PROJ_EXIT=0 EVENTS_DIFF_EXIT=1` / `EVENTS_SOURCE_MISMATCH` / `ACCEPTED=false`（`/tmp/p2-c9-db.out`）；上述成功回执是随后的同库重试。


执行说明（如实披露）：
- 本机 `psql` 不在 PATH（首跑 `EXPORT_EXIT=127`），导出改由同一物理库的容器执行：
  `docker exec rsi-postgres psql -U rsi -d rsi_test_cp ...`，DSN 对应 `rsi_test_cp`（与测试写入同一库）。
- 矩阵行序：源码解释清库原因——`TestEvolutionHTTPStatusMatrix` 自身调用 `store.ResetDB(db)`（`internal/controlplane/evolution_handler_test.go:80`；`TestMain` 负责迁移、咨询锁与 `m.Run()`），`ResetDB` 的 TRUNCATE 覆盖 `admission_events`；DB 回执证明最终 12 行对 12 行且 diff 为空。「handler 实际先跑」「只调整顺序」「不改变任何断言或身份」均仅属执行方说明；DB 回执直接证明库名、最终行数与 diff，「与测试写入同一物理库」亦为回执中的执行方说明。

> 判据 2 与判据 9 按 §9.8 只作负向否决；判据 5/6/7/8 为发布门禁。本表不改变二锚判定。

## 5. 遗留与风险（如实）

- PR #246 仍 OPEN；**P2 未合并、未标 ACCEPTED**。
- 执行方披露：判据 3 已移除 `-skip`、采用 `-p 1`、P6 闭端口自跳过；「不改变测试集合」为执行方判断，原始输出支持的是 63 条变异的失败身份与 `VERDICT=✅ 63/63`。
- 判据 1 的 BASE 侧双份 vet 记录未取；判据 5/6/7/8 的发布门禁证据未在本批重取（如把交付包当 release，需按 §9.2 另行取证）。
- `verifier_sha256` 无绑定（§9.3 已声明）；冻结基线记录见 §6。

## 6. 基线记录（§9.8 `AFTER_BASE` 的指定）

- 本批验收方在重放前指定 `AFTER_BASE=4b1fd99`（R16 规格定稿提交；其后 `36b98e6` 只加 8 条 PR0 脚本）。指定时间与依据见 `docs/governance/p2-after-base-record.md`；#246 描述的补录时间将另记（不追认为开工时已写入）。
- 机器检查：首版报告收窄点 `cca578e` 之前已测 `4b1fd99..d6f7cd7` 为 `FROZEN_OK`；定锚更新提交 `1151f9f` 的同次回执见随包 `p2-frozen-receipt.log`；最终申报终点为本报告提交，其完整 `AFTER` 由最终 `p2-frozen-receipt.log` 同次命令+输出绑定（`AFTER_BASE=4b1fd99`、`FROZEN_OK`、`FROZEN_EXIT=0`）。
- 定锚记录：`docs/governance/p2-after-base-record.md`（指定点、依据与机器检查输出）。
- **待办**：按 §9.8 把该基线写入 PR #246 **描述**（需用户授权；写入时如实注明补录时间）。
