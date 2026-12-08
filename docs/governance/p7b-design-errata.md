# P7b 规格勘误（2026-12-08，codex 第二轮评审后核出）

> 适用对象：`docs/governance/p7b-design.md`（PR #241，**P7b 唯一施工依据**）。
> **本文件不改写规格正文**：规格是已合入的施工依据，静默改正文会让「照规格做」与「照改后的规格做」
> 无法区分。做法是把勘误独立成文，并在规格文件头加一行指引。
> 触发：codex 对 `93f747f` 的第二轮独立评审 + 主理人逐条 grep 复核。
> 每条勘误都附**可原样复制复现的完整命令**（含 flag），不写「大概是」。

---

## E1 — §6 汇总数字错了：实际 7 强 / 11 平，不是 8 强 / 10 平

规格 §6 结论行（`p7b-design.md:508`）写「**18 条里 0 条变松，8 条变强，10 条持平**」。
按表逐行统计，实际是 7 行标「更强」、11 行标「不变」：

```bash
cd /Users/zmb/study/RSIPlateform
awk '/^## §6 / {on=1;next} /^## §7 / {on=0} on && /^\| [0-9]+ \|/ {n++; if ($0 ~ /\*\*更强\*\*/) stronger++; else if ($0 ~ /不变/) same++} END {printf "rows=%d stronger=%d same=%d\n", n,stronger,same}' docs/governance/p7b-design.md
# rows=18 stronger=7 same=11
```

**修订**：`0 松 / 7 强 / 11 平`。不得为了凑预设的 8/10 把某一行改判更强。

### E1b — §6 表本身漏了一行，且漏的这行正是本轮返工主因

§6 的 18 行**没有**列前端 `violationListCount` 兜底。它在 base `493ebf1` 真实存在：

```bash
git grep -n 'violationListCount\|const existing = Math.max' 493ebf1 -- web/src/pages/governance/CoreHygienePage.tsx
# 493ebf1:...:302:  violationListCount: number;
# 493ebf1:...:367:    const existing = Math.max(i.violationTotal, i.violationListCount);
# 493ebf1:...:722:      violationListCount: report.violations.length,
```

施工后 `decideVerdict` 只查 `violationTotal > 0 || edgesCurrentCount > 0`，调用点不再传明细长度 ⇒
「合法 PASS 报告 + `violations` 非空 + `violation_total=0`」会显示绿色 PASS，属**已有判据实际变松**，
直接违反三条硬约束的第 1 条。后端正常路径产不出这种响应，**不是**删除前端防御断言的理由。

**修订**：§6 补第 19 行「前端违规明细长度兜底（汇总数必须与明细数一致，不一致判 INVALID）」，
净效果 = 不变（返工恢复后）。补行后汇总 = `0 松 / 7 强 / 12 平`，共 19 行。

---

## E2 — §4 Q3 的「五层分别删一次」表自相矛盾，结论也过度声明

规格 `p7b-design.md:291` 写：

> 删掉的层 3（字面量清单）：删一项 + 同步改常量 ⇒ **层 1（常量不随之变）⇒ 仍红**

`pinnedCoreDirDigest` 是**字面量常量**；「同步改常量」之后层 1 的比对必然相等，不会红。
QA 对照变异 V7 实测（`git worktree` 内、`-count=1`）：清单删掉 `internal/worker` 且常量同步改成
`4eb7cb69c5a35a38` 后，生产实跑

```
文件 447  违规 0  依赖边 0
status=PASS  违规 0  依赖边 0
口径指纹 4eb7cb69c5a35a38（钉死 4eb7cb69c5a35a38）   exit 0
```

少扫 29 个文件、指纹自洽、CLI 与门禁全绿，**只有** `TestPinnedScopeMatchesRuntimeConfig`（层 3）红。

**修订**：该行应为「层 3 是『改清单且同步改常量』的唯一防线；层 1 只在『改清单但没改常量』时有效」。
结论「五层都承重、没有任何一层是抄来的」应收敛为：
**五层各自覆盖不同缺陷形态；层 3 是口径漂移的最后防线；「删掉任意一层，另一层都能独立兜住」未被证明，不得如此声明。**
V1–V14 全红只能证明每条判据有活性，不能推出层间互保。

另：层 4（递归活性）与层 5（词表活性）在**当前真实仓库上零可观测** ——
QA 实测 10 个 Core 目录的子目录 `.go` 文件数全为 0、当前仓库无 `pulsar` 违规，
故 V8/V9 的生产实跑仍是 `文件 476 / status=PASS`。它们是**未来防线**，不是当下防线。

---

## E3 — §5 表格里的测试名笔误

`p7b-design.md:495` 写 `TestEmptyCoreDirsNeverPasses`（复数 `Dirs`）；实际函数名是单数
`TestEmptyCoreDirNeverPasses`。验收点名清单（§7 A）里已是单数，以符号名为准。

```bash
grep -c '^func TestEmptyCoreDirNeverPasses' internal/governance/corehygiene/check_test.go   # 1
```

---

## E4 — §7 把「顶层测试数」与「`=== RUN` 行数」混为一谈

