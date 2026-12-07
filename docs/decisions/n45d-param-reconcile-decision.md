# N45-d 决策：Adapter 参数声明 ↔ 真实参数集的**对账能力**

> 决议项：N45-d（`docs/development/phase-4-backlog.md:175`）——「`SNAPSHOT_KEY_MISSING` 到底怪候选拼错、
> 声明漏写、还是集群不支持，仓库里没有信息可判」。
>
> 本文只回答一件事：**「这个参数为什么没生效」这件事，平台能不能给出有证据的归因。**
> 判定（是否拒绝、是否应用、是否回滚）本文件一律**不改**，只改**归因**。

---

## 0. 先给结论

| 问题 | 唯一结论 |
|---|---|
| **Q1 对什么账** | **只对「候选要改的键」↔「当场观测到的真实可改集」。** 三组里只做 (c)；(b) 是伪命题（领域 Adapter 的声明**就是**执行期读数，补静态声明只会造第二个漂移源）；(a) **不做成三份清单比对**，因为「注入映射」在 8 个 Adapter 里有 4 种形态、7 个根本不是一份可断言的表（见 §3.2），改成**注入自报**——证据由注入那一刻的代码给出，不新增任何手工清单 |
| **Q2 在哪对** | **两处，都在「apply 现场」，都用「这一秒已经在做的那件事」的产物**：领域 Adapter 用**本次 apply 已经在执行的快照读**（保留读数全貌）；语言 Adapter 用**注入路径自己的键枚举**。**不在注册期、不在 `DiscoverParameters`、不只放测试里** |
| **Q3 G3/G4 能否降级** | **G4 降级为可判**（两态：键不存在 / 读数看不出「在不在」；第三种「存在但不可动态变更」经**真机实测证伪**，见 §1.3），因为判据所需的全部信息**在 apply 那一刻已经在内存里**，只是被 `Snapshot()` 丢掉了（`fe_console.go:56-61`）。**G3 不降级，改归档理由**：它的对象不是候选（候选键必来自搜索空间，`search.go:28-31`/`66-73`），而是**程序配置**；且「声明了却不注入」这一格今天**完全不可见**，需要注入自报才能看见 |
| **Q4 明确不做** | ① 不合并语言 Adapter 的三份清单；② 不给领域 Adapter 补静态声明；③ 不在注册期/发现期做对账；④ 不为诊断新增任何集群读（含 pulsar 的 `/configuration/runtime`）；⑤ 对账**只改归因、不改放行**；⑥ 不动 `agent.normalizeConfig` 的裁剪行为（转 N45-f）；⑦ 不从集群侧「推断」Min/Max（转 N45-g，见 §8） |

**一句话**：N45-d **该做**，但它不是「再补一份声明」，而是**把已经被读到、却被丢掉的证据保留下来并结构化**。凡是需要新增一次外部读、或新增一份手工清单的方案，一律不做。

---

## 1. 我核实的代码事实（与既定认知不同的一处，先说清）

### 1.1 事实核对

| # | 事实 | 证据 |
|---|---|---|
| 1 | 语言 Adapter 的校验白名单 = `ParameterSchemas` + `LoadDimensions` + `Reserved`，**没有第四来源** | `param_validation.go:90-129`；`goadapter/parameters.go:56-60` |
| 2 | 语言 Adapter 的 `DiscoverParameters` 返回的就是 `manifest.ParameterSchemas` —— **搜索空间与白名单同源** | `goadapter/goadapter.go:107-112` |
| 3 | 因此「候选键不在白名单里」在**搜索路径上结构不可能**：候选键由 `space.Parameters` 逐项生成 | `search.go:28-31`（random）、`66-73`（grid）、`engine.go:578`、`agent.go:368` |
| 4 | agent 路径在 apply **之前**就把未知键**静默丢弃**、把越界值**静默钳制** | `agent.go:1813-1828`（`normalizeConfig`，`if !ok { continue }`）、`1830-1853`（`coerceParam` 的 clamp / 枚举兜底）、调用点 `agent.go:575` |
| 5 | ⇒ **N46 的白名单在 agent 路径上永远看不到「拼错的键」和「越界值」**。N46 修掉的静默丢弃没有消失，上移了一层 | 上两行合起来 |
| 6 | 领域 Adapter 无 `ParameterSchemas`（starrocks/pulsar 内 0 命中），也无 `ParamValidator`（全库 `NewParamValidator` 只在 8 个语言包） | `grep -rn NewParamValidator internal/` |
| 7 | `admin show frontend config` **本来就返回 IsMutable**，且被一个 SQL 一次读完 | `starrocks.go:497-530`（`:521-523` 解析 IsMutable） |
| 8 | 但 `feConsole.Snapshot()` 把它压成 `map[string]string`，**IsMutable 在这一步被丢掉** | `fe_console.go:49-63`（`:56-61`） |
| 9 | BE 的 `/varz` 是**全量**配置表（含空值项，N44 已修） | `component.go:261-274`、`component.go:279-286` |
| 10 | Pulsar 的快照读数 `/configuration/values` 是**可动态变更集**，不是全量表；且注释明令**不许**换读数 | `pulsar.go:114-118`、`component.go:285-293` |
| 11 | 领域 Adapter 在 apply 时**已经持有**发现结果的作用域缓存 | `starrocks.go:31`（`paramScopes`）、`:193-196`（填充）、`:200-210`（`paramScope`，未知默认 `fe`） |
| 12 | starrocks 的 BE 发现失败被**吞掉**（`if beParams, err := ...; err == nil`），于是「BE 参数集未被观测」这个事实**没有任何记录** | `starrocks.go:176-189` |

