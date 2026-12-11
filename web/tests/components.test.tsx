import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { renderToStaticMarkup as render } from 'react-dom/server';
import GlowRing, { type GlowRingProps } from '../src/components/GlowRing';
import TickDial, { type TickDialProps } from '../src/components/TickDial';
import EvidencePanel, { type EvidenceItem } from '../src/components/EvidencePanel';
import GlassPanel from '../src/components/GlassPanel';
import DiffViewer from '../src/components/DiffViewer';
import { compareLines, pairLines } from '../src/components/lineDiff';
import { centerFontSize, centerTextLength, filledTicks, readMeter } from '../src/components/meter';
import { previewEvidence } from '../src/pages/governance/previewEvidence';
import { adoptionEvidence } from '../src/pages/optimization/adoptionEvidence';
import FinalPlanSummary, { candidateTitle } from '../src/pages/optimization/FinalPlanSummary';
import FinalPlanCard from '../src/pages/optimization/FinalPlanCard';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { OptimizationTask } from '../src/api/types';
import ComponentsPage, { ShowcaseEvidence } from '../src/pages/governance/ComponentsPage';
import { WorkerCapacity } from '../src/pages/resources/WorkerPoolsPage';

const ringProps: GlowRingProps = { label: '回放', value: 4, max: 10, tone: 'blue', status: 'running' };
const dialProps: TickDialProps = { label: '容量', value: 0, min: -5, max: 5, unit: '项', ticks: 10, status: 'idle' };
const snapshots = { before: 'A\nB\n', after: 'A\nC\n', language: 'text', changedLines: [], loading: false, mode: 'split' } as const;
const entry: EvidenceItem = { id: 'entry-1', kind: 'log', summary: '原始记录' };

