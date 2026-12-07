# 验收报告：serve 评测（T05 真机验证 + 回归）

> 设计依据：`docs/design/serve-eval-design.md`（Part B3/B5/B6、Part C10、Part D 的 T05 条目、Part F7、F-补5）
> 被测分支：`feature/serve-t05-verify`（基于 `c80400a`；T01–T04 已合并于 PR #18 / #19 / #20）
> 真机环境：macOS arm64（OrbStack）· docker 29.8.2 · Go 1.22.5 darwin/arm64 · 所有 go 命令 `CGO_ENABLED=0`
> 真机镜像（本机已有，零拉取）：`docker.1ms.run/library/node:20-alpine`（arm64 原生）、`alpine:latest`
> 压测器产物：`bin/rsi-loadgen-linux_arm64`（sha256 前 12 位 `84261dcedf28`）
> 验收人：QA（严过关）· 实现方：Engineer（Alex）· 验收日期：2026-12-03

---

## 0. 最终判定

**T05 = 部分完成（有条件通过）。** 下面三条按**严重度**排序，**第 1 条是读者最该注意的**——不要把「部分完成」读成「通过了，只是有点小尾巴」。

### 0.1【最重｜可能影响结论有效性】每窗口 ≈19 样本，`latency_p99_ms` 目前不具备设计所假定的统计意义

设计把「8s ⇒ 每窗口数百~数千请求 ⇒ 单窗口 p99 已稳定」当作 `latency_p99_ms = N 个窗口 p99 的均值` 这个口径的**前提条件**（设计 line 298 / line 373）。实测 ≈19 样本/窗口（§5-a 有完整实测：mean=266ms/请求、并发 2 时 2.4 req/s、8s 窗口≈19 请求），此时：

- `latency_p99_ms` **实质等于最大值**（19 样本的 99 分位就是第 19 个），不是分位数估计；
- `error_rate` 分辨率只有 1/19 ≈ 5.3%，比常见错误率阈值还粗。

而 `js-serve-demo` 是产品里**唯一**的 serve 载体 ⇒ 这是产品级偏差，不是测试环境特例。

⇒ **数值本身仍可读出，但跨候选比较的统计意义未成立。** 措辞边界：这不等于「指标一定是错的」，而是「按设计自己定的口径，样本量不足、p99 退化」。此条**不因 L-1~L-4 收口而消失**，需产品决策（§5-a 给出 4 个选项及各自代价，未选）。

### 0.2【覆盖缺口，不是结论错误】Linux 实机（F7）未验证

本机是 darwin/arm64 + OrbStack，其端口转发层、容器 embedded DNS、cgroup v2 路径与 Linux 原生 daemon 不同，结论**不可外推**；设计 F7 自己要求「本机跑不了则显式写待 CI/Linux 补充，不许假装验证过」（§4.2）。这是覆盖缺口，不是已验结论有错。

### 0.3【已于本轮全部收口，不再阻塞】L-1 ~ L-4

| # | 遗留项 | 状态 |
|---|---|---|
| L-1 | 矩阵路径（`serveCaseRunner.RunCase`）缺每窗口健康检查 | **已收口** |
| L-2 | P0-2 修法 a 缺非 docker 守卫（CI 抓不到回归） | **已收口** |
| L-3 | C10-3 静态断言的 R1/R3 过严、R6 冗余子句 | **已收口** |
| L-4 | 三处文案与实测不符 | **已收口** |

逐项「收口前 → 收口后 → 证据」见 **§6.5 收口确认**（含两处分两次注入的破坏性复检结果，证明 L-1 与 L-2 各有专属守卫、不是一处兜住两处）。

### 0.4 证据来源与边界

- 本报告 §1–§11 的**真机数据、破坏性验证结果、全量回归结果**，均取自实测输出（§10 逐项列出命令与源码位置）。
- 真机链路共**两轮独立执行**：QA 复核轮（数据见 §2 各项日志，如 dd `p99=961.89ms / 2.4 req/s`）与定稿前复跑轮（`TestRealServeNetworkMatrixDockerToDocker 22.69s` / `DockerToLocal 15.11s` / `LocalToDockerIsRejected 0.32s` / `AbortsWhenServeDiesDuringSampling 6.49s` / `ClientUnreachableAbortsSampling 11.80s` / `OnLinuxHost SKIP`，`ok 58.962s`）。两轮结论一致。
- 报告中任何形如「PASS」的措辞，均指**该条验证项在真机上通过**，不代表 T05 整体已验收。

---

## 1. 验收结论（T01–T05 逐项）

| 项 | 状态 | 一句话依据 | 证据位置 |
|---|---|---|---|
| **T01** serve 句柄 / C10-1 端口发布 / 压测驱动契约与产物 | **ACCEPTED** | 真机三个 serve 容器的 `HostPort` 均 > 0；`client=docker` 时选中 `rsi-loadgen-linux_arm64`（非宿主 darwin 产物） | §3（C10-1、C10-5）；`requireRealServeDocker`（断言产物名含 `linux`）；真机日志 `host_port=32894/32895/32896` |
| **T02** `ServeEngine.RunServe` + `serveCaseRunner` + `ResolveEvalMode` + `Rounds>=3` 门禁 | **ACCEPTED** | 端到端跑出 `窗口=3` 的真实指标；`Rounds>=3` 门禁为既有单测 | §2.2；§2.6（`Windows=6`）；`TestRunServeRejectsLessThanThreeRounds` |
| **T03** 任务流接入 + 任务专属评测网络 | **ACCEPTED** | 两 taskID 得两个独立网络且可回收；同网络按容器名 200、默认 bridge `bad address` | §2.1；`TestRealDockerEvalNetworkIsTaskScopedAndRecyclable`、`TestRealDockerServeContainerJoinsEvalNetwork` |
| **T04** 内置压测器 `rsi-loadgen`（三平台产物 + sha256 + 缺失降级） | **ACCEPTED** | 真机用 linux/arm64 产物端到端产出报告；C10-5 断言通过 | §2.2；`requireRealServeDocker`。注：F-补5 的「loadgen 缺失」第 5 种 reason 未实现，见 §7-3 |
| **T05** 真机验证 + 回归 + 验收记录 | **部分完成**<br>（Linux 待 CI + 样本量待决策） | 真机主链路（网络三格 / 端到端 / 失败路径 / 矩阵复用 / 破坏性验证 / 全量回归）全部跑通；**4 项遗留已全部收口**（§6.5） | 本报告全文；收口证据见 §6.5 |

**为什么收口后仍不能写 ACCEPTED**（两条，均可指向证据）：
1. **每窗口 ≈19 样本**，与设计的统计前提差 1~1.5 个数量级，`latency_p99_ms` 的跨候选比较意义未成立，属**待产品决策**项（§5-a / §0.1）；
2. **Linux 实机（F7）未验证**（§4.2）——覆盖缺口，只能由 CI/Linux 补。

> 原先的第三条「4 项遗留未收口」已于本轮全部关闭（§6.5），故从阻塞理由中移除。**T05 终态写作「部分完成（Linux 待 CI + 样本量待决策）」**：遗留都收口了但仍非 ACCEPTED 的原因只剩上面两条，不写清会被读者误解为「还有没修完的缺陷」。

---

## 2. 验证矩阵表

### 2.0 总表

| # | 验证项 | 方式 | 实际结果 | 证据（测试名 / 命令） |
|---|---|---|---|---|
| 1 | docker × docker 端到端 | 真机 | PASS（容器名可达，指标非零） | `TestRealServeNetworkMatrixDockerToDocker` |
| 2 | docker × local 端到端 | 真机 | PASS（宿主 loopback 可达） | `TestRealServeNetworkMatrixDockerToLocal` |
| 3 | local × docker 明确拒绝 | 真机 | PASS（0 窗口，采样前返回可操作错误） | `TestRealServeNetworkMatrixLocalToDockerIsRejected` |
| 4 | 同网络/跨网络对照 | 真机 | PASS（同网络 200 / 默认 bridge `bad address`） | `TestRealDockerServeContainerJoinsEvalNetwork` |
| 5 | P0-1 探针可达性修复 | 真机实验 + 单测 + 破坏性 | 缺陷属实、修法正确 | §2.3 / §2.4；`curl` 四路对照；`TestServeProbeTargetFallsBackToHostPortForDockerNetwork` |
| 6 | P0-2 崩溃与不可达判据修复 | 真机 + 单测 + 破坏性 | 缺陷属实、修法正确；**收口后有两个无 docker 专属守卫** | §2.4；`TestRealServeAbortsWhenServeDiesDuringSampling`；`TestWindowFailureReasonTreatsAllFailedRequestsAsFailure`；§6.5 X.2-b 的 `TestRunServeAbortsWhenServeBecomesUnhealthyMidSampling` / `TestRunServeMatrixAbortsWhenServeBecomesUnhealthyMidCase` |
| 7 | 失败路径：启动失败 | 真机 | PASS（句柄 nil、无残留） | `TestRealDockerServeStartFailureLeavesNoResidue` |
| 8 | 失败路径：就绪超时 | 真机 | PASS（耗时 8.831s、无残留） | `TestRealDockerServeReadyTimeoutLeavesNoResidue` |
| 9 | 失败路径：采样中崩溃（单路径 + 矩阵路径） | 真机 + 单测 | PASS（单路径 `windows=1`；矩阵路径中止至 `windows=6` 前） | `TestRealServeAbortsWhenServeDiesDuringSampling`、`TestRealDockerServeCrashMidRunLeavesNoResidue`；矩阵侧 `TestRunServeMatrixAbortsWhenServeBecomesUnhealthyMidCase`（§6.5 L-1） |
| 10 | 失败路径：客户端不可达 | 真机 | PASS（4654 请求全失败、serve 仍 HEALTHY） | `TestRealServeClientUnreachableAbortsSampling` |
| 11 | C10-4 网络任务隔离 | 真机 | PASS | `TestRealDockerEvalNetworkIsTaskScopedAndRecyclable` |
| 12 | 负载矩阵 × serve 复用 | 真机 | PASS（`Start=1`、`Windows=6`） | `TestRealServeMatrixReusesOneHandle` |
| 13 | C10-3 生命周期单收口 | 静态扫描 | PASS（7 条规则 R1–R7 + 自检；收口前的过严问题已修正，§6 L-3 / §6.5 X.2） | `TestServeLifecycleInvariantSingleCleanupPoint`、`TestServeLifecycleInvariantCatchesViolation` |
| 14 | Linux 实机（F7） | — | **未验证**（SKIP） | `TestRealServeOnLinuxHost`（§4.2） |
| 15 | 8 适配器 once 零回归 | 单测 | PASS | §8.1 |
| 16 | 全量回归（43 包） | 单测 | PASS（复核轮首轮 1 包 flaky，见 §5-e；**定稿轮零失败**） | §8.2 |
| 17 | 破坏性验证（守卫有效性） | 注入 | 4 组均按预期变红/暴露缺口 | §2.7 |

