# P2-fix1 施工报告

2026-12-11。工作目录为 `/home/ubuntu/zmb/x/x1/xx/xx1/rsi-platform-p2-fix1`。以下位置均指本次工作树的源码。该目录的 `.git` 没有 HEAD，`git rev-parse HEAD` 返回 `fatal: not a git repository`，无法按提交定位。本轮仅静态阅读与写入，未运行构建、测试、格式化、集群或变异。

**状态为 🟡 进行中，待运行验收。** 后端已实现分级、严格检查及契约 GET 投影。前端已接入状态与原因。11 个不同程序的 VERIFIED 和逐项变异活性均为待执行判据。

> **施工后补记（2026-12-11）**：本报告的「未运行」均为**施工时点**事实。主理人已在验收对象 `f7df1cf` 上完成 build/vet/gofmt、单元与验收测试、前端测试、Chrome 有头取证、13 项独立变异及全量回归；结果与原始回执见 `docs/governance/p2-fix1-acceptance-report.md`。

## 1. 内置声明和逐格实现证据

每格下方是实现函数，链接指向相应工作树文件及行号。Rollback 为 NONE 的行另见表后关于可选回滚接口的证据。Warmup 的引号表示原始空串，箭头后是有效策略。

| Adapter | Build | Lifecycle | Params | Config | Source | Workload | Correctness | Rollback | Reconciliation | Warmup |
|---|---|---|---|---|---|---|---|---|---|---|
| go-adapter | `SOURCE`<br>[Build · source.go:211](../../internal/adapter/goadapter/source.go#L211) | `ONE_SHOT`<br>[Benchmark · goadapter.go:200](../../internal/adapter/goadapter/goadapter.go#L200) | `DECLARED`<br>[DiscoverParameters · goadapter.go:108](../../internal/adapter/goadapter/goadapter.go#L108) | `NONE`<br>[envOf · goadapter.go:324](../../internal/adapter/goadapter/goadapter.go#L324) | `WRITABLE`<br>[ApplyPatch · source.go:177](../../internal/adapter/goadapter/source.go#L177) | `INPUT_ARGS`<br>[runTarget · goadapter.go:248](../../internal/adapter/goadapter/goadapter.go#L248) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · goadapter.go:218](../../internal/adapter/goadapter/goadapter.go#L218) | `NONE`<br>[RollbackConfiguration · rollback.go:54](../../internal/adapter/rollback.go#L54) | `NONE`<br>[ObserveDependencyStatus · dependency.go:42](../../internal/adapter/goadapter/dependency.go#L42) | `"" → WARN_AND_CONTINUE`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| python-adapter | `SOURCE`<br>[Build · pyadapter.go:173](../../internal/adapter/pyadapter/pyadapter.go#L173) | `ONE_SHOT`<br>[Benchmark · adapter.go:156](../../internal/adapter/pyadapter/adapter.go#L156) | `DECLARED`<br>[DiscoverParameters · adapter.go:108](../../internal/adapter/pyadapter/adapter.go#L108) | `NONE`<br>[runPyDemo · adapter.go:200](../../internal/adapter/pyadapter/adapter.go#L200) | `WRITABLE`<br>[ApplyPatch · pyadapter.go:139](../../internal/adapter/pyadapter/pyadapter.go#L139) | `INPUT_ARGS`<br>[runPyDemo · adapter.go:200](../../internal/adapter/pyadapter/adapter.go#L200) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · adapter.go:167](../../internal/adapter/pyadapter/adapter.go#L167) | `NONE`<br>[RollbackConfiguration · rollback.go:54](../../internal/adapter/rollback.go#L54) | `NONE`<br>[ObserveDependencyStatus · dependency.go:32](../../internal/adapter/pyadapter/dependency.go#L32) | `"" → WARN_AND_CONTINUE`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| cpp-adapter | `SOURCE`<br>[Build · cppadapter.go:225](../../internal/adapter/cppadapter/cppadapter.go#L225) | `ONE_SHOT`<br>[Benchmark · cppadapter.go:380](../../internal/adapter/cppadapter/cppadapter.go#L380) | `NONE`<br>[parameterSchemas · parameters.go:34](../../internal/adapter/cppadapter/parameters.go#L34) | `NONE`<br>[runCppDemo · cppadapter.go:416](../../internal/adapter/cppadapter/cppadapter.go#L416) | `WRITABLE`<br>[ApplyPatch · cppadapter.go:196](../../internal/adapter/cppadapter/cppadapter.go#L196) | `INPUT_ARGS`<br>[runCppDemo · cppadapter.go:416](../../internal/adapter/cppadapter/cppadapter.go#L416) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · cppadapter.go:391](../../internal/adapter/cppadapter/cppadapter.go#L391) | `NONE`<br>[RollbackConfiguration · rollback.go:54](../../internal/adapter/rollback.go#L54) | `NONE`<br>[ObserveDependencyStatus · dependency.go:33](../../internal/adapter/cppadapter/dependency.go#L33) | `"" → WARN_AND_CONTINUE`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| java-adapter | `SOURCE`<br>[Build · javaadapter.go:212](../../internal/adapter/javaadapter/javaadapter.go#L212) | `ONE_SHOT`<br>[Benchmark · javaadapter.go:368](../../internal/adapter/javaadapter/javaadapter.go#L368) | `NONE`<br>[parameterSchemas · parameters.go:32](../../internal/adapter/javaadapter/parameters.go#L32) | `NONE`<br>[runJavaDemo · javaadapter.go:404](../../internal/adapter/javaadapter/javaadapter.go#L404) | `WRITABLE`<br>[ApplyPatch · javaadapter.go:183](../../internal/adapter/javaadapter/javaadapter.go#L183) | `INPUT_ARGS`<br>[runJavaDemo · javaadapter.go:404](../../internal/adapter/javaadapter/javaadapter.go#L404) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · javaadapter.go:379](../../internal/adapter/javaadapter/javaadapter.go#L379) | `NONE`<br>[RollbackConfiguration · rollback.go:54](../../internal/adapter/rollback.go#L54) | `NONE`<br>[ObserveDependencyStatus · dependency.go:31](../../internal/adapter/javaadapter/dependency.go#L31) | `"" → WARN_AND_CONTINUE`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| js-adapter | `SOURCE`<br>[Build · build.go:27](../../internal/adapter/jsadapter/build.go#L27) | `ONE_SHOT`<br>[Benchmark · jsadapter.go:349](../../internal/adapter/jsadapter/jsadapter.go#L349) | `DECLARED`<br>[DiscoverParameters · jsadapter.go:152](../../internal/adapter/jsadapter/jsadapter.go#L152) | `NONE`<br>[newRunSpec · run.go:233](../../internal/adapter/jsadapter/run.go#L233) | `WRITABLE`<br>[ApplyPatch · source.go:248](../../internal/adapter/jsadapter/source.go#L248) | `INPUT_ARGS`<br>[execute · run.go:436](../../internal/adapter/jsadapter/run.go#L436) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · jsadapter.go:362](../../internal/adapter/jsadapter/jsadapter.go#L362) | `NONE`<br>[RollbackConfiguration · rollback.go:54](../../internal/adapter/rollback.go#L54) | `NONE`<br>[ObserveDependencyStatus · dependency.go:31](../../internal/adapter/jsadapter/dependency.go#L31) | `"" → WARN_AND_CONTINUE`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| csharp-adapter | `SOURCE`<br>[Build · build.go:58](../../internal/adapter/csharpadapter/build.go#L58) | `ONE_SHOT`<br>[Benchmark · csharpadapter.go:524](../../internal/adapter/csharpadapter/csharpadapter.go#L524) | `DECLARED`<br>[DiscoverParameters · csharpadapter.go:184](../../internal/adapter/csharpadapter/csharpadapter.go#L184) | `FILE`<br>[writeRuntimeConfig · parameters.go:448](../../internal/adapter/csharpadapter/parameters.go#L448) | `WRITABLE`<br>[ApplyPatch · source.go:208](../../internal/adapter/csharpadapter/source.go#L208) | `INPUT_ARGS`<br>[runTarget · build.go:277](../../internal/adapter/csharpadapter/build.go#L277) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · csharpadapter.go:537](../../internal/adapter/csharpadapter/csharpadapter.go#L537) | `SNAPSHOT`<br>[RollbackConfig · csharpadapter.go:263](../../internal/adapter/csharpadapter/csharpadapter.go#L263) | `NONE`<br>[ObserveDependencyStatus · dependency.go:31](../../internal/adapter/csharpadapter/dependency.go#L31) | `"" → WARN_AND_CONTINUE`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| php-adapter | `SOURCE`<br>[Build · build.go:24](../../internal/adapter/phpadapter/build.go#L24) | `ONE_SHOT`<br>[Benchmark · phpadapter.go:495](../../internal/adapter/phpadapter/phpadapter.go#L495) | `DECLARED`<br>[DiscoverParameters · phpadapter.go:177](../../internal/adapter/phpadapter/phpadapter.go#L177) | `NONE`<br>[iniOverrides · ini.go:152](../../internal/adapter/phpadapter/ini.go#L152) | `WRITABLE`<br>[ApplyPatch · source.go:174](../../internal/adapter/phpadapter/source.go#L174) | `INPUT_ARGS`<br>[newRunSpec · run.go:158](../../internal/adapter/phpadapter/run.go#L158) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · phpadapter.go:508](../../internal/adapter/phpadapter/phpadapter.go#L508) | `SNAPSHOT`<br>[RollbackConfig · phpadapter.go:224](../../internal/adapter/phpadapter/phpadapter.go#L224) | `NONE`<br>[ObserveDependencyStatus · dependency.go:31](../../internal/adapter/phpadapter/dependency.go#L31) | `"" → WARN_AND_CONTINUE`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| rust-adapter | `SOURCE`<br>[Build · build.go:55](../../internal/adapter/rustadapter/build.go#L55) | `ONE_SHOT`<br>[Benchmark · rustadapter.go:546](../../internal/adapter/rustadapter/rustadapter.go#L546) | `DECLARED`<br>[DiscoverParameters · rustadapter.go:178](../../internal/adapter/rustadapter/rustadapter.go#L178) | `FILE`<br>[applyCargoProfileToFile · cargotoml.go:397](../../internal/adapter/rustadapter/cargotoml.go#L397) | `WRITABLE`<br>[ApplyPatch · source.go:325](../../internal/adapter/rustadapter/source.go#L325) | `INPUT_ARGS`<br>[runTarget · rustadapter.go:807](../../internal/adapter/rustadapter/rustadapter.go#L807) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · rustadapter.go:558](../../internal/adapter/rustadapter/rustadapter.go#L558) | `SNAPSHOT`<br>[RollbackConfig · rustadapter.go:272](../../internal/adapter/rustadapter/rustadapter.go#L272) | `NONE`<br>[ObserveDependencyStatus · dependency.go:32](../../internal/adapter/rustadapter/dependency.go#L32) | `"" → WARN_AND_CONTINUE`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| starrocks-adapter | `NONE`<br>[connect · starrocks.go:98](../../internal/adapter/starrocks/starrocks.go#L98) | `LONG_RUNNING`<br>[HealthCheck · starrocks.go:463](../../internal/adapter/starrocks/starrocks.go#L463) | `DISCOVERABLE`<br>[DiscoverParameters · starrocks.go:164](../../internal/adapter/starrocks/starrocks.go#L164) | `API`<br>[setBEConfig · component.go:295](../../internal/adapter/starrocks/component.go#L295) | `NONE`<br>[connect · starrocks.go:98](../../internal/adapter/starrocks/starrocks.go#L98) | `REQUEST_STREAM`<br>[benchmarkStatic · starrocks.go:508](../../internal/adapter/starrocks/starrocks.go#L508) | `OUTPUT_COMPARE`<br>[ValidateCorrectness · starrocks.go:541](../../internal/adapter/starrocks/starrocks.go#L541) | `SNAPSHOT`<br>[RollbackConfig · component.go:218](../../internal/adapter/starrocks/component.go#L218) | `NONE`<br>[ValidateData · component.go:283](../../internal/adapter/starrocks/component.go#L283) | `"" → BLOCK_ON_NOT_READY`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |
| pulsar-adapter | `NONE`<br>[connect · pulsar.go:70](../../internal/adapter/pulsar/pulsar.go#L70) | `LONG_RUNNING`<br>[waitBrokerReady · component.go:260](../../internal/adapter/pulsar/component.go#L260) | `DISCOVERABLE`<br>[DiscoverParameters · pulsar.go:120](../../internal/adapter/pulsar/pulsar.go#L120) | `API`<br>[ApplyBrokerConfig · component.go:303](../../internal/adapter/pulsar/component.go#L303) | `NONE`<br>[connect · pulsar.go:70](../../internal/adapter/pulsar/pulsar.go#L70) | `REQUEST_STREAM`<br>[Benchmark · pulsar.go:186](../../internal/adapter/pulsar/pulsar.go#L186) | `BEHAVIORAL`<br>[ValidateCorrectness · pulsar.go:244](../../internal/adapter/pulsar/pulsar.go#L244) | `SNAPSHOT`<br>[RollbackConfig · component.go:439](../../internal/adapter/pulsar/component.go#L439) | `NONE`<br>[ValidateMessageIntegrity · component.go:83](../../internal/adapter/pulsar/component.go#L83) | `"" → BLOCK_ON_NOT_READY`<br>[EffectiveWarmupPolicy · warmup.go:84](../../internal/adapter/warmup.go#L84) |

### 取值边界

- **Go。** `benchmark.Engine.RunBenchmark` 的采样循环调用 `a.Benchmark(actx)`。`GoAdapter.Benchmark` 向沙箱传 `-mode=bench`，`CollectMetrics` 和缺省正确性检查传 `-mode=once`，每次等待结构化输出。独立的 `Start` 可以启动 `-mode=serve`。这解释了表中的 ONE_SHOT、INPUT_ARGS 与推导预热。源码候选可以由 `GoAdapter.Build` 编译到临时二进制并更新运行入口，因此 Build 为 SOURCE。
- **语言参数与配置。** C++、Java 的 `DiscoverParameters` 能返回静态负载大小 `size`，各自 `parameters.go` 的 `parameterSchemas` 明确返回 nil，`loadDimensions` 将 size 用作输入规模。其余语言的 `DiscoverParameters` 返回已声明的 schema。env、命令行参数、PHP 的 `-d` 都在启动子进程时注入。Config 的 FILE / API 分别要求写配置文件或调用目标的运行时配置 API。C# 写 runtimeconfig.json，Rust 写 Cargo.toml。PHP 的配置回滚只恢复内存快照，临时 serve 配置的生命周期另由 serve 句柄管理。
- **语言源码与正确性。** 八个语言包均有读取并落盘的 `ApplyPatch`。Python 的构建执行 `py_compile`，PHP 的构建包含依赖准备、Composer 自动加载与入口语法检查。表中 OUTPUT_COMPARE 的证据来自各 `ValidateCorrectness` 的结构化结果、checksum 或 output hash；带用户检查契约时有对应的契约分支。
- **回滚。** `RollbackConfiguration` 通过 `ConfigRollbacker` 调用 Adapter 的恢复实现。Go、Python、C++、Java、JS 的 `ApplyConfiguration` 合并候选上下文，由下一次调用注入启动参数；这五个包没有配置快照恢复或版本切回方法。`TestBuiltinCapabilityProfiles` 同时断言内置 SNAPSHOT 声明与实际接口实现对应。其余五个 Adapter 的恢复入口见表。对前五个，`Blockers()` 按现有语义会列出 `BLOCKED_MISSING_ROLLBACK`，完整且合法的 NONE 仍可取得声明检查的 VERIFIED。
- **JS 两种实际路径。** `js-adapter` 的 `Benchmark` 调 `execute(runModeBench)`，表中记录这条默认采样路径。`js-serve-demo` 另有带 runtime/client 的程序声明；`benchmark.ResolveEvalMode` 根据程序环境和负载驱动选择 serve，`jsadapter.Start` 委托 `StartServe` 执行 HTTP 就绪探测。两程序共享一个静态 Manifest，GET 展示其完整性。程序级实际运行方式仍由现有分派给出。
- **外部集群。** StarRocks 连接 SQL/HTTP 端点，`HealthCheck` 检查 FE 与存活 BE，`Benchmark` 发查询/写入，`ValidateCorrectness` 比对行数和解析解。FE SQL / BE HTTP 的原值快照经 `component.RollbackConfig` 按作用域恢复。Pulsar 连接外部 Broker；`waitBrokerReady` 轮询就绪，`ApplyBrokerConfig` 读回原值再下发，`RollbackConfig` 恢复。消息 token 与序号验证支持 BEHAVIORAL。两个领域 Adapter 的负载均面向已运行服务，源码与制品构建没有经过这些 Adapter。
- **六项对账。** 语言包的 `ObserveDependencyStatus` 返回纯计算观测。StarRocks 的数据核验对比聚合结果，另有 FE/BE 依赖探测。Pulsar 有生产/消费序号核验、速率和积压观测。两者均未产出同一窗口的 produced、accepted、rejected、queued、completed、failed 及收支核对，所以能力栏记 NONE。领域依赖健康与消息完整性有各自的原有检查入口。六项的定义见 [baseline-job §7.3](../design/baseline-job.md#73-六项对账定义与一致性规则)。
- **预热。** 十个声明显式选择 `WarmupModeUnspecified`，序列化时按既有 omitempty 省略。现有实现由 `EffectiveWarmupPolicy` 根据 Lifecycle 推导，保留 `warmup.CapabilityOf` 对策略来源的区分。ONE_SHOT 推导 WARN_AND_CONTINUE，LONG_RUNNING 推导 BLOCK_ON_NOT_READY。

## 2. 检查契约与调用点

`internal/adapter/capability_feasibility.go` 的纯函数 `func CheckCapabilityFeasibility(m *Manifest) CapabilityFeasibility` 与既有 Mode 定义、校验器同包。没有注册表、数据库或执行环境依赖。按以下次序返回首个原因。

| 输入 | status | reason |
|---|---|---|
| nil Manifest | UNVERIFIED | 缺少 Adapter Manifest |
| nil Profile | UNVERIFIED | 未声明 CapabilityProfile |
| 九个必填维度存在空串 | UNVERIFIED | 如 `Rollback 未声明`，按表中维度顺序定位 |
| 非空非法枚举，含 Warmup | UNVERIFIED | 复用 `ValidateCapabilityProfile` 的原始错误，含字段、非法值和允许值 |
| 生命周期与负载组合非法，或 Manifest 旧能力/分级与 Profile 相矛盾 | UNVERIFIED | 复用交叉校验原因，点名冲突维度 |
| 九项显式合法，Warmup 空串或合法，组合与 Manifest 一致 | VERIFIED | Adapter 能力分级声明完整且一致 |

`Registry.CapabilityFeasibility` 调用现有 `Resolve`，读取 `Primary.Describe()`（领域优先）。无法解析时给出 UNVERIFIED 和原始解析原因。`ValidateHypothesis` 的既有入参是值，缺省能力在这里表现为零值 Profile。该调用点先检查完整声明，遇到未知或非法时返回假设校验码 `CAPABILITY_UNVERIFIED` 和维度原因，随后才可调用 `DetermineChangeType`。后者用 Effective 访问器和显式能力取值判断具体变更。读取原始 Manifest 时，nil 在转换成值之前就由纯函数分流。该状态仅用于能力展示与假设可物化性检查，准入判定仍由现有 P2 入口产生。

## 3. 改动文件

- Adapter 声明位于 `internal/adapter/` 下的 `goadapter/goadapter.go`、`pyadapter/adapter.go`、`cppadapter/cppadapter.go`、`javaadapter/javaadapter.go`、`jsadapter/manifest.go`、`csharpadapter/csharpadapter.go`、`phpadapter/manifest.go`、`rustadapter/manifest.go`、`starrocks/starrocks.go`、`pulsar/pulsar.go`。
- 后端检查与接线为 `internal/adapter/capability_feasibility.go`、`internal/controlplane/{resolve,evolution_handler,hypothesis_validation}.go`。
- 后端测试为 `internal/adapter/capability_feasibility_test.go`、`internal/adapter/bootstrap/bootstrap_test.go`、`internal/controlplane/{hypothesis_validation,evolution_handler}_test.go`、`tests/program_capability_feasibility_test.go`。
- 前端为 `web/src/api/types.ts`、`web/src/pages/projects/{evolutionAdmission.ts,ProgramPage.tsx}`、`web/tests/evolutionAdmission.test.ts`。
- 计划/状态与决策为 `docs/development/global-development-plan.md` §0.1、§2，`TASKS.md`、`ROADMAP.md`、`DECISIONS.md` 及本报告。

## 4. 测试与独立变异落点

以下是源码中的用例与预期判别力。运行、变异及红绿配对均未运行。十个子用例均有各自的显式 `t.Run`，共同基线是九项均显式 NONE 的合法声明，以免另一个维度的交叉校验掩盖漏检。

| `TestCapabilityFeasibilityDimensions/` 子用例 | 单一字段输入 | 对应必填项 | 对应词表检查 |
|---|---|---|---|
| Build | `""`、`"INVALID"` | [`{"Build", string(p.Build)}`](../../internal/adapter/capability_feasibility.go#L30) | [`validateBuildMode(p.EffectiveBuild())` · 306](../../internal/adapter/capability_profile.go#L306) |
| Lifecycle | `""`、`"INVALID"` | [`{"Lifecycle", string(p.Lifecycle)}`](../../internal/adapter/capability_feasibility.go#L31) | [`validateLifecycleMode(p.EffectiveLifecycle())` · 309](../../internal/adapter/capability_profile.go#L309) |
| Params | `""`、`"INVALID"` | [`{"Params", string(p.Params)}`](../../internal/adapter/capability_feasibility.go#L32) | [`validateParamsMode(p.EffectiveParams())` · 312](../../internal/adapter/capability_profile.go#L312) |
| Config | `""`、`"INVALID"` | [`{"Config", string(p.Config)}`](../../internal/adapter/capability_feasibility.go#L33) | [`validateConfigMode(p.EffectiveConfig())` · 315](../../internal/adapter/capability_profile.go#L315) |
| Source | `""`、`"INVALID"` | [`{"Source", string(p.Source)}`](../../internal/adapter/capability_feasibility.go#L34) | [`validateSourceMode(p.EffectiveSource())` · 318](../../internal/adapter/capability_profile.go#L318) |
| Workload | `""`、`"INVALID"` | [`{"Workload", string(p.Workload)}`](../../internal/adapter/capability_feasibility.go#L35) | [`validateWorkloadMode(p.EffectiveWorkload())` · 321](../../internal/adapter/capability_profile.go#L321) |
| Correctness | `""`、`"INVALID"` | [`{"Correctness", string(p.Correctness)}`](../../internal/adapter/capability_feasibility.go#L36) | [`validateCorrectnessMode(p.EffectiveCorrectness())` · 324](../../internal/adapter/capability_profile.go#L324) |
| Rollback | `""`、`"INVALID"` | [`{"Rollback", string(p.Rollback)}`](../../internal/adapter/capability_feasibility.go#L37) | [`validateRollbackMode(p.EffectiveRollback())` · 327](../../internal/adapter/capability_profile.go#L327) |
| Reconciliation | `""`、`"INVALID"` | [`{"Reconciliation", string(p.Reconciliation)}`](../../internal/adapter/capability_feasibility.go#L38) | [`validateReconciliationMode(p.EffectiveReconciliation())` · 330](../../internal/adapter/capability_profile.go#L330) |
| Warmup | `"INVALID"` | 允许空串 | [`if !IsValidWarmupMode(p.Warmup)` · 335](../../internal/adapter/capability_profile.go#L335) |

其他用例及其验收对象如下。

| 层次 / 用例 | 判据 | 结果 |
|---|---|---|
| 单元 `TestCapabilityFeasibility` / `TestCapabilityFeasibilityJSON` | nil、单项缺失、非法、跨声明矛盾、完整、显式或推导 Warmup；线格式仅 status / reason | 未运行 |
| 内置单元 `TestBuiltinCapabilityProfiles` | 每个 ID 的十维取值、两种 Validate、快照恢复接口 | 未运行 |
| 假设单元 `TestDetermineChangeTypeUnknownMode` / `TestHypothesisDivertsUnverifiedProfile` | PARAMETER / CONFIG / RUNTIME 的零值和非法值；即使目标维度合法，其他维度缺失/非法仍须先分流 | 未运行 |
| 真实注册验收 `TestBuiltinProgramCapabilityFeasibility` | 注册 10 个真实实例，名称/接口合法，装配领域程序。精确 11 个程序 ID，unique 11，各自选中声明的主 Adapter 且 VERIFIED | 未运行 |
| GET 集成 `TestEvolutionContractGETCapabilityFeasibility` | 同语言的程序分别命中有分级的语言 Adapter 和无 Profile 的领域 Adapter；读 HTTP 输出中的状态与原因 | 未运行 |
| T19 前端 `web/tests/evolutionAdmission.test.ts` | 实际组件展示 VERIFIED、UNVERIFIED 与原因、缺字段保守回退；未声明标记、拒绝与独立候选判定继续覆盖 | 未运行 |

## 5. 对外契约

`GET /api/v1/programs/:id/evolution-contract` 的成功响应新增顶层 `feasibility` 对象，消费方是项目页 `EvolutionContractDetails`。其中 `status: "VERIFIED" | "UNVERIFIED"` 由 `contractBadges` 选择徽标，`reason: string` 在徽标旁直接展示。新增字段位于读取投影，契约正文、冻结 Hash、行版本、写接口、准入响应及 HTTP 状态码沿用原有协议。前端已同步，兼容旧 GET 与 PUT 响应省略该对象。各 Manifest 原有可选 `capability_profile` 字段现在对内置 Adapter 有值。

## 6. 验证状态

后端开发与前端接线均已写入。Go build、Go 测试（含 DB / 真实注册）、vet、gofmt、前端构建及测试、浏览器、治理守卫、变异对照均**未运行**。原始运行输出、`=== RUN` 计数、定时执行记录均无。测试在各包以及已有前端脚本 `test:evolution-admission` 中可发现，本轮不签发 ACCEPTED。

M6 的前置核对以 §2 当前状态列为准。P2 已 ACCEPTED；P2-R16 行里仍含历史 🟡 文本，其本项已完成。P2-fix2 已并入 P2。P3 的候选协议消费本项，P4 的对象抽象、P5 的知识库、P6 的分层冻结均是后续任务。

## 7. 决策请求与遗留

- 如需按程序呈现 JS 在 once / serve 下不同的 Lifecycle、Workload 与 Warmup，请主理人决定是否另立程序级投影。当前 Adapter 级字段只能记录一个模式。
- 如需把 Pulsar 的收发完整性单独作为对账等级，请主理人决定是否扩展词表，或为六项窗口核对另立实现任务。当前六项的产出条件和依据见 §1。
- 构建、测试和独立变异的运行证据待补。本轮工作目录无可读取的 Git 提交标识。
