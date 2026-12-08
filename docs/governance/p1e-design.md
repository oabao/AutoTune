# P1e 可实现规格：`internal/model/` + `internal/agent/` + `internal/codingagent/` 去产品化

> 状态：**P1e 产出物**（架构师 高见远）
> 分支：`feat/p1e-model-agent`；基线提交 **`1756ae9`**（`git rev-parse HEAD` 当场核，见 §6.0.4）
> 注：开工时 `main` 为 `a9077fb`，期间前进 `82577e2` → `1756ae9`（均为 AGENTS.md 文档提交）。已在 **`1756ae9`** 上复核守卫基线仍为 **98 / 4**、指纹仍 `9917e827358cac4f` ⇒ 本文全部数字仍成立。
>
> **修订 r2**：team-lead 已裁定拆批（P1e-A 立即开工 / P1e-B 另开规格），并否掉 B1、B2，改提 **B4**。
> 新增 **§7 R4.1（B4 可行性判定 → 结论 B4′）**；**§5.2 已改写为决策留痕**（含我撤回原 B2 推荐的理由）。
>
> **修订 r3**（team-lead 四决策全批后落地）：
> 新增 **§6.0**（基线有效期 / 判据成对 a+b / c 人工证据 / 引用 commit 当场核）；
> **§6.4 重写**（删 `git stash` 判据、删 `-p 1`、`<120s` 升为主检测器、`internal/agent` 测试标为**不阻塞**）；
> **撤回全文「11%」表述**（改为「1/9 负载混合样本」，不套用任何基率，与 `AGENTS.md` 规则 6b 同口径）；
> **§2.2.3 补 `agent.go:1875` 的性质确认**（函数体内注释，非 doc comment，不进 godoc）。
> 上游：`docs/governance/p1-pre-batch-inventory.md` §2/§4/§5.1、`docs/governance/p1c-design.md`、`docs/governance/p1d-design.md`
> 守卫基线：违规 **98** / 依赖边 **4** / 口径指纹 `9917e827358cac4f`

---

## 0. 已完成的自查（写规格前实际跑过的验证）

### 0.1 我实测过的数字与符号

| 项 | 命令 | 实测结果 |
|---|---|---|
| 守卫基线 | `corehygiene` | `status=PASS 基线违规=98 当前违规=98 基线依赖边=4 当前依赖边=4`，指纹 `9917e827358cac4f` |
| 扫描文件数 | 同上 | **485**（p1-pre 记的 503 是 P1a 前口径；指纹未变 ⇒ 口径没漂，只是文件被删/合并） |
| 按类别 | `--by-file` 汇总 | `C1 8 条（2 文件）/ C2 67 条（6 文件）/ C3 23 条（10 文件）` |
| 按目录 | 同上 | `global 3/59`、`knowledge/domain 2/25`、**`agent 4/6`**、`worker 2/6`、**`model 1/2`** |
| P1e 逐文件 | `--by-file \| grep -E 'internal/(model\|agent\|codingagent)/'` | 见 §0.3，**5 文件 / 8 条，全部落在 `comment` 列** |
| `codingagent` | `grep -rniE 'starrocks\|pulsar'` + `grep -rn 'internal/adapter'` | **违规 0 / adapter import 0**（连 `internal/adapter` 都不 import） |
| 违规原文 | `grep -niE 'starrocks\|pulsar'` 逐文件 | 8 条全是 `//` 行注释，见 §0.3 |
| `internal/agent` 测试基线 | `go test ./internal/agent -count=1 -v` | **177 = 171 PASS + 6 SKIP + 0 FAIL**（一次全绿）；**复跑 308.092s FAIL**（见 §6.4） |
| `internal/model` / `codingagent` 基线 | `go test ./internal/model ./internal/codingagent -count=1` | `ok 0.485s` / `ok 0.548s` |
| `runSourceOptimization` 扇入 | `grep -rn 'runSourceOptimization(' internal/agent/*_test.go` | **11 处调用，跨 7 个测试文件** |
| 造边文件逐个的未导出符号依赖 | 逐文件 `grep` + 逐个 `grep -n 'func .*<sym>'` 确认定义位置 | 见 §4.2 矩阵（**`prompt` 是假阳性，已剔除**） |

`scan.go:20-23` 的类别定义（**这是本文全部结论的口径基准**）：

```go
classIdent   = "C1" // 标识符
classString  = "C2" // 字符串字面量（含 struct tag）
classComment = "C3" // 注释（按 *ast.Comment 单行统计）
```

`--by-file` 的 TSV 列序是 **`ident / comment / string`**（`scan.go` 表头自证）。**列序不是 C1/C2/C3 顺序**，这正是简报误读的来源，见 §0.2 修正 ①。

### 0.2 我对简报的 **6 处修正**（全部实测，不是估算）

#### ① ★ 8 处违规全是 **C3 注释**，不是 **C2 字符串** —— 风险等级从「可能改行为」降到「零行为变更」

简报写「**全是 C2 字符串，0 个 C1/C3**」「本批是 C2 字符串，风险等级不同」。

实测 `--by-file` 原始输出（逐字）：

```
PROD	internal/agent/agent.go	0	1	0
TEST	internal/agent/candidate_skip_test.go	0	2	0
TEST	internal/agent/domain_unknown_test.go	0	1	0
TEST	internal/agent/rollback_qualification_test.go	0	2	0
PROD	internal/model/program_registry.go	0	2	0
```

按 `ident/comment/string` 读：`string` 列**全 0**，`comment` 列合计 8 ⇒ **8 条 C3 注释，0 条 C2 字符串，0 条 C1**。

三重独立佐证：

1. **代码口径**：`scan.go:21` `classString = "C2"`，`scan.go:22` `classComment = "C3"`。C2 是字符串、C3 是注释，与简报的「C2=字符串」标签一致；但**值是 0**。
2. **类别总数自洽**：全仓 `C3 23 条（10 文件）`。P1e 占 5 文件 / 8 条 ⇒ 全是 C3。若 P1e 是 8 条 C2，则 C2 总数 67 里含这 8 条，而 C2 只有 6 个文件（global 系 + knowledge 系），**装不下 agent/model 的 5 个文件**。
3. **原文自证**：8 条命中行逐条 `grep` 出来，全部是 `//` 开头（§0.3）。**没有任何一处是引号内的字符串字面量。**

> **为什么这条修正重要**：简报据此判断「本批是 C2 字符串 ⇒ 风险等级高于 P1c，需先查清是否参与判定/序列化/用户可见」。实测这 8 处既不参与判定、也不序列化、更不用户可见 —— 它们**与 P1c 的 4 处生产注释完全同性质**。所以 §2 的结论是「零行为变更」，与 P1c 同级，而不是更高。
>
> `p1-pre` §2 的 P1e 行本来就写对了：`C1=0, C2=0, C3=8`。简报是把它读成了「C2=8」。**p1-pre §3 的列标题（`C1/C2/C3=字符串/注释`）与 §1 的警告（`C2=注释、C3=字符串`）自相矛盾，两处都别引用；以 `scan.go:20-23` 为唯一准绳。**

#### ② 造边文件是 **8 个**，不是 11 个

简报写「涉及 11 个 agent 文件（10 test + 1 生产 `source_evidence.go`）」，「4 处 adapter/sourceutil ← 白名单」。

实测 `grep -rn 'adapter/(jsadapter|rustadapter|sourceutil)' internal/{model,agent,codingagent}/`：

```
internal/agent/agent.go:28                      sourceutil   ← 生产，白名单
internal/agent/source_evidence.go:8             sourceutil   ← 生产，白名单
internal/agent/source_evidence_test.go:9        sourceutil   ← 测试，白名单
internal/agent/worktree_test.go:9               rustadapter  ← 造边
internal/agent/worktree_test.go:10              sourceutil   ← 白名单
internal/agent/concurrency_docker_test.go:12    jsadapter    ← 造边
internal/agent/concurrency_docker_test.go:13    rustadapter  ← 造边
internal/agent/config_isolation_test.go:12      jsadapter    ← 造边
internal/agent/dependency_gate_test.go:21       jsadapter    ← 造边
internal/agent/reason_surface_test.go:10        jsadapter    ← 造边
internal/agent/rollback_docker_test.go:14       rustadapter  ← 造边
internal/agent/source_optimization_docker_test.go:14  rustadapter ← 造边
internal/agent/worktree_source_test.go:12       jsadapter    ← 造边
```

`deps.go:195-205` 的 `isForbiddenTarget`：`internal/adapter/sourceutil` **明确豁免**（`return sub != "sourceutil"`）。所以：

| 集合 | 文件数 | 明细 |
|---|---:|---|
| import 了 jsadapter | **5** | concurrency_docker / config_isolation / dependency_gate / reason_surface / worktree_source |
| import 了 rustadapter | **4** | concurrency_docker / rollback_docker / source_optimization_docker / worktree_test |
| 造边文件（并集） | **8** | 上面 5 ∪ 4，concurrency 重叠 ⇒ 5+4−1 = **8** ✓ 与 p1-pre §4「P1e｜2｜8」逐字吻合 |
| 只 import sourceutil（**不造边**） | **3** | `agent.go`（生产）、`source_evidence.go`（生产）、`source_evidence_test.go`（测试） |
| 简报口径的并集 | 11 | 8 造边 + 3 个 sourceutil-only。**多算 3 个** |

⇒ 简报的「11 个」= 8 个真造边 + 3 个白名单-only。**P1e 的造边工作量是 8 个文件，不是 11 个。**

#### ③ 「`source_evidence.go` 生产文件 import 了产品包」—— **不成立，无生产产品依赖**

简报要我核实：「`source_evidence.go` **生产文件**也 import 了产品包？若是，比测试依赖严重得多」。

**实测结论：不是产品包。** `source_evidence.go:8` 与 `agent.go:28` import 的都是 `internal/adapter/sourceutil`，而 `sourceutil` 是 `naming.go:70` 显式登记的**语言无关中性共享包**（`exemptDirs`），并被 `deps.go:202` 在依赖边判定里**明确豁免**。

⇒ **`internal/agent` 的生产代码零产品依赖**。所有 JS/Rust 接触点都在 `*_test.go` 里。这是本批最好的一条消息：**不存在「生产依赖」这个严重情形**。

#### ④ 真实范围 = **13 个文件**，且 5∪8 **零重叠**

| 集合 | 文件 |
|---|---|
| 有文本违规（5） | `agent.go`(P)、`program_registry.go`(P)、`candidate_skip_test.go`、`domain_unknown_test.go`、`rollback_qualification_test.go` |
| 造边（8） | `concurrency_docker_test.go`、`config_isolation_test.go`、`dependency_gate_test.go`、`reason_surface_test.go`、`rollback_docker_test.go`、`source_optimization_docker_test.go`、`worktree_source_test.go`、`worktree_test.go` |
| **交集** | **∅（0 个）** |
| **并集** | **13** |

⇒ 简报问「真实范围可能远大于 5+11，请自己算清」：**是 13**，不是 16。因为造边集是 8（不是 11），且两集不相交（5+8=13）。`codingagent` 贡献 0。

#### ⑤ `codingagent` **早已在扫描根内**，且已达标

简报要我「核实它是否真已在守卫扫描根内」。

`naming.go:45`：`checkedPackages` 含 `"internal/codingagent"`（递归扫描）。⇒ **已在口径内，无需任何登记改动。**
实测：违规 0、`internal/adapter` import 0。⇒ **本批对 `codingagent` 零动作**，它是「证明口径已覆盖」的样本，不是工作项。

#### ⑥ ★ 两条依赖边**无法在「不动生产 API / 不改生产行为」的前提下清零** —— 本批唯一阻塞

这是本次分析最重要的结论，简报预期「4 → 2」在技术上不可达。详见 §4。**按简报的硬要求「若发现要改生产 API 或生产行为，先停下报告」，本项已停并在 §5 给出拆批方案。**

### 0.3 8 条违规原文（逐行，行号已 `grep -n` 确认）

| # | 文件:行 | 类别 | 原文 |
|---|---|---|---|
| 1 | `internal/model/program_registry.go:25` | C3 | `// AdapterID 是解析程序的适配器 ID（如 go-adapter / starrocks-adapter）。` |
| 2 | `internal/model/program_registry.go:37` | C3 | `// DomainAdapter 是可选的领域适配器 ID（如 starrocks-adapter）。` |
| 3 | `internal/agent/agent.go:1875` | C3 | `// 之前会把全部参数用默认值补全，导致大参数空间（如 StarRocks 890 个参数）` |
| 4 | `internal/agent/candidate_skip_test.go:51` | C3 | `// 与 8 个内置 demo 同形。真实的 php/csharp/pulsar/starrocks 都实现了` |
| 5 | `internal/agent/domain_unknown_test.go:29` | C3 | `// unknownDomainParam 是 StarRocks BE 参数的真实形态：有当前值，没有边界。` |
| 6 | `internal/agent/rollback_qualification_test.go:43` | C3 | `// 这正是当前生产里 php / csharp / pulsar / starrocks 的形态。` |

**计数校验**：#1 含 1 token（starrocks）；#2 含 1（starrocks）；#3 含 1（StarRocks）；#4 含 2（pulsar + starrocks）；#5 含 1（StarRocks）；#6 含 2（pulsar + starrocks）。
合计 `1+1+1+2+1+2 = 8` ✓ 与守卫 8 条逐条吻合。**这同时证明了守卫「每个节点 × 每个 token = 1 条」的口径**（`scan.go:490-493`）：#4/#6 一行两词 ⇒ 两处违规。

---

## 1. 一句话结论

**P1e 必须拆成两批**，因为两半的性质完全不同：

1. **P1e-A（文本，可立即开工）**：8 处违规 **全是注释**，逐处中性化即清零。**生产行为零变更、生产 API 零变更**。违规 `98 → 90`。工作量 ≈ P1c 的 2 倍（8 vs 4 处），但**风险与 P1c 同级**（纯注释）。
2. **P1e-B（依赖边，**被阻塞**）**：8 个造边文件里有 **6 个依赖 `internal/agent` 的未导出生产符号**，其中 4 个依赖 `runSourceOptimization`（190 行 `*Runner` 方法，全仓 11 处测试调用点）。这 4 个文件是**两条边的共同持有人** ⇒ 边清不掉的根因是**一个方法**。不动生产就无法清边；要动就是要么导出生产 API（`AGENTS.md` 明令禁止「只为测试导出」），要么把这 1101 行测试改写到 `Runner.Run` 上（P1b 先例，但断言面会变）。

**本批（P1e-A）交付文本部分；P1e-B 需要 team-lead 在 §5 的三选一里做一个决定后再单独开规格。**

