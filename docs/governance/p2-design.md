# P2 可实现规格：Manifest 声明层级天花板 + 三处门禁

> 状态：**待评审**（codex 因额度上限本轮未产出结论，见 §0.3；由架构师 + QA 对抗式复核替代，结论如实标注）
> 时间：2026-12-08　分支：`docs/p2-spec`　基线：`main` = `98921f5`
> 依据：`docs/architecture/platform-positioning.md` §5.1/§5.2/§5.3（:191-218）、§10.5（:434-444）、
> §10.6（:446-455）、§2.1（:69-90）；`docs/development/global-development-plan.md` P2 行（:191）、
> 阶段 P 机械验收第 5 条（:217）、阶段 P 交付物（:445-448）
> 体例照 `docs/governance/p7b-design.md`

---

## §0 元信息：数字口径与复现命令

### 0.1 本规格引用的每个数字都附完整命令

| # | 数字 | 命令（`-c`/`-i` 等 flag 已写全） |
|---|---|---|
| N1 | Core 递归扫描目录 **10** 个 | `awk '/^var checkedPackages/,/^}/' internal/governance/corehygiene/naming.go \| grep -c '"internal/'` |
| N2 | 内置 Adapter 实例 **10** 个 | `sed -n '/^func Instances/,/^}/p' internal/adapter/bootstrap/bootstrap.go \| grep -c "New("` |
| N3 | 内置程序字面量 **8** 条 | `grep -c '{ID: "' internal/controlplane/programs.go` |
| N4 | 其中 `SourceType: "source"` **4** 条 | `grep -c 'SourceType: "source"' internal/controlplane/programs.go` |
| N5 | `JobSpec` 字段 **15** 个 | `awk '/^type JobSpec struct/,/^}/' internal/worker/job.go \| grep -c "^	[A-Z]"` |
| N6 | `CapabilityLevel` 常量 **5** 个（L0–L4） | `sed -n '23,37p' internal/adapter/manifest.go \| grep -c "CapabilityLevel"` |
| N7 | `controlplane.SetupRouter` 端点 **10** 个 | `grep -c "api\.\(GET\|POST\|PUT\|DELETE\)" internal/controlplane/router.go` |
| N8 | `ValidateCandidateConstraints` 非测试调用点 **1** 个（且该点生产不可达） | `git grep -n "ValidateCandidateConstraints" -- '*.go' \| grep -v "_test.go"` |
| N9 | `ValidateHypothesis` 非测试调用点 **0** 个（仅 `:659` 自引用空转） | `git grep -n "ValidateHypothesis(" -- '*.go' \| grep -v "_test.go"` |
| N10 | `PrefilterDependencies` 非测试调用点 **0** 个 | `git grep -n "PrefilterDependencies(" -- '*.go' \| grep -v "_test.go"` |
| N11 | `DetermineChangeType` 非测试调用点 **2** 个（1 死在 `ValidateHypothesis` 内、1 空转） | `git grep -n "DetermineChangeType" -- '*.go' \| grep -v "_test.go"` |

> 规则：本文件任何计数若要改，必须重跑上表命令，不许按记忆改数字。

### 0.2 术语（**先消歧，否则整份规格会被读错**）

| 词 | 含义 | 代码载体 |
|---|---|---|
| **能力等级** | Adapter 能做到什么程度（观察/调参/压测/源码/高级） | `adapter.CapabilityLevel`，值域 **L0–L4**（`manifest.go:23-37`） |
| **进化层级** | 这次变更动到系统的哪一层（配置/功能/算法/架构/跨模块） | **本规格新增** `adapter.EvolutionLevel`，值域 **L1–L5** |
| **天花板** | 某程序允许达到的最高进化层级 | `EvolutionContract.MaxLevel` |
| **能力契约** | 六项声明的整体（本规格新增） | `adapter.EvolutionContract` |
| **准入判定** | 给定契约 + 一个候选，判它是否允许进入实验 | `adapter.AdmitCandidate` |

⚠️ **两套 L 不同源、不同值域、不建立映射**（理由见 §4 Q1）。任何把它们互相赋值/比较/转换的代码都是缺陷。

### 0.3 codex 评审状态（**如实标注，不冒充已评审**）

| 轮次 | 时间 | 结果 |
|---|---|---|
| 第 1 轮 | 2026-12-08 约 18:55 | **未完成**：`ERROR: You've hit your usage limit … try again at 9:11 PM`（与 P7b 第三轮同因） |

⇒ 本规格的七个关键决策（§4）是**我方独立结论**，尚未经 codex 复核。
替补手段：由架构师（对抗「这会不会造第三套死代码」）与 QA（对抗「判据能不能红」）分别评审，
评审原文进 §12。**codex 额度恢复后必须补评，若提出「必须改」则按 AGENTS.md 反馈回路返工，不得合入后补记。**

---

## §1 目标与非目标

### 目标（逐条对应计划与设计文档）

1. **六项声明**（`platform-positioning.md:193-200`）：最高层级 / 作用域 / 允许变更类型 / 禁止修改边界 / 对应验证契约 / 所需先验与审批等级 —— 落到一个**类型化的能力契约**上，按**程序**声明。
2. **三处门禁**（`:450-452`）：候选生成 / 候选预筛 / 执行前，三处**调用同一个纯函数**，且三处**都挂在生产可达的代码路径上**。
3. **拒绝原因可见**（`:454`）：API 返回 `verdict + code + reason`，前端程序详情页展示天花板与拒绝原因；**任何一处不得静默丢弃**。
4. **天花板变更走契约 + 审批，不能运行时改**（`:455`）：写接口复用既有 RBAC（`ActionCreateProgram` / `ActionApprove`），契约取值对外只读副本。
5. **机械验收第 5 条**（`global-development-plan.md:217`）：超天花板候选在**生成/预筛/执行**三处都被拒绝，且拒绝原因可见。

### 三条硬约束（违反任何一条 = 返工）

1. **不许出现「门禁写好了但生产不跑」**。本仓已有两例（23 节点流水线、①-A 24 节点编排，见 `n32_liveness_test.go:5-12`），
   而候选预筛/假设校验/变更类型判定**三者今天全在此列**（N8/N9/N10/N11）。P2 若把门禁挂回这些死路径，等于造第三例。