### 2.1 网络可达三格（真机原文）

| 格 | 期望 | 真机实测 | 结论 |
|---|---|---|---|
| **docker × docker** | 同任务网络内按容器名直达，端到端产出指标 | `name=rsi-serve-js-serve-demo-3231756e host_port=32894 network="rsi-eval-t05-dd-17962"`<br>`目标 mode=docker-network url=http://rsi-serve-js-serve-demo-3231756e:8080` | PASS |
| **docker × local** | 不建任务网络；宿主经已发布 `127.0.0.1:<HostPort>` 直达 | `host_port=32895 network=""`<br>`目标 mode=local-loopback url=http://127.0.0.1:32895` | PASS |
| **local × docker** | 明确拒绝 | 用例 0.81s 结束、**0 个窗口**；`RunServe 错误（真机原文）：serve 评测拒绝执行：压测客户端在容器内无法访问宿主本地服务（容器内的 127.0.0.1 是它自己的网络命名空间）：请把客户端环境也设为 local，或把被测程序放进容器（runtime 配 docker）` | PASS（拒绝，非超时/连接失败） |

**同网络 / 跨网络对照**（`TestRealDockerServeContainerJoinsEvalNetwork` 真机原文）：

```
[4] 同网络客户端 `wget -qO- http://rsi-serve-js-demo-37eec5d4:8080/` → 200
    body={"status":"ok","correctness":true,"checksum":"357498a7c5584cf0",...}
[5] 默认 bridge 客户端 同一 URL → wget: bad address 'rsi-serve-js-demo-37eec5d4:8080'
[6] 容器仍在网络中时 network rm → 失败（active endpoints），停止容器后回收成功
```

⇒ 设计 E4「同网络可达 / 不同网络不可达」在真机成立；docker 内置 DNS 只对同网络容器有效。

**local × docker「是拒绝还是失败」的判定依据**（避免「失败后被解读成拒绝」）：
1. 代码层：`adapter.ResolveLoadTarget` → `resolveLocalServeTarget`，`clientEnv.Kind == docker` 时**直接** `return LoadTarget{}, errors.New("压测客户端在容器内无法访问宿主本地服务…")`（`internal/adapter/eval_network.go:328-333`）；
2. 用例先**单独**断言 `ResolveLoadTarget` 返回 error（与 `RunServe` 解耦），再断言 `RunServe` 透出同一句话；
3. 断言 `summary.Windows == 0`（拒绝发生在采样前，没有白跑窗口），并用**前后容器集合对比**证明未创建任何容器。

### 2.2 端到端指标（真机输出）

| 格 | 真机日志 |
|---|---|
| docker × docker | `latency_p99_ms=961.89ms cpu_seconds=2.099s throughput=2.4/s error_rate=0.0000 窗口=3 资源来源=""` |
| docker × local | `latency_p99_ms=926.94ms cpu_seconds=2.282s throughput=2.4/s error_rate=0.0000 窗口=3 资源来源=""` |

`assertServeMetrics` 的判据（防止「查不到就跳过」的假绿）：`runErr==nil`、`Correctness.Passed`、`Windows>=3`、`Benchmark.Rounds>=3`，且 `latency_p99_ms` 与 `cpu_seconds` 两个指标**必须存在、`Mean>0`、`Values` 非空**。

### 2.3 P0-1：平台侧探针可达性（本轮修复，独立复核）

**缺陷**：`checkServeProbe` 由**平台宿主进程**用 `http.Client` 发起；`client=docker` 时 `ResolveLoadTarget` 返回 `http://<容器名>:<cport>`（这是给**客户端容器**用的地址），平台主机不在任务网络内 ⇒ 前检必然失败 ⇒ 一个采样窗口都跑不出来。

**独立复核实验**（自建对照容器：静态 Go HTTP server，`--network <自定义网络> -p 127.0.0.1::8080`，body=`hello-from-container`）：

| 路径 | 实测结果 |
|---|---|
| 宿主按容器名（绕代理，纯 DNS） | `code=000 err=Could not resolve host: <容器名>`（curl exit 6） |
| 宿主按容器名（走环境 `HTTP_PROXY`，等价 Go `DefaultTransport`） | **`502`** |
| 宿主 `127.0.0.1:<HostPort>` | `200 hello-from-container` |
| 同网络容器内按容器名 | `200 hello-from-container` |

**补充细节（实现方未提到）**：`probeServeTarget` 用 `&http.Client{Timeout:…}`，Transport 为 nil ⇒ `http.DefaultTransport` ⇒ 遵循 `ProxyFromEnvironment`。故配置了 `HTTP_PROXY` 的机器上，未修前宿主探针拿到的是**代理返回的 502**而非 DNS 错误：

```
upstream connect failed: failed to lookup address information: nodename nor servname provided, or not known
```

该字符串在 §2.7-a 的破坏性验证中被原样复现。

**修法**：`serveRunPlan` 新增 `probeTarget`；`target.Mode == docker-network` 且 `Container.HostPort > 0` 时，探针改走 `http://127.0.0.1:<HostPort>`；压测窗口仍走 `target`。

**「探针与压测打同一实例」的论证**（四条，缺一不可）：
1. `-p 127.0.0.1::<PublishPort>` 是 Docker 对**同一容器的同一端口**做 DNAT，不可能是别的进程；
2. 端口同一：`serve_target.go:194` `spec.PublishPort = req.Endpoint.ContainerPort`；`container.go:835` 用 `PublishPort` 发布；`eval_network.go:353` `serveEndpointPort()` 返回 `h.Endpoint.ContainerPort`；
3. 容器同一：`serveKey = programID|workDir` + 适配器二次 Start 拒绝 ⇒ 一个候选只有一个 serve 容器；
4. 实验佐证：上表 loopback 与「同网络按名字」返回的 body **逐字节相同**，且只有一个容器在跑；
5. 端到端佐证：docker×docker 真机跑通 前检×2 + 后检×1 + 3 窗口，后检通过说明压测后实例仍确定性——若探针打的是另一个实例，后检对被测实例毫无结论力。

**代理稳健性**：Go 的 `httpproxy` 对 loopback 地址**无条件**绕过代理。实测：把 `NO_PROXY` 置空后重跑 docker×local，仍 PASS（`host_port=32904 / p99=924.14ms / cpu=2.279s / throughput=2.5/s`），证明修法在企业代理环境下不被劫持。

**`HostPort == 0` 不改写：判定合理**。生产路径下 `resolveDockerServeTarget` 要求 `Endpoint.ContainerPort > 0` ⇒ `PublishPort > 0` ⇒ docker 必然分配 `HostPort`；`HostPort == 0` 只可能来自假执行器或 **C10-1 被破坏**。不改写让不变量破坏如实暴露，方向正确（非本次遗留）。

### 2.4 P0-2：serve 崩溃 / 客户端不可达的判据（本轮修复）

**缺陷**：`rsi-loadgen` 把「连接被拒」记为**错误请求**，仍输出完全合法的报告（`requests=N, errors=N, error_rate=1, throughput=0`）；而原失败判据只看协议层错误 ⇒ 全失败窗口被判为「有效」⇒ serve 已死仍采满 3 窗口，靠后置探针才失败。

**修法**：a) 每窗口都做 `CheckServeHealth`，UNHEALTHY 立即中止；b) `windowFailureReason` 增加「`requests>0` 且 `errors>=requests` → 窗口失败」。

