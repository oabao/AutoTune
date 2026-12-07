# 验收报告：容器 serve 模式（T5-1 ~ T5-6）

> 验收人：Alex（Engineer / eng-t54）
> 分支：`feature/container-serve`（`8632a35` 真机验证 → `385a981` 回收钩子 → 本次提交 补回退路径）
> 环境：macOS arm64 · docker 29.8.2 · Go 1.22（`~/rsi-toolchain`）· 所有 go 命令 `CGO_ENABLED=0`
> 真机镜像（全部本机已有，零拉取）：`docker.1ms.run/library/node:20-alpine`（arm64 原生）、`php:7.0.0-apache`（**amd64，经 qemu 运行**）、`alpine:latest`
> 验收范围：设计文档 `docs/design/container-serve-design.md` §6 的 V1 / V2 / V3 / V4 全部条目
> 验收日期：2026-12-02

---

## 0. 最终判定

**ALL PASS。** V1 的 8 条断言、V2、V3、V4（零回归 + EROFS）全部在**真实 docker daemon** 上跑通，
且真机验证暴露的 **3 个真缺陷**全部修复并有回归用例。

- 真机用例默认 `t.Skip`，只有 `RSI_REAL_DOCKER=1` 才跑（常规 `go test` 不受影响）。
- 全量门禁：`build` / `vet` / `gofmt` 干净，**39 个包全绿**，`-race`（agent / adapter / controlplane）无竞争。
- 收尾时 `docker ps -a --filter label=rsi.role=serve` 为空（无残留容器）。

---

## 1. V1 主场景：js-demo + node 容器

文件：`internal/adapter/jsadapter/serve_docker_real_test.go`（`RSI_REAL_DOCKER=1`）

| # | 断言 | 用例 | 结论 |
|---|---|---|---|
| 1 | `Start` → SUCCESS、`container_id`/`host_port` 非空、**`ProcessID==0`**、`mount_readonly=true` | `TestRealDockerJSServeEndToEnd` | PASS |
| 2 | 宿主 `GET /healthz` → 200 且 body 含 `"ok"` | 同上 | PASS（`{"status":"ok","workers":2}`） |
| 3 | `docker inspect .State.Running` → `true`；`HealthCheck` → `HEALTHY` | 同上 | PASS（detail = `http 200 …/healthz`） |
| 4 | 业务正确性：`GET /` 两次 checksum 相同 + `correctness==true` | 同上 | PASS（两次均为 `9819da9e5a0f84d3`） |
| 5 | `Stop` → `docker ps -a --filter name=<name>` 为空 | 同上 | PASS |
| 6 | **反向验证**：去掉 `--mode=serve` → `Start` 必须 FAILED，错误体含「立即以 exit=0 退出」+ 最后日志 | `TestRealDockerJSServeMissingModeFlagIsRejected` | PASS（证明就绪门禁不是假的） |
| 7 | 孤儿回收：owner pid 存活不误杀 / owner pid 已死立即回收 | `TestRealDockerReapServeOrphanContainer` | PASS（**语义与设计原稿不同，见 §4.3**） |
| 8 | OOM：`MemLimitMB=32` + `workers=64` → `OOMKilled=true`/exit=137，`health_detail` 含「mem_limit_mb=32 过小」 | `TestRealDockerJSServeOOMCrash` | PASS（**OOM 发生在首次请求而非就绪门禁，见 §4.4**） |

## 2. V2 第二语言：php-demo builtin

文件：`internal/adapter/phpadapter/serve_docker_real_test.go`

| 断言 | 用例 | 结论 |
|---|---|---|
| `Start` 成功；容器内命令 `php -S 0.0.0.0:8080 -t ./`（无宿主绝对路径） | `TestRealDockerPHPBuiltinServe` | PASS |
| `HealthCheck` → HEALTHY | 同上 | PASS |
| `GET /` 返回 php-demo JSON 且 `correctness==true`，两次 checksum 相同 | 同上 | PASS（两次均 `357498a7c5584cf0`） |
| `Stop` 后容器消失 | 同上 | PASS |

## 3. V3 心跳型（`Endpoint=nil` → L3 日志心跳）

