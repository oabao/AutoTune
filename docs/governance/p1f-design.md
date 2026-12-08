# P1f 设计：`internal/knowledge/domain` + `internal/worker` 去产品化

> **本规格的 base 是 `ea714e7`。** 本文所有数字都写成 `<值> @<base>`（`AGENTS.md` 7m）。
> 引用位置一律「行号 + 该行原文」，或改用可 grep 的标识符作主锚点。

## §0 现状与范围

### 0.0 ★★ 本批是**收口批次**（P1a–P1f 的最后一批）

```
当前剩余 = 25（knowledge/domain）+ 6（worker）= 31 @ea714e7
生产仅 16 条（domain.go 15 + executor.go 1）；4 条依赖边全部 kind=test（生产 Core→Adapter 边 = 0）
```

⇒ **P1f 完成后，Core 的产品名违规与依赖边均为 0，P7b 可切 fail 模式。**

**这改变了本批的性质** —— 它不是「又一批清理」，是**收口**。

**★★ 因此验收标准必须写成「0/0」，不是「PASS」**：

| 写法 | 含义 | 够不够 |
|---|---|---|
| `status=PASS  基线 0 / 当前 0` | 当前等于基线，且基线为 0 | ✅ **P7b 要的是这个** |
| `status=PASS  基线 31 / 当前 31` | 等于基线，但基线非 0 | ❌ 这只是「没新增」 |

⇒ **「0」和「PASS」是两件事**：前者是「没有违规」，后者是「等于基线」。**P7b 要的是前者。**

### 0.1 守卫实测（`@ea714e7`）

> **★ 两层必须分开写（QA 提出，我采纳）** —— 它们是**两个事实**，不是同一个数：
>
> | 层 | 值 | 谁核过 | 依据 |
> |---|---|---|---|
> | **基线记录** | `violations` 数组 **31 条**、`dependency_edges` **4**、`files_scanned` **486**、`core_dir_digest` `9917e827358cac4f` | **QA 离线核对**（JSON 是数据文件，无需 toolchain） | `git show ea714e7:docs/governance/core-hygiene-baseline.json` |
> | **守卫运行值** | `status=PASS` / `当前违规=31` / `当前依赖边=4` | **架构师运行，QA 未复核**（本机无 Go toolchain） | 运行 `corehygiene` |
>
> **理由**：「基线里写着 31」与「守卫算出 31」若合成一个数，将来出问题时**无法判断是基线错了还是守卫没跑**。
>
> 注：基线里 `violations` 是**数组**（31 个条目），不是标量 `31` —— 引用时应写「数组 31 条」。

```
status=PASS  基线违规=31  当前违规=31  基线依赖边=4  当前依赖边=4   文件 486
```

### 0.1.1 ★ 31 条的**构成**（QA 离线核出，我复核；全部来自 baseline json，无需 toolchain）

> **决定处置的是构成，不是总数。** 「31 条分布两个包」与「15 条集中一个文件」是两种不同的问题。

```
violations 数组长度 = 31
按 class : C1=8 / C2=15 / C3=8
按 path  : domain.go 15 / domain_test.go 10 / adapter_identity_test.go 5 / executor.go 1
按 token : starrocks 17 / pulsar 14      ← 只有这两个词
```

| 层 | 文件 | 条数 | 占比 |
|---|---|---:|---|
| **生产** | `knowledge/domain/domain.go` | **15** | 48% |
| **生产** | `worker/executor.go` | **1** | 3% |
| 测试 | `knowledge/domain/domain_test.go` | 10 | 32% |
| 测试 | `worker/adapter_identity_test.go` | 5 | 16% |

⇒ **生产仅 16 条（52%），测试 15 条（48%）。重心是 `domain.go` 一个文件的 15 条。**
⇒ **C1（标识符）8 条：2 条在生产（都在 `domain.go`）、6 条在测试** ⇒ 「改标识符波及引用」的成本，生产侧只涉及 2 条。

### 0.1.2 ★★ 报告措辞通则（team-lead 提出，覆盖本批已抓到的三次夸大）

> **只写「本批实际改变了什么」，不写「本批达成了什么状态」。**

**自检动作**：把这个动词换成它的反义词，句子还成立吗？

| 拟写的句子 | 换反义词 | 还成立？ | 判定 |
|---|---|---|---|
| 「迁移了 7 条领域知识」 | 「没迁移」 | ✗（确实迁了） | ⚠️ 但「迁移」听起来像能力，实际**仍无人用** ⇒ 改写 |
| 「消除了 4 条架构耦合」 | 「没消除」 | **✓（本来就没有）** | ❌ **不该写** |
| 「解除了 Core 对 Adapter 的依赖」 | 「没解除」 | **✓（生产侧本就是 0）** | ❌ **不该写** |
| 「把 4 条**测试侧**边迁出 Core 目录」 | 「没迁出」 | ✗ | ✅ 该写 |

**本批已抓到的三次夸大**：

| # | 夸大写法 | 实际 | 拦在 |
|---|---|---|---|
| ① | 「迁移了 7 条领域知识」 | 搬了个位置，**仍无人用** | §2.0.2 |
| ② | 「消除了 4 条架构耦合」 | 生产侧本来就是 0 | §0.1.2 |
| ③ | 「边归零 = 解耦」 | 是**移出扫描范围**，不是不存在 | §0.1.2 三层递进 |

> **这条通则比逐条列禁令可执行** —— 它给了**自检动作**（换反义词试一下），而不是一张需要背的清单。

### 0.1.3 依据口径：`git show <ref>:<file>`，以及「文件不在视野」

**工作树 HEAD 是共享可变状态；`grep <file>` 读的是「当前那条分支」，不是「你以为的那条」。**

⇒ 依据列必须写 `git show <ref>:<file>`，不写「我看了一眼文件」。

**视图陷阱的三种形态**（QA 归纳）：

| 形态 | 表现 | 检出方式 |
|---|---|---|
| ① tree vs 工作树 | 同 commit 两视图不等 | 两条命令各跑一次 |
| ② 工作树 HEAD 在别的分支 | 读到的是别的分支的版本 | `git rev-parse --abbrev-ref HEAD` |
| ③ **文件在该 ref 上根本不存在** | 工作树里「没有」，**无任何提示** | `git cat-file -e <ref>:<file>` |

**③ 最危险**：「没有」与「空」在工作树上无法区分，而 `git show` 会直接 fatal。
**本轮实测**：写规格时 `p1f-design.md` 一度不可见（工作树被切到 `main`），
**因已提前提交而零损失** —— 这是本轮四次「工作树被切」中第一次无损失，原因是那个动作的收益第一次被观测到。

### 0.1.4 ★★ 依赖边：**4 条全部是 `kind: "test"`**

