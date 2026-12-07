# serve 长驻模式接入优化闭环并参与打分 — 设计方案

> 状态：待评审（Design Only，不含实现代码）
> 基线：`main` @ `fc999c3`（PR #17 已合并，工作区干净）
> 前置设计：`docs/design/container-serve-design.md`（Part A~F）
> 约束：`AGENTS.md` 全规则；`internal/benchmark/` 与 `internal/optimizer/` 属平台核心层，**零领域词汇**

---

## 0. 一句话结论

把「谁发压」从被测程序自己，换成**平台在 `ProgramEnvironments.Client` 里起的独立压测客户端**；把 serve 生命周期（Start/就绪/预热/多窗口采样/Stop）收进 `benchmark` 层的新 `ServeEngine`；指标仍以 `benchmark.BenchmarkResult.Metrics`（`map[string]*MetricStats`）的**同一形态**交回 `optimizer.Evaluate`，因此**打分链路一行不改**；模式由「Adapter 是否实现 `LoadDriver` + 是否有 `ServeEndpoint` + 是否配置了 docker runtime」三重条件自动判定，8 个现有适配器与 6 个 demo 的 once 自测量路径**编译期零改动、运行期零进入**。

---

# Part A 现状取证

逐条复核 team-lead 给的 6 条事实，并补充 4 条新发现。**结论：6 条基本成立，其中 2 条有一处数值/表述需要更正；另有 4 条新事实会改变设计。**

## A1. serve 能力确实已完成（✅ 成立，行数需更正）

| 事实 | 证据 |
|---|---|
| 四适配器的 Start/Stop/HealthCheck 收敛到统一启动器 | `internal/adapter/serve_target.go:95 StartServe` / `:188 StopServe` / `:262 CheckServeHealth`；调用点 `jsadapter/jsadapter.go:202,214,254`、`phpadapter/phpadapter.go:277,291,351`、`rustadapter/rustadapter.go:359,369,407`、`csharpadapter/csharpadapter.go:305,315,353` |
| 就绪门禁 | `container.go:1187 probeServeReady`（L2 HTTP `:1191-1203`，L3 日志心跳 `:1205-1212`）；`serve_target.go:172` 只在 `ContainerPort > 0` 时发布端口 |
| 三层防泄漏 | L1 ctx watcher `container.go:387-395`；L2 `StopServe` `container.go:415`（`stop -t` → `rm -f`）；L3 `ReapServe` `container.go:528` + 任务级接线 `internal/agent/serve_gc.go:49` + 进程启动接线 `cmd/rsi-web/main.go:269` + 汇合点 `internal/controlplane/runner.go:527` |
| 容器内监听必须 0.0.0.0 / 宿主只发布 127.0.0.1 | `container.go:36-47`（硬约束注释）、`container.go:187 containerListenAddr`、`container.go:767`（`-p 127.0.0.1::%d`） |
| serve 容器禁止 `--network host` / `container:` | `container.go:713-718 validateServeContainerSpec` |

**更正 1**：`internal/adapter/container.go` 实测 **1308 行**（`wc -l`），不是 1236 行。`serve_target.go` 352 行（一致）。

## A2. serve 完全不在任务流里（✅ 成立，比原描述更彻底）

`grep -rn "\.Start(\|\.Stop(\|HealthCheck(" internal cmd --include=*.go | grep -v _test.go` 的非测试命中只有三类：接口定义（`sdk.go:33`）、各适配器的方法**实现**、以及适配器内部对 `adapter.StartServe` 的委托调用。**`optimizer` 与 `agent` 两个包对 `Start/Stop/HealthCheck` 零调用**：

- `internal/optimizer/engine.go:136`（`ApplyConfiguration`）→ `:143 runCandidate` → `:55-60`（`benchRunner.Run` 或 `e.benchmark.RunBenchmark`）→ `:153`（rollback）。全程无 serve。
- `internal/agent/agent.go:331`（`ApplyConfiguration`）→ `:339 runCandidate` → `:393/:403/:411`（远端分发或进程内 `RunBenchmark`）。全程无 serve。
- `internal/benchmark/benchmark.go`（全文件 232 行）不 import 任何 serve 符号。

**比原描述更彻底的一点**：`grep -rn "\.HealthCheck(" internal cmd | grep -v _test.go` **零命中** —— `Adapter.HealthCheck` 这个接口方法在生产代码里**没有任何调用方**（11 个适配器都实现了它，`serve_target.go:262 CheckServeHealth` 也被 4 个 serve 适配器调用，但上层任务流从不问「服务还健康吗」）。探活链路本身是完整的（`Adapter.HealthCheck` → `CheckServeHealth` → `checkServeContainerHealth` `serve_target.go:286` / `probeServeReady` `container.go:1187`），**只缺一个调用它的人**——这正是接入任务流时要补的第一件事。

## A3. 打分仍是「程序自测量」（✅ 成立）

`benchmark.go:106 RunBenchmark` 的流程逐行核对：

```
:123  pre, err := a.ValidateCorrectness(actx)     ← 前置正确性（once 语义：把程序整跑一次）
:136  if workload.WarmupSeconds > 0 { a.Benchmark(actx) }   ← 预热 = 跑一次程序、丢结果
:142  for i := 0; i < e.rounds; i++ { m, _ := a.Benchmark(actx) }  ← 多轮，每轮程序自报 metrics
:150  for name, mv := range m.Metrics { metricRounds[name] = append(...) }
:157  res.Metrics[name] = computeStats(values)     ← Mean/Median/StdDev 来自「程序自报值」的跨轮聚合
:163  post, err := a.ValidateCorrectness(actx)    ← 后置正确性
```

即：**没有任何独立发压方**，`MetricValue.Value`（`result.go:16`）是被测程序自己算出来的。`latency_ms` 这类指标在 once 模式下是「程序自己跑一次负载的墙钟」，不是「客户端观测到的服务端响应延迟」。

## A4. `ClientEnvironment()` 是死代码（✅ 成立，措辞需精确）

- 定义：`context.go:51-57`。
- **非测试消费方：0 个**。`grep -rn "ClientEnvironment"` 全仓命中 5 处：定义 1 处 + `environment_test.go:124,141` 2 处 + 注释 2 处。
- **更正 2**：`ProgramEnvironments.Client` 字段本身**有一个**非测试消费方——`internal/controlplane/program_handler.go:399`（`validateEnvironments` 只做 kind/image/limit 的**字段合法性校验**，不产生任何执行行为）。另外 `environment.go:125-170` 已有 `Isolated()` / `IsolationWarning()`，**同样无生产消费方**（`grep` 只命中定义与 `environment_test.go`）。所以准确表述是：**「client 环境的 DTO、校验、隔离判定三件套都齐了，唯独没有执行者」**。

## A5. 负载矩阵聚合已有能力（✅ 成立，但发现一个更大的问题）

- `load_matrix_runner.go:76 RunMatrix`、`:187 aggregateWeightedMean`（`:197/:211` 处按 `lowerIsBetter` 取负）、`:222 aggregateWorstCase`（`:231` 取最差）、`MatrixResult.Evaluation`（`:36`）。
- **新发现（重要）**：`CaseRunner` 接口（`load_matrix_runner.go:45`）**全仓没有任何生产实现**。`grep -rn "RunCase(\|RunMatrix(\|CaseRunner"` 的非测试命中只有接口/注释本身。也就是说 **负载矩阵在生产路径上从未被真正执行过**——它有生成（`load_matrix.go:GenerateCases`）、有校验、有 handler（`load_matrix_handler_test.go`），但没有 runner。
  → 影响：Q4 的「负载矩阵 × serve」不是「把 serve 接到已有 runner 上」，而是**第一次真正给 `RunMatrix` 提供 runner**。这决定了 Part D 的任务切分（T02 必须自己实现 runner，而不是改一个）。

## A6. 优化器打分入口（✅ 成立，具体位置）

| 环节 | 证据 |
|---|---|
| 候选评价入口 | `optimizer/engine.go:143 res, err := e.runCandidate(actx)`；`:55-60` 二选一（注入 seam 或进程内） |
| 基线 | `optimizer/engine.go:112 runBaseline` → `:199-211`，`extractMeans` |
| metrics → 分数 | `optimizer/evaluator.go:81 extractMeans`：**只取 `stats.Mean`**（`out[name] = stats.Mean`） |
| 分类 | `evaluator.go:36 Evaluate`：正确性 → 硬约束 → 性能退化（`:58-67`，`:65` `cand > base*(1+0.30)`）→ 轮次 `res.Rounds < 3` 判 `PROMISING`（`:71`）→ 否则 `VALID` |
| Pareto | `engine.go:164 ParetoFront(valid, goal.Minimize)` |
| `LowerIsBetter` 在哪 | **两处，互不相干**：<br>① `adapter/manifest.go:198-199 MetricSchema.LowerIsBetter` —— 只被 `RunMatrix` 的 `lowerIsBetter map[string]bool` 使用（`load_matrix_runner.go:73`）；<br>② `optimizer.Goal.Minimize`（`goal.go:17`）—— 靠「列进 Minimize 就是越小越好」表达方向，**不查 schema**。 |

→ 推论：serve 指标进比较体系 **不需要新增方向字段**，只要（a）指标名与 `Manifest.Metrics[].Name` 一致，（b）目标程序把这些指标列进 `Minimize`/`Constraints`。

## A7（新）. 「Rounds < 3 → PROMISING」是 serve 模式的隐形硬门槛

`evaluator.go:71`。而 `PROMISING` 候选**进不了 Pareto**（`engine.go:157-163` 只挑 `ClassValid`）。→ serve 模式的采样窗口数必须 **≥ 3**，否则每个候选都被判 PROMISING、报告里全是 0 个 Pareto 成员。这是 A6 的直接结论，也是 Part B6 的设计输入。

## A8（新）. 全仓没有任何 docker 网络管理代码

`grep -rn "network create"` / `NetworkCreate` 全仓 0 命中；`internal/global/topology.go:16` 的 `"network"` 是资源维度枚举，无关。`Environment.Network`（`environment.go:68`）只被透传成 `--network <value>`（`executor_docker.go:177`，serve 分支复用同一函数 `container.go:756 dockerLimitArgs`），**从来没有代码去 create/rm 一个网络**。→ Q1 的 docker 网络方案是**净新增能力**，不是复用。

## A9（新）. 分布式 worker 拿不到 `Environments`

`internal/worker/job.go:32-48 JobSpec` 的字段里没有 `Environments` / `Environment`。`worker/executor.go:61-63` 的注释只提到 TaskID 用于 serve 容器标签。→ serve 模式评价**不能走 worker 分发**，必须强制进程内执行（Part B6）。

## A10（新）. 现成的端到端压测目标已存在

`examples/js-demo/index.js:362-374`：serve 模式下 `GET /` **每个请求都真跑一次负载**并返回确定性 `checksum`，`GET /healthz` 返回 `{"status":"ok"}`。这正是「端口通但服务是空壳」的反例判据（`container-serve-design.md:537-541`）。→ 真机验证不需要新写被测程序，但需要一个**独立的 program ID + 自己的 Minimize**（避免改动 `js-demo` 现有 once 行为），见 Part B7。

---

# Part B 方案设计

## B1. 谁发压 —— 客户端跑在哪

### 三个候选位置

| 维度 | **方案 A：`ProgramEnvironments.Client`（推荐）** | 方案 B：平台进程内（宿主 goroutine） | 方案 C：被测容器内 `docker exec` |
|---|---|---|---|
| 隔离性 | ✅ 独立容器/独立 cgroup，`Isolated()` 已有判定（`environment.go:125`） | ❌ 与平台自身抢 CPU（用户明确要求的反例） | ❌ 与 serve 同 cgroup，最差 |
| 跨平台 | ✅ 复用现有 `Executor`（local/docker 两分支都通） | ✅ 但只在宿主 | ✅ 但只在 docker |
| 改动面 | 中（新增 client 环境的**执行者**，DTO 已就绪：A4） | 小 | 小 |
| 数据可信度 | ✅ 服务端延迟由外部观测，含排队/网络/序列化成本 | ⚠️ 与平台耦合，噪声不可控 | ❌ 与被测程序争同一份 CPU，延迟失真 |
| 风险 | 容器可达性（B3）、镜像依赖（B2） | 用户已明确否决 | 用户已明确否决；且测不到真实网络路径 |

**选 A**。理由：DTO（`ProgramEnvironments.Client`）、校验（`program_handler.go:399`）、隔离判定（`environment.go:125 Isolated`）三件套都在，唯一缺的是「执行者」——这正是本轮要补的。用户原话「测试客户端与被测程序要分开环境，避免资源竞争导致数据失真误判」直接对应 `IsolationWarning()`（`environment.go:153`），本轮首次让它有实际作用点。

### 客户端环境的降级规则

