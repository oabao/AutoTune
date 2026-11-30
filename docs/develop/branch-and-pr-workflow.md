# 分支与 PR 协作规范

> 本文档定义 RSI 平台后续开发的 Git 分支策略、提交规范与 PR 合并流程。所有 feature 开发必须遵守。

## 1. 分支模型

基于 `main` 的轻量 feature-branch 模型（每个待办项一个分支）：

```
main（受保护主干，永远可构建可运行）
  └── feature/<待办项简称>     # 每个待办项一个独立分支
```

### 分支命名规范

| 类型 | 前缀 | 示例 |
|---|---|---|
| 新功能 / 能力补强 | `feature/` | `feature/cpp-java-ast`、`feature/shadow-replay`、`feature/worker-distributed` |
| Bug 修复 | `fix/` | `fix/benchmark-ctx-timeout` |
| 文档 / 杂项 | `chore/` | `chore/update-roadmap` |

规则：
- 全小写，多词用 `-` 连接，语义化（一眼看出做什么）。
- 一个分支只承载一个待办项，禁止混入无关改动。

## 2. 待办项清单（诚实状态，持续更新）

> 原始 plan.md P0~P9 在 MVP 阶段被整体标为 ACCEPTED，但其中部分项是「逻辑齐、未做深」。下列为**真实待办**，逐项开分支补齐。

| 分支 | 待办项 | 所属阶段 | 现状 |
|---|---|---|---|
| `feature/cpp-java-ast` | C++/Java 源码 AST 精确解析（libclang / javaparser 级） | P2/P6 | 仅 demo 级 |
| `feature/shadow-replay` | Shadow Evaluation 离线重放（历史任务回放） | P9-04 | 仅占位接口 |
| `feature/worker-distributed` | Worker 真正分布式（跨节点执行） | P3-01 | 进程内内存态 |
| `feature/persist-knowledge` | 知识库 / 产物 / Worker 状态持久化 | P5/P3 | 内存态 |
| `feature/frontend-login` | 前端真实登录流程 | P1-05 | header 模拟 |
| `feature/benchmark-ctx` | benchmark exec.Command 加 context 传播 | P3/P4 | 超时中止不彻底 |
| `feature/compaction-benchmark` | 触发 Compaction 的领域 Benchmark | P6 | 后台任务无法触发调优 |

优先级（用户指定）：**优化能力深度优先** → `feature/cpp-java-ast` 与 `feature/shadow-replay` 先做。

## 3. 提交规范

- 提交信息用 Conventional Commits：`feat:` / `fix:` / `docs:` / `chore:` / `refactor:` / `test:`。
- 一次提交对应一个逻辑变更，不堆大杂烩。
- 禁止往仓库提交：敏感密钥（`.rsi/*.key`）、构建产物（`/bin`、`web/dist`、`node_modules`）、可再生的合成数据集（`mvp/dataset/*.csv`）、WorkBuddy 会话数据（`.workbuddy/`、`*.genie`）。

## 4. PR 合并流程

1. 开发在 `feature/*` 分支完成，自验（`go build` / `go vet` / `gofmt -l` / `go test ./internal/...` 全绿 + 前端 `npm run build`）。
2. 推送到 `origin/feature/<待办项>`。
3. 创建 **PR**，目标 `main`，标题用 `feat: <待办项中文>（<分支名>）`。
4. PR 描述按模版填写（见下）。
5. 经评审 / QA 验证通过后，**Squash 合并**到 `main`，删除源分支。
6. `main` 保持「永远可构建可运行」。

### PR 描述模版

```markdown
## 背景
- 关联待办项：<分支名>
- 所属阶段：<P2/P6/...>

## 改动内容
- <要点1>
- <要点2>

## 自验结果
- [ ] go build ./... 通过
- [ ] go vet ./... 通过
- [ ] gofmt -l . 干净
- [ ] go test ./internal/... 全绿
- [ ] 前端 npm run build 通过（如有前端改动）

## 架构约束
- [ ] 未破坏「controlplane 不依赖领域包 / remote」铁律
- [ ] 未破坏「领域扩展不成为 RSI Core 依赖」
```

## 5. 里程碑回顾

- 每个 feature 分支合并后，更新 `TASKS.md` 对应任务为 `ACCEPTED`（仅当真实完成）。
- 若发现某个「已 ACCEPTED」项实际未完成，如实降级为 `TODO` / `IN_PROGRESS`，不得掩盖。
