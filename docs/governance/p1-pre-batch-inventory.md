# P1-pre：P1 批次归属清单与口径整理

> 状态：**P1-pre 产出物**（2026-12-08）
> 作用：**P1a–P1f 的范围依据**。每一批改哪些文件、清零哪些违规、迁移哪些测试，以本文为准。
> 数据来源：`docs/governance/core-hygiene-baseline.json` + `corehygiene --by-file` 实测，非人工估算。
> 上游：`docs/governance/p7a-design.md`、`docs/development/global-development-plan.md` P1-pre

---

## 0. 一句话

Core 现有 **58 文件 / 473 处**产品名违规 + **24 条**依赖边，全部按目录归入 P1a–P1f 六批，**无跨批重叠**。

⚠️ **但守卫能看见的不等于全部**：另有 5 项「不含产品词但语义上是产品专属」的耦合，守卫抓不到、必须进 P1
（见 §8）。P1 的真实工作范围是 **82 个不同文件**（58 个有违规 ∪ 35 个制造依赖边），不是 58。

---

## 1. 权威基线（可复现）

```bash
cd /Users/zmb/study/RSIPlateform
CGO_ENABLED=0 /Users/zmb/rsi-toolchain/go/bin/go run \
  ./internal/governance/corehygiene/cmd/corehygiene | grep status=
# 期望 status=PASS  基线违规=473  当前违规=473  基线依赖边=24  当前依赖边=24

CGO_ENABLED=0 .../go run ./internal/governance/corehygiene/cmd/corehygiene --by-file
# 逐文件 TSV：kind / path / ident / comment / string
```

| 口径 | 值 |
|---|---|
| 扫描文件 | 503 |
| 含违规文件 | **58**（生产 25 / 测试 33） |
| 违规总数 | **473** |
| 　C1 标识符 | 83（仅 3 个生产文件） |
| 　C2 字符串 | 246 |
| 　C3 注释 | 144 |
| 依赖边 | **24**（全部 `kind=test`，制造文件 **35** 个） |
| 口径指纹 | `9917e827358cac4f` |

> ⚠️ `--by-file` 的列序是 **ident / comment / string**，不是「C1/C2/C3」字面顺序。
> 早期文档里「C2=字符串、C3=注释」的写法是错的，以本节为准（C2=注释、C3=字符串）。

---

## 2. 批次归属总表

| 批次 | 目录范围 | 文件 | 生产 | 测试 | C1 标识符 | C2 字符串 | C3 注释 | 违规 | 依赖边 |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| **P1a** | `internal/adapter/` 顶层 | 22 | 14 | 8 | 21 | 59 | 74 | **154** | 4 |
| **P1b** | `internal/controlplane/` | 18 | 5 | 13 | 51 | 116 | 32 | **199** | 11 |
| **P1c** | `internal/optimizer/` | 6 | 2 | 4 | 3 | 4 | 15 | **22** | 4 |
| **P1d** | `internal/benchmark/` | 0 | 0 | 0 | 0 | 0 | 0 | **0** | 1 |
| **P1e** | `model/` + `agent/` + `codingagent/` | 5 | 2 | 3 | 0 | 0 | 8 | **8** | 2 |
| **P1f** | `worker/` + `knowledge/`（含 `domain/`）+ `meta/` + `global/` | 7 | 2 | 5 | 8 | 67 | 15 | **90** | 2 |
| **合计** | | **58** | **25** | **33** | **83** | **246** | **144** | **473** | **24** |

**合计校验**：文件 22+18+6+0+5+7 = 58 ✓；违规 154+199+22+0+8+90 = 473 ✓；C1 21+51+3+0+0+8 = 83 ✓；C2 59+116+4+0+0+67 = 246 ✓；C3 74+32+15+0+8+15 = 144 ✓；边 4+11+4+1+2+2 = 24 ✓

**P1d 是 0 处文本违规**，但仍有 **1 条依赖边**（`benchmark → jsadapter`，由 `serve_benchmark_real_test.go` 制造）。
⇒ P1d 的工作量只有「迁 1 个测试文件」，不是「改 benchmark 逻辑」。

---

## 3. 逐文件归属

### 逐文件归属表

> 列序与守卫一致：**C1 标识符 / C2 字符串 / C3 注释**。

