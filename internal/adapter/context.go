package adapter

import (
	"strings"
	"time"
)

// Context 是 Adapter 调用的结构化输入（D03 §3.3 原则一：接口输入必须是结构化数据）。
type Context struct {
	Candidate *CandidatePayload `json:"-"`
	// ProgramID 是目标程序在 RSI 中的唯一标识。
	ProgramID string `json:"program_id,omitempty"`
	// TaskID 是本次调优任务 ID（可选）。serve 容器的 rsi.task 标签与按任务回收
	// （ReapServe{TaskID}）依赖它；为空时容器不带该标签，只能按 owner/TTL 回收。
	TaskID string `json:"task_id,omitempty"`
	// ProgramVersion 是目标程序版本。
	ProgramVersion string `json:"program_version,omitempty"`
	// WorkDir 是目标程序的工作目录。
	WorkDir string `json:"work_dir,omitempty"`
	// Environment 是执行环境变量。
	Environment map[string]string `json:"environment,omitempty"`
	// Configuration 是当前配置。
	Configuration map[string]interface{} `json:"configuration,omitempty"`
	// Build 是构建/测试/验证/部署契约（D03 §3.3 + D06 §4.6，可选）。
	// 用户为复杂开源项目声明「怎么编译、怎么测试、怎么验证、怎么部署」；
	// 为 nil 时 Adapter 使用内置默认（如 demo 的 g++/javac 单文件编译）。
	Build *BuildSpec `json:"build,omitempty"`
	// Environments 是程序的三类执行环境（编译 / 运行 / 压测客户端，可选）。
	// 为 nil 或对应角色为 nil 时，该角色在平台本机进程执行（6 个内置 demo 的默认路径）。
	Environments *ProgramEnvironments `json:"environments,omitempty"`
	// EvalNetwork 是本次任务专属压测网络名（取值恒为 EvalNetworkName(TaskID) 的产出）。
	//
	// # 为什么由平台编排层填，而不是让适配器自己算
	//
	// 网络命名 / 创建 / 删除是**平台策略**（设计 B3 方案 A + C5），不属于任何一种语言的
	// 启动知识：四个走 serve 的适配器各算一次，就是四处会漂移的命名规则；更关键的是
	// 适配器只知道自己的 Start / Stop，**无力在任务结束时删网络**（任务边界在平台侧），
	// 若由适配器创建就成了「谁建不知道谁删」的资源泄漏。
	// 因此约定：平台评测入口解析网络名并写入本字段（见 optimizer.runServeEvaluation），
	// 适配器只把它透传到 StartServe(ServeRequest.NetworkOverride)，不判断、不创建。
	//
	// 为空（零值）= 不加入任务网络：本机 loopback 压测或用户自配 Environment.Network
	// 的场景行为与本字段引入前逐字节一致（零回归）。
	EvalNetwork string `json:"eval_network,omitempty"`
}

// EvalNetworkName 返回已解析的任务专属压测网络名（未配置返回空串）。
//
// nil 接收者安全：适配器常在 ctx 可能为 nil 的边界上取它（例如 Start 收到 nil ctx），
// 让调用方到处判空只会把判空漏写变成 panic。
func (c *Context) EvalNetworkName() string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.EvalNetwork)
}

// BuildEnvironment 返回编译环境（未配置返回 nil，表示本地执行）。
func (c *Context) BuildEnvironment() *Environment {
	if c == nil {
		return nil
	}
	if c.Build != nil && c.Build.Env != nil {
		return c.Build.Env
	}
	if c.Environments != nil {
		return c.Environments.Build
	}
	return nil
}

// RuntimeEnvironment 返回被测程序的运行环境（未配置返回 nil，表示本地执行）。
func (c *Context) RuntimeEnvironment() *Environment {
	if c == nil || c.Environments == nil {
		return nil
	}
	return c.Environments.Runtime
}

// ClientEnvironment 返回压测客户端环境（未配置返回 nil，表示本地执行）。
func (c *Context) ClientEnvironment() *Environment {
	if c == nil || c.Environments == nil {
		return nil
	}
	return c.Environments.Client
}

// ValidationEnvironment 返回执行「正确性验证命令」的环境。
//
// 优先使用 runtime 环境（验证命令通常要运行编译产物），回退到编译环境；
// 两者都未配置时返回 nil（本地执行）。
func (c *Context) ValidationEnvironment() *Environment {
	if env := c.RuntimeEnvironment(); env != nil {
		return env
	}
	return c.BuildEnvironment()
}

// CorrectnessChecks 返回契约中的正确性检查项（无则返回空切片）。
// 供 Adapter 判断「是否使用多检查项契约门禁」。
func (c *Context) CorrectnessChecks() []CorrectnessCheck {
	if c == nil || c.Build == nil {
		return nil
	}
	return c.Build.Checks
}