test('GlowRing 下界夹紧：负值显示最小读数，零值不流动', () => {
  const zero = render(<GlowRing {...ringProps} value={-3} active />);
  assert.match(zero, /aria-valuenow="0"/);
  assert.match(zero, />0%</);
  assert.doesNotMatch(zero, /fe0-(arc|flow|pulse)"/);
});

test('GlowRing 上界夹紧：超出最大值显示最大读数，满环不流动', () => {
  const full = render(<GlowRing {...ringProps} value={17} active />);
  assert.match(full, /aria-valuenow="10"/);
  assert.match(full, />100%</);
  assert.doesNotMatch(full, /fe0-flow/);
});

test('GlowRing 非百分比模式显示原读数，未到达最大值不显示 100%', () => {
  assert.match(render(<GlowRing {...ringProps} showPercent={false} />), />4</);
  assert.doesNotMatch(render(<GlowRing {...ringProps} value={9.999} />), />100%</);
  const tiny = render(<GlowRing {...ringProps} max={2} value={Number.MIN_VALUE} />);
  assert.match(tiny, /&lt;1%/);
  assert.match(tiny, /aria-valuenow="5e-324"/);
  assert.match(render(<GlowRing {...ringProps} max={2} value={0} />), />0%</);
});

test('GlowRing 只有真实运行段且显式 active 时才流动', () => {
  assert.match(render(<GlowRing {...ringProps} active />), /class="fe0-flow"/);
  assert.doesNotMatch(render(<GlowRing {...ringProps} />), /fe0-flow/);
  for (const props of [
    { active: false }, { active: true, animate: false },
    { active: true, status: 'idle' }, { active: true, status: 'completed' }, { active: true, status: 'failed' },
  ] as const) {
    assert.doesNotMatch(render(<GlowRing {...ringProps} {...props} />), /fe0-flow/);
  }
  assert.match(render(<GlowRing {...ringProps} status="failed" />), /失败/);
});

test('GlowRing 加载、空、未知与非法量程均无进度；仅空环呼吸', () => {
  for (const props of [
    { status: 'loading' }, { status: 'empty' }, { status: 'unknown' }, { value: null },
    { value: NaN }, { value: Infinity }, { max: 0 }, { max: -1 }, { max: Infinity },
  ] as const) {
    const html = render(<GlowRing {...ringProps} {...props} active />);
    assert.doesNotMatch(html, /aria-valuenow|class="fe0-flow"|>0%</);
    assert.match(html, />—</);
  }
  assert.match(render(<GlowRing {...ringProps} status="loading" />), /加载中/);
  assert.match(render(<GlowRing {...ringProps} value={NaN} />), /读数未知/);
  assert.match(render(<GlowRing {...ringProps} status="empty" active />), /fe0-pulse/);
  assert.doesNotMatch(render(<GlowRing {...ringProps} status="empty" animate={false} />), /fe0-pulse/);
  const two = render(<><GlowRing {...ringProps} /><GlowRing {...ringProps} /></>);
  const filters = [...two.matchAll(/<filter id="([^"]+)"/g)].map((m) => m[1]);
  assert.equal(new Set(filters).size, 2);
  for (const id of filters) assert.ok(two.includes('url(#' + id + ')'));
  assert.match(two, /x="-80%" y="-80%" width="260%" height="260%"/);
  assert.match(two, /stdDeviation="3.2"/);
});

test('TickDial 下界夹紧：低于最小值不点亮并显示最小值', () => {
  const html = render(<TickDial {...dialProps} value={-9} status="running" />);
  assert.ok(html.includes('aria-valuenow="-5"'));
  assert.equal(html.match(/<path class="fe0-ticks-filled"[^>]*>/)?.[0], undefined);
});

test('TickDial 上界夹紧：高于最大值点亮满格并显示最大值', () => {
  const html = render(<TickDial {...dialProps} value={9} status="running" />);
  assert.ok(html.includes('aria-valuenow="5"'));
  const litPath = html.match(/<path class="fe0-ticks-filled"[^>]*>/)?.[0];
  assert.ok(litPath?.includes('pathLength="10"'));
  assert.ok(litPath.includes('stroke-dasharray=".72 .28"'));
});

test('filledTicks 在精确有理数上取整，端点与中间边界均无舍入偏移', () => {
  assert.equal(filledTicks(0.9999999999999999, -5, 5, 10), 5);
  assert.equal(filledTicks(1, -5, 5, 10), 6);
  assert.equal(filledTicks(0.05, 0, 0.1, 6), 3);
  assert.equal(filledTicks(0.1, 0, 0.1, 6), 6);
  assert.equal(filledTicks(58, 0, 100, 100), 58);
  assert.equal(filledTicks(1, 1, 1 + Number.EPSILON, 2), 0);
  assert.equal(filledTicks(1 + Number.EPSILON, 1, 1 + Number.EPSILON, 2), 2);
  assert.equal(filledTicks(-1, 0, 1, 4), 0);
  assert.equal(filledTicks(2, 0, 1, 4), 4);
  assert.equal(filledTicks(0, -1e308, 1e308, 6), 3);
  assert.equal(filledTicks(1e308, -1e308, 1e308, 6), 6);
});

test('readMeter 在跨度溢出时仍给出下界/中点/上界比例 0/0.5/1', () => {
  for (const [value, expected] of [[-1e308, 0], [0, 0.5], [1e308, 1]] as const) {
    const reading = readMeter(value, -1e308, 1e308, 'idle');
    if (reading.state !== 'ready') assert.fail(reading.state);
    assert.equal(reading.ratio, expected);
  }
});

test('TickDial 按原单位绝对边界点亮整段，浮点比值不越界', () => {
  for (const [value, filled, clamped] of [[-4.1, 0, -4.1], [-4, 1, -4], [0, 5, 0], [4.99, 9, 4.99], [1, 6, 1], [0.9999999999999999, 5, 0.9999999999999999]]) {
    const html = render(<TickDial {...dialProps} value={value} status="running" />);
    assert.ok(html.includes('aria-valuenow="' + clamped + '"'));
    const litPath = html.match(/<path class="fe0-ticks-filled"[^>]*>/)?.[0];
    if (filled > 0) {
      assert.ok(litPath?.includes('pathLength="' + filled + '"'));
      assert.ok(litPath.includes('stroke-dasharray=".72 .28"'));
    } else assert.equal(litPath, undefined);
    assert.doesNotMatch(html, /fe0-(flow|pulse)|<animate/);
  }
  assert.match(render(<TickDial {...dialProps} ticks={1} value={5} />), /class="fe0-ticks-filled"[^>]*pathLength="1"/);
  assert.match(render(<TickDial {...dialProps} min={0} max={100} ticks={100} value={58} />), /class="fe0-ticks-filled"[^>]*pathLength="58"/);
  const decimal = { ...dialProps, min: 0, max: 0.1, ticks: 6 };
  assert.match(render(<TickDial {...decimal} value={0.05} />), /class="fe0-ticks-filled"[^>]*pathLength="3"/);
  assert.match(render(<TickDial {...decimal} value={0.1} />), /class="fe0-ticks-filled"[^>]*pathLength="6"/);
  const narrow = { ...dialProps, min: 1, max: 1 + Number.EPSILON, ticks: 2 };
  assert.equal(render(<TickDial {...narrow} value={1} />).match(/<path class="fe0-ticks-filled"[^>]*>/)?.[0], undefined);
  assert.match(render(<TickDial {...narrow} value={1 + Number.EPSILON} />), /class="fe0-ticks-filled"[^>]*pathLength="2"/);
  const wide = { ...dialProps, min: -1e308, max: 1e308, ticks: 6 };
  assert.match(render(<TickDial {...wide} value={0} />), /class="fe0-ticks-filled"[^>]*pathLength="3"/);
  assert.match(render(<TickDial {...wide} value={1e308} />), /class="fe0-ticks-filled"[^>]*pathLength="6"/);
});

test('TickDial 长读数按长度缩小中心字号，完整原值仍在可视区内', () => {
  const long = render(<TickDial {...dialProps} min={1} max={1 + Number.EPSILON} ticks={2} value={1 + Number.EPSILON} />);
  assert.match(long, />1\.0000000000000002</);
  assert.match(long, /style="font-size:11px"/);
  assert.match(long, /textLength="144"/);
  assert.equal(centerFontSize('1.0000000000000002'), 11);
  assert.equal(centerFontSize('4'), 36);
  const extreme = String(-Number.MAX_VALUE);
  assert.equal(centerFontSize(extreme), 8);
  assert.equal(centerTextLength(extreme), 144);
});

test('TickDial 四态按输入分流，缺数或非法刻度没有亮段', () => {
  for (const [props, label] of [
    [{ status: 'loading' }, '加载中'], [{ status: 'empty' }, '未提供'],
    [{ status: 'unknown' }, '读数未知'], [{ value: null }, '未提供'], [{ value: NaN }, '读数未知'],
    [{ ticks: 0 }, '读数未知'], [{ ticks: -2 }, '读数未知'], [{ ticks: 2.5 }, '读数未知'],
    [{ ticks: Infinity }, '读数未知'], [{ min: 5 }, '读数未知'], [{ min: 6 }, '读数未知'],
  ] as const) {
    const html = render(<TickDial {...dialProps} {...props} />);
    assert.ok(html.includes(label));
    assert.doesNotMatch(html, /aria-valuenow|fe0-ticks-filled/);
  }
});

test('Worker 资源栏用该行总核数和可用核数作刻度，缺数与零可区分', () => {
  const resources = { cpu_total: 6, cpu_available: 2, memory_available_mb: 512, memory_total_mb: 2048 };
  const html = render(<WorkerCapacity resources={resources} />);
  assert.match(html, /aria-valuemax="6"/);
  assert.match(html, /aria-valuenow="2"/);
  assert.match(html, /class="fe0-ticks-filled"[^>]*pathLength="2"/);
  assert.match(html, /512\/2048 MB/);
  const zero = render(<WorkerCapacity resources={{ ...resources, cpu_available: 0 }} />);
  assert.match(zero, /aria-valuenow="0"/);
  for (const missing of [undefined, { cpu_total: 6 }, { cpu_available: 2 }, { cpu_total: 6, cpu_available: 7 }]) {
    const unknown = render(<WorkerCapacity resources={missing} />);
    assert.doesNotMatch(unknown, /aria-valuenow|fe0-ticks-filled/);
  }
});

test('EvidencePanel 保留原字段、转义原文、区分缺值与 0/false', () => {
  const html = render(<EvidencePanel title="依据" loading={false} hasMore evidence={[{
    ...entry, output: '<raw>\n  原样', confidence: 0, humanConfirmed: false,
    location: 'src/a', hash: 'hash-from-record', command: 'read  file', modelExplanation: '模型原文',
    href: '/artifacts/entry-1',
  }]} onOpen={() => {}} />);
  for (const fact of ['entry-1', '原始记录', '&lt;raw&gt;\n  原样', 'src/a', 'hash-from-record', 'read  file', '模型原文', '>0</dd>', '未确认', '更多', 'href="/artifacts/entry-1"', '<button']) {
    assert.ok(html.includes(fact), fact);
  }
  const partial = render(<EvidencePanel title="依据" loading={false} hasMore={false}
    evidence={[{ ...entry, confidence: NaN, href: 'javascript:void(0)' }]} />);
  assert.equal((partial.match(/>—</g) ?? []).length, 7);
  assert.doesNotMatch(partial, /href=|<button|未确认|0%/);
  const confirmed = render(<EvidencePanel title="依据" loading={false} hasMore={false} evidence={[{
    ...entry, confidence: 0.9999999, humanConfirmed: true, output: '  \n', hash: ' ',
  }]} />);
  assert.match(confirmed, />已确认</);
  assert.match(confirmed, />0\.9999999</);
  assert.match(confirmed, />  \n<\/dd>/);
});

test('EvidencePanel 只有 null/undefined 算缺失，空串与纯空白原文保留', () => {
  const html = render(<EvidencePanel title="依据" loading={false} hasMore={false} evidence={[{
    ...entry, summary: '   ', command: '   ', output: '', location: null,
  }]} />);
  assert.match(html, /<dd class="mono">   <\/dd>/);
  assert.match(html, /<dd class="mono"><\/dd>/);
  assert.match(html, /<dd>   <\/dd>/);
  assert.equal((html.match(/>—</g) ?? []).length, 5);
});

test('EvidencePanel 区分未返回、已返回空数组、加载和故障，不遗留缓存条目', () => {
  for (const [evidence, loading, unavailable, message] of [
    [[], false, undefined, '暂无证据'], [null, false, undefined, '证据未提供'],
    [[entry], true, undefined, '加载中'], [[entry], true, '读取被拒绝', '读取被拒绝'],
  ] as const) {
    const html = render(<EvidencePanel title="依据" evidence={evidence} loading={loading} hasMore={false} unavailable={unavailable} />);
    assert.ok(html.includes(message));
    assert.doesNotMatch(html, /<dl|原始记录/);
  }
});

test('陈列页空串原文保留证据记录，已知为空与来源未知仍区分', () => {
  const kept = previewEvidence('active', '');
  assert.equal(kept?.length, 1);
  assert.equal(kept?.[0].output, '');
  assert.equal(previewEvidence('active', 'x')?.[0].output, 'x');
  assert.deepEqual(previewEvidence('empty', ''), []);
  assert.equal(previewEvidence('unknown', ''), null);
});

test('采纳依据空串保留条目，缺值才显示提示并传 null', () => {
  const kept = adoptionEvidence('cand-1', '');
  assert.equal(kept.heading, '');
  assert.equal(kept.evidence?.length, 1);
  assert.equal(kept.evidence?.[0].summary, '');
  const missing = adoptionEvidence('cand-1', null);
  assert.equal(missing.heading, '采纳依据未提供');
  assert.equal(missing.evidence, null);
});

test('陈列页消费方渲染：空串保留条目，未知来源才缺失，纯空白理由保留', () => {
  const kept = render(<ShowcaseEvidence scenario="active" after="" loading={false} />);
  assert.equal((kept.match(/fe0-evidence-list/g) ?? []).length, 1);
  assert.match(kept, /<dd class="mono"><\/dd>/);
  const missing = render(<ShowcaseEvidence scenario="unknown" after="" loading={false} />);
  assert.match(missing, /证据未提供/);
  assert.doesNotMatch(missing, /fe0-evidence-list/);
});

test('陈列页整页渲染空串文本框时保留证据条目', () => {
  const html = render(<ComponentsPage initialAfter="" />);
  assert.equal((html.match(/fe0-evidence-list/g) ?? []).length, 1);
  assert.match(html, /<dd class="mono"><\/dd>/);
});

test('陈列页整页渲染纯空白文本框时保留三个空格原文', () => {
  const html = render(<ComponentsPage initialAfter="   " />);
  assert.equal((html.match(/fe0-evidence-list/g) ?? []).length, 1);
  assert.match(html, /<dd class="mono">   <\/dd>/);
});

test('陈列页缺数/未知/加载态不显示任何亮段或读数', () => {
  for (const scenario of ['empty', 'unknown', 'loading'] as const) {
    const html = render(<ComponentsPage initialScenario={scenario} />);
    assert.doesNotMatch(html, /aria-valuenow|fe0-ticks-filled|fe0-arc/);
  }
});

function renderFinalPlan(selectionReason: string | null, candidateType?: string | null,
  extra: Record<string, unknown> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(['final-candidate', 't1'], {
    task_id: 't1', candidate_id: 'cand-1', candidate_name: '', candidate_type: candidateType,
    status: 'ACCEPTED', selection_reason: selectionReason, improvement: {}, config: {},
    candidate_count: 2, has_patch: false, ...extra,
  });
  return render(<QueryClientProvider client={client}>
    <FinalPlanCard taskId="t1" task={{ status: 'COMPLETED' } as unknown as OptimizationTask} />
  </QueryClientProvider>);
}

test('最终方案卡消费空串/纯空白理由与缺失/未知类型', () => {
  const empty = renderFinalPlan('');
  assert.equal((empty.match(/fe0-evidence-list/g) ?? []).length, 1);
  assert.match(empty, /<dd><\/dd>/);
  const blank = renderFinalPlan('   ');
  assert.match(blank, /<dd>   <\/dd>/);
  const missingType = renderFinalPlan('reason', null);
  assert.match(missingType, /类型未提供/);
  const unknownType = renderFinalPlan('reason', 'gpu');
  assert.match(unknownType, /类型未知/);
  assert.match(renderFinalPlan('reason', 'parameter'), /配置优化/);
});

test('最终方案整卡缺 ID 时标题为「—」且证据缺失', () => {
  const html = renderFinalPlan('reason', 'parameter', { candidate_id: undefined, candidate_name: '' });
  assert.match(html, />—</);
  assert.match(html, /证据未提供/);
});

test('最终方案整卡对省略 candidate_type 键显示类型未提供', () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  client.setQueryData(['final-candidate', 't1'], {
    task_id: 't1', candidate_id: 'cand-1', candidate_name: 'n', status: 'ACCEPTED',
    selection_reason: 'reason', improvement: {}, config: {}, candidate_count: 1, has_patch: false,
  });
  const html = render(<QueryClientProvider client={client}>
    <FinalPlanCard taskId="t1" task={{ status: 'COMPLETED' } as unknown as OptimizationTask} />
  </QueryClientProvider>);
  assert.match(html, /类型未提供/);
});

