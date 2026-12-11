package controlplane

import (
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
	"rsi-platform/internal/worker"
)

// 本文件实现 backlog N24 的最后一块：`JobSpecSource` 的**生产实现**。
//
// codex 评审指出（2026-12-06）：
// 「`JobSpecSource` 只有接口，生产实现不存在；唯一实现是测试夹具」。
//
// 我最初判定这「不属于 ④ 的职责」（它要读程序/适配器/负载注册表），
// 但 reconsider 之后认为该判定不成立：
//
//	`JobSpecSource` 的输入只有 ExperimentRequest（四元组 + 工作区根），
//	它做的是把**平台已注册的配置**装进 JobSpec —— 这是一个**转换**，
//	不是「决定配置该是什么」。
//	注册表本来就在 controlplane 里（programs.go 的 Registry），
//	在这里实现它不需要跨模块直读。

// RegistryJobSpecSource 从程序注册表构造 JobSpec。
//
// 职责边界（刻意收窄）：
//
//	它**不决定**用哪个适配器、跑几轮、负载是什么 —— 那些来自
//	程序注册表与 ③ 的契约声明。它只做「声明 → JobSpec 字段」的转换。
//
// 缺声明就报错，不猜默认值：猜出来的 JobSpec 会让实验在一个
// 没人声明过的条件下跑，而结果看起来正常 —— 那是最难查的一类错。
type RegistryJobSpecSource struct {
	// Registry 是程序注册表（复用 programs.go 的 Registry，不新建）。
	Registry *Registry
	// ProgramID 是目标程序（来自任务的 program 绑定）。
	//
	// 为什么不从 ExperimentRequest 取：请求只带四元组与工作区，
	// 刻意不含「哪个程序」—— 见 WorkerExperimentDispatcher 的注释
	// （③ 若能指定适配器就能伪造结果）。程序是**任务级**事实，
	// 由创建 dispatcher 的一方绑定。
	ProgramID string
	// TaskID 是本次调优任务 ID（Worker 侧标签与回收依赖它）。
	TaskID string
	// Rounds 是每实验轮数（来自 ③ 的工作负载契约）。
	Rounds int
	// Workload 是负载定义（来自 ③ 的契约）。
	Workload benchmark.Workload
	// Requirements 是资源需求（来自程序声明）。
	Requirements worker.Requirements
}