// BuildSpec 是构建/测试/验证/部署契约（D03 §3.3 BuildRequest/TestRequest + D06 §4.6 Correctness Contract）。
//
// 针对需要修改源码的「复杂开源项目」，用户通过此契约声明：
//   - 构建方式（build_system + build_command）
//   - 测试方式（test_command）
//   - 正确性验证方式（validation_command）
//   - 部署方式（deploy_type + deploy_spec）
type BuildSpec struct {
	SourceDir      string `json:"source_dir,omitempty"`           // 源码目录（相对 WorkDir 或绝对路径）
	BuildSystem    string `json:"build_system,omitempty"`         // cmake / maven / make / g++ / javac / custom
	BuildCommand   string `json:"build_command,omitempty"`        // 构建命令（shell，如 "cmake -B build && cmake --build build -j"）
	TestCommand    string `json:"test_command,omitempty"`         // 测试命令（shell，如 "ctest --test-dir build" / "mvn test"）
	ValidationCmd  string `json:"validation_command,omitempty"`   // 正确性验证命令（shell）
	StaticCheckCmd string `json:"static_check_command,omitempty"` // 静态检查命令（shell，如 "go vet ./..." / "clang-tidy"，D03 §6.2 Step 5）
	// ExecutablePath 是构建产物中「该运行的那个文件」，相对源码根（SourceDir 或 WorkDir）。
	//
	// 为什么需要它（F8）：源码型程序的产物位置因工具链而异 ——
	// Go 常是 bin/<name>，C# 是 bin/rsi-publish/<exe>，Java 是 target/<jar>，
	// Rust 是 target/release/<bin>。下游若按命名约定猜，猜错时实验会
	// **静默跑在上一次的旧产物上**（指标正常但与候选无关）。
	//
	// 优先级：构建器在 adapter.Result.Data["executable"] 自报的值 > 本字段。
	// 两者都没有时，controlplane 会**报错**而不是猜。
	ExecutablePath string `json:"executable_path,omitempty"`

	DeployType string `json:"deploy_type,omitempty"` // docker / binary / cluster
	DeploySpec string `json:"deploy_spec,omitempty"` // 部署配置（JSON，如 docker-compose）

	// Env 是编译环境（nil = 平台本地执行）。
	// 复杂开源项目编译依赖重，通常需要独立容器，
	// 避免污染平台进程所在机器；编译产物落在挂载的宿主机工作目录里，可被后续步骤直接使用。
	Env *Environment `json:"env,omitempty"`

	// 以下为各类命令的执行超时（秒）；0 表示使用默认值（600s）。
	BuildTimeoutSeconds      int `json:"build_timeout_seconds,omitempty"`
	TestTimeoutSeconds       int `json:"test_timeout_seconds,omitempty"`
	ValidationTimeoutSeconds int `json:"validation_timeout_seconds,omitempty"`

	// Checks 是正确的多检查项契约（D06 §4.6）：每项含类型/命令/成功条件/强制门禁/失败策略。
	Checks []CorrectnessCheck `json:"checks,omitempty"`
}

// TimeoutOrDefault 返回指定超时字段的生效值（秒），<= 0 时返回默认的 600。
func TimeoutOrDefault(seconds int) int {
	if seconds > 0 {
		return seconds
	}
	return int(shellTimeout / time.Second)
}

// BuildTimeout 返回构建命令的生效超时（秒）。
func (b *BuildSpec) BuildTimeout() int {
	if b == nil {
		return TimeoutOrDefault(0)
	}
	return TimeoutOrDefault(b.BuildTimeoutSeconds)
}

// TestTimeout 返回测试命令的生效超时（秒）。
func (b *BuildSpec) TestTimeout() int {
	if b == nil {
		return TimeoutOrDefault(0)
	}
	return TimeoutOrDefault(b.TestTimeoutSeconds)
}

// ValidationTimeout 返回正确性验证命令的生效超时（秒）。
func (b *BuildSpec) ValidationTimeout() int {
	if b == nil {
		return TimeoutOrDefault(0)
	}
	return TimeoutOrDefault(b.ValidationTimeoutSeconds)
}

// EffectiveBuildTimeout 返回 ctx 中编译命令的生效超时（秒）；ctx 或 Build 为 nil 时返回默认 600。
//
// 之所以需要这个函数：Adapter 允许传入 nil Context（内置 demo 路径），
// 直接写 ctx.Build.BuildTimeout() 会因解引用 nil 指针而 panic。
func EffectiveBuildTimeout(ctx *Context) int {
	if ctx == nil || ctx.Build == nil {
		return TimeoutOrDefault(0)
	}
	return ctx.Build.BuildTimeout()
}

// CloneContextForRollback 返回一份用于回滚的上下文副本（N14）。
//
// # 为什么要拷贝
//
// 回滚是**清理路径**：适配器在回滚期间可能改写 `Configuration`（把快照写回）。
// 若直接传调用方的指针，那次改写会污染调用方持有的任务上下文 ——
// 而调用方随后可能还要用它做「候选是否被回收干净」的核对。
//
// # 拷什么、不拷什么
//
//	拷贝：ProgramID / TaskID / ProgramVersion / WorkDir / EvalNetwork —— 这些是
//	      「对哪个程序、在哪个目录回滚」的**标识**，回滚必须看到真实值
//	不拷：Configuration / Environment / Build / Environments —— 这些是**本次候选的
//	      配置与执行环境**，回滚不该依赖它们（回滚用适配器自己保存的快照），
//	      传一份旧配置进去只会诱使适配器拿它当"要恢复成的目标"
//
// nil 入参返回非 nil 空结构体：调用方拿到的永远是可用的上下文，
// 不必到处判空（判空漏写就是 panic）。
func CloneContextForRollback(src *Context) *Context {
	out := &Context{}
	if src == nil {
		return out
	}
	out.ProgramID = src.ProgramID
	out.TaskID = src.TaskID
	out.ProgramVersion = src.ProgramVersion
	out.WorkDir = src.WorkDir
	out.EvalNetwork = src.EvalNetwork
	return out
}
