# P1d 可实现规格：`internal/benchmark/` 去产品化

> 状态：**可实现规格**（架构师 高见远，2026-12-08）
> 适用分支：`feat/p1d-benchmark`，基线 = `57f158a`（最新 main）
> 效力：本文是 P1d 的**唯一施工依据**。与本文冲突的实现，以本文为准。
> 上游：`docs/governance/p1-pre-batch-inventory.md`（§2 批次表 / §4 依赖边归属 / §5.1 判据 / §5.2 覆盖 / §8.2 P1d 修正 / §9.1 单点风险 3）、`docs/governance/p1c-design.md`（§3.1 J1/J2/J3 判据、§4 `fixedSearcher` 两侧各一份的判据、§5.4 迁移包拓扑、§6 验收、§7 R4/R5、§8 施工顺序）、`AGENTS.md`（规则 3b、规则 6/6b、计划状态维护）。

---

## 0. 已完成的自查（写规格前实际跑过的验证）

### 0.1 我实测过的数字与符号

前置：`GO=/Users/zmb/rsi-toolchain/go/bin/go`、`export CGO_ENABLED=0`、`cd /Users/zmb/study/RSIPlateform`。

| 引用对象 | 验证方式 | 结论 |
|---|---|---|
| 对象（规则 6 第 1 层） | `git rev-parse HEAD` / `git branch --show-current` | 分支 `feat/p1d-benchmark`，基线 `57f158a`（= 最新 `origin/main`，含 #205 `docs: 更正 P1c 两处记录 + 重写规则 6b`） |
| 基线漂移是否影响本文数字 | `git diff f77b768..57f158a --name-only` | 输出**只有两行**：`AGENTS.md`、`docs/development/global-development-plan.md`（`--stat` 口径：2 文件 / +28 −13）。**无任何 `.go` 文件** ⇒ 代码、测试、守卫命中集零变化 ⇒ §0 全部实测数字在 `f77b768` 与 `57f158a` 上**同值** |
| 守卫现状 | `$GO run ./internal/governance/corehygiene/cmd/corehygiene \| grep 'status='` | `文件 486  违规 98  依赖边 5`；`status=PASS  基线违规=98  当前违规=98  基线依赖边=5  当前依赖边=5` |
| 口径指纹 | `python3` 读 `docs/governance/core-hygiene-baseline.json` | `core_dir_digest = 9917e827358cac4f`，`files_scanned = 486`，`schema_version = 1`（与上面 486 一致） |
| benchmark 文本违规 | `--by-file` + `awk -F'\t' '$2 ~ /^internal\/benchmark\// {s += $3+$4+$5}'` | **无任何行命中 ⇒ 违规 = 0**（与 P1-pre §2「P1d 0 处」一致） |
| 本批依赖边 | `python3` 读基线 `dependency_edges` | 共 **5** 条，其中 `from=internal/benchmark` **恰好 1 条**：→ `internal/adapter/jsadapter`，`kind=test`，`fingerprint=ecbfe1f08598ef81`，`chain=[internal/benchmark, internal/adapter/jsadapter]`。另外 4 条 = `agent→jsadapter`、`agent→rustadapter`、`worker→bootstrap`、`worker→goadapter` |
| 造边文件 | `grep -rn 'rsi-platform/internal/adapter/' internal/benchmark/` 逐条看后缀 | **只有 `serve_benchmark_real_test.go` 指向 `internal/adapter/jsadapter`**；其余 16 处全是顶层 `"rsi-platform/internal/adapter"`（合法目标，见 §5.2） |
| `internal/benchmark` 文件清单 | `wc -l internal/benchmark/*.go` | **18 文件 / 6821 行**；生产 6（`benchmark.go` / `load_matrix.go` / `load_matrix_runner.go` / `mode.go` / `serve_benchmark.go` / `warmup.go`），测试 12 |
| 迁出文件规模 | `wc -l internal/benchmark/serve_benchmark_real_test.go` | **711 行**，含 **6 个顶层 `Test`** |
| 该文件引用的包级符号（权威口径） | `python3` 提取包内全部顶层 decl，与目标文件标识符求交 | **7 导出 + 2 未导出**：`ErrInsufficientWindows` / `MetricCPUSeconds` / `MetricStats` / `NewServeEngine` / `RunSpec` / `ServeRunSpec` / `ServeRunSummary`；**未导出**：`metricNames`、`serveMaxConsecutiveWindowFailures` |
| `serveMaxConsecutiveWindowFailures` | `grep -rn` 全仓 + 逐条看上下文 | 定义 `serve_benchmark.go:91`（`const` 块内，值 3）；生产消费 **2 处**：`serve_benchmark.go:586`、`serve_benchmark.go:1287`；测试消费 **3 处**（全在迁出文件）：`serve_benchmark_real_test.go:648`（比较）、`:650`（`Fatalf` 实参）、`:663`（`Logf` 实参）；另有 **2 处仅注释**：`:609`、`:644` |
| `metricNames` | `grep -rn '\bmetricNames\b'` | 定义 `serve_benchmark_test.go:910`（9 行，`map[string]*MetricStats → []string`）；调用点 **11 处**：`serve_benchmark_test.go` 8（实测 L350/402/406/413/631/730/796/799）+ `serve_probe_target_test.go` 1（L217）+ 迁出文件 2（L198/654） |
| 迁出文件的**出边**（它定义了谁） | 对文件内 11 个助手/常量逐个 `grep` 其它 17 个文件 | **全部命中的文件集合只有它自己** ⇒ 迁出不会给留下侧留下悬空引用（`requireRealServeDocker` / `realServeDemoDir` / `realServeContext` / `serveRunSpecFor` / `assertServeMetrics` / `metricMean` / `assertContainerGone` / `serveContainerNames` / `mustDocker` / `assertNoServeResidue` / `startServeForReal` / `killOnFirstWindowAdapter` / `killingDriver` / 6 个 `realServe*` 常量） |
| `adapter.*` 符号是否需要加前缀 | `grep` 逐个确认 | **不需要**：该文件对 `adapter` / `jsadapter` 本来就是跨包访问（已带前缀）⇒ 迁移只影响 **7 个 benchmark 符号、14 处**（§3.3） |
| `Windows` 的结构上界（决定行为断言可行性） | `Read serve_benchmark.go:547-565`、`:374` | `sampleServeWindows` 的循环是 `for i := 1; i <= spec.Rounds; i++`，`out.executed++` 每轮 +1；`RunServe` 里 `summary.Windows = windows.executed`（**在 `if sErr != nil` 之前赋值**，错误路径也能读到）⇒ **`Windows ≤ spec.Rounds` 是结构性不变量** |
| 中止分支的错误文案（行为断言的观测面） | `Read serve_benchmark.go:586-588` | `fmt.Errorf("连续 %d 个采样窗口失败（第 %d 个起），中止本候选：%s", consecutive, i-consecutive+1, reason)`；`consecutive` 在到达上限那一刻**恰等于上限** |
| 非 docker 的同分支用例（是否存在） | `grep -rn "连续" internal/benchmark/*_test.go` | **有**：`serve_benchmark_test.go:455 TestRunServeAbortsWhenWindowsKeepFailing`，用假驱动 `loadgenDriver{badCommand:"exit 3"}` + 进程内 HTTP server，**不需要 docker**；但它只断言 `strings.Contains(err.Error(), "采样窗口失败")`，**不断言计数** |
| 迁移前测试基线（口径见 §6.4） | `$GO test ./internal/benchmark -count=1 -v` | `ok 44.784s`；`^=== RUN` 总 **127**，其中带 `/` 的子用例 **8** ⇒ **顶层 RUN = 119**；`^--- PASS` = **113**、`^--- SKIP` = **6**、`^--- FAIL` = **0**；校验 `119 = 113 + 6` ✓（缩进 `    --- PASS` 也是 8，与 8 条子 RUN 对应） |
| 6 条 SKIP 的**身份** | `grep '^--- SKIP'` | **全部且仅**来自迁出文件的 6 个 `TestRealServe*`（`NetworkMatrixDockerToDocker` / `NetworkMatrixDockerToLocal` / `NetworkMatrixLocalToDockerIsRejected` / `AbortsWhenServeDiesDuringSampling` / `ClientUnreachableAbortsSampling` / `OnLinuxHost`）⇒ 本批迁走的是 **0 PASS + 6 SKIP**，不是 6 条有效覆盖 |
| gofmt 现状 | `/Users/zmb/rsi-toolchain/go/bin/gofmt -l internal/benchmark/` | **无输出（全干净）** ⇒ 本批没有 P1c 那类「既有格式漂移」问题 |
| vet | `$GO vet ./internal/benchmark` | exit 0 |
| 相邻包 Tier A 对照 | 逐条实测 | `./internal/adapter -skip TestDockerExecutorRealTimeout` → `ok 27.429s`；`./internal/adapter/jsadapter` → `ok 3.802s`；`./tests/optimizerwiring` → `ok 6.092s`；`./tests -run TestNoProductNamesInCoreHygiene` → `ok 0.593s` |
| 迁移包是否已存在 | `ls -d tests/*/` | 已存在 `adapterwiring`（P1a）/ `controlplanewiring`（P1b）/ `optimizerwiring`（P1c）；**`benchmarkwiring` 不存在（可用）** |
| 相对路径深度 | `grep -n 'filepath.Join(".."' 迁出文件` | 只有 2 处：L81 `../../bin`、L103 `../../examples/js-demo`；**无 `testdata` 引用**（`grep -n testdata` 无命中） |
| `internal/benchmark` 的下游 import 面 | 脚本遍历全仓 `*.go` | **24 个生产 importer / 77 个测试 importer / 合计 101**（清单见 §4.1） |
| `js-serve-demo` 声明是否已有守卫 | `Read tests/controlplanewiring/programs_test.go:377-448` | **有**：`TestJSServeDemoProgramDeclared` 经 DTO 钉住 runtime/client 的 `Kind`+`Image`、`mode_flag`、`entry`、`size=100000`、`rounds=5`、`WarmupSeconds>=3`、`BuildSpec.SourceDir` |

