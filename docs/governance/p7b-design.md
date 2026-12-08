# P7b 可实现规格：Core 产品名静态守卫（fail 模式）

> **本规格是 P7b 的唯一施工依据**。`docs/governance/p7a-design.md` 是 P7a 当时的设计存档（`7fc0a28` 提交），
> **不修改**；两处冲突时以本规格为准。不要在 P7b 里照 p7a-design.md 的「基线」「增量」概念行事。
>
> 基线状态：`a60f784`（下称 **base**）。文内所有行号均为 base 的行号，**行号会漂移，施工时以符号名为准**。
>
> ⚠️ **勘误**：本文 §4 Q3 / §5 / §6 / §7 有 7 处经 codex 第二轮与实测复核确认的错漏
> （含 §6 汇总 `8 强 / 10 平` 实为 `7 强 / 11 平`、漏列前端明细兜底判据、
> §7 把顶层测试数与 `=== RUN` 行数混为一谈）。**施工与验收必须同时读
> `docs/governance/p7b-design-errata.md`**；本文正文保持 PR #241 原样不静默改写。

---

## §0 元信息：数字口径与复现命令

所有数字都带 base 与完整命令原文（含 flag）。施工前把命令原样复制到 shell，必须跑出同一个数；
跑不出、或跑出来带报错却仍打印了一个数，都算本规格的 ① 未通过，先停下报告。

| 编号 | 事实 | base | 实测 |
|---|---|---|---|
| N1 | 守卫实跑：文件 / 违规 / 边 / status / 指纹 | `a60f784` | `文件 476  违规 0  依赖边 0` / `status=PASS  基线违规=0  当前违规=0  基线依赖边=0  当前依赖边=0` / `口径指纹 9917e827358cac4f` |
| N2 | `ErrBaselineMissing` 在 go 文件的引用行数 | `a60f784` | `19` |
| N3 | `ErrBaselineInvalid` 引用行数 | `a60f784` | `13` |
| N4 | `ErrDirDigestMismatch` 引用行数 | `a60f784` | `10` |
| N5 | `RSI_COREHYGIENE_UPDATE` 引用行数（go/tsx/md） | `a60f784` | `18` |
| N6 | `Baseline` 字样在 check_test.go 出现次数 | `a60f784` | `33` |
| N7 | 含「基线」字样的文件数（go/tsx/md，排除 dist） | `a60f784` | `276` |
| N8 | `checkedPackages` 条目数 | `a60f784` | `10` |
| N9 | `productTokens` 定义 | `a60f784` | `:82 var productTokens = []string{"starrocks", "pulsar"}` |
| N10 | corehygiene 目录的 go 文件数 | `a60f784` | `9` |

命令原文**放在代码块里，不在表格里** —— 表格里的 `\|` 是 markdown 转义，原样复制会变成
「匹配字面 `|`」从而静默跑出 0；这正是 AGENTS.md 7m① 禁止的「命令跑不出同一个数」。
以下每一条都在仓库根执行，可整段原样复制：

```bash
# N1
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run ./internal/governance/corehygiene/cmd/corehygiene 2>&1 | grep -E "^文件|^status=|^口径指纹"

# N2
grep -rn "ErrBaselineMissing" --include=*.go . | wc -l

# N3
grep -rn "ErrBaselineInvalid" --include=*.go . | wc -l

# N4
grep -rn "ErrDirDigestMismatch" --include=*.go . | wc -l

# N5
grep -rn "RSI_COREHYGIENE_UPDATE" --include=*.go --include=*.tsx --include=*.md . | wc -l

# N6
grep -c "Baseline" internal/governance/corehygiene/check_test.go

# N7
grep -rln "基线" --include=*.go --include=*.tsx --include=*.md . | grep -v 'web/dist' | wc -l

# N8
sed -n '35,46p' internal/governance/corehygiene/naming.go | grep -c '"internal/'

# N9
grep -n "productTokens" internal/governance/corehygiene/naming.go | head -3

# N10
find internal/governance/corehygiene -name '*.go' -type f | wc -l
```

**逐目录 `.go` 文件数**（证明 `476` 不是凭空来的，也证明「按目录身份」这条判据有数据基础）：

```bash
for d in controlplane optimizer benchmark model agent worker knowledge meta global codingagent; do
  printf "%-16s %s\n" "$d" "$(find internal/$d -name '*.go' -type f | wc -l | tr -d ' ')"
done
printf "internal/adapter 顶层 .go: %s\n" "$(find internal/adapter -maxdepth 1 -name '*.go' -type f | wc -l | tr -d ' ')"
```

实测：`controlplane 208 / optimizer 58 / benchmark 17 / model 14 / agent 37 / worker 29 /
knowledge 8 / meta 6 / global 8 / codingagent 5 / internal/adapter 顶层 86`，
合计 `390 + 86 = 476`，与 N1 的 `文件 476` **互证**。
注意 `internal/adapter` 是 `checkedFlatDirs`（只扫顶层），另 10 个是 `checkedPackages`（递归）。

**N7 的 276 不要被误读成「要改 276 个文件」** —— 它包含大量无关的中文「基线」用法
（实验基线、性能基线等）。施工范围以 §5 的逐文件清单为准，用符号名定位，不要按「基线」二字全局替换。

---

## §1 目标与非目标

### 目标

把 P7a 的 **warning 模式**（判定 = 当前扫描结果相对基线的多重集增量）切成 **fail 模式**（判定 =
**绝对零**：Core 产品名违规 0 条且禁止依赖边 0 条），并**删除基线文件与整套基线机制**。

### 三条硬约束（违反任何一条 = 返工）

1. **不许让任何判据变松**。每条改动都要问：「如果有人严格照这条做，守卫会比现在更强还是更弱？」
   更弱就重写。§6 逐条过一遍。
2. **不许只删基线**。任何依赖基线的判据都必须给出替代，不能「因为没基线所以跳过」。
3. **数字带 base**。规格/PR/报告里的每个计数、行号、文件清单都要附可复现命令原文。

### 非目标（明确不做，避免范围膨胀）

- **不改 `coreDirDigest` 的拼接方案 / 版本号 `dirs/v1`**。把它扩成「目录 + 词表」混合指纹会让
  `TestCoreDirDigestCoreHygieneProperties` 的四条性质全部重写，且把两种不同语义塞进一个指纹。
  词表用 §4 Q3 的独立层钉死。
- **不写死每目录的具体文件数**（476 / 208 / 58 …）。那会随正常开发变化，逼人无脑更新常量 ——
  正是 p7a-design.md §3.5 反复警告的「行号/via 文件进账本 ⇒ 逼人无脑 regenerate」的翻版。
  只用「每目录 ≥ 1」，按**身份**比，不按**数量**比。
- **不改 `statusToHTTP` 的三态映射**（PASS/FAIL→200、ERROR→500）。绝对零下 FAIL 仍是
  「判定完成、结论不通过」，不是请求失败；200 合法。
