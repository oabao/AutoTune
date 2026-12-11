import { useState } from 'react';
import DiffViewer from '../../components/DiffViewer';
import EvidencePanel from '../../components/EvidencePanel';
import GlassPanel from '../../components/GlassPanel';
import GlowRing from '../../components/GlowRing';
import TickDial from '../../components/TickDial';
import { previewEvidence } from './previewEvidence';

const scenarios = { active: '有效输入 / active', loading: '加载中', empty: '已知为空', unknown: '来源未知' } as const;
type Scenario = keyof typeof scenarios;

/** 陈列页的 EvidencePanel 接线段：供页面与渲染用例共用同一段 JSX。 */
export function ShowcaseEvidence({ scenario, after, loading, unavailable }: {
  scenario: Scenario;
  after: string;
  loading: boolean;
  unavailable?: string;
}) {
  return <EvidencePanel title="EvidencePanel" loading={loading} hasMore={false} unavailable={unavailable}
    evidence={previewEvidence(scenario, after)} />;
}

export default function ComponentsPage({ initialScenario = 'active', initialAfter }: {
  initialScenario?: Scenario;
  initialAfter?: string;
} = {}) {
  const [scenario, setScenario] = useState<Scenario>(initialScenario);
  const [value, setValue] = useState(4);
  const [before, setBefore] = useState('GlowRing\nGlassPanel\n');
  const [after, setAfter] = useState(initialAfter ?? 'GlowRing\nTickDial\nGlassPanel\n');
  const [mode, setMode] = useState<'split' | 'unified'>('split');
  const [active, setActive] = useState(true);
  const reading = scenario === 'active' ? value : null;
  const status = scenario === 'active' ? 'running' : scenario;
  const loading = scenario === 'loading';
  const unavailable = scenario === 'unknown' ? '预览输入未提供' : undefined;

  return (
    <div className="page fe0-showcase">
      <h1 className="page-title">组件陈列，不是业务数据</h1>
      <p className="page-subtitle">调节本页输入，查看组件如何显示读数、原文和缺失值。</p>
      <div className="fe0-controls">
        <fieldset>
          <legend>预览状态</legend>
          {(Object.keys(scenarios) as Scenario[]).map((key) => <label key={key}>
            <input type="radio" name="scenario" checked={scenario === key} onChange={() => setScenario(key)} />
            {scenarios[key]}
          </label>)}
        </fieldset>
        <div className="fe0-input-row">
          <label htmlFor="preview-value">读数 <span className="mono">{value} / 10</span>
            <input id="preview-value" type="range" min={0} max={10} value={value} disabled={scenario !== 'active'}
              onChange={(event) => setValue(event.currentTarget.valueAsNumber)} />
          </label>
          <label><input type="checkbox" checked={active} disabled={scenario !== 'active'}
            onChange={(event) => setActive(event.currentTarget.checked)} />推进信号 (active)</label>
          <label>Diff 布局 <select value={mode} onChange={(event) => setMode(event.currentTarget.value === 'split' ? 'split' : 'unified')}>
            <option value="split">双栏</option><option value="unified">统一</option>
          </select></label>
        </div>
        <div className="fe0-inputs">
          <label>原版文本<textarea className="mono" value={before} onChange={(event) => setBefore(event.currentTarget.value)} /></label>
          <label>新版文本<textarea id="preview-after" className="mono" value={after} onChange={(event) => setAfter(event.currentTarget.value)} /></label>
        </div>
      </div>
      <div className="fe0-preview-grid">
        <GlassPanel title="GlowRing">
          <GlowRing label="预览读数" value={reading} max={10} tone="blue" status={status} active={active && scenario === 'active'} />
          {scenario === 'active' && <GlowRing label="原值读数" value={1 + Number.EPSILON} max={1 + Number.EPSILON}
            showPercent={false} tone="cyan" status="idle" />}
        </GlassPanel>
        <GlassPanel title="TickDial">
          <TickDial label="刻度读数" unit="格" ticks={10} min={0} max={10} value={reading} status={status} />
          {scenario === 'active' && <>
            <TickDial label="长读数" unit="格" ticks={2} min={1} max={1 + Number.EPSILON}
              value={1 + Number.EPSILON} status="idle" />
            <TickDial label="极值读数" unit="" ticks={2} min={-Number.MAX_VALUE} max={0}
              value={-Number.MAX_VALUE} status="idle" />
          </>}
        </GlassPanel>
        <GlassPanel title="GlassPanel" loading={loading} unavailable={unavailable} emptyText="未提供正文">
          {scenario === 'active' && <output className="mono">当前读数 {value} / 10</output>}
        </GlassPanel>
      </div>
      <ShowcaseEvidence scenario={scenario} after={after} loading={loading} unavailable={unavailable} />
      <GlassPanel title="DiffViewer">
        <DiffViewer language="text" mode={mode} changedLines={[]} loading={loading} unavailable={unavailable}
          before={scenario === 'active' ? before : null} after={scenario === 'active' ? after : null} />
      </GlassPanel>
    </div>
  );
}
