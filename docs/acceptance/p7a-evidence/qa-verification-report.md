# P7a 验收报告：Core 产品名静态守卫（corehygiene）

> **验证人**：QA（严过关）　**分支**：`feat/p7a-core-hygiene-guard`
> **验证日期**：2026-12-08　**依据**：`docs/governance/p7a-design.md` §0.2 / §6.4 / §7 / §7.1
> **判定**：**通过（NoOne）** —— 未发现生产代码 bug；11 条变异全部真红并全部还原。
> **工具链**：`GO=/Users/zmb/rsi-toolchain/go/bin/go`，一律 `CGO_ENABLED=0`。

## 0. 一句话结论

守卫的「不能假通过」纪律**是真的**：11 条变异全部能让测试真红（含 2 条反向用例）；§0.2 的每个数字都用
**两套独立实现 + grep/awk** 复算后完全一致；V1–V5 实机 API 逐条验证，五态中的青/红/橙/灰红都出现过，
**绿色只在「零违规」时可达**。

---

## 1. 变异测试（11 条，全部真红）

每条流程：`cp` 备份到 `/tmp` → 改 → `grep` 确认代码**真的变了** → 跑测试 → `cp` 还原 → 再跑确认回绿。
**全程未使用 `git checkout`**。

| # | MN | 变异点 | 红在哪条断言 | 原文消息 |
|---|---|---|---|---|
| 1 | **MN04** | `check.go` `diff()` 换成总数比较 | `TestSameCountCoreHygieneSwapIsRejected` | `期望 added=1 removed=1（MN04），实得 added=0 removed=0` |
| 2 | **MN07** | `check.go:269` 0 文件 fail-closed 加 `&& false` | `TestEmptyRootCoreHygieneIsNotPass` | `期望 ErrNoCoreFiles（MN07），实得 err=corehygiene: Core 目录缺失` |
| 3 | **MN10**（反向） | `scan.go` 指纹拼上行号 `\|L%d` | `TestFingerprintIgnoresCoreHygieneLineDrift` | `期望 status=PASS（MN10 反向），实得 FAIL：added=50 removed=50` |
| 4 | **MN12** | `scan.go:276` `cg.List` → `cg.List[:1]` | `TestCommentGroupCoreHygieneCountsPerLine` | `期望恰 1 条 C3（MN12），实得 0 条：[]` |
| 5 | **MN18**（反向） | `scan.go` 两处 `docOwners[s.Doc] = specName` → `= name` | `TestAnchorCoreHygieneIsSpecLevelNotBlockLevel` | `期望 anchor=B（spec 级），实得 "A"` |
| 6 | MN01 | `scan.go` `f.Comments` → `f.Comments[:0]` | `TestScanCoreHygieneDetectsCommentViolation` | `期望恰 1 条违规（MN01），实得 0 条：[]` |
| 7 | MN11 | `check.go` toMultiset `ms[fp]++` → `ms[fp]=1` | `TestDuplicateWithinCoreHygieneAnchorCounts` | `期望 added 非空（MN11），实得 0` |
| 8 | MN15 | `check.go` `forBaseline` 保留 `Line` | `TestBaselineHasNoCoreHygieneVolatileFields` | `基线里出现了 line 字段（MN15）` |
| 9 | MN06 | `deps.go` `isForbiddenTarget` 提前 `return false` | `TestBootstrapCoreHygieneDependencyIsRejected` | `期望 dependency_edges.added 非空（MN06），实得 0` |
| 10 | MN09 | `check.go:296` digest 比对加 `false &&` | `TestDigestMismatchCoreHygieneIsNotPass` | `期望 ErrDirDigestMismatch（MN09），实得 err=<nil>` |
| 11 | MN13 | `deps.go:301` 不展开 prod 闭包 | `TestTransitiveCoreHygieneDependencyIsReported` | `期望恰 1 条新增边（MN13），实得 0 条：[]` |

还原后生产代码 md5 与动手前一致：`check.go=7b030864…`、`scan.go=880a78f5…`、`deps.go=8764df19…`。

## 2. 假绿发现（本次最有价值的产出）

### 2.1 「0 文件 + PASS」真实可达，唯一的防线是那 6 行

MN07 的变异（关掉 0 文件守卫）只让 sentinel 从 `ErrNoCoreFiles` 变成 `ErrCoreDirMissing`，
**并没有**造出 PASS —— 因为下一条守卫接住了。补齐第二个条件后（变异 B2：Core 目录**存在**但里面
`.go` 全被移走、基线合法且 digest 匹配）：

