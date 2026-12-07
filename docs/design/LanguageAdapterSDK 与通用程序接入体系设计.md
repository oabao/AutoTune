# RSI 通用程序自动调优平台
# Language Adapter SDK 与通用程序接入体系设计

**文档版本：** V1.5  
**设计范围：** 多语言 Adapter SDK、程序接入协议、能力模型、程序发现、构建测试、Profiling、Benchmark、安全执行  
**核心目标：** 让任意可执行程序通过标准化 Adapter 接入 RSI，实现统一的分析、调优、实验和评价。

---

# 1. Adapter 体系总体设计

## 1.1 设计目标

RSI 的最终目标不是针对 Go、Java、C++ 分别开发三套优化平台，而是让不同语言、不同类型、不同部署方式的程序都能进入统一优化流程。

例如：

| 目标程序 | 语言 | 程序形态 | 主要调优对象 |
|---|---|---|---|
| 普通 Go 服务 | Go | 单进程服务 | 参数、源码、GC、并发 |
| C++ 服务 | C++ | 多线程服务 | 内存分配、锁、算法、编译参数 |
| Java 服务 | Java | JVM 服务 | GC、Heap、线程池、JIT |
| Python 服务 | Python | 解释型服务 | 对象分配、算法、并发 |
| Rust 服务 | Rust | 原生二进制 | 数据结构、内存、线程调度 |
| Pulsar | Java | 分布式系统 | Broker、BookKeeper、客户端 |
| StarRocks | C++/Java | 分布式数据库 | FE、BE、Compaction、Query |
| 自定义程序 | 任意 | 任意 | 由 Adapter 声明 |

Adapter 的设计需要同时满足：

1. 语言无关。
2. 程序类型无关。
3. 部署方式无关。
4. 能力可扩展。
5. 支持逐步接入。
6. 支持不具备源码的程序。
7. 支持从参数优化逐步升级到源码优化。

## 1.2 总体架构

```text
                       RSI Platform
                             |
                     Program Registry
                             |
                             v
                    Adapter Manager
                             |
             +---------------+---------------+
             |               |               |
             v               v               v
        Go Adapter      C++ Adapter      Java Adapter
             |               |               |
             v               v               v
        pprof             perf             JFR
        go test           CMake            Maven
        go build          Clang            JUnit
             |               |               |
             +---------------+---------------+
                             |
                             v
                    Unified Adapter SDK
                             |
             +---------------+---------------+
             |               |               |
             v               v               v
       Program Model   Experiment Contract  Capability
             |               |               |
             +---------------+---------------+
                             |
                             v
                     RSI Core Engine
                             |
                             v
                     Experiment Worker
                             |
                             v
                    Isolated Execution
```

Adapter 负责语言和程序特有的操作。

RSI Core 负责：

- 优化目标。
- 搜索算法。
- Candidate 管理。
- 实验调度。
- 多目标评价。
- 知识积累。
- Meta-Optimization。

两者之间通过稳定的 SDK 接口交互。

## 1.3 Adapter 的三个组成部分

建议将 Adapter 拆成三个层次。

### 第一层：Generic Adapter

所有程序都必须实现的基础能力。

包括：

- 程序发现。
- 环境检查。
- 程序启动。
- 程序停止。
- 参数注入。
- 基础指标采集。
- Benchmark 执行。
- 正确性检查。

### 第二层：Language Adapter

语言特有能力。

例如：

- Go：pprof、go test、go build、escape analysis。
- C++：perf、Clang、CMake、ASan、UBSan。
- Java：JFR、JVM 参数、Maven、Gradle、async-profiler。
- Python：py-spy、tracemalloc、pytest、cProfile。
- Rust：cargo、Criterion、flamegraph、heap profiling。

### 第三层：Domain Adapter

复杂程序或产品特有能力。

例如：

- Pulsar Adapter。
- StarRocks Adapter。
- PostgreSQL Adapter。
- Redis Adapter。
- Kafka Adapter。

Domain Adapter 可以组合多个 Language Adapter。

这意味着 StarRocks Adapter 不需要重新实现 C++ Profile 和 Java Profile，只需要复用语言层能力，并补充 FE、BE、Compaction、Query 等领域知识。

---

# 2. Adapter 能力模型

## 2.1 为什么不能要求所有 Adapter 实现全部能力

如果要求每个 Adapter 一开始就实现源码分析、构建、测试、Profiling、参数发现和集群管理，会显著提高接入门槛。

建议采用能力分级。