| 批次 | 文件 | 类型 | C1 标识符 | C2 字符串 | C3 注释 | 小计 |
|---|---|---|---:|---:|---:|---:|
| P1a | `internal/adapter/dependency_gate_e2e_test.go` | 测试 | 14 | 32 | 14 | 60 |
| P1a | `internal/adapter/dependency_starrocks_configs_test.go` | 测试 | 2 | 5 | 3 | 10 |
| P1a | `internal/adapter/manifest.go` | 生产 | 0 | 0 | 10 | 10 |
| P1a | `internal/adapter/param_reconcile.go` | 生产 | 0 | 0 | 8 | 8 |
| P1a | `internal/adapter/registry_test.go` | 测试 | 0 | 8 | 0 | 8 |
| P1a | `internal/adapter/dependency_snapshot_e2e_test.go` | 测试 | 3 | 2 | 2 | 7 |
| P1a | `internal/adapter/dependency_reconcile_test.go` | 测试 | 0 | 5 | 1 | 6 |
| P1a | `internal/adapter/param_reconcile_static_test.go` | 测试 | 0 | 3 | 3 | 6 |
| P1a | `internal/adapter/component.go` | 生产 | 2 | 0 | 3 | 5 |
| P1a | `internal/adapter/config_shape_test.go` | 测试 | 0 | 2 | 2 | 4 |
| P1a | `internal/adapter/context.go` | 生产 | 0 | 0 | 4 | 4 |
| P1a | `internal/adapter/dependency_reconcile.go` | 生产 | 0 | 0 | 4 | 4 |
| P1a | `internal/adapter/param_reconcile_test.go` | 测试 | 0 | 2 | 2 | 4 |
| P1a | `internal/adapter/config_snapshot.go` | 生产 | 0 | 0 | 3 | 3 |
| P1a | `internal/adapter/skip_cause.go` | 生产 | 0 | 0 | 3 | 3 |
| P1a | `internal/adapter/target_rejection.go` | 生产 | 0 | 0 | 3 | 3 |
| P1a | `internal/adapter/buildspec.go` | 生产 | 0 | 0 | 2 | 2 |
| P1a | `internal/adapter/dependency.go` | 生产 | 0 | 0 | 2 | 2 |
| P1a | `internal/adapter/rollback_verify.go` | 生产 | 0 | 0 | 2 | 2 |
| P1a | `internal/adapter/environment.go` | 生产 | 0 | 0 | 1 | 1 |
| P1a | `internal/adapter/param_validation.go` | 生产 | 0 | 0 | 1 | 1 |
| P1a | `internal/adapter/result.go` | 生产 | 0 | 0 | 1 | 1 |
| **P1a 小计** | **22 文件** | | **21** | **59** | **74** | **154** |
| P1b | `internal/controlplane/component.go` | 生产 | 38 | 2 | 14 | 54 |
| P1b | `internal/controlplane/resolve_test.go` | 测试 | 2 | 26 | 0 | 28 |
| P1b | `internal/controlplane/discovery_report_test.go` | 测试 | 0 | 20 | 0 | 20 |
| P1b | `internal/controlplane/load_matrix_handler_test.go` | 测试 | 7 | 8 | 1 | 16 |
| P1b | `internal/controlplane/component_test.go` | 测试 | 2 | 13 | 0 | 15 |
| P1b | `internal/controlplane/programs_test.go` | 测试 | 0 | 13 | 2 | 15 |
| P1b | `internal/controlplane/plugin_registry_e2e_test.go` | 测试 | 0 | 12 | 2 | 14 |
| P1b | `internal/controlplane/programs.go` | 生产 | 0 | 8 | 3 | 11 |
| P1b | `internal/controlplane/load_dimensions_exposure_test.go` | 测试 | 0 | 7 | 1 | 8 |
| P1b | `internal/controlplane/dependency_observer_e2e_test.go` | 测试 | 2 | 4 | 0 | 6 |
| P1b | `internal/controlplane/meta_test.go` | 测试 | 0 | 2 | 1 | 3 |
| P1b | `internal/controlplane/builtin_program_config_validation_test.go` | 测试 | 0 | 0 | 2 | 2 |
| P1b | `internal/controlplane/meta.go` | 生产 | 0 | 0 | 2 | 2 |
| P1b | `internal/controlplane/adapter_service_test.go` | 测试 | 0 | 0 | 1 | 1 |
| P1b | `internal/controlplane/dto_qualification_test.go` | 测试 | 0 | 1 | 0 | 1 |
| P1b | `internal/controlplane/environment_fingerprint.go` | 生产 | 0 | 0 | 1 | 1 |
| P1b | `internal/controlplane/n14_rollback_context_test.go` | 测试 | 0 | 0 | 1 | 1 |
| P1b | `internal/controlplane/resolve.go` | 生产 | 0 | 0 | 1 | 1 |
| **P1b 小计** | **18 文件** | | **51** | **116** | **32** | **199** |
| P1c | `internal/optimizer/dependency_gate_test.go` | 测试 | 3 | 4 | 2 | 9 |
| P1c | `internal/optimizer/domain_unknown_apply_skip_test.go` | 测试 | 0 | 0 | 4 | 4 |
| P1c | `internal/optimizer/domain_unknown_test.go` | 测试 | 0 | 0 | 4 | 4 |
| P1c | `internal/optimizer/space.go` | 生产 | 0 | 0 | 3 | 3 |
| P1c | `internal/optimizer/engine.go` | 生产 | 0 | 0 | 1 | 1 |
| P1c | `internal/optimizer/param_injection_wiring_test.go` | 测试 | 0 | 0 | 1 | 1 |
| **P1c 小计** | **6 文件** | | **3** | **4** | **15** | **22** |
| **P1d** | _（无文本违规）_ | — | 0 | 0 | 0 | **0** |
| P1e | `internal/agent/candidate_skip_test.go` | 测试 | 0 | 0 | 2 | 2 |
| P1e | `internal/agent/rollback_qualification_test.go` | 测试 | 0 | 0 | 2 | 2 |
| P1e | `internal/model/program_registry.go` | 生产 | 0 | 0 | 2 | 2 |
| P1e | `internal/agent/agent.go` | 生产 | 0 | 0 | 1 | 1 |
| P1e | `internal/agent/domain_unknown_test.go` | 测试 | 0 | 0 | 1 | 1 |
| **P1e 小计** | **5 文件** | | **0** | **0** | **8** | **8** |
| P1f | `internal/global/global_test.go` | 测试 | 0 | 25 | 2 | 27 |
| P1f | `internal/global/audit_test.go` | 测试 | 0 | 13 | 5 | 18 |
| P1f | `internal/knowledge/domain/domain.go` | 生产 | 2 | 7 | 6 | 15 |
| P1f | `internal/global/closed_loop_test.go` | 测试 | 0 | 14 | 0 | 14 |
| P1f | `internal/knowledge/domain/domain_test.go` | 测试 | 6 | 4 | 0 | 10 |
| P1f | `internal/worker/adapter_identity_test.go` | 测试 | 0 | 4 | 1 | 5 |
| P1f | `internal/worker/executor.go` | 生产 | 0 | 0 | 1 | 1 |
| **P1f 小计** | **7 文件** | | **8** | **67** | **15** | **90** |

