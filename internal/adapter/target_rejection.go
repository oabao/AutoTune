package adapter

import "errors"

// 本文件定义「目标明确拒绝了这次的取值」的**结构化证据**（N45-g 的直接下游）。
//
// # 为什么需要它
//
// N45-g 之后，平台**不再用假边界改写模型给的值**（数据源里没有 Min/Max，猜出来的
// 边界会变成搜索空间的采样域）。于是「模型给了一个目标不接受的值」是设计上允许、
// 而且必然会发生的输入。它的结局必须是可读的一句话：
//
//	候选 compaction_threads=999999 ⇒ 值原样下发 ⇒ 目标拒绝
//	  ⇒ 跳过记录带 TARGET_REJECTED_VALUE + 目标原文（用户知道该换候选）
//
// 没有这个证据时，同一条链落的是零值（未归因）：链没断，但那句「还有哪条链没归因」
// 的度量被一条**其实很好归因**的失败长期占着，度量就失去意义了。
//
// # 为什么是类型而不是关键词（N45 §2.1 第 2 条）
//
// 「目标拒绝了取值」有一个**结构性判据**：我们发出了请求，目标**回了响应**，并且在
// 响应里说不行 ——
//
//	HTTP:  resp != nil && resp.StatusCode 非 2xx
//	SQL:   *mysql.MySQLError（服务端返回了错误包）
//
// 与「连不上 / 超时 / 目标没响应」是两类：后者的处置是可重试，前者换候选才有意义。
// 用 `strings.Contains(err, "invalid")` 之类的关键词表去猜，措辞一改就认不出 ——
// 本仓库已经吃过一次这个亏（dispatch_boundary.go 的教训）。
//
// # 只在「已知自己正在下发参数值」的地方构造
//
// 三个产生点（都在 apply 现场，代码不需要猜自己在干什么）：
//
//	starrocks/component.go  setBEConfig         → BE 的 /api/update_config 非 2xx
//	starrocks/fe_console.go mysqlFEConsole.Set  → admin set frontend config 的 SQL 错误包
//	pulsar/pulsar.go        post                → /admin/v2/brokers/configuration/... 非 2xx
//
// 快照读失败（N42 那几处）**不是**目标拒绝取值：那是「读不到」，已有自己的码。

// TargetRejection 表示目标收到了下发请求并明确拒绝。
//
// Error() 返回的文案由构造方决定，**原样就是给人看的那句话**：本类型只负责让码能被
// 结构化地取回，不负责重新组织文案（N42/N45 的「文案一字不改，只多一个码」）。
type TargetRejection struct {
	// Key 是被拒绝的参数名（批量下发里定位是哪一个）。
	Key string
	// Status 是目标的响应状态（HTTP 状态码 / SQL 错误号）；0 表示该通道没有状态码。
	Status int
	// detail 是完整的人读文案（含 Key 与目标原文）。
	detail string
	// wrapped 是目标的原始错误（可空）：保留整条链，排障信息不丢。
	wrapped error
}

// Error 返回构造时给的完整文案（一字不改）。
func (e *TargetRejection) Error() string {
	if e == nil {
		return ""
	}
	return e.detail
}

// Unwrap 保留目标的原始错误链（调用方仍可用 errors.Is/As 判定底层原因）。
func (e *TargetRejection) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.wrapped
}

// NewTargetRejection 构造一条「目标拒绝了取值」的证据。
//
// detail 是**已经组织好的**人读文案（调用方用它保持既有文案不变）；
// wrapped 可为 nil。
func NewTargetRejection(key string, status int, detail string, wrapped error) error {
	return &TargetRejection{Key: key, Status: status, detail: detail, wrapped: wrapped}
}

// AsTargetRejection 从错误链里取回失败证据。
func AsTargetRejection(err error) (*TargetRejection, bool) {
	if err == nil {
		return nil, false
	}
	var rej *TargetRejection
	if errors.As(err, &rej) {
		return rej, true
	}
	return nil, false
}

// IsTargetRejection 报告错误链里是否有「目标拒绝了取值」的证据。
func IsTargetRejection(err error) bool {
	_, ok := AsTargetRejection(err)
	return ok
}

// AllTargetRejections 报告**每一次**下发失败都是目标拒绝。
//
// # 为什么是「全部」而不是「任何一个」
//
// 这个判据要支撑的结论是「这次候选失败的原因是目标拒绝了取值」。一批下发里若混着
// 连接失败（环境）与被拒（取值），那个结论对整次候选就**不成立** —— 此时如实留在
// 未归因（读者看 Reason 原文，里面每个键的失败原因都在），而不是挑一个码盖住另一半。
//
// 空列表返回 false（没有失败谈不上「都是拒绝」）。
func AllTargetRejections(errs []error) bool {
	if len(errs) == 0 {
		return false
	}
	for _, err := range errs {
		if !IsTargetRejection(err) {
			return false
		}
	}
	return true
}
