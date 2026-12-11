# DECISIONS.md — 架构决策记录

| 编号 | 决策 | 原因 | 影响 |
|---|---|---|---|
| DEC-001 | 技术栈 Go 1.22 + PostgreSQL + GORM + Gin | plan.md P1 明确要求；Go 适合控制面/调度 | 全项目 |
| DEC-002 | PostgreSQL 用 Docker 运行 | 本机未装 PostgreSQL，Docker 可用 | P1 数据库 |
| DEC-003 | demo/ 与 mvp/ 保留为 Python 原型参考，不作为正式代码 | 历史快速原型，与 plan.md 技术栈不一致 | 不纳入正式验收 |
| DEC-004 | D10/D11 设计文档缺失，标记为 BLOCKED，P7/P8 前补全 | 设计文档不在 docs/，按 plan.md 规则列补全任务 | P7/P8 前置 |
| DEC-005 | 严格串行执行（P0→P9），每阶段 ACCEPTED 才进下一阶段 | plan.md 3.1 阶段门禁 | 执行顺序 |
| DEC-006 | 设计文档索引存放 ROADMAP.md 的 D01~D11 对照表 | plan.md 要求建立文档索引 | 文档管理 |
| DEC-007 | Go 编译统一 CGO_ENABLED=0 | 本机 clang external-linker 产物缺 LC_UUID，net 包 cgo 触发该问题；控制面/Worker 无需 cgo | 构建方式 |
| DEC-009 | 模型接入走统一 Model Gateway，按「角色」路由，配置存 PostgreSQL | 依据《总体技术架构》§3.2（Model Gateway 独立服务，职责「模型路由和调用」）+ §9.4（所有模型调用统一经网关，支持「按任务选择不同模型」「不同厂商模型」「成本控制」）+ 技术栈 LiteLLM/OpenAI-compatible；模型切换不应影响 RSI Core 业务数据结构 | 模型层 |
| DEC-010 | 搜索算法优先级：**用户显式指定 > Meta-Optimizer 的 ACTIVE search_algorithm 策略 > 默认 grid**；用户不做选择（空/`auto`）时仍由 ACTIVE 策略决定 | 用户点的那一下是针对单个任务的显式指令，ACTIVE 策略是全局学出来的默认值，更具体的意图优先；同时把 `auto` 设为界面默认值，保证「不选」= 策略进化说话，Meta-Optimizer 不被削弱；覆盖发生时在任务事件流里点名被覆盖的 ACTIVE 值，避免静默绕过 | 搜索策略（P4-05） |
| DEC-011 | 搜索策略在界面上**降级为可折叠的「高级选项」**（默认 `auto`，折叠态只显示「候选由模型根据历史实验结果生成；规则采样仅在模型不可用时兜底。」），但**不删除**选择器 | 客户明确要求「降级为高级选项」而非移除：候选正常情况下由模型生成，搜索算法只在第③层（模型不可用→规则采样）生效，把它摆在主表单会误导用户以为「必须选一个算法」。保留选择器是因为 auto 与显式 grid/random 的语义差别真实存在（见 DEC-010） | 搜索策略（P4-05） |
| DEC-012 | 新增任务级「产出量上下限」配置：`generation_limits{candidates_per_round_min/max, hypotheses_min/max}`，默认 2~8 个候选/轮、2~4 条假设；**候选少于下限→规则采样补足**，**假设少于下限→重试一次**，两者都必须 emit；落库并随重跑/续跑沿用 | 客户要求「top-k 候选数可配置、假设数量上下限可配置，避免模型偷懒」。候选可补（规则采样是确定性机制，补出来的候选照样跑完整实验与评价），假设不可补（那是平台编造分析结论，违反 D02「不要臆造证据」）；只告警不处理则下限形同虚设，重试候选又太贵且不可靠 —— 详见 DEC-012 正文 | RSI Core 生成质量（P4-03/P4-05） |
| DEC-013 | Evaluator 的退化判定从固定 30% 阈值改为**统计显著判定**：Bootstrap（固定种子、10000 次）+ Welch t 检验交叉验证，结论不一致取更保守的一方；**不显著⇒PROMISING**；30% 阈值改为「最小实际效应量 5%」；矩阵路径用**用例内部方差传播**（不跨用例拼样本）；基线分布线程化到评价与检查点 | D02 §9.4 要求的欠账（代码注释原文写着「后续接入 Bootstrap CI 后收紧」）。固定阈值既不看待方差也不看待样本数：噪声大放过真退化、噪声小放过 29% 的退化。矩阵路径原实现 `StdDev=0` 把方差抹平，统计检验无从下手 —— 详见 DEC-013 正文 | Evaluator（P4-07）/ 报告可解释性 |
| DEC-014 | 「最小实际效应量」从全局常量 `minimalPracticalEffect=0.05` **下放到指标契约**：新增 `MetricSchema.PracticalEffectThreshold`（json `practical_effect_threshold,omitempty`），由 Adapter 为每个指标声明「相对变化达到多少才算实际有意义」；未声明回落平台缺省 `defaultPracticalEffect=5%`，且**回落这件事必须写进判定原因**（`阈值来源：平台缺省` / `阈值来源：指标声明`）。链路：`Manifest.PracticalEffects()` → `Goal.PracticalEffects`（副本，不改写出参）→ `Evaluate`；`judgeMetricChange` 多收一个 `practicalEffect` 参数（纯函数，不做查表）。`SignificanceAlpha=0.05` / `BootstrapResamples=10000` / `minRoundsForStatisticalVerdict=3` **明确不开放配置** | 客户问「硬编码都是可以配置的吗」，核查结论是**这一个必须下放**：原注释把「改代码重编译」当成扩展点，那是错的；且这个值是**指标级客观属性**（P99 延迟与吞吐的「有意义变化」不是一个量级），压成全平台数字在指标之间不可比。另外三个是客观约定/实现细节/已被别的旋钮覆盖，开放只会让用户配错且**静默**产出错误结论 —— 详见 DEC-014 正文 | Evaluator（P4-07）/ Adapter SDK（P2-01）/ 报告可解释性 |
| DEC-015 | 契约能力可实现性检查作为**独立读取投影**：按 Registry 选择的主 Adapter（领域优先）对 `CapabilityProfile` 做完整性与一致性校验，nil/缺项/非法/交叉矛盾 ⇒ `UNVERIFIED`，完整合法 ⇒ `VERIFIED`；该状态不参与 `AdmissionVerdict` 三态，GET 响应新增 `feasibility {status, reason}` 并接前端；`DetermineChangeType` 改用 `Effective*`、`ValidateHypothesis` 先分流未知/非法 | P2 的 `CapabilityProfile` 全 nil 使「可实现性」只能返回 UNVERIFIED（p2-design §3.3.3 / §10 R2）；零值 `""` ≠ `"NONE"` 会把 PARAMETER/CONFIG/RUNTIME 错误放行（假绿方向）。P2-fix1 补齐 10 个内置 Adapter 的十项分级，并把「可判定/不可判定」变成读取侧可展示的事实，与准入、冻结契约、行版本分离 | P2-fix1 / 契约页 / 假设校验；验收：`docs/governance/p2-fix1-acceptance-report.md` |
| DEC-016 | 治理 P4 用 (kind, id) 引用优化对象，P3 签名目标沿用 target_program_ids | 工作台注册键与数据库资源主键有不同语义，需要显式映射。现有程序目录继续管理程序生命周期 | 资源、执行协议、结果统计及前端。[设计](docs/governance/p4-object-abstraction.md) |