2. **不许用「未声明 ⇒ 不限制」兜底**。未声明必须落到**最保守的可执行上限**，并且**这个「未声明」状态必须对外可见**（API 字段 + UI 标记），
   不许让调用方把「按 L1 保守放行」误读成「程序确实声明了 L1」。
3. **不许让任何既有判据变松**。§6 逐条回答每一条受影响判据「变强 / 不变 / 变松」，**变松的一条都不许留**。

### 非目标（明确不做）

| 不做 | 理由 |
|---|---|
| 不做 L1–L5 的**验证契约内容**（每层用哪套验证） | 那是 **P6 层级契约冻结机制**。P2 只声明 `VerificationContractID` 这个**引用**，不实现被引用物 |
| 不做**审批工作流**（多级、会签、超时） | 复用既有 `ActionApprove` 够用；完整流程是 P6 |
| 不做 **`CandidateChange` 外层协议**（绑定冻结契约版本/Hash/Evaluator ID/回滚协议版本） | 那是 **P3 候选协议骨架**。P2 只要求候选**带得上**层级/作用域两项，不定义整套协议 |
| 不做「创建候选」的持久化与列表页 | 见 §4 Q6：P2 做**准入校验端点 + 展示**，真正的候选创建/持久化归 P3 |
| 不填 `CapabilityProfile`（10 个内置 Adapter 全是 nil） | 填它是另一件事；P2 只把「因此无法判定可实现性」**显式标成 UNVERIFIED**，不静默通过 |

---

## §2 现状判定链（base 逐行核实）

### 2.1 六项声明：只有一项沾边，其余五项一个字都没有

| 声明项 | 现状 | 证据 |
|---|---|---|
| 最高支持层 | **有，但是另一把尺子**：`CapabilityLevel` L0–L4（观察/调参/压测/源码/高级），且**仅格式校验** | `manifest.go:23-37`；`registry.go:331-334` |
| 支持的作用域 | 只有参数级的 `ParameterSchema.Scope`（runtime/env/jvm/build/dynamic），**不是**程序级作用域 | `manifest.go:242-243` |
| 允许的变更类型 | **没有声明**；由 `DetermineChangeType` 按 `CapabilityProfile` 现算，而它**生产零调用**（N11） | `hypothesis_validation.go:108-152` |
| 禁止修改的边界 | **无**。`PermissionManifest.Filesystem.Deny` 是插件沙箱路径拒绝，不是进化边界 | `permission.go:47-48` |
| 对应验证契约 | Manifest 不内嵌；`CorrectnessContract` 独立持久化，与层级无关联 | `model.go:129-138` |
| 所需先验与审批等级 | **无**。`internal/adapter` 全文无 Approval 字段 | — |

### 2.2 三处门禁：一处都没在生产跑

| 门禁点 | 设计要求 | 现状（实测） |
|---|---|---|
| 候选生成 | 超天花板 ⇒ 拒绝，不进实验 | 活路径只校验**数量/空值/参数值域**：`enforceCandidateCount`（`agent.go:1286-1312`）、`nonEmptyConfigs`（`:1350-1358`，**完全静默丢弃**）、`normalizeConfig`（`:1902+`，**改写不拒绝**） |
| 候选预筛 | 层级/作用域/变更类型/禁止边界四项 | `ValidateCandidateConstraints`（`candidate_prefilter.go:122`）四项**一项都不查**，且唯一调用点在 N32 判定为「全实现、无一执行」的流水线（N8） |
| 执行前 | 复校，防生成后被篡改 | `worker.Executor.Execute`（`executor.go:164-269`）只做 adapter 解析/sandbox/apply/benchmark/rollback，**零声明校验**；`JobSpec` 15 字段里**没有**层级/作用域/候选哈希/契约指纹（N5） |

### 2.3 两条致命通道（P2 必须堵，否则是假绿）

**通道 A：门禁接错层 —— 接在「判定规格而非执行路径」上。**
`TestN32Liveness...`（`n32_liveness_test.go`）用 AST 扫描断言 `NewStageHandler` / `RunPipeline*` / `ConnectProduction` / `BeginAttempt`
**只允许在 allowlist 内被引用**，实际生产装配入口零调用（`:5-12` 原文「全实现、无一执行」）。
`ValidateCandidateConstraints` 的唯一调用点 `stage_nodes_gate.go:31` 就在这条流水线里。
⇒ 把 P2 的天花板校验加进 `ValidateCandidateConstraints` 而**不把它接到活路径**，四个包的单测会全绿，用户永远看不到一次真实拒绝。
**这条通道的可怕之处：它不会红。** 判据必须能区分「判定被调用过」与「判定被写过」。

**通道 B：未声明 ⇒ 默认放行，而默认值没人看得见。**
`CapabilityProfile` 已是先例：10 个内置 Adapter 全 nil，nil 被明确写成「旧 Adapter 未声明」并**兼容放行**
（`manifest_capability.go:29-37`、`preflight.go:91-94`）。
若天花板照此办理（nil ⇒ 不限），则任何一个新程序/新插件忘了声明，**自动获得无上限权限**，
且报告上看不出「这是没声明」还是「声明了不限」—— 正是 `AGENTS.md` 里「退化后的假证据」。
⇒ 未声明必须落到**最保守**、且状态**对外可见**。

---

## §3 目标设计

### 3.1 能力契约（`internal/adapter/evolution.go`，Core，无产品名）

```go
// EvolutionLevel 是「进化层级」，值域 L1–L5，与 CapabilityLevel(L0–L4) 不同源、不互相转换。
type EvolutionLevel string

const (
    EvolutionL1 EvolutionLevel = "L1" // 配置 / 参数
    EvolutionL2 EvolutionLevel = "L2" // 功能函数 / 协议实现
    EvolutionL3 EvolutionLevel = "L3" // 算法 / 硬件指令
    EvolutionL4 EvolutionLevel = "L4" // 架构 / 拓扑
    EvolutionL5 EvolutionLevel = "L5" // 跨模块重构
)

// EvolutionContract 是「按程序声明的进化能力契约」，对应 positioning §5.1 六项。
type EvolutionContract struct {
    Declared bool           `json:"declared"`             // false ⇒ 全部其它字段无意义，按 L1 保守
    MaxLevel EvolutionLevel `json:"max_level"`            // ① 最高支持层
    Scopes   []string       `json:"scopes"`               // ② 支持的作用域
    AllowedChangeTypes []string `json:"allowed_change_types"` // ③ 允许的变更类型（PARAMETER/CONFIG/RUNTIME/SOURCE/ARTIFACT）
    ForbiddenTargets   []string `json:"forbidden_targets"`    // ④ 禁止修改的边界（参数名 / 文件路径前缀）
    VerificationContractID string `json:"verification_contract_id"` // ⑤ 对应验证契约（ID 引用，内容归 P6）
    RequiredPriors  []string `json:"required_priors"`     // ⑥ 所需先验
    ApprovalLevel   string   `json:"approval_level"`      // ⑥ 审批等级
}
```

