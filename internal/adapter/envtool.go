package adapter

// 本文件承载「宿主工具链门禁」的判定契约（D2）。
//
// 背景：各语言 Adapter 的 ValidateEnvironment 目前一律用 exec.LookPath 探测宿主工具链
// （go / javac / g++ / cargo / dotnet / php / node），探测不到就直接判定「工具链不可用」。
// 但一旦用户为程序配了 docker 环境，工具链由镜像提供，宿主有没有装与该程序能否执行无关，
// 这种探测会把「容器里明明能编译」的程序直接拒掉。
//
// 正确的判定不是「宿主有没有工具链」，而是「本次执行是否依赖宿主工具链」——
// 本函数回答的正是后者。Adapter 侧改造（按环境决定是否门禁）由后续任务完成。

// HostToolchainRequired 报告是否必须以「宿主工具链可用」为前置条件。
//
// 语义：
//   - env 为 nil / Kind 为空 / local → true：命令在平台同机进程执行，工具链必须由宿主提供，
//     保持现有门禁行为不变（本机模式零回归）；
//   - docker / remote → false：工具链由环境（容器镜像 / 远端主机）提供，
//     宿主探测结果不足以否决执行；
//   - 未知 Kind → true：无法判定执行位置时保守起来，宁可先拦住，也不要放到一个不明环境里跑。
func HostToolchainRequired(env *Environment) bool {
	switch effectiveKind(env) {
	case EnvDocker, EnvRemote:
		return false
	default:
		return true
	}
}