### DEC-015 治理 P2-fix1 的契约能力可实现性检查

契约 GET 根据 Registry 选择的主 Adapter（领域优先）独立投影能力声明的完整性与一致性。九个必填维度先读**原始值**（`""` 不等价于 `NONE`），Warmup 允许按生命周期推导后校验合法值；交叉校验复用 `ValidateCapabilityProfile`。该投影与行版本、冻结契约及候选准入分别计算，`UNVERIFIED` 不参与准入三态、不当 PASS。前端使用 `status` 选择能力徽标并展示 `reason`。施工与逐格证据见[施工报告](docs/governance/p2-fix1-implementation-report.md)；运行验收（11/11 程序、十维度变异、Chrome）见[验收报告](docs/governance/p2-fix1-acceptance-report.md)。JS 的程序级 once/serve 双模式投影与 Pulsar 六项窗口对账列为遗留。

### DEC-009 模型网关与按角色路由（补充设计，原文档留白）

**依据**：`docs/archive/superseded/总体技术架构、服务拆分与分布式部署设计.md` §3.2 服务清单（Model Gateway = 独立服务，职责「模型路由和调用」）、§9.4 模型网关（统一网关 + 模型路由 + 按任务选模型 + 成本控制）、`docs/archive/superseded/RSI 平台总体架构设计.md` 技术栈（LLM Gateway = LiteLLM / OpenAI-compatible）。

