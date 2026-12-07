<!--
  恢复说明（Recovery Note）—— 非原文内容，由 Engineer 于 2026-12-07 添加。
-->

> **⚠️ 恢复说明**
>
> 本文档于 **2026-12-07** 从 `docs/handoff/` 的 codex 会话记录中恢复。
> 原文件 `docs/design/evolution-core-flow-design.md` 曾丢失（`git log --all` 全文零命中，
> 即从未进入过版本库），而**全仓 73 处 Go 代码注释引用了它**（`grep -rn 'evolution-core-flow-design' --include=*.go .`），
> 注释里带章节号（如 `§11`、`§8`）。缺文件会让这些「设计依据」全部悬空。
>
> **恢复来源（三份 handoff 各存一段，已交叉拼接）**
>
> | 原文行号 | 来源文件 | 该文件内行号 |
> |---|---|---|
> | 1–260 | `codex-答复-②策略假设层.md` | 151–410 |
> | 261–470 | `codex-答复-③候选管理层.md` | 876–1085 |
> | 471–524 | `codex-答复-PR4-状态机事件恢复.md` | 1358–1411 |
>
> 已校验：§0–§13 十四个章节**各出现一次、顺序正确**，正文无命令输出或源码残留。
>
> **两处已知缺失（不得当作完整原文引用）**
>
> 1. **§13「评审记录」只有标题，正文缺失。** 恢复所依据的三份 transcript 中，
>    均未包含该节正文（可检索到的最后一个打印区间止于原文第 524 行）。
>    由于仓库只保存 handoff transcript 而不保存当时的完整会话历史，
>    **无法在仓库内证明「该节从未被打印过」** —— 只能确认「当前仓库内找不到该节正文」。
>    如需该节内容，只能回到当时的会话历史取。
>    **不要凭印象补写，补写等于伪造评审记录。**
> 2. **§6「④ 实验执行层（23 节点）」已失效**（见下条），仅保留作词表与判定规则参考。
>
> **§6 的现状**
>
> `docs/decisions/n32-dual-execution-layer-decision.md` 已判定：**23 节点执行路径废弃**，
> 执行体（`stage_nodes_*.go`、`pipeline.go`）**冻结并物理隔离**，真实执行改由 Runner 驱动。
> 因此本文 §6 的**节点词表与判定规则仍然有效**（它们是数据契约与审计词表，
> `StatusForNode` 的「节点→阶段」映射是唯一权威定义），但**不再作为生产执行路径**。
>
> **§12「实现验收（PENDING）」的现状：未达成。**
> 四项 `PENDING_IMPLEMENTATION_EVIDENCE` 至今仍为 PENDING —— 三类适配器的真实实现、
> 实现级测试、Alpha Spending + BCa 的统计实现验证、全流程端到端跑通，
> 均无对应的验收证据。**项目整体因此不得声明 ACCEPTED。**

---

# RSI 自进化核心流程设计（V1.0 · 设计内容已评审，实现验收未完成）

> 本文档是对《RSI程序自动接入与契约驱动自进化需求文档》第 4 节的**补充定义**，
> 把「主流程」细化为**可实现的四层嵌套环节**。
>
> **状态**：设计层 ACCEPTED（经 codex 六轮严格评审，无 P0 阻塞）
> <!-- 恢复补注（非原文）：此处「设计层 ACCEPTED」指**设计内容通过评审**，
> 不等于「设计已验收」。实现验收见下一行的 PENDING 与第 12 节，二者不可混读。 -->
> **实现验收**：PENDING —— 见第 12 节
> **定位**：通用程序自进化平台。全文不含任何具体技术/程序类型/优化维度的硬编码。

---

## 0. 设计前提

### 0.1 平台定位
业务只提供「程序或运行制品 + 环境 + 外部依赖信息 + 硬约束」。平台负责编排、契约冻结、资源限制、正确性门禁、统计评价、回滚和审计。

### 0.2 三条铁律
1. **通用**：不假定程序类型（在线服务/批处理/CLI/编译器/ML 推理等）、不假定优化维度（单目标/多目标）、不假定有源码、不假定有外部依赖
2. **准确性优先**：优化结论必须可信，宁可判不出改进，不可误报改进
3. **调优效果**：能力充分时真能改进程序

