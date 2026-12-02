# T5 容器 serve 模式详细设计（Docker 环境层最后一块拼图）

> 作者：高见远（架构师） · 分支：`feature/container-serve`（基于 main `8666581`）
> 状态：**可直接作为实现规格**（含函数签名、字段名、file:line 证据、验证命令）
> 范围：让四个语言适配器的 `Start`/`Stop`/`HealthCheck`（serve 长驻模式）在 `runtime.kind=docker` 下真正可用，而不是显式拒绝。

---

## Part A 现状取证

### A1. 契约与调用方：serve 目前是「无人调用的能力」

| 事实 | 证据 |
|---|---|
| `Start/Stop/HealthCheck` 在 `Adapter` 接口里 | `internal/adapter/sdk.go:27,30,33` |
| **生产代码里没有任何调用方**（只有测试调用） | `grep -rn "\.Start(ctx" internal cmd` → 仅 `*_test.go`；`internal/benchmark/benchmark.go:123,137,143,163` 只调 `ValidateCorrectness`/`Benchmark`；`internal/agent/agent.go` 与 `internal/optimizer/engine.go` 也不调 |
| `ProgramType: "service"` 只是注册表元数据 | `internal/controlplane/programs.go:151-169` |
| `WarmupSeconds` 只触发一次 `a.Benchmark(actx)`（一次性执行，与 serve 无关） | `internal/benchmark/benchmark.go:136-138` |

**推论（对 T5 有决定性影响）**：本轮不可能靠「任务流」验证 serve，必须**直接在适配器层做真机验证**（见 §6）。把 Start 接进任务流属于范围外（§8）。

### A2. 四个适配器的 serve 现状

| 适配器 | Start 拒绝点 | local 启动方式 | serve 实际跑什么 | 监听端口 |
|---|---|---|---|---|
| JS | `jsadapter/jsadapter.go:166` → `serveRejection` (`:284-297`) | `startProcess`（`tool.go:62`，`Setpgid`） | `node <v8flags> ./index.js ...` —— 但 `runExtras` 在 serve 时**故意不传 `--mode`**（`run.go:246`） | ❌ 无 |
| PHP | `phpadapter/phpadapter.go:240` → `serveRejection` (`:373-386`) | 同上 | builtin：`php -S 127.0.0.1:8080 -t <docroot> [router]`（`run.go:197-213`）；fpm：`php-fpm -F -y <宿主临时 pool>`（`run.go:183-196`） | ✅ builtin / fpm |
| Rust | `rustadapter/rustadapter.go:318-320`（`NeedsContainerPaths`） | `exec.Command` + `Setpgid`（`:333`） | `./target/release/rust-demo --mode=serve ...`（`parameters.go:328`） | ❌ 无（心跳循环） |
| C# | `csharpadapter/csharpadapter.go:266-268` | 同上（`:279`） | `dotnet <app.dll> --mode=serve ...`（`csharpadapter.go:763`） | ❌ 无（心跳循环） |

### A3. 取证过程中发现的两个既存缺陷（T5 不修就会必然踩）

**D-1（阻塞性）JS serve 从未真正进入 serve 语义。**
`jsadapter/run.go:246` 的 `runExtras` 在 `mode == runModeServe` 时跳过 `--mode` 参数，而 `examples/js-demo/index.js:332` 只认 `--mode=serve`。因此 `Start` 拉起的 `node index.js` 走默认 `once`，跑完一次负载立刻退出（`index.js:337`）。容器化后表现为「容器 1 秒内变 Exited(0)，健康检查失败」——如果照搬 local 逻辑就得不出能用的实现。

**D-2（危险）local serve 的 HealthCheck 会把死进程报成 HEALTHY。**
`jsadapter.go:178-182` / `rustadapter.go:333-341` / `csharpadapter.go:279` / `phpadapter.go:255` 启动后**从不 `Wait()` 回收**，子进程退出后变僵尸；而 `HealthCheck` 用 `Signal(0)` 探活（`jsadapter.go:213`），**对僵尸进程返回 nil** → 报 HEALTHY。容器模式没有这个问题（状态由 docker daemon 持有），但 local 分支要顺手修（§4.3）。

### A4. Docker 执行层现状：一次性 vs 长驻的根本差异

| 现有能力 | 位置 | serve 能否复用 |
|---|---|---|
| `docker run --rm ... sh -c <cmd>`（一次性） | `executor_docker.go:29-34,136` | ❌ 执行完即退出，无生命周期 |
| `resolveMounts`（显式 Mounts + 隐式 workDir 挂载） | `:278-305` | ✅ 直接复用 |
| `dockerRunArgs`（挂载/`-w`/cpus/memory/network/env 拼装） | `:134-164` | ✅ 抽公共前缀复用 |
| `containerWorkDir` / `networkOf` / `mountSpec` / `trimFloat` | `:167,182,308,317` | ✅ 复用 |
| `validateWorkDirMounted`（`-w` 挂载一致性） | `:203-233` | ✅ 复用（先校验再起容器） |
| `cleanupContainer`（`docker rm -f`） | `:337` | ✅ stop 路径复用 |
| `randomSuffix` / `dockerBinary` / `runDocker` | `:325,349,447` | ✅ 复用 |
| `Environment` 结构 | `environment.go:59-71` | 无端口/无 serve 字段 → **本设计不加字段**（§4.1） |

---

## Part B 方案设计

### 1. 端口访问方案：容器内端口固定，宿主端口动态（已真机实测）

**推荐方案 A**：`docker run -d -p 127.0.0.1::<containerPort>`（宿主端口留空由 docker 分配）+ `docker port <name> <cport>/tcp` 查询实际端口。

本机实测（docker 29.8.2 / macOS，命令与输出原文）：

```
$ docker run -d --name rsi-probe-check -p 127.0.0.1::8080 node:20-alpine \
    node -e "require('http').createServer((q,s)=>s.end('ok')).listen(8080,'0.0.0.0')"
$ docker port rsi-probe-check 8080/tcp        → 127.0.0.1:32768
$ curl -s http://127.0.0.1:32768/            → ok
$ docker inspect -f '{{.State.Running}} {{.State.ExitCode}}' rsi-probe-check → true 0
```

