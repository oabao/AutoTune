package adapter

import (
	"fmt"
	"sort"
	"strings"
)

// EnvKind 环境类型。
//
// 一个「程序环境」描述一次命令在**哪里**执行：平台同机进程（local）、
// 独立容器（docker），或未来的远端主机（remote）。
type EnvKind string

const (
	// EnvLocal 平台同机执行（仅用于 demo / 快速验证，不具备资源隔离）。
	EnvLocal EnvKind = "local"
	// EnvDocker 独立容器执行（生产路径：编译 / 运行 / 压测各自独立容器）。
	EnvDocker EnvKind = "docker"
	// EnvRemote 远端主机执行（预留，本轮未实现，返回明确「未支持」错误）。
	EnvRemote EnvKind = "remote"
)

// EnvRole 环境角色：一个项目最多三个角色。
type EnvRole string

const (
	// RoleBuild 编译环境（构建产物需要落地到宿主机工作目录）。
	RoleBuild EnvRole = "build"
	// RoleRuntime 被测程序运行环境。
	RoleRuntime EnvRole = "runtime"
	// RoleClient 压测客户端环境。
	RoleClient EnvRole = "client"
)

// defaultContainerWorkDir 是未显式声明容器内工作目录时的默认挂载点。
const defaultContainerWorkDir = "/rsi/work"

// Environment 单个环境的定义。
//
// Kind 为空字符串时按 EnvLocal 处理，以兼容「用户没有配置环境」的历史契约。
//
// # 路径约定（Docker 环境）
//
// 当 Kind == "docker" 时，ExecRequest.Command 内的路径必须相对 WorkDir 表达
// （如 "./target/release/app"），不得使用宿主绝对路径——容器内不存在宿主路径，
// 拼进去只会得到 `sh: <path>: not found`（exit 127）。适配器统一通过
// adapter.EnvPath / adapter.MustEnvPath 做这一步转换（见 pathmap.go）：
//   - env 为 nil/local 时 EnvPath 原样返回，本机执行零回归；
//   - workDir 之外的绝对路径无法表达，由 MustEnvPath 返回可操作错误，
//     提示改用相对 workDir 的路径或为该路径增加 Mounts。
//
// 前提：WorkDir 是「被挂载进容器的宿主目录」，执行层用 `-v <host>:<container>`
// 把它挂到容器工作目录，`-w` 指向那里，因此「相对 workDir 的路径」在容器内天然有效。
// 执行层会在启动容器前校验 `-w` 处的挂载确实来自本次 workDir（validateWorkDirMounted）。
//
// BuildSpec 的 BuildCommand / ValidationCmd / checks[].command 若由用户手写，
// 同样受此约束；含宿主绝对路径时执行层会在失败信息里追加提示。
type Environment struct {
	Kind EnvKind `json:"kind"`
	// Docker 专用。
	Image      string            `json:"image,omitempty"`        // 如 golang:1.22 / openjdk:21 / starrocks/allin1-ubuntu
	WorkDir    string            `json:"work_dir,omitempty"`     // 容器内工作目录（绝对路径，缺省 /rsi/work）
	Mounts     []EnvMount        `json:"mounts,omitempty"`       // 宿主机目录挂载（缺省为宿主 WorkDir → 容器 WorkDir）
	Env        map[string]string `json:"env,omitempty"`          // 容器内环境变量
	CPULimit   float64           `json:"cpu_limit,omitempty"`    // CPU 核数上限，如 4.0（0 = 不限制）
	MemLimitMB int               `json:"mem_limit_mb,omitempty"` // 内存上限 MB（0 = 不限制）
	Network    string            `json:"network,omitempty"`      // host / bridge / rsi-net（缺省 bridge）
	// Remote 专用（预留）。
	Host string `json:"host,omitempty"`
}

// EnvMount 宿主机 → 容器挂载。
type EnvMount struct {
	HostPath      string `json:"host_path"`
	ContainerPath string `json:"container_path"`
	ReadOnly      bool   `json:"read_only,omitempty"`
}

