# RSI 平台 · 任务交接（2026-12-08 17:05）

> **新任务/新会话的唯一入口文档**。本文所有计数、commit、状态都在**代码基线 `c7ec8f7`** 上实测过，
> 每节附复现命令。**开工前把自己的命令重跑一遍** —— 上一版 HANDOFF 写「788 文件 / 51 文件含产品名 /
> P7a 是下一步」，实测全部对不上。文档是**意图**的记录，不是**事实**的记录。
>
> 本文自身是纯文档改动，合入后 `main` 会前进一个 commit；**代码状态与 `c7ec8f7` 完全一致**，
> 用 `git show c7ec8f7:<path>` 或 `git checkout c7ec8f7` 核对代码即可，不要按 HEAD hash 找代码。
>
> 交接时状态：**阶段 P 的 P7a + P1a–P1f 全部完成，Core 违规与依赖边已清零；
> P7b-spec（fail 模式规格）完成；P7b-impl（施工）未开始。**
>
> ⚠️ 上面是 **17:05 交接时刻的快照，不随施工更新**。P7b-impl 的实时状态请以
> `docs/development/global-development-plan.md` §0.1 / §2 的任务表为准，
> 阶段结论以 `docs/acceptance/` 下最新阶段报告为准；规格勘误见
> `docs/governance/p7b-design-errata.md`。不要按本行判断「现在做完了没有」。

---

## 一、30 秒了解

| 项 | 值 |
|---|---|
| 平台 | **通用程序自进化平台**。StarRocks / Pulsar 只是首批验证样本，不是抽象边界 |
| 仓库 | `/Users/zmb/study/RSIPlateform`，代码基线 **`c7ec8f7`**（本文合入后 main 多一个纯文档 commit），工作区干净 |
| 当前守卫 | `status=PASS` · **违规 0** · **依赖边 0** · 扫描 476 文件（warning 模式，基线仍存在且为空壳） |
| 唯一未开工的 P 阶段项 | **P7b-impl**：切 fail 模式 + 删基线机制 |
| 唯一施工依据 | **`docs/governance/p7b-design.md`（644 行，#241）** |
| 开发计划 | `docs/development/global-development-plan.md`（828 行）；P7b 已拆成 `spec ✅` / `impl ⬜` |
| 本地服务 | `scripts/dev-server.sh status` → 运行中 `http://127.0.0.1:8088`，`admin`/`admin123` |

**最重要的一句**：P7b 不是「删掉基线文件」。规格 §2 实测出两条会让人「照做就做错」的假绿通道
（见 §五），直接动手必然削弱守卫。

---

## 二、必读文档（按顺序）

| # | 文档 | 作用 |
|---|---|---|
| 1 | `docs/architecture/platform-positioning.md`（485 行） | **第一判据**。平台定位、五层进化模型、Core 边界 §10.1 / 静态守卫 §10.2 |
| 2 | `docs/development/global-development-plan.md`（828 行） | 开发计划、执行主序、逐任务状态 |
| 3 | **`docs/governance/p7b-design.md`（644 行）** | **当前任务的唯一施工依据**，六问唯一结论 / 逐文件清单 / 18 条判据对照 / 14 条变异 / 10 条验收 |
| 4 | `AGENTS.md`（1068 行） | **硬规则 7a–7n**，尤其 7d/7d′（判据正负对照）、7f（事实断言主语可枚举）、7m（取证六项元组）、7n（判据形状三问） |
| 5 | `docs/RSI程序自动接入与契约驱动自进化需求文档.md` | 需求尺子 |
| 6 | `docs/codex-context.md`（311 行） | 给 codex 的上下文包 |

**历史存档，不要照着改代码**：`docs/governance/p7a-design.md`（P7a 当时设计）、
`p1a-design.md` ~ `p1f-design.md`（各批规格）。它们里面「基线」「增量」「regenerate」的说法在 P7b 后失效，
冲突时以 `p7b-design.md` 为准。

---

## 三、平台定位（不可妥协）

> **RSI 是面向任意程序的通用自进化平台。Core 不含任何具体产品知识。**
> 新增程序只能实现或注册既有通用能力，不改 Core 的产品知识 / 枚举 / 接口 / 常量 / 分支。