---

## 2. 生产代码 2 处：纯注释中性化（唯一方案）

### 2.0 ★ 范围边界（**先读这条，否则会改错批次**）

守卫会同时报出**别的批次**的违规。**P1e-A 只动 8 条，一个都不许多改：**

| 目录 | 违规 | 批次 | P1e-A 是否动 |
|---|---:|---|---|
| `internal/model` | **2** | **P1e-A** | ✅ 动（§2.2.1 / §2.2.2） |
| `internal/agent` | **6** | **P1e-A** | ✅ 动（§2.2.3 + §3 的 3 个测试文件） |
| `internal/knowledge/domain` | 25 | **P1f** | ❌ **不动** |
| `internal/worker` | 6 | **P1f** | ❌ **不动** |
| `internal/global` | 59 | **P1f** | ❌ **不动** |
| **P1e-A 合计** | **8** | | 改完 98 → **90** |

**为什么必须显式写**：如果不划边界，工程师顺手把 `knowledge/domain` 的 25 条也改了，
守卫会从 98 掉到 **73** 而不是 90 ⇒ **§6 全部判据错位**，而且把 P1f 的活混进了 P1e 的 PR
（违反「每批 diff 只含本批范围」）。

**⇒ 判据**：改完后守卫必须是 **90**。**若出现 73 / 65 之类的数字，说明改超范围了，立即回退超出部分。**

### 2.1 先回答简报的问题：它们是什么语义

简报问：「是注释、字符串、还是标识符？如果是字符串：参与判定 / 序列化 / 用户可见？」

| 问题 | `program_registry.go:25/37` | `agent.go:1875` |
|---|---|---|
| 形态 | **`//` 行注释（doc comment）** | **`//` 行注释（函数体内说明）** |
| 是否字符串字面量 | ❌ 否（`string` 列为 0） | ❌ 否 |
| 是否标识符 | ❌ 否（`ident` 列为 0） | ❌ 否 |
| 参与判定 | ❌ 否。`AdapterID`/`DomainAdapter` 字段本身是 `string`，但产品名只出现在**注释里的举例** | ❌ 否 |
| 序列化 / 用户可见 | ❌ 否。GORM `json:"adapter_id"` 序列化的是**字段值**，不是注释 | ❌ 否。注释不进 `emit()` 事件、不进报告 |
| 编译产物 | 不参与（`go build` 丢弃） | 不参与 |

⇒ **结论：改这 3 处注释 = 零行为变更、零生产 API 变更。不需要停机报告，可以按 §2.2 直接施工。**
这正是简报担心的「生产 2 处」的真实结论：**不是字符串，是注释，风险等级与 P1c 相同。**

### 2.2 逐处改法（唯一方案，行号为改动前原文行号）

#### 2.2.1 `internal/model/program_registry.go:25`

```diff
-	// AdapterID 是解析程序的适配器 ID（如 go-adapter / starrocks-adapter）。
+	// AdapterID 是解析程序的适配器 ID（如 go-adapter / java-adapter）。
```

**为什么选 `java-adapter`**：`AdapterID` 的语义是「**解析程序的**语言适配器」。原文举的 `go-adapter` 是语言适配器，`starrocks-adapter` 是**领域**适配器 —— 原文第二个例子其实举错了类别。改用 `java-adapter`（全仓真实注册 ID，实测 `grep -rhoE '"[a-z]+-adapter"'` 命中）后：① 去掉产品名；② 两个例子**同类别**（都是语言适配器），语义比原文更准；③ **不是悬空引用**（P1c 纪律：注释指向不存在的符号与悬空指针同性质）。

#### 2.2.2 `internal/model/program_registry.go:37`

```diff
-	// DomainAdapter 是可选的领域适配器 ID（如 starrocks-adapter）。
+	// DomainAdapter 是可选的领域适配器 ID（领域适配器由 Composition Root 提供，Core 不感知具体领域）。
```

**为什么不换成另一个产品 ID**：`DomainAdapter` 的取值域**在语义上就是产品**（`p1-pre` §8 的 S1/S2：领域适配器的方法集本身就是产品结构）。换成任何具体领域 ID 都只是把产品名从一个换成另一个 ⇒ **删掉举例，改为陈述「谁提供它」**。这同时把 positioning §10.1 的口径写进了注释：Core 不感知领域，领域由 Composition Root 注入。

#### 2.2.3 `internal/agent/agent.go:1875`

```diff
-	// 之前会把全部参数用默认值补全，导致大参数空间（如 StarRocks 890 个参数）
+	// 之前会把全部参数用默认值补全，导致大参数空间（如某个配置中心式目标 890 个参数）
 	// 的候选在 ApplyConfiguration 时把不可变静态参数也一并下发而失败。
```

> **已按实际施工文本对齐**：工程师在 `619cfef` 落地为「**某个配置中心式目标**」，不是本文原写的「某个数据库」，
> team-lead 已验收该 commit。两者都满足「有类别、无产品名、保留 890」三条要求；
> 「配置中心式目标」更贴本仓术语（与 `domain_unknown_test.go` 的「配置中心式目标参数」一致）。
> **本节以 `619cfef` 的实际文本为准**，保留「某个数据库」的推理过程供后来人理解为什么不能用「某个调度器」。

**为什么必须保留「890 个参数」**：这条注释的**全部价值**是解释「参数空间大 ⇒ 补全默认值会踩到不可变静态参数」。删掉数量就只剩「参数空间大」这个空话。产品名可替换，**数量级是论据**。只删产品名，论据完整保留。

**为什么不能说成「某个调度器」**：890 个参数是**数据库配置空间**、且有「不可变静态参数」这一概念，调度器没有。
（「某个调度器」是 team-lead 上一轮给出的措辞，他已确认认错；这条保留下来是因为它是个**事实校正**的样例，
不是措辞偏好。）

#### 2.2.3.1 ★ `agent.go:1875` 的性质确认（team-lead 提问：是注释还是 doc comment？会不会进 godoc？）

**结论：是「函数体内的普通注释」，不是 doc comment；不进 godoc；不用户可见。按原改法即可，无需更谨慎。**
（`p1a-fix2` 那类「用户可见文案」的风险**不适用**。）

实测证据（`sed -n '1869,1880p' internal/agent/agent.go`，缩进为 1 个 tab）：

```go
// ---- 归一化与兜底 ----                                    ← 1870 分节注释

// normalizeConfig 将模型输出的配置归一化到搜索空间（类型/范围钳制，丢弃未知参数）。  ← 1871 doc comment
func normalizeConfig(raw map[string]interface{}, space *optimizer.SearchSpace) map[string]interface{} {  ← 1872 声明
	// 只保留候选明确要改的参数，未提到的参数保持系统当前值。   ← 1873 函数体内注释
	//                                                      ← 1874
	// 之前会把全部参数用默认值补全，导致大参数空间（如 StarRocks 890 个参数）  ← 1875 ★ 命中行（体内）
	// 的候选在 ApplyConfiguration 时把不可变静态参数也一并下发而失败。   ← 1876
	out := make(map[string]interface{}, len(raw))          ← 1877
```

三条判据，逐条排除「用户可见」：

| 判据 | 实测 | 结论 |
|---|---|---|
| 是否 doc comment | doc comment 是 **1871**（`// normalizeConfig …`），紧随其后就是 **1872 的函数声明**。**1875 在声明之后、函数体内** ⇒ 它是 body comment | 不是 doc comment |
| godoc 会不会展示 | godoc 只把 **紧邻声明的** doc comment 作为函数说明。1875 不在 doc 组内 ⇒ 不进函数的 godoc 页 | 不进 godoc |
| 所属函数是否导出 | `normalizeConfig` 首字母**小写** ⇒ 未导出。即使 1871 的 doc 也只对包内可见（`godoc -u` 才显示） | 连 doc 层都不对外 |

⇒ **三重排除**：非 doc comment + 不在 doc 组 + 所属函数未导出。**这条改动的可见性为零**，与 `program_registry.go` 的两处（导出类型字段的 doc comment，但那也只对 Go 开发者可见、不进任何 API 响应/前端）都属「源码可读性」层面，**都不进用户界面**。

> 对照 `p1a-fix2` 处理过的「用户可见文案」：那类是**运行期字符串**（告警、错误、事件消息），会进入 API 响应或前端展示。本批 8 处**全部是编译期丢弃的注释**，两者性质不同，风险等级不同。

### 2.3 必须 `gofmt -w`（**只格式化这 5 个文件**）

只 `gofmt -w` 本批改动的 5 个文件：

```bash
/Users/zmb/rsi-toolchain/go/bin/gofmt -w \
  internal/model/program_registry.go internal/agent/agent.go \
  internal/agent/candidate_skip_test.go internal/agent/domain_unknown_test.go \
  internal/agent/rollback_qualification_test.go
```

**★ 不要整目录格式化**：实测基线 `1756ae9` 上 `internal/agent` 有 **2 个既有漂移文件**
（`adapter_identity_test.go`、`source_stage.go`，详见 §6.5.1）。整目录 `gofmt -w` 会把它们一并格式化，
**产生非注释行改动 ⇒ 判据 a 直接红**，并把纯注释 PR 变成混入无关格式化的 PR。
**这 5 个目标文件本身都是 gofmt 干净的**（实测），所以对它们 `gofmt -w` 是**无操作**，留着只为兜底。

---

## 3. 测试文件 3 处违规：纯注释中性化（唯一方案）

这 3 个文件**只改注释，不迁、不改桩、不动 import**。它们的造边属性全部归 P1e-B（§4）。

#### 3.1 `internal/agent/candidate_skip_test.go:51`

```diff
-// 与 8 个内置 demo 同形。真实的 php/csharp/pulsar/starrocks 都实现了
-// DependencyObserver —— 不实现反而不像它们。
+// 与 8 个内置 demo 同形。语言类适配器都实现了 DependencyObserver，
+// 不实现的话，这个桩就不像它要模拟的那一类。
```

**采用 team-lead 的「语言类适配器」定稿（选项 A），不是「列举 8 个 + 都」也不是「绝大多数」。**

**改动范围是第 51–52 行（共 2 行注释）。** 第 52 行本身不含产品词（无违规），但它是同一句话的后半
（「—— 不实现反而不像它们」），**论证结构一变就必须连它一起改**；两行都是注释，判据 a 仍为 0。

**事实基础：8/8 成立，而且「语言类」不是自造词 —— 它有代码级定义（工程师 software-engineer-8 查出）**

`internal/adapter/manifest.go:18` 定义了枚举值：

```go
AdapterTypeLanguage AdapterType = "language"  // Language Adapter：语言特有能力
```

**声明 `AdapterTypeLanguage` 的 adapter 恰好 8 个，且 8/8 都实现了 `ObserveDependencies`：**

| adapter | 声明位置 |
|---|---|
| cppadapter | `cppadapter.go:41` |
| csharpadapter | `csharpadapter.go:816` |
| goadapter | `goadapter.go:383` |
| javaadapter | `javaadapter.go:42` |
| jsadapter | `manifest.go:46` |
| phpadapter | `manifest.go:101` |
| pyadapter | `adapter.go:23` |
| rustadapter | `manifest.go:74` |

⇒ **这条断言可对机械检查**：`grep -rn AdapterTypeLanguage internal/adapter/*/` = 8 个，与「8/8 实现观察器」逐一对上。
对照组：`pulsar` / `starrocks` 声明的是 `AdapterTypeDomain`（`pulsar.go:463` / `starrocks.go:760`）。

**★★ 更强的一层：这 8 个的实现是「编译期保证」—— 但量词只到「现有集合」，不含新增（QA 收窄，我复核）**

**10 个 adapter 都有编译期接口断言**（QA 检出、我复核到全量）：

```go
// 例：internal/adapter/rustadapter/dependency.go:20-24
// 编译期断言：漏实现就编译不过，而不是运行期退化成 UNOBSERVED。
var (
	_ adapter.DependencyObserver            = (*Adapter)(nil)
	_ adapter.DependencyObservationReporter = (*Adapter)(nil)
)
```

| 有 `var _ adapter.DependencyObserver` 的 10 个 | 位置 |
|---|---|
| cpp / csharp / go / java / js / php / py / rust（**8 个语言类，全覆盖**） | 各自 `dependency.go:21~32` |
| pulsar | `pulsar/dependency.go:46` |
| starrocks | `starrocks/dependency.go` |

**`internal/adapter/remote` 既无实现、也无断言** —— 与本节下面的边界完全一致。

**⇒ 对现有这 8 个**：删掉实现就**编译不过** ⇒ ① 不是「本次人工核过的库存断言」，而是**被编译器钉住的性质**。这比「8/8 核过」强一个数量级。

**★ 但量词必须收窄 —— 新增适配器不受约束（QA software-qa-engineer-5 实测，这是本轮最后一次纠正）**：

`DependencyObserver` 是**可选接口**（`dependency.go:133`，不在 `sdk.go` 的 `Adapter` 方法集里）。全仓**没有任何机制**要求新增适配器实现它：

```
$ grep -rn "AllAdapters\|AdapterContract\|EveryAdapter\|所有适配器" --include=*_test.go .
→ 只有 2 条，主题都不是 DependencyObserver：
   config_shape_test.go:55              TestAllAdaptersUseApplyConfig
   evidence_chain_experiment_test.go:233 TestEveryAdapterEmitsOutputHash
```

⇒ **一个新增的第 9 个语言类适配器，可以既不实现观察器、也不写断言，而什么都不红。**

**So ① 的准确量词是**：

| 说法 | 对不对 |
|---|---|
| 「语言类适配器都实现了」= **永久不变量** | ❌ **过度** —— 只覆盖现有集合 |
| 「**现有** 8 个语言类都实现了（删改自愈，新增不保证）」 | ✅ **准确** |

**⇒ 残留缺口（登记为遗留，不在本批修）**：若要让 ① 成为不变量，需要一个**自维护**的判据 ——
遍历 `internal/adapter/*/`，凡声明 `AdapterTypeLanguage` 的目录，其生产文件必须含 `_ adapter.DependencyObserver`。
**不能写成硬编码清单**：现成先例 `config_shape_test.go` 的 `adapterApplyConfigFiles` 就是硬编码 8 个 ——
**新增适配器不会自动进列表，测试照样绿**（列表型判据自己会过期）。
**判据的主语必须由代码自己产出，不能由人维护清单** —— 与 ① 用 `AdapterTypeLanguage` 而不用「8 个目录名」是同一条理由。