**取值来源**：内置程序在各自声明处填（`adapter.ProgramDecl.Evolution` 或 `programDef.Evolution`）；
用户程序落库（`model.Program` 新增 jsonb 列，由既有 `store.Migrate` 的 `AutoMigrate` 补齐，见 §5）。

### 3.2 准入判定（唯一判定函数，三处共用）

```go
type ChangeKind string // 与当前 5 种 ChangeType 同名同值

// MinLevel 给出「这种变更至少属于哪一层」——保守下界。
// 为什么需要它：今天的候选不带层级字段（P3 才加），只剩变更种类可判。
func (k ChangeKind) MinLevel() (EvolutionLevel, bool)

type AdmissionRequest struct {
    Contract      EvolutionContract
    Kind          ChangeKind
    Level         EvolutionLevel // 空 ⇒ 用 Kind.MinLevel()
    TouchedScopes []string       // 本次变更触碰的作用域
    TargetPaths   []string       // 本次变更要写的目标（参数名 / 文件路径）
}

type AdmissionVerdict string
const (
    AdmitPass     AdmissionVerdict = "PASS"
    AdmitRejected AdmissionVerdict = "REJECTED" // 确定超天花板/越界
    AdmitInvalid  AdmissionVerdict = "INVALID"  // 输入本身残缺（kind 未知、层级未知、契约残缺）
)

type Admission struct {
    Verdict AdmissionVerdict
    Code    string // 稳定机读码，见下
    Reason  string // 稳定可复现，带实测数字
    EffectiveLevel EvolutionLevel
    Declared bool
}

func AdmitCandidate(req AdmissionRequest) Admission
```

**判定顺序固定**（先便宜后昂贵、先确定后不确定，保证 reason 可复现）：

| # | 检查 | 失败 Code | 失败 Verdict |
|---|---|---|---|
| ① | `Kind` 是否五种之一 | `KIND_UNKNOWN` | INVALID |
| ② | `Level` 可解析；空则取 `Kind.MinLevel()` | `LEVEL_UNKNOWN` | INVALID |
| ③ | 契约自校验：`Declared` 时 `MaxLevel` 必须可解析、`AllowedChangeTypes` 全合法、`Scopes`/`ForbiddenTargets` 非空（见 3.3） | `DECLARATION_INVALID` | INVALID |
| ④ | `Level ≤ MaxLevel` | `LEVEL_ABOVE_CEILING` | REJECTED |
| ⑤ | `Kind ∈ AllowedChangeTypes` | `KIND_NOT_ALLOWED` | REJECTED |
| ⑥ | `TouchedScopes ⊆ Scopes`（逐项，空的 `TouchedScopes` 视为「未触碰任何作用域」⇒ 通过） | `SCOPE_NOT_ALLOWED` | REJECTED |
| ⑦ | `TargetPaths` 不与 `ForbiddenTargets` 命中 | `FORBIDDEN_TARGET` | REJECTED |

**为什么只有三态、没有 `BLOCKED`**（与 `PrefilterVerdict` 的四态不同，必须解释清楚，否则会被当成退化）：
准入判定是 `(契约, 候选)` 的**纯函数**，不依赖拓扑/基线/外部可达性，因此不存在「当前无法验证」。
`PrefilterVerdict` 需要 `BLOCKED` 是因为它要读基线指标与依赖观测（`candidate_prefilter.go:75-80`）。
把 `BLOCKED` 搬进来会造出一个**永远不可能出现的分支**，那是装饰断言。

**边界匹配规则（必须写死，否则实现会各写一套）**：
`ForbiddenTargets` 的元素与 `TargetPaths` 的元素比较时，**相等即命中**；若元素以 `/` 结尾则按路径前缀匹配，且前缀必须以 `/` 为界
（`src/a/` 命中 `src/a/b.go`，**不**命中 `src/ab/c.go`）。

### 3.3 未声明 / 契约残缺的语义（**fail closed，但保守值可见**）

```go
// ConservativeDefaultContract 是「未声明」时生效的契约：只允许最弱的变更。
func ConservativeDefaultContract() EvolutionContract {
    return EvolutionContract{Declared: false, MaxLevel: EvolutionL1,
        AllowedChangeTypes: []string{"PARAMETER", "CONFIG"}, ...}
}
```

三条规则：

1. **未声明**（`Declared=false`）⇒ 用 `ConservativeDefaultContract()`：**只允许 L1 的 PARAMETER/CONFIG**，
   `Scopes`/`ForbiddenTargets` 为空 ⇒ 第 ⑥⑦ 步不产生拒绝（因为**没有声明可依据**）。
   `Admission.Declared=false` 必须回传，API/UI 显示「未声明（按 L1 保守）」，**不许显示成 L1**。
2. **已声明但残缺**（`Declared=true` 且 `Scopes` 为空 / `MaxLevel` 非法 / `AllowedChangeTypes` 含非法值）
   ⇒ 第 ③ 步 `DECLARATION_INVALID`，**拒绝一切候选**。理由：声明了一半的契约不是「宽松」，是「错」，
   按它放行等于用一个错的契约做判定。
3. **上线当天 10 个内置程序全部显式声明**（N2+N3），并有测试钉住（§7 T4）。
   `ConservativeDefaultContract()` 只服务于「将来新注册、尚未声明的程序」，且其存在本身可被测试观察到。

### 3.4 三处门禁的落点（**每一处都给生产可达的函数**）