- **不改 `scan` / `scanDeps` 的扫描算法本身**（AST 锚定、多重集指纹、import 闭包）。本批只改
  **判定链**与**口径钉死**。

---

## §2 现状判定链（base 逐行核实）

`internal/governance/corehygiene/check.go:246-323` 的 `checkWith`：

```
① res.FilesScanned == 0            → ERROR (ErrNoCoreFiles)              :268-271
② len(res.MissingDirs) > 0          → ERROR (ErrCoreDirMissing)           :272-276
③ len(res.ParseFailures) > 0        → ERROR (ErrParseFailed)              :277-281
④ LoadBaseline(abs) 失败             → ERROR (:284-287  ← 删基线后的阻塞点)
   base.FilesScanned <= 0           → ERROR (:293-295)
   base.CoreDirDigest != 当前 digest → ERROR (ErrDirDigestMismatch :296-300)
⑤ scanDeps 失败                     → ERROR (ErrScanIOFailed)             :303-306
⑥ diff(base, cur)：added/removed 任一 > 0 → FAIL，全 0 → PASS           :309-322
```

`check.go:234-236` 写死的不变式，**P7b 不许动**：

> 硬约束：「扫描结果为空」永远不等于「零违规」。缺基线、缺目录、解析失败、0 文件
> 四种情况都是「无法判定」，不是「通过」——允许它们变成 PASS 的那一刻，最省力的作弊
> 方式就从「改代码」变成「改环境」。

P7b 后这句话里「缺基线」这一项不再成立（基线整个消失），但**不变式本身必须保留并扩展**：
「信息不足 / 扫描口径被改小」永远不等于「零违规」。这是 §4 Q2 的立足点。

### 现状的两条致命通道（P7b 必须堵，否则是假绿）

**通道 A：CLI 把「基线缺失」吞成 exit 0。**
`cmd/corehygiene/main.go:105-109` 把 `ErrBaselineMissing` 改写成 `status=NO-BASELINE`，
`:120-123` 直接 `os.Exit(exitOK)`。删基线后 ⇒ CLI 打印 `NO-BASELINE（仅统计，不是通过）`
且 **exit 0**，而真门禁 `tests/core_hygiene_test.go:TestNoProductNamesInCoreHygiene` 走
`err != nil ⇒ Fatalf` ⇒ **红**。⇒ 出现「**CLI 绿、门禁红**」的分裂。谁按老习惯跑
`corehygiene | grep status=` 验收 P7b，看到 exit 0 就会误判做完。

**通道 B：`core_dir_digest` 是唯一能发现「扫描口径被改小」的判据，且它在 P7b 会随基线一起消失。**
`check.go:296` 比对的 digest 由 `coreDirDigest(cfg.Packages, cfg.FlatDirs)` **从配置算出**
（`naming.go:102-114`），与仓库内容无关 ⇒ 它检测的是 `naming.go` 里 `checkedPackages` /
`checkedFlatDirs` 两个列表的增删，以及路径在两组之间的移动（分隔符 `--flat--`）。

- 往列表里**加**目录 ⇒ 扫描面变大 ⇒ 绝对零判据自然覆盖，不会漏。
- 从列表里**删**目录（如删掉 `internal/worker`）⇒ 那 29 个文件**根本不进扫描** ⇒
  绝对零判据**必然通过**。基线在时 digest 会红并强制人显式确认；**基线删掉后无人发现**。

现有 ①②③ 三道全挡不住：目录在、文件在、能解析、文件数从 476 掉到 447 —— 三道全绿。
**`files_scanned` 总数下限也挡不住**：少扫 A 目录 27 个、多扫 B 目录 27 个，总数不变
（AGENTS.md 守卫失败形态 #5「等量替换」）。⇒ 替代判据必须**按目录身份**比，不能按总数。

**通道 C（隐藏）：词表被改小。** `productTokens = []string{"starrocks", "pulsar"}`
（`naming.go:82`）。删掉 `"pulsar"`，所有 pulsar 违规消失 ⇒ 绝对零 PASS。
digest 只覆盖目录清单，**完全不覆盖词表**。这是与通道 B 同构、但独立的一条。

---

## §3 目标判定链（绝对零）

```
① res.FilesScanned == 0                    → ERROR (ErrNoCoreFiles)        保留
② len(res.MissingDirs) > 0                  → ERROR (ErrCoreDirMissing)     保留
③ len(res.ParseFailures) > 0                → ERROR (ErrParseFailed)        保留
④ rep.CoreDirDigest != pinnedCoreDirDigest  → ERROR (ErrDirDigestMismatch)  ★替代
   len(emptyCoreDirs) > 0                   → ERROR (ErrCoreDirMissing)     ★新增
⑤ scanDeps 失败                             → ERROR (ErrScanIOFailed)       保留
⑥ len(res.Violations) > 0 || len(curEdges) > 0 → FAIL                     ★改
   否则                                      → PASS
```

**④ 必须在 ⑤ 之前**（沿用现状顺序）。理由见 `check_test.go:1530-1558`：ERROR 态下
`dependency_edges.current` 是 `[]` 而不是 `null`，前端靠它反推「这一步没跑」。口径门提前中止时
不能让 scanDeps 先跑出真实数据，否则「没扫」与「扫出 0」在数据层同形。

**⑥ 严格强于现状的 `added/removed` 判据**：现状下基线里承认的 473 条存量违规存在时，
`added=0 && removed=0` 就判 PASS；绝对零下**任何一条**违规或边都判 FAIL。
`removed` 也判 FAIL 这条 P7a「最重要的反作弊」在绝对零下**不需要替代** —— 因为不存在
「合法存量额度」，也就不存在「删旧增新复用额度」的攻击面。这一点必须在实现注释里写清，
否则工程师会以为漏了反作弊。

---

## §4 六问的唯一结论

### Q1 — 删基线后 `LoadBaseline` 及其错误分支如何处置？

**唯一结论：整条 ④ 从判定链移除，`baseline.go` 整个文件删除，`LoadBaseline` /
`writeBaseline` / `normalizeBaseline` / `Baseline` 类型 / `BaselinePath` /
`baselineSchemaVersion` / `baselineTextLimit` 一并删除；基线文件
`docs/governance/core-hygiene-baseline.json` 删除。**

`ErrBaselineMissing` 与 `ErrBaselineInvalid` 两个 sentinel **删除**（删掉 `LoadBaseline` 后它们
再无生产者；留着就是无消费者字段，且会让 `check_test.go:1473` 的「8 条路径逐条证过」变成假清单）。
`classifyBaselineErr`（`check.go:365-376`）删除。

**「信息不足不得 PASS」这条不变式由谁承载**：①②③（0 文件 / 缺目录 / 解析失败）+
⑤（依赖边扫描失败）+ **新增的 ④'**（口径钉死与逐目录非空，见 Q3）+ ⑥ 的前提
「判定只在扫描完整时发生」。四者合起来覆盖绝对零模式下「信息不足」的全部形态，
且每条都有独立断言（Q2）。