| 等级 | 名称 | 支持能力 |
|---|---|---|
| L0 | Observe | 运行状态和指标采集 |
| L1 | Parameter Tuning | 参数发现和运行参数调优 |
| L2 | Benchmark | 自动 Benchmark 和正确性验证 |
| L3 | Source Optimization | 源码分析、Patch、构建、测试 |
| L4 | Advanced Optimization | 多进程、分布式系统、跨组件联合调优 |

一个 Adapter 不需要一次达到 L4。

例如，一个没有源码的商业程序可以达到 L2；一个开源 Go 服务可以达到 L3；一个完整的 Pulsar 集群 Adapter 可以达到 L4。

## 2.2 Capability Manifest

每个 Adapter 必须声明自己支持什么。

建议采用 JSON Schema 风格的 Manifest。

```json
{
  "adapter": {
    "name": "go-service-adapter",
    "version": "1.0.0",
    "sdk_version": "1.0",
    "type": "language",
    "language": "go"
  },
  "capabilities": {
    "program_discovery": true,
    "parameter_discovery": true,
    "runtime_tuning": true,
    "profiling": true,
    "benchmark": true,
    "correctness_validation": true,
    "source_analysis": true,
    "source_patch": true,
    "build": true,
    "dependency_tuning": true,
    "distributed_optimization": false
  },
  "profilers": [
    "pprof",
    "runtime_metrics"
  ],
  "build_systems": [
    "go"
  ],
  "test_frameworks": [
    "go_test"
  ],
  "supported_architectures": [
    "amd64",
    "arm64"
  ],
  "supported_os": [
    "linux"
  ]
}
```

注意：

Capability Manifest 是能力声明，不是能力证明。

Adapter 注册时还需要通过一致性测试，验证声明的能力确实可用。

## 2.3 Capability 与优化目标关联

例如：

如果用户要求：

```text
优化 CPU 和 Memory
允许修改源码
```

但当前 Adapter 只支持：

```text
Observe + Runtime Tuning
```

平台应明确告诉用户：

- 可以进行运行参数优化。
- 可以分析 CPU 和 Memory。
- 暂时不支持自动源码修改。
- 需要升级 Adapter 才能完成完整目标。

不能因为用户提出了源码优化要求，就让 Agent 绕过 Adapter 直接修改代码。

---

# 3. Adapter SDK 接口规范

建议 SDK 第一版采用 Python 实现。

原因：

- Agent Runtime 和搜索引擎主要使用 Python。
- Python 适合快速集成各种分析工具。
- 不同语言的程序可以通过命令行、RPC、文件和标准协议进行控制。
- Adapter 可以独立运行在 Worker 中。

未来可以提供 Go SDK，满足高性能和企业级插件开发需求。

## 3.1 核心接口

```python
from abc import ABC, abstractmethod
from typing import Any


class ProgramAdapter(ABC):

    @abstractmethod
    def describe(self) -> dict:
        """返回 Adapter 元数据和能力声明"""

    @abstractmethod
    def discover(self, context: dict) -> dict:
        """发现程序结构、版本和运行环境"""

    @abstractmethod
    def validate_environment(self, context: dict) -> dict:
        """检查执行环境是否满足要求"""

    @abstractmethod
    def inspect(self, context: dict) -> dict:
        """分析程序结构和基础指标"""

    @abstractmethod
    def discover_parameters(self, context: dict) -> dict:
        """发现可调参数及其约束"""

    @abstractmethod
    def apply_configuration(
        self,
        context: dict,
        configuration: dict
    ) -> dict:
        """应用候选配置"""

    @abstractmethod
    def start(self, context: dict) -> dict:
        """启动目标程序"""

    @abstractmethod
    def stop(self, context: dict) -> dict:
        """停止目标程序"""

    @abstractmethod
    def health_check(self, context: dict) -> dict:
        """检查目标程序状态"""

    @abstractmethod
    def collect_metrics(self, context: dict) -> dict:
        """采集运行指标"""

    @abstractmethod
    def benchmark(self, context: dict) -> dict:
        """执行 Benchmark"""

    @abstractmethod
    def validate_correctness(self, context: dict) -> dict:
        """验证业务正确性"""
```

这是基础接口，不意味着所有方法都需要在 Adapter 内部自己实现。

例如，通用的 CPU、Memory 采集可以由 Worker 提供，Adapter 只需要声明采集目标和映射规则。

## 3.2 扩展接口

源码优化能力使用独立接口：

```python
class SourceOptimizationAdapter(ABC):

    @abstractmethod
    def parse_source(self, context: dict) -> dict:
        pass

    @abstractmethod
    def analyze_source(self, context: dict) -> dict:
        pass

    @abstractmethod
    def locate_hotspots(self, context: dict) -> dict:
        pass

    @abstractmethod
    def apply_patch(self, context: dict, patch: dict) -> dict:
        pass

    @abstractmethod
    def build(self, context: dict) -> dict:
        pass

    @abstractmethod
    def run_tests(self, context: dict) -> dict:
        pass
```