| 门禁 | 落点（生产可达） | 粒度 | 触发条件 |
|---|---|---|---|
| **① 生成处** | `internal/agent/agent.go`：参数/配置支线**在调用模型之前**；源码支线在 `:795` 调 `RunSourceOptimization` **之前** | 分支级（这次要不要生成这一类变更） | 契约不允许该 `Kind` 或其最低层级 ⇒ **一次模型调用都不发**，直接产出结构化拒绝 |
| **② 预筛处** | `internal/agent/agent.go:574-596` 循环内、`gate.beginAttempt` **之前**（预算是稀缺资源，必须在花钱前拒） | 候选级（这一条候选要不要测） | 逐个候选判层级/作用域/变更类型/禁止边界 |
| **③ 执行前** | `internal/worker/executor.go:164 Execute` 开头，**在 `e.resolve` 之前** | 执行单元级 | 从 `JobSpec` 携带的**实际载荷**重新推导 `Kind`，与携带的契约比对；并校验契约指纹 |

**三处共用同一个 `AdmitCandidate`**，各自只做「填输入 + 翻译 verdict」，**不重写判定** ——
这与仓库既有的硬约束同源（`stage_nodes_gate.go:16-22`、`stage_handler.go:115-116`：节点只翻译、不重写判定）。

**为什么生成处与预筛处是两处而不是一处**：生成处拒的是**整条支线**（省一次模型调用、省一轮 token），
预筛处拒的是**单条候选**（省一次实验预算）。二者的输入粒度不同、失败后果不同，合并会丢掉其中一个。

### 3.5 拒绝原因怎么到用户

- **API**：`POST /api/v1/programs/:id/candidate-admission` 返回
  `{verdict, code, reason, effective_level, declared, contract: {...}}`；HTTP 状态：`PASS`→200；`REJECTED`→**200**（判定成功，结论是拒绝）；`INVALID`→**400**。
  为什么拒绝不用 4xx：拒绝是**判定结果**，不是请求格式错误；用 4xx 会让前端把「被门禁拒绝」和「请求写错」混成一类。
- **事件流**：三处门禁拒绝时 emit 结构化事件 `{stage, candidate_id, verdict, code, reason}`，不是自由文本。
- **前端**：程序详情页新增「进化能力声明」区块（六项 + 未声明标记 + 契约可实现性 UNVERIFIED 标记）+
  「候选准入校验」表单（提交 kind/level/scope/target → 展示 verdict + code + reason）。

### 3.6 天花板变更：契约 + 审批，不可运行时改

- 读：`GET /programs/:id/evolution-contract`（只读副本）。
- 写：`PUT /programs/:id/evolution-contract`，权限规则：
  - **首次声明 / 收紧**（`MaxLevel` 不变或降低、`AllowedChangeTypes`/`Scopes` 子集）⇒ 需 `create_program`；
  - **放宽**（`MaxLevel` 升高、或允许集合扩大）⇒ 额外需 `ActionApprove`（`rbac.go:21`，已有审批角色 `:42`）。
- **运行时不可改**：`Registry.GetEvolutionContract` 返回**深拷贝**（切片逐层复制）；
  任何候选/任务/agent 路径只拿得到副本，`AdmitCandidate` 以值传递。
- 每次写入落审计（既有 `Audit` 中间件已经覆盖写端点，`router.go:18`）。

---

## §4 七问的唯一结论

### Q1 — 六项声明放哪个载体？

**结论：新建独立类型 `adapter.EvolutionContract`，按**程序**声明（`programDef.Evolution` + `model.Program` 新列），
Adapter 的 `Manifest` **不放**天花板。**

理由：
1. §5.3 明确不同**程序**天花板不同（Nginx 与 Redis 不同），而它们可能共用同一个语言 Adapter ⇒ 放 Manifest 会强制同 Adapter 的程序共享天花板，**必然错**。
2. §5.2 的原文诉求是「不要散落在 Agent 或 Core 的产品分支中」。把契约做成 `internal/adapter` 里的**类型化结构**（Core 顶层文件，无产品名），程序声明只是用数据填它 —— 满足该诉求，且不放 Core 的产品分支里。
3. 放 `internal/adapter` 而非新包：`controlplane` / `agent` / `worker` 三个消费方**都已 import `internal/adapter`**，不新增依赖边、不动 `pinnedCoreDirDigest`（动了要同步 Core 卫生守卫的口径指纹，属无谓风险）。

**两套 L 不建立映射。** `CapabilityLevel`（能力成熟度）与 `EvolutionLevel`（进化层级）回答不同问题，任何映射表都是**编造等价关系**。
替代做法是一个**可实现性检查**：声明天花板 ≥ L2（需要源码变更）而 Adapter 的 `CapabilityProfile.Source != WRITABLE` 或 `Build != SOURCE`
⇒ 声明**不合法**（注册期报错）。而 `CapabilityProfile` 为 nil 时（今天 10 个内置 Adapter 全为 nil，N2/F10）
该检查返回 **UNVERIFIED（未校验）**，并在 API/UI **显示为「可实现性未校验」**，不许显示成通过。

### Q2 — 「允许变更类型」谁是权威？

**结论：声明是权威；`DetermineChangeType` 的能力位推导降级为「契约自检」，且必须借 P2 上线。**

- 准入判定（第 ⑤ 步）**只读声明的 `AllowedChangeTypes`**。
- `DetermineChangeType` 的用途改为：注册/写入契约时，校验「声明允许的变更类型 ⊆ 该 Adapter 能力位能实现的类型」。
  声明超出能力位 ⇒ `DECLARATION_INVALID`（拒绝的是**契约**，不是候选）。
- 它今天生产零调用（N11）。P2 把它接到**契约写入路径**（`PUT /programs/:id/evolution-contract` 与内置声明注册），
  于是它第一次进入生产可达路径 —— **这是顺带清掉一条 N32 式的「判定规格而非执行路径」**，不是新增死代码。
- `CapabilityProfile` 为 nil 时该自检返回 UNVERIFIED（同上），**不放行也不判死**，而是标记未校验。

**为什么不让推导当权威**：能力位描述的是 Adapter「有没有这条管线」，不是「这个程序允许不让人动源码」。
已部署的 Redis 用 go-adapter 也能改源码，但业务上可能只允许调参 —— 那是**程序**的治理决策，必须由声明表达。

### Q3 — 三处门禁各挂在哪个生产可达的函数上？

