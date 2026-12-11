# P2 `AFTER_BASE` 定锚记录（§9.8）

- 记录时间：2026-12-11（最终重放开始前）
- 指定人：验收方（主理人）
- `AFTER_BASE = 4b1fd99`（规格定稿提交：R16 的 §9.1 / §7.3 D-C / 常量 / T4/T18 测试 / T1 `wantCode`）
- `AFTER` = 本记录与最终验收报告所在的提交（该提交的完整 SHA 由 `frozen-receipt.log` 的同次命令+输出绑定；首版报告时点为 `d6f7cd7`，经三轮收窄后为本提交）
- 依据：
  1. §9.8 要求「`AFTER_BASE` 必须是 PR0 落地后的那个提交 sha」且「基线不许选晚了」——`4b1fd99..AFTER` 区间内**确有** `scripts/mut` 提交（`36b98e6` 加 `M-BC…M-BJ` 8 条），且 `p2-design.md` 在该区间内**未再变化**。
  2. `4b1fd99` 是 R16 规格定稿点：此后只加脚本与报告，规格冻结；最终无 `-skip` 重放（`MUT_SHA=36b98e6`）与判据 2/9 取证均在此基线之后执行。
- 机器检查（`frozen-receipt.log`，同次命令+输出；在本记录提交之后生成并绑定该提交）：

```text
AFTER_BASE=4b1fd99 AFTER=<本提交> bash /tmp/p2-frozen.sh
FROZEN_OK
FROZEN_EXIT=0
```

- 待办：按 §9.8 要求把该基线写入 PR #246 **描述**（需用户授权；写入时如实注明补录时间，不追认为开工时已写入）。