**复核结论**：
- 修法 a 与设计 B6 原文一致（「采样中 serve 崩溃 → `CheckServeHealth` 判 UNHEALTHY → 中止」「连续失败**或 serve 不健康** → 中止本候选」），属**实现回归设计**而非新发明；
- 修法 b 与 B6「客户端不可达 → 有效窗口不足 → 跳过候选」一致；
- **性能代价可忽略**：`docker inspect` 实测 ~34ms/次，占 8s 窗口 0.4%；local serve 用 `Signal(0)`，微秒级；
- **`errors >= requests` 不误判部分失败**：`100/50` 仍判成功（有效数据）；`100/100` 才判失败——全失败窗口没有任何成功样本，p99/throughput 全为零值，本就不是数据；
- **缺陷残留（见 §5-d）**：`Requests == 0` 时不触发该规则，零请求窗口仍会被算作有效窗口。

### 2.5 失败路径（设计 B6 失败路径矩阵，逐项真机）

| 失败点 | 用例 | 真机证据 | 结论 |
|---|---|---|---|
| 启动失败（容器启动后即退出） | `TestRealDockerServeStartFailureLeavesNoResidue` | `StartServe 错误：容器 rsi-serve-t05-start-fail-ef698a41 在就绪前立即以 exit=0 退出：…目标程序的 serve 模式可能未真正进入长驻分支…`；句柄 nil；无残留 | PASS |
| 就绪门禁超时（进程活着不监听） | `TestRealDockerServeReadyTimeoutLeavesNoResidue` | 耗时 **8.831s**（未提前放弃）；`HTTP 探活失败（http://127.0.0.1:32899/healthz）：EOF`；同时日志仍刷 `{"status":"running"}` ⇒ 心跳判据未误判为健康；无残留 | PASS |
| 采样中 serve 崩溃 | `TestRealServeAbortsWhenServeDiesDuringSampling` | `RunServe err=采样第 1 个窗口时 serve 已不健康，中止本候选（已完成的窗口不可比，不进 Pareto）…`，`windows=1`；崩溃后不得同时给出「正确性通过 + 有指标」 | PASS |
| 客户端不可达 | `TestRealServeClientUnreachableAbortsSampling` | `err=连续 3 个采样窗口失败（第 1 个起）… 窗口内 4654 个请求全部失败（error_rate=1），没有任何有效样本`；serve 仍 `HEALTHY` | PASS |
| 崩溃后的收尾 | `TestRealDockerServeCrashMidRunLeavesNoResidue` | kill 后 `CheckServeHealth=UNHEALTHY`；`StopServe` 两次调用均 nil（幂等）；容器停止后网络可回收；无残留 | PASS |

**残留检查**：上述每条用例末尾均调用 `assertNoServeResidue`（容器 `ps -a` + 网络 `network ls` 双判据，按**本用例自己的**名字精确匹配）。验收结束时复查：无 `rsi-serve-*` 容器、无 `rsi-eval-*` 网络。

### 2.6 负载矩阵 × serve（设计 B6 方案 A：复用 vs 重启）

```
[矩阵×serve] PASS：Start=1 次、Windows=6（=2 case × 3 轮）、指标 12 个、各指标 Values 长度=1
[矩阵×serve] 收尾确认：无残留容器
```

判据必须**两条同时成立**才证明复用：`Start==1`（不是 1 per case）**且** `Windows==cases×Rounds`（只 start 一次但没真跑到每个 case 上，是另一种假绿）。另断言每条指标 `Values` 长度为 1（矩阵聚合口径，而非多轮均值）。
证据：`TestRealServeMatrixReusesOneHandle`（`internal/optimizer/serve_matrix_reuse_real_test.go`）。
**已知不足（非遗留缺陷，建议后续补）**：未断言两个 case 各自产出了不同 concurrency 的执行事实，理论上两 case 用同一份 Params 也能过。

### 2.7 破坏性验证（证明守卫真的能红）

方法：备份 → 注入 → 跑用例 → 原样覆盖回 → md5 逐字节校验。基线 `internal/benchmark/serve_benchmark.go = 48a3fb22b9b1231bf5af80950f9dc2d8`（撤回后恢复该值）。

| # | 注入内容 | 结果 | 注入态 md5 |
|---|---|---|---|
| **a** | 探针地址改回 `target`（撤销 P0-1 修复） | **单测红**：`平台侧探针应改走 local-loopback，实际 mode="docker-network"`<br>**真机红**：`正确性判定必须通过，实际失败：探针响应状态码 502 不是 2xx/3xx（GET http://rsi-serve-js-serve-demo-a20d701b:8080 /），响应体：upstream connect failed: failed to lookup address information: nodename nor servname provided` | `df6ff8d0…` |
| **b** | 去掉「每窗口健康检查」（撤销 P0-2 修法 a） | **真机红**：`err=连续 3 个采样窗口失败… windows=3` ⇒ 断言 `崩溃后仍报 3 个完整窗口` 触发<br>**非 docker 全部仍绿**：`ok rsi-platform/internal/benchmark 37.073s` ⇒ **暴露守卫缺口（§6 L-2）** | `8501b612…` |
| **c** | 去掉 `errors >= requests` 判据（撤销 P0-2 修法 b） | **单测红**：`TestWindowFailureReasonTreatsAllFailedRequestsAsFailure/全部请求失败（连接被拒）`<br>**真机红**：`RunServe err=<nil>`，`summary=&{Windows:3 Correctness:{Passed:true}}` ⇒ 精确复现原始 bug 形态 | `191445c2…` |
| **d1** | 在采样层注入「顺手加个 ctx 监听兜底」 | **红**：`R1 违规：出现 ctx.Done() 1 次`（规则对真实违规有效力） | — |
| **d2a** | 注入与生命周期**无关**的合法并发闸门 `make(chan struct{}, n)` | **误红**：`R1 违规：出现 make(chan 1 次。编排层不得创建用于「等待清理完成」的 channel` ⇒ R1 过严（§6 L-3） | — |
| **d2b** | 把 `stop()` 定义整体上移到 `Evaluate()` 之前（纯排版，`go build` 通过） | **误红**：`R3 违规：s.Adapter.Stop( 出现在 defer s.stop( 之前` ⇒ R3 判据测的是文本定义顺序（§6 L-3） | — |

撤回后：`serve_benchmark.go` md5 恢复基线；`internal/optimizer/serve_evaluator.go` 无 diff；QA 未留下任何改动（§11）。

> **本表是复核轮的「收口前」记录，因此 b/d2a/d2b 三行呈现的是当时的缺陷形态。** 收口后的重跑结果见 **§6.5 X.2**：b 拆成「只禁单路径 / 只禁矩阵路径」两次注入（各自变红，证明 L-1 与 L-2 各有专属守卫）；d2a/d2b 均已由「误红」变为「绿」。

---

## 3. C10 五条不变量逐条核对

| 不变量 | 规则原文（要点） | 对应测试 / 校验 | 结果 |
|---|---|---|---|
| **C10-1** | `-p 127.0.0.1::<cport>` 必须始终存在，不许因「用了评测网络」就省掉 | 假 docker 断言参数含 `-p 127.0.0.1::8080`：`TestDockerStartServe_PublishesLoopbackPort`（`container_test.go`）；注入评测网络后仍存在：`TestServeContainerNetworkOverrideKeepsLoopbackPublish`（`eval_network_test.go`）、`TestRealDockerServeContainerJoinsEvalNetwork`（`serve_network_test.go`）；真机侧 `HostPort>0` 由 `startServeForReal` 前置 Fatal 断言（真机日志 `host_port=32894/32895/32896`） | **PASS** |
| **C10-2** | `Rounds >= 3`，不满足时 `RunServe` 入口直接返回 error，不静默提升 | `TestRunServeRejectsLessThanThreeRounds`（错误含「至少 3 个采样窗口」与 Pareto 后果）；本报告所有真机窗口数均为 3 或 6 | **PASS** |
| **C10-3** | `StartServe` 成功后必须立刻 `defer StopServe`；禁止第二套 ctx watcher / 清理逻辑 | `TestServeLifecycleInvariantSingleCleanupPoint`（7 条规则 R1–R7）+ `TestServeLifecycleInvariantCatchesViolation`（自检 + 合法样本零违规） | **PASS**。收口前 R1/R3 存在误报（§2.7-d2a/d2b），本轮已修正并重跑确认：合法形态转绿、真实违规仍红（§6.5 X.2）；此项**不再是遗留** |
| **C10-4** | 网络名必须含 taskID（`rsi-eval-<taskID>`），禁止全局共用固定网络名 | `TestEnsureEvalNetworkIsTaskScoped`（单测）+ `TestRealDockerEvalNetworkIsTaskScopedAndRecyclable`（真机：`rsi-eval-t05net-a-179` / `rsi-eval-t05net-b-179` 两独立网络，均可回收） | **PASS** |
| **C10-5** | 任何要在 client 容器内执行的平台二进制必须是目标平台产物，禁止挂宿主二进制 | 平台选择单测：`TestLoadgenPlatformDockerUsesImagePlatform` / `TestLoadgenPlatformDockerFallsBackToLinux` / `TestLoadgenPlatformLocalUsesHost`（`loadgen_artifact_test.go`）；sha256 校验：`TestResolveLoadgenArtifactHashMismatch`；真机侧 `requireRealServeDocker` 断言 `client=docker` 时产物名含 `linux`（实测 `rsi-loadgen-linux_arm64`） | **PASS** |

---

## 4. 真机环境与 Linux 未验证声明