| runtime | client | 判定 |
|---|---|---|
| docker | docker（不同镜像/不同网络） | ✅ 正式路径（隔离） |
| docker | 未配置（nil → local） | ⚠️ 允许，但发 `IsolationWarning` 事件；地址用 `127.0.0.1:<hostPort>` |
| local | local / 未配置 | ⚠️ 允许，`IsolationWarning`；地址 `127.0.0.1:<port>` |
| **local** | **docker** | ❌ **拒绝**，可操作错误：容器内无法访问宿主 loopback（证据见 B3-E1b）；提示「把 runtime 也配成 docker，或把 client 改成本机执行」 |
| remote（任一侧） | — | ❌ 拒绝（`executor.go:79-80`、`serve_target.go:105` 已统一返回 `ErrRemoteUnsupported`） |

## B2. 客户端形态 —— 谁提供「怎么发压」

| 维度 | **方案 A：Adapter 声明命令 + 平台统一 JSON 指标协议（推荐）** | 方案 B：平台内置固定 HTTP 压测器（硬编码 URL/负载） | 方案 C：Adapter 自带完整压测程序并自己算指标 |
|---|---|---|---|
| 协议覆盖 | ✅ HTTP / gRPC / 私有二进制协议（领域 Adapter 自定） | ❌ 只 HTTP GET | ✅ 全协议 |
| 核心层领域词汇 | ✅ 零（平台只认 `command` + JSON schema，`query`/`sql` 只出现在 Adapter 包） | ✅ 零，但能力太窄 | ✅ 零 |
| 指标一致性 | ✅ 统一 schema，平台统一聚合 | ✅ | ❌ 每个 Adapter 各写一套统计，必然漂移 |
| 用户负担 | 中（Adapter 作者写一行委托给内置 HTTP driver 即可） | 低 | 高（每个 Adapter 都要重写统计/分位/错误率） |
| 改动面 | 中（新增可选接口 + 一个内置 driver 实现 + 输出解析） | 小 | 大且分散 |

**选 A**，并且**内置一个通用 HTTP driver**（`adapter.NewHTTPLoadDriver(...)`）作为「Adapter 一行委托」的默认实现：

```go
// 领域/语言 Adapter 想要 serve 压测能力时，通常只需要：
func (a *Adapter) LoadDriver(ctx *adapter.Context) adapter.LoadDriver {
    return adapter.NewHTTPLoadDriver(adapter.HTTPLoadOptions{Path: "/", Method: "GET"})
}
```

三态能力矩阵（这就是「协议必须由 Adapter 提供」的落地形式）：

| Adapter 情况 | 结果 |
|---|---|
| 不实现 `LoadDriver` | serve 模式不可用 → 走 once 自测量（8 个现有适配器全部落在这里） |
| 实现并委托内置 HTTP driver | serve 模式可用，HTTP 压测 |
| 实现并自带命令（gRPC / 私有协议） | serve 模式可用，协议由 Adapter 决定 |

**关键：平台核心层（`internal/benchmark`、`internal/optimizer`、`internal/adapter` 的平台部分）只出现 `command` / `target` / `window` / `latency` / `throughput` / `error_rate` 这类通用词**。「打什么路径、带什么 body、响应的 checksum 怎么算」全部封在 Adapter 的实现里（`BuildLoadPlan` / `VerifyProbe`）。

### 客户端程序从哪来（Advisor 需知的关键实现约束）

三种来源，按优先级：

| 来源 | 机制 | 适用 |
|---|---|---|
| S1. Adapter 自带脚本/可执行 | `BuildLoadPlan` 返回的命令直接引用工程内路径（`EnvPath` 转换） | 用户项目自备 bench 客户端（最通用） |
| S2. 平台内置 `rsi-loadgen` | 平台随包发布 `bin/rsi-loadgen-{linux_amd64,linux_arm64,darwin_arm64}`，通过 `EnvMount` 只读挂进 client 容器 | 没有自备压测器的项目（默认路径） |
| S3. client 镜像自带的通用工具（`wrk`/`hey`/`curl`） | 用户在 `LoadDriver` 里写命令 | 快速验证 |

**⚠️ 架构陷阱（必须写进实现约束）**：平台宿主是 **darwin/arm64**（本机实测 `uname -m` = `arm64`，docker server = `OrbStack / aarch64`），S2 的宿主二进制**不能在 linux 容器里执行**（`exec format error`）。所以 S2 必须是**构建期交叉编译的多架构产物**，运行期按 `clientEnv.image` 的目标平台（默认 `linux/arm64`，可用环境变量 `RSI_LOADGEN_PLATFORM` 覆盖）挑一个挂进去。`Makefile` 目前只有 `build/test/vet/fmt/run-server/verify-demos` 六个目标（`Makefile:1-27`），需新增 `build-loadgen`。

## B3. 客户端在 docker 里怎么访问 serve 的端口（真机验证）

### 三个候选方案

| 维度 | **方案 A：任务专属 docker user-defined network（推荐）** | 方案 B：`--network container:<serve容器>`（共享 netns） | 方案 C：`host.docker.internal` + `--add-host=host.docker.internal:host-gateway` |
|---|---|---|---|
| 可达性 | ✅ 容器名 DNS 直达 `<serveName>:<containerPort>` | ✅ 直接 `127.0.0.1:<containerPort>` | ⚠️ macOS/OrbStack 可用；**Linux 原生 daemon 上不可用**（见 E1b 证据） |
| 是否需要发布端口 | ❌ 不需要（服务在容器 0.0.0.0 上直接可达） | ❌ 不需要 | ✅ **需要发布到 0.0.0.0**，直接违反 `container.go:42` 的硬约束 |
| 隔离性 | ✅ 独立 netns + 独立 cgroup；跨网络默认不可达（E4 证据） | ⚠️ 共享 netns：连接表/端口空间耦合，serve 挂掉客户端网络层一起没 | ✅ 独立 netns（但暴露面变大） |
| 跨平台 | ✅ Linux bridge 与 Docker Desktop/OrbStack 都支持容器名 DNS | ✅ 都支持 | ❌ Linux 失效 |
| 与现有 serve 契约冲突 | ❌ 无（serve 仍可同时 `-p 127.0.0.1::port`，E3b 证据） | ⚠️ 现有 serve 已禁止 `container:` 网络（`container.go:713`），客户端侧要新增旁路 | ❌ 与 `container.go:42`「绝不允许 `-p 0.0.0.0`」直接冲突 |
| 生命周期成本 | 中（要 create/rm 网络，A8 证据：全仓零网络管理代码） | 低（无新资源） | 低 |
| 风险 | 孤儿网络累积（在两个既有钩子上顺手回收） | 故障域耦合、`docker stop` 顺序敏感 | 生产环境（Linux）静默失效——最坏的一类 bug |

### 真机验证（本机实测，命令与输出原样）

环境：`docker 29.8.2 / OrbStack / aarch64`，宿主 `uname -m = arm64`。

**准备：起一个「类 serve」容器，只把端口发布到 127.0.0.1**

```console
$ docker run -d --init --name rsi-serve-probe -p 127.0.0.1::8080 \
    docker.1ms.run/library/node:20-alpine node -e \
    "require('http').createServer((q,s)=>s.end('ok')).listen(8080,'0.0.0.0')"
e29b4e55415b57bc216b291c388e36200f75bca507b5847d7e5067ee589ce4eb
$ docker port rsi-serve-probe 8080/tcp
127.0.0.1:32796
$ curl -s -o /dev/null -w "%{http_code}\n" http://127.0.0.1:32796/
200
```

**E1：`host.docker.internal` —— 看起来能用，实际是平台特供**

```console
$ docker run --rm --add-host=host.docker.internal:host-gateway alpine sh -c \
    "wget -qO- -T 3 http://host.docker.internal:32796/ ; echo EXIT=\$?"
okEXIT=0
```

**E1b（决定性证据）：同一容器内，解析出的宿主代理地址可用，而 docker 网关地址不可用**

```console
$ docker run --rm --add-host=host.docker.internal:host-gateway alpine sh -c '
    echo -n "host.docker.internal -> "; nslookup host.docker.internal | awk "/^Address: /{print \$2}" | tail -1
    echo -n "default gw -> "; ip route | awk "/default/{print \$3}"
    echo -n "gateway:32796 -> "; (wget -qO- -T 3 http://192.168.215.1:32796/ && echo OK) 2>&1 | tail -1
    echo -n "host.internal:32796 -> "; (wget -qO- -T 3 http://host.docker.internal:32796/ && echo OK) 2>&1 | tail -1'
host.docker.internal -> 0.250.250.254
default gw -> 192.168.215.1
gateway:32796 -> wget: can't connect to remote host (192.168.215.1): Connection refused
host.internal:32796 -> okOK
```

结论（这是本方案拒绝 C 的依据）：

1. `host.docker.internal` 在这里解析到 **`0.250.250.254`**——OrbStack/Docker Desktop 提供的**宿主代理专用地址**，**不是** docker 网关。
2. 直接打网关 `192.168.215.1:32796` 得到 **Connection refused**——因为端口只发布在宿主 loopback 上，DNAT 不匹配网关地址。
3. 而在 Linux 原生 docker daemon 上，`--add-host=host.docker.internal:host-gateway` 解析出的**正是网关地址（172.17.0.1）**，于是必然落到第 2 条那个 Connection refused 分支。
   → **方案 C 在 macOS 上侥幸可用、在 Linux 上静默失效**。平台要跑在生产 Linux 上（`DECISIONS.md` 已选 PostgreSQL/Docker），不接受这种「按宿主 OS 分叉」的行为。

**E2：共享 netns（方案 B）确实可用**

```console
$ docker run --rm --network container:rsi-serve-probe alpine \
    sh -c "wget -qO- -T 3 http://127.0.0.1:8080/"
ok
```

**E3：任务专属 user-defined 网络 + 容器名 DNS（方案 A）可用**

```console
$ docker network create rsi-eval-probe
$ docker run -d --init --name rsi-serve-net --network rsi-eval-probe \
    docker.1ms.run/library/node:20-alpine node -e \
    "require('http').createServer((q,s)=>s.end('net-ok')).listen(8080,'0.0.0.0')"
$ docker run --rm --network rsi-eval-probe alpine \
    sh -c "wget -qO- -T 3 http://rsi-serve-net:8080/; echo EXIT=\$?"
net-okEXIT=0
```

**E3b：方案 A 与现有 serve 契约**（`-p 127.0.0.1::port`）**可以共存 → 现有就绪门禁/健康检查零影响**

```console
$ docker run -d --init --name rsi-serve-net2 --network rsi-eval-probe -p 127.0.0.1::8080 \
    node:20-alpine node -e "require('http').createServer((q,s)=>s.end('both')).listen(8080,'0.0.0.0')"
$ docker port rsi-serve-net2 8080/tcp   → 127.0.0.1:32797
$ curl -s http://127.0.0.1:32797/        → 200 / both          （宿主侧，现有 L2 探活路径不变）
$ docker run --rm --network rsi-eval-probe alpine \
    sh -c "wget -qO- http://rsi-serve-net2:8080/"  → both      （同网络，容器名直达）
```

**E4：不同网络的容器互相解析不到 → 网络本身就提供了隔离**

```console
$ docker run --rm alpine sh -c "wget -qO- -T 2 http://rsi-serve-net2:8080/"
wget: bad address 'rsi-serve-net2:8080'
```

### 选择

**主选 A（任务专属 user-defined network）**，理由按重要性排序：

1. **跨平台一致**：E3 在 Linux bridge 与 OrbStack/Desktop 上是同一套语义（容器名 DNS 由 docker 内置 DNS 提供，不是虚拟化层特供）。
2. **零冲突**：与 `container.go:42` 的「只发布 127.0.0.1」硬约束不冲突，E3b 证明宿主侧 `-p 127.0.0.1::port` 与网络并存时现有就绪门禁/健康检查逐字节不变。
3. **真隔离**：独立 netns（E4 证明跨网络不可达），比方案 B 的 netns 共享更干净；且 serve 容器挂掉不会带走客户端网络层。
4. **地址可确定性构造**：`http://<containerName>:<containerPort>`，`containerName` 已由 `ServeResultData`（`serve_target.go:322`）透出，无需猜端口。

**保留 B 作为逃生口**（配置项 `client.mode = "shared_netns"`）：某些压测工具硬编码 `localhost`，或用户不希望平台创建网络时使用。**C 明确不做**（E1b 已证伪）。

### 网络命名与回收

- 名字：`rsi-eval-<taskID 前 12 位>`（与容器命名风格一致：`container.go:871 serveContainerName`）。
- 创建：`docker network inspect` 失败才 `docker network create`（幂等；`create` 对同名直接报错）。
- 回收：任务结束 `docker network rm`（best effort，有容器连着时必然失败 → 记录告警不阻塞）。孤儿网络由进程启动钩子（`cmd/rsi-web/main.go:269` 同一位置）按前缀 + 创建时间 TTL 清理。
- **必须按任务隔离网络，不能全局共用一个 `rsi-net`**：否则同一台机器上两个任务的压测客户端可以互相解析到对方的 serve 容器（E4 说明「不同网络不可达」，反过来说明「同网络可达」），并发任务会互相污染数据。

## B4. 采什么指标、怎么采

### 采样骨架