| 层 | 允许产品名 |
|---|---|
| Core（**10 个递归目录** + `internal/adapter` 顶层） | ❌ 禁止 |
| 通用协议 / 组合根（`internal/adapter/bootstrap/` 是 Composition Root，**命名豁免**） | 见 positioning §10.1 |
| 领域 Adapter `internal/adapter/starrocks/`、`pulsar/` | ✅ **本来就该有** |
| `tests/*wiring/` 验收层 | ✅ 允许 |

**「去产品化」≠「产品名消失」**：产品名扮演「任意标签」⇒ 中性化；扮演「语义主体」⇒ 迁出 Core
（P1f-2 已实践：`knowledge/domain` 的 7 条知识按产品迁到各自 Adapter 包，产品名**保留**）。

**Core 是递归概念**：`internal/knowledge/domain` 因父目录是 Core 而是 Core。
`checkedFlatDirs = ["internal/adapter"]` 只扫顶层，子目录按规则不算 Core。

---

## 四、阶段 P 的真实进度（实测）

```
P7a ✅ → P1-pre ✅ → P1-env ✅ → P1a ✅ → P1a-fix1 ✅ → P1a-fix2 ✅
→ P1b ✅ → P1-fix ✅ → P5-fix ✅ → P1c ✅ → P1d ✅ → P1e-A ✅
→ P1f-1 ✅ → P1f-2 ✅ → P1e-B ✅ → P7b-spec ✅(#241) → P7b-impl ⬜ → P2 … P6
```

| 里程碑 | 数字 |
|---|---|
| P7a 基线初建 | 503 扫描 / 58 文件 / **473 条违规** / **24 条依赖边** |
| P1a–P1f 清零后 | **违规 473→0**、**边 24→0** |
| 现在（守卫实跑） | `文件 476  违规 0  依赖边 0` / `status=PASS` |
| 基线文件 | `docs/governance/core-hygiene-baseline.json`：`violations: []`、`edges: []`、`files_scanned: 476`、`core_dir_digest: 9917e827358cac4f` |

**验收口径复现**（在仓库根，原样复制）：
```bash
git rev-parse --short HEAD                                   # c7ec8f7
git status --short                                          # 空
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run ./internal/governance/corehygiene/cmd/corehygiene 2>&1 | grep -E "^文件|^status=|^口径指纹"
cat docs/governance/core-hygiene-baseline.json
grep -nE "⬜|🟡" docs/development/global-development-plan.md | head -5
```

⚠️ **旧 HANDOFF 的「两难解法」已过时**：它写的基线文件名 `core-product-names-baseline.txt`
和「当前违规数 ≤ 基线数则 PASS」都是 P7a 之前的设想。真实实现是 JSON 基线 +
**逐项身份多重集比对**（`added`/`removed` 都 FAIL），不是数量比较。

---

## 五、P7b-impl：下一步要做什么，以及为什么不能莽

**任务**：判定从「相对基线」改成**绝对零**（任何违规或依赖边非零即 FAIL），删除基线文件与整套机制。

### 两条实测假绿通道（规格 §2，直接动手必踩）

1. **CLI 绿 / 门禁红分裂**：`internal/governance/corehygiene/cmd/corehygiene/main.go:105-109`
   把 `ErrBaselineMissing` 改写成 `status=NO-BASELINE`，`:120-123` `os.Exit(0)`。
   删基线后 CLI 打印「NO-BASELINE（仅统计，不是通过）」且 **exit 0**；
   而真门禁 `tests/core_hygiene_test.go:TestNoProductNamesInCoreHygiene` 走
   `err != nil ⇒ Fatalf` ⇒ **红**。谁按老习惯 `corehygiene | grep status=` 验收都会误判做完。
   ⇒ 规格 Q4 结论：删 `statusNoBaseline` 整条，**CLI FAIL 退出码 0→3**。