### 0.2 我对简报的 **3 处修正 + 1 处补充**（都是实测）

| # | 简报说法 | 实测 | 影响 |
|---|---|---|---|
| 1 | 「两个包内未导出符号（共 **7** 处引用）」 | 精确拆分：`serveMaxConsecutiveWindowFailures` 代码引用 **3 处**（L648/650/663）+ 注释引用 **2 处**（L609/644）；`metricNames` 代码引用 **2 处**（L198/654）。代码引用合计 **5 处**，含注释合计 **7 处** | 施工时「改 5 处代码 + 顺手改 2 处注释」；注释里的符号名**不必删**（它不构成 Go 包边界障碍，P1c §0.1 已实证），只需补一句「生产侧未导出」 |
| 2 | 「`serve_probe_target_test.go` 和 `serve_benchmark_test.go` 是否有产品语义（它们不 import 产品包，但可能有产品假设）」 | **没有**。`serve_probe_target_test.go` 只在 L53/L93 用 `Image: "alpine:latest"`（通用客户端镜像，非 `docker.1ms.run/library/node:20-alpine` 这种钉住的引用），容器名用引擎自产的 `rsi-serve-p-abcdef01`；`serve_benchmark_test.go` 零镜像、零 program ID、零 adapter ID。`mode_test.go:60-61` 的 `node:20-alpine` / `alpine:3` 同理（通用镜像串，语言名不算产品，同 P1c §2.2 对 `js/rust/python` 的处置） | 两个文件 **J1 不成立、J2 不成立 ⇒ 留原地**，本批**零改动** |
| 3 | 「L648 的私有常量 `serveMaxConsecutiveWindowFailures`、L654 的 `metricNames` 不可访问，须一并处理」 | 必须处理，但**两者性质完全不同**：`metricNames` 是**定义在 `_test.go` 的测试辅助**（与 P1c `fixedSearcher` 同型）；`serveMaxConsecutiveWindowFailures` 是**生产常量**，且它的效果**可从包外观测**（见 §2.1） | 走两条不同路径，见 §2 |
| 4（补充） | 简报未提：L648 的断言 `summary.Windows > serveMaxConsecutiveWindowFailures` 本身**今天有 0 检测力** | 生产实现 `summary.Windows = windows.executed`，而 `executed` 的循环上界就是 `spec.Rounds`；本用例 `spec.Rounds = realServeRounds = 3`，上限也是 3 ⇒ `Windows > 3` **结构性不可达**，引擎「完全无视上限」与「遵守上限」在该断言下**不可区分**（两者都 `Windows == 3`）。真正在区分分支的是 L633「错误文案含『连续』『窗口失败』」与 L640「不是 `ErrInsufficientWindows`」 | ⚠️ **决定性**：换成行为断言**不是削弱，是增强**（检测力 0 → 有）。见 §2.1 |

---

## 1. 一句话结论

本批做三件事，按依赖顺序：

1. **生产代码 0 改动**：`internal/benchmark/*.go` 的 6 个生产文件**一行不改**（含 `serveMaxConsecutiveWindowFailures` 与 `metricNames` 的定义位置）。**本批不新增任何导出符号、不加任何访问器。**
2. **迁 1 个测试文件**：`internal/benchmark/serve_benchmark_real_test.go`（711 行 / 6 个 `Test`）→ 新建 `tests/benchmarkwiring/`，**逐字搬运 + 只加包前缀**。
3. **处理 2 个未导出符号，两条互不相同的路**：
   - `metricNames`（测试辅助）→ 按 P1c `fixedSearcher` 解法：**原处保留 + 迁移包内复制一份**（3 个消费文件里只有 1 个迁出 ⇒ **0 个消费点需要改**）。
   - `serveMaxConsecutiveWindowFailures`（生产常量）→ **不改生产 API**，改成**行为断言**：把上限值钉在生产代码自己产出的错误文案 `连续 3 个采样窗口失败` 上；并把「`Windows > 上限`」这条零检测力的断言换回调用方自己的 `realServeRounds`。

依赖边 **1 → 0**，文本违规 **0 → 0**（本来就是 0）。

---

## 2. ★ 未导出符号的处理（本批核心，两个符号两个唯一方案）

### 2.1 `serveMaxConsecutiveWindowFailures`（生产常量）→ **不改生产 API，改行为断言**

#### 2.1.1 先回答「能否从包外观测它的效果」——**能，而且现在就有可观测面**

生产代码在到达上限那一刻自己把计数写进了错误文案（`serve_benchmark.go:586-588`）：

```go
if reason := windowFailureReason(load); reason != "" {
    consecutive++
    out.degraded = append(out.degraded, ...)
    if consecutive >= serveMaxConsecutiveWindowFailures {
        return out, fmt.Errorf("连续 %d 个采样窗口失败（第 %d 个起），中止本候选：%s", consecutive, i-consecutive+1, reason)
    }
    continue
}
```

`consecutive` 在**第一次**满足 `>= 上限` 时立即返回 ⇒ 该 `%d` 的值**恒等于上限本身**。因此：

```go
strings.Contains(runErr.Error(), "连续 3 个采样窗口失败")   // 上限 = 3 的包外观测
```

是**纯外部、零生产改动、由生产代码产出**的判据。本场景下它必然成立：`TestRealServeClientUnreachableAbortsSampling` 刻意不建任务网络，客户端容器打不到 serve，`windowFailureReason` 每个窗口都返回原因（L628-631 的注释已把这条口径钉死），连续 3 次在第 3 个窗口命中上限。

#### 2.1.2 为什么**不**导出、**不**加访问器

| 候选方案 | 否决理由（逐条） |
|---|---|
| 导出 `ServeMaxConsecutiveWindowFailures` | **新导出符号的消费点只有迁出的这一个测试文件**（实测：生产侧 2 处引用都在 `serve_benchmark.go` 包内；全仓无第三方消费者）⇒ 违反 `AGENTS.md`「不得只为测试导出生产 API」。**这正是 P1c 否掉给 `pinnedPracticalEffects` 加访问器的同一判据**（P1c §0.1：「所有非测试引用都在 engine.go 内部」） |
| 加一个 `func MaxConsecutiveWindowFailures() int` 访问器 | 同上，且更差：它为测试而把「实现细节」抬成公开契约，将来调参要过 API 稳定性审查 |
| 把用例留在包内（P1c 对 `pinnedPracticalEffects` 的最终选择） | **在本批不可用**：整个文件造边，留原地 = 边清不掉。P1c 那个先例的前提是「该文件不造边」，前提不成立 |
| 在迁移包里复写一个 `= 3` 的常量 | 会引入**第二份事实来源**：生产调 3→4 时它静默过期，而它唯一的作用就是断言（漂移后断言反向失效——正是简报要避免的形态）。**注意**：如果同时保留错误文案断言，漂移会变红（可接受）；但仅靠局部常量则完全失去意义。⇒ 直接不要这个常量 |

**唯一方案：删除该符号在迁移文件里的全部 5 处代码引用，改用「生产错误文案 + 调用方自己的 `Rounds`」两条可观测判据。**

#### 2.1.3 逐处改法（唯一方案，行号为迁移前原文行号）

| # | 原行 | 原文 | 改为 |
|---|---|---|---|
| 1 | L648 | `if summary != nil && summary.Windows > serveMaxConsecutiveWindowFailures {` | `if summary != nil && summary.Windows > realServeRounds {` |
| 2 | L650 | `serveMaxConsecutiveWindowFailures, summary.Windows)` | `realServeRounds, summary.Windows)` |
| 3 | L663 | `serveMaxConsecutiveWindowFailures, summary.Windows)`（`Logf` 实参） | `realServeRounds, summary.Windows)` |
| 4 | L609 | `// 因为 serveMaxConsecutiveWindowFailures(3) ≤ minServeRounds(3)：…` | `// 因为连续失败上限 3（生产侧 serveMaxConsecutiveWindowFailures，未导出）≤ minServeRounds(3)：…` |
| 5 | L644 | `//   连续失败上限是 serveMaxConsecutiveWindowFailures(3)，Rounds 也是 3 ⇒ 引擎必须**跑满` | `//   连续失败上限是 3（同上，未导出），Rounds 也是 3 ⇒ 引擎必须**跑满` |
| 6 | L643-647（注释尾） | `// 断言改成「不超过连续失败上限」，并显式允许取等号。` | `// 断言改成「不超过 Rounds（= 调用方自己的采样窗口数）」，并显式允许取等号。` |

**第 7 处是新增（本批唯一的活判据），插在 L651 的 `}` 之后**——它替换掉被改弱的 L648 那条「结构性恒真」的上界，全文如下（可直接落地）：

```go
	// ★ 连续失败上限值的**可观测口径**（P1d）。
	//
	// serveMaxConsecutiveWindowFailures 是 internal/benchmark 的未导出生产常量，
	// 迁出本包后不可访问；而它的消费点只有本测试文件 ⇒ 为它导出/加访问器
	// 违反 AGENTS.md「不得只为测试导出生产 API」（判据同 P1c 对 pinnedPracticalEffects 的否决）。
	//
	// 它的值可以从**包外**观测：生产代码在中止时把计数写进了错误文案
	// （internal/benchmark/serve_benchmark.go 的 fmt.Errorf("连续 %d 个采样窗口失败…")），
	// 而那个 %d 在到达上限的那一刻恰等于上限本身。日志/事件里用户看到的也是这句。
	//
	// 注意：本断言把上限值钉死 —— 生产把 3 调成别的值时它会红，这是**期望**：
	// 口径变了就必须有人重审这条用例（而不是让它静默跟着变）。
	if !strings.Contains(runErr.Error(), "连续 3 个采样窗口失败") {
		t.Fatalf("中止应产生「连续 3 个采样窗口失败」（连续失败上限的可观测口径），实际: %v", runErr)
	}
```