分布式系统使用额外接口：

```python
class DistributedSystemAdapter(ABC):

    @abstractmethod
    def discover_components(self, context: dict) -> dict:
        pass

    @abstractmethod
    def discover_topology(self, context: dict) -> dict:
        pass

    @abstractmethod
    def collect_cluster_metrics(self, context: dict) -> dict:
        pass

    @abstractmethod
    def apply_cluster_configuration(
        self,
        context: dict,
        configuration: dict
    ) -> dict:
        pass

    @abstractmethod
    def validate_cluster_health(self, context: dict) -> dict:
        pass
```

通过能力接口组合，避免一个巨大的 Adapter 基类包含几十个强制方法。

## 3.3 Adapter 接口设计原则

### 原则一：接口输入必须是结构化数据

不允许核心平台依赖解析 Adapter 返回的自然语言。

例如：

错误：

```json
{
  "result": "程序启动成功，CPU 使用率比较正常"
}
```

正确：

```json
{
  "status": "SUCCESS",
  "process_id": 1234,
  "health": "HEALTHY",
  "metrics": {
    "cpu_cores": 2.5,
    "rss_bytes": 1073741824
  }
}
```

### 原则二：操作必须支持幂等

例如：

重复调用 apply_configuration，不应造成不可预期的配置累积。

### 原则三：耗时操作必须异步

构建、测试、Profile 和 Benchmark 不能占用 API 请求线程。

Adapter 返回 Job ID，由 Experiment Manager 管理执行状态。

### 原则四：所有执行都要有审计信息

至少记录：

- 谁发起。
- 哪个 Task。
- 哪个 Candidate。
- 哪个 Worker。
- 使用了哪个 Adapter 版本。
- 修改了什么。
- 执行了什么命令。
- 产生了哪些 Artifact。

---

# 4. 统一 Program Model

不同语言和程序形态必须映射到统一模型。

## 4.1 Program Model 分层

建议分为五个视图。

### Identity View

程序身份：

- Program ID。
- Program Name。
- Language。
- Version。
- Source Hash。
- Dependency Hash。
- Build Hash。

### Structure View

程序结构：

- Module。
- Package。
- Class。
- Function。
- Method。
- Data Structure。
- Dependency。
- Call Graph。

### Runtime View

运行信息：

- Process。
- Thread。
- Heap。
- Stack。
- CPU。
- IO。
- GC。
- Lock。
- Network。

### Workload View

业务负载：

- Input。
- Request Type。
- Request Rate。
- Data Size。
- Concurrency。
- Distribution。
- Output。

### Optimization View

可优化对象：

- Parameter。
- Function。
- Data Structure。
- Build Flag。
- Dependency。
- Runtime Policy。

## 4.2 统一 Function 模型

不同语言中的函数可以统一表示：

```json
{
  "function_id": "uuid",
  "name": "processBatch",
  "qualified_name": "worker.processBatch",
  "language": "go",
  "source_location": {
    "file": "worker.go",
    "line_start": 100,
    "line_end": 180
  },
  "metrics": {
    "cpu_samples": 12000,
    "allocation_bytes": 1024000,
    "call_count": 100000
  },
  "relations": {
    "callers": [],
    "callees": []
  },
  "evidence": [
    "cpu_profile",
    "heap_profile"
  ]
}
```

对于 C++、Java、Python、Rust，也可以使用相同的逻辑字段。

但是需要保留语言特有属性，例如：

- C++ 模板实例。
- Java Class 和 JVM Method。
- Go Package 和 Receiver。
- Rust Trait 和 Monomorphization。

不能为了统一模型而丢失语言语义。

## 4.3 统一 Parameter 模型

参数必须区分：

- 用户可配置参数。
- 环境变量。
- JVM 参数。
- 编译参数。
- 运行时动态参数。
- 程序内部可调参数。

统一模型：

```json
{
  "parameter_id": "uuid",
  "name": "worker_threads",
  "type": "integer",
  "scope": "runtime",
  "default_value": 16,
  "constraints": {
    "min": 1,
    "max": 128
  },
  "mutability": "dynamic",
  "restart_required": false,
  "version_compatibility": {
    "min": "1.0",
    "max": "2.0"
  },
  "source": {
    "type": "config_definition",
    "location": "config.go"
  }
}
```

参数 Schema 必须绑定程序版本。

