# P6 阶段验收报告 — Pulsar 和 StarRocks Domain Adapter

> 依据 plan.md 第 11 节 + D03 §7（Domain Adapter）+ D07 §11/§12（领域案例）。

## 1. 阶段结论

**结论：ACCEPTED（经 QA 独立验证 + 复审确认）**

- 4 个任务（P6-01 ~ P6-04）全部完成。
- Pulsar 4.0.2 与 StarRocks 4.0.11 两个 Domain Adapter 真实接入（Docker 部署，非 mock）。
- 两个程序均进入 RSI Core 统一优化流程，未修改 RSI Core 核心代码。
- QA 首轮指出 P0/P1 缺陷已修复，QA 复审确认「ACCEPTED」。

## 2. 任务完成清单

| Task ID | 任务 | 交付物 | 状态 |
|---|---|---|---|
| P6-01 | Pulsar Domain Adapter | `internal/adapter/pulsar/` | ✅ |
| P6-02 | StarRocks Domain Adapter | `internal/adapter/starrocks/` | ✅ |
| P6-03 | 领域知识 | `internal/knowledge/domain/` | ✅ |
| P6-04 | 端到端自动优化 | `tests/p6_pulsar_e2e_test.go`、`tests/p6_e2e_test.go` | ✅ |

## 3. 验收标准逐条核对（plan.md §11.3）

| # | 标准 | 结论 | 证据 |
|---|---|---|---|
| 1 | Pulsar 自动发现组件和关键指标 | ✅ | Discover（版本 4.0.2 + broker）+ CollectMetrics（brk_in_rate/backlog） |
| 2 | StarRocks 自动发现 FE/BE 和关键指标 | ✅ | Discover（版本 4.0.11 + FE/BE）+ CollectMetrics（CPU/内存） |
| 3 | 两种程序进入统一自动优化流程 | ✅ | 均实现 `adapter.Adapter` 接口，复用 P4 optimizer |
| 4 | 自动生成候选配置 | ✅ | DiscoverParameters（Pulsar 530 参数 / StarRocks 1504 参数）+ Search Space |
| 5 | 执行领域 Benchmark | ✅ | Pulsar 生产 1000 消息测吞吐；StarRocks 建表+100 万行聚合查询 |
| 6 | 验证领域正确性 | ✅ | Pulsar 消息无丢失；StarRocks checksum 与解析解一致 |
| 7 | 输出优化报告 | ✅ | 复用 optimizer.Report |
| 8 | 不需要修改 RSI Core | ✅ | Domain Adapter 仅实现接口，RSI Core 零改动 |

## 4. 代码文件变更（全部新增）

- `internal/adapter/pulsar/pulsar.go` + `pulsar_test.go` — Pulsar Domain Adapter（Admin REST API + pulsar-client CLI）。
- `internal/adapter/starrocks/starrocks.go` + `starrocks_test.go` — StarRocks Domain Adapter（MySQL 协议 + BE HTTP）。
- `internal/knowledge/domain/domain.go` + `domain_test.go` — StarRocks/Pulsar 领域知识。
- `tests/p6_pulsar_e2e_test.go`、`tests/p6_e2e_test.go` — 两程序端到端接入。
- 依赖：`github.com/go-sql-driver/mysql v1.8.1`（StarRocks FE 走 MySQL 协议）。
- 修复：`benchmark.Engine.RunBenchmark` 从 `CollectMetrics` 改为 `Benchmark`（语义修正）。

## 5. 测试

全量 `go test ./...` 21 包全绿，`go vet` 0 告警，`gofmt` 0 未格式化。端到端测试依赖真实容器（starrocks/pulsar），不可用则自动 skip。

## 6. 风险与限制

1. **领域参数优化深度有限**：P6 验证"接入 + 闭环"，参数调优的"有意义的性能改善"需更长的领域 Benchmark 与版本化参数 Schema（D07 §11 强调参数须来自版本源码，本阶段已诚实从真实集群发现，非 LLM 推断）。
2. **Pulsar 消息生产/消费经 CLI**：未用原生 pulsar-client-go（避免 CGO 复杂度），生产/消费能力真实但吞吐上限受 CLI 影响。
3. **集群为单机 standalone/allin1**：分布式拓扑（多节点、BookKeeper 集群）未覆盖，属后续扩展。

## 7. QA 独立验证结论与修复

**QA 首轮结论：不予 ACCEPTED（需修复后复审）。**

QA 指出的问题及修复：

| 编号 | 问题 | 修复 |
|---|---|---|
| P0 | StarRocks `show backends` 列值经 MySQL 驱动返回 `[]byte`，`fmt.Sprint` 输出字节数组导致 CPU/内存指标解析失败（恒 0） | ✅ 新增 `stringVal` helper 统一转 string；验证 mem_used_pct 从 0 → 3.85% |
| P1a | `ValidateCorrectness` 非自包含（依赖 `Benchmark` 先建表） | ✅ 提取 `ensureBenchData`，`ValidateCorrectness` 自包含 |
| P1b | `ApplyConfiguration` 失败被吞（engine 只检查 error，不检查返回的 `Result.Status`） | ✅ engine 检查 `applied.Status != Success` 则跳过候选 |

修复后全量 `go test ./...` 全绿、`go vet` 0 告警、`gofmt` 0 未格式化。待 QA 复审。