```
Start serve → 就绪门禁（复用 waitServeReady）→ 正确性前检（GET 探针 ×2）
  → 预热 W 秒（跑压测但丢弃结果）
  → 窗口 1..N（每窗口：客户端压测 T 秒 + 平台在窗口边界读资源计数）
  → 正确性后检（GET 探针）
→ Stop serve
```

| 参数 | 默认（**F6 定稿值**） | 依据 |
|---|---|---|
| 预热 W | `max(Workload.WarmupSeconds, 3)` 秒，环境变量 `RSI_SERVE_WARMUP` 覆盖 | `warmup_seconds` 是 DB 持久化的程序配置（`model/program_registry.go:32`、`controlplane/runner.go:515`）；serve 下热稳态需要额外时间（JIT/连接池/页缓存）。下限从 5s 下调到 **3s**（F6 裁决：绝对时长可接受，但开发调试每次多等 2s×20 候选太痛） |
| 窗口时长 T | `max(Workload.DurationSeconds/N, 8)` 秒，环境变量 `RSI_SERVE_WINDOW` 覆盖 | 8s 足以让 p99 稳定（每窗口 ≥ 数百请求量级），又不让单候选评价超过半分钟。环境变量的读取风格对齐 `RSI_SERVE_READY_TIMEOUT`（`container.go:84`）：**非法值回落默认 + log 一次 warn，不 panic** |
| 窗口数 N | `max(benchmark.Engine.Rounds(), 3)` | **A7 硬门槛：N < 3 会让所有候选被判 PROMISING、Pareto 为空。这是不变量，不是建议**（见 C10-2 与 T02 的门禁断言） |

单候选耗时（F6 定稿）：启动 1~3s + 就绪 + 预热 3s + 3×8s + 收尾 ≈ **27s**；`MaxExperiments=20` 时单任务增加约 **9 分钟**。

### 客户端存活方式：每窗口一次 `Executor.Exec` vs 长驻客户端进程

| 维度 | **方案 A：每窗口一次 `Exec`（推荐）** | 方案 B：客户端长驻 + 平台读其输出流 |
|---|---|---|
| 实现复杂度 | 低（复用 `Executor.Exec`，无需进程管理） | 高（需要 client 侧的 handle/日志流/超时清理，等于再造一套 serve 生命周期） |
| 泄漏风险 | 零（`docker run --rm`，`executor_docker.go:140`） | 中（又一套 ctx watcher/Stop/Reap） |
| 数据污染 | 每窗口新建连接池 → 窗口内首请求冷启动；**用预热窗口吃掉** | 无冷启动 |
| 资源开销 | 每窗口 +0.3~1s 容器启动 | 无 |
| 跨窗口状态 | 无（每窗口独立，统计口径清晰） | 需要定义「窗口边界」协议 |

**选 A**。3 个窗口 × 1s 启动开销 = 3s，相对 30s 采样完全可接受；换来的是**零新增生命周期代码、零泄漏面**。预热窗口（W 秒）本身也是一次 `Exec`，正好把客户端冷启动排除在统计之外。

### 指标清单与来源（两路合并）

| 指标名（进 `Metrics`） | 单位 | 来源 | 方向 |
|---|---|---|---|
| `throughput` | ops/s | 客户端（成功请求数 / 窗口秒数） | 越高越好 |
| `latency_ms` | ms | 客户端（窗口内均值） | 越低越好 |
| `latency_p50_ms` / `latency_p90_ms` / `latency_p95_ms` / `latency_p99_ms` | ms | 客户端（窗口内分位） | 越低越好 |
| `latency_max_ms` | ms | 客户端 | 越低越好 |
| `error_rate` | ratio (0~1) | 客户端（errors/requests） | 越低越好 |
| `cpu_seconds` | s | **平台**（cgroup `usage_usec` 窗口差分 / 1e6） | 越低越好 |
| `memory_peak_bytes` | bytes | **平台**（cgroup `memory.peak`） | 越低越好 |
| `cpu_cores_used` | cores | **平台**（`cpu_seconds / 窗口秒数`） | 越低越好 |

**关键设计点：资源指标必须由平台采，不能由客户端报**——客户端与被测程序在不同容器（B1），客户端读不到 serve 的 cgroup。

### 资源采样：`docker stats` vs cgroup 计数器（真机对比）

**实测证据：`docker stats --no-stream` 的 CPU% 不稳定，不可用于打分**

```console
$ docker run -d --name rsi-cpu-probe alpine sh -c 'while :; do :; done'
$ sleep 3
$ docker stats --no-stream --format '{{.CPUPerc}} {{.MemUsage}}' rsi-cpu-probe
205.06% 896KiB / 15.66GiB
$ docker stats --no-stream --format '{{.CPUPerc}} {{.MemUsage}}' rsi-cpu-probe
154.80% 896KiB / 15.66GiB          ← 同一容器、同一负载、两次调用差 50 个百分点
```

原因：`--no-stream` 的 CPUPerc 是「与 daemon 上一次采样点的差分」，缓存间隔不确定 → 数值随调用时机漂移。而 cgroup 计数器是**单调累计量**，差分即精确：

```console
$ docker exec rsi-cpu-probe sh -c 'head -1 /sys/fs/cgroup/cpu.stat; cat /sys/fs/cgroup/memory.current; cat /sys/fs/cgroup/memory.peak'
usage_usec 6125680
1331200
4898816
```

| 维度 | **方案 A：cgroup 计数器差分（推荐）** | 方案 B：`docker stats --no-stream` |
|---|---|---|
| 准确性 | ✅ 单调累计量，精确差分 | ❌ 实测漂移 50 个百分点（上方证据） |
| 可复现性 | ✅ 同负载同窗口结果稳定 | ❌ 与调用时机相关 |
| 依赖 | 需要 `docker exec` 进 serve 容器（`/bin/cat` 存在即可；distroless/scratch 镜像没有） | 只需 daemon |
| 跨平台 | ✅ cgroup v2 是现代 docker 默认；需 cgroup v1 回退（`cpuacct.usage`，单位 ns） | ✅ |
| 改动面 | 中（`ContainerRuntime` 增加 `ExecInServe` 或 `StatsServe`） | 小 |

**选 A，B 作为回退链第二级（cgroup 读取失败时降级，并在 `ServeRunSummary.ResourceSrc` 里标注 `docker_stats_degraded` 让用户知道这批数据可信度低）**。第三级（完全取不到）→ 不产出资源指标，`Evaluate` 的约束检查会因「指标缺失」判 `INFEASIBLE`（`evaluator.go:48-56`），这是保守且正确的行为，但必须在 `Correctness.Reason`/事件里说清楚「资源指标不可用」。

### 分位数与 `MetricStats` 的映射（是否需要扩字段）

| 维度 | **方案 A：分位数用独立指标名表达（推荐）** | 方案 B：给 `MetricStats` 加 `P50/P90/P99` 字段 |
|---|---|---|
| 改动面 | 零（`benchmark.go:33 MetricStats` 不动） | 中：`benchmark.go:33` + 所有产 metrics 的适配器 + 前端展示 + 持久化 schema |
| 与 `extractMeans` 兼容 | ✅ `evaluator.go:81` 只取 `Mean`，`latency_p99_ms` 的 Mean 就是「多窗口 p99 的均值」 | ✅ 但 `extractMeans` 不认，需要同步改 evaluator |
| 语义清晰度 | ✅ 指标名自带单位与分位（`latency_p99_ms`） | ✅ |
| 跨窗口聚合的正确性 | ⚠️ mean-of-window-p99 ≠ global-p99（见下） | 同样问题 |

**选 A**（零改动面）。并明确记录这个妥协：

> `latency_p99_ms` 的 `Mean` 是「N 个采样窗口各自 p99 的均值」，不等价于「全窗口合并后的 p99」。可接受理由：（1）每窗口 8s、量级数百~数千请求，单窗口 p99 已稳定；（2）跨窗口均值对「偶发长尾」的惩罚弱于真 p99，但方向一致（不会把变差的候选取成更好）；（3）真 global-p99 需要客户端输出直方图并由平台合并，属于 Part E 的「不做」。

### 客户端 → 平台的指标回传协议（stdout 单行 JSON）

不引入 volume / HTTP 回调 / 临时文件，只用 `Executor.Exec` 已有的 stdout（`executor.go:31-33 ExecResult.Output` 是 stdout+stderr 合并）。协议：

- 客户端可任意打日志；
- 平台只扫描以 **`RSI_LOAD_RESULT:`** 开头的行，取**最后一行**解析 JSON；
- 找不到该行 → 该窗口判定失败（`ErrLoadProtocol`），错误信息里附带 stdout 末尾 2KB 便于排障（复用 `truncateOutput` 的思路）。

选择「单行 JSON + magic 前缀」而不选「临时文件/挂载回传」的对比：

| 维度 | **stdout 单行 JSON（推荐）** | 挂载目录写 JSON 文件 | 客户端 HTTP 回调平台 |
|---|---|---|---|
| 改动面 | 零（`Exec` 已返回 Output） | 需要额外 Mount + 清理 + 权限（serve 的 ro 挂载坑见 `container-serve-design.md:551`） | 需要平台暴露端口 + 网络安全 + 认证 |
| 容器只读安全 | ✅ 不写文件 | ⚠️ 要写宿主目录，可能踩 root 属主问题 | ✅ |
| 协议演进 | ✅ `schema` 字段 | ✅ | ✅ |
| 失败诊断 | ✅ 日志与结果同通道 | ❌ 分开 | ❌ 分开 |

## B5. 怎么进打分

### 数据通路（零改动面）

```
ServeEngine.RunServe()
  → 每窗口 LoadReport → map[string]float64
  → 构造 []float64（窗口序列）
  → computeStats(values)  ← 复用 benchmark.go:198（同包，unexported 可直接用）
  → BenchmarkResult{Metrics: map[string]*MetricStats, Rounds: N, Correctness: {...}}
  → optimizer.Evaluate(res, baseline, goal)   ← 完全未改
  → extractMeans → 分类 → ParetoFront
```

三点设计约束：

1. **`Rounds = 采样窗口数（≥3）`**，否则 `evaluator.go:71` 判 PROMISING（A7）。
2. **serve 指标名必须与 `Manifest.Metrics[].Name` 一致**（`adapter/manifest.go:154-155`），否则前端指标展示与 `lowerIsBetter` 查到空。
3. **`goal.Minimize` 里列出的指标必须是「越小越好」语义的名字**（`latency_p99_ms` / `cpu_seconds` / `error_rate`），`throughput` 只能进 `Constraints`（如 `throughput >= X`）**不能**进 Minimize——这是既有语义（`evaluator.go:65` 的 `cand > base*(1+0.30)` 判定假设所有 Minimize 指标都是越小越好），本轮不改。

### `LowerIsBetter` 的处理位置（明确回答 Q3）

| 层 | 是否用 `LowerIsBetter` | 说明 |
|---|---|---|
| 客户端 | ❌ | 只输出原始值 |
| `benchmark.computeStats` | ❌ | 纯统计，无方向 |
| `benchmark.RunMatrix` 聚合 | ✅ **唯一使用处**（`load_matrix_runner.go:197,211,231`） | 混合聚合不同方向的指标 |
| `optimizer.Evaluate` / `ParetoFront` | ❌ | 方向由 `goal.Minimize` 语义表达；`constraints` 由算子表达 |

→ serve 模式只需保证「矩阵聚合时 `lowerIsBetter` map 从 `Manifest.Metrics` 构造」（新增一个内存级 helper `adapter.LowerIsBetterMap(manifest)`，这属于 adapter 层，无领域词汇），其它层零改动。

### serve 时代的「正确性」怎么判

现状 `ValidateCorrectness` 是 **once 语义**（把程序整跑一次比对输出），serve 下跑它会额外起一个进程、且测的不是长驻实例。方案：

| 维度 | **方案 A：两次 GET 探针 + Adapter 语义校验（推荐）** | 方案 B：serve 下仍调 `ValidateCorrectness` | 方案 C：只探状态码 2xx |
|---|---|---|---|
| 判据强度 | ✅ 确定性（两次 body 字节相同）+ 语义（Adapter 判 checksum/字段） | ⚠️ 测的是另一个进程，与 serve 实例无关 | ❌ `container-serve-design.md:537-541` 已记录 php-demo「HTTP 200 + Fatal error 空壳」真机事故 |
| 成本 | 2 次 HTTP | 一次完整程序运行（可能几十秒） | 1 次 |
| 领域词汇 | ✅ 平台只判「字节相等」，语义判据在 Adapter | ✅ | ✅ |
| 改动面 | 小（新增 `ProbePath` / `VerifyProbe` 两个可选方法） | 零 | 零 |

**选 A**，并作为**平台级硬门禁**（pre + post 各一次）：

```
pre  : GET <target><probePath> ×2  → body 必须字节相等 → VerifyProbe(body) == nil
       ↓ 任一失败 → Status=CORRECTNESS_FAILED, Correctness.Reason 带上 status code + body 前 200B
post : 采样结束后再 GET ×1 → VerifyProbe 通过（防止「压测把服务压坏了」）
```

## B6. serve 在任务流里怎么编排

### 单候选完整生命周期（含失败收尾）