**决策**（用户拍板）：
1. 路由粒度 = **按角色分槽**（非只分「分析/编码」两类）。角色槽：`default` / `analyst` / `hypothesis` / `optimizer_param` / `optimizer_source` / `meta_optimizer` / `report`。
2. 配置载体 = **PostgreSQL**（`model_profiles` 表，每角色一行；`role` 唯一索引）。
3. 未配置的槽回退 `default`；全未配置则回退规则化搜索（不用 LLM）。

**约束**：
- `auth_token` 敏感字段不序列化（`json:"-"`）、不进日志、不进 API 响应。
- Agent 只依赖 `llm.Resolver` 接口取模型，不直接感知 DB/网关实现（模型切换不影响 RSI Core 业务数据结构，对齐 §9.4）。
- 网关缓存 DB 配置，变更后 `Refresh()` 失效。

### DEC-010 搜索算法优先级（用户选择 vs 策略进化）

**背景（真实缺陷）**：界面上让用户选 Grid / Random，但该选择只在「无模型 → 规则化 Engine」这条分支被读过；agent（LLM 多 Agent 自回归）路径从未读它，规则兜底用的是策略注册表里的 ACTIVE 策略。于是用户在界面上做的选择在真实主路径上不生效，且没有任何提示。同时 `search_strategy` / `rounds` 不落库，一键重跑会静默换回默认值。

**决策**：
1. 优先级 = 用户显式指定 > ACTIVE `search_algorithm` 策略 > 默认 grid，实现集中在 `optimizer.ResolveSearchStrategy` 一处，两条执行路径共用。
2. 协议层区分「显式选择」与「没偏好」：新增 `auto`（前端默认值）。空值归一化为 `auto`。只有显式 `grid` / `random` 才覆盖策略进化。
3. 未知策略值 → 入口返回错误（不静默回落 grid）。
4. 算法来源（用户选择 / 跟随 ACTIVE / 默认）与是否覆盖写入任务事件流。
5. `search_strategy`（及同一处丢失的 `rounds`）随任务落库，重跑与续跑沿用原参数。

**为什么不是「界面说明它只用于兜底」了事**：那样等于承认控件是装饰。`auto` 让两者都能表达，且默认行为仍然由策略进化驱动。

### DEC-011 搜索策略降级为「高级选项」（客户要求）

**背景（客户原话）**：「为啥会需要搜索算法，模型做了假设选 topk 不是模型选的吗」。答复：候选生成是三级降级链 —— ① agent 本地诊断（主路径）→ ② 直连模型 `CompleteJSON` → ③ `ruleFallback` 的 Grid/Random 规则采样；搜索算法只在第③层生效。客户随后指示：「降级为高级选项……说明 + 明确『只是兜底』」。

**决策**：
1. 搜索策略收进可折叠的「高级选项」（Ant Design `Collapse`），默认值仍是 `auto`。
2. 折叠态**只**显示一句固定文案：「候选由模型根据历史实验结果生成；规则采样仅在模型不可用时兜底。」（一字不多）
3. 展开后才出现 Radio 选择器 + 逐算法的真实行为说明 + 产出量上下限输入。
4. **不删除选择器**：客户说的是「降级」，不是「移除」；`auto` 与显式 `grid`/`random` 的语义差别真实存在（DEC-010）。
5. 折叠面板的标题写成「高级选项：搜索策略 / 每轮候选数 / 假设数量」—— 标题是控件的名字，不算说明文案，这样既守住「折叠态只显示一句话」，配置项也不会变成藏起来的开关。

### DEC-012 模型产出量上下限（防模型偷懒）

**背景（真实缺陷）**：
- 假设数量在提示词里**硬编码**为「请提出 2~4 条可验证的优化假设」，事后校验只有 `len == 0`；
- 候选数 `n` 会传给模型，但 `nonEmptyConfigs` 只看 `len > 0`，模型返回 1 个也算合格；
- 结果：模型返回「最省事但仍合法」的 1 条/1 个时，平台既不补、也不重试、也不提示。用户配的预算和产出量全部落空，且无从察觉。