### 1.2 ★ 与本次任务说明中「事实③」不同的地方（必须更正）

任务说明写「`optimizer/program.go:32` 只拿了名字，没拿 schema」。**代码不是这样**：

```go
// program.go:13
Parameters []adapter.ParameterSchema `json:"parameters"`   // ← 是 Schema，不是名字
// program.go:32-34
if r, err := a.DiscoverParameters(ctx); err == nil && r.Status == adapter.StatusSuccess {
	info.Parameters = r.Parameters
}
```

`Type` / `Default` / `Mutability` / `Scope` 全都透传了（领域 Adapter 的 `DiscoverParameters` 也确实填了它们：`starrocks.go:164-173`、`pulsar.go:126-133`）。**真正缺的是 `Minimum` / `Maximum`，而这不是接线丢失，是数据源里根本没有** —— FE 的配置表只有 `Key/Value/IsMutable` 三列（`starrocks.go:515-524`），`/varz` 只有 `key=value`，pulsar 的 values 只有 `key→value`。

后果不是「少了信息」，而是一个**同族的静默假结论**：

```
领域参数无边界 ⇒ BuildSpace 把 Min/Max 填成 0（space.go:74-75，toFloat(nil)==0）
                ⇒ 规则采样器 span<=0 时返回 p.Min（search.go:40-44）
                ⇒ 网格/随机候选把 compaction_threads 写成 0
                ⇒ 测量真实发生、结论真实产出，但测的是一个荒谬配置
```

**这不在 N45-d 范围内**（它不是「对账」问题，而是「无边界参数不该进规则搜索空间」），登记为 **N45-g**，见 §8。

---

### 1.3 ★★ 真机实测推翻了 `IsMutable` 的语义（本机 starrocks 容器，已恢复现场）

设计初稿把 `IsMutable=false` 读成「能力约束 ⇒ 这个参数改不动 ⇒ `PARAM_NOT_CHANGEABLE`」。**真机否掉了这个假设。**

选一个 `IsMutable=false` 的静态参数 `audit_log_json_format` 实测：

```
初始：  audit_log_json_format = false   IsMutable=false
执行：  admin set frontend config ("audit_log_json_format" = "true")
结果：  **没有任何报错**
之后：  audit_log_json_format = true    IsMutable=**true**      ← 连可变性都被改了
恢复：  admin set ... = "false"
之后：  audit_log_json_format = false   IsMutable=**true**      ← 取值恢复了，可变性没恢复
```

三条结论，都要写进实现：

1. **`admin set` 对任何参数都会成功**，并把静态参数**提升为动态**（`IsMutable` false→true）。所以「存在但不可动态变更」这一格在 FE 上**不成立**。
2. **`IsMutable` 是「当前状态」，不是「能力约束」** —— 因为 `admin set` 正是把它变成 true 的那个操作。用它判「能不能改」= 把状态当能力。
3. ★ **`IsMutable` 的翻转是 rollback 恢复不了的**：取值写回原值后，`IsMutable` 仍是 true。**我们的一次实验永久改变了集群的动态能力状态，而 `VerifyRolledBack` 只比取值，看不见这个漂移**（N41 同族：核验对的是取值，不是环境全貌）。

⇒ 由此得到 `IsMutable` **唯一合法的用途**：识别「本次变更命中了一个实验前是静态的参数」，据此产出两条人读告警（**不是 SkipCause，不拒绝、不放过**）：

- 取值可能未在运行时生效：静态参数通常要重启才生效，而配置表里已经是新值 ⇒ **若该候选指标等于基线，不能据此判定「这个参数没用」**；
- 副作用不可回滚：`IsMutable` 由 false 变 true 之后，rollback 只恢复取值，恢复不了这个状态。

**这不改变任何放行语义**（真机证明 set 会成功、值会变），只把「这个候选的测量结果能不能当证据用」如实标出来。

---

## 2. Q1：对什么账

### 2.1 结论

**对 (c)：候选要改的键 ↔ 当场观测到的真实可改集。** 只有 (c) 同时满足三个条件：有真实信息、不新增外部读、结论可跨环境一致。

### 2.2 为什么 (b) 是伪命题，不做

领域 Adapter 的「声明」若补成静态清单，它就**必然**与「集群此刻支持什么」漂移（集群版本、`fe.conf` 内容、BE 是否可达都在变），而漂移的方向是最坏的那个：

```
静态声明漏了一个集群真实支持的参数
  ⇒ ParamValidator 拒绝一个**合法**候选
  ⇒ 而这个拒绝现在会被归成「候选错」（BlamesCandidate=true）
  ⇒ 好候选被永久淘汰，且报告上看起来理直气壮
```