```
1. ApplyConfiguration(actx, cfg)                    [既有，engine.go:136 / agent.go:331]
2. ResolveEvalMode → serve?                          [新，纯内存判定]
3. EnsureEvalNetwork(taskID)                         [新] 失败 → infra 失败，跳过候选
4. AcquireServeLease(programID, workDir)             [新] 冲突 → infra 失败，跳过候选（B7）
5. defer ReleaseServeLease + defer StopServe         [新] 单点注册，覆盖后面所有路径
6. StartServe(serve_target.go:95)                    [既有能力，首次被生产调用]
   ├─ 失败 → 记录 lastServeFailure，跳过候选
7. 就绪门禁                                          [StartServe 内部已含 waitServeReady]
8. 正确性前检（probe ×2）
   ├─ 失败 → Status=CORRECTNESS_FAILED（**计入打分**，不是跳过）→ goto 12
9. 预热窗口（结果丢弃）
10. 窗口 1..N：RunLoadWindow + 窗口边界读 cgroup
    ├─ 单窗口失败 → 记录该窗口 error，继续下一窗口（与 RunMatrix 语义一致：单个用例失败不中断）
    ├─ 连续失败或 serve 不健康 → 中止本候选，Status=FAILED，跳过打分
11. 正确性后检
12. StopServe（defer）
13. Rollback 工程文件                                [既有，engine.go:153 / agent.go defer]
```

### 失败路径矩阵（每种情况容器与工程文件怎么收尾）

| 失败点 | 容器 | 工程文件 | 候选结果 | 是否需要新代码 |
|---|---|---|---|---|
| 构建失败 | 未创建 | 由既有 `rollback.Rollback` 恢复（`engine.go:139`） | 跳过 | ❌ 既有 |
| `StartServe` 失败（镜像缺/就绪超时/端口未发布） | `StartServe` 内部已清理（`container.go:373 cleanupContainer`） | 由 rollback 恢复 | 跳过 + 事件带 `ServeFailureHint`（`serve_target.go:303`） | ❌ 既有 |
| 就绪门禁超时 | 同上（`StartServe` 返回 err，容器已被 `cleanupContainer` 清掉） | 同上 | 跳过 | ❌ |
| 正确性前检失败 | 由 defer `StopServe` 清掉 | rollback | **计入打分**：`CORRECTNESS_FAILED`（与 once 路径一致，`benchmark.go:127-132`） | ✅ 小 |
| 采样中 serve 崩溃 | `CheckServeHealth` 判 UNHEALTHY → 中止；defer StopServe 幂等（`serve_target.go:188` 注释明确幂等） | rollback | 跳过（不可比数据不进 Pareto） | ✅ 中 |
| 采样中客户端崩溃 | 客户端容器 `--rm` 自动消失（`executor_docker.go:140`）；serve 仍健康 → 仅该窗口失败 | rollback | 若有效窗口 < 3 → 跳过 | ✅ 小 |
| Stop 失败 | `StopServe` 尽力而为（`container.go:415` 注释：stop 失败仍尝试 `rm -f`） | rollback 照常 | **不影响结果**（数据已采完）；仅记 warn | ❌ 既有 |
| 任务被取消 / 进程被 kill -9 | L1 ctx watcher（`container.go:387`）+ L3 `ReapServe`（`agent/serve_gc.go:49`、`cmd/rsi-web/main.go:269`） | 既有 rollback defer（panic/ctx 取消都覆盖） | 任务终止 | ❌ 既有 |
| 网络创建失败 | 未创建容器 | rollback | 跳过 | ✅ 小 |
| 网络删除失败 | 容器已删，网络残留 | rollback | 不影响 | ✅ 小（记 warn + TTL 兜底） |

**关键设计原则**：serve 生命周期用**一个** `defer` 收口（在 `StartServe` 成功后立刻注册），不写第二套清理代码——三层防泄漏已在 `container.go` 里，重启一套只会再造一遍同样的 bug（引用 `serve_target.go:17-19` 的原始论证）。

### 多候选并发与 `serveKey` 冲突

`serveKey = programID|abs(workDir)`（`serve_target.go:30`），适配器用它做「同 key 二次 Start 拒绝」。

| 并发场景 | 是否冲突 | 处理 |
|---|---|---|
| 同一任务、同一 adapter、多个候选 | ❌ 已串行 | `optimizer/engine.go:91 LockAdapter` + `agent/agent.go:182` 同一把锁，候选天然串行（且工程文件快照必须串行，见 `programlock.go:1-30`） |
| 同一 program、两个任务（同进程） | ❌ 已串行 | 同上（同一 adapter 单例） |
| 同一 workDir、两个任务（**跨进程**：两个 rsi-web 实例） | ✅ **会冲突** | 适配器二次 Start 直接返回错误 → 平台把它识别为 `ErrServeAlreadyRunning` 类错误，**跳过该候选（不进打分）**，事件文案明确：「同一工程目录已有 serve 在运行（可能来自另一个平台实例），本候选跳过以免测到别人的实例」 |
| 同一 program、不同 workDir（worktree） | ❌ 不冲突 | `serveKey` 含 workDir，天然隔离 |

**不做**进程间租约（不做文件锁 / Redis 锁）：跨实例的 serve 互斥本来就是 docker 容器名的自然属性（`serveContainerName` 含随机后缀，不冲突），真正的冲突只在「同一 workDir 上两个 serve」，而那种情况下**两个服务会争抢同一份构建产物和端口语义**，正确行为是**失败并告知**，不是排队等（排队会让一轮优化挂几十小时）。

进程内仍然加一把轻量租约（`adapter.AcquireServeLease`），因为新路径可能被 controlplane 直接调用（绕过 `optimizer.Run` 的 `LockAdapter`），租约是**防御性**的、成本近乎零。

### 负载矩阵 × serve 怎么结合

| 维度 | **方案 A：一次 serve 跑所有 LoadCase（推荐，默认）** | 方案 B：每个 LoadCase 重启一次 serve |
|---|---|---|
| 语义正确性 | ✅ 符合「长驻稳态」本意（连接池/缓存/JIT 一次预热，多负载复用） | ⚠️ 每 case 冷启动，每次都付预热成本 |
| 成本 | 1 次 Start + 1 次预热 | N 次 Start + N 次预热（N=6 的矩阵要多花数分钟/候选） |
| case 间串扰 | ⚠️ 前一个 case 的负载会影响后一个（缓存/背压残留） | ✅ 完全隔离 |
| 与 `RunMatrix` 的契合 | ✅ `CaseRunner.RunCase` 持有 serve 句柄即可（`load_matrix_runner.go:45-47` 签名不用改） | ✅ 同 |
| 失败爆炸半径 | 中（serve 崩了整矩阵废） | 小 |

**选 A 为默认，B 作为配置项**（`ServeEvalSpec.ReuseServe=false`）。理由：serve 模式的**存在意义**就是测长驻稳态；每 case 重启等于退回「多次短进程」语义，抹掉了本轮要解决的问题。

矩阵与 serve 的落地方式（这是 A5「矩阵从未被执行过」的直接后果）：

```go
// benchmark 层内部实现（不再需要外部提供 runner）
type serveCaseRunner struct {
    serve  *adapter.ServeHandle
    target adapter.LoadTarget
    spec   ServeEvalSpec
}
func (r *serveCaseRunner) RunCase(ctx context.Context, c LoadCase) (*CaseResult, error)
```

- `RunMatrix(ctx, m, runner, lowerIsBetter)` **签名零改动**（`load_matrix_runner.go:76`）；
- `lowerIsBetter` 由 `adapter.LowerIsBetterMap(a.Describe())` 构造；
- 每个 case 的 `Metrics` = 该 case 多窗口聚合后的均值（复用 `computeStats`），`MetricStats` 字段一并填（`CaseResult.MetricStats`，`load_matrix_runner.go:16` —— 这个字段定义了很久但从未被填过，本轮首次使用）；
- `MatrixResult.Aggregate` → 作为 `BenchmarkResult.Metrics` 的值来源（每个 name 一个 `MetricStats`，`Values` 只有 1 个元素 = 聚合值；**这条要写进实现说明**，否则 `Mean` 会被误读成「多轮均值」）。

## B7. 向后兼容与模式选择

| 维度 | **方案 A：能力声明 + 三重条件自动判定（推荐）** | 方案 B：新增程序配置项 `eval_mode` | 方案 C：全局环境变量开关 |
|---|---|---|---|
| 现有 8 适配器 / 6 demo 回归风险 | ✅ **零**（不实现 `LoadDriver` → 永不进入 serve 分支；编译期不需要改任何适配器） | ✅ 零（默认 `once`） | ✅ 零 |
| 用户可控性 | ⚠️ 只能通过「配不配 Environments」间接控制 | ✅ 显式 | ⚠️ 全局粒度 |
| 改动面 | 小（纯运行期判定，无 DB/DTO/前端） | **大**：`model/program_registry.go` 加列 + migration + `program_handler.go` DTO/校验 + `programs.go` 内置项 + 前端表单 | 小 |
| 可审计性 | 中（事件里输出判定理由） | ✅ | ❌ |

**选 A**（F1 已拍板：不新增 `eval_mode` 配置项；代价是用户无法显式强制 once，用「不配 Environments / Adapter 不实现 LoadDriver」间接控制，且判定为 once 时必须 emit 原因事件，见 F-补1）。

判定逻辑（三重条件，全部满足才进 serve）：

```go
// benchmark/mode.go
func ResolveEvalMode(a adapter.Adapter, actx *adapter.Context) (EvalMode, string) {
    drv, ok := adapter.LoadDriverOf(a, actx)   // 1. Adapter 具备压测驱动
    if !ok || drv == nil { return EvalOnce, "adapter 未声明 LoadDriver" }
    if adapter.ServeEndpointOf(a, actx) == nil {           // 2. 有可访问端点
        return EvalOnce, "serve 未声明端口（心跳型 serve 无法被外部打）"
    }
    env := actx.RuntimeEnvironment()
    if env == nil || !adapter.NeedsServeContainer(env) {   // 3. runtime 是容器
        return EvalOnce, "runtime 未配置 docker 环境"
    }
    return EvalServe, ""
}
```

三重条件的实际效果：**现有 8 个语言适配器全部落在 once 分支**（无一实现 `LoadDriver`），6 个内置 demo 的 `programDef` 也都没配 `Environments`（`controlplane/programs.go:151-169` 全部 `Environments` 为 nil）→ 双重保险。

**F1 裁决的追加要求（可观测性）**：只要判定结果不是 serve，就必须 emit 一条事件说明**具体是哪一条不满足**，否则用户配了 docker 环境却没走 serve，无从判断是「能力缺失」还是「配置没生效」：

```
（role=experiment, type=status, stage=EVALUATING）
「程序 <id> 未走 serve 评测（原因：<reason>），已回退 once 自测量」
```

`reason` 的 5 种取值见 F-补1 表（含「worker 分发已启用」这一条：`ResolveEvalMode` 通过但分发可用时，serve 必须主动放弃分发并 emit 它，**禁止静默把 serve 请求丢给 worker**）。

端到端真机验证则需要一个真能走 serve 的程序：**新增内置程序 `js-serve-demo`**（复用 `examples/js-demo` 源码，独立 program ID → 独立 workDir；`Environments` 配 runtime+client 双 docker；`Minimize: ["latency_p99_ms", "cpu_seconds"]`；`ContextConfig` 加 `eval_hint: "serve"`）。这样 `js-demo` 的 once 行为**逐字节不变**（不同 program ID、不同 WorkDir、从未被 serve 分支命中）。

---

# Part C 接口 / 类型设计

## C1. 新增文件清单

| 文件 | 层 | 职责 |
|---|---|---|
| `internal/adapter/load_driver.go` | adapter | `LoadDriver` / `LoadSpec` / `LoadTarget` / `LoadReport` / `LoadPlan` / `LoadDriverOf` |
| `internal/adapter/http_load_driver.go` | adapter | 内置通用 HTTP 压测驱动（`rsi-loadgen` 的命令拼装 + 输出解析） |
| `internal/adapter/eval_network.go` | adapter | 任务专属 docker 网络生命周期 + `LoadTarget` 解析 + `RunLoadWindow` 执行器 |
| `internal/adapter/container_stats.go` | adapter | serve 容器 cgroup 资源采样（v2 `usage_usec`/`memory.peak`）+ v1 回退 + `docker stats` 降级 + `ExecInServe`（**有序降级链，F-补4**） |
| `internal/adapter/serve_lease.go` | adapter | 进程内 `programID|workDir` serve 独占租约 |
| `internal/adapter/loadgen_artifact.go` | adapter | `rsi-loadgen` 产物选择（按 client 平台）+ `rsi-loadgen.sha256` 完整性校验 + 只读挂载（**F-补5**） |
| `internal/benchmark/serve_benchmark.go` | benchmark | `ServeEngine.RunServe`：编排 + 采样 + 聚合 + 矩阵 × serve + `Rounds>=3` 门禁 |
| `internal/benchmark/mode.go` | benchmark | `EvalMode` / `ResolveEvalMode`（三重条件判定 + 五种 reason，**F-补1**） |
| `internal/benchmark/no_domain_words_test.go` | benchmark | **零领域词汇守卫测试**（见 C9，含自检用例） |
| `internal/optimizer/no_domain_words_test.go` | optimizer | 同上（optimizer 也属核心层） |
| `cmd/rsi-loadgen/main.go` | cmd | 内置压测器（stdout 输出 `RSI_LOAD_RESULT:{...}`） |
| `bin/rsi-loadgen-{linux_amd64,linux_arm64,darwin_arm64}` + `bin/rsi-loadgen.sha256` | 产物 | 构建期交叉编译产出（`make build-loadgen`，可复现构建） |