## 4. 依赖边归属

| 批次 | 边数 | 涉及制造文件 | 来源包 → 目标 |
|---|---:|---:|---|
| P1a | 4 | 5 | `adapter`→`goadapter`; `adapter`→`jsadapter`; `adapter`→`pulsar`; `adapter`→`starrocks` |
| P1b | 11 | 11 | `controlplane`→`bootstrap`; `controlplane`→`cppadapter`; `controlplane`→`csharpadapter`; `controlplane`→`goadapter`; `controlplane`→`javaadapter`; `controlplane`→`jsadapter`; `controlplane`→`phpadapter`; `controlplane`→`pulsar`; `controlplane`→`pyadapter`; `controlplane`→`rustadapter`; `controlplane`→`starrocks` |
| P1c | 4 | 8 | `optimizer`→`goadapter`; `optimizer`→`jsadapter`; `optimizer`→`rustadapter`; `optimizer`→`starrocks` |
| P1d | 1 | 1 | `benchmark`→`jsadapter` |
| P1e | 2 | 8 | `agent`→`jsadapter`; `agent`→`rustadapter` |
| P1f | 2 | 2 | `worker`→`bootstrap`; `worker`→`goadapter` |


### 依赖边 → 制造文件明细

**P1a**（4 条边）

- `internal/adapter/dependency_gate_e2e_test.go` → goadapter, pulsar, starrocks
- `internal/adapter/dependency_snapshot_e2e_test.go` → goadapter, starrocks
- `internal/adapter/dependency_starrocks_configs_test.go` → starrocks
- `internal/adapter/practical_effect_builtin_test.go` → goadapter, jsadapter
- `internal/adapter/practical_effect_noise_floor_test.go` → goadapter