### 4.1 真机环境

| 维度 | 取值 |
|---|---|
| 宿主 OS / 架构 | macOS arm64（`darwin/arm64`） |
| 容器运行时 | docker 29.8.2，OrbStack 虚拟化层 |
| Go | go1.22.5 darwin/arm64（`~/rsi-toolchain/go`），全部命令 `CGO_ENABLED=0` |
| serve 镜像 | `docker.1ms.run/library/node:20-alpine`（arm64 原生，本机已有） |
| 压测客户端镜像 | `alpine:latest`（只需 `sh` + 静态 `rsi-loadgen`） |
| 压测器产物 | `bin/rsi-loadgen-linux_arm64`，sha256 前 12 位 `84261dcedf28` |
| 门禁 | 所有真机用例默认 `t.Skip`，仅 `RSI_REAL_DOCKER=1` 执行；缺 docker / 缺镜像 / 缺产物一律 SKIP 并写明原因，**不静默 PASS** |
| **运行约束** | **真机用例必须独占机器**：与全量 `go test ./internal/...` 不得并发，与另一个真机测试进程也不得并发。原因与例外见 §9-10 |

### 4.2 Linux 实机（F7）：**未验证**

- **代码位置**：`internal/benchmark/serve_benchmark_real_test.go` → `TestRealServeOnLinuxHost`。在非 linux 宿主上必然 SKIP。
- **真机 SKIP 原文**：
  ```
  Linux 实机用例待 CI/Linux 环境补充（当前宿主 darwin/arm64）：本机是 darwin，serve 容器在
  OrbStack 虚拟化层下运行，其 docker 网络语义（宿主 loopback 发布、容器 DNS、cgroup v2 路径）
  与生产 Linux 原生 daemon 不完全相同；按设计 F7 要求如实跳过，不假装验证过
  ```
- **未验证的具体内容**（不是「跑不了」，而是这些点在本机结论不可外推）：
  1. 宿主 loopback → 容器的端口发布行为（OrbStack 有独立转发层，与 Linux `iptables` DNAT 不同）；
  2. 容器内按容器名解析（Linux 原生 daemon 的 embedded DNS 走 `127.0.0.11`，网桥/防火墙差异会影响）；
  3. cgroup v2 路径与 `cpu.stat` / `memory.peak` 的可读性（资源指标来源）；
  4. 设计 B3-E1b 记录的方向性风险：`host.docker.internal` 在 Linux 原生 daemon 上落到网关地址并得到 `Connection refused`（同一份配置按宿主 OS 分叉行为）。
- **后续如何补**：在 CI 的 Linux runner（或任何 Linux 机器）上执行
  ```
  RSI_REAL_DOCKER=1 CGO_ENABLED=0 go test ./internal/benchmark/ -run TestRealServeOnLinuxHost -v -timeout 30m
  ```
  该用例会跑与 docker×docker 相同的端到端链路。**在此之前，任何关于「Linux 上也成立」的表述都不应写进验收结论。**

---

## 5. 已知偏差 / 待决（不美化）

### a) 每窗口 ≈19 样本 vs 设计「数百~数千」——**需产品决策，未定**

**实测数据**（载体 `examples/js-demo`，`--mode=serve`，`--cpus=1`，`size=100000`、`rounds=5`，顺序 10 次 `GET /`）：

```
mean=0.266s  min=0.212s  p90=0.315s  max=0.379s
⇒ 顺序（并发 1）吞吐 3.76 req/s
⇒ 并发 2（js-serve-demo 实际配置）真机端到端 2.4 req/s
⇒ 默认 8s 窗口（defaultServeWindowSeconds=8）≈ 19 个请求
⇒ 真机用例用 2s 窗口 ≈ 5 个请求
```

（并发 2 低于顺序 3.76：Node 的计算是单线程，2 并发在 1 核上串行化并多付调度开销，自洽。）

**冲击的是什么**：设计两处把「8s ⇒ 每窗口**数百~数千**请求 ⇒ 单窗口 p99 已稳定」当作 `latency_p99_ms = N 个窗口 p99 的均值` 这个口径的**前提条件**：

- line 298：「8s 足以让 p99 稳定（每窗口 ≥ 数百请求量级）」
- line 373：「每窗口 8s、量级数百~数千请求，单窗口 p99 已稳定」

实测 ≈19 样本时：
- **p99 实质等于最大值**（19 个样本的 99 分位就是第 19 个），不是分位数估计；
- **`error_rate` 分辨率只有 1/19 ≈ 5.3%**，比常见的错误率阈值还粗。

而 `js-serve-demo` 是产品里**唯一**的 serve 载体 ⇒ 这是产品级偏差，不是测试环境特例。

**可选修法与各自代价**（未选，待决策）：

| 方案 | 效果 | 代价 / 风险 |
|---|---|---|
| ① `size` 100000 → 20000 | 单请求 ~50ms ⇒ 并发 2 约 20 req/s ⇒ 8s ≈ 160 样本（近「数百」下限） | 单请求变短，**测的是更轻的负载**；`rounds=5` 不变则总计算量降 5 倍，可能测不出真实瓶颈 |
| ② 默认窗口 8s → 30s | 样本量线性 ×3.75 ⇒ 8s≈19 → 30s≈72；仍不到「数百」 | 单候选 3 窗口 ×30s + 预热 ≈ 100s（设计原话要求「单候选不超过半分钟」被打破）；需同时改 `RSI_SERVE_WINDOW` 文档与超时预算 |
| ③ 改口径：`latency_p99_ms` 用**全窗口合并 p99** | 不依赖单窗口样本量，样本量 = 19×Rounds | 需客户端输出**直方图**并由平台合并；设计 Part E 明确列为「不做」；改动面最大 |
| ④ 承认现状，把口径与精度如实写进设计 | 零代码改动 | 必须承认 `latency_p99_ms` 在 19 样本下等价于 max，`error_rate` 精度 5.3%；跨候选比较的噪声会变大 |

**建议**：①+④ 组合（先降到 20000 拿回一个量级，同时如实标注精度）；③ 不建议在 T05 处理。**此项需 PM / 架构师定级，本报告不下结论。**

### b) 探针改走 loopback 后，「任务网络配置错」不再在前检阶段暴露

- **现象**：修前，任务网络配错（例如客户端容器未入网）时，前检用容器名会失败，错误直接指向「无法按容器名到达」；修后前检走 loopback 会**通过**，直到窗口全部失败才暴露。
- **真机实例**：`TestRealServeClientUnreachableAbortsSampling` 里任务网络确实是坏的，前检仍通过，最终错误变成 `连续 3 个采样窗口失败… 4654 个请求全部失败（error_rate=1）`。
- **影响评估**：结果**不会错**（全失败窗口判失败 → 不产出可比指标 → 不进 Pareto），只是**诊断性下降**（排障者要多走一步才能定位到网络）。
- **建议（未做，不属本次遗留 4 项）**：加一个显式的「客户端路径预检」——在客户端容器里（`docker exec` 或短命探针容器）探一次 `target`，把 C10 级配置错误在前检阶段暴露。

### c) `exit=137` 一律报「容器被 OOM kill」

- `container.go:1113`：`oom := (st != nil && st.OOMKilled) || (st != nil && !st.Running && st.ExitCode == 137)`。
- 后果：`docker kill`（SIGKILL）同样给出 exit=137，被读成 OOM。真机实际文案：`容器已退出（exit=137）：容器被 OOM kill：请为该 runtime 环境设置更大的 mem_limit_mb`——但那是测试用 `docker kill` 造成的，**与内存无关**。
- 属**既有问题**（非 T05 引入）。建议：仅当 `.State.OOMKilled == true` 才说 OOM，否则报「被 SIGKILL 终止」。

### d) `Requests == 0` 的窗口仍被算作有效窗口

- `windowFailureReason` 的 `errors>=requests` 规则在 `requests==0` 时不触发 ⇒ 零请求窗口被判成功、`valid++`，`throughput=0` / `error_rate=0` 进聚合（`error_rate=0` 看起来还「完美」）。
- `serve_probe_target_test.go:134` 的注释称「由上层『无请求』判据处理」——**该上层判据不存在**（`internal/benchmark/` 内无任何 `requests==0` 检查）。
- 可达性：需要 loadgen 输出「0 请求且无错误」（如时长过短的窗口）。概率低，但语义上应拦住。

### e) `internal/adapter/remote` 的 e2e 在满负载并行时 flaky

- 现象：`TestManagerRegisterE2E` / `TestManagerReloadPersisted` / `TestManagerReloadPersistedDegradedToError` 报 `健康检查失败: healthz 超时（5s）`。
- 证据链：首次全量回归仅此包 3 例失败（其余 42 包 ok）→ 单独重跑该包 `ok 5.857s` → 二次完整全量回归 `ok .../adapter/remote 12.359s` 且零 FAIL。
- 判定：**负载敏感 flaky**（几十包并行 + 容器压测同时跑时 5s 不够），**与 T05 改动无关**（T05 只动 `serve_benchmark.go` / `programs.go` / `programs_test.go`，remote 包不依赖）。
- 建议：提高该 e2e 的 healthz 超时或加退避重试（非本次引入）。

### f) `ErrInsufficientWindows` 不是死代码，但「窗口全部失败」一类故障永远走不到它