**决策**：
1. 新增 `optimizer.GenerationLimits`：`candidates_per_round_min/max`（每轮候选数）、`hypotheses_min/max`（假设数）。默认 2~8 / 2~4。
2. 零值（= 未配置）归一化为默认值，入口（`controlplane.Runner.Create`）归一化一次；非法值（负数、下限 > 上限、超硬上限 64/16）**直接拒绝**，不静默纠正。
3. **候选少于下限 → 用规则采样补足，并 emit**。理由：
   - 只告警解决不了问题（下限形同虚设，「预算 40 实际测 8 个」照旧）；
   - 重试最贵且最不可靠（候选生成在 agent 路径上是一次完整本地诊断，只肯给 1 个的模型再问一遍大概率还是 1 个）；
   - 补足复用平台已有的确定性兜底机制（`ruleFallback`），补出来的候选走**完全相同**的 apply→benchmark→rollback→评价流程，不会被直接采纳；补了几个、用了哪个算法都写进事件流。
4. **假设少于下限 → 重试一次，仍不足则明确告知并继续**。理由：假设是「模型对瓶颈的解释」，平台自己拼一条就是编造分析结论（违反 D02「不要臆造证据」）；候选可以补（确定性、可复现），假设不能补。只重试一次是因为每次重试都是完整调用，且仍不足不该阻断任务（假设靠后续实验证伪）。
5. `candidates_per_round_min` **不抬高**每轮目标数（目标数是「预算 ÷ 轮数」的除法结果）：抬高会把多轮预算前移到第一轮，用户设的 3 轮迭代直接消失（例如预算 2、轮数 3 时目标数 1 → 抬到 2 = 第一轮就用完预算）。下限只体现为「模型不许比我们要的少」。
6. `candidates_per_round_max` 既收窄每轮目标数，也截断模型超量返回（Run 的候选循环内部不再检查剩余预算，模型一次返回 50 个会把「最多跑 N 次实验」这条承诺顶穿）。当「上限 × 轮数 < 总预算」时**提前 emit** 说明预算跑不满。
7. 四项配置随任务落库（`model.OptimizationTask` 新增 4 列），重跑/续跑沿用；事件流首行报出生效区间。

### DEC-013 Evaluator 用统计显著判定取代固定 30% 阈值（D02 §9.4）

**背景（代码里写着的欠账）**：`internal/optimizer/evaluator.go` 原注释：「MVP 用 30%（go-demo 的 CPU/内存指标量级小、噪声大，5% 会误判）；**后续接入 Bootstrap Confidence Interval 后收紧为统计显著判定（D02 §9.4）**」。原实现两处都不成立：
- 退化判定 `cand > base*(1+0.30)` 是**固定阈值**，不看方差、不看样本数 ⇒ 噪声大的指标放过真退化，噪声小的指标放过 29% 的退化；
- 「Statistical Confidence」只是 `if res.Rounds < 3 → PROMISING`，Rounds≥3 **一律 VALID**，从不问波动。

**客户拍板的三条**：① 区间重叠/不显著 → `PROMISING`（不是 VALID 也不是 REGRESSION，宁可多跑一轮也不下错结论）；② 矩阵模式的方差问题要**根本修**；③ Bootstrap 与 Welch t 检验**交叉验证**，结论不一致以**更保守**的为准。

