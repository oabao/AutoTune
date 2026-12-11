import { Children, Fragment, isValidElement, useId, type CSSProperties, type ReactNode } from 'react';
import { chartColors } from '../theme';
import { usePrefersReducedMotion } from '../hooks/usePrefersReducedMotion';

const PANEL_STYLE: CSSProperties = {
  background: 'rgba(13, 20, 34, 0.72)',
  border: '1px solid ' + chartColors.splitLine,
  borderRadius: 12,
  padding: '12px 14px',
  backdropFilter: 'blur(6px)',
};

export interface GlassPanelProps {
  title?: string;
  subtitle?: string;
  tone?: 'default' | 'cyan' | 'blue' | 'orange' | 'red';
  actions?: ReactNode;
  children: ReactNode;
  loading?: boolean;
  emptyText?: string;
  unavailable?: string;
}

function hasContent(children: ReactNode): boolean {
  return Children.toArray(children).some((child) => {
    if (isValidElement<{ children?: ReactNode }>(child) && child.type === Fragment) {
      return hasContent(child.props.children);
    }
    return typeof child !== 'string' || child.trim().length > 0;
  });
}

export default function GlassPanel({
  title, subtitle, tone = 'default', actions, children, loading = false, emptyText = '未提供', unavailable,
}: GlassPanelProps) {
  const titleId = useId();
  const reduced = usePrefersReducedMotion();
  const busy = unavailable === undefined && loading;
  const titleColor = tone === 'default' ? chartColors.axis : chartColors[tone === 'blue' ? 'primary' : tone];
  let body = children;
  if (unavailable !== undefined) {
    body = <p className="fe0-message" role="status">{unavailable || '未提供'}</p>;
  } else if (busy) {
    body = <div className="fe0-loading" role="status">
      {!reduced && <span aria-hidden="true" className="fe0-scan" />}
      <span>加载中…</span>
    </div>;
  } else if (!hasContent(children)) {
    body = <p className="fe0-message" role="status">{emptyText || '未提供'}</p>;
  }
  return (
    <section className="fe0-panel" style={PANEL_STYLE} role={title ? 'region' : 'group'}
      aria-labelledby={title ? titleId : undefined} aria-busy={busy}>
      {(title || subtitle || actions != null) && (
        <header className="fe0-panel-head">
          <div>
            {title && <h3 id={titleId} className="fe0-panel-title" style={{ color: titleColor }}>{title}</h3>}
            {subtitle && <p className="fe0-subtitle">{subtitle}</p>}
          </div>
          {actions}
        </header>
      )}
      {body}
    </section>
  );
}