// BuildJobSpec 把实验请求补全成可派发的 JobSpec。
//
// 复用 `worker.NewJobSpec`（job.go:106）而不是手拼结构体：
// 它已经处理了「command 从 Configuration 抽出放进 Source」这条
// 容易写错的规则。手拼一遍就会出现两份口径。
func (s *RegistryJobSpecSource) BuildJobSpec(req ExperimentRequest) (worker.JobSpec, error) {
	if s == nil || s.Registry == nil {
		return worker.JobSpec{}, fmt.Errorf("缺程序注册表：无法把请求补全成可派发任务")
	}
	if s.ProgramID == "" {
		return worker.JobSpec{}, fmt.Errorf("缺目标程序 ID：任务未绑定程序")
	}
	if s.Rounds <= 0 {
		// 0 轮工作负载跑不出任何样本 —— 而下游会把「没样本」
		// 判成「候选不达标」，那是把配置错误记在候选头上。
		return worker.JobSpec{}, fmt.Errorf("轮数必须 > 0，实际 %d", s.Rounds)
	}
	if req.WorkspaceRoot == "" {
		return worker.JobSpec{}, fmt.Errorf("缺工作区根目录：物化结果落在哪里未知")
	}

	info, ok := s.Registry.ProgramInfo(s.ProgramID)
	if !ok {
		return worker.JobSpec{}, fmt.Errorf("程序 %s 未注册", s.ProgramID)
	}
	if info.AdapterID == "" {
		// 空 AdapterID 意味着「按语言解析」，而 ④ 的执行路径是
		// 按 ID 直接解析（worker.Executor.resolve(adapterID)）——
		// 空串在 Worker 侧会解析失败。宁可在装配阶段报错，
		// 也不要让它在远端变成一句「adapter "" 未找到」。
		return worker.JobSpec{}, fmt.Errorf(
			"程序 %s 未声明 AdapterID：④ 执行按 ID 解析适配器，不能留空", s.ProgramID)
	}

	// actx 提供 WorkDir / Configuration(含 command) / Build / Environments。
	// 复用 Registry.Context 而不是自己读 programDef：
	// 它已经处理了模板解析（$demoBin / $workDir）与 Build/Environments 深拷贝。
	actx := s.Registry.Context(s.ProgramID)
	if actx == nil {
		return worker.JobSpec{}, fmt.Errorf("程序 %s 的上下文构造失败", s.ProgramID)
	}

	// 工作区根覆盖注册表的 workDir：本次实验的物化结果在
	// req.WorkspaceRoot 下，而不是程序默认目录。
	// 不覆盖会让实验读错目录 —— 读到的是「上一次实验的源码」。
	actx.WorkDir = req.WorkspaceRoot

	// 可执行入口：**只能来自声明，不能猜**（F8）。
	//
	// 修前的做法是按 <ws>/bin/<name> 重定位 —— 复现证明这条规则只对 Go 布局成立：
	//
	//	Go      bin/<name>                  ✅
	//	C#      bin/rsi-publish/<exe>        ❌
	//	Java    target/<jar>                 ❌
	//	Rust    target/release/<bin>         ❌
	//
	// 而猜错的后果不是「失败」，是**静默跑在旧产物上**
	// （见 TestRelocateCommandSilentlyRunsStaleBinary）。
	//
	// 所以这里分两类：
	//
	//	SourceType = "binary"  预装二进制（command 来自 $demoBin），与工作区无关，原样保留
	//	SourceType = "source"  必须由 ExecutablePath 明确给出；缺则报错
	//
	// 注意：真正的入口确定发生在**构建阶段之后**（构建器可能上报更准确的
	// 位置）。这里做的是「装配 JobSpec 时的前置校验」—— 缺声明就直接失败，
	// 不把一个靠猜的路径交给下游。
	if info.SourceType == "source" {
		declared := ""
		if bs := s.Registry.GetBuildSpec(s.ProgramID); bs != nil {
			declared = bs.ExecutablePath
		}
		if declared == "" {
			return worker.JobSpec{}, fmt.Errorf(
				"程序 %s 是源码型（SourceType=source），但未声明 BuildSpec.ExecutablePath："+
					"无法确定该运行哪个产物。拒绝按 <workspace>/bin/<name> 猜测 —— "+
					"猜错会让实验静默跑在上一次的旧产物上（指标正常但与候选无关）",
				s.ProgramID)
		}
		abs := ExecutableAbs(req.WorkspaceRoot, ExecutableRef{RelPath: declared})
		actx.Configuration["command"] = abs
	}

	rs := benchmark.RunSpec{
		ExperimentID: req.ExperimentID,
		CandidateID:  req.CandidateID,
		TaskID:       s.TaskID,
		ProgramID:    s.ProgramID,
		Objects:      model.ObjectRefs{model.ProgramObject(s.ProgramID)},
		AdapterID:    info.AdapterID,
	}

	// 装配委托给 BuildJobSpecForRun（N26）：JobSpec 的构造规则只有一处实现。
	//
	// 这条路径没有适配器实例（只有注册表声明），因此：
	//   - AdapterID 来自 rs.AdapterID（即注册表声明，上面已校验非空）；
	//   - Capabilities 保持 s.Requirements 原样 —— 刻意**不**在这里追加
	//     「适配器支持的语言」：④ 的 requirements 是程序声明，顺手补语言能力会
	//     改变 dispatcher.CanDispatch 的结果（程序没声明过语言的部署可能从
	//     「能派发」变成「没有匹配 worker」），那不属于本函数该改的事。
	//
	// 注意：spec 的 ExperimentID/CandidateID/WorkDir 由 NewJobSpec 从 rs 与 actx
	// 填好，任何一层都**不再重复赋值** —— 重复赋值是两条赋值路径，
	// 下次有人改 NewJobSpec 时旧赋值会静默把结果覆盖回去。
	return s.BuildJobSpecForRun(actx, rs, s.Workload, s.Rounds, s.Requirements, nil)
}