**结论：见 §3.4。三处 = `agent.go` 分支入口（生成）、`agent.go:574` 循环内 `beginAttempt` 前（预筛）、`worker/executor.go:164 Execute` 开头（执行前）。
三处共用 `adapter.AdmitCandidate`，不重写判定。**

**「三处都真的被调用」的证明方式（写清变异判据，不靠覆盖率）**：

| 变异 | 必须变红的测试 |
|---|---|
| M-A：删掉 `agent.go` 生成处的 `AdmitCandidate` 调用 | `tests/evolution_gate_test.go` 的「声明 L1 的程序不进入源码支线」用例（它驱动**真实** `Runner` 入口，不是手搓） |
| M-B：删掉 `agent.go:574` 预筛处的调用 | 同文件「超天花板候选不消耗实验预算」用例（断言 `beginAttempt` 未被调用 / 预算计数不变） |
| M-C：删掉 `executor.go` 的复校 | `internal/worker` 的「JobSpec 携带 L1 契约 + 源码载荷 ⇒ 拒绝且 adapter 未被解析」用例 |
| M-D：把 `AdmitCandidate` 的比较方向反过来（`LE`→`GE`） | 表驱动用例中所有 `LEVEL_ABOVE_CEILING` 行变红 |
| M-E：让 `GetEvolutionContract` 返回内部切片（不拷贝） | 副本语义用例变红（外部修改后再次读取，值必须不变） |

**另外一条结构守卫**（防「门禁被搬到死路径」）：用 AST 扫描断言 `AdmitCandidate` 的非测试调用点集合
= **恰好三个**，身份用 `(文件, 所在函数名)` 而不是行号（行号会漂移，本仓已有教训）。
新增调用点必须显式改这份清单 —— 让「第四处」成为一次显式决策。

### Q4 — 生成处门禁在现网能不能被触发？P2/P3 边界在哪？

**结论：能。落在两处分支入口，判据是「这条支线的最小进化层级是否 ≤ 天花板」。**

- 参数/配置支线：所有候选都是 `PARAMETER`/`CONFIG` ⇒ 最低 L1。天花板 L1 时**允许**（合理，这是今天的行为）。
- 源码支线（`agent.go:795` → `RunSourceOptimization`）：所有候选都是 `SOURCE` ⇒ 最低 **L2**。天花板 L1 时**拒绝**，
  理由 `LEVEL_ABOVE_CEILING`，文案带数字：`源码变更的最低层级为 L2，超过程序声明天花板 L1（允许的变更类型：PARAMETER、CONFIG）`。
- **P2 / P3 边界**：P2 **不**给 `candidateProposal` 加层级字段（那是 P3 的 `CandidateChange` 协议）；
  但 `AdmissionRequest.Level` **支持显式层级**，P3 接上以后把真实层级填进来即可，判定逻辑一行不改。
  这条必须写清**已知局限**：P2 只能判到「Kind 的最低层级」，判不出「一个 SOURCE 候选实际是 L2 还是 L5」。
  这是诚实的能力边界，不是遗漏 —— 记入 §10 风险 R2。

### Q5 — 执行前复校要带什么？篡改面有多大？

**结论：`JobSpec` 增加 `Evolution`（契约副本）+ `EvolutionFingerprint`；
worker 侧**从实际载荷重新推导 Kind**，再与携带的契约比对。**

- `EvolutionFingerprint = sha256(规范化 JSON(契约))[:16]`，worker 收到后重算并与字段比对，不符 ⇒ `INVALID`（契约在传输中被改过）。
- **Kind 不从字段读，从载荷推导**：`SourceRef` 含源码补丁 ⇒ SOURCE；`Configuration` 非空且无源码 ⇒ CONFIG。
  这样「改候选内容」会被推导抓出来，而不是被声明的 Kind 掩护过去。
- 复校失败语义：`Execute` 返回 `ExecuteResult{err: <coded>}` 且 **adapter 一次都不被解析/调用**（保证零副作用）。
- **篡改面如实说明**（不许含糊）：
  1. 同进程内存队列 —— 篡改者已能改进程内存，属信任边界内；
  2. HTTP claim 响应体（`POST /api/v1/workers/:id/claim`，`worker_handler.go:47`）—— **这是真实篡改面**，本次的两个手段（重算指纹 + 从载荷推导 Kind）能抓「单侧篡改」；
  3. DB JSONB —— 候选落库发生在**执行之后**（`persist.go:218-232`），不在执行链上，今天不构成执行前篡改面。
- **明确的不可检测情形**：契约与载荷被**同步**篡改且指纹重算一致 ⇒ 检测不到（远端 worker 无信任锚）。
  这一条必须写进规格，不许假装「已完全防篡改」。真正的信任锚（签名/公钥）不在 P2 范围，记为遗留。

### Q6 — 拒绝原因到 UI：P2 是否必须新建候选提交端点 + 页面？

**结论：P2 做「候选准入校验端点 + 程序详情页的契约展示与校验表单」；真正的「创建候选」不属 P2，归 P3。
这是对计划措辞的勘误，理由与替代判据如下。**

事实（N7/F6）：`controlplane.SetupRouter` 只有 10 个端点，**没有**任何 `/candidates`；`cmd/rsi-web/main.go:642-677` 全是只读 `*-plan`；
前端 `git grep -rn "创建候选" web/src` 零命中。而 `CandidateChange` 外层协议本身是 **P3** 的交付物（`global-development-plan.md:192`）。

⇒ 若 P2 自建「创建候选」端点，就等于**抢跑 P3 的协议**，P3 必然要迁移它 —— 这是本项目明确反对的「先做半套再迁移」。

**替代判据（不放松，且可机械执行）**：

| 原判据（`:447-448`） | P2 的等价判据 | 为什么不变松 |
|---|---|---|
| E2E：提交超过天花板的候选，页面显示具体拒绝原因 | E2E：在程序详情页「候选准入校验」表单提交 `kind=SOURCE, level=L2`，页面显示 `REJECTED / LEVEL_ABOVE_CEILING` 与含 L2/L1 数字的 reason | 走的是**同一条判定函数**（`AdmitCandidate`），且必须真开 Chrome 有头截图 |
| 用户验收：点「创建候选」看到天花板与拒绝信息 | 用户验收：打开程序详情页即可看到六项声明与天花板；提交一条超天花板候选即看到拒绝信息 | 「看到天花板」与「看到拒绝信息」两件事都在，只是入口名不叫「创建」 |