### Q2 — `MN08` 变成什么？（本规格最关键的一问）

**唯一结论：不能删成「没有测试」。** MN08 现在断言的是「缺基线不得当作无违规可对照」
（`check_test.go:371-389`），基线没了、这个具体错误码也没了；但它守护的**不是那个错误码**，
而是 `check.go:234-236` 的「信息不足时不得 PASS」。

**迁移成一组断言（6 条），每条单独删一次都要红**（判据活性 = 删掉它就红，不是跑绿）：

| 新用例 | 覆盖的「信息不足」形态 | 期望 | 变异手法（单独删一次） |
|---|---|---|---|
| `TestZeroFilesNeverPasses` | 0 文件 | `ErrNoCoreFiles` + ERROR | 删 `check.go:268-271` 的 ① ⇒ 红 |
| `TestMissingCoreDirNeverPasses` | 登记目录不存在 | `ErrCoreDirMissing` + ERROR | 删 ② ⇒ 红 |
| `TestParseFailureNeverPasses` | 有文件解析失败 | `ErrParseFailed` + ERROR | 删 ③ ⇒ 红 |
| `TestDepScanFailureNeverPasses` | import 图遍历失败 | `ErrScanIOFailed` + ERROR | 删 ⑤ ⇒ 红 |
| `TestScopeDriftNeverPasses` | 口径指纹与钉死常量不符 | `ErrDirDigestMismatch` + ERROR | 删 ④ 第一层 ⇒ 红 |
| `TestEmptyCoreDirNeverPasses` | 目录在但一个 .go 都扫不到 | `ErrCoreDirMissing` + ERROR | 删 ④ 第二层 ⇒ 红 |

**原 MN08 家族 5+1 处逐处处置**（行号均为 base）：

| 位置 | 现状 | 改成 |
|---|---|---|
| `check_test.go:371-389` `TestMissingBaselineCoreHygieneIsNotPass` | 断言 `ErrBaselineMissing` + `!BaselinePresent` | 拆成上表 6 个用例；函数名改 `TestInsufficientEvidenceNeverPasses`（表驱动） |
| `check_test.go:1197-1211` 六态 `UNKNOWN` 档 | 「故意不生成基线」造 UNKNOWN | 改用**解析失败** fixture 造 UNKNOWN；`assertFrontendInvariants` 的其余断言不变 |
| `check_test.go:1416-1419` 表驱动 case `ErrBaselineMissing_没有基线文件` | 无基线 | 换成 `ErrDirDigestMismatch_口径不符` case（用注入的错 digest 造） |
| `check_test.go:1425-1432` case `ErrBaselineInvalid_schema 版本不认识` | 写裸 JSON 坏基线 | **删除该 case**；空出的位置补 `ErrEmptyCoreDir_目录被清空` case |
| `check_test.go:1473-1479` `all := []error{...8 个 sentinel...}` | 8 条 | 重列为 **6 条**（`ErrRootMissing`, `ErrCoreDirMissing`, `ErrNoCoreFiles`, `ErrScanIOFailed`, `ErrParseFailed`, `ErrDirDigestMismatch`），删 2 个基线 sentinel；`seen` 自检随之改为 6 条 |
| `check_test.go:1540-1558` `TestCoreHygieneBaselineGatePrecedesDepScan` | 靠「没基线」钉顺序 | 改名 `TestCoreHygieneScopeGatePrecedesDepScan`，改用「口径不符」造提前中止，断言 `len(rep.DependencyEdges.Current)==0` 不变（**这条测的是顺序，必须保留**） |
| `cmd/rsi-web/core_hygiene_routes_test.go:230-250` 「缺基线 ⇒ 500」 | `hygieneNoBaselineRoot` | 改用**解析失败** fixture 造 ERROR，断言 HTTP 500 / `status=ERROR` / `errors` 非空 / `ViolationsLen != 0` / 三份数组是 `[]` 不是 `null` 全部**保留** |

`baselineFromScan`（`check_test.go:83-103`）等基线夹具 helper **全部删除**；改用
`fixtureConfig` + `cleanCore` 直接造干净仓库。`TestBaselineHasNoCoreHygieneVolatileFields`
（`:542-570`，MN15）删除 —— 它测的是「基线不含 line/via_files」，基线都没了，无对象可测。
`check_test.go:651` 的 `{"Baseline", reflect.TypeOf(Baseline{}), ...}` 字段形状断言删除。
**但 `check_test.go:633-649` 的 `Report` 逐键形状断言必须保留并更新**（删 8 个键、加 1 个键，见 §5），
它是「响应体不出现 null」的结构证据。

### Q3 — digest 的替代判据是什么？

**唯一结论：五层，运行时 2 层 + 测试 3 层，按身份比不按数量比。不许「因为没基线所以跳过」。**

**运行时层 1（身份）：口径指纹钉死成代码常量。**
在 `naming.go`（与 `checkedPackages` 同文件，让「改清单必须同时改常量」在 diff 里紧挨着）新增：

```go
// pinnedCoreDirDigest 是 P7b 钉死的扫描口径指纹（base a60f784 实测 9917e827358cac4f）。
// 它是 coreDirDigest(checkedPackages, checkedFlatDirs) 的期望值，
// 语义是「扫描口径」，不是「仓库内容摘要」—— 内容变了它必须不变。
const pinnedCoreDirDigest = "9917e827358cac4f"
```

`checkWith` 里 `if rep.CoreDirDigest != pinnedCoreDirDigest { return errorReport(..., ErrDirDigestMismatch, ...) }`。
`ErrDirDigestMismatch` **保留**，语义从「与基线不一致」改成「与钉死口径不一致」（注释同步改）。
这比现状**更强**：现状是「当前 digest vs 基线文件里的 digest」，两者都可变，改清单的人同时
regen 基线就过；现在是「当前 digest vs 代码常量」，改清单必须同时改常量，两处都在 diff 里。

**运行时层 2（身份）：逐目录非空 + 路径集合覆盖。**
`scanResult` 增加 `EmptyCoreDirs []string`（登记了但一个 `.go` 都没扫到的目录）。
`enumerateFiles` 在遍历每个 `cfg.Packages` / `cfg.FlatDirs` 起点后，统计该起点贡献的文件数；
为 0 的记入 `EmptyCoreDirs`。`checkWith` 的 ④ 第二层：`len(res.EmptyCoreDirs) > 0 ⇒ ERROR`。

为什么是「按目录身份」而不是「总数下限」：11 个登记目录**每一个**都要 ≥1 文件。
少扫 A 目录的全部文件会红；多扫 B 目录不会让 A 变绿。这正好堵住记忆里
「守卫失败形态 #5 等量替换」—— 总数 476 掉到 1 也能过，但 11 个身份里少一个就红。
**不写死具体文件数**（见 §1 非目标）。

