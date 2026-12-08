// Package benchmarkwiring 承载「评测引擎接线侧」的产品级验收用例（P1d）。
//
// # 为什么需要这个包
//
// `internal/benchmark` 是 Core 包：守卫要求它不依赖具体适配器子包。本包的用例
// 用**真实 jsadapter + 真 docker + 真压测器产物**验证 serve 评测的网络可达矩阵与
// 失败路径——换成中性桩会把「容器网络语义 / 端口发布 / 内置 DNS / linux 产物选择」
// 这几条被验的性质整体抽空，断言会「变绿但失效」。故按 P1a/P1b/P1c 同一手法迁到
// `tests/` 下（守卫不扫 `tests/`：checkedPackages 不含它、checkedFlatDirs 只有
// internal/adapter）。
//
// # 与 tests/optimizerwiring 的分层口径
//
// 两个包都会 import jsadapter 且都有 RSI_REAL_DOCKER 门禁，边界容易糊。判据是
// **断言的主语**：
//
//	tests/optimizerwiring （P1c）：serve 句柄的**复用**语义——Start 被调用几次、
//	                              Windows == cases × Rounds（主语 optimizer.ServeEvaluator）
//	tests/benchmarkwiring （P1d）：单次评测的**网络可达矩阵与中止分支**——目标地址口径、
//	                              容器/网络残留、连续失败中止、不可比数据不进 Pareto
//	                              （主语 benchmark.NewServeEngine().RunServe）
//
// 举例：`serve_matrix_reuse_real_test.go` 红了要查「一次 serve 有没有被多个 case 复用」；
// 本包的 `TestRealServeNetworkMatrix*` 红了要查「客户端到底能不能按容器名/宿主端口打到 serve」。
//
// # 本包的原则
//
//   - **零新桩**：夹具全是真实 jsadapter + 真实容器 + 真实 linux 压测器；迁移是
//     逐字搬运 + 只加包前缀，不是重写。
//   - **断言强度不得下降**：唯一改动的判据是「连续失败上限」——原断言（Windows > 上限）
//     因 Rounds 与上限同为 3 而结构性恒真、零检测力；迁出后改断言生产错误文案
//     「连续 3 个采样窗口失败」，检测力**上升**（见 docs/governance/p1d-design.md §2.1）。
//   - **RSI_REAL_DOCKER 门禁**：全部 6 条用例在未设置该环境变量时 t.Skip 并写明原因。
//     常规 `go test` 不拉容器；它们**不在 Tier A 的绿灯义务内，但必须能编译**。
package benchmarkwiring
