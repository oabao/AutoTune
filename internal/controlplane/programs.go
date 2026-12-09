package controlplane

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
	"rsi-platform/internal/benchmark"
)

// programDef 是可优化程序的声明式元数据（唯一事实源，非逻辑硬编码）。
//
// 三个来源，在 Registry 里同构（同一份 programDef 切片，解析/执行链路完全一致）：
//
//	语言类内置程序  builtinPrograms()（Builtin=true，每次启动按代码同步）
//	领域型内置程序  Composition Root 注入的 adapter.ProgramDecl（同样 Builtin=true）
//	用户程序       POST /api/v1/programs 注册并落库（Builtin=false，启动时从 DB 回载）
type programDef struct {
	ID            string
	Name          string
	Language      string // 主语言（展示值："Go"/"Python"/"C++"/"Java"）
	AdapterID     string // 可选：解析该程序使用的 Adapter ID（空 = 按语言解析，内置 demo 的路径）
	Minimize      []string
	Workers       int
	WarmupSeconds int                       // 预热时长（D04 §10.1，由程序声明；0 = 不预热）
	ProgramType   string                    // service/cli/distributed（供资源链 + 组合）
	SourceType    string                    // binary/docker/source
	DomainAdapter string                    // 可选：领域 Adapter ID（如 "svc-domain-adapter"）
	Evolution     adapter.EvolutionContract // P2 演进契约声明（代码只作种子/缺失回填）
	ContextConfig map[string]interface{}    // 程序上下文默认配置（声明化）
	// BuildSpec 是内置程序声明的默认构建/测试/验证契约（nil = 无）。
	//
	// 为什么需要它：语言 Adapter 通过 adapter.ContractWorkDir(ctx) 定位「工程根」，
	// 逻辑是 WorkDir + BuildSpec.SourceDir（SourceDir 为空时退化成 WorkDir = 仓库根）。
	// 源码型程序（SourceType=source）若不声明 SourceDir，Adapter 会去仓库根找
	// package.json / Cargo.toml / *.csproj / composer.json，必然找不到 → 基线校验失败。
	// 该字段只影响内存态（代码即事实源），用户通过 API 配置的 build_spec 落库后仍优先。
	BuildSpec    *adapter.BuildSpec
	Environments *adapter.ProgramEnvironments // 编译/运行/压测客户端三类环境（nil = 全部本机执行）
	LoadMatrix   *benchmark.LoadMatrix        // 负载矩阵（nil = 走单场景 Benchmark 历史路径）
	Builtin      bool                         // 是否内置程序（内置不可删除）
	CreatedAt    time.Time                    // 注册时间（展示用；内置程序为进程启动时间）
	UpdatedAt    time.Time                    // 最后更新时间（展示用）

	// EvolutionVersion is the DB row version, independent of the contract's Version.
	EvolutionVersion int64
}

// 程序注册相关错误（供 HTTP 层映射状态码）。
var (
	// ErrProgramNotFound 程序不存在。
	ErrProgramNotFound = errors.New("程序不存在")
	// ErrBuiltinProgram 内置程序不允许该操作（当前语义：不可删除）。
	ErrBuiltinProgram = errors.New("内置程序不允许该操作")
	// ErrProgramExists 程序 ID 已被占用。
	ErrProgramExists = errors.New("程序 ID 已存在")
	// ErrEmptyProgramID 程序 ID 为空。
	ErrEmptyProgramID = errors.New("程序 ID 不能为空")
	// ErrEnvNotIsolated 保留给未来的「强制隔离」开关（当前只告警不阻断）。
	ErrEnvNotIsolated = errors.New("程序环境未隔离")
)

// defaultIsolationWarning 是用户程序完全没配置环境时的告警文案。
const defaultIsolationWarning = "该程序未配置执行环境：被测程序与压测客户端都在平台同机进程执行，" +
	"平台自身负载会干扰吞吐/延迟测量；建议为该程序配置 runtime/client 独立环境。"

// capabilityLabel 将 Cap* 常量映射为可读标签。
var capabilityLabel = map[string]string{
	adapter.CapProgramDiscovery:        "程序发现",
	adapter.CapParameterDiscovery:      "参数发现",
	adapter.CapRuntimeTuning:           "运行时调优",
	adapter.CapProfiling:               "性能剖析",
	adapter.CapBenchmark:               "基准测试",
	adapter.CapCorrectnessValidation:   "正确性校验",
	adapter.CapSourceAnalysis:          "源码分析",
	adapter.CapSourcePatch:             "源码补丁",
	adapter.CapBuild:                   "构建",
	adapter.CapDependencyTuning:        "依赖调优",
	adapter.CapDistributedOptimization: "分布式优化",
	// 领域能力（D03 §3.5）。
	adapter.CapDomainCompactionMetrics:  "Compaction 指标",
	adapter.CapDomainQueryProfile:       "查询 Profile",
	adapter.CapDomainConfigRollback:     "配置安全变更与回滚",
	adapter.CapDomainDataValidation:     "数据正确性验证",
	adapter.CapDomainMessageIntegrity:   "消息完整性验证",
	adapter.CapDomainRecoveryValidation: "故障恢复验证",
	adapter.CapDomainBrokerMetrics:      "Broker 发布/消费/积压指标",
}