> **一个必须记下的边界（否则这句话将来会被推翻）**：`internal/adapter/remote` **没有静态声明 Type** ——
> 它用 `adapter.AdapterType(em.Type)`（`external_manifest.go:57`）/ `row.Type`（`manager.go:462`）
> **从运行期 manifest 动态取得类型**。所以远程代理**在运行期可以自称任意类型（含 `language`）却不实现观察器**。
> ⇒ 「语言类适配器都实现了」在**包内静态声明**的意义上为真；对**远程动态类型**不成立。

**★ 这是「结构性可能」，不是「理论边角」—— 两道关卡都拦不住（工程师 software-engineer-8 补验，我复核）**：

| 关卡 | 实际行为 | 拦得住吗 |
|---|---|:---:|
| **manifest 校验** `registry.go` | `switch m.Type` 接受 `generic` / `language` / `domain` 三者；`Type == language` 时**只要求 `Language` 非空** | ❌ **拦不住** —— 外部 manifest 填 `Type=language` + `Language=xxx` 即通过 |
| **接口约束** `sdk.go` 的 `Adapter` | `ObserveDependencies` **不在 `Adapter` 的接口方法集里**（它是可选的 `DependencyObserver`，`dependency.go:133`） | ❌ **拦不住** —— 校验通过 ≠ 实现了观察器 |

⇒ **一个 `Type=language` 却不实现 `DependencyObserver` 的适配器可以合法存在。** 这条边界因此必须留档。

> **★ 定位：这是 `remote` 的设计使然，不是缺陷，不要「修」它。**
> `remote` 的类型本来就由**外部 manifest** 决定（本包不校验外部 manifest，`remote/` 内无 `ValidateManifest` 调用），
> 这正是「远程代理」的意义。**本句的主语是「包内静态声明的语言类适配器」**（即 8 个内置的），
> 远程代理运行期自称 `language` 属于**另一个层面**的问题。
> ⚠️ 若有人把这条边界当成待修缺陷去改 `remote` 或给注释加限定，会把本句原有论证削弱 —— **不要那样做**。

**为什么不用「列举 8 个 + 都实现了」**：那个句式会被读成「真实适配器的全集就是这 8 个」，
而 `internal/adapter/remote` **也是真实适配器**且**不实现** `ObserveDependencies`
（`remote_adapter.go:13` `RemoteAdapter`，生产接线可达：`cmd/rsi-web/main.go:523` → `remote/manager.go` → `NewRemoteAdapter`，`grep ObserveDependencies internal/adapter/remote/` 为空）。
⇒ **只要存在这一个反例，「不实现反而不像它们」这个论证就永远不成立**，列 8 个还是 4 个都一样。

**为什么不选「绝大多数真实适配器」（选项 B）**：它虽然有 10/11 支撑、可证伪，
但仍是**库存断言** —— 这类断言每次 adapter 增删都会重新过期。团队已定规律：
**「X 里有哪些 Y」这类枚举不该写进注释；写「为什么需要这个 fixture」比写「生产里谁是这样」稳定。**

**新论证为什么成立且稳定**：它把主语从「生产里有哪些适配器」换成「这个桩要模拟哪一类」——
`语言类适配器` 是 `manifest.go:18` 的**枚举值 `AdapterTypeLanguage`**，不是一份名单；
新增语言类 adapter 必然要声明该类型，只要它按约定实现 `DependencyObserver`，这句话照旧成立。

> ⚠️ **同类既有缺陷（不在本批范围）—— 共 3 处，全部已登记为遗留**：
>
> | # | 位置 | 原文 | 为什么现在是假的 |
> |---|---|---|---|
> | 1 | `internal/adapter/dependency_reconcile.go:66` | 「现有 Rust/C++ Adapter 都没实现 DependencyObserver」 | `rustadapter/dependency.go` 与 `cppadapter/dependency.go` **现在都实现了** |
> | 2 | `internal/controlplane/reconcile_stage_test.go:303` | 「无法观测（codex B1：真实 Adapter 都没实现 DependencyObserver）」 | 同上，所有 adapter 都实现了 |
> | 3 | `internal/controlplane/reconcile_stage_test.go:325-327` | 「为什么不一律 BLOCKED：现有 Rust/C++ Adapter 都没实现…」 | 同上 |
> | **4** | **`internal/controlplane/stage_handler.go:308`（生产文件）** | 「（Adapter **还没**实现 DependencyObserver）」—— 它是 `AllowUnobserved` 字段的**文档理由**（`// 设为 true 时判 UNOBSERVED 并标资格受限 —— 用于过渡期`） | 同上，**且所有 adapter 都实现了** ⇒ 「过渡期」的定性已过期 |
>
> **★ 第 4 处是 QA 与我最初都漏掉的**：QA 的模式是「都没实现 / 都未实现 / 均未实现」，**漏了「还没实现」这种单数措辞**。
> 扩大成 `还没实现|尚未实现|未实现 DependencyObserver|没实现 DependencyObserver` 才补到。
> ⇒ **检索「某类假陈述」时，模式必须覆盖措辞变体，不能只覆盖自己想到的那几种。**
> 它也是**生产代码里的**（不是测试注释），且给 `AllowUnobserved` 定了性为「过渡期」——
> **若「过渡」已完成，这个字段是删还是重定理由，是个真问题。**
>
> **★ 第 3、4 处不是「改字」能解决的 —— 它们是设计决策的理由，必须先重定理由。**
> 第 3 处论证的是「宽松模式为什么不一律 `BLOCKED`」；第 4 处是 `AllowUnobserved` **字段本身的定性**（「用于过渡期」）。
> 现在所有 adapter 都实现了 `DependencyObserver`，**这两个前提都没了**。但「宽松模式该不该保留」是另一个问题 ——
> 可能仍然该保留（外部 / remote / 第三方接入可能不实现），只是**理由必须换掉**（「现有适配器还没实现」→「外部/远程可能无法观测」）。
> ⇒ 若有人只把「都没实现」改成「部分未实现」，会把真问题掩盖过去。**这两条必须先定设计理由，再改文本。**
>
> **共性是：这 4 处都不含产品词 ⇒ `corehygiene` 全绿。** 这正是 §6.0.3「c 存在的唯一理由」——
> **「陈述漂移」是一类不会触发任何机械判据的缺陷**，只能靠 c（事实保真）+ 人工查证发现。
> 本轮 c 抓到 3 处（① ② ③ 三处修正）+ 遗留 **4** 处 = **7 处，全部未触发任何守卫**。

**★ 排除项清单（QA 穷举 20 处命中后分类：4 真 + 16 正当）—— 不写这条，后人会白改**

| 类别 | 处数 | 例子 | 为什么正当 |
|---|---:|---|---|
| **归档报告** | 9 | `docs/archive/acceptance/phase-4-stage-report-0{5,7,8}.md` | 历史验收记录，**按定义是过去的真话** |
| **本规格自身** | 5 | 本节及 §3.2/§3.3/§6.0.3 | 正在**登记**这 4 处漂移、或**引用** ① 的原文 |
| **已完成记录** | 1 | **`docs/development/phase-4-backlog.md:132`** ← **陷阱** | 见下 |
| **测试夹具** | 1 | `tests/controlplanewiring/dependency_observer_e2e_test.go:175` | `Observer: struct{}{}, // 不实现 DependencyObserver` —— **故意不实现**，是夹具语义 |

**★ `phase-4-backlog.md:132` 必须单独点明**（否则按字面搜的人一定改它）：

```
| N4 | **Adapter 未实现 `DependencyObserver`** —— 真实带依赖实验会 UNOBSERVED/BLOCKED | … | ✅ PR #127；接口下沉 `adapter` + **10 个 Adapter 全实现**（starrocks/pulsar 真探测） |
```

**前半句是「问题描述」，后半句是「✅ 已解决」** —— 这是 backlog 的条目格式，不是假话。
**改了它等于抹掉「这个问题已经解决」的历史。**

**★ 检索失败的第 4 种模式：跨行陈述（QA 自己第一遍也漏了）**

第 3 处是这样写的：

```
:325  // 为什么不一律 BLOCKED：现有 Rust/C++ Adapter 都没实现      ← 否定词在这行
:326  // DependencyObserver，一律阻断会让**所有带依赖的真实程序     ← 关键词在这行
```

**否定词与关键词分居两行 ⇒ 按行匹配必然漏。** 搜「某类陈述」必须用 `-A`/`-B` 上下文，或先合并段落再匹配。

**四种失败模式汇总**（本批实测，全部真实发生，**分属四个不同维度**）：

| # | 维度 | 失败模式 | 本批实例 |
|---|---|---|---|
| ① | **词** | 只搜「都没实现」，漏「还没实现」 | 第 4 处（`stage_handler.go:308`） |
| ② | **格式** | `"DependencyObserver = "` 单空格，漏 gofmt 对齐 | 我差点否掉 QA 的编译期断言 |
| ③ | **标识符** | `(*Adapter)(nil)` 漏 `(*GoAdapter)(nil)` | QA 漏 `goadapter` |
| ④ | **行结构** | 否定词与关键词不在同一行 | 第 3 处 |

⇒ **共同结论：「我搜过了」≠「我搜全了」。** 搜完返回 0 时，必须**先验证模式本身**（`AGENTS.md` 规则 7l）。

**★ 事前 vs 事后（QA 指出我的措辞比它更准）**：
- **事后**：「跑出 0 → 换一种查法复现」—— **依赖「我会怀疑」**
- **事前**：写模式时就把每个可变部分（空格、名字、措辞、时态）**要么放宽、要么枚举**，并加一条结构维（`-A/-B`）—— **不依赖任何自觉**

⇒ 纪律应写成**事前要求**，不是事后补救。且**必须机械化**（脚本/封装函数），不能靠记 ——
本批实证：QA 上一轮刚实测确认「`-E` 不支持 `\s`」，下一轮自己又用了 `\s`，返回干净的 0。

> **★ 但这四种不构成「穷尽清单」（QA 提出，我采纳）**：错法枚举的问题是**永远不知道有没有第 5 种** ——
> 本批就从 3 种长到 5 种，我又加了 4 个维度。**而「时机」是封闭的**：写模式 / 读结果 / 交接 / 判真假，
> 四个动作穷尽了一个判据的生命周期。
>
> | 时机 | 用什么 | 回答什么 |
> |---|---|---|
> | **写模式时** | 上表四维（词 / 格式 / 标识符 / 行结构）+ 范围与 base | 我有没有漏掉某个变体 |
> | **读结果时** | 失效可见性表（各种失效都像「一个合理的答案」） | 这个数字可不可信 |
> | **交接时** | 引用元组（命令原文 / 模式原文 / scope / 视图 / 读取时刻） | 别人能不能复现 |
> | **判真假时** | 命中必读原文 | 这句话是肯定还是否定 |
>
> ⇒ **纪律应按「什么时候用」组织，而不是按错法枚举** —— 因为「时机」可穷尽，「错法」不可穷尽。

**另一处判为不需要改**：`tests/controlplanewiring/dependency_observer_e2e_test.go:7` 的
「本任务的核心缺陷正是『8 个 Adapter 全都没实现接口』」是**历史陈述**（该缺陷是这条测试存在的原因），
不是「现在仍如此」，读作历史背景自洽。**改了反而丢掉「为什么必须用真 Adapter」这个理由。**

#### 3.2 `internal/agent/domain_unknown_test.go:29`

```diff
-// unknownDomainParam 是 StarRocks BE 参数的真实形态：有当前值，没有边界。
+// unknownDomainParam 是「领域参数」的真实形态：有当前值，没有边界。
```

⚠️ **本文件有守卫抓不到的遗留，登记为 R2（§7）**：函数体 `internal/agent/domain_unknown_test.go:31-33` 的
`Name: "compaction_threads"` / `Scope: "be"` 是**产品专属载体**（BE = 领域后端；`compaction_threads` 是该领域独有参数），但**不含 `starrocks`/`pulsar` 词 ⇒ 守卫抓不到**。这正是 `p1-pre` §8 记录的 S 类问题形态（「改完还是产品结构」）。
**本批不改它**：改 `Scope: "be"` 会改变这个夹具所模拟的参数形态，进而可能改变 `clamp` 边界用例的覆盖（该文件 L24-27 明确写着「巧合必须写成意图」）。**改注释不改代码**是唯一不引入风险的做法，语义残留登记交 P1f 或后续专项。

#### 3.3 `internal/agent/rollback_qualification_test.go:43`

```diff
-// 这正是当前生产里 php / csharp / pulsar / starrocks 的形态。
+// 这正是当前生产里支持配置回滚的适配器的一种形态。
```

**★ 只替换第 43 行，不要连第 42 行一起写。** 第 42 行**已经**是
`// 用 flakyAdapter（实现 RollbackConfig、不实现 VerifyRolledBack）：`（实测 `sed -n '42,43p'`）。
若把「用 flakyAdapter…」那句一起放进替换块，会**变成连续两行同文**。
（工程师已在 `619cfef` 按此施工，实测**第 42 行未动、无重复**。）

**为什么用「一种形态」，而不是「描述平台该做什么」**（本节曾有一版被否，理由要留下）：

| 候选措辞 | 判定 |
|---|---|
| `平台必须如实标 ROLLBACK_UNVERIFIED，不能因为回滚「看起来成功了」就当作已核验` | ❌ **否决** —— 第 **40** 行已经写了「必须让候选带上 `ROLLBACK_UNVERIFIED` 限定」，这是**同一件事隔 4 行说第二遍**；更糟：它把第 43 行的原信息（「这不是虚构特例」）删掉了 ⇒ **净损失** |
| `部分适配器的形态` | ❌ 把论证从「生产真实现象」降成「有这种现象」 |
| **`这正是当前生产里支持配置回滚的适配器的一种形态`** | ✅ **采用**（工程师 `619cfef` 已落地） |

**「一种形态」为什么稳**（三条，按强度）：
1. **保住了原注释唯一的功能** —— 「这个 fixture 不是虚构的，生产里有这种形态」。第 39–41 行讲的是
   **平台该怎么标**，**不承担这个功能**，所以第 43 行不能被替换成对 39–41 行的复述。
2. **「支持配置回滚的适配器」划出可核对子集**（全仓 5 个有 `RollbackConfig`：csharp / php / pulsar / rust / starrocks），不是模糊的「部分」。
3. **「一种」不依赖统计** —— 不写「多数/全部/无一例外」，因此不会因 adapter 增删而重新过期。

**★ 这条不能靠「换一批名字」修 —— 原命题本身就假。** 原文描述的形态是
「**实现 `RollbackConfig`、不实现 `VerifyRolledBack`**」。两个能力全仓实测：

