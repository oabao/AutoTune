import assert from 'node:assert/strict';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { api, ApiError, subscribeTasksEvents } from '../src/api/client';
import type { AdmissionResult, AgentEvent, EvolutionContractResponse } from '../src/api/types';
import { AdmissionDecision, EvolutionContractDetails } from '../src/pages/projects/ProgramPage';
import { prescreenRequest } from '../src/pages/projects/evolutionAdmission';

const cases: Array<{ name: string; run: () => void | Promise<void> }> = [];
function test(name: string, run: () => void | Promise<void>) {
  cases.push({ name, run });
}

const projection: EvolutionContractResponse = {
  declared: true, evolution_version: 23, etag: '"23"',
  feasibility: { status: 'UNVERIFIED', reason: 'Rollback 未声明' },
  contract: {
    version: 4, hash: 'fixture', declared: true, max_level: 'L1',
    scopes: ['runtime'], allowed_change_types: ['PARAMETER', 'CONFIG'],
    forbidden_targets: [{ kind: 'PATH', value: 'protected/' }],
    verification_by_level: { L1: 'verification.l1.default' },
    priors: [{ level: 'L1', change_types: ['PARAMETER'], items: ['baseline'] }],
    approval_level: 'create_program', approval_roles: ['developer'],
  },
};
const pass: AdmissionResult = {
  verdict: 'PASS', code: '', reason: '', effective_level: 'L1',
  declared: true, contract: projection.contract,
};
const rejected: AdmissionResult = {
  ...pass, verdict: 'REJECTED', code: 'LEVEL_ABOVE_CEILING',
  reason: '候选层级 L2 超过天花板 L1', effective_level: 'L2',
};
const invalid: AdmissionResult = {
  ...pass, verdict: 'INVALID', code: 'FACTS_INCOMPLETE', reason: 'Targets 为空',
};
const request = {
  stage: 'STAGE_PRESCREEN' as const,
  facts: { kind: 'CONFIG', level: 'L1', touched_scopes: ['runtime'], targets: [] },
  binding: { writes: [] },
};

function render(contract: EvolutionContractResponse, result?: AdmissionResult) {
  const html = renderToStaticMarkup(createElement(EvolutionContractDetails, { projection: contract }))
    + renderToStaticMarkup(createElement(AdmissionDecision, { declared: contract.declared, result }));
  return { html, text: html.replace(/<[^>]+>/g, ' ') };
}

test('六项声明各显示一次，可实现性和候选都未校验', () => {
  const { html, text } = render(projection);
  const labels = ['最高支持层', '支持的作用域', '允许的变更类型', '禁止修改的边界', '对应验证契约', '所需先验与审批等级'];
  assert.deepEqual(text.match(new RegExp(labels.join('|'), 'g')), labels);
  for (const value of ['runtime', 'CONFIG', 'protected/', 'verification.l1.default', 'baseline', 'developer', 'create_program']) {
    assert.ok(text.includes(value), value);
  }
  assert.ok(text.includes('Rollback 未声明'));
  assert.deepEqual(text.match(/未校验|UNVERIFIED/g)?.sort(), ['UNVERIFIED', '未校验', '未校验']);
  assert.doesNotMatch(text, /\bPASS\b|通过/);
  assert.doesNotMatch(html, /ant-tag-green/);
});

test('VERIFIED 显示 Adapter 的核验和原因，候选仍待校验', () => {
  const verified = { status: 'VERIFIED', reason: 'Adapter 能力分级声明完整且一致' } as const;
  for (const declared of [true, false]) {
    const { html, text } = render({ ...projection, declared, feasibility: verified });
    assert.match(html, /data-state="verified"/);
    assert.ok(text.includes('Adapter 能力已校验（VERIFIED）'));
    assert.ok(text.includes(verified.reason));
    if (!declared) assert.ok(text.includes('未声明（按 L1 保守）'));
    assert.doesNotMatch(text, /UNVERIFIED|\bPASS\b|通过/);
    assert.doesNotMatch(html, /ant-tag-green/);
  }
});

