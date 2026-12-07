# P1a 可实现规格：`internal/adapter/` 顶层去产品化

> 状态：**可实现规格**（架构师 高见远，2026-12-08）
> 适用分支：`feat/p1a-adapter-top-level`
> 效力：本文是 P1a 的**唯一施工依据**。与本文冲突的实现，以本文为准。
> 上游：`docs/governance/p1-pre-batch-inventory.md`（范围依据，尤其 §3 / §5.1 / §8 的 S1、S2）、`docs/governance/p7a-design.md`（守卫判定规则）、`docs/architecture/platform-positioning.md` §10.1 §10.2、`AGENTS.md`。

---

## 0. 已完成的自查（写规格前实际跑过的验证）

### 0.1 我验证过的符号与行号

| 引用对象 | 验证方式 | 结论 |
|---|---|---|
| `internal/adapter/component.go` | `Read` 全文（62 行） | L14 `StarRocksComponentAdapter`、L38 `PulsarComponentAdapter`；方法集确为产品结构（`GetBEConfigs` / `CollectCompactionMetrics` / `CollectQueryProfile` / `ApplyBEConfig` / `ValidateData` / `RollbackConfig`；`GetBrokerConfig` / `CollectPublishMetrics` / `CollectConsumeMetrics` / `CollectBacklogMetrics` / `ValidateMessageIntegrity` / `ValidateRecovery` / `ApplyBrokerConfig` / `RollbackConfig`） |
| 两个接口的**全部**消费者 | `grep -rn "StarRocksComponentAdapter\|PulsarComponentAdapter" --include="*.go" .` | **只有 3 处代码消费点**：`internal/controlplane/component.go`（L47/51/52/58/79/83/87/91/95/100/103/110/114/118/122/126/130/134/144/152/164/167）、`internal/replay/executor.go`（L452/455）；其余命中是注释与 `internal/governance` / `scripts/prototype` 的说明文字 |
| `internal/controlplane/component.go` | `Read` 全文（170 行） | L19 `DomainCapabilities`、L42 `supportsDomainOp`、L68 `InvokeDomainOperation`、L143 `callStarRocks`、L151 `callPulsar`、L163 `restoreComponentConfig` |
| `internal/controlplane/component.go` 的 C1=38 是否**全部**是这两个接口 | 逐行核对上述 22 处 + `grep` 命中 | **是**。文本命中 42 处（`StarRocksComponentAdapter` 13 / `PulsarComponentAdapter` 15 / `callStarRocks` 6 / `callPulsar` 8），其中 4 处在注释里（L6、L18 各含两个符号名）⇒ **C1 = 42 − 4 = 38**，与守卫数字吻合；没有一处属于别的主题 |
| `internal/replay/executor.go` | `sed -n '440,470p'` | L451 `restoreComponentConfig`，L452/455 两处类型断言；**不在** corehygiene 扫描范围（见 0.2 第 4 条） |
| `internal/controlplane/component_test.go` | `Read` 全文（83 行） | L59 `TestSupportsDomainOpDispatch` 断言**跨产品负例**：L69 `starrocks` 不支持 `collect_backlog_metrics`、L80 `pulsar` 不支持 `get_be_configs`。**这是本设计最硬的一条约束**（见 §2.4） |
| 上述 4 条测试当前状态 | `go test ./internal/controlplane -run 'TestDomainCapabilities\|TestSupportsDomainOpDispatch' -v` | 4 条全 PASS（`TestDomainCapabilitiesStarRocks` / `Pulsar` / `DemoNil` / `TestSupportsDomainOpDispatch`） |
| `internal/adapter/manifest.go` | `Read` 全文（394 行） | L98–109 `DomainOperation{Name, Capability, Label, Description}`；L140–141 `Manifest.DomainOperations`；L312–339 已有 `SupportsCapability` / `SupportsLanguage` / `SupportsInterface` |
| 能力唯一源原则 D4 | `sed -n '40,60p' internal/model/adapter_registry.go` | L47–49 原文：「能力唯一源原则（决策 D4）：Manifest.Capabilities / DomainOperations 是唯一能力事实源」 |
| `starrocks` / `pulsar` 的 `DomainOperations` 声明 | `sed -n '760,820p' starrocks/starrocks.go`、`sed -n '465,520p' pulsar/pulsar.go` | starrocks 6 项（`get_be_configs`/`collect_compaction_metrics`/`collect_query_profile`/`apply_be_config`/`validate_data`/`rollback_config`）、pulsar 8 项；**每项都带 `Capability:` 字段** |
| 两个产品的方法实现位置 | `grep -rn "func (a \*Adapter) \(GetBEConfigs\|...\)"` | `starrocks/component.go`:32/48/67/105/189/254；`pulsar/component.go`:20/33/49/65/83/120/303/432 |
| `Describe()` 是否已缓存 | `grep -n "func (a \*Adapter) Describe"` | `starrocks/starrocks.go:95`、`pulsar/pulsar.go:67` 均为 `return a.manifest`（已缓存，无分配） |
| 接口定义在 `adapter` 包的**先例论证** | `sed -n '1,60p' internal/adapter/dependency.go` | L8–28 原文给出完整论证：契约定义在本包 + 实现方写 `var _ adapter.DependencyObserver = (*Adapter)(nil)` ⇒ 漏实现编译不过 |
| 编译期断言先例 | `grep -rn "var _ adapter\." internal/adapter/` | `rustadapter/verify.go:44`、`csharpadapter/verify.go:87`、`phpadapter/verify.go:59`、`starrocks/verify.go:52`、`pulsar/verify.go:38` |
| `Manifest.Interfaces` 是否需要同步 | `grep -rn "SupportsInterface" .` | 只有 `jsadapter_test.go:112` / `phpadapter_test.go:126` 消费；starrocks/pulsar 的 manifest **不声明** `Interfaces` ⇒ 无需同步 |
| HTTP 契约点 | `sed -n '905,935p' cmd/rsi-web/main.go` | L908 `api.POST("/programs/:id/component/:op")`、L919 `reg.InvokeDomainOperation(id, op, req.Config)`、L920–923 错误体 `gin.H{"error": …}` + 400 |
| 前端是否依赖错误文案 | `grep -rn "不支持 StarRocks\|领域能力" web/src/` + `sed -n '295,330p' web/src/api/client.ts` | `client.ts:312-316` 只有 `invokeComponentOp` 的类型 `ComponentOpResult`；`ProgramPage.tsx:322/324` 只消费 `c.available`（bool）与 `c.label` ⇒ **不依赖任何文案** |
| 守卫扫描范围 | `sed -n '1,80p' internal/governance/corehygiene/naming.go` | `checkedPackages`(10 项) + `checkedFlatDirs=["internal/adapter"]`；`internal/replay` **不在**清单内；`exemptDirs` 含 `tests` |
| 依赖边起点口径 | `sed -n '227,380p' internal/governance/corehygiene/deps.go` | 边起点来自 `corePackages(root,cfg)`（L236），即 `cfg.Packages` 的递归结果 ⇒ `tests/` 不可能成为 Core 边起点 |
| `prod` 边是唯一立即 FAIL 的类别 | `grep -n "prod 立即 FAIL" internal/governance/corehygiene/deps.go` | **L17**：`面板用红/橙 Tag 区分（prod 立即 FAIL，test 是迁移目标）` |
| `TargetRejection` 的真实产生点 | `grep -rn "NewTargetRejection" --include="*.go" .` + `sed -n '260,300p' starrocks/component.go` + `sed -n '119,150p' starrocks/fe_console.go` | 3 处，**且与 `target_rejection.go:33-38` 的注释略有出入**：`starrocks/component.go:279`（`setBEConfig` 内）、`starrocks/fe_console.go:146`（`feSetFailure`，由 `mysqlFEConsole.Set` 调用 —— 注释里写的是 `mysqlFEConsole.Set`，实际构造点在它调用的辅助函数里）、`pulsar/pulsar.go:400`（`post` 内） |
| `.github` / `scripts` 是否按子测试名过滤 | `grep -rn "pulsar：" .github/ scripts/` | **0 命中** ⇒ §3.2.1 改 `t.Run` 子测试名不影响 CI |
| 守卫当前数字 | `go run ./internal/governance/corehygiene/cmd/corehygiene` | `internal/adapter files=22 violations=154`；`status=PASS 基线违规=473 当前违规=473 基线依赖边=24 当前依赖边=24` |
| 基线里 adapter 的边 | `grep -n '"from": "internal/adapter"' -A 2 docs/governance/core-hygiene-baseline.json` | **恰好 4 条**：→`goadapter`(L4268) / →`jsadapter`(L4278) / →`pulsar`(L4288) / →`starrocks`(L4298)，`kind` 全为 `test` |
| 基线规模 | `grep -c '"path"'` / `grep -c '"from"'` | 违规 473 行 / 边 24 条 |
| 门禁测试名 | `Read tests/core_hygiene_test.go` | 实际函数名是 **`TestNoProductNamesInCoreHygiene`**（L26）。CLI 提示语里的 `TestNoProductNamesInCore` 是**简写/过期文案**，跑它匹配不到任何测试 ⇒ 以 `tests/core_hygiene_test.go:26` 为准 |
| 基线再生成方式 | `main.go:26-29` + `baseline_update_test.go:88-98` | 唯一写路径：`RSI_COREHYGIENE_UPDATE=1 go test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly -v`，内部对 `added` 非空直接 `Fatalf` 拒绝写盘 |
| `files_scanned` 是否参与判定 | `grep -n "FilesScanned" check.go` | 只在 `res.FilesScanned == 0` 与 `base.FilesScanned <= 0` 两处使用 ⇒ 迁出 7 个文件导致 503→496 **不会**触碰判定 |
| `CoreDirDigest` 是否受影响 | `naming.go:20-31` 注释 | 只由 `checkedPackages` / `checkedFlatDirs` 决定；本批**不动这两个常量** ⇒ digest 保持 `9917e827358cac4f`，再生成基线不会报 `ErrDirDigestMismatch` |
| 仓库现有 gofmt 状态 | `gofmt -l $(git ls-files '*.go') \| wc -l` | **104 个文件未格式化（既有脏）**。其中 `internal/adapter/param_reconcile.go` 属本批改动文件 ⇒ 必须顺手格式化（差异仅 3 行，见 §3.1） |
| `internal/...` 全量测试（并行） | `go test ./internal/... -count=1` | 一次**全绿**；但同一天以 `-p 1` 串行再跑（4:11）红了 **6 条**（`internal/adapter` 的 `TestDockerExecutorRealTimeout` + `starrocks` 的 5 条 compaction 用例）。⇒ **不能作"全绿"判据**，见 §5.7.0 |
| 上述 6 条是否真抖 | 单独定向重跑 | `starrocks` 5 条 → `ok 7.774s` 全绿；`TestDockerExecutorRealTimeout` **同一条连跑两次：PASS(1.35s) / FAIL(1.20s)** ⇒ 真抖动，非代码问题 |
| `-skip` 后是否稳定 | `-skip` 排除上述 6 条，各连跑两次 | `internal/adapter` → `ok 25.3s / 29.7s / 24.1s`（三次全绿）；`internal/adapter/starrocks` → `ok 0.563s / 0.567s` ⇒ **Tier A 判据成立**（§5.7.1） |
| `go test -skip` 可用性 | 实跑 | 可用（go1.22.5 ≥ 1.21） |
| `ParamEvidence` 是否构成对外契约 | `grep` + 结构体核对 | **否**：`ParamEvidence` 的 json tag 数 = **0**，无 `.proto`，不出现在任何 DTO。真正的对外面是 `Result.Warnings []string`（`result.go:63` 有 `json:"warnings,omitempty"`） |
| 前端是否解析 `warnings` | `grep -rn "warnings" web/src/` | **0 命中** ⇒ 文案变更无前端解析风险，但仍是 API JSON 可见字段 |
| `tests/` 全量测试 | 连跑三次 | **非确定性**：第一次 `TestP6PulsarEndToEnd` 红 / 第二次 `TestP5KnowledgeExtraction` 红 / 第三次定向跑 `TestP4EndToEndOptimization` 红。⇒ `tests/` **不能作为"全绿"判据**，只能用"失败集合不新增"（§5.3） |

### 0.2 我复核后确认/修正的 4 个事实

