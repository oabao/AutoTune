# P7a 可实现规格：Core 卫生守卫（corehygiene）

> 状态：**可实现规格**（架构师 高见远，2026-12-08）
> 适用分支：`feat/p7a-core-hygiene-guard`
> 效力：本文是 P7a 的**唯一施工依据**。与本文冲突的实现，以本文为准。
> 上游依据：`docs/architecture/platform-positioning.md` §10.1 §10.2；`docs/development/global-development-plan.md` P7a；`AGENTS.md`。

---

## 0. 已完成的自查（写规格前实际跑过的验证）

### 0.1 我 grep / 运行验证过的符号与行号

| 引用对象 | 验证方式 | 结论 |
|---|---|---|
| `docs/architecture/platform-positioning.md` §10.1 §10.2 | `sed -n '365,408p'` | §10.1 目录表 12 行，**缺 `internal/codingagent`**；§10.2 七项检查表 |
| `docs/development/global-development-plan.md` P7a | `sed -n '90,145p'` | P7a 原文要求「基线 txt + 总数比较」，**已被 codex Q2 推翻**，本文不采用 |
| `AGENTS.md`「不许无消费者字段」 | `cat` | 判例：`internal/worker/failure_facts_test.go:37` `TestFailureFactsFieldSetIsFrozen` |
| `internal/adapter/component.go` | `grep -n -i` | L14 `StarRocksComponentAdapter`、L38 `PulsarComponentAdapter`（各 1 个 C1） |
| `internal/controlplane/component.go` | AST 扫描 | C1=38 / C2=2 / C3=14，共 54 处（`supportsDomainOp`、`InvokeDomainOperation`、`callStarRocks`、`callPulsar`、`restoreComponentConfig`） |
| `internal/knowledge/domain/domain.go` | `grep -n -i` | L16 `StarRocksKnowledge`、L65 `PulsarKnowledge` |
| `internal/controlplane/programs.go` | `grep -n 'ID: "starrocks"\|ID: "pulsar"'` | 确认在 **L263 / L264**（内置注册表硬违规） |
| `internal/adapter/bootstrap/bootstrap.go` | `sed -n '1,40p'` | L1 包注释自述 **Composition Root**，import 全部 10 个具体 Adapter |
| `internal/adapter/sourceutil/` | `grep -n "rsi-platform"` | **零** 内部 import，语言无关，0 违规 ⇒ 合法共享包 |
| `cmd/rsi-web/main.go` | `grep -n` | L688 `api := r.Group("/api/v1", controlplane.RequireAuth(signer))`；L992 `mountCodeIndexRoutes(api, …)`；L1118/1176/1217/1234 `RequirePermission(rbac.ActionManageAdapters)` |
| `internal/controlplane/middleware.go` | `grep -n "func RequirePermission"` | **L56**，签名 `RequirePermission(action string) gin.HandlerFunc` |
| `internal/rbac/rbac.go` | `sed -n '1,90p'` | 动作常量 L17–L25；`ActionView` 全部 7 角色持有；`ActionViewAudit` 仅 org_admin/auditor |
| `cmd/rsi-web/codeindex_routes.go` | `cat` | 路由挂载/权限/错误体风格样板（`gin.H{"error": …}`） |
| `web/src/App.tsx` | `sed -n '1,90p'` | L38–40 lazy 导入 governance 三页；L75–79 governance 路由 |
| `web/src/layout/AppLayout.tsx` | `sed -n '1,140p'` | L78–86 `governance` 分组 4 个子项 |
| `web/src/api/client.ts` | `sed -n '60,140p'` / `grep -n listAdapters` | `request<T>(path, init)` L69；`errorMessage` 解析 `{error}` |
| `web/src/pages/governance/PluginRegistryPage.tsx` | `cat` | 页面样板：`useQuery` + `Card` + `Table` + `isError` 重试 + 空态文案 |
| `go.mod` | `head -5` | `module rsi-platform`，`go 1.22.0` |
| Go 工具链 | `/Users/zmb/rsi-toolchain/go/bin/go version` | `go1.22.5 darwin/arm64` |
| 现有 `internal/governance` | `ls` | **不存在**，须新建 |
| 现有 `docs/governance/` | `ls` | 空目录（无历史基线冲突） |
| `scripts/core-product-names.sh` | `cat` + 两种模式实跑 | 分派条件 L22 `[ -d internal/governance/corehygiene ]`；`--by-file` 实测输出 **0 条**（缺陷 D1） |
| `scripts/prototype/corescan/main.go` | `cat` | 排除条件只有 `adapter/starrocks/` 与 `adapter/pulsar/`（**漏 bootstrap**）；`os.Args[1]` 无条件当 root（D1 的根因，L15-18） |

### 0.2 我跑出的权威数字（一次性原型 AST 扫描器 + 对已提交脚本的复核）

口径：Core = `internal/{adapter 顶层 *.go, controlplane, optimizer, benchmark, model, agent, worker, knowledge, meta, global, codingagent}`，**豁免** `internal/adapter/bootstrap/`、`internal/adapter/starrocks/`、`internal/adapter/pulsar/`、其余 `internal/adapter/<sub>/`。

| 指标 | 数值 |
|---|---|
| 扫描文件数 | **503** |
| 含违规文件数 | **58** |
| 违规条目数（按本文算法） | **473** |
| C1 标识符 | **83**（12 文件） |
| C2 字符串 | **246**（27 文件） |
| C3 注释 | **144**（50 文件） |
| 生产 / 测试拆分 | 生产 **25 文件 141 条**；测试 **33 文件 332 条** |
| 按包分布 | adapter 154、controlplane 199、global 59、knowledge/domain 25、optimizer 22、agent 6、worker 6、model 2 |
| Core→禁止目标的依赖边 | **24 条**（全部测试边，分布在 **35 个 `_test.go`**，其中 **24 个文件文本违规为 0**） |
| Core 生产代码的禁止依赖边 | **0** |
| 解析失败 | **0** |

### 0.3 与既有数字的逐项对账（**已完全算平，不是「口径差」的托辞**）

交接材料写「51 个文件含产品名」。实测通过多轮迭代得到「**58 文件 / 473 条**」。中间出现过三组数字，现在都能逐项对上：

| 数字 | 出处 | 说明 |
|---|---|---|
| 60 文件 / 460 处 | **原型 v1（历史版本）** | 该版本原型两个缺陷叠加：① 排除条件只有 `adapter/starrocks/` 与 `adapter/pulsar/`，**没排除 `adapter/bootstrap/`**；② 注释按节点计（未按 token 拆分）。**这两个缺陷已于 §0.4 修复，现在的原型不再输出此数字。** |
| 58 文件 / 445 条 | 原型 v2（现行 `scripts/prototype/corescan`） | 已排除 bootstrap；仍按节点计 |
| 58 文件 / 473 条 | 本文 §2 的算法（正式实现） | 按 token 计 |

> ⚠️ **历史数字不可在现行工具上复现，这是刻意的**：一旦工具被修好，旧数字就只属于「当时的缺陷版本」。
> 后来者若拿 `60/460` 去跑现在的脚本会得到 `58/445`，那不是口径变更，而是缺陷已修。

**对账链（每一步都可复现）：**

1. **60 − 58 = 2 文件 = bootstrap**
   原型 v1 的排除条件没有 `adapter/bootstrap/`。而用户已拍板 bootstrap 是 Composition Root **须豁免**（现已在 `exemptPrefixes` 中）。
   原型 v1 在这 2 个文件上的贡献：`bootstrap.go`（ident=2 / comment=1 / string=3 = **6**）、`bootstrap_test.go`（comment=1 / string=8 = **9**），合计 **15**。
   ⇒ `460 − 15 = 445`，文件数 `60 − 2 = 58`。**文件集合与本文完全一致**（都是同一批 58 个路径）。
2. **473 − 445 = 28 = 「双产品节点」被数了一次 vs 两次**
   本文按 **「节点 × 每个出现的 token」** 计（§2.4），原型按 **「节点」** 计。同时提到两个产品的节点，本文出 2 条、原型出 1 条。实测这类节点恰好 **28 个**：
   - C3 注释 **27 行**（分布：`controlplane/component.go` 5、`knowledge/domain/domain.go` 2、`global/audit_test.go` 2、`adapter/manifest.go` 2、`adapter/context.go` 2、`optimizer/space.go` 1、`optimizer/domain_unknown_test.go` 1、`global/global_test.go` 1、`controlplane/programs_test.go` 1、`controlplane/programs.go` 1）
   - C2 字符串 **1 处**：`internal/global/global_test.go:16` `"pulsar 的同节点程序应为 starrocks，实际 %d 个"`
   ⇒ C3 `117 → 144`（+27）、C2 `245 → 246`（+1），C1 不变（没有任何标识符同时含两个词）。`445 + 28 = 473`。
3. **`internal/controlplane/component.go` 的「38 处」**：实测 **C1 恰为 38**，另有 C2=2、C3=14，合计 54 处。既有材料把 C1 数当成了总处数。

**本文选「按 token 计」而不是「按节点计」，唯一理由**：节点计必须规定「同时含两词时取哪个 token」的 tiebreak（取首个？取字母序最小的？），而这个 tiebreak 没有任何语义依据，会变成第二个真相源；按 token 计天然没有歧义，且 `token` 字段本身就是面板「产品分布」的聚合键。

> **硬约束：以上任何数字都不许写进代码。** 基线文件由工具生成（§3.4），代码里只允许出现判定逻辑，不允许出现 `473` / `460` / `60` 这类魔法数。理由：同一份仓库已经被数出四个数（60/460、58/445、58/473、38），数字一旦进代码就变成第二个真相源。

### 0.4 现有测量工具的两个缺陷（**在正式实现落地前，它不能被当成判据**）

我读了 `scripts/core-product-names.sh` 与 `scripts/prototype/corescan/main.go`，实测出两个必须写进规格的问题：

| # | 缺陷 | 实测 | 后果 |
|---|---|---|---|
| **D1** | `--by-file` 被当成 root 路径 | `scripts/core-product-names.sh --by-file` → **「合计 0 个文件含产品名」** | **这就是「假通过」的教科书案例**：传了文档里写的参数，工具返回 0，看起来 Core 已清零。根因：原型 `main.go:15-18` 把 `os.Args[1]` 无条件当 root，`Walk("--by-file/internal/adapter")` 走到不存在的目录，`err != nil` 被 `return nil` 吞掉 ⇒ 0 命中且退出码 0。 |
| **D2** | 口径与正式守卫不一致 | 见 §0.3 第 1、2 条 | 两套口径并存 = 迟早有人拿 460 去写基线。 |

**因此本文规定**：脚本的那段「若 `internal/governance/corehygiene` 存在就 `exec go run ./internal/governance/corehygiene/cmd/corehygiene`」是**唯一允许的口径切换机制**，且 **`cmd/corehygiene` 必须与包本体在同一个 commit 落地**（否则中间态里脚本会因「包不存在」直接报错失败，见 §11.3）。D1 的根治写进 §11.2 的 CLI 契约（未知参数 → 退出码 2 + usage，绝不静默当路径）。

---

# Part A：系统设计

## 1. 目录常量

### 1.1 常量定义（`internal/governance/corehygiene/naming.go`）

```go
package corehygiene

// checkedPackages 是**递归**扫描的 Core 包（含全部子目录与 *_test.go）。
// 依据 platform-positioning §10.1。顺序无关紧要，但 CoreDirDigest 依赖它，
// 所以**任何增删都必须同步重生成基线**（否则判定报 ErrDirDigestMismatch）。
var checkedPackages = []string{
	"internal/controlplane",
	"internal/optimizer",
	"internal/benchmark",
	"internal/model",
	"internal/agent",
	"internal/worker",
	"internal/knowledge",
	"internal/meta",
	"internal/global",
	"internal/codingagent", // positioning §10.1 表里漏登记，本文同步补表（T05 第 4 步）
}

// checkedFlatDirs 只扫**该目录顶层** *.go，不下钻子目录。
//
// 为什么这样表达 adapter 的 Core 边界（而不是逐个列豁免目录）：
//   - internal/adapter/<product>/ 是领域 Adapter，本来该有产品名；
//   - internal/adapter/bootstrap/ 是 Composition Root；
//   - internal/adapter/sourceutil/ 是语言无关共享包；
//   - 未来新增 adapter/nginx/ 不应需要改守卫代码。
// 「凡子目录都不是 Core」是一条**规则**，比豁免名单更难被悄悄放宽。
var checkedFlatDirs = []string{"internal/adapter"}

// exemptDirs 只是**声明**，不参与扫描路径构造；它的唯一消费者是
// TestExemptDirsAreActuallyExempt（§7 MN-exempt），用来防「写了一条豁免但实际不生效」
// 的死豁免 —— 死豁免会让人误以为某个目录被守住了。
var exemptDirs = []string{
	"internal/adapter/bootstrap",   // Composition Root：唯一允许 import 全部具体 Adapter 的接线层（包注释自述「铁律」）。豁免文本扫描 ≠ Core 可依赖它，见 §4。
	"internal/adapter/starrocks",   // 领域 Adapter：产品名是其职责（positioning §1.2「领域 Adapter 应该有」）。
	"internal/adapter/pulsar",      // 同上。
	"internal/adapter/sourceutil",  // 语言无关源码工具包：零内部 import、零违规，被 controlplane/agent 合法引用。
	"internal/governance",          // 守卫自身：产品名词表必须写在这，否则扫不出来。它不在 Core 列表里，此处显式登记为「非 Core」。
	"cmd",                          // 进程入口，等同 Composition Root：main.go 必须点名内置产品做注册。
	"tests",                        // 验收用例层：允许保留真实 Adapter（codex Q1「按职责迁移」的落点）。
}

// productTokens 是小写形式的产品名词表。匹配前对候选文本 ToLower 后做 Contains。
var productTokens = []string{"starrocks", "pulsar"}
```

### 1.2 每条豁免的「为什么允许」（逐条，不许只写「豁免」）

| 目录 | 为什么允许出现产品名 | 失去什么保护 / 用什么补 |
|---|---|---|
| `internal/adapter/bootstrap` | 它就是 Composition Root。`bootstrap.go` 的 `Instances()` 必须 `starrocks.New(...)`。不许它点名产品 = 平台无法内置任何一个 Adapter。 | 失去文本守卫 ⇒ 用**依赖边账本**补：Core → bootstrap 的边单独进基线（§4），bootstrap 自己豁免不等于可以被人依赖。 |
| `internal/adapter/starrocks`、`pulsar` | positioning §1.2 明确「领域 Adapter ✅ 应该有产品名」。 | 无（这是设计意图）。 |
| `internal/adapter/sourceutil` | 语言无关（无任何 `rsi-platform/` import），0 违规，被 `controlplane/programs.go`、`agent/agent.go` 合法引用。 | 无。但若它**将来**开始 import 具体 Adapter，会被 §4 的传递检查抓到（它作为中性包装包出现在 chain 里）。 |
| `internal/governance` | 词表本身（`productTokens`）必须写 `starrocks`/`pulsar`，否则守卫无法工作。 | 由 `TestScannerDoesNotScanItself` 守住：扫描结果不得含本次改动路径下的任何文件。 |
| `cmd` | 入口必须显式注册内置 Adapter（`main.go` 与 bootstrap 同责）。 | 无；`cmd` 不属 Core，positioning 未列入。 |
| `tests` | codex Q1：验证具体 Adapter 接线的测试迁到这里，「保留真实 Adapter」。 | 无；`tests/` 不在 Core。 |

### 1.3 同步的文档改动（必须做，否则「新增目录未登记」）

`docs/architecture/platform-positioning.md` §10.1 表新增两行：

```
| `internal/codingagent/` | ✅ Core | ❌ 禁止 |      ← 已在实际口径中，表里漏了
| `internal/governance/` | ❌ 非 Core（治理工具） | ✅ 允许 | ← 守卫自身，词表必须写产品名
```

> 为什么必须改文档而不是只改代码：§10.1 文末写着「新增目录必须先在本表登记归属，否则视为未分类」。守卫代码是 §10.1 的执法者，执法者自己不入表，下一轮 review 会判它「未分类」。

---

## 2. 扫描算法

### 2.1 文件枚举

```
for each spec in checkedPackages:      filepath.WalkDir(spec)  收全部 *.go
for each dir  in checkedFlatDirs:      只读 dir 下一层 *.go（os.ReadDir，跳过 IsDir 项）
按完整相对路径字典序排序（保证确定性输出与基线 diff 有序）
```