test('缺少能力结果或核验原因时，保持未校验', () => {
  for (const feasibility of [undefined, { status: 'VERIFIED' as const, reason: '' }]) {
    const { html, text } = render({ ...projection, feasibility });
    assert.match(html, /data-state="unverified"/);
    assert.match(text, /UNVERIFIED/);
    assert.doesNotMatch(text, /\bPASS\b|通过/);
  }
});

test('显式准入通过，可实现性仍未校验', () => {
  const { text, html } = render(projection, pass);
  assert.deepEqual(text.match(/\bPASS\b|UNVERIFIED/g), ['UNVERIFIED', 'PASS']);
  assert.match(html, /ant-tag-green/);
});

test('超出天花板的拒绝只显示一次判定与错误码，并保留后端原因和字段', () => {
  const { text } = render(projection, rejected);
  assert.deepEqual(text.match(/REJECTED|LEVEL_ABOVE_CEILING|\bPASS\b/g), ['REJECTED', 'LEVEL_ABOVE_CEILING']);
  assert.ok(text.includes(rejected.reason));
  for (const field of ['verdict', 'code', 'reason', 'effective_level', 'declared']) {
    assert.equal(text.split(field).length - 1, 1, field);
  }
  assert.match(text, /effective_level\s+L2/);
  assert.match(text, /declared\s+true/);
});

test('请求无效时展示 INVALID 和原因', () => {
  const { text } = render(projection, invalid);
  assert.deepEqual(text.match(/INVALID|FACTS_INCOMPLETE|Targets 为空|REJECTED|\bPASS\b/g),
    ['INVALID', 'FACTS_INCOMPLETE', 'Targets 为空']);
});

test('§9.1 路由只改顶层 declared 时，展示保守投影并标记取证来源', () => {
  const { text, html } = render({ ...projection, declared: false });
  assert.deepEqual(text.match(/未声明（按 L1 保守）|路由拦截构造，不冒充真实后端/g)?.sort(),
    ['未声明（按 L1 保守）', '路由拦截构造，不冒充真实后端'].sort());
  assert.equal(html.split('data-testid="contract-badge"').length - 1, 1);
  const badge = html.match(/<span\b[^>]*data-testid="contract-badge"[^>]*>/)?.[0];
  assert.ok(badge);
  assert.match(badge, /data-state="undeclared"/);
  assert.ok(html.includes(badge + '未声明</span>'));
  assert.match(text, /PARAMETER.*CONFIG/s);
  assert.doesNotMatch(text, /verification\.l1\.default|protected\/|create_program|baseline|\bPASS\b|通过/);
});

test('一致的未声明投影中，保守准入不显示绿色通过，拒绝仍展示', () => {
  const contract = {
    ...projection.contract, declared: false, scopes: null, verification_by_level: null,
    forbidden_targets: null, priors: null, approval_level: '', approval_roles: null,
  };
  const current = { ...projection, declared: false, contract };
  const conservative = render(current, { ...pass, declared: false, contract });
  assert.doesNotMatch(conservative.text, /\bPASS\b|通过|路由拦截构造/);
  assert.doesNotMatch(conservative.html, /ant-tag-green/);
  const refusal = render(current, { ...rejected, declared: false, contract });
  assert.deepEqual(refusal.text.match(/REJECTED|LEVEL_ABOVE_CEILING|\bPASS\b/g), ['REJECTED', 'LEVEL_ABOVE_CEILING']);
  assert.match(refusal.text, /declared\s+false/);
  assert.doesNotMatch(render(current, pass).text, /按保守规则准入|\bPASS\b/);
});