1. **消费者只有 3 个文件，不是 1 个。** 任务简报说「唯一消费者是 `internal/controlplane/component.go`」。实测还有 **`internal/replay/executor.go:451-457`**。它不在守卫扫描范围（`replay` 不在 `checkedPackages`），但**必须改**，否则编译失败。这是本节对简报的修正。

2. **`component_test.go` 是隐藏的硬约束。** 它断言了跨产品负例（`starrocks` 不支持 `collect_backlog_metrics`）。任何「只要实现了通用接口就返回 supported」的设计都会让它变红。§2.4 的设计专门为此而来。

3. **154 = 生产 49 + 测试 105，逐文件可以完全算平**（这是范围没有漂移的证据，非估算）：

   | 分组 | ident | comment | string | 小计 |
   |---|---:|---:|---:|---:|
   | 生产 14 文件 | 2 | 47 | 0 | **49** |
   | 测试 8 文件 | 19 | 27 | 59 | **105** |
   | 合计 | **21** | **74** | **59** | **154** |

   生产侧逐文件核对：`manifest.go` 10(C3) / `param_reconcile.go` 8(C3) / `component.go` 2(C1)+3(C3)=5 / `context.go` 4 / `dependency_reconcile.go` 4 / `config_snapshot.go` 3 / `skip_cause.go` 3 / `target_rejection.go` 3 / `buildspec.go` 2 / `dependency.go` 2 / `rollback_verify.go` 2 / `environment.go` 1 / `param_validation.go` 1 / `result.go` 1 ⇒ 2+47=49 ✓
   测试侧逐文件核对：`dependency_gate_e2e_test.go` 14/14/32=60、`dependency_starrocks_configs_test.go` 2/3/5=10、`registry_test.go` 0/0/8=8、`dependency_snapshot_e2e_test.go` 3/2/2=7、`dependency_reconcile_test.go` 0/1/5=6、`param_reconcile_static_test.go` 0/3/3=6、`config_shape_test.go` 0/2/2=4、`param_reconcile_test.go` 0/2/2=4 ⇒ 19/27/59=105 ✓

4. **清理 4 条依赖边要动 5 个文件，其中 2 个不在"22 个文件"里。** 制造边的 5 个文件是 `dependency_gate_e2e_test.go` / `dependency_snapshot_e2e_test.go` / `dependency_starrocks_configs_test.go` / `practical_effect_builtin_test.go` / `practical_effect_noise_floor_test.go`；后两个**文本违规为 0**，所以不在 P1-pre §3 的 22 行表里，但按上一批 §4 的边归属表，它们属于 P1a。**P1a 的实际文件范围 = 22 + 2 = 24 个 `internal/adapter` 文件 + 4 个外部文件**（§3.0 给了完整清单）。

---

# 1. 跨批联动的处置（先给结论）

## 1.1 唯一方案：(c) —— P1a 一并改掉 `controlplane/component.go` 与 `replay/executor.go`

**P1a 同时做的事**：
1. 在 `internal/adapter/component.go` 用两个**通用领域能力接口**替换两个产品接口（§2）；
2. `internal/adapter/starrocks/component.go` 与 `internal/adapter/pulsar/component.go` 各加 3 个方法实现新契约（§2.5）;
3. `internal/controlplane/component.go` 的**全部**产品分发逻辑改写为通用透传（该文件 **54 处违规清零**）；
4. `internal/replay/executor.go` 的两处类型断言改为通用契约（该文件不被守卫扫描，但编译必需）。

**为什么这是唯一选项，逐条排除其它思路：**

| 思路 | 为什么不可行 |
|---|---|
| **(a) 先定义通用接口，产品接口留作别名，P1b 再改消费点** | P1a 结束时两个产品接口仍在 `adapter/component.go` 里 ⇒ `component.go` 的 5 处违规（2 C1 + 3 C3）一处也下不去，`adapter` 合计只能从 154 降到 149；更关键的是 **S1 完全没做**（方法集仍是产品结构，`P1-pre §8` 已写明"只改接口名不改方法集 = 没做"）。**P1a 的验收第一条就是"本批目录违规 = 0"，此路直接不成立。** |
| **(b) P1a + P1b 合成一个 PR** | 违反「一批一 PR」。且合并后单 PR 覆盖 40 文件 / 353 处违规 / 15 条边，review 无法逐条核对，基线 shrink-only 的审批意义消失。 |
| **(d) 把两个产品接口下沉到各自产品包**（`starrocks.ComponentAdapter` / `pulsar.ComponentAdapter`），`controlplane` 类型断言产品包 | **这是唯一看起来干净但会引入更严重违规的做法**：`controlplane` 的生产代码就会 `import internal/adapter/starrocks` ⇒ 制造 **prod 边**。而 current 基线里 `Core 生产代码的禁止依赖边 = 0`，新增一条 prod 边是**守卫里唯一立即 FAIL 且不允许靠基线洗掉的类别**（`deps.go:17` 注释：「prod 立即 FAIL」）。已验证 `controlplane` 生产代码当前**零**产品包 import，不能开这个口子。 |
| **(e) P1a 只改 `adapter` 侧，`controlplane` 用 `interface{}` 弱断言兜住** | 编译能过（`a.(interface{...})` 匿名接口），但 Core 里仍会写出 `interface{ GetBEConfigs(*Context) (*Result, error) }` 这样的匿名接口 —— 方法名还是产品结构，**C1 从 `adapter` 挪到了 `controlplane`，总数不变**，属于把违规搬家而不是消除。 |

## 1.2 为什么"改 `controlplane/component.go`"不是"把 P1b 的工作提前做完"

这不是范围蔓延，是**同一个改动的编译必然结果**。三条可机械验证的证据：

**证据 1：`controlplane/component.go` 的 54 处违规 100% 是这两个被删接口的消费点。**
38 处 C1 = 文本命中 42 处（`StarRocksComponentAdapter` 13 / `PulsarComponentAdapter` 15 / `callStarRocks` 6 / `callPulsar` 8）减去注释中的 4 处（L6、L18）。删掉这两个接口，这 38 处**不存在"留到以后再改"的形态** —— 留着就是编译不过。

**证据 2：P1b 其余 17 个文件一行不动，且计数逐行可验。**
`P1b` 在 `p1-pre §3` 是 18 文件 / 199 处。扣掉 `component.go` 的 54 处后应为 **17 文件 / 145 处**。逐行核对（`§5.2` 给了命令）：

| P1b 剩余文件 | 违规 | 本批是否触碰 |
|---|---:|---|
| `internal/controlplane/resolve_test.go` | 28 | 否 |
| `internal/controlplane/discovery_report_test.go` | 20 | 否 |
| `internal/controlplane/load_matrix_handler_test.go` | 16 | 否 |
| `internal/controlplane/component_test.go` | 15 | **否（这是本设计的关键目标，见 §2.4）** |
| `internal/controlplane/programs_test.go` | 15 | 否 |
| `internal/controlplane/plugin_registry_e2e_test.go` | 14 | 否 |
| `internal/controlplane/programs.go` | 11 | 否 |
| `internal/controlplane/load_dimensions_exposure_test.go` | 8 | 否 |
| `internal/controlplane/dependency_observer_e2e_test.go` | 6 | 否 |
| `internal/controlplane/meta_test.go` | 3 | 否 |
| `internal/controlplane/builtin_program_config_validation_test.go` | 2 | 否 |
| `internal/controlplane/meta.go` | 2 | 否 |
| `internal/controlplane/adapter_service_test.go` | 1 | 否 |
| `internal/controlplane/dto_qualification_test.go` | 1 | 否 |
| `internal/controlplane/environment_fingerprint.go` | 1 | 否 |
| `internal/controlplane/n14_rollback_context_test.go` | 1 | 否 |
| `internal/controlplane/resolve.go` | 1 | 否 |
| **合计** | **145** | — |

28+20+16+15+15+14+11+8+6+3+2+2+1+1+1+1+1 = **145** ✓ 与 199−54 相符。

**证据 3：P1b 的真正难题一件都没被碰。** P1b 的核心工作是 `resolve_test.go` 的 26 处产品测试数据迁移、`programs.go` 的内置注册表（S3）、`component_test.go` 的 13 处产品断言、`dto_qualification_test.go` 等 —— 这些在本批**全部原样保留**。本批只碰「因为接口被删而无法编译」的那一个文件。

## 1.3 如何验证「P1a 完成时编译通过 / 守卫数字下降 / 没提前做 P1b」

三条判据，全部可机械执行（命令见 §5）：

1. **编译**：`CGO_ENABLED=0 go build ./...` 退出 0；`go vet ./...` 退出 0。
2. **守卫数字下降且方向正确**：`status=PASS 基线违规=265 当前违规=265 基线依赖边=20 当前依赖边=20`。推导：473 − 154(P1a 目录) − 54(controlplane/component.go) = **265**；24 − 4 = **20**。
3. **没提前做 P1b**：`--by-file` 里 `internal/controlplane/*` 的**行数与每行计数**必须与 §1.2 表逐行相等，且 `internal/controlplane/component.go` 这一行**消失**。任何一行计数变小 ⇒ 越界。

---

# 2. 通用领域能力的接口设计

## 2.1 核心判断：领域操作名**已经是数据**，Core 只能是转发者

关键事实（已验证，非推论）：领域操作名不是 Core 的常量，它**已经是 `Manifest.DomainOperations[].Name` 这个字符串字段**，完整链路是：

```
Adapter 自己声明  Manifest.DomainOperations[].Name
        ↓  （controlplane.DomainCapabilities 摊平成 DTO）
前端展示 + 用户点击  →  web/src/pages/projects/ProgramPage.tsx:282
        ↓  POST /programs/:id/component/:op     （cmd/rsi-web/main.go:908）
        ↓  reg.InvokeDomainOperation(id, op, cfg)（main.go:919）
Core 转发给 Adapter
```

⇒ **操作名是「Adapter ↔ 用户」之间的协议，Core 只是通道。** 因此通用接口不能是"把 `GetBEConfigs` 改名成 `ReadConfig`"（那仍需 Core 认识"哪个 op 对应哪个方法"），只能是**操作名透传**。

## 2.2 为什么"方法集改名"和"按能力分类的强类型接口"都不行

| 方案 | 为什么不行 |
|---|---|
| 把 `GetBEConfigs` 改名为 `ReadConfig`，`CollectCompactionMetrics` 改名为 `CollectMetrics` | 两个产品的**参数与结果不同**（`ApplyBEConfig` 要 `map[string]interface{}`，`CollectQueryProfile` 无参），改名后必然在签名上分叉出 `ReadConfigA/ReadConfigB`，方法集仍是产品结构。而且 Core 还要维护 `"get_be_configs" → ReadConfig` 的映射表 —— **产品结构从方法名挪到了映射表，S1 未消除**。 |
| 按能力切分强类型接口：`DomainConfigReader` / `DomainMetricsCollector(class string)` / `DomainConfigApplier` / `DomainValidator` / `DomainRollback` | 看起来最"通用"，但 Core 必须知道 `"collect_compaction_metrics" → metrics(class="compaction")`、`"validate_data" → validator` 这样的映射。**这张映射表就是产品结构**，只是换了载体。而且 `class` 的取值域（compaction / publish / consume / backlog）本身是产品词汇。 |
| **操作名透传（本文采纳）** | Core 里**不存在任何**操作名常量、映射表、case 分支。新增一个 Domain Adapter 只需在自己的包里实现接口 + 声明 manifest，**Core 一行不改**。这才是 S1 要的结果。 |

## 2.3 `internal/adapter/component.go` 的完整代码形态

整文件替换（原文 62 行全部删除，`StarRocksComponentAdapter` / `PulsarComponentAdapter` 不再存在）：