```
edge: internal/agent  -> internal/adapter/jsadapter   | kind = test
edge: internal/agent  -> internal/adapter/rustadapter | kind = test
edge: internal/worker -> internal/adapter/bootstrap   | kind = test
edge: internal/worker -> internal/adapter/goadapter   | kind = test
```

⇒ **生产代码的 Core→Adapter 依赖边 = 0。** 这 4 条全是**测试**引入的。

**★★ 三层递进，每一层都不能跳（QA 收刀，我采纳）**

| 层 | 事实 |
|---|---|
| 1 | 生产侧 Core→Adapter 边**本来就是 0**（4 条全是 `kind: test`） |
| 2 | P1f 做的是**把测试侧 4 条边的载体迁出 Core 目录** |
| 3 | 迁出后守卫 `dependency_edges` 归零 —— 这证明的是**「Core 范围内不再有这类 import」**，**不是「仓库里不再有」** |

> **⚠️ 而且「边 4→0」本身也不是「解耦」—— 是「移出扫描范围」。**
> 守卫的 `scanDeps` 只扫 `checkedPackages` 那 10 个 Core 目录；测试文件挪到 `tests/*wiring` 后，
> **边是从扫描范围里消失了，不是不存在了。**

⇒ **报告措辞禁止**：「P1f 解除了 Core 对 Adapter 的依赖」（生产侧本就没有）；
也禁止把「边归零」说成「解耦」（那是扫描范围的结论）。
**允许**：「把 4 条**测试侧**依赖边迁出 Core 目录；守卫在 Core 范围内不再计入」。

> **这与 §6.0.7（计数）和 7l ⑤（跨行）是同一维的失效：把「范围内的结论」写成「世界范围内的结论」。**

**`dependency_edges == 0` 的准确定义（QA 给出，我复核）**：

> **从任何一个 Core 包出发（起点可为生产或测试文件），沿生产 import 链（含经中间包装包的传递路径）
> 可达的禁止目标（adapter）为零。**
>
> - **不包含**以非 Core 包为起点的 import —— `tests/*wiring` 正是为此存在，它们**应该** import adapter；
> - **也不等于**「解除了架构耦合」—— 那 4 条边**全部 `kind="test"`**，生产侧本来就是 0。

依据：`deps.go:241-244` 只遍历 `corePkgs`；`deps.go:295` 对非禁止目标沿 `g.prod` 继续展开（含传递路径）；
`deps.go:307` 说明 Core 是**递归**口径。

**★★ 「产品名清零」只能限定在 Core 范围内 —— 且**不要写单一「减量」数字**

**迁移与删除的全仓减量不同**（QA 实测）：

| 处置 | domain 部分 | worker 部分 | 末态 |
|---|---|---|---|
| **迁移**（本批选定） | 22 行 / 27 次 —— **换 path，仍在 `*.go` 里 ⇒ 全仓计数不变** | 6 行 / 7 次（中性化才消失） | 2279 次 / 1635 行 |
| 删除 | 全消失 | 6 / 7 | 2252 次 / 1613 行 |

⇒ **规格不给单一「预期减量」** —— 总量取决于逐条处置。改用三条判据：

**d-1 Core 内清零**：`violations == 0` 且 `dependency_edges == 0`（语义见 §0.1.4：起点限 Core、可经包装包、终点 adapter）。

**d-2 处置逐条登记，不预设总量**：31 条每条二选一并记录 —— **迁出**（path 离开 10 个 Core 目录）或
**中性化**（词被替换）。全仓计数变化 = 各处置加总，**逐条说明，不给单一预期数字**。

**d-3 搬真（防迁空壳）—— 唯一能区分「迁移」与「删除」的判据**（`d-1` 两种处置都能满足）：
```
迁移后：
  ① Core 内（10 个 Core 目录）分产品次数 **均须 = 0**：starrocks 0 / pulsar 0
  ② **Core 之外的净增**（不是新位置绝对值）分产品下界：
       starrocks 净增 ≥ 12 次
       pulsar    净增 ≥ 15 次
```

**★ 为什么必须是「净增」而不是「新位置绝对值」**（QA 指出，决定性）：
`internal/adapter/starrocks/` 在 base 就有 **148 行 / 152 次**产品名 ——
**一个绝对下界（如「新位置 ≥ 27 次」）会被既有内容满足，证明不了「这次搬进来了」。**
只有「净增」能证明。

**分产品基数的算法（`-i`，`grep -oi … | wc -l`，@`f7cd24d`）**：

```
Core 内 @base：  internal/knowledge   starrocks 12 + pulsar 15
                 internal/worker      starrocks  7 + pulsar  0
                 ──────────────────────────────────────────
                 Core 内合计          starrocks 19 + pulsar 15

迁移后「迁出 Core」的 = knowledge 的 12 / 15  ⇒ **Core 外净增下界 = 12 / 15**
worker 的 7 次走中性化，**不产生净增**（它是「消除」不是「迁走」）
★ 命令必须用 `grep -oi … | wc -l` —— **`-c` 会覆盖 `-o`，得到行数不是次数**
```

**★ `removed=31` 可按 path 前缀分解为两种处置**（让「搬走」与「改掉」在验收上可区分）：

```
path 前缀 internal/knowledge/domain/  → 「迁走」25 条  ⇒ 必须有对应的 Core 外净增
path 前缀 internal/worker/            → 「消除」 6 条  ⇒ 不产生净增
```

> **两个我犯过的错，留在这里防复发**：
> 1. 我最初给的下界是 `starrocks ≥17 / pulsar ≥10` —— 那是**按文件**算的
>    （`domain.go` 17 = sr 7 + ps 10；`domain_test.go` 10 = sr 5 + ps 5），而**两个文件都装两家产品**。
>    按它判，迁移完整时 sr=12 < 17 ⇒ **假红**。
> 2. 我第二次给的是「新位置绝对值」，会被 `adapter/starrocks/` 既有的 152 次满足 ⇒ **恒真**。
>
> **一个假红、一个假绿，都出在同一条判据上。** 共同根因是**选了错误的单位**
> （前者用「文件」承载「产品」，后者用「绝对位置」承载「增量」）。

**★ 并加两条防「顺手改」**：

1. **迁移后 knowledge 条目数必须仍为 7（4 StarRocks + 3 Pulsar），不增不减。**
   理由：`verify-accepted-evidence.md:545` 明说「参数约束」子项由 `DiscoverParameters` 提供、不在本包 ——
   但施工者看到只有 7 条时可能「补上」，那才是重复实现。
2. **新位置不得出现与 `DiscoverParameters` 职责重叠的参数约束数据。**

**★ 计数必须带 `-i`（硬要求）**：本批同一模式不带 `-i` 得 3 行 / 60 行，带 `-i` 得 22 行 / 148 行 ——
**这是本轮第 5 次同型失误**（见 §0.1.3 与 7m ①）。