**测试层 3（身份）：`TestPinnedScopeMatchesRuntimeConfig`。**
逐项字面量断言 `checkedPackages` == 10 项字面量切片、`checkedFlatDirs` == `["internal/adapter"]`、
`productTokens` == `["starrocks","pulsar"]`，且 `coreDirDigest(checkedPackages, checkedFlatDirs)
== pinnedCoreDirDigest`。**主体必须是代码可枚举的字面量**（AGENTS.md 7f），不许引用同一批变量
自己比自己（那是恒真的假断言）。这层拦「同时改清单 + 改常量」的等量替换变体，也堵通道 C。

**测试层 4（活性）：`TestScannerRecursesIntoSubdirs`。**
在 `t.TempDir()` 的 `internal/core/sub/child.go` 里放一条 `starrocks` 违规，断言 `scan` 扫得到。
变异：把 `enumerateFiles` 的 `filepath.WalkDir`（`scan.go:173`）换成 `os.ReadDir` ⇒ 红。
这层堵「遍历退化成只扫顶层」（层 2 挡不住：顶层仍有文件，每目录 ≥1 仍通过）。

**测试层 5（活性）：`TestProductTokensAreActuallyUsed`。**
分别在 fixture 里放 `starrocks` 与 `pulsar` 违规，断言各扫到 1 条。
变异：从 `productTokens` 删掉任一词 ⇒ 对应子例红。这层堵「层 3 断言通过但词表被架空」。

**五层必须分别删一次验证另一层能独立拦住**（AGENTS.md 守卫失败形态 #7「两层守卫 ≠ 两层都有效」）：
| 删掉的层 | 造的违规 | 应由谁独立拦住 |
|---|---|---|
| 1（常量比对） | 删 `checkedPackages` 一项 | 层 3（字面量清单） |
| 3（字面量清单） | 删一项 + 同步改常量 | 层 1（常量不随之变）⇒ 仍红 |
| 2（逐目录非空） | 清空某 Core 目录所有 .go | 层 1 拦不住（清单没变）、层 3 拦不住 ⇒ **必须靠层 2**，所以层 2 不可省 |
| 4（递归活性） | WalkDir → ReadDir | 层 1/2/3 全过 ⇒ **必须靠层 4** |
| 5（词表活性） | 删 `"pulsar"` | 层 1/2/4 全过 ⇒ **必须靠层 3 + 5** |

⇒ 结论：**五层都承重，没有任何一层是抄来的**。§7 把这张表变成可执行的变异清单。

### Q4 — `statusNoBaseline` 能否删？CLI 口径怎么改？

**唯一结论：走 (a) 整条删除，并顺带把 CLI 的 FAIL 退出码改成非零。**

删 `main.go:52-56` 的 `statusNoBaseline` 常量与注释、`:105-109` 的 `noBaseline` 分支、
`:120-123` 的 `case noBaseline`、`verdictLabel`（`:187-196`，删掉 NO-BASELINE 特判后它退化成
`return status`，整个函数删掉，`printSummaryTo` 直接写 `report.Status`）、
`:43` `exitOK` 注释里的 `NO-BASELINE`、`:64` `usage` 里的 `PASS/FAIL/NO-BASELINE`、
`:25` 文件头注释里的 regenerate 命令。

**关键延伸（fail 模式的核心，不许漏）**：现状 `main.go:131-138` 的 FAIL 分支 `os.Exit(exitOK)`，
理由写在 `main_test.go:359` —— 「P1 期间按设计一定有违规，非 0 会让统计脚本每一步都失败」。
**P7b 后这个前提消失了**：绝对零模式下 FAIL 是异常，不是常态。若 FAIL 仍 exit 0，
「fail 模式」在 CLI 这条路径上就是假的，正是 §2 通道 A 的变体。

唯一处置：新增 `exitFail = 3`；`PASS → 0` / `FAIL → 3` / `ERROR（无法判定）→ 1` /
`用法错误 → 2`。`usage` 同步改为四个码。FAIL 分支文案删掉「本工具只做统计，不是门禁」
（P7b 后 CLI 与门禁同口径），改成「判定 FAIL：Core 存在产品名违规或禁止依赖边」。
`--by-file` 模式下 **stdout 仍必须是完整纯 TSV**（末行 `TOTAL`），退出码在**输出完成之后**决定，
不许因为要非零退出就截断 TSV。

`main_test.go` 的 MN16 两条用例重写：
- `TestCLINoBaselineThenFail`（`:334-380`）→ 改名 `TestCLIPassFailRoundTrip`：干净仓库 `PASS exit 0`
  → 加违规 `FAIL exit 3` → 删违规 `PASS exit 0` → `--by-file` 下 FAIL `exit 3` 且 stdout 纯 TSV。
  这就是 Q5 三段式交叉校验在 CLI 层的落点。
- `TestCLIUndecidedExitCode`（`:387+`）→ 造 ERROR 的手法从「digest 故意错的基线」改成
  「`makeCoreFixture` 的 root 里删掉一个 Core 目录」⇒ `ErrCoreDirMissing` ⇒ `exit 1`。
  断言「无法判定 ⇒ 非零退出」不变。

### Q5 — `TestRegenerateBaselineShrinkOnly` 的归宿？三段式交叉校验能力怎么补？

**唯一结论：删除该测试与整个 `baseline_update_test.go`，删掉 `RSI_COREHYGIENE_UPDATE`
环境变量的全部 18 处引用（N5，含 `tests/core_hygiene_test.go:51`、
`web/src/pages/governance/CoreHygienePage.tsx:1354`、`main.go:25`、
`p7a-design.md` 的 5 处 —— p7a-design 是存档不动，但在本规格 §0 显式声明其失效）。**

它同时是「三段式构造交叉校验器」：① 跑守卫看 FAIL/removed → ② `UPDATE=1` 重生成 →
③ 再跑看 PASS 0/0，证明「扫描 → 写盘 → 回读 → 判定接受」这条链路自洽。基线没了，
写盘环节不存在，**但「构造自洽」的校验能力不能丢**。

替代：新增 `TestZeroModeConstructionCrossCheck`（包内，用 `t.TempDir()` fixture），
在**同一套 fixture 上依次变形**，每次都调 `checkWith` 断言：

| 步 | 变形 | 期望 |
|---|---|---|
| 1 | 干净 Core 仓库 | PASS，`ViolationTotal==0`，`len(Current)==0` |
| 2 | 加 1 条 `starrocks` 违规 | FAIL，`ViolationTotal==1` |
| 3 | 删掉该违规 | PASS（回到 1） |
| 4 | 加 1 条禁止依赖边 | FAIL，`len(Current)==1` |
| 5 | 删掉该边 | PASS |
| 6 | 从 `cfg.Packages` 删一项 | ERROR `ErrDirDigestMismatch` |
| 7 | 清空某 Core 目录的 .go | ERROR `ErrCoreDirMissing` |