> **为什么允许在注释里保留符号名**：注释不是 Go 标识符，不构成包边界障碍（P1c §0.1 已实证同一情形）。保留它是**审计线索**——后来人能顺着名字回到 `internal/benchmark/serve_benchmark.go:87-91` 读到「为什么取 3」的完整推理。删掉名字会让这条推理断链。

#### 2.1.4 为什么这是**增强**而不是降低断言强度（必须写进 PR 描述）

- 改前：`Windows > 3`。因 `Windows ≤ spec.Rounds = 3`，该断言**永假**（0 检测力）。
- 改后：
  - 文案断言「连续 **3** 个采样窗口失败」——能抓「上限被改成 4」（文案变 4 ⇒ 红）与「连续失败分支被删/被绕过」（文案不出现 ⇒ 红）；
  - `Windows > realServeRounds` 保留为廉价哨兵（今天恒假，但一旦引擎加「补跑」逻辑就会活）。
- **净效果：检测力从 0 变为「能抓上限值与分支存废」。**

### 2.2 `metricNames`（测试辅助）→ **原处保留 + 迁移包内复制一份**

#### 2.2.1 先回答「迁移后包内还有多少文件消费它」

| 消费文件 | 判定 | 迁移后 |
|---|---|---|
| `serve_benchmark_test.go`（8 处调用 + 定义处 L910） | **留**（§3.2 #14） | 消费 |
| `serve_probe_target_test.go`（1 处，L217） | **留**（§3.2 #15） | 消费 |
| `serve_benchmark_real_test.go`（2 处，L198/654） | **迁** | 需要一份 |

⇒ **3 个消费文件里只有 1 个迁出 ⇒ 走「复制一份 + 原处保留」，0 个调用点需要改**（调用点写的是 `metricNames(x)`，不带包前缀；`benchmark.` 前缀只出现在**副本的定义**里）。

#### 2.2.2 定案：副本放哪、原定义动不动

| 决策 | 唯一方案 | 理由 |
|---|---|---|
| 副本位置 | `tests/benchmarkwiring/helpers_test.go`（与 P1c 的 `tests/optimizerwiring/helpers_test.go` 同名同位） | 新包的唯一非测试辅助文件，名字即寓意 |
| 原定义 | **原地不动**（`internal/benchmark/serve_benchmark_test.go:909-917`） | 留下侧仍有 2 个消费者。**不**新建 `internal/benchmark/test_helpers_test.go`：P1c 建 `searcher_stub_test.go` 的**唯一触发条件**是「定义文件本身会被迁走」；这里定义文件留下，抽文件只是无收益 churn，且会把纯搬迁 diff 与结构调整混在一起（P1c §2.1 的范围纪律） |
| 副本内容 | **逐字复制函数体**，唯一差别是参数类型写 `map[string]*benchmark.MetricStats` | 漂移风险由「9 行零逻辑」兜住（与 P1c §4.2 同一论据） |
| 函数注释 | **逐字照抄，包括那句不准确的「排序后再返回」** | 实测实现**没有 sort**（`for name := range metrics { names = append(...) }`），注释与实现不符。修正注释会让两份副本不一致（破坏「逐字一致便于 diff 核对」这条性质），而修正与否对 P1d 目标零影响 ⇒ **不改**，登记为遗留 **R7** |

副本全文（可直接落地）：

```go
package benchmarkwiring

import "rsi-platform/internal/benchmark"

// metricNames 与 internal/benchmark/serve_benchmark_test.go:910 的定义**逐字一致**，
// 唯一差别是 MetricStats 需要写 benchmark. 前缀（包边界）。
//
// # 为什么本包要自带一份（P1d）
//
// 它的消费点被 P1d 的「Core / 产品接线」切分拆到了两侧：
//
//	留在 internal/benchmark 的 2 个测试文件（serve_benchmark_test.go 8 处、
//	  serve_probe_target_test.go 1 处）
//	迁到 tests/benchmarkwiring 的 1 个文件（serve_benchmark_real_test.go 2 处）
//
// Go 的测试符号不能跨包引用，所以「放在一侧、另一侧 import」不可行 ⇒ 两侧各持一份。
// 与 P1c 的 fixedSearcher 同一手法（见 docs/governance/p1c-design.md §4）。
//
// 原定义住在 serve_benchmark_test.go 里而不是独立文件：它的定义文件**不迁出**，
// 抽出独立文件只增加 churn。若将来 serve_benchmark_test.go 需要迁出，
// **先**把本函数抽到 internal/benchmark/test_helpers_test.go 再迁（否则会一带两断）。
func metricNames(metrics map[string]*benchmark.MetricStats) []string {
	names := make([]string, 0, len(metrics))
	for name := range metrics {
		names = append(names, name)
	}
	return names
}
```

---

## 3. 逐文件分类（18 个文件，逐条给证据）

### 3.1 判据（沿用 P1c §3.1，一字不改）

**J1（内容判据）** 断言/夹具里出现**具体产品名**、**产品适配器 ID** 或**产品专属载体**（钉住的镜像引用、内置程序 ID）⇒ 验的是产品 ⇒ **迁出**。
**J2（结构判据）** 用例**必须**有真实 Adapter 实例才能成立（真实 `Start`/`Stop`、真实进程执行、真实容器）⇒ **迁出**。
**J3（可行性判据）** 若文件依赖**包内未导出符号**，则不能整体迁出 ⇒ 走「留 + 改桩」或「拆」。
优先级：**J3 > J2 > J1**。

**本批 J3 的实测结论（关键，决定它不阻断迁移）**：J3 **命中**（2 个未导出符号、7 处引用），但**可在目标包内消解**：`metricNames` 可逐字复制（9 行零逻辑），上限常量可用生产错误文案观测（§2.1）。这与 P1b 的 J3 情形（`programDef` / `r.tasks` / `r.execute` **无法**在 `tests/` 内重建）本质不同 ⇒ **J3 不构成「必须留原地」**。

**J2 的实测支撑**：迁出文件的整条链都是生产实现——`jsadapter.New()` 的真实 `Start`/`Stop`、`adapter.EnsureEvalNetwork` 建真任务网络、真实容器名与宿主端口、`adapter.ResolveLoadgen` 解析真实 linux 压测器产物、`adapter.RunLoadWindow` 真打流量。改用中性桩 = 手搓其中 5 环 ⇒ 违反 AGENTS.md 规则 3b（「夹具能造生产链的就不要手搓」），且断言会「变绿但失效」（P1b R1）。**本批零新桩。**

**J1 的实测支撑（产品载体逐处）**：

| 行 | 载体 | 性质 |
|---|---|---|
| L47 | `realServeNodeImage = "docker.1ms.run/library/node:20-alpine"` | 钉住的镜像引用（与 `programs.go:255` 逐字一致） |
| L51 | `realServeProgramID = "js-serve-demo"` | 内置程序 ID（产品载体） |
| L107 | `os.Stat(filepath.Join(dir, "index.js"))` | 载体源码入口 |
| L124 | `"entry": "index.js"` | 程序声明镜像 |
| L129 | `"uv_threadpool_size": 4` | 运行期专属参数（js 适配器维度） |
| L161 | `AdapterID: "js-adapter"` | 产品适配器 ID |

> `realServeClientImage = "alpine:latest"`（L49）是**通用**客户端镜像，不单独构成 J1；但它随文件一起走。

### 3.2 逐文件结论表

| # | 文件 | 行数 | 违规 | 造边 | 判定 | 落地 |
|---|---|---:|---:|---|---|---|
| 1 | `benchmark.go` | 273 | 0 | — | **留**（生产，零改动） | — |
| 2 | `benchmark_test.go` | 166 | 0 | — | **留**（J1/J2 均不成立） | — |
| 3 | `correctness_reason_test.go` | 43 | 0 | — | **留** | — |
| 4 | `f2_correctness_cost_scope_test.go` | 98 | 0 | — | **留** | — |
| 5 | `load_matrix.go` | 470 | 0 | — | **留**（生产） | — |
| 6 | `load_matrix_runner.go` | 243 | 0 | — | **留**（生产） | — |
| 7 | `load_matrix_test.go` | 823 | 0 | — | **留** | — |
| 8 | `matrix_aggregate_test.go` | 254 | 0 | — | **留** | — |
| 9 | `mode.go` | 96 | 0 | — | **留**（生产） | — |
| 10 | `mode_test.go` | 161 | 0 | — | **留**：L60-61 的 `node:20-alpine` / `alpine:3` 是**通用镜像串**（非钉住引用、非 adapter ID）；用例验的是 mode 解析，纯结构断言 | — |
| 11 | `no_domain_words_test.go` | 250 | 0 | — | **留**：包内自守卫（领域词黑名单）；`scanDomainWords` **跳过 `*_test.go`**，故本批迁出后其扫描面只少 1 个被跳过的文件 ⇒ **零影响** | — |
| 12 | `serve_benchmark.go` | 1345 | 0 | — | **留**（生产，**零改动**；`serveMaxConsecutiveWindowFailures` 定义不搬不改） | §2.1 |
| 13 | `serve_benchmark_real_test.go` | **711** | 0 | ✓ `jsadapter` | **迁**（J1 + J2；J3 已可消解） | `tests/benchmarkwiring/` |
| 14 | `serve_benchmark_test.go` | 936 | 0 | — | **留**：零镜像、零 program ID、零 adapter ID；`metricNames` 定义在此，原样保留 | §2.2 |
| 15 | `serve_probe_target_test.go` | 264 | 0 | — | **留**：L53/L93 的 `alpine:latest` 是通用客户端镜像；容器名用引擎自产串 `rsi-serve-p-abcdef01`；两条 P0 缺口的**无 docker 守卫**必须留在 Core 常规测试里跑（文件头 L34-41 已写明理由） | — |
| 16 | `warmup.go` | 117 | 0 | — | **留**（生产；import `internal/warmup`，非禁止目标） | — |
| 17 | `warmup_routing_repro_test.go` | 126 | 0 | — | **留** | — |
| 18 | `warmup_routing_test.go` | 445 | 0 | — | **留** | — |