文件：`internal/adapter/container_real_test.go`（用 node 跑心跳脚本，理由见 §4.5）

| 断言 | 用例 | 结论 |
|---|---|---|
| `StartServe` 成功且**未发布端口**（`HostPort==0`/`Endpoint==""`） | `TestRealDockerHeartbeatServeIsReadyByLogs` | PASS |
| `HealthCheck` HEALTHY，detail 标注 `log-heartbeat` | 同上 | PASS |
| `docker stop` 后立即 UNHEALTHY（容器版 D-2 回归） | 同上 | PASS（exit=143） |
| `StopServe` 幂等 + 无残留 | 同上 | PASS |

## 4. V4 零回归 + EROFS

| 断言 | 用例 / 命令 | 结论 |
|---|---|---|
| 13 个 adapter 包全绿（local 行为逐字节不变） | `go test ./internal/adapter/...` | PASS |
| EROFS：需写 work_dir 的程序在只读挂载下 `Start` 失败，错误含「只读方式挂载 work_dir」+ `RSI_SERVE_MOUNT_RW=1` | `TestRealDockerServeReadOnlyWorkDirEROFS` | PASS |
| `RSI_SERVE_MOUNT_RW=1` 后挂载变 rw（`docker inspect '{{json .Mounts}}'` 断言 `RW:true`） | 同上 | PASS |

### 4.1 serve 孤儿回收的接线（T5-5 / T5-6）

| 断言 | 用例 | 结论 |
|---|---|---|
| 任务结束回收按 `rsi.task=<id>` 过滤、真的 `rm -f` | `internal/agent/serve_gc_test.go: TestReapTaskServeFiltersByTaskID` | PASS |
| local / remote / 未配置 / nil ctx 一次都不碰 docker | `…: TestReapTaskServeSkipsDockerForNonContainerEnv` | PASS |
| 无 TaskID 不做任务级扫描 | `…: TestReapTaskServeNoTaskIDSkips` | PASS |
| docker 报错不影响任务结果（Run 仍返回业务错误、Report nil） | `…: TestReapTaskServeFailureDoesNotAffectTaskResult` | PASS |
| **无模型回退路径也回收**（两条执行路径汇合点） | `internal/controlplane/runner_serve_gc_test.go: TestExecuteFallbackPathReapsServeContainers` | PASS（**移除 defer 后该用例必 FAIL**，已做变异验证） |
| 本机执行环境不触发回收 | `…: TestExecuteFallbackPathSkipsReapForLocalEnv` | PASS |
| 真机：任务结束钩子删孤儿、留活跃 | `internal/agent/serve_gc_real_test.go: TestRealDocker_ReapTaskServeRemovesOrphan` | PASS |
| 真机：进程启动钩子同上 | `cmd/rsi-web/serve_gc_test.go: TestRealDocker_ReapOrphanServeContainers` | PASS |

---

## 4.2 真缺陷 1：php-demo 在 `php -S` 下返回「HTTP 200 + Fatal error」空壳

- **现象**：`php -S 0.0.0.0:8080 -t ./` + php-demo，`GET /` 返回 **200**，body 是
  `Fatal error: … main() must be of the type array, null given`（cli-server SAPI 下 `$argv` 不存在）；
  修掉后立刻暴露第二层：`fwrite() expects parameter 1 to be resource, string given`
  （`STDOUT`/`STDERR` 常量只在 CLI SAPI 定义）。
- **危害**：L2 探活只看 2xx → 判 HEALTHY，服务实际什么都没算。**只探状态码的探活抓不到。**
- **修法**：`examples/php-demo/index.php` 增加 cli-server 兼容层（`STDOUT`→`php://output`、
  `STDERR`→`php://stderr`、`$argv` 归一为空数组、cli-server 下设 JSON header）。CLI 行为逐字节不变
  （另跑 `php ./index.php --mode=once` 回归正常）。
- **回归**：`TestRealDockerPHPBuiltinServe` 断言两次 checksum 相同 + `correctness==true`。

## 4.3 真缺陷 2：`container_id` 被 docker 的 stderr 告警污染