- **可达**：失败**不连续**时——如 F/S/F → `valid=1`、F/S/S → `valid=2`——会跑满 Rounds 后落到「有效窗口不足」判断。单测 `TestRunServeReturnsSentinelWhenWindowsAreInsufficient` 正是此形态（断言 `errors.Is(err, ErrInsufficientWindows)` 成立且 `Windows == spec.Rounds`），**QA 与 team-lead 各自实测 `--- PASS`（2.16s）**。
- **不可达**：窗口**全部**失败（客户端彻底不可达 / serve 全崩）。因 `serveMaxConsecutiveWindowFailures(3) <= minServeRounds(3)`，第 3 个窗口先撞「连续失败中止」。**Rounds 调大也没用**（consec 在前 3 窗就触顶）。
- **生产影响：无功能影响。** 两个消费方的处置对两种错误码一致（QA 已逐行核实）：
  - **候选路径** `internal/optimizer/engine.go:196-209`：`outcome.Err != nil` → `skipReason="serve 评测无法执行（跳过该候选，不是任务失败）"`；`outcome.InsufficientErr != nil` → `skipReason="serve 采样数据不可比（跳过该候选，不是任务失败…）"`。**两条都跳过候选、任务继续**，只差文案。
  - **基线路径** `internal/optimizer/engine.go:505-516`：`outcome.Err != nil` → `return nil, notes, outcome.Err`；`outcome.InsufficientErr != nil` → `return nil, notes, fmt.Errorf("serve 基线采样没有产出足够的有效窗口…")`。**两条都升级为任务失败**（没有可信基线无法判退化）。
  - 故 `agent` 包也没必要引用它（`grep` 确认 agent 无实现引用，只有测试夹具）。
- **唯一差别：错误码与文案的可 grep 性。** 全失败时用户看到的是「连续 3 个采样窗口失败：窗口内 N 个请求全部失败（error_rate=1）」，而不是 `ErrInsufficientWindows`。按设计 B6 去检索「有效窗口不足」的现场会找不到对应条目——**这是归因/文案层面的差异，不是行为差异**。
- **⇒ 记为已知限制，不是缺陷。** 分流语义本身正确（`TestRunServeAbortsWhenWindowsKeepFailing` 明确断言二者不能被同一哨兵覆盖），设计 B6 那一行的措辞与实际分流略有错位，属文档级对齐事项。
- **对未来的提示**：若把 `serveMaxConsecutiveWindowFailures` 调到 **大于** `minServeRounds`，全失败才会真正走到该哨兵——届时它的**真机**路径将首次被激活，而目前它只有单测覆盖，值得在那次改动时补一条真机用例。
- **断言写法建议**：覆盖「整体不可达」时不要断言具体哨兵，应断言「**不产出可比指标** + `Windows <= serveMaxConsecutiveWindowFailures`」。工程师本轮修后的 `TestRealServeClientUnreachableAbortsSampling` 正是这个形态，**已对齐**。

---

## 6. 遗留项（4 项，本轮已全部收口）

### L-1 矩阵路径漏每窗口健康检查 —— ✅ **已收口**

| 阶段 | 内容 |
|---|---|
| **收口前** | `serveCaseRunner.RunCase` 只有「连续 N 窗口失败」判据，**没有**健康检查。设计 B6 要求「连续失败**或 serve 不健康** → 中止本候选」，矩阵路径只实现了前者；矩阵模式下 serve 崩了拿不到「serve 不健康」信号，错误表现为「连续 3 个用例窗口失败」，与单路径诊断分叉。 |
| **收口后** | `RunCase` 窗口循环内新增健康检查（`serve_benchmark.go:1097`，与单路径 `:578` 同一入口 `serveHealthProbe`）。额外做了**降级提示留痕**（`appendDegraded`），理由是 `RunMatrix` 汇总错误会丢掉具体原因——这一点比原建议更完整。 |
| **成本** | `docker inspect` 实测 ~34ms/次（占 8s 窗口 0.4%），可忽略。 |
| **证据** | 专属守卫 `TestRunServeMatrixAbortsWhenServeBecomesUnhealthyMidCase`（`serve_probe_target_test.go:231`）。**只禁矩阵路径那一处**注入后：`--- FAIL … 矩阵采样中 serve 不健康时必须返回 error，实际成功（windows=6）`。 |

### L-2 P0-2 修法 a 缺非 docker 守卫 —— ✅ **已收口**

| 阶段 | 内容 |
|---|---|
| **收口前** | 移除每窗口健康检查后 `go test ./internal/benchmark/` **仍全绿**（§2.7-b：`ok … 37.073s`）⇒ CI 的常规 `go test` 抓不到该回归，只有 `RSI_REAL_DOCKER=1` 真机用例能抓。 |
| **收口后** | 引入可替换测试缝 `var serveHealthProbe = serveHealthStatus`（与既有 `serveResourceSampler` 同一手法），并新增守卫用例 `TestRunServeAbortsWhenServeBecomesUnhealthyMidSampling`（`serve_probe_target_test.go:193`）：假句柄 + stub 第 2 次调用起返回 UNHEALTHY，断言 `RunServe` 返回 error 且 `Windows < Rounds`。 |
| **证据** | 正向：该用例 `--- PASS`（QA 3.06s / 定稿前复跑 4.05s 轮次）。<br>反向（**只禁单路径**那一处注入）：`--- FAIL: TestRunServeAbortsWhenServeBecomesUnhealthyMidSampling (4.05s) … serve 在采样中途不健康时必须返回 error，实际成功（windows=3）`。<br>⇒ L-1 与 L-2 **各有专属守卫**（分两次注入分别红），不是一处兜住两处。 |

### L-3 C10-3 静态断言的 R1/R3 过严、R6 冗余 —— ✅ **已收口**

| 阶段 | 内容 |
|---|---|
| **收口前** | R1 对采样层禁**任何** `make(chan`（§2.7-d2a 复现误红）；R3 用 `strings.Index` 比较 `defer s.stop(` 与 `s.Adapter.Stop(` 的**文本位置**，测的是「函数定义在文件中的顺序」（§2.7-d2b 复现误红）；R6 第一个子句被第二个完全包含（死代码）。 |
| **收口后** | R1 **只覆盖编排层**；采样层改用新增的 **R7「零清理调用」正向断言**（`StopServe(` / `.Stop(` / `cleanupContainer` / `RemoveContainer` 一律为零）；R3 **删除顺序子句**、只保留「恰 1 次」；R6 删除被包含的 `"done:      make(chan struct{})"` 子句。源码注释明确记载「R1 刻意不覆盖采样层：采样层禁用 channel 是**误判**（T05 复核用注入证明过）」。 |
| **证据** | d2a（合法并发闸门 `newServeWindowSemaphore`）→ `ok …/internal/adapter 0.204s`（**绿，误报消失**）；d2b（`stop()` 上移，`go build` 通过、语义零变化）→ `ok …/internal/adapter 0.494s`（**绿，误报消失**）；真违规（`stopTwice` 多一处 `s.Adapter.Stop(`）→ `R3 违规：s.Adapter.Stop( 出现 2 次`（**仍红，效力保留**）；C10-3 的 7 条自检子用例全 PASS。 |

### L-4 三处文案与实测不符 —— ✅ **已收口**

| # | 位置 | 收口前 | 收口后 |
|---|---|---|---|
| 1 | `controlplane/programs.go`、`programs_test.go` | 「实测单请求约 190ms，单窗口可采到**数百样本**」（与实测 ≈19 不符） | `programs.go`：「1e6×5 时单请求长 5 倍以上，窗口内样本更少，**p99 基本没有统计意义**」；`programs_test.go`：「1 核容器实测单请求**均值约 0.27s**」（采用 QA 实测 `mean=0.266s`） |
| 2 | `benchmark/serve_probe_target_test.go` 的 `Requests==0` 注释 | 声称由「上层『无请求』判据处理」（该判据不存在，§5-d） | 改为「**已知残余漏洞：当前不算失败**」，并注明「T05 验收报告已列为已知问题，本轮不修」——**保留行为不改、把决策留给产品侧**，处理正确 |
| 3 | `benchmark/serve_benchmark_real_test.go` → `TestRealServeClientUnreachableAbortsSampling` | 名与日志称「返回 `ErrInsufficientWindows`」，实际走「连续失败中止」 | 改名 `…AbortsSampling`；断言改 `Windows > serveMaxConsecutiveWindowFailures`，注释写明「别改回 `< realServeRounds`」；日志改「…（跳过候选，**非 ErrInsufficientWindows 分支**）」 |

> 另：§5-c 的 `exit=137` 误报 OOM 属**既有问题**（非本轮引入），**不在 L-4 范围内**，仍留在 §5-c 作为已知偏差。

### 6.5 收口确认（L-1 ~ L-4 逐项证据）

**收口后代码基线**：`internal/benchmark/serve_benchmark.go` md5 `e653eab37980881a43970ff7327089bc`；两处 P0 修复仍在（`probeTarget` 赋值 `:422`、`errors>=requests` 判据 `:636`），两处健康检查并存（单路径 `:578` / 矩阵路径 `:1097`）。

#### X.1 真机 6 条最终结果（定稿前复跑）