test('最终方案摘要渲染缺失 ID/空标题/纯空白理由而不崩溃', () => {
  const blank = render(<FinalPlanSummary data={{
    candidate_id: undefined, candidate_name: '', selection_reason: '   ',
    candidate_type: 'parameter', status: 'ACCEPTED', candidate_count: 2,
  }} />);
  assert.match(blank, />—</);
  assert.match(blank, /<summary>   （共 2 个候选）<\/summary>/);
  assert.match(blank, /证据未提供/);
  const kept = render(<FinalPlanSummary data={{
    candidate_id: 'cand-1', candidate_name: '', selection_reason: '   ',
    candidate_type: 'parameter', status: 'ACCEPTED', candidate_count: 2,
  }} />);
  assert.equal((kept.match(/fe0-evidence-list/g) ?? []).length, 1);
  assert.match(kept, /<dd>   <\/dd>/);
  const emptyReason = render(<FinalPlanSummary data={{
    candidate_id: 'cand-1', candidate_name: 'n', selection_reason: '',
    candidate_type: 'parameter', status: 'ACCEPTED', candidate_count: 1,
  }} />);
  assert.match(emptyReason, /<summary>（共 1 个候选）<\/summary>/);
  assert.match(emptyReason, /<dd><\/dd>/);
  const missing = render(<FinalPlanSummary data={{
    candidate_id: undefined, candidate_name: '', selection_reason: null,
    candidate_type: 'parameter', status: 'ACCEPTED',
  }} />);
  assert.match(missing, /采纳依据未提供（共 — 个候选）/);
  assert.match(missing, /证据未提供/);
  assert.equal(candidateTitle('', undefined), '—');
  assert.equal(candidateTitle('', 'candidate-id-123456'), 'candidate-id-1…');
});