### 0.3 核心抽象
```
CandidateChange = 参数变更 | 配置变更 | 运行时变更 | 源码变更 | 制品变更
```
具体走哪条路径，由 `DomainAdapter.capabilities()` 决定。

---

## 1. 四层结构总览

```
①-A 接入与契约生命周期层   24 节点 · 一次性 · 不循环
      ↓
①-B 程序进化控制入口        循环调度 · 不重走 ①-A
      ↓
   ② 策略/假设层            14 节点 · 环心 = 第 N 组假设
      ↓ ↑
   ③ 候选管理层            20 节点 · 环心 = 第 M 轮候选
      ↓ ↑
   ④ 实验执行层            23 节点 · 环心 = 第 K 次重试
```

**循环关系**：
- ①-A 只跑一次，契约冻结后不重跑
- ② 一组假设内跑 ③ 的多轮候选 → 组级决策 → 回 ①-B
- ③ 一轮候选跑完后 Pareto 择优 → 回 ②
- ④ 单次实验 → 结果回 ③

---

## 2. ①-A 接入与契约生命周期层（24 节点）

| # | 节点 | 说明 |
|---|---|---|
| 1 | 登记程序或运行制品 | 支持源码 / 二进制 / 容器镜像 |
| 2 | 登记环境与资源策略 | 含 CPU/内存/磁盘/网络/超时 |
| 3 | 绑定 Agent、Worker 和 Sandbox | 执行边界 |
| 4 | 填写并校验外部依赖信息 | 不足 → `NEEDS_USER_INPUT` |
| 5 | 建立隔离工作区和任务上下文 | |
| 6 | 发现构建或制品获取能力 | 对应 `build: NONE/SOURCE/ARTIFACT` |
| 7 | 发现生命周期或执行入口 | 对应 `lifecycle: NONE/LONG_RUNNING/ONE_SHOT` |
| 8 | 发现参数/配置/变更能力 | 参数状态 `DECLARED→OBSERVED→VALIDATED`，只有 VALIDATED 可进搜索空间 |
| 9 | 发现外部依赖、拓扑和数据流 | 可为空 |
| 10 | 发现测试、Benchmark 和正确性能力 | |
| 11 | 发现回滚、恢复和清理能力 | |
| 12 | 验证构建或制品可用性 | |
| 13 | 验证部署或激活能力 | |
| 14 | 验证启动或执行入口 | |
| 15 | 验证就绪或可执行性 | 服务用 Ready，非服务用进程/退出码 |
| 16 | 验证参数或配置实际生效 | |
| 17 | 验证测试能力 | |
| 18 | 验证正确性契约 | 稳定性检查见 §7.1 |
| 19 | 依赖能力摸底和稳定工作点确认 | 无依赖则跳过；见 §7.3 |
| 20 | 验证回滚、恢复和清理 | **必要能力，缺失则阻断** |
| 21 | 校验契约/环境/依赖/数据版本 Hash | |
| 22 | 人工确认并冻结契约 | |
| 23 | 采集并确认基线 | 重复 ≥3 次，漂移判定见 §7.2 |
| 24 | 进入程序进化控制入口 | |

**能力等级**（每项发现/验证都要标注）：
`FULL` / `LIMITED_OBSERVATION` / `BLOCKED_MISSING_CORRECTNESS` / `BLOCKED_MISSING_BENCHMARK` / `BLOCKED_MISSING_ROLLBACK` / `BLOCKED_DEPENDENCY_CAPACITY`

---

## 3. ①-B 程序进化控制入口

不重走 ①-A。职责：
1. 接收 ② 传来的组级决策结果
2. 判断是否继续下一组假设 / 终止
3. 维护全局预算账本（§8）
4. 搜索完成判定，落终态：
   - `COMPLETED_TARGET_REACHED`
   - `COMPLETED_NO_IMPROVEMENT`
   - `COMPLETED_BUDGET_EXHAUSTED`
   - `BLOCKED_*` / `CANCELLED` / `FAILED`

---