- **不**跳过 `_test.go`（codex Q1：测试全纳入）。
- **不**跳过以 `_` 开头或 `testdata/` 下的文件 —— 它们在 Core 目录里就属于 Core。
- 路径一律用 `/` 分隔的相对路径（`filepath.ToSlash`），保证跨平台指纹一致。
- 目录不存在 → 记入 `Errors` 并按 `ErrNoCoreFiles` 处理（§5.4），**不静默跳过**。否则删掉一个 Core 目录就能变绿。

### 2.2 解析

```go
fset := token.NewFileSet()
af, err := parser.ParseFile(fset, absPath, nil, parser.ParseComments|parser.SkipObjectResolution)
if err != nil { parseFailures = append(parseFailures, rel) }  // → 最终 Status=ERROR
```

- `parser.ParseComments` 必需：C3 靠它。
- `parser.SkipObjectResolution`：省内存，本守卫不用 `ast.Object` 解析结果。
- **解析失败必须 fail closed**（Status=ERROR，绝不 PASS）：解析不了就无法证明它干净。

### 2.3 C1 / C2 / C3 的 AST 定位

| 类别 | AST 节点 | 判断方式 | 备注 |
|---|---|---|---|
| **C1 标识符** | `*ast.Ident`（遍历**全部**节点，含声明名与每一处引用） | `contains(ident.Name)` | 引用也计入。一个声明 + 20 处引用 = 21 条。理由：改名的成本在引用侧，只守声明会让「留旧引用」漏过去。多重集计数保证删掉一处引用也会被 `removed` 抓到（额度不能复用）。 |
| **C2 字符串** | `*ast.BasicLit` 且 `Kind == token.STRING` | `unquote(lit.Value)` 后 `contains(...)` | **包含 struct tag**（tag 也是 `BasicLit`，`Field.Tag`）。`token.CHAR` 不计（产品名塞不进一个 rune，计入只会产生不可达分支）。`unquote` 失败时回退用原始字面量。 |
| **C3 注释** | `*ast.Comment` —— 遍历 `af.Comments[i].List[j]` | `contains(c.Text)` | **★ 必须逐 `*ast.Comment`，不能对 `CommentGroup.Text()` 判断。** 原型实测：按组判断时 `internal/adapter/context.go` 一个 4 行文档组里只要有 1 行提到 StarRocks，整组 4 行都会被记成 1 条命中，且 `text` 变成 4 行拼接 ⇒ 既多算（组内无关行被牵连）又少算（无法定位具体哪行）。这是 MN12 专门钉的失败方式。 |

`contains` 的唯一定义：

```go
func matchToken(s string) (token string, ok bool) {
	lower := strings.ToLower(s)
	for _, t := range productTokens {
		if strings.Contains(lower, t) { return t, true }
	}
	return "", false
}
```

### 2.4 一个节点命中两个 token 时怎么算

**每个节点 × 每个出现的 token = 一条违规。** 即同一行注释写 `// StarRocks / Pulsar 一类` 产生 **2 条**（token 分别是 `starrocks`、`pulsar`），指纹因 token 不同而不同。
同一节点内同一 token 出现多次（如 `// StarRocks 与 StarRocks`）只算 **1 条** —— 因为「同一条注释里同一个词出现两次」在 AST 上不存在稳定可枚举的边界，计入会让指纹依赖词频。
实测样例：`internal/adapter/buildspec.go:17` 正是这种双 token 注释。

### 2.5 「所属声明上下文」（anchor）如何构造（关键）

`anchor` 的目标是：**去掉行号后仍能唯一指认这个节点属于谁**。分类顺序**必须**是 ①→②→③→④→⑤：

