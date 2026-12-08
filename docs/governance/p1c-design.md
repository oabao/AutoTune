# P1c 可实现规格：`internal/optimizer/` 去产品化

> 状态：**可实现规格**（架构师 高见远，2026-12-08）
> 适用分支：`feat/p1c-optimizer`（已从 `d382cb5` = 最新 main 拉出）
> 效力：本文是 P1c 的**唯一施工依据**。与本文冲突的实现，以本文为准。
> 上游：`docs/governance/p1a-design.md`、`docs/governance/p1b-design.md`（尤其 §3.1 J1/J2/J3 判据、§4 共享辅助、§6 验收、§8 施工顺序）、`docs/governance/p1-pre-batch-inventory.md`（§5.1 判据 / §5.2 / §8 S5）、`docs/architecture/platform-positioning.md` §10.1–§10.4、`AGENTS.md`。

---

## 0. 已完成的自查（写规格前实际跑过的验证）

### 0.1 我实测过的数字与符号

| 引用对象 | 验证方式 | 结论 |
|---|---|---|
| 守卫现状 | `CGO_ENABLED=0 go run ./internal/governance/corehygiene/cmd/corehygiene` | `文件 491  违规 120  依赖边 9`；`status=PASS 基线违规=120 当前违规=120 基线依赖边=9 当前依赖边=9`；口径指纹 `9917e827358cac4f` |
| optimizer 违规 | 同上 `--by-file` + `awk` | `internal/optimizer files=6 violations=22`；6 行三列计数分别为 `9 / 4 / 4 / 1 / 1 / 3`，求和 `= 22` ✓（见 §0.2 第 2 条） |
| optimizer 违规类分布 | `python3` 读基线 JSON，`Counter(class)` | **C1=3 / C2=4 / C3=15**（`C1`=标识符，`C2`=字符串，`C3`=注释；依据 `check.go` 的 `Violation.Text` 注释） |
| 生产 vs 测试拆分 | 同上按 `path` 分 | **生产 4 处（全 C3 注释）**：`space.go` 3 + `engine.go` 1；**测试 18 处** |
| 依赖边 | `python3` 读基线 JSON `dependency_edges` | 共 9 条；`from=internal/optimizer` 的**恰好 4 条**：→`goadapter` / `jsadapter` / `rustadapter` / `starrocks`，`kind` 全为 `test` |
| 造边文件 | `grep -rn "rsi-platform/internal/adapter/" internal/optimizer/`（排除 `sourceutil`） | **8 个文件**（清单见 §3.2）。其中**7 个文本违规为 0**——漏掉它们边清不到 0（与 P1b §0.2 第 3 条同型） |
| `fixedSearcher` 定义 | `grep -rn "fixedSearcher"` | 定义在 **`engine_rollback_test.go:27-41`**（`package optimizer`），`Propose(space *SearchSpace, n int)`；**只依赖导出的 `*SearchSpace`（`space.go:73`）+ `n int`，零产品依赖** |
| `fixedSearcher` 消费点 | 同上 + 逐文件 `basename` | **15 个文件**；按本批迁移切分：**MOVE 7 / STAY 8**（清单见 §4.1） |
| 跨边界助手依赖（关键） | 逐个「迁移文件定义的顶层 `func/type`」× 「留下文件」交叉 `grep` | **唯一跨边界依赖 = `fixedSearcher`**（被 8 个留下文件使用）。**其余全部迁移助手无留下侧消费者**（`newRollbackFixture` / `runEngineProbing` / `newSignificanceFixture` / `runEngineWithAdapter` / `runEngineForRollback` / `hasEventMessage` / `dumpEvents` / `containsMessage` / `buildGoDemoForGate` / `countStartAdapter` 等的消费者都在迁移侧） |
| 「包内未导出符号」是否真的挡住迁移 | 逐符号 `grep` 上下文 | `attachDependencyQualification` / `runCandidate` / `emit` / `resolvePracticalEffects` / `minRoundsForStatisticalVerdict` **全部只出现在注释或字符串字面量里**（例：`dependency_gate_test.go:449` 是 `strings.Contains(text, "attachDependencyQualification(")`）⇒ **不构成 Go 包边界的迁移障碍** |
| 迁移所需导出面 | `grep -rhoE "^(type\|func\|var\|const) Sym"` + `const` 块成员核对 | `Report`/`Event`/`NewEngine`/`Goal`/`ClassRegression`(`evaluator.go:15`)/`ClassValid`/`ClassParetoOptimal`/`SelectFrontInputs`/`EvaluatedCandidate`/`Candidate`/`Evaluation`/`DependencyQualifications`/`IsDisqualifying`/`DependencyGateNotice`/`CandidateDependencyBlocked`/`QualDependencyUnobserved`(`qualification.go:79`)/`SearchSpace`/`Searcher`/`ServeEvaluator`/`OriginReplayArtifact`/`PracticalEffectsSummary` **全部导出** |
| 依赖观察的最小接口 | `Read internal/adapter/dependency.go:126-140` | `DependencyObserver` 只有 1 个方法 `ObserveDependencies() []LiveDependencyFact`；另有可选 `DependencyObservationReporter`（带 `Observed`） |
| 守卫的禁止目标口径 | `Read deps.go:isForbiddenTarget` | 只禁 `internal/adapter/bootstrap` 与 `internal/adapter/*`（`sourceutil` 除外）。**`internal/adapter` 顶层包本身合法**（这就是 30 个测试文件 import 它却只有 4 条边的原因） |
| `tests` 目录为何豁免 | `Read naming.go:35-82` + `scan.go:58-61` | `checkedPackages` 不含 `tests`，`checkedFlatDirs` = `["internal/adapter"]` ⇒ `tests/` 既不在文本扫描路径、也不在依赖边起点。`exemptDirs` **只是声明**（唯一消费者是 `TestExemptDirsAreActuallyExempt`），不是豁免机制 |
| `Cargo.toml` 夹具是否可中性化 | `Read engine_significance_wiring_test.go:27-95` | **不可**：假产物脚本用 `grep -q 'opt-level = "z"' Cargo.toml` 判断候选态 ⇒ 必须有一个真的把 `opt-level` 写进 `[profile.release]` 的 Adapter ⇒ **锈死 rustadapter** |
| 本批 Tier A 对照基线 | `go test ./internal/optimizer -count=1` / `-v \| grep -c '^--- PASS'` | **`ok  6.864s`，222 PASS / 0 FAIL** |
| 构建 / vet | `CGO_ENABLED=0 go build ./...` / `go vet ./internal/optimizer` | 均 **exit 0** |
| gofmt 现状（optimizer 全目录） | `gofmt -l internal/optimizer/` | **3 个文件不干净**：`engine.go`（文件尾多一个空行）、`space.go`（`Parameter` 结构体 tag 未对齐）、`nothing_measured_test.go`。**前两个正是本批要改的生产文件** ⇒ 必须 `gofmt -w`，diff 会含这些**既有**格式修正 |
| 迁移包是否已存在 | `ls tests/optimizerwiring` | 不存在（可用）；`tests/adapterwiring`、`tests/controlplanewiring` 已存在（P1a/P1b） |
| `TestMain` / `init` | `grep -rn "func TestMain\|func init()" internal/optimizer/*_test.go` | **无** ⇒ 迁移不牵涉测试装配（对比 P1b 的 `cpTestDB` 风险） |
| 门禁用例名 | `grep -n "^func Test" tests/core_hygiene_test.go` | `TestNoProductNamesInCoreHygiene`（L26） |
| docker 用例门禁 | `Read serve_matrix_reuse_real_test.go:107-131` | `requireRealDockerForMatrix` 在 `RSI_REAL_DOCKER != "1"` 时 `t.Skip`，**常规 `go test` 不拉容器** |