这是「同一对象上依次变形」的交叉校验，等价于原三段式；且**更强** —— 原测试只证「账本与扫描一致」，
新测试证「判定真的随输入变化」，步 2/4 删掉任一 FAIL 判定都会红（判据活性）。

**逐个字段的删留清单**（留下的必须有消费者，AGENTS.md 禁止无消费者字段）：

| 符号 | 处置 | 理由 / 替代消费者 |
|---|---|---|
| `baseline.go` 整个文件 | **删** | 基线机制整体消失 |
| `baseline_update_test.go` 整个文件 | **删** | 由 `TestZeroModeConstructionCrossCheck` 替代 |
| `docs/governance/core-hygiene-baseline.json` | **删** | P7b 的交付项 |
| `Report.BaselinePath` / `BaselinePresent` / `BaselineSchemaVersion` / `BaselineGeneratedAt` / `BaselineViolationTotal` / `BaselineEdgeTotal` | **删 6 个** | 前端 BaselineCard 改造为 ScopeCard 后无消费者 |
| `Report.CoreDirDigest` | **保留** | 改语义为「本次扫描口径指纹」，由 ScopeCard 与 ④ 第一层消费 |
| `Report.Added` / `Report.Removed` / `EdgeReport.Added` / `EdgeReport.Removed` | **删 4 个** | 绝对零无「增量」概念；前端四态不再需要。**留着恒空会制造「没有新增」的假安慰**（记忆 §五「为 0 的展示」） |
| `Report.Violations` / `DependencyEdges.Current` | **保留** | 明细表数据源；绝对零下它们就是 FAIL 的全部证据 |
| `ErrBaselineMissing` / `ErrBaselineInvalid` | **删** | 无生产者 |
| `ErrDirDigestMismatch` | **保留** | ④ 第一层，语义改为「与钉死口径不符」 |
| `classifyBaselineErr` | **删** | 无消费者 |
| `diffViolations` / `diffEdges` / `toMultiset` / `diff` / `multiset` / `violationFingerprints` / `edgeFingerprints` / `pickViolations` / `pickEdges` / `pickByFingerprint` / `violationFingerprint` / `edgeFingerprintOf` | **删整套** | 多重集增量比对在绝对零下无对象可比。`sortViolations` / `sortEdges` **保留**（`scan` / `deps` 仍用） |
| `Violation.forBaseline` / `Edge.forBaseline` / `truncateRunes` | **删** | 仅基线归一化消费 |
| `shortDigest` | **保留** | ④ 第一层的 ERROR 文案要显示指纹短码 |
| `BaselinePath` / `baselineSchemaVersion` / `baselineTextLimit` | **删** | 同上 |
| `coreDirDigest()` / `CoreDirDigest()` | **保留** | `CoreDirDigest()` 当前仅被基线与面板消费；改造后由 `TestPinnedScopeMatchesRuntimeConfig` 与 ScopeCard 消费，若最终无运行时消费者则删导出版、留私有版 |

**`check.go:55-76` 的 Report 字段表注释必须逐行同步更新**（删 10 行、改 1 行），
不能留着「→ 消费点：BaselineCard」这种指向已删前端的悬空指针（AGENTS.md 禁止悬空指针）。

**★ 删 `Added`/`Removed` 的连带影响面（实测，不点明就会漏）**：这是本批最容易「照做做漏」的一处 ——
字段表删 4 行只要 10 秒，但引用它们的代码有 4 个 Go 文件 + 前端 54 行。base 实测：

```bash
grep -cE "\.Added|\.Removed|Added:|Removed:" internal/governance/corehygiene/check_test.go   # 24
grep -rnE "\.Added|\.Removed" --include=*.go . | cut -d: -f1 | sort | uniq -c | sort -rn
grep -nE "\.added|\.removed|baseline_" web/src/pages/governance/CoreHygienePage.tsx | wc -l   # 54
grep -rlnE "\.Added|\.Removed" --include=*.go . | wc -l                                        # 4
```

`grep -rnE ... | cut -d: -f1 | sort | uniq -c | sort -rn` 实测分布：
`check_test.go 24` / `cmd/corehygiene/main.go 13` / `tests/core_hygiene_test.go 4` / `check.go 4`。

- `check_test.go` 的 24 行：MN04/MN11/MN13 那批「多重集增量」用例**整批重写**，断言目标从
  `rep.Added`/`rep.Removed` 改成 `rep.ViolationTotal` / `rep.Violations` /
  `rep.DependencyEdges.Current` / `rep.Status`。**不是删掉这些用例** —— 它们证明的是
  「删旧增新 / 同数互换 / 改写绕不过」等在绝对零下**依然成立且更强**的性质（任何非零都 FAIL），
  要保留测试意图、换断言方式。
- `main.go` 的 13 行：`printDiff` / `diffTarget` / 汇总行里的 added/removed 明细**删除或改写**成
  直接打印 `Violations` / `Current`；FAIL 分支文案按 Q4 改。
- `tests/core_hygiene_test.go` 的 4 行：失败信息里打印 added/removed 的循环改成打印 `Violations` / `Current`。
- 前端 54 行：`:1211-1255` 的「新增违规（added）」「待扣基线（removed）」两张 KPI 卡、
  `:1350+` 的两个 Alert、`:1087-1099` 的 `nothingToCompare` 判据、`:636/649` 的响应体逐键形状断言，
  全部按 Q6 四态重算。

**验收**：施工后 `grep -rnE "\.Added|\.Removed" --include=*.go .` 与
`grep -nE "\.added|\.removed" web/src/pages/governance/CoreHygienePage.tsx` 都必须**零命中**。
留着任何一处，前端就会显示一张恒为 0 的「新增违规」卡 —— 那是「没有新增」的假安慰，
比不显示更危险（记忆 §五：为 0 的展示必须能回答「真 0 还是没跑」）。

### Q6 — 前端与 HTTP 状态语义

**唯一结论：三态映射不变，六态收敛成四态，BaselineCard 改造为 ScopeCard，删光一切「基线 / 差值 / regenerate」字样。**

**HTTP（`cmd/rsi-web/core_hygiene_routes.go`）**：
- `statusToHTTP`（`:98-113`）三态映射 **逻辑不变**，只改注释里的举例：
  「缺基线 / 口径漂移」→「口径不符 / 0 文件 / 解析失败」。
- `handleCoreHygiene` 的 `enforceErrorStatus` 双保险（`:79-96`）**保留**。
- `core_hygiene_routes_test.go:230` 的「缺基线 ⇒ 500」按 Q2 表格改为「解析失败 ⇒ 500」；
  三态用例（PASS/FAIL/ERROR 各 200/200/500）**全部保留**。