test('契约 GET 和 PUT 使用 Bearer 凭证与独立行版本的原始 ETag', async () => {
  const original = globalThis.fetch;
  const storage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  try {
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      value: { getItem: (key: string) => key === 'rsi.auth' ? '{"token":"test-token","user":{"id":"tester"}}' : null },
    });
    const { etag, ...body } = projection;
    const calls: string[] = [];
    globalThis.fetch = async (url, init) => {
      assert.equal(url, '/api/v1/programs/a%2Fb/evolution-contract');
      assert.equal(new Headers(init?.headers).get('Authorization'), 'Bearer test-token');
      const method = init?.method ?? 'GET';
      calls.push(method);
      if (method === 'PUT') {
        assert.equal(new Headers(init?.headers).get('If-Match'), etag);
        assert.deepEqual(JSON.parse(String(init?.body)), { max_level: 'L1' });
        return Response.json({ contract: body.contract, declared: body.declared, evolution_version: 24 }, { headers: { ETag: '"24"' } });
      }
      return Response.json(body, { headers: { ETag: etag! } });
    };
    const current = await api.getEvolutionContract('a/b');
    assert.equal(current.etag, '"23"');
    assert.deepEqual(current.feasibility, projection.feasibility);
    const updated = await api.updateEvolutionContract('a/b', { max_level: 'L1' }, current.etag!);
    assert.equal(updated.etag, '"24"');
    assert.deepEqual(calls, ['GET', 'PUT']);
  } finally {
    globalThis.fetch = original;
    if (storage) Object.defineProperty(globalThis, 'localStorage', storage);
    else Reflect.deleteProperty(globalThis, 'localStorage');
  }
});

test('SOURCE/L2 表单输入以完整的预筛事实发送，展示 HTTP 200 的实际判定', async () => {
  const original = globalThis.fetch;
  const input = prescreenRequest({ kind: 'SOURCE', level: 'L2', scopes: 'build, runtime', targetKind: 'PATH', targetValue: 'src/main.go' });
  const writes = [{ kind: 'PATH', value: 'src/main.go' }];
  try {
    globalThis.fetch = async (_url, init) => {
      assert.deepEqual(JSON.parse(String(init?.body)), {
        stage: 'STAGE_PRESCREEN', facts: { kind: 'SOURCE', level: 'L2', targets: writes, touched_scopes: ['build', 'runtime'] },
        binding: { writes },
      });
      return Response.json(rejected);
    };
    const result = await api.checkCandidateAdmission('go-demo', input);
    assert.deepEqual(render(projection, result).text.match(/REJECTED|LEVEL_ABOVE_CEILING|\bPASS\b/g),
      ['REJECTED', 'LEVEL_ABOVE_CEILING']);
  } finally {
    globalThis.fetch = original;
  }
});

test('HTTP 400 的 INVALID 进入展示，普通错误保留状态与原始错误体', async () => {
  const original = globalThis.fetch;
  try {
    globalThis.fetch = async (url, init) => {
      assert.equal(url, '/api/v1/programs/go-demo/candidate-admission');
      assert.equal(init?.method, 'POST');
      assert.deepEqual(JSON.parse(String(init?.body)), request);
      return Response.json(invalid, { status: 400 });
    };
    assert.deepEqual(await api.checkCandidateAdmission('go-demo', request), invalid);
    for (const [status, body] of [[400, { error: 'bad input' }], [503, invalid]] as const) {
      globalThis.fetch = async () => Response.json(body, { status });
      await assert.rejects(api.checkCandidateAdmission('go-demo', request), (e: unknown) => {
        assert.ok(e instanceof ApiError);
        assert.equal(e.status, status);
        assert.deepEqual(e.body, body);
        return true;
      });
    }
  } finally {
    globalThis.fetch = original;
  }
});