这正是 N46 病（`param_validation.go:240-243` 的 G3 注释已经写明这个方向）。**领域 Adapter 的声明形态只能是执行期读数**，这不是妥协。

### 2.3 为什么 (a) 不做成「三份清单比对」——这是本次最关键的判断

任务说明给出的层间约束（① ⊆ ②）在**语义上完全正确**，但**在当前代码里无法静态断言**：所谓「② 注入映射」并不是一份表。

| Adapter | 「②」的真实形态 | 证据 |
|---|---|---|
| go | 一张 inline 字面量表（唯一一处） | `goadapter.go:288-292` |
| cpp / java / py / php | 直接拼 CLI flag，`ctx.Configuration[paramSize]` 就地读 | `cppadapter.go:413`、`javaadapter.go:401`、`pyadapter/adapter.go:193-197` |
| js | 启动时构造 env 列表 | `jsadapter/run.go:363-371` |
| rust | 改写 `Cargo.toml`，逐键 `cfg[name]` 读 | `rustadapter/parameters.go:86/98/113` |
| csharp | 改写 `runtimeconfig.json` + env | `csharpadapter/parameters.go:263-289` |

⇒ 想「比对」就必须先**造**出一份「本 Adapter 会注入哪些键」的清单。**那就是第四份手工维护清单**，它与前三份同样会漂移 —— 而「声明说会注入、代码其实不注入」恰恰是最危险的方向（给人虚假的安心）。用一份新声明去校验旧声明，等于请贼看门。

**替代方案（本决策采纳）**：把证据改成**行为自报** —— 「这次 apply 我实际会注入哪些键」由**注入路径那段代码自己枚举**，与注入共用同一份代码（go 的 `envOf` 表、js 的 env 构造、rust/csharp 的改键循环）。它不新增任何声明，因为它**就是**那一刻的事实。

### 2.4 顺带结论：G3 的对象被写错了

G3 的表述是「Adapter 的 `ParameterSchemas` 声明过窄，**误伤合法候选**」。按事实 3，候选键只可能来自搜索空间，而搜索空间就是 `ParameterSchemas` ⇒ **结构上不可能误伤候选**。真正会被误伤的是 **程序配置（`ContextConfig`）**：用户在程序配置页写了一个 Adapter 没声明的键。

这两件事的处置完全不同，所以 N45 的 G3 归档理由必须更正（见 §6.2）。

---

## 3. 机制

### 3.1 载体：一个 verdict，两处产生，一个消费方

新增 `internal/adapter/param_reconcile.go`，**唯一实现**（与 `param_validation.go`、`dependency_reconcile.go` 同位置）。它是**纯函数层**：不读时钟、不读环境、不发起任何 I/O。

```
ParamEvidence {
    Requested  []string            // 候选要改的键（字典序）
    Present    map[string]Presence // 真实集里的每键状态（只填读到的）
    Observed   bool                // ★ 本次证据是否足以判定
    Source     string              // 证据来自哪个读数（文案共用，不参与判定）
    ObservedScope bool             // 领域侧：作用域是否已知（FE/BE 两边的参数集都观测过）
}

Presence = ABSENT | PRESENT | MUTABLE | UNKNOWN
           （PRESENT_IMMUTABLE 经真机实测删除，见 §1.3）

ParamFinding { Key, Code, Detail }        // 每键一条
ParamReconcileReport { Observed bool, Findings []ParamFinding, Warnings []string }
```

**判据树（领域侧）** —— 顺序固定，不允许重排（`dependency_reconcile.go:23-40` 的教训：两个函数各自顺序固定，不要靠标志位互相覆盖）：

```
Observed == false                          ⇒ 不产生结论（沿用今天的行为，落 SNAPSHOT_KEY_MISSING）
Presence[key] ∈ {PRESENT, MUTABLE}         ⇒ 放行、不下结论
                                             （实验前 MUTABLE 不成立时附一条静态参数告警，§1.3）
Presence[key] == ABSENT && ObservedScope   ⇒ PARAM_KEY_NOT_FOUND
Presence[key] == ABSENT && !ObservedScope  ⇒ SNAPSHOT_KEY_MISSING（作用域未观测，不可判）
Presence[key] == ABSENT && Catalog==MUTABLE_SET_ONLY
                                           ⇒ PARAM_NOT_IN_CHANGEABLE_SET（pulsar）
Presence[key] == UNKNOWN                   ⇒ SNAPSHOT_KEY_MISSING
```

**判据树（语言侧，注入自报）**：

```
适配器未实现注入自报        ⇒ 不产生结论（与今天完全一致）
requested ⊄ injected        ⇒ PARAM_ACCEPTED_BUT_IGNORED（差集逐键一条）
requested ⊆ injected        ⇒ CONFIRMED（今天没有这条断言，所以这条是**净增的可见性**）
```

### 3.2 领域侧：把「已经读到的全貌」保留下来（不加一次读）

