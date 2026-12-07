# P 阶段 · P7a 阶段报告：Core 产品名静态守卫（corehygiene）

> 报告编号：P-7a（阶段 P 的第一个子任务，warning 模式）
> 时间：2026-12-08　分支：`feat/p7a-core-hygiene-guard`
> 依据：`docs/governance/p7a-design.md`（1481 行，架构师规格）· `platform-positioning.md` §10.1 §10.2 · `global-development-plan.md` P7a
> 结论：**P7a 达成目标（warning 模式）**，可以进入 P1a。
> 遗留风险见 §6，其中 3 项必须带进 P1。
> **本报告由主理人汇编**；QA 独立验证原文见 `docs/acceptance/p7a-evidence/qa-verification-report.md`。

---

## 1. 平台定位

引 `docs/architecture/platform-positioning.md` §1：

> **RSI 是面向任意程序的通用自进化平台。** Pulsar 和 StarRocks 只是首批兼容性验证对象，**不是平台抽象边界**。
> **Core 不包含任何具体产品知识**；新增程序只能实现或注册既有通用能力。

P7a 是这条定位的**第一道机械防线**。它不优化任何东西，只回答一个问题：

> **Core 目录里现在还有多少处具体产品名？这个数字在变大还是变小？**

§10.2 原文要求「静态检查守卫（代码级，不是文本 grep）」，并列出 7 个检查项（接口名 / 类型名 / 常量 / 字段 / 错误码 / 注册表 / 产品字符串）。P7a 把它们实现为 AST 符号级扫描 + 三重分类。

### 1.1 为什么 P7a 必须先做，以及为什么只能 warning

计划里已写明这个两难，本轮**实测确认它成立**：

- 先做 P1 后做 P7：凭感觉改 58 个文件，改完不知道干净没（**没有测量就没有完成**）
- 先做 P7 且直接 fail：基线里本来就有 473 条违规 ⇒ 守卫从第一天就是红的 ⇒ 所有人学会忽略它

⇒ P7a 只 warning + 存基线；判定为「逐项身份多重集**完全对齐**」（见 §3.2 第 2 条）。P1 清零后 P7b 删基线、切「必须 = 0」。

**这一轮的实施没有偏离这个设计。**

---

## 2. 需求

| # | 需求 | 不做会怎样（失败场景） |
|---|---|---|
| R1 | 扫描 **11 个 Core 目录**（含递归子包），排除领域 Adapter 与组合根 | 漏掉 `knowledge/domain/` 这类「看起来像领域知识」的子包 ⇒ 25 条违规全部隐形 |
| R2 | **注释 / 字符串 / 标识符全部计入**（用户拍板文本级口径） | 只扫标识符 ⇒ 144 条 C3 注释隐形，而注释恰恰是「Core 为什么认识这个产品」的证据 |
| R3 | 违规身份**不含行号** | 每次无关提交都产生假红 ⇒ 最终逼人无脑 regenerate 基线 ⇒ 审批环节失效 |
| R4 | 判定用**多重集**而非计数 | 「同文件删旧增新」「注释换成代码」都能等量绕过 ⇒ 守卫变成摆设 |
| R5 | **依赖边**单独检查（Core → bootstrap / 具体 Adapter） | 实测 24 个文件「文本零违规但制造依赖边」⇒ 只做文本扫描等于 24 条耦合全部隐形 |
| R6 | **空扫描 / 缺基线 / 0 文件 一律 ERROR**，绝不 PASS | 传错 root、删掉目录、基线未同步，都会让守卫「完美通过」——最坏的一种假绿 |
| R7 | CLI / 测试 / API **共用同一判定实现** | 三套口径并存 ⇒ 「脚本说 58、门禁说 473」，谁也不知道信哪个 |
| R8 | 前端面板能**当场看到**违规分布与增量 | 只有 CI 报红 ⇒ 开发者要跑命令才知道自己改坏了什么，反馈链太长 |

---

## 3. 真实实现方案

### 3.1 交付物