test('GlassPanel 标题、操作与内容独立，空、加载和未知都可读', () => {
  const panel = render(<GlassPanel title="事实" subtitle="来自记录" actions={<button>详情</button>}>{0}</GlassPanel>);
  for (const s of ['aria-labelledby=', '来自记录', '>详情<', '>0<']) assert.ok(panel.includes(s));
  assert.match(render(<GlassPanel emptyText="无记录">{[null, false, <></>]}</GlassPanel>), /无记录/);
  assert.match(render(<GlassPanel>{null}</GlassPanel>), /未提供/);
  const loading = render(<GlassPanel loading>缓存内容</GlassPanel>);
  assert.match(loading, /aria-busy="true"/);
  assert.match(loading, /加载中/);
  assert.match(loading, /fe0-scan/);
  assert.doesNotMatch(loading, /缓存内容/);
  const unknown = render(<GlassPanel unavailable="缺少来源" loading>缓存内容</GlassPanel>);
  assert.match(unknown, /缺少来源/);
  assert.doesNotMatch(unknown, /缓存内容|fe0-scan/);
});

test('减少动态效果时，真实渲染不输出流光、呼吸、扫光，保留静态信息', () => {
  const oldWindow = Object.getOwnPropertyDescriptor(globalThis, 'window');
  Object.defineProperty(globalThis, 'window', { configurable: true, value: {
    matchMedia: (query: string) => ({ matches: query === '(prefers-reduced-motion: reduce)' }),
  } });
  try {
    const html = render(<>
      <GlowRing {...ringProps} active /><GlowRing {...ringProps} status="empty" />
      <GlassPanel loading>{null}</GlassPanel>
    </>);
    assert.doesNotMatch(html, /fe0-(flow|pulse|scan)|<animate/);
    for (const fact of ['40%', '未提供', '加载中']) assert.ok(html.includes(fact));
  } finally {
    if (oldWindow) Object.defineProperty(globalThis, 'window', oldWindow);
    else Reflect.deleteProperty(globalThis, 'window');
  }
});