| Adapter | 证据（本次 apply 已在做的读数） | 判定力 | 依据 |
|---|---|---|---|
| StarRocks FE | `admin show frontend config` 的全量表 `Key/Value` | **两判**（存在 / 不存在）＋静态参数告警 | `starrocks.go:497-530`；**`IsMutable` 不再是判定依据**，见 §1.3 |
| StarRocks BE | `/varz` 的 Configurations 区块（全量） | **两判**（存在 / 不存在）；可变性无列 ⇒ 留给 POST 报错（那会真失败，不会静默） | `component.go:261-274` |
| Pulsar | `/configuration/values`（**只**是可变集） | **一判**（在/不在可动态变更集内）；**不能**判「拼错」 | `component.go:285-293` |

**实现方式（关键：不改签名、不破既有测试）**：给 `feConsole` **新增一个可选接口**，不动 `Snapshot()`：

```go
// fe_console.go 新增（Snapshot 签名一字不改）
type feParamCatalog interface {
    Catalog() (map[string]feParamEntry, error)   // Key → {Value, Mutable}
}
```

- 生产实现 `mysqlFEConsole` 实现它（它已经在跑那条 SQL，只需不再丢弃那一位）；**该位只用于出「静态参数」告警，不参与「能不能改」的判定**（§1.3）；
- **未实现 `Catalog()` 的注入缝（现有全部测试 fake）⇒ `Observed=false` ⇒ 走 `SNAPSHOT_KEY_MISSING`**（今天的码、今天的文案、今天的断言全部不变）；
- 一条编译期断言 `var _ feParamCatalog = mysqlFEConsole{}` 保证生产路径永远有全貌。

这条设计同时解决 Q2 与「防死路径」：**能力是否存在，由「读数是否带全貌」决定；读数不带全貌就如实退回不可判，绝不猜。**

`ObservedScope` 的来源（`starrocks.go`）：`DiscoverParameters` 时记录两个布尔（`feObserved` / `beObserved`，BE 发现失败那条被吞的错误正好在这里被记账，`starrocks.go:176-189`）。`paramScopes` 为空 ⇒ 作用域完全未知 ⇒ `ObservedScope=false`。

> ⚠️ 这条很要紧：`paramScope` 对未知键**默认判 fe**（`starrocks.go:200-210`）。所以「一个 BE 参数被路由到 FE」在今天无论如何都会产出 `SNAPSHOT_KEY_MISSING`。没有 `beObserved` 这个记账点就去判「键不存在」，**必然冤死候选**。

### 3.3 语言侧：注入自报（不加一份声明）

`Result` 新增一个**必填可辨**的字段（不是 `[]string` 裸列表 —— 空列表与「没报」必须可区分）：

```go
// result.go
// Injected 报告「本次 apply 之后，本适配器在运行路径上真正会消费哪些配置键」。
// Reported=false 表示适配器没有自报能力：调用方**不许**把它当成「一个都没注入」。
Injected InjectionReport `json:"injected,omitempty"`
type InjectionReport struct { Reported bool; Keys []string }
```

8 个语言 Adapter 的改动都是**同一件事**：把「注入时会读哪些键」抽成一个与注入共用同一份表/同一段代码的函数，例如 go：

```go
// goadapter.go：envOf 与 injectedKeys 共用同一个 paramEnvMapping（把 :288-292 的 inline 字面量提成包级 var）
func injectedKeys() []string  // mapping 的键 + cfgKeyCommand（commandOf 读取，:265-277）
```

`ApplyConfiguration` 返回时填 `Injected{Reported:true, Keys: injectedKeys()}`。**不许**把 `injectedKeys()` 写成另一份手写字面量 —— 守卫测试见 §7.2。

平台侧在 `ApplyConfiguration` 成功后断言 `requested ⊆ injected`；差集非空 ⇒ `PARAM_ACCEPTED_BUT_IGNORED`。这一格**今天完全不可见**：白名单说 OK、注入表里没有、程序用默认值跑、apply 报 SUCCESS（这正是 N46 的原始缺陷形态，只是发生在键级而不是拼写级）。

```mermaid
sequenceDiagram
    autonumber
    participant Runner as agent.Runner / optimizer.Engine
    participant Ad as goadapter.GoAdapter
    participant PV as adapter.ParamValidator
    participant IJ as 注入表与 injectedKeys
    participant SC as adapter.SkipCause

    Runner->>Ad: ApplyConfiguration(ctx, {workers:8, gc_threads:4})
    Note over Ad,PV: N46 白名单 = ParameterSchemas ∪ LoadDimensions ∪ Reserved
    Ad->>PV: NormalizeConfiguration(cfg)
    alt 键未声明
        PV-->>Ad: CANDIDATE_PARAM_REJECTED（今天的行为，不变）
        Ad-->>Runner: Result{FAILED, Cause:CANDIDATE_PARAM_REJECTED}
    else 键已声明（gc_threads 被加进了 ParameterSchemas）
        PV-->>Ad: nil
        Ad->>Ad: ApplyConfig(ctx, cfg)
        Ad->>IJ: injectedKeys()
        IJ-->>Ad: [workers, buffer_size, size, command]
        Note over Ad: requested={workers, gc_threads}<br/>injected=[workers, buffer_size, size, command]<br/>差集={gc_threads}
        Ad-->>Runner: Result{FAILED, Injected:{Reported:true, Keys:[...]},<br/>Cause:PARAM_ACCEPTED_BUT_IGNORED}
        SC-->>Runner: BlamesCandidate=false / NeedsDeclarationAudit=true<br/>⇒「Adapter 声明了它自己不会注入的键」
    end
    Note over IJ: injectedKeys() 与 envOf() 共用同一个包级 paramEnvMapping<br/>⇒ 不存在第二份可漂移的清单（守卫测试见 §9.1）
```