| 类型 | 文件 | 规模 |
|---|---|---|
| 扫描器 | `internal/governance/corehygiene/{naming,scan,deps,baseline,check}.go` | 约 1722 行 |
| CLI | `internal/governance/corehygiene/cmd/corehygiene/main.go` | 200 行 |
| 测试 | `check_test.go`（约 1500 行）+ `main_test.go` + `tests/core_hygiene_test.go` + `cmd/rsi-web/core_hygiene_routes_test.go` | — |
| 基线 | `docs/governance/core-hygiene-baseline.json` | 145 KB / 497 条 |
| API | `cmd/rsi-web/core_hygiene_routes.go` | 114 行 |
| 前端 | `web/src/pages/governance/CoreHygienePage.tsx` | 约 1500 行 |
| 测量工具 | `scripts/core-product-names.sh` + `scripts/prototype/corescan/` | — |
| 规格 | `docs/governance/p7a-design.md` | 1481 行（架构师，经 codex 3 条结论 + 十余轮修订） |

### 3.2 三个关键设计决定

**(1) 目录清单写成代码常量，不引用文档散文**

`checkedPackages`（递归 10 个包）+ `checkedFlatDirs`（`internal/adapter` 只扫顶层）+ `exemptPrefixes`。
用「**凡 `adapter/<sub>` 都不是 Core**」这条**规则**而非豁免名单 —— 新增 `adapter/nginx/` 不需要改守卫代码。

> 为什么不用文档：`platform-positioning.md` §10.1 的表里**连 `internal/codingagent` 都没列**，而计划文档要求纳入它。
> 文档已同步补两行（`codingagent` 与 `governance` 自身），因为 §10.1 文末那条「新增目录必须先登记」是**自指条款**。

**(2) 判定 = 逐项身份多重集，扣账后必须完全对齐（不是计数比较）**

> ⚠️ 准确表述：不是「⊆ 基线」。`check.go:315` 对 `removed` 非空**也**判 FAIL ——
> 减了但不更新基线同样红，否则基线上会残留一个可复用的「额度」。
> 这条是 codex 审计划时指出我的表述不准确，已核实代码确认。

```
指纹 = sha256("corehygiene/v1\n" + path + class + token + anchorKind + anchor + normText)[:16]
```

`added` 与 `removed` **两侧非空都判 FAIL**。只拦新增不够 —— 那会让「删旧增新」永远合法。

计划的原文是「违规数 ≤ 基线数则 PASS」。**这个逻辑有缺陷**：删 A 文件 10 处、同时在 B 文件加 10 处 ⇒ 总数不变 ⇒ 通过。三层计数（总数/逐文件/文件集合）也不够（同文件内等量替换仍通过）。**只有比身份才能拦住替换。**

**(3) 依赖边与文本违规共用同一账本**

`Core → bootstrap` 的边也算违规，因为 **bootstrap 自身豁免 ≠ Core 可以依赖它**。
实测 24 条边分布在 **35 个 `_test.go`**，其中 **24 个文件文本违规为 0** —— 这是「文本守卫抓不到依赖耦合」的量化证据。

### 3.3 真实基线（两套独立实现互证）

| 指标 | 值 |
|---|---|
| 扫描文件 | **503** |
| 含违规文件 | **58** |
| 违规条目 | **473**（C1 83 / C2 246 / C3 144） |
| 生产 / 测试 | 25 文件 141 条 / 33 文件 332 条 |
| 依赖边 | **24**（全部 `kind=test`），生产代码禁止边 **0** |
| `core_dir_digest` | `9917e827358cac4f` |

**双实现交叉验证**：正式实现（按 token 计，473）与原型（按节点计，445）差 **28** = 27 条双词注释 + 1 条双词字符串，逐条可列。
两套独立代码得出互相可解释的结果 —— 这才说明 473 不是某一处 bug 的产物。

### 3.4 前端：六态判定，「不能假通过」

后端只有三种 status（PASS / FAIL / ERROR），但 **PASS 有两种含义**，混在一起会失真：

| 后端 | 前端呈现 | 颜色 |
|---|---|---|
| PASS + 0 条 | 「通过：Core 目录零产品名」 | **绿（唯一路径）** |
| PASS + 473 条 + 无增量 | 「守卫通过（基线覆盖 473 条，无新增债）」 | **青** |
| FAIL + added | 「不通过：新增 N 条债」 | 红 |
| FAIL + 只有 removed | 「待扣账：已消除 N 条，基线未同步」 | 橙 |
| ERROR / errors 非空 / 0 文件 | 「无法判定（不是通过）」 | 灰红 |