| Adapter | `RollbackConfig` | `VerifyRolledBack` | 符合该形态？ |
|---|:---:|:---:|:---:|
| **phpadapter** | ✅ | ❌ | **唯一符合**（且 `phpadapter/verify.go:71` 有 `RollbackConfigIsVerifiableNoop() bool { return true }`，声明回滚无需核验） |
| csharpadapter | ✅ | ✅ | ❌ 它有核验（`verify.go:148`） |
| pulsar | ✅ | ✅ | ❌（`verify.go:47`） |
| rustadapter | ✅ | ✅ | ❌（`verify.go:65`） |
| starrocks | ✅ | ✅ | ❌（`verify.go:55`） |
| cpp / go / java / js / py | ❌ 连 `RollbackConfig` 都没有 | — | ❌ 完全不同形态 |

**⇒ 原文「这正是当前生产里 php / csharp / pulsar / starrocks 的形态」里，只有 `php` 符合，其余 3 个早已实现 `VerifyRolledBack`。**
**这条事实必须留在规格里** —— 否则后来人看到改后的注释，会以为原文本来就这样。

**⇒ 我上一版 §3.3 的处方（`php / csharp / java / go`）比原文更假**：
`csharp` 有核验、`java`/`go` 连 `RollbackConfig` 都没有（是「完全不支持回滚」，与 fixture 的
「有回滚、无核验」是**两种不同缺陷面**，混列举会把两件事糊成一件）。该处方已废止，本文更正。

**为什么不写「phpadapter 是唯一符合的」**：那是最新的库存断言，**同样会过期** ——
php 一旦补上 `verify.go`，这句话立刻变假；而且它把 Core 注释绑在一个具体 adapter 的能力上。

#### 3.3.1 ★ 该用例是**防御断言**，不许以「生产不可达」为由删掉（QA 保留意见 + 工程师定位）

**事实（QA software-qa-engineer-5 保留意见）**：`ROLLBACK_UNVERIFIED` 这条路径**当前（今天）在生产里没有可达实例** ——
`php` 有 `RollbackConfig` 但用 `RollbackConfigIsVerifiableNoop() = true` 声明「无需核验」，其余 4 个都实现了 `VerifyRolledBack`。

**★ 措辞必须带时间限定，不能写成永恒的「不可达」**（QA 补正）：
该代码路径（`rollback_verify.go` 的 `default:` 分支）**存在，是为将来**某个适配器加了 `RollbackConfig`
却忘了声明 Noop 时报警。所以准确表述是：

> **「当前生产中不可达；该路径为未来适配器保留，是防御性护栏。」**

只写「不可达」会让人以为可以连测试一起删 —— 那正好落进规则 2 的坑。

**这**不**意味着 `TestUnverifiedRollbackYieldsCandidateQualification` 该删。** 按 `AGENTS.md` **规则 2** 原文：

| 判断 | 正确用法 |
|---|---|
| 生产路径可达 | 常态守卫 |
| **生产不可达、函数可达** | **防御断言** —— 守接线缺陷，活性由**手搓输入**证明 |
| 函数也不可达 | 装饰断言，删掉或改造成可达 |

本用例属**第二行**：生产不可达、但函数（`ReconcileDependencies` / 资格判定）可达 ⇒ **防御断言，保留**；
活性由 `flakyAdapter`（手搓输入）证明 —— 这正是它存在的方式。

**删除的前提（工程师 software-engineer-8 给出）**：把 `RollbackConfig` 从可选能力变成**非可选接口方法**，
**并**用编译期强制每个 adapter 显式声明「可核验 / 无需核验」。在那之前删掉它，等于把「声称能回滚但不提供核验」
这条接线缺陷的守卫关掉。

> **★ 关键禁令（措辞已按仓库既有先例收紧）：不许写「无替代的不可达声明」。**
>
> 精确规则：**可以写「不可达」，但必须在同一句里写明「替代的可执行证明在哪」；没有替代品就不许写。**
>
> 依据是仓库里已有一个**正面先例** —— 锚点是**标识符** `TestGateDispatchBoundaries` 的定义上方那段论证
> （`internal/adapter/dependency_reconcile_test.go`，约 `:478-486`）：
> ```
> // 因此这里**没有** ④×「rc=SKIPPED 且无未探测项」这一格：它不可达（…）。
> // 那一格被换成可执行的派发边界断言 `TestGateDispatchBoundaries`。
> ```
> 它写了「不可达」，但**同一句给了替代品**（`TestGateDispatchBoundaries`，实测定义在 `:605`）——
> 这正是 `AGENTS.md` 规则 2 第三行「函数也不可达 ⇒ 删掉**或改造成可达**」的正确写法。
>
> **★ 为什么锚点是标识符而不是行号区间**（工程师 software-engineer-8 指出，本批新增的第 5 类漂移载体）：
>
> | 载体 | 失效方式 | 有信号吗 |
> |---|---|---|
> | commit hash | main 前进 | 无（靠 `rev-parse`） |
> | 行号 | 上方插删行 | 无 |
> | **文档引用代码注释的「文本区间」** | **注释措辞被改** | **无** ← 本节原有写法 |
>
> 若有人改了 `:478-486` 的措辞，**什么都不会失败** —— 不是编译错、不是测试红、不是守卫报 ——
> 而规格会继续指着一个行号，那里已经是别的话。
> ⇒ **主锚点用可 grep、语义稳定的标识符**（`TestGateDispatchBoundaries`），行号降级为「大致位置」。
> 读者即使发现注释改了，只要测试名还在，就能找到那段论证；反之，行号漂了会读到一段无关的话还以为找对了。
> （不采用「在被引注释里加反向指针」的方案：反向指针自身也会随章节号漂，且本批不改代码。）
>
> **风险对照**：
> | 写法 | 后果 |
> |---|---|
> | 「这一格不可达」**（到此为止）** | 后人拿它当删除依据 ⇒ **该禁** |
> | 「这一格不可达，**因此换成 X**」 | 后人看到替代品 ⇒ **安全** |
>
> 若按字面禁掉「不可达」这个词，有人会删掉后半句，后人就看到一个凭空出现的
> `TestGateDispatchBoundaries`，不知道它替代了什么。**要禁的是「无替代的不可达声明」，不是这个词。**
>
> **禁词不解决问题** —— 人会改用「本轮不覆盖」这类更模糊的说法，反而更难追。
>
> 本批 ② 的修正是**删掉**「生产里是这种形态」这个**断言**；若反过来新增一句「生产里不可达」
> 且无替代，就是同一类伤害的镜像。**本批的具体事实记在规格/PR 里，不写进代码注释。**

---

## 4. ★ 依赖边：为什么本批清不掉（唯一阻塞）

### 4.1 先确认「边」的口径

`deps.go:82` 的 `packageOf(rel)` 取**目录**，`deps.go:83` 的 `isTest` 只看**文件名后缀**。
⇒ **边的归属是「包目录」，与文件是 `package agent` 还是 `package agent_test` 无关。**

这条口径有一个直接推论，它否掉了 Go 界最常用的解法：
> **`export_test.go` 方案不可行。** 把 8 个文件改成同目录下的 `package agent_test` + 加一个 `export_test.go` 转发未导出符号，确实能拿到未导出访问权 —— 但文件**仍在 `internal/agent/` 目录里**，`packageOf` 仍返回 `internal/agent` ⇒ **边一条都不减**。

⇒ **要减边，文件必须物理离开 `internal/agent/`。而一旦离开，`export_test.go` 不跟随（它只对本目录的测试二进制生效）⇒ 未导出符号全部不可见。**

这就是本批全部困难的来源。

### 4.2 8 个造边文件 × 未导出生产符号依赖矩阵（逐条实测）

方法：抽出 `internal/agent/*.go`（排除 `*_test.go`）的全部未导出顶层函数/方法（123 个），与每个造边文件的标识符做交集，再**逐个 `grep -n 'func .*<sym>'` 确认确为生产定义、且确为真实调用**。

| # | 文件 | 行数 | 造哪条边 | 依赖的未导出**生产**符号 | 可否在目标包内消解 |
|---|---|---:|---|---|---|
| 1 | `concurrency_docker_test.go` | 231 | js + rust | **无** | — |
| 2 | `rollback_docker_test.go` | 197 | rust | **无** | — |
| 3 | `worktree_test.go` | 126 | rust | `worktreeBaseDir`、`cloneContext` | ✅ 两者都可**逐字复制**（8 行 / 14 行，纯函数） |
| 4 | `reason_surface_test.go` | 107 | js | `evaluationSummary` | ✅ 可逐字复制（+ 其依赖 `formatMetrics`） |
| 5 | `dependency_gate_test.go` | 346 | js | **`runSourceOptimization`** | ❌ 见 §4.3 |
| 6 | `config_isolation_test.go` | 234 | js | **`runSourceOptimization`**、`applyCandidateConfig` | ❌ 前者；后者 4 行可复制 |
| 7 | `source_optimization_docker_test.go` | 247 | rust | **`runSourceOptimization`**、`worktreeBaseDir` | ❌ 前者；后者可复制 |
| 8 | `worktree_source_test.go` | 274 | js | **`runSourceOptimization`**、`createSourceWorktree`、`sourceProjectRoot` | ❌ 前者；后两者见下 |

**已剔除的假阳性**：`source_optimization_docker_test.go` 的 `prompt` —— 实为 `hotspotOf(prompt string)` 的**形参名**（L151），不是 `agentStage.prompt`。若不清除，会误判该文件依赖生产符号。

**逐符号可复制性实测**：

| 符号 | 定义 | 体积 | 可复制性判据 |
|---|---|---:|---|
| `worktreeBaseDir` | `agent.go:1822` | 8 行 | 只用 `adapter.NeedsContainerPaths`（导出）+ `actx.BuildEnvironment()`（导出）+ `worktreeDirName`（常量） ⇒ ✅ 逐字复制 |
| `cloneContext` | `agent.go:1850` | 14 行 | 只用 `adapter.CloneConfiguration`（导出） ⇒ ✅ 逐字复制 |
| `applyCandidateConfig` | `agent_bridge.go:273` | 4 行 | 只用 `adapter.ResetConfiguration` + `a.ApplyConfiguration`（导出） ⇒ ✅ 逐字复制 |
| `sourceProjectRoot` | `agent.go:1686` | 25 行 | 只用 stdlib + `actx` 字段 ⇒ ✅ 逐字复制 |
| `evaluationSummary` + `formatMetrics` | `agent.go:2008` / `:2021` | ~25 行 | 纯格式化 ⇒ ✅ 逐字复制 |
| `createSourceWorktree` | `agent.go:1654` | 30 行 | 还调 `r.emit(...)`（未导出方法，写 observer） ⇒ ⚠️ 复制须**丢弃事件发射**，是行为偏差 |
| **`runSourceOptimization`** | `agent.go:1397` | **~190 行** | `*Runner` 方法，读 `r.adapter` / `r.depBaseQuals` / `r.emit` / `r.skips` … ⇒ ❌ **不可复制**（复制 = 重写生产） |

### 4.3 唯一的根因：`runSourceOptimization`

**它一个人卡住两条边。**

```
jsadapter 边的 5 个持有人：concurrency(净) / config_isolation(卡) / dependency_gate(卡) / reason_surface(净) / worktree_source(卡)
rustadapter 边的 4 个持有人：concurrency(净) / rollback_docker(净) / source_optimization_docker(卡) / worktree_test(净)
                                                        ↑                         ↑
                                            config_isolation / dependency_gate / worktree_source / source_optimization_docker
                                                            = 全部 4 个都栽在 runSourceOptimization
```

去掉这 4 个「卡住」的文件，两条边各剩 0 个持有人。**所以：清边的充要条件是「把 `runSourceOptimization` 的包外访问问题解决」。**

而它的扇入是 **11 处调用 / 7 个测试文件**（`agent.go:63` 的生产注释自己承认「加参数要改 9 处测试调用点」）。其中 3 个文件（`agent_bridge_test.go` / `source_e2e_test.go` / `source_significance_wiring_test.go`）**不造边、要留下** ⇒ 即使迁走 4 个，这个方法仍需留在生产、仍被 3 处包内测试直接调用。**这意味着「把它整个搬到新包」也不成立。**

### 4.4 三条路，每条都要动生产或动 1101 行测试

| 方案 | 具体做法 | 代价 | 是否改生产 |
|---|---|---|---|
| **B1 导出** | 给 `Runner` 加 `RunSourceOptimization(...)`（+ `CreateSourceWorktree` / `SourceProjectRoot` / `WorktreeBaseDir` / `CloneContext` / `EvaluationSummary` / `ApplyCandidateConfig` 共 7 个导出符号） | 新增 7 个导出符号，消费者**只有测试** ⇒ 直接违反 `AGENTS.md`「不得只为测试导出生产 API」；此判据是 P1c 否掉 `pinnedPracticalEffects` 访问器、P1d 否掉 `ServeMaxConsecutiveWindowFailures` 导出的**同一条** | ❌ **是**（生产 API 变更） |
| **B2 改走导出入口** | 4 个文件改调 `Runner.Run(goal, actx)`（`agent.go:286`，它在 `:795` 内部就调 `runSourceOptimization`） | 这是 P1b 先例（`r.execute` → `r.Create`/`r.Get`）。但 `Run` 会**先跑参数阶段**，4 个用例的「只测源码阶段」隔离性消失；`dependency_gate_test.go` 现在断言的是**返回的 `err`**，经 `Run` 后门禁跳过变成**事件/跳过记录** ⇒ 断言必须改写（有削弱风险，P1b R1 同类）。合计 **1101 行**测试重写 | ❌ 否（纯测试改动） |
| **B3 抽包** | 把源码阶段提到新的导出包（如 `internal/sourceopt`），`internal/agent` 的 `runSourceOptimization` 变薄壳 | 真正的架构解法，建立审计想要的**缝**。但等于把 190 行生产逻辑搬家 + 改 11 处调用点 + 新增一个包 ⇒ 本批范围的 3~5 倍 | ❌ **是**（生产结构调整） |

**「留 + 改桩」为什么不成立**（J3 的第三条出路）：P1d 判据 J3 允许「留 + 改桩」，但前提是桩不毁掉被验性质。逐个查：

| 文件 | 桩可行性 | 依据 |
|---|---|---|
| `dependency_gate_test.go` | ✅ 可行 | 门禁只看 `Manifest.Dependencies`；`missingDepAdapter`（L34-36）已在包内覆写 `Describe`/`ObserveDependencies`，换个基座即可 |
| `config_isolation_test.go` | ❌ 不行 | 核心断言是「同一份源码，先跑过参数候选后源码候选指标必须一致」；桩造假指标 ⇒ 断言**变绿但失效**（P1b R1）。原文 L90 明确依赖真 js-demo 的 `workers=4` vs `1` 相差约 20 倍 |
| `source_optimization_docker_test.go` | ❌ 不行 | 真 docker 内 build+run rust（L38-78）；桩无法产出容器语义 |
| `worktree_source_test.go` | ❌ 不行 | L101-102 断言的是「**适配器**必须声明工程根 `examples/js-demo`」—— 用桩就是在断言桩自己，命题失效 |