// BuildJobSpecForRun 组装一次**远程分发候选评价**的 JobSpec（③ Runner 场景）。
//
// 与 BuildJobSpec 的差别只在**输入从哪来**，转换规则完全一致：
//
//	BuildJobSpec       输入是 ExperimentRequest —— ④ 的 Dispatcher 只有四元组
//	                   与工作区，适配器/轮数/负载/需求都来自注册表声明；
//	BuildJobSpecForRun 输入是执行侧已就绪的 actx、RunSpec、适配器实例和资源需求
//	                   —— ③ 的 Runner 手里已经有适配器，WorkDir 已是本次候选的
//	                   工作区，不需要（也不应该）重新从注册表推一遍。
//
// # 为什么必须只有一份实现（N26）
//
// 历史上 ③ 的 Runner 自己拼了一份（runner.go 的 remoteJobSpec）：
// NewJobSpec + 「Describe() 覆盖 AdapterID/Version + 语言归一化进 Capabilities」。
// 两份口径的漂移是静默的 —— 例如一份做了 adapter.CanonicalLanguage 归一化、
// 另一份没做，结果是同一种语言在一条路径上能派发成功、在另一条路径上
// 「没有匹配的 worker」，而症状只是「分布式没生效」，不报错。
//
// # 为什么 a 可以为 nil
//
// BuildJobSpec 那条路径没有适配器实例（只有声明）。此时 AdapterID/Version
// 回落到 rs（RunSpec）里的声明值，languages 为空 → 不碰 Requirements.Capabilities。
func (s *RegistryJobSpecSource) BuildJobSpecForRun(
	actx *adapter.Context, rs benchmark.RunSpec, wl benchmark.Workload,
	rounds int, req worker.Requirements, a adapter.Adapter,
) (worker.JobSpec, error) {
	if rounds <= 0 {
		// 与 BuildJobSpec 同一判定：0 轮跑不出任何样本，下游会把「没样本」
		// 判成「候选不达标」—— 那是把配置错误记在候选头上。
		// Runner 侧（be.Rounds()）当前恒 ≥ 3，这里仍保留判定：
		// 口径的一致性不该依赖某个调用方当前恰好不会传 0。
		return worker.JobSpec{}, fmt.Errorf("轮数必须 > 0，实际 %d", rounds)
	}

	// 「Describe() 优先 → 兜底 → 语言归一化」这套规则**不在这里实现**：
	// 唯一权威实现在 worker.ResolveAdapterIdentity（N27），agent 的
	// runCandidate 走的是同一个函数。本函数只做 controlplane 独有的一件事 ——
	// 身份里的 AdapterID 为空时回退到注册表声明（agent 手里没有注册表）。
	source := actx
	if rs.Objects == nil && wl.Object == nil {
		// Legacy JobSpecSource resolves the adapter from the declared program.
		// The supplied context contributes the workspace and command.
		source = nil
	}
	bound, err := rs.BindExecution(source, wl, nil)
	if err != nil {
		return worker.JobSpec{}, err
	}
	rs = bound
	ident := worker.ResolveAdapterIdentity(a, rs.AdapterID, rs.AdapterVersion)
	if ident.AdapterID == "" {
		// 回退注册表声明：③ 的 RunSpec 由 optimizer 组装，不保证带 AdapterID。
		ident.AdapterID = s.declaredAdapterID(rs.ProgramID)
	}
	if ident.AdapterID == "" {
		// 空 AdapterID 在 Worker 侧必然解析失败（worker.Executor 按 ID 解析）。
		// 在装配阶段报错，由调用方回退进程内执行 —— 比在远端变成一句
		// 「adapter "" 未找到」更容易定位。
		return worker.JobSpec{}, fmt.Errorf(
			"程序 %s 缺 AdapterID：Worker 侧按 ID 解析适配器，不能留空", rs.ProgramID)
	}

	// 先装配基础任务并应用含注册表兜底的适配器身份，再绑定本入口收到的 G2 快照。
	// 执行端需要用最终适配器身份与快照里的摘要做复校。
	jobCtx, candidate := worker.SplitJobCandidate(actx)
	spec := worker.NewJobSpec(jobCtx, rs, wl, rounds, req)
	worker.ApplyAdapterIdentity(&spec, ident)
	if candidate != nil {
		if rs.ProgramID != "" && rs.ProgramID != candidate.Execution.ProgramID {
			return worker.JobSpec{}, fmt.Errorf("job object %q differs from candidate program %q", rs.ProgramID, candidate.Execution.ProgramID)
		}
		spec.BindCandidateExecution(candidate, worker.JobAdmission{
			FrozenContract: candidate.Request.Contract,
			AdmissionFacts: candidate.Request.Facts,
			PayloadBinding: candidate.Request.Binding,
		})
	}
	return spec, nil
}