### 0.2 我对简报的 **4 处修正**（都是实测，不是估算）

| # | 简报说法 | 实测 | 影响 |
|---|---|---|---|
| 1 | 「生产代码 4 处：`space.go` 3 处 **C2（字符串）**、`engine.go` 1 处 **C2**」 | **4 处全是 C3（注释）**：`space.go:21,23`、`engine.go:745`。基线 JSON 逐条 class 全为 `C3`，`text` 全以 `//` 开头（`grep` 复验：两个生产文件里**没有任何字符串字面量**含产品词） | ⚠️ **决定性**。改法从「端到端语义重构」降级为「**纯注释中性化，零行为变更**」。见 §2 |
| 2 | 「`dependency_gate_test.go` = **3/2/4**（列序 C1 标识符 / C2 字符串 / C3 注释）」 | 真实类分布 **C1=3 / C2=4 / C3=2**。简报的 `3/2/4` 其实是 **`--by-file` 的 TSV 列序 `ident / comment / string`**（表头 `# kind path ident comment string`，`main.go:69`），被当成了 C1/C2/C3 编号。核对：同一 TSV 该行 `3 2 4`，而 JSON `Counter` 得 C2=4（字符串：import 的 `starrocks` + 3× `STARROCKS_BE_HTTP`）、C3=2（注释），完全吻合 | 只影响本文写准，不影响改动范围 |
| 3 | 「本批只有 6 个文件」 | 违规文件确实 6 个，但**零错误地清依赖边需要动 8 个造边文件**，其中 **7 个文本违规为 0**（`dependency_gate_real_e2e_test.go`、`engine_pinned_practical_effect_test.go`、`engine_practical_effect_wiring_test.go`、`engine_qualification_test.go`、`engine_rollback_test.go`、`engine_significance_wiring_test.go`、`serve_matrix_reuse_real_test.go`）。**真实范围 = 6 违规 ∪ 8 造边 = 13 个文件**（重叠 **1**：`dependency_gate_test.go` 既违规又造边） | ⚠️ 工作量主要在造边侧（约 1750 行迁出），不在 22 处文本 |
| 4 | 「依赖边要我自己查基线 json 数」 | **9 − 4 = 5**。`from=internal/optimizer` 恰 4 条（`goadapter`/`jsadapter`/`rustadapter`/`starrocks`，全 `kind=test`），`.go` 侧 `grep` 独立复验得同一 4 个目标 | 验收数字确定 |

**计数校验**：`3(C1)+4(C2)+15(C3) = 22` ✓；`120 − 22 = 98` ✓；`9 − 4 = 5` ✓。

---

## 1. 一句话结论

本批做三件事，按依赖顺序：

1. **生产代码 4 处：纯注释中性化**（`space.go` 3 + `engine.go` 1，全 C3）——保留「为什么两种参数形态必须区分」的完整推理，只去掉产品名与产品专属端点名。**零 API 变更、零行为变更、零对外文案变更**。
2. **测试侧 3 个文件（9 处，全 C3）：只改注释**（`domain_unknown_test.go` 4 / `domain_unknown_apply_skip_test.go` 4 / `param_injection_wiring_test.go` 1）——它们的断言本来就用中性替身。
3. **依赖边 4 → 0：把 8 个造边文件的「产品承载半边」迁到新包 `tests/optimizerwiring/`**（7 个整文件迁走 + `dependency_gate_test.go` 原地拆成「中性半边留下 / 产品半边迁走」）。**本批不新写任何测试替身**：所有夹具都是现成的真实 Adapter + 真实工程骨架，整段搬走即保持原断言与真实生产链。

`fixedSearcher` 的处理（简报 Q2，本批唯一跨包边界风险）：**它不是「通用 vs 产品」两版，而是「一份纯确定性桩、消费点被拆到两侧」** ⇒ **搬定义到留下侧 + 在迁移包复制一份**，15 个消费点**一行都不用改**（§4）。

---

## 2. 生产代码 4 处：纯注释中性化（唯一方案）

### 2.1 为什么「只删产品名」在这里恰好是正确的——因为它们是 C3 注释

简报提醒「不能只是删产品名，要看那个字符串是什么语义」。这条纪律在 P1a/P1b 成立，因为它们改的是 **用户可见文案**（`Program.Name`）与**参与判定的字符串**（`AdapterID`、`program_type`）。
本批实测结论不同：**4 处全部是 `//` 注释，且全部是「解释设计动机」的说明性注释**，没有一个参与编译、判定、序列化或用户可见输出。因此：

- **不存在**「删了产品名就改变语义」的风险（这类风险的正确形态是：把「用户看到的名字」改成中性串 ⇒ 用户看到的东西变了）；
- 唯一要守的是**别把推理一起删掉**——这些注释记录的是 N45-g / N45-d 两次事故的根因，删掉解释会让后来人重新踩坑（AGENTS.md 的「注释记录为什么」）。

**唯一方案：保留推理结构，替换举例的产品标识。** 逐处如下。

### 2.2 `internal/optimizer/space.go`（3 处，行 21 / 21 / 23）

现状（`space.go:19-24`，`Parameter` 的文档注释）：

```go
	//	程序内声明的参数（js/rust/python…）：适配器同时给出 Minimum 与 Maximum
	//	配置中心式的目标（StarRocks FE/BE、Pulsar）：只给出「参数名 → 当前值」，
	//	  数据源本身**没有边界**（FE 的 show config 只有 Key/Value/IsMutable，
	//	  BE 的 /varz 只有 key=value，Pulsar 的 /configuration/values 只有 key→value）
```

改为（**行数不变，逐行对齐**）：

```go
	//	程序内声明的参数（js/rust/python…）：适配器同时给出 Minimum 与 Maximum
	//	配置中心式的目标（运行期配置面）：只给出「参数名 → 当前值」，
	//	  数据源本身**没有边界**（配置接口只回 Key/Value/IsMutable，
	//	  指标接口只有 key=value，配置中心只有 key→value）
```

| 位置 | 命中 token | 处置 |
|---|---|---|
| L21 | `starrocks` | 「StarRocks FE/BE」→「运行期配置面」 |
| L21 | `pulsar` | 「、Pulsar」删除 |
| L23 | `pulsar` | 「Pulsar 的 /configuration/values」→「配置中心」 |

