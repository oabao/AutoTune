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
// 「内置程序」由 builtinPrograms() 提供（Builtin=true，每次启动按代码同步）；
// 「用户程序」由 POST /api/v1/programs 注册并落库（Builtin=false，启动时从 DB 回载）。
// 两者在 Registry 里同构（同一份 programDef 切片），解析/执行链路完全一致。
type programDef struct {
	ID            string
	Name          string
	Language      string // 主语言（展示值："Go"/"Python"/"C++"/"Java"）
	AdapterID     string // 可选：解析该程序使用的 Adapter ID（空 = 按语言解析，内置 demo 的路径）
	Minimize      []string
	Workers       int
	WarmupSeconds int                    // 预热时长（D04 §10.1，由程序声明；0 = 不预热）
	ProgramType   string                 // service/cli/distributed（供资源链 + 组合）
	SourceType    string                 // binary/docker/source
	DomainAdapter string                 // 可选：领域 Adapter ID（如 "starrocks-adapter"）
	ContextConfig map[string]interface{} // 程序上下文默认配置（声明化）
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

	mu         sync.RWMutex
	programs   []programDef
	buildSpecs map[string]*adapter.BuildSpec // 程序 → 构建/测试/验证契约（用户输入，D03 §3.3 + D06 §4.6）

	registry    *adapter.Registry // Adapter 唯一事实源（Composition Root 注入）
	resolveMu   sync.Mutex
	resolutions map[string]*Resolution // 程序 → 组合解析缓存（复用连接池 + 保留领域能力状态）
}

// NewRegistryWithAdapters 注入 adapter.Registry（唯一事实源）。
func NewRegistryWithAdapters(workDir, demoBin string, areg *adapter.Registry) *Registry {
	if areg == nil {
		areg = adapter.NewRegistry()
	}
	now := time.Now().UTC()
	builtins := builtinPrograms()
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
		demoBin:     demoBin,
		workDir:     workDir,
		buildSpecs:  buildSpecs,
		registry:    areg,
		resolutions: make(map[string]*Resolution),
		programs:    builtins,
	}
}

// NewRegistry 兼容旧签名：内部使用空 adapter.Registry（供测试/降级）。
func NewRegistry(workDir, demoBin string) *Registry {
	return NewRegistryWithAdapters(workDir, demoBin, adapter.NewRegistry())
}

