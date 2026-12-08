# P 阶段 · 阶段报告 01：P7b-impl（Core 产品名静态守卫 fail 模式）

> 报告编号：P-01（阶段 P 的第 1 份按 `phase-<N>-stage-report-<kk>` 命名的阶段报告；
> 上一份 P7a 报告为 `docs/acceptance/phase-p-p7a-report.md`）
> 时间：2026-12-08　分支：`feat/p7b-fail-mode`
> 依据：`plan.md §1` / `docs/architecture/platform-positioning.md` §10.1 §10.2 /
> **`docs/governance/p7b-design.md`（PR #241，唯一施工依据）** /
> `docs/governance/p7b-design-errata.md`（7 条勘误） / `global-development-plan.md` P7b 行
> 施工基线：`main` = `493ebf1`（工作区干净）。
> **代码基线（最后一个改代码的 commit）= `e576cc3`**。实现序列：
> `04f3d3f` → `93f747f` → `515f602` → `1b9e7a6` → `e576cc3`（以上改代码）；
> `630c788` / `82d0303` / `25b156b` 及之后如有，均为**纯文档 commit**，不改任何代码。
> 用 `git show e576cc3:<path>` 核对代码状态；不要按分支 HEAD 找代码，HEAD 会随文档 commit 前进。
> **PR：https://github.com/oabao/AutoTune/pull/244** —— **已按主理人 2026-12-08 指示由我自行合入**
> （`gh pr merge 244 --merge`，与仓库既有 `Merge pull request #NNN …` 历史一致），
> **merge commit `24dd8f59d5fafdc52c7b752773e0b411c887cb72`**，main 已 `pull --ff-only` 同步。
> 合入后即刻复跑守卫：`文件 476  违规 0  依赖边 0` / `status=PASS`。
> 结论：**codex 第二轮判定返工，7 条「必须改」已由主理人逐条复核 + 实测闭环；
> 第三轮因 codex 额度耗尽未产出结论（§5.4，不冒充已通过）**。
> 代码基线 commit：**`e576cc37cd13f74298a205fb7aa1e23d6a7c74d5`**（其后仅纯文档 commit；
> 合入前的 `ce7dcc9` 亦为纯文档 commit）。
> ⚠️ 阶段状态：P7b-impl 任务层已 ✅（#244 合入）；**阶段 P 整体仍不标 ACCEPTED**——
> 阶段 P 尚有 P2–P6 未开始，按 ROADMAP 串行推进。
> 本报告区分「单元测试通过」与「生产链路已接线」，未完成项一律写「未解，转 XX」。

---

## 1. 平台定位

引 `plan.md §1`、`platform-positioning.md §1`：

> **RSI 是面向任意程序的通用自进化平台。** Pulsar 和 StarRocks 只是首批兼容性验证对象，
> **不是平台抽象边界**。**Core 不包含任何具体产品知识**；新增程序只能实现或注册既有通用能力。

§10.2 要求「静态检查守卫（代码级，不是文本 grep）」。P7a 用 warning + 基线让存量可见且不阻断；
P1a–P1f 把违规与禁止依赖边清零后，P7b 的使命是**把额度机制整个拆掉**：

> 不再问「相对基线有没有新增」，只问「**现在是不是绝对零**」。
> 任何一条违规、任何一条禁止依赖边 ⇒ FAIL；任何信息不足 ⇒ 无法判定，**绝不 PASS**。

这一步同时是最危险的一步：拆掉基线会连带拆掉「基线里那个数」曾经提供的所有间接证据，
如果替代判据没接上，守卫会从「有额度的弱守卫」退化成「什么都不查的绿灯」。
三条硬约束（不许变松 / 不许只删基线 / 数字带 base）全部由此而来。

---

## 2. 需求

| # | 需求 | 不做会怎样（失败场景） |
|---|---|---|
| R1 | 判定改成**绝对零**：`Violations` 或 `DependencyEdges.Current` 任一非零 ⇒ FAIL | 继续承认存量额度 ⇒ 「删旧增新」等量绕过，P1 清零成果可被悄悄吞回去 |
| R2 | **删除基线文件与整套机制**（`baseline.go` / `baseline_update_test.go` / 2 sentinel / 字段 / 环境变量 / 前端 `BaselineCard`） | 留着「可以 regenerate」的入口 ⇒ 审批环节被绕过，守卫退化成可重置的计数器 |
| R3 | **信息不足一律 ERROR**：0 文件 / 缺目录 / 空壳目录 / 解析失败 / 口径不符 / 依赖图失败 | 空扫描 = 零违规 ⇒ 传错 root 或删目录就「完美通过」，最致命的假绿 |
| R4 | **扫描口径按目录身份钉死**，不按文件总数 | 从 `checkedPackages` 删掉 `internal/worker` ⇒ 29 个文件永不进扫描，绝对零必然通过；总数比较挡不住等量替换 |
| R5 | 五层防护：运行期常量比对 + 逐目录非空；测试层字面量清单 / 递归活性 / 词表活性 | digest 不覆盖词表；「删一个产品词」无人发现 |
| R6 | CLI 删 `NO-BASELINE` 特判，FAIL 退出码 `0 → 3`，四码契约可透传 | CLI 报绿而门禁 `tests/core_hygiene_test.go` 报红 ⇒ 两套结论，谁也不信 `go run` 还会把 3 塌成 1 |
| R7 | 前端六态→四态、`BaselineCard`→`ScopeCard`、页面清除「基线/差值/regenerate」 | 后端字段变了前端没消费 ⇒ 用户看到的是旧世界的「差值」假证据 |
| R8 | 任何显示为 0 的地方必须能回答「真 0 还是没跑」 | `ERROR` 态 `dependency_edges=[]` 与「扫出 0 条」数据层同形；拿 0 去算差值会造出可汇报的假债务 |
| R9 | 前端对**后端契约违约**保持 fail closed，不得兼容成绿 | `PASS + 违规明细非空` 会显示绿色通过，是已有判据变松 |
| R10 | 正式入口缺失时脚本不得回退到原型 | 原型不查依赖边、成功统计即退出 0 ⇒ fail 契约在脚本层被绕开 |

---

## 3. 真实实现方案（逐 PR / 逐提交）