```go
package adapter

// 本文件定义 Domain Adapter 的**通用领域能力契约**（D03 §3.5）。
//
// # 为什么 Core 只认「操作名 + 参数 + 结果」，不认具体领域操作
//
// 领域操作名由 Domain Adapter 在自己 Manifest 的 DomainOperations[].Name 里声明，
// 经 /programs/:id 的 domain_capabilities 暴露给前端，再由
// POST /programs/:id/component/:op 回传。也就是说**操作名是 Adapter 与用户之间的
// 协议**，Core 只是转发者：
//
//	Manifest.DomainOperations[].Name  →  前端展示 / 用户点击  →  :op  →  本接口
//
// 一旦 Core 用 `switch op { case "get_be_configs": … }` 认识具体操作名，Core 就重新
// 变成了「产品结构」：新增一个 Domain Adapter 必须改 Core 才能用。这正是本契约要
// 消掉的东西 —— 故这里只有**操作名透传**，没有按操作分的方法。
//
// 判定力边界：Core 不解读 op 的语义、不校验 params 的键、不假设 Result 的结构。
// 这三件事全部由实现方（Domain Adapter）负责，Core 只负责「转达 + 把 error 原样上抛」。

// DomainOperationInvoker 是 Domain Adapter 的领域操作执行契约。
//
// 消费点：
//   - controlplane.Registry.supportsDomainOp（DomainCapabilities[].Available 的判定）
//   - controlplane.Registry.InvokeDomainOperation（POST /programs/:id/component/:op）
// 实现方：starrocks.Adapter、pulsar.Adapter（各自在 component.go 里写编译期断言）。
type DomainOperationInvoker interface {
	// SupportsDomainOperation 报告本 Adapter 是否支持某个领域操作。
	//
	// op 取自本 Adapter 自己 Manifest.DomainOperations 的 Name。实现**必须**由该清单
	// 派生（决策 D4：Manifest 是能力唯一事实源），不得另立白名单 —— 两份清单漂移后
	// 的症状是「前端能点，点了报错」，而且报的是「未知领域操作」，排障方向完全错。
	SupportsDomainOperation(op string) bool

	// InvokeDomainOperation 执行一个领域操作。
	//
	// params 是操作参数（今天只有配置变更类操作使用，其余传 nil）。op 的语义、
	// params 的键、Result 的内容全部由实现方解释。
	//
	// 返回 error 时 Core 原样上抛（HTTP 层转 400 + {"error": …}），**不做兜底、
	// 不做重试、不把 error 翻译成"不支持"** —— 后者会把「参数写错」伪装成「能力缺失」。
	InvokeDomainOperation(ctx *Context, op string, params map[string]interface{}) (*Result, error)
}

// DomainStateRestorer 是领域副作用恢复契约（平台级关切，**不是**用户可调用的操作）。
//
// # 为什么与 DomainOperationInvoker 分开，而不是复用 op = "rollback_config"
//
// 因为 Core 一旦写出那个字符串，就重新"认识"了 Adapter manifest 里的一个键 ——
// 这正是本批要消掉的耦合形态（Core 决定 Adapter 的 manifest 里有哪些 key）。
// 语义上两者也不同：
//
//	InvokeDomainOperation —— 用户可调用、必须在 Manifest 里声明、出现在能力清单里
//	RestoreDomainState    —— 执行体无条件收尾动作、不声明、不出现在能力清单里
//
// # 为什么必须有它（没有它会退化成什么）
//
// 执行体跑完一个候选后必须撤销领域配置变更（否则下一个候选跑在被改过的集群上）。
// 若不做成契约，调用方只能 `a.(interface{ RollbackConfig(*Context) (*Result, error) })`
// —— 匿名接口里的方法名仍是产品结构，C1 从 adapter 挪到 controlplane，总数不变。
//
// 消费点：
//   - controlplane.restoreComponentConfig（internal/controlplane/runner.go:537 的 defer）
//   - replay.restoreComponentConfig（internal/replay/executor.go:153 的 defer）
// 实现方：starrocks.Adapter、pulsar.Adapter。
type DomainStateRestorer interface {
	// RestoreDomainState 把领域配置恢复到本次变更前的值（best-effort）。
	//
	// 失败不阻断任务结果：调用方一律 `_, _ =` 丢弃返回值 —— 回滚核验另有自己的
	// 通道（RollbackVerifier / VerifyRolledBack），不靠这里报错。
	RestoreDomainState(ctx *Context) (*Result, error)
}
```

## 2.4 `supportsDomainOp` 必须由 **Adapter 自答**，不能是"实现了接口就算支持"

这是本设计里**唯一被既有测试钉死的约束**，必须写清为什么接口有两个方法而不是一个：

`internal/controlplane/component_test.go:59-83`（`TestSupportsDomainOpDispatch`）断言：

```go
!r.supportsDomainOp(sr.DomainAdapter, "get_be_configs")          // 会 FAIL
r.supportsDomainOp(sr.DomainAdapter, "collect_backlog_metrics")  // 必须是 false
r.supportsDomainOp(pl.DomainAdapter, "get_be_configs")           // 必须是 false
```

如果新实现写成"实现了 `DomainOperationInvoker` ⇒ 支持所有 op"，`starrocks` 就会被判支持 `collect_backlog_metrics`，**L69 立刻变红**。而且这个测试**属于 P1b（15 处违规）**，本批不许改它 —— 所以设计必须让它**一行不改地继续通过**。

因此 `DomainOperationInvoker` 有两个方法，`SupportsDomainOperation` 由 Adapter 用**自己的 manifest** 回答。这同时是 D4（能力唯一源）的强制落地：能力事实只有 manifest 一份。

`internal/adapter/manifest.go` 新增一个方法（与既有 `SupportsCapability` / `SupportsLanguage` / `SupportsInterface` 完全同构，插在 L339 之后）：

```go
// DeclaresDomainOperation 报告本 Manifest 是否声明了某个领域操作（按 Name 精确匹配）。
//
// 消费点：starrocks.Adapter.SupportsDomainOperation、pulsar.Adapter.SupportsDomainOperation
// （各一处）。它是「能力唯一源原则（决策 D4）」的机械落地：能力是否可用只能从
// Manifest.DomainOperations 读，不允许 Adapter 另存一份 op 白名单 —— 两份清单必然漂移，
// 漂移后的症状是「前端能点、点了报未知操作」。
//
// m 为 nil 时返回 false（未声明 = 不支持，不 panic）。
func (m *Manifest) DeclaresDomainOperation(op string) bool {
	if m == nil || op == "" {
		return false
	}
	for _, d := range m.DomainOperations {
		if d.Name == op {
			return true
		}
	}
	return false
}
```

## 2.5 两个产品 Adapter 的实现（各自包内，允许出现产品名）

`internal/adapter/starrocks/component.go` 与 `internal/adapter/pulsar/component.go` 各追加下面三段（**这就是"产品结构"的正确位置**：StarRocks 的操作名集合只属于 StarRocks）。

```go
// 编译期断言（P1a）：漏实现就编译不过。
// 依据 internal/adapter/dependency.go:8-28 的先例 —— 契约定义在 adapter 包，
// 断言写在实现方，使「谁该实现它」在类型系统里可见，而不是等到运行期才发现。
var (
	_ adapter.DomainOperationInvoker = (*Adapter)(nil)
	_ adapter.DomainStateRestorer    = (*Adapter)(nil)
)

// SupportsDomainOperation 报告本 Adapter 是否支持某个领域操作。
//
// 唯一依据是本 Adapter 自己 Manifest.DomainOperations（决策 D4），不另立白名单。
// 消费点：controlplane.Registry.supportsDomainOp → DomainCapabilities[].Available。
func (a *Adapter) SupportsDomainOperation(op string) bool {
	return a.manifest.DeclaresDomainOperation(op)
}

// InvokeDomainOperation 按操作名分发到本 Adapter 的领域能力实现。
//
// op 的取值域就是本包 manifest 里 DomainOperations 的 Name 集合；default 分支
// 保留了与 P1a 之前 Core 完全相同的错误文案（「未知领域操作: %s」），
// 使 POST /programs/:id/component/:op 的 400 响应体一字不变。
// 消费点：controlplane.Registry.InvokeDomainOperation（cmd/rsi-web/main.go:919）。
func (a *Adapter) InvokeDomainOperation(ctx *adapter.Context, op string, params map[string]interface{}) (*adapter.Result, error) {
	switch op {
	case "get_be_configs": // ← 换成该产品的 6/8 个 op 名与对应方法
		return a.GetBEConfigs(ctx)
	…
	default:
		return nil, fmt.Errorf("未知领域操作: %s", op)
	}
}

// RestoreDomainState 撤销本次运行的领域配置变更（执行体收尾调用）。
//
// 与 InvokeDomainOperation("rollback_config") 落到同一个底层实现，但入口分开：
// 收尾回滚是无条件动作，不需要操作名，也不出现在 domain_capabilities 清单里。
// 消费点：controlplane.restoreComponentConfig / replay.restoreComponentConfig。
func (a *Adapter) RestoreDomainState(ctx *adapter.Context) (*adapter.Result, error) {
	return a.RollbackConfig(ctx)
}
```

**逐 op 的分发表**（照抄，不要自己归纳）：

| 产品 | op 名 | 调用 | params 用途 |
|---|---|---|---|
| starrocks | `get_be_configs` | `a.GetBEConfigs(ctx)` | nil |
| starrocks | `collect_compaction_metrics` | `a.CollectCompactionMetrics(ctx)` | nil |
| starrocks | `collect_query_profile` | `a.CollectQueryProfile(ctx)` | nil |
| starrocks | `apply_be_config` | `a.ApplyBEConfig(ctx, params)` | `params` |
| starrocks | `validate_data` | `a.ValidateData(ctx)` | nil |
| starrocks | `rollback_config` | `a.RollbackConfig(ctx)` | nil |
| pulsar | `get_broker_config` | `a.GetBrokerConfig(ctx)` | nil |
| pulsar | `collect_publish_metrics` | `a.CollectPublishMetrics(ctx)` | nil |
| pulsar | `collect_consume_metrics` | `a.CollectConsumeMetrics(ctx)` | nil |
| pulsar | `collect_backlog_metrics` | `a.CollectBacklogMetrics(ctx)` | nil |
| pulsar | `validate_message_integrity` | `a.ValidateMessageIntegrity(ctx)` | nil |
| pulsar | `validate_recovery` | `a.ValidateRecovery(ctx)` | nil |
| pulsar | `apply_broker_config` | `a.ApplyBrokerConfig(ctx, params)` | `params` |
| pulsar | `rollback_config` | `a.RollbackConfig(ctx)` | nil |

**行为等价性证明**（不是"应该等价"，是逐项对表）：旧 `supportsDomainOp` 的 case 白名单 = starrocks 的 6 个 op ∪ pulsar 的 8 个 op；两个 manifest 声明的 op 名集合与 case 白名单**逐字相同**（starrocks manifest 调用的 6 个 op 名 = 上表前 6 行；pulsar = 后 8 行）。⇒ `SupportsDomainOperation` 返回 true 的集合 == 旧 switch 返回 true 的集合，且**跨产品负例也相同**（starrocks manifest 不含 `collect_backlog_metrics` ⇒ false ✓）。

## 2.6 `controlplane/component.go` 改写后的形态

```go
// DomainCapabilities 返回程序的领域能力清单（元数据来自 Manifest.DomainOperations，
// 可用性由 Adapter 自答 —— 见 adapter.DomainOperationInvoker）。
func (r *Registry) DomainCapabilities(programID string) []DomainCapability {
	res, err := r.Resolve(programID)
	if err != nil || res == nil || res.Domain == nil {
		return nil
	}
	ops := res.Domain.DomainOperations
	if len(ops) == 0 {
		return nil
	}
	a := res.DomainAdapter
	out := make([]DomainCapability, 0, len(ops))
	for _, op := range ops {
		out = append(out, DomainCapability{
			Name:        op.Name,
			Label:       op.Label,
			Description: op.Description,
			Available:   r.supportsDomainOp(a, op.Name),
		})
	}
	return out
}

// supportsDomainOp 判断 Adapter 是否支持指定领域操作。
//
// 唯一依据是 Adapter 自己的回答（实现方从自己的 Manifest.DomainOperations 派生）。
// Core 不保存、不推断任何操作名 —— 这是 P1 的核心不变量。
func (r *Registry) supportsDomainOp(a adapter.Adapter, op string) bool {
	inv, ok := a.(adapter.DomainOperationInvoker)
	if !ok {
		return false
	}
	return inv.SupportsDomainOperation(op)
}

// InvokeDomainOperation 转发领域操作，返回结构化结果。
//
// cfg 仅用于配置变更类操作（要变更的配置项）；其余操作为 nil。
// 签名与语义与 P1a 之前**完全一致** —— HTTP 层（cmd/rsi-web/main.go:919）与
// 前端（web/src/api/client.ts:312）无需任何改动。
func (r *Registry) InvokeDomainOperation(programID, op string, cfg map[string]interface{}) (*adapter.Result, error) {
	res, err := r.Resolve(programID)
	if err != nil {
		return nil, err
	}
	inv, ok := res.DomainAdapter.(adapter.DomainOperationInvoker)
	if !ok {
		return nil, fmt.Errorf("adapter 不支持领域能力操作: %s", op)
	}
	return inv.InvokeDomainOperation(r.Context(programID), op, cfg)
}

// restoreComponentConfig 在任务结束后恢复领域配置（消除参数优化的配置副作用）。
//
// 通过可选契约调用：有 DomainStateRestorer 就恢复，无则静默跳过（尽力而为，
// 不阻断任务结果）。回滚是否**真的成功**由 RollbackVerifier 另有通道核验，
// 不靠这里。
func restoreComponentConfig(a adapter.Adapter, ctx *adapter.Context) {
	if rs, ok := a.(adapter.DomainStateRestorer); ok {
		_, _ = rs.RestoreDomainState(ctx)
	}
}
```