// Registry 管理可优化程序与 Adapter 组合解析。
//
// 并发约定：
//   - programs / buildSpecs 由 mu 保护（HTTP 层可并发增删改查程序）；
//   - resolutions 由 resolveMu 保护（Resolve 内部使用），两者不嵌套持有，
//     故不存在锁序反转。
type Registry struct {
	demoBin string
	workDir string

	writeMu      sync.Mutex   // serialize local registry writes through commit and cache publication
	builtinSeeds []programDef // startup declarations, including injected programs

	mu         sync.RWMutex
	programs   []programDef
	buildSpecs map[string]*adapter.BuildSpec // 程序 → 构建/测试/验证契约（用户输入，D03 §3.3 + D06 §4.6）

	registry    *adapter.Registry // Adapter 唯一事实源（Composition Root 注入）
	resolveMu   sync.Mutex
	resolutions map[string]*Resolution // 程序 → 组合解析缓存（复用连接池 + 保留领域能力状态）
}

// NewRegistryWithAdapters 注入 adapter.Registry（唯一事实源）与出厂程序声明。
//
// extra 是 Composition Root 声明的领域型内置程序（见 adapter.ProgramDecl）。
// 为什么用变参：Core 只提供「接收能力」，不规定调用方有没有领域程序 ——
// 无领域程序的部署（纯语言 demo）与 9 个既有测试调用点都无需改动。
func NewRegistryWithAdapters(workDir, demoBin string, areg *adapter.Registry, extra ...adapter.ProgramDecl) *Registry {
	if areg == nil {
		areg = adapter.NewRegistry()
	}
	now := time.Now().UTC()
	builtins := append(builtinPrograms(), programDefsFromDecls(extra)...)
	// 内置程序声明的默认构建契约随代码生效（无需落库）；用户通过 API 配置的
	// build_spec 会在 SyncPrograms 时覆盖同名项（DB 有值才覆盖，避免清空默认值）。
	buildSpecs := make(map[string]*adapter.BuildSpec, len(builtins))
	for i := range builtins {
		builtins[i].Builtin = true
		builtins[i].CreatedAt = now
		builtins[i].UpdatedAt = now
		if builtins[i].BuildSpec != nil {
			buildSpecs[builtins[i].ID] = builtins[i].BuildSpec
		}
	}
	return &Registry{
		demoBin:      demoBin,
		workDir:      workDir,
		buildSpecs:   buildSpecs,
		registry:     areg,
		resolutions:  make(map[string]*Resolution),
		builtinSeeds: builtins,
		programs:     append([]programDef(nil), builtins...),
	}
}

// NewRegistry 兼容旧签名：内部使用空 adapter.Registry（供测试/降级）。
func NewRegistry(workDir, demoBin string) *Registry {
	return NewRegistryWithAdapters(workDir, demoBin, adapter.NewRegistry())
}

// demoEvolutionContract 是 9 个语言 demo 的 P2 声明（L2 / T3 / S5 / V2 / A）。
//
// go-demo 在 builtinPrograms() 内使用内联字面量（M-AD 的锚点要求它能被单独
// 置空 Scopes）；其余 demo 复用本函数。五项实际值与 §4 Q7 表一致。
func demoEvolutionContract() adapter.EvolutionContract {
	return adapter.EvolutionContract{
		Version:            1,
		Declared:           true,
		MaxLevel:           adapter.LevelL2,
		Scopes:             []string{"runtime", "env", "jvm", "build", "dynamic"},
		AllowedChangeTypes: []string{"PARAMETER", "CONFIG", "SOURCE"},
		VerificationByLevel: map[string]string{
			"L1": "verification.l1.default",
			"L2": "verification.l2.source",
		},
		ApprovalLevel: "create_program",
	}
}