**计数校验**：18 文件、违规 `0+0+…+0 = 0` ✓（与基线 `internal/benchmark` 无行命中一致）；造边 1 文件 ✓（与 `dependency_edges` 中 `from=internal/benchmark` 恰 1 条一致）。
**真实范围 = 1 迁 + 2 新建 = 新包 3 个文件**（迁 `serve_benchmark_real_test.go`；新建 `doc.go` / `helpers_test.go`），**0 生产改动**。这是 P1a–P1f 六批里**最小**的一批（对比 P1c 13 文件、P1b 18 个违规文件 + 11 个造边文件，见 p1-pre §2 / §4）。

### 3.3 迁出文件的包前缀预算（**以编译器为准，禁止 sed**）

改首行 `package benchmark` → `package benchmarkwiring`，import 块加 `"rsi-platform/internal/benchmark"`，然后 `$GO build ./tests/benchmarkwiring`，**照编译器逐个 undefined 加前缀**。

已实测的**预期**前缀点（**14 处**，仅作对照）：

| 符号 | 代码处 | 行号 |
|---|---:|---|
| `ErrInsufficientWindows` | 1 | L640（**L608/611/661/662 是注释，不加前缀**） |
| `MetricCPUSeconds` | 2 | L195、L209 |
| `MetricStats` | 1 | L216（`metricMean` 的签名） |
| `NewServeEngine` | 6 | L371、L416、L494、L578、L626、L701 |
| `RunSpec` | 1 | L156 **只有右侧类型**：`RunSpec: RunSpec{` → `RunSpec: benchmark.RunSpec{`（**左侧 `RunSpec:` 是嵌入字段名，不许加前缀**） |
| `ServeRunSpec` | 2 | L153（返回类型）、L155（复合字面量） |
| `ServeRunSummary` | 1 | L177（`assertServeMetrics` 参数） |
| **合计** | **14** | |

`adapter.*` / `jsadapter.*` 全部**已带前缀**（原文件本来就是跨包 import）⇒ **0 处改动**。
`metricNames` / `metricMean` / `realServe*` 等调用点**保持裸名**（解析到本包副本/本地定义）。

### 3.4 新建的另外两个文件

| 文件 | 作用 | 关键内容 |
|---|---|---|
| `tests/benchmarkwiring/doc.go` | 包归属判据（照 P1b/P1c 惯例） | 见下方模板 |
| `tests/benchmarkwiring/helpers_test.go` | `metricNames` 副本（§2.2.2 全文） | 9 行 |

`doc.go` 必须写清三件事（**逐条给，不要留给施工者自由发挥**）：

```go
// Package benchmarkwiring 承载「评测引擎接线侧」的产品级验收用例（P1d）。
//
// # 为什么需要这个包
//
// `internal/benchmark` 是 Core 包：守卫要求它不依赖具体适配器子包。本包的用例
// 用**真实 jsadapter + 真 docker + 真压测器产物**验证 serve 评测的网络可达矩阵与
// 失败路径——换成中性桩会把「容器网络语义 / 端口发布 / 内置 DNS / linux 产物选择」
// 这几条被验的性质整体抽空，断言会「变绿但失效」。故按 P1a/P1b/P1c 同一手法迁到
// `tests/` 下（守卫不扫 `tests/`：checkedPackages 不含它、checkedFlatDirs 只有
// internal/adapter）。
//
// # 与 tests/optimizerwiring 的分层口径
//
// 两个包都会 import jsadapter 且都有 RSI_REAL_DOCKER 门禁，边界容易糊。判据是
// **断言的主语**：
//
//	tests/optimizerwiring （P1c）：serve 句柄的**复用**语义——Start 被调用几次、
//	                              Windows == cases × Rounds（主语 optimizer.ServeEvaluator）
//	tests/benchmarkwiring （P1d）：单次评测的**网络可达矩阵与中止分支**——目标地址口径、
//	                              容器/网络残留、连续失败中止、不可比数据不进 Pareto
//	                              （主语 benchmark.NewServeEngine().RunServe）
//
// 举例：`serve_matrix_reuse_real_test.go` 红了要查「一次 serve 有没有被多个 case 复用」；
// 本包的 `TestRealServeNetworkMatrix*` 红了要查「客户端到底能不能按容器名/宿主端口打到 serve」。
//
// # 本包的原则
//
//   - **零新桩**：夹具全是真实 jsadapter + 真实容器 + 真实 linux 压测器；迁移是
//     逐字搬运 + 只加包前缀，不是重写。
//   - **断言强度不得下降**：唯一改动的判据是「连续失败上限」——原断言（Windows > 上限）
//     因 Rounds 与上限同为 3 而结构性恒真、零检测力；迁出后改断言生产错误文案
//     「连续 3 个采样窗口失败」，检测力**上升**（见 docs/governance/p1d-design.md §2.1）。
//   - **RSI_REAL_DOCKER 门禁**：全部 6 条用例在未设置该环境变量时 t.Skip 并写明原因。
//     常规 `go test` 不拉容器；它们**不在 Tier A 的绿灯义务内，但必须能编译**。
package benchmarkwiring
```

---

## 4. 那条依赖边清掉后，产品接线去哪

### 4.1 迁出后产品接线落在 `tests/benchmarkwiring/`

`serve_benchmark_real_test.go` 测的是 **serve 评测真机链路**（网络可达三格 + 两条失败路径 + Linux 占位）。它迁到 `tests/benchmarkwiring/` 后：

| 关注点 | 结论 | 证据 |
|---|---|---|
| `../../bin`（L81）是否失效 | **不失效**。`internal/benchmark` 与 `tests/benchmarkwiring` **同为仓库根下第 2 层目录** ⇒ `filepath.Join("..","..","bin")` 的**语义逐字不变** | `pwd` 深度一致；P1c 已在 `serve_matrix_reuse_real_test.go:45-46` 登记同一事实（那次也是 `internal/optimizer → tests/optimizerwiring`） |
| `../../examples/js-demo`（L103）是否失效 | **同上，不失效** | 同上 |
| 是否有 `testdata` 依赖 | **无**（`grep -n testdata` 无命中） | — |
| `RSI_REAL_DOCKER` 门禁是否失效 | **不失效**：`t.Skip` 与 `t.Setenv(adapter.LoadgenDirEnv, binDir)` 都是 `testing` 自带能力，与包位置无关 | 实测 6 条 SKIP 在迁出前就存在 |
| 断言强度 | **不变**（除 §2.1 的 1 处**增强**） | §2.1.4 |

### 4.2 与 P1c 的 `tests/optimizerwiring/serve_matrix_reuse_real_test.go` 有没有重叠

**部分重叠，但不重复。** 逐维对照：

| 维度 | P1c `serve_matrix_reuse_real_test.go` | P1d 迁入文件 | 是否重复 |
|---|---|---|---|
| 断言主语 | `optimizer.ServeEvaluator.Evaluate` | `benchmark.NewServeEngine().RunServe` | **否** |
| 被测性质 | 「一条句柄被多个 matrix case 复用」：`Start` 调用次数 == 1、`Windows == cases × Rounds` | 「客户端能不能打到 serve」：目标地址口径（容器名 vs `127.0.0.1:HostPort`）、任务网络入网、残留回收 | **否** |
| 失败路径 | 无（只验成功复用） | 有 3 条（serve 中途崩溃 / 客户端不可达 / local×docker 明确拒绝） | **否（互补）** |
| 载体程序 | `js-serve-demo`（L156） | `js-serve-demo`（L51） | 是（同载体，正常） |
| 客户端镜像 | `alpine:latest` 系 | `alpine:latest` | 是（通用镜像，正常） |
| 门禁 | `requireRealDockerForMatrix`（L114） | `requireRealServeDocker`（L64，迁入） | **是（各自一份实现）→ 登记 R6，本批不合并** |
| 容器扫描助手 | `containerNameOf` / `waitUntilNoContainer` / `mustDockerOutput`（L295-326） | `serveContainerNames` / `assertContainerGone` / `mustDocker`（L228-263） | **是（各自一份）→ 同上 R6** |

> **为什么不去重**：跨包合要建一个共享测试辅助包（如 `tests/wiringtest`）供两个 wiring 包 import。那会把「测试助手」抬成被两个包依赖的模块，收益（省 60 行）远小于成本（一次抽象 + 两个包对它的耦合），且与 P1c §4.2 否掉 `internal/optimizertest` 的判据同型。**登记遗留，不做。**

### 4.3 迁移后的包拓扑

```mermaid
graph LR
    subgraph Core["Core（守卫扫描域）"]
        BM["internal/benchmark<br/>（迁移后：生产 6 + 测试 11）"]
    end
    subgraph Exempt["非 Core（守卫不扫）"]
        BW["tests/benchmarkwiring<br/>（新，P1d）"]
        OW["tests/optimizerwiring<br/>（P1c）"]
        CW["tests/controlplanewiring<br/>（P1b）"]
        AW["tests/adapterwiring<br/>（P1a）"]
    end
    subgraph Prod["具体产品"]
        JS["internal/adapter/jsadapter"]
        RA["internal/adapter/rustadapter"]
        SR["internal/adapter/starrocks"]
        GOA["internal/adapter/goadapter"]
        BAT["internal/adapter/bootstrap"]
    end
    BW --> BM
    BW --> JS
    OW --> BM
    OW --> JS
    OW --> RA
    OW --> SR
    OW --> GOA
    AW --> SR
    CW --> BAT
    BM -. "顶层 internal/adapter（合法）" .-> BM
```

**关键**：`tests/` 不在 `checkedPackages`（`naming.go:35-46`）也不在 `checkedFlatDirs`（`naming.go:59`）⇒ 既不被文本扫描、也不作为依赖边起点 ⇒ `BW → JS` **不进守卫账本**（P1c §5.4 已实证同一条）。
**唯一减少的边**：`BM → JS`（kind=test）——因为造边文件从 `internal/benchmark/` 里消失了。

