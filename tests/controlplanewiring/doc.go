// Package controlplanewiring 承载从 internal/controlplane 迁出的**产品接线**验收用例（P1b）。
//
// # 这个包存在的原因
//
// 它们曾因「断言里出现具体产品名/产品适配器 ID」或「必须用真实 Adapter 实例才能成立」
// 而无法留在 Core（docs/architecture/platform-positioning.md §10.1：Core 不得依赖
// 具体 Adapter，也不得在标识符/字符串/注释里出现具体产品名）。
//
// 判据（docs/governance/p1b-design.md §3.1，沿用 p1-pre §5.1 并加一条结构判据）：
//
//	J1 内容判据：断言里出现具体产品名或产品适配器 ID ⇒ 验的是产品 ⇒ 迁出。
//	J2 结构判据：用例必须有真实 Adapter 实例才成立（真机 e2e / 真实 ApplyConfiguration /
//	            真实 serve 链）⇒ 迁出。「Core 不得依赖具体 Adapter」是结构约束而不是
//	            文案约束；留在 Core 就只能靠桩，而桩会让断言变空。
//	J3 可行性判据：用例依赖包内未导出符号（programDef / r.tasks / r.execute …）⇒
//	            不能整体迁出（Go 包边界）⇒ 留原地改桩或原地拆。
//	优先级：J3 > J2 > J1（J3 是硬约束）。
//
// # 归属判据（与 tests/adapterwiring 的边界）
//
// `adapterwiring` 是「adapter 侧接线」，本包是「controlplane 侧接线」。
// `dependency_observer_e2e_test.go` 这类「用真实 Adapter 验 controlplane 门禁」的用例
// 天然跨界。裁定（p1b-design §7 R4）：按**被测对象所属的 Core 包**归，不按
// 「用了谁的 Adapter」归 ⇒ 被测的是 controlplane.GateDependencies / CollectLiveFacts /
// ReconcileDependencies / StageHandler，因此归本包。
//
// # 本包允许出现产品名
//
// 与 tests/adapterwiring 同理，这是职责不是疏漏：
//
//   - 这些用例的被测对象就是某个产品的真实 Adapter（New(...) 的实参、能力清单里的
//     op 名与 Label 只有真实实现能产出）；
//   - 把产品名改成中性串等于把「验证真实声明」换成「验证我自己写的常量」，
//     断言立刻变成空断言（P1-pre §5.2 第 2、3 条：独立预期值与真实 Adapter 都要保留）。
//
// 文件名与测试函数名刻意保留产品/语义标识：它们是审计线索
// （「哪个缺陷被哪条测试钉住」），去掉会让「缺陷 → 回归测试」的追溯断掉。
//
// # 为什么不需要额外的守卫防止它们被搬回 internal/
//
// 结构已经守住：任何人往 internal/controlplane 重新 import 具体 Adapter 或
// bootstrap ⇒ 依赖边 0→1 ⇒ corehygiene 报 `added` ⇒ TestNoProductNamesInCoreHygiene
// 变红。不靠人记（p1b-design §7 R5）。
//
// # 覆盖没有降低
//
// 迁移侧的每条用例都保留：① 原始输入（真实 Adapter 构造参数 / 用例表）；
// ② 独立预期值（手写常量，不从被测代码反推）；③ 真实 Adapter（没有换桩）。
// 留侧改用中性桩的用例，其原产品事实由本包的对应文件继续负责
// （对照表见 p1b-design §3.2 的「产品事实去哪了」段落）。
package controlplanewiring