**同一次实验顺带验证的关键约束**：容器内若绑 `127.0.0.1` 而不是 `0.0.0.0`：

```
$ docker run -d --name rsi-probe-lo -p 127.0.0.1::8081 node:20-alpine \
    node -e "require('http').createServer(...).listen(8081,'127.0.0.1')"
$ docker port rsi-probe-lo 8081/tcp          → 127.0.0.1:32769   ← 端口照样"发布成功"
$ curl -s http://127.0.0.1:32769/            → curl exit 52 (empty reply)  ← 但宿主连不上
```

→ **容器内监听地址必须是 `0.0.0.0`，否则宿主得到的是极易误导的「空回复」而非「连接被拒」。** 这一条必须写进代码（§4.1 `containerListenAddr`），并写进失败提示映射（§5）。

#### 方案对比（≥2）

| # | 方案 | 宿主端口 | 多实例并发 | macOS(Docker Desktop) | 需改 `Environment` | 安全 | 结论 |
|---|---|---|---|---|---|---|---|
| **A** | `-p 127.0.0.1::cport` 动态 + `docker port` 查询 | docker 分配（32768+） | ✅ 天然不冲突 | ✅ | ❌ 不需要 | ✅ 只绑 loopback | **采用** |
| B | `-p 127.0.0.1:hport:cport` 平台自行分配固定端口 | 平台端口池 | ⚠️ 需全局登记表 + 冲突重试 + 崩溃后残留端口回收（等于再造一套资源账本） | ✅ | ❌ | 中（端口可预测，易被扫描） | 不采用 |
| C | `--network host` | 直接用宿主端口 | ❌ 全实例抢同一端口 | ❌ **不生效**（host 是 Docker VM，非 macOS 宿主） | 不需要 | 差（暴露容器全部端口） | 拒绝 |
| D | 压测客户端进容器 `--network container:<serve容器>` | 无需映射 | ✅ | ✅ | 需要 client 执行能力 | 最好（端口不出宿主） | 记为后续方向（§8） |

**A 的额外好处**：容器内端口可以**恒定为各语言约定值**（js 8080、php `listen_port`），无需为用户暴露「端口」这个新参数——因为多个容器各占自己的 8080 不冲突，冲突只可能发生在宿主侧，而宿主侧由 docker 分配。

### 2. 容器生命周期管理

#### 2.1 命名与追踪（防泄漏）

```
容器名：rsi-serve-<programSlug>-<rand8>        // 复用 randomSuffix()，executor_docker.go:325
标签（docker label，全部小写点号）：
  rsi.managed=rsi                 // GC 过滤器主键
  rsi.role=serve                  // 与一次性 rsi-exec-* 区分
  rsi.serve_id=<uuid>             // 平台侧句柄 ID，便于日志关联
  rsi.program=<programID>
  rsi.task=<taskID>               // 可为空
  rsi.workdir_hash=<sha1 前 12 位 abs(workDir)>
  rsi.owner=<hostname>/<pid>      // 判断宿主平台进程是否还活着
  rsi.created_at=<unix>
```

**三层防泄漏**（缺一不可）：

| 层 | 触发 | 手段 |
|---|---|---|
| L1 即时 | 任务 ctx 取消（用户取消/超时） | `StartServe` 内起 watcher goroutine：`select { <-ctx.Done() → stopAndRemove ; <-done }`，与 `sandbox.go:94-101` 的进程组 watcher 同构 |
| L2 显式 | `Stop(ctx)` | `docker stop -t 5` → `docker rm -f`（幂等，`no such container` 视为成功） |
| L3 兜底 | 平台进程被 `kill -9` / 重启 | 孤儿 GC：`ReapServe`，过滤 `label=rsi.managed=rsi,label=rsi.role=serve`，判定 `owner` pid 不存活 **或** `created_at` 超 TTL（默认 6h）→ `docker rm -f`。时机：进程启动一次 + 每次任务结束一次（`controlplane` 已有的任务收尾钩子里挂，或 adapter 包 `init()` 起一次，二者取一，见 T02） |

#### 2.2 启动：`docker run -d`（不用 create+start）

- 理由：`docker create` + `docker start` 是两次 CLI 往返、两个失败点，而 `-d` 一条命令就拿到容器 ID，失败信息集中。
- **不用 `--rm`**：`--rm` 会在容器退出时立刻删除，导致失败诊断拿不到 `docker logs`（这正是 D-1 这类问题最需要的证据）。清理交给 L2/L3 显式 `docker rm -f`。
- 加 `--init`：让 PID1 是 docker-init，`sh -c` 下的 node/php/dotnet 才能收到并转发 SIGTERM（否则 `docker stop` 只能靠 5 秒后 SIGKILL，丢失优雅退出）。
- 参数模板（与 `dockerRunArgs:134` 同一套风格，抽公共前缀）：

```
docker run -d
  --name rsi-serve-<prog>-<rand>
  --init
  --label rsi.managed=rsi --label rsi.role=serve --label ...
  -v <hostWorkDir>:<containerWorkDir>[:ro]
  -w <containerWorkDir>
  --cpus <CPULimit> --memory <MemLimitMB>m
  --network bridge
  -p 127.0.0.1::<containerPort>            # 仅当 adapter 声明了端口
  -e <env.Env 键值>
  <Image>
  sh -c "<ContainerCommand>"                # 容器内相对路径，绝不含宿主绝对路径
```

#### 2.3 停止

```
docker stop -t 5 <name>     // 5s 优雅期（demo 都处理 SIGTERM：js index.js:296、php 默认、rust/csharp 靠 SIGKILL）
docker rm -f <name>         // 幂等；stop 已删除时返回非零，忽略
```
- 超时与失败：stop 7s + rm 20s（复用 `dockerCleanupTimeout`），任一失败只告警不阻塞 `Stop` 返回（清理是尽力而为，与 `cleanupContainer:337` 语义一致）。
- 进程组问题**不存在了**：容器就是边界，`docker rm -f` 连同其全部子进程一起消失——这正是容器 serve 比 local serve 更可靠的地方。

#### 2.4 多实例