---

## 5. 跨批联动

### 5.1 生产侧：**零连带**（本批生产改动 = 0 行）

`internal/benchmark` 的**生产 API 一行不变**（不导出、不加访问器、不改签名）⇒ 全部下游零影响。实测下游 import 面：

| 下游 | 生产 importer | 测试 importer | 本批影响 |
|---|---:|---:|---|
| `internal/agent` | 4（`agent.go` / `checkpoint.go` / `experiment_memo.go` / `serve_eval.go`） | 23 | **无** |
| `internal/controlplane` | 7（`contract_hash_v2.go` / `dto.go` / `experiment_dispatcher_production.go` / `job_spec_source.go` / `program_handler.go` / `programs.go` / `runner.go`） | 10 | **无** |
| `internal/optimizer` | 6（`engine.go` / `evaluator.go` / `resource_notice.go` / `serve_evaluator.go` / `significance.go` / `skip_classify.go`） | 12 | **无** |
| `internal/replay` | 2（`artifact.go` / `executor.go`） | 4 | **无** |
| `internal/worker` | 5（`adapter_identity.go` / `dispatcher.go` / `executor.go` / `job.go` / `remote_failure.go`） | 8 | **无** |
| `internal/adapter/jsadapter` | 0 | 2（`run_nodeoptions_test.go` / `serve_eval_real_test.go`） | **无** |
| `internal/adapter/starrocks` | 0 | 1（`compaction_bench_test.go`） | **无** |
| `tests/*`（四个 wiring 包 + 根 `tests`） | 0 | 17（`controlplanewiring` 4 / `optimizerwiring` 8 / 根 `tests` 5） | **无**（`tests/optimizerwiring` 只消费导出 API，未变） |
| **合计** | **24** | **77** | **101 个 import 点全部零影响** |

> 这是「生产零改动」的直接红利。与 P1b（必须动 `programDef` 装配、逐条核对外契约）处境完全不同。
> **反向**（产品 → Core）是允许方向：产品本就可以 import Core。本批不动它。

### 5.2 测试侧：只有「本批内」的连带，全部已登记

| 连带 | 是否属本批 | 处置 |
|---|---|---|
| `metricNames` 定义留在 `serve_benchmark_test.go`，迁出文件需要一份 | **是** | §2.2（复制，0 调用点改） |
| `serveMaxConsecutiveWindowFailures` 不可访问 | **是** | §2.1（行为断言，0 生产改动） |
| 迁出文件内 7 个 benchmark 符号需加 `benchmark.` 前缀（14 处） | **是** | §3.3（编译器驱动） |
| `TestRealServe*` 6 条从 `./internal/benchmark` 的 PASS/SKIP 账本移到 `./tests/benchmarkwiring` | **是** | §6.4（**恒等式**验收，不是不等式） |
| `no_domain_words_test.go` 的扫描面少 1 个文件 | **否**（`scanDomainWords` 跳过 `*_test.go`） | 无需动作 |
| `tests/optimizerwiring/serve_matrix_reuse_real_test.go` import 了 `benchmark` | **否**（只消费导出 API） | 仍须 `go vet ./tests/optimizerwiring` 确认（§6.5） |

### 5.3 P1e / P1f 的边账（本批后应剩 4 条，与 p1-pre §4 逐条吻合）

| 剩余边 | 归属 |
|---|---|
| `internal/agent → internal/adapter/jsadapter` | **P1e** |
| `internal/agent → internal/adapter/rustadapter` | **P1e** |
| `internal/worker → internal/adapter/bootstrap` | **P1f** |
| `internal/worker → internal/adapter/goadapter` | **P1f** |

⇒ `5 − 1 = 4` ✓，且剩余 4 条与 P1-pre §4「P1e 2 + P1f 2」**完全一致**，无跨界错账。

---

## 6. 验收判据（可机械执行）

前置（**每次**都要带，否则 `gofmt` 会 `command not found`）：

```bash
cd /Users/zmb/study/RSIPlateform
GO=/Users/zmb/rsi-toolchain/go/bin/go
gofmt_=/Users/zmb/rsi-toolchain/go/bin/gofmt
export CGO_ENABLED=0
```

### 6.1 本目录违规 = 0（已经是了，给命令）

```bash
$GO run ./internal/governance/corehygiene/cmd/corehygiene --by-file 2>/dev/null \
 | awk -F'\t' 'NR>1 && $2 ~ /^internal\/benchmark\// {s += $3+$4+$5} END {print "P1d违规=" s+0}'
```
**期望**：`P1d违规=0`（零行时 `s+0` 保证输出 `0`，不是空串）。
> TSV 列序是 `kind / path / ident / comment / string`（实测表头在第 23 行 `# kind\tpath\tident\tcomment\tstring`，数据行形如 `TEST\tinternal/global/audit_test.go\t0\t5\t13`）；`$3+$4+$5` 与列序无关，求和可靠。
> 附加直证：`$GO run ... --by-file 2>/dev/null | grep -c 'internal/benchmark/'` **期望 0**。

### 6.2 `from=benchmark` 的依赖边 = 0

```bash
# ① 直接证据（比看总数硬：把「1 条边」落到「零 import」）
grep -rn 'rsi-platform/internal/adapter/' internal/benchmark/ \
 | grep -v 'rsi-platform/internal/adapter"' | grep -v 'adapter/sourceutil'
echo "grep_exit=$?"        # 期望：无输出，grep_exit=1

# ② 守卫账本口径
python3 - <<'PY'
import json
d=json.load(open('docs/governance/core-hygiene-baseline.json'))
print("benchmark 边 =", sum(1 for e in d['dependency_edges'] if e['from']=='internal/benchmark'))
PY
# 期望：benchmark 边 = 0
```
> `internal/adapter`（顶层包）是**允许**目标（`deps.go:isForbiddenTarget` 只禁 `internal/adapter/bootstrap` 与 `internal/adapter/<sub>`，`sourceutil` 除外）。这就是为什么 **16 处** import 顶层 `internal/adapter` 却只产生 1 条边。

### 6.3 守卫总数字：**98 → 98**（违规不变），**5 → 4**（边 −1）

```bash
$GO run ./internal/governance/corehygiene/cmd/corehygiene | grep 'status='
```
**期望（逐字）**：
```
status=PASS  基线违规=98  当前违规=98  基线依赖边=4  当前依赖边=4
```
**自己验算**：
- 违规：`98 − 0 = 98` ✓（本批迁出文件**本来 0 违规**；迁出后 `internal/benchmark` 仍 0 行命中 ⇒ 总数不变）
- 边：`5 − 1 = 4` ✓（唯一减少 = `internal/benchmark → internal/adapter/jsadapter`，`fingerprint=ecbfe1f08598ef81`）
- 口径指纹仍须是 `9917e827358cac4f`（本批不动 `checkedPackages`/`checkedFlatDirs`）⇒ 不会报 `ErrDirDigestMismatch`

> ⚠️ **本批是六批里唯一「违规数不变、只减边」的一批**。报告里不许写「违规清零」——它本来就是 0。

### 6.4 测试计数：**恒等式**（不是不等式）

**迁移前基线（口径：`go test -v` 的 `^=== RUN` 顶层计数 / `^--- PASS` / `^--- SKIP`，实测 `f77b768`）**：

| 包 | 顶层 RUN | PASS | SKIP | FAIL | 用时 |
|---|---:|---:|---:|---:|---|
| `./internal/benchmark` | **119** | **113** | **6** | 0 | ok 44.784s |

> 口径注：`^=== RUN   Test` 会**同时**数到 8 条子用例（形如 `=== RUN   TestParent/子名`），所以「顶层 RUN」须用 `^=== RUN   [^/]+$`（= 119）；子用例 8 条对应 8 条缩进 `    --- PASS`，两者抵消后 `119 = 113 PASS + 6 SKIP` ✓。
> **6 条 SKIP 的身份已核实**：全部且仅来自本批迁出的 6 个 `TestRealServe*`。

**迁移后期望（恒等）**：

| 包 | 顶层 RUN | PASS | SKIP | 恒等式 |
|---|---:|---:|---:|---|
| `./internal/benchmark` | **113** | **113** | **0** | 119 − 6 = 113 |
| `./tests/benchmarkwiring` | **6** | **0** | **6** | 0 + 6 = 6 |
| **两侧合计** | **119** | **113** | **6** | **= 迁移前逐项相等** |

```bash
# 命令（两侧各跑一遍，口径统一）
$GO test ./internal/benchmark -count=1 -v   2>&1 | grep -cE '^=== RUN   [^/]+$'   # 期望 113
$GO test ./internal/benchmark -count=1 -v   2>&1 | grep -c '^--- PASS'            # 期望 113
$GO test ./internal/benchmark -count=1 -v   2>&1 | grep -c '^--- SKIP'            # 期望 0
$GO test ./tests/benchmarkwiring -count=1 -v 2>&1 | grep -cE '^=== RUN   [^/]+$'  # 期望 6
$GO test ./tests/benchmarkwiring -count=1 -v 2>&1 | grep -c '^--- SKIP'           # 期望 6
$GO test ./tests/benchmarkwiring -count=1 -v 2>&1 | grep -c '^--- FAIL'           # 期望 0
```

**为什么这里用恒等而不是「≥ 基线」**：P1c 迁走的是 18 条**有效 PASS**，单包 PASS 必然下降，只能用合计 `≥`。本批迁走的 6 条**全部是 SKIP**（常规运行下本来就什么都不验）⇒ **每一格都必须逐项相等**。任何一格不等都说明「搬丢/搬重/顺手改了断言」，直接判 FAIL。

**逐条核对 6 个用例名都在新包（缺失任一 = 搬丢）**：