**决策**：
1. 新增 `internal/optimizer/significance.go`：Bootstrap（非参数优先，缺原始样本时退参数化重采样）+ Welch t 检验 + 交叉验证。**固定种子**（`BootstrapSeed=20240617`，每次调用新建随机源）+ 10000 次重采样 ⇒ 同一份数据永远同一结论（可复现与 CI 稳定同样重要）。α=0.05 双侧。
2. **保守取舍**：两者都说显著才算显著；任一「无法判定」⇒ 整体无法判定（不猜）。规则抽成 `combineVerdicts` 单独测 —— 混在 `crossValidate` 里就无法构造「两种方法结论不一致」的用例来证伪取舍方向。
3. **不显著 → `PROMISING`**，reason 如实给出样本量、两法各自的区间/统计量与结论。统计显著且改善 → 继续后续步骤；显著且退化 → 看效应量。
4. **`regressionThreshold=0.30` 的角色变更**：它不是效应量门槛，而是**噪声挡板**（当时没有方差信息，只能靠「大得离谱」避误判）。噪声交给统计检验后，30% 只剩「实际效应量」这一个含义 —— 而把实际效应量定成 30% 是荒谬的（显著退化 29% 会被判 VALID 进 Pareto）。因此改名为 `minimalPracticalEffect = 0.05`：**统计显著 + 退化 ≥5% 才算 REGRESSION**；显著但 <5% 不判退化，但必须写进 reason（不许静默吞掉）。回答客户的原问题「统计显著但只退化 0.5% 算不算退化」：**不算** —— 0.5% 在压测复现性（容器调度 / CPU 频率漂移 / 客户端抖动）的量级之下，判退化等于用统计学的名义误杀正确候选。
5. **矩阵路径根本修**：`applyMatrixAggregate` 不再把聚合值当单样本（原实现 `Values=[聚合值], StdDev=0` 把方差抹平，统计检验无从下手）。改为把**各用例内部窗口方差传播**到聚合值：`Var(Σwᵢx̄ᵢ/Σwᵢ)=Σwᵢ²(sᵢ²/nᵢ)/(Σwᵢ)²`，等效样本数取各贡献用例 n 的**最小值**（保守），用 `MetricStats.Samples + StdDev` 表达（**不伪造 Values**：聚合值无法还原成窗口序列）。
6. **语义陷阱写进代码**：只有「同一测量条件内的重复采样」才是噪声。**跨用例取值分布不是噪声**（那是负载差异），拿它做检验会让任何候选都「显著」。worst_case 的分布直接取「产生聚合值的那个用例」，不做跨用例传播。
7. **样本不足不许假装统计**：n<2 ⇒ `PROMISING` + reason 说明「样本不足」；两侧方差均为 0（量化/截断指标）⇒ 判「无法判定」而不是判显著（零方差下的「显著」全是假的）。矩阵路径拿不到 n≥2 时如实标注，并由 optimizer 判样本不足。
8. **基线分布必须线程化**（否则新判定在真实路径上永远只是「样本不足」的空转）：`runBaseline` / `runBaselineForWithStats` 同时返回均值与每指标分布；`EvaluateWithBaselineStats` 接收它；**检查点新增 `baseline_stats`**（否则续跑后每个候选都退化成 PROMISING，而报告表面完全正常 —— 典型静默降级；旧检查点无该字段时 Run 显式 emit 告警）。

**代价与已知限制（必须写清，不许当成「已经严谨了」）**：
- n=3 时两种检验的**功效都很低**（Welch 自由度只有 2；非参数 Bootstrap 的可用信息只有 3 个取值的组合）。这是物理事实，不放宽判据去「让它好用」。两者依赖**同一批样本**，失效并不独立 —— 不能把「两个都做了」读成「结论很硬」。
- 直接后果：`PROMISING` 不进 Pareto 前沿（既有语义），所以噪声大的场景下 VALID 会变少、前沿可能变空。**「多跑一轮」目前没有实现**（见 TASKS.md P4-09），这是本决策已知的最大缺口。
- 5% 最小实际效应量是**一个可调常量**，不是测出来的数；需要按场景（CPU 秒 / P99 延迟 / 吞吐）细分时应另开决策。

### DEC-014 实际效应量门槛下放到指标契约（回答「硬编码都是可以配置的吗」）

**背景（客户的原始问题）**：客户问「硬编码都是可以配置的吗」。核查后只有**一个**该下放：
`minimalPracticalEffect = 0.05`。上一轮自己在 `evaluator.go` 里写的注释就是问题所在：

> 「需要更严/更松时改这一个常量即可（**唯一的扩展点**）。」

**「改代码重编译」不是扩展点** —— 能扩展的必须是不改代码就能变的东西。而且这个值是
**指标级客观属性**：P99 延迟的「有意义变化」和吞吐的「有意义变化」根本不是一个量级，
CPU 秒与内存分配也不是；压成一个全平台数字，等于用同一把尺子量噪声结构完全不同的指标，
结论在指标之间不可比。**「多大变化值得在意」也不可能由统计推断得出**：显著性回答
「差异是不是噪声」，效应量回答「差异值不值得在意」—— 同一 p 值，对延迟敏感的交易链路
与离线批处理会得到不同答案，因此只能由声明该指标的一方给。

**决策**：
1. `adapter.MetricSchema` 新增 `PracticalEffectThreshold float64`（json `practical_effect_threshold,omitempty`）。
   `omitempty` 保证**未声明时不改变既有 Manifest 的序列化结果**（前端/远端 worker 的
   external_manifest 不做严格 schema 校验也不会因为多一个键而炸）。
   同时**不加** `SignificanceAlpha` 之类的字段（理由见下面第 5 条）。
