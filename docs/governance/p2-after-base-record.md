# P2 `AFTER_BASE` 定锚记录（§9.8）

- 记录时间：2026-12-11（最终重放开始前）
- 指定人：验收方（主理人）
- `AFTER_BASE = 4b1fd99`（规格定稿提交：R16 的 §9.1 / §7.3 D-C / 常量 / T4/T18 测试 / T1 `wantCode`）
- `AFTER = d6f7cd7`（验收报告提交；代码提交为 `36b98e6`，Go 代码与 `eb787ff` 相同）
- 依据：
  1. §9.8 要求「`AFTER_BASE` 必须是 PR0 落地后的那个提交 sha」且「基线不许选晚了」——`4b1fd99..d6f7cd7` 区间内**确有** `scripts/mut` 提交（`36b98e6` 加 `M-BC…M-BJ` 8 条），且 `p2-design.md` 在该区间内**未再变化**。
  2. `4b1fd99` 是 R16 规格定稿点：此后只加脚本与报告，规格冻结；最终无 `-skip` 重放（`MUT_SHA=36b98e6`）与判据 2/9 取证均在此基线之后执行。
- 机器检查（原样）：

```text
$ AFTER_BASE=4b1fd99 AFTER=d6f7cd7 bash /tmp/p2-frozen.sh
FROZEN_OK
FROZEN_EXIT=0
```

- 待办：按 §9.8 要求把该基线写入 PR #246 **描述**（需用户授权；写入时如实注明补录时间）。