```bash
for n in TestRealServeNetworkMatrixDockerToDocker TestRealServeNetworkMatrixDockerToLocal \
         TestRealServeNetworkMatrixLocalToDockerIsRejected TestRealServeAbortsWhenServeDiesDuringSampling \
         TestRealServeClientUnreachableAbortsSampling TestRealServeOnLinuxHost; do
  grep -rq "^func $n(" tests/benchmarkwiring/ && echo "OK   $n" || echo "MISS $n"
done   # 期望 6 行全 OK
grep -c '^func Test' internal/benchmark/serve_benchmark_real_test.go 2>/dev/null || echo "0(已不存在，正确)"
```

### 6.5 Tier A：确定性测试（必须全绿）

```bash
$GO build ./...                                        # exit 0
$GO vet ./internal/benchmark ./tests/benchmarkwiring    # exit 0
$GO test ./internal/benchmark -count=1                  # 期望 ok，113 PASS / 0 SKIP
$GO test ./tests/benchmarkwiring -count=1               # 期望 ok，0 PASS / 6 SKIP（不走差分）
$GO test ./tests/optimizerwiring -count=1               # 期望 ok（它 import benchmark；对照基线 ok 6.092s）
$GO test ./internal/adapter/jsadapter -count=1          # 期望 ok（迁移文件的被测适配器；对照基线 ok 3.802s）
$GO test ./internal/adapter -count=1 -skip 'TestDockerExecutorRealTimeout'   # 期望 ok（对照基线 ok 27.429s）
$GO test ./tests -count=1 -run TestNoProductNamesInCoreHygiene               # 期望 ok（对照基线 ok 0.593s）
```

| 项 | 期望 |
|---|---|
| **门禁用例名** | `TestNoProductNamesInCoreHygiene`（`tests/core_hygiene_test.go:26`，已实测）。CLI 提示里的 `TestNoProductNamesInCore` 是**过期文案**，跑它会匹配 0 条并**静默通过**（假绿） |
| **门禁层次（规则 6 第 2 层）** | 门禁扫 `internal/`，**与 `tests/*wiring` 是否存在无关** ⇒ 它守的是「违规不复发」，**不守**「迁走的断言有没有人跑」 |
| **docker 用例** | 6 条由 `RSI_REAL_DOCKER=1` 门禁，常规 `t.Skip`，**不在 Tier A 的绿灯义务内**，但**必须能编译**（由 `go vet ./tests/benchmarkwiring` 保证） |
| **starrocks compaction 抖动源** | 本批**不触碰**，无需跑 `./internal/adapter/starrocks`。若某次全量回归必须跑，沿用 P1b 的 skip 清单：`-skip 'TestBenchmarkCompactionMode\|TestValidateCorrectnessCompactionMode\|TestBenchmarkEngineCompactionMode\|TestBenchmarkStaticModeUnaffectedByCompactionKeys\|TestStarRocksValidateCorrectness'` |
| **`make test`** | **不是可用的门禁**（AGENTS.md 规则 6b：`pulsar` 的 `TestPulsarValidateCorrectness` 与 `agent` 的 `TestSourceCandidateBlockedWhenDeclaredDependencyMissing` 是真实依赖用例，干净检出必红）。Tier A 一直是**手挑包** |

### 6.6 构建 / vet / gofmt

```bash
$gofmt_ -l internal/benchmark/            # 期望：无输出（基线就是干净的，见 §0.1）
$gofmt_ -l tests/benchmarkwiring/         # 期望：无输出
$GO vet ./tests/benchmarkwiring           # exit 0
```
> 与 P1c 不同：本批**没有**既有格式漂移要顺带修，diff 里不该出现任何纯格式改动。若出现，说明施工者动了不该动的文件。

### 6.7 判据活性（规则 3）：本批**不新增**守卫代码，只需证明既有守卫对这批**活着**

本批**没有**新增任何守卫（文本扫描与依赖边扫描自动覆盖）。但必须证明「既有守卫会抓到本批这类回退」：

```bash
# (a) 文本守卫活性：往 benchmark 生产注释里塞产品词 → 必须 FAIL
#     临时改 internal/benchmark/serve_benchmark.go 的某条注释加入「StarRocks」，然后：
$GO run ./internal/governance/corehygiene/cmd/corehygiene | grep -E 'status=|新增'
# 期望：status=FAIL，且 added 里出现 internal/benchmark/serve_benchmark.go（token=starrocks）
# 改回后必须重新 PASS。
# ★ 若塞回去仍然 PASS ⇒ 守卫或口径失效，立即停下排查（不要继续改代码）。

# (b) 依赖边守卫活性：把产品 import 加回留下的测试文件 → 必须 FAIL 且新增 1 条边
#     临时在 internal/benchmark/serve_probe_target_test.go 里加
#     `_ "rsi-platform/internal/adapter/jsadapter"`，然后：
$GO run ./internal/governance/corehygiene/cmd/corehygiene | grep -E 'status=|依赖边'
# 期望：status=FAIL，新增 1 条 internal/benchmark → internal/adapter/jsadapter 的边。
# 改回后必须重新 PASS。

# (c) 迁移没有退化成「空断言」：新包必须仍在用真实 jsadapter
grep -c 'internal/adapter/jsadapter' tests/benchmarkwiring/*.go
# 期望：serve_benchmark_real_test.go = 1
grep -rn 'jsadapter.New()' tests/benchmarkwiring/*.go | wc -l
# 期望：与迁移前 internal/benchmark/serve_benchmark_real_test.go 中同名调用次数一致（逐字搬运，不是重写 = 迁前计数）
```

### 6.8 基线（shrink-only + 同 commit）

```bash
RSI_COREHYGIENE_UPDATE=1 $GO test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly -v
grep -c '"path"' docs/governance/core-hygiene-baseline.json   # 期望 98（不变）
grep -c '"from"' docs/governance/core-hygiene-baseline.json   # 期望 4（原 5）
git status --porcelain docs/governance/core-hygiene-baseline.json   # 期望空（已随 commit 落地）
```
- `added` 非空时该命令会直接 `Fatal` 拒写 ⇒ **它同时是「没有新增违规/新边」的判据**。
- `files_scanned` 会从 **486 → 485**（迁出的文件原本在扫描域内，新包不在）。这只是 KPI 展示字段（`check.go` 仅判 `<=0` 无效），不是失败条件；regen 会自动更新。

### 6.9 规则 6b：「下次谁还会验」

| 层 | 本批的回答 |
|---|---|
| **对象** | `feat/p1d-benchmark` 的最后一个 commit（`git rev-parse HEAD` 写进结项报告） |
| **层次** | ① 文本扫描（98 违规不变）② 依赖边扫描（5→4）③ 包级测试（§6.4 恒等式）④ 构建/vet/gofmt |
| **口径** | `=== RUN` 顶层计数（`^=== RUN   [^/]+$`）、`^--- PASS`、`^--- SKIP`；`--by-file` 的 `$3+$4+$5` 求和 |
| **执行者** | ⚠️ **仓库零 CI**（无 `.github/workflows`、无 pre-commit hook）。守卫只能人工 `go run`。`tests/benchmarkwiring` 的 6 条会在任何人执行 `go test ./...` 时以 **SKIP** 形式出现（不是 PASS）。**本批的净覆盖损失 = 0**（迁走的 6 条本来就是 SKIP），但「真机链路有没有人跑」与 P1c 同病：**仍需人工 `RSI_REAL_DOCKER=1`** |

---

## 7. 风险与遗留（如实写）

### R1（中）：唯一被改动的断言依赖中文错误文案

`strings.Contains(runErr.Error(), "连续 3 个采样窗口失败")` 把「上限值」钉在生产文案上。文案改了（比如「连续 %d 个采样窗口连续失败」）⇒ 测试红。
**这不是新风险**：同一文件已有 3 处文案断言（L633 `"连续"`+`"窗口失败"`、L637 `"全部失败"`、L488 `"无法访问宿主本地服务"`）。本批只是把「计数」也纳入同一口径。
**对策**：断言注释里写明「这是**刻意的**口径变更闸门」（§2.1.3 #4 的注释模板已含此句）。文案改动时测试红是**正确**行为——判据变了就要人重审。

### R2（低）：`metricNames` 两份同名不同包

**对策**：两份的注释都写清「为什么有两份」+「原定义在哪个文件第几行」（§2.2.2 已给全文）。drift 风险实测为零（9 行零逻辑）。**额外风险已登记**：若将来 `serve_benchmark_test.go` 需要迁出，必须**先**把 `metricNames` 抽成 `internal/benchmark/test_helpers_test.go` 再迁（否则一带两断），这句已写进副本注释。

### R3（中）：`internal/benchmark` 里「手抄 programs.go」的镜像无守卫（**既有问题，本批不修**）

`serve_benchmark_real_test.go:30-34` 的注释声称：

> 「只要 programs.go 改了值而本文件没跟上，用例会因为『配置对不上』而红，不会静默漂移。」

**实测：这句话不成立。** 全文件对 `programs.go` 的引用只出现在注释里（L30、L33），**没有任何断言读取生产声明**。逐字对照确认当前镜像**恰好一致**（`entry=index.js`、`mode_flag=--mode`、`size=100000`、`rounds=5`、`workers=4`、`uv_threadpool_size=4`、runtime `docker.1ms.run/library/node:20-alpine` CPULimit 1、client `alpine:latest`），但一致性**靠人**，不靠断言。

反过来，`programs.go` 那一侧**已有守卫**：`tests/controlplanewiring/programs_test.go:377 TestJSServeDemoProgramDeclared` 经 DTO 钉住 `mode_flag`/`entry`/`size=100000`/`rounds=5`/`WarmupSeconds>=3`/runtime+client 的 `Kind`+`Image`。
⇒ **不对称**：生产侧改了会被 `controlplanewiring` 抓住，测试镜像没跟上**不会被任何用例抓住**。