- **现象**：arm64 宿主跑 amd64 镜像时，`docker run -d` 先向 stderr 输出
  `WARNING: The requested image's platform (linux/amd64) does not match …`；
  `StartServe` 用「合并输出首行」当容器 ID → `Result.Data["container_id"]` 变成这句告警。
- **修法**：`internal/adapter/container.go` 新增 `containerIDFrom`（优先取「整行是 12~64 位十六进制」的行，
  其次第一条非告警行，最后退回首行），单测 `TestContainerIDFrom` 覆盖 5 种输入。

## 4.4 设计假设修正 1：OOM 只会在首次真实请求时发生

- js-demo 的 `/healthz` **零分配**，负载在请求时才分配；且 docker 最小内存限制 6MB
  （`--memory 4m` 直接被 daemon 拒绝），所以「32MB 上限 → Start 阶段 OOM」物理上不可能。
- 实际可复现序列：`Start` 成功 → `GET /`（workers=64）连接被重置 → `docker inspect` 得
  `false|137|true` → `HealthCheck` UNHEALTHY 且 detail 含「mem_limit_mb=32 过小」。
- 结论写进设计文档 Part F 第 7 条：**Start 成功 ≠ 扛得住配置的资源上限**。

## 4.5 设计假设修正 2：`ReapServe` 的触发点与 owner-pid 语义

- 原设计 §6 V1-7 写「`docker kill` 后再 Start 触发 ReapServe 删掉旧容器」——**不成立**，两个原因：
  1. `ReapServe` 当时在生产代码里**零调用方**（真缺口，已在 T5-5/T5-6 接线）；
  2. `shouldReapServe` 的判定是「本机 owner pid 存活 → 不回收（不看 TTL）」，`docker kill` 出来的
     残留容器 owner 是当前活着的进程，按设计**不该删**。
- 现行语义（已写入设计文档 §6 V1-7 / Part E-4）：两个钩子 —— 进程启动（全量扫）+ 任务结束（按 TaskID）；
  只有 owner pid 已死或 owner 不可探活且超 TTL 才删。
- V3 为什么用 node 跑心跳而不是 rust-demo：`rust:alpine` 里 `cargo build` 需要拉 crate，与本任务
  （L3 判据 + 生命周期）无关且脆弱；四个适配器都已把生命周期委托给同一 `StartServe`，
  故在执行层验证 L3 路径即可，js/php 的适配器层闭环由 V1/V2 覆盖。

---

## 5. 交付门禁（命令与结果）

```
CGO_ENABLED=0 go build ./...                                        → OK
CGO_ENABLED=0 go vet ./internal/... ./cmd/...                       → OK
gofmt -l internal cmd                                               → 无输出
CGO_ENABLED=0 go test $(go list ./internal/... ./cmd/... | grep -v '/pulsar$') -count=1
    → 39 个包全部 ok（adapter/* 13 + agent + controlplane + store + worker + cmd/rsi-web …）
CGO_ENABLED=0 go test -race ./internal/agent/ ./internal/adapter/ ./internal/controlplane/ -count=1
    → ok × 3（无 DATA RACE）
RSI_REAL_DOCKER=1 go test ./internal/adapter/jsadapter/ ./internal/adapter/phpadapter/ \
                    ./internal/adapter/ ./internal/agent/ ./cmd/rsi-web/ -run 'TestRealDocker' -v
    → 9 个真机用例全部 PASS
```

> 备注：`internal/adapter/rollback_test.go` 的 `fakeRollbackAdapter.callCount` 在
> `TestRollbackTracker_ConcurrentSafe` 中被 8 个 goroutine 并发 `++`（既存测试夹具缺陷，与 T5 无关），
> 已改为 `atomic.Int64` —— **`rollback.go` 生产代码一行未动**。

## 6. 遗留清单（本轮不做，转 PR 说明）

1. 远端 worker 上的 serve 容器：owner 是远端 hostname，本机无法探活，只能按 TTL（默认 24h）回收，偏慢。
2. `internal/worker` 当前只跑 Benchmark（不跑 serve），故 worker 侧无 serve 容器可漏收；
   已为 `worker/executor.go` 的 `adapter.Context` 补上 `TaskID`，为将来接入 serve 铺路。
3. serve 尚未参与优化打分（指标仍来自 `Benchmark` 的 once/bench 语义）。
