/**
 * Core 卫生守卫的**纯判定逻辑**：响应归一化 + 四态判定 + 展示用的几个小工具。
 *
 * 这里**不含 JSX、不含任何 React / antd 依赖**，因此可以被 `web/tests/`
 * 下的纯函数测试直接 import 并真正跑起来（见 `npm run test:core-hygiene-verdict`）。
 * 页面（CoreHygienePage.tsx）只负责渲染，判定一律走这里。
 *
 * ⚠️ 铁律：兜底只允许把「缺失」判成「无法判定」，**不允许**把缺失降级成
 *    零 / 空数组后判 PASS。因此 `normalizeReport` 对判定必需字段采取
 *    「缺字段 / 类型错 ⇒ 整份拒绝（null）」，绝不用 `[]` 顶替。
 *
 * 关于 `[]`：空数组**区分不了**「这一步没跑」和「跑了但结果为零」——两者
 * 都可能是 `[]`。违反数组契约的是 `null` / 非数组（那才是「证据缺失」）。
 * 想知道「到底跑没跑」只能看判定态与 `files_scanned`（见 countsTrusted）。
 */
import type {
  CoreHygieneEdge,
  CoreHygienePackageStat,
  CoreHygieneReport,
  CoreHygieneViolation,
} from '../../api/types';

/* ================================================================== *
 * 1. 标量 / 容器兜底
 * ================================================================== */

export function asString(value: unknown, fallback = ''): string {
  return typeof value === 'string' ? value : fallback;
}

export function asNumber(value: unknown, fallback = 0): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

export function asNumberMap(value: unknown): Record<string, number> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
  const out: Record<string, number> = {};
  for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
    if (typeof v === 'number' && Number.isFinite(v)) out[k] = v;
  }
  return out;
}

/**
 * 宽松的字符串数组（只用于展示型字段：chain / via_files）。
 * 判定必需字段（errors）**不许**用它 —— 见 strictStringArray。
 */
export function asStringArray(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is string => typeof item === 'string');
}

/**
 * 严格字符串数组：非数组、或含任何非字符串元素 ⇒ `null`。
 *
 * 判定必需字段（errors）用这个：`errors: null` / `errors: "oops"` /
 * `errors: [1]` 都是「证据缺失」，不能兜底成 `[]`（那等于宣布「零错误」）。
 */
export function strictStringArray(value: unknown): string[] | null {
  if (!Array.isArray(value)) return null;
  const out: string[] = [];
  for (const item of value) {
    if (typeof item !== 'string') return null;
    out.push(item);
  }
  return out;
}

/**
 * 计数的**归一化侧**校验器：非负安全整数，其它（负数 / 小数 / NaN / Infinity / 字符串）一律 `null`。
 *
 * ⚠️ 这是**两道独立校验**中的第一道，和判定侧的 `isCount` 不是同一个东西，也不许合并：
 *  - `asCount`（本函数，归一化侧）：把非法计数变成「整份拒绝（null ⇒ UNKNOWN）」；
 *  - `isCount`（判定侧）：即使有人绕过 normalizeReport 直接调 decideVerdict，也不许让
 *    负数混进 PASS。
 * 活性是分开证的：把本函数换成 `Number.isFinite` ⇒ 用例 8 的 3 个子例红、用例 3 不红；
 * 把 `isCount` 换成 `Number.isFinite` ⇒ 用例 3 红、用例 8 不红。
 * 合并成一个会让「哪条用例守哪一层」永久说不清。
 */
export function asCount(value: unknown): number | null {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) return null;
  return value;
}

/* ================================================================== *
 * 2. 明细归一化（展示型，宽松兜底只影响展示，不影响判定）
 * ================================================================== */

export function normalizeViolation(raw: unknown): CoreHygieneViolation {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  const line = typeof r['line'] === 'number' && Number.isFinite(r['line']) ? r['line'] : undefined;
  const out: CoreHygieneViolation = {
    fingerprint: asString(r['fingerprint']),
    path: asString(r['path'], '(未知文件)'),
    class: asString(r['class'], '?'),
    token: asString(r['token'], '?'),
    anchor_kind: asString(r['anchor_kind'], '?'),
    anchor: asString(r['anchor']),
    text: asString(r['text']),
  };
  if (line !== undefined) out.line = line;
  return out;
}