// builtinPrograms 是内置程序的声明式数据源（唯一事实源，非逻辑硬编码）。
//
// 新增程序 = 加 1 条数据 + 注册 1 个 Adapter + 1 份能力声明，无需改核心逻辑。
// 注意：
//   - 解析（Resolve）只看 Language / DomainAdapter，不看 AdapterID，因此填真实 AdapterID
//     不会改变执行路径（零回归）；
//   - AdapterID 必须填「真实已注册」的 ID，供前端展示与「负载维度」查找使用
//     （历史上有过回退成 <程序ID>-adapter 的做法，那个 ID 并不存在，会让维度查不到）。
//   - 这里**只放语言类示例程序**：领域型（distributed/docker）内置程序由
//     Composition Root 通过 adapter.ProgramDecl 注入（platform-positioning §10.1/§10.4）。
//     把产品条目加回本函数会让守卫立刻变红。
func builtinPrograms() []programDef {
	return []programDef{
		{ID: "go-demo", Name: "Go 示例程序（并行求和负载）", Language: "Go", AdapterID: "go-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 32, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary", ContextConfig: map[string]interface{}{"command": "$demoBin", "size": 1000000, "workers": 32}, Evolution: adapter.EvolutionContract{Version: 1, Declared: true, MaxLevel: adapter.LevelL2, Scopes: []string{"runtime", "env", "jvm", "build", "dynamic"}, AllowedChangeTypes: []string{"PARAMETER", "CONFIG", "SOURCE"}, VerificationByLevel: map[string]string{"L1": "verification.l1.default", "L2": "verification.l2.source"}, ApprovalLevel: "create_program"}},
		{ID: "py-demo", Name: "Python 示例程序（求和负载）", Language: "Python", AdapterID: "python-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 4, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary", ContextConfig: map[string]interface{}{"size": 1000000, "workers": 4}, Evolution: demoEvolutionContract()},
		{ID: "cpp-demo", Name: "C++ 示例程序（求和负载）", Language: "C++", AdapterID: "cpp-adapter", Minimize: []string{"cpu_seconds"}, Workers: 1, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary", Evolution: demoEvolutionContract()},
		{ID: "java-demo", Name: "Java 示例程序（求和负载）", Language: "Java", AdapterID: "java-adapter", Minimize: []string{"cpu_seconds"}, Workers: 1, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary", Evolution: demoEvolutionContract()},
		// 新增语言（C#/JS/Rust/PHP）的示例程序：SourceType=source（源码进、平台构建后运行），
		// AdapterID 必须与各适配器 Manifest 声明的 ID 完全一致，否则前端按 AdapterID
		// 查「负载维度」会查不到（历史坑：<程序ID>-adapter 这种凭空拼出来的 ID 并不存在）。
		// ContextConfig 填的是「相对工程根」的默认值：entry 指向工程内的入口脚本，
		// size/workers/iterations(rounds) 与各自适配器的调优维度默认值保持一致；
		// 工程根由注册程序时的 BuildSpec.SourceDir 指定（如 examples/js-demo），
		// 因此这里刻意不写死 "examples/xxx-demo" 绝对/半绝对路径。
		// R5 坑：BuildCommand 的 -o 必须与 csharpadapter.outputDirOf 的默认值
		// （<SourceDir>/bin/rsi-publish）一致，否则「构建成功但 locateArtifacts 找不到产物」，
		// 运行链路会回退到按需 publish 并撞工具链门禁。
		// 跨包一致性由 csharpadapter/programs_contract_test.go 守住。
		{ID: "csharp-demo", Name: "C# 示例程序（并行求和负载）", Language: "C#", AdapterID: "csharp-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 8, WarmupSeconds: 1, ProgramType: "service", SourceType: "source", ContextConfig: map[string]interface{}{"size": 1000000, "workers": 8, "iterations": 5}, BuildSpec: &adapter.BuildSpec{ExecutablePath: "bin/rsi-publish/csharp-demo", SourceDir: "examples/csharp-demo", BuildSystem: "dotnet", BuildCommand: "dotnet publish -c Release -o bin/rsi-publish", BuildTimeoutSeconds: 600}, Evolution: demoEvolutionContract()},
		{ID: "js-demo", Name: "JavaScript 示例程序（并行求和负载）", Language: "JavaScript", AdapterID: "js-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 4, WarmupSeconds: 1, ProgramType: "service", SourceType: "source", ContextConfig: map[string]interface{}{"entry": "index.js", "mode_flag": "--mode", "size": 1000000, "workers": 4, "uv_threadpool_size": 4, "rounds": 5}, BuildSpec: &adapter.BuildSpec{ExecutablePath: "dist/index.js", SourceDir: "examples/js-demo", BuildSystem: "npm", BuildCommand: "npm run build --if-present", BuildTimeoutSeconds: 300}, Evolution: demoEvolutionContract()},
		// js-serve-demo 是 serve 评测（平台在客户端环境独立发压）的**真机载体**（设计 F2 / B7）。
		//
		// # 为什么另立一个 program ID，而不是给 js-demo 配 Environments
		//
		// js-demo 的 `Environments == nil`（全本机执行 → ResolveEvalMode 判 once）不是
		// 「忘了配」，而是**被断言保护的现状**：4 个 demo 验证脚本 + 多条验收断言都以它
		// 的 once 行为为基准。改它的 Environments 会让那些脚本集体回归。独立 ID 换来
		// 独立的 workDir / 容器名 / 指标口径，两条评价路径互不干扰（设计 F2 明令不动 js-demo）。
		//
		// # 为什么复用 examples/js-demo 的源码而不复制一份
		//
		// 该工程的 `/healthz` 与 `GET /`（每次真跑一轮负载并回自校验字段）是 jsadapter
		// 的 ServeEndpoint（8080）+ VerifyProbe 语义的**唯一契约来源**。复制一份源码就等于
		// 让两份实现各自漂移：探针契约一破，serve 正确性门禁会在「看起来正常」的情况下失效。
		//
		// # 为什么 Environments 必须非 nil 且 runtime=docker
		//
		// ResolveEvalMode 的三重条件是「Adapter 实现 LoadDriver + 声明 ServeEndpoint +
		// runtime 是 docker」。js 适配器已满足前两条（恒声明 8080），唯独第三条要由程序
		// 配置给出来；不配的话判定永远回退 once（reason=未配置 runtime 环境），这个程序
		// 就成了第二个 js-demo，白加。
		//
		// client 也配 docker 的理由：serve 的语义是「长驻稳态 + 压测与观测量隔离」，压测
		// 客户端跑在宿主会与平台自身负载争抢 CPU（IsolationWarning 的原始动机）；且只有
		// docker×docker 才会走任务专属压测网络（adapter.NeedsEvalNetwork），这条链路是
		// T05 真机验证里必须被真跑的路径。
		//
		// 镜像刻意用本机已存在的引用（运行时 node:20-alpine 镜像 / 客户端仅需 sh + 静态
		// 的 rsi-loadgen，故用 alpine）：内网环境拉不动公共仓库，配置成拉不到的镜像会让
		// 真机验证变成「环境问题」而不是「代码问题」。
		//
		// # 为什么 Minimize 是 serve 口径的指标名
		//
		// serve 产出的是 latency_p99_ms / cpu_seconds / error_rate（见 benchmark 的
		// serve 指标常量与 adapter 的内置压测指标白名单），**不是** once 的 latency_ms /
		// memory_bytes。用错名字的后果是 evaluator 的回归判定查不到基线指标而整段跳过——
		// 报告看起来「没有回归」，实际是没判。
		// throughput **只能**进 Constraints（如 throughput >= X）：evaluator 的
		// `cand > base*(1+阈值)` 判定假设 Minimize 里全是「越小越好」的指标，把吞吐放进来
		// 会把「变快」判成「变差」（设计 B5 第 3 条约束）。
		{
			ID:            "js-serve-demo",
			Name:          "JavaScript serve 示例程序（长驻 HTTP 服务，serve 评测载体）",
			Language:      "JavaScript",
			AdapterID:     "js-adapter",
			Minimize:      []string{"latency_p99_ms", "cpu_seconds"},
			Workers:       4,
			WarmupSeconds: 3, // 设计 F6：预热下限 3s（低于它容器 JIT/连接池还没进入稳态，前几个窗口会失真）
			Evolution:     demoEvolutionContract(),
			ProgramType:   "service",
			SourceType:    "source",
			ContextConfig: map[string]interface{}{
				// entry / mode_flag 必须保留：serve 命令靠 `--mode=serve` 才进入长驻 HTTP 分支，
				// 缺了它 js-demo 会按 once 跑完就退出，容器随即消失（就绪门禁会如实失败）。
				"entry":     "index.js",
				"mode_flag": "--mode",
				// size 从 js-demo 的 1000000 调到 100000：serve 模式每次 `GET /` 都真跑一次
				// size×rounds 的并行求和，单请求越短 → 单位窗口能采到的请求越多。
				//
				// 实测口径（T05 真机验证，1 核容器 `docker run --cpus=1`，顺序 10 次 GET /）：
				// 均值 0.266s / min 0.212s / p90 0.315s / max 0.379s ⇒ 顺序吞吐约 3.8 req/s。
				// 因此默认 8s 窗口只够采到 **约 20 个请求**（并发能提高吞吐，但压测端与
				// 被测端争抢同一颗核，总量不会数量级变化），并不是"数百个"。
				// 这个样本量足以让 p99 作为**方向性**指标使用，但不足以做精细统计——
				// 已在验收报告里记为已知限制（要更细就调大 CPULimit 或减小 rounds，属后续调优，
				// 不在程序声明里预先调掉，避免把未经验证的参数写进产品配置）。
				// 1e6×5 时单请求长 5 倍以上，窗口内样本更少，p99 基本没有统计意义。
				"size": 100000,
				// rounds 保持 5（与 js-demo 同量级，便于两个程序横向对照），仍在 js 适配器
				// 声明的负载维度取值内（1/5/10），因此矩阵调优时也能正常枚举。
				"rounds":             5,
				"workers":            4,
				"uv_threadpool_size": 4,
			},
			// ExecutablePath：serve 型跑的是同一个 dist 产物（F8 要求显式声明）
			BuildSpec: &adapter.BuildSpec{SourceDir: "examples/js-demo", BuildSystem: "npm", BuildCommand: "npm run build --if-present", ExecutablePath: "dist/index.js", BuildTimeoutSeconds: 300},
			Environments: &adapter.ProgramEnvironments{
				Runtime: &adapter.Environment{
					Kind:  adapter.EnvDocker,
					Image: "docker.1ms.run/library/node:20-alpine",
					// CPU 限 1 核：让 cpu_seconds 与 p99 的对照有稳定分母（多核下同一份负载的
					// 排队情况随平台负载漂移，跨候选不可比）。实测的 0.27s/请求就是 1 核。
					CPULimit: 1,
					// 刻意不设内存上限（0 = 不限）：js 适配器的可调维度里有 max_old_space_size
					// （默认 2048MB），设一个偏紧的 cgroup 上限会让「堆调大了」的候选因 OOM 被
					// 淘汰，而报告会显示成「性能更差」——评价结论被环境配置污染。
					// 资源侧仍能采到 memory_peak_bytes（cgroup 计数器与是否设上限无关）。
				},
				Client: &adapter.Environment{
					Kind:  adapter.EnvDocker,
					Image: "alpine:latest",
				},
			},
		},
		{ID: "rust-demo", Name: "Rust 示例程序（并行求和负载）", Language: "Rust", AdapterID: "rust-adapter", Minimize: []string{"cpu_seconds", "binary_bytes"}, Workers: 8, WarmupSeconds: 1, ProgramType: "service", SourceType: "source", ContextConfig: map[string]interface{}{"size": 1000000, "workers": 8, "iterations": 5}, BuildSpec: &adapter.BuildSpec{ExecutablePath: "target/release/rust-demo", SourceDir: "examples/rust-demo", BuildSystem: "cargo", BuildCommand: "cargo build --release", BuildTimeoutSeconds: 600}, Evolution: demoEvolutionContract()},
		{ID: "php-demo", Name: "PHP 示例程序（求和负载）", Language: "PHP", AdapterID: "php-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 1, WarmupSeconds: 1, ProgramType: "service", SourceType: "source", ContextConfig: map[string]interface{}{"entry": "index.php", "size": 1000000, "rounds": 5}, BuildSpec: &adapter.BuildSpec{ExecutablePath: "index.php", SourceDir: "examples/php-demo", BuildSystem: "composer", BuildCommand: "composer install --no-interaction --no-dev || true", BuildTimeoutSeconds: 300}, Evolution: demoEvolutionContract()},
	}
}

// programDefsFromDecls 把 Composition Root 的程序声明转成 programDef。
//
// 只做字段搬运，不做任何校验：声明的 AdapterID / DomainAdapter 是否已注册，
// 由调用方（Composition Root 的漂移守卫）与运行期的 Resolve 负责。
// 刻意不在这里 import 任何具体 Adapter，也不认识任何具体 ID。
//
// 消费点：NewRegistryWithAdapters。
func programDefsFromDecls(decls []adapter.ProgramDecl) []programDef {
	out := make([]programDef, 0, len(decls))
	for _, d := range decls {
		out = append(out, programDef{
			ID:            d.ID,
			Name:          d.Name,
			Language:      d.Language,
			AdapterID:     d.AdapterID,
			Minimize:      d.Minimize,
			ProgramType:   d.ProgramType,
			SourceType:    d.SourceType,
			DomainAdapter: d.DomainAdapter,
			Evolution:     d.Evolution,
		})
	}
	return out
}

// Programs 返回前端程序列表（内置在前，用户注册的在后）。
func (r *Registry) Programs() []Program {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Program, 0, len(r.programs))
	for i := range r.programs {
		out = append(out, r.programDTO(&r.programs[i]))
	}
	return out
}

// ProgramInfo 返回单个程序的详情（含环境配置与构建契约）；不存在时 ok=false。
func (r *Registry) ProgramInfo(id string) (Program, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for i := range r.programs {
		if r.programs[i].ID == id {
			return r.programDTO(&r.programs[i]), true
		}
	}
	return Program{}, false
}

// programDTO 将 programDef 转为前端 DTO（调用方必须已持有 mu 读锁或写锁）。
func (r *Registry) programDTO(p *programDef) Program {
	adapterID := p.AdapterID
	if adapterID == "" {
		// 内置 demo 的历史约定：adapter 字段展示为 <id>-adapter。
		adapterID = p.ID + "-adapter"
	}
	createdAt, updatedAt := "", ""
	if !p.CreatedAt.IsZero() {
		createdAt = p.CreatedAt.UTC().Format(time.RFC3339)
	}
	if !p.UpdatedAt.IsZero() {
		updatedAt = p.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return Program{
		ID:            p.ID,
		Name:          p.Name,
		Language:      p.Language,
		Minimize:      p.Minimize,
		Status:        "READY",
		Adapter:       adapterID,
		AdapterID:     p.AdapterID,
		Workers:       p.Workers,
		WarmupSeconds: p.WarmupSeconds,
		ProgramType:   p.ProgramType,
		SourceType:    p.SourceType,
		DomainAdapter: p.DomainAdapter,
		ContextConfig: copyConfig(p.ContextConfig),

		EvolutionContract: adapter.CloneEvolutionContract(p.Evolution),
		rowVersion:        p.EvolutionVersion,
		// 与 Registry.Context 同一理由：不要把注册表对象的指针交出去。
		// DTO 目前只用于序列化（只读），但「只读」是靠调用方自觉，不是靠类型保证 ——
		// 某个 handler 顺手改一下 dto.BuildSpec 就会回写注册表。拷贝成本可忽略。
		Environments:   adapter.CloneEnvironments(p.Environments),
		BuildSpec:      adapter.CloneBuildSpec(r.buildSpecs[p.ID]),
		LoadMatrix:     p.LoadMatrix,
		LoadDimensions: loadDimensionsOf(r.registry, p.AdapterID, p.DomainAdapter, adapterID, p.ID+"-adapter"),
		Builtin:        p.Builtin,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}
}

// copyConfig 深拷贝 ContextConfig（避免调用方修改 DTO 时污染 Registry 内部状态）。
func copyConfig(cfg map[string]interface{}) map[string]interface{} {
	if cfg == nil {
		return nil
	}
	out := make(map[string]interface{}, len(cfg))
	for k, v := range cfg {
		out[k] = v
	}
	return out
}

// findLocked 返回程序定义的副本（调用方必须已持有 mu）。
//
// 返回副本而非切片元素指针：程序切片会因注册/删除而重新分配，
// 直接返回元素指针会让调用方读到失效内存或被并发写入撕裂。
func (r *Registry) findLocked(id string) *programDef {
	if i := r.programIndexLocked(id); i >= 0 {
		cp := r.programs[i]
		return &cp
	}
	return nil
}

// find 返回程序定义的副本（不存在返回 nil）。
func (r *Registry) find(id string) *programDef {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.findLocked(id)
}

// Exists 判断程序是否存在。
func (r *Registry) Exists(id string) bool { return r.find(id) != nil }

// Name 返回程序名称。
func (r *Registry) Name(id string) string {
	if p := r.find(id); p != nil {
		return p.Name
	}
	return id
}

// Language 返回程序主语言（go-demo=Go、cpp-demo=C++、java-demo=Java）。
func (r *Registry) Language(id string) string {
	if p := r.find(id); p != nil {
		return p.Language
	}
	return "Unknown"
}

// WarmupSeconds 返回程序声明的预热时长（D04 §10.1，0 = 不预热）。
func (r *Registry) WarmupSeconds(id string) int {
	if p := r.find(id); p != nil {
		return p.WarmupSeconds
	}
	return 0
}

// SourceType 返回程序源码/制品类型（binary/docker/source）。
func (r *Registry) SourceType(id string) string {
	if p := r.find(id); p != nil {
		return p.SourceType
	}
	return ""
}

// ProgramType 返回程序类型（service/cli/distributed）。
func (r *Registry) ProgramType(id string) string {
	if p := r.find(id); p != nil {
		return p.ProgramType
	}
	return ""
}

// Builtin 判断程序是否内置（内置程序不可删除）。
func (r *Registry) Builtin(id string) bool {
	if p := r.find(id); p != nil {
		return p.Builtin
	}
	return false
}

// RegisterProgram 注册一个用户程序（内存态；持久化由 HTTP 层负责）。
//
// 调用方必须已完成 Adapter 存在性 / minimize 非空等业务校验；
// 本方法只负责 ID 唯一性与写入，错误可用 errors.Is 判定。
func (r *Registry) RegisterProgram(def programDef) error {
	if strings.TrimSpace(def.ID) == "" {
		return ErrEmptyProgramID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.findLocked(def.ID) != nil {
		return fmt.Errorf("%w: %s", ErrProgramExists, def.ID)
	}
	now := time.Now().UTC()
	if def.CreatedAt.IsZero() {
		def.CreatedAt = now
	}
	def.UpdatedAt = now
	def.Builtin = false
	r.programs = append(r.programs, def)
	return nil
}

// UpdateProgram 全量更新已有程序（内置程序的 Builtin 标记与 ID 不可变）。
//
// 更新后清空组合解析缓存：language / adapter 可能已变化，旧 Resolution 已失效。
func (r *Registry) UpdateProgram(id string, def programDef) error {
	r.mu.Lock()
	idx := r.programIndexLocked(id)
	if idx < 0 {
		r.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrProgramNotFound, id)
	}
	def.ID = id
	def.Builtin = r.programs[idx].Builtin
	def.CreatedAt = r.programs[idx].CreatedAt
	def.UpdatedAt = time.Now().UTC()
	r.programs[idx] = def
	r.mu.Unlock()

	r.InvalidateResolutions()
	return nil
}

func (r *Registry) programIndexLocked(id string) int {
	for i := range r.programs {
		if r.programs[i].ID == id {
			return i
		}
	}
	return -1
}

// publishProgram installs one coherent snapshot, including rows created by
// another instance after this registry started.
func (r *Registry) publishProgram(def programDef, spec *adapter.BuildSpec) Program {
	r.mu.Lock()
	if idx := r.programIndexLocked(def.ID); idx >= 0 {
		r.programs[idx] = def
	} else {
		r.programs = append(r.programs, def)
	}
	if spec == nil {
		delete(r.buildSpecs, def.ID)
	} else {
		r.buildSpecs[def.ID] = spec
	}
	info := r.programDTO(&def)
	r.mu.Unlock()
	r.InvalidateResolutions()
	return info
}

// GetEvolutionContract 返回程序演进契约的深拷贝；未知程序返回 false。
//
// 深拷贝是契约冻结的前提：调用方拿到副本后可安全注入 Runner/Engine，
// 不会因后续 Registry 更新而改变已冻结的语义。
func (r *Registry) GetEvolutionContract(id string) (adapter.EvolutionContract, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for i := range r.programs {
		if r.programs[i].ID == id {
			return adapter.CloneEvolutionContract(r.programs[i].Evolution), true
		}
	}
	return adapter.EvolutionContract{}, false
}

// DeleteProgram 删除一个用户程序（内置程序返回 ErrBuiltinProgram）。
func (r *Registry) DeleteProgram(id string) error {
	r.mu.Lock()
	idx := r.programIndexLocked(id)
	if idx < 0 {
		r.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrProgramNotFound, id)
	}
	if r.programs[idx].Builtin {
		r.mu.Unlock()
		return fmt.Errorf("%w: %s", ErrBuiltinProgram, id)
	}
	r.programs = append(r.programs[:idx], r.programs[idx+1:]...)
	delete(r.buildSpecs, id)
	r.mu.Unlock()

	r.InvalidateResolutions()
	return nil
}

// LoadUserPrograms 用 DB 里的用户程序覆盖内存态（保留全部内置程序）。
//
// 与内置程序 / 互相重名的用户程序会被忽略（内置优先，先到先得），
// 保证 DB 里的脏数据不会把 6 个内置 demo 挤掉（零回归铁律）。
func (r *Registry) LoadUserPrograms(defs []programDef) {
	r.mu.Lock()
	kept := make([]programDef, 0, len(r.programs)+len(defs))
	seen := make(map[string]bool, len(r.programs)+len(defs))
	for _, p := range r.programs {
		if !p.Builtin {
			continue
		}
		kept = append(kept, p)
		seen[p.ID] = true
	}
	for _, d := range defs {
		if strings.TrimSpace(d.ID) == "" || seen[d.ID] {
			continue // 与内置/已加载程序重名 → 跳过（内置优先）
		}
		d.Builtin = false
		if d.CreatedAt.IsZero() {
			d.CreatedAt = time.Now().UTC()
		}
		if d.UpdatedAt.IsZero() {
			d.UpdatedAt = d.CreatedAt
		}
		kept = append(kept, d)
		seen[d.ID] = true
	}
	r.programs = kept
	r.mu.Unlock()

	r.InvalidateResolutions()
}

// SetBuildSpec 设置程序的构建/测试/验证契约（用户输入，D03 §3.3 + D06 §4.6）。
func (r *Registry) SetBuildSpec(programID string, spec *adapter.BuildSpec) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if spec == nil {
		delete(r.buildSpecs, programID)
		return
	}
	r.buildSpecs[programID] = spec
}

// GetBuildSpec 返回程序的构建/测试/验证契约（无则 nil）。
func (r *Registry) GetBuildSpec(programID string) *adapter.BuildSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.buildSpecs[programID]
}

// LoadMatrix 返回程序声明的负载矩阵（未配置返回 nil，调用方应回退到单场景路径）。
func (r *Registry) LoadMatrix(programID string) *benchmark.LoadMatrix {
	if p := r.find(programID); p != nil {
		return p.LoadMatrix
	}
	return nil
}

// loadDimensionsOf 依次尝试候选 Adapter ID，返回第一个「已注册且声明了负载维度」的维度列表。
//
// 调用方按优先级传入：AdapterID → DomainAdapter → 展示用 adapter 字段 → <程序ID>-adapter。
// 这样既支持新数据（AdapterID 真实存在），也兼容历史数据（adapter_id 为空的旧记录、
// 或早期内置程序回退成的 <程序ID>-adapter 约定）。
//
// 前端据此动态渲染负载表单：平台不认识维度语义，只把 Manifest 的声明原样透出。
func loadDimensionsOf(areg *adapter.Registry, candidates ...string) []adapter.LoadDimension {
	if areg == nil {
		return nil
	}
	tried := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		id := strings.TrimSpace(candidate)
		if id == "" || tried[id] {
			continue
		}
		tried[id] = true
		m, err := areg.GetManifest(id)
		if err != nil || m == nil || len(m.LoadDimensions) == 0 {
			continue
		}
		return m.LoadDimensions
	}
	return nil
}

// SetProgramEnvironments 设置程序的三类执行环境（nil = 全部本机执行）。
func (r *Registry) SetProgramEnvironments(programID string, envs *adapter.ProgramEnvironments) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.programs {
		if r.programs[i].ID == programID {
			r.programs[i].Environments = envs
			r.programs[i].UpdatedAt = time.Now().UTC()
			return
		}
	}
}