```
--- PASS: TestRealServeNetworkMatrixDockerToDocker (22.69s)
--- PASS: TestRealServeNetworkMatrixDockerToLocal (15.11s)
--- PASS: TestRealServeNetworkMatrixLocalToDockerIsRejected (0.32s)
--- PASS: TestRealServeAbortsWhenServeDiesDuringSampling (6.49s)
--- PASS: TestRealServeClientUnreachableAbortsSampling (11.80s)
--- SKIP: TestRealServeOnLinuxHost (0.00s)
ok  rsi-platform/internal/benchmark  58.962s
```

#### X.2 破坏性验证总表（收口后）

| # | 注入内容 | 期望 | 实测 | 结论 |
|---|---|---|---|---|
| a | 探针地址改回 `target` | 单测 + 真机双红 | QA 复核轮已双红（含 502 原文，§2.7-a）；本轮收口未触及 `probeTarget` 逻辑（`:422` 仍在） | 守卫有效 |
| b-1 | **只禁单路径**健康检查（`sampleServeWindows`） | 非 docker 也红 | `--- FAIL: TestRunServeAbortsWhenServeBecomesUnhealthyMidSampling … 实际成功（windows=3）` | **L-2 收口成立**（此前的缺口已补上） |
| b-2 | **只禁矩阵路径**健康检查（`RunCase`） | 非 docker 也红 | `--- FAIL: TestRunServeMatrixAbortsWhenServeBecomesUnhealthyMidCase … 实际成功（windows=6）` | **L-1 收口成立**，且与 b-1 互不兜底 |
| c | 去掉 `errors>=requests` 判据 | 单测 + 真机双红 | QA 复核轮已双红（真机 `err=<nil>` + `Windows:3` + `Passed:true`，§2.7-c）；该判据本轮未改（`:636` 仍在） | 守卫有效 |
| d1 | 注入真实 ctx watcher（编排层） | 红 | QA 复核轮：`R1 违规：出现 ctx.Done() 1 次` | 效力保留（R1 范围收窄后仍覆盖编排层） |
| d2a | 注入合法并发闸门 `make(chan struct{}, n)` | **绿** | `ok …/internal/adapter 0.204s` | 误报已消失 |
| d2b | `stop()` 整体上移到 `Evaluate()` 之前 | **绿** | `ok …/internal/adapter 0.494s`（`go build` 通过、语义零变化） | 误报已消失 |

> b-1 / b-2 / d2a / d2b 四组均为**分两次（或独立）注入**，且注入后已还原（`md5 e653eab37980881a43970ff7327089bc`）。a / c / d1 的复核轮结论所依赖的代码路径在本轮收口中未被改动（行号已核）。

#### X.3 收口后 T05 状态是否改变

**未改为 ACCEPTED，终态为「部分完成（Linux 待 CI + 样本量待决策）」。** 理由：
- L-1 ~ L-4 全部关闭后，原先的第三条阻塞理由消失，只剩两条；
- **Linux 实机（F7）未验证** ← 不因收口消失（§4.2）；
- **每窗口 ≈19 样本**冲击 `latency_p99_ms` 统计前提 ← 不因收口消失，需产品决策（§5-a / §0.1）。

#### X.4 工程师在收口过程中的一处值得记录的取舍

`programs_test.go` 的文案从「实测单请求约 190ms / 单窗口可采到数百样本」改为「1 核容器实测单请求**均值约 0.27s**」——采用的正是复核轮实测的 `mean=0.266s`，并按实测**下调了对样本量的断言式表述**（改为「p99 基本没有统计意义」）。这是「按实测值改注释」而非「放宽断言让测试变绿」，方向上与「迁就测试」相反，值得记录。

#### X.5 收口未覆盖、仍留在 §5 的项

| 项 | 为何不收口 |
|---|---|
| §5-a 每窗口 ≈19 样本 | 修法涉及产品决策（改 size / 改窗口 / 改 p99 口径），不该由 T05 单方面决定 |
| §5-b 探针改 loopback 后丢失「网络配置错」的前检诊断 | 需新增「客户端路径预检」能力，属新功能而非缺陷修复 |
| §5-c `exit=137` 一律报 OOM | 既有问题（非本轮引入），改判定式会影响其它调用方 |
| §5-d `Requests==0` 窗口算有效 | 已按「保留行为 + 记账」处理（L-4-2），等产品侧决定是否判失败 |
| §5-e remote 包 e2e flaky | 环境/超时配置问题，非本次改动引入 |
| §5-f 全失败不产生 `ErrInsufficientWindows` | 分流语义本身正确，偏差在设计表述；建议改文档而非改代码 |

---

#### X.6 定稿复核的运行条件（可复现性）

- **独占机器**：定稿轮的 6 条真机用例与 43 包全量回归**先后执行、不并发**。原因见 §9-10：本仓有两类残留断言（按名字精确匹配 vs 全局前缀扫描），并发时后者会因看到对方在飞的容器而假红。
- **两轮独立执行**：真机链路共跑两轮（QA 复核轮 + 定稿前复跑轮），结论一致（§0.4）。
- **破坏性验证的注入点独立**：b-1（单路径）与 b-2（矩阵路径）分两次注入，确认 L-1 与 L-2 各有专属守卫；每次注入后均还原并校验 md5（`e653eab37980881a43970ff7327089bc`）。
- **不做 git add / commit / push**：QA 只产出本报告，工作区改动留给提交者统一处理。

---

## 7. 更早期遗留（继承自 PR #19 / #20，非本轮引入）

### 7-1 serve 模式下源码优化仍走 once 口径 —— 已核验，**属实**

- **调用链**：`agent.runSourceOptimization`（`internal/agent/agent.go:688`）→ `r.runExperiment`（`:430`）→ **`r.bench.RunBenchmark`**（once 引擎）。
- 全程**不经过** `optimizer.ServeEvaluator`，也**不读** `benchmark.ResolveEvalMode`。
- **后果**：serve 模式的优化任务里，L3 源码候选的指标（once 口径）与 serve 基线（`latency_p99_ms` / `cpu_seconds`）**不同口径、不可比**；`optimizer.Evaluate(res, baseline, goal)` 的回归判定会在两套指标名之间对不上而失效。
- 触发条件：adapter 支持 `SourceOptimizationAdapter` 且 `optimizer_source` 已配置模型（`runSourceOptimization` 的前置判断）。

### 7-2 `target-cpu` / `target-feature` / `RuntimeIdentifier` 宜改 enum —— **设计层建议，本报告不认定为缺陷**

- 现状：这三项以自由字符串进入 `ContextConfig`，拼进构建命令后，拼错只会表现为「构建失败」或「构建成功但行为静默不同」；平台在配置期无法拒绝非法值。
- 建议：在 adapter manifest 里声明可调维度的取值域，由平台在配置期校验。
- **说明**：这属设计取向问题，我无法把它验证成一个「不满足设计条目」的缺陷，故列为建议而非遗留缺陷，由架构师决定是否立项。

### 7-3 F-补5「loadgen 缺失」第 5 种 reason 未实现 —— 已核验，**属实**

- **设计原文**（`serve-eval-design.md:1281`）：「若 Adapter 也未提供命令，则该程序 serve 模式不可用（`ResolveEvalMode` 返回第 5 种 reason：`压测客户端不可用（loadgen 缺失且 Adapter 未提供命令）`），emit 事件说明降级原因」。
- **实际**：`internal/benchmark/mode.go` 只有 5 个 reason 常量 —— `ReasonNoLoadDriver` / `ReasonNoServeEndpoint` / `ReasonRuntimeNotDocker` / `ReasonWorkerDispatchEnabled` / `ReasonNoRuntimeEnv`，**没有**「loadgen 缺失」这一种。
- **后果**：loadgen 缺失时静默退回 once，reason 指向其它原因，用户看不到「压测器缺失」这个真实原因，与设计要求的「emit 事件说明降级原因」不符。

---

## 8. 回归

### 8.1 8 适配器 once 零回归

`js-serve-demo` 是**新增** program ID；`js-demo` 的 `Environments` 保持 `nil`（仍判 once），这是设计 F2 的硬要求（4 个 demo 验证脚本与多条验收断言都以 js-demo 的 once 行为为基准）。

```
CGO_ENABLED=0 go test ./internal/adapter/{go,js,py,php,rust,cpp,java,csharp}adapter/ -count=1 -timeout 900s
ok  rsi-platform/internal/adapter/goadapter      10.345s
ok  rsi-platform/internal/adapter/jsadapter       9.841s
ok  rsi-platform/internal/adapter/pyadapter       2.229s
ok  rsi-platform/internal/adapter/phpadapter      9.428s
ok  rsi-platform/internal/adapter/rustadapter    11.032s
ok  rsi-platform/internal/adapter/cppadapter     19.534s
ok  rsi-platform/internal/adapter/javaadapter     4.190s
ok  rsi-platform/internal/adapter/csharpadapter  11.495s
```

另：`internal/controlplane/programs_test.go` 新增用例对 `js-demo` 做「配置逐字段未变」断言（`Environments==nil`、`ContextConfig` 关键键未漂移），确保「加新程序」不会顺手改坏老程序（`TestJSServeDemoProgramDeclared` 及其配套）。

### 8.2 全量回归

```
CGO_ENABLED=0 go test $(go list ./internal/... ./cmd/... | grep -v '/adapter/pulsar$') \
    -count=1 -timeout 1800s
```