## C2. 压测驱动契约（adapter 层，零领域词汇）

```go
package adapter

// LoadTarget 是「压测客户端要打的地址」以及它是怎么解析出来的。
//
// Mode 只用于排障与前端展示，平台不据它做分支决策。
type LoadTarget struct {
    // BaseURL 形如 "http://127.0.0.1:32796"（client=local 打 docker serve）、
    // "http://rsi-serve-js-4f2a1c8e:8080"（client 与 serve 同 docker 网络）、
    // "http://127.0.0.1:8080"（runtime 与 client 都在本机）。
    BaseURL string `json:"base_url"`
    // Host / Port 拆开供非 HTTP 协议（gRPC / 私有 TCP）使用。
    Host string `json:"host"`
    Port int    `json:"port"`
    // Mode 取值：local-loopback / docker-network / shared-netns / remote。
    Mode string `json:"mode"`
}

// LoadSpec 是一次压测请求里「平台负责的部分」（不含任何业务语义）。
type LoadSpec struct {
    // DurationSeconds 本窗口采样时长。
    DurationSeconds int
    // Concurrency 并发度（来自 Workload.Concurrency，0 = 由驱动自决）。
    Concurrency int
    // RequestRate 限速（req/s，0 = 不限速，来自 Workload.RequestRate）。
    RequestRate int
    // Target 已解析好的可达地址。
    Target LoadTarget
    // WorkDir 是客户端环境可见的工程目录（docker 下由执行层挂到 Env.WorkDir）。
    WorkDir string
}

// LoadPlan 是驱动交给平台的「在客户端环境执行的命令」。
type LoadPlan struct {
    // Command 以 sh -c 语义执行。docker 下命令里的路径必须由 EnvPath / MustEnvPath
    // 产出（容器内相对路径），绝不允许宿主绝对路径 —— 与 container-serve-design.md
    // Part F / Shared Knowledge 第 1 条同一条硬约束。
    Command string
    // EnvVars 追加 -e / export（形如 "K=V"）。
    EnvVars []string
    // Timeout 命令超时；0 表示由平台按 DurationSeconds 推导（Duration*3 + 30s）。
    Timeout time.Duration
    // Protocol 声明的输出协议版本，当前只支持 "rsi.load.v1"。
    Protocol string
}

// LoadReport 是一个采样窗口的指标（由平台解析客户端 stdout 得到）。
//
// 字段名即协议，客户端必须按此 JSON 结构输出一行：
//   RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":10,...}
type LoadReport struct {
    Schema          string             `json:"schema"`
    WindowSeconds   float64            `json:"window_seconds"`
    Requests        int64              `json:"requests"`
    Errors          int64              `json:"errors"`
    Throughput      float64            `json:"throughput"`   // 成功请求 / 秒
    ErrorRate       float64            `json:"error_rate"`   // errors / requests（0~1）
    LatencyMS       map[string]float64 `json:"latency_ms"`   // p50/p90/p95/p99/max/mean
    // Extra 是驱动自定义的补充指标（key 必须与 Manifest.Metrics[].Name 对齐），
    // 平台原样并入 Metrics，不解释语义。
    Extra map[string]float64 `json:"extra,omitempty"`
    // Error 非空表示本窗口在客户端侧失败（平台据此判窗口失败）。
    Error string `json:"error,omitempty"`
}

// LoadDriver 是「怎么在客户端环境发压 + 怎么判业务正确」的可选能力。
//
// 实现者：语言 / 领域 Adapter（本轮只需 js 与 http 通用驱动）。
// 不实现该接口的 Adapter 自动走 once 自测量路径（零回归）。
//
// ★ 强制契约（F3 裁决，必须有这段 godoc，不许删）：
//
//	serve 模式下平台**不会**调用 Adapter.ValidateCorrectness —— 它跑的是
//	once 语义（把程序整跑一次），测的不是长驻实例。因此 VerifyProbe 是
//	serve 模式下**唯一**的业务正确性判据，实现方必须在这里做它在
//	ValidateCorrectness 里本来会做的一切校验（只是对象从一次性进程的
//	stdout 换成长驻实例的响应体）。
//
//	平台只负责两件与领域无关的事：(a) 探针必须返回 2xx/3xx；
//	(b) 同参数连续两次请求的 body 必须字节完全相同。除此之外的语义
//	判断全部归实现方。
//
//	反例（禁止）：VerifyProbe 直接 return nil。这等于整体关掉 serve 模式的
//	正确性门禁，且平台无法察觉（零值语义就是「通过」）。Code review 必查。
type LoadDriver interface {
    // BuildLoadPlan 产出在客户端环境执行的命令。
    BuildLoadPlan(ctx *Context, spec LoadSpec) (*LoadPlan, error)

    // ProbePath 返回业务探针路径（正确性判定用；空字符串等价 "/"）。
    ProbePath(ctx *Context) string

    // VerifyProbe 校验一次探针响应；返回 nil 表示通过。
    //
    // 平台已保证「同一参数连续两次请求的 body 字节完全相同」，因此实现方
    // 只需要校验语义（例如响应里的自校验字段），确定性由平台负责。
    // 注意：这是 serve 模式**唯一**的正确性判据（见上方强制契约）。
    VerifyProbe(ctx *Context, body []byte) error
}

// LoadDriverOf 取适配器的压测驱动（未实现或返回 nil → (nil, false)）。
func LoadDriverOf(a Adapter, ctx *Context) (LoadDriver, bool)

// LowerIsBetterMap 从 Manifest 构造指标方向表（供 RunMatrix 聚合使用）。
//
// 这是 LowerIsBetter 的唯一来源（adapter/manifest.go:198），保证矩阵聚合
// 与前端展示用同一份声明，不各写一份。
func LowerIsBetterMap(m *Manifest) map[string]bool
```

## C3. 内置 HTTP 驱动

```go
package adapter

// HTTPLoadOptions 是通用 HTTP 压测的参数（零领域词汇：只有 method/path/header/body）。
type HTTPLoadOptions struct {
    Method  string            // 默认 GET
    Path    string            // 默认 "/"
    Headers map[string]string // 可选
    // BodyFile 是请求体文件（相对 WorkDir），为空表示无 body。
    // 需要 POST 负载的场景由 Adapter 在工程目录里准备该文件（或挂载），
    // 平台只负责把路径交给 rsi-loadgen。
    BodyFile string
    // ExpectStatus 期望状态码（0 = 2xx/3xx）。
    ExpectStatus int
}

type httpLoadDriver struct{ opt HTTPLoadOptions }

// NewHTTPLoadDriver 构造通用 HTTP 驱动；Adapter 里一行委托即可获得 serve 压测能力。
func NewHTTPLoadDriver(opt HTTPLoadOptions) LoadDriver

// BuildLoadPlan 拼出：
//   <loadgenBin> -url {{target.BaseURL}}{{path}} -method GET -duration 10
//                -concurrency 8 -rate 0 -proto rsi.load.v1
// loadgenBin 由平台按 client 环境（local 宿主架构 / docker 目标架构）决定，
// 通过 LoadSpec 无法感知，故由 eval_network.go 在命令前缀里注入占位符
// {{loadgen}}，本函数只负责业务参数。
```

## C4. 目标地址解析 + 窗口执行器

```go
package adapter

// ResolveLoadTarget 由 serve 句柄 + 客户端环境算出可达地址。
//
// 规则（与 Part B3 的结论一一对应）：
//   client 为 nil/local + serve 为 docker → 127.0.0.1:h.HostPort       （local-loopback）
//   client 为 nil/local + serve 为 local  → 127.0.0.1:h.Endpoint.port  （local-loopback）
//   client 为 docker    + serve 为 docker → h.Container.Name:port      （docker-network）
//   client 为 docker    + serve 为 local  → 错误（不可达，见 B3-E1b）
//   任一侧 remote                          → ErrRemoteUnsupported
func ResolveLoadTarget(h *ServeHandle, clientEnv *Environment) (LoadTarget, error)

// LoadWindowRequest 一次压测窗口的执行请求。
type LoadWindowRequest struct {
    // Env 客户端环境（nil = 平台本机）。
    Env *Environment
    // WorkDir 宿主工程目录（docker 下作为默认挂载源）。
    WorkDir string
    // Plan 由 LoadDriver.BuildLoadPlan 产出。
    Plan *LoadPlan
    // Target 用于把 {{loadgen}} / {{target}} 占位符替换成实际值。
    Target LoadTarget
    // NetworkOverride 非空时覆盖 Env.Network（平台注入任务专属网络名）。
    NetworkOverride string
}

// RunLoadWindow 在客户端环境执行一次压测窗口并解析指标。
//
// 语义：
//   - 用 Executor.Exec（每次一个新容器/新进程，零泄漏）；
//   - 只认最后一行 RSI_LOAD_RESULT: 前缀的 JSON；
//   - 协议缺失 / JSON 非法 / ExitCode != 0 → 返回 ErrLoadProtocol（带 stdout 末尾 2KB）。
func RunLoadWindow(ctx context.Context, req LoadWindowRequest) (*LoadReport, error)

// ErrLoadProtocol 客户端输出不符合 rsi.load.v1 协议。
var ErrLoadProtocol = errors.New("压测客户端输出不符合协议")
```

`ExecRequest` 需新增一个字段（`executor.go:9-28`）：

```go
type ExecRequest struct {
    // ... 既有字段 ...
    // NetworkOverride 非空时覆盖 Env.Network 的渲染值。
    //
    // 为什么需要它：压测客户端必须加入「任务专属」网络（rsi-eval-<task>），
    // 而网络名由平台在运行时生成，用户无法在 Environment.Network 里预先填写；
    // 直接改 Env 会污染用户配置对象（且可能被并发复用）。
    NetworkOverride string
}
```

## C5. 网络生命周期

```go
package adapter

// EvalNetwork 是一个任务专属的压测网络。
type EvalNetwork struct {
    Name string
}

// EnsureEvalNetwork 确保 <taskID> 对应的网络存在（幂等）。
//
// 命名：rsi-eval-<taskID 前 12 位，非法字符替换为 '-'，空则 'default'>。
// 实现：docker network inspect 成功即返回；失败才 docker network create。
func EnsureEvalNetwork(ctx context.Context, taskID string) (*EvalNetwork, error)

// Remove 删除网络（best effort：有容器连着时必然失败，只返回错误供调用方记 warn）。
func (n *EvalNetwork) Remove(ctx context.Context) error

// ReapEvalNetworks 回收孤儿网络（前缀 rsi-eval- + 无容器连接 + 创建时间超 TTL）。
func ReapEvalNetworks(ctx context.Context, ttl time.Duration) ([]string, error)
```

`ServeContainerSpec`（`container.go:213`）需新增一个字段，让 serve 容器加入评测网络：

```go
type ServeContainerSpec struct {
    // ... 既有字段 ...
    // NetworkOverride 非空时覆盖 Env.Network（serve 评测时注入任务专属网络）。
    // 仍受 validateServeContainerSpec 的 host / container: 禁令约束。
    NetworkOverride string
}
```

## C6. 资源采样

```go
package adapter

// ServeResourceSample 是 serve 容器在一个时间窗口内的资源消耗。
type ServeResourceSample struct {
    // CPUSeconds = Δcpu usage（秒）。
    CPUSeconds float64
    // CPUCores = CPUSeconds / 窗口秒数。
    CPUCores float64
    // MemCurrentBytes / MemPeakBytes 来自 cgroup memory.current / memory.peak。
    MemCurrentBytes int64
    MemPeakBytes    int64
    // Source 是有序降级链的落点（F4 裁决，见下）。
    //   "cgroup_v2"              → /sys/fs/cgroup/cpu.stat + memory.{current,peak}
    //   "cgroup_v1"              → /sys/fs/cgroup/cpuacct/cpuacct.usage(ns) + memory.max_usage_in_bytes
    //   "docker_stats_degraded"  → docker stats --no-stream（精度低，方向可用）
    //   "unavailable"            → 完全取不到，不产出资源指标
    Source string
    // Detail 是降级的原始错误（进事件流，便于用户定位是镜像问题还是权限问题）。
    Detail string
}

// 降级链是**有序**的，不允许跨级（F4 裁决）：
//
//   cgroup v2 → cgroup v1 → docker stats --no-stream → unavailable
//
// 理由：docker stats 精度差（Part B4 实测 CPUPerc 漂移 50pp），但比完全没有强；
// 从 cgroup 直接跳到 unavailable 会让本可出结果的候选全被约束判 INFEASIBLE。
//
// SampleServeResources 采样一次；起点由调用方在窗口开始前先采一次（返回快照句柄）。
// End 内部按 Source 决定用哪个计数器做差分（v1 的 cpuacct.usage 单位是 ns）。
func BeginServeResourceSample(ctx context.Context, h *ContainerHandle) (*ServeResourceSample, error)
func (s *ServeResourceSample) End(ctx context.Context, h *ContainerHandle) error
```