### 3.1 `04f3d3f`（17 文件，+1331 / −1785）—— 主体施工

| 层 | 改动 | 为什么 |
|---|---|---|
| 判定 | `check.go` 判定链重写为 ① `FilesScanned==0` ② `MissingDirs` ③ `ParseFailures` ④a `CoreDirDigest != cfg.Digest` ④b `EmptyCoreDirs` ⑤ `scanDeps` 错误 ⑥ `len(Violations)>0 \|\| len(curEdges)>0 ⇒ FAIL` | 六条 sentinel 全部 ERROR；把「相对基线」的多重集比较整段删除，不给存量留任何额度 |
| 基线 | 删 `baseline.go`（131 行）、`baseline_update_test.go`（122 行）、`docs/governance/core-hygiene-baseline.json`、2 个基线 sentinel、10 项字段、代码层 5 处 `RSI_COREHYGIENE_UPDATE` | 见 R2。存档设计文档按规格 §5 Q5 不改，由 §0 声明失效（勘误 E6） |
| 口径 | `naming.go` 加 `pinnedCoreDirDigest = "9917e827358cac4f"` + 导出 `CheckedDirs()`；`scan.go` 增 `EmptyCoreDirs` / `FilesByDir`；`scanConfig.Digest` 注入 | 常量是**字面量、不随 cfg 走**，所以「改清单 + 同步改常量」必然出现在同一个 diff 里；fixture 自算 digest 才能测 `checkWith`，而生产强度不变。解决规格 §4 Q3 与约 30 个 fixture 的冲突 |
| CLI | `exitFail=3`、`0 PASS / 3 FAIL / 1 无法判定 / 2 用法`；删 `statusNoBaseline` / `verdictLabel` / `noBaseline` | 见 R6 |
| 脚本 | `scripts/core-product-names.sh` 由 `go run` 改为 build 到 `mktemp -d` 后直接执行、`code=$?; exit "$code"` | `go run` 把任何非 0 塌成 1，FAIL(3) 与「无法判定」(1) 同形 |
| HTTP | `statusToHTTP` / `enforceErrorStatus` **未改**；PASS/FAIL 仍 200、ERROR 仍 500 | 契约不需变；`newReport` 初始化全部 slice，ERROR 态序列化 `current: []` 而非 `null` |
| 前端 | `CoreHygienePage.tsx` 1562→约 1091 行；四态 `PASS\|FAIL\|INVALID\|UNKNOWN`；`ScopeCard` 显示 11 个登记目录逐目录文件数 | 见 R7/R8 |
| 测试 | `check_test.go` 新增 `TestInsufficientEvidenceNeverPasses`（7 子例）/ `TestZeroModeConstructionCrossCheck`（7 步）/ `TestPinnedScopeMatchesRuntimeConfig` / `TestScannerRecursesIntoSubdirs` / `TestProductTokensAreActuallyUsed` / 6 个 `NeverPasses`；MN04/05/06/11/13/14/10/18 改为对 `ViolationTotal`/`Violations`/`Current`/`Status` 断言 | 规格 §6 要求「删基线依赖的判据必须迁移，不许跳过」；MN04/MN11/MN13 是「保留测试意图、改断言风格」，不是删用例 |

### 3.2 `93f747f`（3 文件，+71 / −6）—— QA 反馈收口

- `check_test.go` 新增 `TestScanIOFailureNeverPasses` + `fixtureScanIOFailure`：QA 变异 X 实测
  「删掉 `scanErr != nil` 分支后四包全绿」（判据仍 ERROR，但原因从「扫描失败」降级成「0 个 .go 文件」）。
  用真实 `000` 权限子目录造 `WalkDir` 失败，断言 `ErrScanIOFailed` + 文案「扫描失败：遍历」，
  且不得混入 ①/⑤ 文案。夹具自检失败直接 `t.Fatalf`，**绝不 `t.Skip`**。
- `cmd/corehygiene/main_test.go` 的 `cliBinary` 把 `t.Skipf` 改 `t.Fatalf`：找不到 go / 构建不出二进制时
  退出码契约就是没被验证，skip 会让 `go test` 仍报 `ok`。
- `CoreHygienePage.tsx` ERROR 态「违规明细」标题从「0 条」改成「判定未完成 —— 明细不可用（不是 0 条）」。

### 3.3 返工中（codex 第二轮「必须改」7 条）

| # | 项 | 归属 |
|---|---|---|
| 1 | 恢复前端 `violationListCount` 兜底，检查 `violation_total === violations.length`，补前端函数级测试 | 前端返工 |
| 2 | `normalizeReport` 严格验型（`errors` 完整字符串数组、`violations` 数组、非负安全整数），非法不得默认为零 | 前端返工 |
| 3 | INVALID 的 KPI 显示「—」；依赖边改称「结果不可用」；Scope 不凭 digest 推断判定状态 | 前端返工 |
| 4 | 脚本正式入口缺失 ⇒ `exit 1`，删 prototype 回退；补脚本级四码测试 | 后端返工 |
| 5 | 补生产 `defaultConfig().Tokens` 接线测试（经公开 `Check()`），并做负向变异 | 后端返工 |
| 6 | 规格勘误：§6 汇总 7/11、漏列判据、Q3 矛盾、§7 `=== RUN` 口径、笔误 | `p7b-design-errata.md`（已完成） |
| 7 | 同步报告 / 交接 / 计划，保持「进行中／评审阻塞」直到修复完成 | 本报告 + 计划 + HANDOFF（已完成） |

### 3.4 逐项标记 23 节点（制度要求）

本任务只改**治理守卫**（`internal/governance/corehygiene` + `cmd/rsi-web` 路由 + `web/` 面板），
不触碰 `docs/design/evolution-core-flow-design.md` 的 23 节点流水线。
逐项标记如下（「未改动」= 本 PR diff 中该节点相关代码零改动，非「已验证」）：