// ProgramEnvironments 返回程序的执行环境配置（未配置返回 nil）。
//
// nil 的语义：编译/运行/压测三件事都在平台本机进程执行（6 个内置 demo 的历史路径）。
func (r *Registry) ProgramEnvironments(programID string) *adapter.ProgramEnvironments {
	if p := r.find(programID); p != nil {
		return p.Environments
	}
	return nil
}

// EnvironmentWarnings 返回创建任务时应回传给前端的「环境隔离」告警（无告警返回空切片）。
//
// 判定规则：
//   - 内置 demo 且未配置环境 → 不告警（历史行为，本机执行是设计上的默认路径）；
//   - 用户程序未配置环境 → 告警（用户自己接入的程序，压测数据可信度必须提示）；
//   - 已配置环境但 runtime/client 未隔离（Isolated()==false）→ 告警（不阻断创建）。
func (r *Registry) EnvironmentWarnings(programID string) []string {
	p := r.find(programID)
	if p == nil {
		return []string{}
	}
	if p.Environments == nil {
		if p.Builtin {
			return []string{}
		}
		return []string{defaultIsolationWarning}
	}
	if w := p.Environments.IsolationWarning(); w != "" {
		return []string{w}
	}
	return []string{}
}

// AdapterExists 判断 Adapter 是否已注册（程序注册的前置校验）。
func (r *Registry) AdapterExists(adapterID string) bool {
	if strings.TrimSpace(adapterID) == "" {
		return false
	}
	_, err := r.registry.Get(adapterID)
	return err == nil
}

