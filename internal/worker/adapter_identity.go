package worker

// 本文件是 JobSpec 中「由适配器本体决定的三个字段」的**唯一权威实现**
// （backlog N27）。
//
// # 为什么放在 worker 而不是 controlplane
//
// 这段规则（Describe() 优先 → 兜底 → 语言归一化）原本有**三份**拷贝：
//
//	1. controlplane.adapterIdentityOf（PR #118 建立，权威）
//	2. controlplane.remoteJobSpec（N26 后已委托给 1）
//	3. agent.runCandidate + agent.canonicalCaps（独立实现，且语义不同：
//	   它是**整体替换** Capabilities，1 是**追加**）
//
// #3 无法 import controlplane —— controlplane 已经 import agent（controlplane
// 需要一个能落地决策的执行体），反向依赖就是环。而 worker 是两侧都已经依赖
// 的叶子包（worker/job.go 已经 import adapter/benchmark，adapter 与 benchmark
// 都不 import worker），所以把规则下移到 worker 是唯一不产生环的收敛点。
//
// # 为什么这次重构必须钉住「追加 vs 替换」
//
// 两份拷贝的语义并不相同：controlplane 追加、agent 替换。它们当前**恰好**等价，
// 因为 agent 传入的 Requirements 的 Capabilities 恒为空（见
// worker.DefaultRunRequirements）。这个前提是隐式的 —— 一旦有人给 agent 的 req
// 加了初始 capability，两条路径就会静默分叉：同一种语言在一条路径上能派发成功、
// 在另一条路径上「没有匹配 worker」，而症状只是「分布式没生效」，不报错。
//
// 因此本文件选定**追加**语义（与权威实现一致，也是唯一不丢调用方声明能力的语义），
// 并在 agent 包里用测试断言「agent 的 req 下追加与替换结果相同」。