- 范围：**43 个包**（44 减去 `internal/adapter/pulsar`；pulsar 排除为本机常驻容器环境问题，历史已记录）。43 = 39 个有测试的包 + 4 个 `no test files`。
- **复核轮（收口前）**：第 1 轮仅 `internal/adapter/remote` 3 例失败（`healthz 超时（5s）`），其余 42 包全绿；第 2 轮完整重跑 **43/43 ok、零 FAIL**；单独重跑该包 `ok 5.857s`。
- **定稿轮（收口后，即提交 PR 的树）**：`39 ok + 4 no test files + 0 FAIL`，覆盖 43/43 包，零失败。另有一次环境性假失败已归因（残留容器，见 §9-9）。
- 判定：负载敏感 flaky（§5-e），与本次改动无关。
- `go vet ./internal/{benchmark,adapter,optimizer,controlplane}/`：干净；`gofmt -l`（同四目录）：干净。

**常规（无 docker）门禁**：

```
CGO_ENABLED=0 go test ./internal/benchmark/ ./internal/adapter/ ./internal/optimizer/ ./internal/controlplane/ -count=1
ok  rsi-platform/internal/benchmark     37.626s
ok  rsi-platform/internal/adapter       41.289s
ok  rsi-platform/internal/optimizer      3.525s
ok  rsi-platform/internal/controlplane  26.038s
```

---

## 9. 踩坑记录（本轮真机暴露，供后来者）

按「现象 → 根因 → 判据/做法」记录。前 5 条是产品缺陷或语义陷阱，后 3 条是验证方法本身的坑。

### 9-1 宿主解析不到容器名；配了代理时 DNS 错误还会伪装成 502

- **现象**：docker×docker 时正确性前检 100% 失败，一个窗口都跑不出来。错误形如
  `upstream connect failed: failed to lookup address information: nodename nor servname provided, or not known`。
- **根因**：探针由**平台宿主进程**发起，而 `ResolveLoadTarget` 在 `client=docker` 时返回的是给**客户端容器**用的 `http://<容器名>:<cport>`；docker 内置 DNS 只对同网络容器有效。若宿主还配了 `HTTP_PROXY`，`http.DefaultTransport` 会把请求交给代理，拿回 **502** 而不是 DNS 错误。
- **判据/做法**：平台侧探针一律走 C10-1 保证的 `127.0.0.1:<HostPort>`（同一容器同一端口，§2.3）；排障时必须区分「DNS 失败」与「代理 502」，两者的原始错误完全不同但都表现成「探针失败」。Go 对 loopback 无条件绕过代理，所以走 loopback 的探针在代理环境下也安全。

### 9-2 `rsi-loadgen` 把连接被拒记成普通错误请求，产出「合法但全零」的报告

- **现象**：serve 已死，`RunServe` 仍返回 `nil` error + `Windows=3` + 一堆零值指标，最后靠后置探针才失败。
- **根因**：`rsi-loadgen` 把「连接被拒」记为一次错误请求而非协议失败，仍输出完全合法的报告（`requests=N, errors=N, error_rate=1, throughput=0`）；而失败判据只看协议层错误 ⇒ 全失败窗口被判「有效」。
- **判据/做法**：① 每窗口都查健康（不是「失败才查」）；② `requests>0 && errors>=requests` 即判窗口失败。**要记住 `error_rate` 只在部分失败时才是数据**，全失败时它是「一条错路走到底」的证据，不是指标。

### 9-3 「窗口全部失败」会先撞上连续失败上限，因此不产生 `ErrInsufficientWindows`

- **现象**：一个原本叫 `…ClientUnreachableYieldsInsufficientWindows` 的真机用例，实测错误却是 `连续 3 个采样窗口失败`——用例名与日志名不副实。
- **根因**：`serveMaxConsecutiveWindowFailures = 3` 与 `minServeRounds = 3` 相等。全失败时 consec 逐窗 1→2→3，第 3 窗触发「连续失败中止」，走不到「跑满 Rounds 但 `valid<3`」的判断。
- **但不要写成「该错误码不可达」**（这是本轮复核纠正过的一个错误结论）：`Rounds=3` 下它**可达**——只要失败不连续，例如 2 成功 + 1 失败（`valid=2`），或 fail/ok/fail（`valid=1`），都会跑满 3 窗后落到该判断。反例测试 `TestRunServeReturnsSentinelWhenWindowsAreInsufficient`（断言 `errors.Is` 成立且 `Windows==3`）实测 PASS。
- **判据/做法**：断言「整体不可达」这一类故障时，不要断言具体哨兵（它会走进连续失败中止），而应断言「**不产出可比指标** + `Windows <= serveMaxConsecutiveWindowFailures`」。本轮真机用例已按此修正（`Windows > serveMaxConsecutiveWindowFailures` 才失败，注释写明「别改回 `< realServeRounds`」）。该偏差的完整分析见 **§5-f**。

### 9-4 `docker kill` 与 OOM 的退出码都是 137

见 §5-c。排障时不要只信 `ServeFailureHint` 的「OOM kill」这一句。

### 9-5 `go test ./internal/...` 并行跑多个包时，共用同一载体程序会让「全机扫残留」假红

- **现象**：`internal/benchmark` / `internal/adapter` / `internal/optimizer` 三处真机用例共用载体程序 `js-serve-demo`，并行执行时互相看得见对方的容器。
- **根因**：若按「全机扫 `rsi-serve-*`」判残留，会把**别人正在跑的容器**算成自己的残留 ⇒ 假红。下一个人遇到假红就会把断言注释掉，守卫随之失效。
- **做法**：残留检查一律按**本用例自己的**容器名 / `taskID` 派生的网络名**精确匹配**（`assertContainerGone` / `assertNoServeResidue`）；用例开始前用同名检查，防止复用「上一次失败留下的容器」造成**假绿**。

### 9-6 镜像拉取失败是常态（内网/代理）

- **现象**：`docker run node:20-alpine` → `failed to resolve reference "docker.io/library/node:20-alpine": EOF`。
- **做法**：真机用例与 `js-serve-demo` 的镜像一律用**本机已存在的引用**（`docker.1ms.run/library/node:20-alpine`），并在用例里 `docker image inspect` 预检；缺失即 SKIP 并写明「先执行 `make build-loadgen` / 先准备镜像」，**绝不静默 PASS**。

### 9-7 「请求成功」不足以证明「打到了同一个实例」

- **现象**：代理、端口转发、DNAT 都能让一次请求成功返回，光看「200」无法区分打的是谁。
- **做法**：用三条正交证据一起证：**响应体逐字节相同** + **只有一个容器在跑** + **代码里 `PublishPort == Endpoint.ContainerPort`**（§2.3）。同类判断（如「复用 vs 重启」）也必须用两条正交判据（`Start==1` **且** `Windows==cases×Rounds`），单条判据都能被假绿绕过。

### 9-8 破坏性验证必须逐字节回滚

- **做法**：注入前 `cp` 备份 + 记录 `md5`；跑完覆盖回并再次 `md5` 比对。否则「我改回来过」只是口头承诺，会污染最终 `git status` 与后续人的判断。本轮 4 组注入的 md5 记录见 §2.7，收口后 3 组重跑的 md5 见 §6.5。

### 9-9 并发跑测试时 `TestDockerExecutorRealTimeout` 会假红（测试判据脆弱，非真泄漏）

- **现象**：全量回归时该用例报 `存在残留的 rsi-exec 容器: rsi-exec-xxx`，单跑即绿。
- **根因**：测试用 `docker ps -a --filter name=rsi-exec-`（`dockerExecNamePrefix = "rsi-exec-"`）**全局扫描**判残留，不区分归属（`executor_docker_test.go:611-616`）。而 `go test ./internal/...` 是跨包并行的——别的包正在用 `DockerExecutor` 时，那些在飞容器（常见 `Status=Created` 的瞬间）会被当成「残留」。
- **不是**：清理逻辑漏了超时路径。已核实 `executor_docker.go` 的超时分支**先清理再返回**：
  ```go
  if cctx.Err() == context.DeadlineExceeded {
      cleanupContainer(name)
      res.TimedOut = true
      return res, fmt.Errorf("命令执行超时（%s）: …")
  }
  ```
  （父 context 取消的另一个分支同样先 `cleanupContainer`。）
- **复现**：3 个进程同时跑该用例，**同一个容器名**会同时出现在两个进程的失败信息里（互相把对方在飞的容器当残留）；三个进程都结束后 `docker ps -a --filter name=rsi-exec` 为空 ⇒ **没有真泄漏**。期间出现的容器带 `rsi.owner=…/5089`、task 名 `t05-unreach-*` / `t05-crash-*`，说明当时确实有另一个进程在跑同一套真机用例。
- **做法**：
  1. 判定「回归还是环境」前，先「清理后单独重跑」，不要直接归因于自己的改动；
  2. **真机用例与全量 `go test ./internal/...` 不要并发跑**（并发时不同用例会互相看到对方的容器，见下方运行约束）；
  3. 根本修法（**未做，记为待办**）：给容器加 run 级标签（如 `rsi.run=<pid>`），测试只扫自己那次 run；或把判据改成「测试前后的容器集合差」而不是「全局非空」。

### 9-10 运行约束：真机用例必须独占机器