2. **digest 是唯一能发现「扫描口径被改小」的判据**：`check.go:296` 比对的
   `coreDirDigest(cfg.Packages, cfg.FlatDirs)` 是**从配置算出的**（`naming.go:102-114`），
   检测 `checkedPackages` / `checkedFlatDirs` 的增删。从列表删掉 `internal/worker`
   ⇒ 29 个文件根本不进扫描 ⇒ 绝对零判据**必然通过**；基线删掉后无人发现。
   ①②③ 三道全挡不住（476→447 三道全绿）；**文件数总数下限也挡不住等量替换**。
   ⇒ 规格 Q3 结论：**五层钉死**（运行时常量指纹比对 + 逐目录非空；测试层字面量清单 /
   递归活性 / 词表活性），**按目录身份比，不按数量比**。

### 三条硬约束

1. **不许让任何判据变松** —— 规格 §6 的 18 行对照表逐条核过：**0 松 / 8 强 / 10 平**。
2. **不许只删基线** —— 依赖基线的判据必须给替代，不能「因为没基线所以跳过」。
3. **数字带 base** —— 每个计数/行号附可复现命令原文（含 `-i`/`-c` 等 flag），
   并自检「命令原样复制到 shell 必须跑出同一个数」。

### 最容易做漏的一处（规格 §4 Q5 实测）

删 `Added`/`Removed` 字段只要 10 秒，但连带面是：
`check_test.go` 24 行 / `cmd/corehygiene/main.go` 13 行 / `tests/core_hygiene_test.go` 4 行 /
`check.go` 4 行 / 前端 `CoreHygienePage.tsx` 54 行。
**MN04/MN11/MN13 那批多重集增量用例是「保留测试意图、换断言方式」，不是删掉。**

```bash
grep -cE "\.Added|\.Removed|Added:|Removed:" internal/governance/corehygiene/check_test.go   # 24
grep -rnE "\.Added|\.Removed" --include=*.go . | cut -d: -f1 | sort | uniq -c | sort -rn
grep -nE "\.added|\.removed|baseline_" web/src/pages/governance/CoreHygienePage.tsx | wc -l   # 54
```

**P7b-impl 已派发给工程师 `software-engineer-9`，但团队反复被中断，交接时
`feat/p7b-fail-mode` 分支不存在、远程无该分支、无任何施工产出 —— 不要假设它在跑，
新任务接手时先自己确认。** 任务书全文见规格，或重新派发时引用 §五 + 规格 §3–§9。

---

## 六、环境与工具链（踩过的坑，勿重复）

### Go
- 不在标准 PATH：`/Users/zmb/rsi-toolchain/go/bin/go`（`which go` 找不到）。
- **必须 `CGO_ENABLED=0`**，否则 macOS 报 `dyld: missing LC_UUID load command`。
- **二进制大小不变 = 代码没接进去**（链接器裁死代码）；验证新代码真接入要对比体积。

### codex CLI（用户要求：设计和关键结论都要和 codex 对齐）
- **只有 `127.0.0.1:7890` 通**；环境继承的 `55912`/`59167` 对 chatgpt.com 返回 502。
  **每次显式带，不要依赖继承变量**。
- **完整可用命令**（缺 `--dangerously-bypass-approvals-and-sandbox` 会报
  `sandbox_apply: Operation not permitted`，表现为「能对话但读不了文件」，极易误判成 codex 坏了）：
  ```bash
  HTTPS_PROXY=http://127.0.0.1:7890 HTTP_PROXY=http://127.0.0.1:7890 \
  timeout 900 codex exec --skip-git-repo-check -C /Users/zmb/study/RSIPlateform \
    --dangerously-bypass-approvals-and-sandbox "<prompt>"
  ```
- 含反引号的提示词别直接放命令行（shell 会当命令替换），用 `"$(cat /tmp/prompt.md)"`。
- 无害噪音：`failed to refresh available models` / `disable_response_storage is ignored` /
  websocket 502 自动回落 HTTPS。
- **它引用的行号、表名、状态个数必须自己 grep 验证**。2026-12-05 连错三处，
  其中一条直接改变了 PR 选型。要定论时说「给唯一结论，不要给选项」。

### GitHub CLI
- token 反复失效：`gh auth refresh -h github.com -s repo,read:org -p`；长期方案 `export GH_TOKEN=<PAT>`。
- **一特性一 PR；PR 由主理人直接合**，合并后 `git checkout main && git pull --ff-only` 再拉新分支。
- 最近合的两个 PR：**#241**（P7b 规格）、**#242**（计划状态）。