| 维度 | 设计 |
|---|---|
| 容器名 | 随机后缀，天然唯一 |
| 宿主端口 | docker 动态分配，天然不冲突 |
| 适配器内句柄 | 把现有单槽字段（`a.proc` / `a.cmd`，`jsadapter.go:39`、`rustadapter.go:57`）换成 `serves map[string]*ServeHandle`，键 `serveKey(ctx) = programID + "|" + abs(workDir)`；锁沿用现有 `a.mu` |
| 语义 | 同 key 二次 `Start` → `FAILED:目标程序已在运行（请先 stop）`（保持现有行为）；不同 key 并行（不同程序 / 同程序不同工作目录） |

> 明确边界：**同一 programID 同一 workDir 的并发 serve 不支持**（会共享工程文件，语义上就是冲突）。真正多实例是在不同任务、不同候选副本上并发，键天然不同。

### 3. 健康探活

三级判定，按可用性降级：

| 级别 | 手段 | 适用 | 输出 |
|---|---|---|---|
| L1（必有） | `docker inspect -f '{{.State.Running}}|{{.State.ExitCode}}|{{.State.OOMKilled}}'` | 全部 | `Running=false` → UNHEALTHY + exit/oom 原因 |
| L2（优选） | HTTP `GET http://127.0.0.1:<hostPort><path>`，超时 2s，成功判 2xx/3xx | adapter 声明了 `ServeEndpoint`（js `/healthz`、php `/`） | 非 2xx → UNHEALTHY + 响应前 200 字节 |
| L3（兜底） | `docker logs --tail 40 --since 15s`，取最后一行可解析 JSON 且 `status=="running"` | 无端口的心跳型 serve（js/rust/csharp 的现成协议） | 15s 内无心跳 → UNHEALTHY（`detail=15s 内无心跳输出`） |

**Start 就绪门禁**（关键：没有它就会为「起不来的服务」产出成功结果）：
1. `docker run -d` 成功后轮询 `[L1] + [L2 或 L3]`，间隔 500ms；
2. 就绪超时默认 **30s**，可用环境变量 `RSI_SERVE_READY_TIMEOUT`（如 `45s`）覆盖（**不加 `Environment` 字段、不加 manifest 参数**，避免污染可调参数空间）；
3. 超时 → 抓 `docker logs --tail 100` → `StopServe` → 返回 `FAILED`，错误体 = 「容器启动后 Ns 内未就绪（container=<name>）：<最后 20 行日志>」；
4. 若容器在就绪前已退出 → 立即失败并给出 exit code + 日志（这是 D-1 那类缺陷的暴露点）。

### 4. 改造范围（精确到文件:函数）

#### 4.1 `Environment` 不改（关键决策）与端口来源

| 问题 | 决策 |
|---|---|
| 要不要加 `serve_ports` / `serve_endpoint` 字段？ | **不加**。`Environment` 是 DB/前端共享 DTO（`web/src/api/types.ts:47-64` 的 `ProgramEnvironment`，注意它连 `mounts` 都没映射，新增字段会被前端表单静默丢弃），加字段的连带成本（DB 迁移 + 前端表单 + 校验 `program_handler.go:392 validateEnvironments`）与收益不成比例 |
| 端口从哪来？ | 由适配器用**代码声明**：新增可选接口 `ServeExposer`，js 返回固定 8080（demo 约定），php 复用已有配置参数 `listen_port`（默认 8080，`phpadapter/manifest.go:85,231`） |
| 宿主端口从哪来？ | docker 动态分配 + `docker port` 查询（§1） |

```go
// internal/adapter/container.go（新增）

// ServeEndpoint 描述 serve 容器对宿主的访问入口（可选能力：无端口的 serve 返回 nil）。
type ServeEndpoint struct {
    ContainerPort int    // 容器内监听端口（>0）
    Path          string // 探活路径，默认 "/"
}

// ServeExposer 由「serve 时真的监听端口」的适配器实现（js / php 实现；rust / csharp 不实现）。
type ServeExposer interface {
    ServeEndpoint(ctx *Context) *ServeEndpoint
}

// ServeEndpointOf 取适配器的 serve 入口声明（未实现接口或返回 nil → nil）。
func ServeEndpointOf(a Adapter, ctx *Context) *ServeEndpoint

// containerListenAddr 返回「在被测程序所在环境内」应绑定的监听地址。
//
//   - local / nil：127.0.0.1:<port>（与现状逐字节一致，零回归）
//   - docker   ：0.0.0.0:<port>（★ 必须是 0.0.0.0：绑 127.0.0.1 时宿主经 -p 访问会得到
//                curl exit 52 empty reply —— 真机实测，见设计文档 §1）
func containerListenAddr(env *Environment, port int) string

// NeedsServeContainer 报告该环境是否需要容器 serve（remote 仍不支持 → false，由适配器拒绝）。
func NeedsServeContainer(env *Environment) bool { return effectiveKind(env) == EnvDocker }
```

#### 4.2 执行层：`Executor` 不扩展，新增独立 `ContainerRuntime`