export function normalizeEdge(raw: unknown): CoreHygieneEdge {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  return {
    fingerprint: asString(r['fingerprint']),
    from: asString(r['from'], '(未知来源)'),
    to: asString(r['to'], '(未知目标)'),
    kind: asString(r['kind'], '?'),
    chain: asStringArray(r['chain']),
    via_files: asStringArray(r['via_files']),
  };
}

export function normalizePackageStat(raw: unknown): CoreHygienePackageStat {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  return {
    package: asString(r['package'], '(未知目录)'),
    files: asNumber(r['files']),
    violations: asNumber(r['violations']),
  };
}

/**
 * 把任意响应收敛成 CoreHygieneReport。
 *
 * 返回 `null` 表示「响应不是合法报告对象，或判定必需字段缺失 / 类型错误」。
 * 调用方必须把这种情况当「无法判定」，而不是当「零违规」。
 *
 * 硬拒清单（一条都不能少，少一条就是假绿入口）：
 *  - `status`：必须是非空字符串；
 *  - `files_scanned` / `violation_total`：必须是非负安全整数；
 *  - `errors`：必须是**完整字符串数组**（null / 非数组 / 含非字符串 ⇒ 拒）；
 *  - `violations` / `by_package`：必须是数组（null ⇒ 拒）；
 *  - `dependency_edges.current`：必须是数组（null / dependency_edges 缺失 ⇒ 拒）。
 */
export function normalizeReport(raw: unknown): CoreHygieneReport | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null;
  const r = raw as Record<string, unknown>;

  const status = r['status'];
  if (typeof status !== 'string' || status.trim() === '') return null;

  const filesScanned = asCount(r['files_scanned']);
  if (filesScanned === null) return null;

  const violationTotal = asCount(r['violation_total']);
  if (violationTotal === null) return null;

  const errors = strictStringArray(r['errors']);
  if (errors === null) return null;

  if (!Array.isArray(r['violations'])) return null;
  if (!Array.isArray(r['by_package'])) return null;

  const edgesRaw = r['dependency_edges'];
  if (!edgesRaw || typeof edgesRaw !== 'object' || Array.isArray(edgesRaw)) return null;
  const edgesCurrent = (edgesRaw as Record<string, unknown>)['current'];
  if (!Array.isArray(edgesCurrent)) return null;

  return {
    status,
    root: asString(r['root']),
    core_dir_digest: asString(r['core_dir_digest']),
    scope_digest_pinned: asString(r['scope_digest_pinned']),
    files_scanned: filesScanned,
    scope_files_by_dir: asNumberMap(r['scope_files_by_dir']),
    duration_ms: asNumber(r['duration_ms']),
    violation_total: violationTotal,
    by_class: asNumberMap(r['by_class']),
    by_token: asNumberMap(r['by_token']),
    by_package: r['by_package'].map(normalizePackageStat),
    violations: r['violations'].map(normalizeViolation),
    dependency_edges: { current: edgesCurrent.map(normalizeEdge) },
    errors,
  };
}

/* ================================================================== *
 * 3. 判定（「不能假通过」的唯一实现点）
 * ================================================================== */

/**
 * 前端判定状态（四取值）：绿只属于零违规、零依赖边的 PASS；
 * FAIL 与 INVALID 用红；证据不足用灰红。
 * INVALID 表示后端契约违约，必须查后端，不得在前端兼容成绿色。
 */
export type Verdict = 'PASS' | 'FAIL' | 'INVALID' | 'UNKNOWN';

export interface VerdictDetail {
  verdict: Verdict;
  /** 徽章文案。**必须带数字**，禁止只写「通过」二字。 */
  headline: string;
  /** 判定理由（给运维看的一句话）。 */
  reason: string;
  /** 后端状态与自身数字互相矛盾（INVALID 专属，触发独立告警条）。 */
  inconsistent: boolean;
}

export interface VerdictInput {
  rawStatus: string;
  errors: string[];
  filesScanned: number;
  violationTotal: number;
  /** `violations` 明细条数（`report.violations.length`）：用于核对汇总与明细是否自洽。 */
  violationListCount: number;
  edgesCurrentCount: number;
}

export function fmtInt(v: number): string {
  return v.toLocaleString('en-US');
}

/** 打印任意值（含非法计数），用于让错误触发条件在文案里自己露馅。 */
function fmtRaw(v: unknown): string {
  return typeof v === 'number' && Number.isFinite(v) ? fmtInt(v) : String(v);
}