// ProgramEnvironments 一个项目的三类环境。
//
// 注意：三个角色的路径约定完全相同（见 Environment 的「路径约定（Docker 环境）」）；
// 另外构建环境与运行环境必须是同平台、同 libc 的组合，否则容器内构建出的产物
// 在运行容器里会以 `exec format error` / `not found` 失败。
type ProgramEnvironments struct {
	Build   *Environment `json:"build,omitempty"`
	Runtime *Environment `json:"runtime,omitempty"`
	Client  *Environment `json:"client,omitempty"`
}

// For 按角色返回对应环境（未配置返回 nil）。
func (p *ProgramEnvironments) For(role EnvRole) *Environment {
	if p == nil {
		return nil
	}
	switch role {
	case RoleBuild:
		return p.Build
	case RoleRuntime:
		return p.Runtime
	case RoleClient:
		return p.Client
	default:
		return nil
	}
}

// effectiveKind 返回环境的实际类型：Kind 为空按 EnvLocal 处理，env 为 nil 亦为 EnvLocal。
func effectiveKind(env *Environment) EnvKind {
	if env == nil || strings.TrimSpace(string(env.Kind)) == "" {
		return EnvLocal
	}
	return env.Kind
}

// Isolated 判断 runtime 与 client 是否环境隔离。
//
// 判定规则（用于告警：同环境会因资源竞争污染压测数据）：
//   - runtime 与 client 都未配置（都走平台本地）→ 未隔离，返回 false；
//   - client 未配置（用户没配压测客户端，客户端在平台本地跑）→ 视为隔离，返回 true；
//   - 两者 Kind 不同（如 runtime=docker、client=local）→ 视为隔离，返回 true；
//   - 两者都是 docker 且镜像不同 → 隔离，返回 true；
//   - 两者都是 docker 且镜像相同 → 本轮简化认定为「未隔离」，返回 false；
//   - 两者都是 local / 都是 remote 且无差异 → 未隔离，返回 false。
func (p *ProgramEnvironments) Isolated() bool {
	if p == nil {
		return false
	}
	// 两者都未配置：全部跑在平台同机进程，没有任何隔离。
	if p.Runtime == nil && p.Client == nil {
		return false
	}
	// 用户没有配置压测客户端：客户端命令在平台本地跑，不会与被测程序争抢容器资源。
	if p.Client == nil {
		return true
	}
	rk, ck := effectiveKind(p.Runtime), effectiveKind(p.Client)
	if rk != ck {
		return true
	}
	if rk != EnvDocker {
		// 同为 local（或同为 remote 且主机相同）→ 无隔离。
		return false
	}
	// 同为 docker：镜像不同即视为独立环境；镜像相同则可能指向同一容器，保守判定为未隔离。
	return strings.TrimSpace(p.Runtime.Image) != strings.TrimSpace(p.Client.Image)
}

// IsolationWarning 返回环境隔离的告警文案；已隔离（或无法判定）时返回空串。
//
// 供上层在创建任务时提示用户：同环境压测会让压测客户端与被测程序争抢同一份 CPU/内存，
// 测得的吞吐/延迟不可信。
func (p *ProgramEnvironments) IsolationWarning() string {
	if p == nil {
		return ""
	}
	if p.Isolated() {
		return ""
	}
	if p.Runtime == nil && p.Client == nil {
		return "运行环境与压测客户端均未配置，二者都在平台同机进程执行，压测结果会受平台自身负载干扰；建议为 runtime/client 配置独立容器。"
	}
	rk, ck := effectiveKind(p.Runtime), effectiveKind(p.Client)
	if rk != EnvDocker || ck != EnvDocker {
		return "运行环境与压测客户端同处平台本机（local），资源竞争会污染压测数据；建议至少为 client 配置独立 docker 环境。"
	}
	return fmt.Sprintf(
		"运行环境与压测客户端使用同一镜像（%s），若指向同一容器会相互竞争 CPU/内存；建议为 client 指定不同镜像。",
		strings.TrimSpace(p.Runtime.Image))
}

// sortedEnvKeys 返回环境变量名的字典序切片，保证生成的命令行参数稳定（便于单测与缓存）。
func sortedEnvKeys(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