⇒ 4 个里只有 1 个可改桩，**且改桩只削减 1 个持有人，js 边仍有 2 个持有人 ⇒ 边仍不减**。

### 4.5 所以：本批不动边

**结论：`4 → 2` 在不改生产的前提下不可达。** 我不自行决定 B1/B2/B3 中的任何一个（B1、B3 改生产 API/结构，B2 要重写 1101 行并可能削弱断言，两者都超出「架构师自决」的边界）。

**已按简报硬要求「先停下报告」。** 决策项与推荐见 §5。

---

## 5. 拆批方案（需 team-lead 决定）

### 5.1 推荐：拆成 P1e-A + P1e-B，P1e-A 立即开工

| 批次 | 范围 | 违规 | 依赖边 | 风险 | 可开工 |
|---|---|---:|---:|---|---|
| **P1e-A**（本文档即为其规格） | 8 处注释中性化，5 文件（2 生产 3 测试） | `98 → 90` | `4 → 4`（不动） | **低**（纯注释，与 P1c 同级） | ✅ **是** |
| **P1e-B**（另开规格） | 8 个造边文件（其中 6 个依赖未导出符号） | `90 → 90` | `4 → 2` | **高**（1101 行测试 + 断言面变化） | ❌ 待 §5.2 决策 |

**为什么必须拆**（三条，都可机械核验）：

1. **两半的风险等级差一个数量级**：A 是 8 行注释（改错也不进编译产物）；B 是要么动生产 API、要么重写 1101 行测试。
2. **两半的可验收性不同**：A 的判据是「守卫 98→90 + Tier A 全绿」，全自动可验；B 的判据含「断言强度未削弱」，**没有自动化兜底**（`AGENTS.md` 规则 6b：全仓零 CI，`tests/*wiring` 只有人显式跑）。混在一批里，B 的不确定性会污染 A 的确定性结论。
3. **B 阻塞在 team-lead 决策上**，A 不阻塞。绑在一起会让 A 无谓等待。

### 5.2 P1e-B 的决策项（**已定：B4′**，见 §7 R4.1）

> **状态更新（team-lead 已裁定）**：B1、B2 已被 team-lead 否掉，B3 押后；team-lead 另提 **B4**。
> 我对 B4 的可行性判定写在 **§7 R4.1**（结论：**B4 原样不通过，B4′ 通过**）。
> 下表保留为**决策留痕**，不再是最新结论。

| 选项 | 一句话 | 最终结论 |
|---|---|---|
| B1 导出 7 个符号 | 最快，但消费点只有测试 | ❌ **team-lead 已否**：撞 `AGENTS.md`「不得只为测试导出」，与 P1c 否 `pinnedPracticalEffects`、P1d 否 `ServeMaxConsecutiveWindowFailures` 同一条判据。**不因「这次有 7 个」开特例** |
| B2 改走 `Runner.Run` | 4 文件改用导出入口驱动 | ❌ **team-lead 已否，我复核同意**：`Run` 只返回 `(*Report, error)`，**没有** `evals`/`cm`/`skipSink` 出参；4 个文件对这些中间产物共 **22 处引用** ⇒ 不是「有削弱风险」而是**必然削弱**。我原推荐的 B2 **在此证据下不成立**，撤回 |
| B3 抽 `internal/sourceopt` | 架构最正，建立审计要的缝 | ⚠️ **押后**：仅在需要「源码阶段脱离 `Runner` 复用」时才有额外价值（产品需求，非审计需求）。见 §7 R4.1 成本对比 |
| **B4 → B4′** | 输出显式化成结构，导出方法但**由 `Run` 真实消费** | ✅ **采用**。判定与签名修正见 §7 R4.1 |

**⚠️ 我原推荐 B2 的依据（「P1b 有 `r.execute`→`r.Create` 先例」）被 team-lead 的实测推翻**：P1b 的 `Create`/`Get` 对外暴露了 `r.execute` 的**全部产出**；而 `Run` 不暴露 `evals`/`cm`/`skipSink`。**先例的相似性是表面**。留痕在此，避免后来人照抄错误先例。

### 5.3 与 P1c / P1d 的对照（简报 §4 的问题）

| 批次 | 迁违规 | 迁边 | 文件 | 生产改动 | 难度定位 |
|---|---:|---:|---:|---|---|
| P1c | 22 处 | 4 条 | 13 | 4 处注释 + `fixedSearcher` 拆分 | 中（有 S5 单点） |
| P1d | 0 处 | 1 条 | 1（711 行） | **0 行** | 小（单文件 + 2 符号） |
| **P1e-A** | **8 处** | 0 | 5 | **3 处注释** | **小**（纯文本，零行为） |
| **P1e-B** | 0 | **2 条** | **8**（1101+ 行） | 取决于 §5.2 | **大** —— 见下 |

**P1e-B 的难度高于 P1c，与 P1b 相当。** 理由：

- P1c 的 `fixedSearcher` 是**测试辅助**（复制 9 行零逻辑即可）；P1e-B 的 `runSourceOptimization` 是**190 行生产编排方法**，不可复制。
- P1d 只有 1 个文件，且 2 个符号都可「复制 / 用生产文案观测」消解；P1e-B 有 4 个文件共享同一个不可消解符号。
- P1b 的 `r.execute` 有现成的导出替代（`r.Create`/`r.Get`）；P1e-B 的 `runSourceOptimization` 的替代（`Run`）**会同时跑参数阶段**，等价性弱于 P1b。

⇒ **简报问「工作量级别」：A 是「半天」级，B 是「P1b 级」。这就是必须拆批的定量理由。**

---

## 6. 验收判据（P1e-A，可机械执行）

> 规则 6：每条判据给 **对象 / 层次 / 口径**。规则 6b：追加「谁定期执行」。

### 6.0 前置：基线有效期 + 判据必须成对

#### 6.0.1 基线有效期（team-lead 决策 2）

> **本文的 `98 → 90`、`边 4 → 4` 是判据，只在 P1e-A 自己的 commit 上成立。**
> **`internal/agent` 的用例数（177 = 171 PASS + 6 SKIP）只是「建档记录」，不是判据 —— 本批它不阻塞（§6.4）。**
> **P1e-B 会推翻以上全部，必须重新定基线。**

| 量 | 性质 | 在 P1e-A 的 commit 上 | P1e-B 之后 |
|---|---|---|---|
| 违规 `98 → 90` | **判据** | ✅ 有效 | ❌ **失效**，需重算（B 可能新增/减少文件） |
| 依赖边 `4 → 4` | **判据** | ✅ 有效（A 不动边） | ❌ **归零目标**，基线必须同步更新 |
| `internal/agent` 用例数 / 是否跑真 node | **仅建档，非判据** | ✅ 记录（不阻塞） | ❌ **失效**（B 会迁走/改桩 8 个文件，用例数与非确定性特性都会变） |

**为什么必须前置写清**：P1e-B 完成后，若 QA 拿**本文的 90/4** 去复验 P1e-A 的结论，
会**莫名红**，而且会被误判成「A 有回归」。**这是判据口径的时效问题，不是代码问题。**
（用例数这一行同理：B 之后 177 必然不再成立，若有人当日志里的硬指标去对，同样会误判。）

**⇒ 硬要求**：P1e-B 的规格必须自带新基线；**不得复用本文的任何数字**。

#### 6.0.2 判据必须成对（team-lead 决策 1）

P1e-A 的「没有改坏行为」由**两条必须同时满足**的判据承担，**不接受单独用 a**：

| # | 判据 | 空 commit（什么都没改）时会怎样 |
|---|---|---|
| **a** | 非注释行改动 = **0** | ✅ **绿 —— 但它什么都没做** |
| **b** | 守卫 `98 → 90`、边 `4 → 4` 不变 | ❌ **红**，暴露未做事 |

> **单独用 a 会被空 commit 蒙过。** a 只证明「没改代码」，b 才证明「确实做了事」。
> 两条**成对**才能同时排除「改坏了」与「没改」。

**判据 a 怎么取（机械，本文已在合成 diff 上验过过滤器语义）**：
```bash
# 只看「非注释行」的增删。
git diff -U0 <base> -- internal/model internal/agent internal/codingagent \
  | grep -E '^[+-]' | grep -vE '^(\+\+\+|---)' | grep -vE '^[+-][[:space:]]*//'
# 期望：输出为空，且退出码 = 1（grep 无命中）
# 判定写法要带退出码：`输出为空` 在 shell 里对应 `退出码 1`，不要写成「退出码 0」。
```

**过滤器语义已实测**（合成 diff，两种输入）：

| 输入 | 输出 | 退出码 |
|---|---|---|
| 纯注释改动（2 行 `//`） | **空** | **1** ✅ 判据通过 |
| 混入 1 行代码（`if !ok \|\| v == nil {`） | 该行 `-`/`+` 两条 | **0** ❌ 判据失败 |

**两条已知边界（故意失败安全）**：
1. **块注释 `/* */` 不在此过滤内** ⇒ 改块注释会被**误报为违规**。本批 8 处**全是 `//`**（§0.3 已逐条核），不触发。
2. **字符串字面量不在此过滤内** ⇒ 改字符串会**被报出**。这正是我们要的（本批禁止改字符串）。

#### 6.0.3 判据 c：**事实保真** —— **人工 + 证据，不做机械判据**

> **定名 `c 事实保真`**（原叫「论证结构保留」，已更名）。更名理由：它的作用域**不止 P1e** ——
> 任何改动注释的批次都需要 c，因为它守的是「**注释还说真话**」，不是「产品名已清除」。
> **守卫（corehygiene）只查产品词 ⇒ 产品词删掉后守卫就绿，而注释可能已经变成一句假话** ⇒
> 这才是 c 存在的唯一理由。

**本批实证（c 抓到的 3 处全是「陈述漂移」，没有一处是产品名残留）**：
1. `rollback_qualification_test.go` 原文说「php/csharp/pulsar/starrocks 的形态」，实际只有 php 符合
2. `candidate_skip_test.go` 原文只举例 4 个，而「都实现了」的范围是 8 个语言类
3. `dependency_reconcile.go:66` 说「Rust/C++ 都没实现 DependencyObserver」，实际都已实现（**守卫一次都没报**）

机械判据分不出「语义等价改写」与「掏空论证」：

| 改写 | 判定 | diff |
|---|---|---|
| `// StarRocks FE 的 /varz 不告诉你边界` → `// 配置接口不告诉你边界` | ✅ **合格**（根因仍在：接口不暴露边界） | 都是 1 行 |
| `// StarRocks FE 的 /varz 不告诉你边界` → `// 参见配置` | ❌ **不合格**（根因被掏空） | 都是 1 行 |

⇒ **c 只能人工 + 留证**。**开工前**生产/测试各出「before/after 注释对照表」，**每条必须写**：
1. **原论证结构**：这条注释在解释什么事故/根因；
2. **替换后如何仍完整表达同一根因**。

**对照表本身是交付物**，进 PR 描述。缺对照表 ⇒ c 未通过。

**★ 对照表列格式固定（QA software-qa-engineer-5 提出，避免每人粒度不同无法横比）**：

| 位置（行号 + 原文） | 原文 | 现文 | 判定 | 查证记录（`file:line`） |
|---|---|---|---|---|

- **「位置」列必须带原文片段**，不许只写行号（见下条）。
- **「查证记录」列必须给 `file:line`** —— 判定依据要能复核，不接受「我查过了」。
  > 本批实证：QA 对 ② 的判定写成「查 `VerifyRolledBack` 接口归属 + 全量普查 + `RollbackConfigIsVerifiableNoop`」，
  > 并给出具体行号，才能让第三人独立复现结论。
- **判「不合格」时必须写清缺了什么**（根因被掏空 / 前提已假 / 举例不全），不能只写「不合格」。
- **比较两个 commit 时必须写清「相对哪个基点」** —— 同一个目标 commit 会因为基点不同得出完全不同的数字。
  > 本批实证（同一文件、同一目标 `ae03873`）：
  > `git diff --numstat 53d7002 ae03873` = **96/6**；而 `git diff --numstat 905d46c ae03873` = **57/48**。
  > **两个都对，差在基点。** 不写基点，双方会各拿一个数互相「纠正」—— 本批真发生过。

**★ 输出格式要求（team-lead 新增，源自本批「行号差一」连错两次）**：
对照表里引用位置时，**必须「行号 + 该行原文」一起贴**，不许只给数字。

> 理由与守卫的 `fingerprint` **不含行号**（`scan.go:562-573`）是同一个道理：
> **行号是「位置」，原文是「身份」** —— 位置会漂，身份不会。
> 本批实证：team-lead 两次凭记忆报行号（「第 39 行」「第 42 行」），一次对一次错（实为第 40 行）。

**★ 用「候选措辞判定表」留痕**：凡一个位置讨论过 ≥2 个候选说法，最终定稿处必须附一张表，
逐个候选标 ✅ 采用 / ❌ 否决 **并写明理由**。
> 本批 ② 讨论过 5 个版本；没有这张表，第 6 个人会提第 6 个版本。
> 详见 §3.3 的表（含我自己的被否决版本）。

> **相关**：本批有一条用例属于「生产不可达、函数可达」的**防御断言**，判定与禁令见 **§3.3.1**。

#### 6.0.4 引用 commit 前当场核（team-lead 新增纪律，将写进 AGENTS.md 规则 7）

```bash
git rev-parse HEAD          # 引用前当场执行，不要复用上下文里的旧值
```

本仓库是**多 agent 共用同一 worktree**，`HEAD` 与当前分支会被他人改变（本文写作期间 `main` 从
`a9077fb` → `82577e2` → `1756ae9`，且本分支曾被他人切换过）。
**任何引用了 commit 的结论，都必须在同一段落内用 `git rev-parse HEAD` 复核过。**

**★★ 更强的一条：引用 main 一律写 `origin/main`，不写本地 `main`**（工程师 software-engineer-8 提出，我采纳）

```bash
git rev-parse --short origin/main     # ✅ 可引用的坐标
git rev-parse --short main            # ❌ 本地分支，会被别人的 checkout 改写
```

**为什么这条比「先贴 rev-parse」更根本**：后者只是让读者**发现**引用了会变的量；
前者**消除**「会变」这个成因 —— 把可变的引用换成不可变的引用。分支名同样不可靠（会被切走），**引用一律用 hash**。