`p7b-design.md:529` 写「`-v` 后数 `=== RUN` 行数，**必须等于 13**」。
Go 的 `-v` 会为每个 `t.Run` 子用例也打一行 `=== RUN`，13 个顶层测试里有
`TestInsufficientEvidenceNeverPasses`（7 子例）与 `TestProductTokensAreActuallyUsed`（2 子例）：

```bash
cd /Users/zmb/study/RSIPlateform
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/governance/corehygiene -count=1 -v \
  -run '^(TestInsufficientEvidenceNeverPasses|TestZeroModeConstructionCrossCheck|TestPinnedScopeMatchesRuntimeConfig|TestScannerRecursesIntoSubdirs|TestProductTokensAreActuallyUsed|TestScopeDriftNeverPasses|TestEmptyCoreDirNeverPasses|TestZeroFilesNeverPasses|TestMissingCoreDirNeverPasses|TestParseFailureNeverPasses|TestDepScanFailureNeverPasses|TestCoreHygieneScopeGatePrecedesDepScan|TestCoreDirDigestCoreHygieneProperties)$' \
  > /tmp/p7b-a.txt 2>&1
grep -c '=== RUN' /tmp/p7b-a.txt        # 22
grep -c -- '--- PASS' /tmp/p7b-a.txt    # 22
grep -c '^--- PASS' /tmp/p7b-a.txt      # 13  （顶层）
```

**修订**：口径写成「顶层 `--- PASS` = 13；`=== RUN` = 22（13 顶层 + 7 + 2 子例）」。
另：全包 `-list . | grep -c '^Test'` 在追加 `TestScanIOFailureNeverPasses` 后为 **45**（QA 上轮 44）；
全包 `-v` 实测 `=== RUN` = 75 / `--- PASS` = 75 / `--- FAIL` = 0 / `--- SKIP` = 0。

---

## E5 — 「删除 10 个 Report 字段」口径不清

按 `git diff 493ebf1..93f747f -- internal/governance/corehygiene/check.go` 复核：
- 顶层 `Report`：`20 → 14`（**删 8 项**：`baseline_path` / `baseline_present` / `baseline_schema_version` /
  `baseline_generated_at` / `baseline_violation_total` / `baseline_edge_total` / `added` / `removed`；
  **增 2 项**：`scope_digest_pinned` / `scope_files_by_dir`）
- `EdgeReport`：`3 → 1`（**删 2 项**：`added` / `removed`）

**修订**：写「两个结构合计删除 10 项字段、新增 2 项；顶层 Report 20→14，EdgeReport 3→1」。

---

## E6 — N5 的 18 处是「含存档 md 的全量」，不是 18 处代码

规格 §0 N5 命令为
`grep -rn "RSI_COREHYGIENE_UPDATE" --include=*.go --include=*.tsx --include=*.md . | wc -l`，
在 base `a60f784` 得 18，其中**代码层只有 5 处**：

```bash
git grep -n 'RSI_COREHYGIENE_UPDATE' a60f784 -- '*.go' '*.tsx' | wc -l   # 5
git grep -nE 'RSI_COREHYGIENE_UPDATE|ErrBaselineMissing|ErrBaselineInvalid|statusNoBaseline|NO-BASELINE' 93f747f -- '*.go' '*.tsx'   # 0 命中
```

存档设计文档（p1a~p7a-design）按规格 §5 Q5 **不改、由 §0 声明其失效**；
`p7b-design.md` 自身 4 处是描述删除动作的自述。
当前工作树按 N5 原命令得 **25**（`grep -rn "RSI_COREHYGIENE_UPDATE" --include=*.go --include=*.tsx --include=*.md . | wc -l`），
全部是文档自述：本勘误文件 3 处 / `p7b-design.md` 4 处 / 开发计划 2 处 /
阶段报告 3 处 / p1a~p7a 存档设计文档 13 处。代码层仍为 0。
**该数会随文档增删变化，不是代码指标**；要判断「机制有没有删干净」只能用上面那条只含 `*.go`/`*.tsx` 的命令。
**修订**：写「代码层 5 处 → 0；N5 的 18 是含存档 md 的全量口径」。

---

## E7 — §9 验收判据需补两条

1. **前端防御分支必须有可执行的函数级测试**，不能只靠浏览器截图或后端契约测试。
   至少覆盖：`PASS + 汇总 0/明细非空`、`violation_total` 与明细数不一致、负数计数、
   `errors` 非法类型、`INVALID` 不得当可信计数。
2. **脚本正式入口缺失时必须 exit 1**，不得回退到不查依赖边、退出 0 的原型。
   需有脚本级四码（0/3/1/2）+ 入口缺失的退出码测试。

---

## 对三条硬约束的重新对账

| 硬约束 | 规格原表述 | 勘误后 |
|---|---|---|
| ① 判据不得变松 | 18 行 0 松 / 8 强 / 10 平 | **19 行 0 松 / 7 强 / 12 平**；第 19 行是 E1b 漏列且一度被删的前端兜底 |
| ② 不许只删基线 | MN08 迁移到 6 sentinel | 迁移成立；另补 `scan()` 自身 I/O 失败分支（变异 X 曾四包全绿） |
| ③ 数字带 base | 命令原样可复现 | E1/E4/E5/E6 四个数字口径已按原命令重跑并更正 |