### 本地常驻服务
`scripts/dev-server.sh start|stop|restart|status|logs` → `http://127.0.0.1:8088`，`admin`/`admin123`。
- **`nohup cmd &` 起的进程会随调用者退出被清理**（日志有 200 但端口空）；launchd 不可用
  （`launchctl bootstrap` 报 `5: I/O error`）。唯一可靠做法：Python `fork → setsid → 再 fork`，脚本已固化。
- bash 里**全角标点紧跟变量名会并进变量名**（`$ADDR，` → `unbound variable`），脚本一律 ASCII 分隔符。
- 每次测完除提交代码，还要更新本地系统 `bin/rsi-web`，用户要实时检查。
- **UI 改动必须本地 Chrome 实际打开验证**，不能只看代码。

---

## 七、项目硬约定（新任务必须遵守）

### 计划状态随做随更（用户明确要求，最高优先级）
> 原话：「搞完了就要更新开发计划的任务状态，做一个更新一个，如果有插入也要更新……
> **禁止记录待办放在计划最后**」

1. **做完一个立刻更新一个**，不攒批。
2. **状态更新必须同时纠正描述**（路径/数字/判定逻辑变了就一起改）。留着错的描述比不更新更坏。
3. **新任务插入计划**，按**依赖关系**排（是否是另一任务的前提），不追加到末尾。
4. 验收：`grep -nE "⬜|🟡" docs/development/global-development-plan.md`。

### 其它
- **严格 TDD**：先写测试再实现。
- **共享工作区只能有一个**：验证中不并发派人改同一批文件（撞车过一次，QA 一轮作废）；
  变异在 `git worktree --detach <ref>` 跑，不在原地 `cp`；跨分支验证不依赖共享目录 HEAD。
- **阶段报告制度**：每阶段产出 `docs/acceptance/phase-<N>-stage-report-<kk>.md`，
  六段缺一不可（平台定位 / 需求+不做会怎样 / 逐 PR 实现 / 测试报告含变异与假绿 /
  codex 评审原文 / 最终结论）。逐项标记 23 节点、逐条标记 §7.1/§7.2，
  区分「单元测试通过」与「生产链路已接线」，未完成的写「未解，转 XX」。
- **遗留项不能连挂三轮**：`docs/development/phase-4-backlog.md` 是唯一权威清单，
  一项只有填了「PR 号 + 测试名」才能标 ✅。当前未完成：**F7**（统一 artifact manifest，需设计决断）、
  **F10**（隔离解除/人工介入，需产品决策）。
  ⚠️ 会话里曾口头提到「#21/#23/#29 遗留项」，那**不是** backlog 的正式编号，别按它找。

---

## 八、假绿与判据纪律（本项目最昂贵的教训，优先读）

### 优先查「纵深防御假绿」
删掉代码测试仍绿时，先判断是不是两道检查指向同一结论。若是，要找**能区分两个分支的可观测差异**：
① 两路径同一 Verdict ⇒ 断言 reason 文案不同；② 互斥分支 ⇒ 抽成独立函数直接断言；
③ 夹具没走到目标分支 ⇒ 构造「其余条件都成立、只差某一项」的输入；④ 只改目标字段。

### 已实证的假绿形态
夹具唯一键重复 / 主键排序掩盖 `ORDER BY` 缺失（用 `2` 与 `10` 才区分）/
`DoUpdates` 漏字段（先插成功再更新为失败才测出）/ `0.1+0.2` 是常量表达式（编译期折叠）/
**变异脚本本身没生效**（改完 grep 确认）/ **变异后先 `go build`**（编译失败时 `grep "^ok "` 无输出，
会误读成「没抓到」）/ 新接入分支没配能走到它的测试 / **块注释冒充真断言**（先剔块注释再判）/
`wantClean: true` 只证明「代码如我所写」。

### 「守卫」类东西的固定失败形态（累计 7 种）
遍历不递归 / 允许清单按文件放行 / 计数型复合谓词 / 判定要求同一行多特征 /
**总数比较（删 A 加 B 通过）** / **多层计数仍被同类互换绕过** /
**「两层守卫」≠「两层都有效」**（要分别删每一层验证另一层能独立拦住）。

> **规律：凡「计数」都能被「等量替换」绕过。要拦替换必须比身份，不比数量。**