test('快照行对齐保留插入后的上下文、重复行与删除；两列均可还原输入', () => {
  const before = 'same\nold 1\nold 2\nsame\ntail\n';
  const after = 'head\nsame\nnew\nsame\ntail\n';
  const diff = compareLines(before, after);
  if (diff.state !== 'ready') assert.fail(diff.state);
  const pairs = pairLines(diff.lines);
  assert.deepEqual(pairs.map(({ left, right }) => [left?.before, right?.after]), [
    [undefined, 1], [1, 2], [2, 3], [3, undefined], [4, 4], [5, 5],
  ]);
  assert.equal(pairs.map(({ left }) => left?.text ?? '').join(''), before);
  assert.equal(pairs.map(({ right }) => right?.text ?? '').join(''), after);
  assert.deepEqual(diff.lines.filter((line) => line.kind === 'context').map((line) => line.text), ['same\n', 'same\n', 'tail\n']);
});

test('DiffViewer 区分缺侧、已知空文件、相同文本与读失败', () => {
  for (const [before, after, expected] of [
    [null, null, '暂无 Diff'], ['', '', '暂无 Diff'], [null, 'x', '未提供'],
    ['x', null, '未提供'], ['x\n', 'x\n', '无差异'],
  ] as const) {
    const html = render(<DiffViewer {...snapshots} before={before} after={after} />);
    assert.ok(html.includes(expected));
    assert.doesNotMatch(html, /<tbody/);
  }
  for (const [before, after, kind] of [['', 'x\n', 'add'], ['x\n', '', 'delete']]) {
    const diff = compareLines(before, after);
    if (diff.state !== 'ready') assert.fail(diff.state);
    assert.deepEqual(diff.lines.map((line) => line.kind), [kind]);
  }
  const loading = render(<DiffViewer {...snapshots} loading />);
  assert.match(loading, /加载中/);
  assert.match(loading, /fe0-diff-placeholder/);
  assert.doesNotMatch(loading, /<tbody/);
  assert.match(render(<DiffViewer {...snapshots} loading unavailable="版本不可用" />), /版本不可用/);
});