> 注意这个例子的层次：`workers` 会注入、`gc_threads` 声明了却没进映射。**今天的白名单放行、注入静默跳过、apply 报 SUCCESS** —— 这是 N46 缺陷的键级版本，而不是拼写级版本。拼写级的那一半（`"worker"`）根本到不了这里，它在 `agent.go:1820` 就被丢掉了（N45-f）。

---

## 4. Q2：在哪对 —— 以及为什么不是另外三个地方

| 候选位置 | 判定 | 理由 |
|---|---|---|
| **apply 现场（采纳）** | ✅ | 证据在这一秒已经在手里；**任何能跑 apply 的环境都能跑这套对账**，不存在「某些环境退化」 |
| 程序注册时 fail-fast | ❌ | 注册期没有集群真值，能做的只有静态检查；而静态检查依赖 §2.3 里那份不存在的清单。更糟的是**一条声明笔误会让整个控制面起不来**——把开发期缺陷升级成运行期事故 |
| 每次 `DiscoverParameters` 时 | ❌ | 领域 Adapter 的 `DiscoverParameters` 必须连集群（`starrocks.go:154` `connect()`、`pulsar.go:121` 走 Admin HTTP）⇒ **CI 里是死的**。这正是 N32 的入口形状 |
| 只在测试里 | ❌ | 已有护栏 `builtin_program_config_validation_test.go:20-68` 只覆盖**内置程序**的默认配置，覆盖不到「用户程序 + 候选键」这条活路径。测试只能当**驱动器**（§7.2），不能当唯一执行点 |

---

## 5. 与 `SkipCause` 的接线

### 5.1 码表（新增 3 个，收窄 1 个）

| 码 | 判据（唯一来源） | BlamesCandidate | Retriable | NeedsDeclarationAudit | 处置 |
|---|---|---|---|---|---|
| `PARAM_KEY_NOT_FOUND` 🆕 | `Presence==ABSENT && Observed && ObservedScope`（**全量表**里没有这个键） | **true** | false | false | 改候选（拼写/版本） |
| `PARAM_NOT_IN_CHANGEABLE_SET` 🆕 | `Catalog==MUTABLE_SET_ONLY && Presence==ABSENT`：键不在**可动态变更集**里（pulsar） | false | false | **true** | 核对「该参数是否只能改配置文件」；**不判拼写**（读数不是全量表） |
| `PARAM_ACCEPTED_BUT_IGNORED` 🆕 | `Injected.Reported && requested ⊄ injected` | false | false | **true** | 改 Adapter 注入实现（声明了不注入） |
| `SNAPSHOT_KEY_MISSING`（收窄） | `Observed==false`：读数不带全貌 / 作用域未观测 / 读数不清 | false | false | true | **不可判** —— 与今天完全一致 |

> **`PARAM_NOT_CHANGEABLE` 已删除**（初稿的第三个码）。理由有两层，第二层更要紧：
> ① 真机证明 FE 的「存在但不可动态变更」不存在（§1.3）⇒ 该支无生产者；
> ② 它按「实验前 `IsMutable=false`」来触发，而真机证明这种参数**改得动** ⇒ 它会把**合法候选静默拒掉**。这比死码更糟：死码不产生结论，它会生产错误结论。
> 保留下来的 `PARAM_NOT_IN_CHANGEABLE_SET` 只用于 pulsar 那种「读数本身只是可变集」的形状 —— 它陈述的是**观测事实**（不在这个集合里），不是推断的原因（不可变更）。

> **为什么是「收窄」而不是「替换」**：`skip_cause.go:85-87` 的原文就是「谁是错的在对账之前不可知，所以本类既不怪候选也不宣称可重试」。现在只是把「对账之前」这个词换成了可执行的条件 `Observed==false`。**语义没变，判定力增加了。**

### 5.2 三个判据方法的改动

```
Retriable():            新码一律 false（沿用 default 收紧，不改）
BlamesCandidate():      PARAM_KEY_NOT_FOUND 为唯一新增的 true
NeedsDeclarationAudit(): 加入 PARAM_NOT_IN_CHANGEABLE_SET / PARAM_ACCEPTED_BUT_IGNORED
```

`skip_cause.go:131-145` 的 `AllSkipCauses()` 必须同步加三项（那里已有完备性断言）。

### 5.3 报告层

`optimizer.AttachSkips`（`skip_report.go`）**不需要新字段**：新码自动进 `SkipCounts`，`SkipRecord.Reason` 里带逐键 Detail。`engine.go:630` 的 `ClassifyApplySkip` / `agent.go:612` 同理 —— 码由适配器放进 `Result`，分类器只取码（`skip_classify.go:46-57`），**不需要改动分类逻辑**。