// builtinPrograms 是内置程序的声明式数据源（唯一事实源，非逻辑硬编码）。
//
// 新增程序 = 加 1 条数据 + 注册 1 个 Adapter + 1 份能力声明，无需改核心逻辑。
// 注意：
//   - 解析（Resolve）只看 Language / DomainAdapter，不看 AdapterID，因此填真实 AdapterID
//     不会改变执行路径（零回归）；
//   - AdapterID 必须填「真实已注册」的 ID，供前端展示与「负载维度」查找使用
//     （历史上有过回退成 <程序ID>-adapter 的做法，那个 ID 并不存在，会让维度查不到）。
func builtinPrograms() []programDef {
	return []programDef{
		{ID: "go-demo", Name: "Go 示例程序（并行求和负载）", Language: "Go", AdapterID: "go-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 32, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary", ContextConfig: map[string]interface{}{"command": "$demoBin", "size": 1000000, "workers": 32}},
		{ID: "py-demo", Name: "Python 示例程序（求和负载）", Language: "Python", AdapterID: "python-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 4, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary", ContextConfig: map[string]interface{}{"size": 1000000, "workers": 4}},
		{ID: "cpp-demo", Name: "C++ 示例程序（求和负载）", Language: "C++", AdapterID: "cpp-adapter", Minimize: []string{"cpu_seconds"}, Workers: 1, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary"},
		{ID: "java-demo", Name: "Java 示例程序（求和负载）", Language: "Java", AdapterID: "java-adapter", Minimize: []string{"cpu_seconds"}, Workers: 1, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary"},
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
		{ID: "csharp-demo", Name: "C# 示例程序（并行求和负载）", Language: "C#", AdapterID: "csharp-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 8, WarmupSeconds: 1, ProgramType: "service", SourceType: "source", ContextConfig: map[string]interface{}{"size": 1000000, "workers": 8, "iterations": 5}, BuildSpec: &adapter.BuildSpec{SourceDir: "examples/csharp-demo", BuildSystem: "dotnet", BuildCommand: "dotnet publish -c Release -o bin/rsi-publish", BuildTimeoutSeconds: 600}},
		{ID: "js-demo", Name: "JavaScript 示例程序（并行求和负载）", Language: "JavaScript", AdapterID: "js-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 4, WarmupSeconds: 1, ProgramType: "service", SourceType: "source", ContextConfig: map[string]interface{}{"entry": "index.js", "mode_flag": "--mode", "size": 1000000, "workers": 4, "uv_threadpool_size": 4, "rounds": 5}, BuildSpec: &adapter.BuildSpec{SourceDir: "examples/js-demo", BuildSystem: "npm", BuildCommand: "npm run build --if-present", BuildTimeoutSeconds: 300}},
		{ID: "rust-demo", Name: "Rust 示例程序（并行求和负载）", Language: "Rust", AdapterID: "rust-adapter", Minimize: []string{"cpu_seconds", "binary_bytes"}, Workers: 8, WarmupSeconds: 1, ProgramType: "service", SourceType: "source", ContextConfig: map[string]interface{}{"size": 1000000, "workers": 8, "iterations": 5}, BuildSpec: &adapter.BuildSpec{SourceDir: "examples/rust-demo", BuildSystem: "cargo", BuildCommand: "cargo build --release", BuildTimeoutSeconds: 600}},
		{ID: "php-demo", Name: "PHP 示例程序（求和负载）", Language: "PHP", AdapterID: "php-adapter", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 1, WarmupSeconds: 1, ProgramType: "service", SourceType: "source", ContextConfig: map[string]interface{}{"entry": "index.php", "size": 1000000, "rounds": 5}, BuildSpec: &adapter.BuildSpec{SourceDir: "examples/php-demo", BuildSystem: "composer", BuildCommand: "composer install --no-interaction --no-dev || true", BuildTimeoutSeconds: 300}},
		{ID: "starrocks", Name: "StarRocks 4.0.11（OLAP 数据库）", Language: "C++", AdapterID: "starrocks-adapter", Minimize: []string{"query_latency_ms", "base_compaction_cost_time_ms"}, ProgramType: "distributed", SourceType: "docker", DomainAdapter: "starrocks-adapter"},
		{ID: "pulsar", Name: "Pulsar 4.0.2（消息队列）", Language: "Java", AdapterID: "pulsar-adapter", Minimize: []string{"latency_ms", "msg_backlog"}, ProgramType: "distributed", SourceType: "docker", DomainAdapter: "pulsar-adapter"},
	}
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
		ID:             p.ID,
		Name:           p.Name,
		Language:       p.Language,
		Minimize:       p.Minimize,
		Status:         "READY",
		Adapter:        adapterID,
		AdapterID:      p.AdapterID,
		Workers:        p.Workers,
		WarmupSeconds:  p.WarmupSeconds,
		ProgramType:    p.ProgramType,
		SourceType:     p.SourceType,
		DomainAdapter:  p.DomainAdapter,
		ContextConfig:  copyConfig(p.ContextConfig),
		Environments:   p.Environments,
		BuildSpec:      r.buildSpecs[p.ID],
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
	for i := range r.programs {
		if r.programs[i].ID == id {
			cp := r.programs[i]
			return &cp
		}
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

// Language 返回程序主语言（go-demo=Go、starrocks=C++、pulsar=Java）。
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
	idx := -1
	for i := range r.programs {
		if r.programs[i].ID == id {
			idx = i
			break
		}
	}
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

// DeleteProgram 删除一个用户程序（内置程序返回 ErrBuiltinProgram）。
func (r *Registry) DeleteProgram(id string) error {
	r.mu.Lock()
	idx := -1
	for i := range r.programs {
		if r.programs[i].ID == id {
			idx = i
			break
		}
	}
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

// programMeta 由 programDef 字段驱动（去硬编码分支）。
//
// 只查内置程序：用户程序的 program_type / source_type 在注册时已结构化声明，
// 需要时直接读 Registry.ProgramType / SourceType。
func programMeta(programID string) (programType, sourceType string) {
	for _, p := range builtinPrograms() {
		if p.ID == programID {
			return p.ProgramType, p.SourceType
		}
	}
	return "", ""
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
	return &adapter.Context{
		ProgramID:     programID,
		WorkDir:       r.workDir,
		Configuration: cfg,
		Build:         build,
		Environments:  envs,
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
