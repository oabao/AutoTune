# AutoTune

> 面向分布式系统的通用程序自动调优平台。以 LLM 为调度大脑、可插拔 Adapter 为能力插头，自动发现、组合并优化异构程序的参数与源码，让性能调优从专家手艺变成可复现、可验证、可回滚的自动化流水线。

## 它解决什么问题

大规模长驻服务（如 StarRocks、Pulsar 之类的 OLAP / 消息系统）往往暴露数百个可调参数，参数间非线性耦合、正确性约束强，人工调优既慢又容易出错。AutoTune 把「目标程序」当成可优化的对象，让平台自动完成：

```
发现问题 → 提出假设 → 改参数 / 改源码 → 跑 benchmark → 校验正确性 → 回滚 / 采纳
```

每一个优化决策都经过真实 benchmark 实测与正确性校验，实验结束后自动回滚配置，结果可回放、可审计——性能调优从「经验驱动」变成「数据驱动的工程流程」。

## 核心能力

- **能力抽象（Adapter Manifest）**：程序发现、参数发现、运行时调优、性能剖析、基准测试、正确性校验等能力分级（L0~L4），平台按能力 / 语言 / 类型动态组合 Adapter，而非硬编码软件名。
- **领域扩展不污染核心**：领域知识（StarRocks 的 Compaction 指标、Pulsar 的消息完整性 / 故障恢复）通过 Component Adapter 注入，RSI Core 在编译期零领域依赖。
- **插件化生态**：内置 Adapter 开箱即用；外部插件可独立打包（tar.gz）、受限子进程沙箱运行、权限清单强制校验、兼容性门禁，状态跨重启持久化。
- **LLM 驱动的多 Agent 闭环**：以 LLM 作为分析 / 假设 / 决策中枢，Agent 编排「分析 → 假设 → 实验 → 评价」，而非简单规则脚本。
- **可验证的优化**：每个候选都经过 benchmark 实测 + 正确性校验，实验后自动回滚，避免长驻服务的配置副作用。

## 技术栈

| 层 | 技术 |
|---|---|
| 语言 | Go 1.22 |
| 数据库 | PostgreSQL（GORM） |
| Web 框架 | Gin |
| 前端 | React 18 + TypeScript + Vite + Ant Design + TanStack Query |
| 运行环境 | Docker（PostgreSQL / StarRocks / Pulsar 容器） |

## 快速开始

### 前置条件

- Go 1.22+
- Docker（用于 PostgreSQL 及 StarRocks / Pulsar 测试目标）

### 启动依赖容器

```bash
docker run -d --name rsi-postgres -e POSTGRES_USER=rsi -e POSTGRES_PASSWORD=rsi -e POSTGRES_DB=rsi -p 5432:5432 postgres:16
```

### 构建 & 运行

```bash
# 后端
go build -o bin/rsi-web ./cmd/rsi-web
export RSI_SECRET_KEY=$(cat .rsi/secret.key)  # 或自行生成
./bin/rsi-web

# 前端（开发模式）
cd web && npm install && npm run dev
```

后端同时托管 API（`/api/v1/*`）与前端静态页面，访问 http://127.0.0.1:8088/ 即可。

### 测试

```bash
go test ./internal/... -count=1
```

> 注：`internal/adapter/pulsar` 的 `TestPulsarValidateCorrectness` 依赖真实 Pulsar 容器，需先启动 `docker run -d --name pulsar apachepulsar/pulsar:latest`，否则可 `-skip` 跳过该集成测试。

## 目录结构

```
.
├── cmd/rsi-web/          # 后端入口（Composition Root）
├── internal/
│   ├── adapter/          # Adapter 抽象层：Manifest / Registry / SDK / 领域能力
│   │   ├── bootstrap/    # 唯一接线层（内置 Adapter 注册）
│   │   └── remote/       # 外部插件加载机制（HTTP / 沙箱 / 权限 / 兼容门禁）
│   ├── agent/            # LLM 驱动的优化 Agent
│   ├── optimizer/        # 优化搜索引擎（多目标自适应搜索）
│   ├── benchmark/        # 基准测试与实验可信度
│   ├── evaluator/        # 正确性校验
│   ├── controlplane/     # 控制平面（程序发现 / 任务编排 / Adapter 治理）
│   ├── experiment/       # 实验执行
│   ├── knowledge/        # 知识平面
│   ├── store/            # 数据访问层（GORM）
│   └── rbac/             # 权限控制
├── web/                  # React 前端
├── examples/             # 各语言 / 领域演示目标程序
├── docs/                 # 架构设计 / PRD / 验收文档
└── migrations/           # 数据库迁移
```

## 核心架构

```
                      ┌─────────────────────────────┐
                      │        RSI Core（控制平面）  │
                      │  program discovery / 任务编排 │
                      └──────────────┬──────────────┘
                                     │ 类型断言（可选调用）
              ┌──────────────────────┼──────────────────────┐
              ▼                      ▼                      ▼
   ┌────────────────────┐  ┌────────────────────┐  ┌────────────────────┐
   │  Language Adapter   │  │   Domain Adapter    │  │   External Plugin   │
   │  (go/cpp/java/py)   │  │ (starrocks/pulsar)  │  │   (HTTP / 沙箱)     │
   └────────────────────┘  └────────────────────┘  └────────────────────┘
              │                      │
              └──────────┬───────────┘
                         ▼
              sourceutil（语言无关的源码分析引擎）
```

设计原则：**领域扩展与外部插件机制都不成为 RSI Core 的硬依赖**，通过类型断言 / Composition Root 注入实现可插拔。

## 文档

设计文档见 [`docs/`](docs/)，包括总体架构、Adapter SDK、优化搜索引擎、实验执行平台、知识与数据平面等分块详细设计。规划与决策见 [`ROADMAP.md`](ROADMAP.md)、[`TASKS.md`](TASKS.md)、[`DECISIONS.md`](DECISIONS.md)。

## License

Private（私有仓库，未授权分发）。