这就是「一个事实一个码」的好处：新增判定力不需要动消费方。

---

## 6. Q3：G3/G4 是否降级

### 6.1 G4：**降级为可判**，不需要任何新增调用

`SNAPSHOT_KEY_MISSING` 的三义（候选拼错 / 声明漏 / 集群不支持）今天分不开，是因为**信息被丢在了半路**，不是因为信息不存在：

```
会不会是拼错？  ⇒ 需要「全量表」⇒ FE 有（starrocks.go:497-530）、BE 有（/varz）⇒ 可判「不存在」
是不是改不动？  ⇒ **不需要判**：真机证明 FE 的 admin set 对任何参数都成功（§1.3）
                ⇒ 「改不动」只剩 pulsar 的形状（读数只是可变集）⇒ 记「不在可变集内」，不判原因
```

⇒ 结论从设计初稿的「三态」修正为 **两态 + 一条告警**：

| 读数形状 | 能判什么 | 产出 |
|---|---|---|
| 全量表（FE / BE） | 存在 / 不存在 | 不存在 ⇒ `PARAM_KEY_NOT_FOUND`（**首次有依据怪候选**） |
| 全量表 + 静态标记（FE） | 额外：该参数实验前是静态的 | **告警**（不拒绝）：值可能未生效 + 状态不可回滚（§1.3） |
| 可变集（pulsar） | 在 / 不在集合内 | 不在 ⇒ `PARAM_NOT_IN_CHANGEABLE_SET`（不怪候选，不判拼写） |

这不是「某些环境退化」，因为：

- 「读数支持不支持」是**数据源的性质**（端点返回什么），不是**运行环境**的性质；
- 同一个 Adapter 在所有环境里读同一个端点，返回同样形状的数据 ⇒ 判定力**恒定**；
- 退化的那一格（pulsar 的 mutability）**在任何环境都退化**，且被显式标注为不可判 —— 不可能出现「这台机器能判、那台机器不能」。

### 6.2 G3：**不降级，改归档理由**（拆成两件事）

| 原 G3 表述 | 事实 | 处置 |
|---|---|---|
| 「声明过窄**误伤合法候选**」 | 结构不可能：候选键必来自 `space.Parameters`，而它就是声明（`search.go:28-31`、`goadapter.go:107-112`） | **归档理由更正**：对象是**程序配置**，不是候选 |
| 「声明过窄」真正的形态 | 「声明了会注入 ⇏ 真的注入」（`ParameterSchemas` 有、注入路径没有） | **N45-d 的注入自报解决**（`PARAM_ACCEPTED_BUT_IGNORED`） |
| 「候选被判断在更上游」 | `agent.go:1820` `if !ok { continue }`：未知键在 apply 之前就消失，**且不留任何记录** | **不属于对账**，登记 **N45-f**（见 §8） |

⇒ G3 在归档表里的表述要改成：**「候选在到达校验器之前被上游静默裁剪（`agent.go:1813-1853`），因此『参数写错』这一类失败在 agent 路径上根本没有码」**。这不是 N45-d 能修的，但 N45-d 的实施**证明了它存在**——这本身就是收益。

---

## 7. 明确不做（含理由）

| # | 不做 | 理由 |
|---|---|---|
| 1 | **不合并**语言 Adapter 的三份清单（`ParameterSchemas` / 注入映射 / `LoadDimensions`） | `size` 刻意只在 ③②不在 ①（`goadapter/parameters.go:17-21`）。合并要么让 `size` 进搜索空间 ⇒ 优化器靠「改问题规模」刷分（破坏 DEC-014 口径）；要么让 `size` 不可注入 ⇒ 负载维度失效。**合并的代价是把一个已被正确表达的语义砍掉** |
| 2 | **不给领域 Adapter 补静态声明** | 见 §2.2：必然漂移，且漂移方向是「拒绝合法候选」。领域 Adapter 的声明只能是执行期读数 |
| 3 | **不在注册期 / `DiscoverParameters` 期做对账** | 见 §4：一个是把开发期缺陷升级成启动事故，一个是 N32 形状的死路径 |
| 4 | **不为诊断新增任何集群读**（尤其 pulsar 的 `/configuration/runtime`，`pulsar.go:116` 提到的 530 项） | `component.go:288-290` 已明令「不换用其它读数来兜底：回滚目标与核验读回必须同一条通道」。多读一次 = 多一条失败路径 + 一个第二真相来源。宁可如实说「不在可变集内」 |
| 5 | **对账不改「要不要拒绝 / 要不要应用」** | 四个 verdict 对应的都是**今天就会失败**的路径，本项只改「怎么说、怪谁」。一旦用对账来放行，就出现「某些环境能跑」的分叉 —— 那正是禁止项 |
| 6 | **不动 `agent.normalizeConfig` 的裁剪行为** | 它的裁剪有正当理由（`agent.go:1817-1818`：890 参数的 StarRocks 全量下发会撞不可变参数）。改它是 N45-f，会改变**候选集合**，风险等级与「只改归因」不同，必须独立决策 |
| 7 | **不从集群侧「推断」Min/Max**（如按当前值猜上下界） | 猜出来的边界会直接变成搜索空间的采样域。错误边界 = 系统性探测错误区间，比没有边界更难发现。转 N45-g，方向是「无边界参数不进规则采样，只交给模型」 |
| 8 | **不用 `IsMutable` 判「能不能改」** | 真机实测：`IsMutable` 是**状态**不是**能力**，`admin set` 正是把它变成 true 的操作（§1.3）。用它判可改性 ⇒ 静默拒掉合法候选（比死码更糟）。它只用于产出静态参数告警 |
| 9 | **不做「三份清单必须相等」的检查** | 三层语义不同（①可调 / ②可注入 / ③负载），相等本身就错。层间约束改为**运行期注入自报**（§3.3），不是静态断言 |

