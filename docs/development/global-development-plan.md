# RSI 平台 · 全局开发计划

> 目标：按本计划逐项落地后，**整个平台完整可用**
> 验收场景：**StarRocks 与 Pulsar 两个真实程序，能完成「配置 → 编码 → 算法 → 架构」四个维度的自进化**
> 计划日期：2026-12-07
> 基准：`docs/architecture/platform-positioning.md`（**第一判据**）+ 需求文档 V2.0 + ADR-001 + 全部权威设计

> ⚠️ **本计划的所有任务必须符合 `platform-positioning.md` 的四层边界**：
> Core 与通用协议禁止出现产品名；StarRocks/Pulsar/Nginx/Redis/NATS/Envoy 只能出现在 Adapter 与验收样本中。
> 状态：**待 codex 对照代码评审**

---

## 0. 一句话现状

**平台骨架是真的，但「人能不能用」这一半基本没做。**

| 维度 | 事实 |
|---|---|
| 代码规模 | 797 个 Go 文件 / 20.7 万行 / 26 个包（P7a 期间实测更正，原写 788） |
| 适配器 | 8 个语言（go/java/py/js/rust/cpp/php/csharp）+ 2 个领域（starrocks/pulsar） |
| 真实执行链 | `Runner → Engine → Worker` 活着（`worker_handler.go:151` 是真实 HTTP handler） |
| 需求 §12 页面 | 要求 10 个，**做了 4 个** |
| 4 项 P0 能力 | Renderer / AgentPlan / BaselineJob / 契约解冻 —— **代码零实现** |
| 隔离机制 | 生效后**永久无法解除**（`isQuarantined` 无时间下界） |
| ②③ 层 | 34 节点里 **23 个无调用者** |
| 前端 | 27 个页面，但 326 次提交里 web 仅 18 次 |

### 0.1 进度看板（**每完成一项必须同步更新本表**，见 AGENTS.md 开发约束）

> 规则：**做一个更新一个**。状态更新时必须同时纠正该任务的「关键交付 / 现状」描述，
> 有新任务按**依赖顺序**插入 §2，**不许堆到计划末尾**。遗留项须与 codex 一起重排位置。
> 最后更新时间：2026-12-12（P2 全部完成（#246/#247/#248/#249）；**P3 ✅ 完成并合并**（PR #250，merge `dfac952`）：`CandidateChange` 八项绑定 + 评价配置身份 + worker 协商。**P4 ✅ 完成**（commit `bb4d520`）：`model.ObjectRef{kind,id}` 六类引用 + 三表迁移/回填/触发器 + 单对象执行边界 + P3 目标投影；20 项可编译变异全红、定向包全绿、全量回归无 P4 新增失败；验收报告 `docs/governance/p4-acceptance-report.md`。PR #251 已合并（merge `4197f86`）。**P5 ✅ 完成**（commit `9733741`）：知识先验六字段 + 来源可信度 + `VerifiedPriors` 已验证隔离 + `PriorContext` 适用/失效匹配；`agent.propose` 真实消费；旧行一律未验证；27 项可编译变异全红、定向包全绿、全量回归无 P5 新增失败；验收报告 `docs/governance/p5-acceptance-report.md`。PR #253 已合并（merge `e0fb9e8`）。**P6 ✅ 完成**（commit `b654f4b`）：L1–L5 验证契约 + 冻结快照/审批 + 候选不可改 + evaluator 契约消费；P6 定点 105 RUN/105 PASS、25/26 可编译变异红（1 项冗余防御）、全量回归无新增失败；验收报告 `docs/governance/p6-acceptance-report.md`。PR #255 已合并（merge `874d00f`）。**FE0-T ✅ 完成**（commit `838e256`）：四组前端测试接入 `npm test`（60 例：coreHygiene 39 / evolution 15 / taskObject 4 / knowledge 2），四态边界 + 失败退出码 + 3 项生产变异；验收报告 `docs/governance/fe0-t-acceptance-report.md`。PR #257 已合并（merge `a51e646`）。**FE0 组件库 ✅ 完成并合并**（实现 `634e7a5` + 修复 `5bab5b6`；PR #259，merge `4b0721e`）：五组件 + `/components` + TaskWorkspace/WorkerPools 接线；TickDial 精确有理数取整、长读数/极值/原值内联字号 + `textLength`（`verify:center-bounds` 生产 CSS bbox ∈ [0,160]，单撤前景层适配即 RC=1）、缺数/未知/加载隐藏预览且无亮段/弧、EvidencePanel 与父调用点真实渲染、GlowRing 极小正值 `<1%`、最终方案缺失 ID 不崩溃、类型显式 null/省略键均「类型未提供」；组件 36 例、总 96 例、27 项变异全红；构建 0、Chrome 三页无报错；codex `MERGE_APPROVED`。下一项 A1 契约全生命周期（已置 🟡）；验收报告 `docs/governance/fe0-components-acceptance.md`）。

