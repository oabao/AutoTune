package adapter

// 本文件定义 Domain Adapter 的**通用领域能力契约**（D03 §3.5）。
//
// # 为什么 Core 只认「操作名 + 参数 + 结果」，不认具体领域操作
//
// 领域操作名由 Domain Adapter 在自己 Manifest 的 DomainOperations[].Name 里声明，
// 经 /programs/:id 的 domain_capabilities 暴露给前端，再由
// POST /programs/:id/component/:op 回传。也就是说**操作名是 Adapter 与用户之间的
// 协议**，Core 只是转发者：
//
//	Manifest.DomainOperations[].Name  →  前端展示 / 用户点击  →  :op  →  本接口
//
// 一旦 Core 用 `switch op { case "<某个领域操作名>": … }` 认识具体操作名，Core 就重新
// 变成了「产品结构」：新增一个 Domain Adapter 必须改 Core 才能用。这正是本契约要
// 消掉的东西 —— 故这里只有**操作名透传**，没有按操作分的方法。
//
// 判定力边界：Core 不解读 op 的语义、不校验 params 的键、不假设 Result 的结构。
// 这三件事全部由实现方（Domain Adapter）负责，Core 只负责「转达 + 把 error 原样上抛」。

// DomainOperationInvoker 是 Domain Adapter 的领域操作执行契约。
//
// 消费点：
//   - controlplane.Registry.supportsDomainOp（DomainCapabilities[].Available 的判定）
//   - controlplane.Registry.InvokeDomainOperation（POST /programs/:id/component/:op）
//
// 实现方：既有 Domain Adapter（`internal/adapter/<domain>/component.go`，各自写
// 编译期断言 `var _ adapter.DomainOperationInvoker = (*Adapter)(nil)`）。
type DomainOperationInvoker interface {
	// SupportsDomainOperation 报告本 Adapter 是否支持某个领域操作。
	//
	// op 取自本 Adapter 自己 Manifest.DomainOperations 的 Name。实现**必须**由该清单
	// 派生（决策 D4：Manifest 是能力唯一事实源），不得另立白名单 —— 两份清单漂移后
	// 的症状是「前端能点，点了报错」，而且报的是「未知领域操作」，排障方向完全错。
	//
	// ★ 正因为它必须由各 Adapter 自己回答，「实现了本接口」**不等于**「支持任何 op」：
	// 跨产品负例（A 产品的 op 名问到 B 产品上）必须返回 false。这是既有验收用例
	// TestSupportsDomainOpDispatch 钉死的行为，也是本接口有两个方法而不是一个的原因。
	SupportsDomainOperation(op string) bool

	// InvokeDomainOperation 执行一个领域操作。
	//
	// params 是操作参数（今天只有配置变更类操作使用，其余传 nil）。op 的语义、
	// params 的键、Result 的内容全部由实现方解释。
	//
	// 返回 error 时 Core 原样上抛（HTTP 层转 400 + {"error": …}），**不做兜底、
	// 不做重试、不把 error 翻译成"不支持"** —— 后者会把「参数写错」伪装成「能力缺失」。
	InvokeDomainOperation(ctx *Context, op string, params map[string]interface{}) (*Result, error)
}

// DomainStateRestorer 是领域副作用恢复契约（平台级关切，**不是**用户可调用的操作）。
//
// # 为什么与 DomainOperationInvoker 分开，而不是复用 op = "rollback_config"
//
// 因为 Core 一旦写出那个字符串，就重新"认识"了 Adapter manifest 里的一个键 ——
// 这正是本批要消掉的耦合形态（Core 决定 Adapter 的 manifest 里有哪些 key）。
// 语义上两者也不同：
//
//	InvokeDomainOperation —— 用户可调用、必须在 Manifest 里声明、出现在能力清单里
//	RestoreDomainState    —— 执行体无条件收尾动作、不声明、不出现在能力清单里
//
// # 为什么必须有它（没有它会退化成什么）
//
// 执行体跑完一个候选后必须撤销领域配置变更（否则下一个候选跑在被改过的集群上）。
// 若不做成契约，调用方只能 `a.(interface{ RollbackConfig(*Context) (*Result, error) })`
// —— 匿名接口里的方法名仍是产品结构，C1 从 adapter 挪到 controlplane，总数不变。
//
// 消费点：
//   - controlplane.restoreComponentConfig（internal/controlplane/runner.go:537 的 defer）
//   - replay.restoreComponentConfig（internal/replay/executor.go:153 的 defer）
//
// 实现方：既有 Domain Adapter（同上，编译期断言 `DomainStateRestorer`）。
type DomainStateRestorer interface {
	// RestoreDomainState 把领域配置恢复到本次变更前的值（best-effort）。
	//
	// 失败不阻断任务结果：调用方一律 `_, _ =` 丢弃返回值 —— 回滚核验另有自己的
	// 通道（RollbackVerifier / VerifyRolledBack），不靠这里报错。
	RestoreDomainState(ctx *Context) (*Result, error)
}
