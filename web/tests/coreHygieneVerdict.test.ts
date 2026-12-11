/**
 * Core 卫生守卫**判定逻辑**的纯函数测试。
 *
 * 为什么不用 vitest / jest：仓库当前没有任何前端测试框架，加框架要动
 * package.json 的依赖与 lock 文件。这里用仓库已有的 esbuild（vite 的传递依赖）
 * 把本文件打成 ESM 再交给 node 跑，runner 就是下面这 20 行。
 *
 * 在 web/ 下运行 `npm run test:core-hygiene-verdict` 可单跑本组，`npm test` 可跑全部前端测试。
 *
 * 每条用例都必须能「删掉对应实现就变红」：不许写自证式的
 * `assert(wantClean(x))`，也不许把被测函数复制一份进测试里算期望值。
 */
import assert from 'node:assert/strict';
import {
  countsTrusted,
  decideVerdict,
  kpiCounts,
  normalizeReport,
  scopeDigestLabel,
} from '../src/pages/governance/coreHygieneVerdict';
import type { VerdictDetail, VerdictInput } from '../src/pages/governance/coreHygieneVerdict';
import type { CoreHygieneEdge, CoreHygieneReport } from '../src/api/types';

/* ------------------------------------------------------------------ *
 * 极简 runner
 * ------------------------------------------------------------------ */

let runCount = 0;
let passCount = 0;
let failCount = 0;

function test(name: string, fn: () => void): void {
  runCount += 1;
  console.log(`[RUN] ${name}`);
  try {
    fn();
    passCount += 1;
    console.log(`[PASS] ${name}`);
  } catch (err) {
    failCount += 1;
    const msg = err instanceof Error ? `${err.name}: ${err.message}` : String(err);
    console.log(`[FAIL] ${name}`);
    console.log(
      msg
        .split('\n')
        .map((line) => `      ${line}`)
        .join('\n'),
    );
  }
}

/* ------------------------------------------------------------------ *
 * 夹具
 * ------------------------------------------------------------------ */

/** 一份**完整合法**的 PASS 报告；用例只改自己关心的那几个字段。 */
function validReport(overrides: Record<string, unknown> = {}): Record<string, unknown> {
  const base: Record<string, unknown> = {
    status: 'PASS',
    root: '/repo',
    core_dir_digest: 'aaaaaaaaaaaaaaaa',
    scope_digest_pinned: 'aaaaaaaaaaaaaaaa',
    files_scanned: 476,
    scope_files_by_dir: { 'internal/core': 12, 'internal/core/engine': 9 },
    duration_ms: 1234,
    violation_total: 0,
    by_class: { C1: 0, C2: 0, C3: 0 },
    by_token: { starrocks: 0, pulsar: 0 },
    by_package: [],
    violations: [],
    dependency_edges: { current: [] },
    errors: [],
  };
  return { ...base, ...overrides };
}

function violation(n = 1): Record<string, unknown> {
  return {
    fingerprint: `fp-${n}`,
    path: `internal/core/file${n}.go`,
    class: 'C1',
    token: 'starrocks',
    anchor_kind: 'inside',
    anchor: 'Foo',
    text: `starrocks.Bar${n}`,
    line: n,
  };
}

const dependencyEdge: CoreHygieneEdge = {
  fingerprint: 'e1',
  from: 'internal/core',
  to: 'internal/adapter/jsadapter',
  kind: 'prod',
  chain: ['internal/core', 'internal/adapter/jsadapter'],
  via_files: ['internal/core/x.go'],
};

/** 页面里的构造方式（CoreHygienePage 的 useMemo 处）；测试照抄，避免两套语义。 */
function inputFromReport(r: CoreHygieneReport): VerdictInput {
  return {
    rawStatus: r.status,
    errors: r.errors,
    filesScanned: r.files_scanned,
    violationTotal: r.violation_total,
    violationListCount: r.violations.length,
    edgesCurrentCount: r.dependency_edges.current.length,
  };
}

/** 报告路径上的判定：先 normalizeReport 再 decideVerdict（页面真实调用链）。 */
function verdictOfRaw(raw: unknown): VerdictDetail {
  const report = normalizeReport(raw);
  assert.ok(report, 'normalizeReport 意外返回 null');
  return decideVerdict(inputFromReport(report));
}

/* ------------------------------------------------------------------ *
 * 1. 最关键的回归：违规汇总与明细不一致 ⇒ 不得为 PASS
 * ------------------------------------------------------------------ */

