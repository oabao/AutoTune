# P7a Core 卫生面板 — 截图数据来源（引用截图时必须带上）

## 结论先说
截图分两级，**引用时必须区分**：

1. **真实链路证据（T05 验收只认这一级）**：`verify-real-pass.png` / `verify-real-error.png`
   —— 后端 dump 测试产出的真实响应体，字节原样回放，页面走真实的
   `request()` → `normalizeReport()` → `decideVerdict()` → 渲染，只有传输层被替换。
2. **渲染回归参考**：`c-*` / `g-*` 等其余全部 —— 「手造 fixture（按 `check.go` 逐字段复刻结构）
   + 真实渲染路径」。它们能证明「渲染逻辑对某种结构正确输入的反应」，
   **不能**证明「真实响应能走通那条路径」。


## 逐张标注（当前有效版本 `c-*`）

| 文件 | 判定档 | 数据来源 |
|---|---|---|
| `c-v1.png`、`c-v1-full.png` | `BASELINE_OK`（青） | 手造，结构与真实 PASS 响应一致：`status=PASS`、`violation_total=473` 且 `violations` **生成满 473 条**（P① 成立）、`by_class` 83/246/144=473、`by_token` 291/182=473、`by_package` 8 项 files 合计 58、`dependency_edges.current` 24 条＝基线 24 条、`added`/`removed` 空 |
| `c-v2.png`、`c-v2-full.png` | `UNKNOWN`（灰红） | 手造，按 `errorReport()` 路径复刻：`scan` 已跑完 ⇒ `violations` 473 条/`by_class`/`by_package` 全真；`LoadBaseline` 在 ④ 失败 ⇒ `scanDeps`（⑤）没跑 ⇒ `dependency_edges` 为空数组、`baseline_*` 全 0；`HTTP 500` |
| `c-v4.png` | `FAIL_ADDED`（红） | 手造：474 = 473 + 1 条新增，`added` 1 条 |
| `c-v5.png` | `FAIL_PENDING`（橙） | 手造：472 = 473 − 1，`removed` 1 条 |
| `c-zero.png` | `PASS`（绿） | 手造：全零（P7b 目标态） |
| `g-c3-blue.png` | `BASELINE_OK`（青） | 手造（`web/p7a-replay/fixture-pass.json`），用于验「C3 改蓝系第二档」+ 自测回放脚手架 |

更早的 `pass_*` / `fail_*` / `contradict*` / `error0files` / `final-*` / `f-*` / `r*` / `v5-*` / `v6-*`
系列同样是手造数据，**其中 `final-error500_body.png` 已作废**（见下）。

## 已作废的一张，以及为什么（反例，供后人鉴别）
`final-error500_body.png`：同时显示 `当前违规 473` + `依赖边 2` + `明细 5 条`。
按 `check.go` 的执行顺序 `scan(:261) → LoadBaseline(:284) → scanDeps(:303)`：
基线缺失在 `:284` 返回 ⇒ `scanDeps` 不可能执行 ⇒ 依赖边必为空；`violations` 已是 473 条。
所以那份数据自相矛盾（KPI 自己弹的「明细 5 条（与总数不符，请核对）」也在提示 P① 被违反）。
**鉴别方法：拿算式对一遍 —— 分项之和是否等于总数、某一步没跑的地方是否出现了非零值。**

## 一个必须钉住的结构事实
`ERROR` 态下 `dependency_edges` 序列化出来是 **`[]` 而不是 `null`**：
`newReport()`（`check.go:328`）已把 `EdgeReport{Current: []Edge{}, Added: ..., Removed: ...}` 初始化，
`errorReport()` 只改 `Status`/`Errors`，不碰切片。
⇒ **数据层上「扫出 0」与「没扫」完全同形**，前端只能靠判定值代理（`edgesScanned`）区分。
这就是为什么「`ERROR` 态依赖边显示「—」」不是可选优化，而是唯一手段。

## 色域纪律（§6.3.3）落地后的截图差异
当前 `c-*` 已是色域分离后的版本：
- 状态色（绿/青/橙/红/灰红）只出现在横幅、徽章、判定驱动的 KPI 数字；
- 分类色一律蓝/紫/灰：`by_class` C1 紫、C2 蓝、C3 灰；`by_token` StarRocks 蓝、Pulsar 紫；
- 事实陈述用中性 Tag：基线卡「基线文件存在」/「基线文件缺失」都是灰色。

## 回放脚手架已就绪（`web/mock-preview.html` + `web/src/mockPreview.tsx`）
字节级原样回放：`fetch` 拿到原始 `text` 后**不做 parse/stringify 往返**，直接塞进 `Response`，
只有传输层被替换，页面仍走真实的 `request()` → `normalizeReport()` → `decideVerdict()` → 渲染。
已用 `p7a-replay/fixture-pass.json` 端到端跑通（见 `g-c3-blue.png`）。

## 缺口：真实响应体回放（V2 的 T05 证据）—— **已补上**

后端已实现 dump 测试（`cmd/rsi-web/core_hygiene_routes_test.go` 的 `TestDumpHygieneResponseBodies`）：
真 `gin.Engine` + 真 `RequirePermission` + 真 `handleCoreHygiene` + 真 `corehygiene.Check`，
只跳过传输层与 DB。

```bash
RSI_COREHYGIENE_DUMP=/tmp/p7a/fe CGO_ENABLED=0 go test ./cmd/rsi-web -run TestDumpHygieneResponseBodies -v
# → real-pass.json  (200, 121181 B)
# → real-error.json (500,   1214 B)
```

### 真实回放截图（**T05 的证据只认这两张**）

| 文件 | 判定档 | 数据来源 | 断言 |
|---|---|---|---|
| `verify-real-pass.png` | `BASELINE_OK`（青） | **真实后端 dump**（字节原样回放） | 横幅「守卫通过（基线覆盖 473 条，无新增债）」+ 副文案「这不是『Core 已干净』」；KPI 473 / added 0 / removed 0 / 依赖边 24 / 扫描 503；图标与边框为**青色盾牌**（不是绿）；`by_class` 83/246/144，`by_token` 290/183 |
| `verify-real-error.png` | `UNKNOWN`（灰红） | **真实后端 dump**（字节原样回放） | 横幅「无法判定（不是通过）」+ 逐条 errors（`基线文件缺失：docs/governance/core-hygiene-baseline.json`）；**依赖边显示「—」** 并注「未扫描 —— 本次判定在依赖边扫描之前中止」；当前违规 2 条**真实显示**，脚注「基线缺失 —— 差值无法计算（不等于新增 2 条）」；全页无绿无青 |

两张均由 `playwright` 驱动 Chromium 对 `vite` dev server 实际渲染后截图（viewport 1500×1100，DPR 2）。

**`verify-real-error.png` 为什么是关键证据**：它同一份响应里同时存在
- `files_scanned=1` + `violation_total=2` + 2 条明细 ⇒ 文本扫描**真跑了**
- `dependency_edges.current=[]` ⇒ 依赖边**没跑**

这正面证明了「`[]` 不等于 0」，也是 `edgesScanned` 判定值代理在真实链路上生效的实证。
（该次 dump 用临时 fixture 根，故 `files_scanned=1` 而非 503；这是正确的 —— 它证明扫描的是指定 root。）