**★ 末态对账必须比「键 + 重数」，不能只比键集合**：本批 31 条违规 / 30 个唯一指纹 / 15 组四元组、最高重数 ×5。

**判据 e：末态依赖边集合必须是 base 4 条的**子集**（不是「数量 ≤ 4」）**

```bash
comm -13 <(base 边四元组) <(head 边四元组)    # 必须为空
```

**为什么不能用「数量 ≤ 4」**：它**看不出「删 1 补 1」** ——
若 `TestLoadIntoStore` 留在 Core，会**新增一条** Core→Adapter 边，而总数仍是 4（或更小）⇒ 数量判据会通过。
**⇒ 只有子集判据能抓到「边被替换而非消除」。**

**★ 两个口径不可互相替代（team-lead 提出，我采纳）**：

> **守卫按「条目」（anchor+class）计 → 31 → 0；
> 检索按「词次」计 → 34 → 27（迁移后只减 worker 的 7）。**
> **两个口径都「对」，但都不能替代另一个。** 这是 7m ⑥「行 ≠ 次」再往上一层。

**★ 本批减量（迁移口径）= 6 行 / 7 次** —— 只有 `worker` 的中性化会减；
`domain` 的 27 次**不减**（只换 path，仍在 `*.go` 里）⇒ 全仓末态 **1635 行 / 2279 次**。
⇒ 只能写「**Core 范围内条目清零 + 全仓减量 7 次**」，**不能写「产品名清零」，也不能写「减 34 次」**（那是删除口径）。

**★ 本条判据的设计里发生过它自己要防的错**（team-lead 自陈，值得留档）：
「分产品下界」最初用**文件**这个粗粒度单位去承载**产品**这个细粒度区分 ⇒ 得到 17/10 的假下界（完整迁移时 starrocks 实际 12 < 17 ⇒ **假红**）。
**⇒ 与 7l ⑤（跨行）、7m ⑥（计数口径）、§6 扫描范围是同一族：用粗粒度单位承载细粒度结论。**
只比键集合会漏掉重数变化 ⇒ **且 `added` 必须为空**。

### 0.1.5 ★ base 的写法：取样点清单，不是单一 base

`ea714e7` 是 **P1e 的收尾点**，不是 P1f 的批次 base。7m ③ 说 base 有两个用途（定位 / 证明稳定），
本节用的是**第二种**，故写成取样点清单：

> **`violations[] 长度 = 31 @ea714e7 = a253a86 = f7cd24d`**
> （三者的 baseline blob `561eccac` **逐字节相同**；`core_dir_digest` 亦相同 ⇒ **Core 代码零变动**）

⇒ **不用 rebase 重算**（QA 用 blob 哈希证明，比「应该相同」强）。
**但 P1f 真正开工时，批次 base 必须换成开工那个 commit** —— 届时 blob 若变，就要重算。

| 文件 | ident / comment / string | 小计 |
|---|---|---:|
| PROD `internal/knowledge/domain/domain.go` | 2 / 6 / 7 | **15** |
| TEST `internal/knowledge/domain/domain_test.go` | 6 / 0 / 4 | **10** |
| TEST `internal/worker/adapter_identity_test.go` | 0 / 1 / 4 | **5** |
| PROD `internal/worker/executor.go` | 0 / 1 / 0 | **1** |
| **合计** | C1=8 / C2=15 / C3=8 | **31** |

依赖边 4 条（本批目标 0）：

| 边 | 归属 |
|---|---|
| `internal/agent → internal/adapter/jsadapter` (test) | **P1e-B**，未做 |
| `internal/agent → internal/adapter/rustadapter` (test) | **P1e-B**，未做 |
| `internal/worker → internal/adapter/bootstrap` (test) | **P1f** |
| `internal/worker → internal/adapter/goadapter` (test) | **P1f** |

### 0.2 与派单数字的差异（必须写明）

team-lead 派单时给的是「90 违规 / global 59 处」。**该数字在 `ea714e7` 已不成立**：
`#230`（P1f-1）已把 `internal/global` 的 59 处清零，基线 90 → 31。

- `90 @f9fcbda` 与 `31 @ea714e7` **都对**，裸写「90」即错。
- 派单给的本批逐文件数字（`domain.go` 15、`executor.go` 1）**仍然准确**，本规格沿用。

---

## §1 核心判据：产品名在**扮演什么**

### 1.1 判据

> **产品名是「任意标签」⇒ 中性化；产品名是「语义主体」⇒ 迁出 Core。**

**这条不是主张，本批两侧都有实例**（`#230` 已实践验证了一半）：

| 位置 | 产品名扮演什么 | 处置 | 证据 |
|---|---|---|---|
| `internal/global` 59 处 | **任意标签** —— 两个程序各占 6 CPU，与 Pulsar/StarRocks 无关 | ✅ 中性化（`#230` 已完成） | `#230` diff：`ID:"pulsar"` → `ID:"prog-a"` |
| `worker/adapter_identity_test.go` 5 处 | **任意标签** —— 测「`Type=domain` 不被当成语言类」，用哪家产品都一样 | **中性化** | `:337-340` |
| `worker/executor.go` 1 处 | **举例** —— 论证主体是「告警只挂成功结果」 | **中性化** | `:335` |
| **`knowledge/domain/domain.go` 15 处** | **语义主体** —— BE / Broker / Compaction / 投递语义**就是知识本身** | **★ 迁出 Core** | §2 |
| `knowledge/domain/domain_test.go` 10 处 | 测 `domain.go` 的知识 | **随迁** | §3 |

### 1.2 为什么 `domain.go` 不能中性化（关键论证）

条目「降低 Compaction 并发可降低 **BE** CPU 峰值」—— 把产品名换掉后得到
「某系统 Compaction 并发降低可降低 **BE** CPU 峰值」。**「BE」这个词本身就只对 StarRocks 成立**（存算一体架构的 Backend 节点）。
⇒ 中性化会产出**「看起来通用、实际只对一家成立」的假知识条目**，比现在更糟：现在至少诚实。

**同理**：`Pulsar Broker` 的 Broker、`投递语义` 都是消息中间件概念，不是通用调度概念。

### 1.3 决策单元是**知识条目**，不是违规计数

`domain.go` 的 15 条违规来自 **7 个知识条目 + 2 个导出函数 + 6 处文件/函数级注释**。
**逐条判定必须以「知识条目」为单位** —— 因为一个条目的 ID、Title、Description 三处产品名是同一件事，
按违规逐条决策会得出「这条 ID 迁、Title 留」这种自相矛盾的结论。

---

## §2 `domain.go`：7 个知识条目逐条判定（全部迁出）

### 2.0 ★★ 前置发现：整个包**没有生产调用方**（只有自测调用）