---

## 8. 待登记项（本文发现，不在 N45-d 实现）

| 项 | 内容 | 为什么独立 |
|---|---|---|
| **N45-f** | `agent.normalizeConfig`（`agent.go:1813-1853`）对未知键**静默丢弃**、对越界值**静默钳制**，发生在 `ApplyConfiguration` **之前** ⇒ N46 的白名单在 agent 路径上永远不会拒绝任何键；被丢掉的键不留任何记录 | N46 的原始缺陷形态在 agent 层原样存活。修它会改变候选集合与提示词契约，需要独立决策（是否改为「拒绝 + 记码」而不是「裁剪」） |
| **N45-g**（✅ 已实施：PR #150） | 领域参数的 `Minimum/Maximum` 在数据源里不存在 ⇒ `BuildSpace` 填 0（`space.go:74-75`）⇒ 规则采样对 `integer` 参数一律返回 `p.Min`（`search.go:40-44`）⇒ 网格/随机兜底候选把参数写成 **0** | 与「静默假结论」同族（候选有名字、指标有数，但配置荒谬）。修法是「无边界参数不进规则采样」，属搜索空间语义变更。**连带确认**：平台不推断边界，所以「模型给出超范围的值」是设计上允许的行为，其结局由 `TARGET_REJECTED_VALUE` 承接（N45-g 下游，待合） |
| **N45-i** | 静态参数（实验前 `IsMutable=false`）被改后：① 取值是否在**运行时**生效无法从配置表证明；② `IsMutable` 被永久翻成 true，**rollback 恢复不了**，`VerifyRolledBack` 只比取值 ⇒ 看不见这个漂移 | 本轮只出告警（§1.3）。根治需要「运行时生效探针」或「重启后核验」，那是新的观测能力，与 N45-d「不新增外部读」的原则冲突，必须独立决策 |

---

## 9. 风险与回归

### 9.1 怎么保证这个校验不是死路径（四道防线）

1. **证据必须来自「本次操作已经在做的那个动作」**。`ParamEvidence` 只允许在两个地方被构造：① 领域 Adapter 的三个快照读函数（`prepareFESnapshot` / `ApplyBEConfig` / `prepareBrokerSnapshot`）；② 语言 Adapter 的 `ApplyConfiguration` 返回点。加一条**静态守卫测试**（扫 `param_reconcile.go` 之外的 `ParamEvidence{}` 字面量，白名单只有这 4 处）—— 形状照抄 `skip_classify.go:113-118` 的做法。
2. **未观测 ⇒ 不产生任何新结论**。`Observed=false` 走的就是今天那条路（`SNAPSHOT_KEY_MISSING` / 无语义变化）。所以「某些环境缺少证据」的后果是**回到今天**，不是「换一个结论」。
3. **每个 Adapter 一个 conformance 测试当驱动器**（这就是「没有驱动器」的解药）：语言侧断言「`ApplyConfiguration` 之后 `Injected.Reported==true` 且 `requested ⊆ injected`」；领域侧用现有注入缝（`feAPI`、`fetchBEConfigs`、`getJSON`）跑「两态 + 静态告警」。这些测试**不需要集群**，一定在 `go test ./...` 里。
4. **能力声明可编译期证明**：`var _ feParamCatalog = mysqlFEConsole{}`。生产实现掉队 = 编译不过，不会变成「悄悄退回不可判」。

### 9.2 会红的测试（预期内，逐条说明）

| 文件:行 | 今天断言 | 之后 | 为什么可以接受 |
|---|---|---|---|
| `starrocks/n42_snapshot_test.go:279-281` | BE 缺键 ⇒ `SNAPSHOT_KEY_MISSING` | `PARAM_KEY_NOT_FOUND` | `/varz` 是全量表（`component.go:261-274`），且该用例手动设了 `paramScopes["typo_be_key"]="be"`（`:257-259`）⇒ 作用域已知、全量表里没有 ⇒ 三判成立。**用例意图（点名缺键、不改集群、不留快照）一字不变** |
| `pulsar/n42_snapshot_test.go:288-289` | 缺键 ⇒ `SNAPSHOT_KEY_MISSING` | `PARAM_NOT_IN_CHANGEABLE_SET` | `/configuration/values` 只是可变集（`component.go:285-293`）⇒ 判不到「拼错」，只能判「不在可变集内」。**这是本决策主动选择不猜** |
| `starrocks/n42_snapshot_test.go:221-223` | FE 缺键 ⇒ `SNAPSHOT_KEY_MISSING` | **不变** | 测试 fake 不实现 `Catalog()` ⇒ `Observed=false` ⇒ 走原码。**这条是本设计「不破既有断言」的证据** |

