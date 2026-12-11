import { useId } from 'react';
import { usePrefersReducedMotion } from '../hooks/usePrefersReducedMotion';
import { chartColors } from '../theme';
import { centerFontSize, centerTextLength, meterArc, percentText, readMeter, type RingStatus } from './meter';

export type RingTone = 'cyan' | 'blue' | 'green' | 'orange' | 'red' | 'purple' | 'teal';
export interface GlowRingProps {
  value: number | null;
  label: string;
  tone: RingTone;
  status: RingStatus;
  max?: number;
  size?: number;
  showPercent?: boolean;
  /** 本次确有推进；运行态本身不足以开启流光。 */
  active?: boolean;
  animate?: boolean;
}

export default function GlowRing({
  value, label, tone, status, max = 1, size = 160, showPercent = true, active = false, animate = true,
}: GlowRingProps) {
  const id = useId();
  const reduced = usePrefersReducedMotion();
  const reading = readMeter(value, 0, max, status);
  const known = reading.state === 'ready';
  // 极小正值除以 max 会下溢为 0；按夹紧后的原值区分真零与「低于 1%」的正读数。
  const center = known
    ? (showPercent
      ? (reading.ratio === 0 && reading.value > 0 ? '<1%' : percentText(reading.ratio))
      : String(reading.value))
    : '—';
  const readingColor = known ? chartColors[tone === 'blue' ? 'primary' : tone] : chartColors.gray;
  const color = status === 'failed' ? chartColors.red : status === 'completed' && known ? chartColors.green : readingColor;
  const arc = known && reading.ratio > 0 ? meterArc(reading.ratio) : undefined;
  const flowing = animate && !reduced && active && status === 'running' && known && reading.ratio > 0 && reading.ratio < 1;
  const pulse = animate && !reduced && reading.state === 'empty' && status !== 'failed';
  const sizePx = Number.isFinite(size) && size > 0 ? size : 160;
  const centerFont = centerFontSize(center);
  const centerLength = centerTextLength(center);
  const centerAdjust = centerLength === undefined ? undefined : 'spacingAndGlyphs' as const;
  const description = center + ' · ' + reading.description;

  return (
    <svg className="fe0-meter" viewBox="0 0 160 160" width={sizePx} height={sizePx}
      role={known ? 'meter' : 'img'} aria-label={known ? label : label + ' · ' + reading.description}
      aria-busy={reading.state === 'loading'} aria-valuetext={known ? description : undefined}
      aria-valuemin={known ? 0 : undefined} aria-valuemax={known ? max : undefined}
      aria-valuenow={known ? reading.value : undefined}>
      <defs>
        <filter id={id} x="-80%" y="-80%" width="260%" height="260%">
          <feGaussianBlur stdDeviation="3.2" result="blur" />
          <feMerge><feMergeNode in="blur" /><feMergeNode in="SourceGraphic" /></feMerge>
        </filter>
      </defs>
      <circle cx="80" cy="80" r="64" fill="none" stroke="#16203a" strokeWidth="8" />
      {reading.state === 'empty' && (
        <circle className={pulse ? 'fe0-pulse' : undefined} cx="80" cy="80" r="64" fill="none"
          stroke={color} strokeWidth="2" strokeDasharray="2 9" />
      )}
      {arc && <path className="fe0-arc" d={arc} fill="none" stroke={color} strokeWidth="6" filter={'url(#' + id + ')'} />}
      {flowing && <path className="fe0-flow" d={arc} fill="none" stroke={chartColors.cyan} strokeWidth="3" strokeDasharray="10 16" />}
      <g textAnchor="middle">
        {known && <text className="mono fe0-center" x="80" y="81" style={{ fontSize: centerFont }}
          textLength={centerLength} lengthAdjust={centerAdjust}
          fill={color} opacity=".55" filter={'url(#' + id + ')'}>{center}</text>}
        <text className="mono fe0-center" x="80" y="81" style={{ fontSize: centerFont }}
          textLength={centerLength} lengthAdjust={centerAdjust} fill="#e6edf7">{center}</text>
        <text className="fe0-caption" x="80" y="100" fill={chartColors.axis}>{label}</text>
        <text x="80" y="117" fontSize="11" fill={status === 'failed' ? chartColors.red : chartColors.axis}>{reading.description}</text>
      </g>
    </svg>
  );
}