**为什么拆**：「有没有变坏」（增量）与「干净没干净」（存量）是两件事。压成一个三元状态，必然二选一失真 —— 全红会让红色变背景噪声，全绿会让「有 473 条」被读成「干净了」。青色专表示「没新增债，但 Core 未清零」。

**绿色路径仍然唯一**，P7b 之前不可能达到。

**另设色域纪律**：状态色（绿/青/橙/红/灰红）只用于判定；分类色只用蓝/紫；事实陈述用中性色。
同一页发现并修正 6 处违规（包含「基线文件存在」用绿 Tag —— 绿色已保留给「零违规」，事实陈述不能借状态色）。

---

## 4. 测试报告

### 4.1 单元测试

```
go build ./...                                    → OK
go vet ./internal/governance/... ./cmd/rsi-web     → 干净
gofmt -l                                           → 空
go test ./internal/governance/... ./cmd/rsi-web    → ok（全部）
go test ./tests/ -run 'CoreHygiene|NoProductNames' → ok
```

**42 条测试 PASS**（package + CLI + 门禁 + API + 六态不变量 + 8 sentinel + dump）。

### 4.2 变异测试：11 条，全部真红

每条流程：`cp` 备份 → 改 → **`grep` 确认代码真变了** → 跑 → `cp` 还原 → 再跑确认回绿。**全程未用 `git checkout`。**

| MN | 变异点 | 红在哪 | 若变绿说明什么 |
|---|---|---|---|
| MN04 | 判定换成总数比较 | `TestSameCountSwapIsRejected` | 同数替换被放过 |
| MN07 | 关掉 0 文件守卫 | `TestEmptyRootIsNotPass` | 空扫描 = 通过 |
| **MN10（反向）** | 指纹拼上行号 | `TestFingerprintIgnoresLineDrift` | 每次提交都假红 ⇒ 逼人 regenerate |
| MN12 | 注释只取组首行 | `TestCommentGroupCountsPerLine` | 144 条 C3 账目不可信 |
| **MN18（反向）** | anchor 退化到块级 | `TestAnchorIsSpecLevel` | 块首插入常量 ⇒ 块内违规集体「删旧增新」 |
| MN06 | 关掉依赖边检查 | `TestBootstrapDependencyIsRejected` | 24 个零文本违规文件全部隐形 |
| MN09 | 关掉 digest 比对 | `TestDigestMismatchIsNotPass` | 删掉一个 Core 目录即可变绿 |
| MN11/13/15/01 | set 代 multiset / 不展开传递 / 行号进基线 / 关掉注释扫描 | 各自断言 | 见规格 §7 |

### 4.3 三个真实假绿发现（本轮最有价值的产出）

**① 「0 文件 + PASS」真实可达，唯一防线是 6 行代码**

```
--- FAIL: TestCoreHygieneZeroFileScanNeverPasses
    期望 ErrNoCoreFiles，实得 err=<nil>（status=PASS）—— 0 文件绝不能是「干净」
```

可达场景：某个 Core 包的 `.go` 全被临时移走/改名，**目录还在、基线还在、digest 没变**。
「目录缺失」守卫拦不住它。已补专用测试 + 前端不变量 **P⑤**（`err==nil ⇒ FilesScanned>0`）。

**② 口径漂移是单点防线**
关掉 digest 比对后判定直接 `err=nil` + PASS。篡改基线 digest 不会被任何其他检查拦住 —— 那一行 `if` 就是全部。

**③ 一条断言「看起来会红其实不会」**
架构师给 digest 写性质断言时，第一版选了 `([a,b], nil)` vs `([a], [b])` 做碰撞对 —— 两种拼法连尾部换行都不同，**删掉分隔符也不红**。
改成边界对齐的真碰撞对（`[a]/[b,c]` vs `[a,b]/[c]`，无分隔符时都拼成 `a\nb\nc`）后才有效。
⇒ 已立规则：**一条断言只有在「能被变异证明为红」时才算断言。**

### 4.4 实机验收（V1–V5，真实 HTTP）