| # | 节点 | 标记 | # | 节点 | 标记 |
|---|---|---|---|---|---|
| 1 | 登记程序或运行制品 | 未改动 | 13 | 验证部署或激活能力 | 未改动 |
| 2 | 登记环境与资源策略 | 未改动 | 14 | 验证启动或执行入口 | 未改动 |
| 3 | 绑定 Agent/Worker/Sandbox | 未改动 | 15 | 验证就绪或可执行性 | 未改动 |
| 4 | 填写并校验外部依赖信息 | 未改动 | 16 | 验证参数或配置实际生效 | 未改动 |
| 5 | 建立隔离工作区和任务上下文 | 未改动 | 17 | 验证测试能力 | 未改动 |
| 6 | 发现构建或制品获取能力 | 未改动 | 18 | 验证正确性契约 | 未改动 |
| 7 | 发现生命周期或执行入口 | 未改动 | 19 | 依赖能力摸底和稳定工作点 | 未改动 |
| 8 | 发现参数/配置/变更能力 | 未改动 | 20 | 验证回滚、恢复和清理 | 未改动 |
| 9 | 发现外部依赖、拓扑和数据流 | 未改动 | 21 | 校验版本 Hash | 未改动 |
| 10 | 发现测试/Benchmark/正确性能力 | 未改动 | 22 | 人工确认并冻结契约 | 未改动 |
| 11 | 发现回滚、恢复和清理能力 | 未改动 | 23 | 采集并确认基线 | 未改动（**本任务删除的是 Core 卫生守卫自己的基线文件，不是节点 23 的运行期实验基线**） |
| 12 | 验证构建或制品可用性 | 未改动 | 24 | 进入程序进化控制入口 | 未改动（表内第 24 行，非 23 节点口径） |

> 口径消歧：HANDOFF §7 要求「逐项标记 23 节点」，指的是上面这份执行层节点表；
> P7b 的「基线」是静态守卫的违规存量快照，与节点 23 的「实验基线」同名不同物。

### 3.5 逐条标记 §7.1（9 条）/ §7.2（6 条）（制度要求）

出自 `docs/design/evolution-core-flow-design.md`：
§7.1「实验有效（9 条全部满足）」、§7.2「结果可信（6 条）」。本任务不改评价引擎，
**9 条 / 6 条全部标记为「未改动，不适用」**，逐条如下：

| §7.1 | 标记 | §7.2 | 标记 |
|---|---|---|---|
| 1 契约/候选/环境/数据集 Hash 一致 | 未改动，不适用 | 1 重复次数 ≥ MinRepeats | 未改动，不适用 |
| 2 环境快照已记录、与基线同构 | 未改动，不适用 | 2 交错运行 A/B/A/B | 未改动，不适用 |
| 3 资源预检通过 | 未改动，不适用 | 3 BCa Bootstrap 置信区间 | 未改动，不适用 |
| 4 对账通过（有依赖时） | 未改动，不适用 | 4 环境漂移检测 | 未改动，不适用 |
| 5 正确性验证通过 | 未改动，不适用 | 5 多重比较校正 BH q=0.05 | 未改动，不适用 |
| 6 有效吞吐达目标工作点 | 未改动，不适用 | 6 相对当前最优显著 且 相对原始基线不退化 | 未改动，不适用 |
| 7 采集到完整指标 | 未改动，不适用 | | |
| 8 回滚成功且状态核对通过 | 未改动，不适用 | | |
| 9 无 INFRASTRUCTURE_INVALID / DEPENDENCY_SATURATED | 未改动，不适用 | | |

> 区分「单元测试通过」与「生产链路已接线」：本任务的**生产链路**是
> `scripts/core-product-names.sh → 编译后的 corehygiene 二进制 → Check(defaultConfig()) →
> tests/core_hygiene_test.go → GET /api/v1/governance/core-hygiene → CoreHygienePage`。
> 单元测试（fixture 走 `checkWith`）只证明判定函数如我所写；生产接线由 CLI 实跑、
> HTTP 响应体 dump、门禁测试与浏览器实拍共同证明，二者不可互相替代。

---

## 4. 测试报告

> 以下为 `93f747f` 的实测；**返工后的最终数字见本节末尾「返工补测」**（待补）。
> 全部命令 `CGO_ENABLED=0`，Go 路径 `/Users/zmb/rsi-toolchain/go/bin/go`，
> 所有 `go test` 带 `-count=1`（QA 实测缓存假绿：`cmd/corehygiene` 的 TestMain 运行期
> `go build`，变异后首次 `go test` 返回 `ok (cached)` + 旧 `--- PASS`）。

### 4.1 静态与构建

```bash
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./...                # exit 0
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go vet ./internal/governance/corehygiene/... ./cmd/rsi-web   # 无输出
/Users/zmb/rsi-toolchain/go/bin/gofmt -l internal/governance/corehygiene cmd/rsi-web   # 空
```

### 4.2 各包测试（`=== RUN` / `--- PASS` / `--- FAIL` / `--- SKIP` 计数）

| 包 / 命令 | RUN | PASS | FAIL | SKIP |
|---|---|---|---|---|
| `go test ./internal/governance/corehygiene/... -count=1 -v` | 75 | 75 | 0 | 0 |
| `go test ./internal/governance/corehygiene -count=1 -v -run '^(13 个点名测试)$'` | 22 | 22 | 0 | 0 |
| `go test ./cmd/rsi-web -run 'TestCoreHygiene\|TestDumpHygiene' -count=1 -v` | 13 | 12 | 0 | 1 |
| `go test ./tests -run '^TestNoProductNamesInCoreHygiene$' -count=1 -v` | 1 | 1 | 0 | 0 |

- 13 个顶层点名测试的 **顶层 `--- PASS` = 13**，`=== RUN` = 22（13 顶层 + 7 子例 + 2 子例）。
  规格 §7 写「`=== RUN` 必须等于 13」是错的，见勘误 E4。
- `go test ./internal/governance/corehygiene -list . | grep -c '^Test'` = **45**
  （QA 上轮 44，本轮追加 `TestScanIOFailureNeverPasses` +1）。
- `cmd/rsi-web` 的 1 条 SKIP 是 `TestDumpHygieneResponseBodies`（需 `RSI_COREHYGIENE_DUMP` 环境变量）。
  V13 由**默认运行**的 `TestCoreHygieneResponseShapeDefault` 守住，已实测变红，不构成绕过。