## 4. ② 策略/假设层（14 节点）

| # | 节点 |
|---|---|
| 1 | 汇总当前最优、Pareto 集和历史证据 |
| 2 | 分析瓶颈和可优化空间 |
| 3 | 生成一个或多个候选假设 |
| 4 | 记录证据、机制、预期方向和风险 |
| 5 | 执行风险、约束和可证伪校验（含 `NEEDS_USER_INPUT` 出口） |
| 6 | 确定变更类型：参数/配置/运行时/源码/制品 |
| 7 | 生成候选搜索计划 |
| 8 | 选择探索与利用策略 |
| 9 | 设置组级预算、停止条件和失败计数 |
| 10 | 接收候选轮结果并更新搜索模型 |
| 11 | 执行组级决策 |
| 12 | 更新当前最优或 Pareto 集 |
| 13 | 记录假设状态（证实/证伪/未决/环境无效） |
| 14 | 判断是否生成下一组假设或终止任务 |

### 4.1 组级决策规则（准确性关键）
- 当前最优**只能由 Evaluator 根据可信结果更新**
- 退步组**不得覆盖**当前最优，但**必须保留为历史证据**（用于搜索模型学习，不得删除）
- **环境无效不计入假设失败计数**
- 维护五个概念，不混用：
  `原始基线` / `当前接受版本` / `历史最佳` / `本组最佳` / `本轮 Pareto 前沿`

### 4.2 假设终态
`ACCEPTED` / `REJECTED` / `INCONCLUSIVE` / `VOID`

---

## 5. ③ 候选管理层（20 节点）

| # | 节点 |
|---|---|
| 1 | 生成一批候选变更 |
| 2 | 生成不可变候选身份和父子关系（`C1 → C1-R1 → C1-R2`） |
| 3 | 物化参数/配置/运行时/源码/制品变更 |
| 4 | 冻结候选指纹和完整变更内容 |
| 5 | 执行硬约束和参数依赖预筛 |
| 6 | 执行候选去重和实验缓存查询 |
| 7 | 分配候选级实验预算 |
| 8 | 分配重复实验和重试预算 |
| 9 | 调度实验执行 |
| 10 | 收集候选实验结果 |
| 11 | **排除 INVALID/BLOCKED/INCONCLUSIVE 的无效比较** |
| 12 | 执行单目标或多目标统计评价（§6） |
| 13 | 计算相对当前最优的收益 |
| 14 | 同时计算相对原始基线的累计收益 |
| 15 | 生成评价分类（五类） |
| 16 | 计算 Pareto 前沿（单目标跳过） |
| 17 | 约束后偏好排序（**不得覆盖硬约束**） |
| 18 | 推荐 / 人工决策待定 |
| 19 | 候选、实验、指标、证据、评价不可变落库 |
| 20 | 回传候选轮结果给假设层 |

### 5.1 指纹的三种区分
- `contract_hash` —— 契约版本
- `env_fingerprint` —— 环境（OS/内核/CPU/内存/依赖版本）
- `candidate_hash` —— 候选完整变更内容

### 5.2 缓存命中条件（三者全一致）
`candidate_hash` + `contract_hash` + (`env_fingerprint` + `dataset_version`)

---

## 6. ④ 实验执行层（23 节点）

| # | 节点 |
|---|---|
| 1 | 校验契约 Hash、候选 Hash 和实验输入 |
| 2 | 创建环境和数据集快照 |
| 3 | 执行资源、环境和 Worker 预检 |
| 4 | 准备输入数据、依赖资源和隔离空间 |
| 5 | 物化候选变更 |
| 6 | 执行构建或获取制品 |
| 7 | 应用配置和运行时变更 |
| 8 | 按 Pipeline 拓扑部署或激活组件 |
| 9 | 检查就绪或可执行性 |
| 10 | 执行必要预热（条件） |
| 11 | 执行固定工作负载 |
| 12 | 采集程序、依赖、端到端和资源指标 |
| 13 | 依赖/数据流对账（无外部依赖则跳过，记 SKIPPED） |
| 14 | 执行正确性和完整性验证 |
| 15 | 判断有效工作点和依赖稳定性 |
| 16 | 执行重复实验、交错实验或补充采样 |
| 17 | 生成实验结论 |
| 18 | 可修复失败 → 生成新重试身份（`C1-Rk`） |
| 19 | 达重试上限 → 放弃候选 |
| 20 | 停止组件、清理资源并恢复状态 |
| 21 | **核对回滚后状态、数据和依赖资源** |
| 22 | 保存日志、指标、Diff、产物和环境指纹 |
| 23 | 提交结果给候选管理层 |