```
$ grep -rn "StarRocksKnowledge\|PulsarKnowledge" --include=*.go .
./internal/knowledge/domain/domain.go:13   （注释）
./internal/knowledge/domain/domain.go:16   （定义）
./internal/knowledge/domain/domain.go:62   （注释）
./internal/knowledge/domain/domain.go:65   （定义）
./internal/knowledge/domain/domain_test.go:10/37/50   ← 只有测试调用

$ grep -rn "knowledge/domain" --include=*.go . | grep -v "^./internal/knowledge/domain/"
./internal/governance/corehygiene/deps.go:312   （仅注释，非 import）
```

⇒ **`internal/knowledge/domain` 没有任何生产调用方，唯一引用是它自己的测试。**
文件头写「plan.md P6-03」—— 那是它的**出处**（阶段 P6 第 3 项任务，**已交付**）。
`docs/verify-accepted-evidence.md` 的「P6-03」节已判定：**「内容是真的，接线是零」**
（A 类问题，判定从 ACCEPTED 降级为 `IMPLEMENTED`）。当前计划中的真实消费点是 **P5-04**，尚未开始。

**⇒ 这使 Q1 从「怎么迁」变成「迁还是删」，是一个必须由 team-lead 拍板的选择：**

| 方案 | 违规 | 代价 | 适用前提 |
|---|---|---|---|
| **A. 删除整个包** | 25 → 0 | 丢掉验收文档判定为「内容是真的」的 7 条知识；P5-04 接线时需从 D07 重新提炼 | 若 P5-04 取消，或知识确认作废 |
| **B. 迁到产品包** ✅ **已定** | 25 → 0 | 把当前无人使用的代码搬进 `adapter/{starrocks,pulsar}` | P5-04 仍需这批知识 ⇒ 保留 |

**★★ 定案 B 的最终理由（team-lead 给出，比「P5-04 有消费计划」更硬）**：

> **删掉它 = 把一项「可修复的 A 类缺陷」变成「永久损失」。**

「内容是真的，接线是零」是**可修复**的（接线即可）；而删掉之后，验收文档那句「内容是真的」就**失去了实物**。

**我的建议：B（迁），不删。** 理由：
1. 知识内容本身是对的（D07 §11/§12 的案例沉淀），删了要重写；
2. 迁到产品包后，**它成为 Adapter 层的一部分** —— 这正是「产品知识属 Adapter」的正确归属，不是「死码搬家」；
3. 删除会让 P1f 的判据变成「删了 25 条」，**与「去产品化」的语义不符** —— 本批目的是把产品知识放到正确位置，不是消灭它。

**⇒ 但这是决策，不是事实。若 team-lead 选 A，§2.1 的迁移清单整体作废，改为删除清单。**

### 2.0.1 ★ 决策已下：选 B（迁出）

team-lead 决策，并补了一条比我的三条更硬的理由：

> **删除会让 P1f 的语义从「去产品化」变成「删代码」，而这批的验收判据是「违规归零」** ——
> 两者都能让数字到 0，但只有一个是对的。**如果允许「删掉违规代码」作为处置手段，
> 那后续任何批次都可以用「删功能」过验收，判据就废了。这条先例不能开。**

### 2.0.2 ★★ 必须写明：迁出后**仍然没有生产消费方**

> **迁移后的知识条目仍然无人使用。** `knowledge.Store` 只在 `controlplane/knowledge_service.go` 构造，
> **从未用 `domain.*Knowledge()` 灌入**。
>
> ⇒ 这是 **P5-04（知识库真实消费点）的缺口，不是 P1f 的成果**。
> P6-03 已于阶段 P6 交付本包并被降级为 `IMPLEMENTED`（内容为真、接线为零）；
> P1f 只是把它从 Core 挪到 Adapter 层，**不改变「仍未接线」这个事实**。
> ⇒ **P1f 只负责「让它归属正确」，不负责「让它被用起来」。**

**为什么这句必须写**：否则报告会写成「迁移了 7 条领域知识」（听起来像能力），
而实际是「把没人用的代码搬了个位置」。**这与本批反复抓的「假知识」是同一类 —— 搬完位置它依然没被用。**

**⇒ 报告措辞禁止**：不得写「P1f 实现了领域知识」「P1f 交付了 7 条知识」。
**允许措辞**：「把 7 条产品知识从 Core 移到 Adapter 层；它们仍无生产消费方，
接线属 **P5-04**（P6-03 交付时即为此状态，见 `docs/verify-accepted-evidence.md`）」。

### 2.0.3 顺带登记的独立缺口（不在 P1f 修）

`knowledge.Store` **有**生产消费者（`controlplane/knowledge_service.go`），
但**从没有人往里灌 `StarRocksKnowledge()` / `PulsarKnowledge()`** ⇒ **生产环境的知识库是空的**。
⇒ 建议单独立项，不在 P1f 处理。

---

**结论：7 条全部产品专属，全部迁出。无一条可中性化后留 Core。**

| # | 条目 ID | 内容摘要 | 产品专属？ | 处置 |
|---|---|---|---|---|
| 1 | `sr-bottleneck-compaction-cpu` | Title「StarRocks Compaction CPU 高会干扰查询」；Desc「存算一体 **BE** 上 Compaction CPU 占用高，会推高 BE CPU 峰值」 | ✅ **专属** —— 存算一体 + BE 是 StarRocks 架构 | 迁 `adapter/starrocks/knowledge/` |
| 2 | `sr-constraint-compaction-backlog` | Compaction 积压约束 | ✅ **专属** —— Compaction 是 StarRocks 存储引擎概念 | 同上 |
| 3 | `sr-hypothesis-reduce-compaction-concurrency` | Title「降低 Compaction 并发可降低 **BE** CPU 峰值」 | ✅ **专属** —— 假设对象是 BE | 同上 |
| 4 | （StarRocks 数据一致性条目） | Title「StarRocks 优化必须保持数据一致性」 | ⚠️ 表述通用，**但挂在 StarRocks 知识集下** | **同上（随集迁，不拆）** |
| 5 | `pulsar-bottleneck-broker-cpu` | Title「Pulsar **Broker** 单位消息 CPU 消耗高」 | ✅ **专属** —— Broker / 消息语义 | 迁 `adapter/pulsar/knowledge/` |
| 6 | `pulsar-hypothesis-batching` | 攒批降 CPU | ✅ **专属** —— 消息系统特有 | 同上 |
| 7 | `pulsar-constraint-delivery-semantics` | Title「Pulsar 优化不能破坏**投递语义**」 | ✅ **专属** —— 投递语义是消息中间件概念 | 同上 |