```
--- FAIL: TestCoreHygieneZeroFileScanNeverPasses
    期望 ErrNoCoreFiles，实得 err=<nil>（status=PASS）—— 0 文件绝不能是「干净」
```

即：**目录缺失守卫拦不住「0 文件 + PASS」**，能拦住的只有 `if res.FilesScanned == 0`。
可达场景：重构时把某个 Core 包的 `.go` 临时全移走 / 改名 —— 目录还在、基线还在、digest 没变。

→ 已加 `TestCoreHygieneZeroFileScanNeverPasses` + 前端契约不变量 **P⑤**。

### 2.2 口径漂移是**单点**防线

MN09 变异下（关掉 digest 比对）判定直接返回 `err=<nil>` + `PASS`。
篡改基线里的 `core_dir_digest` 不会被任何其他检查拦住 —— 那一行 `if` 就是全部。

### 2.3 文档漂移（不是代码 bug）

§0.3 第 1 步「原型输出 60 文件 / 460 条，因为原型没排除 bootstrap」**现在不可复现**：
原型 `exemptPrefixes` 已包含 `internal/adapter/bootstrap/`，实测 `files=58 items=445 scanned=503`。
建议把该段改为「历史版本原型」，否则会被误读成口径变更。

## 3. 覆盖洞补全

**洞是真的**：动手前 8 个 sentinel 只有 3 个有 `errors.Is` 消费点
（`ErrNoCoreFiles` / `ErrBaselineMissing` / `ErrDirDigestMismatch`）。现补到 **8/8**。

| 新增测试 | 内容 | 自身变异验证 |
|---|---|---|
| `TestCoreHygieneSentinelCoverage` | 表驱动 8 行，每行一个 fixture，断言 `errors.Is(err,want) && Status=="ERROR" && len(Errors)>0`；外加完整性断言（删一行即红） | 把 `ErrCoreDirMissing` 的 return 改成 `ErrParseFailed` ⇒ 该行红：`期望 sentinel corehygiene: Core 目录缺失，实得 err=…有文件解析失败` |
| `TestCoreHygieneNoFilesBeatsCoreDirMissing` | 优先级：空 root 必须报 `ErrNoCoreFiles`，不能报 `ErrCoreDirMissing` | MN07 变异即红 |
| `TestCoreHygieneZeroFileScanNeverPasses` | 「0 文件 + PASS」专项防线 | 变异 B2 ⇒ 红（见 §2.1） |
| `assertFrontendInvariants` 的 **P⑤** | `err==nil ⇒ Status ∈ {PASS,FAIL} ∧ FilesScanned > 0`（签名加 `err`，5 个调用点同步） | 临时探针喂 `Report{PASS, FilesScanned:0}` ⇒ 红：`P⑤ 破了：err==nil 且 files_scanned=0、status=PASS`（探针已删） |

fixture 细节：`ErrScanIOFailed` 用 000 权限子目录造遍历失败（root 身份下 `t.Skip` 并写明理由，**不假装覆盖**）；
`ErrBaselineInvalid` 直接写裸 JSON（`writeBaseline` 会强制归一化 schema，造不出坏基线）。
全部 fixture 在 `t.TempDir()`，**仓库里没有任何违规样本**。

## 4. 独立复算（vs §0.2，全对）

四路交叉：正式 CLI / 原型第二实现 / grep-awk / 基线 JSON 反读。

| 指标 | §0.2 | 实测 | |
|---|---|---|---|
| 扫描文件 | 503 | 503（find：递归 412 + adapter 顶层 91） | ✓ |
| 违规条目 | 473 | 473（原型 445 + 27 双词注释 + 1 双词字符串） | ✓ |
| 含违规文件 | 58 | 58（Σ by_package.files） | ✓ |
| C1 / C2 / C3 | 83(12) / 246(27) / 144(50) | 83(12) / 246(27) / 144(50) | ✓ |
| 生产/测试 | 25 文件 141 条 / 33 文件 332 条 | 25/141、33/332（和=473） | ✓ |
| 按包分布 | adapter154、controlplane199、global59、knowledge/domain25、optimizer22、agent6、worker6、model2 | 逐一相同 | ✓ |
| 依赖边 | 24（全测试边） | 24，与基线集合**完全相等**；制造文件 35，全部 `_test.go`，其中 24 个零文本违规 | ✓ |
| 生产代码禁止边 | 0 | 0（24 条 kind 全为 `test`） | ✓ |
| C1 只在 3 个生产文件 | component.go / controlplane/component.go / domain.go | 恰好这 3 个，ident=2 / 38 / 2（原型独立算出同样的 3 文件 2/38/2） | ✓ |