升级程序后，旧参数定义不能默认继续有效。

---

# 5. 程序自动发现机制

这是通用平台非常重要的能力。

用户不应该每次接入程序都手工填写所有信息。

建议采用自动发现与用户确认相结合的方式。

## 5.1 自动发现输入

用户可以提供：

- Git Repository。
- Docker Image。
- Kubernetes Workload。
- 二进制文件。
- Helm Chart。
- 配置文件。
- 已运行的服务地址。
- 监控数据来源。

## 5.2 自动发现流程

```text
User Input
    |
    v
Program Discovery
    |
    +----> Source Detection
    |
    +----> Language Detection
    |
    +----> Build System Detection
    |
    +----> Dependency Detection
    |
    +----> Runtime Detection
    |
    +----> Deployment Detection
    |
    +----> Configuration Detection
    |
    v
Capability Assessment
    |
    v
Program Model Generation
    |
    v
User Confirmation
    |
    v
Program Registration
```

## 5.3 语言识别

可以结合：

- 文件扩展名。
- 项目构建文件。
- 编译产物。
- 依赖文件。
- 二进制特征。
- 运行时进程信息。

例如：

| 识别依据 | 语言 |
|---|---|
| go.mod | Go |
| CMakeLists.txt | C/C++ |
| pom.xml | Java |
| build.gradle | Java/Kotlin |
| pyproject.toml | Python |
| Cargo.toml | Rust |

需要注意：

一个项目可能同时包含多种语言。

例如 StarRocks 就不是单一语言项目。

因此 Program Model 应支持多语言混合工程。

## 5.4 自动发现结果不等于可信结果

每个发现项需要有来源和可信度：

```json
{
  "field": "language",
  "value": "go",
  "source": "go.mod",
  "confidence": 1.0,
  "verified": true
}
```

如果只是通过文件特征猜测，则应标记为待确认。

---

# 6. 多语言 Adapter 具体设计

## 6.1 Go Adapter

支持能力：

| 能力 | 工具 |
|---|---|
| 构建 | go build |
| 测试 | go test |
| CPU Profile | pprof |
| Heap Profile | pprof |
| Goroutine | pprof |
| Mutex | mutex profile |
| Block | block profile |
| 静态分析 | go vet、staticcheck |
| 依赖管理 | go mod |

重点分析：

- 对象分配。
- GC 压力。
- Goroutine 数量。
- Mutex 竞争。
- Channel 阻塞。
- 内存逃逸。
- 高频反射。
- 字符串和切片复制。

Go Adapter 可以将这些信息映射为统一的 Function、Allocation、Lock 和 Runtime 模型。

## 6.2 C/C++ Adapter

支持能力：

| 能力 | 工具 |
|---|---|
| 构建 | CMake、Ninja、Make |
| 编译 | Clang、GCC |
| CPU Profile | perf |
| Heap Profile | Heaptrack、jemalloc profiling |
| 内存检查 | ASan、LSan |
| 未定义行为 | UBSan |
| 静态分析 | Clang Static Analyzer |
| 代码覆盖率 | LLVM Coverage |

重点分析：

- 内存分配。
- 内存拷贝。
- Cache Miss。
- Branch Miss。
- 锁竞争。
- 原子操作。
- SIMD。
- 数据结构布局。
- 内存碎片。

C++ Adapter 需要支持符号解析和二进制 Build ID，否则很难将 Profile 映射到源码位置。

## 6.3 Java Adapter

支持能力：

| 能力 | 工具 |
|---|---|
| 构建 | Maven、Gradle |
| 测试 | JUnit |
| CPU Profile | JFR、async-profiler |
| Heap | Heap Dump、JFR |
| GC | GC Logs、JFR |
| 线程分析 | Thread Dump |
| 字节码 | ASM |
| 静态分析 | SpotBugs、Error Prone |

重点分析：

- 对象分配。
- GC。
- JIT 编译。
- 锁竞争。
- 线程池。
- 堆外内存。
- 类加载。
- 方法调用热点。

JVM 参数需要进行版本兼容性检查。

不能把不同 JDK 版本的参数定义混用。

## 6.4 Python Adapter

支持能力：

| 能力 | 工具 |
|---|---|
| 构建 | pip、uv、Poetry |
| 测试 | pytest |
| CPU Profile | cProfile、py-spy |
| Memory | tracemalloc、memray |
| 静态分析 | Ruff、mypy |
| Benchmark | pytest-benchmark |

重点分析：

- Python 对象数量。
- 引用计数。
- GC。
- GIL 竞争。
- C 扩展调用。
- 数据复制。
- 序列化。
- 算法复杂度。

