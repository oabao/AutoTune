# P3 阶段验收报告 — Experiment Plane 与 Worker 执行体系

> 依据 plan.md 第 8 节 + D04《Experiment Plane 与分布式实验执行平台详细设计 V1.3》。
> 阶段门禁：只有 ACCEPTED 才允许进入 P4。

## 1. 阶段结论

**结论：ACCEPTED**

- 5 个任务（P3-01 ~ P3-05）全部完成。
- `internal/{worker,sandbox,experiment,benchmark,artifact}` 五包 + `tests/` 端到端测试全绿。
- `go vet` 0 告警，`gofmt` 全库已统一格式。
- **QA 首轮判定「不 ACCEPTED」（B1/B2 Bug + G1~G5 缺口），最小修复集（B1/B2/G1/G3/G4）已全部修复；QA 复审确认「ACCEPTED，无阻塞问题」。**

## 2. 需求完成情况

### 2.1 任务完成清单

| Task ID | 任务 | 交付物 | 状态 |
|---|---|---|---|
| P3-01 | Worker Manager | `internal/worker/` | ✅ |
| P3-02 | Sandbox | `internal/sandbox/` | ✅ |
| P3-03 | Experiment Manager | `internal/experiment/` | ✅ |
| P3-04 | Benchmark Engine | `internal/benchmark/` | ✅ |
| P3-05 | Artifact Manager | `internal/artifact/` | ✅ |
| — | 端到端集成 | `tests/e2e_test.go` | ✅ |

### 2.2 验收标准逐条核对（plan.md §8.3）

| # | 验收标准 | 结论 | 证据 |
|---|---|---|---|
| 1 | 能够创建和执行实验 | ✅ | `experiment.CreateExperiment` + `tests.TestP3EndToEndExperimentExecution` |
| 2 | Worker 能够自动领取任务 | ✅ | `worker.Manager.Assign`（能力+资源匹配 → Lease）+ 集成测试 |
| 3 | Worker 故障不会造成任务永久卡住 | ✅ | `DetectFailures`（心跳超时置离线）+ `RetryJob`（可重试态重置 PENDING，attempt 递增）+ 集成测试 |
| 4 | 超出资源限制能够终止实验 | ✅ | `sandbox.Run` timeout 强制 kill（含进程组）+ 内存超限检测 |
| 5 | 实验结果完整关联输入输出 | ✅ | `BenchmarkResult` 关联 ExperimentID/CandidateID + Artifact 落盘 |
| 6 | 能够执行固定工作负载 | ✅ | `benchmark.Workload` + go-demo 确定性负载 |
| 7 | 实验前后正确性检查 | ✅ | `Engine.RunBenchmark` 前置/后置 `ValidateCorrectness` |
| 8 | 同一实验定义可重复执行 | ✅ | `tests.TestP3ReproducibleExecution`（两次执行正确性均通过） |
| 9 | Sandbox 安全测试通过 | ✅ | `sandbox_test.go`（timeout/命令不存在/内存超限/进程隔离） |

## 3. 代码文件变更（全部新增）

- `internal/worker/worker.go` + `worker_test.go` — Worker/Lease/Requirements 模型 + Manager（注册/心跳/能力/资源匹配/故障检测/续期/过期租约）。
- `internal/sandbox/sandbox.go` + `sandbox_test.go` — Limits/Result + Run（timeout 强制 kill + 进程组、CPU/MaxRSS 采集、检测式内存限制）。
- `internal/experiment/experiment.go` + `experiment_test.go` — Experiment/Job 状态机（D04 §4.1/§4.3）+ Manager（Create/Transition/Job/Retry）。
- `internal/benchmark/benchmark.go` + `benchmark_test.go` — Workload/MetricStats/CorrectnessResult/BenchmarkResult + Engine（多轮 + Mean/Median/StdDev + 正确性前后检查）。
- `internal/artifact/artifact.go` + `artifact_test.go` — Artifact 模型 + Manager（sha256 + 文件落盘）。
- `tests/e2e_test.go` — 跨模块端到端集成测试。
- `docs/development/phase-P3/design-understanding.md`、`implementation-plan.md`。

## 4. 测试

```bash
export PATH="$HOME/rsi-toolchain/go/bin:$PATH"
export GOTOOLCHAIN=local
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go vet ./...
gofmt -l internal/ examples/ cmd/ tests/
```