`callStarRocks` / `callPulsar` 两个函数**整段删除**（它们只服务于已删的接口）。

`internal/replay/executor.go:451-457` 同样处理（函数体换成上面 `restoreComponentConfig` 的 4 行 + 改写 L447-450 注释里的产品名举例）。

**契约影响**：`Registry.InvokeDomainOperation` 签名不变、`DomainCapabilities` 签名不变、`DomainCapability` DTO 字段不变 ⇒ **HTTP 响应结构、前端 `ComponentOpResult`、`tsc` 全部无需改动**（§5 有验证命令）。

---

# 3. 22 个文件的逐文件改法

## 3.0 施工顺序与完整改动清单

**顺序很重要**：改接口和改实现必须在**同一个 commit** 内完成，否则中间态编译不过。推荐的 5 步：

| 步 | 动作 | 文件 |
|---|---|---|
| 1 | 新增通用契约 + manifest 方法 | `internal/adapter/component.go`(重写)、`internal/adapter/manifest.go`(+1 方法) |
| 2 | 两个产品实现新契约 | `internal/adapter/starrocks/component.go`、`internal/adapter/pulsar/component.go` |
| 3 | 改消费者 | `internal/controlplane/component.go`、`internal/replay/executor.go` |
| 4 | 生产文件注释中性化 + gofmt | `manifest.go` / `param_reconcile.go` / `context.go` / `dependency_reconcile.go` / `config_snapshot.go` / `skip_cause.go` / `target_rejection.go` / `buildspec.go` / `dependency.go` / `rollback_verify.go` / `environment.go` / `param_validation.go` / `result.go` |
| 5 | 测试迁移 + 测试改桩 + 基线再生成 | 见 §3.2 / §4 |

**完整文件清单（24 + 4 + 7 = 35 个路径）**

| 类别 | 数量 | 文件 |
|---|---:|---|
| A. 新增/重写契约 | 1 | `internal/adapter/component.go` |
| B. 产品实现 | 2 | `internal/adapter/starrocks/component.go`、`internal/adapter/pulsar/component.go` |
| C. 消费者（跨批联动） | 2 | `internal/controlplane/component.go`、`internal/replay/executor.go` |
| D. 生产注释中性化（含 `manifest.go` 的 +1 方法） | 13 | `manifest.go`、`param_reconcile.go`、`context.go`、`dependency_reconcile.go`、`config_snapshot.go`、`skip_cause.go`、`target_rejection.go`、`buildspec.go`、`dependency.go`、`rollback_verify.go`、`environment.go`、`param_validation.go`、`result.go` |
| E. 测试迁出（7） | 7 | 见 §3.2 / §4 |
| F. 测试留原地改桩（3） | 3 | `registry_test.go`、`dependency_reconcile_test.go`、`param_reconcile_test.go` |
| G. 新增迁移落地目录 | 7 | `tests/adapterwiring/*.go` |
| H. 基线 | 1 | `docs/governance/core-hygiene-baseline.json` |

> 注：A∪D 的 14 个文件正是 P1-pre §3 的 14 个生产文件；`starrocks/pulsar/replay/controlplane` 4 个是"因接口变更而必须同步"的文件（其中 `controlplane/component.go` 在 §1 已论证）。

## 3.1 生产文件（14 个，49 处）

### 中性化的**统一规则**（所有生产文件都按这三条做）

1. **删掉"举例用途"的产品名**：括号里的 `（如 StarRocks/Pulsar）`、`（StarRocks）` 对句子的论旨无贡献 ⇒ 直接删，换成公认的类别词（「数据库」「消息中间件」「大型开源项目」）。**这类改动不丢信息**，因为原文的论旨是"有一类编译很重的项目"，不是"哪些项目"。
2. **不得删掉"真机实测得来"的事实**（P1-pre §8 的警示）：`admin set 对 IsMutable=false 的参数照样成功并把它翻成 true` 这类事实是花了真机验证才得到的，删了就会被下一个人重新用错前提写代码。这类事实**必须迁到承载它的产品包**（`starrocks/component.go` 的对应函数注释）或**已由代码/测试承载**，Core 侧只留中性表述。
3. **示例 ID 换成中性示例**：`"starrocks-be"` → `"svc-be"`，`STARROCKS_BE_HTTP` → `SVC_BE_ENDPOINT`。示例的作用是展示"ID + 缺哪个配置"的**形态**，形态不变即语义不变。

---

### 3.1.1 `internal/adapter/manifest.go` — 10 处（全 C3）+1 个新方法

| 行 | 现在 | 改成 |
|---|---|---|
| L19 | `// AdapterTypeDomain 是 Domain Adapter：复杂程序/产品的领域能力（Pulsar/StarRocks）。` | `// AdapterTypeDomain 是 Domain Adapter：复杂程序/产品的领域能力（数据库、消息中间件等）。` |
| L59 | `// CapDomainCompactionMetrics 采集 Compaction 领域指标（StarRocks）。` | `// CapDomainCompactionMetrics 采集 Compaction 领域指标（列存/LSM 引擎的通用概念）。` |
| L61 | `// CapDomainQueryProfile 采集查询 Profile / 延迟分布（StarRocks）。` | `// CapDomainQueryProfile 采集查询 Profile / 延迟分布。` |
| L63 | `// CapDomainConfigRollback 领域配置安全变更与回滚（StarRocks BE / Pulsar Broker）。` | `// CapDomainConfigRollback 领域配置安全变更与回滚（适用任何「先读原值再下发」的目标）。` |
| L65 | `// CapDomainDataValidation 领域数据正确性验证（StarRocks）。` | `// CapDomainDataValidation 领域数据正确性验证。` |
| L67 | `// CapDomainMessageIntegrity 消息完整性验证（Pulsar）。` | `// CapDomainMessageIntegrity 消息完整性验证。` |
| L69 | `// CapDomainRecoveryValidation 故障恢复验证（Pulsar）。` | `// CapDomainRecoveryValidation 故障恢复验证。` |
| L71 | `// CapDomainBrokerMetrics 采集 Broker 发布/消费/积压指标（Pulsar）。` | `// CapDomainBrokerMetrics 采集发布/消费/积压指标。` |

**为什么可以整条删括号**：这些常量是**能力分类名**，不是产品名。哪个产品用哪个能力，事实已由 `starrocks/starrocks.go:775-782` 与 `pulsar/pulsar.go:477-486` 的 `DomainOperations` 声明承载（每项都带 `Capability:` 字段，逐个对应到这些常量），Core 侧重复一遍只会漂移。
**不做的事**：不改常量名（`CapDomainBrokerMetrics` 里的 "Broker" 不在词表内，且改名牵动两个产品包，超出本批范围；`Broker` 是消息中间件的通用概念，见 §6 R2）。

**新增**（插在 `SupportsInterface` 之后，即 L339 之后）：§2.4 给的 `DeclaresDomainOperation`，消费点是两个产品 Adapter 的 `SupportsDomainOperation`。

---

### 3.1.2 `internal/adapter/param_reconcile.go` — 8 处（全 C3）+ gofmt

| 行 | 改成 | 迁走去处 / 理由 |
|---|---|---|
| L24 | `//	领域 Adapter 的配置读数本来就带「可变性」标记（读数方自己解析）` | 原文只是在说"这个信息本来就有"，具体哪个 API 返回它由 `starrocks/starrocks.go` 的解析代码承载 |
| L26 | `//	部分 Admin API 的读数只是可变集（所以「不在里面」≠「拼错了」）` | 同上；"可变集"这个形状由 `ParamCatalogMutableSetOnly` 常量本身表达 |
| L61 | `// **真机否掉了它**：目标侧的「就地变更」命令（`admin set` 一族）对**任何**参数都` | **必须保住的实测事实**。改后句子仍完整（下一行 L62 接着"成功，而且会把静态参数提升为动态（IsMutable false→true）"）。具体是哪条 SQL、在哪台集群上验的 → 迁到 `starrocks/component.go` 的 `ApplyBEConfig` 注释 |
| L72 | `// PresenceMutable 表示键存在，且这次读数本身**就是可动态变更集**（某些 Admin API 的读数形状）。` | 去掉括号里的产品名 |
| L97 | `// ParamCatalogFull 是**全量**参数表（能回答「这个键在不在」的读数）。` | 原括号里给了两个具体端点；事实由 starrocks 的读数实现承载 |
| L103 | `// ParamCatalogMutableSetOnly 只是**可动态变更集**（只能回答「在不在这个集合里」的读数）。` | 同上，pulsar 侧 |
| L133–134 | `// 领域侧的意义：领域读数对未知键有**默认作用域**（读数方自己的路由规则），所以一个属于 B 侧的参数被` / `// 路由到 A 侧时无论如何都「找不到」。没有这个记账点就判「键不存在」，必然冤死候选。` | L134 原本无违规，但 L133 删了 `paramScope` 后两句必须重写成自洽的表述（"A/B 侧"取代 FE/BE） |
| L262 | `// ★ 没有「存在但不可变更」这一支：真机证明「就地变更」命令对任何参数都成功，` | **`admin set` 不含词表 token、改不改都不影响任何数字，但必须改** —— 它与 L61 写的是**同一条实测事实**（L61 已按本表中性化为「就地变更命令」）。改 L61 留 L262 ⇒ 同一文件里同一事实两种写法，下一个人会以为 L262 是另一件事。实测依据仍在 L63-68 与 `starrocks/component.go:132` 的 `StaticAtStart` 填充点 |
| L337 | `// 可变集读数读不出「存在但改不动」。同一句话在全量表上甚至是错的` | L338 原句"（真机：静态参数也改得动）"保留 —— 事实还在，只是不再点名产品 |

**额外必做**：该文件当前 **gofmt 不干净**（`gofmt -d` 差异在 L351-355，`ParamFinding{Key:…, Code:…, Detail:…}` 的字段对齐）。改完注释后必须 `gofmt -w`，否则新增的"改动文件必须 gofmt 干净"判据不通过。差异只有 3 行，可接受。

---

### 3.1.3 `internal/adapter/component.go` — 5 处（2 C1 + 3 C3）

**整文件替换为 §2.3 的代码。** 两个接口（含方法集）全部删除，因此 2 个 C1 与 3 处注释一次性消失。

**迁走去处（这是全批最需要小心的一处）**：两个接口的方法集语义不能凭空蒸发。它们已经**三重承载**在别处：

| 原事实 | 现承载位置 |
|---|---|
| StarRocks 的 6 个领域操作名与语义 | `starrocks/starrocks.go:775-782` 的 `DomainOperations`（每项含 `Name` / `Label` / `Description` 中文说明） |
| Pulsar 的 8 个领域操作名与语义 | `pulsar/pulsar.go:477-486` 同上 |
| 每个操作的实现与参数约定 | `starrocks/component.go:32/48/67/105/189/254`、`pulsar/component.go:20/33/49/65/83/120/303/432`（每个方法都已有中文注释） |
| `ApplyBEConfig` / `ApplyBrokerConfig` 的「记录旧值供回滚」约定 | 上述方法注释 + `RollbackConfig` 注释 + `config_snapshot.go` 文件头 |
| D03 §12.2 / §12.3 的案例目标（"降低 BE Compaction CPU 峰值" / "降低 Broker CPU 内存成本"） | 保留在 `starrocks/component.go:3-6`、`pulsar/component.go:3-6` 两个产品的文件头注释（本批不改） |

⇒ **Core 侧删掉这两个接口不会丢任何事实**，每一条都能在上表指到具体位置。

---

### 3.1.4 `internal/adapter/context.go` — 4 处（全 C3）