---

## 7. 判定标准（准确性核心）

### 7.1 实验有效（9 条全部满足）
1. 契约 Hash、候选 Hash、环境指纹、数据集版本一致
2. 环境快照已记录，与基线环境同构
3. 资源预检通过，未触达硬约束
4. 对账通过（有依赖时）：`accepted ≥ produced × (1-容忍率)` 且 `queued` 无持续增长 且 `rejected ≤ 阈值`
5. 正确性验证通过
6. 有效吞吐达到目标工作点（有工作点时）
7. 采集到完整指标
8. **回滚成功且状态核对通过** —— 失败则整条实验 INVALID 且升级 `BLOCKED_ROLLBACK_FAILURE`
9. 无 `INFRASTRUCTURE_INVALID` / `DEPENDENCY_SATURATED` 标记

### 7.2 结果可信（6 条）
1. 重复次数 ≥ `MinRepeats`（默认 3）
2. 交错运行（A/B/A/B）消除时间漂移
3. BCa Bootstrap 置信区间（10000 次重采样）
4. 环境漂移检测通过
5. 多重比较校正（BH，q=0.05）
6. **同时满足「相对当前最优显著」和「相对原始基线不退化」**

### 7.3 统计决策规则（唯一方案）

**指标方向**：
```
MINIMIZE：改善率 = (baseline - candidate) / |baseline|
MAXIMIZE：改善率 = (candidate - baseline) / |baseline|
EQUALITY：改善率 = 1 - |candidate - baseline| / |baseline|
BOUNDED ：见下
```

**BOUNDED 指标**：
```
range = U - L
target = (T === 'CENTER') ? (L + U)/2 : T
d_baseline  = |baseline  - target| / range
d_candidate = |candidate - target| / range
改善率 = (d_baseline - d_candidate) / max(d_baseline, 0.01)
超界 → INVALID
```

**零值/负值边界**：
| 情况 | 处理 |
|---|---|
| `baseline=0` MINIMIZE | `(0 - candidate) / σ_baseline`；σ=0 时用 `max(|candidate|, 1e-9)` |
| `baseline=0` MAXIMIZE | `(candidate - 0) / σ_baseline` |
| `baseline<0` | `(baseline - candidate) / |baseline|` |
| `median=0` 漂移率 | `(max - min) / max(|median|, 1)` |
| 1% 分位为 0/负 | `ε = max(|p1|, 1e-9)` |
| EQUALITY 近零 | 截断到 `[-10, 10]` |

**显著性判定（不用 p 值）**：
- 只用 BCa 置信区间，CI 不含 0 即显著
- 第 k 次查看时 CI 置信水平 = `1 - α_k_incr`

**Alpha Spending（O'Brien-Fleming 型）**：
```
α*(t) = 2 × (1 - Φ(z_{α/2} / √t)),  t = k/K
α_k_incr = α*(k/K) - α*((k-1)/K)
c_k = z_{1 - α_k_incr/2}
|Z_k| ≥ c_k → 显著，停止采样
k = K 仍不显著 → INCONCLUSIVE
```

**改善阈值**：按指标单独配置，默认 `0.02`（2%），支持 `min_absolute`

**多重比较**：BH 校正，集合 = 同一假设组内所有候选 × 同一指标

**硬约束**：单次违反即否决（不看重复汇总）

**异常值**：MAD > 3.5 → 追加采样（默认 2 次，上限 5 次）→ 仍异常则排除但记录原值