test('1. PASS + violation_total=0 + violations 1 条 ⇒ INVALID（明细防线）', () => {
  const detail = verdictOfRaw(validReport({ violation_total: 0, violations: [violation(1)] }));
  assert.equal(detail.verdict, 'INVALID');
  assert.equal(detail.inconsistent, true);
  // 两个数字都要出现在文案里，让「触发条件」自己露馅。
  assert.match(detail.headline, /0/);
  assert.match(detail.headline, /1/);
  assert.match(detail.reason, /0/);
  assert.match(detail.reason, /1/);
});

test('2. PASS + violation_total=2 + violations 2 条 ⇒ INVALID（PASS 必须绝对零）', () => {
  const detail = decideVerdict({
    rawStatus: 'PASS',
    errors: [],
    filesScanned: 476,
    violationTotal: 2,
    violationListCount: 2,
    edgesCurrentCount: 0,
  });
  assert.notEqual(detail.verdict, 'PASS');
  assert.equal(detail.verdict, 'INVALID');
});

test('3. PASS + violation_total=-1 ⇒ INVALID，绝不能是 PASS', () => {
  // ⚠️ 本格守的是**判定侧**的校验器 `isCount`（模块内 `decideVerdict` 前的 ③b）。
  //    归一化侧另有一个独立校验器 `asCount`，由下面用例 8 的 -1 / 1.5 三行守着。
  //    两者是两道独立的门：只改其中一处，只有对应的那一批用例会红。
  // 汇总与明细同为 -1（自洽），只能靠「计数合法性」拦住它。
  const detail = decideVerdict({
    rawStatus: 'PASS',
    errors: [],
    filesScanned: 476,
    violationTotal: -1,
    violationListCount: -1,
    edgesCurrentCount: 0,
  });
  assert.notEqual(detail.verdict, 'PASS');
  assert.ok(
    detail.verdict === 'INVALID' || detail.verdict === 'UNKNOWN',
    `期望 INVALID / UNKNOWN，实际 ${detail.verdict}`,
  );
  assert.equal(detail.verdict, 'INVALID');
});

/* ------------------------------------------------------------------ *
 * 2. 其它矛盾响应
 * ------------------------------------------------------------------ */

test('4. FAIL + 0 违规 + 0 边 ⇒ INVALID', () => {
  const detail = decideVerdict({
    rawStatus: 'FAIL',
    errors: [],
    filesScanned: 476,
    violationTotal: 0,
    violationListCount: 0,
    edgesCurrentCount: 0,
  });
  assert.equal(detail.verdict, 'INVALID');
});

test('5a. PASS + 0 违规 / 0 边 ⇒ PASS', () => {
  assert.equal(verdictOfRaw(validReport()).verdict, 'PASS');
});

test('5b. FAIL + 1 违规 / 0 边 ⇒ FAIL', () => {
  const detail = verdictOfRaw(validReport({
    status: 'FAIL',
    violation_total: 1,
    violations: [violation(1)],
  }));
  assert.equal(detail.verdict, 'FAIL');
});

test('5c. FAIL + 0 违规 / 1 边 ⇒ FAIL', () => {
  const detail = verdictOfRaw(validReport({
    status: 'FAIL',
    dependency_edges: { current: [dependencyEdge] },
  }));
  assert.equal(detail.verdict, 'FAIL');
});

/* ------------------------------------------------------------------ *
 * FE0-T 四态判定边界
 * ------------------------------------------------------------------ */

test('READY + 0 违规 / 0 边 ⇒ UNKNOWN', () => {
  const detail = verdictOfRaw(validReport({ status: 'READY' }));
  assert.equal(detail.verdict, 'UNKNOWN');
  assert.equal(detail.inconsistent, false);
  assert.match(detail.reason, /READY/);
});

test('PASS + files_scanned=0 ⇒ UNKNOWN', () => {
  const detail = verdictOfRaw(validReport({ files_scanned: 0 }));
  assert.equal(detail.verdict, 'UNKNOWN');
  assert.equal(detail.inconsistent, true);
});

test("PASS + errors=['x'] ⇒ UNKNOWN", () => {
  const detail = verdictOfRaw(validReport({ errors: ['x'] }));
  assert.equal(detail.verdict, 'UNKNOWN');
  assert.equal(detail.inconsistent, true);
});