- **约束**：`RSI_REAL_DOCKER=1` 的真机用例与全量 `go test ./internal/...` **不得并发**；同时跑两个真机测试进程也会互相干扰「容器/网络残留」类断言。
- **原因**：本仓残留断言分两种——按自己名字精确匹配的（`assertNoServeResidue` / `assertContainerGone`，并发安全），和全局扫描的（`TestDockerExecutorRealTimeout` 的 `rsi-exec-` 前缀扫描，**并发不安全**）。前者并发跑正常，后者会假红。同类「全机扫残留」的踩坑见 §9-5（serve 载体三包共用同一程序时）。
- **做法**：复核/验收时独占机器；若必须并行（如 CI 矩阵），需先按 9-9 第 3 条给容器加 run 级标签。

---

## 10. 数据来源自查（每个关键数据点 → 出处）

| 数据点 | 出处（可直接复现） |
|---|---|
| `host_port=32894`、`mode=docker-network`、`url=http://rsi-serve-js-serve-demo-3231756e:8080` | `RSI_REAL_DOCKER=1 go test ./internal/benchmark/ -run TestRealServeNetworkMatrixDockerToDocker -v` 日志 |
| dd 指标 `p99=961.89ms / cpu=2.099s / throughput=2.4/s / 窗口=3` | 同上（`assertServeMetrics` 的 `t.Logf`） |
| `host_port=32895`、`mode=local-loopback` | `-run TestRealServeNetworkMatrixDockerToLocal -v` |
| dl 指标 `p99=926.94ms / cpu=2.282s / throughput=2.4/s` | 同上 |
| `NO_PROXY` 置空后仍 PASS（`host_port=32904 / p99=924.14ms / cpu=2.279s / throughput=2.5/s`） | `NO_PROXY="" no_proxy="" RSI_REAL_DOCKER=1 go test ... -run TestRealServeNetworkMatrixDockerToLocal -v` |
| local×docker 拒绝原文 + `0.81s` + 0 窗口 | `-run TestRealServeNetworkMatrixLocalToDockerIsRejected -v` |
| 同网络 200 / 默认 bridge `bad address` | `-run TestRealDockerServeContainerJoinsEvalNetwork -v`（`internal/adapter` 包） |
| 启动失败错误原文 | `-run TestRealDockerServeStartFailureLeavesNoResidue -v` |
| 就绪超时 `8.831s` + `EOF` + 日志仍刷 running | `-run TestRealDockerServeReadyTimeoutLeavesNoResidue -v` |
| 崩溃 `windows=1` + 中止原文 | `-run TestRealServeAbortsWhenServeDiesDuringSampling -v` |
| 客户端不可达 `4654 个请求全部失败` + serve HEALTHY | `-run TestRealServeClientUnreachableAbortsSampling -v` |
| kill 后 `CheckServeHealth=UNHEALTHY`（exit=137）+ Stop 幂等 | `-run TestRealDockerServeCrashMidRunLeavesNoResidue -v` |
| C10-4 两独立网络名 `rsi-eval-t05net-a-179` / `-b-179` | `-run TestRealDockerEvalNetworkIsTaskScopedAndRecyclable -v` |
| 矩阵 `Start=1 / Windows=6 / 指标 12 个 / Values 长度=1` | `RSI_REAL_DOCKER=1 go test ./internal/optimizer/ -run TestRealServeMatrixReusesOneHandle -v` |
| 压测器产物 `rsi-loadgen-linux_arm64` + sha256 前 12 位 `84261dcedf28` | 真机用例 `requireRealServeDocker` 的 `t.Logf` |
| 四路可达性对照（`Could not resolve host` / `502` / `200 hello-from-container` ×2） | QA 自建对照容器（静态 Go HTTP server，`--network <自定义网络> -p 127.0.0.1::8080`）+ `curl --noproxy '*'` / `curl`（走代理）/ 同网络 `docker run … wget` |
| `docker inspect` ≈34ms/次 | `time (for i in $(seq 1 10); do docker inspect -f '{{.State.Running}}' <容器>; done)` → 0.342s |
| 单请求 `mean=0.266s / min=0.212s / p90=0.315s / max=0.379s / 顺序 3.76 req/s` | QA 实测：`docker run --cpus=1 … node index.js --mode=serve`，顺序 10 次 `curl -w '%{time_total}'` |
| 8s 窗口 ≈19 样本 | `defaultServeWindowSeconds=8`（`serve_benchmark.go:54`）× 实测 2.4 req/s |
| 破坏性 a/b/c 的 md5 与红/绿结果 | §2.7 表格；每组可用「备份 → 注入 → 跑 → 覆盖回 → md5」复现 |
| 43 包全量回归（复核轮 2 次 + 定稿轮 1 次）+ remote 单独 `ok 5.857s` | §8.2 命令 |
| 8 适配器各自耗时 | §8.1 命令 |
| 「全失败」不产生 `ErrInsufficientWindows`（§5-f） | `serveMaxConsecutiveWindowFailures=3`、`minServeRounds=3`（`serve_benchmark.go:58/90`）+ 真机错误原文「连续 3 个采样窗口失败」 |
| 该哨兵在 Rounds=3 下**可达**（反例） | `go test ./internal/benchmark/ -run TestRunServeReturnsSentinelWhenWindowsAreInsufficient -v` → `--- PASS`（QA 与 team-lead 各自实测） |
| 全失败 → 连续失败中止的处置点 | 直接读源码：`optimizer/serve_evaluator.go:127`（唯一分流）+ `optimizer/engine.go:171`（两类均跳过候选） |
| 收口后两处健康检查并存 | `serve_benchmark.go:578`（单路径）/ `:1097`（矩阵路径 `RunCase`） |
| 收口后 md5 基线 | `md5 -q internal/benchmark/serve_benchmark.go` → `e653eab37980881a43970ff7327089bc` |
| b-1 只禁单路径 → 红 | `go test ./internal/benchmark/ -run TestRunServeAbortsWhenServeBecomesUnhealthyMidSampling -v`（注入后）→ `FAIL … 实际成功（windows=3）` |
| b-2 只禁矩阵路径 → 红 | `-run TestRunServeMatrixAbortsWhenServeBecomesUnhealthyMidCase -v`（注入后）→ `FAIL … 实际成功（windows=6）` |
| d2b 误报消失 | `stop()` 上移到 `Evaluate()` 之前（`go build` 通过）→ `go test ./internal/adapter/ -run TestServeLifecycleInvariant -count=1` → `ok 0.494s` |
| 收口后真机 6 条 | `RSI_REAL_DOCKER=1 go test ./internal/benchmark/ -run TestRealServe -v` → 5 PASS + 1 SKIP，`ok 58.962s`（耗时见 §6.5 X.1） |
| `container.go:1113` 的 OOM 判定式 | 直接读源码 |
| `agent.runSourceOptimization → runExperiment → RunBenchmark` | 直接读源码（`agent.go:688 / 430 / 432`） |
| `mode.go` 只有 5 个 reason 常量 | 直接读源码（`internal/benchmark/mode.go:42-51`） |

> 自查声明：上表每一行都有对应的命令或源码位置；文中**每个测试名都已用脚本核对过在仓库中真实存在**（设计文档 Part C10 里列的 `TestServeContainerAlwaysPublishesLoopbackPort` / `TestServeContainerHostPortPositive` / `TestLoadgenArtifactMatchesClientPlatform` 是设计侧的建议命名，仓库实际实现用的是上表所列的名字，已按实际名引用）；**本报告中不存在未跑过却写成「已验证」的数据**。唯一未验证项是 Linux 实机（§4.2），已单独标注为「未验证」。

---

## 11. 交付物清单

| 文件 | 状态 |
|---|---|
| `internal/benchmark/serve_benchmark.go` | 修改（+68/-7）：`probeTarget`、每窗口健康检查、`errors>=requests` 判据 |
| `internal/controlplane/programs.go` | 修改（+85）：新增内置程序 `js-serve-demo`（runtime/client 双 docker） |
| `internal/controlplane/programs_test.go` | 修改（+329/-2）：`js-serve-demo` 配置契约 + `js-demo` 零回归 |
| `internal/adapter/eval_network_real_test.go` | 新增：失败路径收尾（启动失败 / 就绪超时 / 采样中崩溃 / C10-4） |
| `internal/adapter/serve_lifecycle_invariant_test.go` | 新增：C10-3 静态断言 + 自检 |
| `internal/benchmark/serve_benchmark_real_test.go` | 新增：网络可达三格 + 端到端 + 崩溃/不可达 + F7 占位 |
| `internal/benchmark/serve_probe_target_test.go` | 新增：P0-1 / P0-2 的无 docker 守卫 |
| `internal/optimizer/serve_matrix_reuse_real_test.go` | 新增：矩阵复用（`Start==1` 且 `Windows==6`） |
| `docs/acceptance/serve-eval-verification.md` | 新增：本报告 |

> 目录说明：设计文档 Part D 写作 `docs/accept/serve-eval-verification.md`；`docs/accept/` 目录不存在，仓库既有约定为 `docs/acceptance/`（历史验收报告均在此），本报告按仓库约定落盘。
> QA 未修改任何产品代码：§2.7 的 4 组注入均已逐字节回滚（md5 已校验），最终 `git status` 与本轮交付状态一致。
