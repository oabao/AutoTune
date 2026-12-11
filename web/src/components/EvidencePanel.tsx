import GlassPanel from './GlassPanel';

export interface EvidenceItem {
  id: string;
  kind: 'metric' | 'log' | 'diff' | 'assertion';
  summary?: string | null;
  location?: string | null;
  command?: string | null;
  output?: string | null;
  hash?: string | null;
  modelExplanation?: string | null;
  confidence?: number | null;
  humanConfirmed?: boolean | null;
  href?: string | null;
}

export interface EvidencePanelProps {
  title: string;
  evidence: readonly EvidenceItem[] | null;
  loading: boolean;
  hasMore: boolean;
  onOpen?: (id: string) => void;
  unavailable?: string;
}

/** 只有 null/undefined 算缺失；空串与纯空白是已记录的原始值，必须原样保留。 */
function field(value: string | null | undefined): string {
  return value == null ? '—' : value;
}

/** 来源可以是站内路径、锚点或完整的 HTTP(S) 地址。 */
function sourceLink(value: string | null | undefined): string | undefined {
  const href = value?.trim();
  if (!href || /[\u0000-\u001f\u007f\\]/.test(href) || href.startsWith('//')) return undefined;
  if (!/^[a-z][a-z\d+.-]*:/i.test(href)) return href;
  try {
    const url = new URL(href);
    if (url.protocol === 'http:' || url.protocol === 'https:') return url.href;
  } catch {
    // 不可解析的来源不提供导航。
  }
  return undefined;
}

function EvidenceRecord({ item, onOpen }: { item: EvidenceItem; onOpen?: (id: string) => void }) {
  const confidence = item.confidence;
  const confidenceText = typeof confidence === 'number' && Number.isFinite(confidence) && confidence >= 0 && confidence <= 1
    ? String(confidence) : '—';
  const confirmed = item.humanConfirmed;
  const fields = [
    ['结论', field(item.summary)], ['位置', field(item.location)], ['命令', field(item.command)],
    ['输出', field(item.output)], ['Hash', field(item.hash)], ['模型说明', field(item.modelExplanation)],
    ['置信度（0–1）', confidenceText], ['人工确认', typeof confirmed === 'boolean' ? (confirmed ? '已确认' : '未确认') : '—'],
  ];
  const href = sourceLink(item.href);
  return (
    <li>
      <div className="fe0-record-head">
        <span className="mono">{field(item.kind)} · {field(item.id)}</span>
        {href && <a href={href} aria-label={'查看来源 ' + item.id}>查看来源</a>}
        {onOpen && item.id && <button className="fe0-link" type="button" aria-label={'打开条目 ' + item.id}
          onClick={() => onOpen(item.id)}>打开条目</button>}
      </div>
      <dl className="fe0-fields">
        {fields.map(([name, text]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd className={['位置', '命令', '输出', 'Hash'].includes(name) ? 'mono' : undefined}>{text}</dd>
          </div>
        ))}
      </dl>
    </li>
  );
}

export default function EvidencePanel({ title, evidence, loading, hasMore, onOpen, unavailable }: EvidencePanelProps) {
  const busy = unavailable === undefined && loading;
  let body;
  if (unavailable !== undefined) body = <p role="status">{unavailable || '证据未提供'}</p>;
  else if (busy) body = <p role="status">证据加载中…</p>;
  else if (evidence == null) body = <p role="status">证据未提供</p>;
  else body = <>
    {evidence.length === 0 ? <p role="status">暂无证据</p> : (
      <ul className="fe0-evidence-list">
        {evidence.map((item) => <EvidenceRecord key={item.id} item={item} onOpen={onOpen} />)}
      </ul>
    )}
    {hasMore && <p className="fe0-subtitle">还有更多证据</p>}
  </>;
  return <GlassPanel title={title}><div className="fe0-evidence" aria-busy={busy}>{body}</div></GlassPanel>;
}
