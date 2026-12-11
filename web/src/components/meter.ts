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
  if (!Number.isFinite(value) || !Number.isFinite(min) || !Number.isFinite(max) || !Number.isFinite(max - min) || max <= min) {
    return { state: 'unknown', description: status === 'failed' ? '失败 · 读数未知' : '读数未知' };
  }
  const clamped = Math.max(min, Math.min(max, value));
  return { state: 'ready', value: clamped, ratio: (clamped - min) / (max - min), description: statusText[status] };
}

/** viewBox 160×160，从 12 点顺时针绘制。整圆需要两段 SVG 弧。 */
export function meterArc(ratio: number): string {
  if (ratio === 1) return 'M80 16a64 64 0 1 1 0 128a64 64 0 1 1 0 -128';
  const angle = ratio * 2 * Math.PI;
  const x = 80 + 64 * Math.sin(angle);
  const y = 80 - 64 * Math.cos(angle);
  return 'M80 16A64 64 0 ' + (ratio > 0.5 ? 1 : 0) + ' 1 ' + x + ' ' + y;
}

export function percentText(ratio: number): string {
  if (ratio > 0 && ratio < 0.01) return '<1%';
  if (ratio > 0.99 && ratio < 1) return '>99%';
  return Math.round(ratio * 100) + '%';
}