2. **0 / 未声明 = 回落平台缺省**，不是「任何变化都有意义」（那不可能正确：测量本身有噪声）。
   `defaultPracticalEffect = 0.05` 保留为平台缺省，注释改写成「缺省值」而不是「唯一扩展点」。
3. **链路**：`Manifest.PracticalEffects()`（只收录 >0 的声明）→ `Goal.PracticalEffects`
   （`map[string]float64`）→ `Evaluate` / `EvaluateWithBaselineStats` 按指标名解算
   （`Goal.practicalEffectFor`）。放 `Goal` 的理由：Goal 本来就是**评价契约**（D02 §3.4），
   挂在它上面不必改 `Evaluate*` 的签名（否则 controlplane / agent / replay / tests 里
   三十多个调用点全要跟着改，而它们的语义一个都没变）。
   用 `map[string]float64` 而不是 `adapter.MetricSchema` 的理由：**评价层不该认识 Adapter**。
   虽然 optimizer 已经 import 了 adapter（`BuildSpace` 吃 `ParameterSchema`），但让判定逻辑
   直接吃 adapter 类型会把依赖方向固化 —— 以后给「非 Adapter 来源的指标」（矩阵聚合、用户手工
   声明）配阈值就得再造一条路径。
4. **阈值来源必须可见（不静默降级）**：`judgeMetricChange` 多收一个 `practicalEffect{Threshold, Declared}`
   参数，verdict 的 reason 里带 `阈值来源：指标声明 20%` 或 `阈值来源：平台缺省 5%`；
   另在事件流首行 emit「指标实际效应量门槛：…」（`PracticalEffectsSummary`）。
   用户不该猜这个数是从哪来的 —— 这次改动的起因正是「用户不知道 5% 是谁定的」。
   `judgeMetricChange` 保持纯函数：**不在里面做 map 查找**（调用方解算好传进来），
   这样它能被单测穷举任意 `Significance × 门槛` 组合。
5. **三个「看起来该配、实际不该配」的，明确不动**（附判别标准：这个数是
   「客观约定/实现细节」还是「业务判断」）：
   - `SignificanceAlpha = 0.05`：统计学行业约定（95% 置信）。开放等于让用户配「你多怕犯第一类错误」，
     多数用户没能力判断；配错的后果是**静默**的（α→0.20 会让一批噪声被判成显著退化，
     报告/分类/事件流全部照常，只有结论悄悄错了）。真有「必须更严」的场景，正确做法是
     **加采样轮次**（缩小区间）而不是挪判决线。
   - `BootstrapResamples = 10000`：纯精度/耗时折中，抽样误差已压到 0.0015。用户无法用
     「我要 20000 次」表达任何业务意图，只能表达「我可以多等」。真正的不确定度来自 n=3 的样本本身。
   - `minRoundsForStatisticalVerdict = 3`：已被**任务级 `Rounds` 间接控制**（配 2 会让候选落 PROMISING，
     而不是偷偷判 VALID）。再开一个配置 = 两个旋钮控制同一件事，且冲突时（Rounds=5 而 minRounds=6）
     没有合理解释。同理 `BootstrapSeed` 也不开放：「可复现」不能变成「只要你配得和我一样就复现」。
6. **内置 Adapter 必须真的填值**（只加字段不填值 = 看起来支持配置、实际行为没变）：
   取值依据是**实测轮间噪声带**，规则为 `threshold = ceil(rel_sd / 5%) × 5%`
   （即取噪声带上方的第一个 5% 整数点）：
   - goadapter（`for i in $(seq 10); do go-demo --size=1000000; done`，n=10）：
     throughput rel_sd 18.5% ⇒ **20%**；latency_ms 17.5% ⇒ **20%**；cpu_seconds 8.8% ⇒ **10%**；
     memory_bytes 30.4%（2840/6040 两档跳变）⇒ **35%**
   - jsadapter（`node index.js --size=1000000`，n=10）：throughput 14.2% ⇒ **15%**；
     latency_ms 16.8% ⇒ **20%**；cpu_seconds 9.6% ⇒ **10%**；memory_bytes 10.0% ⇒ **10%**；
     wall_ms 5.1%（进程墙钟）⇒ **10%**