| 行 | 改成 |
|---|---|
| L109 | `// 针对需要修改源码的「复杂开源项目」，用户通过此契约声明：` |
| L136 | `// 复杂开源项目编译依赖重，通常需要独立容器，` |

理由：括号里的产品名是**举例**，句子论旨是"有一类项目编译很重/需要独立容器"。类别词已在句内，删举例不丢信息。

---

### 3.1.5 `internal/adapter/dependency_reconcile.go` — 4 处（全 C3）

| 行 | 改成 |
|---|---|
| L28 | `//		领域目标未配端点 ⇒ 适配器自报 Observed=false（没法观测）` |
| L390 | `// (*SomeAdapter)(nil)）在 interface 里**不等于 nil** —— 类型断言会成功，` |
| L581 | `// NotProbedNotes 是 NotProbed 的**说明文字**（形如 "svc-be：SVC_BE_ENDPOINT 未配置…"）。` |
| L585 | `// 看到的会是「svc-be 未探测」—— 然后他不知道该设哪个环境变量。` |

L390 的论旨是"typed nil 在 interface 里不等于 nil"这个 Go 语言事实，用哪个类型举例不重要。L581/585 的论旨是"说明文字必须带 ID 与缺哪个配置"，示例 ID 换成中性即可（**格式 `ID + "：" + f.NotProbed` 见 `dependency_reconcile.go:946`，改示例不影响该格式**）。

---

### 3.1.6 `internal/adapter/config_snapshot.go` — 3 处（全 C3）

| 行 | 改成 |
|---|---|
| L10 | `// 领域 Adapter 的 ApplyConfiguration 都是同一套结构：**先读当前配置当回滚目标，` |
| L76 | `// （某些字符串型配置默认就是 ""）。那是可信原值，与「快照里没有这一项」` |
| L11–19（代码示例） | L13 的 `_ = a.getJSON("/admin/v2/brokers/configuration/values", &current)` → `_ = a.getJSON("/<current-config-endpoint>", &current)`。**这 9 行是注释里的反例代码块**，论旨是「错误被 `_ =` 丢掉了」，不是「哪个端点」；换成占位符后反例完全不变。零 token、零下游 ⇒ **本批做**（不含词表 token，不影响任何数字，但留着就是"新改的文件里还有产品专属端点"） |

> 两个被否掉的替代方案（记录以免重复讨论）：
> - **不该让 Adapter 提供"探测当前配置"的能力**：`MissingSnapshotKeys` 只吃 `map[string]string`，与端点无关；探测本来就是 Adapter 的事且已经在做（`starrocks` 的 `prepareFESnapshot`、`pulsar` 的 `prepareBrokerSnapshot`）。再加一层是把已有的事重做一遍。
> - **不该在 Manifest 里声明端点**：端点属 Adapter 实现细节而不是能力声明，声明了**没有消费者** ⇒ 违反 AGENTS.md「禁止无消费者字段」。

---

### 3.1.7 `internal/adapter/skip_cause.go` — 3 处（全 C3）

| 行 | 改成 |
|---|---|
| L156 | `// 反例：读数只是「可动态变更集」⇒ 判不到拼写 ⇒ PARAM_NOT_IN_CHANGEABLE_SET；` |
| L170 | `// 支持不了它。把它读成「不可变更」在真机上甚至是**错的**：真机实测（§1.3）` |
| L173 | `// 所以这个码只留给「读数本身只是可变集」的那种形状（今天只有一处），` |

L170 的实测事实（`admin set` 对 IsMutable=false 的参数成功且翻转状态）**保留在 L171-172 与 L174 的表述里**（那几行不含 token），只把主语从"某产品的某 SQL"改成"读数"。L173 的"今天只有一处"由 `pulsar/component.go:385` 的 `ParamEvidence{Catalog: MutableSetOnly}` 承载。

> 顺带发现（**本批不改**）：L156 的码名笔误 —— 实际常量值是 `PARAM_NOT_IN_CHANGEABLE_SET`（见 `skip_cause.go:181`）。修笔误与去产品化无关，混进来会让 diff 的意图不纯，登记在 §6 R4。

---

### 3.1.8 `internal/adapter/target_rejection.go` — 3 处（全 C3）

现在是"三个产生点"的表（L33-38）：

```
//	starrocks/component.go  setBEConfig         → BE 的 /api/update_config 非 2xx
//	starrocks/fe_console.go mysqlFEConsole.Set  → admin set frontend config 的 SQL 错误包
//	pulsar/pulsar.go        post                → /admin/v2/brokers/configuration/... 非 2xx
```

改成按**下发通道**分类（不带文件路径、不带产品名）：

```
//	走 HTTP 的配置下发    → 响应非 2xx
//	走 SQL 的配置下发     → 服务端返回错误包
//	走 Admin API 的配置下发 → 响应非 2xx
```

**迁走去处**：具体是哪三处（文件 + 函数名）迁到**产生方自己的注释** —— `starrocks/component.go:279`（`setBEConfig` 内）、`starrocks/fe_console.go:146`（`feSetFailure` 内，由 `mysqlFEConsole.Set` 调用）、`pulsar/pulsar.go:400`（`post` 内），各加一行「本处是 `adapter.TargetRejection` 的产生点」。

> ⚠️ 原注释 L36 写的是 `starrocks/fe_console.go mysqlFEConsole.Set`，但实测构造点在其调用的 `feSetFailure`（`fe_console.go:146`）里 —— 迁移时**按实测位置写**，顺手把这个指错修掉。

**为什么不用"静态守卫测试"代替注释**（记录一个被否掉的方案，避免后续重复讨论）：那样会新增一条守卫，其失败模式是"新增第 4 个产生点时变红"。P1a 是**去产品化 + shrink-only** 批次，新增守卫能力属于改语义，不在本批范围。

---

### 3.1.9 `internal/adapter/buildspec.go` — 2 处（C3）

| 行 | 改成 |
|---|---|
| L17 | `// 大型开源项目编译 + 打包动辄十几分钟到数小时，` |

一句话里两个 token 一起删，句子其余部分（"固定的 10 分钟会把正常编译直接掐断，故必须可配"）完整保留，论证不受影响。

---

### 3.1.10 `internal/adapter/dependency.go` — 2 处（C3）

现在（L209-211）：

```
// 为什么放在这里而不是各 domain Adapter 各写一份：两处（StarRocks FE、
// Pulsar service 端口）语义完全相同，各写一份的下场是超时/错误处理慢慢漂移，
// 于是「同样的故障在两个 Adapter 上判出不同结论」。
```

改成：

```
// 为什么放在这里而不是各 domain Adapter 各写一份：各处的「TCP 端口还在不在」
// 语义完全相同，各写一份的下场是超时/错误处理慢慢漂移，
// 于是「同样的故障在两个 Adapter 上判出不同结论」。
```

**迁走去处**：到底哪两处调用它，由 `starrocks` 与 `pulsar` 各自的 `ObserveDependencies` 实现承载（它们自己会调 `adapter.ProbeTCPAlive`），Core 不需要记录调用者名单。

---

### 3.1.11 `internal/adapter/rollback_verify.go` — 2 处（C3）

L76 现在是回滚语义的对照表：

```
//	csharp/starrocks/pulsar : 真实落盘/远端配置，因此实现 VerifyRolledBack 而非声明
```

改成：

```
//	csharp 与全部 domain Adapter : 真实落盘/远端配置，因此实现 VerifyRolledBack 而非声明
```

**迁走去处**：该事实已由**编译期断言**承载，比注释更硬 —— `starrocks/verify.go:52` 与 `pulsar/verify.go:38` 各有 `var _ adapter.RollbackVerifier = (*Adapter)(nil)`。Core 侧不需要点名产品。

---

### 3.1.12 `internal/adapter/environment.go` — 1 处（C3）

L62 `Image` 字段注释：`// 如 golang:1.22 / openjdk:21 / starrocks/allin1-ubuntu` → `// 如 golang:1.22 / openjdk:21 / ubuntu:22.04`

理由：这是"镜像名举例"，作用是说明 `Image` 接受任意镜像串。换成同为第三方的 `ubuntu:22.04` 语义不变，且**不丢任何事实**（这不是产品事实，只是示意）。

---

### 3.1.13 `internal/adapter/param_validation.go` — 1 处（C3）

L28 `// 这与 N43（StarRocks BE 对未知 key 返回 200 却什么都不做）同一族缺陷：` → `// 这与 N43（目标对未知 key 返回 200 却什么都不做）同一族缺陷：`

**迁走去处**：N43 的具体行为（谁的哪个接口返回 200 却不生效）迁到 `starrocks/component.go` 的 `ApplyBEConfig`（`starrocks/component.go:105`）注释。

---

### 3.1.14 `internal/adapter/result.go` — 1 处（C3）

L57 `// 今天唯一的产生方：StarRocks FE 的「实验前是静态参数」。真机实测（§1.3）` → `// 今天唯一的产生方：「实验前是静态参数」的那类读数。真机实测（§1.3）`

**迁走去处**：实测过程（`admin set` 对 IsMutable=false 的参数成功、状态被翻成 true、复现用的 `audit_log_json_format` 前后值表）在 `param_reconcile.go:61-68` 保留（那几行不含 token），并由 `starrocks/component.go:132` 的 `ParamEvidence{StaticAtStart: …}` 填充点承载"谁产出这个状态"。

---

## 3.2 测试文件（8 个，105 处）+ 2 个仅造边的文件

**判据（P1-pre §5.1 原文）**：**断言里是否出现具体产品名 / 适配器 ID**。出现 ⇒ 验的是产品，迁到 `tests/`；不出现 ⇒ 验的是 Core，留原地改桩。

| # | 文件 | 违规 | 断言里有产品/适配器 ID？ | 处置 | 理由 |
|---|---|---:|---|---|---|
| 1 | `dependency_gate_e2e_test.go` | 60 | **是**（`starrocks-be` / `pulsar-service` / `TestPulsarUnconfiguredSideIsNotProbed` 等 14 个标识符 + 32 处字符串） | **迁出** | 验的是"某产品未配置时不得猜探测"，产品就是被测对象 |
| 2 | `dependency_starrocks_configs_test.go` | 10 | **是**（`TestStarrocksThreeConfigsLandInDifferentStages`、`STARROCKS_BE_HTTP`） | **迁出** | 三配置落在三个阶段，是产品专属验收 |
| 3 | `dependency_snapshot_e2e_test.go` | 7 | **是**（`starrocks.New(...)`、`t.Setenv("STARROCKS_BE_HTTP")`） | **迁出** | 用真实 Adapter 验 Snapshot 的两条边界，产品是"一个能跑的真实实现"且断言含其配置键 |
| 4 | `registry_test.go` | 8 | **否** | **留，改桩** | 断言是 `ResolveDomainByID` / `SetStatus` 的注册表语义；`"starrocks-adapter"` 只是"某个 ID 的字符串" |
| 5 | `dependency_reconcile_test.go` | 6 | **否** | **留，改桩** | 断言是"说明文字必须含 ID 与缺哪个配置键"的**形态**；ID 取值无关 |
| 6 | `param_reconcile_static_test.go` | 6 | **是**（白名单键是 `adapter/starrocks/starrocks.go` 等**真实文件路径**） | **迁出** | 路径不能中性化（不真实的白名单项是死豁免），只能随守卫一起迁 |
| 7 | `config_shape_test.go` | 4 | **是**（`domainConfigAdapters` 键是 `pulsar/pulsar.go` / `starrocks/starrocks.go` 真实路径） | **迁出** | 同上 |
| 8 | `param_reconcile_test.go` | 4 | **否** | **留，改桩** | 断言是判据树逐格对表（`ParamCatalogMutableSetOnly` 的语义），"pulsar" 只出现在 `t.Run` 的子测试名与一句注释里 |
| 9 | `practical_effect_builtin_test.go` | **0** | **是**（`"goadapter"` / `"jsadapter"` 适配器 ID） | **迁出** | 要清 `adapter→jsadapter` 边；且断言的是"这两个内置 Adapter 填了阈值" = 适配器接线 |
| 10 | `practical_effect_noise_floor_test.go` | **0** | **是**（说的是 `goadapter` 的实测 rel_sd） | **迁出** | 要清 `adapter→goadapter` 边；断言的是该产品自己的实测噪声带 |

> #9 / #10 文本违规为 0，不在 P1-pre §3 的 22 行表里，但按 §4 的边归属是 P1a 范围（§0.2 第 4 条）。

### 3.2.1 留原地改桩的 3 个文件，逐处改法