**P1b**（11 条边）

- `internal/controlplane/adapter_service_test.go` → bootstrap
- `internal/controlplane/builtin_program_config_validation_test.go` → bootstrap
- `internal/controlplane/dependency_observer_e2e_test.go` → cppadapter, csharpadapter, goadapter, javaadapter, jsadapter, phpadapter, pulsar, pyadapter, rustadapter, starrocks
- `internal/controlplane/e2e_real_program_test.go` → bootstrap
- `internal/controlplane/plugin_registry_e2e_test.go` → bootstrap
- `internal/controlplane/program_handler_test.go` → bootstrap
- `internal/controlplane/programs_test.go` → bootstrap
- `internal/controlplane/resolve_test.go` → bootstrap
- `internal/controlplane/runner_serve_eval_test.go` → bootstrap
- `internal/controlplane/runner_serve_gc_test.go` → bootstrap
- `internal/controlplane/worker_capability_coverage_test.go` → bootstrap

**P1c**（4 条边）

- `internal/optimizer/dependency_gate_real_e2e_test.go` → goadapter
- `internal/optimizer/dependency_gate_test.go` → rustadapter, starrocks
- `internal/optimizer/engine_pinned_practical_effect_test.go` → rustadapter
- `internal/optimizer/engine_practical_effect_wiring_test.go` → rustadapter
- `internal/optimizer/engine_qualification_test.go` → rustadapter
- `internal/optimizer/engine_rollback_test.go` → rustadapter
- `internal/optimizer/engine_significance_wiring_test.go` → rustadapter
- `internal/optimizer/serve_matrix_reuse_real_test.go` → jsadapter

**P1d**（1 条边）

- `internal/benchmark/serve_benchmark_real_test.go` → jsadapter

**P1e**（2 条边）

- `internal/agent/concurrency_docker_test.go` → jsadapter, rustadapter
- `internal/agent/config_isolation_test.go` → jsadapter
- `internal/agent/dependency_gate_test.go` → jsadapter
- `internal/agent/reason_surface_test.go` → jsadapter
- `internal/agent/rollback_docker_test.go` → rustadapter
- `internal/agent/source_optimization_docker_test.go` → rustadapter
- `internal/agent/worktree_source_test.go` → jsadapter
- `internal/agent/worktree_test.go` → rustadapter

**P1f**（2 条边）

- `internal/worker/adapter_identity_test.go` → bootstrap
- `internal/worker/executor_test.go` → goadapter



---

## 5. 每批的统一验收判据

| # | 判据 | 命令 |
|---|---|---|
| 1 | 本批范围违规 **归零** | `corehygiene --by-file` 过滤本批目录，合计 = 0 |
| 2 | 全仓**无新增身份**、无待扣账 | `corehygiene` 的 `added` 与 `removed` 均为空 |
| 3 | 基线 **shrink-only 且同 commit** | `git show --stat <commit>` 含 `core-hygiene-baseline.json` |
| 4 | 全量回归通过 | `go test ./...`（P1-env 修好后） |
| 5 | 依赖边本批 **归零** | `dependency_edges` 中 `from` 属于本批的边 = 0 |

**第 2 条的含义**：减了但不更新基线 ⇒ `removed` 非空 ⇒ 仍判 FAIL。
所以每批 PR 必须**同时**改代码与基线，不能分两次提交。

### 5.1 迁移的分类判据（依赖边清零不是「改代码」）

不是所有 import 了具体 Adapter 的测试都要搬走。按**测试在验什么**分两类：