**代价与已知限制（不许当成「已经严谨了」）**：
- 实测的门槛是**噪声带下界**（「能不能分辨」），不是「值不值得在意」。业务可感知量级可能更高，
  这些数应当随用户反馈上调；测量未包含容器调度与压测客户端抖动 ⇒ 真实噪声更大，
  平台路径上的门槛不应低于这些值。
- 实测直接暴露了旧注释的一个错误断言：「5% 通常已是噪声带以上」。对 go/js 的全部指标，
  **5% 都在噪声带以下**（8.8%~30.4%）。也就是说平台缺省值偏激进，这也正是「必须能按指标覆盖」的实证。
- 只有 go/js 两个内置 Adapter 填了值；其余 Adapter（py/java/cpp/rust/php/csharp/pulsar/starrocks）
  仍是 0（回落缺省），它们的指标噪声结构尚未实测 —— 这是缺口，不是遗漏：未声明的指标会在
  reason / 事件流里如实标成「平台缺省」。

### DEC-014 补充｜第二轮实测：memory_bytes 上调到 50%，生效阈值进回放工件

**背景（客户复测后拍板）**：客户独立复现了上一轮的噪声测量，确认数据没编（js-demo n=5
throughput rel_sd 17.1% / latency 18.5%，与上一轮 n=10 的 14.2% / 16.8% 同量级）。
但 go-demo 的 `memory_bytes` 复测出**更高的**噪声带，暴露上一轮取值偏低。

**实测数据（两轮，取更差）**：

| 指标 | n=10（上一轮） | n=5（复测） | 生效阈值 |
|---|---|---|---|
| throughput | 18.5% | 17.1% | 20% |
| latency_ms | 17.5% | 18.5% | 20% |
| cpu_seconds | 8.8% | — | 10% |
| memory_bytes | 30.4% | **42.5%** | **50%**（原 35%） |

**决策**：
1. `goadapter` 的 `memory_bytes` 阈值 **0.35 → 0.50**。理由：0.35 **低于**复测的噪声带
   42.5%，它实际上是一个「拿噪声盖章」的数字。取值规则仍是「高于最差一次实测的噪声带」，
   50% 是该规则下客户拍板的值（按 5% 整数点机械取应为 45%，但见下条：双峰分布下
   45%/50% 无统计依据，宁可漏报不肯误报）。
2. **如实记录这个阈值的局限（已知缺陷，不是解决方案）**：`memory_bytes` 在 go-demo 上
   **只有两个取值** —— 2840 / 6040，相差 3200B ≈ 分配器整块粒度（3.1KB）的整数倍对齐，
   是**双峰分布**而非连续噪声。因此比例阈值只能压住噪声、**几乎无法区分真实退化**：
   一次值得在意的退化（2.8KB→5.9KB）与一次噪声跳变在数值上完全重合。
   正确方向是按分配块粒度做量化判定或换更小粒度的测量，记入 TASKS.md P4-11。
3. **生效阈值写进回放工件**（`replay.ReplayArtifact.PracticalEffects`，json `practical_effects`，
   与 `optimizer.Goal.PracticalEffects` / `optimizer.Report.PracticalEffects` 同名）。
   问题：阈值是运行时从 Adapter Manifest 派生的，Adapter 版本一变（有人改了 manifest 的阈值），
   同一个工件重放就会得出不同判定 —— 而回放存在的意义是「可复现地重放历史」。
4. **回放优先级**：工件记录的阈值 > 当前 Adapter 声明。实现为
   `Engine.SetPracticalEffectsPinned` + `Engine.resolvePracticalEffects`，来源在 reason /
   事件流里标成 **`阈值来源：回放工件记录`**（第三来源，既不是「指标声明」也不是「平台缺省」——
   用前两者描述历史快照都是假话）。
5. **缺失回落必须 emit**（不许静默）：老工件没有该字段时回落当前 Adapter 声明，
   并同时做三件事：写 `ReplayResult.Notices`、调 `ExecutorOpts.Emit`（生产装配到服务日志
   `[回放] task=... `）、结果标 `PracticalEffectsOrigin=manifest`。文案点明「可复现降级为可重跑」。
6. **报告也带出门槛**：`optimizer.Report.PracticalEffects` + controlplane `Report` DTO 的
   `practical_effects`，值是 `(*Goal).EffectivePracticalEffects()`（已记录值 ∪ 未记录指标的
   平台缺省）。原因：报告里的 Goal 是**用户原样提交**的（不含阈值），不给这份生效快照，
   「这批候选按什么门槛判的」就只存在于服务端日志里。
