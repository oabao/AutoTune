package adapter

// 本文件是「已启动的 serve 句柄」的可选访问契约（serve 评测接线的最后一环）。
//
// # 为什么需要它
//
// serve 评测要在平台层（optimizer / agent）收口生命周期：
//
//	EnsureEvalNetwork → AcquireServeLease → Start → defer StopServe
//
// 其中「Start」必须经 Adapter.Start（只有适配器知道自己的启动命令：node / php -S / 二进制），
// 而 Benchmark.ServeEngine.RunServe 需要的却是一个 *ServeHandle（它据此算出客户端可达地址、
// 读 cgroup 计数器、判健康）。Start 的返回值是 *Result（给前端看的 Data 字典），
// 不携带句柄——句柄一直在适配器自己的 serves map 里。
//
// 于是这里补一个**可选**接口：实现了 serve 的适配器开放「按 ctx 取句柄」，平台层就能
// 在不复制启动命令的前提下拿到句柄。为什么是可选接口而不是给 Adapter 核心接口加方法：
// 与 LoadDriverProvider 同一理由——给核心接口加方法会逼 11 个适配器都写一份空实现，
// 「有 serve / 没有 serve」的三态能力矩阵会退化成「都实现但返回 nil」，平台无法区分
// 「没有这个能力」与「有但配置错了」。

// ServeHandleProvider 由「真的能启动 serve」的 Adapter 实现（当前：js / php / rust / csharp
// 这一类走 StartServe 统一启动器的适配器）。
type ServeHandleProvider interface {
	// ServeHandleOf 返回 ctx 对应的已启动 serve 句柄；未启动返回 nil。
	//
	// 实现约定：
	//   - 键必须是 serveKey(ctx)（programID|abs(workDir)），与 Start / Stop / HealthCheck 一致，
	//     否则「Start 成功但取不到句柄」，平台会把它当成缺陷并回滚；
	//   - 必须是幂等的只读操作：不启动、不清理、不改内部状态（并发调用安全）。
	ServeHandleOf(ctx *Context) *ServeHandle
}

// ServeHandleOf 取适配器已启动的 serve 句柄（未实现接口 / 未启动 → (nil, false)）。
//
// 返回值 ok 的语义是「该适配器**支持**按 ctx 取句柄」，句柄本身可能为 nil（尚未启动）。
// 平台层据此区分两件事：
//   - !ok：适配器没有开放句柄 → serve 评测无法进行（属于接线缺陷，应跳过候选并报错，
//     而不是让 RunServe 拿着 nil 句柄崩掉）；
//   - ok && nil：适配器支持但当前没有存活句柄 → 启动失败或已被回收，同样跳过候选。
func ServeHandleOf(a Adapter, ctx *Context) (*ServeHandle, bool) {
	if a == nil {
		return nil, false
	}
	provider, ok := a.(ServeHandleProvider)
	if !ok {
		return nil, false
	}
	return provider.ServeHandleOf(ctx), true
}