**判定优先级**：
```
1 硬约束违反 → INVALID
2 基础设施问题 → INFRASTRUCTURE_INVALID
3 依赖饱和 → DEPENDENCY_SATURATED
4 正确性失败 → INVALID
5 回滚失败 → INVALID + BLOCKED_ROLLBACK_FAILURE
6 显著改善 → IMPROVED
7 显著退化 → REGRESSION
8 不显著 → INCONCLUSIVE
```

### 7.4 假设证实/证伪
- **证实**：至少一个候选 `ACCEPTED`
- **证伪**：所有候选完成实验且均为 `REGRESSION`（实验有效），且候选预算用尽
- **未决**：出现 `INCONCLUSIVE` 或预算未用尽
- **VOID**：出现 `INFRASTRUCTURE_INVALID`/`DEPENDENCY_SATURATED` 且无法排除

### 7.5 正确性稳定性
连续 5 次同一输入：
- 输出完全一致 → `STABLE`
- 差异在容差内 → `STABLE_WITH_TOLERANCE`
- 超容差 → `UNSTABLE` → `BLOCKED_MISSING_CORRECTNESS`

### 7.6 基线漂移
```
漂移率 = (max - min) / max(|median|, 1)
> EnvironmentDriftThreshold(0.05) → 超标
连续 3 个基线采样周期超标 → 重建基线（最多 3 次）
3 次重建仍超标 → BLOCKED_CONTRACT_INVALID
```
每 `N = ceil(总候选预算/10)`（1~20）个候选重测一次基线。

---

## 8. 预算账本

### 8.1 五级预算
```
任务级（硬上限）
  └ 假设组级
       └ 候选逻辑级（决定「还能生成几轮候选」）
            └ 实验尝试级（决定「这个候选能试几次」）
                 └ 重试级
```

### 8.2 成本分账（关键）
| 消耗项 | 任务级 | 组级 | 候选逻辑级 | 实验尝试级 | 重试级 |
|---|---|---|---|---|---|
| 新候选生成 | ✓ | ✓ | ✓ | | |
| 候选首次实验 | ✓ | ✓ | | ✓ | |
| 实验重试 | ✓ | ✓ | ✗ | ✓ | ✓ |
| 修复版本 C1-Rk | ✓ | ✓ | ✗ | ✓ | ✓ |
| **独立复验** | ✓ | | | | |

### 8.3 预占/释放
1. 生成实验前必须预占（wall_time / experiments / retries / cpu / mem / tokens）
2. 预占失败 → 不创建实验
3. 实验结束 → 释放未使用部分
4. 并发安全：CAS 或事务行锁
5. 任务结束 → 释放全部预占

### 8.4 超预算处理
- 任务级耗尽 → `COMPLETED_BUDGET_EXHAUSTED`
- 组级耗尽 → 该组 `INCONCLUSIVE`（不计失败）
- 候选逻辑级耗尽 → 该候选 `ABANDONED`
- 实验尝试级耗尽 → 放弃候选回 ③
- 重试级耗尽 → 该重试终止

---

## 9. 独立复验与数据隔离（准确性最后防线）

### 9.1 三集划分
| 数据集 | 用途 | 可见性 |
|---|---|---|
| Search Set | 搜索阶段所有实验 | 搜索器可见 |
| **Confirmation Set** | **只在独立复验时使用** | **搜索器完全不可见** |
| Holdout Set | 最终发布验证 | 平台保留 |

### 9.2 不重叠强证明
```
disjoint_proof {
  method: 'SAMPLE_ID_SET'
  intersection_size: 0      // 必要条件
  sample_id_hash_a / b
  computed_at
}
```
- `content_hash` 不同只作辅助证据
- 无法提供 `sample_ids` → 隔离强度 `WEAK` → **不得发布**

### 9.3 技术强制
- Confirmation Set 的 `dataset_id` 不写入搜索器可访问的上下文
- 实验 API 层校验 `dataset_id` 白名单
- Confirmation Set 需要独立权限令牌
- 访问审计必填：`accessor_id / role / dataset_id / purpose / timestamp / task_id / candidate_id / granted_by`