- **未纳入本批**：`go test ./tests` 全量会跑 `TestP6PulsarEndToEnd`（`tests/p6_pulsar_e2e_test.go:72`，
  313s，需真实 Pulsar localhost:6650）。已确认它不 import corehygiene，属既有的、与本任务无关的
  环境依赖红，**如实报告、未改动、未跳过**。

### 4.3 守卫与脚本实跑（生产链路）

```bash
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run ./internal/governance/corehygiene/cmd/corehygiene
# 文件 476  违规 0  依赖边 0
# status=PASS  违规 0  依赖边 0
# 口径指纹 9917e827358cac4f（钉死 9917e827358cac4f）
```

脚本退出码三段式（临时在 `internal/model` 造一个含产品名的探针，取证后立即删除）：

| 状态 | 命令 | 输出 | exit |
|---|---|---|---|
| 干净 | `bash scripts/core-product-names.sh` | `status=PASS 违规 0 依赖边 0` | 0 |
| 加违规 | 同上（探针存在） | `文件 477 / status=FAIL 违规 1 依赖边 0` | **3** |
| 还原 | 同上 | `status=PASS` | 0 |

按 `--root` 传 `t.TempDir` 式 fixture 的四码也实测：`clean=0 / fail=3 / broken(缺目录)=1 /
--nope=2 / --root /nonexistent=2`。

### 4.4 QA 变异 V1–V14（独立 worktree `/tmp/p7b-mut`，detach `04f3d3f`，`-count=1`）

| # | 变异 | 结论 |
|---|---|---|
| V1–V6 | 分别删 ①②③④⑤ ④b 六条 ERROR 守卫 | 全部有对应 `NeverPasses` 测试变红 |
| V7 | 删 `internal/worker` + 同步改常量 | 仅 `TestPinnedScopeMatchesRuntimeConfig` 红；生产实跑 `文件 447 / status=PASS / 指纹 4eb7cb69c5a35a38`，**CLI 与门禁全绿** ⇒ 层 3 是唯一防线 |
| V8 | `WalkDir` → `ReadDir` | 仅 `TestScannerRecursesIntoSubdirs` 红；生产实跑仍 `文件 476 / status=PASS`（当前 10 个 Core 目录子目录 `.go` 全为 0）⇒ 层 4 是未来防线 |
| V9 | 词表删 `"pulsar"` | `TestPinnedScopeMatchesRuntimeConfig` 红（词表身份），`TestScannerRecursesIntoSubdirs` 绿；生产实跑仍 `status=PASS` ⇒ 层 5 当下唯一防线 |
| V10 | 整条 FAIL 条件换成 `FilesScanned>0` | `TestZeroModeConstructionCrossCheck` 红 |
| V11 | 口径门搬到 `scanDeps` 之后 | `TestCoreHygieneScopeGatePrecedesDepScan` 红 |
| V12 | 删 `enforceErrorStatus` 调用 | `TestCoreHygieneErrorsForceErrorStatus` 红（期望 500 实得 200） |
| V13 | `EdgeReport{Current: []Edge{}}` → `EdgeReport{}` | `TestCoreHygieneResponseShapeDefault/ERROR` 红（`[]` 变 `null`） |
| V14 | `os.Exit(exitFail)` → `os.Exit(exitOK)` | `TestCLIPassFailRoundTrip` 红（FAIL 必须 exit 3，实得 0） |

**对照变异（最有价值的证据形态）**：V7 在「常量同步改」下旧写法全绿、新写法红 ⇒
证明的不是「断言偏弱」，而是**该 bug 在旧写法下 100% 不可见**。

**QA 实测的假绿入口与缺口**：
1. 缓存假绿（见 4.1 注，必须 `-count=1`）。
2. 变异 X：删 `scanErr` 分支四包全绿 ⇒ `93f747f` 已补 `TestScanIOFailureNeverPasses`，
   主理人在 `/tmp/p7b-mut2`（detach `93f747f`）重跑变异 X：
   ```
   --- FAIL: TestScanIOFailureNeverPasses (0.00s)
       期望 ErrScanIOFailed（scan() 自身失败），实得 err=corehygiene: 扫描到 0 个 .go 文件，结论无效（status=ERROR）
   ```
   还原后 `ok`。
3. `main_test.go` 的 `t.Skipf` ⇒ `93f747f` 改 `t.Fatalf`（构建不出二进制时必须红，不许静默绿）。
4. QA 报「有测试无变异」4 条：`statusToHTTP` / CLI exit 1、2 / ①②优先级 / 仓库门禁本身。
   **未解，转返工补测**（见 4.6）。
5. QA 报层 4/层 5 在真实仓库零可观测（见 V8/V9），规格 §4 Q3 的「五层当下都在防」属过度声明 ⇒ 勘误 E2。

### 4.5 UI 取证（浏览器实际打开）

本机**有** Chrome：`/Users/zmb/Library/Caches/ms-playwright/chromium-1234/chrome-mac-arm64/
Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing`，
`--version` = **Google Chrome for Testing 151.0.7922.34**（另有 Chromium 131.0.6778.33）。
此前误判「本机无 Chrome」是因为只查了 `/Applications`，已在报告中更正。

取证脚本 `/tmp/pw/shot-chrome.mjs` 用 `chromium.launch({ executablePath: CHROME, headless: false })`
（**有头真实窗口**），固定 viewport 1560×1400，注入 `localStorage['rsi.auth']` 登录态，
每态截图 + `document.body.innerText` 落盘，并硬断言页面不含「基线 / 差值 / regenerate」。

| 态 | 造法 | 截图 | 关键文本 | 禁用词 |
|---|---|---|---|---|
| PASS | 真实后端干净仓库 | `/tmp/chrome-pass.png` | `通过：Core 目录零产品名（0 条违规 · 0 条依赖边）`、`扫描文件 476`、`登记目录 11` | none |
| FAIL | 临时在 `internal/model` 造 `var zzProbeStarrocks = 1` | `/tmp/chrome-fail.png` | `不通过：1 条违规`、`当前违规 1 / 依赖边 0`、逐目录 `internal/worker → 29` 等 11 行 | none |
| UNKNOWN/ERROR | 临时造语法错误 `.go` ⇒ `ErrParseFailed` | `/tmp/chrome-error.png` | `无法判定（不是通过）`、违规与依赖边显示 `—` + `判定未完成 —— 计数不可用`、明细标题 `判定未完成 —— 明细不可用（不是 0 条）`、依赖边 `未扫描 —— 不能把空列表当作零依赖边` | none |
| INVALID | 真实 Chrome 中仅拦截 `**/api/v1/governance/core-hygiene**` 响应，把真实 FAIL 体的 `status` 改为 `PASS`（其余请求走真实后端） | `/tmp/chrome-invalid.png` | `无效：后端契约违约（违规 1 条 · 依赖边 0 条）`、`不要在前端加兼容逻辑把它「修绿」` | none |