本批实证：写作期间 `origin/main` 走了 **八跳**
`3764e94 → 53d7002(#217) → 905d46c(#218) → 36fd3b7(#219) → 4149722(#220) → 99c76da(#221) → 291762e(#222) → eb3b7a4(#223)`，
而**三人（team-lead / 工程师 / QA）之间每一次「你落后了」的纠正，没有一次是内容分歧，全是版本错位。**

**★★ 合并保真不能假设，每次都要验（QA 提出，成本极低）**

```
P1c：squash → 1292b00，`git diff 84286ed 1292b00` = 0 行  ⇒ 保真 ✅
P1e：#218 合 r9，内容丢了 4 处                              ⇒ 不保真 ❌
```

```bash
git diff <被合并分支的 tip> <合并后的 main> -- <该分支应改的文件>
# 空 ⇒ 保真；非空 ⇒ 丢了或改了东西
```

⇒ **凡 squash/merge 一个分支，都跑一次，不因为「上次保真」就跳过。**
本批我的文档就是因为「分支 tip 一直在动」被合到中间态**两次**（#218、#221）。

> 本文自身的基线数字复核记录：在 `1756ae9` 上重跑守卫，仍为 **98 / 4**、指纹 `9917e827358cac4f`。

#### 6.0.5 ★ 双人重跑（team-lead 新定纪律）：写进最终报告的数字必须有两个独立验证者

**规则**：凡是要写进结项报告的**数字**，须有**第二个独立验证者**，且**验证者必须自己重跑命令**，
**不得接受原作者的输出**（贴图/贴日志都算「接受原作者输出」，不算独立验证）。

**为什么**：本轮已实证有效 —— 工程师与 QA 互查**拦下了 5 处**原本会写进 task #23 的错数。

| 要写进报告的数字 | 出处 | 原作者 | 独立验证者（须自己重跑） | 命令 |
|---|---|---|---|---|
| 违规 `98 → 90` | §6.2 | 工程师 | **QA**（待填） | §6.2 的命令 + §6.2.1 ① 段的 `removed` 8 条身份 |
| 依赖边 `4 → 4` | §6.3 | 工程师 | **QA**（待填） | §6.3 的命令 |
| `gofmt` 恰好 2 个既有漂移 | §6.5.1 | 工程师 | **QA**（待填） | §6.5 的 ② 命令 |
| `internal/model` / `codingagent` 恒等式 | §6.4 | 工程师 | **QA**（待填） | §6.4 的命令 |
| `internal/agent` **不阻塞**（未跑或仅记录） | §6.4 | — | **无需双人** | 本批它不构成判据（§6.0.1），故不进报告数字 |

**⇒ 每条写进报告的数字，报告里必须同时出现验证者姓名 + 该验证者自己的命令输出。** 缺一项即视为「仅本次人工执行」。

#### 6.0.6 ★ 范围判据用哪个 diff —— **不要用合并提交自身的 diff**（QA 实测踩到）

**本批是「两条线合到一起」进的 main，所以合并提交的 parent 不是 P1e-A 的基线。**

```
$ git rev-parse --short 53d7002^
1756ae9                                        ← 不是 d8847b9

$ git diff --numstat 53d7002^ 53d7002 | wc -l
8                                              ← 6 个 P1e-A + p1e-design.md + AGENTS.md

$ git diff --numstat d8847b9 619cfef | wc -l
6                                              ← P1e-A 的正确范围
```

⇒ **拿合并提交自身的 diff 判「必须正好 6 文件」，会得到「8 ≠ 6 ⇒ 不通过」的假红。**

| 目的 | 用哪个范围 |
|---|---|
| 判 **P1e-A 范围/越界** | **`d8847b9..619cfef` = 6 文件**（基线 → 施工末态） |
| 判 **合并是否保真** | `619cfef` 与 `origin/main` 的**内容相等**（逐字节 diff = 0），不是「再跑一遍碰巧一样」 |
| 判 **入 main 后是否还有别的改动** | 合并提交自身 diff 的**非 P1e-A 部分**（`p1e-design.md` / `AGENTS.md`），确认它们不是本批的越界 |

**一般化**：**范围判据必须锚在「施工基线 → 施工末态」，不能锚在「上一个提交 → 这个提交」** ——
后者会把合并/重写基线带进来的无关文件算成越界。这与 §6.0.4「引用 commit 当场核」是同一类问题的两面。

### 6.1 本批范围违规 = 0

```bash
cd /Users/zmb/study/RSIPlateform
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run \
  ./internal/governance/corehygiene/cmd/corehygiene --by-file \
  | awk -F'\t' '$1=="PROD"||$1=="TEST"' \
  | grep -E 'internal/(model|agent|codingagent)/'
```

- **对象**：`internal/model/`、`internal/agent/`、`internal/codingagent/` 三个目录的**全部** `.go`（含 `_test.go`）
- **层次**：源码文本（C1/C2/C3 三类的多重集）
- **口径**：`corehygiene --by-file`，列序 `ident/comment/string`
- **期望**：**输出为空**（0 行）

另给直接证据（比看总数硬：把「8 处」落到「零 grep 命中」）：

```bash
grep -rniE "starrocks|pulsar" internal/model/ internal/agent/ internal/codingagent/ | wc -l
# 期望：0
```

### 6.2 守卫账本口径（self-check 验算）

```bash
CGO_ENABLED=0 .../go run ./internal/governance/corehygiene/cmd/corehygiene
# 期望：status=PASS  基线违规=90  当前违规=90  基线依赖边=4  当前依赖边=4
```

**验算（我自己算，施工者复核）**：

| 量 | 改前 | 本批 | 改后 | 算式 |
|---|---:|---:|---:|---|
| 违规总数 | 98 | −8 | **90** | `98 − 8`（§0.3 的 8 条逐条归零，无新增） |
| 　C1 标识符 | 8 | 0 | 8 | 本批无 C1 |
| 　C2 字符串 | 67 | 0 | 67 | 本批无 C2（§0.2 ①） |
| 　C3 注释 | 23 | −8 | **15** | `23 − 8` |
| 含违规文件 | — | −5 | — | `internal/agent` 4→0 文件、`internal/model` 1→0 文件 |
| 依赖边 | 4 | 0 | **4** | 本批不动边（§4.5） |

**PASS 的充要条件是 `added` 与 `removed` 都为空**（`naming.go:11`：只拦新增不够）。所以**必须同一 commit 内重生成基线**，见 §6.6。

#### 6.2.1 ★ 守卫的**两段式**判据（施工顺序不可颠倒）

`check.go:15-17` 原文：

```
PASS  新增与待扣基线均为空，且无任何 Error
FAIL  新增（added）或待扣（removed）非空 —— 结论是「不通过」，但判定本身完成了
ERROR 无法判定（缺基线 / 缺目录 / 解析失败 / 0 文件 / 口径漂移）
```

⇒ **判据是「多重集相等」，不是「⊆」。删掉 8 条注释后 `removed` 必然非空 ⇒ 守卫必然 FAIL，直到基线同步收缩。**
所以顺序**不能反过来**：

| 段 | 动作 | 期望 | 这一步在证明什么 |
|---|---|---|---|
| **① 删注释** | 改完 8 处，**不动基线**，跑守卫 | **FAIL**，且 `removed` **恰好 8 条**、身份与 §0.3 的表**逐条一致**；`added` 为空 | **证明「删对了」** —— 删错了（删了别人的 / 删多了）身份就对不上 |
| **② 重生基线** | `RSI_COREHYGIENE_UPDATE=1 … -run TestRegenerateBaselineShrinkOnly`（§6.6） | 只减不增 | 把「已扣帐」落成审批物 |
| **③ 复跑守卫** | 再跑一次 | **PASS**：基线 90 / 当前 90 / 边 4 / 4 | 账本一致 |

```bash
# ❌ 错：先删注释 → 直接期望 PASS 90=90     （永远 FAIL，会误判成「守卫坏了」）
# ✅ 对：删注释 → FAIL 且 removed=8 身份对 → 重生基线 → PASS 90=90
```

**为什么第 ① 段比 PASS 更有价值**：`removed` 列表是**守卫自己算出来的身份**（指纹不含行号，见 `scan.go:562-573`），**不是工程师自报**。工程师删错时（删了别人的、删多了、改错 token），`removed` 的身份就对不上 §0.3 的表 —— **守卫在这里同时充当施工核对器**。这一段必须留证（贴 `removed` 的 8 条身份）。

#### 6.2.2 ★ CLI 退出码**不是**判据 —— 必须读 `stdout` 的 `status=`

`cmd/corehygiene/main.go:20-22` 原文：

```
P1 期间按设计一定有违规，若 FAIL 返回非 0，团队最需要统计工具的时候它每一步都失败。
门禁是 `go test ./tests -run TestNoProductNamesInCore`，不是本命令。
```

⇒ **`corehygiene` 在 FAIL 时仍然 `exit 0`**。所以：

```bash
# ❌ 永远判绿（本仓库已埋好的坑）：
if ! corehygiene; then echo FAIL; fi
# ✅ 正解：解析 stdout 的 status=
corehygiene | grep -o 'status=[A-Z]*'
```

**规格必须显式指出这一条**：否则后来人一定会写 `if ! corehygiene`，然后**永远判绿**。
真正的自动门禁是 `go test ./tests -run TestNoProductNamesInCore`（不是本 CLI）。

### 6.3 依赖边：本批**不要求**归零，但要证明没新增

```bash
CGO_ENABLED=0 .../go run ./internal/governance/corehygiene/cmd/corehygiene --by-file 2>/dev/null | head -3
# 另用基线 JSON 核对 from 前缀的边：
python3 -c "
import json;b=json.load(open('docs/governance/core-hygiene-baseline.json'))
print([ (e['from'],e['to']) for e in b['dependency_edges'] if e['from'].startswith(('internal/model','internal/agent','internal/codingagent'))])"
```

- **对象**：基线 JSON 的 `dependency_edges`
- **层次**：包级去重后的边
- **口径**：`from` ∈ {`internal/model`, `internal/agent`, `internal/codingagent`}
- **期望**：仍是 **2 条**（`internal/agent → internal/adapter/jsadapter`、`internal/agent → internal/adapter/rustadapter`），**且 `kind` 均为 `test`**（无 `prod` 边 —— §0.2 ③ 已证生产零产品依赖）

### 6.4 测试计数：**先测基线，再定口径** —— 结论是「`internal/agent` 只能用 ≥，且必须单跑」

**我实测的基线（本批改动前）**：

| 包 | 命令 | 基线 |
|---|---|---|
| `internal/model` | `go test ./internal/model -count=1` | `ok 0.485s` |
| `internal/codingagent` | `go test ./internal/codingagent -count=1` | `ok 0.548s` |
| `internal/agent` | `go test ./internal/agent -count=1 -v` | **177 = 171 PASS + 6 SKIP + 0 FAIL**（一次全绿） |

`internal/agent` 的 6 个 SKIP（全部是真 docker 用例，无 docker 时跳过）：
```
TestRealDocker_ConcurrentSameProgramRestoresProjectFiles
TestRealDocker_DifferentProgramsRunInParallel
TestRealDocker_ParamOptimizationRestoresProjectFiles
TestRealDocker_ReapTaskServeRemovesOrphan
TestRealDocker_RunSourceOptimization
TestRealDocker_SourceWorktreeVisibleInContainer
```

**★ 但复跑同一命令得到 `FAIL ... 308.092s`。** 这是 `AGENTS.md` 规则 6b 记录的 **300s 超时**：
`defaultProgramTimeoutSeconds = 300`（`internal/adapter/jsadapter/tool.go:24`）在机器被占用时把
`TestSourceCandidateBlockedWhenDeclaredDependencyMissing` 砍在 300s，`308.092s` = 300s + 其余用例。

> **不写「11%」**（口径已随 `AGENTS.md` 一并撤回）：QA 的 `1/9` 是**负载混合样本**，不是可外推的基率。
> **分母不干净时算出来的概率没有意义** —— 所以本文只说「1/9 次观测中失败 1 次」，不据此推「连过 2 次的概率」。

**⇒ 口径决定（这是简报问的「恒等式还是 ≥」）：**

| 包 | 口径 | 理由 |
|---|---|---|
| `internal/model`、`internal/codingagent` | **恒等式**：`ok` + 计数与基线一致 | 确定性包，无 flake、无 docker 依赖；成本极低（各 <1s），留作免费保险 |
| `internal/agent` | **不阻塞**（默认不跑，见下） | 本批改动**全是注释**（判据 a 已证「非注释行改动 = 0」）⇒ 跑它不可能提供新信息，只会撞 300s 噪声 |

**★ `internal/agent` 的测试在 P1e-A 标为「不阻塞」**（team-lead 决策 4(2) 的替代方案）：

- **理由**：判据 a（非注释行改动 = 0）已经**机械证明**了行为未变；再跑行为测试是**重复证明**。
  而该包有已知 300s flake，跑它产生的红**无法区分「本批引入」与「既有 flake」** ⇒ 只会制造需要人解释的噪声。
- **因此本批 Tier A 只跑**：`go build` + `go vet` + `gofmt` + 守卫 + 另两个确定包的测试。
- 若有人仍想跑 `internal/agent`：**它红不是阻塞项**，只需记录；**并且不用计数判据、不用 `-p 1`**，用下面的耗时上界。

**★ `< 120s` 升为主检测器；`-p 1` 已删除（它在这里是无效保障）：**

- `-p 1` 限的是**同一次 `go test` 调用内的包级并发**。单包命令**没有包并发可限** ⇒ 它在这里
  **什么都没做**。写上去会产生「已经防住了」的**虚假保障感**，比不写更糟（有人看到它就不再查真实成因）。
- 已知 flake 的触发因子是**机器上其他进程**（规则 6b：「`-p 1` 对 agent 是必要但未必充分」），
  `-p 1` 对此**完全无效**。
- ⇒ 若跑 `internal/agent`，判据是**单次调用的墙钟耗时**：`< 120s` 为健康；接近或超过 300s
  ⇒ 命中已知超时，**记录后不阻塞**。

```bash
# P1e-A 的 Tier A（agent 测试默认不跑，见上）
GO=/Users/zmb/rsi-toolchain/go/bin/go
CGO_ENABLED=0 $GO test ./internal/model ./internal/codingagent -count=1
CGO_ENABLED=0 $GO test ./tests -run TestNoProductNamesInCoreHygiene -count=1
# 可选（不阻塞）：
#   time CGO_ENABLED=0 $GO test ./internal/agent -count=1     # 判据是 <120s，不是 PASS 数
```