```go
// internal/adapter/container.go（新增）

// ServeContainerSpec 一次 serve 容器的创建规格。
type ServeContainerSpec struct {
    Env         *Environment      // 必须 Kind=docker 且 Image 非空
    HostWorkDir string            // 宿主挂载源（空 = 不挂载）
    Command     string            // ★ 容器内 sh -c 命令：只允许相对 -w 的路径（EnvPath 产出）
    EnvVars     []string          // 追加 -e（adapter 侧通常已内联到 Command，视语言而定）
    ExtraMounts []EnvMount        // 额外只读挂载（如 php-fpm pool 配置文件）
    PublishPort int               // >0 时发布到宿主（127.0.0.1，动态端口）
    Labels      map[string]string // §2.1 的标签
    UseInit     bool              // 默认 true
}

// ContainerHandle 一个已启动的 serve 容器句柄。
type ContainerHandle struct {
    Name      string
    ID        string
    HostPort  int        // 已发布的宿主端口（PublishPort==0 时恒 0）
    Endpoint  string     // "127.0.0.1:49153"（HostPort==0 时为空）
    ReadOnly  bool       // work_dir 是否为只读挂载（用于失败提示）
    CreatedAt time.Time
}

// ContainerState docker inspect 的关键状态。
type ContainerState struct {
    Running   bool
    ExitCode  int
    OOMKilled bool
}

// ReapOptions 孤儿回收选项。
type ReapOptions struct {
    TaskID  string        // 非空：只回收该任务遗留的
    TTL     time.Duration // 默认 6h
    DryRun  bool
}

// ContainerRuntime 管理长期驻留的 serve 容器。
//
// 为什么与 Executor 分开：Executor.Exec 的语义是「跑一条命令拿输出」，而 serve 的语义是
// 「持有一个长期存在的资源 + 端口 + 生命周期」。塞进同一个接口会让 Exec 的每个实现都被迫
// 回答生命周期问题（LocalExecutor 根本不需要），也会破坏 Executor 现有的单一职责与测试。
type ContainerRuntime interface {
    StartServe(ctx context.Context, spec ServeContainerSpec) (*ContainerHandle, error)
    StopServe(ctx context.Context, h *ContainerHandle, grace time.Duration) error
    InspectServe(ctx context.Context, h *ContainerHandle) (*ContainerState, error)
    ServeLogs(ctx context.Context, h *ContainerHandle, tail int, since time.Duration) (string, error)
    ReapServe(ctx context.Context, opts ReapOptions) ([]string, error)
}

// ContainerRuntimeFor 按环境类型返回实现：EnvDocker → DockerContainerRuntime；
// local → 返回 ErrNoContainerRuntime（local serve 走宿主进程，不需要容器）；
// remote → ErrRemoteUnsupported（与现有一致）。
func ContainerRuntimeFor(kind EnvKind) (ContainerRuntime, error)

type DockerContainerRuntime struct{}

func dockerServeArgs(spec ServeContainerSpec, cwd string) []string          // 参数拼装（复用 resolveMounts）
func parseDockerPort(out string, containerPort int) (int, bool)             // 解析 `docker port` 输出
func serveContainerName(programID string) string                           // rsi-serve-<slug>-<rand8>
```

#### 4.3 适配器共用入口（新增文件 `internal/adapter/serve_target.go`）

```go
// ServeRequest 一次 serve 启动请求（适配器填充 → 统一启动器执行）。
type ServeRequest struct {
    Key             string        // programID|abs(workDir)，多实例句柄键
    ProgramID       string
    TaskID          string
    Env             *Environment  // 运行环境；nil/local → 宿主进程
    HostWorkDir     string        // 挂载源（= ContractWorkDir 的绝对形式）
    // local 分支（保持现有零回归：exec.Command 直启，不经 sh -c）
    Bin             string
    Args            []string
    Dir             string
    EnvList         []string
    // docker 分支（容器内 sh -c，路径必须是相对 -w 的容器内表达）
    ContainerCommand string
    // 可选端口（nil = 无端口，用日志心跳探活）
    Endpoint        *ServeEndpoint
    ReadyTimeout    time.Duration // 0 → 30s
    ExtraMounts     []EnvMount    // 额外只读挂载（php-fpm pool）
}

type ServeHandle struct {
    Kind      EnvKind
    Key       string
    // local
    Proc      *exec.Cmd
    PID       int
    // docker
    Container *ContainerHandle
    // 公共
    Endpoint  *ServeEndpoint
}

// StartServe 启动 serve 目标（local 进程 / docker 容器），完成就绪门禁后返回句柄。
func StartServe(ctx context.Context, req ServeRequest) (*ServeHandle, error)

// StopServe 停止并清理（幂等；句柄置空由调用方的 map 负责）。
func StopServe(ctx context.Context, h *ServeHandle, grace time.Duration) error

// CheckServeHealth 返回 (adapter.HealthHealthy|Unhealthy|Unknown, detail)。
func CheckServeHealth(ctx context.Context, h *ServeHandle) (string, string)

// ServeResultData 组装 Start/HealthCheck 的 Result.Data（统一字段名，前端/排障可依赖）。
// 返回 { container_name, container_id, host_port, endpoint, container_port, serve_mode, mount_readonly }
func ServeResultData(h *ServeHandle) map[string]interface{}
```

**local 分支同时修 D-2**：`StartServe` 在 local 成功后立刻起 `go func(){ _ = cmd.Wait(); markExited() }()` 回收子进程；`CheckServeHealth` 先看 `exited` 原子标记，再看 `Signal(0)`。这样僵尸不会再被误报 HEALTHY。

#### 4.4 四个适配器的改动（每个都只改 3 个方法 + 删拒绝常量）

| 适配器 | 文件:函数 | 改法 |
|---|---|---|
| JS | `jsadapter/jsadapter.go:165-217`（Start/Stop/HealthCheck）<br>删 `:268-297` 的 `serveDockerUnsupported`/`serveRejection` | 保留 remote 拒绝（一条常量）；docker 分支改为 `StartServe(ctx, ServeRequest{ContainerCommand: spec.command(), Endpoint: &ServeEndpoint{8080, "/healthz"}, ...})`；`spec` 仍来自 `newRunSpec(ctx, runModeServe)`（`EnvPath` 已做容器内路径改写）<br>+ 实现 `ServeEndpoint(ctx) *ServeEndpoint` |
| JS | `jsadapter/run.go:246` `runExtras` | **修 D-1**：serve 时也传 `--mode=serve`（与 rust/csharp 的 `workloadArgs` 对齐） |
| PHP | `phpadapter/phpadapter.go:236-292`（Start/Stop/HealthCheck）<br>删 `:357-386` 拒绝 | builtin：`ContainerCommand` 由 `spec.command()` 给出，但 `newRunSpec` 的 `-S addr` 必须用 `containerListenAddr(runEnv, listenPort(ctx))`（`run.go:198`）；实现 `ServeEndpoint` 返回 `{listenPort(ctx), "/"}` |
| PHP | `phpadapter/run.go:183-196`（fpm 分支） | pool 配置文件不再"裸传宿主路径"：写入 `<workDir>/.rsi/php-fpm-<id>.conf` 并作为 `ExtraMounts` 以只读方式挂到 `/rsi/fpm/pool.conf`，`-y` 只出现容器内路径；`Stop` 时清理宿主临时文件（`cleanupTempFiles` 已有）。若 `<workDir>` 无写权限，退化为「不支持 fpm + docker」的可操作错误 |
| Rust | `rustadapter/rustadapter.go:315-385` | 删 `serveUnsupportedInContainer`；docker 分支 `ContainerCommand = shellJoin(plan.env 前缀, plan.program, plan.args...)`，`Endpoint=nil`（心跳型） |
| C# | `csharpadapter/csharpadapter.go:260-330` | 同上（`Endpoint=nil`） |

