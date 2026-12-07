// Package adapterwiring 承载从 internal/adapter 顶层迁出的验收用例（P1a）。
//
// # 这个包存在的原因
//
// 它们曾因「用真实 Adapter / 引用真实产品文件路径」而无法留在 Core
// （docs/architecture/platform-positioning.md §10.1：Core 不得依赖具体 Adapter，
// 也不得在标识符/字符串/注释里出现具体产品名）。
//
// 判据（docs/governance/p1-pre-batch-inventory.md §5.1）：**断言里是否出现具体产品名
// 或适配器 ID**。出现 ⇒ 验的是产品，迁到 tests/；不出现 ⇒ 验的是 Core，留在原处。
//
// # 本包允许出现产品名
//
// 本包**允许**出现具体产品名与适配器 ID —— 这是它的职责，不是疏漏：
//
//   - 这些用例的被测对象就是某个产品的真实 Adapter（`New(...)` 的实参、环境变量名、
//     事实 ID 只有真实实现能产出）；
//   - 白名单式静态守卫的键必须是**真实文件路径**，中性化的路径会变成死豁免
//     （豁免了一条不存在的文件 ⇒ 看起来守住了，实际什么都没守）。
//
// # 迁出没有降低覆盖（P1-pre §5.2 三条件）
//
//  1. 原始输入保留：真实 Adapter 构造参数、`t.Setenv` 的环境变量、用例表全部原样；
//  2. 独立预期值保留：断言里的期望值不是从被测代码反推的，仍是手写常量；
//  3. 真实 Adapter 保留：没有把 `New(...)` 换成手写桩 —— 换桩等于把断言换成空断言。
//
// 文件名与测试函数名**刻意保留产品名**：它们是审计线索（「哪个产品的哪条缺陷被这条
// 测试钉住」），去掉会让「缺陷 → 回归测试」的追溯断掉（p1a-design §4.3）。
//
// # 为什么不需要额外的守卫防止它们被搬回 internal/
//
// 结构已经守住：任何人往 `internal/adapter/*.go` 顶层重新 import 具体 Adapter
// ⇒ 依赖边 0→1 ⇒ corehygiene 报 `added` ⇒ `TestNoProductNamesInCoreHygiene` 变红。
package adapterwiring