**第 4 条为何不单独留 Core**：它与 1–3 同属一个知识集，拆开会让知识集不完整
（StarRocks 的优化假设离开「必须保持数据一致性」这条约束就不成立）。**整集迁，不拆。**

### 2.1 迁移目标与函数归属

| 现位置 | 目标 | 说明 |
|---|---|---|
| `StarRocksKnowledge()`（`:16`） | `internal/adapter/starrocks/knowledge/` | 导出函数随知识集迁 |
| `PulsarKnowledge()`（`:65`） | `internal/adapter/pulsar/knowledge/` | 同上 |
| 文件头注释 `:1` `:3` `:13` `:62` | 随迁并改写为指向新位置 | 见 §6.3 判据 c |

**⇒ `internal/knowledge/domain` 包在本批后应不再存在**（或退化为不含产品知识的空壳/接口）。
**调用方处置见 §3.2** —— 这是本批最容易漏的地方。

### 2.1.1 ★ 决策已下：`internal/knowledge` 保留，`domain/` 子目录**整个删除**

team-lead 区分两层：

```
internal/knowledge/            ← Core 知识模型（Knowledge 类型 / Store / extractor / persist）
                                  产品无关，**保留**
internal/knowledge/domain/     ← 产品知识条目
                                  迁空后**整个目录删除**（不留空壳）
```

**判据**：迁完后 `ls internal/knowledge/domain/` 必须报「不存在」。
**禁止留 `doc.go` 写「这里以前放产品知识」** —— 那是死注释，而 7f 要求注释指向**现在就存在**的东西。

### 2.2 迁移必须证明「纯移动」

用 `git diff --find-renames` 验证：条目内容（ID / Title / Description）**逐字节不变**，
只有包名与 import 变。任何条目内容被顺手改写 ⇒ 迁出判据不通过。

---

## §3 `domain_test.go`：10 处随迁

### 3.0 ★★ 迁移产物分**三类**，不是两类（工程师发现、我复核 = 施工阻断）

| # | 产物 | 去向 |
|---|---|---|
| ① | 产品知识函数 `StarRocksKnowledge()` / `PulsarKnowledge()` | 各自的 `internal/adapter/<product>/knowledge.go` |
| ② | 单产品测试 `TestStarRocksKnowledge` / `TestPulsarKnowledge` | 随各自的包 |
| ③ | **★ 跨产品测试 `TestLoadIntoStore`** | **`tests/adapterwiring/knowledge_load_test.go`** |

**为什么 ③ 必须落在 `tests/`**（实测 `domain_test.go:48-58`）：

```go
func TestLoadIntoStore(t *testing.T) {
	store := knowledge.NewStore()
	for _, k := range append(StarRocksKnowledge(), PulsarKnowledge()...) {   ← 同时要两个包
	...
	sr := store.Query(knowledge.Filter{Domain: "olap"})            ← StarRocks
	mq := store.Query(knowledge.Filter{Domain: "message_queue"})   ← Pulsar
}
```

- **它同时 import 两个产品包 ⇒ 两个目标包都放不下它**；
- **也不能留在 `internal/knowledge/`** —— 那会让 **Core 包 import Adapter 包**，
  **自己造一条新的 Core→Adapter 测试边**，与本批目标（边 4→0）**方向相反**；
- **归属已有现成答案**：`naming.go:73` 显式登记 `"tests" // 验收用例层：允许保留真实 Adapter`。

**另注**：`domain.go` 一个文件装两家产品 ⇒ 迁移是**按产品拆成两个文件**，不是复制。

### 3.1 处置

与 `domain.go` **同一提交、同一目录**迁走（`internal/adapter/{starrocks,pulsar}/knowledge/*_test.go`）。
理由：它断言的是知识条目的内容与约束，离开被测对象无意义。

### 3.2 调用方实测结果：**为空**

```
$ grep -rn "StarRocksKnowledge\|PulsarKnowledge" --include=*.go . | grep -v "^./internal/knowledge/domain/"
（空）
```

⇒ **迁移不需要改任何调用方。** 这是好消息（无编译风险），但它同时暴露了 §2.0 的问题：**该包当前无人使用。**

**施工时仍须重跑此命令**并贴进 PR —— 若届时输出非空，说明期间有人接了线，需按 §3.2 原判据处置。

---

## §4 `worker` 6 处：全部中性化（无迁移）

### 4.1 `executor.go:335`（PROD，1 处）

```diff
-// 刻意**不搬** `applied.Warnings`：告警只挂在**成功**结果上（StarRocks FE 的静态参数），
+// 刻意**不搬** `applied.Warnings`：告警只挂在**成功**结果上（如静态参数被拒时的告警），
 // 而本函数只在失败分支被调用 ⇒ 那样搬进来的永远是空切片，是个「两端皆死」的字段。
```

**论证检查**：主体是「告警只挂成功结果 ⇒ 本函数只在失败分支被调用 ⇒ 搬进来永远为空」。
产品名只是**举例**，删掉后论证完整、无数值丢失。**无生产逻辑改动。**

### 4.2 `adapter_identity_test.go` 5 处（TEST）

现状（`:337-340`）：

```go
AdapterID: "starrocks-adapter", Version: "1.0", SDKVersion: "1.0",
Type: adapter.AdapterTypeDomain, Language: "starrocks",
SupportedLanguages: []string{"starrocks"},
```

**该测试测的是「`Type=domain` 的适配器不会被算成语言类适配器」** —— 用哪家产品名都一样。
⇒ 换成 `AdapterID: "domain-adapter"`、`Language: "domain-x"`、`SupportedLanguages: []string{"domain-x"}`，
断言（`Type == AdapterTypeDomain` 不进语言列表）不变。

**注意**：`:322` / `:350` 的注释同样含产品名，一并改，并保持「支持 X 领域能力 ≠ 支持 X 语言」这个论证结构。

---

## §5 依赖边 4 → 0

### 5.1 P1f 的两条（`worker → bootstrap` / `worker → goadapter`）

造边文件：`executor_test.go`、`adapter_identity_test.go`（均在 `internal/worker`）。

**处置**：整文件迁 `tests/workerwiring`（与 P1c/P1d 先例同型）。
判据：它们测的是 worker 与**真实 adapter**的接线，不是 worker 内部单元逻辑。

### 5.2 P1e-B 的 8 个文件（`agent → jsadapter/rustadapter`）—— **✅ 已批准：B4′**

> **决策：走 B4′（迁移 + 导出），不用 fake。**
> **理由不是成本，是 fake 会产生一个「无信号的失效面」** —— 它把「改一个方法签名」换成「维护一个近似实现」，
> 后者会随时间分叉，**且分叉时不报错**。而「错了但不报」正是本批的核心病族
> （块注释假绿 / `grep` 返 0 / `-c|wc -l` / `26` 冒充 23）。
> **fake 会再开一个同族新洞，而且是在测试层 —— 比前三次更难发现。**