**`registry_test.go`（8 处 C2，全在 2 个测试里）**

`"starrocks-adapter"` → `"test-domain-adapter"`，共 8 处：L173、L177、L178、L179（`TestRegistryResolveDomainByID`）、L248、L252、L255、L258（`TestRegistryResolveExcludesDisabledDomain`）。

断言强度**不变**：每处都是 `m.AdapterID != "…"` / `ResolveDomainByID("…")` / `SetStatus("…", …)` 的**同串自比**，换成一个非空的中性 ID 后仍然证明"按 ID 注册 → 按同一 ID 解析 → 停用后解析不到"。已验证 `Registry.Register` 对 `AdapterID` 的唯一约束是"非空"（`registry.go:317`），⇒ 无格式风险。

**`dependency_reconcile_test.go`（6 处：5 C2 + 1 C3，全在 `TestGateNotProbedNotesCarryReason`）**

| 行 | 现在 | 改成 |
|---|---|---|
| L439 | `// 只给 ID 时用户看到「starrocks-be 未探测」，不知道要设哪个环境变量。` | `// 只给 ID 时用户看到「svc-be 未探测」，不知道要设哪个环境变量。` |
| L442 | `NotProbedFact("starrocks-be", "http", "",` | `NotProbedFact("svc-be", "http", "",` |
| L443 | `"STARROCKS_BE_HTTP 未配置，无法确定 BE 端点，未做 BE 健康探测", 1)` | `"SVC_BE_ENDPOINT 未配置，无法确定 BE 端点，未做 BE 健康探测", 1)` |
| L446 | `GateDependencies(withDecl([]string{"starrocks-be"}, fact), …)` | `… []string{"svc-be"} …` |
| L451 | `!strings.Contains(v.NotProbedNotes[0], "starrocks-be")` | `… "svc-be")` |
| L452 | `!strings.Contains(v.NotProbedNotes[0], "STARROCKS_BE_HTTP")` | `… "SVC_BE_ENDPOINT")` |

断言强度**不变**：说明文字由 `f.ID + "：" + f.NotProbed` 拼成（`dependency_reconcile.go:946`），改后仍然断言"必须含 ID"与"必须含缺哪个配置键"两件事 —— 这正是该测试的论旨（"用户能不能自救"）。

**`param_reconcile_test.go`（4 处：2 C2 + 2 C3）**

| 行 | 现在 | 改成 |
|---|---|---|
| L35 | `// StarRocks FE 的 `admin set` 对 IsMutable=false 的参数照样成功、值真的变，` | `// 真机实测：「就地变更」命令对 IsMutable=false 的参数照样成功、值真的变，` |
| L71 | `name: "pulsar：不在可变集里 ⇒ PARAM_NOT_IN_CHANGEABLE_SET（判不到拼错，不猜）",` | `name: "可变集读数：不在可变集里 ⇒ PARAM_NOT_IN_CHANGEABLE_SET（判不到拼错，不猜）",` |
| L78 | `name: "pulsar：不在可变集里且作用域未观测 ⇒ 仍不可判（先收紧）",` | `name: "可变集读数：不在可变集里且作用域未观测 ⇒ 仍不可判（先收紧）",` |
| L209 | `// pulsar 侧：不在可变集（对账）优先于「不可判」。` | `// 可变集读数侧：不在可变集（对账）优先于「不可判」。` |

⚠️ L71/L78 是 `t.Run` 的**子测试名**（`cases` 表的 `name` 字段）。改它会让子测试名变化 ⇒ 若有人用 `-run '…/pulsar：内存'` 这类精确过滤会失效。已验证仓库与 CI 无此类过滤（`grep -rn "pulsar：" .github/ scripts/` 无命中）⇒ 可改。

L35 的实测事实（`admin set` 对静态参数照样成功）**保留在句中**，只删产品名与 SQL 名。

### 3.2.2 迁出文件落地时的必改点（除 `package` 行外）

| 文件 | 必改 | 原因 |
|---|---|---|
| `dependency_gate_e2e_test.go` | 重写 L4-6 的"为什么放在外部测试包（adapter_test）：要 import starrocks/pulsar/goadapter，它们在内部测试包里会形成循环依赖" | 理由已不成立。新理由：**Core 不得依赖具体 Adapter（positioning §10.1），故以真实产品为被测对象的用例只能落在 `tests/`** |
| `dependency_snapshot_e2e_test.go` | 无（`package` 行 + 路径前缀） | — |
| `dependency_starrocks_configs_test.go` | 无（`package` 行） | 文件名保留（`tests/` 是明确允许出现产品名的层，改名会断 git history，见 §4.3） |
| `practical_effect_builtin_test.go` | 无 | — |
| `practical_effect_noise_floor_test.go` | 无 | — |
| `param_reconcile_static_test.go` | `root := filepath.Join("..")` → `root := filepath.Join("..", "internal")` | `go test` 工作目录 = 包目录；原在 `internal/adapter` 故 `..` = `internal/`，迁到 `tests/adapterwiring` 后 `..` = 仓库根。白名单键（相对 `internal/`）**一字不改**，守卫语义完全不变 |
| `config_shape_test.go` | 新增常量 `const adapterDir = "../internal/adapter"`；L50 `filepath.Join(".", …)` → `filepath.Join(adapterDir, …)`；L88 `os.ReadDir(".")` → `os.ReadDir(adapterDir)`；L109 `filepath.Join(pkg, f.Name())` → `filepath.Join(adapterDir, pkg, f.Name())` | 同上。读的是 `internal/adapter` 的源码文本，路径必须指对，否则 `t.Fatalf("读取 %s 失败")` 直接红（**这是好事：路径写错会立刻失败，不会静默变绿**） |

---

# 4. 依赖边清零（4 条边 / 5 个文件）

## 4.1 逐边处置

| 边 | 制造文件 | 处置 | 结果 |
|---|---|---|---|
| `adapter → goadapter` | `dependency_gate_e2e_test.go`(L28)、`dependency_snapshot_e2e_test.go`(L21)、`practical_effect_builtin_test.go`(L7)、`practical_effect_noise_floor_test.go`(L7) | 4 个文件全部**迁出** | 边消失 |
| `adapter → jsadapter` | `practical_effect_builtin_test.go`(L8) | 迁出 | 边消失 |
| `adapter → pulsar` | `dependency_gate_e2e_test.go`(L29) | 迁出 | 边消失 |
| `adapter → starrocks` | `dependency_gate_e2e_test.go`(L30)、`dependency_snapshot_e2e_test.go`(L22)、`dependency_starrocks_configs_test.go`(L28) | 迁出 | 边消失 |

**为什么这 5 个文件一律"迁出"而不"改桩"**：边上这 4 个目标是**具体 Adapter 包**。改桩意味着把 `starrocks.New(...)` 换成手写桩 —— 但按 `P1-pre §5.2`，「迁移不得降低覆盖」要求保留**真实 Adapter**；而这 5 个文件的断言（`starrocks-be` 事实 ID、`STARROCKS_BE_HTTP` 环境变量、goadapter 的实测 rel_sd）**只有真实 Adapter 能产出**。改桩等于把断言换成空断言。⇒ 只能迁。

**注意 `internal/adapter` 是顶层包（`checkedFlatDirs`）**：它只扫 `internal/adapter/*.go` 这一层。迁出 7 个文件后，该层仍有 **42 个 `_test.go`**（原 49 个），覆盖不受影响 —— 详见 §4.4。

## 4.2 迁移落地目录与包名

```
tests/
├── core_hygiene_test.go          ← 现有，package e2e（不动）
├── e2e_test.go / p4_… / p5_… / p6_…   ← 现有，package e2e（不动）
└── adapterwiring/                ← 新增（本批建立范式）
    ├── dependency_gate_e2e_test.go            (原 60 → 0)
    ├── dependency_snapshot_e2e_test.go        (原 7  → 0)
    ├── dependency_starrocks_configs_test.go   (原 10 → 0)
    ├── practical_effect_builtin_test.go       (原 0，仅造边)
    ├── practical_effect_noise_floor_test.go   (原 0，仅造边)
    ├── param_reconcile_static_test.go         (原 6  → 0)
    └── config_shape_test.go                   (原 4  → 0)
```

- **包名**：`package adapterwiring`（全部是 `_test.go`，Go 允许只含测试文件的包；`go build ./...` 不构建它，`go test ./...` 会跑它）。
- **不拆成两个包**：这 7 个文件的**唯一共同点**就是 §5.1 判据那一句 ——「断言/数据里允许出现具体产品与适配器 ID」。拆成"接线"和"静态守卫"两个包会多出一份 `repoRoot` 常量与多一个 `go test` 目标，收益为零。包名 `adapterwiring` 覆盖不了"静态守卫"的字面含义，因此**必须在包内放一个说明**：建议在 `config_shape_test.go` 顶部（或新建 `doc_test.go`）写一段包级注释：

  > `Package adapterwiring` 承载从 `internal/adapter` 顶层迁出的验收用例。它们曾因"用真实 Adapter / 引用真实产品文件路径"而无法留在 Core（positioning §10.1）。本包**允许**出现具体产品名与适配器 ID —— 这是它的职责，不是疏漏。
- **目录为何在 `tests/` 下而不是 `internal/` 下**：`tests` 已在 corehygiene 的 `exemptDirs`（`naming.go:66-75`，`"tests"` 在 L73）里；且 `deps.go` 的边起点只来自 `checkedPackages`/`checkedFlatDirs`（`deps.go:236`），`tests/` 不可能成为 Core 边起点。⇒ 迁移后不会产出"新边"。

## 4.3 两个"要不要改名"的决定

| 问题 | 决定 | 理由 |
|---|---|---|
| 迁出的文件要不要去掉文件名里的 `starrocks`（`dependency_starrocks_configs_test.go`）？ | **不改名** | `tests/` 是被明确定义为"允许保留真实 Adapter"的层，文件名不参与任何判定；改名会断 git history（`git log --follow` 失效）。若未来要求统一，属于 `tests/` 的目录规整任务，不在 P1a。 |
| 迁出的测试函数名要不要去掉产品名（`TestPulsarUnconfiguredSideIsNotProbed`）？ | **不改名** | 同 §3.2.1 的子测试名讨论：这些名字在 `tests/` 里不违规，且它们是**审计线索**（"哪个产品的哪条缺陷被这条测试钉住"）。去掉会让"缺陷 → 回归测试"的追溯断掉。 |

## 4.4 覆盖度分析：迁出 7 个文件会不会失去覆盖？

**结论：不会丢覆盖，但会丢"就近可见性"，且该风险已被守卫接管。**

| 维度 | 影响 |
|---|---|
| 断言是否还在跑？ | 在。`go test ./...` 会跑 `tests/adapterwiring`；`go test ./tests/...` 也会。**7 个文件的全部用例、原始输入、独立预期值 100% 保留**（P1-pre §5.2 三条件逐条满足） |
| `internal/adapter` 包内测试会不会变少？ | 会：49 → 42 个 `_test.go`。但迁出的 7 个**没有一个是 `package adapter` 的内部测试**（5 个是 `package adapter_test`，2 个虽是 `package adapter` 但只用导出符号 `ParamEvidence` 与自己的辅助函数，已核对 `param_reconcile_static_test.go` 全部符号：`ParamEvidence`(导出) + 文件内 `scanParamEvidenceLiterals`/`hitLines`/`paramEvidenceAllowed`；`config_shape_test.go` 全部符号都是文件内变量与 `os`/`path/filepath`/`strings`）⇒ **不需要导出任何内部符号**，不存在"为了迁出而扩大 API 面"的问题 |
| 唯一的真实损失 | `go test ./internal/adapter` 单跑时不再覆盖这 7 个文件的断言。 |
| 用什么补 | **不需要补，因为不变量已被守卫接管**：任何人往 `internal/adapter/*.go` 顶层重新 `import` 具体 Adapter ⇒ 依赖边 0→1 ⇒ `corehygiene` 报 `added` ⇒ `TestNoProductNamesInCoreHygiene` 变红（`tests/core_hygiene_test.go:43-45` 有"新增依赖边"明细输出）。也就是说"这 7 个测试不该回 `internal/adapter`"这件事**由结构守住，不靠人记**。 |
| 额外风险 | `param_reconcile_static_test.go` 的 `scanParamEvidenceLiterals` 仍然走**全 `internal/`**（改后 root = `../internal`），它对 3 个产品文件的白名单约束**覆盖范围不变**，只是执行入口换了包。 |