Python Adapter 需要识别 C 扩展热点。

否则只分析 Python 层代码，可能无法找到真正的 CPU 消耗位置。

## 6.5 Rust Adapter

支持能力：

| 能力 | 工具 |
|---|---|
| 构建 | Cargo |
| 测试 | cargo test |
| Benchmark | Criterion |
| CPU Profile | perf、flamegraph |
| Memory | heap profiling 工具 |
| 静态分析 | Clippy |
| 依赖管理 | cargo metadata |

重点分析：

- Allocation。
- Ownership。
- Clone。
- Arc/Rc。
- Lock。
- Async Runtime。
- 数据结构布局。
- 不必要的复制。

---

# 7. Domain Adapter：复杂程序适配

Language Adapter 解决语言问题，Domain Adapter 解决程序自身的领域问题。

## 7.1 为什么需要 Domain Adapter

以 Pulsar 为例：

它包含：

- Broker。
- BookKeeper。
- ZooKeeper。
- Proxy。
- Producer。
- Consumer。

只使用 Java Adapter，可以分析 Broker 的 CPU 和 Heap，但无法理解：

- Topic。
- Subscription。
- Backlog。
- Ledger。
- Entry Cache。
- Broker 与 BookKeeper 的关系。

同样，StarRocks 不只是一个 C++ 程序。

还涉及：

- FE。
- BE。
- Tablet。
- Segment。
- Rowset。
- Compaction。
- Query。
- Load。

因此需要 Domain Adapter 建立领域模型。

## 7.2 Domain Adapter 组成

```text
Domain Adapter
    |
    +----> Component Model
    |
    +----> Topology Model
    |
    +----> Domain Metrics
    |
    +----> Domain Parameters
    |
    +----> Workload Generator
    |
    +----> Correctness Contract
    |
    +----> Cluster Operations
    |
    +----> Language Adapters
```

## 7.3 Pulsar Adapter

建议定义组件模型：

```text
Pulsar Cluster
    |
    +----> Broker
    |
    +----> BookKeeper
    |
    +----> ZooKeeper
    |
    +----> Proxy
    |
    +----> Producer
    |
    +----> Consumer
```

参数搜索和指标采集需要区分组件。

例如：

Broker：

- CPU。
- Heap。
- Direct Memory。
- Dispatcher。
- Managed Ledger。

BookKeeper：

- Journal。
- Ledger。
- Entry Cache。
- IO。
- Write Latency。

Producer/Consumer：

- Batching。
- Compression。
- Send Rate。
- Consume Rate。
- ACK。

正确性验证：

- 消息不丢失。
- 消息不重复，或满足配置的投递语义。
- ACK 语义不变。
- 持久化语义不变。
- Backlog 正常恢复。

## 7.4 StarRocks Adapter

建议组件模型：

```text
StarRocks Cluster
    |
    +----> FE
    |
    +----> BE
            |
            +----> Query
            |
            +----> Load
            |
            +----> Compaction
            |
            +----> Storage
```

Domain Adapter 需要理解：

- 表模型。
- 分区。
- Tablet。
- Rowset。
- Segment。
- Compaction。
- Query Profile。
- Load。
- FE/BE 拓扑。

调优时应支持不同目标：

```text
Optimization Scope:
  - FE
  - BE Query
  - BE Load
  - BE Compaction
  - Cluster
```

例如，针对 Compaction CPU 高的问题，Adapter 应能把 Compaction 任务指标与 BE CPU、查询 P99、磁盘 IO 联系起来。

这比只采集一个 BE CPU 使用率更有价值。

---

# 8. Benchmark Adapter 设计

Benchmark 是所有优化结论的事实来源。

因此 Benchmark 不应只是执行一个 Shell 命令。

建议定义标准 Benchmark Contract。

## 8.1 Benchmark Manifest

```json
{
  "benchmark_id": "uuid",
  "program_version": "uuid",
  "workload": {
    "type": "mixed",
    "dataset_hash": "sha256",
    "duration_seconds": 1800,
    "warmup_seconds": 300,
    "concurrency": 128,
    "request_rate": 10000
  },
  "environment": {
    "cpu": "fixed",
    "memory": "fixed",
    "numa_policy": "fixed",
    "kernel": "fixed"
  },
  "metrics": [
    "cpu_seconds",
    "peak_rss_bytes",
    "throughput",
    "p99_latency_ms",
    "error_rate"
  ],
  "correctness": {
    "enabled": true,
    "mode": "differential"
  }
}
```

## 8.2 Benchmark 生命周期

