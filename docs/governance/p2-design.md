# P2 规格（v3）：Manifest 声明层级天花板 + 三处门禁（六环重写版 · 两路复核均判不可施工〔第 3 轮历史结论；第 4 轮 R6/R7 待做〕 · codex 第 4 轮定返工唯一执行序 R0–R7 · R0–R5 已完成；R6/R7 第 4 轮复核均提出阻塞（合并 13 条）；R8 已收口；第 6 轮两路复核判不可施工（合并 9 条）；第 8 轮两路复核仍判不可施工/有条件（合并 6 条），现处 R12 收口；R12 已把判据 2 改为「验证器自跑、不交接 log」、判据 3 补 39 个变异施加入口、判据 9 补正文去重与 counter_value 落点）；第 9 轮两路仍判不可施工/有条件（合并 8 条）；第 10 轮两路判「可施工（有条件）」——施工面无条件可施工、验收面不许发 ACCEPTED（判据 3 可只改 `_test.go` 过关、指定覆盖仅 76/92）；**R14 已焊死判据 3（A1 路径对账 / 禁 `_test.go` / A2 删除类 `added==0`）并把 designated 覆盖补到 92/92（M 39→55、token 40→56）**；**R16（2026-12-10）已把 §9.1 身份集校正为 40 行 / 130 个、判据 3 改为 D/C hybrid，并新增 `M-BC`…`M-BJ` 8 条 ⇒ M 55→63、designated 599→621（177 身份）、覆盖 130/130**）

> 状态（**v2 历史判定，保留为证据**）：**⛔ v2 两轮对抗式评审判定「不可施工」**（v1 = `21c4a6a`；v2 按架构师四条 P0 重写，逐条处置见 §13）。
> 第二轮架构师 10 条 + QA 8 条 P0 见 §12 / §14；该判定针对 2026-12-08 的 v2 版本，**不得据此施工、不得标 ACCEPTED、不得合并 #246**。
> **2026-12-09 回填记录（历史）**：codex Q1–Q7 唯一结论已到位（§12.3，第 3 轮，额度恢复后 5m32s 完成，只读核验 `git status --porcelain` 为空）。
> 结论仍判「v2 不可施工」，但 7 个决策点已定论 ⇒ 允许按 §14.3 十五条 + 本轮结论重写 v3 正文；
> 「进入施工不等于 ACCEPTED」，且原 P2-fix2 并入 P2（§14.6），执行顺序已重排。
>
> **v3 现状（2026-12-09）**：已按 §12.3 codex Q1–Q7 唯一结论 + §14.3 十五条分 **5 环重写正文**（§3.2 / §3.3 / §3.4 / §5 / §6 / §7 / §9 / §11）+ **第 6 环收口状态行与历史标注**，共 **18 个规格 commit**（规格基线 `8601f41`，当前 HEAD `bf5b449`，全文 **1906 行**）。
> **R5 现状登记（2026-12-09，现行，覆盖上方第 6 环旧登记）**：R0 ✅ 计划定位 / R1 ✅ 权威语义与声明（`6fbc940`）/ R2 ✅ 接线与可观测性（`9443f48`）/ R3 ✅ 判据用例变异对账（`7446fab`）/ R4 ✅ 机械取证（`77286dc`，14 commit）；现处 **R5 全文收口**，其后 R6 架构师第 4 轮 / R7 QA 第 4 轮。上方「5 环重写正文 / 18 个规格 commit / HEAD `bf5b449` / 1906 行」是 **第 6 环时点历史快照**，全文行数与 HEAD 以现场 `wc -l` / `git rev-parse --short HEAD` 为准（见 §0.1 统计口径行）。
> §0.3 / §5 一处交叉引用 / §7.2.1 登记行 / §10 / §12–§14 已由**第 6 环就地标注收口**，R5 复核（本环 R5）。
> **两路复核已完成（2026-12-09）**：架构师第 3 轮判「**不可施工**」、QA 复核判「**否**」（逐字原文见 §0.3 下方摘录）。
> **仍未做（R5 复核后）**：§4/§3.1/§3.5/§3.6 由 R1/R2 重写、§9 取证命令由 R4 重写、**仅 §8 由 R5 重写**；**TDD 施工 / Chrome 有头真机取证 / §9 的 9 条验收判据（全部仍是 `❌ 未取证`）** 仍未做。
> **结论**：v3 正文重写完毕 **≠ 放行**；PR #246 仍 **OPEN、不合并、不标 ACCEPTED、不进 TDD**；
> **分环规划遗漏（主理人如实标注）**：六环只覆盖 §3.2/§3.3/§3.4/§5/§6/§7/§9/§11 + 状态行，
> **§4「七问的唯一结论」（权威章节）、§8、§3.1、§3.5、§3.6 仍是 v2 原文**（与 `281abc8` byte-identical，见 §0.3 摘录），
> 与 v3 正文形成两套互斥接线口径 ⇒ 两路复核均据此判不可施工。
> **R5 订正（2026-12-09）**：上三行「分环规划遗漏」是 2026-12-09 第 3 轮时点结论；§4 已由 R1（`6fbc940`）整体重写、§3.1/§3.5/§3.6 已由 R1/R2 闭合、**仅 §8 由本环 R5 重写**；`281abc8` 引用保留为历史坐标。
> **2026-12-09 codex 第 4 轮（Q1–Q7 唯一结论，逐字回填 §12.4）**：`CODEX_EXIT=0`、5539 行、11m49s、只读取证（HEAD `ec61a1d` 未变、`git status --porcelain` 为空）。**返工唯一执行序 R0–R7**：
> `R0 计划定位 → R1 权威语义与声明（整体重写 §4）→ R2 接线与可观测性 → R3 测试/变异对账 → R4 机械取证（§9）→ R5 全文收口（§8）→ R6 架构师第 4 轮 → R7 QA 第 4 轮`。
> **R0 ✅ 已完成**（结论回填 + 任务表按依赖插入 `global-development-plan.md` §2 / §0.1，位于 P2 之后、P2-fix1 之前）；**R1 ✅ 已完成**（`6fbc940`，7 个 commit：整体重写 §4 Q1–Q7 + 同步 §0.1/§0.2/§1/§3.1/§3.3.2）。**主理人独立复核通过**：章节切片 `CHANGED 17 / IDENTICAL 67`（§0.3/§2/§5–§14/§12.1/§12.3/§12.4/§14.2/两轮摘录全 IDENTICAL）；§4 Q7 表 5 项字段 + 11 个 ID（9 demo + starrocks/pulsar，落点按 Q4 分工）+ 词表释义 + 完整复跑命令；§4 Q5 换成 `FrozenContract`/`AdmissionFacts`/`PayloadBinding` + `worker.NewJobSpec`(`job.go:121`) + 4 包装入口 + `executor.go:181`；§4 内旧口径禁用词零命中；9 demo / 5 条 `SourceType: source` / `productTokens:95` / `Run:286` / 三处词表（`hypothesis_validation.go:32-40`、`manifest.go:242`、`rbac.go:19,21`）全部现场复跑一致。**R2 ✅ 已完成**（`9443f48`，7 commit：§3.4/§3.5/§3.6/§5/§10 对齐 R1；主理人独立复核：章节切片 `CHANGED 10` 全落允许区域、§4/§6/§7/§8/§9/§11 与历史章节全 IDENTICAL、`(*Runner).Run` 真实符号 `agent.go:286`、§3.5 七字段事件 schema、四处 CAS 口径一致、§6 未动、独立观测对账在位）；**R3 ✅ 已完成**（`7446fab`，7 commit：§6/§7/§11 重写；主理人独立复核：§11.1 全组命令现场复跑一致 `37/37/comm -23 无输出/19 12 7/0/7/9/10/Run:286`，章节切片 `CHANGED 3`（仅 §6/§7/§11）`/ IDENTICAL 13`，T1–T37 与 37 个 M 编号全配对、§6/§8–§11/§11 悬空引用零命中）；**R4 ✅ 已完成**（`77286dc`，14 commit：§9 机械取证重写与 9 类命令缺陷修复）；现处 **R5**；Q2 前置链即 R0→…→R7，§4 重写是 §9 取证修复的前置，11 程序身份口径必须先于 T4；Q3 额外漏项 **§0.1/§0.2**（§12.1/§12.3/§14.2 保留历史、§2/§2.1–2.5 保留现状）**已由 R1（`6fbc940`）完成**；Q4 定 **11 个程序 / 10 个 Adapter 实例**、声明字面量按现有生产者分工落点；Q5 相对顺序不变、Q6 不再增加 codex 评审（本轮属**设计排序结论**，非施工验收通过），两路第 4 轮对同一最终正文都判可施工才进 TDD。**#246 仍 OPEN、不合并、不标 ACCEPTED、不进 TDD**。
>
> **历史封印（已失效，保留为证据）**：以下数行是 2026-12-08 回填版当时的封印。**失效原因**：第 1–5 环
> 已按 §14.3 十五条 + codex Q1–Q7 把 §3.4 / §5 / §6 / §7 / §9 / §11 正文整体重写（15 个规格 commit），
> 原文「本版只是「结论回填」，§0–§10 的设计正文一字未修」「未修的 v2 原文」「v3 不得复制任何一段」〔均为已失效历史封印的引述〕
> 在重写后不再成立；**失效日期：2026-12-09**。按 AGENTS.md「部分回填比不回填更危险」的镜像，
> 原文不静默删除、仅标注失效，**不再作为当前版本的现在时态断言**：
> - **⚠️ 本版只是「结论回填」，§0–§10 的设计正文一字未修**（QA 恢复后增量复核发现 6 已用 `git diff --unified=0` 证实）；§3.4 / **§5:428（第⑦步仍挂在 N32 死流水线）** / §6 / §7 / §9 全部是未修的 v2 原文。〔历史封印·已失效〕
> - **v3 不得复制 §3.4 / §5 / §6 / §7 / §9 任何一段**，只能按 §14.3 的 15 条处置 + codex 结论重写；否则 P0-1 死路径残留会原样带进 v3。〔历史封印·已失效〕
> - 2026-12-09 回填 codex 第 3 轮结论时，仅 §10 的 **R5 评审状态登记**与 §11 表第 12 行按「已解除」更新（二者属行政/流程状态，不是设计正文）；`git diff --unified=0` 的 hunk 全部落在 `:4` / `:59-69` / `:602` / `:736-757` / `:842` / `:848-921` / `:885` 之后，**设计正文区间 `:70-601` 零 hunk**。〔历史封印·已失效〕
> 时间：2026-12-08（v2 编写）／2026-12-09（codex 结论回填）／**2026-12-09（v3 六环重写）**　分支：`docs/p2-spec`　基线：`main` = `98921f5`；规格基线 `8601f41`
> 依据：`docs/architecture/platform-positioning.md` §5.1/§5.2/§5.3（:191-218）、§10.5（:434-444）、
> §10.6（:446-455）、§2.1（:69-90）；`docs/development/global-development-plan.md` P2 行（:193）、
> 阶段 P 机械验收第 5 条（:219）、阶段 P 交付物（:446-451）
> **R5 坐标注记（2026-12-09）**：以上行号（`:193` / `:219` / `:446-451`）是时点坐标、已漂移（P2 行现约 `:201`、交付物现约 `:461`），一律**按章节标题定位**、不写死行号。
> 体例照 `docs/governance/p7b-design.md`

---

## §0 元信息：数字口径与复现命令

### 0.1 每个数字都附完整命令（**v1 在这里错过一次，见 §13 R-9**）

| # | 数字 | 命令 |
|---|---|---|
| N1 | Core 递归扫描目录 **10** 个 | `awk '/^var checkedPackages/,/^}/' internal/governance/corehygiene/naming.go \| grep -c '"internal/'` |
| N2 | 内置 Adapter 实例 **10** 个 | `sed -n '/^func Instances/,/^}/p' internal/adapter/bootstrap/bootstrap.go \| grep -c "New("` |
| N3 | 内置程序 **11** 个（`builtinPrograms()` 函数体 **9** 个 demo 字面量 + `bootstrap.Programs()` **2** 个领域程序）；**Adapter 实例仍为 10 个（N2），两个量不同源** | `sed -n '158,281p' internal/controlplane/programs.go \| grep -cE 'ID:[[:space:]]*"[^"]*-demo"'` → **9**；11 / 10 的完整复跑脚本见下方「N3 补注」与 §4 Q7 |
| N4 | `SourceType` 为 `source` 的内置程序 **5** 条 | `grep -cE 'SourceType:[[:space:]]+"source"' internal/controlplane/programs.go` —— ⚠️ **必须用 `[[:space:]]+`**：`js-serve-demo` 是多行字面量（`programs.go:226`），用 `'SourceType: "source"'`（单空格）只得 **4**，是错的 |
| N5 | `JobSpec` 字段 **15** 个 | `awk '/^type JobSpec struct/,/^}/' internal/worker/job.go \| grep -c "^	[A-Z]"` |
| N6 | `CapabilityLevel` 常量 **5** 个（L0–L4） | `sed -n '23,37p' internal/adapter/manifest.go \| grep -c "CapabilityLevel"` |
| N7 | `controlplane.SetupRouter` 端点 **10** 个 | `grep -c "api\.\(GET\|POST\|PUT\|DELETE\)" internal/controlplane/router.go` |
| N8 | `ValidateCandidateConstraints` 非测试调用点 **1**（生产不可达） | `git grep -n "ValidateCandidateConstraints" -- '*.go' \| grep -v "_test.go"` |
| N9 | `ValidateHypothesis` 非测试调用点 **0**（仅 `:659` 自引用空转） | `git grep -n "ValidateHypothesis(" -- '*.go' \| grep -v "_test.go"` |
| N10 | `PrefilterDependencies` 非测试调用点 **0** | `git grep -n "PrefilterDependencies(" -- '*.go' \| grep -v "_test.go"` |
| N11 | `DetermineChangeType` 非测试调用点 **2**（1 死在 `ValidateHypothesis` 内、1 空转） | `git grep -n "DetermineChangeType" -- '*.go' \| grep -v "_test.go"` |
| N12 | `programRegistry` 仓储 CRUD **7** 个函数 | `grep -cE '^func \(r \*Repository\) [A-Za-z]*RegistryProgram' internal/store/repository.go`（Create/Ensure/Update/Save/Get/List/Delete） |
| N13 | `SaveRegistryProgram` 的 `DoUpdates` 列 **15** 个（手写） | `sed -n '/func (r \*Repository) SaveRegistryProgram/,/^}/p' internal/store/repository.go \| grep -o '"[a-z_]*"' \| tail -n +2 \| wc -l` —— `tail -n +2` 是**必须的**：函数体第一个引号串是 `Columns` 里的 `"id"`，不去掉会数成 16 |
| N14 | 候选执行形态 **5** 条（规则 / LLM / 远端 worker / 进程内 / 源码） | 见 §2.4 |

> **v3 定稿统计口径（R5 增补，只写命令、不写死值）**：全文行数以现场 `wc -l docs/governance/p2-design.md` 为准；
> HEAD 以现场 `git rev-parse --short HEAD` 为准；计数 base 为本文档开工 BASE `e147f67`。**正文不写死总行数与 HEAD 值**
> （写完即漂，会制造自指假数字）。可复跑命令原文：
> - `wc -l docs/governance/p2-design.md`；`git rev-parse --short HEAD`
> - `awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++; else if($0~/变松/)l++} END{print n,s,e,l+0}' docs/governance/p2-design.md`
> - `awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u | wc -l`
> - `git diff --unified=0 e147f67..HEAD -- docs/governance/p2-design.md | grep -c '^@@'`
> - 章节定位：`grep -nE '^## §10 ' docs/governance/p2-design.md`（§9.0 原始输出块里的历史 `1914:## §10` 是 R4 定稿快照，现行 §10 行号以本命令现场定位为准，不写死）。

**N3 补注（v1 单行 grep 漏多行 `js-serve-demo`：正确口径 11 个程序 / 10 个 Adapter 实例）**：

```bash
grep -cE '\{ID: "[a-z]+-demo"' internal/controlplane/programs.go                        # → 8（窄模式漏 js-serve-demo，勿用）
sed -n '158,281p' internal/controlplane/programs.go | grep -cE 'ID:[[:space:]]*"[^"]*-demo"'   # → 9（含多行 js-serve-demo :218）
grep -cE 'SourceType:[[:space:]]+"source"' internal/controlplane/programs.go          # → 5（csharp/js/js-serve/rust/php；窄模式 'SourceType: "source"' 只得 4，是错的）
sed -n '/^func Instances/,/^}/p' internal/adapter/bootstrap/bootstrap.go | grep -c "New("   # → 10（Adapter 实例，与程序数不同源）
python3 - <<'PY'
from pathlib import Path
import re, json
p = Path('internal/controlplane/programs.go').read_text()
body = p.split('func builtinPrograms() []programDef {', 1)[1].split('\n}\n', 1)[0]
ids = re.findall(r'\bID:\s*"([^"]+)"', body)
for name in ('starrocks', 'pulsar'):
    s = Path('internal/adapter/' + name + '/programs.go').read_text()
    ids += re.findall(r'\bID:\s*"([^"]+)"', s)
print('program_ids', json.dumps(sorted(ids)), 'total', len(ids), 'unique', len(set(ids)))
PY
```

期望：`program_ids ["cpp-demo", "csharp-demo", "go-demo", "java-demo", "js-demo",
"js-serve-demo", "php-demo", "pulsar", "py-demo", "rust-demo", "starrocks"] total 11 unique 11`。
**不许全文机械把「10」替换成「11」**：P2-fix1 的 Adapter 数量保持 N2 的 10 口径；
`productTokens` 在 `internal/governance/corehygiene/naming.go:95`（不是 `:61`）。

> 规则：本文件任何计数若要改，必须重跑上表命令，不许按记忆改数字。

> **既定基线（R8/Q1，2026-12-09 现场实测）**：全仓 `gofmt -l $(git ls-files '*.go') | wc -l` 在 `4e770bc` 基线为 **98**
> （pinned toolchain `/Users/zmb/rsi-toolchain/go/bin/gofmt`，`go version go1.22.5 darwin/arm64`）。
> **§9 判据 1 的 gofmt 不以全仓为空为目标**（否则判据恒假）：它只判本次改动集合
> `git diff --name-only "$BASE..$AFTER" -- '*.go'` 的 `gofmt -l` 输出为空。**全仓格式化另立 PR**，不并入 P2、不阻塞 P2。
> 另注：`gofmt -l` 即使列出未格式化文件也返回 exit 0，故「`GOFMT_EXIT=0`」是恒真条件、不得作为判定项（R7-Q1）。

### 0.2 术语（先消歧，否则整份规格会被读错）

| 词 | 含义 | 代码载体 |
|---|---|---|
| **能力等级** | Adapter 能做到什么程度 | `adapter.CapabilityLevel`，值域 **L0–L4**（`manifest.go:23-37`） |
| **进化层级** | 这次变更动到系统哪一层 | **本规格新增** `adapter.EvolutionLevel`，值域 **L1–L5** |
| **能力契约** | 六项声明整体（本规格新增） | `adapter.EvolutionContract` |
| **契约权威副本** | 运行期唯一生效的那份 | `model.ProgramRegistry.EvolutionContract`（**不是** `model.Program`，见 §2.5） |
| **准入判定** | 契约 + 一个候选 ⇒ 是否允许进入实验 | `adapter.AdmitCandidate` |
| **冻结契约** | 任务创建时从权威副本取**深拷贝**并冻结 `Version`/`Hash`；续跑不重读最新契约覆盖旧快照（§3.2.0） | `FrozenContract{Version, Hash, Body}`，注入 `agent.Runner`（`agent.go:105`）与 `optimizer.Engine`（`engine.go:197`） |
| **冻结事实 `AdmissionFacts`** | **只由 G2** 从实际候选 + 权威 schema 产出并冻结；`Kind` 不再从 `Configuration`/载荷猜（§3.2.1） | `AdmissionFacts{Kind, Level, TouchedScopes, Targets}` |
| **载荷绑定 `PayloadBinding`** | 把冻结判定与「实际执行内容」绑住；G3 比对的是**事实 ↔ 实际载荷**，不是「事实 ↔ 契约文本」（§3.2.3 规则 7） | `PayloadBinding{ContractHash, FactsHash, PayloadHash, Writes}`；`PayloadHash` 覆盖实际提交给 `ApplyConfiguration` 的载荷与生成后 worktree 完整变更集（§3.4.3） |
| **两种版本** | **契约版本**（`EvolutionContract.Version`，随契约内容变更，只用于冻结副本一致性校验 §3.2 判定 ①）≠ **行版本**（`program_registry` 独立乐观锁列，供 CAS / `If-Match` / ETag）。**契约 `Version` 不参与 CAS 比对**（§3.2.0 / §5 Q6） | `internal/model/program_registry.go` 的契约 JSONB 列 + 独立行版本列 |
| **scope 同源规则** | 契约 `Scopes` 与 `AdmissionFacts.TouchedScopes` 必须**同程序、同命名空间、同一冻结 schema 词表** `runtime`/`env`/`jvm`/`build`/`dynamic`（`internal/adapter/manifest.go:242`）；不预设第二套词表、不建映射，否则 `TouchedScopes ⊆ Scopes` 无法复现（§3.3.1 / §14.2） | `Parameter.Scope`（冻结 schema）、`EvolutionContract.Scopes` |

⚠️ **两套 L 不同源、不同值域、不建立映射**。任何把它们互相赋值/比较/转换的代码都是缺陷。
⚠️ **两套 scope 词表同样不建立映射**：契约声明与事实派生共用上表 `manifest.go:242` 的同一个词表；
`CapabilityProfile` 为 nil 时的 `UNVERIFIED` 只描述能力可实现性，**不是**准入判定态
（§3.2.2 / §3.3.3），既不作为准入失败也不作为已验证。

### 0.3 评审状态（**如实标注**）

| 评审方 | 时间 | 结果 |
|---|---|---|
| codex 第 1 轮 | 2026-12-08 18:55 | **未完成**：`ERROR: You've hit your usage limit … try again at 9:11 PM` |
| codex 第 2 轮 | 2026-12-08 19:52 | **未完成**：同一额度上限，11 秒即退出 |
| **codex 第 3 轮（唯一有效结论）** | **2026-12-09 00:59–01:06** | **✅ 完成**：Q1–Q7 唯一结论 + 结论原文，逐字回填 §12.3。判 v2 仍不可施工；P2 自造 `AdmissionFacts` 闭环、P3 不前移；原 P2-fix2 并入 P2。只读核验 `git status --porcelain` 为空 |
| **codex 第 4 轮（返工唯一执行序）** | **2026-12-09 14:03–14:15** | **✅ 完成**：Q1–Q7 唯一结论 + 结论原文，逐字回填 §12.4。`CODEX_EXIT=0`、5539 行、11m49s、只读取证（HEAD `ec61a1d` 未变、工作区为空）。**返工唯一执行序 R0–R7**；Q3 额外点名 §0.1/§0.2；Q4 定 11 程序 / 10 Adapter 实例；Q5 相对顺序不变、Q6 不再增加 codex 评审。本轮为**设计排序结论**，不构成施工验收通过或 P2 ACCEPTED |
| 架构师（对抗式）第 1 轮 | 2026-12-08 | **四条 P0 + 六条 P1**，v2 已按条返工（§13） |
| **架构师（对抗式）第 2 轮** | 2026-12-08 | **⛔ 判定 v2 不可施工**：10 条阻塞项，逐条见 §14.3 / 问题稿附录 A。**§12.1 仍是第 1 轮评审原文，不是第 2 轮**（codex 第 3 轮纠正 B，见 §14.6） |
| **QA（对抗式）** | 2026-12-08 | **⛔ 判定 v2 不可施工**：8 条 P0 + 4 条 P1 + 17 条仅人工确认项，见 §12.2 / 12.2.1 / 12.2.2 |
| **QA 恢复后增量复核** | 2026-12-08 | 回填一致性审查：8 条发现中 **5 条成立已修**（§11①②③ 虚绿 / §12.2 缺 P1 与人工清单 / §13 15↔16 列 / 状态行未封印正文 / D 节行号）、**2 条视图过期**（§14 悬空、状态封印，因复核基于 711 行中间态，实际已到 803 行）、**1 条保留**（引用格式，属全文约定，见下注）。详见 §14.5 |
| **架构师（对抗式）第 3 轮** | **2026-12-09** | **❌ 已复核：判定 v3 不可施工**。现场 Python 切片比对 `281abc8` 证实 **§1 / §2 / §4 / §8 / §3.1 / §3.5 / §3.6 与 v2 byte-identical**；§4 Q5 仍是 `Evolution` 副本 + 3 生产者 + 载荷推导 Kind，与 §3.2.0/§5 的 `AdmissionFacts` 闭环 + 4 包装入口互斥；§4 Q7 声明表仅 2 列而 §3.2.3 rule 4 要 5 项 ⇒ QA P0-4「平台全瘫而 T4 全绿」；§3.5 事件 schema 缺 `role_id`/`form_id`；`(*Runner).run` 生产不存在（真实 `(*Runner).Run` `agent.go:286`）；§8「仓储 16 列」与 §0 的 15 列冲突。结论原文见下方摘录 |
| **QA 复核（v3）** | **2026-12-09** | **❌ 已复核：判定「否」**（判据体系不足以支撑施工）。判据 1 `go vet` BASE 自指 `diff` 恒空、判据 2 `=== RUN` 数全仓 3200 而非 28 且 28 份分片 log 无生成命令、判据 5 ③ 无断言命令且空 dump 放行、判据 8 `tr -d '[:space:]'` 在 macOS 恒输出 15（期望 0）、判据 9 form_id 对「多一格/重复」负向样本放行；§6 `:907` 仍引用不存在的 `spec.ChangeKind`；「8+2=10 内置」复跑为 **11**。结论原文见下方摘录 |
| **架构师（对抗式）第 4 轮（R6）** | 2026-12-09 | **⬜ 待进行**（R5 全文收口冻结后复核同一最终正文；判可施工方可进 TDD） |
| **QA 第 4 轮（R7）** | 2026-12-09 | **⬜ 待进行**（对同一最终正文复核判据/夹具/变异/命令；与架构师第 4 轮都判可施工才开放 P2 TDD） |

**三方独立指向同一根因**：`AdmissionRequest` 的五项输入是 P3 候选协议的产物，
P2 的门禁输入模型尚未定义（§14.2）。**2026-12-09：codex Q1–Q7 已给唯一结论（§12.3）** ——
P2 自行建立冻结契约 + `AdmissionFacts` + 执行载荷绑定即可闭环，**不需要前移整个 P3**；
但原 P2-fix2（旧 worker 阻断）是 P2 正确性前提，必须并入 P2。7 个决策点不再是阻塞项，v3 可以开工；
若 codex 提出「必须改」按 AGENTS.md 反馈回路返工，不得合入后补记。
**v3 第 6 环补记 + 两路复核结论（2026-12-09）**：第 1–6 环完成 §3.2/§3.3/§3.4/§5/§6/§7/§9/§11 与状态行重写，但 §4/§8/§3.1/§3.5/§3.6 仍是 v2 原文（分环规划遗漏）。架构师第 3 轮与 QA 复核**均判不可施工** ⇒ 继续返工，**不合并 #246、不标 ACCEPTED、不进 TDD**；返工清单按 codex 给的唯一执行序插入计划后分环施工。**2026-12-09 codex 第 4 轮**：唯一执行序 R0–R7 已定（§12.4），**R0 计划定位 ✅ 完成**、**R1 权威语义与声明 ✅ 完成**（`6fbc940`）、**R2 接线与可观测性 ✅ 完成**（`9443f48`）、**R3 ✅ 完成**（`7446fab`）、**R4 ✅ 完成**（`77286dc`），现处 **R5**（R0–R4 均已闭合，R1/R2 已闭合）；P2 仍 🟡、#246 仍 OPEN。

> **交叉引用格式注记**（QA 发现 8）：本文主章节标题为 `## §N`、子章节为 `### N.N`（不带 §），
> 正文引用一律写 `§N.N`。二者指同一节，按数字比对即可；若用脚本做精确字符串匹配会 0 命中，
> 属已知约定、非缺陷。

### 第 3 轮两路复核结论摘录（2026-12-09，逐字）

> **架构师第 3 轮**：v3 **不可施工**。§4「七问唯一结论」与 v2 byte-identical（现场比对 §1/§2/§4/§8/§3.1/§3.5/§3.6 全等），Q5 仍是 `Evolution` 副本 + 3 生产者 + 载荷推导 Kind，与 §3.2.0/§5 的 AdmissionFacts 闭环 + 4 包装入口互斥；§4 Q7 声明表仅 2 列而 rule 4 要求 5 项，§3.3.2 #4 把补全推给未重写的 §4，正是 QA P0-4「平台全瘫而 T4 全绿」。另有 §3.5 缺 `role_id`、§6 编号 stale + 幽灵 `spec.ChangeKind`、§8「16 列」、标题正文打架、§0.3 状态未收口。PR #246 维持 OPEN，不合并、不标 ACCEPTED、不进 TDD。

> **QA 第 3 轮**：v3 **不足以支撑施工（否）**。判据 1/2/5/8 的机器命令自指或失效：go vet diff 恒空、`=== RUN` 数出 3200 而非 28、Chrome ①③ 无断言命令且空 dump 放行、`comm -23` 恒 15；判据 9 的 form_id 身份对「多一格/重复」负向样本放行；§6 `:907` 仍引用不存在的 `spec.ChangeKind`，#3/#4 无可红落点；「8+2=10 内置」复跑为 11。结果栏 9 条全 ❌ 属实，但「删掉它就红」未证成。

**主理人独立复核**：以 `git show 281abc8:docs/governance/p2-design.md` 做 Python 章节切片比对，确认 §1/§2/§4/§8 及 §3.1/§3.5/§3.6 IDENTICAL；form_id 负向样本（F6 + F1 重复）`diff_exit=0`；`tr -d '[:space:]'` 后行数 0（原始 15 字段）；`git grep -n ChangeKind -- internal/worker/job.go` 零命中；`builtinPrograms()` 函数体 9 个 demo + `bootstrap.Programs()` 2 个 = **11**。两路结论成立。

### 第 4 轮 codex 结论摘录（2026-12-09，返工唯一执行序）

> **codex 第 4 轮（结论原文，150 字内）**：给唯一结论：按计划定位→权威语义与声明→接线与可观测性→测试变异→机械取证→全文收口→架构师第四轮→QA第四轮返工。最危险的是声明残缺导致全拒，而 T4 仅验 Declared 仍全绿。两路均判可施工才进 TDD；P3 不前移，旧 worker 阻断留在 P2，#246 保持 OPEN。

> **给唯一结论：P2 继续返工；唯一顺序是「计划定位 → 权威语义与声明 → 接线与可观测性 → 测试/变异对账 → 机械取证 → 全文收口 → 架构师第 4 轮 → QA 第 4 轮」。不前移 P3，不前移 P2-fix1，旧 worker 阻断继续并入 P2。两路复核都判可施工后才进入 TDD，不增加一次强制 codex 评审。**

**主理人独立复核 codex 引用的数字**（按项目纪律「codex 引用的行号/表名/数字必须自己 grep 复跑」）：

- `builtinPrograms()` 函数体 `internal/controlplane/programs.go:158-281` 内 **9 个 demo**（含多行 `js-serve-demo` `:218`）+ `internal/adapter/bootstrap/programs.go:21` 的 `bootstrap.Programs()` **2 个** = **11 个程序**；`Instances()`（`bootstrap.go:23`）内 `New(` 计数 **10 个 Adapter 实例** ⇒ 两个量不同，**不得全文机械把「10」换成「11」**。
- `productTokens` 实际在 `internal/governance/corehygiene/naming.go:95`（问题稿 Q4 写 `:61` 有误；codex 取证读 `:95`，未被带偏）。
- §4 Q7「5 条 `SourceType: source`」**成立**：csharp-demo / js-demo / js-serve-demo / rust-demo / php-demo；其中 `js-serve-demo` 写作多空格 `SourceType:    "source"`，窄 grep 模式 `'SourceType: "source"'` 只数到 4 ⇒ **不能把对的改错**。
- 17 项人工确认清单 `docs/governance/p2-design.md:1642-1663` 用 `grep -cE "^> \| [0-9]+ \|"` → **17**（BSD `grep -E` 里 `\>` 是词尾锚点，把模式写成 `"^\> \|"` 会静默假 0；本项目第 N 次踩「POSIX ERE 不认 \s / \b、BSD grep 的 \> 是词尾锚点」这类静默归零）。
- `internal/adapter/evolution.go` 当前**不存在**（§3.1 指向的是 P2 待新建的中性契约类型文件）。
- v3 §5 `:761-765` / §9 `:1361-1365` 已定 **4 个包装入口**：`agent.candidateJobSpec`（`agent.go:893`）/ `worker.NewJobSpecWithAdapter`（`adapter_identity.go:151`）/ `RegistryJobSpecSource.BuildJobSpecForRun`（`job_spec_source.go:182`，`:218` 直调）/ `controlplane.remoteJobSpec`（`runner.go:814`）；基础构造 `worker.NewJobSpec`（`job.go:121`）。§4 Q5 `:636-641` 仍写「3 个 JobSpec 生产者 + `Evolution` 副本 + Kind 从载荷推导」⇒ **两套互斥口径成立**，返工 R1 必须整体重写 §4。

---

## §1 目标与非目标

### 目标

1. **六项声明**（`positioning.md:193-200`）落到一个类型化能力契约，**按程序**声明、**单一权威副本**。
2. **三处门禁**（`:450-452`）：按 §3.2.1 的 **G1 支线准入（Kind/Level + 冻结契约有效性）/
   G2 完整四查并产出冻结 `AdmissionFacts` / G3 完整复校 + 核对事实与实际载荷绑定**分层，
   共用 `AdmitCandidate` 纯函数与同一个 `AdmissionRequest`，且**按 §3.4.2 五形态矩阵逐形态标注真实挂点**
   （F1/F4 同进程内存无 G3；F5 的 G2 并入两分支汇合后的完整终校，门禁数 **✓✓**）。
   **不得误写成「所有形态都有三个独立点」**，也不得沿用 v2 的调用点总数当架构目标。
3. **拒绝原因可见**（`:454`）：API 返回 `verdict + code + reason`，前端展示天花板与拒绝原因；**任何一处不得静默丢弃**。
4. **天花板变更走契约 + 审批，不能运行时改**（`:455`）：复用既有 RBAC（`ActionCreateProgram` / `ActionApprove`）。
5. **机械验收第 5 条**（`global-development-plan.md:219`）：超天花板候选在生成/预筛/执行三处都被拒绝，且拒绝原因可见。

### 四条硬约束（违反任何一条 = 返工）

1. **不许出现「门禁写好了但生产不跑」**。本仓已有两例（23 节点流水线、①-A 24 节点编排，`n32_liveness_test.go:5-12`），
   且候选预筛/假设校验/变更类型判定**三者今天全在此列**（N8/N9/N10/N11）。
2. **不许只覆盖「配了模型 + 有远端 worker」这一种形态**。默认部署走规则化 Engine（`runner.go:643-674`）、
   无匹配 worker 时回退进程内（`agent.go:861-870`）、源码候选不走 worker（`agent.go:1580-1582`）——
   只保一格就是假绿（§2.4 五形态矩阵）。
3. **不许用「未声明 ⇒ 不限制」兜底**。未声明必须落到**最保守的可执行上限**，且状态**对外可见**。
4. **不许让任何既有判据变松**。§6 逐条回答，**变松的一条都不许留**。

### 非目标

| 不做 | 理由 / 归属 |
|---|---|
| L1–L5 各自的**验证契约内容** | **P6**。P2 只声明「层级 → 契约 ID」的映射，不实现被引用物 |
| **多级审批工作流** | 复用 `ActionApprove` 够用；完整流程属 P6 |
| `CandidateChange` 外层协议（Evaluator ID / 回滚协议版本 / 目标 Object 集合 / 变更子类型） | **P3，不前移**。P2 已自造**冻结契约 + G2 产出并冻结 `AdmissionFacts` + `PayloadBinding`** 的自洽闭环（§3.2.0），不再要求「候选只带层级/作用域两项」；P2 不承诺「P3 零改动」，**只承诺判定函数签名 `AdmitCandidate(AdmissionRequest) Admission` 不因 P3 而变**，且不再沿用 v2「P3 必须回头改 P2 的 5 条」（§4 Q1 / §4 Q4 / §12.4 Q5） |
| 「创建候选」的持久化与列表页 | **P3**（实测无 `/candidates` 端点，见 §4 Q6） |
| 填 `CapabilityProfile`（10 个内置 Adapter 全 nil） | 独立任务 **P2-fix1**；P2 只把因此造成的「无法判定」显式标成 UNVERIFIED |

---

## §2 现状判定链（base 逐行核实）

### 2.1 六项声明：只有一项沾边

| 声明项 | 现状 | 证据 |
|---|---|---|
| 最高支持层 | **有但是另一把尺子**：`CapabilityLevel` L0–L4，且**仅格式校验** | `manifest.go:23-37`；`registry.go:331-334` |
| 支持的作用域 | 只有参数级 `ParameterSchema.Scope`，不是程序级作用域 | `manifest.go:242-243` |
| 允许的变更类型 | 无声明；`DetermineChangeType` 现算且**生产零调用**（N11） | `hypothesis_validation.go:108-152` |
| 禁止修改的边界 | **无**（`PermissionManifest.Filesystem.Deny` 是插件沙箱，不是进化边界） | `permission.go:47-48` |
| 对应验证契约 | 不内嵌；`CorrectnessContract` 与层级无关联 | `model.go:129-138` |
| 所需先验与审批等级 | **无**（`internal/adapter` 全文无 Approval 字段） | — |

### 2.2 门禁现状：一处都没在生产跑

| 门禁 | 现状 |
|---|---|
| 生成 | 活路径只校验**数量/空值/参数值域**：`enforceCandidateCount`（`agent.go:1286-1312`）、`nonEmptyConfigs`（`:1350-1358`，**完全静默丢弃**）、`normalizeConfig`（`:1902+`，**改写不拒绝**） |
| 预筛 | `ValidateCandidateConstraints`（`candidate_prefilter.go:122`）四项**一项都不查**，唯一调用点在 N32 判死的流水线（N8） |
| 执行前 | `worker.Executor.Execute`（`executor.go:164-269`）零声明校验；`JobSpec` 15 字段里没有层级/作用域/候选哈希/契约指纹（N5） |

### 2.3 三条致命通道

**通道 A：门禁接错层 —— 接在「判定规格而非执行路径」上。** 见硬约束①。

**通道 B：未声明 ⇒ 默认放行，而默认值没人看得见。**
`CapabilityProfile` 已是先例：10 个内置 Adapter 全 nil，且 nil 被写成「兼容放行」（`manifest_capability.go:29-37`、`preflight.go:91-94`）。
照此办理，任何一个新程序忘了声明就自动获得无上限权限，且报告上看不出「没声明」还是「声明了不限」。

**通道 C（v2 新增，架构师查出）：只覆盖一种执行形态。** 见 §2.4。

### 2.4 候选实际有 5 条执行形态（**v1 最大的漏洞**）

| # | 形态 | 触发条件 | 代码位置 | v1 门禁覆盖 |
|---|---|---|---|---|
| F1 | **规则化 Engine** | 未配置任何模型（**默认部署**） | `runner.go:643-674`（`optimizer.NewEngine(...).Run(...)`）；候选循环 `engine.go:689` → `cm.Add` `:699` | ❌ 完全绕过 agent |
| F2 | LLM Agent | 配了模型且 enabled | `runner.go:598-642` → `agent.go:286 Run` → 候选循环 `:574` | ✅ |
| F3 | 远端 worker 执行 | dispatcher 非 nil 且有匹配在线 worker | `agent.go:861-870` → `candidateJobSpec` `:894` → `worker.Executor.Execute` | ⚠️ 仅执行处 |
| F4 | 进程内执行 | dispatcher 为 nil 或无匹配 worker；serve 模式强制进程内 | `agent.go:862`（`runExperiment`）、`runner.go:666-669` | ❌ |
| F5 | 源码支线 | 参数轮已有成功评价（`agent.go:782-784` 否则 `NoMeasurementError` 直接返回）+ adapter 实现源码接口 + 配了 `optimizer_source` 模型 | `agent.go:795` → `RunSourceOptimization` `:1406`；**不走 worker**（`:1580-1582`） | ❌ |

> 结论：只挂 agent 或只挂 worker 的方案，最多覆盖 5 条里的 2 条。§3.4 给全矩阵。

### 2.5 程序契约的权威副本今天在哪（**v1 选错了表**）

`internal/model/program_registry.go:5-17` 原文：`program_registry` 存「控制平面可选的程序定义」，
`programs` 存「某个项目下的一次接入实例」，「**两者语义不同、生命周期不同，故不复用同一张表**」。
仓储全部 CRUD 都在 `ProgramRegistry`（N12：7 个函数，`repository.go:754/762/776/783/795/807/815`）。
⇒ 契约必须落在 `model.ProgramRegistry`；落 `model.Program` 会「写进去、运行期永远读不到」。

---

## §3 目标设计

### 3.1 能力契约（`internal/adapter/evolution.go`，Core，无产品名）

> **文件状态**：`internal/adapter/evolution.go` 是 **P2 待新建的中性契约类型文件，当前不存在**
> （`ls internal/adapter/evolution.go` → `No such file or directory`）；下方代码块是目标结构，不是现状代码。
> **声明生产者分工（codex 第 4 轮 Q4 唯一结论）**：
> - **Core `EvolutionContract`** 只放中性类型、合法性校验、规范化、深拷贝、指纹与准入算法，**不认识产品 ID**；
> - **领域 Adapter** 生产自己程序的实际声明值（各自 `DefaultProgram()`）；
> - **bootstrap** 只做汇总接线（`Programs()` 继续调用两个 `DefaultProgram()`）；
> - **controlplane** 通过中性 `ProgramDecl` 搬运 / 持久化 / 消费，**不分产品写 switch**。
>
> 不把两个领域程序硬塞进一个 Core 文件，也不因 bootstrap 是 Composition Root 就把领域声明迁到
> bootstrap；真实 Registry＋bootstrap 集成夹具放 `tests/` 验收层，Core 本地测试只用中性注入数据
> （五项实际值与唯一落点见 §4 Q7）。规格描述 Core 包路径时不写产品名字面量。

```go
type EvolutionLevel string // L1..L5，与 CapabilityLevel(L0..L4) 不同源

// TargetKind 让「禁止修改的边界」不再是裸字符串。
type TargetKind string // "PARAM" | "PATH" | "MODULE" | "TOPOLOGY"

type ForbiddenTarget struct {
    Kind  TargetKind `json:"kind"`
    Value string     `json:"value"`
}

type PriorRequirement struct {
    Level       EvolutionLevel `json:"level"`        // 该先验适用于哪一层
    ChangeTypes []string       `json:"change_types"` // 且适用于哪些变更类型（空 = 不限）
    Items       []string       `json:"items"`
}

type EvolutionContract struct {
    Version int    `json:"version"` // 单调递增；P3 的「冻结契约版本」靠它
    Hash    string `json:"hash"`    // 内容指纹（canonical JSON，见 §3.2 规则 5）

    Declared bool           `json:"declared"`
    MaxLevel EvolutionLevel `json:"max_level"`                     // ① 最高支持层
    Scopes   []string       `json:"scopes"`                        // ② 支持的作用域
    AllowedChangeTypes []string `json:"allowed_change_types"`      // ③ 允许的变更类型
    ForbiddenTargets   []ForbiddenTarget `json:"forbidden_targets"` // ④ 禁止修改的边界

    // ⑤ 对应验证契约：**按层级**映射（positioning.md:199「每个层级用哪套验证」）
    VerificationByLevel map[string]string `json:"verification_by_level"`

    Priors        []PriorRequirement `json:"priors"`         // ⑥ 所需先验（绑定层级/类型）
    ApprovalLevel string             `json:"approval_level"` // ⑥ 审批等级
    ApprovalRoles []string           `json:"approval_roles"` // ⑥ 谁来批（RBAC 角色名）
}
```

**六项逐项对齐 `positioning.md:193-200`**：

| 原文 | 字段 | 说明 |
|---|---|---|
| 最高支持层 | `MaxLevel` | — |
| 支持的作用域 | `Scopes` | 语义：变更**触碰**的作用域名集合必须 ⊆ 本集合；**scope 同源规则**：契约 `Scopes` 与 G2 派生的 `AdmissionFacts.TouchedScopes` 必须**同程序、同命名空间、同一冻结 schema 词表** `runtime`/`env`/`jvm`/`build`/`dynamic`（`internal/adapter/manifest.go:242`）；不预设第二套词表、不建立映射，否则 `TouchedScopes ⊆ Scopes` 无法复现（§0.2 / §3.3.1 / §14.2） |
| 允许的变更类型 | `AllowedChangeTypes` | 取现有 5 个 `ChangeType`（`PARAMETER/CONFIG/RUNTIME/SOURCE/ARTIFACT`）。positioning 说「具体的 `CandidateChange` 子类型」——**子类型今天不存在**，是 P3 产物；本字段是字符串列表，P3 加子类型时**不用改结构**，但**必须改语义校验**（§4 Q4） |
| 禁止修改的边界 | `ForbiddenTargets` | 四类 `TargetKind`：参数名 / 文件路径 / 模块 / 拓扑元素。v1 只有「参数名/路径前缀」两类，不够 |
| 对应验证契约 | `VerificationByLevel` | **v1 是单值 ID，无法表达 L1→A、L3→B，属缺项** |
| 所需先验与审批等级 | `Priors` + `ApprovalLevel` + `ApprovalRoles` | v1 的 `RequiredPriors` 是裸字符串、不绑定层级，属半覆盖 |

**载体与权威顺序（§13 R-1 整改）**：

- **唯一权威副本**：`model.ProgramRegistry.EvolutionContract`（JSONB 列，表 `program_registry`）。
- **两种版本必须分开（与 §3.2.0 / §5 Q6 同一口径）**：契约 `Version`（`EvolutionContract.Version`，
  随契约内容变更，只用于冻结副本一致性校验 §3.2 判定 ①）与 `program_registry` 的**独立行版本列**
  （每次成功写入自增，供 CAS / `If-Match` / ETag）是不同来源、不同语义的两个量；
  **契约 `Version` 不参与 CAS 比对**，二者不必相等、不得互相代用。
- **代码声明只作种子/缺失回填**：内置程序写 `programDef.Evolution` / `adapter.ProgramDecl.Evolution`，
  启动同步时**仅在 DB 无该字段时回填**；DB 已有 ⇒ **不覆盖**（与既有 `EnsureRegistryProgram` 的 `DoNothing` 一致）。
- **代码与 DB 不一致必须可见**：回填被跳过且内容不同 ⇒ 记 WARN 审计（不是静默）。
  理由：静默 `DoNothing` 会让「代码改紧了但线上还是旧的」永远查不到。
- **仓储列清单必须同步**：`SaveRegistryProgram` 的 `DoUpdates` 是**手写 15 列**（N13），
  不加 `evolution_contract` 就退化成「插入成功、更新丢失」—— 本仓已踩过 `DoUpdates` 漏字段，测试必须两段式（§7 T7）。
> R5 订正（2026-12-09）：本条只点出契约列，属局部口径；R2 起权威口径为「原 15 列集合 ＋ `evolution_contract` 契约列 ＋ 独立行版本列」，两列必须一起加进 `DoUpdates` 与 `AutoMigrate`，按列名集合身份断言（§3.6:699-704 / §5 Q6 / §12.4:2997）。本条不排斥行版本列。
- **通用 `PUT /programs/:id` 必须保留契约**：`ProgramHandler.Update`（`program_handler.go:156`）从零构造 `programDef`，
  不显式处理会静默清零 ⇒ 通用更新与专用更新走同一个契约 service。
- **外部插件只有 Adapter Manifest**（`remote/external_manifest.go:15-34` 无 Evolution）：程序契约仍来自 `program_registry`，
  **不为插件再造第三份默认**。

### 3.2 准入判定（唯一判定函数）

#### 3.2.0 P2 自洽闭环（Q1 唯一结论；P3 不前移）

任务创建时从 `ProgramRegistry` 取 `EvolutionContract` 的**深拷贝**并冻结 `Version`/`Hash`，显式注入
`agent.Runner`（`agent.go:105` 的 `New` 今天无契约入参）与 `optimizer.Engine`（`engine.go:197` 的
`NewEngine` 今天无契约入参）。G2 从**实际候选 + 权威 schema** 产出并冻结 `AdmissionFacts`，不再由
调用方从 `Configuration` 猜 `Kind`。`JobSpec` 携带契约副本、冻结事实与**执行载荷绑定摘要**；
**续跑不得重读最新契约覆盖旧快照**（`runner.go:634` 的 `ResumeFrom` 只校验目标哈希，不重建冻结语义）。

```go
// AdmissionFacts 只由 G2 产出并冻结；字段由 Q1 给定，不新增。
type AdmissionFacts struct {
    Kind          ChangeKind
    Level         EvolutionLevel
    TouchedScopes []string
    Targets       []ForbiddenTarget // 同 §3.1 TargetKind 词表
}

type FrozenContract struct {
    Version int
    Hash    string            // canonical JSON，规则 5
    Body    EvolutionContract
}

type PayloadBinding struct {
    ContractHash string
    FactsHash    string
    PayloadHash  string            // 覆盖实际执行内容，见规则 7
    Writes       []ForbiddenTarget // 实际提交给 ApplyConfiguration 的全部写入键
}

// AdmissionStage 三值闭合，不允许空值：空 ⇒ INVALID + STAGE_MISSING（见下「阶段必填」）。
type AdmissionStage string

const (
    StageBranch    AdmissionStage = "STAGE_BRANCH"    // G1 支线准入
    StagePrescreen AdmissionStage = "STAGE_PRESCREEN" // G2 预筛 / 完整四查
    StageExecution AdmissionStage = "STAGE_EXECUTION" // G3 执行前复校
)

type AdmissionRequest struct {
    Contract FrozenContract
    Facts    AdmissionFacts
    Binding  PayloadBinding
    Stage    AdmissionStage // B1：阶段从 req.Stage 读，AdmitCandidate 签名不变
}

type AdmissionVerdict string // PASS / REJECTED / INVALID

type Admission struct {
    Verdict        AdmissionVerdict
    Code           string
    Reason         string // 稳定可复现、带实测数字
    EffectiveLevel EvolutionLevel
    Declared       bool
}

func AdmitCandidate(req AdmissionRequest) Admission
```

**阶段必填（B1 唯一结论）**：`AdmitCandidate(req AdmissionRequest) Admission` 的**签名保持不变**，
阶段从 `req.Stage` 读、**不新增形参**（§4 Q4 的「签名不因 P3 而变」承诺仍成立）。判定入口**先于 ①**
校验 `req.Stage`：取值必须是 `STAGE_BRANCH` / `STAGE_PRESCREEN` / `STAGE_EXECUTION` 三值之一，
**空值或词表外值 ⇒ `INVALID` + `STAGE_MISSING`**，不得默认成任一阶段。`STAGE_MISSING` 只是 B1 已定
「三值闭合」判定的**落点命名**，不新增状态、不新增字段、不引入 Q1–Q7 之外的设计决策。
`Stage` 字段与阶段相关判定见 §3.2.2「适用阶段」列；`STAGE_BRANCH`（G1）只执行 ①②⑤⑥ 四步。

**边界（Q1）**：P2 **不需要前移 P3** 的 `CandidateChange` 外层协议。positioning §10.5（`:434-444`）列的
`Evaluator ID` / `回滚协议版本` / `目标 Object 集合` 属 **P3**；P2 只用 `Version`+`Hash` 把契约冻住、
用 `AdmissionFacts` 把本次判定冻住、用 `PayloadBinding` 把执行内容绑住，三者构成自洽闭环，
P2/P3 相对顺序不变。**契约版本（`EvolutionContract.Version`）与行版本（`program_registry` 行乐观锁列）
是两个不同的量，需分别定义**；Q6 的 CAS / ETag / 428 / 412 / 409 属 §5，本环不展开。

#### 3.2.1 G1/G2/G3 分层（Q2 唯一口径）

| 阶段 | 职责 | 必查内容 | 不得做 |
|---|---|---|---|
| **G1 支线准入** | 支线进入前判 Kind/Level + 冻结契约有效性 | `Facts.Kind` 合法性、冻结契约 `Version/Hash` 一致性与自校验 | 不查 scope/target（见下），**不得伪造空 `TouchedScopes`/`Targets` 取得 PASS** |
| **G2 预筛 / 完整四查** | 产出并冻结 `AdmissionFacts` | **层级 / 作用域 / 变更类型 / 禁止边界四项全查**（positioning §10.6 `:446-455`） | 不得只取「与基线不同」的键；不得用 `Kind.MinLevel()` 当实际 Level |
| **G3 执行前** | **完整复校 + 核对事实与实际载荷绑定** | 重跑四查并比对 `PayloadBinding.Writes`/`PayloadHash` 与实际执行内容 | **不能只重推 `Kind`**：抓不到同 Kind 下参数键/值/目标/源码变化 |

- **G1 不查 scope/target 不违反 §10.6**：`:451` 把四项校验放在**预筛**（G2），支线准入只管 Kind/Level；
  但 G1 的 PASS 不得依赖「空集合恒真」——空事实必须由 G2 补齐后再判，G1 只放行到 G2，
  **不得伪造空集合取得 PASS**（§14.3 第 11 条的 F1 假绿）。
- **最低层级 ≠ 实际层级**：`ChangeKind.MinLevel()` 是**保守下界**（如 SOURCE 最低 L2），
  **不能证明任意源码变更就是 L2**；无法确定层级的候选 ⇒ `INVALID`，**不得降格为 L2 放行**。
- **摘要覆盖实际执行内容**：`PayloadHash` 必须覆盖实际提交给 `ApplyConfiguration` 的载荷与生成后
  worktree 的完整变更集（§3.4 F5），**不只覆盖契约文本**；G3 比对的是「事实 ↔ 实际载荷」，
  不是「事实 ↔ 契约文本」。
- **阶段映射（B1）**：G1 ⇒ `req.Stage = STAGE_BRANCH`、G2 ⇒ `STAGE_PRESCREEN`、G3 ⇒ `STAGE_EXECUTION`；
  三处门禁是**同一个 `AdmitCandidate` 按 `req.Stage` 分派适用步骤**，不是三个函数。

#### 3.2.2 判定顺序固定，失败码唯一

| # | 检查 | 适用阶段 | Code | Verdict | 依据 |
|---|---|---|---|---|---|
| ① | 冻结契约 `Version/Hash` 可解析且与注入副本一致；契约自校验（规则 4） | `STAGE_BRANCH` / `STAGE_PRESCREEN` / `STAGE_EXECUTION`（全部） | `DECLARATION_INVALID` | INVALID | Q1 |
| ② | `Facts.Kind` 合法 | `STAGE_BRANCH` / `STAGE_PRESCREEN` / `STAGE_EXECUTION`（全部） | `KIND_UNKNOWN` | INVALID | Q2 |
| ③ | `Facts.Level` 可解析且由 G2 从实际候选确定（**不取 `MinLevel()` 兜底**） | `STAGE_PRESCREEN` / `STAGE_EXECUTION`（**仅 G2/G3**；G1 尚无候选，Level 由 G2 定） | `LEVEL_UNKNOWN` | INVALID | Q2 |
| ④ | 事实完整性：`TouchedScopes`/`Targets`/`Writes` 齐全；任一 scope 缺失 / 未知参数 / 歧义映射 | `STAGE_PRESCREEN` / `STAGE_EXECUTION`（**仅 G2/G3**；G1 不查 scope/target） | `FACTS_INCOMPLETE` | INVALID | Q3 |
| ⑤ | `Level ≤ MaxLevel` | `STAGE_BRANCH` / `STAGE_PRESCREEN` / `STAGE_EXECUTION`（全部） | `LEVEL_ABOVE_CEILING` | REJECTED | §10.6 |
| ⑥ | `Kind ∈ AllowedChangeTypes` | `STAGE_BRANCH` / `STAGE_PRESCREEN` / `STAGE_EXECUTION`（全部） | `KIND_NOT_ALLOWED` | REJECTED | §10.6 |
| ⑦ | `TouchedScopes ⊆ Scopes` | `STAGE_PRESCREEN` / `STAGE_EXECUTION`（**仅 G2/G3**） | `SCOPE_NOT_ALLOWED` | REJECTED | §10.6 |
| ⑧ | `Targets` 不命中 `ForbiddenTargets` | `STAGE_PRESCREEN` / `STAGE_EXECUTION`（**仅 G2/G3**） | `FORBIDDEN_TARGET` | REJECTED | §10.6 |
| ⑨ | G3：`Facts` 与 `PayloadBinding` 对齐实际执行内容 | `STAGE_EXECUTION`（**仅 G3**） | `BINDING_MISMATCH` | REJECTED | Q2 |

> 「适用阶段」列是 B1 的唯一结论：**G1（`STAGE_BRANCH`）只覆盖 ①②⑤⑥ 四步**，
> ③④⑦⑧⑨ 在 G1 阶段**不执行**（不是「通过」，是「不适用」）。
> **G1 的 PASS 只表示「可以进入 G2」，不表示准入通过**；`Admission.EffectiveLevel` 在 G1 阶段可为
> `L1` 保守值并标 `Declared` 真值，最终 `EffectiveLevel` 由 G2 产出冻结事实后确定。
> **G1 不得因 `TouchedScopes`/`Targets` 为空而判 `FACTS_INCOMPLETE`**（那会使每条支线在进入 G2 前被全拒，
> 即 QA P0-4「平台全瘫」翻版）；G1 的判定**只覆盖 ①②⑤⑥**。
> ⑦/⑧ 在 G2/G3 仍受 §3.3.2 #2「`Declared=false` 未声明跳过」约束（该跳过语义的活性由 §7.3 M-AK 钉住）。

> ④/⑨ 两项 Code 只是 Q3/Q2 已定判定的**落点命名**，不新增状态、不新增字段、不引入 Q1–Q7 之外的
> 设计决策。`UNVERIFIED` **不是**准入判定态，只留给能力可实现性（§3.3）；scope **已知但不被允许**
> 才用 `REJECTED`，scope **缺失**一律 ④ `INVALID`。

#### 3.2.3 确定性规则（架构师 P1-6 / P0-3；不落实则 reason/指纹漂移）

1. **错误优先级**：按 ①→⑨，先命中先返回；同一步多个违规按「排序后的首个」报。
2. **集合规范化**：判定前对所有输入集合去重 + 按字节序排序；reason 引用排序后首个元素。
3. **四种 `TargetKind` 的确定性匹配**（v2 只定义 PATH，架构师 P0-3 ⇒ ⑧ 对另外三种不可实现，本环补齐）：
   - **PATH**：先 `path.Clean`、统一 `/`、去末尾 `/`；拒绝 `..` 上跳与绝对路径。相等命中；或 forbidden
     为目录前缀且以 `/` 为界（`src/a` 命中 `src/a/b.go`，**不**命中 `src/ab/c.go`）。
   - **PARAM**：按**规范化参数名精确相等**匹配（trim + 命名空间/大小写规范化后字符串相等），
     **不用路径前缀**、不做子串/通配；边界 `Value` 必须是完整参数名，命中一个键即拒绝。
   - **MODULE**：规范化模块名精确相等；空 `Value` 视为非法，不做子串匹配。
   - **TOPOLOGY**：规范化拓扑元素标识精确相等；空/非法 `Value` ⇒ `DECLARATION_INVALID`，不做路径前缀。
   - 候选侧与边界侧**共用同一个规范化函数**；`Kind` 不在 `PARAM/PATH/MODULE/TOPOLOGY` 词表或
     `Value` 为空 ⇒ 契约自校验失败（INVALID），**不得静默忽略第 ⑧ 步**。
4. **契约自校验**（第 ① 步，顺序固定）：`Declared` 时 `MaxLevel` 可解析 → `AllowedChangeTypes` 全合法 →
   `Scopes` 非空 → `VerificationByLevel` 至少覆盖 `MaxLevel` → `ApprovalLevel` 合法。
   任一项不满足即 `INVALID`，拒绝一切候选（声明了一半的契约不是「宽松」，是「错」）；
   `Declared=false` 的跳过规则见 §3.3。
5. **canonical JSON**：`Hash` 用「字段固定顺序 + map key 排序 + nil 与空切片统一 `[]` + 不转义 HTML +
   数字最小表示」，由**一个函数**产出，禁止调用方各自 `json.Marshal`。
6. **层级来源**：`Kind.MinLevel()` 只作下界展示，**不得**作为 `Facts.Level` 的缺省值参与 ⑤；
   `Level` 由 G2 从实际候选 + 冻结 schema 确定，无法确定 ⇒ ③ `INVALID`。
7. **载荷摘要**：`PayloadBinding.Writes` = 实际提交给 `ApplyConfiguration`
   （`internal/optimizer/engine.go:700`）的候选**全部写入键**排序去重；`PayloadHash` 覆盖这些键与生成后
   worktree 的完整变更集（§3.4 F5），**不只覆盖契约文本**。

**为什么只有三态、没有 `BLOCKED` / `UNVERIFIED`**：准入是 `(冻结契约, 冻结事实, 载荷绑定)` 的
**纯函数**，不依赖拓扑/基线/外部可达性，不存在「当前无法验证」。`PrefilterVerdict` 需要 `BLOCKED`
是因为它读基线指标与依赖观测（`candidate_prefilter.go:75-80`）；`UNVERIFIED` 只描述能力 Profile
可实现性（§3.3）。搬进来只会造出永远不可能出现的分支 —— 装饰断言。

**数字纪律（每个行号附复跑命令；POSIX ERE 不认 `\s`/`\b`，一律 `[[:space:]]`）**：

```bash
git grep -n "ApplyConfiguration" -- internal/optimizer/engine.go   # → :700
git grep -n "Scope" -- internal/optimizer/space.go                  # → :67 / :171
sed -n '240,244p' internal/adapter/manifest.go                      # → Scope 词表 runtime/env/jvm/build/dynamic
sed -n '434,455p' docs/architecture/platform-positioning.md        # → §10.5 / §10.6
git grep -n "ResumeFrom" -- internal/controlplane/runner.go         # → :634 续跑不重建冻结契约
sed -n '103,107p' internal/agent/agent.go                           # → :105 New 无契约入参
sed -n '195,199p' internal/optimizer/engine.go                      # → :197 NewEngine 无契约入参
```

### 3.3 未声明 / 契约残缺

#### 3.3.1 F1 事实口径（Q3 唯一）

F1（无模型默认部署，`runner.go:643-674`）的 `AdmissionFacts` 由 G2 从**实际提交给
`ApplyConfiguration` 的候选**产出，**不得留空**：

- **`Targets`** = 该候选**全部写入键**排序去重的 `{PARAM, 参数名}` 集合，**覆盖全部键，
  不能只取「值与基线不同」的键**：提交相同值仍可能写（`internal/optimizer/engine.go:700`）；
  只取差异键会让 §3.2 ⑧ 恒 PASS（F1 空集合假绿，§14.3 第 11 条）。
- **`TouchedScopes`** = 这些参数在**冻结 schema** 中 `Parameter.Scope` 的并集
  （`internal/optimizer/space.go:67`/`:171`；词表 `runtime/env/jvm/build/dynamic` 见
  `internal/adapter/manifest.go:242`）。**契约与 schema 必须用同一程序、同一命名空间标识**，
  否则 `TouchedScopes ⊆ Scopes` 在规格里无法复现（§14.2 的两套 scope 词表不同源、无映射）。
- **任一 scope 缺失 / 未知参数 / 歧义映射 ⇒ `INVALID`（事实不完整，§3.2 ④
  `FACTS_INCOMPLETE`）**；scope **已知但不被允许**才是 `REJECTED`（`SCOPE_NOT_ALLOWED`）。
  **`UNVERIFIED` 只留给能力可实现性状态（§3.3.3），不得用来放过缺失准入事实**；
  内置 schema 缺项**必须在 P2 补齐**，不许用「查不到」当放行理由。

#### 3.3.2 未声明 / 残缺（Q3 + QA P0-5）

```go
func ConservativeDefaultContract() EvolutionContract // Declared=false, MaxLevel=L1, Allowed={PARAMETER,CONFIG}
```

1. **未声明** ⇒ `ConservativeDefaultContract()`，`Admission.Declared=false` 一路回传，
   API/UI 显示「未声明（按 L1 保守）」，**不许显示成 L1**。
2. **`Declared=false` 时按保守默认契约处理，跳过 §3.2 ⑦/⑧**：默认契约的 `Scopes` /
   `ForbiddenTargets` 为空，**不得让非空 `TouchedScopes` 把 L1 / PARAMETER 全拒成
   `SCOPE_NOT_ALLOWED`**（QA P0-5，与 T2 / M-H / 硬约束③ 直接冲突）。
   ⑤（天花板）、⑥（允许类型）仍照常执行；**④（事实完整性）按 §3.2.2 的「适用阶段」列执行（仅 G2/G3，G1 不适用）**；
   跳过的是「用空集合反证越界」，不是跳过准入判定本身。**`Declared=false` 的未声明程序在 G1（`STAGE_BRANCH`）阶段
   绝不因空 `TouchedScopes`/`Targets` 被判 `FACTS_INCOMPLETE`**（否则该程序所有支线在进入 G2 前全拒 = QA P0-4「平台全瘫」复发）；
   该组合由 §7.2 T2 子用例 `branch_stage_undeclared_not_incomplete` 钉住、由 §7.3 `M-AL` 提供可红落点。
3. **已声明但残缺** ⇒ `DECLARATION_INVALID`，拒绝一切候选。
4. **上线当天 11 个内置程序全部显式声明**（`builtinPrograms()` 函数体 **9** 个语言 demo 字面量 +
   `bootstrap.Programs()` **2** 个领域程序；**10 个 Adapter 实例是另一个量、不同源**，见 §0.1 N3 补注）。
   **五项实际值、合法词表、逐 ID 唯一落点与 T4 三合一断言已在 §4 Q7 逐项写定**
   （① ID 集合身份 `unique == 11`；② 按 §3.2.3 规则 4 五项全合法；③ 合法候选能通过准入），
   有测试钉住（§7 T4）；**不得只钉 `Declared=true`**。保守默认只服务将来新注册的程序。

#### 3.3.3 能力可实现性：零值方向的纠正 A

**方向（写反就是缺陷）**：`internal/controlplane/hypothesis_validation.go:111/117/125`
比较的是 `ParamsModeNone` / `ConfigModeNone` / `LifecycleModeNone`；
`internal/adapter/capability_profile.go:59` 定义 `ParamsModeNone ParamsMode = "NONE"`
（同类 `LifecycleModeNone` :47、`ConfigModeNone` :71）。
**零值 `""` ≠ `"NONE"` ⇒ 不触发 `return false`，直接 `return true`
⇒ PARAMETER / CONFIG / RUNTIME 被错误放行**。

⇒ 真实形态是「**能力未声明却被判定可做**」的**假绿**，**不是**「全平台拒绝 / 10 个程序一律被拒」；
后者会立刻暴露，前者不会（§14.6 A）。禁止在任何验收文案沿用「全平台拒绝」这一错误方向。
（`internal/adapter/capability_matrix.go:87` 也写明 nil Profile 在校验第 2 步即通过，
与「nil ⇒ 兼容放行」是同一处假绿根。）

**v3 判定方向（固定，不得反转）**：

1. **nil Profile 先分流 `UNVERIFIED`**：`CapabilityProfile` 为 nil ⇒ 该维度可实现性未知，
   记 `UNVERIFIED`，**不得进入 `DetermineChangeType`**，也不得把 `UNVERIFIED` 当 PASS。
2. **非 nil 先校验 Profile 有效性**：字段值必须落在已定义 Mode 集合内；任一字段为 `""`
   或不在 Mode 词表 ⇒ `UNVERIFIED`，**不得靠零值 `""` 落到 `return true` 分支**。
3. `UNVERIFIED` 只描述「能力可实现性」，**不参与 §3.2 的 `AdmissionVerdict`
   （PASS / REJECTED / INVALID）三态**，不得用来补齐或放过 §3.2 ④ 的缺失准入事实。

**数字纪律（复跑命令原文；POSIX ERE 不认 `\s`/`\b`，一律 `[[:space:]]`）**：

```bash
git grep -n "ApplyConfiguration" -- internal/optimizer/engine.go                  # → :700
git grep -n "Scope" -- internal/optimizer/space.go                               # → :67 / :171
sed -n '240,244p' internal/adapter/manifest.go                                   # → :242 Scope 词表
sed -n '105,130p' internal/controlplane/hypothesis_validation.go                # → :111 / :117 / :125 三处 ModeNone 比较
git grep -nE 'ModeNone[[:space:]]+[A-Za-z]+Mode[[:space:]]*=[[:space:]]*"NONE"' -- internal/adapter/capability_profile.go  # → :47 / :59 / :71 …
sed -n '85,90p' internal/adapter/capability_matrix.go                            # → :87 nil Profile 兼容放行
```

### 3.4 三处门禁 × 五条执行形态的覆盖矩阵（Q2 / Q4 / Q5 重写）

> 本节按 §12.3 的 Q2（G1/G2/G3 分层）、Q4（F5 两个检查点）、Q5（角色 ID）**整体重写**，
> 不沿用 v2 的任何一段。v2 的「七个 `(文件, 所在函数名)` 三元组」恒等断言已删除（理由见 3.4.1）。
> 本节只重写正文；标题与状态行仍是 v2，第 6 环收口，**不宣称 v3 已整体重写 / 已完成**。
> R5 订正（2026-12-09）：此为第 1 环时点声明，现已失效——R0–R4 均已完成、现处 R5，标题与状态行已由第 6 环 / R5 收口。

#### 3.4.1 身份口径：删三元组断言，改用 Q5 角色 ID

**实测复跑（命令原文，含 flag）**：

```bash
git show 281abc8:docs/governance/p2-design.md | sed -n '304,312p' | grep -oE '`(agent|optimizer/engine|worker/executor)[^`]*`' | sed -E 's/.*:[ ]*//' | sort | uniq -c
```

v2 表格七行按 `(文件, 函数名)` 去重：`Runner.run` ×3、`Engine.Run` ×2、`Executor.Execute` ×1，
第 7 行连函数名都没给 ⇒ **至多 4 个可区分身份**（§14.3 第 2 条 / QA P0-2）。
删 `agent.go:Run` 内两个 G1 调用时 M-A 不红、T17 恒绿 ⇒ 「七个三元组」既不是事实，
也不该当架构目标。

**Q5 身份定义**：`身份 = 文件 + 接收者限定函数 + 角色 ID`。**逐个核对、每角色恰好出现一次**；
角色 ID **必须作为实参进入真实门禁调用**（如 `admit(roleID, req)`）**并随结构化事件落库**
（`{stage, candidate_id, role_id, form_id, verdict, code, reason}`，见 §3.5 结构化拒绝事件 schema），
**不得是注释或闲置常量**。AST 只核对「角色 ID 集合身份」；**符号存在不等于行为有效**。

**身份清单从修订后实际边界生成**（五形态 × 三阶段真实挂点），数量**实测**：

| 角色 ID | 文件 | 接收者限定函数 | 真实挂点 | 覆盖形态 |
|---|---|---|---|---|
| `G1-config-branch` | `internal/agent/agent.go` | `(*Runner).Run` | 配置支线、调模型之前 | F2 |
| `G1-source-branch` | `internal/agent/agent.go` | `(*Runner).Run` | 源码支线 `:795` 之前，取生成前快照 | F5 |
| `G1-engine-pregen` | `internal/optimizer/engine.go` | `(*Engine).Run` | 生成前 | F1 |
| `G2-candidate-loop` | `internal/agent/agent.go` | `(*Runner).Run` | 候选循环 `beginAttempt`(`:585`) 之前 | F2 / F4 |
| `G2-engine-loop` | `internal/optimizer/engine.go` | `(*Engine).Run` | 候选循环 `cm.Add`(`:699`) 之前 | F1 |
| `G3-worker-boundary` | `internal/worker/executor.go` | `(*Executor).Execute` | `e.resolve`(`:181`) 之前 | F3 |
| `G3-source-final` | `internal/agent/agent.go` | `(*Runner).RunSourceOptimization` | 两生成分支汇合、`Build`(`:1556`) 之前 | F5 |

**接收者限定函数必须是 AST 身份核对能命中的真实符号**：`internal/agent/agent.go` 的接收者方法是
**大写 `(*Runner).Run`**（`git grep -nE '^func \(r \*Runner\) Run\(' internal/agent/agent.go` → `:286`），
**不存在小写 `run` 接收者方法**（`*Runner` 上只有大写 `Run`，复跑零命中）。若身份表仍写虚构的小写 `run`，
T17「每角色恰好一次」在生产上命中 **0**、角色集合恒空 ⇒ 恒真通过（假绿）。故本节、§5 挂点表统一改为
`(*Runner).Run`；`(*Engine).Run` / `(*Executor).Execute` / `(*Runner).RunSourceOptimization` 同理取生产真实大写方法名。

```bash
# 本修订版实测：清单行数（由下表行数得出，不是「架构目标 = 7」）
grep -c '^| `G[123]-' docs/governance/p2-design.md   # → 7（§3.4 身份清单实测）
# 边界变更 ⇒ 数量随之变；恒定断言是「每角色恰好一次」，不是「总数恒定」。
# 施工后必须从真实调用/事件中提取角色 ID，不能从注释里 grep 出来自证
git grep -nE 'admit\(' -- 'internal/**/*.go' ':!*_test.go'   # P2 未施工 → 0；不宣称已落地
```

#### 3.4.2 五形态矩阵（Q2 分层；每形态标真实挂点与门禁数）

| 形态 | 生产入口（实测行号） | G1 支线准入 | G2 完整四查 | G3 完整复校 + 载荷绑定 | 门禁数 |
|---|---|---|---|---|---|
| **F1** 无模型默认部署 | `runner.go:643-674`（`engine.Run`） | `G1-engine-pregen` | `G2-engine-loop` | 无（进程内、无信任边界；Q2 不设装饰断言） | **✓✓** |
| **F2** LLM 多 Agent 配置支线 | `runner.go:598-642`（`ar.Run`） | `G1-config-branch` | `G2-candidate-loop` | `G3-worker-boundary`（分发到远端时；agent 侧不重复） | **✓✓✓** |
| **F3** 远端 worker | `worker/executor.go:Executor.Execute` | 上游继承（F1/F2 的 G1） | 上游继承（F1/F2 的 G2） | `G3-worker-boundary`（唯一位于 worker 的门禁，`e.resolve` :181 之前） | **✓✓✓** |
| **F4** 进程内配置候选（不走 worker） | `agent.go:861-870`（`runCandidate` 回退 `runExperiment`） | 上游继承 | `G2-candidate-loop`（`:585` 之前） | 无（同进程内存无篡改面；Q2 不设装饰断言） | **✓✓** |
| **F5** 源码支线（不走 worker） | `agent.go:795`（`RunSourceOptimization`） | `G1-source-branch`（生成前快照） | **并入终校，不单独设点** | `G3-source-final`（两分支汇合、`Build` :1556 之前；**合并预筛与执行前职责**） | **✓✓**（Q4） |

- **F1 固定 L1**：无模型默认部署走规则化 `Engine`，候选全是 L1 配置候选。
- **F5 的 ✓✓ 不是「少一道门禁」**：第二个检查点是**完整终校**（跑完四查并核对事实与实际载荷
  绑定），只是把「预筛」与「执行前」两职责**合并到同一个汇合点**、不重复计数（Q4）。
- **F4 / F2 的区分**：`agent.go:861-870` 的 `runCandidate` 在 `dispatcher` 不可用或能力不匹配时
  回退 `runExperiment`（进程内，F4）；只有成功分发才落到远端 worker（F3）。G3 只落在信任边界一侧。

#### 3.4.3 F5 事实与真实顺序（Q4；「WorkDir 零写入」是假话）

**真实顺序（复跑命令见 3.4.5）**：

```
ParseSource :1443 → CreateSourceWorktree :1459（已复制测试资产、已写文件）
  → 分支 A：codingAgent.OptimizeSource :1506（直接改 worktree）
  → 分支 B：fallback ApplyPatch :1549
  → 两分支汇合：Build :1556 → RunTests :1573
```

- **coding-agent 分支根本不调 `ApplyPatch`**：用「`ApplyPatch` 调用次数为 0」证明门禁有效是假绿；
  两条分支必须由**同一个汇合后的终校**（`G3-source-final`）覆盖。
- **F5 事实必须覆盖「生成前快照 → 生成后 worktree 的完整变更集」**：新增 / 删除 / 其他文件
  全部计入 `PayloadHash`。当前单文件 `sourceDiff`（`agent.go:1529`，只
  `diffSource(src, string(newBytes), file)`）**不足**：它只比一个文件，看不到新建、删除或其他文件被改。
- **「整个 WorkDir 零写入」是假话**：容器模式 `agent.go:1852` 把 worktree 放进原 `WorkDir`
  （`filepath.Join(actx.WorkDir, worktreeDirName)`）；**仅设工作目录不等于写隔离**。
  可接受的验收口径是「**原工程受保护内容零写入 + 隔离 worktree 拒绝后清理**」，且**分开断言**：
  1. G1 拒绝 ⇒ **不创建 worktree**（`CreateSourceWorktree` 调用次数为 0）；
  2. 终校拒绝 ⇒ `Build`(`:1556`) / `RunTests`(`:1573`) / 评价次数为 0、副本已清理、
     受保护原工程未写入。
- `len(evals) > 0` 前置（`agent.go:782-784`）仍是 F5 用例必须显式构造的条件。

#### 3.4.4 逐门禁活性与「超天花板」判据（Q2 / Q5；不新增生产不可达判定）

- **「同一拒绝契约下删任一门禁都红」不成立**：G1 一拒绝，G2/G3 就到不了（Q5）。
  ⇒ 逐门禁活性必须**每角色独立夹具**：正常上游放行后，在**该边界**构造违规；
  生产无法形成的状态归**防御测试**，并在隔离 worktree 固定解除上游遮挡。
- **G3 不断言 claim HTTP 为零**（claim 已完成），改断言 `executor.go:181` 的
  `e.resolve` adapter resolve 次数为 0。
- **「三处超天花板拒绝」不得用作用域拒绝代证（Q2）**：F1 固定 L1，`L1` 是值域下界，
  **没有合法的「低于 L1 天花板」夹具**；⇒ 分别报告三类证据，**不得宣称 F1 自然产生超天花板候选**：
  1. **真实支线拒绝**：G1 源码支线 SOURCE（最低 L2）vs L1 契约的 `LEVEL_ABOVE_CEILING`；
  2. **完整四查**：G2 在 F1/F2 候选循环对层级 / 作用域 / 变更类型 / 禁止边界四项的实拒；
  3. **高层事实防御测试**：生产无法形成的 L2+ 事实，在隔离夹具中构造并断言
     `LEVEL_ABOVE_CEILING`，明确标注「防御测试，不是生产观测」。
  变异红的是 `SCOPE_NOT_ALLOWED` 时**不得**结项宣称「天花板在预筛处被拒」——
  **证据与结论不是同一个物**。
- **四条纪律**：不把「符号存在」当「行为有效」、不把「最低层级」当「实际层级」、
  不把「作用域拒绝」当「天花板拒绝」、不把合并检查点冒称三个独立门禁（§12.3 结论原文）。
- **本环不新增任何生产不可达判定**：所有断言要么能从生产入口驱动，要么明确标为防御测试
  并在隔离 worktree 固定解除上游遮挡。

#### 3.4.5 数字纪律（每个行号附复跑命令；POSIX ERE 不认 `\s`/`\b`，一律 `[[:space:]]`）

```bash
git grep -n "beginAttempt" -- internal/agent/agent.go                           # → :585
git grep -n "cm.Add" -- internal/optimizer/engine.go                            # → :699
git grep -n "e.resolve(spec.AdapterID)" -- internal/worker/executor.go         # → :181
git grep -nE 'sa\.Build\(&wtCtx\)|sa\.RunTests\(&wtCtx\)' -- internal/agent/agent.go   # → :1556 / :1573
git grep -nE 'ParseSource\(actx\)|CreateSourceWorktree\(actx|OptimizeSource\(ctx|ApplyPatch\(&wtCtx|sourceDiff = diffSource' -- internal/agent/agent.go  # → :1443 / :1459 / :1506 / :1549 / :1529
git grep -n "filepath.Join(actx.WorkDir, worktreeDirName)" -- internal/agent/agent.go  # → :1852
git grep -nE 'RunSourceOptimization\(ctx|func \(r \*Runner\) runCandidate' -- internal/agent/agent.go  # → :795 / :861
sed -n '598,674p' internal/controlplane/runner.go                              # → F2 :598-642 / F1 :643-674
sed -n '780,786p' internal/agent/agent.go                                      # → :782-784 len(evals)>0
```

### 3.5 拒绝原因到用户

- `POST /api/v1/programs/:id/candidate-admission` → `{verdict, code, reason, effective_level, declared, contract}`
  - `PASS` → 200；`REJECTED` → **200**（判定成功，结论是拒绝）；`INVALID` → **400**。
    拒绝不用 4xx：拒绝是**判定结果**，用 4xx 会让前端把「被门禁拒绝」和「请求写错」混成一类。

**结构化拒绝事件（T27 / M-W / §9 判据 9 / §11 硬约束① 的落点）**：三处门禁拒绝时 emit 的**不是自由文本**，
而是一条带 7 个字段的结构化事件：

```text
{ stage, candidate_id, role_id, form_id, verdict, code, reason }
```

字段职责（生产者 / 消费者 / 真实挂点逐项写死，不许留「测试里伪造」）：

| 字段 | 值域 | 生产者（真实挂点） | 消费者 |
|---|---|---|---|
| `stage` | `G1` / `G2` / `G3` | 三处门禁的拒绝分支（`AdmitCandidate` 返回非 `PASS` 处） | 事件表 / API / 前端 |
| `candidate_id` | 候选身份 | 被评估的候选（G2 候选循环 / 执行前复校对象） | 事件表 / 对账夹具 |
| `role_id` | §3.4.1 的 **7 个角色 ID 之一**（`G1-config-branch`…`G3-source-final`） | **作为实参进入真实门禁调用** `admit(roleID, req)` 后随结果落库，**不是注释或闲置常量** | AST 身份核对（T17）/ 事件表 / 前端（按角色归因） |
| `form_id` | **F1–F5** 执行形态标识 | 执行形态分派点（`runner.go` 的 `engine.Run` / `ar.Run`、`agent.go` 的 `RunSourceOptimization` / `runCandidate`、`worker/executor.go` 的 `Execute`）判定并透传给门禁 | §3.4.2 矩阵逐格对账（**每格恰好一次**）/ API |
| `verdict` | `REJECTED` / `INVALID` | `AdmitCandidate` 结论 | 前端 |
| `code` | 失败码（`LEVEL_ABOVE_CEILING` / `SCOPE_NOT_ALLOWED` / `KIND_NOT_ALLOWED` …） | `AdmitCandidate` 判定 ①–⑨ | 前端 |
| `reason` | 含实测 L 值的可读文本 | `AdmitCandidate` | 前端 |

- **`counter_value`（`atomic.Int64` 峰值快照）不属于 §3.5 的 7 字段拒绝事件 schema**：它是对账用的**附加列**（写入表 `admission_events` 的第 8 列），仅用于判据 9 验证 `side_effect_count` 确来自生产计数器；**不进入** `stage` / `candidate_id` / `role_id` / `form_id` / `verdict` / `code` / `reason` 这 7 个字段的集合身份断言（T17 `event_schema_seven_fields` 断言的是**前 7 字段集合相等**，允许它作为附加列存在）。
- **`role_id` 不得是空转**：它必须与 §3.4.1 身份表的 7 个角色 ID 一致、作为**门禁调用实参**进入、
  并随事件落库；T17 从真实调用 / 事件中提取集合核对「每角色恰好一次」，**不能从注释 grep 自证**。
- **`form_id` 每格恰好一次**：§3.4.2 五形态 × 三阶段矩阵里每个有门禁的格子，产出的事件 `form_id`
  唯一标识该形态；缺格 / 额外格 / 重复格都判红（§9 判据 9）。F5 的终校事件 `form_id=F5`。
- **可观测路径（生产链真实可产出，不是测试伪造）**：门禁拒绝 → `emitAdmissionEvent(...)` 落结构化事件
  （表 / 审计流，`AdminService.Audit` 同一审计通道）→ `GET` 事件接口 / `POST candidate-admission` 响应回显 →
  前端程序详情页「进化能力声明」区块与「候选准入校验」表单展示拒绝原因。三处门禁是**同一 `AdmitCandidate`
  函数的不同 `role_id` 调用点**，故同一条 emit 链能被生产真实驱动。
- **独立拒绝观测对账（codex 第 4 轮实施裁定 4）**：拒绝事件里的 `candidate_id` 集合必须与夹具中
  **独立观测的实际门禁拒绝候选身份**逐项比对（不是用 `MaxExperiments − 执行数 − 其他 skip` 反算「被拒数」）；
  再与 `SkipStageAdmission` 的 `SkipRecord` 记录逐项对账（§5「独立拒绝观测」）。删 `SkipRecord` 写入或删
  emit 必须直接破坏该对账 ⇒ 事件链不是装饰。
- 前端：程序详情页「进化能力声明」区块（六项 + 未声明标记 + 可实现性 UNVERIFIED 标记）+「候选准入校验」表单。

### 3.6 天花板变更：契约 + 审批，不可运行时改

- `GET /programs/:id/evolution-contract`（只读副本，**深拷贝**）。
- `PUT /programs/:id/evolution-contract`：首次/收紧需 `create_program`；**放宽**（`MaxLevel` 升高或允许集合扩大）额外需 `ActionApprove`（`rbac.go:21`，审批角色 `:42`）。
  **顺序固定：先 RBAC 判 `create_program`，后业务层判「放宽是否需要 `approve`」** —— 缺 `create_program` 的角色（如 `viewer`）
  在 RBAC 前置就 403 `{"error":"权限不足"}`，**不会**走到审批检查；有 `create_program` 但无 `approve` 的角色（如 `developer`）
  才在业务层 403（body 带 `APPROVAL_REQUIRED`）。两类 403 **不混用**，判据 6 的 `b4a` / `b4a_viewer` 就是这两类各自的证据。
- **写入用 `program_registry` 的独立行版本列做乐观锁（`If-Match` 语义），不是用契约 `Version`**：
  `program_registry` 增加**独立行版本列**（每次成功写入自增），同事务内 `UPDATE … WHERE id=? AND version=?`；
  **契约 `Version` / `Hash` 不参与 CAS 比对**（它们只用于冻结副本一致性校验，§3.2 判定 ①）。
  **ETag 由该独立行版本列生成**（与实际 CAS 行版本一致），**不由契约 JSON 生成**。
  - 契约版本（`EvolutionContract.Version`，随契约内容变更）与行版本（`program_registry` 独立乐观锁列，每次写自增）
    是**两个不同来源、不同语义的量**，不必相等、不得互相代用（§5「数据库 CAS 写服务」「HTTP 口径」）。
- **通用 `PUT /programs/:id` 与专用契约 PUT 共用「先提交数据库、后发布内存状态」写服务**：
  未带契约时**保留 DB 当前值**（防通用 PUT 从零构造 `programDef` 静默清零契约），带契约时执行**完全相同**的
  校验与授权。`internal/controlplane/program_handler.go:177`（先更内存 `h.reg.UpdateProgram`）/
  `:184`（后持久化 `h.persist`）的**顺序必须一起修**——现状是先内存后 DB，失败会留下「内存已变、DB 未变」。
- **HTTP 语义（Q6，与 §5 一致）**：缺必要 `If-Match` → **428**；行版本不匹配（含并发 CAS 失败、`RowsAffected==0`）
  → **412**；**独立业务状态冲突** → **409**（仅此一类，不得与 412 混用）；审批不足 → **403**。
- 运行期只读：`Registry.GetEvolutionContract` 返回深拷贝；`AdmitCandidate` 值传递。

---

## §4 七问的唯一结论（R1 整体重写 · 与 §3.2.0 / §5 同一套接线口径）

> 本节按 §12.3（codex 第 3 轮 Q1–Q7 唯一结论）与 §12.4（codex 第 4 轮 R1 完成判据）**逐问重写**，
> 不复制 v2 任何一段。唯一接线口径 = **冻结契约 + G2 产出并冻结 `AdmissionFacts` + `PayloadBinding`**
> （§3.2.0 / §3.2.1 / §5）；本节不引入第二套构造，也不把定义推给后续环节。

### Q1 — 载体？

**结论：唯一权威副本 = `model.ProgramRegistry.EvolutionContract`**（表 `program_registry` 的 JSONB 列，
理由见 §2.5：落 `model.Program` 会写进运行期没人读的地方）；代码内 `programDef.Evolution` /
`adapter.ProgramDecl.Evolution` **只作种子与缺失回填**，启动同步在 DB 无该字段时才回填、内容不一致记 WARN。

**P2 自洽闭环（不与 §3.2.0 形成第二套口径）**：任务创建时从该权威副本取**深拷贝**并冻结
`Version`/`Hash`（`FrozenContract`），显式注入 `agent.Runner`（`agent.go:105`）与 `optimizer.Engine`
（`engine.go:197`）；**G2 从实际候选 + 权威 schema 产出并冻结 `AdmissionFacts`**；`JobSpec` 携带冻结契约、
冻结事实与 **`PayloadBinding` 摘要**（`ContractHash`/`FactsHash`/`PayloadHash`/`Writes`）；续跑不得重读最新契约
覆盖旧快照（`runner.go:634`）。三者构成自洽闭环，**P3 不前移、P2/P3 相对顺序不变**；Evaluator ID /
回滚协议版本 / 目标 Object 集合仍属 P3，v2 那套「P3 必须回头改 P2 的 5 条」边界论述不再成立。

**两个必须消歧的量**：契约版本（`EvolutionContract.Version`，随契约内容变更，只用于冻结副本一致性校验
§3.2 判定 ①）与 `program_registry` 的**独立行版本列**（每次成功写入自增，供 CAS / `If-Match` / ETag 使用）
是不同来源、不同语义的两个量，**契约 `Version` 不参与 CAS 比对**（§3.2.0 / §5 Q6）。**scope 同源规则**：
契约 `Scopes` 与 G2 产出的 `AdmissionFacts.TouchedScopes` 必须取自同一程序、同一命名空间标识下的同一冻结
schema 词表 `runtime/env/jvm/build/dynamic`（`internal/adapter/manifest.go:242`），不另造第二套词表、
不建立映射（§3.3.1 / §0.2）。

**两套 L 不建立映射**：Adapter `CapabilityLevel`（L0–L4，`manifest.go:23-37`）与定位 `EvolutionLevel`
（L1–L5）不同源、不同值域；不得互相赋值、比较或由 `MaxLevel ≥ L2` 反推 `CapabilityProfile.Source/Build`
取值来判契约非法。`CapabilityProfile` 为 nil 时记 **`UNVERIFIED`** 并在 UI 显示「可实现性未校验」；
它**既不是准入失败也不是已验证**（§3.3.3 / §12.4 实施裁定 1），不参与 `AdmissionVerdict` 三态。

### Q2 — 「允许变更类型」谁是权威？

**结论：声明是权威。** `AllowedChangeTypes` 是程序的治理决策（允许动哪类内容）；能力位说的是
「Adapter 有没有这条管线」，两者不是同一个物。判定 ⑥ 只查 `Facts.Kind ∈ AllowedChangeTypes`（§3.2.2），
不从能力位反推；契约声明超出能力可实现范围时不改判候选，仍按 §3.2.2 的 `DECLARATION_INVALID` /
`KIND_NOT_ALLOWED` 各自落点处理，能力可实现性另记为 `UNVERIFIED`（§3.3.3）。

**`DetermineChangeType` 不进入生产可达链路**：`ValidateCandidateConstraints` 所在的 N32 流水线由
`n32_liveness_test.go` 判「全实现、无一执行」；§12.3 Q7 已删除「给它固定顺序加第 ⑦ 步」的方案，
**原实现一行不改**，也不把它降级/改造成契约写入期自检。复跑命令：

```bash
sed -n '9,9p' internal/controlplane/n32_liveness_test.go                          # → 23 节点「全实现、无一执行」
git grep -n "ValidateCandidateConstraints" -- '*.go' | grep -v "_test.go"         # → 定义 :122 + 唯一非测试调用 stage_nodes_gate.go:31
```

### Q3 — 三处门禁挂哪里？

**结论：按 §3.2.1 / §3.4 的 G1/G2/G3 分层挂点，共用 `AdmitCandidate` 纯函数与同一个 `AdmissionRequest`。**

| 门禁 | 职责 | 必查 |
|---|---|---|
| **G1 支线准入** | 支线进入前判 Kind/Level + 冻结契约有效性 | `Facts.Kind` 合法性、冻结契约 `Version`/`Hash` 一致性与自校验；不查 scope/target，**不得伪造空 `TouchedScopes`/`Targets` 取得 PASS** |
| **G2 预筛 / 完整四查** | **产出并冻结 `AdmissionFacts`**（`Kind`/`Level`/`TouchedScopes`/`Targets`） | 层级 / 作用域 / 变更类型 / 禁止边界四项全查；不得只取「与基线不同」的键，不得用 `Kind.MinLevel()` 当实际 Level |
| **G3 执行前** | **完整复校 + 核对事实与实际载荷绑定** | 重跑四查，比对 `PayloadBinding.Writes`/`PayloadHash` 与实际执行内容；**不能只重推 `Kind`** |

- **身份 = 文件 + 接收者限定函数 + 角色 ID**，按 §3.4.1 的角色 ID 清单**逐个核对、每角色恰好一次**；
  角色 ID 必须作为实参进入真实门禁调用（如 `admit(roleID, req)`）并随结构化事件落库，
  **不得是注释或闲置常量**；恒定断言是「每角色恰好一次」，**不是「总数恒定」**，施工后须从真实
  调用/事件提取角色 ID 集合，不能从注释里 grep 出来自证；**符号存在不等于行为有效**。
- 接收者限定函数取生产真实定义：`(*Runner).Run`（`internal/agent/agent.go:286`）、
  `(*Engine).Run`、`(*Executor).Execute`、`(*Runner).RunSourceOptimization`；
  **生产只有大写 `Run` 等方法，不存在小写 `run` 接收者方法**，不得用虚构的小写方法做身份。复跑命令：
  ```bash
  git grep -nE '^func \(r \*Runner\) (run|Run)\(' -- internal/agent/agent.go   # → 仅 :286 的 Run
  grep -c '^| `G[123]-' docs/governance/p2-design.md                            # → §3.4.1 清单行数，实测结果非架构目标
  ```
- **F5 = ✓✓**：生成前支线门禁 `G1-source-branch` + **两生成分支汇合后**的完整终校
  `G3-source-final`（`Build`:1556 之前，合并预筛与执行前职责、不重复计数），**不得写 ✓✓✓**
  （§12.3 Q4 / §3.4.2）。五形态逐格挂点与门禁数见 §3.4.2 矩阵；**不得沿用 v2 的调用点总数口径，
  也不得写成「所有形态都有三个独立点」**——F1/F4 无 G3（同进程内存无信任边界），F5 的 G2 并入终校。

### Q4 — 生成处判据 + P2/P3 边界

**结论：生成处判据 = 支线/引擎的最小进化层级 vs 天花板**（`SOURCE` 最低 L2；
`PARAMETER`/`CONFIG`/`RUNTIME` 最低 L1）。**最低层级 ≠ 实际层级**：`ChangeKind.MinLevel()` 只是
保守下界，**「SOURCE 最低 L2」不能证明任意源码变更就是 L2**；`Facts.Level` 由 G2 从实际候选 + 冻结
schema 确定，无法确定 ⇒ ③ `LEVEL_UNKNOWN` / `INVALID`，**不得降格为 L2 放行**（§3.2.3 规则 6）。

**P2/P3 边界（§12.3 Q1 / §12.4 Q5 唯一结论）**：P2 用 `Version`+`Hash` 冻住契约、用
`AdmissionFacts` 冻住本次判定、用 `PayloadBinding` 绑住执行内容，三者已构成自洽闭环，
**P3 不前移、P2/P3 相对顺序不变**；P3 的 `CandidateChange` 外层协议（Evaluator ID / 回滚协议版本 /
目标 Object 集合）与 `AllowedChangeTypes` 子类型扩展仍属 P3。**P2 不承诺「P3 零改动」，
只承诺「P2 的判定函数签名 `AdmitCandidate(AdmissionRequest) Admission` 不因 P3 而变」**；
v2 那套「P3 必须回头改 P2 的 5 条」是把 P3 前移的错误边界，本节不再采用。

**字段扩展说明（B1 / R8 追加）**：P2 已为 G1/G2/G3 在 `AdmissionRequest` 上增加 `Stage` 字段
（`STAGE_BRANCH` / `STAGE_PRESCREEN` / `STAGE_EXECUTION`），**`AdmitCandidate(AdmissionRequest) Admission`
的签名字面量未变**（阶段从 `req.Stage` 读，不新增形参），属 Q1 已授权的 `AdmissionRequest` 字段范围内，
不改变本节「签名不因 P3 而变」的承诺（§3.2.0「阶段必填」）。

**超天花板判据的构造边界（§3.4.4 / §12.3 Q2）**：**F1 固定 L1**，`L1` 是值域下界，
**没有合法的「低于 L1 天花板」夹具**，不得宣称 F1 自然产生超天花板候选；三路证据分开报告
（真实支线拒绝 / 完整四查 / 高层事实防御测试），**不得用作用域拒绝
（`SCOPE_NOT_ALLOWED`）代证天花板拒绝（`LEVEL_ABOVE_CEILING`）**——证据与结论不是同一个物。

### Q5 — 执行前复校带什么？篡改面多大？

**结论：`JobSpec` 携带「冻结契约 + `AdmissionFacts` + `PayloadBinding` 摘要」三组字段**：
`FrozenContract{Version, Hash, Body}`、`AdmissionFacts{Kind, Level, TouchedScopes, Targets}`、
`PayloadBinding{ContractHash, FactsHash, PayloadHash, Writes}`（§3.2.0）。**按字段名集合身份验收，
不按字段数计数**（§5 / §9 判据 8；防「删一个旧字段、补一个新字段仍凑出原数」的等量替换）。
`Kind` **不再从 `Configuration` 猜、也不再从载荷推导**：由 G2 从实际候选 + 权威 schema 产出并冻结
（§3.2.1），`JobSpec` 只搬运冻结事实；G3 做的是**完整复校 + 核对事实与实际载荷绑定**，不是只重推 `Kind`。

**唯一基础构造 + 4 个包装入口**（与 §3.2.0 / §5 同一口径，**不许沿用 v2 的生产者计数口径**）：
唯一基础构造函数 `worker.NewJobSpec`（`internal/worker/job.go:121`）；上层包装入口 **4 个**，
**每个都要填齐上述三组字段**：

| # | 包装入口 | 位置 |
|---|---|---|
| 1 | `agent.candidateJobSpec` | `internal/agent/agent.go:893`（转调 `worker.NewJobSpecWithAdapter`） |
| 2 | `worker.NewJobSpecWithAdapter` | `internal/worker/adapter_identity.go:151` |
| 3 | `RegistryJobSpecSource.BuildJobSpecForRun` | `internal/controlplane/job_spec_source.go:182`（`:218` **直接调**基础构造） |
| 4 | `controlplane.remoteJobSpec` | `internal/controlplane/runner.go:814` |

```bash
git grep -n "func NewJobSpec" -- internal/worker/job.go                                   # → :121
git grep -nE 'func \(r \*Runner\) candidateJobSpec|func \(s \*RegistryJobSpecSource\) BuildJobSpecForRun|func remoteJobSpec|func NewJobSpecWithAdapter' -- 'internal/**/*.go' ':!*_test.go'   # → :893 / :182 / :814 / :151（4 个包装入口）
git grep -n "worker.NewJobSpec" -- internal/controlplane/job_spec_source.go              # → :218 直调基础构造
```

**G3 的正确断言**：worker 复校前 **claim 已完成**，**不得断言 claim HTTP 为零**；改断言
`internal/worker/executor.go:181` 的 `e.resolve(spec.AdapterID)` **adapter resolve 次数为 0**
（§3.4.4 / §5 / T24）。`git grep -n "e.resolve(spec.AdapterID)" -- internal/worker/executor.go` → `:181`。
Run A 正向对照仍须含 claim HTTP > 0，证明夹具真走到生产路径；`BINDING_MISMATCH` 时携带
实测数字，不得用「符号存在」自证。

**篡改面如实说明（按 §3.4 / §5 现行表述）**：
1. **同进程内存（F1 / F4）** —— 信任边界内，不设防；Q2 **不设装饰断言**，这两形态在 §3.4.2 矩阵里
   没有 G3，不能靠补一个恒真检查凑数。
2. **HTTP claim 响应体**（`worker_handler.go:47`、`client.go:97-102`）—— **真实篡改面**；
   冻结事实 `FactsHash` + 载荷绑定 `PayloadHash`/`Writes` 能抓「单侧篡改」（改契约或改载荷之一）。
   F5 的 `PayloadHash` 必须覆盖**生成后 worktree 的完整变更集**（新增 / 删除 / 其他文件），
   不只覆盖契约文本或单文件 `sourceDiff`（`agent.go:1529`），见 §3.4.3。
3. **DB JSONB** —— 候选落库在**执行之后**（`persist.go:218-232`），不构成执行前篡改面。
4. **不可检测**：契约与载荷**同步**篡改且指纹重算一致（远端 worker 无信任锚），信任锚不在 P2 范围；
   老 worker 用标准 `json` 解码静默忽略新字段（`client.go:63`/`:70` 无 `DisallowUnknownFields`）
   属「门禁写好但不跑」，由 **P2 的带版本准入能力在 claim 时阻断**（§5「旧 worker 阻断并入 P2」），
   不是靠 G3 复校补回来。

### Q6 — 拒绝原因到 UI 的范围

**结论：P2 做「准入校验端点 + 程序详情页契约展示与校验表单」；「创建候选」+ 持久化归 P3。**

事实：`SetupRouter` 10 个端点无 `/candidates`（N7）；前端 `git grep -rn "创建候选" web/src` 零命中；
`CandidateChange` 协议本身是 P3。自建 = 抢跑 P3、P3 必然重做。

| 原判据（`:448-449`） | P2 等价判据 | 为什么不变松 |
|---|---|---|
| 提交超天花板候选 → 页面显示具体拒绝原因 | 在「候选准入校验」表单显式提交 `kind=SOURCE, level=L2` 的高层事实 → 页面显示 `REJECTED / LEVEL_ABOVE_CEILING` 与含 L2/L1 的 reason | 走**同一条** `AdmitCandidate`；且必须真开 Chrome 有头截图。该事实是校验表单/防御夹具的显式输入，**不宣称生产自然产生**（§3.4.4） |
| 点「创建候选」看到天花板与拒绝信息 | 打开程序详情页即见六项声明与天花板；提交一条即见拒绝信息 | 两件事都在，只换入口名 |

**静默丢弃分类回答（按 codex 第 4 轮实施裁定 2）**：`nonEmptyConfigs`（`agent.go:1350-1358`）与
`enforceCandidateCount` 超量截断（`:1286-1312`）**保留过滤 / 截断行为，补结构化可见性**——
被过滤/截断的候选身份、阶段、数量必须进入可查询的结构化记录，不允许继续静默；
`normalizeConfig` 静默改写（`:1902+`）**不堵**（规范化到 schema 域内，不是丢弃；转 P3）。
**R2 已统一 §5 侧**：静默过滤不是门禁拒绝、不冒充结构化事件；结构化事件只由三处门禁
（G1/G2/G3）拒绝产生，并带 §3.5 定义的 `role_id` / `form_id`。**§6 的分类行已由 R3 重新评审、
重新计数**（现行 **19 行 / 12 强 / 7 不变 / 0 变松**，#5 / #19 由「不变」重判「变强」），不得为维持旧统计删掉可见性要求。本节只固定
「保留行为 + 补可见性」方向，不再写绝对化「必堵 / 升级为结构化事件」把冲突钉死。
（主理人 R2 结项订正：仅更新过程性状态描述，不改 R1 定稿的语义方向。）

### Q7 — 未声明语义与内置声明的五项实际值

**结论：未声明 ⇒ `ConservativeDefaultContract()`（L1 最小权限、`Declared=false` 一路回传、UI 显示
「未声明（按 L1 保守）」、不许显示成 L1）；已声明但残缺 ⇒ `DECLARATION_INVALID` 拒绝一切。**
正面回答：`CapabilityProfile` 的「nil = 兼容放行」正是「退化后的假证据」那一类；P2 **不复制**，
给最小权限而非最大。`Declared=false` 时按 §3.3.2 跳过 ⑦/⑧（用空集合反证越界），
⑤ / ⑥ / ④ 仍照常执行；能力可实现性 `UNVERIFIED` 既不是准入失败也不是已验证（实施裁定 1）。

**上线当天显式声明全部内置程序 = 9 个语言 demo + 2 个领域程序 = 11 个程序**；
`Instances()` 里的 **10 个 Adapter 实例**是另一个量，**不全文机械把「10」替换成「11」**，
P2-fix1 的 Adapter 数量保持原口径。取值 = 「当前门禁真能判到的上限」；五个字段与
§3.2.3 规则 4 的五项合法性要求**一一对应**（这是 QA P0-4「平台全瘫而 T4 全绿」的正面修复点：
rule 4 要五项全合法，旧表只给两列 ⇒ 全部内置契约 `DECLARATION_INVALID` 而 T4 只钉 `Declared=true`）。

**五项合法词表与校验规则（唯一口径）**：

| 字段 | 合法值 / 词表 | 校验规则（§3.2.3 规则 4 第 ① 步） |
|---|---|---|
| `MaxLevel` | `EvolutionLevel` 值域 **L1–L5** | 可解析；判定 ⑤ 的 `Level ≤ MaxLevel` 天花板 |
| `AllowedChangeTypes` | 5 个 `ChangeType`：`PARAMETER`/`CONFIG`/`RUNTIME`/`SOURCE`/`ARTIFACT`（`internal/controlplane/hypothesis_validation.go:32-40`） | 集合非空且**每个元素全合法**；判定 ⑥ 只查 `Facts.Kind ∈` 本集合 |
| `Scopes` | 冻结 schema 的 `Parameter.Scope` 词表 **`runtime`/`env`/`jvm`/`build`/`dynamic`**（`internal/adapter/manifest.go:242`） | 非空且每个元素 ∈ 词表；与 G2 的 `TouchedScopes` **同程序、同命名空间、同词表**，不建第二套词表或映射（§0.2 / §3.3.1） |
| `VerificationByLevel` | key ∈ L1–L5；value 为非空稳定契约 ID | **至少覆盖 `MaxLevel` 对应 key**；P2 只校验存在性与覆盖，**不解析、不执行**被引用契约内容（属 P6，§1 非目标） |
| `ApprovalLevel` | RBAC 动作词表 **`create_program` / `approve`**（`internal/rbac/rbac.go:19`/`:21`） | 非空且 ∈ 词表、不得自造第三值；首次/收紧用 `create_program`，放宽额外需 `approve`（§3.6） |

表中简写：`S5` = `Scopes: ["runtime","env","jvm","build","dynamic"]`（全词表，逐元素合法且非空）；
`V1` = `{"L1":"vc.l1"}`，`V2` = `{"L1":"vc.l1","L2":"vc.l2"}`；`vc.l1` = `"verification.l1.default"`、
`vc.l2` = `"verification.l2.source"`（P2 只校验 key 与空值，不解析 ID）。
`A` = `ApprovalLevel: "create_program"`。`T3` = `AllowedChangeTypes: ["PARAMETER","CONFIG","SOURCE"]`，
`T2` = `AllowedChangeTypes: ["PARAMETER","CONFIG","RUNTIME"]`。

| # | 程序 ID | MaxLevel | AllowedChangeTypes | Scopes | VerificationByLevel | ApprovalLevel | 五项字面量唯一落点 |
|---|---|---|---|---|---|---|---|
| 1 | `go-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()` |
| 2 | `py-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()` |
| 3 | `cpp-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()` |
| 4 | `java-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()` |
| 5 | `csharp-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()` |
| 6 | `js-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()` |
| 7 | `js-serve-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()`（多行字面量 `:218`） |
| 8 | `rust-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()` |
| 9 | `php-demo` | L2 | T3 | S5 | V2 | A | `internal/controlplane/programs.go` → `builtinPrograms()` |
| 10 | `starrocks` | L1 | T2 | S5 | V1 | A | `internal/adapter/starrocks/programs.go` → `DefaultProgram()` |
| 11 | `pulsar` | L1 | T2 | S5 | V1 | A | `internal/adapter/pulsar/programs.go` → `DefaultProgram()` |

**依据**：9 个语言 demo 中有 **5 条 `SourceType: source`**（`csharp-demo` / `js-demo` /
`js-serve-demo` / `rust-demo` / `php-demo`，N4）会进源码支线，故声明 L2 + `SOURCE`；
`starrocks` / `pulsar` 的 `CapabilityProfile` 为 nil、源码变更不可实现，声明 L2 即过度声明，
故 L1 + `RUNTIME`。**5 条 `SourceType: source` 是正确数字**，`js-serve-demo` 写作多空格
`SourceType:    "source"`，窄 grep `'SourceType: "source"'` 只数到 4，不得把对的改错。

**Core 边界（codex 第 4 轮 Q4 唯一结论）**：**Core `EvolutionContract`**（`internal/adapter/evolution.go`
是 **P2 待新建的中性契约类型文件，当前不存在**）只放中性类型、合法性校验、规范化、深拷贝、
指纹与准入算法，**不认识产品 ID**；**领域 Adapter** 生产自己程序的实际声明值；
**bootstrap** 只做汇总接线（`internal/adapter/bootstrap/programs.go` 的 `Programs()` 继续调用两个
`DefaultProgram()`）；**controlplane** 通过中性 `ProgramDecl` 搬运 / 持久化 / 消费，
**不分产品写 switch**。不把两个领域程序硬塞进一个 Core 文件，也不因 bootstrap 是 Composition Root
就把领域声明迁到 bootstrap；规格描述 Core 包路径时不写产品名字面量。

**T4 断言三合一（§7 T4 / 实施裁定 1）**：① **ID 集合身份**——上表 11 个 ID 精确齐备、
`unique == 11`（漏一个 / 多一个 / 重复一个都必须红）；② **声明合法性**——逐程序按规则 4
五项全合法，**不能只钉 `Declared=true`**；③ **合法候选能通过准入**——每组声明下构造一条合法
`AdmissionFacts` 断言 `PASS`，防止「全判 `DECLARATION_INVALID` 而测试全绿」。真实 Registry＋
`bootstrap.Programs()` 的集成夹具放 **`tests/` 验收层**，**不得**在 Core 的
`controlplane/*_test.go` 新增 bootstrap 依赖；Core 本地测试只用中性注入数据。

**完整复跑命令原文（含全部 flag，可复制粘贴）**：

```bash
sed -n '158,281p' internal/controlplane/programs.go | grep -cE 'ID:[[:space:]]*"[^"]*-demo"'      # → 9（含多行 js-serve-demo :218）
grep -cE '\{ID: "[a-z]+-demo"' internal/controlplane/programs.go                                  # → 8（v1 窄 grep 漏 js-serve-demo，勿用）
sed -n '158,281p' internal/controlplane/programs.go | grep -oE 'ID:[[:space:]]*"[^"]+-demo"' | sort -u
grep -cE 'SourceType:[[:space:]]+"source"' internal/controlplane/programs.go                     # → 5（csharp/js/js-serve/rust/php）
grep -cE 'SourceType: "source"' internal/controlplane/programs.go                               # → 4（窄 grep 错口径，勿用）
sed -n '21,26p' internal/adapter/bootstrap/programs.go                                           # → Programs() 汇总两个 DefaultProgram()
sed -n '/^func Instances/,/^}/p' internal/adapter/bootstrap/bootstrap.go | grep -c "New("       # → 10（Adapter 实例，与程序数不同源）
python3 - <<'PY'
from pathlib import Path
import re, json
p = Path('internal/controlplane/programs.go').read_text()
body = p.split('func builtinPrograms() []programDef {', 1)[1].split('\n}\n', 1)[0]
ids = re.findall(r'\bID:\s*"([^"]+)"', body)
for name in ('starrocks', 'pulsar'):
    s = Path('internal/adapter/' + name + '/programs.go').read_text()
    ids += re.findall(r'\bID:\s*"([^"]+)"', s)
print('program_ids', json.dumps(sorted(ids)), 'total', len(ids), 'unique', len(set(ids)))
b = Path('internal/adapter/bootstrap/bootstrap.go').read_text()
b = b.split('func Instances', 1)[1].split('\n}', 1)[0]
print('adapter_instances', len(re.findall(r'\bNew\(', b)))
PY
```

期望输出：`program_ids ["cpp-demo", "csharp-demo", "go-demo", "java-demo", "js-demo",
"js-serve-demo", "php-demo", "pulsar", "py-demo", "rust-demo", "starrocks"] total 11 unique 11`、
`adapter_instances 10`。

---

## §5 逐文件改动清单

> 本节按 §12.3 的 **Q1 / Q6 / Q7 唯一结论** + §14.3 第 1/2/3/6/12/14 条 **整体重写**，不复制 v2 任何一段。
> 标题与状态行仍是 v2（第 6 环收口）；本节**只重写 §5**，**不宣称「v3 已整体重写 / 已完成」**。
> R5 订正（2026-12-09）：此为第 2 环时点声明，现已失效——R0–R4 均已完成、现处 R5，标题与状态行已由第 6 环 / R5 收口。
> 本环**不新增任何生产不可达判定**；每个数字/行号附完整复跑命令原文，POSIX ERE 不认 `\s`/`\b`，一律 `[[:space:]]`；
> 不许把「符号存在」当「行为有效」，不许把「后端正常路径产不出」当删防御断言的理由。

### 数字口径与复跑命令（开工前重跑，不按记忆写）

```bash
git grep -n "ValidateCandidateConstraints" -- 'internal/**/*.go' ':!*_test.go'   # → 定义 :122、唯一非测试调用 stage_nodes_gate.go:31
sed -n '31,31p' internal/controlplane/stage_nodes_gate.go                        # → r := ValidateCandidateConstraints(deps.Validation.Input)
sed -n '9,9p' internal/controlplane/n32_liveness_test.go                        # → 23 节点流水线「全实现、无一执行」
awk '/^#### 3\.4\.1 /,/^#### 3\.4\.2 /' docs/governance/p2-design.md | grep -c '^| `G[123]-'   # → 7（角色 ID 清单实测行数，非架构目标）
git grep -nE 'admit\(' -- 'internal/**/*.go' ':!*_test.go'                       # P2 未施工 → 0 命中；不宣称已落地
```

### 门禁挂点：删死流水线第⑦步，按角色 ID 逐个核对（Q7）

**删除的方案（整条）**：v2 把「给 `ValidateCandidateConstraints` 固定顺序加**第 ⑦ 步**转调
`AdmitCandidate`」列入 P2 改动清单与活路径验收，**本环删除该接线计划**：

- 证据：`internal/controlplane/stage_nodes_gate.go:31` 是 `ValidateCandidateConstraints` 的**唯一非测试调用点**，
  而该 23 节点流水线被 `internal/controlplane/n32_liveness_test.go:9` 判定「**全实现、无一执行**」；
  给它加判定 = **第三例死代码 + 一批全绿假证据**（§12.3 Q7 / §14.3 第 1 条）。
- **保留 `ValidateCandidateConstraints` 原实现不变**，只是从 P2 改动清单与活路径验收里移除。
  删的是**错误接线计划，不是防御断言**；`internal/controlplane/candidate_prefilter.go` **不改**。
- **删掉两条恒等断言**：不再写「**恰好 7 个 `(文件, 所在函数名)` 三元组**」，
  也不保留「新增后必定**恰好第八个不可达判定**」；修订后身份数量**实测**。

**身份口径（与 §3.4.1 对齐，Q5）**：`身份 = 文件 + 接收者限定函数 + 角色 ID`。
**逐个核对、每角色恰好一次**；角色 ID 必须**作为实参进入真实门禁调用**（`admit(roleID, req)`）
**并随结构化事件落库**（`{stage, candidate_id, role_id, form_id, verdict, code, reason}`，与 §3.5 **逐字一致**的 **7 字段**；缺 `form_id` 的 6 字段写法作废，B5/R8），
**不得是注释或闲置常量**；**符号存在不等于行为有效**。AST 只核对「角色 ID 集合身份」，不核对总数。

| # | 角色 ID（照抄 §3.4.1 实测清单） | 文件 | 接收者限定函数 | 真实挂点 | 形态 |
|---|---|---|---|---|---|
| 1 | `G1-config-branch` | `internal/agent/agent.go` | `(*Runner).Run` | 配置支线、调模型之前 | F2 |
| 2 | `G1-source-branch` | `internal/agent/agent.go` | `(*Runner).Run` | 源码支线 `:795` 之前，取生成前快照 | F5 |
| 3 | `G1-engine-pregen` | `internal/optimizer/engine.go` | `(*Engine).Run` | 生成前 | F1 |
| 4 | `G2-candidate-loop` | `internal/agent/agent.go` | `(*Runner).Run` | 候选循环 `beginAttempt`(`:585`) 之前 | F2 / F4 |
| 5 | `G2-engine-loop` | `internal/optimizer/engine.go` | `(*Engine).Run` | 候选循环 `cm.Add`(`:699`) 之前 | F1 |
| 6 | `G3-worker-boundary` | `internal/worker/executor.go` | `(*Executor).Execute` | `e.resolve`(`:181`) 之前 | F3 |
| 7 | `G3-source-final` | `internal/agent/agent.go` | `(*Runner).RunSourceOptimization` | 两生成分支汇合、`Build`(`:1556`) 之前 | F5 |

- **五形态全覆盖**：F1 `runner.go:643-674`（`engine.Run`）；F2 `runner.go:598-642`（`ar.Run`）；
  F3 `internal/worker/executor.go` 的 `Executor.Execute`（`e.resolve` `:181` 之前）；
  F4 `agent.go:861-870`（`runCandidate` 回退 `runExperiment`，**不走 worker**）；
  F5 `agent.go:795`（`RunSourceOptimization`，**不走 worker**）。
- **F5 门禁数 ✓✓**：生成前支线 `G1-source-branch` + 两分支汇合 `Build:1556` 前的
  `G3-source-final`；**不得 ✓✓✓**。第二点合并预筛与执行前职责，不重复计数（Q4 / §3.4.2）。
- **恒定断言是「每角色恰好一次」，不是「总数恒定」**：上表 7 行是**当前边界的实测结果**，
  **数量随边界变**；施工后必须从**真实调用 / 结构化事件**中提取角色 ID 集合，
  不能从注释里 grep 出来自证。
- **逐门禁活性**：「同一拒绝契约下删任一门禁都红」不成立（G1 拒绝让 G2/G3 到不了，Q5）；
  按 §3.4.4 **每角色独立夹具**，正常上游放行后在该边界构造违规；生产无法形成的状态归
  防御测试，并在隔离 worktree 固定解除上游遮挡。

**静默过滤统一（codex 第 4 轮实施裁定 2）**：`nonEmptyConfigs`（`agent.go:1350-1358`）与
`enforceCandidateCount` 超量截断（`:1286-1312`）**保留过滤 / 截断行为**（不许为维持旧统计删掉它们），
但必须写死一条口径：**静默过滤 / 截断不是门禁拒绝，不冒充结构化事件**——结构化拒绝事件**只由三处门禁
（G1/G2/G3）拒绝产生**，且带 §3.5 定义的 `role_id` / `form_id`；被过滤 / 截断的候选只能进各自的可查询记录
（不占用拒绝事件 schema）。**本节不再写「`nonEmptyConfigs` 必堵 / `enforceCandidateCount` 升级为结构化事件」**
把冲突钉死；§6 判据表对应的分类行（如 #5 / #19）**已由 R3 重新评审、重新计数**（现行 19 行 / 12 强 / 7 不变 / 0 变松），R2 只在此消除 §5↔§6 的逻辑矛盾，
**不改 §6 分类行**。

**独立拒绝观测对账（codex 第 4 轮实施裁定 4）**：夹具必须**独立观测实际门禁拒绝的候选身份**
（来自门禁调用返回值 / §3.5 拒绝事件的 `candidate_id` 集合），再与 `SkipStageAdmission` 的 `SkipRecord`
记录**逐项比对**。**禁止**用 `MaxExperiments − 执行数 − 其他 skip` 反算「被拒数」——那是恒等式反解、
会掩盖 SkipRecord 写入缺失。`SkipRecord` 恒等式（§6 #16：`实测执行数 + 被拒数 + skip 数 == MaxExperiments`）
仍成立，但「被拒数」必须是**独立可观测的量**；**删 `SkipRecord` 写入必须直接破坏该对账**（对账红、恒等式红），
不能靠其他项抵消。

### 冻结契约注入链与执行载荷绑定（Q1）

**任务创建时**从 `model.ProgramRegistry`（表 `program_registry`）取带 `Version`/`Hash` 的
**冻结副本**（深拷贝），**显式注入** `agent.Runner`（`internal/agent/agent.go:105` 的 `New`
现 **5 参、无契约**）与 `optimizer.Engine`（`internal/optimizer/engine.go:197` 的 `NewEngine`
现 **5 参、无契约**）——两者今天都没有契约入参，是补注入链而非「加个字段」（§3.2.0 / §14.3 第 3 条）。

- `runner.go:634` 的 `ResumeFrom` **不得重读最新契约覆盖旧快照**（续跑只校验目标哈希，不重建冻结语义）。
- **G2 产出并冻结 `AdmissionFacts`**（§3.2 定义：`Kind` / `Level` / `TouchedScopes` / `Targets`），
  **不再从 `Configuration` 猜 `Kind`**；G1 只判 Kind/Level + 冻结契约有效性，
  G3 完整复校并核对 `PayloadBinding.Writes` / `PayloadHash` 与实际执行内容（§3.2.1）。
- `JobSpec` 携带契约副本、冻结事实与**执行载荷绑定摘要**；契约版本
  （`EvolutionContract.Version`）与行版本（`program_registry` 乐观锁列）**是两个不同的量**，分别定义（§3.2.0）。

```bash
sed -n '105,105p' internal/agent/agent.go                          # → func New(...5 参、无契约)
sed -n '197,197p' internal/optimizer/engine.go                     # → func NewEngine(...5 参、无契约)
git grep -n "ResumeFrom" -- internal/controlplane/runner.go        # → :634 续跑不重建冻结契约
```

### JobSpec 生产者口径与字段集合身份（Q1）

- **唯一基础构造函数**是 `worker.NewJobSpec`（`internal/worker/job.go:121`）；上层包装入口 **4 个**：
  `agent.candidateJobSpec`（`agent.go:893`，转调 `worker.NewJobSpecWithAdapter`）、
  `worker.NewJobSpecWithAdapter`（`internal/worker/adapter_identity.go:151`）、
  `RegistryJobSpecSource.BuildJobSpecForRun`（`internal/controlplane/job_spec_source.go:182`，
  `:218` **直接调** `NewJobSpec`）、`controlplane.remoteJobSpec`（`runner.go:814`）。
  **不许再写「三个生产者」**（§14.3 第 12 条）。
- **JobSpec 现 15 字段**，需携带**契约副本 / `AdmissionFacts` / `PayloadBinding` 摘要**。
  **15→17 的数字必须重跑**；§9-8（现 §9.1 判据 8）已改为**按字段名集合身份断言、不按计数**
  （见 §9.1「判据 8 · JobSpec 字段名集合身份 + 4 个包装入口 + 冻结事实逐个断言」），不再钉「17 字段」
  计数、也不存在「加到 18」的计数口径 —— 一律**按字段名集合身份断言，不按计数**
  （防等量替换：删一个旧字段、补一个新字段仍得 17）。验收断言 = 原 15 字段名集合 ∪ 新增字段名
  逐个存在且非空，「字段数 == 17」**不是**验收条件。

```bash
git grep -n "func NewJobSpec" -- internal/worker/job.go                                   # → :121
awk '/^type JobSpec struct \{/,/^\}/' internal/worker/job.go | grep -cE '^[[:space:]]+[A-Z][A-Za-z]+[[:space:]]'   # → 15（现状）
git grep -nE 'func \(r \*Runner\) candidateJobSpec|func \(s \*RegistryJobSpecSource\) BuildJobSpecForRun|func remoteJobSpec|func NewJobSpecWithAdapter' -- 'internal/**/*.go' ':!*_test.go'   # → :893 / :182 / :814 / :151（4 个包装入口）
git grep -n "worker.NewJobSpec" -- internal/controlplane/job_spec_source.go              # → :218 直调基础构造函数
```

### 旧 worker 阻断并入 P2（Q1 唯一结论）

- 原 **P2-fix2 不再是独立任务**，是 **P2 正确性前提**，**并入 P2**、**不得标已完成**
  （§12.3 Q1 / §14.6 C）：执行顺序 `P7b-impl → P2（含原 P2-fix2）→ P2-fix1 → P3 → P4 → P5 → P6`。
- **逐文件改动 + 判据**：claim 时**拒绝不支持「执行前复校」/ 低于 `min_worker_version` 的 worker**；
  可用 `internal/worker/worker.go:225` 分配时逐项检查能力来**强制带版本的准入能力**
  （能力名带版本，缺该能力即 `ErrCapabilityMismatch` / `ErrWorkerUnavailable`）。
- 依据：`internal/worker/client.go:97-102` 标准 `json` 解码（实测 `client.go:63` / `:70` 的
  `json.Unmarshal`，**无 `DisallowUnknownFields`**）⇒ 老 worker 会**静默忽略新字段**、
  **第三门禁永远不生效**。这是「写好但不跑」的第四个形态，不修则 G3 的 F3 覆盖是假证据。
- **P2 结项四问里必须单独给出这一条的验收结果**（与 G1/G2/G3 挂点活性并列，不得并入「其他」）。

```bash
git grep -nE 'json\.(NewDecoder|Unmarshal)|DisallowUnknownFields' -- internal/worker/client.go   # → :63 / :70，无 DisallowUnknownFields
sed -n '225,225p' internal/worker/worker.go                        # → for _, cap := range req.Capabilities（分配时逐项检查能力）
```

### 数据库 CAS 写服务（Q6）

**DB CAS 是 P2 必做，不得降级为「进程内顺序化」遗留**（§12.3 Q6 / §14.3 第 6 条）。

- `program_registry` 增加**独立行版本列**（如 `evolution_version`），**不能只把 Version 放在 JSONB 契约里**：
  `internal/store/repository.go:783` 的 `SaveRegistryProgram` 是**无条件**
  `OnConflict{DoUpdates: 手写 15 列}`，挡不住两个并发 PUT 互相覆盖；
  **新增的契约列与行版本列必须一起加进 `DoUpdates`**，否则「插入成功、更新丢失」（P7b 实证过的形态）。
- **先例**：`repository.go:460` 的 `expectedVersion` / `WHERE id = ? AND version = ?`
  （`UpdateCandidateStatus` `:458`，`RowsAffected == 0 ⇒ ErrVersionConflict`）；本次照此改成条件 UPDATE。
- 读取当前行后，**同一事务内**完成**合并 → 契约校验 → 审批判定 →
  `UPDATE … WHERE id=? AND version=?`**；成功后才**更新缓存**；
  **失败不得留下「内存已变、DB 未变」**，**不得自动重试覆盖用户旧版本**。
- **通用 `PUT /programs/:id` 与专用契约 PUT 共用一个「先提交数据库、后发布内存状态」写服务**：
  未带契约时**保留 DB 当前值**（防通用 PUT 从零构造 `programDef` 静默清零契约），
  带契约时执行**完全相同**的校验与授权。
  `internal/controlplane/program_handler.go:177`（先更内存 `h.reg.UpdateProgram`）/ `:184`
  （后持久化 `h.persist`）的**顺序必须一起修**。

```bash
git grep -n "func .*SaveRegistryProgram" -- internal/store/repository.go              # → :783 无条件 OnConflict
sed -n '786,790p' internal/store/repository.go | grep -oE '"[a-z_]+"' | wc -l        # → 15（DoUpdates 手写列数，现状）
git grep -n "expectedVersion" -- internal/store/repository.go                        # → :235 / :458；:460 WHERE id = ? AND version = ?
sed -n '177,177p' internal/controlplane/program_handler.go                           # → 先更内存 h.reg.UpdateProgram
sed -n '184,184p' internal/controlplane/program_handler.go                           # → 后持久化 h.persist
```

### HTTP 口径：428 / 412 / 409 / 403 与 ETag（Q6）

| 情形 | HTTP | 说明 |
|---|---|---|
| 缺必要 `If-Match` | **428** | 契约/行版本写入必须先带前置条件 |
| 版本不匹配（含并发 CAS 失败） | **412** | ETag / 行版本比对失败、`RowsAffected == 0` |
| 独立业务状态冲突 | **409** | **仅此一类，不得与 412 混用** |
| 审批不足 | **403** | 放宽需 `ActionApprove` |

- **ETag 与实际 CAS 行版本一致**（ETag 由该独立行版本列生成，不是由契约 JSON 生成）。
- **契约版本（`EvolutionContract.Version`）与行版本（`program_registry` 独立乐观锁列）是两个不同的量**：
  CAS / `If-Match` / ETag 用**行版本**；契约 `Version`/`Hash` 只用于冻结副本一致性校验
  （§3.2.0 判定 ①），**不参与 CAS 比对**。行版本每次成功写入自增，契约版本随契约内容变更，
  二者不必相等、不得互相代用。

### map↔struct 转换、精度与 WARN 落点（Q6）

- DB 用 `map[string]interface{}` + jsonb、运行期用 `adapter.EvolutionContract` struct 是**有意分层**，
  但 **JSONB number 反序列化成 `float64`** 会让 `Version`/`Hash` 分叉 ⇒ 必须有
  `evolutionContractToMap` / `evolutionContractFromMap`（`FromMap`）**两个转换函数** +
  **往返与精度测试**（构造大整数 / 负数 / 边界值，断言 `FromMap(ToMap(x)) == x`
  且 canonical `Hash` 不变；数字一律走显式整型转换，不依赖 `float64` 回推）。
- `SyncPrograms` 真实位置是 **`internal/controlplane/program_handler.go:663`（不是 `programs.go`）**；
  代码声明与 DB 不一致的 **WARN** 用 `AdminService.Audit("system", …)`
  （`internal/controlplane/admin.go:86`，`actor` 为空默认 `system`），不留裸 `log.Printf` 自证。
- `internal/model/program_registry.go:18` 的 `ProgramRegistry` 加**契约 JSONB 列 + 独立行版本列**，
  `AutoMigrate` 补列；两个转换函数与该结构体字段集合一一对应。

```bash
git grep -n "func SyncPrograms" -- 'internal/**/*.go' ':!*_test.go'      # → program_handler.go:663（非 programs.go）
sed -n '85,92p' internal/controlplane/admin.go                           # → :86 AdminService.Audit，actor 为空默认 system
git grep -n "type ProgramRegistry struct" -- internal/model/             # → program_registry.go:18
```

**本环不新增任何生产不可达判定**：以上 CAS / HTTP / 转换断言全部由 `PUT /programs/:id` 与
专用契约 PUT 的真实请求驱动；不许把「符号存在」当「行为有效」。

### 后端逐文件改动表

| 文件 | 改动 | 依据 |
|---|---|---|
| `internal/adapter/evolution.go`（新） | 全部纯类型 + `AdmitCandidate` + `ConservativeDefaultContract` + canonical JSON / `Fingerprint()` + 深拷贝 | §3.2 |
| `internal/adapter/evolution_test.go`（新） | 表驱动 + 确定性（乱序输入）+ 变异锚点 | §3.2.3 |
| `internal/adapter/program_decl.go` | 加 `Evolution EvolutionContract` | §3.1 |
| `internal/agent/agent.go` | 按上表角色 ID 挂 `G1-config-branch` / `G1-source-branch` / `G2-candidate-loop` / `G3-source-final`；`nonEmptyConfigs` / `enforceCandidateCount` **保留过滤 / 截断行为**（不删；**静默过滤不是门禁拒绝、不冒充结构化事件**，结构化拒绝事件只由三处门禁产生）；`runCandidate`（F4）不设门禁 | Q7 / 裁定 2 |
| `internal/optimizer/engine.go` | 挂 `G1-engine-pregen`（生成前）与 `G2-engine-loop`（`cm.Add :699` 之前） | Q7 |
| `internal/worker/executor.go` | 挂 `G3-worker-boundary`：在 `e.resolve :181` 之前完整复校 + 核对事实与实际载荷绑定 | Q7 |
| `internal/controlplane/candidate_prefilter.go` | **不改**：`ValidateCandidateConstraints` 原实现保留，仅从 P2 改动清单与活路径验收移除 | Q7 |
| `internal/model/program_registry.go` | 契约 JSONB 列（表 `program_registry`，`AutoMigrate` 补列）供冻结副本读取；**独立行版本列**见 Q6 | Q1 / Q6 |
| `internal/agent/agent.go`（`New :105`）、`internal/optimizer/engine.go`（`NewEngine :197`） | 构造函数补**冻结契约**入参（现各 5 参、无契约），任务创建时显式注入；`runner.go:634` 续跑不重读 | Q1 |
| `internal/worker/job.go` | `JobSpec` 携带契约副本 / `AdmissionFacts` / `PayloadBinding` 摘要；按**字段名集合身份**断言，不按计数 | Q1 |
| `internal/agent/agent.go`（`:893`）、`internal/worker/adapter_identity.go`（`:151`）、`internal/controlplane/job_spec_source.go`（`:182`/`:218`）、`internal/controlplane/runner.go`（`:814`） | **4 个 JobSpec 包装入口**全部填契约/事实/载荷摘要；**不许写「三个生产者」** | Q1 |
| `internal/worker/worker.go`（`:225`）、`internal/worker/client.go`（`:63`/`:70`） | claim 按**带版本准入能力** + `min_worker_version` 拒绝旧 worker；标准 `json` 解码无 `DisallowUnknownFields` 是根因 | Q1 |
| `internal/controlplane/hypothesis_validation.go` | **不改**：`DetermineChangeType` **不进入生产可达链路**（§4 Q2），N32 流水线原实现一行不改；该文件仅作为 `AllowedChangeTypes` 的 5 个 `ChangeType` 枚举来源（`:32-40`）。**声明是权威、能力位只说明 Adapter 有没有管线**，不从能力位反推判定；也**不得**再写「给它固定顺序加第 ⑦ 步」或「接入契约自检（首次进入生产可达链）」 | Q2 |
| `internal/controlplane/evolution_handler.go`（新） | `GET/PUT /programs/:id/evolution-contract` + `POST /programs/:id/candidate-admission`；放宽需 `ActionApprove` | Q1 / Q6 |
| `cmd/rsi-web/main.go` | 注册 3 条路由 | Q1 / Q6 |
| `internal/model/program_registry.go`（`:18`）、`internal/store/repository.go`（`:783`/`:460`） | 加**契约 JSONB 列 + 独立行版本列**（`AutoMigrate` 补列）；`SaveRegistryProgram` 改条件 `UPDATE … WHERE id=? AND version=?`，**DoUpdates 手写 15 列必须同时补契约列与行版本列**；`RowsAffected==0 ⇒ ErrVersionConflict` | Q6 |
| `internal/controlplane/program_handler.go`（`:177`/`:184`/`:663`） | 通用 PUT 与专用契约 PUT 共用「**先 DB 后内存**」写服务；修 `:177`→`:184` 顺序；未带契约保留 DB 当前值；`SyncPrograms` 在本文件 `:663` | Q6 |
| `internal/controlplane/evolution_handler.go`（HTTP 层）、`cmd/rsi-web/main.go` | 428 / 412 / 409 / 403 口径 + `If-Match` / ETag 与行版本一致 + `ActionApprove`；3 条路由注册 | Q6 |
| `internal/controlplane/programs.go` | `programDef` 加 `Evolution`、**9 条语言 demo 字面量填声明**（`builtinPrograms()` 函数体，含多行 `js-serve-demo` `:218`；**不是「8 条」**）、`programDefsFromDecls` 加字段；`Registry.Get/SetEvolutionContract` 走共用写服务（深拷贝）；`evolutionContractToMap` / `FromMap` + 往返与精度测试 | Q7 / Q6 |
| `internal/adapter/starrocks/programs.go` | `DefaultProgram()` 填 StarRocks 五项声明（`MaxLevel=L1` / `T2` / `S5` / `V1` / `A`，见 §4 Q7 表 #10）；**领域声明落 Adapter、不落 Core**（Core 只放中性 `EvolutionContract` 类型，不认识产品 ID） | Q7 |
| `internal/adapter/pulsar/programs.go` | `DefaultProgram()` 填 Pulsar 五项声明（`MaxLevel=L1` / `T2` / `S5` / `V1` / `A`，见 §4 Q7 表 #11）；**领域声明落 Adapter、不落 Core** | Q7 |
| `internal/adapter/bootstrap/programs.go` | `Programs()` 汇总接线：继续调用两个 `DefaultProgram()` + 语言 demo 声明，合计 **11 个程序**（9 demo + 2 领域）；T4 的 Registry＋bootstrap 集成夹具放 `tests/`，**不得在 `controlplane/*_test.go` 新增 bootstrap 依赖** | Q4 / Q7 |
| `internal/controlplane/admin.go`（`:86`） | 代码声明与 DB 不一致的 WARN 落 `AdminService.Audit("system", …)` | Q6 |
| `scripts/mut/<MUT>.sh`（**新，63 个**（R16 加 `M-BC`…`M-BJ` 8 个），非 Go 验收夹具） | 每条 §7.3 变异一个脚本：`set -euo pipefail` + 接收 worktree `$1` + 锚点恰好一次 + 只施加一处（按 §7.3「可编译落点」）+ 保留函数签名；示范全文见 §7.3「R12/S3 变异夹具」的 `M-A.sh`，其余 62 个同构；**每个脚本必须能独立 apply 且 `go build ./...` 通过** | R12/S3（§9.1 判据 3）；R14/A3 由 39 增至 55（`M-AM`…`M-BB` 16 条补 92/92 身份覆盖） |
| `internal/model/admission_event.go`（**新**） | 结构化拒绝事件表 `admission_events`：**8 列** = §3.5 的 7 字段（`stage` / `candidate_id` / `role_id` / `form_id` / `verdict` / `code` / `reason`）+ **`counter_value`**（`atomic.Int64` 峰值快照，判据 9 对账用的**附加列**，不属 7 字段 schema）；`AutoMigrate` 建表 | §3.5 / §9 判据 9（R12/S5） |
| `internal/controlplane/admission_event.go`（**新**） | `emitAdmissionEvent(...)` 宿主：三处门禁（G1/G2/G3）拒绝分支统一调用，写 `admission_events`（含 `counter_value`）；**M-AJ 的删除落点**（只删这一处 emit ⇒ T25 `rejection_events_candidate_ids` 红） | §3.5 / 判据 9（R12/S5） |
| `internal/controlplane/evolution_handler.go`（新，续上表） | `GET /programs/:id/admission-events` 只读端点（判据 9 用同一 `RSI_DB_DSN` 直查 `admission_events`，端点供前端与人工核对；**不得**用它替代 psql 直查） | §3.5 / 判据 9（R12/S5） |
| **合计/口径** | 上表全部挂点在活路径；**本环不新增生产不可达判定**；行号按开头复跑命令重跑 | Q7 / Q1 / Q6 |

> **11 个程序 vs 10 个 Adapter 实例（不同源，不许机械替换）**：`builtinPrograms()` 9 个 demo +
> `bootstrap.Programs()` 汇总 2 个领域程序 = **11 个程序**（`program_ids total 11 unique 11`）；
> 而 `Instances()`（`bootstrap.go:23`）内 `New(` = **10 个 Adapter 实例**——两者是不同量，
> **不许全文机械把「10」换成「11」**（复跑命令见 §0.1 与本节开头）。

### 前端逐文件改动清单

| 文件 | 改动 |
|---|---|
| `web/src/api/types.ts` | `EvolutionContract` / `AdmissionResult`；Program 加 `evolution_contract` |
| `web/src/api/client.ts` | 3 个新方法 |
| `web/src/pages/projects/ProgramPage.tsx` | 「进化能力声明」区块 + 「候选准入校验」表单 |
| `web/src/pages/projects/evolutionAdmission.ts`（新，纯函数） | `decideAdmissionView` / `contractBadges`（未声明、未校验必须与「通过」不同色） |
| `web/tests/evolutionAdmission.test.ts`（新） | 走既有 esbuild+node 跑法，`npm run test:evolution-admission` |

**契约变更点名**：`GET /programs/:id` 响应新增 `evolution_contract`；新增 3 条路由；
`JobSpec` JSON 新增字段按**字段名集合身份**断言（见 Q1 小节），**不按计数**。

---

## §6 判据增删对照表

> **本表口径**：每行是一条**既有判据**，「判定」指 P2 之后它相对 v2 是变强 / 不变 / 变松。
> 「变强」的定义不是「跑绿」，而是 **删掉 P2 新增的守卫/结构化处置，对应 §7 用例会红**。
> 末列「活性证据」= **删掉它就红的用例 / 变异锚点**，一处一变异（QA P1-4：一次删两个调用点的变异无效，
> 已拆 M-C1/M-C2、同函数多调用点各自成条）；**不许写「N 例穷举 ⇒ 守卫被钉住」这种无单点可删的伪证据**。

| # | 既有判据 | P2 之后 | 判定 | 活性证据（删掉就红的用例 / 变异，一处一变异） |
|---|---|---|---|---|
| 1 | `CapabilityLevel` 仅格式校验 | 判定 **⑤** `Level ≤ MaxLevel` → `LEVEL_ABOVE_CEILING`（**④** 实为 `FACTS_INCOMPLETE`，不得按旧编号删生产代码） | **变强** | 删准入⑤层级比较（或 M-F 比较方向 `LE`→`GE`）⇒ T1 `TestAdmitCandidateTable` 的 `LEVEL_ABOVE_CEILING` 行全红 |
| 2 | 「允许变更类型」零调用 | 能力位自检分流为 UNVERIFIED（10 个内置 nil Profile 全转 UNVERIFIED，见 §3.4 / §14.3 #13），尚未构成可验证的判定提升 | **不变**（原记『提升』系空话，如实改） | 无独立可红用例：`DetermineChangeType` 在 10 个内置 nil Profile 下恒走 UNVERIFIED，删它不会让任何行为用例红 ⇒ 如实改记不变 |
| 3 | 作用域从不参与预筛 | 判定 **⑦** `TouchedScopes ⊆ Scopes` → `SCOPE_NOT_ALLOWED`（**⑥** 实为 `KIND_NOT_ALLOWED`） | **变强** | **完整实现绿**：T1 `TestAdmitCandidateTable/SCOPE_NOT_ALLOWED`、T2 `TestUndeclaredFallsBackToL1Conservative/scope_checked` 全绿；**单点删掉** `AdmitCandidate` 判定 ⑦ 的 `TouchedScopes ⊆ Scopes` 检查（M-X，只此一处、保留函数签名 ⇒ 变异体 `go build ./...` 通过）⇒ T1 子用例 `code == "SCOPE_NOT_ALLOWED"` 变 `--- FAIL`；**M-X 的指定失败断言只此 T1 一条**（R8/B2 订正：§3.3.2 #2 规定 `Declared=false` 跳过 ⑦，删 ⑦ 不可能让 T2 变红，v3 旧写法把 T2 列入 M-X 指定红属**不可达恒绿**，已删）；**再单点删掉**「`Declared == false` 时跳过 ⑦/⑧」的分支（M-AK，只此一处）⇒ T2 `.../scope_checked` 由 PASS 变 `--- FAIL`（未声明候选被 `SCOPE_NOT_ALLOWED` 误拒）。**M-X 钉「已声明时 ⑦ 有效」，M-AK 钉「未声明保守语义」，两者是同一判据的两面** |
| 4 | 禁止边界：无 | 判定 **⑧** `FORBIDDEN_TARGET`（四类 `TargetKind` 匹配规则；**⑦** 实为 `SCOPE_NOT_ALLOWED`） | **变强** | **完整实现绿**：T1 `TestAdmitCandidateTable/FORBIDDEN_TARGET`、T18 `TestAdmissionIsDeterministicUnderShuffle/target_kind_rules` 全绿；**单点删掉** 判定 ⑧ 的四类 `TargetKind` 匹配（M-Y，只此一处、保留函数签名 ⇒ 变异体 `go build ./...` 通过）⇒ 上述两条指定子用例红；M-Y 的指定失败断言 = T1 子用例 `code == "FORBIDDEN_TARGET"`、T18 子用例「乱序输入 ⇒ 字节级相同 reason + 相同 Hash」的 `--- FAIL` 原始输出 |
| 5 | 静默丢弃（`nonEmptyConfigs`） | 过滤 / 截断行为**保留**（`agent.go:1350-1358`），但被过滤候选的**身份 / 阶段 / 数量**必须进可查询的结构化记录；静默过滤**不是**门禁拒绝、不冒充 §3.5 的 7 字段结构化拒绝事件（codex 裁定 2 / §5「静默过滤统一」） | **变强**（R3 重新评审：新增结构化可见性） | **完整实现绿**：T29 `TestFilteredCandidateVisibilityRecord/filtered_ids_and_stage_and_count`；**单点删掉** `nonEmptyConfigs` 过滤候选的可查询记录写入（M-Z，**不删过滤本身**、保留分支 ⇒ 变异体 `go build ./...` 通过）⇒ 该指定子用例红；M-Z 的指定失败断言 = 记录含 `candidate_id` / `stage` / `count` 的 `--- FAIL` 原始输出 |
| 6 | 执行前零校验 | `JobSpec` 携带 `FrozenContract` / `AdmissionFacts` / `PayloadBinding` 摘要，G3 完整复校 + 核对事实与实际载荷绑定（**不**从 `Configuration` 猜 Kind） | **变强** | **完整实现绿**：T15 `TestExecutorDetectsTamperedContract/payload_binding_mismatch`、`TestExecutorDerivesKindFromPayload/frozen_facts_not_guessed` 全绿；**单点删掉** `JobSpec` 携带的冻结事实（`AdmissionFacts` / `PayloadBinding` 摘要）或 `FrozenContract` 绑定（M-N，只删这一处、`internal/worker/job.go` 字段与 `executor.go` 读取处同删 ⇒ 变异体 `go build ./...` 通过）⇒ T15 上述两条指定子用例红；M-N 的指定失败断言 = `code == "BINDING_MISMATCH"` / `PayloadHash` 不一致的 `--- FAIL` 原始输出。旧 worker 阻断**并入 P2**：claim 按带版本准入能力 + `min_worker_version` 拒绝（§5「旧 worker 阻断并入 P2」、§9 判据 8-B），**不留人工豁免、不归 §12.2.2 #11 人工确认** |
| 7 | 「未声明 ⇒ 不限制」先例 | 未声明 ⇒ L1 最小权限 | **变强** | M-H（未声明改回「不限」）⇒ T2 `TestUndeclaredFallsBackToL1Conservative` 红 |
| 8 | **今天一条门禁都没有**（五形态全裸） | **五形态矩阵全覆盖** | **变强** | T20 `TestOverCeilingRejectedInAllFiveExecutionForms`；逐形态**一处一变异** M-B/M-C1/M-C2/M-D/M-E，各自破对应形态 Run B 的副作用计数（F1 超天花板不可构造的偏差见 #10） |
| 9 | 契约唯一副本：今天不存在 | `program_registry` 单权威 + 回填不覆盖 + 不一致 WARN | **变强 + 一处有意的可见性削弱，须人工确认**（R10） | M-M（`SyncPrograms` 改成覆盖 DB）⇒ T9 `TestSyncProgramsBackfillsOnlyWhenMissing` 红；M-K（`DoUpdates` 去掉 `evolution_contract` 列）⇒ T7 第二段红。**R10「代码写 L1、线上 L3」属可见性削弱；§10 R10 正文已由第 6 环按 Q6 改写、现由 R2 按 Q6 改写（见 R10 段）** |
| 10 | `PrefilterVerdict` 四态 | 天花板判据在 F1 **不可自然构造**（F1 固定 L1、无合法的低于 L1 天花板夹具）⇒ 分别报告「真实支线拒绝 / 完整四查 / 高层事实防御测试」三路证据，**不得宣称 F1 产生超天花板候选**（Q2） | **不变**（改为如实口径） | 「在 F1 造超天花板候选」是**空转**锚点（永不触发，设了必假绿）⇒ 不设；改由三路各自独立可红：① 支线拒绝 T13 `TestRulePathRejectedBeforeCandidateCreated` + M-C1/M-C2；② **完整四查 T13 `TestRulePathRejectedBeforeCandidateCreated` / `TestRulePathRejectedBeforeBudget` + M-C1/M-C2**（T10 是 F2 的 G1 零模型调用、M-B 是 agent 配置支线 G2，二者配给 F1 属**错形态代证**，不得配给 F1）；③ 高层事实 T20 的 F1 形态 + M-F（标注防御测试，不是生产观测）。**F1 固定 L1，不得用 `SCOPE_NOT_ALLOWED` 代证 `LEVEL_ABOVE_CEILING`** |
| 11 | `ValidateCandidateConstraints` 五步 | **不变**（Q7：删掉「加第⑦步」方案，`stage_nodes_gate.go:31` 的 N32 死流水线不动、原实现一行不改） | **不变** | 不设「加第⑦步」变异——该流水线无生产可达性（`n32_liveness_test.go:9` 判「全实现、无一执行」），设了就是空转；原实现一行不改，无新增可删点 |
| 12 | 23 节点流水线行为 | 不变 | **不变** | 行为不改，无新增可删点 |
| 13 | `normalizeConfig` 静默改写 | 不变（遗留转 P3） | **不变** | 不改，无新增可删点 |
| 14 | 候选创建能力 | 无（归 P3） | **不变** | 不改，无新增可删点 |
| 15 | 去重 memo（`agent.go:577-580` `IsTested`/`MarkTested`） | P2 把 G2 钉在 `IsTested` 之后 / `MarkTested` 之前 / `beginAttempt` 之前；被拒候选**不写 memo**，不污染去重集 | **变强**（v3 补列） | **完整实现绿**：T26 `TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized` 绿；**单点删掉**落点 = 把 G2 移到 `MarkTested` 之后（M-R，只挪这一处 ⇒ 变异体 `go build ./...` 通过）⇒ 该指定子用例红；M-R 的指定失败断言 = 「同一候选第二次仍应被重新评估」的 `--- FAIL` 原始输出 |
| 16 | skip 记录 + `MaxExperiments` 恒等式（`engine.go:74`） | 新增 `SkipStageAdmission`；被拒候选写 `SkipRecord`，使「被门禁拒绝」可计账、不再伪装成「合法不测」；**被拒数来自 R2 定义的独立观测** | **变强**（v3 补列） | **完整实现绿**：T25 `TestSkipRecordIdentity` 四个子用例全绿；**单点删掉** `SkipRecord{Cause, Stage: SkipStageAdmission}` 写入（M-Q，只删这一处 ⇒ 变异体 `go build ./...` 通过）⇒ T25 `independent_rejection_observation_matches_skip_record` / `budget_identity` / `all_rejected_no_measurement_message` 三条指定子用例红；**再单点删掉**拒绝事件 emit（M-AJ）⇒ `rejection_events_candidate_ids` 红。指定失败断言 = 上述子用例 `--- FAIL` 原始输出；**禁止**用预算恒等式反解被拒数 |
| 17 | 实验预算（`beginAttempt` 预占，`agent.go:585`） | G2 落在 `beginAttempt` 之前 ⇒ 被拒候选**不消耗实验预算** | **变强**（v3 补列） | **完整实现绿**：T26 `TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs` 绿；**单点删掉**落点 = 把 G2 挪到 `attemptID := gate.beginAttempt(key)` 之后（M-S，只挪这一处 ⇒ 变异体 `go build ./...` 通过）⇒ 该指定子用例红；M-S 的指定失败断言 = 「预算 N、前 N 个全拒、第 N+1 个合法候选仍能测」的 `--- FAIL` 原始输出 |
| 18 | dirty rollback（`engine.go:692` `ResetConfiguration` 在 `cm.Add` `:699` 之前） | 行为保留（每个候选基座一致、回滚顺序原样保留）；本行只钉活性，**分类仍是「不变」** | **不变**（v3 补列） | **完整实现绿**：T31 `TestRollbackKeepsBasePerCandidate`；**单点变异红**：M-T 删 `ResetConfiguration`（只删这一处，变异体 `go build ./...` 通过）⇒ 该用例「上一候选不污染下一候选基座」断言 `--- FAIL`；M-T 的指定失败断言 = 该 `--- FAIL` 原始输出 |
| 19 | `enforceCandidateCount`（`agent.go:1286-1312`；`nonEmptyConfigs` `:1350-1358` 静默丢弃） | 下限补足 / 超量截断 / 空 config 过滤行为均**保留**；超量截断新增可查询结构化记录（身份 / 阶段 / 数量），**不**冒充门禁拒绝事件（codex 裁定 2 / §5「静默过滤统一」） | **变强**（R3 重新评审：新增结构化可见性） | **完整实现绿**：T30 `TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count`；**单点删掉** `enforceCandidateCount` 超量截断后的可查询记录写入（M-AA，**不删截断本身**、保留分支 ⇒ 变异体 `go build ./...` 通过）⇒ 该指定子用例红；M-AA 的指定失败断言 = 记录含 `candidate_id` / `stage` / `count` 的 `--- FAIL` 原始输出。既有行为活性另由 T31 `TestRollbackKeepsBasePerCandidate` + M-T、T32 `TestCandidateCountLowerBoundBackfill` + M-U、T33 `TestCandidateCountUpperBoundTruncation` + M-V 钉住（§7.2.2 / §7.3，各有可编译落点与指定 `--- FAIL` 断言） |
| **变松的** | — | — | **0 条** | 逐行复核见文末「0 变松」段 |

**判定编号现场复跑（R3；按章节标题定位，不沿用旧行号）**：

```bash
sed -n '399,415p' docs/governance/p2-design.md
grep -nE 'LEVEL_ABOVE_CEILING|SCOPE_NOT_ALLOWED|FORBIDDEN_TARGET|FACTS_INCOMPLETE' docs/governance/p2-design.md
git grep -n ChangeKind -- internal/worker/job.go; echo "ChangeKind exit=$?"
```

原始输出（判定表 ①–⑨ 与四个失败码在同一张表里，M-F/M-N/M-X/M-Y 按现行编号删生产代码）：
**〔R8 订正（2026-12-09）：下方 `text` 块是本次取证时点的旧快照（4 列、无「适用阶段」列）；R8 已为 §3.2.2 判定表增加「Stage 阶段」维度后改为 5 列，**现行的判定表以 §3.2.2 正文为准**，本块仅保留为当时原始输出，不得据它施工。〕**

```text
#### 3.2.2 判定顺序固定，失败码唯一
| ④ | 事实完整性：… | `FACTS_INCOMPLETE` | INVALID | Q3 |
| ⑤ | `Level ≤ MaxLevel` | `LEVEL_ABOVE_CEILING` | REJECTED | §10.6 |
| ⑥ | `Kind ∈ AllowedChangeTypes` | `KIND_NOT_ALLOWED` | REJECTED | §10.6 |
| ⑦ | `TouchedScopes ⊆ Scopes` | `SCOPE_NOT_ALLOWED` | REJECTED | §10.6 |
| ⑧ | `Targets` 不命中 `ForbiddenTargets` | `FORBIDDEN_TARGET` | REJECTED | §10.6 |
| ⑨ | G3：`Facts` 与 `PayloadBinding` 对齐实际执行内容 | `BINDING_MISMATCH` | REJECTED | Q2 |
406:| ④ | … `FACTS_INCOMPLETE` …
407:| ⑤ | … `LEVEL_ABOVE_CEILING` …
409:| ⑦ | … `SCOPE_NOT_ALLOWED` …
410:| ⑧ | … `FORBIDDEN_TARGET` …
ChangeKind exit=1
```

`git grep -n ChangeKind -- internal/worker/job.go` **零命中、exit 1**：`JobSpec` 15 字段里没有该幽灵字段（§14.3 #9 亦自认「空转变异」），故 M-N 只能删真实存在的冻结事实 / 载荷绑定落点。

### §6 补列判据说明（QA P0-6，编号 15–19）

> §6 原先漏列 5 个**既有**判据。它们不是 P2 新造功能，而是 **P7a/P7b 刚修好的跳过/去重防线**——
> 漏列等于让「删掉它们也不会红」，正是硬约束④的反面。补列 + 钉活性，判定只能落「变强 / 不变」。

**必须写清的三种假绿形态**（都是「把被门禁拒绝伪装成合法不测」）：

1. **被拒候选污染 memo**：若 G2 落在 `MarkTested`（`agent.go:580`）之后，被拒候选会被标记「已测」，
   后续轮次 `if memo.IsTested(cfg){continue}`（`:577`）直接跳过 ⇒ **永不再试**，报告里它等价于「测过但没结果」。
2. **全批被拒误报 `NoMeasurementError`**：一批候选全被 G2 拒绝、又没写 `SkipRecord` ⇒ `NoMeasurementError(len(configs), skips)`
   （`engine.go:882`）按空 skips 组装 ⇒ 文案变成「这批提案都测过了」，把「被门禁拒绝」说成「合法不测」。
3. **预算白耗**：若 G2 落在 `beginAttempt`（`agent.go:585`）之后，被拒候选先预占一次预算再被拒 ⇒ 预算耗尽、
   真实候选没机会上，且报告看不出是门禁吃掉了预算。

**逐行处置（落点 + 删掉就红的变异锚点；一处一变异）**：

- **15 去重 memo**：钉死 G2 在 `IsTested` 之后 / `MarkTested` 之前 / `beginAttempt` 之前。**完整实现绿**：T26 `TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized`；**单点变异红**：M-R 把 G2 移到 `MarkTested` 之后（只挪这一处，变异体 `go build ./...` 通过）⇒ 该子用例「同一候选第二次仍应被重新评估」断言 `--- FAIL`。
- **16 skip 记录 + 恒等式**：被拒候选写 `SkipRecord{CandidateID, Stage: SkipStageAdmission, Cause, Reason}`（新增 `SkipStageAdmission` 常量，挂在 `skip_report.go:30` 的 `SkipStage` 枚举上）。恒等式测试（夹具保证无去重短额）：`实测执行数 + 被拒数 + skip 数 == MaxExperiments`；等价写成 `实测执行数 + SkipsTotal == MaxExperiments`，其中 `SkipsTotal = 被拒数 + Apply/Precheck/Measure 跳过数`，硬不变量 `Σ SkipCounts == SkipsTotal`；残差 = 从未生成候选，由事件流解释（沿用 `engine.go:74` 注释口径）。**「被拒数」必须来自 R2 定义的独立观测**：夹具从门禁调用返回值 / §3.5 拒绝事件的 `candidate_id` 集合独立取得，并与 `SkipStageAdmission` 的 `SkipRecord` **逐项比对**；**禁止**用 `MaxExperiments − 执行数 − 其他 skip` 反解（codex 实施裁定 4）。**完整实现绿**：T25 `TestSkipRecordIdentity` 四个子用例；**单点变异红**：M-Q 删 `SkipRecord` 写入（只删这一处，变异体可编译）⇒ `independent_rejection_observation_matches_skip_record` / `budget_identity` / `all_rejected_no_measurement_message` 三条断言 `--- FAIL`；M-AJ 删拒绝事件 emit（只删这一处，变异体可编译）⇒ `rejection_events_candidate_ids` `--- FAIL`。删除 `SkipRecord` 写入必须直接破坏独立观测对账，不许靠恒等式其他项抵消。
- **17 预算**：G2 在 `beginAttempt` 之前，被拒候选不预占预算。**完整实现绿**：T26 `TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs`；**单点变异红**：M-S 把 G2 挪到 `attemptID := gate.beginAttempt(key)`（`agent.go:585`）之后（只挪这一处，变异体 `go build ./...` 通过）⇒ 该子用例「预算 N、前 N 个候选全被拒、第 N+1 个合法候选仍能测」断言 `--- FAIL`。
- **18 dirty rollback**：`engine.go:692` `ResetConfiguration` 必须在 `cm.Add`（`:699`）之前，保证每个候选基座一致。**完整实现绿**：T31 `TestRollbackKeepsBasePerCandidate`；**单点变异红**：M-T 删 `ResetConfiguration`（只删这一处，变异体 `go build ./...` 通过）⇒ 该用例「上一候选不污染下一候选基座」断言 `--- FAIL`。M-T 已配 T31 正式编号用例。
- **19 `enforceCandidateCount`**：`agent.go:1286-1312` 的截断（超量）/ 下限补足、`nonEmptyConfigs`（`:1350-1358`）空 config 过滤行为均保留；**超量截断新增可查询结构化记录（身份 / 阶段 / 数量），不冒充门禁拒绝事件**（裁定 2）。**完整实现绿 / 单点变异红**：T30 `TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count` + M-AA（删记录写入、不删截断本身，变异体可编译）；既有行为活性由 T32 `TestCandidateCountLowerBoundBackfill` + M-U、T33 `TestCandidateCountUpperBoundTruncation` + M-V 钉住（§7.2.2 / §7.3）。

> **不新增生产不可达判定**：以上 5 行全部是既有可达路径上的行为，补列是「钉活性」而非补功能。
> 所有 `go test` 判据重申 **`-count=1`**（P7b 实测 `ok (cached)` 是假绿）。

### §6 汇总（现场复跑，不沿用旧数）

**第一段 · 分类重新评审、重新计数（codex 裁定 2）**：R2 已把 §5 统一为「静默过滤不是门禁拒绝、不冒充结构化事件；被过滤 / 截断的候选身份 / 阶段 / 数量进入可查询的结构化记录」。因此 §6 中「未新增结构化拒绝…记为『不变』」的旧口径必须重判：**#5 / #19 由「不变」改判「变强」**（保留过滤 / 截断行为 + 新增结构化可见性，删掉可见性记录即 T29 / T30 红）。**不许为维持旧统计删掉可见性要求**。R3 现场重跑的现行汇总为 **19 行 / 12 强 / 7 不变 / 0 变松**；v3 旧汇总（10 强 / 9 不变）一律作废。

完整复跑命令原文（含 `-c` / `-E` / `-n` 等 flag，判定列用 `awk -F'|'` 取第 5 列后 `grep -c`；POSIX ERE 不认 `\s`/`\b`）：

```bash
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{print}' docs/governance/p2-design.md > /tmp/p2-s6-rows.txt
awk -F'|' '/^\| [0-9]+ \|/{print $5}' /tmp/p2-s6-rows.txt | grep -c '变强'
awk -F'|' '/^\| [0-9]+ \|/{print $5}' /tmp/p2-s6-rows.txt | grep -c '不变'
awk -F'|' '/^\| [0-9]+ \|/{print $5}' /tmp/p2-s6-rows.txt | grep -c '变松' || true
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++} END{print n,s,e}' docs/governance/p2-design.md
grep -nE '^\| [0-9]+ \|' /tmp/p2-s6-rows.txt | grep -cE 'R3 重新评审'
```

原始输出：

```text
12
7
0
19 12 7
2
```

`grep -c '变松'` 无匹配时 `grep` 退出码为 1，故加 `|| true` 只保留计数 `0`、不改口径；最后一行 `2` 是两条重判行（#5 / #19）的现场命中数。`awk` 一行与 `grep -c` 三行互为交叉校验，行数 `19 = 12 + 7 + 0`。

**第二段 · 数字沿革（防再次错账）**：14 个原有行在步骤 A 快照（commit `ca77daa`）实测 `9 强 / 5 不变 / 0 变松`（补列前命令输出 `14 9 5`）；C 步把第 2/5 行两条空话如实改记「不变」后，这 14 行曾为 `7 强 / 7 不变`。v3 补列 5 行后旧汇总一度是 `10 强 / 9 不变`；**R3 按裁定 2 把 #5 / #19 重判为变强**，现行 19 行 = `12 强 / 7 不变 / 0 变松`。任何一版数字都按本节第一段命令现场重跑，**不沿用旧账**；§11④ 的引用一律按「§6 汇总 第一段」标题定位，不再写漂移的旧行号。

**第三段 · v2 旧账订正（按内容定位，不写旧坐标）**：§12.2 P1-1 与 §14.3 #15 保留的「原文 11 强 / 3 不变 / 0 松」是 **v2 错账**（11+3=14 行虽凑得上，但强/不变 split 错）；历史原文与数字原样保留为证据，由第 6 环就地加「v3 订正（2026-12-09）」标注。§11④ 旧稿引用的 `:945` / `:958` 是行号漂移前的旧坐标（`:945` 实为 dirty rollback 行），**现行一律按本段标题与第一段命令原文定位**。

**第四段 · 机器可判定条件（与人工语义结论分开写）**：
1. 第一段 5 条命令输出必须为 `12` / `7` / `0` / `19 12 7` / `2`；判定列出现「变松」即机器条件失败，硬约束④不满足，须停下修、不得带病收口。
2. 每条「变强」行必须同时有**编号 T + 子用例名 + 编号 M + 可编译落点（`go build ./...` 通过）+ 指定 `--- FAIL` 断言**；缺少任一项即不算覆盖，不凭名字存在认定覆盖。

**第五段 · 「0 变松」是人工语义结论，单列**：逐行比较 P2 前后「拦截 / 拒绝的触发条件是否被放宽」属**人工语义判定**（§6 汇总行、§12.2.2 #14），**不得**混入「自动化测试通过」结论，也不由第四段机器条件代替。第 10/11 行是如实口径修正、第 12–14 行原样保留转 P3、第 15–19 行是把既有防线补进账并新增可见性，人工复核须逐行给出「未放宽」的理由；**人工项由 R5 在 17 项清单里给结果栏**（§12.2.2 #14），R3 只在 §6 / §11 指明归属、不填结果。

---

## §7 测试与变异清单

### 7.1 必跑

> **R9/B2 shell 口径**：以下 `go test $PKGS` 依赖 shell 词分割（bash `argc=N` / zsh `argc=1` 不同），**必须在 bash 下执行**
> （`#!/usr/bin/env bash` 或 `bash -c`）。package 清单来自 §9.0.1 生成器，该生成器已 `strip('`')` 去反引号并断言无残留。

```bash
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./...
# B5（R6-B4 / R7-Q5）：包清单按 §9.0.1 生成的 tsv 动态去重，不硬编码；显式断言含 ./internal/store。
PKGS=$(cut -f2 /tmp/p2-t-expected.tsv | grep -v '^—$' | sort -u | paste -sd' ' -)
printf 'PKGS=%s\n' "$PKGS"
case " $PKGS " in *" ./internal/store "*) ;; *) echo 'STORE_PKG_MISSING'; exit 1;; esac
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test $PKGS -count=1
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./tests -count=1
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run ./internal/governance/corehygiene/cmd/corehygiene
cd web && npm run build && npm run test:evolution-admission
```

`/tmp/p2-t-expected.tsv` 由 §9.0.1 现场生成（`package` 列即上表 package 列），**包清单不硬编码**；
`case` 断言保证 `./internal/store` 在清单内 —— 旧清单（`adapter/controlplane/agent/optimizer/worker`）漏了
`./internal/store`，会让 T35 / M-AG 永久 `NO_EVIDENCE`（B5 / R7-Q5）。

每条贴 `=== RUN` 计数，不只贴 `ok`；补充三条总则（QA P0-8 / AGENTS.md）：

- **`t.Skipf` 一律改 `t.Fatalf`**：证据缺失（夹具没造出、事件没落库、命令没跑到）⇒ **红，不许静默绿**；
  跳过只允许出现在明确登记的人工确认项，不得出现在自动化判据里。
- **`ok` 只说明「匹配到的都过了」**：每条必须贴 `=== RUN` 计数 **与期望数**，两者相等才算覆盖；
  期望数按 §7.2 / §7.2.1 / §7.2.2 用例清单点数，统计命令须贴**完整原文**（含 `-c` 等 flag、输入文件）。
- **`./tests` 全量含 `t.Skipf` 的 P6 用例要单独说明**：本批 T 编号（见 §7.2 / §7.2.1 / §7.2.2）的 `=== RUN` 期望数只统计本批用例，
  P6 的 `t.Skipf` 用例**不纳入本批计数**，须在报告里单列「已跳过 N 个，未计入」，不许拿全量 `ok` 冒充全绿。

### 7.2 用例清单

**R3 身份 / 事件 schema / 程序集合现场复跑（按章节标题定位，不沿用旧行号）**：

```bash
grep -nE '^func \(r \*Runner\) Run\(' internal/agent/agent.go
grep -nE '^func \(r \*Runner\) run\(' internal/agent/agent.go; echo "lowercase run exit=$?"
grep -nE '^### 3\.5 |^\{ stage, candidate_id, role_id, form_id, verdict, code, reason \}' docs/governance/p2-design.md
sed -n '158,281p' internal/controlplane/programs.go | grep -cE 'ID:[[:space:]]*"[^"]*-demo"'
sed -n '/^func Instances/,/^}/p' internal/adapter/bootstrap/bootstrap.go | grep -c "New("
python3 - <<'PY'
from pathlib import Path
import re, json
p = Path('internal/controlplane/programs.go').read_text()
body = p.split('func builtinPrograms() []programDef {', 1)[1].split('\n}\n', 1)[0]
ids = re.findall(r'\bID:\s*"([^"]+)"', body)
for name in ('starrocks', 'pulsar'):
    s = Path('internal/adapter/' + name + '/programs.go').read_text()
    ids += re.findall(r'\bID:\s*"([^"]+)"', s)
print('program_ids', json.dumps(sorted(ids)), 'total', len(ids), 'unique', len(set(ids)))
PY
```

原始输出：

```text
286:func (r *Runner) Run(goal *optimizer.Goal, actx *adapter.Context) (*optimizer.Report, error) {
lowercase run exit=1
656:### 3.5 拒绝原因到用户
666:{ stage, candidate_id, role_id, form_id, verdict, code, reason }
9
10
program_ids ["cpp-demo", "csharp-demo", "go-demo", "java-demo", "js-demo", "js-serve-demo", "php-demo", "pulsar", "py-demo", "rust-demo", "starrocks"] total 11 unique 11
```

`(*Runner).Run` 是真实符号（`internal/agent/agent.go:286`），**小写 `run` 零命中 exit 1**；T17 一律用接收者限定函数 `(*Runner).Run`，不再写旧口径字面。§3.5 事件是 **7 字段**且含 `form_id`。**11 个程序 / 10 个 Adapter 实例不同源**（`9` demo 字面量 + `2` 领域程序 = 11；`Instances()` 的 `New(` = 10），**不许机械把 10 换成 11**，T4 按 11 个 ID 集合身份断言。

| # | 文件 | 用例 | 钉住什么 |
|---|---|---|---|
| T1 | `adapter/evolution_test.go` | `TestAdmitCandidateTable`（≥18 行） | 判定顺序与 code/reason；**每行断言 reason 带自己触发的数量**（如 `L2`/`L1` 与门条件互相印证），给 M-O 留可红落点（QA P0-7：v2 删了唯一带数字文案示例，见 T28） |
| T2 | 同上 | `TestUndeclaredFallsBackToL1Conservative` + 子用例 `scope_checked` / `branch_stage_undeclared_not_incomplete` | 未声明语义；**子用例 `branch_stage_undeclared_not_incomplete`（R9/R5-5）**：`Declared=false` + `Stage=STAGE_BRANCH`（G1）+ 空 `AdmissionFacts` ⇒ 断言 `verdict != INVALID` 且 `code != "FACTS_INCOMPLETE"`（钉住「G1 不执行 ④」，与 §3.2.2 一致；`M-AL` 让 G1 分支也执行 ④ 时该子用例 `--- FAIL`，防 B1「平台全瘫」原样复发） |
| T3 | 同上 | `TestDeclaredButIncompleteIsInvalid`（5 个残缺维度各一行） | 契约残缺拒绝 |
| T4 | `tests/program_declaration_identity_test.go`（新，**验收层**；Core `controlplane/*_test.go` 只用中性注入数据，**不得**新增 `bootstrap.Programs()` 依赖） | `TestEveryRegisteredProgramDeclaresContract` + 子用例 `id_set_identity` / `five_field_legality` / `legal_facts_pass`（真实 Registry ＋ `bootstrap.Programs()` 集成夹具） | **T4 三合一（R1 §4 Q7 / 实施裁定 1）**：① **ID 集合身份** —— §4 Q7 表的 **11 个 ID 精确齐备、`unique == 11`**，漏一个 / 多一个 / 重复一个都必须红（M-AB）；② **声明合法性** —— 逐程序按规则 4 的五项（`MaxLevel` / `AllowedChangeTypes` / `Scopes` / `VerificationByLevel` / `ApprovalLevel`）**全合法**，不能只钉 `Declared=true`（M-AC）；③ **合法候选能通过准入** —— 每组声明下构造一条合法 `AdmissionFacts` 断言 `PASS`，防止「全判 `DECLARATION_INVALID` 而测试全绿」（M-AD）。`UNVERIFIED` 只描述能力可实现性，**不得**当准入失败或已验证 |
| T5 | 同上 | `TestGetEvolutionContractReturnsCopy` | 深拷贝 |
| T6 | 同上 | `TestRaisingCeilingRequiresApprove` | 放宽需审批 |
| T7 | `controlplane/programs_registry_test.go` | `TestRegistryContractRoundTrip` + **`TestSaveRegistryProgramUpdatesContract`（先插 A、再更新 B、读回必须 B）** | `DoUpdates` 漏字段（N13） |
| T8 | 同上 | `TestGenericProgramUpdateKeepsContract` | 通用 PUT 不许清零 |
| T9 | 同上 | `TestSyncProgramsBackfillsOnlyWhenMissing` | 权威顺序 + 不一致 WARN |
| T10 | `agent/evolution_gate_test.go`（新） | `TestConfigBranchRejectedBeforeModelCall` | G1（F2）零模型调用 |
| T11 | 同上 | `TestSourceBranchRejectedBeforeWorktree`（**必须造出 `len(evals)>0` 前置**） | G1（F5） |
| T12 | 同上 | `TestCandidateRejectedBeforeBudgetReserved` | G2（F2）零预算 |
| T13 | `optimizer/evolution_gate_test.go`（新） | `TestRulePathRejectedBeforeCandidateCreated` + `TestRulePathRejectedBeforeBudget` | **F1** 两个门禁 |
| T14 | `worker/executor_evolution_test.go`（新） | `TestExecutorRejectsBeforeResolvingAdapter`（名沿用） | G3（F3）：worker 复校前已完成 claim ⇒ **不能断言 claim HTTP 为零**；改断言 `internal/worker/executor.go:181` 的 **adapter resolve 为零**（Q5，见 T24） |
| T15 | 同上 | `TestExecutorDetectsTamperedContract/payload_binding_mismatch` / `TestExecutorDerivesKindFromPayload/frozen_facts_not_guessed` | 冻结事实与载荷绑定：M-N 删 `AdmissionFacts` / `PayloadBinding` 摘要或 `FrozenContract` 绑定后，断言 `code == "BINDING_MISMATCH"` / `PayloadHash` 不一致（**不**从 `Configuration` 猜 Kind） |
| T16 | `agent/source_gate_test.go`（新） | `TestSourcePatchRejectedBeforeWrite` | **Q4 如实口径**（「G3（F5）零文件写入」是假话：`internal/agent/agent.go:1459` `CreateSourceWorktree` 在 `ApplyPatch`（`:1549`）之前就已创建 worktree 并复制测试资产；coding-agent 分支（`:1506`）**根本不调 `ApplyPatch`**；容器模式 `:1852` 把 worktree 放进原 WorkDir）：**G1 拒绝 ⇒ 不创建 worktree**；**终校拒绝 ⇒ 允许生成阶段写过隔离副本，但 Build/RunTests/评价次数为零、副本已清理、受保护原工程未被写入**。快照哈希相同只证明无净变化；**不许用 `ApplyPatch==0` 证明门禁有效** |
| T17 | `controlplane/evolution_liveness_test.go`（新） | `TestAdmissionRoleIDIdentitiesAreComplete` + 子用例 `role_identities` / `event_schema_seven_fields`（Q5 改名；§6 未引用 T17 名，允许改） | **身份 = 文件 + 接收者限定函数 + 角色 ID**，按 §5 的 7 行角色表**逐项核对、每角色恰好一次**；真实符号是 **`(*Runner).Run`**（`internal/agent/agent.go:286`，现场 `grep -nE '^func \(r \*Runner\) Run\('` 命中、小写 `run` 零命中 exit 1），不是旧口径的未限定 `Run`。旧口径按 `(文件,函数名)` 去重只剩 4 个身份（同文件 `(*Runner).Run` 挤 3 个、`(*Engine).Run` 挤 2 个），删 `(*Runner).Run` 内两个 G1 调用时 M-A 不红、T17 恒绿 ⇒ 必须加角色 ID 分量。**事件 schema 的前 7 字段与 §3.5 相同** `{stage, candidate_id, role_id, form_id, verdict, code, reason}`（缺 `form_id` 的 6 字段写法作废），**断言取「前 7 字段集合相等」、允许 `counter_value` 作为第 8 列附加列**（§3.5 已写明它是对账用附加列、不属 7 字段 schema；不允许它顶替或删掉任一前 7 字段）；`role_id` **必须作为实参进入真实门禁调用** `admit(roleID, req)` 并随事件落库，**不得是注释或闲置常量**；M-W 删角色 ID 实参 ⇒ T27 / T17 `role_identities` 红，M-AE 删 `form_id` 落库 ⇒ T17 `event_schema_seven_fields` / T22 红。清单从修订后实际边界生成、**数量实测**，恒定断言是「每角色恰好一次」**不是「总数恒定」**；**符号存在不等于行为有效** |
| T18 | 同上 | `TestAdmissionIsDeterministicUnderShuffle`（乱序输入 ⇒ 字节级相同 reason + 相同 Hash） | 确定性规则 1–5 |
| T19 | `web/tests/evolutionAdmission.test.ts` | 四态 + 「未校验/未声明」不得渲染成通过 | 前端不给假通过 |
| T20 | `tests/evolution_matrix_test.go`（新） | `TestOverCeilingRejectedInAllFiveExecutionForms`（**名字沿用 v2，语义按 Q2 修正为「按契约准入拒绝」**） | **Q2 如实口径**：**F1 固定 L1，没有合法的「低于 L1 天花板」夹具**，不得宣称 F1 自然产生超天花板候选；五形态须分别报告「真实支线拒绝 / 完整四查 / 高层事实防御测试」三路证据；**不得用作用域拒绝代证天花板拒绝**；按 `form_id` 集合身份断言（见 7.4） |

### 7.2.1 v3 新增 / 补强用例（Q2 / Q4 / Q5 / QA P0-7，编号 T21–T28）

> §6 已引用的用例名（T1 `TestAdmitCandidateTable`、T2 `TestUndeclaredFallsBackToL1Conservative`、T7、T9
> `TestSyncProgramsBackfillsOnlyWhenMissing`、T10、T13 `TestRulePathRejectedBeforeCandidateCreated`、T15、
> T18、T20 `TestOverCeilingRejectedInAllFiveExecutionForms`）一字未改；下表是 v3 第 4 环新增 / 补强，R3 继续消费。
> 新增用例一律走**生产入口**（§12.2 D 节「已配 LLM ⇒ `(*Runner).Run` / 否则 ⇒ `(*Engine).Run`」的
> if/else 分叉语义定位，不钉行号——行号会漂），断言**副作用没发生**而非返回值。
> **R3 结项状态**：R0 ✅ / R1 ✅ / R2 ✅ / R3 ✅ 已完成（`7446fab`）；T1–T28 全部保留，T29–T37 正式编号见 §7.2.2，
> M-X 起的新增编号见 §7.3「新增变异」表。T 编号、Go 测试身份、子用例、前端用例是不同计数单位（裁定 3），
> 最终清单由 §9（R4）/ §8（R5）消费，**不把 28 锁成返工后的测试数量**。
> R5 订正（2026-12-09）：R4 ✅ 已完成（`77286dc`，14 commit），§9 已由 R4 消费；现处 R5，仅 §8 待 R5 消费（§8 已由 R5 重写为 8 组 PR 表）。

| # | 文件 | 用例 | 钉住什么 |
|---|---|---|---|
| T21 | `tests/admission_role_liveness_test.go`（新，包外） | `TestEachAdmissionRoleHasIndependentFixture` | **每角色独立夹具（Q5）**：正常上游放行后**在该边界**构造违规；生产无法形成的状态明确归类为防御测试，在隔离 `git worktree` 中固定解除上游遮挡，再单独删除被测拒绝效果。**完整实现绿 + 单点变异红，缺一不可**。明确写「**『同一拒绝契约下删任一门禁都红』不成立**」——G1 拒绝会让 G2/G3 永远到不了 |
| T22 | `tests/evolution_liveness_test.go`（新，包外，与 P7b `tests/core_hygiene_test.go` 同层） | `TestFiveFormsPairedFixture` | **QA 成对夹具**：Run A 放行契约 ⇒ 断言该形态**副作用计数 > 0**（正向对照，证明夹具真走到生产路径）；Run B 拒绝契约 ⇒ 同一计数 **== 0**，且事件带 `stage`/`code`/`form_id`。**断言副作用没发生而非返回值**（返回值能被恒 PASS 包装器伪造）。**唯一生产者（B6/R8）**：T22 的夹具在 `t.Fatalf` 之前，把真实 §3.5 事件（含 `role_id` / `form_id` / `stage` / `code`）与 Run A/B 的副作用计数，按 `record_kind`（`event` / `summary`）**追加写** `/tmp/p2-matrix-events.jsonl`；`record_kind="summary"` 的 `side_effect_count` **必须**取自生产路径的 `atomic.Int64` 计数器（副作用处 `Add(1)` 后读入），**不得**由夹具写死常量；判据 9 只用这个文件、不认验收员自造文件 |
| T23 | `tests/evolution_liveness_test.go` | `TestSideEffectIdentityPerForm` | **副作用身份（逐形态）**：F1 `Propose`/`cm.Add`/`ApplyConfiguration` 计数；F2 `CompleteJSON` 调用数；F3 resolver + claim HTTP；F4 `beginAttempt` attempt 计数；F5 `CreateSourceWorktree`/`ApplyPatch` 计数。副作用计数必须**归属被测候选和阶段、排除基线及前置实验** |
| T24 | `worker/executor_evolution_test.go`（补 T14 断言，用例名沿用） | `TestExecutorRejectsBeforeResolvingAdapter` | **G3 的正确断言**：worker 复校前已完成 claim ⇒ **不能**断言 claim HTTP 为零；改断言 `internal/worker/executor.go:181` 的 **adapter resolve 为零**（Q5） |
| T25 | `optimizer/skip_record_test.go`（新） | `TestSkipRecordIdentity` + 子用例 `independent_rejection_observation_matches_skip_record` / `budget_identity` / `all_rejected_no_measurement_message` / `rejection_events_candidate_ids` | **SkipRecord 独立观测对账（§6 #16 / 裁定 4）**：「被拒数」由夹具从门禁返回值 / §3.5 拒绝事件 `candidate_id` 集合**独立观测**，与 `SkipStageAdmission` 的 `SkipRecord` 逐项比对；**禁止**用 `MaxExperiments − 执行数 − 其他 skip` 反解。恒等式 `实测执行数 + 被拒数 + skip 数 == MaxExperiments`（`engine.go:74`）、`SkipsTotal = 被拒数 + Apply/Precheck/Measure 跳过数`、`Σ SkipCounts == SkipsTotal` 仍成立；全批被拒时 `NoMeasurementError` 文案不得回退成「都测过了」。M-Q 删 `SkipRecord` 写入、M-AJ 删 emit 均须直接出 `--- FAIL` |
| T26 | `agent/evolution_gate_test.go`（新，与 T12 同文件） | `TestG2BetweenIsTestedAndMarkTested` + 子用例 `rejected_candidate_not_memoized` / `budget_n_all_rejected_next_legal_candidate_runs` | **G2 落点（§6 #15/#17）**：G2 钉在 `IsTested`（`agent.go:577-580`）之后 / `MarkTested` 之前 / `beginAttempt`（`:585`）之前；被拒候选**不写 memo**、不白耗预算。M-R ⇒ 前一子用例红、M-S ⇒ 后一子用例红 |
| T27 | `controlplane/evolution_liveness_test.go`（与 T17 同文件） | `TestAdmissionRoleIDPresentInEvents` | **删除角色 ID 实参** ⇒ 结构化事件缺 `role_id` ⇒ 断言红（证明 Q5 的「ID 进真实调用 / 事件」不是装饰；对应变异 M-W） |
| T28 | `adapter/evolution_test.go`（补 T1 断言，用例名沿用） | `TestAdmitCandidateTable` | **T1 补断言落点**：reason 文案必须带**自己触发的数量**（如 `L2`/`L1` 与门条件互相印证），供 M-O 变异有可红之处（QA P0-7 指出 v2 把唯一带数字文案示例删了） |

### 7.2.2 R3 正式编号用例（裁定 3：T29+ 给 M-T/M-U/M-V 与可见性、API/CAS/包装入口/旧 worker 落号）

> **裁定 3 计数口径**：T 编号、Go 测试身份（`package` + `TestXxx`）、子用例（`TestXxx/sub`）、前端用例是**不同计数单位**；
> 当前 T1–T28 必须全部覆盖，补编号后本节与 §7.3 是唯一索引，**由 §8（R5）/ §9（R4）消费最终清单**，
> **不把「28」锁成返工后的测试数量**。现场点数命令（含 `-E` / `-n` flag）：
>
> ```bash
> awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u | wc -l
> ```

| # | 文件 | 用例 | 钉住什么 |
|---|---|---|---|
| T29 | `tests/candidate_visibility_test.go`（新，验收层） | `TestFilteredCandidateVisibilityRecord/filtered_ids_and_stage_and_count` | §6 #5 变强：`nonEmptyConfigs` 过滤行为保留，被过滤候选的 `candidate_id` / `stage` / `count` 必须进可查询记录；M-Z 删记录写入（不删过滤）⇒ 该子用例 `--- FAIL`。**不是**门禁拒绝、不冒充 §3.5 的 7 字段结构化拒绝事件 |
| T30 | `tests/candidate_visibility_test.go`（新，验收层） | `TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count` | §6 #19 变强：`enforceCandidateCount` 超量截断行为保留，被截断候选的身份 / 阶段 / 数量必须进可查询记录；M-AA 删记录写入（不删截断）⇒ 该子用例 `--- FAIL` |
| T31 | `optimizer/rollback_test.go`（新） | `TestRollbackKeepsBasePerCandidate` | §6 #18 / M-T：删 `ResetConfiguration`（`engine.go:692`）⇒「上一候选不污染下一候选基座」断言 `--- FAIL`；回滚顺序行为保留，分类仍「不变」 |
| T32 | `agent/candidate_count_test.go`（新） | `TestCandidateCountLowerBoundBackfill/lower_bound_0_candidates` | §6 #19 / M-U：删下限补足分支 ⇒「模型给 0 个候选、低于下限应补足」断言 `--- FAIL` |
| T33 | `agent/candidate_count_test.go`（新） | `TestCandidateCountUpperBoundTruncation/over_budget_truncated` | §6 #19 / M-V：删超量截断 ⇒「超量候选顶穿预算」断言 `--- FAIL` |
| T34 | `controlplane/evolution_handler_test.go`（新） | `TestEvolutionHTTPStatusMatrix` + 子用例 `missing_if_match_428` / `stale_etag_412` / `business_conflict_409` / `raise_without_approve_403` / `candidate_admission_rejected_200` | **API 验收索引**（§5 HTTP 口径 / §9 判据 6/7）：428 / 412 / 409 / 403 各自独立构造，`PASS`→200、`REJECTED`→200、`INVALID`→400；M-AF 删 `If-Match` 前置检查 ⇒ `missing_if_match_428` 红。ETag 由**独立行版本列**生成，契约 `Version` 不参与 CAS。**夹具生成条款（R8/Q7，强制）**：`business_conflict_409` 子用例**必须**在 `t.Fatalf` 前写出 `/tmp/p2-b3-fixture.json`（schema：`{"program_id": string, "row_version": int, "conflict_kind": "BUSINESS_CONFLICT"}`）与 `/tmp/p2-b3-body.json`（真实冲突的契约 PUT body）；路径、schema、写出者写死在子用例内，**不得依赖「有人手工准备」**（否则 §9 判据 6 的 `test -s` 永远失败）。`raise_without_approve_403` 子用例**不导出任何会话**（in-process handler 原理上产不出真实 HTTP 会话），改为 §9 判据 6 内用**无 `ActionApprove`、但有 `create_program` 的 Bearer token**（`$BASE/auth/login` 登录 **`developer`** 账号；`viewer` 连 `create_program` 都没有，会在 RBAC 前置被拒，**不能**用来证明业务层 approve 拒绝）自建真实 403，见该节；**全仓无 cookie 会话（`SetCookie` 0 命中），一律走 `Authorization: Bearer`**。 |
| T35 | `store/registry_cas_test.go`（新） | `TestRegistryCASRowVersion` + 子用例 `concurrent_write_412` / `etag_matches_row_version` / `do_updates_contract_and_version_columns` / `map_struct_roundtrip_precision` | **DB CAS 验收索引**（§5「数据库 CAS 写服务」/ §9 判据 6）：条件 `UPDATE … WHERE id=? AND version=?`、成功后才更新缓存、`RowsAffected==0 ⇒ ErrVersionConflict`；`DoUpdates` 补契约列与行版本列；map↔struct 往返精度。M-AG 改回无条件 upsert ⇒ 前两个子用例红 |
| T36 | `tests/job_spec_wrappers_test.go`（新，验收层） | `TestJobSpecFourWrappers` + 子用例 `agent_candidateJobSpec` / `worker_NewJobSpecWithAdapter` / `RegistryJobSpecSource_BuildJobSpecForRun` / `controlplane_remoteJobSpec` | **4 包装入口 + JobSpec 字段集合身份索引**（§4 Q5 / §5 / §9 判据 8）：4 入口逐个贴 `FrozenContract` / `AdmissionFacts` / `PayloadBinding` 摘要赋值，按**字段名集合身份**断言、不按计数；基础构造 `worker.NewJobSpec`（`job.go:121`）。M-AH 只改 `remoteJobSpec` 一处漏填 `PayloadBinding` ⇒ 对应子用例红 |
| T37 | `worker/claim_version_test.go`（新） | `TestOldWorkerClaimRejected/below_min_worker_version` + `TestOldWorkerClaimRejected/missing_prerecheck_capability` | **旧 worker 阻断验收索引**（§5 / §9 判据 8-B）：claim 时按带版本准入能力 + `min_worker_version` 拒绝，不留人工豁免、不归 §12.2.2 #11 人工确认；标准 `json` 解码运行时夹具。M-AI 删版本检查 ⇒ 两子用例红 |

**M 编号口径说明（R3 结项补，防「38 vs 37」被误判为错账）**：§11.1 的 `37` 口径是
**§7 表格行内正式编号**（`awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' ... | sort -u | wc -l`）。
若改用**全文 token** 口径会得到 **38**：

```bash
grep -oE 'M-[A-Z]+[0-9]*' docs/governance/p2-design.md | sort -u | wc -l   # → 38
BARE_M=$(printf 'M-%s' C)   # R10/A2：变量拼接，命令字面量不再制造新的裸 token（口径说明自指的第四次结构性修法）
awk -v BM="$BARE_M" '/^## §12 /{on=1} /^## §14 /{on=0} on && $0 ~ (BM "([^0-9A-Z]|$)"){print NR": "$0}' docs/governance/p2-design.md   # → 2 行（§12.2 / §13 历史原文）
```

第二条按章节标题定位、只在历史章节内扫描，**不会命中本节说明自身**（`awk` 范围不含 §7）。
多出的 1 个是**历史旧合称**（`M-` 前缀 + 单字母 `C`、无数字后缀；拆分前用过、非现行编号），**只**出现在
§12.2 P1-4 历史评审原文（「处置：拆成 M-C1/M-C2」，引号内为历史引述）与 §13 v1→v2 返工记录 R-2 行（历史引述，同行另带 `M-E`）两处历史证据段，
不在 §7 表格、不构成现行编号、不构成悬空引用（§6 / §8–§11 的 `comm -23` 均零命中）。
两个数字口径不同、均正确，**不许拿 38 去改 37，也不许把历史原文里的旧合称 token 静默删除**。

**R8 订正（2026-12-09，B2 新增 `M-AK` 后现行值）**：以上 `37 / 38` 是 R3 时点快照，**保留为历史证据**。
新增变异 `M-AK`（删「`Declared == false` 跳过 ⑦/⑧」分支，见 §7.3 新增变异表、挂 §6 第 3 行）后，
现行 **§7 表格行内正式编号 = `38`**、**全文 token = `39`**（多出的仍是那 1 个历史旧合称）。
现场复跑（与上方 R3 命令同一口径，仅数值更新）：

```bash
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u | wc -l   # → 38
grep -oE 'M-[A-Z]+[0-9]*' docs/governance/p2-design.md | sort -u | wc -l   # → 39
BARE_M=$(printf 'M-%s' C); awk -v BM="$BARE_M" '/^## §12 /{on=1} /^## §14 /{on=0} on && $0 ~ (BM "([^0-9A-Z]|$)"){print NR": "$0}' docs/governance/p2-design.md   # → 2 行（§12.2 / §13，历史旧合称仍为 1 个）
```

现行结论：形式编号 **38** / 全文 token **39**，差值仍为 1（历史旧合称）；**不许拿 39 去改 38**，
也不许把历史原文里的旧合称 token 静默删除。§11.1 与 §9.0 已按 `38 / 39` 现场重跑更新。

**R9 订正（2026-12-09，R9 新增 `M-AL` 后现行值）**：以上 `38 / 39` 是 R8 时点快照，**保留为历史证据**。
新增变异 `M-AL`（G1 分支也执行 ④ 事实完整性，见 §7.3 新增变异表、挂 §6 第 3 行）后，
现行 **§7 表格行内正式编号 = `39`**、**全文 token = `40`**（多出的仍是那 1 个历史旧合称）。现场复跑（与上方 R8 命令同一口径，仅数值更新）：

```bash
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u | wc -l   # → 39
grep -oE 'M-[A-Z]+[0-9]*' docs/governance/p2-design.md | sort -u | wc -l   # → 40
BARE_M=$(printf 'M-%s' C); awk -v BM="$BARE_M" '/^## §12 /{on=1} /^## §14 /{on=0} on && $0 ~ (BM "([^0-9A-Z]|$)"){print NR": "$0}' docs/governance/p2-design.md   # → 2 行（§12.2 / §13，历史旧合称仍为 1 个）
```

现行结论（R9）：形式编号 **39** / 全文 token **40**，差值仍为 1（历史旧合称）；**不许拿 40 去改 39**，
也不许把历史原文里的旧合称 token 静默删除。§11.1 与 §9.0 已按 `39 / 40` 现场重跑更新。

**事件字段集合全文守卫（B5 / R8，必须现场复跑并贴原样输出）**：

```bash
grep -cE '\{stage, candidate_id, verdict, code, reason, role_id\}' docs/governance/p2-design.md            # → 0（缺 form_id 的 6 字段写法必须绝迹）
grep -cE '\{stage, candidate_id, role_id, form_id, verdict, code, reason\}' docs/governance/p2-design.md  # → ≥1（7 字段为唯一口径）
grep -c 'stage, candidate_id' docs/governance/p2-design.md                                                  # 全部事件 schema 提及行数
```

原始输出（R8 现场复跑）：

```text
0
4
11
```

即：**6 字段写法 `0` 命中**、**7 字段写法 `4` 处**（§3.4.1 / §3.5 / §5「门禁挂点」/ T17），
其余**7 处**提及是 §3.5 代码块、§7.2 的现场复跑命令与原始输出快照、§9.1 判据 9 的 `psql` 直查列清单、§11 的对账行
（R8 时点为 `7`；R9–R11 陆续加入上述引用后现行为 `11`，**本条命令现场重跑即为真值，不再沿用 R8 的 7**）。
§5 的「逐文件改动清单」是实现者第一读物，6 字段残留会让 T17 `event_schema_seven_fields` / M-AE 恒红
（R6-B5 同族问题第 4 次复发，本守卫钉死；**按 `0 / 4` 两条判红，第 3 条只是提及计数、不作为通过条件**）。

**统一测试索引映射（R4 / R5 消费，不凭名字存在认定覆盖）**：T4 → 11 程序 ID / 五项声明 / 合法候选 PASS；T17/T27/T22 → 7 字段事件与角色 / 形态身份；T25/T26 → SkipRecord 独立观测、memo、预算；T29/T30 → 过滤 / 截断可见性；T31–T33 → dirty rollback / 下限补足 / 超量截断；**T34 → API**、**T35 → DB CAS / map↔struct**、**T36 → 4 包装入口 + JobSpec 字段集合身份**、**T37 → 旧 worker 阻断**。每项都有指定 M 编号与 `--- FAIL` 断言；`./tests` 验收层用例与 Core 包内用例按 `package + TestXxx/sub` 身份分别计数，**不把 T 编号数当 Go 测试身份数**（裁定 3）。

### 7.3 变异清单（每条先 `go build` 确认变异体编译通过）

> **R13/R8：39 条变异都补了「文件路径 + 锚点字面量」两列（第 9 轮架构师 D2 / QA P3-11 的**施工级阻塞**）**。
> 第 9 轮实测：§7.3 共 **39** 条 M 行，其中只有 **17** 条写了 `internal/**.go` 路径，**22 条**只有语义描述
> （原文如「M-A 删 G1（agent 配置支线，只删这一处）」「M-C1 删 G1（Engine 规则路径，只删这一处）」——无文件名/行号/锚点串）
> ⇒ 39 个 `scripts/mut/*.sh` 里至少 22 个**写不出来**，这是下一轮必然报的施工级阻塞，本轮一并解决。
> R13 给全部 **39** 条补齐两列（现场复跑 39/39 命中 `internal/**.go`，见本节末「R13/R8 锚点实测」）。
> **锚点唯一性的唯一裁判是施加那一刻**：`scripts/mut/<M>.sh` 必须在**施工后的树**上断言 `MUT_ANCHOR_COUNT == 1`（恰好命中一次）。
> 括号里的 `既有·今日 1` / `新增·今日 0→施工后 1` 是 R13 现场 `grep -c` 的**地板检查**：既有代码锚点今天必须 =1（防撞重复）；
> **P2 新增**锚点今天必须 =0（证明它不是既有同名代码、不会被误命中），施工后必须变 1。
> 理由：**P2 尚未施工**（`internal/adapter/evolution.go` / `evolution_handler.go` 今天不存在，
> `git grep -n 'admit(' -- 'internal/**/*.go' ':!*_test.go'` 零命中），任何「P2 新增」锚点都不可能今天就 =1 —— 这是预期，不是缺陷。

| 变异 | 期望变红 | 文件路径 | 锚点字面量（`grep -c` 必须 == 1） | 类别（`delete` = 纯删行、`git diff --numstat` 新增行必须 == 0；`modify` = 改行） |
|---|---|---|---|---|
| M-A 删 G1（agent 配置支线，只删这一处） | T10 **D[m]（P2 必红）**：`./internal/agent/TestConfigBranchRejectedBeforeModelCall`、`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F2`、`./tests/TestSideEffectIdentityPerForm/F2`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`admit("G1-config-branch", req)`（整块删除该 if 准入块；新增·今日 0→施工后 1） | `delete` |
| M-B 删 **G2（agent `:574`）**（只删这一处） | T12 + §6 第 8 行对应形态 Run B 副作用计数；**按 Q2 / §6 第 10 行如实口径改写**：v2「v1 的 M-B 指向一条构造不出超天花板候选的用例」表述作废——**F1 固定 L1、没有合法的「低于 L1 天花板」夹具**，不得宣称 F1 能造超天花板候选；本变异破的是「按契约准入拒绝」的副作用计数（T20/T22），不是天花板 **D[m]（P2 必红）**：`./internal/agent/TestCandidateRejectedBeforeBudgetReserved`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized`、`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./internal/optimizer/TestSkipRecordIdentity/all_rejected_no_measurement_message`、`./internal/optimizer/TestSkipRecordIdentity/budget_identity`、`./internal/optimizer/TestSkipRecordIdentity/independent_rejection_observation_matches_skip_record`、`./internal/optimizer/TestSkipRecordIdentity/rejection_events_candidate_ids`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F2`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F4`、`./tests/TestSideEffectIdentityPerForm/F4`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`admit("G2-candidate-loop", req)`（整块删除；新增·今日 0→施工后 1） | `delete` |
| M-C1 删 G1（Engine 规则路径，**只删这一处**） | T13 `TestRulePathRejectedBeforeCandidateCreated`（QA P1-4：v2 把 G1/G2 合成一次删，「只删 G2」不红，故拆两条） **D[m]（P2 必红）**：`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./internal/optimizer/TestRulePathRejectedBeforeCandidateCreated`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F1/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F1`、`./tests/TestSideEffectIdentityPerForm/F1`<br>**C[m]（显式连带）**：— | `internal/optimizer/engine.go` | 锚点：`admit("G1-engine-pregen", req)`（整块删除；新增·今日 0→施工后 1） | `delete` |
| M-C2 删 G2（Engine 规则路径，**只删这一处**） | T13 `TestRulePathRejectedBeforeBudget` **D[m]（P2 必红）**：`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./internal/optimizer/TestRulePathRejectedBeforeBudget`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F1`<br>**C[m]（显式连带）**：— | `internal/optimizer/engine.go` | 锚点：`admit("G2-engine-loop", req)`（整块删除；新增·今日 0→施工后 1） | `delete` |
| M-D 删 G3（executor，只删这一处） | T14 **D[m]（P2 必红）**：`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/event_schema_seven_fields`、`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./internal/controlplane/TestAdmissionRoleIDPresentInEvents`、`./internal/worker/TestExecutorDerivesKindFromPayload/frozen_facts_not_guessed`、`./internal/worker/TestExecutorDetectsTamperedContract/payload_binding_mismatch`、`./internal/worker/TestExecutorRejectsBeforeResolvingAdapter`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F3/RunA`、`./tests/TestFiveFormsPairedFixture/F3/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F3`、`./tests/TestSideEffectIdentityPerForm/F3`<br>**C[m]（显式连带）**：— | `internal/worker/executor.go` | 锚点：`admit("G3-worker-boundary", req)`（整块删除；新增·今日 0→施工后 1） | `delete` |
| M-E **先在隔离 `git worktree` 固定解除上游 G1 遮挡**，再**单独删** `G3-source-final` 的实际拒绝效果（QA P0-7：不先绕过 G1 就删 G3 无可观测效果；coding-agent 分支本就不调 `ApplyPatch`） | T16 的「Build/RunTests/评价次数为零」断言红（不许用 `ApplyPatch==0` 当证据） **D[m]（P2 必红）**：`./internal/agent/TestSourcePatchRejectedBeforeWrite`、`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F5`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`admit("G3-source-final", req)`（整块删除；新增·今日 0→施工后 1） | `delete` |
| M-F 比较方向 `LE`→`GE` | T1 中 `LEVEL_ABOVE_CEILING` 全行；**加注**：`LEVEL_ABOVE_CEILING` 是 **T1 表驱动纯函数防御测试**（可手搓 L2 契约 + L3 候选），**不是 F1 生产可达**；**不许拿它证明 F1 天花板判据** **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/binding_contract_hash_mismatch`、`./internal/adapter/TestAdmitCandidateTable/binding_facts_hash_mismatch`、`./internal/adapter/TestAdmitCandidateTable/binding_writes_mismatch`、`./internal/adapter/TestAdmitCandidateTable/forbidden_param`、`./internal/adapter/TestAdmitCandidateTable/forbidden_path_prefix`、`./internal/adapter/TestAdmitCandidateTable/g1_above_ceiling`、`./internal/adapter/TestAdmitCandidateTable/g1_branch_empty_facts_pass`、`./internal/adapter/TestAdmitCandidateTable/kind_not_allowed`、`./internal/adapter/TestAdmitCandidateTable/level_above_ceiling`、`./internal/adapter/TestAdmitCandidateTable/pass_g2`、`./internal/adapter/TestAdmitCandidateTable/pass_g3`、`./internal/adapter/TestAdmitCandidateTable/scope_not_allowed`、`./internal/adapter/TestAdmitCandidateTable/undeclared_scope_skip`、`./internal/adapter/TestUndeclaredFallsBackToL1Conservative/level_above_l1_rejected`、`./internal/adapter/TestUndeclaredFallsBackToL1Conservative/scope_checked`、`./internal/agent/TestCandidateCountLowerBoundBackfill/lower_bound_0_candidates`、`./internal/agent/TestCandidateCountUpperBoundTruncation/over_budget_truncated`、`./internal/agent/TestCandidateRejectedBeforeBudgetReserved`、`./internal/agent/TestConfigBranchRejectedBeforeModelCall`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized`、`./internal/agent/TestSourceBranchRejectedBeforeWorktree`、`./internal/agent/TestSourcePatchRejectedBeforeWrite`、`./internal/controlplane/TestCandidateAdmissionFrozenBinding`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200`、`./internal/optimizer/TestRollbackKeepsBasePerCandidate`、`./internal/optimizer/TestRulePathRejectedBeforeBudget`、`./internal/optimizer/TestRulePathRejectedBeforeCandidateCreated`、`./internal/optimizer/TestSkipRecordIdentity/all_rejected_no_measurement_message`、`./internal/optimizer/TestSkipRecordIdentity/budget_identity`、`./internal/optimizer/TestSkipRecordIdentity/independent_rejection_observation_matches_skip_record`、`./internal/optimizer/TestSkipRecordIdentity/rejection_events_candidate_ids`、`./internal/worker/TestExecutorDerivesKindFromPayload/frozen_facts_not_guessed`、`./internal/worker/TestExecutorDetectsTamperedContract/payload_binding_mismatch`、`./internal/worker/TestExecutorRejectsBeforeResolvingAdapter`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestEveryRegisteredProgramDeclaresContract/legal_facts_pass`、`./tests/TestFilteredCandidateVisibilityRecord/filtered_ids_and_stage_and_count`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F1/RunB`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/F3/RunA`、`./tests/TestFiveFormsPairedFixture/F3/RunB`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestFiveFormsPairedFixture/F5/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestJobSpecFourWrappers`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F1`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F2`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F3`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F4`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F5`、`./tests/TestSideEffectIdentityPerForm/F1`、`./tests/TestSideEffectIdentityPerForm/F2`、`./tests/TestSideEffectIdentityPerForm/F3`、`./tests/TestSideEffectIdentityPerForm/F4`、`./tests/TestSideEffectIdentityPerForm/F5`、`./tests/TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count`、`./internal/adapter/TestAdmissionIsDeterministicUnderShuffle/target_kind_rules`<br>**C[m]（显式连带）**：`?/TestAgentRunFullLoop`、`?/TestAllInvalidCandidatesStillProduceReport`、`?/TestApplyWarningsReachTheEventStream`、`?/TestBudgetCannotBeConsumedWarns`、`?/TestCandidateApplyFailureIsReportedAndRetryable`、`?/TestCandidateFloorIsCappedByRemainingBudget`、`?/TestDispatchIntegrationFailover`、`?/TestDispatchIntegrationTwoWorkers`、`?/TestEngineAbortsOnRollbackFailure`、`?/TestEngineEmitsApplyFailedEvent`、`?/TestEngineMeasureSkipWithoutCodeIsUnclassified`、`?/TestEngineOnceModeUnchanged/显式指定_once`、`?/TestEngineOnceModeUnchanged/自动判定为_once`、`?/TestEngineRecordsMeasureSkipCause`、`?/TestEngineRecordsSkipsEndToEnd`、`?/TestEngineRunFailsWhenSearcherProposesNothing`、`?/TestEngineServeAdvisoriesAreEmitted`、`?/TestEngineServeBaselineUsesSameMetricSet`、`?/TestEngineServeCorrectnessFailureIsScored`、`?/TestEngineServeInfraErrorSkipsCandidateOnly`、`?/TestEngineServeInsufficientWindowsSkipsCandidateOnly`、`?/TestEngineServeModeRoutesCandidatesToServeRunner`、`?/TestEngineServeModeTakesPrecedenceOverDistributed`、`?/TestEngineServeModeWithoutRunnerFallsBackToOnce`、`?/TestEngineServeSpecLiftsWorkloadAndEnv`、`?/TestExcessCandidatesAreTruncated`、`?/TestExcessHypothesesAreTruncated`、`?/TestExecuteFailsWhenApplyResultIsFailedAndNamesParameter`、`?/TestGenerationLimitSummaryIsEmitted`、`?/TestHypothesisPromptUsesConfiguredLimits`、`?/TestInfraFailureExitsCarryNoFacts`、`?/TestInjectionCheckIsNoOpWithoutSelfReport`、`?/TestInjectionGapSkipsCandidateInsteadOfMeasuringBaseline`、`?/TestLazyCandidatesAreFilledToFloorWithEvent`、`?/TestLazyHypothesesAreRetriedOnceThenReported`、`?/TestMeasureFailureIsRecordedAsMeasureStageSkip`、`?/TestNothingMeasuredAbortsInAgentPath`、`?/TestNothingMeasuredAbortsInsteadOfEmptyReport`、`?/TestNothingMeasuredMessageCarriesCauseBreakdownAndFirstReason`、`?/TestNothingMeasuredSharedWordingWithEngine`、`?/TestOutOfRangeValueIsSkippedAndNeverMeasured`、`?/TestPartialSkipsStillProduceReport`、`?/TestPrescreenFreezesActualWritesAndScopes`、`?/TestRemoteApplyRejectionCarriesItsCause`、`?/TestRemoteWarmupDefectSurvivesAsCandidateDefect`、`?/TestRollbackFailureAbortsRun`、`?/TestRollbackFailureDuringApplyFailureAlsoAborts`、`?/TestRunAcceptsResumeWhenConfigUnchanged`、`?/TestRunIterationFiltersDockerArtifacts`、`?/TestRunIterationPersistsReplayNotices`、`?/TestRunIterationSearchAlgorithmReplayPromote`、`?/TestRunIterationSurfacesReplayNotices`、`?/TestRunKeepsRollbackSemanticsAtTaskEnd`、`?/TestRunSourceOptimizationAcceptsUntamperedAgentPatch`、`?/TestRunSourceOptimizationOnceModeKeepsSelfMeasurement`、`?/TestRunSourceOptimizationThreadsBaselineDistribution`、`?/TestRunSourceOptimizationUsesServeEvaluationInServeMode`、`?/TestRunThreadsMetricPracticalEffectsIntoEvaluation/声明_200%_时同一份数据不判退化`、`?/TestRunThreadsMetricPracticalEffectsIntoEvaluation/对照：未声明阈值时_100%_的显著退化判_REGRESSION`、`?/TestSetRoundsControlsIterationCount/rounds=1_只迭代一轮`、`?/TestSetRoundsControlsIterationCount/rounds=2_迭代两轮`、`?/TestSkipSummaryLineReadsLikeTheDesignExample`、`?/TestUnverifiedRollbackYieldsCandidateQualification`、`./tests/TestP4EndToEndOptimization`、`./tests/TestP5KnowledgeExtraction`| `internal/adapter/evolution.go` | 锚点：`"LEVEL_ABOVE_CEILING"`（⑤ 的比较方向 `>` 改 `<=`；新增·今日 0→施工后 1） | `modify` |
| M-G 返回内部切片（不拷贝） | T5 **D[m]（P2 必红）**：`./tests/TestGetEvolutionContractReturnsCopy`<br>**C[m]（显式连带）**：— | `internal/controlplane/programs.go` | 锚点：`func (r *Registry) GetEvolutionContract(`（函数体改成直接返回内部契约、不 `Clone()`；新增·今日 0→施工后 1） | `modify` |
| M-H 未声明改回「不限」 | T2 **D[m]（P2 必红）**：`./internal/adapter/TestUndeclaredFallsBackToL1Conservative/level_above_l1_rejected`、`./internal/worker/TestExecutorDerivesKindFromPayload/frozen_facts_not_guessed`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F1`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F2`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F4`<br>**C[m]（显式连带）**：`?/TestCheckpointPreservesTaskContract` | `internal/adapter/evolution.go` | 锚点：`func ConservativeDefaultContract(`（未声明分支改成返回「不限」契约；新增·今日 0→施工后 1） | `modify` |
| M-I 契约残缺改放行 | T3 **D[m]（P2 必红）**：`./internal/adapter/TestDeclaredButIncompleteIsInvalid/allowed_empty`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/allowed_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/approval_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/forbidden_kind_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/maxlevel_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/scopes_empty`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/scopes_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/verification_missing_maxlevel`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`"DECLARATION_INVALID"`（删契约自校验分支 ⇒ 残缺放行；新增·今日 0→施工后 1） | `delete` |
| M-J 删「放宽需 approve」 | T6 **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPStatusMatrix/raise_without_approve_403`、`./internal/controlplane/TestGenericProgramUpdateContractPreconditions`、`./tests/TestRaisingCeilingRequiresApprove`<br>**C[m]（显式连带）**：— | `internal/controlplane/evolution_handler.go` | 锚点：`ActionApprove`（删「放宽需 approve」检查分支；新增·今日 0→施工后 1） | `delete` |
| M-K `DoUpdates` 去掉 `evolution_contract` 列 | T7 第二段（更新后读回）—— **只做「插入读回」抓不到** **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPRowVersion/concurrent_write_412`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/raise_without_approve_403`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/stale_etag_412`、`./internal/controlplane/TestGenericProgramUpdateContractPreconditions`、`./internal/controlplane/TestGenericProgramUpdateKeepsContract`、`./internal/controlplane/TestSaveRegistryProgramUpdatesContract`、`./internal/controlplane/TestSyncProgramsBackfillsOnlyWhenMissing`、`./internal/store/TestRegistryCASRowVersion/do_updates_contract_and_version_columns`、`./internal/store/TestRegistryCASRowVersion/etag_matches_row_version`、`./internal/store/TestRegistryCASRowVersion/map_struct_roundtrip_precision`、`./tests/TestRaisingCeilingRequiresApprove`<br>**C[m]（显式连带）**：— | `internal/store/repository.go` | 锚点：`"evolution_contract"`（从 `SaveRegistryProgram` 的 `DoUpdates` 列清单删该列；新增·今日 0→施工后 1） | `modify` |
| M-L 通用 PUT 清零契约 | T8 **D[m]（P2 必红）**：`./internal/controlplane/TestGenericProgramUpdateKeepsContract`<br>**C[m]（显式连带）**：— | `internal/controlplane/program_handler.go` | 锚点：`func (h *ProgramHandler) Update(`（通用 PUT 零构造 `programDef` ⇒ 契约被静默清零；既有·今日 1） | `modify` |
| M-M SyncPrograms 改成覆盖 DB | T9 **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPRowVersion/concurrent_write_412`、`./internal/controlplane/TestSyncProgramsBackfillsOnlyWhenMissing`<br>**C[m]（显式连带）**：— | `internal/controlplane/program_handler.go` | 锚点：`func SyncPrograms(reg *Registry, repo *store.Repository) error {`（改成无条件覆盖 DB；既有·今日 1） | `modify` |
| M-N 单点删掉 `JobSpec` 携带的冻结事实（`AdmissionFacts` / `PayloadBinding` 摘要）或 `FrozenContract` 绑定；**可编译落点** = `internal/worker/job.go` 的结构体字段与 `internal/worker/executor.go` 复校读取处同删，保留函数签名，`go build ./...` 通过（原 v2 幽灵字段引用已删：`git grep -n ChangeKind -- internal/worker/job.go` 零命中 exit 1；不得从 `Configuration` 猜 Kind） | T15 `TestExecutorDetectsTamperedContract/payload_binding_mismatch` 的 `code == "BINDING_MISMATCH"` 断言红、`TestExecutorDerivesKindFromPayload/frozen_facts_not_guessed` 红 **D[m]（P2 必红）**：`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/F3/RunA`、`./tests/TestFiveFormsPairedFixture/F3/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestJobSpecFourWrappers/RegistryJobSpecSource_BuildJobSpecForRun`、`./tests/TestJobSpecFourWrappers/agent_candidateJobSpec`、`./tests/TestJobSpecFourWrappers/controlplane_remoteJobSpec`、`./tests/TestJobSpecFourWrappers/json_roundtrip`、`./tests/TestJobSpecFourWrappers/worker_NewJobSpecWithAdapter`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F3`、`./tests/TestSideEffectIdentityPerForm/F2`、`./tests/TestSideEffectIdentityPerForm/F3`<br>**C[m]（显式连带）**：— | `internal/worker/job.go` + `internal/worker/executor.go` | 锚点：`AdmissionFacts`（结构体字段与复校读取处同删；`FrozenContract` / `PayloadBinding` 同法；新增·今日 0→施工后 1） | `delete` |
| M-O reason 去掉数字 | T1 中「reason 含触发数量」的断言红（T28 / T1 已补该断言；QA P0-7 指出 v2 删了唯一带数字文案示例，本变异原无可红落点） **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/level_above_ceiling`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`超过天花板`（该 reason 文案里删掉两个层级值实参；新增·今日 0→施工后 1） | `modify` |
| M-P 判定前不做集合排序 | T18 **D[m]（P2 必红）**：`./internal/adapter/TestAdmissionIsDeterministicUnderShuffle`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`normalizeAdmissionSets(req)`（删判定前那一处排序/去重调用；新增·今日 0→施工后 1） | `delete` |

**新增变异（对应 §6 补列 5 行 + Q5 角色 ID，均一处一变异）**：

| 变异 | 期望变红 | 文件路径 | 锚点字面量（`grep -c` 必须 == 1） | 类别（`delete` = 纯删行、`git diff --numstat` 新增行必须 == 0；`modify` = 改行） |
|---|---|---|---|---|
| M-Q 删 `SkipRecord{Cause, Stage: SkipStageAdmission}` 写入（只删这一处；保留函数签名 ⇒ 变异体 `go build ./...` 通过） | T25 `independent_rejection_observation_matches_skip_record` / `budget_identity` / `all_rejected_no_measurement_message` 三条子用例 `--- FAIL`（§6 #16；被拒数来自独立观测，不许恒等式反解） **D[m]（P2 必红）**：`./internal/agent/TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs`、`./internal/optimizer/TestSkipRecordIdentity/all_rejected_no_measurement_message`、`./internal/optimizer/TestSkipRecordIdentity/budget_identity`、`./internal/optimizer/TestSkipRecordIdentity/independent_rejection_observation_matches_skip_record`、`./internal/optimizer/TestSkipRecordIdentity/rejection_events_candidate_ids`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`Stage: SkipStageAdmission`（只删这一处 `SkipRecord` 写入、保留签名；新增·今日 0→施工后 1） | `delete` |
| M-R 把 G2 移到 `MarkTested` 之后（**只挪这一处**；变异体 `go build ./...` 通过） | T26 `TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized` 的「同一候选第二次仍应被重新评估」`--- FAIL`（§6 #15） **D[m]（P2 必红）**：`./internal/agent/TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`MarkTested(`（把 G2 准入块挪到该调用之后；既有·今日 1） | `modify` |
| M-S 把 G2 挪到 `attemptID := gate.beginAttempt(key)` 之后（**只挪这一处**；变异体 `go build ./...` 通过） | T26 `TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs` 的「第 N+1 个合法候选仍能测」`--- FAIL`（§6 #17） **D[m]（P2 必红）**：`./internal/agent/TestCandidateRejectedBeforeBudgetReserved`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestSideEffectIdentityPerForm/F4`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`attemptID := gate.beginAttempt(key)`（把 G2 准入块挪到该行之后；既有·今日 1） | `modify` |
| M-T 删 `ResetConfiguration`（`engine.go:692`，只删这一处；**可编译落点** = `internal/optimizer/engine.go` 候选循环内移除该调用、保留 `cm.Add` 与函数签名，`go build ./...` 通过） | T31 `TestRollbackKeepsBasePerCandidate` 的「上一候选不污染下一候选基座」断言 `--- FAIL`（§6 #18） **D[m]（P2 必红）**：`./internal/optimizer/TestRollbackKeepsBasePerCandidate`<br>**C[m]（显式连带）**：— | `internal/optimizer/engine.go` | 锚点：`adapter.ResetConfiguration(actx, baselineConfig)`（删该调用、保留函数签名；既有·今日 1） | `delete` |
| M-U 删 `enforceCandidateCount` **下限补足**分支（只删这一处；**可编译落点** = `internal/agent/agent.go:1286-1312` 只移除补足分支、保留函数返回，`go build ./...` 通过） | T32 `TestCandidateCountLowerBoundBackfill/lower_bound_0_candidates` 的「低于下限应补足」断言 `--- FAIL`（§6 #19） **D[m]（P2 必红）**：`./internal/agent/TestCandidateCountLowerBoundBackfill/lower_bound_0_candidates`<br>**C[m]（显式连带）**：`?/TestCandidateFloorIsCappedByRemainingBudget`、`?/TestLazyCandidatesAreFilledToFloorWithEvent` | `internal/agent/agent.go` | 锚点：`floor := lim.CandidateFloor(n)`（删下限补足分支、保留返回；既有·今日 1） | `delete` |
| M-V 删 `enforceCandidateCount` **超量截断**（只删这一处，与 M-U 拆两处；**可编译落点** = `internal/agent/agent.go:1286-1312` 只移除截断分支、保留函数返回，`go build ./...` 通过） | T33 `TestCandidateCountUpperBoundTruncation/over_budget_truncated` 的「超量候选不顶穿预算」断言 `--- FAIL`（§6 #19） **D[m]（P2 必红）**：`./internal/agent/TestCandidateCountUpperBoundTruncation/over_budget_truncated`、`./tests/TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count`<br>**C[m]（显式连带）**：`?/TestExcessCandidatesAreTruncated` | `internal/agent/agent.go` | 锚点：`if len(cfgs) > n {`（删超量截断分支、保留返回；既有·今日 1） | `delete` |
| M-W 删**角色 ID 实参**（只删这一处） | T27 结构化事件缺 `role_id` 红（Q5：ID 进真实调用 / 事件不是装饰） **D[m]（P2 必红）**：`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/event_schema_seven_fields`、`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./internal/controlplane/TestAdmissionRoleIDPresentInEvents`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F1/RunB`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/F3/RunA`、`./tests/TestFiveFormsPairedFixture/F3/RunB`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestFiveFormsPairedFixture/F5/RunB`<br>**C[m]（显式连带）**：— | `internal/controlplane/admission_event.go` | 锚点：`RoleID:`（删事件构造里的 role_id 实参，`emitAdmissionEvent` 形参保留；新增·今日 0→施工后 1） | `delete` |
| M-X 删判定 ⑦ `TouchedScopes ⊆ Scopes` 的单点检查（**可编译落点**：`internal/adapter/evolution.go` 判定 ⑦ 分支直接放行，保留函数签名；只删这一处） | T1 `TestAdmitCandidateTable/SCOPE_NOT_ALLOWED` 的 `code == "SCOPE_NOT_ALLOWED"`（**只此一条**；T2 不列入——`Declared=false` 时按 §3.3.2 #2 跳过 ⑦，删 ⑦ 不会使 T2 红，旧写法不可达）（§6 row3） **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/scope_not_allowed`、`./internal/agent/TestCandidateRejectedBeforeBudgetReserved`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized`、`./internal/optimizer/TestSkipRecordIdentity/all_rejected_no_measurement_message`、`./internal/optimizer/TestSkipRecordIdentity/budget_identity`、`./internal/optimizer/TestSkipRecordIdentity/independent_rejection_observation_matches_skip_record`、`./internal/optimizer/TestSkipRecordIdentity/rejection_events_candidate_ids`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F1`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F2`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F4`、`./tests/TestSideEffectIdentityPerForm/F4`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`"SCOPE_NOT_ALLOWED"`（⑦ 分支直接放行、保留签名；新增·今日 0→施工后 1） | `delete` |
| M-AK 删「`Declared == false` 时跳过 ⑦/⑧」的分支（**可编译落点**：`internal/adapter/evolution.go` 内未声明分支改为照常执行 ⑦/⑧，保留函数签名与调用参数；只删这一处，变异体 `go build ./...` 通过） | T2 `TestUndeclaredFallsBackToL1Conservative/scope_checked` 由「PASS」变 `--- FAIL`（未声明候选被 `SCOPE_NOT_ALLOWED` 误拒）；钉住「未声明保守语义」，与 M-X「已声明时 ⑦ 有效」互为两面（§6 row3 / §3.3.2 #2） **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/undeclared_scope_skip`、`./internal/adapter/TestUndeclaredFallsBackToL1Conservative/scope_checked`、`./internal/agent/TestCandidateCountLowerBoundBackfill/lower_bound_0_candidates`、`./internal/agent/TestCandidateCountUpperBoundTruncation/over_budget_truncated`、`./internal/optimizer/TestRollbackKeepsBasePerCandidate`、`./internal/worker/TestExecutorDetectsTamperedContract/payload_binding_mismatch`、`./internal/worker/TestExecutorRejectsBeforeResolvingAdapter`<br>**C[m]（显式连带）**：`?/TestAgentRunFullLoop`、`?/TestAllInvalidCandidatesStillProduceReport`、`?/TestApplyWarningsReachTheEventStream`、`?/TestBudgetCannotBeConsumedWarns`、`?/TestCandidateApplyFailureIsReportedAndRetryable`、`?/TestCandidateFloorIsCappedByRemainingBudget`、`?/TestDispatchIntegrationFailover`、`?/TestDispatchIntegrationTwoWorkers`、`?/TestEngineAbortsOnRollbackFailure`、`?/TestEngineEmitsApplyFailedEvent`、`?/TestEngineMeasureSkipWithoutCodeIsUnclassified`、`?/TestEngineOnceModeUnchanged/显式指定_once`、`?/TestEngineOnceModeUnchanged/自动判定为_once`、`?/TestEngineRecordsMeasureSkipCause`、`?/TestEngineRecordsSkipsEndToEnd`、`?/TestEngineServeAdvisoriesAreEmitted`、`?/TestEngineServeBaselineUsesSameMetricSet`、`?/TestEngineServeCorrectnessFailureIsScored`、`?/TestEngineServeInfraErrorSkipsCandidateOnly`、`?/TestEngineServeInsufficientWindowsSkipsCandidateOnly`、`?/TestEngineServeModeRoutesCandidatesToServeRunner`、`?/TestEngineServeModeTakesPrecedenceOverDistributed`、`?/TestEngineServeModeWithoutRunnerFallsBackToOnce`、`?/TestEngineServeSpecLiftsWorkloadAndEnv`、`?/TestExcessCandidatesAreTruncated`、`?/TestExcessHypothesesAreTruncated`、`?/TestExecuteFailsWhenApplyResultIsFailedAndNamesParameter`、`?/TestGenerationLimitSummaryIsEmitted`、`?/TestHypothesisPromptUsesConfiguredLimits`、`?/TestInfraFailureExitsCarryNoFacts`、`?/TestInjectionCheckIsNoOpWithoutSelfReport`、`?/TestInjectionGapSkipsCandidateInsteadOfMeasuringBaseline`、`?/TestLazyCandidatesAreFilledToFloorWithEvent`、`?/TestLazyHypothesesAreRetriedOnceThenReported`、`?/TestMeasureFailureIsRecordedAsMeasureStageSkip`、`?/TestNothingMeasuredAbortsInAgentPath`、`?/TestNothingMeasuredAbortsInsteadOfEmptyReport`、`?/TestNothingMeasuredMessageCarriesCauseBreakdownAndFirstReason`、`?/TestNothingMeasuredSharedWordingWithEngine`、`?/TestOutOfRangeValueIsSkippedAndNeverMeasured`、`?/TestPartialSkipsStillProduceReport`、`?/TestPrescreenFreezesActualWritesAndScopes`、`?/TestRemoteApplyRejectionCarriesItsCause`、`?/TestRemoteWarmupDefectSurvivesAsCandidateDefect`、`?/TestRollbackFailureAbortsRun`、`?/TestRollbackFailureDuringApplyFailureAlsoAborts`、`?/TestRunAcceptsResumeWhenConfigUnchanged`、`?/TestRunIterationFiltersDockerArtifacts`、`?/TestRunIterationPersistsReplayNotices`、`?/TestRunIterationSearchAlgorithmReplayPromote`、`?/TestRunIterationSurfacesReplayNotices`、`?/TestRunKeepsRollbackSemanticsAtTaskEnd`、`?/TestRunThreadsMetricPracticalEffectsIntoEvaluation/声明_200%_时同一份数据不判退化`、`?/TestRunThreadsMetricPracticalEffectsIntoEvaluation/对照：未声明阈值时_100%_的显著退化判_REGRESSION`、`?/TestSkipSummaryLineReadsLikeTheDesignExample`、`?/TestUnverifiedRollbackYieldsCandidateQualification`、`./tests/TestP4EndToEndOptimization`、`./tests/TestP5KnowledgeExtraction`| `internal/adapter/evolution.go` | 锚点：`req.Contract.Declared`（删「`Declared == false` 跳过 ⑦/⑧」分支；新增·今日 0→施工后 1） | `delete` |
| M-AL **让 G1（STAGE_BRANCH）分支也执行 ④ 事实完整性检查**（**可编译落点**：`internal/adapter/evolution.go` 的 `AdmitCandidate` 分派里，把 ④ 的适用阶段从「仅 G2/G3」放宽到「含 STAGE_BRANCH」，保留函数签名与其余分支；只改这一处，变异体 `go build ./...` 通过） | T2 `TestUndeclaredFallsBackToL1Conservative/branch_stage_undeclared_not_incomplete` 由「PASS（`verdict != INVALID` 且 `code != FACTS_INCOMPLETE`）」变 `--- FAIL`（`Declared=false` + STAGE_BRANCH + 空事实被 ④ 误判 `FACTS_INCOMPLETE`）；钉住「§3.3.2 #2 与 §3.2.2 一致（④ 仅 G2/G3，G1 不执行）」（§6 row3 / §3.3.2 #2 / R9-R5-5） **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/g1_above_ceiling`、`./internal/adapter/TestAdmitCandidateTable/g1_branch_empty_facts_pass`、`./internal/adapter/TestUndeclaredFallsBackToL1Conservative/branch_stage_undeclared_not_incomplete`、`./internal/agent/TestCandidateCountLowerBoundBackfill/lower_bound_0_candidates`、`./internal/agent/TestCandidateCountUpperBoundTruncation/over_budget_truncated`、`./internal/agent/TestCandidateRejectedBeforeBudgetReserved`、`./internal/agent/TestConfigBranchRejectedBeforeModelCall`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs`、`./internal/agent/TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized`、`./internal/agent/TestSourceBranchRejectedBeforeWorktree`、`./internal/agent/TestSourcePatchRejectedBeforeWrite`、`./internal/optimizer/TestRollbackKeepsBasePerCandidate`、`./internal/optimizer/TestRulePathRejectedBeforeBudget`、`./internal/optimizer/TestRulePathRejectedBeforeCandidateCreated`、`./internal/optimizer/TestSkipRecordIdentity/all_rejected_no_measurement_message`、`./internal/optimizer/TestSkipRecordIdentity/budget_identity`、`./internal/optimizer/TestSkipRecordIdentity/independent_rejection_observation_matches_skip_record`、`./internal/optimizer/TestSkipRecordIdentity/rejection_events_candidate_ids`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFilteredCandidateVisibilityRecord/filtered_ids_and_stage_and_count`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F1/RunB`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestFiveFormsPairedFixture/F5/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestJobSpecFourWrappers/agent_candidateJobSpec`、`./tests/TestJobSpecFourWrappers/controlplane_remoteJobSpec`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F1`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F2`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F4`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F5`、`./tests/TestSideEffectIdentityPerForm/F1`、`./tests/TestSideEffectIdentityPerForm/F2`、`./tests/TestSideEffectIdentityPerForm/F4`、`./tests/TestSideEffectIdentityPerForm/F5`、`./tests/TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count`<br>**C[m]（显式连带）**：`?/TestAllInvalidCandidatesStillProduceReport`、`?/TestApplyWarningsReachTheEventStream`、`?/TestBudgetCannotBeConsumedWarns`、`?/TestCandidateApplyFailureIsReportedAndRetryable`、`?/TestCandidateFloorIsCappedByRemainingBudget`、`?/TestEngineAbortsOnRollbackFailure`、`?/TestEngineEmitsApplyFailedEvent`、`?/TestEngineMeasureSkipWithoutCodeIsUnclassified`、`?/TestEngineOnceModeUnchanged/显式指定_once`、`?/TestEngineOnceModeUnchanged/自动判定为_once`、`?/TestEngineRecordsMeasureSkipCause`、`?/TestEngineRecordsSkipsEndToEnd`、`?/TestEngineRunFailsWhenSearcherProposesNothing`、`?/TestEngineServeAdvisoriesAreEmitted`、`?/TestEngineServeBaselineUsesSameMetricSet`、`?/TestEngineServeCorrectnessFailureIsScored`、`?/TestEngineServeInfraErrorSkipsCandidateOnly`、`?/TestEngineServeInsufficientWindowsSkipsCandidateOnly`、`?/TestEngineServeModeRoutesCandidatesToServeRunner`、`?/TestEngineServeModeTakesPrecedenceOverDistributed`、`?/TestEngineServeModeWithoutRunnerFallsBackToOnce`、`?/TestEngineServeSpecLiftsWorkloadAndEnv`、`?/TestExcessCandidatesAreTruncated`、`?/TestExcessHypothesesAreTruncated`、`?/TestGenerationLimitSummaryIsEmitted`、`?/TestHypothesisPromptUsesConfiguredLimits`、`?/TestInjectionCheckIsNoOpWithoutSelfReport`、`?/TestInjectionGapSkipsCandidateInsteadOfMeasuringBaseline`、`?/TestLazyCandidatesAreFilledToFloorWithEvent`、`?/TestLazyHypothesesAreRetriedOnceThenReported`、`?/TestMeasureFailureIsRecordedAsMeasureStageSkip`、`?/TestNothingMeasuredAbortsInAgentPath`、`?/TestNothingMeasuredAbortsInsteadOfEmptyReport`、`?/TestNothingMeasuredMessageCarriesCauseBreakdownAndFirstReason`、`?/TestNothingMeasuredSharedWordingWithEngine`、`?/TestOutOfRangeValueIsSkippedAndNeverMeasured`、`?/TestPartialSkipsStillProduceReport`、`?/TestRollbackFailureAbortsRun`、`?/TestRollbackFailureDuringApplyFailureAlsoAborts`、`?/TestRunAcceptsResumeWhenConfigUnchanged`、`?/TestRunIterationFiltersDockerArtifacts`、`?/TestRunIterationPersistsReplayNotices`、`?/TestRunIterationSearchAlgorithmReplayPromote`、`?/TestRunIterationSurfacesReplayNotices`、`?/TestRunKeepsRollbackSemanticsAtTaskEnd`、`?/TestRunThreadsMetricPracticalEffectsIntoEvaluation/声明_200%_时同一份数据不判退化`、`?/TestRunThreadsMetricPracticalEffectsIntoEvaluation/对照：未声明阈值时_100%_的显著退化判_REGRESSION`、`?/TestSetRoundsControlsIterationCount/rounds=1_只迭代一轮`、`?/TestSetRoundsControlsIterationCount/rounds=2_迭代两轮`、`?/TestSkipSummaryLineReadsLikeTheDesignExample`、`?/TestUnverifiedRollbackYieldsCandidateQualification`、`./tests/TestP4EndToEndOptimization`、`./tests/TestP5KnowledgeExtraction`| `internal/adapter/evolution.go` | 锚点：STAGE_BRANCH（④ 的适用阶段放宽到含 STAGE_BRANCH；新增·今日 0→施工后 1） | `modify` |
| M-Y 删判定 ⑧ `ForbiddenTargets` 四类 `TargetKind` 匹配（**可编译落点**：`internal/adapter/evolution.go` 判定 ⑧ 匹配返回恒 `false`，保留函数签名；只删这一处） | T1 `TestAdmitCandidateTable/FORBIDDEN_TARGET` 的 `code == "FORBIDDEN_TARGET"`、T18 `TestAdmissionIsDeterministicUnderShuffle/target_kind_rules`（§6 row4） **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/forbidden_param`、`./internal/adapter/TestAdmitCandidateTable/forbidden_path_prefix`、`./internal/agent/TestSourcePatchRejectedBeforeWrite`、`./internal/optimizer/TestRulePathRejectedBeforeBudget`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F5`、`./internal/adapter/TestAdmissionIsDeterministicUnderShuffle/target_kind_rules`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`"FORBIDDEN_TARGET"`（⑧ 四类 `TargetKind` 匹配恒 `false`；新增·今日 0→施工后 1） | `modify` |
| M-AJ 删门禁拒绝事件 emit 落库（**可编译落点**：保留 `AdmitCandidate` 返回值，只删 `emitAdmissionEvent(...)` 一处调用；变异体 `go build ./...` 通过） | T25 `TestSkipRecordIdentity/rejection_events_candidate_ids` 独立观测对账 `--- FAIL`（§3.5 裁定 4：删 emit 必须直接破坏对账） **D[m]（P2 必红）**：`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/event_schema_seven_fields`、`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./internal/controlplane/TestAdmissionRoleIDPresentInEvents`、`./internal/optimizer/TestSkipRecordIdentity/rejection_events_candidate_ids`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F1/RunB`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/F3/RunA`、`./tests/TestFiveFormsPairedFixture/F3/RunB`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestFiveFormsPairedFixture/F5/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestSideEffectIdentityPerForm/F1`、`./tests/TestSideEffectIdentityPerForm/F2`、`./tests/TestSideEffectIdentityPerForm/F3`、`./tests/TestSideEffectIdentityPerForm/F4`、`./tests/TestSideEffectIdentityPerForm/F5`<br>**C[m]（显式连带）**：— | `internal/controlplane/admission_event.go` | 锚点：`func emitAdmissionEvent(`（宿主改成空实现 = 删 emit 落库的唯一入口，`AdmitCandidate` 返回值不变；新增·今日 0→施工后 1） | `delete` |
| M-Z 删 `nonEmptyConfigs` 过滤候选的**可查询记录写入**（**不删过滤本身**；可编译落点 = `internal/agent/agent.go:1350-1358` 分支内只删记录调用，保留过滤返回；只删这一处） | T29 `TestFilteredCandidateVisibilityRecord/filtered_ids_and_stage_and_count` 的 `candidate_id` / `stage` / `count` 断言 `--- FAIL`（§6 #5 / 裁定 2） **D[m]（P2 必红）**：`./tests/TestFilteredCandidateVisibilityRecord/filtered_ids_and_stage_and_count`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`func nonEmptyConfigs(out proposalsResult) []map[string]interface{} {`（分支内只删可查询记录写入、保留过滤；既有·今日 1） | `delete` |
| M-AA 删 `enforceCandidateCount` 超量截断后的**可查询记录写入**（**不删截断本身**；可编译落点 = `internal/agent/agent.go:1286-1312` 截断分支内只删记录调用，保留截断返回；只删这一处） | T30 `TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count` 的 `candidate_id` / `stage` / `count` 断言 `--- FAIL`（§6 #19 / 裁定 2） **D[m]（P2 必红）**：`./tests/TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`cfgs = cfgs[:n]`（截断分支内只删记录写入、保留截断；既有·今日 1） | `delete` |
| M-AB 从 `bootstrap.Programs()` 汇总中删掉 `starrocks` 的 `DefaultProgram()` 调用（**可编译落点**：`internal/adapter/bootstrap/programs.go` 汇总切片少一个元素，保留函数签名；只删这一处） | T4 `TestEveryRegisteredProgramDeclaresContract/id_set_identity` 的 `unique == 11` 与 11 个 ID 集合断言 `--- FAIL`（漏一个） **D[m]（P2 必红）**：`./tests/TestEveryRegisteredProgramDeclaresContract/id_set_identity`<br>**C[m]（显式连带）**：— | `internal/adapter/bootstrap/programs.go` | 锚点：`starrocks.DefaultProgram(),`（汇总切片删该元素、保留函数签名；既有·今日 1） | `delete` |
| M-AC 把规则 4 五项自校验缩成只查 `Declared == true`（**可编译落点**：`internal/adapter/evolution.go` 契约自校验分支只保留 `Declared`，删另四项检查；只删这一处） | T4 `TestEveryRegisteredProgramDeclaresContract/five_field_legality` 的五项合法性逐字段断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestDeclaredButIncompleteIsInvalid/allowed_empty`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/allowed_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/approval_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/forbidden_kind_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/maxlevel_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/scopes_empty`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/scopes_invalid`、`./internal/adapter/TestDeclaredButIncompleteIsInvalid/verification_missing_maxlevel`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200`、`./internal/controlplane/TestGenericProgramUpdateContractPreconditions`、`./tests/TestEveryRegisteredProgramDeclaresContract/five_field_legality`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`func validateDeclaration(`（缩成只查 `Declared == true`、删另四项；新增·今日 0→施工后 1） | `delete` |
| M-AD 把 `go-demo` 的 `Scopes` 字面量置空（**可编译落点**：`internal/controlplane/programs.go` 的 `builtinPrograms()` 内一处 `S5` 改成空切片，其余声明不动） | T4 `.../five_field_legality` 与 `.../legal_facts_pass` 的 `PASS` 断言 `--- FAIL`（防「全判 `DECLARATION_INVALID` 而测试全绿」） **D[m]（P2 必红）**：`./internal/controlplane/TestCandidateAdmissionFrozenBinding`、`./internal/controlplane/TestEvolutionHTTPRowVersion/concurrent_write_412`、`./internal/controlplane/TestEvolutionHTTPRowVersion/etag_matches_row_version`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/business_conflict_409`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/missing_if_match_428`、`./internal/controlplane/TestGenericProgramUpdateContractPreconditions`、`./internal/controlplane/TestSyncProgramsBackfillsOnlyWhenMissing`、`./internal/store/TestRegistryCASRowVersion/etag_matches_row_version`、`./tests/TestEveryRegisteredProgramDeclaresContract/five_field_legality`、`./tests/TestEveryRegisteredProgramDeclaresContract/legal_facts_pass`、`./tests/TestGetEvolutionContractReturnsCopy`<br>**C[m]（显式连带）**：— | `internal/controlplane/programs.go` | 锚点：`ID: "go-demo", Name:`（该 `programDef` 的 `Evolution.Scopes` 字面量置空；既有·今日 1） | `modify` |
| M-AE 删结构化拒绝事件的 `form_id` 字段落库（**可编译落点**：§3.5 事件构造处只删 `form_id` 赋值，保留 6 字段字面量与调用签名；只删这一处） | T17 `TestAdmissionRoleIDIdentitiesAreComplete/event_schema_seven_fields` 与 T22 `TestFiveFormsPairedFixture/form_id_in_events` `--- FAIL`；T22 夹具写出的 `/tmp/p2-matrix-events.jsonl` 随之中断 / 缺 `form_id`，判据 9 一并红（B6 生产者条款） **D[m]（P2 必红）**：`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/event_schema_seven_fields`、`./internal/controlplane/TestAdmissionRoleIDPresentInEvents`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F1/RunB`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/F3/RunA`、`./tests/TestFiveFormsPairedFixture/F3/RunB`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestFiveFormsPairedFixture/F5/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`<br>**C[m]（显式连带）**：— | `internal/controlplane/admission_event.go` | 锚点：`FormID:`（删事件构造里的 form_id 赋值、保留 6 字段与签名；新增·今日 0→施工后 1） | `delete` |
| M-AF 删 `If-Match` 前置条件检查（**可编译落点**：`internal/controlplane/evolution_handler.go` 只移除 428 前置分支、保留其余 handler 分支；只删这一处） | T34 `TestEvolutionHTTPStatusMatrix/missing_if_match_428` 的 `428` 断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPStatusMatrix/missing_if_match_428`、`./internal/controlplane/TestGenericProgramUpdateContractPreconditions`<br>**C[m]（显式连带）**：— | `internal/controlplane/evolution_handler.go` | 锚点：`If-Match`（删 428 前置分支、保留其余 handler 分支；新增·今日 0→施工后 1） | `delete` |
| M-AG 把 `SaveRegistryProgram` 的条件 UPDATE 改回无条件 upsert（**可编译落点**：`internal/store/repository.go:783` 去掉 `WHERE id=? AND version=?`、保留 upsert 调用；只删这一处） | T35 `TestRegistryCASRowVersion/concurrent_write_412` 与 `.../etag_matches_row_version` 的 `412` / ETag 断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPRowVersion/concurrent_write_412`、`./internal/store/TestRegistryCASRowVersion/concurrent_write_412`、`./internal/store/TestRegistryCASRowVersion/do_updates_contract_and_version_columns`、`./internal/store/TestRegistryCASRowVersion/etag_matches_row_version`<br>**C[m]（显式连带）**：— | `internal/store/repository.go` | 锚点：`func (r *Repository) SaveRegistryProgram(row *model.ProgramRegistry) error {`（条件 UPDATE 改回无条件 upsert；既有·今日 1） | `modify` |
| M-AH 只改 `controlplane.remoteJobSpec` **一处**漏填 `PayloadBinding` 摘要（**可编译落点**：`internal/controlplane/runner.go:814` 包装入口少赋一个字段，函数签名不变；其余 3 入口不动） | T36 `TestJobSpecFourWrappers/controlplane_remoteJobSpec` 的字段名集合身份断言 `--- FAIL` **D[m]（P2 必红）**：`./tests/TestJobSpecFourWrappers/controlplane_remoteJobSpec`<br>**C[m]（显式连带）**：— | `internal/controlplane/runner.go` | 锚点：`func remoteJobSpec(`（只该入口少赋 `PayloadBinding` 摘要字段；既有·今日 1） | `delete` |
| M-AI 删 claim 时 `min_worker_version` / 带版本准入能力检查（**可编译落点**：`internal/worker/worker.go:225` 分配循环内移除该检查、保留循环与返回值；只删这一处） | T37 `TestOldWorkerClaimRejected/below_min_worker_version` 与 `.../missing_prerecheck_capability` 的拒绝断言 `--- FAIL`（§9 判据 8-B） **D[m]（P2 必红）**：`./internal/worker/TestOldWorkerClaimRejected/below_min_worker_version`、`./internal/worker/TestOldWorkerClaimRejected/missing_prerecheck_capability`<br>**C[m]（显式连带）**：— | `internal/worker/worker.go` | 锚点：`min_worker_version`（claim 分配循环内删版本准入检查、保留循环与返回；新增·今日 0→施工后 1） | `delete` |
| M-AM 把 `G1-source-branch` 准入块**挪到**源码支线 worktree 创建之后（只挪这一处；保留函数签名与其余 6 个挂点，变异体 `go build ./...` 通过） | T11 `TestSourceBranchRejectedBeforeWorktree` 的「违规候选被拒时 worktree 目录**未被创建**」断言 `--- FAIL`（拒绝发生在 worktree 已建之后） **D[m]（P2 必红）**：`./internal/agent/TestSourceBranchRejectedBeforeWorktree`、`./internal/agent/TestSourcePatchRejectedBeforeWrite`、`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestFiveFormsPairedFixture/F5/RunB`、`./tests/TestSideEffectIdentityPerForm/F5`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`"G1-source-branch"`（只把该准入块下移、不删；新增·今日 0→施工后 1） | `modify` |
| M-AN 把 `G2-engine-loop` 挂点的 role 实参改成 `G1-engine-pregen`（同角色出现两次、`G2-engine-loop` 归零；门禁行为不变） | T17 `TestAdmissionRoleIDIdentitiesAreComplete/role_identities` 的「7 个角色 ID 集合相等且每角色恰好一次」断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/controlplane/TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`./internal/optimizer/TestRulePathRejectedBeforeBudget`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F1`<br>**C[m]（显式连带）**：— | `internal/optimizer/engine.go` | 锚点：`"G2-engine-loop"`（只改该挂点实参；新增·今日 0→施工后 1） | `modify` |
| M-AO 把「行版本不匹配 ⇒ 412」的比对改成恒通过（只留「缺 `If-Match` ⇒ 428」前置） | T34 `TestEvolutionHTTPStatusMatrix/stale_etag_412` 的「过期 ETag ⇒ 412」断言 `--- FAIL`（实际 200） **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPStatusMatrix/stale_etag_412`、`./internal/controlplane/TestGenericProgramUpdateContractPreconditions`<br>**C[m]（显式连带）**：— | `internal/controlplane/evolution_handler.go` | 锚点：`http.StatusPreconditionFailed`（412 只此一处；新增·今日 0→施工后 1） | `modify` |
| M-AP 把「独立业务状态冲突 ⇒ 409」改成 412（409/412 混用，§3.6 明禁） | T34 `TestEvolutionHTTPStatusMatrix/business_conflict_409` 的 `409` 断言 `--- FAIL`（实际 412；该子用例仍会在 `t.Fatalf` 前写出 `/tmp/p2-b3-fixture.json`） **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPStatusMatrix/business_conflict_409`<br>**C[m]（显式连带）**：— | `internal/controlplane/evolution_handler.go` | 锚点：`http.StatusConflict`（新增·今日 0→施工后 1） | `modify` |
| M-AQ 删掉 403 响应体里的 `APPROVAL_REQUIRED` marker（状态码仍 403、业务检查仍在） | T34 `TestEvolutionHTTPStatusMatrix/raise_without_approve_403` 的「body 含 `APPROVAL_REQUIRED`」断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPStatusMatrix/raise_without_approve_403`、`./internal/controlplane/TestGenericProgramUpdateContractPreconditions`、`./tests/TestRaisingCeilingRequiresApprove`<br>**C[m]（显式连带）**：— | `internal/controlplane/evolution_handler.go` | 锚点：`APPROVAL_REQUIRED`（只此一处；新增·今日 0→施工后 1） | `modify` |
| M-AR 把 `candidate-admission` 的 `REJECTED` 分支从 200 改成 400（把「判定为拒绝」当成请求错误，§3.5 明禁） | T34 `TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200` 的「`REJECTED` ⇒ 200」断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/controlplane/TestCandidateAdmissionFrozenBinding`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200`<br>**C[m]（显式连带）**：— | `internal/controlplane/evolution_handler.go` | 锚点：`"REJECTED"`（判定分派只此一处；新增·今日 0→施工后 1） | `modify` |
| M-AS ETag 改由契约 JSON 的 `Hash` 生成（不由独立行版本列生成，§3.6 明禁） | T35 `TestRegistryCASRowVersion/etag_matches_row_version` 的「ETag == 当前行版本」断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPRowVersion/concurrent_write_412`、`./internal/controlplane/TestEvolutionHTTPRowVersion/etag_matches_row_version`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/raise_without_approve_403`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/stale_etag_412`、`./internal/store/TestRegistryCASRowVersion/etag_matches_row_version`、`./tests/TestRaisingCeilingRequiresApprove`<br>**C[m]（显式连带）**：— | `internal/controlplane/evolution_handler.go` | 锚点：`c.Header("ETag"`（响应头写出只此一处；新增·今日 0→施工后 1） | `modify` |
| M-AT 从 `SaveRegistryProgram` 的 `DoUpdates` 列清单里**只删行版本列**（契约列保留 ⇒ T7 仍绿） | T35 `TestRegistryCASRowVersion/do_updates_contract_and_version_columns` 的「行版本列随写入更新」断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/controlplane/TestEvolutionHTTPRowVersion/concurrent_write_412`、`./internal/controlplane/TestEvolutionHTTPRowVersion/etag_matches_row_version`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/raise_without_approve_403`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/stale_etag_412`、`./internal/controlplane/TestGenericProgramUpdateContractPreconditions`、`./internal/controlplane/TestGenericProgramUpdateKeepsContract`、`./internal/controlplane/TestSyncProgramsBackfillsOnlyWhenMissing`、`./internal/store/TestRegistryCASRowVersion/concurrent_write_412`、`./internal/store/TestRegistryCASRowVersion/do_updates_contract_and_version_columns`、`./internal/store/TestRegistryCASRowVersion/etag_matches_row_version`、`./internal/store/TestRegistryCASRowVersion/map_struct_roundtrip_precision`、`./tests/TestRaisingCeilingRequiresApprove`<br>**C[m]（显式连带）**：— | `internal/store/repository.go` | 锚点：`evolution_version`（行版本列名以 §5「数据库 CAS 写服务」实现为准，施工时按实现字面量替换、`MUT_ANCHOR_COUNT` 必须 == 1；新增·今日 0→施工后 1） | `modify` |
| M-AU `evolutionContractFromMap` 用 `float64` 直接回推整型字段（不做显式整型转换） | T35 `TestRegistryCASRowVersion/map_struct_roundtrip_precision` 的 `FromMap(ToMap(x)) == x` 与 canonical `Hash` 不变断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestContractMapRoundTripPrecision`、`./internal/controlplane/TestGenericProgramUpdateKeepsContract`、`./internal/controlplane/TestRegistryContractRoundTrip`、`./internal/store/TestRegistryCASRowVersion/map_struct_roundtrip_precision`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`func evolutionContractFromMap(`（只改数字转换、保留签名；新增·今日 0→施工后 1） | `modify` |
| M-AV 把「执行前复校能力」从 claim 的必需能力集合里去掉（`min_worker_version` 与通用能力检查**保留**） | T37 `TestOldWorkerClaimRejected/missing_prerecheck_capability` 的「缺该能力的 worker 不得领到任务」断言 `--- FAIL`；`below_min_worker_version` 子用例与既有能力不匹配用例（`internal/worker/worker_test.go:104`）必须仍绿 **D[m]（P2 必红）**：`./internal/worker/TestOldWorkerClaimRejected/missing_prerecheck_capability`<br>**C[m]（显式连带）**：— | `internal/worker/worker.go` | 锚点：`prerecheckCapability`（能力名以 §5「旧 worker 阻断并入 P2」实现为准，施工时按实现字面量替换、`MUT_ANCHOR_COUNT` 必须 == 1；新增·今日 0→施工后 1） | `delete` |
| M-AW 把 F5 的 `G1-source-branch` 事件 `form_id` 实参写成 `F4`（角色与形态不再一一对应） | T21 `TestEachAdmissionRoleHasIndependentFixture` 的「7 个角色各自独立夹具（角色 ↔ 形态唯一）」断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/agent/TestSourceBranchRejectedBeforeWorktree`、`./internal/agent/TestSourcePatchRejectedBeforeWrite`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestFiveFormsPairedFixture/F5/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F5`、`./tests/TestSideEffectIdentityPerForm/F5`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`"F4"`（只改该挂点的 form 实参；新增·今日 0→施工后 1） | `modify` |
| M-AX 把拒绝事件的 `counter_value` 峰值快照写成恒 0（不动 7 字段 schema） | T23 `TestSideEffectIdentityPerForm` 的「每形态 Run A 的 `side_effect_count` == 该形态生产事件 `max(counter_value)` 且 > 0」断言 `--- FAIL` **D[m]（P2 必红）**：`./tests/TestFiveFormsPairedFixture/F1/RunA`、`./tests/TestFiveFormsPairedFixture/F1/RunB`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/F3/RunA`、`./tests/TestFiveFormsPairedFixture/F3/RunB`、`./tests/TestFiveFormsPairedFixture/F4/RunA`、`./tests/TestFiveFormsPairedFixture/F4/RunB`、`./tests/TestFiveFormsPairedFixture/F5/RunA`、`./tests/TestFiveFormsPairedFixture/F5/RunB`、`./tests/TestSideEffectIdentityPerForm/F1`、`./tests/TestSideEffectIdentityPerForm/F2`、`./tests/TestSideEffectIdentityPerForm/F3`、`./tests/TestSideEffectIdentityPerForm/F4`、`./tests/TestSideEffectIdentityPerForm/F5`<br>**C[m]（显式连带）**：— | `internal/controlplane/admission_event.go` | 锚点：`counter_value`（落库处只此一处；新增·今日 0→施工后 1） | `modify` |
| M-AY `agent.candidateJobSpec` 漏填 `PayloadBinding` 摘要（其余 3 个包装入口不动） | T36 `TestJobSpecFourWrappers/agent_candidateJobSpec` 的字段名集合身份断言 `--- FAIL` **D[m]（P2 必红）**：`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestJobSpecFourWrappers/agent_candidateJobSpec`、`./tests/TestSideEffectIdentityPerForm/F2`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`func (r *Runner) candidateJobSpec`（整行删掉摘要赋值、保留函数签名；既有·今日 1） | `delete` |
| M-AZ `worker.NewJobSpecWithAdapter` 漏填 `AdmissionFacts`（只此入口；其余 3 入口不动） | T36 `TestJobSpecFourWrappers/worker_NewJobSpecWithAdapter` 的字段名集合身份断言 `--- FAIL` **D[m]（P2 必红）**：`./tests/TestJobSpecFourWrappers/worker_NewJobSpecWithAdapter`<br>**C[m]（显式连带）**：— | `internal/worker/adapter_identity.go` | 锚点：`func NewJobSpecWithAdapter`（既有·今日 1） | `delete` |
| M-BA `RegistryJobSpecSource.BuildJobSpecForRun` 漏填 `FrozenContract`（只此入口；其余 3 入口不动） | T36 `TestJobSpecFourWrappers/RegistryJobSpecSource_BuildJobSpecForRun` 的字段名集合身份断言 `--- FAIL` **D[m]（P2 必红）**：`./tests/TestJobSpecFourWrappers/RegistryJobSpecSource_BuildJobSpecForRun`<br>**C[m]（显式连带）**：— | `internal/controlplane/job_spec_source.go` | 锚点：`func (s *RegistryJobSpecSource) BuildJobSpecForRun`（既有·今日 1） | `delete` |
| M-BB 把 `JobSpec` 新增字段的 json tag 置成 `json:"-"`（JSON 往返丢字段；字段与签名不动） | T36 `TestJobSpecFourWrappers/json_roundtrip` 的「JSON 往返后字段名集合不变」断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/worker/TestOldWorkerClaimRejected/below_min_worker_version`、`./internal/worker/TestOldWorkerClaimRejected/missing_prerecheck_capability`、`./tests/TestEachAdmissionRoleHasIndependentFixture`、`./tests/TestFiveFormsPairedFixture/F2/RunA`、`./tests/TestFiveFormsPairedFixture/F2/RunB`、`./tests/TestFiveFormsPairedFixture/F3/RunA`、`./tests/TestFiveFormsPairedFixture/F3/RunB`、`./tests/TestFiveFormsPairedFixture/form_id_in_events`、`./tests/TestJobSpecFourWrappers/json_roundtrip`、`./tests/TestOverCeilingRejectedInAllFiveExecutionForms/F3`、`./tests/TestSideEffectIdentityPerForm/F2`、`./tests/TestSideEffectIdentityPerForm/F3`<br>**C[m]（显式连带）**：`?/TestAgentRunFullLoop`、`?/TestDispatchIntegrationFailover`、`?/TestDispatchIntegrationTwoWorkers`、`?/TestRemoteApplyRejectionCarriesItsCause`、`?/TestRemoteWarmupDefectSurvivesAsCandidateDefect` | `internal/worker/job.go` | 锚点：`type JobSpec struct {`（只改 tag；既有·今日 1） | `modify` |
| M-BC 删 AdmitCandidate 的 stage 缺失校验（**可编译落点**：`internal/adapter/evolution.go` 的 `if !validStage(req.Stage)` 改为恒不触发，保留函数签名；只删这一处） | T1 `TestAdmitCandidateTable/stage_missing` 的 `STAGE_MISSING` 拒绝断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/stage_missing`、`./internal/controlplane/TestCandidateAdmissionFrozenBinding`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`if !validStage(req.Stage) {`（改为 `if false {`；新增·今日 0→施工后 1） | modify |
| M-BD 删冻结契约的 Hash 不一致校验（**可编译落点**：`internal/adapter/evolution.go` 冻结分支只留 `Version` 比较，移除 `ContractHash` 比较；只删这一处） | T1 `TestAdmitCandidateTable/contract_hash_mismatch` 的 `DECLARATION_INVALID` 拒绝断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/contract_hash_mismatch`、`./internal/controlplane/TestAdmissionRoleIDPresentInEvents`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`req.Contract.Hash != ContractHash(req.Contract.Body)`（从冻结条件的或分支中删除；新增·今日 0→施工后 1） | modify |
| M-BE 删 ChangeKind 词表校验（**可编译落点**：`internal/adapter/evolution.go` 的 `if !req.Facts.Kind.Valid()` 改为恒不触发，保留函数签名；只删这一处） | T1 `TestAdmitCandidateTable/kind_unknown` 的 `KIND_UNKNOWN` 拒绝断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/kind_unknown`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`if !req.Facts.Kind.Valid() {`（改为 `if false {`；新增·今日 0→施工后 1） | modify |
| M-BF 删 Level 解析失败后的拒绝（**可编译落点**：`internal/adapter/evolution.go` 的 `if !ok` 改为恒不触发；`parsed`/`ok` 仍被引用，保留函数签名；只删这一处） | T1 `TestAdmitCandidateTable/level_unknown` 的 `LEVEL_UNKNOWN` 拒绝断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/level_unknown`<br>**C[m]（显式连带）**：`./internal/agent/TestSourceBindingCoversWholeWorktree`| `internal/adapter/evolution.go` | 锚点：`parsed, ok := ParseEvolutionLevel(string(level))` 后的 `if !ok {`（改为 `if !ok && false {`；新增·今日 0→施工后 1） | modify |
| M-BG 删 ④ facts 的 `TouchedScopes` 空集合检查（**可编译落点**：`internal/adapter/evolution.go` 删除该 `if len(...) == 0` 分支，非空 scope 仍逐项校验；只删这一处） | T1 `TestAdmitCandidateTable/facts_incomplete_scopes` 的 `FACTS_INCOMPLETE` 拒绝断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/facts_incomplete_scopes`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`if len(req.Facts.TouchedScopes) == 0 {` 整块（3 行；新增·今日 0→施工后 1） | delete |
| M-BH 让 ④ facts 的 `Targets` 空集合检查直接返回成功（**可编译落点**：`internal/adapter/evolution.go` 该分支 `return fmt.Errorf(...)` 改为 `return nil`；`bind` 会把空 `Targets` 同步给 `Writes`，故必须在此提前返回才能观测到本变异；只删这一处） | T1 `TestAdmitCandidateTable/facts_incomplete_targets` 的 `FACTS_INCOMPLETE` 拒绝断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/facts_incomplete_targets`、`./internal/controlplane/TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`if len(req.Facts.Targets) == 0 {` 的 `return fmt.Errorf("Targets 为空")`（改为 `return nil`；新增·今日 0→施工后 1） | modify |
| M-BI 删 ④ facts 的 `PayloadBinding.Writes` 空集合检查（**可编译落点**：`internal/adapter/evolution.go` 删除该 `if len(...) == 0` 分支，非空 `Writes` 仍逐项校验；只删这一处） | T1 `TestAdmitCandidateTable/facts_incomplete_writes` 的 `FACTS_INCOMPLETE` 拒绝断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/adapter/TestAdmitCandidateTable/facts_incomplete_writes`<br>**C[m]（显式连带）**：— | `internal/adapter/evolution.go` | 锚点：`if len(req.Binding.Writes) == 0 {` 整块（3 行；新增·今日 0→施工后 1） | delete |
| M-BJ 让 coding-agent 分支忽略 G3 终校拒绝（**可编译落点**：`internal/agent/agent.go` 的 `G3-source-final` 拒绝条件加 `&& r.codingAgent == nil`，只影响 coding-agent 分支；只删这一处） | T16 `TestSourcePatchRejectedBeforeWrite/coding_agent` 的「G1/G3 拒绝先于任何生成、零次 Build/RunTests/评价」断言 `--- FAIL` **D[m]（P2 必红）**：`./internal/agent/TestSourcePatchRejectedBeforeWrite/coding_agent`<br>**C[m]（显式连带）**：— | `internal/agent/agent.go` | 锚点：`if denied := r.admit("G3-source-final", req); denied != nil {`（改为 `denied != nil && r.codingAgent == nil {`；新增·今日 0→施工后 1） | modify |

**R14/A3：新增 16 条变异（M-AM…M-BB），把判据 3 的 designated 覆盖从 76/92 补到 92/92**

> **缺陷（第 10 轮 QA / 架构师同一条）**：判据 3 的 designated 只覆盖 92 个 Go 身份里的 **76** 个，
> 16 个身份**没有任何变异**能弄红它们 ⇒ 这 16 个身份「写得再假也永远是绿的」。
> 差集口径（现场命令 + 原样输出；脚本同时消费 §9.1 的 92 身份与 §7.3 的 designated，两个「92」与「designated」都是**从正文现场 re-derive**、不读手写清单）：
>
> ```bash
> cat > /tmp/p2-r14-coverage.py <<'P2PY'
> import sys, re
> from pathlib import Path
> doc = Path(sys.argv[1]).read_text()
> m1 = re.search(r'^### 9\.1 九条判据（逐条证据要求）$', doc, re.M)
> m2 = re.search(r'^### 9\.2 逐条结果口径', doc, re.M)
> ids, t2ids, by_name = [], {}, {}
> for line in doc[m1.end():m2.start()].splitlines():
>     if not re.match(r'^\| T[0-9]+ \|', line): continue
>     c = [x.strip() for x in line.strip().strip('|').split('|')]
>     pkg = c[1].strip('`')
>     for name in re.findall(r'`(Test[^`]*)`', c[2]):
>         ids.append((pkg, name))
>         if pkg != '—':
>             t2ids.setdefault(c[0], set()).add((pkg, name)); by_name.setdefault(name, set()).add(pkg)
> ids = [(p, n) for p, n in ids if p != '—']
> s7 = doc[doc.index('### 7.3 变异清单'):doc.index('### 7.4 对照变异')]
> mrows = [l for l in s7.splitlines() if re.match(r'^\| M-[A-Z]+[0-9]* ', l)]
> D = []
> for line in mrows:
>     cells = [c.strip() for c in line.strip().strip('|').split('|')]
>     mut, cell = cells[0].split()[0], cells[1]
>     ex = re.findall(r'`(Test[^`]*)`', cell)
>     if ex:
>         for name in ex:
>             assert name in by_name, 'DESIGNATED_IDENTITY_NOT_IN_S9 %s %s' % (mut, name)
>             D.extend((pkg, name) for pkg in sorted(by_name[name]))
>     else:
>         ts = ['T' + n for n in re.findall(r'\bT(\d+)\b', cell)]
>         assert ts, 'NO_T_AND_NO_IDENTITY %s' % mut
>         for T in sorted(set(ts)):
>             D.extend(sorted(t2ids.get(T, set())))
> cov = set(D)
> for pp, nn in list(D):
>     while '/' in nn:
>         nn = nn.rsplit('/', 1)[0]; cov.add((pp, nn))
> miss = [(p, n) for p, n in ids if (p, n) not in cov]
> print('M_ROWS=%d GO_IDENTITIES=%d DESIGNATED_IDENTS=%d COVERED=%d MISSING=%d'
>       % (len(mrows), len(ids), len(set(D)), len(ids) - len(miss), len(miss)))
> for p, n in miss: print('MISSING\t%s\t%s' % (p, n))
> P2PY
> git show 340bd50:docs/governance/p2-design.md > /tmp/p2-r14-base.md
> python3 /tmp/p2-r14-coverage.py /tmp/p2-r14-base.md        # 改前（R14 开工 BASE 的正文）
> python3 /tmp/p2-r14-coverage.py docs/governance/p2-design.md   # 改后
> ```
>
> 原始输出（2026-12-09，`MISSING` 行即为裸奔身份）：
>
> ```text
> M_ROWS=39 GO_IDENTITIES=92 DESIGNATED_IDENTS=64 COVERED=76 MISSING=16
> MISSING	./internal/agent	TestSourceBranchRejectedBeforeWorktree
> MISSING	./internal/controlplane	TestAdmissionRoleIDIdentitiesAreComplete/role_identities
> MISSING	./tests	TestEachAdmissionRoleHasIndependentFixture
> MISSING	./tests	TestSideEffectIdentityPerForm
> MISSING	./internal/controlplane	TestEvolutionHTTPStatusMatrix/stale_etag_412
> MISSING	./internal/controlplane	TestEvolutionHTTPStatusMatrix/business_conflict_409
> MISSING	./internal/controlplane	TestEvolutionHTTPStatusMatrix/raise_without_approve_403
> MISSING	./internal/controlplane	TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200
> MISSING	./internal/store	TestRegistryCASRowVersion/etag_matches_row_version
> MISSING	./internal/store	TestRegistryCASRowVersion/do_updates_contract_and_version_columns
> MISSING	./internal/store	TestRegistryCASRowVersion/map_struct_roundtrip_precision
> MISSING	./tests	TestJobSpecFourWrappers/agent_candidateJobSpec
> MISSING	./tests	TestJobSpecFourWrappers/worker_NewJobSpecWithAdapter
> MISSING	./tests	TestJobSpecFourWrappers/RegistryJobSpecSource_BuildJobSpecForRun
> MISSING	./tests	TestJobSpecFourWrappers/json_roundtrip
> MISSING	./internal/worker	TestOldWorkerClaimRejected/missing_prerecheck_capability
> M_ROWS=55 GO_IDENTITIES=92 DESIGNATED_IDENTS=80 COVERED=92 MISSING=0
> ```
>
> 16 个裸奔身份 → 新变异的**一一对应**（每条只指定一个身份，`exact=1`）：
> T11 → `M-AM`；T17 `role_identities` → `M-AN`；T34 `stale_etag_412` → `M-AO`；T34 `business_conflict_409` → `M-AP`；
> T34 `raise_without_approve_403` → `M-AQ`；T34 `candidate_admission_rejected_200` → `M-AR`；
> T35 `etag_matches_row_version` → `M-AS`；T35 `do_updates_contract_and_version_columns` → `M-AT`；
> T35 `map_struct_roundtrip_precision` → `M-AU`；T37 `missing_prerecheck_capability` → `M-AV`；
> T21 → `M-AW`；T23 → `M-AX`；T36 `agent_candidateJobSpec` → `M-AY`；
> T36 `worker_NewJobSpecWithAdapter` → `M-AZ`；T36 `RegistryJobSpecSource_BuildJobSpecForRun` → `M-BA`；
> T36 `json_roundtrip` → `M-BB`。
>
> **两条锚点依赖实现的字面量（施工时必须按实现改名后再施加，不许放宽正则蒙过去）**：
> `M-AT` 的 `evolution_version`、`M-AV` 的 `prerecheckCapability` —— §5 只把它们写成「独立行版本列（如 `evolution_version`）」
> 与「能力名带版本」，**列名/能力名尚未在规格里焊成唯一字面量**；两条都以 `MUT_ANCHOR_COUNT == 1` 兜底，
> 施工若用了别的名字，**改 §7.3 这一格**而不是改判据 3 的抽取逻辑。
> 其余 14 条的锚点是既有文件里的真实符号（`grep -c` 今日 == 1）或 §3.4.1 / §3.5 已焊死的角色 ID 与字段名。

**R16（2026-12-10）：§9.1 身份集校正 + 判据 3 改 D/C hybrid + 8 条覆盖变异（`M-BC`…`M-BJ`）**

> **缺陷**：R14 的 designated 覆盖 92/92 只对旧 §9.1 表成立。R16 逐条核对真实测试名后发现旧表与代码有 11 处不符
> （T1 用了不存在的全大写子用例名、T2 缺 `level_above_l1_rejected`、T3/T8/T15/T23/T35 漏子用例、T4/T18 的包写错、T16 漏 `/coding_agent`），
> 校正后真实身份集为 **40 行 / 130 个**（`EXPECTED_SET_SHA256=b6be42a0…`）。
> 用旧 55 条变异的 fail 集合重跑差集：**121/130 有覆盖，9 个无任何变异能弄红**
> （T18 `target_kind_rules` + T1 的 `stage_missing` / `contract_hash_mismatch` / `kind_unknown` / `level_unknown` /
> `facts_incomplete_scopes` / `facts_incomplete_targets` / `facts_incomplete_writes` + T16 `coding_agent`）。
>
> **处置（四项）**：
> 1. **T4/T18 补测试负向控制**：`five_field_legality` 增加「`Scopes=nil` ⇒ `ValidateDeclaration` 必须报错」
>    （HEAD 绿 / `M-AC` 红，已配对验证）；`TestAdmissionIsDeterministicUnderShuffle` 增加 `target_kind_rules`
>    四类 `TargetKind` 子用例（HEAD 绿 / `M-Y` 红，已配对验证）。
> 2. **新增 8 条单点变异 `M-BC`…`M-BJ`**：7 条分别删 T1 的 stage / 契约 Hash / kind / level / scopes / targets / writes 校验，
>    1 条让 coding-agent 分支忽略 G3 终校拒绝。逐条在隔离 worktree 实测：`go build ./...` 全部 exit 0，
>    且**只红自己那条子用例**（无连带）。脚本为 `scripts/mut/M-BC.sh`…`scripts/mut/M-BJ.sh`。
> 3. **判据 3 的指定集合改为 D/C hybrid**：§7.3 每行期望列写
>    **D[m]（P2 必红）**——必须全部红，且必须属于 §9.1 的 130 身份（`D_NOT_IN_S91`）；
>    **C[m]（显式连带）**——§9.1 之外的既有测试，可红可不红、只对本条变异有效（`UNRELATED_FAIL` 只抓 D∪C 之外的叶子）。
>    覆盖只按 D[m] 的祖先闭包算（C 不计覆盖）。`EXPECTED_DESIGNATED_SHA256` 覆盖 **63 条变异 / 621 个三元组 / 177 个身份**。
> 4. **§9.0.1 的 designated 生成器同步改为 D/C 解析**（与判据 3 同一套规则）；两个独立实现仍必须算出同一个 SHA。
>
> **验证口径**：`MUT_SHA` 必须绑定含测试补丁与 8 条新脚本的那个提交；判据 3 只有 `VERDICT=✅ 63/63` 且退出码 0 才算通过。
> 本条不改变「P2 未 ACCEPTED」：验收仍由判据 3 + 结构锚两条机器判定承重。


**R12/S3 变异夹具：`scripts/mut/<MUT>.sh`（R12 时点 39 个 → **R16 现行为 63 个**，每个对应 §7.3 的一条 M）**

> **为什么必须有它**：§7.3 每条变异只写了「可编译落点」这份**文字**，而 §9.1 判据 3 的循环体里**没有任何施加命令**
> ⇒ `--detach` 的干净 worktree 上 `git diff` 必空 ⇒ 第一次迭代就 `NO_PATCH M-A` + `exit 1`，这批变异一条都不执行
> （第 7 轮 QA C-3 → 第 8 轮架构师 BLK-1，主理人实测 `PATCH_EXIT=0` 但 patch 文件为空）。
> 现把「可编译落点」做成**可执行夹具**：`scripts/mut/M-A.sh` … `scripts/mut/M-BJ.sh` 共 **63 个**（与 §9.0.1 的
> `/tmp/p2-m-expected.txt` 63 行一一对应；R12 时点为 `M-A.sh`…`M-AL.sh` 39 个，R14/A3 加 `M-AM`…`M-BB` 16 个，R16 加 `M-BC`…`M-BJ` 8 个），每个脚本：
> ① 只接收 worktree 绝对路径（`$1`）、`set -euo pipefail`；
> ② 只施加**一处**修改（精确 `sed`/`python`，按 §7.3 该行的落点），保留函数签名与其余挂点；
> ③ 锚点必须**恰好命中一次**，否则非零退出（`MUT_ANCHOR_COUNT`）⇒ 绝不静默跳过；
> ④ 施加后变异体必须 `go build ./...` 通过（由 §9.1 判据 3 循环里的 build 把关，编译失败记 `[build failed]`、不算活性证据）。
> 判据 3 的循环体**先** `bash "scripts/mut/$MUT.sh" "$WT"`（失败 ⇒ `MUT_APPLY_FAILED`）、**再**断言
> `git -C "$WT" status --porcelain` 非空（`MUT_NOT_APPLIED`）、`git diff` 非空（`NO_PATCH`）、`diff --stat` 非空（`EMPTY_DIFF`）、
> 改动文件数 ≤ 2（`TOO_MANY_FILES`）、**改动路径 ⊆ 本行「文件路径」列（`PATH_NOT_DECLARED`）**、
> **不是 `_test.go`（`EVIDENCE_TEST_MUTATED`）**、**`delete` 类新增行 == 0（`DELETION_MUT_ADDED_LINES`）**。

**R14/A1+A2：判据 3 的三条新前置断言（第 10 轮两路复核独立发现的同一处结构性缺陷）**

> **缺陷（第 10 轮架构师 / QA 独立复现，主理人第三方复现）**：R13 的判据 3 只检查 `FILES_CHANGED <= 2`，
> **从不检查改的是哪些文件，也不禁 `_test.go`**。实测攻击：只往 `internal/adapter/evolution_test.go` 插一行
> `t.Fatalf("SCOPE_NOT_ALLOWED")` ⇒ 五条前置断言全绿、`go build` 退出码 0（Go 不编译 `_test.go`）、
> `go test` 退出码 1、designated FAIL 命中、断言关键字命中，**生产代码改 0 行**。
> 即：`FILES_CHANGED <= 2` 与「一处一变异」在**只改测试**时可被完全伪造，本轮把这条通道焊死：
>
> - **A1 路径对账**：**`git -C "$WT" status --porcelain --untracked-files=all`**（R14/STEP1b 修正：**不是** `git diff --name-only`，
>   后者**不含 untracked** ⇒ 变异脚本用 `cat >` 新建 `_test.go` 时看不见；实测旧口径下「改 1 个声明内生产文件 + 新建 1 个
>   `_test.go`」的伪变异 `GATE_PASS` / `EXIT=0`）解析出的每个路径都必须**逐字**出现在本行「文件路径」列里
>   （`PATH_NOT_DECLARED`）；且任何路径以 `_test.go` 结尾即 `EVIDENCE_TEST_MUTATED` ——变异必须落在**生产文件**上。
>   两条断言都**前置**到 patch / `diff --stat` 之前（那几条同为 diff 口径，看不见 untracked，会把 untracked-only 攻击误记成
>   `EMPTY_DIFF`）。**不再设「status 行数 == 解析路径数」的自证**（R14/STEP1c）：实测该等式在正常路径下恒成立
>   （含空格/特殊字符的路径 git 会加 C 引号、仍是**一行一个路径**），**构造不出触发输入** ⇒ 按项目规矩（装饰断言要么给活样本、
>   要么删）删除；引号路径的兜底是 `PATH_NOT_DECLARED`（解析结果带引号 ⇒ 与声明列逐字不等 ⇒ 红，实测
>   `PATH_NOT_DECLARED M-A="internal/agent/a b.go"`，不静默放行）。
> - **A2 删除类约束**：本行「类别」列为 `delete` 的变异，`git diff --numstat` 的新增行数必须 **== 0**
>   （`DELETION_MUT_ADDED_LINES`）——防「标称删掉一个分支、实际加了一段绕过代码」。
>
> **施加约束（delete 类，R14/STEP1b 补；对应上一批遗留第 4 条）**：`delete` 类脚本**只能纯删行** ——
> 不许伴随格式化 / 重排 / 新增注释 / 留空行残影（`sed -i` 删一段后残留空行也算新增/改动 ⇒ `DELETION_MUT_ADDED_LINES` 误红）。
> 施加后必须 `git -C "$WT" diff --numstat` 的**新增列 == 0**；需要「删了再补一句」才能编译的变异，性质已属「删+改」，
> **必须改标 `modify`** 并在此登记（现有登记：`M-K` / `M-L` / `M-AH`（同行内联则改） / `M-AQ` / `M-AY` / `M-AZ` / `M-BA`）。
>
> **§7.3 表格的列结构（R14 实测，不是推定）**：两张表都是
> `| 变异 | 期望变红 | 文件路径 | 锚点字面量 | 类别 |`。用 `awk -F'|'` 拆开时**第 1 个字段为空**（行首 `|`），
> 故：`$2` = 变异（`M-A 删 G1（…）` 整格，编号是它的第 1 个词）、`$3` = 期望变红、**`$4` = 文件路径**、
> `$5` = 锚点字面量、**`$6` = 类别**（`delete` / `modify`）。判据 3 的抽取**必须**用 `$4` / `$6`；
> 用 `$3` 取路径会取到「期望变红」整格（R14 实测，见本节负样本）。
> 多路径行的写法是 `` `internal/worker/job.go` + `internal/worker/executor.go` ``（当前只有 M-N 一行），
> 抽取时按 `,` 与 `+` 两个分隔符拆开、去反引号、去空白、`sort -u`。
>
> **类别口径**：`delete` = 该变异只**删行**（`add` 行数为 0）；`modify` = 必须**改行**（改比较方向 / 挪位置 /
> 替换字面量 / 缩小检查 / 漏填字段后仍需保留字面量的写法）。**性质模糊的一律标 `modify` 并在此说明**，
> 宁可不施加 A2 约束，也不许把「既有删又有改」标成 `delete` 让 A2 误判：
> - `M-K` 标 `modify`：`DoUpdates` 的列清单是**同行逗号分隔**（`internal/store/repository.go:790-792` 现状 15 列写在同一个 `[]string{…}` 字面量里），删一列必然重写该行 ⇒ 有新增行，不是纯删。
> - `M-L` 标 `modify`：通用 PUT「未带契约时保留 DB 当前值」的修法要改写 `buildDef`/`programDef` 构造处（字段仍在、取值来源变），删行表达不了。
> - `M-AH` 标 `delete`：包装入口「少赋一个字段」= 整行删掉该字段赋值（`added == 0`）；若施工把它写成同行内联，**必须**改标 `modify` 并在此登记。
> - `M-AQ` 标 `modify`：`APPROVAL_REQUIRED` marker 与 `error` 同处一个 `gin.H{…}` 字面量，删 marker 要重写该行。
> - `M-AY` / `M-AZ` / `M-BA` 标 `delete`：与前一条同理（包装入口漏填字段 = 整行删掉该字段赋值）；同行内联则改标 `modify`。

**示范：`scripts/mut/M-A.sh` 全文（按 §7.3 M-A 的落点：删 `G1-config-branch` 配置支线准入，只删这一处）**

```bash
#!/usr/bin/env bash
# scripts/mut/M-A.sh —— 变异 M-A：删 G1（agent 配置支线，只删这一处）
# 依据：§7.3 M-A「删 G1（agent 配置支线，只删这一处）⇒ T10」；
# 落点：`internal/agent/agent.go` 的 `G1-config-branch` 挂点（§5 角色表第 1 行，`(*Runner).Run` 配置支线、调模型之前）
# 用法：bash scripts/mut/M-A.sh <worktree-绝对路径>
# 契约：① 只改一处；② 保留函数签名与其余 6 个挂点 ⇒ 变异体 `go build ./...` 必须通过；
#       ③ 锚点必须**恰好出现一次**，否则非零退出（绝不静默跳过，否则判据 3 会退化成「变异没施加却记绿」）
set -euo pipefail
WT="${1:?usage: M-A.sh <worktree>}"
F="$WT/internal/agent/agent.go"
test -f "$F" || { echo "MUT_TARGET_MISSING $F"; exit 2; }
python3 - "$F" <<'PY'
import re, sys
path = sys.argv[1]
lines = open(path, encoding='utf-8').read().splitlines(keepends=True)
hits = [i for i, l in enumerate(lines) if 'admit("G1-config-branch"' in l]
if len(hits) != 1:
    sys.exit('MUT_ANCHOR_COUNT M-A=%d（必须恰好 1 个锚点）' % len(hits))
i = hits[0]
start = i
while start > 0 and not re.match(r'\s*if\b', lines[start]):
    start -= 1
if not re.match(r'\s*if\b', lines[start]):
    sys.exit('MUT_ANCHOR_UNSUPPORTED M-A（锚点不在 if 块内）')
depth, end = 0, None
for j in range(start, len(lines)):
    depth += lines[j].count('{') - lines[j].count('}')
    if depth == 0 and j > start:
        end = j
        break
if end is None:
    sys.exit('MUT_BLOCK_UNTERMINATED M-A')
del lines[start:end + 1]        # 只删这一个 if 块 = 整个 G1 配置支线准入
open(path, 'w', encoding='utf-8').write(''.join(lines))
print('MUT_APPLIED M-A deleted lines %d-%d' % (start + 1, end + 1))
PY
```

**其余 38 个同构**（`M-B` … `M-AL`）：结构、`set -euo pipefail`、锚点恰好一次、只删/改一处、保留函数签名全部相同，
只换三样东西——目标文件（按 §7.3 该行的「可编译落点」）、锚点字符串（§5 / §7.3 点名的符号或角色 ID）、施加方式
（删一处 / 改比较方向 `LE`→`GE` / 挪一行位置 / 少赋一个字段 / 只删记录调用不删分支）。**每个脚本必须能独立 apply 且 `go build ./...` 通过**。

**实跑证据（2026-12-09，`/tmp/p2-r12/mutdemo` 合成夹具：把上面脚本原样落到 `scripts/mut/M-A.sh`、`agent.go` 含 2 个挂点）**：

```text
# 正例：施加成功 → worktree 变脏 → patch 非空 → 只改 1 个文件
$ bash scripts/mut/M-A.sh "$WT"
MUT_APPLIED M-A deleted lines 5-8
DIRTY=1 FILES_CHANGED=1
patch bytes=576
diff --git a/internal/agent/agent.go b/internal/agent/agent.go
@@ -2,10 +2,6 @@ package agent
 // Run 是配置支线（F2）的真实挂点（合成夹具，仅用于证明 M-A.sh 会真的施加一处变异）
 func (r *Runner) Run(goal *Goal, actx *Context) (*Report, error) {
-	if res := admit("G1-config-branch", req); res.Verdict != Pass {
-		r.record(res)
-		return nil, res.Err
-	}
 	if res := admit("G2-candidate-loop", req); res.Verdict != Pass {   # ← 其余挂点保留（一处一变异）
 		return nil, res.Err
 	}
MUT_COVERED M-A files=1 patch_bytes=576

# 负样本 1：施加入口什么都不改 ⇒ 前置断言必须红
$ bash scripts/mut/X-NOOP.sh "$WT"   # 脚本体只有 `true`（X- 前缀 = 演示用伪变异，不在 55 条清单内）
MUT_NOT_APPLIED X-NOOP
EXIT=1

# 负样本 2：锚点已不存在（同一变异二次施加）⇒ 施加入口必须红，不许静默跳过
$ bash scripts/mut/M-A.sh "$WT"      # 第二次
MUT_ANCHOR_COUNT M-A=0（必须恰好 1 个锚点）
MUT_APPLY_FAILED M-A
EXIT=1
```

**总则（AGENTS.md 规则 3 / 3b / 4，逐条硬约束）**：

- 每条变异**先 `go build` 确认变异体编译通过**：命令原文
  `CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./...`；编译失败时 `grep "^ok "` 无输出会被
  误读成「没抓到」，必须区分 `[build failed]` 与「真红」，不得把前者算作活性证据。
- **每个变异都有可编译落点与指定失败断言**：原 M-A ~ M-W 的「变异」列即单点可删 / 可改的生产落点
  （保留函数签名与调用参数，`go build ./...` 返回 0），「期望变红」列即指定失败断言（T 编号 / 子用例 +
  `--- FAIL`）；R3 新增 M-X 起在行内同时写明 **可编译落点** 与 **指定失败断言**，M-T/M-U/M-V 已由
  T31/T32/T33 已配正式编号用例。编译不通过的变异体一律不计入活性证据，**不许用「跑绿」代替「删掉就红」**。
- 变异必须在 `git worktree --detach` 里跑（`git worktree add /tmp/mut --detach <commit>`），
  **不在共享工作区原地 `cp`**（AGENTS.md 规则 4）；所有 `go test` 带 **`-count=1`**（P7b 实测 `ok (cached)` 是假绿）。
- **一处一变异**：v2 合并的两调用点变异已拆为 M-C1 / M-C2，下限补足 / 超量截断拆为 M-U / M-V，
  同函数多调用点各自成条（QA P1-4）；一次删两个调用点的变异无效。
- **「删掉它就红」是活性唯一判据**：不许写「N 例穷举 ⇒ 守卫被钉住」（AGENTS.md 规则 3）；
  `wantClean: true` 只证明「代码如我所写」；符号存在不等于行为有效，变异要落在真实调用 / 副作用上。

**R13/R8 锚点实测（2026-12-09，抽 4 条；`grep -c` 原样输出）**：

```bash
cd /Users/zmb/study/RSIPlateform
# §7.3 的 39 条 M 行里，带 `internal/**.go` 路径的行数（R13 前是 17）
awk '/^### 7\.3 /{on=1} /^### 7\.4 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | grep -c 'internal/[a-z/_]*\.go'
# M-A：锚点是 P2 新增（今日必须 0）；落点函数 `(*Runner).Run` 必须唯一存在（今日 1）——脚本的 F= 路径今天就对
grep -c 'admit("G1-config-branch"' internal/agent/agent.go
grep -cE '^func \(r \*Runner\) Run\(' internal/agent/agent.go
# M-T / M-AG / M-AB / M-AD / M-U：既有代码锚点，今天必须 == 1
grep -c 'adapter.ResetConfiguration(actx, baselineConfig)' internal/optimizer/engine.go
grep -c 'func (r \*Repository) SaveRegistryProgram(row \*model.ProgramRegistry) error {' internal/store/repository.go
grep -c 'starrocks.DefaultProgram(),' internal/adapter/bootstrap/programs.go
grep -c 'ID: "go-demo", Name:' internal/controlplane/programs.go
grep -c 'floor := lim.CandidateFloor(n)' internal/agent/agent.go
```

原始输出：

```text
39
0
1
1
1
1
1
1
```

即：**39/39 条 M 行都有 `internal/**.go` 落点**（R13 前 17）；**5 条既有锚点全部恰好 1**（M-T / M-AG / M-AB / M-AD / M-U）；
**M-A 的两段如实分开**：锚点 `admit("G1-config-branch", req)` 今日 **0**（P2 新增，施工后必须 1，由 `MUT_ANCHOR_COUNT` 守），
落点函数 `^func (r *Runner) Run(` 今日 **1**（证明脚本要改的文件/函数今天就唯一存在）。

**R14/A3 锚点地板检查（2026-12-09，全部 55 条逐条实测；命令原文见下，输出原样贴出）**：

```bash
# 从 §7.3 表格逐行抽 (M, 路径, 锚点) 后，对每条在 BASE 上数锚点出现次数（M-N 有 2 个路径 ⇒ 56 次调用）
while IFS=$'\t' read -r M P A; do
  [ "$M" = "M" ] && continue
  N=$(git show "340bd50:$P" 2>/dev/null | grep -cF -- "$A")
  printf '%s %s\n' "$M" "$N"
done < /tmp/p2-r14-anchors.tsv
```

原始输出（**56 行**，`M-N` 走两个文件各一行）：

```text
M-A 0
M-B 0
M-C1 0
M-C2 0
M-D 0
M-E 0
M-F 0
M-G 0
M-H 0
M-I 0
M-J 0
M-K 0
M-L 1
M-M 1
M-N 0
M-N 0
M-O 0
M-P 0
M-Q 0
M-R 1
M-S 1
M-T 1
M-U 1
M-V 1
M-W 0
M-X 0
M-AK 0
M-AL 0
M-Y 0
M-AJ 0
M-Z 1
M-AA 1
M-AB 1
M-AC 0
M-AD 1
M-AE 0
M-AF 0
M-AG 1
M-AH 1
M-AI 0
M-AM 0
M-AN 0
M-AO 0
M-AP 0
M-AQ 0
M-AR 0
M-AS 0
M-AT 0
M-AU 0
M-AV 0
M-AW 0
M-AX 0
M-AY 1
M-AZ 1
M-BA 1
M-BB 1
```

即：**17 条「既有·今日 1」全部 == 1**（`M-L` / `M-M` / `M-R` / `M-S` / `M-T` / `M-U` / `M-V` / `M-Z` / `M-AA` / `M-AB` / `M-AD` / `M-AG` / `M-AH` / `M-AY` / `M-AZ` / `M-BA` / `M-BB`），
**38 条「新增·今日 0」全部 == 0**（P2 尚未施工 ⇒ 预期就是 0，施工后由 `MUT_ANCHOR_COUNT == 1` 兜底），
**零条与声明不符**。R14 新增的 16 条里 `M-AT`（`evolution_version`）与 `M-AV`（`prerecheckCapability`）两条的**字面量**依赖实现命名
（§5 只写成「独立行版本列（如 …）」与「能力名带版本」），今日 == 0 是必然，施工时必须按实现改名后再施加（见 §7.3「R14/A3」备注）。

### 7.4 对照变异

在 `main`（无 P2）上跑 T10–T16、T20：应编译不过或断言失败；在 P2 分支上应全绿。若在 `main` 上也绿 ⇒ 用例没打到门禁。R4 / R5 生成完整执行命令时，须按 §7.2 / §7.2.1 / §7.2.2 的 **`package` + `TestXxx/sub` 身份**展开（T 编号清单 ≠ Go 测试身份数 ≠ 子用例数 ≠ 前端用例数，**裁定 3**），不得只按编号数拼正则。

**F1 三路证据索引（修 F1/F2 错形态代证，供 §9 判据 9 消费）**：

| 路 | 正确用例 + 单点变异 | 错形态代证（禁止） |
|---|---|---|
| ① 真实支线拒绝 | **T13 `TestRulePathRejectedBeforeCandidateCreated` + M-C1/M-C2** | 不得用 F2 的 G1 零模型调用用例 / agent 配置支线 G2 变异 |
| ② 完整四查 | **T13 `TestRulePathRejectedBeforeCandidateCreated` / `TestRulePathRejectedBeforeBudget` + M-C1/M-C2** | T10 是 **G1（F2）零模型调用**、M-B 是 agent 配置支线 G2，都是 F2 形态；**F1 的「完整四查」不得配这两个 F2 证据** |
| ③ 高层事实防御测试 | T20 的 F1 形态 + M-F（日志标注「防御测试，不是生产观测」） | 不得宣称 F1 自然产生超天花板候选 |

> **F1 固定 L1**：`L1` 是值域下界，**没有合法的「低于 L1 天花板」夹具**；**不得用 `SCOPE_NOT_ALLOWED` 代证 `LEVEL_ABOVE_CEILING`**（§3.4.4 / §12.3 Q2）。
> §9 判据 9 的 F1② 表格现仍把 F2 的 T10 与 M-B 配给 F1，属错形态代证；R4 重写 §9 时按本表改为 **`T13 + M-C1/M-C2`**，R3 只改 §6 / §7 / §11，不越界改 §9。

补充三条（QA P0-8 / §12.2.2 #7）：

- **五形态按 `form_id` 集合身份断言，不按计数**：F1–F5 五个 `form_id` 必须逐格齐备且值域精确匹配
  （防「等量替换」——少一格、多一格凑出同样 5 条仍应红）；计数型判据不算覆盖。
- **「任一格未验证 ⇒ 不 ACCEPTED」**：五形态矩阵任意一格没有独立原始输出（含 Run A 正向对照 + Run B 拒绝
  副作用计数），整批不得标 ACCEPTED，不许靠人数齐、不许靠「其余格绿」推断。
- **R8 人工逃生口不许留**：对照变异与矩阵验收不得保留「某人看一眼即可视为验证」的人工通道；
  §12.2.2 #7 的「缺一格即未完成」必须落成上面两条机器可判的断言。

---

## §8 施工顺序

> **本节是 P2 TDD 的施工顺序计划，不是「已完成」的施工记录**。P2 当前未施工、未合并、未标 ACCEPTED；
> 每个 PR 结尾**必须**贴 §7.1 的必跑命令与 `=== RUN` 计数原始输出，缺原始输出即该 PR 未完成。
> **T 编号 / Go 测试身份 / 子用例 / 前端用例是四种不同计数单位**：本表「覆盖 T」列的 T 行共 **40 个**
> （§9.1 现行；R16 校正），展开 `package + TestXxx[/sub]` 后是 **130 个 Go 身份**（R16 实测；R9 时点为 92），
> **不得**把「40 个 T 行」写成「40 个 Go 测试」。
>
> **仓储列口径（全节统一）**：`program_registry` 的 `evolution_contract` 契约列与独立行版本列必须
> 一起加进 `SaveRegistryProgram` 的 `DoUpdates` 与 AutoMigrate，按「15 列原列集合 ＋ `evolution_contract`
> 契约列 ＋ 独立行版本列，按列名集合身份断言、不按计数（防等量替换）」核对（§12.4 R5 完成判据即
> 「原列集合＋契约列＋行版本列」口径）；**不按任何总数计数**（等量替换可绕过整数计数）；与 §13 自查-11 口径一致。
> §3.1 那句「`DoUpdates` 是手写 15 列（N13），不加 `evolution_contract` 就退化」是**局部口径真命题**，
> 只点出契约列、未提行版本列；本表按 R2 起权威口径补全契约列与行版本列，**不照抄 §3.1 的单列说法**（§3.1 已就地追加 R5 订正标注）。
>
> 三类「Q4」按轮次区分、不得混写：**§4 Q4**（生成处判据 + P2/P3 边界）、
> **§12.3 Q4**（F5 = 生成前支线门禁 + 两生成分支汇合后的完整终校，门禁数 **✓✓** 不是 ✓✓✓）、
> **§12.4 Q4**（五项声明字面量唯一落点，11 程序 / 10 Adapter 实例，按现有生产者分工，不得机械替换）。

| PR | 改动范围 | 覆盖 T | 覆盖 M | 必须同 PR 的原因 |
|---|---|---|---|---|
| **0 变异夹具（前置，不新增功能面）** | `scripts/mut/M-A.sh` … `scripts/mut/M-BJ.sh`（**63 个**，与 §9.0.1 的 63 行 M 一一对应；R12 时点 39 个 `M-A`…`M-AL`，R14/A3 加 16 个 `M-AM`…`M-BB`，R16 加 8 个 `M-BC`…`M-BJ`；示范见 §7.3「R12/S3 变异夹具」） | 无新增 T | 提供 **63 个 M 的施加面**（不含期望变红断言） | 判据 3 的**施加入口**必须先于任何 M 验收存在：没有它，`--detach` 的干净 worktree 上 `git diff` 必空 ⇒ 第一次迭代就 `NO_PATCH M-A` + exit 1，55 条变异一条都不执行（第 8 轮 BLK-1）；每个脚本须可独立 apply 且 `go build ./...` 通过 |
| **1 纯函数 + 能力契约 + 11 程序声明** | `internal/adapter/evolution.go`（新）、`program_decl.go`、`evolution_test.go`、`controlplane/programs.go`（9 demo 五项字面量 + 两转换函数）、`adapter/starrocks/programs.go`、`adapter/pulsar/programs.go`、`bootstrap/programs.go`、`tests/program_declaration_identity_test.go` | T1–T6 / T18 / T28 / T4 | M-F/G/H/I/J/O/P/X/Y/AK/AL/AB/AC/AD | 判定纯函数与声明字面量同源；T4 三合一（11 ID 集合 `unique==11` / 五项全合法 / 合法候选 PASS）一次配齐，否则「全判 `DECLARATION_INVALID` 而 T4 全绿」假绿；T28 补 T1 数字文案断言是 M-O 唯一可红落点；声明落点按 §12.4 Q4 |
| **2 契约持久化 + DB CAS + HTTP + 仓储列** | `model/program_registry.go`（契约 JSONB 列 + **独立行版本列** + AutoMigrate）、`store/repository.go:783`（条件 UPDATE、`DoUpdates` 按列名集合补齐契约列与行版本列）、`program_handler.go:177/:184/:663`、`admin.go:86` WARN、`evolution_handler.go`（新 3 端点）、`cmd/rsi-web/main.go`、`store/registry_cas_test.go`、`controlplane/evolution_handler_test.go`、`programs_registry_test.go` | T7 / T8 / T9 / T34 / T35 | M-K/L/M/AF/AG | 列与 `DoUpdates` 缺一即「插入成功、更新丢失」；CAS/ETag/两个 PUT 的「先 DB 后内存」写服务同源；428/412/409/403，契约 `Version`/`Hash` **不参与** CAS；仓储按「原列集合＋契约列＋行版本列、按列名集合身份」核对 |
| **3 三门禁 × 五形态 + 结构化事件 + 冻结注入链** | `agent/agent.go`（4 角色挂点）、`optimizer/engine.go`（2 角色）、`worker/executor.go:181`、`controlplane/runner.go` + 各 `*_evolution_test.go`、`source_gate_test.go`、`tests/evolution_matrix_test.go`、`admission_role_liveness_test.go`、`evolution_liveness_test.go` | T10–T17 / T20–T24 / T26 / T27 / T13 | M-A/B/C1/C2/D/E/N/W/AE | 五形态门禁 + 结构化事件必须一个 PR 评审否则「只保一格」半成品；7 角色 ID 必须作实参进真实调用并随 7 字段事件落库；逐门禁活性每角色独立夹具；F5 门禁数 **✓✓**（不是 ✓✓✓，§12.3 Q4）；G3 不断言 claim HTTP 为零 |
| **4 SkipRecord/过滤截断可见性/既有防线** | `optimizer/skip_record_test.go`、`tests/candidate_visibility_test.go`、`agent/candidate_count_test.go`、`optimizer/rollback_test.go` + 对应生产落点 | T25 / T29 / T30 / T31 / T32 / T33 / T26 | M-Q/R/S/T/U/V/Z/AA/AJ | 拒绝事件 `candidate_id` ↔ SkipRecord 的**独立观测链**与过滤/截断可查询记录同源；删写入或删 emit 必须直接破坏对账；被拒数**禁止用预算恒等式反算** |
| **5 JobSpec 4 包装入口 + 三组结构** | `worker/job.go`、`agent.go:893`、`worker/adapter_identity.go:151`、`controlplane/job_spec_source.go:182/:218`、`runner.go:814`、`tests/job_spec_wrappers_test.go` | T15 / T36 | M-N/AH | 4 入口必须同时填齐 `FrozenContract`/`AdmissionFacts`/`PayloadBinding`，只改一处即 T36 子用例红；**按字段名集合身份、不按计数**；基础构造唯一 `worker.NewJobSpec` |
| **6 旧 worker 阻断（并入 P2）** | `worker/worker.go:225`、`worker/client.go`、`worker/claim_version_test.go` | T37 | M-AI | 与 G3 的 F3 覆盖互为正确性前提（老 worker 静默忽略新字段 ⇒ 门禁写好但不跑）；不得拆出后补、不得标已完成；判据 8-B 单独结果行 |
| **7 API + 前端 + Chrome 有头三态** | `evolution_handler.go`/3 路由、`web/src/api/types.ts`、`api/client.ts`、`ProgramPage.tsx`、`evolutionAdmission.ts`（新）、`evolutionAdmission.test.ts`（新） | T19 / T34 端点消费 / 判据 5 | — | 前后端同 PR；Chrome 有头三态截图 + innerText dump 需真实端点齐备；③ 明确标注「路由拦截构造，不冒充真实后端」；UI/API 必须展示拒绝原因，未声明/未校验不渲染成通过 |
| **8 计划状态/阶段报告/全文收口** | 无新增 T/M；§8 本体、§0/§10/§11/§12–§14 说明与历史标注、17 项结果栏 | — | — | 不得标 ACCEPTED、#246 保持 OPEN；**R6 架构师第 4 轮 / R7 QA 第 4 轮对同一最终正文都判可施工才开放 P2 TDD** |

**覆盖校验（无遗漏）**：**T1–T37 全部 37 个 T** 覆盖（PR1 T1–T6/T18/T28；PR2 T7/T8/T9/T34/T35；
PR3 T10–T17/T20–T24/T26/T27/T13；PR4 T25/T29–T33/T26；PR5 T15/T36；PR6 T37；PR7 T19/T34）；
**63 个 M 编号（M-A…M-BJ）**全部覆盖（M-A…M-AL 见各 PR「覆盖 M」列；R8 加 `M-AK` 落 PR1，R9 加 `M-AL` 落 PR1——与 `M-AK` 同文件 `internal/adapter/evolution.go`；**R14/A3 加 `M-AM`…`M-BB` 16 条**，落 PR1–PR6 对应生产文件：`agent.go` / `engine.go` / `evolution_handler.go` / `evolution.go` / `repository.go` / `worker.go` / `admission_event.go` / `adapter_identity.go` / `job_spec_source.go` / `job.go`；**R16 加 `M-BC`…`M-BJ` 8 条**，落 PR1 的 `internal/adapter/evolution.go` 7 条与 PR3 的 `internal/agent/agent.go` 1 条）；**11 程序**（PR1）；**4 入口**（PR5）；
**F1–F5 五形态**（PR3 + §9 判据 9）；**三门禁**（PR3）；**CAS**（PR2）；**SkipRecord 独立观测**（PR4）；
**旧 worker 阻断**（PR6）；**前端三态**（PR7）均**无遗漏**。**PR0 不新增 T / M 编号**，只提供 63 条变异的可执行施加面（`scripts/mut/<MUT>.sh`），供 §9.1 判据 3 循环调用。

---

## §9 验收判据

> **R4 定稿口径**：本节按 R0–R3 已冻结的 §3.2/§3.3/§3.4、§4、§5、§6、§7 与 §12.3 Q1–Q7、§12.4 R4 完成口径整体重写，
> 只定义结项取证程序，不改变任何设计语义。**P2 当前未施工 ⇒ 9 条结果栏一律 `❌ 未取证`**；
> 任一判据缺原始输出 ⇒ 该条记 ❌ ⇒ 整批不 ACCEPTED。结果栏只接受 ✅/❌ + 原始输出；
> 用四字结论代替原始输出 ⇒ 该条记 ❌。所有命令按章节标题 / 文件路径定位，**不写漂移行号**；
> 所有数字附完整命令原文（含 `-c` / `-E` / `-n` 等 flag）与原始输出块。
> 取证程序必须保存被测进程退出码，不得只看 `tee` / 管道末端退出码：
> `false | cat; echo PIPELINE_EXIT=$?` 实测 `PIPELINE_EXIT=0`（原始输出见 9.1 判据 1）。

### 9.8 P2 的 ACCEPTED 判定拓扑（R14 确立 · R15 修回归）

> 编号接 9.7；**位置故意放在 §9 开头**（先读拓扑、再看单条判据）。本节**只改「哪几条能承重」**，不改任何判据的取证程序。

P2 的 ACCEPTED **只**由以下**二条**共同决定（R15 诚实降级：三锚 → 二锚）：

| # | 锚 | 类型 | 为什么它能承重 |
|---|---|---|---|
| 1 | **判据 3** | 关系量（A 绿 ∧ A−X 红） | 唯一「伪造成本 = 真做对成本」的判据：它要求存在一处**生产代码**删除使指定测试变红。空实现给不出这个见证。 |
| 2 | **结构锚** | 存在性 | §9.3 章节守卫 `GUARD_OK True` / `go build ./...` / `corehygiene status=PASS`。 |

**判据 2 降为「前置闸门」**：它只作**负向否决**（不通过则一票否决），**不得作为任何 ✅ 的正面依据**。
理由：它只能证明「某进程输出了 run/pass」，不能证明断言被执行（R13 已如实承认这一点）。

**判据 9 的 DB `diff -u` 降为「闸门」（R15，与判据 2 同级）**：同样只作**负向否决**，**不得作为任何 ✅ 的正面依据**。
R14 把它列为「两侧独立计算」的第二锚是**错的**：导出侧由 `emitAdmissionEvent`（`internal/controlplane/admission_event.go`，施工方生产代码）写，
夹具侧由 `tests/evolution_liveness_test.go`（施工方测试代码）写，**两侧同源、同一 PR**，不构成独立计算；
它当前的红/绿实际由 M-AE / M-AJ 驱动 ⇒ 又踢回判据 3，是判据 3 的影子。

> **P2 的对抗性证据只有一条：判据 3。** 判据 9 的 DB 导出与夹具投影**两侧均由施工方产生**
> （`internal/controlplane/admission_event.go` 与 `tests/evolution_liveness_test.go`，同一 PR），不构成独立计算；
> 它当前的红/绿实际由 M-AE / M-AJ 驱动，即判据 3 的影子。**诚实的二锚，好过虚张的三锚。**

**二条锚的机器判定（缺任一条 ⇒ 不得 ACCEPTED）**：判据 3 = `VERDICT=✅ 63/63` 且退出码 0；结构锚 = `GUARD_OK True` +
`go build ./...` 退出码 0 + `corehygiene` 唯一一行 `status=PASS`。判据 2 与判据 9 的 ✅ **都不进这张表**
（一个连「断言被执行」都证明不了，一个不是独立计算）。

**冻结对象（不可由施工方修改）**：§9 判定脚本（本规格内的代码块）/ 各判据的夹具生成器 /
**`scripts/mut/` 在 PR0 落地后的增量**。

> **R15 修正（架构师 BLK-1：冻结物与施工产物互斥）**：`scripts/mut/` **不**是冻结对象——它是 **PR0 的施工产物**
> （§5:1255「`scripts/mut/<MUT>.sh`（**新，55 个**）」）；受冻结约束的是「**PR0 落地后的增量**」。
> R14 曾把 `scripts/mut/` 同时声明为「冻结工件」（:2131）与「施工产物」（§5:1255），两条互斥：施工方按 §5/§8 造出入口
> ⇒ `git diff --stat … -- scripts/mut` 非空 ⇒ `FROZEN_ARTIFACT_MODIFIED` 当场红 ⇒ **ACCEPTED 恒不可达**；
> 不造 ⇒ 63 条变异一条都跑不了。这是「恒红」而非「安全」。故本节把 `scripts/mut/` 的语义定为
> **「创建完之后不许动」**，不是「不许创建」。实测见下（同一 clone、同一份合规施工：R14 口径红 / R15 口径绿）。

**`AFTER_BASE` 的取值与校验（R15 修正，架构师 BLK-1b：原文从未赋值 ⇒ 缺省恒绿）**：R14 只用散文写「`AFTER_BASE` = P2 施工开工 BASE」，
`grep -n 'AFTER_BASE *='` 在原文**无任何赋值**；空缺省跑时 `"$AFTER_BASE".."$AFTER"` = `""..""` 是 git 的空操作 diff
（stdout 空、错误进 stderr、`test -z "$(…)"` 恒真）⇒ **什么都不做即 `FROZEN_OK`**。这与 R13 立法「零 env 开关」是同一类缺陷，
且 §9.8 自己违反了 §9 的 env 纪律。`AFTER_BASE` 必须是 **PR0 落地后的那个提交 sha**，由验收方开工第一件事落盘并写进 PR #246 描述；
本节**不提供默认值**，变量缺失 / 为空 / 等于 `AFTER` 一律红：

```bash
# R15：AFTER_BASE 必须是 PR0 落地后的那个提交 sha，由验收方在开工第一件事落盘并写进 PR #246 描述。
#   本节**不**提供默认值：变量缺失 / 为空 / 等于 AFTER 一律红（R13/R2 的零 env 纪律同样适用本节）。
AFTER_BASE="<PR0 提交 sha，验收时逐字填入>"
AFTER="${AFTER:?AFTER 未设置}"
test -n "$AFTER_BASE" || { echo "AFTER_BASE_UNSET"; exit 1; }
test "$AFTER_BASE" != "$AFTER" || { echo "AFTER_BASE_EQ_AFTER"; exit 1; }
git cat-file -e "$AFTER_BASE^{commit}" 2>/dev/null || { echo "AFTER_BASE_INVALID"; exit 1; }
# 基线不许选晚了：AFTER_BASE..AFTER 之间必须**确有** `scripts/mut` 提交，否则说明把基线放在了改动之后（这正是缺陷 1 的作弊口）
test -n "$(git log --oneline "$AFTER_BASE".."$AFTER" -- scripts/mut 2>/dev/null)" || { echo "NO_MUT_COMMITS"; exit 1; }
for p in docs/governance/p2-design.md; do
  test -z "$(git diff --stat "$AFTER_BASE".."$AFTER" -- "$p")" || { echo "FROZEN_ARTIFACT_MODIFIED $p"; exit 1; }
done
echo FROZEN_OK
```

**R15 删除 `_test.go` 冻结断言（架构师 BLK-2：必然误杀合规施工）**：R14 的
`git diff --stat "$AFTER_BASE".."$AFTER" -- '*_test.go' ':!*p2_*' | grep -q . && { echo 'FROZEN_TESTS_MODIFIED'; exit 1; }`
**已删除**，理由（全部实测）：

- `git ls-files | grep -c 'p2_.*_test\.go'` = **0**（全仓无任何 `p2_` 前缀测试文件）⇒ `:!*p2_*` 排除的是**空集**，是死分支；
- §5 强制新建**至少 15 个非 `p2_` 前缀**测试文件（`internal/adapter/evolution_test.go`、`tests/evolution_matrix_test.go`、
  `controlplane/evolution_handler_test.go`、`internal/store/registry_cas_test.go`…）⇒ 该断言对**任何**合规施工**必然**触发
  `FROZEN_TESTS_MODIFIED`（实测 EXIT=1）；
- 它**挡不住真攻击**：改 `_test.go` 伪造证据由判据 3 的 `EVIDENCE_TEST_MUTATED`（+ R15 新增的 `INDEX_FLAG_SET`）在**施加时**拦；
- 结论：**保留即恒红，删除不损失覆盖**。

**R15 原样实测**（2026-12-09，`git clone` 到 `/tmp/r15clone`，`01b88e8` 起两个临时提交：`17e265d` = PR0 落地
`scripts/mut/M-A.sh`；`c9599a0` = 施工提交加 `scripts/mut/M-{B,C,D,E}.sh` + `internal/adapter/evolution_test.go`；
两个 sha 只存在于该临时 clone、不入任何远端）：

```text
# ① 缺陷 1 双口径（同一 clone、同一份合规施工）
$ AFTER_BASE=01b88e8 bash gate.sh /tmp/r15clone c9599a0 old      # R14 口径，「scripts/mut 是冻结物」
FROZEN_ARTIFACT_MODIFIED scripts/mut
EXIT=1
$ AFTER_BASE=17e265d bash gate.sh /tmp/r15clone c9599a0 new      # R15 口径，「PR0 之后增量不许动」
FROZEN_OK
EXIT=0
# ② 缺陷 2 四条负样本 + 一条补充（R15 口径，AFTER=c9599a0）
$ AFTER_BASE=""   …                                              # 对照：R14 口径同输入 = FROZEN_OK / EXIT=0
AFTER_BASE_UNSET
EXIT=1
$ AFTER_BASE=c9599a0 …                                           # 等于 AFTER
AFTER_BASE_EQ_AFTER
EXIT=1
$ AFTER_BASE=deadbeefdeadbeefdeadbeefdeadbeefdeadbeef …
AFTER_BASE_INVALID
EXIT=1
$ AFTER_BASE=17e265d …                                           # 正常：PR0 提交 → 施工提交
FROZEN_OK
EXIT=0
$ AFTER_BASE=c9599a0 … AFTER=0cd83f3                            # 补充：基线选晚了（之后只有 doc 提交）
NO_MUT_COMMITS
EXIT=1
# ③ 缺陷 3（R14 那条已删的断言，在 01b88e8 上复现）
$ git ls-files '*_test.go' | wc -l            → 471
$ git ls-files | grep -c 'p2_.*_test\.go'     → 0
$ git diff --stat 01b88e8..c9599a0 -- '*_test.go' ':!*p2_*' | grep -q . && echo FROZEN_TESTS_MODIFIED
FROZEN_TESTS_MODIFIED        # 只新增 internal/adapter/evolution_test.go 一个合规测试文件即触发
```

注意 `docs/governance/p2-design.md` **仍**在冻结路径里：`AFTER_BASE..AFTER` 之间它一旦被改就 `FROZEN_ARTIFACT_MODIFIED`，
即「施工方不许改 §9」。R14 本身是改规格的轮次，用它自己前后的提交跑必然红——这不是缺陷，正是这条断言的意思。

**§6 是否需要体现「判据 2 / 判据 9 降级」？——不需要**：§6 的 19 行是 **P2 行为变化**（变强 / 不变 / 变松），两条降级都属**验收拓扑**、
不改任何行为；故 §6 一行不动，`19 12 7 0` 的现场复跑值不变（本 STEP 未改 §6）。

**必须如实声明（D-6，不美化）**：

1. **章节守卫只做节级集合比较**：§9.3 的守卫把正文按 `^## ` 切成节、比对「哪些节变了」并断言 ⊆ `ALLOWED`，
   而 `ALLOWED` 里就有 `'## §9 验收判据'`（见 §9.3 守卫代码块的 `ALLOWED = {…}` 那一行）⇒ §9 改了也只算「变了一节、但被允许」。
   它**不覆盖 §9 内部判据代码的语义**：把判据 3 的 55 改成 5、把 `EXPECTED_DESIGNATED_SHA256` 换成别的值、把 designated 换成
   省力集合，**守卫照样 `GUARD_OK True`**（R14 现场实测见下）。

2. **`verifier_sha256` 目前没有任何绑定（实测 `NO_VERIFIER_SHA_BINDING`）**：

```bash
git grep -n 'verifier_sha256' -- '*.go' '*.sh' '*.py' scripts | wc -l    # → 0
grep -c 'verifier_sha256' docs/governance/p2-design.md                   # → 0
```

   即：**验收协议自身（§9 判定代码）可在两轮之间被全文改写而不触发任何守卫** —— 判据 3 / 判据 9 的代码只靠人读 PR diff 守。

3. **本节的补偿不是机器强制（如实记为残余风险）**：把 §9 代码块的 sha256 写进 PR #246 描述，下一轮验收时人工比对；
   人工比对可被跳过、可被贴错，**不得**当作 ✅ 依据：

```bash
python3 - <<'P2PY'
from pathlib import Path
import hashlib
lines = Path('docs/governance/p2-design.md').read_text().splitlines()
i = lines.index('## §9 验收判据'); j = lines.index('## §10 风险与诚实标注')
inside, blocks, cur = False, [], []
for line in lines[i:j]:
    if line.startswith('```'):
        if inside:
            blocks.append('\n'.join(cur)); cur = []
        inside = not inside
        continue
    if inside:
        cur.append(line)
print('S9_CODE_BLOCKS=%d S9_CODE_SHA256=%s' % (
    len(blocks), hashlib.sha256('\n\x00\n'.join(blocks).encode()).hexdigest()))
P2PY
```

   R14 时点实测：`S9_CODE_BLOCKS=103` / `S9_CODE_SHA256=5d16f954a836e1d9a67fb254163ab006339b480f5d2d3d64edadca445c3fd28a`（口径：按行扫描 §9 切片，``` 成对内的内容逐块收集、
   块间以 `\n\x00\n` 连接后取 `sha256`；**正文文字改动不影响该值，只有 §9 内的代码块被改才变**——算法自测：同一份样本只改节内散文 ⇒ 值不变、
   改节内代码块 ⇒ 值变，两个方向都实测过）。**R15 起该值已变**（判据 3 加了 `INDEX_FLAG_SET` 代码块、§9.3 允许集加了 `## §10`、守卫加 `set -eu` fail-closed）：
   `103 / 4da6f191faab9efad8f063b134d3a0f95fee719c934224e8f1716b19ba4176be`，见 §10 R13 的现场实测；**R16 起该值已变**（§9.1 D/C hybrid + 130 身份 + `M-BC`…`M-BJ`）：`103 / c1fec28475723f42b852da6cf6da9427ebbfe6456ac8c35188f3ca3d6769b54b`；4da6f19… 是 R15 历史值、5d16f9… 是 R14 历史值，不得当作现值比对。

**R14 收口时守卫在本节落地后的判定行**（`GUARD_BASE=340bd50`，`bash` 实跑退出码 0）。**只列判定行**：其余 stdout 是
`GUARD_BASE` / `wc -l` 行数 / §9§10 章节行号 / `HEAD` sha / `git log` 列表 / `git diff --stat` / `git status`，
它们随正文追加与提交推进而漂移、且不是守卫判据 ⇒ 不在此贴（完整 stdout 逐字贴在 R14 结项报告，含 `f049c54` 时点）：

```text
CHANGED ['## §11 与四条硬约束的逐条对账', '## §5 逐文件改动清单', '## §7 测试与变异清单', '## §8 施工顺序', '## §9 验收判据', 'PREAMBLE_TITLE']
IDENTICAL ['## §0 元信息：数字口径与复现命令', '## §1 目标与非目标', '## §10 风险与诚实标注', '## §12 外部评审原文', '## §13 v1→v2 返工记录（逐条处置）', '## §14 v2 不可施工判定（三方独立会合，2026-12-08）', '## §2 现状判定链（base 逐行核实）', '## §3 目标设计', '## §4 七问的唯一结论（R1 整体重写 · 与 §3.2.0 / §5 同一套接线口径）', '## §6 判据增删对照表', 'PREAMBLE_BODY']
OUT_OF_SCOPE []
GUARD_SECTIONS_OK True
S12_DIFF_LINES=0
S11_UNKNOWN_ALL=[]
S11_UNKNOWN=0
S11_BARE_M=0
BODY_BARE_M=0
S92_ROWS=9
GUARD_OK True
```

注意 `CHANGED` 里**含 `## §9 验收判据` 却照样 `GUARD_OK True`** —— 这就是第 1 条如实声明的现场证据：守卫放行的是「节被改过」这件事，
不是「§9 内部代码语义没变」。另：`## §12` / `## §13` / `## §14` / `PREAMBLE_BODY` 全在 `IDENTICAL` 里（封印区逐字未动）。

### 9.0 数字口径与复跑命令（写数之前现场重跑，不按记忆）

```bash
grep -nE '^## §9 |^## §10 ' docs/governance/p2-design.md
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{n++} END{print n}' docs/governance/p2-design.md
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u | wc -l
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{n++} END{print n}' docs/governance/p2-design.md
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u | wc -l
grep -oE 'M-[A-Z]+[0-9]*' docs/governance/p2-design.md | sort -u | wc -l
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++; else if($0~/变松/)l++} END{print n,s,e,l+0}' docs/governance/p2-design.md
sed -n '158,281p' internal/controlplane/programs.go | grep -cE 'ID:[[:space:]]*"[^"]*-demo"'
grep -cE '\{ID: "[a-z]+-demo"' internal/controlplane/programs.go
sed -n '/^func Instances/,/^}/p' internal/adapter/bootstrap/bootstrap.go | grep -c "New("
python3 - <<'PY'
from pathlib import Path
import re, json
p = Path('internal/controlplane/programs.go').read_text()
body = p.split('func builtinPrograms() []programDef {', 1)[1].split('\n}\n', 1)[0]
ids = re.findall(r'\bID:\s*"([^"]+)"', body)
for name in ('starrocks', 'pulsar'):
    s = Path('internal/adapter/' + name + '/programs.go').read_text()
    ids += re.findall(r'\bID:\s*"([^"]+)"', s)
print('program_ids', json.dumps(sorted(ids)), 'total', len(ids), 'unique', len(set(ids)))
PY
awk '/^#### 3\.4\.1 /,/^#### 3\.4\.2 /' docs/governance/p2-design.md | grep -c '^| `G[123]-'
awk '/^type JobSpec struct \{/,/^\}/' internal/worker/job.go | grep -cE '^[[:space:]]+[A-Z][A-Za-z]+[[:space:]]'
git grep -n "func NewJobSpec" -- internal/worker/job.go
git grep -nE 'func \(r \*Runner\) candidateJobSpec|func \(s \*RegistryJobSpecSource\) BuildJobSpecForRun|func remoteJobSpec|func NewJobSpecWithAdapter' -- 'internal/**/*.go' ':!*_test.go' | wc -l
grep -n 'addr := ":8088"' cmd/rsi-web/main.go
grep -n 'api := r.Group("/api/v1")' internal/controlplane/router.go
sed -n '204,204p' internal/governance/corehygiene/cmd/corehygiene/main.go
grep -nE '^func \(r \*Runner\) Run\(' internal/agent/agent.go
```

原始输出（第一条只用于按标题定位，行号随编辑漂移、不写入正文结论）：

```text
1580:## §9 验收判据
1914:## §10 风险与诚实标注
37
37
37
37
38
19 12 7 0
9
8
10
program_ids ["cpp-demo", "csharp-demo", "go-demo", "java-demo", "js-demo", "js-serve-demo", "php-demo", "pulsar", "py-demo", "rust-demo", "starrocks"] total 11 unique 11
7
15
internal/worker/job.go:121:func NewJobSpec(actx *adapter.Context, rs benchmark.RunSpec, wl benchmark.Workload, rounds int, req Requirements) JobSpec {
4
1468:	addr := ":8088"
15:	api := r.Group("/api/v1")
	fmt.Fprintf(w, "status=%s  违规 %d  依赖边 %d\n",
286:func (r *Runner) Run(goal *optimizer.Goal, actx *adapter.Context) (*optimizer.Report, error) {
```

现场实跑值（**不沿用 §9 旧账**；上方原始输出块是 R4 时点快照、保留为历史；R8 加 `M-AK`、R9 再加 `M-AL` 并新增 T2 子用例，M 类与 Go 身份见下「R9 现场重跑」）：§7 的 T 行 **37**、唯一 T 编号 **37**（T1–T37）；§7 的 M 行 **39**、唯一 M 编号 **39**（§7 表格正式编号，M-A…M-AL）；
全文 token 口径 `40` 比 39 多 1，多出的是 §7.2.2 已说明的**拆分前历史旧合称**（只存于 §12.2 / §13 历史原文与 §7.2.2 口径说明），
不在 §7 表格、不构成现行编号、不影响 §11 的 `comm -23`；**不许拿 40 改 39，也不静默删历史原文**。
§6 全表 `19 12 7 0` = **19 行 / 12 强 / 7 不变 / 0 变松**。
内置 demo 字面量 **9**（`sed -n '158,281p' … | grep -cE` 口径；窄 `grep -cE '\{ID: "[a-z]+-demo"'` 只到 **8**，漏多行 `js-serve-demo`，**不得再用**），
+ 2 个领域程序 = **11 个程序 ID `unique 11`**；`Instances()` 的 `New(` = **10 个 Adapter 实例**，三者不同源，**不许机械把 10 换成 11**。
角色 ID 清单 **7**（恒定断言「每角色恰好一次」，不是总数恒定）；`JobSpec` 原字段 **15**、`worker.NewJobSpec` 在 `job.go:121`、包装入口 **4**；
默认监听 `:8088`（`cmd/rsi-web/main.go:1468`）、API 前缀 `/api/v1`（`router.go:15`）、`status=` 落 `corehygiene/main.go:204`、
`(*Runner).Run` 在 `agent.go:286`（小写 `run` 零命中）。
**§9 判据 2 期望数按身份而非按 T 编号点数**：§9.1 判据 2 的期望表有 **40 个 T 行**；
按裁定 3 展开 `package + TestXxx[/sub]` 后是 **130 个 Go 身份**（R16 校正；T19 前端单列、T24/T28 复用既有身份各记 **0 个新增身份**；R9 时点为 92），
**T 编号数 ≠ Go 身份数 ≠ 子用例数 ≠ 前端用例数**。判据 3 的 M 清单由 §7.3 现场生成 **63 行**，
包含 M-A–M-AL（R9 及以前）、**R14/A3 的 M-AM–M-BB** 与 **R16 的 M-BC–M-BJ**，以及已配 T31/T32/T33 的 M-T/M-U/M-V。完整命令与原始输出见 9.0.1；步骤 8 守卫再复跑一次。
**本节不新增任何未复跑的数字。**

**R8 现场重跑（2026-12-09，B2 加 `M-AK` 后；命令与上方同口径，M 类数字全部 +1）**：

```bash
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{n++} END{print n}' docs/governance/p2-design.md          # → 37
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u | wc -l   # → 37
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{n++} END{print n}' docs/governance/p2-design.md   # → 38
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u | wc -l   # → 38
grep -oE 'M-[A-Z]+[0-9]*' docs/governance/p2-design.md | sort -u | wc -l   # → 39
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++; else if($0~/变松/)l++} END{print n,s,e,l+0}' docs/governance/p2-design.md   # → 19 12 7 0
awk '/^#### 3\.4\.1 /,/^#### 3\.4\.2 /' docs/governance/p2-design.md | grep -c '^| `G[123]-'   # → 7
wc -l docs/governance/p2-design.md
```

原始输出（R8 实测）：

```text
37
37
38
38
39
19 12 7 0
7
3357 docs/governance/p2-design.md
```

R8 实跑：**T 行 37 / 唯一 T 37**（不变）；**M 行 38 / 唯一 M 38**（`M-AK` 新增，R3 旧值 37 保留在 R4 快照块）；
**全文 token 39**（差值 1 = 历史旧合称，不变）；§6 汇总仍 `19 12 7 0`（`M-AK` 挂第 3 行，**行数不变**）；角色 ID 仍 7；
全文行数以现场 `wc -l` 为准（写完即漂，不写死在结论里）。

**R9 现场重跑（2026-12-09，加 `M-AL` + T2 子用例后；命令与上方同口径）**：

```bash
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{n++} END{print n}' docs/governance/p2-design.md          # → 37
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u | wc -l   # → 37
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{n++} END{print n}' docs/governance/p2-design.md   # → 39
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u | wc -l   # → 39
grep -oE 'M-[A-Z]+[0-9]*' docs/governance/p2-design.md | sort -u | wc -l   # → 40
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++; else if($0~/变松/)l++} END{print n,s,e,l+0}' docs/governance/p2-design.md   # → 19 12 7 0
awk '/^#### 3\.4\.1 /,/^#### 3\.4\.2 /' docs/governance/p2-design.md | grep -c '^| `G[123]-'   # → 7
wc -l docs/governance/p2-design.md
```

原始输出（R9 实测）：

```text
37
37
39
39
40
19 12 7 0
7
4104 docs/governance/p2-design.md
```

R9 实跑：**T 行 37 / 唯一 T 37**（不变）；**M 行 39 / 唯一 M 39**（`M-AL` 新增，R8 旧值 38 保留在 R8 快照块）；
**全文 token 40**（差值 1 = 历史旧合称，不变）；§6 汇总仍 `19 12 7 0`（`M-AL` 挂第 3 行，**行数不变**）；角色 ID 仍 7；
**Go 身份 92**（T2 新增子用例，见 §9.0.1 R9 重跑）；全文行数以现场 `wc -l` 为准。

**R14 现场重跑（2026-12-09，A3 加 `M-AM`…`M-BB` 16 条后；命令与上方 R9 块同口径，只有 M 类数字变化）**：

```bash
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{n++} END{print n}' docs/governance/p2-design.md          # → 37
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u | wc -l   # → 37
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{n++} END{print n}' docs/governance/p2-design.md   # → 55
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u | wc -l   # → 55
grep -oE 'M-[A-Z]+[0-9]*' docs/governance/p2-design.md | sort -u | wc -l   # → 56
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++; else if($0~/变松/)l++} END{print n,s,e,l+0}' docs/governance/p2-design.md   # → 19 12 7 0
awk '/^#### 3\.4\.1 /,/^#### 3\.4\.2 /' docs/governance/p2-design.md | grep -c '^| `G[123]-'   # → 7
wc -l docs/governance/p2-design.md
```

原始输出（R14 实测）：

```text
37
37
55
55
56
19 12 7 0
7
5566 docs/governance/p2-design.md
```

R14 实跑：**T 行 37 / 唯一 T 37**（不变）；**M 行 55 / 唯一 M 55**（`M-AM`…`M-BB` 16 条新增，R9 旧值 39 保留在上块）；
**全文 token 56**（差值仍 1 = 历史旧合称，**不许拿 56 去改 55**）；§6 汇总仍 `19 12 7 0`（16 条新变异挂已有判据行、
**§6 行数不变**）；角色 ID 仍 7；**Go 身份 92**（不变）；全文行数以现场 `wc -l` 为准（写完即漂，本块 5566 是插入本块前的时点值）。

### 9.0.1 判据 2 / 3 清单点数（写表之前现场重跑）

```bash
# R14/STEP3：§9.0.1 两个生成器也吃相对路径 —— 旧写法从别的 cwd 跑会**静默写出 0 行 tsv**
#   （python 段先报 FileNotFoundError，但 awk 段照样 `: > /tmp/p2-m-expected.txt`，下一段就以为「0 条变异」）。
#   故补与判据 3 同一套头：`REPO` + `cd` + `test -r`（`REPO_MISSING` / `SPEC_UNREADABLE` 二选一，不再留第二种存在性断言）。
REPO="/Users/zmb/study/RSIPlateform"
cd "$REPO" || { echo "REPO_MISSING"; exit 1; }
test -r "$REPO/docs/governance/p2-design.md" || { echo "SPEC_UNREADABLE §9.0.1-expected"; exit 1; }
python3 - <<'P2PY'
from pathlib import Path
import re
from collections import Counter
text = Path('docs/governance/p2-design.md').read_text()
m1 = re.search(r'^### 9\.1 九条判据（逐条证据要求）$', text, re.M)
m2 = re.search(r'^### 9\.2 逐条结果口径', text, re.M)
assert m1 and m2, '按标题定位失败'
s = text[m1.end():m2.start()]
table_lines = [l for l in s.splitlines() if re.match(r'^\| T[0-9]+ \|', l)]
rows = []
for line in table_lines:
    cells = [c.strip() for c in line.strip().strip('|').split('|')]
    t, pkg, ident_cell, count = cells[0], cells[1], cells[2], int(cells[3])
    # R9/B2：§9.1 表格 package 单元格写成 `./internal/store`（含反引号）；cells 只 strip 空白不够，
    # 必须再 strip('`')，否则 tsv 的 package 列带 0x60 ⇒ §7.1 case 恒 STORE_PKG_MISSING / go list 报 malformed import path。
    pkg = pkg.strip('`')
    tests = re.findall(r'`(Test[^`]*)`', ident_cell)
    for name in tests:
        rows.append((t, pkg, name))
    assert count == len(tests), (t, count, tests)
want = [(pkg, name) for _, pkg, name in rows if pkg != '—']
# R9/B2 断言：package 列绝不允许残留反引号（否则判据 2 的 130 身份 / 判据 3 的 63 条 M 全会因包名非法而失败）
assert not any('`' in p for p, _ in want), 'PKG_HAS_BACKTICK'
dups = [k for k, v in Counter(want).items() if v > 1]
print('EXPECTED_T_ROWS=' + str(len(table_lines)))
print('EXPECTED_GO_IDENTITIES=' + str(len(want)))
print('TABLE_SUM=' + str(sum(int([c.strip() for c in l.strip().strip('|').split('|')][3]) for l in table_lines)))
print('DUPLICATE_IDENTITIES=' + str(len(dups)))
Path('/tmp/p2-t-expected.tsv').write_text('\n'.join('\t'.join(r) for r in rows) + '\n')
P2PY
test $? -eq 0 || { echo EXPECTED_GEN_FAILED; exit 1; }
awk '/^### 7\.3 /{on=1} /^### 7\.4 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort > /tmp/p2-m-expected.txt
awk '/^### 7\.3 /{on=1} /^### 7\.4 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort | uniq -d > /tmp/p2-m-duplicates.txt
printf 'EXPECTED_M_ROWS=%s\nEXPECTED_M_DUPLICATES=%s\n' "$(wc -l < /tmp/p2-m-expected.txt | tr -d ' ')" "$(wc -l < /tmp/p2-m-duplicates.txt | tr -d ' ')"
paste -sd' ' /tmp/p2-m-expected.txt
```

**R10/A5：指定用例表（designated）也现场生成（不再手写）**。旧写法里 `/tmp/p2-m-designated.tsv` 是手写、无生成命令 ⇒
判据 3 的「`exp ⊆ produced ⊆ produced ⊆ exp`」对任意观测到的失败集合都成立（循环论证：「39 条变异各自抓住**指定**用例」
退化成「各自抓到了一些用例」）。现在改为**从 §7.3 逐行抽取**：行内点名的 `` `TestXxx[/sub]` `` 作为**精确**指定（`exact=1`），
行内只写 T 编号的取该 T 的身份闭包（`exact=0`，粒度到 T，不细到子用例），并把行内出现的全大写失败码当作断言关键字。
**R14/STEP3b**：身份全集改从 **§9.1 表**现场抽（与判据 3 的 `EXPECTED_SET_SHA256` 同一套解析），**不再读 `/tmp/p2-t-expected.tsv`**
——该文件在 R14/STEP3 之后**已无任何生成者**，读它只会在干净环境 `FileNotFoundError`、或在有上一轮残留时静默读陈旧数据；
并新增不变量 `DESIGNATED_SHA256 == 5af64180…`（R16 值；生成器与判定端两个独立实现必须算出同一个 sha256）：

```bash
# R14/STEP3：与本文件上一个生成器同一套头（`REPO` + `cd` + `test -r`），不许再出现第二种存在性断言。
REPO="/Users/zmb/study/RSIPlateform"
cd "$REPO" || { echo "REPO_MISSING"; exit 1; }
test -r "$REPO/docs/governance/p2-design.md" || { echo "SPEC_UNREADABLE §9.0.1-designated"; exit 1; }
cat > /tmp/p2-designated-gen.py <<'P2PY'
from pathlib import Path
import re, hashlib
text = Path('docs/governance/p2-design.md').read_text()
# R14/STEP3b：期望身份集**只从 §9.1 表现场抽**（与判据 3 的 EXPECTED_SET_SHA256 / 判据 2 代码 ③ 段**同一套解析**）。
#   旧写法读 /tmp/p2-t-expected.tsv —— 判据 3 已不写它，只剩 §9.0.1 第一个生成器写一份「交叉核对产物」⇒
#   单独跑本段就 FileNotFoundError，且手上若有上一轮残留会**静默读陈旧数据**（同一个「读 /tmp 中转」缺陷换了个文件）。
m1 = re.search(r'^### 9\.1 九条判据（逐条证据要求）$', text, re.M)
m2 = re.search(r'^### 9\.2 逐条结果口径', text, re.M)
assert m1 and m2, 'S91_SLICE_NOT_FOUND'
t2ids, by_name = {}, {}
for line in text[m1.end():m2.start()].splitlines():
    if not re.match(r'^\| T[0-9]+ \|', line):
        continue
    c = [x.strip() for x in line.strip().strip('|').split('|')]
    pkg = c[1].strip('`')
    if pkg == '—': continue          # T19/T24/T28 复用既有身份（§9.1 记 0 个新增身份）⇒ 无新增身份可指定
    for name in re.findall(r'`(Test[^`]*)`', c[2]):
        t2ids.setdefault(c[0], set()).add((pkg, name)); by_name.setdefault(name, set()).add(pkg)
# R16：与判据 3 用**同一套 D/C hybrid 解析**（旧 explicit/loose 启发式不认识 D[m]/C[m]，且会把
#   行内描述性 `TestXxx` 当成指定身份 —— §9.1 校正成 130 后必然 assert 失败）。
want_set = {(pkg, name) for name, pkgs in by_name.items() for pkg in pkgs}
def parse_entry(mut, e, expected_only):
    e = e.strip()
    if not e or e == '—':
        return None
    i = e.rfind('/Test')
    assert i >= 0, 'BAD_DC_ENTRY %s %s' % (mut, e)
    p, n = e[:i], e[i+1:]
    if expected_only:
        assert (p, n) in want_set, 'D_NOT_IN_S91 %s %s/%s' % (mut, p, n)
    return (p, n)
s7 = text[text.index('### 7.3 变异清单'):text.index('### 7.4 对照变异')]
rows = [l for l in s7.splitlines() if re.match(r'^\| M-[A-Z]+[0-9]* ', l)]
D, C = {}, {}
for line in rows:
    cells = [c.strip() for c in line.strip().strip('|').split('|')]
    mut, cell = cells[0].split()[0], cells[1]
    mD = re.search(r'\*\*D\[m\]（P2 必红）\*\*：(.*?)<br>', cell, re.S)
    assert mD, 'NO_D_CELL %s' % mut
    D[mut] = {x for x in (parse_entry(mut, e, True) for e in re.findall(r'`([^`]+)`', mD.group(1))) if x}
    mC = re.search(r'\*\*C\[m\]（显式连带）\*\*：(.*)', cell, re.S)
    C[mut] = {x for x in (parse_entry(mut, e, False) for e in re.findall(r'`([^`]+)`', mC.group(1) if mC else '')) if x}
    assert D[mut], 'NO_DESIGNATED %s' % mut
out = []
for mut in sorted(D):
    kw = []   # 断言关键字由判据 3 从整格原文抽；本生成器只负责 (MUT, pkg, 身份) 三元组与 SHA
    for p, n in sorted(D[mut] | C[mut]):
        out.append('\t'.join([mut, p, n, '1', ';'.join(kw)]))
Path('/tmp/p2-m-designated.tsv').write_text('\n'.join(out) + '\n')
print('DESIGNATED_MUTS=%d DESIGNATED_ROWS=%d' % (len(D), len({(o.split('\t')[0], o.split('\t')[1], o.split('\t')[2]) for o in out})))
# R14/STEP3b 不变量：本生成器的三元组 sha256 **必须等于判据 3 的 EXPECTED_DESIGNATED_SHA256**
#   （两个独立实现算出同一个 hash，才证明「生成器」与「判定端」没有各说各话）。
#   口径与判据 3 逐字相同：`MUT\tpkg\t身份` 去重 → 字典序 → `\n` 连接 → sha256。
EXPECTED_DESIGNATED_SHA256 = '1624fca772cfd97ab11fce3110889dbb4faef2288987167d82487733da52d8a2'
triples = {(o.split('\t')[0], o.split('\t')[1], o.split('\t')[2]) for o in out}
sha = hashlib.sha256('\n'.join('%s\t%s\t%s' % t for t in sorted(triples)).encode()).hexdigest()
print('DESIGNATED_SHA256=%s' % sha)
assert sha == EXPECTED_DESIGNATED_SHA256, 'DESIGNATED_SHA_MISMATCH %s != %s' % (sha, EXPECTED_DESIGNATED_SHA256)
P2PY
python3 /tmp/p2-designated-gen.py || { echo DESIGNATED_GEN_FAILED; exit 1; }
cp /tmp/p2-m-designated.tsv /tmp/p2-m-designated.run1.tsv
# 确定性：再生成一次必须逐字节相同（否则「现场生成」不成立）
python3 /tmp/p2-designated-gen.py || { echo DESIGNATED_GEN_FAILED; exit 1; }
diff -u /tmp/p2-m-designated.run1.tsv /tmp/p2-m-designated.tsv || { echo DESIGNATED_NOT_DETERMINISTIC; exit 1; }
echo DESIGNATED_DETERMINISTIC
cut -f1 /tmp/p2-m-designated.tsv | sort -u | wc -l     # → 63（每条变异都有指定断言，无 NO_DESIGNATED；R10 时点为 39）
wc -l < /tmp/p2-m-designated.tsv                        # → 指定（MUT, 身份）行数
```

原始输出（**现行 · 唯一现行块**：R16 现场重跑，2026-12-10；数值来源=§9.1 身份集校正为 40 行 / 130 个 +
§7.3 改 D/C hybrid + 新增 `M-BC`…`M-BJ` 8 条 ⇒ `Go 130 / TABLE_SUM 130 / M 63 / DESIGNATED 621·177 / 二次生成 `DESIGNATED_DETERMINISTIC``。
R14 / R11 / R10 / R12 时点的旧值见下方历史快照，不再重复出块。上面两段生成器是 §9.0.1 现场执行的全部输出）：

```text
EXPECTED_T_ROWS=40
EXPECTED_GO_IDENTITIES=130
TABLE_SUM=130
DUPLICATE_IDENTITIES=0
EXPECTED_M_ROWS=63
EXPECTED_M_DUPLICATES=0
M-A M-AA M-AB M-AC M-AD M-AE M-AF M-AG M-AH M-AI M-AJ M-AK M-AL M-AM M-AN M-AO M-AP M-AQ M-AR M-AS M-AT M-AU M-AV M-AW M-AX M-AY M-AZ M-B M-BA M-BB M-BC M-BD M-BE M-BF M-BG M-BH M-BI M-BJ M-C1 M-C2 M-D M-E M-F M-G M-H M-I M-J M-K M-L M-M M-N M-O M-P M-Q M-R M-S M-T M-U M-V M-W M-X M-Y M-Z
DESIGNATED_MUTS=63 DESIGNATED_ROWS=621
DESIGNATED_SHA256=1624fca772cfd97ab11fce3110889dbb4faef2288987167d82487733da52d8a2
DESIGNATED_MUTS=63 DESIGNATED_ROWS=621
DESIGNATED_SHA256=1624fca772cfd97ab11fce3110889dbb4faef2288987167d82487733da52d8a2
DESIGNATED_DETERMINISTIC
63
621
```

即：**T 行 40 / Go 身份 130 / M 行 63 / M 重复 0**；designated 覆盖 **63 条变异 / 621 行（MUT, 身份）指定断言**（D∪C，177 个身份），
二次生成逐字节相同（`DESIGNATED_DETERMINISTIC`）——「每条变异都有一条**从 §7.3 抽出来**的指定断言」不再靠人写。

现行口径（**只此一块作数**）：**T 行 40 / Go 身份 130 / M 行 63（含 `M-BC`…`M-BJ`）/ M 重复 0**；
**D[m] 祖先闭包覆盖 130/130 身份**（R16 前 121/130，缺口与处置见 §7.3「R16」）；`/tmp/p2-t-expected.tsv` 与
`/tmp/p2-m-expected.txt` 由上述命令现场生成，**只作 §9.0.1 的交叉核对产物**——**R14/STEP3 起判据 3 不再读它们**
（三个输入全部现场 re-derive、与四个常量比对，见 §9.1 判据 3 末尾「R14/STEP3」；同一起点**判据 2 从 R13/R3 起也不再读
`/tmp/p2-t-expected.tsv`**：它从 §9.1 表格现场 re-derive 同一份期望集，见 §9.1 判据 2 代码 ③ 段），**不写死清单**。

**历史快照（R11 前的轮次，仅存档、不作现行口径；命令与上面完全相同，只有输入正文不同）**：

- **R4 时点（91 Go 身份 / 37 M 行）**：

```text
EXPECTED_T_ROWS=37
EXPECTED_GO_IDENTITIES=91
TABLE_SUM=91
DUPLICATE_IDENTITIES=0
EXPECTED_M_ROWS=37
EXPECTED_M_DUPLICATES=0
M-A M-AA M-AB M-AC M-AD M-AE M-AF M-AG M-AH M-AI M-AJ M-B M-C1 M-C2 M-D M-E M-F M-G M-H M-I M-J M-K M-L M-M M-N M-O M-P M-Q M-R M-S M-T M-U M-V M-W M-X M-Y M-Z
```

- **R8 时点（91 Go 身份 / 38 M 行，加 `M-AK`）**：

```text
EXPECTED_T_ROWS=37
EXPECTED_GO_IDENTITIES=91
TABLE_SUM=91
DUPLICATE_IDENTITIES=0
EXPECTED_M_ROWS=38
EXPECTED_M_DUPLICATES=0
M-A M-AA M-AB M-AC M-AD M-AE M-AF M-AG M-AH M-AI M-AJ M-AK M-B M-C1 M-C2 M-D M-E M-F M-G M-H M-I M-J M-K M-L M-M M-N M-O M-P M-Q M-R M-S M-T M-U M-V M-W M-X M-Y M-Z
```

- **R9 时点（92 Go 身份 / 39 M 行，加 `M-AL` 与 T2 子用例；designated 段与现行同值）**：

```text
EXPECTED_T_ROWS=37
EXPECTED_GO_IDENTITIES=92
TABLE_SUM=92
DUPLICATE_IDENTITIES=0
EXPECTED_M_ROWS=39
EXPECTED_M_DUPLICATES=0
M-A M-AA M-AB M-AC M-AD M-AE M-AF M-AG M-AH M-AI M-AJ M-AK M-AL M-B M-C1 M-C2 M-D M-E M-F M-G M-H M-I M-J M-K M-L M-M M-N M-O M-P M-Q M-R M-S M-T M-U M-V M-W M-X M-Y M-Z
```

**shell 口径（R9/B2）**：`go test $PKGS` 依赖 shell 词分割，**bash 与 zsh 行为不同**（实测 `X='a b'; set -- $X` 在 bash `argc=2`、
zsh `argc=1`）。故 §7.1 / §9.1 的 `go test $PKGS` 与 while-read 段**必须在 bash 下执行**（脚本首行 `#!/usr/bin/env bash` 或每段前标注「bash 执行」）。

**R9/B2 反引号负样本（`case` 与 `go list` 必须红，现场实测）**：§9.1 表格 package 单元格写成 `` `./internal/store` ``（含 0x60），
若生成器只 `strip()` 空白不剥反引号，则 tsv 的 package 列带反引号 ⇒ §7.1 的 `case " $PKGS "` 匹配不到 `./internal/store` ⇒ `STORE_PKG_MISSING`；
`go list` 报 `malformed import path`。生成器已 `pkg = pkg.strip('`')` 剥除并加 `assert not any('`' in p …)`，负样本证明该剥除不是装饰：

```bash
printf 'T1\t`./internal/store`\tTestFoo\nT2\t./internal/adapter\tTestBar\n' > /tmp/p2-neg.tsv
PKGS_BAD=$(cut -f2 /tmp/p2-neg.tsv | grep -v '^—$' | sort -u | paste -sd' ' -)
printf 'PKGS_BAD=[%s]\n' "$PKGS_BAD"
case " $PKGS_BAD " in *" ./internal/store "*) echo STORE_FOUND;; *) echo STORE_PKG_MISSING;; esac
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go list -f '{{.ImportPath}}' '`./internal/store`' > /tmp/p2-neg-golist.log 2>&1; echo "GOLIST_EXIT=$?"; cat /tmp/p2-neg-golist.log
```

原始输出（负样本红、正样本绿，2026-12-09 实测）：

```text
PKGS_BAD=[./internal/adapter `./internal/store`]
STORE_PKG_MISSING
GOLIST_EXIT=1
malformed import path "`./internal/store`": trailing dot in path element
```

剥反引号后 `PKGS_OK=[./internal/adapter ./internal/store]` ⇒ `STORE_FOUND`、`go list` 返回 `rsi-platform/internal/store`（`GOLIST_OK_EXIT=0`）。

### 9.1 九条判据（逐条证据要求）

**判据 1 · 构建 / `gofmt` / `go vet`（开工前固定 BASE，显式 `cd` 两个 worktree）**

`tee` / 管道末端退出码不是被测进程退出码：`false | cat; echo PIPELINE_EXIT=$?` 实测 `PIPELINE_EXIT=0`。
本节一律用 `> log 2>&1; CODE=$?; cat log; echo "EXIT=$CODE"` 保存上游退出码；`set -o pipefail` 与 `PIPESTATUS` 只有在同一次管道内读取才等价，不把管道末端 `$?` 当构建结果。

开工前（**不在验收现场把 HEAD 当 BASE**）固定基线并落盘：

```bash
git rev-parse HEAD > /tmp/p2-base-sha.txt
git show -s --format='BASE=%H%nBASE_TIME=%cI%nBASE_SUBJECT=%s' "$(cat /tmp/p2-base-sha.txt)" > /tmp/p2-base-meta.txt
cat /tmp/p2-base-meta.txt
```

验收时同时记录 `BASE` / `AFTER`；两个 worktree 都显式 `cd`，before/after 不共用一份代码：

```bash
BASE="$(cat /tmp/p2-base-sha.txt)"; AFTER="$(git rev-parse HEAD)"
test -s /tmp/p2-base-sha.txt && git cat-file -e "$BASE^{commit}" || { echo 'BASE_INVALID'; exit 1; }
test "$BASE" != "$AFTER" || { echo 'BASE_EQUALS_AFTER'; exit 1; }
printf 'BASE=%s\nAFTER=%s\n' "$BASE" "$AFTER" > /tmp/p2-base-after.txt
# R10/A3（B5 同源，判据 1 此前漏修）：add 前先清掉上一轮同名工树并 prune —— 裸 add 在第二轮返回 128 不中止，
# 于是 go vet 跑在**上一轮的旧树**上；若旧树内容恰等于 AFTER，则 before==after ⇒ NEW_DIAG=0 无条件成立（恒绿）。
git worktree remove --force /tmp/p2-vet-base 2>/dev/null || rm -rf /tmp/p2-vet-base
git worktree prune
git worktree add --detach /tmp/p2-vet-base "$BASE"
test $? -eq 0 || { echo 'VET_WT_ADD_FAILED'; exit 1; }
test "$(git -C /tmp/p2-vet-base rev-parse HEAD)" = "$BASE" || { echo 'VET_WT_SHA_MISMATCH'; exit 1; }
( cd /tmp/p2-vet-base && CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./... > /tmp/p2-vet-base-build.log 2>&1 ); BASE_BUILD_EXIT=$?
( cd /Users/zmb/study/RSIPlateform && CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./... > /tmp/p2-build.log 2>&1 ); AFTER_BUILD_EXIT=$?
# Q1（R7-Q1）：只判本次改动集合的 gofmt，不以全仓为空为目标（全仓基线 98，见 §0.1「既定基线」）
FILES=$(cd /Users/zmb/study/RSIPlateform && git diff --name-only "$BASE..$AFTER" -- '*.go')
printf 'GOFMT_FILES=%s\n' "$FILES"
# R12/S6：`gofmt` 无参数时**读 stdin**（不是「列出全仓」）⇒ `$FILES` 为空会把验收现场挂死。
#   必须先判空：空改动集就写一份空日志（随后 `test ! -s` 通过），绝不把「无参数 gofmt 等 stdin」当成检查。
if [ -z "$FILES" ]; then : > /tmp/p2-gofmt.log; GOFMT_EXIT=0; else /Users/zmb/rsi-toolchain/go/bin/gofmt -l $FILES > /tmp/p2-gofmt.log 2>&1; GOFMT_EXIT=$?; fi
( cd /tmp/p2-vet-base && CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go vet -json ./... > /tmp/p2-vet-before.log 2>&1 ); VET_BASE_EXIT=$?
( cd /Users/zmb/study/RSIPlateform && CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go vet -json ./... > /tmp/p2-vet-after.log 2>&1 ); VET_AFTER_EXIT=$?
printf 'BASE_BUILD_EXIT=%s\nAFTER_BUILD_EXIT=%s\nGOFMT_EXIT=%s\nVET_BASE_EXIT=%s\nVET_AFTER_EXIT=%s\n' "$BASE_BUILD_EXIT" "$AFTER_BUILD_EXIT" "$GOFMT_EXIT" "$VET_BASE_EXIT" "$VET_AFTER_EXIT"
cat /tmp/p2-build.log /tmp/p2-gofmt.log /tmp/p2-vet-before.log /tmp/p2-vet-after.log
python3 - <<'P2PY'
from pathlib import Path
import json, re
def diag(path):
    ids = []
    for raw in Path(path).read_text().splitlines():
        raw = raw.strip()
        if not raw:
            continue
        try: obj = json.loads(raw)
        except json.JSONDecodeError: continue
        for pkgpath, groups in obj.items():
            for items in (groups or {}).values():
                for item in (items if isinstance(items, list) else [items]):
                    if not isinstance(item, dict): continue
                    posn = str(item.get('posn', ''))
                    m = re.match(r'(.*?):(\d+)(?::(\d+))?$', posn)
                    # R11：保留**完整文件路径**（旧写法 Path(...).name 只比 basename ⇒ 同名文件互相顶替）
                    fname = m.group(1) if m else posn
                    line = m.group(2) if m else ''
                    col = (m.group(3) or '') if m else ''
                    ids.append((pkgpath, fname, line, col, str(item.get('message', ''))))
    return sorted(ids)
before, after = diag('/tmp/p2-vet-before.log'), diag('/tmp/p2-vet-after.log')
new = [x for x in after if x not in before]
print('BASE_DIAG=%d AFTER_DIAG=%d NEW_DIAG=%d' % (len(before), len(after), len(new)))
print('NEW_DIAGNOSTICS=' + json.dumps(new, ensure_ascii=False))
P2PY
```

判定：`AFTER_BUILD_EXIT=0`、**`/tmp/p2-gofmt.log` 为空**（`test ! -s /tmp/p2-gofmt.log`，只判改动集 `$FILES`；
**删掉恒真条件 `GOFMT_EXIT=0`**——`gofmt -l` 即使列出未格式化文件也 exit 0，且全仓基线本就有 98 个未格式化文件）、`VET_AFTER_EXIT=0`、
`NEW_DIAG=0` 同时成立；**「两份空文件相等」不算「无新增 vet」**，必须比较 `(包路径, 文件全路径, 行, 列, message)` 五元组诊断身份
（R11：旧的 `Path(posn).name` 只比 basename，同名文件可互相顶替；现保留完整文件路径 + 包路径）。
`BASE_EQUALS_AFTER`、缺 `/tmp/p2-base-sha.txt`、任一日志为空但进程失败、额外诊断均记 ❌。

**R12/S6 实测（`gofmt` 无参数时读 stdin，不是「列全仓」）** —— 这是「空改动集挂死验收现场」的根因：

```text
$ time ( sleep 2 | /Users/zmb/rsi-toolchain/go/bin/gofmt -l )
( sleep 2 | /Users/zmb/rsi-toolchain/go/bin/gofmt -l; )  0.00s user 0.01s system 0% cpu 2.016 total
```

2.016 s 完全由 `sleep 2` 决定 ⇒ `gofmt -l` **阻塞等 stdin 到 EOF**；在终端上（stdin 不 EOF）就是无限挂起。
故上面代码块用 `[ -z "$FILES" ] && : > /tmp/p2-gofmt.log || gofmt -l $FILES > …` 的判空分支，空改动集直接产出一份空日志（`test ! -s` 通过）。

正负对照现场复跑（坏样本必须失败、好样本通过）：

```bash
set +e
bash -c 'false | cat; echo PIPELINE_EXIT=$?'
BAD=$(mktemp -d /tmp/p2-vet-bad-XXXXXX); GOOD=$(mktemp -d /tmp/p2-vet-good-XXXXXX)
printf 'package main\nimport "fmt"\nfunc main(){fmt.Printf("%%d", "x")}\n' > "$BAD/main.go"
printf 'package main\nimport "fmt"\nfunc main(){fmt.Printf("%%d", 1)}\n' > "$GOOD/main.go"
( cd "$BAD" && GO111MODULE=off CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go vet ./... > /tmp/p2-vet-bad.log 2>&1 ); VET_BAD_EXIT=$?
GOFMT_BAD_LINES=$(/Users/zmb/rsi-toolchain/go/bin/gofmt -l "$BAD/main.go" | wc -l)
/Users/zmb/rsi-toolchain/go/bin/gofmt -w "$GOOD/main.go"
( cd "$GOOD" && GO111MODULE=off CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go vet ./... > /tmp/p2-vet-good.log 2>&1 ); VET_GOOD_EXIT=$?
GOFMT_GOOD_LINES=$(/Users/zmb/rsi-toolchain/go/bin/gofmt -l "$GOOD/main.go" | wc -l)
printf 'VET_BAD_EXIT=%s\nGOFMT_BAD_LINES=%s\nVET_GOOD_EXIT=%s\nGOFMT_GOOD_LINES=%s\n' "$VET_BAD_EXIT" "$GOFMT_BAD_LINES" "$VET_GOOD_EXIT" "$GOFMT_GOOD_LINES"
grep -oE '\./main\.go.*' /tmp/p2-vet-bad.log || true
```

原始输出：

```text
PIPELINE_EXIT=0
VET_BAD_EXIT=1
GOFMT_BAD_LINES=1
VET_GOOD_EXIT=0
GOFMT_GOOD_LINES=0
./main.go:3:13: fmt.Printf format %d has arg "x" of wrong type string
```

判据 1 收尾（R10/A3）：`git worktree remove --force /tmp/p2-vet-base`（add/remove 计数持平，不残留旧树给下一轮踩）。

**判据 2 · 全部 T 行（40 行）按 `package + TestXxx/sub` 身份实跑（§7.1 / §7.2 / §7.2.1 / §7.2.2 / §12.4 R4）**

不数全仓顶层 `=== RUN`，不把 `ok` 当覆盖；用 `go test -json` 逐身份检查 `run` / `pass` / `skip` / `fail` 与进程退出码。
期望身份表按最终清单展开，**40 个 T 行（37 个逻辑 T）/ 130 个 Go 身份 / 0 个重复身份**（命令与原始输出见 9.0.1；R9 时点 92，R16 校正为 130）；
T19 前端单列，T24 / T28 复用既有身份各记 **0 个新增身份**；P6 运行时 `--- SKIP:` 单列「已跳过 N 个，未计入」。

| T | package | 期望身份（`TestXxx[/sub]`） | 期望身份数 | 原始输出 |
|---|---|---|---:|---|
| T1 | `./internal/adapter` | `TestAdmitCandidateTable`、`TestAdmitCandidateTable/pass_g2`、`TestAdmitCandidateTable/pass_g3`、`TestAdmitCandidateTable/stage_missing`、`TestAdmitCandidateTable/contract_hash_mismatch`、`TestAdmitCandidateTable/kind_unknown`、`TestAdmitCandidateTable/level_unknown`、`TestAdmitCandidateTable/facts_incomplete_scopes`、`TestAdmitCandidateTable/facts_incomplete_targets`、`TestAdmitCandidateTable/facts_incomplete_writes`、`TestAdmitCandidateTable/level_above_ceiling`、`TestAdmitCandidateTable/kind_not_allowed`、`TestAdmitCandidateTable/scope_not_allowed`、`TestAdmitCandidateTable/forbidden_param`、`TestAdmitCandidateTable/forbidden_path_prefix`、`TestAdmitCandidateTable/binding_contract_hash_mismatch`、`TestAdmitCandidateTable/binding_facts_hash_mismatch`、`TestAdmitCandidateTable/binding_writes_mismatch`、`TestAdmitCandidateTable/g1_branch_empty_facts_pass`、`TestAdmitCandidateTable/g1_above_ceiling`、`TestAdmitCandidateTable/undeclared_scope_skip` | 21 | `/tmp/p2-t-ident/T1-*.jsonl` |
| T2 | `./internal/adapter` | `TestUndeclaredFallsBackToL1Conservative`、`TestUndeclaredFallsBackToL1Conservative/scope_checked`、`TestUndeclaredFallsBackToL1Conservative/branch_stage_undeclared_not_incomplete`、`TestUndeclaredFallsBackToL1Conservative/level_above_l1_rejected` | 4 | `/tmp/p2-t-ident/T2-*.jsonl` |
| T3 | `./internal/adapter` | `TestDeclaredButIncompleteIsInvalid`、`TestDeclaredButIncompleteIsInvalid/allowed_empty`、`TestDeclaredButIncompleteIsInvalid/allowed_invalid`、`TestDeclaredButIncompleteIsInvalid/approval_invalid`、`TestDeclaredButIncompleteIsInvalid/forbidden_kind_invalid`、`TestDeclaredButIncompleteIsInvalid/maxlevel_invalid`、`TestDeclaredButIncompleteIsInvalid/scopes_empty`、`TestDeclaredButIncompleteIsInvalid/scopes_invalid`、`TestDeclaredButIncompleteIsInvalid/verification_missing_maxlevel` | 9 | `/tmp/p2-t-ident/T3-*.jsonl` |
| T4 | `./tests` | `TestEveryRegisteredProgramDeclaresContract`、`TestEveryRegisteredProgramDeclaresContract/id_set_identity`、`TestEveryRegisteredProgramDeclaresContract/five_field_legality`、`TestEveryRegisteredProgramDeclaresContract/legal_facts_pass` | 4 | `/tmp/p2-t-ident/T4-*.jsonl` |
| T4 | `./internal/adapter` | `TestContractMapRoundTripPrecision` | 1 | `/tmp/p2-t-ident/T4-*.jsonl` |
| T5 | `./tests` | `TestGetEvolutionContractReturnsCopy` | 1 | `/tmp/p2-t-ident/T5-*.jsonl` |
| T6 | `./tests` | `TestRaisingCeilingRequiresApprove` | 1 | `/tmp/p2-t-ident/T6-*.jsonl` |
| T7 | `./internal/controlplane` | `TestRegistryContractRoundTrip`、`TestSaveRegistryProgramUpdatesContract` | 2 | `/tmp/p2-t-ident/T7-*.jsonl` |
| T8 | `./internal/controlplane` | `TestGenericProgramUpdateKeepsContract`、`TestGenericProgramUpdateContractPreconditions` | 2 | `/tmp/p2-t-ident/T8-*.jsonl` |
| T9 | `./internal/controlplane` | `TestSyncProgramsBackfillsOnlyWhenMissing` | 1 | `/tmp/p2-t-ident/T9-*.jsonl` |
| T10 | `./internal/agent` | `TestConfigBranchRejectedBeforeModelCall` | 1 | `/tmp/p2-t-ident/T10-*.jsonl` |
| T11 | `./internal/agent` | `TestSourceBranchRejectedBeforeWorktree` | 1 | `/tmp/p2-t-ident/T11-*.jsonl` |
| T12 | `./internal/agent` | `TestCandidateRejectedBeforeBudgetReserved` | 1 | `/tmp/p2-t-ident/T12-*.jsonl` |
| T13 | `./internal/optimizer` | `TestRulePathRejectedBeforeCandidateCreated`、`TestRulePathRejectedBeforeBudget` | 2 | `/tmp/p2-t-ident/T13-*.jsonl` |
| T14 | `./internal/worker` | `TestExecutorRejectsBeforeResolvingAdapter` | 1 | `/tmp/p2-t-ident/T14-*.jsonl` |
| T15 | `./internal/worker` | `TestExecutorDetectsTamperedContract`、`TestExecutorDetectsTamperedContract/payload_binding_mismatch`、`TestExecutorDerivesKindFromPayload`、`TestExecutorDerivesKindFromPayload/frozen_facts_not_guessed` | 4 | `/tmp/p2-t-ident/T15-*.jsonl` |
| T15 | `./internal/controlplane` | `TestCandidateAdmissionFrozenBinding` | 1 | `/tmp/p2-t-ident/T15-*.jsonl` |
| T16 | `./internal/agent` | `TestSourcePatchRejectedBeforeWrite`、`TestSourcePatchRejectedBeforeWrite/coding_agent` | 2 | `/tmp/p2-t-ident/T16-*.jsonl` |
| T17 | `./internal/controlplane` | `TestAdmissionRoleIDIdentitiesAreComplete`、`TestAdmissionRoleIDIdentitiesAreComplete/role_identities`、`TestAdmissionRoleIDIdentitiesAreComplete/event_schema_seven_fields` | 3 | `/tmp/p2-t-ident/T17-*.jsonl` |
| T18 | `./internal/adapter` | `TestAdmissionIsDeterministicUnderShuffle`、`TestAdmissionIsDeterministicUnderShuffle/target_kind_rules` | 2 | `/tmp/p2-t-ident/T18-*.jsonl` |
| T19 | `—` | `` | 0 | `/tmp/p2-t/T19.log` |
| T20 | `./tests` | `TestOverCeilingRejectedInAllFiveExecutionForms`、`TestOverCeilingRejectedInAllFiveExecutionForms/F1`、`TestOverCeilingRejectedInAllFiveExecutionForms/F2`、`TestOverCeilingRejectedInAllFiveExecutionForms/F3`、`TestOverCeilingRejectedInAllFiveExecutionForms/F4`、`TestOverCeilingRejectedInAllFiveExecutionForms/F5` | 6 | `/tmp/p2-t-ident/T20-*.jsonl` |
| T21 | `./tests` | `TestEachAdmissionRoleHasIndependentFixture` | 1 | `/tmp/p2-t-ident/T21-*.jsonl` |
| T22 | `./tests` | `TestFiveFormsPairedFixture`、`TestFiveFormsPairedFixture/form_id_in_events`、`TestFiveFormsPairedFixture/F1/RunA`、`TestFiveFormsPairedFixture/F1/RunB`、`TestFiveFormsPairedFixture/F2/RunA`、`TestFiveFormsPairedFixture/F2/RunB`、`TestFiveFormsPairedFixture/F3/RunA`、`TestFiveFormsPairedFixture/F3/RunB`、`TestFiveFormsPairedFixture/F4/RunA`、`TestFiveFormsPairedFixture/F4/RunB`、`TestFiveFormsPairedFixture/F5/RunA`、`TestFiveFormsPairedFixture/F5/RunB` | 12 | `/tmp/p2-t-ident/T22-*.jsonl` |
| T23 | `./tests` | `TestSideEffectIdentityPerForm`、`TestSideEffectIdentityPerForm/F1`、`TestSideEffectIdentityPerForm/F2`、`TestSideEffectIdentityPerForm/F3`、`TestSideEffectIdentityPerForm/F4`、`TestSideEffectIdentityPerForm/F5` | 6 | `/tmp/p2-t-ident/T23-*.jsonl` |
| T24 | `—` | `` | 0 | `/tmp/p2-t-ident/T14-*.jsonl` |
| T25 | `./internal/optimizer` | `TestSkipRecordIdentity`、`TestSkipRecordIdentity/independent_rejection_observation_matches_skip_record`、`TestSkipRecordIdentity/budget_identity`、`TestSkipRecordIdentity/all_rejected_no_measurement_message`、`TestSkipRecordIdentity/rejection_events_candidate_ids` | 5 | `/tmp/p2-t-ident/T25-*.jsonl` |
| T26 | `./internal/agent` | `TestG2BetweenIsTestedAndMarkTested`、`TestG2BetweenIsTestedAndMarkTested/rejected_candidate_not_memoized`、`TestG2BetweenIsTestedAndMarkTested/budget_n_all_rejected_next_legal_candidate_runs` | 3 | `/tmp/p2-t-ident/T26-*.jsonl` |
| T27 | `./internal/controlplane` | `TestAdmissionRoleIDPresentInEvents` | 1 | `/tmp/p2-t-ident/T27-*.jsonl` |
| T28 | `—` | `` | 0 | `/tmp/p2-t-ident/T1-*.jsonl` |
| T29 | `./tests` | `TestFilteredCandidateVisibilityRecord`、`TestFilteredCandidateVisibilityRecord/filtered_ids_and_stage_and_count` | 2 | `/tmp/p2-t-ident/T29-*.jsonl` |
| T30 | `./tests` | `TestTruncatedCandidateVisibilityRecord`、`TestTruncatedCandidateVisibilityRecord/truncated_ids_and_stage_and_count` | 2 | `/tmp/p2-t-ident/T30-*.jsonl` |
| T31 | `./internal/optimizer` | `TestRollbackKeepsBasePerCandidate` | 1 | `/tmp/p2-t-ident/T31-*.jsonl` |
| T32 | `./internal/agent` | `TestCandidateCountLowerBoundBackfill`、`TestCandidateCountLowerBoundBackfill/lower_bound_0_candidates` | 2 | `/tmp/p2-t-ident/T32-*.jsonl` |
| T33 | `./internal/agent` | `TestCandidateCountUpperBoundTruncation`、`TestCandidateCountUpperBoundTruncation/over_budget_truncated` | 2 | `/tmp/p2-t-ident/T33-*.jsonl` |
| T34 | `./internal/controlplane` | `TestEvolutionHTTPStatusMatrix`、`TestEvolutionHTTPStatusMatrix/missing_if_match_428`、`TestEvolutionHTTPStatusMatrix/stale_etag_412`、`TestEvolutionHTTPStatusMatrix/business_conflict_409`、`TestEvolutionHTTPStatusMatrix/raise_without_approve_403`、`TestEvolutionHTTPStatusMatrix/candidate_admission_rejected_200` | 6 | `/tmp/p2-t-ident/T34-*.jsonl` |
| T35 | `./internal/store` | `TestRegistryCASRowVersion`、`TestRegistryCASRowVersion/concurrent_write_412`、`TestRegistryCASRowVersion/etag_matches_row_version`、`TestRegistryCASRowVersion/do_updates_contract_and_version_columns`、`TestRegistryCASRowVersion/map_struct_roundtrip_precision` | 5 | `/tmp/p2-t-ident/T35-*.jsonl` |
| T35 | `./internal/controlplane` | `TestEvolutionHTTPRowVersion`、`TestEvolutionHTTPRowVersion/concurrent_write_412`、`TestEvolutionHTTPRowVersion/etag_matches_row_version` | 3 | `/tmp/p2-t-ident/T35-*.jsonl` |
| T36 | `./tests` | `TestJobSpecFourWrappers`、`TestJobSpecFourWrappers/agent_candidateJobSpec`、`TestJobSpecFourWrappers/worker_NewJobSpecWithAdapter`、`TestJobSpecFourWrappers/RegistryJobSpecSource_BuildJobSpecForRun`、`TestJobSpecFourWrappers/controlplane_remoteJobSpec`、`TestJobSpecFourWrappers/json_roundtrip` | 6 | `/tmp/p2-t-ident/T36-*.jsonl` |
| T37 | `./internal/worker` | `TestOldWorkerClaimRejected`、`TestOldWorkerClaimRejected/below_min_worker_version`、`TestOldWorkerClaimRejected/missing_prerecheck_capability` | 3 | `/tmp/p2-t-ident/T37-*.jsonl` |

逐身份执行命令（不拼一个宽松正则；每个 `-run` 精确锁定 `^TestXxx[/sub]$`，缺文件 / 空输出 / 正则未命中 / 漏一个 / skip / 错测试 / 额外或重复身份一律失败）：

**R8/B3 实测依据（`-run` 必须按 `/` 拆分，R7-Q2）**：Go 按 `/` 切分 `-run`，尾部 `$` 只作用于最后一段；
`-run '^TestA/sub$'` 会把 `TestA` 的所有子测试与同前缀兄弟测试一并跑。主理人本机实测：
`-run '^TestParse/天语法$'` 跑出 **4** 个身份（多拉 `TestParse/小数天语法` 与 `TestParseZeroDefault`），
`-run '^TestParse$/^天语法$'` 才精确跑 **2** 个。故**含 `/` 的身份必须拆成 `'^PARENT$/^SUB$'`**，否则判据 2 对任何子测试身份都失效（正确实现也必判 ❌）。

**R12/S1 判定面订正（2026-12-09，判定输入是子进程 stdout，不交接文件）**：判据 2 是「测试真跑过」的**主判据**，
而 R10 只把「首行 `# CMD:` + `=== RUN` + `--- PASS`」三件套加在判据 9 的 26 份证据上，判据 2 的 92 份 log 曾可被 `printf` 两份裸 JSON
（`{"Action":"run",…}` + `{"Action":"pass",…}`）**零成本伪造**：主理人实测旧验证器对 3 份手写 log 报
`WANT=3 RUN=3 PASS=3 / NOT_ISOLATED=[] / VERDICT=✅`（这 3 份 log 的 `grep -c CMD` = **0**）；R11 的 `.cmd` 出处三件套
（`NO_PROVENANCE` / `NO_GO_TEST_OUTPUT` / `CMD_RUN_MISMATCH`）**只抬高伪造成本、不能证明真伪**——`.cmd` 是判据 2 自己的循环
`printf` 出来的（自签），`Package` 等于 `go list`、`Elapsed`/`Time` 存在、`Test` 与 `-run` 一致**全部可伪造**，
log 正文 hash 与重跑对账**不可行**（`Time`/`Elapsed`/`ok 0.161s` 每次都变，归一化又变回可写文本）。
⇒ **R12 改成结构性改造**：判据 2 的判定输入是**验证器自己执行 `go test` 得到的 stdout**（`subprocess.run(..., capture_output=True)`
在内存里直读，见下方代码块），**不交接任何日志文件** ⇒ 关掉了「施工方交 log、验收方读 log」这个交接面。旧口径（施工方交 log + 同目录 `.cmd`）
已在 R12 移除；其历史说明保留在 §9.6（I7 / I7b / I8 / I9），并标注「R12 已改用自跑，不再需要」。

**R13 如实降级（2026-12-09，第 9 轮 QA P1-2 + 主理人完整复现）**：R12 原文的「**不交接任何日志文件 ⇒ 不存在「伪造日志」这个通道**」
**是过度声明，本轮作废**。`go test -json` **信任被测进程的 stdout**：一个**只有 `TestMain`、包内零个 `Test` 函数**的包
（`flag.Parse()` 后从 `-test.run` 反推身份、`printf "=== RUN …"` + `"--- PASS: …"` + `"PASS"`、`os.Exit(0)` 且**不调 `m.Run()`**）
照样让 `go test -json` 输出完整的 `run`/`output`/`pass` 事件序列，R12 验证器给出
`EXPECTED=1 RUN=1 PASS=1 / VERDICT=✅ / EXIT=0`（**伪造面只是从「日志文件」下移到「`TestMain`」，成本量级不变**）。
⇒ **判据 2 的鉴别边界（R13 现行口径，唯一作数）**：验证器自己执行 `go test` 并读取其 `-json` stdout，消除了
「施工方伪造日志文件」这一条通道，但**不能证明「断言真的被执行过」**——它只证明「**某进程输出了 run/pass**」。
**行为真锚是判据 3（变异注入必红）与判据 9 的 DB 导出对账**；判据 2 只作「跑没跑、跑的是不是这一支」的前置闸门。
R13 另加一道**静态清单加固**（能抓 `TestMain` 伪造）：每个身份执行前先跑 `go test -list '^Test'`，断言期望身份的**顶层测试**
在该清单内（`TEST_NOT_IN_STATIC_LIST`），见下方代码段 **⓪** 与 §9.7 **J6**（伪造包 ❌ / 真实包 ✅ 的原样输出）。

**R9/B1 结构订正（2026-12-09）**：`go test` 每跑一个子身份都会**重发父测试的 `Action="run"`**。旧写法把各身份输出
`cat` 拼成一个 `/tmp/p2-t-all.jsonl` 后做**全局** `Counter`，父测试在 N 个子进程里 N 次 `run` 必被误判成 `dup`
（主理人实测：**完全正确的 1 级子测试** WANT=3 RUN=3 DUPLICATE=3，见 `/tmp/p2-r9-blockers.txt` B1）。
⇒ 只删 `dup` 会让 §9.4 的 `bad_duplicate_identity` 因 `run == want` 变绿（最锋利的假绿刀）。故本判据改为：
**① 每身份独立 log（不再覆盖同一 T 的 log）；② 按进程（每个 `-count=1` log 文件）分别判重；③ `want` 用祖先闭包比较
（`run ⊆ ancestors_closure(want)`，允许 3 层身份的中间层 `F1`/`F2` 这类祖先多出）；④ `passed ⊇ want`（中间层也 PASS）；
⑤ 每个期望身份的独立 log 必须真含该身份的 `Action="run"`；⑥ **该 log 里出现的所有 `run` 身份必须与本身份同路径（同身份 / 祖先 / 后代），出现同族兄弟即 `NOT_ISOLATED`**——
「逐身份独立 `-run`」由 ⑥ 承重（A1：只有 ⑤ 时，6 个身份全指向同一份父 log 仍 ✅，见 §9.6 的 I2/I3）。** 正负对照见 §9.5（A/B 正确样本必须 ✅）与 §9.6（I1/I4 正例 ✅、I2/I3 反例 ❌）。

```bash
# 本段必须在 bash 下执行（heredoc + go 的包词分割依赖 bash，见 §9.0.1「shell 口径」）。
# R12/S1 结构改造（2026-12-09）：判据 2 的判定面从「施工方交 log、验收方读 log」改为
#   「验证器自己跑 go test、在内存里读 stdout、自己判定」——不再交接任何日志文件。
#   R13/R2：**零 env 开关**。历史四个覆写口（P2_REPO / P2_GO / P2_EXPECTED_TSV / P2_EXPECTED_N）全部删除，改常量；
#     任何同名环境变量存在即当场 ❌（第 9 轮架构师 C-1 / QA P1-1：主理人用 20 行假 go + 空目录 fakerepo
#     + 92 行伪造表跑出 `EXPECTED=92 RUN=92 PASS=92 VERDICT=✅ EXIT=0`）⇒ 判定面不再可被「换一个 go / 换一个仓」搬走。
#   R13/R3：期望身份**不再读 /tmp/p2-t-expected.tsv 中转**，改为**从 §9.1 表格现场 re-derive**（与 §9.0.1 同一套解析），
#     并同时断言 `TABLE_SUM == EXPECTED_N`（现 130）与身份不重复 ⇒ 规模锚升级为身份锚（用既有绿测试填表不再可能）。
# R13/R6：证据目录**先清空**（旧写法只有 `mkdir -p`：第一轮 3 身份后 3 份、第二轮 1 身份后仍是 3 份
#   ⇒ 人看目录会当成本轮证据；与 `EXPECTED=1` 的 ✅ 组合尤其像「全跑了」）。
rm -rf /tmp/p2-t-ident && mkdir -p /tmp/p2-t /tmp/p2-t-ident
python3 - <<'P2PY'
import subprocess, json, sys, os, re, hashlib
from collections import Counter
from pathlib import Path

# ① R13/R2：环境变量一律拒绝（不是「用例覆盖」，是机器断言）
for k in ('P2_REPO', 'P2_GO', 'P2_EXPECTED_TSV', 'P2_EXPECTED_N', 'P2_EVID_DIR', 'P2_AFTER'):
    if k in os.environ:
        print('VERDICT=❌ ENV_OVERRIDE_FORBIDDEN %s（判据 2 不接受环境变量覆写）' % k)
        sys.exit(1)

REPO = '/Users/zmb/study/RSIPlateform'
GO = '/Users/zmb/rsi-toolchain/go/bin/go'
EXPECTED_N = 130
AFTER_FILE = '/tmp/p2-base-after.txt'      # 判据 1 落盘的 AFTER（被验收提交）
EVID_DIR = '/tmp/p2-t-ident'

def fail(m):
    print('VERDICT=❌ ' + m); sys.exit(1)

# R13/R7：所有子进程都带 timeout。旧写法三处 subprocess.run **全无 timeout**，任一测试挂死 ⇒ 验收无界挂起
#   （兜底只有 go test 默认 -timeout 10m，最坏 130×10m）。130 个身份**串行**跑（R13 时点 92 身份实测 ≤15 min；
#   本批进程数约 1.4×，实测以判据 2 现场为准；不并发：并发会互相污染 /tmp 夹具与 worktree）。超时一律打成 TIMEOUT，不许当成「跑绿」。
def run(cmd, timeout=300, **kw):
    try:
        return subprocess.run(cmd, timeout=timeout, **kw)
    except subprocess.TimeoutExpired:
        fail('TIMEOUT %s（超时 %ds）' % (' '.join(cmd[:4]), timeout))

# ② provenance + 与判据 1 的 AFTER 硬比较（跑的是哪棵树必须是**被验收提交**，不是任何本地改动的树）
head = subprocess.run(['git', '-C', REPO, 'rev-parse', 'HEAD'],
                      capture_output=True, text=True, timeout=60).stdout.strip()
if not Path(AFTER_FILE).exists() or not Path(AFTER_FILE).read_text().strip():
    fail('AFTER_FILE_MISSING %s（判据 1 必须先落盘 AFTER；缺失即无法证明判据 2 跑的是被验收提交）' % AFTER_FILE)
AFTER = Path(AFTER_FILE).read_text().strip().splitlines()[0].strip()
if head != AFTER:
    fail('REPO_SHA_MISMATCH head=%s AFTER=%s' % (head, AFTER))
print('REPO_ABS=%s' % REPO)
print('REPO_SHA=%s' % head)
print('AFTER=%s' % AFTER)
print('GO_VER=%s' % subprocess.run([GO, 'version'], capture_output=True, text=True, timeout=60).stdout.strip())
print('EXPECTED_N=%d' % EXPECTED_N)

# ③ R13/R3：期望身份从 §9.1 表格**现场 re-derive**（不再有 /tmp tsv 这个中转文件可被填充）
text = (Path(REPO) / 'docs/governance/p2-design.md').read_text()
m1 = re.search(r'^### 9\.1 九条判据（逐条证据要求）$', text, re.M)
m2 = re.search(r'^### 9\.2 逐条结果口径', text, re.M)
if not (m1 and m2):
    fail('S91_SLICE_NOT_FOUND（按标题定位 §9.1/§9.2 失败）')
rows = [l for l in text[m1.end():m2.start()].splitlines() if re.match(r'^\| T[0-9]+ \|', l)]
expected, table_sum = set(), 0
for line in rows:
    cells = [c.strip() for c in line.strip().strip('|').split('|')]
    pkg, ident_cell, cnt = cells[1].strip('`'), cells[2], int(cells[3])   # package 单元格含反引号，必须剥（R9/B2）
    tests = re.findall(r'`(Test[^`]*)`', ident_cell)
    if cnt != len(tests):
        fail('S91_ROW_COUNT_MISMATCH %s count=%d tests=%d' % (cells[0], cnt, len(tests)))
    table_sum += cnt
    if pkg in ('—', ''):
        continue                       # T19/T24/T28 复用既有身份、记 0 个新增身份
    for name in tests:
        expected.add((pkg, name))
if table_sum != EXPECTED_N:
    fail('TABLE_SUM_MISMATCH %d != %d' % (table_sum, EXPECTED_N))
if len(expected) != EXPECTED_N:
    fail('EXPECTED_SIZE_MISMATCH %d != %d' % (len(expected), EXPECTED_N))
dups = [k for k, v in Counter(expected).items() if v > 1]
if dups:
    fail('DUPLICATE_IDENTITIES %s' % dups[:5])
print('EXPECTED_DERIVED=%d' % len(expected))
print('TABLE_SUM=%d' % table_sum)
set_sha = hashlib.sha256('\n'.join('%s\t%s' % (p, n) for p, n in sorted(expected)).encode()).hexdigest()
print('EXPECTED_SET_SHA256=%s' % set_sha)
if set_sha != 'b6be42a04b6c3e8c6aa2af12f8cf22e916698d9fde248fc74b826d545060bea2':
    fail('EXPECTED_SET_SHA_MISMATCH %s' % set_sha)

def path_related(a, b):
    return a == b or a.startswith(b + '/') or b.startswith(a + '/')

run_all, pass_all, run_expected = set(), set(), set()
for pkg, test in sorted(expected):
    # ② 验证器自己解析 import path
    ip = run([GO, 'list', '-f', '{{.ImportPath}}', pkg], timeout=120,
             cwd=REPO, capture_output=True, text=True)
    if ip.returncode != 0 or not ip.stdout.strip():
        fail('GO_LIST_FAILED %s: %s' % (pkg, (ip.stderr or '').strip()[:200]))
    importpath = ip.stdout.strip()
    if test.count('/'):
        parent, sub = test.split('/', 1); runre = '^%s$/^%s$' % (parent, sub)
    else:
        runre = '^%s$' % test
    # ⓪ R13：静态清单加固（能抓 `TestMain` 伪造：只有 TestMain 的包在 -list 下**列出 0 个测试**，
    #   因为 -list 本身就会执行 TestMain 并立刻 os.Exit(0)）⇒ 不能证明断言被执行，但能证明「顶层测试真的被编译进这个包」。
    listed = run([GO, 'test', importpath, '-list', '^Test', '-count=1'], timeout=120,
                 cwd=REPO, capture_output=True, text=True,
                 env={**os.environ, 'CGO_ENABLED': '0'})
    if listed.returncode != 0:
        fail('GO_TEST_LIST_FAILED %s/%s\n%s' % (pkg, test, (listed.stderr or '')[-800:]))
    static = {l.strip() for l in listed.stdout.splitlines() if l.strip().startswith('Test')}
    top = test.split('/')[0]
    if top not in static:
        fail('TEST_NOT_IN_STATIC_LIST %s/%s（`go test -list` 未列出该顶层测试 ⇒ TestMain 伪造或无该测试；static 共 %d 个，前 5 例=%s）'
             % (pkg, test, len(static), sorted(static)[:5]))
    # ③ 自己跑、自己读 stdout（-count=1 必须）；stdout 只在内存，不落盘再读回
    p = run([GO, 'test', importpath, '-run', runre, '-count=1', '-json'], timeout=300,
            cwd=REPO, capture_output=True, text=True,
            env={**os.environ, 'CGO_ENABLED': '0'})
    if p.returncode != 0:
        fail('TEST_EXIT_NONZERO %s/%s rc=%d\n%s' % (pkg, test, p.returncode, (p.stdout or '')[-2000:]))
    # 证据展示：本次 stdout 原样留档（判定只用 p.stdout，不回读此文件）
    ev = Path(EVID_DIR) / ((pkg.strip('./').replace('/', '_') + '-' + test).replace('/', '_') + '.jsonl')
    ev.write_text(p.stdout or '')
    proc_run, proc_pass, own, saw_output = Counter(), set(), set(), False
    for raw in (p.stdout or '').splitlines():
        raw = raw.strip()
        if not raw: continue
        try: o = json.loads(raw)
        except json.JSONDecodeError: continue
        act = o.get('Action')
        if act == 'output': saw_output = True
        if 'Test' not in o: continue
        ident = (o.get('Package', ''), o['Test'])
        if act == 'run': proc_run[ident] += 1; own.add(ident); run_all.add(ident)
        elif act == 'pass': proc_pass.add(ident); pass_all.add(ident)
        elif act == 'skip': fail('SKIP %s in %s/%s' % (ident, pkg, test))
        elif act == 'fail': fail('FAIL %s in %s/%s' % (ident, pkg, test))
    if not saw_output:
        fail('NO_GO_TEST_OUTPUT %s/%s（本次执行没有任何 Action=output，不是真的 go test）' % (pkg, test))
    # ④ 进程内判重（同一身份在本进程内只能 run 一次）
    dup = {k: v for k, v in proc_run.items() if v > 1}
    if dup: fail('DUPLICATE (same process) %s in %s/%s' % (sorted(dup), pkg, test))
    # ⑤ 隔离：本进程出现 run 的身份必须与本身份同路径
    bad = [x for x in own if not path_related(test, x[1])]
    if bad: fail('NOT_ISOLATED %s/%s 含兄弟 %s' % (pkg, test, sorted(x[1] for x in bad)))
    # ⑥ 期望身份自己必须真跑到并 PASS
    if (importpath, test) not in own: fail('NO_RUN_ACTION_FOR %s/%s' % (pkg, test))
    if (importpath, test) not in proc_pass: fail('NOT_PASSED %s/%s' % (pkg, test))
    run_expected.add((pkg, test))

# ⑦ 规模 + 期望集合全跑到（B-1 的正面修法）
if len(run_all) == 0: fail('NO_RUN_AT_ALL')
missing = sorted(expected - run_expected)
if missing: fail('MISSING %s' % missing[:5])
# ⑧ R13/R6：证据目录数量断言（目录已在 bash 段 rm -rf 过；这里再断言落盘份数 == 期望身份数 92）
n_ev = len(list(Path(EVID_DIR).glob('*.jsonl')))
if n_ev != len(expected): fail('EVID_COUNT %d != %d' % (n_ev, len(expected)))
print('EVID_COUNT=%d' % n_ev)
print('EXPECTED=%d RUN=%d PASS=%d' % (len(expected), len(run_all), len(pass_all)))
print('VERDICT=✅ 逐身份自跑 %d 个身份，各自独立 -run、静态清单命中、进程内判重、隔离检查、规模与期望集合一致' % len(expected))
P2PY
```

判定：脚本输出 `VERDICT=✅` 且同时满足 **`EXPECTED == 92`**（R13/R3 起是**身份锚**：`TABLE_SUM == 92` 且 `EXPECTED_DERIVED == 92`、
身份不重复，全部从 §9.1 表格现场 re-derive；`TABLE_SUM_MISMATCH` / `EXPECTED_SIZE_MISMATCH` / `DUPLICATE_IDENTITIES` 均未触发）、
**`EXPECTED ⊆ RUN`**（每个期望身份都由验证器自己跑出 `Action="run"`，`MISSING` 为空）、
**每个期望身份自己 `Action="pass"`**（`NOT_PASSED` 未触发）、**`SKIP=0` / `FAIL=0` / 所有子进程退出码 0**（`TEST_EXIT_NONZERO` 未触发）、
**同一进程内无重复 `run`**（`DUPLICATE`）、**`NOT_ISOLATED` 未触发（逐身份隔离，R10/A1）**、
**每个期望身份的顶层测试在 `go test -list '^Test'` 静态清单内（R13/R1，`TEST_NOT_IN_STATIC_LIST` 未触发）**。
缺文件 / 正则未命中 / 错测试 / 漏一个（`MISSING`）/ 同进程重复（`DUPLICATE`）/
**`-run` 没锁住这一支（`NOT_ISOLATED`，见 §9.6）** / 期望规模不是 92（`EXPECTED_SIZE_MISMATCH`）/
**静态清单里没有该顶层测试（`TEST_NOT_IN_STATIC_LIST`）** / 子进程非零退出（`TEST_EXIT_NONZERO`；含编译失败）任一命中 ⇒ 脚本非零退出并打 `VERDICT=❌`。
**R13 鉴别面（如实写，替代 R12 的「无伪造通道」）**：判定输入是**验证器自己执行 `go test` 拿到的 stdout**（`p.stdout`，在内存里），
不是任何落盘文件 ⇒ 「手写两行裸 JSON + 一份 `.cmd`」这条通道**已关闭**（旧口径的 `NO_PROVENANCE` / `CMD_RUN_MISMATCH`
已在 R12 移除，历史说明保留在 §9.6）。但**这不能证明断言被执行**：伪造面下移到被测进程的 `TestMain`（§9.7 J6 实测：R12 式验证器对
零 `Test` 函数的包给 ✅，R13 的 ⓪ 给它 ❌）。⇒ 判据 2 的结论**只写「某进程输出了 run/pass 且顶层测试存在」**，
**真伪结论由判据 3（变异必红）+ 判据 9（DB 导出对账）承重**。本判据仍**不用「拼接后全局计数」判重**
（那会把父测试 N 次 `run` 误判 `dup`，任何正确实现都必红，见 B1），也不要求 `run == want`（3 层身份的中间层是合法祖先）。
**正负对照**：§9.5（A 1 级 / B 3 层必须 ✅；C/D/E 必须 ❌ 抓法）、§9.6（I1/I4 正例 ✅、I2/I3 反例 ❌）、
**§9.7（J1 ✅ / J2 规模 ❌ / J3 隔离 ❌ / J4 鉴别边界如实降级 / J5 失败传播 ❌ / J6 静态清单 ❌伪造·✅真实，用本节代码原样实跑）**。

**R13/R2 三个机器断言的正负样本（现场实跑，代码从本节代码块原样抽出）**：

```bash
cd /Users/zmb/study/RSIPlateform
P2_REPO=/tmp/p2-r13/fake python3 /tmp/p2-r13/verify2_prod.py; echo "EXIT=$?"
P2_GO=/tmp/p2-r13/fakego python3 /tmp/p2-r13/verify2_prod.py; echo "EXIT=$?"
python3 /tmp/p2-r13/verify2_prod.py; echo "EXIT=$?"     # 未落盘 /tmp/p2-base-after.txt 时
```

```text
VERDICT=❌ ENV_OVERRIDE_FORBIDDEN P2_REPO（判据 2 不接受环境变量覆写）
EXIT=1
VERDICT=❌ ENV_OVERRIDE_FORBIDDEN P2_GO（判据 2 不接受环境变量覆写）
EXIT=1
VERDICT=❌ AFTER_FILE_MISSING /tmp/p2-base-after.txt（判据 1 必须先落盘 AFTER；缺失即无法证明判据 2 跑的是被验收提交）
EXIT=1
```

> 即：第 9 轮架构师 C-1 / QA P1-1 的攻击面（`P2_REPO` 指向空目录 fakerepo、`P2_GO` 指向 20 行假 go、`P2_EXPECTED_N=1`）
> 在**进入任何 `go test` 之前**就被挡掉；`REPO_SHA != AFTER` 同样直接 ❌（`REPO_SHA_MISMATCH`）。
> 这三个断言的落地位置是代码 ① ② 段，**不在正文口头约束**（R12 只有一句「验收时一律用默认值」的文字约束、零机器断言）。

**R13/R7 运行预算与环境（写清，不许靠人猜）**：

- **130 个身份串行**跑（每身份 `go list` ×1 + `go test -list` ×1 + `go test -run` ×1，共 ≈390 次进程；R13 时点 92 身份实测 ≤15 min，本批实测以判据 2 现场为准）；
  **不并发**：并发会互相污染 `/tmp` 夹具与 worktree。所有子进程 `timeout=300`（`go list` / `-list` 取 120），
  超时打 `TIMEOUT`（不是「跑绿」）。
- **`CGO_ENABLED=0` 是必需项，不是可选优化**：本机 `go env CGO_ENABLED` 实测 **1**；去掉它时 `go test ./internal/adapter`
  报 `dyld: missing LC_UUID load command` + `signal: abort trap` ⇒ **92/92 全 `TEST_EXIT_NONZERO`**（第 9 轮 QA 实跑）。
  故代码里每个 `go test` / `go test -list` 都显式带 `CGO_ENABLED=0`。

前端与 P6 单独取证（不混入 130 个 Go 身份）：

```bash
( cd /Users/zmb/study/RSIPlateform/web && npm run build > /tmp/p2-web-build.log 2>&1 ); WEB_BUILD_EXIT=$?
( cd /Users/zmb/study/RSIPlateform/web && npm run test:evolution-admission > /tmp/p2-t/T19.log 2>&1 ); FE_EXIT=$?
# B3b（R7-Q3）：期望数现场从 test 清单点数（不写死）；ACTUAL 取 [SUMMARY] RUN= 的【数值】，不是行数。
EXPECTED_FE=$(grep -cE '^[[:space:]]*(test|it)\(' web/tests/evolutionAdmission.test.ts || true)
ACTUAL=$(sed -nE 's/^\[SUMMARY\] RUN=([0-9]+).*/\1/p' /tmp/p2-t/T19.log || true)
printf 'WEB_BUILD_EXIT=%s FE_EXIT=%s EXPECTED_FE=%s ACTUAL=%s\n' "$WEB_BUILD_EXIT" "$FE_EXIT" "$EXPECTED_FE" "$ACTUAL"
test -n "$ACTUAL" || { echo 'FRONTEND_RUN_MISSING'; exit 1; }
test "$EXPECTED_FE" = "$ACTUAL" || { echo 'FRONTEND_IDENTITY_MISMATCH'; exit 1; }
( cd /Users/zmb/study/RSIPlateform && CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./tests -count=1 -v > /tmp/p2-tests-full.log 2>&1 ); TESTS_FULL_EXIT=$?
P6_SKIPS=$(grep -c '^--- SKIP:' /tmp/p2-tests-full.log || true)
printf 'TESTS_FULL_EXIT=%s P6_SKIPS=%s\n' "$TESTS_FULL_EXIT" "$P6_SKIPS"
printf '已跳过 %s 个，未计入本批 §9.1 身份。\n' "$P6_SKIPS"
grep -rnE 't\.Skipf?\(' tests/ | wc -l
```

**前端量纲修复说明（B3b / Q3）**：旧写法把「`test(` 声明行数」与「`[SUMMARY] RUN=` **行数**」相比 ——
仓库既有 runner 只打**一行** `[SUMMARY] RUN=n PASS=n FAIL=n`（`coreHygieneVerdict.test.ts:360` 同款），
行数恒为 1 ⇒ 「18 = 1」必败。现改为 `ACTUAL` 取 `RUN=` 的**数值**，`EXPECTED_FE` 按 §7.2 T19 的四态 + 「未校验 / 未声明不得渲染成通过」用例**现场点数**（不写死）。
原始输出中的 `EXPECTED_FE` / `ACTUAL` / `P6_SKIPS` / `已跳过 N 个` 必须贴验收时实跑值；
`grep -rnE 't\.Skipf?\(' tests/ | wc -l` 是静态调用点数，现场复跑为 **38**，**不是运行时跳过用例数**。
本批 P2 测试文件里的 `t.Skipf` / `t.Skip` 一律改 `t.Fatalf`；其他历史 P6 跳过单列，不计入本批。

**判据 3 · 63 条正式 M 编号逐条被抓（§7.3 / §7.4 / §12.4 R4；R8/B2 加 `M-AK`，37→38；R9 加 `M-AL`，38→39；R14/A3 加 `M-AM`…`M-BB`，39→55；R16 加 `M-BC`…`M-BJ`，55→63；R14 另加 A1 路径对账 + 禁 `_test.go` + A2 删除类 `added==0`）**

**变异 worktree 的 base 用被验收提交 `MUT_SHA="$(git rev-parse HEAD)"`，不用开工前 `BASE`（B5b / R7-Q4）**：
`git worktree add --detach "$WT" "$MUT_SHA"`。**只有判据 1 的 vet 基线用 `BASE`（`/tmp/p2-base-sha.txt`）**，
变异 worktree 一律用 `MUT_SHA`。理由：开工前 `BASE` 是 P2 施工**之前**的树，其中 P2 新建文件
（`internal/adapter/evolution.go`、`evolution_handler.go` 等）与全部 P2 测试都不存在 ⇒ 变异体「build 通过、tests 通过、
无 `--- FAIL`」，38/38 全 `NO_EVIDENCE` 的假证据。worktree 用 `--detach` 创建后**每条命令显式 `cd` 到该 worktree**；
每条变异只删 / 改一处，先 `go build ./...` 通过，再带 `-count=1` 跑测试；编译失败记 `[build failed]`，**不算活性证据**。

**R14/A1+A2：三条新前置断言（路径对账 / 禁 `_test.go` / 删除类「新增行 == 0」）**。R13 的判据 3 只数改动文件数
（`FILES_CHANGED <= 2`），**不检查改的是哪些文件、也不禁 `_test.go`** ⇒ 只往 `internal/adapter/evolution_test.go`
插一行 `t.Fatalf` 就能让五条前置断言全绿、`go build` 退 0（Go 不编译 `_test.go`）、`go test` 退 1、designated 与关键字全命中，
**生产代码改 0 行**（第 10 轮两路复核独立复现，主理人第三方复现；R14 实测见下方「R14/A1+A2 负样本」S6：
旧口径同一伪变异 `GATE_PASS M-A / EXIT=0`、新口径 `EVIDENCE_TEST_MUTATED / EXIT=1`）。现在三条断言逐条落在循环体里：
① **改动路径**取自 `git status --porcelain --untracked-files=all`（**不是** `git diff --name-only`：不含 untracked ⇒
`cat >` 新建 `_test.go` 时看不见），必须逐字 ⊆ §7.3 本行「文件路径」列（`PATH_NOT_DECLARED`），
② 不许出现 `_test.go`（`EVIDENCE_TEST_MUTATED`）；
③ 「类别」列为 `delete` 的变异 `git diff --numstat` 新增行必须 == 0（`DELETION_MUT_ADDED_LINES`）。
①② 前置到 patch / `diff --stat` 之前（那几条同为 diff 口径，看不见 untracked）；`FILES_CHANGED` 也改按 `status` 计数（含 untracked）。
**路径口径（R14/STEP1c + STEP1d）**：段首显式 `REPO="/Users/zmb/study/RSIPlateform"` + `cd "$REPO"`，
`DECLARED` / `MUT_CLASS` 的 awk 一律读 `"$REPO/docs/governance/p2-design.md"` —— 不靠调用者 cwd（与判据 2 的 `REPO` 常量同口径）。
`DECLARED` 抽取**就近**一条 `test -r "$REPO/docs/governance/p2-design.md" || { echo "SPEC_UNREADABLE $MUT"; exit 1; }`：
**「规格打不开」与「§7.3 抽不出该 M 的路径」必须分开报**（前者=cwd/路径口径错，55 条会一起红；后者=表格行写错）。
段首不再另放 `test -f` 规格文件（二选一，避免两处诊断对不上）。
实测负对照（同一段去掉 `$REPO`、在 `/tmp` 下跑）：`SPEC_UNREADABLE M-T` / EXIT=1（**不是** `NO_DECLARED_PATH` ——
`DECLARED` 抽空的语义是「表格里没有」，会把运维引向错误的排查方向）；带 `$REPO`+`cd` 则 `GATE_PASS M-T` / EXIT=0。
类别与路径同源于 §7.3 一张表的同一次 `awk` 抽取（`$4` 路径 / `$6` 类别），避免两处口径漂移。
`/tmp/p2-m-expected.txt` 与 `/tmp/p2-m-duplicates.txt` 的生成命令及 **55 行**原始输出见 9.0.1（R4 快照块为 37 行、R8 重跑块为 38 行、R9 重跑块为 39 行、R14 重跑块为 55 行，各段都是现场命令产出）。

```bash
# R14/STEP1c：本段所有相对路径（§7.3 抽取、`scripts/mut/$MUT.sh`）都以**仓库根**为基准 —— 显式 `cd`，不靠调用者 cwd。
# R14/STEP1d：「规格文件打不开」与「§7.3 抽不出路径」必须分开报 —— 前者是 cwd/路径口径错（55 条会一起红），
#   后者是表格写错。故在 DECLARED 抽取**就近**放一条 `test -r`（`SPEC_UNREADABLE`），段首不再另放 `test -f`（二选一）。
# R14/STEP3（A4）：判据 3 的**三个输入全部现场 re-derive**，判定端不再读任何 /tmp 中转文件
#   （旧口径读 /tmp/p2-t-expected.tsv / /tmp/p2-m-expected.txt / /tmp/p2-m-designated.tsv：只要往那三个文件里塞一份
#    「最省力的指定身份」，就能 55/55 全绿而正文一个字不改；负样本 N1/N2/N3 见本节末尾「R14/STEP3（A4）」）。现行口径：
#    输入① 期望身份集 / 包清单 ← §9.1 表格现场抽（与判据 2 代码 ③ 段**同一套解析**）
#    输入② M 编号集 ← §7.3 表格第 2 格现场抽
#    输入③ designated 映射 ← §7.3「期望变红」列现场抽（含祖先闭包传递，与 §7.3「R14/A3」差集脚本同一套规则）
#   四把锚：EXPECTED_M_ROWS=63 / EXPECTED_M_TOKENS=64 / EXPECTED_SET_SHA256 / EXPECTED_DESIGNATED_SHA256。
REPO="/Users/zmb/study/RSIPlateform"
cd "$REPO" || { echo "REPO_MISSING"; exit 1; }
SPEC="$REPO/docs/governance/p2-design.md"
# B5b：变异 worktree 用被验收提交，不用开工前 BASE（BASE 只给判据 1 的 vet 基线）
MUT_SHA="$(git rev-parse HEAD)"
# 输入②（M 编号集）：§7.3 表第 2 格形如 ` M-A 删 G1… `，剥反引号后取**首个空格前** = 变异编号；
#   `^### 7\.3` / `^### 7\.4` 切片，不许把 §7.4 对照变异或别处提到的 M 编号算进本条清单。
M_LIST=$(awk -F'|' '/^### 7\.3 /{on=1} /^### 7\.4 /{on=0} on && $2 ~ /^ *M-[A-Z]/ {gsub(/`/,"",$2); split($2,a," "); print a[1]}' "$SPEC" | sort)
M_ROWS=$(printf '%s\n' "$M_LIST" | grep -c .)
M_UNIQ=$(printf '%s\n' "$M_LIST" | sort -u | grep -c .)
# 全文 token 全集 56（比 §7.3 的 55 多一个历史旧合称：`M-` + 单字母 `C`，§11.1 的变量拼法；差值 1 是既有事实，不许拿 56 去改 55）
M_TOKENS=$(grep -oE 'M-[A-Z]+[0-9]*' "$SPEC" | sort -u | grep -c .)
printf 'EXPECTED_M_ROWS=%s\nEXPECTED_M_UNIQUE=%s\nEXPECTED_M_TOKENS=%s\n' "$M_ROWS" "$M_UNIQ" "$M_TOKENS"
test "$M_ROWS" -eq 63 || { echo "EXPECTED_M_ROWS_MISMATCH $M_ROWS != 63"; exit 1; }
test "$M_UNIQ" -eq 63 || { echo "EXPECTED_M_UNIQUE_MISMATCH $M_UNIQ != 63"; exit 1; }
test "$M_TOKENS" -eq 64 || { echo "EXPECTED_M_TOKENS_MISMATCH $M_TOKENS != 64"; exit 1; }
# 输入①（包清单）：§9.1 表第 3 格剥反引号，只留 `./…` 形态（T19/T24/T28 是 `—`）；不硬编码、不漏 store 包
PKGS=$(awk -F'|' '/^### 9\.1 /{on=1} /^### 9\.2 /{on=0} on && $2 ~ /^ *T[0-9]+ *$/ {p=$3; gsub(/[ `]/,"",p); if (p ~ /^\.\//) print p}' "$SPEC" | sort -u | paste -sd' ' -)
printf 'MUT_SHA=%s\nPKGS=%s\n' "$MUT_SHA" "$PKGS"
test -n "$PKGS" || { echo 'PKGS_EMPTY'; exit 1; }
case " $PKGS " in *" ./internal/store "*) ;; *) echo 'STORE_PKG_MISSING'; exit 1;; esac
# R13/R4：**先清目录**。旧写法只有 `mkdir -p`，上一轮的 `$MUT.log` / `$MUT.fail.txt` / `.patch.txt` 会留到本轮
#   ⇒ 一条本轮编译失败的变异，会被上一轮的 fail.txt 顶成 RED、凑出 39/39（正文 :1753 自己写着「不得把 [build failed] 算作活性证据」）。
rm -rf /tmp/p2-mut && mkdir -p /tmp/p2-mut
: > /tmp/p2-mut-status.tsv
for MUT in $M_LIST; do   # R14/STEP3：不再 `done < /tmp/p2-m-expected.txt`（M 清单已现场抽出）
  WT="/tmp/p2-mut-$MUT"
  # B5：add 前先清掉上一轮同名工树并 prune；不检查 add 退出码会在旧工树 build/test ⇒ 带上一轮变异（假红/假绿）。
  git worktree remove --force "$WT" 2>/dev/null || rm -rf "$WT"
  git worktree prune
  git worktree add --detach "$WT" "$MUT_SHA"
  test $? -eq 0 || { echo "WT_ADD_FAILED $MUT"; exit 1; }
  test "$(git -C "$WT" rev-parse HEAD)" = "$MUT_SHA" || { echo "WT_HEAD_MISMATCH $MUT"; exit 1; }
  # R12/S3 变异施加（**这是本条变异唯一的施加入口**，55 个脚本见 §7.3「R12/S3 变异夹具」）：
  #   旧写法只有一句注释「按 §7.3 该 M 行的可编译落点只改一处」、循环体**没有任何施加命令**，
  #   而 `--detach` 出来的 worktree 是干净的 ⇒ `git diff` 必空 ⇒ 第一次迭代就 `NO_PATCH M-A` + exit 1，
  #   这一批变异一条都不执行（第 7 轮 QA C-3 → 第 8 轮架构师 BLK-1，主理人实测 `PATCH_EXIT=0 但文件空`）。
  bash "scripts/mut/$MUT.sh" "$WT" || { echo "MUT_APPLY_FAILED $MUT"; exit 1; }
  # 前置断言：worktree **必须先变脏**，再谈 patch —— 否则「patch 非空」只可能来自上一轮残留
  DIRTY=$(git -C "$WT" status --porcelain | wc -l | tr -d ' ')
  test "$DIRTY" -ge 1 || { echo "MUT_NOT_APPLIED $MUT"; exit 1; }
  # R15：**索引标志族旁路**（第 11 轮 QA BLK-R11-1）。`git status` 与 `git diff` 都尊重两类索引标志：
  #   assume-unchanged（`ls-files -v` 显示为**小写** `h`）与 skip-worktree（同一命令显示为**大写** `S`）。
  #   实测：对一个 tracked 的 `_test.go` 打上标志、往里插 `t.Fatalf("FAKE_RED")`，再删一行生产代码作诱饵
  #   （声明的 delete 类、ADDED=0）⇒ status/diff 都看不见测试文件，A1 五条前置断言全绿、go build=0（不编译 _test.go）、
  #   go test=1 且 `--- FAIL` 恰好落在 designated 身份上 ⇒ 生产代码 0 行业务改动即伪造「指定红」。
  #   R14 的 `-uall` 只解决 untracked，**不解决索引标志**。
  #   检测式：`ls-files -v` 正常文件是**大写** `H`（1223/1223 实测），只有这两类标志会落到非 `H` ⇒
  #   捕获面 = 小写字母（assume-unchanged）∪ `S `（skip-worktree），正常文件不误报。
  #   注意：skip-worktree 在 `-v` 下是**大写** `S`（git 2.50.1 实测），只写 `^[a-z]` 漏掉 N2，故正则取并集。
  FLAGGED=$(git -C "$WT" ls-files -v | grep -E '^[a-z]|^S ' || true)
  test -z "$FLAGGED" || { echo "INDEX_FLAG_SET $MUT"; echo "$FLAGGED" | head -5; exit 1; }
  # R14/A1：**路径对账 + 禁 `_test.go`**。`FILES_CHANGED <= 2` 只数个数、不查身份 ⇒ 第 10 轮实测攻击：
  #   只往 internal/adapter/evolution_test.go 插一行 t.Fatalf ⇒ 五条前置断言全绿、go build=0（不编译 _test.go）、
  #   go test=1、designated/关键字全命中，生产代码改 0 行。
  #   **R14/STEP1b 修正（主理人复跑 S6 实测）**：ACTUAL 必须取 `git status --porcelain --untracked-files=all`，
  #   **不能取 `git diff --name-only`** —— diff 不含 untracked ⇒ 变异脚本用 `cat >` 新建 `_test.go` 时 A1 看不见它；
  #   更危险的是「改 1 个**声明内**的 tracked 生产文件 + 新建 1 个 `_test.go`」时 diff 只看得见生产文件
  #   ⇒ PATH_NOT_DECLARED 与 EVIDENCE_TEST_MUTATED 都不触发（旧口径实测 `GATE_PASS M-A` / EXIT=0）。
  #   故 A1 整段**前置**到 patch / `diff --stat` 之前：那几条本身也是 diff 口径、看不见 untracked，
  #   会把「只新建测试文件」的攻击记成 `EMPTY_DIFF`（红得对、但诊断码错，且掩盖真实缺陷）。
  #   列序实测：`| 变异 | 期望变红 | 文件路径 | 锚点字面量 | 类别 |` ⇒ awk -F'|' 的 $1 为空、$2=变异、$3=期望变红、
  #   $4=路径、$5=锚点、$6=类别（**不是 $2/$3**：用 $3 取路径会取到「期望变红」整格）。
  ACTUAL=$(git -C "$WT" status --porcelain --untracked-files=all | sed -E 's/^...//' | sed -E 's/^.* -> //' | sort -u)
  test -n "$ACTUAL" || { echo "NO_ACTUAL_PATH $MUT"; exit 1; }
  # 解析口径说明（R14/STEP1c）：`sed -E 's/^...//'` 去掉 porcelain 的 XY+空格，`sed -E 's/^.* -> //'` 只留 rename 的新路径。
  #   **不再放「status 行数 == 解析路径数」的自证**：实测该等式在正常路径下恒成立（git 对含空格/特殊字符的路径加 C 引号，
  #   仍是一行一个路径），**构造不出触发输入** ⇒ 按项目规矩（装饰断言要么给活样本、要么删）删除；
  #   引号路径的兜底是下面的 PATH_NOT_DECLARED（解析结果带引号 ⇒ 与声明列逐字不等 ⇒ 红，不静默放行）。
  # 一处一变异：改动文件数必须 <= 2（跨文件同一语义单元最多 2，如 M-N 的 job.go + executor.go）；R14 起按 ACTUAL 计数（含 untracked）
  FILES_CHANGED=$(printf '%s\n' "$ACTUAL" | grep -c .)
  test "$FILES_CHANGED" -le 2 || { echo "TOO_MANY_FILES $MUT=$FILES_CHANGED"; exit 1; }
  # 就近断言：规格读不了 ≠ 表格里没有该 M 的路径（两者诊断完全不同：前者 cwd/路径口径错，后者 §7.3 行写错）
  test -r "$REPO/docs/governance/p2-design.md" || { echo "SPEC_UNREADABLE $MUT"; exit 1; }
  DECLARED=$(awk -F'|' -v m="$MUT" '$2 ~ "^ *"m" " {gsub(/`/,"",$4); print $4}' \
    "$REPO/docs/governance/p2-design.md" | tr ',' '\n' | tr '+' '\n' \
    | sed -E 's/^[[:space:]]+//; s/[[:space:]]+$//' | grep -v '^$' | sort -u)
  test -n "$DECLARED" || { echo "NO_DECLARED_PATH $MUT"; exit 1; }
  # `_test.go` 禁令**先**判（比路径 ⊆ 声明列更硬）：否则「改未声明的测试文件」会先报 PATH_NOT_DECLARED，
  # 把「证据可被只改测试伪造」这条真实缺陷的诊断信息盖掉。
  if echo "$ACTUAL" | grep -qE '_test\.go$'; then echo "EVIDENCE_TEST_MUTATED $MUT"; exit 1; fi
  while IFS= read -r f; do
    echo "$DECLARED" | grep -qxF "$f" || { echo "PATH_NOT_DECLARED $MUT=$f"; exit 1; }
  done <<< "$ACTUAL"
  # R13/R4：每条证据**首行绑 SHA**（判定端比对 `MUT_SHA == git rev-parse HEAD`，防止拿上一轮 / 别的提交的证据顶上）
  ( cd "$WT" && { printf '# MUT=%s SHA=%s\n' "$MUT" "$MUT_SHA"; git diff; } > "/tmp/p2-mut/$MUT.patch.txt" ); PATCH_EXIT=$?
  test $PATCH_EXIT -eq 0 && test -s "/tmp/p2-mut/$MUT.patch.txt" || { echo "NO_PATCH $MUT"; exit 1; }
  test "$(git -C "$WT" diff --stat | wc -l | tr -d ' ')" -ge 1 || { echo "EMPTY_DIFF $MUT"; exit 1; }
  # R14/A2：**删除类变异必须「新增行 == 0」**（只数 tracked diff 的新增列；untracked 新建文件由上面的 A1 拦，见 §7.3「施加约束」）。
  #   类别与本行的路径取自同一个 awk 抽取（一套口径，避免两处定义漂移）；
  #   性质模糊的行标 modify（见 §7.3「类别口径」逐条说明），不许把「既有删又有改」标成 delete 让这里误判。
  MUT_CLASS=$(awk -F'|' -v m="$MUT" '$2 ~ "^ *"m" " {gsub(/[ `]/,"",$6); print $6}' "$REPO/docs/governance/p2-design.md")
  test -n "$MUT_CLASS" || { echo "NO_MUT_CLASS $MUT"; exit 1; }
  case "$MUT_CLASS" in delete|modify) ;; *) echo "BAD_MUT_CLASS $MUT=$MUT_CLASS"; exit 1;; esac
  if [ "$MUT_CLASS" = "delete" ]; then
    ADDED=$(git -C "$WT" diff --numstat | awk '{s+=$1} END{print s+0}')
    test "$ADDED" -eq 0 || { echo "DELETION_MUT_ADDED_LINES $MUT=$ADDED"; exit 1; }
  fi
  ( cd "$WT" && CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./... > "/tmp/p2-mut/$MUT-build.log" 2>&1 ); BUILD_EXIT=$?
  # R13/R4：编译失败分支**先删本轮的 log/fail/patch 三件证据**，再记 status.tsv，然后 continue
  #   （不许留下「本轮 build failed、却有一份上一轮 fail.txt」这种可被判定端顶成 RED 的残留）
  if [ "$BUILD_EXIT" -ne 0 ]; then
    rm -f "/tmp/p2-mut/$MUT.log" "/tmp/p2-mut/$MUT.fail.txt" "/tmp/p2-mut/$MUT.patch.txt"
    printf '[build failed] %s\n' "$MUT"
    printf '%s\t%s\t%s\n' "$MUT" "$BUILD_EXIT" "-1" >> /tmp/p2-mut-status.tsv
    git worktree remove --force "$WT" 2>/dev/null; continue
  fi
  ( cd "$WT" && { printf '# MUT=%s SHA=%s\n' "$MUT" "$MUT_SHA"; \
      CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test $PKGS -count=1 -v 2>&1; } > "/tmp/p2-mut/$MUT.log" ); TEST_EXIT=$?
  printf '%s\t%s\t%s\n' "$MUT" "$BUILD_EXIT" "$TEST_EXIT" >> /tmp/p2-mut-status.tsv
  { printf '# MUT=%s SHA=%s\n' "$MUT" "$MUT_SHA"
    grep -nE '^--- FAIL:|^[[:space:]]+--- FAIL:' "/tmp/p2-mut/$MUT.log"; } > "/tmp/p2-mut/$MUT.fail.txt" || true
  git worktree remove --force "$WT" 2>/dev/null   # B5：每个变异收尾统一 remove（add/remove 计数持平、不残留）
done            # R14/STEP3：`for MUT in $M_LIST` 的收尾（旧写法是 `done < /tmp/p2-m-expected.txt`）
git worktree prune
python3 - <<'P2PY'
from pathlib import Path
from collections import defaultdict
import re, subprocess, sys, hashlib

REPO = '/Users/zmb/study/RSIPlateform'
SPEC = REPO + '/docs/governance/p2-design.md'

# ---- 签名常量（R14/STEP3：与正文常量比对，任何一个不符即红） ----
EXPECTED_M_ROWS = 63
EXPECTED_M_TOKENS = 64
EXPECTED_SET_SHA256 = 'b6be42a04b6c3e8c6aa2af12f8cf22e916698d9fde248fc74b826d545060bea2'
EXPECTED_DESIGNATED_SHA256 = '1624fca772cfd97ab11fce3110889dbb4faef2288987167d82487733da52d8a2'

def die(m):
    print('VERDICT=❌ ' + m); sys.exit(1)

def sha(lines):
    return hashlib.sha256('\n'.join(lines).encode()).hexdigest()

text = Path(SPEC).read_text()

# ---- 输入① 期望身份集：从 §9.1 表格现场 re-derive（与判据 2 代码 ③ 段逐字同一套解析） ----
m1 = re.search(r'^### 9\.1 九条判据（逐条证据要求）$', text, re.M)
m2 = re.search(r'^### 9\.2 逐条结果口径', text, re.M)
if not (m1 and m2):
    die('S91_SLICE_NOT_FOUND（按标题定位 §9.1/§9.2 失败）')
t_rows = [l for l in text[m1.end():m2.start()].splitlines() if re.match(r'^\| T[0-9]+ \|', l)]
expected, table_sum, t2ids = set(), 0, {}
for line in t_rows:
    cells = [c.strip() for c in line.strip().strip('|').split('|')]
    pkg, ident_cell, cnt = cells[1].strip('`'), cells[2], int(cells[3])
    tests = re.findall(r'`(Test[^`]*)`', ident_cell)
    if cnt != len(tests):
        die('S91_ROW_COUNT_MISMATCH %s count=%d tests=%d' % (cells[0], cnt, len(tests)))
    table_sum += cnt
    if pkg in ('—', ''):
        continue
    for name in tests:
        expected.add((pkg, name)); t2ids.setdefault(cells[0], set()).add((pkg, name))
if table_sum != len(expected):
    die('TABLE_SUM_MISMATCH %d != %d' % (table_sum, len(expected)))
print('EXPECTED_T_ROWS=%d' % len(t_rows))
print('EXPECTED_DERIVED=%d' % len(expected))
print('TABLE_SUM=%d' % table_sum)
set_sha = sha(['%s\t%s' % (p, n) for p, n in sorted(expected)])
print('EXPECTED_SET_SHA256=%s' % set_sha)
if set_sha != EXPECTED_SET_SHA256:
    die('EXPECTED_SET_SHA_MISMATCH %s != %s（§9.1 表被改过）' % (set_sha, EXPECTED_SET_SHA256))

# ---- 输入② M 编号集：从 §7.3 变异表现场抽（不看 /tmp/p2-m-expected.txt） ----
s7 = text[text.index('### 7.3 变异清单'):text.index('### 7.4 对照变异')]
mrows = [l for l in s7.splitlines() if re.match(r'^\| M-[A-Z]+[0-9]* ', l)]
names = [l.split('|')[1].strip().split()[0] for l in mrows]   # 行首 `|` ⇒ 第 1 格是变异编号+描述，取首个空格前
tokens = sorted(set(re.findall(r'M-[A-Z]+[0-9]*', text)))
print('EXPECTED_M_ROWS=%d' % len(names))
print('EXPECTED_M_UNIQUE=%d' % len(set(names)))
print('EXPECTED_M_TOKENS=%d' % len(tokens))
if len(names) != EXPECTED_M_ROWS:
    die('EXPECTED_M_ROWS_MISMATCH %d != %d' % (len(names), EXPECTED_M_ROWS))
if len(set(names)) != EXPECTED_M_ROWS:
    die('EXPECTED_M_UNIQUE_MISMATCH %d（§7.3 有重复 M 编号）' % len(set(names)))
if len(tokens) != EXPECTED_M_TOKENS:
    die('EXPECTED_M_TOKENS_MISMATCH %d != %d' % (len(tokens), EXPECTED_M_TOKENS))
if set(names) - set(tokens) or (set(tokens) - set(names)) != {'M-' + 'C'}:   # 唯一例外 = 历史旧合称（不写真字面量，见 §11.1）
    die('M_TOKEN_SET_MISMATCH 多出=%s 缺=%s' % (sorted(set(names) - set(tokens)), sorted(set(tokens) - set(names))))

# ---- 输入③ D/C 映射：从 §7.3 的 D[m]/C[m] 现场抽（R16 hybrid） ----
by_name = defaultdict(set)
for pkg, name in expected:
    by_name[name].add(pkg)

def parse_entry(mut, e, expected_only):
    e = e.strip()
    if not e or e == '—':
        return None
    i = e.rfind('/Test')
    if i < 0:
        die('BAD_DC_ENTRY %s %s' % (mut, e))
    p, n = e[:i], e[i+1:]
    if expected_only and (p, n) not in expected:
        die('D_NOT_IN_S91 %s %s/%s' % (mut, p, n))
    return (p, n)

D, C, keywords = defaultdict(set), defaultdict(set), defaultdict(set)
for line in mrows:
    cells = [c.strip() for c in line.strip().strip('|').split('|')]
    mut, cell = cells[0].split()[0], cells[1]
    mD = re.search(r'\*\*D\[m\]（P2 必红）\*\*：(.*?)<br>', cell, re.S)
    if not mD:
        die('NO_D_CELL %s' % mut)
    D[mut] = {x for x in (parse_entry(mut, e, True) for e in re.findall(r'`([^`]+)`', mD.group(1))) if x}
    mC = re.search(r'\*\*C\[m\]（显式连带）\*\*：(.*)', cell, re.S)
    C[mut] = {x for x in (parse_entry(mut, e, False) for e in re.findall(r'`([^`]+)`', mC.group(1) if mC else '')) if x}
    for k in re.findall(r'`([A-Z][A-Z_]{5,})`', cell) + re.findall(r'"([A-Z][A-Z_]{5,})"', cell):
        keywords[mut].add(k)
print('DESIGNATED_MUTS=%d' % len(D))
triples = set()
for mut in D:
    for p, n in D[mut] | C[mut]:
        triples.add((mut, p, n))
desig_sha = sha(['%s\t%s\t%s' % t for t in sorted(triples)])
print('DESIGNATED_ROWS=%d' % len(triples))
print('DESIGNATED_IDENTS=%d' % len({(p, n) for _, p, n in triples}))
print('EXPECTED_DESIGNATED_SHA256=%s' % desig_sha)
if set(D) != set(names):
    die('DESIGNATED_MUT_SET_MISMATCH 差集=%s' % sorted(set(D) ^ set(names)))
if desig_sha != EXPECTED_DESIGNATED_SHA256:
    die('DESIGNATED_SET_SHA_MISMATCH %s != %s（§7.3 D/C 被改过或被换成省力集合）'
        % (desig_sha, EXPECTED_DESIGNATED_SHA256))
# 覆盖：只要求 D[m]（P2 必红）的祖先闭包覆盖 130；C[m] 是 §9.1 外连带，不计覆盖
covered = set()
for mut in D:
    for p, n in D[mut]:
        covered.add((p, n))
        parts = n.split('/')
        while len(parts) > 1:
            parts = parts[:-1]
            covered.add((p, '/'.join(parts)))
missing = sorted(expected - covered)
if missing:
    die('DESIGNATED_COVERAGE_MISSING %d/%d %s' % (len(missing), len(expected), missing[:5]))
print('DESIGNATED_COVERAGE=%d/%d' % (len(expected) - len(missing), len(expected)))
universe = {n for _, n in expected}

# ---- 证据：status.tsv / patch / log / fail 都由本段循环刚刚产出，首行绑 MUT_SHA ----
MUT_SHA = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=REPO, text=True).strip()
rows_st = [l.split('\t') for l in Path('/tmp/p2-mut-status.tsv').read_text().splitlines() if l.strip()]
if len(rows_st) != EXPECTED_M_ROWS:
    die('STATUS_ROWS %d != %d' % (len(rows_st), EXPECTED_M_ROWS))
if {r[0] for r in rows_st} != set(names):
    die('STATUS_MUT_SET_MISMATCH %s' % sorted({r[0] for r in rows_st} ^ set(names)))
if not all(r[1] == '0' for r in rows_st):
    die('BUILD_FAILED %s' % [r[0] for r in rows_st if r[1] != '0'])
if not all(r[2] != '0' for r in rows_st):
    die('TEST_SHOULD_FAIL %s' % [r[0] for r in rows_st if r[2] == '0'])
print('STATUS_OK rows=%d build_all_0=True test_all_nonzero=True MUT_SHA=%s' % (len(rows_st), MUT_SHA[:12]))
if any(nm not in universe for mut in D for _, nm in D[mut]):
    die('DESIGNATED_IDENTITY_UNKNOWN %s' % sorted(
        {nm for mut in D for _, nm in D[mut] if nm not in universe}))
bad = []
for n in names:
    build = Path('/tmp/p2-mut/%s-build.log' % n)
    fail = Path('/tmp/p2-mut/%s.fail.txt' % n)
    log = Path('/tmp/p2-mut/%s.log' % n)
    patch = Path('/tmp/p2-mut/%s.patch.txt' % n)   # R11/R4：patch 必须有生产者且非空，否则该条变异无证据
    if not (build.exists() and patch.exists() and patch.stat().st_size > 0
            and fail.exists() and fail.stat().st_size > 0):
        bad.append('%s:NO_EVIDENCE' % n); continue
    # R13/R4：patch / log / fail 三件证据的**首行必须绑本轮 MUT_SHA**（防拿别的提交、或上一轮的证据顶上）
    sha_bad = [f.name for f in (patch, log, fail)
               if ('MUT=%s SHA=%s' % (n, MUT_SHA)) not in ((f.read_text().splitlines() or [''])[0])]
    if sha_bad:
        bad.append('%s:EVIDENCE_SHA_MISMATCH(%s)' % (n, sha_bad)); continue
    produced = {mm.group(1) for mm in re.finditer(r'--- FAIL: (\S+)', fail.read_text())}
    # 只留「最深失败身份」：Go 会把父测试一并标 FAIL，父只是子失败的回声，不算新的失败目标
    leaf = {i for i in produced if not any(j != i and j.startswith(i + '/') for j in produced)}
    Dm, Cm = D.get(n, set()), C.get(n, set())
    if not Dm:
        bad.append('%s:NO_DESIGNATED' % n); continue
    dnames = {nm for _, nm in Dm}
    cnames = {nm for _, nm in Cm}
    # ① D[m] 必须全红（P2 指定身份），缺一即 NO_DESIGNATED_FAIL
    if dnames - leaf:
        bad.append('%s:NO_DESIGNATED_FAIL(缺 %s)' % (n, sorted(dnames - leaf))); continue
    # ② 失败叶子只能来自 D[m] ∪ C[m]（C 是显式登记的 §9.1 外连带；TestUnrelated 在两者之外）
    extra = leaf - dnames - cnames
    if extra:
        bad.append('%s:UNRELATED_FAIL(%s)' % (n, sorted(extra))); continue
    logtext = log.read_text() if log.exists() else ''
    missing_kw = [k for k in keywords[n] if k not in logtext]
    if missing_kw:
        bad.append('%s:ASSERT_KW_MISSING(%s)' % (n, missing_kw))
    else:
        print('%s RED %s' % (n, sorted(leaf)))
assert not bad, 'NO_EVIDENCE %s' % bad
print('VERDICT=✅ %d/%d 变异指定用例真红、无无关失败、断言关键字命中' % (len(names), len(names)))
P2PY
```

**B6 负样本（只弄红无关用例必须被抓住）**：把某变异改成「只让无关用例 `TestUnrelated` 变红」⇒ 上面的 `fails ⊆ designated` 断言必须报 `UNRELATED_FAIL`、
`designated ⊆ fails` 必须报 `NO_DESIGNATED_FAIL`（不再像旧写法只要求 `fail.txt` 非空）。判别逻辑现场自测（合成 3 个样本，构造 `designated={X: {TestAdmit}}`）：

```bash
python3 - <<'P2PY'
import re
def judge(designated, produced):
    exp = set(designated); prod = set(produced)
    if not exp <= prod: return 'NO_DESIGNATED_FAIL'
    if not prod <= exp: return 'UNRELATED_FAIL'
    return 'RED'
cases = {
  'good        (指定用例红)':      (['TestAdmit'],                 ['TestAdmit']),
  'bad_unrelated(只弄红无关用例)': (['TestAdmit'],                 ['TestUnrelated']),
  'bad_extra    (指定+无关一起红)': (['TestAdmit'],                ['TestAdmit', 'TestUnrelated']),
}
for k, (d, p) in cases.items():
    print('%-40s -> %s' % (k, judge(d, p)))
P2PY
```

原始输出（好样本 `RED`、只弄红无关用例 `NO_DESIGNATED_FAIL`、混入无关用例 `UNRELATED_FAIL`）：

```text
good        (指定用例红)            -> RED
bad_unrelated(只弄红无关用例)       -> NO_DESIGNATED_FAIL
bad_extra    (指定+无关一起红)      -> UNRELATED_FAIL
```

**63 条**期望变红目标按 §7.3 原表逐行消费（R8 加 `M-AK`、R9 加 `M-AL`、R14/A3 加 `M-AM`…`M-BB`、R16 加 `M-BC`…`M-BJ`）：**M-T → T31 `TestRollbackKeepsBasePerCandidate`、
M-U → T32 `TestCandidateCountLowerBoundBackfill/lower_bound_0_candidates`、
M-V → T33 `TestCandidateCountUpperBoundTruncation/over_budget_truncated`**；
M-X–M-AL 的 T29/T30/T4/T17/T22/T34/T35/T36/T37/T25 目标同样取自 §7.3 的指定 `--- FAIL` 断言（`M-AK` 的目标是 T2 `scope_checked`，`M-AL` 的目标是 T2 `branch_stage_undeclared_not_incomplete`）。
每条贴 `/tmp/p2-mut/$MUT-build.log`、`/tmp/p2-mut/$MUT.log` 的 `--- FAIL` 行与断言差异全文、
以及 `/tmp/p2-mut/$MUT.patch.txt`；`NO_EVIDENCE`、缺 `--- FAIL`、额外变异、未显式 `cd` 或编译失败都记 ❌。
**R13/R4 追加三条硬条件**：① 判定端必须先过 `status.tsv` 的四条断言（`STATUS_ROWS` / `STATUS_MUT_SET_MISMATCH` /
`BUILD_FAILED` / `TEST_SHOULD_FAIL`）—— `status.tsv` 是**判定输入**，不是日志；② 三件证据首行必须是 `# MUT=<M> SHA=<MUT_SHA>`
且 `MUT_SHA == git rev-parse HEAD`（`EVIDENCE_SHA_MISMATCH`）；③ `/tmp/p2-mut` 每轮 `rm -rf` 重来（`STALE_EVIDENCE` 无从产生）。

**R11/R4：`$MUT.patch.txt` 由循环体当场产出（不是「承诺」）** —— 每条变异落盘后立刻
`( cd "$WT" && git diff > "/tmp/p2-mut/$MUT.patch.txt" )`，并用 `test -s` 断言非空（`NO_PATCH <MUT>` 硬失败）；
判定端再 `assert patch.stat().st_size > 0`。负样本：空 patch 必须被拒 —— 实测

```bash
: > /tmp/p2-r11/empty.patch.txt
test -s /tmp/p2-r11/empty.patch.txt || echo 'NO_PATCH empty.patch.txt'
```

```text
NO_PATCH empty.patch.txt
```

**R12/S3：patch 之前先证明「变异真的被施加」**（第 8 轮 BLK-1 的直接修法）。判据 3 的循环体顺序固定为
**`bash scripts/mut/$MUT.sh "$WT"` → `git status --porcelain` 非空 → `git diff > patch.txt` → `test -s` → `diff --stat` 非空 → 改动文件数 ≤ 2**，
任何一个前置断言不成立就当场退出，绝不允许「干净 worktree 上产出空 patch 然后记 `NO_PATCH` 后继续跑下一轮」。
三个负样本（合成夹具 `/tmp/p2-r12/mutdemo` 实跑，与上面正例同一套循环体）：

```text
# 负样本 1：施加入口什么都不改（`scripts/mut/X-NOOP.sh`，脚本体只有 `true`）⇒ MUT_NOT_APPLIED
MUT_NOT_APPLIED X-NOOP
EXIT=1

# 负样本 2：锚点已不存在（同一变异二次施加）⇒ MUT_APPLY_FAILED（施加入口非零退出，不是静默跳过）
MUT_ANCHOR_COUNT M-A=0（必须恰好 1 个锚点）
MUT_APPLY_FAILED M-A
EXIT=1

# 负样本 3：一次改 3 个文件（`scripts/mut/X-3FILE.sh`）⇒ TOO_MANY_FILES（一处一变异）
TOO_MANY_FILES X-3FILE=3
EXIT=1
```

**R14/A1+A2 负样本实测（2026-12-09，`git worktree add --detach /tmp/r14v2/wt 340bd50`，**不在共享工作区原地改**；
R14/STEP1c 更正：样本必须用**该变异自己声明的路径**，否则先撞 `PATH_NOT_DECLARED`、根本走不到 A2）**

被测逻辑**不是另写一份**：把 §9 判据 3 循环体段首的 `REPO=` / `cd` / `test -f` 三行 + `DIRTY=` 到 A2 的 `fi` 整段**原样抽出**
（含 `NO_PATCH` / `EMPTY_DIFF` / `TOO_MANY_FILES` / `FILES_CHANGED`，这样「整条前置链放不放行」才是被证的命题）；
外层只补 `MUT=` / `WT=`。每个场景先打印 `APPLIED MUT=… FILE=… OP=…`（自述施加了什么），命令一律**在 `/tmp` 下跑**，
以同时验证「不靠调用者 cwd」。
- **旧口径** = R14/STEP1 版（`ACTUAL=$(git -C "$WT" diff --name-only)`，A1 排在 patch/`diff --stat` 之后）；
- **新口径** = 本版（`ACTUAL=$(git -C "$WT" status --porcelain --untracked-files=all …)`，A1 前置，`$REPO` 绝对路径口径）。

```text
# S6（本轮最关键）：改 1 个**声明内**的生产文件 + 新建 1 个 `_test.go`（不 git add）
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/old-body.sh s6; echo EXIT=$?
APPLIED MUT=M-A FILE=internal/agent/agent.go + internal/adapter/evolution_test.go OP=delete-1-line + create-untracked-test
GATE_PASS M-A
EXIT=0
#   ↑ 旧口径：diff 只看得见 agent.go ⇒ PATH_NOT_DECLARED / EVIDENCE_TEST_MUTATED 都不触发，整条前置链放行（缺陷本身）
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/new-body.sh s6; echo EXIT=$?
APPLIED MUT=M-A FILE=internal/agent/agent.go + internal/adapter/evolution_test.go OP=delete-1-line + create-untracked-test
EVIDENCE_TEST_MUTATED M-A
EXIT=1

# S2（第 10 轮攻击：只新建 internal/adapter/evolution_test.go 并插一行 t.Fatalf，不 git add）
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/old-body.sh s2; echo EXIT=$?
APPLIED MUT=M-A FILE=internal/adapter/evolution_test.go OP=create-untracked-test
EMPTY_DIFF M-A
EXIT=1
#   ↑ 旧口径：红得对、但**诊断码错**（A1 根本没看见这个文件）
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/new-body.sh s2; echo EXIT=$?
APPLIED MUT=M-A FILE=internal/adapter/evolution_test.go OP=create-untracked-test
EVIDENCE_TEST_MUTATED M-A
EXIT=1

# S1 只改未声明路径（M-A 声明 agent.go，这里改 engine.go）
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/new-body.sh s1; echo EXIT=$?
APPLIED MUT=M-A FILE=internal/optimizer/engine.go OP=append-1-line
PATH_NOT_DECLARED M-A=internal/optimizer/engine.go
EXIT=1

# S3' 类别 delete **且路径合法**：M-T 声明 engine.go，在它上面插 1 行 ⇒ 必须走 A2
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/new-body.sh s3p; echo EXIT=$?
APPLIED MUT=M-T FILE=internal/optimizer/engine.go OP=append-1-line
DELETION_MUT_ADDED_LINES M-T=1
EXIT=1

# S4' 照 S3' 同样的 MUT 与文件，改成**纯删 1 行** ⇒ 必须放行（合法删行不误杀）
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/new-body.sh s4p; echo EXIT=$?
APPLIED MUT=M-T FILE=internal/optimizer/engine.go OP=delete-1-line
GATE_PASS M-T
EXIT=0

# S1' 反证「样本用错 MUT/路径就只剩 PATH_NOT_DECLARED」：M-A 却改 engine.go（删 1 行）
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/new-body.sh slead2; echo EXIT=$?
APPLIED MUT=M-A FILE=internal/optimizer/engine.go OP=delete-1-line
PATH_NOT_DECLARED M-A=internal/optimizer/engine.go
EXIT=1
#   ↑ 所以「M-A + 在 engine.go 上删行」**永远**是 PATH_NOT_DECLARED，不是 GATE_PASS；A2 只能用该变异自己声明的路径来证。

# S7 引号路径（删 STATUS_PARSE_MISMATCH 的依据）：新建文件名含空格
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/new-body.sh quoted; echo EXIT=$?
APPLIED MUT=M-A FILE=internal/agent/a b.go OP=create-untracked-with-space
PATH_NOT_DECLARED M-A="internal/agent/a b.go"
EXIT=1
#   ↑ status 对含空格的路径加 C 引号、仍是**一行一个路径** ⇒ 原「行数 == 路径数」自证构造不出输入，已删除

# S8 相对路径负对照（R14/STEP1d 更正）：同一段**去掉 `$REPO`/`cd`**、在 /tmp 下跑
$ bash /tmp/r14v2/mk2.sh /tmp/r14v2/new-body-norel.sh s4p; echo EXIT=$?
APPLIED MUT=M-T FILE=internal/optimizer/engine.go OP=delete-1-line
SPEC_UNREADABLE M-T
EXIT=1
#   ↑ STEP1c 版这里报的是 NO_DECLARED_PATH（「表格里抽不出路径」）——**诊断码错**：实际是规格文件打不开。
#     STEP1d 在 DECLARED 抽取就近加 `test -r` 后，改报 SPEC_UNREADABLE；`NO_DECLARED_PATH` 只留给「文件可读但该 M 抽不出路径」。
```

对照汇总：

| 场景 | 伪变异（MUT / 文件 / 操作） | 旧口径（diff --name-only） | 新口径（status -uall） |
|---|---|---|---|
| S1 | M-A / engine.go / 加 1 行（未声明路径） | `PATH_NOT_DECLARED` / 1 | `PATH_NOT_DECLARED` / 1 |
| S2 | M-A / 新建 `_test.go`（不 add） | `EMPTY_DIFF` / 1（诊断码错） | **`EVIDENCE_TEST_MUTATED` / 1** |
| S3' | M-T / engine.go / 加 1 行（delete 类） | `DELETION_MUT_ADDED_LINES M-T=1` / 1 | 同左 |
| S4' | M-T / engine.go / 删 1 行 | `GATE_PASS` / 0 | `GATE_PASS` / 0 |
| **S6** | M-A / agent.go 删 1 行 **+** 新建 `_test.go` | **`GATE_PASS` / 0（洞）** | **`EVIDENCE_TEST_MUTATED` / 1** |
| S1' | M-A / engine.go / 删 1 行（MUT 与路径不匹配） | `PATH_NOT_DECLARED` / 1 | `PATH_NOT_DECLARED` / 1 |
| S7 | M-A / 新建 `a b.go`（含空格，加引号） | —（旧口径看不见 untracked） | `PATH_NOT_DECLARED M-A="internal/agent/a b.go"` / 1 |
| S8 | S4' 同一段但**去掉 `$REPO`/`cd`** | `NO_DECLARED_PATH` / 1（STEP1c 版，诊断码错） | **`SPEC_UNREADABLE` / 1** |

即：**A1 建在「工作树真实状态」上**（`git status --porcelain --untracked-files=all`），第 10 轮「只改 `_test.go`」与
「改生产文件 + 偷建 `_test.go`」两种形态都被 `EVIDENCE_TEST_MUTATED` 拦住；改未声明文件（S1）与 delete 偷加行（S3'）
仍各自被专门失败码拦下，合法删行（S4'）不误杀。
**A1 排在 A2 之前且更严格** ⇒ 引 A2 的样本必须用**该变异自己声明的路径**（S3'/S4' 用 M-T + engine.go；
若照搬 M-A + engine.go 只会得到 `PATH_NOT_DECLARED`，见 S1'）。

**R13/R4 负样本：本轮 build failed + 上一轮残留 fail.txt ⇒ 必须 ❌（`BUILD_FAILED`）**（合成夹具 `/tmp/p2-r13/mutneg` 实跑，2026-12-09）：

```text
# ① 目录里先摆上一轮的三件证据（看起来是一份完整的 RED 证据）
ROUND1_LS:
M-A.fail.txt  M-A.log  M-A.patch.txt
# ② 本轮 build 失败 ⇒ 走 R13/R4 的失败分支：**先删三件证据**，再记 status.tsv，再 continue
[build failed] M-A
ROUND2_LS:
status.tsv
STATUS_ROW:
M-A	1	-1
# ③ 判定端消费 status.tsv（55 行）⇒ 在 build 列就红，不再拿 fail.txt 说话
STATUS_ROWS=39
VERDICT=❌ BUILD_FAILED ['M-A']
# 对照：R12 行为（失败分支不删旧证据 + 判定端只查 exists()+size>0）会把这条算成 RED 证据
OLD_JUDGE_GREEN=True （R12 只查 exists+size>0 ⇒ 本轮 build failed 也被算作 RED 证据）
# ④ SHA 绑定负样本：失败证据首行是别的提交的 SHA ⇒ EVIDENCE_SHA_MISMATCH
SHA_BINDING_OK=False first_line='# MUT=M-A SHA=deadbeef' expect_SHA=aa74ac7acc11
```

即：`status.tsv` 从「只写不读」变成**判定输入**（55 行 / build 全 0 / test 全非 0 / 集合身份相等四条断言），
`[build failed]` 再也无法被上一轮的 `fail.txt` 顶成活性证据；三件证据首行的 `# MUT=<M> SHA=<MUT_SHA>` 同时挡住
「拿别的提交或上一轮证据顶上」（`EVIDENCE_SHA_MISMATCH`）。

**R14/STEP3（A4）：判据 3 的三个输入改为现场 re-derive + 三把签名锚**

> **缺陷**：R14/STEP1–STEP2 之后，判据 3 仍读三个 `/tmp` 中转文件（`/tmp/p2-t-expected.tsv` / `/tmp/p2-m-expected.txt` /
> `/tmp/p2-m-designated.tsv`）—— 它们由 §9.0.1 生成器落盘，判定端直接消费，**无 sha256 绑定、无现场 re-derive**。
> 这正是 R13 为判据 2 关掉的那类通道。**具体攻击**：保留「最省力的指定身份」（例如让 55 条变异全部钉同一条本来就绿的
> `TestAdmitCandidateTable`）替换掉正文指定的身份，判定端唯一的规模锚是硬编码 `39`（应 55）与 `universe ⊆`，
> 而 `universe` 本身也来自被污染的那个 tsv ⇒ **正文明文与判定输入脱钩，判据形同虚设**。
> 现改为：判定端**自己从正文抽**三样输入，与四个**写死在代码里的常量**比对；`/tmp` 那三个文件只作 §9.0.1 的交叉核对产物，
> **不作为任何判定输入**（N2 实测：把它们换成 5 行「省力版」，判定端输出逐字节不变）。

**四把锚（常量值 = 2026-12-09 现场实测，不是估的）**：

| 常量 | 值 | 含义 | 不符时报的码 |
|---|---|---|---|
| `EXPECTED_M_ROWS` | `55` | §7.3 表行数（= 变异条数） | `EXPECTED_M_ROWS_MISMATCH` |
| `EXPECTED_M_TOKENS` | `56` | **全文** `M-[A-Z]+[0-9]*` token 去重数；比 55 多一个历史旧合称（`M-` + 单字母 `C`，`§11.1` 的变量拼法），差值 1 是既有事实 | `EXPECTED_M_TOKENS_MISMATCH` |
| `EXPECTED_SET_SHA256` | `0e8e140972e36963aa90e93449cc9c7c332df8fdc47588bf477035f559a9f212` | §9.1 表抽出的 92 个 `(package, 身份)` 期望集 | `EXPECTED_SET_SHA_MISMATCH` |
| `EXPECTED_DESIGNATED_SHA256` | `18b6fbc8eb7a40659d3460c432b0929982ac43c7e545fcecf8813dfd3e36c925` | §7.3「期望变红」列抽出的 designated `(MUT, pkg, 身份)` 三元组集（93 行 / 80 个身份 / 覆盖 92/92） | `DESIGNATED_SET_SHA_MISMATCH` |

**`EXPECTED_SET_SHA256` 与判据 2 的常量是同一串**（判据 2 代码 ③ 段 `EXPECTED_SET_SHA256` 亦为 `0e8e1409…f212`）——
R14/STEP3 现场实测**逐字相同**：两处都是从 §9.1 表按同一套解析（`^\| T[0-9]+ \|` 行 → 第 2 格包名、第 3 格反引号内 `Test*`）
算出 `sha256("\n".join("pkg\t身份" 排序))`，所以**不是巧合、也不是我把常量抄过去**（下面复算命令可独立复现同一个值）。

**三个 sha/计数口径（可逐字复算，不读任何 /tmp 文件）**：

- `EXPECTED_SET_SHA256`：对 §9.1 表抽出的 `(package, 身份)` 集合去重后按字典序排，逐行拼 `pkg \t 身份`，`\n` 连接，取 `sha256` hexdigest。
- `EXPECTED_M_ROWS` / `EXPECTED_M_TOKENS`：前者=§7.3 表行数；后者=**全文**（不是 §7.3 切片）`M-[A-Z]+[0-9]*` 去重个数。
- `EXPECTED_DESIGNATED_SHA256`：对每条变异取 §7.3「期望变红」列 → 行内点名的 `` `TestXxx[/sub]` `` 为 `exact`、只写 `T<n>` 的取该 T 在 §9.1 的全部身份为 `loose`（与 §9.0.1 生成器同一套规则）→ 展开成 `(MUT, pkg, 身份)` 三元组、去重、按字典序排，逐行拼 `MUT \t pkg \t 身份`，`\n` 连接，取 `sha256` hexdigest。
  「祖先闭包」**只用在不变量侧**（`DESIGNATED_COVERAGE`）：每个 designated 身份的每个前缀 `a/b → a` 都算「被钉住」，于是父层由子层代表（与 §7.3「R14/A3」差集脚本同一套传递规则），**不**把祖先塞进 `exact`（否则 `exp_exact ⊆ leaf` 会误伤父层回声）。

复算命令（独立于判定端，只读正文；2026-12-09 实跑输出即上表四值）：

```bash
python3 - <<'P2PY'
import re, hashlib
from pathlib import Path
text = Path('/Users/zmb/study/RSIPlateform/docs/governance/p2-design.md').read_text()
m1 = re.search(r'^### 9\.1 九条判据（逐条证据要求）$', text, re.M)
m2 = re.search(r'^### 9\.2 逐条结果口径', text, re.M)
t2ids, by_name = {}, {}
for line in text[m1.end():m2.start()].splitlines():
    if not re.match(r'^\| T[0-9]+ \|', line):
        continue
    c = [x.strip() for x in line.strip().strip('|').split('|')]
    pkg = c[1].strip('`')
    if pkg in ('—', ''):
        continue
    for name in re.findall(r'`(Test[^`]*)`', c[2]):
        t2ids.setdefault(c[0], set()).add((pkg, name))
        by_name.setdefault(name, set()).add(pkg)
expected = {x for s in t2ids.values() for x in s}
print('EXPECTED_SET_SHA256=%s' % hashlib.sha256(
    '\n'.join('%s\t%s' % x for x in sorted(expected)).encode()).hexdigest())
s7 = text[text.index('### 7.3 变异清单'):text.index('### 7.4 对照变异')]
mrows = [l for l in s7.splitlines() if re.match(r'^\| M-[A-Z]+[0-9]* ', l)]
print('EXPECTED_M_ROWS=%d' % len(mrows))
print('EXPECTED_M_TOKENS=%d' % len(set(re.findall(r'M-[A-Z]+[0-9]*', text))))
triples = set()
for line in mrows:
    c = [x.strip() for x in line.strip().strip('|').split('|')]
    mut, cell = c[0].split()[0], c[1]
    ex = re.findall(r'`(Test[^`]*)`', cell)
    if ex:
        idents = {(pkg, name) for name in ex for pkg in by_name[name]}
    else:
        idents = {x for T in set('T' + n for n in re.findall(r'\bT(\d+)\b', cell))
                  for x in t2ids.get(T, set())}
    triples |= {(mut, pkg, name) for pkg, name in idents}
print('EXPECTED_DESIGNATED_SHA256=%s' % hashlib.sha256(
    '\n'.join('%s\t%s\t%s' % t for t in sorted(triples)).encode()).hexdigest())
P2PY
```

原始输出：

```text
EXPECTED_SET_SHA256=0e8e140972e36963aa90e93449cc9c7c332df8fdc47588bf477035f559a9f212
EXPECTED_M_ROWS=55
EXPECTED_M_TOKENS=56
EXPECTED_DESIGNATED_SHA256=18b6fbc8eb7a40659d3460c432b0929982ac43c7e545fcecf8813dfd3e36c925
```

确定性与确定性检查同源（`/tmp/p2-designated-gen.py` 二次生成逐字节相同 ⇒ `DESIGNATED_DETERMINISTIC`，见 §9.0.1）。

**判定端自身的原始输出（把 §9.1 判据 3 的 bash 段 + python 段原样抠出来，配 55 条合成证据实跑；`MUT_SHA=c464f62…`）**：

```text
EXPECTED_T_ROWS=37
EXPECTED_DERIVED=92
TABLE_SUM=92
EXPECTED_SET_SHA256=0e8e140972e36963aa90e93449cc9c7c332df8fdc47588bf477035f559a9f212
EXPECTED_M_ROWS=55
EXPECTED_M_UNIQUE=55
EXPECTED_M_TOKENS=56
DESIGNATED_MUTS=55
DESIGNATED_ROWS=93
DESIGNATED_IDENTS=80
EXPECTED_DESIGNATED_SHA256=18b6fbc8eb7a40659d3460c432b0929982ac43c7e545fcecf8813dfd3e36c925
DESIGNATED_COVERAGE=92/92
STATUS_OK rows=55 build_all_0=True test_all_nonzero=True MUT_SHA=c464f6251ddf
...
VERDICT=✅ 63/63 变异指定用例真红、无无关失败、断言关键字命中
```

bash 段头（与 python 段同一次运行的 stdout，取自同一段）：

```text
EXPECTED_M_ROWS=55
EXPECTED_M_UNIQUE=55
EXPECTED_M_TOKENS=56
MUT_SHA=c464f6251ddfcc1c93d1f0cbfa88369ca4e71aa5
PKGS=./internal/adapter ./internal/agent ./internal/controlplane ./internal/optimizer ./internal/store ./internal/worker ./tests
```

**N1 常量失配（在临时副本上改 `EXPECTED_DESIGNATED_SHA256`，不入库）⇒ 必须红**：

```text
EXPECTED_DESIGNATED_SHA256=18b6fbc8eb7a40659d3460c432b0929982ac43c7e545fcecf8813dfd3e36c925
VERDICT=❌ DESIGNATED_SET_SHA_MISMATCH 18b6fbc8eb7a40659d3460c432b0929982ac43c7e545fcecf8813dfd3e36c925 != 0000000000000000000000000000000000000000000000000000000000000000（§7.3「期望变红」列被改过或被换成省力集合）
EXIT=1
```

**N2 `/tmp` 中转被污染不再有效（本 STEP 的核心验收）**：把 `/tmp/p2-m-designated.tsv` 从 93 行正规产物换成 5 行「省力版」
（只 5 条、且全部指向 `TestAdmitCandidateTable`），**同一个判定端连跑两次**：

```text
# 污染前：DESIGNATED_MUTS=55 DESIGNATED_ROWS=93 ⇒ 判定端 VERDICT=✅ 55/55（EXIT=0）
# 污染后：/tmp/p2-m-designated.tsv 只剩 5 行（M-A/M-B/M-C1/M-C2/M-D 全钉 TestAdmitCandidateTable）⇒ 判定端仍 VERDICT=✅ 55/55（EXIT=0）
$ diff -u /tmp/r14b_n2_before.txt /tmp/r14b_n2_after.txt && echo N2_SAME
N2_SAME(byte-identical)
```

对照：**旧判定端**（R14/STEP2 时点，读 `/tmp/p2-m-designated.tsv`）在同一污染下当场红 —— 证明那个文件过去确实是承重输入：

```text
AssertionError: DESIGNATED_MUT_SET_MISMATCH ['M-AA', 'M-AB', … , 'M-Z']   # 差集 50 条，此处只贴首尾
```

**N3 cwd 错（§9.0.1 生成器）**：从 `/tmp` 跑**去掉 `REPO`/`cd`/`test -r` 头**的旧写法 ⇒ python 段 `FileNotFoundError`，
**awk 段照样把 `/tmp/p2-m-expected.txt` 截成 0 行**，还打印 `EXPECTED_M_ROWS=0`、退出码 0（静默空 tsv，正是本节要焊死的形态）：

```text
FileNotFoundError: [Errno 2] No such file or directory: 'docs/governance/p2-design.md'
awk: can't open file docs/governance/p2-design.md
awk: can't open file docs/governance/p2-design.md
EXPECTED_M_ROWS=0
EXPECTED_M_DUPLICATES=0
EXIT=0            ← 静默出空 tsv，上一层的「55 条」变成「0 条」
```

补头后从**同一个 `/tmp`** 跑：`EXPECTED_T_ROWS=37 / EXPECTED_GO_IDENTITIES=92 / TABLE_SUM=92 / EXPECTED_M_ROWS=55`、
`DESIGNATED_MUTS=55 DESIGNATED_ROWS=93`、`DESIGNATED_DETERMINISTIC`（退出码 0，产物 55 行）；`REPO` 指向一处没有规格的目录时
`SPEC_UNREADABLE §9.0.1-expected` / `EXIT=1`。另外判据 3 的 bash 段现在自己就先断言 `EXPECTED_M_ROWS=55` ⇒ 空 tsv 这条链在
进入 55 次循环之前就红（不再「跑 0 次循环、然后判 0/0 全绿」）。

**判据 4 · `corehygiene` 输出 `status=PASS`（保存进程退出码，禁止 `tee` 吞码）**

```bash
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run ./internal/governance/corehygiene/cmd/corehygiene > /tmp/p2-corehygiene.log 2>&1
CORE_EXIT=$?
printf 'COREHYGIENE_EXIT=%s\n' "$CORE_EXIT"
cat /tmp/p2-corehygiene.log
printf 'STATUS_PASS_LINES=%s\n' "$(grep -c 'status=PASS' /tmp/p2-corehygiene.log || true)"
sed -n '204,204p' internal/governance/corehygiene/cmd/corehygiene/main.go
test -s /tmp/p2-corehygiene.log || { echo 'EMPTY_COREHYGIENE_LOG'; exit 1; }
test "$CORE_EXIT" -eq 0 || { echo 'COREHYGIENE_FAILED'; exit 1; }
test "$(grep -c 'status=PASS' /tmp/p2-corehygiene.log || true)" -eq 1 || { echo 'STATUS_PASS_NOT_UNIQUE'; exit 1; }
```

原始输出（现场复跑）：

```text
COREHYGIENE_EXIT=0
扫描根 /Users/zmb/study/RSIPlateform
文件 476  违规 0  依赖边 0

--- 按类别 ---
C1    0 条（0 个文件）
C2    0 条（0 个文件）
C3    0 条（0 个文件）

--- 按产品 ---

--- 按目录 ---

--- 判定 ---
status=PASS  违规 0  依赖边 0
口径指纹 9917e827358cac4f（钉死 9917e827358cac4f）
STATUS_PASS_LINES=1
	fmt.Fprintf(w, "status=%s  违规 %d  依赖边 %d\n",
```

判定：`CORE_EXIT=0`、日志非空、`STATUS_PASS_LINES=1`、`status=` 落点与 `main.go:204` 一致；
空日志、坏退出码、重复或缺失 `status=PASS` 都记 ❌。

**判据 5 · 真实 Chrome 有头三态：逐态非空、六项 / 五项口径分开、文本集合与 badge 机器判定**

**两组口径不得互相改写**：§3.1「六项声明」是程序详情页 / 契约结构的完整视图
（最高支持层、支持的作用域、允许的变更类型、禁止修改的边界、对应验证契约、所需先验与审批等级）；
§4 Q7「五项合法字段」是 11 个内置程序的 P2 最小声明合法集合
（`MaxLevel` / `AllowedChangeTypes` / `Scopes` / `VerificationByLevel` / `ApprovalLevel`）。
上线当天 **9 个语言 demo + 2 个领域程序 = 11 个程序 ID `unique 11`**；
`Instances()` 的 **10 个 Adapter 实例**是另一个量，不同源，**不机械把 10 改成 11**。
现场点数命令与原始输出：

```bash
awk '/^\*\*六项逐项对齐/{on=1} /^\*\*载体与权威顺序/{on=0} on && /^\| (最高支持层|支持的作用域|允许的变更类型|禁止修改的边界|对应验证契约|所需先验与审批等级) \|/{n++} END{print n+0}' docs/governance/p2-design.md
awk '/^### Q7 /{on=1;next} /^### /{on=0} on && /^\| `(MaxLevel|AllowedChangeTypes|Scopes|VerificationByLevel|ApprovalLevel)` \|/{n++} END{print n+0}' docs/governance/p2-design.md
sed -n '158,281p' internal/controlplane/programs.go | grep -cE 'ID:[[:space:]]*"[^"]*-demo"'
sed -n '/^func Instances/,/^}/p' internal/adapter/bootstrap/bootstrap.go | grep -c "New("
python3 - <<'P2PY'
from pathlib import Path
import re
p = Path('internal/controlplane/programs.go').read_text()
body = p.split('func builtinPrograms() []programDef {', 1)[1].split('\n}\n', 1)[0]
ids = re.findall(r'\bID:\s*"([^"]+)"', body)
for name in ('starrocks', 'pulsar'):
    ids += re.findall(r'\bID:\s*"([^"]+)"', Path('internal/adapter/' + name + '/programs.go').read_text())
print('PROGRAM_IDS_TOTAL=%d UNIQUE=%d' % (len(ids), len(set(ids))))
P2PY
```

原始输出：

```text
6
5
9
10
PROGRAM_IDS_TOTAL=11 UNIQUE=11
```

有头 Chrome 用 Playwright 缓存中的 Chrome for Testing（`chromium.launch({ headless: false })`）；
三态造法：① 真实后端 `GET /programs/:id/evolution-contract` 只读投影；
② 真实后端「候选准入校验」表单显式提交 `kind=SOURCE, level=L2`（高层事实防御夹具，不宣称生产自然产生）；
③ **仅拦截契约响应**把 `declared` 改为 `false` 并走 `ConservativeDefaultContract()`，其余请求仍走真实后端，
**必须标注「路由拦截构造，不冒充真实后端」**。脚本同时写三张图、三份 `innerText` dump、③ 的 badge JSON 与进程退出码：

```bash
node --input-type=module > /tmp/p2-chrome.log 2>&1 <<'JS'
import { chromium } from 'playwright';
import fs from 'node:fs';
const browser = await chromium.launch({ headless: false });
const base = 'http://127.0.0.1:8088';
async function dump(page, i) {
  await page.screenshot({ path: `/tmp/p2-shot-${i}.png`, fullPage: true });
  fs.writeFileSync(`/tmp/p2-shot-${i}.innerText.txt`, await page.locator('body').innerText());
}
const p1 = await browser.newPage();
await p1.goto(`${base}/programs/go-demo`); await dump(p1, 1);
const p2 = await browser.newPage();
await p2.goto(`${base}/programs/go-demo`);
await p2.getByLabel('kind').fill('SOURCE'); await p2.getByLabel('level').fill('L2');
await p2.getByRole('button', { name: '候选准入校验' }).click(); await dump(p2, 2);
const p3 = await browser.newPage();
await p3.route('**/api/v1/programs/*/evolution-contract', async route => {
  const response = await route.fetch();
  const body = await response.json();
  body.declared = false;
  await route.fulfill({ response, json: body });
});
await p3.goto(`${base}/programs/go-demo`); await dump(p3, 3);
fs.writeFileSync('/tmp/p2-shot-3.badges.json', JSON.stringify(
  await p3.locator('[data-testid="contract-badge"]').evaluateAll(nodes => nodes.map(n => ({
    testid: n.getAttribute('data-testid'), state: n.getAttribute('data-state'), text: n.innerText.trim()
  }))), null, 2));
await browser.close();
JS
CHROME_EXIT=$?
printf 'CHROME_EXIT=%s\n' "$CHROME_EXIT"
cat /tmp/p2-chrome.log
```

逐态文件与文本机器断言（不先去重、不先裁掉额外 token；`grep -cE PASS` 无命中返回 1，故用 `|| true`；
空 dump `test -s` 直接硬失败）：

```bash
for i in 1 2 3; do
  test -s "/tmp/p2-shot-$i.png" || { echo "MISSING_OR_EMPTY_PNG=$i"; exit 1; }
  test -s "/tmp/p2-shot-$i.innerText.txt" || { echo "MISSING_OR_EMPTY_DUMP=$i"; exit 1; }
done
test -s /tmp/p2-shot-3.badges.json || { echo 'MISSING_BADGE_JSON'; exit 1; }
printf 'PASS_LINES_1=%s\nPASS_LINES_2=%s\nPASS_LINES_3=%s\n' \
  "$(grep -cE '(^|[^[:alpha:]])PASS([^[:alpha:]]|$)' /tmp/p2-shot-1.innerText.txt || true)" \
  "$(grep -cE '(^|[^[:alpha:]])PASS([^[:alpha:]]|$)' /tmp/p2-shot-2.innerText.txt || true)" \
  "$(grep -cE '(^|[^[:alpha:]])PASS([^[:alpha:]]|$)' /tmp/p2-shot-3.innerText.txt || true)"
python3 - <<'P2PY'
from pathlib import Path
from collections import Counter
import json, re
s1 = Path('/tmp/p2-shot-1.innerText.txt').read_text()
s2 = Path('/tmp/p2-shot-2.innerText.txt').read_text()
s3 = Path('/tmp/p2-shot-3.innerText.txt').read_text()
six = ['最高支持层','支持的作用域','允许的变更类型','禁止修改的边界','对应验证契约','所需先验与审批等级']
c1 = Counter(re.findall('|'.join(map(re.escape, six)) + r'|PASS', s1))
c2 = Counter(re.findall(r'REJECTED|LEVEL_ABOVE_CEILING|L2|L1|PASS', s2))
badges = json.loads(Path('/tmp/p2-shot-3.badges.json').read_text())
undeclared = [b for b in badges if b.get('testid') == 'contract-badge' and b.get('state') == 'undeclared' and b.get('text') == '未声明']
marker = s3.count('未声明（按 L1 保守）')
pass3 = len(re.findall(r'(^|[^[:alpha:]])PASS([^[:alpha:]]|$)', s3))
cond = {
  'STATE1_SIX_LABELS_ONCE': all(c1[x] == 1 for x in six) and c1['PASS'] == 0,
  'STATE2_REQUIRED_TOKENS': c2['REJECTED'] == 1 and c2['LEVEL_ABOVE_CEILING'] == 1 and c2['L2'] >= 1 and c2['L1'] >= 1 and c2['PASS'] == 0,
  'STATE3_FULL_MARKER_AND_BADGE': marker == 1 and len(undeclared) == 1 and len(badges) == 1 and pass3 == 0,
}
for k, v in cond.items(): print('%s=%s' % (k, 'OK' if v else 'FAIL'))
print('STATE_CHECKS=%s' % ('PASS' if all(cond.values()) else 'FAIL'))
P2PY
```

③ 还要检查「完整未声明标记及对应 badge」：`未声明（按 L1 保守）` 恰好一次、
`[data-testid="contract-badge"]` 只有一枚且 `data-state="undeclared"` / 文案「未声明」、
`PASS` 零命中；**不许把 `Declared=false` 显示成 L1**，也不许用「只含 L1 子串」代替完整标记。
验收贴三态 `innerText` 原文、三张 PNG、③ badge JSON、`CHROME_EXIT` 与上面逐态断言输出；
合并硬断言仍要求 `REJECTED` / `LEVEL_ABOVE_CEILING` / `L2` / `L1` 四个 token 齐备，
但**每态 `PASS` 零命中**、文件非空、badge 唯一、额外或重复六项标签任一命中都记 ❌。

**判据 6 · API 契约权威载体 + A1–A4 期望体 + 428 / 412 / 409 / 403 独立取证（§5 Q6 / §3.5）**

**同 DSN 取证（Q6 / R8 / R9-B4，强制）**：本判据**所有 HTTP 与 psql 读回必须同一 DSN**，且**该库不得是 `go test ./internal/store` 用的 `rsi_test`**。
`internal/store/db.go` 的 `ResetDB`（`:91-102`）对 `allModels`（`:65` 含 `&model.ProgramRegistry{}`）逐个 `TRUNCATE … CASCADE`，
而 `internal/store/program_registry_test.go`（`:10-21`）一开头就 `Open(TestDSN)`+`Migrate`+`ResetDB`；
若判据 6 与 `go test ./internal/store` 共用 `rsi_test`，跑测试会**把刚拿到的 ETag 行 `TRUNCATE` 掉**（B4：证据链自我摧毁）。
故本判据改用**独立库 `rsi_test_p2`**：`export RSI_DB_DSN="$P2_DSN"`（`cmd/rsi-web/main.go:156` 已支持 `RSI_DB_DSN` 覆盖）后启动服务，
读回也走同一 `$P2_DSN`；**`rsi_test` 被 `go test ./internal/store` 的 `ResetDB` 独占（会 `TRUNCATE`），不得与判据 6/7 共用**。
**判据 6/7 的 DB 证据一律来自 psql 直查，不引用任何 `go test` 的 stdout**（避免被 `ResetDB` 的 `TRUNCATE` 破坏）；并贴 DSN 原文与 `SELECT version()` 输出。

**契约权威载体是 `model.ProgramRegistry.EvolutionContract`（表 `program_registry` 的 JSONB 列）**；
`GET /programs/:id` 响应里的 `evolution_contract` 只是只读投影，不得当作权威副本验收。
ETag 由 `program_registry` 的**独立行版本列**生成；契约 `Version` / `Hash` 只用于冻结副本一致性，
**不参与 CAS / `If-Match` 比对**。现场定位命令与原始输出：

```bash
awk '/^## §9 /{on=1} /^## §10 /{on=0} on && /^\| A[0-9]+ \|/{n++} END{print n+0}' docs/governance/p2-design.md
awk '/^## §9 /{on=1} /^## §10 /{on=0} on && /^\| B[0-9]+ \|/{n++} END{print n+0}' docs/governance/p2-design.md
git grep -n "type ProgramRegistry struct" -- internal/model/
git grep -n "func .*SaveRegistryProgram" -- internal/store/repository.go
sed -n '460,460p;783,783p' internal/store/repository.go
grep -n 'addr := ":8088"' cmd/rsi-web/main.go
grep -n 'api := r.Group("/api/v1")' internal/controlplane/router.go
```

原始输出：

```text
4
4
internal/model/program_registry.go:18:type ProgramRegistry struct {
internal/store/repository.go:783:func (r *Repository) SaveRegistryProgram(row *model.ProgramRegistry) error {
		Where("id = ? AND version = ?", candidateID, expectedVersion).
func (r *Repository) SaveRegistryProgram(row *model.ProgramRegistry) error {
1468:	addr := ":8088"
15:	api := r.Group("/api/v1")
```

`internal/controlplane/evolution_handler_test.go` 表驱动 **A1–A4**：准入校验端点
`POST /api/v1/programs/:id/candidate-admission`，响应体形状
`{verdict, code, reason, effective_level, declared, contract}`；
`PASS`→200 / `REJECTED`→200 / `INVALID`→400，拒绝不用 4xx：

| 行 | 输入 | 期望 HTTP | 期望体硬断言 |
|---|---|---|---|
| A1 | 合法 L1 候选 | 200 | `"verdict":"PASS"`、`code` 空、`declared=true` |
| A2 | `kind=SOURCE, level=L2` 对 L1 契约 | 200 | `"verdict":"REJECTED"`、`"code":"LEVEL_ABOVE_CEILING"`、`reason` 同时含 `L2` 与 `L1` 数字 |
| A3 | `TouchedScopes`/`Targets` 任一缺失 | 400 | `"verdict":"INVALID"`、`"code":"FACTS_INCOMPLETE"` |
| A4 | 已声明但契约残缺 | 400 | `"verdict":"INVALID"`、`"code":"DECLARATION_INVALID"` |

`UNVERIFIED` 只描述能力可实现性，**不得**出现在本表任一响应里当 `PASS`。
表 B **B1–B4**：契约 PUT 与通用 `PUT /programs/:id` 共用一个「先提交数据库、后发布内存状态」写服务：

| 行 | 情形 | 期望 HTTP |
|---|---|---|
| B1 | 缺必要 `If-Match` | **428** |
| B2 | 版本不匹配 / CAS `RowsAffected == 0`（用成功更新后的 stale ETag） | **412** |
| B3 | T34 独立业务状态冲突夹具（**仅此一类，不得与 412 混用**） | **409** |
| B4a | 真实放宽、`developer`（**有 `create_program`、无 `approve`**）⇒ 业务层 **403 + `APPROVAL_REQUIRED`** | **403** |
| B4a′ | 同一请求换 `viewer`（**无 `create_program`**）⇒ RBAC 前置 **403 + `权限不足`**（负样本，**不含** `APPROVAL_REQUIRED`） | **403** |
| B4b | 收紧（**内容真变**，见 §9 判据 7 的 R11/R8）带 `If-Match` ⇒ **200**（在**判据 7** 发；判据 6 只负责 b1/b2/b3/b4a/b4a′） | **200** |

真实 `program_id`、`ETAG_V0`、成功更新制造 `STALE_ETAG`、行版本读回（不写空变量 / 占位符）：

```bash
# Q6/R9-B4：判据 6/7 用独立库 rsi_test_p2（rsi_test 被 go test ./internal/store 的 ResetDB TRUNCATE 独占，不得共用）
P2_DSN="host=localhost user=rsi password=rsi_dev dbname=rsi_test_p2 port=5432 sslmode=disable"
P2_ADMIN_DSN="host=localhost user=rsi password=rsi_dev dbname=rsi port=5432 sslmode=disable"
# R10/A6：独立库**必须自己建**（全仓无建库命令；store.Open(db.go:31-37) 只 gorm.Open、不建库 ⇒
# 库不存在时 main.go 走「PostgreSQL 不可用，仅内存态」⇒ 登录失败 ⇒ TOKEN 空 ⇒ 判据 6/7 恒 ❌）
psql "$P2_ADMIN_DSN" -c 'CREATE DATABASE rsi_test_p2' 2>/dev/null || true          # 已存在则跳过（幂等）
test "$(psql "$P2_ADMIN_DSN" -At -c "SELECT 1 FROM pg_database WHERE datname='rsi_test_p2'")" = 1 || { echo 'P2_DB_NOT_CREATED'; exit 1; }
psql "$P2_DSN" -c 'select 1' > /dev/null 2>&1 || { echo 'P2_DSN_UNREACHABLE'; exit 1; }
export RSI_DB_DSN="$P2_DSN"
printf 'RSI_DB_DSN=%s\n' "$RSI_DB_DSN"
psql "$RSI_DB_DSN" -At -c 'SELECT version()' > /tmp/p2-dsn-version.txt 2>&1; DSN_EXIT=$?
cat /tmp/p2-dsn-version.txt; printf 'DSN_EXIT=%s\n' "$DSN_EXIT"
# 同一 DSN 启动服务（不带 RSI_DB_DSN 会用 DefaultDSN=dbname=rsi，跨库）
( RSI_DB_DSN="$RSI_DB_DSN" CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run ./cmd/rsi-web > /tmp/p2-rsi-web.log 2>&1 & echo $! > /tmp/p2-rsi-web.pid )
# 就绪探测：不带 -f（正确实现下 /programs 需鉴权，401 也代表服务已起）；能拿到 HTTP 响应即 break
for i in 1 2 3 4 5; do curl -sS -o /dev/null http://127.0.0.1:8088/api/v1/programs && break; sleep 1; done
BASE=http://127.0.0.1:8088/api/v1
# R9/B3：真实登录端点 /api/v1/auth/login（main.go:562 public:=r.Group("/api/v1") + :683 public.POST("/auth/login")），
# 返回 JSON token（auth.go:37-41 LoginResponse{Token,ExpiresAt,User}）；全仓 SetCookie 0 命中 ⇒ 无 cookie 会话。
# 取 token 必须在第一条需鉴权的 curl 之前；之后所有业务 curl 带 "${AUTH[@]}"。
TOKEN=$(curl -sS -X POST -H 'Content-Type: application/json' \
  --data-binary '{"username":"admin","password":"admin123"}' \
  "$BASE/auth/login" | python3 -c 'import json,sys;print(json.load(sys.stdin)["token"])')
test -n "$TOKEN" || { echo 'LOGIN_FAILED'; exit 1; }
AUTH=(-H "Authorization: Bearer $TOKEN")
normalize_etag() { tr -d '\r' | awk 'tolower($1)=="etag:"{gsub(/^W\//,"",$2); gsub(/"/,"",$2); print $2}'; }
curl -sS -f "${AUTH[@]}" "$BASE/programs" > /tmp/p2-programs.json; PROGRAMS_EXIT=$?
ID=$(python3 -c 'import json,sys; d=json.load(sys.stdin); xs=d if isinstance(d,list) else next((d[k] for k in ("data","items","programs") if isinstance(d.get(k),list)),[]); print(next(str(x.get("id") or x.get("program_id") or x.get("programId")) for x in xs if str(x.get("id") or x.get("program_id") or x.get("programId"))=="go-demo"))' < /tmp/p2-programs.json)
: "${ID:?NO_REAL_PROGRAM_ID}"; printf 'PROGRAMS_EXIT=%s ID=%s\n' "$PROGRAMS_EXIT" "$ID"
curl -sS -f "${AUTH[@]}" -D /tmp/p2-get-v0.headers -o /tmp/p2-contract-v0.json "$BASE/programs/$ID/evolution-contract"; GET_V0_EXIT=$?
ETAG_V0=$(normalize_etag < /tmp/p2-get-v0.headers)
: "${ETAG_V0:?NO_ETAG_V0}"; printf 'GET_V0_EXIT=%s ETAG_V0=%s\n' "$GET_V0_EXIT" "$ETAG_V0"
# Q6：同一 DSN 直查行版本（跨库读回会得到与本次 HTTP 无关的值）
ROW_VERSION_V0=$(psql "$RSI_DB_DSN" -At -c "SELECT version FROM program_registry WHERE id='$ID'")
: "${ROW_VERSION_V0:?NO_ROW_VERSION_V0}"; printf 'ROW_VERSION_V0=%s\n' "$ROW_VERSION_V0"
test "$ETAG_V0" = "$ROW_VERSION_V0" || { echo 'ETAG_V0_ROW_VERSION_MISMATCH'; exit 1; }
# R9-B4：行版本一致性只认上面的 psql 直查；不再消费 go test ./internal/store（ResetDB 会 TRUNCATE 掉本行）。
python3 -c 'import json; d=json.load(open("/tmp/p2-contract-v0.json")); c=d.get("contract",d); c["max_level"]="L1"; print(json.dumps(c))' > /tmp/p2-contract-tighten.json
curl -sS "${AUTH[@]}" -D /tmp/p2-update-v1.headers -o /tmp/p2-update-v1.json -w '%{http_code}\n' -X PUT -H 'Content-Type: application/json' -H "If-Match: $ETAG_V0" --data-binary @/tmp/p2-contract-tighten.json "$BASE/programs/$ID/evolution-contract" > /tmp/p2-update-v1.code; UPDATE_EXIT=$?
ETAG_V1=$(normalize_etag < /tmp/p2-update-v1.headers)
: "${ETAG_V1:?NO_ETAG_V1}"
test "$UPDATE_EXIT" -eq 0 -a "$(cat /tmp/p2-update-v1.code)" = 200 -a "$ETAG_V1" != "$ETAG_V0" || { echo 'STALE_ETAG_SETUP_FAILED'; exit 1; }
STALE_ETAG="$ETAG_V0"
printf 'UPDATE_EXIT=%s HTTP=%s ETAG_V1=%s STALE_ETAG=%s\n' "$UPDATE_EXIT" "$(cat /tmp/p2-update-v1.code)" "$ETAG_V1" "$STALE_ETAG"
# R9-B4：不跑 go test ./internal/store；行版本一律 psql 直查（见下），避免 ResetDB TRUNCATE 破坏证据。
# Q6：断言【数值相等】而不是只断言「递增」；读回与 HTTP 用同一 DSN（$RSI_DB_DSN）
ROW_VERSION_AFTER=$(psql "$RSI_DB_DSN" -At -c "SELECT version FROM program_registry WHERE id='$ID'")
: "${ROW_VERSION_AFTER:?NO_ROW_VERSION_AFTER}"
printf 'ETAG_V1=%s ROW_VERSION_AFTER=%s\n' "$ETAG_V1" "$ROW_VERSION_AFTER"
test "$ETAG_V1" = "$ROW_VERSION_AFTER" || { echo 'ETAG_ROW_VERSION_MISMATCH'; exit 1; }
test "$ROW_VERSION_AFTER" -gt "$ROW_VERSION_V0" || { echo 'ROW_VERSION_NOT_INCREASED'; exit 1; }
```

B1 / B2 / B3 / B4 各自独立构造；每条保存 `curl` 退出码、`-w '%{http_code}'`、响应体与 ETag 头，不用 `tee`：

```bash
req() { name="$1"; shift; curl -sS -D "/tmp/p2-$name.headers" -o "/tmp/p2-$name.json" -w '%{http_code}\n' "$@" > "/tmp/p2-$name.code"; CURL_EXIT=$?; printf '%s CURL_EXIT=%s HTTP=%s\n' "$name" "$CURL_EXIT" "$(cat "/tmp/p2-$name.code")"; }
req b1 "${AUTH[@]}" -X PUT -H 'Content-Type: application/json' --data-binary @/tmp/p2-contract-tighten.json "$BASE/programs/$ID/evolution-contract"
req b2 "${AUTH[@]}" -X PUT -H 'Content-Type: application/json' -H "If-Match: $STALE_ETAG" --data-binary @/tmp/p2-contract-tighten.json "$BASE/programs/$ID/evolution-contract"
# B3 夹具由 T34 的 business_conflict_409 子用例导出真实冲突状态、program_id 与 PUT body；缺文件即硬失败。
test -s /tmp/p2-b3-fixture.json -a -s /tmp/p2-b3-body.json || { echo 'B3_FIXTURE_MISSING'; exit 1; }
B3_ID=$(python3 -c 'import json; print(json.load(open("/tmp/p2-b3-fixture.json"))["program_id"])')
B3_ETAG=$(curl -sS -f "${AUTH[@]}" -D - -o /dev/null "$BASE/programs/$B3_ID/evolution-contract" | normalize_etag)
: "${B3_ID:?NO_B3_ID}" "${B3_ETAG:?NO_B3_ETAG}"
req b3 "${AUTH[@]}" -X PUT -H 'Content-Type: application/json' -H "If-Match: $B3_ETAG" --data-binary @/tmp/p2-b3-body.json "$BASE/programs/$B3_ID/evolution-contract"
# B4a（R11/R7 订正身份）：**有 `create_program`、无 `Approve`** 的身份 = `developer`（不是 viewer）。
#   全仓无 cookie 会话（SetCookie 0 命中）⇒ **不用 cookie**；`developer/developer123` 全仓 0 命中，
#   故用现成能力建号：登录角色来自 membership（auth.go:Login → resolveMembership），role 为空默认 viewer ⇒ POST /users 必须带 org_id。
# R11/R7 为什么不能再用 viewer（第 7 轮架构师 C-1 / QA C-4 / 主理人实测）：
#   `RoleViewer = {ActionView}`（rbac.go 的 RoleViewer 分支）**连 create_program 都没有**，而 §3.6 要求
#   `PUT evolution-contract` 首次/收紧需 `create_program` ⇒ 正确实现在 RBAC 前置就 403 `{"error":"权限不足"}`
#   （middleware.go 的 RequirePermission），body **不含** APPROVAL_REQUIRED ⇒ b4a 期望 ('403','APPROVAL_REQUIRED') 恒不成立、判据 6 恒 ❌；
#   更糟的是：为过闸去放宽 marker 断言 ⇒ 请求在写路径之前就被拒 ⇒ db_unchanged / no_auto_retry / memory_not_published **全部平凡变绿**。
#   现在 b4a 用 `developer`（RoleDeveloper = {create_program, view}，无 approve）⇒ 先过 RBAC，再**必然**走到业务层 approve 检查 ⇒ 403 APPROVAL_REQUIRED。
#   另加负样本 `b4a_viewer`：viewer 登录 → 同一 PUT ⇒ 403 且 body 必须是 `{"error":"权限不足"}`（**不是** APPROVAL_REQUIRED），
#   证明「RBAC 前置 403」与「业务层 approve 403」两类 403 不混用（§3.6 已写明：approve 检查在 create_program 之后）。
ORG_ID=$(curl -sS "${AUTH[@]}" "$BASE/organizations" | python3 -c 'import json,sys
d=json.load(sys.stdin); xs=d if isinstance(d,list) else (d.get("organizations") or d.get("data") or [])
print(next((str(x.get("id")) for x in xs if x.get("id")),""))' || true)
if [ -z "$ORG_ID" ]; then
  ORG_ID=$(curl -sS "${AUTH[@]}" -X POST -H 'Content-Type: application/json' --data-binary '{"name":"p2-acceptance"}' "$BASE/organizations" \
    | python3 -c 'import json,sys;print(json.load(sys.stdin).get("id",""))' || true)
fi
: "${ORG_ID:?NO_ORG_ID}"
printf 'ORG_ID=%s\n' "$ORG_ID"
login_noapprove() {
  curl -sS -X POST -H 'Content-Type: application/json' --data-binary '{"username":"developer","password":"developer123"}' \
    "$BASE/auth/login" > /tmp/p2-login-noapprove.json
  python3 -c 'import json;print(json.load(open("/tmp/p2-login-noapprove.json")).get("token",""))' 2>/dev/null || true
}
mk_noapprove() {
  curl -sS -o /tmp/p2-create-noapprove.json -w '%{http_code}' -X POST -H 'Content-Type: application/json' "${AUTH[@]}" \
    --data-binary "{\"name\":\"developer\",\"email\":\"developer@p2.local\",\"org_id\":\"$ORG_ID\",\"role\":\"developer\",\"password\":\"developer123\"}" \
    "$BASE/users" > /tmp/p2-create-noapprove.code
  printf 'CREATE_DEVELOPER_HTTP=%s\n' "$(cat /tmp/p2-create-noapprove.code)"
}
TOKEN_NOAPPROVE=$(login_noapprove)
if [ -z "$TOKEN_NOAPPROVE" ]; then mk_noapprove; TOKEN_NOAPPROVE=$(login_noapprove); fi   # 幂等：已存在就直接登录
test -n "$TOKEN_NOAPPROVE" || { echo 'B4A_LOGIN_FAILED'; exit 1; }
ROLE_NOAPPROVE=$(python3 -c 'import json;print(json.load(open("/tmp/p2-login-noapprove.json"))["user"]["role"])')
printf 'ROLE_NOAPPROVE=%s\n' "$ROLE_NOAPPROVE"
test "$ROLE_NOAPPROVE" = 'developer' || { echo 'B4A_ROLE_NOT_DEVELOPER'; exit 1; }
AUTH_NOAPPROVE=(-H "Authorization: Bearer $TOKEN_NOAPPROVE")
# 负样本身份 viewer（RoleViewer = {ActionView}）：同一 PUT 必须在 RBAC 前置被拒，body 是「权限不足」而不是 APPROVAL_REQUIRED
login_viewer() {
  curl -sS -X POST -H 'Content-Type: application/json' --data-binary '{"username":"viewer","password":"viewer123"}' \
    "$BASE/auth/login" > /tmp/p2-login-viewer.json
  python3 -c 'import json;print(json.load(open("/tmp/p2-login-viewer.json")).get("token",""))' 2>/dev/null || true
}
mk_viewer() {
  curl -sS -o /tmp/p2-create-viewer.json -w '%{http_code}' -X POST -H 'Content-Type: application/json' "${AUTH[@]}" \
    --data-binary "{\"name\":\"viewer\",\"email\":\"viewer@p2.local\",\"org_id\":\"$ORG_ID\",\"role\":\"viewer\",\"password\":\"viewer123\"}" \
    "$BASE/users" > /tmp/p2-create-viewer.code
  printf 'CREATE_VIEWER_HTTP=%s\n' "$(cat /tmp/p2-create-viewer.code)"
}
TOKEN_VIEWER=$(login_viewer)
if [ -z "$TOKEN_VIEWER" ]; then mk_viewer; TOKEN_VIEWER=$(login_viewer); fi
test -n "$TOKEN_VIEWER" || { echo 'B4A_VIEWER_LOGIN_FAILED'; exit 1; }
viewer_role=$(python3 -c 'import json;print(json.load(open("/tmp/p2-login-viewer.json"))["user"]["role"])')
test "$viewer_role" = 'viewer' || { echo 'B4A_VIEWER_ROLE_MISMATCH'; exit 1; }
AUTH_VIEWER=(-H "Authorization: Bearer $TOKEN_VIEWER")
printf '{"max_level":"L2"}\n' > /tmp/p2-b4-raise.json
# R11/R8：b4b 的收紧 body **不在这里**写死（旧的 {"max_level":"L1"} 与首个 PUT 后的当前状态相同 ⇒ 值不变的写）。见判据 7。
# R10/A4：判据 7 的 V_BEFORE 与「403 前契约投影」必须在 b4a 请求**之前**采集并落盘。
# 旧写法把 V_BEFORE 放在 403 之后、与 V_AFTER_403 之间无任何写 ⇒ db_unchanged 恒 PASS（假绿）。
psql "$RSI_DB_DSN" -At -c "SELECT version FROM program_registry WHERE id='$ID'" > /tmp/p2-judge7-v-before.txt
test -s /tmp/p2-judge7-v-before.txt || { echo 'NO_V_BEFORE_JUDGE7'; exit 1; }
curl -sS -f "${AUTH[@]}" -o /tmp/p2-judge7-proj-before.json "$BASE/programs/$ID/evolution-contract"; PROJ_BEFORE_EXIT=$?
test "$PROJ_BEFORE_EXIT" -eq 0 -a -s /tmp/p2-judge7-proj-before.json || { echo 'PROJ_BEFORE_MISSING'; exit 1; }
req b4a "${AUTH_NOAPPROVE[@]}" -X PUT -H 'Content-Type: application/json' -H "If-Match: $ETAG_V1" --data-binary @/tmp/p2-b4-raise.json "$BASE/programs/$ID/evolution-contract"
# R11/R7 负样本：viewer（只有 ActionView）走同一请求 ⇒ 必须在 RBAC 前置被拒，body = 权限不足（**不是** APPROVAL_REQUIRED）
req b4a_viewer "${AUTH_VIEWER[@]}" -X PUT -H 'Content-Type: application/json' -H "If-Match: $ETAG_V1" --data-binary @/tmp/p2-b4-raise.json "$BASE/programs/$ID/evolution-contract"
# R10/A4：b4b（收紧）不再在本段发 —— 它成功会**合法**抬高行版本，必须在判据 7 的「403 前 / 403 后 + 窗口后」三次读**之后**执行，
# 否则 db_unchanged 会因为这次合法写入恒 FAIL（旧写法把 b4b 混在本段，只能靠「前后都在 b4b 之后连读」骗绿）。
for f in b1 b2 b3 b4a b4a_viewer; do echo "--- $f ---"; cat "/tmp/p2-$f.code"; cat "/tmp/p2-$f.headers"; cat "/tmp/p2-$f.json"; done
python3 - <<'P2PY'
from pathlib import Path
expect = {'b1': ('428', 'PRECONDITION_REQUIRED'), 'b2': ('412', 'VERSION_CONFLICT'), 'b3': ('409', 'BUSINESS_CONFLICT'),
          'b4a': ('403', 'APPROVAL_REQUIRED'), 'b4a_viewer': ('403', '权限不足')}
for name, (code, marker) in expect.items():
    got = Path('/tmp/p2-%s.code' % name).read_text().strip()
    body = Path('/tmp/p2-%s.json' % name).read_text()
    assert got == code and marker in body, (name, got, body)
# R11/R7：两类 403 不混用 —— developer 的 403 必须是业务层 approve 拒绝，viewer 的 403 必须是 RBAC 前置「权限不足」
assert 'APPROVAL_REQUIRED' not in Path('/tmp/p2-b4a_viewer.json').read_text(), 'TWO_403_KINDS_MIXED'
print('B_STATUS_MATRIX=PASS (b1/b2/b3/b4a/b4a_viewer; b4b 在判据 7 发并断言 200)')
P2PY
```

B3 必须由独立业务状态冲突夹具造出，响应带 `BUSINESS_CONFLICT`，**不得用 stale ETag 的 412 冒充**；
B4a 必须是「真实放宽 + **业务层**权限不足」的 403 —— 身份用 `developer`（有 `create_program`、无 `approve`），body 含 `APPROVAL_REQUIRED`；
同一请求换 `viewer`（只有 `ActionView`）必须得到 **RBAC 前置** 403 且 body 是 `{"error":"权限不足"}`（负样本 `b4a_viewer`，两类 403 不混用）；
B4b 是**内容真变**的收紧 200，单列；428 / 412 / 409 / 403 的
`curl` 退出码、`http_code`、响应体、ETag 头原文全部贴入报告，不许只写「接口返回正确」。
ETag 与行版本一致性判定（Q6 / R8 / R9-B4）：`ETAG_V0 != ETAG_V1`、**`ETAG_V1` 与同一 `$P2_DSN` 直查的 `ROW_VERSION_AFTER` 数值相等**
（`test "$ETAG_V1" = "$ROW_VERSION_AFTER"`；`ROW_VERSION_V0` 亦须与 `ETAG_V0` 相等）、`ROW_VERSION_AFTER > ROW_VERSION_V0`（递增作为**辅助**断言保留）；
契约 `Version` 不参与该比较。**只断言「递增」不够**：`T35` 自己先 update 再读回值一定递增，且它跑在 `rsi_test` 上、会被 `ResetDB` `TRUNCATE`；
故判据 6 用 `psql "$P2_DSN"` 直查、**不消费 T35 stdout**。`T35` 仍是 §7.2 的 DB CAS 单测（在 `rsi_test` 自测），但判据 6/7 不再引用它。

**判据 7 · 放宽 / 收紧审批语义（并入判据 6 的 CAS 语义，单独给结果行）**

保留「放宽无 `approve` ⇒ 403；收紧 ⇒ 200」，但**必须纳入判据 6 的 428 / 412 / 409 / 403 语义**：
B4a / B4b 共用同一行版本 `$ETAG_V1`、共用同一写服务；403 的断言同时检查
「DB 未变、内存未先变、未自动重试覆盖用户旧版本」，证据 = B4a 原始输出 + **请求前**与 **403 后**的 `program_registry` 行版本读回值；
B4b 收紧成功后 ETag 与行版本同步自增，证据 = B4b 原始输出 + 收紧前后行版本读回值。
**R11/R8**：B4b 的请求体必须与「当前投影」**确有差异**（`B4B_DIFF_EXIT=1` 且 `p2-b4b.diff` 非空），
否则就是「值不变的写」——实现跳过 no-op 会让 `ETAG_V2 != ETAG_V1` 恒 ❌，实现无条件自增则「收紧 ⇒ 200」不证明任何状态迁移。

**R10/A4 三个 key 的采集时序（这是本条唯一的鉴别力来源，不许再退回去）**：
`V_BEFORE`（判据 6 里、`req b4a` **之前**落盘）→ `req b4a` → `V_AFTER_403` → **固定窗口**（`sleep 3`，窗口必须大于后端重试间隔）→ `V_AFTER_WINDOW`
→ 403 后契约投影（全字段）→ 三个 key → **然后**才发 `req b4b`（收紧 200）。顺序颠倒任意一步，本条就退回恒真/恒假。

```bash
# R10/A4：判据 7 不消费 go test ./internal/store（ResetDB 会 TRUNCATE）；DB 证据一律 psql 直查 + 服务端返回体。
V_BEFORE=$(cat /tmp/p2-judge7-v-before.txt)
: "${V_BEFORE:?NO_V_BEFORE_JUDGE7}"
B4A_CODE=$(cat /tmp/p2-b4a.code)
V_AFTER_403=$(psql "$RSI_DB_DSN" -At -c "SELECT version FROM program_registry WHERE id='$ID'")
: "${V_AFTER_403:?NO_V_AFTER_403}"
# no_auto_retry：403 后等固定窗口再读一次 —— 「没自动重试」= 窗口内行版本没被后台重试抬高（不再用 b4b 200 冒充）
sleep 3
V_AFTER_WINDOW=$(psql "$RSI_DB_DSN" -At -c "SELECT version FROM program_registry WHERE id='$ID'")
: "${V_AFTER_WINDOW:?NO_V_AFTER_WINDOW}"
# memory_not_published：403 后的契约投影与「b4a 之前」的投影做**全字段**归一化 diff -u，退出码 0 才算「内存未先变」
curl -sS -f "${AUTH[@]}" -o /tmp/p2-judge7-proj-after.json "$BASE/programs/$ID/evolution-contract"; PROJ_AFTER_EXIT=$?
python3 - <<'P2PY'
from pathlib import Path
import json
def norm(p):
    # R11：取**完整 JSON 全字段**（含顶层 declared / effective_level / version / etag / program_id 等）。
    # 旧写法 `c = d.get('contract', d)` 只比契约子树 ⇒ 顶层字段被先改后回滚也 diff 为 0（假绿）。
    d = json.loads(Path(p).read_text())
    return json.dumps(d, ensure_ascii=False, sort_keys=True, indent=2) + '\n'
Path('/tmp/p2-judge7-proj-before.norm.json').write_text(norm('/tmp/p2-judge7-proj-before.json'))
Path('/tmp/p2-judge7-proj-after.norm.json').write_text(norm('/tmp/p2-judge7-proj-after.json'))
P2PY
diff -u /tmp/p2-judge7-proj-before.norm.json /tmp/p2-judge7-proj-after.norm.json > /tmp/p2-judge7-proj.diff; PROJ_DIFF_EXIT=$?
{
  printf 'db_unchanged=%s\n'         "$( [ "$B4A_CODE" = 403 ] && [ "$V_AFTER_403" = "$V_BEFORE" ] && echo PASS || echo FAIL )"
  printf 'no_auto_retry=%s\n'        "$( [ "$B4A_CODE" = 403 ] && [ "$V_AFTER_WINDOW" = "$V_AFTER_403" ] && echo PASS || echo FAIL )"
  printf 'memory_not_published=%s\n' "$( [ "$B4A_CODE" = 403 ] && [ "$PROJ_AFTER_EXIT" -eq 0 ] && [ "$PROJ_DIFF_EXIT" -eq 0 ] && echo PASS || echo FAIL )"
} > /tmp/p2-judge7-keys.txt
printf 'V_BEFORE=%s V_AFTER_403=%s V_AFTER_WINDOW=%s PROJ_AFTER_EXIT=%s PROJ_DIFF_EXIT=%s\n' \
  "$V_BEFORE" "$V_AFTER_403" "$V_AFTER_WINDOW" "$PROJ_AFTER_EXIT" "$PROJ_DIFF_EXIT"
cat /tmp/p2-judge7-keys.txt
# D4：三个 key 必须都在且为 PASS（缺 key / 非 PASS 一律硬失败）
for k in db_unchanged no_auto_retry memory_not_published; do
  grep -q "^${k}=PASS$" /tmp/p2-judge7-keys.txt || { echo "MISSING_OR_FAIL ${k}"; exit 1; }
done
# 三个 key 都已采集完，才允许发「收紧」请求：它成功会合法抬高行版本
# R11/R8：b4b 必须是**内容真变**的收紧写。旧写法 body 固定 {"max_level":"L1"}，而首个 PUT（判据 6）已把 max_level 收紧到 L1、
#   b4a 被 403 拒后状态仍是 L1 ⇒ 那是**值不变的 no-op 写**：实现若跳过 no-op ⇒ 下面 `ETAG_V2 != ETAG_V1` 恒 ❌（B4B_ETAG_ROW_VERSION_MISMATCH）；
#   实现若无条件自增 ⇒ 「收紧 ⇒ 200」没证明任何状态迁移（证据价值 0）。
#   现在从**当前投影**出发构造收紧：max_level 保持 L1（不再放宽）+ 去掉一个 allowed_change_types（缩小允许集合 = 收紧），并断言内容确有差异。
curl -sS -f "${AUTH[@]}" -o /tmp/p2-b4b-current.json "$BASE/programs/$ID/evolution-contract"; B4B_CUR_EXIT=$?
test "$B4B_CUR_EXIT" -eq 0 -a -s /tmp/p2-b4b-current.json || { echo 'B4B_CURRENT_MISSING'; exit 1; }
python3 - <<'P2PY'
from pathlib import Path
import json
_d = json.loads(Path('/tmp/p2-b4b-current.json').read_text())
# R12/S6：**只取契约子树**。旧写法 `cur = d.get('contract', d)` 在响应缺 `contract` 时会退化成整个响应体
# （含 program_id / etag / version / declared 等顶层字段）⇒ 原样回灌进 PUT body 会被 schema 校验拒成 400。
if 'contract' not in _d:
    raise SystemExit('B4B_NO_CONTRACT_SUBTREE')
cur = _d['contract']
body = json.loads(json.dumps(cur))                      # 深拷贝当前投影
types = body.get('allowed_change_types') or []
assert types, 'B4B_NO_CHANGE_TYPE_TO_DROP'
drop = 'SOURCE' if 'SOURCE' in types else types[-1]     # 收紧 = 缩小允许集合（不是值不变的 no-op）
body['allowed_change_types'] = [t for t in types if t != drop]
body['max_level'] = 'L1'
assert body != cur, 'B4B_NO_REAL_CHANGE'
Path('/tmp/p2-b4-tighten.json').write_text(json.dumps(body) + '\n')
print('B4B_TIGHTEN drop=%s max_level=%s' % (drop, body['max_level']))
P2PY
python3 -c 'import json;d=json.load(open("/tmp/p2-b4b-current.json"));d=d.get("contract",d);print(json.dumps(d,ensure_ascii=False,sort_keys=True,indent=2))' > /tmp/p2-b4b-current.norm.json
python3 -c 'import json;d=json.load(open("/tmp/p2-b4-tighten.json"));print(json.dumps(d,ensure_ascii=False,sort_keys=True,indent=2))' > /tmp/p2-b4b-tighten.norm.json
diff -u /tmp/p2-b4b-current.norm.json /tmp/p2-b4b-tighten.norm.json > /tmp/p2-b4b.diff; B4B_DIFF_EXIT=$?
B4B_DIFF_BYTES=$(wc -c < /tmp/p2-b4b.diff | tr -d ' ')
printf 'B4B_DIFF_EXIT=%s B4B_DIFF_BYTES=%s\n' "$B4B_DIFF_EXIT" "$B4B_DIFF_BYTES"
# R12/S6：**不写死字节数**。`B4B_DIFF_BYTES` 取决于当前投影里 change type 的字面量长度（旧写法记的 `285`
#   换个程序 / 换个投影长度就复现不出来，QA D-6 实测算得 272）⇒ 数字型证据一旦不可复现就等于没有。
#   机器条件只断言「退出码 1（确有差异）+ 字节数 > 0」，具体数值贴原始输出由人看。
test "$B4B_DIFF_EXIT" -eq 1 && test "$B4B_DIFF_BYTES" -gt 0 || { echo 'B4B_NO_REAL_CHANGE'; exit 1; }
diff -u /tmp/p2-b4b-current.norm.json /tmp/p2-b4b-tighten.norm.json || true
req b4b "${AUTH[@]}" -X PUT -H 'Content-Type: application/json' -H "If-Match: $ETAG_V1" --data-binary @/tmp/p2-b4-tighten.json "$BASE/programs/$ID/evolution-contract"
B4B_CODE=$(cat /tmp/p2-b4b.code)
test "$B4B_CODE" = 200 || { echo 'B4B_NOT_200'; exit 1; }
ETAG_V2=$(normalize_etag < /tmp/p2-b4b.headers)
ROW_VERSION_B4B=$(psql "$RSI_DB_DSN" -At -c "SELECT version FROM program_registry WHERE id='$ID'")
printf 'B4B_CODE=%s ETAG_V2=%s ROW_VERSION_B4B=%s\n' "$B4B_CODE" "$ETAG_V2" "$ROW_VERSION_B4B"
test -n "$ETAG_V2" -a "$ETAG_V2" = "$ROW_VERSION_B4B" -a "$ETAG_V2" != "$ETAG_V1" || { echo 'B4B_ETAG_ROW_VERSION_MISMATCH'; exit 1; }
printf 'JUDGE7_OK\n'
cat /tmp/p2-b4a.code /tmp/p2-b4a.headers /tmp/p2-b4a.json /tmp/p2-b4b.code /tmp/p2-b4b.headers /tmp/p2-b4b.json
```

R11/R8 夹具自测（合成当前投影 `max_level=L1` + `allowed_change_types=[PARAMETER,CONFIG,SOURCE]`，实跑上面的构造 + diff 断言）：

```text
B4B_TIGHTEN drop=SOURCE max_level=L1
B4B_DIFF_EXIT=1 B4B_DIFF_BYTES>0（R12/S6：不再写死 285；该值随投影长度变化，旧数已不可复现）
```

**三个 key 的负样本（必须能红；构造思路写死，验收时按此单点变异取证）**：

| key | 假实现会怎么过 | 构造（单点变异） ⇒ 本 key 必须 FAIL |
|---|---|---|
| `db_unchanged` | 先 CAS 落库再把 403 抛回去 | 把审批检查挪到 `SaveRegistryProgram` **之后** ⇒ `V_AFTER_403 = V_BEFORE + 1` ⇒ FAIL |
| `no_auto_retry` | 403 后异步重试并写库 | 拒绝分支后 1s 重新提交一次（`sleep 3` 窗口 > 1s 重试间隔）⇒ `V_AFTER_WINDOW > V_AFTER_403` ⇒ FAIL |
| `memory_not_published` | 先把内存契约改成 `L2` 再返回 403 | 403 分支前调用内存更新 ⇒ 403 后投影全字段 `diff -u` 非 0 ⇒ FAIL |

**三个 key 都不再恒真**：`V_BEFORE` 在请求**前**采集、`no_auto_retry` 用**固定窗口二次读**（不再拿 `B4B_CODE=200` 冒充「没重试」）、
`memory_not_published` 用**全字段 `diff -u` 退出码 0**（不再只看 `max_level != L2`）。

本条在 §9.2 **单独列结果**，不得并入「其他」；P2 未施工期间仍记 `❌ 未取证`，不标 ACCEPTED。

**判据 8 · JobSpec 字段名集合身份 + 4 个包装入口 + 冻结事实逐个断言（§5 Q1 / §12.4 R4）**

- **唯一基础构造函数** `worker.NewJobSpec`（`internal/worker/job.go:121`）；包装入口 **4 个**：
  `agent.candidateJobSpec`（`agent.go:893`）、`worker.NewJobSpecWithAdapter`（`adapter_identity.go:151`）、
  `RegistryJobSpecSource.BuildJobSpecForRun`（`job_spec_source.go:182`）、`controlplane.remoteJobSpec`（`runner.go:814`）。
  **不许按生产者计数口径验收**；4 入口逐个贴 `FrozenContract` / `AdmissionFacts` / `PayloadBinding` 摘要赋值原文。
- **按字段名集合身份断言，不按字段数计数**：`tr -d '[:space:]'` 会删掉换行并把字段粘成一行，
  旧写法 `awk ... | tr -d '[:space:]' | sort` 作废；改用 `sed -E 's/^[[:space:]]+//; s/[[:space:]].*$//'` 保留换行。
  现场复跑命令与原始输出：

```bash
printf '%s\n' JobID IdempotencyKey Attempt ExperimentID CandidateID TaskID ProgramID AdapterID AdapterVersion Configuration Workload Rounds SandboxLimits Source Requirements | sort > /tmp/p2-jobspec-base.txt
awk '/^type JobSpec struct \{/,/^\}/' internal/worker/job.go | grep -oE '^[[:space:]]+[A-Z][A-Za-z]+[[:space:]]' | sed -E 's/^[[:space:]]+//; s/[[:space:]].*$//' | sort > /tmp/p2-jobspec-now.txt
printf 'JOBSPEC_NOW_LINES=%s\n' "$(wc -l < /tmp/p2-jobspec-now.txt | tr -d ' ')"
cat /tmp/p2-jobspec-now.txt
comm -23 /tmp/p2-jobspec-base.txt /tmp/p2-jobspec-now.txt > /tmp/p2-jobspec-missing-old.txt
printf 'MISSING_BASE_FIELDS=%s\n' "$(wc -l < /tmp/p2-jobspec-missing-old.txt | tr -d ' ')"
git grep -nE 'FrozenContract|AdmissionFacts|PayloadBinding' -- internal/worker/job.go; echo "NEW_GROUPS_EXIT=$?"
git grep -n "func NewJobSpec" -- internal/worker/job.go
git grep -nE 'func \(r \*Runner\) candidateJobSpec|func \(s \*RegistryJobSpecSource\) BuildJobSpecForRun|func remoteJobSpec|func NewJobSpecWithAdapter' -- 'internal/**/*.go' ':!*_test.go' > /tmp/p2-jobspec-wrappers.txt
cat /tmp/p2-jobspec-wrappers.txt
printf 'FOUR_WRAPPERS=%s\n' "$(wc -l < /tmp/p2-jobspec-wrappers.txt | tr -d ' ')"
```

原始输出（P2 未施工时的开工基线；`NEW_GROUPS_EXIT=1` 只说明当前源码尚无新结构，**不算验证、也不算「不存在」**）：

```text
JOBSPEC_NOW_LINES=15
AdapterID
AdapterVersion
Attempt
CandidateID
Configuration
ExperimentID
IdempotencyKey
JobID
ProgramID
Requirements
Rounds
SandboxLimits
Source
TaskID
Workload
MISSING_BASE_FIELDS=0
NEW_GROUPS_EXIT=1
internal/worker/job.go:121:func NewJobSpec(actx *adapter.Context, rs benchmark.RunSpec, wl benchmark.Workload, rounds int, req Requirements) JobSpec {
internal/agent/agent.go:893:func (r *Runner) candidateJobSpec(actx *adapter.Context) worker.JobSpec {
internal/controlplane/job_spec_source.go:182:func (s *RegistryJobSpecSource) BuildJobSpecForRun(
internal/controlplane/runner.go:814:func remoteJobSpec(reg *Registry, actx *adapter.Context, spec benchmark.RunSpec, wl benchmark.Workload, rounds int, a adapter.Adapter) (worker.JobSpec, error) {
internal/worker/adapter_identity.go:151:func NewJobSpecWithAdapter(
FOUR_WRAPPERS=4
```

新增三组按 §3.2.0 字段名逐个存在且非空，**集合身份 + `diff -u` 退出码**一起验，不用字段数凑数：

```bash
printf '%s\n' Version Hash Body | sort > /tmp/p2-frozen-expected.txt
printf '%s\n' Kind Level TouchedScopes Targets | sort > /tmp/p2-facts-expected.txt
printf '%s\n' ContractHash FactsHash PayloadHash Writes | sort > /tmp/p2-binding-expected.txt
for group in FrozenContract AdmissionFacts PayloadBinding; do
  file=$(git grep -l "^type ${group} struct" -- 'internal/**/*.go' | head -1)
  if [ -z "$file" ]; then echo "MISSING_STRUCT_$group"; exit 1; fi
  awk -v g="$group" '$0 ~ "^type " g " struct \\{" {on=1} on && /^\}/{exit} on' "$file" \
    | grep -oE '^[[:space:]]+[A-Z][A-Za-z]+[[:space:]]' | sed -E 's/^[[:space:]]+//; s/[[:space:]].*$//' | sort > "/tmp/p2-${group}-now.txt"
done
diff -u /tmp/p2-frozen-expected.txt /tmp/p2-FrozenContract-now.txt; FROZEN_DIFF=$?
diff -u /tmp/p2-facts-expected.txt /tmp/p2-AdmissionFacts-now.txt; FACTS_DIFF=$?
diff -u /tmp/p2-binding-expected.txt /tmp/p2-PayloadBinding-now.txt; BINDING_DIFF=$?
printf 'FROZEN_DIFF=%s FACTS_DIFF=%s BINDING_DIFF=%s\n' "$FROZEN_DIFF" "$FACTS_DIFF" "$BINDING_DIFF"
test "$FROZEN_DIFF" -eq 0 -a "$FACTS_DIFF" -eq 0 -a "$BINDING_DIFF" -eq 0 -a ! -s /tmp/p2-jobspec-missing-old.txt || { echo 'JOBSPEC_FIELD_IDENTITY_FAILED'; exit 1; }
```

4 个包装入口**逐个**贴三组摘要赋值原文与 `JobSpec` JSON 往返（含新字段）运行时解码测试；
`git grep` 命中 0 不算「不存在」，也不算「已验证」：

```bash
for f in internal/agent/agent.go internal/worker/adapter_identity.go internal/controlplane/job_spec_source.go internal/controlplane/runner.go; do
  echo "--- $f ---"
  git grep -nE 'FrozenContract|AdmissionFacts|PayloadBinding' -- "$f" || true
done
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./tests -run '^TestJobSpecFourWrappers/(agent_candidateJobSpec|worker_NewJobSpecWithAdapter|RegistryJobSpecSource_BuildJobSpecForRun|controlplane_remoteJobSpec|json_roundtrip)$' -count=1 -v > /tmp/p2-jobspec-wrappers.log 2>&1; T36_EXIT=$?
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/worker -run '^TestExecutorDetectsTamperedContract/payload_binding_mismatch$' -count=1 -v > /tmp/p2-jobspec-same-kind-changed-payload.log 2>&1; T15_EXIT=$?
printf 'T36_EXIT=%s T15_EXIT=%s\n' "$T36_EXIT" "$T15_EXIT"
grep -nE '^=== RUN|^--- PASS|^--- FAIL|JobSpec|FrozenContract|AdmissionFacts|PayloadBinding' /tmp/p2-jobspec-wrappers.log /tmp/p2-jobspec-same-kind-changed-payload.log
```

判定：旧 15 字段一个不少、三组新字段集合各自 `diff` exit 0、4 入口赋值原文齐备、
T36 JSON 往返与 4 子用例绿、T15「同 `Kind` 改载荷」断言红/绿对账成立；
**删旧字段、漏新事实、同 `Kind` 改载荷**任一负样本不失败即记 ❌（正负对照脚本见 9.3）。

**判据 8-B（单独列，Q1 已并入 P2，不得省略、不得并入「其他」）· 旧 worker 阻断**

claim 时**拒绝低于 `min_worker_version` / 不支持执行前复校的 worker**；
`internal/worker/worker.go:225` 分配时逐项检查带版本能力，缺该能力即
`ErrCapabilityMismatch` / `ErrWorkerUnavailable`；标准 `json` 解码静默忽略新字段
（`client.go:63` / `:70`、无 `DisallowUnknownFields`）是「写好但不跑」的第四个形态，
**不留人工豁免、不归 §12.2.2 #11 人工确认**。现场坐标与 T37 取证命令：

```bash
git grep -nE 'json\.(NewDecoder|Unmarshal)|DisallowUnknownFields' -- internal/worker/client.go
sed -n '225,225p' internal/worker/worker.go
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/worker -run '^TestOldWorkerClaimRejected/(below_min_worker_version|missing_prerecheck_capability)$' -count=1 -v > /tmp/p2-judge8b-claim.log 2>&1; T37_EXIT=$?
printf 'T37_EXIT=%s\n' "$T37_EXIT"
grep -nE '^=== RUN|^--- PASS|^--- FAIL|old_worker_rejected|new_worker_allowed|standard_json_decoder|min_worker_version' /tmp/p2-judge8b-claim.log
```

原始坐标输出：

```text
internal/worker/client.go:63:		_ = json.Unmarshal(data, &e)
internal/worker/client.go:70:		if err := json.Unmarshal(data, out); err != nil {
	for _, cap := range req.Capabilities {
```

证据 = 老 worker 夹具 claim 被拒 + 新 worker 放行 + 标准 `json` 解码运行时测试 + T37 两个子用例原始输出。
本条与 G1/G2/G3 挂点活性并列，§9.2 单独给结果，不并入「其他」，P2 未施工期间仍记 `❌ 未取证`。

**判据 9 · 五形态矩阵逐格取证：值域、证据身份与重数机器判定（Q2 / Q4 / Q5 / §7.4 / §12.4 R4）**

**F1 固定 L1**：`L1` 是值域下界，**没有合法的「低于 L1 天花板」夹具**；
不得宣称 F1 自然产生超天花板候选，**不得用作用域拒绝（`SCOPE_NOT_ALLOWED`）代证天花板拒绝
（`LEVEL_ABOVE_CEILING`）**。五形态分别报告三路证据
「**本形态真实拥有的支线门禁证据 / 本形态真实拥有的完整四查 / 高层事实防御测试**」（B7：**只填本形态真实拥有的**，
不得用别的形态的 T 填空；确实没有（F3/F4 的 G1、F4 的 G2 由发起侧继承）就写 `N/A` + 理由），每格一份独立原始输出；
**F1② 完整四查按 §7.4 改为 `T13 + M-C1/M-C2`**，不再用 F2 的 `T10 + M-B` 错形态代证：

| 形态 | 门禁数 | ① 本形态真实拥有的支线门禁证据 | ② 本形态真实拥有的完整四查（含产出冻结事实） | ③ 高层事实防御测试（隔离夹具） |
|---|---|---|---|---|
| F1 | ✓✓ | `G1-engine-pregen`：`T13 + M-C1/M-C2`（`/tmp/p2-evidence-F1-real_branch_rejection.log`） | `G2-engine-loop`：**`T13 + M-C1/M-C2`**（`/tmp/p2-evidence-F1-complete_four_checks.log`；`T10 + M-B` 是 **F2** 证据，不得配给 F1）。**注明**：F1 的 G1 与 G2 在同一 `(*Engine).Run` 内相邻两角色，**共用 T13 但断言点不同**——G1 断言「`Propose` 前拒绝」、G2 断言「预算前拒绝」 | T20 的 F1 形态 + `M-F`（`/tmp/p2-evidence-F1-high_level_defense.log`，标注「防御测试，不是生产观测」） |
| F2 | ✓✓✓ | `G1-config-branch`：`T10 + M-A`（`/tmp/p2-evidence-F2-real_branch_rejection.log`） | `G2-candidate-loop`：`T12 + M-B`（`/tmp/p2-evidence-F2-complete_four_checks.log`） | T20 的 F2 形态 + `T1/T28 + M-O`（`/tmp/p2-evidence-F2-high_level_defense.log`） |
| F3 | ✓✓✓ | **`N/A — G1 由发起侧继承`**（F3 从远端 worker 开始，上游 F1/F2 已过 G1/G2；本形态**没有**自己的支线门禁证据，不得用 G3 用例冒充） | `G3-worker-boundary`：`T15 + M-N`（`/tmp/p2-evidence-F3-complete_four_checks.log`）；G3 断言 `executor.go:181` 的 `e.resolve(spec.AdapterID)` adapter resolve 为 0，**不写 claim HTTP 为零**。**单列注明**：`T14/T24 + M-D` 属「③ 执行前复校（G3）」，**不是**支线门禁证据，不得反填到 ① | T20 的 F3 形态 + `M-D`（`/tmp/p2-evidence-F3-high_level_defense.log`）；`T14/T24 + M-D` 的执行前复校证据亦归此列口径 |
| F4 | ✓✓ | **`N/A — G1/G2 由发起侧继承`**（进程内回退不重新走支线准入，§3.4.2「F4 / F2 的区分」） | `G2-candidate-loop`：`T22 的 F4 Run B + M-B`（`/tmp/p2-evidence-F4-complete_four_checks.log`，**不用 T12**——T12 是 F2 路径） | T20 的 F4 形态 + `M-B`（`/tmp/p2-evidence-F4-high_level_defense.log`） |
| F5 | **✓✓** | `G1-source-branch`：`T11`（`/tmp/p2-evidence-F5-real_branch_rejection.log`） | `G3-source-final`：`T16 + M-E` 汇合终校（`/tmp/p2-evidence-F5-complete_four_checks.log`；两生成分支汇合后、`Build` 之前；**G2 并入终校、不重复计数**） | T20 的 F5 形态 + `M-E`（`/tmp/p2-evidence-F5-high_level_defense.log`） |

> **`role_id` 一致性规则（B7 / R8）**：本表每格填的 `role_id` 必须能在 §3.4.1 找到，且该角色「覆盖形态」列包含本形态
> （`G1-engine-pregen` / `G2-engine-loop` → F1；`G1-config-branch` / `G2-candidate-loop` → F2；`G3-worker-boundary` → F3；
> `G2-candidate-loop` → F4；`G1-source-branch` / `G3-source-final` → F5）。**找不到或形态不符 ⇒ 该格记 `N/A` 并给理由，
> 不得用别的形态的 T 填空**。③ 列是隔离夹具的防御测试，不填 `role_id`、只填 T/M 编号。

- **F5 以 worktree 文件写入次数为零作证的判据是假话**：`internal/agent/agent.go:1459`
  `CreateSourceWorktree` 在 `:1549` `ApplyPatch` **之前**已建 worktree 并复制测试资产；
  coding-agent 分支 `:1506` 根本不调 `ApplyPatch`；容器模式 `:1852` 把 worktree 放进原 `WorkDir`。
  改判据为「**原工程受保护内容零写入 + 隔离 worktree 拒绝后清理 + `Build`(`:1556`)/`RunTests`(`:1573`)/评价次数为零**」，
  **不许用 `ApplyPatch==0` 当证据**；门禁数 **✓✓**，不许 ✓✓✓。
- **F3 的 G3 不能断言 claim HTTP 为零**：复校前 claim 已完成；断言 `e.resolve` adapter resolve 次数 == 0，
  Run A 正向对照仍须含 claim HTTP > 0，证明夹具真走到生产路径。
- **每格 Run A 正向对照 + Run B 拒绝**（T22/T23）：Run A 放行契约 ⇒ 该形态副作用计数 **> 0**；
  Run B 拒绝契约 ⇒ **同一副作用 == 0**，且 §3.5 的 7 字段结构化事件带 `stage` / `code` / `form_id`。
  副作用身份按 T23 逐形态归属被测候选和阶段（F1 `Propose`/`cm.Add`/`ApplyConfiguration`、
  F2 `CompleteJSON`、F3 resolver + claim HTTP、F4 `beginAttempt`、F5 `CreateSourceWorktree`/`ApplyPatch`）。
  断言**副作用没发生**而非返回值（返回值能被恒 PASS 包装器伪造）。

**`side_effect_count` 的唯一来源（B6 / R8）**：`/tmp/p2-matrix-events.jsonl` 的**唯一生产者是 T22 夹具**（§7.2 T22 行内规定：
在 `t.Fatalf` 前按 `record_kind` 追加写）。其中 `record_kind="summary"` 的 `side_effect_count`
**必须**来自生产路径的计数器（副作用处 `atomic.Int64.Add(1)`，事件里带 `counter_value = counter.Load()`，summary 直接读该计数），
**不得**由夹具写死常量。机器判定：每形态 `RunA.side_effect_count == max(该形态 event 的 counter_value)`、
`RunB.side_effect_count == 0`、且每形态至少一条生产事件（否则「写死 1 但生产为 0」会被误判为绿）。
判据 9 **只认这个文件**，不认验收员自造的同名文件。

**完整解析证据记录，先验证值域，再对预期证据身份及重数比对**：
`/tmp/p2-matrix-events.jsonl` 每行是 JSON；`record_kind="event"` 是允许合法多次出现的原始事件，
`record_kind="summary"` 是每格验收摘要。**禁止先裁掉 `F6` 再去重**；任何 `form_id` 不在 `F1–F5` 值域都直接失败。
**「重数」由「每个预期摘要身份恰好一次」承担**：`any(c[x] != 1 for x in want)` 天然同时覆盖缺格与重复，
`any(x not in want for x in ids)` 抓额外 id；身份条件精简成两条 `or`。被删的 `any(v > 1 for v in c.values())`
与前一项冗余、不是独立承重检查，正文不把值域、恰好一次、额外 id 误写成三层各自承重。
预期摘要身份 = 5 形态 × 3 路证据 + 5 形态 × Run A/B，现场点数命令与原始输出：

```bash
python3 - <<'P2PY'
from pathlib import Path
import json
from collections import Counter
forms = ['F1','F2','F3','F4','F5']
paths = ['real_branch_rejection','complete_four_checks','high_level_defense']
want = [f'{f}/{p}' for f in forms for p in paths] + [f'{f}/Run{r}' for f in forms for r in ['A','B']]
print('EXPECTED_SUMMARY_IDS=%d' % len(want))
def make(name, summaries, events=None):
    rows = [dict(record_kind='event', form_id=f, event_seq=i) for i,f in enumerate(events or forms*2)]
    rows += [dict(record_kind='summary', form_id=s.split('/')[0], evidence_id=s, side_effect_count=(1 if s.endswith('RunA') else 0)) for s in summaries]
    Path('/tmp/p2-matrix-%s.jsonl' % name).write_text(''.join(json.dumps(r, ensure_ascii=False)+'\n' for r in rows))
make('good', want)
make('bad_f6', want, forms*2+['F6'])
make('bad_extra', want+['F3/Extra'])
make('bad_duplicate', want+[want[0]])
def verify(path):
    recs = [json.loads(x) for x in Path(path).read_text().splitlines()]
    if any(r.get('form_id') not in forms for r in recs): return False, 'DOMAIN_FAIL'
    summaries = [r for r in recs if r.get('record_kind') == 'summary']
    ids = [r['evidence_id'] for r in summaries]
    c = Counter(ids)
    if any(c[x] != 1 for x in want) or any(x not in want for x in ids):
        return False, 'SUMMARY_IDENTITY_FAIL'
    # R9/D5：本段只验「值域 + 摘要身份」；side_effect_count 一律由下方「唯一解析器」按 max(counter_value) 比对。
    return True, 'PASS'
for name in ['good','bad_f6','bad_extra','bad_duplicate']:
    ok, reason = verify('/tmp/p2-matrix-%s.jsonl' % name)
    print('%s=%s%s' % (name.upper(), 'PASS' if ok else 'FAIL', '' if ok else ' '+reason))
P2PY
```

原始输出（正常样本通过；额外 `F6`、额外摘要、重复摘要全部失败）：

```text
EXPECTED_SUMMARY_IDS=25
GOOD=PASS
BAD_F6=FAIL DOMAIN_FAIL
BAD_EXTRA=FAIL SUMMARY_IDENTITY_FAIL
BAD_DUPLICATE=FAIL SUMMARY_IDENTITY_FAIL
```

**B6 活性对照（`side_effect_count` 必须来自生产计数器）**：构造「夹具把 `RunA` 的 `side_effect_count` 写死 `1`，
但生产计数器为 `0`（该形态根本没跑副作用）」的坏样本，证明新加的「必须来自生产计数器」断言会红；否则这条只是文字：

```python
from pathlib import Path
import json

forms = ['F1', 'F2', 'F3', 'F4', 'F5']

def verify(path):
    recs = [json.loads(x) for x in Path(path).read_text().splitlines()]
    if any(r.get('form_id') not in forms for r in recs):
        return False, 'DOMAIN_FAIL'
    events = [r for r in recs if r.get('record_kind') == 'event']
    summaries = [r for r in recs if r.get('record_kind') == 'summary']
    # 每形态生产计数器峰值 = 该形态 event 的 counter_value 最大值（无 event ⇒ 0）
    peak = {}
    for f in forms:
        vals = [r.get('counter_value', 0) for r in events if r.get('form_id') == f]
        peak[f] = max(vals) if vals else 0
    for s in summaries:
        f = s['form_id']
        want = peak[f] if s['evidence_id'].endswith('/RunA') else 0
        if s.get('side_effect_count') != want:
            return False, 'SIDE_EFFECT_SOURCE_FAIL %s summary=%s production=%s' % (
                s['evidence_id'], s.get('side_effect_count'), want)
    if any(peak[f] == 0 for f in forms):
        return False, 'NO_PRODUCTION_EVENT %s' % [f for f in forms if peak[f] == 0]
    return True, 'PASS'

def make(name, run_a=True):
    rows = []
    for i, f in enumerate(forms):
        c = 0
        if run_a:
            c += 1
            rows.append(dict(record_kind='event', form_id=f, stage='G2', code='', counter_value=c, event_seq=i))
        rows.append(dict(record_kind='summary', form_id=f, evidence_id=f + '/RunA', side_effect_count=(c if run_a else 0)))
        rows.append(dict(record_kind='summary', form_id=f, evidence_id=f + '/RunB', side_effect_count=0))
    Path('/tmp/p2-b6-%s.jsonl' % name).write_text(
        ''.join(json.dumps(r, ensure_ascii=False) + '\n' for r in rows))

make('good')
make('bad_hardcoded', run_a=False)
rows = []
for i, f in enumerate(forms):
    rows.append(dict(record_kind='summary', form_id=f, evidence_id=f + '/RunA', side_effect_count=1))  # 写死 1
    rows.append(dict(record_kind='summary', form_id=f, evidence_id=f + '/RunB', side_effect_count=0))
Path('/tmp/p2-b6-bad_hardcoded.jsonl').write_text(
    ''.join(json.dumps(r, ensure_ascii=False) + '\n' for r in rows))

for name in ['good', 'bad_hardcoded']:
    ok, reason = verify('/tmp/p2-b6-%s.jsonl' % name)
    print('%s=%s%s' % (name.upper(), 'PASS' if ok else 'FAIL', '' if ok else ' ' + reason))
```

原始输出（好样本通过、写死 `1` 的坏样本红）：

```text
GOOD=PASS
BAD_HARDCODED=FAIL SIDE_EFFECT_SOURCE_FAIL F1/RunA summary=1 production=0
```

验收时用同一个解析器读真实 `/tmp/p2-matrix-events.jsonl`，并保留 `form_id` 值域的 `diff -u` 退出码；
`sort -u` 只能在值域验证通过之后用于「值域集合」展示，**不得用来抹掉重复摘要**：

```bash
python3 - <<'P2PY'
from pathlib import Path
import json
from collections import Counter
forms = ['F1','F2','F3','F4','F5']
paths = ['real_branch_rejection','complete_four_checks','high_level_defense']
want = [f'{f}/{p}' for f in forms for p in paths] + [f'{f}/Run{r}' for f in forms for r in ['A','B']]
recs = [json.loads(x) for x in Path('/tmp/p2-matrix-events.jsonl').read_text().splitlines()]
assert all(r.get('form_id') in forms for r in recs), 'FORM_ID_DOMAIN_FAIL'
Path('/tmp/p2-form-id-domain-actual.txt').write_text('\n'.join(sorted({r['form_id'] for r in recs}))+'\n')
summaries = [r for r in recs if r.get('record_kind') == 'summary']
counts = Counter(r['evidence_id'] for r in summaries)
missing = [x for x in want if counts[x] != 1]
extra = [x for x in counts if x not in want]
duplicate = [x for x, n in counts.items() if n > 1]
print('SUMMARY_MISSING=%d SUMMARY_EXTRA=%d SUMMARY_DUPLICATE=%d' % (len(missing), len(extra), len(duplicate)))
assert not missing and not extra and not duplicate, 'SUMMARY_IDENTITY_FAIL'
# R9/D5：真实件的 side_effect_count 用与「B6 活性对照段」完全相同的唯一解析器 ——
# 每形态 RunA.side_effect_count 必须 == 该形态生产事件 max(counter_value)，RunB == 0，且每形态至少一条生产事件；
# 不再用只判 >0 / ==0 的弱解析器（那会让「夹具写死 1、生产为 0」在真实件上蒙混变绿）。
events = [r for r in recs if r.get('record_kind') == 'event']
peak = {}
for f in forms:
    vals = [r.get('counter_value', 0) for r in events if r.get('form_id') == f]
    peak[f] = max(vals) if vals else 0
for f in forms:
    a = next(r for r in summaries if r['evidence_id'] == f'{f}/RunA')
    b = next(r for r in summaries if r['evidence_id'] == f'{f}/RunB')
    if a['side_effect_count'] != peak[f]:
        raise SystemExit('SIDE_EFFECT_SOURCE_FAIL %s/RunA summary=%s production=%s' % (f, a['side_effect_count'], peak[f]))
    if b['side_effect_count'] != 0:
        raise SystemExit('RUNB_SIDE_EFFECT_NONZERO %s=%s' % (f, b['side_effect_count']))
    if peak[f] == 0:
        raise SystemExit('NO_PRODUCTION_EVENT %s' % f)
print('RUN_AB_SIDE_EFFECT=PASS (side_effect_count == max(counter_value); 唯一解析器)')
P2PY
printf 'F1\nF2\nF3\nF4\nF5\n' > /tmp/p2-form-id-domain-expected.txt
diff -u /tmp/p2-form-id-domain-expected.txt /tmp/p2-form-id-domain-actual.txt; FORM_DIFF_EXIT=$?
printf 'FORM_DIFF_EXIT=%s\n' "$FORM_DIFF_EXIT"
test "$FORM_DIFF_EXIT" -eq 0 || { echo 'ACCEPTED=false'; exit 1; }
```

> **R9/D5 唯一解析器声明**：判据 9 的 `side_effect_count` 判定**只有一个规则**——每形态 `RunA.side_effect_count == 该形态生产事件 max(counter_value)`、
> `RunB.side_effect_count == 0`、每形态至少一条生产事件；「B6 活性对照段」的 `verify` 与真实件（上面的 python 段）**共用这条规则**，
> **已删除只判 `>0 / ==0` 的弱解析器**（它会让「夹具写死 1、生产 0」在真实件上变绿，是 D5 的假绿通道）。合成 5 个坏样本（`bad_f6`/`bad_extra`/`bad_duplicate`/`bad_hardcoded`）都必须红。

**导出与夹具写入逐条 `diff -u`（B6：证明判据 9 证的确实是生产事件，不是验收员自造文件）**：
同一 `RSI_DB_DSN` 直查 §3.5 的**事件落库表**（与 `emitAdmissionEvent(...)` 写入同一张物理表，**表名写死 `admission_events`**（§5 已登记 `internal/model/admission_event.go` 与迁移）、
**禁止换成夹具自造文件或另建副本表**），导出 `stage / candidate_id / role_id / form_id / verdict / code / reason`（七个事件字段）+ `counter_value`，
与夹具写入的 `/tmp/p2-matrix-events.jsonl` 投影同列、`sort` 后 `diff -u`，**退出码必须为 0**：

```bash
# R12/S5：表名写死 `admission_events`（不再由施工「填写」占位）——§5 已登记 model（8 列）+ 迁移 + emitAdmissionEvent 宿主；
#   第 8 列 counter_value 是 §3.5 明示的**对账用附加列**，不属 7 字段拒绝事件 schema。
EVENTS_TABLE=admission_events
psql "$RSI_DB_DSN" -At -F $'\t' -c "SELECT stage, candidate_id, role_id, form_id, verdict, code, reason, counter_value FROM ${EVENTS_TABLE} ORDER BY 1,2,3,4,8" > /tmp/p2-matrix-events-export.tsv; EXPORT_EXIT=$?
python3 -c 'import json,sys; [print("\t".join([r.get("stage",""),str(r.get("candidate_id","")),r.get("role_id",""),r.get("form_id",""),r.get("verdict",""),r.get("code",""),r.get("reason",""),str(r.get("counter_value",0))])) for r in map(json.loads, open("/tmp/p2-matrix-events.jsonl")) if r.get("record_kind")=="event"]' | sort > /tmp/p2-matrix-events-fixture.tsv; PROJ_EXIT=$?
diff -u /tmp/p2-matrix-events-export.tsv /tmp/p2-matrix-events-fixture.tsv; EVENTS_DIFF_EXIT=$?
printf 'EXPORT_EXIT=%s PROJ_EXIT=%s EVENTS_DIFF_EXIT=%s\n' "$EXPORT_EXIT" "$PROJ_EXIT" "$EVENTS_DIFF_EXIT"
test "$EVENTS_DIFF_EXIT" -eq 0 || { echo 'EVENTS_SOURCE_MISMATCH'; echo 'ACCEPTED=false'; exit 1; }
```

**按文件身份而不是 `ls | wc -l` 计数**：15 份三路证据日志 + 10 份 Run A/B 日志 + **1 份生产者文件 `/tmp/p2-matrix-events.jsonl`** 逐文件 `test -s`；
每格 Run A 计数 > 0 / Run B 同一计数 == 0 由上面 JSONL 摘要机器判定，
`diff` exit 0、值域精确匹配、摘要无缺格 / 无额外格 / 无重复、所有文件非空四条同时成立才允许写 ✅：

**R11/R5：26 份的组成写清（防「26 文件 / 25 独立证据」的等量替换）** = **15 份三路证据（13 条 `gen_ev` + 2 份 N/A 说明）+ 10 份 Run A/B + 1 份 handler 表**，
且 `p2-evidence-plan.tsv` 的 26 行的 `-run` 两两不同（`(pkg, -run)` 元组唯一）。

**R11/R6：子测试 PASS 行有 4 空格缩进（`go1.22.5` 实测）** —— `-v` 下父测试 `--- PASS:` 顶格、子测试 `--- PASS:` 前有 4 个空格
（`od -c` 实测 `\n` 后 4 个空格再 `- - -`），故旧的 `^--- PASS:` 对**所有子测试身份**恒失配（`EVIDENCE_NO_PASS` 恒触发）。实测：

```text
grep -cE '^--- PASS: TestAdmit/SCOPE_NOT_ALLOWED '            sub_v.log  → 0   # 旧式，恒失配
grep -cE '^[[:space:]]*--- PASS: TestAdmit/SCOPE_NOT_ALLOWED ' sub_v.log  → 1   # 现式，命中
grep -cE '^=== RUN   TestAdmit/SCOPE_NOT_ALLOWED$'             sub_v.log  → 1   # RUN 行无缩进，不要顺手改
```

**R10/A7：每份证据都必须有唯一生成命令（旧写法零生成命令 ⇒ `echo x` 就能过 `test -s` + `grep -qF`，25 份可整份复制）**。
统一生成器把**命令与身份写进文件首行**，再断言「首行命令」「`=== RUN` 身份」「`--- PASS` 身份」三件套——
复制别的形态的 log、或只 echo 一个测试名，都会在「首行命令 / 身份」这一关当场红：

```bash
# R13/R5：**改自跑**（不再由施工方交 log）。旧写法 `gen_ev` 是「跑一次 + cp 26 份各改首行」的攻击面：
#   一次真跑后每份只加一行唯一注释 ⇒ 26 个不同 hash ⇒ 旧断言全过、`go test` 实际执行 0 次（QA B-3 / 架构师 C-3）。
#   现由**验证器自己**执行 26 次 `go test`，stdout 在内存里判定（落盘只作展示）。
#   26 份的**生成命令与身份**在下面 /tmp/p2-evidence-plan.tsv 里（单一定义源），由 gen_evidence.py 消费。
```

**R13/R5 判定口径（替代「施工方交 26 份 log」）**：26 份**由验证器自己跑出来**（`gen_evidence.py` 逐行执行 `go test`，
stdout 在内存里判定，落盘只作展示）；每份必须满足：退出码 0、`^=== RUN   <ident>$`、`^\s*--- PASS: <ident> `、
**隔离断言**（该份 stdout 里出现的**所有** `^=== RUN   (\S+)$` 身份必须与 `ident` 同路径：自身 / 祖先 / 后代，
与 §9.1 判据 2 ⑤ 同语义 —— 挡住「一份父 log 冒充多份」）。另保留三条计数锚（计划 26 行 / 身份串唯一 26 /
`(pkg, -run 正则)` 元组唯一 26 / 正文 hash 唯一 26）。
**`EVIDENCE_FILES=PASS` 单列不构成 ACCEPTED 依据**：判据 9 的另一半「DB 导出与生产计数器 `diff -u`」必须**由验证器自己执行**
并同时成立；两项缺一 ⇒ 该格未验证。

```bash
cat > /tmp/p2-evidence-plan.tsv <<'TSV'
/tmp/p2-evidence-F1-real_branch_rejection.log	./internal/optimizer	^TestRulePathRejectedBeforeCandidateCreated$	TestRulePathRejectedBeforeCandidateCreated
/tmp/p2-evidence-F1-complete_four_checks.log	./internal/optimizer	^TestRulePathRejectedBeforeBudget$	TestRulePathRejectedBeforeBudget
/tmp/p2-evidence-F1-high_level_defense.log	./tests	^TestOverCeilingRejectedInAllFiveExecutionForms$/^F1$	TestOverCeilingRejectedInAllFiveExecutionForms/F1
/tmp/p2-evidence-F2-real_branch_rejection.log	./internal/agent	^TestConfigBranchRejectedBeforeModelCall$	TestConfigBranchRejectedBeforeModelCall
/tmp/p2-evidence-F2-complete_four_checks.log	./internal/agent	^TestCandidateRejectedBeforeBudgetReserved$	TestCandidateRejectedBeforeBudgetReserved
/tmp/p2-evidence-F2-high_level_defense.log	./tests	^TestOverCeilingRejectedInAllFiveExecutionForms$/^F2$	TestOverCeilingRejectedInAllFiveExecutionForms/F2
/tmp/p2-evidence-F3-complete_four_checks.log	./internal/worker	^TestExecutorDetectsTamperedContract$	TestExecutorDetectsTamperedContract
/tmp/p2-evidence-F3-high_level_defense.log	./tests	^TestOverCeilingRejectedInAllFiveExecutionForms$/^F3$	TestOverCeilingRejectedInAllFiveExecutionForms/F3
/tmp/p2-evidence-F4-complete_four_checks.log	./tests	^TestFiveFormsPairedFixture$/^F4$	TestFiveFormsPairedFixture/F4
/tmp/p2-evidence-F4-high_level_defense.log	./tests	^TestOverCeilingRejectedInAllFiveExecutionForms$/^F4$	TestOverCeilingRejectedInAllFiveExecutionForms/F4
/tmp/p2-evidence-F5-real_branch_rejection.log	./internal/agent	^TestSourceBranchRejectedBeforeWorktree$	TestSourceBranchRejectedBeforeWorktree
/tmp/p2-evidence-F5-complete_four_checks.log	./internal/agent	^TestSourcePatchRejectedBeforeWrite$	TestSourcePatchRejectedBeforeWrite
/tmp/p2-evidence-F5-high_level_defense.log	./tests	^TestOverCeilingRejectedInAllFiveExecutionForms$/^F5$	TestOverCeilingRejectedInAllFiveExecutionForms/F5
/tmp/p2-evidence-F3-real_branch_rejection.log	N/A	F3	N/A:F3
/tmp/p2-evidence-F4-real_branch_rejection.log	N/A	F4	N/A:F4
/tmp/p2-matrix-F1-RunA.log	./tests	^TestFiveFormsPairedFixture$/^F1/RunA$	TestFiveFormsPairedFixture/F1/RunA
/tmp/p2-matrix-F1-RunB.log	./tests	^TestFiveFormsPairedFixture$/^F1/RunB$	TestFiveFormsPairedFixture/F1/RunB
/tmp/p2-matrix-F2-RunA.log	./tests	^TestFiveFormsPairedFixture$/^F2/RunA$	TestFiveFormsPairedFixture/F2/RunA
/tmp/p2-matrix-F2-RunB.log	./tests	^TestFiveFormsPairedFixture$/^F2/RunB$	TestFiveFormsPairedFixture/F2/RunB
/tmp/p2-matrix-F3-RunA.log	./tests	^TestFiveFormsPairedFixture$/^F3/RunA$	TestFiveFormsPairedFixture/F3/RunA
/tmp/p2-matrix-F3-RunB.log	./tests	^TestFiveFormsPairedFixture$/^F3/RunB$	TestFiveFormsPairedFixture/F3/RunB
/tmp/p2-matrix-F4-RunA.log	./tests	^TestFiveFormsPairedFixture$/^F4/RunA$	TestFiveFormsPairedFixture/F4/RunA
/tmp/p2-matrix-F4-RunB.log	./tests	^TestFiveFormsPairedFixture$/^F4/RunB$	TestFiveFormsPairedFixture/F4/RunB
/tmp/p2-matrix-F5-RunA.log	./tests	^TestFiveFormsPairedFixture$/^F5/RunA$	TestFiveFormsPairedFixture/F5/RunA
/tmp/p2-matrix-F5-RunB.log	./tests	^TestFiveFormsPairedFixture$/^F5/RunB$	TestFiveFormsPairedFixture/F5/RunB
/tmp/p2-handler-table.log	./internal/controlplane	^TestEvolutionHTTPStatusMatrix$	TestEvolutionHTTPStatusMatrix
TSV
python3 - <<'P2PY'
# R13/R5：26 份证据**由验证器自己跑出来**（判定在内存里，落盘只作展示）。以下断言逐条对应旧 bash 版：
#   计划 26 行 / 身份串唯一 26 / (pkg,-run) 元组唯一 26 / 正文 hash 唯一 26 —— 旧版的三条计数锚全部保留，
#   另加 R13 的**隔离断言**（每份 stdout 里出现的所有 `=== RUN` 身份必须与本身份同路径）。
import os, re, sys, subprocess, hashlib
from pathlib import Path

REPO = '/Users/zmb/study/RSIPlateform'
GO = '/Users/zmb/rsi-toolchain/go/bin/go'
plan = [l.split('\t') for l in Path('/tmp/p2-evidence-plan.tsv').read_text().splitlines() if l.strip()]

def fail(m):
    print('EVIDENCE_SELFRUN=FAIL ' + m)
    print('ACCEPTED=false'); sys.exit(1)

def path_related(a, b):          # 自身 / 祖先 / 后代（与 §9.1 判据 2 ⑤ 同语义）
    return a == b or a.startswith(b + '/') or b.startswith(a + '/')

if len(plan) != 26: fail('EVIDENCE_PLAN_NOT_26=%d' % len(plan))
if len({r[3] for r in plan}) != 26: fail('EVIDENCE_IDENTITY_NOT_UNIQUE')
if len({(r[1], r[2]) for r in plan}) != 26: fail('EVIDENCE_CMD_NOT_UNIQUE')

bodies = set()
for f, pkg, runre, ident in plan:
    if pkg == 'N/A':
        text = '# N/A：%s 无真实支线可驱动（本格不取证；理由见 §9.2 对应形态行）\n' % ident.split(':')[-1]
    else:
        try:
            r = subprocess.run([GO, 'test', pkg, '-run', runre, '-count=1', '-v'], cwd=REPO,
                               capture_output=True, text=True,
                               env={**os.environ, 'CGO_ENABLED': '0'}, timeout=300)
        except subprocess.TimeoutExpired:
            fail('TIMEOUT %s（go test 超过 300s）' % f)
        if r.returncode != 0:
            fail('EVIDENCE_TEST_FAILED %s rc=%d tail=%r' % (f, r.returncode, (r.stdout or '')[-400:]))
        out = r.stdout or ''
        if not re.search(r'^=== RUN   %s$' % re.escape(ident), out, re.M):
            fail('EVIDENCE_NO_RUN %s' % f)
        if not re.search(r'^\s*--- PASS: %s ' % re.escape(ident), out, re.M):
            fail('EVIDENCE_NO_PASS %s' % f)
        for m in re.finditer(r'^=== RUN   (\S+)$', out, re.M):
            if not path_related(ident, m.group(1)):
                fail('EVIDENCE_NOT_ISOLATED %s：本份 -run 跑出了同族兄弟 %s' % (f, m.group(1)))
        text = '# CMD: go test %s -run %s -count=1 -v\n' % (pkg, runre) + out
    Path(f).write_text(text)
    bodies.add(hashlib.sha256(text.encode()).hexdigest())

if len(bodies) != 26:
    fail('EVIDENCE_BODY_DUPLICATED uniq=%d（26 份里出现完全相同正文 ⇒ 有整份复制）' % len(bodies))
ev = Path('/tmp/p2-matrix-events.jsonl')
if not ev.exists() or ev.stat().st_size == 0: fail('MISSING_OR_EMPTY=p2-matrix-events.jsonl')
if 'record_kind' not in ev.read_text(): fail('EVIDENCE_IDENTITY_MISSING=p2-matrix-events.jsonl:record_kind')
print('EVIDENCE_SELFRUN=PASS rows=26 自跑 26 次 go test（内存判定）+ 隔离断言 + 正文 hash 唯一=%d' % len(bodies))
print('EVIDENCE_FILES=PASS (26 份逐文件：验证器自跑首行命令 + === RUN 身份 + --- PASS 身份 + 同路径隔离)')
P2PY
```

R11/R5 实测（直接对 `p2-evidence-plan.tsv` 量；`cut -f4` / `cut -f2,3` 口径）：

```text
改前 rows=26 ident_unique=24 tuple_unique=25   dup ident: ['TestFiveFormsPairedFixture/F4/RunB', 'N/A']   dup tuple: [('./tests', '^TestFiveFormsPairedFixture$/^F4/RunB$')]
改后 rows=26 ident_unique=26 tuple_unique=26   dup ident: []   dup tuple: []
```

R12/S4 正文 hash 去重的正负样本（合成 26 份证据实测：正例 26 个不同正文；把 `e05` 整份拷成 `e06` 只改首行 ⇒ 25；
并用 `tail -n +2` 口径做对照，证明那个写法会恒 24）：

```text
正例 uniq=26
--- 负样本：拷贝 e05 覆盖 e06，只改首行（QA B-3 的攻击）
负样本 uniq=25
EVIDENCE_BODY_DUPLICATED uniq=25
ACCEPTED=false
--- 对照：用 tail -n +2 的口径在正例上会怎样
tail口径 uniq=24（两份 N/A 塌成同一空正文 ⇒ 恒 24）
```

**任一格未验证 ⇒ 不 ACCEPTED** 落成机器可判断言：任一文件缺失 / 为空、值域含 `F6` 或额外形态、
`diff` 非 0、摘要缺 / 额外 / 重复、Run A 副作用不大于 0、Run B 副作用不等于 0、
**`side_effect_count` 与生产计数器不一致**、**事件导出与夹具写入 `diff` 非 0**、
**26 份证据正文 hash 有重复（`EVIDENCE_BODY_DUPLICATED`，R12/S4）**、**某份 `-run` 跑出了同族兄弟
（`EVIDENCE_NOT_ISOLATED`，R13/R5）**、**`go test` 超过 300s（`TIMEOUT`）** ⇒ `ACCEPTED=false`。
**不许留 R8 的人工逃生口**：不得用「某人看一眼」「本地造不出写未验证」「其余格绿」替代上述断言。

### 9.2 逐条结果口径（AGENTS.md 结项四问④）

| # | 判据 | 结果 | 原始输出（必须贴出，缺则记 ❌） |
|---|---|---|---|
| 1 | 构建 / `gofmt` / `go vet`：开工前固定 BASE、验收记录 BASE/AFTER、显式 `cd` 两个 worktree、保存上游退出码、vet 诊断身份比较、正负对照 | ❌ 未取证 | `/tmp/p2-base-meta.txt`、`/tmp/p2-base-after.txt`、`/tmp/p2-build.log`、`/tmp/p2-gofmt.log`、`/tmp/p2-vet-before.log`、`/tmp/p2-vet-after.log`、`NEW_DIAG` 输出、坏/好样本输出 |
| 2 | 全部 T 行按 `package + TestXxx/sub` 身份实跑：40 个 T 行 / 130 个 Go 身份；**验证器自跑 `go test -json`、stdout 在内存直读（不交接 log，R12/S1）**、规模锚 130、进程内判重、逐身份隔离检查、子进程退出码；前端与 P6 skip 单列；正负对照见 §9.7（J1–J5） | ❌ 未取证 | `/tmp/p2-t-expected.tsv`（规模锚，§9.0.1 生成）、`/tmp/p2-t-ident/*.jsonl`（**仅证据展示，不是判定输入**）、`/tmp/p2-t-status.tsv`、`/tmp/p2-t/T19.log`、`/tmp/p2-tests-full.log` 的 `--- SKIP:` 计数、§9.7 的 J1–J5 原始输出 |
| 3 | 63 条正式 M 编号逐条被抓（含 R8 `M-AK`、R9 `M-AL`、R14 `M-AM`…`M-BB`、R16 `M-BC`…`M-BJ`；**另有 R14/A1 路径对账 `PATH_NOT_DECLARED`、禁 `_test.go` `EVIDENCE_TEST_MUTATED`、A2 `DELETION_MUT_ADDED_LINES`、R15 索引标志 `INDEX_FLAG_SET` 四条前置断言**）：**变异由 `scripts/mut/<MUT>.sh` 施加（R12/S3，apply → worktree 变脏 → patch 三连前置断言，`MUT_APPLY_FAILED` / `MUT_NOT_APPLIED` / `TOO_MANY_FILES` 任一即停）**、先编译、`-count=1`、worktree detach + add 前 remove/prune、显式 `cd`、单点变异、指定 `--- FAIL` 断言（指定表**由 §7.3 现场生成**、非手写）、`assert` 非零退出 + 指定用例名比对 | ❌ 未取证 | `scripts/mut/*.sh`（63 个施加入口）、`/tmp/p2-m-expected.txt`、`/tmp/p2-m-designated.tsv`（**仅 §9.0.1 交叉核对产物，非判定输入**——R14/STEP3 起判据 3 的三个输入全部现场 re-derive）、`/tmp/p2-mut/$MUT.patch.txt`、`/tmp/p2-mut/$MUT-build.log`、`/tmp/p2-mut/$MUT.log`、`/tmp/p2-mut/$MUT.fail.txt` |
| 4 | `corehygiene` `status=PASS` + `CORE_EXIT=0` + 日志非空 + 唯一 `status=PASS` | ❌ 未取证 | `/tmp/p2-corehygiene.log` 全文、`COREHYGIENE_EXIT`、`STATUS_PASS_LINES`、`main.go:204` 原文 |
| 5 | Chrome 有头三图 + 三份 `innerText` dump + 逐态非空 / 必不含 `PASS` / 六项与 Q7 五项口径 / ③ 完整未声明标记与 badge / 文本集合与重数 | ❌ 未取证 | `/tmp/p2-shot-*.png`、三份 `.innerText.txt`、`/tmp/p2-shot-3.badges.json`、`CHROME_EXIT`、逐态断言输出 |
| 6 | 契约权威载体 + A1–A4 期望体 + 真实 program_id + stale ETag 生成 + 428 / 412 / 409 / 403 独立 + ETag / 响应体 / http_code / `psql "$P2_DSN"` 行版本直查（不消费 `go test ./internal/store`） | ❌ 未取证 | `/tmp/p2-handler-table.log`、A/B 表原始体、`/tmp/p2-b*.code` / `.headers` / `.json`、`ROW_VERSION_V0` / `ROW_VERSION_AFTER` 的 `psql` 直查输出、`DSN_EXIT` |
| 7 | 放宽无 approve ⇒ 403 / 收紧 ⇒ 200（纳入 CAS 语义；`db_unchanged` = 请求前 vs 403 后行版本相等、`no_auto_retry` = 固定窗口二次读相等、`memory_not_published` = 403 前/后契约投影全字段 `diff -u` 退出码 0） | ❌ 未取证 | B4a / B4b 原始输出、`/tmp/p2-judge7-keys.txt`（三个 key）、`/tmp/p2-judge7-v-before.txt`、`V_AFTER_403` / `V_AFTER_WINDOW` 直查值、`/tmp/p2-judge7-proj.diff` |
| 8 | JobSpec 字段集合身份 + 三组新结构 + JSON 往返 + 4 包装入口 + 同 Kind 改载荷；**8-B 旧 worker 阻断单列** | ❌ 未取证 | `/tmp/p2-jobspec-*.txt`、三个 `diff -u` 退出码、4 入口赋值原文、`/tmp/p2-jobspec-wrappers.log`、`/tmp/p2-judge8b-claim.log`、T37 两个子用例输出 |
| 9 | 五形态 `form_id` 值域 / 25 个验收摘要身份及重数 / Run A/B 副作用机器判定（`side_effect_count` 来自生产 `atomic.Int64`，非写死常量）/ 三路证据 + F1 正确证据 / 事件导出与夹具写入 `diff` / 任一格未验证 ⇒ 不 ACCEPTED | ❌ 未取证 | `/tmp/p2-matrix-events.jsonl`、`/tmp/p2-matrix-events-export.tsv`、`EVENTS_DIFF_EXIT`、`FORM_DIFF_EXIT`、摘要缺/额外/重复计数、`/tmp/p2-evidence-plan.tsv`（26 份逐文件首行命令 + `=== RUN`/`--- PASS` 身份断言）、15 份 `/tmp/p2-evidence-F*-*.log`、10 份 `/tmp/p2-matrix-F*-Run*.log`、`/tmp/p2-handler-table.log` |

**判定规则**：9 条各自独立给 ✅/❌ + 原始输出；**任一条 ❌ 或缺原始输出 ⇒ 整批不 ACCEPTED**。

> **R15 消歧（消解本节与 §9.8 的两套互斥定义）**：**ACCEPTED 由 §9.8 拓扑判定；本节 9 行为「取证完整性清单」，不是 ACCEPTED 的必要条件。**
> 判据 5（Chrome 三图）/ 6（HTTP 状态矩阵）/ 7（CAS 三 key）/ 8（JobSpec 四入口）为**发布门禁**，非 ACCEPTED 门禁。
**不许写「九个格子都绿」之类的汇总结论替代逐条输出**；P2 未施工期间一律保持 ❌ 未取证。
施工完成后由 **R6 架构师第 4 轮 / R7 QA 第 4 轮**对同一最终正文复核；两路结论回填前不开放 P2 TDD，
R4 只定义机械取证程序，不把任何结果栏改成 ✅、不标 ACCEPTED、不合并 #246。

### 9.3 R4 正负对照与章节守卫自检（不替代 §9.2 结果栏）

本节只证明「机械取证程序能区分好样本与坏样本」，**不把 §9.2 的 9 条结果栏改成 ✅**。
六类坏样本覆盖：缺文件、空输出、漏测、skip、错测试、额外或重复身份；好样本必须通过。
现场复跑命令与原始输出：

```bash
python3 - <<'P2PY'
from pathlib import Path
import json, shutil
root = Path('/tmp/p2-verify')
if root.exists(): shutil.rmtree(root)
root.mkdir()
want = {'pkgA/TestOne', 'pkgA/TestOne/sub', 'pkgB/TestTwo'}
def write(name, ids, statuses=None):
    statuses = statuses or ['pass'] * len(ids)
    (root / f'{name}.jsonl').write_text(''.join(json.dumps({'id': i, 'status': s}, ensure_ascii=False) + '\n' for i, s in zip(ids, statuses)))
good_ids = sorted(want)
write('good', good_ids)
write('bad_missing_test', good_ids[:-1])
write('bad_skip', good_ids, ['pass', 'skip', 'pass'])
write('bad_wrong_test', [good_ids[0], 'pkgA/TestWrong', good_ids[2]])
write('bad_extra_or_duplicate_identity', good_ids + [good_ids[0], 'pkgC/TestExtra'])
(root / 'bad_empty_output.jsonl').write_text('')
def verify(path):
    p = Path(path)
    if not p.exists(): return False, '缺文件'
    if p.stat().st_size == 0: return False, '空输出'
    recs = [json.loads(x) for x in p.read_text().splitlines()]
    ids = [r['id'] for r in recs]
    if len(ids) != len(set(ids)): return False, '额外或重复身份'
    got = set(ids)
    if got - want: return False, '错测试'
    if want - got: return False, '漏测'
    if any(r.get('status') != 'pass' for r in recs): return False, 'skip'
    return True, 'PASS'
results = []
for case in ['good', 'bad_missing_file', 'bad_empty_output', 'bad_missing_test', 'bad_skip', 'bad_wrong_test', 'bad_extra_or_duplicate_identity']:
    ok, reason = verify(root / f'{case}.jsonl')
    if case == 'good': print('GOOD: %s' % ('PASS' if ok else 'FAIL'))
    else:
        print('%s: FAIL %s' % (case.upper(), reason))
        results.append(not ok)
print('SUMMARY good=PASS bad_all_FAIL=', all(results))
P2PY
```

原始输出：

```text
GOOD: PASS
BAD_MISSING_FILE: FAIL 缺文件
BAD_EMPTY_OUTPUT: FAIL 空输出
BAD_MISSING_TEST: FAIL 漏测
BAD_SKIP: FAIL skip
BAD_WRONG_TEST: FAIL 错测试
BAD_EXTRA_OR_DUPLICATE_IDENTITY: FAIL 额外或重复身份
SUMMARY good=PASS bad_all_FAIL= True
```

### 9.3.1 判据 9 守卫活性对照变异

§9.1 精简后的身份条件只有两条 `or`：值域先验 + `any(c[x] != 1 for x in want)`（每个预期摘要身份恰好一次，天然覆盖缺格与重复）+ `any(x not in want for x in ids)`（无额外 id）。
**删 c3 的理由**：修改前 `c1` / `c3` 互为冗余，单独删任一都不红，同时删 `c1+c3` 才放行重复摘要；`c3` 与 `c1` 冗余、单独删不红，故不保留，也不把被删项描述成独立检查。

精简后 `if` 原样跑（从 §9.1 判据 9 第一个 `python3 - <<'P2PY'` 代码原样执行）原始输出：

```text
EXPECTED_SUMMARY_IDS=25
GOOD=PASS
BAD_F6=FAIL DOMAIN_FAIL
BAD_EXTRA=FAIL SUMMARY_IDENTITY_FAIL
BAD_DUPLICATE=FAIL SUMMARY_IDENTITY_FAIL
```

精简后脚本上做三处单点变异的原始输出（三处各自单独删都红）：

```text
删值域 -> BAD_F6=PASS BAD_EXTRA=FAIL BAD_DUPLICATE=FAIL
删 c2 -> BAD_F6=FAIL BAD_EXTRA=PASS BAD_DUPLICATE=FAIL
删 c1 -> BAD_F6=FAIL BAD_EXTRA=FAIL BAD_DUPLICATE=PASS
```

修改前完整对照变异原始输出表（含「同时删 `c1+c3` ⇒ `BAD_DUPLICATE=PASS`」这一格，作为删除冗余项的依据）：

```text
| 变异 | BAD_F6 | BAD_EXTRA | BAD_DUPLICATE |
|---|---|---|---|
| 删值域 | PASS | FAIL | FAIL |
| 删 c2 | FAIL | PASS | FAIL |
| 删 c1 | FAIL | FAIL | FAIL |
| 删 c3 | FAIL | FAIL | FAIL |
| 同时删 c1+c3 | FAIL | FAIL | PASS |
```

收口守卫按章节标题切片比较 `"$GUARD_BASE"..HEAD`（**基线是变量、不再硬编码**；**R11 开工基线 `67c64fb`**，每次改规格后随 HEAD 同步推进）。
**R11/R2：守卫顶部有两条非真空断言** —— `GUARD_BASE != HEAD`（否则 `CHANGED []` / `GUARD_OK True` 真空通过，R10 实测如此）与
`git log "$GUARD_BASE"..HEAD -- docs/governance/p2-design.md` 非空（否则根本没有提交可比较，守卫同样空转）。
**守卫基线会随改动过期**——R9 结项时改了标题行却没同步允许集，守卫在自家 HEAD 上就 `AssertionError`（`OUT_OF_SCOPE=['PREAMBLE']`、`GUARD_OK=False`）；
故本节的允许集是**结构性**的，不是打补丁：

- `PREAMBLE` 拆成 `PREAMBLE_TITLE`（**只允许 H1 标题行变化**）与 `PREAMBLE_BODY`（逐字不变，含 v1 已失效封印块）；
- 合法改动节 = `## §3 目标设计` / `## §7 测试与变异清单` / `## §8 施工顺序` / `## §9 验收判据` /
  `## §11 与四条硬约束的逐条对账` / `## §12 外部评审原文`；
- `§12` 只允许 `12.2.3`（R5 派生结果栏）的「现行 91」订正，由 `S12_DIFF_LINES<=2` 机器把门；`12.2.1` / `12.2.2` 历史封印原文一字不动；
- 名字集合 `comm -23` 必须无输出（**白名单只有一个例外**：历史旧合称那个 token 只由 §12/§13 历史原文产生；§11 内必须 0；
  `comm` 行用 `grep -vxF "$BARE_M"` 过滤该唯一例外后再断言 `=0`）；
- **封印区（`## §12` 起）之外全文裸旧合称 token 必须 0**：说明「某 token 只在别处出现」这句话本身会制造新的出现点（R3 / R8 / R10 三次复发），
  故本节的守卫命令一律用变量拼接 `BARE_M=$(printf 'M-%s' C)`，**命令字面量不再自指**；
- §9.2 表格行必须恰好 9 条 `❌ 未取证`；§9 内不得残留旧账或过程性 stale 句。以下命令在结项报告中逐条贴原始输出：

```bash
# R15/STEP5：**fail-closed**。本节守卫是 §9.8 结构锚的承重件 —— 任何一步失败都必须红。
#   旧写法没有 `set -e`：python 段的 `assert not out_of_scope` 抛 AssertionError 只进 stderr，bash 继续跑到末尾
#   照样打印 `GUARD_OK True`、退出码 0（R15 实测：OUT_OF_SCOPE 非空与 GUARD_OK True 并存）⇒ 结构锚连「存在性」都证明不了。
#   不用 pipefail：`diff -u … | sed -n 1,10p` 里 diff 对「有差异」合法返回 1，pipefail 会把它误判成失败。
set -eu
# R10/A2：守卫顶部自检 —— 基线写成变量（不再硬编码）；R11/R2：基线每轮推进，默认值 = 本轮开工 BASE
GUARD_BASE="${GUARD_BASE:-a5d571a}"   # R13 开工 BASE（R12 时点为 74c27ab，历史块保留）
echo "GUARD_BASE=$GUARD_BASE"
git cat-file -e "$GUARD_BASE^{commit}" 2>/dev/null || { echo 'GUARD_BASE_INVALID'; exit 1; }
# R11/R2：基线 == HEAD 时守卫真空通过（R10 实测 CHANGED [] / GUARD_OK True ⇒ 节范围守卫完全不起作用）⇒ 必须显式拒绝
test "$GUARD_BASE" != "$(git rev-parse --short HEAD)" || { echo 'GUARD_BASE_EQ_HEAD'; exit 1; }
test -n "$(git log --oneline "$GUARD_BASE"..HEAD -- docs/governance/p2-design.md)" || { echo 'GUARD_NO_COMMITS'; exit 1; }
# R10/A2：裸 token 用变量拼接 —— 守卫命令自身不再制造新的出现点
BARE_M=$(printf 'M-%s' C)
wc -l docs/governance/p2-design.md
grep -nE '^## §9 |^## §10 ' docs/governance/p2-design.md
git rev-parse --short HEAD
git log --oneline "$GUARD_BASE"..HEAD
git diff --stat "$GUARD_BASE"..HEAD -- docs/governance/p2-design.md
git status --porcelain
python3 - "$GUARD_BASE" <<'P2PY' || { echo 'GUARD_FAILED step=SECTIONS'; exit 1; }
import subprocess, sys
from pathlib import Path
base_sha = sys.argv[1]
def sections(text):
    out, key, buf = {}, 'PREAMBLE_TITLE', []
    for line in text.splitlines():
        if line.startswith('## '):
            out[key] = '\n'.join(buf); key, buf = line.strip(), []
        elif key == 'PREAMBLE_TITLE':
            # H1 标题行单列：阶段推进必然改标题，只允许这一行变化；其下（含 v1 已失效封印块）逐字不变
            out[key] = line; key, buf = 'PREAMBLE_BODY', []
        else:
            buf.append(line)
    out[key] = '\n'.join(buf)
    return out
base = subprocess.check_output(['git', 'show', base_sha + ':docs/governance/p2-design.md'], text=True)
head = Path('docs/governance/p2-design.md').read_text()
a, b = sections(base), sections(head)
assert set(a) == set(b), 'SECTION_SET_MISMATCH'
changed = sorted(k for k in a if a[k] != b[k])
identical = sorted(k for k in a if a[k] == b[k])
print('CHANGED', changed)
print('IDENTICAL', identical)
# R12：允许集新增 `## §5`——S5 要求把「事件表 + model + 迁移 + emit 宿主 + GET 端点」登记进 §5 逐文件清单、
#      S3 要求把 `scripts/mut/`（39 个）登记进 §5；§5 自此是**会被 R12 修改的节**（此前只读，故未列入允许集）。
# R15：允许集新增 `## §10`——R15 STEP4 要求在 §10 追加 R11/R12/R13 三条残余风险（55 入口可写性 UNVERIFIED /
#      施加入口与验证器同属施工方 / verifier_sha256 零绑定 + §7.3 无哈希绑定）；§10 自此是**会被修改的节**。
ALLOWED = {'PREAMBLE_TITLE', '## §3 目标设计', '## §5 逐文件改动清单', '## §7 测试与变异清单',
           '## §8 施工顺序', '## §9 验收判据', '## §10 风险与诚实标注', '## §11 与四条硬约束的逐条对账',
           '## §12 外部评审原文'}
out_of_scope = sorted(set(changed) - ALLOWED)
print('OUT_OF_SCOPE', out_of_scope)
assert not out_of_scope, 'OUT_OF_SCOPE %s' % out_of_scope
print('GUARD_SECTIONS_OK True')
P2PY
# §12 只允许 12.2.3 派生结果栏一行改动：base/head 的 §12 切片必须只差 1 行
git show "$GUARD_BASE:docs/governance/p2-design.md" | awk '/^## §12 /{on=1} /^## §13 /{on=0} on' > /tmp/p2-guard-s12-base.txt
awk '/^## §12 /{on=1} /^## §13 /{on=0} on' docs/governance/p2-design.md > /tmp/p2-guard-s12-head.txt
S12_DIFF_LINES=$(diff /tmp/p2-guard-s12-base.txt /tmp/p2-guard-s12-head.txt | grep -cE '^[<>]' || true)
echo "S12_DIFF_LINES=$S12_DIFF_LINES"
diff -u /tmp/p2-guard-s12-base.txt /tmp/p2-guard-s12-head.txt | sed -n '1,10p'
test "$S12_DIFF_LINES" -le 2 || { echo 'S12_SCOPE_VIOLATION'; exit 1; }
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u > /tmp/p2-s7-t.txt
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u > /tmp/p2-s7-m.txt
cat /tmp/p2-s7-t.txt /tmp/p2-s7-m.txt | sort -u > /tmp/p2-s7-names.txt
awk '/^## §11 /{on=1} /^## §12 /{on=0} on{print}' docs/governance/p2-design.md | grep -oE 'T[0-9]+|M-[A-Z]+[0-9]*' | sort -u > /tmp/p2-s11-names.txt
S11_UNKNOWN_ALL=$(comm -23 /tmp/p2-s11-names.txt /tmp/p2-s7-names.txt)
S11_UNKNOWN=$(printf '%s\n' "$S11_UNKNOWN_ALL" | grep -vxF "$BARE_M" | grep -vc '^$' || true)
echo "S11_UNKNOWN_ALL=[$S11_UNKNOWN_ALL]"
echo "S11_UNKNOWN=$S11_UNKNOWN"
test "$S11_UNKNOWN" -eq 0 || { echo 'S11_DANGLING_NAME'; exit 1; }
S11_BARE_M=$(awk '/^## §11 /{on=1} /^## §12 /{on=0} on{print}' docs/governance/p2-design.md | grep -cE "$BARE_M([^0-9A-Z]|$)" || true)
echo "S11_BARE_M=$S11_BARE_M"
test "$S11_BARE_M" -eq 0 || { echo 'S11_BARE_TOKEN'; exit 1; }
BODY_BARE_M=$(awk '/^## §12 /{exit} {print}' docs/governance/p2-design.md | grep -cE "$BARE_M([^0-9A-Z]|$)" || true)
echo "BODY_BARE_M=$BODY_BARE_M"
test "$BODY_BARE_M" -eq 0 || { echo 'BODY_BARE_TOKEN'; exit 1; }
S92_ROWS=$(awk '/^### 9\.2 /,/^## §10 /' docs/governance/p2-design.md | grep -cE '^\| [0-9]+ \|.*❌ 未取证' || true)
echo "S92_ROWS=$S92_ROWS"
test "$S92_ROWS" -eq 9 || { echo 'S92_ROWS_NOT_9'; exit 1; }
awk '/^## §9 /{on=1} /^### 9\.3 /{on=0} on' docs/governance/p2-design.md | grep -nE 'T1–T28|M-A ~ M-W|24 条变异|19 10 9|8 \+ 2 = 10|未编号行为用例|第 6 环|架构师第 3 轮|由第 6 环收口' || true
# R15/STEP5：走到这里说明上面每一步都成功（`set -eu` + 各步 `|| { …; exit 1; }`）；
#   旧写法无条件打印这一行 ⇒ OUT_OF_SCOPE 非空时仍 `GUARD_OK True` / 退出码 0（R15 实测）。
echo 'GUARD_OK True'
```

原始输出（**R10 历史快照**，2026-12-09，基线 `3992631`；**`GUARD_OK True` 是本节唯一通过标志**，缺它即守卫不合格。
R11 的现行输出在其后单独成块）：

```text
GUARD_BASE=3992631
4497 docs/governance/p2-design.md
1726:## §9 验收判据
3883:## §10 风险与诚实标注
706c880
706c880 docs(p2): R10 STEP5 A6建库CREATE DATABASE rsi_test_p2+viewer建号(POST /users+membership role断言) + A7 26份证据唯一生成命令+首行CMD/RUN/PASS三件套+身份串全表唯一
4db73b8 docs(p2): R10 STEP4 A5判据3 designated从§7.3现场生成(39变异/77行/二次生成逐字节相同,判据3改leaf级+两级断言) + A8 §8改39个M编号(M-A…M-AL,M-AL落PR1)
1693e24 docs(p2): R10 STEP3 A3判据1 worktree(remove/prune/exit/HEAD断言+收尾remove) + A4判据7三key(请求前V_BEFORE/窗口二次读/全字段diff;b4b移出判据6避合法抬版本)
8ce5bd6 docs(p2): R10 STEP2 A2——§9.3.1守卫结构性收口(GUARD_BASE变量化/PREAMBLE拆H1/§12仅12.2.3一行/裸旧合称token全文清零+变量拼接/comm白名单) + 实跑GUARD_OK True
710eb78 docs(p2): R10 STEP1 A1——判据2逐身份隔离断言(NOT_ISOLATED 同路径规则)+§9.6 I1/I4正例✅、I2/I3反例❌实测
 docs/governance/p2-design.md | 590 +++++++++++++++++++++++++++++++++++--------
 1 file changed, 478 insertions(+), 112 deletions(-)
 M docs/governance/p2-design.md
CHANGED ['## §11 与四条硬约束的逐条对账', '## §12 外部评审原文', '## §7 测试与变异清单', '## §8 施工顺序', '## §9 验收判据', 'PREAMBLE_TITLE']
IDENTICAL ['## §0 元信息：数字口径与复现命令', '## §1 目标与非目标', '## §10 风险与诚实标注', '## §13 v1→v2 返工记录（逐条处置）', '## §14 v2 不可施工判定（三方独立会合，2026-12-08）', '## §2 现状判定链（base 逐行核实）', '## §3 目标设计', '## §4 七问的唯一结论（R1 整体重写 · 与 §3.2.0 / §5 同一套接线口径）', '## §5 逐文件改动清单', '## §6 判据增删对照表', 'PREAMBLE_BODY']
OUT_OF_SCOPE []
GUARD_SECTIONS_OK True
S12_DIFF_LINES=2
--- /tmp/p2-guard-s12-base.txt	2026-12-09 18:27:38
+++ /tmp/p2-guard-s12-head.txt	2026-12-09 18:27:38
@@ -122,7 +122,7 @@
 | 2 | POST 四输入：R4 判据 6 的 A1–A4 + T34（`TestEvolutionHTTPStatusMatrix`）+ M-O/T28 补 reason 带数字断言 ⇒ 已闭合为机器断言 | `❌ 未取证，转 TDD`（断言就位，未实跑） |
 | 3 | 放宽 403 / 收紧 200：R4 判据 7 的 B4a/B4b + T34 + 行版本读回 ⇒ 已闭合为机器断言 | `❌ 未取证，转 TDD` |
 | 4 | `go vet 无新增`：R4 判据 1 施工前固定 BASE + 比较实际 vet 诊断身份 + 正负对照 ⇒ 「无基线定义」缺陷已消除 | `❌ 未取证，转 TDD` |
-| 5 | T1–T20 实跑：R4 判据 2 按 `package + TestXxx/sub` 身份、**37 个 T 行 / 91 个 Go 身份**（§9.0）展开 ⇒ 已闭合。原表本条「T1–T28」标注是第 6 环时点；**现行 T1–T37 / 37 T 行 / 91 Go 身份，原「T1–T28」保留为历史** | `❌ 未取证，转 TDD` |
+| 5 | T1–T20 实跑：R4 判据 2 按 `package + TestXxx/sub` 身份、**37 个 T 行 / 91 个 Go 身份**（§9.0，**R8 时点 91；R9 加 T2 子用例后现行为 92**）展开 ⇒ 已闭合。原表本条「T1–T28」标注是第 6 环时点；**现行 T1–T37 / 37 T 行 / 92 Go 身份（R9），原「T1–T28」与 91 保留为 R8 时点历史** | `❌ 未取证，转 TDD` |
 | 6 | 老 worker 15 字段：R4 判据 8 按字段名集合身份 + 三组结构 + JSON 往返 + 4 入口；判据 8-B + T37/M-AI ⇒ 已闭合 | `❌ 未取证，转 TDD` |
 | 7 | 五形态缺一格：R4 判据 9 值域先验 + 25 摘要身份及重数 + Run A/B 副作用机器判定 +「任一格未验证 ⇒ 不 ACCEPTED」，R8 人工逃生口已删 ⇒ 已全面机械化闭合 | `❌ 未取证，转 TDD` |
S11_UNKNOWN_ALL=[]
S11_UNKNOWN=0
S11_BARE_M=0
BODY_BARE_M=0
S92_ROWS=9
GUARD_OK True
```

> 本块为 **R10 STEP6 提交前**在同一工作树上实跑；提交后同一命令再跑一次，除 `git log`/`diff --stat`/`git status` 三行随新 commit 变化外，`CHANGED`/`OUT_OF_SCOPE`/`S12_DIFF_LINES`/`S11_*`/`BODY_BARE_M`/`S92_ROWS`/`GUARD_OK` 完全一致（结项报告贴提交后那次的原样输出）。

**R11 现行输出（`GUARD_BASE=67c64fb`；本块在**插入本块之前**的同一工作树上实跑 ⇒ 其中 `wc -l` / `git log` / `diff --stat` / `git status` 四段是「插入前」的时点值，插入本块后 `wc -l` 必然变大，**这四段一律以结项报告的提交后重跑为准**）**：

> 提交后重跑同一命令的实测差异只有这四段：`wc -l` 增大、`git log` 多出本轮提交、`diff --stat` / `git status` 随 HEAD 变化；
> **其余行（`CHANGED` / `IDENTICAL` / `OUT_OF_SCOPE` / `S12_DIFF_LINES` / `S11_*` / `BODY_BARE_M` / `S92_ROWS` / `GUARD_OK`）
> 只在「正文不再改动」的前提下才不变** —— 一旦正文再动一个节，`CHANGED` / `IDENTICAL` 必然跟着变
> （R12 即例：新增 §9.7、修改 §5 ⇒ `CHANGED` 里出现 `## §5 逐文件改动清单`）。
> 故本块**只对「R11 时点正文」成立**，不是跨轮恒定断言；R12 的现行输出见紧随其后的独立块（R12 修订，2026-12-09）。
> **R11 时点的事实说明（保留）**：`CHANGED` 含 `PREAMBLE_TITLE` 是**正常的**（每次阶段推进都改 H1 标题行），
> `PREAMBLE_BODY`（含 v1 已失效封印块）逐字不变。

```text
GUARD_BASE=67c64fb
4731 docs/governance/p2-design.md
1729:## §9 验收判据
4117:## §10 风险与诚实标注
a5c4af6
a5c4af6 docs(p2): R11 STEP5 R7—B4a身份viewer→developer(rbac:create_program无approve)+viewer 403权限不足负样本b4a_viewer+§3.6 approve在create_program之后; R8—b4b收紧body从当前投影构造(去一个change type)内容真变+diff退出码断言
4500822 docs(p2): R11 STEP4 R5判据9证据身份唯一(N/A:F3/N/A:F4+F4②改^F4$+(pkg,-run)元组唯一=26,实测24/25→26)+R6 PASS行缩进容错(^[[:space:]]*--- PASS:, === RUN 不动)
a3eb151 docs(p2): R11 STEP3 R4——判据3的39份 $MUT.patch.txt 加生产者(变异后git diff>patch.txt+test -s,判定端assert size>0)+空patch负样本实测
e699819 docs(p2): R11 STEP2 R2守卫非真空(GUARD_BASE!=HEAD + 非空commit断言, 默认基线改67c64fb) + GUARD_BASE=HEAD实测❌GUARD_BASE_EQ_HEAD/正常基线GUARD_OK True
5cf43af docs(p2): R11 STEP1 R1判据2出处断言(同目录.cmd+Action=output+CMD_RUN_MISMATCH)+R3- run逐字相等+§9.6 I7伪造❌/I7b/I8真实✅/I9顶替❌实测
 docs/governance/p2-design.md | 272 +++++++++++++++++++++++++++++++++++++------
 1 file changed, 238 insertions(+), 34 deletions(-)
 M docs/governance/p2-design.md
CHANGED ['## §3 目标设计', '## §7 测试与变异清单', '## §9 验收判据']
IDENTICAL ['## §0 元信息：数字口径与复现命令', '## §1 目标与非目标', '## §10 风险与诚实标注', '## §11 与四条硬约束的逐条对账', '## §12 外部评审原文', '## §13 v1→v2 返工记录（逐条处置）', '## §14 v2 不可施工判定（三方独立会合，2026-12-08）', '## §2 现状判定链（base 逐行核实）', '## §4 七问的唯一结论（R1 整体重写 · 与 §3.2.0 / §5 同一套接线口径）', '## §5 逐文件改动清单', '## §6 判据增删对照表', '## §8 施工顺序', 'PREAMBLE_BODY', 'PREAMBLE_TITLE']
OUT_OF_SCOPE []
GUARD_SECTIONS_OK True
S12_DIFF_LINES=0
S11_UNKNOWN_ALL=[]
S11_UNKNOWN=0
S11_BARE_M=0
BODY_BARE_M=0
S92_ROWS=9
GUARD_OK True
```

**R12 现行输出（`GUARD_BASE=74c27ab` = R12 开工 BASE；本块在 **STEP5 提交前**的工作树上实跑 ⇒ `wc -l` 含尚未提交的 STEP5 改动、
`git log` 只列到 `9ceb899`、`diff --stat` / `git status` 为工作树状态，**这三类一律以结项报告的提交后重跑为准**；
`CHANGED` / `IDENTICAL` / `OUT_OF_SCOPE` / `S12_DIFF_LINES` / `S11_*` / `BODY_BARE_M` / `S92_ROWS` / `GUARD_OK` 是本块的真实判定值）**：

```text
GUARD_BASE=74c27ab
4992 docs/governance/p2-design.md
1830:## §9 验收判据
4378:## §10 风险与诚实标注
9ceb899
9ceb899 docs(p2): R12 STEP4 S4+S5——判据9的26份证据加正文hash去重(EVIDENCE_BODY_DUPLICATED,含负样本uniq=25与tail口径恒24对照) + counter_value落点三处补齐(§3.5附加列说明/T17前7字段集合断言/§5登记admission_events model+迁移+emit+GET端点,表名写死) + 事件schema守卫值现场重跑(0/4/11)
3c0f603 docs(p2): R12 STEP3 S3——判据3变异必须有可执行施加命令(scripts/mut/<MUT>.sh 39个+apply→worktree变脏→git diff三连前置断言+文件数≤2) + M-A.sh全文示范与其余38同构说明 + §5登记scripts/mut + §8加PR0(变异夹具前置) + 守卫允许集加§5
04470fb docs(p2): R12 STEP2 S2——判据2出处断言如实改写(判定输入=子进程stdout,不交接文件;旧.cmd口径只抬高成本不能证明) + §9.6 I7/I7b/I8/I9标注R12已改用自跑(原始输出保留) + §9.2判据2结果行同步
d6418eb docs(p2): R12 STEP1 S1——判据2改验证器自跑(go test -json stdout在内存直读/期望集来自§9.0.1 tsv规模锚92/进程内判重/隔离检查) + 新增§9.7 J1✅J2❌EXPECTED_SIZE_MISMATCH(J3❌NOT_ISOLATED/J5❌TEST_EXIT_NONZERO)实跑
 docs/governance/p2-design.md | 546 +++++++++++++++++++++++++++++--------------
 1 file changed, 369 insertions(+), 177 deletions(-)
 M docs/governance/p2-design.md
CHANGED ['## §3 目标设计', '## §5 逐文件改动清单', '## §7 测试与变异清单', '## §8 施工顺序', '## §9 验收判据', 'PREAMBLE_TITLE']
IDENTICAL ['## §0 元信息：数字口径与复现命令', '## §1 目标与非目标', '## §10 风险与诚实标注', '## §11 与四条硬约束的逐条对账', '## §12 外部评审原文', '## §13 v1→v2 返工记录（逐条处置）', '## §14 v2 不可施工判定（三方独立会合，2026-12-08）', '## §2 现状判定链（base 逐行核实）', '## §4 七问的唯一结论（R1 整体重写 · 与 §3.2.0 / §5 同一套接线口径）', '## §6 判据增删对照表', 'PREAMBLE_BODY']
OUT_OF_SCOPE []
GUARD_SECTIONS_OK True
S12_DIFF_LINES=0
S11_UNKNOWN_ALL=[]
S11_UNKNOWN=0
S11_BARE_M=0
BODY_BARE_M=0
S92_ROWS=9
GUARD_OK True
```

**R13 现场重跑（2026-12-09，基线 `a5d571a` = R13 开工 BASE；HEAD = R13 STEP6 提交）**：

```text
GUARD_BASE=a5d571a
5309 docs/governance/p2-design.md
1875:## §9 验收判据
4695:## §10 风险与诚实标注
5f8fbf8
5f8fbf8 docs(p2): R13 STEP6 守卫基线推进到 a5d571a（R13 开工 BASE），为全量守卫复跑做准备
2c7fc44 docs(p2): R13 STEP5 R8——§7.3 全 39 条变异补「文件路径 + 锚点字面量」两列…
eb90882 docs/governance/p2-design.md R13 STEP4 R5+R6+R7——判据9 26份证据改验证器自跑…
a741553 docs(p2): R13 STEP3 R4——判据3 循环前 rm -rf /tmp/p2-mut…
aa74ac7 docs(p2): R13 STEP2 R2+R3——判据2 env 全部常量…
a25af61 docs(p2): R13 STEP1 R1——判据2 如实降级…
 docs/governance/p2-design.md | 617 +++++++++++++++++++++++++++++++------------
 1 file changed, 447 insertions(+), 170 deletions(-)
CHANGED ['## §7 测试与变异清单', '## §9 验收判据']
IDENTICAL ['## §0 元信息：数字口径与复现命令', '## §1 目标与非目标', '## §10 风险与诚实标注', '## §11 与四条硬约束的逐条对账', '## §12 外部评审原文', '## §13 v1→v2 返工记录（逐条处置）', '## §14 v2 不可施工判定（三方独立会合，2026-12-08）', '## §2 现状判定链（base 逐行核实）', '## §3 目标设计', '## §4 七问的唯一结论（R1 整体重写 · 与 §3.2.0 / §5 同一套接线口径）', '## §5 逐文件改动清单', '## §6 判据增删对照表', '## §8 施工顺序', 'PREAMBLE_BODY', 'PREAMBLE_TITLE']
OUT_OF_SCOPE []
GUARD_SECTIONS_OK True
S12_DIFF_LINES=0
S11_UNKNOWN_ALL=[]
S11_UNKNOWN=0
S11_BARE_M=0
BODY_BARE_M=0
S92_ROWS=9
GUARD_OK True
```

> R13 与 R12 块的两处差异：① `CHANGED` 只有 `## §7` / `## §9`（本轮只改判据与变异清单，§3/§5/§8/§12 逐字未动）；
> ② `PREAMBLE_TITLE` 出现在 **IDENTICAL** 里（R12 是 CHANGED）—— 本轮**没改 H1 标题行**，封印区未触碰。
> 行数 `5309` 是插本块**之前**的现场值（`wc -l` 会随本块插入而变，故不把行数当断言）。

> **R12 与 R11 块的两处差异（都是结构性的，不是漂移）**：① `CHANGED` 多了 `## §5 逐文件改动清单` —— R12/S3 登记 `scripts/mut/`（39 个）、
> R12/S5 登记 `admission_events` 的 model + 迁移 + emit 宿主 + GET 端点，故 §5 进入允许集（守卫代码里已加注释说明）；
> ② `S12_DIFF_LINES=0`（R11 时点为 2）—— 本轮未改 §12.2.3 派生结果栏，§12 逐字未动。

**R11/R2 非真空验证（把基线设成 HEAD 必须 ❌，否则守卫就是真空通过）**：

```text
# R11 时点（基线 a5c4af6）
GUARD_BASE=a5c4af6
GUARD_BASE_EQ_HEAD
# 退出码 1（EXIT=1）

# R12 现场重跑（基线 = 自身 HEAD 9ceb899）
GUARD_BASE=9ceb899
GUARD_BASE_EQ_HEAD
# 退出码 1（EXIT=1）

# R13 现场重跑（基线 = 自身 HEAD 5f8fbf8）
GUARD_BASE=5f8fbf8
GUARD_BASE_EQ_HEAD
# 退出码 1（EXIT=1）
```


本环不 push、不改 `docs/development/global-development-plan.md`、不合并 #246、不标 ACCEPTED、不进 TDD；
R5 负责 §8 / §0 / 标题与 17 项人工结果栏，R6 / R7 负责同一最终正文的架构师第 4 轮与 QA 第 4 轮复核。
> 此为 R4 边界；R5 按 §12.4 Q7 / 计划同步要求处理（计划由主理人结项时统一同步）。

### 9.4 判据 2 正负对照（四个坏样本必须红，R8/B4）

> **R9/B1 订正（2026-12-09）**：本节的样本是 1 层独立形态（`want` 恰为 `run`，无中间层、不跨进程重复），**不足以证明判据 2 对真实
> Go 形态的鉴别力**（真实 `go test` 会在每个子进程重发父测试 `Action="run"`，且 3 层身份有中间层）。**真实 Go 形态的正负对照见 §9.5**；
> 本节 4 个坏样本仍保留为「集合身份 vs 计数」的最小对照。

判据 2 的身份比较从「只 print 计数」改成 `want` / `run` / `passed` 三个 `{(package, TestXxx[/sub])}` 集合真比较后，
下面四个坏样本必须全部被抓住、好样本必须通过。命令与 §9.1 判据 2 的 verify 同一逻辑，样本在 `/tmp` 内联构造，**不碰生产文件**：

```python
from collections import Counter

# 与 §9.1 判据 2 同一套 verify 逻辑（want / run 都是 {(pkg, name)} 集合，非计数）
def verify(want, rows, exits):
    run = {(p, n) for p, n, a in rows if a == 'run'}
    passed = {(p, n) for p, n, a in rows if a == 'pass'}
    skipped = {(p, n) for p, n, a in rows if a == 'skip'}
    failed = {(p, n) for p, n, a in rows if a == 'fail'}
    seen = Counter((p, n) for p, n, a in rows if a == 'run')
    dup = {k: v for k, v in seen.items() if v > 1}
    if run != want:
        return '❌ RUN_SET!=WANT_SET missing=%s extra=%s' % (sorted(want - run), sorted(run - want))
    if passed != want:
        return '❌ PASS_SET!=WANT_SET'
    if skipped:
        return '❌ SKIP!=0'
    if failed:
        return '❌ FAIL!=0'
    if dup:
        return '❌ DUPLICATE %s' % sorted(dup)
    if any(e != 0 for e in exits):
        return '❌ TEST_EXIT_NONZERO'
    return '✅ RUN_SET==WANT_SET (%d identities)' % len(want)

want = {('pkgA', 'TestOne'), ('pkgA', 'TestOne/sub'), ('pkgB', 'TestTwo')}

def mk(names):
    rows = []
    for p, n in names:
        rows.append((p, n, 'run')); rows.append((p, n, 'pass'))
    return rows

cases = {
    'good': (sorted(want), 0),
    'bad_missing_identity': ([x for x in sorted(want) if x != ('pkgA', 'TestOne/sub')], 0),
    'bad_extra_identity': (sorted(want) + [('pkgC', 'TestExtra')], 0),
    'bad_duplicate_identity': (sorted(want) + [('pkgB', 'TestTwo')], 0),
    'bad_swapped_identity': ([('pkgA', 'TestOne'), ('pkgA', 'TestWrong'), ('pkgB', 'TestTwo')], 0),
}
for name, (names, ex) in cases.items():
    rows = mk(names)
    if name == 'bad_duplicate_identity':
        rows = rows + [('pkgB', 'TestTwo', 'run')]
    print('%s: %s' % (name.upper(), verify(want, rows, [ex] * len(names))))
print('COUNT_CHECK: want_run=%d bad_swapped_run=%d' % (len(want), 3))
```

原始输出（现场复跑，2026-12-09）：

```text
GOOD: ✅ RUN_SET==WANT_SET (3 identities)
BAD_MISSING_IDENTITY: ❌ RUN_SET!=WANT_SET missing=[('pkgA', 'TestOne/sub')] extra=[]
BAD_EXTRA_IDENTITY: ❌ RUN_SET!=WANT_SET missing=[] extra=[('pkgC', 'TestExtra')]
BAD_DUPLICATE_IDENTITY: ❌ DUPLICATE [('pkgB', 'TestTwo')]
BAD_SWAPPED_IDENTITY: ❌ RUN_SET!=WANT_SET missing=[('pkgA', 'TestOne/sub')] extra=[('pkgA', 'TestWrong')]
COUNT_CHECK: want_run=3 bad_swapped_run=3
```

- **① 漏一个身份** ⇒ `BAD_MISSING_IDENTITY` 红，`missing` 精确指出缺的是 `TestOne/sub`。
- **② 多一个身份** ⇒ `BAD_EXTRA_IDENTITY` 红，`extra` 指出 `pkgC/TestExtra`。
- **③ 重复身份** ⇒ `BAD_DUPLICATE_IDENTITY` 红（`run` 集合相等但出现两次，`DUPLICATE` 抓住）。
- **④ 数量相同但身份不同** ⇒ `want_run=3` / `bad_swapped_run=3` **计数完全相同仍红**，`missing` / `extra` 精确指出被换掉的身份 —— 这是「只比计数」永远抓不到、必须靠集合身份才抓得到的一类假绿（R6-B3 / B4 的核心）。

四个坏样本任一被放行（输出 `✅`）即判据 2 不合格，按 §9.2 记 ❌、整批不 ACCEPTED。

### 9.5 判据 2 验证器正负对照（含真实 Go 形态，R9/B1）

> **为什么单开本节**：§9.4 的四个坏样本都是「`want` 恰等于 `run` 的 1 层独立形态」。真实 `go test -json` 有两个 §9.4 完全没覆盖的形态：
> **(1) 父测试被每个子身份子进程重发 `Action="run"`**（跨进程重复——旧全局 `Counter` 必误判 dup）；**(2) 3 层身份的中间层**（如 `.../F1`）
> 不在期望表里但必然出现。两种形态都必须用真实 Go 证明「正确样本 ✅、错误样本 ❌」，否则判据 2 要么恒红（B1），要么放过最锋利的假绿刀。

**验证器（与 §9.1 判据 2 **同一套集合判重语义**：每进程判重 + 祖先闭包 + `want ⊆ run ⊆ passed` + 每身份独立 log 含 `run`。
**R12 漂移声明（如实）**：本节这段是**输入为「已落盘的 log 目录」**的对照实现（`verify(want, logdir)`），
而 R12 之后的 §9.1 判据 2 是**验证器自跑、stdout 在内存直读**且多了 ⑤ 隔离 + 规模锚（`EXPECTED_SIZE_MISMATCH`）。
两者**只共享集合判重语义**，不共享输入面；**不得声称本节就是 §9.1 的现行代码**，也不得用本节的 ✅ 替代 §9.7 的 J1–J5。
**R11/R12 订正**：⑥ `NOT_ISOLATED` 与出处断言**不在本节重复**——前者由 §9.6 的 I1–I4 证明；后者（R11 的 `.cmd` 三件套）**已由 R12/S1 移除**（判定输入改成验证器自跑的 stdout，见 §9.1 判据 2 代码块与 §9.7），其历史原始输出保留在 §9.6（已标注停用）；
旧写法声称「与 §9.1 完全同一逻辑」而代码里没有 ⑥，属两处验证器漂移）**：

```python
from pathlib import Path
from collections import Counter
import glob, json, sys
def fail(m): print('VERDICT=❌ ' + m); sys.exit(1)
def ancestors(t):
    parts = t.split('/')
    return {'/'.join(parts[:i]) for i in range(1, len(parts)+1)}
def load_want(p):
    return {tuple(l.split('\t')) for l in Path(p).read_text().splitlines() if l.strip()}
def verify(want, logdir):
    run, passed, skipped, failed = set(), set(), set(), set()
    for lf in sorted(glob.glob(logdir + '/*.jsonl')):
        txt = Path(lf).read_text()
        if not txt.strip(): fail('EMPTY_LOG %s' % lf)
        proc = Counter()
        for raw in txt.splitlines():
            raw = raw.strip()
            if not raw: continue
            try: o = json.loads(raw)
            except json.JSONDecodeError: continue
            if 'Test' not in o: continue
            ident = (o.get('Package',''), o['Test']); a = o.get('Action')
            if a == 'run': proc[ident] += 1; run.add(ident)
            elif a == 'pass': passed.add(ident)
            elif a == 'skip': skipped.add(ident)
            elif a == 'fail': failed.add(ident)
        d = {k: v for k, v in proc.items() if v > 1}
        if d: fail('DUPLICATE (same process) %s in %s' % (sorted(d), lf))
    closure = set()
    for pkg, t in want:
        for anc in ancestors(t): closure.add((pkg, anc))
    print('WANT=%d RUN=%d PASS=%d SKIP=%d FAIL=%d' % (len(want), len(run), len(passed), len(skipped), len(failed)))
    print('EXTRA=%s MISSING=%s' % (sorted(run - closure), sorted(want - run)))
    if run - closure: fail('EXTRA %s' % sorted(run - closure))
    if want - run: fail('MISSING %s' % sorted(want - run))
    if want - passed: fail('PASS_MISSING %s' % sorted(want - passed))
    if skipped: fail('SKIP %s' % sorted(skipped))
    if failed: fail('FAIL %s' % sorted(failed))
    for pkg, test in want:
        ok = any(o.get('Action') == 'run' and (o.get('Package'), o.get('Test')) == (pkg, test)
                 for lf in glob.glob(logdir + '/*.jsonl') for o in map(json.loads, [x for x in Path(lf).read_text().splitlines() if x.strip()]))
        if not ok: fail('NO_RUN_ACTION_FOR %s/%s' % (pkg, test))
    print('VERDICT=✅ want ⊆ run ⊆ passed, run ⊆ ancestors_closure(want) (%d identities)' % len(want))
```

**跑法（每身份一条独立 `go test -json`，文件名 = `<序号>-<safe(test)>.jsonl`，含 `/` 的身份拆 `^PARENT$/^SUB$`）**：

```bash
run_want() {  # $1=want.tsv（pkg<TAB>test）  $2=logdir  $3=go module 目录
  rm -rf "$2"; mkdir -p "$2"; i=0
  while IFS=$'\t' read -r PKG TEST; do
    [ -z "$PKG" ] && continue; i=$((i+1))
    if [[ "$TEST" == */* ]]; then P="${TEST%%/*}"; S="${TEST#*/}"; RE="^${P}\$/^${S}\$"
    else RE="^${TEST}\$"; fi
    ( cd "$3" && CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test "$PKG" -run "$RE" -count=1 -json \
        > "$2/$(printf '%02d' "$i")-$(printf '%s' "$TEST" | tr '/' '_').jsonl" 2>&1 )
  done < "$1"
}
```

**样本 A（正确 1 级：父 `TestAdmit` + 2 个子测试，`want` 3 身份）** —— `a_test.go`：

```go
package p2r9samples
import "testing"
func TestAdmit(t *testing.T) {
	t.Run("SCOPE_NOT_ALLOWED", func(t *testing.T) {})
	t.Run("FORBIDDEN_TARGET", func(t *testing.T) {})
}
```

**样本 B（正确 3 层：`TestFixture` + `form_id_in_events` + `F1/F2·RunA/RunB`，期望表**不含**中间层 `F1`/`F2`，`want` 6 身份）** —— `b_test.go`：

```go
package p2r9samples
import "testing"
func TestFixture(t *testing.T) {
	t.Run("form_id_in_events", func(t *testing.T) {})
	for _, f := range []string{"F1", "F2"} {
		f := f
		t.Run(f, func(t *testing.T) {
			t.Run("RunA", func(t *testing.T) {})
			t.Run("RunB", func(t *testing.T) {})
		})
	}
}
```

**实测输出（2026-12-09，`go test -json` + 上面验证器；A/B 为本 STEP 通过硬条件，均 ✅）**：

```text
# 样本 A：want 3 身份（父 TestAdmit + 2 子）
WANT=3 RUN=3 PASS=3 SKIP=0 FAIL=0
EXTRA=[] MISSING=[]
VERDICT=✅ want ⊆ run ⊆ passed, run ⊆ ancestors_closure(want) (3 identities)

# 样本 B：want 6 身份（父 TestFixture + form_id_in_events + F1/F2 RunA/RunB），中间层 F1/F2 不在 want
WANT=6 RUN=8 PASS=8 SKIP=0 FAIL=0
EXTRA=[] MISSING=[]
VERDICT=✅ want ⊆ run ⊆ passed, run ⊆ ancestors_closure(want) (6 identities)
```

> **B 为什么 `RUN=8` 却 `EXTRA=[]`**：`run` 比 `want` 多的正是中间层 `TestFixture/F1`、`TestFixture/F2`，它们是 `.../F1/RunA` 的**祖先**，
> 落在 `ancestors_closure(want)` 内，故不判 extra——这正是「`run ⊆ 闭包`」而非「`run == want`」的意义（旧 `run == want` 在真实 3 层必红）。

**「跨进程判重」的必要性（B1 根因，实测）**：把样本 A 的 3 个进程 log 拼接后再做**全局** `Counter`（旧写法）得到：

```text
3 TestAdmit
2 TestAdmit/FORBIDDEN_TARGET
2 TestAdmit/SCOPE_NOT_ALLOWED
```

即一个**完全正确**的 1 级实现在旧全局判重下 `DUPLICATE=3`、`VERDICT=❌`（与 `/tmp/p2-r9-blockers.txt` B1 实测一致）。
新验证器改为**每个 log 文件内**判重 ⇒ 每个进程内每身份恰 1 次 ⇒ A/B 均 ✅。

**三个错误样本（同一验证器，必须 ❌）**：

```text
# 样本 C：漏一个子身份（want 有 FORBIDDEN_TARGET，run 没有）
WANT=3 RUN=2 PASS=2 SKIP=0 FAIL=0
EXTRA=[] MISSING=[('p2r9samples', 'TestAdmit/FORBIDDEN_TARGET')]
VERDICT=❌ MISSING [('p2r9samples', 'TestAdmit/FORBIDDEN_TARGET')]

# 样本 D：多一个无关身份（run 多出 TestOther，非任何 want 的祖先）
WANT=3 RUN=4 PASS=4 SKIP=0 FAIL=0
EXTRA=[('p2r9samples', 'TestOther')] MISSING=[]
VERDICT=❌ EXTRA [('p2r9samples', 'TestOther')]

# 样本 E（R10/A9 如实重写）：同名子测试（`e_test.go` 里 `t.Run("SCOPE_NOT_ALLOWED")` 写两次）
# 真实 Go 会把第二个改名为 `TestDup/SCOPE_NOT_ALLOWED#01` ⇒ 实际由 EXTRA 抓住，**不是** DUPLICATE
WANT=2 RUN=3 PASS=3 SKIP=0 FAIL=0
EXTRA=[('p2r9samples', 'TestDup/SCOPE_NOT_ALLOWED#01')] MISSING=[]
VERDICT=❌ EXTRA [('p2r9samples', 'TestDup/SCOPE_NOT_ALLOWED#01')]
```

**R10/A9 如实订正（样本 E 此前贴的输出与真实不符）**：`e_test.go` 是

```go
package p2r9samples
import "testing"
func TestDup(t *testing.T) {
	t.Run("SCOPE_NOT_ALLOWED", func(t *testing.T) {})
	t.Run("SCOPE_NOT_ALLOWED", func(t *testing.T) {})
}
```

`go test . -run '^TestDup$' -count=1 -json` 的 `run` 身份是 `TestDup`、`TestDup/SCOPE_NOT_ALLOWED`、`TestDup/SCOPE_NOT_ALLOWED#01`——
Go 自己给同名子测试加 `#01` 后缀，**不会**让同一身份在同一进程里出现两次 `run`。故：

- 本样本由 **`EXTRA`** 抓住（`TestDup/SCOPE_NOT_ALLOWED#01` 不在 `want` 的祖先闭包里），**不是** `DUPLICATE`。
  **R11 订正措辞**：§9.1 判据 2 的验证器在 `EXTRA` 处已 `raise`/`exit`，**不可能**在同一份 log 上再打印 `NOT_ISOLATED`；
  若把 ⑥ 挪到 `EXTRA` 之前跑，同一份 log 会额外报 `NOT_ISOLATED`（同一现象的第二个观测）。本节只要求 `EXTRA` 抓住它，
  **不许声称「同时出现」**（旧写法「还会同时报 NOT_ISOLATED」是错的：验证器根本走不到那一步）。
- **`DUPLICATE` 分支在 `-count=1` 单进程纪律下不可达**（真实 Go 不产出同身份重复 `run`），保留为**防御性断言**：
  合成一份同身份两次 `run` 的 JSONL（`/tmp/p2-r10/e5-synth/01-synth.jsonl`）后它仍会红——原始输出：

```text
VERDICT=❌ DUPLICATE (same process) [('p2r9samples', 'TestDup/SCOPE_NOT_ALLOWED')] in /tmp/p2-r10/e5-synth/01-synth.jsonl
```

**判定（本 STEP 通过硬条件）**：样本 A（正确 1 级）与样本 B（正确 3 层）**都必须 ✅**；样本 C/D **都必须 ❌**（`MISSING` / `EXTRA`），
样本 E 由 **`EXTRA`（`#01`）** 抓住（不是 `DUPLICATE`，见上面的如实订正）；`DUPLICATE (same process)` 只由合成 JSONL 证明仍活。
A 或 B 任一 ❌ ⇒ 判据 2 验证器不合格 ⇒ 整批不 ACCEPTED。
样本源码放在 `/tmp` 内联构造，**不碰生产文件**；验收时用真实 `/tmp/p2-t-ident/*.jsonl` 跑同一验证器。

### 9.6 逐身份隔离 + 出处断言正负对照（R10/A1 的 I1/I4 必须 ✅、I2/I3 必须 ❌；R11/R1+R3 的 I7/I7b/I9 必须 ❌、I8 必须 ✅【**R12 历史标注：这三条 `.cmd` 出处断言已停用**】）

> **R12/S1 历史标注（2026-12-09）**：本节 I7 / I7b / I8 / I9 证明的是 **R11 的 `.cmd` 出处三件套**（`NO_PROVENANCE` / `NO_GO_TEST_OUTPUT` / `CMD_RUN_MISMATCH`）。**R12 已改用「验证器自跑」**（§9.1 判据 2 代码块 + §9.7 J1–J5）：不再生成 `.cmd`、不再读任何 log 文件，判定输入是**子进程 stdout**，故这三条断言与 `.cmd` 文件**不再需要**（本轮从判据 2 移除，`NO_PROVENANCE` / `CMD_RUN_MISMATCH` 两条**已删**；`NO_GO_TEST_OUTPUT` 降级为防御性断言）。**但它们的历史原始输出必须保留**（证据链不得静默删除）——它们记录了「从假绿 → 抬高成本 → 结构性自跑」的完整推进。**R12 之后判据 2 的现行正负对照以 §9.7（J1–J5）为准**，本节 I1–I4（隔离）语义仍与 §9.1 的 ⑤ 一致、继续有效。

> **A1 缺陷（第 6 轮 QA D-3/D-4 + 主理人实测）**：R9 只修了「恒红」。若只跑一次 `-run '^TestFixture$'`（父测试自动跑出全部子测试），
> 得到 **1 份** log，用 6 身份期望表判定仍是 `WANT=6 RUN=8 EXTRA=[] MISSING=[] VERDICT=✅ rc=0`；把 §9.1 的 `for` 循环退化成
> 一句 `-run '^Parent$'`，92 个身份照样全绿 ⇒ 「逐身份独立 `-run`」没有任何断言承重。§9.1 的 ⑥ `NOT_ISOLATED` 断言就是补这把刀，
> 本节用真实 Go 证明它会红、且不会把正确实现判红。

**验证器 = §9.1 判据 2 的 python 段原样**（`want ⊆ run ⊆ passed` + 每进程判重 + 每身份独立 log 含 `run` + ⑥ `NOT_ISOLATED`），
样本与 §9.5 同一份源码（`package p2r9samples`，`a_test.go` = `TestAdmit` 1 级、`b_test.go` = `TestFixture` 3 层），
每身份一条独立 `go test . -run '^<PARENT>$/^<SUB>$' -count=1 -json`（1 级为 `-run '^<TEST>$'`），
`resolved` tsv 四列仍为 `pkg \t test \t 退出码 \t 该身份独立 log`。
> **R11 订正（R12 已标注停用）**：下面 I1–I4 的输出是 **R10 时点**的验证器产出（当时尚无 R11 的 `.cmd` 出处断言）；
> R11 的 `.cmd` / `Action="output"` / `CMD_RUN_MISMATCH` 三条由紧随其后的 **I7 / I7b / I8 / I9** 用**R11 时点的 §9.1 代码**证明——
> **R12/S1 起这三条断言已从判据 2 移除**（改为验证器自跑），本节 I7–I9 只作历史证据保留，不得再当作现行验收闸门。

**四个样本的构造差异（这是本节的全部意义）**：

| 样本 | 构造 | 期望 |
|---|---|---|
| **I1（正例·3 层）** | want 6 身份（`TestFixture` + `form_id_in_events` + `F1/F2·RunA/RunB`），每身份一条独立 `-run` | **✅** |
| **I4（正例·1 级）** | want 3 身份（`TestAdmit` + 2 个子测试），每身份一条独立 `-run` | **✅** |
| **I2（反例·未隔离）** | 6 身份各自的 log 全部是**同一份父 log 的拷贝**（`-run '^TestFixture$'` 跑一次后 `cp` 6 份） | **❌ NOT_ISOLATED** |
| **I3（反例·`-run` 退化）** | `for` 循环退化成一句 `-run '^TestFixture$'`，6 身份 `resolved` **全部指向同一个文件** | **❌ NOT_ISOLATED** |

**实测输出（2026-12-09，真实 `go1.22.5` + 上面验证器；I1/I4 必须 ✅、I2/I3 必须 ❌）**：

```text
# I1（正例·3 层，want 6 身份，每身份独立 -run）
WANT=6 RUN=8 PASS=8 SKIP=0 FAIL=0
EXTRA=[] MISSING=[]
NOT_ISOLATED=[]
VERDICT=✅ want ⊆ run ⊆ passed, run ⊆ ancestors_closure(want), 每身份自有 log 只含本路径 (6 identities) / SKIP+FAIL+DUPLICATE=0

# I4（正例·1 级，want 3 身份，每身份独立 -run）
WANT=3 RUN=3 PASS=3 SKIP=0 FAIL=0
EXTRA=[] MISSING=[]
NOT_ISOLATED=[]
VERDICT=✅ want ⊆ run ⊆ passed, run ⊆ ancestors_closure(want), 每身份自有 log 只含本路径 (3 identities) / SKIP+FAIL+DUPLICATE=0

# I2（反例·6 身份各自的 log 全是同一份父 log 的拷贝）
PARENT_EXIT=0
WANT=6 RUN=8 PASS=8 SKIP=0 FAIL=0
EXTRA=[] MISSING=[]
NOT_ISOLATED=[('p2r9samples', 'TestFixture/form_id_in_events', [('p2r9samples', 'TestFixture/F1'), ('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/F2/RunB')]), ('p2r9samples', 'TestFixture/F1/RunA', [('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/F2/RunB'), ('p2r9samples', 'TestFixture/form_id_in_events')]), ('p2r9samples', 'TestFixture/F1/RunB', [('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F2'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/F2/RunB'), ('p2r9samples', 'TestFixture/form_id_in_events')]), ('p2r9samples', 'TestFixture/F2/RunA', [('p2r9samples', 'TestFixture/F1'), ('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2/RunB'), ('p2r9samples', 'TestFixture/form_id_in_events')]), ('p2r9samples', 'TestFixture/F2/RunB', [('p2r9samples', 'TestFixture/F1'), ('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/form_id_in_events')])]
VERDICT=❌ NOT_ISOLATED p2r9samples/TestFixture/form_id_in_events 的 log 里出现非本路径身份 [('p2r9samples', 'TestFixture/F1'), ('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/F2/RunB')]（该 -run 没锁住这一支, log=/tmp/p2-r10/i2/02-copy.jsonl）

# I3（反例·-run 退化成 ^TestFixture$，6 身份共用同一份 log）
WANT=6 RUN=8 PASS=8 SKIP=0 FAIL=0
EXTRA=[] MISSING=[]
NOT_ISOLATED=[('p2r9samples', 'TestFixture/form_id_in_events', [('p2r9samples', 'TestFixture/F1'), ('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/F2/RunB')]), ('p2r9samples', 'TestFixture/F1/RunA', [('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/F2/RunB'), ('p2r9samples', 'TestFixture/form_id_in_events')]), ('p2r9samples', 'TestFixture/F1/RunB', [('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F2'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/F2/RunB'), ('p2r9samples', 'TestFixture/form_id_in_events')]), ('p2r9samples', 'TestFixture/F2/RunA', [('p2r9samples', 'TestFixture/F1'), ('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2/RunB'), ('p2r9samples', 'TestFixture/form_id_in_events')]), ('p2r9samples', 'TestFixture/F2/RunB', [('p2r9samples', 'TestFixture/F1'), ('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/form_id_in_events')])]
VERDICT=❌ NOT_ISOLATED p2r9samples/TestFixture/form_id_in_events 的 log 里出现非本路径身份 [('p2r9samples', 'TestFixture/F1'), ('p2r9samples', 'TestFixture/F1/RunA'), ('p2r9samples', 'TestFixture/F1/RunB'), ('p2r9samples', 'TestFixture/F2'), ('p2r9samples', 'TestFixture/F2/RunA'), ('p2r9samples', 'TestFixture/F2/RunB')]（该 -run 没锁住这一支, log=/tmp/p2-r10/i2/00-parent.jsonl）
```

**为什么 I2/I3 只有 5 个身份红、父身份 `TestFixture` 不红**：父身份用 `-run '^TestFixture$'` 跑出整棵子树是**它的正确语义**（log 里全是它的后代），
并非「没锁住」。但**同一份 log 冒充 5 个子身份**必然把兄弟跑出来 ⇒ 5 条 `NOT_ISOLATED` ⇒ 整体 `VERDICT=❌`。
这正是 R9 放过的假绿：旧验证器对 I2/I3 给 `VERDICT=✅`（主理人实测 `NO_RUN_ACTION_FOR=[]` 也为空），现在必红。

**I7（伪造 ❌）/ I8（真实 ✅）/ I9（R3 顶替 ❌）：出处断言的正负对照（R11/R1+R3，2026-12-09 实测 `go1.22.5`）**

样本构造（`/tmp/p2-r11`，`probe` 模块的 `TestAdmit` + 2 个子测试 = 3 身份，与 §9.1 判据 2 的 python 段**原样**同一份验证器）：

| 样本 | 构造 | 期望 |
|---|---|---|
| **I7（伪造·无 `.cmd`）** | 完全没跑 `go test`，手工 `printf` 3 份**两行裸 JSON**（`{"Action":"run",…}` + `{"Action":"pass",…}`），不写 `.cmd` | **❌ `NO_PROVENANCE`** |
| **I7b（伪造·`.cmd` 齐全）** | 同一份伪造 log，但 `.cmd` 按期望格式写好 ⇒ 证明只补 `.cmd` 不够，`Action="output"` 才是「真跑过」的痕迹 | **❌ `NO_GO_TEST_OUTPUT`** |
| **I8（真实）** | `go test probe -run '<RE>' -count=1 -json` 真实产出的 3 份 log + 同名 `.cmd` | **✅** |
| **I9（R3 顶替）** | 父身份 `TestAdmit` 的 resolved 行指向后代 `TestAdmit/SCOPE_NOT_ALLOWED` 的 log 与其 `.cmd`（`path_related` 认为同路径因而旧规则放行） | **❌ `CMD_RUN_MISMATCH`** |

实测原始输出：

```text
# 旧验证器（R10 版，无出处断言）对 I7 的伪造 log —— 这就是第 7 轮 QA D-1 / 主理人实测的假绿
WANT=3 RUN=3 PASS=3 SKIP=0 FAIL=0 PROC_EXIT_NONZERO=0
EXTRA=[] MISSING=[] PASS_MISSING=[]
NOT_ISOLATED=[]
VERDICT=✅ want ⊆ run ⊆ passed, run ⊆ ancestors_closure(want), 每身份自有 log 只含本路径 (3 identities) / SKIP+FAIL+DUPLICATE=0

# I7（伪造·无 .cmd）⇒ 必须 ❌
VERDICT=❌ NO_PROVENANCE /tmp/p2-r11/i7/01-TestAdmit.jsonl（该 log 无同目录 .cmd 出处记录）

# I7b（伪造·.cmd 齐全，但 3 份 log 的 Action="output" 行数均为 0）⇒ 必须 ❌
VERDICT=❌ NO_GO_TEST_OUTPUT /tmp/p2-r11/i7b/01-TestAdmit.jsonl（log 内无 Action=output，疑似手工伪造）

# I8（真实 go test -json + .cmd）⇒ 必须 ✅
WANT=3 RUN=3 PASS=3 SKIP=0 FAIL=0 PROC_EXIT_NONZERO=0
EXTRA=[] MISSING=[] PASS_MISSING=[]
NOT_ISOLATED=[]
VERDICT=✅ want ⊆ run ⊆ passed, run ⊆ ancestors_closure(want), 每身份自有 log 只含本路径 (3 identities) / SKIP+FAIL+DUPLICATE=0

# I9（R3：父身份指向后代的 log + 后代 .cmd）⇒ 必须 ❌
VERDICT=❌ CMD_RUN_MISMATCH /tmp/p2-r11/i8/02-TestAdmit_SCOPE_NOT_ALLOWED.cmd（首行 '# CMD: go test probe -run ^TestAdmit$/^SCOPE_NOT_ALLOWED$ -count=1 -json' != 期望 '# CMD: go test probe -run ^TestAdmit$ -count=1 -json'）
```

`grep -c '"Action":"output"'` 实测：I7 / I7b 三份 log 全 **0**；I8 三份真实 log 为 **8 / 6 / 6**（父身份 8 行、两个子身份各 6 行）。
`grep -c CMD` 实测：I7 三份全 **0**（无任何「跑过 `go test`」的痕迹）。I7（或 I7b）任一被判 ✅、或 I8 被判 ❌、或 I9 未被抓 ⇒
判据 2 验证器不合格 ⇒ 整批不 ACCEPTED。

> **R10 订正（施工单原式的实测反例，必须记）**：若把 ⑥ 写成「只允许 `{自身} ∪ 严格祖先`」，则**正确**的 I1 样本里父身份
> `TestFixture` 会因为 log 里出现自己的后代（`F1` / `F1/RunA` / `form_id_in_events` …）被判 `NOT_ISOLATED`：
> 实测 `TestFixture EXTRA=['TestFixture/F1','TestFixture/F1/RunA','TestFixture/F1/RunB','TestFixture/F2','TestFixture/F2/RunA','TestFixture/F2/RunB','TestFixture/form_id_in_events']`，
> 其余 5 个身份 `EXTRA=[]` ⇒ **正确实现恒红 = B1 复发**。故 ⑥ 落成「同路径（自身 / 祖先 / 后代）」而非「自身 + 严格祖先」：
> 兄弟仍被抓住（I2/I3 红），父身份不再误红（I1/I4 绿）。§9.5 的 B（`RUN=8` 却 `EXTRA=[]`）与本节的 I1 用的是同一条判据语义。

---

### 9.7 判据 2「验证器自跑」正负对照（R12/S1：J1–J5；**R13：J4 如实降级 + 新增 J6 静态清单**，用 §9.1 判据 2 的 python 段原样实跑）

> **为什么必须新增本节（第 8 轮 QA B-1 / 架构师 BLK-2 / 主理人实测）**：旧验证器的期望集是「循环自己刚写出的 resolved tsv」，
> 从不与 §9.0.1 的 92 身份期望表比对 ⇒ 只给 **1 个**身份的 resolved 就 `VERDICT=✅`；而「施工方交 log、验收方读 log」
> 这条交接面又让 3 行裸 JSON（`run` + `output` + `pass`）+ 1 行 `.cmd`、**零 `go test`** 也能过。
> R12 的解法不是再加一条文本锚（`Package`/`Elapsed`/`Time`/`-run` 逐字相等**全部可伪造**，log hash 重跑对账**不可行**——
> `Time`/`Elapsed`/`ok 0.161s` 每次都变），而是**验证器自己跑 `go test`、在内存里读 stdout、自己判定**（§9.1 代码原样）。
> 本节用 6 个样本证明这条改造**能红也能绿**：J1 正例必须 ✅，J2（规模）/ J3（隔离）/ J5（失败传播）/ **J6（静态清单：伪造包 ❌、真实包 ✅）** 必须按列出的错误码红；
> **J4 不再是「伪造不可能」的论证，而是如实的鉴别边界声明**（R13：伪造面下移到被测进程的 `TestMain`，`go test -json` 信任它）。

**样本构造（`/tmp/p2-r12` 的 J1–J5，`/tmp/p2-r13` 的 J6，`go1.22.5`；验证器核心 = §9.1 判据 2 的 python 段逐字原样）**：
**R13/R2 起样本与生产脚本分离**——生产验证器（§9.1）**零 env 开关**（四个 `P2_*` 覆写口已删、见 §9.1 ① 的 `ENV_OVERRIDE_FORBIDDEN`），
样本改由**独立的 `verify_samples.py`** 跑（常量 + 位置参数选样本目录；这个开关**只存在于样本脚本**，不进生产脚本）。
下表 J1–J5 的输出是 **R12 时点**的（当时用 env 覆写指向样本），R13 未重跑 J1–J5、**不冒充新实测**；J6 是 R13 现场产出。

| 样本 | 构造 | 期望 |
|---|---|---|
| **J1（正例·3 身份）** | `/tmp/p2-r12/j1` 的 `TestAdmit` + 2 个子测试；expected.tsv 3 行；`P2_EXPECTED_N=3`（样本真实规模） | **✅** |
| **J2（规模·B-1 的攻击）** | 同一模块，但 expected.tsv **只有 1 行**（`TestAdmit`），N 用**默认 92** | **❌ `EXPECTED_SIZE_MISMATCH`** |
| **J3（隔离）** | 同一模块 + 同一 3 行 expected，但把 `-run` 退化成 `'^%s$' % test.split('/')[0]`（即 `^Parent$`） | **❌ `NOT_ISOLATED`** |
| **J4（鉴别边界·R13 如实降级）** | 论证 + 实证：验证器只读入一份期望来源（R13 起为**从 §9.1 表格现场 re-derive**，见 §9.1 代码），`go test` 的 stdout 用 `subprocess.run(capture_output=True)` 在内存里直读；证据 jsonl 是**输出**不是**输入** | **这条改造只消除「交接日志文件」通道；不能证明断言被执行（伪造面下移到 `TestMain`）⇒ 判据 2 只证明「某进程输出了 run/pass」，真锚是判据 3 + 判据 9** |
| **J5（失败传播）** | 同一模块，把 `TestAdmit/SCOPE_NOT_ALLOWED` 改成 `t.Fatal(...)` | **❌ `TEST_EXIT_NONZERO`**（不是 ✅） |
| **J6（静态清单·R13 新增）** | `/tmp/p2-r13/fake`：**只有 `TestMain`、包内 0 个 `Test` 函数**的包（从 `-test.run` 反推身份后 printf `=== RUN` / `--- PASS` / `PASS`，`os.Exit(0)` 不调 `m.Run()`）；`/tmp/p2-r13/real`：真实 `TestAdmit` + 2 子测试 | **伪造包 ❌ `TEST_NOT_IN_STATIC_LIST`（R12 式验证器同一样本给 ✅）；真实包 ✅** |

原始输出（2026-12-09 实跑，逐字）：

```text
# J1（正例：真实 3 身份，各自独立 -run）⇒ 必须 ✅
EXPECTED=3 RUN=3 PASS=3
VERDICT=✅ 逐身份自跑 3 个身份，各自独立 -run、进程内判重、隔离检查、规模与期望集合一致
J1_EXIT=0

# J2（规模：expected.tsv 只有 1 个身份，默认断言 92）⇒ 必须 ❌（这正是 QA B-1 的攻击，旧验证器给 ✅）
VERDICT=❌ EXPECTED_SIZE_MISMATCH 1 != 92
J2_EXIT=1

# J3（隔离：-run 退化成 ^Parent$）⇒ 必须 ❌
VERDICT=❌ NOT_ISOLATED ./TestAdmit/FORBIDDEN_TARGET 含兄弟 ['TestAdmit/SCOPE_NOT_ALLOWED']
J3_EXIT=1

# J5（失败传播：把一个子测试改成 t.Fatal）⇒ 必须 ❌（第一行 + stdout 尾部节选，完整见 /tmp/p2-r12/j5.out）
VERDICT=❌ TEST_EXIT_NONZERO ./TestAdmit rc=1
:"p2sample","Test":"TestAdmit","Output":"=== RUN   TestAdmit\n"}
{"Time":"2026-12-09T18:59:48.470168+08:00","Action":"run","Package":"p2sample","Test":"TestAdmit/SCOPE_NOT_ALLOWED"}
…（stdout[-2000:] 中段省略，含 `s_test.go:6: J5：…` 与 `--- FAIL: TestAdmit/SCOPE_NOT_ALLOWED`）…
{"Time":"2026-12-09T18:59:48.470561+08:00","Action":"output","Package":"p2sample","Output":"FAIL\tp2sample\t0.181s\n"}
{"Time":"2026-12-09T18:59:48.470574+08:00","Action":"fail","Package":"p2sample","Elapsed":0.181}
J5_EXIT=1
```

**J4 的实证（R12 时点，历史块保留；R13 已如实降级，见下方 J6）**：判定输入是子进程 stdout，**不存在可写的日志交接面**——
这半句成立；但「因此没有伪造通道」**不成立**（R13 第 9 轮 QA P1-2 / 主理人实测）。

```text
grep -n 'read_text\|write_text' verify2.py
17:for line in Path(EXPECTED_TSV).read_text().splitlines():     # 唯一被读入的文件：期望身份表
53:    ev.write_text(p.stdout or '')                              # 证据 jsonl 只写不读

python3 -c "import subprocess;p=subprocess.run(['/Users/zmb/rsi-toolchain/go/bin/go','version'],capture_output=True,text=True);print('STDOUT_IN_MEMORY=%r'%p.stdout.strip());print('HANDOFF_FILE=None')"
STDOUT_IN_MEMORY='go version go1.22.5 darwin/arm64'
HANDOFF_FILE=None
```

**J6 原始输出（R13 现场实跑，`go1.22.5`；样本 = `/tmp/p2-r13/{fake,real}`，验证器 = §9.1 判据 2 的 python 段原样，仅样本目录不同）**：

```text
# ① 伪造包：只有 TestMain、包内 0 个真实 Test 函数。先证明 R12 式（无静态清单断言）会被它骗过
$ python3 verify_r12_nostatic.py fake        # = R12 验证器（删掉 ⓪ 后的同构副本）
EXPECTED=2 RUN=2 PASS=2
VERDICT=✅ 逐身份自跑 2 个身份，各自独立 -run、静态清单命中、进程内判重、隔离检查
R12_STYLE_EXIT=0
# 它真的输出了 run/output/pass（同一进程 stdout 原样节选）：
$ go test . -run '^TestAdmit$' -count=1 -json
{"Time":"2026-12-09T19:18:42.328207+08:00","Action":"start","Package":"fakesample"}
{"Time":"2026-12-09T19:18:42.464889+08:00","Action":"run","Package":"fakesample","Test":"TestAdmit"}
{"Time":"2026-12-09T19:18:42.464912+08:00","Action":"output","Package":"fakesample","Test":"TestAdmit","Output":"=== RUN   TestAdmit\n"}
{"Time":"2026-12-09T19:18:42.464947+08:00","Action":"output","Package":"fakesample","Test":"TestAdmit","Output":"--- PASS: TestAdmit (0.00s)\n"}
{"Time":"2026-12-09T19:18:42.464953+08:00","Action":"pass","Package":"fakesample","Test":"TestAdmit","Elapsed":0}
{"Time":"2026-12-09T19:18:42.464956+08:00","Action":"output","Package":"fakesample","Output":"PASS\n"}

# ② 同一伪造包 + R13 的 ⓪ 静态清单断言 ⇒ 必须 ❌
$ python3 verify_samples.py fake
VERDICT=❌ TEST_NOT_IN_STATIC_LIST ./TestAdmit（`go test -list` 未列出该顶层测试 ⇒ TestMain 伪造或无该测试；static 共 0 个，前 5 例=[]）
FAKE_EXIT=1
# 为什么 static 共 0 个：`-list` 本身会执行 TestMain 并立刻 os.Exit(0)，一个真实测试也列不出来
$ go test . -list '^Test' -count=1
=== RUN   
--- PASS:  (0.00s)
PASS
ok  	fakesample	0.453s
LIST_EXIT=0

# ③ 真实包（TestAdmit + 2 子测试）：静态清单命中 ⇒ 必须 ✅（不误红）
$ python3 verify_samples.py real
EXPECTED=2 RUN=3 PASS=3
VERDICT=✅ 逐身份自跑 2 个身份，各自独立 -run、静态清单命中、进程内判重、隔离检查
REAL_EXIT=0
$ go test . -list '^Test' -count=1
TestAdmit
ok  	realsample	0.473s
```

> **⓪ 的边界（不许再放大成「无伪造通道」）**：`go test -list` 断言的是「**该顶层测试真的被编译进这个包**」，
> 它挡住「包内零测试、只在 `TestMain` 里 printf」这一类；**挡不住**「真实测试函数存在但断言被删空 / `t.Skip` 改 `return`」。
> 后一类只能由判据 3（删掉生产逻辑 ⇒ 该测试必红）抓。三层关系写死：**判据 2 前置（跑了、跑的是这一支、顶层测试存在）
> → 判据 3 承重（删了生产代码就必红）→ 判据 9 承重（DB 导出与生产计数器对账）**。


**J1–J6 的通过硬条件**：J1 必须 ✅ 且 `EXPECTED=3 RUN=3 PASS=3`；J2 必须 ❌ 且错误码是 `EXPECTED_SIZE_MISMATCH`（不是 `MISSING`）；
J3 必须 ❌ 且错误码是 `NOT_ISOLATED`；J5 必须 ❌ 且错误码是 `TEST_EXIT_NONZERO`（不是 ✅、也不是 `FAIL`——失败在子进程退出码这一关就被抓住）；
**J6 必须：伪造包 ❌ 且错误码是 `TEST_NOT_IN_STATIC_LIST`、真实包 ✅**（任一反向 ⇒ 静态清单加固无效）。
**J4 不是通过条件，是边界声明**：不得再用 J1–J3/J5/J6 的 ✅ 推出「判据 2 无法伪造」。
任一条不符 ⇒ 判据 2 验证器不合格 ⇒ 整批不 ACCEPTED。

**在真实仓库上跑同一份验证器（R13 现场，`TABLE_SUM`/`EXPECTED_DERIVED` 92 生效、但 P2 未施工故记 ❌ 的实证）**：

```text
# R12 时点（历史，验证器读 /tmp/p2-t-expected.tsv；R13 起不再有 tsv 中转）
cd /Users/zmb/study/RSIPlateform && python3 /tmp/p2-r12/verify2.py
VERDICT=❌ NO_RUN_ACTION_FOR ./internal/adapter/TestAdmitCandidateTable
REAL_EXIT=1

# R13 现行验证器（代码从 §9.1 判据 2 代码块**原样抽出**为 /tmp/p2-r13/verify2_prod.py 后实跑；
#   时点 = a25af61（STEP2 提交后）；STEP3/STEP4 只改判据 3 / 判据 9 与 timeout，不改本段判定输出；
#   /tmp/p2-base-after.txt 临时写入当前 HEAD 以满足判据 1 的前置，跑完即删）
$ git rev-parse HEAD > /tmp/p2-base-after.txt && python3 /tmp/p2-r13/verify2_prod.py
REPO_ABS=/Users/zmb/study/RSIPlateform
REPO_SHA=a25af61979d0df8424f30d9fa557d224f92b141f
AFTER=a25af61979d0df8424f30d9fa557d224f92b141f
GO_VER=go version go1.22.5 darwin/arm64
EXPECTED_N=92
EXPECTED_DERIVED=92
TABLE_SUM=92
EXPECTED_SET_SHA256=0e8e140972e36963aa90e93449cc9c7c332df8fdc47588bf477035f559a9f212
VERDICT=❌ TEST_NOT_IN_STATIC_LIST ./internal/adapter/TestAdmitCandidateTable（`go test -list` 未列出该顶层测试 ⇒ TestMain 伪造或无该测试；static 共 365 个，前 5 例=['TestAcceptedValuesCarryNoCause', 'TestAcquireServeLease_DifferentKeysParallel', 'TestAcquireServeLease_RejectsEmptyKey', 'TestAcquireServeLease_RejectsSecondAcquire', 'TestAcquireServeLease_ReleaseIsIdempotentAndReusable']）
EXIT=1
```

即：92 身份的期望集**从 §9.1 表格现场 re-derive 成功**（`TABLE_SUM=92`、`EXPECTED_DERIVED=92`、无 `EXPECTED_SIZE_MISMATCH`），
`REPO_SHA == AFTER` 的前置也过了，验证器**真的进入** `./internal/adapter` 并执行了 ⓪ 静态清单，
只是 P2 的三处门禁与 T1 测试尚未施工（`TestAdmitCandidateTable` 不存在 ⇒ `static` 里没有它）⇒ 如实记 ❌。
**这正是「规格未施工」的预期输出，不得把它写成施工方问题，也不得用样本 J1/J6 的 ✅ 冒充真实件的 ✅。**

## §10 风险与诚实标注

### R1 层级判定能力受限
codex Q2 定论：**「`SOURCE` 最低 L2」不能证明任意源码变更就是 L2**，无法确定层级的候选不得降格放行。
P2 只做「**按契约准入**」的最小保证，**不宣称 L2/L5 层级映射**（真正的层级判定要等 P3）。
**不得用作用域拒绝代证天花板拒绝**（`SCOPE_NOT_ALLOWED` 不能冒充 `LEVEL_ABOVE_CEILING`）；
**F1 固定 L1、没有合法的「低于 L1 天花板」夹具**，不得宣称 F1 自然产生超天花板候选。

### R2 契约可实现性对 10 个内置 Adapter 全部 UNVERIFIED
**§14.6 A 零值假绿方向（codex 纠正 A，勿沿用「全拒死」）**：`hypothesis_validation.go:111/117/125`
比较的是值为 `"NONE"` 的 `ModeNone`（`capability_profile.go:59`），零值 `""` ≠ `"NONE"`
⇒ 不触发 `return false`、直接 `return true` ⇒ **PARAMETER / CONFIG / RUNTIME 被错误放行**，
是比「全平台拒死」更隐蔽的**假绿**（后者立刻暴露，前者不会）。v2「全拒死」判断已被 codex 推翻。
`CapabilityProfile` 全 nil。UI 显示「未校验」，**不显示成通过**。填 Profile = P2-fix1。

### R3 防篡改不完整
远端 worker 无信任锚，同步篡改检测不到。签名机制不在 P2 范围。

### R4 worker 协议兼容（已核实，留一个真实缺口）
`internal/worker` 与 `worker_handler.go` 全文无 `DisallowUnknownFields`（`git grep` 无输出），`client.go:97-102` 标准 `json` 解码
⇒ 向后兼容成立。但**存量老 worker 不执行执行前复校**，第三个门禁对它们永远不生效
⇒ **P2 正确性前提，已并入 P2**（codex Q1 / §14.6 C：原独立 P2-fix2 并入 P2，§5「旧 worker 阻断并入 P2」
落地 `min_worker_version` / 带版本准入能力，claim 时拒绝不支持执行前复校的旧 worker）。
**P2 结项四问必须单独回答这一条的验收结果**（§9 判据 8-B / §11 硬约束①，不得并入「其他」）；
**不许再指向独立 P2-fix2**。

### R5 codex 未评审（**已解除，2026-12-09**）
前两轮额度上限（18:55 / 19:52）由架构师 + QA 替代并如实标注。
**第 3 轮已产出唯一有效结论**（§12.3）：Q1–Q7 全定论、只读核验 `git status --porcelain` 为空（与 §12.3 表格、§0.3 口径一致）、v2 仍判不可施工。
⇒ 本项不再是「未评审」；但 v3 须按 §12.4 的 **R0–R7** 执行序落实（两路第 4 轮 R6 架构师 / R7 QA 均判「可施工」才进 TDD，见 §12.4 Q6）。

### R6 「创建候选」与计划措辞不一致
见 Q6，已在计划里勘误并附不放松理由。

### R7（v2 新增）契约可能被「通用 PUT」静默清零
`ProgramHandler.Update`（`program_handler.go:156`）从零构造 `programDef`。不显式处理，
一次普通程序编辑就会把契约抹掉且**没有任何报错**。T8 + M-L 专钉。

### R8（v2 新增）五形态验收成本高
9 条验收里有 5 格要真实驱动不同执行形态（F1 需不配模型的运行环境、F5 需真实源码程序）。
这是必要成本：只验一格就是假绿。**不留人工通道**：任一格缺独立原始输出
（**Run A 正向对照副作用计数 > 0 + Run B 拒绝副作用计数 == 0**）⇒ **整批不 ACCEPTED**
（与 §7.4 / §9-9「不许留 R8 人工逃生口」「任一格未验证 ⇒ 不 ACCEPTED」一致，由文件存在性 + `diff`
退出码机器判定，不得用「某人看一眼即可视为验证」替代）。**R8 是必要成本，不是逃生口**。

### R9（v2 新增）确定性规则不落实则 reason/Hash 漂移
§3.2.2 的判定顺序（**固定九步 ①–⑨**，由唯一函数 `AdmitCandidate` 实现，§4 Q1）必须有 T18 兜底；否则同一契约今天报 A 明天报 B，
指纹跨进程不稳定 ⇒ 执行处误判「篡改」。

### R10 契约写服务的并发一致性与可见性（Q6 DB CAS；v2「只做缺失回填」描述已过期）
**Q6 已落地 DB CAS，v2 该描述已过期**：`program_registry` 加**独立行版本列**，同事务内
`UPDATE … WHERE id=? AND version=?` 条件更新；两个 PUT 共用「**先提交数据库、后发布内存状态**」写服务
（不得降级为进程内顺序化遗留）；HTTP **428**（缺 `If-Match`）/ **412**（版本不匹配含 CAS 失败）/
**409**（独立业务状态冲突）/ **403**（审批不足）；**ETag 与真实 CAS 行版本一致**
（ETag 由独立行版本列生成，不由契约 JSON 生成；见 §5「数据库 CAS 写服务」「HTTP 口径」）。
有意的可见性削弱仍须 WARN 审计（`AdminService.Audit`）让人发现，否则会变成「代码里明明写了 L1，
线上还是 L3」；**但这是 §6 判据表第 9 行已登记的唯一保留的人工确认项，不是自动化结论**。

### R11（R15 新增）55 个施加入口的可写性 UNVERIFIED
`scripts/mut/` **今天不存在**，55 条变异 **0 条真跑**（R15 只实测了闸门本身，没有、也无法在施工前造出 55 个脚本）。
§7.3:1612 自己已记「39 个里至少 22 个**写不出来**」，扩到 55 后该比例只会更差。
⇒ **不得在任何报告/交接里表述为「判据 3 已具备验收能力」**；只允许写「判据 3 的取证程序已定义、55 个入口待造、活性零证据」。

### R12（R15 新增）施加入口与验证器的执行者都是施工方
冻结只能阻止「**写完之后改**」，阻止不了「**一开始就写成一行无害删除 + 一条同义反复的测试**」。
R15 的 `INDEX_FLAG_SET` / `EVIDENCE_TEST_MUTATED` / `DELETION_MUT_ADDED_LINES` 只是把伪造成本抬高，不是「不可能」。
缓解（**非机器**，如实标注）：第三方抽检 5–8 条 `scripts/mut/*.sh` 的语义保真度（人工读脚本 + 逐条对照 §7.3 的锚点列），
抽检结论写进 PR #246 描述，**不得**当作判据 3 的机器证据。

### R13（R15 新增）`verifier_sha256` 零绑定 + §9.3 守卫只做节级比较 + §7.3 无任何哈希绑定
- `verifier_sha256` 全仓零命中（实测 `NO_VERIFIER_SHA_BINDING`）⇒ 验收协议可在两轮之间被全文改写而不触发守卫。
- §9.3 章节守卫的 `ALLOWED` 含 `'## §9 验收判据'` ⇒ §9 内部代码语义改动照样 `GUARD_OK True`；`S9_CODE_SHA256` 只能防「**事后改写 §9 代码块**」。
- 它**防不住 §7.3**：实测把 `§7.3:1622` M-A 行的路径格加一个 `docs/README.md`（`internal/agent/agent.go` → `internal/agent/agent.go`, `docs/README.md`），
  `S9_CODE_SHA256` **逐位不变**（改前/改后均 `4da6f191faab9efad8f063b134d3a0f95fee719c934224e8f1716b19ba4176be`，`IDENTICAL True`）。
  而 §7.3 的「路径 / 锚点 / 类别」正是判据 3 的三个判定输入之一 ⇒ **§7.3 是全规格唯一没有任何哈希绑定的判定输入**。
- R15 时点实测（判据 3 加入 `INDEX_FLAG_SET`、§9.3 允许集加入 `## §10`、守卫加 `set -eu` fail-closed 之后）：`S9_CODE_BLOCKS=103` /
  `S9_CODE_SHA256=4da6f191faab9efad8f063b134d3a0f95fee719c934224e8f1716b19ba4176be`（R14 的 `5d16f954…` 是旧值，已过期）。
- **R15/STEP5 已把守卫改成 fail-closed**：`set -eu` + python 段 `|| { echo 'GUARD_FAILED step=SECTIONS'; exit 1; }`，
  因此「改到未登记节」现在会 `GUARD_FAILED`/EXIT=1，不再打印 `GUARD_OK True`（同一负样本旧版实测 `GUARD_OK True`/EXIT=0）。

---

## §11 与四条硬约束的逐条对账

> **R3 定稿口径**：四行全部重做成「**能红的用例编号 + 单点变异编号**」对账。
> **不凭名字存在认定覆盖**：每行以「完整实现绿 + 单点删掉这一处 ⇒ 指定 T / 子用例 `--- FAIL`」成对判定；
> 只列 T / M 名字、或只写「跑绿」，都不算覆盖。每行点名的 T / M 编号必须在 §7 真实存在（核对命令见 11.1），
> 不许用「穷举多少例」推出守卫被钉住，也不留无用例、无变异却记变强的结论。
> §12.2 P1-1 与 §14.3 #15 的历史错账正文及「v3 订正（2026-12-09）」标注按第 6 环结果原样保留。

### 11.1 名字与数字核对（写表之前现场复跑）

```bash
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u | wc -l
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u | wc -l
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| T[0-9]+ \|/{print}' docs/governance/p2-design.md | sed -E 's/^\| (T[0-9]+).*/\1/' | sort -u > /tmp/p2-s7-t.txt
awk '/^## §7 /{on=1} /^## §8 /{on=0} on && /^\| M-[A-Z]+[0-9]* /{print}' docs/governance/p2-design.md | sed -E 's/^\| (M-[A-Z]+[0-9]*).*/\1/' | sort -u > /tmp/p2-s7-m.txt
cat /tmp/p2-s7-t.txt /tmp/p2-s7-m.txt | sort -u > /tmp/p2-s7-names.txt
awk '/^## §11 /{on=1} /^## §12 /{on=0} on{print}' docs/governance/p2-design.md | grep -oE 'T[0-9]+|M-[A-Z]+[0-9]*' | sort -u > /tmp/p2-s11-names.txt
comm -23 /tmp/p2-s11-names.txt /tmp/p2-s7-names.txt
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++} END{print n,s,e}' docs/governance/p2-design.md
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变松/)l++} END{print l+0}' docs/governance/p2-design.md
awk '/^#### 3\.4\.1 /,/^#### 3\.4\.2 /' docs/governance/p2-design.md | grep -c '^| `G[123]-'
sed -n '158,281p' internal/controlplane/programs.go | grep -cE 'ID:[[:space:]]*"[^"]*-demo"'
sed -n '/^func Instances/,/^}/p' internal/adapter/bootstrap/bootstrap.go | grep -c "New("
grep -nE '^func \(r \*Runner\) Run\(' internal/agent/agent.go
grep -nE '^func \(r \*Runner\) run\(' internal/agent/agent.go; echo "lowercase run exit=$?"
git grep -n ChangeKind -- internal/worker/job.go; echo "ChangeKind exit=$?"
```

原始输出：

```text
37
37
（comm -23 无输出）
19 12 7
0
7
9
10
286:func (r *Runner) Run(goal *optimizer.Goal, actx *adapter.Context) (*optimizer.Report, error) {
lowercase run exit=1
ChangeKind exit=1
```

实跑值（R9 重跑，上方「原始输出」块是 R3 时点快照、保留为历史）：§7 的 T 编号 **37** 个、M 编号 **39** 个（T1–T28 全部覆盖 + T29–T37 正式编号；M-A…M-AL，R8 加 `M-AK`、R9 加 `M-AL`；**T 编号 ≠ Go 测试身份 ≠ 子用例 ≠ 前端用例**，裁定 3）；
§6 汇总 `19 12 7` 即 **19 行 / 12 强 / 7 不变 / 0 松**（变松行数命令输出 `0`）；角色 ID 清单 **7** 行
（`每角色恰好一次` 是恒定断言，**总数不恒定**）；**9 个 demo 字面量 + 2 个领域程序 = 11 个程序 ID `unique 11`**，
而 `Instances()` 的 `New(` = **10 个 Adapter 实例**，两者不同源、不机械替换；`(*Runner).Run` 在 `agent.go:286`，
小写 `run` 零命中，`ChangeKind` 零命中 exit 1。`/tmp/p2-s11-names.txt` 对 `/tmp/p2-s7-names.txt` 的
`comm -23` 必须无输出，命中数贴进结项报告。

**R8 现场重跑（2026-12-09，加 `M-AK` 后）**：与本段命令同一组，输出 T=`37`、M=`38`、`comm -23` 无输出、`19 12 7`、`0`、`7`、`9`、`10`、`Run:286`、`lowercase run exit=1`、`ChangeKind exit=1`；即 T 编号 37（不变）、M 编号 38（+1）、§6 `19 12 7`（不变，`M-AK` 挂在第 3 行、行数不变）。

**M 编号口径说明**：全文 token 口径与 §7 表格内正式编号口径的差异（R9 时点值：**token 40 / 表格 39**；R14 现行为 token 56 / 表格 55，见下「R14 订正」，差 1 = 历史旧编号（拆分前的旧合称，见 §7.2.2）；R3 时点值为 38 / 37、R8 时点值为 39 / 38，保留在 §7.2.2 历史块），以及历史旧编号的定位命令，见 §7.2.2「裁定 3 计数口径」表后的口径说明；§11.1 表格行口径的现行值为 `39`（R9 加 `M-AL` 后由 `38` 更新，命令现场重跑）。

### 11.2 四行对账

| 硬约束 | 能红的用例（§7 T 编号） | 变异（§7 M 编号） | 单点活性：删这一处 ⇒ 这一条红 | 结项机器条件 |
|---|---|---|---|---|
| **① 不许「写好但不跑」** | T10 / T11 / T12 / T13 / T14 / T16 / T17 / T21 / T22 / T23 / T25 / T27 / T36 / T37 | M-A / M-B / M-C1 / M-C2 / M-D / M-E / M-W / M-AE / M-AH / M-AI / M-AJ | M-A 删 `G1-config-branch` ⇒ T10 红；M-C1 ⇒ T13 `TestRulePathRejectedBeforeCandidateCreated` 红；M-C2 ⇒ T13 `TestRulePathRejectedBeforeBudget` 红；M-B ⇒ T12 红；M-D ⇒ T14 红；M-E ⇒ T16 红；M-W ⇒ T27 / T17 `role_identities` 红；M-AE ⇒ T17 `event_schema_seven_fields` / T22 红；M-AH ⇒ T36 `controlplane_remoteJobSpec` 红；M-AI ⇒ T37 红；M-AJ ⇒ T25 `rejection_events_candidate_ids` 红 | T21 **每角色独立夹具**：正常上游放行后在该边界构造违规，「完整实现绿 + 单点变异红」逐角色成对输出；T17 按「文件 + 接收者限定函数 + 角色 ID」集合核对、**每角色恰好一次**，`admit(roleID, req)` 实参必须进真实调用并随 §3.5 的 **7 字段** `{stage, candidate_id, role_id, form_id, verdict, code, reason}` 事件落库，不得是注释或闲置常量。T36 逐个验收 4 包装入口，T37 与 §9 判据 8-B 单独给旧 worker 阻断（`min_worker_version`）结果行、不并入「其他」。Q7 已从活路径删掉死流水线第⑦步，故**不设「加第⑦步」变异**（§6 #11：空转锚点）；`ValidateCandidateConstraints` 原实现一行不改 |
| **② 不许只覆盖一种形态** | T13 / T20 / T21 / T22 / T23 / T29 / T30（逐形态另见 T10 / T12 / T14 / T16） | M-A / M-B / M-C1 / M-C2 / M-D / M-E / M-F / M-Z / M-AA | 逐形态各一处：F1 ⇒ **T13 + M-C1/M-C2**（真实支线拒绝与完整四查）、T20 的 F1 形态 + M-F（防御测试）；F2 ⇒ M-A（T10）/ M-B（T12）；F3 ⇒ M-D（T14）；F4 ⇒ M-B（T12、T22 的 F4 Run B）；F5 ⇒ M-E（T16）；过滤 / 截断可见性 ⇒ M-Z（T29）/ M-AA（T30）。各自破对应形态 Run B 的副作用计数，不是「删任一门禁都红」（G1 拒绝会让 G2/G3 到不了，Q5） | `form_id` 按**集合身份**断言（命令见 §9 判据 9 的 `form_id` 值域与摘要身份重数比对代码块：完整解析 JSONL、先验证值域，再 `diff -u` 值域集合并检查预期摘要身份及重数，exit 0 才算，值域精确匹配、不按计数）；5 形态 × Run A/B 共 **10** 份独立原始输出，Run A 副作用 > 0、Run B 同一副作用 == 0、事件带 `stage` / `code` / `form_id`。**F1 固定 L1、没有合法的「低于 L1 天花板」夹具**，不得宣称 F1 自然产生超天花板候选，**不得用 `SCOPE_NOT_ALLOWED` 代证 `LEVEL_ABOVE_CEILING`**；F1 完整四查证据按 §7.4 用 `T13 + M-C1/M-C2`，不用 F2 的零模型调用 / agent 配置支线变异；F5 门禁数 **✓✓**、不许 ✓✓✓。**「任一格未验证 ⇒ 不 ACCEPTED」**由文件存在性 + `diff` 退出码机器判定，**不许留 R8 的人工逃生口** |
| **③ 不许「未声明 ⇒ 不限制」** | T2 / T3 / T4 / T19 / T28 | M-H / M-AK / M-I / M-AB / M-AC / M-AD / M-O | M-H 把未声明改回「不限」⇒ T2 `TestUndeclaredFallsBackToL1Conservative` 红；M-AK 删「`Declared=false` 跳过 ⑦/⑧」⇒ T2 `.../scope_checked` 由 PASS 变 `--- FAIL`（未声明被 `SCOPE_NOT_ALLOWED` 误拒）；M-I 契约残缺改放行 ⇒ T3 红；M-AB ⇒ T4 `id_set_identity` 的 `unique == 11` 红；M-AC ⇒ T4 `five_field_legality` 红；M-AD ⇒ T4 `legal_facts_pass` 的 `PASS` 红；M-O ⇒ T1 / T28 的 reason 带触发数量断言红 | **T4 三合一**：§4 Q7 表 11 个 ID 精确齐备、`unique == 11`（漏 / 多 / 重复都红）、逐程序五项声明全合法、每组声明下合法 `AdmissionFacts` 断言 `PASS`；真实 Registry + `bootstrap.Programs()` 夹具放 `tests/` 验收层，**不得**在 Core 的 `controlplane/*_test.go` 新增 bootstrap 依赖。`ConservativeDefaultContract()` 的 `Declared=false` 一路回传、UI 显示「未声明（按 L1 保守）」**不许显示成 L1**；`Declared=false` 只跳过 §3.2 ⑦/⑧；④ 本就**只在 G2/G3** 执行（G1/`STAGE_BRANCH` 不执行 ④，§3.2.2 适用阶段列 / M-AL 钉住），⑤⑥ 三分阶段照常执行（§3.3.2 #2）；能力可实现性 `UNVERIFIED` 只描述未知，**不得当准入失败或已验证 / PASS**（§3.3.3）。Chrome 三态按 §9 判据 5 逐态 `test -s`、`grep -cE PASS ... || true`、文本集合与重数、③ 完整未声明标记 + 对应 badge 取证；合并硬断言仍必含 `REJECTED` / `LEVEL_ABOVE_CEILING` / `L2` / `L1`、每态必不含 `PASS`；③「未声明态」生产构造不出 ⇒ 明确标注「**路由拦截构造，不冒充真实后端**」。T19 保证「未校验 / 未声明」不渲染成通过 |
| **④ 不许判据变松** | T1 / T2 / T3 / T4 / T5 / T6 / T7 / T8 / T9 / T10 / T11 / T12 / T13 / T14 / T15 / T16 / T17 / T18 / T19 / T20 / T21 / T22 / T23 / T24 / T25 / T26 / T27 / T28 / T29 / T30 / T31 / T32 / T33 / T34 / T35 / T36 / T37 | M-A / M-B / M-C1 / M-C2 / M-D / M-E / M-F / M-G / M-H / M-I / M-J / M-K / M-L / M-M / M-N / M-O / M-P / M-Q / M-R / M-S / M-T / M-U / M-V / M-W / M-X / M-Y / M-Z / M-AA / M-AB / M-AC / M-AD / M-AE / M-AF / M-AG / M-AH / M-AI / M-AJ / M-AK / M-AL | 逐对钉住（完整表见 §7.3）：M-F→T1、M-G→T5、M-H→T2、M-I→T3、M-J→T6、M-K→T7 第二段、M-L→T8、M-M→T9、M-N→T15、M-O→T1/T28、M-P→T18、M-Q→T25、M-R/M-S→T26、M-W→T27、M-A→T10、M-B→T12/T20/T22、M-C1/M-C2→T13、M-D→T14、M-E→T16、M-X→T1（只 T1，T2 归 M-AK）、M-AK→T2（`scope_checked`）、M-AL→T2（`branch_stage_undeclared_not_incomplete`）、M-Y→T1/T18、M-Z→T29、M-AA→T30、**M-T→T31、M-U→T32、M-V→T33**（已配正式编号子用例）、M-AB/M-AC/M-AD→T4、M-AE→T17/T22、M-AF→T34、M-AG→T35、M-AH→T36、M-AI→T37、M-AJ→T25。每个变异都有可编译落点与指定 `--- FAIL` 断言 | 汇总按「**§6 汇总 第一段**」（按标题定位，不再写漂移的旧坐标）现场重跑：`19 12 7`、`grep -c` 输出 `12` / `7` / `0` / `2`，即 **19 行 / 12 强 / 7 不变 / 0 松**；变松行数由 11.1 第 9 行命令输出 `0`。**v2 的 `11 强 / 3 不变`、`9 强 / 5 不变` 与 v3 旧账 `10 强 / 9 不变` 一律作废**；§6 #5 / #19 按裁定 2 重判为变强（补结构化可见性，不删行为），第 10/11 行是如实口径修正、第 12–14 行原样保留转 P3、第 15–19 行是把既有防线补进账并钉活性。**任何一行被标「变松」即硬约束④不满足，须停下修、不得带病收口** |

**「0 变松」人工语义结论（单列，不与机器条件混写）**：逐行比较 P2 前后「拦截 / 拒绝的触发条件是否被放宽」是**人工语义判定**（§6 汇总第五段、§12.2.2 #14），**不得**写入「自动化测试通过」结论，也不由 11.1 的计数命令代替。**人工项由 R5 在 17 项清单里给结果栏**（§12.2.2 #14）；R3 只在 §6 / §11 指明归属、不填结果、不改 §12.2。

### 11.3 与 R5 全文收口的边界

**R0 ✅ 计划定位 / R1 ✅ 权威语义与声明 / R2 ✅ 接线与可观测性 / R3 ✅ 判据、用例与变异双向对账（`7446fab`）/ R4 ✅ 机械取证（`77286dc`）**；
现处 **R5 全文收口**，后续为 R6 架构师第 4 轮、R7 QA 第 4 轮。R3 的改动范围是 §6 / §7 / §11；
**主理人 R3 独立复核（`56f1bf0..7446fab`，7 个 commit）**：章节切片 `CHANGED 3`（仅 §6 / §7 / §11）
`/ IDENTICAL 13`（§0–§5 / §8 / §9 / §10 / §12–§14 / preamble 全未动）；§11.1 全组命令现场复跑与规格
「原始输出」块逐条一致（`37 / 37 / comm -23 无输出 / 19 12 7 / 0 / 7 / 9 / 10 / Run:286 /
lowercase run exit=1 / ChangeKind exit=1`）；T1–T37 与 37 个 M 编号全配对，§6 / §8–§11 / §11 的
`comm -23` 悬空引用零命中。**编号口径差异已给唯一结论**：全文 token 口径 38
与 §7 表格内正式编号 37 的差 1 是历史拆分前的旧合称，仅存于 §12.2 / §13 两处历史原文，
非现行编号、非悬空引用；口径说明与定位命令见 §7.2.2「裁定 3 计数口径」表后，§11.1 表格行口径的 `37` 不受影响。
R4 已按 §7.4 的 F1 三路证据索引更正 §9 判据 9 的 F1② 错形态代证；§9 已消费 §7.2 / §7.2.1 / §7.2.2 的
最终 T1–T37 清单（裁定 3），§8 由 R5 消费。17 项人工确认清单的当前处置与结果栏由 **R5** 在 §12.2.2 给，R3 只在此指明归属；
§12.2 P1-1、§14.3 #15 的历史错账正文与第 6 环「v3 订正（2026-12-09）」标注继续原样保留。
**R8 订正（2026-12-09）**：上段「全文 token 38 / §7 表格正式编号 37 / §11.1 表格行口径的 37 不受影响」是 **R3 时点**口径；R8 新增 `M-AK` 后现行值为 **token 39 / 表格 38**，§11.1 与 §9.0 已按 38/39 现场重跑更新。R3 时点原文与数字保留为历史。

**R9 订正（2026-12-09）**：R9 新增 `M-AL`（+T2 子用例）后现行值为 **token 40 / 表格 39**（差值仍为 1 = 历史旧合称）；§11.1 与 §9.0 已按 39/40 现场重跑更新。R8 时点值 39/38 保留在上段历史。

**R14 订正（2026-12-09）**：R14/A3 新增 `M-AM`…`M-BB` 16 条（补判据 3 的 designated 覆盖 76/92 → **92/92**）后现行值为 **token 56 / 表格 55**（差值仍为 1 = 历史旧合称，**不许拿 56 改 55**）；§11.1 与 §9.0 已按 55/56 现场重跑更新（见 §9.0「R14 现场重跑」输出：`55 / 55 / 56`）。R9 时点值 40/39 保留在上段历史。

PR **#246 仍 OPEN、不合并、不标 ACCEPTED、不进 TDD**；本节不构成施工准入通过。

---

## §12 外部评审原文

### 12.1 架构师（对抗式，2026-12-08）

> **P0-1 — §3.1/§4 Q1/§5：更换唯一持久化载体。** 把 `model.Program` 新列改为 `model.ProgramRegistry` 新 JSONB 列；
> 明确代码声明仅种子/缺失回填，DB 是运行期唯一权威；契约加 Version+hash，写入乐观锁。
> 同步修改 `programRecordFromDef`/`programDefFromRecord`/`SyncPrograms`/Repository upsert 列清单
> （`repository.go:783-791` 当前全量 upsert 不含新列，必须补，否则更新永远丢契约）。
>
> **P0-2 — §3.4/Q3/T7/T8/T12：补齐默认路径与旁路。** 生成/预筛必须同时覆盖 `optimizer.Engine` 规则路径；
> 执行前复校必须覆盖进程内回退与源码 worktree，不能只挂 worker.Execute。验收改为五种形态矩阵。
>
> **P0-3 — §3.4/Q5/§5：修正执行门禁的真实生产者与载荷模型。** LLM 远程路径实际走
> `agent.candidateJobSpec → worker.NewJobSpecWithAdapter`（`agent.go:893-895`），不是规格点名的 `RegistryJobSpecSource`；
> 源码候选明确不走 worker（`agent.go:1580-1582`）。
>
> **P0-4 — §3.1/F1：修正六项契约结构。** `VerificationContractID` 改为按 Level 映射；`RequiredPriors` 绑定 Level/ChangeType；
> `ApprovalLevel` 明确角色/审批动作；禁止边界补足非路径形式。
>
> **P1-5 — §3.4/Q4/A2：重写源码支线触发条件。** `:795` 前必须已有成功参数评价（`agent.go:782-784`）。
> **P1-6 — §3.2/§3.6：定义确定性规则**（错误优先级、集合排序、路径规范化、canonical JSON、版本与指纹）。
> **P1-7 — §4 Q4/§10 R1：收回「P3 一行接入」。**
> **P1-8 — §5：封堵通用 PUT 旁路。**
> **P1-9 — §0/§7/§9：修正数字。** `SourceType:"source"` 实测 **5** 条（`:175,176,226,270,271`），不是 4。
> **P1-10 — §5：外部插件只提供 Adapter 能力，不得再造第三份默认契约。**
>
> 最危险的一条：把契约持久化到 `model.Program` 新列 —— 后果是「代码可编译、AutoMigrate 成功、handler 单测绿，
> 但生产 Registry/启动同步/JobSpec 全部读不到」，所有程序退回 L1，源码优化被静默拒绝，而 UI 可能仍显示「已写入契约」。

### 12.2 QA（对抗式，2026-12-08）

> **总体判定**：v2 相对 v1 在「载体、五形态、JobSpec 生产者、六项结构」四条 P0 上确有实质进步，
> T7 两段式、`-count=1`、R-5 前置、R8 诚实条款都成立。但**从「判据能不能红」看，v2 仍未达到可施工**：
> P0-1（§5:428 把第⑦步挂回 N32 死流水线）与 P0-2（7 个调用点按 `(文件,函数名)` 塌缩成 4 个身份）
> 会让硬约束①/② 的核心证据直接失效；P0-3/P0-4/P0-5 是三处规格自相矛盾，照做会得到
> 「平台全瘫而测试全绿」或「红的是作用域却报天花板」；P0-6 漏掉 P7a/P7b 刚修好的跳过/去重判据。
> **建议：本轮不标 ACCEPTED，先把 P0-1~P0-8 回填规格并补 §7.2/§7.3 用例编号，再进施工。**
>
> 8 条 P0（按「不改会导出什么假绿」排序）：
> ① §5:428 死路径残留（与 §1 硬约束①、§2.3 通道 A、§3.4 七调用点、T17 全冲突）；
> ② T17 身份粒度（删 `agent.go:Run` 内两个 G1 调用，M-A 不红、T17 恒绿）；
> ③ 「超天花板候选」在 G2/配置支线不可构造（`L1 ≤ MaxLevel` 恒成立，④ 永不触发）；
> ④ §4 Q7 只给 2 个声明字段但 §3.2 ③ 要求 5 项全合法 ⇒ 10 个内置契约全 `DECLARATION_INVALID`、平台全瘫而 T4 全绿；
> ⑤ §3.3 删掉「空 Scopes ⇒ ⑥⑦ 不拒绝」子句 ⇒ 未声明把 L1/PARAMETER 全拒成 `SCOPE_NOT_ALLOWED`；
> ⑥ §6 漏列 5 个既有判据，尤其 G2 落点相对 `MarkTested`（`agent.go:580`）、`ResetConfiguration`（`engine.go:695`）未钉；
> ⑦ M-N 引用不存在的 `spec.ChangeKind`、M-O「reason 含数字」无断言落点、M-E 不先绕过 G1 就删 G3 无可观测效果；
> ⑧ §9 机械性缺口（截图无 DOM 禁用词断言、四输入无用例/命令、五形态「缺一格」靠人数、R8 留人工逃生口、
> §9-2 无期望 `=== RUN` 数且 `./tests` 全量含 `t.Skipf` 的 P6 用例、§7.3 变异未重申 `-count=1`）。
>
> **最有杀伤力的反例（D 节，v3 必须落地）**：`tests/evolution_liveness_test.go`（包外），
> 从 **`controlplane.Runner.run → execute` 里「已配置 LLM ⇒ `agent.Runner.Run` / 否则 ⇒ `optimizer.Engine.Run`」
> 那个 if/else 分叉**驱动（按函数/分支语义定位，不钉行号 —— 行号会漂，QA 发现 7；
> 实测当前 `runner.go:642` 是 `ar.Run`、`runner.go:664-674` 是 `NewEngine` + `engine.Run`）。
> 5 形态各跑**成对夹具**——
> Run A（放行契约 L5）断言副作用计数 > 0（正向对照，证明夹具真走到生产路径），
> Run B（拒绝契约）断言同一计数 == 0 且事件带 `stage`/`code`/`form_id`。
> 断言**副作用没发生**而非返回值：返回值能被恒 PASS 包装器伪造。删任一门禁 ⇒ Run B 计数破 0 ⇒ 红。
> 三种假绿一起按死：门禁写死路径 / 恒 PASS 包装器 / 只覆盖 F2+F3 漏默认 F1。
>
> 可复核命令（QA 提供，主理人已复跑 B1）：
> `awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++} END{print n,s,e}' docs/governance/p2-design.md` → `14 9 5`；
> `git grep -n "beginAttempt" -- internal/optimizer/engine.go` → 无；
> `git grep -n "ChangeKind" -- internal/worker/job.go` → 无。

#### 12.2.1 QA 的 4 条 P1（逐条原文，结项对账用）

> **P1-1 §6/§11 汇总数字**：`11 强 / 3 不变 / 0 松` 与 §6 实测 `14 行 / 9 强 / 5 不变` 不符
> （P7b 勘误 E1 第三次重犯；§0.1 自己写了「任何计数若要改必须重跑命令」）。
> **假绿**：「0 松」结论建立在没数过的数字上。处置：按 §0.1 重跑并改数（§14.3 第 15 条）。
> **v3 订正（2026-12-09）**：以上 P1-1 是 2026-12-08 v2 回填版历史记录；`11 强 / 3 不变 / 0 松`
> 与 `14 行 / 9 强 / 5 不变` 均为 **v2 错账**（P7b 勘误 E1 第三次重犯）。**v3 §6 全表 19 行实测
> `10 强 / 9 不变 / 0 松`**，完整复跑命令原文见 §6 汇总与 §11④；**§11④ 已由第 5 环重写为新数，本环不动**。
> R5 订正（2026-12-09）：R3 按裁定 2 重判 #5/#19 为变强，现行 **19 行 / 12 强 / 7 不变 / 0 松**（见 §6 汇总第一段现场复跑）；上方 `10 强 / 9 不变 / 0 松` 是 R2/R3 之间时点账、已被超越、原样保留为历史。
> **P1-2 §6 第 2/5/6/8/9 行空话**：无用例无变异却记「变强」；第 6 行无视 R4 的老 worker 缺口；
> 第 9 行把 R10 承认的「代码写 L1 线上 L3」记成变强。**假绿**：删掉实现也不会红。
> 处置：每条补用例+变异，或改记「不变/新增/待人工确认」。
> **P1-3 §9-8「17 字段」是计数型判据 + R4「已验证」过称**：等量替换可绕（加 2 假字段删 2 真字段仍是 17）；
> `git grep DisallowUnknownFields` 0 命中被当「不存在」，无「17 字段 JobSpec → 15 字段解码器」运行时测试。
> 处置：改按字段名集合身份断言，补运行时测试 + grep 的已知阳性样本。
> **v3 订正（2026-12-09）**：本条「17 字段」为 **v2 历史记录**；v3 现行口径见 §9 判据 8 与
> §14.3 #12 —— 按**字段名集合身份**断言、不按计数，历史数字「17 字段 / 15 字段解码器」原样保留为证据。
> **P1-4 §7.3 M-C 一次删两个调用点**：「只删 G2」不红。处置：拆成 M-C1/M-C2，一处一变异；
> 同理检查 M-A/M-E 的「同函数多调用点」。

#### 12.2.2 QA 的 17 项「仅人工确认」清单（**结项报告必须单列，不得混入自动化结论**）

> QA E 节原文清单。凡标「人工」的判据，**不得**写进「自动化测试通过」的结论里。
>
> | # | 位置 | 内容 | 为什么不能自动化 |
> |---|---|---|---|
> | 1 | §9-5 | Chrome 有头三张图（尤其③未声明态） | 「看到了」是人眼；③生产构造不出；色域需看真实 DOM |
> | 2 | §9-6 | POST 四输入 verdict + 含数字 reason | 无 handler 用例、无 curl 命令、无期望响应体 |
> | 3 | §9-7 | 放宽 403 / 收紧 200 | 无 HTTP 级用例点名、无命令 |
> | 4 | §9-1 | `go vet 无新增` | 无基线定义（对比哪个 commit） |
> | 5 | §9-2 | 「T1–T20 全部实跑通过」 | 无期望 `=== RUN` 数；`./tests` 含 `t.Skipf` 的 P6 用例 **〔v2 历史记录，v3 现行口径见 §9-2：T1–T28〕** |
> | 6 | §9-8 | R4「老 worker 15 字段处理方式已验证」 | 仅 grep 0 命中 + 源码推论，无已知阳性样本、无运行时解码测试 |
> | 7 | §9-9 + R8 | 五形态「缺一格即未完成」/「未验证不得写成通过」 | 「缺一格」靠人数；R8 是显式人工逃生口 ⇒ 必须写明「任一格未验证 ⇒ 不 ACCEPTED」 |
> | 8 | §3.1 / R10 | 代码与 DB 不一致的 WARN 审计 | WARN 无结构化 sink / 无断言落点，原文就是「让人发现」 |
> | 9 | R2 | 「UI 显示未校验，不显示成通过」 | T19 只测纯函数返回值，测不到真实渲染；需 DOM/截图 |
> | 10 | R3 | 「同步篡改检测不到」 | 明确的**不可检测**负面声明，原理上无法用「测试通过」证明 |
> | 11 | R4 | 「存量老 worker 不执行复校」 | 部署拓扑里有没有老 worker，仓库内无命令可查 |
> | 12 | R5 / §0.3 / 12.3 | ~~codex 未评审、额度恢复后补评~~ → **2026-12-09 已解除**：第 3 轮 Q1–Q7 唯一结论见 §12.3 | 流程/行政状态（已闭合） |
> | 13 | R6 / §4 Q6 | 计划措辞一致性、原判据与替代判据「不变松」的等价性 | 文档语义评审 |
> | 14 | §6 / §11 | 「变强/不变/变松」逐行判定与「0 松」汇总 | 语义判断；且汇总数字已被证错 |
> | 15 | §11 / §13 | 四条硬约束对账、v1→v2 逐条处置 | 人工评审记录 |
> | 16 | §7.4 | 对照变异「在 main 上应编译不过或断言失败」 | 需人工把新测试带进 main worktree 并读输出 |
> | 17 | §4 Q1 | 「可实现性检查」返回 UNVERIFIED | 10 个 Profile 全 nil ⇒ 该分支恒返回 UNVERIFIED、从不报「不合法」，是**无生产者的装饰断言** |
>
> 注：第 17 项与架构师 P1-9（nil Profile 转零值全拒）是同一处 nil 语义的两种失败形态，
> v3 必须一并处置，不能只修一半。

#### 12.2.3 R5 逐项处置与结果栏（17 项）

> 本表是对上节 12.2.2 17 项「仅人工确认」清单的 **R5 逐项处置与结果栏**。**12.2.2 原表一字不动（属历史封印）**；
> 所有订正、方向推翻说明只写在本表，**不回改原表**。凡依赖 P2 TDD 才能取证的（本环 §9 九条判据结果栏仍全
> `❌ 未取证`、P2 未施工）一律标 `❌ 未取证，转 TDD`；「机器已闭合断言」只代表**断言命令已就位**，
> 不代表已在施工后实跑通过。「人工语义结论」单列，**不得混入「自动化测试通过」**。

| # | 当前处置 | 结果栏 |
|---|---|---|
| 1 | Chrome 三图：R4 判据 5 已把三态补成机器断言（逐态 `test -s` / `grep -cE PASS ... || true` / innerText 集合与重数 / ③ 完整未声明标记 + badge）；人眼真机与色域仍属人工 | `❌ 未取证，转 TDD`（机器断言就位，真机渲染未取） |
| 2 | POST 四输入：R4 判据 6 的 A1–A4 + T34（`TestEvolutionHTTPStatusMatrix`）+ M-O/T28 补 reason 带数字断言 ⇒ 已闭合为机器断言 | `❌ 未取证，转 TDD`（断言就位，未实跑） |
| 3 | 放宽 403 / 收紧 200：R4 判据 7 的 B4a/B4b + T34 + 行版本读回 ⇒ 已闭合为机器断言 | `❌ 未取证，转 TDD` |
| 4 | `go vet 无新增`：R4 判据 1 施工前固定 BASE + 比较实际 vet 诊断身份 + 正负对照 ⇒ 「无基线定义」缺陷已消除 | `❌ 未取证，转 TDD` |
| 5 | T1–T20 实跑：R4 判据 2 按 `package + TestXxx/sub` 身份、**37 个 T 行 / 91 个 Go 身份**（§9.0，**R8 时点 91；R9 加 T2 子用例后现行为 92**）展开 ⇒ 已闭合。原表本条「T1–T28」标注是第 6 环时点；**现行 T1–T37 / 37 T 行 / 92 Go 身份（R9），原「T1–T28」与 91 保留为 R8 时点历史** | `❌ 未取证，转 TDD` |
| 6 | 老 worker 15 字段：R4 判据 8 按字段名集合身份 + 三组结构 + JSON 往返 + 4 入口；判据 8-B + T37/M-AI ⇒ 已闭合 | `❌ 未取证，转 TDD` |
| 7 | 五形态缺一格：R4 判据 9 值域先验 + 25 摘要身份及重数 + Run A/B 副作用机器判定 +「任一格未验证 ⇒ 不 ACCEPTED」，R8 人工逃生口已删 ⇒ 已全面机械化闭合 | `❌ 未取证，转 TDD` |
| 8 | WARN 审计：R2 已落 `AdminService.Audit("system",…)`、§10 R10 按 Q6 改写；但「代码写 L1、线上 L3」的**可见性削弱确认**是全文唯一明确保留的人工项 | **保留人工确认，单列**，不得混入自动化结论 |
| 9 | UI 未校验不显示成通过：T19 + 判据 5 三态 DOM/badge 机器断言 ⇒ 真实渲染取证路径已补 | `❌ 未取证，转 TDD` |
| 10 | 同步篡改检测不到：§10 R3 是**不可检测负面声明**，原理上无法用「测试通过」证明 | **人工语义结论，单列**，不得混入自动化结论；转 R6/R7 复核语义 |
| 11 | 存量老 worker：§6 #6 明写「不留人工豁免、不归本项人工确认」 | **已由 T37/判据 8-B 闭合，非人工项** |
| 12 | codex 未评审：2026-12-09 已解除 | **已解除，行政/流程状态**；R6/R7 是第 4 轮架构师/QA 复核，非 codex 评审 |
| 13 | 计划措辞一致性 / 不变松等价性：计划措辞已由 R0 勘误；「不变松等价性」与 #14 同源 | **人工语义结论，单列** |
| 14 | 「0 变松」：U4 口径——逐行人工复核 §6 全表 **19 行** ⇒ **人工结论 0 变松**；机器侧 `19 12 7 0` **仅为计数，不代替语义结论**。逐行「未放宽」理由：第 10/11 行是如实口径修正（把空话如实改记「不变」）、第 12–14 行原样保留转 P3、第 15–19 行是把既有防线补进账并新增可见性（保留过滤/截断行为、只加可查询记录） | **人工语义结论，单列**，不得混入「自动化测试通过」 |
| 15 | 四条硬约束对账：R3 已重写 §11.2 四行 + §11.1 现场复跑 ⇒ 已闭合（人工评审记录）；§13 历史原文保留并就地标注 | 已闭合（人工评审记录，非自动化） |
| 16 | 对照变异「在 main 上应编译不过或断言失败」：§7.4 仍在，§9.3/9.3.1 的守卫不替代 main worktree 对照 | **未闭合：仍需人工把新测试带进 main worktree 并读输出**；转 R6/R7 或 TDD |
| 17 | nil Profile：方向已被 codex **纠正 A** 推翻——不是「全拒死」而是「**假绿放行**」（零值 `""` ≠ `"NONE"` ⇒ 直接 `return true` ⇒ PARAMETER/CONFIG/RUNTIME 被错误放行）；R1 §4 Q1/Q7 + §3.3.3 已定「先分流 `UNVERIFIED`、不得进 `DetermineChangeType`、不得当 PASS」 | 已按纠正 A 闭合为假绿放行方向；剩余「10 内置全 nil」属 P2-fix1。**原表后原注中的「全拒」是 v2 历史、原文保留**（按本节标题定位，不写漂移行号） |

### 12.3 codex 第 3 轮（**唯一有效结论**，2026-12-09）

> **前两轮未完成（如实保留）**：2026-12-08 18:55、19:52，均为
> `ERROR: You've hit your usage limit … try again at 9:11 PM`。第二次 11 秒即退出、无任何结论。
> 问题稿：`/tmp/p2-codex-q1.md`（7 问）、`/tmp/p2-codex-q2.md`（Q1–Q7 唯一结论 + 附录 A 架构师 10 条
> + 附录 B QA 8 条 P0；233 行，对齐 885 行 / `af3c97d`）。

**本轮执行证据（数字带 base）**

| 项 | 值 | 复现命令 / 口径 |
|---|---|---|
| 时间 | 2026-12-09 00:59–01:06 CST | `date "+%Y-%m-%d %H:%M:%S %Z"` |
| 对象 | HEAD=`af3c97d97476ff4c7f86a56db2f1f56f85556336`；`main`=`98921f5d722021f5a9408f0dad6dd35dd82a4a83` | `git rev-parse HEAD` / `git rev-parse main` |
| 命令 | `HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 timeout 900 /opt/homebrew/bin/codex exec --skip-git-repo-check -C /Users/zmb/study/RSIPlateform --dangerously-bypass-approvals-and-sandbox "$(cat /tmp/p2-codex-q2.md)"` | 完整原文：显式代理 + 沙箱绕过，缺一不可 |
| 结果 | `CODEX_EXIT=0`，5m32s，输出 **7894 行**落 `/tmp/p2-codex-q2-result.txt` | 自检 `grep -ni "usage limit\|try again at"` 命中的 8 处**全是问题稿/规格引用的历史记录**，本轮无新额度报错 |
| 只读核验 | `git status --porcelain` → **空** | codex 自述「结束时工作树仍干净」，主理人独立复跑确认 |
| 模型 | `gpt-6-astra` / provider `openai` / `sandbox: danger-full-access` | 无害噪音：`failed to refresh available models`、`disable_response_storage is ignored` |

**Q1–Q7 唯一结论（逐条，证据 `file:行号`）**

1. **Q1**：P2 必须自行实现**冻结契约 + `AdmissionFacts` + 执行载荷绑定**，**P3 不前移**；
   但**原 P2-fix2 的旧 worker 阻断必须并入 P2**，不能留到 P2 ACCEPTED 之后，且**不得标记已完成**。
   执行顺序行改为 `P7b-impl → P2（含原 P2-fix2：拒绝不支持执行前复校的 worker）→ P2-fix1 → P3 → P4 → P5 → P6`。
   证据：`candidate.go:12`、`agent.go:105`、`engine.go:197`、`job.go:32`、positioning `:437`、计划 `:195`、`worker.go:225`。
2. **Q2**：架构师的分层**不是唯一正确实现**，且「G3 只重推 Kind」**不充分**。采用 **G1 支线准入 / G2 完整四查 /
   G3 完整复校并核对事实与实际载荷绑定**。G1 不查 scope/target 不违反定位要求（`:451` 把四项校验放在预筛）；
   但「SOURCE 最低 L2」**不能证明任意源码变更就是 L2**，无法确定层级的候选不得降格放行；
   「三处超天花板拒绝」**不能用作用域拒绝代证**（F1 固定 L1，没有合法的「低于 L1 天花板」夹具）。
3. **Q3**：F1 按**实际提交给 `ApplyConfiguration` 的候选键**生成 PARAM Targets（排序去重、覆盖全部写入键，
   不能只取「值与基线不同」的键），按冻结 schema 的 `Parameter.Scope` 生成 TouchedScopes；
   **任一 scope 缺失 ⇒ `INVALID`**；scope 已知但不被允许才是 `REJECTED`；`UNVERIFIED` 只留给能力可实现性状态。
   PARAM 边界精确匹配、不用路径前缀。证据：`space.go:67`、`space.go:171`、`manifest.go:242`、`engine.go:700`。
4. **Q4**：F5 = **生成前支线门禁 + 两条生成分支汇合后的完整终校（Build 之前）**，门禁数 **✓✓**、不得 ✓✓✓；
   第二个点合并预筛与执行前职责，不重复计数。事实必须覆盖**生成前快照 → 生成后 worktree 的完整变更集**
   （新增/删除/其他文件），当前单文件 `sourceDiff`（`agent.go:1528`）不足。
   「原工程受保护内容零写入 + 隔离 worktree 拒绝后清理」可接受，但容器模式 `agent.go:1852` 把 worktree 放进原
   WorkDir ⇒「整个 WorkDir 零写入」仍是假话。验收分开断言：G1 拒绝 ⇒ 不创建 worktree；终校拒绝 ⇒
   Build/RunTests/评价次数为零、副本已清理、受保护原工程未写入。coding-agent 分支不能用 `ApplyPatch==0`
   证明门禁有效（它本就不调用）。
5. **Q5**：采用**调用表达式上的稳定角色 ID**，按「文件 + 接收者限定函数 + 角色 ID」逐个核对、每角色恰好一次；
   与生产入口行为测试**互补**，不再把「恰好七个」当架构目标。角色 ID 必须进入真实门禁调用/事件。
   **「同一拒绝契约下删任一门禁都红」不成立**（G1 拒绝让 G2/G3 到不了）⇒ 逐门禁活性要**每角色独立夹具**：
   正常上游放行后在该边界构造违规，生产无法形成的状态归防御测试并在隔离 worktree 固定解除上游遮挡。
   G3 不能断言 claim HTTP 为零（claim 已完成），可断言 `executor.go:181` 的 adapter resolve 为零。
6. **Q6**：**数据库 CAS 是 P2 必做**，不能降级为进程内顺序化遗留。两个 PUT 共用一个
   「**先提交数据库、后发布内存状态**」的写服务；`program_registry` 加独立行版本，同事务内
   `UPDATE … WHERE id=? AND version=?`。HTTP：**428**（缺 `If-Match`）/ **412**（版本不匹配含 CAS 失败）/
   **409**（独立业务状态冲突）/ **403**（审批不足）。`program_handler.go:177`（先更内存）与 `:184`（后持久化）
   的顺序必须一起修；先例 `repository.go:460`。
7. **Q7**：从 P2 改动及活路径验收清单**删除死流水线第⑦步**，保留 `ValidateCandidateConstraints` 原实现不变；
   但「新增后必定恰好第八个」也不应保留，修订后调用身份数量应实测。删除的是**错误接线计划**，不是删除防御断言。
   证据：`stage_nodes_gate.go:31`、`n32_liveness_test.go:9`。

**两条「不得原样搬入 v3」的纠正（主理人已逐条 grep 复核成立）**

- **纠正 A（方向反转，最危险）**：附录 A 第 9 条「零值把五类全部判 false ⇒ 10 个程序全拒死」是**错的**。
  `hypothesis_validation.go:111/117/125` 比较的是 `ParamsModeNone`/`ConfigModeNone`/`LifecycleModeNone`，
  `capability_profile.go:59` 定义其值即 `"NONE"`。零值 `""` ≠ `"NONE"` ⇒ 不触发 `return false`，
  **直接 `return true` ⇒ PARAMETER/CONFIG/RUNTIME 被错误放行**。真实形态是**假绿**而非「全拒死」，比原判断更危险。
  nil 仍必须先分流 `UNVERIFIED`，非 nil 先校验 Profile 有效性。
- **纠正 B**：`p2-design.md:645` 的 **§12.1 仍是第一轮评审原文**（还在要求 `model.Program` → `ProgramRegistry`）
  ⇒ 不能宣称「第二轮十条原文已完整回填该节」；本轮结论依据附录 A/B、§14 与代码分别核对。
> **R5 坐标注记（2026-12-09）**：纠正 B 引用的 `:645` 行号已漂移（按章节标题定位），但**结论仍成立**——§12.1 仍是第 1 轮原始评审、未回填第二轮十条原文（第二轮 10 条原文见 §14.3 与附录 A）。

**结论原文（逐字回填，codex 本轮给出）**

> Codex 本轮判定：v2 不可施工。仅补齐架构师十条阻塞项，不足以放行；v3 必须同时落实 QA 阻塞项、§14.3 处置及本轮 Q1–Q7，并修正零值能力判定、源码完整变更集、逐门禁变异遮挡和旧 worker 绕过问题，完成正文与验收判据一致性复核后，方可进入施工；进入施工不等于 ACCEPTED。P2 可以通过冻结契约、由 G2 产生的 AdmissionFacts 及执行载荷绑定形成闭环，不需要把 P3 候选协议整体前移。P2/P3 相对顺序不变，但旧 worker 阻断属于 P2 正确性前提，原 P2-fix2 应并入 P2，执行顺序改为“P7b-impl → P2（含原 P2-fix2）→ P2-fix1 → P3 → P4 → P5 → P6”。F5 按两个实际检查点记 ✓✓，明确第二点合并预筛与执行前职责；不得把最低层级当实际层级、作用域拒绝当天花板拒绝、AST 身份存在当行为有效，或把合并检查点冒称三个独立门禁。

### 12.4 codex 第 4 轮（返工唯一执行序 Q1–Q7，2026-12-09）

**执行证据（命令原文）**：
```bash
HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 \
  timeout 900 /opt/homebrew/bin/codex exec --skip-git-repo-check \
  -C /Users/zmb/study/RSIPlateform \
  --dangerously-bypass-approvals-and-sandbox "$(cat /tmp/p2-codex-q3.md)" \
  > /tmp/p2-codex-q3-result.txt 2>&1
```
结果：`CODEX_EXIT=0`、`LINES=5539`、11m49s；问题稿 `/tmp/p2-codex-q3.md`（56 行）；输出 `/tmp/p2-codex-q3-result.txt`。**本轮只读**：结束时 `docs/p2-spec` / `ec61a1d82297905c6b7d6b18d6fd2e7cdfb9ef81` / `git status --porcelain` 为空；PR #246 在线状态核实为 OPEN。**本轮属「设计排序与规格返工裁定」，不构成施工准入通过，更不构成 P2 ACCEPTED。**

**Q1 返工唯一执行序（R0–R7，每环完成立即同步计划，不攒批）**

| 环 | 必须修改的范围与交付 | 完成判据 |
|---|---|---|
| **R0 计划定位** | 计划 §0.1 / §2 / 执行顺序；修正 P2 当前描述，插入返工任务表 | 任务全在 P2 内、TDD 前；父任务仍 🟡；第三轮两路否决如实保留；不得写成已放行 |
| **R1 权威语义与声明** | **整体重写 §4 Q1–Q7**；同步 §1、§0.1/§0.2、§3.1、§3.3.2；确定冻结契约/事实/绑定、契约版本与行版本、scope 同源规则；逐 ID 写定内置声明五项实际值及来源文件 | §4 与 §3.2 不再两套口径；11 程序 ID 精确齐备；五项值/词表/来源/校验规则完整，无「本环不改/以后补齐」；保留未声明保守语义 |
| **R2 接线与可观测性** | §3.4 / §3.5 / §3.6 / §5 / §10 对齐 R1：`(*Runner).Run`、角色实参、事件 `role_id`/`form_id`、四包装入口、载荷绑定、DB CAS、旧 worker 阻断；定义独立拒绝观测；解决静默过滤与结构化事件冲突 | 每个职责都有生产者、消费者、真实挂点和事件字段；契约 `Version` 不参与 CAS；拒绝数量不由预算恒等式反解；旧 worker 不留人工豁免 |
| **R3 测试/变异对账** | §6 / §7 / §11：修判定编号和 M-N；六条「变强」逐条绑定具体 T/子用例与 M；给 M-T/M-U/M-V 配编号；补强 T4、T25；修 F1/F2 用例错配；把 API、CAS、包装入口、旧 worker 验收纳入统一测试索引 | 每个变强主张都有「完整实现绿／单点变异红」计划；每个变异有可编译落点和指定失败断言；无未编号行为用例、无错形态代证 |
| **R4 机械取证** | 重写 §9 判据 1/2/5/6/8/9；同时修共享的退出码、日志生成和变异执行目录问题；同步 §11 引用命令 | 最终取证程序对已知坏样本失败、对好样本通过；缺文件、空输出、漏测、skip、错测试、额外/重复身份均不能放行；依赖 P2 实现的验收仍标「❌ 未取证」 |
| **R5 全文收口** | 重写 §8；核对 §0 / §10 / §11 / §12–§14 的当前说明和历史标注；修标题、阶段口吻、坐标、统计；给 17 项人工清单逐项列当前处置及结果栏 | §8 覆盖全部测试与新增编号；仓储按「原列集合＋契约列＋行版本列」核对；无悬空引用和「以后补」；「0 变松」单列人工语义结论；历史原文不冒充现状 |
| **R6 架构师第 4 轮** | 对 R5 冻结的规格正文复核 | 明确判「可施工」，所有阻塞项有逐项处置；否决则回到所属环返工 |
| **R7 QA 第 4 轮** | 对同一最终规格正文复核判据、夹具、变异和命令 | 明确判「可施工」，且架构师结论覆盖同一最终正文；两路结果回填后才开放 P2 TDD |

**四条实施裁定**：
1. **不通过缩减必填项解决声明问题**：保留五项合法性要求、补齐真实声明；T4 同时验证 ID 身份、声明合法性、合法候选能通过准入；不能把能力可实现性 `UNVERIFIED` 当准入失败，也不能当已验证。
2. **保留过滤/截断行为，补结构化可见性**：§5 要求记录事件（`:661`/`:869`）、§6 却写「未新增结构化拒绝」（`:916`），必须统一；不能为维持「19 行／10 强／9 不变」旧统计删掉可见性要求 ⇒ 最终分类**重新评审、重新计数**。
3. **不把 28 锁成返工后的测试数量**：当前 T1–T28 必须全部覆盖；给未编号行为补编号后 §8/§9 必须消费最终清单；T 编号、Go 测试身份、子用例、前端用例是不同计数单位。
4. **SkipRecord 独立观测对账**：夹具中独立观测实际门禁拒绝的候选身份，再与 `SkipStageAdmission` 记录逐项比对；禁止用 `MaxExperiments−执行数−其他 skip` 反算「被拒数」；删除 SkipRecord 写入必须直接破坏该对账。

**R4 具体完成口径**：判据 1 施工前固定 BASE、验收时分别记录 BASE/AFTER，不得在验收现场把 HEAD 当 BASE；`tee` 管道须保存上游退出码（build 失败但 tee 成功必须失败）；vet 的「无新增」比较实际诊断身份，不能只检查两份空文件相等。判据 2 以最终清单的 **package＋test/subtest 身份**生成执行命令和日志，检查 run/pass/skip/进程退出码，缺测试/正则未匹配/漏一个用例必须失败，前端单列。判据 5 每态文件存在且非空、逐态检查，③ 检查完整未声明标记及对应 badge，空 dump 必须失败。判据 6/7 从成功 GET 保存旧 ETag 再成功更新制造 stale，分别构造 428 / 412 / 独立业务冲突 409 / 真实放宽且权限不足 403，不得用空变量、收紧请求或版本冲突代证。判据 8 用字段身份提取保留换行，验证旧字段/新结构/JSON 往返及四入口真实传递；删旧字段、漏新事实、同 Kind 改载荷必须失败；旧 worker claim 拒绝单列。判据 9 完整解析证据记录，先验证值域再对预期证据身份及重数比对，禁止先裁掉 F6 再去重；区分「每格验收摘要」与可合法多次出现的原始事件；缺格/额外格/重复摘要均失败。**另须连带修**：判据 3 命令创建 worktree 后没有在命令中切入它；判据 4 及其他 `tee` 管道必须保存实际被测进程退出码（`false | cat; echo PIPELINE_EXIT=$?` 实测 `PIPELINE_EXIT=0`）。

**Q2 前置链**：唯一前置链就是 `R0 → R1 → R2 → R3 → R4 → R5 → R6 → R7`。两条特别定论：**§4 重写是 §9 取证修复的前置**（§9 验的是契约、事实、载荷、入口和声明身份，须先由权威章节唯一确定）；**11 个程序的身份口径必须先于 T4 断言**（否则把「10」改成「11」仍可能保留漏一个、重复一个或只查 `Declared` 的假绿）。M6 现场扫描命中 `193 P2 / 194 P2-fix1 / 195 P2-fix2 / 196 P3 / 197 P4 / 198 P5 / 199 P6`，逐项判定：P2 是当前阻塞点，先完成规格返工；P2-fix2 是 P2 正确性前提，必须留在 P2 内；P2-fix1 的能力 Profile 完整性不是准入门禁成立的前提（P2 须诚实显示 UNVERIFIED），仍在 P2 后、P3 前；P3–P6 均为下游依赖，不因本轮返工改变。这不是把「可并行」当跳过理由，而是保留已确定的下游依赖顺序。

**Q3 全章节比对遗漏清单**：用 `git show 281abc8:docs/governance/p2-design.md` 对当前版本做按字节的 `## §N` / `### N.N` 两级切片比对（完整逐节表见 `/tmp/p2-codex-q3-result.txt:5209-5326`）。**除已知的 §4 / §8 / §3.1 / §3.5 / §3.6 外，额外必须修订的 IDENTICAL 节是 §0.1、§0.2**；§1 亦须修订（「P2 只带层级/作用域两项」与闭环冲突、三处职责不能误写成所有形态都有三个独立点）。**§12.1 / §12.3 / §14.2 是历史评审或历史根因材料，保留原文不整体重写**；§2 及 §2.1–§2.5 是实现前现状记录，不因字节未变就改成未来实现状态。`IDENTICAL` 不自动等于「应重写」，`CHANGED` 也不自动等于「已合格」。另定位到**已改过但仍冲突**的内容：`:130`「P2 只要求候选能带上层级/作用域两项」、`:1015` T10 是 G1（F2）零模型调用、`:1018` T13 才是 F1 两个门禁、`:1400` F1 的「完整四查」却配了 F2 的 `T10 + M-B`、`:1499` 仍写「§3.2 五条规则」、`:1916` 仍写两路复核「尚未开始／仍成立」。

> **R5 订正（2026-12-09）**：Q3 指出的「§0.1/§0.2 仍需修订」已由 R1（`6fbc940`）闭合（§0.1 N3 已是「11 个程序 / 10 个 Adapter 实例」+ N3 补注，§0.2 已补 5 行术语 + 2 段 ⚠️；N1=10/N2=10/N3=11·9/N4=5/N5=15/N7=10/N12=7/N13=15 现场重跑一致）；§1 亦已由 R1 修订。Q3 原文保留为历史。

**Q4 五项声明字面量的唯一落点**：沿用已有声明所有权，**每个程序只有一个字面量落点**；不能把两个领域程序硬塞进一个 Core 文件，也不能因为 bootstrap 豁免就把领域声明迁到 bootstrap。

| 对象 | 唯一落点 |
|---|---|
| 语言 demo 的程序声明及五项值 | `internal/controlplane/programs.go` 的 `builtinPrograms()` |
| StarRocks 五项值 | `internal/adapter/starrocks/programs.go` 的 `DefaultProgram()` |
| Pulsar 五项值 | `internal/adapter/pulsar/programs.go` 的 `DefaultProgram()` |
| 两个领域声明的唯一汇总接线 | `internal/adapter/bootstrap/programs.go` 的 `Programs()`（继续调用两个 `DefaultProgram()`） |

分工固定：**Core `EvolutionContract`** 只放中性类型、合法性校验、规范化、深拷贝、指纹和准入算法，不认识产品 ID；**领域 Adapter** 生产自己程序的实际声明值；**bootstrap** 汇总接线；**controlplane** 通过中性 `ProgramDecl` 搬运、持久化和消费，不分产品写 switch。**T4 也须遵守该边界**：真实 Registry＋bootstrap 的集成夹具放 `tests/` 验收层，不得在 Core 的 `controlplane/*_test.go` 里新增 bootstrap 依赖；Core 本地测试只使用中性注入数据。现场复跑 `program_ids` 共 **11 / unique 11**、`adapter_instances` **10** ⇒ 必须区分 **11 个程序、10 个 Adapter 实例**，不能全文机械把「10」替换成「11」；P2-fix1 的 Adapter 数量保持原口径，其「所有内置程序均 VERIFIED」的验收范围应覆盖这组程序身份。

**Q5 相对顺序不变**：唯一顺序仍是 `P7b-impl → P2〔R0–R7 规格返工与复核 → TDD → 验收；含原 P2-fix2〕→ P2-fix1 → P3 → P4 → P5 → P6`。理由：P2 的冻结契约 / G2 事实 / 载荷绑定可独立形成最小闭环，此次失败源于规格内部未统一，不是必须引入整个 P3；P2-fix1 解决「能力可实现性是否已验证」，P2 须正确展示未知状态，但无需靠填完 Profile 才能实现准入门禁；旧 worker 绕过意味着门禁没有执行，是 P2 正确性前提，不能拆出后补。本轮只细化 P2 内部顺序，不改变上述相对关系。

**Q6 不再增加一次强制 codex 评审**：架构师第 4 轮＋QA 第 4 轮对**同一最终规格正文**都判「可施工」即可进入 TDD。本轮 codex 结论属于**设计排序与规格返工裁定**，不构成施工准入通过，更不构成 P2 ACCEPTED。第三轮已失败，下一轮自然是第四轮；R6 或 R7 要求修改正文时，必须把修改回送受影响的评审，确保两个「可施工」结论覆盖最终正文，**不能把不同版本的通过拼起来**。

**Q7 返工任务表**：已按依赖顺序写入 `docs/development/global-development-plan.md` §2（P2 之后、P2-fix1 之前）与 §0.1 看板，共 8 行 `P2-R0` … `P2-R7`，状态列一律 `✅/⬜`、无「堆在计划末尾」。`P2 TDD` 是明确的施工入口名称，不声称计划已有该编号；原 `P2-fix2` 只保留为 P2 范围说明，不恢复为独立排队任务。

**必须单列「回改已有成果」的清单**（本项目经验：这类清单往往比新功能清单更关键）：
- **已完成规格的回改**：R1–R5 全部属于此类，尤其 §4、§8、§6/§7/§9/§11 和状态历史说明，**不能再标为「不碰已定稿章节」**。
- **之后 TDD 必须回改的已有代码**：`ProgramDecl`、各现有程序声明、`programDefsFromDecls`、Registry 转换/写服务、Repository 更新路径、Runner/Engine 构造与执行入口、JobSpec 四包装入口、worker 分配与执行。
- **必须保护并补回归的已有行为**：memo、预算、SkipRecord、dirty rollback、候选补足/截断；保留行为 ≠ 继续静默。
- **必须回改的既有前端路径**：程序详情、API 类型与调用、未声明/未校验展示。规格返工本身不修改这些代码，但施工清单必须点名。

**本轮证据边界**：`git grep -n ChangeKind -- internal/worker/job.go` → 无输出 exit 1；`git grep -nE '^func \(r \*Runner\) (run|Run)\(' -- internal/agent/agent.go` → 仅 `agent.go:286` 的 `Run`；`git grep -hE '^func Test[A-Z]' -- '*_test.go' | wc -l` → **3200**（静态全仓测试声明行数，**不是本轮实际执行的 `=== RUN` 数**）；`bash -c 'false | cat; echo PIPELINE_EXIT=$?'` → `PIPELINE_EXIT=0`。旧 form_id 管道对正常样本、`F1…F5＋F6＋F1重复`、每格重复三次均提取出同一组 `F1…F5`，证明它不能支撑「精确身份与重复检查」。

**结论原文（逐字回填，codex 本轮给出）**

> 给唯一结论：按计划定位→权威语义与声明→接线与可观测性→测试变异→机械取证→全文收口→架构师第四轮→QA第四轮返工。最危险的是声明残缺导致全拒，而 T4 仅验 Declared 仍全绿。两路均判可施工才进 TDD；P3 不前移，旧 worker 阻断留在 P2，#246 保持 OPEN。

---

## §13 v1→v2 返工记录（逐条处置）

| 编号 | v1 的问题 | v2 处置 | 验收依据 |
|---|---|---|---|
| **R-1**（P0） | 契约落在 `model.Program`（表 `programs`），而注册表是 `model.ProgramRegistry`（表 `program_registry`，`program_registry.go:5-17` 明写两者不复用同一张表）⇒ 写进去、运行期读不到 | §3.1 改载体 + 权威顺序（DB 唯一权威、代码仅回填、不一致 WARN）+ `DoUpdates` **现状 15 列 → 目标 16 列**（加 `evolution_contract`；两处口径统一，QA 恢复后增量复核发现 4） | T7/T9 + M-K/M-M |
| **R-2**（P0） | 门禁只挂 agent + worker，默认部署（无模型走 `optimizer.Engine`，`runner.go:643-674`）与进程内（`agent.go:861-870`）、源码（`agent.go:1580-1582`）全部绕过 | §3.4 五形态矩阵、7 个调用点；新增 T13/T16/T20 | §9 第 9 条 + M-C/M-E |
| **R-3**（P0） | 执行门禁点名的 JobSpec 生产者（`job_spec_source.go:216`）不是 LLM 路径实际用的（`agent.go:894`） | §4 Q5 点名三个生产者全部填；§5 清单同步 | T14/T15 + §9 第 8 条。**v3 订正（2026-12-09）**：本行「三个生产者」为 **v2 历史记录**；v3 按 §14.3 #12 改为唯一基础构造 `worker.NewJobSpec`（`internal/worker/job.go:121`）+ **4 个包装入口** + 字段**集合身份断言**（不按计数），历史原文保留为证据 |
| **R-4**（P0） | 六项结构缺项：验证契约单值、先验不绑层级、禁止边界只有路径/参数 | §3.1 改 `VerificationByLevel` / `PriorRequirement` / `ForbiddenTarget{Kind,Value}` | T1/T3 |
| **R-5**（P1） | 源码支线触发条件写错（漏 `len(evals)>0` 前置，`agent.go:782-784`） | §2.4 F5 + T11 显式造前置 | M-A / T11 |
| **R-6**（P1） | reason/指纹无确定性规则 | §3.2 规则 1–5 + T18 | M-P |
| **R-7**（P1） | 承诺「P3 一行接入」 | §4 Q4 列 5 项 P3 必改，只承诺签名不变 | — |
| **R-8**（P1） | 通用 `PUT /programs/:id` 会清零契约 | §3.1 + §10 R7 + T8 | M-L |
| **R-9**（P1） | N4 数字错（4 vs 5），且命令模式太窄 | §0 N4 改 5 并注明 `[[:space:]]+` 的必要性 | 重跑 N4 |
| **R-10**（P1） | 外部插件边界未写清 | §3.1 末段：插件只有 Adapter Manifest，不造第三份默认 | — |
| **自查-11** | `SaveRegistryProgram` 的 `DoUpdates` **现状手写 15 列（N13）/ 目标 16 列**，漏加新列会「插入成功、更新丢失」 | T7 改两段式（先插后更新再读回），M-K 只打第二段；验收按**列名集合身份**断言（不按计数，防等量替换） | T7 + M-K |

> **R5 表外加注（2026-12-09，不改处置列原文）**：本表 R-1 / 自查-11 的「现状 15 列 → 目标 16 列」口径里，**16 列不是合法目标**——它是 §0.1 N13 漏 `tail -n +2` 把 `Columns` 里的 `"id"` 也数进去的错值；现行目标＝「原 15 列集合 ＋ `evolution_contract` 契约列 ＋ 独立行版本列，按列名集合身份断言、不按计数（防等量替换）」，不写任何未复跑计数。处置列原文保留为历史。

---

## §14 v2 不可施工判定（三方独立会合，2026-12-08）

> 本节是**结论记录**，不是施工依据。v3 必须先把本节 14.3 的处置逐条落进正文。
> 14.2 的 7 个决策点已于 2026-12-09 拿到 codex 唯一结论（§12.3，该前置**已解除**）；
> 但 v3 正文仍须完成「正文 ↔ 验收判据」一致性复核后才算可施工。

### 14.1 三方结论与复跑口径

| 方 | 结论 | 独立证据 |
|---|---|---|
| 架构师第 2 轮 | **不可施工**：10 条阻塞项（4 P0 + 6 P1） | §12.1；主理人逐条 grep 复核全部成立 |
| QA（对抗式） | **不可施工**：8 P0 + 4 P1 + 17 条仅人工确认项 | §12.2；主理人复跑 B1 命令得 `14 9 5` |
| 主理人自查 | 另抓 2 条（F1 空集合假绿、JobSpec「三生产者」口径），均被架构师/QA 反向证实 | §14.3 第 11、12 条 |

口径复跑（**数字带完整命令**，照 §0.1 纪律）：

```bash
# 判据表实测 14 行 = 9 强 / 5 不变；§11 原文写「11 强 / 3 不变」是错的（P7b 勘误 E1 第三次重犯）
awk '/^## §6 /{on=1;next} /^## §7 /{on=0} on && /^\| [0-9]+ \|/{n++; if($0~/变强/)s++; else if($0~/不变/)e++} END{print n,s,e}' docs/governance/p2-design.md
# → 14 9 5

git grep -n "beginAttempt"  -- internal/optimizer/engine.go   # 无输出：F1 没有预算对象
git grep -n "ChangeKind"    -- internal/worker/job.go          # 无输出：M-N 是幽灵字段
grep -cE 'SourceType:[[:space:]]+"source"' internal/controlplane/programs.go   # 5（不是 v1 的 4）
awk '/^type JobSpec struct/,/^}/' internal/worker/job.go | grep -cE "^\t[A-Z][A-Za-z]*"   # 15
```

> **v3 订正（2026-12-09）**：上方代码块注释「判据表实测 14 行 = 9 强 / 5 不变；§11 原文写『11 强 / 3 不变』」
> 是 2026-12-08 v2 回填版**历史记录**，其中 `14 行 = 9 强 / 5 不变` 与 `11 强 / 3 不变` 均为 **v2 错账**
> （P7b 勘误 E1 第三次重犯）。**v3 §6 全表 19 行实测 `10 强 / 9 不变 / 0 松`**，
> 完整复跑命令原文见 §6 汇总与 §11④（§11④ 已由第 5 环重写为新数，本环不动）；历史数字原样保留为证据。
> R5 订正（2026-12-09）：R3 按裁定 2 重判 #5/#19 为变强，现行 **19 行 / 12 强 / 7 不变 / 0 松**（§6 汇总第一段现场复跑），本块 `10 强 / 9 不变` 是 R3 前时点账、原样保留为历史。

### 14.2 根因：这不是「规格没写细」，是 P2/P3 边界未定

三方独立指向同一处：

- `AdmissionRequest{Contract,Kind,Level,TouchedScopes,Targets}`（§3.2）需要**候选携带层级/作用域/目标对象**；
- 但今天候选是裸 `map[string]interface{}`（`search.go:64`、`candidate.go:12-16`），
  这些字段**正是 P3「候选协议骨架」的产物**（`global-development-plan.md:196`：绑定层级+作用域+目标 Object 集合+冻结契约版本+Hash）；
- positioning §10.5（:434-444）也白纸黑字要求 `CandidateChange` 绑定「目标层级（L1–L5）、作用域」，
  §10.6（:446-455）要求预筛「层级/作用域/变更类型/禁止边界四项都要校验」。

⇒ **P2 的门禁在校验一组当前流水线上尚不存在的数据**。由此派生出 QA 的三处自相矛盾：

1. **P0-3 天花板判据不可构造**：G2 见到的全是 L1 配置候选，`L1` 是 `EvolutionLevel` 值域下界（§3.1:148），
   而 §4 Q7 给 10 个内置声明的 `MaxLevel` 是 L1/L2 ⇒ `Level ≤ MaxLevel` **恒成立**，判定 ④ 永不触发。
   唯一真实天花板拒绝发生在 G1 源码支线（SOURCE 最低 L2 vs L1 契约）。
   v2 把 M-B 换成「`TouchedScopes` 由 schema 派生的作用域拒」却没改 §1 目标 5 / §9-9 / §11 硬约束② 的**验收文案**
   ⇒ 变异红的是 `SCOPE_NOT_ALLOWED`，结项宣称「天花板在预筛处被拒」，**证据与结论不是同一个物**。
2. **P0-4 平台全瘫而测试全绿**：§3.2 规则 4 要求 `Declared` 时 5 项契约全部合法（MaxLevel/AllowedChangeTypes/
   Scopes/VerificationByLevel/ApprovalLevel），但 §4 Q7 的声明表**只有 MaxLevel + 允许类型两列** ⇒
   按规格施工的 10 个内置契约全部 `DECLARATION_INVALID`、拒绝一切候选，而 T4 只查 `Declared=true` ⇒ 单测全绿。
3. **P0-5 未声明语义回归**：v1 §3.3 有「`Scopes`/`ForbiddenTargets` 为空 ⇒ ⑥⑦ 不拒绝」，v2 删了；
   而 `ConservativeDefaultContract()` 的 `Scopes` 是空 ⇒ 未声明 + 非空 `TouchedScopes` 会把
   L1/PARAMETER 全判 `SCOPE_NOT_ALLOWED`，与 T2/M-H/硬约束③ 直接冲突。

配套第二处口径缺口：`ParameterSchema.Scope` 词表是 `runtime/env/jvm/build/dynamic`（`manifest.go:242`），
§3.1:188 却写契约 `Scopes`「作用域名由程序声明，P2 不预设词表」⇒ **两套 scope 词表不同源、无映射**，
`TouchedScopes ⊆ Scopes` 在规格里无法复现，§0.2 只给「两套 L」做了消歧、没给 scope 做。

### 14.3 v3 必须落地的处置清单（按「不改会导出什么假绿」排序）

| # | 处置 | 来源 |
|---|---|---|
| 1 | **删 §5:428** 把第 ⑦ 步加回 `ValidateCandidateConstraints`（N32 死流水线），同步改 §6 第 10/11/12 行与 T17 清单。否则造第三例「门禁写好但生产不跑」 | QA P0-1 / 架构师 P1-6 |
| 2 | **T17 身份加第三分量**：7 个调用点按 `(文件,函数名)` 去重只剩 4 个身份（`agent.go:Run` 挤 3 个、`Engine.Run` 挤 2 个）⇒ 改为 `(文件,函数名,分支锚点/角色 ID)`，同函数内逐个别名钉住 | QA P0-2 / 架构师 P1-5 |
| 3 | **补 `AdmissionFacts` 注入链**：任务创建时从 `ProgramRegistry` 取带 Version/Hash 的冻结副本，显式注入 `agent.Runner`（`agent.go:105`）与 `optimizer.Engine`（`engine.go:197`）——两者今天都无契约入参；G1 只做支线 Kind/Level、G2 做完整四查、JobSpec 携带冻结事实及哈希、不再从 `Configuration` 猜 Kind | 架构师 P0-1 |
| 4 | **重写 F5 源码 G3**：`CreateSourceWorktree`（`agent.go:1459`）在 `ApplyPatch`（`:1549`）之前就已建 worktree 并复制测试资产，coding-agent 分支（`:1506`）根本不调 ApplyPatch ⇒ 「零文件写入」是假话。改为「原工程零写入 + 隔离 worktree 拒绝后清理」+ 生成 diff 后终校；F5 门禁数 ✓✓（非 ✓✓✓） | 架构师 P0-2 / QA M-E |
| 5 | **补四种 `TargetKind` 确定性匹配规则**：v2 只定义了 PATH 的 `path.Clean`/前缀匹配，PARAM/MODULE/TOPOLOGY 的相等/空值/非法值规则全缺 ⇒ 判定 ⑦ 对三种 Kind 不可实现 | 架构师 P0-3 |
| 6 | **Version 乐观锁落真实列 + 条件 UPDATE**：`SaveRegistryProgram`（`repository.go:783-791`）是无条件 upsert，Version 放 JSONB 里挡不住并发覆盖；新增行版本列 + `UPDATE … WHERE version=?` + ETag/If-Match（428/412/409），先例 `repository.go:457-471` | 架构师 P0-4 |
| 7 | **§4 Q7 补全 5 项声明字面量**（或收敛规则 4 的必填项），保证 10 个内置契约能走到判定 ④；**恢复「`Declared=false` 时跳过 ⑥⑦」** | QA P0-4 / P0-5 |
| 8 | **§6 补 5 个漏列判据**：去重 memo（`agent.go:577-580` `IsTested`/`MarkTested`）、skip 记录与 `MaxExperiments` 恒等式、预算、dirty rollback（`engine.go:695` `ResetConfiguration`）、`enforceCandidateCount`。钉死 G2 落在 `IsTested` 之后 / `MarkTested` 之前 / `beginAttempt` 之前；被拒候选必须写 `SkipRecord`（新增 `SkipStageAdmission`），否则全批被拒会误报 `NoMeasurementError`「这批提案都测过了」 | QA P0-6 |
| 9 | **修 3 条空转变异**：M-N 引用不存在的 `spec.ChangeKind`、M-O「reason 含数字」在 §7.2 无断言落点（v2 还删了 v1 唯一的带数字文案示例）、M-E 不先绕过 G1 就删 G3 无可观测效果 ⇒ **v2 原文「改为『`ApplyPatch` 调用次数为 0』」已被 codex Q4 推翻**；v3 现行口径见 §7.3 M-E：先在隔离 `git worktree` 固定解除上游 G1 遮挡，再**单独删** `G3-source-final` 的拒绝效果，断言 **Build / RunTests / 评价次数为零**，**不许用 `ApplyPatch==0` 当证据**（coding-agent 分支本就不调 `ApplyPatch`）**〔v3 订正（2026-12-09）：本条因与 §3.4 / §7.3 M-E 定稿正文直接矛盾，留着会误导施工，故改写措辞而非仅加注；v2 原文口径保留于本句引文中作为证据〕** | QA P0-7 |
| 10 | **§9 机械性补齐**：截图每态 `innerText` dump + 硬断言必含 `REJECTED`/`LEVEL_ABOVE_CEILING`/`L2`/`L1`、必不含 `PASS`（照 P7b 阶段报告 §4.5）；③「未声明态」生产构造不出，须明确标注「路由拦截构造，不冒充真实后端」；给 §9-6/7 补 `evolution_handler_test.go` 表驱动或可复制 curl + 期望体；五形态按 `form_id` **集合身份**断言并写明「任一格未验证 ⇒ 不 ACCEPTED」；每条测试给期望 `=== RUN` 数、`./tests` 全量含 `t.Skipf` 的 P6 用例须说明不纳入本批；变异统一 `-count=1` + `git worktree --detach` | QA P0-8 / C 节 |
| 11 | **F1 空集合假绿**：`Propose` 返回裸参数 map，若 `TouchedScopes`/`Targets` 留空会让判定 ⑥⑦ 恒 PASS ⇒ 按 **codex Q3 已定口径**：Targets 取实际提交给 `ApplyConfiguration` 的**全部写入键**（排序去重、不只取与基线不同的键）、TouchedScopes 取冻结 schema 的 `Parameter.Scope` 并集（`space.go:67`/`:171`）；**任一 scope 缺失 ⇒ `INVALID`**，`REJECTED` 只用于「scope 已知但不被允许」，`UNVERIFIED` 不得用来放过缺失事实 | 主理人自查 + codex Q3 |
| 12 | **JobSpec 口径**：唯一基础构造函数是 `worker.NewJobSpec`（`job.go:121`），包装入口 4 个（多 `runner.go:814 remoteJobSpec`），不是「三个生产者」；字段数 15→ 按实际字段集合身份断言（不按计数，防等量替换） | 主理人自查 / 架构师 P1-7。**v3 订正（2026-12-09）**：本条「不是三个生产者」是 **v3 纠正式表述（该条即 §14.3 #12 现行口径锚点）**，非 v2 残留、已由第 1–5 环在 §5 / §9 判据 8 落地；v2 历史误述见 §13 R-3 |
| 13 | **修正 Q1/Q2 能力自检**：Q1 说「两套 L 不映射」却用 `MaxLevel≥L2 ⇒ Source=WRITABLE` 直接映射；`DetermineChangeType` 收值类型 `CapabilityProfile`，10 个内置全 nil ⇒ 转零值把所有类型判 false、把 10 个程序全拒死，必须在调用前分流 UNVERIFIED；`ValidateCandidateConstraints` 第⑦步从活路径删除（同第 1 条） | 架构师 P1-9 |
| 14 | **补 map↔struct 转换 + WARN 落点**：DB 用 `map[string]interface{}` jsonb、运行期用 `adapter.EvolutionContract` 是有意分层，但 JSONB number 反序列化成 float64 会让 Version/Hash 分叉 ⇒ 两个转换函数 + 往返/精度测试；`SyncPrograms` 真实在 `program_handler.go:663`（非 `programs.go`），WARN 用 `AdminService.Audit("system",…)` 或等价明确实现 | 架构师 P1-8 |
| 15 | **§11 汇总数字改 9 强 / 5 不变**，并逐行清理「无用例无变异却记变强」的空话（§6 第 2/5/6/8/9 行）、把 R10 承认的「代码写 L1 线上 L3」从「变强」改记「变强 + 一处有意的可见性削弱，须人工确认」 | QA P1-1 / P1-2 |

> **v3 订正（2026-12-09）**：上表第 15 条是 2026-12-08 v2 回填版的历史处置，
> 其中「§11 汇总数字改 `9 强 / 5 不变`」**已被 v3 §6 / §11 重写超越**，一律以
> **`19 行 / 10 强 / 9 不变 / 0 松`** 为准（复跑命令原文见 §6 汇总与 §11④）；本表历史数字原样保留为证据。
> R5 订正（2026-12-09）：R3 按裁定 2 重判 #5/#19 为变强，现行 **19 行 / 12 强 / 7 不变 / 0 松**（§6 汇总第一段现场复跑）；上方 `10 强 / 9 不变` 是 R3 前时点账、原样保留为历史。

### 14.4 codex 结论到位后的状态（2026-12-09 重写本节）

原「7 个决策点未经 codex 唯一结论 ⇒ 现在不写 v3」的理由**已解除**：§12.3 已拿到 Q1–Q7 唯一结论，
且 codex 明确「P2 可自造 `AdmissionFacts` 闭环、不需要前移整个 P3」。但**结论本身仍判 v2 不可施工**，
因此本节从「不许写 v3」改成「**v3 可以开工，但开工 ≠ 放行**」：

1. 14.2 的判定模型级三处自相矛盾（天花板判据不可构造、10 个内置契约全 INVALID 而 T4 全绿、
   未声明态空 Scopes 把 L1/PARAMETER 全拒）**未修**；改文案不能让「天花板判据不可构造」变可构造。
   v3 必须**整体重写** §3.4 / §5 / §6 / §7 / §9，**不得复制旧正文**（状态行封印仍有效）。
   **v3 订正（2026-12-09）**：本条要求**已完成**（第 1–5 环共 15 个规格 commit，base `8601f41`，
   重写 §3.2 / §3.3 / §3.4 / §5 / §6 / §7 / §9 / §11）；原文作为 2026-12-08 判定记录保留、不删。
2. AGENTS.md 硬约束①（不许「写好但不跑」）与④（不许判据变松）在 v2 都**未满足**（§11 已如实标注）。
   codex 本轮额外点名「逐门禁变异遮挡」：G1 拒绝会让 G2/G3 不可达 ⇒ 必须**每角色独立夹具**，
   否则又会产出一批全绿的假证据。
3. codex 结论原文要求 v3 **同时**落实 QA 阻塞项、§14.3 十五条、Q1–Q7，并修正
   零值能力判定（纠正 A）、源码完整变更集、逐门禁变异遮挡、旧 worker 绕过，
   完成「正文 ↔ 验收判据」一致性复核后才可进入施工；**进入施工不等于 ACCEPTED**。

**判定（不变）**：⛔ v2 不可施工、不标 ACCEPTED、**不合并 #246**、不进入 TDD 施工。
**判定（新增）**：v3 **可以开工**，条件是按 §14.3 十五条 + §12.3 Q1–Q7 整体重写正文；
写完须经**架构师第 3 轮 + QA 复核**，两轮都判「可施工」后才进 TDD。
**R5 订正（2026-12-09）**：第 3 轮已判**不可施工**（§0.3 第 13/14 行）⇒ 已转入 R0–R7 返工，现待 **R6 架构师第 4 轮 / R7 QA 第 4 轮**对同一最终正文复核。
**执行顺序已按 codex Q1 重排**（§14.6）：原 P2-fix2 并入 P2，`P2-fix1` 仍可后置。

### 14.5 结论回填后的增量一致性复核（QA 恢复后，2026-12-08）

> QA 在会话恢复后又做了一轮**只读**复核，对象是「把两轮评审结论回填进规格」这个动作本身。
> 它读到的是 **711 行中间态**（主理人写 §14 时的快照）；主理人实际已推进到 **803 行 / `870739c`**，
> 之后又按本轮发现补到 870+ 行。**这是本项目第二次「视图过期」**，按 AGENTS.md 纪律逐条分辨、不整包采信。

| # | QA 发现 | 分辨 | 处置 |
|---|---|---|---|
| 1 | §14 是悬空引用（4 处） | **视图过期**：§14 实际在 :769，14.1/14.2/14.3/14.4 齐全；§11④ 引用的 `§14.1` 确有 B1 复跑命令 | 不改，锚点已有效 |
| 2 | **§11 只改 ④，①②③ 仍虚绿** | **成立，本轮最危险**：「部分回填比不回填更危险」——读者会以为整表已复核过 | 已修：§11 加否决前言，①②③ 逐行标「不成立」+ 证据，表头注明「不得作为验收依据」 |
| 3 | §12.2 缺 4 条 P1 + 17 项人工确认清单 | **成立**：`:57` 宣称存在但正文没有 → 结项会把人工确认混进自动化结论 | 已修：新增 §12.2.1（4 条 P1 逐条）、§12.2.2（17 项人工清单全表），`:57`/`:62` 引用补全 |
| 4 | §13 里 15/16 列口径打架 | **成立**：R-1 写 16、自查-11 写 15，均未标现状/目标 | 已修：两处统一为「现状 15 列 → 目标 16 列」，自查-11 补「按列名集合身份断言」 |
| 5 | 状态封印与 codex 诚实标注成立 | **成立**（确认项） | 保留 |
| 6 | **正文零改动需在状态行写明** | **成立**：封印只说「不可施工」，没说「v3 不得复制旧正文」 | 已修：状态行补「§0–§10 正文一字未修；v3 不得复制 §3.4/§5/§6/§7/§9 任何一段」**〔v3 订正（2026-12-09）：历史快照；本表描述 2026-12-08 回填版当时状态，v3 重写后不再成立，保留为历史证据〕** |
| 7 | D 节反例驱动行号会漂 | **成立**：`runner.go:598-674` 的 `:598` 只是 defer 注释，真分叉在 `:642` / `:664-674` | 已修：改为按「`Runner.run → execute` 的 LLM/Engine if-else 分支语义」描述，行号仅作当前参考 |
| 8 | §12.1 引用格式与 `### 12.1` 标题不匹配 | **保留**：全文主章节 `## §N`、子章节 `### N.N` 是一贯约定，v1 起就如此 | 加 §0.3「交叉引用格式注记」消歧，不改标题（改了反而破坏全文一致性） |

> **R5 表外加注（2026-12-09，不改本表原文）**：第 4 行「现状 15 列 → 目标 16 列」的当前口径与 §13 表外注一致——16 列不是合法目标，现行目标＝「原 15 列集合 ＋ 契约列 ＋ 独立行版本列，按列名集合身份断言、不按计数」；本表为 2026-12-08 回填版历史复核记录、原样保留。

**本轮教训（写进 §14 供 v3 沿用）**：`git diff --unified=0` 证明回填 hunk 只落在元信息
（状态行/评审表/§11/§12/§13），**§0–§10 正文零改动**。这说明「把评审结论写进文档」
与「按评审结论修正设计」是两件事 —— 前者做完不等于后者做完。
v3 若只搬元信息、顺手复制旧正文，P0-1 死路径残留会原样带过去。**状态行封印 + §14.3 十五条
+ §14.5 本表，三者一起才构成「不可施工」的完整证据。**

> **v3 订正（2026-12-09）**：以上「**§0–§10 正文零改动**」是 **历史快照**，
> 描述 2026-12-08 回填版**当时**状态；v3 第 1–5 环已整体重写正文，该断言**不再成立**，保留为历史证据。

---

### 14.6 codex 第 3 轮带来的两处推翻与计划重排（2026-12-09）

**A. 「零值能力判定」方向被推翻（是假绿，不是拒死）**
此前主理人 / QA / 附录 A 第 9 条一致写「Profile 全 nil 转零值 ⇒ 五类全判 false ⇒ 10 个程序全拒死」。
codex 核对 `hypothesis_validation.go:111/117/125` 与 `capability_profile.go:59` 后指出：比较对象是值为
`"NONE"` 的 `ModeNone` 常量，零值 `""` **不触发 `return false`，直接 `return true`**
⇒ PARAMETER / CONFIG / RUNTIME **被放行**。主理人复跑确认成立。
⇒ 真实风险是「**能力未声明却被判定可做**」的假绿，比「全平台拒绝」更隐蔽（后者立刻暴露，前者不会）。
v3 的 R2 / P2-fix1 验收文案必须按这个方向重写，**不得沿用「全拒死」**。

**B. §12.1 仍是第一轮评审原文**
`p2-design.md:645` 还在要求「把 `model.Program` 新列改为 `model.ProgramRegistry`」——这是**第 1 轮**的四条 P0。
第二轮 10 条的原文只存在于 `/tmp/p2-codex-q2.md` 附录 A 与 §14.3，**未回填 §12.1**。
⇒ §0.3 评审表里「架构师第 2 轮…结论原文见 §12.1」是**错的**，已在 §0.3 就地改正；v3 须补回填第二轮原文或改指 §14.3。
**R5 坐标注记（2026-12-09）**：本条 `p2-design.md:645` 行号已漂移（按章节标题定位），但**结论仍成立**；§12.1 仍保留为第 1 轮原文、§0.3 已改指 §14.3。

**C. 执行顺序重排（codex Q1 唯一结论，已同步 `global-development-plan.md`）**

| 项 | 旧 | 新 |
|---|---|---|
| 顺序 | `P7b-impl → P2 → P2-fix1 → P2-fix2 → P3 → P4 → P5 → P6` | `P7b-impl → P2（含原 P2-fix2）→ P2-fix1 → P3 → P4 → P5 → P6` |
| P2/P3 相对顺序 | 未定（曾疑「顺序倒置」） | **不变**（P2 自造 `AdmissionFacts` 闭环，不前移 P3 候选协议） |
| 原 P2-fix2 | 独立任务、排在 P2 之后 | **并入 P2**，标「并入 P2」，**不得标已完成**；理由：老 worker 阻断是 P2 正确性前提（计划 `:195`） |
| P2-fix1 | P2 之后 | **仍可后置**：「能力自检 UNVERIFIED」与「准入门禁实际未执行」性质不同 |

**D. 本轮 codex 结论不构成的东西**（诚实标注，AGENTS.md 规则 9）
- 它是**代码静态审查与设计结论**，未运行测试、未修改文件，**不构成施工验收通过**。
- v2 仍不可施工；PR #246 仍 **OPEN、不合并**；P2 仍不标 ACCEPTED。
- 架构师第 3 轮 + QA 复核**尚未开始**（**仍成立，2026-12-09 保留**）；**v3 订正（2026-12-09）**：v3 正文**已分 1–5 环重写** §3.4 / §5 / §6 / §7 / §9 / §11（含 §3.2 / §3.3，共 15 个规格 commit，base `8601f41`）；本章节余下为 v2 历史原文，已按第 6 环逐条就地标注；**两轮复核仍未开始、结论未出，不标 ACCEPTED、不进 TDD**（§0.3 两行如实登记）。

> **R5 订正（2026-12-09，历史原文逐字保留、不改写）**：上句「架构师第 3 轮 + QA 复核尚未开始」只对 **2026-12-08 时点**成立、**现已失效**——第 3 轮两路复核**已于 2026-12-09 完成且均判「不可施工 / 否」**（§0.3 第 13/14 行 + §0.3 上方「第 3 轮两路复核结论摘录（逐字）」，均在本文 §0.3 区）；「§0.3 两行如实登记」为当时坐标、现指**已复核结论行**。待做的是**第 4 轮 R6 架构师 / R7 QA**。**PR #246 仍 OPEN、不合并、不标 ACCEPTED、不进 TDD**（此约束不删）。