**本批处置：不做。** 理由：
1. P1d 的纪律是「逐字搬运 + 只加包前缀」，改夹具会破坏 §6.4 的恒等式核对（用例变成「新写的」）；
2. 该镜像不属于 AGENTS.md 规则 3b 禁止的「手搓生产链」——链是真生产链（真 jsadapter + 真容器 + 真压测器），手抄的只有**程序声明的取值**；
3. 修法要引 `internal/controlplane` 进新包（**迁出后不再有环**，这是迁移带来的真实好处），但需要建 registry，属独立小任务。

**→ 完整修法见 §7.1（已写成可落地的规格，登记为独立任务 `P1d-fix`，紧跟 P1d）。**

### 7.1 R3 的完整修法（`P1d-fix` 的施工依据，落地时照抄）

**目标**：把「文档声称的守卫」变成真守卫——让「夹具手抄的程序口径」与「`programs.go` 的生产声明」**任意一侧漂移都会变红**，且**不引入 docker 依赖**（要进默认绿灯）。

#### 7.1.1 为什么只有迁到 `tests/` 之后才写得出

```
internal/benchmark  ──import──▶  internal/controlplane        ✗ 成环
        ▲                                │
        └──────────import───────────────┘
   controlplane 的 7 个生产文件 import benchmark
   （contract_hash_v2.go / dto.go / experiment_dispatcher_production.go /
     job_spec_source.go / program_handler.go / programs.go / runner.go）

tests/benchmarkwiring  ──import──▶  internal/controlplane     ✓ 不成环
   （tests/ 不被任何包 import）
```

`internal/benchmark` 的测试**无法**读 `programs.go` 的声明 ⇒ 迁移前只能手抄，这正是 R3 的成因。
迁到 `tests/benchmarkwiring` 后这条约束消失 ⇒ **「读生产声明做守卫」才第一次可写**。
这是 P1d 迁移的**真实收益**，不只是「把一条边清掉」。

#### 7.1.2 落地内容：新增文件 `tests/benchmarkwiring/builtin_declaration_mirror_test.go`

```go
package benchmarkwiring

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/controlplane"
)

// TestRealServeContextMirrorsBuiltinDeclaration 是 realServeContext 的**漂移守卫**（P1d-fix / R3）。
//
// # 为什么需要它
//
// realServeContext 按内置程序 js-serve-demo 的口径**手工**构造 Context，文件头注释自称
// 「断言构造结果与程序声明一致的部分（镜像 / ContextConfig 关键键）」——但迁移前**没有任何
// 断言真的读过 programs.go**：全文件对它的引用只在注释里（L30、L33）。
// 于是「programs.go 改了值而本文件没跟上就会红」这句话**不成立**，它靠人对照，不靠机器。
//
// # 为什么要堵（不对称的风险方向）
//
// 生产侧已有守卫：tests/controlplanewiring/programs_test.go 的
// TestJSServeDemoProgramDeclared 经 DTO 钉住 mode_flag / entry / size=100000 / rounds=5 /
// WarmupSeconds>=3 / runtime+client 的 Kind+Image。
// 所以风险不是「programs.go 偷偷改」而是：
//
//	programs.go 改 → controlplanewiring 变红 → 有人顺手把**期望值**改绿
//	              → 本文件的镜像留在旧值上，**仍然全绿** ⇒ 夹具与产品声明悄悄分叉。
//
// 本用例让「夹具侧」也直接读生产声明，两侧各错各的都必须红。
//
// # 为什么本用例能存在（P1d 之前不能）
//
// internal/benchmark → internal/controlplane 会成环（controlplane 的 7 个生产文件 import
// benchmark）。tests/benchmarkwiring 不被任何包 import ⇒ 不成环 ⇒ 才第一次可写。详见
// docs/governance/p1d-design.md §7.1.1。
//
// # 门禁
//
// **无 docker 依赖**：只读注册表的结构，不启容器、不发压、不碰 bin/ 产物
// ⇒ 它**进默认绿灯**，常规 `go test ./tests/benchmarkwiring` 就跑得到。
// 与真机用例的分工：真机用例验「链路通不通」，本用例验「夹具口径有没有漂」。
func TestRealServeContextMirrorsBuiltinDeclaration(t *testing.T) {
	// 事实源 ①：生产注册表（programs.go 的 ProgramDecl 经 Composition Root 注入）
	reg := controlplane.NewRegistryWithAdapters(t.TempDir(), t.TempDir(),
		bootstrap.Builtins(), bootstrap.Programs()...)
	decl, ok := reg.ProgramInfo(realServeProgramID)
	if !ok {
		t.Fatalf("内置程序 %q 不存在：realServeProgramID 已失效（要么程序改名，要么本用例该一起删）", realServeProgramID)
	}

	// 事实源 ②：夹具自己手抄出来的 Context / RunSpec（两边独立，比较才有意义）
	ctx := realServeContext("mirror-check", string(adapter.EnvDocker), string(adapter.EnvDocker))
	spec := serveRunSpecFor(t, "mirror-check", ctx.ClientEnvironment(), "")

	// ① 程序身份与适配器 ID
	if ctx.ProgramID != decl.ID {
		t.Errorf("Context.ProgramID = %q，期望与内置程序 ID 一致（%q）", ctx.ProgramID, decl.ID)
	}
	// AdapterID 为空是内置 demo 的历史约定（DTO 会把 Adapter 字段展示成 <id>-adapter），
	// 那种程序不参与 serve 判定，取 Adapter 字段兜底即可。
	wantAdapterID := decl.AdapterID
	if wantAdapterID == "" {
		wantAdapterID = decl.Adapter
	}
	if spec.AdapterID != wantAdapterID {
		t.Errorf("RunSpec.AdapterID = %q，期望 %q（程序声明的适配器）", spec.AdapterID, wantAdapterID)
	}

	// ② ContextConfig 整表比对。
	// 两张表都只放标量（string / int），reflect.DeepEqual 足够。
	// ⚠️ 若将来一侧被 JSON 往返过（int 变 float64）而报警，**不要**放宽成 fmt.Sprint 比对
	// （那会把 "4" 与 4 判成相等，等于放弃守卫）；改成逐键取数后按数值比较。
	if !reflect.DeepEqual(ctx.Configuration, decl.ContextConfig) {
		t.Errorf("Context.Configuration 与内置程序 ContextConfig 不一致（改夹具，不要改期望值）：\n  夹具: %#v\n  声明: %#v",
			ctx.Configuration, decl.ContextConfig)
	}

	// ③ 运行环境：Kind / Image / CPULimit
	// CPULimit 是 cpu_seconds 与 p99 的**共同分母**，漏抄会让跨候选指标不可比（programs.go 有专门注释）。
	if decl.Environments == nil || decl.Environments.Runtime == nil {
		t.Fatalf("内置程序必须声明 Runtime 环境（nil ⇒ ResolveEvalMode 永远回退 once，serve 判定失效）")
	}
	if ctx.Environments == nil || ctx.Environments.Runtime == nil {
		t.Fatalf("夹具在 runtimeKind=docker 时必须构造 Runtime 环境")
	}
	if got, want := ctx.Environments.Runtime.Kind, decl.Environments.Runtime.Kind; got != want {
		t.Errorf("Runtime.Kind = %q，期望 %q", got, want)
	}
	if got, want := ctx.Environments.Runtime.Image, decl.Environments.Runtime.Image; got != want {
		t.Errorf("Runtime.Image = %q，期望 %q（漂了就让真机用例跑在与产品声明不同的运行时上）", got, want)
	}
	if got, want := ctx.Environments.Runtime.CPULimit, decl.Environments.Runtime.CPULimit; got != want {
		t.Errorf("Runtime.CPULimit = %v，期望 %v（cpu_seconds 与 p99 的分母）", got, want)
	}

	// ④ 压测客户端环境
	if decl.Environments.Client == nil || ctx.Environments.Client == nil {
		t.Fatalf("两侧都必须声明 Client 环境（client=docker 才会走任务专属压测网络）")
	}
	if got, want := ctx.Environments.Client.Kind, decl.Environments.Client.Kind; got != want {
		t.Errorf("Client.Kind = %q，期望 %q", got, want)
	}
	if got, want := ctx.Environments.Client.Image, decl.Environments.Client.Image; got != want {
		t.Errorf("Client.Image = %q，期望 %q", got, want)
	}

	// ⑤ 载体源码目录：夹具的 ../../<SourceDir> 必须与声明的 SourceDir 解析到同一个目录。
	// 用 realServeDemoPath() 而不是再写一遍字面量：路径只允许有**一处**事实源。
	if decl.BuildSpec == nil || strings.TrimSpace(decl.BuildSpec.SourceDir) == "" {
		t.Fatalf("内置程序必须声明 BuildSpec.SourceDir（serve 载体复用 examples/js-demo，不复制源码）")
	}
	wantDir := realServeDemoPath(t, decl.BuildSpec.SourceDir)
	gotDir := realServeDemoPath(t, filepath.Join("examples", "js-demo"))
	if gotDir != wantDir {
		t.Errorf("夹具载体目录 %s 与程序声明 SourceDir 解析结果 %s 不一致（两边必须指向同一份源码）", gotDir, wantDir)
	}
	if _, statErr := os.Stat(filepath.Join(wantDir, "index.js")); statErr != nil {
		t.Skipf("examples/js-demo/index.js 不存在（需要完整仓库检出）：%v", statErr)
	}
}
```

#### 7.1.3 落地时必须同时做的 1 处小重构（4 行，行为不变）

从 `realServeDemoDir` 里把「路径计算」抽出来，避免 `examples/js-demo` 出现第三份字面量：

```go
// realServeDemoPath 把程序声明的 SourceDir 解析成绝对路径（相对仓库根，即测试包的 ../../）。
// 消费点：realServeDemoDir（真机用例）、TestRealServeContextMirrorsBuiltinDeclaration（漂移守卫）——
// 两处必须用**同一条**解析规则，否则守卫会替一个没人用的路径背书。
func realServeDemoPath(t *testing.T, rel string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatalf("解析 %s 的绝对路径失败: %v", rel, err)
	}
	return dir
}
```
`realServeDemoDir` 改为 `dir := realServeDemoPath(t, filepath.Join("examples", "js-demo"))`，其余逻辑（`os.Stat(index.js)` + `t.Skipf`）**逐字不动**。