---

# 5. 验收判据（可机械执行）

前置（每台机器都要）：
```bash
cd /Users/zmb/study/RSIPlateform
GO=/Users/zmb/rsi-toolchain/go/bin/go
export CGO_ENABLED=0
```

## 5.1 守卫：P1a 目录违规 = 0

```bash
$GO run ./internal/governance/corehygiene/cmd/corehygiene --by-file 2>/dev/null \
 | awk -F'\t' 'NR>1 && $2 ~ /^internal\/adapter\/[^\/]+\.go$/ {s += $3+$4+$5} END {print "P1a违规=" s+0}'
```
**期望**：`P1a违规=0`
（全部清零后这些路径**不再出现在 TSV 里**，`s+0` 保证 0 行时仍输出 `0` 而不是空。）

## 5.2 守卫：跨批联动文件归零 + P1b 未被提前做

```bash
# ① controlplane/component.go 必须清零
$GO run ./internal/governance/corehygiene/cmd/corehygiene --by-file 2>/dev/null \
 | awk -F'\t' 'NR>1 && $2=="internal/controlplane/component.go" {s += $3+$4+$5} END {print "cp/component.go=" s+0}'
# 期望：cp/component.go=0

# ② P1b 剩余 17 个文件的计数必须与 §1.2 表逐行一致（合计 145）
$GO run ./internal/governance/corehygiene/cmd/corehygiene --by-file 2>/dev/null \
 | awk -F'\t' 'NR>1 && $2 ~ /^internal\/controlplane\// {print $2, $3+$4+$5; s += $3+$4+$5} END {print "P1b剩余=" s+0}'
# 期望：17 行，且末行 P1b剩余=145
```

## 5.3 守卫：全仓无新增身份、无待扣账、依赖边下降

```bash
$GO run ./internal/governance/corehygiene/cmd/corehygiene | grep 'status='
```
**期望**（逐字）：
```
status=PASS  基线违规=265  当前违规=265  基线依赖边=20  当前依赖边=20
```
- `status=PASS` 同时意味着 `added` 与 `removed` **都为空** ⇒ 没有新增身份、也没有待扣账。
- 265 = 473 − 154 − 54；20 = 24 − 4（推导见 §1.3）。
- 若出现 `status=FAIL` 且明细里只有 `已消除但基线未扣除` ⇒ 只是忘了做 5.6；若有任何 `新增违规` / `新增依赖边` ⇒ **必须改代码，禁止 regenerate**。

## 5.4 依赖边：`internal/adapter` 顶层零产品/Composition Root 依赖（直接证据）

```bash
grep -rn 'rsi-platform/internal/adapter/\(goadapter\|jsadapter\|pulsar\|starrocks\|bootstrap\)' internal/adapter/*.go
echo "exit=$?"
```
**期望**：无任何输出，且 `exit=1`。
（这条比看总数更直接：它把"4 条边"落到"零 import"这个可 grep 的事实上。）

## 5.5 基线：shrink-only 且与代码同 commit

```bash
git show --stat HEAD | grep 'core-hygiene-baseline.json'
grep -c '"path"' docs/governance/core-hygiene-baseline.json   # 期望 265（原 473）
grep -c '"from"' docs/governance/core-hygiene-baseline.json   # 期望 20（原 24）
git status --porcelain docs/governance/core-hygiene-baseline.json  # 期望空（已随 commit 落地）
```
再生成方式（唯一写路径，`added` 非空会直接拒绝写盘）：
```bash
RSI_COREHYGIENE_UPDATE=1 $GO test ./internal/governance/corehygiene -run TestRegenerateBaselineShrinkOnly -v
```
口径指纹必须仍是 `9917e827358cac4f`（本批不动 `checkedPackages`/`checkedFlatDirs`，见 §0.1）⇒ 不会报 `ErrDirDigestMismatch`。

## 5.6 构建 / vet / gofmt

```bash
$GO build ./...          # 期望 exit 0
$GO vet ./...            # 期望 exit 0
```
gofmt **只判本批改动与新增文件**（仓库有 104 个既有未格式化文件，全仓判据不可用 —— 这是实测事实，不是借口）：
```bash
gofmt -l \
  internal/adapter/component.go internal/adapter/manifest.go internal/adapter/param_reconcile.go \
  internal/adapter/context.go internal/adapter/dependency_reconcile.go internal/adapter/config_snapshot.go \
  internal/adapter/skip_cause.go internal/adapter/target_rejection.go internal/adapter/buildspec.go \
  internal/adapter/dependency.go internal/adapter/rollback_verify.go internal/adapter/environment.go \
  internal/adapter/param_validation.go internal/adapter/result.go \
  internal/adapter/starrocks/component.go internal/adapter/pulsar/component.go \
  internal/controlplane/component.go internal/replay/executor.go \
  internal/adapter/registry_test.go internal/adapter/dependency_reconcile_test.go \
  internal/adapter/param_reconcile_test.go tests/adapterwiring/*.go
# 期望：空输出
```

## 5.7 测试

### 5.7.0 先记住：本仓库**没有任何**"跑一次就全绿"的命令

实测（§0.1）证明两件事，任何验收判据都必须先满足它们：

| 事实 | 证据 |
|---|---|
| `./tests/...` 非确定性 | 同一 commit 连跑三次，红灯分别是 `TestP6PulsarEndToEnd` / `TestP5KnowledgeExtraction` / `TestP4EndToEndOptimization` |
| **`./internal/...` 也非确定性** | 并行跑一次全绿；`-p 1` 串行跑（4:11）却红了 6 条：`internal/adapter` 的 `TestDockerExecutorRealTimeout` + `internal/adapter/starrocks` 的 5 条 compaction 用例。而**单独重跑这 6 条又全绿**（starrocks 5 条 `ok 7.774s`） |

**根因是外部环境依赖，不是（只）CPU 争抢**：
- `TestDockerExecutorRealTimeout`（`executor_docker_test.go:589`）：断言"1s 超时的容器命令必须报超时"，**自带 1 秒时间窗**。实测**同一条测试连跑两次，一次 PASS(1.35s)、一次 FAIL(1.20s)**，代码零改动 ⇒ 真抖动。
- starrocks 那 5 条（`compaction_bench_test.go:405` 等）：走真实 StarRocks FE/BE 集群，集群忙时红。

⇒ **`-p 1` 不是解法**（它把全量从 ~2 分钟拉到 4:11，窗口更长、更容易撞上抖动）。判据必须分两层：

### 5.7.1 Tier A：确定性判据（必须全绿）

用 `-skip` 把**已证实的抖动源**明确排除后，剩下的必须全绿。`-skip` 需要 Go ≥1.21，本仓库工具链 1.22.5 已验证可用。

```bash
$GO test ./internal/adapter -count=1 -skip 'TestDockerExecutorRealTimeout'
$GO test ./internal/adapter/starrocks -count=1 \
  -skip 'TestBenchmarkCompactionMode|TestValidateCorrectnessCompactionMode|TestBenchmarkEngineCompactionMode|TestBenchmarkStaticModeUnaffectedByCompactionKeys|TestStarRocksValidateCorrectness'
$GO test ./internal/adapter/pulsar ./internal/controlplane ./internal/replay ./internal/governance/corehygiene -count=1
```
**期望**：上述命令全部 `ok`（第 3 条一次覆盖 4 个包）。
实测基线（改动前，各连跑两次均稳定）：`adapter` 25s / 30s 全绿；`starrocks` 0.56s / 0.57s 全绿。

> 为什么跳过的这 6 条**不会漏掉本批的回归**：它们验的是 Docker 执行器超时与 compaction 压测（走真实集群），与本批改动（领域能力接口 + 注释中性化）零重叠。本批的行为等价性由 §5.7.2 的 4 条 canary 负责。

### 5.7.2 定向回归与门禁（也必须直接全绿，不走差分）

本批独有的 3 组用例。它们全部是确定性的（不依赖 Docker / 集群），因此**要求直接全绿**，不允许用差分糊过去。

**（a）行为等价性 4 条 canary**：
```bash
$GO test ./internal/controlplane -count=1 -run 'TestDomainCapabilities|TestSupportsDomainOpDispatch' -v
```
**期望**：`TestDomainCapabilitiesStarRocks` / `TestDomainCapabilitiesPulsar` / `TestDomainCapabilitiesDemoNil` / `TestSupportsDomainOpDispatch` **全 PASS**，且 `component_test.go` **零改动**（这是 §2.4 设计的验收点）。

**（b）迁出用例（必须仍然通过）**：
```bash
$GO test ./tests/adapterwiring/ -count=1 -v
```
**期望**：7 个文件的全部用例 PASS，且 `ok  rsi-platform/tests/adapterwiring`。

**（c）门禁**：
```bash
$GO test ./tests -count=1 -run TestNoProductNamesInCoreHygiene
```
**期望**：PASS。
> ⚠️ 测试函数名是 `TestNoProductNamesInCoreHygiene`（`tests/core_hygiene_test.go:26`）。CLI 报错信息里的 `-run TestNoProductNamesInCore` 是过期文案，**跑它会匹配 0 条测试并静默通过** —— 这是假通过，务必用完整名。

### 5.7.3 Tier B：环境相关判据（只判"失败集合不新增"）

覆盖 Tier A 排除掉的部分：`./internal/...` 全量（含 Docker / 真实 StarRocks 集群）+ `./tests/...`。

```bash
# ① 改动前存快照（**必须在动代码之前跑**，且与改动后同一跑法）
$GO test ./internal/... ./tests/... -count=1 2>&1 | grep -E '^--- FAIL' | sed 's/ (.*//' | sort -u > /tmp/tierb_before.txt
# ② 改动后
$GO test ./internal/... ./tests/... -count=1 2>&1 | grep -E '^--- FAIL' | sed 's/ (.*//' | sort -u > /tmp/tierb_after.txt
# ③ 只判"新增"
comm -13 /tmp/tierb_before.txt /tmp/tierb_after.txt
# 期望：空
```

**④ 对每个"新增失败"必须重跑一次再定性**（因为同一条测试会自红自绿）：
```bash
$GO test ./<pkg> -count=1 -run '<新增失败的测试名>' -v
```
**判据**：两次都红 ⇒ 本批真回归，必须修；任一次绿 ⇒ 抖动，记入已知红名单，不算回归。

**已知红名单（与本次无关，必须排除说明）**：
| 测试 | 归属 |
|---|---|
| `TestP4EndToEndOptimization` | 团队任务 #6 已登记："P4 e2e 的 Pareto Front 为空（既有缺陷，非 P1-env 引入）" |
| `TestP6PulsarEndToEnd` | P1-env 的 Pulsar e2e 环境问题（未修） |
| `TestP5KnowledgeExtraction` | 环境相关，实测非每次红 |
| `TestDockerExecutorRealTimeout` | 自带 1s 时间窗，实测同一条连续两次一 PASS 一 FAIL |
| starrocks 的 5 条 compaction 用例 | 依赖真实 StarRocks 集群，集群忙时红 |

**耗时**：`./tests/` 单跑 400s 级别；`./internal/... ./tests/...` 合计约 6–8 分钟。Tier B 只需在提交前跑**一次**（改动前 + 改动后各一次）。日常迭代只跑 Tier A（约 40s）。

## 5.8 契约：前端与 API 响应结构零改动

```bash
cd web && npx tsc --noEmit      # 期望 exit 0（本次不改 web/，应天然通过）
git status --porcelain web/     # 期望空 ⇒ 本批**没有**改前端
git diff --stat -- internal/controlplane/dto.go   # 期望空 ⇒ DomainCapability DTO 未变
```
后端的契约点（`cmd/rsi-web/main.go:908-928`）不在本批改动范围内，`Registry.InvokeDomainOperation` 签名不变 ⇒ 无需改。

---

# 6. 风险与待明确

## 6.1 已确认无风险（有验证依据）