**+28 的独立佐证**：同时含两词的注释行 **27** 条（grep 逐行列明）、字符串字面量 **1** 条
（`internal/global/global_test.go:16`）。原型 `ident=83 / comment=117 / string=245` 与正式
`83/144/246` 的差恰好是 27 与 1 —— 两套独立实现互证，不是同一处 bug 的产物。

## 5. 实机验收（§6.4 V1–V5，API 侧）

启动：`RSI_WEB_ADDR=:18099 RSI_CORE_HYGIENE_ROOT=<root> <bin>`（DB 不可用走内存态，不影响本端点）；
鉴权用按 `internal/auth` 格式自签的 Bearer token（工具在 `/tmp`，未进仓库）。

| # | 操作 | 原始响应（关键字段） | 判定 |
|---|---|---|---|
| **V1** | 正常态 | `HTTP=200` `status=PASS files_scanned=503 violation_total=473 baseline_violation_total=473 added=[] removed=[] errors=[]`，`by_class={C1:83,C2:246,C3:144}`，`edges current=24`，`digest=9917e827358cac4f` | **青色档 BASELINE_OK ✓** |
| **V2** | `mv` 移走基线 | `HTTP=500` `status=ERROR baseline_present=false errors=["corehygiene: 基线文件缺失：docs/governance/core-hygiene-baseline.json"]`；同期 `go test ./tests -run CoreHygiene` → `--- FAIL` + `真实退出码=1` | **灰红 + 闸门未放宽 ✓** |
| **V3a** | 停掉后端 | `curl: (7) Failed to connect … HTTP=000`（**无响应体**，前端只能走 `isError` → 无法判定 + 重试） | ✓ |
| **V3b** | `RSI_CORE_HYGIENE_ROOT=/nonexistent` | `HTTP=500` `status=ERROR files_scanned=0 violation_total=0 errors=["仓库根不存在：…"]` | **「0 违规 ≠ 通过」✓** |
| **V4** | 造 1 条新增违规（/tmp fixture） | `HTTP=200` `status=FAIL violation_total=1 baseline=0 added=[{path:"internal/optimizer/dirty.go", line:3, class:C3, token:starrocks, text:"// StarRocks 是数据库…"}]` | **红色档 FAIL_ADDED ✓** |
| **V5** | 删掉那条（基线未扣账） | `HTTP=200` `status=FAIL added=[] removed=[{…同一条…}] violation_total=0 baseline=1` | **橙色档 FAIL_PENDING ✓** |

补充：基线缺失降级语义（§8 T01）实测 `status=NO-BASELINE（仅统计，不是通过）`，二进制退出码 **0**。
**基线已按 `cp` 恢复，md5 = `b0a84a5faf36453d5333331922188fca`（与原值一致，`cmp` 字节相同）**，恢复后 API 回 200、守卫回 `ok`。

前端一致性（静态核对，截图见 FE 交付）：`decideVerdict` 的 `errors>0→UNKNOWN`、`filesScanned<=0→UNKNOWN`、
`PASS+存量>0→青`、`FAIL+added>0→红`、`FAIL+removed only→橙` 与上表逐一对应；
`client.ts` 的 `acceptErrorBody` 只在 `typeof body.status==='string'` 时解析 500 的 body（正是 V2 所需形态）。
`npx tsc -b` 退出码 0。

## 6. 未覆盖 / 遗留

1. `tests` 包全量按环境约定用 `-run` 排除了 `TestP6PulsarEndToEnd` / `TestPulsarValidateCorrectness`
   （依赖真实 Pulsar `localhost:6650`，本机集群僵死，与本阶段无关）。本阶段实际跑的集合：
   corehygiene 包全量 + cmd/corehygiene 全量 + cmd/rsi-web 路由 5 条 + tests 守卫 1 条 = **42 条 PASS / 0 FAIL**；
   `go build ./...` 与 `go vet` 均 exit 0。
2. `ErrScanIOFailed` 的 fixture 在 **root 用户**下自动 skip（权限位对 root 无效），CI 若以 root 跑会少一个覆盖点。
3. 文档 §0.3 第 1 条（60/460）需改为「历史版本原型」，见 §2.3。
4. 本次**未**验证前端截图（P7a 不引入前端测试框架，截图由 FE 交付）；QA 只保证喂给前端的输入是 §5 的真实响应。

## 7. 证据留档

`/tmp/qa_p7a/`：`bak/`（生产代码与测试文件备份）、`v1.json`/`v2.json`/`v3b.json`/`v4.json`/`v5.json`（原始响应）、
`server*.log`、`qa_byfile.tsv`（正式 CLI 逐文件）、`qa_proto.tsv`（原型逐文件）、`fixture/`（V4/V5 临时树）。