> 四个适配器都**不再自己碰 `exec.Command`/`docker`**，全部委托 `StartServe`——这是把「Docker 生命周期」收敛到一处的唯一办法（否则四个副本各错一次）。

#### 4.5 work_dir 挂载方式（serve 专用，与一次性执行不同）

```go
// resolveServeMounts 与 resolveMounts（executor_docker.go:278）同构，唯一差别：
// 隐式挂载 work_dir 时默认 ReadOnly=true。
func resolveServeMounts(env *Environment, hostWorkDir, cwd string) []EnvMount
```

理由（三条，按重要性）：
1. **安全**：容器内 root 写挂载目录会在宿主留下 root 属主文件（PR #16 已知的 R6 风险）；serve 容器活得越久，写坏的范围越大。
2. **正确性**：serve 跑的是**已构建产物**；残留容器若能写工程目录，会在下一轮候选构建时改坏别人的产物 → 假数据。
3. **可逃逸**：用户显式声明 `Mounts`（`read_only: false`）指向同一容器路径时，`resolveMounts` 的 `covered[cp]` 逻辑天然抑制隐式挂载 → 用户只读改可写，**零新字段**。另设 `RSI_SERVE_MOUNT_RW=1` 作为排障兜底开关。

EROFS 失败必须翻译成人话（见 §5 错误映射表）。

### 5. 安全与边界

| 项 | 结论 |
|---|---|
| 宿主端口暴露面 | 只 `-p 127.0.0.1::cport`。禁止 `-p 0.0.0.0::` / `-p cport`（等价 0.0.0.0）/ `--network host` |
| 权限 | 禁止 `--privileged`、`--cap-add`、`-v /var/run/docker.sock`；不传 `--user`（镜像多样性，见下） |
| 资源限制 | `--cpus`/`--memory` 对长驻容器同样真实生效（docker 强制）。注意 `sandbox.Limits` 在容器模式**不生效**（`sandbox.go:1-7` 已声明其仅本机强制）→ 容器模式的资源语义完全由 `Environment.CPULimit/MemLimitMB` 决定，文档与错误提示都要说清 |
| OOM | `--memory` 触发 OOM 后容器以 137 退出且 `State.OOMKilled=true` → 探活必须翻译成「内存上限 %dMB 过小，服务已被 OOM kill」而非泛化的「容器已退出」 |
| root 属主（R6） | 见 §4.5 只读挂载 + 用户显式 rw 逃逸口 |
| 宿主绝对路径 | **容器命令里绝不出现**：一律走 `EnvPath`/`MustEnvPath`（`pathmap.go:47,77`）；额外配置文件走 `-v` 挂载 + 容器内路径引用（php-fpm pool） |
| 镜像架构 | arm64 宿主 + amd64-only 镜像 → `exec format error`；探活失败时映射为「镜像架构与宿主不一致，请换 arm64 镜像或加 `--platform`」 |
| 日志泄漏 | `docker logs` 可能含用户数据；只取 `--tail`，错误信息截断 200/800 字节（复用 `truncateOutput`） |

**失败信息映射表**（`ServeLogs` 尾部 + `State.ExitCode` → 可操作错误，放 `internal/adapter/container.go`）：

| 日志特征 / 状态 | 提示 |
|---|---|
| `exit=0` 且存活 < 就绪超时 | 「容器启动后立即以 exit=0 退出：目标程序的 serve 模式可能未真正进入长驻分支（检查是否传入了 serve 模式参数）」 ← D-1 的兜底 |
| `Read-only file system` | 「serve 默认以只读方式挂载 work_dir；该程序需要写目录，请为其 runtime 环境显式声明 mounts（read_only=false），或设置 RSI_SERVE_MOUNT_RW=1」 |
| `exec format error` | 「镜像架构与宿主不一致…」 |
| `OOMKilled` / `exit=137` | 「容器被 OOM kill：mem_limit_mb=%d 过小」 |
| `EADDRINUSE` / `address already in use` | 「程序在容器内尝试绑定的端口已被占用（同一容器内重复绑定或配置冲突）」 |
| `Cannot find module` / `No such file or directory` | 附加「容器内路径应按 `./xxx` 相对 work_dir 表达」提示（与 `appendHostPathHint:238` 一致） |

### 6. 验证方案（必须本机可跑）

本机资源已确认：docker 29.8.2、node v22、`docker.1ms.run/library/node:20-alpine`、`rust:alpine`、`mcr.microsoft.com/dotnet/sdk:8.0`、`php:7.0.0-apache` 均在本地。

#### 6.0 前置：js-demo 必须先具备"真 serve"（这是本任务的一部分）

现状取证：`examples/js-demo/index.js:286-299` 的 `serve()` 是**每秒打印一行 JSON 的心跳循环，不监听任何端口**；且 `jsadapter/run.go:246` 在 serve 时不传 `--mode`（D-1）→ 目前 `Start` 拉起的是"跑完就退"的进程。

**必须改造**（约 30 行）：

```js
// serve(workers, port) 改造后语义
//   GET /healthz → 200 {"status":"ok","workers":N}
//   GET /       → 200 一次完整负载结果 JSON（字段与 once 模式一致：checksum/correctness/...）
//   监听 0.0.0.0:<port>（★ 容器内必须 0.0.0.0）
//   保留 SIGTERM/SIGINT 优雅退出（process.once）
//   --port=N 参数，默认 8080（与 adapter 声明的 ServeEndpoint 常量一致）
```
理由：这是唯一能在本机证明「容器内服务真的在跑、宿主真的能访问」的闭环场景；心跳型 demo 只能证明"进程活着"，证明不了"网络通路正确"，而网络通路（0.0.0.0 vs 127.0.0.1）正是容器 serve 最容易错的地方。

