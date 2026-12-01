package controlplane

import (
	"sync"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// programDef 是可优化程序的声明式元数据（唯一事实源，非逻辑硬编码）。
type programDef struct {
	ID            string
	Name          string
	Language      string // 主语言（展示值："Go"/"Python"/"C++"/"Java"）
	Minimize      []string
	Workers       int
	WarmupSeconds int                    // 预热时长（D04 §10.1，由程序声明；0 = 不预热）
	ProgramType   string                 // service/cli/distributed（供资源链 + 组合）
	SourceType    string                 // binary/docker/source
	DomainAdapter string                 // 可选：领域 Adapter ID（如 "starrocks-adapter"）
	ContextConfig map[string]interface{} // 程序上下文默认配置（声明化）
}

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
type Registry struct {
	demoBin    string
	workDir    string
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
	return &Registry{
		demoBin:     demoBin,
		workDir:     workDir,
		buildSpecs:  make(map[string]*adapter.BuildSpec),
		registry:    areg,
		resolutions: make(map[string]*Resolution),
		programs:    builtinPrograms(),
	}
}

// NewRegistry 兼容旧签名：内部使用空 adapter.Registry（供测试/降级）。
func NewRegistry(workDir, demoBin string) *Registry {
	return NewRegistryWithAdapters(workDir, demoBin, adapter.NewRegistry())
}

// builtinPrograms 是内置程序的声明式数据源（唯一事实源，非逻辑硬编码）。
//
// 新增程序 = 加 1 条数据 + 注册 1 个 Adapter + 1 份能力声明，无需改核心逻辑。
func builtinPrograms() []programDef {
	return []programDef{
		{ID: "go-demo", Name: "Go 示例程序（并行求和负载）", Language: "Go", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 32, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary", ContextConfig: map[string]interface{}{"command": "$demoBin", "size": 1000000, "workers": 32}},
		{ID: "py-demo", Name: "Python 示例程序（求和负载）", Language: "Python", Minimize: []string{"cpu_seconds", "memory_bytes"}, Workers: 4, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary", ContextConfig: map[string]interface{}{"size": 1000000, "workers": 4}},
		{ID: "cpp-demo", Name: "C++ 示例程序（求和负载）", Language: "C++", Minimize: []string{"cpu_seconds"}, Workers: 1, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary"},
		{ID: "java-demo", Name: "Java 示例程序（求和负载）", Language: "Java", Minimize: []string{"cpu_seconds"}, Workers: 1, WarmupSeconds: 1, ProgramType: "service", SourceType: "binary"},
		{ID: "starrocks", Name: "StarRocks 4.0.11（OLAP 数据库）", Language: "C++", Minimize: []string{"query_latency_ms", "base_compaction_cost_time_ms"}, ProgramType: "distributed", SourceType: "docker", DomainAdapter: "starrocks-adapter"},
		{ID: "pulsar", Name: "Pulsar 4.0.2（消息队列）", Language: "Java", Minimize: []string{"latency_ms", "msg_backlog"}, ProgramType: "distributed", SourceType: "docker", DomainAdapter: "pulsar-adapter"},
	}
}

// Programs 返回前端程序列表。
func (r *Registry) Programs() []Program {
	out := make([]Program, 0, len(r.programs))
	for _, p := range r.programs {
		out = append(out, Program{
			ID:       p.ID,
			Name:     p.Name,
			Language: p.Language,
			Minimize: p.Minimize,
			Status:   "READY",
			Adapter:  p.ID + "-adapter",
		})
	}
	return out
}

func (r *Registry) find(id string) *programDef {
	for i := range r.programs {
		if r.programs[i].ID == id {
			return &r.programs[i]
		}
	}
	return nil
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

// programMeta 由 programDef 字段驱动（去硬编码分支）。
func programMeta(programID string) (programType, sourceType string) {
	for _, p := range builtinPrograms() {
		if p.ID == programID {
			return p.ProgramType, p.SourceType
		}
	}
	return "", ""
}

// SetBuildSpec 设置程序的构建/测试/验证契约（用户输入，D03 §3.3 + D06 §4.6）。
func (r *Registry) SetBuildSpec(programID string, spec *adapter.BuildSpec) {
	if spec == nil {
		delete(r.buildSpecs, programID)
		return
	}
	r.buildSpecs[programID] = spec
}

// GetBuildSpec 返回程序的构建/测试/验证契约（无则 nil）。
func (r *Registry) GetBuildSpec(programID string) *adapter.BuildSpec {
	return r.buildSpecs[programID]
}

// Context 由 programDef.ContextConfig + WorkDir 声明合成（声明式，去硬编码分支）。
func (r *Registry) Context(programID string) *adapter.Context {
	p := r.find(programID)
	build := r.GetBuildSpec(programID)
	var cfg map[string]interface{}
	if p != nil && p.ContextConfig != nil {
		cfg = make(map[string]interface{}, len(p.ContextConfig))
		for k, v := range p.ContextConfig {
			cfg[k] = resolveContextTemplate(v, r.demoBin, r.workDir)
		}
	}
	return &adapter.Context{
		ProgramID:     programID,
		WorkDir:       r.workDir,
		Configuration: cfg,
		Build:         build,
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