**★ 已删除「`git stash` 对照」判据**（team-lead 决策 4(1)）：
`git stash` 作用于**整个 worktree**，会把这个共用工作目录里**别人未提交的改动一起 stash 走** ——
在本仓库（多 agent 共用同一 worktree）这是**破坏性操作**。且有了判据 a+b，这一格**根本不需要跑测试对照**。


### 6.5 构建 / vet / gofmt

```bash
GO=/Users/zmb/rsi-toolchain/go/bin/go
CGO_ENABLED=0 $GO build ./... && CGO_ENABLED=0 $GO vet ./internal/model ./internal/agent ./internal/codingagent

# ① 只检查本批改动的 5 个文件 —— 期望：输出为空
/Users/zmb/rsi-toolchain/go/bin/gofmt -l \
  internal/model/program_registry.go internal/agent/agent.go \
  internal/agent/candidate_skip_test.go internal/agent/domain_unknown_test.go \
  internal/agent/rollback_qualification_test.go

# ② 目录级（会报 2 个既有漂移文件，见下）—— 期望：恰好这 2 个，不多不少
/Users/zmb/rsi-toolchain/go/bin/gofmt -l internal/model internal/agent internal/codingagent
```

- **对象**：3 个目录的全部 `.go`
- **层次**：编译 / 静态检查 / 格式
- **口径**：`CGO_ENABLED=0`（简报硬要求）

#### 6.5.1 ★ 两个**既有** gofmt 漂移文件（实测，别当成本批引入）

在基线 `1756ae9` 上实测 `gofmt -l` 会列出**恰好 2 个**文件，且它们**与本批无关**：

```
internal/agent/adapter_identity_test.go
internal/agent/source_stage.go
```

**已核实为既有**：这两个文件在工作区是干净的（`git status` 无输出）⇒ 漂移在 `HEAD` 就存在，不是任何人这轮改坏的。
**本批的 5 个目标文件全部 `gofmt` 干净**（实测 `gofmt -l <5 files>` 输出为空）。

**⇒ 三条硬要求：**

1. **判据写法改成「恰好这 2 个，不多不少」**，不是「输出为空」。写成「空」会让工程师以为是自己弄坏的。
2. **绝对不要 `gofmt -w internal/agent`（整目录）** —— 那会把这两个既有漂移文件一起格式化，
   产生**非注释行改动** ⇒ **判据 a 直接红**，而且把一个纯注释 PR 变成「混入无关格式化」的 PR。
   **只 `gofmt -w` 上面那 5 个文件**。
3. 这两个文件的漂移**登记为遗留，本批不修**（修它属于格式专项，不属于去产品化）。

> 这条是「判据活性」的反面教训：**如果规格把期望写成「输出为空」，一个正确施工的 PR 会红在一条与本批无关的既有缺陷上。** 判据必须**锚在可控集合**（本批 5 文件）上，而不是锚在「整个目录干净」这个本批无法保证的状态上。

### 6.6 基线（shrink-only + 同 commit）

**★ 重生成基线的唯一路径是那个测试用例，不是 CLI 开关。CLI 没有 `--update`：**

`cmd/corehygiene/main.go:23-26` 原文：
```
★ 为什么 CLI 没有 --update：基线是审批物，写路径只能有一条
（RSI_COREHYGIENE_UPDATE=1 go test ... -run TestRegenerateBaselineShrinkOnly，
它强制「只减不增」且必然过 code review）。读可以多渠道，写只能一条。
```

```bash
CGO_ENABLED=0 RSI_COREHYGIENE_UPDATE=1 $GO test ./internal/governance/corehygiene \
  -run TestRegenerateBaselineShrinkOnly -count=1
git show --stat HEAD   # 必须同时含 docs/governance/core-hygiene-baseline.json
```

> ⚠️ **不要写 `corehygiene --update-baseline`**：该 flag 不存在（`main.go:59` 的 usage 只有
> `--root` / `--by-file` / `-h`），会直接报「未知参数」并以 exit 2 结束。本文初稿曾误写此命令，已更正。

- **对象**：`docs/governance/core-hygiene-baseline.json`
- **层次**：守卫账本
- **口径**：**shrink-only**（只许减，不许新增/改口径）。该用例**强制**只减不增（`baseline_update_test.go:18`），
  想「顺手加一条」会直接失败 —— 这是设计，不是障碍。
- **期望**：`violations` 98→90，`dependency_edges` **不变**（4），`core_dir_digest` **不变**（`9917e827358cac4f`）。**digest 若变了就是口径漂移 ⇒ 立即停下排查**（本批没有增删目录，digest 不该动）。
- **同 commit**：代码改动 + 基线必须落在**同一个 commit**（P1-pre §5 判据 3：分两次提交会留下一个 `removed` 非空的中间态）。

### 6.7 判据活性（规则 3）：证明既有守卫对这批**活着**

本批**不新增守卫代码**，只需证明守卫真的会抓：

```bash
# (a) 文本守卫活性：把产品词塞回生产注释 → 必须 FAIL
#     临时改 internal/model/program_registry.go:25 为「（如 go-adapter / starrocks-adapter）」
CGO_ENABLED=0 $GO run ./internal/governance/corehygiene/cmd/corehygiene | grep status=
# 期望：status=FAIL，且 added 里出现 internal/model/program_registry.go（token=starrocks）
# ★ 若塞回去仍然 PASS ⇒ 守卫或口径失效，立即停下排查（不要继续改代码）
```

- **对象**：`internal/model/program_registry.go:25`
- **层次**：文本守卫（C3 分支）
- **口径**：`added` 非空 ⇒ FAIL
- **执行者**：本次人工（**无 CI ⇒ 不可写成「已自动回归」**）

```bash
# (b) 依赖边守卫活性：往留下的测试文件加一句产品 import → 必须 FAIL 且新增 1 条边
#     临时在 internal/agent/candidate_skip_test.go 的 import 块加：
#       _ "rsi-platform/internal/adapter/jsadapter"
# 期望：status=FAIL，新增 1 条 internal/agent → internal/adapter/jsadapter 的边
# 改回后必须重新 PASS
```

### 6.8 规则 3b 自查：本批**不新建任何夹具**

本批只改注释，不引入 fixture、不建桩、不造生产链。**规则 3b（夹具能造生产链的就不要手搓）在本批不适用** —— 因为本批**零夹具**。这不是规避，而是 P1e-A 的范围性质：它连一个 `if` 都不碰。

---

## 7. 风险与遗留（如实写）

### R1（低）：注释中性化会让 3 条注释失去「具体产品」这个锚点

§2.2.1 / §3.1 / §3.3 都把产品名换成了真实语言适配器。**风险**：后来人读注释时，不再知道当初触发这个坑的是哪个产品。
**缓解**：`agent.go:1875` 的论据（890 个参数）保留了，坑的**触发条件**仍可读。其余两处换了同类别真实适配器，论点不损。
**接受理由**：这是 positioning §10.1 的明确取舍 —— Core 不得出现具体产品名。审计线索让位。

### R2（中）：`domain_unknown_test.go:31-33` 的**产品语义残留**，守卫抓不到

```
Name: "compaction_threads", Scope: "be"
```
`compaction_threads` 与该领域的 `be` 作用域都是**产品专属载体**，但不含 `starrocks`/`pulsar` ⇒ 守卫**永不报**。这正是 `p1-pre` §8 的 S 类形态（S1/S2/S4 同一性质：「改完还是产品结构」）。
**本批不改**（改成通用参数会牵动 `clamp` 边界用例的覆盖，该文件 L24-27 已把该巧合写成意图）。
**归属**：登记为遗留，交 P1f 统一处置 S 类，或另开专项。**不建议在 P1e-A 里顺手改** —— 那会把「纯注释 diff」变成「夹具语义 diff」，破坏本批的零风险性质。

### R3（中）：`internal/agent` 的 300s flake 让「测试计数」不可作硬判据

§6.4 已定口径：**`internal/agent` 在 P1e-A 标为「不阻塞」**（判据 a 已机械证明行为未变），
若仍要跑则只认 `< 120s` 耗时上界 —— **不用计数、不用 `-p 1`**（单包里它是空操作，见 §6.4）。

**必须诚实登记的事**：QA 的 `1/9` 是**负载混合样本**，不是基率 —— **分母不干净，概率没有意义**，
所以本文**不**给出「连过 N 次的概率」，也**不**给出任何百分比。`AGENTS.md` 规则 6b 已同步撤回了那类表述。
**所以 `internal/agent` 的全绿证明强度天然低于另两个包。** 结项报告里要写成
「✅ 已验证（本次人工，含已知 300s 超时说明）」或「⚠️ 本批未跑，理由见 §6.4」，**不许**写成「已自动回归」。

**另注**：flake 的那个用例 `TestSourceCandidateBlockedWhenDeclaredDependencyMissing` 正好住在 `internal/agent/dependency_gate_test.go` —— 也就是 **P1e-B 的 8 个造边文件之一**。若 P1e-B 采用「改桩」，该用例的 flake 会消失（不再跑真 node）；若采用 B3 抽包，它会跑完整链路 ⇒ **flake 特性会变**。这条必须写进 P1e-B 的规格（与 §6.0.1 的「基线失效」是同一件事的两个面）。

### R4（高，阻塞）：两条依赖边在本批不可清 → 见 §4 / §5

- 根因单一：`runSourceOptimization`（`agent.go:1397`，190 行 `*Runner` 方法，11 处测试调用点）。
- 不可用 `export_test.go` 绕过：边的归属是**目录**（`deps.go:82`），不是 package 子句。
- 三条出路（B1 导出 / B2 改走 `Run` / B3 抽包）**全部需要 team-lead 决策**，其中 B1、B3 触及生产。
- **已按「若需要改生产 API 或生产行为，先停下报告」停在此处。**

### R4.1 B4 可行性判定（team-lead 提案 —— P1e-B 的输入）

team-lead 否掉 B1/B2/B3 并提出 **B4**：把 `runSourceOptimization` 的输出显式化成结构，只导出结构、不导出内部符号。
核心问题（team-lead 原话）：「生产里 `RunSourceOptimization` 的唯一消费者就是 `Run` 自己（它还不调用导出版，它调用未导出的那个）—— 这算不算『只为测试导出』？」

#### 判定：**B4 原样不通过；改成 B4′ 通过。差别只有一件事 —— `Run` 必须真的消费返回值，不能 `_ = out`。**

判据用 **P1d §2.1.2 的原文**：「**新导出符号的消费点只有迁出的这一个测试文件** … ⇒ 违反」。
即：**规则看的是「消费点集合」，不是「符号听起来像不像公共能力」。**

| 形态 | 导出符号的消费点集合 | 是否「只为测试导出」 |
|---|---|---|
| **B4 原样**（`Run` 保留调未导出版；导出方法只被 4 个测试调） | **{4 个测试文件}** | ❌ **算**。「未来可能有调用方」是**投机性未来消费者**，不是证据 —— P1c/P1d 拒绝其它符号时用的正是同一条推理 |
| **B4′**（`Run` 改调导出版并**真消费** `out.Evals`/`out.Skips`；未导出的 `runSourceOptimization` **被替换而非并存**） | **{`Run`（生产）} ∪ {4 个测试文件}** | ✅ **不算**。生产侧有真实消费者 ⇒ 它是**重构**，不是测试钩子 |

「**被替换而非并存**」是可核验的特征：B4 原样会留下 `runSourceOptimization`（未导出）+ `RunSourceOptimization`（导出）**两个同体并存** —— 并存本身就是「导出只为外面看」的证据。B4′ 下未导出那个**消失**。

#### B4′ 在生产侧已有真实消费点 —— 实测 4 处，不需要任何新逻辑

`Run` 在 `:795` 之后**已经在用** `evals` 与 `skips`：

| 行 | 代码 | 用到 |
|---|---|---|
| `agent.go:783` | `optimizer.NoMeasurementError(len(evals)+len(skips), skips)` | `evals` + `skips` |
| `agent.go:807` | `valid := optimizer.SelectFrontInputs(evals)` | `evals` |
| `agent.go:826` | `optimizer.BuildReport(goal, baseline, evals, front)` | `evals` |
| `agent.go:830` | `optimizer.AttachSkips(report, skips)` | `skips` |

⇒ 把两个出参改成返回结构的字段，**生产侧只是把 `&evals`/`&skips` 换成 `out.Evals`/`out.Skips`**，是**行为等价的接线**，不是为新结构发明用途。这是 B4′ 成立的**实质理由**：`Outcome` 承载生产**本来就要的数据流**，不是为测试新造的窥视孔。

#### 但签名必须改：草案的 `(goal, actx)` 会改行为

| 参数 | 现状 | 能内部化？ | 证据 |
|---|---|---|---|
| `cm *optimizer.CandidateManager` | 调出方传入 | ❌ **绝对不能** | `cm` 在 `Run:459` 创建，**参数阶段** `:596` 写、**源码阶段** `:1621` 写 —— **同一份 CandidateManager 跨两阶段共享**（候选去重 / memo / 编号一致性）。内部自建 ⇒ **跨阶段去重失效 ⇒ 行为变更** |
| `mode benchmark.EvalMode` | 局部变量 `mode := decision.Mode`（`:388`），**不是字段** | ❌ 不可 | 不是 `r.evalMode`，读字段拿不到 `Run` 实际用的值。可走已导出的 `SetEvalMode`（`serve_eval.go:39`），但会引入「调用方忘记设」的隐式状态 ⇒ 不如显式传参 |
| `baseline` / `baselineStats` / `baselineConfig` | 阶段输入 | ❌ 不可 | 4 个测试**各自注入不同基线**：`dependency_gate:85` 传 `CloneConfiguration(actx.Configuration)`；`config_isolation:132` 传 `CloneConfiguration(baseCfg)`（`:128` 注释明写「无论 actx 当前被改成什么，源码压测都必须用它」）；`source_optimization_docker:77` 传 `{"cpu_seconds":0.001}, nil, nil`；`worktree_source:250` 传 `{"latency_ms":130,"cpu_seconds":0.5}, nil, nil`。内部推导 ⇒ 这些断言全部失效 |
| `ctx` | 调出方传入 | ❌ 不可 | 测试传 `context.Background()`；`Run` 传自己的 `ctx` |

⇒ **唯一正确签名 =「当前内部签名 − 2 个出参 + 返回 Outcome」**：

```go
// 生产（internal/agent/agent.go）
type SourceOptimizationOutcome struct {
	Evals []*optimizer.EvaluatedCandidate
	Skips []optimizer.SkipRecord
}

func (r *Runner) RunSourceOptimization(
	ctx context.Context,
	goal *optimizer.Goal,
	baseline map[string]float64,
	baselineStats map[string]*benchmark.MetricStats,
	baselineConfig map[string]interface{},
	actx *adapter.Context,
	cm *optimizer.CandidateManager,
	mode benchmark.EvalMode,
) (*SourceOptimizationOutcome, error)
```