> **环境偏差（必须如实写）**：规格 §9-7 写「本地 Chrome 实际打开」，本机没有常规
> `/Applications/Google Chrome.app`，实际用的是 **Playwright 缓存内的 Chrome for Testing 151
> 有头实例**。它是完整 Chrome 构建而非 headless shell，但仍与「用户桌面上的 Chrome」不同；
> 截图为 Playwright `page.screenshot` 产物。`INVALID` 态因真实后端按设计产不出，用路由拦截构造，
> 已在表中标明，不冒充真实后端响应。**返工后四态需重拍**（见 4.6）。

### 4.6 返工补测（HEAD `e576cc3`，全部主理人 / QA 独立实跑）

| 项 | 命令 | 结果 |
|---|---|---|
| 后端全包 | `CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/governance/corehygiene/... -count=1 -v` | **76 RUN / 76 PASS / 0 FAIL / 0 SKIP**；两包 `ok` |
| HTTP 契约 | `CGO_ENABLED=0 … go test ./cmd/rsi-web -run 'TestCoreHygiene\|TestDumpHygiene' -count=1 -v` | 13 RUN / 12 PASS / 0 FAIL / 1 SKIP |
| 仓库门禁 | `CGO_ENABLED=0 … go test ./tests -run '^TestNoProductNamesInCoreHygiene$' -count=1 -v` | 1 RUN / 1 PASS |
| 前端构建 | `cd web && npm run build` | exit 0，`✓ built in 4.80s` |
| 前端函数测试 | `cd web && npm run test:core-hygiene-verdict` | **`[SUMMARY] RUN=29 PASS=29 FAIL=0`** |
| 脚本四码测试 | `bash scripts/core-product-names.test.sh` | **`[SUMMARY] RUN=6 PASS=6 FAIL=0`**（0/3/1/2 + 入口缺失 exit 1） |
| 构建 / 静态 | `go build ./...` / `go vet ./internal/governance/corehygiene/... ./cmd/rsi-web` / `gofmt -l` | exit 0 / 无输出 / 空 |

**补充变异（QA，独立 worktree `/tmp/p7b-mut3` @ `93f747f`，全部 `-count=1`）**

| # | 变异 | 结果 |
|---|---|---|
| V10a | 只删 `len(res.Violations) > 0 \|\|` | `check_test.go:1812 步 2：期望 FAIL + 恰 1 条违规，实得 PASS + 1`；`--- FAIL: TestZeroModeConstructionCrossCheck` |
| V10b | 只删 `\|\| len(curEdges) > 0` | `check_test.go:1830 步 4：期望 FAIL + 恰 1 条边 + 0 违规，实得 PASS + 1 边 + 0 违规`；`--- FAIL: TestZeroModeConstructionCrossCheck` |
| V15 | 只改 `defaultConfig().Tokens = ["starrocks"]`，包级词表与测试全不动 | `93f747f` 上四包**全绿**；生产有 pulsar 违规仍 `status=PASS` / exit 0（对照还原后 `status=FAIL` / exit 3）⇒ **接线漏检实证** |
| 脚本回退 | `CLI_DIR` 指向不存在路径 | 有违规时原型输出「1 个含产品名」仍 `exit 0`，且**不打 `status=` 行** ⇒ 两种验收读法同时失效 |
| V15 闭环 | 在 `1b9e7a6` 上重放同一变异（主理人独立 worktree `/tmp/p7b-wire-check`） | `--- FAIL: TestProductionConfigWiresBothProductTokens` / `违规总数期望 2，实得 1`；还原后 `ok` |
| 变异 X 重放 | 删 `scanErr` 分支 | `--- FAIL: TestScanIOFailureNeverPasses`（`93f747f` 已闭合） |

**前端变异（QA，`515f602`，独立 worktree `/tmp/p7b-fe-mut`）**：M1 删汇总/明细比对 ⇒ 用例 1 红
（`'PASS' !== 'INVALID'`）；M2 `countsTrusted` 加回 INVALID ⇒ 用例 7 红；M3 `errors` 换宽松兜底 ⇒
用例 8 三格红；**M4a 判定侧 `isCount` 换 `Number.isFinite` ⇒ 用例 3 红、用例 8 不红；
M4b 归一化侧 `asCount` 换 `Number.isFinite` ⇒ 用例 8 三格红、用例 3 不红** ⇒
两层校验器**各自独立承重**，不许合并（已在源码与测试注释中写明）。

**主理人变异（`e576cc3`）**：`kpiCounts.violations` 改回裸 `input.violationTotal` ⇒
`[FAIL] 11` / `[FAIL] 13`，`[SUMMARY] RUN=29 PASS=27 FAIL=2`；还原后 29/29。
⇒ QA 上轮报的「页面 3 条『—』只有静态证据」已闭合。

**返工后 UI 四态重拍**（真实 Chrome for Testing 151 有头，四张截图 `bannedHits=none`）：

| 态 | 关键变化 |
|---|---|
| PASS | `当前违规 0 / 依赖边 0 / 扫描文件 476 / 登记目录 11`，ScopeCard 11 行逐目录文件数 |
| FAIL | 照实显示 `当前违规 1 / 依赖边 0`；计数可信（PASS/FAIL 才有数） |
| UNKNOWN(ERROR) | `当前违规 —` / `依赖边 —`；脚注「判定未完成 —— 计数不可用」「未取得可信扫描结果 —— 空列表不能当作零依赖边」；明细标题「判定未完成 —— 明细不可用（不是 0 条）」 |
| INVALID | `当前违规 —` / `依赖边 —`，脚注**「后端状态与数字矛盾，计数不可信」**；矛盾数字只保留在红色告警条里（违规 1 条 / 依赖边 0 条） |