**必须配套的三条事件**（F4 裁决，由 `ServeEngine` emit，不是由 adapter 层 emit）：

| 时机 | 内容 | 级别 |
|---|---|---|
| 单个候选降级到 `docker_stats_degraded` | 「候选 X 的资源指标已降级为 docker stats（精度较低）：<Detail>」 | warn |
| 单候选 `unavailable` 且因约束被判 INFEASIBLE | 「候选 X 因资源指标不可得被判 INFEASIBLE（镜像无 cgroup 读取能力）：<约束名>」 | warn |
| 任务级：**> 50% 候选**因资源指标不可得被淘汰 | 「当前环境下资源约束可能不适用（N/M 个候选因资源指标不可得被淘汰），建议检查镜像是否支持 cgroup 读取，或调整 constraints」 | 显著提示，不中断任务 |

阈值 50% 的理由：低于它属正常噪声（个别镜像 / 个别窗口抖动）；高于它是**环境性缺陷**而非候选质量问题，此时用户最需要「别信这批约束」的明确信号。

`ContainerRuntime` 接口（`container.go:316-327`）需新增一个方法：

```go
type ContainerRuntime interface {
    // ... 既有 5 个方法 ...
    // ExecInServe 在 serve 容器内执行一条命令并返回合并输出。
    //
    // 用途：读取 cgroup 计数器（cat /sys/fs/cgroup/cpu.stat）。不用 docker stats 的
    // 理由见 serve-eval-design.md Part B4 的真机证据（CPUPerc 两次调用差 50 个百分点）。
    // 实现约束：超时 5s；容器不存在返回 ErrContainerGone（与 InspectServe 一致）。
    ExecInServe(ctx context.Context, h *ContainerHandle, cmd []string) (string, error)
}
```

## C7. serve 采样引擎（benchmark 层）

```go
package benchmark

// EvalMode 是候选评价的执行模式。
type EvalMode string

const (
    // EvalOnce 是被测程序自测量（既有路径，8 个适配器与 6 个 demo 走这里）。
    EvalOnce EvalMode = "once"
    // EvalServe 是平台在 client 环境独立发压（长驻稳态）。
    EvalServe EvalMode = "serve"
)

// ServeEvalSpec 是 serve 模式评价的编排参数。
type ServeEvalSpec struct {
    Workload Workload
    Spec     RunSpec
    // Rounds 是采样窗口数；**< 3 一律硬失败（返回 error），不静默提升**。
    //
    // 理由（A7）：evaluator.go:71 的 `Rounds < 3 → PROMISING` + engine.go:157-163
    // 只挑 ClassValid 进 Pareto ⇒ 窗口数 < 3 会让**所有**候选被判 PROMISING、
    // Pareto 全空、优化器白跑。静默提升到 3 会把配置错误藏起来（用户以为只跑了
    // 2 轮），因此这里是**门禁断言**：RunServe 入口处 if spec.Rounds < 3 { return error }。
    Rounds int
    // WarmupSeconds 预热时长（0 → max(Workload.WarmupSeconds, 3)；
    // 环境变量 RSI_SERVE_WARMUP 可覆盖，F6）。
    WarmupSeconds int
    // WindowSeconds 单窗口采样时长（0 → 8s；环境变量 RSI_SERVE_WINDOW 可覆盖，F6）。
    WindowSeconds int
    // ReuseServe 负载矩阵多 case 时是否复用同一个 serve 实例（默认 true）。
    ReuseServe bool
    // LoadMatrix 非 nil 时按矩阵执行（第一次真正驱动 RunMatrix）。
    LoadMatrix *LoadMatrix
    // TaskID 用于容器标签与网络命名（为空则拒绝执行：无法按任务回收）。
    TaskID string
}

// ServeRun 是 serve 模式评价的完整产出。
type ServeRun struct {
    // Result 供 optimizer.Evaluate 直接消费（Metrics / Correctness / Rounds 已就绪）。
    Result *BenchmarkResult
    // Matrix 是矩阵明细（未启用矩阵时 nil）。
    Matrix *MatrixResult
    // Summary 是编排元信息（窗口数、serve 复用次数、网络名、资源采样来源等）。
    Summary ServeRunSummary
}

type ServeRunSummary struct {
    ServeStarts   int               `json:"serve_starts"`
    Windows       int               `json:"windows"`
    FailedWindows int               `json:"failed_windows"`
    Network       string            `json:"network"`
    Target        adapter.LoadTarget `json:"target"`
    ResourceSrc   string            `json:"resource_source"`
    // Warnings 是「数据可信度」提示（如 client 未隔离、资源指标降级）。
    Warnings []string `json:"warnings,omitempty"`
}

// ServeEngine 执行 serve 模式评价。
type ServeEngine struct{ /* 无状态，可并发复用 */ }

func NewServeEngine() *ServeEngine

// RunServe 完整执行：网络 → 租约 → Start → 就绪 → 正确性前检 → 预热 → 采样 → 正确性后检 → Stop。
//
// 返回的 error 只表示基础设施错误（无法 Start / 无法创建网络 / 无法解析目标地址）；
// 正确性失败、单窗口失败、Stop 失败都通过 ServeRun 里的字段表达，不返回 error ——
// 与 RunBenchmark 的语义保持一致（benchmark.go:105）。
func (e *ServeEngine) RunServe(ctx context.Context, a adapter.Adapter, actx *adapter.Context, spec ServeEvalSpec) (*ServeRun, error)
```

## C8. 打分链路接线（optimizer / agent）

```go
// optimizer/engine.go
// ServeRunner 是 serve 模式候选评价的 seam（nil = 不启用 serve 模式）。
//
// 与既有 BenchRunner（engine.go:25）互斥：serve 模式会自己起客户端与容器，
// 不能走分布式分发（worker.JobSpec 不携带 Environments，见 Part A9）。
type ServeRunner interface {
    RunServe(ctx context.Context, actx *adapter.Context, spec benchmark.ServeEvalSpec) (*benchmark.ServeRun, error)
}

func (e *Engine) SetServeRunner(sr ServeRunner)
func (e *Engine) SetEvalMode(mode benchmark.EvalMode)

// runCandidate 的决策顺序（engine.go:55-60 的扩展）：
//   1. mode == serve && serveRunner != nil → RunServe
//   2. benchRunner != nil                  → 分布式分发（既有）
//   3. 否则                                 → RunBenchmark（既有）
```

```go
// agent/agent.go 同上：Runner.SetServeRunner / Runner.SetEvalMode，
// 且 runCandidate（agent.go:411）在 serve 模式下**必须**跳过 worker 分发分支。

// controlplane/runner.go
// 组装处（runner.go:500-545）新增：
//   mode, reason := benchmark.ResolveEvalMode(a, actx)
//   if mode == benchmark.EvalServe && workerDispatchEnabled {
//       // F-补1 第 4 种 reason：serve 评测不支持分布式，必须显式放弃分发。
//       // 禁止静默把 serve 请求丢给 worker —— 那会得到「worker 上没有 serve 容器」
//       // 的二次失败，排障成本极高。
//       mode, reason = benchmark.EvalOnce, "worker 分发已启用（serve 评测不支持分布式）"
//   }
//   if mode == benchmark.EvalServe {
//       eng.SetServeRunner(benchmark.NewServeEngine())
//       r.emit(..., "候选评价模式：serve 长驻（"+summary+"）")
//   } else {
//       r.emit(..., "候选评价模式：once 自测量（"+reason+"）")   // F-补1：必须带 reason
//   }
```

## C9. 零领域词汇守卫（把架构约束变成可执行断言）

`internal/benchmark/no_domain_words_test.go` + `internal/optimizer/no_domain_words_test.go`（同一套 helper，两份入口）：

```go
// 本测试把 AGENTS.md「RSI Core 不依赖 Pulsar / StarRocks 具体实现」变成可执行断言。
//
// 背景：serve-eval 引入压测后，最容易被顺手写进核心层的就是领域词汇。
// 一旦写进来，平台就从「通用调优平台」退化成一个 StarRocks 定制工具。
func TestBenchmarkPackageHasNoDomainWords(t *testing.T) {
    // 词表（F-补2 裁决后的定稿，比初版多 2 个词：seq_scan / buffer_pool）
    forbidden := []string{
        // 数据/查询域
        "query", "sql", "table", "row", "lookup", "scan", "join",
        "compaction", "partition", "column",
        "index_scan", "seq_scan", "buffer_pool",
        // 消息域
        "topic", "broker",
    }
    // 扫描该包内 *.go（跳过 *_test.go 与本文件）的「标识符 + 字符串字面量 + 注释」
    // 扫描范围必须包含注释：注释里写 "StarRocks 的 compaction" 同样违规——
    // 注释是下一个人的设计输入，它会把领域假设带进来。
    mustNotMatch(t, pkgDir, forbidden)
}

// 匹配规则（关键，避免误伤）：
//   - 大小写敏感：只匹配小写形式。`Rows` / `RowCount` 这类标识符不命中，
//     而 `row` / `rows_per_sec` 命中。
//   - 词边界：`\b<word>\b`，且把 `_` 视为边界分界（Go 标识符里 `foo_row_bar`
//     应命中 `row`，而 `arrow` 不应命中 `row`）。
//   - 白名单：对已知合法用法逐条加注释豁免（见下）。
//
// 已知白名单（必须逐条写明理由，不许整体关掉某个文件）：
//   - `matrix.Rows` —— 表格布局的行数，与数据库行无关；用 `Rows` 大写规避。
//   - `rowIndex` 若出现在 Mermaid/矩阵渲染辅助里 → 改名为 `lineIndex`（优先改名，不豁免）。
```

匹配规则之所以要这么细：`row` 是最容易误伤的词（`arrow`、`Rows`、`narrow`），但也是最能暴露「矩阵被写成数据库表」的词。**优先改名而不是加白名单**——白名单是最后手段，且每条必须有理由注释。

再补一条正向断言（防止「词表形同虚设」）：

```go
// TestDomainWordGuardCatchesRealViolation 自检：故意构造一段含 "compaction" 的文本，
// 断言 mustNotMatch 确实报错。没有这个自检，词表写错了也没人知道。
func TestDomainWordGuardCatchesRealViolation(t *testing.T) { ... }
```

---

## C10. 不变量（Invariants，实现与测试都必须遵守）

> 这一节是**断言清单**，不是建议。每条都对应一个可执行测试或代码里的显式校验，
> Code review 时逐条核对。

### C10-1（F8）serve 端口发布不变量

**`-p 127.0.0.1::<cport>` 必须始终存在，绝不允许因为「用了评测网络」就省掉端口发布。**

- 依据：`probeServeReady`（`container.go:1191-1203`）的 L2 探活唯一依赖 `h.HostPort > 0`；去掉端口发布会让就绪门禁退化成 L3 日志心跳判据（`container.go:1205-1212`），**等于废掉 PR #17 刚建好的就绪门禁**——而心跳型判据对 `Endpoint != nil` 的程序是更弱的判据（日志能刷不代表端口能接）。
- 与评测网络是否并存：E3b 已实测并存（同一容器既有 `--network rsi-eval-x` 又有 `-p 127.0.0.1::8080`，宿主 200 + 同网络 200）。
- 测试（T01 必须加）：
  ```go
  // 假 docker 断言参数含 `-p 127.0.0.1::<cport>`，且真机测试断言 HostPort > 0。
  func TestServeContainerAlwaysPublishesLoopbackPort(t *testing.T)
  func TestServeContainerHostPortPositive(t *testing.T) // RSI_REAL_DOCKER 门禁
  ```

### C10-2（A7）采样窗口数不变量

**`Rounds >= 3`，不满足时 `RunServe` 入口直接返回 error（不静默提升）。**

- 依据：`evaluator.go:71` 的 `Rounds < 3 → PROMISING` + `engine.go:157-163` 只挑 `ClassValid` 进 Pareto ⇒ 窗口 < 3 时**所有候选 PROMISING、Pareto 全空、优化器白跑**。
- 测试（T02 必须加）：`TestRunServeRejectsLessThanThreeRounds`（断言 `spec.Rounds=2` 返回 error 且错误信息里出现「至少 3 个采样窗口」与 Pareto 后果说明）。

### C10-3 serve 生命周期单收口不变量

**`StartServe` 成功后必须立刻 `defer StopServe`；禁止在 serve 路径里出现第二套 ctx watcher / 清理逻辑。**

- 依据：三层防泄漏已在 `container.go`（L1 ctx watcher `:387-395` / L2 StopServe `:415` / L3 ReapServe `:528`）；再造一套等于把同样的边界条件再错一次（`serve_target.go:17-19` 的原始论证）。
- Code review 检查点：serve 相关新增文件里不得出现 `context.Watch` / 自定义 `done` channel / `StopServe` 之外的清理分支。