| 事项 | 依据 |
|---|---|
| **不会破坏 `tsc` / 前端** | 本批不改 `web/`；`DomainCapability` DTO（`internal/controlplane/dto.go:91-113`）字段不变；`invokeComponentOp` 的请求/响应结构不变；前端只消费 `c.available`(bool) 与 `c.label`（`ProgramPage.tsx:322/324`），`Available` 的取值集合经 §2.4 逐项对表后**与改动前完全相同** |
| **不会改变 API 响应结构** | `POST /programs/:id/component/:op` 的成功体（`status`/`metrics`/`data`/`error`）与失败体（400 + `{"error": …}`）均不变。未知 op 的错误文案经 §2.5 的 `default` 分支保持为 `未知领域操作: %s`，**逐字不变** |
| **不会动已冻结的契约** | `Manifest` 结构体**不加字段**（只加一个方法）；`freeze_hash` / `ComputeContractHash` 只吃 `Manifest` 的字段（`manifest.go:181-182` 明确"本字段不参与任何哈希"），加方法不影响序列化 ⇒ 缓存/回放零波及 |
| **不会让守卫口径漂移** | `checkedPackages` / `checkedFlatDirs` 未改 ⇒ `CoreDirDigest` 仍是 `9917e827358cac4f` ⇒ 再生成基线不会报 `ErrDirDigestMismatch` |
| **`files_scanned` 503→496 不影响判定** | `check.go` 只在 `==0` / `<=0` 两处使用该值 |
| **新增导出 API 都有消费者**（AGENTS.md 硬要求） | `DomainOperationInvoker` → `controlplane.supportsDomainOp` + `InvokeDomainOperation`；`DomainStateRestorer` → `controlplane.restoreComponentConfig` + `replay.restoreComponentConfig`；`Manifest.DeclaresDomainOperation` → 两个产品 Adapter 的 `SupportsDomainOperation`。**无悬空指针、无无消费者字段** |
| **`internal/replay` 不在守卫范围** | `naming.go:34-45` 的 `checkedPackages` 无 `internal/replay` ⇒ 它的注释即使留着产品名也不计入 473；但本批因编译必须改其两处类型断言，顺手把注释也中性化（零成本、避免下一个人困惑） |

## 6.2 真实风险（需要 lead 知情）

**R1（高）：本仓库没有任何"跑一次就全绿"的命令，非确定性会掩盖本批引入的回归。**

不是只有 `tests/` 非确定 —— `./internal/...` 也是（§5.7.0 有实测）：并行一次全绿、`-p 1` 串行红了 6 条，而这 6 条单独重跑全绿；其中 `TestDockerExecutorRealTimeout` **同一条连跑两次一 PASS 一 FAIL**。

后果：如果本批真的弄坏了某条用例，它可能被"这次恰好红了别的"掩盖；**反过来更危险** —— 抖动造成的红会被误当成"本批弄坏了"，然后有人去"修"一个不存在的 bug。

缓解（三条都是强制的）：
1. **Tier A 必须全绿**（§5.7.1，`-skip` 排除 6 个已证抖动源，约 40s）—— 这是本批的**唯一**"确定性"承诺。
2. Tier B（`./internal/...` + `./tests/...` 全量）只做**差分**，且对每个"新增失败"**重跑一次再定性**（两次都红才算回归）。
3. `./tests/adapterwiring/`（新迁入的 7 个文件）**不走差分，必须直接全绿**。

**R2（低）：`Broker` / `Compaction` / `BE` / `FE` 这些产品词汇仍然留在 Core。**
它们不在词表（`productTokens = {starrocks, pulsar}`）里，守卫抓不到。例如 `CapDomainBrokerMetrics`（`manifest.go:72`）、`staticParamWarnings` 里的 "IsMutable"（`param_reconcile.go:302-313`）。
**本批不改**，理由：改它们要动常量名/用户可见文案（后者是 API 输出），属改语义；且 positioning §10.1 只禁词表内的产品名。**登记为下一轮（若 lead 要把词表扩到领域词汇）的输入。**

**R3（中）：守卫不可见的产品专属内容 —— 本批只解决了 2 处，剩 1 处必须单独立项。**

本批实测发现 3 处不含 token（不计入 154）的产品专属内容：

| # | 位置 | 处置 | 归属 |
|---|---|---|---|
| 1 | `config_snapshot.go:11-19` 代码示例里的 `/admin/v2/brokers/...` 端点 | **本批改**（换占位符，反例论旨不变） | P1a（§3.1.6） |
| 2 | `param_reconcile.go:262` 注释里的 `admin set` | **本批改**（与 L61 是同一事实，不能一半一半） | P1a（§3.1.2） |
| 3 | `param_reconcile.go:302-313` `staticParamWarnings` **用户可见文案**里的 `admin set` | **单独立项**，见下 | P1a 之后、P1b 之前 |

**第 3 处为什么要单独立项、且不能只换措辞**：
- 它经 `Result.Warnings []string`（`result.go:63`，有 `json:"warnings,omitempty"`）成为 **API JSON 字段的内容**；
- 真正的问题不是措辞，而是这段文案**由 Core 自己拼装**，解释的是「`IsMutable` 静态参数 ⇒ 运行时可能未生效 + 状态不可回滚」这套**产品语义**。换成中性说法，Core 里仍留着"某个产品的一套解释"，第二个产品套上去就是错的。
- 正解：文案由**产生方给** —— `ParamEvidence` 增加一个由 Adapter 填的 warning 字段，Core 只透传、不再拼。

**该任务立项时必须写进「关键交付」的两点**（否则会做成半成品）：
1. **`param_reconcile_test.go:128` 的断言必须同 commit 改**（它断言 `strings.Contains(rep.Warnings[0], "不能据此判定")`）；同文件 L125 还断言了 `len(rep.Warnings) != 2`。
2. **契约面已核实，范围可精确界定**：`ParamEvidence` 的 json tag 数 = **0**、无 `.proto`、不出现在任何 DTO ⇒ **加字段本身不构成对外契约变更**；真正的对外面是 `Result.Warnings` 的**文案内容**。前端 `grep -rn "warnings" web/src/` **0 命中** ⇒ 无解析风险，但它是 API JSON 可见字段，仍需一次"无断言依赖"确认。

⇒ **P1a 完成后 `internal/adapter` 顶层"文本违规 = 0"，但"语义产品耦合 ≠ 0"（剩 1 处，已立项）。** 这一条必须写在 P1a 的 PR 描述里，不要让人误以为 `adapter` 已彻底产品无关。

**R4（低）：两个既有笔误被本批"看到但没修"。**
`skip_cause.go:156` 注释里把码名写成 `PARAM_NOT_CHANGEABLE`（实际是 `PARAM_NOT_IN_CHANGEABLE_SET`，见 `skip_cause.go:181`）；`param_validation_test.go` / `n6_version_drift_scope_test.go` 等 3 个文件 gofmt 不干净。
**故意不修**：与本批无关的改动混进来会让 diff 意图不纯、review 成本上升。建议单独开一个"P1 顺手清理"提交。

**R5（低，需 lead 拍板）：P1b 的范围变小了。**
P1b 从 18 文件 / 199 处 → **17 文件 / 145 处**；边数不变（11 条，`component.go` 不产边）。这**不需要**改 `global-development-plan.md` 的 P1b 行（工作量变小不需要审批），但**必须**在 P1a 的 PR 描述里写明"54 处已由 P1a 顺带清零" —— 否则 P1b 交付时会被问"为什么少了 54 处"。

## 6.3 已拍板项（2026-12-08 lead 裁决，全部落定，无待定项）

| # | 事项 | 裁决 |
|---|---|---|
| Q1 | 迁移目录名 `tests/adapterwiring` | **采纳**。理由：名字自解释（验的是 adapter 接线）；不叫 `tests/adapter` 是为了避免与 `internal/adapter` 包名混淆 |
| Q2 | 顺手修 R4 的两个既有笔误 | **不做**。diff 意图单一优先于顺手清洁 |
| Q3 | `internal/replay/executor.go` 的注释一起中性化 | **做，且必须做**。它虽不在守卫扫描内，但改接口后它必须改代码；注释若还写产品名，就成了"新写的代码里带产品名"，比旧代码更坏 |
| Q4 | 把 `internal/replay` 登记进 `checkedPackages` | **不做**（会改 `CoreDirDigest`，让 P1b/P1f 基线全失效）。**但登记为已知盲区**写进 P1-pre 的盲区清单 —— 已实测 `replay` 内至少还有 2 处产品名残留（`executor.go:152`、`:447-449` 的注释） |
| Q5 | R3 的 3 处语义耦合 | **拆分处置**：其中 2 处（`config_snapshot.go:11-19`、`param_reconcile.go:262`）**本批改**；仅第 3 处（`staticParamWarnings` 文案）**单独立项**，插在 P1a 之后、P1b 之前。详见 R3 |
| Q6 | 验收判据怎么判"绿" | **两层**：Tier A（`-skip` 排除 6 个已证抖动源后必须全绿）+ Tier B（全量差分，新增失败重跑一次再定性）。详见 §5.7.0–5.7.3 |

### 6.3.1 需在计划里新插的任务（唯一一个）

| 字段 | 内容 |
|---|---|
| 任务名 | **P1a-fix1：Core 用户可见文案去产品化（`staticParamWarnings`）** |
| 位置 | P1a 之后、P1b 之前 |
| 位置依据 | 文件属 `internal/adapter`（P1a 的目录），但改的是 API 输出文案 ⇒ 需要一次契约确认；放 P1b 会混淆"controlplane 批次"的边界 |
| 关键交付 1 | `ParamEvidence`（或 `ParamReconcileReport`）新增由 Adapter 填写的 warning 文案字段；Core 的 `staticParamWarnings` 改为透传。消费点 = `starrocks/component.go:132`、`starrocks/starrocks.go:423`、`pulsar/component.go:385` 三个构造点（满足 AGENTS.md 禁无消费者字段） |
| 关键交付 2 | `param_reconcile_test.go:125`（`len(rep.Warnings) != 2`）与 `:128`（`Contains(rep.Warnings[0], "不能据此判定")`）**同 commit 改** |
| 关键交付 3 | 契约确认记录：`ParamEvidence` 无 json tag / 无 proto ⇒ 加字段不改契约；`Result.Warnings` 是 API JSON 字段但前端 `grep "warnings" web/src/` 0 命中 ⇒ 只需确认无其他断言依赖 |
| 判据 | 守卫抓不到（不含词表 token）⇒ **必须另立判据**：`grep -rn "admin set" internal/adapter/*.go` 输出为空，且上述 3 个构造点之外无新增 warning 文案拼装处 |

---

## 附：本批不做的事（防止范围蔓延，逐条列出）

| 不做 | 归属 |
|---|---|
| `internal/controlplane` 其余 17 个文件（145 处） | P1b |
| `internal/optimizer`（22 处 / 4 边） | P1c |
| `internal/benchmark` 的 `serve_benchmark_real_test.go`（1 边 + 私有常量） | P1d |
| `internal/{model,agent}`（8 处 / 2 边） | P1e |
| `internal/{global,knowledge,worker,meta}`（90 处 / 2 边） | P1f |
| 扩词表（`Broker` / `Compaction` / `BE` / `FE`） | 未排期，见 R2 |
| `staticParamWarnings` 的用户可见文案（含 `admin set`） | **P1a-fix1**（本批之后、P1b 之前），见 R3 与 §6.3.1 |
| 把 `internal/replay` 纳入守卫 | 口径变更，见 Q4；**登记为已知盲区** |
| R4 的两个既有笔误（码名笔误、3 个 gofmt 脏文件） | 未排期，见 R4 |
| `internal/adapter/sourceutil` / `bootstrap` / `starrocks` / `pulsar` 的文本 | 已豁免（`naming.go:66-75` 有逐条理由） |

## 附二：本批相对上一个版本新增/变更的约定（便于评审对照）

| 变更 | 内容 |
|---|---|
| **新增** Tier A / Tier B 两层验收判据 | §5.7.0–5.7.3。起因：实测发现 `./internal/...` 与 `./tests/...` **都**非确定性，原规格"`./internal/...` 全绿即硬判据"**是错的，已撤掉** |
| **新增** `-skip` 抖动源清单（6 条） | `TestDockerExecutorRealTimeout` + starrocks 5 条 compaction 用例；实测 `-skip` 后各连跑两次全绿 |
| **变更** R3 由"3 处都不做"改为"2 处本批做、1 处立项" | 起因：把"注释改不改不影响数字"错当成"不该改"。正确判据是**同一文件里同一事实只能有一种写法** |
| **新增** 计划待插任务 `P1a-fix1`（唯一一个） | §6.3.1，含 3 条关键交付与另立判据 |
| **新增** 自我更正的教训（写成判据） | 「改不改不影响守卫数字」≠「不该改」；判断标准是"改完之后，同一文件里同一个事实是否只有一种写法" |