### 9.4 独立复验五维独立性
| 维度 | 要求 |
|---|---|
| 数据独立 | 必须用 Confirmation Set |
| 执行独立 | 不复用搜索期指标，重新执行 |
| 环境独立 | 优先不同 Worker；否则不同时段 + 重新快照 |
| 顺序独立 | 交错顺序重新随机化 |
| 决策独立 | 独立计算，不参考初评 |

### 9.5 复验结果判定
| 初评 | 复验 | 结论 |
|---|---|---|
| IMPROVED | IMPROVED | `PUBLISHABLE` |
| IMPROVED | INCONCLUSIVE / REGRESSION | `VERIFICATION_DISAGREEMENT`（不发布） |
| INCONCLUSIVE | 任意 | `INCONCLUSIVE` |
| REGRESSION | 任意 | `REJECTED` |
| 任一 | INVALID/INFRA | `INVALID` |

- 初评和复验必须使用相同 `metric_set_hash`
- 分别做 BH 校正（复验单独成组）
- 多指标：取最保守者

### 9.6 最终输出规则
- 找到改进 → 「候选 X 相对当前最优改善 Y%，相对原始基线累计改善 Z%，已通过独立复验」
- 没找到 → **「未发现可验证改进」**，不得默认成功
- 复验失败 → 「复验未通过，不建议发布」

---

## 10. DomainAdapter（通用性关键）

### 10.1 能力声明
```
DomainAdapter {
  capabilities(): {
    build:          'NONE' | 'SOURCE' | 'ARTIFACT'
    lifecycle:      'NONE' | 'LONG_RUNNING' | 'ONE_SHOT'
    params:         'NONE' | 'DECLARED' | 'DISCOVERABLE'
    config:         'NONE' | 'FILE' | 'API'
    source:         'NONE' | 'READABLE' | 'WRITABLE'
    workload:       'NONE' | 'REQUEST_STREAM' | 'FILE_SET' | 'INPUT_ARGS'
    correctness:    'NONE' | 'OUTPUT_COMPARE' | 'BEHAVIORAL'
    rollback:       'NONE' | 'VERSIONED' | 'SNAPSHOT'
    reconciliation: 'NONE' | 'PRODUCER_CONSUMER'
  }
  build(change): ArtifactRef | null
  activate(artifact): ActivationHandle | null
  waitReady(handle): ReadyResult
  runWorkload(handle, workload): RunResult
  validateParams(spec) / discoverParams()
  applyConfig(change)
  readSource(ref) / materializeSourceChange(change)
  verifyCorrectness(run, contract): CorrectnessResult
  reconcile(trace): SixTupleResult | null
  rollback(target): RollbackResult
  verifyRollback(): VerificationResult
}
```

### 10.2 能力组合合法性矩阵
| build | lifecycle | 必须调用 | 禁止调用 |
|---|---|---|---|
| SOURCE | LONG_RUNNING | build, activate, waitReady, runWorkload, verifyCorrectness, rollback, verifyRollback | — |
| SOURCE | ONE_SHOT | build, runWorkload, verifyCorrectness, rollback, verifyRollback | waitReady |
| ARTIFACT | LONG_RUNNING | activate, waitReady, runWorkload, ... | build |
| ARTIFACT | ONE_SHOT | runWorkload, ... | build, waitReady |
| NONE | LONG_RUNNING | activate, waitReady, runWorkload, ... | build |
| NONE | ONE_SHOT | runWorkload, ... | build, waitReady |

**互斥规则**：
- `LONG_RUNNING` → 必须 `waitReady` 后才能 `runWorkload`
- `ONE_SHOT` → 禁止 `waitReady`；每次 `runWorkload` 自带启停
- `NONE` → 视为 `ONE_SHOT`

### 10.3 capability = NONE 的处理
- `capabilities().X === 'NONE'` → 核心流程跳过对应节点，流程实例记录 `SKIPPED`
- `correctness === 'NONE'` 或 `rollback === 'NONE'` → `BLOCKED_MISSING_*`，**不得进入优化**