> 同时**顺手去掉产品专属端点名**（`show config` / `/varz` / `/configuration/values`）。它们不是 token（守卫不抓），但正是「产品身份」的载体；P1a/P1b 的中性化同样处理了这类非 token 的产品指纹。**不改变** L19 的 `js/rust/python`（语言名，Core 里到处都是，守卫不抓且不是产品）。

### 2.3 `internal/optimizer/engine.go`（1 处，行 745）

现状（`engine.go:745-746`，`Run` 内候选 apply 成功后的告警分支）：

```go
		// ★ N45-d §1.3：适配器在**成功**路径上报的告警（今天唯一来源：StarRocks FE 的
		// 「实验前是静态参数」）。它们不影响放行，但限定「这份测量结果能不能当证据」：
```

改为：

```go
		// ★ N45-d §1.3：适配器在**成功**路径上报的告警（今天的来源：配置中心式目标的
		// 「实验前是静态参数」）。它们不影响放行，但限定「这份测量结果能不能当证据」：
```

这条注释解释的是**「为什么告警必须进事件流」**——静默丢弃会让读者把「可能没生效」当成「已经生效」。推理完整保留，只把「StarRocks FE」换成「配置中心式目标」。**下方 `if applied != nil && len(applied.Warnings) > 0` 代码一行不动。**

### 2.4 必须 `gofmt -w`（两个文件都有**既有**格式漂移）

实测 `gofmt -l internal/optimizer/` 命中 3 个文件，其中两个是本批要改的生产文件：

```bash
gofmt -d internal/optimizer/space.go    # Parameter 结构体 tag 未对齐（Name/Type/Min/Max）
gofmt -d internal/optimizer/engine.go   # 文件尾多一个空行
```

⇒ 施工时对这 2 个文件执行 `gofmt -w`，**commit 里会含这两处既有格式修正，属正常，不是本批引入的**。第三个 `nothing_measured_test.go` 不在本批范围（**不要顺手改**，见 §9）。

---

## 3. 测试文件：12 个的逐文件分类

### 3.1 判据（沿用 P1b §3.1，一字不改）

**J1（内容判据）** 断言里出现**具体产品名**（`starrocks`/`pulsar`）或**产品适配器 ID** ⇒ 验的是产品 ⇒ **迁出**。
**J2（结构判据）** 用例**必须**有真实 Adapter 实例才能成立（真实 `ApplyConfiguration` / 真实工程骨架 / 真实进程执行）⇒ **迁出**（留在 Core 就只能靠桩，桩会让断言变空）。
**J3（可行性判据）** 若文件依赖**包内未导出符号**，则不能整体迁出 ⇒ 走「留 + 改桩」或「拆」。
优先级：**J3 > J2 > J1**。

**本批判据的实测支撑（关键，决定 J2 的适用面）**：

- **夹具不可中性化**：`newSignificanceFixture`（`engine_significance_wiring_test.go:27-95`）与 `newRollbackFixture`（`engine_rollback_test.go:43+`）都铺「真 rust 工程骨架 + 假已构建产物 shell 脚本」，脚本用 `grep -q 'opt-level = "z"' Cargo.toml` 判定候选态。整条链是：**rustadapter 真的写 `Cargo.toml` 的 `[profile.release]` → 假产物读到候选态 → 输出不同 cpu_seconds → 统计判定翻转**。换成中性桩 = 手工伪造其中两环 ⇒ 违反 AGENTS.md 规则 3b（「夹具能造生产链的就不要手搓」），且断言会「变绿但失效」（P1b R1）。
- **J3 不成立**：本批 8 个造边文件对**未导出符号**的引用**全部是注释/字符串**（§0.1）。`TestBothExecutionPathsUseSharedMapping` 确实用相对路径读源码（`os.ReadFile("engine.go")`、`"../agent/agent.go"`），但它是**留下的**那一半（见 §3.4），不需要改路径。
- **没有测试装配**：`internal/optimizer` 无 `TestMain`/`init` ⇒ 迁移不牵涉 DB/顾问锁/环境装配（本批最大的风险项在 P1b 存在，这里不存在）。

### 3.2 逐文件结论表

| # | 文件 | 违规 | 造边 | 判定 | 落地 |
|---|---|---:|---|---|---|
| 1 | `space.go` | 3 (C3) | — | **留 + 改注释** | §2.2 |
| 2 | `engine.go` | 1 (C3) | — | **留 + 改注释** | §2.3 |
| 3 | `domain_unknown_test.go` | 4 (C3) | — | **留 + 改注释** | §3.3 |
| 4 | `domain_unknown_apply_skip_test.go` | 4 (C3) | — | **留 + 改注释** | §3.3 |
| 5 | `param_injection_wiring_test.go` | 1 (C3) | — | **留 + 改注释** | §3.3 |
| 6 | `dependency_gate_test.go` | 9 (C1:3 C2:4 C3:2) | ✓ `rustadapter`+`starrocks` | **拆**（3 留 / 8 迁） | §3.4 |
| 7 | `dependency_gate_real_e2e_test.go` | 0 | ✓ `goadapter` | **迁**（J2） | `tests/optimizerwiring/` |
| 8 | `engine_pinned_practical_effect_test.go` | 0 | ✓ `rustadapter` | **迁**（J2） | 同上 |
| 9 | `engine_practical_effect_wiring_test.go` | 0 | ✓ `rustadapter` | **迁**（J2） | 同上 |
| 10 | `engine_qualification_test.go` | 0 | ✓ `rustadapter` | **迁**（J2） | 同上 |
| 11 | `engine_rollback_test.go` | 0 | ✓ `rustadapter` | **迁**（J2） | 同上；**`fixedSearcher` 定义须先搬走**（§4） |
| 12 | `engine_significance_wiring_test.go` | 0 | ✓ `rustadapter` | **迁**（J2） | 同上 |
| 13 | `serve_matrix_reuse_real_test.go` | 0 | ✓ `jsadapter` | **迁**（J2 + J1：`RSI_REAL_DOCKER` 真机） | 同上 |

**计数校验**：违规 6 文件 `3+1+4+4+1+9 = 22` ✓；造边 8 文件（#6–#13）覆盖 4 个目标 ✓；真实范围 = `6 + 8 − 1(重叠) = 13` 文件（= 上表 13 行）✓。
**迁出量**：7 个整文件 1245 行 + `dependency_gate_test.go` 约 500 行 ≈ **1750 行**（对比 P1b 迁出 2546 行）。

### 3.3 三个「只改注释」的测试文件（9 处，全 C3）

这三个文件的**断言全用中性替身**（`domainlessAdapter` / `rejectingDomainAdapter` / `warningAdapter`，名字本身就是中性的），产品词只出现在解释性注释里 ⇒ **J1 不成立、J2 不成立** ⇒ 留原地，只改注释。逐处如下。

**`domain_unknown_test.go`（4 处：L15×2 / L24 / L240）**