/** 唯一的 UNKNOWN 构造器，保证 `reason` 永远非空（否则徽章会只剩四个字）。 */
export function unknownVerdict(reason: string, inconsistent = false): VerdictDetail {
  return {
    verdict: 'UNKNOWN',
    headline: '无法判定（不是通过）',
    reason: reason || '后端未给出原因',
    inconsistent,
  };
}

/** INVALID 的唯一构造器：契约违约一律标 inconsistent，页面据此出独立红条。 */
function invalidVerdict(headline: string, reason: string): VerdictDetail {
  return { verdict: 'INVALID', headline, reason, inconsistent: true };
}

/**
 * 计数的**判定侧**校验器：必须是**非负安全整数**。
 * 负数 / 小数 / NaN 走到这里说明响应体已不可信，任何基于它的「零」都不成立。
 *
 * ⚠️ 与归一化侧的 `asCount` 是**两道独立校验**，不许合并（活性分开证，见 `asCount` 注释）。
 */
function isCount(v: number): boolean {
  return typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
}

/**
 * 四态判定。判决顺序不可调换；① 在渲染层短路（连报告都拿不到时不进这里）。
 *
 *   ② errors 非空                      → UNKNOWN（即使后端回了 PASS）
 *   ③ files_scanned 非法 / <= 0        → UNKNOWN
 *   ③b 计数非法（负数 / 小数 / 非数字） → INVALID
 *   ③c violation_total ≠ 明细条数      → INVALID ← 汇总与明细自相矛盾
 *   ④ PASS：违规或依赖边非零            → INVALID；否则 PASS
 *   ⑤ FAIL：两项皆 0                    → INVALID；否则 FAIL
 *   ⑥ 其它 status                       → UNKNOWN
 */
export function decideVerdict(i: VerdictInput): VerdictDetail {
  const raw = i.rawStatus.trim().toUpperCase();

  // ② errors 非空 ⇒ 无法判定。即使后端回了 PASS 也必须压掉。
  if (i.errors.length > 0) {
    return unknownVerdict(
      `后端返回 ${i.errors.length} 条错误，本次判定无效：${i.errors[0] ?? ''}`,
      raw === 'PASS',
    );
  }

  // ③ 扫到 0 个（或非法个）文件 ⇒ 结论无效。
  if (!isCount(i.filesScanned) || i.filesScanned <= 0) {
    return unknownVerdict(
      `扫描到 ${fmtRaw(i.filesScanned)} 个 .go 文件，结论无效`,
      raw === 'PASS',
    );
  }

  // ③b 计数合法性：负数 / 小数不得往下走，否则 -1 会因为「不 > 0」而混进绿色 PASS。
  if (!isCount(i.violationTotal) || !isCount(i.violationListCount) || !isCount(i.edgesCurrentCount)) {
    return invalidVerdict(
      `无效：计数非法（违规汇总 ${fmtRaw(i.violationTotal)} · 违规明细 ${fmtRaw(i.violationListCount)} · 依赖边 ${fmtRaw(i.edgesCurrentCount)}）`,
      '计数必须是非负整数：负数 / 小数 / 非数字说明响应体不可信，「没有 > 0」不等于「等于零」',
    );
  }

  // ③c 汇总与明细必须相等。只查 violationTotal > 0 是不够的 ——
  //     「汇总 0 条 + 明细 1 条」这种矛盾报告会从 PASS 分支漏成绿色。
  if (i.violationTotal !== i.violationListCount) {
    return invalidVerdict(
      `无效：违规汇总 ${fmtInt(i.violationTotal)} 条、明细 ${fmtInt(i.violationListCount)} 条，两者不一致`,
      `后端返回 violation_total = ${fmtInt(i.violationTotal)} 条，但 violations 明细有 ${fmtInt(i.violationListCount)} 条；汇总与明细不等说明报告自相矛盾（明细被截断 / 汇总写错），无法确认违规是否被完整列出，需查后端聚合分支`,
    );
  }

  // ④ PASS 必须是绝对零，否则就是后端契约违约。
  if (raw === 'PASS') {
    if (i.violationTotal > 0 || i.edgesCurrentCount > 0) {
      return invalidVerdict(
        `无效：后端契约违约（违规 ${fmtInt(i.violationTotal)} 条 · 依赖边 ${fmtInt(i.edgesCurrentCount)} 条）`,
        `后端返回 PASS，但违规 ${fmtInt(i.violationTotal)} 条、依赖边 ${fmtInt(i.edgesCurrentCount)} 条；PASS 要求两者均为 0，需查后端判定分支`,
      );
    }
    return {
      verdict: 'PASS',
      headline: '通过：Core 目录零产品名（0 条违规 · 0 条依赖边）',
      reason: `PASS、无错误、扫描文件 ${fmtInt(i.filesScanned)} 个、违规 0 条、依赖边 0 条`,
      inconsistent: false,
    };
  }

  // ⑤ FAIL 必须能拿出非零证据，否则就是后端契约违约。
  if (raw === 'FAIL') {
    if (i.violationTotal === 0 && i.edgesCurrentCount === 0) {
      return invalidVerdict(
        '无效：后端契约违约（违规 0 条 · 依赖边 0 条）',
        '后端返回 FAIL，但违规 0 条、依赖边 0 条；FAIL 要求至少一项非零，需查后端判定分支',
      );
    }
    const parts: string[] = [];
    if (i.violationTotal > 0) parts.push(`${fmtInt(i.violationTotal)} 条违规`);
    if (i.edgesCurrentCount > 0) parts.push(`${fmtInt(i.edgesCurrentCount)} 条依赖边`);
    return {
      verdict: 'FAIL',
      headline: `不通过：${parts.join(' / ')}`,
      reason: `当前违规 ${fmtInt(i.violationTotal)} 条、依赖边 ${fmtInt(i.edgesCurrentCount)} 条；绝对零判据未满足，必须修代码`,
      inconsistent: false,
    };
  }

  // ⑥ 其它 status ⇒ UNKNOWN。
  if (raw === 'ERROR') {
    return unknownVerdict('后端判定为 ERROR，未能给出可用结论');
  }
  return unknownVerdict(
    raw ? `后端状态 "${i.rawStatus}" 不是 PASS / FAIL / ERROR 之一` : '响应里没有 status 字段',
  );
}