test('只有实际准入判定可以作为成功响应消费', async () => {
  const original = globalThis.fetch;
  try {
    const input = prescreenRequest({ kind: 'PARAMETER', level: 'L1', scopes: 'runtime', targetKind: 'PARAM', targetValue: 'workers' });
    globalThis.fetch = async () => Response.json(pass);
    assert.deepEqual(await api.checkCandidateAdmission('go-demo', input), pass);
    for (const body of [{ ...pass, verdict: 'UNVERIFIED' }, { verdict: 'PASS' }]) {
      globalThis.fetch = async () => Response.json(body);
      await assert.rejects(api.checkCandidateAdmission('go-demo', input), /缺少有效判定/);
    }
  } finally {
    globalThis.fetch = original;
  }
});

test('契约写错误保留 CAS、业务冲突和权限错误的状态与正文', async () => {
  const original = globalThis.fetch;
  try {
    for (const [status, body] of [
      [428, { error: '需要 If-Match', code: 'PRECONDITION_REQUIRED' }],
      [412, { error: '版本冲突', code: 'VERSION_CONFLICT' }],
      [409, { error: '已声明的演进契约不能撤销为未声明', code: 'BUSINESS_CONFLICT' }],
      [403, { error: 'APPROVAL_REQUIRED' }],
      [403, { error: '权限不足' }],
    ] as const) {
      globalThis.fetch = async () => Response.json(body, { status });
      await assert.rejects(api.updateEvolutionContract('go-demo', { max_level: 'L2' }, projection.etag!), (e: unknown) => {
        assert.ok(e instanceof ApiError);
        assert.equal(e.status, status);
        assert.equal(e.message, body.error);
        assert.deepEqual(e.body, body);
        return true;
      });
    }
  } finally {
    globalThis.fetch = original;
  }
});

test('聚合任务事件保留每条候选的可见性记录', async () => {
  const original = globalThis.fetch;
  const records = [
    { candidate_id: 'proposal-2', stage: 'FILTERED', count: 1 },
    { candidate_id: 'proposal-3', stage: 'TRUNCATED', count: 1 },
  ];
  try {
    const frames = records.map((visibility, i) => 'data: ' + JSON.stringify({
      task_id: 'task', seq: i + 1, type: 'status', candidate_visibility: visibility,
    }) + '\n\n');
    globalThis.fetch = async () => new Response(frames.join(''));
    const events: AgentEvent[] = [];
    await new Promise<void>((resolve, reject) => {
      subscribeTasksEvents(['task'], (_, event) => events.push(event), reject, { onEnd: resolve });
    });
    assert.deepEqual(events.map(e => e.candidate_visibility), records);
  } finally {
    globalThis.fetch = original;
  }
});

test('验证契约展示绑定层级、内容摘要和真实审批主体', () => {
  const rule = {
    id: 'verification.reviewed', version: 2, level: 'L1', changes: ['PARAMETER'], targets: ['PARAM'],
    evidence: 'parameter-benchmark', correctness: 'benchmark', method: 'bootstrap-welch.v1', min_rounds: 5,
  };
  const hash = '1234'.repeat(16);
  const result = render({
    ...projection,
    contract: {
      ...projection.contract,
      verification_by_level: { L1: rule.id },
      approved_verification: { [rule.id]: { definition: rule, approved_hash: hash, approved_by: 'reviewer-7' } },
    },
    verification_contracts: { L1: rule },
    verification_hashes: { L1: hash },
  });
  for (const value of [rule.id, 'v2', hash, 'reviewer-7', '至少 5 轮']) assert.ok(result.text.includes(value), value);
});

async function main() {
  let failures = 0;
  for (const { name, run } of cases) {
    console.log(`[RUN] ${name}`);
    try {
      await run();
      console.log(`[PASS] ${name}`);
    } catch (error) {
      failures++;
      console.error(`[FAIL] ${name}`, error);
    }
  }
  console.log(`[SUMMARY] RUN=${cases.length} PASS=${cases.length - failures} FAIL=${failures}`);
  if (failures) process.exitCode = 1;
}

void main();