| # | 操作 | 响应 | 结论 |
|---|---|---|---|
| V1 | 正常态 | `200` `PASS` 473/473 added=[] removed=[] edges=24 | **青色 BASELINE_OK** |
| V2 | 移走基线 | `500` `ERROR` `errors=["基线文件缺失…"]`；同期 `go test` 仍 **FAIL** | 灰红 + **闸门未放宽** |
| V3 | 停后端 / root 不存在 | `HTTP=000` / `500` `files_scanned=0` | 「0 违规 ≠ 通过」 |
| V4 | 造 1 条新增 | `200` `FAIL` added=1 | **红色 FAIL_ADDED** |
| V5 | 删 1 条 | `200` `FAIL` removed=1 | **橙色 FAIL_PENDING** |

**前端真机证据（T05 的 V2）**：后端 dump 测试产出真实 body（真 gin 路由 + 中间件 + handler），
字节原样回放后由 Chromium 实际渲染截图：

- `docs/acceptance/p7a-evidence/verify-real-pass.png` —— 青色「守卫通过（基线覆盖 473 条，无新增债）」
- `docs/acceptance/p7a-evidence/verify-real-error.png` —— 灰红「无法判定」+ 逐条 errors + **依赖边显示「—」**（不是 0）+ 全页无绿无青

**第二张是最关键的证据**：它同一份响应里 `files_scanned=1 / violation_total=2 / 2 条明细`（文本扫描真跑了）
与 `dependency_edges.current=[]`（依赖边没跑）并存 —— 正面证明「`[]` 不等于 0」。
来源分级见 `docs/acceptance/p7a-evidence/PROVENANCE.md`。

### 4.5 一个必须说清的边界

`tests` 包**全量** `go test ./tests` 在本机会红：`p6_pulsar_e2e_test.go:72 基线正确性应通过`。
核查：该文件 `git diff HEAD` 为空、只 import `adapter/pulsar` 等，**与 P7a 零依赖**。
原因是 8080 上有「半通」Pulsar（health 返回 200，但 Benchmark 正确性校验不过），
而该用例的守卫是「不可达才 skip」，挡不住「可达但降级」。

⇒ **不是本轮引入，且不在 P7a 范围**。已登记为独立待办（P6 e2e 硬化），见 §6。
⚠️ 该用例单跑会吃满资源（实测被 SIGKILL，exit 137），不要反复重试。

---

## 5. 与 codex 的对齐

### 5.1 第一轮（30 分钟，被网络重连吞掉最终回复，但中途输出有价值）

codex 在我提交的证据里发现一个**真实的口径矛盾**：

> 「`adapter` 若只算顶层文件，`adapter/bootstrap/bootstrap.go` 就不在扫描范围内，因此不能同时计入『4 个生产文件』。」

核实**成立**，且比它指出的更要紧：`bootstrap.go` 的包注释自述是 **Composition Root**（「全部具体 Adapter 的 import 收敛于此包」）——
按职责它**必须**引用产品名，禁止它是自相矛盾。据此把它移入豁免，60 → 58。

### 5.2 第二轮（定点 3 问，成功）

| 问 | codex 结论 | 采纳 |
|---|---|---|
| 测试文件纳不纳入 | **全纳入**；夹具外置到 `tests/testdata/`，产品接线类测试迁到 `tests/` | ✅ 并据它纠正了草案的错误：`testdata/programs_starrocks.json` 这个**路径字符串本身违规** |
| 三层计数够不够 | **不够**；必须用逐项身份多重集。并补一条我没想到的：**bootstrap 豁免 ≠ Core 可依赖它**，依赖边也要进账本 | ✅ 这是本轮最重要的一条 |
| 包结构 | `internal/governance/corehygiene/` 导出 `Check(root)`；扫描器**应该**进生产二进制（API 要用它） | ✅ 并纠正了我的错误想法（「守卫不该进二进制」） |

### 5.3 团队内的自我纠错（比测试条数更有说服力）