| 行 | 现状 | 改为 |
|---|---|---|
| L15 | `// StarRocks / Pulsar 这类「配置中心式」目标，参数只有 key→当前值，**没有边界**：` | `// 配置中心式目标（运行期配置面），参数只有 key→当前值，**没有边界**：` |
| L24 | `// 结果：StarRocks 一次 grid 搜索会把**发现到的全部数值参数（FE ~500 + BE ~700）` | `// 结果：一次 grid 搜索会把**发现到的全部数值参数（数百个）` |
| L240 | `// 基线是一次完整压测（StarRocks 上是真的打流量）。注定失败的路径先把基线跑完，` | `// 基线是一次完整压测（真的打流量）。注定失败的路径先把基线跑完，` |

**`domain_unknown_apply_skip_test.go`（4 处：L34 / L37 / L43 / L70）**

| 行 | 现状 | 改为 |
|---|---|---|
| L34 | `// # 为什么用替身而不是真的 StarRocks` | `// # 为什么用替身而不是真的领域适配器` |
| L37 | `// 替身的 ApplyConfiguration 与 internal/adapter/starrocks/starrocks.go 的写失败路径` | `// 替身的 ApplyConfiguration 与真实领域适配器的写失败路径` |
| L43 | `// 上限拒绝过大的值 —— 这正是真实 StarRocks BE 的行为：/varz 不告诉你边界，` | `// 上限拒绝过大的值 —— 这正是真实配置面的行为：它不告诉你边界，` |
| L70 | `// ★ 与 starrocks.go 的 BE 写失败同形：目标回了响应并拒绝。` | `// ★ 与真实领域适配器的写失败同形：目标回了响应并拒绝。` |

> L37 / L70 的原文顺手写死了**文件路径** `internal/adapter/starrocks/starrocks.go`——这既是产品指纹也是「Core 文档指向产品包」的坏味道，一并中性化。

**`param_injection_wiring_test.go`（1 处：L185）**

| 行 | 现状 | 改为 |
|---|---|---|
| L185 | `// warningAdapter 是「apply 成功但带告警」的适配器替身（StarRocks FE 静态参数的形态）。` | `// warningAdapter 是「apply 成功但带告警」的适配器替身（配置中心式目标的静态参数形态）。` |

### 3.4 `dependency_gate_test.go`（9 处）—— **原地拆：3 留 / 8 迁**

**为什么拆而不是整迁**：文件里 6 条用例是**纯 Core 不变量**（不碰产品），把它们迁进 `tests/` 会让「Core 守门用例」离开 Core；其中 `TestBothExecutionPathsUseSharedMapping` 是**读 `engine.go` / `../agent/agent.go` 源码的结构守卫**，只有留在 `internal/optimizer` 才能用相对路径（迁走就得改成 `../../internal/...`，把一个「盯 Core 源码」的守卫变成盯外部路径的守卫，语义漂移）。

**留下的 3 条（改完后该文件 0 违规、0 产品 import）**

| 用例 | 行 | 为什么留 |
|---|---|---|
| `TestBlockedProducesNoQualification` | L146 | 直接构造 `adapter.DependencySnapshot` 字面量（`Expected: []string{"dep-a","dep-b"}`），**零 Adapter** |
| `TestCandidateDependencyBlockedSaysNotMeasured` | L190 | 纯文案断言（`"可重试"`/`"未测量"`/`"cand-1"`），**零 Adapter** |
| `TestBothExecutionPathsUseSharedMapping` | L419 | 读 `engine.go` + `../agent/agent.go` 源码的结构守卫，**零 Adapter**；必须留原地（相对路径即语义） |

**迁走的 8 条（连同其夹具）→ `tests/optimizerwiring/dependency_gate_test.go`**

| 用例 | 行 | 判据 |
|---|---|---|
| `TestPartiallyUnprobedKeepsCandidateInFront` | L64 | J2：`starrocks.New(dsn)` + `listenOnce(t)` 起**真实 TCP 监听**，走 `SnapshotDependencies` 真实采集链 |
| `TestUnobservedKeepsFactsButDropsFromFront` | L109 | 同上（`starrocks.New("")` 的 UNOBSERVED 形态） |
| `TestDependencyGateNoticeCarriesSelfRescueInfo` | L166 | **J1**：断言 `strings.Contains(msg, "STARROCKS_BE_HTTP")` —— 断言里就是产品配置项名 |
| `TestCandidateGateRollsBackBeforeSkip` | L300 | J2：真 `ApplyConfiguration` + `newRollbackFixture` 工程骨架 |
| `TestBaselineGateBlocksRunWithRetryableError` | L345 | J2：同上 |
| `TestAllCandidatesBlockedAbortsRun` | L503 | J2：同上 |
| `TestAllApplyFailuresAbortWithoutClaimingDependency` | L549 | J2：同上 |
| `TestMixedApplyFailureAndBlockStillAborts` | L599 | J2：同上 |

**随迁的夹具（全部只在 `dependency_gate_test.go` 内有消费者，已实测）**：`validCandidate`(L35) / `frontContains`(L47) / `listenOnce`(L203) / `blockOnSecondSnapshot`(L218) / `runEngineProbing`(L263) / `blockOnFirstSnapshot`(L364) / `blockAllAfterBaseline`(L465) / `applyFailsAdapter`(L528) / `alternatingApplyBlockingAdapter`(L632)。

> ⚠️ **`validCandidate` / `frontContains` 随迁**：它们只被 `TestPartiallyUnprobed*` / `TestUnobserved*`（两条迁走）使用，留下的 3 条不引用。实测确认：`grep -rln` 这 9 个助手的消费者全在本文件内。

> ⚠️ **`applyFailsAdapter` / `alternatingApplyBlockingAdapter` 内嵌的是 `*rustadapter.Adapter` 具体类型**（不是接口），注释里明确写了原因：「嵌入 `adapter.Adapter` 接口会把依赖观测能力一起收窄掉，门禁改判 UNOBSERVED」。**迁移时原样保留 `*rustadapter.Adapter`，不要改成接口** —— 这是第 5 次踩过的坑（`alternatingApplyBlockingAdapter` 的注释已登记）。

---

## 4. `fixedSearcher`：唯一方案（简报 Q2，本批最大风险）

### 4.1 它现在是什么、依赖什么（实测）

定义：**`internal/optimizer/engine_rollback_test.go:27-41`**

```go
// fixedSearcher 返回预先给定的候选配置（确定性，不依赖随机数）。
type fixedSearcher struct {
	configs []map[string]interface{}
}

func (s fixedSearcher) Propose(space *SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(s.configs))
	for i, c := range s.configs {
		if n > 0 && i >= n {
			break
		}
		out = append(out, c)
	}
	return out
}
```

**依赖项**：`*SearchSpace`（**导出**，`space.go:73`）、`n int`、`map[string]interface{}`。
**产品相关依赖：零。** 它不 import 任何 adapter 包，不含产品词，也不实现产品接口——它只是 `Searcher` 接口的最小确定性实现。

> 结论：**「拆成通用版本 + 产品版本两份」是伪命题**——这个类型**本来就是通用的**，不存在「产品版本」。简报「必须先拆成通用辅助」的前提不成立；真正的约束是**包边界**（Go 的测试符号不能跨包引用），不是产品性。

15 个消费点按本批迁移边界切开（实测）：