### C10-4 任务专属网络不变量

**网络名必须含 taskID（`rsi-eval-<taskID>`），绝不允许全局共用一个固定网络名。**

- 依据：E4 实测「不同网络不可达」反过来说明「同网络可达」。全局共用会让并发任务的压测客户端互相解析到对方的 serve 容器，产生跨任务数据污染（且表现为「延迟莫名变好」，最难排查）。
- 测试：`TestEnsureEvalNetworkIsTaskScoped`（两个不同 taskID 得到不同网络名）。

### C10-5 宿主二进制不入容器不变量

**任何要在 client 容器内执行的平台自带二进制，必须是目标平台（OS/ARCH）产物，禁止把宿主二进制挂进容器。**

- 依据：本机宿主 darwin/arm64，linux 容器里执行宿主二进制得到 `exec format error`。
- 测试：`TestLoadgenArtifactMatchesClientPlatform`（构造 linux/amd64 client 环境，断言选中的产物是 `rsi-loadgen-linux_amd64` 而非 darwin）。

---

# Part D 任务分解

## D1. 依赖包

```
- 无新增第三方依赖
  理由：HTTP 压测、分位统计、cgroup 读取全部用标准库（net/http、sort、os/exec）；
  rsi-loadgen 也只依赖标准库；容器资源走 docker CLI + /sys/fs/cgroup 文件。
```

现有依赖不变：`golang.org/x/sys`（已在用 `syscall`）、`gin-gonic`、`gorm`。

## D2. 任务表（5 个，按依赖排序）

| ID | 任务 | 源文件（新建/修改） | 依赖 | 优先级 |
|---|---|---|---|---|
| **T01** | **adapter 层压测基础设施**：驱动契约 + 目标地址解析 + 任务专属 docker 网络 + 窗口执行器 + 协议解析 + cgroup 资源采样 + `ExecInServe` + serve 租约 + 网络/统计的假 docker 单测 | 新建 `internal/adapter/load_driver.go`、`internal/adapter/eval_network.go`、`internal/adapter/container_stats.go`、`internal/adapter/serve_lease.go`、`internal/adapter/load_driver_test.go`、`internal/adapter/eval_network_test.go`、`internal/adapter/container_stats_test.go`；修改 `internal/adapter/container.go`（`ServeContainerSpec.NetworkOverride` + `ContainerRuntime.ExecInServe`）、`internal/adapter/executor.go`（`ExecRequest.NetworkOverride`）、`internal/adapter/executor_docker.go`（网络覆盖渲染）、`internal/adapter/manifest.go`（`LowerIsBetterMap`） | — | P0 |
| **T02** | **benchmark 层 serve 采样引擎**：`ServeEngine.RunServe`（就绪→正确性前后检→预热→N 窗口→聚合）+ `serveCaseRunner`（首次真正驱动 `RunMatrix`）+ `EvalMode/ResolveEvalMode`（含 F-补1 的五种 reason）+ **`Rounds>=3` 门禁断言（C10-2）** + **零领域词汇守卫 + 自检用例（C9）** | 新建 `internal/benchmark/serve_benchmark.go`、`internal/benchmark/mode.go`、`internal/benchmark/serve_benchmark_test.go`、`internal/benchmark/mode_test.go`、`internal/benchmark/no_domain_words_test.go`、`internal/optimizer/no_domain_words_test.go`；不改 `benchmark.go`（`RunBenchmark` 零改动） | T01 | P0 |
| **T03** | **任务流接线**：`optimizer.Engine` / `agent.Runner` 的 serve 模式接入（含 worker 分发互斥 + F-补1 事件）+ `controlplane.Runner` 组装与事件 + **F-补4 三条资源降级事件与 50% 告警** + 网络/租约的生命周期收口 + 内置程序 `js-serve-demo`（含 `LoadDriver` 实现，`VerifyProbe` 必须做真实语义校验——F-补3 反例必查） | 修改 `internal/optimizer/engine.go`、`internal/agent/agent.go`、`internal/controlplane/runner.go`、`internal/controlplane/programs.go`、`internal/adapter/jsadapter/jsadapter.go`（`LoadDriver` 委托）；新建 `internal/optimizer/engine_serve_test.go`、`internal/agent/agent_serve_test.go`、`internal/controlplane/runner_serve_eval_test.go` | T01, T02 | P0 |
| **T04** | **内置压测器 `rsi-loadgen`**：并发/限速/时长/预热 + 延迟直方图分位 + 错误率 + `RSI_LOAD_RESULT:` 协议输出 + **`Makefile` 可复现交叉编译（`-trimpath -buildvcs=false -ldflags="-s -w -buildid="`）三平台产物 + `rsi-loadgen.sha256` 校验（F-补5）** + 按 client 环境平台选产物并只读挂载 + 缺失/校验失败时降级到 Adapter 自带命令并 emit 事件 | 新建 `cmd/rsi-loadgen/main.go`、`cmd/rsi-loadgen/loadgen_test.go`、`internal/adapter/loadgen_artifact.go`、`internal/adapter/loadgen_artifact_test.go`；修改 `internal/adapter/http_load_driver.go`（拼装 `{{loadgen}}` 占位）、`Makefile` | T01（可与 T02 并行） | P1 |
| **T05** | **真机验证 + 回归**：serve+client 隔离压测端到端（js-serve-demo）+ 客户端/服务端网络可达矩阵（docker×docker / docker×local / local×docker 拒绝）+ **Linux 实机用例（F7，本机跑不了则在验收报告显式写「待 CI/Linux 补充」，不许假装验证过）** + 负载矩阵×serve（复用 vs 重启）+ 失败路径矩阵逐项 + **C10 五条不变量的测试** + 8 适配器 once 零回归 + 文档/验收记录 | 新建 `internal/benchmark/serve_benchmark_real_test.go`（`RSI_REAL_DOCKER` 门禁）、`internal/adapter/eval_network_real_test.go`、`docs/archive/acceptance/serve-eval-verification.md` | T02, T03, T04 | P0 |

## D3. 依赖图

```mermaid
graph LR
  T01["T01 adapter 压测基础设施<br/>驱动契约/网络/执行/资源采样"]
  T02["T02 benchmark serve 采样引擎<br/>ServeEngine + RunMatrix runner"]
  T03["T03 任务流接线<br/>optimizer + agent + controlplane + js-serve-demo"]
  T04["T04 内置 rsi-loadgen<br/>多架构产物"]
  T05["T05 真机验证 + 零回归"]

  T01 --> T02
  T01 --> T04
  T02 --> T03
  T04 --> T03
  T02 --> T05
  T03 --> T05
  T04 --> T05
```

## D4. Shared Knowledge（给工程师）

1. **所有命令必须带 `CGO_ENABLED=0`**：`export PATH="$HOME/rsi-toolchain/go/bin:$PATH" GOTOOLCHAIN=local CGO_ENABLED=0 GOPROXY=https://goproxy.cn,direct`。本机 `CGO_ENABLED=1` 会 `dyld: missing LC_UUID`（本机 clang 签名问题）。
2. **`internal/benchmark` 与 `internal/optimizer` 零领域词汇**：禁止 `query`/`sql`/`table`/`row`/`lookup`/`scan`/`join`/`compaction`/`partition`/`column`/`index_scan`/`seq_scan`/`buffer_pool`/`topic`/`broker`。T02 的守卫测试会让违规直接 CI 红。匹配规则见 C9（大小写敏感 + `_` 视为词边界；`row` 易误伤，**优先改名而非加白名单**）。
3. **容器内命令里绝不出现宿主绝对路径**：一律 `adapter.EnvPath` / `adapter.MustEnvPath`（`pathmap.go`）。压测命令同样受此约束（这是 `container-serve-design.md` Shared Knowledge 第 1 条的延伸）。
4. **serve 生命周期只有一个收口点**：`StartServe` 成功后立刻 `defer StopServe`。禁止写第二套 ctx watcher / 清理逻辑（三层防泄漏已在 `container.go`，见 C10-3）。
5. **容器内监听必须 `0.0.0.0`**：`adapter.ContainerListenAddr`（`container.go:204`）；宿主发布一律 `-p 127.0.0.1::<cport>`。**这条是 F8 不变量（C10-1）：即使用评测网络，端口发布也不许省**——`probeServeReady` 的 L2 判据唯一依赖它。新增的 serve 网络方案**不允许**改成 `-p 0.0.0.0`（Part B3 已实测拒绝）。
6. **`docker stats --no-stream` 的 CPUPerc 不可用于打分**（实测漂移 50 个百分点）。资源指标走 cgroup 计数器差分，**降级链必须逐级下降**（v2 → v1 → docker stats → 无，F-补4），落点写进 `ServeResourceSample.Source` / `ServeRunSummary.ResourceSrc`。
7. **测试手法**：假 docker = `RSI_DOCKER_BIN` + `RSI_FAKE_DOCKER_LOG`（`internal/agent/serve_gc_test.go:61`、`rustadapter/serve_container_test.go:15`；断言参数拼装落盘内容）；真机 = `RSI_REAL_DOCKER=1` + `RSI_REAL_DOCKER_IMAGE*`（`agent/concurrency_docker_test.go:56`）。
8. **`Rounds` 必须 ≥ 3，且是门禁断言不是注释**（`evaluator.go:71` + `engine.go:157-163`，见 A7 / C10-2）：`RunServe` 入口 `if spec.Rounds < 3 { return error }`。任何把窗口数降到 1~2 的「优化」都会让 Pareto 全空、优化器白跑。
9. **分布式 worker 不支持 serve 模式**（`worker/job.go:32-48` 无 `Environments`）：serve 模式必须强制进程内执行，并 emit F-补1 的第 4 种 reason（`worker 分发已启用（serve 评测不支持分布式）`）。**禁止静默把 serve 请求丢给 worker**——那会得到一个「worker 上没有 serve 容器」的二次失败。
10. **网络必须按任务隔离**：`rsi-eval-<taskID>`（C10-4）。全局共用网络会让并发任务的压测客户端互相解析到对方的 serve（E4 反向推论）。
11. **`Exec` 每次一个新容器**：不要为了「省启动开销」改成常驻客户端——那等于再造一套 serve 生命周期（泄漏面 ×2）。
12. **`CaseResult.MetricStats` 字段一直空着**（`load_matrix_runner.go:16`），本轮首次填充；注意 `MatrixResult.Aggregate` 进 `BenchmarkResult.Metrics` 时 `Values` 只有 1 个元素，`Mean` 不等于「多轮均值」，要在注释里写清。
13. **serve 模式下 `VerifyProbe` 是唯一的正确性判据**（F-补3）：不要指望平台还跑 `ValidateCorrectness`。`return nil` 的空实现等于关掉门禁，Code review 必查。
14. **采样参数走环境变量覆盖**（F6）：`RSI_SERVE_WARMUP` / `RSI_SERVE_WINDOW`，风格对齐 `RSI_SERVE_READY_TIMEOUT`（`container.go:84`）：非法值回落默认 + log 一次 warn，不 panic。
15. **平台自带二进制入容器必须匹配目标平台**（C10-5）：本机 darwin/arm64，linux 容器里跑宿主二进制得到 `exec format error`。`rsi-loadgen` 必须按 client 平台选产物 + sha256 校验（F-补5）。

---

# Part E 明确不做什么

| 项 | 原因 |
|---|---|
| **global-p99（跨窗口合并的真实分位）** | 需要客户端输出直方图并在平台合并；本轮用「窗口 p99 的均值」近似，偏差方向一致（不会把变差的候选算好）。留给后续。 |
| **`lowerIsBetter` 之外的方向表达** | `goal.Minimize` 语义已足够；引入 schema 驱动方向会要求改动 `evaluator.go` 与前端，收益小于风险。 |
| **`regressionThreshold`（30%）按指标类型分化** | `evaluator.go:22` 的常量是既有设计（MVP 阶段），serve 指标接入后可能偏松（p99 抖动 30% 是常态）。属于独立的「评价阈值」课题，不在本轮。 |
| **分布式 worker 携带 `Environments` 跑 serve** | `worker.JobSpec` 无该字段（A9）；改造涉及 worker 协议版本兼容，独立课题。本轮显式回退 + 告警。 |
| **跨进程 serve 租约（文件锁 / Redis）** | 跨实例同 workDir 冲突的正确行为是**失败并告知**（Part B6），不是排队。排队会把一轮优化挂到几十小时。 |
| **多容器编排（compose / k8s）作被测系统** | 现有 serve 只覆盖单容器。`DeployType=cluster` 的场景留后续。 |
| **`remote` 环境的 client / serve** | 与既有语义一致：显式拒绝（`executor.go:79-80`、`serve_target.go:105`）。 |
| **非 HTTP 协议的通用驱动** | 只提供 HTTP 内置驱动；gRPC / 私有协议由领域 Adapter 自带命令实现（架构上已留好口子）。 |
| **孤儿网络的全量 GC daemon** | 只在「进程启动」与「任务结束」两个既有钩子上顺手回收（与 `ReapServe` 同策略），不做独立 daemon。 |
| **前端新增「serve 评价」专属页面** | 指标通过既有 `BenchmarkResult.Metrics` 通路展示；`ServeRunSummary` 先只进事件流与 `Result.Data`。前端改造独立排期。 |
| **改 `RunBenchmark` 内部流程** | `benchmark.go:106` 一行不改（8 适配器 + 6 demo 的零回归底线）。serve 走新函数 `ServeEngine.RunServe`。 |