> `web/dist` 在 `.gitignore:47`（`/web/dist/`），**不入库**。规格 §9-7 的「重建 dist」在本仓库
> 只能指本地构建产物；CI / 部署必须自行 `npm run build`。主仓实测 `dist/assets/CoreHygienePage-*.js`
> 中「基线 / 差值 / regenerate」均为 0 命中；另有 2 处「基线」落在 `OverviewPage` / `TaskWorkspace`
> 两个无关 chunk，不属于本页范围。

---

## 5. codex 评审原文摘录

### 5.1 第一轮（规格阶段，15 条「照规格做会做漏」）

13 条转成工作项并已确认落地；2 条判为规格勘误（13 个顶层测试名 ≠ `=== RUN` 计数；
V7/V8/V9 的「旧代码全绿」必须实测报告、不能预设）。

### 5.2 第二轮（对 `93f747f` 的只读独立评审，2026-12-08）

评审命令（唯一可用通道）：

```bash
HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 \
  timeout 900 /opt/homebrew/bin/codex exec --skip-git-repo-check \
  -C /Users/zmb/study/RSIPlateform \
  --dangerously-bypass-approvals-and-sandbox "$(cat /tmp/p7b-codex-r2.md)"
```

**结论原文（唯一结论，非选项）**：

> **唯一结论：P7b-impl 需要返工，当前不可合入。** 后端主链已实现，但前端确实删除了一道已有防线，能把"违规明细非空"的矛盾响应显示成绿色；脚本还保留正式入口缺失时退出 0 的回退通道。
>
> 评审对象为 `93f747fb6b685ae2e7a1a5fe469c8def81224413`，目录 `/Users/zmb/study/RSIPlateform`。本轮只读取文件和 Git 历史，**没有修改文件，也没有运行会创建文件的测试、构建或变异**。因此以下是源码复核结论，不冒充独立测试通过。评审期间开发计划被外部修改，代码 HEAD 未变；计划工作树与提交视图分别说明。

**第 1 项判定依据原文**：

> 最关键的回归在 `CoreHygienePage.tsx:305`：新版只查汇总数字和依赖边，不再查违规明细长度。调用处 `:563` 也已删除 `violationListCount`。…… 因此，在完整合法 PASS 报告上仅把 `violations` 改成一条合法违规、保持 `violation_total=0`：旧版不会显示绿色"零违规"；新版会显示绿色 PASS，同时下方列出违规。**这是已有判据实际变松，直接违反第一条硬约束。** 后端正常路径不会产生这种响应，不能成为删除前端防御断言的理由。

**§6 逐行核对原文**：

> 先纠正数字：**表内实际是 7 行更强、11 行不变，不是 8／10。** …… 输出 `rows=18 stronger=7 same=11`。…… **表内没有发现其所列保护对象变松；但表遗漏了第 1 项揭示的前端明细兜底退化，所以不能据此宣布"所有判据零放松"。** 不能为了得到预设的 8／10，凭空把一行改判更强。

**五层结论原文**：

> **4．五层口径：均有落点，但"全部独立互保已证明"不成立** …… 只把生产 `defaultConfig.Tokens` 改成仅含 `starrocks`，保留包级词表不动，层 3、层 5 都看不见这项接线缺陷。这是源码推导的漏检路径，本轮没有声称实跑"四包全绿"。
> …… V1–V14 全红不能自动推出"删掉任意一层，其他层还能兜住"。不同层保护不同缺陷。

**分层结项原文**：

> 本任务分层结项应写：**后端核心判定已实现但脚本入口尚有缺口；前端未完成，存在假绿回归；契约已变更，类型已同步但防御校验未闭合；验收未全部满足，不得 ACCEPTED。**

**可直接引用的结论原文（§9）**：

> 本次对 93f747f 的只读评审结论为返工，暂不可合入。后端绝对零判定及 MN08 替代断言已落地，正式 CLI 已正确使用非零失败码。但前端丢失明细数量兜底，存在矛盾响应显示绿色的回归；非法响应和无效态计数仍有漏洞，脚本仍可回退到退出零的原型。五层测试未完整覆盖生产词表接线，规格强弱汇总也与逐行结果不符。完成修复、规格勘误及无缓存变异和浏览器验收前，不得标记 ACCEPTED。

### 5.3 主理人逐条复核（不采信引用行号，全部自己 grep）

| codex 引用 | 我的复核 | 结论 |
|---|---|---|
| `CoreHygienePage.tsx:305/563` 删 `violationListCount` | `git grep -n 'violationListCount\|const existing = Math.max' 493ebf1 -- web/src/pages/governance/CoreHygienePage.tsx` → `:302 / :367 / :722` 三处命中；新版 `decideVerdict` 只查两个汇总字段 | **成立** |
| §6 `rows=18 stronger=7 same=11` | 用 codex 给的 awk 原命令重跑 → 同值；规格 `:508` 确写 8/10 | **成立** |
| `scripts/core-product-names.sh:53` 回退原型 | `cat -n` 见 :53 `echo "[prototype mode]…"`、:55 `exec "$GO" run ./scripts/prototype/corescan` | **成立** |
| 「删除 10 个 Report 字段」口径不清 | `git show 493ebf1:…/check.go` 顶层 `Report` 20 字段、`EdgeReport` 3 字段；新版 14 / 1 | **成立**（勘误 E5） |
| §7 `=== RUN` 必须等于 13 | 实测 22（含 7+2 子例），顶层 `--- PASS` 13 | **成立**（勘误 E4） |
| 规格 §291「层 1（常量不随之变）⇒ 仍红」 | 常量是字面量，同步改后必然相等；QA V7 对照变异实测生产 `status=PASS` | **成立**（勘误 E2） |

> **层次声明**：codex 第二轮是**只读源码复核**，它没有重跑 build / vet / Go 测试 / 浏览器 / 变异。
> 本报告的测试数字来自主理人与 QA 的独立实跑，不能写成 codex 的复验结果。

### 5.4 第三轮：未完成，**不得写成已通过**