**决定性证据**（不是「可能有问题」，是**已付过三次代价**）：`dependency_gate_test.go:29-35`
「内嵌接口会把所有可选能力收窄掉…（同一坑在本项目已出现三次：回滚 fixture、replay 夹具、这里）」。

#### 5.2.0 ★ B4′ 的三条约束（team-lead 批准时附加，必须遵守）

| # | 约束 | 判据 |
|---|---|---|
| **①** | **只能导出，不许顺手改语义** —— `RunSourceOptimization` 必须是 `runSourceOptimization` 的**等价改名 + 出参结构化**，不许顺带调整逻辑、不许改 `Run` 行为 | `Run` 现有用例全过且**事件序列不变** |
| **②** | **`skipSink` 变参删除须全仓核实**（见下，附命令与结果） | 见 §5.2.0.1 |
| **③** | **导出必须有非测试消费点** —— `Run` 是第一个消费点 ⇒ 这是「本来就应该导出」，**不是「为测试开洞」** | 规格须这么写，否则后人会把它当测试需要而关掉 |

**§5.2.0.1 `skipSink` 全仓核实（约束 ② 的实证）**

```
$ grep -rn "skipSink" --include=*.go .
internal/agent/agent.go:1397   （定义，第 10 个变参）
internal/agent/agent.go:1414   （内部使用）
internal/agent/agent.go:1417   （内部使用）

$ grep -rn "runSourceOptimization(" --include=*.go . | wc -l
13                              （全仓 13 个调用点）

$ grep -rn "runSourceOptimization(" --include=*.go . | grep -c "skips"
1                               （只有 1 个调用点传该变参 = agent.go:795）
```

⇒ **13 个调用点中仅 1 个传 `skipSink`** ⇒ 删除变参只需改 `agent.go:795` 一处。
**这正是「新机制上线后旧调用点没迁完」的历史坑，故必须给命令与结果，不写「已核实」四个字。**

**障碍**：`runSourceOptimization` 未导出（`agent.go:1397`），包外不可达。

#### 5.2.1 候选方案一：B4′（导出 + 消费出参）—— 可行性已证，但会改生产 API

**可行性证据**（决定性）：

```go
// agent.go:469 / :474   跨轮累加，不是局部变量
var evals []*optimizer.EvaluatedCandidate
var skips []optimizer.SkipRecord
// agent.go:795          通过指针传入
if err := r.runSourceOptimization(..., &evals, mode, &skips); err != nil {
// agent.go:525          evals 驱动预算门
for round := ...; len(evals) < goal.MaxExperiments; round++ {
```

⇒ **`Run` 确实消费这两个出参** ⇒ 导出后**不是「只为测试导出」**。

**做法**：`runSourceOptimization(...)` → `RunSourceOptimization(...) (*SourceOptimizationOutcome, error)`，
`Outcome` 携带 `Evals` / `Skips`；`Run` 内改为 `out, err := ...` 再 append；删 `skipSink` 变参（全仓仅 `:795` 传）。

**代价**：改的是 `internal/agent/agent.go` 的**公开方法签名** ⇒ 本批 diff 会混入两类变更（去产品化 + 重构 Runner API），
**违反「一个 PR 一类事」**。

#### 5.2.2 候选方案二：fake 就地替换 —— **评估结论：可行，但不「省」**

**team-lead 的判断依据**（成立）：8 个文件里只有 2 个直接调 `runSourceOptimization`，
且它们测的是 **Runner 逻辑**（配置隔离 / 门禁），不是 jsadapter 行为。

**但 fake 有一个本仓已记录三次的坑**，就在这个文件里：

```
dependency_gate_test.go:29-35
// ★ 内嵌**具体类型** *jsadapter.Adapter 而不是 adapter.Adapter 接口：
// 内嵌接口会把所有可选能力（SourceOptimizationAdapter 等）一起收窄掉，
// 于是 runSourceOptimization 直接返回「adapter 不支持源码优化」——
// 测试就测不到门禁了。内嵌具体类型会把方法集完整提升，只覆盖我们要改的两个方法。
// （同一坑在本项目已出现三次：回滚 fixture、replay 夹具、这里。）
```

⇒ **本地 fake 不能靠内嵌接口拿方法集**（会收窄可选能力），必须**显式实现**
`SourceOptimizationAdapter`（`sdk.go:67`）**以及 `runSourceOptimization` 触达的其余可选接口**。
而 `config_isolation_test.go` 还断言 `len(evals)==1` + 事件「压测口径校验通过」⇒ 需要 fake 产出**能被真实评估的源码候选**。

**⇒ 结论（唯一）**：fake **技术上可行**，但它不是「换个 import」，而是**重实现 `runSourceOptimization` 所需的适配器表面**。
代价与风险都高于「迁文件 + 导出」：
- 代码量：fake 要覆盖的可选接口数量 ≈ 真实 adapter 表面
- 风险：fake 与真实 adapter 行为分叉 ⇒ **测试通过但生产不同**（本仓已因这类分叉吃过三次教训）

**⇒ 我的建议：这 2 个文件走迁移 + B4′，不走 fake。**
**理由不是「B4′ 更好」，是 fake 的省是表面的** —— 它把「改一个方法签名」换成「维护一个近似实现」，
而后者会随时间分叉、且分叉时没有信号（正合本轮登记的「假绿」族）。

**⇒ 但这是 team-lead 的决定权。** 若选 fake，须在规格里补：fake 必须显式实现哪些可选接口、如何防分叉。

#### 5.2.3 8 个文件整文件迁 `tests/agentwiring`（不是 fake 替换）

| 文件 | 依据 |
|---|---|
| `concurrency_docker_test.go` / `rollback_docker_test.go` / `source_optimization_docker_test.go` | 真机集成（docker + 真实 adapter），与 P1d 迁 serve 同型 |
| `worktree_test.go` | **team-lead 已核**：`rustadapter.Build(&wtCtx)` 真机建 Rust 项目并检查产物 ⇒ **fake 会毁掉测试意义，必须迁** |
| `config_isolation_test.go` / `dependency_gate_test.go` | 测 Runner 逻辑；是否可 fake 见 §5.2.2（建议仍迁） |
| `reason_surface_test.go` / `worktree_source_test.go` | import 真实 adapter 做接线断言 |

**为什么整体不用 fake**：fake 会让「真实 adapter 能否被 `Runner` 正确驱动」这条断言消失 ——
而那正是这些文件的价值（`dependency_gate_test.go:31` 明写它测的是「adapter 不支持源码优化」这条真实分支）。

