# P2 实施计划 — Generic Adapter SDK 与程序接入

> TDD loop：先写测试（红）→ 实现（绿）→ 重构。每个任务独立可测。

## 任务总览

| Task ID | 任务 | 文件 | 状态 |
|---|---|---|---|
| P2-01 | Adapter Manifest | `internal/adapter/manifest.go` | ✅ ACCEPTED |
| P2-02 | Generic Adapter SDK | `internal/adapter/sdk.go`、`internal/adapter/context.go`、`internal/adapter/result.go` | IN_PROGRESS |
| P2-03 | Adapter Registry | `internal/adapter/registry.go` | TODO |
| P2-04 | 通用 Go 示例程序 | `examples/go-demo/` | TODO |
| P2-05 | Go Language Adapter | `internal/adapter/goadapter/` | TODO |

---

## P2-02：Generic Adapter SDK

### 目标

定义所有 Adapter 必须实现的核心接口（D03 §3.1 的 12 个方法）+ 结构化上下文与结果类型。

### 接口签名（Go）

```go
// Context 是 Adapter 调用上下文（结构化输入，D03 §3.3 原则一）。
type Context struct {
    ProgramID       string
    ProgramVersion  string
    WorkDir         string                 // 目标程序工作目录
    Environment     map[string]string      // 环境变量
    Configuration   map[string]interface{} // 当前配置
}

// Result 是结构化返回（不允许自然语言作为协议结果）。
type Result struct {
    Status      string                 // SUCCESS / FAILED / PENDING
    ProcessID   int                    // 启动成功后的进程号
    Health      string                 // HEALTHY / UNHEALTHY / UNKNOWN
    Metrics     map[string]MetricValue // 带单位的指标
    Parameters  []ParameterSchema      // 发现的参数
    Data        map[string]interface{} // 结构化附加数据
    JobID       string                 // 异步操作返回的 Job ID
    Error       string                 // 结构化错误
}

type MetricValue struct {
    Value float64
    Unit  string
}

type Adapter interface {
    Describe() *Manifest
    Discover(ctx *Context) (*Result, error)
    ValidateEnvironment(ctx *Context) (*Result, error)
    Inspect(ctx *Context) (*Result, error)
    DiscoverParameters(ctx *Context) (*Result, error)
    ApplyConfiguration(ctx *Context, cfg map[string]interface{}) (*Result, error)
    Start(ctx *Context) (*Result, error)
    Stop(ctx *Context) (*Result, error)
    HealthCheck(ctx *Context) (*Result, error)
    CollectMetrics(ctx *Context) (*Result, error)
    Benchmark(ctx *Context) (*Result, error)
    ValidateCorrectness(ctx *Context) (*Result, error)
}
```

### 测试要求

- 用内存 fake adapter 验证接口可组合（每个方法返回结构化 Result）。
- 验证 Result 的 Metrics 含单位（D03 §11.2）。
- 验证 apply_configuration 幂等语义（可测试 fake 实现）。

---

## P2-03：Adapter Registry

### 目标

Adapter 注册、版本管理、能力管理、兼容性验证（D03 §10）。

### 接口签名

```go
type Registry struct { ... }

func NewRegistry() *Registry
func (r *Registry) Register(a Adapter) error              // 校验 Manifest 完整性后注册
func (r *Registry) Get(adapterID string) (Adapter, error) // 未注册返回 ErrAdapterNotFound
func (r *Registry) GetManifest(adapterID string) (*Manifest, error)
func (r *Registry) List() []*Manifest
func (r *Registry) ListByLanguage(lang string) []*Manifest
func (r *Registry) ListByCapability(cap string) []*Manifest
func (r *Registry) ValidateCompatibility(m *Manifest, rt RuntimeInfo) error
```

### 校验规则（Register 时）

- AdapterID / Version / SDKVersion / Type 非空。
- Type ∈ {generic, language, domain}。
- 至少声明一种能力（Capabilities 非空）。
- 重复注册同一 AdapterID+Version 返回错误。

### 兼容性校验（ValidateCompatibility，D03 §10.3）

- SDK 版本主版本一致。
- OS 匹配（RuntimeInfo.OS ∈ Manifest.RuntimeRequirements.SupportedOS）。
- 架构匹配。

### 测试要求

- 注册/查询/按语言/按能力筛选。
- 非法 Manifest 拒绝注册。
- 兼容性通过/失败两分支。

---

## P2-04：通用 Go 示例程序

### 目标

一个独立可运行的 Go 程序，作为 P4 MVP 的目标程序（D03 §13 的 my-service）。

### 位置与要求

- 目录 `examples/go-demo/`，`main.go`。
- 可重复工作负载：例如对给定规模的数据做排序 + 哈希校验（确定性输入 → 确定性输出）。
- 参数配置：worker_threads、buffer_size、mode（naive/fast），通过命令行 flag + 环境变量。
- 运行指标：stdout 输出 JSON（throughput、latency_ms、peak_rss 或自定义业务指标）。
- 正确性验证：内置校验（对结果做 checksum，输出 correctness=true/false）。
- 启动/停止：支持 `-mode=serve` 后台运行与 `-mode=once` 单次运行。
- 版本识别：`-version` 输出版本号。

### 测试要求

- `go test` 覆盖正确性校验逻辑（结果 checksum 一致）。
- 程序可 `go build` 与 `go run`。

---

## P2-05：Go Language Adapter

### 目标

实现 `Adapter` 接口的 Go 版本，能对 Go 程序做发现、检查、参数发现、指标采集（D03 §6.1）。

### 位置

`internal/adapter/goadapter/goadapter.go`。

### 实现范围（本阶段真实能力，非 Mock）

- `Describe`：返回 Go Adapter 的 Manifest（type=language，language=go，capabilities 含 program_discovery/parameter_discovery/runtime_tuning/benchmark/correctness_validation，CapabilityLevel=L2）。
- `Discover`：检测工作目录存在 `go.mod` → 判定语言 go、module 名。
- `ValidateEnvironment`：检查 `go` 命令在 PATH 中（exec.LookPath）。
- `Inspect`：读取 go.mod 的 module 名、go 版本。
- `DiscoverParameters`：返回预定义可调参数（worker_threads 等）。
- `CollectMetrics`：基础进程指标（若目标进程运行则采样，否则返回 UNKNOWN）。
- 其余接口返回明确「未实现/降级」的结构化结果（D03 原则：不具备能力时明确降级，不伪造）。

### 测试要求

- Discover 对带 go.mod 的临时目录返回语言 go。
- ValidateEnvironment 在 go 缺失时返回 FAILED（可通过注入 PATH 测试）。
- Describe 的 Manifest 字段完整。

---

## 验收标准（P2 整体，plan.md §7.3）

1. 新程序无需修改 RSI Core 就能接入。
2. Adapter Manifest 能描述程序能力。
3. Adapter Contract Test 全部通过。
4. 能完成程序发现和参数发现。
5. 能采集 CPU、Memory 和基础业务指标。
6. 能通过 Adapter 修改配置。
7. 能验证配置是否生效。
8. Go 示例程序完成端到端接入。