```text
Prepare
   |
   v
Environment Check
   |
   v
Dataset Preparation
   |
   v
Program Build
   |
   v
Correctness Precheck
   |
   v
Warmup
   |
   v
Benchmark
   |
   v
Metric Collection
   |
   v
Correctness Postcheck
   |
   v
Artifact Upload
   |
   v
Result Submission
```

## 8.3 Benchmark 统一结果

```json
{
  "experiment_id": "uuid",
  "status": "COMPLETED",
  "metrics": {
    "cpu_seconds_per_unit": 0.0008,
    "peak_rss_bytes": 1800000000,
    "throughput": 11000,
    "p99_latency_ms": 79,
    "error_rate": 0
  },
  "correctness": {
    "passed": true,
    "data_loss": false
  },
  "artifacts": [
    {
      "type": "cpu_profile",
      "uri": "s3://rsi/profiles/..."
    }
  ]
}
```

## 8.4 Benchmark 公平性

Adapter 必须确保：

- 相同数据集。
- 相同输入规模。
- 相同工作负载分布。
- 相同资源限制。
- 相同预热策略。
- 相同测试时间。
- 相同统计方法。

对于多进程和分布式程序，还需要记录整个实验的有效资源消耗。

不能只统计某一个进程的 CPU，然后将其当作整个程序的资源消耗。

---

# 9. Adapter 与 Worker 的部署架构

## 9.1 不建议把 Adapter 直接运行在 RSI Core 中

Adapter 可能执行：

- Shell 命令。
- 编译器。
- 测试程序。
- 目标程序。
- Profile 工具。
- 自定义 Benchmark。

这些都属于不可信执行环境。

建议：

```text
RSI Core
    |
    v
Adapter Manager
    |
    v
Experiment Manager
    |
    v
Worker Scheduler
    |
    +----> Go Worker
    |
    +----> C++ Worker
    |
    +----> Java Worker
    |
    +----> Distributed Worker
    |
    v
Sandbox
    |
    +----> Adapter
    |
    +----> Build
    |
    +----> Test
    |
    +----> Target Program
    |
    +----> Benchmark
```

## 9.2 Worker 镜像

可以按语言构建 Worker 镜像：

- rsi-worker-base。
- rsi-worker-go。
- rsi-worker-cpp。
- rsi-worker-java。
- rsi-worker-python。
- rsi-worker-rust。

镜像只预装必要工具。

不建议所有工具都塞进一个巨大镜像。

## 9.3 Sandbox 安全要求

必须限制：

- CPU。
- Memory。
- Disk。
- PID。
- Network。
- 文件系统。
- 凭据访问。
- 系统调用。

对于源码构建和不可信代码执行，优先使用隔离容器。

对于更高风险的任务，可以采用 Firecracker microVM 等更强隔离方案。

特别注意：

不能让 Adapter 直接获得生产集群管理员凭据。

生产操作必须通过受控的 Cluster Operation Gateway。

## 9.4 Worker 与 Adapter 通信

建议内部使用 gRPC。

异步任务采用：

```text
Worker
  |
  +----> Claim Job
  |
  +----> Heartbeat
  |
  +----> Execute
  |
  +----> Upload Artifact
  |
  +----> Submit Result
```

Worker 需要支持：

- Job Claim。
- Lease。
- Heartbeat。
- Cancel。
- Retry。
- Result Submission。

Worker 失联后由 Experiment Manager 恢复任务，而不是依赖 Adapter 自己维持所有状态。

---

# 10. Adapter 插件管理与版本兼容

## 10.1 Adapter Registry

建议维护：

- Adapter ID。
- Adapter Name。
- Adapter Version。
- SDK Version。
- Capability Manifest。
- Supported Language。
- Supported Runtime。
- Supported Program Version。
- Image Digest。
- Signature。
- Compatibility Status。

## 10.2 Adapter 版本管理

例如：

```text
go-adapter
  |
  +---- 1.0.0
  |
  +---- 1.1.0
  |
  +---- 1.2.0
```

不同版本可能支持不同的 Go Runtime 和工具链。

一个实验必须绑定 Adapter Version。

否则，同一程序在不同时间运行，可能因为 Adapter 实现变化而产生不同的分析结果。

## 10.3 Adapter 兼容性检查

建议包含：

1. SDK API 兼容性。
2. Runtime 兼容性。
3. OS 兼容性。
4. CPU Architecture 兼容性。
5. 工具版本兼容性。
6. Program Version 兼容性。

## 10.4 插件签名与可信度

Adapter 属于能够执行代码的插件。

建议：

- 只允许签名后的 Adapter 进入正式 Worker。
- 记录镜像 Digest。
- 记录源代码仓库和构建来源。
- 限制插件权限。
- 插件升级前执行 Contract Test。
- 支持 Adapter 回滚。