**迁移后可达性**：仅 **2 个**文件直接调 `RunSourceOptimization`（`config_isolation_test.go:129`、`dependency_gate_test.go:82`）；
其余 6 个用 `r.Run(...)` 或构造 `Runner` 即可。
**`source_significance_wiring_test.go:74` 也调它，但不在 8 个造边文件内**（不 import jsadapter/rustadapter）⇒ **留包内，无需迁**
（但若 B4′ 改了签名，**它也要跟着改**）。

---

## §6 验收判据

> **本批不是纯注释**（有 `domain.go` 迁移 + 1 行生产注释 + 导出改造）⇒
> **判据 a 不能写成「非注释 diff = 0」**。以下为替代组合。

### 6.1 判据 a′：非注释 diff 必须**逐行映射到白名单**

```
非注释 diff 的每一行 ∈ {
  ① 迁移清单内的文件（§2.1 白名单：路径 + 纯移动证明）
  ② executor.go:335 那一行注释
  ③ agent.go 的 B4′ 导出改造（§5.2 第 1–3 步，逐处列出）
}
```

**任一行落在白名单外 ⇒ a′ 不通过。** 白名单必须写在 PR 描述里，逐条对应。
**理由**：原来的 a（=0）能成立是因为「本批只改注释」；本批不成立，所以把「0」换成「全量可枚举」。

### 6.2 判据 b：守卫两段式（先 FAIL 核对身份，再重生基线）

1. **改完、不动基线**跑守卫 ⇒ 期望 **FAIL**，`removed` **恰好 31 条**，身份与 §0.1 的四个文件逐一对上；
2. `RSI_COREHYGIENE_UPDATE=1 go test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly`（只减不增）；
3. 复跑 ⇒ **PASS，基线 0 / 当前 0 / 边 0 / 0**。

#### 6.2.1 ★ 期望的 `removed` 身份集（team-lead 要求算准）

**关键事实：`fingerprint` 含 `Path`，不含行号。**（`scan.go:567-571`）

```go
fmt.Fprintf(h, "corehygiene/v1\n%s\n%s\n%s\n%s\n%s\n%s",
    in.Path, in.Class, in.Token, in.AnchorKind, in.Anchor, in.NormText)
// 唯一不包含的自由度就是**行号**
```

⇒ **凡路径变了、或 NormText 变了，指纹就变** ⇒ 旧指纹进 `removed`，新位置不产生违规 ⇒ 进 `added` 的应为 **0**。

| 来源 | 条数 | 路径/文本变化 | 期望 |
|---|---:|---|---|
| `knowledge/domain/domain.go` | 15 | **路径变**（→ `internal/adapter/starrocks\|pulsar/knowledge*.go`，且**移出 Core 扫描范围**） | removed 15 / added 0 |
| `knowledge/domain/domain_test.go` | 10 | **路径变**（随迁，移出 Core） | removed 10 / added 0 |
| `worker/executor.go:335` | 1 | **NormText 变**（中性化后不再含产品词，路径不变） | removed 1 / added 0 |
| `worker/adapter_identity_test.go` | 5 | **路径变 + NormText 变**（中性化 + 迁 `tests/workerwiring`） | removed 5 / added 0 |
| **合计** | **31** | | **removed 31 / added 0** |

**★★ `added` 必须为 0。若出现 `added`，只有两种成因**：

1. 目标目录**仍在 Core 扫描范围**（本批两个目标 `internal/adapter/<product>/` 与 `tests/*wiring`
   **都不在** —— 见下 `checkedPackages` 的 10 个目录）；
2. **做了中性化的条目没改干净**（Title 改了但 Description 里还有）——
   **只适用于 `adapter_identity_test.go` 与 `executor.go`；`domain.go` 不中性化，它带产品名是预期的。**

**⇒ 判据：迁移后在新位置 `grep -c` 那 15 条必须为 0。**

**★ 「迁移」与「中性化」是两个独立的处置，不是一个动作。** 由 §1 的「产品名扮演什么」决定：

| 文件 | 迁出 Core | 中性化 | 理由 |
|---|---|---|---|
| `domain.go` + `domain_test.go`（25） | ✅ 必须 | ❌ **不要** | 产品名是**语义主体**（知识本身）；目标目录 `internal/adapter/<product>/` **不在扫描范围** |
| `worker/adapter_identity_test.go`（5） | ✅ 必须 | ✅ 要 | 产品名是**任意标签**（夹具），与知识无关 |
| `worker/executor.go:335`（1） | ❌ 不迁 | ✅ 要 | 原地改，产品名只是举例 |

⇒ **「迁了就要中性化」是错的** —— 迁移的目的是「让 Core 不再持有产品知识」，**不是「让产品名消失」**。
**把知识迁到产品目录后保留产品名，才是「放对位置」的含义。**

> ⚠️ **若按「先中性化再迁」施工，会抽空本批最大的价值**：
> 7 条知识的产品名全换掉 → 得到「某系统 Compaction 并发降低可降低 **BE** CPU 峰值」→
> 而这句除了 StarRocks 没有指称对象（§1.2 已论证）⇒ **迁移本要保住的「内容是真的」被自己毁掉**。

**★★ 迁移目标必须**不在下列 10 个 Core 目录之内**（QA 核出，我复核）**

```bash
$ sed -n '/^var checkedPackages/,/^}/p' internal/governance/corehygiene/naming.go
internal/controlplane / optimizer / benchmark / model / agent / worker
internal/knowledge / meta / global / codingagent       ← 10 个，无 internal/adapter，无 tests
```

| 迁移目标 | 结果 |
|---|---|
| `internal/knowledge/knowledgebase/` | ❌ **仍是 Core**（`internal/knowledge` 递归口径）⇒ 25 条原地不动 |
| `internal/adapter/<product>/` | ✅ 出 Core |
| `tests/knowledgewiring/` | ✅ 出 Core |

> **而且 `internal/adapter/<product>/` 保留产品名是「正解」，不是「遗留」** —— `naming.go:48-51` 原文：
> 「`checkedFlatDirs` 只扫**该目录顶层** `*.go`，不下钻子目录。为什么这样表达 adapter 的 Core 边界（而不是逐个列豁免目录）：
> **`internal/adapter/<product>/` 是领域 Adapter，本来该有产品名**；`internal/adapter/bootstrap/` 是 Composition Root」。
> ⇒ **要求「新位置也不许有产品名」是把正解判成违规**；而「先中性化再搬」等于迁一个空壳。

> **这个坑很隐蔽**：`domain` 现在就在 `internal/knowledge/` 里，「迁出 Core」的直觉是「挪到旁边」，
> **而旁边的上级目录本身就是 Core**（`deps.go` 注释原文：「Core 是「递归」的概念，
> 所以 `internal/knowledge/domain` 也是 Core」）。
> **违反此约束 ⇒ 违规不会减少，但文件已经搬走，返工成本大于开工前检查成本。**