---

# Part F 拍板结论（已定）

> 原先的 8 条待确认假设已全部由 team-lead 裁决。**下表「裁决」列即实现依据**，
> 「落地」列指明该决策在哪一节 / 哪个任务里执行——避免设计与实现脱节。
> 有 4 条（F1/F4/F5/F6）带**追加要求**，写在表后的 F-补 小节里，属强制项。

| # | 议题 | 裁决 | 落地 |
|---|---|---|---|
| **F1** | 模式选择机制 | ✅ **同意：能力声明 + 三重条件自动判定，不新增 `eval_mode` 配置项**。理由：加配置项要动 DB migration + DTO + 前端 + 内置项，收益不成比例。**追加要求**：判定为 once 时必须 emit 明确原因事件（见 F-补1）。 | Part B7、C8、T03 |
| **F2** | 真机验证载体 | ✅ **同意：新增独立程序 `js-serve-demo`**（复用 `examples/js-demo` 源码，独立 program ID），不动 `js-demo`——它是 4 个 demo 验证脚本与多条验收断言的基准，改它会连带一堆回归。 | Part B7、T03、T05 |
| **F3** | serve 下的正确性语义 | ✅ **不加 `RequireFullCorrectness()` 保底开关**。理由：那是「看起来安全、实际给了绕过路径」的设计——一旦存在，Adapter 作者会倾向返回 true 图省事。正确做法是**把契约讲清楚**（见 F-补3，对 Adapter 作者是强制要求）。 | Part B5、C2 godoc、T03 |
| **F4** | 资源指标缺失 | ✅ **保守语义接受**（宁可淘汰，不用假数据背书），但必须配**显式事件 + 有序降级链 + 覆盖率告警**（见 F-补4）。 | Part C6、T01、T03 |
| **F5** | `rsi-loadgen` 分发 | ✅ **允许随平台分发二进制，T04 保持 P1**。三个目标平台体积可控，没有它默认体验会差很多。**追加要求**：可复现构建 + sha256 校验 + 缺失降级（见 F-补5）。 | T04 |
| **F6** | 采样时长参数 | ✅ **参数调小一档**：预热下限 5s→**3s**、窗口默认 10s→**8s**、窗口数 `max(Rounds,3)`。单候选 ≈ 3 + 8×3 = **27s**，`MaxExperiments=20` 多约 9 分钟。**追加要求**：`RSI_SERVE_WARMUP` / `RSI_SERVE_WINDOW` 可覆盖（同 `RSI_SERVE_READY_TIMEOUT` 风格）。 | Part B4、C7、T02 |
| **F7** | 证据边界 | ✅ **接受证据边界，T05 必须补 Linux 实机用例**；本机跑不了就在验收报告里显式写「该用例待 CI/Linux 环境补充」，**不许假装验证过**。 | T05、验收报告 |
| **F8** | 端口发布不变量 | ✅ **严格同意**：`-p 127.0.0.1::<cport>` 绝不去掉——`probeServeReady` 的 L2 探活唯一依赖它，去掉就退化成日志心跳判据，等于废掉 PR #17 刚建好的就绪门禁。**要求写成不变量 + 加测试断言 `HostPort > 0`**。 | Part C10（新增不变量章节）、T01 |

---

## F-补1（F1 追加）：once 判定的可观测性

三重条件不满足时必须 emit 一条事件说明**具体是哪一条不满足**，否则用户配了 docker 环境却没走 serve，无从判断是「能力缺失」还是「配置没生效」：

```
事件（role=experiment, type=status, stage=EVALUATING）：
「程序 <id> 未走 serve 评测（原因：<reason>），已回退 once 自测量」
```

`reason` 必须来自 `ResolveEvalMode`（`benchmark/mode.go`）的返回值，四种取值互斥且可读：

| reason | 含义 | 用户该怎么修 |
|---|---|---|
| `adapter 未声明 LoadDriver` | Adapter 无压测能力 | 换适配器 / 给适配器实现 `LoadDriver` |
| `serve 未声明端口（心跳型 serve 无法被外部打）` | 无 `ServeEndpoint` | 给 Adapter 实现 `ServeExposer` |
| `runtime 未配置 docker 环境` | 跑在本机，没有长驻实例 | 配 `environments.runtime.kind=docker` |
| `worker 分发已启用（serve 评测不支持分布式）` | 与 A9 冲突 | 关闭 worker 分发，或接受 once |

⚠️ 第 4 条容易被忽略：`ResolveEvalMode` 通过但 `benchRunner`/worker 可用时，serve 模式必须**主动放弃分发**并 emit 该 reason —— 静默把 serve 请求丢给 worker 会得到一个「worker 上没有 serve 容器」的二次失败，排障成本极高。

## F-补2（team-lead 追加）：零领域词汇守卫升级为 CI 断言（放 T02）

原设计只把「零领域词汇」当约定；裁决要求**变成可执行断言**，并明确匹配规则以免误伤。

**词表（定稿，比初版多 2 个词：`seq_scan` / `buffer_pool`）**

| 类别 | 词 |
|---|---|
| 数据/查询域 | `query` `sql` `table` `row` `lookup` `scan` `join` `compaction` `partition` `column` `index_scan` `seq_scan` `buffer_pool` |
| 消息域 | `topic` `broker` |

**扫描范围**：`internal/benchmark/*.go` 与 `internal/optimizer/*.go`（跳过 `_test.go` 与被扫描文件自身）。
**扫描对象**：标识符 + 字符串字面量 + **注释**。注释必须扫——注释写「StarRocks 的 compaction 有变化」同样违规，因为注释是下一个人的设计输入，会把领域假设带进来。

**匹配规则（关键，避免误伤）**

| 规则 | 说明 |
|---|---|
| 大小写敏感 | 只匹配小写形式。`Rows` / `RowCount` 不命中；`row` / `rows_per_sec` 命中 |
| 词边界 | `\b<word>\b`，且把 `_` 视为边界分界：`foo_row_bar` 命中 `row`，`arrow` 不命中 `row` |
| 白名单 | 每条必须写明理由注释，**不许整体关掉某个文件**；优先**改名**而不是豁免（例如 `rowIndex` → `lineIndex`） |

**自检用例（必需）**：`TestDomainWordGuardCatchesRealViolation` —— 构造一段含 `compaction` 的文本，断言守卫确实报错。没有它，词表写错了也没人知道（守卫会「永远绿」）。

落地：T02 的两个 `no_domain_words_test.go`；细则见 C9。

## F-补3（F3 追加）：对 Adapter 作者的强制契约

> 这一条要**原文写进 `LoadDriver` 接口的 godoc**（`internal/adapter/load_driver.go`），并在 `container-serve-design.md` Part F 的 serve 契约清单里同步一条。

**serve 模式下平台不会调用 `adapter.ValidateCorrectness`。** 因此：

1. `VerifyProbe` **不是**「检查状态码」的形式化钩子，而是 serve 模式下**唯一**的业务正确性判据。Adapter 作者必须在里面做自己认为必要的一切校验——等价于原来在 `ValidateCorrectness` 里做的事，只是对象从「一次性进程的 stdout」换成「长驻实例的 HTTP 响应体」。
2. 平台侧只负责两件与领域无关的事：**（a）探针必须返回 2xx/3xx；（b）同参数连续两次请求的 body 必须字节完全相同**（确定性）。除此之外的语义判断全部归 Adapter。
3. 若某 Adapter 的正确性校验天然无法通过单次响应体表达（例如「需要全量比对」），它应在 `VerifyProbe` 里实现一个**轻量代理判据**（如响应里附带的 `checksum` / `row_count` / `version` 字段），而不是要求平台为它跑一次 once 语义的全量校验。
4. **反例（必须避免）**：`func (d *driver) VerifyProbe(ctx, body) error { return nil }` —— 这等于把 serve 模式的正确性门禁整体关掉，且平台无法察觉（因为零值语义是「通过」）。T03 的 code review 要专门查这一点。

## F-补4（F4 追加）：有序降级链 + 三条事件

**降级链必须逐级下降，不允许跨级**：

```
cgroup v2（cpu.stat / memory.current / memory.peak）
  ↓ 读失败（exec 无 /sys/fs/cgroup 或目录结构不符）
cgroup v1（cpuacct.usage / memory.max_usage_in_bytes）
  ↓ 读失败
docker stats --no-stream（CPUPerc / MemUsage）→ ResourceSrc="docker_stats_degraded"
  ↓ 仍失败
不产出资源指标 → ResourceSrc="unavailable"
```

理由：`docker stats` 精度差（Part B4 实测漂移 50pp），但**比完全没有强**——至少方向性可用；而直接从 cgroup 跳到「无指标」会让本来能出结果的候选全被淘汰。

**三条必须 emit 的事件**：

| 时机 | 事件内容 | 级别 |
|---|---|---|
| 单个候选降级到 `docker_stats_degraded` | 「候选 X 的资源指标已降级为 docker stats（精度较低）：<原始错误>」 | warn |
| 单个候选 `unavailable` 且候选因约束判 INFEASIBLE | 「候选 X 因资源指标不可得被判 INFEASIBLE（镜像无 cgroup 读取能力）：<约束名>」 | warn |
| 任务级：**超过 50% 候选**因资源指标不可得被淘汰 | 「当前环境下资源约束可能不适用（N/M 个候选因资源指标不可得被淘汰），建议检查镜像是否支持 cgroup 读取，或调整 `constraints`」 | error 级提示（不中断任务） |

第 3 条的阈值定为 50%：低于它属正常噪声（个别镜像 / 个别窗口抖动），高于它说明是**环境性缺陷**而不是候选质量问题，此时用户最需要的是「别信这批约束」的明确信号。

## F-补5（F5 追加）：可复现构建 + sha256 + 缺失降级

| 要求 | 具体做法 |
|---|---|
| **可复现构建** | `CGO_ENABLED=0 GOOS=<os> GOARCH=<arch> go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" ./cmd/rsi-loadgen`；`Makefile` 里把完整命令写清（不许用 `@` 隐藏），三平台循环产出 `bin/rsi-loadgen-<os>_<arch>` |
| **sha256 校验** | 构建后把 `sha256sum` 写进 `bin/rsi-loadgen.sha256`（随产物一起提交/分发）；运行期在挂载进容器**之前**校验，不一致直接拒绝执行并返回可操作错误「loadgen 二进制完整性校验失败（期望 X，实际 Y），可能是产物被替换或构建未更新」 |
| **缺失降级** | 二进制不存在 / 校验失败 / 目标平台无对应产物 → 降级到 S1「Adapter 自带脚本」路径；若 Adapter 也未提供命令，则该程序 serve 模式不可用（`ResolveEvalMode` 返回第 5 种 reason：`压测客户端不可用（loadgen 缺失且 Adapter 未提供命令）`），emit 事件说明降级原因 |
| **平台选择** | 默认 `linux/arm64`（与本机 OrbStack aarch64 一致）；`RSI_LOADGEN_PLATFORM` 可覆盖；`darwin_arm64` 仅用于 client=local 的宿主路径 |

## F-补6（F6 追加）：生效参数表（替换 Part B4 的原值）

| 参数 | 原值 | **定稿值** | 覆盖方式 |
|---|---|---|---|
| 预热下限 | 5s | **3s** | `RSI_SERVE_WARMUP`（秒，0 = 用程序声明的 `warmup_seconds`） |
| 窗口时长 | 10s | **8s** | `RSI_SERVE_WINDOW`（秒） |
| 窗口数 | `max(Rounds,3)` | `max(Rounds,3)`（**不变，A7 硬门槛**） | 跟随 `Rounds`（`request.rounds`） |
| 单候选估算 | 40~50s | **≈27s**（3 + 8×3） | — |
| `MaxExperiments=20` 增量 | 15min | **≈9min** | — |

环境变量的读取风格与 `serveReadyTimeoutDefault`（`container.go:84` 读 `RSI_SERVE_READY_TIMEOUT`）保持一致：**非法值/负数一律回落默认值并 log 一次 warn，不 panic**。

---

## 附：对既有文档的修订（已执行 / 待执行）

| # | 项 | 状态 |
|---|---|---|
| 1 | `docs/design/container-serve-design.md` Part E 第 1 条「serve 是否要参与优化打分？假设：不参与」→ 加交叉引用「已被 `serve-eval-design.md` 推翻」 | ✅ 本次已加 |
| 2 | 同文件 Part D 第 2 条「client 角色真正执行（压测客户端进程/容器）」从「超出范围」移出，由本设计承接 | ✅ 本次已加 |
| 3 | `AGENTS.md`「测试优先」：把 `no_domain_words_test.go` 写进规则，让「零领域词汇」从约定变成 CI 断言 | ⏳ 待 T02 落地后补（避免规则先于能力） |