| 侧 | 文件 | 需要改什么 |
|---|---|---|
| **STAY（8）** | `candidate_events_test.go` / `domain_unknown_apply_skip_test.go` / `domain_unknown_test.go` / `engine_serve_network_test.go` / `engine_serve_test.go` / `nothing_measured_test.go` / `param_injection_wiring_test.go` / `skip_report_test.go` | **零改动** |
| **MOVE（7）** | `dependency_gate_real_e2e_test.go` / `dependency_gate_test.go` / `engine_pinned_practical_effect_test.go` / `engine_practical_effect_wiring_test.go` / `engine_qualification_test.go` / `engine_rollback_test.go` / `engine_significance_wiring_test.go` | **零调用点改动**（见下） |

**实测交叉验证**：对「迁移文件定义的每个顶层 `func/type`」× 「留下的测试文件」逐对 `grep`，**唯一命中就是 `fixedSearcher`**（8 个留下文件）。`newRollbackFixture` / `runEngineProbing` / `newSignificanceFixture` / `runEngineWithAdapter` / `runEngineForRollback` / `hasEventMessage` / `dumpEvents` / `containsMessage` / `buildGoDemoForGate` / `countStartAdapter` 等**均无留下侧消费者**，可随文件搬走。

### 4.2 唯一方案：**搬定义到留下侧 + 在迁移包复制一份**

不做「双份不同名」，不做「导出的共享测试包」，不做「把 `fixedSearcher` 改成生产代码」。

**步 ① 新文件 `internal/optimizer/searcher_stub_test.go`（留下侧，12 行）**

把 `fixedSearcher` 的 `type` + `Propose` **整段从 `engine_rollback_test.go` 剪出**，落到这个新文件（`package optimizer`），并在 `engine_rollback_test.go` 里**删除**原定义：

```go
package optimizer

// fixedSearcher 返回预先给定的候选配置（确定性，不依赖随机数）。
//
// # 为什么它住在独立文件里（P1c）
//
// 本类型是**纯通用**的 Searcher 最小确定性实现 —— 不依赖任何具体 Adapter，
// 不含产品词。但它的消费点被 P1c 的「Core / 产品接线」切分拆到了两侧：
//
//	留在 internal/optimizer 的 8 个测试文件（engine_serve / skip_report / …）
//	迁到 tests/optimizerwiring 的 7 个文件（engine_rollback / dependency_gate / …）
//
// Go 的测试符号不能跨包引用，所以「放在一侧、另一侧 import」不可行 ⇒
// 两侧各持一份。**这不是重复代码**：12 行零逻辑的确定性桩，两份不会漂移；
// 而强行合并成导出的共享测试包（internal/optimizertest）会把它变成生产依赖，
// 代价远大于收益。
//
// 本文件不承载任何 Test/Benchmark —— 它只是桩的落脚点，故意单独成文件，
// 避免下一次「文件迁出」又把定义带走。
//
// 消费点（留在侧）：candidate_events_test.go / domain_unknown_test.go /
// domain_unknown_apply_skip_test.go / engine_serve_test.go /
// engine_serve_network_test.go / nothing_measured_test.go /
// param_injection_wiring_test.go / skip_report_test.go（共 8 个文件）。
type fixedSearcher struct {
	configs []map[string]interface{}
}

func (s fixedSearcher) Propose(space *SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(s.configs))
	for i, c := range s.configs {
		if n > 0 && i >= n {
			break
		}
		out = append(out, c)
	}
	return out
}
```

**步 ② 迁移包内自带一份（`tests/optimizerwiring/helpers_test.go`）**

```go
package optimizerwiring

import "rsi-platform/internal/optimizer"

// fixedSearcher 与 internal/optimizer/searcher_stub_test.go 中的同名类型逐字一致，
// 唯一差别是 SearchSpace 需要写 optimizer. 前缀（包边界）。
// 两份的存在理由见该文件的注释（消费点被 P1c 拆到两侧）。
type fixedSearcher struct {
	configs []map[string]interface{}
}

func (s fixedSearcher) Propose(space *optimizer.SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(s.configs))
	for i, c := range s.configs {
		if n > 0 && i >= n {
			break
		}
		out = append(out, c)
	}
	return out
}
```

**为什么这满足 `optimizer.Searcher`**：接口是结构化的，方法签名 `Propose(*optimizer.SearchSpace, int) []map[string]interface{}` 与 `Searcher.Propose` 逐字匹配 ⇒ **无需 `var _ optimizer.Searcher` 也能通过编译**（建议仍加一行 `var _ optimizer.Searcher = fixedSearcher{}` 作为编译期锚点，代价为零）。

### 4.3 15 个消费点分别怎么改

**全部不改。** 逐类说明：

- **STAY 8 个**：仍解析到 `internal/optimizer/searcher_stub_test.go` 的包内定义（同一包，同签名）⇒ 0 编辑。
- **MOVE 7 个**：迁入 `tests/optimizerwiring` 后解析到该包自己的 `helpers_test.go` 定义（同签名）⇒ 0 编辑（`optimizer.` 前缀只出现在**桩的定义**里，不出现在任何 `fixedSearcher{...}` 调用点——调用点只写 `fixedSearcher{configs: ...}`）。

> 这就是「一带十四编译失败」的真正解法：**不是给 14 个文件加改动，而是让两侧各有定义，使 0 个文件需要改。**

### 4.4 拆完之后 `internal/optimizer` 包内测试必须能编译 —— 验证命令

```bash
cd /Users/zmb/study/RSIPlateform
GO=/Users/zmb/rsi-toolchain/go/bin/go
export CGO_ENABLED=0

# ① 编译（含 _test.go；最快抓「helper 被带走」）
$GO vet ./internal/optimizer          # 期望 exit 0
$GO test -c -o /dev/null ./internal/optimizer   # 期望 exit 0

# ② 真跑（对照基线 ok 6.864s / 222 PASS，改动后仍须 ok，PASS 数只许增加）
$GO test ./internal/optimizer -count=1
$GO test ./internal/optimizer -count=1 -v | grep -c '^--- PASS'   # 期望 ≥ 222

# ③ 迁移包自身必须编译 + 全绿
$GO vet ./tests/optimizerwiring
$GO test ./tests/optimizerwiring -count=1

# ④ 反向证明「fixedSearcher 没有只剩一份」：两份都必须存在
grep -c 'type fixedSearcher struct' internal/optimizer/searcher_stub_test.go   # 期望 1
grep -c 'type fixedSearcher struct' tests/optimizerwiring/helpers_test.go      # 期望 1
grep -c 'type fixedSearcher struct' internal/optimizer/engine_rollback_test.go # 期望 0
```

---

## 5. 跨批联动

### 5.1 生产侧：**零连带**（本批生产改动是纯注释）

`internal/optimizer` 的**生产** API 一行不变 ⇒ 全部下游零影响。实测下游 import 面（生产文件）：