⇒ **`added > 0` 时不得重生基线**，先定位。

> ⚠️ **`removed` 的期望集合必须按「文件 + 指纹」列全**，不能只写「31 条」。
> 施工前用 `corehygiene --by-file` 生成清单贴进 PR（注意：`--by-file` 的列序是 ident/comment/string，不是 C1/C2/C3）。

> **`removed` 列表是守卫自己算出来的身份，不是施工者自报** —— 它在这里同时充当**施工核对器**：
> 删错（删了别人的 / 删多了）或改超范围，身份就对不上。

### 6.3 判据 c：事实保真（本批重点 = **注释被搬动后是否仍指向同一个事实**）

本批有大量注释**换位置**，这是与 P1e-A 不同的风险：P1e-A 是「原地改」，本批是「搬走」。

**每条被搬动的注释必须回答两句**：

1. 它陈述的是什么事实（指向哪个代码行为 / 架构约束）？
2. 搬走后，这个事实的**指称对象还在不在原处**？

**已知需逐条核的注释**（`domain.go` 文件头 `:1` `:3` `:13` `:62`）：

| 原文 | 搬走后的问题 |
|---|---|
| `:3` 「领域知识来自 D07 §11（StarRocks 4.0.11 优化搜索案例）与 §12（Pulsar 优化搜索案例）」 | 迁出后 StarRocks 与 Pulsar 分属两个包，**这一句不能再留在同一个文件里** |
| `:13` / `:62` 函数级注释 | 随函数迁，但「D07 §11/§12」的引用在新位置是否还有意义？ |
| `executor.go:335` | 见 §4.1 |

**判据**：PR 里必须有「原位置 → 新位置 → 该注释陈述的事实 → 指称对象是否仍在」四列表。
**缺表 ⇒ c 未通过。**

### 6.4 迁移判据（本批新增，P1e 没有）

```
git diff --find-renames --stat <base>..<head>
```

- 迁移文件必须被识别为 rename（相似度 100% 或内容逐字节相同），**不是「删一个 + 加一个」**；
- 条目内容（ID / Title / Description）**逐字节不变**；
- 若某条目内容被顺手改写 ⇒ 迁移判据不通过（那是内容变更，需单独说明理由）。

### 6.5 范围判据

- **base 用 `ea714e7`**（本批施工基线），不是 merge commit 的 parent（`AGENTS.md` 7i）。
- 范围 = `ea714e7..<本批 head>`，期望文件集合 = §2.1 迁移清单 + `worker` 2 文件 + `agent.go`（B4′）+ `tests/workerwiring` + `tests/agentwiring` + 基线 JSON。

### 6.6 证据口径（7m + 本批新增）

- **数字带 base**：`31 @ea714e7`，不写裸数字。
- **命令原文必须含 flag**：`-i` / `-o` / `-c` 属「命令原文」不属「模式原文」。
  实测同一模式同一 base，只差 `-i`：行 23 → 30、次 43 → 52（`starrocks|pulsar` @291762e 单文件）。
  ⇒ **带 base 而漏 flag，仍然复现不出来。**
- **证据须注明来源**：来自封装函数 / 临时手写管道。**手写的标 `adhoc`。**
  （本批实证：QA 一边读「要机械化」一边写了 `grep -cE | wc -l`，得 `行=1`。）

  **★ `adhoc` 的边界（QA 补正，比「一律不得引用」更准）**：

  | 阶段 | 允许？ | 说明 |
  |---|---|---|
  | **探索 / 发现** | ✅ **必要** | 本批 `-i` 导致 23/43 vs 30/52 这个发现，**最初就是随手写的管道** —— 它当时还不知道自己是不是证据 |
  | **作为结论引用** | ❌ **禁止** | 未复现的数字不得流出去 |

  ⇒ **措辞**：**`adhoc` 可用于发现，不可用于结论；把它写成证据时必须先改成封装形式重跑一次。**
  这样既不禁试，也不让未复现的数字进入交付物。

- **★ 关键判据的结果必须落一份机器可读产物（QA 提出，我采纳）**

  守卫把结果写进 `core-hygiene-baseline.json`（而非只打 stdout），使「结论」与「执行」分离 ——
  于是**没有 toolchain 的人也能离线复核**：记录值、`core_dir_digest` 口径、`files_scanned` 规模、字段间算术一致性（本批 90−59=31 对得上）。

  **判据设计原则**：凡关键判据，结果落 JSON，不只打 stdout。
  **理由不是「方便 QA」**，而是**它让结论可以被离线、事后、无工具链的人复核** —— 对 `#23`（无可用自动门禁）同样适用。

---

## §7 施工顺序（建议）

| 步 | 动作 | 判据 |
|---:|---|---|
| 1 | 核调用方：`grep -rn "StarRocksKnowledge\|PulsarKnowledge"` | §3.2，输出须为空或全在白名单 |
| 2 | 迁 `domain.go` + `domain_test.go` → `adapter/{starrocks,pulsar}/knowledge/` | §6.4 纯移动 |
| 3 | 改调用方（若有） | 不得内联字面量 |
| 4 | `worker` 6 处中性化（`executor.go:335` + `adapter_identity_test.go`） | §4 |
| 5 | `worker` 两个测试文件迁 `tests/workerwiring` | 边 4 → 2 |
| 6 | B4′ 导出改造 + 8 文件迁 `tests/agentwiring` | 边 2 → 0 |
| 7 | 守卫第一段：FAIL + `removed` 31 条身份核对 | §6.2 |
| 8 | 重生基线（只减不增） | §6.2 |
| 9 | 守卫第二段：PASS 0/0/0/0 | §6.2 |
| 10 | 出 c 对照表（四列）+ a′ 白名单 | §6.3 / §6.1 |

---

## §8 未决与风险

| # | 项 | 状态 |
|---|---|---|
| **0** | **`internal/knowledge/domain` 无生产调用方 ⇒ 迁（B）还是删（A）** | **★ 需 team-lead 拍板** —— 见 §2.0。选 A 则 §2.1 迁移清单作废 |
| 1 | `internal/knowledge` 包迁空后**留不留**（退化为接口 or 整个删除） | **需 team-lead 定** —— 若留，必须保证它是「无产品知识的抽象层」，否则 P1f 后又会沉淀 |
| 2 | B4′ 是**生产改动**（导出 + 签名变更） | 超出「纯注释/纯迁移」范围，**需显式批准**（P1e §9 已标记同类事项） |
| 3 | `source_significance_wiring_test.go:74` 调用 `RunSourceOptimization` | 留包内，但**签名变了**（变参删除 + 返回 Outcome），该文件也要改 |
| 4 | `#230` 已确立「任意标签 ⇒ 中性化」，本规格引用为先例 | 若 `#230` 的改法后续被推翻，§1 判据需重审 |