/* ================================================================== *
 * 4. 展示判据（页面与测试共用，避免两处各写一套又走偏）
 * ================================================================== */

/**
 * 计数是否可以当成「真实扫描结果」展示。
 *
 * 只有「确实扫到文件」+「判定已给出可信结论（PASS / FAIL）」才算。
 * **INVALID 必须为 false**：那是「后端状态与数字互相矛盾」，数字本身
 * 只能说明后端报了这些数，证明不了真实零，展示成 0 就是假绿。
 * UNKNOWN 同理（判定未完成）。
 */
export function countsTrusted(verdict: Verdict, filesScanned: number): boolean {
  return filesScanned > 0 && (verdict === 'PASS' || verdict === 'FAIL');
}

/**
 * 扫描口径指纹的三态陈述。
 *
 * 只陈述「两个指纹是否一致」这个后端事实，**不附带任何判定结论** ——
 * 不一致时后端是否已判 ERROR 由判定链自己回答，这里不越权下结论。
 */
export function scopeDigestLabel(core: string, pinned: string): string {
  if (!core || !pinned) return '—（后端未返回口径）';
  return core === pinned ? '与钉死口径一致' : '与钉死口径不一致';
}

/** KPI 三个计数：`null` 表示「不可信 / 未取得」，页面必须渲染成「—」而不是 0。 */
export interface KpiCounts {
  violations: number | null;
  edges: number | null;
  /** 登记目录数：报告没带口径映射时是 null（拿不到映射 ≠ 登记为空）。 */
  dirs: number | null;
}

/**
 * KPI 卡三个数字的「能不能当真实结果展示」决策。
 *
 * 抽成纯函数的原因：这三个「—」原本只写在 TSX 里，删掉任何一个分支都没有
 * 测试会红（页面层没有可执行入口）。放到这里后，`web/tests` 能直接覆盖
 * 「矛盾响应不得显示 0 条」这条最容易被改回去的防线。
 */
export function kpiCounts(input: {
  verdict: Verdict;
  filesScanned: number;
  violationTotal: number;
  edgesCurrentCount: number;
  scopeDirCount: number;
}): KpiCounts {
  const trusted = countsTrusted(input.verdict, input.filesScanned);
  return {
    violations: trusted ? input.violationTotal : null,
    edges: trusted ? input.edgesCurrentCount : null,
    dirs: input.scopeDirCount > 0 ? input.scopeDirCount : null,
  };
}