| 下游 | 引用 `internal/optimizer` 的生产文件数 | 本批影响 |
|---|---:|---|
| `internal/controlplane` | 11（`runner.go` / `persist.go` / `knowledge_service.go` / `final_report.go` / `experiment_dispatcher.go` / `experiment_cache.go` / `dto.go` / `candidate_round_eval.go` / `candidate_prefilter.go` / `candidate_persistence.go`） | **无** |
| `internal/agent` | 8（`agent.go` / `source_stage.go` / `source_evidence.go` / `serve_eval.go` / `experiment_memo.go` / `checkpoint.go` / `budget_gate.go`） | **无** |
| `internal/replay` | 2（`executor.go` / `artifact.go`） | **无**（P1-fix 刚改过 replay，但改的是跨栈判据，不涉及 optimizer 的注释） |
| `internal/worker` | 0 生产（2 个测试文件） | **无** |

**结论**：P1a（adapter）/ P1b（controlplane）/ P1-fix（replay）已交付物**本批零回归面**。这是「生产改动全是 C3 注释」带来的直接红利——与 P1b 必须动 `programDef` 装配、要逐条核对外契约的处境完全不同。

### 5.2 测试侧：只有「本批内」的连带，全部已登记

| 连带 | 是否属本批 | 处置 |
|---|---|---|
| `fixedSearcher` 定义随 `engine_rollback_test.go` 迁走会打断 8 个留下文件 | **是** | §4.2 步 ①（搬定义到留下侧） |
| `newRollbackFixture` / `newSignificanceFixture` / `runEngineProbing` 等夹具的引用被切到两侧 | **否**（无跨侧消费者，已实测） | 随定义文件搬走即可，无需复制 |
| `TestBothExecutionPathsUseSharedMapping` 读 `engine.go` / `../agent/agent.go` 的相对路径 | **是**（但它留下） | 留原地 ⇒ 路径不变（§3.4） |
| 迁出文件内所有 optimizer 符号需写 `optimizer.` 前缀 | **是** | §5.3 的机械流程 |
| `tests/optimizerwiring` 与 `tests/adapterwiring` 边界可能糊 | **登记** | `tests/adapterwiring/dependency_gate_e2e_test.go` 已覆盖 starrocks FE/BE **探测实现**；本批迁过去的是 **Core 接线**（gate→qual→front）+ 真实 adapter 身份断言。分层同 P1a/P1b：`adapterwiring` = 适配器侧，`optimizerwiring` = 优化器接线侧 |

### 5.3 迁移的机械流程（**必须编译器驱动，禁止 sed 全量替换**）

`sym` 级批量替换会误伤方法名/局部变量。唯一安全流程（每文件一遍）：

1. 改首行 `package optimizer` → `package optimizerwiring`；
2. import 块加 `"rsi-platform/internal/optimizer"`；
3. `CGO_ENABLED=0 go build ./tests/optimizerwiring` → **照编译器报的每个 undefined 逐个加 `optimizer.`**；
4. `gofmt -w`。

已实测「预计需要前缀」的符号（用于对照，**以编译器为准**）：
`dependency_gate_real_e2e_test.go` = {`Engine`,`Event`,`Goal`,`NewEngine`,`SelectFrontInputs`}；`engine_pinned_practical_effect_test.go` = {+`ClassRegression`,`OriginReplayArtifact`,`Report`}；`engine_practical_effect_wiring_test.go` = {+`ClassParetoOptimal`,`ClassValid`,`EvaluateWithBaselineStats`,`PracticalEffectsSummary`}；`engine_qualification_test.go` = {+`QualRollbackUnverified`,`Qualified`}；`engine_rollback_test.go` = {+`Propose`,`SearchSpace`}；`engine_significance_wiring_test.go` = {+`Evaluate`}；`serve_matrix_reuse_real_test.go` = {`Evaluate`,`Evaluation`,`ServeEvaluator`}。

### 5.4 迁移后的包拓扑（新增一条**允许**的边）

```mermaid
graph LR
    subgraph Core["Core（守卫扫描域）"]
        OPT["internal/optimizer<br/>（生产 + 中性测试）"]
    end
    subgraph Exempt["非 Core（守卫不扫）"]
        OW["tests/optimizerwiring<br/>（新，允许 import 具体 Adapter）"]
        AW["tests/adapterwiring"]
        CW["tests/controlplanewiring"]
    end
    subgraph Prod["具体产品"]
        RA["internal/adapter/rustadapter"]
        SR["internal/adapter/starrocks"]
        JS["internal/adapter/jsadapter"]
        GOA["internal/adapter/goadapter"]
        BAT["internal/adapter/bootstrap"]
    end
    OW --> OPT
    OW --> RA
    OW --> SR
    OW --> JS
    OW --> GOA
    AW --> SR
    CW --> BAT
    OPT -. "顶层 internal/adapter（合法）" .-> OPT
```

**关键**：`tests/` 不在 `checkedPackages`/`checkedFlatDirs` ⇒ 既不被文本扫描、也不作为依赖边起点（已实测 `naming.go` + `scan.go`）。所以 `OW → RA/SR/JS/GOA` 这些边**不会**进守卫账本。

---

## 6. 验收判据（可机械执行）

前置：

```bash
cd /Users/zmb/study/RSIPlateform
GO=/Users/zmb/rsi-toolchain/go/bin/go
export CGO_ENABLED=0
```

### 6.1 本目录违规 = 0

```bash
$GO run ./internal/governance/corehygiene/cmd/corehygiene --by-file 2>/dev/null \
 | awk -F'\t' 'NR>1 && $2 ~ /^internal\/optimizer\// {s += $3+$4+$5} END {print "P1c违规=" s+0}'
```
**期望**：`P1c违规=0`（清零后这些路径不再出现，`s+0` 保证 0 行时输出 `0`）。
> TSV 列序是 `kind / path / ident / comment / string`（`main.go:69`）；`$3+$4+$5` 与列序无关，求和可靠。

### 6.2 `from=optimizer` 的依赖边 = 0

```bash
# ① 直接证据（比看总数更硬：把「4 条边」落到「零 import」）
grep -rn 'rsi-platform/internal/adapter/' internal/optimizer/ \
 | grep -v 'rsi-platform/internal/adapter"' | grep -v 'adapter/sourceutil'
echo "exit=$?"          # 期望：无输出，exit=1

# ② 守卫账本口径
python3 - <<'PY'
import json
d=json.load(open('docs/governance/core-hygiene-baseline.json'))
print("optimizer 边 =", sum(1 for e in d['dependency_edges'] if e['from']=='internal/optimizer'))
PY
# 期望：optimizer 边 = 0
```
> `internal/adapter`（顶层包）与 `internal/adapter/sourceutil` 是允许的 —— 这就是为什么 **30 个**测试文件 import 了顶层 `internal/adapter` 却只产生 4 条边（只有 `internal/adapter/<子包>` 且非 `sourceutil` 才算禁止目标）。

### 6.3 守卫总数字（自己验算）