### 其它高价值规则
- **「证据缺失时不做判定」优于「退化后的假证据」**：找不到真实证据必须返回「无证据」并阻止判定，
  不能用必然相同的值兜底（曾让所有程序都被判「五次一致」）。
- **「为 0」的展示必须能回答「真 0 还是没跑」**：`ERROR` 态下 `dependency_edges` 是 `[]` 而非 `null`，
  数据层同形。UI 上任何 0 都要附「这一步跑过没有」的判据，答不上来显示「—」。
  **更严重的是拿 0 去算**：「基线 0 条 · 差值 +473」会凭空造出可汇报的假债务。
- **色域纪律**：状态色（绿/青/橙/红/灰红）只用于判定与直接决定判定的输入；
  分类色只用蓝/紫/灰；**事实陈述用中性色，不得借用状态色**。
- **「已验证」= 对象 + 层次 + 口径**：`git rev-parse HEAD` 实测值 + e2e/表驱动/变异 +
  命令原文 + `=== RUN` 计数。**`ok` 只说明「匹配到的都过了」，不说明「匹配到了该匹配的」**。
- **正则与命令口径**：POSIX ERE **不认 `\s`/`\b`**（`git grep -E` 静默返回 0）；
  BSD `sed` 也不认 `\b`；写数字必须带**完整命令原文（含 `-i`/`-o`/`-c` 等 flag）**；
  `grep -c` 输出已是计数，再 `| wc -l` 永远是 1。
- **同一文件里两种等价写法 = 自己制造的不一致**（如 `errors.As` 与直接类型断言混用）。

---

## 九、技术事实（实测，附口径）

| 项 | 值 | 复现命令 |
|---|---|---|
| Go 文件 | **841** | `find . -name '*.go' -type f -not -path './.git/*' \| wc -l` |
| Go 代码行 | **217,724** | `find . -name '*.go' -type f -not -path './.git/*' -exec cat {} + \| wc -l` |
| Go 包 | **55** | `CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go list ./... \| wc -l` |
| 前端 TS/TSX | **51 文件 / 16,502 行** | `find web/src -type f \( -name '*.ts' -o -name '*.tsx' \) \| wc -l` |
| 含产品名字样的 Go 文件 | **66 文件 / 761 处** | `grep -rliE 'starrocks\|pulsar' --include='*.go' . \| wc -l` |
| **Core 违规（守卫口径）** | **0** | 见 §四守卫命令；`--by-file` 末行 `TOTAL files=0 items=0 scanned=476` |
| 扫描文件数 | **476** | 逐目录互证：`208+58+17+14+37+29+8+6+8+5=390` + `internal/adapter` 顶层 `86` = 476 |

⚠️ **66 文件含产品名 ≠ Core 违规**：前者是全仓（含允许的领域 Adapter、`tests/*wiring`、注释），
后者是守卫按 10 个递归 Core 目录 + adapter 顶层扫出的结果。旧 HANDOFF 的「51 文件」任何口径都复现不出。

### 两个平行世界（仍然成立，别重复调研）
| | World A（真跑） | World B（设计齐全，零生产调用） |
|---|---|---|
| 执行体 | `Runner → optimizer.Engine.Run + agent.go` | `controlplane` 的 `evolution_run` / `hypothesis_*` / `candidate_*` |
| 生产调用者 | `cmd/rsi-web → NewRunner` | **零** |

`evolution_run.go:833-836` 作者自述：「让 Pause/Resume/Freeze/Unfreeze 成为生产可达代码 ——
否则 Go 链接器会把它们整段裁掉。」23 节点（ADR-001）是**没有驱动器的判定规格**，不是第二执行路径。

### 其它长期约束
- 编排器执行器**必须在锁外调用**（`mu.Unlock()` → `exec` → `mu.Lock()`），否则回调 `StateOf` 死锁。
- 未注册执行器的节点保持 `pending` + `implemented=false`，**不伪造成功**。
- `internal/adapter/pulsar` 测试需真实 Pulsar（localhost:6650）；`agent` 包并行测试超时（306s）
  是 CPU 争抢，单独跑 7.2s 正常。