---

# 11. Adapter 自动化一致性测试

不能只验证 Adapter 能启动。

需要建立 Adapter Contract Test。

## 11.1 基础测试

- Manifest 能否解析。
- 能力声明是否完整。
- Program Discovery 是否正确。
- Environment Check 是否正确。
- 参数 Schema 是否有效。

## 11.2 执行测试

- Start/Stop 是否幂等。
- Health Check 是否可靠。
- Metrics 是否包含单位。
- Benchmark 是否返回标准结果。
- Artifact 是否成功上传。
- 错误是否结构化。

## 11.3 正确性测试

- 修改参数后业务行为是否保持。
- Patch 后测试是否通过。
- 结果是否可复现。
- 运行环境是否一致。

## 11.4 安全测试

- 是否可以访问未授权文件。
- 是否可以访问 Worker 凭据。
- 是否可以访问生产网络。
- 是否可以突破资源限制。
- 是否可以启动后台恶意进程。

## 11.5 兼容性测试

每个 Adapter 新版本都需要使用历史 Program Manifest 和 Contract Test Suite 进行回归。

---

# 12. 用户接入流程设计

最终用户不应该理解 Adapter 的内部实现。

平台应该提供统一的接入流程。

## 12.1 用户旅程

```text
Create Project
      |
      v
Add Program
      |
      v
Select Source
      |
      +----> Git Repository
      |
      +----> Docker Image
      |
      +----> Kubernetes Workload
      |
      +----> Binary
      |
      v
Automatic Discovery
      |
      v
Adapter Selection
      |
      v
Capability Assessment
      |
      v
Configure Workload
      |
      v
Configure Correctness Contract
      |
      v
Baseline Benchmark
      |
      v
Create Optimization Goal
      |
      v
Start RSI Task
```

## 12.2 用户提交信息

建议第一阶段只要求用户提供：

- 程序来源。
- 程序运行方式。
- 优化目标。
- Benchmark 输入或测试负载。
- 正确性验证方式。

其他信息尽量自动发现。

但必须明确：任意程序不可能在没有业务输入和正确性标准的情况下自动证明优化后行为完全等价。

因此，正确性 Contract 是接入过程中不可省略的关键环节。

## 12.3 自动接入和人工补充

自动发现可以识别：

- 语言。
- 构建系统。
- 依赖。
- 启动方式。
- 参数。
- 基础指标。

人工补充：

- 业务输入。
- 有效工作量定义。
- 正确性标准。
- 关键业务约束。
- 可接受的性能边界。

对于无法自动发现的内容，应明确标记为待配置，而不是让 AI 自行推断后当作事实。

---

# 13. 通用 Adapter 接入示例

下面以一个普通 Go 服务为例。

## 13.1 用户提供程序

```text
my-service/
  |
  +---- go.mod
  |
  +---- cmd/
  |
  +---- internal/
  |
  +---- config/
  |
  +---- Dockerfile
```

## 13.2 自动发现

Adapter 识别：

```json
{
  "language": "go",
  "build_system": "go",
  "runtime": "native",
  "entrypoint": "cmd/server",
  "test_command": "go test ./...",
  "profiling": [
    "pprof"
  ]
}
```

## 13.3 生成 Program Model

识别：

- Package。
- Function。
- Dependency。
- Build Flags。
- Config。
- Runtime Metrics。

## 13.4 用户定义优化目标

```json
{
  "objective": {
    "minimize": [
      "cpu_seconds_per_request",
      "peak_rss_bytes"
    ]
  },
  "constraints": {
    "throughput": {
      "min": 10000
    },
    "p99_latency_ms": {
      "max": 100
    }
  },
  "correctness": {
    "unit_test": true,
    "integration_test": true,
    "output_equivalence": true
  }
}
```

## 13.5 RSI 自动执行

```text
Baseline
   |
   v
pprof
   |
   v
Hotspot Analysis
   |
   v
Hypothesis Generation
   |
   v
Patch Generation
   |
   v
go test
   |
   v
Build
   |
   v
Benchmark
   |
   v
Evaluation
   |
   v
Keep or Reject
```

用户只需要查看每次优化的原因、修改内容和实验结果。

---

# 14. Pulsar 与 StarRocks Adapter 的组合方式

这里需要明确：复杂系统的 Domain Adapter 应复用语言 Adapter。

## 14.1 Pulsar

```text
Pulsar Domain Adapter
    |
    +----> Broker Java Adapter
    |
    +----> BookKeeper Java Adapter
    |
    +----> ZooKeeper Adapter
    |
    +----> Client Java Adapter
    |
    +----> Cluster Benchmark Adapter
```