test('行尾、末尾换行和空白行是可追溯的差异', () => {
  for (const [before, after] of [['x', 'x\n'], ['x\r\n', 'x\n'], ['a\n\n', 'a\n'], [' a\n', 'a\n']]) {
    const diff = compareLines(before, after);
    if (diff.state !== 'ready') assert.fail(diff.state);
    assert.equal(diff.lines.filter((l) => l.kind !== 'add').map((l) => l.text).join(''), before);
    assert.equal(diff.lines.filter((l) => l.kind !== 'delete').map((l) => l.text).join(''), after);
    assert.ok(diff.lines.some((l) => l.kind !== 'context'));
  }
  assert.match(render(<DiffViewer {...snapshots} before="x" after={'x\n'} />), /无末尾换行/);
});

test('双栏与统一视图均展示真实行号，调用方的 changedLines 不能生成差异', () => {
  for (const mode of ['unified', 'split'] as const) {
    const html = render(<DiffViewer {...snapshots} mode={mode} changedLines={[1, 2, 99]} onSelectLine={() => {}} />);
    for (const fact of ['<table', '>A<', '>B<', '>C<', '原第 2 行', '新第 2 行']) assert.ok(html.includes(fact), fact);
    assert.equal((html.match(/<mark /g) ?? []).length, 1);
    assert.doesNotMatch(html, /第 99 行/);
  }
});