其余全部不动：N46 的 8 个 Adapter 校验测试、`param_validation_cause_test.go`、`skip_cause_test.go`、`skip_report_test.go`、`skip_classify_test.go`、`controlplane/skip_visibility_test.go`、`builtin_program_config_validation_test.go` —— 均为**逐字通过**（新码是新增，不是替换）。

### 9.3 残余风险（如实列出）

| 风险 | 后果 | 缓解 |
|---|---|---|
| 某个 Adapter 的 `injectedKeys()` 与真实注入代码分叉 | 自报失真 ⇒ 假 CONFIRMED | 守卫测试：`injectedKeys()` 的结果必须由注入路径**同一份表/同一段代码**产生（go：包级 `paramEnvMapping` 被 `envOf` 与 `injectedKeys` 共用；其余包同理）；conformance 测试断言「声明过的每个键都出现在自报里」 |
| `beObserved` 记账被遗忘更新 | 作用域永远未知 ⇒ 永远不可判（保守，无假结论） | 这条的失败方向是**安全**的（退回不可判），可接受 |
| 新码让 `SkipCounts` 出现新键，前端/落库未适配 | 报表少一行 | `skip_report.go` 已按码动态生成（`SkipCounts map[string]int`），无需枚举变更 |

---

## 10. 实现任务分解（依赖序，5 个任务）

| ID | 任务 | 文件 | 依赖 | 优先级 |
|---|---|---|---|---|
| **T01** | **对账载体与判据**（纯函数层 + 3 个新码 + 3 个判据方法 + `Injected` 字段） | `internal/adapter/param_reconcile.go`(新)、`internal/adapter/param_reconcile_test.go`(新)、`internal/adapter/skip_cause.go`、`internal/adapter/result.go` | — | P0 |
| **T02** | **语言 Adapter 注入自报**（8 个包：注入表提为包级 var + `injectedKeys()` + 填 `Injected`）+ 每包 conformance 测试 | `goadapter/goadapter.go`、`goadapter/parameters.go`、`cppadapter/{cppadapter,parameters}.go`、`javaadapter/{javaadapter,parameters}.go`、`jsadapter/{run,parameters}.go`、`pyadapter/{adapter,parameters}.go`、`phpadapter/{run,parameters}.go`、`rustadapter/{parameters,build}.go`、`csharpadapter/{parameters,build}.go`、`internal/adapter/injection_conformance_test.go`(新) | T01 | P1 |
| **T03** | **StarRocks 读数全貌对账**（`feParamCatalog` + `Catalog()` 实现 + `feObserved/beObserved` 记账 + FE/BE 两处 verdict） | `starrocks/fe_console.go`、`starrocks/starrocks.go`、`starrocks/component.go`、`starrocks/n42_snapshot_test.go`、`starrocks/param_catalog_test.go`(新) | T01 | P0 |
| **T04** | **Pulsar 读数全貌对账**（可变集语义 + 一判 + 测试） | `pulsar/component.go`、`pulsar/pulsar.go`、`pulsar/n42_snapshot_test.go`、`pulsar/param_reconcile_test.go`(新) | T01 | P1 |
| **T05** | **报告与分类接线 + 全量回归**（`AttachSkips` 无需新字段，验证新码贯通到 DTO/落库/回放 + 两条执行体） | `optimizer/skip_report.go`、`optimizer/skip_classify.go`、`controlplane/skip_visibility_test.go`、`optimizer/skip_report_test.go` | T01–T04 | P0 |

**验收线**：同一条失败在「有全貌读数」与「无全貌读数」两种环境下，**只有归因不同，`是否应用` 完全一致**；且 `go test ./...` 全绿。

---

## 11. 一张图说明本决策的边界

```
候选键 ──┬─► 语言 Adapter ── 白名单(①∪③∪Reserved) ──[今天到此为止]──► 注入路径 ──► 程序
         │                                              ▲
         │                                   N45-d 在这两者之间加一条断言：
         │                                   requested ⊆ injected（注入自报）
         │                                   差集 ⇒ PARAM_ACCEPTED_BUT_IGNORED
         │
         └─► 领域 Adapter ── 快照读（已有）──[今天只取要改的键]──► 下发
                                    ▲
                         N45-d 保留读数全貌，逐键判两态（+ 一条告警）：
                         全量表里不存在 / 读数看不出 / 只是可变集里也没有
                         分别 ⇒ PARAM_KEY_NOT_FOUND / SNAPSHOT_KEY_MISSING / PARAM_NOT_IN_CHANGEABLE_SET
                         （实验前 IsMutable=false ⇒ 附告警：值可能未生效 + 状态不可回滚，见 §1.3）
```

配套图：
- 类图 `docs/decisions/n45d-param-reconcile-class.mermaid`
- 时序图 `docs/decisions/n45d-param-reconcile-sequence.mermaid`