test('PASS + 汇总 1 / 明细 1 / 依赖边 0 ⇒ INVALID', () => {
  const detail = verdictOfRaw(validReport({ violation_total: 1, violations: [violation()] }));
  assert.equal(detail.verdict, 'INVALID');
});

test('PASS + 违规 0 / 依赖边 1 ⇒ INVALID', () => {
  const detail = verdictOfRaw(validReport({ dependency_edges: { current: [dependencyEdge] } }));
  assert.equal(detail.verdict, 'INVALID');
});

test("PASS + errors=['x'] / files_scanned=0 ⇒ UNKNOWN，优先报告错误", () => {
  const detail = verdictOfRaw(validReport({ errors: ['x'], files_scanned: 0 }));
  assert.equal(detail.verdict, 'UNKNOWN');
  assert.match(detail.reason, /1 条错误.*x/);
});

test('FAIL + 汇总 1 / 明细 0 ⇒ INVALID', () => {
  const detail = verdictOfRaw(validReport({ status: 'FAIL', violation_total: 1 }));
  assert.equal(detail.verdict, 'INVALID');
});

test('FAIL + files_scanned=0 / 汇总 1 / 明细 0 ⇒ UNKNOWN', () => {
  const detail = verdictOfRaw(validReport({ status: 'FAIL', files_scanned: 0, violation_total: 1 }));
  assert.equal(detail.verdict, 'UNKNOWN');
  assert.equal(detail.inconsistent, false);
});

test('ERROR + errors=[] ⇒ UNKNOWN，保留 ERROR 原因', () => {
  const detail = verdictOfRaw(validReport({ status: 'ERROR' }));
  assert.equal(detail.verdict, 'UNKNOWN');
  assert.match(detail.reason, /判定为 ERROR/);
});

test('status=" pass " + files_scanned=1 ⇒ PASS', () => {
  const detail = verdictOfRaw(validReport({ status: ' pass ', files_scanned: 1 }));
  assert.equal(detail.verdict, 'PASS');
});

/* ------------------------------------------------------------------ *
 * 3. 可信计数
 * ------------------------------------------------------------------ */

test('6. ERROR + errors=[解析失败] ⇒ UNKNOWN，且 countsTrusted(UNKNOWN, 476) 为 false', () => {
  const raw = validReport({ status: 'ERROR', errors: ['解析失败'] });
  assert.equal(verdictOfRaw(raw).verdict, 'UNKNOWN');
  assert.equal(countsTrusted('UNKNOWN', 476), false);
});

test('7. countsTrusted(INVALID, 476) === false（矛盾响应不得当可信计数）', () => {
  // 这一格是「矛盾响应也能显示 0 条」那条回归的直接防线。
  assert.equal(countsTrusted('INVALID', 476), false);
});

test('7b. countsTrusted：只有 PASS / FAIL 且有文件才算可信', () => {
  assert.equal(countsTrusted('PASS', 476), true);
  assert.equal(countsTrusted('FAIL', 476), true);
  assert.equal(countsTrusted('PASS', 0), false);
  assert.equal(countsTrusted('FAIL', 0), false);
  assert.equal(countsTrusted('UNKNOWN', 476), false);
});

/* ------------------------------------------------------------------ *
 * 4. 归一化：证据缺失一律整份拒绝
 *
 * ⚠️ 这一组守的是**归一化侧**的校验器 `asCount` / `strictStringArray` /
 *    数组契约，和用例 3 守的判定侧 `isCount` 是两道独立的门。
 * ------------------------------------------------------------------ */

const rejected: Array<[string, Record<string, unknown>]> = [
  ['errors: null', { errors: null }],
  ['errors: "oops"', { errors: 'oops' }],
  ['errors: [1]（含非字符串元素）', { errors: [1] }],
  ['violations: null', { violations: null }],
  ['by_package: null', { by_package: null }],
  ['dependency_edges.current: null', { dependency_edges: { current: null } }],
  ['dependency_edges 缺失', { dependency_edges: undefined }],
  ['violation_total: -1', { violation_total: -1 }],
  ["violation_total: '3'（字符串）", { violation_total: '3' }],
  ['files_scanned: -1', { files_scanned: -1 }],
  ['files_scanned: 1.5（非整数）', { files_scanned: 1.5 }],
  ['status: ""', { status: '' }],
];

for (const [label, patch] of rejected) {
  test(`8. normalizeReport 拒绝：${label}`, () => {
    assert.equal(normalizeReport(validReport(patch)), null);
  });
}