第三轮评审命令已按唯一可用通道发起（`/tmp/p7b-codex-r3.md`，含 7 条返工项逐条核对、
最终提交序列、全部实测数字与变异证据），但 **codex 账户额度耗尽，未产出结论**：

```
ERROR: You've hit your usage limit. Upgrade to Pro ... or try again at 9:11 PM.
tokens used: 100,391
```

`/tmp/p7b-codex-r3.out` 末尾停在工具调用阶段，**没有最终判定原文**。
它在耗尽前跑出的片段只复核了几个静态数字（`rows=18 stronger=7 same=11`、
`a60f784` 代码层 5 处 `RSI_COREHYGIENE_UPDATE`、当前全量 25 处、顶层测试数），
**不构成对返工闭环的评审**。

⇒ **诚实标注**：本报告对「7 条必须改已闭合」的判断，依据是主理人逐条 grep 复核 +
QA / 主理人的独立实跑与变异（§4.6、§5.3），**不是** codex 第三轮的复验结论。
第三轮**未解，转额度恢复后的补评**；在此之前：
- 计划状态保持 🟡 进行中（PR 待主理人合入），**不标 ACCEPTED**；
- 若补评提出新的「必须改」，按 AGENTS.md 反馈回路回到对应实现者修复，不许合入后补记。

已完成的 codex 对齐轮次为 **2 轮**（规格阶段第 1 轮、实现阶段第 2 轮），满足任务要求的「两轮以上」。

---

## 6. 最终结论

### 6.0 【P7b-impl 结项】四问（格式按 AGENTS.md）

```
【P7b-impl 结项】
后端：✅ 完成
  - 改动包/文件：internal/governance/corehygiene/{check,scan,naming,deps}.go、
    cmd/corehygiene/main.go + main_test.go、check_test.go、cmd/rsi-web/core_hygiene_routes_test.go、
    tests/core_hygiene_test.go、scripts/core-product-names.sh(+test.sh)。
  - CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./... → exit 0
  - go vet ./internal/governance/corehygiene/... ./cmd/rsi-web → 无输出
  - gofmt -l internal/governance/corehygiene cmd/rsi-web → 空
  - go test ./internal/governance/corehygiene/... -count=1 -v → 76 RUN / 76 PASS / 0 FAIL / 0 SKIP
  - 生产链路已接线：scripts/core-product-names.sh → 编译后二进制 → Check(defaultConfig())
    → tests/core_hygiene_test.go → GET /api/v1/governance/core-hygiene → CoreHygienePage。
    脚本四码 0/3/1/2 与守卫实跑 476/0/0/status=PASS 均已实测（§4.3、§4.6）。

前端：✅ 完成（本任务有前端改动）
  - web/src/pages/governance/CoreHygienePage.tsx 四态改造、BaselineCard→ScopeCard；
    新增纯模块 web/src/pages/governance/coreHygieneVerdict.ts；
    新增可执行测试 web/tests/coreHygieneVerdict.test.ts（29 例）；
    新增 npm script test:core-hygiene-verdict（用已有 esbuild，无新依赖、lock 未动）。
  - cd web && npm run build → exit 0；npm run test:core-hygiene-verdict → RUN=29 PASS=29 FAIL=0。
  - 本地 Chrome for Testing 151 有头实际打开，PASS/FAIL/INVALID/UNKNOWN 四态重拍，
    bannedHits=none（§4.5、§4.6）。web/dist 已重建但不入库（.gitignore:47）。

契约：⚠️ 已变，前端已同步
  - 顶层 Report 20→14：删 8 项（baseline_path / baseline_present /
    baseline_schema_version / baseline_generated_at / baseline_violation_total /
    baseline_edge_total / added / removed），增 2 项（scope_digest_pinned / scope_files_by_dir）。
  - EdgeReport 3→1：删 added / removed；current 保持数组，ERROR 态序列化 [] 而非 null。
  - 两个结构合计删 10 项、增 2 项（勘误 E5 更正「删 10 个 Report 字段」的说法）。
  - 状态语义：PASS = 违规与依赖边绝对零；FAIL = 任一非零；信息不足 ERROR。
    前端新增 INVALID（后端契约违约）与 UNKNOWN，共四态。
  - HTTP：PASS/FAIL 仍 200，ERROR 仍 500，路由 /api/v1/governance/core-hygiene 不变。
  - CLI：删 NO-BASELINE 特判；退出码 0 PASS / 3 FAIL / 1 无法判定 / 2 用法错误。
    scripts/core-product-names.sh 由 go run 改为 build+直接执行以透传 exit 3；
    正式入口缺失由「回退原型 exit 0」改为 exit 1（fail closed）。
  - 错误文案：删基线缺失/非法两类；新增「Core 目录存在但未扫到任何 .go 文件」、
    「与声明口径不一致」、「扫描失败：遍历 …」、「依赖边扫描失败 …」等可区分文案。
  - 前端 types.ts 的 CoreHygiene 段与页面消费代码已同步；Evolution 段注释未动。

判据（逐条列结果，不列过程）：
  ① 绝对零判定                 ✅ 守卫实跑 status=PASS 违规 0 依赖边 0；V10a/V10b 分别删两个 OR 操作数均红
  ② 基线机制删除               ✅ git grep -nE 'RSI_COREHYGIENE_UPDATE|ErrBaselineMissing|ErrBaselineInvalid|statusNoBaseline|NO-BASELINE' --include=*.go --include=*.tsx . → 0 命中
  ③ 信息不足不得 PASS          ✅ TestInsufficientEvidenceNeverPasses 7 子例 + 6 条 sentinel 文案可区分（§5.2）
  ④ 五层口径钉死               ✅ V7 对照变异证明层 3 是「清单+常量同步改」的唯一防线；V8/V9 活性由 fixture 证明
                                 （诚实标注：层 4/层 5 在当前真实仓库零可观测，是未来防线）
  ⑤ 生产词表接线               ✅ V15 曾实测全绿漏检；TestProductionConfigWiresBothProductTokens 补上并变异验红
  ⑥ CLI FAIL exit 3 / 脚本透传 ✅ 脚本四码测试 RUN=6 PASS=6；入口缺失 fail closed
  ⑦ 前端四态 + 无禁用词        ✅ 四张 Chrome 截图 bannedHits=none；源码与 dist chunk 0 命中
  ⑧ 前端防御不假绿             ✅ 29 例函数测试 + 6 条变异（M1/M2/M3/M4a/M4b/kpiCounts）全部变红
  ⑨ 0 的展示能回答真 0/没跑   ✅ INVALID 与 UNKNOWN 的 KPI 均为「—」；kpiCounts 纯函数 + 4 断言
  ⑩ §6 判据不得变松            ✅ 勘误后 19 行 0 松 / 7 强 / 12 平；删掉的 violationListCount 已恢复并加严

遗留：见 §6.1（6 条，均写明「未解，转 XX」或「不阻塞，下轮必清」）
```