import (
	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

// AdapterIdentity 是 JobSpec 中由「适配器本体」决定的那部分字段。
//
// 单独成类型而不是三个返回值：这三个字段的取值规则是同一条规则的三面
// （都来自同一个 Manifest），拆开传递会让调用方有机会只应用其中一部分 ——
// 「改了 AdapterID 却忘了 Capabilities」正是本项目历史上出现过的那类漂移。
type AdapterIdentity struct {
	// AdapterID 是最终落到 JobSpec.AdapterID 的值（已应用兜底）。
	AdapterID string
	// AdapterVersion 是最终落到 JobSpec.AdapterVersion 的值（已应用兜底）。
	AdapterVersion string
	// Capabilities 是已用 adapter.CanonicalLanguage 归一化、且剔除空值的能力标签。
	//
	// 它是**待追加**的增量，不是最终集合：ApplyAdapterIdentity 会把它追加到
	// 调用方声明的能力之后（见该函数的说明）。
	Capabilities []string
}

// ResolveAdapterIdentity 解析 JobSpec 中由适配器决定的那三个字段。
//
// 优先级：真实适配器实例的 Describe() > 调用方给的兜底值（RunSpec / 注册表声明）。
// Describe() 优先的理由：调用方手里的是**这一轮真正要执行的**适配器实例，
// 而 RunSpec / 注册表里的是声明值。两者不一致时（例如程序改绑适配器后旧声明
// 还没同步），按实例走才是「真的会跑的那个」。
//
// 三个字段各自独立回落：manifest 给了 ID 但没给版本时，ID 用实例的、版本用
// 兜底值 —— 不是「manifest 不全就整份丢弃」。（N26 记录过：旧实现对版本无条件
// 赋值，manifest 版本为空时会把上游声明的版本清成空串，等于丢掉声明。）
//
// # 语言归一化
//
// SupportedLanguages 逐项经 adapter.CanonicalLanguage 归一（"Go" → "go"，
// "C++" → "cpp"）。归一化不是美化：Worker 侧 bootstrap.Builtins() 暴露的是
// "go"/"cpp" 这类小写标签，透传 "Go" 会让 dispatcher.CanDispatch 恒为 false
// （永远回退进程内执行，症状只是「分布式没生效」）。
//
// 注意 CanonicalLanguage 对**未知语言**返回的是小写化后的原值而不是空串
// （adapter/manifest.go:94 的 default 分支），所以本函数只剔除空/纯空白项。
//
// a 为 nil、或 a.Describe() 返回 nil 时，全部字段回落到兜底值、Capabilities 为空。
func ResolveAdapterIdentity(a adapter.Adapter, fallbackID, fallbackVersion string) AdapterIdentity {
	ident := AdapterIdentity{
		// 先写兜底值：下面只在 manifest 给出**非空**值时覆盖，
		// 这样「manifest 字段为空」与「没有 manifest」走的是同一条路径，
		// 不会出现两份回落逻辑。
		AdapterID:      fallbackID,
		AdapterVersion: fallbackVersion,
	}

	var m *adapter.Manifest
	if a != nil {
		m = a.Describe()
	}
	if m == nil {
		return ident
	}

	ident.AdapterID, ident.AdapterVersion = m.ExecutionIdentity(fallbackID, fallbackVersion)
	for _, l := range m.SupportedLanguages {
		if c := adapter.CanonicalLanguage(l); c != "" {
			ident.Capabilities = append(ident.Capabilities, c)
		}
	}
	return ident
}

// ApplyAdapterIdentity 把解析结果写进 spec。
//
// spec 为 nil 时直接返回（调用方可能在错误分支上传了零值指针，不该 panic）；
// 注意这里不能「顺便修正」别的不变量 —— 本函数只碰这三个字段。
//
// # 为什么是 append 而不是整体替换
//
// spec.Requirements.Capabilities 里的东西有两个来源：
//
//	调用方声明的能力（req.Capabilities，例如某个部署额外要求 "remote_exec"）
//	适配器支持的语言（本函数追加）
//
// 整体替换会把前者的声明静默丢掉。丢掉声明的后果不是报错，而是
// CanDispatch 变宽 —— 任务会被派到一个不满足调用方要求的 worker 上。
// 「静默变宽」比「报错」危险得多，所以这里保留追加语义。
//
// 追加在**末尾**且不排序、不去重：排序会改变 JobSpec 的序列化字节，
// 去重会让「调用方声明的 go 与适配器的 go」只剩一个 —— 两者当前行为一致，
// 但没有理由在这一步引入规范化。
func ApplyAdapterIdentity(spec *JobSpec, ident AdapterIdentity) {
	if spec == nil {
		return
	}
	// 无条件赋值，不再加 `if ident.AdapterID != ""` 之类的守卫：
	// 「manifest 没给值就保留兜底」已经由 ResolveAdapterIdentity 处理掉了，
	// 再加一道守卫就是两处回落逻辑（N26 的变异验证显示那种守卫是死代码，
	// 而死代码会让真正的防线被误以为不重要）。
	spec.AdapterID = ident.AdapterID
	spec.AdapterVersion = ident.AdapterVersion
	// len == 0 时不动 Capabilities：保持「没有语言声明」与
	// 「显式声明零个语言」在 spec 上不可区分（都是零值），
	// 这样两条路径产出的 JobSpec 逐字段相同。
	if len(ident.Capabilities) > 0 {
		spec.Requirements.Capabilities = append(spec.Requirements.Capabilities, ident.Capabilities...)
	}
}

// NewJobSpecWithAdapter 组装 JobSpec 并应用适配器身份（单点入口）。
//
// 与「先 NewJobSpec 再 ApplyAdapterIdentity」相比，它的价值是**没有中间状态**：
// 调用方拿不到「还没应用身份的 spec」，也就不会有一条路径忘了应用。
// 手拼顺序（NewJobSpec → 覆盖 AdapterID → 覆盖 Version → 追加能力）正是
// N27 要消除的那第三份拷贝。
//
// actx 可为 nil（见 NewJobSpec）；a 可为 nil（此时身份全部来自 rs）。
func NewJobSpecWithAdapter(
	actx *adapter.Context, rs benchmark.RunSpec, wl benchmark.Workload,
	rounds int, req Requirements, a adapter.Adapter,
) JobSpec {
	jobCtx, candidate := SplitJobCandidate(actx)
	spec := NewJobSpec(jobCtx, rs, wl, rounds, req)
	ApplyAdapterIdentity(&spec, ResolveAdapterIdentity(a, rs.AdapterID, rs.AdapterVersion))
	if candidate != nil {
		spec.BindCandidateExecution(candidate, JobAdmission{
			FrozenContract: candidate.Request.Contract,
			AdmissionFacts: candidate.Request.Facts,
			PayloadBinding: candidate.Request.Binding,
		})
	}
	return spec
}

// DefaultRunRequirements 是「一次候选评价」的默认资源需求。
//
// 单点定义的理由：这个字面量原本在 controlplane（defaultRunRequirements）、
// agent（runCandidate 与 runExperiment）各写了一遍。改一处忘另一处会让两条路径
// 对「一个候选评价要多少资源」给出不同答案 —— 而资源需求只影响
// CanDispatch/Assign 是否放行，不一致不会报错，只会让某条路径悄悄回退进程内执行。
//
// Capabilities 刻意为空：候选评价需要什么语言能力由适配器的 Manifest 决定
// （ResolveAdapterIdentity），不该在这里重复声明。
func DefaultRunRequirements() Requirements {
	return Requirements{CPU: 1, MemoryMB: 512}
}

// CapabilitiesFromRegistry 从适配器注册表推导 worker 的语言能力标签。
//
// # 为什么用 manifest.Language 而不是 SupportedLanguages（N30）
//
// `SupportedLanguages` 是**给人输入用的别名列表**，里面混着同义变体与工具名：
//
//	jsadapter:   ["javascript", "typescript", "js", "ts"]
//	rustadapter: ["rust", "rs", "cargo"]
//
// 用它推导会得到 13 个标签，其中 5 个（js/ts/rs/cargo/typescript）
// 不对应任何适配器的 `manifest.Language`。而这些别名**对语言解析毫无作用** ——
// `Registry.ResolveLanguage` 匹配的是 `manifest.Language`（adapter/registry.go:262）。
//
// 把它们当能力标签的后果：
//
//   - 「这台 worker 支持 cargo」是伪命题（cargo 是包管理器不是语言），
//     未来按能力做路由或界面展示会被误导；
//   - 运维用 --capabilities 手工指定时必须知道该写哪个别名，
//     而它无法从「我装了 rust 适配器」推出来。
//
// # 为什么放在 worker 而不是 main
//
// 放 main 里（原 cmd/rsi-worker/main.go 的 defaultCapabilities）无法被测试直接调用，
// 于是测试只能**复刻一份推导逻辑**去断言 —— 那样生产改了而测试没改时，
// 测试仍会绿（断言的是副本，不是生产）。下沉后可被直接断言。
func CapabilitiesFromRegistry(areg *adapter.Registry) []string {
	if areg == nil {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, m := range areg.List() {
		if m == nil || m.Type != adapter.AdapterTypeLanguage {
			continue
		}
		c := adapter.CanonicalLanguage(m.Language)
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}