| 原来以为 | 真实 | 谁发现的 |
|---|---|---|
| 交接文档「51 个文件」 | 58 / 473（bootstrap 豁免 + 双词节点） | 主理人重跑 |
| 60 文件 / 460 条 | 58 / 473，差值逐项算平 | 架构师 |
| 12 个文件 import bootstrap | **11 个**（用裸 grep 把注释算成了 import） | 架构师自纠 |
| ④「取最近的 spec 或 decl」 | 结构性必胜 ⇒ spec 分支不可达 | 工程师 |
| PASS ⇒ violations 必为 0 | PASS + 473 条是**正确日常态** | 前端 + 工程师 |
| `dependency_edges` 是 `null` | **`[]`**（实测 dump） | 架构师读码 + 后端实测 |
| 6 个 sentinel | 8 个，其中 **5 个零测试引用** | 架构师 |
| 一条 digest 断言 | 它测的是换行差异，不是分隔符作用 | 工程师自纠 |
| 脚本 `--by-file` 正常 | 返回 0 且退出码 0（参数被当路径） | 架构师抓出 |

**这张表本身就是 P7a 的产出**：每一条都是「文档写了但没人用数据验过」。

---

## 6. 最终结论

### 6.1 判定

**P7a 达成目标（warning 模式）**：
- 守卫实现完整，覆盖 §10.2 的 7 个检查项
- 基线由工具生成、双实现互证、数字可复现
- 判定逻辑能拦住 6 类绕过（同数替换 / 新增文件 / 注释换代码 / 重复 / 依赖边 / 空扫描）
- 11 条变异全部真红，含 2 条反向用例
- 前后端一体，用户可打开 `/governance/core-hygiene` 当场看到 58 文件 / 473 条的分布与增量

### 6.2 遗留问题（如实，不隐瞒）

| # | 问题 | 处置 |
|---|---|---|
| 1 | **P1 的工作量被严重低估**：真实是 473 处 / 58 文件，计划里 P1a 只列了 8 个文件 | **必须带进 P1**：按目录分批时以守卫输出的数字为准，不要按计划估算 |
| 2 | `knowledge/domain` 是子包（25 条），P1f 容易漏 | **必须带进 P1**：已在规格 §10.1 点名 |
| 3 | 依赖边 24 条全在测试里，P1 清零需要迁移测试而非改代码 | **必须带进 P1**：`tests/` 目录规划要在 P1a 就定 |
| 4 | §0.3 曾写「原型输出 60/460」现不可复现 | 已修：标注为「原型 v1 历史版本」，并写明缺陷已修 |
| 5 | `TestP6PulsarEndToEnd` 环境红（半通 Pulsar） | **不在 P7a 范围**，登记为 P6 e2e 硬化待办 |
| 6 | `ErrScanIOFailed` 原 fixture 在 root 下 skip | 已改为不依赖权限位的确定性路线（语法错误文件在非 Core 目录） |
| 7 | 前端无测试框架，六态判定靠实机截图 | 未来引入 vitest 时可给 `decideVerdict`（纯函数）补单测；本阶段不扩大范围 |
| 8 | `external/remote` 制品加载路径不经 Go import，守卫不覆盖 | 已知盲区，规格 §10.6 已声明 |
| 9 | `TASKS.md` 里的「P7」是旧编号（Production Optimization Plane），与本阶段 P7a **同名不同物** | 不改旧编号（会造成历史断裂），但后续引用必须写「P7a（Core 卫生守卫）」以避免混淆 |

### 6.3 下一步

按执行主序：**P1a**（`internal/adapter/` 顶层去产品化）。

进入 P1a 前必须先做的事：
1. 用守卫输出的**真实数字**重估 P1 工作量（473 处、58 文件，而非计划的 8 文件）
2. 每个 P1 批次的验收必须包含：**守卫违规数下降 + 基线 shrink-only 更新在同 commit**
3. `dependency_edges` 的 24 条测试边要在 P1a 就规划迁移路径

---

## 附：本轮过程事实（供追溯）

- codex 第 1 轮因网络重连中断（30 分钟），第 2 轮成功；两轮合计采纳 4 条纠正
- 团队成员因 **402 余额不足**中断一次（架构师 / 两名工程师），收尾工作由主理人完成
- 前端验证残留（`web/mock-preview.html`、`web/src/mockPreview.tsx`、`web/p7a-replay/`）已在提交前清除
- 证据截图归档于 `docs/acceptance/p7a-evidence/`，来源分级见该目录 `PROVENANCE.md`
- QA 独立验证原文：`docs/acceptance/p7a-evidence/qa-verification-report.md`