test('已有 patch 原样保留头、hunk 和变更内容，不猜前后文件', () => {
  const patch = '--- a/x\n+++ b/x\n@@ -1 +1 @@\n--- content\n+++ content\n\\ No newline at end of file';
  const html = render(<DiffViewer patch={patch} mode="unified" language="diff" loading={false} />);
  assert.equal(html.slice(html.indexOf('<code>') + 6, html.indexOf('</code>')).replace(/<[^>]*>/g, ''), patch);
  assert.match(html, /class="fe0-delete">--- content/);
  assert.match(html, /class="fe0-add">\+\+\+ content/);
  assert.match(render(<DiffViewer patch="" mode="unified" language="diff" loading={false} />), /暂无 Diff/);
  assert.match(render(<DiffViewer patch={' \t\n'} mode="unified" language="diff" loading={false} />), /暂无 Diff/);
});

test('大文件局部改动能对齐；超出差异区预算时只给原文', () => {
  const prefix = 'context\n'.repeat(1600);
  const smallEdit = compareLines(prefix + 'A\n', prefix + 'B\n');
  if (smallEdit.state !== 'ready') assert.fail(smallEdit.state);
  assert.equal(smallEdit.lines.filter((line) => line.kind !== 'context').length, 2);
  const before = 'old\n'.repeat(1600);
  const after = 'new\n'.repeat(1600);
  const html = render(<DiffViewer {...snapshots} before={before} after={after} />);
  assert.match(html, /无法逐行对齐（原版 1600 行，新版 1600 行）/);
  assert.ok(html.includes(before) && html.includes(after));
  assert.doesNotMatch(html, /<tbody/);
});

test('陈列页标明来源并组合五种组件，初始 Diff 和证据来自可编辑的文本', () => {
  const html = render(<ComponentsPage />);
  assert.match(html, /组件陈列，不是业务数据/);
  assert.equal((html.match(/role="meter"/g) ?? []).length, 5);
  assert.match(html, /class="fe0-flow"/);
  assert.match(html, /当前读数 4 \/ 10/);
  assert.match(html, /<dd class="mono">GlowRing\nTickDial\nGlassPanel\n<\/dd>/);
  assert.match(html, /<code>TickDial<\/code>/);
  for (const label of ['加载中', '已知为空', '来源未知', '有效输入 / active']) assert.ok(html.includes(label));
});

test('汇总入口依序调度五组并传播首组或新增组的失败退出码', (t) => {
  const suites = ['test:core-hygiene-verdict', 'test:evolution-admission', 'test:task-object', 'test:knowledge-prior', 'test:components'];
  const dir = mkdtempSync(join(tmpdir(), 'rsi-suite-order-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const child = join(dir, 'suite.cjs');
  const calls = join(dir, 'calls');
  writeFileSync(child, [
    "const name = process.argv[3];",
    "require('node:fs').appendFileSync(process.env.FE0_CALLS, name + '\\n');",
    "process.exitCode = name === process.env.FE0_FAIL ? 1 : 0;",
  ].join('\n'));
  for (const failure of ['', suites[0], suites[4]]) {
    writeFileSync(calls, '');
    const result = spawnSync(process.execPath, ['tests/run-all.mjs'], {
      env: { ...process.env, npm_execpath: child, FE0_CALLS: calls, FE0_FAIL: failure },
      encoding: 'utf8',
    });
    assert.ifError(result.error);
    assert.equal(result.status, failure ? 1 : 0, result.stderr);
    assert.deepEqual(readFileSync(calls, 'utf8').trimEnd().split('\n'), suites);
  }
});