**静默丢弃是否属 P2 必须堵的洞？分类回答（不许一刀切）**：

| 现状 | 是否 P2 必堵 | 理由 |
|---|---|---|
| `nonEmptyConfigs`（`agent.go:1350-1358`）**完全静默丢弃**空 config | **必堵** | 违反 §10.6「不能静默丢弃」；且丢弃发生在**生成后**，正是生成处门禁的职责范围 |
| `enforceCandidateCount` 超量截断（`:1286-1312`） | **必堵**（升级为结构化事件） | 今天只 `emit` 自由文本，前端只渲染 `e.message`，用户拿不到「哪条被丢、为什么」 |
| `normalizeConfig` 静默改写（`:1902+`） | **不堵** | 它把模型输出**收敛到参数 schema 声明的域内**，是「规范化」不是「丢弃」；改成拒绝会让 LLM 输出稍越界就全废。记入遗留，由 P3 的协议层处理 |

### Q7 — 未声明 / 空声明的语义？

**结论：未声明 ⇒ fail closed 到「最保守的可执行上限」（L1 且仅 PARAMETER/CONFIG），且该状态对外可见；
已声明但残缺 ⇒ INVALID 拒绝一切。**（详见 §3.3）

正面回答 F10 的冲突：`CapabilityProfile` 的「nil = 兼容放行」**正是** `AGENTS.md`「退化后的假证据」那一类 ——
它的失效方式是「新增 Adapter 忘了声明 ⇒ 自动获得全部能力，而报告上看不出」。P2 **不复制**这个模式：
天花板未声明时给的是**最小权限**而不是最大权限，且 `Declared=false` 一路传到 API/UI。

**上线当天不把 10 个内置程序拒死的具体做法**：P2 一次性为全部 10 个内置程序填写显式声明（N2+N3：8 条字面量 + 2 个领域产品），
取值是「**当前门禁真的能判到的上限**」而不是定位文档 §5.3 的理论上限：

| 程序 | 声明 MaxLevel | 允许变更类型 | 依据 |
|---|---|---|---|
| 8 个语言 demo（`*-demo`） | **L2** | `PARAMETER`,`CONFIG`,`SOURCE` | `SourceType: "source"` 的 4 条走源码支线（N4）；其余按 L1 也只用到参数/配置，统一给 L2 以免误拒 |
| pulsar / starrocks（领域产品） | **L1** | `PARAMETER`,`CONFIG`,`RUNTIME` | 其 Adapter 无 `CapabilityProfile`（F10），源码变更不可实现；声明 L2 就是过度声明 |

并有测试钉住「**全部已注册程序 `Declared=true`**」（§7 T4），防止将来新增程序悄悄落到保守默认而不被看见。

---

## §5 逐文件改动清单

### 后端

| 文件 | 改动 |
|---|---|
| `internal/adapter/evolution.go`（新） | `EvolutionLevel` / `EvolutionContract` / `ChangeKind` / `MinLevel` / `AdmissionRequest` / `AdmitCandidate` / `ConservativeDefaultContract` / `Fingerprint()` / 深拷贝 |
| `internal/adapter/evolution_test.go`（新） | 表驱动 + 变异锚点，见 §7 |
| `internal/adapter/program_decl.go` | 加 `Evolution EvolutionContract` 字段（+8 字段说明注释按现有风格写） |
| `internal/controlplane/programs.go` | `programDef` 加 `Evolution`；8 条内置程序字面量填声明；`Registry` 加 `GetEvolutionContract(id) (adapter.EvolutionContract, bool)`（**返回深拷贝**）与 `SetEvolutionContract` |
| `internal/controlplane/programs.go` | 领域产品声明：`bootstrap.Programs` 汇总处把 `ProgramDecl.Evolution` 透传 |
| `internal/model/model.go` | `Program` 加 `EvolutionContract map[string]interface{} jsonb`（`AutoMigrate` 自动补列） |
| `internal/controlplane/program_handler.go` / 新增 evolution handler | `GET/PUT /programs/:id/evolution-contract`；放宽需 `ActionApprove` |
| `cmd/rsi-web/main.go` | 注册两条新路由 + `POST /programs/:id/candidate-admission` |
| `internal/agent/agent.go` | 生成处两处 `AdmitCandidate`；预筛处一处；`nonEmptyConfigs`/`enforceCandidateCount` 改为结构化事件 |
| `internal/controlplane/candidate_prefilter.go` | 在 `ValidateCandidateConstraints` 固定顺序**⑦**加「天花板四查」，转调 `AdmitCandidate`（保持「只翻译不重写」） |
| `internal/worker/job.go` | `JobSpec` 加 `Evolution` + `EvolutionFingerprint`（15→17 字段） |
| `internal/worker/executor.go` | `Execute` 开头复校（**在 `e.resolve` 之前**） |
| `internal/controlplane/job_spec_source.go` | 构造 `JobSpec` 时填契约与指纹 |
| `internal/controlplane/hypothesis_validation.go` | `DetermineChangeType` 接入契约自检路径（首次进入生产可达调用链） |

### 前端

| 文件 | 改动 |
|---|---|
| `web/src/api/types.ts` | 加 `EvolutionContract` / `AdmissionResult`；Program 加 `evolution_contract` |
| `web/src/api/client.ts` | `getEvolutionContract` / `updateEvolutionContract` / `admitCandidate` |
| `web/src/pages/projects/ProgramPage.tsx` | 新增「进化能力声明」区块（六项 + 未声明标记 + 可实现性 UNVERIFIED 标记）+「候选准入校验」表单 |
| `web/src/pages/projects/evolutionAdmission.ts`（新，纯函数，无 JSX） | `decideAdmissionView(result)`：把 `verdict/code/reason/declared` 映射成可展示模型；`contractBadges(contract)`：六项 → 徽标（**未声明 / 未校验 必须与「已通过」不同色**，遵守色域纪律） |
| `web/tests/evolutionAdmission.test.ts`（新） | 走既有 esbuild+node 跑法（同 `coreHygieneVerdict.test.ts`），`npm run test:evolution-admission` |