#### V1 主场景：js-demo + node 容器（证明端口通路 + 业务正确性）

```go
// internal/adapter/jsadapter/serve_docker_real_test.go（新增，RSI_REAL_DOCKER=1 才跑）
env := &adapter.Environment{Kind: adapter.EnvDocker,
    Image: "docker.1ms.run/library/node:20-alpine", // 本机已存在，避免拉取
    WorkDir: "/rsi/work", CPULimit: 1, MemLimitMB: 256}
ctx := &adapter.Context{ProgramID: "js-demo", WorkDir: "<repo>/examples/js-demo",
    Configuration: map[string]interface{}{"mode_flag": "--mode", "size": 100000, "workers": 2},
    Environments: &adapter.ProgramEnvironments{Runtime: env}}
```
断言序列：
1. `Start` → `Status==SUCCESS`；`Data["container_id"]` 非空；`Data["host_port"]>0`；`ProcessID==0`（容器无常驻宿主 PID，必须为 0，避免上层误用）。
2. 宿主 `GET http://<Data["endpoint"]>/healthz` → 200 且 body 含 `"ok"`。
3. `docker inspect -f '{{.State.Running}}'` → `true`；`HealthCheck` → `HEALTHY`。
4. **业务正确性两次一致**：`GET /` 两次，两次 `checksum` 相同且 `correctness==true`（证明不是"端口通但服务是空壳"）。
5. `Stop` → `docker ps -a --filter name=<container_name>` 为空。
6. **反向验证（防假数据）**：把 `ContainerCommand` 里的 `--mode=serve` 去掉（模拟 D-1）→ `Start` 必须 **FAILED**，且错误体含「容器启动后立即以 exit=0 退出」+ 最后几行日志。这一条是"容器 serve 不能产出假数据"的直接证据。
7. **孤儿回收**（**T5-4 真机验证后修正表述**）：`ReapServe` 由**两个钩子**触发 ——
   **进程启动**（`cmd/rsi-web/main.go` 的 `go reapOrphanServeContainers()`，全量扫一次）
   与**任务结束**（`internal/agent` 的 `defer r.reapTaskServe(actx)`，按 `rsi.task=<id>` 精确过滤）。
   `docker kill <name>` 出来的残留容器**不应**被回收：`shouldReapServe` 的判定是
   「owner pid 存活 → 不是孤儿（不看 TTL）；owner pid 已死 → 立即回收；owner 不可探活（别的机器 /
   无标签）→ 仅按 TTL（默认 24h）」，残留容器的 owner 是本进程（活着），按设计就不该删。
   真机验证的实际断言序列（`internal/agent/serve_gc_real_test.go`、`cmd/rsi-web/serve_gc_test.go`）：
   - 造一个 `rsi.owner=<hostname>/<已退出进程 pid>` 的遗留容器 → 钩子执行后**被删除**；
   - 造一个 `rsi.owner=<hostname>/<当前存活 pid>` 的容器 → 钩子执行后**保留**（防误杀活跃服务）；
   - 前后对比 `docker ps -a --filter label=rsi.role=serve` 的输出。
8. **资源限制**：`MemLimitMB=32` + `size` 调大 → 期望 `OOMKilled=true`，错误含「mem_limit_mb=32 过小」。

手工复核命令（工程师自查，不依赖测试框架）：
```bash
docker ps --filter label=rsi.role=serve --format '{{.Names}} {{.Ports}} {{.Status}}'
docker port <name> 8080/tcp
curl -sv http://127.0.0.1:<hostPort>/healthz
docker logs --tail 50 <name>
docker inspect -f '{{.State.OOMKilled}} {{.State.ExitCode}} {{.HostConfig.Memory}}' <name>
docker inspect -f '{{json .Mounts}}' <name    # 验证 rw/ro
```

#### V2 第二语言：php-demo builtin（证明"多语言 + 真实 HTTP 服务"不是 js 特例）

```go
env := &adapter.Environment{Kind: adapter.EnvDocker, Image: "php:7.0.0-apache", WorkDir: "/rsi/work"}
cfg := map[string]interface{}{"serve_mode": "builtin", "listen_port": 8080, "entry": "index.php"}
```
断言：`Start` 成功 → `GET http://<endpoint>/` 返回 php-demo 的 JSON 且 `correctness` 为 true → 两次 `checksum` 相同 → `Stop` 后容器消失。

**镜像说明（T5-4 实测）**：本机 `php:7.0.0-apache` 为 **amd64** 镜像，arm64 宿主经 qemu 模拟运行，速度较慢但功能正确（`php -S` 可用，CLI 在 `/usr/local/bin/php`）；若本机有 arm64 原生 php 镜像（如 `php:8.3-cli`）应优先使用。

**实测踩到的缺陷（已修，记录在案）**：php-demo 原先只按 CLI SAPI 编写，`php -S`（cli-server SAPI）下 `STDOUT`/`STDERR` 常量与 `$argv` 都不存在，每个请求返回 **HTTP 200 + Fatal error 文本**——只探状态码的探活完全察觉不到。修复：`examples/php-demo/index.php` 增加 cli-server 兼容层（`STDOUT`→`php://output`、`$argv` 归一为空数组、cli-server 下设 JSON header），CLI 行为不变。这条也直接导出了 Part F 的「业务正确性」约定。

#### V3 心跳型（可选）：rust 或 csharp，`Endpoint=nil` 路径

断言：`Start` 成功且 `HealthCheck==HEALTHY` 由**日志心跳**判据得出（`Data["health_detail"]` 标注 `log-heartbeat`）；`docker stop` 后 `HealthCheck==UNHEALTHY`。

#### V4 零回归与既有测试改写

