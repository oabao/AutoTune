export type RingStatus = 'idle' | 'running' | 'completed' | 'failed' | 'empty' | 'loading' | 'unknown';
export type DialStatus = Exclude<RingStatus, 'failed'>;

const statusText = {
  idle: '静态', running: '运行中', completed: '已完成', failed: '失败',
  empty: '未提供', loading: '加载中', unknown: '读数未知',
};

type Reading =
  | { state: 'ready'; value: number; ratio: number; description: string }
  | { state: 'empty' | 'loading' | 'unknown'; description: string };

export function readMeter(value: number | null, min: number, max: number, status: RingStatus): Reading {
  if (status === 'loading' || status === 'unknown' || status === 'empty') {
    return { state: status, description: statusText[status] };
  }
  if (value === null) {
    return { state: 'empty', description: status === 'failed' ? '失败 · 未提供' : '未提供' };
  }
  if (!Number.isFinite(value) || !Number.isFinite(min) || !Number.isFinite(max) || max <= min) {
    return { state: 'unknown', description: status === 'failed' ? '失败 · 读数未知' : '读数未知' };
  }
  const clamped = Math.max(min, Math.min(max, value));
  const span = max - min;
  // 端点有限且有序即量程合法；跨度过大时 max-min 会溢出，用折半后的端点计算比例。
  const ratio = Number.isFinite(span)
    ? (clamped - min) / span
    : (clamped / 2 - min / 2) / (max / 2 - min / 2);
  return { state: 'ready', value: clamped, ratio, description: statusText[status] };
}

/** viewBox 160×160，从 12 点顺时针绘制。整圆需要两段 SVG 弧。 */
export function meterArc(ratio: number): string {
  if (ratio === 1) return 'M80 16a64 64 0 1 1 0 128a64 64 0 1 1 0 -128';
  const angle = ratio * 2 * Math.PI;
  const x = 80 + 64 * Math.sin(angle);
  const y = 80 - 64 * Math.cos(angle);
  return 'M80 16A64 64 0 ' + (ratio > 0.5 ? 1 : 0) + ' 1 ' + x + ' ' + y;
}

/** 把有限 double 精确拆成 m × 2^e；刻度比较不允许让减法先舍入。 */
function dyadic(x: number): { mantissa: bigint; exponent: number } {
  const view = new DataView(new ArrayBuffer(8));
  view.setFloat64(0, x);
  const high = view.getUint32(0);
  const low = view.getUint32(4);
  const exponentBits = (high >>> 20) & 0x7ff;
  let mantissa = (BigInt(high & 0xfffff) << 32n) | BigInt(low);
  let exponent: number;
  if (exponentBits === 0) {
    exponent = -1074;
  } else {
    mantissa |= 1n << 52n;
    exponent = exponentBits - 1075;
  }
  return { mantissa: (high & 0x80000000) !== 0 ? -mantissa : mantissa, exponent };
}

/**
 * 已跨过的整刻度数：在精确有理数上取 floor((value-min)*ticks/(max-min))。
 * 先把浮点数拆成 dyadic 整数再相除，避免 value-min、中间边界除法先舍入
 * （如 0.9999999999999999 在 [-5,5]/10 格被算成 6 格；0.05 在 [0,0.1]/6 格被算成 2 格）。
 */
export function filledTicks(value: number, min: number, max: number, ticks: number): number {
  if (!Number.isFinite(value) || !Number.isFinite(min) || !Number.isFinite(max)
    || max <= min || !Number.isSafeInteger(ticks) || ticks <= 0) return 0;
  const v = dyadic(value);
  const lo = dyadic(min);
  const hi = dyadic(max);
  const exponent = Math.min(v.exponent, lo.exponent, hi.exponent);
  const scaledV = v.mantissa << BigInt(v.exponent - exponent);
  const scaledMin = lo.mantissa << BigInt(lo.exponent - exponent);
  const scaledMax = hi.mantissa << BigInt(hi.exponent - exponent);
  const filled = Number(((scaledV - scaledMin) * BigInt(ticks)) / (scaledMax - scaledMin));
  return filled < 0 ? 0 : filled > ticks ? ticks : filled;
}

/** 160 宽表盘中心按约 0.62em/字符 + 1px 字距估算；长读数缩小字号，避免超出可视区。 */
export function centerFontSize(text: string): number {
  const chars = Math.max(1, text.length);
  const usable = 144 - (chars - 1) * 1;
  return Math.max(6, Math.min(36, Math.floor(usable / (chars * 0.62))));
}

/** 超过 12 字符时用 textLength 把完整原文压到 144 宽的可视区内。 */
export function centerTextLength(text: string): number | undefined {
  return Math.max(1, text.length) > 12 ? 144 : undefined;
}

export function percentText(ratio: number): string {
  if (ratio > 0 && ratio < 0.01) return '<1%';
  if (ratio > 0.99 && ratio < 1) return '>99%';
  return Math.round(ratio * 100) + '%';
}