// declaredAdapterID 返回注册表为该程序声明的 AdapterID（无声明返回空串）。
//
// 对 nil receiver / nil Registry 返回空串而不是 panic：RegistryJobSpecSource
// 是「注册表 + 程序/任务/轮数/负载/需求」的装配体，允许只填 Registry
// 的临时构造（runner.go 的 remoteJobSpec 就是这么用的），
// 此时 s.ProgramID 等字段本就为空，不该因为「没填全」而崩。
func (s *RegistryJobSpecSource) declaredAdapterID(programID string) string {
	if s == nil || s.Registry == nil || programID == "" {
		return ""
	}
	info, ok := s.Registry.ProgramInfo(programID)
	if !ok {
		return ""
	}
	return info.AdapterID
}

// defaultRunRequirements 是 ③ Runner 侧远程分发候选评价的默认资源需求。
//
// 字面量本身已下移到 worker.DefaultRunRequirements（N27）：agent 的
// runCandidate / runExperiment 用的是同一个函数，否则「一个候选评价要多少资源」
// 会有两个答案，而资源不足只会让 CanDispatch 悄悄放行失败、回退进程内执行。
//
// 保留这一层薄包装：调用点（runner.go 的 remoteJobSpec）不必知道这个常量
// 归 worker 管；如果将来 Runner 需要自己的默认值，改动点仍然只有这里。
func defaultRunRequirements() worker.Requirements {
	return worker.DefaultRunRequirements()
}

// relocateCommand 把**源码型程序**的可执行入口重定位到本次工作区。
//
// 规则：取原命令的**文件名**，挂到新工作区下同名位置。
//
//	/opt/src/demo/bin/demo + /ws/c1 → /ws/c1/bin/demo
//
// 只用于 SourceType="source"：这类程序的二进制是本次构建的产物，
// 必然在工作区内。用原路径会让实验跑到**旧二进制**上 ——
// 指标正常，但与候选无关（最难发现的一类错）。
//
// SourceType="binary" 的程序（预装二进制）**不得**调用本函数。
func relocateCommand(orig, workspaceRoot string) string {
	// 保留原命令中工作区之后的相对结构：取最后一个 "/bin/" 之后的文件名
	// 是最简单可靠的规则（内置 demo 与多数工程都遵循 <root>/bin/<name>）。
	base := orig
	if i := lastIndexByte(orig, '/'); i >= 0 {
		base = orig[i+1:]
	}
	return workspaceRoot + "/bin/" + base
}

// lastIndexByte 是 strings.LastIndexByte 的局部实现（避免额外 import 冲突）。
func lastIndexByte(s string, c byte) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == c {
			return i
		}
	}
	return -1
}