**契约变更点名（AGENTS.md 结项四问第 ③ 条）**：
- `GET /api/v1/programs/:id` 响应新增 `evolution_contract` 字段（**新增，不改既有字段**）；
- 新增 3 条路由；
- `JobSpec` JSON 新增 2 个字段（worker 协议**向后兼容**：老 worker 收到未知字段不报错？—— `protocol.go` 需核实，见 §10 R4）。

---

## §6 判据增删对照表（逐条回答「变强 / 不变 / 变松」）

| # | 既有判据 | P2 之后 | 判定 | 说明 |
|---|---|---|---|---|
| 1 | `CandidateLevel` 无任何校验（`registry.go:331-334` 仅格式） | 层级进入准入判定 ④ | **变强** | 原来只校验格式，现在真的参与拒绝 |
| 2 | 「允许变更类型」由 `DetermineChangeType` 现算但**零调用** | 声明为权威 + 能力位自检上线 | **变强** | 判定从「写了不跑」变成「注册期就跑」 |
| 3 | 作用域：`ParameterSchema.Scope` 从不参与预筛 | 进入准入判定 ⑥ | **变强** | — |
| 4 | 禁止边界：无 | 新增 ⑦ | **变强** | — |
| 5 | 静默丢弃（`nonEmptyConfigs`） | 结构化拒绝 + reason | **变强** | — |
| 6 | 执行前：零校验 | 指纹 + 载荷推导 Kind 复校 | **变强** | — |
| 7 | 「未声明 ⇒ 不限制」的既有先例（`CapabilityProfile` nil） | 天花板未声明 ⇒ **L1 最小权限** | **变强** | 明确不复制 fail-open 模式 |
| 8 | `PrefilterVerdict` 四态（含 `BLOCKED`） | 天花板步骤产出三态，映射进四态 | **不变** | 映射：`REJECTED→REJECTED_HARD_CONSTRAINT`、`INVALID→INVALID_INPUT`；`BLOCKED` 不用于天花板 |
| 9 | `ValidateCandidateConstraints` 五步固定顺序 | 变六步（加 ⑦） | **不变** | 前五步一行不改，reason 仍可复现 |
| 10 | 23 节点流水线门禁行为 | 不变 | **不变** | P2 不改那条流水线的装配 |
| 11 | `normalizeConfig` 静默改写 | 不变 | **不变**（遗留） | 见 Q6 表格，转 P3 |
| 12 | 候选创建能力 | 无（P2 不做） | **不变** | 归 P3 |
| **变松的** | — | — | **0 条** | 若有新发现必须回填本表 |

---

## §7 测试与变异清单

### 7.1 必跑

```bash
# 后端
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go build ./...
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./internal/adapter/ ./internal/controlplane/ ./internal/agent/ ./internal/worker/ -count=1
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go test ./tests -count=1
# 守卫（口径指纹必须仍 PASS）
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run ./internal/governance/corehygiene/cmd/corehygiene
# 前端
cd web && npm run build && npm run test:evolution-admission && npm run test:core-hygiene-verdict
```

**每条都要贴 `=== RUN` 计数，不只贴 `ok`**（`ok` 只说明「匹配到的都过了」）。

### 7.2 用例清单（编号与 §6/§9 交叉引用）

| # | 文件 | 用例 | 钉住什么 |
|---|---|---|---|
| T1 | `adapter/evolution_test.go` | `TestAdmitCandidateTable`（≥14 行：7 步 × 触发/不触发） | 判定顺序与 code/reason |
| T2 | 同上 | `TestUndeclaredFallsBackToL1Conservative` | 未声明 ⇒ 只放行 L1 的 PARAMETER/CONFIG，且 `Declared=false` |
| T3 | 同上 | `TestDeclaredButIncompleteIsInvalid` | 声明残缺 ⇒ INVALID，不按宽松放行 |
| T4 | `controlplane/programs_test.go` | `TestEveryRegisteredProgramDeclaresContract` | 全部已注册程序 `Declared=true`（防悄悄落到保守默认） |
| T5 | 同上 | `TestGetEvolutionContractReturnsCopy` | 深拷贝语义（变异 M-E） |
| T6 | 同上 | `TestRaisingCeilingRequiresApprove` | 放宽需审批权限（RBAC） |
| T7 | `tests/evolution_gate_test.go`（新） | `TestSourceBranchRejectedWhenCeilingL1` | **生成处**门禁生产可达（驱动真实 `Runner`） |
| T8 | 同上 | `TestOverCeilingCandidateDoesNotConsumeBudget` | **预筛处**门禁先于 `beginAttempt` |
| T9 | `internal/worker/executor_evolution_test.go`（新） | `TestExecutorRejectsBeforeResolvingAdapter` | **执行前**门禁 + 零副作用 |
| T10 | 同上 | `TestExecutorDetectsTamperedContract` | 指纹不符 ⇒ INVALID |
| T11 | 同上 | `TestExecutorDerivesKindFromPayload` | Kind 从载荷推导，不信声明字段 |
| T12 | `controlplane/evolution_liveness_test.go`（新） | `TestAdmitCandidateCallSitesAreExactlyThree` | AST：调用点 = `(文件, 函数名)` 三元组清单（防搬回死路径） |
| T13 | `web/tests/evolutionAdmission.test.ts` | 未声明 / INVALID / REJECTED / PASS 四态 + 「未校验」不得渲染成通过 | 前端不给假通过 |

### 7.3 变异清单（每条先 `go build` 确认变异体编译通过，再看是否变红）

| 变异 | 期望 |
|---|---|
| M-A 删生成处调用 | T7 红 |
| M-B 删预筛处调用 | T8 红 |
| M-C 删执行处调用 | T9 红 |
| M-D 比较方向 `LE`→`GE` | T1 中 `LEVEL_ABOVE_CEILING` 行红 |
| M-E 返回内部切片 | T5 红 |
| M-F 未声明改回「不限」 | T2 红 |
| M-G 声明残缺改成放行 | T3 红 |
| M-H 把「放宽需 approve」删掉 | T6 红 |
| M-I 执行处改成读 `spec.ChangeKind` 而非推导 | T11 红 |
| M-J reason 去掉数字 | T1 中断言 reason 含 `L2`/`L1` 的行红 |

**变异必须在 `git worktree --detach` 里跑，不在共享工作区原地改**（AGENTS.md 规则 4）。

### 7.4 对照变异（最有价值的证据形态）