- `p7a-design.md:698-702` 验收表中「缺基线文件 → 500」「基线 schema 版本不符 → 500」两行
  在**本规格**中作废；「口径漂移（digest 不符）→ 500」改为
  「口径与钉死常量不符 → 500」。p7a-design.md 存档不改。

**前端（`web/src/pages/governance/CoreHygienePage.tsx`，base 1562 行）**：

- **六态 → 四态**。`Verdict`（`:285`）收敛为
  `'PASS' | 'FAIL' | 'INVALID' | 'UNKNOWN'`：
  - `BASELINE_OK`（青，存量被基线覆盖）→ **删**：绝对零下不存在「合法存量」。
  - `FAIL_PENDING`（橙，待扣账）→ **删**：基线没了，没有账可扣。
  - `FAIL_ADDED`（红）→ 改名 `FAIL`，判据从 `added 非空` 改成
    `status==='FAIL'`（后端已保证 FAIL ⇒ 违规或边非零）。
  - `INVALID`（红，状态与数据矛盾）→ **保留但重定义**：
    `PASS` 却 `violation_total>0 || edges.current>0`，或 `FAIL` 却两者皆 0 ⇒ INVALID。
    这是「后端契约违约」的双保险，不能丢。
  - `UNKNOWN`（灰红）→ 保留，判据不变（`errors` 非空 / `files_scanned<=0` / 渲染层短路）。
  - `decideVerdict` 的**判决顺序不可调换**（`:320` 的 ①→⑥）：② `errors` 非空必须在 ④ 之前。
- **色域**（`:45` `COLOR`、`:472-477`）：绿（PASS）、红（FAIL / INVALID）、灰红（UNKNOWN）。
  **青 `cyan` 与橙 `orange` 从状态色集合退役**（它们是 P1 迁移期专用）。分类色仍只用蓝/紫/灰，
  灰专表「无/未扫描/零值」。`:456-465` 的 `verdictTone`、`:1087-1099` 的
  `nothingToCompare` / `edgesScanned` 判据要按四态重算。
- **BaselineCard → ScopeCard**（`:1508-1558`）。删 6 个基线字段的解析（`:234-240`）与展示，
  新增展示三项：
  1. 口径指纹（前 8 位 + Tooltip 全值），**并标注是否与 `pinnedCoreDirDigest` 一致**（中性色，
     事实陈述不借用状态色 —— 记忆 §六）；
  2. 登记目录清单（10 + 1，**逐项可枚举**，这是「扫描口径」的主体）；
  3. **每目录扫到文件数**（对应 §4 Q3 层 2 的 `EmptyCoreDirs`，新 Report 字段
     `ScopeFilesByDir map[string]int` 或等价结构）。
- **「为 0 的展示必须能回答真 0 还是没跑」**（记忆 §五）：
  - 违规 0：只在 `verdict==='PASS'` 且 `files_scanned>0` 且 `errors` 空时显示为「0 条」，
    其余显示「—」。
  - 依赖边 0：`edgesScanned` 判据从「`current.length>0 || verdict ∈ 四态`」改成
    「判定已完成（PASS/FAIL/INVALID）且 `files_scanned>0`」；答不上来显示「—」。
  - **删掉所有「基线 N 条 · 差值 +M」的算术**（`:1175-1198`）。基线缺失时
    `baseline_violation_total` 恒为 0，差值会凭空造出一条「精确到个位、可以拿去汇报」的假债务。
  - `newReport` 的切片初始化（`:335-353`）**不许删**：ERROR 态下 `current: []` 而非 `null`
    是数据层区分「扫出 0」与「没扫」的唯一手段。
- **`web/dist/` 是构建产物**（base 里 `CoreHygienePage-2qKiZ9TT.js` 含全部旧文案），
  P7b 施工完必须重新构建前端并按项目约定更新本地 `bin/rsi-web`；**UI 改动必须本地 Chrome
  实际打开验证**，不能只看代码。

---

## §5 逐文件改动清单

| 文件 | 改动 |
|---|---|
| `internal/governance/corehygiene/naming.go` | 新增 `pinnedCoreDirDigest` 常量；`checkedPackages` 上方注释里「必须重生成基线」改成「必须同步改常量 + 过 `TestPinnedScopeMatchesRuntimeConfig`」；`coreDirDigest` 注释里「与基线 core_dir_digest 比对」改成「与钉死常量比对」 |
| `internal/governance/corehygiene/scan.go` | `scanResult` 加 `EmptyCoreDirs []string`；`enumerateFiles` 逐起点统计文件数、为 0 则记入；**不改 AST / 遍历算法** |
| `internal/governance/corehygiene/check.go` | 判定链改 §3；删 2 个 sentinel、`classifyBaselineErr`、整套多重集比对、10 个 Report 字段；`Report` 字段表注释同步；`newReport` 保留三份 `[]` 初始化、去掉已删字段初始化；`shortDigest` 保留 |
| `internal/governance/corehygiene/baseline.go` | **删除整个文件** |
| `internal/governance/corehygiene/baseline_update_test.go` | **删除整个文件** |
| `docs/governance/core-hygiene-baseline.json` | **删除** |
| `internal/governance/corehygiene/check_test.go` | 删基线夹具 helper 与 MN15 用例；`Report` 逐键形状断言更新；MN08 家族按 Q2 表格迁移；新增 Q2 六用例 + Q3 三个测试 + Q5 交叉校验 + 变异对照 |
| `internal/governance/corehygiene/cmd/corehygiene/main.go` | 删 `statusNoBaseline` / `verdictLabel` / `noBaseline` 分支；加 `exitFail=3`；改 `usage` / `exitOK` 注释 / FAIL 文案；`printSummaryTo` 去掉基线两行、改 `status=` 行 |
| `internal/governance/corehygiene/cmd/corehygiene/main_test.go` | MN16 两条用例按 Q4 重写；`writeEmptyBaseline` 等 helper 删除 |
| `cmd/rsi-web/core_hygiene_routes.go` | 仅改注释举例；映射逻辑与双保险不动 |
| `cmd/rsi-web/core_hygiene_routes_test.go` | `:230` 的 ERROR fixture 从「缺基线」改成「解析失败」；三态用例与响应体形状断言保留 |
| `tests/core_hygiene_test.go` | 头注释改「绝对零」；失败信息删 regenerate 命令、改打印 `Violations` / `Current` 明细；**新增断言** `Status==PASS ⇒ ViolationTotal==0 && len(Current)==0`（前端 INVALID 的后端对应）；`FilesScanned<=0` 第二道保留 |
| `web/src/pages/governance/CoreHygienePage.tsx` | 六态→四态；删 10 个字段解析；BaselineCard→ScopeCard；删差值算术；色域收敛；`web/dist` 重新构建 |
| `docs/development/global-development-plan.md` | P7b 行按「做完一个更新一个」标完成并纠正描述（违规 0 / 边 0 / 基线已删 / fail 模式） |
| `docs/governance/p7b-design.md` | 本文件（规格） |