// AdapterManifest 返回指定 Adapter 的 Manifest（不存在返回 nil）。
func (r *Registry) AdapterManifest(adapterID string) *adapter.Manifest {
	m, err := r.registry.GetManifest(adapterID)
	if err != nil {
		return nil
	}
	return m
}

// Context 由 programDef.ContextConfig + WorkDir 声明合成（声明式，去硬编码分支）。
//
// 同时把程序的环境配置（编译/运行/压测客户端）填进 ctx.Environments，
// 使 Adapter / 执行器在解析与执行时能拿到「在哪里跑」的事实。
func (r *Registry) Context(programID string) *adapter.Context {
	r.mu.RLock()
	p := r.findLocked(programID)
	build := r.buildSpecs[programID]
	var envs *adapter.ProgramEnvironments
	var cfg map[string]interface{}
	if p != nil {
		envs = p.Environments
		if p.ContextConfig != nil {
			cfg = make(map[string]interface{}, len(p.ContextConfig))
			for k, v := range p.ContextConfig {
				cfg[k] = resolveContextTemplate(v, r.demoBin, r.workDir)
			}
		}
	}
	r.mu.RUnlock()
	// Build / Environments 必须拷贝后交给任务：它们指回注册表对象（r.buildSpecs / p.Environments），
	// 直接交出去等于把一个「任何任务都能写的进程级单例」暴露给任务层。细节见
	// adapter.CloneBuildSpec 的注释（一旦有人写 ctx.Build.Timeout = x 就会永久改掉注册表，
	// 之后该程序所有任务都用被改过的契约）。拷贝成本可忽略。
	return &adapter.Context{
		ProgramID:     programID,
		WorkDir:       r.workDir,
		Configuration: cfg,
		Build:         adapter.CloneBuildSpec(build),
		Environments:  adapter.CloneEnvironments(envs),
	}
}

