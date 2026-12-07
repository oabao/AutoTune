package phpadapter

// 本文件实现 `RollbackConfigIsVerifiableNoop` 的**能力声明**（N41，契约见
// internal/adapter/rollback_verify.go 的 RollbackConfigNoopDeclarer）。
//
// # 为什么 PHP 可以诚实地说「本次配置回滚无外部状态变更」
//
// 这不是「大概没事」，是代码路径可静态证明的事实。看两条路径：
//
//	ApplyConfiguration（phpadapter.go）
//	    a.snapshot = copyConfig(ctx.Configuration)   // 内存
//	    adapter.ApplyConfig(ctx, cfg)                // 内存（合并进**新** map）
//
//	RollbackConfig（phpadapter.go）
//	    ctx.Configuration = copyConfig(a.snapshot)   // 内存
//
// 两条路径都**不碰磁盘**：不改 php.ini，不改 php-fpm 的 pool 配置，
// 也不写 work_dir 里的任何文件。配置只在运行时被翻译成 `-d key=value`
// 或环境变量注入到子进程（见 run.go / ini.go 的 iniOverrides）。
//
// 因此「配置回滚之后，配置环境与实验前一致」在构造上恒成立 ——
// 没有需要恢复的外部状态，也就没有可读回比对的东西。
//
// # 声明范围必须窄化（不得顺手把别的东西一起盖掉）
//
// 本声明只覆盖「**本次配置回滚**」这一件事。以下两类副作用**不在**本声明范围内，
// 它们来自别的执行路径，需要各自的清理/核验机制：
//
//	① serve 进程写的 `<work_dir>/.rsi/`（php-fpm pool 配置，ini.go 的
//	   writeServeFPMConfig）。那是「启动 serve 进程」的路径，与 ApplyConfiguration
//	   毫无关系；它的清理责任属于 serve 句柄的 Stop（N38 记录过该目录的残留问题）。
//	   把 `.rsi/` 残留一起盖进「无副作用」里是不诚实的 —— 一旦 Stop 清理失败，
//	   用户目录里就会留下文件，而本声明并不能证明那里干净。
//
//	② L3 源码补丁对用户 .php 源文件的改写（source.go 的 os.WriteFile）。
//	   那是源码优化阶段的路径，同样与配置回滚无关，由源码补丁自己的回滚负责。
//
// 换句话说：
//
//	能证明：配置回滚这一步零文件/零系统配置副作用，环境状态不会被它改变。
//	不能证明：`.rsi/` 临时文件干净、L3 补丁已撤销 —— 这两件事本声明**不管**。
//
// # 与 RollbackConfig 注释里那句话的关系
//
// RollbackConfig 的注释写着「由于适配器从不改写 php.ini / pool 配置，回滚只需恢复
// 内存快照」。本声明是那句话在**能力契约**层面的表达：RollbackConfig 说「我做了什么」，
// RollbackConfigIsVerifiableNoop 说「我说的这件事可以被静态证明，因此免核验」。
// 两者必须一致 —— 若哪天 PHP 适配器开始落盘写配置（例如真的改写 php.ini），
// 这个声明必须同时被删除，并改实现 VerifyRolledBack。为保证这一点，
// 本文件用编译期断言钉住接口，用测试钉住「声明为真且不伪造核验实现」。

import (
	"context"

	"rsi-platform/internal/adapter"
)

// 编译期断言：PHP 适配器声明「回滚无状态变更」的能力契约。
var _ adapter.RollbackConfigNoopDeclarer = (*Adapter)(nil)

// RollbackConfigIsVerifiableNoop 返回 true：本次**配置**回滚无外部状态变更。
//
// 恒为 true 是有依据的常量表达式，不是「永远返回 true 图省事」：
// 它成立的前提是 ApplyConfiguration / RollbackConfig 只操作内存
// （见本文件顶部与 phpadapter.go 的注释，以及 verify_test.go 里
// 「配置应用与回滚在 work_dir 里不产生任何文件」这条可执行证据）。
//
// 参数 context 目前不参与判断：本适配器的配置回滚路径没有任何需要等待/取消的
// 外部动作，也没有「部分回滚」的状态。签名保留是为了与其他适配器的核验能力
// 共用同一个契约形状（将来若引入超时/取消语义，无需改接口）。
func (a *Adapter) RollbackConfigIsVerifiableNoop(_ context.Context) bool { return true }