### 10.4 三类适配器对照（证明通用性）
| 能力 | 在线服务 | 批处理 | 编译器 |
|---|---|---|---|
| build | SOURCE | SOURCE | SOURCE |
| lifecycle | LONG_RUNNING | ONE_SHOT | ONE_SHOT |
| Ready | HTTP health | 进程启动 | 编译进程就绪 |
| workload | REQUEST_STREAM | FILE_SET | FILE_SET |
| correctness | BEHAVIORAL | OUTPUT_COMPARE | OUTPUT_COMPARE（AST 等价） |
| reconciliation | PRODUCER_CONSUMER | NONE | NONE |
| rollback | VERSIONED | SNAPSHOT | VERSIONED |

**核心流程节点完全不变，只有 adapter 实现不同。**

---

## 11. 状态机

### 11.1 任务状态
```
CREATED → BASELINING → READY → OPTIMIZING ⇄ EVALUATING → 终态

终态：
  COMPLETED_TARGET_REACHED / COMPLETED_NO_IMPROVEMENT / COMPLETED_BUDGET_EXHAUSTED
  BLOCKED_NEEDS_USER_INPUT / BLOCKED_ROLLBACK_FAILURE / BLOCKED_CONTRACT_INVALID
  BLOCKED_MISSING_CORRECTNESS / BLOCKED_MISSING_BENCHMARK / BLOCKED_MISSING_ROLLBACK
  BLOCKED_DEPENDENCY_CAPACITY / CANCELLED / FAILED
控制态（可从任意非终态进入）：
  PAUSED / RESUMING
```

### 11.2 迁移原子性（唯一方案）
```
事务内：
  1. SELECT ... FOR UPDATE 锁定 (entity_type, entity_id)
  2. 读 version
  3. 校验迁移合法性 + 事件优先级裁决
  4. INSERT transitions(event_seq = max+1, ...)
  5. UPDATE entity SET state=?, version=version+1 WHERE version=?
  6. COMMIT
```
- **不用「唯一约束冲突后重试」**，用行锁从根上避免
- 事件优先级（CONTRACT_MISMATCH > ROLLBACK_FAIL > CANCEL > PAUSE > 普通）**在步骤 3 裁决**

### 11.3 关键禁止迁移
- 契约 Hash 不一致 → 禁止进入 `OPTIMIZING`
- 回滚失败 → 禁止继续任何实验，升级 `BLOCKED_ROLLBACK_FAILURE`
- 无正确性/回滚能力 → 禁止进入优化
- 环境无效 → 不计入假设失败计数
- 全局预算耗尽 → 禁止生成新实验
- 人工 PAUSED → 禁止自动恢复

### 11.4 终态保护
终态只允许：查询、审计写入、导出归档。**禁止**任何迁移。
例外：`BLOCKED_*` 可由人工创建**新任务**（原任务永久停留）。

### 11.5 PAUSED 恢复
```
PAUSED 持久化：paused_from_state / paused_at / paused_by / state_snapshot
RESUME 校验：contract_hash + env_fingerprint 与快照一致
  一致 → 恢复 paused_from_state
  不一致 → BLOCKED_CONTRACT_INVALID，不恢复
```

---

## 12. 实现验收（PENDING）

以下属于**实现产物**，设计阶段无法提供，必须作为实施里程碑：

| 项 | 状态 |
|---|---|
| 三类适配器（在线服务/批处理/编译器）真实实现 | `PENDING_IMPLEMENTATION_EVIDENCE` |
| 事务并发、回滚失败、数据隔离、统计流程实现级测试 | `PENDING_IMPLEMENTATION_EVIDENCE` |
| Alpha Spending + BCa 的统计实现验证 | `PENDING_IMPLEMENTATION_EVIDENCE` |
| 全流程端到端跑通三类程序 | `PENDING_IMPLEMENTATION_EVIDENCE` |

**未完成上述前，项目整体不得声明最终 ACCEPTED。**

---

## 13. 评审记录

> **⬛ 本节正文缺失（恢复时未能取得）**
>
> 「评审记录」的正文（六轮评审的逐条结论）在本次恢复中**没有找到任何来源**：
> 原文第 525 行之后的内容在任何 transcript 中都没有被打印过。
>
> 需要该内容时，请回到当时的 codex 会话历史取，**不要凭印象补写** ——
> 评审记录的价值恰恰在于它是当时的原话，补写就等于伪造评审。