- `go test ./internal/adapter/...` 必须全绿（local 行为逐字节不变）。
- 现有 4 处「docker 下 serve 必须拒绝」的断言**必须改写**，否则实现后必然挂：
  `rustadapter/docker_runtime_test.go:TestStart_DockerRejected`（:262-282）、`csharpadapter/docker_runtime_test.go:275,301`、`jsadapter/docker_env_test.go:254,284-290`、`phpadapter/docker_env_test.go:320,347-350`。
  改写方式：保留一条 `remote` 仍拒绝的用例；`docker` 用例改用**假 docker 脚本**（`RSI_DOCKER_BIN` + `RSI_FAKE_DOCKER_LOG`，与 `rustadapter/docker_runtime_test.go:35-52` 同一手法）断言参数拼装：含 `run -d --init --name rsi-serve-*`、`-p 127.0.0.1::8080`、`-v <abs workdir>:/rsi/work:ro`、`-w /rsi/work`、`--cpus/--memory`，且**命令里不含宿主绝对路径**（这条要显式断言 `!strings.Contains(cmd, workDir)`）。

---

## Part C 实现任务分解（4 个，按依赖排序）

| ID | 任务 | 源文件 | 依赖 | 优先级 |
|---|---|---|---|---|
| **T5-1** | 执行层：`ContainerRuntime` + serve 目标统一启动器 + 端口/探活/GC + 失败信息映射（含假 docker 单测） | `internal/adapter/container.go`（新）、`internal/adapter/serve_target.go`（新）、`internal/adapter/container_test.go`（新）、`internal/adapter/executor_docker.go`（只抽公共参数前缀，不改 Exec 行为） | — | P0 |
| **T5-2** | 四适配器接入：Start/Stop/HealthCheck 改为委托启动器；删 docker 拒绝；`containerListenAddr` 用于 php `-S`；php-fpm pool 改挂载；`ServeExposer` 实现 | `jsadapter/jsadapter.go`、`phpadapter/phpadapter.go`+`run.go`、`rustadapter/rustadapter.go`、`csharpadapter/csharpadapter.go` | T5-1 | P0 |
| **T5-3** | demo 与配置修正：js-demo serve 改真 HTTP（`--port`/`/healthz`/0.0.0.0/SIGTERM）；`jsadapter/run.go:246` 传 `--mode=serve`；`programs.go:167` js-demo 配置补 `mode_flag: "--mode"` | `examples/js-demo/index.js`、`internal/adapter/jsadapter/run.go`、`internal/controlplane/programs.go` | 可与 T5-1 并行 | P0 |
| **T5-4** | 真机验证 + 既有测试改写：V1/V2/V3 真机用例（`RSI_REAL_DOCKER` 门禁）+ 4 处拒绝断言改写 + GC/OOM/EROFS 用例 | `*_test.go`（5 个文件）、`docs/accept` 记录 | T5-1,2,3 | P0 |

**依赖图**

```mermaid
graph LR
  T51["T5-1 执行层容器运行时"] --> T52["T5-2 四适配器接入"]
  T53["T5-3 js-demo 真 serve + 模式参数修正"]
  T51 --> T54["T5-4 真机验证 + 测试改写"]
  T52 --> T54
  T53 --> T54
```

**Shared Knowledge（给工程师）**

1. `ContainerCommand` 里**永远不出现宿主绝对路径**；需要额外文件就挂载，命令里写容器内路径。
2. 容器内监听地址一律 `containerListenAddr()` → docker 下 `0.0.0.0`；宿主发布一律 `127.0.0.1::cport`。
3. 假 docker 测试：`RSI_DOCKER_BIN`（脚本路径）+ `RSI_FAKE_DOCKER_LOG`（参数落盘），真机测试：`RSI_REAL_DOCKER=1`，两者共用同一套断言助手。
4. 所有 docker CLI 调用必须带超时 context（复用 `runDocker:447`），超时值：probe 15s / inspect 30s / stop 7s / rm 20s（`executor_docker.go:19-24` 已定义，新增的按同量级）。
5. 不做 `--rm`；清理只有三条路径：ctx watcher / `Stop` / `ReapServe`。
6. `Result.ProcessID` 在容器模式恒为 0（omitempty），容器身份只走 `Data`。

---

## Part D 超出本任务范围（明确不做）

| 项 | 原因 |
|---|---|
| 把 `Start/Stop/HealthCheck` 接进任务流（controlplane 的 serve 阶段） | 生产路径目前无 serve 阶段（§A1），接进去属于新功能；本轮只保证适配器能力正确 + 真机可验 |
| **client 角色真正执行（压测客户端进程/容器）** | ~~超出本轮范围~~ → **已由 `docs/design/serve-eval-design.md` 承接**（Part B1~B3：客户端跑在 `ProgramEnvironments.Client`，任务专属 docker 网络，`benchmark.ServeEngine` 编排） |
| 分布式 worker 携带 `Environments` 下发 serve | `internal/worker` 目前不传 Environments（grep 无命中） |
| remote 环境 serve | 与现有语义一致：仍显式拒绝 |
| 多容器编排（compose / k8s / 服务发现） | 单容器 serve 已覆盖当前需求 |
| cgroup 级细粒度限制（PID/磁盘/网络带宽） | `sandbox` 已声明其在 darwin 不强制，容器模式下由 docker 参数表达，细化留部署层 |
| 镜像构建/拉取 | 沿用 `CheckEnvironment:396`：镜像缺失时提示 `docker pull` |

## Part E 尚未明确 / 我方假设（请 team-lead 确认）

1. **serve 是否要参与优化打分？** ~~假设：不参与。serve 只用于「存活 + 业务正确性 + 外部压测接入」，指标仍来自 `Benchmark`（once/bench 语义）。若要把 serve 纳入打分，需要新的指标采集路径（谁来发压、谁采延迟）。~~
   > **已被 `docs/design/serve-eval-design.md` 推翻**：serve 现已接入打分链路（见该文档 Part B）。
   > 结论：压测客户端跑在 `ProgramEnvironments.Client`（独立容器，任务专属 docker 网络），
   > serve 生命周期（Start → 就绪 → 预热 → N 窗口采样 → Stop）收进 `benchmark.ServeEngine`，
   > 指标仍以 `BenchmarkResult.Metrics` 形态交回 `optimizer.Evaluate`（打分链路零改动）。
   > **对 Part F 契约的新增影响**：serve 模式下平台**不再调用** `Adapter.ValidateCorrectness`，
   > Adapter 必须在 `LoadDriver.VerifyProbe` 里承担全部业务正确性校验（详见该文档 F-补3）。