- `State()` 之类兜底会掩盖初始化缺失：测「是否真初始化」要直接查内部 map 键集合。
- 并发幂等要测「所有调用者都拿到最终结果」，不只是「只执行一次」。
- 清理必须 `defer`，独立于业务 ctx，且有超时上限。
- 加新机制后必查：**旧调用点是否全部迁移**、**成功路径是否也覆盖**（变异测试结构上抓不到这两类）。

---

## 十、进化强度五层与验收矩阵（用户两次确认，未变）

| 层 | 名称 | 变更对象 |
|---|---|---|
| L1 | 配置优化 | 已有参数值 |
| L2 | 功能函数/协议优化 | 单函数实现、局部协议 |
| L3 | **计算方法与执行路径优化**（算法 + 硬件指令） | 算法策略、CPU 指令 |
| L4 | 架构优化 | 组件、拓扑、连接、部署形态 |
| L5 | **受证据约束的跨模块核心重构** | 跨模块结构 |

硬规则：不新增层；真正区分是**证据要求不同**；「模型读了论文」不能成为候选被接受的理由；
**五层有定义 ≠ 五层已验证**（L3-b 硬件指令无样本；L5 只有 NATS 一个样本）。
验收 5 组件：Nginx(L1/L3/L4) / Redis(L1/L2/L4) / NATS Server(L1/L2/L5) /
StarRocks(L1/L4/L5) / Envoy(L1/L3/L4)。**Gin 已被否决**（框架不是可部署对象）。

---

## 十一、用户明确的要求

| # | 要求 |
|---|---|
| 1 | 通用自进化平台，不是 StarRocks/Pulsar 定制 |
| 2 | 支持「配置 → 编码 → 算法 → 架构」四维进化 |
| 3 | 大模型训练调优以后做，架构不要重构 |
| 4 | 验收样本要具体组件，不能泛指 |
| 5 | **每个阶段前后端一起做，前端要能验收** |
| 6 | 科技感只能比现在强 |
| 7 | UI 要展示自进化全过程（程序进化 + 平台进化） |
| 8 | **设计和结论必须和 codex 对齐，两轮以上** |
| 9 | 不许偷懒、不许瞎猜、面向高质量 |
| 10 | 计划状态随做随更，禁止把待办堆在最后 |

---

## 十二、新任务的第一条指令建议

```
读 docs/HANDOFF.md，然后读 docs/governance/p7b-design.md（P7b 唯一施工依据）
和 docs/development/global-development-plan.md 的 P7b 行。

现状：代码基线 c7ec8f7（本文合入后 main 多一个纯文档 commit），工作区干净；P7a + P1a–P1f 已完成，Core 违规 0 / 依赖边 0；
P7b-spec（规格 #241）完成，P7b-impl 未开工。

下一步：按 p7b-design.md §3–§9 实施 P7b-impl（绝对零判据 + 删基线机制）。
先跑 §0 的命令核对状态，再严格 TDD。
三条硬约束：不许让任何判据变松 / 不许只删基线 / 数字带 base。
特别注意 §2 的两条假绿通道和 §4 Q5 的 Added/Removed 连带面。

要求：
1. 设计/关键结论/验收结论都要和 codex 对齐（调用方式见 HANDOFF 第六节）
2. 前后端一起做，UI 改动本地 Chrome 实际打开验证，并更新 bin/rsi-web
3. 做完一个任务立刻更新开发计划状态，插入项按依赖排序，不堆末尾
4. 不许偷懒、不许瞎猜
```

---

## 十三、交接前检查

- [x] 代码状态基线 `c7ec8f7`；本文合入前工作区除本文档外干净，`origin/main` 同在 `c7ec8f7`
- [x] #241（规格）、#242（计划）已合入
- [x] 本文所有计数/状态在 `c7ec8f7` 实跑过，每节附复现命令
- [x] 旧 HANDOFF 的过时数字（788 / 51 / 尚未编码 / P7a 下一步）已全部更正
- [x] P7b-impl **未开工**如实标注，未声称有 teammate 在跑
- [x] 遗留项指向真实路径 `docs/development/phase-4-backlog.md`（F7 / F10）
- [x] `git fetch --prune` 已清掉远程残留的 `docs/p7b-design` / `docs/p7b-plan-status`
      跟踪分支（`git branch -a` 已无 p7b 引用）