**不修改**：`p7a-design.md`（历史存档）、`scan` 的 AST 锚定逻辑、`deps.go` 的 import 闭包、
`statusToHTTP` 的映射逻辑、`exemptDirs` 及其测试。

---

## §6 判据增删对照表（逐条回答「变强还是变弱」）

| # | 现状判据 | P7b 处置 | 替代者 | 替代者单独删一次会不会红 | 净效果 |
|---|---|---|---|---|---|
| 1 | 0 文件 ⇒ ERROR | 保留 | — | 会（`TestZeroFilesNeverPasses`） | 不变 |
| 2 | 缺 Core 目录 ⇒ ERROR | 保留 | — | 会 | 不变 |
| 3 | 解析失败 ⇒ ERROR | 保留 | — | 会 | 不变 |
| 4 | 依赖边扫描失败 ⇒ ERROR | 保留 | — | 会 | 不变 |
| 5 | 基线缺失 ⇒ ERROR | **删** | 「基线」概念消失；信息不足由 1/2/3/4 + 6/7 承载 | 6/7 各自会红 | 不变（该状态不再可达） |
| 6 | 基线 schema 不符 ⇒ ERROR | **删** | 同上 | 同上 | 不变（该状态不再可达） |
| 7 | 基线 `files_scanned<=0` ⇒ ERROR | **删** | 层 2「逐目录非空」 | 会（`TestEmptyCoreDirsNeverPasses`） | **更强**（原判据只认基线里那个数） |
| 8 | digest vs **基线** ⇒ ERROR | **换成** digest vs **代码常量** | 层 1 `pinnedCoreDirDigest` | 会（`TestScopeDriftNeverPasses`） | **更强**（常量改不了不用 regen 基线） |
| 9 | `added` 非空 ⇒ FAIL | **删** | ⑥ 绝对零：任何违规/边非零 ⇒ FAIL | 会（交叉校验步 2/4） | **更强**（原判据承认 473 条存量） |
| 10 | `removed` 非空 ⇒ FAIL（防额度复用） | **删** | 无需替代：绝对零下不存在「合法存量额度」 | — | 不变（攻击面消失） |
| 11 | 门禁 `Status != PASS ⇒ Fatalf` | 保留 + 加「PASS ⇒ 违规/边皆 0」 | — | 会 | **更强** |
| 12 | 前端 `errors` 非空压掉 PASS（双保险） | 保留 | — | 会 | 不变 |
| 13 | CLI 缺基线 ⇒ `NO-BASELINE` + exit 0 | **整条删** | ERROR ⇒ exit 1；FAIL ⇒ exit 3 | 会（MN16 重写后） | **更强**（消灭「CLI 绿、门禁红」分裂） |
| 14 | CLI FAIL ⇒ exit 0 | **改** exit 3 | 见 #13 | 会 | **更强** |
| 15 | `TestRegenerateBaselineShrinkOnly` 三段式校验 | **删** | `TestZeroModeConstructionCrossCheck` 七步变形 | 会（步 2/4 删 FAIL 判定即红） | **更强**（证「判定随输入变」而非「账本与扫描一致」） |
| 16 | `TestBaselineHasNoCoreHygieneVolatileFields`（MN15） | **删** | 无对象可测 | — | 不变 |
| 17 | `TestCoreHygieneBaselineGatePrecedesDepScan`（顺序） | **改名保留** | `TestCoreHygieneScopeGatePrecedesDepScan` | 会 | 不变（顺序约束未松） |
| 18 | `core_dir_digest` 是「口径指纹」不是内容摘要 | 保留 | — | — | 不变 |

**结论：18 条里 0 条变松，8 条变强，10 条持平。** 若施工中发现某条实际变松，停下报告，不许自行放宽。

---

## §7 测试与变异清单

### 必跑（每条贴 `=== RUN` 计数，不只贴 `ok`）

**口径自检（base 实测）**：初稿写的 `-run 'Test(...|CoreHygiene|CoreDirDigest)'` 是**未锚定的宽口径**，
Go 的 `-run` 是正则子串匹配，会把 `TestScanCoreHygieneDetects...` 等 19 个旧测试一起匹配进来 ——
`ok` 只说明「匹配到的都过了」，不说明「匹配到了该匹配的」（记忆 §三）。实测：

```bash
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/governance/corehygiene \
  -run 'Test(InsufficientEvidence|ZeroMode|Scope|Pinned|Scanner|ProductTokens|CoreHygiene|CoreDirDigest)' -list .
```

在 base 上列出 19 个测试，**全部是含 `CoreHygiene` 子串的旧测试**，P7b 新增的测试一个都没匹配到
（它们还不存在）。⇒ 验收必须用**精确锚定**的清单，逐个点名：

```bash
# A. P7b 新增判据（逐个点名，^ 锚定；-v 后数 === RUN 行数，必须等于 13）
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/governance/corehygiene -v \
  -run '^(TestInsufficientEvidenceNeverPasses|TestZeroModeConstructionCrossCheck|TestPinnedScopeMatchesRuntimeConfig|TestScannerRecursesIntoSubdirs|TestProductTokensAreActuallyUsed|TestScopeDriftNeverPasses|TestEmptyCoreDirNeverPasses|TestZeroFilesNeverPasses|TestMissingCoreDirNeverPasses|TestParseFailureNeverPasses|TestDepScanFailureNeverPasses|TestCoreHygieneScopeGatePrecedesDepScan|TestCoreDirDigestCoreHygieneProperties)$'

# B. 全包回归（不指定 -run，避免「匹配到了该匹配的」无法判断）
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/governance/corehygiene/... -v

# C. 其它包
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./cmd/rsi-web -run 'TestCoreHygiene|TestDumpHygiene' -v
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./tests -run '^TestNoProductNamesInCoreHygiene$' -v
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./...
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go vet ./internal/governance/corehygiene/... ./cmd/rsi-web
```

A 里的 13 个名字是 §4 Q2 / Q3 / Q5 要求新增或改名的**完整集合**；施工后
`-list . | grep -c '^Test'` 与 A 的 `=== RUN` 计数要一起贴进报告。
注意 `agent` 包并行测试超时是 CPU 争抢，不纳入本批验收。

### 变异清单（每条先 `go build` 确认变异体编译通过，再看是否变红）

