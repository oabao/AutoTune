package adapter

// 本文件定义「预热失败如何处置」的**能力声明**（CapabilityProfile.Warmup）。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §1.2
//
//	用户拍板：预热失败**按错误类型分流**，不一律阻断也不一律忽略。
//
// 默认策略（设计原文）：通用 Adapter `WARN_AND_CONTINUE`；
// 长驻服务、分布式 Adapter、需 JIT/缓存/连接就绪的 Adapter `BLOCK_ON_NOT_READY`。
//
// 为什么策略必须是**声明**而不是平台硬编码：
//
//	同一份失败对两类程序的意义完全不同。
//	  CLI / 批处理：预热只是「先跑一遍让缓存热起来」，失败 ⇒ 数字偏冷，样本仍可用
//	  常驻服务：预热承担的是「建立连接、加载缓存、JIT 就绪」，失败 ⇒ 程序**没就绪**，
//	            后面采到的不是「偏冷的数字」而是**错误页 / 空转 / 上一次残留的结果**
//	平台不能靠程序类型猜 —— 只能让 Adapter 声明，平台按声明走。

// WarmupMode 声明预热失败的处置策略。
//
// 三态 + 一个「未声明」：
//
//	""                未声明 ⇒ 平台按 Lifecycle 推导（见 EffectiveWarmupPolicy）
//	NONE              不支持预热 ⇒ 直接跳过，**不算失败**
//	WARN_AND_CONTINUE 失败只降级告警（warmup_degraded）后继续
//	BLOCK_ON_NOT_READY 失败即视为程序未就绪 ⇒ 阻断，判 INFRASTRUCTURE_INVALID
type WarmupMode string

const (
	// WarmupModeUnspecified 表示未声明（零值）。
	//
	// 语义是「不知道」而不是「不支持」：平台按 Lifecycle 推导默认策略。
	// 把它当成 NONE 会让所有旧 Adapter 的预热静默消失（把不确定性变成错误结论）。
	WarmupModeUnspecified WarmupMode = ""
	// WarmupModeNone 表示 Adapter 不支持预热：跳过，不算失败。
	//
	// 判成失败会把所有「没有预热概念」的 Adapter 的实验都判失败。
	WarmupModeNone WarmupMode = "NONE"
	// WarmupModeWarnAndContinue 表示失败只降级告警后继续（通用程序默认）。
	WarmupModeWarnAndContinue WarmupMode = "WARN_AND_CONTINUE"
	// WarmupModeBlockOnNotReady 表示失败即阻断（长驻服务 / 分布式 / 需就绪条件的程序）。
	WarmupModeBlockOnNotReady WarmupMode = "BLOCK_ON_NOT_READY"
)

// IsValidWarmupMode 判断取值是否合法。
//
// 空串合法（= 未声明）。只有非空且不在枚举内的值才非法 ——
// 拼写错误必须显式报错，不能静默当成 NONE。
func IsValidWarmupMode(m WarmupMode) bool {
	switch m {
	case WarmupModeUnspecified, WarmupModeNone, WarmupModeWarnAndContinue, WarmupModeBlockOnNotReady:
		return true
	}
	return false
}

// OrDefault 返回归一化后的策略：未声明 ⇒ WARN_AND_CONTINUE（设计默认值）。
//
// 注意 None 不在这里被改写：None 的语义是「不支持预热」，由调用方在
// 执行前就短路掉，走到失败分流时它没有意义。
func (m WarmupMode) OrDefault() WarmupMode {
	if m == WarmupModeUnspecified {
		return WarmupModeWarnAndContinue
	}
	return m
}

// EffectiveWarmupPolicy 返回归一化后的预热策略。
//
// 优先级：
//
//	① 显式声明（非空）                          ⇒ 按声明
//	② Lifecycle = LONG_RUNNING（RequiresWaitReady）⇒ BLOCK_ON_NOT_READY
//	③ 其它（含 Lifecycle=NONE / ONE_SHOT）        ⇒ WARN_AND_CONTINUE
//
// 为什么复用 Lifecycle 而不是再加一个「是否长驻」字段：
// Lifecycle 已经回答了「程序启动后是否需要等待就绪」（RequiresWaitReady），
// 而预热失败是否致命，判据正是「预热是不是就绪的必要步骤」—— 同一个事实，
// 不该有第二个字段去重复表达（两处不一致时无法判断谁对）。
//
// 显式声明仍然保留，因为「分布式 / 需要 JIT 缓存预热」这类程序未必是
// LONG_RUNNING（例如每次执行都要重新 JIT 的批处理程序）。
func (p CapabilityProfile) EffectiveWarmupPolicy() WarmupMode {
	if p.Warmup != WarmupModeUnspecified {
		return p.Warmup
	}
	if p.RequiresWaitReady() {
		return WarmupModeBlockOnNotReady
	}
	return WarmupModeWarnAndContinue
}
