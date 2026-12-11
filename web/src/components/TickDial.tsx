import { chartColors } from '../theme';
import { centerFontSize, centerTextLength, filledTicks, meterArc, readMeter, type DialStatus } from './meter';

export interface TickDialProps {
  value: number | null;
  min: number;
  max: number;
  unit: string;
  ticks: number;
  status: DialStatus;
  label: string;
}

export default function TickDial({ value, min, max, unit, ticks, status, label }: TickDialProps) {
  const validTicks = Number.isSafeInteger(ticks) && ticks > 0;
  const displayStatus = validTicks || status === 'loading' || status === 'empty' ? status : 'unknown';
  const reading = readMeter(value, min, max, displayStatus);
  const known = reading.state === 'ready';
  // 在精确有理数上取整，避免 value-min / 中间边界计算先舍入造成越界或缺一格。
  const filled = known ? filledTicks(reading.value, min, max, ticks) : 0;
  const center = known ? String(reading.value) : '—';
  const centerLength = centerTextLength(center);
  const description = known ? center + ' ' + unit + ' · ' + reading.description : reading.description;
  return (
    <svg className="fe0-meter" viewBox="0 0 160 160" width="160" height="160"
      role={known ? 'meter' : 'img'} aria-label={known ? label : label + ' · ' + reading.description}
      aria-busy={reading.state === 'loading'} aria-valuetext={known ? description : undefined}
      aria-valuemin={known ? min : undefined} aria-valuemax={known ? max : undefined}
      aria-valuenow={known ? reading.value : undefined}>
      {validTicks && <path d={meterArc(1)} fill="none" stroke="#2c3e63" strokeWidth="9" pathLength={ticks} strokeDasharray=".72 .28" />}
      {filled > 0 && <path className="fe0-ticks-filled" d={meterArc(filled / ticks)} fill="none"
        stroke={chartColors.cyan} strokeWidth="9" pathLength={filled} strokeDasharray=".72 .28" />}
      <g textAnchor="middle">
        <text className="mono fe0-center" x="80" y="81" style={{ fontSize: centerFontSize(center) }}
          textLength={centerLength} lengthAdjust={centerLength === undefined ? undefined : 'spacingAndGlyphs'}
          fill="#e6edf7">{center}</text>
        <text className="fe0-caption" x="80" y="100" fill={chartColors.axis}>{label}{known && unit ? ' · ' + unit : ''}</text>
        <text x="80" y="117" fontSize="11" fill={chartColors.axis}>{reading.description}</text>
      </g>
    </svg>
  );
}