| V# | 变异 | 必须变红的测试 |
|---|---|---|
| V1 | 删 `check.go` 的 ①（0 文件） | `TestZeroFilesNeverPasses` |
| V2 | 删 ②（缺目录） | `TestMissingCoreDirNeverPasses` |
| V3 | 删 ③（解析失败） | `TestParseFailureNeverPasses` |
| V4 | 删 ⑤（scanDeps 失败） | `TestDepScanFailureNeverPasses` |
| V5 | 删层 1（常量比对） | `TestScopeDriftNeverPasses` |
| V6 | 删层 2（`EmptyCoreDirs` 判定） | `TestEmptyCoreDirNeverPasses` |
| V7 | 从 `checkedPackages` 删 `internal/worker` **且同步改常量** | `TestPinnedScopeMatchesRuntimeConfig`（层 3） |
| V8 | `WalkDir` → `ReadDir` | `TestScannerRecursesIntoSubdirs`（层 4） |
| V9 | 从 `productTokens` 删 `"pulsar"` | `TestProductTokensAreActuallyUsed`（层 5） |
| V10 | ⑥ 改成「只看 `FilesScanned>0` 就 PASS」 | `TestZeroModeConstructionCrossCheck` 步 2/4 |
| V11 | 把 ④ 挪到 `scanDeps` 之后 | `TestCoreHygieneScopeGatePrecedesDepScan` |
| V12 | 删 `enforceErrorStatus` | `core_hygiene_routes_test.go` 的 `TestCoreHygieneErrorsForceErrorStatus` |
| V13 | `newReport` 里 `Current` 不初始化（变 `null`） | `TestDumpHygieneResponseBodies` |
| V14 | CLI FAIL 仍 `exit 0` | `TestCLIPassFailRoundTrip` |

**变异必须在 `git worktree --detach <ref>` 里跑**，不在共享工作区原地改（记忆 §十五）。
改完先 `grep` 确认变异真生效，再 `go build`，再看红绿 —— 编译失败时 `grep "^ok "` 无输出，
容易被误读成「测试没抓到」。

### 对照变异（本规格最有价值的证据形态）

V7/V8/V9 要各跑**两次**：一次只改代码（旧写法下应当全绿 ⇒ 证明该 bug 在旧守卫下 100% 不可见），
一次加上新层（应当红）。报告里把「旧写法全绿 / 新写法红」并排列出来。

---

## §8 施工顺序（哪些必须同一 commit）

**必须同一 commit**（否则中间态「基线删了但 Check 还读基线」会让门禁立刻全红）：

1. `naming.go`：`pinnedCoreDirDigest` 常量 + 注释
2. `scan.go`：`EmptyCoreDirs`
3. `check.go`：判定链 §3 + 删字段/机制 + 字段表注释
4. 删 `baseline.go` / `baseline_update_test.go` / 基线 JSON
5. `main.go` CLI + `main_test.go` MN16 重写
6. `tests/core_hygiene_test.go` 门禁
7. `check_test.go` / `core_hygiene_routes_test.go` 全部测试迁移
8. 前端 `CoreHygienePage.tsx` + `web/dist` 重新构建
9. `docs/development/global-development-plan.md` 状态更新
10. `docs/governance/p7b-design.md`（本规格）

严格 TDD：先写测试再实现。若做不到单 commit，用 `git worktree` 隔离，合并前确保
`CGO_ENABLED=0 go test ./tests -run TestNoProductNamesInCoreHygiene` 在最终态为绿。

---

## §9 验收判据（全部满足才算 P7b 完成）

1. `docs/governance/core-hygiene-baseline.json` **不存在**（`git ls-files` 查不到）。
2. `grep -rnE "RSI_COREHYGIENE_UPDATE|ErrBaselineMissing|ErrBaselineInvalid|statusNoBaseline|NO-BASELINE" --include=*.go --include=*.tsx .` **零命中**。
   用 `-E` + `|`，**不要用 BRE 的 `\|`**（初稿写错了：本仓反复强调 POSIX ERE 不认 `\b`/`\s`，
   两种方言混用会让人误判命令口径）；`--include` 要显式写。
   自检：该命令在 base 上命中 **54 行**（`... | wc -l` 实测），P7b 后必须为 0。
3. 守卫实跑：`status=PASS`、`文件 476`（允许随正常开发变化）、`违规 0`、`依赖边 0`，
   **输出里不再有「基线」字样**。
4. `CGO_ENABLED=0 go test ./tests -run TestNoProductNamesInCoreHygiene -v` 绿。
5. CLI：干净仓库 `exit 0`；插一条违规 `exit 3` 且 `status=FAIL`；解析失败 `exit 1`；
   `--by-file` 下 FAIL 的 stdout 仍是完整纯 TSV（末行 `TOTAL`）。
6. HTTP：PASS/FAIL → 200、ERROR → 500；ERROR 态三份数组是 `[]` 不是 `null`。
7. 前端 Chrome 实际打开：四态渲染正确、ScopeCard 显示 10+1 目录与每目录文件数、
   违规 0 与依赖边 0 都能回答「真 0 还是没跑」、**页面上没有任何「基线 / 差值 / regenerate」字样**。
8. §7 的 V1–V14 变异**全部变红**，V7/V8/V9 的对照变异给出「旧写法全绿 / 新写法红」。
9. `go build ./...` 与 `go vet` 通过；`bin/rsi-web` 已更新。
10. 计划状态已按「做完一个更新一个」更新，`grep -nE "⬜|🟡" docs/development/global-development-plan.md`
    里 P7b 行不再有未完成标记。

---

## §10 风险与诚实标注

- **改动面大**：本批同时动判定链、CLI、HTTP、前端、测试、文档。这是「不许只删基线」的必然代价 ——
  留着 `Added/Removed` 恒空字段或旧前端六态，都会制造「没有新增」的假安慰。
- **`web/dist` 构建产物**：base 里含全部旧文案，不重新构建会让人在浏览器看到「基线」字样而误判
  P7b 没做完。必须重构建 + Chrome 验证。
- **「基线」二字全局替换是禁区**：N7 的 276 个文件里绝大多数是无关中文（实验基线、性能基线）。
  只按 §5 清单和符号名改。
- **`p7a-design.md` 存档不改**，但它里面的验收表/命令在 P7b 后失效。本规格 §4 Q6 显式声明，
  施工者与后续评审以本规格为准。
- **遗留项**（不在 P7b 范围，须在阶段报告里如实写「未解，转 XX」）：
  #21 `dg:465` 归因注释、#23 `make test` 永久红 / 无 CI、#29 `AllowUnobserved` 设计决策。
  按「遗留项不能连挂三轮」规则，下一轮必须排入执行序。

---

## §11 与三条硬约束的逐条对账

| 硬约束 | 落实处 |
|---|---|
| 不许让任何判据变松 | §6 的 18 行对照表：**0 松 / 8 强 / 10 平**；§4 Q2 的 6 条断言每条「删一次就红」 |
| 不许只删基线 | §4 Q3 五层替代（运行时 2 + 测试 3）、§4 Q5 交叉校验七步、§4 Q4 CLI 非零退出 |
| 数字带 base | §0 的 N1–N10 全部带 base + 完整命令原文 + 实测值；476 有逐目录分解互证 |

> **最后一句**：前面 8 轮的教训是「规格里的错都是『照做会做错』」。所以每改一条都问一遍：
> **「如果有人严格照这条做，守卫会比现在更强还是更弱？」** 若答案是「更弱」，那条就要重写。