| 阶段 | 任务 | 状态 | 备注 |
|---|---|---|---|
| P | **P7a** Core 产品名守卫（warning） | ✅ 完成 | PR #191；503 扫描 / 58 文件 / 473 条 / 24 依赖边 |
| P | **P1-pre** P1 批次归属清单与口径整理 | ✅ 完成 | `docs/governance/p1-pre-batch-inventory.md` |
| P | **P1-env** Pulsar E2E 环境硬化 | ✅ 完成 | 假阳性已修；1000→500 避开僵死 |
| P | **P1-fix** 前沿为空被读成策略退化 | ✅ **完成**（#199） | 真缺陷；R3 门 + 两个假夹具 + 三个假断言；P4 累积 100/100 |
| P | **P1a** adapter 顶层去产品化 | ✅ 完成 | 154→0；接口已换；265/20 |
| P | **P1a-fix1** Core 用户可见文案去产品化 | ✅ 完成 | StaticNotes + 契约错误 |
| P | **P1a-fix2** Core 语义耦合清理（守卫抓不到） | ✅ 完成 | 判据成对：黑名单空 + 证据在 |
| P | **P1b** controlplane 去产品化 | ✅ 完成 | 145→0；ProgramDecl 注入；120/9 |
| P | **P1c** optimizer 去产品化 | ✅ 完成（#203） | 22→0；边 4→0；98/5；222 用例守恒 |
| P | **P1d** benchmark 去产品化 | ✅ 完成（#206） | 边 1→0；守卫 5→4；恒等式 119=113+6 |
| P | **P1e** model/agent/codingagent 去产品化 | ✅ 完成（A #217 / B #238+#239） | A：98→90 纯注释；B：8 文件迁 agentwiring，**边 2→0** |
| P | **P1f** worker + knowledge(含 domain) + meta + global | ✅ 完成（#230/#235） | 违规 **90→0**；边 **4→2**；meta 本就 0 |
| P | **P7b-spec** fail 模式可实现规格 | ✅ 完成（#241，含勘误） | `docs/governance/p7b-design.md` 645 行 + `docs/governance/p7b-design-errata.md`（7 条勘误）。codex 第二轮复核：§6 实为 **0 松 / 7 强 / 11 平**（原文 8/10 有误），且漏列前端明细兜底判据；补第 19 行后 **0 松 / 7 强 / 12 平** |
| P | **P7b-impl** fail 模式施工（绝对零 + 删基线） | ✅ 完成（**#244 已合入**，merge commit `24dd8f5`，2026-12-08） | 分支 `feat/p7b-fail-mode`（9 个 commit，已并入 main），**代码基线 `e576cc3`**（其后 `630c788`/`82d0303`/`25b156b`/`ce7dcc9` 均为纯文档 commit，不改代码；用 `git show e576cc3:<path>` 核对）。实现序列 `04f3d3f`→`93f747f`→`515f602`→`1b9e7a6`→`e576cc3`。判定链 ①0文件 ②缺目录 ③解析失败 ④a口径指纹 ④b空壳目录 ⑤依赖图 ⑥**违规或边非零 ⇒ FAIL**，6 sentinel 全 ERROR。删 `baseline.go`/`baseline_update_test.go`/`core-hygiene-baseline.json`/2 sentinel；**两个结构合计删 10 项字段、增 2 项**（顶层 `Report` 20→14、`EdgeReport` 3→1，勘误 E5）。**N5 口径**：`grep -rn "RSI_COREHYGIENE_UPDATE" --include=*.go --include=*.tsx --include=*.md . \| wc -l` 在 `a60f784` 得 18（含存档 md），代码层仅 5（`git grep -n RSI_COREHYGIENE_UPDATE a60f784 -- '*.go' '*.tsx' \| wc -l`）；本分支 `grep -rnE "RSI_COREHYGIENE_UPDATE\|ErrBaselineMissing\|ErrBaselineInvalid\|statusNoBaseline\|NO-BASELINE" --include=*.go --include=*.tsx . \| wc -l` → 0。五层口径钉死：运行期 `pinnedCoreDirDigest="9917e827358cac4f"` + 逐目录非空；测试层字面量清单/递归活性/词表活性 + **生产词表接线 `TestProductionConfigWiresBothProductTokens`**（V15 曾实测四包全绿漏检）。CLI 四码 `0 PASS / 3 FAIL / 1 无法判定 / 2 用法`；脚本改为 build 到 `mktemp -d` 后**直接执行并透传退出码**（不用 `exec`，需保留 trap；`go run` 会把 3 塌成 1），正式入口缺失 ⇒ `exit 1` fail closed（原回退原型会假绿）。前端四态 `PASS\|FAIL\|INVALID\|UNKNOWN`、`BaselineCard`→`ScopeCard`、纯模块 `coreHygieneVerdict.ts` + 29 例可执行函数测试 + `kpiCounts`；Chrome for Testing 151 **有头**实拍四态、`bannedHits=none`。**实测**：`go build ./...` exit 0；`go test ./internal/governance/corehygiene/... -count=1 -v` → **76 RUN / 76 PASS / 0 FAIL / 0 SKIP**；`npm run test:core-hygiene-verdict` → `RUN=29 PASS=29 FAIL=0`；`bash scripts/core-product-names.test.sh` → `RUN=6 PASS=6 FAIL=0`；`CGO_ENABLED=0 … go run ./internal/governance/corehygiene/cmd/corehygiene` → `文件 476 违规 0 依赖边 0` / `status=PASS` / `口径指纹 9917e827358cac4f（钉死 9917e827358cac4f）`。QA V1–V14 + V10a/V10b/V15 + 变异 X + 前端 M1/M2/M3/M4a/M4b + kpiCounts 变异全部 `-count=1` 有活性。**codex 第二轮判定返工，7 条「必须改」已闭合**（详见 `docs/acceptance/phase-p-stage-report-01.md` §5.2/§5.4 与 `docs/governance/p7b-design-errata.md`） |
| P | P2 Manifest 层级天花板 + 三处门禁 | ✅ 已完成（2026-12-11：P2 ACCEPTED（§9.8）；规格 PR #246（merge `4532e27`）+ 实现 PR #247（merge `9c2ef41`）均已合入 main。验收对象 `36b98e6`：判据 3 `VERDICT=✅ 63/63`、结构锚 `GUARD_OK True` + build 0 + corehygiene 唯一 `status=PASS`、冻结检查 `FROZEN_OK`。历史过程记录（R0–R16、PR0–PR8）保留在 §2 P2/P2-R* 行） | 规格 `docs/governance/p2-design.md`（第 11 轮时点快照 6310 行 / `95e81a1`；3310 行 / `641c728` 是 R5 时点快照、885 行 / `af3c97d` 是 codex 第 3 轮时点快照，均保留为历史取证对象）。**codex 唯一结论**：P2 自造「冻结契约 + G2 产出 `AdmissionFacts` + 执行载荷绑定」自洽闭环，**P3 不前移、P2/P3 相对顺序不变**；但**原 P2-fix2（旧 worker 阻断）并入 P2**，不得标已完成。**两处推翻**：① Profile 零值不是「全拒死」而是 PARAMETER/CONFIG/RUNTIME **被错误放行**（`hypothesis_validation.go:111/117/125` 比 `"NONE"`，`capability_profile.go:59`）⇒ 假绿更隐蔽；② §12.1 仍是第 1 轮评审原文，不能宣称第 2 轮十条已回填。**仍判 v2 不可施工**：v3 须整体重写 §3.4/§5/§6/§7/§9（不得复制旧正文），落实 §14.3 十五条 + QA 阻塞项 + Q1–Q7，并完成正文↔验收判据一致性复核；「进入施工 ≠ ACCEPTED」。本任务仍处规格阶段，**无前端改动**。**2026-12-09 codex 第 4 轮（逐字回填规格 §12.4）**：唯一执行序 R0 计划定位 → R1 权威语义与声明（整体重写 §4 Q1–Q7）→ R2 接线与可观测性 → R3 测试/变异对账 → R4 机械取证（§9）→ R5 全文收口（§8）→ R6 架构师第 4 轮 → R7 QA 第 4 轮；Q2 前置链即 R0→…→R7（§4 重写是 §9 取证修复的前置，11 程序身份口径必须先于 T4）；Q3 额外点名 **§0.1/§0.2** 仍是 v2 原文需改（**已由 R1 `6fbc940` 闭合，实证 `git diff 281abc8 e147f67`**：§0.1 N3 已为「11 程序 / 10 Adapter」+ N3 补注、§0.2 已补 5 行术语），§12.1/§12.3/§14.2 保留历史原文、§2/§2.1–2.5 保留实现前现状；Q4 五项声明字面量按现有生产者分工落点（语言 demo→`internal/controlplane/programs.go`、starrocks/pulsar→各自 `DefaultProgram()`、汇总→bootstrap `Programs()`），且 **11 个程序 / 10 个 Adapter 实例**不得混用；Q5 相对顺序不变（P3 不前移、P2-fix1 不前移、旧 worker 阻断仍并入 P2）、Q6 不再增加 codex 评审，本轮属设计排序结论而非施工验收通过 |
| P | **P2-R0** 返工定位与计划纠偏 | ✅ 完成（2026-12-09） | codex 第 4 轮结论回填 + R0–R7 按依赖插入 §2（P2 后、P2-fix1 前）；#246 仍 OPEN |
| P | **P2-R1** 权威语义与内置声明统一 | ✅ 完成（2026-12-09，`6fbc940`） | 整体重写 §4 Q1–Q7 + 同步 §1/§0.1/§0.2/§3.1/§3.3.2；Q7 五项字段 + 11 程序 ID；Q5 换成 AdmissionFacts + 4 包装入口；主理人独立复核通过 |
| P | **P2-R2** 接线、事件与独立观测闭合 | ✅ 完成（2026-12-09，`9443f48`） | §3.4/3.5/3.6/§5/§10 对齐 R1；`(*Runner).Run`、7 字段事件、独立行版本 CAS、静默过滤统一、独立拒绝观测；主理人独立复核通过 |
| P | **P2-R3** 判据、用例与变异双向对账 | ✅ 完成（2026-12-09，`7446fab`） | §6/§7/§11 重写；T4/T25 补强、M-T/U/V→T31/T32/T33 正式编号、六条变强逐项 T/M 配对、修 F1/F2 错配、T29–T37 + M-X–M-AJ 落号；主理人独立复核通过（章节切片 CHANGED 3 / IDENTICAL 13、§11.1 全组命令复跑一致） |
| P | **P2-R4** 取证命令可执行性修复 | ✅ 完成（2026-12-09，`77286dc`） | §9 全套重写（9.0 数字口径 + 判据 1–9 + 9.2 结果栏 + 9.3 六类坏样本 + 9.3.1 守卫活性对照）；BASE/退出码/worktree 切入/值域先验/摘要身份重数/正负对照全部现场可复跑；主理人独立复核通过（3 hunk 无夹带、三处单点变异独立红、9 行 ❌ 未取证不变、IDENTICAL 14） |
| P | **P2-R5** 施工顺序与全文一致性收口 | ✅ 完成（2026-12-09，`641c728`） | 整体重写 §8 为 8 组 PR（T1–T37 / 37 M / 仓储按「15 列原列集合＋契约列＋行版本列」集合身份，禁写 16/17 列）；新增 §12.2.3 给 17 项结果栏（§12.2.2 原表零改动）；「0 变松」单列人工语义结论；§0.1 增补「只写命令不写死值」统计口径；§0.3 补 R6/R7 两行待进行。**§0.1/§0.2 由 R1 闭合、未改**；§12–§14 与顶部封印逐字保留只追加。主理人独立复核通过（封印子序列全 PRESERVED、§9 删除 0 行仅追加 1 行、2649 守卫零命中、16 处删除行全落非封印区） |
| P | **P2-R6** 架构师第 4 轮复核 | ✅ 完成（2026-12-09） | **判定「不可施工」**，7 条阻塞 B1–B7（§3.2 无阶段维度致 G1 全拒 / M-X 指定红不可达 / 判据 2 want 死变量计数代身份 / 判据 3 漏 `./internal/store` 且只判任意 FAIL / §5 六字段 vs 全文七字段 / 判据 9 无生产者 / F3·F4 跨形态代证）。主理人独立复核 7 条**全部成立** |
| P | **P2-R7** QA 第 4 轮复核与 TDD 准入 | ✅ 完成（2026-12-09） | 判「可施工（有条件）」+ 7 条阻塞 Q1–Q7（判据 1 gofmt 恒假·基线 **98** 个未格式化 / `-run` 子测试切分致身份错 / 前端量纲 18 vs 1 / 变异 worktree 用开工前 BASE 致 37 全 NO_EVIDENCE / 漏 `./internal/store` / 判据 6 跨库 `rsi` vs `rsi_test` / B3·B4a 夹具无生成条款）。**主理人裁决：其「有条件」不成立**（Q1/Q2/Q4/Q6 使判据 1/2/3/6 完全失去产生有效证据的能力）⇒ 合并为 13 条唯一阻塞项，进 R8 |
| P | **P2-R8** 13 条阻塞项收口 | ✅ 完成（2026-12-09，`db5a063`，7 commit；**但第 5 轮两路复核仍判不可施工**，见 P2-R9） | 按 `/tmp/p2-r8-workorder.md` 7 STEP 收 B1–B7 + Q1–Q7：§3.2 加 `Stage` 维度；M-X 改可达 + 新增 M-AK；判据 2/3 命令重写 + §9.4 正负对照；§5 七字段 + 判据 9 生产者；F3/F4 证据表重写；gofmt 收窄改动集；判据 6 同 DSN + 数值相等；T34 夹具生成条款。**主理人独立复核通过**：封印区删除仅标题 1 行（§12/§13/§14 各 0）、77 删除行全落授权节、§6 仍 `19 12 7 0`、M 37→**38**/token→**39**、§11 裸 M-C 零命中、`comm -23` 无输出、§9.2 九行 `❌ 未取证`、6 字段残留 0/7 字段 4 命中、M-AK 挂第 3 行、判据 3 包清单含 `internal/store`、MUT_SHA 已落地、3692 行。**待回送 R6/R7 第 5 轮** |
| P | **P2-R9** 第5轮 9 条阻塞收口 | ✅ 完成（2026-12-09，`7414400`，6 commit；**第 6 轮两路复核：B1/B2/B4 真闭合，但仍判不可施工，见 P2-R10**） | 按 `/tmp/p2-r9-workorders.md` 收 B1（判据 2 逐身份跑与全局 dup 结构性互斥，**正确实现也恒红**）/ B4（同 DSN 自毁：store 测试 TRUNCATE 掉刚拿的 ETag 行）/ B5（worktree 零 remove + add 不检查退出码）/ B6（判据 3 只 print 不 assert + 只认任意 FAIL）/ 反引号污染（91/91 行 package 带反引号 ⇒ 判据 2·3 全废）/ 认证链（真实 `/api/v1/auth/login` 返回 token、零 SetCookie、三重 URL 错）/ §3.3.2#2 与 §3.2.2 对 ④ 互斥 / 变异判定不认身份 / 判据 9 双解析器。**主理人独立复核通过**：亲自实跑 §9.5 验证器——正确 1 级 A `WANT=3 RUN=3 → ✅ rc=0`、正确 3 层 B `WANT=6 RUN=8 EXTRA=[] → ✅ rc=0`（对照 R8 旧验证器同一正确实现判 `DUPLICATE=3 ❌`）；坏样本 C 漏子 `❌ EXTRA`、D 多身份 `❌ MISSING`、E2 同进程重复 `❌ DUPLICATE` 全被抓；`PACKAGES_WITH_BACKTICK=0`、`EXPECTED_GO_IDENTITIES=92`、§6 `19 12 7 0`、M=39/token=40、封印 §12/§13/§14 与 PREAMBLE **DEL=0**。**批准 Go 身份 91→92**（新增 T2 子用例不进期望表会触发 EXTRA 误判，正是 B1 同类缺陷） |
| P | **P2-R10** 第6轮 9 条阻塞收口 | ✅ 完成（2026-12-09，`d18298c`，6 commit；**第 7 轮：A1/A2/A3/A4/A5/A8/A9 修实，但仍有 8 条，见 P2-R11**） | 按 `/tmp/p2-r10-workorder.md` 收：A1 判据 2「逐身份隔离」无断言（只跑父测试即可全绿，**最严重**）/ A2 §9.3.1 守卫在自身 HEAD 上三处违反（PREAMBLE + comm -23 出 M-C + §11 裸 M-C）/ A3 判据 1 worktree 裸 add 可致恒绿 / A4 判据 7 的 db_unchanged 与 no_auto_retry 恒真 / A5 designated 表手写循环论证 / A6 viewer 账号与 rsi_test_p2 建库不存在 / A7 证据文件无生成命令 / A8 §8 仍写 38 个 M / A9 §9.5 样本 E 不可复现。**主理人独立复核通过**：亲自复跑 A1 隔离规则——「6 身份全指向同一份父 log」由 R9 的 ✅ 变为 **5 条 NOT_ISOLATED**（仅父身份本身合法）；父身份不误红、三种兄弟污染全被抓；§9.3.1 实跑 **GUARD_OK True / OUT_OF_SCOPE [] / S11_BARE_M=0 / BODY_BARE_M=0 / S92_ROWS=9**；A3 worktree remove+prune+HEAD 断言齐备；A4 的 V_BEFORE 在判据 6 的 `req b4a` **之前**落盘（判据 7 仅 `cat`），b4b 已移到三次读之后避免合法抬版本；A5 designated 从 §7.3 现场生成且二次生成 deterministic；A8 PR1 已含 M-AL。**批准两处必要订正**：① A1 原式「只允许 {自身}∪严格祖先」实测会把父身份判红 ⇒ 改「同路径（自身/祖先/后代）」，兄弟仍被抓；② b4b 收紧成功会合法抬高行版本，须移出判据 6 |
| P | **P2-R11** 第7轮 8 条阻塞收口 | ✅ 完成（2026-12-09，`bf5464d`，7 commit；**第 8 轮：R2/R5/R6/R7/R8 修实、R1 三道断言落地，但仍有 6 条，见 P2-R12**） | 按 `/tmp/p2-r11-workorder.md` 收：R1 判据 2 的 92 份 log **无出处断言**（printf 两行即可伪造全绿，**最致命**）/ R2 `GUARD_BASE=HEAD` 时守卫真空通过 / R3 祖先身份可由后代 log 顶替（19/92 身份受影响）/ R4 判据 3 的 39 份 `$MUT.patch.txt` 无生产者 / R5 判据 9 证据身份串不唯一（25≠26）/ R6 `^--- PASS` 缺缩进容错（子测试 PASS 行带 4/8 空格）/ R7 B4a 用 viewer 但 viewer 缺 `create_program`（应改 developer）/ R8 b4b 是值不变的写（首个 PUT 已收紧到 L1）。**主理人独立复核通过**：亲自构造 real/fake/nocmd 三组 log 用规格原样验证器实跑——real `✅`、fake（R10 原始攻击）`❌ NO_GO_TEST_OUTPUT`、nocmd `❌ NO_PROVENANCE`；父身份拿后代 `.cmd` `❌ CMD_RUN_MISMATCH`；`GUARD_BASE=HEAD` `❌ GUARD_BASE_EQ_HEAD`、正常基线 `GUARD_OK True`；R4 patch.txt 生产者落地；R5 `N/A:F3`/`N/A:F4`、R6 `^[[:space:]]*--- PASS`、R7 `developer`+`b4a_viewer` 负样本、R8 从当前投影构造 body 且 `assert body != cur` + `B4B_DIFF_EXIT=1`。数字 4771 行 / T37 / Go92 / M39 / token40 / §6 `19 12 7 0` |
| P | **P2-R12** 第8轮 6 条阻塞收口 | ✅ 完成（2026-12-09，`6c757d3`，5 commit；**第 9 轮：BLK-1/BLK-2/BLK-3 真闭合，但「无伪造通道」论断不成立，见 P2-R13**） | 按 `/tmp/p2-r12-workorder.md` 收：**S1 判据 2 改为「验证器自己跑 go test、直读 stdout」不再交接 log**（一次性消掉缩量/隔期/伪写三个洞）/ S2 判据 2 必须断言规模 == 92 / S3 判据 3 的变异必须有可执行施加命令（scripts/mut/*.sh 39 个）且 `git diff` 在「已变脏」断言之后 / S4 判据 9 的 26 份证据加正文 hash 去重 == 26 / S5 判据 9 的 `counter_value` 落点（§3.5 附加列说明 + §5 登记 model/迁移/emit/GET）/ S6 顺带修（守卫块口径、`B4B_DIFF_BYTES>0`、gofmt 空 FILES、§9.5 漂移）。**主理人独立复核通过**：亲自实跑判据 2 新验证器——J1 正例 `EXPECTED=3 RUN=3 → ✅`；**J2 规模攻击 `1 != 92` → ❌ EXPECTED_SIZE_MISMATCH**（QA B-1 的攻击手段已被堵死）；J3 兄弟污染 `❌ NOT_ISOLATED`；J5 `❌ TEST_EXIT_NONZERO` `EXIT=1`；**J4 关键实证：删掉 `/tmp/p2-t-ident` 证据目录后重跑仍 `✅`** ⇒ 判定输入确为内存 `p.stdout`、不读任何落盘文件；守卫 `GUARD_OK True`/`EXIT=0`、`GUARD_BASE=HEAD` `EXIT=1`；封印 §12/§13/§14 各 `DEL=0`；5032 行 / T37 / Go92 / M39 / token40 / §6 `19 12 7 0`。**批准 worker 的 5 处冲突处理**，其中它纠正了本施工单的一处错误建议：`tail -n +2` 会让两份 `N/A` 单行文件正文塌成空串 ⇒ 恒 24 ⇒ 判据 9 永不通过；改用 `grep -v '^# CMD: '` 并记录对照实测 |
| P | **P2-R13** 第9轮 8 条阻塞收口 | ✅ 完成（2026-12-09，`fc9563e`，7 commit；**第 10 轮：R1–R8 八条真闭合、39/39 锚点地板检查两路全对，但判据 3 可零实现过关，见 P2-R14**） | 按 `/tmp/p2-r13-workorder.md` 收：**R1 判据 2 的 `TestMain` 可伪造（主理人实测：包内 0 个 Test 函数仍 `VERDICT=✅`）⇒ 如实降级定性 + `go test -list` 静态清单加固** / R2 env 全常量 + `ENV_OVERRIDE_FORBIDDEN` + 打印 REPO_SHA/TSV_SHA256 / R3 规模锚改身份锚 / R4 判据 3 清目录+build 失败删旧+消费 status.tsv+绑 MUT_SHA / R5 判据 9 改自跑或明确降级 / R6 证据目录清理+数量断言 / R7 `timeout=300` / **R8 22 条变异补 file:line+锚点串**。**主理人独立复核通过**：R8 实测 `internal/**.go` 命中 **17→39**；R2 实测 `P2_REPO`/`P2_GO` 均 `❌ ENV_OVERRIDE_FORBIDDEN`、无 AFTER 则 `❌ AFTER_FILE_MISSING`；**R1 加固实测有效**——主理人用「只有 `TestMain`、0 个真实 Test 函数」的包对比 `go test -list`：伪造包输出空 ⇒ `❌ TEST_NOT_IN_STATIC_LIST`，真实包正确列出 `TestAdmit` ⇒ ✅；R1 降级已如实写入（「只消除交接日志通道，不能证明断言被执行，真锚是判据 3 + 判据 9」）；R4 循环前 `rm -rf` + build 失败删三件旧证据 + 判定端消费 `status.tsv`（`STATUS_ROWS`/`BUILD_FAILED`）；R5 判据 9 改自跑；守卫 `GUARD_OK True`/`CHANGED` 仅 §7/§9、`GUARD_BASE=HEAD` `EXIT=1`；封印 §12/§13/§14 各 `DEL=0`；5347 行 / T37 / Go92 / M39 / token40 / §6 `19 12 7 0` |
| P | **P2-R14** 焊死判据 3 + 改验收拓扑 | ✅ 完成（2026-12-09，`2347cdb`，7 commit `df8ad23`…`2347cdb`；待第 11 轮两路复核） | 按 `/tmp/p2-r14-workorder.md`，分两批派工、**主理人 7 轮独立复现**：**① 判据 3 焊死路径对账**——`ACTUAL` 改 `git status --porcelain --untracked-files=all`（`git diff --name-only` 看不见 untracked，新建 `_test.go` 会漏）、每个路径必须逐字 ⊆ §7.3 该行「文件路径」列（`PATH_NOT_DECLARED`）、`_test.go` 先判（`EVIDENCE_TEST_MUTATED`）、`delete` 类新增行必须 0（`DELETION_MUT_ADDED_LINES`）；**实测第 10 轮攻击失效**：旧口径 S6（改声明内文件+新建 `_test.go`）`GATE_PASS`/0 ⇒ 新口径 `EVIDENCE_TEST_MUTATED`/1；**② 指定覆盖 76→92/92**（新增 16 条变异 `M-AM`…`M-BB`，M 39→**55**、token 40→**56**、designated 93 行 80 身份）；**③ 三输入现场 re-derive**（判据 3 不再读 `/tmp`，`EXPECTED_SET_SHA256=0e8e1409…f212` **与判据 2 逐字相同**、`EXPECTED_DESIGNATED_SHA256=18b6fbc8…c925`；N2 污染对照：把 tsv 换成 5 行省力版，判定端输出**逐字节不变**）；**④ §9.0.1 designated 生成器去 `/tmp` 依赖**（改从 §9.1 现场抽 + 与判定端同 sha 断言；删掉/写坏 tsv 后仍输出 55/93 + 同 sha，`md5=dc8f693f…`）；**⑤ 新增 §9.8 ACCEPTED 判定拓扑**（ACCEPTED = 判据 3 + 判据 9 DB 对账 + 结构锚；**判据 2 降为只作负向否决的前置闸门**；冻结工件 `scripts/mut/`+§9 代码块断言，三条正负样本实测；`S9_CODE_SHA256=5d16f954…f28a`）；**⑥ 诊断码拆分** `SPEC_UNREADABLE`（规格不可读，55 条一起红）vs `NO_DECLARED_PATH`（表格该行错）。守卫 `GUARD_OK True`/`OUT_OF_SCOPE []`/`CHANGED` 仅 §9；封印区四个 sha256 全 SAME；T=37 / Go=92 / M=55 / token=56 / §6 `19 12 7 0` / §9.2 仍 9 行全 `❌ 未取证`。**遗留**：`verifier_sha256` 仍零绑定、§9.3 守卫只做节级比较、55 次真实变异待施工期跑（`scripts/mut/` 尚不存在）；C 段（判据 4/5 负样本）转入下一轮 |
| P | **P2-R15** 修 R14 引入的回归（第 11 轮两路 4 洞） | ✅ 完成（2026-12-09，`4bb0d38`，7 commit `adae322`…`4bb0d38`） | 第 11 轮架构师判「可施工（有条件）：施工面无条件、验收面被 R14 焊成三方死锁」，QA 判「可施工（有条件）：判据 3 可被索引标志整体旁路」。**主理人逐条亲手复现后**修 5 项：**① 判据 3 加 `INDEX_FLAG_SET`**（`git ls-files -v` 检 `assume-unchanged` 小写 `h` + `skip-worktree` **大写 `S`**）——实测旧口径 `GATE_PASS`/0、新口径 `INDEX_FLAG_SET`/1，伪造红 `--- FAIL: … FAKE_RED` 且生产代码删 0 行业务语义；**② `scripts/mut/` 移出冻结列表**（它是 §5 施工产物，同时声明为冻结物 ⇒ ACCEPTED 恒不可达；实测 R14 口径 `FROZEN_ARTIFACT_MODIFIED`/1 → R15 口径 `FROZEN_OK`/0）；**③ `AFTER_BASE` 写死 + 四条负样本**（`AFTER_BASE_UNSET` / `AFTER_BASE_EQ_AFTER` / `AFTER_BASE_INVALID` / `NO_MUT_COMMITS`；R14 版空缺省是 `FROZEN_OK`/0 = 什么都不做即通过）；**④ 删 `_test.go` 冻结断言**（`git ls-files \| grep -c 'p2_.*_test\.go'` = **0** ⇒ `:!*p2_*` 排除空集，而 §5 强制新建 ≥15 个非 `p2_` 测试文件 ⇒ 必然误杀合规施工）；**⑤ 守卫 fail-closed**（无 `set -e` 时 `assert not out_of_scope` 失败后仍打印 `GUARD_OK True`/0 ⇒ 结构锚连存在性都证明不了）；另：**判据 9 从「三锚」诚实降为二锚+闸门**（DB 两侧均由施工方代码产生，实际是判据 3 的影子）、§9.2 与 §9.8 互斥定义消歧、§10 补 R11/R12/R13 三条残余风险。主理人独立复跑：索引标志两族 + 正样本不误报、冻结正样本 `FROZEN_OK`/0、三条负样本、守卫负样本 `GUARD_FAILED`/1 **且 `GUARD_OK True` 出现 0 次**、`S9_CODE_SHA256=4da6f191…` 逐字一致、封印区四 sha 全 SAME。数字未漂：T=37 / Go=92 / M=55 / token=56 / §6 `19 12 7 0` / §9.2 仍 9 行全 ❌。**到此范式上限**（剩余缺口均为组织问题：施加入口作者、验证器执行者、判据 9 两侧同源），下一步进 TDD |
| P | **P2-fix1** 为 10 个内置 Adapter 补 `CapabilityProfile` | ✅ 已完成（2026-12-11，commit `f7df1cf`）：10 个内置 Adapter 十项分级全部填写；`CheckCapabilityFeasibility` 按 §3.3.3 分流 UNVERIFIED/VERIFIED；契约 GET 新增 `feasibility.status/reason` 并接前端；`DetermineChangeType` 零值假绿已修。11/11 内置程序 VERIFIED，十维度独立变异 10/10 红、对照绿。验收报告：`docs/governance/p2-fix1-acceptance-report.md`。PR #248 已合并（merge `ea1eaaa`）。下一项 P3 | **插在 P2 之后、P3 之前**（依赖关系：P2 的「契约可实现性检查」因 Profile 全 nil 只能返回 UNVERIFIED；P3 的候选协议要绑定层级，层级可实现性未校验会让 P3 验收也不可信）。清掉后 R2 从「未校验」变「可判定」 |
| P | ~~**P2-fix2** worker 协议版本协商 / 强制最低版本~~ | ✅ 已并入 P2（随 P2 ACCEPTED 交付；不单独结项） | 原为独立任务，codex Q1 判定「旧 worker 阻断属于 P2 正确性前提，不能留到 P2 ACCEPTED 之后」⇒ 并入 P2 施工范围、从执行顺序中移除。R4 已核实协议向后兼容（无 `DisallowUnknownFields`），但**存量老 worker 不执行执行前复校**；可用 `worker.go:225` 分配时逐项检查能力来强制带版本的准入能力。**P2 结项四问必须单独给出这一条的验收结果** |
| P | **P2-release** P2 发布门禁补齐 | ✅ 已完成（2026-12-11；PR #249 已合并，merge `bdd47e3`）：判据 1 BASE/AFTER 双份 vet + `NEW_DIAG=0` + 坏/好样本；判据 5 Chrome 有头三态 `STATE_CHECKS=PASS`；判据 6 428/412/409/403 + ETag/行版本同 DSN 直查；判据 7 三 key + 收紧 200 + 负样本 A/B/C；判据 8 18 字段/三组 diff=0/4 入口/T36/T15/T37。报告：`docs/governance/p2-release-gates-report.md` | 依据 p2-design §9.1/§9.2；证据：三态 Chrome、428/412/409/403、判据 7 三 key、JobSpec 四入口 + 8-B、BASE/AFTER vet 与 NEW_DIAG；产物落到 `docs/governance/p2-release-gates-report.md`
| P | P3 候选协议骨架 | ✅ 已完成（2026-12-11，commit `28761e0`）：`CandidateChange` 八项绑定（契约版本/Hash、evaluator_config_id、回滚协议版本、层级、作用域、目标程序集合、依赖前置）+ Fingerprint/Clone/Validate；G2 绑定、评价前复核、worker 校验 + `candidate_change.v1` 协商；八项绑定 + 五个消费者变异全红，对照绿。验收报告：`docs/governance/p3-acceptance-report.md` PR #250 已合并（merge `dfac952`）。 | 外层协议八项绑定；具体变更类型 DSL 归 C0 |
| P | P4 优化对象抽象（全链路 6 类型） | ✅ 已完成（2026-12-11，实现 `a7f5489` + 测试补钉 `cf71e34`/`a3159e6`/`bb4d520`）：`model.ObjectRef{kind,id}` 六类引用（Workload/Goal/Task/RunSpec/BenchmarkResult/指标聚合）；三表 `object_kind/object_id` 回填 + 写触发器 + `programs.registry_key`；单对象执行边界（入口/装配/入队/Worker/Agent/Optimizer/once/serve）；P3 `TargetObjects` 投影。验收报告：`docs/governance/p4-acceptance-report.md`。PR #251 已合并（merge `4197f86`）。 | 20 项可编译变异全红（BUILD=0）、基座同组测试绿；定向 10 包全绿；全量回归 2 组失败均在基座 `f49c2a9` 复现（既有 flake / controlplanewiring）；前端 4/4 + 构建 + Chrome 实测 `program_id+objects` 载荷；真实 dev 库三表回填 0 空行、触发器就位。下一项 P5 |
| P | P5 知识库扩展 + 真实消费点 | ✅ 已完成（2026-12-11，commit `9733741`）：六字段（知识主张/适用条件/进化假设/预期影响/证据链/失效条件）+ 来源可信度（EXPERIMENT/ADAPTER_IMPORT/MODEL_HYPOTHESIS，无生产者的 MODEL_WEB 不定义）+ `VerifiedPriors` 独立查询（ACTIVE+K4+六字段+证据+程序/语言/领域/运行时/版本/参数）+ `agent.propose` 真实消费；旧行一律未验证；`GET /knowledge` 增量字段与知识页展示。验收报告：`docs/governance/p5-acceptance-report.md`。PR #253 已合并（merge `e0fb9e8`）。 | 27 项可编译变异全红（BUILD=0）、基线绿；P5 定点 66 RUN/66 PASS；定向 14 包全绿；全量 47 包 ok、仅 2 组既有失败且在基座 `4e1eb80` 复现；前端 2/2 + 构建 + Chrome 来源/六字段；真实 dev 库 29 条旧行 source 为空、7 条导入行有来源。下一项 P6 |
| P | P6 层级契约冻结机制 | ✅ 已完成（2026-12-11，实现 `2a1c87d` + 测试补钉 `9012002`/`b654f4b`）：L1–L5 验证契约（ID/层级/变更类型/写对象/证据/正确性/统计方法/最少轮次/阈值）+ 程序级审批与 CAS + 任务冻结快照 + JobSpec/候选绑定 + worker 复核 + evaluator 消费；候选/模型不能改验证标准；旧任务走原协议。验收报告：`docs/governance/p6-acceptance-report.md`。PR #255 已合并（merge `874d00f`）。 | 105 RUN/105 PASS；25/26 可编译变异红（1 项冗余防御）；定向 10 包全绿；全量回归仅 2 组既有失败且基座 `1403a38` 复现；前端 15/15 + 构建 + Chrome 契约详情；真实 dev 库旧任务 77 行快照 NULL、审批 428/400 未改库。下一项 FE0-T |
| FE0 | **FE0-T** 前端测试入口（四态回归） | ✅ 已完成（2026-12-11，commit `838e256`）：FE0-T 验收时 `web/` 的 `npm test` 串行运行原四组测试（60 例）；新增 10 条四态边界；任一组失败总退出码非零且其余组继续执行；3 项生产变异全红。报告：`docs/governance/fe0-t-acceptance-report.md`。PR #257 已合并（merge `a51e646`）。仓库仍无 CI。 | 依赖阶段 P，**先于组件库**。随后 FE0 组件库（见下行） |
| FE0 | 组件库 GlowRing/TickDial/EvidencePanel/GlassPanel/DiffViewer | ✅ 已完成（2026-12-12，codex `MERGE_APPROVED`；实现 `634e7a5` + 修复 `5bab5b6`；PR #259 已合并，merge `4b0721e`）：五组件 + `/components` + TaskWorkspace/WorkerPools 接线；TickDial 精确取整、长读数/极值/原值内联字号 + `textLength`（生产 CSS bbox ∈ [0,160]，单撤前景层适配即 RC=1）、缺数态隐藏预览且无亮段/弧，EvidencePanel 与父调用点真实渲染，GlowRing 极小正值 `<1%`，最终方案缺失 ID 不崩溃、类型显式 null/省略键均「未提供」；组件 36 例、总 96 例、27 项变异全红；构建 0、Chrome 三页无报错。报告：`docs/governance/fe0-components-acceptance.md`。 | 依赖 FE0-T；已完成，下一项 A1 |
| A | A1 契约全生命周期 → A8 隔离解除 | 🟡 进行中（A1 待审阅） | 8 项，FE0 已完成；A1 实现/测试完成，待 codex 合并审阅 |
| G | G1/G2 登记后端 → G3-G7 | ⬜ 未开始 | 7 项 |
| B | B1 Runner 吃契约 → B7 AgentPlan | ⬜ 未开始 | 7 项，依赖 A |
| C | C0 候选 DSL → C1-C8（含 5 Adapter） | ⬜ 未开始 | 8 项 |
| D | D1 多组件拓扑 → D4 StarRocks 基准 | ⬜ 未开始 | 4 项 |
| H | H1 优化对象 → H5 可视化 | ⬜ 未开始 | 5 项 |
| E | E0/E1/E2/E4 剩余页面 | ⬜ 未开始 | 4 项 |
| F | ②③ 节点决策与收口 | ⬜ 未开始 | 3 项 |

---

## 1. 终态验收标准（Definition of Done）

平台"完整开发完"的判据 —— **不是功能清单全绿，而是下列验收矩阵全部跑通且可在 UI 上看到**。

### 1.1 验收矩阵（5 个样本，按进化技术特征分类）

| # | 分类（技术特征） | **具体组件** | 验证层级 | 验证的通用能力 | 判据 |
|---|---|---|---|---|---|
| 1 | 配置驱动·单进程·无状态 | **Nginx** | L1/L3/L4 | 不写代码只改配置也能进化 | 配置变更 + 协议算法变更 + upstream 架构变更，全程正确性通过 |
| 2 | 有状态·需正确性验证 | **Redis** | L1/L2/L4 | 状态正确性门禁 | 改完参数/主从结构后数据不丢不坏；退化回滚核验通过 |
| 3 | **源码可及·单一语言** | **NATS Server** | L1/L2/**L5** | 源码候选全链路 + 跨模块重构 | 产出可编译 patch；L5 做一次 Core 消息路径的跨模块重构并通过全部正确性 |
| 4 | 分布式·多组件·全局优化 | **StarRocks** | L1/L4/L5 | 拓扑变更 + 端到端指标 | FE/BE 配比变更后按拓扑部署、逐组件 Ready、退化逆序清理回滚 |
| 5 | 动态策略·在线路由 | **Envoy** | L1/L3/L4 | 策略型候选 | 路由策略/权重/熔断配置作为候选，验证流量正确分发与回滚 |

**NATS Server 版本约束**：必须固定一个兼容项目 Go 1.22 的稳定 tag，写入验收记录（NATS main 分支 Go 版本要求已高于 1.22）。

### 1.1.1 验收覆盖的诚实声明（positioning §10.8）

**五层有定义 ≠ 五层已验证。** 本期覆盖与未覆盖必须照此标注，验收报告不得含糊：

| 层 | 本期覆盖 | **未覆盖** |
|---|---|---|
| L1 配置 | ✅ 5 个样本全覆盖 | — |
| L2 功能函数/协议 | ✅ Redis、NATS Server | ❌ **仅 Go 语言**，其他语言源码能力未验收 |
| L3-a 算法 | ✅ Nginx（协议算法）、Envoy（路由策略） | 🟡 覆盖有限 |
| **L3-b 硬件指令** | ❌ | **本期完全无样本，不覆盖** |
| L4 架构 | ✅ Nginx upstream、Redis 主从、StarRocks FE/BE、Envoy 集群 | — |
| L5 跨模块重构 | 🟡 **仅 NATS Server 一个样本** | ❌ 单样本不足以宣称 L5 充分验证 |

### 1.2 单样本端到端流程（每个样本都要跑通）

```
1. 提交程序 + 环境 + 依赖信息                  → 平台登记
2. Agent 自动探索（构建/部署/启停/参数/测试/回滚） → 证据可查看、可重放
3. 生成契约草案（§3.4 的 10 项内容 + 版本/Hash/确认记录） → 人确认、冻结
4. 独立 BaselineJob：依赖能力摸底                → 容量曲线 + 推荐工作点，人确认
5. 模型基于先验知识提出假设                      → 假设带知识条目六字段 + 证据链
6. 生成候选（按声明的最高层级）                  → 候选带层级/作用域/证据/验证契约
7. Worker 执行实验（真实运行）                   → 指标、正确性、回滚核验
8. Evaluator 独立评价 + Pareto                  → 接受或回滚（模型不参与判定）
9. 结果落库、可审计、可重放                      → 知识沉淀（带适用范围与版本）
10. 若产生脏 worker → 隔离 → 解除                → 人工解除或超时自动解除
```

### 1.3 横向能力（所有样本共用）

| 能力 | 判据 |
|---|---|
| 契约可冻结/解冻 | 解冻填原因、创建新版本、历史保留 |
| 隔离可解除 | 人工解除 + 超时自动解除 + 超时可配 |
| 全程可审计 | 命令、Diff、指标、产物、判断都可查、可重放 |
| UI 完整 | §12 十个页面全部可用，展示自进化全过程（程序进化 + 平台进化） |
| **通用性反证** | 接入第 3 个样本时**不改 Core 任何产品代码**（只加 Adapter） |

### 1.4 五层进化的验收（对应 platform-positioning.md §2）

| 层 | 用什么样本验证 | 判据 |
|---|---|---|
| L1 配置 | 全部 5 个 | 改配置 → 指标改善 → 正确性通过 |
| L2 功能函数/协议 | Redis、**NATS** | 改函数实现 → 可编译 → 正确性 + 性能 |
| L3 计算方法/硬件指令 | Nginx（协议算法）、Envoy（路由策略） | 换算法 → 有先验依据 → 实验证据 |
| L4 架构 | Nginx（upstream）、Redis（主从）、StarRocks（FE/BE）、Envoy（集群） | 改拓扑 → 逐组件 Ready → 端到端指标 → 逆序回滚 |
| **L5 跨模块重构** | **NATS Server** | 改跨模块结构 → 充分实验覆盖 → 理论仅作部分证据 |

## 2. 任务清单（9 阶段 54 项）

### 阶段 P：定位对齐与通用化（P0，**必须最先做**）

**P 阶段内部执行顺序**：

P7a **〔✅ 2026-12-08〕** → P1-pre **〔✅ 2026-12-08〕** → P1-env **〔✅ 2026-12-08〕** → P1a **〔✅ 2026-12-08〕** → P1a-fix1 **〔✅ 2026-12-08〕** → P1a-fix2 **〔✅ 2026-12-08〕** → P1b **〔✅ 2026-12-08〕** → P1-fix **〔✅ 2026-12-08〕** → P1c **〔✅ 2026-12-08〕** → P1d **〔✅ 2026-12-08〕** → P1e-A **〔✅ 2026-12-08〕** → P1f-1 **〔✅ 2026-12-08〕** → P1f-2 **〔✅ 2026-12-08〕** → P1e-B **〔✅ 2026-12-08〕** → P7b-spec **〔✅ 2026-12-08，#241〕** → P7b-impl **〔✅ 2026-12-08，#244〕** → P2 **〔🟡 规格 #246，含原 P2-fix2；返工 R0–R7〕** → **P2-R0 〔✅ 计划定位〕** → **P2-R1 〔✅ 权威语义与声明〕** → **P2-R2 〔✅ 接线与可观测性〕** → **P2-R3 〔✅ 判据/用例/变异对账〕** → P2-R4 〔✅ 机械取证〕 → P2-R5 〔✅ 全文收口〕 → P2-R6 〔✅ 判不可施工·7 阻塞〕 → P2-R7 〔✅ 判有条件·7 阻塞；主理人裁决合并 13 条〕 → P2-R8 〔✅ 13 条收口〕 → 第5轮 〔⛔ 两路仍判不可施工·合并 9 条〕 → P2-R9 〔✅ 9 条收口〕 → 第6轮〔⛔ 两路仍判不可施工·合并 9 条〕 → P2-R10 〔✅ 9 条收口〕 → 第7轮〔⛔ 两路仍判不可施工·合并 8 条〕 → P2-R11 〔✅ 收口〕 → 第8轮〔⛔ 不可施工/有条件·合并 6 条〕 → P2-R12 〔✅ 收口〕 → 第9轮〔⛔ 合并 8 条〕 → P2-R13 〔✅ 收口〕 → 第10轮〔可施工/有条件·验收面不闭合〕 → P2-R14 〔✅ 判据3焊死+验收拓扑；主理人7轮复现全过〕 → 第11轮〔可施工/有条件·架构师3死锁 + QA索引旁路〕 → P2-R15 〔✅ 修回归〕 → P2 TDD 〔🟡 PR0–PR7 完成〕 → P2-R16 〔✅ 130 身份/D-C hybrid/63 条；判据3 63/63〕 → P2 TDD PR8 〔✅ 报告 16d09d7 / 结构锚 / 判据2 130/130；#246 仍 OPEN〕 → P2-fix1 → **P2-release（✅ P2 发布门禁）** → P3〔✅〕→ P4 → P5 → P6

**P 阶段统一口径**：P 阶段 = 6 个主任务（P1–P6）+ P7a/P7b 两个子任务 + P1-pre/P1-env 两个前置任务；其中 P1 拆为 6 个 PR（P1a–P1f）。P7a/P7b 是 P7 的两个子任务，不另计主任务。
**P7b 内部再拆两步**（2026-12-08 插入，按依赖关系排序）：`P7b-spec`（规格）是 `P7b-impl`（施工）的**前提**，故排在其前，不追加到计划末尾。插入理由：P7b 是最后一批、最容易「看起来做完其实削弱了守卫」，必须先有逐条判据对照的规格再动代码。规格本身已核出两条「照做会做错」的假绿通道（CLI exit 0 分裂 / digest 是唯一口径守卫），若直接施工会踩中。

> ⚠️ **编号消歧**：本计划的 **P7a / P7b** 是「Core 产品名静态守卫」的两个子任务。
> `TASKS.md` 里另有旧编号 **P7 = Production Optimization Plane**，两者**同名不同物**。
> 后续引用一律写全称（「P7a（Core 卫生守卫）」/「P7（生产优化面，旧编号）」）。

这里有一个必须显式解决的**两难**：**P7a 先做，但只 warning 不 fail** —— 基线里本来就有 473 条违规，直接 fail 等于守卫从第一天就红，所有人学会忽略它。

**P7a 已完成基线守卫（PR #191）。** warning 模式允许基线内存量存在，但**新增违规**和**未同步扣账**都会阻断验收。交付如下：

1. **扫描与入口**：`tests/core_hygiene_test.go` 中的 `TestNoProductNamesInCoreHygiene`，与 CLI/API 共用 `internal/governance/corehygiene.Check`。扫描 11 个 Core 目录：`internal/adapter` 仅顶层、其余递归子包，**全部包含 `_test.go`**；检查产品名（C1 标识符 / C2 字符串 / C3 注释逐行）及 **Core → 具体 Adapter / bootstrap 的禁止依赖边**。
2. **基线**：`docs/governance/core-hygiene-baseline.json`，保存违规身份、重数、依赖边及扫描口径（`core_dir_digest`）。初始 **473 条产品名违规 + 24 条测试依赖边 = 497 条**；扫描 503 文件、58 文件含违规。
3. **判定与扣账**：分别比较违规与依赖边的**身份多重集**，**不比较总数**。
   新增身份或重数增加 ⇒ FAIL；**只有 `removed` 也 ⇒ FAIL（表示待扣账，必须先更新基线）**。
   修复后用 shrink-only 更新基线，**与修复代码同一 commit**；扫描有效、无错误且两类 `added`/`removed` 全空才 PASS。
   > 准确说法：不是「多重集 ⊆ 基线」，而是**扣账后必须完全对齐**。减了但不扣账同样红 —— 否则基线会残留一个可以复用的「额度」。
4. **可视化**：`/governance/core-hygiene` 区分**零违规（绿）/ 基线覆盖（青）/ 新增违规（红）/ 待扣账（橙）/ 无效 / 未知**六态。**「基线覆盖」不代表 Core 已清零**。

**P1a 开始前必须具备已提交的 P7a 产物**，验收须实际运行仓库级守卫，**不再要求 P1a 首个 commit 重复包含测试文件**（它已在 PR #191 中）。

P1 全部清零后执行 **P7b**：同时切换判定实现**并删除基线**，要求产品名违规与禁止依赖边均为零。
**不得只删基线** —— 当前实现在基线缺失时报 ERROR，只删基线不会变成「零违规」，只会变成「无法判定」。

**这是唯一能同时解决「先守后改不知道范围」「先改后守不知道干净没」两难的办法。** P1 按**目录**而不是按产品名拆批：按产品名拆会导致同一文件被多个 PR 同时修改。

> 依据：`docs/architecture/platform-positioning.md`。这阶段不做，后面所有任务都会在错的地基上叠加。

| # | 任务 | 依据 | 关键交付 | 状态 / 现状 |
|---|---|---|---|---|
| **P7a** | **产品名静态检查守卫（warning 模式）** | positioning §10.2 | 11 个 Core 目录的 AST 扫描（标识符 / 字符串 / 注释，含测试）及禁止依赖边检查；逐项身份多重集基线与只减不增更新；仓库级测试与 CLI/API 共用判定；`/governance/core-hygiene` 六态面板 | ✅ **已完成**（PR #191，2026-12-08）。扫描 503 文件 / 58 文件含 473 条违规 / 24 条测试依赖边 / 基线合计 497 条。**存量尚未清零** |
| **P1-pre** | **P1 批次归属清单与口径整理** | 本表 P7a；定位 §10.1 | `docs/governance/p1-pre-batch-inventory.md`：逐文件批次归属、依赖边迁移路径、迁移分类判据、P7 编号消歧；**并列出守卫抓不到的 5 项语义耦合（S1–S5）** | ✅ **已完成**（2026-12-08，经 codex 复核并补入 5 项遗漏）。六批：P1a 154 / P1b 199 / P1c 22 / **P1d 0** / P1e 8 / P1f 90；依赖边 4/11/4/1/2/2。**真实范围 = 82 个文件**（58 有违规 ∪ 35 制造边），不是 58 |
| **P1-env** | **Pulsar E2E 环境硬化** | 本表 P7a 遗留；AGENTS.md 规则 5 | `docs/governance/p1-env-pulsar-diagnosis.md`；修 `ValidateCorrectness` 的假阳性（唯一主题 + 唯一 token 校验身份）；批量 1000→500 避开僵死边界；新增 `dropTopic`；修 `runAdmin` 丢弃输出的既有缺陷 | ✅ **已完成**（2026-12-08，codex 两轮复核）。`TestP6PulsarEndToEnd` 稳定通过（115s，连跑 3 次）；`internal/adapter/pulsar` 全量绿；主题零残留。**未加任何 skip** |
| **P1-fix** | **前沿为空被读成「策略退化」+ 三个假断言** | 本表 P1-env 发现 | `replay/executor.go` 补**第三道归因门 R3**（全未决 ⇒ Skipped）；R2 补 ④ `PROMISING > 0` 并把文案改成实数（原「全部被跳过」是假话，且吞掉「部分跳过 + 其余全退化」的真退化）；`frontDiagnosis` 拆成两条独立不变量（① 记账同步 `PO+DOMINATED` / ② 资格改写 `VALID`）；修两个假夹具（`worseAfterBaselineAdapter` 从未构造出空前沿、`promising==0` 当定论代理） | ✅ **已完成**（2026-12-08，codex 四轮：BLOCKED×3 → 通过）。P4 累积 100/100；`TestFrontDiagnosis` 15 RUN；契约零变更。**⚠️ 行为变化**：`部分跳过 + 其余全 REGRESSION` 从 Skipped → Regression（改分母，非回归）。**遗留**：R3 在 1 个 PROMISING 处阈值跳变（保守方向，改法须用「无任何定论」而非百分比） |
| **P1a** | **Core 去产品化：`internal/adapter/` 顶层文件** | positioning §10.1 | `docs/governance/p1a-design.md`。删两个产品接口（方法集本身是产品结构），换 `DomainOperationInvoker`+`DomainStateRestorer`；op 名透传、能力由 manifest 自答；迁 7 个测试到 `tests/adapterwiring` | ✅ **已完成**（2026-12-08，经 QA 独立验证 + codex 结项审查）。**154→0 / 4 边→0 / 473→265 / 24→20**；canary `TestSupportsDomainOpDispatch` 零改动通过。⚠️ 数字上的 0 成立，**语义上的 0 不成立**（见 P1a-fix1/fix2） |
| **P1a-fix1** | **Core 用户可见文案去产品化** | p1a-design §6.3.1 | 文案所有权下移到领域 Adapter；`ParamEvidence.StaticNotes` 单字段承载「静态判定 + 文案」（消除两表不一致）；`ReconcileDomainParams` 改 `(Report, error)`，门控内空列表/空白文案 ⇒ 契约错误并点名键、返回零值报告；3 调用点落 `SkipCausePlatformWiring` | ✅ **已完成**（2026-12-08，codex 两轮审查：首轮 BLOCKED → 返工后通过）。守卫保持 265/20；调用点判据=3；变异「去校验」⇒ 4 条子用例红 |
| **P1a-fix2** | **Core 里守卫抓不到的语义耦合清理** | p1a-design §6.2 R2/R3 | 删产品实例、保留论证：`param_reconcile.go` 的 `PresenceImmutable` 段与 `:25/:100/:278`、`skip_cause.go:170`、`result.go:57`；证据精确指向 `docs/decisions/n45d-param-reconcile-decision.md §1.3`。**判据成对**：① Core 无 `IsMutable/admin set//varz/audit_log_json_format` ② 产品侧证据仍在（`fe_console.go`=7、`param_catalog_test.go`=8） | ✅ **已完成**（2026-12-08，codex 两轮：首轮 BLOCKED → 返工后通过）。**保留不改**：`svc-be`（任意 ID 透传示例）、`Compaction`/`Broker`（跨产品领域概念）、`controlplane/component_test.go`（属 P1b） |
| **P1b** | **Core 去产品化：`internal/controlplane/`** | positioning §10.1 | `docs/governance/p1b-design.md`。中性 `adapter.ProgramDecl`（8 字段）+ 产品包 `DefaultProgram()` + `bootstrap.Programs()` + 变参注入；22 个测试文件迁 7 / 拆 4 / 留改桩 7；删 `programMeta` 改用 `reg.ProgramType/SourceType`；`SyncPrograms` 改 `reg.builtinDefs()` | ✅ **已完成**（2026-12-08，codex 四轮审查：BLOCKED×3 → 通过）。**145→0 / 边 11→0 / 265→120 / 20→9**；`/api/v1/programs` 前后 **sha256 相同**；真机 serve 用例亲自跑通 |
| **P1c** | **Core 去产品化：`internal/optimizer/`** | positioning §10.1 | 真实范围 **13 文件**（6 违规 + 8 造边，重叠 1）；`fixedSearcher` 桩**两侧各一份**（0 个消费点需改）；7 整文件迁 `tests/optimizerwiring`，`dependency_gate_test` 拆 3 留 / 8 迁；生产 4 处**全是 C3 注释**（零行为变更）；顺带修 1 条既有自指断言 | ✅ **已完成**（2026-12-08，QA 独立验收 NoOne）。**22→0 / 边 4→0 / 120→98 / 9→5**；用例 **222 = 222**（连 SKIP=1 守恒）；`tests/adapterwiring` 未碰。**遗留**：无 CI（守卫不自动执行）、`space.go:28` FE/BE 非 token  **更正（收口后）**：`dg:469` 修复让该函数断言语句 **4→5**（不是 5→4）；「22→0 有门禁兜底（扫 `internal/`，不依赖迁移包）」，但迁移走的 1750 行断言**无自动执行入口**（零 CI + `make test` 既有红）。 |
| **P1d** | **Core 去产品化：`internal/benchmark/`** | positioning §10.1 | **1 迁 + 2 新建 + 0 生产改动**（6 生产文件 md5 全 SAME）；`serveMaxConsecutiveWindowFailures` **不导出**改错误文案探针；`metricNames` 原处保留 + 复制一份（0 调用点改）；原 `Windows > 上限` 断言**检测力为 0**（`Windows ≤ Rounds` 恒成立，与上限无关） | ✅ **已完成**（2026-12-08，工程师实测 + 主理人复核）。边 **1→0**，守卫 **5→4**；恒等式 RUN **119 = 113+6** / PASS 113 / SKIP 6 **逐格相等**（迁走 6 条全 SKIP ⇒ 净覆盖损失 0）。M1b（上限 3→2）证明新探针有效。**遗留**：P1d-fix（声明一致性）、R5（无自动执行入口） |
| **P1e** | **Core 去产品化：`internal/model/` + `internal/agent/` + `internal/codingagent/`** | positioning §10.1 | ~~清理 Schema、提示、候选协议及测试中的产品耦合~~ **更正：实测 8 处全是 C3 注释，无 Schema / 协议 / 提示改动**。`codingagent` 已纳入核验（`--by-file` 实测 **0 违规**）。**拆两半：A = 8 处注释；B = 2 条依赖边（8 文件）** | ✅ **A+B 均已完成**（A=#217 / B=#238+#239，2026-12-08；QA 独立验收）。**B：8 文件迁 `tests/agentwiring`、导出 6 个符号、边 2→0**（不是替换，`internal/agent` 下已无 js/rust import）。**违规 98→90**；判据 a 非注释 diff=0、b 守卫两段式（先 FAIL+removed=8 身份核对，再重生基线 PASS 90/90）、c 事实保真。**三处注释被 c 抓到已变假话**（「多数…都」论证反转、「这正是」+「多数」互斥、「调度器」撞 `ActorScheduler` 专名），均已修正；判据 c 由此正名「事实保真」。~~**B 未做**~~ → **B 已完成**（原待办 8 文件：（`concurrency_docker_test` / `rollback_docker_test` / `config_isolation_test` / `dependency_gate_test` / `reason_surface_test` / `worktree_source_test` / `worktree_test` / `source_optimization_docker_test`）全部 import `jsadapter`/`rustadapter` 并调 `New()` ⇒ 按 P1c/P1d 模式整文件迁 `tests/agentwiring` |
| **P1f** | **Core 去产品化：`internal/worker/` + `internal/knowledge/`（含 `domain/`）+ `internal/meta/` + `internal/global/`** | positioning §10.1 | 执行、知识、平台自身策略、全局配额去产品化；**显式覆盖 `knowledge/domain/` 子包**；**S4：`domain.go` 的 `sr-*` 知识条目与 BE Compaction 假设是产品知识，不能改名后留在 Core** | ✅ **已完成**（2026-12-08；P1f-1 #230 / P1f-2 #235；QA 十段独立验收）。**违规 90→0、边 4→2**。**实测 31 条 @a253a86 / 4 文件**：**生产仅 16 条**（`domain.go` 15 + `executor.go` 1），其余 15 条在测试（`domain_test` 10 + `adapter_identity_test` 5）。**4 条边全 `kind=test` ⇒ 生产代码 Core→Adapter 依赖边 = 0**。**列序 = ident/comment/string**（非 C1/C2/C3）。**⇒ 本批是「测试为主 + 一个文件的 15 条」，风险低于 P1a/P1b，可一次做完**。处置判据：**产品名扮演「任意标签」⇒ 中性化；扮演「语义主体」⇒ 迁出 Core**（`#230` 已实践验证前一半）。

**★ scope 是两条轨道，不是一条**（工程师 2026-12-08 查出）：
- **轨道 A（违规）**：4 文件 31 条 —— 可用 `--by-file` 枚举
- **轨道 B（边）**：**无法从违规清单推出**，必须显式列 —— `worker/executor_test.go`（**0 违规**，承载 `worker→goadapter`）、`worker/adapter_identity_test.go`（5 违规，承载 `worker→bootstrap`）
- ⇒ **按违规数定义 scope 会漏掉 `executor_test.go`，导致「31 条清完但边仍是 4」**

**本批目标（决策乙）**：违规 **31→0**、边 **4→2**（worker 两条清零；**agent 两条留给 P1e-B**，因它要改 `agent.go` 生产方法签名）。**不写成「边 4→0」**。**`knowledge/domain` 迁出后仍无消费方 ⇒ 属 P5-04 缺口（P6-03 已交付并降级），不是本批成果** |
| **P7b** | **产品名静态检查守卫（fail 模式）** | positioning §10.2；**唯一施工依据 `docs/governance/p7b-design.md`（#241）** | **拆两个子任务**：`P7b-spec`（规格，✅ #241）/ `P7b-impl`（施工，✅ #244）。施工 = 判定链改成**绝对零**（任何违规或边非零即 FAIL）+ **删除基线文件与整套基线机制**（`baseline.go` / `baseline_update_test.go` / 2 个 sentinel / 10 个 Report 字段 / `RSI_COREHYGIENE_UPDATE` 代码层 5 处）+ **五层口径钉死** + CLI `FAIL exit 3` + 前端六态→四态 | ✅ **完成（#241 规格 + 勘误；#244 施工，merge commit `24dd8f5`，2026-12-08）**，代码基线 `e576cc3`，codex 第二轮 7 条返工已闭合（第三轮因额度耗尽未跑完，见 `docs/acceptance/phase-p-stage-report-01.md` §5.4 与遗留 #9）。**三条硬约束**：不许让任何判据变松 / 不许只删基线 / 数字带 base。**两条必须堵的假绿通道**：① CLI 把缺基线吞成 `NO-BASELINE` + exit 0 而门禁红 ⇒「CLI 绿、门禁红」分裂；② `core_dir_digest` 是唯一能发现「从 `checkedPackages` 删目录」的判据，基线删掉后无人发现，**文件数总数下限挡不住等量替换**。§6 对照表逐条核实（勘误 E1/E1b 修正后）**19 条判据 0 松 / 7 强 / 12 平**。**不得只删基线**（`check.go` 缺基线曾报 ERROR；`main.go` 会降级成 exit 0） |
| **P2** | **Manifest 声明层级天花板** | positioning §5、§10.6 | 声明：最高层/作用域/允许变更类型/禁止边界/验证契约/先验与审批等级。**三处门禁**：候选生成拒绝、预筛校验、执行前复校；**UI/API 必须展示拒绝原因**；天花板变更走契约+审批 | ✅ 已完成（P2 ACCEPTED，2026-12-11，按 §9.8；#246（规格）、#247（实现，merge `9c2ef415…`）均已合并；P2-fix1 也已合并（PR #248，merge `ea1eaaa`）。下一项 P3。R16/PR8 验收收口：36b98e6 构建通过，判据 3 为 63/63、RUN_EXIT=0；GUARD_OK True，corehygiene 唯一 status=PASS。4b1fd99..d17d737 冻结检查通过。8-B 旧 worker 阻断已并入 P2，M-AI 命中低版本与缺复校能力两个子用例。判据 5/6/7/8 的发布取证另计。） |
| **P2-R0** | **返工定位与计划纠偏** | codex 第 4 轮 Q1/Q7 | 更新 §0.1 看板、§2 任务表、P 阶段执行顺序与执行主序；保留第三轮两路否决；原 P2-fix2 继续并入 P2。**完成判据**：8 项返工任务全部位于 P2 内、P2 TDD 前、P2-fix1 前；描述与状态一致；#246 保持 OPEN | ✅ **已完成**（2026-12-09，codex 第 4 轮结论回填 + 任务表按依赖插入） |
| **P2-R1** | **权威语义与内置声明统一** | codex 第 4 轮 Q1 R1 / Q3 / Q4 | **整体重写 §4 Q1–Q7**；同步 §1、§0.1/§0.2、§3.1、§3.3.2；确定冻结契约/事实/绑定、契约版本与行版本、scope 同源；逐 ID 写定 11 个内置程序五项声明实际值及唯一来源文件。**已达成（主理人独立复核，`6fbc940` 7 commit）**：章节切片 `CHANGED 17 / IDENTICAL 67`，§0.3/§2/§5–§14/§12.1/§12.3/§12.4/§14.2/两轮摘录全 IDENTICAL；§4 Q7 表 5 项字段 + 11 ID（9 demo + starrocks/pulsar，落点按 Q4 分工）+ 词表释义 + 完整复跑命令；§4 Q5 = `FrozenContract`/`AdmissionFacts`/`PayloadBinding` + `worker.NewJobSpec`(`job.go:121`) + 4 包装入口 + `executor.go:181`；§4 内 `EvolutionFingerprint`/3 生产者/7 调用点/`(*Runner).run`/「本环不改」/「8 条字面量」零命中；9 demo / 5 条 source / `productTokens:95` / `Run:286` / 三处词表行号全复跑一致 | ✅ **已完成**（2026-12-09，`6fbc940`） |
| **P2-R2** | **接线、事件与独立观测闭合** | codex 第 4 轮 Q1 R2 | §3.4/§3.5/§3.6、§5、§10 对齐 R1：`(*Runner).Run`（`agent.go:286`）、角色实参、事件 `role_id`/`form_id`、4 包装入口、载荷绑定、DB CAS（行版本列）、旧 worker 阻断；定义独立拒绝观测；统一 §5「结构化事件」与 §6「静默过滤」冲突。**已达成（主理人独立复核，`9443f48` 7 commit）**：章节切片 `CHANGED 10` 全落允许区域，§4/§6/§7/§8/§9/§11/§12.x/§14.2/两轮摘录全 IDENTICAL；`(*Runner).run` 非历史章节零命中、`agent.go:286` 的 `Run` 现场复跑；§3.5 七字段 schema `{stage,candidate_id,role_id,form_id,verdict,code,reason}` + 生产者/消费者/挂点；§3.6 与 §5/§0.2/§3.2 四处 CAS 一致（独立行版本列、契约 Version/Hash 不参与）；§6「未新增结构化拒绝」未动；§5 独立观测逐项比对 + 明令禁止用预算恒等式反算被拒数 | ✅ **已完成**（2026-12-09，`9443f48`） |
| **P2-R3** | **判据、用例与变异双向对账** | codex 第 4 轮 Q1 R3 | §6/§7/§11：修判定编号与 M-N 幽灵 `spec.ChangeKind`；六条「变强」逐条绑定具体 T/子用例与 M；M-T/M-U/M-V 补编号；补强 T4（ID 身份 + 合法性 + 合法候选能通过）、T25；修 F1/F2 用例错配（`:1400` F1 配了 F2 的 T10）；API/CAS/包装入口/旧 worker 纳入统一测试索引。**完成判据**：每个变强主张、验收项、变异都能追到指定用例及断言；无未编号行为用例、无错形态代证 | ✅ **已完成**（2026-12-09，`7446fab`；主理人独立复核：§11.1 全组命令 `37/37/无输出/19 12 7/0/7/9/10`、章节切片 `CHANGED 3` 仅 §6/§7/§11 `/ IDENTICAL 13`、T1–T37 + 37 个 M 编号全配对、§6/§8–§11/§11 悬空引用零命中；M 全文 38 vs 表格 37 差异 = 历史旧编号合称，非现行编号，口径见规格 §7.2.2） |
| **P2-R4** | **取证命令可执行性修复** | codex 第 4 轮 Q1 R4 | 重写 §9 全套（9.0 数字口径 + 判据 1–9 + 9.2 结果栏 + 9.3/9.3.1 正负对照，实际范围超出计划原列 1/2/5/6/8/9）；修 BASE 自指、`=== RUN` 全仓计数、空 dump 放行、macOS `tr -d '[:space:]'` 删换行、form_id 先裁 F6 再 `sort -u`；`tee` 管道保存上游退出码（实测 `false &#124; cat` → `PIPELINE_EXIT=0`）；判据 3 命令须真正切入 worktree；同步 §11 引用。**完成判据**：最终取证程序对已知坏样本失败、好样本通过；缺文件/空输出/漏测/skip/错测试/额外或重复身份均不放行；未实施的 P2 验收继续标「❌ 未取证」 | ✅ **已完成**（2026-12-09，`77286dc`；主理人独立复核：`git diff 70c56ef 77286dc` 仅 3 hunk 无夹带、判据 9 删值域/删 c1/删 c2 三处单点变异各自独立放行对应坏样本、修改前 c1/c3 冗余对照表逐格复现 ⇒ 删 c3 决策闭环、9.3 六类坏样本逐格复现、收口守卫 CHANGED 2 / IDENTICAL 14、comm -23 无输出、§11 裸 M-C 零命中、§9.2 九行 ❌ 未取证、验收解析器脚本与 70c56ef 逐字 IDENTICAL、规格 3224 行） |
| **P2-R5** | **施工顺序与全文一致性收口** | codex 第 4 轮 Q1 R5 / Q3 | 重写 §8；核对 §0/§10/§11/§12–§14 当前说明与历史标注；修标题、阶段口吻、坐标、统计（§14.6 末尾「复核尚未开始」、§13「16 列」）；17 项人工清单逐项列当前处置及结果栏。**完成判据**：§8 覆盖全部测试与新增编号；仓储按「原列集合＋契约列＋行版本列」核对；无悬空引用、旧状态冒充现状；「0 变松」单列人工语义结论；计划同步 | ✅ **已完成**（2026-12-09，`641c728`，5 commit `a2b24bc`/`ddcf5b7`/`69c1b6a`/`a461db8`/`641c728`；规格 3310 行。主理人独立复核：封印 10 段子序列 ALL_PRESERVED=True、29 hunk / 16 删除行逐条核实全落非封印区（标题/@10/@12/@19/§0.3补记/§6#9/§8旧表7行/§11.3）、§9 删除 0 行仅 U8 允许的 1 行追加、`2649` 守卫零命中、`comm -23` 无输出、§11 裸 `M-C` 零命中、§9.2 九行 `❌ 未取证`、§8「仓储 16 列」「T1–T20」「M1」「两列」全 0 命中且 T1–T37/原列集合命中、§12.2.3 十七行齐且 #14 含人工语义结论、§6 `19 12 7 0`/T=37/M=37/Mtok=38/17 项原表=17/G 角色=7 全部重跑一致） |
| **P2-R6** | **架构师第 4 轮复核** | codex 第 4 轮 Q1 R6 / Q6 | 对 R5 冻结的规格正文复核架构、类型、接线、边界并逐项给意见。**完成判据**：明确判「可施工」、阻塞项清零、结论绑定被评审正文；否决则回到所属环返工 | ✅ **已完成**（2026-12-09；评审对象 = R5 冻结的 `641c728`；判定「不可施工」，7 条阻塞 B1–B7；已触发返工并由 R8–R15 收口，详见 §0.1 P2-R6 行） |
| **P2-R7** | **QA 第 4 轮复核与 TDD 准入** | codex 第 4 轮 Q1 R7 / Q6 | 对同一最终规格正文复核判据、夹具、变异、命令；回填两路结果。**完成判据**：两路都判同一最终正文可施工才开放 P2 TDD；不因此标 P2 ACCEPTED、不合并 #246；R6/R7 要求改正文时须回送受影响评审，不许拼接不同版本的通过结论 | ✅ **已完成**（2026-12-09；QA 判「可施工（有条件）」+ 7 条阻塞 Q1–Q7；主理人裁决「有条件」不成立，合并为 13 条阻塞进 R8；后续 R8–R15 已收口，详见 §0.1 P2-R7 行） |
| **P2-R8** | **13 条阻塞项收口** | codex 第 4 轮 Q1 R8 | 收 B1–B7 + Q1–Q7（§3.2 阶段维度 / M-X 可达 + M-AK / 判据 2·3 重写 / §5 七字段 / 判据 9 生产者 / F3·F4 证据表 / 判据 6 同 DSN / T34 夹具）。**完成判据**：13 条逐条落地且主理人独立复核通过 | ✅ **已完成**（2026-12-09，`db5a063`，7 commit；完整证据见 §0.1 P2-R8 行） |
| **P2-R9** | **第 5 轮 9 条阻塞收口** | 第 5 轮两路复核 | 收判据 2 逐身份互斥 / 同 DSN 自毁 / worktree 清理 / 判据 3 断言 / 反引号污染 / 认证链 / §3.3.2#2 互斥 / 变异身份 / 判据 9 双解析器。**完成判据**：9 条逐条落地且主理人独立复核通过 | ✅ **已完成**（2026-12-09，`7414400`，6 commit；完整证据见 §0.1 P2-R9 行） |
| **P2-R10** | **第 6 轮 9 条阻塞收口** | 第 6 轮两路复核 | 收 A1–A9（判据 2 逐身份隔离 / §9.3.1 守卫自违反 / worktree / 判据 7 恒真 / designated 循环论证 / viewer 权限 / 证据生成命令 / §8 计数 / §9.5 样本）。**完成判据**：9 条逐条落地且主理人独立复核通过 | ✅ **已完成**（2026-12-09，`d18298c`，6 commit；完整证据见 §0.1 P2-R10 行） |
| **P2-R11** | **第 7 轮 8 条阻塞收口** | 第 7 轮两路复核 | 收 R1–R8（判据 2 无出处断言 / 守卫真空 / 祖先身份顶替 / patch.txt 生产者 / 判据 9 身份串 / PASS 缩进 / viewer 权限 / b4b 值不变写）。**完成判据**：8 条逐条落地且主理人独立复核通过 | ✅ **已完成**（2026-12-09，`bf5464d`，7 commit；完整证据见 §0.1 P2-R11 行） |
| **P2-R12** | **第 8 轮 6 条阻塞收口** | 第 8 轮两路复核 | 收 S1–S6（判据 2 自跑直读 / 规模断言 92 / 变异施加命令 / 判据 9 正文去重 / counter_value 落点 / 守卫口径）。**完成判据**：6 条逐条落地且主理人独立复核通过 | ✅ **已完成**（2026-12-09，`6c757d3`，5 commit；完整证据见 §0.1 P2-R12 行） |
| **P2-R13** | **第 9 轮 8 条阻塞收口** | 第 9 轮两路复核 | 收 R1–R8（TestMain 可伪造 / env 常量 / 规模锚 / 判据 3 清目录与构建失败删旧 / 判据 9 自跑 / 证据目录清理与数量断言 / 超时 300s / 22 条变异锚点）。**完成判据**：8 条逐条落地且主理人独立复核通过 | ✅ **已完成**（2026-12-09，`fc9563e`，7 commit；完整证据见 §0.1 P2-R13 行） |
| **P2-R14** | **焊死判据 3 + 改验收拓扑** | 第 10 轮两路复核 | 判据 3 路径对账改 `git status --porcelain -uall`、`_test.go` 与删除类断言；指定覆盖 76→92/92（M 39→55）；三输入现场 re-derive、§9.0.1 生成器去 /tmp；新增 §9.8 ACCEPTED 拓扑与 `SPEC_UNREADABLE` 诊断码。**完成判据**：第 10 轮攻击失效、判据 3 不可零实现过关 | ✅ **已完成**（2026-12-09，`2347cdb`，7 commit；完整证据见 §0.1 P2-R14 行） |
| **P2-R15** | **修 R14 回归（第 11 轮 4 洞）** | 第 11 轮两路复核 | 修 `INDEX_FLAG_SET` / `scripts/mut` 解冻 / `AFTER_BASE` 写死 / 删 `_test.go` 冻结断言 / 守卫 fail-closed；判据 9 降为闸门。**完成判据**：第 11 轮两路意见逐条落地、判据 3 不可旁路 | ✅ **已完成**（2026-12-09，`4bb0d38`，7 commit；完整证据见 §0.1 P2-R15 行） |
| **P2-R16** | **判据 3 designated / 身份表订正（codex R16/R16b）** | codex R16 + R16b 只读结论（2026-12-10，71,470 + 110,210 tokens）+ 早段 11 条变异实测 | **R16b 选 A**：每条变异要求「实际失败叶子集 = 预先冻结的指定叶子集」，同时报 extra/missing；§9.1 按实际源码身份静态盘点 **候选 `EXPECTED_N=129`**（T1 21 / T2 4 / T3 9 / T8 2 / T16 含 coding_agent / T23 6 / T34 6 等；`TestEvolutionHTTPRowVersion` parent+2、`TestCandidateAdmissionFrozenBinding`、`TestContractMapRoundTripPrecision` 共 6 个补入），`EXPECTED_SET_SHA256=241597…` **未冻结**；T18 `target_kind_rules` 补回后 130。**本机复核还发现 §9.1 T1 名字本身写错**：实际是小写 20 用例（`pass_g2`/`level_above_ceiling`/`forbidden_param`/`forbidden_path_prefix` 等），规格写的 `SCOPE_NOT_ALLOWED`/`FORBIDDEN_TARGET`/`LEVEL_ABOVE_CEILING` 在代码里不存在；T2 漏 `level_above_l1_rejected`。R16 必须按实际代码名重写 T1/T2/T3。**全量跑到 M-AP 又发现新问题**：M-AM/AN 等变异会红大量 §9.1 之外的既有测试（`TestAgentRunFullLoop`/`TestEngine...`/`TestSource...` 等；union 已 135、missing 74），A 的「实际=指定」若要求它们全部进 §9.1，会把判据 2 扩成整套既有测试。**R16c 已裁定 hybrid**：§9.1 只登记 P2 的 130 个 T 身份（P）；§7.3 每条变异列 **D[m]（P 内必红）** 与 **C[m]（P 外既有测试，显式列、可核因果、基线绿、仅本条有效）**；`extra = F − (D∪C)` 报 `UNRELATED_FAIL`、`missing = D − F` 报 `NO_DESIGNATED_FAIL`；C 不计 `EXPECTED_N`/覆盖/杀死证据；禁止包级/前缀/跨变异白名单；判据 2/3 硬比较身份 SHA 与 D/C 三元组 SHA；负对照（漏 T17 / 混入 `TestUnrelated` / M-AP 加 M-AO 的 `stale_etag_412`）与正对照成对。**T18 真实包是 `./internal/adapter`，§9.1 现写 `./internal/controlplane` 是错的，新线纠正；T4 叶进 D[M-AC]；T18 进 D[M-Y]**。**M-AC 旧指定 T4 `/five_field_legality` 实测未红 ⇒ 测试需补负向对照；T18 target_kind_rules 缺失 ⇒ 补测试。T18 已补并配对验证（HEAD 绿 / M-Y 四类 TargetKind 全红）；T4 负向对照已写入（scopes=nil 负样本），待判据 3 跑完做 DB 验证**；M-B/C1/C2/D/E 待全量；M-A 八叶/M-AX 五叶保持；判据 2 现只打印 SHA ⇒ 改为比较；判据 3 双向差集 + 三个负对照；46/40 不能外推；新验收线在 R16 定稿后重放 PR0/施工。**完成判据**：55/55、结构锚、判据 2/9 闸门；旧线证据保留 | ✅ 已完成（2026-12-11，按 codex 只读复核后的最小补证线）：§9.1 40 行/130 身份；D/C hybrid；M-BC…M-BJ 8 条；**判据 3 无 `-skip` 全量：`VERDICT=✅ 63/63`（EXIT=0，MUT_SHA=36b98e6；D∪C 621·177，SHA 1624fca7…）；结构锚 GUARD_OK True + build 0 + corehygiene status=PASS；判据 2 ✅ 130/130；判据 9 ✅ 26 份自跑 + 摘要 0/0/0 + RUN_AB PASS + FORM_DIFF=0 + DB 导出/投影 diff=0（12/12）；冻结 FROZEN_OK（4b1fd99..d6f7cd7）**。codex 指出的 9 处报告超证据表述已按规则 7 降级；首轮 `-skip` 偏离已消除并在无 skip 下暴露/登记 M-F/M-AK/M-AL 的 P4/P5 连带（C）。报告 `docs/governance/p2-acceptance-report.md`（d6f7cd7）。交付包 `/Users/zmb/study/rsi-package/rsi-platform-p2-2026-12-11.tar.gz`（20 MB，sha256 `c6051b1c…`）。**P2 仍 🟡：未合并、未标 ACCEPTED（#246 OPEN），等用户裁定**。|
| **P2-fix1** | **为 10 个内置 Adapter 补 `CapabilityProfile`，并交付契约能力可实现性检查** | positioning §10.6；`docs/governance/p2-design.md` §10 R2 | 填 `Build`/`Lifecycle`/`Params`/`Config`/`Source`/`Workload`/`Correctness`/`Rollback`/`Reconciliation`/`Warmup` 十项分级（`capability_profile.go:143-163`）。**为什么必须插在 P3 前**：P2 的「契约可实现性检查」因 Profile 全 nil 只能返回 `UNVERIFIED`（`manifest_capability.go:29-37` 明确 nil=兼容放行），而 P3 的候选协议要**绑定层级**，层级可实现性未校验会让 P3 的验收也不可信。**判据**：10 个内置程序的可实现性检查返回 `VERIFIED` 而非 `UNVERIFIED`，且每项分级有独立变异用例 | ✅ 已完成（2026-12-11，commit `f7df1cf`；验收报告 `docs/governance/p2-fix1-acceptance-report.md`）。**后端**：10 个内置 Adapter 的十项分级按真实实现填写；新增 `adapter.CheckCapabilityFeasibility`（nil/缺项/非法/交叉矛盾 ⇒ UNVERIFIED，完整合法 ⇒ VERIFIED）；`Registry.CapabilityFeasibility` 按主 Adapter 投影；`DetermineChangeType` 改用 `Effective*` 修零值假绿；`ValidateHypothesis` 先分流 `CAPABILITY_UNVERIFIED`。**前端**：契约页徽标与原因消费后端字段，未校验不渲染成 PASS。**契约**：GET 响应新增 `feasibility {status, reason}`，PUT 保持旧形状。**判据**：11/11 内置程序 VERIFIED（真实 Registry + bootstrap 验收层）；10/10 Adapter 取值表；十维度独立变异 10/10 红、交叉校验/nil 分流 3/3 红、未变异对照绿；前端 14/14；Chrome 有头两程序 VERIFIED。构建/测试/gofmt 原始回执见验收报告。PR #248 已合并（merge `ea1eaaa`）。 |
| **P2-fix2** | **worker 协议版本协商 / 强制最低 worker 版本** | `docs/governance/p2-design.md` §10 R4 / **codex Q1（§12.3）** | **⛔ 已并入 P2，不再是独立任务；不得当作独立任务结项**（2026-12-09 codex Q1 唯一结论）。理由：老 worker 永远不执行第三门禁，是 **P2 正确性前提**，不能留到 P2 ACCEPTED 之后；`P2-fix1` 仍可后置，因「能力自检 UNVERIFIED」与「准入门禁实际未执行」性质不同。已核实协议**向后兼容**（`git grep -n "DisallowUnknownFields" internal/worker/*.go internal/controlplane/worker_handler.go` → 无输出；`client.go:97-103` 标准 `json` 解码）；可用 `worker.go:225` 分配时逐项检查能力来强制带版本的准入能力。**P2 结项四问里必须单独回答这一条的验收结果**（claim 时拒绝低于 `min_worker_version` 的 worker） | ✅ **已并入 P2（随 P2 ACCEPTED 交付；不单独结项）**（2026-12-11 闭环）：codex Q1 的「不得标已完成」是指**不得当作独立任务结项**，不是让它永远停在 🟡。交付证据：`internal/worker/protocol.go:10` `MinWorkerVersion=2`；`internal/worker/worker.go:218` claim 时拒绝低版本；T37 `TestOldWorkerClaimRejected/below_min_worker_version` 与 `.../missing_prerecheck_capability`；P2 验收判据 8 的 M-AI 变异红（`docs/governance/p2-acceptance-report.md` §4 行 8）。 |
| **P2-release** | **P2 发布门禁补齐（判据 1 BASE 侧 vet + 判据 5/6/7/8）** | `docs/governance/p2-design.md` §9.1 判据 1/5/6/7/8 与 §9.2 结果口径；P2 验收报告 §4 的「未在本批重取」 | 对 P2 验收对象 `36b98e6` 按 §9.1 原命令补齐：判据 1 的 BASE/AFTER 双份 vet -json + 诊断身份比较 + 坏/好样本；判据 5 Chrome 有头三态（三图 + 三份 innerText + badge JSON + 逐态断言）；判据 6 独立库 `rsi_test_p2` 上 428/412/409/403 与 ETag/行版本 psql 直查；判据 7 三 key（db_unchanged / no_auto_retry / memory_not_published）+ 收紧 200；判据 8 JobSpec 字段集合 + 三组新结构 + 4 入口 + JSON 往返 + 8-B 旧 worker 两子用例。**判据**：每条都有原始输出且断言行通过；完成并验收后 P3 才可恢复 | ✅ 已完成（2026-12-11）：判据 1 BASE `7c9a400` / AFTER `36b98e6` 双份 build+vet 全 0、改动集 gofmt 0、`BASE_DIAG=0 AFTER_DIAG=0 NEW_DIAG=0`、坏/好样本通过；判据 5 三图+三份 innerText+badge JSON，`STATE1/2/3=OK`、`STATE_CHECKS=PASS`、PASS 0/0/0；判据 6 428/412/409/403 全独立且 `ETAG_V0=ROW_VERSION_V0=0`、`ETAG_V1=ROW_VERSION_AFTER=1`；判据 7 三 key 全 PASS、收紧 200（diff 289B、`ETAG_V2=ROW_VERSION_B4B=2`）、负样本 A/B/C 各红目标 key；判据 8 18 字段/三组 `diff=0`/4 入口/T36/T15/T37 全 PASS。原始输出：`docs/governance/p2-release-gates-report.md`。**P3 自此可开工（待本分支合并）**。 **PR #249 已合并（merge `bdd47e3`）**。 |
| **P3** | **候选协议骨架**（**只做骨架，不做具体变更类型**） | positioning §9、§10.5 | 定义 `CandidateChange` **外层协议**：绑定冻结契约版本+Hash+Evaluator ID+回滚协议版本+层级+作用域+目标 Object 集合+依赖前置。**具体变更类型的 DSL 归 C0** | ✅ 已完成（2026-12-11，commit `28761e0`；验收报告 `docs/governance/p3-acceptance-report.md`）。**后端**：新增 `adapter.CandidateChange` 八项绑定 + `NewCandidateChange`/`Validate`/`CheckDependencies`/`Clone`/`Fingerprint`；G2 在预算前绑定、`EvaluateBoundCandidate` 评价前复核 `evaluator_config_id`；`JobSpec` 携带信封并要求 `candidate_change.v1`，worker apply 前 `Validate` + 依赖核对。**前端**：本任务无前端改动。**契约**：JobSpec JSON 新增可选 `candidate_change`（omitempty），HTTP API 不变；旧 worker 不能领取带信封作业。**判据**：八项绑定 missing/invalid 8/8 PASS；指纹/快照/损坏载荷拒绝 PASS；worker 往返/篡改/依赖漂移/未知回滚版本 PASS；协商 PASS；四入口 PASS；八项绑定变异 8/8 红、消费者变异 5/5 红、对照绿。全量回归 3 组失败均归属既有/环境问题（llm 环境变量、agentwiring flake、controlplanewiring e2e 在基线 `bdd47e3` 同样失败）。 **PR #250 已合并（merge `dfac952`）**。 |
| **P4** | **优化对象抽象（全链路）** | positioning §7.5、§10.7；已合并 P3 | Workload、Goal、Task 关联 ObjectRef；RunSpec 表达对象集合；BenchmarkResult 按对象归集；指标按对象和名称统计。保留 program_id、三表回填、P3 冻结线格式。执行限一个 program。 | ✅ 已完成（2026-12-11，实现 `a7f5489` + 测试补钉 `cf71e34`/`a3159e6`/`bb4d520`）。**判据**：build/vet/gofmt 全 0；定向 10 包全绿、P4 定点 56 RUN/56 PASS；20 项可编译变异 20/20 红、基线绿；全量回归仅 2 组既有失败且均在基座 `f49c2a9` 复现；前端 4/4 + 构建 + Chrome 实测 `program_id+objects`；真实 dev 库三表回填 0 空行、触发器 3 表就位。报告 `docs/governance/p4-acceptance-report.md`。PR #251 已合并（merge `4197f86`）。[字段、兼容与逐项判据](../governance/p4-object-abstraction.md) |
| **P5** | **知识库扩展（先验六字段 + 真实消费点）** | positioning §3.2、§10.3 | 六字段 + 来源可信度 + 已验证/未验证隔离；**验收必须证明「一条已验证知识被候选生成或预筛实际读取，并限制适用版本/条件/失效状态」** | ✅ 已完成（2026-12-11，commit `9733741`）。六字段 + 来源上限 + `VerifiedPriors` 独立查询 + `PriorContext` 精确匹配；`agent.propose` 注入适用先验，跨任务用例证明适用 `workers=7`、版本/领域/废弃均 `6`；模型假设 K2 留档、Adapter 静态知识按导入来源；旧行未验证；HTTP/前端增量字段已同步。**判据**：P5 定点 66 RUN / 66 PASS（读门/来源/匹配/真实消费/迁移/HTTP）；27 项可编译变异全红、基线绿；全量回归仅 2 组既有失败且基座复现。报告 `docs/governance/p5-acceptance-report.md`。PR #253 已合并（merge `e0fb9e8`）。 |
| **P6** | **层级契约冻结机制** | positioning §4.1、P2/P3/P4/P5 | 五个发布定义、批准后注册新 ID、任务 JSONB 快照、JobSpec/候选绑定和 evaluator 消费。L3–L5 尚无执行证据生产者，预绑定后拒绝执行。 | ✅ 已完成（2026-12-11，实现 `2a1c87d` + 测试补钉 `9012002`/`b654f4b`）。五层定义、审批注册、任务 JSONB 快照、JobSpec/候选绑定与 evaluator 消费均已验收；L3–L5 预绑定但缺执行证据生产者，执行门拒绝。**判据**：P6 定点 105 RUN/105 PASS；25/26 可编译变异红（1 项冗余防御）；全量回归 2 组既有失败且基座 `1403a38` 复现；前端 15/15 + Chrome；真实库旧任务快照 NULL、审批失败不改库。详见 [P6 设计](../governance/p6-layer-contracts.md) · [验收报告](../governance/p6-acceptance-report.md)。PR #255 已合并（merge `874d00f`）。 |

**P1a–P1f 统一判据**（每一批都必须同时满足）：

1. **本批范围内**产品名违规与禁止依赖边**归零**
2. **全仓无新增身份**；已有存量只减不增，原本为零者保持零
3. 基线 **shrink-only 更新且与修复代码同 commit**（否则会出现「删了但没扣账」的 `removed`，判定仍 FAIL）
4. 相关测试与规定回归通过
5. 新增字段仍须满足生产者 / 消费者 / 机械守卫要求（AGENTS.md）

> 保留六个目录批次，但**不再承诺「必定六个 PR、互不冲突」**。实际拆分依据 P1-pre 产出的批次归属清单与依赖关系，
> 不在此处虚构人日估算。

**阶段 P 验收（机械判定）**：
1. **Core 静态守卫按里程碑验收**：P7a 完成后至 P7b 切换前，仓库级守卫必须通过**基线一致性检查**——
   扫描有效、无错误，产品名违规与禁止依赖边**均无新增、无待扣账**；
   **允许基线内存量，但不得据此宣称「零产品名」或「阶段 P 已完成」**。
   P7b 完成及阶段 P 最终验收时，全部 11 个 Core 目录按既定扫描范围达到产品名违规 **0**、禁止依赖边 **0**，
   且**不再依赖存量基线放行**。
2. **第三组件反证**：接入任一未见过的新程序，**Core 目录变更文件数 = 0**
3. **P4 全链路**：核对六类引用的真实生产与消费，分别验收旧客户端及旧行、集合往返、跨对象隔离统计、P3 绑定和多对象执行拒绝。旧 program_id 是兼容投影。[验收入口](../governance/p4-object-abstraction.md)
4. **P5 消费点**：一条已验证知识被候选预筛实际读取（有测试证明）
5. **P2 三处门禁**：超天花板候选在生成/预筛/执行三处都被拒绝，且拒绝原因可见

---

### 前端阶段 0：组件接口与诚实动效（P 之后、A 之前）

组件库是所有页面的前提；不先建立它，A2/A4/A7 以及后续页面会各写一套发光环、刻度盘和证据面板，后期统一成本高于先建组件库。因此该阶段必须位于 P 之后、A 之前。

#### FE0-T：前端测试入口（**本阶段首项，先于组件库**）

> P7a 提出为 Core 卫生面板增加判定回归。P7b 启用绝对零判据，将六态收敛为 `PASS`、`FAIL`、`INVALID`、`UNKNOWN`，并交付了以 `decideVerdict` 为首个被测单元的 29 例函数测试。[P7b 设计 Q6](../governance/p7b-design.md) · [P7b 验收 §4.6](../acceptance/phase-p-stage-report-01.md)

| # | 任务 | 交付 | 判据 | 状态 |
|---|---|---|---|---|
| **FE0-T** | **前端测试入口** | 从 `web/` 运行 `npm test`，复用 esbuild + Node，依次执行 `test:core-hygiene-verdict`、`test:evolution-admission`、`test:task-object`、`test:knowledge-prior`。 | 四态各有用例。先查错误，再查扫描文件数，有错误或零扫描时均为 UNKNOWN。计数合法且汇总与明细相符时，未知状态为 UNKNOWN，PASS 带 1 条违规或 1 条依赖边为 INVALID。CI 可调用同一入口，四组均执行并保留各自摘要，任一组失败则总退出码非零。 | ✅ 已完成（`npm test` 60 例全绿、构建 0、失败退出码实测、3 项生产变异全红；报告 `docs/governance/fe0-t-acceptance-report.md`）。PR #257 已合并（merge `a51e646`） |

**为什么放在最前**：组件库本身也会包含判定型逻辑（GlowRing 的完成度、EvidencePanel 的证据完整度），
没有测试入口就等于把「诚实动效」建立在肉眼判断上 —— 而这正是 P7a 已经踩过的坑
（一条 digest 断言「看起来会红其实不会」，靠变异才发现）。

| 任务 | 接线与判据 | 状态 |
|---|---|---|
| **FE0 组件库** | 任务详情消费 GlowRing、EvidencePanel（经 FinalPlanCard→FinalPlanSummary）、GlassPanel、DiffViewer。`/resources/workers` 消费 TickDial，`/components` 消费全部五种。第五组 `test:components` 排在 FE0-T 四组之后；`verify:center-bounds` 为生产 CSS 几何验收入口。四态、真实读数、缺字段、行级配对、减少动效及鉴权布局见[组件设计与消费矩阵](../governance/fe0-components.md)。 | ✅ 已完成（PR #259 已合并，merge `4b0721e`）：组件基线 36/36、总 96 例、27 项变异全红；`verify:center-bounds` 四层 bbox ∈ [0,160] 且失败对照 RC=1；Chrome 三页无报错。下一项 A1。 |

以下接口是阶段 0 的冻结契约；所有新页面复用统一玻璃面板、发光 SVG 和动效规则。组件消费矩阵中的“必用”是验收要求；未被页面直接使用的组件仍因后续页面的稳定接口和视觉一致性而定义。

| 组件 | `/contracts` | `/explore` | `/baselines` | `/tasks/:id` | `/candidates/:id` | `/reviews` | `/programs` | `/environments` | `/agents` | `/profiles` | 组件定义理由 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| GlowRing | 必用 | 必用 | 必用 | 必用 | — | 必用 | 必用 | 必用 | — | — | 统一完成度、状态和容量可视化；候选页不直接展示环 |
| TickDial | 必用 | — | 必用 | — | — | — | — | 必用 | 必用 | — | 统一契约完整度/容量刻度；其余页面无刻度语义 |
| EvidencePanel | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | — | — | — | 必用 | 展示可追溯证据；登记列表页不承载证据链 |
| GlassPanel | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 必用 | 统一所有新旧页面的容器样式 |
| DiffViewer | — | — | — | 必用 | 必用 | 必用 | — | — | — | — | 仅任务/候选/审核有 Diff 消费点，其他页面不定义伪 Diff |

组件接口定义如下（`GlowRing`、`DiffViewer` 的 loading/空态/动效规则保持原冻结契约）。

### 阶段 A：让「人能用」（P0，无此则平台不可交付）

> 依据需求 §15：「平台执行并**展示证据**；**人确认**并冻结契约」—— 这两半现在几乎没做

| # | 任务 | 需求依据 | 依赖 | 关键交付 | 现状 |
|---|---|---|---|---|---|
| **A1** | 契约全生命周期 | §3.4、原则 5–10 | — | `DRAFT→VALIDATED→PENDING_APPROVAL→FROZEN→UNFROZEN→REGENERATING` 状态机 + 解冻创建新版本 | 🟡 待审阅（实现 `e48fa32`）：六态状态机 + `(contract_id,version)` 唯一 + FROZEN DB 触发器 + 解冻 patch+1/原因/授权 + CAS/If-Match + 审计 + 十区块证据（命名空间绑定 contract/version/section/input_hash、错误同体、JSONB 规范化、回执按契约隔离、原件类型门、无效 JSON 400、原因基础字符）+ `/api/v1/contract-lifecycles`；构建/vet/gofmt 干净、受影响包全绿、38/38 变异真实 `--- FAIL`；报告 `docs/governance/a1-acceptance-report.md` |
| **A2** | 契约页 §12.7 | §12.7 | A1 | 10 项完整度环（静态）+ 页签 + 冻结/解冻 | 页面不存在 |
| **A3** | 参数 Renderer | §3.4、§6 | A1 | 12 类绑定逐类渲染规则 + 受控渲染 + 冻结不可变 + 渲染留痕 | `Renderer` 类型零命中 |
| **A4** | 探索页 §12.5 | §12.5、§14 | — | 圆环 + 证据链 + 重放入口 | 页面不存在 |
| **A5** | 探索证据统一结构 | §4.2 | A4 | 结论/位置/命令/输出/Hash/模型说明/置信度/人工确认 | 只有 `source_evidence.go` 覆盖源码候选 |
| **A6** | 独立 BaselineJob | §8、§14 | A1 | 容量曲线 + 推荐工作点 + 六项对账 | `BaselineJob` 零命中；`WorkPoint` 4/6 字段 |
| **A7** | 基线页 §12.8 | §12.8 | A6 | 容量曲线图表 + markLine 推荐点 + 六项对账面板 | 页面不存在 |
| **A8** | F10 隔离解除 | 用户原话 | — | T05 门禁 + T06 解除服务 + T07 HTTP + T08 超时配置 + T09 留痕 + T10 守门测试 | T01–T04 已提交；**T03 三列当前无生产者无消费者** |

**阶段 A 验收**：完成「登记 → 探索 → 契约冻结 → 基线确认 → 解除隔离」全流程，全程 UI 可见。

---

### 阶段 B：让「优化闭环」真正由契约驱动（P1）

> 现状：`agent.go` 6 步能跑，但**契约不是它执行的依据**，参数没有 Renderer 受控

| # | 任务 | 需求依据 | 依赖 | 关键交付 | 现状 |
|---|---|---|---|---|---|
| **B1** | Runner 消费冻结契约 | §4.4 | A1、A3 | 不再吃裸配置，改吃 `ContractReference(contract_id, version, hash)` | `runner.go` 直接用 Adapter |
| **B2** | 冻结后确定性执行 | §4.4、原则 11 | B1 | 同候选 + 同契约 ⇒ 同执行序列 | 部分（`planStages` 固定顺序），但缺契约级约束 |
| **B3** | 参数三态门禁 | §6 | A3 | 只有 `VALIDATED` 进 Search Space | `ParameterState` 有实现但**无 HTTP 出口、无门禁** |
| **B4** | `WorkPoint` 补 `completed/failed` + 六项对账 | §8、§14 | A6 | 六项一致性等式可机械判定 | 缺 2 字段 |
| **B5** | 测试四态机 | §7 | — | `MODEL_PROPOSED→EXECUTION_VERIFIED→REVIEW_PENDING→APPROVED` | 三符号零命中 |
| **B6** | 测试审核页 §12.6 | §12.6 | B5 | 表格 + 双栏 Diff + 采用/拒绝/观察项 | 页面不存在 |
| **B7** | AgentPlan 结构化 | §5 | — | 步骤/引用/工具/超时/前置条件/成功失败条件/产物 + `PLAN_REJECTED` | `AgentPlan` 零命中 |

**阶段 B 验收**：一个候选从生成到评价，每一步都能追溯「按契约哪一条、用什么参数、谁执行的」。

---

### 阶段 C：让「编码与算法」可进化 + 验收样本接入（P2）

> **codex 评审补充**：原计划漏掉了最关键的 C0 —— 候选变更的表达形式。这是 C3/D1/D3 的共同前置。

| # | 任务 | 需求依据 | 依赖 | 关键交付 | 现状 |
|---|---|---|---|---|---|
| **C0** | **变更类型 DSL + 物化协议**（**只做类型，外层骨架归 P3**） | §4.2 节点 6、§6 | P3 | 七类变更（参数/配置/运行时/源码/制品/算法/架构）**各自的字段、物化方式、指纹、回滚**；与 L1–L5 层级的映射；配套设计文档 + ADR | `candidateProposal` 只有一个 `Config map[string]interface{}`；`ChangeType` 有定义但无调用者 |
| **C1** | 源码优化链路打通 | §4.4 | B2 | Coding Agent 读→改→编译→验证→回滚 端到端 | `agent.go:630,1343` 有入口，需端到端验证 |
| **C2** | 源码候选 Diff 与证据 | §14 | C1 | 每个 patch 有 diff、编译日志、测试结果 | 部分 |
| **C3** | 算法变更候选 | 用户要求「到算法」 | C1 | 策略/算法层改动（非纯配置） | ❌ 无 |
| **C4** | 变更类型判定接线 | §4.2 节点 6 | — | 参数/配置/运行时/源码/制品 五类 | `DetermineChangeType` 有，**无调用者** |
| **C5** | **goadapter 通用化 + NATS Server 接入** | 验收样本 3 | C0、P1、P2 | 源码路径/构建命令/启动命令改由 BuildSpec 提供；`ParseSource`/`ApplyPatch` 面向整个 module；Manifest 能力提到源码优化；接入 NATS 固定 Go 1.22 兼容 tag | `goadapter/source.go:48,219` 硬编码 `examples/go-demo`；`goadapter.go:385` 能力仅 L2 |
| **C6** | **Nginx Adapter** | 验收样本 1 | P1、P2 | **文件**：`adapter/nginx/*`、`nginx.conf` parser、reload/health、upstream 拓扑与测试夹具。**复杂度来源**：嵌套块语法、reload 语义和 upstream 拓扑一致性。**人日：12d。风险**：解析成功但 reload 后语义变化，需配置 dump + 流量探针双验收 | ❌ 无 |
| **C7** | **Redis Adapter** | 验收样本 2 | P1、P2 | **文件**：`adapter/redis/*`、参数/主从/分片变更执行器、数据校验与故障注入测试。**复杂度来源**：参数变更、主从/分片结构变更，以及最难的数据正确性验证（写入、复制、重启后逐项比对）。**人日：18d。风险**：拓扑切换丢写或读到旧数据，正确性门禁失败必须阻断候选 | ❌ 无 |
| **C8** | **Envoy Adapter** | 验收样本 5 | P1、P2 | **文件**：`adapter/envoy/*`、xDS/静态配置物化器、路由/权重/熔断候选与端到端测试。**复杂度来源**：xDS 与静态配置双路径、路由策略/权重/熔断的嵌套配置结构最复杂。**人日：15d。风险**：控制面已接受但数据面未收敛，必须以实际路由分布和熔断行为验收 | ❌ 无 |

**阶段 C 验收**：Pulsar 能产出真实源码 patch 或算法变更候选，并通过正确性门禁。

---

### 阶段 D：让「架构」可进化（P2，最难）

| # | 任务 | 需求依据 | 依赖 | 关键交付 | 现状 |
|---|---|---|---|---|---|
| **D1** | 多组件拓扑执行 | §9 | B2 | 按 Pipeline 拓扑部署、逐组件 Ready、逆序清理 | ❌ `r.bench.RunBenchmark(r.adapter)` **单 Adapter** |
| **D2** | 组件生命周期契约 | §9、§3.4 | D1 | 启动/停止/健康检查/就绪判据 | 部分（`container-serve-design`） |
| **D3** | 架构候选类型 | 用户要求「到架构」 | D1 | FE/BE 配比、分片策略、组件增减 | ❌ 无 |
| **D4** | StarRocks 多组件基准 | 验收场景 3 | D3 | FE+BE 拓扑下的端到端指标 | 6 个源文件，需扩展 |

**阶段 D 验收**：StarRocks 能按变更后拓扑部署、跑通指标、退化时回滚。

---

### 阶段 E：补齐剩余页面与平台自身进化（P2）

| # | 任务 | 需求依据 | 依赖 | 现状 |
|---|---|---|---|---|
| **E1** | 环境管理页 §12.2（**仅 UI**，后端归 G1） | §12.2 | G1 | 表格 + 行内迷你刻度环 | 页面不存在 |
| **E2** | Agent 管理页 §12.3（**仅 UI**，后端归 G1） | §12.3 | G1 | 表格 + 状态点 | 页面不存在（`/adapters` 是插件不是 Agent） |
| **E0** | §12.1 程序列表页 + §12.4 模型 Profile 页补全 | §12.1、§12.4 | — | 多类型筛选、环境/契约/任务组合筛选；`test_generator`/`contract_generator` 等角色槽位 | 有页面但缺字段 |
| ~~E3~~ | ~~平台自身进化可视化~~ | — | — | **已删除：与 H5 重复，可视化统一归 H5** | — |
| **E4** | 任务详情页补全 §12.10 | §12.10 | 多 | 有 `TaskWorkspace`，缺 Diff/产物/模型调用/审计 |

---

### 阶段 F：②③ 层决策与清理（P3）

| # | 任务 | 说明 |
|---|---|---|
| **F1** | 包 A 接线（③ 的 2 身份/3 物化/4 指纹/5 预筛/19 不可变存储） | World A 无替代物，价值独立 |
| **F2** | **包 B 逐节点决策**（② 全部 14 个 + ③ 的 7/8/13/14/20，共 24 个） | 每节点建立「生产者 → 消费者 → API/事件 → 测试 → 是否保留」再判，不做整包决定 |
| **F3** | **先核实再清理** 17 个 plan 端点 | 必须逐一核实前端消费、API 合约、设计文档引用、链接器保活用途，**不得预先断言全部该删** |

---

### 阶段 G：codex 评审发现的遗漏任务（P1–P2）

> 这些是 codex 对照需求 §1–§15 逐条核实后指出的漏项。原计划未覆盖，但**不做则"完整平台"不成立**。

| # | 任务 | 需求依据 | 为什么原计划漏了 | 关键交付 |
|---|---|---|---|---|
| **G1** | **程序/环境/Agent/模型 Profile 完整后端登记** | §3.1–3.3、§14 接入 1 | 原计划只安排了页面（E1/E2），没排后端 | Environment / Agent 模型 + CRUD；程序登记的完整字段 |
| **G2** | **外部依赖 JSON + Secret 引用 + 缺失信息补充流程** | §3.3、§4.1、原则 1 | 原计划把 `NEEDS_USER_INPUT` 当成已有能力 | 依赖 JSON 任意结构解析、Secret 引用解析与脱敏、`NEEDS_USER_INPUT` 的完整闭环（含前端） |
| **G3** | **任务创建与执行门禁** | §3.5、§14 契约 5 | 原计划假设"契约冻结"就够，漏了任务侧 | 任务必须绑冻结契约版本+Hash；契约 Hash 变化时任务拒绝执行 |
| **G4** | **审计/产物/重放统一** | §14 优化 5、原则 12 | 原计划认为 `replay` 包已够 | 命令、Diff、指标、产物、模型输入的**统一记录协议** + 重放入口。**F7（artifact manifest）按 f10-necessity-assessment.md:126-146 的结论延期**，触发条件：出现第二个需要按 manifest 追溯的消费者（跨实验复用识别 / 孤儿产物回收）。本任务不预设 F7 实施 |
| **G5** | **正确性/性能/回滚三套基线** + **与 A6 依赖基线的统一 BaselineLedger 模型** | §7、§14 | 原计划只做了依赖基线（A6），且未定义两者关系 | 三套基线定义；**与 A6 的关联模型**（避免出现两个互不相认的基线系统）；共用确认/复用机制 |
| **G6** | **Secret 脱敏与权限边界** | §14 安全 4 | 原计划完全未提 | 日志/契约/API 三类出口的脱敏证明；Agent 读写路径与网络权限的完整配置 |
| **G7** | **全部异常状态收口** | §11、§13 | 原计划只有测试四态机 | `BLOCKED_*` 系列分散在 adapter/controlplane 两包两种声明方式，需统一 |

### 阶段 H：平台自身进化（P2，需单独设计）

> codex 指出：E3「平台自身进化可视化」若不定义**优化对象**，就是典型 World B（有页面无生产者）。

| # | 任务 | 需要先回答 | 现状 |
|---|---|---|---|
| **H1** | 平台自身进化的对象定义 | RSI 自己的什么被优化？（Hypothesis 生成方法 / Agent Prompt / 候选排序算法 / 预算分配 / 源码模板） | `internal/meta/` 有 `llm_optimizer.go`/`strategy.go`，`MetaStrategiesPage` 有页面 |
| **H2** | 平台自身的正确性测试与基线 | 怎么证明平台改好了？用什么指标？ | ❌ 无 |
| **H3** | 平台自身的部署与回滚 | 平台改坏了怎么回滚？ | ❌ 无 |
| **H4** | 平台候选与业务候选的隔离 | 不能混在同一个 Evaluator/Pareto 里 | ❌ 无 |
| **H5** | 平台自身进化可视化 | 上面的真实字段 | 部分（策略列表 + promote） |

**H 阶段的生产者—消费者链（AGENTS.md 硬要求，缺一不可）**：

| 环节 | 生产者 | 消费者 | 落点 |
|---|---|---|---|
| 平台候选 | Meta-Optimizer（`internal/meta/llm_optimizer.go`） | 平台自身任务 | 新增 `PlatformCandidate` 模型 |
| 平台任务 | 人触发 / 定时 | 平台 Evaluator | 与业务任务分离的任务类型 |
| 平台 Evaluator | 平台自身指标 | promote 决策 | 独立于业务 Evaluator |
| 部署器 | promote 通过 | 平台部署 | 需求 H3 |
| 回滚器 | 指标退化 | 平台部署回滚 | 需求 H3 |
| 页面 | H5 可视化 | 人 | `MetaStrategiesPage` 扩展 |

**H1–H5 中任一环节没有生产者或消费者，该项不得标记完成。**

## 2.5 组件接口详细冻结契约（前置阶段 0 的接口正文）

以下为 FE0 的基础调用契约。可空读数、加载/未知状态、原始 patch 输入及各字段默认值见[本期接口表](../governance/fe0-components.md)。所有新页面复用 `rgba(13,20,34,.72)`、`1px #1a2540`、`radius 12`、`backdrop-filter: blur(6px)`。发光 SVG 使用 `feGaussianBlur stdDeviation="3.2"`。动效只允许 `1.4s linear infinite`、`2.8s`、`1.5s`、`160ms`、`.2s`。

```ts
interface GlowRingProps {
  value: number;          // 0..1，来自真实进度/完成度
  label: string;          // 中心标签
  tone: 'cyan'|'blue'|'green'|'orange'|'red'|'purple'|'teal';
  status: 'idle'|'running'|'completed'|'failed'|'empty';
  size?: number;          // px，默认 160
  showPercent?: boolean;  // 是否显示百分比
}
// running 且有真实推进事件时 1.4s 流动；其余静止。empty 显示空轨道与“未提供”，不画流光。

interface TickDialProps {
  value: number|null;     // 当前值；null 表示无数据
  min: number; max: number; unit: string;
  ticks: number;          // 刻度数
  status: 'idle'|'running'|'completed'|'empty';
  label: string;
}
// 仅值正在变化且 status=running 时更新指针；无数据静止并显示“—”，不制造刻度进度。

interface EvidencePanelProps {
  title: string;
  evidence: Array<{ id: string; kind: 'metric'|'log'|'diff'|'assertion'; summary: string; href?: string }>;
  loading: boolean; hasMore: boolean;
  onOpen?: (id: string) => void;
}
// 读取/分页时可有 1.5s 实时点；数据稳定后静止。空态显示“暂无证据”，不显示假时间线。

interface GlassPanelProps {
  title?: string; subtitle?: string;
  tone?: 'default'|'cyan'|'blue'|'orange'|'red';
  loading?: boolean; emptyText?: string;
  children: React.ReactNode;
}
// loading 时只允许 2.8s 扫光；有内容或空态均静止。空态显示 emptyText 或“未提供”。

interface DiffViewerProps {
  before: string|null; after: string|null;
  language: string; mode: 'unified'|'split';
  changedLines: number[]; loading: boolean;
  onSelectLine?: (line: number) => void;
}
// 载入时静止骨架；差异稳定后静止，仅 hover 用 160ms，禁止用流动效果暗示“正在修改”。空态显示“暂无 Diff”。
```

### 各阶段交付与机械验收（浏览器可验收 + 机械判定）

#### 前端阶段 0 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 无；冻结组件 props、空态、loading 和动效契约 |
| 前端交付 | `GlowRing`、`TickDial`、`EvidencePanel`、`GlassPanel`、`DiffViewer`，以及组件 × 页面消费矩阵覆盖 6 个新页面（契约/探索/基线/任务/候选/审核）和 4 个已有页面（程序/环境/Agent/Profile） |
| 端到端验证案例 | 1. 启动组件 Story/页面预览；2. 分别注入真实 loading、空态、成功、失败数据；3. 验证矩阵中的必用组件均渲染，动效符合冻结时长且空态静止 |
| 用户验收方式 | 打开组件预览和 A 页面草图，确认统一玻璃面板、发光环/刻度盘、证据和 Diff 外观；组件测试 PASS 后才进入 A |

#### 阶段 P 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | P7a/P7b 静态守卫、通用**能力契约**声明（`EvolutionContract` 六项，按**程序**声明）、候选层级门禁（生成/预筛/执行**三处**）；API 返回拒绝原因（`verdict + code + reason`） |
| 前端交付 | 现有 27 个页面功能不回归（e2e 冒烟）；程序详情页新增“能力声明”区块，读取 `evolution_contract` 的层级天花板 |
| 端到端验证案例 | 1. 打开程序详情；2. 查看能力声明（六项 + 未声明标记）；3. 在「候选准入校验」表单提交一条层级超天花板的候选；4. 页面显示具体拒绝原因（含层级数字），原页面功能仍可操作 |
| 用户验收方式 | 浏览器点“程序”→程序详情→“能力声明”；再提交一条超天花板候选做准入校验，看到天花板与拒绝信息即通过 |

> **P2 对上述措辞的两条勘误**（2026-12-08，逐条说明为什么**不放松**判据）：
> 1. “读取 Manifest 的层级天花板” → “读取 `evolution_contract`”。原因：`platform-positioning.md` §5.3 明确**不同程序**天花板不同，
>    而它们可能共用同一个语言 Adapter，放在 Adapter 的 `Manifest` 上会强制同 Adapter 的程序共享天花板（详见 `docs/governance/p2-design.md` Q1）。
>    §5.1 说“放在 Manifest / 能力契约中”，本方案取后者，且结构仍在 `internal/adapter`（Core 顶层、无产品名）。
> 2. “再点『创建候选』” → “提交一条候选做准入校验”。原因：实测 `controlplane.SetupRouter` 只有 10 个端点、**没有任何 `/candidates`**，
>    前端 `git grep -rn "创建候选" web/src` 零命中；而 `CandidateChange` 外层协议本身是 **P3** 的交付物。
>    P2 若自建“创建候选”就是抢跑 P3 协议、P3 必然重做。**判据未放松**：准入校验走的是**同一个** `AdmitCandidate`
>    判定函数，“提交 → 页面显示具体拒绝原因”两件事都在，只是入口名不叫“创建”。真正的候选创建 + 持久化转 P3，已在 P3 行注明。

#### 阶段 A 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 程序登记、契约草稿/冻结、探索、BaselineJob、隔离解除 API |
| 前端交付 | `/programs`、`/contracts`、`/explore`、`/baselines`；登记表、契约版本、基线确认区块 |
| 端到端验证案例 | 1. 新建程序并完成探索；2. 创建、冻结并尝试修改契约，页面返回 401/403 且显示“已冻结”；3. 启动 BaselineJob，核对容量曲线、推荐点和六项对账；4. 执行 T05 门禁并由 T06/T07 解除隔离；5. 页面显示解除原因、超时和留痕 |
| 用户验收方式 | 点“程序→新建”→“契约→冻结”→“基线→确认”；状态依次变为已登记、已冻结、已确认即通过 |

#### 阶段 G 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | Environment/Agent/Profile 登记、依赖与 Secret 引用、任务门禁、审计/重放、三套 BaselineLedger、异常状态收口 |
| 前端交付 | `/environments`、`/agents`、`/profiles`、任务详情的“门禁/审计/重放”区块 |
| 端到端验证案例 | 1. 登记 Environment/Agent/Profile 并填依赖 JSON；2. 使用 Secret 引用创建任务；3. 验证缺失信息进入 `NEEDS_USER_INPUT` 并补齐；4. 修改契约 Hash 后执行，门禁拒绝；5. 查看审计/产物/重放；6. 校验正确性、性能、回滚三套基线及 A6 依赖基线；7. 触发每类异常并确认统一收口；8. `/api/v1/audit-logs` 响应中 grep 不到 Secret 明文 |
| 用户验收方式 | 点“环境→任务→审计”；看到 Secret 脱敏、Hash 拒绝和“重放”入口均可操作即通过 |

#### 阶段 B 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | Runner 契约执行、确定性门禁、参数三态、测试四态机、AgentPlan |
| 前端交付 | `/tasks/:id` 的“执行时间线/参数门禁/测试状态/AgentPlan”区块 |
| 端到端验证案例 | 1. 提交候选并启动任务；2. 验证 Runner 读取冻结契约、参数三态和四态测试机；3. 查看 AgentPlan 的步骤、前置、成功/失败条件和产物；4. 评价完成后逐步追溯契约条款、参数和执行者；5. 失败候选不能进入评价，审核页 Diff 可采用/拒绝 |
| 用户验收方式 | 点“任务→任务详情→执行”；每一步都有状态与证据，失败候选不能进入评价即通过 |

#### 阶段 C 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 变更 DSL/物化协议、NATS 源码链路、Pulsar 算法候选、Nginx/Redis/Envoy Adapter |
| 前端交付 | `/candidates/:id` 的“变更类型/源码 Diff/配置拓扑/正确性门禁”区块 |
| 端到端验证案例 | 1. NATS 源码候选完成读→改→编译→验证→回滚；2. Pulsar 算法候选通过正确性门禁；3. Nginx 配置变更后 dump 与流量探针一致并可 reload/回滚；4. Redis 参数及主从/分片变更后写入、复制、重启逐项比对，故障注入阻断错误候选；5. Envoy xDS/静态配置两路径变更后路由分布、权重和熔断行为符合预期；6. 三个 Adapter 各执行配置变更与回滚测试并查看真实物化 Diff |
| 用户验收方式 | 点“候选→新建”选择样本→“物化 Diff→执行结果”；能看见真实变更与门禁结果即通过 |

#### 阶段 D 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 多组件拓扑执行、生命周期、架构候选、StarRocks FE/BE 基准与回滚 |
| 前端交付 | `/tasks/:id` 的“拓扑图/组件 Ready/端到端指标/回滚”区块 |
| 端到端验证案例 | 1. 提交 FE/BE 配比、分片策略和组件增减候选；2. 部署并逐组件观察生命周期 Ready；3. 跑端到端指标；4. 注入退化并确认逆序清理/回滚，拓扑、健康检查和基准结果全部恢复 |
| 用户验收方式 | 点“任务→拓扑”；所有组件显示 Ready，指标可见，点“回滚”后拓扑恢复即通过 |

#### 阶段 H 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | PlatformCandidate、平台独立 Evaluator、部署与回滚、与业务候选隔离 |
| 前端交付 | `/meta/strategies` 的“平台候选/指标/Promote/回滚”区块 |
| 端到端验证案例 | 1. 创建 PlatformCandidate 并运行平台正确性基线；2. 由独立 Evaluator 评价并人工 Promote；3. 部署后指标退化触发回滚；4. 验证平台候选不进入业务 Evaluator/Pareto，页面显示独立指标、部署、回滚和隔离状态 |
| 用户验收方式 | 点“平台策略→候选详情”；看到独立指标、Promote 确认和回滚按钮即通过 |

#### 阶段 E 交付物（阶段交付物）

| 项 | 内容 |
|---|---|
| 后端交付 | 页面所需程序筛选、环境/Agent/Profile 查询、任务详情 Diff/产物/模型调用/审计 API |
| 前端交付 | `/programs`、`/environments`、`/agents`、`/profiles`、`/tasks/:id` 完整区块 |
| 端到端验证案例 | 1. 按类型组合筛选程序并查看契约/环境/任务；2. 打开环境、Agent、Profile 页面验证全部字段；3. 在任务详情展开 Diff、产物、模型调用、审计；4. 每个页面验证组件矩阵要求和真实空态 |
| 用户验收方式 | 菜单逐项进入上述五个路由，字段可筛选、详情可展开且空态显示“未提供”即通过 |

#### 阶段 F 交付物

| 项 | 内容 |
|---|---|
| 后端交付 | ②③ 节点逐项生产者→消费者决策、保留/销案记录、端点清理保护 |
| 前端交付 | `/system/decisions` 的“节点决策/消费者/证据/状态”区块 |
| 端到端验证案例 | 1. 打开 ②③ 全部节点清单；2. 逐节点查看生产者、消费者、API/事件和测试证据；3. 分别标记保留或销案，销案前验证无前端/API/文档消费者；4. 打开证据链接并确认审计记录与端点清理保护 |
| 用户验收方式 | 点“系统→决策”；每个节点都有消费者、测试证据和保留/销案结果即通过 |

#### 各阶段阶段验收（机械判定）

每个阶段结束都执行基础回归 `go test ./...`，但它只是基础回归，不是该阶段的完整验收。`<base>` = 本阶段首个 commit 的父提交，`<head>` = 本阶段最后一个 commit。P7b 之后产品名守卫必须 PASS。

```bash
# 第三组件反证（只在 C6/C7/C8 各自验收执行，不是每个阶段都执行）
git diff --name-only <base>..<head> \
  -- internal/adapter internal/controlplane internal/optimizer internal/benchmark \
     internal/model internal/agent internal/codingagent internal/worker \
     internal/knowledge internal/meta internal/global \
  | wc -l
# 期望：0（引入第三组件的验证 PR）

# P7a 创建的仓库级守卫；P7b 之后同一命令改为零违规 fail 模式
go test ./tests -run '^TestNoProductNamesInCoreHygiene$' -v
# 期望：PASS（P7b 之前 = 基线一致；P7b 之后 = 违规与依赖边均为 0）
```

九个阶段的专属断言如下（均在基础回归之外执行，期望输出写在命令后）：

| 阶段 | 专属断言命令 | 期望输出 |
|---|---|---|
| P | `go test ./tests -run '^TestNoProductNamesInCoreHygiene$' -v` 与 `go test ./internal/adapter/ -run TestCoreObjectContract -v` | ✅ P7a 已完成：输出基线一致性结论（503 扫描 / 473 条存量 / 24 条依赖边，无新增无待扣账）；P7b 后输出 0 违规 0 依赖边 |
| A | `go test ./internal/contract/... ./internal/explore/... ./internal/baseline/... ./internal/isolation/... -run 'Test(FrozenContractRejectsMutation|ExploreEvidenceReplay|BaselineLedgerReconcile|IsolationRelease)' -v` | 修改冻结契约返回 401/403；隔离解除和探索/基线证据 PASS |
| G | `go test ./internal/gateway/... ./internal/audit/... ./internal/baseline/... ./internal/secret/... -run 'Test(SecretAbsentFromAuditLogs|BaselineLedger|NeedsUserInput|ExceptionClosure)' -v` | Secret 明文 grep 不到；三套基线、缺失信息和异常收口 PASS |
| B | `go test ./internal/worker/... ./internal/agent/... ./internal/runner/... -run 'Test(ContractReference|Deterministic|ParameterGate|TestStateMachine|AgentPlan)' -v` | 同候选同契约执行序列一致；非法参数/失败候选被拒绝 |
| C | `go test ./internal/adapter/nginx/... ./internal/adapter/redis/... ./internal/adapter/envoy/... -run 'Test(ConfigurationChange|Rollback|CorrectnessGate)' -v` | 三个 Adapter 各自配置变更与回滚 PASS；正确性失败阻断候选 |
| D | `go test ./internal/benchmark/... ./internal/adapter/starrocks/... -run 'Test(TopologyReady|ReverseRollback|EndToEndBenchmark)' -v` | 组件逐个 Ready；退化后逆序回滚，指标恢复 |
| H | `go test ./internal/meta/... ./internal/evaluator/... -run 'Test(PlatformCandidateIsolation|PlatformBaseline|PromoteRollback)' -v` | 平台候选不进入业务 Evaluator/Pareto；Promote/回滚 PASS |
| E | `go test ./internal/gateway/... ./internal/model/... -run 'Test(PageFieldConsumer|EmptyState|TaskArtifactAudit)' -v` | 五个页面字段、空态、Diff/产物/模型调用/审计消费者均 PASS |
| F | `go test ./internal/meta/... ./internal/gateway/... -run 'Test(DecisionEvidence|RetainOrClose|EndpointCleanupGuard)' -v` | 每个节点均有消费者证据；保留/销案和清理保护 PASS |

每阶段还要启动开发服务，按对应端到端验证案例操作并保存 e2e 报告；命令中的测试由相应阶段创建，不能把不存在的测试名当作验收前提。

## 3. 阶段依赖图（含 G/H，与执行主序一致）

```mermaid
graph TD
  subgraph P0g[P 定位对齐与通用化 P0]
    P7a[P7a Core 卫生守卫 warning ✅] --> P1pre[P1-pre 批次归属清单]
    P1pre --> P1env[P1-env Pulsar E2E 硬化]
    P1env --> P1a[P1a adapter 顶层]
    P1a --> P1b[P1b controlplane]
    P1b --> P1c[P1c optimizer]
    P1c --> P1d[P1d benchmark]
    P1d --> P1e[P1e model+agent+codingagent]
    P1e --> P1f[P1f worker+knowledge+meta+global]
    P1f --> P7b[P7b Core 卫生守卫 fail]
    P7b --> P2[P2..P6]
  end

  subgraph A[A 让「人能用」P0]
    A1[A1 契约生命周期] --> A2[A2 契约页]
    A1 --> A3[A3 参数 Renderer]
    A1 --> A6[A6 依赖 BaselineJob]
    A6 --> A7[A7 基线页]
    A4[A4 探索页] --> A5[A5 证据结构]
    A8[A8 隔离解除]
  end

  subgraph G[G 登记与门禁 P1]
    G1[G1 环境/Agent/Profile 后端]
    G2[G2 依赖JSON+Secret+缺失信息]
    G3[G3 任务创建与执行门禁]
    G4[G4 审计/产物/重放统一]
    G5[G5 三套基线+BaselineLedger]
    G6[G6 Secret 脱敏与权限边界]
    G7[G7 异常状态收口]
  end

  subgraph B[B 契约驱动闭环 P1]
    B1[B1 Runner 吃契约] --> B2[B2 确定性执行]
    B3[B3 参数三态门禁]
    B5[B5 测试四态机] --> B6[B6 测试审核页]
    B7[B7 AgentPlan]
  end

  subgraph C[C 编码与算法 P2]
    C0[C0 候选 DSL ★前置] --> C3[C3 算法候选]
    C1[C1 源码优化] --> C2[C2 Diff 证据] --> C3
    C3 --> C5[C5 Pulsar 能力]
  end

  subgraph D[D 架构进化 P2]
    D1[D1 多组件拓扑] --> D2[D2 组件生命周期]
    D1 --> D3[D3 架构候选]
    D3 --> D4[D4 StarRocks 基准]
  end

  subgraph H[H 平台自身进化 P2]
    H1[H1 优化对象定义] --> H2[H2 平台自身基线]
    H2 --> H3[H3 部署与回滚]
    H1 --> H4[H4 与业务候选隔离]
    H2 --> H5[H5 可视化]
  end

  FE0T[FE0-T 前端测试入口] --> FE0[前端阶段 0：组件库]

  A1 --> B1
  A3 --> B1
  A3 --> B3
  A6 --> B4[B4 六项对账]
  A1 --> G3
  G1 --> E1[E1 环境页 UI]
  G1 --> E2[E2 Agent 页 UI]
  G1 --> G2
  G2 --> A4
  B1 --> C1
  B2 --> C1
  C0 --> C3
  B2 --> D1
  C0 --> D3
  C3 --> H1
  D3 --> H1
  G5 --> H2
  G4 --> H5
  P2 --> FE0T
  FE0 --> A2
  FE0 --> A4
  FE0 --> A7
  FE0 --> B6
  FE0 --> E1
  FE0 --> E2
  FE0 --> E4
```

**执行主序**（定位对齐后的最终顺序）：

```
P（定位对齐与通用化）→ FE0-T（前端测试入口）→ 前端阶段 0 → A → G1/G2 → B → C0
→ C（含 5 个 Adapter）→ D → G3-G7 → H → E → F
```

P 阶段内部（细化）：
```
P7a ✅ → P1-pre → P1-env → P1a → P1b → P1c → P1d → P1e → P1f → P7b → P2〔R0✅ → R1✅ → R2✅ → R3✅ → R4✅ → R5✅ → R6⛔7阻塞 → R7⛔7阻塞（合并13）→ R8✅ → 第5轮⛔9条 → R9✅ → 第6轮⛔9条 → R10✅ → 第7轮⛔8条 → R11✅ → 第8轮⛔6条 → R12✅ → 第9轮⛔8条 → R13✅ → 第10轮（可施工/有条件）→ R14✅（判据3焊死）→ 第11轮（可施工/有条件·4洞）→ R15✅（修回归·判据3不可旁路） → TDD〔🟡 PR0–PR7〕 → R16〔🟡 designated/身份表订正〕 → TDD PR8；含原 P2-fix2〕→ P2-fix1 → **P2-release（✅ P2 发布门禁）** → P3〔✅〕→ P4 → P5 → P6
```

**关键变化**：
1. **P 阶段提到最前** —— 通用化不做，后面每个 Adapter 都会往 Core 里塞产品名
2. **前端阶段 0 独立且位于 P 与 A 之间** —— 视觉组件库是所有页面的前提
3. C 阶段包含 5 个 Adapter 接入，是「通用性反证」的实际落点

## 4. 工作量估算

| 阶段 | 项数 | 人日 | 优先级 | 备注 |
|---|---|---|---|---|
| **P 定位对齐与通用化** | **10（P1–P6 六主任务 + P7a/P7b 两子任务 + P1-pre/P1-env 两前置）** | **P7a 已完成，余下待 P1-pre 后重估** | **P0（最先）** | Core 去产品化（**11 个 Core 目录，实测 473 处 / 58 文件**）+ Manifest 门禁 + 候选协议骨架 + 对象抽象（**全链路 6 个类型**）+ 知识库消费点 + 层级契约 + **静态守卫（P7a ✅ / P7b ✅ #244）** |
| A 让「人能用」 | 8 | **40d** | P0 | 契约生命周期/页面/Renderer/探索/基线/隔离 |
| G 登记与门禁 | 7 | **45d** | P1 | 登记后端、依赖+Secret、门禁、审计、三套基线、脱敏、状态收口 |
| B 契约驱动闭环 | 7 | **28d** | P1 | Runner 吃契约、确定性执行、参数门禁、测试四态机、AgentPlan |
| C 编码算法 + 样本接入 | 8 | **62d** | P2 | C0 候选 DSL + 源码链路 + **5 个 Adapter（含 NATS/Nginx/Redis/Envoy）** |
| D 架构进化 | 4 | **76d** | P2 | 多组件拓扑（19 处 `r.adapter`）+ StarRocks 基准 |
| H 平台自身进化 | 5 | **42d** | P2 | 对象/基线/部署回滚/隔离/可视化 |
| **前端阶段 0** | **2（FE0-T + 组件库）** | **15d（组件库）+ FE0-T 待估** | **P0** | **FE0-T 前端测试入口** + GlowRing/TickDial/EvidencePanel/GlassPanel/DiffViewer 及消费矩阵 |
| E 剩余页面 | 4 | **24d** | P2 | E0/E1/E2/E4 |
| F ②③ 决策 | 3 | **12d** | P3 | 逐节点决策 + 清理 |
| **合计** | **54** | **406d** | | |

> **与 codex 对齐**：codex 二次评审估 385d（不含阶段 P/前端基础设施/5 个 Adapter）。
> 加上这三块后 392d 仍可能偏低 —— **P1「Core 去产品化」实测涉及 58 文件 / 473 处违规 / 24 条测试依赖边，是最不确定的一项**。
> 排期按 **460d** 留缓冲。
>
> ⚠️ **P7a 的实测结果推翻了原估算依据**：原写「51 个文件」，实际是 **58 文件 / 473 处**，
> 且 24 条依赖边分布在 35 个 `_test.go`（其中 24 个文件文本零违规），清零需要**迁移测试**而非只改代码。
> **P1 的真实工作量必须在 P1-pre 产出批次清单后重估**，不得沿用 62d。

### 4.1 前端工作量（补此前遗漏）

原计划把前端压缩成 5 条从属任务（24d），实测前端已有 **14,718 行 / 28 个页面**，
新增 6 个页面每个都带圆环/证据链/Diff/图表，必须独立成阶段。

| 任务 | 内容 | 人日 |
|---|---|---|
| **0.1** | 视觉组件库（`GlowRing`/`TickDial`/`EvidencePanel`/`GlassPanel`/`DiffViewer`） | 6d |
| **0.2** | 空态/加载/错误/部分成功的统一模式 | 2d |
| **0.3** | 长任务进度展示（SSE 事件流复用） | 2d |
| **0.4** | 自进化可视化总体框架（程序进化 + 平台进化两个层面） | 3d |
| **0.5** | 前后端联调约定（错误码/分页/时间格式） | 2d |

**前端合计**：基础设施 15d + 页面 24d = **39d**。

## 4.5 明确的范围外（不做，但要写清为什么）

codex 要求：如果「完整平台」限定为三大验收场景，必须显式标注范围外，否则会被误认为已覆盖。

| 范围外项 | 为什么不做 | 现有状态 |
|---|---|---|
| 跨程序联合优化与全局资源调度 | 需要多个真实程序同时在线；`internal/global` 只有配额分配接线，`interference.go` 零外部引用 | `docs/gap-analysis/design-docs-landed-status.md:56` 标为部分实现 |
| 自动灰度发布 | 生产部署闭环属另一条产品线 | `production/` 有 7 个文件，未接通 |
| 多租户隔离 | 当前是单组织模型 | `organizations` 有多条记录能力，无隔离 |
| 生产环境高可用与灾备 | 属运维范畴 | 无 |
| 计费、配额、组织级权限 | `rbac` 有基础，计费无 | 部分 |
| 完整告警通知渠道 | 只有站内事件 | 无 |
| 外部依赖的自动变更 | 需求原则 13/14 明确「依赖由用户保证」 | 不做是对的 |
| 平台自身自动改自身源码并自动发布 | 极危险；H 阶段只做「候选 + 人工确认 + 可回滚」 | H3 只到「可回滚」，不自动化 |
| **大模型训练调优** | 用户明确「以后做」。需要检查点、早停、资源租约、长周期实验，与当前实验框架不是一套 | **只留「优化对象」抽象（P4），不实现任何训练相关能力** |
| **K8s 集群级调优** | 同上。需要系统级任务、干扰矩阵、SLO 全局约束 | `global` 包只有配额分配接线，`interference.go` 零外部引用 |
| **AI 网关负载策略调优** | Envoy 样本只验证「策略型候选」这条路通，不做真实多模型网关 | C8 只做 Envoy 单一组件 |

> **这些不做的判断依据**：需求文档未要求，或明确归给用户/运维。
> 若将来要做，必须先写 ADR 并更新本计划。

## 4.6 计划的完整性与范围声明

按 codex 二次评审的判定：

> 修订后仍不能称为「完整平台交付计划」。

**本计划的准确定位**：
- ✅ 覆盖需求 §1–§15 的**主线能力**（接入 → 契约 → 基线 → 优化 → 评价 → 审计）
- ✅ 覆盖 StarRocks/Pulsar 的**三大验收场景**（配置 / 编码+算法 / 架构）
- ✅ 覆盖 §12 全部 10 个页面
- ❌ **不覆盖**上面 4.5 列出的 8 项

**照着做完能得到什么**：一个能对 StarRocks 和 Pulsar 完成「配置→编码→算法→架构」全维度自进化、且全过程可在 UI 上看到、可审计可重放的平台。

**做完不能得到什么**：跨程序联合优化、自动灰度、多租户、高可用、计费等。

## 5. 关键风险

| # | 风险 | 影响 | 应对 |
|---|---|---|---|
| **R1** | **StarRocks/Pulsar 真机环境不可用** | 场景 1–3 无法验收 | 先确认测试集群可用性；不可用则用容器化部署（`container-serve` 已支持 docker） |
| ~~R2~~ | ~~算法/架构候选的表达方式未定义~~ | ~~C3/D3 无法实现~~ | **已升级为任务 C0**（codex 评审：风险应成为正式任务而非风险） |
| **R3** | **多组件拓扑（D1）改动面大** | `runner.go` 单 Adapter 假设贯穿全局 | 需先做 ADR 记录「单 Adapter → 多组件」的迁移策略 |
| **R4** | **②③ 层 23 个无调用节点** | F 阶段若接线成本过高 | 已给「包 A 接线 / 包 B 销案」的二分方案 |
| **R5** | 154 人日跨度长，中期可能失焦 | 半成品 | 每个阶段必须有独立可验收的产物，不做「全做完才算完」 |

---

## 6. 实施纪律（每项任务必须遵守）

1. **先读设计再动手** —— 每项任务的设计文档已存在（见各任务的需求依据）
2. **一特性一 PR**；PR 必须带测试
3. **不许新增无消费者字段** —— 加字段同时写清消费点
4. **不许假成功** —— 未接线就标 `wired:false`，无数据就显示「未提供」
5. **UI 与后端同步** —— 后端能力做完必须同时有可见入口，否则不算完成
6. **每阶段结束出报告** —— 按 `docs/acceptance` 既有格式

---

## 7. 与 codex 的对齐结果（2026-12-07）

codex 对照需求 §1–§15 + 40 份设计 + 真实代码，对本计划做了逐项评审。

### 7.1 codex 指出的正确问题（已修订）

| # | 问题 | 我的处理 |
|---|---|---|
| 1 | 漏掉**候选变更 Schema/DSL** —— `candidateProposal` 只有 `Config map[string]interface{}`，源码与架构变更无表达能力 | **新增 C0 任务**，排在 C3/D1/D3 之前 |
| 2 | 漏掉 13 类关键能力（程序/环境/Agent 登记、依赖 JSON、任务门禁、审计统一、三套基线、Secret 脱敏、异常状态） | **新增阶段 G（7 项）** |
| 3 | E3「平台自身进化」没有定义生产对象 ⇒ 典型 World B | **拆成阶段 H（5 项）**，先回答「优化什么、怎么证明、怎么回滚」 |
| 4 | 工作量明显低估 | **154d → 222d**；D 阶段 32d → 76d（实测 `agent.go` 有 **19 处 `r.adapter`** 直接引用） |
| 5 | F2 把 24 个节点打包决定，不符逐项验证 | 改为**逐节点**建立「生产者→消费者→API→测试→是否保留」 |
| 6 | F3 预先断言 17 个拍端点该删 | 改为**先核实**（前端消费/API 合约/文档引用/链接器保活） |
| 7 | 任务项数写 33 实际 31 | 已修正（现为 **7 阶段 32 项** + 阶段 G/H 共 **44 项**） |

### 7.2 codex 判断有误的一条（已核实）

codex 说「契约是 11 类内容，不是 10 项」。实测 `docs/RSI...需求文档.md:96-107` 是 **10 个 `- ` 列表项**（程序画像 → 组件拓扑和生命周期）。它说的第 11 项「版本、Hash、源码版本、Agent、模型、时间、产物、人工确认记录」在**下一段落**，属于「契约必须保存」的记录要求，不是「契约必须包含」的内容项。

**结论：保持 10 项，但在计划里显式区分「10 项内容」与「记录项」。**

### 7.3 codex 的最终判定（原文）

> **不能照着当前计划做完就得到完整平台。**
>
> 这是一个「补齐主要 P0/P1 以及 StarRocks/Pulsar 场景骨架」的计划，不是完成需求 §1–§15 的完整平台交付计划。

**我接受这个判定。** 修订后（新增 C0 + 阶段 G + 阶段 H）覆盖了它列出的 13 项缺口，但需注意：

**阶段 G/H 的工作量尚未估算** —— codex 未给数字，我需要再核实一次才能补全第 4 节的表。**当前 222d 是不含 G/H 的数字。**

---

## 8. 待办与本计划的状态

### 8.1 已完成

| # | 项 | 状态 |
|---|---|---|
| 1 | codex 两轮评审 + 定位对齐后的自洽性评审 | ✅ 完成（见 §7；第三轮评审结论见 §7.4） |
| 2 | 阶段 G/H 工作量估算 | ✅ 完成（G 45d / H 42d，见 §4） |
| 3 | 定位对齐（五层模型、验收矩阵、通用性约束） | ✅ 完成（`docs/architecture/platform-positioning.md`） |
| 4 | 执行主序修订为 **P → 前端0 → A → G1/G2 → B → C0 → C → D → G3-G7 → H → E → F** | ✅ 完成（见 §3） |

### 8.2 待补（排期前必须完成）

| # | 项 | 为什么必须补 | 阻塞谁 |
|---|---|---|---|
| **1** | **补 codex 第三轮评审提出的 9 条机械约束到任务清单** | positioning §10 已写规则，但计划里 P1–P7 的验收标准需逐条对齐（尤其「第三组件反证 Core 变更文件数 = 0」要变成可执行判据） | 阶段 P 开工 |
| **2** | **P1 的范围与顺序细化** | 「11 个 Core 目录去产品化」是最大不确定项（**实测 58 文件 / 473 处 / 24 条测试依赖边**）。需拆成可独立验证的小 PR，否则一个 PR 改不完也审不动 | ✅ P7a 已提供客观基线；**由 P1-pre 产出批次归属清单后关闭** |
| **3** | **细化 C6/C7/C8 三个 Adapter 的工作量** | 现在是按「一个 Adapter ≈ 8d」粗估，但 Nginx（配置解析+reload）、Redis（主从/分片）、Envoy（xDS 配置）复杂度差异大 | 阶段 C 排期 |
| **4** | **前端阶段 0 的组件接口定义** | 15d 是估的，需先定 `GlowRing`/`TickDial`/`EvidencePanel`/`GlassPanel`/`DiffViewer` 的 props 与行为，否则 6 个页面会各写各的 | 前端开工 |

### 8.3 立即可开工的项

**P7a（Core 卫生守卫）已于 2026-12-08 完成**（PR #191）。**下一件是 P1-pre**（P1 批次归属清单与口径整理）。

理由：它是 P1 一切工作范围与判据的来源。
- 守卫已给出客观基线：503 扫描 / 58 文件 / 473 条 / 24 条依赖边
- 但「哪个文件归哪一批、哪些测试要迁移」还没定 —— 不定就会边做边发现重复与冲突
- P1-env 紧随其后：全量回归是每阶段验收的一部分，Pulsar E2E 环境红不能拖到 C 阶段才处理

> 当初的判断仍成立：先有守卫，P1 的「去产品化」才有客观判据。**现在守卫已经有了，所以立刻要做的是把范围固化下来**，
> 而不是直接开始改文件。