**最终判定：P7b-impl 代码实现与验证完成，可提交 PR 由主理人合入；本任务自身不标 ACCEPTED**
（按 AGENTS.md 规则 9，阶段 ACCEPTED 需主理人在合入后判定）。

### 6.0b 与本任务无关、但不隐瞒的红

`go test ./tests` 全量会跑 `TestP6PulsarEndToEnd`（`tests/p6_pulsar_e2e_test.go:72`，313s，
需真实 Pulsar localhost:6650），在本机未起 Pulsar 时会红。已确认它不 import corehygiene，
不是本任务引入的失败：**未改动、未跳过、未纳入本批验收**。

### 6.1 已知遗留风险（不因返工而消失）

| # | 风险 | 处置 |
|---|---|---|
| 1 | 层 4 / 层 5 在**当前真实仓库**零可观测（子目录 `.go` = 0、无 pulsar 违规） | 它们是未来防线；判据活性由 fixture 变异证明，不宣称当下拦截了真实违规 |
| 2 | `scan()` I/O 失败夹具依赖权限 `000`；root 环境会故意 `t.Fatalf` | fail closed（红），不是静默绿；报告不得宣称「跨环境全绿」 |
| 3 | `TestP6PulsarEndToEnd` 需真实 Pulsar，`go test ./tests` 全量会红 | 与本任务无关，未改动、未跳过；**未解，转 P6 环境任务** |
| 4 | 仓库无 CI 配置，`Makefile:13` 仍是全量 `go test ./...`；「谁定期执行」无答案 | **未解，转阶段 P 收口时的 CI 任务**；不能把「测试存在」说成自动回归 |
| 5 | `docs/development/phase-4-backlog.md` 的 F7 / F10 仍未完成 | 沿用正式编号，不用口头 `#21/#23/#29`；**未解，转对应设计决断** |
| 6 | 存档设计文档仍含 `RSI_COREHYGIENE_UPDATE` 等失效字样 | 按规格 §5 Q5 不改、由 §0 声明失效；勘误 E6 已写清代码层 5 → 0 |
| 7 | `web/dist` 不入库（`.gitignore:47`）；「重建 dist」只在本地生效 | CI / 部署必须自行 `npm run build`；**未解，转阶段 P 收口时的构建/部署任务** |
| 8 | QA 报的「`statusToHTTP` / CLI 1、2 / ①②优先级 / 仓库门禁本身」4 条有测试无变异 | 有对应测试但本批未逐条做负向变异；**未解，转下轮补变异**（不阻塞本轮：它们不改变判定结论，且脚本四码测试已覆盖 CLI 1/2 的行为） |
| 9 | codex 第三轮因账户额度耗尽（提示 21:11 重试）未产出结论 | **未解，转额度恢复后的补评**（§5.4）；补齐前不标 ACCEPTED，若提出新「必须改」则回到实现者修复 |

**本轮已闭合、不再挂账的遗留**：V15 生产词表接线漏检（补 `TestProductionConfigWiresBothProductTokens`）、
脚本 prototype 回退假绿（改 `exit 1` + 6 条脚本测试）、scan 自身 I/O 分支无覆盖（补
`TestScanIOFailureNeverPasses`）、`main_test.go` 的 `t.Skipf` 假绿（改 `t.Fatalf`）、
前端 3 条「—」只有静态证据（抽 `kpiCounts` 纯函数 + 4 断言 + 变异自证）、
`TestPinnedScopeMatchesRuntimeConfig` 顺序敏感假红（改 `sortedCopy` 比身份）。

### 6.2 环境偏差与工具链

- Go 不在 PATH：`/Users/zmb/rsi-toolchain/go/bin/go`；**必须 `CGO_ENABLED=0`**（否则 macOS
  `dyld: missing LC_UUID load command`）。
- codex 只有 `127.0.0.1:7890` 通，且必须带 `--dangerously-bypass-approvals-and-sandbox`
  （嵌套 `sandbox-exec` 会报 `Operation not permitted`）。
- 本机常规 `/Applications/Google Chrome.app` 不存在；UI 取证用 Playwright 缓存内的
  **Chrome for Testing 151.0.7922.34 有头实例**（见 4.5）。
- 变异一律在 `git worktree --detach <ref>` 独立目录（`/tmp/p7b-mut`、`/tmp/p7b-mut2`、
  `/tmp/p7b-mut3`），不在共享工作区原地 `cp`；任何人不得在仓库根目录 `git checkout` 切分支。
- 本地常驻服务 `scripts/dev-server.sh restart` → `http://127.0.0.1:8088`（`admin`/`admin123`），
  每次测完同步重建 `bin/rsi-web` 供用户实时检查。

### 6.3 下一步

1. ✅ 完成 codex「必须改」7 条，重跑全部测试与变异，四态用真实 Chrome for Testing 151 有头重拍。
2. ✅ 更新本报告 §4.6 / §6、`global-development-plan.md` P7b 行状态与描述（做完一个更新一个）。
3. ✅ 创建 PR **https://github.com/oabao/AutoTune/pull/244**，最终 commit `82d0303`；**由主理人合入，不自合**。
4. **codex 第三轮补评**（额度恢复后 21:11 起），若有新「必须改」则回到实现者修复，不许合入后补记。
5. 合入后 `git checkout main && git pull --ff-only`，再按执行顺序取下一项（P2）。
6. 遗留项 8（4 条有测试无变异）与 7（dist 不入库 / CI 部署）按「下一轮必须清」执行，不许连挂三轮。