```bash
$GO run ./internal/governance/corehygiene/cmd/corehygiene | grep 'status='
```
**期望（逐字）**：
```
status=PASS  基线违规=98  当前违规=98  基线依赖边=5  当前依赖边=5
```
**验算**：
- `120 − 22 = 98` ✓（22 = optimizer 全部违规）
- `9 − 4 = 5` ✓（4 = `from=optimizer` 的边：`goadapter`/`jsadapter`/`rustadapter`/`starrocks`）
- 口径指纹仍须是 `9917e827358cac4f`（本批不动 `checkedPackages`/`checkedFlatDirs`）⇒ 不会报 `ErrDirDigestMismatch`

### 6.4 构建 / vet / gofmt

```bash
$GO build ./...                            # exit 0
$GO vet ./internal/optimizer ./tests/optimizerwiring   # exit 0
gofmt -l internal/optimizer/               # 期望：仅 nothing_measured_test.go（本批不动它）
gofmt -l tests/optimizerwiring/            # 期望：无输出
gofmt -l internal/optimizer/space.go internal/optimizer/engine.go   # 期望：无输出（本批已 -w）
```
> 改动前 `gofmt -l internal/optimizer/` = 3 个文件（`engine.go` / `space.go` / `nothing_measured_test.go`）；改完后**必须降到 1**（只剩不在范围内的那个）。

### 6.5 Tier A：确定性测试（必须全绿）

> **必须带 `-skip`**：本仓库**没有**「跑一次全绿」的命令（P1a §5.7.0 实测抖动源）。本批覆盖 6 个包：

```bash
$GO test ./internal/optimizer -count=1                      # 对照基线 ok 6.864s / 222 PASS
$GO test ./tests/optimizerwiring -count=1                   # 新迁移包，必须直接全绿（不走差分）
$GO test ./internal/adapter -count=1 -skip 'TestDockerExecutorRealTimeout'
$GO test ./internal/controlplane -count=1
$GO test ./internal/replay -count=1
$GO test ./tests -count=1 -run TestNoProductNamesInCoreHygiene
```
**期望**：全部 `ok`。**门禁用例名是 `TestNoProductNamesInCoreHygiene`**（`tests/core_hygiene_test.go:26`）——CLI 提示里的 `TestNoProductNamesInCore` 是过期文案，跑它会匹配 0 条并**静默通过**（假绿）。
**注意**：`serve_matrix_reuse_real_test.go` 由 `RSI_REAL_DOCKER=1` 门禁，常规运行 `t.Skip`，**不在 Tier A 的绿灯义务内**（但必须能编译：由 `go vet ./tests/optimizerwiring` 保证）。
**starrocks 的 3 条 compaction 抖动源本批不触碰**（若跑 `./internal/adapter/starrocks` 需沿用 P1b 的 `-skip` 清单）。

### 6.6 ⚠️ 判据活性（规则 3）：本批**不新增**守卫代码，只需证明既有守卫对这批**活着**

本批**没有**新增任何守卫（文本扫描与依赖边扫描自动覆盖本批；不需要写新代码）。但必须证明「既有守卫会抓到本批这类回退」——否则我们会误以为「清零了就是守住了」：

```bash
# (a) 文本守卫活性：往生产注释里塞回产品词 → 必须 FAIL 且 added=1
#     临时改 internal/optimizer/space.go:21 加入「StarRocks」，然后：
$GO run ./internal/governance/corehygiene/cmd/corehygiene | grep -E 'status=|新增'
# 期望：status=FAIL，且 added 里出现 internal/optimizer/space.go（token=starrocks）
# 改回后必须重新 PASS。
# ★ 若加回去仍然 PASS ⇒ 守卫或口径失效，立即停下排查（不要继续改代码）。

# (b) 依赖边守卫活性：往留下的测试文件加一句产品 import → 必须 FAIL 且 added 边=1
#     临时在 internal/optimizer/program_test.go 里加 `_ "rsi-platform/internal/adapter/rustadapter"`：
$GO run ./internal/governance/corehygiene/cmd/corehygiene | grep -E 'status=|依赖边'
# 期望：status=FAIL，新增 1 条 internal/optimizer → internal/adapter/rustadapter 的边。
# 改回后必须重新 PASS。

# (c) 迁移没有退化成「空断言」：迁移包必须仍在用真实 Adapter
grep -c 'internal/adapter/rustadapter\|internal/adapter/starrocks\|internal/adapter/jsadapter\|internal/adapter/goadapter' tests/optimizerwiring/*.go
# 期望：合计 8 个文件命中（= 迁移的 8 个造边文件），且 tests/optimizerwiring 里
#       不得出现任何「手写的中性 Adapter 桩」（本批原则：零新桩）
grep -rn 'ObserveDependencies\|ObserveDependencyStatus' tests/optimizerwiring/*.go | wc -l
# 期望：与迁移前 dependency_gate_test.go 中同名方法的出现次数一致（搬走，不是重写）
```

### 6.7 迁移等价性：断言强度不得下降（本批最重要的性质判据）

```bash
# 迁移前后用例数必须逐条对齐（搬走 ≠ 删掉）
grep -hc '^func Test' tests/optimizerwiring/*.go | paste -sd+ | bc    # 迁入侧用例数
grep -c  '^func Test' internal/optimizer/dependency_gate_test.go      # 期望 3（留下的 3 条）
```
**人工核对表**（施工者填，QA 复核）：迁移前 `internal/optimizer` 共 **222 PASS**；迁移后 `internal/optimizer` + `tests/optimizerwiring` 的 PASS 总数 **≥ 222**，且 §3.4 表中 8 条用例名在 `tests/optimizerwiring` 里**逐条存在**。

**期望的精确定数**（避免施工者用估值糊过去）：

```bash
# 迁入侧的顶层用例数：7 个整文件共 10 个 + dependency_gate_test.go 的 8 个 = 18
grep -h '^func Test' tests/optimizerwiring/*.go | wc -l        # 期望 18
# 留下侧的顶层用例数：dependency_gate_test.go 只剩 3 条
grep -h '^func Test' internal/optimizer/dependency_gate_test.go | wc -l   # 期望 3
# 逐条核对 8 条迁走用例名都在迁入侧（缺失任一即为「搬丢了」）
for n in TestPartiallyUnprobedKeepsCandidateInFront TestUnobservedKeepsFactsButDropsFromFront \
         TestDependencyGateNoticeCarriesSelfRescueInfo TestCandidateGateRollsBackBeforeSkip \
         TestBaselineGateBlocksRunWithRetryableError TestAllCandidatesBlockedAbortsRun \
         TestAllApplyFailuresAbortWithoutClaimingDependency TestMixedApplyFailureAndBlockStillAborts; do
  grep -rq "^func $n(" tests/optimizerwiring/ && echo "OK   $n" || echo "MISS $n"
done                                                          # 期望 8 行全 OK
```

### 6.8 基线（shrink-only + 同 commit）

```bash
RSI_COREHYGIENE_UPDATE=1 $GO test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly -v
grep -c '"path"' docs/governance/core-hygiene-baseline.json   # 期望 98（原 120）
grep -c '"from"' docs/governance/core-hygiene-baseline.json   # 期望 5（原 9）
git status --porcelain docs/governance/core-hygiene-baseline.json   # 期望空（已随 commit 落地）
```
`added` 非空时该命令会直接 `Fatal` 拒写 ⇒ **它同时是「没有新增违规/新边」的判据**。