test('8b. normalizeReport 对非对象输入返回 null', () => {
  assert.equal(normalizeReport(null), null);
  assert.equal(normalizeReport('oops'), null);
  assert.equal(normalizeReport([]), null);
});

/* ------------------------------------------------------------------ *
 * 5. 展示判据
 * ------------------------------------------------------------------ */

test('9. scopeDigestLabel 三态，且不一致时不带判定结论', () => {
  assert.equal(scopeDigestLabel('', ''), '—（后端未返回口径）');
  assert.equal(scopeDigestLabel('a', 'a'), '与钉死口径一致');
  const differ = scopeDigestLabel('a', 'b');
  assert.equal(differ, '与钉死口径不一致');
  assert.equal(differ.includes('ERROR'), false, '不得凭指纹不一致断言已判 ERROR');
  assert.equal(differ.includes('已判'), false, '不得凭指纹不一致下判定结论');
});

/* ------------------------------------------------------------------ *
 * 6. 合法报告仍然通过归一化（别把正常路径一起拒了）
 * ------------------------------------------------------------------ */

test('10. normalizeReport 对完整合法报告返回非 null，errors 保持为数组', () => {
  const report = normalizeReport(validReport());
  assert.notEqual(report, null);
  const r = report as CoreHygieneReport;
  assert.equal(r.status, 'PASS');
  assert.equal(r.files_scanned, 476);
  assert.equal(r.violation_total, 0);
  assert.ok(Array.isArray(r.errors), 'errors 必须是数组');
  assert.deepEqual(r.errors, []);
  assert.ok(Array.isArray(r.violations));
  assert.ok(Array.isArray(r.by_package));
  assert.ok(Array.isArray(r.dependency_edges.current));
  assert.deepEqual(r.scope_files_by_dir, { 'internal/core': 12, 'internal/core/engine': 9 });
});

/* ------------------------------------------------------------------ *
 * 7. KPI 展示判据：null 会渲染成「—」，所以 null 必须出现在该出现的地方
 *
 * 这一组把原本只写在 TSX 里的三个「—」变成可执行断言：
 * 谁把 `trusted ? … : null` 改回裸数字，这里就红。
 * ------------------------------------------------------------------ */

test('11. kpiCounts：INVALID（矛盾响应）时违规/依赖边为 null，目录数照常展示', () => {
  const shown = kpiCounts({
    verdict: 'INVALID',
    filesScanned: 476,
    violationTotal: 0,
    edgesCurrentCount: 0,
    scopeDirCount: 2,
  });
  // 关键：矛盾响应不能显示「当前扫描违规 0 条」。
  assert.equal(shown.violations, null);
  assert.equal(shown.edges, null);
  assert.equal(shown.dirs, 2);
});

test('12. kpiCounts：PASS 时给出真实 0（必须能与 null 区分）', () => {
  const shown = kpiCounts({
    verdict: 'PASS',
    filesScanned: 476,
    violationTotal: 0,
    edgesCurrentCount: 0,
    scopeDirCount: 2,
  });
  assert.equal(shown.violations, 0);
  assert.equal(shown.edges, 0);
});

test('13. kpiCounts：UNKNOWN（判定未完成）时违规/依赖边为 null', () => {
  const shown = kpiCounts({
    verdict: 'UNKNOWN',
    filesScanned: 476,
    violationTotal: 0,
    edgesCurrentCount: 0,
    scopeDirCount: 2,
  });
  assert.equal(shown.violations, null);
  assert.equal(shown.edges, null);
});

test('14. kpiCounts：scopeDirCount=0 ⇒ dirs 为 null（不把「没拿到映射」显示成 0）', () => {
  const shown = kpiCounts({
    verdict: 'PASS',
    filesScanned: 476,
    violationTotal: 0,
    edgesCurrentCount: 0,
    scopeDirCount: 0,
  });
  assert.equal(shown.dirs, null);
});

/* ------------------------------------------------------------------ *
 * 汇总
 * ------------------------------------------------------------------ */

console.log(`[SUMMARY] RUN=${runCount} PASS=${passCount} FAIL=${failCount}`);

if (failCount > 0) {
  // 非 0 退出：node 对未捕获异常返回 1，让 CI / 脚本立刻发现。
  throw new Error(`${failCount} 个用例失败（见上面的 [FAIL] 行）`);
}