#### 7.1.4 门禁与验收（`P1d-fix` 自己的判据）

| 项 | 期望 |
|---|---|
| 无 docker 依赖 | `unset RSI_REAL_DOCKER; $GO test ./tests/benchmarkwiring -count=1 -run TestRealServeContextMirrorsBuiltinDeclaration` → **PASS（不是 SKIP）** |
| 计数变化 | `tests/benchmarkwiring` 顶层 RUN **6 → 7**，PASS **0 → 1**，SKIP **6 → 6** |
| 变异活性（必须做，规则 3） | ① 把 `programs.go` 的 `size` 改 `100000→100001` ⇒ 本用例**必须红**（改回后绿）；② 把夹具 `realServeContext` 的 `"size": 100000` 改 `100001` ⇒ **必须红**（改回后绿）。两侧各测一次，防「只守一侧」 |
| 守卫账本 | 违规 **98 → 98**、依赖边 **4 → 4** 均不变（`tests/` 不进账本） |
| 覆盖下降 | 无（纯新增用例） |

> ⚠️ 变异②改的是「夹具」，`TestJSServeDemoProgramDeclared` 不会受影响 ⇒ 只有本用例能抓到它，这正好证明它不是重复守卫。

### R4（低，与 P1c R4 相反）：单包 PASS 数**不下降**

P1c 迁走 18 条有效 PASS ⇒ 单包 PASS 下降。本批迁走的 6 条**全部是 SKIP** ⇒ `./internal/benchmark` 的 PASS 数 **113 → 113 不变**，只少 6 条 SKIP 记录。
⇒ **不要**照抄 P1c 的「盯合计 ≥」写法；本批用 §6.4 的恒等式。

### R5（中）：`tests/benchmarkwiring` 无自动执行入口（与 P1c 同病）

仓库**零 CI**；`make test` 在干净检出上必红（AGENTS.md 规则 6b）。新包的 6 条真机用例只有在
`RSI_REAL_DOCKER=1 go test ./tests/benchmarkwiring -v` 时才会真正执行。
**本批净损失 = 0**（迁走前也是 SKIP），但**不许**在结项报告里写「真机链路已验证」——只有 6 条 SKIP 的事实。
**遗留**：补一条 CI（或 pre-commit hook）同时跑 `./tests/...`，与 P1c 的同名遗留合并成一个 task。

### R6（低，登记）：3 个 wiring 包各自一份 docker 门禁/容器扫描助手

`requireRealDockerForMatrix`（optimizerwiring）vs `requireRealServeDocker`（benchmarkwiring，本批迁入）vs `jsadapter/serve_eval_real_test.go` 自带的一份。三份实现语义一致（都检查 `RSI_REAL_DOCKER` + docker CLI + daemon + 镜像存在 + linux 产物）。
**本批不合并**（§4.2 已给理由：抽象成本 > 60 行重复）。**遗留**：与本文件 R7 一起排一个 chore。

### R7（低，登记）：`metricNames` 的注释与实现不符（**既有问题，本批不修**）

`serve_benchmark_test.go:909` 写「排序后再返回（排序后再返回，便于断言信息可读）」，实现**没有 sort**（`for name := range metrics` 直接 append）。断言只在 `Fatalf` 的错误信息里用它 ⇒ 顺序不稳只影响日志可读性，不影响判定。
**本批不改**：改注释会让两份副本不一致（破坏「逐字一致便于 diff 核对」），且零收益。**遗留**：与 R6 一起做 chore。

---

## 8. 施工顺序（一个 commit，中间态不编译就白改）

| 步 | 动作 | 文件 | 门（做完立刻验） |
|---|---|---|---|
| 1 | **建迁移包骨架**：`doc.go`（§3.4 全文）+ `helpers_test.go`（§2.2.2 全文） | `tests/benchmarkwiring/doc.go`、`tests/benchmarkwiring/helpers_test.go` | `$GO build ./tests/benchmarkwiring`（此时只有 doc + 一个未使用的 helper → 会报 `declared and not used`？**不会**：`metricNames` 是函数声明，未使用不报错） |
| 2 | **迁主文件**：`git mv` 到新包 → 改 `package` 行 → 加 `"rsi-platform/internal/benchmark"` import → **编译器驱动**逐个加 `benchmark.` 前缀（§3.3 的 14 处） | `tests/benchmarkwiring/serve_benchmark_real_test.go` | `$GO build ./tests/benchmarkwiring` exit 0 + `$GO vet ./tests/benchmarkwiring` exit 0 |
| 3 | **改 3 处代码引用 + 2 处注释（§2.1.3 的 6 行）+ 加 1 处新探针** | 同上 | ① `grep -c 'serveMaxConsecutiveWindowFailures' tests/benchmarkwiring/*.go` **期望 2**（只剩 §2.1.3 #4/#5 两条注释里的审计线索名）；② `grep 'serveMaxConsecutiveWindowFailures' tests/benchmarkwiring/*.go \| grep -vc '//'` **期望 0**（无任何代码引用）；③ `grep -c '连续 3 个采样窗口失败' tests/benchmarkwiring/*.go` **期望 ≥ 1**（新探针已落地） |
| 4 | **验证留下侧一行未动** | `internal/benchmark/*` | `git diff --stat internal/benchmark/` **期望空**（本批生产与留下侧测试**零改动**；若出现任何 `internal/benchmark` 的改动，说明越界） |
| 5 | gofmt | 两个新文件 | `$gofmt_ -l tests/benchmarkwiring/` 无输出 |
| 6 | **基线再生成**（shrink-only） | `docs/governance/core-hygiene-baseline.json` | §6.8（`"from"` 计数 5 → 4） |
| 7 | 判据活性复核 + Tier A 全跑 | — | §6.6 / §6.5 / §6.4 |

> **步 2/3 必须在同一个 commit 内**：中间态里 `serveMaxConsecutiveWindowFailures` 仍是未定义标识符，编译不过。
> **步 1 必须先做**：`helpers_test.go` 里没有 `metricNames` 的话，步 2 一落地就报 undefined（2 处）。
> **没有步「改生产代码」**——这是本批最重要的一条：`internal/benchmark` 的 6 个生产文件全程 `git diff` 必须为空。

**后续必须同步的计划更新（AGENTS.md M1/M2/M3，且不得等阶段结束）**：

| 文件 | 改什么 |
|---|---|
| `docs/development/global-development-plan.md` | ① §2 任务表 P1d 行状态 → `✅ 已完成` + 四问结项（后端/前端/契约/判据）；② §0.1 进度看板；③ 因果链行（L138 / L648）的 P1d 标记；④ **纠正 P1d 描述的旧数字**：「不是『搬一个文件』」这句要改成实测结论「**1 迁 + 2 新建 + 0 生产改动**；迁走的 6 条全是 SKIP ⇒ 覆盖净损失 0；违规 98→98（本来 0 条）、边 5→4」 |
| `TASKS.md` | 若其中有 P1d 条目，同步状态 |
| 本文 §7 R3/R5/R6/R7 | 作为遗留项按依赖顺序**插入**计划（不是追加到末尾），R5（CI）优先 |
| **新增任务 `P1d-fix`**（主理人已定，紧跟 P1d）：落地 §7.1 的 `TestRealServeContextMirrorsBuiltinDeclaration` | 必须排在 **P1e 之前**？否——它与 P1e 无依赖；但必须排在 **R5（CI）之前**（否则新用例也没有执行入口）。判据见 §7.1.4 |

---

## 9. 本批不做的事（防范围蔓延）

| 不做 | 归属 / 理由 |
|---|---|
| 导出 `ServeMaxConsecutiveWindowFailures` 或加访问器 | 消费点只有 1 个测试文件 ⇒ 违反 AGENTS.md「不为测试导出生产 API」；P1c 对 `pinnedPracticalEffects` 已用同一判据否决（§2.1.2） |
| 给迁移包复制一个 `realServeMaxConsecutiveWindowFailures = 3` 常量 | 制造第二份事实来源，漂移后断言反向失效（§2.1.2） |
| 把 `metricNames` 抽成 `internal/benchmark/test_helpers_test.go` | 定义文件不迁出，抽文件是纯 churn + 污染 diff（§2.2.2） |
| 把 `metricNames` 提成导出的 `internal/benchmarktest` 共享包 | 把测试桩变成生产依赖；9 行重复更便宜（P1c §4.2 同型） |
| 新建 `TestRealServeContextMirrorsBuiltinDeclaration`（镜像守卫） | 本批纪律是逐字搬运；**已写成完整规格 = §7.1**，登记为独立任务 **`P1d-fix`**（紧跟 P1d） |
| 合并三份 docker 门禁助手 / 修 `metricNames` 注释 | 登记 R6 / R7，与 chore 一起做 |
| 把 `serve_probe_target_test.go`、`serve_benchmark_test.go` 一起迁出 | J1/J2 均不成立（§3.2 #14/#15）；且它们是 P0 缺口的**无 docker 守卫**，必须在 Core 常规测试里跑 |
| 把产品 import 从 `internal/benchmark` 的**生产**侧清掉（顶层 `internal/adapter`） | 顶层 `internal/adapter` 是**合法**目标（`deps.go:isForbiddenTarget`），不是边 |
| 改 `no_domain_words_test.go` 的禁词表 | 它守的是「领域词」（topic/broker/row…），与本批产品词（starrocks/pulsar）是不同判据 |
| P1e（`model`+`agent`+`codingagent`，2 边）、P1f（`worker`+`knowledge`，2 边） | 后续批次；本批后剩 4 条边与 p1-pre §4 逐条吻合（§5.3） |
| 补 CI / pre-commit hook | R5，独立 task（与 P1c 同名遗留合并） |