// resolveContextTemplate 解析 ContextConfig 中的模板变量（$demoBin / $workDir）。
func resolveContextTemplate(v interface{}, demoBin, workDir string) interface{} {
	s, ok := v.(string)
	if !ok {
		return v
	}
	switch s {
	case "$demoBin":
		return demoBin
	case "$workDir":
		return workDir
	default:
		return v
	}
}

// Discover 执行程序自动发现，返回 DiscoveryReport（ControlPlane §4.4）。
func (r *Registry) Discover(programID string) (*DiscoveryReport, error) {
	res, err := r.Resolve(programID)
	if err != nil {
		return nil, err
	}
	a := res.Primary
	actx := r.Context(programID)
	report := &DiscoveryReport{
		ProgramID:    programID,
		Parameters:   []Parameter{},
		Capabilities: []string{},
		Limitations:  []string{},
	}
	if res.Language != nil {
		report.LanguageAdapter = res.Language.AdapterID
	}
	if res.Domain != nil {
		report.DomainAdapter = res.Domain.AdapterID
	}

	if res, err := a.Discover(actx); err == nil && res.Status == adapter.StatusSuccess {
		report.Language = strOf(res.Data["language"])
		report.Module = strOf(res.Data["module"])
	}
	if res, err := a.Inspect(actx); err == nil && res.Status == adapter.StatusSuccess {
		if m := strOf(res.Data["module"]); m != "" {
			report.Module = m
		}
		report.GoVersion = strOf(res.Data["go_version"])
	}
	// 统一程序模型（D03 §3.3.1）：函数 + 调用关系 + 依赖，供前端展示与精准上下文供给。
	if sa, ok := a.(adapter.SourceOptimizationAdapter); ok {
		if res, err := sa.ParseSource(actx); err == nil && res.Status == adapter.StatusSuccess {
			if model, ok := res.Data["model"].(sourceutil.ProgramModel); ok {
				report.ParseEngine = model.ParseEngine
				for _, mod := range model.Modules {
					for _, f := range mod.Functions {
						report.Functions = append(report.Functions, FunctionInfo{
							Name:          f.Name,
							QualifiedName: f.QualifiedName,
							Owner:         f.Owner,
							LineStart:     f.LineStart,
							LineEnd:       f.LineEnd,
							Calls:         f.Calls,
						})
					}
				}
				for _, d := range model.Dependencies {
					report.Dependencies = append(report.Dependencies, d.Name)
				}
			}
		}
	}
	if res, err := a.DiscoverParameters(actx); err == nil && res.Status == adapter.StatusSuccess {
		for _, s := range res.Parameters {
			report.Parameters = append(report.Parameters, Parameter{
				Name:    s.Name,
				Type:    s.Type,
				Min:     toFloat(s.Minimum),
				Max:     toFloat(s.Maximum),
				Enum:    s.Enum,
				Default: s.Default,
			})
		}
	}

	// 能力清单来自 Manifest 声明（D03 §2.2）。
	m := a.Describe()
	if m != nil {
		for _, cap := range m.Capabilities {
			if label, ok := capabilityLabel[cap]; ok {
				report.Capabilities = append(report.Capabilities, label)
			}
		}
		if !m.SupportsCapability(adapter.CapSourcePatch) {
			report.Limitations = append(report.Limitations, "源码优化（需 L3 能力）")
		}
		if !m.SupportsCapability(adapter.CapDistributedOptimization) {
			report.Limitations = append(report.Limitations, "分布式联合调优（需 L4 能力）")
		}
	}

	// 领域能力清单（D03 §3.5 Component Adapter，由 Manifest 驱动 + 类型断言判断可用性）。
	report.DomainCapabilities = r.DomainCapabilities(programID)

	if report.Language == "" {
		if p := r.find(programID); p != nil {
			report.Language = p.Language
		} else {
			report.Language = "Unknown"
		}
	}
	return report, nil
}

func strOf(v interface{}) string {
	s, _ := v.(string)
	return s
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case float64:
		return n
	default:
		return 0
	}
}

// sortedProgramIDs 返回当前全部程序 ID（字典序），供诊断/测试断言使用。
func (r *Registry) sortedProgramIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.programs))
	for _, p := range r.programs {
		ids = append(ids, p.ID)
	}
	sort.Strings(ids)
	return ids
}
