# 设计：把「调模型」的三个环节改为「调 agent」

> 状态：已确认范围，待实现
> 背景：用户要求所有需要访问模型的地方都走 agent——agent 能访问本地代码与环境，
> 自己决定查什么信息，而不是平台预设后喂给模型。

## 1. 范围（已与用户确认）

任务详情环上 10 个节点，**只有 3 个需要改**：

| # | 环节 | 现在谁执行 | 是否改 |
|---|---|---|---|
| 1 | `CREATED` 初始化 | 平台 | ❌ |
| 2 | `DISCOVERING` 程序探查 | 平台（`DiscoverParameters`） | ❌ |
| 3 | `BASELINING` 基线测量 | 平台（跑 benchmark） | ❌ |
| 4 | `ANALYZING` 瓶颈分析 | **LLM `analyst`（`CompleteJSON`）** | ✅ **改** |
| 5 | `PLANNING` 策略规划 | **LLM `hypothesis`（`CompleteJSON`）** | ✅ **改** |
| 6 | `OPTIMIZING` 候选生成 | **参数：LLM `optimizer_param`（`CompleteJSON`）** | ✅ **改** |
| 6 | ↑ 源码部分 | coding agent（已走 agent） | ✅ 已完成 |
| 7 | `EXPERIMENTING` 实验验证 | 平台 | ❌ |
| 8 | `EVALUATING` 结果评估 | 平台（`Evaluate`） | ❌ |
| 9 | `ITERATING` 迭代收敛 | 平台 | ❌ |
| 10 | `COMPLETED` 完成 | 平台 | ❌ |

**环节数量、职责、顺序、输入输出全部不变**，只换执行载体。

## 2. 三个环节的落点

| 环节 | 函数 | 行 | 现状 |
|---|---|---|---|
| ANALYZING | `Runner.analyze` | `agent.go:612` | `CompleteJSON(analystSystem, user, &out)` |
| PLANNING | `Runner.hypothesize` | `agent.go:626` | `CompleteJSON(hypothesisSystem, user, &out)` |
| OPTIMIZING(参数) | `Runner.propose` | `agent.go:644` | `CompleteJSON(r.optimizerPrompt(), user, &out)` |

三处结构完全一致：拼 user prompt → `CompleteJSON` → 解析到结构体。

**改法：加一条 agent 分支，失败回退到原路径。**

## 3. 关键设计

### 3.1 agent 在「程序工作目录」里跑

复用 `OptimizeSource` 的模式（`cmd.Dir = workDir`）。

这样 agent 能自己：
- `cat` / `grep` 源码
- 跑 `lscpu`、`free -m`、`cat /proc/meminfo`、`ulimit -a`
- 实际跑一次程序看行为
- 用 `node --prof` / `perf` 自己采集证据

**平台不预设「该查什么」，只提供「能查」的能力。**

prompt 里的关键措辞（不能列举，否则又是预设）：

> 你可以在这个目录里做任何你认为必要的诊断：读文件、跑命令、执行程序、采集系统信息。
> **需要什么信息由你判断**，平台不限定你能查什么。

### 3.2 结构化输出：写文件，平台读

三个环节都需要 JSON，但 agent 输出是自然语言。

约定路径：`<workDir>/.rsi/agent-out/<环节>.json`

- `analyst.json` / `hypothesis.json` / `optimizer.json`

**schema 与现有 `*System` 常量里定义的一致**，直接复用，不新造格式。

task prompt 必须写明：
- 输出文件的绝对路径
- JSON schema 原文
- 「如果无法完成，把原因写进 `_error` 字段，不要留空文件」

**平台读取**：
1. 读文件 → `json.Unmarshal` 到现有结构体（`findingsResult` / `hypothesesResult` / `proposalsResult`）
2. 文件不存在 / 解析失败 / `_error` 非空 → **回退到原 `CompleteJSON`**
3. 回退必须 emit 事件说明原因（不能静默）

### 3.3 TDD 的范围（用户明确纠正）

**TDD 只在编码环节使用，目的是保证编码后功能没问题，用固定用例。**

- 根因假设（PLANNING）、瓶颈分析（ANALYZING）、评测（EVALUATING）**不属于 TDD**
- 改完做实验评测，效果不达标继续迭代 —— 这是外层循环，不是 TDD

落点：`runSourceOptimization` 里
1. agent 改码
2. **agent 自己跑一次测试**（新增要求，让它自证功能没坏）
3. **平台用固定用例复验**（现有 `RunTests`，最终以平台为准）
4. 比对测试文件 hash，变了就拒候选（防篡改）

**第 4 条是安全底线**：agent 能改文件，就可能改松测试骗过验证。不做这条，TDD 闭环是自欺欺人。

## 4. 改动清单

| 文件 | 改动 |
|---|---|
| `internal/codingagent/codingagent.go` | 新增 `RunTask(ctx, workDir, task) (string, error)`，复用 `OptimizeSource` 的执行逻辑（不强制 index 上下文） |
| `internal/agent/agent.go` | `analyze` / `hypothesize` / `propose` 三处加 agent 分支 + 回退 |
| `internal/agent/agent.go` | 新增 `runAgentJSON` 辅助：清空输出文件 → 调 agent → 读解析 |
| `internal/agent/agent.go` | 三个 `*System` 常量抽成可复用片段（task 里要嵌 schema） |
| `internal/agent/tdd_guard.go`（新） | 测试文件 hash 快照 + 比对 |
| `internal/agent/agent.go` | `runSourceOptimization` 里让 agent 自测 + 防篡改校验 |
| 测试 | 三环节 agent 分支 / 回退 / 防篡改 |

## 5. 验收

1. 三个环节走 agent，产出 JSON 能被现有结构体解析
2. agent 不可用 / 文件缺失 / 解析失败 → 自动回退，**事件可见**
3. 防篡改：agent 改了测试文件 → 候选被拒 + 事件说明
4. 真机：跑一次 js-demo 任务，事件流能看出每个环节走的是 agent 还是回退
5. 不改变任何现有算法行为（grid/random、normalizeConfig、BuildSpace）

## 6. 不做

- agent 可配置（用户说放后）
- 多 agent 调度
- `meta_optimizer` 改 agent（平台自身策略调优，不是对被测程序的优化）
- 删除 `CompleteJSON` 路径（它是回退，必须保留）

## 7. 风险

| 风险 | 应对 |
|---|---|
| agent 慢（三环节串行，任务从 ~1.5min 变 5-8min） | 优化任务非交互式，可接受；实测记录实际耗时 |
| agent 不写输出文件 | 回退 + emit 事件 |
| agent 在 workDir 乱改文件 | worktree 隔离 + 测试文件 hash 防护 |
| claude CLI 并发 | 三环节串行，暂无并发 |