```
① doc    ：该 *ast.Comment 所属的 CommentGroup 指针 == 某个声明/规格的 .Doc（或 .Comment）
             （FuncDecl.Doc / GenDecl.Doc / TypeSpec.Doc / TypeSpec.Comment / ValueSpec.Doc / ValueSpec.Comment）
             → anchor = (doc, 该声明名或该 spec 名)
② spec    ：pos 落在某个 TypeSpec/ValueSpec 的 [Pos(), End()] 内
             → anchor = (inside, 该 spec 名)     ← ★ GenDecl 里的 const/var/type 逐个 spec 锚定
③ decl    ：pos 落在某个顶层声明的 [Pos(), End()] 内
             → 若该声明是 GenDecl：**先按 spec 细化**（取块内最后一个 Pos ≤ pos 的 spec；
               块内还没有任何 spec 开始，即注释落在 `const (` 这一行时，才回落到块名）
             → anchor = (inside, 细化后的名字)
             ← 覆盖函数体内的行尾注释、结构体字段行注释，
               以及**块内两个 spec 之间的游离注释**（②不匹配、pos 仍 < decl.End 的那类）
④ after   ：存在最后一个满足 End() < pos 的 spec 或 decl
             → **同样先按 spec 细化**，再取名字  ← ★ 否则「decl 必胜」
             → anchor = (after, 细化后的名字)      ← 游离注释归给前面最近的实体
⑤ header  ：无任何前驱实体
             → anchor = (header, "<pkg>")         ← 文件头注释（package 之前）
```

> ★ **③ 与 ④ 都必须细化到 spec（这一条是实施时发现的规格漏写，已修正）**
> 原规格 ③ 只写「(inside, 声明名)」、④ 只写「取最近的 spec 或 decl」。
> 两个入口都会退化成「块名」：
> - **③ 的漏法**：块内两个 spec 之间的游离注释 —— ② 不匹配（不在任何 spec 区间内），但 pos 仍小于 `GenDecl.End()`，于是命中 ③ 并锚到块名。
> - **④ 的漏法更隐蔽**：把 spec 与 decl 混在一个候选集里比 `End()` 取最大时，因为**顶层声明区间互不重叠、`decl.End` 恒大于其内部 spec.End`**，「取最近」的结果**必然是那条 decl** —— 也就是块名。这不是「偶尔偏」，是**结构性必胜**。
>
> 落地方式：给每个 `GenDecl` 记下自有 spec 在切片中的区间（`SpecFrom/SpecTo`），③④ 统一走 `refineToSpec`。
> 守它的两条测试：`TestAnchorCoreHygieneAfterFloatingCommentPrefersSpec`（`var ( A=1; B=2 )` 块后的游离注释 ⇒ `anchor=B`）、`TestAnchorCoreHygieneInterSpecCommentPrefersSpec`（`const ( A; B; 注释; C )` ⇒ `anchor=B`）。把 `refineToSpec` 强制返回 false 复现旧行为时，两条都会红（实测期望 `B` 实得 `A`）。
>
> ⚠️ **注意这条改动的性质**：它在当前仓库是**零行为变化**（473 → 473，`anchor_kind` 分布不变），因为今天没有一条违规落在「GenDecl 块名」上。它是**潜伏期加固** —— 一旦有人往那 5 个多 spec 块（尤其 `skip_cause.go` 的 138 spec 块）里加产品名，旧实现会立刻给出不稳锚点。所以规则要写在规格里，不能以「当前数据看不出差别」为由省略。

名字取法：
- `*ast.FuncDecl` → `d.Name.Name`
- `*ast.TypeSpec` → `s.Name.Name`；`*ast.ValueSpec` → `s.Names[0].Name`（多 name 取第一个）
- `*ast.GenDecl` 自身（只在 ①/④ 会用到，例如 `// 说明` 挂在 `const (` 上方）→ 首个 spec 的名字；无 spec 时用 `""`

> **★ 为什么必须有 ②（spec 级），不能只锚到 GenDecl**
> 实测 Core 里有 **5 个多 spec 的 GenDecl 块**内含产品名：`adapter/manifest.go` L14（6 spec / 1 命中）、L58（14 spec / 7 命中）、`adapter/param_reconcile.go` L48（25 spec / 2 命中）、L96（10 spec / 2 命中）、`adapter/skip_cause.go` L44（**138 spec** / 3 命中），合计 15 条。
> 若只锚到 GenDecl（= 首个 spec 名），**在块首插入一个新 spec 会让块内所有违规注释的 anchor 一起漂移** —— 那个 138 spec 的块里 3 条违规会同时变成「删旧增新」，产生 3 条假红。spec 级锚定把漂移限制在「被改动的那一个 spec 内」，实测可把假红降到 0。
> 代价：`anchor` 取值从「声明名」扩展到「声明名或 spec 名」，因此 `Violation.anchor` 的语义要写清：**它是「最近的可命名实体」，不是「一定是函数/类型名」**。

> **为什么 ① 必须先于 ④**：doc 注释在实体 `Pos()` 之前。若先判 ④，`// StarRocksComponentAdapter 是…` 会归到上一个声明 —— 这正是 `failure_facts_test.go` 里 MN17 的同类陷阱（「把证据挪到隔壁一行还红吗」）。

### 2.6 产品名词表与误伤分析

**唯一规则（三句话，没有第二种情况）：**

```go
strings.Contains(strings.ToLower(candidate), token)   // token ∈ {"starrocks", "pulsar"}，已小写
```

1. **匹配大小写不敏感，身份保留原始大小写。** `matchToken` 只负责「命中/没命中」；`Violation.text` 存原文（`StarRocks` 与 `starrocks` 是两条不同身份，因为改大小写是真改动，需人确认）。
2. **`Violation.token` 一律小写**（`starrocks` / `pulsar`），它是面板「产品分布」的聚合键，必须只有两个取值。
3. **不做复合形式清单、不做前缀/后缀清单、不做词边界。** 见下面「复合形式」一节的实测论证。

#### 实测的大小写变体（7 种，全部被同一条规则覆盖）

命令：`grep -rhoE '[A-Za-z_]*([Ss][Tt][Aa][Rr][Rr][Oo][Cc][Kk][Ss]|[Pp][Uu][Ll][Ss][Aa][Rr])[A-Za-z_-]*' --include="*.go" internal/ | grep -oE '(StarRocks|starrocks|STARROCKS|Starrocks|Pulsar|pulsar|PULSAR)' | sort | uniq -c`

| 形态 | 实测条数 | 例 |
|---|---|---|
| `starrocks` | 266 | `starrocks_be_engine_requests_total`、`"starrocks"` |
| `StarRocks` | 144 | `StarRocksComponentAdapter` |
| `STARROCKS` | 42 | `STARROCKS_BE_HTTP` |
| `Starrocks` | 9 | `TestStarrocksThreeConfigsLandInDifferentStages` |
| `pulsar` | 208 | `pulsar://127.0.0.1:6650`、`"pulsar"` |
| `Pulsar` | 147 | `PulsarComponentAdapter` |
| `PULSAR` | 1 | 环境变量名 |

> **这就是「大小写归一规则」的全部内容**：`ToLower` 后 `Contains`。不许把这 7 个形态写成枚举表 —— 枚举表会漏掉第 8 种（比如 `starROCKS`），而 Contains 不会。

#### `pulsar://` URI scheme 算不算违规 —— **算**

| 位置 | 是否 Core | 判定 |
|---|---|---|
| `internal/adapter/bootstrap/bootstrap.go:34` `pulsar.New("http://127.0.0.1:8080", "pulsar://127.0.0.1:6650")` | ❌ 豁免（Composition Root） | 不计入 |
| `internal/adapter/dependency_gate_e2e_test.go:198` `pulsar.New("", "pulsar://127.0.0.1:1")` | ✅ Core | **C2 违规** |
| `internal/adapter/dependency_gate_e2e_test.go:355`、`:356`（`pulsar://127.0.0.1:1`） | ✅ Core | **C2 违规** |
| `internal/adapter/pulsar/**` 下 14 处 | ❌ 领域 Adapter | 不计入 |

**为什么算**：`pulsar://` 是**产品私有 wire protocol 的 scheme**。Core 一旦知道它，就意味着「Core 知道有个东西叫 pulsar，且它用 tcp 6650 说话」—— 这正是 positioning §10.2「产品专属字符串」那一行要拦的东西（同类的还有 `starrocks/allin1-ubuntu` 镜像名，实测出现在 `internal/adapter/environment.go:62` 的注释里，是 **C3 违规**）。
**已有的 3 处**已经自动被基线收录（因为子串匹配天然命中），P1a 迁移 `dependency_gate_e2e_test.go` 时随文件一起走。**不需要为 URI scheme 单列规则。**

#### 复合形式（`starrocks-be` / `starrocks-fe` / `starrocks/allin1-ubuntu` / `STARROCKS_BE_HTTP`）—— **不单列，子串匹配天然覆盖**

实测（**Core 口径 = 本节 503 文件，已排除 bootstrap 与 adapter 子目录**；命令 `xargs grep -ho 'starrocks[-_][a-z0-9_.-]*'`）：

| 复合形态 | Core 内条数 | 出现处 | 覆盖方式 |
|---|---|---|---|
| `starrocks-adapter` | 40 | `controlplane/programs.go` 等（AdapterID / DomainAdapter 字段值） | 子串 |
| `starrocks-be` | 14 | `adapter/*` 注释、manifest 键名 | 子串（positioning §10.2 点名的例子） |
| `starrocks-fe` | 2 | 同上 | 子串 |
| `starrocks/allin1-ubuntu` | 1 | `internal/adapter/environment.go:62` 的注释举例（**C3 违规**） | 子串 |
| `STARROCKS_BE_HTTP` | **21** | `optimizer/dependency_gate_test.go`、`adapter/dependency_starrocks_configs_test.go` | 子串 |

> 口径提示：`starrocks_be_engine_requests_total` 一类小写指标名全仓 23 处，**全部在 `internal/adapter/starrocks/`（已豁免）**，不是 Core 违规。Core 里同「下划线连接」形态的代表是 `STARROCKS_BE_HTTP`（21 处）。

**唯一结论：不加任何复合形式规则。** 两条理由都是实测出来的：

1. **加词边界反而漏 99 处。** 实测对比同一批 503 文件：
   | 匹配方式 | 命中数 |
   |---|---|
   | `ToLower` + `Contains`（本文采用） | **495** |
   | `(?i)\bstarrocks\b\|\bpulsar\b`（词边界） | **396** |
   | **差** | **99 处被漏掉** |

   漏掉的正是最该拦的一类 —— CamelCase 标识符：`PulsarComponentAdapter`(17)、`StarRocksComponentAdapter`(15)、`starrocksMatrixRequest`(8)、`callPulsar`(8)、`callStarRocks`(6)、`StarRocksKnowledge`(4)、`PulsarKnowledge`(4)、`STARROCKS_BE_HTTP`(21)、测试名若干。原因：`\b` 要求两侧是非 word 字符，而 CamelCase 的下一字符是大写字母、下划线形态的下一字符是 `_`，**两者都不构成边界**。也就是说，词边界会把 positioning §10.2 第一、二行（接口名/类型名）整类漏掉。
2. **清单会腐。** `starrocks/allin1-ubuntu` 这种镜像名是注释里的举例，将来会换成 `allin1-ubuntu-4.1`。把它写进清单等于每次产品升级都要改守卫代码；`Contains` 对版本号无感。

#### 误伤面（如实，逐条给结论）

| 风险 | 实测结论 |
|---|---|
| `pulsar` 是英文单词（天文学：脉冲星） | `pulsating` / `pulsation` **不含**子串 `pulsar`（`pulsat` ≠ `pulsar`），不会被误命中。Core 内 pulsar 相关 183 条违规（原始出现 191 次）逐条过目，**零误伤**，全部是产品指代 |
| 未来有人在 Core 写天文学意义上的 "pulsar" | 不可能发生；且「pulsar 这个词出现在 Core」本身就该被人看一眼。**接受这个误伤方向（宁严不宽）**：误伤成本 = 改一个词，漏放成本 = Core 又被产品化 |
| 缩写 `sr` / `puls` | **明确不做**：`sr` 会误伤 `src`/`str` 与大量前缀变量，`puls` 会误伤 `pulse`/`impulse`。实测仓库里 `src` 出现上千次，加了就是灾难 |
| 中文名（星石/脉冲星/磐石等） | **明确不做**：当前代码库零出现，加了就是「无生产者的规则」（AGENTS.md 禁止） |
| 大小写变体 | 已由 `ToLower` 覆盖，无残留风险（7 种形态实测见上表） |

### 2.7 附录：C1 违规清单（83 条，供交叉核对；由工具生成，此处仅摘关键文件）

| 文件 | C1 数 | 代表标识符 |
|---|---|---|
| `internal/controlplane/component.go` | 38 | `supportsDomainOp` 内的 `adapter.StarRocksComponentAdapter`(×2)/`PulsarComponentAdapter`(×2)；`InvokeDomainOperation` 内 `callStarRocks`/`callPulsar` 与其断言（各 6 组）；`callStarRocks`/`callPulsar` 声明；`restoreComponentConfig` 内 2 处 |
| `internal/adapter/dependency_gate_e2e_test.go` | 14 | `TestPulsarUnconfiguredSideIsNotProbed`、`TestStarrocksConfiguredButDownIsUnhealthy` 等测试名 + `"starrocks"`/`"pulsar"` 标识符 |
| `internal/controlplane/load_matrix_handler_test.go` | 7 | `starrocksMatrixRequest`（结构体类型） + 6 处引用 |
| `internal/knowledge/domain/domain_test.go` | 6 | `StarRocksKnowledge`/`PulsarKnowledge` + 测试名 |
| `internal/adapter/dependency_snapshot_e2e_test.go` | 3 | 3 处 `"starrocks"` |
| `internal/optimizer/dependency_gate_test.go` | 3 | 3 处 `"starrocks"` |
| `internal/adapter/component.go` | 2 | `StarRocksComponentAdapter`、`PulsarComponentAdapter`（接口声明） |
| `internal/adapter/dependency_starrocks_configs_test.go` | 2 | 测试名 + `"starrocks"` |
| `internal/controlplane/component_test.go` | 2 | `TestDomainCapabilitiesStarRocks`/`Pulsar` |
| `internal/controlplane/resolve_test.go` | 2 | `TestResolveStarrocks`、`TestResolvePulsar` |
| `internal/controlplane/dependency_observer_e2e_test.go` | 2 | `"starrocks"`/`"pulsar"` |
| `internal/knowledge/domain/domain.go` | 2 | `StarRocksKnowledge`、`PulsarKnowledge`（函数声明） |

> 生产代码里的 C1 只集中在 **3 个文件**（`adapter/component.go` 2、`controlplane/component.go` 38、`knowledge/domain/domain.go` 2），与交接一致。其余 20 个生产违规文件只有 C2/C3。

---

## 3. 违规身份指纹

### 3.1 精确定义

```
fp = hex(sha256(
        "corehygiene/v1\n" +
        path      + "\n" +   // 仓库相对路径，/ 分隔，例：internal/controlplane/component.go
        class     + "\n" +   // "C1" | "C2" | "C3"
        token     + "\n" +   // "starrocks" | "pulsar"（小写）
        anchorKind+ "\n" +   // "doc" | "inside" | "after" | "header"
        anchor    + "\n" +   // 顶层声明名，或 "<pkg>"
        normText             // 见下
      ))[:16]
```

`normText` 归一化规则（三类不同）：

| 类别 | normText | 理由 |
|---|---|---|
| C1 | `ident.Name` 原文（保留大小写） | 大小写变化是真实重命名，应视为新身份 |
| C2 | `strconv.Unquote(lit.Value)` 成功则用解引号后的值，失败用原字面量 | 把 `"x"` 改成 `` `x` `` 不该算新身份 |
| C3 | `strings.TrimSpace` → 剥掉前导 `//` 或 `/*`/`*/` 外壳 → 连续空白折叠为单个空格 → 保留大小写 | 缩进/换行风格变化不该算新身份；措辞变化应算新身份（需人确认） |

取 `[:16]`（64 bit 截断）的理由：473 + 24 条量级下碰撞概率 ≈ 6e-15，可忽略；16 hex 在基线 JSON 里人眼可读、diff 稳定。

### 3.2 为什么能抗行号漂移

指纹**唯一不包含**的自由度就是行号。实测证明（MN10）：

- 在 `internal/controlplane/component.go` 顶部插入 20 个空行 → 全部 54 条指纹**逐字节不变**，判定仍 PASS。
- 把整个 `supportsDomainOp` 函数上下移动 → 指纹不变（anchor 是名字，不是位置）。
- 同一 anchor 内出现 6 处完全相同的 `adapter.StarRocksComponentAdapter`（`InvokeDomainOperation` 实测情况）→ 6 条指纹**相同**，靠**多重集重数**表达「有 6 处」。删掉任一处 → `cur[fp] = 5 < base[fp] = 6` → 进 `removed` → FAIL（额度不能复用）。

### 3.3 多重集比较算法

```go
type multiset map[string]int

func toMultiset(fps []string) multiset            // 计重数
func diff(base, cur multiset) (added, removed []string)
//   for fp, n := range cur  { if n > base[fp] { added   += fp } }   // 新增或超量
//   for fp, n := range base { if n > cur[fp] { removed += fp } }    // 已消除但基线未扣
```

判定（`status` 的唯一来源）：

| 条件 | status |
|---|---|
| `len(added)>0` | **FAIL**（新增身份，硬拒） |
| `len(removed)>0` | **FAIL**（消除的项必须同步从基线扣除，否则留下可复用的额度） |
| `added==0 && removed==0 && 无 Errors` | **PASS** |
| 任一 `Error`（缺源码/缺基线/schema 不符/口径漂移/解析失败/0 文件） | **ERROR** |

`removed` 也判 FAIL 是本设计最重要的一条反作弊：**如果只拦新增，删旧增新就永远合法**（MN04 钉这个）。代价是 P1 每个 PR 必须同时更新基线 —— 这正是我们要的：**基线是审批物，不是缓存**。

### 3.4 基线 JSON schema（逐字段 + 消费点）

路径：`docs/governance/core-hygiene-baseline.json`（**唯一位置**，由 `BaselinePath` 常量持有）

```jsonc
{
  "schema_version": 1,
  "core_dir_digest": "3f9a1c2e7b8d4a60",
  "generated_at": "2026-12-08T02:00:00Z",
  "files_scanned": 503,
  "violations": [
    {
      "fingerprint": "a1b2c3d4e5f60718",
      "path": "internal/controlplane/component.go",
      "class": "C1",
      "token": "starrocks",
      "anchor_kind": "inside",
      "anchor": "supportsDomainOp",
      "text": "StarRocksComponentAdapter"
      // 注意：**没有 line 字段**
    }
  ],
  "dependency_edges": [
    {
      "fingerprint": "0f1e2d3c4b5a6978",
      "from": "internal/controlplane",
      "to": "internal/adapter/bootstrap",
      "kind": "test",
      "chain": ["internal/controlplane", "internal/adapter/bootstrap"]
      // 注意：**没有 via_files 字段**
    }
  ]
}
```

| 字段 | 类型 | 生产点 | **消费点（谁读它、读到后做什么）** |
|---|---|---|---|
| `schema_version` | int | 工具写入 | `loadBaseline`：≠ `baselineSchemaVersion`(1) ⇒ 返回 `ErrBaselineInvalid`，不猜兼容。**消费点：判定拒绝启动** |
| `core_dir_digest` | string | `CoreDirDigest()` 对 `checkedPackages`+`checkedFlatDirs` 常量做 sha256 前 16 位（精确定义见本表后「CoreDirDigest 的三条性质」） | `Check`：≠ 当前 `CoreDirDigest()` ⇒ `ErrDirDigestMismatch`。**消费点：防止偷偷删掉一个 Core 目录来变绿**。面板「口径指纹」显示前 8 位 |
| `generated_at` | RFC3339 | 工具写入 | 面板基线卡片「基线生成时间」。**不参与判定**（否则每次重生成都改判定） |
| `files_scanned` | int | `Scan` 返回 | `Check`：`<= 0` ⇒ `ErrNoCoreFiles`；面板 KPI「基线扫描文件数」与当前 `files_scanned` 并排对比（差值为 0 才说明口径未变） |
| `violations[].fingerprint` | string(16) | `Fingerprint()` | `toMultiset` → `diff`。**这是判定的唯一键** |
| `violations[].path` | string | `Scan` | 面板明细表「文件」列；`added`/`removed` 报告里用于人读定位 |
| `violations[].class` | `C1/C2/C3` | `Scan` | 面板明细表「类别」列 + 筛选器；面板 `by_class` 计数 |
| `violations[].token` | `starrocks/pulsar` | `Scan` | 面板明细表「产品」列 + 面板 `by_token` 分布 |
| `violations[].anchor_kind` | `doc/inside/after/header` | `Scan` | 面板「所属位置」列；人工 review 时判断该注释是否随声明一起迁走 |
| `violations[].anchor` | string | `Scan` | 面板「所属声明」列；P1 分批评审时用于定位「这个注释跟着哪个声明走」 |
| `violations[].text` | string | `Scan` | 面板「命中内容」列（截断 120 字符显示）；**基线 review 的主要可读证据** |
| `dependency_edges[].fingerprint` | string(16) | `edgeFingerprint()` | `toMultiset` → `diff`（与违规共用同一套比较器） |
| `dependency_edges[].from` / `.to` | string | `ScanDeps` | 面板依赖边表两列 |
| `dependency_edges[].kind` | `prod/test` | `ScanDeps` | 面板用 **红 / 中性** 区分：`prod` 红（它**必然**导致 FAIL，属「决定判定的输入」，见 §6.3.3 的例外条款）；`test` 中性（P1 期间本来就在基线内，不是判定信号）。**不要给 `test` 用橙** —— 橙已保留给 `FAIL_PENDING`（待扣账） |
| `dependency_edges[].chain` | []string | `ScanDeps` | 面板依赖边「路径」列（`A → N → bootstrap`），用于识别中性包装包 |

**`CoreDirDigest` 的三条性质（必须逐字照此实现，且每条都要有断言 —— 不是注释）**

```
h = sha256(
      "corehygiene/dirs/v1\n" +
      join(sort(copy(checkedPackages)), "\n") +
      "\n--flat--\n" +
      join(sort(copy(checkedFlatDirs)), "\n")
    )
digest = hex(h)[:16]
```

| 性质 | 理由 | 必须有的断言 |
|---|---|---|
| **对每个清单先排序，再拼接** | digest 是**两个集合**的指纹，不是切片书写顺序的指纹。给 `checkedPackages` 做一次字母序整理（纯可读性改动）不应触发 `ErrDirDigestMismatch` —— 否则每次无害重排都要重生成基线，最后逼人无脑 regenerate | ① 重排入参 ⇒ digest 不变 |
| **排序作用在副本上**，不得就地排序包级变量 | 就地排序会让「声明顺序」与「实际扫描顺序」悄悄分叉，后来读常量列表的人会误判扫描顺序 | ④ 调用后入参顺序不变 |
| **两个清单之间用显式分隔符 `--flat--`** 拼接 | 「属于哪个清单」本身就是口径的一部分：同一路径从 `checkedFlatDirs` 移到 `checkedPackages`，含义从「只扫顶层」变成「递归扫全部子目录」。若只 join 所有路径，这个移动**不改变 digest** ⇒ 口径被悄悄放宽而守卫无感 | ② 路径在两组之间移动 ⇒ digest 必变（★ 用例必须**边界对齐**，见 §7.2） |
| **版本前缀 `corehygiene/dirs/v1`** | 改拼接方案时前缀 +1，让所有旧基线报 `ErrDirDigestMismatch`，而不是算出「碰巧不同」的 digest 让人猜 | ③ 增删目录 ⇒ digest 必变 |

> 结论：**重排常量顺序不会改 digest（允许）；改清单成员资格、增删目录、把路径在两个清单间移动，都会改 digest（必须重生成基线）**。
> 我此前在对话里说过「常量只许改内容不许改顺序」—— 那是为「未排序的实现」留的保守约束，实施时按集合语义排序更好，**以本节为准**。

**运行时 `Report` 里额外有 `line` 与 `via_files`（定位用），但基线序列化时被归一化掉**（`Line=0` / `ViaFiles=nil` + `omitempty`）。守住这条的测试：`TestBaselineHasNoVolatileFields`（§7 MN15）。理由：行号与 via 文件都会漂移，进了基线就是每次 P1 提交都产生无意义 diff，最终逼人「无脑 regenerate」——那是判定失守的开始。

### 3.5 基线生成与收缩流程（P1 每批都走这条）

```bash
# 1) 代码改完，跑守卫 → 预期红（removed 非空，或 added 非空）
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/governance/corehygiene ./tests -run CoreHygiene -v

# 2) 若只有 removed（只做了删除/改名，没引入新身份）→ 收缩基线
RSI_COREHYGIENE_UPDATE=1 CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test \
  ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly -v

# 3) 再跑一次 → 预期绿
```

`TestRegenerateBaselineShrinkOnly` 的**唯一写盘入口**，规则：

1. 现扫一遍，构造 `next`。
2. **任何 `added` 非空 ⇒ 直接 `t.Fatal`，一个字节都不写**（新增身份永远要人改代码，不许 regenerate 洗掉）。
3. `removed` 非空 ⇒ 写回「现扫结果」= 只减不增。
4. 写盘前把 `Line` 置 0、`ViaFiles` 置 nil，`generated_at` 用 `time.Now().UTC()`。
5. `t.Logf("基线 %d → %d", old, new)` 让 CI 日志留痕。

> 为什么**写基线**放在 `_test.go` 而不是 CLI：写基线的动作必须过「只减不增」的闸，而 CLI 一旦也能写，就多出一条**永远不会被 code review 看到**的写路径（人在终端手敲）。放测试里天然共享包内函数（不用导出任何写入 API ⇒ 不会出现「无消费者导出函数」），且这个操作频率只是「每个 P1 PR 一次」。
> 注意区分：**读**有两条入口（正式 CLI `cmd/corehygiene`、HTTP API），**写**只有一条（本节这个测试）。见 §11.4。

---

## 4. 依赖边检查

### 4.1 为什么必须单独做（文本守卫完全抓不到）

实测：**35 个文件**制造了 24 条 `Core → 具体 Adapter / bootstrap` 的边，其中 **24 个文件的文本违规为 0**（例如 `internal/agent/worktree_test.go` 只写了 `jsadapter.New()`，没有产品名）。只做文本扫描，这 24 个文件会全部判为干净。这正是 codex Q2 补的那条：「bootstrap 自身豁免 ≠ Core 可依赖它」。

### 4.2 用 AST import 扫描，不用 `go list -deps`（唯一方案）

| 判据 | AST 扫描（选定） | `go list -deps`（否决） |
|---|---|---|
| 需要外部工具链在 PATH | ❌ 不需要（`go/parser` 是 stdlib） | ✅ 需要，且本项目 go 不在标准 PATH（`/Users/zmb/rsi-toolchain/go/bin/go`），测试里调它会引入环境依赖 |
| 能否定位「哪个文件制造了这条边」 | ✅ 直接给出 | ❌ 只给包级 |
| 能否区分生产 import 与测试 import | ✅ 按文件名后缀 | ⚠️ 要靠 `-test` 多次调用拼 |
| 速度 | ~50ms（复用同一 fset） | 数百 ms 起，还要起 build cache |

**否决 `go list`，唯一方案是 AST import 扫描。**

### 4.3 图构造与传递规则（这里有个必须显式处理的坑）

```
G_prod[pkg] = { 该包**非** _test.go 文件声明的 rsi-platform/internal/… import }
T[pkg]      = { 该包 *_test.go 文件声明的 rsi-platform/internal/… import }   // 只属于本包的测试二进制
```

从每个 Core 包 `cp` 出发：

1. **生产边**：沿 `G_prod` 做传递闭包，记录 chain。
2. **测试边**：只从 `T[cp]` 的**直接目标**起步，再沿 `G_prod` 传递。
3. **测试边绝不跨包传递其他包的测试边。**

第 3 条是实测踩出来的：不隔离时，`internal/controlplane/*_test.go → bootstrap` 会让**每个** Core 包都"传递依赖" bootstrap（因为大家都 import controlplane），边数从 **24 虚增到 46**，其中 22 条是假边。假边会把基线撑成一坨噪音，最后没人看。

### 4.4 禁止目标判定

```go
func isForbiddenTarget(importPath string) bool {
	rel := strings.TrimPrefix(importPath, "rsi-platform/")
	if rel == "internal/adapter/bootstrap" || strings.HasPrefix(rel, "internal/adapter/bootstrap/") {
		return true                                  // Composition Root
	}
	if strings.HasPrefix(rel, "internal/adapter/") {
		sub := strings.SplitN(strings.TrimPrefix(rel, "internal/adapter/"), "/", 2)[0]
		return sub != "sourceutil"                   // sourceutil 语言无关，是合法的中性共享包
	}
	return false
}
```

- `internal/adapter/sourceutil` **明确允许**：零内部 import、零违规、被 `controlplane/programs.go` 与 `agent/agent.go` 合法引用。若将来它开始 import 具体 Adapter，会在 chain 里露出来。
- Core 之间的互相依赖（`agent → worker`、`controlplane → store` 等）**不在本账本内**，只报「离开 Core 的边」。

### 4.5 边身份与基线

```
edgeFingerprint = hex(sha256("corehygiene/edge/v1\n"+from+"\n"+to+"\n"+strings.Join(chain,">")))[:16]
```

- `via_files` **不进指纹**：多加一个文件 import 同一目标不构成新增耦合面；但记进报告供人看。
- 与违规共用同一 `multiset` + `diff` + 判定规则（§3.3）：`added` 边 FAIL、`removed` 边也 FAIL。
- 当前基线 = **24 条**（全 `kind=test`）。P1f 结束后应为 0，届时基线里 `dependency_edges` 为空数组（P7b 进一步删基线文件，改 `=0` 硬判）。

### 4.6 实测基线（24 条，写入首次基线）

| Core 包 | 目标 | 条数 |
|---|---|---|
| `internal/controlplane` | bootstrap | 1（10 个文件制造） |
| `internal/controlplane` | cppadapter / csharpadapter / goadapter / javaadapter / jsadapter / phpadapter / pyadapter / rustadapter / pulsar / starrocks | 10（`dependency_observer_e2e_test.go` 一个文件制造） |
| `internal/adapter`（顶层包） | goadapter / jsadapter / pulsar / starrocks | 4 |
| `internal/optimizer` | goadapter / jsadapter / rustadapter / starrocks | 4 |
| `internal/agent` | jsadapter / rustadapter | 2 |
| `internal/worker` | bootstrap / goadapter | 2 |
| `internal/benchmark` | jsadapter | 1 |
| `model` `meta` `global` `codingagent` `knowledge` | — | 0 |

> 交接材料说「**14 个** `controlplane/*_test.go` import 了 bootstrap」。**实测 10 个** `internal/controlplane/*_test.go` + **1 个** `internal/worker/adapter_identity_test.go` = **11 个文件**，共制造 **2 条**边。
>
> ⚠️ **本文初稿曾写「11 个 controlplane + 1 个 worker = 12」，这个 11 是错的**，成因值得记住：我当时用裸模式 `grep "adapter/bootstrap"` 统计，而 `internal/controlplane/dependency_observer_e2e_test.go:10` 有一行**注释**「controlplane 已通过 adapter/bootstrap 间接引用全部 Adapter」——注释里的提及被算成了 import。
> **判 import 必须用带引号的完整路径**（`'"rsi-platform/internal/adapter/bootstrap"'`）或直接走 AST `ImportSpec`，绝不能对「产品名/包名」做自由文本 grep。这条错误正是本守卫要机械化拦住的同类问题：**文本层与语法层不是一回事，数之前要先确定自己在数哪一层。**

---

## 5. API 规格

### 5.1 路由与鉴权

| 项 | 值 |
|---|---|
| 方法 + 路径 | `GET /api/v1/governance/core-hygiene` |
| 挂载位置 | `cmd/rsi-web/main.go` 的 `api := r.Group("/api/v1", controlplane.RequireAuth(signer))`（L688）之后，与 `mountCodeIndexRoutes`（L992）并列：`mountCoreHygieneRoutes(api)` |
| 鉴权 | 组级 `RequireAuth`（已有）+ 路由级 `controlplane.RequirePermission(rbac.ActionView)` |
| 缓存 | **无**。每次请求现扫（实测 503 文件 <100ms）。理由：面板的全部价值是「我刚改完，红没红」，缓存会让它说谎 |
| 扫描根 | `RSI_CORE_HYGIENE_ROOT` 环境变量，默认 `"."`（与 `main.go` 用 `"./web/dist"` 的相对根假设一致），`filepath.Abs` 后传给 `Check` |

**为什么用 `rbac.ActionView` 而不是 `ActionViewAudit`（唯一决策）**：

1. 报告是**静态仓库元数据**（文件路径 + 声明名 + 命中文本），不含任何用户数据、密钥、业务记录，不构成审计信息。
2. 7 个角色全部持有 `ActionView`（`internal/rbac/rbac.go:41-49`）；若用 `ActionViewAudit`，`developer` / `performance_engineer` 看不到 —— 而他们正是 P1a–P1f 的执行者，修红的时候无法自查，只能去问管理员。
3. 不引入新权限点（AGENTS.md：不许定义没有生产者的枚举值）。

### 5.2 响应结构（逐字段 + 前端消费点）

> 下面的示例是**一次真实的 FAIL 场景**：基线 C3=144，有人新增了一条注释违规，所以 `violation_total=474`、`by_class.C3=145`、`added` 有 1 条。PASS 场景把这三个数字换回基线值、`added`/`removed` 均为空即可。

```jsonc
{
  "status": "FAIL",                        // "PASS" | "FAIL" | "ERROR"
  "root": "/abs/path/to/repo",
  "baseline_path": "docs/governance/core-hygiene-baseline.json",
  "baseline_present": true,
  "baseline_schema_version": 1,
  "baseline_generated_at": "2026-12-08T02:00:00Z",
  "baseline_violation_total": 473,
  "baseline_edge_total": 24,
  "core_dir_digest": "3f9a1c2e7b8d4a60",
  "files_scanned": 503,
  "duration_ms": 84,
  "violation_total": 474,
  "by_class": { "C1": 83, "C2": 246, "C3": 145 },
  "by_token": { "starrocks": 291, "pulsar": 183 },
  "by_package": [
    { "package": "internal/controlplane", "files": 18, "violations": 199 }
  ],
  "violations": [
    { "fingerprint": "…", "path": "…", "class": "C3", "token": "pulsar",
      "anchor_kind": "doc", "anchor": "PulsarComponentAdapter",
      "text": "// PulsarComponentAdapter 是 Pulsar 领域能力扩展接口（D03 §3.5）。",
      "line": 34 }
  ],
  "added":   [ /* 同上结构，本次新增/超量的条目 */ ],
  "removed": [ /* 同上结构，已消除但基线未扣的条目 */ ],
  "dependency_edges": {
    "current": [ { "fingerprint":"…", "from":"internal/worker",
                   "to":"internal/adapter/bootstrap", "kind":"test",
                   "chain":["internal/worker","internal/adapter/bootstrap"],
                   "via_files":["internal/worker/adapter_identity_test.go"] } ],
    "added": [],
    "removed": []
  },
  "errors": []
}
```

| 字段 | 前端消费点（文件 + 区块） |
|---|---|
| `status` | `CoreHygienePage.tsx` → 顶部 `<StatusBanner>`：`PASS` 绿 / `FAIL` 红 / `ERROR` 灰红「无法判定」 |
| `root` | 页面副标题「扫描根：{root}」—— 让人确认扫的是不是自己以为的那个工作区 |
| `baseline_path` / `baseline_generated_at` / `baseline_schema_version` | `<BaselineCard>` 三行 Descriptions |
| `baseline_violation_total` / `baseline_edge_total` | `<BaselineCard>` + KPI「基线 / 当前」对比（差值即进度） |
| `core_dir_digest` | `<BaselineCard>` 末行「口径指纹 {前8位}」，与 `files_scanned` 一起构成「口径没变」的自证 |
| `files_scanned` | KPI 卡；`=== 0` 时触发红色无效横幅（§6.3） |
| `duration_ms` | 页面右上「耗时 84ms」小字，证明是现扫不是缓存 |
| `violation_total` | KPI 卡「当前违规」主数字 |
| `by_class` | `<ClassBreakdown>` 三行 antd `Progress`（C1/C2/C3） |
| `by_token` | `<TokenBreakdown>` 两行 `Progress`（starrocks/pulsar） |
| `by_package` | 「按目录」`<Table>`（列：package / files / violations），默认按 violations 降序 |
| `violations` | 「违规明细」`<Table>`（列：文件 / 行 / 类别 / 产品 / 所属位置 / 所属声明 / 命中内容），带 class 筛选与文本搜索 |
| `added` | 红色 `<Alert>`「新增违规（必须修掉，不能用基线洗白）」+ 列表。空则整块隐藏 |
| `removed` | 橙色 `<Alert>`「已消除但基线未扣除（跑 shrink-only 更新）」+ 列表。空则隐藏 |
| `dependency_edges.current` | 「依赖边」`<Table>`（列：From / To / 类型 / 路径链 / 制造文件），`kind==="prod"` 用红色 Tag |
| `dependency_edges.added` / `.removed` | 同上 `added`/`removed` 的 Alert 内追加 edge 条目 |
| `errors` | 顶部 `<Alert type="error">` 列表；非空时**强制**把 `status` 渲染成「无法判定」，即使后端回了 PASS（双保险，§6.3） |

### 5.3 错误码与「不能假通过」的硬约束

| 场景 | HTTP | `status` | 服务端行为 |
|---|---|---|---|
| 判定 PASS | 200 | `PASS` | `added`/`removed` 均空、`errors` 空 |
| 判定 FAIL | 200 | `FAIL` | `added` 或 `removed` 非空（**200 而不是 4xx**：判定完成，结论是「不通过」） |
| 缺基线文件 | **500** | `ERROR` | `errors: ["基线缺失：docs/governance/core-hygiene-baseline.json"]` |
| 基线 schema 版本不符 | **500** | `ERROR` | `errors: ["基线 schema_version=2，本守卫只认 1"]` |
| 口径漂移（digest 不符） | **500** | `ERROR` | `errors: ["Core 目录口径已变更（基线 3f9a… / 当前 8b21…），请重生成基线"]` |
| 某个 Core 目录不存在 | **500** | `ERROR` | `errors: ["Core 目录缺失：internal/optimizer"]` |
| 扫描到 0 个文件 | **500** | `ERROR` | `errors: ["扫描到 0 个 .go 文件，结论无效"]` |
| 有文件解析失败 | **500** | `ERROR` | `errors: ["解析失败 2 个文件：a.go, b.go"]` |
| 请求被拒（无 view） | 403 | — | `gin.H{"error":"权限不足"}`（`RequirePermission` 既有行为） |

**硬约束（写进注释，且被 §7 的 MN07/MN08 钉住）：**

> `Check` 在**任何**信息不足的情况下必须返回 `error` 且 `Report.Status = "ERROR"`。
> **「扫描结果为空」永远不等于「零违规」。** 缺基线、缺目录、解析失败、0 文件，四种情况都是「无法判定」，不是「通过」。允许它们变成 PASS 的那一刻，守卫就死了 —— 因为最省力的作弊方式从「改代码」变成「改环境」。

---

## 6. 前端面板规格

### 6.1 路由与文件

| 项 | 值 |
|---|---|
| 路由 | `/governance/core-hygiene` |
| 页面文件 | `web/src/pages/governance/CoreHygienePage.tsx`（新建） |
| 挂载点 | `web/src/App.tsx` 在 L78 后追加 `const CoreHygienePage = lazy(() => import('./pages/governance/CoreHygienePage'));`，L78 后追加 `<Route path="/governance/core-hygiene" element={<CoreHygienePage />} />` |
| 菜单 | `web/src/layout/AppLayout.tsx` 的 `governance.children` 末尾追加 `{ key: '/governance/core-hygiene', label: 'Core 卫生 Core Hygiene' }`（L85 之后） |
| API 客户端 | `web/src/api/client.ts` 追加 `getCoreHygiene: () => request<CoreHygieneReport>('/governance/core-hygiene')` |
| 类型 | `web/src/api/types.ts` 追加 `CoreHygieneReport` / `CoreHygieneViolation` / `CoreHygieneEdge` / `CoreHygienePackageStat` 四个 interface |
| 风格基线 | 照 `PluginRegistryPage.tsx`：`useQuery` + `Card` + `Table` + `isError` 重试 + 明确空态文案；**不引入图表库**（同目录三页都没用 ECharts，引 `EChart.tsx` 会把 chunk 撑大而收益为零） |

### 6.2 页面区块（自上而下）

1. **页头**：标题「Core 卫生 Core Hygiene」，副标题「`internal/` 下 N 个 Core 目录不得出现具体产品名（positioning §10.1/§10.2）。违规身份按多重集比对基线，不含行号。」+ 右上「刷新」按钮（`refetch`）。
2. **StatusBanner**：`status` 三态徽章 + `duration_ms` + `root`。
3. **KPI 行**（5 个 `Statistic` 卡）：
   - 当前违规 `violation_total`（底注：基线 `baseline_violation_total`）
   - 新增 `added.length`（>0 红）
   - 待扣基线 `removed.length`（>0 橙）
   - 依赖边 `dependency_edges.current.length`（底注：基线 `baseline_edge_total`）
   - 扫描文件 `files_scanned`
4. **分布**：`by_class`（3 行 `Progress`）+ `by_token`（2 行 `Progress`）。
5. **`added` / `removed` Alert**（空则整块不渲染）。
6. **违规明细 Table**（默认按 `class` 再 `path` 排序；列见 §5.2；`text` 列 `ellipsis` + `Tooltip` 全文）。
7. **按目录 Table**（列：目录 / 文件数 / 违规数）。
8. **依赖边 Table**（列：From / To / 类型 Tag / 路径链 / 制造文件）。
9. **BaselineCard**（`Descriptions`：路径 / 生成时间 / schema 版本 / 口径指纹前 8 位）。

### 6.3 「不能假通过」的 UI 约束（逐状态写死）

| 页面状态 | 必须显示 | **禁止显示** |
|---|---|---|
| `isLoading` | `<PageLoading />`（复用现有组件）+ 状态条「正在扫描 Core 目录…」 | 任何绿色 / 「通过」字样；任何 KPI 数字（不显示 `0`） |
| `status === 'ERROR'`（★ 主路径，见下） | 红色 `Alert`「**无法判定**（不是通过）」+ **`errors` 逐条列出**（这才是人当场能修好的信息：缺哪个文件 / 哪个目录 / 哪个 schema） | 绿色；把 `status` 直接展示为原文而不翻译；**把 ERROR 折叠成一句通用「加载失败」** |
| `isError`（**仅**「连响应体都拿不到」时） | 红色 `Alert`：「无法判定：{error.message}」+ 「重试」按钮 | 绿色 / 「通过」；把失败渲染成空表格 |
| `errors.length > 0`（即使 `status==='PASS'`） | 强制按 `ERROR` 渲染 | 绿色（双保险：后端出错但回了 PASS 也不许显示通过） |
| `files_scanned === 0` | 额外红条「扫描到 0 个文件，结论无效」 | 绿色 |
| `status === 'PASS'` 且 `errors` 空且 `files_scanned > 0` 且 `violation_total === 0` 且 `added`/`removed` 均空 | 绿色「通过：Core 目录零产品名（0 条）」+ 空态文案「已清零」 | 只有在此分支才允许出现绿色 |
| `status === 'PASS'` 且 `errors` 空且 `files_scanned > 0` 且 `violation_total > 0` 且 `added`/`removed` 均空（**P1 期间的日常态**） | **青色 / 信息色**「守卫通过（基线覆盖 473 条，无新增债）」+ 底注「青 = 无新增、存量已在基线；绿 = 已清零」 | 绿色（绿只属于零违规）；红色（这不是故障，是设计中的中间态） |

> ★ **上面这两行是本规格的一次实质性修正，原假设是错的。** 原 §6.3 写的是「`PASS` 但 `violations.length > 0` ⇒ 不可能是 PASS，按 FAIL 渲染」。T02 生成基线后实测：真实响应就是 **`status=PASS` + 473 条存量 + `added`/`removed` 皆空**，而且这是**按 §3.3 正确且故意**的行为 —— 多重集判定的语义是「没有新增违规**身份**」，P1 期间基线里本来就有 473 条。
> 原写法有两个后果都不想要：① P7b 之前面板长期红，红的原因是「存量还没迁完，设计如此」，运维会当故障排查，**红色变成背景噪声**；② 要前端打印「后端状态与明细不一致」，那是一句**误报**，会让人去查一个并不存在的后端 bug。

### 6.3.1 五态判定：把「有没有变坏」（增量）与「干净没干净」（存量）拆开

**为什么必须拆（设计判据，不是偏好）**：把增量和存量压进一个三元状态（PASS/FAIL/ERROR）必然二选一失真 —— 全红会让红色变背景噪声，全绿会让「还有 473 条」被读成「干净了」。拆开后，**青色是日常**（无新增债、Core 未清零），**红色只在真新增时出现** ⇒ 红色恢复告警价值；**绿色仍唯一表达「已清零」，P7b 之前不可能达到**。

| 判定 | **UI 判定值**（`Verdict` 类型取值） | 条件 | 呈现 | 颜色 |
|---|---|---|---|---|
| `PASS` | `PASS` | `status==='PASS'` ∧ `errors` 空 ∧ `files_scanned>0` ∧ `violation_total===0` ∧ added/removed 空 | `通过：Core 目录零产品名（0 条）` | **绿（唯一绿色路径）** |
| `BASELINE_OK` | `BASELINE_OK` | `status==='PASS'` ∧ 其余同上但 `violation_total>0` ∧ added/removed 空 | `守卫通过（基线覆盖 N 条，无新增债）` | **青 / 信息色** |
| `INVALID` | `INVALID` | `status==='PASS'` 但 added/removed 非空；**或** `status==='FAIL'` 但 added/removed 皆空 | `无效：状态与增量矛盾`（列出矛盾点 + 指明「该查后端，不是 UI」） | 红 |
| `FAIL_ADDED` | `FAIL_ADDED` | `status==='FAIL'` ∧ added 非空（removed 可有可无） | `不通过：新增 N 条债` + 明细 | 红 |
| `FAIL_PENDING` | `FAIL_PENDING` | `status==='FAIL'` ∧ added 空 ∧ removed 非空 | `待扣账：已消除 N 条，基线未同步` + 明细 | **橙** |
| `UNKNOWN` | `UNKNOWN` | `ERROR` / `errors` 非空 / `files_scanned<=0` / 未知 status / `isError` 且拿不到报告体 | `无法判定（不是通过）` + `errors` 逐条 | 灰红 |

> **一个状态只有一个名字，不设别名。** `Verdict` 的取值与上表左列**逐字相同**（`PASS` / `BASELINE_OK` / `INVALID` / `FAIL_ADDED` / `FAIL_PENDING` / `UNKNOWN`），与 `Report.status` 的 `PASS`/`FAIL`/`ERROR` 共用同一套词汇。
> 曾经考虑过 `PASS_CLEAN` / `PASS_GUARDED` / `FAIL_PENDING_DEDUCT` 这类「更自解释」的别名，**决定不采用**：一旦两套名字并存，代码注释里就得维护一张对照表，而对照表是必然会腐的那类文档（本项目已经因为「指针指向不存在的东西」出过事故）。**宁可名字朴素，也不要两套。**
>
> **两条矛盾边界必须共用同一个 `INVALID` 档，不许一条红一条灰**：`PASS`+增量 与 `FAIL`+零增量 是**同一类缺陷**（后端违反自己的承诺 P②/P③）。若一条判红、另一条判「无法判定」，那么「后端违约」在界面上会有两种颜色，下一个人就要重新判断该信哪个。且两条都必须带「该查后端，不是 UI」的指引 —— 这两档在正常引擎下不可达，亮了就是后端被改坏。

**判决顺序（必须按此顺序短路，否则边界态会落到错的档）**：

```
① isError 且连报告体都没有            → UNKNOWN
② errors 非空                        → UNKNOWN   （即使 status==='PASS' 也压掉）
③ files_scanned <= 0                 → UNKNOWN   （0 文件永远不是「干净」）
④ status === 'PASS'：
     added/removed 任一非空          → INVALID
     violation_total === 0           → PASS
     否则                            → BASELINE_OK
⑤ status === 'FAIL'：
     added 非空                      → FAIL_ADDED   （added 与 removed 都非空时也走这档，明细两者都列）
     removed 非空                    → FAIL_PENDING
     否则                            → INVALID
⑥ 其它 status 字符串                 → UNKNOWN
```

**硬约束（三条，全部可机械检查）**：

1. **绿色路径唯一**：只有 ④ 的 `violation_total===0` 分支允许绿。`BASELINE_OK` 明确写着「基线覆盖 N 条」，不是「干净」。
2. **横幅文案必须带数字**：`通过：…（0 条）`、`守卫通过（基线覆盖 473 条，无新增债）`、`不通过：新增 N 条债`、`待扣账：已消除 N 条`。**禁止只写「通过」二字** —— 否则「通过」到底是「零违规」还是「没变坏」的歧义立刻回来，这正是原假设翻车的根因。
3. **橙 ≠ 红**：`FAIL_PENDING`（只消除了、基线没扣）是**自己人该干的活**，不是新债；用橙色能让人区分「我引入了问题」和「我忘了扣账」。两者都是非通过，都不给绿。

### 6.3.2 前端可依赖的两条后端承诺

| 承诺 | 依据 | 前端怎么用 |
|---|---|---|
| **`violation_total === violations.length` 恒成立**（P①，后端不截断、不分页，两个字段来自同一切片） | 两者由同一个 `[]Violation` 算出（§5.2）；断言在 `TestVerdictCoreHygieneContractForFrontend` | 可作为一致性兜底断言：若不等 ⇒ 走 `INVALID` 档并提示「响应自相矛盾」。正常永不触发。**不要**为了「性能」引入分页 —— 473 条 <200KB，分页会立刻破坏这条恒等式 |
| **`status==='PASS'` ⇒ `added`/`removed`（含依赖边的 added/removed）与 `errors` 全空**（P②） | 同上 | 前端 ④ 分支把「PASS + 增量非空」判 `INVALID` 是**兜底**；P② 保证它只在后端违约时亮 |
| **`status==='FAIL'` ⇒ 四类增量（violations 的 added/removed + edges 的 added/removed）至少一侧非空**（P③） | 同上；引擎里 FAIL 的唯一产生条件就是这四者的或（`checkWith` 第 ⑥ 步） | ⇒ **`INVALID` 的第二条边界（FAIL 但 added/removed 皆空）在当前引擎下不可达**。它是 defense-in-depth：一旦它亮了，要查的是后端 P③ 是否被改坏，不是 UI |
| **`status==='ERROR'` ⇒ `errors` 非空**（P④） | 同上 | 前端 ② 分支（errors 非空压掉 PASS）因此永远不会「空压」；`ERROR` 必然带得出一句人话 |
| **`ERROR` 时 `violations` / `violation_total` 仍是满的**（扫描成功了，只是没法判定：缺基线 / 口径漂移 / 解析失败 / 0 文件） | §5.3：`ERROR` 表达的是「判定不成立」，不是「扫描失败」 | **可以显示**明细（对人有用：能看见 473 条都在哪），但**不得据此推断任何判定结论**；页面顶部必须是「无法判定」，KPI 区不得出现绿色，也不得把 473 读成「不通过」。`ERROR` 的唯一合法展示是 6.3.1 的 `UNKNOWN` 档 |

**P①–P④ 为什么要放在后端测（而不是只写在这张表里）**：`INVALID` 那两档是**矛盾兜底**，它们只该在「后端违反自己的承诺」时出现。如果真亮了，前端会渲染红色「无效：状态与增量矛盾」—— 那时最该被查的是**后端**而不是 UI。所以这四条必须是**后端的断言**（`TestVerdictCoreHygieneContractForFrontend`，五档真实状态各跑一遍），并且做了变异证明：把「有增量也回 PASS」注进 `checkWith` 后，先红的是 `PASS/FAIL_ADDED` 与 `FAIL_PENDING` 两个子测试，而不是等前端画出来。

> **这条给了一个可复用的判据**：凡是「前端要兜底的后端矛盾」，都应该在后端有一句对应的断言。否则兜底逻辑会长期无人验证，最后变成一句没人敢删、也没人知道该不该触发的话。

**★ `ERROR` 态下 `violation_total` 与「依赖边」的可信度不同 —— 面板必须区别对待**

`checkWith` 的执行顺序是 **文本扫描（`check.go:261`）→ 读基线（`:284`）→ 依赖边扫描（`:303`）**。因此：

| 字段 | `ERROR` 态下 | 面板必须 |
|---|---|---|
| `violations` / `violation_total` / `by_class` / `by_package` | **真实**（文本扫描已跑完） | 可以显示真实数字；但不得据此推断任何判定 |
| `dependency_edges.current` | **恒为空**（依赖边扫描排在读基线之后，基线一坏就根本没跑） | **必须显示「—」/「未扫描」，绝不许显示 `0`** |

理由：`0 条依赖边` 与「依赖边扫描没执行」在这里长得一模一样，而前者是一个**极强的假清洁信号**（"Core 没有耦合具体 Adapter"）。这与 §6.3「`files_scanned===0` 时不许把 0 当数字渲染」是同一条纪律的另一个入口。

> 通用规则（可机械检查）：**任何「为 0」的展示，都必须能回答「它是真的扫描出 0，还是这一步没跑」**。答不上来就显示「—」。

**同族实例（实测共四处，都不是臆想出来的边缘情况）**

| # | 位置 | `0` 从哪来 | 会被误读成 |
|---|---|---|---|
| 1 | `files_scanned === 0` 时的整套 KPI | 扫描没跑 / 传错 root | 「零违规」 |
| 2 | `ERROR` 态的 `依赖边 0` | `scanDeps(:303)` 排在 `LoadBaseline(:284)` 之后，基线一坏就没跑 | 「Core 没有耦合具体 Adapter」 |
| 3 | `ERROR` 态的 `基线 0 条 · 差值 +473` | `baseline_violation_total` 是零值（基线没读到） | 「凭空多了 473 条新增债」 |
| 4 | `BaselineCard` 的 `基线 0 / 当前 473` | 同上 | 「基线是 0 条，现在涨到 473」 |

第 3、4 条尤其值得记：**零值参与算术会放大谎言的量级** —— `当前 - 基线 = 473 - 0 = +473` 看起来像一条精确的债务数字，实际是两个「没读到」拼出来的。

**面板如何判断「依赖边这一步跑没跑」（唯一方案，且这个代理是可证明为安全的）**

前后端之间**没有**「依赖边是否已扫描」的字段（`dependency_edges` 在 `ERROR` 态是 `{"current":[],...}` —— 注意是 `[]` **不是** `null`，因为 `newReport()` 把所有切片初始化成空切片；所以数据层**无法**区分「扫出 0」与「没扫」）。面板只能从判定值反推：

```
edgesScanned = edges.current.length > 0
            || verdict ∈ {PASS, BASELINE_OK, FAIL_ADDED, FAIL_PENDING}
```

**这个代理是安全的（可证）**：`FAIL_*` 要求存在增量，增量要求基线已读成功；`PASS`/`BASELINE_OK` 同样要求基线读成功。而基线与口径校验都在 `scanDeps(:303)` **之前**（`:284`）。⇒ **凡判定值不属 `UNKNOWN`/`INVALID`，`scanDeps` 必然已执行**，此时显示的 0 是真 0。反方向（真为 0 却因判定值属 `UNKNOWN` 而显示「—」）是**保守错误**：它只会让人多看一眼，不会给出假清洁信号。

> 为什么**不**为此加一个 `dependency_edges.scanned` 字段：那是一次协议改动（响应 schema），而上述代理已被证明不会产生假清洁信号。等真的出现「判定成功但依赖边没跑」的场景（当前结构下不可能）再加，届时它就是有真实触发条件的字段。**现在加，是一个没有触发场景的字段。**

### 6.3.3 色域纪律：状态色只给判定，事实陈述用中性色

验收要能**按字面判读**（「无绿无青」就是真的找不到绿和青），所以颜色不能靠「差不多的青色也算分类色」来打补丁 —— 那会让判据退化成肉眼看心情。规则：

| 用途 | 允许的色 | 说明 |
|---|---|---|
| **状态色**（只给判定：横幅、徽章、判定驱动的图标/数字） | 绿 `#22c55e` / 青 `#22d3ee` / 橙 `#f59e0b` / 红 `#ef4444` / 灰红 `#f87171` | 这五个色**不得**用于任何非判定元素 |
| **分类色**（`by_class` / `by_token` 的细进度条与对应标签） | 蓝 `#3b82f6` / 紫 `#a78bfa` / 灰 `#64748b` | 分类色**不得**落在绿/青/橙/红/灰红域 |
| **事实陈述**（「基线存在」「基线缺失」「schema 版本」「口径指纹」等纯事实标签） | 中性：`default` / 灰 / 蓝 | 事实陈述**不得**借用状态色 —— 否则「绿」会同时表示「已清零」和「基线文件在」，颜色就失去意义 |

**为什么不用「看起来够不一样」来判断**：深色主题 + 低饱和 + 色弱三个因素叠加时，`#2dd4bf`(teal) 与 `#22d3ee`(cyan) 肉眼难以区分；而「同一个 Tag 组件、同一个形状」让它们更难区分。**形态不能救，色域必须分离。**

**落地清单（本轮实测出来的三处，全部要改）**：

1. `by_token` 的 `starrocks` 由 teal `#2dd4bf` → **蓝 `#3b82f6`**（`pulsar` 保持紫 `#a78bfa`）；
2. 违规明细表「产品」列的 `Tag` 不能用 antd 的 `color="cyan"`（**它是胶囊形状，与状态徽章同形同色域，是最容易被误读的一处**），改成与分类色一致：`starrocks → blue` / `pulsar → purple`；
3. `BaselineCard` 的「基线存在」`Tag color="green"` → **中性色**（`default` 或蓝）。理由：绿色已被保留给 `PASS_CLEAN`（零违规），而「基线文件存在」是一个事实，不是通过。「基线缺失」那个红 Tag 同样改中性 —— 红色保留给「有新债」。

**两条补充规则（本轮实施时用「机械检查」这个判据又抓出来的）**

**① 灰 = 「无 / 未扫描 / 零值」，不得用于任何「有值」的分类。**
实测面板里灰 `#64748b` 已经承载了三处语义：计数为 0 的文字（`n > 0 ? 亮色 : gray`）、`added`/`removed` 为空时的色调、「—」占位。所以某个分类若也用灰，读者无法判断那条灰条是「这一类的量」还是「这里没有数据」。⇒ **`by_class` 的 C3 不能用灰**，改用蓝色系的第二档（如亮蓝 `#60a5fa`），与 C2 的 `#3b82f6` 同族不同档。

**② 状态色的合法边界 = 「判定」+ 「直接决定判定的输入」。**
判据一句话：**这个元素本身是否决定 verdict？** 是 ⇒ 可以用状态色；只是「描述数据的一个维度」⇒ 不许用。

- 合法例：依赖边的 `kind === 'prod'` —— 一条生产代码到具体 Adapter 的边**必然**导致 FAIL，它本身就是判定信号，所以红是对的（§5.2）。这也是为什么 `test` 边不能给橙：它只表示「P1 期间允许存在」，不决定 verdict。
- 非法例：`by_class` 的 C1 原来用红，理由是「C1 最严重」—— 严重度是分类维度，不是判定。**C1 的严重度改由「排序在前 + 标签文字 + `hint` 说明」承载，不要靠颜色。**（避免下一个人看到紫色 C1 又「顺手改回红」。）

> 这两条的意义：**颜色的语义必须是单义的、可枚举的**。一旦某个颜色同时表示「无数据」和「某个分类」，面板上就会重新出现「看着像结论但不是」的元素 —— 那正是这轮反复在修的东西。

**★ 必须避开的一个接线陷阱（否则上面这张表有一半是死代码）**

§5.3 规定 `ERROR → HTTP 500`，而通用客户端 `web/src/api/client.ts` 的 `request()` 对 `!res.ok` 直接 `throw`。若 `getCoreHygiene` 照常走 `request()`：

- `useQuery` 进 `isError` 分支 ⇒ `data` 为 `undefined` ⇒ `normalizeReport(undefined)` 为 `null`；
- 于是 `decideVerdict` 里为 ERROR 写的分支（errors 非空压掉 PASS、未知状态、0 文件）**一条都不会执行**；
- 用户看到的是通用红条 + `errorMessage(res)` 的回退值 —— 而 `Report` 里没有 `error` 字段，`errorMessage` 会**把整段 JSON 当文案打印**。「基线缺失：docs/governance/core-hygiene-baseline.json」这种能一句话让人修好的信息，就这样被埋进一坨 JSON 里。

**唯一做法**：给 `request()` 加一个**显式 opt-in**（不是全局改行为）：

```ts
// client.ts
async function request<T>(path: string, init?: RequestInit, ok?: { acceptErrorBody?: boolean }): Promise<T> {
  // …原有逻辑…
  if (!res.ok) {
    if (ok?.acceptErrorBody) {
      // 只有「响应体自述是判定报告」时才当数据返回，否则照旧抛错。
      const body = await res.json().catch(() => null) as { status?: unknown } | null;
      if (body && typeof body.status === 'string') return body as T;
    }
    throw new Error(await errorMessage(res));
  }
  return res.json() as Promise<T>;
}

getCoreHygiene: () => request<CoreHygieneReport>('/governance/core-hygiene', undefined, { acceptErrorBody: true }),
```

- **401 不参与这个 opt-in**（登录失效必须走全局 `handleUnauthorized`）。
- `isError` 分支因此退化为「连 body 都不是报告对象」的兜底（例如 gin 的 Recovery 空体、或路由未挂载）—— 这仍然是必需的，不许删。
- **不加 `error` 字段到 `Report`**：一旦页面能解析 body，`error` 就没有第二个消费者，加了就违反 AGENTS.md「不许无新增消费者的字段」。curl / API 调用方读 `status` + `errors` 已经自解释。

**`decideVerdict` 必须显式处理 `'ERROR'`**：不能让它掉进「未知状态」分支 —— 那里的文案是「后端状态 "ERROR" 不是 PASS / FAIL / ERROR 之一」，会自相矛盾（它**就是** ERROR 之一）。显式分支：

```ts
if (raw === 'ERROR') {
  return { verdict: 'UNKNOWN', headline: '后端无法判定（不是通过）',
           reason: i.errors[0] ?? '后端未能完成判定（未给出原因）',
           inconsistent: false, baselineMatchedPass: false };
}
```

> 这张表就是「假通过」的防线：**绿色只有一条路径能到达**。任何一处把「加载中/失败/空」默认为绿，面板就从验收工具退化成装饰。反过来，**把「无法判定」压成一句「加载失败」**，面板就退化成一个只报红不报因的红灯 —— 同样没法用。

### 6.4 面板的实机验收清单（任务 #4 用；P7a 不引入前端测试框架）

`decideVerdict` 是导出的纯函数，本来最适合单测，但仓库当前**没有** vitest/jest（`web/package.json` 无 test script、`src/**/*.test.ts*` 为空）。**决定：P7a 不引入前端测试框架** —— 测试框架是独立的基础设施决策，塞进本阶段会扩大边界；而纯函数将来加 vitest 是零成本的。替代方案是下面三条**必须逐条走完**的实机步骤：

| # | 操作 | 必须看到 | 判失败的样子 |
|---|---|---|---|
| V1 | 正常启动，访问 `/governance/core-hygiene` | **青色**「守卫通过（基线覆盖 **473** 条，无新增债）」+ KPI（当前违规 473 / 新增 0 / 待扣 0 / 依赖边 24 / 扫描文件 503）+ 三张分布 + 明细表 + 依赖边表 + 基线卡片（含口径指纹前 8 位） | 出现**绿色**（P7b 之前绿色一律不可能，出现即 bug）/ 徽章灰色 / 任一区块空白 / 文案只写「通过」而没有条数 |
| V2 | `mv docs/governance/core-hygiene-baseline.json /tmp/` 后刷新，看完再搬回 | 灰红「**无法判定**（不是通过）」+ **逐条列出 `errors`**（应含「基线缺失：docs/governance/core-hygiene-baseline.json」）+ **页面上任何位置都没有绿色，也没有青色**（按 §6.3.3 的色域纪律，这一条现在是字面可查的：状态色与分类色已分域，事实陈述用中性色） | 显示成通用「加载失败」/ 文案是一坨 JSON / 列表为空 / 出现绿色或青色 |
| V3 | 后端进程停掉（或 `RSI_CORE_HYGIENE_ROOT=/nonexistent` 后重启）再刷新 | 红色兜底「无法判定：{message}」+ 「重试」按钮；显示 0 的数字不出现 | 显示空白表格 / 绿色 / 无限转圈 |
| V4 | 手工造一条新增违规（复制一行含产品名的注释到任意 Core 文件），刷新后撤销 | **红色**「不通过：新增 1 条债」+ added 明细定位到文件行 | 青色（说明 `FAIL_ADDED` 与 `BASELINE_OK` 混淆了 —— 那青色就失去「无新增债」的含义） |
| V5 | 手工删掉一条违规（撤销上一步后），刷新 | **橙色**「待扣账：已消除 1 条，基线未同步」+ removed 明细 | 红色（红橙混用会让人分不清「我引入了债」和「我忘了扣账」）/ 青色 |

> V2 是这次接线修复的**唯一验收手段**（没有前端测试框架）。它同时验两件事：500 的 body 能被解析成报告、`errors` 的人话能到达用户。**V2 不通过就不许把 T05 标 completed。**
> V4/V5 是五态（§6.3.1）的验收：**青色必须只在「无新增债」时出现**，否则青色就等于绿色换了个颜色，纪律白拆了。

**★ V1–V5 的证据必须标明数据来源**

截图/录屏必须写清是「**真实后端响应**」还是「**手造 body**」。**手造 body 只能证明「渲染逻辑对某种输入的反应」，不能证明「真实 500 会走到那条渲染路径」** —— 而 V2 要证明的恰恰是后者（`request(..., {acceptErrorBody})` 真的把 500 的 body 交到了 `decideVerdict` 手上）。

可机械判别的一个反例（写在这里因为真的发生过）：某张「基线缺失」的截图里 `依赖边` 显示 **2**、`明细` 显示 **5 条**，而 `当前违规` 显示 473。按 `check.go` 的顺序（261 扫描 → 284 读基线 → 303 依赖边扫描），**基线缺失时依赖边扫描根本没跑** ⇒ 真实响应里 `dependency_edges.current` 恒为空；文本扫描已跑完 ⇒ `violations` 恒为 473 条。所以那张图**不可能**来自真实端点。这类截图作为「渲染效果示意」可以，作为 V2 证据不行。

---

## 7. 变异测试清单

每条都要能在本地一条命令复现。约定：`GO=/Users/zmb/rsi-toolchain/go/bin/go`，`T=-run 'TestCoreHygiene'`，所有 fixture 用 `t.TempDir()` 现造，**不往仓库里塞违规样本**。

| MN | 改哪里（怎么做） | 期望哪条断言红 | **若变绿说明什么假绿** |
|---|---|---|---|
| **MN01** | fixture 里只放 `// StarRocks 是数据库` 一行注释，无标识符、无字符串 | `TestScanDetectsCommentViolation`：`len(violations)==1 && class=="C3"` | 扫描退化成「只扫标识符」。这是 positioning §10.2 明确要求覆盖的一项（产品专属字符串/注释），退化后 144 条 C3 全部隐形 |
| **MN02** | fixture 只放 `x := "starrocks-be"` | `TestScanDetectsStringViolation`：恰 1 条 `C2` | 漏 `*ast.BasicLit`。`"starrocks-be"` 正是 §10.2 表格点名的例子，漏了等于该行检查没实现 |
| **MN03** | fixture 只放 `type StarRocksFoo struct{}`（零引用） | `TestScanDetectsIdentifierViolation`：恰 1 条 `C1` | 只扫引用不扫声明（或反之）。声明名是最该拦的（接口名/类型名/字段名/错误码全在这层） |
| **MN04** | 基线含 `(f.go, C1, starrocks, inside, Bar, "StarRocksBar")`；把 fixture 改成 `StarRocksBaz` | `TestSameCountSwapIsRejected`：`added` 与 `removed` 各 1，`status=="FAIL"` | **判定退化成「总数 ≤ 基线」**（1→1 总数不变，总数法必绿）。这是 codex Q2 点名要防的第一号绕过 |
| **MN05** | 基线覆盖 `fixture/a.go`；新增 `fixture/b.go` 含 1 条违规 | `TestNewFileIsRejected`：`added` 非空 → FAIL | 判定按「文件清单白名单」而不是逐项身份 —— 那样新增文件只要文件名不在名单里就被静默放过 |
| **MN06** | fixture 的 Core 包 `pkgx` 里 `import "rsi-platform/internal/adapter/bootstrap"` | `TestBootstrapDependencyIsRejected`：`dependency_edges.added` 含 `pkgx → bootstrap`，FAIL | 只查文本不查依赖边。实测有 24 个文件「零文本违规但制造依赖边」（§4.1），漏掉这条等于 24 条耦合全部隐形 |
| **MN07** | `Check(t.TempDir())`（空目录，无任何 Core 目录） | 期望 `err == ErrNoCoreFiles` 且 `Report.Status=="ERROR"` | **把空扫描当 PASS**。这是最致命的假绿：删掉目录/改错 root 就全绿了 |
| **MN08** | fixture 目录里跑 `Check`，但删掉 tmp 内的基线文件 | `err == ErrBaselineMissing`，`Status=="ERROR"` | 缺基线被当成「无违规可对照」 |
| **MN09** | 把基线的 `core_dir_digest` 改成任意别的值 | `err == ErrDirDigestMismatch`，`Status=="ERROR"` | 可以偷偷把 `internal/optimizer` 从 `checkedPackages` 里删掉来变绿（口径漂移无感） |
| **MN10**（反向：必须绿） | 在 `internal/controlplane/component.go` 顶部插入 20 个空行（不改任何内容） | `TestFingerprintIgnoresLineDrift`：`status=="PASS"`，且 `violations[].fingerprint` 与插入前**逐字节相同** | **若变红**说明行号混进了指纹 ⇒ 每次无关提交都会产生假红，最终逼人无脑 regenerate 基线 —— 判定的实质已经失守 |
| **MN11** | fixture 里同一个 anchor 内把同一条违规**复制成两份** | `TestDuplicateWithinAnchorCounts`：`cur[fp]=2 > base[fp]=1` → `added` 非空 → FAIL | 用 `set` 而不是 `multiset`：复制一份违规不会改变集合，会静默通过 |
| **MN12** | fixture 里一个 3 行 doc group，**只有第 2 行**含 `StarRocks` | `TestCommentGroupCountsPerLine`：恰 **1** 条 C3，`anchor_kind=="doc"` | 若得 3 条 ⇒ 按 `CommentGroup.Text()` 判断（组内无关行被牵连，且 `text` 变成 3 行拼接）；若得 0 条 ⇒ 只取了组首行。这两种都会让 C3 的 144 条账目不可信 |
| **MN13** | fixture：Core 包 `pkga` → 中性包 `neutral` → `adapter/bootstrap`（`pkga` 不直接 import bootstrap） | `TestTransitiveDependencyIsReported`：`edge.from=="pkga" && edge.to=="adapter/bootstrap" && chain==[pkga,neutral,bootstrap]` | 只查直接 import。codex Q2 明确要求「含中性包装包形成的传递依赖」 |
| **MN14** | 把某条违规注释**改措辞但保留产品名** | `TestRewordKeepsViolationVisible`：`removed` 与 `added` 各 1 → FAIL | 若变绿 ⇒ 指纹里塞了「模糊匹配」或干脆没把 `text` 计入，导致「改写一下就能绕过」 |
| **MN15** | 生成基线后检查文件内容 | `TestBaselineHasNoVolatileFields`：基线 JSON 不得包含 `"line":` 与 `"via_files":` | 行号/via 文件进了账本 ⇒ 每次 P1 提交都产生无意义 diff ⇒ 逼人无脑 regenerate（等于放弃审批） |
| **MN16** | CLI 参数解析与退出码（`cmd/corehygiene/main_test.go`，测**构建后的二进制**而非 `go run`）：`--by-file` 单独传 / `--nope` / 位置参数 `./somedir` / `--root /nonexistent` / `--root` 缺值 / 基线缺失下的正常跑 | `TestCLIArgParsing`：`--by-file` ⇒ `root="." && byFile`；`--nope`、`./somedir`、`--root /nonexistent`、`--root` 缺值 ⇒ **exit 2**；基线缺失 ⇒ `status=NO-BASELINE` 且 **exit 0**；FAIL ⇒ **exit 0** | **flag 被当成路径**（D1 原样），或 FAIL 返回非 0（P1 期间脚本全红），或 Go `flag` 静默吞掉位置参数（`flag.Parse()` 不拦 `NArg()>0`） |
| **MN18**（反向：必须绿） | fixture 里建一个 `const ( A=1; B=2 )` 块，让 `B` 上带一条产品名注释；然后**在块首插入 `Z=0`**（不改任何违规内容） | `TestAnchorIsSpecLevelNotBlockLevel`：插入前后违规条数与 `fingerprint` **完全不变** | **若变红**说明 anchor 退化成了 GenDecl 级（整块锚到首个 spec 名）⇒ 块首插入一个常量就让块内所有违规同时「删旧增新」。实测 Core 里有 5 个这类多 spec 块（含 `skip_cause.go` 一个 **138 spec** 的块，内含 3 条违规），退化会凭空产生假红并逼人 regenerate 基线 |

> **编号提示**：MN01–MN18 是本文自己的变异编号；文中出现的「`failure_facts_test.go` 里的 MN17」指的是**那个文件**的既有变异（N36 时期），两者不是同一套编号，不要交叉引用。

### 7.1 补充覆盖要求（不是变异，是「分支必须被证过」）

`Check` 有 **8 个 sentinel**（附录 A），它们代表 8 条「无法判定」的返回路径。**每条路径都必须有一条 fixture 证明它真的返回那个 sentinel**，否则「无法判定」的覆盖面就是靠读代码想象的：

| sentinel | fixture 怎么造 | 若缺这条测试会漏掉什么 |
|---|---|---|
| `ErrRootMissing` | root 指向不存在的路径 | root 传错时行为未定义 |
| `ErrCoreDirMissing` | root 存在但缺 `internal/optimizer` | **删掉一个 Core 目录就能让扫描面悄悄变小**（最危险的假绿通道） |
| `ErrNoCoreFiles` | root 下无任何 `.go` | MN07 已覆盖 ✓ |
| `ErrScanIOFailed` | 造一个权限 000 的 `.go` 文件 | 「读不到」被当成「读到了且干净」 |
| `ErrParseFailed` | 造一个语法错误的 `.go` | 解析失败被当成 0 违规 |
| `ErrBaselineMissing` | 删基线 | MN08 已覆盖 ✓ |
| `ErrBaselineInvalid` | 基线写成 `{"schema_version": 99}` 或坏 JSON | schema 升级后旧基线被当真 |
| `ErrDirDigestMismatch` | 改基线里的 digest | MN09 已覆盖 ✓ |

**实现方式（唯一方案）**：`TestCoreHygieneSentinelCoverage` 表驱动，一行一个 fixture，断言 `errors.Is(err, want) && rep.Status=="ERROR" && len(rep.Errors)>0`。**禁止**用「8 个 sentinel 都声明了所以都覆盖了」当作结论。

### 7.2 一条断言只有在「能被变异证明为红」时才算断言

**规则**：每条新增的性质断言，交付时必须附一句变异证明 —— *把被测实现改坏 → 这条断言变红 → 恢复*。写不出变异证明的断言，一律按「注释」看待。

**真实案例（本轮实测，值得逐字记住）**：`TestCoreDirDigestCoreHygieneProperties` 的 ②「路径在两个清单之间移动 ⇒ digest 必变」。第一版选的用例是：

```
(packages=[a,b], flat=nil)   vs   (packages=[a], flat=[b])
```

变异：删掉 `--flat--` 分隔符。**结果没红。** 原因：这两种拼法连尾部换行都不同（`nil` join 出空串，但分隔符位置的 `\n` 仍在），所以即使没有分隔符也「侥幸不同」—— 断言测的是换行差异，不是分隔符的作用。**它长得像一条断言，实际什么也没测。**

改成**边界对齐**的一对后才有效：

```
(packages=[a], flat=[b,c])   vs   (packages=[a,b], flat=[c])
无分隔符时两者都拼成 "a\nb\nc" ⇒ 完全相同
```

此时再删分隔符：

```
--- FAIL: TestCoreDirDigestCoreHygieneProperties
    把路径从 flat 移到 packages 后 digest 没变：两清单之间的 `--flat--` 分隔符失效，
    口径从「只扫顶层」变成「递归全部」却判定无感
```

**从这条案例抽出的两条通用检查**（写任何性质断言前先问）：

1. **「我改坏了实现，这条断言会红吗？」** —— 若答案是「大概会」，就去变异一次确认。「大概会」是假绿最常见的来源。
2. **用例的输入是否让被测性质「即使退化也成立」？** 本例退化后两组拼串恰好仍不同，因为用例没做到边界对齐。**选输入时要主动构造碰撞**（本例：让两组的拼接结果在缺少分隔符时**恰好相等**），而不是选一组「看起来像那么回事」的数据。

> 这条与本文件前面反复出现的主题是同一个：**「看起来接好了」是一切假绿的总根源** —— 字段接好了但没人读（AGENTS.md）、注释按组算导致定位不到（§2.3 MN12）、行号进了指纹导致假红（§3.2 MN10）、块级 anchor 导致漂移（§2.5 MN18）、`0` 分不清真 0 与没跑（§6.3.2）、以及现在这条：**断言看起来会红但其实不会**。
| **MN-exempt** | 遍历 `exemptDirs`，断言每条豁免**真的**没被扫到（路径不在 `files_scanned` 集合里） | `TestExemptDirsAreActuallyExempt` | 写了豁免但规则没生效（死豁免）：人以为守住了，实际没守。反之，若某豁免目录出现在扫描结果里 ⇒ 豁免失效也要红 |
| **MN-self** | 断言扫描结果里不含 `internal/governance/` 与 `tests/` 的任何文件 | `TestScannerDoesNotScanItself` | 守卫把自己也扫了 ⇒ 词表命中自己 ⇒ 基线与自身循环依赖，永远无法收敛 |
| **MN-frozen** | 反射 `Violation` / `Report` / `Baseline` 的字段集 | `TestCoreHygieneFieldSetIsFrozen`（照 `failure_facts_test.go:37` 写法：字段集冻结 + 逐行要求 `名称 → 消费点：…`） | 加了字段却写不出消费点（AGENTS.md 硬规矩），或删了字段没同步删除消费它的前端代码 |

**必须覆盖的 6 类（用户点名的）对应关系：**

| 要求 | 变异 |
|---|---|
| 注释违规被抓 | MN01、MN12 |
| 字符串违规被抓 | MN02 |
| 同文件删旧增新被拒 | MN04、MN14 |
| 新增文件被拒 | MN05 |
| 依赖边被拒 | MN06、MN13 |
| 空扫描不得 PASS | MN07、MN08、MN09 |

---

## 8. 任务分解

> 与已有团队任务对应：T01+T02 ↔ 任务 #2（后端）、T03 ↔ 任务 #2 尾部、T04 ↔ 任务 #4（QA）、T05 ↔ 任务 #3（前端）。

### T01 扫描器骨架 + 正式 CLI + 基线（任务 #2 前半）

**新增文件**
- `internal/governance/corehygiene/naming.go`（§1.1 常量 + `CoreDirDigest()`）
- `internal/governance/corehygiene/scan.go`（`Scan`：文件枚举 + AST C1/C2/C3 + anchor + `Fingerprint` + `matchToken`）
- `internal/governance/corehygiene/baseline.go`（`BaselinePath`、`Baseline` 结构、`LoadBaseline`、`loadBaseline` 的校验错误）
- `internal/governance/corehygiene/check.go`（`Check(root)`、`Report`/`Violation` 结构、`multiset`+`diff`、`Status` 判定、sentinel errors）
- **`internal/governance/corehygiene/cmd/corehygiene/main.go`（正式 CLI，契约见 §11.2；必须与本包同一个 commit 落地）**
- `docs/governance/core-hygiene-baseline.json`（由 T01 末步生成，预期 **58 文件 / 473 条**；`dependency_edges` 先留空，T02 补）

**修改文件**
- `scripts/core-product-names.sh`：把分派条件 `[ -d internal/governance/corehygiene ]` 改成 `[ -d internal/governance/corehygiene/cmd/corehygiene ]`。理由见 §11.3：包目录一存在就切正式实现，但 `cmd` 还没落地时脚本会直接 `go run` 失败 —— 收窄到 `cmd` 目录可以消灭这个中间态。

**依赖**：无
**优先级**：P0
**验收**
```bash
GO=/Users/zmb/rsi-toolchain/go/bin/go
$GO vet ./internal/governance/corehygiene ./internal/governance/corehygiene/cmd/corehygiene
# 结构体注释里每个字段都必须有 `名称 → 消费点：…`（照 failure_facts_test.go 的字段表写法）
grep -c "→ 消费点：" internal/governance/corehygiene/check.go   # 期望 ≥ 字段总数

# ★ 基线还没生成 ⇒ 本次验收必须落在 NO-BASELINE 模式，且退出码 0
$GO build -o /tmp/corehygiene ./internal/governance/corehygiene/cmd/corehygiene
/tmp/corehygiene --by-file | tail -1
#   期望：TOTAL	files=58	items=473	scanned=503
/tmp/corehygiene | grep 'status='
#   期望：status=NO-BASELINE（仅统计，不是通过）… ；且下面这行必须为 0
/tmp/corehygiene >/dev/null; echo "exit=$?"                      # 期望 exit=0

# ★ 脚本必须与 CLI 同口径（脚本走 go run，退出码会塌陷成 1，故这里只看输出不看码）
bash scripts/core-product-names.sh --by-file | tail -1           # 期望同上 TOTAL 行，items ≠ 0

# ★ 用法错误必须 2（★ 必须用二进制测：go run 会把 2 塌陷成 1）
/tmp/corehygiene --nope        >/dev/null 2>&1; echo "exit=$?"    # 期望 2
/tmp/corehygiene ./somedir     >/dev/null 2>&1; echo "exit=$?"    # 期望 2（位置参数）
/tmp/corehygiene --root /nonexistent >/dev/null 2>&1; echo "exit=$?"  # 期望 2
```

### T02 依赖边 + 多重集判定 + 自测（任务 #2 中段）

**新增/修改**
- `internal/governance/corehygiene/deps.go`（`ScanDeps`：G_prod / T 分离、传递、`isForbiddenTarget`、`edgeFingerprint`）
- `internal/governance/corehygiene/check_test.go`（§7 的 MN01–MN18、MN-exempt、MN-self、MN-frozen；全部用 `t.TempDir()` fixture）
- `internal/governance/corehygiene/cmd/corehygiene/main_test.go`（MN16：参数解析，防 D1 回归）
- `internal/governance/corehygiene/baseline_update_test.go`（`TestRegenerateBaselineShrinkOnly`，`RSI_COREHYGIENE_UPDATE=1` 守卫，只减不增）
- `docs/governance/core-hygiene-baseline.json`（补 `dependency_edges` 24 条）

**依赖**：T01
**优先级**：P0
**验收**
```bash
GO=/Users/zmb/rsi-toolchain/go/bin/go
$GO test ./internal/governance/corehygiene -v -run 'TestScan|TestSameCount|TestNewFile|TestBootstrap|TestEmpty|TestMissing|TestDigest|TestFingerprintIgnores|TestDuplicate|TestCommentGroup|TestTransitive|TestReword|TestBaselineHasNo|TestExempt|TestScanner|TestFieldSet'
$GO test ./internal/governance/corehygiene/cmd/corehygiene -run TestCLIArgParsing -v   # MN16
RSI_COREHYGIENE_UPDATE=1 $GO test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly -v   # 首次生成
$GO test ./internal/governance/corehygiene    # 全绿
# 交叉核对基线规模
grep -c '"fingerprint"' docs/governance/core-hygiene-baseline.json   # 期望 473 + 24 = 497
```

### T03 API（任务 #2 后半）

**新增/修改**
- `cmd/rsi-web/core_hygiene_routes.go`（`mountCoreHygieneRoutes(api *gin.RouterGroup)`；`RequirePermission(rbac.ActionView)`；`Status` → HTTP 映射照 §5.3）
- `cmd/rsi-web/main.go`（L992 旁追加 `mountCoreHygieneRoutes(api)`，**不改动其它行**）
- `cmd/rsi-web/core_hygiene_routes_test.go`（`httptest`，照 `codeindex_routes_test.go:26-32` 建 `r.Group("/api/v1")` + 假身份；断言：PASS 200、FAIL 200、ERROR 500、无 view 权限 403、`errors` 非空时不得是 PASS）

**依赖**：T02
**优先级**：P0
**验收**
```bash
GO=/Users/zmb/rsi-toolchain/go/bin/go
CGO_ENABLED=0 $GO build ./... && CGO_ENABLED=0 $GO vet ./cmd/rsi-web
$GO test ./cmd/rsi-web -run CoreHygiene -v
# 真机（可选，QA 做）：起服务后
curl -s -H "Authorization: Bearer <token>" localhost:8080/api/v1/governance/core-hygiene | head -c 400
```

### T04 仓库级守卫测试 + 文档登记（任务 #4 接管）

**新增/修改**
- `tests/core_hygiene_test.go`（`package e2e`，与现有 `tests/*.go` 同包；调用**同一个** `corehygiene.Check("..")`；`err != nil` → `t.Fatalf`；`status != "PASS"` → 打印 `added`/`removed` 明细后失败）
- `docs/architecture/platform-positioning.md` §10.1 表追加 `internal/codingagent/`（✅ Core，❌ 禁止）与 `internal/governance/`（❌ 非 Core，✅ 允许）

**依赖**：T02（可与 T03 并行）
**优先级**：P0
**验收**
```bash
GO=/Users/zmb/rsi-toolchain/go/bin/go
$GO test ./tests -run TestNoProductNamesInCore -v
sed -n '/### 10.1/,/### 10.2/p' docs/architecture/platform-positioning.md | grep -c "codingagent\|governance"   # 期望 2
```

### T05 前端面板（任务 #3）

**新增/修改**
- `web/src/pages/governance/CoreHygienePage.tsx`（新建）
- `web/src/api/types.ts`（+4 interface）
- `web/src/api/client.ts`（+`getCoreHygiene`）
- `web/src/App.tsx`（+lazy +Route）
- `web/src/layout/AppLayout.tsx`（+1 菜单项）

**依赖**：T03（需要真端点；可先用 mock 并行开发）
**优先级**：P1
**验收**
```bash
cd web && npm run build          # 必须 0 error（tsc 严格）
npm run lint                     # 若已配置
# 手工：/governance/core-hygiene
#   ① 正常态：KPI/分布/明细/依赖边/基线卡片全部有值
#   ② 断网或后端停：必须显示「无法判定」+ 重试，**不得出现绿色**
#   ③ 造一次 FAIL（临时把 baseline 条目删一条制造 added）：必须显示红色 + 新增列表
```

---

## 9. Shared Knowledge（给工程师的横向约定）

- 所有判定错误用 `error` 返回，**不**用 `bool` 表达「不确定」。`Check` 的三态是 `PASS/FAIL/ERROR`，不是 `ok/notok`。
- 仓库路径一律 `filepath.ToSlash`，指纹里不许出现平台相关分隔符（否则 macOS 生成的基线在 Linux CI 上全红）。
- 不新增任何第三方 Go 依赖：`go/ast`、`go/parser`、`go/token`、`crypto/sha256`、`encoding/json`、`path/filepath`、`strings`、`sort` 全是 stdlib。
- 生产包 `internal/governance/corehygiene` **不得** import `testing`；`testing` 只出现在 `_test.go`。
- 前端不新增 npm 依赖（不复用 `EChart.tsx`，只用 antd 已有组件）。
- 所有面向人的报错文案用中文（与 `codeindex_routes.go` 一致），字段名/JSON key 用英文 snake_case。
- 提交粒度：T01/T02/T03/T04/T05 各自独立 commit，每个 commit 必须包含它对应的基线变更（若该步确实减少了违规），**禁止**「先批量 regenerate 再改代码」。

---

## 10. 待明确事项（如实）

1. **`internal/knowledge/domain` 迁到哪里**：本文只要求它从 Core 消失，**不改包名**。候选是 `internal/adapter/starrocks/knowledge` 或 `internal/adapter/pulsar/knowledge`（一个域一份知识），但那是 P1f 的设计决策，本文不做（做了会越权改 P1 的分批边界）。
2. **`internal/adapter/*_test.go` 迁到 `tests/` 后覆盖率下降多少**：本文只负责让它可见并进基线，不评估。P1a 需要自己决定「迁走 vs 保留但依赖注入」的比例 —— 实测 `internal/adapter` 顶层 22 个违规文件里有 8 个是 `_test.go`，迁走会显著降低 `package adapter` 的包内测试密度。
3. **面板是否需要「按 P1 批次过滤」**（P1a..P1f 的目录→批次映射）：本文**不做**，因为批次划分会在 P1 执行中调整，加这个字段就是加一个会过期的真相源。若 QA 确有需要，届时再加（那时才有明确的消费者）。
4. ~~**是否需要 CLI**~~ —— **已决策，不再是开放问题**：`scripts/core-product-names.sh` 已提交并按「包存在则 `exec go run ./internal/governance/corehygiene/cmd/corehygiene`」分派，因此**正式 CLI 是必须交付物**（§11）。基线写入仍然只走测试入口（CLI 不带 `--update`），理由见 §11.4。
5. **P7b 的切换方式**：本文的 `Check` 已把「基线」做成可选输入。P7b 只需删基线文件并把 `LoadBaseline` 的 `ErrBaselineMissing` 分支改成「基线为空集」，判定逻辑一行不改。**但 P7b 不许把 `removed` 判 FAIL 这条去掉** —— 基线空了以后 `removed` 天然恒空，是「删基线」造成的，不是「放宽判定」造成的；把这条删掉会让 P7b 之后「加一条再删一条」重新变得合法。
6. **`external` 的第三方注入路径**（插件上传的 Adapter 不在这套 import 图里）：`internal/adapter/remote` 走的是制品加载，不经 Go import，因此本守卫**不覆盖**它。这是已知盲区，写在这里而不是假装覆盖了。
7. **`scripts/prototype/corescan/` 何时删**：正式 CLI 落地后原型即冗余，但它是「460/60 这组数字的唯一出处」。本文决定 **P7a 期间保留**（它是两份口径的对照物，删了就没人能复核 §0.3 的对账），在 **P7b**（判定切 fail）时连同 `scripts/core-product-names.sh` 的 prototype 分支一起删。删之前必须在脚本头部注释里留一句「原型已由正式实现取代，见 docs/governance/p7a-design.md §0.3 对账表」，避免它变成下一个悬空指针。

---

## 11. 可复现命令与正式 CLI 契约

> 这一节是「口径只有一个」的执行细则。`scripts/core-product-names.sh` 已提交（内含原型），它的分派条件决定了**正式 CLI 的路径和参数必须完全照本节写**，否则两套口径会漂移。

### 11.1 可复现命令（把 §0.2 的每个数字都重跑一遍）

```bash
export GO=/Users/zmb/rsi-toolchain/go/bin/go
cd /Users/zmb/study/RSIPlateform

# ① 权威口径（正式 CLI 落地后）：汇总
$GO run ./internal/governance/corehygiene/cmd/corehygiene
#    → violations=473  by_class C1=83 C2=246 C3=144  files=503

# ② 逐文件（P1 分批时按目录看）
$GO run ./internal/governance/corehygiene/cmd/corehygiene --by-file

# ③ 脚本入口（人最常用；自动切正式实现）
bash scripts/core-product-names.sh
bash scripts/core-product-names.sh --by-file

# ④ 口径自证：文件集合必须与本文的 58 个路径一致
$GO run ./internal/governance/corehygiene/cmd/corehygiene --by-file | grep -c '^PROD\|^TEST'   # 58

# ⑤ 依赖边（文本扫描看不到的那 24 条）
$GO test ./tests -run TestNoProductNamesInCore -v 2>&1 | grep -i 'edge\|依赖边' | head

# ⑥ 交付前的门禁（唯一 gate）
CGO_ENABLED=0 $GO test ./tests ./internal/governance/corehygiene ./cmd/rsi-web -run 'CoreHygiene|NoProductNames' -v
```

> ⚠️ **禁止把 `scripts/core-product-names.sh` 当门禁**：它现在是「统计工具」，`--by-file` 在原型模式下会返回 0（§0.4 D1）。门禁只有 `go test ./tests -run TestNoProductNamesInCore` 一条。

### 11.2 CLI 契约（`internal/governance/corehygiene/cmd/corehygiene/main.go`）

**为什么是 `internal/governance/corehygiene/cmd/...` 而不是 `cmd/corehygiene`**：`scripts/core-product-names.sh:23` 已经写死了 `go run ./internal/governance/corehygiene/cmd/corehygiene`。改脚本或改路径都能实现，但**改脚本等于让已提交的东西失效**，而路径放在包内可以让「守卫 + CLI」永远同一个 commit 演进。**唯一选择：放在包内，脚本一字不改。**

| 项 | 规定 |
|---|---|
| 包 | `package main`，目录 `internal/governance/corehygiene/cmd/corehygiene/` |
| 参数 | 只认 3 个：`--root PATH`（默认 `.`，须同时支持 `--root=PATH`）、`--by-file`（布尔）、`-h/--help` |
| 位置参数 | **一律拒绝**（`--by-file` 曾被当成 root，见 §0.4 D1）。★ 注意 Go 的 `flag` 包**不会**替你拦位置参数：`flag.Parse()` 会把多余参数留在 `flag.Args()` 里静默忽略，必须自己写 `if flag.NArg() > 0 { usage; exit 2 }` |
| 未知参数 | 打印 usage 到 stderr，**退出码 2** |
| `--root` 不存在 | **进扫描前 `os.Stat` 预检**，不是目录/不可读就打印错误到 stderr，**退出码 2**（这是打错路径，属用法类；预检后 `Check` 的 `ErrRootMissing` 从 CLI 侧不可达） |
| 退出码 `0` | **报告成功产出**：`PASS`、`FAIL`、`NO-BASELINE` 三种都返回 0 |
| 退出码 `1` | **无法判定**（`Check` 返回 err 且不是「基线缺失」：schema 不符 / 口径漂移 / 0 文件 / 解析失败） |
| 退出码 `2` | 用法错误（未知参数 / 位置参数 / 缺值 / `--root` 不可用） |
| 数据来源 | **只调 `Check(root)`**，`--by-file` 的逐文件计数从 `Report.Violations` 按 `path × class` 分组得出 ⇒ 统计数字与门禁数字**结构性不可能不一致** |

**退出码为什么是「FAIL 也返回 0」（唯一决策）**：调用方 `scripts/core-product-names.sh` 用的是 `set -euo pipefail` + `exec`。若 FAIL 返回非 0，则 **P1 期间（按设计一定有违规）这个脚本每一步都失败**，团队最需要它的时候它不可用。判定通过与否交给 `go test`。为了防止「0 退出码被误读成 PASS」，CLI 在 FAIL 时必须往 **stderr** 打一行：

```
corehygiene: 判定 FAIL（新增 0 / 待扣 3）— 本工具只做统计，不是门禁；门禁是 go test ./tests -run TestNoProductNamesInCore
```

**★ `NO-BASELINE` 模式（否则统计工具在基线生成前不可用）**：`Check` 在基线缺失时返回 `ErrBaselineMissing`（fail-closed，这是**对的**）。但 CLI 是**统计工具**，它的典型使用时刻恰恰是「基线还不存在」（T01 刚建包、T02 还没生成）与「P7b 刚删掉基线」。因此：

- `errors.Is(err, ErrBaselineMissing)` **只此一种** ⇒ 打印 `status=NO-BASELINE（仅统计，不是通过）`，照常输出全部计数，**退出码 0**。
- 其它任何 `err`（digest 不符 / 0 文件 / 解析失败 / schema 非法）⇒ 退出码 **1**，不许降级。
- **门禁不因此放宽**：`go test ./tests -run TestNoProductNamesInCore` 与 HTTP API 仍然 fail-closed（缺基线 = ERROR）。这里降级的只有「终端统计」这一条**非门禁**路径，且它把 `NO-BASELINE` 明写在结论行里，不会被读成 PASS。

**输出格式**（三处口径必须一致：CLI、`scripts/core-product-names.sh`、原型。**stdout = 机器口径，stderr = 人读口径**）

默认（无 `--by-file`）：人类汇总打 **stdout**（下列内容排版可变，但 `status=` 行必须在）：

```
扫描根 /Users/zmb/study/RSIPlateform
文件 503  违规 473  依赖边 24

--- 按类别 ---
C1   83 条（12 个文件）
C2  246 条（27 个文件）
C3  144 条（50 个文件）

--- 按产品 ---
pulsar     183 条
starrocks  290 条

--- 按目录 ---
internal/controlplane    files=18  violations=199
internal/adapter         files=22  violations=154
...

--- 判定 ---
status=FAIL  基线违规=473  当前违规=473  基线依赖边=24  当前依赖边=24
口径指纹 9917e827358cac4f  基线 docs/governance/core-hygiene-baseline.json（present=true schema=1）
```

`--by-file`：**stdout 只有 TSV**（不叠人类汇总），首行 `#` 表头、末行 `TOTAL`：

```
# kind	path	ident	comment	string
PROD	internal/controlplane/component.go	38	2	14
TEST	internal/global/global_test.go	0	1	25
...
TOTAL	files=58	items=473	scanned=503
```

- **为什么 `--by-file` 是纯 TSV 而不是「汇总 + 追加表」**：原型（已提交、且是 CLI 不存在时的回落实现）的 `--by-file` 就是纯 TSV。若 CLI 叠人类汇总，同一个命令在两种分派模式下输出结构不同 —— 那正是我们要消灭的口径漂移。**三处一致 > 单次可读性**。
- `--by-file` 模式下，人类汇总与 `status=` **全部走 stderr**。理由：`tail -1`、`head -1`、`grep -c '^PROD\|^TEST'` 三种读法都要稳；而 stderr 在终端照样可见，人不会丢信息。
- `TOTAL` 行的 `scanned=` 必须打（与 `core_dir_digest` 一起构成「口径没变」的自证）。
- 人类表格的排版不参与契约；参与契约的只有：`status=` 行的取值域、TSV 的列序与 `TOTAL\t…` 的字段名。

**★ 退出码在 `go run` 下会塌陷（实测，别去「修」脚本）**：

```
$ go run ./scripts/prototype/corescan --nope ; echo $?     → 1   （程序内部 exit 2）
$ /tmp/corescan --nope ; echo $?                           → 2   （直接跑二进制）
```

`go run` 把任何非 0 退出码统一成 **1**。所以经 `scripts/*.sh`（它是 `exec go run …`）观察到的永远只有 0 和 1。**契约以「直接跑二进制」和 `go test` 为准**；脚本**不许**自己做参数解析去补这个洞（那会造出第三份参数解析逻辑，正是我们要避免的口径漂移）。可观测差异只有「2 和 1 都被当成非 0 失败」，不影响任何调用方。

### 11.3 脚本分派条件必须收窄（T01 里做）

`scripts/core-product-names.sh:22` 现在是：

```bash
if [ -d internal/governance/corehygiene ]; then
  exec "$GO" run ./internal/governance/corehygiene/cmd/corehygiene "$@"
fi
```

问题：只要包目录存在（哪怕 `cmd` 还没写），条件就为真，`go run` 会报「no required module provides package …/cmd/corehygiene」并整体退出 1 —— **脚本在 T01 与 T02 之间必然坏掉**。改成：

```bash
if [ -d internal/governance/corehygiene/cmd/corehygiene ]; then
```

这样「有没有正式 CLI」这个事实由**唯一一个可执行的目录**表达，中间态自然回落到原型。同时 T01 的验收要求「CLI 与包同 commit 落地」，双保险。

### 11.4 CLI 不带 `--update`（写路径唯一）

基线写入**只允许** `RSI_COREHYGIENE_UPDATE=1 go test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly` 这一条路径（§3.5）。CLI 是**只读**的。

理由：写基线的动作必须过「只减不增」的闸。如果 CLI 也能写，就会出现两条写路径，其中一条（人在终端手敲 `--update`）永远不会被 code review 看到 —— 而基线恰恰是审批物。**读可以多渠道，写只能一条。**

---

---

## 附录 A：Go 导出面（可直接抄，字段注释即消费点表）

```go
package corehygiene

// ⚠️ 生产包不得 import "testing"。testing 只允许出现在 _test.go。

// BaselinePath 是基线的唯一位置（相对仓库根）。
const BaselinePath = "docs/governance/core-hygiene-baseline.json"

// baselineSchemaVersion 是基线格式版本。改格式必须+1，并让旧基线报 ErrBaselineInvalid。
// 消费点：LoadBaseline 校验；面板「基线 schema 版本」。
const baselineSchemaVersion = 1

var (
	ErrRootMissing       = errors.New("corehygiene: 仓库根不存在")
	ErrCoreDirMissing    = errors.New("corehygiene: Core 目录缺失")
	ErrNoCoreFiles       = errors.New("corehygiene: 扫描到 0 个 .go 文件，结论无效")
	ErrScanIOFailed      = errors.New("corehygiene: 扫描失败")
	ErrParseFailed       = errors.New("corehygiene: 有文件解析失败")
	ErrBaselineMissing   = errors.New("corehygiene: 基线文件缺失")
	ErrBaselineInvalid   = errors.New("corehygiene: 基线内容非法")
	ErrDirDigestMismatch = errors.New("corehygiene: Core 目录口径与基线不一致")
)
// 共 8 个 sentinel，全部映射到 Status=ERROR（HTTP 500 / CLI exit 1），
// **没有任何一个可以映射到 PASS**（这是 §5.3「空扫描 ≠ 零违规」的代码化）。
//
// 消费点分两类，两类都必须存在，否则 sentinel 就是死分类：
//   ① 判别型消费者：CLI 只判别 ErrBaselineMissing（NO-BASELINE 降级，§11.2）；
//      面板/API 不判别（一律 500），因为它们不需要区分「怎么坏的」。
//   ② 测试型消费者：**每一个 sentinel 都必须至少被一条 `errors.Is` 断言覆盖**，
//      否则那条「返回该 sentinel 的代码路径」就是没被证过的。
//      → 由 TestCoreHygieneSentinelCoverage 表驱动，8 行，一行一个 fixture。
//
// ⚠️ 反例（写在这里因为它最容易被当成"已经很稳了"）：给 8 个 sentinel 起名字很容易，
// 但它们背后的分支（基线 JSON 坏掉 / .go 解析失败 / Core 目录被删 / 文件不可读）
// 恰恰是「假通过」最容易钻进来的地方 —— 名字写得再全，没有一条 fixture 证明它真的返回，
// 就等于「看起来接好了」。

// Check 是唯一导出入口：扫描 + 读基线 + 判定。
// 返回 (Report, nil) 表示判定完成（Status 为 PASS 或 FAIL）；
// 返回 (Report, err) 表示无法判定（Status 为 ERROR，Errors 非空）。
// 消费点：cmd/rsi-web handleCoreHygiene、tests/core_hygiene_test.go。
func Check(root string) (Report, error)

// Report 是一次判定的全部结果。字段消费点见 §5.2 表。
type Report struct {
	Status                  string         `json:"status"`                    // PASS|FAIL|ERROR → StatusBanner
	Root                    string         `json:"root"`                      // → 副标题「扫描根」
	BaselinePath            string         `json:"baseline_path"`             // → BaselineCard
	BaselinePresent         bool           `json:"baseline_present"`          // → BaselineCard（缺基线时红字）
	BaselineSchemaVersion   int            `json:"baseline_schema_version"`   // → BaselineCard
	BaselineGeneratedAt     string         `json:"baseline_generated_at"`     // → BaselineCard
	BaselineViolationTotal  int            `json:"baseline_violation_total"`  // → KPI「基线违规」
	BaselineEdgeTotal       int            `json:"baseline_edge_total"`       // → KPI「基线依赖边」
	CoreDirDigest           string         `json:"core_dir_digest"`           // → BaselineCard「口径指纹」
	FilesScanned            int            `json:"files_scanned"`             // → KPI + 0 值红条
	DurationMS              int64          `json:"duration_ms"`               // → 页头「耗时」
	ViolationTotal          int            `json:"violation_total"`           // → KPI「当前违规」
	ByClass                 map[string]int `json:"by_class"`                  // → ClassBreakdown
	ByToken                 map[string]int `json:"by_token"`                  // → TokenBreakdown
	ByPackage               []PackageStat  `json:"by_package"`                // → PackageTable
	Violations              []Violation    `json:"violations"`                // → ViolationTable
	Added                   []Violation    `json:"added"`                     // → 红色 Alert
	Removed                 []Violation    `json:"removed"`                   // → 橙色 Alert
	DependencyEdges         EdgeReport     `json:"dependency_edges"`          // → EdgeTable + 两个 Alert
	Errors                  []string       `json:"errors"`                    // → 顶部红 Alert（非空强制「无法判定」）
}

// Violation 是一条违规身份。同时用于运行时报告与基线文件（forBaseline 归一化后）。
type Violation struct {
	Fingerprint string `json:"fingerprint"`            // 多重集判定的唯一键
	Path        string `json:"path"`                   // 明细表「文件」
	Class       string `json:"class"`                  // C1|C2|C3 → 明细表「类别」+ 筛选
	Token       string `json:"token"`                  // starrocks|pulsar → 明细表「产品」
	AnchorKind  string `json:"anchor_kind"`            // doc|inside|after|header → 「所属位置」
	Anchor      string `json:"anchor"`                 // 顶层声明名 → 「所属声明」
	Text        string `json:"text"`                   // 命中内容 → 「命中内容」（基线 review 证据）
	Line        int    `json:"line,omitempty"`         // 明细表「行」；基线里必须为空（MN15）
}

// forBaseline 返回可落盘的副本：Line 置 0、Text 截断到 200 字符。
// 消费点：baseline_update_test.go 的写盘路径。
func (v Violation) forBaseline() Violation

// PackageStat 是按目录的聚合。
type PackageStat struct {
	Package    string `json:"package"`     // → PackageTable 第一列
	Files      int    `json:"files"`       // → PackageTable 第二列。★ 语义 = **该包内含违规的文件数**，不是被扫描文件数（例：controlplane 扫了 214 个文件，但有违规的是 18 个）
	Violations int    `json:"violations"`  // → PackageTable 第三列（默认排序键）
}
// 自证：所有 PackageStat.Files 之和必须等于「含违规文件数」（当前 58）。
// 这条恒等式是 §0.2 的表能对上的原因，也是 TestByPackageCoreHygieneCountsDirtyFiles 的断言。
// 若有人把 Files 改成「被扫描文件数」，和会变成 503 而不是 58 —— 分布表立刻对不上。

// Edge 是 Core 包到禁止目标的依赖边。
type Edge struct {
	Fingerprint string   `json:"fingerprint"`             // 多重集判定键
	From        string   `json:"from"`                    // → EdgeTable「From」
	To          string   `json:"to"`                      // → EdgeTable「To」
	Kind        string   `json:"kind"`                    // prod|test → EdgeTable 红色/橙色 Tag
	Chain       []string `json:"chain"`                   // → EdgeTable「路径链」
	ViaFiles    []string `json:"via_files,omitempty"`     // → EdgeTable「制造文件」；基线里必须为空（MN15）
}

// forBaseline 返回可落盘的副本：ViaFiles 置 nil。消费点同上。
func (e Edge) forBaseline() Edge

// EdgeReport 是依赖边的三份清单。
type EdgeReport struct {
	Current []Edge `json:"current"` // → EdgeTable
	Added   []Edge `json:"added"`   // → 红色 Alert
	Removed []Edge `json:"removed"` // → 橙色 Alert
}

// Baseline 是基线文件的内存形态（与 JSON 字段一一对应，消费点见 §3.4 表）。
type Baseline struct {
	SchemaVersion   int         `json:"schema_version"`
	CoreDirDigest   string      `json:"core_dir_digest"`
	GeneratedAt     string      `json:"generated_at"`
	FilesScanned    int         `json:"files_scanned"`
	Violations       []Violation `json:"violations"`
	DependencyEdges []Edge       `json:"dependency_edges"`
}

// LoadBaseline 读并校验基线。消费点：Check。
func LoadBaseline(root string) (Baseline, error)

// CoreDirDigest 对 checkedPackages+checkedFlatDirs 常量做 sha256 前 16 位。
// 消费点：Check 的口径漂移判定；基线生成；面板「口径指纹」。
func CoreDirDigest() string
```

### 内部（不导出，但仍要写消费点）

| 符号 | 消费点 |
|---|---|
| `Scan(root, cfg) (ScanResult, error)` | `Check`；`check_test.go` 的 MN01/MN02/MN03/MN12 |
| `ScanDeps(root, cfg) ([]Edge, error)` | `Check`；`check_test.go` 的 MN06/MN13 |
| `checkWith(root, cfg)` | `check_test.go`（注入临时 Core 目录做 fixture；`Check` 只是 `checkWith(root, defaultCfg)`） |
| `matchToken(s) (token, ok)` | `Scan` 的 C1/C2/C3 三处 |
| `anchorOf(c, cg, decls)` | `Scan` 的 C3；MN12 |
| `anchorPos(pos, decls)` | `Scan` 的 C1/C2 |
| `fingerprint(v)` / `edgeFingerprint(e)` | `Scan` / `ScanDeps`；MN10（反证不含行号） |
| `toMultiset` / `diff` | `Check`；MN04/MN11 |
| `forBaseline()` | `baseline_update_test.go`；MN15 |

## 附录 B：图

- 类图：`docs/governance/class-diagram.mermaid`
- 时序图：`docs/governance/sequence-diagram.mermaid`

两份图与本文的 §3/§4/§5 一一对应；若图与正文冲突，**以正文为准**（图用于速览，正文用于施工）。