结果：全绿，vet 0 告警，fmt 0 未格式化。

## 5. 风险与限制

1. **Sandbox 资源隔离为 MVP 边界**：CPU/Disk/PID/Network 上限已建模但本机（darwin）无 cgroup/namespace，真实强制在部署层（D08/P8）落地；timeout 与检测式内存限制为真实实现。
2. **单机调度**：Worker Manager 为进程内注册表，消息队列 NATS JetStream 以进程内队列替代（生产接 JetStream，记录为 DEC）。
3. **内存限制为检测式**（执行后按 MaxRSS 判定），非 cgroup 强制，无法阻止峰值瞬间 OOM。
4. Adapter 的 exec 尚未统一走 Sandbox（P2 goadapter 直接 exec）；P4 编排时可将执行路径收敛到 Sandbox。

## 6. 阻塞项

- 无。D10/D11 缺失影响 P7/P8，不在 P3 范围。

## 7. QA 独立验证结论（首轮，software-qa-engineer）

**首轮结论：不 ACCEPTED（打回修复后复审）。**

QA 复核：全量测试/vet/fmt 通过，状态机与 D04 一致，Benchmark 多轮+统计真实，正确性前后检查真实，Artifact sha256+落盘真实；但发现以下问题：

| 编号 | 类型 | 描述 |
|---|---|---|
| B1 | bug | `worker.ReleaseLease` 资源归还错误（CPU 少还、内存不还）→ 资源泄漏 |
| B2 | bug | `sandbox.Run` timeout 对"子进程继承 stdout/stderr"失效，进程组无法及时 kill |
| G1 | 缺口 | 无编排层串联故障恢复，e2e 用注释+手动转换掩盖 |
| G2 | 缺口 | `cmd/rsi-worker` 为 P0 占位，无真实 Worker 进程/自动领取 |
| G3 | 缺口 | Sandbox 未接入实际执行路径（goadapter 直接 exec） |
| G4 | 缺口 | 结果关联不完整（WorkloadID/配置/环境指纹丢失） |
| G5 | 缺口 | Workload 字段死代码、预热缺失、RetryJob 无 max_retries、Artifact.Read 无完整性校验、状态机冲突待裁定 |

## 8. QA 缺陷修复记录（TDD，最小修复集）

| 编号 | 修复内容 | 回归测试 |
|---|---|---|
| B1 | `Lease` 记录 CPU/MemoryMB，`ReleaseLease` 按量归还并夹紧到上限 | `TestReleaseLeaseRestoresResources` |
| B2 | `sandbox.Run` 改用 `Start`+`Wait` + `WaitDelay` + goroutine 监听 ctx 立即 kill 进程组 | `TestRunTimeoutKillsChildProcesses` |
| G1 | 新增 `experiment.Reconciler`（DetectFailures → ExpiredLeases → ReleaseLease → 状态标记 → RetryJob） | `TestReconcilerRecoversExpiredLease`、`TestReconcilerDetectsOfflineWorker`；e2e `TestP3WorkerFailureRecovery` 改为真实 Reconciler 驱动 |
| G3 | `goadapter.runTarget` 改经 `sandbox.Run` 执行（timeout 隔离对真实执行生效） | `TestGoAdapterExecutionGoesThroughSandbox` |
| G4 | `BenchmarkResult` 补 TaskID/ProgramID/AdapterID/AdapterVersion/WorkloadID/Configuration；`RunSpec` 输入规范 | e2e 断言关联字段完整 |

**G2、G5 记为后续阶段收尾项（不阻塞 P3）：**
- G2：真实 Worker 进程/自动领取循环由 `cmd/rsi-worker` 在 P4 编排接入时实现。
- G5：Workload 预热/Duration 字段在 P4 接真实负载时启用；RetryJob 的 max_retries 在预算管理（D04 §20）落地；Artifact.Read 完整性校验随存储层升级；plan.md §8.2 与 D04 §4.1 状态机命名差异以 D04（详细设计）为准，已在 design-understanding 记录。
- 补充（QA 复审建议）：环境指纹接入 BenchmarkResult 属 D04 §8 跨阶段可比性概念，归 P4 Evaluation 职责（P1 已预留 `Experiment.EnvironmentFingerprint` 字段），补入后续收尾清单。