| 类型 | 特征 | 处置 |
|---|---|---|
| **产品接线测试** | 断言里出现具体产品 / 适配器 ID（如 `plugin_registry_e2e_test.go` 验多个 Adapter 都能注册；`resolve_test.go:19-30` 断言 `"starrocks-adapter"`） | **迁到 `tests/`**，保留真实 Adapter |
| **通用行为测试** | 只是**借**某个 Adapter 当「一个能跑的实现」，断言里**只出现通用语义**（如「回滚后文件恢复原样」） | **留在 Core**，改成注入桩 |

**判据一句话**：**断言里是否出现具体产品名 / 适配器 ID**。出现 ⇒ 验的是产品，迁；不出现 ⇒ 验的是 Core，留。

> ⚠️ 这条判据是按「断言内容」判，不是按「import 了什么」判。
> 反例：`internal/optimizer/engine_rollback_test.go` import 了 `rustadapter`，但它的断言是
> 「候选失败后 `Cargo.toml` 被恢复」—— 这是**通用回滚语义**，产品只是「一个能跑的实现」⇒ **留原地改桩**。
> 对照：`internal/controlplane/resolve_test.go` import 了 `bootstrap` 且**断言 `"starrocks-adapter"`** ⇒ **迁到 `tests/`**。
>
> 两处修正来源：codex 指出我初稿把 `resolve_test.go` 当成「留」的例子是错的（它直接断言产品 ID）。

### 5.2 迁移不得降低覆盖

迁移后必须保留：
1. 原始输入（不能改成「简化后的代表用例」）
2. 独立预期值（不能从被测代码的结果反推）
3. 真实 Adapter（不能为了好跑全换桩）

> 依据 codex Q1：「保留原始输入、独立预期值和断言，不能从被测结果反推预期」。

---

## 6. 违规形态分布（决定改法）

### 6.1 只有 3 个生产文件含 C1（标识符）—— P1 的硬骨头

标识符改名牵动调用方，注释/字符串替换不牵动：

| 文件 | 批次 | C1 | 具体符号 |
|---|---|---:|---|
| `internal/controlplane/component.go` | P1b | **38** | `StarRocksComponentAdapter` / `PulsarComponentAdapter` / `callStarRocks` / `callPulsar` |
| `internal/adapter/component.go` | P1a | 2 | 两个接口定义 |
| `internal/knowledge/domain/domain.go` | P1f | 2 | `StarRocksKnowledge` / `PulsarKnowledge` |

**其余 55 个文件只有 C2 字符串或 C3 注释** ⇒ 替换即清零，不牵动调用方。

### 6.2 C2 字符串集中在少数文件

| 文件 | 批次 | C2 字符串 | 形态 |
|---|---|---:|---|
| `internal/adapter/dependency_gate_e2e_test.go` | P1a | 32 | e2e 测试数据（同时含 14 处 C1） |
| `internal/controlplane/resolve_test.go` | P1b | 26 | 程序解析的测试数据 |
| `internal/global/global_test.go` | P1f | 25 | 夹具字符串 |
| `internal/controlplane/discovery_report_test.go` | P1b | 20 | 报告夹具 |
| `internal/controlplane/programs_test.go` | P1b | 13 | 内置注册表断言 |
| `internal/controlplane/component_test.go` | P1b | 13 | 领域能力断言 |

> 注意：P1b 合计 116 处 C2 字符串，但**分散在 13 个文件**，没有单一「大头」。
> `dependency_observer_e2e_test.go` 虽然制造了 10 条依赖边，它的字符串只有 **4** 处 ——
> 它是「import 多」而不是「字面量多」，这两件事要分开看。

---

## 7. P7 编号引用口径（消歧）

| 编号 | 含义 | 位置 |
|---|---|---|
| **P7a / P7b** | Core 产品名静态守卫的两个子任务（warning / fail 模式） | **本计划** |
| **P7（旧编号）** | Production Optimization Plane（候选晋级、策略引擎、部署规划、变更审批） | `TASKS.md`，**已实现**，与本计划 P7a 无关 |

后续引用一律写全称：`P7a（Core 卫生守卫）` / `P7（生产优化面，旧编号）`。
不改旧编号（会造成历史断裂），但新文档不得只写「P7」。

---

## 8. 守卫抓不到的产品耦合（codex 审出的遗漏，**必须进 P1 范围**）