**两个好消息**：

1. **没有未导出类型泄漏** —— 8 个参数类型全部已导出：`context.Context`、`*optimizer.Goal`、`map[string]float64`、`*benchmark.MetricStats`、`map[string]interface{}`、`*adapter.Context`、`*optimizer.CandidateManager`、`benchmark.EvalMode`。
2. **`skipSink` 可以直接删**（变参出参 → `Outcome.Skips`）：实测全仓**只有 `Run:795` 一处**传它；3 个留下的测试文件（`agent_bridge_test` / `source_e2e_test` / `source_significance_wiring_test`）**一处都没传**（`grep skipSink` 为空）⇒ 删变参**零连带**，且比保留更干净。

#### 草案的 `Events` 字段必须去掉

草案的 `SourceOptimizationOutcome` 含 `Events []optimizer.Event`。**删掉**，理由：事件已有**导出的**通路 —— `Runner.SetObserver`（`agent.go:110`）。实测 4 个待迁文件**全部已在用 `SetObserver` 收集事件**（`dependency_gate:77`、`config_isolation:124`、`source_optimization_docker`、`worktree_source`）。

把事件再缓冲进 `Outcome` 需要在生产里新增「双写 observer + 切片」机制，而**唯一需要读它的就是测试** —— 这才是**真的**「为测试新增生产机制」。删掉 `Events` 恰好清掉 B4 里唯一那点「为测试造机制」的成分。

#### B4′ 只解开 `runSourceOptimization`，另外 6 项仍需按 P1d §2.2 复制

| 符号 | 被谁需要 | 处置 |
|---|---|---|
| `worktreeBaseDir`（8 行纯） | `source_optimization_docker`、`worktree_test` | 逐字复制 |
| `cloneContext`（14 行纯） | `worktree_test` | 逐字复制 |
| `applyCandidateConfig`（4 行） | `config_isolation` | 逐字复制 |
| `sourceProjectRoot`（25 行纯） | `worktree_source` | 逐字复制 |
| `evaluationSummary` + `formatMetrics`（~25 行纯） | `reason_surface` | 逐字复制 |
| `createSourceWorktree`（30 行，含 `r.emit`） | `worktree_source` | 复制但**丢弃事件发射** ⇒ **登记为行为偏差**：复制版去掉 `emit` 后，worktree 复制测试资产时那条「已把 N 个测试用例文件复制进 worktree」事件不再产生。`worktree_source_test:106` 只断言 `root`/`cleanup`/`wtCtx`，**不断言该事件** ⇒ 可接受 |

#### 诚实登记的缺点（B4′ 不是免费午餐）

1. **导出面 = 内部签名近乎原样暴露**：8 个参数里 `baselineStats` / `baselineConfig` / `cm` 是**阶段管道**而非干净契约。B4′ 满足规则的**字面**（有生产消费者），但**精神**上是「把内部编排函数抬成公开方法」。必须在 PR 描述里写明，**不许**包装成「新公共能力」。
2. **生产消费者恰好 1 个**（`Run`）。规则只要求「不只有测试消费」，1 个即满足；但这是**下限**。若将来 `Run` 不再调它，它立刻退化成「只为测试导出」⇒ 方法注释里必须钉住「消费点：`Runner.Run`」，改 `Run` 时同步复核（AGENTS.md 规则 6b 的精神）。
3. **`createSourceWorktree` 复制版丢事件**（上表），一处真实行为偏差，不影响现有断言。

#### 与 B3 的成本对比

| | **B4′** | **B3（抽 `internal/sourceopt`）** |
|---|---|---|
| 生产改动 | 1 个文件：签名 + 1 个新结构 + 4 处消费点接线；未导出方法**被替换** | 新包 + 190 行搬家 + 解决 `r.emit`/`r.adapter`/`r.depBaseQuals` 三个 Runner 字段依赖（需 handle/接口）+ 11 处调用点 |
| 工作量 | ≈ B3 的 **1/3** | 基准 |
| 耦合 | 仍是 `*Runner` 方法，**不解耦**，只让阶段可寻址 | **真解耦**，可脱离 agent 复用 |
| 清边 | ✅ 两条边 → 0 | ✅ 两条边 → 0 |
| 对审计的贡献 | 够（审计只要求边清零） | 更好，但超出审计要求 |

⇒ **B4′ 可行、规则可过、比 B3 便宜约 2/3、且足以清边。**
**B3 只在「想让源码优化阶段脱离 `Runner` 被复用」时才有额外价值 —— 那是产品需求，不是卫生审计需求。建议采用 B4′，B3 不立项。**

#### 一句话回答 team-lead 的问题

> 「生产里 `RunSourceOptimization` 的唯一消费者就是 `Run` 自己（它还不调用导出版）—— 这算不算『只为测试导出』？」

**按草案算；按 B4′ 不算。** 判据是「`Run` 是否真的调用并消费它」：
- `_ = out`（草案）⇒ `Run` 不算消费者 ⇒ 消费点只有测试 ⇒ **算**。
- `Run` 调它并用 `out.Evals`/`out.Skips` 喂给 `SelectFrontInputs`/`BuildReport`/`AttachSkips`（现状这 4 处**已经在用**这两个值）⇒ `Run` 是真实消费者 ⇒ **不算**。

而 B4′ 不是为过关硬造：`Outcome` 的两个字段**正是生产本来就要传给 Pareto 选择与报告构建的数据**。草案危险之处就是 `_ = out` 这一行 —— 它把「生产需要这份数据」伪装成「生产不需要，只是测试想看」。



### R5（低）：`tests/optimizerwiring/dependency_gate_test.go` 与 `internal/agent/dependency_gate_test.go` **重名**

两个文件同名、同包功能族（都测依赖门禁），但属于不同批次：前者是 P1c 已 merge 的产物，后者是 P1e-B 要动的 8 个造边文件之一。
**风险**：review 时极易混淆，也容易把 task #21 的改动打到错的文件上。
**缓解**：P1e-B 迁移时目标包内**建议改名**为 `source_dependency_gate_test.go`（避免 `tests/agentwiring/dependency_gate_test.go` 与 `tests/optimizerwiring/dependency_gate_test.go` 撞名）。

### R6（低）：task #21（`dg:465` 自指断言）的批次归属 —— **我判断应挂 P1f，不挂 P1e**

简报要我判断该放本批还是 P1f。**结论：P1f。**

三条理由，都可核验：

1. **文件不重叠**：task #21 的目标是 `tests/optimizerwiring/dependency_gate_test.go:465`（属 P1c 已交付的 `tests/optimizerwiring/`）。P1e 的范围是 `internal/{model,agent,codingagent}/`。**零重叠。**
2. **对 P1e 的验收数字零贡献**：P1e-A 的判据是「违规 98→90」。task #21 是**在 `tests/` 里加一条注释**（任务描述明写「代码零改动」），`tests/` 不在扫描口径内（`naming.go:66-74` 的 `exemptDirs` 含 `tests`）⇒ **对 90 这个数字和 4 条边都无影响**。混进 P1e 的 PR 会让 diff 出现无法归因的改动。
3. **反例（为什么更不能放 P1e）**：P1e 要动的 8 个造边文件里**有一个就叫 `dependency_gate_test.go`**（`internal/agent/`）。task #21 的简称是 `dg:465`。两个 `dependency_gate_test.go` 同处一个 PR，`dg` 这个简称会指向两个文件 ⇒ **正是 R5 那个混淆的放大器**。

⇒ **建议**：task #21 挂 **P1f**（收口批，把跨批遗留注释一次补齐）。若 P1f 范围已过重，则它**应当是第一个可以安全外置的项**（因为它是纯注释，và 不依赖任何批次的代码状态）。

### R7（低）：`p1-pre` 文档自身的口径自相矛盾，后续引用需谨慎

- `p1-pre` §1 的警告说「C2=注释、C3=字符串」——**错**（`scan.go:21-22`：C2=字符串、C3=注释）。
- `p1-pre` §3 的列标题说「C1 标识符 / C2 字符串 / C3 注释」——**这一处是对的**。
- 但 §1 那句「列序是 ident/comment/string，不是 C1/C2/C3 字面顺序」——**对的，且是关键**。

⇒ 三句里两句对一句错，混在一起读就会产生简报那个误读。**建议在 P1f 收口时修正 `p1-pre` §1 的括号内文字**（`C2=注释、C3=字符串` → `C2=字符串、C3=注释`）。本批不改历史文档（避免范围蔓延），但登记在此。

### R8（中）：`internal/agent` 有 **2 个既有 gofmt 漂移文件**，会误伤判据 a

**实测**（基线 `1756ae9`，工作区干净 ⇒ 漂移在 HEAD 就存在）：

```
internal/agent/adapter_identity_test.go
internal/agent/source_stage.go
```

**风险**：只要有人对本批目标目录执行**整目录** `gofmt -w`，这两个无关文件会被重排 ⇒
产生**非注释行改动** ⇒ **判据 a 直接红**，而红的成因与去产品化毫无关系。
更糟的是「红在一条既有缺陷上」，容易被误判成「本批改坏了」。

**缓解**（已写进 §2.3 / §6.5.1）：
1. `gofmt -w` **只作用于本批 5 个文件**（它们实测本来干净，对它们 `gofmt -w` 是无操作）；
2. §6.5 的判据从「输出为空」改为「**恰好这 2 个既有文件，不多不少**」，锚在可控集合上；
3. 这 2 个文件的漂移**登记为遗留，本批不修**（属格式专项）。

> 这条是规格自查抓到的：**我初稿把 §6.5 的期望写成「输出为空」，那会让一个正确施工的 PR 红在无关缺陷上。** 判据必须锚在「本批能控制的集合」，不是锚在「整个目录干净」这种本批无法保证的状态。

---

## 8. 施工顺序（P1e-A，可直接照做）

| 步 | 动作 | 文件:行 | 校验 |
|---:|---|---|---|
| 1 | 改生产注释 | `internal/model/program_registry.go:25`、`:37` | §2.2.1 / §2.2.2 |
| 2 | 改生产注释 | `internal/agent/agent.go:1875` | §2.2.3 |
| 3 | 改测试注释 | `internal/agent/candidate_skip_test.go:51` | §3.1 |
| 4 | 改测试注释 | `internal/agent/domain_unknown_test.go:29` | §3.2 |
| 5 | 改测试注释 | `internal/agent/rollback_qualification_test.go:43` | §3.3 |
| 6 | `gofmt -w` 上述 5 个文件 | — | `gofmt -l` 空输出 |
| 7 | **出「before/after 注释对照表」**（判据 c，6 条逐条写根因） | — | §6.0.3；缺表 = c 未通过 |
| 8 | **判据 a**：非注释行改动 = 0 | — | §6.0.2 的命令，输出为空 |
| 9 | `CGO_ENABLED=0 go build ./... && go vet <3 包>` | — | §6.5 |
| 10 | Tier A：`model` + `codingagent` 恒等式 + 守卫门禁（**agent 不跑/不阻塞**） | — | §6.4 |
| 11 | 跑守卫活性实验（§6.7 a/b），改回 | — | `FAIL` → `PASS` |
| 12 | **判据 b ① 段**：跑守卫，**期望 FAIL**，`removed` 恰好 8 条且身份对得上 §0.3 | — | §6.2.1；**贴 `removed` 8 条留证** |
| 13 | **判据 b ② 段**：重生基线（测试用例，**不是 CLI flag**） | `docs/governance/core-hygiene-baseline.json` | §6.6：只减不增 |
| 14 | **判据 b ③ 段**：复跑守卫，**期望 PASS**：基线 90 / 当前 90 / 边 4 / 4 / digest 不变 | — | §6.2.1；**读 `status=`，不看退出码** |
| 15 | 提交（`git rev-parse HEAD` 当场核后再引用） | — | `git show --stat` 含基线文件；§6.0.4 |
| 16 | 报告数字交**第二人重跑** | — | §6.0.5 双人重跑表 |

> **判据 a 与 b 必须成对出现**（§6.0.2）：只有 a 的 PR 可能是**空 commit**；只有 b 的 PR 可能**动到了非注释行**。
> **判据 b 是两段式的**（§6.2.1）：第 12 步 **FAIL 是期望结果**，不是出错 —— 它证明「删对了」。第 14 步才 PASS。

**禁止**：
- ❌ 不要顺手迁任何文件（那是 P1e-B）
- ❌ **不要越过 §2.0 的范围**：`knowledge/domain`(25) / `worker`(6) / `global`(59) 属 **P1f**，动了守卫会掉到 73 而非 90
- ❌ 不要改 `domain_unknown_test.go` 的 `Scope: "be"` / `compaction_threads`（R2）
- ❌ 不要为清边导出任何生产符号（§4.4 B1 已否；B4′ 属 P1e-B）
- ❌ 不要在改动前 `gofmt -w` 整包（会制造与注释无关的 diff）
- ❌ **不要跑 `git stash`**（共用 worktree，会 stash 走别人未提交的改动；§6.4 已删该判据）
- ❌ **不要把 `internal/agent` 的测试红当作阻塞项**（§6.4，本批它不阻塞）
- ❌ **不要写 `corehygiene --update-baseline`**（flag 不存在，§6.6）；**不要用 `if ! corehygiene`** 判 FAIL（永远判绿，§6.2.2）

---

## 9. 本文不决定的事

| 事项 | 归属 |
|---|---|
| 8 个造边文件怎么处置（迁 / 改桩） | **P1e-B**：方案已定为 **B4′**（§5.2 / §7 R4.1），待另开规格 |
| `runSourceOptimization` 的签名改造（B4′ 落地） | **P1e-B**。签名与返回结构见 §7 R4.1；**属生产改动，开工前须 team-lead 明确批准** |
| `runSourceOptimization` 是否抽成 `internal/sourceopt`（B3） | **不立项**（§7 R4.1 成本对比：B4′ 便宜约 2/3 且同样能清边）。仅在「源码阶段需脱离 `Runner` 复用」时重提 |
| `domain_unknown_test.go` 的产品语义残留（R2） | P1f 的 S 类统一处置 |
| `tests/optimizerwiring/dependency_gate_test.go:465` 的注释（task #21） | **P1f**（R6） |
| `p1-pre` §1 的口径笔误（R7） | P1f 收口时修正 |
| `internal/agent` 的 300s flake 是否加门禁 | `AGENTS.md` 规则 6b 已定性，修法（`-p 1` / Makefile）归 P1-env 或独立项；**本批只登记，不改** |