7. **用户端仍不开放声明**（写进 `Goal.PracticalEffects` 注释）：只有 Adapter 能声明；
   若将来开放需先定义 **用户 > Adapter > 缺省** 的优先级，并在 reason/事件流里区分三来源、
   对「用户值低于实测噪声带」emit 告警。这是**有意的选择**，不是遗漏。

**向后兼容**：字段 `omitempty`；老工件反序列化为 nil → 走回落路径并 emit，
判定与改造前完全一致（有专门的兼容用例，用老格式 JSON 直接反序列化验证）。

### DEC-014 补充｜回放降级告警从服务日志上到迭代结果与界面

**背景**：上一轮把「工件未记录门槛 → 回落当前 Adapter 声明」写进了 `ExecutorOpts.Emit`
（生产装配为 `log.Printf("[回放] task=…")`）。服务日志是**运维**的出口，不是**用户**的出口：
界面上只看到「已晋级 ACTIVE」，没人知道这次的影子对比其实是「用今天的手册重跑一遍」得出的。
回放降级不阻断流程（照样能晋级），因此它属于「全绿但是错」的失效，必须在用户能看到的
地方如实标出。

**决策**：
1. `controlplane.MetaIterationResult` 新增 `ReplayNotices []string`（json `replay_notices,omitempty`），
   文案复用 `replay.ReplayResult.Notices`，前缀任务号：`回放任务 <taskID>：…`。
   **命名理由**：与上游 `ReplayResult.Notices` 同名同义（同一条链路的不同视图），
   不用 `Warnings` 之类的强词 —— 它不是异常，是「结论可信度降级」的说明。
2. **去重键 = 任务号 + 说明原文**。有 ACTIVE 基线时同一任务会被回放两次（当前 + 候选），
   两遍产出逐字相同的说明；不去重会让「N 个任务 → 2N 条一样的字」，读起来像很多个问题。
   **不跨任务合并成「N 个任务已降级」**：任务号是用户回去补采工件的唯一线索，合并就丢掉了。
   输出按字节序排序（结果会落库、被前端展示、被测试断言，map 顺序不定 = 随机红灯）。
3. 落库：`model.MetaIteration` 新增 `ReplayNotices []string`（`jsonb;serializer:json`，与 `Config` 一致），
   AutoMigrate 补列；`recordIteration` 的「结果 → 行」平移抽成纯函数 `applyMetaResultToRow`
   以便直接断言（漏一个字段不会报错，只会让历史里少一列）。
4. 前端：`meta.go` 的结构由 `POST /meta/optimize` 直接返回，无需 DTO 转换；
   `web/src/api/types.ts` 补 `replay_notices?: string[]`，`MetaStrategiesPage` 在结果 Alert 内
   多渲染一层 warning（逐条列出）。`GET /meta/iterations` 直接返回 model 行，同样带该键。
5. 文案去掉开头的「回放工件」→「工件」：该说明现在会被嵌进「回放任务 <id>：…」，
   自带「回放」读成叠词。判定逻辑与既有断言（含「未记录生效门槛」子串）不变。

**向后兼容**：两处均 `omitempty`；无降级时载荷里不出现该键，老迭代记录读出为 nil
（有专门用例：老格式 JSON 反序列化 + `model.MetaIteration{}` 序列化都不出现该键）。

## 待决策项

- DEC-007：是否将 demo/ 与 mvp/ 从仓库移除（当前保留）。
- DEC-008：PostgreSQL 版本选择（默认 latest / 16）。
- ~~DEC-013-a：`minimalPracticalEffect` 是否要按指标类别分别设~~ → **已由 DEC-014 关闭**（下放到 `MetricSchema.PracticalEffectThreshold`，逐指标声明）。
- DEC-013-b：`PROMISING` 候选是否要「自动加采样轮次」再判（当前只标记，不加采样）。
- DEC-014-a：其余 8 个 Adapter（py/java/cpp/rust/php/csharp/pulsar/starrocks）的指标阈值
  尚未填值。pulsar/starrocks 是**领域指标**（topic 积压、compaction 等），噪声结构与语言
  Adapter 完全不同，需要单独一轮实测 —— 本轮按客户要求不填。
- DEC-014-b：`memory_bytes` 的双峰分布问题（见上第 2 条）是否需要改成「按分配块粒度量化判定」。待定。