守卫只匹配 `starrocks` / `pulsar` 两个词。**不含这两个词但语义上是产品专属的代码，守卫抓不到**，
但 positioning §10.1 同样禁止。以下 5 项经 codex 逐一指出并经我核实：

| # | 位置 | 形态 | 批次 |
|---|---|---|---|
| S1 | `internal/adapter/component.go:14-38` | 两个接口的**方法集本身是产品结构**：`GetBEConfigs` / `CollectCompactionMetrics` / `CollectQueryProfile` / `GetBrokerConfig` / `CollectBacklogMetrics`。**只改接口名不改方法集 = 没做** | P1a |
| S2 | `internal/controlplane/component.go:45+` | BE / Broker 操作白名单与分发分支（`supportsDomainOp` / `InvokeDomainOperation` 的 case 列表） | P1b，**须与 P1a 同步** |
| S3 | `internal/controlplane/programs.go:167,239,246` | 内置示例注册、构建命令、特征参数、默认 Node 镜像 | P1b |
| S4 | `internal/knowledge/domain/domain.go:20+` | `sr-*` 知识条目与 BE Compaction 假设 —— 产品知识，**不能改名后留在 Core** | P1f |
| S5 | `internal/optimizer/engine_rollback_test.go:27` | `fixedSearcher` 被 **15 个测试文件**消费；迁移前必须拆出通用辅助，否则连带 14 个文件编译失败 | P1c（迁移前置） |

### 8.1 工作范围修正：58 → **82** 个不同文件

| 集合 | 文件数 |
|---|---:|
| 有文本违规的文件 | 58 |
| 制造依赖边的文件（其中 24 个文本零违规） | 35 |
| **并集（去重）** | **82** |
| 再加上同步调用方（S1/S5 的连带影响） | 更多 |

> **这是 P1 的真实范围。** 原计划的「8 个文件」与「51 个文件」两个数字都不对。
> 「35 个文件都要迁移」也尚未逐用例验证 —— 见 §5.1 的分类判据，实际可能是「部分迁、部分改桩」。

### 8.2 P1d 的修正：不是「只迁 1 个文件」

`internal/benchmark/serve_benchmark_real_test.go` 虽无产品词命中，但：
- L47 固定 Node 镜像、L51 `js-serve-demo`、L107 `index.js`、**L129 `uv_threadpool_size`** —— 产品载体
- 迁出后 L648 的私有常量 `serveMaxConsecutiveWindowFailures`、L654 的 `metricNames` **不可访问**，须一并处理

⇒ P1d 的实际工作是「迁移 + 处理私有依赖 + 保留原断言」，不是「搬一个文件」。
**benchmark 生产逻辑本身不需要改**（这是好消息）。

---

## 9. 对 P1a–P1f 排期的含义

原估算 P1 = 62d 基于「51 个文件」。三个数字都不对：

| 口径 | 数字 |
|---|---|
| 有文本违规的文件 | 58（473 处） |
| 制造依赖边的文件 | 35（其中 24 个文本零违规） |
| **并集（真实范围）** | **82** |
| 另有守卫抓不到的语义耦合 | 5 项（§8） |

**P1 = 62d 的估算依据已失效，必须在 P1a 动工后重估。** 不在此处虚构新数字。

### 9.1 三处单点风险（按严重度）

1. **`controlplane/component.go` 的 38 处 C1 + 产品专属方法分发**（S2）
   —— 不只是改名：接口方法集（S1）与 case 列表（S2）都要改成通用能力，否则「改完还是产品结构」
2. **`fixedSearcher` 被 15 个测试文件消费**（S5）
   —— P1c 迁移前必须先把它拆成通用辅助，否则一带十四编译失败
3. **P1d 的私有常量依赖**
   —— `serveMaxConsecutiveWindowFailures` / `metricNames` 迁出后不可访问

---

## 10. 本文不决定的事

| 事项 | 归属 |
|---|---|
| 每批具体改法（如 `component.go` 的 38 个 C1 怎么拆成通用接口） | P1a/P1b 各自的设计阶段 |
| Pulsar E2E 环境怎么修 | P1-env |
| `_test.go` 迁移后的目录结构与命名 | P1a 开工时定（第一个批次确定范式） |