---

## 7. 风险与遗留

### R1（中）：迁移的机械量最大，出错形态是「编译过但语义漂移」

约 1750 行迁出 + 每文件 `optimizer.` 前缀。真正的风险不是编译（编译器会抓），而是**迁移时顺手「优化」了断言**（比如把 `adapter.Adapter` 接口换掉、把 `*rustadapter.Adapter` 改成接口）。
**对策**：迁移必须是**逐字搬运 + 只加包前缀**。§3.4 的两条 ⚠️（`applyFailsAdapter` / `alternatingApplyBlockingAdapter` 必须保留 `*rustadapter.Adapter` 具体类型）+ §6.7 的用例名逐条核对，是硬门禁。

### R2（中）：`fixedSearcher` 两份的**同名不同包**可能让后来人改错一份

**对策**：两份都写清「为什么有两份」的注释（§4.2 已给全文），并把留下侧那份单独成文件 `searcher_stub_test.go`（名字即寓意：桩的落脚点）。drift 风险实测为零（12 行零逻辑）。

### R3（低）：`tests/optimizerwiring` 与 `tests/adapterwiring` 的职责边界可能糊

两个包都会 import `starrocks`。分层口径（**写进 `tests/optimizerwiring/doc.go`，照 P1b §3.2 的做法**）：
- `tests/adapterwiring`（P1a）：**适配器侧**——依赖探测实现、参数发现形态、apply 语义；
- `tests/optimizerwiring`（P1c）：**优化器接线侧**——门禁结论 → 资格限定 → Pareto 前沿、rollback 时序、统计显著接线、阈值接线。
判据：断言的主语是 `adapter.*` 还是 `optimizer.*`。

### R4（低）：迁移后单跑 `./internal/optimizer` 不再覆盖产品接线

`internal/optimizer` 的 PASS 数会下降：**迁出 18 个顶层 `Test` 函数**（7 个整文件共 10 个 + `dependency_gate_test.go` 的 8 个）及其全部子用例。**这是预期的、正确的**——Core 包的单测不该依赖产品 Adapter。验收以 §6.7 的「两侧合计 ≥ 222 PASS」为准，**不要**盯单包的 PASS 数字。
CI/验收必须**同时**跑 `./tests/optimizerwiring`（§6.5 已列）。**遗留**：若有外部 CI 只跑 `./internal/...`，需要补一条 `./tests/...`。

### R5（登记，不在本批做）：`space.go:29` 的 `FE ~500 + BE ~700`

`space.go` 注释里还有 `（FE ~500 + BE ~700）`，**不含 token ⇒ 不是违规**，但仍是产品指纹。本批**不动**（守卫驱动的范围纪律；且改动会让 diff 与「清零」混在一起，难以 review）。
**遗留**：与 P1a R2（扩词表 `Broker`/`Compaction`/`BE`/`FE`）同一件事，扩词表时一起处理。

### R6（登记）：`nothing_measured_test.go` 既有 gofmt 漂移

`gofmt -l` 会一直报它。本批**不动**（零违规、零造边，不在范围内）。**遗留**：单独一个 chore 提交修格式，避免污染本批 diff。

---

## 8. 施工顺序（一个 commit，中间态不编译就白改）

| 步 | 动作 | 文件 |
|---|---|---|
| 1 | **先搬桩**（否则步 3 一搬就断 8 个文件） | 新建 `internal/optimizer/searcher_stub_test.go`；从 `internal/optimizer/engine_rollback_test.go` 删除 `fixedSearcher` 定义 |
| 2 | 验证留下侧仍能编译（此时什么都没迁，必须全绿） | `go vet ./internal/optimizer` + `go test ./internal/optimizer -count=1`（期望 ok 222 PASS） |
| 3 | 建迁移包骨架 + 两份桩 | `tests/optimizerwiring/doc.go`（归属判据，见 R3）、`helpers_test.go`（`fixedSearcher` 副本） |
| 4 | 迁 7 个整文件（改 package 行 + 加 import + 编译器驱动加前缀 + gofmt） | `dependency_gate_real_e2e_test.go`、`engine_pinned_practical_effect_test.go`、`engine_practical_effect_wiring_test.go`、`engine_qualification_test.go`、`engine_rollback_test.go`、`engine_significance_wiring_test.go`、`serve_matrix_reuse_real_test.go` |
| 5 | 拆 `dependency_gate_test.go`（8 条用例 + 9 个夹具迁走；留 3 条中性用例） | 原地留 `TestBlockedProducesNoQualification`/`TestCandidateDependencyBlockedSaysNotMeasured`/`TestBothExecutionPathsUseSharedMapping` |
| 6 | 三个只改注释的测试文件（9 处） | `domain_unknown_test.go`、`domain_unknown_apply_skip_test.go`、`param_injection_wiring_test.go` |
| 7 | 生产注释中性化 + **`gofmt -w`**（两个文件都有既有漂移） | `space.go`、`engine.go` |
| 8 | 基线再生成（shrink-only） | `docs/governance/core-hygiene-baseline.json` |
| 9 | 判据活性复核（§6.6 a/b/c）+ Tier A 全跑 | — |

> **步 1 必须在步 3/4 之前单独落地并验证**：这是本批唯一「一带十四」的爆点，先把它变成「一带零」再动别的。
> **步 4/5 必须在同一个 commit 内**：`dependency_gate_test.go` 的夹具被两侧引用（留下的 3 条不用，但迁走的 8 条要用），中间态会编译不过。
> **步 7 与 gofmt 同一动作**：`space.go`/`engine.go` 的既有格式漂移必须与注释改动一起 `-w`，否则 §6.4 判据无法达成。

---

## 9. 本批不做的事（防范围蔓延）

| 不做 | 归属 |
|---|---|
| `internal/global`(59) / `knowledge`(25) / `agent`(6) / `worker`(6) / `model`(2) 的 98 处 | P1d–P1f（见 P1b §9） |
| `nothing_measured_test.go` 的 gofmt 漂移 | 单独 chore（R6） |
| `space.go:29` 的 `FE ~500 + BE ~700` 等非 token 产品指纹 | 扩词表时一起做（R5 / P1a R2） |
| 把 `fixedSearcher` 提取成导出的 `internal/optimizertest` 共享包 | 会把测试桩变成生产依赖；12 行重复更便宜（§4.2） |
| 为 `internal/optimizer` 写新的自定义守卫 | 既有文本扫描 + 依赖边扫描已覆盖；新增守卫需自证活性（规则 3），无收益 |
| 把 8 条用例改写成「中性桩」版本留在 Core | 违反规则 3b（手搓生产链）+ 断言会「变绿但失效」（P1b R1）；本批**零新桩** |
| `tests/adapterwiring` / `tests/controlplanewiring` 的任何改动 | 已结项（P1a / P1b） |
| 给 `productTokens` 扩词（`Broker`/`Compaction`/`BE`/`FE`） | 未排期（同 P1a R2） |