「今天全绿、加了门禁才红」这一形态最能证明门禁真的存在：
在 `main`（无 P2）上跑 T7/T8/T9 的新用例 —— **应当编译不过或断言失败**；
在 P2 分支上跑 —— 应全绿。若在 `main` 上也能绿，说明用例没打到门禁。

---

## §8 施工顺序（哪些必须同一 commit）

| 步骤 | 内容 | 必须同 commit 的原因 |
|---|---|---|
| 1 | `adapter/evolution.go` + `evolution_test.go`（T1–T3） | 纯函数先行，测完再接线 |
| 2 | 声明落地：`ProgramDecl` / `programDef` / 8 条内置 + 2 领域 / `Registry` 取存 / DB 列（T4–T6） | 声明与读取必须一起，否则门禁无输入 |
| 3 | **三处门禁 + 结构化事件**（T7–T12）+ 生成处静默丢弃改造 | 三处必须同一 PR 评审，否则会出现「只在生成处拒绝」的半成品 |
| 4 | API（3 条路由）+ 前端区块与表单 + 纯模块测试（T13） | 前后端同 PR，契约变更一次说清 |
| 5 | 计划状态更新 + 阶段报告 | M1：做完一个立刻更新一个 |

---

## §9 验收判据（全部满足才算 P2 完成）

1. `go build ./...` → exit 0；`gofmt -l` 无输出；`go vet` 无新增。
2. T1–T13 **全部实跑通过**，且每条 `=== RUN` 计数贴出。
3. 变异 M-A ~ M-J **全部被抓**（每条贴「变异后哪条用例红」的原始输出）。
4. `corehygiene` 仍 `status=PASS`（口径指纹未漂移）。
5. **真实 Chrome 有头**打开程序详情页，截三张图：① 六项声明 + 天花板；② 提交超天花板候选后的拒绝原因；③ 未声明程序的「未声明（按 L1 保守）」标记。
6. `GET /api/v1/programs/:id` 响应包含 `evolution_contract`；`POST .../candidate-admission` 四种输入（PASS/REJECTED/INVALID/未声明）各返回正确 verdict 与含数字的 reason。
7. 天花板**放宽**时无 `approve` 权限返回 403；收紧时 200。
8. `JobSpec` 17 字段；老 worker（15 字段）对未知字段的处理方式已在 §10 R4 记录并验证。

---

## §10 风险与诚实标注

### R1 「三处门禁」有两处的判定能力受限（必须写明，不许含糊）
P2 判的是「`Kind` 的**最低**层级」。一个实际属于 L5 的源码重构候选，在 P2 眼里只是 `SOURCE`（最低 L2），
若程序声明 L2，它会**通过**。真正的层级判定要等 P3 让候选携带显式层级。
⇒ 这不是「三处门禁形同虚设」，而是「P2 能判到的最小保证」；P3 接上显式层级后判定逻辑不变。

### R2 契约可实现性对 10 个内置 Adapter 全部 UNVERIFIED
`CapabilityProfile` 全 nil（N2/F10），所以「声明天花板是否真的可实现」今天无法判定。
P2 把它显示成「未校验」，**不显示成通过**。填 Profile 是独立任务，建议插在 P3 之前（见 §11）。

### R3 防篡改不是完整的
远端 worker 无信任锚 ⇒ 契约与载荷**同步**篡改且指纹一致时检测不到（Q5）。签名机制不在 P2 范围。

### R4 worker 协议兼容性（**已核实：向后兼容，但留下一个真实缺口**）
核实结果：`internal/worker` 与 `worker_handler.go` 全文**没有** `DisallowUnknownFields`
（`git grep -n "DisallowUnknownFields" internal/worker/*.go internal/controlplane/worker_handler.go` → 无输出），
`client.go:97-103` 用标准 `json` 解码 ⇒ 老 worker 收到多出的两个字段会**静默忽略**，不会报错。**协议向后兼容成立。**

但由此产生一个真实缺口，必须写明：**滚动升级期间仍在跑的老 worker 不执行执行前复校**，
即第三个门禁在那些 worker 上是缺位的。⇒ 验收时「执行前门禁」的取证必须来自**带新字段的 worker**；
若有存量外部 worker 长期不升级，这条门禁对它永远不生效。此缺口记录为遗留，版本协商/强制最低 worker 版本归部署治理。

### R5 codex 未评审
见 §0.3。七个决策均为我方独立结论，架构师/QA 评审原文见 §12。**额度恢复后必须补评。**

### R6 「创建候选」入口与计划措辞不一致
见 Q6。已在计划里同步措辞（`global-development-plan.md` P2 行 + `:447-448`），
并把「候选创建 + 持久化」显式转 P3 —— 若不转，P3 会重做一遍。

---

## §11 与三条硬约束的逐条对账

| 硬约束 | 本规格怎么满足 | 判据 |
|---|---|---|
| ① 不许「门禁写好但生产不跑」 | 三处落点全部在生产可达函数（§3.4），T7/T8/T9 驱动真实入口；T12 用 AST 钉住调用点身份 | M-A/M-B/M-C 必须红 |
| ② 不许「未声明 ⇒ 不限制」兜底 | `ConservativeDefaultContract()` = L1 最小权限；`Declared` 一路传到 API/UI；T4 钉住 10 个内置程序全部显式声明 | T2/T4 + 截图③ |
| ③ 不许任何判据变松 | §6 逐条 12 条：**9 强 / 3 不变 / 0 松** | §6 表 + M-F/M-G |

### 待插入计划的任务（按依赖排序，**不追加到末尾**，待 codex 复核位置）

| 新任务 | 依赖 | 建议位置 |
|---|---|---|
| **P2-fix1**：补 `CapabilityProfile` 到 10 个内置 Adapter（让 R2 从 UNVERIFIED 变可判定） | P2 | P2 之后、P3 之前（P3 的候选协议要绑层级，层级可实现性未校验会让 P3 的验收也不可信） |
| **P2-fix2**：worker 协议版本协商（若 R4 核实为严格解码） | P2 | 视 R4 结论，可能在 P2 内解决 |
| **遗留转 P3**：`normalizeConfig` 静默改写、候选创建 + 持久化 | P3 | P3 行内注明 |

---

## §12 外部评审原文（评审完成后回填）

> 架构师评审：待填
> QA 评审：待填
> codex 复核：**未完成**（额度上限，2026-12-08 18:55）