2. **js-demo 的 serve 端口是否固定 8080？** 假设：固定 8080（容器内），宿主动态。若要可配，建议走 demo 的 `--port` + adapter 常量，不新增 `Environment` 字段。
3. **php-fpm + docker 是否本轮就要支持？** 假设：**builtin 必做，fpm 允许退化为「明确不支持 + 给出路」**（fpm 在容器里还要 pool 配置文件挂载 + 用户镜像常缺 php-fpm）。
4. **`ReapServe` 的触发点**：**已定**（team-lead 确认）= 「进程启动」+「任务结束」两个钩子，已接线：
   - 进程启动：`cmd/rsi-web/main.go` 的 `go reapOrphanServeContainers()`（异步、全量扫、失败只告警、
     非 docker 环境静默跳过、超时 60s）；
   - 任务结束：`internal/agent/agent.go` 的 `defer r.reapTaskServe(actx)`，只在 runtime 环境是容器时执行，
     按 `rsi.task=<id>` 精确过滤（超时 30s，失败只 log，绝不影响任务结果）；
   - defer 顺序：`reapTaskServe` 注册在 rollback defer **之后** → **先杀容器、再回滚工程文件**
     （避免容器读到「一半旧一半新」的中间状态）。
5. **同 program+workDir 的并发 serve 是否必须支持？** 假设：不必须（语义冲突），同 key 二次 Start 直接拒绝。

---

## Part F serve 契约（供用户自有程序遵守）

> 来源：T5-4 真机验证。这些不是「建议」而是**平台会对你的程序施加的判据**——
> 不满足时表现为 `Start` 失败（就绪门禁）或「Start 成功但服务不可用」。

用户把自己的程序接进平台做 serve（长驻模式）时，必须满足：

1. **有端口的 serve**：必须能被 `GET <endpoint><path>` 得到 2xx/3xx。
   端口由适配器声明（`ServeExposer`：js 固定 8080 + `/healthz`；php 用 `listen_port` + `/`），
   宿主端口由 docker 动态分配、`docker port` 查询后回填到 `Result.Data["endpoint"]`。

2. **业务正确性（关键）**：`GET /`（或声明的业务探针路径）必须返回**可确定性复现**的结果
   ——同参数两次请求的 `checksum` 必须相同、`correctness` 必须为 true。
   **只探状态码的探活不足以证明服务可用**：php-demo 真机就出现过「HTTP 200 + Fatal error 空壳」，
   L2 探活（只看 2xx）判定 HEALTHY，而服务实际什么都没算。因此业务正确性必须由调用方/验证用例
   单独断言，平台的就绪门禁不替代它。

3. **无端口的 serve**（心跳型，如 rust/csharp 的 demo）：两种方式选一——
   - 启动后 **15s 内**至少输出一行 `{"status":"running"}`（L3 日志心跳判据，`health_detail` 会标 `log-heartbeat`）；
   - 或者实现 `ServeExposer` 声明端口，走 L2。

4. **容器内监听地址必须 `0.0.0.0`**（不能是 `127.0.0.1`）：绑 loopback 时 `docker port` 仍会「发布成功」，
   但宿主得到的是 `curl exit 52 (empty reply)` 而不是「连接被拒」，极易被误判成程序崩溃。
   适配器统一由 `containerListenAddr()` 产出（docker → `0.0.0.0`，local → `127.0.0.1`）。

5. **work_dir 默认以只读方式挂载**：serve 跑的是**已构建产物**，容器内 root 写挂载目录会在宿主留下
   root 属主文件，并可能改坏下一轮候选构建的产物（假数据）。需要写目录时：在 runtime 环境显式声明
   `mounts`（`read_only=false`），或临时设置 `RSI_SERVE_MOUNT_RW=1` 排障。写失败会被翻译成
   「serve 默认以只读方式挂载 work_dir…」的可操作错误。

6. **`.rsi` 是平台保留目录名**：平台在该目录下存放 worktree / 制品 / 归档；各适配器的源码扫描
   都把 `.rsi` 列入 skip 列表。用户程序不要往里写自己的东西，也不要依赖它的内容。

7. **资源上限只由 `Environment` 决定**：容器模式下 `--cpus` / `--memory` 由 docker 强制生效，
   `sandbox.Limits` **不生效**。内存上限过低时容器会以 137 退出且 `State.OOMKilled=true`，
   平台把这类失败翻译成「容器被 OOM kill：mem_limit_mb=N 过小」。
   注意 OOM 可能发生在**首次真实请求**而不是就绪探活时（`/healthz` 通常是零分配的），
   因此「Start 成功」不代表「能扛住配置的资源上限」。

8. **清理有三条路径，程序自己不必处理**：ctx 取消（L1）/ `Stop`（L2）/ `ReapServe`（L3 兜底，
   由「进程启动 + 任务结束」两个钩子触发）。容器不加 `--rm`，以便失败时能取到 `docker logs`。

9. **（serve 参与打分后新增，见 `serve-eval-design.md` F-补3）业务正确性由 Adapter 的
   `LoadDriver.VerifyProbe` 承担**：serve 评测模式下平台**不再调用** `Adapter.ValidateCorrectness`
   （它是 once 语义，测的是另一个进程）。平台只保证两件事：探针返回 2xx/3xx；同参数连续两次
   请求的 body 字节完全相同。其余语义校验（checksum / 字段 / 计数一致性）必须实现在 `VerifyProbe` 里。
   **`VerifyProbe` 直接 `return nil` 等于关闭正确性门禁**，且平台无法察觉。

10. **（serve 参与打分后新增）端口发布不可省**：即使 serve 容器加入了评测网络（`rsi-eval-<task>`），
   仍必须保留 `-p 127.0.0.1::<cport>`。就绪门禁的 L2 HTTP 探活唯一依赖它，去掉会退化成日志心跳判据
   （见 `serve-eval-design.md` C10-1 不变量，已实测两者可并存）。
