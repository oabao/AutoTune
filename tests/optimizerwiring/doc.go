// Package optimizerwiring 承载「优化器接线侧」的产品级验收用例。
//
// # 为什么需要这个包（P1c）
//
// `internal/optimizer` 是 Core 包：守卫（corehygiene）要求它既不出现产品标识、
// 也不依赖具体适配器子包（`internal/adapter/<子包>`）。但有一批用例的**断言主语
// 就是真实 Adapter 的行为**——它们必须拿到真的 `rustadapter.Adapter` /
// `starrocks.Adapter` / `jsadapter.Adapter` / `goadapter.Adapter` 实例，换成中性
// 测试替身会让「真实 Adapter 的形状（实现了哪些可选接口）会让门禁走哪一支」
// 这条被验的性质消失，断言会「变绿但失效」。
//
// 因此按 P1a/P1b 的同一手法：把产品承载的那半边迁到 `tests/` 下（守卫不扫描
// `tests/`：`checkedPackages` 不含它、`checkedFlatDirs` 只有 `internal/adapter`），
// Core 包只留「纯 Core 不变量」的用例。
//
// # 与 tests/adapterwiring 的分层口径
//
// 两个包都会 import `starrocks` / `rustadapter`，边界容易糊。判据是**断言的主语**：
//
//	tests/adapterwiring   （P1a）：适配器侧 —— 依赖探测的实现是否按声明去探、
//	                             参数发现形态、apply 语义（「适配器自己做得对不对」）
//	tests/optimizerwiring （P1c）：优化器接线侧 —— 门禁结论 → 资格限定 → Pareto 前沿、
//	                             rollback 时序、统计显著性接线、阈值接线
//	                             （「Core 有没有把适配器给的事实正确接进判定链」）
//
// 举例：`tests/adapterwiring/dependency_gate_e2e_test.go` 断言 starrocks 的 FE/BE
// **探测实现**；本包的 `dependency_gate_test.go` 断言「门禁结论 → 资格码 →
// `SelectFrontInputs`」这条**接线**是不是通的。前者红了要改适配器，后者红了要改引擎。
//
// # 本包的原则
//
//   - **零新桩**：所有夹具都是现成的真实 Adapter + 真实工程骨架（真 rust 工程 +
//     假已构建产物脚本、真 go-demo 构建、真 js serve 句柄）。迁移是**逐字搬运 + 只加
//     包前缀**，不是重写。
//   - **断言强度不得下降**：搬运时不许「顺手优化」断言，尤其不许把内嵌的
//     `*rustadapter.Adapter` **具体类型**改成 `adapter.Adapter` 接口——后者会把
//     依赖观测能力一起收窄掉（`DependencyObserver` 不在 `Adapter` 接口里），
//     门禁会改判 UNOBSERVED。这个坑本仓库已踩过 5 次。
//   - **`RSI_REAL_DOCKER` 门禁**：`serve_matrix_reuse_real_test.go` 需要真 docker，
//     未设置环境变量时 `t.Skip`（常规 `go test` 不拉容器）。它不在 Tier A 的绿灯
//     义务内，但必须能编译。
package optimizerwiring