Pulsar Domain Adapter 统一管理集群级优化目标。

例如：

CPU 和 Memory 降低，同时保证：

- Publish Throughput。
- Consume Throughput。
- Message Latency。
- Backlog Recovery。
- 消息持久化和投递语义。

## 14.2 StarRocks

```text
StarRocks Domain Adapter
    |
    +----> FE Java Adapter
    |
    +----> BE C++ Adapter
    |
    +----> Cluster Topology Adapter
    |
    +----> SQL Workload Adapter
    |
    +----> Storage Validation Adapter
```

StarRocks 的源码优化主要复用 C++ Adapter，FE 相关优化复用 Java Adapter。

Domain Adapter 额外提供：

- FE/BE 组件拓扑。
- Query Profile。
- Compaction Profile。
- 表结构和数据模型。
- SQL Workload。
- 集群健康检查。
- 数据一致性检查。

这样既能复用通用能力，又不会让 RSI Core 充满 StarRocks 专用逻辑。

---

# 15. Adapter SDK 目录结构建议

建议采用独立仓库或独立模块。

```text
rsi-adapter-sdk/
  |
  +---- core/
  |     |
  |     +---- adapter.py
  |     +---- context.py
  |     +---- result.py
  |     +---- manifest.py
  |     +---- exceptions.py
  |
  +---- contracts/
  |     |
  |     +---- program.json
  |     +---- parameter.json
  |     +---- benchmark.json
  |     +---- profile.json
  |
  +---- capabilities/
  |     |
  |     +---- discovery.py
  |     +---- profiling.py
  |     +---- benchmark.py
  |     +---- build.py
  |     +---- correctness.py
  |
  +---- testing/
  |     |
  |     +---- contract_test.py
  |
  +---- examples/
  |
  +---- adapters/
        |
        +---- go/
        |
        +---- cpp/
        |
        +---- java/
        |
        +---- python/
        |
        +---- rust/
        |
        +---- pulsar/
        |
        +---- starrocks/
```

Language Adapter 和 Domain Adapter 可以独立发布。

SDK 负责定义协议，不应该把所有语言工具依赖都引入 SDK 核心。

---

# 16. 第一阶段研发实施计划

不建议同时开发所有语言 Adapter。

建议按三个阶段实施。

## Phase 1：建立通用接入协议

目标：让普通程序可以接入。

开发：

- Adapter SDK。
- Capability Manifest。
- Program Discovery。
- Program Model。
- Worker Protocol。
- Benchmark Contract。
- Contract Test。

优先实现 Go Adapter。

原因是 Go 工程的构建、测试和 Profiling 流程相对统一，适合作为第一套完整实现。

## Phase 2：扩展多语言

开发：

- C++ Adapter。
- Java Adapter。
- Python Adapter。
- Rust Adapter。

重点验证统一模型是否能够覆盖不同语言的程序结构和运行时行为。

## Phase 3：复杂系统接入

开发：

- Pulsar Domain Adapter。
- StarRocks Domain Adapter。
- 集群拓扑。
- 多组件指标。
- 集群级 Benchmark。
- 跨组件资源约束。
- 安全的配置变更和回滚。

这一阶段真正验证平台是否具备通用分布式系统调优能力。

---

# 17. 本章最终设计结论

Adapter 体系决定 RSI 是否真正通用。

最终架构建议：

```text
                RSI Core
                    |
             Unified Program Model
                    |
              Adapter Manager
                    |
         +----------+----------+
         |                     |
         v                     v
   Language Adapter      Domain Adapter
         |                     |
    +----+----+           +----+----+
    |    |    |           |         |
   Go   C++  Java       Pulsar   StarRocks
    |    |    |           |         |
    +----+----+-----------+---------+
                    |
                    v
               Worker SDK
                    |
                    v
              Sandbox Runtime
                    |
                    v
           Build / Test / Profile
                    |
                    v
                Benchmark
                    |
                    v
                Evaluator
```

需要坚持五条原则：

1. RSI Core 不直接依赖任何具体编程语言。
2. Language Adapter 负责语言工具链，Domain Adapter 负责领域语义。
3. 所有 Adapter 都必须声明能力，并通过 Contract Test。
4. 不具备某项能力时明确降级，不允许 Agent 绕过协议。
5. 所有源码修改、构建、Benchmark 和集群操作都必须在受控 Worker 中执行。

**最终效果是：接入一个新程序，主要工作应该是提供或配置 Adapter，而不是重新开发一套自动调优系统。**