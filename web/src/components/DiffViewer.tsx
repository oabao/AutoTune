import { useMemo } from 'react';
import { compareLines, pairLines, patchLines, type DiffLine } from './lineDiff';

interface Snapshots {
  before: string | null;
  after: string | null;
  mode: 'unified' | 'split';
  changedLines: readonly number[];
  onSelectLine?: (line: number) => void;
}

export type DiffViewerProps = { language: string; loading: boolean; unavailable?: string } & (
  | (Snapshots & { patch?: never })
  | { patch: string; mode: 'unified'; before?: never; after?: never; changedLines?: never; onSelectLine?: never }
);

function LineText({ line }: { line: DiffLine }) {
  const ending = /(\r\n|\r|\n)$/.exec(line.text)?.[0] ?? '';
  const text = line.text.slice(0, line.text.length - ending.length);
  const marker = ending === '' ? '无末尾换行' : ending === '\r\n' ? 'CRLF' : ending === '\r' ? 'CR' : '';
  const sign = line.kind === 'add' ? '+' : line.kind === 'delete' ? '-' : '';
  return <span className={'fe0-line fe0-' + line.kind}>
    <span className="fe0-sign" role={sign ? 'img' : undefined}
      aria-label={sign ? (sign === '+' ? '新增' : '删除') : undefined}>{sign}</span>
    <code>{text}</code>{marker && <small className="fe0-ending">{marker}</small>}
  </span>;
}

interface LineNumberProps {
  number?: number;
  side: '原' | '新';
  marked?: boolean;
  onSelect?: (line: number) => void;
}

function LineNumber({ number, side, marked, onSelect }: LineNumberProps) {
  if (number === undefined) return null;
  const label = side + '第 ' + number + ' 行' + (marked ? '（已标注）' : '');
  const content = marked ? <mark className="fe0-line-mark" title="已标注">{number}</mark> : number;
  return onSelect
    ? <button type="button" className="fe0-link" aria-label={label} onClick={() => onSelect(number)}>{content}</button>
    : <>{content}</>;
}

function SnapshotTable({ before, after, mode, changedLines, onSelectLine }: Snapshots) {
  const comparison = useMemo(() => compareLines(before, after), [before, after]);
  const marked = useMemo(() => new Set(changedLines), [changedLines]);
  const pairs = useMemo(() => mode === 'split' && comparison.state === 'ready' ? pairLines(comparison.lines) : [], [comparison, mode]);
  if (comparison.state !== 'ready') return <>
    <p className="fe0-message" role="status">{comparison.message}</p>
    {comparison.state === 'unknown' && before != null && after != null && (
      <details><summary>查看两版原文</summary>
        <h4>原版本</h4><pre className="fe0-patch mono">{before}</pre>
        <h4>新版本</h4><pre className="fe0-patch mono">{after}</pre>
      </details>
    )}
  </>;

  function lineNumber(line: DiffLine | undefined, side: '原' | '新') {
    const n = side === '原' ? line?.before : line?.after;
    return <LineNumber number={n} side={side} onSelect={onSelectLine}
      marked={side === '新' && line?.kind === 'add' && n !== undefined && marked.has(n)} />;
  }
  return (
    <table className="fe0-diff-table mono">
      {mode === 'split' ? <>
        <thead><tr><th scope="col">原行</th><th scope="col">原版本</th><th scope="col">新行</th><th scope="col">新版本</th></tr></thead>
        <tbody>{pairs.map(({ left, right }, i) => (
          <tr key={i}>
            <td>{lineNumber(left, '原')}</td><td>{left && <LineText line={left} />}</td>
            <td>{lineNumber(right, '新')}</td><td>{right && <LineText line={right} />}</td>
          </tr>
        ))}</tbody>
      </> : <>
        <thead><tr><th scope="col">原行</th><th scope="col">新行</th><th scope="col">差异</th></tr></thead>
        <tbody>{comparison.lines.map((line, i) => (
          <tr key={i}><td>{lineNumber(line, '原')}</td><td>{lineNumber(line, '新')}</td><td><LineText line={line} /></td></tr>
        ))}</tbody>
      </>}
    </table>
  );
}

export default function DiffViewer(props: DiffViewerProps) {
  const busy = props.unavailable === undefined && props.loading;
  let body;
  if (props.unavailable !== undefined || busy) {
    body = <>
      <p className="fe0-message" role="status">{busy ? 'Diff 加载中…' : props.unavailable || 'Diff 未提供'}</p>
      {busy && <div className="fe0-diff-placeholder" aria-hidden="true" />}
    </>;
  } else if (props.patch !== undefined) {
    body = props.patch.trim() === '' ? <p className="fe0-message" role="status">暂无 Diff</p> : (
      <pre className="fe0-patch mono"><code>{patchLines(props.patch).map(({ kind, text }, i) => (
        <span key={i} className={'fe0-' + kind}>{text}</span>
      ))}</code></pre>
    );
  } else {
    body = <SnapshotTable {...props} />;
  }
  return <div className="fe0-diff" role="region" tabIndex={0}
    aria-label={'行级差异 · ' + props.language} aria-busy={busy}>{body}</div>;
}
